// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"crypto/rand"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/preauthcode"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/jose/sdjwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// OpenID4VCIServiceInterface is the contract for the OpenID4VCI issuer service,
// consumed by the HTTP handler.
type OpenID4VCIServiceInterface interface {
	GetMetadata(ctx context.Context) map[string]interface{}
	GenerateCredentialOffer(ctx context.Context, configID string) (map[string]interface{}, string, error)
	GetCredentialOffer(ctx context.Context, id string) (map[string]interface{}, error)
	GenerateNonce(ctx context.Context) (string, error)
	IssueCredential(ctx context.Context, accessToken string, body []byte) (*CredentialResponse, error)
	CreatePreAuthorizedOffer(ctx context.Context, req PreAuthorizedOfferRequest) (*PreAuthorizedOfferResponse, error)
}

var _ OpenID4VCIServiceInterface = (*openid4vciService)(nil)

// templateProperty is the inbound-client property holding the application template identifier.
// It mirrors the key the application service persists (application.propTemplate).
const templateProperty = "template"

// walletTemplates are the application template identifiers assigned to OpenID4VCI wallet
// applications. Credential issuance is restricted to clients registered under one of these.
var walletTemplates = []string{"wallet", "wallet-embedded"}

// ouProjectReader reads the project of an organization unit; the OU service satisfies it.
type ouProjectReader interface {
	GetOrganizationUnitProjectID(ctx context.Context, id string) (string, *tidcommon.ServiceError)
	GetSystemOUID(ctx context.Context) (string, *tidcommon.ServiceError)
}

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
	store          openID4VCIStoreInterface
	tokenValidator tokenservice.TokenValidatorInterface
	userService    user.UserServiceInterface
	creds          credential.CredentialConfigurationServiceInterface
	actors         providers.ActorProvider
	authz          sysauthz.SystemAuthorizationServiceInterface
	// ous decides whether an organization unit belongs to the project of a credential configuration.
	ous ouProjectReader
	// preAuthCodes holds pre-authorized codes; nil when the pre-authorized_code grant is not allowed.
	preAuthCodes preauthcode.StoreInterface
	// bus receives the audit events of offer creation.
	bus eventbus.EventBusInterface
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
	ous ouProjectReader,
	preAuthCodes preauthcode.StoreInterface,
	bus eventbus.EventBusInterface,
) (OpenID4VCIServiceInterface, error) {
	if cryptoProvider == nil || store == nil ||
		tokenValidator == nil || userService == nil || creds == nil || actors == nil || authz == nil || ous == nil {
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
		ous:            ous,
		preAuthCodes:   preAuthCodes,
		bus:            bus,
	}, nil
}

