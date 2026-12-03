// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"cmp"
	"errors"
	"fmt"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/totp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
)

const totpExecutorModeVerify = "verify"

// inputTOTPCode is the user input that carries an authenticator app code.
const inputTOTPCode = "totp"

// Runtime data keys. They stay on the server; the secret itself never enters runtime data.
const (
	// runtimeTOTPEnrollmentSession holds the session key of a pending enrollment.
	runtimeTOTPEnrollmentSession = "totpEnrollmentSession"
	// runtimeTOTPEnrolling is "true" while the step shows a QR code, so the flow can pick the enrollment
	// prompt over the code prompt.
	runtimeTOTPEnrolling = "totpEnrolling"
)

// Additional data keys the enrollment and code prompts are drawn from.
const (
	dataTOTPURI       = "totpUri"
	dataTOTPManualKey = "totpManualKey"
	dataTOTPExpiresIn = "totpExpiresIn"
	// dataTOTPIssuer names the user's authenticator app entry on the code prompt.
	dataTOTPIssuer = "totpIssuer"
)

// totpAuthExecutor asks for an authenticator app code as a second factor, and enrolls an app first when the
// user has none.
type totpAuthExecutor struct {
	providers.Executor
	authnProvider providers.AuthnProviderManager
	totpService   totp.TOTPServiceInterface
	accessGuard   *accessGuard
	logger        *log.Logger
}

var _ providers.Executor = (*totpAuthExecutor)(nil)

// newTOTPAuthExecutor creates the authenticator app executor.
func newTOTPAuthExecutor(flowFactory core.FlowFactoryInterface, authnProvider providers.AuthnProviderManager,
	totpService totp.TOTPServiceInterface, accessGuard *accessGuard) *totpAuthExecutor {
	defaultInputs := []providers.Input{
		{Identifier: inputTOTPCode, Type: providers.InputTypeOTP, Required: true},
	}
	base := flowFactory.CreateExecutor(ExecutorNameTOTPAuth, providers.ExecutorTypeAuthentication,
		defaultInputs, []providers.Input{}, &providers.ExecutorMeta{
			SupportedModes:     []string{totpExecutorModeVerify},
			SupportedFlowTypes: []providers.FlowType{providers.FlowTypeAuthentication},
		})

	return &totpAuthExecutor{
		Executor:      base,
		authnProvider: authnProvider,
		totpService:   totpService,
		accessGuard:   accessGuard,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TOTPAuthExecutor"),
			log.String(log.LoggerKeyExecutorName, ExecutorNameTOTPAuth)),
	}
}

// Execute verifies a code for an enrolled user, or enrolls an authenticator app for a user who has none. It
// runs only after an earlier step authenticated the user, so a code is never the only factor.
func (t *totpAuthExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := t.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}
	if ctx.ExecutorMode != totpExecutorModeVerify {
		return execResp, fmt.Errorf("invalid executor mode: %s", ctx.ExecutorMode)
	}

	// The user comes from the authenticated state of an earlier step, never from an identified user ID in
	// runtime data.
	if !ctx.AuthUser.IsAuthenticated() {
		logger.Debug(ctx.Context, "No earlier step authenticated the user")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrTOTPFirstFactorRequired
		return execResp, nil
	}
	authUser, entityRef, svcErr := t.authnProvider.GetEntityReference(ctx.Context, ctx.AuthUser)
	if svcErr != nil {
		return execResp, fmt.Errorf("failed to resolve the authenticated user: %s",
			svcErr.ErrorDescription.DefaultValue)
	}
	execResp.AuthUser = authUser
	if entityRef == nil || entityRef.EntityID == "" {
		logger.Debug(ctx.Context, "The authenticated state names no user")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrTOTPFirstFactorRequired
		return execResp, nil
	}
	userID := entityRef.EntityID

	// A refusal that names no hold answers as a wrong code.
	withheld, stated, fault := t.accessGuard.heldAtDispatch(ctx.Context, userID,
		providers.AuthenticationMethodTOTP, ctx.FlowType, logger)
	if fault != nil {
		return nil, fault
	}
	if withheld {
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(stated, &ErrInvalidTOTPCode)
		return execResp, nil
	}

	enrollment, svcErr := t.totpService.GetEnrollment(ctx.Context, userID)
	if svcErr != nil {
		return execResp, fmt.Errorf("failed to read the authenticator app enrollment: %s",
			svcErr.ErrorDescription.DefaultValue)
	}
	if enrollment.Enrolled {
		return t.verifyCode(ctx, execResp, userID, enrollment.Issuer, logger)
	}
	return t.enroll(ctx, execResp, userID, logger)
}

