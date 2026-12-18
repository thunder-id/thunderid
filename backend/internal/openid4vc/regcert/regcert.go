// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package regcert reads and checks EUDI wallet-relying party registration certificates (WRPRC, ETSI TS
// 119 475 section 5.2 and Annex C): the signed statement a Member State registrar issues for one intended
// use of a relying party, naming the party, its entitlements and the credentials and claims it registered.
// A verifier sends one with each presentation request; an attestation or PID provider publishes one in its
// issuer metadata. The package is pure: what it needs from the running server comes through Options.
package regcert

import (
	"context"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/vc/statuslist"
)

// Token types of a registration certificate.
const (
	// TypWRP is the typ of a wallet-relying party registration certificate (TS 119 475 V1.2.1).
	TypWRP = "rc-wrp+jwt" //nolint:gosec // a media type, not a credential
	// TypLegacy is the typ of earlier drafts, accepted with a warning.
	TypLegacy = "rc-rp+jwt"
)

// EntitlementPrefix is the namespace of the ETSI entitlement URIs.
const EntitlementPrefix = "https://uri.etsi.org/19475/Entitlement/"

// Entitlements a relying party is registered with.
const (
	EntitlementServiceProvider = EntitlementPrefix + "Service_Provider"
	EntitlementPIDProvider     = EntitlementPrefix + "PID_Provider"
	EntitlementQEAAProvider    = EntitlementPrefix + "QEAA_Provider"
	EntitlementNonQEAAProvider = EntitlementPrefix + "Non_Q_EAA_Provider"
	EntitlementPubEAAProvider  = EntitlementPrefix + "PUB_EAA_Provider"
)

// The SD-JWT VC format, and its name before OpenID4VP 1.0, which registrars may still write.
const (
	formatSDJWT       = "dc+sd-jwt"
	formatLegacySDJWT = "vc+sd-jwt"
)

// Encodings of a certificate in the data of a verifier_info entry.
const (
	// EncodingBase64URL is the base64url encoding of the compact JWS (TS 119 472-2 RO-16), the default.
	EncodingBase64URL = "base64url"
	// EncodingJWS is the compact JWS as is, for wallets that read it so.
	EncodingJWS = "jws"
)

// maxValidity is the longest validity TS 119 475 GEN-5.2.4-08 recommends.
const maxValidity = 366 * 24 * time.Hour

// clockSkew tolerates an iat slightly in the future.
const clockSkew = time.Minute

// oidOrganizationIdentifier is the organizationIdentifier attribute (X.520, ETSI EN 319 412-1).
var oidOrganizationIdentifier = asn1.ObjectIdentifier{2, 5, 4, 97}

// ErrInvalid is returned for a token that is not a registration certificate.
var ErrInvalid = errors.New("invalid registration certificate")

// Role says who a registration certificate registers.
type Role string

// Roles.
const (
	// RoleVerifier is a wallet-relying party that requests presentations.
	RoleVerifier Role = "verifier"
	// RoleIssuer is a PID or attestation provider.
	RoleIssuer Role = "issuer"
)

// State is the outcome of one check.
type State string

// States.
const (
	StateOK      State = "ok"
	StateWarning State = "warning"
	StateError   State = "error"
)

// Check names, in report order.
const (
	CheckFormat      = "format"
	CheckSignature   = "signature"
	CheckTrust       = "trust"
	CheckValidity    = "validity"
	CheckStatus      = "status"
	CheckSubject     = "subject"
	CheckEntitlement = "entitlement"
	CheckCoverage    = "coverage"
)

