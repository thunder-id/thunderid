// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/idp"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/jti"
	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// idjagJTINamespace identifies ID-JAG assertions in the shared JTI replay store.
const idjagJTINamespace = "idjag"

// maxIDJAGJTILength is the maximum accepted length of an ID-JAG assertion's jti claim.
const maxIDJAGJTILength = 256

// TokenValidatorInterface defines the interface for validating tokens. Every method verifies the
// token and then enforces the revocation deny list as a final step, so a caller cannot obtain claims
// for a revoked token. A revoked token yields revocation.ErrTokenRevoked and an unavailable deny list
// yields revocation.ErrEnforcementUnavailable (fail-closed); callers discriminate via errors.Is.
type TokenValidatorInterface interface {
	ValidateAccessToken(ctx context.Context, token string) (*AccessTokenClaims, error)
	ValidateRefreshToken(ctx context.Context, token string) (*RefreshTokenClaims, error)
	// ValidateSubjectToken validates the credential being redeemed. An auth assertion presented here
	// is spent and cannot be redeemed again.
	ValidateSubjectToken(ctx context.Context, token string, oauthApp *providers.OAuthClient) (
		*SubjectTokenClaims, error)
	// ValidateActorToken validates the party acting on the subject's behalf. Validation matches
	// ValidateSubjectToken exactly; an auth assertion presented here is not spent, because the actor
	// slot identifies a party rather than redeeming a credential.
	ValidateActorToken(ctx context.Context, token string, oauthApp *providers.OAuthClient) (
		*SubjectTokenClaims, error)
	// ValidateIDJAGSubjectToken validates a subject token for the ID-JAG issuance leg of token
	// exchange (draft-ietf-oauth-identity-assertion-authz-grant). It performs the same validation as
	// ValidateSubjectToken and additionally requires the token to be a genuine ID token: its typ
	// header must be "JWT" (rejecting at+jwt access tokens) and it must not carry an access_token_sub
	// claim (rejecting refresh tokens). This blocks laundering a re-audienced access token or a
	// refresh token into an ID-JAG.
	ValidateIDJAGSubjectToken(ctx context.Context, token string, oauthApp *providers.OAuthClient) (
		*SubjectTokenClaims, error)
	// ValidateIDJAGAssertion validates an ID-JAG assertion presented on the jwt-bearer grant,
	// binding it to the authenticated client via its client_id claim.
	ValidateIDJAGAssertion(ctx context.Context, assertion, clientID string) (*IDJAGAssertionClaims, error)
	// ValidateDeviceSecret validates a device secret presented back to this server: its
	// signature, its sso-session+jwt type, this server as issuer and audience, and its expiry.
	ValidateDeviceSecret(ctx context.Context, token string) (*DeviceSecretClaims, error)
}

// TokenValidator implements TokenValidatorInterface.
type tokenValidator struct {
	cfg                oauthconfig.Config
	jwtService         jwt.JWTServiceInterface
	idpService         providers.IDPProvider
	enforcementService revocation.EnforcementServiceInterface
	jtiStore           jti.JTIStoreInterface
}

// NewTokenValidator creates a new TokenValidator instance.
func newTokenValidator(
	cfg oauthconfig.Config,
	jwtService jwt.JWTServiceInterface,
	idpService providers.IDPProvider,
	enforcementService revocation.EnforcementServiceInterface,
	jtiStore jti.JTIStoreInterface,
) TokenValidatorInterface {
	return &tokenValidator{
		cfg:                cfg,
		jwtService:         jwtService,
		idpService:         idpService,
		enforcementService: enforcementService,
		jtiStore:           jtiStore,
	}
}

// ValidateAccessToken validates an access token and extracts the claims.
func (tv *tokenValidator) ValidateAccessToken(ctx context.Context, token string) (*AccessTokenClaims, error) {
	// Verify signature and standard claims.
	expectedIss := tv.cfg.JWT.Issuer
	if err := tv.jwtService.VerifyJWT(ctx, token, "", expectedIss); err != nil {
		return nil, fmt.Errorf("access token verification failed: %v", err.Error)
	}

	// Validate the typ header.
	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode access token header: %w", err)
	}

	typ, _ := header["typ"].(string)
	if typ != jwt.TokenTypeAccessToken {
		return nil, fmt.Errorf(
			"invalid token type: expected %q, got %q", jwt.TokenTypeAccessToken, typ)
	}

	// Decode payload claims.
	claims, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode access token payload: %w", err)
	}

	if isPastSelfIssuedExp(claims) {
		return nil, ErrTokenExpired
	}

	// Extract and validate claims.
	sub, subErr := extractStringClaim(claims, "sub")
	if subErr != nil {
		return nil, fmt.Errorf("missing required 'sub' claim in access token")
	}
	iss, issErr := extractStringClaim(claims, "iss")
	if issErr != nil {
		return nil, fmt.Errorf("missing required 'iss' claim in access token")
	}
	auds, audErr := extractAudiences(claims)
	if audErr != nil {
		return nil, fmt.Errorf("missing required 'aud' claim in access token")
	}
	clientID, cidErr := extractStringClaim(claims, "client_id")
	if cidErr != nil {
		return nil, fmt.Errorf("missing required 'client_id' claim in access token")
	}

	grantType, _ := extractStringClaim(claims, "grant_type")
	scopes := extractScopesFromClaims(claims, false)

	jti, _ := extractStringClaim(claims, constants.ClaimJTI)
	tokenFamilyID, _ := extractStringClaim(claims, constants.ClaimTokenFamilyID)
	if err := tv.ensureNotRevoked(ctx, claims, jti, tokenFamilyID); err != nil {
		return nil, err
	}

	return &AccessTokenClaims{
		Sub:       sub,
		Iss:       iss,
		Aud:       auds,
		GrantType: grantType,
		Scopes:    scopes,
		ClientID:  clientID,
		Claims:    claims,
	}, nil
}

