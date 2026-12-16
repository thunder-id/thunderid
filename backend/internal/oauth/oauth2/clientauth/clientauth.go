// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package clientauth provides shared client authentication logic for OAuth2 endpoints.
package clientauth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/cert"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/jti"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/utils"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// jtiNamespace identifies private_key_jwt client assertions in the shared JTI replay store.
const jtiNamespace = "client_assertion"

// authenticate authenticates the OAuth2 client from the request.
// It extracts credentials, validates them, and returns OAuthClientInfo on success. A held client is
// refused as an unregistered one is, and only once its credentials verify, so a caller without them
// cannot learn of the hold.
// The issuer is the audience value accepted when validating client assertion JWTs.
// Returns an authError on failure.
func authenticate(
	ctx context.Context,
	r *http.Request,
	actorProvider providers.ActorProvider,
	authnProvider providers.AuthnProviderManager,
	governance providers.IdentityGovernanceProvider,
	jwtService jwt.JWTServiceInterface,
	jtiStore jti.JTIStoreInterface,
	issuer string,
	assertionCfg engineconfig.ClientAssertionConfig,
	jwtLeeway int64,
) (*OAuthClientInfo, *authError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ClientAuthMiddleware"))

	// Extract all possible auth fields
	hasAuthHeader := r.Header.Get(serverconst.AuthorizationHeaderName) != ""
	clientIDFromBody := r.FormValue(constants.RequestParamClientID)
	clientSecretFromBody := r.FormValue(constants.RequestParamClientSecret)
	clientAssertionType := r.FormValue(constants.RequestParamClientAssertionType)
	clientAssertion := r.FormValue(constants.RequestParamClientAssertion)
	clientAttestation := r.Header.Get(attestation.HeaderClientAttestation)
	clientAttestationPoP := r.Header.Get(attestation.HeaderClientAttestationPoP)

	detectedMethod, authErr := detectAuthMethod(hasAuthHeader, clientIDFromBody, clientSecretFromBody,
		clientAssertionType, clientAssertion, clientAttestation, clientAttestationPoP)
	if authErr != nil {
		return nil, authErr
	}

	// Now process based on detected method
	var clientID string
	var clientSecret string

	switch detectedMethod {
	case providers.TokenEndpointAuthMethodClientSecretBasic:
		var err *authError
		clientID, clientSecret, err = extractBasicAuthCredentials(r)
		if err != nil {
			return nil, err
		}

	case providers.TokenEndpointAuthMethodClientSecretPost:
		if clientIDFromBody == "" {
			return nil, errMissingClientID
		}
		clientID = clientIDFromBody
		clientSecret = clientSecretFromBody

	case providers.TokenEndpointAuthMethodPrivateKeyJWT:
		if clientAssertionType != constants.SupportedClientAssertionType {
			logger.Debug(ctx, "Invalid client assertion: unsupported client assertion type")
			return nil, errInvalidClientAssertion
		}
		extracted, err := extractClientIDFromAssertion(ctx, clientAssertion)
		if err != nil {
			return nil, err
		}
		clientID = extracted

	case providers.TokenEndpointAuthMethodAttestJWTClientAuth:
		// The attestation names the client; a request may also name it with client_id.
		subject, err := attestation.SubjectOf(clientAttestation)
		if err != nil {
			logger.Debug(ctx, "Invalid client attestation: "+err.Error())
			return nil, errInvalidClientAttestation
		}
		clientID = subject

	case providers.TokenEndpointAuthMethodNone:
		clientID = clientIDFromBody

	default:
		return nil, errMissingClientID
	}

	if clientIDFromBody != "" && clientID != clientIDFromBody {
		return nil, errClientIDMismatch
	}

	oauthApp, svcErr := actorProvider.GetOAuthClientByClientID(ctx, clientID)
	if svcErr != nil {
		logger.Error(ctx, "Failed to retrieve OAuth client",
			log.String("error", svcErr.Error.DefaultValue), log.MaskedString("clientID", clientID))
		return nil, errInvalidClientCredentials
	}
	if oauthApp == nil {
		return nil, errInvalidClientCredentials
	}

	// A public client gains nothing from an attestation, so one a wallet sends anyway is ignored rather than
	// refused: wallets attach it to every token request, whatever their registration.
	if detectedMethod == providers.TokenEndpointAuthMethodAttestJWTClientAuth &&
		oauthApp.TokenEndpointAuthMethod == providers.TokenEndpointAuthMethodNone {
		detectedMethod = providers.TokenEndpointAuthMethodNone
	}

	if oauthApp.TokenEndpointAuthMethod != detectedMethod {
		// No credentials presented for a client that requires authentication.
		if detectedMethod == providers.TokenEndpointAuthMethodNone {
			return nil, errClientAuthRequired
		}
		return nil, errUnauthorizedAuthMethod
	}

	// Validate credentials based on method
	switch detectedMethod {
	// TODO: Move this to authnProvider.Authenticate
	case providers.TokenEndpointAuthMethodPrivateKeyJWT:
		if err := validateClientAssertion(ctx, oauthApp, jwtService, jtiStore, issuer, clientID,
			clientAssertion, assertionCfg, jwtLeeway); err != nil {
			logger.Debug(ctx, "Invalid client assertion: "+err.Error())
			return nil, errInvalidClientAssertion
		}
	case providers.TokenEndpointAuthMethodAttestJWTClientAuth:
		if err := validateClientAttestation(ctx, oauthApp, jtiStore, issuer, clientID,
			clientAttestation, clientAttestationPoP, assertionCfg, jwtLeeway); err != nil {
			logger.Debug(ctx, "Invalid client attestation: "+err.Error())
			return nil, errInvalidClientAttestation
		}
	case providers.TokenEndpointAuthMethodClientSecretBasic,
		providers.TokenEndpointAuthMethodClientSecretPost:
		_, _, authnErr := authnProvider.AuthenticateUser(ctx,
			map[string]interface{}{"clientId": clientID},
			map[string]interface{}{authnprovidercm.CredentialTypeClientSecret: clientSecret},
			nil, nil, providers.AuthUser{})
		if authnErr != nil {
			logger.Debug(ctx, "Client secret authentication failed",
				log.MaskedString("clientID", clientID))
			return nil, errInvalidClientCredentials
		}
	}

	held, svcErr := oauth2utils.IsClientHeld(ctx, governance, oauthApp)
	if svcErr != nil {
		logger.Error(ctx, "Failed to read the client's access state", log.MaskedString("clientID", clientID))
		return nil, errInvalidClientCredentials
	}
	if held {
		logger.Debug(ctx, "Refused a held client", log.MaskedString("clientID", clientID))
		return nil, errInvalidClientCredentials
	}

	return &OAuthClientInfo{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		OAuthApp:     oauthApp,
	}, nil
}

