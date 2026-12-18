// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package verifier

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/jose/sdjwt"
	"github.com/thunder-id/thunderid/internal/vc/truststore"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// FormatSDJWTVC is the credential format identifier for SD-JWT VC.
const FormatSDJWTVC = "dc+sd-jwt"

// nonDisclosableClaims lists the SD-JWT VC claims that, with their subclaims, must not be
// selectively disclosed.
var nonDisclosableClaims = []string{"iss", "nbf", "exp", "cnf", "vct", "vct#integrity", "aka_vcts", "status"}

// sdjwtVCVerifier verifies SD-JWT VC presentations whose issuer is identified by an x5c chain.
type sdjwtVCVerifier struct {
	trust truststore.TrustStoreInterface
	cfg   Config
}

var _ providers.VCVerifierProvider = (*sdjwtVCVerifier)(nil)

// newSDJWTVCVerifier creates an SD-JWT VC verifier that validates issuer chains against trust.
func newSDJWTVCVerifier(trust truststore.TrustStoreInterface, cfg Config) *sdjwtVCVerifier {
	return &sdjwtVCVerifier{trust: trust, cfg: cfg}
}

// VPFormatParams returns the signature algorithms advertised for the issuer-signed and key binding JWTs.
func (v *sdjwtVCVerifier) VPFormatParams() map[string]interface{} {
	return map[string]interface{}{
		"sd-jwt_alg_values": []string{"ES256", "EdDSA"},
		"kb-jwt_alg_values": []string{"ES256", "EdDSA"},
	}
}

