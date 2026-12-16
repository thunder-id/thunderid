// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/thunder-id/thunderid/internal/openid4vc/conformance"

	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/jose/sdjwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/mdoc"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// OpenID4VCIServiceInterface is the contract for the OpenID4VCI issuer service,
// consumed by the HTTP handler.
type OpenID4VCIServiceInterface interface {
	GetMetadata(ctx context.Context) map[string]interface{}
	// SignedMetadata returns the same metadata as a JWT signed with the issuer key (OpenID4VCI 1.0 section
	// 12.2.3), for a wallet that asks for it.
	SignedMetadata(ctx context.Context) (string, error)
	// OpenCredentialRequest decrypts an encrypted credential request and reads the encryption it asks for
	// the response, which is nil for an unencrypted one (OpenID4VCI 1.0 section 8.2).
	OpenCredentialRequest(ctx context.Context, body []byte, contentType string) ([]byte, *ResponseEncryption, error)
	// SealCredentialResponse encrypts a credential response as the wallet asked, as a compact JWE.
	SealCredentialResponse(ctx context.Context, response *CredentialResponse, to *ResponseEncryption) (string, error)
	GenerateCredentialOffer(ctx context.Context, configID string) (map[string]interface{}, string, error)
	GetCredentialOffer(ctx context.Context, id string) (map[string]interface{}, error)
	GenerateNonce(ctx context.Context) (string, error)
	IssueCredential(ctx context.Context, accessToken string, body []byte) (*CredentialResponse, error)
	CreatePreAuthorizedOffer(ctx context.Context, req PreAuthorizedOfferRequest) (*PreAuthorizedOfferResponse, error)
	StatusListToken(ctx context.Context, listID string) (string, time.Duration, error)
	StatusListTokenCWT(ctx context.Context, listID string) ([]byte, time.Duration, error)
	ListIssuedCredentials(ctx context.Context, userID string) ([]IssuedCredentialStatus, error)
	SetCredentialStatus(ctx context.Context, id, status string) (*IssuedCredentialStatus, error)
}

var _ OpenID4VCIServiceInterface = (*openid4vciService)(nil)

// templateProperty is the inbound-client property holding the application template identifier.
// It mirrors the key the application service persists (application.propTemplate).
const templateProperty = "template"

// walletTemplates are the application template identifiers assigned to OpenID4VCI wallet
// applications. Credential issuance is restricted to clients registered under one of these.
var walletTemplates = []string{"wallet", "wallet-embedded"}

// openid4vciService drives the OpenID4VCI issuer: it advertises issuer metadata, issues
// c_nonces, and issues SD-JWT VCs bound to the holder key after validating the
// access token and holder proof.
type openid4vciService struct {
	cfg            serviceConfig
	cryptoProvider providers.RuntimeCryptoProvider
	signingKeyRef  providers.KeyRef
	signingAlg     string
	kid            string
	x5c            []string
	// encryption is the credential endpoint's request and response encryption; nil when disabled.
	encryption     *encryptionSettings
	store          openID4VCIStoreInterface
	tokenValidator tokenservice.TokenValidatorInterface
	userService    user.UserServiceInterface
	creds          credential.CredentialConfigurationServiceInterface
	actors         providers.ActorProvider
	authz          sysauthz.SystemAuthorizationServiceInterface
	// preAuthCodes holds pre-authorized codes; nil when the pre-authorized_code grant is not allowed.
	preAuthCodes preauthcode.StoreInterface
	// bus receives the audit events of offer creation.
	bus eventbus.EventBusInterface
	// statuses records issued credentials' positions in status lists; nil while status lists are off.
	statuses statusStoreInterface
	// statusTokens caches signed status list tokens by deployment and list id.
	statusTokens sync.Map
	// txCodeNotifier sends transaction codes by SMS or email; nil when notifications are not available.
	txCodeNotifier txCodeNotifier
	// txCodeRenderer renders the transaction code templates; nil when templates are not available.
	txCodeRenderer txCodeRenderer
	// registration remembers the last registration certificate coverage check.
	registration registrationCoverage
}

// newOpenID4VCIService creates an OpenID4VCI issuer engine.
func newOpenID4VCIService(
	cfg serviceConfig,
	cryptoProvider providers.RuntimeCryptoProvider, signingKeyRef providers.KeyRef,
	signingAlg, kid string, x5c []string,
	store openID4VCIStoreInterface,
	tokenValidator tokenservice.TokenValidatorInterface, userService user.UserServiceInterface,
	creds credential.CredentialConfigurationServiceInterface,
	actors providers.ActorProvider,
	authz sysauthz.SystemAuthorizationServiceInterface,
	preAuthCodes preauthcode.StoreInterface,
	bus eventbus.EventBusInterface,
) (OpenID4VCIServiceInterface, error) {
	if cryptoProvider == nil || store == nil ||
		tokenValidator == nil || userService == nil || creds == nil || actors == nil || authz == nil {
		return nil, fmt.Errorf("%w: required issuer dependencies are missing", ErrPolicy)
	}
	if cfg.CredentialIssuer == "" {
		return nil, fmt.Errorf("%w: credential_issuer is required", ErrPolicy)
	}
	return &openid4vciService{
		cfg:            cfg,
		cryptoProvider: cryptoProvider,
		signingKeyRef:  signingKeyRef,
		signingAlg:     signingAlg,
		kid:            kid,
		x5c:            x5c,
		store:          store,
		tokenValidator: tokenValidator,
		userService:    userService,
		creds:          creds,
		actors:         actors,
		authz:          authz,
		preAuthCodes:   preAuthCodes,
		bus:            bus,
	}, nil
}

const (
	// credentialOfferScheme is the URI scheme wallets handle for credential offers.
	credentialOfferScheme = "openid-credential-offer://" //nolint:gosec
	// haipOfferScheme is the URI scheme HAIP 1.0 names for them (section 4.2).
	haipOfferScheme = "haip-vci://"
	// signedMetadataType is the typ of the signed credential issuer metadata (OpenID4VCI 1.0 section 12.2.3).
	signedMetadataType = "openid4vci-issuer-metadata+jwt"
	// signedMetadataLifetime is how long signed metadata is valid; the metadata changes with the managed
	// credential configurations, so wallets refetch it rather than keep it.
	signedMetadataLifetime = time.Hour
	// defaultOfferTTL bounds how long a stored credential offer is retrievable.
	defaultOfferTTL = 5 * time.Minute
)

// GetMetadata builds the OpenID4VCI credential issuer metadata from the managed
// credential configurations.
func (s *openid4vciService) GetMetadata(ctx context.Context) map[string]interface{} {
	configs, svcErr := s.creds.ListCredentialConfigurations(security.WithRuntimeContext(ctx))
	if svcErr != nil {
		log.GetLogger().Error(ctx, "Failed to list credential configurations for issuer metadata")
	}
	metadata := buildMetadata(s.policy(ctx), configs, func(projectID string) keyAttestationPolicy {
		return s.policy(openid4vc.WithProject(ctx, projectID)).KeyAttestation
	})
	s.addRegistrationCertificate(ctx, metadata, configs)
	if s.encryption != nil {
		s.encryption.addMetadata(metadata)
	}
	return metadata
}

