// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"crypto/ecdsa"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/vc/verifier"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// walletInterface is the internal interface consumed by the wallet-facing HTTP handler.
type walletInterface interface {
	GetRequestObject(ctx context.Context, state, walletNonce string) (string, *tidcommon.ServiceError)
	SubmitResponse(ctx context.Context, state string, resp walletResponse) (
		*VerifiedPresentation, string, *tidcommon.ServiceError,
	)
	SubmitError(ctx context.Context, state, code, description string) *tidcommon.ServiceError
	ExchangeResponseCode(ctx context.Context, state, responseCode, binding string) (
		*ResponseCodeExchange, *tidcommon.ServiceError,
	)
}

// OpenID4VP protocol constants.
const (
	ResponseTypeVPToken     = "vp_token"
	DefaultResponseEncValue = "A128GCM"
	defaultRequestValidity  = 5 * time.Minute
	requestObjectType       = "oauth-authz-req+jwt"
	keyThumbprintURNPrefix  = "urn:ietf:params:oauth:jwk-thumbprint:sha-256:"
)

// Supported request_uri_method values (OpenID4VP §5.10).
const (
	RequestURIMethodGet  = "get"
	RequestURIMethodPost = "post"
)

// normalizeRequestURIMethod validates a configured request_uri_method, defaulting to "get" when empty.
func normalizeRequestURIMethod(method string) (string, error) {
	switch m := strings.ToLower(strings.TrimSpace(method)); m {
	case "", RequestURIMethodGet:
		return RequestURIMethodGet, nil
	case RequestURIMethodPost:
		return RequestURIMethodPost, nil
	default:
		return "", fmt.Errorf("%w: unsupported request_uri_method %q", ErrPolicy, method)
	}
}

// metadataClaims are the SD-JWT VC claims about the credential itself rather than its holder; they
// are left out of the verified claims.
var metadataClaims = []string{"iss", "vct", "cnf", "iat", "exp", "nbf", "status", "_sd_alg"}

// i18nRefPattern matches an i18n template reference such as {{t(custom:app.123.name)}}.
var i18nRefPattern = regexp.MustCompile(`^\{\{\s*t\([^)]+\)\s*\}\}$`)

