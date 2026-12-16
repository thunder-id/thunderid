// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package token provides the service for managing OAuth 2.0 token requests.
package token

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/granthandlers"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	"github.com/thunder-id/thunderid/internal/oauth/scope"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// TokenServiceInterface defines the interface for OAuth 2.0 token processing.
type TokenServiceInterface interface {
	ProcessTokenRequest(
		ctx context.Context,
		tokenRequest *model.TokenRequest,
		oauthApp *providers.OAuthClient,
	) (*model.TokenResponse, *model.ErrorResponse)
}

// tokenService implements the TokenServiceInterface.
type tokenService struct {
	grantHandlerProvider granthandlers.GrantHandlerProviderInterface
	scopeValidator       scope.ScopeValidatorInterface
	observabilitySvc     providers.ObservabilityProvider
	dpopVerifier         dpop.VerifierInterface
	tokenEndpoint        string
	dpopRequired         bool
	bus                  eventbus.EventBusInterface
}

// newTokenService creates a new instance of tokenService.
func newTokenService(
	grantHandlerProvider granthandlers.GrantHandlerProviderInterface,
	scopeValidator scope.ScopeValidatorInterface,
	observabilitySvc providers.ObservabilityProvider,
	dpopVerifier dpop.VerifierInterface,
	tokenEndpoint string,
	dpopRequired bool,
	bus eventbus.EventBusInterface,
) TokenServiceInterface {
	return &tokenService{
		grantHandlerProvider: grantHandlerProvider,
		scopeValidator:       scopeValidator,
		observabilitySvc:     observabilitySvc,
		dpopVerifier:         dpopVerifier,
		tokenEndpoint:        tokenEndpoint,
		dpopRequired:         dpopRequired,
		bus:                  bus,
	}
}

// ProcessTokenRequest validates and processes an OAuth 2.0 token request, and publishes its audit event.
func (ts *tokenService) ProcessTokenRequest(
	ctx context.Context,
	tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient,
) (*model.TokenResponse, *model.ErrorResponse) {
	tokenResponse, accessToken, tokenError := ts.processTokenRequest(ctx, tokenRequest, oauthApp)
	publishTokenIssue(ctx, ts.bus, oauthApp, tokenRequest.GrantType, accessToken, tokenError)
	return tokenResponse, tokenError
}

