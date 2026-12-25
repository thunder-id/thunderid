// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/attributecache"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authzdetailcommon "github.com/thunder-id/thunderid/internal/authzdetail/common"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/idp"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/resourceindicators"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// refreshTokenGrantHandler handles the refresh token grant type.
type refreshTokenGrantHandler struct {
	cfg              oauthconfig.Config
	jwtService       jwt.JWTServiceInterface
	tokenBuilder     tokenservice.TokenBuilderInterface
	tokenValidator   tokenservice.TokenValidatorInterface
	attrCacheService attributecache.AttributeCacheServiceInterface
	resourceService  providers.ResourceServerProvider
	authzService     providers.AuthorizationProvider
	actorProvider    providers.ActorProvider
	refreshRevoker   revocation.RefreshTokenRevokerInterface
	criteriaRevoker  revocation.CriteriaRevokerInterface
	authzDetails     providers.AuthorizationDetailProvider
	ouService        providers.OrganizationUnitProvider
	ssoSession       session.Service
}

// newRefreshTokenGrantHandler creates a new instance of RefreshTokenGrantHandler.
func newRefreshTokenGrantHandler(
	jwtService jwt.JWTServiceInterface,
	tokenBuilder tokenservice.TokenBuilderInterface,
	tokenValidator tokenservice.TokenValidatorInterface,
	attrCacheService attributecache.AttributeCacheServiceInterface,
	resourceService providers.ResourceServerProvider,
	authzService providers.AuthorizationProvider,
	actorProvider providers.ActorProvider,
	refreshRevoker revocation.RefreshTokenRevokerInterface,
	criteriaRevoker revocation.CriteriaRevokerInterface,
	authzDetails providers.AuthorizationDetailProvider,
	ouService providers.OrganizationUnitProvider,
	ssoSession session.Service,
	cfg oauthconfig.Config,
) RefreshTokenGrantHandlerInterface {
	return &refreshTokenGrantHandler{
		cfg:              cfg,
		jwtService:       jwtService,
		tokenBuilder:     tokenBuilder,
		tokenValidator:   tokenValidator,
		attrCacheService: attrCacheService,
		resourceService:  resourceService,
		authzService:     authzService,
		actorProvider:    actorProvider,
		refreshRevoker:   refreshRevoker,
		criteriaRevoker:  criteriaRevoker,
		authzDetails:     authzDetails,
		ouService:        ouService,
		ssoSession:       ssoSession,
	}
}

// ValidateGrant validates the refresh token grant request.
func (h *refreshTokenGrantHandler) ValidateGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) *model.ErrorResponse {
	if providers.GrantType(tokenRequest.GrantType) != providers.GrantTypeRefreshToken {
		return &model.ErrorResponse{
			Error:            constants.ErrorUnsupportedGrantType,
			ErrorDescription: "Unsupported grant type",
		}
	}
	if tokenRequest.RefreshToken == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Refresh token is required",
		}
	}
	if tokenRequest.ClientID == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Client ID is required",
		}
	}

	if errResp := resourceindicators.ValidateResourceURIs(tokenRequest.Resources); errResp != nil {
		return errResp
	}

	return nil
}

// resolveRefreshToken validates the presented refresh token, confirms it was issued to the requesting
// client, and confirms the session it was issued under is still live with the client in it.
// ValidateRefreshToken enforces the RFC 7009 deny list, so a revoked token is rejected as invalid_grant like
// any other invalid token and an unavailable deny list fails closed with a server_error. It returns the
// token's claims, the binding the new tokens carry, and the session's absolute deadline, which caps them.
func (h *refreshTokenGrantHandler) resolveRefreshToken(ctx context.Context,
	tokenRequest *model.TokenRequest, oauthApp *providers.OAuthClient, logger *log.Logger) (
	*tokenservice.RefreshTokenClaims, tokenservice.SessionBinding, time.Time, *model.ErrorResponse) {
	refreshTokenClaims, err := h.tokenValidator.ValidateRefreshToken(ctx, tokenRequest.RefreshToken)
	if err != nil {
		logger.Debug(ctx, "Failed to validate refresh token", log.Error(err))
		if errors.Is(err, revocation.ErrEnforcementUnavailable) {
			return nil, tokenservice.SessionBinding{}, time.Time{}, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Token revocation status could not be verified",
			}
		}
		// Only the token's own jti on the deny list (an already-rotated token presented again) is a
		// replay signal: revoke the whole token family so the attacker's freshly rotated tokens die too
		// (RFC 9700 §4.14.2). A criteria hit, such as a lost scope, is not reuse and only rejects.
		if errors.Is(err, revocation.ErrTokenIDRevoked) {
			h.revokeTokenFamilyOnReplay(ctx, tokenRequest.RefreshToken, logger)
		}
		return nil, tokenservice.SessionBinding{}, time.Time{}, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid refresh token",
		}
	}

	// A client may only redeem refresh tokens issued to it.
	if refreshTokenClaims.ClientID != tokenRequest.ClientID {
		logger.Debug(ctx, "Refresh token does not belong to the requesting client")
		return nil, tokenservice.SessionBinding{}, time.Time{}, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid refresh token",
		}
	}

	sessionDeadline, errResp := h.liveSessionDeadline(ctx, refreshTokenClaims.SessionID, oauthApp.ID, logger)
	if errResp != nil {
		return nil, tokenservice.SessionBinding{}, time.Time{}, errResp
	}

	binding, err := tokenservice.ResolveBinding(providers.GrantTypeRefreshToken, tokenservice.SessionBinding{
		SessionID: refreshTokenClaims.SessionID, TokenFamilyID: refreshTokenClaims.TokenFamilyID})
	if err != nil {
		return nil, tokenservice.SessionBinding{}, time.Time{}, tokenBuildErrorResponse(ctx, logger, err,
			"Failed to generate access token")
	}
	return refreshTokenClaims, binding, sessionDeadline, nil
}

