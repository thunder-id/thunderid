// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package flowexec provides the FlowExecService interface and its implementation.
package flowexec

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"strconv"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/actorprovider"
	appmodel "github.com/thunder-id/thunderid/internal/application/model"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/graphbuilder"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/internal/system/security"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// flowVisibilityProvider tells whether an organization unit owns a flow or was shared it.
type flowVisibilityProvider interface {
	IsFlowVisible(ctx context.Context, flowID, ouID string) (bool, *tidcommon.ServiceError)
}

// sessionLifetime says how long an SSO session started now lasts. The session service implements it.
type sessionLifetime interface {
	AbsoluteTimeout(ctx context.Context) time.Duration
}

// flowExecService is the implementation of FlowExecServiceInterface
type flowExecService struct {
	flowEngine          flowEngineInterface
	flowProvider        providers.FlowProvider
	graphBuilder        graphbuilder.GraphBuilderInterface
	flowStore           flowStoreInterface
	actorProvider       providers.ActorProvider
	ouProvider          providers.OrganizationUnitProvider
	observabilitySvc    providers.ObservabilityProvider
	transactioner       providers.Transactioner
	cryptoSvc           providers.RuntimeCryptoProvider
	attestationVerifier providers.AttestationProvider
	jwtService          jwt.JWTServiceInterface
	serverConfigSvc     flowconfig.ServerConfigReader
	governance          providers.IdentityGovernanceProvider
	flowVisibility      flowVisibilityProvider
	permissionProvider  providers.PermissionProvider
	cfg                 flowconfig.Config
	// sessions says how long a handle returned in the response body stays usable. It is nil where
	// the deployment keeps no SSO sessions.
	sessions sessionLifetime
}

// newFlowExecService creates a new instance of flowExecService with the provided dependencies.
func newFlowExecService(flowProvider providers.FlowProvider,
	flowStore flowStoreInterface, flowEngine flowEngineInterface,
	actorProvider providers.ActorProvider,
	ouProvider providers.OrganizationUnitProvider,
	observabilitySvc providers.ObservabilityProvider,
	transactioner providers.Transactioner,
	cryptoSvc providers.RuntimeCryptoProvider,
	attestationVerifier providers.AttestationProvider,
	graphBuilder graphbuilder.GraphBuilderInterface,
	jwtService jwt.JWTServiceInterface,
	serverConfigSvc flowconfig.ServerConfigReader,
	governance providers.IdentityGovernanceProvider,
	flowVisibility flowVisibilityProvider,
	permissionProvider providers.PermissionProvider,
	cfg flowconfig.Config,
	sessions sessionLifetime) *flowExecService {
	return &flowExecService{
		flowProvider:        flowProvider,
		flowStore:           flowStore,
		flowEngine:          flowEngine,
		actorProvider:       actorProvider,
		ouProvider:          ouProvider,
		observabilitySvc:    observabilitySvc,
		transactioner:       transactioner,
		cryptoSvc:           cryptoSvc,
		attestationVerifier: attestationVerifier,
		graphBuilder:        graphBuilder,
		jwtService:          jwtService,
		serverConfigSvc:     serverConfigSvc,
		governance:          governance,
		flowVisibility:      flowVisibility,
		permissionProvider:  permissionProvider,
		cfg:                 cfg,
		sessions:            sessions,
	}
}

// Execute executes a flow with the given data
func (s *flowExecService) Execute(ctx context.Context,
	appID, executionID, flowType, handle string, verbose bool,
	action string, inputs map[string]string, challengeToken, flowSecret, attestationToken string,
	sessionData []SessionData) (*FlowStep, *tidcommon.ServiceError) {
	return s.execute(ctx, "", appID, executionID, flowType, handle, verbose, action, inputs,
		challengeToken, flowSecret, attestationToken, sessionData)
}

// ExecuteByID starts or continues an administrator-selected flow by its immutable flow ID.
func (s *flowExecService) ExecuteByID(ctx context.Context, flowID, executionID string, verbose bool,
	action string, inputs map[string]string, challengeToken string, sessionData []SessionData) (
	*FlowStep, *tidcommon.ServiceError) {
	return s.execute(ctx, flowID, "", executionID, "", "", verbose, action, inputs, challengeToken, "", "",
		sessionData)
}

func (s *flowExecService) execute(ctx context.Context, flowID, appID, executionID, flowType, handle string,
	verbose bool, action string, inputs map[string]string, challengeToken, flowSecret, attestationToken string,
	sessionData []SessionData) (*FlowStep, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))

	// Get trace ID from context
	traceID := sysContext.GetTraceID(ctx)

	var engineCtx *EngineContext
	var loadErr *tidcommon.ServiceError

	if isNewFlow(executionID) {
		engineCtx, loadErr = s.loadNewContext(ctx, flowID, appID, flowType, handle, verbose, action, inputs,
			flowSecret, attestationToken, logger)
		if loadErr != nil {
			// A refused organization unit is caller input any anonymous caller can send, not a failure.
			if loadErr.Code == ErrorInvalidOrganizationUnit.Code {
				logger.Debug(ctx, "Refused to start a flow for the requested organization unit",
					log.String("appID", appID))
			} else {
				logger.Error(ctx, "Failed to load new flow context",
					log.String("appID", appID),
					log.String("flowType", flowType),
					log.String("error", loadErr.Error.DefaultValue))
			}

			if s.observabilitySvc.IsEnabled() {
				evt := event.NewEvent(
					traceID,
					string(event.EventTypeFlowFailed),
					event.ComponentFlowEngine,
				).
					WithStatus(providers.StatusFailure).
					WithData(event.DataKey.EntityID, appID).
					WithData(event.DataKey.FlowType, flowType).
					// The flow never started, so there is no execution id to correlate on.
					WithData(event.DataKey.CorrelationID, traceID).
					WithData(event.DataKey.Error, processServiceErrorForEventPublish(loadErr))

				s.observabilitySvc.PublishEvent(ctx, evt)
			}
			return nil, loadErr
		}
	} else {
		engineCtx, loadErr = s.loadPrevContext(ctx, executionID, action, inputs, logger)
		if loadErr != nil {
			logger.Error(ctx, "Failed to load previous flow context",
				log.String(log.LoggerKeyExecutionID, executionID),
				log.String("error", loadErr.Error.DefaultValue))
			return nil, loadErr
		}
		setChallengeTokenInCtx(engineCtx, challengeToken)

		// Continuation re-checks the caller on every step, not only the one that started the flow. New flows
		// are checked inside loadNewContext, as soon as the flow type is known.
		authorityCtx, svcErr := s.continuationAuthority(ctx, engineCtx, logger)
		if svcErr != nil {
			return nil, svcErr
		}
		engineCtx.Context = authorityCtx
	}

	// Checked after the context loads, so a flow started before the application was suspended is
	// refused too. A flow that loads no application is not checked.
	if svcErr := s.refuseHeldApplication(ctx, engineCtx.Application.ID, logger); svcErr != nil {
		return nil, svcErr
	}

	// Set trace ID to engine context (request context is already set during context loading)
	engineCtx.TraceID = traceID

	// Resolve the inbound SSO handle for this flow from the request body or the request-scoped
	// transport inputs.
	applyInboundSSO(engineCtx, ctx, sessionData)

	flowStep, flowErr := s.flowEngine.Execute(engineCtx)

	if flowErr != nil {
		if !isNewFlow(executionID) {
			if removeErr := s.removeContext(ctx, engineCtx.ExecutionID, logger); removeErr != nil {
				logger.Error(ctx, "Failed to remove flow context after engine failure",
					log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID), log.Error(removeErr))
				return nil, &tidcommon.InternalServerError
			}
		}
		// An engine failure is reported as a 4xx/5xx, which has no flow response to carry the error
		// assertion, so return a bare step alongside the error for the handler to serialize.
		errorType := common.FlowErrorTypeServer
		if flowErr.Type == tidcommon.ClientErrorType {
			errorType = common.FlowErrorTypeClient
		}
		if assertion := s.buildErrorAssertion(ctx, engineCtx, errorType,
			flowErr.ErrorDescription.String(), logger); assertion != "" {
			return &FlowStep{ErrorAssertion: assertion,
				Data: FlowData{AdditionalData: flowErrorCallbackData(engineCtx)}}, flowErr
		}
		return nil, flowErr
	}

	// Return the SSO session this step started or ended in the response body too.
	s.applyOutboundSSO(ctx, &flowStep)

	// Surface the OAuth callback type (grant type) from runtime data onto the terminal response so the
	// Gate/SDK routes the completion or failure to the correct callback handler (e.g. CIBA).
	// TODO: Remove once the OAuth callback handler can determine the grant type without runtime data.
	if flowStep.Status == providers.FlowStatusComplete || flowStep.Status == providers.FlowStatusError {
		if callbackType := common.RuntimeDataOrShared(engineCtx.RuntimeData,
			engineCtx.sharedRuntimeData, common.RuntimeKeyCallbackType); callbackType != "" {
			if flowStep.Data.AdditionalData == nil {
				flowStep.Data.AdditionalData = make(map[string]string)
			}
			flowStep.Data.AdditionalData[common.DataCallbackType] = callbackType
			flowStep.Data.AdditionalData[oauth2const.AuthID] = common.RuntimeDataOrShared(
				engineCtx.RuntimeData, engineCtx.sharedRuntimeData, common.RuntimeKeyAuthorizationRequestID)
		}
	}

	// Build a signed error assertion for an in-band flow failure so the OAuth callback can verify and
	// propagate it to the waiting authorization request.
	if flowStep.Status == providers.FlowStatusError {
		description := ""
		if flowStep.Error != nil {
			description = flowStep.Error.ErrorDescription.String()
		}
		flowStep.ErrorAssertion = s.buildErrorAssertion(ctx, engineCtx,
			common.FlowErrorTypeEndUser, description, logger)
	}

	if isComplete(flowStep) {
		if !isNewFlow(executionID) {
			if removeErr := s.removeContext(ctx, engineCtx.ExecutionID, logger); removeErr != nil {
				logger.Error(ctx, "Failed to remove flow context after completion",
					log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID), log.Error(removeErr))
				return nil, &tidcommon.InternalServerError
			}
		}
	} else {
		if isNewFlow(executionID) {
			if storeErr := s.storeContext(ctx, engineCtx, 0, logger); storeErr != nil {
				logger.Error(ctx, "Failed to store initial flow context",
					log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID), log.Error(storeErr))
				return nil, &tidcommon.InternalServerError
			}
		} else {
			if updateErr := s.updateContext(ctx, engineCtx, &flowStep, logger); updateErr != nil {
				logger.Error(ctx, "Failed to update flow context",
					log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID), log.Error(updateErr))
				return nil, &tidcommon.InternalServerError
			}
		}
		if flowStep.Status == providers.FlowStatusIncomplete {
			flowStep.ExpiresAt = engineCtx.expiresAt
		}
	}

	return &flowStep, nil
}