// SignedMetadata returns the credential issuer metadata as a JWT: every metadata parameter is a top-level
// claim, beside the issuer identifier as sub and the issuance and expiry times. Its x5c header lets a wallet
// that trusts the issuer's certificate verify the metadata (OpenID4VCI 1.0 section 12.2.3).
func (s *openid4vciService) SignedMetadata(ctx context.Context) (string, error) {
	claims := s.GetMetadata(ctx)
	now := time.Now()
	claims["sub"] = s.cfg.CredentialIssuer
	claims["iat"] = now.Unix()
	claims["exp"] = now.Add(signedMetadataLifetime).Unix()

	header := map[string]interface{}{"alg": s.signingAlg, "typ": signedMetadataType, "x5c": s.x5c}
	if s.kid != "" {
		header["kid"] = s.kid
	}
	return s.signJWT(ctx, header, claims)
}

// GenerateNonce issues a fresh, single-use c_nonce and records it under the nonce TTL.
func (s *openid4vciService) GenerateNonce(ctx context.Context) (string, error) {
	nonce, err := randomToken()
	if err != nil {
		return "", fmt.Errorf("failed to generate c_nonce: %w", err)
	}
	rec := &nonceRecord{ExpiresAt: time.Now().Add(s.cfg.NonceTTL)}
	if err := s.store.SaveNonce(ctx, nonce, rec); err != nil {
		return "", fmt.Errorf("failed to store c_nonce: %w", err)
	}
	return nonce, nil
}

// GenerateCredentialOffer builds and stores an issuer-initiated credential offer for configID and
// returns it with the openid-credential-offer:// deep link (offer by reference).
func (s *openid4vciService) GenerateCredentialOffer(
	ctx context.Context, configID string,
) (map[string]interface{}, string, error) {
	cred, svcErr := s.creds.GetCredentialConfigurationByHandle(security.WithRuntimeContext(ctx), configID)
	if svcErr != nil {
		return nil, "", fmt.Errorf("%w: %s", ErrUnsupportedCredential, configID)
	}

	offer := map[string]interface{}{
		"credential_issuer":            s.cfg.CredentialIssuer,
		"credential_configuration_ids": []string{cred.Handle},
		"grants": map[string]interface{}{
			"authorization_code": map[string]interface{}{},
		},
	}

	id, err := randomToken()
	if err != nil {
		return nil, "", fmt.Errorf("%w: failed to generate offer id: %w", ErrIssuance, err)
	}
	rec := &offerRecord{Offer: offer, ExpiresAt: time.Now().Add(defaultOfferTTL)}
	if err := s.store.SaveOffer(ctx, id, rec); err != nil {
		return nil, "", fmt.Errorf("%w: failed to store credential offer: %w", ErrIssuance, err)
	}

	offerURI := s.cfg.BaseURL + credentialOfferPath + "/" + id
	deepLink := s.offerLink(offerURI)
	return offer, deepLink, nil
}

// offerLink builds the link a wallet opens to fetch an offer by reference, in the configured scheme.
func (s *openid4vciService) offerLink(offerURI string) string {
	scheme := credentialOfferScheme
	if s.cfg.OfferScheme == haipOfferScheme {
		scheme = haipOfferScheme
	}
	return scheme + "?credential_offer_uri=" + url.QueryEscape(offerURI)
}

// GetCredentialOffer returns a previously stored issuer-initiated credential offer by
// id, so a wallet can resolve the credential_offer_uri.
func (s *openid4vciService) GetCredentialOffer(ctx context.Context, id string) (map[string]interface{}, error) {
	rec, ok := s.store.GetOffer(ctx, id)
	if !ok || rec == nil {
		return nil, fmt.Errorf("%w: unknown credential offer", ErrUnsupportedCredential)
	}
	if time.Now().After(rec.ExpiresAt) {
		return nil, fmt.Errorf("%w: credential offer expired", ErrUnsupportedCredential)
	}
	return rec.Offer, nil
}

// IssueCredential validates the bearer access token and holder proof, then
// issues an SD-JWT VC bound to the holder key with claims sourced from the
// authenticated subject's profile. The credential the wallet is authorized for
// is determined by the access-token scope (matched against credential configs).
func (s *openid4vciService) IssueCredential(
	ctx context.Context, accessToken string, body []byte,
) (*CredentialResponse, error) {
	if accessToken == "" {
		return nil, fmt.Errorf("%w: missing access token", ErrInvalidToken)
	}
	// Validated as an OAuth 2.0 access token (RFC 9068 typ, issuer, required claims, revocation),
	// so other server-signed JWTs such as authentication assertions cannot be used for issuance.
	claims, err := s.tokenValidator.ValidateAccessToken(ctx, accessToken)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	// A token issued for an external identity provider's subject names no user of this deployment.
	if _, external := claims.Claims[oauth2const.ClaimIDP]; external {
		return nil, fmt.Errorf("%w: subject is not a user of this deployment", ErrInvalidToken)
	}
	subject := claims.Sub
	if err := s.verifyWalletClient(ctx, claims.ClientID); err != nil {
		return nil, err
	}
	// The grant type that minted the token: a pre-authorized token holds the credentials of its offer only.
	grantType, _ := claims.Claims["grant_type"].(string)
	scopes := claims.Scopes

	var req CredentialRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}

	// A pre-authorized token always holds the credentials of its offer only, as its scopes: the issuer backend
	// vouched for the user for those credentials, not for any other configuration the user could receive.
	enforceScope := s.cfg.EnforceScope || grantType == string(providers.GrantTypePreAuthorizedCode)
	cred, err := s.authorizedCredential(ctx, req.CredentialConfigurationID, scopes, enforceScope)
	if err != nil {
		return nil, err
	}
	// The configuration's conformance profile, or the default of its project's settings, decides whether HAIP
	// and the EUDI requirements apply to this issuance.
	projectCtx := openid4vc.WithProject(ctx, cred.ProjectID)
	cred.Profile = cred.Profile.Resolve(s.policy(projectCtx).DefaultProfile)
	if cred.Profile.IsHAIP(s.cfg.HAIPStrict) {
		if err := s.checkHAIPIssuance(ctx, claims, grantType); err != nil {
			return nil, err
		}
	}

	proofs := req.holderProofs()
	if len(proofs) == 0 {
		return nil, fmt.Errorf("%w: missing holder proof", ErrInvalidProof)
	}
	if len(proofs) > s.cfg.BatchSize {
		return nil, fmt.Errorf("%w: %d proofs exceeds batch size %d", ErrInvalidRequest, len(proofs), s.cfg.BatchSize)
	}

	// The configuration's project decides the key attestation policy and the wallet providers trusted.
	// The eudi conformance profile always asks for a key attestation, as the wallet's key must be in a certified
	// device.
	holderJWKs, err := s.verifyProofs(projectCtx, proofs,
		cred.Profile.IsEUDI() || s.policy(projectCtx).KeyAttestation.requiredFor(cred.Handle))
	if err != nil {
		return nil, err
	}
	if len(holderJWKs) > s.cfg.BatchSize {
		return nil, fmt.Errorf("%w: %d attested keys exceed batch size %d",
			ErrInvalidRequest, len(holderJWKs), s.cfg.BatchSize)
	}

	sdClaims, err := s.resolveClaims(ctx, subject, cred.SDClaims)
	if err != nil {
		return nil, err
	}

	validity := s.cfg.CredentialValidity
	if cred.Validity > 0 {
		validity = cred.Validity
	}

	if cred.Format == mdoc.Format {
		return s.issueMdocs(ctx, subject, cred, sdClaims, holderJWKs, validity)
	}

	sigHeader := map[string]interface{}{
		"alg": s.signingAlg,
		"typ": cred.Format,
		"x5c": s.x5c,
	}
	if s.kid != "" {
		sigHeader["kid"] = s.kid
	}

	now := time.Now()
	issued := make([]IssuedCredential, 0, len(holderJWKs))
	for _, holderJWK := range holderJWKs {
		visible := map[string]interface{}{"sub": subject}
		status, err := s.allocateStatus(ctx, subject, cred.Handle, now, validity, cred.Profile.IsEUDI())
		if err != nil {
			return nil, err
		}
		if status != nil {
			visible["status"] = status.Claim()
		}
		combined, _, err := sdjwt.Issue(sdjwt.IssueParams{
			Header:          sigHeader,
			Issuer:          s.cfg.CredentialIssuer,
			VCT:             cred.VCT,
			IssuedAt:        now,
			ExpiresAt:       now.Add(validity),
			SelectiveClaims: sdClaims,
			AlwaysVisible:   visible,
			ConfirmationJWK: holderJWK,
		}, func(signingInput string) ([]byte, error) {
			derSig, err := s.cryptoProvider.Sign(ctx, s.signingKeyRef, s.signingAlg, []byte(signingInput))
			if err != nil {
				return nil, fmt.Errorf("failed to sign credential: %w", err)
			}
			return ecdsaDERToJWS(derSig, s.signingAlg), nil
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
		}
		issued = append(issued, IssuedCredential{Credential: combined})
	}

	return &CredentialResponse{Credentials: issued}, nil
}

