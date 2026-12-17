// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/ciba"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/resourceindicators"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// cibaGrantHandler handles the OpenID Connect CIBA grant type (poll mode).
type cibaGrantHandler struct {
	cibaService        ciba.CIBAServiceInterface
	tokenBuilder       tokenservice.TokenBuilderInterface
	attributeCache     attributecache.AttributeCacheServiceInterface
	resourceService    providers.ResourceServerProvider
	enforcementService revocation.EnforcementServiceInterface
	authzDetails       providers.AuthorizationDetailProvider
	// ssoSession reads the absolute deadline of the approval's session, which caps the tokens' expiry.
	ssoSession session.Service
	logger     *log.Logger
}

// newCIBAGrantHandler creates a new instance of cibaGrantHandler.
func newCIBAGrantHandler(
	cibaService ciba.CIBAServiceInterface,
	tokenBuilder tokenservice.TokenBuilderInterface,
	attributeCache attributecache.AttributeCacheServiceInterface,
	resourceService providers.ResourceServerProvider,
	enforcementService revocation.EnforcementServiceInterface,
	authzDetails providers.AuthorizationDetailProvider,
	ssoSession session.Service,
) GrantHandlerInterface {
	return &cibaGrantHandler{
		cibaService:        cibaService,
		tokenBuilder:       tokenBuilder,
		attributeCache:     attributeCache,
		resourceService:    resourceService,
		enforcementService: enforcementService,
		authzDetails:       authzDetails,
		ssoSession:         ssoSession,
		logger:             log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CIBAGrantHandler")),
	}
}

// ValidateGrant validates the CIBA grant request.
func (h *cibaGrantHandler) ValidateGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) *model.ErrorResponse {
	if providers.GrantType(tokenRequest.GrantType) != providers.GrantTypeCIBA {
		return &model.ErrorResponse{
			Error:            constants.ErrorUnsupportedGrantType,
			ErrorDescription: "Unsupported grant type",
		}
	}
	if tokenRequest.AuthReqID == "" {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "auth_req_id is required",
		}
	}

	// CIBA requires a confidential client, as it does at initiation.
	if oauthApp.TokenEndpointAuthMethod == providers.TokenEndpointAuthMethodNone {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidClient,
			ErrorDescription: "The CIBA grant type requires a confidential client",
		}
	}

	record, err := h.cibaService.GetByAuthReqID(ctx, tokenRequest.AuthReqID)
	if err != nil {
		if errors.Is(err, ciba.ErrCIBARequestNotFound) {
			return &model.ErrorResponse{
				Error:            constants.ErrorInvalidGrant,
				ErrorDescription: "Invalid auth_req_id",
			}
		}
		return &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to process token request",
		}
	}
	if record.ClientID != oauthApp.ClientID {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid auth_req_id",
		}
	}

	if errResp := resourceindicators.ValidateResourceURIs(tokenRequest.Resources); errResp != nil {
		return errResp
	}
	if errResp := enforceCIBAPollingResource(tokenRequest.Resources, record.Resources); errResp != nil {
		return errResp
	}

	return nil
}

// enforceCIBAPollingResource allows an absent polling resource (use the stored binding) or a single
// resource equal to the stored binding. A different resource, more than one, or a resource against an
// unbound request cannot widen the binding and is rejected with invalid_target.
func enforceCIBAPollingResource(pollingResources, storedResources []string) *model.ErrorResponse {
	if len(pollingResources) == 0 {
		return nil
	}
	if len(pollingResources) > 1 || len(storedResources) == 0 || pollingResources[0] != storedResources[0] {
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidTarget,
			ErrorDescription: "The resource parameter does not match the authorized resource",
		}
	}
	return nil
}

// HandleGrant processes the CIBA grant request following the poll-mode state machine.
func (h *cibaGrantHandler) HandleGrant(ctx context.Context, tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient) (*model.TokenResponseDTO, *model.ErrorResponse) {
	record, err := h.cibaService.GetByAuthReqID(ctx, tokenRequest.AuthReqID)
	if err != nil {
		if errors.Is(err, ciba.ErrCIBARequestNotFound) {
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidGrant,
				ErrorDescription: "Invalid auth_req_id",
			}
		}
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to process token request",
		}
	}

	now := time.Now()

	// Expiry takes precedence over all other states.
	if now.After(record.ExpiryTime) {
		if record.State != ciba.CIBAStateExpired && record.State != ciba.CIBAStateConsumed {
			if updateErr := h.cibaService.UpdateState(ctx, record.AuthReqID, ciba.CIBAStateExpired); updateErr != nil {
				h.logger.Error(ctx, "Failed to mark CIBA request as expired", log.Error(updateErr))
			}
		}
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorExpiredToken,
			ErrorDescription: "The authentication request has expired",
		}
	}

	switch record.State {
	case ciba.CIBAStatePending:
		return nil, h.handlePending(ctx, record, now)
	case ciba.CIBAStateDenied:
		description := record.FailureDescription
		if description == "" {
			description = "The user denied the authentication request"
		}
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorAccessDenied,
			ErrorDescription: description,
		}
	case ciba.CIBAStateFailed:
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Authentication could not be completed due to a server error",
		}
	case ciba.CIBAStateConsumed:
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "The authentication request has already been used",
		}
	case ciba.CIBAStateAuthenticated:
		return h.issueTokens(ctx, tokenRequest, record, oauthApp)
	default:
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "Invalid authentication request state",
		}
	}
}