// ValidateRefreshToken validates a refresh token and extracts the claims.
func (tv *tokenValidator) ValidateRefreshToken(
	ctx context.Context, token string,
) (*RefreshTokenClaims, error) {
	if err := tv.jwtService.VerifyJWT(ctx, token, "", tv.cfg.JWT.Issuer); err != nil {
		return nil, fmt.Errorf("invalid refresh token: %v", err.Error)
	}

	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode refresh token header: %w", err)
	}

	claims, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode refresh token: %w", err)
	}
	if isPastSelfIssuedExp(claims) {
		return nil, ErrTokenExpired
	}

	typ, _ := header["typ"].(string)
	clientID, err := tv.validateOAuth2RefreshClaims(typ, claims)
	if err != nil {
		return nil, err
	}

	// Extract claims
	sub, _ := extractStringClaim(claims, "access_token_sub")
	audiences := extractStringSliceClaim(claims, constants.ClaimAccessTokenAudience)
	grantType, _ := extractStringClaim(claims, "grant_type")
	iat, _ := extractInt64Claim(claims, "iat")
	exp, _ := extractInt64Claim(claims, "exp")
	scopes := extractScopesFromClaims(claims, false)
	attributeCacheID, _ := extractStringClaim(claims, "aci")
	actorSub, _ := extractStringClaim(claims, "act_sub")
	jti, _ := extractStringClaim(claims, "jti")
	tokenFamilyID, _ := extractStringClaim(claims, constants.ClaimTokenFamilyID)
	sessionID, _ := extractStringClaim(claims, constants.ClaimSessionID)
	consentID, _ := extractStringClaim(claims, constants.ClaimConsentID)
	ouID, _ := extractStringClaim(claims, constants.ClaimAccessTokenOUID)
	authTime, _ := extractInt64Claim(claims, constants.ClaimAuthTime)

	// Extract claims request if present
	var claimsRequest *oauth2model.ClaimsRequest
	if claimsJSON, ok := claims["access_token_claims_request"].(string); ok && claimsJSON != "" {
		parsed, err := utils.ParseClaimsRequest(claimsJSON)
		if err != nil {
			return nil, fmt.Errorf(
				"failed to parse claims_request from refresh token: %w", err)
		}
		claimsRequest = parsed
	}

	// Extract claims_locales if present
	claimsLocales, _ := extractStringClaim(claims, "access_token_claims_locales")

	authorizationDetails, err := refreshTokenAuthorizationDetails(token)
	if err != nil {
		return nil, err
	}

	var dpopJkt string
	if _, exists := claims["dpop_jkt"]; exists {
		s, err := extractStringClaim(claims, "dpop_jkt")
		if err != nil {
			return nil, fmt.Errorf("invalid 'dpop_jkt' claim in refresh token: %w", err)
		}
		dpopJkt = s
	}

	if err := tv.ensureNotRevoked(ctx, claims, jti, tokenFamilyID); err != nil {
		return nil, err
	}

	// Extract user type and organizational unit details if present
	return &RefreshTokenClaims{
		Sub:                  sub,
		ClientID:             clientID,
		Claims:               claims,
		Audiences:            audiences,
		GrantType:            grantType,
		Scopes:               scopes,
		AttributeCacheID:     attributeCacheID,
		Iat:                  iat,
		ClaimsRequest:        claimsRequest,
		ClaimsLocales:        claimsLocales,
		DPoPJkt:              dpopJkt,
		ActorSub:             actorSub,
		JTI:                  jti,
		Exp:                  exp,
		TokenFamilyID:        tokenFamilyID,
		SessionID:            sessionID,
		ConsentID:            consentID,
		AuthorizationDetails: authorizationDetails,
		OUID:                 ouID,
		AuthTime:             authTime,
	}, nil
}

// refreshTokenAuthorizationDetails rebuilds the granted authorization details from a refresh token's
// values and type versions claims.
func refreshTokenAuthorizationDetails(token string) ([]providers.AuthorizationDetail, error) {
	// Read from the claim's JSON text so numbers are kept exactly.
	valuesClaim, exists, err := jwt.DecodeJWTClaim(token, constants.ClaimRefreshAuthorizationDetails)
	var values []json.RawMessage
	if err == nil && exists {
		err = json.Unmarshal(valuesClaim, &values)
	}
	if err != nil {
		return nil, fmt.Errorf("invalid authorization details claim in refresh token: %w", err)
	}
	var versions map[string]grantedTypeVersion
	versionsClaim, exists, err := jwt.DecodeJWTClaim(token, constants.ClaimRefreshAuthorizationDetailVersions)
	if err == nil && exists {
		err = json.Unmarshal(versionsClaim, &versions)
	}
	if err != nil {
		return nil, fmt.Errorf("invalid authorization detail versions claim in refresh token: %w", err)
	}
	if len(values) == 0 {
		return nil, nil
	}
	details := make([]providers.AuthorizationDetail, 0, len(values))
	for _, value := range values {
		var typed struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(value, &typed); err != nil {
			return nil, fmt.Errorf("invalid authorization details claim in refresh token: %w", err)
		}
		version := versions[typed.Type]
		details = append(details, providers.AuthorizationDetail{
			Type: typed.Type, TypeID: version.TypeID, TypeVersion: version.Version, Value: value, Admitted: true,
		})
	}
	return details, nil
}

