// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/pkce"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/resourceindicators"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// authorizationCodeGrantHandler handles the authorization code grant type.
type authorizationCodeGrantHandler struct {
	authzService       authz.AuthorizeServiceInterface
	tokenBuilder       tokenservice.TokenBuilderInterface
	attributeCache     attributecache.AttributeCacheServiceInterface
	resourceService    providers.ResourceServerProvider
	enforcementService revocation.EnforcementServiceInterface
	// ssoSession says how long a device secret stays usable: as long as an SSO session can last. It is
	// nil when the deployment has no SSO session service, and then no device secret is returned.
	ssoSession   session.Service
	authzDetails providers.AuthorizationDetailProvider
}

// newAuthorizationCodeGrantHandler creates a new instance of AuthorizationCodeGrantHandler.
func newAuthorizationCodeGrantHandler(
	authzService authz.AuthorizeServiceInterface,
	tokenBuilder tokenservice.TokenBuilderInterface,
	attributeCache attributecache.AttributeCacheServiceInterface,
	resourceService providers.ResourceServerProvider,
	enforcementService revocation.EnforcementServiceInterface,
	ssoSession session.Service,
	authzDetails providers.AuthorizationDetailProvider,
) *authorizationCodeGrantHandler {
	return &authorizationCodeGrantHandler{
		authzService:       authzService,
		tokenBuilder:       tokenBuilder,
		attributeCache:     attributeCache,
		resourceService:    resourceService,
		enforcementService: enforcementService,
		ssoSession:         ssoSession,
		authzDetails:       authzDetails,
	}
}

// resolveAuthTime returns when the subject authenticated. Codes minted before AuthTime existed as a
// field unmarshal with a zero value, so their creation time stands in: for those codes the two
// moments coincided anyway, since authorization did not consult an existing session.
func resolveAuthTime(authCode *authz.AuthorizationCode) int64 {
	if authCode.AuthTime.IsZero() {
		return authCode.TimeCreated.Unix()
	}
	return authCode.AuthTime.Unix()
}

// ValidateGrant validates the authorization code grant request.
func (h *authorizationCodeGrantHandler) ValidateGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) *model.ErrorResponse {
	if tokenRequest.GrantType == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Missing grant_type parameter",
		}
	}
	if providers.GrantType(tokenRequest.GrantType) != providers.GrantTypeAuthorizationCode {
		return &model.ErrorResponse{
			Error:            constants.ErrorUnsupportedGrantType,
			ErrorDescription: "Unsupported grant type",
		}
	}
	if tokenRequest.Code == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Authorization code is required",
		}
	}
	if tokenRequest.ClientID == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidClient,
			ErrorDescription: "client_id is required",
		}
	}

	if errResp := resourceindicators.ValidateResourceURIs(tokenRequest.Resources); errResp != nil {
		return errResp
	}

	return nil
}

// HandleGrant processes the authorization code grant request and generates a token response.
func (h *authorizationCodeGrantHandler) HandleGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) (
	*model.TokenResponseDTO, *model.ErrorResponse) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "AuthorizationCodeGrantHandler"))

	// Retrieve and validate authorization code
	authCode, errResponse := h.retrieveAndValidateAuthCode(ctx, tokenRequest, oauthApp, logger)
	if errResponse != nil {
		return nil, errResponse
	}

	if errResp := dpop.VerifyProofBinding(ctx, authCode.DPoPJkt, "authorization code"); errResp != nil {
		return nil, errResp
	}

	tokenResponse, errResp := h.issueTokens(ctx, tokenRequest, oauthApp, authCode,
		providers.GrantTypeAuthorizationCode, logger)
	if errResp != nil {
		return nil, errResp
	}
	tokenResponse.DeviceSecret = h.deviceSecret(ctx, authCode, oauthApp, logger)

	return tokenResponse, nil
}