// getCachedAttributes returns the user attributes held in the attribute cache entry with the given ID, and the
// entry itself. An empty ID yields no attributes and no entry.
func (h *refreshTokenGrantHandler) getCachedAttributes(ctx context.Context, cacheID string, logger *log.Logger) (
	map[string]interface{}, *attributecache.AttributeCache, *model.ErrorResponse) {
	if cacheID == "" {
		return make(map[string]interface{}), nil, nil
	}
	cacheEntry, fetchErr := h.attrCacheService.GetAttributeCache(ctx, cacheID)
	if fetchErr != nil {
		logger.Error(ctx, "Failed to get user attributes from attribute cache",
			log.String("error", fetchErr.ErrorDescription.DefaultValue))
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to get user attributes from attribute cache",
		}
	}
	if cacheEntry == nil {
		logger.Error(ctx, "Attribute cache entry not found for cache ID", log.String("cache_id", cacheID))
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to get user attributes from attribute cache",
		}
	}
	return cacheEntry.Attributes, cacheEntry, nil
}

// HandleGrant processes the refresh token grant request and generates a new token response.
func (h *refreshTokenGrantHandler) HandleGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) (
	*model.TokenResponseDTO, *model.ErrorResponse) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "RefreshTokenGrantHandler"))

	refreshTokenClaims, binding, sessionDeadline, errResp := h.resolveRefreshToken(ctx, tokenRequest, oauthApp,
		logger)
	if errResp != nil {
		return nil, errResp
	}

	if errResp := dpop.VerifyProofBinding(ctx, refreshTokenClaims.DPoPJkt, "refresh token"); errResp != nil {
		return nil, errResp
	}

	subjectEntity, errResp := h.verifyCredentialsUnchanged(ctx, refreshTokenClaims, oauthApp, logger)
	if errResp != nil {
		return nil, errResp
	}
	if errResp := h.verifyStillInIssuingOU(ctx, subjectEntity, oauthApp, refreshTokenClaims.OUID,
		logger); errResp != nil {
		return nil, errResp
	}

	// Only details whose type is unchanged and still allows reuse are issued again.
	grantedDetails, errResp := refreshableAuthorizationDetails(ctx, h.authzDetails,
		refreshTokenClaims.AuthorizationDetails)
	if errResp != nil {
		return nil, errResp
	}

	// The refresh token is bound to exactly one resource server audience. When the request supplies
	// a resource it must match that audience; when omitted, the bound audience is reused.
	if len(refreshTokenClaims.Audiences) != 1 {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Refresh token is not bound to a single resource server",
		}
	}
	audience := refreshTokenClaims.Audiences[0]
	if len(tokenRequest.Resources) > 1 {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "Only a single resource parameter is supported",
		}
	}
	if len(tokenRequest.Resources) == 1 && tokenRequest.Resources[0] != audience {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "Requested resource does not match the refresh token audience",
		}
	}
	audiences := []string{audience}

	// Resolve hierarchy before narrowing. A client_id audience denotes an unbound OIDC-only grant.
	var targetRS *providers.ResourceServer
	if audience != tokenRequest.ClientID {
		resolved, rsErr := h.resourceService.GetResourceServerByIdentifier(ctx, audience)
		if rsErr != nil {
			if rsErr.Type == tidcommon.ServerErrorType {
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorServerError,
					ErrorDescription: "Failed to resolve resource server",
				}
			}
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidTarget,
				ErrorDescription: "The resource server bound to the refresh token no longer exists",
			}
		}
		targetRS = resolved
	}

	// Get user attributes from attribute cache.
	// cacheEntry is kept so its current TTLSeconds can be compared later.
	attrs, cacheEntry, errResp := h.getCachedAttributes(ctx, refreshTokenClaims.AttributeCacheID, logger)
	if errResp != nil {
		return nil, errResp
	}

	// Only a resource server whose owner declared its permissions hierarchical narrows by coverage.
	delimiter := hierarchyDelimiter(targetRS)

	newTokenScopes, scopeErr := h.validateAndApplyScopes(
		ctx, tokenRequest.Scope, refreshTokenClaims.Scopes, oauthApp.ScopeClaims, delimiter, logger)
	if scopeErr != nil {
		return nil, scopeErr
	}

	oidcScopes, nonOidcScopes := oauth2utils.SeparateOIDCAndNonOIDCScopes(
		strings.Join(newTokenScopes, " "), oauthApp.ScopeClaims)
	if targetRS == nil {
		newTokenScopes = oidcScopes
	} else {
		downscopedNonOidc, scopeErr := resourceindicators.DownscopeToResourceServer(
			ctx, h.resourceService, targetRS.ID, nonOidcScopes)
		if scopeErr != nil {
			return nil, scopeErr
		}
		authorizedNonOidc, authzErr := h.reauthorizeScopes(
			ctx, subjectEntity, targetRS.ID, downscopedNonOidc, grantedDetails, refreshTokenClaims.OUID, cacheEntry,
			logger)
		if authzErr != nil {
			return nil, authzErr
		}
		newTokenScopes = make([]string, 0, len(oidcScopes)+len(authorizedNonOidc))
		newTokenScopes = append(newTokenScopes, oidcScopes...)
		newTokenScopes = append(newTokenScopes, authorizedNonOidc...)
	}

	newTokenScopes = compactPermissionScopes(newTokenScopes, oidcScopes, targetRS)

	authorizationDetails, detailsErr := modifyGrantedAuthorizationDetails(ctx, h.authzDetails,
		grantedDetails, tokenRequest.AuthorizationDetails)
	if detailsErr != nil {
		return nil, detailsErr
	}

	userSubConfig := oauthApp.UserAccessTokenConfig()
	accessTokenCtx := &tokenservice.AccessTokenBuildContext{
		Subject:              refreshTokenClaims.Sub,
		Audiences:            audiences,
		ClientID:             tokenRequest.ClientID,
		Scopes:               newTokenScopes,
		SubjectAttributes:    tokenservice.FilterAttributesByAllowList(attrs, userSubConfig),
		AttributeCacheID:     refreshTokenClaims.AttributeCacheID,
		GrantType:            refreshTokenClaims.GrantType,
		OAuthApp:             oauthApp,
		ClaimsRequest:        refreshTokenClaims.ClaimsRequest,
		ClaimsLocales:        refreshTokenClaims.ClaimsLocales,
		ValidityPeriod:       userSubConfig.ValidityPeriodOrZero(),
		DPoPJkt:              dpop.GetJkt(ctx),
		TokenFamilyID:        binding.TokenFamilyID,
		ConsentID:            refreshTokenClaims.ConsentID,
		SessionID:            refreshTokenClaims.SessionID,
		AuthorizationDetails: authorizationDetails,
		AuthTime:             refreshTokenClaims.AuthTime,
		SessionDeadline:      sessionDeadline,
	}
	setRefreshSubjectIdentity(accessTokenCtx, subjectEntity, cacheEntry)
	// Replay the on-behalf-of decision frozen at issuance, sourced from the stored marker
	// rather than the client's current setting.
	if refreshTokenClaims.ActorSub != "" {
		accessTokenCtx.ActorClaims = &tokenservice.SubjectTokenClaims{Sub: refreshTokenClaims.ActorSub}
	}
	accessToken, err := h.tokenBuilder.BuildAccessToken(ctx, accessTokenCtx)
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, logger, err, "Failed to generate access token")
	}

	// Prepare the token response
	tokenResponse := &model.TokenResponseDTO{
		AccessToken:                     *accessToken,
		SessionID:                       binding.SessionID,
		SessionDeadline:                 sessionDeadline,
		RefreshableAuthorizationDetails: grantedDetails,
		OUID:                            refreshTokenClaims.OUID,
	}

	// Generate ID token if 'openid' scope is present
	if slices.Contains(newTokenScopes, constants.ScopeOpenID) {
		idToken, idErr := h.tokenBuilder.BuildIDToken(ctx, &tokenservice.IDTokenBuildContext{
			Subject:         refreshTokenClaims.Sub,
			Audience:        tokenRequest.ClientID,
			Scopes:          newTokenScopes,
			UserAttributes:  attrs,
			OAuthApp:        oauthApp,
			ClaimsRequest:   refreshTokenClaims.ClaimsRequest,
			SessionID:       binding.SessionID,
			ConsentID:       refreshTokenClaims.ConsentID,
			SubjectEntityID: accessToken.SubjectID,
		})
		if idErr != nil {
			return nil, tokenBuildErrorResponse(ctx, logger, idErr, "Failed to generate token")
		}
		tokenResponse.IDToken = *idToken
	}

	renewRefreshToken := h.cfg.OAuth.RefreshToken.RenewOnGrant

	// Issue a new refresh token if renew_on_grant is enabled; otherwise reuse the existing one.
	// The new refresh token carries the same single resource server audience.
	if renewRefreshToken {
		logger.Debug(ctx, "Renewing refresh token", log.String("clientID", tokenRequest.ClientID))
		errResp := h.IssueRefreshToken(ctx, tokenResponse, oauthApp,
			refreshTokenClaims.Sub, audiences,
			refreshTokenClaims.GrantType, newTokenScopes,
			refreshTokenClaims.ClaimsRequest, refreshTokenClaims.ClaimsLocales,
			refreshTokenClaims.AttributeCacheID, binding.TokenFamilyID,
			refreshTokenClaims.Exp)
		if errResp != nil && errResp.Error != "" {
			logger.Error(ctx, "Failed to issue refresh token", log.String("error", errResp.Error))
			return nil, errResp
		}

		// Single-use: revoke the consumed refresh token so it cannot be replayed (RFC 9700 §4.14.2).
		// Fail closed — if the revocation cannot be recorded, the old token would remain usable, so the
		// rotation is rejected and the client retries with the still-valid old token.
		if h.refreshRevoker != nil && h.cfg.OAuth.RefreshToken.RevokePreviousOnRenewEnabled() {
			expiryTime := time.Unix(refreshTokenClaims.Exp, 0).UTC()
			if err := h.refreshRevoker.RevokeRefreshToken(
				ctx, refreshTokenClaims.JTI, expiryTime); err != nil {
				if errors.Is(err, revocation.ErrRefreshTokenAlreadyConsumed) {
					// Two requests may both validate before either writes the deny list. The unique-key
					// insert elects one winner; the loser is a replay and must revoke the family.
					h.revokeTokenFamilyOnReplay(ctx, tokenRequest.RefreshToken, logger)
					return nil, &model.ErrorResponse{
						Error:            constants.ErrorInvalidGrant,
						ErrorDescription: "Invalid refresh token",
					}
				}
				logger.Error(ctx, "Failed to revoke rotated refresh token", log.Error(err))
				return nil, &model.ErrorResponse{
					Error:            constants.ErrorServerError,
					ErrorDescription: "Failed to rotate refresh token",
				}
			}
		}
	} else {
		tokenResponse.RefreshToken = model.TokenDTO{
			Token:    tokenRequest.RefreshToken,
			IssuedAt: refreshTokenClaims.Iat,
			Scopes:   refreshTokenClaims.Scopes,
			ClientID: tokenRequest.ClientID,
		}
	}

	if errResp := h.extendCacheTTL(ctx, cacheEntry, refreshTokenClaims.Exp,
		accessToken.ExpiresIn, refreshTokenClaims.AttributeCacheID,
		logger); errResp != nil {
		return nil, errResp
	}

	h.recordSessionActivity(ctx, binding.SessionID, logger)

	return tokenResponse, nil
}

