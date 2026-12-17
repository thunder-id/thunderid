// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ciba

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	authzdetailcommon "github.com/thunder-id/thunderid/internal/authzdetail/common"
	flowcm "github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/executor"
	"github.com/thunder-id/thunderid/internal/flow/flowexec"
	"github.com/thunder-id/thunderid/internal/flow/session"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/resourceindicators"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	oauth2utils "github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// cibaMaxBindingMessageLength is the maximum number of characters allowed in a binding_message.
const cibaMaxBindingMessageLength = 256

const cibaIDTokenHintDefaultMaxAgeDays = 30

// CIBAServiceInterface defines the interface for the CIBA backchannel authentication service.
// It covers the full lifecycle: initiation, callback, and token-endpoint polling operations.
// The grant handler uses this interface instead of the raw store so the store stays private.
type CIBAServiceInterface interface {
	InitiateBackchannelAuth(
		ctx context.Context, request *BackchannelAuthRequest, oauthApp *providers.OAuthClient,
	) (*BackchannelAuthResponse, *CIBAError)
	HandleCallback(ctx context.Context, authReqID, assertion string) *CIBAError

	// Polling operations used by the CIBA grant handler at the token endpoint.
	GetByAuthReqID(ctx context.Context, authReqID string) (*CIBAAuthRequest, error)
	UpdateLastPolled(ctx context.Context, authReqID string, polledAt time.Time) error
	UpdateState(ctx context.Context, authReqID string, state CIBARequestState) error
	MarkConsumed(ctx context.Context, authReqID string) (bool, error)
}

// cibaService implements the CIBAServiceInterface.
type cibaService struct {
	cfg             oauthconfig.Config
	store           CIBARequestStoreInterface
	flowExecService flowexec.FlowExecServiceInterface
	jwtService      jwt.JWTServiceInterface
	inboundClient   providers.ActorProvider
	resourceService providers.ResourceServerProvider
	governance      providers.IdentityGovernanceProvider
	authzDetails    providers.AuthorizationDetailProvider
	logger          *log.Logger
}

// newCIBAService creates a new instance of cibaService with injected dependencies.
func newCIBAService(
	store CIBARequestStoreInterface,
	flowExecService flowexec.FlowExecServiceInterface,
	jwtService jwt.JWTServiceInterface,
	actorProvider providers.ActorProvider,
	resourceService providers.ResourceServerProvider,
	governance providers.IdentityGovernanceProvider,
	authzDetails providers.AuthorizationDetailProvider,
	cfg oauthconfig.Config,
) CIBAServiceInterface {
	return &cibaService{
		cfg:             cfg,
		store:           store,
		flowExecService: flowExecService,
		jwtService:      jwtService,
		inboundClient:   actorProvider,
		resourceService: resourceService,
		governance:      governance,
		authzDetails:    authzDetails,
		logger:          log.GetLogger().With(log.String(log.LoggerKeyComponentName, "CIBAService")),
	}
}

// refusePublicClient returns the refusal for a client that authenticates with the none method, because CIBA
// requires a confidential client. It returns nil for any other client.
func refusePublicClient(oauthApp *providers.OAuthClient) *CIBAError {
	if oauthApp == nil || oauthApp.TokenEndpointAuthMethod != providers.TokenEndpointAuthMethodNone {
		return nil
	}
	return &CIBAError{
		Code:    oauth2const.ErrorInvalidClient,
		Message: "The CIBA grant type requires a confidential client",
	}
}