// Reasons say why a check warned or failed, or what it did not check. Clients key their own text on a reason
// and its params, so they can show it in the user's language; Message is the English text for logs and API
// errors.
const (
	ReasonUnreadable               = "unreadable"
	ReasonLegacyType               = "legacyType"
	ReasonNoChain                  = "noChain"
	ReasonBadSignature             = "badSignature"
	ReasonTrustDeferred            = "trustDeferred"
	ReasonNoTrustedProvider        = "noTrustedProvider"
	ReasonUntrustedChain           = "untrustedChain"
	ReasonIssuedAtMissing          = "issuedAtMissing"
	ReasonIssuedInFuture           = "issuedInFuture"
	ReasonExpired                  = "expired"
	ReasonValidityTooLong          = "validityTooLong"
	ReasonNoStatusList             = "noStatusList"
	ReasonStatusSkipped            = "statusSkipped"
	ReasonNoStatusClient           = "noStatusClient"
	ReasonStatusUnavailable        = "statusUnavailable"
	ReasonRevoked                  = "revoked"
	ReasonSuspended                = "suspended"
	ReasonUnknownStatus            = "unknownStatus"
	ReasonSubjectMissing           = "subjectMissing"
	ReasonNoOrganizationIdentifier = "noOrganizationIdentifier"
	ReasonSubjectMismatch          = "subjectMismatch"
	ReasonEntitlementsMissing      = "entitlementsMissing"
	ReasonNoRoleEntitlement        = "noRoleEntitlement"
	ReasonNotRegistered            = "notRegistered"
	ReasonOfferedNotRegistered     = "offeredNotRegistered"
)

// Check is the outcome of one check. A check that passed plainly has no reason.
type Check struct {
	Check  string `json:"check"`
	State  State  `json:"state"`
	Reason string `json:"reason,omitempty"`
	// Params are the values the reason's text names, such as an expiry date.
	Params  map[string]string `json:"params,omitempty"`
	Message string            `json:"message,omitempty"`
}

// passed is a check that passed with nothing to say.
func passed(check string) Check {
	return Check{Check: check, State: StateOK}
}

// noted is a check with its reason, the English text, and the values the reason names as key, value pairs.
// A pair with an empty value is left out.
func noted(check string, state State, reason, message string, params ...string) Check {
	c := Check{Check: check, State: state, Reason: reason, Message: message}
	for i := 0; i+1 < len(params); i += 2 {
		if params[i+1] == "" {
			continue
		}
		if c.Params == nil {
			c.Params = make(map[string]string, len(params)/2)
		}
		c.Params[params[i]] = params[i+1]
	}
	return c
}

// Report lists the checks run on a certificate, in a fixed order.
type Report []Check

// HasErrors reports whether a check failed.
func (r Report) HasErrors() bool {
	for _, c := range r {
		if c.State == StateError {
			return true
		}
	}
	return false
}

// Failed returns the failed checks.
func (r Report) Failed() []Check {
	var out []Check
	for _, c := range r {
		if c.State == StateError {
			out = append(out, c)
		}
	}
	return out
}

// Warnings returns the checks that passed with a warning.
func (r Report) Warnings() []Check {
	var out []Check
	for _, c := range r {
		if c.State == StateWarning {
			out = append(out, c)
		}
	}
	return out
}

// Get returns the named check, and whether it ran.
func (r Report) Get(name string) (Check, bool) {
	for _, c := range r {
		if c.Check == name {
			return c, true
		}
	}
	return Check{}, false
}

// Summary describes checks as "name (message)" joined by "; ".
func Summary(checks []Check) string {
	parts := make([]string, 0, len(checks))
	for _, c := range checks {
		if c.Message == "" {
			parts = append(parts, c.Check)
			continue
		}
		parts = append(parts, c.Check+" ("+c.Message+")")
	}
	return strings.Join(parts, "; ")
}

// LocalizedText is a text in one language, such as a purpose.
type LocalizedText struct {
	Lang  string `json:"lang"`
	Value string `json:"value"`
}

// ClaimPath selects a claim (OpenID4VP claims path pointer): string segments name object members, a
// number an array element and null every element. For an mdoc the path is the namespace and the element.
type ClaimPath struct {
	Path []interface{} `json:"path"`
}

// Credential is a credential a certificate registers: requested by a verifier (credentials) or issued by
// a provider (provides_attestations). No claim registers every claim of the credential.
type Credential struct {
	Format string         `json:"format"`
	Meta   CredentialMeta `json:"meta"`
	Claim  []ClaimPath    `json:"claim,omitempty"`
}

// CredentialMeta names the type of a registered credential, as a DCQL credential query does: the vct
// values of an SD-JWT VC, or the doctype of an mdoc.
type CredentialMeta struct {
	VCTValues    []string `json:"vct_values,omitempty"`
	DoctypeValue string   `json:"doctype_value,omitempty"`
}

