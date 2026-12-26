// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package security

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// claimJTI is the JWT ID claim (RFC 7519 §4.1.7); its value is recorded as the token's revocation
// identifier for the enforcement step.
const claimJTI = "jti"

// claimTokenFamilyID is the token family id claim (tfid); its value lets the enforcement step reject a
// token whose whole authorization grant has been revoked. It is defined here (not imported from the
// OAuth package) to keep the security layer decoupled from OAuth internals.
const claimTokenFamilyID = "tfid"

// The remaining claims consulted during authentication. Like the two above, they are declared here
// rather than imported from the OAuth package so the security layer stays decoupled from it.
const (
	// claimIssuer is the issuer claim (RFC 7519 §4.1.1), used to tell a self-issued token from a
	// federated one before any of its subject values are trusted for revocation.
	claimIssuer = "iss"

	// claimIssuedAt is the issued-at claim (RFC 7519 §4.1.6); it establishes when the token was minted
	// so boundary revocations can decide whether it predates the revoked action.
	claimIssuedAt = "iat"

	// claimExpiry is the expiration time claim (RFC 7519 §4.1.4).
	claimExpiry = "exp"

	// claimAccessTokenSubject carries the end user behind a token minted for a delegated call. When
	// present it, not sub, is the subject the deny list is evaluated against.
	claimAccessTokenSubject = "access_token_sub"

	// claimActor carries the acting client in a delegated token (RFC 8693 §4.1).
	claimActor = "act"

	// claimClientID names the OAuth client an access token was issued to.
	claimClientID = "client_id"

	// claimAuthTime is when the token's subject authenticated (RFC 9068).
	claimAuthTime = "auth_time"

	// claimSourceIDP names the external identity provider whose subject a self-issued access token was
	// issued for. Its sub is that provider's identifier, not an account of this deployment. It mirrors
	// the OAuth package's ClaimIDP.
	claimSourceIDP = "idp"

	// claimGrantType is the grant type an access token was issued for.
	claimGrantType = "grant_type"
)

// jwtAuthenticator handles authentication and authorization using JWT Bearer tokens.
type jwtAuthenticator struct {
	jwtService jwt.JWTServiceInterface
	// expectedAud is from server.security.rest.audience; empty leaves the audience unchecked.
	expectedAud string
}

// newJWTAuthenticator creates a new JWT authenticator requiring expectedAud, if non-empty.
func newJWTAuthenticator(jwtService jwt.JWTServiceInterface, expectedAud string) *jwtAuthenticator {
	return &jwtAuthenticator{
		jwtService:  jwtService,
		expectedAud: expectedAud,
	}
}

// CanHandle checks if the request contains a Bearer token in the Authorization header.
// RFC 7235 §2.1: The authentication scheme token is case-insensitive.
func (h *jwtAuthenticator) CanHandle(r *http.Request) bool {
	authHeader := r.Header.Get(constants.AuthorizationHeaderName)
	return utils.HasPrefixFold(authHeader, constants.AuthSchemeBearer)
}

// Authenticate validates the JWT token and builds a SecurityContext.
func (h *jwtAuthenticator) Authenticate(r *http.Request) (*SecurityContext, error) {
	// Step 1: Extract Bearer token
	authHeader := r.Header.Get(constants.AuthorizationHeaderName)
	token, err := extractToken(authHeader)
	if err != nil {
		return nil, err
	}

	// Unconfigured, a token valid for one REST endpoint is valid for all of them: REST is gated by
	// scope, not audience. A trusted-issuer token is checked against that issuer's configured audience.
	return h.authenticateToken(r.Context(), token, audiences{selfIssued: h.expectedAud})
}

// audiences are the audiences a token must carry, by who issued it.
type audiences struct {
	// selfIssued, if non-empty, is required as the audience of a self-issued token (RFC 8707 resource
	// indicator); empty skips that check, same as VerifyJWT itself treats it.
	selfIssued string
	// trustedIssuer, if non-empty, is required as the audience of a trusted-issuer token in place of the
	// issuer's configured audience, for a resource of its own such as the MCP server.
	trustedIssuer string
}

