// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
<<<<<<< HEAD
	"cmp"
	"errors"
=======
	"strconv"
	"time"
>>>>>>> 349806008 (Fixes #5734)

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/openid4vp"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	// propertyKeyRequireUserCodeConfirmation is the node property that, when set to true, makes the
	// verifier confirm a user code before completing a presentation that finished on another device.
	propertyKeyRequireUserCodeConfirmation = "require_user_code_confirmation"
)

// openid4vpVerifier drives an OpenID4VP presentation as a flow step: it
// initiates a request (returning QR / deep-link data) and then polls until the
// wallet's response is verified, surfacing the verified holder as the
// authenticated user.
type openid4vpVerifier struct {
	providers.Executor
	service       openid4vp.OpenID4VPServiceInterface
	authnProvider providers.AuthnProviderManager
	logger        *log.Logger
}

func newOpenID4VPVerifier(
	flowFactory core.FlowFactoryInterface, service openid4vp.OpenID4VPServiceInterface,
	authnProvider providers.AuthnProviderManager,
) providers.Executor {
	// The user code is one-time use, so a wrong code is not resubmitted by the next status poll.
	defaultInputs := []providers.Input{
		{
			Ref:        "user_code_input",
			Identifier: userInputUserCode,
			Type:       providers.InputTypeOTP,
			Required:   true,
			OneTimeUse: true,
		},
	}
	base := flowFactory.CreateExecutor(
		ExecutorNameOpenID4VPVerify,
		providers.ExecutorTypeAuthentication,
		defaultInputs,
		[]providers.Input{},
		&providers.ExecutorMeta{
			SupportedProperties: []providers.ExecutorSupportedProperties{
				{Property: propertyKeyPresentationDefinitionID, IsRequired: true},
				{Property: common.NodePropertyAllowAuthenticationWithoutLocalUser},
				{Property: propertyKeyRequireUserCodeConfirmation},
			},
		},
	)
	return &openid4vpVerifier{
		Executor:      base,
		service:       service,
		authnProvider: authnProvider,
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
<<<<<<< HEAD
	init, svcErr := e.service.Initiate(ctx.Context, definitionID, true)
=======
	init, svcErr := e.service.Initiate(ctx.Context, openid4vp.InitiateRequest{
		VerifierID:                  definitionID,
		RequireUserCodeConfirmation: requireUserCodeConfirmation(ctx),
		Client: openid4vp.RequestingClient{
			Name:    ctx.Application.Name,
			LogoURI: ctx.Application.LogoURL,
		},
	})
>>>>>>> 349806008 (Fixes #5734)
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
	setQRData(execResp, init.ClientID, init.RequestURI, init.WalletURI,
		init.ExpiresAt, e.service.PollInterval(openid4vp.StatusPending), openid4vp.StatusPending)
	if init.Binding != "" {
		execResp.AdditionalData[common.DataOpenID4VPBinding] = init.Binding
	}

	execResp.Status = providers.ExecUserInputRequired
	return execResp, nil
}

// presentationDefinitionID reads the presentation_definition_id from node
// properties, returning "" when the node has not configured one.
func presentationDefinitionID(ctx *providers.NodeContext) string {
	if ctx.NodeProperties != nil {
		// TODO - Should we change this property name?
		if v, ok := ctx.NodeProperties[propertyKeyPresentationDefinitionID].(string); ok {
			return v
		}
	}
	return ""
}

// requireUserCodeConfirmation reports whether the node sets require_user_code_confirmation to true.
func requireUserCodeConfirmation(ctx *providers.NodeContext) bool {
	require, ok := ctx.NodeProperties[propertyKeyRequireUserCodeConfirmation].(bool)
	return ok && require
}

// setQRData populates the QR / deep-link payload for the client.
func setQRData(execResp *providers.ExecutorResponse, clientID, requestURI, walletURI string, expiresAt time.Time,
	pollInterval time.Duration, status openid4vp.Status) {
	execResp.AdditionalData[common.DataOpenID4VPClientID] = clientID
	execResp.AdditionalData[common.DataOpenID4VPRequestURI] = requestURI
	execResp.AdditionalData[common.DataOpenID4VPWalletURI] = walletURI

	execResp.AdditionalData[common.DataOpenID4VPRequestURIExpiresAt] = expiresAt.UTC().Format(time.RFC3339)
	execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(status)
	setPollInterval(execResp, pollInterval)
}

// setPollInterval tells the client how long to wait before polling again, with 0 meaning stop polling.
func setPollInterval(execResp *providers.ExecutorResponse, pollInterval time.Duration) {
	execResp.AdditionalData[common.DataOpenID4VPPollIntervalSeconds] = strconv.Itoa(int(pollInterval.Seconds()))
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
		execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusExpired)
	case openid4vp.StatusCompleted:
		if err := e.authenticate(ctx, rs, execResp, logger); err != nil {
			return nil, err
		}
		if execResp.Status == providers.ExecFailure {
			execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusFailed)
			return execResp, nil
		}
		delete(ctx.RuntimeData, common.RuntimeKeyOpenID4VPState)
		execResp.Status = providers.ExecComplete
		execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusCompleted)
	case openid4vp.StatusUserCodeIssued:
		e.confirmUserCode(ctx, state, execResp, logger)
	case openid4vp.StatusFailed:
		logger.Debug(ctx.Context, "OpenID4VP presentation verification failed",
			log.String("reason", rs.FailureReason))
		execResp.Status = providers.ExecFailure
<<<<<<< HEAD
		execResp.Error = verificationFailure(rs.FailureReason)