// processTokenRequest validates and processes an OAuth 2.0 token request without publishing its audit
// event, and returns the issued access token with the response.
func (ts *tokenService) processTokenRequest(
	ctx context.Context,
	tokenRequest *model.TokenRequest,
	oauthApp *providers.OAuthClient,
) (*model.TokenResponse, *model.TokenDTO, *model.ErrorResponse) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TokenService"))

	startTime := time.Now().UnixMilli()
	clientID := tokenRequest.ClientID
	grantTypeStr := tokenRequest.GrantType
	scopeStr := tokenRequest.Scope

	ts.publishTokenIssuanceStartedEvent(ctx, oauthApp, clientID, grantTypeStr, scopeStr)

	// Validate grant_type presence.
	if grantTypeStr == "" {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			400, "Missing grant_type parameter", startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidRequest,
			ErrorDescription: "Missing grant_type parameter",
		}
	}

	// Validate grant_type value.
	grantType := providers.GrantType(grantTypeStr)
	if !grantType.IsValid() {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			400, "Invalid grant_type parameter", startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorUnsupportedGrantType,
			ErrorDescription: "Invalid grant_type parameter",
		}
	}

	// Look up the grant handler.
	grantHandler, handlerErr := ts.grantHandlerProvider.GetGrantHandler(grantType)
	if handlerErr != nil {
		if errors.Is(handlerErr, constants.UnSupportedGrantTypeError) {
			publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
				400, "Unsupported grant type", startTime)
			return nil, nil, &model.ErrorResponse{
				Error:            constants.ErrorUnsupportedGrantType,
				ErrorDescription: "Unsupported grant type",
			}
		}
		logger.Error(ctx, "Failed to get grant handler", log.Error(handlerErr))
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			500, "Failed to get grant handler", startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to process token request",
		}
	}

	// Validate grant type against the application.
	if !oauthApp.IsAllowedGrantType(grantType) {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			401, "Client not authorized for grant type", startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorUnauthorizedClient,
			ErrorDescription: "The client is not authorized to use this grant type",
		}
	}

	// Other grants carry no authorization details, so the parameter is refused rather than ignored.
	if tokenRequest.AuthorizationDetails != "" && !acceptsAuthorizationDetails(grantType) {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			400, "Unsupported authorization_details", startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorInvalidAuthorizationDetails,
			ErrorDescription: "authorization_details is not supported for this grant type",
		}
	}

	// Validate the token request via the grant handler.
	tokenError := grantHandler.ValidateGrant(ctx, tokenRequest, oauthApp)
	if tokenError != nil && tokenError.Error != "" {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			400, tokenError.ErrorDescription, startTime)
		return nil, nil, tokenError
	}

	// Validate and filter scopes.
	validScopes, scopeError := ts.scopeValidator.ValidateScopes(ctx, tokenRequest.Scope, oauthApp.ClientID)
	if scopeError != nil {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			400, scopeError.ErrorDescription, startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            scopeError.Error,
			ErrorDescription: scopeError.ErrorDescription,
		}
	}
	tokenRequest.Scope = validScopes

	dpopErr := ts.verifyDPoPProof(&ctx, oauthApp)
	if dpopErr != nil {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			400, dpopErr.ErrorDescription, startTime)
		return nil, nil, dpopErr
	}

	// Delegate to the grant handler for token generation.
	ctx = tokenservice.WithIssuanceDecisions(ctx)
	tokenRespDTO, tokenError := grantHandler.HandleGrant(ctx, tokenRequest, oauthApp)
	if tokenError != nil {
		ts.publishGrantError(ctx, oauthApp, clientID, grantTypeStr, scopeStr, tokenError, startTime)
		return nil, nil, tokenError
	}
	if tokenRespDTO == nil {
		publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
			500, "Grant handler returned empty response", startTime)
		return nil, nil, &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Failed to process token request",
		}
	}

	// Issue refresh token if applicable.
	if (grantType.IssuesRefreshToken() || tokenRespDTO.IssuesRefreshToken) &&
		oauthApp.IsAllowedGrantType(providers.GrantTypeRefreshToken) {
		logger.Debug(ctx, "Issuing refresh token for the token request",
			log.String("clientID", clientID), log.String("grant_type", grantTypeStr))

		refreshGrantHandler, handlerErr := ts.grantHandlerProvider.GetGrantHandler(providers.GrantTypeRefreshToken)
		if handlerErr != nil {
			logger.Error(ctx, "Failed to get refresh grant handler", log.Error(handlerErr))
			publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
				500, "Failed to get refresh grant handler", startTime)
			return nil, nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to process token request",
			}
		}
		refreshGrantHandlerTyped, ok := refreshGrantHandler.(granthandlers.RefreshTokenGrantHandlerInterface)
		if !ok {
			logger.Error(ctx, "Failed to cast refresh grant handler",
				log.String("clientID", clientID), log.String("grant_type", grantTypeStr))
			publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantTypeStr, scopeStr,
				500, "Internal Server Error", startTime)
			return nil, nil, &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to process token request",
			}
		}

		refreshAudiences := tokenRespDTO.AccessToken.Audiences
		if len(tokenRespDTO.AccessToken.OriginalAudiences) > 0 {
			refreshAudiences = tokenRespDTO.AccessToken.OriginalAudiences
		}
		refreshTokenError := refreshGrantHandlerTyped.IssueRefreshToken(
			ctx,
			tokenRespDTO, oauthApp,
			tokenRespDTO.AccessToken.Subject, refreshAudiences,
			grantTypeStr, tokenRespDTO.AccessToken.Scopes, tokenRespDTO.AccessToken.ClaimsRequest,
			tokenRespDTO.AccessToken.ClaimsLocales, tokenRespDTO.AccessToken.AttributeCacheID,
			tokenRespDTO.AccessToken.TokenFamilyID,
			0,
		)
		if refreshTokenError != nil && refreshTokenError.Error != "" {
			ts.publishGrantError(ctx, oauthApp, clientID, grantTypeStr, scopeStr, refreshTokenError, startTime)
			return nil, nil, refreshTokenError
		}
	}

	// Build token response.
	scopes := strings.Join(tokenRespDTO.AccessToken.Scopes, " ")
	tokenResponse := &model.TokenResponse{
		AccessToken:          tokenRespDTO.AccessToken.Token,
		TokenType:            tokenRespDTO.AccessToken.TokenType,
		ExpiresIn:            tokenRespDTO.AccessToken.ExpiresIn,
		RefreshToken:         tokenRespDTO.RefreshToken.Token,
		Scope:                scopes,
		IDToken:              tokenRespDTO.IDToken.Token,
		AuthorizationDetails: tokenRespDTO.AccessToken.AuthorizationDetails,
		DeviceSecret:         tokenRespDTO.DeviceSecret.Token,
	}

	// For token exchange, determine the issued_token_type from the request.
	if grantType == providers.GrantTypeTokenExchange {
		requestedTokenType := tokenRequest.RequestedTokenType
		switch {
		case requestedTokenType == string(constants.TokenTypeIdentifierIDJAG):
			tokenResponse.IssuedTokenType = string(constants.TokenTypeIdentifierIDJAG)
		case requestedTokenType == "" || requestedTokenType == string(constants.TokenTypeIdentifierAccessToken):
			tokenResponse.IssuedTokenType = string(constants.TokenTypeIdentifierAccessToken)
		default:
			tokenResponse.IssuedTokenType = string(constants.TokenTypeIdentifierJWT)
		}
	}

	logger.Debug(ctx, "Token generated successfully",
		log.String("clientID", clientID), log.String("grant_type", grantTypeStr))

	ts.publishTokenIssuedEvent(ctx, oauthApp, tokenRespDTO, clientID, grantTypeStr, scopes, startTime)

	return tokenResponse, &tokenRespDTO.AccessToken, nil
}

