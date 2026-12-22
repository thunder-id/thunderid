// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package jwt provides functionality for generating and managing JWT tokens.
package jwt

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	joseconfig "github.com/thunder-id/thunderid/internal/system/jose/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// JWTServiceInterface defines the interface for JWT operations.
type JWTServiceInterface interface {
	GenerateJWT(ctx context.Context, sub, iss string, validityPeriod int64,
		claims map[string]interface{}, typ, alg string) (string, int64, *tidcommon.ServiceError)
	// GenerateJWTAt generates a JWT as GenerateJWT does, issued at iat rather than now.
	GenerateJWTAt(ctx context.Context, sub, iss string, iat time.Time, validityPeriod int64,
		claims map[string]interface{}, typ, alg string) (string, int64, *tidcommon.ServiceError)
	GenerateSecurityEventToken(ctx context.Context, claims map[string]interface{}) (string, *tidcommon.ServiceError)
	VerifyJWT(ctx context.Context, jwtToken string, expectedAud, expectedIss string) *tidcommon.ServiceError
	VerifyJWTWithPublicKey(ctx context.Context, jwtToken string, keyRef providers.KeyRef, expectedAud,
		expectedIss string) *tidcommon.ServiceError
	// VerifyJWTWithJWKS verifies a JWT against the JWKS at jwksURL, which an administrator configures,
	// such as an identity provider's JWKS endpoint. The JWKS is fetched through the outbound guard.
	VerifyJWTWithJWKS(ctx context.Context,
		jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError
	// VerifyJWTWithClientJWKS verifies a JWT against the JWKS at jwksURL, a client's JWKS URI, which
	// can come from dynamic client registration or a client ID metadata document. The JWKS is fetched
	// through a client that always refuses private addresses.
	VerifyJWTWithClientJWKS(ctx context.Context,
		jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError
	// VerifyJWTWithTrustedJWKS verifies a JWT against the JWKS at jwksURL, which the deployment
	// configuration sets, such as the trusted issuer's. The JWKS is fetched without the outbound guard,
	// since such an issuer commonly sits on an internal address.
	VerifyJWTWithTrustedJWKS(ctx context.Context,
		jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError
	VerifyJWTSignature(ctx context.Context, jwtToken string) *tidcommon.ServiceError
	VerifyJWTSignatureWithPublicKey(ctx context.Context, jwtToken string,
		keyRef providers.KeyRef) *tidcommon.ServiceError
	// VerifyJWTSignatureWithJWKS verifies a JWT's signature against the JWKS at jwksURL, which an
	// administrator or a client configures. The JWKS is fetched through the outbound guard.
	VerifyJWTSignatureWithJWKS(ctx context.Context, jwtToken string, jwksURL string) *tidcommon.ServiceError
}

// jwksCacheKey identifies a cached JWKS by the client that fetched it as well as its URL, so a JWKS
// one client fetched is never served to a call that must use another client.
type jwksCacheKey struct {
	client httpservice.HTTPClientInterface
	url    string
}

// jwksCacheEntry holds a cached JWKS response with its expiry time.
type jwksCacheEntry struct {
	keys      []map[string]interface{}
	expiresAt time.Time
}

// jwtService implements the JWTServiceInterface for generating and managing JWT tokens.
type jwtService struct {
	cryptoProvider providers.RuntimeCryptoProvider
	cfg            joseconfig.Config
	keyRef         providers.KeyRef
	jwsAlg         string
	kid            string
	logger         *log.Logger
	jwksCache      sync.Map
	// httpClient fetches a JWKS an administrator configures, through the outbound guard.
	httpClient httpservice.HTTPClientInterface
	// clientHTTPClient fetches a client's JWKS, always refusing private addresses.
	clientHTTPClient httpservice.HTTPClientInterface
	// trustedHTTPClient fetches a JWKS the deployment configuration sets, without the guard.
	trustedHTTPClient httpservice.HTTPClientInterface
}

// newJWTService creates a new JWT service instance.
func newJWTService(
	httpClient, clientHTTPClient, trustedHTTPClient httpservice.HTTPClientInterface,
	cryptoProvider providers.RuntimeCryptoProvider, cfg joseconfig.Config,
) (JWTServiceInterface, error) {
	preferredKid := cfg.PreferredKeyID
	keyRef := providers.KeyRef{KeyID: preferredKid}
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService"))

	keys, err := cryptoProvider.GetPublicKeys(context.Background(), providers.PublicKeyFilter{KeyID: preferredKid})
	if err != nil {
		return nil, errors.New("failed to retrieve public key for the key id: " + preferredKid)
	}
	if len(keys) == 0 {
		return nil, errors.New("no public key found for the key id: " + preferredKid)
	}
	key := keys[0]

	if !slices.Contains(cryptoProvider.GetSupportedSigningAlgorithms(), key.Algorithm) {
		return nil, errors.New("unsupported algorithm for key id: " + preferredKid)
	}

	return &jwtService{
		cryptoProvider:    cryptoProvider,
		cfg:               cfg,
		keyRef:            keyRef,
		jwsAlg:            key.Algorithm,
		kid:               key.Thumbprint,
		logger:            logger,
		httpClient:        httpClient,
		clientHTTPClient:  clientHTTPClient,
		trustedHTTPClient: trustedHTTPClient,
	}, nil
}

// GenerateJWT generates a JWT signed with the server's private key, issued now. See GenerateJWTAt.
func (js *jwtService) GenerateJWT(
	ctx context.Context, sub, iss string, validityPeriod int64, claims map[string]interface{}, typ, alg string,
) (string, int64, *tidcommon.ServiceError) {
	return js.GenerateJWTAt(ctx, sub, iss, time.Now(), validityPeriod, claims, typ, alg)
}

// GenerateJWTAt generates a JWT signed with the server's private key, issued at iat.
// The typ parameter sets the JWT header "typ" field. If empty, defaults to "JWT".
// The alg parameter selects the signing algorithm (e.g. "RS256"). When empty, the server's
// preferred key and its algorithm are used. When set, the configured key matching that
// algorithm signs the token and its thumbprint is used as the "kid". When no configured key
// supports the algorithm, ErrorUnsupportedJWSAlgorithm is returned.
// claims["aud"] must be set by the caller as either a string or []string; omitting it
// or providing another type is a programmer error and returns InternalServerError.
func (js *jwtService) GenerateJWTAt(ctx context.Context, sub, iss string, iat time.Time, validityPeriod int64,
	claims map[string]interface{}, typ, alg string) (string, int64, *tidcommon.ServiceError) {
	tokenIssuer := iss
	if tokenIssuer == "" {
		tokenIssuer = js.cfg.Issuer
	}

	// Calculate the expiration time based on the validity period.
	if validityPeriod == 0 {
		validityPeriod = js.cfg.ValidityPeriod
	}
	expirationTime := iat.Add(time.Duration(validityPeriod) * time.Second).Unix()

	defaultClaims := map[string]interface{}{
		"iss": tokenIssuer,
		"exp": expirationTime,
		"iat": iat.Unix(),
		"nbf": iat.Unix(),
	}
	if sub != "" {
		defaultClaims["sub"] = sub
	}
	if typ == "" {
		typ = TokenTypeJWT
	}

	token, svcErr := js.sign(ctx, claims, defaultClaims, typ, alg)
	if svcErr != nil {
		return "", 0, svcErr
	}
	return token, iat.Unix(), nil
}

// GenerateSecurityEventToken signs a Security Event Token (RFC 8417) carrying the given claims, which must
// include "aud" and "events". It sets "iss", "iat" and "jti", and no "exp" or "nbf": a SET states that an event
// happened, so it does not expire (RFC 8417 section 2.2 does not recommend "exp").
func (js *jwtService) GenerateSecurityEventToken(ctx context.Context, claims map[string]interface{}) (
	string, *tidcommon.ServiceError) {
	defaultClaims := map[string]interface{}{
		"iss": js.cfg.Issuer,
		"iat": time.Now().Unix(),
	}
	return js.sign(ctx, claims, defaultClaims, tokenTypeSecurityEvent, "")
}

// sign signs the claims, with the default claims and a new "jti" set over them, as a JWS of the given type with
// the key for alg, or the server's preferred key when alg is empty.
func (js *jwtService) sign(ctx context.Context, claims, defaultClaims map[string]interface{}, typ, alg string) (
	string, *tidcommon.ServiceError) {
	if js.cryptoProvider == nil {
		js.logger.Error(ctx, "Crypto provider not initialized for JWT generation")
		return "", &tidcommon.InternalServerError
	}

	signKeyRef, signAlg, signKid, svcErr := js.resolveSigningKey(ctx, alg)
	if svcErr != nil {
		return "", svcErr
	}

	// Validate that claims["aud"] is present and of an accepted type.
	audValue, hasAud := claims["aud"]
	if !hasAud {
		js.logger.Error(ctx, "Cannot sign a JWT without aud in its claims")
		return "", &tidcommon.InternalServerError
	}
	switch audValue.(type) {
	case string, []string:
		// valid
	default:
		js.logger.Error(ctx, "Cannot sign a JWT whose aud claim is not a string or a list of strings")
		return "", &tidcommon.InternalServerError
	}

	// Create the JWT header.
	header := map[string]string{
		"alg": signAlg,
		"typ": typ,
		"kid": signKid,
	}

	headerJSON, err := json.Marshal(header)
	if err != nil {
		js.logger.Error(ctx, "Failed to marshal JWT header: "+err.Error())
		return "", &tidcommon.InternalServerError
	}

	jti, err := utils.GenerateUUIDv7()
	if err != nil {
		js.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
		return "", &tidcommon.InternalServerError
	}
	defaultClaims["jti"] = jti

	payload := make(map[string]interface{}, len(claims)+len(defaultClaims))
	maps.Copy(payload, claims)

	for key, value := range defaultClaims {
		if _, exists := payload[key]; exists {
			js.logger.Warn(ctx, "A claim the signer sets was passed in the custom claims; the signer's value is kept",
				log.String("claim", key))
		}
		payload[key] = value
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		js.logger.Error(ctx, "Failed to marshal JWT payload: "+err.Error())
		return "", &tidcommon.InternalServerError
	}

	// Encode the header and payload in base64 URL format.
	headerBase64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadBase64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	// Create the signing input and sign it with the crypto provider.
	signingInput := headerBase64 + "." + payloadBase64
	signature, err := js.cryptoProvider.Sign(ctx, signKeyRef, signAlg, []byte(signingInput))
	if err != nil {
		js.logger.Error(ctx, "Failed to sign JWT: "+err.Error())
		return "", &tidcommon.InternalServerError
	}

	// Encode the signature in base64 URL format.
	signatureBase64 := base64.RawURLEncoding.EncodeToString(signature)

	return signingInput + "." + signatureBase64, nil
}

// resolveSigningKey returns the key reference, JWS algorithm and "kid" to sign with. An empty
// alg selects the server's preferred key. Otherwise the configured key whose algorithm matches
// alg is used, so the "kid" always identifies the key that produced the signature.
func (js *jwtService) resolveSigningKey(ctx context.Context, alg string) (
	providers.KeyRef, string, string, *tidcommon.ServiceError,
) {
	if alg == "" || alg == js.jwsAlg {
		return js.keyRef, js.jwsAlg, js.kid, nil
	}

	keys, err := js.cryptoProvider.GetPublicKeys(ctx, providers.PublicKeyFilter{Algorithm: alg})
	if err != nil {
		js.logger.Error(ctx, "Failed to retrieve public keys for JWT signing",
			log.String("alg", alg), log.Error(err))
		return providers.KeyRef{}, "", "", &tidcommon.InternalServerError
	}
	if len(keys) == 0 {
		return providers.KeyRef{}, "", "", &ErrorUnsupportedJWSAlgorithm
	}

	key := keys[0]
	return providers.KeyRef{KeyID: key.KeyID}, key.Algorithm, key.Thumbprint, nil
}

// VerifyJWT verifies the JWT token using the server's public key.
func (js *jwtService) VerifyJWT(
	ctx context.Context, jwtToken string, expectedAud, expectedIss string,
) *tidcommon.ServiceError {
	if js.cryptoProvider == nil {
		js.logger.Error(ctx, "Crypto provider not initialized for JWT verification")
		return &tidcommon.InternalServerError
	}

	// First verify signature using the configured server key and algorithm
	if err := js.VerifyJWTSignature(ctx, jwtToken); err != nil {
		return &ErrorInvalidTokenSignature
	}

	// Then verify claims
	return js.verifyJWTClaims(ctx, jwtToken, expectedAud, expectedIss)
}

// VerifyJWTWithPublicKey verifies the JWT token using the provided public key.
func (js *jwtService) VerifyJWTWithPublicKey(ctx context.Context, jwtToken string, keyRef providers.KeyRef,
	expectedAud, expectedIss string) *tidcommon.ServiceError {
	parts := strings.Split(jwtToken, ".")
	if len(parts) != 3 {
		return &ErrorInvalidJWTFormat
	}

	if err := js.VerifyJWTSignatureWithPublicKey(ctx, jwtToken, keyRef); err != nil {
		return err
	}

	return js.verifyJWTClaims(ctx, jwtToken, expectedAud, expectedIss)
}

// VerifyJWTWithJWKS verifies the JWT token using a JWK Set (JWKS) endpoint an administrator
// configures.
func (js *jwtService) VerifyJWTWithJWKS(ctx context.Context,
	jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError {
	return js.verifyJWTWithJWKS(ctx, js.httpClient, jwtToken, jwksURL, expectedAud, expectedIss)
}

// VerifyJWTWithClientJWKS verifies the JWT token using a client's JWK Set (JWKS) URI.
func (js *jwtService) VerifyJWTWithClientJWKS(ctx context.Context,
	jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError {
	return js.verifyJWTWithJWKS(ctx, js.clientHTTPClient, jwtToken, jwksURL, expectedAud, expectedIss)
}

// VerifyJWTWithTrustedJWKS verifies the JWT token using a JWK Set (JWKS) endpoint the deployment
// configuration sets.
func (js *jwtService) VerifyJWTWithTrustedJWKS(ctx context.Context,
	jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError {
	return js.verifyJWTWithJWKS(ctx, js.trustedHTTPClient, jwtToken, jwksURL, expectedAud, expectedIss)
}

// verifyJWTWithJWKS verifies the JWT token using a JWK Set (JWKS) endpoint fetched with httpClient.
func (js *jwtService) verifyJWTWithJWKS(ctx context.Context, httpClient httpservice.HTTPClientInterface,
	jwtToken, jwksURL, expectedAud, expectedIss string) *tidcommon.ServiceError {
	parts := strings.Split(jwtToken, ".")
	if len(parts) != 3 {
		return &ErrorInvalidJWTFormat
	}

	if err := js.verifyJWTSignatureWithJWKS(ctx, httpClient, jwtToken, jwksURL); err != nil {
		return &ErrorInvalidTokenSignature
	}

	return js.verifyJWTClaims(ctx, jwtToken, expectedAud, expectedIss)
}

// VerifyJWTSignature verifies the signature of a JWT token using the server's public key.
func (js *jwtService) VerifyJWTSignature(ctx context.Context, jwtToken string) *tidcommon.ServiceError {
	if js.cryptoProvider == nil {
		js.logger.Error(ctx, "Crypto provider not initialized for JWT verification")
		return &tidcommon.InternalServerError
	}
	parts := strings.Split(jwtToken, ".")
	if len(parts) != 3 {
		return &ErrorInvalidJWTFormat
	}

	// Decode the signature
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return &ErrorInvalidTokenSignature
	}

	// Create the signing input
	signingInput := parts[0] + "." + parts[1]

	// Determine kid and algorithm from JWT header
	header, err := DecodeJWTHeader(jwtToken)
	if err != nil {
		return &ErrorDecodingJWTHeader
	}
	kid, _ := header["kid"].(string)
	algStr, _ := header["alg"].(string)

	// Verify the signature through the provider (resolves kid to key and validates alg internally).
	if err = js.cryptoProvider.Verify(ctx, providers.KeyRef{KeyID: kid}, algStr,
		[]byte(signingInput), signature); err != nil {
		if errors.Is(err, providers.ErrKeyNotFound) {
			return &ErrorNoMatchingJWKFound
		}
		if errors.Is(err, providers.ErrUnsupportedAlgorithm) {
			return &ErrorUnsupportedJWSAlgorithm
		}
		return &ErrorInvalidTokenSignature
	}
	return nil
}

// VerifyJWTSignatureWithPublicKey verifies the signature of a JWT token using the provided public key.
func (js *jwtService) VerifyJWTSignatureWithPublicKey(ctx context.Context, jwtToken string,
	keyRef providers.KeyRef) *tidcommon.ServiceError {
	parts := strings.Split(jwtToken, ".")
	if len(parts) != 3 {
		return &ErrorInvalidJWTFormat
	}

	// Decode the signature
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return &ErrorInvalidTokenSignature
	}

	// Create the signing input
	signingInput := parts[0] + "." + parts[1]

	// Determine algorithm from JWT header
	header, err := DecodeJWTHeader(jwtToken)
	if err != nil {
		return &ErrorDecodingJWTHeader
	}
	algStr, _ := header["alg"].(string)

	// Verify the signature through the provider (uses provided public key).
	if err = js.cryptoProvider.Verify(ctx, keyRef,
		algStr, []byte(signingInput), signature); err != nil {
		if errors.Is(err, providers.ErrKeyNotFound) {
			return &ErrorNoMatchingJWKFound
		}
		if errors.Is(err, providers.ErrUnsupportedAlgorithm) {
			return &ErrorUnsupportedJWSAlgorithm
		}
		return &ErrorInvalidTokenSignature
	}

	return nil
}

// VerifyJWTSignatureWithJWKS verifies the signature of a JWT token using a JWK Set (JWKS) endpoint an
// administrator or a client configures.
func (js *jwtService) VerifyJWTSignatureWithJWKS(
	ctx context.Context, jwtToken string, jwksURL string) *tidcommon.ServiceError {
	return js.verifyJWTSignatureWithJWKS(ctx, js.httpClient, jwtToken, jwksURL)
}

// verifyJWTSignatureWithJWKS verifies the signature of a JWT token using a JWK Set (JWKS) endpoint
// fetched with httpClient.
func (js *jwtService) verifyJWTSignatureWithJWKS(ctx context.Context, httpClient httpservice.HTTPClientInterface,
	jwtToken string, jwksURL string) *tidcommon.ServiceError {
	// Get the key ID from the JWT header
	header, err := DecodeJWTHeader(jwtToken)
	if err != nil {
		return &ErrorDecodingJWTHeader
	}

	kid, ok := header["kid"].(string)
	if !ok {
		return &ErrorDecodingJWTHeader
	}

	// Get JWKS keys (from cache or fetch)
	keys, svcErr := js.getJWKSKeys(ctx, httpClient, jwksURL)
	if svcErr != nil {
		return svcErr
	}

	// Find the key with matching kid
	var jwk map[string]interface{}
	for _, key := range keys {
		if keyID, ok := key["kid"].(string); ok && keyID == kid {
			jwk = key
			break
		}
	}
	if jwk == nil {
		return &ErrorNoMatchingJWKFound
	}

	// Verify JWT signature
	if err := js.VerifyJWTSignatureWithPublicKey(ctx, jwtToken, providers.KeyRef{PublicKeyJWK: jwk}); err != nil {
		return err
	}

	return nil
}

// getJWKSKeys returns JWKS keys for the given URL, fetched with httpClient, using a TTL-based cache
// keyed by both.
func (js *jwtService) getJWKSKeys(ctx context.Context, httpClient httpservice.HTTPClientInterface,
	jwksURL string) ([]map[string]interface{}, *tidcommon.ServiceError) {
	cacheKey := jwksCacheKey{client: httpClient, url: jwksURL}
	if cached, ok := js.jwksCache.Load(cacheKey); ok {
		entry := cached.(*jwksCacheEntry)
		if time.Now().Before(entry.expiresAt) {
			return entry.keys, nil
		}
	}

	resp, err := httpClient.Get(jwksURL)
	if err != nil {
		js.logger.Debug(ctx, "Failed to fetch JWKS from URL: "+err.Error())
		return nil, &ErrorFailedToGetJWKS
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			js.logger.Error(ctx, "Failed to close response body", log.Error(closeErr))
		}
	}()

	if resp.StatusCode != http.StatusOK {
		js.logger.Debug(ctx, "Failed to fetch JWKS, HTTP status: "+resp.Status)
		return nil, &ErrorFailedToGetJWKS
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		js.logger.Debug(ctx, "Failed to read JWKS response body: "+err.Error())
		return nil, &ErrorFailedToParseJWKS
	}

	var jwks struct {
		Keys []map[string]interface{} `json:"keys"`
	}
	if err := json.Unmarshal(body, &jwks); err != nil {
		js.logger.Debug(ctx, "Failed to parse JWKS JSON: "+err.Error())
		return nil, &ErrorFailedToParseJWKS
	}

	js.jwksCache.Store(cacheKey, &jwksCacheEntry{
		keys:      jwks.Keys,
		expiresAt: time.Now().Add(js.cfg.JWKSCacheTTL),
	})

	return jwks.Keys, nil
}

// verifyJWTClaims verifies the standard claims of a JWT token.
func (js *jwtService) verifyJWTClaims(
	ctx context.Context, jwtToken string, expectedAud, expectedIss string) *tidcommon.ServiceError {
	// Decode the JWT payload
	payload, err := DecodeJWTPayload(jwtToken)
	if err != nil {
		js.logger.Debug(ctx, "Failed to decode JWT payload: "+err.Error())
		return &ErrorDecodingJWTPayload
	}

	// Validate standard claims (exp, nbf, aud, iss), with the configured leeway for clock skew
	if err := ValidateTimeClaims(payload, time.Now(), time.Duration(js.cfg.Leeway)*time.Second); err != nil {
		js.logger.Debug(ctx, "JWT time claim validation failed", log.Error(err))
		if errors.Is(err, errClaimExpired) {
			return &ErrorTokenExpired
		}
		return &ErrorInvalidJWTFormat
	}

	if expectedAud != "" {
		switch aud := payload["aud"].(type) {
		case string:
			if aud != expectedAud {
				js.logger.Debug(ctx, "Invalid audience: expected "+expectedAud+", got "+aud)
				return &ErrorInvalidJWTFormat
			}
		case []interface{}:
			found := false
			for _, v := range aud {
				if s, ok := v.(string); ok && s == expectedAud {
					found = true
					break
				}
			}
			if !found {
				js.logger.Debug(ctx, "Invalid audience: expected "+expectedAud+" not found in aud array")
				return &ErrorInvalidJWTFormat
			}
		default:
			js.logger.Debug(ctx, "Missing or invalid 'aud' claim")
			return &ErrorInvalidJWTFormat
		}
	}

	if expectedIss != "" {
		if iss, ok := payload["iss"].(string); ok {
			if iss != expectedIss {
				js.logger.Debug(ctx, "Invalid issuer: expected "+expectedIss+", got "+iss)
				return &ErrorInvalidJWTFormat
			}
		} else {
			js.logger.Debug(ctx, "Missing 'iss' claim or it is not a string")
			return &ErrorInvalidJWTFormat
		}
	}

	return nil
}