=======
		execResp.Error = tidcommon.CustomServiceError(ErrOpenID4VPVerificationFailed,
			tidcommon.I18nMessage{
				Key:          ErrOpenID4VPVerificationFailed.ErrorDescription.Key,
				DefaultValue: "OpenID4VP presentation verification failed: {{param(reason)}}",
				Params:       map[string]string{"reason": rs.FailureReason},
			})
		execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusFailed)
>>>>>>> 349806008 (Fixes #5734)
	default:
		// Still waiting on the wallet, or on the response_code exchange after StatusVerified: keep
		// the state, re-emit the QR data so the wait view keeps rendering it across polls, and keep
		// the client polling.
		setQRData(execResp, rs.ClientID, rs.RequestURI, rs.WalletURI,
			rs.ExpiresAt, e.service.PollInterval(rs.Status), rs.Status)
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
	ctx *providers.NodeContext, state string, execResp *providers.ExecutorResponse, logger *log.Logger,
) {
	userCode, _ := ctx.ConsumeInput(userInputUserCode)
	if userCode == "" {
		e.requestUserCode(execResp, nil)
		return
	}

	rs, svcErr := e.service.ConfirmUserCode(ctx.Context, state, userCode)
	if svcErr != nil {
		switch svcErr.Code {
		case openid4vp.ErrorInvalidUserCode.Code:
			e.requestUserCode(execResp, &ErrOpenID4VPInvalidUserCode)
		default:
			logger.Debug(ctx.Context, "OpenID4VP user code confirmation failed",
				log.String("errorCode", svcErr.Code))
			execResp.Status = providers.ExecFailure
			execResp.Error = &ErrOpenID4VPUserCodeRejected
		}
		return
	}

	e.authenticate(ctx, rs, execResp, logger)
	if execResp.Status == providers.ExecFailure {
		return
	}
	delete(ctx.RuntimeData, common.RuntimeKeyOpenID4VPState)
	execResp.Status = providers.ExecComplete
}

// requestUserCode keeps the request state and asks the client for the user code, with an optional
// error for a wrong code.
func (e *openid4vpVerifier) requestUserCode(execResp *providers.ExecutorResponse, svcErr *tidcommon.ServiceError,
) {
	execResp.AdditionalData[common.DataOpenID4VPUserCodeRequired] = dataValueTrue
	execResp.AdditionalData[common.DataOpenID4VPRequestStatus] = string(openid4vp.StatusUserCodeIssued)
	setPollInterval(execResp, e.service.PollInterval(openid4vp.StatusUserCodeIssued))
	execResp.Inputs = e.GetDefaultInputs()
	execResp.Error = svcErr
	execResp.Status = providers.ExecUserInputRequired
>>>>>>> 349806008 (Fixes #5734)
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
	// Only a subject whose iss the trusted certificate names can sign in or be recorded as a link: a trusted
	// issuer could otherwise mint another issuer's iss and sub, and the link would resolve that issuer's
	// holder to the minter. The authentication provider refuses it too, but its refusal reaches the flow
	// only as a generic failure, so the reason is stated here.
	if !rs.Result.IssuerTrusted {
		logger.Debug(ctx.Context, "OpenID4VP credential issuer is not trusted for sign-in")
		execResp.Status = providers.ExecFailure
		execResp.Error = verificationFailure(openid4vp.ErrorUntrustedHolderIssuer.ErrorDescription.DefaultValue)
		return nil
	}
	linkSubject := ""
	if rs.Result.SubjectClaim != "" {
		linkSubject = openid4vp.LinkedSubject(rs.Result.SubjectClaim, rs.Result.Subject)
	}
	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeOpenID4VP: &authncommon.OpenID4VPCredential{
<<<<<<< HEAD
			DefinitionID:  rs.Result.DefinitionID,
			Issuer:        rs.Result.Issuer,
			IssuerTrusted: rs.Result.IssuerTrusted,
			Subject:       linkSubject,
			Claims:        rs.Result.Claims,
=======
			VerifierID:           rs.VerifierID,
			Format:               rs.Result.Format,
			Issuer:               rs.Result.Issuer,
			Type:                 rs.Result.Type,
			Subject:              rs.Result.Subject,
			Claims:               rs.Result.Claims,
			KeyBindingThumbprint: rs.Result.KeyBindingThumbprint,
			ValidatedVP:          rs.ValidatedVP,
>>>>>>> 349806008 (Fixes #5734)
		},
	}

	authUser, authenticatedClaims, svcErr := e.authnProvider.AuthenticateUser(
		ctx.Context, nil, credentials, nil, core.BuildProviderMetadata(ctx), execResp.AuthUser)
	execResp.AuthUser = authUser
	if svcErr != nil {
		logger.Debug(ctx.Context, "OpenID4VP authentication through provider failed",
			log.String("errorCode", svcErr.Code))
		if svcErr.Type == tidcommon.ServerErrorType {
			return errors.New("OpenID4VP authentication failed")
		}
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(statedHold(svcErr), &ErrOpenID4VPVerificationFailed)
		return nil
	}

	connection := &providers.IDPDTO{ID: openid4vp.LinkedConnectionID(rs.Result.DefinitionID, rs.Result.Issuer)}
	if err := setExternalIdentity(execResp, connection, linkSubject, authenticatedClaims); err != nil {
		return err
	}

	if ctx.FlowType == providers.FlowTypeAuthentication && isAuthenticationWithoutLocalUserAllowed(ctx) {
		execResp.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning] = dataValueTrue
	}
	return nil
}