// InitiateBackchannelAuth validates the request, resolves the user, initiates an authentication flow,
// persists a CIBA request, and returns the auth_req_id with polling metadata.
func (s *cibaService) InitiateBackchannelAuth(
	ctx context.Context, request *BackchannelAuthRequest, oauthApp *providers.OAuthClient,
) (*BackchannelAuthResponse, *CIBAError) {
	if !oauthApp.IsAllowedGrantType(providers.GrantTypeCIBA) {
		return nil, &CIBAError{
			Code:    oauth2const.ErrorUnauthorizedClient,
			Message: "The client is not authorized to use the CIBA grant type",
		}
	}
	if cibaErr := refusePublicClient(oauthApp); cibaErr != nil {
		return nil, cibaErr
	}

	scopes := utils.ParseStringArray(request.Scope, " ")
	if validationErr := validateBackchannelAuthRequest(request, scopes); validationErr != nil {
		return nil, validationErr
	}

	authReqID, err := utils.GenerateUUIDv7()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate auth_req_id", log.Error(err))
		return nil, &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication request",
		}
	}

	expiresIn := resolveExpiresIn(request.RequestedExpiry)

	requestedDetails, encodedDetails, errResp, err := oauth2utils.PrepareAuthorizationDetails(
		ctx, s.authzDetails, json.RawMessage(request.AuthorizationDetails))
	if errResp != nil {
		return nil, &CIBAError{Code: errResp.Error, Message: errResp.ErrorDescription}
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to encode authorization details", log.Error(err))
		return nil, &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication request",
		}
	}

	// Separate OIDC (standard) and permission scopes — mirrors the authorization_code path exactly.
	// auth code uses SeparateOIDCAndNonOIDCScopes + ResolveAndDownscope; no scopeValidator needed.
	oidcScopes, permissionScopes := oauth2utils.SeparateOIDCAndNonOIDCScopes(request.Scope, oauthApp.ScopeClaims)

	// Bind the request to a single target resource server before consent, mirroring authorization_code.
	// OIDC-only (no resource, permission scopes or authorization details) stays unbound; any other request
	// resolves an explicit resource or the configured default, rejecting with invalid_target when none applies.
	targetRS, rsErr := resourceindicators.ResolveAudienceBinding(
		ctx, s.resourceService, request.Resources, permissionScopes, len(requestedDetails) > 0)
	if rsErr != nil {
		return nil, &CIBAError{Code: rsErr.Error, Message: rsErr.ErrorDescription}
	}

	var effectiveResources []string
	resourceServerIdentifier := ""
	if targetRS != nil {
		downscoped, dErr := resourceindicators.DownscopeToResourceServer(
			ctx, s.resourceService, targetRS.ID, permissionScopes)
		if dErr != nil {
			return nil, &CIBAError{Code: dErr.Error, Message: dErr.ErrorDescription}
		}
		permissionScopes = downscoped
		effectiveResources = []string{targetRS.Identifier}
		resourceServerIdentifier = targetRS.Identifier
	}
	cacheTTL := strconv.FormatInt(
		tokenservice.ResolveUserAttributesCacheTTL(s.cfg, oauthApp, oauth2const.CIBAMaxExpiresInSeconds), 10)

	// authReqID is injected into runtime data for two reasons:
	//   a) auth_assert_executor binds it as the authorization_request_id claim in the assertion JWT,
	//      enabling the callback to verify this assertion authorizes this specific request.
	//   b) invite_executor includes it in the notification link URL so Gate UI can pass it
	//      back in the CIBA callback call on flow completion.
	bindingMessage := request.BindingMessage
	if bindingMessage == "" {
		bindingMessage = defaultBindingMessage(authReqID)
	}

	runtimeData := map[string]string{
		flowcm.RuntimeKeyAuthorizationRequestID:      authReqID,
		flowcm.RuntimeKeyCallbackType:                string(providers.GrantTypeCIBA),
		flowcm.RuntimeKeyClientID:                    oauthApp.ClientID,
		flowcm.RuntimeKeyRequestedPermissions:        utils.StringifyStringArray(permissionScopes, " "),
		flowcm.RuntimeKeyResourceServerIdentifier:    resourceServerIdentifier,
		flowcm.RuntimeKeyRequiredEssentialAttributes: "",
		flowcm.RuntimeKeyRequiredOptionalAttributes: getRequiredOptionalAttributes(
			append(oidcScopes, permissionScopes...), oauthApp),
		flowcm.RuntimeKeyUserAttributesCacheTTLSeconds: cacheTTL,
		flowcm.RuntimeKeyBindingMessage:                bindingMessage,
		flowcm.RuntimeKeyForceConsentReprompt:          "true",
	}
	if request.ACRValues != "" {
		runtimeData[flowcm.RuntimeKeyRequestedAuthClasses] = request.ACRValues
	}
	if len(requestedDetails) > 0 {
		runtimeData[flowcm.RuntimeKeyRequestedAuthorizationDetails] = encodedDetails
	}

	loginHint := request.LoginHint
	if request.IDTokenHint != "" {
		sub, hintErr := s.validateIDTokenHint(ctx, request.IDTokenHint)
		if hintErr != nil {
			return nil, hintErr
		}
		loginHint = sub
	}

	flowStep, flowErr := s.flowExecService.InitiateAndExecute(ctx, &flowexec.FlowInitContext{
		ApplicationID:     oauthApp.ID,
		FlowType:          string(providers.FlowTypeCIBA),
		RuntimeData:       runtimeData,
		SharedRuntimeData: calledFlowRuntimeData(runtimeData, session.ClientInfoFrom(ctx)),
		ExpirySeconds:     expiresIn,
		InitialInputs: map[string]string{
			oauth2const.RequestParamLoginHint: loginHint,
		},
		InitiatorRequest: &providers.InitiatorRequest{
			Headers:     utils.FilterSensitiveHeaders(request.Headers),
			QueryParams: utils.FilterSensitiveQueryParams(request.QueryParams),
		},
	})
	if flowErr != nil {
		s.logger.Error(ctx, "Failed to initiate and execute CIBA authentication flow",
			log.String("error_code", flowErr.Code))
		return nil, &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication request",
		}
	}

	if flowStep.Status == providers.FlowStatusError {
		return nil, mapFlowErrorToCIBAError(flowStep.Error.Code)
	}

	now := time.Now()
	cibaRequest := &CIBAAuthRequest{
		AuthReqID:      authReqID,
		ClientID:       oauthApp.ClientID,
		StandardScopes: utils.StringifyStringArray(oidcScopes, " "),
		Resources:      effectiveResources,
		State:          CIBAStatePending,
		ExpiryTime:     now.Add(time.Duration(expiresIn) * time.Second),

		AuthorizationDetails: requestedDetails,
	}
	if storeErr := s.store.Add(ctx, cibaRequest); storeErr != nil {
		s.logger.Error(ctx, "Failed to store CIBA authentication request", log.Error(storeErr))
		return nil, &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication request",
		}
	}

	return &BackchannelAuthResponse{
		AuthReqID: authReqID,
		ExpiresIn: expiresIn,
		Interval:  oauth2const.CIBADefaultIntervalSeconds,
	}, nil
}