// x5cChain returns the signing certificate chain as DER, for a COSE x5chain header.
func (s *openid4vciService) x5cChain() ([][]byte, error) {
	chain := make([][]byte, 0, len(s.x5c))
	for _, entry := range s.x5c {
		der, err := base64.StdEncoding.DecodeString(entry)
		if err != nil {
			return nil, fmt.Errorf("%w: malformed signing certificate: %w", ErrIssuance, err)
		}
		chain = append(chain, der)
	}
	return chain, nil
}

// coseSigner signs a COSE Sig_structure with the issuer key as a raw ES256 signature.
func (s *openid4vciService) coseSigner(ctx context.Context) mdoc.Signer {
	return func(toBeSigned []byte) ([]byte, error) {
		derSig, err := s.cryptoProvider.Sign(ctx, s.signingKeyRef, s.signingAlg, toBeSigned)
		if err != nil {
			return nil, fmt.Errorf("failed to sign credential: %w", err)
		}
		return ecdsaDERToJWS(derSig, s.signingAlg), nil
	}
}

// issueMdocs issues one ISO/IEC 18013-5 mdoc per holder key. The configuration's type is the doctype,
// and every claim is an element of the namespace named after it, as the EU PID and proof of age
// rulebooks define. Unlike an SD-JWT VC, an mdoc carries no subject identifier.
func (s *openid4vciService) issueMdocs(
	ctx context.Context, subject string, cred credentialConfig, claims map[string]interface{},
	holderJWKs []map[string]interface{}, validity time.Duration,
) (*CredentialResponse, error) {
	if s.signingAlg != "ES256" {
		return nil, fmt.Errorf("%w: mso_mdoc requires an ES256 signing key", ErrIssuance)
	}
	chain, err := s.x5cChain()
	if err != nil {
		return nil, err
	}
	sign := s.coseSigner(ctx)

	now := time.Now()
	issued := make([]IssuedCredential, 0, len(holderJWKs))
	for _, holderJWK := range holderJWKs {
		deviceKey, err := ecdsaFromJWK(holderJWK)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidProof, err)
		}
		status, err := s.allocateStatus(ctx, subject, cred.Handle, now, validity, cred.Profile.IsEUDI())
		if err != nil {
			return nil, err
		}
		encoded, err := mdoc.Issue(mdoc.IssueParams{
			DocType:    cred.VCT,
			Namespace:  cred.VCT,
			Elements:   claims,
			DeviceKey:  deviceKey,
			Signed:     now,
			ValidFrom:  now,
			ValidUntil: now.Add(validity),
			X5Chain:    chain,
			Status:     status,
		}, sign)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrIssuance, err)
		}
		issued = append(issued, IssuedCredential{Credential: encoded})
	}
	return &CredentialResponse{Credentials: issued}, nil
}