// flowErrorCallbackData returns the callback metadata needed to report a signed flow failure.
func flowErrorCallbackData(engineCtx *EngineContext) map[string]string {
	if engineCtx == nil {
		return nil
	}

	callbackType := common.RuntimeDataOrShared(engineCtx.RuntimeData, engineCtx.sharedRuntimeData,
		common.RuntimeKeyCallbackType)
	authID := common.RuntimeDataOrShared(engineCtx.RuntimeData, engineCtx.sharedRuntimeData,
		common.RuntimeKeyAuthorizationRequestID)
	if callbackType == "" || authID == "" {
		return nil
	}

	return map[string]string{
		common.DataCallbackType: callbackType,
		oauth2const.AuthID:      authID,
	}
}

// buildErrorAssertion signs an assertion binding the flow error type and description to the OAuth
// authorization request
func (s *flowExecService) buildErrorAssertion(ctx context.Context, engineCtx *EngineContext,
	errorType, description string, logger *log.Logger) string {
	authReqID := common.RuntimeDataOrShared(engineCtx.RuntimeData, engineCtx.sharedRuntimeData,
		common.RuntimeKeyAuthorizationRequestID)
	if authReqID == "" {
		return ""
	}

	// Bound to the same validity as the success assertion (AuthAssertExecutor), since both are
	// consumed by the callback within the same request cycle.
	validityPeriod := int64(0)
	if engineCtx.Application.Assertion != nil {
		validityPeriod = engineCtx.Application.Assertion.ValidityPeriod
	}

	claims := map[string]interface{}{
		"aud":                              engineCtx.AppID,
		common.ClaimAuthorizationRequestID: authReqID,
		common.ClaimFlowErrorType:          errorType,
		common.ClaimFlowErrorDescription:   description,
	}
	token, _, err := s.jwtService.GenerateJWT(ctx, "", "", validityPeriod, claims, jwt.TokenTypeJWT, "")
	if err != nil {
		logger.Error(ctx, "Failed to build flow error assertion",
			log.String("error", err.Error.DefaultValue))
		return ""
	}
	return token
}

// validateFlowCaller requires a caller who presented a token holding a system permission. It is the floor a
// flow that acts for its caller checks on every step a caller sends with a token.
//
// The check is positive: /flow/execute is a public path, so a request without a valid token reaches the
// service as a runtime caller, and the API permission table lets any authenticated caller through.
func (s *flowExecService) validateFlowCaller(ctx context.Context) *tidcommon.ServiceError {
	if security.IsRuntimeContext(ctx) || security.GetSubject(ctx) == "" {
		return &ErrorFlowAuthenticationRequired
	}
	if !security.HasAnySystemPermission(security.GetPermissions(ctx)) {
		return &ErrorAdministrationPermissionRequired
	}
	return nil
}

// startAuthority returns the context a new flow of flowType runs with: the server's authority, keeping any
// subject attached for audit, or the caller's own once the caller clears the floor.
func (s *flowExecService) startAuthority(ctx context.Context, flowType providers.FlowType) (
	context.Context, *tidcommon.ServiceError) {
	if !actsForCaller(flowType) {
		return security.WithRuntimeContext(ctx), nil
	}
	if svcErr := s.validateFlowCaller(ctx); svcErr != nil {
		return nil, svcErr
	}
	return ctx, nil
}

// continuationAuthority returns the context a continued flow runs with. A flow that records its authority runs
// as the caller when the caller who started it sends the step with their token. A step sent without a token runs
// with the recorded authority, as that caller with the permissions they still hold, except in an administration
// flow, whose every step that caller sends. An invitation flow runs each step with the request's own context.
func (s *flowExecService) continuationAuthority(ctx context.Context, engineCtx *EngineContext,
	logger *log.Logger) (context.Context, *tidcommon.ServiceError) {
	flowType := engineCtx.rootFlowType()
	if !actsForCaller(flowType) {
		return security.WithRuntimeContext(ctx), nil
	}
	if !recordsAuthority(flowType) {
		return ctx, nil
	}
	authority := engineCtx.authority
	if authority == nil || authority.Subject == "" {
		return nil, &ErrorFlowRestartRequired
	}

	if subject := security.GetSubject(ctx); !security.IsRuntimeContext(ctx) && subject != "" {
		if subject != authority.Subject {
			return nil, &ErrorFlowStartedByAnotherCaller
		}
		if svcErr := s.validateFlowCaller(ctx); svcErr != nil {
			return nil, svcErr
		}
		return ctx, nil
	}

	if flowType == providers.FlowTypeAdministration || s.permissionProvider == nil {
		return nil, &ErrorFlowAuthenticationRequired
	}
	return s.recordedAuthority(ctx, authority, engineCtx.ExecutionID, logger)
}