// loadPendingRequestForCallback loads the request a flow callback refers to and verifies the assertion
// against it: the request must exist, still be pending and unexpired, and the assertion must carry a
// valid signature for the owning client's audience. Shared by the success and failure callbacks.
func (s *cibaService) loadPendingRequestForCallback(
	ctx context.Context, authReqID, assertion string) (*CIBAAuthRequest, *CIBAError) {
	if authReqID == "" || assertion == "" {
		return nil, &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "auth_req_id and assertion are required",
		}
	}

	record, err := s.store.GetByID(ctx, authReqID)
	if err != nil {
		if errors.Is(err, ErrCIBARequestNotFound) {
			return nil, &CIBAError{
				Code:    oauth2const.ErrorInvalidRequest,
				Message: "Invalid auth_req_id",
			}
		}
		s.logger.Error(ctx, "Failed to retrieve CIBA authentication request", log.Error(err))
		return nil, &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}

	if record.State != CIBAStatePending {
		return nil, &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "Backchannel authentication request is not pending",
		}
	}
	if record.ExpiryTime.Before(time.Now()) {
		return nil, &CIBAError{
			Code:    oauth2const.ErrorExpiredToken,
			Message: "Backchannel authentication request has expired",
		}
	}

	// Resolve the owning client to obtain the expected audience (the app entity ID used as the
	// assertion `aud`) for defense-in-depth audience validation during signature verification.
	expectedAud, cibaErr := s.resolveExpectedAudience(ctx, record.ClientID)
	if cibaErr != nil {
		if cibaErr.Code == oauth2const.ErrorServerError {
			s.failUncheckedRequest(ctx, authReqID, assertion)
		}
		return nil, cibaErr
	}

	if verifyErr := s.jwtService.VerifyJWT(ctx, assertion, expectedAud, ""); verifyErr != nil {
		s.logger.Debug(ctx, "Assertion verification failed",
			log.String("error", verifyErr.Error.DefaultValue))
		return nil, &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "Invalid assertion signature",
		}
	}

	return record, nil
}