// handlePending enforces the polling interval and returns slow_down or authorization_pending.
func (h *cibaGrantHandler) handlePending(ctx context.Context, record *ciba.CIBAAuthRequest,
	now time.Time) *model.ErrorResponse {
	tooFast := !record.LastPolledAt.IsZero() &&
		now.Sub(record.LastPolledAt) < time.Duration(constants.CIBADefaultIntervalSeconds)*time.Second

	if updateErr := h.cibaService.UpdateLastPolled(ctx, record.AuthReqID, now); updateErr != nil {
		h.logger.Error(ctx, "Failed to update CIBA last polled time", log.Error(updateErr))
	}

	if tooFast {
		return &model.ErrorResponse{
			Error:            constants.ErrorSlowDown,
			ErrorDescription: "The client is polling too frequently",
		}
	}
	return &model.ErrorResponse{
		Error:            constants.ErrorAuthorizationPending,
		ErrorDescription: "The user has not yet completed authentication",
	}
}

// issueTokens builds the access, refresh, and (when openid) ID tokens, then marks the request consumed.
func (h *cibaGrantHandler) issueTokens(ctx context.Context, tokenRequest *model.TokenRequest,
	record *ciba.CIBAAuthRequest, oauthApp *providers.OAuthClient) (*model.TokenResponseDTO, *model.ErrorResponse) {
	// Use AuthorizedScopes (StandardScopes + authorized permissions from assertion) when available.
	// Falls back to StandardScopes (OIDC only) if callback hasn't been processed yet.
	scopeStr := record.AuthorizedScopes
	if scopeStr == "" {
		scopeStr = record.StandardScopes
	}

	attrs := make(map[string]interface{})
	if record.AttributeCacheID != "" {
		cacheEntry, cacheErr := h.attributeCache.GetAttributeCache(ctx, record.AttributeCacheID)
		if cacheErr != nil {
			h.logger.Error(ctx, "Failed to get user attributes from attribute cache",
				log.String("error", cacheErr.ErrorDescription.DefaultValue))
			return nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to get user attributes from attribute cache",
			}
		}
		attrs = cacheEntry.Attributes
	}

	accessTokenAudiences, accessTokenScopes, bindErr := h.resolveIssuedAudiencesAndScopes(
		ctx, record, oauthApp, scopeStr, issuedOUID(attrs))
	if bindErr != nil {
		return nil, bindErr
	}

	authorizationDetails, errResp := modifyGrantedAuthorizationDetails(ctx, h.authzDetails,
		record.AuthorizationDetails, tokenRequest.AuthorizationDetails)
	if errResp != nil {
		return nil, errResp
	}
	refreshableDetails, errResp := refreshableAuthorizationDetails(ctx, h.authzDetails,
		record.AuthorizationDetails)
	if errResp != nil {
		return nil, errResp
	}
	sessionDeadline, err := loginSessionDeadline(ctx, h.ssoSession, record.SessionID)
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Session state could not be verified")
	}

	userSubConfig := oauthApp.UserAccessTokenConfig()
	accessTokenCtx := &tokenservice.AccessTokenBuildContext{
		Subject:              record.UserID,
		SubjectEntityID:      record.SubjectID,
		SubjectCategory:      record.SubjectCategory,
		Audiences:            accessTokenAudiences,
		ClientID:             oauthApp.ClientID,
		Scopes:               accessTokenScopes,
		SubjectAttributes:    tokenservice.FilterAttributesByAllowList(attrs, userSubConfig),
		AttributeCacheID:     record.AttributeCacheID,
		GrantType:            string(providers.GrantTypeCIBA),
		OAuthApp:             oauthApp,
		ValidityPeriod:       userSubConfig.ValidityPeriodOrZero(),
		DPoPJkt:              dpop.GetJkt(ctx),
		TokenFamilyID:        record.TokenFamilyID,
		AuthorizationDetails: authorizationDetails,
		AuthTime:             record.AuthTime.Unix(),
		SessionDeadline:      sessionDeadline,
	}
	if oauthApp.ShouldAppendActorClaim() {
		accessTokenCtx.ActorClaims = &tokenservice.SubjectTokenClaims{Sub: oauthApp.ID}
	}
	accessToken, err := h.tokenBuilder.BuildAccessToken(ctx, accessTokenCtx)
	if err != nil {
		return nil, tokenBuildErrorResponse(ctx, h.logger, err, "Failed to generate token")
	}
	// The refresh token preserves this single audience for continuity.
	accessToken.OriginalAudiences = accessTokenAudiences

	tokenResponse := &model.TokenResponseDTO{
		AccessToken:                     *accessToken,
		SessionID:                       record.SessionID,
		SessionDeadline:                 sessionDeadline,
		RefreshableAuthorizationDetails: refreshableDetails,
	}

	if slices.Contains(accessTokenScopes, constants.ScopeOpenID) {
		idToken, idErr := h.tokenBuilder.BuildIDToken(ctx, &tokenservice.IDTokenBuildContext{
			Subject:         record.UserID,
			Audience:        oauthApp.ClientID,
			Scopes:          accessTokenScopes,
			UserAttributes:  attrs,
			AuthTime:        record.AuthTime.Unix(),
			OAuthApp:        oauthApp,
			CompletedACR:    record.CompletedACR,
			SessionID:       record.SessionID,
			SubjectEntityID: accessToken.SubjectID,
		})
		if idErr != nil {
			return nil, tokenBuildErrorResponse(ctx, h.logger, idErr, "Failed to generate token")
		}
		tokenResponse.IDToken = *idToken
	}

	// Atomically consume the request to enforce one-time use. If another concurrent poll already
	// consumed it, reject this one with invalid_grant.
	consumed, consumeErr := h.cibaService.MarkConsumed(ctx, record.AuthReqID)
	if consumeErr != nil {
		h.logger.Error(ctx, "Failed to consume CIBA authentication request", log.Error(consumeErr))
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to process token request",
		}
	}
	if !consumed {
		return nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidGrant,
			ErrorDescription: "The authentication request has already been used",
		}
	}

	return tokenResponse, nil
}