// recordedAuthority returns ctx acting as a recorded caller, with the permissions that caller still holds. A
// caller who holds no administration permission now, or is suspended, is refused.
func (s *flowExecService) recordedAuthority(ctx context.Context, authority *flowAuthority, executionID string,
	logger *log.Logger) (context.Context, *tidcommon.ServiceError) {
	current, err := s.permissionProvider.GetEntityPermissions(ctx, authority.Subject)
	if err != nil {
		logger.Error(ctx, "Failed to resolve the permissions of the caller who started the flow",
			log.String(log.LoggerKeyExecutionID, executionID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	held := security.HeldPermissions(authority.Permissions, current)
	if !security.HasAnySystemPermission(held) {
		return nil, &ErrorAdministrationPermissionRequired
	}
	// A suspended caller's tokens are revoked; the authority recorded for them goes the same way.
	if s.governance != nil {
		decision, svcErr := s.governance.EvaluateAccess(ctx, authority.Subject, providers.AccessPlaneSession, "")
		if svcErr != nil {
			return nil, &tidcommon.InternalServerError
		}
		if !decision.Admitted {
			return nil, &ErrorAdministrationPermissionRequired
		}
	}
	return security.WithRecordedCaller(ctx, authority.Subject, authority.OUID, held), nil
}

// validateFlowSharedWithCaller requires the organization unit of the caller's token to own the flow or have it
// shared. Without a way to tell, the flow is refused. A caller holding the root system permission reaches every
// organization unit, as in the authorization service, so it is not confined to its token's.
func (s *flowExecService) validateFlowSharedWithCaller(ctx context.Context, flowID string) *tidcommon.ServiceError {
	if security.HasSystemPermission(security.GetPermissions(ctx)) {
		return nil
	}
	if s.flowVisibility == nil {
		return &ErrorFlowNotSharedWithOU
	}
	visible, svcErr := s.flowVisibility.IsFlowVisible(ctx, flowID, security.GetOUID(ctx))
	if svcErr != nil && svcErr.Type == tidcommon.ServerErrorType {
		return svcErr
	}
	// A client error, such as the token's OU no longer existing, refuses the flow like one not shared.
	if svcErr != nil || !visible {
		return &ErrorFlowNotSharedWithOU
	}
	return nil
}

// validateInvitationCaller requires the caller's token to name the organization unit an invitation flow acts for.
func validateInvitationCaller(ctx context.Context) *tidcommon.ServiceError {
	if security.GetOUID(ctx) == "" {
		return &ErrorInvitationOUMissing
	}
	return nil
}

// validateSelfFlowCaller gates the start of a self flow on a bearer access token this
// deployment issued, with a subject. A runtime context is not refused: on this public path a user's
// token arrives as one that still carries its subject.
func (s *flowExecService) validateSelfFlowCaller(ctx context.Context) *tidcommon.ServiceError {
	if !security.IsSelfIssued(ctx) || security.GetSubject(ctx) == "" {
		return tidcommon.CustomServiceError(ErrorFlowAuthenticationRequired, tidcommon.I18nMessage{
			Key:          "error.flowexecservice.flow_access_token_required_description",
			DefaultValue: "Starting this flow requires the access token of a signed-in user",
		})
	}

	return nil
}

// applyInboundSSO selects the SSO handle carried for this flow and stashes it on the engine context
// for the SSO-Check node to consume. A handle the caller sent in the request body wins over the
// request-scoped transport inputs. It is a no-op when neither carries one.
func applyInboundSSO(engineCtx *EngineContext, ctx context.Context, sessionData []SessionData) {
	if engineCtx == nil || engineCtx.Graph == nil {
		return
	}
	// ssoFlowID resolves the flow whose session this execution operates on — the running flow for
	// login/SSO, or the login flow (SessionFlowID) for a sign-out flow — so the correct per-flow handle
	// is selected.
	flowID := ssoFlowID(engineCtx)
	if len(sessionData) > 0 {
		flowIdentifier := session.FlowIdentifier(flowID)
		for _, entry := range sessionData {
			if entry.FlowIdentifier == flowIdentifier && entry.SessionHandle != "" {
				engineCtx.SSOHandleIn = entry.SessionHandle
				return
			}
		}
	}
	inbound, ok := session.InboundFrom(ctx)
	if !ok {
		return
	}
	engineCtx.SSOHandleIn = inbound.HandleFor(flowID)
}

// applyOutboundSSO adds the SSO session this step started, reused or ended to the step, keyed by flow
// identifier, for the response body to return to a caller that holds its handles itself.
func (s *flowExecService) applyOutboundSSO(ctx context.Context, flowStep *FlowStep) {
	if flowStep.SSOHandleOut != "" && flowStep.SSOFlowID != "" {
		flowStep.SessionData = []IssuedSessionData{{
			SessionData: SessionData{
				FlowIdentifier: session.FlowIdentifier(flowStep.SSOFlowID),
				SessionHandle:  flowStep.SSOHandleOut,
			},
			ExpiresIn: s.handleExpiresIn(flowStep.SSOHandleExpiresAt, time.Now(), ssoHandleTTL(ctx, s.sessions)),
		}}
	}
	if flowStep.SSOClearFlowID != "" {
		flowStep.ClearedSessions = []string{session.FlowIdentifier(flowStep.SSOClearFlowID)}
	}
}

// handleExpiresIn returns the seconds from now a returned handle stays usable: the time its session has left
// when known, never more than the handle lifetime ttl. Rounded up, so a session started in this request
// reports the whole lifetime.
func (s *flowExecService) handleExpiresIn(expiresAt, now time.Time, ttl time.Duration) int64 {
	remaining := ttl
	if !expiresAt.IsZero() {
		remaining = min(max(expiresAt.Sub(now), 0), ttl)
	}
	return int64(math.Ceil(remaining.Seconds()))
}

// loadNewContext initializes a new flow context with the given details.
func (s *flowExecService) loadNewContext(ctx context.Context, flowID, appID, flowTypeStr, handle string,
	verbose bool, action string, inputs map[string]string, flowSecret, attestationToken string,
	logger *log.Logger) (*EngineContext, *tidcommon.ServiceError) {
	var flowType providers.FlowType
	var resolvedFlow *providers.CompleteFlowDefinition
	if flowID == "" {
		var err *tidcommon.ServiceError
		flowType, err = validateFlowType(flowTypeStr)
		if err != nil {
			return nil, err
		}
	} else {
		// Initiating by flow ID requires a caller who clears the floor, checked before the flow is resolved.
		// Checking the flow type first would let a caller on this public path distinguish a missing flow from
		// an existing one, and one flow type from another, purely from the error it gets back.
		if svcErr := s.validateFlowCaller(ctx); svcErr != nil {
			return nil, svcErr
		}
		// The flow is resolved as the server, since what authorizes it depends on its type.
		flow, svcErr := s.flowProvider.GetFlow(security.WithRuntimeContext(ctx), flowID)
		if svcErr != nil {
			return nil, svcErr
		}
		// Only administration and invitation flows start by ID: the entry point must not become a
		// way to start an authentication, registration, recovery or sign-out flow directly, bypassing
		// the application binding and initiation guards those types require. Both start in the unit the
		// caller's token names, which must own the flow or have been shared it; an administration flow is
		// also gated below.
		switch flow.FlowType {
		case providers.FlowTypeAdministration:
			if svcErr := s.validateFlowSharedWithCaller(ctx, flow.ID); svcErr != nil {
				return nil, svcErr
			}
		case providers.FlowTypeInvitation:
			if svcErr := validateInvitationCaller(ctx); svcErr != nil {
				return nil, svcErr
			}
			if svcErr := s.validateFlowSharedWithCaller(ctx, flow.ID); svcErr != nil {
				return nil, svcErr
			}
		default:
			return nil, &ErrorFlowIDExecutionNotPermitted
		}
		flowType = flow.FlowType
		resolvedFlow = flow
	}

	// Decided before any further resolution so a caller who does not clear the floor cannot drive
	// application lookups or context creation.
	ctx, svcErr := s.startAuthority(ctx, flowType)
	if svcErr != nil {
		return nil, svcErr
	}

	// A self flow is named by its handle, runs for no application and binds the caller. An
	// administrator-initiated flow is named the same way and binds the user the administrator names.
	var boundSubject string
	switch flowType {
	case providers.FlowTypeSelf:
		resolvedFlow, boundSubject, svcErr = s.resolveSelfFlow(ctx, handle)
		if svcErr != nil {
			return nil, svcErr
		}

		flowID, appID = resolvedFlow.ID, ""
	case providers.FlowTypeAdminInitiated:
		resolvedFlow, svcErr = s.resolveFlowByHandle(ctx, handle, flowType)
		if svcErr != nil {
			return nil, svcErr
		}
		if svcErr := s.validateFlowSharedWithCaller(ctx, resolvedFlow.ID); svcErr != nil {
			return nil, svcErr
		}

		flowID, appID, boundSubject = resolvedFlow.ID, "", inputs[adminInitiatedSubjectInput]
	}

	if svcErr := s.checkDirectFlowInitiationAllowed(
		ctx, appID, flowType, flowSecret, attestationToken, logger); svcErr != nil {
		return nil, svcErr
	}

	engineCtx, err := s.initContext(ctx, flowID, appID, flowType, resolvedFlow, nil, verbose, logger)
	if err != nil {
		return nil, err
	}
	engineCtx.boundSubject = boundSubject

	prepareContext(engineCtx, action, inputs)
	if maxAge, ok := requestedMaxAge(ctx); ok && flowType == providers.FlowTypeAuthentication {
		// The same key the authorize endpoint sets for max_age, so a session older than this is not reused.
		engineCtx.mergeRuntimeData(map[string]string{common.RuntimeKeyMaxAge: strconv.FormatInt(maxAge, 10)})
	}
	if flowType == providers.FlowTypeInvitation {
		// The flow acts for the caller's own unit and remembers who started it; an input cannot change either.
		engineCtx.RuntimeData[common.RuntimeKeyOUID] = security.GetOUID(ctx)
		engineCtx.RuntimeData[common.RuntimeKeyInviter] = security.GetSubject(ctx)
	}
	return engineCtx, nil
}

// resolveSelfFlow checks the caller before the handle is resolved, so an unauthenticated caller
// cannot learn which handles exist, and returns the self flow the handle names and the caller
// it runs for.
func (s *flowExecService) resolveSelfFlow(ctx context.Context, handle string) (
	*providers.CompleteFlowDefinition, string, *tidcommon.ServiceError) {
	if svcErr := s.validateSelfFlowCaller(ctx); svcErr != nil {
		return nil, "", svcErr
	}

	flow, svcErr := s.resolveFlowByHandle(ctx, handle, providers.FlowTypeSelf)
	if svcErr != nil {
		return nil, "", svcErr
	}

	return flow, security.GetSubject(ctx), nil
}

// resolveFlowByHandle returns the flow of the type that the handle names. The caller is checked before.
func (s *flowExecService) resolveFlowByHandle(ctx context.Context, handle string, flowType providers.FlowType) (
	*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if handle == "" {
		return nil, &ErrorFlowHandleRequired
	}

	flow, svcErr := s.flowProvider.GetFlowByHandle(security.WithRuntimeContext(ctx), handle, flowType)
	if svcErr != nil {
		// A provider's client error means no flow of the type has the handle.
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, &ErrorFlowHandleNotFound
		}

		return nil, svcErr
	}

	return flow, nil
}

// checkDirectFlowInitiationAllowed governs which applications may initiate an authentication or
// sign-out flow directly over HTTP, based on how the application is classified:
//   - NotPermitted — the application signs users in through a redirect-based protocol component
//     (currently OAuth 2.0 authorization_code apps) and must have its flows initiated by that
//     component, or it has no use for a direct flow (browser and m2m apps, and OAuth clients without
//     the token-exchange grant, which cannot redeem a flow assertion).
//   - FlowSecret — a backend / server-side application with the token-exchange grant (including
//     embedded apps with no protocol profile) that must authenticate at flow initiation by
//     presenting its Flow Secret.
//   - Attestation — a mobile application that authenticates at flow initiation by presenting a valid
//     platform attestation (e.g. a Google Play Integrity token) proving its binary identity.
//   - DevMode — a mobile application with attestation dev mode enabled, which may initiate a flow
//     without presenting an attestation. Disabled by default; intended for testing and trying out
//     sample/development mobile clients.
//
// Sign-out is guarded like authentication so a native caller must prove its identity before ending a
// session; a redirect-based app is pushed to the RP-initiated /oauth2/logout endpoint instead. Other
// flow types (registration, recovery, user onboarding) are not restricted. The classification is
// derived from neutral actor data resolved through the actor layer; credential verification
// (Flow Secret or attestation) is the only check that remains here.
func (s *flowExecService) checkDirectFlowInitiationAllowed(ctx context.Context, appID string,
	flowType providers.FlowType, flowSecret, attestationToken string,
	logger *log.Logger) *tidcommon.ServiceError {
	if flowType != providers.FlowTypeAuthentication && flowType != providers.FlowTypeSignOut {
		return nil
	}
	if appID == "" {
		return nil
	}

	mode, attestationCfg, svcErr := s.resolveFlowInitiationMode(ctx, appID)
	if svcErr != nil {
		if svcErr.Code == actorprovider.ErrorActorNotFound.Code {
			return &ErrorInvalidAppID
		}
		// Surface client errors (e.g. mobile attestation not configured) as-is.
		if svcErr.Type == tidcommon.ClientErrorType {
			return svcErr
		}
		logger.Error(ctx, "Failed to resolve flow initiation mode for guard",
			log.String("appID", appID))
		return &tidcommon.InternalServerError
	}

	switch mode {
	case flowInitiationNotPermitted:
		return &ErrorDirectFlowInitiationNotPermitted
	case flowInitiationFlowSecret:
		if flowSecret == "" {
			return &ErrorFlowSecretRequired
		}
		if authErr := s.actorProvider.AuthenticateActor(ctx,
			map[string]interface{}{authnprovidercm.UserAttributeUserID: appID},
			map[string]interface{}{fieldFlowSecret: flowSecret}); authErr != nil {
			logger.Debug(ctx, "Backend application provided an invalid flow secret",
				log.String("appID", appID))
			return &ErrorFlowSecretInvalid
		}
		return nil
	case flowInitiationAttestation:
		return s.verifyAttestation(ctx, attestationCfg, attestationToken)
	case flowInitiationDevMode:
		return nil
	default:
		logger.Error(ctx, "Unknown flow initiation mode for application",
			log.String("appID", appID))
		return &tidcommon.InternalServerError
	}
}

// verifyAttestation validates the platform attestation token presented by a mobile application at
// flow initiation. Decrypting the stored service account credentials, bounding the verification
// call with a deadline, and calling the Play Integrity API are all handled by the attestation
// provider.
func (s *flowExecService) verifyAttestation(ctx context.Context,
	attestationCfg *providers.AttestationConfig, attestationToken string) *tidcommon.ServiceError {
	if attestationToken == "" {
		return &ErrorAttestationRequired
	}

	verified, svcErr := s.attestationVerifier.Verify(ctx, attestationCfg, attestationToken)
	if svcErr != nil {
		return svcErr
	}
	if !verified {
		return &ErrorAttestationInvalid
	}
	return nil
}

// resolveFlowInitiationMode decides how an application may initiate a flow, based on its type. An
// unknown application returns ErrorActorNotFound so the caller can map it to an invalid app.
func (s *flowExecService) resolveFlowInitiationMode(
	ctx context.Context, appID string,
) (flowInitiationMode, *providers.AttestationConfig, *tidcommon.ServiceError) {
	client, clientErr := s.actorProvider.GetInboundClientByID(ctx, appID)
	if clientErr != nil {
		return 0, nil, clientErr
	}

	rawAppType, _ := client.Properties[applicationTypePropertyKey].(string)
	switch appmodel.ResolveApplicationType(rawAppType) {
	case appmodel.ApplicationTypeM2M, appmodel.ApplicationTypeBrowser:
		// M2M apps get tokens directly; browser apps are public redirect clients. Neither runs flows.
		return flowInitiationNotPermitted, nil, nil
	case appmodel.ApplicationTypeMobile:
		// Dev mode lets a mobile app initiate flows without a platform attestation, for testing or
		// trying out sample/development clients. Disabled by default.
		if client.Attestation != nil && client.Attestation.DevMode {
			return flowInitiationDevMode, nil, nil
		}
		// Otherwise, mobile apps authenticate with platform attestation, which must be configured first.
		if client.Attestation == nil || (client.Attestation.Android == nil && client.Attestation.Apple == nil) {
			return 0, nil, &ErrorAttestationNotConfigured
		}
		return flowInitiationAttestation, client.Attestation, nil
	default:
		// Full-stack, custom, and mcp apps may be embedded or redirect-based; derive from the OAuth profile.
		return s.resolveFlowInitiationModeFromProfile(ctx, appID)
	}
}

// resolveFlowInitiationModeFromProfile derives the mode from the OAuth profile, for types that do
// not encode embedded vs redirect in the type itself.
func (s *flowExecService) resolveFlowInitiationModeFromProfile(
	ctx context.Context, appID string,
) (flowInitiationMode, *providers.AttestationConfig, *tidcommon.ServiceError) {
	profile, svcErr := s.actorProvider.GetOAuthProfileByID(ctx, appID)
	if svcErr != nil && svcErr.Code != actorprovider.ErrorActorNotFound.Code {
		return 0, nil, svcErr
	}

	// No profile means an embedded app; it initiates flows directly with its Flow Secret.
	if profile == nil {
		return flowInitiationFlowSecret, nil, nil
	}

	// Redirect (authorization_code) apps initiate through the OAuth component, and apps without the
	// token-exchange grant cannot redeem a flow assertion. Neither may initiate a flow directly.
	if !appmodel.IsFlowNativeGrantSet(profile.GrantTypes) {
		return flowInitiationNotPermitted, nil, nil
	}
	return flowInitiationFlowSecret, nil, nil
}

// initContext initializes a new flow context with the given details.
func (s *flowExecService) initContext(ctx context.Context, requestedFlowID, appID string, flowType providers.FlowType,
	resolvedFlow *providers.CompleteFlowDefinition, runtimeData map[string]string, verbose bool,
	logger *log.Logger) (*EngineContext, *tidcommon.ServiceError) {
	graphID := requestedFlowID
	if graphID == "" {
		var svcErr *tidcommon.ServiceError
		graphID, svcErr = s.getFlowGraph(ctx, appID, flowType, logger)
		if svcErr != nil {
			return nil, svcErr
		}
	}

	engineCtx := EngineContext{}
	executionID, err := sysutils.GenerateUUIDv7()
	if err != nil {
		logger.Error(ctx, "Failed to generate UUID", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	engineCtx.ExecutionID = executionID

	flow := resolvedFlow
	var svcErr *tidcommon.ServiceError
	if flow == nil {
		flow, svcErr = s.flowProvider.GetFlow(security.WithRuntimeContext(ctx), graphID)
	}
	if svcErr != nil {
		// The configured flow may have been deleted while still referenced by the
		// application. For authentication flows, fall back to the default flow instead
		// of failing the request.
		flow, svcErr = s.fallbackToDefaultFlow(ctx, graphID, flowType, svcErr, logger)
		if svcErr != nil {
			return nil, svcErr
		}
		graphID = flow.ID
	}

	engineCtx.FlowType = flow.FlowType
	engineCtx.SSOFlowVersion = flow.ActiveVersion
	if recordsAuthority(flow.FlowType) {
		engineCtx.authority = &flowAuthority{Subject: security.GetSubject(ctx), OUID: security.GetOUID(ctx),
			Permissions: security.GetPermissions(ctx)}
	}
	graph, svcErr := s.graphBuilder.GetGraph(ctx, flow)
	if svcErr != nil {
		logger.Error(ctx, "Error retrieving graph from graph builder",
			log.String("graphID", graphID), log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}
	engineCtx.Graph = graph
	engineCtx.Context = ctx
	engineCtx.AppID = appID
	engineCtx.Verbose = verbose
	engineCtx.RuntimeData = runtimeData

	// Set application context if required
	if err := s.setApplicationToContext(&engineCtx, logger); err != nil {
		return nil, err
	}

	if err := s.boundSignIn(ctx, &engineCtx, logger); err != nil {
		return nil, err
	}

	return &engineCtx, nil
}

// boundSignIn applies the sign-in boundary to authentication and device grant flows. A named unit
// fixes the sign-in to that unit, and an unshared application fixes it to its own.
func (s *flowExecService) boundSignIn(ctx context.Context, engineCtx *EngineContext,
	logger *log.Logger) *tidcommon.ServiceError {
	if engineCtx.FlowType != providers.FlowTypeAuthentication && engineCtx.FlowType != providers.FlowTypeDeviceGrant {
		return nil
	}
	engineCtx.SignInBounded = true

	ouID := sysContext.GetAccessingOUID(ctx)
	if ouID != "" {
		accessible, svcErr := s.ouProvider.IsEligibleOU(signInBoundaryContext(engineCtx), ouID)
		if svcErr != nil && svcErr.Type != tidcommon.ClientErrorType {
			logger.Error(ctx, "Failed to resolve application access for an organization unit",
				log.String("appID", engineCtx.AppID), log.String("errorCode", svcErr.Code))
			return &tidcommon.InternalServerError
		}
		// An organization unit that does not exist comes back as a client error, and is refused like one
		// the application is not shared with so the answer does not reveal which.
		if svcErr != nil || !accessible {
			logger.Debug(ctx, "Application is not accessible from the requested organization unit",
				log.String("appID", engineCtx.AppID), log.String("ouID", ouID))
			return &ErrorInvalidOrganizationUnit
		}
	} else {
		var svcErr *tidcommon.ServiceError
		if ouID, svcErr = unsharedAppOUID(s.ouProvider, engineCtx, logger); svcErr != nil {
			return svcErr
		}
	}

	if ouID != "" {
		engineCtx.mergeRuntimeData(map[string]string{common.RuntimeKeyOUID: ouID, common.RuntimeKeyOUFixed: "true"})
	}
	return nil
}

// unsharedAppOUID returns the application's own organization unit when the application is not shared, or "".
func unsharedAppOUID(ouProvider providers.OrganizationUnitProvider, engineCtx *EngineContext,
	logger *log.Logger) (string, *tidcommon.ServiceError) {
	shared, svcErr := ouProvider.IsApplicationShared(signInBoundaryContext(engineCtx))
	if svcErr != nil {
		logger.Error(engineCtx.Context, "Failed to resolve whether the application is shared",
			log.String("appID", engineCtx.AppID), log.String("errorCode", svcErr.Code))
		return "", &tidcommon.InternalServerError
	}
	if shared {
		return "", nil
	}
	return engineCtx.Application.OUID, nil
}

// signInBoundary returns the sign-in boundary of a bounded flow: its application, its ouId and its signed-in subject.
func signInBoundary(engineCtx *EngineContext) authnprovidercm.SignInBoundary {
	subject, _ := authenticatedSubject(engineCtx.AuthUser)
	return authnprovidercm.SignInBoundary{
		OUID:          engineCtx.RuntimeData[common.RuntimeKeyOUID],
		ApplicationID: engineCtx.AppID,
		EntityID:      subject,
	}
}

// signInBoundaryContext returns the flow's request context carrying its sign-in boundary.
func signInBoundaryContext(engineCtx *EngineContext) context.Context {
	return authnprovidercm.WithSignInBoundary(engineCtx.Context, signInBoundary(engineCtx))
}

// fallbackToDefaultFlow attempts to recover from a failure to retrieve the configured flow.
// If the flow was not found (e.g. it was deleted while still referenced by the application)
// and the flow type is authentication, it falls back to the system default authentication
// flow. Any other case surfaces an internal server error.
func (s *flowExecService) fallbackToDefaultFlow(ctx context.Context, graphID string,
	flowType providers.FlowType, origErr *tidcommon.ServiceError, logger *log.Logger) (
	*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if flowType != providers.FlowTypeAuthentication || origErr.Type != tidcommon.ClientErrorType {
		logger.Error(ctx, "Error retrieving flow from flow provider",
			log.String("graphID", graphID), log.String("error", origErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	handle := s.resolveDefaultFlowHandle(ctx, providers.FlowTypeAuthentication)
	logger.Warn(ctx, "Configured authentication flow not found; falling back to default flow",
		log.String("graphID", graphID), log.String("defaultFlowHandle", handle))

	flow, svcErr := s.flowProvider.GetFlowByHandle(security.WithRuntimeContext(ctx), handle,
		providers.FlowTypeAuthentication)
	if svcErr != nil {
		logger.Error(ctx, "Failed to retrieve default authentication flow",
			log.String("defaultFlowHandle", handle), log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}
	return flow, nil
}

// loadPrevContext retrieves the flow context from the store based on the given details.
func (s *flowExecService) loadPrevContext(ctx context.Context, executionID, action string,
	inputs map[string]string, logger *log.Logger) (*EngineContext, *tidcommon.ServiceError) {
	engineCtx, err := s.loadContextFromStore(ctx, executionID, logger)
	if err != nil {
		return nil, err
	}

	prepareContext(engineCtx, action, engineCtx.onlyRequestedInputs(inputs))
	return engineCtx, nil
}

// GetExecutionPosition returns the flow a paused execution runs and the node it is paused at.
func (s *flowExecService) GetExecutionPosition(ctx context.Context, executionID string) (
	string, string, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))

	dbModel, svcErr := s.getFlowContext(ctx, executionID, logger)
	if svcErr != nil {
		return "", "", svcErr
	}
	var content flowContextContent
	if err := json.Unmarshal([]byte(dbModel.Context), &content); err != nil {
		logger.Error(ctx, "Failed to read the position of a flow context",
			log.String(log.LoggerKeyExecutionID, executionID), log.Error(err))
		return "", "", &tidcommon.InternalServerError
	}
	nodeID := ""
	if content.CurrentNodeID != nil {
		nodeID = *content.CurrentNodeID
	}
	return content.GraphID, nodeID, nil
}

// loadContextFromStore retrieves the flow context from the store based on the given details.
func (s *flowExecService) loadContextFromStore(ctx context.Context, executionID string, logger *log.Logger) (
	*EngineContext, *tidcommon.ServiceError) {
	if executionID == "" {
		return nil, &ErrorInvalidExecutionID
	}

	dbModel, flowCtxErr := s.getFlowContext(ctx, executionID, logger)
	if flowCtxErr != nil {
		return nil, flowCtxErr
	}

	graphID, err := dbModel.GetGraphID(ctx)
	if err != nil {
		logger.Error(ctx, "Failed to extract graph ID from flow context",
			log.String(log.LoggerKeyExecutionID, executionID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// The flow was authorized when the execution started, so it is reloaded as the server.
	flow, svcErr := s.flowProvider.GetFlow(security.WithRuntimeContext(ctx), graphID)
	if svcErr != nil {
		logger.Error(ctx, "Error retrieving flow graph from flow provider",
			log.String("graphID", graphID), log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	graph, svcErr := s.graphBuilder.GetGraph(ctx, flow)
	if svcErr != nil {
		logger.Error(ctx, "Error retrieving graph from graph builder",
			log.String("graphID", graphID), log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	graphResolver := graphResolverFunc(func(rctx context.Context, flowID string) (core.GraphInterface, error) {
		f, svcErr := s.flowProvider.GetFlow(security.WithRuntimeContext(rctx), flowID)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to get flow %s: %s", flowID, svcErr.Error.DefaultValue)
		}
		g, svcErr := s.graphBuilder.GetGraph(rctx, f)
		if svcErr != nil {
			return nil, fmt.Errorf("failed to build graph for flow %s: %s", flowID, svcErr.Error.DefaultValue)
		}
		return g, nil
	})

	engineContext, err := dbModel.ToEngineContext(ctx, graph, graphResolver)
	if err != nil {
		logger.Error(ctx, "Failed to convert flow context from database format",
			log.String(log.LoggerKeyExecutionID, executionID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	engineContext.SSOFlowVersion = flow.ActiveVersion

	// Set application context if required
	if err := s.setApplicationToContext(&engineContext, logger); err != nil {
		return nil, err
	}

	return &engineContext, nil
}

// setApplicationToContext loads the inbound-client / entity records for the flow's owning entity
// and assembles a providers.Application view onto engineCtx.Application. Entity-agnostic: works for
// any entity (application, agent, ...) that has an inbound-client row.
func (s *flowExecService) setApplicationToContext(engineCtx *EngineContext,
	logger *log.Logger) *tidcommon.ServiceError {
	// Skip application loading for app-independent flows
	if engineCtx.FlowType == providers.FlowTypeUserOnboarding ||
		engineCtx.FlowType == providers.FlowTypeSelf ||
		engineCtx.FlowType == providers.FlowTypeAdminInitiated ||
		engineCtx.FlowType == providers.FlowTypeAdministration ||
		engineCtx.FlowType == providers.FlowTypeInvitation ||
		engineCtx.FlowType == providers.FlowTypeSystem {
		return nil
	}

	app, svcErr := actorprovider.BuildApplication(engineCtx.Context, s.actorProvider, engineCtx.AppID)
	if svcErr != nil {
		if svcErr.Code == actorprovider.ErrorActorNotFound.Code {
			return &ErrorInvalidAppID
		}
		logger.Error(engineCtx.Context, "Failed to build flow application",
			log.String("appID", engineCtx.AppID), log.String("errorCode", svcErr.Code))
		return svcErr
	}
	engineCtx.Application = *app

	// An agent's client rules may limit the subject it accepts. Resolved for every flow type, so the
	// constraint holds when an authentication flow is entered through a CALL in the same request.
	if app.EntityCategory == providers.EntityCategoryAgent {
		client, svcErr := s.actorProvider.GetOAuthClientByID(engineCtx.Context, engineCtx.AppID)
		if svcErr != nil {
			logger.Error(engineCtx.Context, "Failed to resolve the agent's client rules",
				log.String("appID", engineCtx.AppID), log.String("errorCode", svcErr.Code))
			return &tidcommon.InternalServerError
		}
		if client != nil {
			engineCtx.RequiredSubjectID = client.Rules.RequiredSubjectID
		}
	}

	// A sign-out flow runs a different flow than the one that owns the SSO session. Carry the login
	// (auth) flow id so the session is resolved, and its cookie cleared, under that flow rather than
	// the running sign-out flow. Re-derived here on every context load, so it is never persisted.
	if engineCtx.FlowType == providers.FlowTypeSignOut {
		engineCtx.SessionFlowID = engineCtx.Application.AuthFlowID
	}
	return nil
}

// removeContext removes the flow context from the store.
func (s *flowExecService) removeContext(ctx context.Context, executionID string, logger *log.Logger) error {
	if executionID == "" {
		return fmt.Errorf("flow ID cannot be empty")
	}

	txErr := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		return s.flowStore.DeleteFlowContext(txCtx, executionID)
	})
	if txErr != nil {
		return fmt.Errorf("failed to remove flow context from database: %w", txErr)
	}

	logger.Debug(ctx, "Flow context removed successfully from database",
		log.String(log.LoggerKeyExecutionID, executionID))
	return nil
}

// updateContext updates the flow context in the store based on the flow step status.
func (s *flowExecService) updateContext(ctx context.Context, engineCtx *EngineContext,
	flowStep *FlowStep, logger *log.Logger) error {
	if flowStep.Status == providers.FlowStatusComplete {
		return s.removeContext(ctx, engineCtx.ExecutionID, logger)
	} else {
		logger.Debug(ctx, "Flow execution is incomplete, updating the flow context",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))

		if engineCtx.ExecutionID == "" {
			return fmt.Errorf("flow ID cannot be empty")
		}

		encryptedEngineCtx, err := s.encryptEngineContext(ctx, engineCtx)
		if err != nil {
			return fmt.Errorf("failed to encrypt flow context: %w", err)
		}

		txErr := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
			return s.flowStore.UpdateFlowContext(txCtx, *encryptedEngineCtx)
		})
		if txErr != nil {
			return fmt.Errorf("failed to update flow context in database: %w", txErr)
		}

		logger.Debug(ctx, "Flow context updated successfully in database",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))
		return nil
	}
}

// storeContext stores the flow context in the store.
func (s *flowExecService) storeContext(ctx context.Context, engineCtx *EngineContext,
	expirySeconds int64, logger *log.Logger) error {
	if engineCtx.ExecutionID == "" {
		return fmt.Errorf("flow ID cannot be empty")
	}

	if expirySeconds <= 0 {
		expirySeconds = s.getFlowExpirySeconds(ctx, engineCtx.FlowType)
	}
	engineCtx.expiresAt = time.Now().Add(time.Duration(expirySeconds) * time.Second)

	encryptedEngineCtx, err := s.encryptEngineContext(ctx, engineCtx)
	if err != nil {
		return fmt.Errorf("failed to encrypt flow context: %w", err)
	}

	txErr := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		return s.flowStore.StoreFlowContext(txCtx, *encryptedEngineCtx, expirySeconds)
	})
	if txErr != nil {
		return fmt.Errorf("failed to store flow context in database: %w", txErr)
	}

	logger.Debug(ctx, "Flow context stored successfully in database",
		log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))
	return nil
}

// encryptEngineContext serializes an EngineContext and encrypts the context field, returning
// an EncryptedEngineContext ready to be handed to the store.
func (s *flowExecService) encryptEngineContext(ctx context.Context, engineCtx *EngineContext) (*FlowContextDB, error) {
	serialized := &FlowContextDB{}
	err := serialized.FromEngineContext(*engineCtx)
	if err != nil {
		return nil, fmt.Errorf("failed to serialize engine context: %w", err)
	}
	ciphertext, _, err := s.cryptoSvc.Encrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM),
		nil, []byte(serialized.Context))
	if err != nil {
		return nil, fmt.Errorf("failed to encrypt context: %w", err)
	}
	serialized.Context = string(ciphertext)
	return serialized, nil
}

// getFlowGraph checks if the provided entity ID is valid and returns the associated flow ID.
// Entity-agnostic: works for any entity (application, agent, ...) that has an inbound-client row.
func (s *flowExecService) getFlowGraph(ctx context.Context, appID string, flowType providers.FlowType,
	logger *log.Logger) (string, *tidcommon.ServiceError) {
	// Handle app-independent system flows
	if flowType == providers.FlowTypeUserOnboarding {
		return s.getSystemFlowGraph(ctx, flowType, logger)
	}

	if appID == "" {
		return "", &ErrorInvalidAppID
	}

	client, svcErr := s.actorProvider.GetInboundClientByID(ctx, appID)
	if svcErr != nil {
		if svcErr.Code == actorprovider.ErrorActorNotFound.Code {
			return "", &ErrorInvalidAppID
		}
		logger.Error(ctx, "Server error while retrieving inbound client",
			log.String("appID", appID), log.String("error", svcErr.Error.DefaultValue))
		return "", &tidcommon.InternalServerError
	}
	if client == nil {
		return "", &ErrorInvalidAppID
	}

	if flowType == providers.FlowTypeRegistration {
		if !client.IsRegistrationFlowEnabled {
			return "", &ErrorRegistrationFlowDisabled
		} else if client.RegistrationFlowID == "" {
			logger.Error(ctx, "Registration flow is not configured for the entity",
				log.String("appID", appID))
			return "", &tidcommon.InternalServerError
		}
		return client.RegistrationFlowID, nil
	}

	if flowType == providers.FlowTypeRecovery {
		if !client.IsRecoveryFlowEnabled {
			return "", &ErrorRecoveryFlowDisabled
		} else if client.RecoveryFlowID == "" {
			logger.Error(ctx, "Recovery flow is not configured for the application",
				log.String("appID", appID))
			return "", &tidcommon.InternalServerError
		}
		return client.RecoveryFlowID, nil
	}

	if flowType == providers.FlowTypeSignOut {
		if client.SignOutFlowID == "" {
			logger.Error(ctx, "Sign-out flow is not configured for the application",
				log.String("appID", appID))
			return "", &tidcommon.InternalServerError
		}
		return client.SignOutFlowID, nil
	}

	if flowType == providers.FlowTypeDeviceGrant {
		if client.DeviceGrantFlowID == "" {
			return "", &ErrorDeviceGrantFlowDisabled
		}
		return client.DeviceGrantFlowID, nil
	}

	// Default to authentication flow ID
	if client.AuthFlowID == "" {
		logger.Error(ctx, "Authentication flow is not configured for the entity",
			log.String("appID", appID))
		return "", &tidcommon.InternalServerError
	}

	return client.AuthFlowID, nil
}

// validateFlowType validates the provided flow type string and returns the corresponding FlowType.
func validateFlowType(flowTypeStr string) (providers.FlowType, *tidcommon.ServiceError) {
	switch providers.FlowType(flowTypeStr) {
	case providers.FlowTypeAuthentication, providers.FlowTypeRegistration, providers.FlowTypeUserOnboarding,
		providers.FlowTypeSelf, providers.FlowTypeAdminInitiated, providers.FlowTypeRecovery,
		providers.FlowTypeSignOut, providers.FlowTypeAdministration, providers.FlowTypeDeviceGrant:
		return providers.FlowType(flowTypeStr), nil
	default:
		return "", &ErrorInvalidFlowType
	}
}

// validateInitiatedFlowType validates the type of a flow initiated for an application. A self flow
// acts on the caller of the execute path, and an administrator-initiated flow is started only by an
// administrator on that path, so no application initiates either.
func (s *flowExecService) validateInitiatedFlowType(flowTypeStr string) (
	providers.FlowType, *tidcommon.ServiceError) {
	flowType, err := validateFlowType(flowTypeStr)
	if err != nil {
		return "", err
	}

	if flowType == providers.FlowTypeSelf || flowType == providers.FlowTypeAdminInitiated {
		return "", &ErrorInvalidFlowType
	}

	return flowType, nil
}

// isNewFlow checks if the flow is a new flow based on the provided input.
func isNewFlow(executionID string) bool {
	return executionID == ""
}

// getSystemFlowGraph retrieves the flow graph for system flows by handle.
func (s *flowExecService) getSystemFlowGraph(ctx context.Context, flowType providers.FlowType,
	logger *log.Logger) (string, *tidcommon.ServiceError) {
	switch flowType {
	case providers.FlowTypeUserOnboarding:
	default:
		return "", &ErrorInvalidFlowType
	}

	handle := s.resolveDefaultFlowHandle(ctx, flowType)

	flow, err := s.flowProvider.GetFlowByHandle(security.WithRuntimeContext(ctx), handle, flowType)
	if err != nil {
		logger.Error(ctx, "Failed to get system flow by handle",
			log.String("handle", handle), log.String("flowType", string(flowType)))
		return "", err
	}
	return flow.ID, nil
}

// isComplete checks if the flow step status indicates completion.
func isComplete(step FlowStep) bool {
	return step.Status == providers.FlowStatusComplete
}

// withoutConstantInputs returns the submitted inputs without the ones the flow holds constant.
func withoutConstantInputs(graph core.GraphInterface, inputs map[string]string) map[string]string {
	if graph == nil || len(inputs) == 0 {
		return inputs
	}

	accepted := make(map[string]string, len(inputs))
	for identifier, value := range inputs {
		if !graph.IsConstantInput(identifier) {
			accepted[identifier] = value
		}
	}
	return accepted
}

// prepareContext prepares the flow context by merging any data. Inputs the flow holds constant are left
// out, so no way of starting or continuing a flow can set one.
func prepareContext(ctx *EngineContext, action string, inputs map[string]string) {
	ctx.mergeInputs(withoutConstantInputs(ctx.Graph, inputs))

	if ctx.UserInputs == nil {
		ctx.UserInputs = make(map[string]string)
	}
	if ctx.RuntimeData == nil {
		ctx.RuntimeData = make(map[string]string)
	}
	if ctx.InterceptorSharedData == nil {
		ctx.InterceptorSharedData = make(map[string]string)
	}

	// Set the action if provided
	if action != "" {
		ctx.CurrentAction = action
	}
}

// setChallengeTokenInCtx copies incoming request data from the engine context into the
// interceptor shared data so that interceptors can access it during execution.
func setChallengeTokenInCtx(ctx *EngineContext, challengeTokenIn string) {
	if challengeTokenIn != "" {
		if ctx.InterceptorSharedData == nil {
			ctx.InterceptorSharedData = make(map[string]string)
		}
		ctx.InterceptorSharedData[common.InterceptorDataKeyChallengeTokenIn] = challengeTokenIn
	}
}

// InitiateFlow initiates a new flow with the provided context and returns the flowID without executing the flow.
// This allows external components to pre-initialize a flow with runtime data before actual execution begins.
func (s *flowExecService) InitiateFlow(ctx context.Context,
	initContext *FlowInitContext) (string, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))

	if initContext == nil || initContext.FlowType == "" {
		return "", &ErrorInvalidFlowInitContext
	}

	// Validate flow type
	flowType, err := s.validateInitiatedFlowType(initContext.FlowType)
	if err != nil {
		return "", err
	}

	// Today's callers (authorization, CIBA, sign-out) only ever initiate their own flow types, but the
	// authority is decided here too so this entry point can never become a way around it.
	ctx, svcErr := s.startAuthority(ctx, flowType)
	if svcErr != nil {
		return "", svcErr
	}

	// Application ID is required for all flows except Invite Registration
	if flowType != providers.FlowTypeUserOnboarding && initContext.ApplicationID == "" {
		return "", &ErrorInvalidFlowInitContext
	}

	// Initialize the engine context
	// This uses verbose true to ensure step layouts are returned during execution
	engineCtx, err := s.initContext(ctx, "", initContext.ApplicationID, flowType, nil,
		initContext.RuntimeData, true, logger)
	if err != nil {
		// A refused organization unit is caller input any anonymous caller can send, not a failure.
		if err.Code == ErrorInvalidOrganizationUnit.Code {
			logger.Debug(ctx, "Refused to start a flow for the requested organization unit",
				log.String("appID", initContext.ApplicationID))
		} else {
			logger.Error(ctx, "Failed to initialize flow context",
				log.String("appID", initContext.ApplicationID),
				log.String("flowType", initContext.FlowType),
				log.String("error", err.Error.DefaultValue))
		}
		return "", err
	}

	if svcErr := s.refuseHeldApplication(ctx, engineCtx.Application.ID, logger); svcErr != nil {
		return "", svcErr
	}

	engineCtx.SetInitiatorRequest(initContext.InitiatorRequest)

	// Store the context without executing the flow
	if storeErr := s.storeContext(ctx, engineCtx, 0, logger); storeErr != nil {
		logger.Error(ctx, "Failed to store initial flow context",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID),
			log.Error(storeErr))
		return "", &tidcommon.InternalServerError
	}

	logger.Debug(ctx, "Flow initiated successfully",
		log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))
	return engineCtx.ExecutionID, nil
}

// InitiateAndExecute initializes a new flow with the provided context, sets runtime data and
// initial user inputs, then executes the flow until a user input is required, an error occurs,
// or the flow completes. Stores the flow context if the flow pauses and returns the FlowStep.
// The caller uses FlowStep.ExecutionID to associate the flow with their session.
//
// InitialInputs are placed directly into UserInputs before execution so executor nodes that
// read from ctx.UserInputs (e.g. the identifying executor) can resolve data without requiring
// an interactive input step from the user. An input the flow holds constant is left out.
func (s *flowExecService) InitiateAndExecute(ctx context.Context,
	initContext *FlowInitContext) (*FlowStep, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))

	if initContext == nil || initContext.FlowType == "" {
		return nil, &ErrorInvalidFlowInitContext
	}

	flowType, err := s.validateInitiatedFlowType(initContext.FlowType)
	if err != nil {
		return nil, err
	}

	// See InitiateFlow: decided here so no initiation entry point bypasses it.
	ctx, svcErr := s.startAuthority(ctx, flowType)
	if svcErr != nil {
		return nil, svcErr
	}

	if flowType != providers.FlowTypeUserOnboarding && initContext.ApplicationID == "" {
		return nil, &ErrorInvalidFlowInitContext
	}

	engineCtx, err := s.initContext(ctx, "", initContext.ApplicationID, flowType, nil,
		initContext.RuntimeData, true, logger)
	if err != nil {
		logger.Error(ctx, "Failed to initialize flow context",
			log.String("appID", initContext.ApplicationID),
			log.String("flowType", initContext.FlowType),
			log.String("error", err.Error.DefaultValue))
		return nil, err
	}

	if svcErr := s.refuseHeldApplication(ctx, engineCtx.Application.ID, logger); svcErr != nil {
		return nil, svcErr
	}

	engineCtx.TraceID = sysContext.GetTraceID(ctx)
	engineCtx.SetInitiatorRequest(initContext.InitiatorRequest)
	prepareContext(engineCtx, "", initContext.InitialInputs)

	flowStep, flowErr := s.flowEngine.Execute(engineCtx)
	if flowErr != nil {
		return nil, flowErr
	}

	if flowStep.Status == providers.FlowStatusIncomplete {
		if storeErr := s.storeContext(ctx, engineCtx, initContext.ExpirySeconds, logger); storeErr != nil {
			logger.Error(ctx, "Failed to store flow context after execution",
				log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID),
				log.Error(storeErr))
			return nil, &tidcommon.InternalServerError
		}
	}

	return &flowStep, nil
}