// detectAuthMethod returns the one client authentication method a request uses, refusing a request that
// uses several. A request naming only its client_id is a public client.
func detectAuthMethod(
	hasAuthHeader bool,
	clientIDFromBody, clientSecretFromBody, clientAssertionType, clientAssertion,
	clientAttestation, clientAttestationPoP string,
) (providers.TokenEndpointAuthMethod, *authError) {
	var detectedMethod providers.TokenEndpointAuthMethod

	// Method 1: Basic Auth (header)
	if hasAuthHeader {
		detectedMethod = providers.TokenEndpointAuthMethodClientSecretBasic
	}

	// Method 2: Client credentials in body
	if clientSecretFromBody != "" {
		if detectedMethod != "" {
			return "", errMultipleAuthMethods
		}
		detectedMethod = providers.TokenEndpointAuthMethodClientSecretPost
	}

	// Method 3: Client assertion (private_key_jwt)
	if clientAssertionType != "" || clientAssertion != "" {
		if detectedMethod != "" {
			return "", errMultipleAuthMethods
		}
		detectedMethod = providers.TokenEndpointAuthMethodPrivateKeyJWT
	}

	// Method 4: Client attestation (attest_jwt_client_auth), carried in headers
	if clientAttestation != "" || clientAttestationPoP != "" {
		if detectedMethod != "" {
			return "", errMultipleAuthMethods
		}
		detectedMethod = providers.TokenEndpointAuthMethodAttestJWTClientAuth
	}

	// If no auth method but client_id exists -> public client
	if detectedMethod == "" && clientIDFromBody != "" {
		detectedMethod = providers.TokenEndpointAuthMethodNone
	}

	return detectedMethod, nil
}