// verifyCode asks for a code, or checks the submitted one through the authn provider manager, which has
// identity governance admit a correct code and count a wrong or reused one.
func (t *totpAuthExecutor) verifyCode(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID, issuer string, logger *log.Logger) (*providers.ExecutorResponse, error) {
	code := ctx.UserInputs[inputTOTPCode]
	if code == "" {
		t.promptCode(ctx, execResp, issuer, nil)
		return execResp, nil
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.VerifyRequest{UserID: userID, Code: code},
	}
	authUser, claims, svcErr := t.authnProvider.AuthenticateUser(ctx.Context, nil, credentials, nil, nil,
		execResp.AuthUser)
	if svcErr != nil {
		if stated := statedHold(svcErr); stated != nil {
			logger.Debug(ctx.Context, "Authenticator app code refused by a stated hold",
				log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", stated.Code))
			t.promptCode(ctx, execResp, issuer, stated)
			return execResp, nil
		}
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Authenticator app code refused", log.MaskedString(log.LoggerKeyUserID, userID))
			t.promptCode(ctx, execResp, issuer, &ErrInvalidTOTPCode)
			return execResp, nil
		}
		return execResp, fmt.Errorf("failed to verify the authenticator app code: %s",
			svcErr.ErrorDescription.DefaultValue)
	}

	execResp.AuthUser = authUser
	addClaims(execResp, claims)
	execResp.RuntimeData[runtimeTOTPEnrolling] = ""
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// enroll shows the QR code of a pending enrollment, starting one when there is none, or finishes it with the
// submitted code. A wrong code shows the same QR code again, so the entry the user already scanned keeps
// working.
func (t *totpAuthExecutor) enroll(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*providers.ExecutorResponse, error) {
	sessionToken := ctx.RuntimeData[runtimeTOTPEnrollmentSession]
	if sessionToken == "" {
		return t.startEnrollment(ctx, execResp, userID, nil, logger)
	}
	code := ctx.UserInputs[inputTOTPCode]
	if code == "" {
		return t.resumeEnrollment(ctx, execResp, userID, sessionToken, nil, logger)
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.EnrollmentFinishRequest{
			UserID: userID, SessionToken: sessionToken, Code: code,
		},
	}
	authUser, claims, svcErr := t.authnProvider.Enroll(ctx.Context, nil, credentials, nil, nil, execResp.AuthUser)
	if svcErr != nil {
		if stated := statedHold(svcErr); stated != nil {
			logger.Debug(ctx.Context, "Authenticator app enrollment refused by a stated hold",
				log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", stated.Code))
			return t.resumeEnrollment(ctx, execResp, userID, sessionToken, stated, logger)
		}
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Authenticator app enrollment code refused",
				log.MaskedString(log.LoggerKeyUserID, userID))
			return t.resumeEnrollment(ctx, execResp, userID, sessionToken, &ErrInvalidTOTPCode, logger)
		}
		return execResp, fmt.Errorf("failed to finish the authenticator app enrollment: %s",
			svcErr.ErrorDescription.DefaultValue)
	}

	execResp.AuthUser = authUser
	addClaims(execResp, claims)
	execResp.RuntimeData[runtimeTOTPEnrollmentSession] = ""
	execResp.RuntimeData[runtimeTOTPEnrolling] = ""
	execResp.Status = providers.ExecComplete
	logger.Debug(ctx.Context, "Authenticator app enrolled", log.MaskedString(log.LoggerKeyUserID, userID))
	return execResp, nil
}