// ResumeHandoff starts a run of the flow a handoff recorded, at the handoff's resume node, seeded with what the
// handoff carries, and stores it without executing it. The run is continued by its execution ID and the challenge
// token returned with it, like a flow an authorization request initiates. It acts as its flow type acts for whoever
// continues it: an onboarding flow for the caller the handoff recorded, with the permissions that caller still holds.
func (s *flowExecService) ResumeHandoff(ctx context.Context, handoff *common.FlowHandoff) (string, string,
	*tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))
	if handoff == nil {
		return "", "", &ErrorInvalidFlowInitContext
	}

	engineCtx, challengeToken, svcErr := s.startFromHandoff(ctx, handoff, handoff.ResumeNodeID, false, logger)
	if svcErr != nil {
		return "", "", svcErr
	}
	if storeErr := s.storeContext(ctx, engineCtx, 0, logger); storeErr != nil {
		logger.Error(ctx, "Failed to store the flow context of a resumed handoff",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID), log.Error(storeErr))
		return "", "", &tidcommon.InternalServerError
	}
	return engineCtx.ExecutionID, challengeToken, nil
}

// ReplayHandoff runs the flow a handoff recorded again from nodeID, seeded with what the handoff carries, to its
// end, and returns the data its last step returned, or nil when the run did not start. The run acts for the caller,
// who the handoff's keeper has authorized. It is never stored, so one that pauses is refused, with the data of the
// step it paused at.
func (s *flowExecService) ReplayHandoff(ctx context.Context, handoff *common.FlowHandoff, nodeID string) (
	map[string]string, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))
	if handoff == nil {
		return nil, &ErrorInvalidFlowInitContext
	}

	engineCtx, _, svcErr := s.startFromHandoff(ctx, handoff, nodeID, true, logger)
	if svcErr != nil {
		return nil, svcErr
	}
	flowStep, svcErr := s.flowEngine.Execute(engineCtx)
	if svcErr != nil {
		return nil, svcErr
	}
	data := flowStep.Data.AdditionalData
	if data == nil {
		data = map[string]string{}
	}
	switch flowStep.Status {
	case providers.FlowStatusComplete:
		return data, nil
	case providers.FlowStatusError:
		if flowStep.Error != nil {
			return data, flowStep.Error
		}
		logger.Error(ctx, "The replayed handoff failed without a reason",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))
		return nil, &tidcommon.InternalServerError
	default:
		// Nothing it did counts: no one can continue it, so the resend is refused.
		return nil, &ErrorHandoffReplayPaused
	}
}