// verifyDPoPProof validates the DPoP proof when present and stores the resulting jkt
// in ctx for downstream grant handlers. A missing proof is rejected when the client
// requires dpop-bound access tokens or oauth.dpop.required is true.
func (ts *tokenService) verifyDPoPProof(ctx *context.Context, oauthApp *providers.OAuthClient) *model.ErrorResponse {
	proof := dpop.GetProof(*ctx)
	if proof == "" {
		if (oauthApp != nil && oauthApp.DPoPBoundAccessTokens) || ts.dpopRequired {
			return &model.ErrorResponse{
				Error:            constants.ErrorInvalidDPoPProof,
				ErrorDescription: "DPoP proof is required for this client",
			}
		}
		return nil
	}
	if ts.dpopVerifier == nil {
		return &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "DPoP verifier not configured",
		}
	}
	result, err := ts.dpopVerifier.Verify(*ctx, dpop.VerifyParams{
		Proof: proof,
		HTM:   "POST",
		HTU:   ts.expectedHTU(*ctx),
		// The handler answers a nonce challenge with the DPoP-Nonce header.
		RequireNonce: true,
	})
	if err != nil {
		if errors.Is(err, dpop.ErrUseNonce) {
			return ts.nonceChallenge(*ctx)
		}
		log.GetLogger().Debug(*ctx, "DPoP proof verification failed", log.Error(err))
		return &model.ErrorResponse{
			Error:            constants.ErrorInvalidDPoPProof,
			ErrorDescription: "Invalid DPoP proof",
		}
	}
	*ctx = dpop.WithJkt(*ctx, result.JKT)
	return nil
}

// nonceChallenge asks the client to repeat its request with a fresh DPoP nonce (RFC 9449 section 8).
func (ts *tokenService) nonceChallenge(ctx context.Context) *model.ErrorResponse {
	nonce, err := ts.dpopVerifier.IssueNonce(ctx)
	if err != nil {
		log.GetLogger().Error(ctx, "Failed to issue a DPoP nonce", log.Error(err))
		return &model.ErrorResponse{
			Error:            constants.ErrorServerError,
			ErrorDescription: "Something went wrong",
		}
	}
	return &model.ErrorResponse{
		Error:            constants.ErrorUseDPoPNonce,
		ErrorDescription: "Authorization server requires nonce in DPoP proof",
		DPoPNonce:        nonce,
	}
}

// expectedHTU is the URI a proof presented at this endpoint has to be bound to.
//
// The path comes from the request, because one handler serves both the bare and the
// organization-unit-scoped endpoint and a proof is bound to the URI it was sent to (RFC 9449
// section 4.3). The scheme and host stay those of the configured endpoint: reading them off the
// request would trust a Host header the attacker who writes the proof can also set.
func (ts *tokenService) expectedHTU(ctx context.Context) string {
	path := dpop.GetRequestPath(ctx)
	if path == "" {
		return ts.tokenEndpoint
	}
	endpoint, err := url.Parse(ts.tokenEndpoint)
	if err != nil {
		return ts.tokenEndpoint
	}
	// A proxy strips any published path prefix before the mux sees the request, so put it back or
	// every proof would be compared against a URI the client never called.
	prefix, found := strings.CutSuffix(endpoint.EscapedPath(), constants.OAuth2TokenEndpoint)
	if !found {
		return ts.tokenEndpoint
	}
	// Parsed rather than assigned: Path holds the decoded form and RawPath the escaped one, so
	// assigning an escaped string to Path alone would escape its percent signs a second time.
	requested, err := url.Parse(prefix + path)
	if err != nil {
		return ts.tokenEndpoint
	}
	endpoint.Path = requested.Path
	endpoint.RawPath = requested.RawPath
	return endpoint.String()
}