// extractBasicAuthCredentials extracts the basic authentication credentials from the request header.
func extractBasicAuthCredentials(r *http.Request) (string, string, *authError) {
	authHeader := r.Header.Get(serverconst.AuthorizationHeaderName)
	if !utils.HasPrefixFold(authHeader, serverconst.AuthSchemeBasic) {
		return "", "", errInvalidAuthorizationHeader
	}

	encodedCredentials := utils.TrimPrefixFold(authHeader, serverconst.AuthSchemeBasic)
	decodedCredentials, err := base64.StdEncoding.DecodeString(encodedCredentials)
	if err != nil {
		return "", "", errInvalidAuthorizationHeader
	}

	credentials := strings.SplitN(string(decodedCredentials), ":", 2)
	if len(credentials) != 2 {
		return "", "", errInvalidAuthorizationHeader
	}
	if credentials[0] == "" {
		return "", "", errMissingClientID
	}
	if credentials[1] == "" {
		return "", "", errInvalidAuthorizationHeader
	}

	// URL-decode client credentials.
	clientID, idErr := url.QueryUnescape(credentials[0])
	if idErr != nil {
		return "", "", errInvalidAuthorizationHeader
	}
	clientSecret, secretErr := url.QueryUnescape(credentials[1])
	if secretErr != nil {
		return "", "", errInvalidAuthorizationHeader
	}

	return clientID, clientSecret, nil
}

// extractClientIDFromAssertion extracts the client_id from the JWT assertion's 'sub' claim.
// This parses the JWT WITHOUT signature verification to extract the subject.
func extractClientIDFromAssertion(ctx context.Context, assertion string) (string, *authError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ClientAuthMiddleware"))

	payload, err := jwt.DecodeJWTPayload(assertion)
	if err != nil {
		logger.Debug(ctx, "Invalid client assertion: failed to decode jwt")
		return "", errInvalidClientAssertion
	}

	subject, ok := payload["sub"].(string)

	if !ok || subject == "" {
		logger.Debug(ctx, "Invalid client assertion: missing 'sub' claim or 'sub' claim is not a string")
		return "", errInvalidClientAssertion
	}

	return subject, nil
}

// validateClientAssertion validates the provided client assertion JWT.
func validateClientAssertion(ctx context.Context,
	oauthApp *providers.OAuthClient,
	jwtService jwt.JWTServiceInterface,
	jtiStore jti.JTIStoreInterface,
	issuer string,
	clientID, clientAssertion string,
	assertionCfg engineconfig.ClientAssertionConfig,
	jwtLeeway int64) error {
	if oauthApp.Certificate == nil {
		return fmt.Errorf("no certificate configured for client assertion validation")
	}

	// The 'aud' claim must be the authorization server's issuer identifier as a single string.
	payload, err := jwt.DecodeJWTPayload(clientAssertion)
	if err != nil {
		return fmt.Errorf("failed to decode client assertion payload: %w", err)
	}
	aud, ok := payload[constants.ClaimAud].(string)
	if !ok {
		return fmt.Errorf("client assertion 'aud' claim must be a single string")
	}
	if aud != issuer {
		return fmt.Errorf("client assertion 'aud' claim %q does not match the issuer", aud)
	}

	now := time.Now()
	if assertionCfg.IsConfigured() {
		if err := validateAssertionTimestamps(payload, assertionCfg, now, jwtLeeway); err != nil {
			return err
		}
	}

	if err := verifyAssertionSignature(ctx, oauthApp, jwtService, issuer, clientID, clientAssertion); err != nil {
		return err
	}

	// Replay protection: record the assertion's jti so it cannot be reused within its validity window.
	return recordAssertionJTI(ctx, jtiStore, payload, jwtLeeway)
}