// liveSessionDeadline returns the absolute deadline of the refresh token's session, which caps the new tokens. It
// rejects a refresh token issued under a session that has since ended or expired, or that its client no longer
// takes part in, so a refresh token can't keep issuing tokens after its session's idle or absolute deadline. The
// check runs before the refresh records activity, so a late refresh can't move the deadline it is checked against.
// A refresh token with no sid was issued outside a session and isn't checked. An ended, expired or unknown session
// gets the same response as any other invalid refresh token, so the response says nothing about the session.
func (h *refreshTokenGrantHandler) liveSessionDeadline(ctx context.Context, sessionID, appID string,
	logger *log.Logger) (time.Time, *model.ErrorResponse) {
	if sessionID == "" || h.ssoSession == nil {
		return time.Time{}, nil
	}
	deadline, live, err := h.ssoSession.AbsoluteDeadlineForApp(ctx, sessionID, appID, time.Now().UTC())
	if err != nil {
		logger.Error(ctx, "Failed to check the session of the refresh token", log.Error(err))
		return time.Time{}, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Session state could not be verified",
		}
	}
	if !live {
		logger.Debug(ctx, "Refresh token's session has ended, expired, or no longer includes the client")
		return time.Time{}, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid refresh token",
		}
	}
	return deadline, nil
}