// ecdsaFromJWK decodes a P-256 public JWK, the only key type an ES256 proof carries.
func ecdsaFromJWK(jwk map[string]interface{}) (*ecdsa.PublicKey, error) {
	if jwk["kty"] != "EC" || jwk["crv"] != "P-256" {
		return nil, errors.New("holder key must be an EC P-256 key")
	}
	xs, _ := jwk["x"].(string)
	ys, _ := jwk["y"].(string)
	x, errX := base64.RawURLEncoding.DecodeString(xs)
	y, errY := base64.RawURLEncoding.DecodeString(ys)
	if errX != nil || errY != nil || len(x) != 32 || len(y) != 32 {
		return nil, errors.New("malformed holder key coordinates")
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
	if err != nil {
		return nil, fmt.Errorf("holder key is not on P-256: %w", err)
	}
	return pub, nil
}

// buildMetadata assembles the OpenID4VCI credential issuer metadata document
// served at /.well-known/openid-credential-issuer.
// kaFor, when set, returns the key attestation policy of a configuration's project; nil uses cfg's.
func buildMetadata(cfg serviceConfig, creds []credential.CredentialConfigurationDTO,
	kaFor func(projectID string) keyAttestationPolicy) map[string]interface{} {
	configs := make(map[string]interface{}, len(creds))
	for _, c := range creds {
		format := c.Format
		if format == "" {
			format = credential.DefaultCredentialFormat
		}
		ka := cfg.KeyAttestation
		if kaFor != nil {
			ka = kaFor(c.ProjectID)
		}
		entry := map[string]interface{}{
			"format": format,
			"scope":  c.Handle,
			"vct":    c.VCT,
			"cryptographic_binding_methods_supported": []string{"jwk"},
			"credential_signing_alg_values_supported": []string{"ES256"},
			"proof_types_supported":                   proofTypesSupported(ka, c.Handle),
		}
		var claimPrefix []interface{}
		// An mdoc names its type doctype, binds a COSE key, and identifies its signing algorithm by its
		// COSE number (OpenID4VCI 1.0 appendix A.2); its claims sit in the doctype's namespace.
		if format == mdoc.Format {
			delete(entry, "vct")
			entry["doctype"] = c.VCT
			entry["cryptographic_binding_methods_supported"] = []string{"cose_key"}
			entry["credential_signing_alg_values_supported"] = []int{mdocAlgES256}
			claimPrefix = []interface{}{c.VCT}
		}
		addCredentialMetadata(entry, c, claimPrefix)
		configs[c.Handle] = entry
	}

	metadata := map[string]interface{}{
		"credential_issuer":                   cfg.CredentialIssuer,
		"credential_endpoint":                 cfg.BaseURL + credentialPath,
		"nonce_endpoint":                      cfg.BaseURL + noncePath,
		"credential_configurations_supported": configs,
	}
	if len(cfg.AuthorizationServers) > 0 {
		metadata["authorization_servers"] = cfg.AuthorizationServers
	}
	if cfg.BatchSize > 1 {
		metadata["batch_credential_issuance"] = map[string]interface{}{"batch_size": cfg.BatchSize}
	}
	return metadata
}

// proofTypesSupported describes the proofs a configuration accepts (OpenID4VCI 1.0 section 12.2.4): a jwt
// proof, and, while wallet providers are trusted, a key attestation as the proof. A configuration that
// requires a key attestation says so with key_attestations_required, naming the required levels.
func proofTypesSupported(policy keyAttestationPolicy, handle string) map[string]interface{} {
	jwtProof := map[string]interface{}{"proof_signing_alg_values_supported": []string{"ES256"}}
	types := map[string]interface{}{proofTypeJWT: jwtProof}
	if !policy.enabled() {
		return types
	}
	attestationProof := map[string]interface{}{"proof_signing_alg_values_supported": []string{"ES256"}}
	if policy.requiredFor(handle) {
		required := map[string]interface{}{}
		if len(policy.KeyStorage) > 0 {
			required["key_storage"] = policy.KeyStorage
		}
		if len(policy.UserAuthentication) > 0 {
			required["user_authentication"] = policy.UserAuthentication
		}
		jwtProof["key_attestations_required"] = required
		attestationProof["key_attestations_required"] = required
	}
	types[proofTypeAttestation] = attestationProof
	return types
}

// addCredentialMetadata adds the wallet-facing display and claims description of a credential
// configuration to its metadata entry, in the credential_metadata object of OID4VCI 1.0 Final section
// 12.2.4. The object is left out when the configuration has neither.
func addCredentialMetadata(
	entry map[string]interface{}, c credential.CredentialConfigurationDTO, claimPrefix []interface{},
) {
	credentialMetadata := map[string]interface{}{}
	if d := credentialDisplay(c.Name, c.Description, c.Display); d != nil {
		credentialMetadata["display"] = d
	}
	locale := ""
	if c.Display != nil {
		locale = c.Display.Locale
	}
	if cl := credentialClaims(c.Claims, locale, claimPrefix); cl != nil {
		credentialMetadata["claims"] = cl
	}
	if len(credentialMetadata) > 0 {
		entry["credential_metadata"] = credentialMetadata
	}
}

// credentialClaims builds the claims description array for the metadata document.
//
// OID4VCI 1.0 Final section 12.2.4 defines claims as an array of claims description objects
// (Appendix B.1), each identifying its claim with a Claims Path Pointer rather than by being
// keyed on the claim name. Earlier drafts used a name-keyed object, which the final
// specification replaced.
//
// A claim's display lists its name in the credential's default locale, then in each further
// locale in a stable order. Wallets choose the entry matching the device language, and some show the
// raw claim path when no entry has a locale they recognize.
//
// Returns nil when there are no claims, since the field is optional and the specification
// requires a non-empty array when it is present.
func credentialClaims(claims []credential.ClaimMapping, defaultLocale string, prefix []interface{}) []interface{} {
	out := make([]interface{}, 0, len(claims))
	for _, c := range claims {
		if c.Name == "" {
			continue
		}
		// The pointer selects a top-level member of the credential subject, under the namespace for
		// an mdoc. Claims are flat here, so the claim is always the last path segment.
		entry := map[string]interface{}{
			"path": append(append([]interface{}{}, prefix...), c.Name),
		}
		display := make([]interface{}, 0, 1+len(c.LocalizedDisplayNames))
		if c.DisplayName != "" {
			display = append(display, localizedName(c.DisplayName, defaultLocale))
		}
		locales := make([]string, 0, len(c.LocalizedDisplayNames))
		for l := range c.LocalizedDisplayNames {
			locales = append(locales, l)
		}
		sort.Strings(locales)
		for _, l := range locales {
			if name := c.LocalizedDisplayNames[l]; name != "" && l != "" {
				display = append(display, localizedName(name, l))
			}
		}
		if len(display) > 0 {
			entry["display"] = display
		}
		out = append(out, entry)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// localizedName is one display object of a claims description: a name, tagged with its locale when
// one is known.
func localizedName(name, locale string) map[string]interface{} {
	d := map[string]interface{}{"name": name}
	if locale != "" {
		d["locale"] = locale
	}
	return d
}

// credentialDisplay builds the metadata display array: one entry for the configuration's admin-facing
// name and description in the default locale, then one per localization, each carrying the shared
// logo, colors and background image. Returns nil when nothing is set.
func credentialDisplay(name, description string, d *credential.CredentialDisplay) []interface{} {
	shared := map[string]interface{}{}
	defaultLocale := ""
	var localizations []credential.LocalizedDisplay
	if d != nil {
		defaultLocale = d.Locale
		localizations = d.Localizations
		if d.LogoURI != "" {
			logo := map[string]interface{}{"uri": d.LogoURI}
			if d.LogoAltText != "" {
				logo["alt_text"] = d.LogoAltText
			}
			shared["logo"] = logo
		}
		if d.BackgroundColor != "" {
			shared["background_color"] = d.BackgroundColor
		}
		if d.BackgroundImageURI != "" {
			shared["background_image"] = map[string]interface{}{"uri": d.BackgroundImageURI}
		}
		if d.TextColor != "" {
			shared["text_color"] = d.TextColor
		}
	}

	out := []interface{}{}
	if entry := displayEntry(shared, name, description, defaultLocale); len(entry) > 0 {
		out = append(out, entry)
	}
	for _, l := range localizations {
		if l.Locale == "" || l.Name == "" {
			continue
		}
		out = append(out, displayEntry(shared, l.Name, l.Description, l.Locale))
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// displayEntry is one credential display object: the shared presentation plus a name, description
// and locale when set.
func displayEntry(shared map[string]interface{}, name, description, locale string) map[string]interface{} {
	entry := make(map[string]interface{}, len(shared)+3)
	for k, v := range shared {
		entry[k] = v
	}
	if name != "" {
		entry["name"] = name
	}
	if description != "" {
		entry["description"] = description
	}
	if locale != "" {
		entry["locale"] = locale
	}
	return entry
}

// CreatePreAuthorizedOffer creates a credential offer with a Pre-Authorized Code grant (OpenID4VCI 1.0
// section 4.1.1) for a user the caller already identified. The wallet redeems the code at the token
// endpoint without a login, then requests the offered credentials, which describe that user.
//
// The caller vouches for who the user is, so it needs the permission to issue verifiable credentials in
// the user's organization unit. A user outside those units reads as unknown, so the endpoint reveals no
// user of another unit. The code and the transaction code are random, single use and short-lived. The code
// store keeps only their digests; the offer served by reference carries the code until the code is first
// redeemed or expires.
func (s *openid4vciService) CreatePreAuthorizedOffer(
	ctx context.Context, req PreAuthorizedOfferRequest,
) (*PreAuthorizedOfferResponse, error) {
	resp, handles, err := s.createPreAuthorizedOffer(ctx, req)
	s.publishOfferCreate(ctx, req.UserID, handles, err)
	return resp, err
}

// publishOfferCreate audits an attempt to create a pre-authorized offer. Only a created offer names its user
// and credential configurations, so no unchecked text the caller sent reaches the event; the code, the
// transaction code and the offer id never do.
func (s *openid4vciService) publishOfferCreate(ctx context.Context, userID string, handles []string, err error) {
	if s.bus == nil {
		return
	}
	outcome := audit.OutcomeSucceeded
	switch {
	case err == nil:
	case errors.Is(err, ErrUnknownOfferUser):
		outcome = audit.OutcomeDenied(oauth2const.ErrorAccessDenied)
	case errors.Is(err, ErrInvalidRequest):
		outcome = audit.OutcomeFailed(oauth2const.ErrorInvalidRequest)
	case errors.Is(err, ErrUnsupportedCredential):
		outcome = audit.OutcomeFailed(errCodeUnsupportedCredentialType)
	default:
		outcome = audit.OutcomeFailed(oauth2const.ErrorServerError)
	}
	payload := audit.NewPayload(ctx, audit.Ref{Type: audit.TargetTypeCredentialOffer}, audit.ActionCreate, outcome)
	if err == nil {
		payload = payload.WithSubject(audit.Ref{Type: audit.TargetTypeUser, ID: userID}).
			WithDetails(map[string]string{audit.DetailCredentialConfigurationIDs: strings.Join(handles, ",")})
	}
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, audit.EventCredentialOfferCreate).With(payload))
}

// createPreAuthorizedOffer creates the offer and returns it with the handles of the credentials it grants.
func (s *openid4vciService) createPreAuthorizedOffer(
	ctx context.Context, req PreAuthorizedOfferRequest,
) (*PreAuthorizedOfferResponse, []string, error) {
	if s.preAuthCodes == nil {
		return nil, nil, fmt.Errorf("%w: pre-authorized credential offers are not served", ErrPolicy)
	}
	if req.UserID == "" || len(req.CredentialConfigurationIDs) == 0 ||
		len(req.CredentialConfigurationIDs) > maxOfferedCredentialConfigurations {
		return nil, nil, fmt.Errorf("%w: user_id and up to %d credential_configuration_ids are required",
			ErrInvalidRequest, maxOfferedCredentialConfigurations)
	}

	handles, projectID, prefs, err := s.offeredCredentials(ctx, req.CredentialConfigurationIDs)
	if err != nil {
		return nil, nil, err
	}
	offerUser, err := s.authorizeOfferUser(ctx, req.UserID)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkOfferProject(ctx, offerUser.OUID, projectID); err != nil {
		return nil, nil, err
	}
	if req.ClientID != "" {
		if err := s.verifyWalletClient(ctx, req.ClientID); err != nil {
			return nil, nil, fmt.Errorf("%w: client_id is not a wallet application", ErrInvalidRequest)
		}
	}

	code, err := randomToken()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: failed to generate pre-authorized code: %w", ErrIssuance, err)
	}
	// The offer follows the VC settings of its credentials' project, now and when the code is redeemed.
	policy := s.policy(openid4vc.WithProject(ctx, projectID))
	ttl := policy.PreAuthorizedCodeTTL
	if ttl <= 0 {
		ttl = defaultPreAuthorizedCodeTTL
	}
	if err := applyTxCodePolicy(&req, policy, prefs); err != nil {
		return nil, nil, err
	}
	expiresAt := time.Now().Add(ttl)
	grant := map[string]interface{}{"pre-authorized_code": code}
	rec := &preauthcode.Record{
		UserID:                     req.UserID,
		CredentialConfigurationIDs: handles,
		ClientID:                   req.ClientID,
		ProjectID:                  projectID,
		ExpiresAt:                  expiresAt,
	}

	var txCode string
	var delivery *txCodeDelivery
	if req.TxCode != nil {
		delivery, err = s.planTxCodeDelivery(policy.TxCodeDelivery, req.TxCode.Delivery, offerUser)
		if err != nil {
			return nil, nil, err
		}
		spec, value, txErr := newTxCode(*req.TxCode)
		if txErr != nil {
			return nil, nil, txErr
		}
		if delivery != nil && req.TxCode.Description == "" {
			if d := delivery.description(); d != "" {
				spec["description"] = d
			}
		}
		grant["tx_code"] = spec
		txCode = value
		rec.TxCodeHash = preauthcode.Digest(value)
	}

	// The code is sent before the offer is stored: an offer whose code did not reach the user is not created.
	var deliveryInfo *TxCodeDeliveryInfo
	if delivery != nil {
		if err := s.sendTxCode(ctx, delivery, txCode, ttl); err != nil {
			return nil, nil, err
		}
		deliveryInfo = &TxCodeDeliveryInfo{Channel: delivery.channel, Destination: delivery.maskedRecipient()}
		txCode = ""
	}

	// The offer is passed by reference, so the QR code stays small. It lives as long as its code, or until
	// the code is first redeemed, which removes it.
	id, err := randomToken()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: failed to generate offer id: %w", ErrIssuance, err)
	}
	rec.OfferID = id
	if err := s.preAuthCodes.Save(ctx, code, rec); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrIssuance, err)
	}

	offer := map[string]interface{}{
		"credential_issuer":            s.cfg.CredentialIssuer,
		"credential_configuration_ids": handles,
		"grants": map[string]interface{}{
			string(providers.GrantTypePreAuthorizedCode): grant,
		},
	}

	if err := s.store.SaveOffer(ctx, id, &offerRecord{Offer: offer, ExpiresAt: expiresAt}); err != nil {
		return nil, nil, fmt.Errorf("%w: failed to store credential offer: %w", ErrIssuance, err)
	}
	offerURI := s.cfg.BaseURL + credentialOfferPath + "/" + id

	return &PreAuthorizedOfferResponse{
		CredentialOffer:    offer,
		CredentialOfferURI: s.offerLink(offerURI),
		TxCode:             txCode,
		TxCodeDelivery:     deliveryInfo,
		ExpiresIn:          int64(ttl.Seconds()),
	}, handles, nil
}