// issueTokens issues the access token, and the ID token when openid was granted, for an authorization
// code that has been validated, as the grant type given.
func (h *authorizationCodeGrantHandler) issueTokens(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient, authCode *authz.AuthorizationCode, grantType providers.GrantType,
	logger *log.Logger) (*model.TokenResponseDTO, *model.ErrorResponse) {
	// Parse authorized scopes. offline_access is an optional OIDC permission: the authorization
	// code retains the original request scope, while ConsentID records whether the user approved it.
	// A missing consent ID therefore means an explicit denial (the flow refuses an undecided prompt).
	authorizedScopes := tokenservice.ParseScopes(authCode.Scopes)
	offlineAccessRequested := grantType == providers.GrantTypeAuthorizationCode &&
		slices.Contains(authorizedScopes, constants.ScopeOfflineAccess)
	offlineAccessDenied := offlineAccessRequested && authCode.ConsentID == ""
	if offlineAccessDenied {
		authorizedScopes = slices.DeleteFunc(authorizedScopes, func(scope string) bool {
			return scope == constants.ScopeOfflineAccess
		})
	}

	// Get user attributes from attribute cache
	attrs := make(map[string]interface{})
	if authCode.AttributeCacheID != "" {
		userAttributes, err := h.attributeCache.GetAttributeCache(ctx, authCode.AttributeCacheID)
		if err != nil {
			logger.Error(ctx,
				"Failed to get user attributes from attribute cache. "+err.ErrorDescription.DefaultValue)
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to get user attributes from attribute cache",
			}
		}
		attrs = userAttributes.Attributes
	}

	// The organization unit scoped endpoint redeems only a code issued for that unit, which the sign-in records
	// as its ouId attribute when the application asks for it.
	if accessingOUID := syscontext.GetAccessingOUID(ctx); accessingOUID != "" &&
		grantType == providers.GrantTypeAuthorizationCode {
		if ouID, _ := attrs[constants.ClaimOUID].(string); ouID != accessingOUID {
			logger.Debug(ctx, "Authorization code was not issued for the requested organization unit")
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidGrant,
				ErrorDescription: constants.OUCodeRefusal,
			}
		}
	}

	// Bind the token to a single target resource server. Prefer the token request's resource
	// (validated as a subset of the code's resources); otherwise use the resource recorded on the
	// authorization code; otherwise fall back to the configured default resource server.
	effectiveResources := tokenRequest.Resources
	if len(effectiveResources) == 0 {
		effectiveResources = authCode.Resources
	}

	// Retain OIDC scopes unchanged; downscope non-OIDC scopes to permissions defined on the target RS.
	oidcScopes, nonOidcScopes := oauth2utils.SeparateOIDCAndNonOIDCScopes(
		strings.Join(authorizedScopes, " "), oauthApp.ScopeClaims)
	targetRS, errResp := resourceindicators.ResolveAudienceBinding(
		ctx, h.resourceService, effectiveResources, nonOidcScopes, len(authCode.AuthorizationDetails) > 0)
	if errResp != nil {
		return nil, errResp
	}

	var accessTokenAudiences, permissionScopes []string
	if targetRS == nil {
		// OIDC-only (or scopeless) request with no resource: the token is not bound to a resource
		// server, so its audience is the app's configured default audiences (falling back to the
		// client_id) and it carries only the OIDC scopes.
		accessTokenAudiences = []string{oauthApp.ResolveDefaultAudience(tokenRequest.ClientID)}
	} else {
		permissionScopes, errResp = resourceindicators.DownscopeToResourceServer(
			ctx, h.resourceService, targetRS.ID, nonOidcScopes)
		if errResp != nil {
			return nil, errResp
		}
		accessTokenAudiences = []string{targetRS.Identifier}
	}

	// The code snapshots the authorization decision, so a scope revoked since it was issued is not minted.
	accessTokenScopes, errResp := excludeRevokedScopes(ctx, h.enforcementService, revocation.RevocationIdentity{
		EstablishedAt: authCode.TimeCreated,
		Criteria: []revocation.Criterion{
			{Type: revocation.CriterionTypeTokenFamily, Value: authCode.TokenFamilyID},
			{Type: revocation.CriterionTypeSubject, Value: authCode.AuthorizedUserID},
			{Type: revocation.CriterionTypeApplicationKey, Value: authCode.ClientID},
		},
	}, authCode.AuthorizedUserID, authCode.ClientID, issuedOUID(attrs), accessTokenAudiences, oidcScopes,
		permissionScopes)
	if errResp != nil {
		return nil, errResp
	}

	authorizationDetails, errResp := modifyGrantedAuthorizationDetails(ctx, h.authzDetails,
		authCode.AuthorizationDetails, tokenRequest.AuthorizationDetails)
	if errResp != nil {
		return nil, errResp
	}

	accessTokenScopes = compactPermissionScopes(accessTokenScopes, oidcScopes, targetRS)

	// A one-off detail is not carried on the refresh token.
	refreshableDetails, errResp := refreshableAuthorizationDetails(ctx, h.authzDetails,
		authCode.AuthorizationDetails)
	if errResp != nil {
		return nil, errResp
	}

	sessionID := authCode.SessionID
	tokenFamilyID := authCode.TokenFamilyID
	var sessionDeadline time.Time
	offlineRequested := grantType == providers.GrantTypeAuthorizationCode &&
		slices.Contains(authorizedScopes, constants.ScopeOfflineAccess)
	cleanupOffline := func() {
		if !offlineRequested || h.ssoSession == nil {
			return
		}
		if terminator, ok := any(h.ssoSession).(session.OfflineSessionTerminator); ok {
			if cleanupErr := terminator.TerminateOffline(ctx, sessionID); cleanupErr != nil {
				logger.Error(ctx, "Failed to clean up offline session after token issuance failure", log.Error(cleanupErr))
			}
		}
	}
	if offlineRequested {
		if h.enforcementService == nil {
			return nil, &model.ErrorResponse{Error: constants.ErrorServerError, ErrorDescription: "Offline grant revocation enforcement is unavailable"}
		}
		if revokeErr := h.enforcementService.EnsureNotRevoked(ctx, revocation.RevocationIdentity{EstablishedAt: authCode.TimeCreated, Criteria: []revocation.Criterion{{Type: revocation.CriterionTypeConsent, Value: authCode.ConsentID}}}); revokeErr != nil {
			return nil, &model.ErrorResponse{Error: constants.ErrorInvalidGrant, ErrorDescription: "Offline consent has been withdrawn"}
		}
		if oauthApp == nil || !oauthApp.AllowOfflineAccess || authCode.SessionID == "" || authCode.ConsentID == "" || h.ssoSession == nil {
			return nil, &model.ErrorResponse{
				Error: constants.ErrorInvalidGrant, ErrorDescription: "Offline access is not available for this authorization",
			}
		}
		creator, ok := any(h.ssoSession).(session.OfflineSessionCreator)
		if !ok {
			return nil, &model.ErrorResponse{
				Error: constants.ErrorServerError, ErrorDescription: "Offline session service is unavailable",
			}
		}
		offlineSessionID, idErr := sysutils.GenerateUUIDv7()
		if idErr != nil {
			return nil, tokenBuildErrorResponse(ctx, logger, idErr, "Failed to create offline session")
		}
		offlineTokenFamilyID, familyErr := sysutils.GenerateUUIDv7()
		if familyErr != nil {
			return nil, tokenBuildErrorResponse(ctx, logger, familyErr, "Failed to create offline token family")
		}
		tokenFamilyID = offlineTokenFamilyID
		if createErr := creator.CreateOffline(ctx, session.CreateOfflineInput{
			SessionID: offlineSessionID, OriginSessionID: authCode.SessionID, SubjectID: authCode.AuthorizedUserID,
			SubjectCategory: providers.EntityCategory(authCode.SubjectCategory), AppID: oauthApp.ID, TokenFamilyID: tokenFamilyID,
			ConsentID:     authCode.ConsentID,
			ConsentExpiry: authCode.ConsentExpiry,
		}); createErr != nil {
			return nil, tokenBuildErrorResponse(ctx, logger, createErr, "Failed to create offline session")
		}
		sessionID = offlineSessionID
		var live bool
		var deadlineErr error
		sessionDeadline, live, deadlineErr = h.ssoSession.AbsoluteDeadline(ctx, sessionID, time.Now().UTC())
		if deadlineErr == nil && live {
			deadlineErr = h.enforcementService.EnsureNotRevoked(ctx,
				revocation.RevocationIdentity{EstablishedAt: authCode.TimeCreated, Criteria: []revocation.Criterion{
					{Type: revocation.CriterionTypeConsent, Value: authCode.ConsentID},
				}})
		}
		if deadlineErr != nil || !live {
			cleanupOffline()
			if deadlineErr == nil {
				deadlineErr = fmt.Errorf("new offline session is not live")
			}
			return nil, tokenBuildErrorResponse(ctx, logger, deadlineErr, "Offline session state could not be verified")
		}
	} else {
		var deadlineErr error
		sessionDeadline, deadlineErr = loginSessionDeadline(ctx, h.ssoSession, authCode.SessionID)
		if deadlineErr != nil {
			return nil, tokenBuildErrorResponse(ctx, logger, deadlineErr, "Session state could not be verified")
		}
	}

	// Generate access token using tokenBuilder (attributes will be filtered in BuildAccessToken)
	userSubConfig := oauthApp.UserAccessTokenConfig()
	accessTokenCtx := &tokenservice.AccessTokenBuildContext{
		Subject:              authCode.AuthorizedUserID,
		Audiences:            accessTokenAudiences,
		ClientID:             tokenRequest.ClientID,
		Scopes:               accessTokenScopes,
		SubjectAttributes:    tokenservice.FilterAttributesByAllowList(attrs, userSubConfig),
		AttributeCacheID:     authCode.AttributeCacheID,
		GrantType:            string(grantType),
		OAuthApp:             oauthApp,
		ClaimsRequest:        authCode.ClaimsRequest,
		ClaimsLocales:        authCode.ClaimsLocales,
		ValidityPeriod:       userSubConfig.ValidityPeriodOrZero(),
		DPoPJkt:              dpop.GetJkt(ctx),
		TokenFamilyID:        tokenFamilyID,
		ConsentID:            authCode.ConsentID,
		SessionID:            sessionID,
		SubjectEntityID:      authCode.SubjectID,
		SubjectCategory:      authCode.SubjectCategory,
		AuthorizationDetails: authorizationDetails,
		AuthTime:             resolveAuthTime(authCode),
		SessionDeadline:      sessionDeadline,
	}
	if oauthApp.ShouldAppendActorClaim() {
		accessTokenCtx.ActorClaims = &tokenservice.SubjectTokenClaims{Sub: oauthApp.ID}
	}
	accessToken, err := h.tokenBuilder.BuildAccessToken(ctx, accessTokenCtx)
	if err != nil {
		cleanupOffline()
		return nil, tokenBuildErrorResponse(ctx, logger, err, "Failed to generate token")
	}

	// The refresh token preserves this single audience for continuity.
	accessToken.OriginalAudiences = accessTokenAudiences

	// Build token response
	tokenResponse := &model.TokenResponseDTO{
		AccessToken:                     *accessToken,
		CorrelationID:                   authCode.CorrelationID,
		SessionID:                       sessionID,
		SessionDeadline:                 sessionDeadline,
		RefreshableAuthorizationDetails: refreshableDetails,
		SuppressRefreshToken:            offlineAccessDenied,
	}

	// Generate ID token if 'openid' scope is present
	if slices.Contains(accessTokenScopes, constants.ScopeOpenID) {
		idToken, err := h.tokenBuilder.BuildIDToken(ctx, &tokenservice.IDTokenBuildContext{
			Subject:         authCode.AuthorizedUserID,
			Audience:        tokenRequest.ClientID,
			Scopes:          accessTokenScopes,
			UserAttributes:  attrs,
			AuthTime:        resolveAuthTime(authCode),
			OAuthApp:        oauthApp,
			ClaimsRequest:   authCode.ClaimsRequest,
			Nonce:           authCode.Nonce,
			CompletedACR:    authCode.CompletedACR,
			SessionID:       sessionID,
			ConsentID:       authCode.ConsentID,
			SessionDeadline: sessionDeadline,
			SubjectEntityID: accessToken.SubjectID,
		})
		if err != nil {
			cleanupOffline()
			return nil, tokenBuildErrorResponse(ctx, logger, err, "Failed to generate token")
		}
		tokenResponse.IDToken = *idToken
	}
	return tokenResponse, nil
}