// recordSessionActivity counts the refresh as a use of the SSO session the grant was issued under, so
// it keeps that session alive. It is best-effort: a failure is logged and does not fail the refresh.
func (h *refreshTokenGrantHandler) recordSessionActivity(ctx context.Context, sessionID string,
	logger *log.Logger) {
	if h.ssoSession != nil {
		if err := h.ssoSession.RecordActivity(ctx, sessionID); err != nil {
			logger.Warn(ctx, "Failed to record SSO session activity on token refresh", log.Error(err))
		}
	}
}

// revokeTokenFamilyOnReplay revokes the token family of a replayed (already-revoked) refresh token, when
// enabled. It is best-effort: the refresh grant is rejected as invalid_grant regardless, and a failed
// family revoke is logged but does not change that outcome. The refresh token's signature was already
// verified upstream, so its tfid claim is trustworthy; the payload is decoded here only to read it.
func (h *refreshTokenGrantHandler) revokeTokenFamilyOnReplay(ctx context.Context, refreshToken string,
	logger *log.Logger) {
	if h.criteriaRevoker == nil || !h.cfg.OAuth.Revocation.TokenFamily.OnRefreshReplayEnabled() {
		return
	}
	claims, err := jwt.DecodeJWTPayload(refreshToken)
	if err != nil {
		logger.Debug(ctx, "Could not decode replayed refresh token to resolve its token family",
			log.Error(err))
		return
	}
	tokenFamilyID, _ := claims[constants.ClaimTokenFamilyID].(string)
	if tokenFamilyID == "" {
		return
	}
	if err := h.criteriaRevoker.RevokeTokenFamily(ctx, tokenFamilyID,
		revocation.RevocationReasonRefreshReplay); err != nil {
		logger.Error(ctx, "Failed to revoke token family on refresh token replay", log.Error(err))
	}
}