// ValidateSubjectToken validates the subject token of a token exchange — the credential being
// redeemed. When it is an auth assertion, redeeming it spends it: the assertion is recorded in the
// replay store and cannot be redeemed again, here or at the authorization callback.
func (tv *tokenValidator) ValidateSubjectToken(
	ctx context.Context,
	token string,
	oauthApp *providers.OAuthClient,
) (*SubjectTokenClaims, error) {
	subjectClaims, payload, err := tv.validateExchangeToken(ctx, token, oauthApp)
	if err != nil {
		return nil, err
	}

	// Redeeming an auth assertion spends it. Done after every other check, so a token rejected for
	// any other reason is not spent, and only for a self-issued assertion: an external issuer's jti
	// is not ours to track, exactly as it contributes nothing to the revocation deny list.
	if !tv.isSelfIssuer(subjectClaims.Iss) {
		return subjectClaims, nil
	}
	if tv.isAuthAssertion(payload) {
		assertionClaims, _, err := utils.DecodeFlowAssertionClaims(token)
		if err != nil {
			return nil, err
		}
		if err := tv.consumeAuthAssertion(ctx, payload); err != nil {
			return nil, err
		}
		subjectClaims.AuthTime = assertionClaims.AuthTime.Unix()
		subjectClaims.SessionID = assertionClaims.SessionID
	} else {
		// An ID token's sid names its session, whose absolute deadline caps the exchanged token.
		subjectClaims.SessionID, _ = extractStringClaim(payload, constants.ClaimSessionID)
		if authTime, err := extractInt64Claim(payload, constants.ClaimAuthTime); err == nil && authTime > 0 {
			// A token this server issued keeps its auth_time across the exchange (RFC 9068).
			subjectClaims.AuthTime = authTime
		}
	}

	return subjectClaims, nil
}

// ValidateActorToken validates the actor token of a token exchange — the party acting on the
// subject's behalf. Validation matches the subject token's, except that an auth assertion is refused:
// the actor slot identifies a party, it does not redeem a credential, and an assertion is a
// credential awaiting redemption. Refusing it outright is what keeps it from being replayable here,
// which merely leaving it unspent would not.
func (tv *tokenValidator) ValidateActorToken(
	ctx context.Context,
	token string,
	oauthApp *providers.OAuthClient,
) (*SubjectTokenClaims, error) {
	actorClaims, payload, err := tv.validateExchangeToken(ctx, token, oauthApp)
	if err != nil {
		return nil, err
	}

	if tv.isSelfIssuer(actorClaims.Iss) && tv.isAuthAssertion(payload) {
		return nil, fmt.Errorf("an auth assertion cannot be presented as an actor_token")
	}

	return actorClaims, nil
}

// validateExchangeToken performs the validation both token exchange slots share: issuer routing,
// signature, audience, time claims, revocation and claim extraction. It returns the extracted claims
// alongside the raw payload, which is what a caller needs to apply any step specific to its slot.
func (tv *tokenValidator) validateExchangeToken(
	ctx context.Context,
	token string,
	oauthApp *providers.OAuthClient,
) (*SubjectTokenClaims, map[string]interface{}, error) {
	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode token header: %w", err)
	}
	typ, _ := header["typ"].(string)

	claims, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to decode token: %w", err)
	}

	iss, err := extractStringClaim(claims, "iss")
	if err != nil {
		return nil, nil, fmt.Errorf("subject token is missing 'iss' claim: %w", err)
	}

	// Refuse a token whose type can never be exchanged, before doing any signature work.
	selfIssued := tv.isSelfIssuer(iss)
	if !isExchangeableType(typ, selfIssued) {
		return nil, nil, fmt.Errorf("a token of type %q cannot be presented as a subject_token", typ)
	}

	// Try the server's own issuer first.
	if selfIssued {
		// Refresh tokens minted before rt+jwt carry the generic type; access_token_sub identifies them.
		// TODO: Remove on the next major version, once no pre-rt+jwt refresh token can still be valid.
		if _, isLegacyRefresh := claims[constants.ClaimAccessTokenSubject]; isLegacyRefresh &&
			jwt.IsLegacyRefreshTokenType(typ) {
			return nil, nil, fmt.Errorf("a refresh token cannot be presented as a subject_token")
		}

		if err := tv.verifyTokenSignatureByIssuer(ctx, token, iss); err != nil {
			return nil, nil, fmt.Errorf("invalid subject token signature: %w", err)
		}
		if isPastSelfIssuedExp(claims) {
			return nil, nil, ErrTokenExpired
		}
		selfClaims, err := tv.extractSubjectTokenClaims(token, iss, claims, oauthApp, nil, MappedAuthorization{})
		if err != nil {
			return nil, nil, err
		}
		// An access token issued here for an external identity provider's subject names that provider in
		// idp, which the token builder owns. Other token types may carry an idp user attribute instead.
		// The claim's presence marks the subject external, as it does at the API gate, so a malformed
		// value is refused rather than read as a local subject.
		if _, external := claims[constants.ClaimIDP]; external && jwt.IsAccessTokenType(typ) {
			sourceIDP, err := extractStringClaim(claims, constants.ClaimIDP)
			if err != nil || sourceIDP == "" {
				return nil, nil, fmt.Errorf("subject token has an invalid 'idp' claim")
			}
			selfClaims.SourceIDP = sourceIDP
		}
		if jwt.IsAccessTokenType(typ) {
			if exp, err := extractInt64Claim(claims, constants.ClaimExp); err == nil {
				selfClaims.AccessTokenExpiry = time.Unix(exp, 0)
			}
		}
		selfTokenFamilyID, _ := extractStringClaim(claims, constants.ClaimTokenFamilyID)
		if err := tv.ensureNotRevoked(ctx, claims, selfClaims.JTI, selfTokenFamilyID); err != nil {
			return nil, nil, err
		}
		return selfClaims, claims, nil
	}

	// Not a server-issued token — try external IDP issuers.
	issuerInfo, resolveErr := tv.resolveExternalIssuer(ctx, iss, claims)
	if resolveErr != nil {
		return nil, nil, fmt.Errorf("%w: failed to exchange token for issuer %q: %w",
			ErrIssuerNotTrusted, iss, resolveErr)
	}

	svcErr := tv.jwtService.VerifyJWTSignatureWithJWKS(ctx, token, issuerInfo.JWKSURL)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("invalid subject token signature: %v", svcErr.Error)
	}

	auds, audErr := extractAudiences(claims)
	if audErr != nil {
		return nil, nil, fmt.Errorf("failed to extract audience from external token: %w", audErr)
	}
	if err := tv.validateExternalTokenAudience(auds, issuerInfo); err != nil {
		return nil, nil, err
	}

	authorization, err := tv.resolveMappedAuthorization(ctx, &issuerInfo.IDPDTO, claims)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to resolve authorization mapping for issuer %q: %w", iss, err)
	}

	externalClaims, err := tv.extractSubjectTokenClaims(
		token, iss, claims, oauthApp, issuerInfo.AttributeMappings, authorization)
	if err != nil {
		return nil, nil, err
	}
	// An external issuer's sub is its own identifier.
	externalClaims.SourceIDP = iss
	return externalClaims, claims, nil
}

