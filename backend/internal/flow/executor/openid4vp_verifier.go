// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"cmp"
	"errors"
	"fmt"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/authn/openid4vp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// openid4vpVerifier drives an OpenID4VP presentation as a flow step: it
// initiates a request (returning QR / deep-link data) and then polls until the
// wallet's response is verified, surfacing the verified holder as the
// authenticated user.
type openid4vpVerifier struct {
	providers.Executor
	service       openid4vp.OpenID4VPServiceInterface
	authnProvider providers.AuthnProviderManager
	idpService    providers.IDPProvider
	logger        *log.Logger
}

func newOpenID4VPVerifier(
	flowFactory core.FlowFactoryInterface, service openid4vp.OpenID4VPServiceInterface,
	idpService providers.IDPProvider, authnProvider providers.AuthnProviderManager,
) providers.Executor {
	base := flowFactory.CreateExecutor(
		ExecutorNameOpenID4VPVerify,
		providers.ExecutorTypeAuthentication,
		[]providers.Input{},
		[]providers.Input{},
		&providers.ExecutorMeta{
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyPresentationDefinitionID, IsRequired: true},
				{Property: common.NodePropertyAllowAuthenticationWithoutLocalUser},
			},
		},
	)
	return &openid4vpVerifier{
		Executor:      base,
		service:       service,
		authnProvider: authnProvider,
		idpService:    idpService,
		logger:        log.GetLogger().With(log.String(log.LoggerKeyExecutorName, ExecutorNameOpenID4VPVerify)),
	}
}

// Execute initiates the request on first entry and polls for the result on
// subsequent entries.
func (e *openid4vpVerifier) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := e.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}

	state := ctx.RuntimeData[common.RuntimeKeyOpenID4VPState]
	if state == "" {
		return e.initiate(ctx, execResp, logger)
	}
	return e.poll(ctx, state, execResp, logger)
}

// initiate starts a new request and returns the QR / deep-link data as a view.
func (e *openid4vpVerifier) initiate(
	ctx *providers.NodeContext, execResp *providers.ExecutorResponse, logger *log.Logger,
) (*providers.ExecutorResponse, error) {
	definitionID := presentationDefinitionID(ctx)
	if definitionID == "" {
		logger.Error(ctx.Context, "OpenID4VP node is missing the presentation_definition_id property")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrOpenID4VPDefinitionNotConfigured
		return execResp, nil
	}
	init, svcErr := e.service.Initiate(ctx.Context, definitionID, true)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Failed to initiate OpenID4VP request",
				log.String("definitionID", definitionID), log.String("errorCode", svcErr.Code))
		} else {
			logger.Error(ctx.Context, "Failed to initiate OpenID4VP request",
				log.String("definitionID", definitionID), log.String("errorCode", svcErr.Code))
		}
		execResp.Status = providers.ExecFailure
		switch svcErr.Code {
		case openid4vp.ErrorDefinitionNotForSignIn.Code:
			execResp.Error = &ErrOpenID4VPDefinitionNotForSignIn
		case openid4vp.ErrorDefinitionWithoutTrustedIssuers.Code:
			execResp.Error = &ErrOpenID4VPDefinitionWithoutTrustedIssuers
		default:
			execResp.Error = &ErrOpenID4VPInitiateFailed
		}
		return execResp, nil
	}

	execResp.RuntimeData[common.RuntimeKeyOpenID4VPState] = init.State
	setQRData(execResp, init.ClientID, init.RequestURI, init.WalletURI)
	execResp.Status = providers.ExecUserInputRequired
	return execResp, nil
}

// presentationDefinitionID reads the presentation_definition_id from node
// properties, returning "" when the node has not configured one.
func presentationDefinitionID(ctx *providers.NodeContext) string {
	if ctx.NodeProperties != nil {
		if v, ok := ctx.NodeProperties[propertyKeyPresentationDefinitionID].(string); ok {
			return v
		}
	}
	return ""
}

// setQRData populates the QR / deep-link payload for the client.
func setQRData(execResp *providers.ExecutorResponse, clientID, requestURI, walletURI string) {
	execResp.AdditionalData[common.DataOpenID4VPClientID] = clientID
	execResp.AdditionalData[common.DataOpenID4VPRequestURI] = requestURI
	execResp.AdditionalData[common.DataOpenID4VPWalletURI] = walletURI
}