// authenticateToken verifies token against aud and builds the resulting SecurityContext. authenticateToken
// performs no revocation check on its own — the REST gate applies that separately in
// securityService.Process; BearerAuthenticator.Authenticate applies it here for other callers that
// need identical behavior in one call.
func (h *jwtAuthenticator) authenticateToken(ctx context.Context, token string,
	aud audiences) (*SecurityContext, error) {
	if token == "" {
		return nil, errInvalidToken
	}

	// Step 2: Verify the JWT, routing on its issuer. Tokens this server issued
	// are verified with its own signing key; Additionally when a trusted issuer is
	// configured, tokens from that issuer are verified against its JWKS.
	selfIssued, err := h.verifyToken(ctx, token, aud)
	if err != nil {
		return nil, err
	}

	// Step 3: Decode JWT payload to extract attributes
	attributes, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return nil, errInvalidToken
	}

	// A self-issued token expires at its exp. The issuer and the validator share one clock, so no
	// clock-skew leeway applies.
	if exp, ok := attributes[claimExpiry].(float64); selfIssued && ok && time.Now().Unix() >= int64(exp) {
		return nil, errInvalidToken
	}

	// A self-issued token for an external identity provider's subject names no account of this
	// deployment, so it does not authenticate here. A configured trusted issuer is how a federated
	// identity calls these APIs.
	if _, external := attributes[claimSourceIDP]; selfIssued && external {
		return nil, errInvalidToken
	}

	// The access token of a pre-authorized code obtains the credentials of its offer and nothing else. Its
	// subject did not sign in, an issuer backend named them, so it does not authenticate here, whichever issuer
	// it comes from. The credential endpoint validates the token itself.
	if grantType, _ := attributes[claimGrantType].(string); grantType ==
		string(providers.GrantTypePreAuthorizedCode) {
		return nil, errInvalidToken
	}

	// Step 4: Extract subject information and build SecurityContext
	subject := ""
	if sub, ok := attributes["sub"].(string); ok && sub != "" {
		subject = sub
	}

	ouID := extractAttribute(attributes, "ouId")

	// Step 5: Extract scopes from JWT claims
	scopes := extractScopes(attributes)

	// Create immutable SecurityContext. The jti claim is recorded as the revocation identifier for
	// the enforcement step; it may be empty.
	securityCtx := newSecurityContext(subject, ouID, token, scopes, attributes)
	securityCtx.revocationID = extractAttribute(attributes, claimJTI)
	securityCtx.tokenFamilyID = extractAttribute(attributes, claimTokenFamilyID)
	securityCtx.selfIssued = selfIssued
	// Subject-dimension revocation is only meaningful for subjects this deployment issued, so a
	// federated token contributes no revocation subject and is enforced on jti and tfid alone.
	if issuer, _ := attributes[claimIssuer].(string); issuer == config.GetServerRuntime().Config.JWT.Issuer {
		securityCtx.revocationSubject = subject
		accessTokenSubject, _ := attributes[claimAccessTokenSubject].(string)
		if accessTokenSubject != "" {
			securityCtx.revocationSubject = accessTokenSubject
		}
		// The app.key dimension is revoked by the OAuth client the token was issued to. Access tokens
		// carry it in client_id; refresh tokens carry no client_id and hold the owning client in sub,
		// which is only safe to read when access_token_sub marks the token as a refresh token.
		if clientID, _ := attributes[claimClientID].(string); clientID != "" {
			securityCtx.revocationAppKey = clientID
		} else if accessTokenSubject != "" {
			securityCtx.revocationAppKey = subject
		}
		audiences, err := revocation.TokenAudiences(attributes, scopes)
		if err != nil {
			return nil, errInvalidToken
		}
		securityCtx.revocationAudiences = audiences
		securityCtx.revocationOUID = revocation.TokenOUID(attributes)
		if issuedAt, ok := attributes[claimIssuedAt].(float64); ok {
			securityCtx.establishedAt = time.Unix(int64(issuedAt), 0).UTC()
		}
	}
	return securityCtx, nil
}

// AuthenticateBearerToken verifies a bearer token, routing on issuer as the REST gate's JWT
// authenticator does (self-issued, or a configured trusted issuer verified via JWKS), and returns the
// resulting SecurityContext. expectedAud, if non-empty, is the resource the token must have been
// issued for (RFC 8707 resource indicator), whichever issuer issued it: a resource with its own
// identifier, such as the MCP server, accepts only tokens issued for it. Pass "" to leave a self-issued
// token's audience unchecked and check a trusted-issuer token against that issuer's configured audience;
// this matches the REST gate only while server.security.rest.audience is unset, since the gate checks a
// self-issued token against that audience once it is set. It performs no revocation check; use
// BearerAuthenticator.Authenticate for verification and revocation in one call.
func AuthenticateBearerToken(
	ctx context.Context, jwtService jwt.JWTServiceInterface, token, expectedAud string,
) (*SecurityContext, error) {
	return (&jwtAuthenticator{jwtService: jwtService}).authenticateToken(ctx, token,
		audiences{selfIssued: expectedAud, trustedIssuer: expectedAud})
}