// ValidateIDJAGSubjectToken validates a subject token for the ID-JAG issuance leg of token exchange
// (draft-ietf-oauth-identity-assertion-authz-grant). Beyond the standard subject-token validation
// performed by ValidateSubjectToken (signature, revocation deny list, time claims, and claim
// extraction), it enforces that the token is a genuine ID token. The typ header must be "JWT", which
// rejects access tokens (typ "at+jwt") and blocks laundering a re-audienced token-exchange access
// token into an ID-JAG. A top-level access_token_sub claim marks a refresh token (which shares
// typ "JWT" with ID tokens) and is likewise rejected. It also requires the token's issuer to be this
// server's own configured issuer, since ID-JAGs may only be issued for self-issued subject tokens.
// The generic ValidateSubjectToken path used by RFC 8693 token exchange and actor-token validation is
// intentionally left unchanged.
func (tv *tokenValidator) ValidateIDJAGSubjectToken(
	ctx context.Context,
	token string,
	oauthApp *providers.OAuthClient,
) (*SubjectTokenClaims, error) {
	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode subject token header: %w", err)
	}
	if typ, _ := header["typ"].(string); typ != jwt.TokenTypeJWT {
		return nil, fmt.Errorf("subject_token must be an ID token, but has typ %q", typ)
	}

	claims, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode subject token payload: %w", err)
	}
	// An rt+jwt refresh token is already refused by the typ check above. This catches the ones minted
	// before rt+jwt existed, which share the generic type with ID tokens.
	// TODO: Remove on the next major version, once no pre-rt+jwt refresh token can still be valid.
	if _, isRefreshToken := claims["access_token_sub"]; isRefreshToken {
		return nil, fmt.Errorf("subject_token must be an ID token, not a refresh token")
	}

	subjectClaims, err := tv.ValidateSubjectToken(ctx, token, oauthApp)
	if err != nil {
		return nil, err
	}
	if subjectClaims.Iss != tv.cfg.JWT.Issuer {
		return nil, fmt.Errorf("subject_token must be issued by this server, got issuer %q", subjectClaims.Iss)
	}

	return subjectClaims, nil
}

// ValidateDeviceSecret validates a device secret presented back to this server.
func (tv *tokenValidator) ValidateDeviceSecret(ctx context.Context, token string) (
	*DeviceSecretClaims, error) {
	header, err := jwt.DecodeJWTHeader(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode device secret header: %w", err)
	}
	if typ, _ := header["typ"].(string); typ != jwt.TokenTypeDeviceSecret {
		return nil, fmt.Errorf("not a device secret: expected typ %q", jwt.TokenTypeDeviceSecret)
	}
	if svcErr := tv.jwtService.VerifyJWT(ctx, token, tv.cfg.JWT.Issuer, tv.cfg.JWT.Issuer); svcErr != nil {
		return nil, fmt.Errorf("invalid device secret: %s", svcErr.Error.DefaultValue)
	}
	claims, err := jwt.DecodeJWTPayload(token)
	if err != nil {
		return nil, fmt.Errorf("failed to decode device secret: %w", err)
	}
	if isPastSelfIssuedExp(claims) {
		return nil, ErrTokenExpired
	}
	subject, _ := claims[constants.ClaimSub].(string)
	if subject == "" {
		return nil, fmt.Errorf("device secret is missing its subject")
	}
	entries, _ := claims[claimSessionData].([]interface{})
	sessionData := make([]oauth2model.SessionData, 0, len(entries))
	for _, raw := range entries {
		entry, _ := raw.(map[string]interface{})
		flowIdentifier, _ := entry[claimFlowIdentifier].(string)
		sessionHandle, _ := entry[claimSessionHandle].(string)
		if flowIdentifier == "" || sessionHandle == "" {
			return nil, fmt.Errorf("device secret has a session without its flow identifier or handle")
		}
		sessionData = append(sessionData, oauth2model.SessionData{
			FlowIdentifier: flowIdentifier,
			SessionHandle:  sessionHandle,
		})
	}
	if len(sessionData) == 0 {
		return nil, fmt.Errorf("device secret carries no session")
	}
	return &DeviceSecretClaims{Subject: subject, SessionData: sessionData}, nil
}