// poll checks the request result, completing, failing, or continuing to wait.
func (e *openid4vpVerifier) poll(
	ctx *providers.NodeContext, state string, execResp *providers.ExecutorResponse, logger *log.Logger,
) (*providers.ExecutorResponse, error) {
	rs, svcErr := e.service.GetResult(ctx.Context, state)
	if svcErr != nil {
		logger.Debug(ctx.Context, "OpenID4VP request state not found or expired",
			log.String("errorCode", svcErr.Code))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrOpenID4VPExpired
		return execResp, nil
	}

	switch rs.Status {
	case openid4vp.StatusExpired:
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrOpenID4VPExpired
	case openid4vp.StatusCompleted:
		if err := e.authenticate(ctx, rs, execResp, logger); err != nil {
			return nil, err
		}
		if execResp.Status == providers.ExecFailure {
<<<<<<< HEAD
=======
			delete(ctx.RuntimeData, common.RuntimeKeyOpenID4VPState)
			execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusFailed)
>>>>>>> f58ac5ccc (Bug fixes and integration tests added)
			return execResp, nil
		}
		delete(ctx.RuntimeData, common.RuntimeKeyOpenID4VPState)
		execResp.Status = providers.ExecComplete
<<<<<<< HEAD
=======
		execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusCompleted)
	case openid4vp.StatusUserCodeIssued:
		e.confirmUserCode(ctx, rs, execResp, logger)
>>>>>>> f58ac5ccc (Bug fixes and integration tests added)
	case openid4vp.StatusFailed:
		logger.Debug(ctx.Context, "OpenID4VP presentation verification failed",
			log.String("reason", rs.FailureReason))
		execResp.Status = providers.ExecFailure
		execResp.Error = verificationFailure(rs.FailureReason)
	default:
		// Still pending: keep the state, re-emit the QR data so the wait view
		// keeps rendering it across polls, and keep the client polling.
		execResp.RuntimeData[common.RuntimeKeyOpenID4VPState] = state
		setQRData(execResp, rs.ClientID, rs.RequestURI,
			openid4vp.WalletAuthorizationURI(rs.ClientID, rs.RequestURI))
		execResp.Status = providers.ExecUserInputRequired
	}
	return execResp, nil
}

<<<<<<< HEAD
// verificationFailure returns the flow error for a presentation that failed verification for reason.
func verificationFailure(reason string) *tidcommon.ServiceError {
	return tidcommon.CustomServiceError(ErrOpenID4VPVerificationFailed, tidcommon.I18nMessage{
		Key:          ErrOpenID4VPVerificationFailed.ErrorDescription.Key,
		DefaultValue: "OpenID4VP presentation verification failed: {{param(reason)}}",
		Params:       map[string]string{"reason": reason},
	})
=======
// confirmUserCode asks for the user code shown on the wallet device and, once it is entered and
// confirmed, authenticates the verified holder.
func (e *openid4vpVerifier) confirmUserCode(
	ctx *providers.NodeContext, rs *openid4vp.RequestState, execResp *providers.ExecutorResponse,
	logger *log.Logger,
) {
	userCode, _ := ctx.ConsumeInput(userInputUserCode)
	if userCode == "" {
		e.requestUserCode(execResp, rs, nil)
		return
	}

	confirmed, svcErr := e.service.ConfirmUserCode(ctx.Context, rs.State, userCode)
	if svcErr != nil {
		switch svcErr.Code {
		case openid4vp.ErrorInvalidUserCode.Code:
			e.requestUserCode(execResp, confirmed, &ErrOpenID4VPInvalidUserCode)
		default:
			logger.Debug(ctx.Context, "OpenID4VP user code confirmation failed",
				log.String("errorCode", svcErr.Code))
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrOpenID4VPUserCodeRejected
		}
		return
	}

	e.authenticate(ctx, confirmed, execResp, logger)
	delete(ctx.RuntimeData, common.RuntimeKeyOpenID4VPState)
	if execResp.Status == providers.ExecFailure {
		return
	}
	execResp.Status = providers.ExecComplete
}

// requestUserCode keeps the request state and asks the client for the user code, with its expiry, the
// attempts remaining and an optional error for a wrong code.
func (e *openid4vpVerifier) requestUserCode(execResp *providers.ExecutorResponse, rs *openid4vp.RequestState,
	svcErr *tidcommon.ServiceError,
) {
	execResp.AdditionalData[common.DataOpenID4VPUserCodeRequired] = dataValueTrue
	execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusUserCodeIssued)
	execResp.AdditionalData[common.DataOpenID4VPUserCodeExpiresAt] = rs.UserCodeExpiresAt.UTC().Format(time.RFC3339)
	execResp.AdditionalData[common.DataOpenID4VPUserCodeAttemptsRemaining] = strconv.Itoa(rs.UserCodeAttemptsRemaining)
	setPollInterval(execResp, e.service.PollInterval(openid4vp.StatusUserCodeIssued))
	execResp.Inputs = e.GetDefaultInputs()
	execResp.ForwardedData = map[string]interface{}{common.ForwardedDataKeyInputs: execResp.Inputs}
	execResp.Error = svcErr
	execResp.Status = providers.ExecUserInputRequired
>>>>>>> f58ac5ccc (Bug fixes and integration tests added)
}