// IssueRefreshToken generates a new refresh token for the given OAuth application and scopes.
func (h *refreshTokenGrantHandler) IssueRefreshToken(
	ctx context.Context,
	tokenResponse *model.TokenResponseDTO,
	oauthApp *providers.OAuthClient,
	subject string, audiences []string, grantType string,
	scopes []string,
	claimsRequest *model.ClaimsRequest,
	claimsLocales string,
	attributeCacheID string,
	tokenFamilyID string,
	expiresAt int64,
) *model.ErrorResponse {
	if tokenResponse == nil {
		tokenResponse = &model.TokenResponseDTO{}
	}
	tokenCtx := &tokenservice.RefreshTokenBuildContext{
		ExpiresAt:            expiresAt,
		ClientID:             oauthApp.ClientID,
		Scopes:               scopes,
		GrantType:            grantType,
		AccessTokenSubject:   subject,
		AccessTokenAudiences: audiences,
		AttributeCacheID:     attributeCacheID,
		OAuthApp:             oauthApp,
		ClaimsRequest:        claimsRequest,
		ClaimsLocales:        claimsLocales,
		DPoPJkt:              dpopJktForRefresh(ctx, oauthApp),
		TokenFamilyID:        tokenFamilyID,
		SessionID:            tokenResponse.SessionID,
		ConsentID:            tokenResponse.AccessToken.ConsentID,
		SessionDeadline:      tokenResponse.SessionDeadline,
		AuthorizationDetails: tokenResponse.RefreshableAuthorizationDetails,
		SubjectEntityID:      tokenResponse.AccessToken.SubjectID,
		OUID:                 issuingOUID(tokenResponse),
		AuthTime:             tokenResponse.AccessToken.AuthTime,
	}
	if oauthApp.ShouldAppendActorClaim() {
		tokenCtx.ActorSub = oauthApp.ID
	}

	// Build refresh token using token builder
	refreshToken, err := h.tokenBuilder.BuildRefreshToken(ctx, tokenCtx)
	if err != nil {
		logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "RefreshTokenGrantHandler"))
		if tokenResponse.SessionID != "" && h.ssoSession != nil {
			if terminator, ok := any(h.ssoSession).(session.OfflineSessionTerminator); ok {
				if cleanupErr := terminator.TerminateOffline(ctx, tokenResponse.SessionID); cleanupErr != nil {
					logger.Error(ctx, "Failed to clean up offline session after refresh-token issuance failure",
						log.Error(cleanupErr))
				}
			}
		}
		return tokenBuildErrorResponse(ctx, logger, err, "Failed to generate refresh token")
	}

	tokenResponse.RefreshToken = *refreshToken
	return nil
}

// issuingOUID returns the organization unit the grant was issued in: the one the response records, else the access
// token's ouId claim. Empty when neither is known.
func issuingOUID(tokenResponse *model.TokenResponseDTO) string {
	if tokenResponse.OUID != "" {
		return tokenResponse.OUID
	}
	ouID, _ := tokenResponse.AccessToken.UserAttributes[constants.ClaimOUID].(string)
	return ouID
}

// dpopJktForRefresh returns the DPoP jkt to bind onto a newly issued refresh token.
// Confidential clients receive unbound refresh tokens.
func dpopJktForRefresh(ctx context.Context, oauthApp *providers.OAuthClient) string {
	if oauthApp == nil || !oauthApp.PublicClient {
		return ""
	}
	return dpop.GetJkt(ctx)
}