// ValidateIDJAGAssertion validates an ID-JAG assertion presented on the jwt-bearer grant
// (draft-ietf-oauth-identity-assertion-authz-grant). It requires the oauth-id-jag+jwt typ header,
// resolves the assertion's issuer to a trusted external IdP with ID-JAG enabled, verifies the
// signature against that IdP's JWKS, validates the time claims, requires the audience to equal this
// server's issuer, and binds the assertion to the authenticated client via the client_id claim.
func (tv *tokenValidator) ValidateIDJAGAssertion(
	ctx context.Context,
	assertion string,
	clientID string,
) (*IDJAGAssertionClaims, error) {
	header, err := jwt.DecodeJWTHeader(assertion)
	if err != nil {
		return nil, fmt.Errorf("failed to decode assertion header: %w", err)
	}
	if typ, _ := header["typ"].(string); typ != jwt.TokenTypeIDJAG {
		return nil, fmt.Errorf("unsupported assertion type: expected %q", jwt.TokenTypeIDJAG)
	}

	claims, err := jwt.DecodeJWTPayload(assertion)
	if err != nil {
		return nil, fmt.Errorf("failed to decode assertion payload: %w", err)
	}

	iss, err := extractStringClaim(claims, "iss")
	if err != nil {
		return nil, fmt.Errorf("assertion is missing 'iss' claim: %w", err)
	}

	issuerInfo, resolveErr := tv.resolveIDJAGIssuer(ctx, iss)
	if resolveErr != nil {
		return nil, fmt.Errorf("%w: untrusted assertion issuer %q: %w", ErrIssuerNotTrusted, iss, resolveErr)
	}

	if svcErr := tv.jwtService.VerifyJWTSignatureWithJWKS(ctx, assertion, issuerInfo.JWKSURL); svcErr != nil {
		return nil, fmt.Errorf("invalid assertion signature: %v", svcErr.Error)
	}

	authorization, err := tv.resolveMappedAuthorization(ctx, &issuerInfo.IDPDTO, claims)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve authorization mapping for issuer %q: %w", iss, err)
	}

	if err := tv.validateTimeClaims(claims); err != nil {
		return nil, err
	}

	if _, iatErr := extractInt64Claim(claims, "iat"); iatErr != nil {
		return nil, fmt.Errorf("assertion is missing 'iat' claim: %w", iatErr)
	}
	jti, jtiErr := extractStringClaim(claims, "jti")
	if jtiErr != nil {
		return nil, fmt.Errorf("assertion is missing 'jti' claim: %w", jtiErr)
	}
	if len(jti) > maxIDJAGJTILength {
		return nil, fmt.Errorf("assertion 'jti' exceeds maximum length")
	}

	serverIssuer := tv.cfg.JWT.Issuer
	auds, audErr := extractAudiences(claims)
	if audErr != nil {
		return nil, fmt.Errorf("%w: assertion is missing 'aud' claim: %w", ErrAudienceNotAccepted, audErr)
	}
	// The draft permits aud to be a string or an array, but an array MUST contain exactly one element.
	if len(auds) != 1 {
		return nil, fmt.Errorf("%w: assertion must have exactly one audience", ErrAudienceNotAccepted)
	}
	if auds[0] != serverIssuer {
		return nil, fmt.Errorf("%w: assertion audience does not match server issuer %q",
			ErrAudienceNotAccepted, serverIssuer)
	}

	assertionClientID, err := extractStringClaim(claims, "client_id")
	if err != nil {
		return nil, fmt.Errorf("assertion is missing 'client_id' claim: %w", err)
	}
	if assertionClientID != clientID {
		return nil, fmt.Errorf("assertion 'client_id' does not match the authenticated client")
	}

	sub, err := extractStringClaim(claims, "sub")
	if err != nil {
		return nil, fmt.Errorf("assertion is missing 'sub' claim: %w", err)
	}

	exp, _ := extractInt64Claim(claims, "exp")
	expiry := time.Unix(exp+tv.cfg.JWT.Leeway, 0)
	inserted, recordErr := tv.jtiStore.RecordJTI(ctx, idjagJTINamespace, jti, expiry)
	if recordErr != nil {
		return nil, fmt.Errorf("failed to record assertion jti: %w", recordErr)
	}
	if !inserted {
		return nil, ErrAssertionReplayed
	}

	return &IDJAGAssertionClaims{
		Sub:           sub,
		Iss:           iss,
		Scopes:        extractScopesFromClaims(claims, false),
		Resources:     extractStringSliceClaim(claims, "resource"),
		JTI:           jti,
		Authorization: authorization,
	}, nil
}

// resolveIDJAGIssuer looks up a trusted ID-JAG issuer and resolves its authorization mapping (rule-based
// or direct) against the assertion's claims. A separate path from resolveExternalIssuer so token
// exchange is unaffected.
func (tv *tokenValidator) resolveIDJAGIssuer(ctx context.Context, issuer string) (*tokenExchangeIssuerInfo, error) {
	if tv.idpService == nil {
		return nil, fmt.Errorf("no external issuers configured")
	}

	idpDTOs, svcErr := tv.idpService.GetIdentityProvidersByProperty(ctx, idp.PropIssuer, issuer)
	if svcErr != nil || len(idpDTOs) == 0 {
		return nil, fmt.Errorf("no trusted issuer configured for '%s'", issuer)
	}

	idpDTO := idpDTOs[0]
	if idp.GetPropertyValue(idpDTO.Properties, idp.PropIDJagEnabled) != "true" {
		return nil, fmt.Errorf("ID-JAG not enabled for issuer '%s'", issuer)
	}

	jwksURL := idp.GetPropertyValue(idpDTO.Properties, idp.PropJwksEndpoint)
	if jwksURL == "" {
		return nil, fmt.Errorf("no JWKS endpoint configured for issuer '%s'", issuer)
	}

	return &tokenExchangeIssuerInfo{
		Issuer:  issuer,
		JWKSURL: jwksURL,
		IDPDTO:  idpDTO,
	}, nil
}