// GetRequestObject builds and signs the request object (JAR) for state. The request object can be
// fetched again until the wallet responds, since the wallet may retry the fetch; every fetch carries
// the same nonce, state and encryption key. A non-empty walletNonce (request_uri_method=post) is
// echoed in the wallet_nonce claim.
func (s *openid4vpService) GetRequestObject(
	ctx context.Context, state, walletNonce string,
) (string, *tidcommon.ServiceError) {
	rs, err := s.load(ctx, state)
	if err != nil {
		return "", toServiceError(err)
	}

	if rs.Status != StatusPending && rs.Status != StatusStarted {
		return "", &ErrorUnknownState
	}
	verifierClientConfig, err := s.resolveVerifierClientConfig(ctx, rs.VerifierID)
	if err != nil {
		return "", toServiceError(s.failOnInvalidConfig(ctx, rs, err))
	}
	vcVerifier, err := s.resolveVCVerifier(ctx, verifierClientConfig)
	if err != nil {
		// Mark the request failed so the browser polling it does not wait until the state expires.
		return "", toServiceError(s.fail(ctx, rs, err))
	}
	responseMode := responseModeOf(verifierClientConfig)
	if responseMode == providers.ResponseModeDirectPostJWT && rs.EphemeralKey == nil {
		return "", &tidcommon.InternalServerError
	}
	var ephemeralKey *ecdsa.PublicKey
	if responseMode == providers.ResponseModeDirectPostJWT {
		ephemeralKey = &rs.EphemeralKey.PublicKey
	}

	claims, err := buildRequestObject(requestConfig{
		ClientID:          rs.ClientID,
		ClientName:        rs.ClientName,
		LogoURI:           rs.ClientLogoURI,
		ResponseURI:       s.responseURI(state),
		ResponseMode:      responseMode,
		Audience:          s.cfg.RequestAudience,
		Validity:          time.Duration(s.cfg.RequestValiditySeconds) * time.Second,
		DCQL:              verifierClientConfig.DCQL,
		VPFormatParams:    vcVerifier.VPFormatParams(),
		ResponseEncValues: s.cfg.ResponseEncValues,
		VerifierInfo:      verifierClientConfig.VerifierInfo,
	}, requestParams{
		Nonce:        rs.Nonce,
		State:        state,
		EphemeralKey: ephemeralKey,
		IssuedAt:     time.Now(),
		WalletNonce:  walletNonce,
	})
	if err != nil {
		return "", toServiceError(err)
	}
	jar, err := s.signRequestObject(ctx, claims)
	if err != nil {
		return "", toServiceError(err)
	}
	if rs.Status == StatusStarted {
		return jar, nil
	}

	rs.Status = StatusStarted
	swapped, err := s.store.CompareAndSwapRequestState(ctx, rs)
	if err != nil {
		s.logger.Error(ctx, "Failed to mark OpenID4VP request as started",
			log.String("state", state), log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	if !swapped {
		return "", &ErrorUnknownState
	}
	return jar, nil
}

// SubmitResponse verifies a wallet VP response, decrypting it for direct_post.jwt, and records the
// outcome. The response must use the response mode the request object asked for.
func (s *openid4vpService) SubmitResponse(
	ctx context.Context, state string, walletResp walletResponse,
) (*VerifiedPresentation, string, *tidcommon.ServiceError) {
	rs, err := s.load(ctx, state)
	if err != nil {
		return nil, "", toServiceError(err)
	}
	// The wallet answers only after fetching the request object, and only once.
	if rs.Status != StatusStarted {
		return nil, "", &ErrorUnknownState
	}
	verifierClientConfig, err := s.resolveVerifierClientConfig(ctx, rs.VerifierID)
	if err != nil {
		return nil, "", toServiceError(s.failOnInvalidConfig(ctx, rs, err))
	}

	// Claim the request before verifying, so a concurrent or repeated response is rejected.
	rs.Status = StatusReceived
	swapped, err := s.store.CompareAndSwapRequestState(ctx, rs)
	if err != nil {
		s.logger.Error(ctx, "Failed to mark OpenID4VP request as received",
			log.String("state", state), log.Error(err))
		return nil, "", &tidcommon.InternalServerError
	}
	if !swapped {
		return nil, "", &ErrorUnknownState
	}

	plaintext, err := authorizationResponseBody(state, walletResp, responseModeOf(verifierClientConfig),
		rs.EphemeralKey)
	if err != nil {
		return nil, "", toServiceError(s.fail(ctx, rs, err))
	}

	resp, err := parseAuthorizationResponse(plaintext)
	if err != nil {
		return nil, "", toServiceError(s.fail(ctx, rs, err))
	}
	if resp.State != "" && resp.State != state {
		return nil, "", toServiceError(s.fail(ctx, rs, ErrStateMismatch))
	}

	// For now only the first credential query of the DCQL query is considered: its presentation is
	// verified and any other credential queries are ignored. resolveVerifierClientConfig ensures
	// there is at least one.
	credentialQuery := verifierClientConfig.DCQL.Credentials[0]

	presentation, err := resp.presentationFor(credentialQuery.ID)
	if err != nil {
		return nil, "", toServiceError(s.fail(ctx, rs, err))
	}

	vcVerifier, err := s.resolveVCVerifier(ctx, verifierClientConfig)
	if err != nil {
		return nil, "", toServiceError(s.fail(ctx, rs, err))
	}

	vp, err := verifyPresentation(ctx, vcVerifier, presentation, rs.Nonce, rs.ClientID,
		credentialQuery, s.cfg, verifierClientConfig)
	if err != nil {
		return nil, "", toServiceError(s.fail(ctx, rs, err))
	}

	rs.Status = StatusCompleted
	responseCode := ""
	if rs.RequireUserCodeConfirmation {
		responseCode, err = randomToken()
		if err != nil {
			return nil, "", toServiceError(s.fail(ctx, rs,
				fmt.Errorf("failed to generate response code: %w", err)))
		}
		rs.Status = StatusVerified
		rs.ResponseCodeHash = hashSecret(responseCode)
		rs.ResponseCodeExpiresAt = time.Now().Add(time.Duration(s.cfg.ResponseCodeTTLSeconds) * time.Second)
	}
	rs.Result = vp
	rs.ValidatedVP = presentation
	swapped, err = s.store.CompareAndSwapRequestState(ctx, rs)
	if err != nil {
		// Mark the request failed so the browser polling it does not wait until the state expires.
		rs.Result = nil
		rs.ValidatedVP = nil
		return nil, "", toServiceError(s.fail(ctx, rs,
			fmt.Errorf("failed to persist verification result: %w", err)))
	}
	if !swapped {
		return nil, "", &ErrorUnknownState
	}

	redirect := ""
	if s.cfg.ResultRedirectURI != "" {
		redirect = withState(s.cfg.ResultRedirectURI, state)
		if responseCode != "" {
			// The fragment keeps the response_code out of server logs and Referer headers.
			redirect += "#response_code=" + url.QueryEscape(responseCode)
		}
	}
	return vp, redirect, nil
}

// SubmitError records a wallet-reported error (e.g. access_denied) and marks the transaction failed.
func (s *openid4vpService) SubmitError(
	ctx context.Context, state, code, description string,
) *tidcommon.ServiceError {
	rs, err := s.load(ctx, state)
	if err != nil {
		return toServiceError(err)
	}
	if rs.Status != StatusPending && rs.Status != StatusStarted {
		return &ErrorUnknownState
	}
	reason := code
	if description != "" {
		reason = code + ": " + description
	}
	_ = s.fail(ctx, rs, fmt.Errorf("wallet reported error: %s", reason))
	return nil
}

func (s *openid4vpService) requestURI(state string) string {
	return withState(s.requestURL, state)
}

func (s *openid4vpService) responseURI(state string) string {
	return withState(s.responseURL, state)
}

// withState appends the state query parameter to a base URL.
func withState(base, state string) string {
	sep := "?"
	if u, err := url.Parse(base); err == nil && u.RawQuery != "" {
		sep = "&"
	}
	return base + sep + "state=" + url.QueryEscape(state)
}

// authorizationResponseBody returns the JSON authorization response body the wallet posted in
// responseMode. A direct_post.jwt response is decrypted with ephemeralKey; a direct_post vp_token is
// wrapped with state. A response in the other mode is rejected, so an encrypted request cannot be answered in
// the clear.
func authorizationResponseBody(
	state string, resp walletResponse, responseMode providers.ResponseMode, ephemeralKey *ecdsa.PrivateKey,
) ([]byte, error) {
	switch responseMode {
	case providers.ResponseModeDirectPost:
		if resp.VPToken == "" || resp.Response != "" {
			return nil, fmt.Errorf("%w: direct_post response requires vp_token", ErrInvalidResponse)
		}
		if !json.Valid([]byte(resp.VPToken)) {
			return nil, fmt.Errorf("%w: vp_token is not valid JSON", ErrInvalidResponse)
		}
		body, err := json.Marshal(map[string]interface{}{
			"state":    state,
			"vp_token": json.RawMessage(resp.VPToken),
		})
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
		}
		return body, nil
	default:
		if resp.Response == "" || resp.VPToken != "" {
			return nil, fmt.Errorf("%w: direct_post.jwt response requires an encrypted response",
				ErrInvalidResponse)
		}
		if ephemeralKey == nil {
			return nil, fmt.Errorf("%w: ephemeral key not available for decryption", ErrInvalidResponse)
		}
		plaintext, err := jwe.DecryptWithKey(resp.Response, ephemeralKey)
		if err != nil {
			return nil, fmt.Errorf("%w: decryption failed: %w", ErrInvalidResponse, err)
		}
		return plaintext, nil
	}
}

// responseModeOf returns the response mode of the verifier client configuration, defaulting to
// direct_post.jwt.
func responseModeOf(cfg *providers.VCVerifierClientConfig) providers.ResponseMode {
	if cfg.ResponseMode == "" {
		return providers.ResponseModeDirectPostJWT
	}
	return cfg.ResponseMode
}

// WalletAuthorizationURI builds the wallet deep link carrying the client_id, request_uri and
// request_uri_method ("get" when empty). base is the deep link base; empty means openid4vp://.
func WalletAuthorizationURI(base, clientID, requestURI, requestURIMethod string) string {
	if base == "" {
		base = defaultWalletURI
	}
	if requestURIMethod == "" {
		requestURIMethod = RequestURIMethodGet
	}
	v := url.Values{}
	v.Set("client_id", clientID)
	v.Set("request_uri", requestURI)
	v.Set("request_uri_method", requestURIMethod)
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return base + sep + v.Encode()
}

// buildRequestObject assembles the OpenID4VP signed-request (JAR) claims.
func buildRequestObject(cfg requestConfig, params requestParams) (map[string]interface{}, error) {
	if cfg.ClientID == "" {
		return nil, fmt.Errorf("%w: client_id is required", ErrPolicy)
	}
	if cfg.ResponseURI == "" {
		return nil, fmt.Errorf("%w: response_uri is required", ErrPolicy)
	}
	if params.Nonce == "" || params.State == "" {
		return nil, fmt.Errorf("%w: nonce and state are required", ErrPolicy)
	}
	responseMode := cfg.ResponseMode
	if responseMode == "" {
		responseMode = providers.ResponseModeDirectPostJWT
	}
	if responseMode == providers.ResponseModeDirectPostJWT && params.EphemeralKey == nil {
		return nil, fmt.Errorf("%w: ephemeral encryption key is required", ErrPolicy)
	}

	if len(cfg.DCQL.Credentials) == 0 {
		return nil, fmt.Errorf("%w: dcql_query requires at least one credential query", ErrPolicy)
	}

	clientMetadata, err := buildClientMetadata(cfg, params, responseMode)
	if err != nil {
		return nil, err
	}

	validity := cfg.Validity
	if validity == 0 {
		validity = defaultRequestValidity
	}
	iat := params.IssuedAt
	if iat.IsZero() {
		iat = time.Now()
	}

	request := map[string]interface{}{
		"iss":             cfg.ClientID,
		"response_type":   ResponseTypeVPToken,
		"response_mode":   string(responseMode),
		"client_id":       cfg.ClientID,
		"response_uri":    cfg.ResponseURI,
		"nonce":           params.Nonce,
		"state":           params.State,
		"iat":             iat.Unix(),
		"exp":             iat.Add(validity).Unix(),
		"dcql_query":      cfg.DCQL,
		"client_metadata": clientMetadata,
	}
	// Omit SIOP audience for a pure vp_token request; some wallets treat it as SIOP if present.
	if cfg.Audience != "" {
		request["aud"] = cfg.Audience
	}
	if len(cfg.VerifierInfo) > 0 {
		request["verifier_info"] = cfg.VerifierInfo
	}
	if params.WalletNonce != "" {
		request["wallet_nonce"] = params.WalletNonce
	}
	return request, nil
}

// buildClientMetadata advertises the requested credential format, the display name and logo of the
// requesting application and, for direct_post.jwt, the ephemeral encryption key and supported
// response enc algorithms.
func buildClientMetadata(
	cfg requestConfig, params requestParams, responseMode providers.ResponseMode,
) (map[string]interface{}, error) {
	formatParams := cfg.VPFormatParams
	if formatParams == nil {
		// A nil map would be sent as null instead of an empty object.
		formatParams = map[string]interface{}{}
	}
	// This version supports a single credential query only. SubmitResponse verifies just the first one, so
	// only its format is advertised, even though dcql_query carries every configured query. Supporting
	// several queries requires advertising the format of each of them here.
	metadata := map[string]interface{}{
		"vp_formats_supported": map[string]interface{}{cfg.DCQL.Credentials[0].Format: formatParams},
	}
	// An application with localized names stores an i18n reference as its name, which a wallet cannot resolve.
	if cfg.ClientName != "" && !i18nRefPattern.MatchString(cfg.ClientName) {
		metadata["client_name"] = cfg.ClientName
	}
	// Application logos may also be relative paths or Console-only schemes such as emoji, which a
	// wallet cannot load.
	if logo, err := url.Parse(cfg.LogoURI); err == nil && logo.Scheme == "https" {
		metadata["logo_uri"] = cfg.LogoURI
	}
	if responseMode != providers.ResponseModeDirectPostJWT {
		return metadata, nil
	}

	jwk, err := ecdsaPublicKeyToEncJWK(params.EphemeralKey)
	if err != nil {
		return nil, err
	}
	encValues := cfg.ResponseEncValues
	if len(encValues) == 0 {
		encValues = []string{DefaultResponseEncValue}
	}
	metadata["jwks"] = map[string]interface{}{"keys": []interface{}{jwk}}
	metadata["encrypted_response_enc_values_supported"] = encValues
	return metadata, nil
}

// ecdsaPublicKeyToEncJWK encodes an EC public key as an encryption-use JWK whose kid is
// its RFC 7638 thumbprint.
func ecdsaPublicKeyToEncJWK(pub *ecdsa.PublicKey) (map[string]interface{}, error) {
	raw, err := pub.Bytes()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPolicy, err)
	}

	var crv string
	var coordLen int
	switch len(raw) {
	case 65:
		crv, coordLen = "P-256", 32
	case 97:
		crv, coordLen = "P-384", 48
	case 133:
		crv, coordLen = "P-521", 66
	default:
		return nil, fmt.Errorf("%w: unsupported EC public key length %d", ErrPolicy, len(raw))
	}

	jwk := map[string]interface{}{
		"kty": "EC",
		"crv": crv,
		"x":   base64.RawURLEncoding.EncodeToString(raw[1 : 1+coordLen]),
		"y":   base64.RawURLEncoding.EncodeToString(raw[1+coordLen:]),
		"use": "enc",
		"alg": "ECDH-ES",
	}
	kid, err := jws.ComputeJKT(jwk)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPolicy, err)
	}
	jwk["kid"] = kid
	return jwk, nil
}