// HandleCallback verifies the flow assertion and applies its outcome to the request. The assertion is
// either an authentication assertion from a completed flow or a signed error assertion minted when the
// flow terminated in failure; only the latter carries the flow error type claim, so that claim selects
// the branch.
func (s *cibaService) HandleCallback(ctx context.Context, authReqID, assertion string) *CIBAError {
	record, cibaErr := s.loadPendingRequestForCallback(ctx, authReqID, assertion)
	if cibaErr != nil {
		return cibaErr
	}

	claims, authTime, decodeErr := decodeAttributesFromAssertion(assertion)
	if decodeErr != nil {
		s.logger.Error(ctx, "Failed to decode assertion claims", log.Error(decodeErr))
		return &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}

	if claims.flowErrorType != "" {
		// Cannot fail: the same assertion decoded successfully above.
		errClaims, _ := oauth2utils.DecodeFlowErrorAssertionClaims(assertion)
		return s.handleFailedCallback(ctx, record, errClaims)
	}

	return s.handleSuccessCallback(ctx, record, claims, authTime)
}

// handleSuccessCallback enforces the sub binding of a verified authentication assertion and marks the
// request authenticated.
func (s *cibaService) handleSuccessCallback(ctx context.Context, record *CIBAAuthRequest,
	claims assertionClaims, authTime time.Time) *CIBAError {
	authReqID := record.AuthReqID

	// Bind the assertion to this specific CIBA request. The auth_req_id is threaded through the
	// flow runtime data into the assertion as the authorization_request_id claim; requiring it to
	// match the record prevents an assertion minted for one CIBA request from authorizing another
	// (e.g. a narrow-scope authentication being replayed against a broader-scope request for the same user).
	if claims.authReqID == "" || claims.authReqID != record.AuthReqID {
		s.logger.Debug(ctx, "Assertion is not bound to the backchannel authentication request",
			log.MaskedString("auth_req_id", authReqID))
		return &CIBAError{
			Code:    oauth2const.ErrorAccessDenied,
			Message: "Assertion does not match the backchannel authentication request",
		}
	}

	// The user ID is first known here, extracted from the assertion sub claim.
	// It was not pre-resolved at request initiation; the flow's identifying executor
	// resolves it from the login_hint during server-side execution.
	if claims.userID == "" {
		s.logger.Debug(ctx, "Assertion subject is missing",
			log.MaskedString("auth_req_id", authReqID))
		return &CIBAError{
			Code:    oauth2const.ErrorAccessDenied,
			Message: "Assertion subject is missing",
		}
	}

	if authTime.IsZero() {
		authTime = time.Now()
	}

	// Build AuthorizedScopes — mirrors auth code callback exactly:
	//   StandardScopes (OIDC) were stored at initiation, no client lookup needed here.
	//   authorized_permissions from the assertion replaces the permission scopes.
	permissionScopeList := utils.ParseStringArray(claims.authorizedPermissions, " ")
	authorizedScopes := utils.StringifyStringArray(
		append(utils.ParseStringArray(record.StandardScopes, " "), permissionScopeList...),
		" ")

	// A flow that did not decide on the requested details is denied rather than issuing unapproved ones.
	var grantedDetails []providers.AuthorizationDetail
	if len(record.AuthorizationDetails) > 0 {
		if claims.grantedAuthorizationDetails == nil {
			s.logger.Debug(ctx, "The flow did not record a decision on the authorization details")
			const description = "Authorization details were not approved"
			if err := s.store.MarkFailed(ctx, authReqID, CIBAStateDenied, description); err != nil {
				s.logger.Error(ctx, "Failed to deny CIBA authentication request", log.Error(err))
			}
			return &CIBAError{Code: oauth2const.ErrorAccessDenied, Message: description}
		}
		grantedDetails = claims.grantedAuthorizationDetails
	}

	binding, err := tokenservice.ResolveBinding(providers.GrantTypeCIBA,
		tokenservice.SessionBinding{SessionID: claims.sessionID, TokenFamilyID: claims.tokenFamilyID})
	if err != nil {
		s.logger.Error(ctx, "Failed to resolve the CIBA grant's binding", log.Error(err))
		return &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}

	if markErr := s.store.MarkAuthenticated(ctx, authReqID, &CIBAApproval{
		UserID:               claims.userID,
		SubjectID:            claims.subjectID,
		SubjectCategory:      claims.subjectCategory,
		AuthorizedScopes:     authorizedScopes,
		AttributeCacheID:     claims.attributeCacheID,
		CompletedACR:         claims.completedACR,
		SessionID:            binding.SessionID,
		TokenFamilyID:        binding.TokenFamilyID,
		AuthTime:             authTime,
		AuthorizationDetails: grantedDetails,
	}); markErr != nil {
		s.logger.Error(ctx, "Failed to mark CIBA authentication request as authenticated",
			log.Error(markErr))
		return &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}

	return nil
}