// offeredCredentials resolves the credential configurations an offer grants to their handles, without
// duplicates, failing on an unknown one.
// The configurations must belong to one project, whose VC settings then govern the offer: an offer
// mixing projects is refused, so one project's PIN policy or wallet providers never cover another's.
func (s *openid4vciService) offeredCredentials(
	ctx context.Context, ids []string,
) ([]string, string, offerPreferences, error) {
	handles := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	projectID := ""
	var prefs offerPreferences
	allNone := true
	for i, id := range ids {
		cred, svcErr := s.creds.GetCredentialConfigurationByHandle(security.WithRuntimeContext(ctx), id)
		if svcErr != nil || cred == nil {
			return nil, "", offerPreferences{}, ErrUnsupportedCredential
		}
		if i == 0 {
			projectID = cred.ProjectID
		} else if cred.ProjectID != projectID {
			return nil, "", offerPreferences{}, fmt.Errorf(
				"%w: the credential configurations of an offer must belong to one project", ErrInvalidRequest)
		}
		if !seen[cred.Handle] {
			seen[cred.Handle] = true
			handles = append(handles, cred.Handle)
		}
		if cred.TxCode == credential.TxCodeRequired {
			prefs.txCode = credential.TxCodeRequired
		}
		allNone = allNone && cred.TxCode == credential.TxCodeNone
		if cred.TxCodeChannel != "" {
			if prefs.channel != "" && prefs.channel != cred.TxCodeChannel {
				return nil, "", offerPreferences{}, fmt.Errorf(
					"%w: the credentials of an offer send their transaction code differently; name the delivery",
					ErrInvalidRequest)
			}
			prefs.channel = cred.TxCodeChannel
		}
	}
	// One credential that asks for a code is enough; the offer goes without only when all of them agree to.
	if prefs.txCode == "" && allNone && len(handles) > 0 {
		prefs.txCode = credential.TxCodeNone
	}
	return handles, projectID, prefs, nil
}