// validateAssertionTimestamps checks the 'iat' and 'exp' claims against the configured policy.
// When 'iat' is present it must not be too far in the future (bounded by jwtLeeway) or too old.
// 'exp' must not exceed MaxLifetime beyond 'iat'; when 'iat' is absent, now is used instead.
func validateAssertionTimestamps(
	payload map[string]any, cfg engineconfig.ClientAssertionConfig, now time.Time, jwtLeeway int64,
) error {
	base := now

	iatRaw, hasIat := payload[constants.ClaimIat]
	if hasIat {
		iat, isNumber := iatRaw.(float64)
		if !isNumber {
			return fmt.Errorf("client assertion 'iat' claim is not a number")
		}
		iatTime := time.Unix(int64(iat), 0)
		if iatTime.After(now.Add(time.Duration(jwtLeeway) * time.Second)) {
			return fmt.Errorf("client assertion 'iat' claim is too far in the future")
		}
		if iatTime.Before(now.Add(-time.Duration(cfg.MaxIatAge) * time.Second)) {
			return fmt.Errorf("client assertion 'iat' claim is unreasonably far in the past")
		}
		base = iatTime
	}

	exp, ok := payload[constants.ClaimExp].(float64)
	if !ok {
		return fmt.Errorf("client assertion missing 'exp' claim or 'exp' is not a number")
	}
	if time.Unix(int64(exp), 0).After(base.Add(time.Duration(cfg.MaxLifetime) * time.Second)) {
		return fmt.Errorf("client assertion lifetime exceeds the maximum allowed duration")
	}

	return nil
}

// verifyAssertionSignature verifies the client assertion's signature against the client's configured
// certificate, resolving the verification key from either a JWKS URI or an inline JWKS.
func verifyAssertionSignature(ctx context.Context,
	oauthApp *providers.OAuthClient,
	jwtService jwt.JWTServiceInterface,
	issuer, clientID, clientAssertion string) error {
	if oauthApp.Certificate.Type == cert.CertificateTypeJWKSURI {
		if err := jwtService.VerifyJWTWithClientJWKS(ctx, clientAssertion, oauthApp.Certificate.Value, issuer,
			clientID); err != nil {
			return fmt.Errorf("client assertion verification with JWKS URI failed: %v", err.Error)
		}
		return nil
	}

	var jwks struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal([]byte(oauthApp.Certificate.Value), &jwks); err != nil {
		return fmt.Errorf("invalid JWKS certificate format: %w", err)
	}

	var kid string
	if header, err := jwt.DecodeJWTHeader(clientAssertion); err != nil {
		return fmt.Errorf("failed to decode header: %w", err)
	} else if k, ok := header["kid"].(string); !ok || k == "" {
		return fmt.Errorf("JWT header missing 'kid' claim or 'kid' is not a string")
	} else {
		kid = k
	}

	var jwk map[string]any
	for _, key := range jwks.Keys {
		if keyID, ok := key["kid"].(string); ok && keyID == kid {
			jwk = key
			break
		}
	}
	if jwk == nil {
		return fmt.Errorf("no matching key found in JWKS for kid: %v", kid)
	}

	if err := jwtService.VerifyJWTWithPublicKey(ctx, clientAssertion, providers.KeyRef{PublicKeyJWK: jwk},
		issuer, clientID); err != nil {
		return fmt.Errorf("client assertion verification failed: %v", err.Error)
	}

	return nil
}

// recordAssertionJTI enforces one-time use of a verified client assertion by recording its jti in
// the shared replay store.
func recordAssertionJTI(ctx context.Context, jtiStore jti.JTIStoreInterface,
	payload map[string]interface{}, jwtLeeway int64) error {
	jtiValue, ok := payload[constants.ClaimJTI].(string)
	if !ok || jtiValue == "" {
		return fmt.Errorf("client assertion missing 'jti' claim or 'jti' is not a string")
	}
	exp, ok := payload[constants.ClaimExp].(float64)
	if !ok {
		return fmt.Errorf("client assertion missing 'exp' claim or 'exp' is not a number")
	}

	expiry := time.Unix(int64(exp)+jwtLeeway, 0)
	inserted, err := jtiStore.RecordJTI(ctx, jtiNamespace, jtiValue, expiry)
	if err != nil {
		return fmt.Errorf("failed to record client assertion jti: %w", err)
	}
	if !inserted {
		return fmt.Errorf("client assertion replay detected")
	}

	return nil
}