// handleFailedCallback marks the request DENIED (end-user failure) or FAILED (server-side failure) for
// a verified error assertion, so the polling token endpoint returns access_denied or a 500. It returns
// nil once the state transition succeeds; the *CIBAError return only reports whether the callback op
// itself succeeded.
func (s *cibaService) handleFailedCallback(
	ctx context.Context, record *CIBAAuthRequest, claims oauth2utils.FlowErrorAssertionClaims) *CIBAError {
	authReqID := record.AuthReqID

	// Bind the assertion to this specific CIBA request (same protection as the success callback).
	if claims.AuthorizationRequestID != record.AuthReqID {
		s.logger.Debug(ctx, "Error assertion is not bound to the backchannel authentication request",
			log.MaskedString("auth_req_id", authReqID))
		return &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "Error assertion does not match the backchannel authentication request",
		}
	}

	targetState := CIBAStateFailed
	if claims.ErrorType == flowcm.FlowErrorTypeEndUser {
		targetState = CIBAStateDenied
	} else if !s.cfg.OAuth.SendServerErrorsToClientEnabled() {
		// The deployment opts out of reporting server errors. There is no error page to fall back
		// to here, so the request is left pending for the polling client to time out on.
		s.logger.Debug(ctx, "Not failing backchannel authentication request on a server error",
			log.String("flowErrorType", claims.ErrorType))
		return nil
	}
	s.logger.Debug(ctx, "Failing backchannel authentication request",
		log.String("state", string(targetState)),
		log.String("flowErrorType", claims.ErrorType),
		log.String("flowErrorDescription", claims.Description))
	if err := s.store.MarkFailed(ctx, authReqID, targetState, ""); err != nil {
		if errors.Is(err, ErrCIBARequestNotPending) {
			s.logger.Debug(ctx, "Backchannel authentication request left the pending state before it could be failed")
			return &CIBAError{
				Code:    oauth2const.ErrorInvalidRequest,
				Message: "Backchannel authentication request is not pending",
			}
		}
		s.logger.Error(ctx, "Failed to update CIBA authentication request state",
			log.String("state", string(targetState)), log.Error(err))
		return &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}
	return nil
}