// offerPreferences are what the credentials of an offer ask of its transaction code, in place of the settings'.
type offerPreferences struct {
	// txCode is credential.TxCodeRequired or credential.TxCodeNone, or empty to follow the settings.
	txCode string
	// channel is response, sms or email, or empty to follow the settings.
	channel string
}

// authorizeOfferUser checks the user exists and the caller may issue verifiable credentials in the user's
// organization unit. Both failures return ErrUnknownOfferUser.
func (s *openid4vciService) authorizeOfferUser(ctx context.Context, userID string) (*providers.User, error) {
	u, svcErr := s.userService.GetUser(security.WithRuntimeContext(ctx), userID, false)
	if svcErr != nil || u == nil {
		return nil, ErrUnknownOfferUser
	}
	allowed, svcErr := s.authz.IsActionAllowed(ctx, security.ActionIssueVC,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeVerifiableCredential, OUID: u.OUID})
	if svcErr != nil {
		return nil, fmt.Errorf("%w: failed to check the permission to issue credentials", ErrIssuance)
	}
	if !allowed {
		return nil, ErrUnknownOfferUser
	}
	return u, nil
}

// checkOfferProject checks that the credentials of an offer belong to a project the user's organization unit is in,
// so that a caller allowed to issue in one project cannot issue the credentials of another. A credential of another
// project is refused as an unknown one, so its handle is not revealed. A failure to decide is a refusal too.
func (s *openid4vciService) checkOfferProject(ctx context.Context, ouID, projectID string) error {
	inProject, err := openid4vc.OUInProject(ctx, ouID, projectID)
	if err != nil {
		return fmt.Errorf("%w: failed to check the project of the credential configurations: %w", ErrIssuance, err)
	}
	if !inProject {
		return ErrUnsupportedCredential
	}
	return nil
}

// verifyWalletClient resolves the application registered behind the access token's client_id and
// requires it to be a wallet application. Credential issuance is reserved for wallets, so a token
// minted for an unrelated application cannot be replayed against the credential endpoint.
func (s *openid4vciService) verifyWalletClient(ctx context.Context, clientID string) error {
	oauthClient, svcErr := s.actors.GetOAuthClientByClientID(ctx, clientID)
	if svcErr != nil || oauthClient == nil {
		return fmt.Errorf("%w: unknown client", ErrInvalidToken)
	}
	inbound, svcErr := s.actors.GetInboundClientByID(ctx, oauthClient.ID)
	if svcErr != nil || inbound == nil {
		return fmt.Errorf("%w: unknown application for client", ErrInvalidToken)
	}
	template, _ := inbound.Properties[templateProperty].(string)
	if !slices.Contains(walletTemplates, template) {
		return fmt.Errorf("%w: client is not a wallet application", ErrInvalidToken)
	}
	return nil
}

// checkHAIPIssuance enforces what HAIP 1.0 asks of an issuance: the access token is DPoP-bound (section 4),
// and, unless it comes from a pre-authorized offer, the wallet is registered as HAIP requires.
func (s *openid4vciService) checkHAIPIssuance(
	ctx context.Context, claims *tokenservice.AccessTokenClaims, grantType string,
) error {
	if grantType != string(providers.GrantTypePreAuthorizedCode) {
		if err := s.verifyHAIPWalletClient(ctx, claims.ClientID); err != nil {
			return err
		}
	}
	if jkt, err := dpop.ExtractCnfJkt(claims.Claims); err != nil || jkt == "" {
		return fmt.Errorf("%w: HAIP requires a DPoP-bound access token", ErrInvalidDPoP)
	}
	return nil
}

// verifyHAIPWalletClient requires the wallet application behind an authorization code token to be registered
// the way HAIP 1.0 section 4 has wallets behave: it authenticates with a wallet attestation, pushes its
// authorization requests and gets DPoP-bound access tokens. Checking the registration at issuance, where
// every token of the flow ends up, keeps the authorization and token endpoints free of knowledge about
// credential scopes. The token's own DPoP binding is enforced by the handler.
func (s *openid4vciService) verifyHAIPWalletClient(ctx context.Context, clientID string) error {
	oauthClient, svcErr := s.actors.GetOAuthClientByClientID(ctx, clientID)
	if svcErr != nil || oauthClient == nil {
		return fmt.Errorf("%w: unknown client", ErrInvalidToken)
	}
	if oauthClient.TokenEndpointAuthMethod != providers.TokenEndpointAuthMethodAttestJWTClientAuth {
		return fmt.Errorf("%w: HAIP requires the wallet to authenticate with a wallet attestation", ErrInvalidToken)
	}
	if !oauthClient.RequiresPAR() {
		return fmt.Errorf("%w: HAIP requires the wallet to use pushed authorization requests", ErrInvalidToken)
	}
	if !oauthClient.DPoPBoundAccessTokens {
		return fmt.Errorf("%w: HAIP requires DPoP-bound access tokens", ErrInvalidToken)
	}
	return nil
}

// authorizedCredential resolves the credential configuration the request is
// authorized for. When a credential_configuration_id is supplied it must match a
// managed credential, and be in the token's scopes when enforceScope is set. Without a
// configuration id, the first managed credential whose scope is in the token is used.
func (s *openid4vciService) authorizedCredential(
	ctx context.Context, configID string, scopes []string, enforceScope bool,
) (credentialConfig, error) {
	scopeSet := make(map[string]bool, len(scopes))
	for _, sc := range scopes {
		scopeSet[sc] = true
	}

	if configID != "" {
		dto, svcErr := s.creds.GetCredentialConfigurationByHandle(security.WithRuntimeContext(ctx), configID)
		if svcErr != nil {
			return credentialConfig{}, fmt.Errorf("%w: %s", ErrUnsupportedCredential, configID)
		}
		if enforceScope && !scopeSet[dto.Handle] {
			return credentialConfig{}, fmt.Errorf("%w: scope %q not authorized", ErrInvalidToken, dto.Handle)
		}
		return dtoToCredentialConfig(*dto), nil
	}

	configs, svcErr := s.creds.ListCredentialConfigurations(security.WithRuntimeContext(ctx))
	if svcErr != nil {
		return credentialConfig{}, fmt.Errorf("%w: failed to resolve credential configurations", ErrIssuance)
	}
	for _, dto := range configs {
		if scopeSet[dto.Handle] {
			return dtoToCredentialConfig(dto), nil
		}
	}
	return credentialConfig{}, fmt.Errorf("%w: no authorized credential scope present", ErrInvalidToken)
}

// dtoToCredentialConfig maps a managed credential DTO to the issuer's internal config.
func dtoToCredentialConfig(dto credential.CredentialConfigurationDTO) credentialConfig {
	format := dto.Format
	if format == "" {
		format = credential.DefaultCredentialFormat
	}
	names := make([]string, 0, len(dto.Claims))
	for _, c := range dto.Claims {
		names = append(names, c.Name)
	}
	// The service refuses an unknown profile when a configuration is saved, so one that fails to parse here is
	// left to the deployment default.
	profile, _ := conformance.Parse(dto.ConformanceProfile)
	var validity time.Duration
	if dto.ValiditySeconds != nil {
		validity = time.Duration(*dto.ValiditySeconds) * time.Second
	}
	return credentialConfig{
		ProjectID: dto.ProjectID,
		Handle:    dto.Handle,
		Format:    format,
		VCT:       dto.VCT,
		SDClaims:  names,
		Validity:  validity,
		Profile:   profile,
	}
}