// deviceSecret returns the device secret carrying the SSO sessions kept with the code, lasting until the last
// of them ends, or none when every one has ended or the deployment has no SSO session service.
func (h *authorizationCodeGrantHandler) deviceSecret(ctx context.Context, authCode *authz.AuthorizationCode,
	oauthApp *providers.OAuthClient, logger *log.Logger) model.TokenDTO {
	if h.ssoSession == nil || len(authCode.SessionData) == 0 {
		return model.TokenDTO{}
	}
	// The sessions were posted in the request that minted the code.
	validity, alive := h.deviceSecretLifetime(authCode.SessionData, authCode.TimeCreated, time.Now(),
		h.ssoSession.AbsoluteTimeout(ctx))
	if !alive {
		return model.TokenDTO{}
	}
	return buildDeviceSecret(ctx, h.tokenBuilder, validity, oauthApp, authCode.SubjectID, authCode.SessionData,
		logger)
}

func (h *authorizationCodeGrantHandler) retrieveAndValidateAuthCode(
	ctx context.Context,
	tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient,
	logger *log.Logger,
) (*authz.AuthorizationCode, *model.ErrorResponse) {
	authCode, codeErr := h.authzService.GetAuthorizationCodeDetails(ctx, tokenRequest.ClientID, tokenRequest.Code)
	if codeErr != nil {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid authorization code",
		}
	}

	// Validate the retrieved authorization code
	errResponse := validateAuthorizationCode(tokenRequest, *authCode)
	if errResponse != nil && errResponse.Error != "" {
		return nil, errResponse
	}

	// Validate PKCE if required or if code challenge was provided during authorization
	if oauthApp.RequiresPKCE() || authCode.CodeChallenge != "" {
		if tokenRequest.CodeVerifier == "" {
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidGrant,
				ErrorDescription: "code_verifier is required",
			}
		}

		// Validate PKCE
		if err := pkce.ValidatePKCE(authCode.CodeChallenge, authCode.CodeChallengeMethod,
			tokenRequest.CodeVerifier); err != nil {
			logger.Debug(ctx, "PKCE validation failed", log.Error(err))
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidGrant,
				ErrorDescription: "Invalid code verifier",
			}
		}
	}
	return authCode, nil
}