// AbortExecution ends a paused execution, so it can no longer be continued.
func (s *flowExecService) AbortExecution(ctx context.Context, executionID string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"))
	if err := s.removeContext(ctx, executionID, logger); err != nil {
		logger.Error(ctx, "Failed to remove the flow context of an aborted execution",
			log.String(log.LoggerKeyExecutionID, executionID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	return nil
}

// startFromHandoff builds the engine context of a new run of the flow a handoff recorded, positioned at nodeID of
// the flow's current version. A replay acts for the caller; any other run as handoffAuthority says, and pauses at
// nodeID with the challenge token returned.
func (s *flowExecService) startFromHandoff(ctx context.Context, handoff *common.FlowHandoff, nodeID string,
	replay bool, logger *log.Logger) (*EngineContext, string, *tidcommon.ServiceError) {
	if handoff.FlowID == "" || nodeID == "" {
		return nil, "", &ErrorInvalidFlowInitContext
	}
	flow, svcErr := s.flowProvider.GetFlow(security.WithRuntimeContext(ctx), handoff.FlowID)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			return nil, "", &ErrorHandoffNotResumable
		}
		logger.Error(ctx, "Failed to get the handed-off flow", log.String("flowID", handoff.FlowID),
			log.String("errorCode", svcErr.Code))
		return nil, "", &tidcommon.InternalServerError
	}

	// A resume acts for the recorded caller; a replay for the caller resending it, as the flow type allows.
	runCtx := ctx
	if !replay {
		if runCtx, svcErr = s.handoffAuthority(ctx, flow.FlowType, handoff.Caller, logger); svcErr != nil {
			return nil, "", svcErr
		}
	} else if !actsForCaller(flow.FlowType) {
		runCtx = security.WithRuntimeContext(ctx)
	}
	engineCtx, svcErr := s.initContext(runCtx, flow.ID, handoff.AppID, flow.FlowType, flow,
		maps.Clone(handoff.RuntimeData), true, logger)
	if svcErr != nil {
		return nil, "", svcErr
	}
	if svcErr := s.refuseHeldApplication(ctx, engineCtx.Application.ID, logger); svcErr != nil {
		return nil, "", svcErr
	}

	// A node the flow's current version no longer has cannot be resumed.
	node, ok := engineCtx.Graph.GetNode(nodeID)
	if !ok {
		logger.Debug(ctx, "Handed-off flow no longer has the node to start at",
			log.String("flowID", flow.ID), log.String(log.LoggerKeyNodeID, nodeID))
		return nil, "", &ErrorHandoffNotResumable
	}
	engineCtx.CurrentNode = node
	engineCtx.TraceID = sysContext.GetTraceID(ctx)
	withOriginLogs(engineCtx, handoff.ExecutionID)
	// A resumed run's first request may carry only what the resume node takes, not what the handoff holds.
	var challengeToken string
	if !replay {
		if challengeToken, svcErr = s.flowEngine.PauseAt(engineCtx, node); svcErr != nil {
			return nil, "", svcErr
		}
	}

	// Seeded as held, not as submitted, so a pause does not drop them as unused.
	engineCtx.UserInputs = maps.Clone(handoff.UserInputs)
	if engineCtx.UserInputs == nil {
		engineCtx.UserInputs = make(map[string]string)
	}
	for key, value := range handoff.SharedRuntimeData {
		engineCtx.setSharedRuntimeData(key, value)
	}
	engineCtx.setSharedRuntimeData(common.RuntimeKeyHandoffID, handoff.ID)
	if handoff.ExecutionID != "" {
		engineCtx.setSharedRuntimeData(common.RuntimeKeyOriginExecutionID, handoff.ExecutionID)
	}
	// Set on every run, so a value the handoff carries never marks a resumed run as a replay.
	engineCtx.setSharedRuntimeData(common.RuntimeKeyHandoffReplay, strconv.FormatBool(replay))
	prepareContext(engineCtx, "", nil)
	return engineCtx, challengeToken, nil
}

// handoffAuthority returns the context a run started from a handoff runs with. A flow that records its caller
// acts for the caller the handoff recorded, with the permissions that caller still holds; any other flow follows
// its own rule, as on continuation.
func (s *flowExecService) handoffAuthority(ctx context.Context, flowType providers.FlowType,
	caller *common.HandoffCaller, logger *log.Logger) (context.Context, *tidcommon.ServiceError) {
	if !actsForCaller(flowType) {
		return security.WithRuntimeContext(ctx), nil
	}
	if !recordsAuthority(flowType) {
		return ctx, nil
	}
	if caller == nil || caller.Subject == "" || flowType == providers.FlowTypeAdministration ||
		s.permissionProvider == nil {
		return nil, &ErrorHandoffNotResumable
	}
	return s.recordedAuthority(ctx, &flowAuthority{Subject: caller.Subject, OUID: caller.OUID,
		Permissions: caller.Permissions}, "", logger)
}

// ExecuteSystemFlow runs the system flow sysCtx names to completion, with its inputs as the user
// inputs and its runtime data as what the steps share, and returns what the steps shared. A step's
// refusal is returned as it is. The context is never stored, since a system flow cannot pause.
func (s *flowExecService) ExecuteSystemFlow(ctx context.Context, sysCtx *common.SystemFlowContext) (
	*common.SystemFlowResult, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowExecService"),
		log.String("handle", sysCtx.Handle))
	flow, svcErr := s.flowProvider.GetSystemFlow(ctx, sysCtx.Handle)
	if svcErr != nil {
		logger.Error(ctx, "Failed to get the system flow", log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	engineCtx, svcErr := s.initContext(security.WithRuntimeContext(ctx), flow.ID, "", providers.FlowTypeSystem, flow,
		nil, false, logger)
	if svcErr != nil {
		return nil, svcErr
	}
	prepareContext(engineCtx, "", sysCtx.Inputs)
	for key, value := range sysCtx.RuntimeData {
		engineCtx.setSharedRuntimeData(key, value)
	}

	flowStep, svcErr := s.flowEngine.Execute(engineCtx)
	if svcErr != nil {
		return nil, svcErr
	}
	switch flowStep.Status {
	case providers.FlowStatusComplete:
		return &common.SystemFlowResult{ExecutionID: engineCtx.ExecutionID,
			RuntimeData: engineCtx.sharedRuntimeData}, nil
	case providers.FlowStatusError:
		if flowStep.Error != nil {
			return nil, flowStep.Error
		}
		logger.Error(ctx, "The system flow failed without a reason",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID))
		return nil, &tidcommon.InternalServerError
	default:
		logger.Error(ctx, "The system flow stopped for input",
			log.String(log.LoggerKeyExecutionID, engineCtx.ExecutionID), log.String("status", string(flowStep.Status)))
		return nil, &tidcommon.InternalServerError
	}
}

// refuseHeldApplication refuses a flow driven by a suspended application, at the application plane.
func (s *flowExecService) refuseHeldApplication(ctx context.Context, appID string,
	logger *log.Logger) *tidcommon.ServiceError {
	if s.governance == nil || appID == "" {
		return nil
	}

	decision, svcErr := s.governance.EvaluateAccess(ctx, appID, providers.AccessPlaneApplication, "")
	if svcErr != nil {
		// An unreadable authority refuses.
		return &tidcommon.InternalServerError
	}
	if !decision.Admitted {
		logger.Debug(ctx, "Refused a flow for a held application", log.String("appID", appID))
		return &ErrorFlowApplicationNotUsable
	}
	return nil
}

// getFlowContext retrieves the flow context from the store and decrypts it if needed.
func (s *flowExecService) getFlowContext(ctx context.Context, executionID string, logger *log.Logger) (
	*FlowContextDB, *tidcommon.ServiceError) {
	if executionID == "" {
		return nil, &ErrorInvalidExecutionID
	}

	dbModel, err := s.flowStore.GetFlowContext(ctx, executionID)
	if err != nil {
		logger.Error(ctx, "Error retrieving flow context from store",
			log.String(log.LoggerKeyExecutionID, executionID),
			log.String("error", err.Error()))
		return nil, &tidcommon.InternalServerError
	}

	if dbModel == nil {
		return nil, &ErrorInvalidExecutionID
	}

	if isContextEncrypted(dbModel.Context) {
		decrypted, decryptErr := s.cryptoSvc.Decrypt(ctx, nil, string(cryptolib.AlgorithmAESGCM),
			nil, []byte(dbModel.Context))
		if decryptErr != nil {
			logger.Error(ctx, "Failed to decrypt flow context",
				log.String(log.LoggerKeyExecutionID, executionID), log.Error(decryptErr))
			return nil, &tidcommon.InternalServerError
		}
		dbModel.Context = string(decrypted)
	}

	return dbModel, nil
}

// getFlowSectionConfig reads the "flow" section from serverconfig and returns the merged value.
// Returns a zero FlowSectionConfig when the serverconfig service is not wired or the section is
// absent, letting callers fall back to built-in defaults.
func (s *flowExecService) getFlowSectionConfig(ctx context.Context) flowconfig.FlowSectionConfig {
	return flowconfig.ReadFlowSectionConfig(ctx, s.serverConfigSvc)
}

// getFlowExpirySeconds returns the context TTL for the given flow type.
func (s *flowExecService) getFlowExpirySeconds(ctx context.Context, flowType providers.FlowType) int64 {
	return s.getFlowSectionConfig(ctx).ExpirySeconds(flowType)
}

// resolveDefaultFlowHandle returns the server-level default handle for the given flow type, or ""
// when no default is configured.
func (s *flowExecService) resolveDefaultFlowHandle(ctx context.Context, flowType providers.FlowType) string {
	cfg := s.getFlowSectionConfig(ctx)

	switch flowType {
	case providers.FlowTypeAuthentication:
		return cfg.AuthFlow.DefaultHandle
	case providers.FlowTypeRegistration:
		return cfg.RegistrationFlow.DefaultHandle
	case providers.FlowTypeUserOnboarding:
		return cfg.UserOnboardingFlow.DefaultHandle
	case providers.FlowTypeRecovery:
		return cfg.RecoveryFlow.DefaultHandle
	case providers.FlowTypeSignOut:
		return cfg.SignOutFlow.DefaultHandle
	default:
		return ""
	}
}

// isContextEncrypted reports whether a context string is in encrypted form by checking for an alg field.
func isContextEncrypted(context string) bool {
	var encCheck struct {
		Algorithm string `json:"alg"`
	}
	return json.Unmarshal([]byte(context), &encCheck) == nil && encCheck.Algorithm != ""
}