// resolveMappedAuthorization resolves both AuthorizationRuleMapping (explicit value rules) and
// AuthorizationDirectMapping (direct name-based lookup) for idpDTO against claims, unioning their
// targets. The mapping is the only authority for an external token's permission scopes.
func (tv *tokenValidator) resolveMappedAuthorization(
	ctx context.Context, idpDTO *providers.IDPDTO, claims map[string]interface{},
) (MappedAuthorization, error) {
	resolved, svcErr := idp.ResolveAuthorizationMapping(
		ctx, idpDTO, claims, tv.idpService.ResolveDirectAuthorizationTargets)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return MappedAuthorization{}, fmt.Errorf(
				"%w: %s", ErrAuthorizationMappingUnavailable, svcErr.Error.DefaultValue)
		}
		return MappedAuthorization{}, fmt.Errorf("%s", svcErr.Error.DefaultValue)
	}

	return MappedAuthorization{Targets: resolved.Targets}, nil
}

// tokenExchangeIssuerInfo holds the resolved properties needed to validate an external token.
type tokenExchangeIssuerInfo struct {
	Issuer               string
	JWKSURL              string
	TrustedTokenAudience string
	AttributeMappings    []providers.AttributeMapping
	IDPDTO               providers.IDPDTO
}

// resolveExternalIssuer looks up an external IDP whose issuer property matches the given issuer.
// The subject token claims are used to resolve the user type for attribute mapping.
func (tv *tokenValidator) resolveExternalIssuer(
	ctx context.Context,
	issuer string,
	claims map[string]interface{},
) (*tokenExchangeIssuerInfo, error) {
	if tv.idpService == nil {
		return nil, fmt.Errorf("no external issuers configured")
	}

	idpDTOs, svcErr := tv.idpService.GetIdentityProvidersByProperty(ctx, idp.PropIssuer, issuer)
	if svcErr != nil || len(idpDTOs) == 0 {
		return nil, fmt.Errorf("no external issuer configured for '%s'", issuer)
	}

	idpDTO := idpDTOs[0]
	if idp.GetPropertyValue(idpDTO.Properties, idp.PropTokenExchangeEnabled) != "true" {
		return nil, fmt.Errorf("token exchange not enabled for issuer '%s'", issuer)
	}

	jwksURL := idp.GetPropertyValue(idpDTO.Properties, idp.PropJwksEndpoint)
	if jwksURL == "" {
		return nil, fmt.Errorf("no JWKS endpoint configured for issuer '%s'", issuer)
	}

	return &tokenExchangeIssuerInfo{
		Issuer:               issuer,
		JWKSURL:              jwksURL,
		TrustedTokenAudience: idp.GetPropertyValue(idpDTO.Properties, idp.PropTrustedTokenAudience),
		AttributeMappings:    idp.GetAttributeMappings(&idpDTO, claims),
		IDPDTO:               idpDTO,
	}, nil
}

func (tv *tokenValidator) validateExternalTokenAudience(auds []string, issuerInfo *tokenExchangeIssuerInfo) error {
	serverIssuer := tv.cfg.JWT.Issuer
	if slices.Contains(auds, serverIssuer) {
		return nil
	}

	if issuerInfo.TrustedTokenAudience != "" && slices.Contains(auds, issuerInfo.TrustedTokenAudience) {
		return nil
	}

	if issuerInfo.TrustedTokenAudience != "" {
		return fmt.Errorf("%w: external token audience does not contain expected server issuer %q or configured "+
			"trusted token audience", ErrAudienceNotAccepted, serverIssuer)
	}

	return fmt.Errorf("%w: external token audience does not contain expected server issuer %q",
		ErrAudienceNotAccepted, serverIssuer)
}