const (
	// credentialOfferScheme is the URI scheme wallets handle for credential offers.
	credentialOfferScheme = "openid-credential-offer://" //nolint:gosec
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
	return buildMetadata(s.cfg, configs)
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
	deepLink := credentialOfferScheme + "?credential_offer_uri=" + url.QueryEscape(offerURI)
	return offer, deepLink, nil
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
	// The issuer backend vouched for the user of a pre-authorized token for the credentials of its offer, not for
	// any other configuration the user could receive: the token always holds those only, whatever enforce_scope is.
	grantType, _ := claims.Claims["grant_type"].(string)
	preAuthorized := grantType == string(providers.GrantTypePreAuthorizedCode)
	authorized := claims.Scopes
	if preAuthorized {
		authorized = preauthcode.AuthorizedCredentials(claims.Claims[oauth2const.ClaimAuthorizationDetails])
	}
	enforceScope := s.cfg.EnforceScope || preAuthorized

	var req CredentialRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidRequest, err)
	}

	cred, err := s.authorizedCredential(ctx, req.CredentialConfigurationID, authorized, enforceScope, preAuthorized)
	if err != nil {
		return nil, err
	}
	if preAuthorized {
		if err := s.checkSubjectProject(ctx, subject, cred.ProjectID); err != nil {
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

	holderJWKs, err := s.verifyProofs(ctx, proofs)
	if err != nil {
		return nil, err
	}

	sdClaims, err := s.resolveClaims(ctx, subject, cred.SDClaims)
	if err != nil {
		return nil, err
	}

	validity := s.cfg.CredentialValidity
	if cred.Validity > 0 {
		validity = cred.Validity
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
		combined, _, err := sdjwt.Issue(sdjwt.IssueParams{
			Header:          sigHeader,
			Issuer:          s.cfg.CredentialIssuer,
			VCT:             cred.VCT,
			IssuedAt:        now,
			ExpiresAt:       now.Add(validity),
			SelectiveClaims: sdClaims,
			AlwaysVisible:   map[string]interface{}{"sub": subject},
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

// buildMetadata assembles the OpenID4VCI credential issuer metadata document
// served at /.well-known/openid-credential-issuer.
func buildMetadata(cfg serviceConfig, creds []credential.CredentialConfigurationDTO) map[string]interface{} {
	configs := make(map[string]interface{}, len(creds))
	for _, c := range creds {
		format := c.Format
		if format == "" {
			format = credential.DefaultCredentialFormat
		}
		entry := map[string]interface{}{
			"format": format,
			"scope":  c.Handle,
			"vct":    c.VCT,
			"cryptographic_binding_methods_supported": []string{"jwk"},
			"credential_signing_alg_values_supported": []string{"ES256"},
			"proof_types_supported": map[string]interface{}{
				"jwt": map[string]interface{}{
					"proof_signing_alg_values_supported": []string{"ES256"},
				},
			},
		}
		if d := credentialDisplay(c.Name, c.Description, c.Display); d != nil {
			entry["display"] = d
		}
		if cl := credentialClaims(c.Claims); cl != nil {
			entry["claims"] = cl
		}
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

// credentialClaims builds the claims description array for the metadata document.
//
// OID4VCI 1.0 Final section 12.2.4 defines claims as an array of claims description objects
// (Appendix B.1), each identifying its claim with a Claims Path Pointer rather than by being
// keyed on the claim name. Earlier drafts used a name-keyed object, which the final
// specification replaced.
//
// Returns nil when there are no claims, since the field is optional and the specification
// requires a non-empty array when it is present.
func credentialClaims(claims []credential.ClaimMapping) []interface{} {
	out := make([]interface{}, 0, len(claims))
	for _, c := range claims {
		if c.Name == "" {
			continue
		}
		// The pointer selects a top-level member of the credential subject. Claims are flat
		// here, so it is always a single path segment.
		entry := map[string]interface{}{
			"path": []interface{}{c.Name},
		}
		if c.DisplayName != "" {
			entry["display"] = []interface{}{
				map[string]interface{}{"name": c.DisplayName},
			}
		}
		out = append(out, entry)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// credentialDisplay builds the metadata display array from the configuration's
// admin-facing name/description and its optional locale/logo, or nil if none are set.
func credentialDisplay(name, description string, d *credential.CredentialDisplay) []interface{} {
	entry := map[string]interface{}{}
	if name != "" {
		entry["name"] = name
	}
	if description != "" {
		entry["description"] = description
	}
	if d != nil {
		if d.Locale != "" {
			entry["locale"] = d.Locale
		}
		if d.LogoURI != "" {
			entry["logo"] = map[string]interface{}{"uri": d.LogoURI}
		}
	}
	if len(entry) == 0 {
		return nil
	}
	return []interface{}{entry}
}

// verifyWalletClient resolves the application registered behind the access token's client_id and
// requires it to be a wallet application. Credential issuance is reserved for wallets, so a token
// minted for an unrelated application cannot be replayed against the credential endpoint. A failure to read
// the application is a server error, not a refusal.
func (s *openid4vciService) verifyWalletClient(ctx context.Context, clientID string) error {
	oauthClient, svcErr := s.actors.GetOAuthClientByClientID(ctx, clientID)
	if svcErr != nil && svcErr.Type == tidcommon.ServerErrorType {
		return fmt.Errorf("%w: failed to read the client", ErrIssuance)
	}
	if svcErr != nil || oauthClient == nil {
		return fmt.Errorf("%w: unknown client", ErrInvalidToken)
	}
	inbound, svcErr := s.actors.GetInboundClientByID(ctx, oauthClient.ID)
	if svcErr != nil && svcErr.Type == tidcommon.ServerErrorType {
		return fmt.Errorf("%w: failed to read the application of the client", ErrIssuance)
	}
	if svcErr != nil || inbound == nil {
		return fmt.Errorf("%w: unknown application for client", ErrInvalidToken)
	}
	template, _ := inbound.Properties[templateProperty].(string)
	if !slices.Contains(walletTemplates, template) {
		return fmt.Errorf("%w: client is not a wallet application", ErrInvalidToken)
	}
	return nil
}

// authorizedCredential resolves the credential configuration the request is
// authorized for. When a credential_configuration_id is supplied it must match a
// managed credential, and be in the token's scopes when enforceScope is set. Without a
// configuration id, the first managed credential whose scope is in the token is used.
func (s *openid4vciService) authorizedCredential(
	ctx context.Context, configID string, scopes []string, enforceScope, preAuthorized bool,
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
		if preAuthorized && !dto.PreAuthorizedAllowed() {
			return credentialConfig{}, errPreAuthorizedNotAllowed(dto.Handle)
		}
		return dtoToCredentialConfig(*dto), nil
	}

	configs, svcErr := s.creds.ListCredentialConfigurations(security.WithRuntimeContext(ctx))
	if svcErr != nil {
		return credentialConfig{}, fmt.Errorf("%w: failed to resolve credential configurations", ErrIssuance)
	}
	for _, dto := range configs {
		if scopeSet[dto.Handle] && (!preAuthorized || dto.PreAuthorizedAllowed()) {
			return dtoToCredentialConfig(dto), nil
		}
	}
	return credentialConfig{}, fmt.Errorf("%w: no authorized credential scope present", ErrInvalidToken)
}

// errPreAuthorizedNotAllowed is the refusal of a pre-authorized token for a credential configuration that no
// longer allows pre-authorized offers: switching the setting off also stops the offers already created.
func errPreAuthorizedNotAllowed(handle string) error {
	return fmt.Errorf("%w: pre-authorized offers are not allowed for the credential configuration %q",
		ErrInvalidToken, handle)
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
	var validity time.Duration
	if dto.ValiditySeconds != nil {
		validity = time.Duration(*dto.ValiditySeconds) * time.Second
	}
	return credentialConfig{
		Format:    format,
		VCT:       dto.VCT,
		SDClaims:  names,
		Validity:  validity,
		ProjectID: dto.ProjectID,
	}
}

// resolveClaims loads the authenticated subject's profile attributes and selects
// the configured selectively disclosable claims for the credential.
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
	for _, name := range claimNames {
		if v, ok := attrs[name]; ok {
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
func (s *openid4vciService) verifyProofs(ctx context.Context, proofs []Proof) ([]map[string]interface{}, error) {
	jwks := make([]map[string]interface{}, 0, len(proofs))
	nonces := make([]string, 0, len(proofs))
	for _, proof := range proofs {
		jwk, nonce, err := s.checkProof(ctx, proof)
		if err != nil {
			return nil, err
		}
		jwks = append(jwks, jwk)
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

// checkProof validates a single holder proof JWT — proof typ, signature (against
// the embedded jwk), audience, and iat freshness — and returns the holder's
// confirmation JWK and the proof's c_nonce.
func (s *openid4vciService) checkProof(ctx context.Context, proof Proof) (map[string]interface{}, string, error) {
	if proof.ProofType != "jwt" || proof.JWT == "" {
		return nil, "", fmt.Errorf("%w: proof must be a jwt proof", ErrInvalidProof)
	}

	header, err := jws.DecodeHeader(proof.JWT)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidProof, err)
	}
	if typ, _ := header["typ"].(string); typ != proofType {
		return nil, "", fmt.Errorf("%w: unexpected proof typ %q", ErrInvalidProof, typ)
	}
	jwk, ok := header["jwk"].(map[string]interface{})
	if !ok || len(jwk) == 0 {
		return nil, "", fmt.Errorf("%w: proof header missing jwk", ErrInvalidProof)
	}

	if err := s.verifyJWSWithJWK(ctx, proof.JWT, jwk); err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidProof, err)
	}

	payload, err := jwt.DecodeJWTPayload(proof.JWT)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %w", ErrInvalidProof, err)
	}
	if aud, _ := payload["aud"].(string); aud != s.cfg.CredentialIssuer {
		return nil, "", fmt.Errorf("%w: proof audience mismatch", ErrInvalidProof)
	}
	if err := s.checkProofIat(payload); err != nil {
		return nil, "", err
	}
	nonce, _ := payload["nonce"].(string)
	if nonce == "" {
		return nil, "", fmt.Errorf("%w: proof missing nonce", ErrInvalidNonce)
	}

	return jwk, nonce, nil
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
	rec, ok := s.store.GetNonce(ctx, nonce)
	if !ok || rec == nil {
		return fmt.Errorf("%w: unknown c_nonce", ErrInvalidNonce)
	}
	if err := s.store.DeleteNonce(ctx, nonce); err != nil {
		return fmt.Errorf("failed to consume c_nonce: %w", err)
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
	algStr, _ := header["alg"].(string)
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
	// Checked after the project, so that the handle of a configuration of another project is not revealed.
	if prefs.notAllowed != "" {
		return nil, nil, fmt.Errorf("%w: pre-authorized offers are not allowed for the credential configuration %q",
			ErrInvalidRequest, prefs.notAllowed)
	}
	if req.ClientID != "" {
		if err := s.verifyWalletClient(ctx, req.ClientID); errors.Is(err, ErrIssuance) {
			return nil, nil, err
		} else if err != nil {
			return nil, nil, fmt.Errorf("%w: client_id is not a wallet application", ErrInvalidRequest)
		}
	}

	code, err := randomToken()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: failed to generate pre-authorized code: %w", ErrIssuance, err)
	}
	ttl := s.cfg.PreAuthorizedCodeTTL
	if ttl <= 0 {
		ttl = defaultPreAuthorizedCodeTTL
	}
	if err := applyTxCodePolicy(&req, s.cfg, prefs); err != nil {
		return nil, nil, err
	}
	expiresAt := time.Now().Add(ttl)
	grant := map[string]interface{}{"pre-authorized_code": code}
	rec := &preauthcode.Record{
		UserID:                     req.UserID,
		CredentialConfigurationIDs: handles,
		ClientID:                   req.ClientID,
		ExpiresAt:                  expiresAt,
	}

	var txCode string
	if req.TxCode != nil {
		spec, value, txErr := newTxCode(*req.TxCode)
		if txErr != nil {
			return nil, nil, txErr
		}
		grant["tx_code"] = spec
		txCode = value
		rec.TxCodeHash = preauthcode.Digest(value)
		// Only an explicit request is stored: no value follows the server's limit at redemption.
		rec.MaxAttempts = req.TxCode.MaxAttempts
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
		CredentialOfferURI: credentialOfferScheme + "?credential_offer_uri=" + url.QueryEscape(offerURI),
		TxCode:             txCode,
		ExpiresIn:          int64(ttl.Seconds()),
	}, handles, nil
}

// offeredCredentials resolves the credential configurations an offer grants to their handles, without
// duplicates, failing on an unknown one.
// The configurations must belong to one project: an offer mixing projects is refused, so the check that the
// user is in that project covers every credential of the offer.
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
		if svcErr != nil && svcErr.Type == tidcommon.ServerErrorType {
			return nil, "", offerPreferences{}, fmt.Errorf("%w: failed to read a credential configuration", ErrIssuance)
		}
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
		if !cred.PreAuthorizedAllowed() && prefs.notAllowed == "" {
			prefs.notAllowed = cred.Handle
		}
		if cred.TxCodeSetting() == credential.TxCodeRequired {
			prefs.txCode = credential.TxCodeRequired
		}
		allNone = allNone && cred.TxCodeSetting() == credential.TxCodeNone
	}
	// One credential that asks for a code is enough; the offer goes without only when all of them agree to.
	if prefs.txCode == "" && allNone && len(handles) > 0 {
		prefs.txCode = credential.TxCodeNone
	}
	return handles, projectID, prefs, nil
}

// offerPreferences are what the credentials of an offer ask of its transaction code, in place of the server
// configuration's.
type offerPreferences struct {
	// txCode is credential.TxCodeRequired or credential.TxCodeNone, or empty to follow the server configuration.
	txCode string
	// notAllowed is the handle of a credential configuration of the offer that does not allow pre-authorized
	// offers, or empty when all of them do.
	notAllowed string
}

// authorizeOfferUser checks the user exists and the caller may issue verifiable credentials in the user's
// organization unit. Both failures return ErrUnknownOfferUser; a failure to decide is a server error.
func (s *openid4vciService) authorizeOfferUser(ctx context.Context, userID string) (*providers.User, error) {
	u, svcErr := s.userService.GetUser(security.WithRuntimeContext(ctx), userID, false)
	if svcErr != nil && svcErr.Type == tidcommon.ServerErrorType {
		return nil, fmt.Errorf("%w: failed to read the user of the offer", ErrIssuance)
	}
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
	inProject, err := s.ouInProject(ctx, ouID, projectID)
	if err != nil {
		return fmt.Errorf("%w: failed to check the project of the credential configurations: %w", ErrIssuance, err)
	}
	if !inProject {
		return ErrUnsupportedCredential
	}
	return nil
}

// checkSubjectProject repeats checkOfferProject when a pre-authorized token asks for a credential: the
// configuration or the user can have moved to another project since the offer was created.
func (s *openid4vciService) checkSubjectProject(ctx context.Context, userID, projectID string) error {
	if projectID == "" {
		return nil
	}
	u, svcErr := s.userService.GetUser(security.WithRuntimeContext(ctx), userID, false)
	if svcErr != nil && svcErr.Type == tidcommon.ServerErrorType {
		return fmt.Errorf("%w: failed to read the user of the credential", ErrIssuance)
	}
	if svcErr != nil || u == nil {
		return fmt.Errorf("%w: %s", ErrUserNotFound, userID)
	}
	return s.checkOfferProject(security.WithRuntimeContext(ctx), u.OUID, projectID)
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

// applyTxCodePolicy settles the transaction code of an offer request: whether it has one and how long it is.
// The credentials of the offer can ask for a code, or go without one, in place of the server configuration's; a
// request cannot ask for a code when they all say none. The configured length is a floor, as a shorter code would
// be easier to guess than the policy allows, and the configured attempts are a ceiling, so a request can only be
// stricter.
func applyTxCodePolicy(req *PreAuthorizedOfferRequest, policy serviceConfig, prefs offerPreferences) error {
	required := policy.TxCodeRequired
	switch prefs.txCode {
	case credential.TxCodeRequired:
		required = true
	case credential.TxCodeNone:
		if req.TxCode != nil {
			return fmt.Errorf("%w: the credential configuration says no PIN, so the request cannot ask for a tx_code",
				ErrInvalidRequest)
		}
		required = false
	}
	if req.TxCode != nil {
		ceiling := policy.TxCodeMaxAttempts
		if ceiling <= 0 {
			ceiling = defaultTxCodeMaxAttempts
		}
		if req.TxCode.MaxAttempts < 0 || req.TxCode.MaxAttempts > ceiling {
			return fmt.Errorf("%w: tx_code max_attempts must be at most %d", ErrInvalidRequest, ceiling)
		}
	}
	switch {
	case req.TxCode == nil && required:
		req.TxCode = &TxCodeRequest{Length: policy.TxCodeLength}
	case req.TxCode != nil && req.TxCode.Length == 0:
		req.TxCode.Length = policy.TxCodeLength
	case req.TxCode != nil && req.TxCode.Length < policy.TxCodeLength:
		return fmt.Errorf("%w: tx_code length must be at least %d", ErrInvalidRequest, policy.TxCodeLength)
	}
	return nil
}

// ouInProject reports whether an organization unit is one the project includes: the system organization unit,
// which every project includes, or one that belongs to the project. A credential configuration in no project
// matches every organization unit, and an organization unit that does not exist is in no project.
func (s *openid4vciService) ouInProject(ctx context.Context, ouID, projectID string) (bool, error) {
	if projectID == "" {
		return true, nil
	}
	ouProject, svcErr := s.ous.GetOrganizationUnitProjectID(ctx, ouID)
	switch {
	case svcErr == nil:
		if ouProject == projectID {
			return true, nil
		}
	case svcErr.Code != ou.ErrorOrganizationUnitNotFound.Code:
		return false, fmt.Errorf("read the project of organization unit %s: %s", ouID, svcErr.Code)
	}
	// Only now is the system organization unit read: most organization units are decided above.
	systemOUID, svcErr := s.ous.GetSystemOUID(ctx)
	if svcErr != nil {
		return false, fmt.Errorf("read the system organization unit: %s", svcErr.Code)
	}
	return ouID != "" && ouID == systemOUID, nil
}