// publishTokenIssuanceStartedEvent publishes an event indicating that token issuance has started.
func (ts *tokenService) publishTokenIssuanceStartedEvent(
	ctx context.Context, oauthApp *providers.OAuthClient, clientID, grantType, scope string,
) {
	if ts.observabilitySvc == nil || !ts.observabilitySvc.IsEnabled() {
		return
	}

	evt := event.NewEvent(
		sysContext.GetTraceID(ctx),
		string(event.EventTypeTokenIssuanceStarted),
		event.ComponentAuthHandler,
	).
		WithStatus(providers.StatusInProgress).
		WithData(event.DataKey.ClientID, clientID).
		WithData(event.DataKey.GrantType, grantType).
		WithData(event.DataKey.Scope, scope).
		WithData(event.DataKey.CorrelationID, sysContext.GetTraceID(ctx))
	addAccessingOUData(ctx, evt)
	addActorData(evt, oauthApp)

	ts.observabilitySvc.PublishEvent(ctx, evt)
}

func (ts *tokenService) publishTokenIssuedEvent(
	ctx context.Context, oauthApp *providers.OAuthClient, tokenRespDTO *model.TokenResponseDTO,
	clientID, grantType, scope string, startTime int64,
) {
	if ts.observabilitySvc == nil || !ts.observabilitySvc.IsEnabled() {
		return
	}

	duration := time.Now().UnixMilli() - startTime

	// A grant carries a correlation identifier only when it originated in a login flow (via the
	// authorization code). Grants issued in a single request correlate on their own trace id.
	correlationID := tokenRespDTO.CorrelationID
	if correlationID == "" {
		correlationID = sysContext.GetTraceID(ctx)
	}

	evt := event.NewEvent(
		sysContext.GetTraceID(ctx),
		string(event.EventTypeTokenIssued),
		event.ComponentAuthHandler,
	).
		WithStatus(providers.StatusSuccess).
		WithData(event.DataKey.ClientID, clientID).
		WithData(event.DataKey.GrantType, grantType).
		WithData(event.DataKey.Scope, scope).
		WithData(event.DataKey.CorrelationID, correlationID).
		WithData(event.DataKey.DurationMs, fmt.Sprintf("%d", duration))
	addAccessingOUData(ctx, evt)
	addActorData(evt, oauthApp)
	addSubjectData(evt, &tokenRespDTO.AccessToken)

	ts.observabilitySvc.PublishEvent(ctx, evt)
}

// publishGrantError publishes a failed issuance for an error a grant handler returns, as a server error
// when the handler reports one, and hides a server error's description from the client. An error
// without a code publishes nothing.
func (ts *tokenService) publishGrantError(ctx context.Context, oauthApp *providers.OAuthClient,
	clientID, grantType, scope string, errResp *model.ErrorResponse, startTime int64) {
	if errResp.Error == "" {
		return
	}
	code := 400
	if errResp.Error == constants.ErrorServerError {
		code = 500
	}
	publishTokenIssuanceFailedEvent(ts.observabilitySvc, ctx, oauthApp, clientID, grantType, scope,
		code, errResp.ErrorDescription, startTime)
	if errResp.Error == constants.ErrorServerError {
		errResp.ErrorDescription = "Failed to process token request"
	}
}

// publishTokenIssuanceFailedEvent is a package-level helper shared by tokenService and tokenHandler.
// oauthApp is nil when the request failed before the client was resolved.
func publishTokenIssuanceFailedEvent(
	svc providers.ObservabilityProvider,
	ctx context.Context, oauthApp *providers.OAuthClient,
	clientID, grantType, scope string, statusCode int, message string, startTime int64,
) {
	if svc == nil || !svc.IsEnabled() {
		return
	}

	duration := time.Now().UnixMilli() - startTime

	errorType := "client_error"
	if statusCode >= 500 {
		errorType = "server_error"
	}

	evt := event.NewEvent(
		sysContext.GetTraceID(ctx),
		string(event.EventTypeTokenIssuanceFailed),
		event.ComponentAuthHandler,
	).
		WithStatus(providers.StatusFailure).
		WithData(event.DataKey.ClientID, clientID).
		WithData(event.DataKey.GrantType, grantType).
		WithData(event.DataKey.Scope, scope).
		WithData(event.DataKey.Error, map[string]interface{}{
			"code":    fmt.Sprintf("%d", statusCode),
			"type":    errorType,
			"message": message,
		}).
		WithData(event.DataKey.CorrelationID, sysContext.GetTraceID(ctx)).
		WithData(event.DataKey.DurationMs, fmt.Sprintf("%d", duration))
	addAccessingOUData(ctx, evt)
	addActorData(evt, oauthApp)

	svc.PublishEvent(ctx, evt)
}