// extractSubjectTokenClaims extracts and validates claims from a decoded subject token.
func (tv *tokenValidator) extractSubjectTokenClaims(
	_ string,
	iss string,
	claims map[string]interface{},
	oauthApp *providers.OAuthClient,
	attributeMappings []providers.AttributeMapping,
	authorization MappedAuthorization,
) (*SubjectTokenClaims, error) {
	sub, err := extractStringClaim(claims, "sub")
	if err != nil {
		return nil, fmt.Errorf("missing or invalid 'sub' claim: %w", err)
	}

	// Validate time-based claims
	if err := tv.validateTimeClaims(claims); err != nil {
		return nil, err
	}

	// Assertion handling is scoped to self-issued tokens, matching the isSelfIssuer guard applied at
	// both other isAuthAssertion call sites and at the revocation check below. An external issuer's
	// claim vocabulary is not ours to interpret: a trusted IdP that happens to emit "assurance" must
	// not have its token held to this server's auth assertion audience rules, which it has no reason
	// to satisfy and which it has already been checked against by validateExternalTokenAudience.
	isAuthAssertion := tv.isSelfIssuer(iss) && tv.isAuthAssertion(claims)

	// Extract and validate audience claim
	var auds []string
	if isAuthAssertion {
		// For auth assertions, audience is required, must be a single value, and must match
		// config default or requesting client's app_id. Multi-aud auth assertions are rejected
		// as a defense-in-depth measure (auth assertions are a narrow control surface).
		auds, err = extractAudiences(claims)
		if err != nil {
			return nil, fmt.Errorf("auth assertion is missing 'aud' claim: %w", err)
		}
		if len(auds) > 1 {
			return nil, fmt.Errorf("auth assertion must have a single audience")
		}

		defaultAudience := tv.cfg.JWT.Audience
		clientAppID := oauthApp.ID

		if !slices.Contains([]string{defaultAudience, clientAppID}, auds[0]) {
			return nil, fmt.Errorf("auth assertion audience mismatch")
		}
	} else {
		// Non-assertion subject tokens tolerate missing/malformed aud; downstream code treats
		// nil/empty Aud as "no declared audience". Auth assertions remain strict (above).
		auds, _ = extractAudiences(claims)
	}

	// Extract scopes
	scopes := extractScopesFromClaims(claims, isAuthAssertion)

	// Apply attribute mappings against the full claim set first so reserved claims (e.g. sub) remain
	// available as mapping sources, then drop the reserved claims that were not mapped to attributes.
	userAttributes := ExtractUserAttributes(idp.ApplyAttributeMappings(claims, attributeMappings))

	// Extract nested act claim if present
	var nestedAct map[string]interface{}
	if actClaim, ok := claims["act"].(map[string]interface{}); ok {
		nestedAct = actClaim
	}

	cnfJkt, err := dpop.ExtractCnfJkt(claims)
	if err != nil {
		return nil, err
	}

	// Only self-issued tokens participate in deny-list (revocation) enforcement; an external
	// issuer's jti and token family id have no meaning in this server's deny list.
	var jti, tokenFamilyID, attributeCacheID, consentID string
	if tv.isSelfIssuer(iss) {
		jti, _ = extractStringClaim(claims, "jti")
		tokenFamilyID, _ = extractStringClaim(claims, constants.ClaimTokenFamilyID)
		attributeCacheID, _ = extractStringClaim(claims, "aci")
		consentID, _ = extractStringClaim(claims, constants.ClaimConsentID)
	}

	return &SubjectTokenClaims{
		Sub:              sub,
		Iss:              iss,
		Aud:              auds,
		Scopes:           scopes,
		UserAttributes:   userAttributes,
		NestedAct:        nestedAct,
		CnfJkt:           cnfJkt,
		JTI:              jti,
		TokenFamilyID:    tokenFamilyID,
		ConsentID:        consentID,
		Authorization:    authorization,
		AttributeCacheID: attributeCacheID,
	}, nil
}

// verifyTokenSignatureByIssuer verifies JWT signature using issuer-specific verification method.
func (tv *tokenValidator) verifyTokenSignatureByIssuer(
	ctx context.Context,
	token string,
	issuer string,
) error {
	if !tv.isSelfIssuer(issuer) {
		return fmt.Errorf("no verification method configured for issuer: %s", issuer)
	}
	svcErr := tv.jwtService.VerifyJWTSignature(ctx, token)
	if svcErr != nil {
		return fmt.Errorf("failed to verify token signature: %v", svcErr.Error)
	}
	return nil
}

// isSelfIssuer reports whether the given issuer is the server's own configured issuer.
func (tv *tokenValidator) isSelfIssuer(issuer string) bool {
	return issuer == tv.cfg.JWT.Issuer
}

// validateTimeClaims validates time-based claims (exp, nbf).
func (tv *tokenValidator) validateTimeClaims(claims map[string]interface{}) error {
	// Get leeway from config to account for clock skew
	leeway := tv.cfg.JWT.Leeway
	now := time.Now().Unix()

	exp, err := extractInt64Claim(claims, "exp")
	if err != nil {
		return fmt.Errorf("missing or invalid 'exp' claim: %w", err)
	}
	if now >= exp+leeway {
		return ErrTokenExpired
	}

	nbf, err := extractInt64Claim(claims, "nbf")
	if err == nil {
		if now < nbf-leeway {
			return fmt.Errorf("token not yet valid")
		}
	}

	return nil
}

// validateOAuth2RefreshClaims validates OAuth2-specific refresh token claims.
// validateOAuth2RefreshClaims asserts the claim shape unique to a refresh token and returns the client
// the token was issued to.
func (tv *tokenValidator) validateOAuth2RefreshClaims(typ string, claims map[string]interface{}) (string, error) {
	// A refresh token must be typed rt+jwt, or carry the generic type it was minted with before
	// rt+jwt existed. The claim checks below settle the legacy case: only a refresh token has them.
	if !jwt.IsRefreshTokenType(typ) && !jwt.IsLegacyRefreshTokenType(typ) {
		return "", fmt.Errorf("token is not a refresh token (unexpected typ header %q)", typ)
	}

	clientID, err := extractStringClaim(claims, "sub")
	if err != nil {
		return "", fmt.Errorf("missing or invalid 'sub' claim: %w", err)
	}

	// Validate required refresh token claims
	if _, err := extractStringClaim(claims, "access_token_sub"); err != nil {
		return "", fmt.Errorf("missing or invalid 'access_token_sub' claim: %w", err)
	}

	if auds := extractStringSliceClaim(claims, constants.ClaimAccessTokenAudience); len(auds) == 0 {
		return "", fmt.Errorf("missing or invalid 'access_token_aud' claim")
	}

	if _, err := extractStringClaim(claims, "grant_type"); err != nil {
		return "", fmt.Errorf("missing or invalid 'grant_type' claim: %w", err)
	}

	return clientID, nil
}