// verifyToken verifies the bearer token by routing on its iss claim against
// an explicit allowlist of accepted issuers. Tokens from the configured
// trusted issuer (when set) are verified against its JWKS. Tokens whose iss
// matches this server's own JWT issuer must be access tokens, and are verified
// with the local signing key and against aud.selfIssued if it is non-empty. A
// trusted-issuer token is checked against aud.trustedIssuer when it is non-empty,
// and the issuer's configured audience otherwise. Any other iss is rejected. There is
// no cross-issuer fallback. It reports whether the local signing key verified the token.
func (h *jwtAuthenticator) verifyToken(ctx context.Context, token string, aud audiences) (bool, error) {
	trustedIssuer := config.GetServerRuntime().Config.Server.SecurityConfig.TrustedIssuer
	iss := extractIssuer(token)
	switch {
	case trustedIssuer.IsConfigured() && iss == trustedIssuer.Issuer:
		if !h.verifyFederatedToken(ctx, token, aud.trustedIssuer) {
			return false, errInvalidToken
		}
		return false, nil
	case iss == config.GetServerRuntime().Config.JWT.Issuer:
		if err := requireAccessTokenType(token); err != nil {
			return false, err
		}
		if err := h.jwtService.VerifyJWT(ctx, token, aud.selfIssued, ""); err != nil {
			return false, errInvalidToken
		}
		return true, nil
	default:
		return false, errInvalidToken
	}
}

// verifyFederatedToken checks if the token is from a trusted external issuer and verifies it via JWKS.
// Per RFC 9068 §2.2 and RFC 8707, this validates:
//   - iss: matches the configured trusted issuer
//   - aud: matches audience when it is non-empty, the resource the token is presented to, and the
//     issuer's configured audience, this server's own identifier, otherwise
//   - signature: verified via the auth server's JWKS endpoint
//   - required_claims: each configured claim must match the expected value
func (h *jwtAuthenticator) verifyFederatedToken(ctx context.Context, token, audience string) (verified bool) {
	trustedIssuer := config.GetServerRuntime().Config.Server.SecurityConfig.TrustedIssuer
	if !trustedIssuer.IsConfigured() {
		return false
	}

	attributes, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return false
	}

	iss, ok := attributes["iss"].(string)
	if !ok || iss != trustedIssuer.Issuer {
		return false
	}

	if audience == "" {
		audience = trustedIssuer.Audience
	}
	// VerifyJWTWithTrustedJWKS validates signature, aud (resource server identity), iss, and time
	// claims. The trusted issuer is deployment configuration, so its JWKS is fetched without the
	// outbound guard.
	if svcErr := h.jwtService.VerifyJWTWithTrustedJWKS(ctx,
		token, trustedIssuer.JWKSURL, audience, trustedIssuer.Issuer,
	); svcErr != nil {
		return false
	}

	// Validate required claims — each configured claim must be present with the expected value.
	for _, rc := range trustedIssuer.RequiredClaims {
		val, ok := attributes[rc.Claim].(string)
		if !ok || val != rc.Value {
			return false
		}
	}

	return true
}

// requireAccessTokenType enforces the RFC 9068 typ header on a self-issued token, so that only an
// access token authenticates. Every other JWT this server mints — the flow's auth assertion, ID
// tokens, magic link, OTP, consent and flow tokens — carries the same issuer and signing key and
// would otherwise be indistinguishable from one here. RFC 9068 §4 requires both the compact and the
// media-type spelling to be accepted, compared case-insensitively.
func requireAccessTokenType(token string) error {
	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return errInvalidToken
	}
	if typ, _ := header["typ"].(string); !jwt.IsAccessTokenType(typ) {
		return errInvalidToken
	}
	return nil
}

// extractToken extracts the Bearer token from the Authorization header.
func extractToken(authHeader string) (string, error) {
	if !utils.HasPrefixFold(authHeader, constants.AuthSchemeBearer) {
		return "", errMissingAuthHeader
	}
	token := strings.TrimSpace(utils.TrimPrefixFold(authHeader, constants.AuthSchemeBearer))
	return token, nil
}

// extractIssuer returns the iss claim of the token, or an empty string if the
// token payload cannot be decoded or carries no string iss claim.
func extractIssuer(token string) string {
	attributes, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return ""
	}
	iss, _ := attributes["iss"].(string)
	return iss
}

// extractScopes extracts permissions from JWT claims.
// Permissions can be in "scope" (string with space-separated values) or in the "scopes" (array)
// claim. The "authorized_permissions" claim of an auth assertion is deliberately not consulted: an
// assertion is not an access token and no longer authenticates here, and the claim is not one the
// access token builder owns, so a subject attribute of that name must not confer permissions.
func extractScopes(attributes map[string]interface{}) []string {
	// Try "scope" claim (OAuth2 standard - space-separated string)
	if scopeStr, ok := attributes["scope"].(string); ok && scopeStr != "" {
		return strings.Fields(scopeStr)
	}

	// Try "scopes" claim (array format)
	if scopesRaw, ok := attributes["scopes"]; ok {
		switch scopes := scopesRaw.(type) {
		case []interface{}:
			result := make([]string, 0, len(scopes))
			for _, s := range scopes {
				if str, ok := s.(string); ok {
					result = append(result, str)
				}
			}
			return result
		case []string:
			return scopes
		}
	}

	return []string{}
}

// extractAttribute extracts a string claim from JWT claims map.
func extractAttribute(attributes map[string]interface{}, key string) string {
	if value, ok := attributes[key].(string); ok {
		return value
	}
	return ""
}