// names reports whether the entry registers the credential type typ.
func (c Credential) names(typ string) bool {
	return slices.Contains(c.Meta.VCTValues, typ) || (c.Meta.DoctypeValue != "" && c.Meta.DoctypeValue == typ)
}

// Registration is what a certificate registers: the payload claims this package reads (TS 119 475 Annex
// C).
type Registration struct {
	Subject       string          `json:"sub"`
	Name          string          `json:"name"`
	LegalName     string          `json:"sub_ln"`
	GivenName     string          `json:"sub_gn"`
	FamilyName    string          `json:"sub_fn"`
	Country       string          `json:"country"`
	Entitlements  []string        `json:"entitlements"`
	Purpose       []LocalizedText `json:"purpose"`
	Credentials   []Credential    `json:"credentials"`
	Provides      []Credential    `json:"provides_attestations"`
	PrivacyPolicy string          `json:"privacy_policy"`
	InfoURI       string          `json:"info_uri"`
	SupportURI    string          `json:"support_uri"`
	RegistryURI   string          `json:"registry_uri"`
	IntendedUseID string          `json:"intended_use_id"`
	PublicBody    *bool           `json:"public_body"`
}

// Certificate is a decoded registration certificate.
type Certificate struct {
	Registration
	// Raw is the compact JWS.
	Raw string
	// Typ is the typ header.
	Typ      string
	IssuedAt time.Time
	// ExpiresAt is zero when the certificate does not expire.
	ExpiresAt time.Time
	// Status, when set, is where the certificate's status sits.
	Status *statuslist.Reference
	// Chain is the x5c chain, leaf first.
	Chain []*x509.Certificate
	// Claims holds every payload claim, the unknown ones included.
	Claims map[string]interface{}

	token *attestation.Token
}

// Provider returns the subject distinguished name of the certificate that signed the registration
// certificate (the registrar's); empty when it has no chain.
func (c *Certificate) Provider() string {
	if c == nil || len(c.Chain) == 0 {
		return ""
	}
	return c.Chain[0].Subject.String()
}

// DisplayLegalName returns the legal name, or the given and family names of a natural person.
func (c *Certificate) DisplayLegalName() string {
	if c.LegalName != "" {
		return c.LegalName
	}
	return strings.TrimSpace(c.GivenName + " " + c.FamilyName)
}