// consumeAuthAssertion records the assertion's jti in the shared replay store, making it redeemable
// exactly once. It returns ErrAssertionReplayed when the assertion has already been redeemed — by
// this endpoint or by the authorization callback, which records under the same namespace.
//
// A store failure rejects the assertion rather than admitting it: an unavailable replay store must
// not degrade into unlimited replay.
func (tv *tokenValidator) consumeAuthAssertion(ctx context.Context, claims map[string]interface{}) error {
	assertionJTI, _ := extractStringClaim(claims, constants.ClaimJTI)
	exp, _ := extractInt64Claim(claims, constants.ClaimExp)

	return utils.ConsumeAuthAssertion(ctx, tv.jtiStore, assertionJTI, time.Unix(exp, 0), tv.cfg.JWT.Leeway)
}

// isAuthAssertion determines if a JWT token is an auth assertion.
func (tv *tokenValidator) isAuthAssertion(
	claims map[string]interface{},
) bool {
	// TODO: Revisit this once we have a proper way to determine if a token is an auth assertion.
	if _, hasAssurance := claims["assurance"]; hasAssurance {
		return true
	}

	return false
}

// ensureNotRevoked checks the token's revocation identity with the configured enforcement service.
func (tv *tokenValidator) ensureNotRevoked(ctx context.Context, claims map[string]interface{},
	jti, tokenFamilyID string) error {
	identity, err := revocationIdentity(claims, jti, tokenFamilyID)
	if err != nil {
		return err
	}
	if tv.enforcementService != nil {
		return tv.enforcementService.EnsureNotRevoked(ctx, identity)
	}
	return nil
}

// revocationIdentity extracts the trusted token attributes used by criteria enforcement.
//
// Only the dimensions a writer actually records are enforced here: the token family, the subject, the
// OAuth client the artifact was issued to, and the scopes it carries. The remaining criterion types
// the revocation service accepts have no writer yet, and adding them speculatively would widen the
// deny-list query on every token validation for rows that cannot exist. Extend this alongside the
// write path, not ahead of it, and keep it in step with the Resource Server cache so both enforcement
// points cover the same dimensions.
func revocationIdentity(claims map[string]interface{}, jti, tokenFamilyID string) (
	revocation.RevocationIdentity, error) {
	criteria := make([]revocation.Criterion, 0, 4)
	// Keep token_family first: callers and diagnostics use it as the primary grant-wide dimension.
	if tokenFamilyID != "" {
		criteria = append(criteria,
			revocation.Criterion{Type: revocation.CriterionTypeTokenFamily, Value: tokenFamilyID})
	}
	if consentID, _ := extractStringClaim(claims, constants.ClaimConsentID); consentID != "" {
		criteria = append(criteria, revocation.Criterion{Type: revocation.CriterionTypeConsent, Value: consentID})
	}
	subject, _ := extractStringClaim(claims, constants.ClaimSub)
	accessTokenSubject, _ := extractStringClaim(claims, constants.ClaimAccessTokenSubject)
	isRefreshToken := accessTokenSubject != ""
	if isRefreshToken {
		subject = accessTokenSubject
	}
	if subject != "" {
		criteria = append(criteria, revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: subject})
	}
	clientKey := revocationClientKey(claims, isRefreshToken)
	if clientKey != "" {
		criteria = append(criteria,
			revocation.Criterion{Type: revocation.CriterionTypeApplicationKey, Value: clientKey})
	}
	rawScope, _ := extractStringClaim(claims, constants.ClaimScope)
	scopes := strings.Fields(rawScope)
	audiences, err := revocation.TokenAudiences(claims, scopes)
	if err != nil {
		return revocation.RevocationIdentity{}, fmt.Errorf("invalid audience claim: %w", err)
	}
	criteria = append(criteria, revocation.ScopeCriteria(subject, audiences, scopes)...)
	criteria = append(criteria, revocation.OUCriteria(subject, clientKey, revocation.TokenOUID(claims),
		audiences, scopes)...)

	var establishedAt time.Time
	if issuedAt, ok := claims[constants.ClaimIat].(float64); ok {
		establishedAt = time.Unix(int64(issuedAt), 0).UTC()
	}
	return revocation.RevocationIdentity{JTI: jti, EstablishedAt: establishedAt, Criteria: criteria}, nil
}

// revocationClientKey returns the OAuth client the artifact was issued to, the value the app.key
// dimension is revoked by. Access tokens carry it in client_id; refresh tokens carry none and are minted
// with the client as sub, so sub is read only there, where it is not the end user.
func revocationClientKey(claims map[string]interface{}, isRefreshToken bool) string {
	if clientID, _ := extractStringClaim(claims, constants.ClaimClientID); clientID != "" {
		return clientID
	}
	if isRefreshToken {
		clientKey, _ := extractStringClaim(claims, constants.ClaimSub)
		return clientKey
	}
	return ""
}

// isExchangeableType reports whether a token with this typ header may be presented on token exchange.
func isExchangeableType(typ string, selfIssued bool) bool {
	// An ID-JAG is an authorization grant and a logout token is a notification. Neither is a subject
	// token, whatever its issuer.
	if typ == jwt.TokenTypeIDJAG || typ == jwt.TokenTypeLogout {
		return false
	}
	if selfIssued {
		return isExchangeableSelfIssuedType(typ)
	}
	// Beyond those two, another issuer's typ is not ours to interpret.
	return true
}

// isExchangeableSelfIssuedType reports whether a token this server issued may be presented on token
// exchange. It must carry the generic JWT type, which ID tokens use, or an access token type, so refresh
// tokens and any token type added later are refused.
func isExchangeableSelfIssuedType(typ string) bool {
	switch typ {
	case jwt.TokenTypeJWT, jwt.TokenTypeAccessToken, jwt.TokenTypeAccessTokenWithPrefix:
		return true
	}
	return false
}