// publishTokenIssue publishes the audit event of a token request by oauthApp that ended with tokenError,
// or issued accessToken. The actor is the client, set explicitly because the token endpoint runs without
// a user, and the subject is the user the token was issued for. The grant type is recorded only when the
// server knows it, so no text the caller chose reaches the event. The answers a polling client gets
// while a CIBA or device grant is still pending are not outcomes, so they publish nothing.
func publishTokenIssue(ctx context.Context, bus eventbus.EventBusInterface, oauthApp *providers.OAuthClient,
	grantType string, accessToken *model.TokenDTO, tokenError *model.ErrorResponse) {
	outcome := audit.OutcomeSucceeded
	if tokenError != nil {
		if tokenError.Error == constants.ErrorAuthorizationPending || tokenError.Error == constants.ErrorSlowDown {
			return
		}
		outcome = oauth2utils.AuditOutcome(tokenError.Error)
	}
	payload := audit.NewPayload(ctx, audit.Ref{Type: audit.TargetTypeToken}, audit.ActionIssue, outcome).
		WithActor(oauth2utils.AuditClientActor(oauthApp))
	if accessToken != nil && accessToken.SubjectID != "" &&
		accessToken.SubjectCategory == string(providers.EntityCategoryUser) {
		payload = payload.WithSubject(audit.Ref{Type: audit.TargetTypeUser, ID: accessToken.SubjectID})
	}
	if providers.GrantType(grantType).IsValid() {
		payload = payload.WithDetails(map[string]string{audit.DetailGrantType: grantType})
	}
	eventbus.TryPublish(ctx, bus, eventbus.NewEvent(ctx, audit.EventTokenIssue).With(payload))
}

// addAccessingOUData stamps the organization unit a token was requested for. It matters most on a
// refusal, which deliberately names none, so the event is where an operator finds out which one a
// request was about. The key's presence means the /ou/{ouId} form was used.
func addAccessingOUData(ctx context.Context, evt *providers.Event) {
	if ouID := sysContext.GetAccessingOUID(ctx); ouID != "" {
		evt.WithData(event.DataKey.AccessingOUID, ouID)
	}
}

// addActorData stamps the acting principal onto a token issuance event: the entity category of the
// principal that authenticated as the client (agent or app) and its resource ID, which
// cross-references the app_id reported by flow events for the same principal. A nil client leaves
// the event unchanged.
func addActorData(evt *providers.Event, oauthApp *providers.OAuthClient) {
	if oauthApp == nil {
		return
	}
	if actorType := event.PrincipalType(string(oauthApp.EntityCategory)); actorType != "" {
		evt.WithData(event.DataKey.ActorType, actorType)
	}
	if oauthApp.ID != "" {
		evt.WithData(event.DataKey.EntityID, oauthApp.ID)
	}
}

// addSubjectData stamps the issued token's subject and its delegation relationship onto an event, so
// an agent acting for a user is observable as the actor against that user's subject (RFC 8693). The
// subject is reported as its entity resource ID, resolved while the token is built: the token's own
// sub claim is configurable per application through SubjectAttribute and may be a directly
// identifying attribute, which does not belong in the observability sinks. The actor is resolved
// under the same rule and omitted when it names no entity, so a delegated issuance whose actor
// cannot be identified is still reported as delegated, just without an act_sub.
func addSubjectData(evt *providers.Event, accessToken *model.TokenDTO) {
	if accessToken == nil {
		return
	}
	if accessToken.SubjectID != "" {
		evt.WithData(event.DataKey.Subject, accessToken.SubjectID)
		if subjectType := event.PrincipalType(accessToken.SubjectCategory); subjectType != "" {
			evt.WithData(event.DataKey.SubjectType, subjectType)
		}
	}
	evt.WithData(event.DataKey.IsDelegated, accessToken.Delegated)
	if accessToken.ActorSub != "" {
		evt.WithData(event.DataKey.ActorSub, accessToken.ActorSub)
	}
}

// acceptsAuthorizationDetails reports whether the grant type accepts authorization_details.
func acceptsAuthorizationDetails(grantType providers.GrantType) bool {
	return grantType == providers.GrantTypeClientCredentials || grantType == providers.GrantTypeAuthorizationCode ||
		grantType == providers.GrantTypeRefreshToken || grantType == providers.GrantTypeCIBA
}