// Parse decodes a registration certificate without checking it. It fails when the input is no compact JWS
// with a JSON payload, its typ is not a registration certificate type, or a claim it reads, its x5c or its
// status has another shape than TS 119 475 gives it. Claims it does not read are kept, not refused.
func Parse(jws string) (*Certificate, error) {
	jws = strings.TrimSpace(jws)
	tok, err := attestation.Decode(jws)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	typ := tok.Typ()
	if typ != TypWRP && typ != TypLegacy {
		return nil, fmt.Errorf("%w: typ must be %s", ErrInvalid, TypWRP)
	}
	cert := &Certificate{Raw: jws, Typ: typ, Claims: tok.Payload, token: tok}
	if tok.HasX5C() {
		if cert.Chain, err = tok.Chain(); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	raw, err := json.Marshal(tok.Payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if err := json.Unmarshal(raw, &cert.Registration); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if t, ok := tok.Time("iat"); ok {
		cert.IssuedAt = t
	}
	if t, ok := tok.Time("exp"); ok {
		cert.ExpiresAt = t
	}
	if status, present := tok.Payload["status"]; present {
		ref, err := statuslist.ParseReference(status)
		if err != nil {
			return nil, fmt.Errorf("%w: status: %w", ErrInvalid, err)
		}
		cert.Status = ref
	}
	return cert, nil
}

// StatusChecker reads the status of a certificate in its status list, whose token chain verify accepts.
// statuslist.Fetcher satisfies it.
type StatusChecker interface {
	Status(ctx context.Context, ref statuslist.Reference, verify statuslist.ChainVerifier) (uint8, error)
}

// RequestedCredential is a credential a presentation definition requests, with the claim paths it asks
// for. Type is the vct, or the doctype of an mdoc. ID names it in messages.
type RequestedCredential struct {
	ID     string
	Format string
	Type   string
	Claims [][]string
}

// OfferedCredential is a credential configuration an issuer offers. ID is its handle.
type OfferedCredential struct {
	ID     string
	Format string
	Type   string
}

// Options supply what the checks need from the running server.
type Options struct {
	// Role says whether the certificate registers a verifier or an issuer.
	Role Role
	// TrustedProviders are the trust anchors of providers of registration certificates (registrars). None
	// refuses the certificate, unless DeferTrust is set.
	TrustedProviders []*x509.Certificate
	// DeferTrust leaves the chain and the status unchecked, with warnings, on a server that holds no registrar
	// trust anchors, such as an issuer whose certificate the wallets check.
	DeferTrust bool
	// Now is the time of the checks; time.Now when nil.
	Now func() time.Time
	// Status reads the certificate's status; nil leaves the status unchecked, with a warning.
	Status StatusChecker
	// ExpectedSubject is the access certificate identifier sub must equal: the organizationIdentifier of the
	// verifier's or issuer's signing certificate. Empty leaves sub unchecked, with a warning.
	ExpectedSubject string
	// Requested lists the credentials the verifier requests, for the coverage check.
	Requested []RequestedCredential
	// Offered lists the credential configurations the issuer offers, for the coverage check.
	Offered []OfferedCredential
}

// now returns the time of the checks.
func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// Verify decodes a registration certificate and runs every check on it. The certificate is nil when the
// input cannot be decoded; the report then holds the failed format check alone.
func Verify(ctx context.Context, jws string, opts Options) (*Certificate, Report) {
	cert, err := Parse(jws)
	if err != nil {
		return nil, Report{noted(CheckFormat, StateError, ReasonUnreadable, err.Error(), "detail", err.Error())}
	}
	now := opts.now()
	report := Report{checkFormat(cert)}
	signature := checkSignature(cert)
	report = append(report, signature)
	trust := checkTrust(cert, opts, now)
	report = append(report, trust, checkValidity(cert, now))
	report = append(report, checkStatus(ctx, cert, opts, signature.State == StateError || trust.State != StateOK))
	report = append(report, checkSubject(cert, opts.ExpectedSubject), checkEntitlement(cert, opts.Role))
	if opts.Role == RoleIssuer {
		report = append(report, checkIssuerCoverage(cert, opts.Offered))
	} else {
		report = append(report, checkVerifierCoverage(cert, opts.Requested))
	}
	return cert, report
}

// checkFormat accepts the earlier typ with a warning: registrars may still issue it.
func checkFormat(cert *Certificate) Check {
	if cert.Typ == TypLegacy {
		return noted(CheckFormat, StateWarning, ReasonLegacyType,
			fmt.Sprintf("typ %s is the earlier type; %s is expected", TypLegacy, TypWRP),
			"type", TypLegacy, "expected", TypWRP)
	}
	return passed(CheckFormat)
}

// checkSignature verifies the JWS with the leaf of its x5c chain.
func checkSignature(cert *Certificate) Check {
	if len(cert.Chain) == 0 {
		return noted(CheckSignature, StateError, ReasonNoChain, "the certificate has no x5c chain")
	}
	if err := cert.token.VerifyWithKey(cert.Chain[0].PublicKey); err != nil {
		return noted(CheckSignature, StateError, ReasonBadSignature, err.Error(), "detail", err.Error())
	}
	return passed(CheckSignature)
}

// checkTrust requires the chain to reach a trusted provider of registration certificates (ARF: registrars of
// wallet-relying parties; ETSI TS 119 475). With none configured nothing can vouch for the certificate, so it is
// refused: otherwise a self-signed certificate would be accepted and sent to wallets as if a registrar had
// issued it.
// A server that holds no trust anchors defers the check to the wallets.
func checkTrust(cert *Certificate, opts Options, now time.Time) Check {
	if len(cert.Chain) == 0 {
		return noted(CheckTrust, StateError, ReasonNoChain, "the certificate has no x5c chain")
	}
	if opts.DeferTrust {
		return noted(CheckTrust, StateWarning, ReasonTrustDeferred,
			"not checked here: the server holds no registrar trust anchors, so the wallet checks the chain")
	}
	providers := opts.TrustedProviders
	if len(providers) == 0 {
		return noted(CheckTrust, StateError, ReasonNoTrustedProvider,
			"no trusted provider of registration certificates is configured")
	}
	if _, err := verifyChain(cert.Chain, providers, now); err != nil {
		return noted(CheckTrust, StateError, ReasonUntrustedChain,
			"the chain does not reach a trusted provider of registration certificates: "+err.Error(),
			"detail", err.Error())
	}
	return passed(CheckTrust)
}

// checkValidity refuses a certificate not yet issued or expired, and warns about one valid for longer than
// TS 119 475 allows.
func checkValidity(cert *Certificate, now time.Time) Check {
	if cert.IssuedAt.IsZero() {
		return noted(CheckValidity, StateError, ReasonIssuedAtMissing, "iat is missing")
	}
	if cert.IssuedAt.After(now.Add(clockSkew)) {
		return noted(CheckValidity, StateError, ReasonIssuedInFuture, "iat is in the future")
	}
	if !cert.ExpiresAt.IsZero() {
		if !now.Before(cert.ExpiresAt) {
			expired := cert.ExpiresAt.UTC().Format(time.RFC3339)
			return noted(CheckValidity, StateError, ReasonExpired, "expired on "+expired, "expiresAt", expired)
		}
		if cert.ExpiresAt.Sub(cert.IssuedAt) > maxValidity {
			return noted(CheckValidity, StateWarning, ReasonValidityTooLong,
				"valid for more than 12 months (TS 119 475 GEN-5.2.4-08)")
		}
	}
	return passed(CheckValidity)
}

// checkStatus refuses a revoked or suspended certificate. An unreachable status list is a warning: the
// registrar's outage should not stop a relying party. untrusted skips the check, which would only fetch
// a list for a certificate refused or whose chain was not checked.
func checkStatus(ctx context.Context, cert *Certificate, opts Options, untrusted bool) Check {
	if cert.Status == nil {
		return noted(CheckStatus, StateOK, ReasonNoStatusList, "the certificate has no status list")
	}
	if untrusted {
		return noted(CheckStatus, StateWarning, ReasonStatusSkipped,
			"not checked: the certificate's signature or chain was not verified")
	}
	if opts.Status == nil {
		return noted(CheckStatus, StateWarning, ReasonNoStatusClient, "not checked: no status list client")
	}
	verify := statusVerifier(opts.TrustedProviders)
	status, err := opts.Status.Status(ctx, *cert.Status, verify)
	if err != nil {
		return noted(CheckStatus, StateWarning, ReasonStatusUnavailable,
			"the status list is unavailable: "+err.Error(), "detail", err.Error())
	}
	switch status {
	case statuslist.Valid:
		return passed(CheckStatus)
	case statuslist.Invalid:
		return noted(CheckStatus, StateError, ReasonRevoked, "revoked")
	case statuslist.Suspended:
		return noted(CheckStatus, StateError, ReasonSuspended, "suspended")
	default:
		value := fmt.Sprintf("0x%02x", status)
		return noted(CheckStatus, StateError, ReasonUnknownStatus, "status "+value, "status", value)
	}
}

// statusVerifier accepts a status list token whose chain reaches the trusted providers. It runs only for a
// certificate whose own chain reached them, so the providers are never empty here.
func statusVerifier(providers []*x509.Certificate) statuslist.ChainVerifier {
	return func(chain []*x509.Certificate, now time.Time) (*x509.Certificate, error) {
		if len(chain) == 0 {
			return nil, errors.New("empty x5c chain")
		}
		for _, a := range providers {
			if chain[0].Equal(a) {
				return chain[0], nil
			}
		}
		return verifyChain(chain, providers, now)
	}
}

// checkSubject binds the certificate to the party that uses it: sub must be the organizationIdentifier of
// its access certificate.
func checkSubject(cert *Certificate, expected string) Check {
	if cert.Subject == "" {
		return noted(CheckSubject, StateError, ReasonSubjectMissing, "sub is missing")
	}
	if expected == "" {
		return noted(CheckSubject, StateWarning, ReasonNoOrganizationIdentifier,
			"the access certificate has no organizationIdentifier; sub was not compared")
	}
	if cert.Subject != expected {
		return noted(CheckSubject, StateError, ReasonSubjectMismatch,
			fmt.Sprintf("sub %q differs from the access certificate identifier %q", cert.Subject, expected),
			"subject", cert.Subject, "expected", expected)
	}
	return passed(CheckSubject)
}

// checkEntitlement requires an entitlement of the role, by URI or by its last segment.
func checkEntitlement(cert *Certificate, role Role) Check {
	if len(cert.Entitlements) == 0 {
		return noted(CheckEntitlement, StateError, ReasonEntitlementsMissing, "entitlements is missing")
	}
	wanted := []string{EntitlementServiceProvider}
	if role == RoleIssuer {
		wanted = []string{EntitlementPIDProvider, EntitlementQEAAProvider, EntitlementNonQEAAProvider,
			EntitlementPubEAAProvider}
	}
	for _, e := range cert.Entitlements {
		for _, w := range wanted {
			if e == w || e == strings.TrimPrefix(w, EntitlementPrefix) {
				return passed(CheckEntitlement)
			}
		}
	}
	names := make([]string, 0, len(wanted))
	for _, w := range wanted {
		names = append(names, strings.TrimPrefix(w, EntitlementPrefix))
	}
	return noted(CheckEntitlement, StateError, ReasonNoRoleEntitlement,
		"none of the entitlements is "+strings.Join(names, ", "), "entitlements", strings.Join(names, ", "))
}

// checkVerifierCoverage requires every requested credential, and each claim requested of it, to be
// registered. The missing param lists the missing credentials, and the missing claims as "path (credential)",
// in no particular language so that a translated text can hold it.
func checkVerifierCoverage(cert *Certificate, requested []RequestedCredential) Check {
	var missing, items []string
	for _, r := range requested {
		entries := matching(cert.Credentials, r.Format, r.Type)
		label := r.Type
		if r.ID != "" {
			label = r.ID + " (" + r.Type + ")"
		}
		if len(entries) == 0 {
			missing = append(missing, "credential "+label)
			items = append(items, label)
			continue
		}
		for _, claim := range r.Claims {
			if !covered(entries, claim) {
				path := strings.Join(claim, ".")
				missing = append(missing, "claim "+path+" of "+label)
				items = append(items, path+" ("+label+")")
			}
		}
	}
	if len(missing) > 0 {
		return noted(CheckCoverage, StateError, ReasonNotRegistered,
			"requested but not registered: "+strings.Join(missing, ", "),
			"missing", strings.Join(items, ", "))
	}
	return passed(CheckCoverage)
}

// checkIssuerCoverage warns when the issuer offers a credential its certificate does not list: issuance
// goes on, and the wallet decides.
func checkIssuerCoverage(cert *Certificate, offered []OfferedCredential) Check {
	var missing []string
	for _, o := range offered {
		if len(matching(cert.Provides, o.Format, o.Type)) == 0 {
			missing = append(missing, o.ID+" ("+o.Type+")")
		}
	}
	if len(missing) > 0 {
		return noted(CheckCoverage, StateWarning, ReasonOfferedNotRegistered,
			"offered but not registered: "+strings.Join(missing, ", "), "missing", strings.Join(missing, ", "))
	}
	return passed(CheckCoverage)
}

// matching returns the registered credentials of the format and type.
func matching(registered []Credential, format, typ string) []Credential {
	var out []Credential
	for _, c := range registered {
		if normalizeFormat(c.Format) != normalizeFormat(format) {
			continue
		}
		if c.names(typ) {
			out = append(out, c)
		}
	}
	return out
}

// normalizeFormat gives the SD-JWT VC format one name.
func normalizeFormat(format string) string {
	switch format {
	case "", formatLegacySDJWT:
		return formatSDJWT
	default:
		return format
	}
}

// covered reports whether a registered entry covers the claim: an entry without claims covers all, and a
// registered path covers itself and every claim inside it.
func covered(entries []Credential, claim []string) bool {
	for _, e := range entries {
		if len(e.Claim) == 0 {
			return true
		}
		for _, registered := range e.Claim {
			if pathCovers(registered.Path, claim) {
				return true
			}
		}
	}
	return false
}

// pathCovers reports whether the registered path selects the claim or an object that holds it.
func pathCovers(registered []interface{}, claim []string) bool {
	if len(registered) == 0 || len(registered) > len(claim) {
		return false
	}
	for i, segment := range registered {
		switch s := segment.(type) {
		case nil:
			// null selects every array element.
		case string:
			if s != claim[i] {
				return false
			}
		case float64:
			if fmt.Sprintf("%d", int64(s)) != claim[i] {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// OrganizationIdentifier returns the organizationIdentifier (2.5.4.97) of a certificate's subject; empty
// when it has none.
func OrganizationIdentifier(cert *x509.Certificate) string {
	if cert == nil {
		return ""
	}
	for _, name := range cert.Subject.Names {
		if name.Type.Equal(oidOrganizationIdentifier) {
			if s, ok := name.Value.(string); ok {
				return s
			}
		}
	}
	return ""
}

// EncodeData encodes a certificate as the data of a verifier_info entry: base64url of the compact JWS
// (TS 119 472-2 RO-16), or the JWS itself when encoding is EncodingJWS.
func EncodeData(jws, encoding string) string {
	if encoding == EncodingJWS {
		return jws
	}
	return base64.RawURLEncoding.EncodeToString([]byte(jws))
}

// verifyChain verifies a chain, leaf first, against anchors at now and returns the leaf.
func verifyChain(chain, anchors []*x509.Certificate, now time.Time) (*x509.Certificate, error) {
	roots := x509.NewCertPool()
	for _, a := range anchors {
		roots.AddCert(a)
	}
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	if _, err := chain[0].Verify(x509.VerifyOptions{
		Roots: roots, Intermediates: inter, CurrentTime: now,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, err
	}
	return chain[0], nil
}

// Info is the decoded summary of a registration certificate with the report of its checks, as the
// management API returns it beside the stored certificate.
type Info struct {
	Subject              string          `json:"subject,omitempty"`
	Name                 string          `json:"name,omitempty"`
	LegalName            string          `json:"legalName,omitempty"`
	Country              string          `json:"country,omitempty"`
	Entitlements         []string        `json:"entitlements,omitempty"`
	Purpose              []LocalizedText `json:"purpose,omitempty"`
	Credentials          []Credential    `json:"credentials,omitempty"`
	ProvidesAttestations []Credential    `json:"providesAttestations,omitempty"`
	PrivacyPolicy        string          `json:"privacyPolicy,omitempty"`
	InfoURI              string          `json:"infoUri,omitempty"`
	SupportURI           string          `json:"supportUri,omitempty"`
	IntendedUseID        string          `json:"intendedUseId,omitempty"`
	// IssuedAt and ExpiresAt are RFC 3339 times; ExpiresAt is empty when the certificate does not expire.
	IssuedAt  string `json:"issuedAt,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	// Provider is the subject distinguished name of the certificate that signed it (the registrar's).
	Provider string `json:"provider,omitempty"`
	Report   Report `json:"report"`
}

// Describe summarizes a certificate and its report. cert is nil when the certificate could not be decoded:
// the summary then holds the report alone.
func Describe(cert *Certificate, report Report) *Info {
	if report == nil {
		report = Report{}
	}
	info := &Info{Report: report}
	if cert == nil {
		return info
	}
	info.Subject = cert.Subject
	info.Name = cert.Name
	info.LegalName = cert.DisplayLegalName()
	info.Country = cert.Country
	info.Entitlements = cert.Entitlements
	info.Purpose = cert.Purpose
	info.Credentials = cert.Credentials
	info.ProvidesAttestations = cert.Provides
	info.PrivacyPolicy = cert.PrivacyPolicy
	info.InfoURI = cert.InfoURI
	info.SupportURI = cert.SupportURI
	info.IntendedUseID = cert.IntendedUseID
	if !cert.IssuedAt.IsZero() {
		info.IssuedAt = cert.IssuedAt.UTC().Format(time.RFC3339)
	}
	if !cert.ExpiresAt.IsZero() {
		info.ExpiresAt = cert.ExpiresAt.UTC().Format(time.RFC3339)
	}
	info.Provider = cert.Provider()
	return info
}