// extendCacheTTL extends the attribute cache TTL when the desired lifetime exceeds what is already
// stored. The desired TTL is the larger of:
//   - the refresh token's expiry, which a rotated token inherits, so it is the same either way
//   - the newly issued access token's expiry (now + ExpiresIn)
//
// This ensures the cache outlives whichever token lives longest without needlessly
// re-writing an already-sufficient entry.
func (h *refreshTokenGrantHandler) extendCacheTTL(
	ctx context.Context,
	cacheEntry *attributecache.AttributeCache,
	refreshExpiry, accessExpiresIn int64,
	cacheID string,
	logger *log.Logger,
) *model.ErrorResponse {
	if cacheEntry == nil {
		return nil
	}
	now := time.Now().Unix()
	accessExpiry := now + accessExpiresIn
	maxExpiry := refreshExpiry
	if accessExpiry > maxExpiry {
		maxExpiry = accessExpiry
	}
	desiredTTL := maxExpiry - now + constants.AttributeCacheTTLBufferSeconds
	extErr := h.attrCacheService.ExtendAttributeCacheTTL(ctx, cacheID, int(desiredTTL))
	if extErr != nil {
		logger.Error(ctx, "Failed to extend attribute cache TTL",
			log.String("cache_id", cacheID),
			log.String("error", extErr.Error.String()))
		return &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to extend attribute cache TTL",
		}
	}
	return nil
}

// verifyCredentialsUnchanged rejects a refresh token established at or before the user's password or
// the client's secret last changed. It returns the subject's entity for reauthorizeScopes to reuse.
func (h *refreshTokenGrantHandler) verifyCredentialsUnchanged(ctx context.Context,
	claims *tokenservice.RefreshTokenClaims, oauthApp *providers.OAuthClient,
	logger *log.Logger) (*providers.Entity, *model.ErrorResponse) {
	if h.actorProvider == nil {
		return nil, nil
	}

	subjectEntity, errResp := h.resolveSubjectEntity(ctx, claims.Sub, oauthApp, logger)
	if errResp != nil {
		return nil, errResp
	}
	if credentialChangedSince(ctx, subjectEntity, claims.Iat, logger) {
		logger.Debug(ctx, "Rejecting refresh token established before a user credential change")
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid refresh token",
		}
	}

	if oauthApp == nil || oauthApp.ID == "" || oauthApp.ID == claims.Sub {
		return subjectEntity, nil
	}
	clientEntity, svcErr := h.actorProvider.GetActor(ctx, oauthApp.ID)
	if svcErr != nil {
		logger.Error(ctx, "Failed to resolve the refresh token client",
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to verify credential state",
		}
	}
	if credentialChangedSince(ctx, clientEntity, claims.Iat, logger) {
		logger.Debug(ctx, "Rejecting refresh token established before a client secret rotation")
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid refresh token",
		}
	}
	return subjectEntity, nil
}

// setRefreshSubjectIdentity records which entity the refreshed token is for, so issuance reports the
// subject without resolving it again.
//
// Two sources, in order. The entity resolved while verifying this refresh token is preferred: it is
// already in hand, so this costs nothing. It is nil when sub named no entity, which is what a sub
// mapped to an attribute such as an email address looks like — there the attribute cache entry
// created during login is the only server-side record of the resource ID, since the refresh token
// carries none. Neither source leaves both fields empty, and the builder then falls back to resolving
// sub itself.
func setRefreshSubjectIdentity(accessTokenCtx *tokenservice.AccessTokenBuildContext,
	subjectEntity *providers.Entity, cacheEntry *attributecache.AttributeCache) {
	if subjectEntity != nil {
		accessTokenCtx.SubjectEntityID = subjectEntity.ID
		accessTokenCtx.SubjectCategory = string(subjectEntity.Category)
		return
	}
	if cacheEntry != nil && cacheEntry.SubjectID != "" {
		accessTokenCtx.SubjectEntityID = cacheEntry.SubjectID
		accessTokenCtx.SubjectCategory = cacheEntry.SubjectCategory
	}
}

// resolveSubjectEntity resolves the token's subject to its entity, or nil when it does not name one.
//
// sub is not always an entity ID: a client can map it to a user attribute
// (InboundClient.SubjectAttribute). An unresolvable subject is therefore ambiguous, and the client's
// mapping settles it. A client that maps nothing can only have issued an entity ID, so the subject
// is gone.
func (h *refreshTokenGrantHandler) resolveSubjectEntity(ctx context.Context, subject string,
	oauthApp *providers.OAuthClient, logger *log.Logger) (*providers.Entity, *model.ErrorResponse) {
	if subject == "" {
		return nil, nil
	}

	entity, svcErr := h.actorProvider.GetActor(ctx, subject)
	if svcErr == nil {
		return entity, nil
	}
	if svcErr.Type != tidcommon.ClientErrorType {
		logger.Error(ctx, "Failed to resolve refresh token subject",
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to resolve the refresh token subject",
		}
	}

	mapsSubject, errResp := h.clientMapsSubject(ctx, oauthApp, logger)
	if errResp != nil {
		return nil, errResp
	}
	if mapsSubject {
		logger.Debug(ctx, "Refresh token subject is a mapped value; skipping subject-derived checks")
		return nil, nil
	}

	logger.Debug(ctx, "Refresh token subject no longer exists")
	return nil, &model.ErrorResponse{
		Error:            constants.ErrorInvalidGrant,
		ErrorDescription: "Invalid refresh token",
	}
}