// authenticate passes the verified presentation result through the authn provider
// so that the provider resolves the holder's entity and populates AuthUser via
// the standard chain, just like OAuth/OIDC/Passkey executors.
func (e *openid4vpVerifier) authenticate(
	ctx *providers.NodeContext, rs *openid4vp.RequestState,
	execResp *providers.ExecutorResponse, logger *log.Logger,
) error {
	if rs.Result == nil {
		logger.Error(ctx.Context, "OpenID4VP completed state has no result")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrOpenID4VPVerificationFailed
		return nil
	}
	// A verify-only definition has no subject to resolve a user by, so it cannot sign users in.
	if rs.Result.Subject == "" {
		logger.Debug(ctx.Context, "OpenID4VP definition result carries no subject to sign in with")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrOpenID4VPDefinitionNotForSignIn
		return nil
	}

	existingCtxUserAttributes := make(map[string]interface{})
	if execResp.AuthUser.IsAuthenticated() {
		metadata := core.BuildGetAttributesMetadata(ctx)
		authUser, attributes, err := e.authnProvider.GetUserAttributes(ctx.Context, nil, metadata, execResp.AuthUser)
		if err != nil {
			logger.Warn(ctx.Context,
				"Failed to fetch user attributes for authenticated user, proceeding without attributes")
		} else {
			execResp.AuthUser = authUser
			for key, value := range attributes.Attributes {
				if value != nil {
					existingCtxUserAttributes[key] = value.Value
				}
			}
		}
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeOpenID4VP: &authncommon.OpenID4VPCredential{
			ConnectionID: rs.Result.ConnectionID,
			Subject:      openid4vp.LinkedSubject(rs.Result.SubjectClaim, rs.Result.Subject),
			Claims:       rs.Result.Claims,
		},
	}

	authUser, federatedAttributes, svcErr := e.authnProvider.AuthenticateUser(
		ctx.Context, nil, credentials, nil, federatedSignInMetadata(ctx), execResp.AuthUser)
	if svcErr != nil {
		logger.Debug(ctx.Context, "OpenID4VP authentication through provider failed",
			log.String("errorCode", svcErr.Code))
		if svcErr.Type == tidcommon.ServerErrorType {
			return errors.New("OpenID4VP authentication failed")
		}
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(statedHold(svcErr), svcErr)
		return nil
	}
	execResp.AuthUser = authUser
	// What the sign-in keeps to the session never reaches the claim record.
	if err := writeSessionValues(execResp, takeSessionValues(federatedAttributes)); err != nil {
		return err
	}

	// The consistency check compares the identity on the connection's account-linking attributes, so
	// it cannot be skipped when the connection fails to load.
	idpDTO, svcErr := e.idpService.GetIdentityProvider(ctx.Context, rs.Result.ConnectionID)
	if svcErr != nil {
		return fmt.Errorf("failed to retrieve identity provider %s: %s", rs.Result.ConnectionID, svcErr.Code)
	}
	if !validateFederatedIdentifierConsistency(ctx, idpDTO, federatedAttributes, existingCtxUserAttributes) {
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrInvalidFederatedUser
		return nil
	}

	sub := systemutils.ConvertInterfaceValueToString(federatedAttributes[claimSub])
	if err := setExternalIdentity(execResp, idpDTO, sub, federatedAttributes); err != nil {
		return err
	}
	setFederatedEntityState(ctx.Context, execResp, e.authnProvider)

	if ctx.FlowType != providers.FlowTypeAuthentication {
		return
	}
<<<<<<< HEAD
	return nil
=======
	if isAuthenticationWithoutLocalUserAllowed(ctx) {
		execResp.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning] = dataValueTrue
		return
	}

	authUser, _, svcErr = e.authnProvider.GetEntityReference(ctx.Context, execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr == nil {
		return
	}
	if svcErr.Type == tidcommon.ServerErrorType {
		logger.Error(ctx.Context, "Failed to resolve the local user for the verified OpenID4VP holder",
			log.String("errorCode", svcErr.Code))
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrOpenID4VPUserResolutionFailed
		return
	}
	logger.Debug(ctx.Context, "No local user identified for the verified OpenID4VP holder",
		log.String("errorCode", svcErr.Code))
	execResp.Status = providers.ExecFailure
	execResp.Error = &ErrUserNotFound
>>>>>>> f58ac5ccc (Bug fixes and integration tests added)
}