// startEnrollment starts an enrollment through the authn provider manager and shows its QR code. A user who
// turns out to be enrolled already, as when another enrollment finished meanwhile, is asked for a code.
func (t *totpAuthExecutor) startEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, promptErr *tidcommon.ServiceError, logger *log.Logger) (*providers.ExecutorResponse, error) {
	result, svcErr := t.authnProvider.InitiateEnrollment(ctx.Context, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{UserID: userID}, nil)
	if svcErr != nil {
		if stated := statedHold(svcErr); stated != nil {
			execResp.Status = providers.ExecFailure
			execResp.Error = stated
			return execResp, nil
		}
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Authenticator app enrollment could not start; asking for a code",
				log.MaskedString(log.LoggerKeyUserID, userID))
			execResp.RuntimeData[runtimeTOTPEnrollmentSession] = ""
			t.promptCode(ctx, execResp, "", nil)
			return execResp, nil
		}
		return execResp, fmt.Errorf("failed to start the authenticator app enrollment: %s",
			svcErr.ErrorDescription.DefaultValue)
	}
	data, ok := result.(*totp.EnrollmentStartData)
	if !ok || data == nil {
		return execResp, errors.New("unexpected response type from InitiateEnrollment")
	}

	execResp.RuntimeData[runtimeTOTPEnrollmentSession] = data.SessionToken
	t.promptEnrollment(ctx, execResp, data, promptErr)
	return execResp, nil
}

// resumeEnrollment shows the QR code of the pending enrollment again. When that enrollment expired or ran out
// of attempts, a new one starts, and the user is told the QR code changed so they replace the old entry.
func (t *totpAuthExecutor) resumeEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID, sessionToken string, promptErr *tidcommon.ServiceError,
	logger *log.Logger) (*providers.ExecutorResponse, error) {
	data, svcErr := t.totpService.ResumeEnrollment(ctx.Context, &totp.EnrollmentResumeRequest{
		UserID: userID, SessionToken: sessionToken,
	})
	if svcErr != nil {
		if svcErr.Code == totp.ErrorInvalidEnrollmentSession.Code {
			logger.Debug(ctx.Context, "Pending authenticator app enrollment ended; starting a new one",
				log.MaskedString(log.LoggerKeyUserID, userID))
			return t.startEnrollment(ctx, execResp, userID, &ErrTOTPEnrollmentRestarted, logger)
		}
		return execResp, fmt.Errorf("failed to resume the authenticator app enrollment: %s",
			svcErr.ErrorDescription.DefaultValue)
	}
	t.promptEnrollment(ctx, execResp, data, promptErr)
	return execResp, nil
}

// promptEnrollment asks for the first code, with the QR code and manual key and the time the session has left.
func (t *totpAuthExecutor) promptEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	data *totp.EnrollmentStartData, promptErr *tidcommon.ServiceError) {
	execResp.Status = providers.ExecUserInputRequired
	execResp.Inputs = t.GetRequiredInputs(ctx)
	execResp.Error = promptErr
	execResp.RuntimeData[runtimeTOTPEnrolling] = dataValueTrue
	execResp.AdditionalData[dataTOTPURI] = data.URI
	execResp.AdditionalData[dataTOTPManualKey] = data.ManualEntryKey
	execResp.AdditionalData[dataTOTPExpiresIn] = strconv.FormatInt(data.ExpiresIn, 10)
}

// promptCode asks an enrolled user for a code, naming the entry by the issuer the app was enrolled with when it
// is known.
func (t *totpAuthExecutor) promptCode(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	issuer string, promptErr *tidcommon.ServiceError) {
	execResp.Status = providers.ExecUserInputRequired
	execResp.Inputs = t.GetRequiredInputs(ctx)
	execResp.Error = promptErr
	execResp.RuntimeData[runtimeTOTPEnrolling] = ""
	if issuer != "" {
		execResp.AdditionalData[dataTOTPIssuer] = issuer
	}
}

// addClaims copies the claims an authentication produced into runtime data.
func addClaims(execResp *providers.ExecutorResponse, claims providers.AuthenticatedClaims) {
	for key, value := range claims {
		execResp.RuntimeData[key] = systemutils.ConvertInterfaceValueToString(value)
	}
}