// clientMapsSubject reports whether the client maps the token subject to a user attribute. An
// unidentifiable client reports true, since the caller rejects on false.
func (h *refreshTokenGrantHandler) clientMapsSubject(ctx context.Context,
	oauthApp *providers.OAuthClient, logger *log.Logger) (bool, *model.ErrorResponse) {
	if oauthApp == nil || oauthApp.ID == "" {
		return true, nil
	}

	client, svcErr := h.actorProvider.GetInboundClientByID(ctx, oauthApp.ID)
	if svcErr != nil {
		logger.Error(ctx, "Failed to resolve the client's subject mapping",
			log.String("error", svcErr.Error.DefaultValue))
		return false, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to resolve the refresh token subject",
		}
	}
	return client != nil && len(client.SubjectAttribute) > 0, nil
}

// credentialChangedSince reports whether the entity's credential changed at or after iat, which has
// second granularity, so a change in the same second counts. An absent marker reports false. So does
// an unreadable one, since locking the entity out is the worse failure, but that is a data fault and
// is logged.
func credentialChangedSince(ctx context.Context, entity *providers.Entity, iat int64,
	logger *log.Logger) bool {
	if entity == nil || len(entity.SystemAttributes) == 0 {
		return false
	}
	var attrs map[string]interface{}
	if err := json.Unmarshal(entity.SystemAttributes, &attrs); err != nil {
		logger.Error(ctx, "Failed to parse system attributes while reading the credential marker",
			log.MaskedString(log.LoggerKeyUserID, entity.ID), log.Error(err))
		return false
	}
	value, present := attrs[authnprovidercm.SystemAttrCredentialUpdatedAt]
	if !present {
		return false
	}
	raw, ok := value.(string)
	if !ok || raw == "" {
		logger.Error(ctx, "Credential marker is not a non-empty string",
			log.MaskedString(log.LoggerKeyUserID, entity.ID))
		return false
	}
	changedAt, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		logger.Error(ctx, "Credential marker is not a valid RFC 3339 timestamp",
			log.MaskedString(log.LoggerKeyUserID, entity.ID), log.Error(err))
		return false
	}
	return iat <= changedAt.UTC().Unix()
}

// verifyStillInIssuingOU refuses a refresh token issued in an organization unit its subject can no longer sign in to
// through the client, such as one the subject's share into was removed from. A token that records no organization
// unit, or whose subject is a mapped value that resolves to no entity, is not checked.
func (h *refreshTokenGrantHandler) verifyStillInIssuingOU(ctx context.Context, subjectEntity *providers.Entity,
	oauthApp *providers.OAuthClient, ouID string, logger *log.Logger) *model.ErrorResponse {
	if ouID == "" || subjectEntity == nil || subjectEntity.ID == "" {
		return nil
	}
	if h.ouService == nil {
		logger.Error(ctx, "No organization unit provider to check the refresh token's organization unit")
		return &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to check the refresh token's organization unit",
		}
	}
	boundary := authnprovidercm.SignInBoundary{OUID: ouID, ApplicationID: oauthApp.ID, EntityID: subjectEntity.ID}
	eligible, svcErr := h.ouService.IsEligibleOU(authnprovidercm.WithSignInBoundary(ctx, boundary), ouID)
	if svcErr != nil {
		logger.Error(ctx, "Failed to check the refresh token's organization unit", log.String("ouId", ouID),
			log.String("errorCode", svcErr.Code))
		return &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to check the refresh token's organization unit",
		}
	}
	if !eligible {
		logger.Debug(ctx, "Refresh token subject can no longer sign in to the token's organization unit",
			log.String("ouId", ouID))
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid refresh token",
		}
	}
	return nil
}