// failUncheckedRequest marks a pending request FAILED when its client could not be resolved or its
// access could not be checked, so the polling client stops waiting. The assertion must still verify,
// without the audience, and be bound to the request. A deployment that does not report server errors
// leaves the request pending, as handleFailedCallback does.
func (s *cibaService) failUncheckedRequest(ctx context.Context, authReqID, assertion string) {
	if !s.cfg.OAuth.SendServerErrorsToClientEnabled() {
		return
	}
	if verifyErr := s.jwtService.VerifyJWT(ctx, assertion, "", ""); verifyErr != nil {
		return
	}
	claims, _, decodeErr := decodeAttributesFromAssertion(assertion)
	if decodeErr != nil || claims.authReqID != authReqID {
		return
	}
	s.logger.Debug(ctx, "Failing backchannel authentication request; its client could not be checked",
		log.MaskedString("auth_req_id", authReqID))
	if err := s.UpdateState(ctx, authReqID, CIBAStateFailed); err != nil {
		s.logger.Error(ctx, "Failed to update CIBA authentication request state",
			log.String("state", string(CIBAStateFailed)), log.Error(err))
	}
}

// resolveExpectedAudience resolves the app entity ID for the given client ID, which the flow uses
// as the assertion `aud`. It returns an empty string (skipping the audience check) when the client no
// longer exists; the authorization_request_id binding remains the primary protection in that case. A
// failed lookup or a held client refuses the callback.
func (s *cibaService) resolveExpectedAudience(ctx context.Context, clientID string) (string, *CIBAError) {
	app, svcErr := s.inboundClient.GetOAuthClientByClientID(ctx, clientID)
	if svcErr != nil {
		return "", &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}
	if app == nil {
		return "", nil
	}

	held, svcErr := oauth2utils.IsClientHeld(ctx, s.governance, app)
	if svcErr != nil {
		return "", &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication callback",
		}
	}
	if held {
		s.logger.Debug(ctx, "Refusing a backchannel authentication callback for an unavailable application")
		return "", &CIBAError{
			Code:    oauth2const.ErrorUnauthorizedClient,
			Message: "This application is currently unavailable",
		}
	}
	return app.ID, nil
}

// mapFlowErrorToCIBAError maps a flow failure to the appropriate CIBA error.
// Not-found and ambiguous-identity failures map to unknown_user_id per CIBA Core 1.0 §7.3.
func mapFlowErrorToCIBAError(failureCode string) *CIBAError {
	switch failureCode {
	case executor.ErrEntityNotFound.Code, executor.ErrAmbiguousEntityIdentity.Code:
		return &CIBAError{
			Code:    oauth2const.ErrorUnknownUserID,
			Message: "Unable to resolve the user for the provided login_hint",
		}
	default:
		return &CIBAError{
			Code:    oauth2const.ErrorServerError,
			Message: "Failed to process backchannel authentication request",
		}
	}
}