// resolveIssuedAudiencesAndScopes derives the access-token audiences and scopes for a CIBA record.
// A resource-bound record yields the RS identifier as the sole audience, with permission scopes
// refiltered against that RS. An unbound OIDC-only record uses the app's configured default
// audience, falling back to the client_id; an unbound record that unexpectedly carries permission
// scopes is rejected with invalid_grant.
func (h *cibaGrantHandler) resolveIssuedAudiencesAndScopes(ctx context.Context,
	record *ciba.CIBAAuthRequest, oauthApp *providers.OAuthClient, scopeStr, ouID string,
) ([]string, []string, *model.ErrorResponse) {
	oidcScopes, permissionScopes := oauth2utils.SeparateOIDCAndNonOIDCScopes(scopeStr, oauthApp.ScopeClaims)

	var audiences []string
	var targetRS *providers.ResourceServer
	if len(record.Resources) == 0 {
		if len(permissionScopes) > 0 {
			return nil, nil, &model.ErrorResponse{
				Error:            constants.ErrorInvalidGrant,
				ErrorDescription: "The authentication request is not bound to a resource server",
			}
		}
		audiences = []string{oauthApp.ResolveDefaultAudience(oauthApp.ClientID)}
	} else {
		resourceIdentifier := record.Resources[0]
		rs, svcErr := h.resourceService.GetResourceServerByIdentifier(ctx, resourceIdentifier)
		if svcErr != nil {
			h.logger.Error(ctx, "Failed to resolve stored CIBA resource server",
				log.String("error", svcErr.ErrorDescription.DefaultValue))
			return nil, nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to process token request",
			}
		}

		var dErr *model.ErrorResponse
		permissionScopes, dErr = resourceindicators.DownscopeToResourceServer(
			ctx, h.resourceService, rs.ID, permissionScopes)
		if dErr != nil {
			return nil, nil, dErr
		}
		targetRS = rs
		audiences = []string{resourceIdentifier}
	}

	// A reused session's AuthTime predates the authorization decision, which AuthorizedAt records;
	// records stored before AuthorizedAt existed fall back to AuthTime.
	establishedAt := record.AuthTime
	if record.AuthorizedAt.After(establishedAt) {
		establishedAt = record.AuthorizedAt
	}
	scopes, errResp := excludeRevokedScopes(ctx, h.enforcementService, revocation.RevocationIdentity{
		EstablishedAt: establishedAt,
		Criteria: []revocation.Criterion{
			{Type: revocation.CriterionTypeTokenFamily, Value: record.TokenFamilyID},
			{Type: revocation.CriterionTypeSubject, Value: record.UserID},
			{Type: revocation.CriterionTypeApplicationKey, Value: record.ClientID},
		},
	}, record.UserID, record.ClientID, ouID, audiences, oidcScopes, permissionScopes)
	if errResp != nil {
		return nil, nil, errResp
	}
	return audiences, compactPermissionScopes(scopes, oidcScopes, targetRS), nil
}