// reauthorizeScopes re-evaluates the subject's permission scopes against their current role and group
// assignments, and the authorization the sign-in granted for the session only, dropping the ones they no
// longer hold. With the organization unit the grant was issued in, only the assignments made in it count.
func (h *refreshTokenGrantHandler) reauthorizeScopes(ctx context.Context, subjectEntity *providers.Entity,
	resourceServerID string, scopes []string, authorizationDetails []providers.AuthorizationDetail,
	ouID string, cacheEntry *attributecache.AttributeCache,
	logger *log.Logger) ([]string, *model.ErrorResponse) {
	// An unresolved subject (a mapped sub) would authorize nothing and strip every scope.
	if len(scopes) == 0 || h.authzService == nil || subjectEntity == nil || subjectEntity.ID == "" {
		return scopes, nil
	}
	subject := subjectEntity.ID

	// Roles reach a subject directly and through their groups, so both are evaluated together.
	groups, groupErr := h.actorProvider.GetActorGroups(ctx, subject)
	if groupErr != nil {
		logger.Error(ctx, "Failed to resolve group memberships for refresh token subject",
			log.MaskedString(log.LoggerKeyUserID, subject),
			log.String("error", groupErr.Error.DefaultValue))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to generate token",
		}
	}
	var groupIDs []string
	for _, group := range groups {
		if group.ID != "" && !slices.Contains(groupIDs, group.ID) {
			groupIDs = append(groupIDs, group.ID)
		}
	}

	var roleIDs []string
	var mappedPermissions []providers.AuthorizationTarget
	if cacheEntry != nil && cacheEntry.SessionGrants != nil {
		sessionGrants := cacheEntry.SessionGrants
		// The ancestors are resolved now, so a group moved since sign-in counts its current parents.
		sessionGroupIDs, err := tokenservice.ExpandMappedGroupAncestors(ctx, h.actorProvider, sessionGrants.GroupIDs)
		if err != nil {
			logger.Error(ctx, "Failed to resolve ancestors of a session group for refresh token subject",
				log.MaskedString(log.LoggerKeyUserID, subject), log.Error(err))
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to generate token",
			}
		}
		groupIDs = utils.MergeUniqueStrings(groupIDs, sessionGroupIDs)
		roleIDs = sessionGrants.RoleIDs
		mappedPermissions = sessionGrants.Permissions
	}

	// The policy engine decides only the scopes; the granted authorization details are context.
	var evaluationContext map[string]interface{}
	if len(authorizationDetails) > 0 {
		values, err := authzdetailcommon.EncodeDetailValues(authorizationDetails)
		if err != nil {
			logger.Error(ctx, "Failed to encode the granted authorization details", log.Error(err))
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to generate token",
			}
		}
		evaluationContext = map[string]interface{}{providers.AccessEvaluationContextAuthorizationDetails: values}
	}
	evaluationsRequest := tokenservice.BuildAccessEvaluationsRequest(
		subject, subjectEntity.Category.String(), groupIDs, roleIDs, scopes, resourceServerID, evaluationContext)
	for i := range evaluationsRequest.Evaluations {
		evaluationsRequest.Evaluations[i].OUID = ouID
	}
	authzResp, svcErr := h.authzService.EvaluateAccessBatch(ctx, evaluationsRequest)
	if svcErr != nil {
		logger.Error(ctx, "Failed to evaluate authorized permissions for refresh token subject",
			log.MaskedString(log.LoggerKeyUserID, subject),
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to generate token",
		}
	}

	authorizedScopes := tokenservice.FilterAuthorizedScopes(scopes, authzResp.Evaluations)
	authorizedScopes = idp.UnionMappedPermissionTargets(authorizedScopes, scopes, mappedPermissions,
		resourceServerID)
	if len(authorizedScopes) != len(scopes) {
		logger.Debug(ctx, "Dropped permission scopes the subject is no longer authorized for",
			log.MaskedString(log.LoggerKeyUserID, subject),
			log.Int("grantedCount", len(scopes)),
			log.Int("authorizedCount", len(authorizedScopes)))
	}
	return authorizedScopes, nil
}

// validateAndApplyScopes enforces the refresh grant's scope ceiling.
// Blank scope reuses the grant. Permission scopes may narrow downward; OIDC scopes require exact grants.
func (h *refreshTokenGrantHandler) validateAndApplyScopes(ctx context.Context, requestedScopes string,
	refreshTokenScopes []string, scopeClaims map[string][]string, delimiter string,
	logger *log.Logger) ([]string, *model.ErrorResponse) {
	trimmedRequestedScopes := tokenservice.ParseScopes(requestedScopes)

	if len(trimmedRequestedScopes) == 0 {
		logger.Debug(ctx, "No scopes requested. Granting all scopes from refresh token",
			log.Any("scopes", refreshTokenScopes))
		return refreshTokenScopes, nil
	}

	oidcScopes := oidcScopeSet(slices.Concat(refreshTokenScopes, trimmedRequestedScopes), scopeClaims)
	for _, requestedScope := range trimmedRequestedScopes {
		if !grantPermits(requestedScope, refreshTokenScopes, oidcScopes, delimiter) {
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidScope,
				ErrorDescription: "Requested scope exceeds the scope granted by the resource owner",
			}
		}
	}

	logger.Debug(ctx, "Applied scope downscoping", log.Any("grantedScopes", trimmedRequestedScopes))
	return trimmedRequestedScopes, nil
}