// resolveClaims loads the authenticated subject's profile attributes and selects
// the configured selectively disclosable claims for the credential. An age claim
// (age_over_NN, age_in_years, age_birth_year) the user has no attribute for is
// derived from the birth date.
func (s *openid4vciService) resolveClaims(
	ctx context.Context, userID string, claimNames []string,
) (map[string]interface{}, error) {
	u, svcErr := s.userService.GetUser(ctx, userID, false)
	if svcErr != nil || u == nil {
		return nil, fmt.Errorf("%w: %s", ErrUserNotFound, userID)
	}

	var attrs map[string]interface{}
	if len(u.Attributes) > 0 {
		if err := json.Unmarshal(u.Attributes, &attrs); err != nil {
			return nil, fmt.Errorf("%w: failed to decode user attributes: %w", ErrIssuance, err)
		}
	}

	claims := make(map[string]interface{}, len(claimNames))
	now := time.Now()
	for _, name := range claimNames {
		if v, ok := attrs[name]; ok {
			claims[name] = v
		} else if v, ok := deriveAgeClaim(name, attrs, now); ok {
			claims[name] = v
		}
	}
	return claims, nil
}

// scopeString extracts the space-delimited scope claim, tolerating either a
// string or a []string representation.
func scopeString(payload map[string]interface{}) string {
	switch v := payload["scope"].(type) {
	case string:
		return v
	case []interface{}:
		parts := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, " ")
	default:
		return ""
	}
}

// verifyProofs validates a batch of OpenID4VCI holder proofs of possession and
// returns one confirmation JWK per proof (to bind into each issued credential's
// cnf). Each distinct nonce is consumed exactly once.
func (s *openid4vciService) verifyProofs(
	ctx context.Context, proofs []Proof, attestationRequired bool,
) ([]map[string]interface{}, error) {
	jwks := make([]map[string]interface{}, 0, len(proofs))
	nonces := make([]string, 0, len(proofs))
	seen := make(map[string]bool, len(proofs))
	for _, proof := range proofs {
		keys, nonce, attested, err := s.checkProof(ctx, proof)
		if err != nil {
			return nil, err
		}
		if attestationRequired && !attested {
			return nil, fmt.Errorf("%w: a key attestation is required", ErrInvalidProof)
		}
		for _, jwk := range keys {
			jkt, err := jws.ComputeJKT(jwk)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrInvalidProof, err)
			}
			if !seen[jkt] {
				seen[jkt] = true
				jwks = append(jwks, jwk)
			}
		}
		nonces = append(nonces, nonce)
	}

	consumed := make(map[string]bool, len(nonces))
	for _, nonce := range nonces {
		if consumed[nonce] {
			continue
		}
		if err := s.consumeNonce(ctx, nonce); err != nil {
			return nil, err
		}
		consumed[nonce] = true
	}

	return jwks, nil
}

// checkProof validates a single holder proof and returns the holder keys it covers, its c_nonce, and
// whether a trusted wallet provider attested the keys.
func (s *openid4vciService) checkProof(
	ctx context.Context, proof Proof,
) ([]map[string]interface{}, string, bool, error) {
	switch {
	case proof.ProofType == proofTypeAttestation && proof.Attestation != "":
		return s.checkAttestationProof(ctx, proof.Attestation)
	case proof.ProofType == proofTypeJWT && proof.JWT != "":
		return s.checkJWTProof(ctx, proof.JWT)
	default:
		return nil, "", false, fmt.Errorf("%w: unsupported proof type %q", ErrInvalidProof, proof.ProofType)
	}
}

// checkJWTProof validates a holder proof JWT: proof typ, signature (against the embedded jwk), audience
// and iat freshness. A proof carrying a key attestation must be signed by an attested key, and covers
// every attested key (OpenID4VCI 1.0 Appendix F.1).
func (s *openid4vciService) checkJWTProof(
	ctx context.Context, proofJWT string,
) ([]map[string]interface{}, string, bool, error) {
	header, err := jws.DecodeHeader(proofJWT)
	if err != nil {
		return nil, "", false, fmt.Errorf("%w: %w", ErrInvalidProof, err)
	}
	if typ, _ := header["typ"].(string); typ != proofType {
		return nil, "", false, fmt.Errorf("%w: unexpected proof typ %q", ErrInvalidProof, typ)
	}

	var ka *attestation.KeyAttestation
	if raw, present := header[keyAttestationHeader]; present {
		token, _ := raw.(string)
		if ka, err = s.verifyKeyAttestation(ctx, token); err != nil {
			return nil, "", false, err
		}
	}

	jwk, _ := header["jwk"].(map[string]interface{})
	switch {
	case len(jwk) > 0:
		if ka != nil && !ka.Attests(jwk) {
			return nil, "", false, fmt.Errorf("%w: proof key is not attested", ErrInvalidProof)
		}
		if err := s.verifyJWSWithJWK(ctx, proofJWT, jwk); err != nil {
			return nil, "", false, fmt.Errorf("%w: %w", ErrInvalidProof, err)
		}
	case ka != nil:
		if jwk = s.attestedSigner(ctx, proofJWT, ka); jwk == nil {
			return nil, "", false, fmt.Errorf("%w: proof is not signed by an attested key", ErrInvalidProof)
		}
	default:
		return nil, "", false, fmt.Errorf("%w: proof header missing jwk", ErrInvalidProof)
	}

	payload, err := jwt.DecodeJWTPayload(proofJWT)
	if err != nil {
		return nil, "", false, fmt.Errorf("%w: %w", ErrInvalidProof, err)
	}
	if aud, _ := payload["aud"].(string); aud != s.cfg.CredentialIssuer {
		return nil, "", false, fmt.Errorf("%w: proof audience mismatch", ErrInvalidProof)
	}
	if err := s.checkProofIat(payload); err != nil {
		return nil, "", false, err
	}
	nonce, _ := payload["nonce"].(string)
	if nonce == "" {
		return nil, "", false, fmt.Errorf("%w: proof missing nonce", ErrInvalidNonce)
	}
	// A key attestation made for another c_nonce belongs to another request (OpenID4VCI 1.0 Appendix D.1).
	if ka != nil && ka.Nonce != "" && ka.Nonce != nonce {
		return nil, "", false, fmt.Errorf("%w: key attestation nonce does not match the proof", ErrInvalidNonce)
	}

	if ka != nil {
		return ka.AttestedKeys, nonce, true, nil
	}
	return []map[string]interface{}{jwk}, nonce, false, nil
}

// checkAttestationProof validates a key attestation used as the proof (OpenID4VCI 1.0 Appendix F.3): it
// must carry the c_nonce, and covers every attested key.
func (s *openid4vciService) checkAttestationProof(
	ctx context.Context, token string,
) ([]map[string]interface{}, string, bool, error) {
	ka, err := s.verifyKeyAttestation(ctx, token)
	if err != nil {
		return nil, "", false, err
	}
	if ka.Nonce == "" {
		return nil, "", false, fmt.Errorf("%w: key attestation proof missing nonce", ErrInvalidNonce)
	}
	return ka.AttestedKeys, ka.Nonce, true, nil
}