// signRequestObject signs the request object claims into a compact JWS using the crypto provider.
func (s *openid4vpService) signRequestObject(ctx context.Context, claims map[string]interface{}) (string, error) {
	// No kid header: for the x509_san_dns client scheme the wallet authenticates
	// the request via the x5c certificate. A stray kid (a JWK thumbprint) alongside
	// x5c trips strict wallets that try to resolve it first, so it is omitted.
	header := map[string]interface{}{
		"alg": s.signingAlg,
		"typ": requestObjectType,
		"x5c": s.x5c,
	}

	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request object header: %w", err)
	}
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("failed to marshal request object claims: %w", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)
	derSig, err := s.cryptoProvider.Sign(ctx, s.signingKeyRef, s.signingAlg, []byte(signingInput))
	if err != nil {
		return "", fmt.Errorf("failed to sign request object: %w", err)
	}
	jwsSig := ecdsaDERToJWS(derSig, s.signingAlg)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(jwsSig), nil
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
	rBytes := sig.R.Bytes()
	sBytes := sig.S.Bytes()
	copy(raw[coordLen-len(rBytes):coordLen], rBytes)
	copy(raw[2*coordLen-len(sBytes):], sBytes)
	return raw
}

// parseAuthorizationResponse parses the decrypted OpenID4VP response body.
func parseAuthorizationResponse(body []byte) (*authorizationResponse, error) {
	var raw struct {
		State   string          `json:"state"`
		VPToken json.RawMessage `json:"vp_token"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidResponse, err)
	}
	if len(raw.VPToken) == 0 {
		return nil, fmt.Errorf("%w: missing vp_token", ErrInvalidResponse)
	}

	// vp_token is a DCQL object mapping each credential query id to its presentation(s).
	var byID map[string]json.RawMessage
	if err := json.Unmarshal(raw.VPToken, &byID); err != nil {
		return nil, fmt.Errorf("%w: vp_token must be a DCQL object keyed by credential id: %w", ErrInvalidResponse, err)
	}
	presentations := make(map[string][]json.RawMessage, len(byID))
	for id, val := range byID {
		list, err := decodePresentationValue(val)
		if err != nil {
			return nil, fmt.Errorf("%w: credential %q: %w", ErrInvalidResponse, id, err)
		}
		presentations[id] = list
	}
	return &authorizationResponse{State: raw.State, Presentations: presentations}, nil
}

// decodePresentationValue parses the vp_token value of one credential query and always returns a list of
// presentations, each a JSON string or object depending on the credential format. OpenID4VP 1.0 requires a
// non-empty array; a bare string, as sent by wallets built on earlier drafts, is returned as a list of one.
// The presentations are left undecoded for the format verifier.
// Ref - https://openid.net/specs/openid-4-verifiable-presentations-1_0.html#name-response-parameters
func decodePresentationValue(raw json.RawMessage) ([]json.RawMessage, error) {
	if raw[0] == '"' {
		return []json.RawMessage{raw}, nil
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		return nil, errors.New("presentations must be a string or a non-empty array of strings or objects")
	}
	for _, presentation := range list {
		if presentation[0] != '"' && presentation[0] != '{' {
			return nil, errors.New("each presentation must be a string or an object")
		}
	}
	return list, nil
}

// presentationFor returns the single wallet-supplied presentation for credentialID.
func (r *authorizationResponse) presentationFor(credentialID string) (json.RawMessage, error) {
	list, ok := r.Presentations[credentialID]
	if !ok || len(list) == 0 {
		return nil, fmt.Errorf("%w: no presentation for credential %q", ErrInvalidResponse, credentialID)
	}
	// The credential query never sets multiple, so exactly one presentation is allowed (OpenID4VP 1.0 §8.1).
	if len(list) > 1 {
		return nil, fmt.Errorf("%w: %d presentations for credential %q, expected one",
			ErrInvalidResponse, len(list), credentialID)
	}
	return list[0], nil
}

// verifyPresentation verifies one wallet presentation with the format verifier and applies the claim policy.
// The holder key binding must carry nonce and be addressed to audience, the verifier's client_id. The
// verifier client configuration's trust settings override the engine defaults in cfg. The verified
// claims are keyed by dotted path, without the credential metadata claims, and renamed by the claim
// mappings. Identifying the holder is left to the authn provider.
func verifyPresentation(
	ctx context.Context, vcVerifier providers.VCVerifierProvider, presentation json.RawMessage,
	nonce, audience string,
	credentialQuery providers.DCQLCredentialQuery,
	cfg engineconfig.OpenID4VPConfig,
	clientConfig *providers.VCVerifierClientConfig,
) (*VerifiedPresentation, error) {
	enforceTrustedIssuer := cfg.EnforceTrustedIssuer
	if clientConfig.EnforceTrustedIssuer != nil {
		enforceTrustedIssuer = *clientConfig.EnforceTrustedIssuer
	}
	enforceKeyBinding := cfg.EnforceKeyBindingEnabled()
	if clientConfig.EnforceKeyBinding != nil {
		enforceKeyBinding = *clientConfig.EnforceKeyBinding
	}
	cred, err := vcVerifier.Verify(ctx, presentation, providers.VCVerifierParams{
		SubjectClaim:         clientConfig.SubjectClaim,
		Nonce:                nonce,
		Audience:             audience,
		EnforceTrustedIssuer: enforceTrustedIssuer,
		TrustedAuthorities:   clientConfig.TrustedAuthorities,
		EnforceKeyBinding:    enforceKeyBinding,
		CredentialQuery:      credentialQuery,
	})
	if err != nil {
		return nil, err
	}
	subject, err := verifySubject(cred)
	if err != nil {
		return nil, err
	}
	if err := verifyClaims(cred.Claims, credentialQuery, clientConfig.ClaimsOptional); err != nil {
		return nil, err
	}

	return &VerifiedPresentation{
		Subject:              subject,
		Format:               cred.Format,
		Type:                 cred.Type,
		Claims:               mapClaims(flattenClaims(cred.Claims), clientConfig.ClaimMappings),
		KeyBindingThumbprint: cred.KeyBindingThumbprint,
	}, nil
}

// verifySubject returns the holder identifier of cred.
// Verified credential without it is rejected.
// defaults to key binding thumbprint URN if empty subject found
func verifySubject(cred providers.VerifiedCredential) (string, error) {
	if cred.Subject != "" {
		return cred.Subject, nil
	}
	if cred.KeyBindingThumbprint != "" {
		return keyThumbprintURNPrefix + cred.KeyBindingThumbprint, nil
	}
	return "", fmt.Errorf("%w: credential has no sub claim and no key binding thumbprint",
		verifier.ErrInvalidCredential)
}

// flattenClaims returns the claims keyed by dotted path, without the credential metadata claims.
func flattenClaims(claims map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(claims))
	for k, v := range claims {
		if !slices.Contains(metadataClaims, k) {
			flattenInto(out, k, v)
		}
	}
	return out
}

// flattenInto adds value to out under key, descending into nested objects with dotted keys.
func flattenInto(out map[string]interface{}, key string, value interface{}) {
	nested, ok := value.(map[string]interface{})
	if !ok {
		out[key] = value
		return
	}
	for k, v := range nested {
		flattenInto(out, key+"."+k, v)
	}
}

// mapClaims renames the claims keyed by a path in mappings to the mapped name. Unmapped claims keep
// their path, unless a mapped claim takes that name.
func mapClaims(claims map[string]interface{}, mappings map[string]string) map[string]interface{} {
	if len(mappings) == 0 {
		return claims
	}
	out := make(map[string]interface{}, len(claims))
	for path, value := range claims {
		if name := mappings[path]; name == "" {
			out[path] = value
		}
	}
	for path, value := range claims {
		if name := mappings[path]; name != "" {
			out[name] = value
		}
	}
	return out
}

// verifyClaims checks the verified claims against the DCQL credential query. A disclosed claim
// must match the query's allowed values. When claimsOptional is set no claim is required. Otherwise,
// without claim_sets every requested claim is mandatory; with claim_sets the disclosed claims must
// satisfy at least one set.
func verifyClaims(
	claims map[string]interface{}, credentialQuery providers.DCQLCredentialQuery, claimsOptional bool,
) error {
	present := make(map[string]bool, len(credentialQuery.Claims))
	for _, claim := range credentialQuery.Claims {
		value, ok := lookupClaim(claims, claim.Path)
		if !ok {
			continue
		}
		if len(claim.Values) > 0 && !valueAllowed(value, claim.Values) {
			return fmt.Errorf("%w: %s", ErrClaimValueNotAllowed, claimPathString(claim.Path))
		}
		present[claim.ID] = true
	}

	if claimsOptional {
		return nil
	}
	if len(credentialQuery.ClaimSets) == 0 {
		for _, claim := range credentialQuery.Claims {
			if _, ok := lookupClaim(claims, claim.Path); !ok {
				return fmt.Errorf("%w: %s", ErrMissingMandatoryClaim, claimPathString(claim.Path))
			}
		}
		return nil
	}

	for _, set := range credentialQuery.ClaimSets {
		if !slices.ContainsFunc(set, func(id string) bool { return !present[id] }) {
			return nil
		}
	}
	return fmt.Errorf("%w: no claim set satisfied for credential %q", ErrMissingMandatoryClaim, credentialQuery.ID)
}

// valueAllowed reports whether value matches one of the allowed DCQL values.
func valueAllowed(value interface{}, allowed []interface{}) bool {
	return slices.ContainsFunc(allowed, func(a interface{}) bool { return fmt.Sprint(a) == fmt.Sprint(value) })
}

// lookupClaim resolves a DCQL claim path against the nested claims. String segments select object
// members and integer segments select array elements.
func lookupClaim(claims map[string]interface{}, path []interface{}) (interface{}, bool) {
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
			idx, ok := pathIndex(s)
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

// pathIndex converts a DCQL array index segment to an int. A query decoded from JSON carries its
// indices as float64 or json.Number, so whole-number values of those types are accepted too.
func pathIndex(seg interface{}) (int, bool) {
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

// claimPathString renders a DCQL claim path in dotted form for error messages.
func claimPathString(path []interface{}) string {
	parts := make([]string, 0, len(path))
	for _, seg := range path {
		parts = append(parts, fmt.Sprint(seg))
	}
	return strings.Join(parts, ".")
}

// ExchangeResponseCode exchanges the single-use response_code from the wallet redirect. When binding
// matches the secret given to the browser that started the request, the user returned on the same
// device and the request completes. Otherwise a user code is issued, to be shown on the wallet device
// and entered in the browser that started the request.
func (s *openid4vpService) ExchangeResponseCode(
	ctx context.Context, state, responseCode, binding string,
) (*ResponseCodeExchange, *tidcommon.ServiceError) {
	rs, err := s.load(ctx, state)
	if err != nil {
		return nil, toServiceError(err)
	}
	if rs.Status != StatusVerified || time.Now().After(rs.ResponseCodeExpiresAt) ||
		!secretMatches(rs.ResponseCodeHash, responseCode) {
		return nil, &ErrorInvalidResponseCode
	}

	rs.ResponseCodeHash = ""
	rs.ResponseCodeExpiresAt = time.Time{}
	exchange := &ResponseCodeExchange{}
	if secretMatches(rs.BindingHash, binding) {
		rs.Status = StatusCompleted
		exchange.Completed = true
	} else {
		userCode, err := generateUserCode()
		if err != nil {
			s.logger.Error(ctx, "Failed to generate OpenID4VP user code",
				log.String("state", state), log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		// The user code cannot outlive the request it confirms.
		expiresAt := time.Now().Add(time.Duration(s.cfg.UserCodeTTLSeconds) * time.Second)
		if rs.ExpiresAt.Before(expiresAt) {
			expiresAt = rs.ExpiresAt
		}
		rs.Status = StatusUserCodeIssued
		rs.UserCodeHash = hashSecret(userCode)
		rs.UserCodeExpiresAt = expiresAt
		rs.UserCodeAttempts = 0
		exchange.UserCode = userCode
		exchange.ExpiresIn = ttlUntil(expiresAt)
	}

	// The swap consumes the response_code: a concurrent exchange read the same revision and loses.
	swapped, err := s.store.CompareAndSwapRequestState(ctx, rs)
	if err != nil {
		s.logger.Error(ctx, "Failed to persist OpenID4VP response code exchange",
			log.String("state", state), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if !swapped {
		return nil, &ErrorInvalidResponseCode
	}
	return exchange, nil
}