// validateIDTokenHint decodes and validates the id_token_hint, returning the subject claim on success.
func (s *cibaService) validateIDTokenHint(ctx context.Context, idTokenHint string) (string, *CIBAError) {
	// A hint must carry the generic JWT type ID tokens use, which keeps out access, refresh and logout tokens.
	header, err := jwt.DecodeJWTHeader(idTokenHint)
	if err != nil {
		return "", &CIBAError{Code: oauth2const.ErrorInvalidRequest, Message: "id_token_hint is not a valid JWT"}
	}
	if typ, _ := header["typ"].(string); typ != jwt.TokenTypeJWT {
		return "", &CIBAError{Code: oauth2const.ErrorInvalidRequest, Message: "id_token_hint is not an ID token"}
	}
	payload, err := jwt.DecodeJWTPayload(idTokenHint)
	if err != nil {
		return "", &CIBAError{Code: oauth2const.ErrorInvalidRequest, Message: "id_token_hint is not a valid JWT"}
	}
	// Refresh tokens minted before rt+jwt share the generic type with ID tokens; this claim marks them.
	// TODO: Remove on the next major version, once no pre-rt+jwt refresh token can still be valid.
	if _, isRefreshToken := payload[oauth2const.ClaimAccessTokenSubject]; isRefreshToken {
		return "", &CIBAError{Code: oauth2const.ErrorInvalidRequest, Message: "id_token_hint is not an ID token"}
	}

	configuredIssuer := s.cfg.JWT.Issuer
	if iss, _ := payload[oauth2const.ClaimIss].(string); iss != configuredIssuer {
		return "", &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "id_token_hint was not issued by this server",
		}
	}

	sub, _ := payload[oauth2const.ClaimSub].(string)
	if sub == "" {
		return "", &CIBAError{Code: oauth2const.ErrorInvalidRequest, Message: "id_token_hint is missing the sub claim"}
	}

	if sigErr := s.jwtService.VerifyJWTSignature(ctx, idTokenHint); sigErr != nil {
		s.logger.Debug(ctx, "id_token_hint signature verification failed",
			log.String("error_code", sigErr.Code))
		return "", &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "id_token_hint signature verification failed",
		}
	}

	exp, ok := payload[oauth2const.ClaimExp].(float64)
	if !ok {
		return "", &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "id_token_hint is missing the exp claim",
		}
	}

	maxAgeDays := s.cfg.OAuth.CIBA.IDTokenHintMaxAgeDays
	if maxAgeDays == 0 {
		maxAgeDays = cibaIDTokenHintDefaultMaxAgeDays
	}
	if time.Now().Unix() > int64(exp)+int64(maxAgeDays)*24*60*60 {
		return "", &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "id_token_hint has exceeded the maximum allowed staleness period",
		}
	}

	return sub, nil
}

// validateBackchannelAuthRequest validates the required parameters of a backchannel authentication request.
func validateBackchannelAuthRequest(request *BackchannelAuthRequest, scopes []string) *CIBAError {
	if request.LoginHint == "" && request.IDTokenHint == "" {
		return &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "A user hint is required",
		}
	}
	if len(scopes) == 0 {
		return &CIBAError{
			Code:    oauth2const.ErrorInvalidRequest,
			Message: "scope is required",
		}
	}
	if !slices.Contains(scopes, oauth2const.ScopeOpenID) {
		return &CIBAError{
			Code:    oauth2const.ErrorInvalidScope,
			Message: "scope must include openid",
		}
	}
	if bindingErr := validateBindingMessage(request.BindingMessage); bindingErr != nil {
		return bindingErr
	}
	return nil
}

// validateBindingMessage enforces the CIBA Core 1.0 §7.1 constraints on the optional binding_message:
// it must be relatively short and consist of plain, printable characters suitable for display.
func validateBindingMessage(bindingMessage string) *CIBAError {
	if bindingMessage == "" {
		return nil
	}
	if utf8.RuneCountInString(bindingMessage) > cibaMaxBindingMessageLength {
		return &CIBAError{
			Code:    oauth2const.ErrorInvalidBindingMessage,
			Message: "binding_message exceeds the maximum allowed length",
		}
	}
	for _, r := range bindingMessage {
		if !unicode.IsPrint(r) {
			return &CIBAError{
				Code:    oauth2const.ErrorInvalidBindingMessage,
				Message: "binding_message contains unsupported characters",
			}
		}
	}
	return nil
}

// resolveExpiresIn clamps a client-requested expiry to the server maximum, defaulting when unset or invalid.
func resolveExpiresIn(requestedExpiry string) int64 {
	if requestedExpiry == "" {
		return oauth2const.CIBADefaultExpiresInSeconds
	}
	requested, err := strconv.ParseInt(strings.TrimSpace(requestedExpiry), 10, 64)
	if err != nil || requested <= 0 {
		return oauth2const.CIBADefaultExpiresInSeconds
	}
	if requested > oauth2const.CIBAMaxExpiresInSeconds {
		return oauth2const.CIBAMaxExpiresInSeconds
	}
	return requested
}