// verifyKeyAttestation verifies a key attestation against the trusted wallet providers and the required
// key storage and user authentication levels.
func (s *openid4vciService) verifyKeyAttestation(
	ctx context.Context, token string,
) (*attestation.KeyAttestation, error) {
	policy := s.policy(ctx).KeyAttestation
	if !policy.enabled() {
		return nil, fmt.Errorf("%w: key attestations are not accepted", ErrInvalidProof)
	}
	ka, err := attestation.VerifyKey(token, attestation.KeyParams{
		Anchors:                    policy.Anchors,
		Now:                        time.Now(),
		Leeway:                     time.Minute,
		MaxAge:                     policy.MaxAge,
		RequiredKeyStorage:         policy.KeyStorage,
		RequiredUserAuthentication: policy.UserAuthentication,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidProof, err)
	}
	return ka, nil
}

// attestedSigner returns the attested key that signed the proof, or nil.
func (s *openid4vciService) attestedSigner(
	ctx context.Context, proofJWT string, ka *attestation.KeyAttestation,
) map[string]interface{} {
	for _, jwk := range ka.AttestedKeys {
		if s.verifyJWSWithJWK(ctx, proofJWT, jwk) == nil {
			return jwk
		}
	}
	return nil
}

// checkProofIat rejects proofs whose iat is in the future or older than the
// configured maximum age (replay protection).
func (s *openid4vciService) checkProofIat(payload map[string]interface{}) error {
	iatRaw, ok := payload["iat"].(float64)
	if !ok {
		return fmt.Errorf("%w: proof missing iat", ErrInvalidProof)
	}
	iat := time.Unix(int64(iatRaw), 0)
	now := time.Now()
	if iat.After(now.Add(time.Minute)) {
		return fmt.Errorf("%w: proof iat is in the future", ErrInvalidProof)
	}
	if s.cfg.ProofMaxAge > 0 && iat.Before(now.Add(-s.cfg.ProofMaxAge)) {
		return fmt.Errorf("%w: proof iat too old", ErrInvalidProof)
	}
	return nil
}

// consumeNonce validates a proof's c_nonce against the live nonce store and
// deletes it so it cannot be replayed.
func (s *openid4vciService) consumeNonce(ctx context.Context, nonce string) error {
	// Taking the nonce is atomic: of two requests presenting it, only one gets it.
	rec, ok, err := s.store.TakeNonce(ctx, nonce)
	if err != nil {
		return fmt.Errorf("failed to consume c_nonce: %w", err)
	}
	if !ok || rec == nil {
		return fmt.Errorf("%w: unknown c_nonce", ErrInvalidNonce)
	}
	if time.Now().After(rec.ExpiresAt) {
		return fmt.Errorf("%w: c_nonce expired", ErrInvalidNonce)
	}
	return nil
}

// verifyJWSWithJWK verifies a compact JWS against the public key in jwk.
func (s *openid4vciService) verifyJWSWithJWK(ctx context.Context, token string, jwk map[string]interface{}) error {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return fmt.Errorf("invalid JWS format")
	}
	header, err := jws.DecodeHeader(token)
	if err != nil {
		return err
	}
	// Only the algorithm the metadata advertises is accepted (proof_signing_alg_values_supported, ES256 as
	// HAIP requires), so a proof cannot pick a weaker or symmetric algorithm for its key.
	algStr, _ := header["alg"].(string)
	if algStr != string(jws.ES256) {
		return fmt.Errorf("unsupported proof algorithm %q", algStr)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return fmt.Errorf("invalid signature encoding: %w", err)
	}
	signingInput := []byte(parts[0] + "." + parts[1])

	return s.cryptoProvider.Verify(ctx, providers.KeyRef{PublicKeyJWK: jwk}, algStr, signingInput, sig)
}

// randomToken returns 32 cryptographically random bytes, base64url-encoded.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ecdsaDERToJWS converts a DER-encoded ASN.1 ECDSA signature to the raw r||s
// fixed-size format required by JWS (RFC 7518 §3.4).
func ecdsaDERToJWS(derSig []byte, alg string) []byte {
	var sig struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(derSig, &sig); err != nil {
		return derSig // not DER (e.g. Ed25519): return as-is
	}
	var coordLen int
	switch jws.Algorithm(alg) {
	case jws.ES256:
		coordLen = 32
	case jws.ES384:
		coordLen = 48
	case jws.ES512:
		coordLen = 66
	default:
		return derSig
	}
	raw := make([]byte, 2*coordLen)
	sig.R.FillBytes(raw[:coordLen])
	sig.S.FillBytes(raw[coordLen:])
	return raw
}

// newTxCode validates a transaction code request and generates the code, returning the tx_code object
// placed in the offer and the code value.
func newTxCode(req TxCodeRequest) (map[string]interface{}, string, error) {
	length := req.Length
	if length == 0 {
		length = defaultTxCodeLength
	}
	if length < minTxCodeLength || length > maxTxCodeLength {
		return nil, "", fmt.Errorf("%w: tx_code length must be between %d and %d",
			ErrInvalidRequest, minTxCodeLength, maxTxCodeLength)
	}
	if utf8.RuneCountInString(req.Description) > maxTxCodeDescriptionLength {
		return nil, "", fmt.Errorf("%w: tx_code description must not exceed %d characters",
			ErrInvalidRequest, maxTxCodeDescriptionLength)
	}
	mode := req.InputMode
	if mode == "" {
		mode = txCodeInputModeNumeric
	}
	var alphabet string
	switch mode {
	case txCodeInputModeNumeric:
		alphabet = txCodeNumericAlphabet
	case txCodeInputModeText:
		alphabet = txCodeTextAlphabet
	default:
		return nil, "", fmt.Errorf("%w: tx_code input_mode must be numeric or text", ErrInvalidRequest)
	}

	value := make([]byte, length)
	for i := range value {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return nil, "", fmt.Errorf("%w: failed to generate tx_code: %w", ErrIssuance, err)
		}
		value[i] = alphabet[n.Int64()]
	}

	spec := map[string]interface{}{"input_mode": mode, "length": length}
	if req.Description != "" {
		spec["description"] = req.Description
	}
	return spec, string(value), nil
}

// applyTxCodePolicy settles the transaction code of an offer request: whether it has one, how long it is and how
// it is sent. The credentials of the offer can ask for a code, or go without one, in place of the settings'; the
// project's length is a floor, as a shorter code would be easier to guess than the policy allows.
func applyTxCodePolicy(req *PreAuthorizedOfferRequest, policy serviceConfig, prefs offerPreferences) error {
	required := policy.TxCodeRequired
	switch prefs.txCode {
	case credential.TxCodeRequired:
		required = true
	case credential.TxCodeNone:
		required = false
	}
	switch {
	case req.TxCode == nil && required:
		req.TxCode = &TxCodeRequest{Length: policy.TxCodeLength}
	case req.TxCode != nil && req.TxCode.Length == 0:
		req.TxCode.Length = policy.TxCodeLength
	case req.TxCode != nil && req.TxCode.Length < policy.TxCodeLength:
		return fmt.Errorf("%w: tx_code length must be at least %d", ErrInvalidRequest, policy.TxCodeLength)
	}
	// A request that names no channel uses the one of the offer's credentials, then the settings'.
	if req.TxCode != nil && req.TxCode.Delivery == "" {
		req.TxCode.Delivery = prefs.channel
	}
	return nil
}