// deviceSecretLifetime returns how long from now a device secret carrying sessions posted at postedAt lasts:
// until the last of them ends, as each one's expiresIn said, and never longer than the device secret
// validity, as long as an SSO session can last. A session that did not say, or an unknown postedAt, gives
// the full validity; a session that said zero or less has ended. It reports false when every session has
// ended.
func (h *authorizationCodeGrantHandler) deviceSecretLifetime(sessionData []model.SessionData,
	postedAt, now time.Time, validity time.Duration) (time.Duration, bool) {
	if postedAt.IsZero() {
		return validity, true
	}
	var lastEnd time.Time
	for _, entry := range sessionData {
		if entry.ExpiresIn == nil {
			return validity, true
		}
		if *entry.ExpiresIn <= 0 {
			continue
		}
		// Clamped to the validity before it becomes a duration, so no posted value can overflow it.
		left := time.Duration(min(*entry.ExpiresIn, int64(validity/time.Second))) * time.Second
		if end := postedAt.Add(left); end.After(lastEnd) {
			lastEnd = end
		}
	}
	remaining := lastEnd.Sub(now)
	if lastEnd.IsZero() || remaining <= 0 {
		return 0, false
	}
	return min(remaining, validity), true
}

// validateAuthorizationCode validates the authorization code against the token request.
func validateAuthorizationCode(tokenRequest *model.TokenRequest,
	code authz.AuthorizationCode) *model.ErrorResponse {
	if tokenRequest.ClientID != code.ClientID {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid authorization code",
		}
	}

	// RFC 6749 §4.1.3: required only if included in the authorize request.
	if code.RedirectURIProvided && tokenRequest.RedirectURI != code.RedirectURI {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid redirect URI",
		}
	}

	// If the authorization request included resources, the token request may either omit
	// resources entirely or supply a subset of those previously authorized.
	if len(code.Resources) > 0 && len(tokenRequest.Resources) > 0 {
		for _, r := range tokenRequest.Resources {
			if !slices.Contains(code.Resources, r) {
				return &model.ErrorResponse{
					Error:            constants.ErrorInvalidTarget,
					ErrorDescription: "Resource parameter mismatch",
				}
			}
		}
	}

	if code.ExpiryTime.Before(time.Now()) {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Expired authorization code",
		}
	}

	return nil
}