// defaultBindingMessage returns a generic authorization context message used when the client
// does not supply a binding_message. The message is shown to the user in the notification
// so they understand why authentication is being requested.
// defaultBindingMessage derives a request-specific message from authReqID so concurrent
// requests can be correlated by the user. The short code is extracted from the UUID.
func defaultBindingMessage(authReqID string) string {
	clean := strings.ReplaceAll(authReqID, "-", "")
	if len(clean) < 8 {
		return "An authentication request has been initiated on your behalf. Please review and confirm."
	}
	code := strings.ToUpper(clean[:4] + "-" + clean[4:8])
	return "An authentication request has been initiated on your behalf. Code: " + code + ". Please review and confirm."
}

// GetByAuthReqID retrieves a CIBA authentication request by ID. Used by the grant handler at the
// token endpoint to check request state without exposing the store directly.
func (s *cibaService) GetByAuthReqID(ctx context.Context, authReqID string) (*CIBAAuthRequest, error) {
	return s.store.GetByID(ctx, authReqID)
}

// UpdateLastPolled updates the last polled timestamp of a CIBA authentication request.
func (s *cibaService) UpdateLastPolled(ctx context.Context, authReqID string, polledAt time.Time) error {
	return s.store.UpdateLastPolled(ctx, authReqID, polledAt)
}

// UpdateState updates the state of a CIBA authentication request.
func (s *cibaService) UpdateState(ctx context.Context, authReqID string, state CIBARequestState) error {
	return s.store.UpdateState(ctx, authReqID, state)
}

// MarkConsumed atomically transitions an authenticated request to consumed.
func (s *cibaService) MarkConsumed(ctx context.Context, authReqID string) (bool, error) {
	return s.store.MarkConsumed(ctx, authReqID)
}

// decodeAttributesFromAssertion decodes claims from the flow assertion JWT using the shared
// base decoder, then extracts the CIBA-specific and permission claims.
func decodeAttributesFromAssertion(assertion string) (assertionClaims, time.Time, error) {
	base, payload, err := oauth2utils.DecodeFlowAssertionClaims(assertion)
	if err != nil {
		return assertionClaims{}, time.Time{}, fmt.Errorf("failed to decode assertion: %w", err)
	}

	claims := assertionClaims{
		userID:           base.UserID,
		subjectID:        base.SubjectID,
		attributeCacheID: base.AttributeCacheID,
		completedACR:     base.CompletedACR,
		sessionID:        base.SessionID,
		tokenFamilyID:    base.TokenFamilyID,
	}

	if v, ok := payload[oauth2const.ClaimSubjectType].(string); ok {
		claims.subjectCategory = v
	}

	if v, ok := payload[oauth2const.ClaimAuthorizationRequestID]; ok {
		strValue, ok := v.(string)
		if !ok {
			return assertionClaims{}, time.Time{}, errors.New("JWT 'authorization_request_id' claim is not a string")
		}
		claims.authReqID = strValue
	}

	if v, ok := payload["authorized_permissions"].(string); ok {
		claims.authorizedPermissions = v
	}

	// Read from the claim's JSON text so numbers are kept exactly.
	grantedClaim, hasGranted, err := jwt.DecodeJWTClaim(assertion, oauth2const.ClaimGrantedAuthorizationDetails)
	if err != nil {
		return assertionClaims{}, time.Time{}, err
	}
	if hasGranted {
		granted, err := authzdetailcommon.GrantedFromClaim(grantedClaim)
		if err != nil {
			return assertionClaims{}, time.Time{}, err
		}
		claims.grantedAuthorizationDetails = granted
	}

	if v, ok := payload[flowcm.ClaimFlowErrorType].(string); ok {
		claims.flowErrorType = v
	}

	return claims, base.AuthTime, nil
}