// Verify parses and verifies an SD-JWT VC presentation: the dc+sd-jwt typ, issuer trust and
// signature, the issuer identifier (iss bound to the issuer certificate, or inferred from it when
// iss is absent), disclosures, that no claim that must not be selectively disclosed was disclosed,
// the credential validity period, key binding against params.Nonce, that the credential has a vct
// and it is one of the credential query's vct_values when set, that every disclosure was
// requested by the query, and that every present claim the query constrains with values holds one
// of them.
func (v *sdjwtVCVerifier) Verify(
	_ context.Context, presentation json.RawMessage, params providers.VCVerifierParams,
) (providers.VerifiedCredential, error) {
	var credential string
	if err := json.Unmarshal(presentation, &credential); err != nil {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: SD-JWT VC presentation must be a JSON string",
			ErrInvalidCredential)
	}
	p, err := sdjwt.Parse(credential)
	if err != nil {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	header, err := jws.DecodeHeader(p.IssuerJWT)
	if err != nil {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	if typ, _ := header["typ"].(string); typ != FormatSDJWTVC {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: unexpected typ %q", ErrInvalidCredential, typ)
	}

	chain, err := x5cChain(header)
	if err != nil {
		return providers.VerifiedCredential{}, err
	}
	issuerLeaf := chain[0]
	if params.EnforceTrustedIssuer {
		issuerLeaf, err = v.trust.VerifyChain(chain, time.Now(), params.TrustedAuthorities)
		if err != nil {
			return providers.VerifiedCredential{}, err
		}
	}
	if err := sdjwt.VerifyIssuerSignature(p, issuerLeaf.PublicKey); err != nil {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	// sdjwt.Parse has already decoded the issuer payload, so IssuerClaims cannot fail here.
	issuerClaims, _ := p.IssuerClaims()
	issuer, err := resolveIssuer(issuerClaims, issuerLeaf)
	if err != nil {
		return providers.VerifiedCredential{}, err
	}

	cred, err := sdjwt.ResolveDisclosures(p)
	if err != nil {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	if err := verifyNonDisclosableClaims(cred.DisclosedPaths); err != nil {
		return providers.VerifiedCredential{}, err
	}
	if err := sdjwt.VerifyValidity(cred, sdjwt.VerifyOptions{Leeway: v.cfg.Leeway,
		RequireExpClaim: v.cfg.RequireExpClaim}); err != nil {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
	}
	if err := verifyDisclosures(cred.DisclosedPaths, params.CredentialQuery); err != nil {
		return providers.VerifiedCredential{}, err
	}
	if err := verifyClaimValues(cred.Claims, params.CredentialQuery); err != nil {
		return providers.VerifiedCredential{}, err
	}

	if params.EnforceKeyBinding || p.HasKeyBinding() {
		if err := sdjwt.VerifyKeyBinding(p, cred, sdjwt.VerifyOptions{
			ExpectedAudience: params.Audience,
			ExpectedNonce:    params.Nonce,
			Leeway:           v.cfg.Leeway,
			MaxIATAge:        v.cfg.KeyBindingMaxAge,
		}); err != nil {
			if errors.Is(err, sdjwt.ErrInvalidVerifyOptions) {
				return providers.VerifiedCredential{}, err
			}
			return providers.VerifiedCredential{}, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
		}
	}

	vct, _ := cred.Claims["vct"].(string)
	if vct == "" {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: credential missing vct", ErrInvalidCredential)
	}
	if meta := params.CredentialQuery.Meta; meta != nil && len(meta.VCTValues) > 0 &&
		!slices.Contains(meta.VCTValues, vct) {
		return providers.VerifiedCredential{}, fmt.Errorf("%w: got %q, want one of %q",
			ErrUnexpectedCredentialType, vct, meta.VCTValues)
	}

	subject, err := resolveSubject(cred.Claims, params.SubjectClaim)
	if err != nil {
		return providers.VerifiedCredential{}, err
	}

	pruneEnclosingDisclosures(cred.Claims, cred.DisclosedPaths, params.CredentialQuery)

	var keyBindingThumbprint string
	if cred.ConfirmationKey != nil {
		if jkt, jktErr := jws.ComputeJKT(cred.ConfirmationKey); jktErr == nil {
			keyBindingThumbprint = jkt
		}
	}
	return providers.VerifiedCredential{
		Format:               FormatSDJWTVC,
		Issuer:               issuer,
		Type:                 []string{vct},
		Subject:              subject,
		Claims:               cred.Claims,
		KeyBindingThumbprint: keyBindingThumbprint,
	}, nil
}

// resolveSubject returns the holder identifier held at the dotted claim path subjectClaim. A
// configured subjectClaim that is absent, or not a non-empty string, fails verification. When
// subjectClaim is empty, the sub claim is used if present; otherwise the subject is left empty.
func resolveSubject(claims map[string]interface{}, subjectClaim string) (string, error) {
	if subjectClaim == "" {
		sub, _ := claims["sub"].(string)
		return sub, nil
	}
	var value interface{} = claims
	for _, segment := range strings.Split(subjectClaim, ".") {
		obj, ok := value.(map[string]interface{})
		if !ok {
			return "", fmt.Errorf("%w: %s", ErrMissingSubjectClaim, subjectClaim)
		}
		value = obj[segment]
	}
	subject, ok := value.(string)
	if !ok || subject == "" {
		return "", fmt.Errorf("%w: %s", ErrMissingSubjectClaim, subjectClaim)
	}
	return subject, nil
}

// verifyNonDisclosableClaims rejects a disclosure of any of nonDisclosableClaims or their subclaims.
func verifyNonDisclosableClaims(disclosed []string) error {
	for _, path := range disclosed {
		if slices.ContainsFunc(nonDisclosableClaims, func(claim string) bool { return pathContains(claim, path) }) {
			return fmt.Errorf("%w: claim %s must not be selectively disclosed", ErrInvalidCredential, path)
		}
	}
	return nil
}

// verifyDisclosures rejects disclosures that the credential query did not request. A disclosure is
// requested when its path is a requested claim path, lies under one (a nested disclosure inside a
// requested object), or lies above one (the enclosing object that must be disclosed to reveal the
// requested claim). A query without claims requests none in particular, so any disclosure is accepted.
func verifyDisclosures(disclosed []string, credentialQuery providers.DCQLCredentialQuery) error {
	if len(credentialQuery.Claims) == 0 {
		return nil
	}
	requested := make([]string, 0, len(credentialQuery.Claims))
	for _, claim := range credentialQuery.Claims {
		requested = append(requested, requestedPath(claim.Path))
	}
	for _, path := range disclosed {
		if !slices.ContainsFunc(requested, func(r string) bool {
			return pathContains(r, path) || pathContains(path, r)
		}) {
			return fmt.Errorf("%w: %s", ErrUnrequestedClaim, path)
		}
	}
	return nil
}

// verifyClaimValues rejects a credential holding a claim, constrained by the credential query to a
// set of values, whose value matches none of them. An absent claim is left to the check of the query's
// mandatory claims.
func verifyClaimValues(claims map[string]interface{}, credentialQuery providers.DCQLCredentialQuery) error {
	for _, claim := range credentialQuery.Claims {
		if len(claim.Values) == 0 {
			continue
		}
		value, ok := lookupClaimValue(claims, claim.Path)
		if !ok {
			continue
		}
		if !slices.ContainsFunc(claim.Values, func(allowed interface{}) bool {
			return claimValueEqual(value, allowed)
		}) {
			return fmt.Errorf("%w: %s", ErrUnexpectedClaimValue, requestedPath(claim.Path))
		}
	}
	return nil
}

// lookupClaimValue resolves a DCQL claim path against the nested claims the same way the check of
// the query's mandatory claims does: string segments select object members and integer segments
// select array elements.
func lookupClaimValue(claims map[string]interface{}, path []interface{}) (interface{}, bool) {
	if len(path) == 0 {
		return nil, false
	}
	var current interface{} = claims
	for _, seg := range path {
		switch s := seg.(type) {
		case string:
			obj, ok := current.(map[string]interface{})
			if !ok {
				return nil, false
			}
			if current, ok = obj[s]; !ok {
				return nil, false
			}
		default:
			idx, ok := claimPathIndex(s)
			if !ok {
				return nil, false
			}
			arr, ok := current.([]interface{})
			if !ok || idx < 0 || idx >= len(arr) {
				return nil, false
			}
			current = arr[idx]
		}
	}
	return current, true
}

// claimPathIndex converts a DCQL array index segment to an int. A query decoded from JSON carries
// its indices as float64 or json.Number, so whole-number values of those types are accepted too.
func claimPathIndex(seg interface{}) (int, bool) {
	switch s := seg.(type) {
	case int:
		return s, true
	case float64:
		if s != math.Trunc(s) {
			return 0, false
		}
		return int(s), true
	case json.Number:
		i, err := s.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

// claimValueEqual reports whether a claim value equals an allowed DCQL value, which is a string,
// number or boolean. Presentation definitions can only hold allowed values as strings, so an allowed
// string also matches a boolean or number claim by its string form. Otherwise the type must match.
func claimValueEqual(value, allowed interface{}) bool {
	switch a := allowed.(type) {
	case string:
		switch v := value.(type) {
		case string:
			return v == a
		case bool:
			return strconv.FormatBool(v) == a
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64) == a
		default:
			return false
		}
	case bool:
		v, ok := value.(bool)
		return ok && v == a
	}
	a, ok := claimValueNumber(allowed)
	if !ok {
		return false
	}
	v, ok := claimValueNumber(value)
	return ok && v == a
}

// claimValueNumber returns n as a float64 when it is a number, as decoded from JSON or set in Go.
func claimValueNumber(n interface{}) (float64, bool) {
	switch v := n.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

// pruneEnclosingDisclosures removes unrequested members from each disclosed object that was accepted
// only because it encloses a requested claim, so disclosing a parent object does not reveal its
// unrequested children. A query without claims requests none in particular, so nothing is removed.
func pruneEnclosingDisclosures(
	claims map[string]interface{}, disclosed []string, credentialQuery providers.DCQLCredentialQuery,
) {
	if len(credentialQuery.Claims) == 0 {
		return
	}
	requested := make([]string, 0, len(credentialQuery.Claims))
	for _, claim := range credentialQuery.Claims {
		requested = append(requested, requestedPath(claim.Path))
	}
	for _, path := range disclosed {
		if slices.ContainsFunc(requested, func(r string) bool { return pathContains(r, path) }) {
			continue
		}
		// requestedPath ends at the first array segment, so an enclosing disclosure is always an
		// object member path.
		var value interface{} = claims
		for _, segment := range strings.Split(path, ".") {
			obj, ok := value.(map[string]interface{})
			if !ok {
				value = nil
				break
			}
			value = obj[segment]
		}
		if obj, ok := value.(map[string]interface{}); ok {
			pruneObject(obj, path, requested)
		}
	}
}

// pruneObject removes the members of obj, held at path, that are neither requested, under a
// requested path, nor enclosing one. Enclosing members are pruned in turn.
func pruneObject(obj map[string]interface{}, path string, requested []string) {
	for key, value := range obj {
		child := path + "." + key
		if slices.ContainsFunc(requested, func(r string) bool { return pathContains(r, child) }) {
			continue
		}
		if !slices.ContainsFunc(requested, func(r string) bool { return pathContains(child, r) }) {
			delete(obj, key)
			continue
		}
		nested, ok := value.(map[string]interface{})
		if !ok {
			delete(obj, key)
			continue
		}
		pruneObject(nested, child, requested)
	}
}

// requestedPath renders the leading object member segments of a DCQL claim path in the dotted form
// used for disclosure paths. An array segment (an index or null) ends the path there, so everything
// under the array counts as requested.
func requestedPath(path []interface{}) string {
	parts := make([]string, 0, len(path))
	for _, seg := range path {
		name, ok := seg.(string)
		if !ok {
			break
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ".")
}

// pathContains reports whether path equals ancestor or lies under it, as an object member
// (ancestor.x) or an array element (ancestor[i]). An empty ancestor contains every path.
func pathContains(ancestor, path string) bool {
	if ancestor == "" || path == ancestor {
		return true
	}
	return strings.HasPrefix(path, ancestor+".") || strings.HasPrefix(path, ancestor+"[")
}

// resolveIssuer returns the issuer identifier of a credential whose issuer certificate is cert. A
// present iss must be a non-empty string bound to cert. An absent iss is inferred from cert: its
// first URI SAN, otherwise its first DNS SAN as a dns URI (RFC 4501).
func resolveIssuer(claims map[string]any, cert *x509.Certificate) (string, error) {
	raw, present := claims["iss"]
	if !present {
		if len(cert.URIs) > 0 {
			return cert.URIs[0].String(), nil
		}
		if len(cert.DNSNames) > 0 {
			return "dns:" + cert.DNSNames[0], nil
		}
		return "", fmt.Errorf("%w: credential missing iss and issuer certificate has no SAN to infer it from",
			ErrInvalidCredential)
	}
	iss, ok := raw.(string)
	if !ok || iss == "" {
		return "", fmt.Errorf("%w: iss must be a non-empty string", ErrInvalidCredential)
	}
	if !issuerBoundToCertificate(iss, cert) {
		return "", fmt.Errorf("%w: iss %q is not bound to the issuer certificate", ErrInvalidCredential, iss)
	}
	return iss, nil
}

// issuerBoundToCertificate reports whether iss names the subject of cert through a Subject
// Alternative Name: a DNS name in the dns URI scheme (RFC 4501) must match a DNS SAN, and any
// other iss must equal a URI SAN.
func issuerBoundToCertificate(iss string, cert *x509.Certificate) bool {
	if name, ok := dnsURIName(iss); ok {
		return slices.ContainsFunc(cert.DNSNames, func(n string) bool {
			return strings.EqualFold(strings.TrimSuffix(n, "."), name)
		})
	}
	return slices.ContainsFunc(cert.URIs, func(u *url.URL) bool { return u.String() == iss })
}

// dnsURIName returns the DNS name of a dns URI (RFC 4501), "dns:name" or "dns://authority/name",
// without a trailing root dot, and reports whether iss is such a URI.
func dnsURIName(iss string) (string, bool) {
	u, err := url.Parse(iss)
	if err != nil || u.Scheme != "dns" {
		return "", false
	}
	name := u.Opaque
	if name == "" {
		name = strings.TrimPrefix(u.Path, "/")
	} else if name, err = url.PathUnescape(name); err != nil {
		return "", false
	}
	name = strings.TrimSuffix(name, ".")
	return name, name != ""
}

// x5cChain extracts the leaf-first DER certificate chain from the issuer JWT's x5c header (RFC 7515).
func x5cChain(header map[string]any) ([]*x509.Certificate, error) {
	raw, ok := header["x5c"].([]any)
	if !ok || len(raw) == 0 {
		return nil, fmt.Errorf("%w: issuer JWT missing x5c header", ErrInvalidCredential)
	}
	chain := make([]*x509.Certificate, 0, len(raw))
	for _, entry := range raw {
		encoded, ok := entry.(string)
		if !ok {
			return nil, fmt.Errorf("%w: malformed x5c entry", ErrInvalidCredential)
		}
		der, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
		}
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidCredential, err)
		}
		chain = append(chain, cert)
	}
	return chain, nil
}
