// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/totp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/system/log"
	systemutils "github.com/thunder-id/thunderid/internal/system/utils"
)

// totpEntryLabel is the label of the row that names the entry, translated by the screen that shows it.
const totpEntryLabel = "{{ t(elements:forms.totp.entry.label) }}"

// totpAuthExecutor asks for an authenticator app code as a second factor, or in a self flow for the signed-in
// user, and sets an app up first when the user has none.
type totpAuthExecutor struct {
	providers.Executor
	authnProvider providers.AuthnProviderManager
	accessGuard   *accessGuard
	logger        *log.Logger
}

var _ providers.Executor = (*totpAuthExecutor)(nil)

// newTOTPAuthExecutor creates the authenticator app executor.
func newTOTPAuthExecutor(flowFactory core.FlowFactoryInterface, authnProvider providers.AuthnProviderManager,
	accessGuard *accessGuard) *totpAuthExecutor {
	// The code is used once, so a later step in the same flow never reads it again.
	defaultInputs := []providers.Input{
		{Identifier: userInputTOTP, Type: providers.InputTypeOTP, Required: true, OneTimeUse: true},
	}
	base := flowFactory.CreateExecutor(ExecutorNameTOTPAuth, providers.ExecutorTypeAuthentication,
		defaultInputs, []providers.Input{}, &providers.ExecutorMeta{
			SupportedModes: []string{
				ExecutorModeChallenge,
				ExecutorModeVerify,
				ExecutorModeRegister,
			},
			SupportedFlowTypes: []providers.FlowType{providers.FlowTypeAuthentication, providers.FlowTypeSelf},
		})

	return &totpAuthExecutor{
		Executor:      base,
		authnProvider: authnProvider,
		accessGuard:   accessGuard,
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "TOTPAuthExecutor"),
			log.String(log.LoggerKeyExecutorName, ExecutorNameTOTPAuth)),
	}
}

// Execute runs the step's mode for the user an earlier step authenticated, or for the self flow user, so a code is
// never the only factor.
func (t *totpAuthExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := t.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}

	userID, refused, err := t.resolveUser(ctx, execResp, logger)
	if err != nil || refused {
		return execResp, err
	}

	held, refused, err := t.refuseHeld(ctx, execResp, userID, logger)
	if err != nil || refused {
		return execResp, err
	}

	switch ctx.ExecutorMode {
	case ExecutorModeChallenge:
		return t.challenge(ctx, execResp, userID, logger)
	case ExecutorModeVerify:
		return t.verify(ctx, execResp, userID, held, logger)
	case ExecutorModeRegister:
		return t.register(ctx, execResp, userID, held, logger)
	default:
		return execResp, fmt.Errorf("invalid executor mode: %s", ctx.ExecutorMode)
	}
}

// resolveUser resolves the user an earlier step authenticated, or else the self flow user, whose token is the first
// factor. The user comes from the authenticated state, never from an identified user ID in runtime data. A state
// that resolves to no user, as when the user was deleted after the first factor, fails the step.
func (t *totpAuthExecutor) resolveUser(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	logger *log.Logger) (string, bool, error) {
	if userID := ctx.GetSelfFlowUser(); userID != "" && !ctx.AuthUser.IsAuthenticated() {
		return userID, false, nil
	}
	if !ctx.AuthUser.IsAuthenticated() {
		logger.Debug(ctx.Context, "No earlier step authenticated the user")
		t.failStep(execResp, &ErrTOTPFirstFactorRequired)
		return "", true, nil
	}
	authUser, entityRef, svcErr := t.authnProvider.GetEntityReference(ctx.Context, ctx.AuthUser)
	if svcErr != nil {
		if svcErr.Type == tidcommon.ServerErrorType {
			return "", false, fmt.Errorf("failed to resolve the authenticated user: %s",
				svcErr.ErrorDescription.DefaultValue)
		}
		logger.Debug(ctx.Context, "The authenticated state resolves to no user", log.String("errorCode", svcErr.Code))
		t.failStep(execResp, &ErrTOTPFirstFactorRequired)
		return "", true, nil
	}
	execResp.AuthUser = authUser
	if entityRef == nil || entityRef.EntityID == "" {
		logger.Debug(ctx.Context, "The authenticated state names no user")
		t.failStep(execResp, &ErrTOTPFirstFactorRequired)
		return "", true, nil
	}
	return entityRef.EntityID, false, nil
}

// refuseHeld fails the step for a user the authenticator app method is held for with a stated reason, so a locked
// user learns of it right after the first factor. A hold that names none is reported as held, and the modes answer
// a code submitted while it lasts as a wrong one, so it is not revealed.
func (t *totpAuthExecutor) refuseHeld(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (bool, bool, error) {
	withheld, stated, fault := t.accessGuard.heldAtDispatch(ctx.Context, userID,
		providers.AuthenticationMethodTOTP, ctx.FlowType, logger)
	if fault != nil {
		return false, false, fault
	}
	if stated != nil {
		t.failStep(execResp, stated)
		return true, true, nil
	}
	return withheld, false, nil
}

// challenge decides which way the flow goes: it completes for a user who has an app, naming the entry for the
// code prompt that follows, and for one who has none it starts an enrollment and asks for its first code, so the
// flow's onIncomplete prompt shows the QR code. It fails only with an error, so onFailure never shows a prompt
// with nothing to draw.
func (t *totpAuthExecutor) challenge(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*providers.ExecutorResponse, error) {
	app, refused, err := t.startAuthentication(ctx, execResp, userID, logger)
	if err != nil || refused {
		return execResp, err
	}
	if app != nil {
		t.setEntry(execResp, app.Issuer)
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}

	logger.Debug(ctx.Context, "The user has no authenticator app", log.MaskedString(log.LoggerKeyUserID, userID))
	return t.restartEnrollment(ctx, execResp, userID, nil, logger)
}

// verify checks a submitted code through the authn provider manager, which has identity governance admit a
// correct code and count a wrong or reused one, and asks for a code when none is submitted or the code is refused.
// A code submitted while a hold that names no reason lasts is answered as a wrong one without being checked. The
// app is read only to name its entry on the prompt, so a correct code reads the credential once. It fails for a
// user who has no app, with FET-1149 in a self flow no earlier step signed the user in to.
func (t *totpAuthExecutor) verify(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, held bool, logger *log.Logger) (*providers.ExecutorResponse, error) {
	code, _ := ctx.ConsumeInput(userInputTOTP)
	if code == "" {
		return t.askForCode(ctx, execResp, userID, nil, logger)
	}
	if held {
		logger.Debug(ctx.Context, "Authenticator app code refused for a held user",
			log.MaskedString(log.LoggerKeyUserID, userID))
		return t.askForCode(ctx, execResp, userID, &ErrInvalidTOTPCode, logger)
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.AuthenticationRequest{EntityID: userID, Code: code},
	}
	authUser, claims, svcErr := t.authnProvider.AuthenticateUser(ctx.Context, nil, credentials, nil, nil,
		execResp.AuthUser)
	if svcErr != nil {
		if stated := statedHold(svcErr); stated != nil {
			logger.Debug(ctx.Context, "Authenticator app code refused by a stated hold",
				log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", stated.Code))
			t.failStep(execResp, stated)
			return execResp, nil
		}
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Authenticator app code refused", log.MaskedString(log.LoggerKeyUserID, userID))
			return t.askForCode(ctx, execResp, userID, &ErrInvalidTOTPCode, logger)
		}
		return execResp, fmt.Errorf("failed to verify the authenticator app code: %s",
			svcErr.ErrorDescription.DefaultValue)
	}

	execResp.AuthUser = authUser
	maps.Copy(execResp.RuntimeData, systemutils.ConvertInterfaceMapToStringMap(claims))
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// askForCode asks for a code, naming the entry of the user's app, with promptErr telling the user why. It fails
// the step for a user who has no app, such as one whose app was removed meanwhile, with FET-1149 in a self flow
// no earlier step signed the user in to, since setting an app up would need that sign-in.
func (t *totpAuthExecutor) askForCode(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, promptErr *tidcommon.ServiceError, logger *log.Logger) (*providers.ExecutorResponse, error) {
	app, refused, err := t.startAuthentication(ctx, execResp, userID, logger)
	if err != nil || refused {
		return execResp, err
	}
	if app == nil {
		if t.needsSignIn(ctx) {
			t.failStep(execResp, &ErrTOTPFirstFactorRequired)
			return execResp, nil
		}
		execResp.Status = providers.ExecFailure
		return execResp, nil
	}
	t.promptCode(ctx, execResp, app.Issuer, promptErr)
	return execResp, nil
}

// register finishes the pending enrollment with the submitted code, or asks for the first code with its QR code.
// A wrong code shows the same QR code again, so the entry the user already scanned keeps working, and so does a
// code submitted while a hold that names no reason lasts, which is not checked. A flow that reaches it with no
// pending enrollment starts one. A self flow that no longer holds a sign-in drops the pending enrollment instead.
func (t *totpAuthExecutor) register(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, held bool, logger *log.Logger) (*providers.ExecutorResponse, error) {
	if t.needsSignIn(ctx) {
		logger.Debug(ctx.Context, "No earlier step of the self flow signed the user in")
		t.failStep(execResp, &ErrTOTPFirstFactorRequired)
		execResp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession] = ""
		return execResp, nil
	}
	sessionToken := ctx.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession]
	if sessionToken == "" {
		return t.restartEnrollment(ctx, execResp, userID, nil, logger)
	}
	code, _ := ctx.ConsumeInput(userInputTOTP)
	if code == "" {
		return t.resumeEnrollment(ctx, execResp, userID, sessionToken, nil, logger)
	}
	if held {
		logger.Debug(ctx.Context, "Authenticator app enrollment code refused for a held user",
			log.MaskedString(log.LoggerKeyUserID, userID))
		return t.resumeEnrollment(ctx, execResp, userID, sessionToken, &ErrInvalidTOTPCode, logger)
	}

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.EnrollmentFinishRequest{
			EntityID: userID, SessionToken: sessionToken, Code: code,
		},
	}
	authUser, claims, svcErr := t.authnProvider.Enroll(ctx.Context, nil, credentials, nil, nil, execResp.AuthUser)
	if svcErr != nil {
		if stated := statedHold(svcErr); stated != nil {
			logger.Debug(ctx.Context, "Authenticator app enrollment refused by a stated hold",
				log.MaskedString(log.LoggerKeyUserID, userID), log.String("errorCode", stated.Code))
			t.failStep(execResp, stated)
			return execResp, nil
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
	maps.Copy(execResp.RuntimeData, systemutils.ConvertInterfaceMapToStringMap(claims))
	execResp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession] = ""
	execResp.Status = providers.ExecComplete
	logger.Debug(ctx.Context, "Authenticator app enrolled", log.MaskedString(log.LoggerKeyUserID, userID))
	return execResp, nil
}

// startAuthentication starts an authenticator app sign-in through the authn provider manager, as a passkey
// sign-in starts, and returns what the code prompt shows for a user with an app, or nil for a user with none.
// Another refusal fails the step and reports refused.
func (t *totpAuthExecutor) startAuthentication(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*totp.AuthenticationStartData, bool, error) {
	result, svcErr := t.authnProvider.InitiateAuthentication(ctx.Context, authnprovidercm.CredentialTypeTOTP,
		&totp.AuthenticationStartRequest{EntityID: userID}, nil)
	if svcErr != nil {
		if svcErr.Code == authnprovidercm.ErrorCodeNotEnrolled {
			return nil, false, nil
		}
		refused, err := t.refuseClientError(ctx, execResp, svcErr, "start the authenticator app sign-in", logger)
		return nil, refused, err
	}
	data, ok := result.(*totp.AuthenticationStartData)
	if !ok || data == nil {
		return nil, false, errors.New("unexpected response type from InitiateAuthentication")
	}
	return data, false, nil
}

// startEnrollment starts an enrollment through the authn provider manager and keeps its session key. It
// returns no data, with the step failed, when the enrollment is refused: by a stated hold, for a user declared in
// a resource file, whose credentials cannot change, or for a user who has an app by now, as when another
// enrollment finished meanwhile.
func (t *totpAuthExecutor) startEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*totp.EnrollmentStartData, error) {
	if t.needsSignIn(ctx) {
		logger.Debug(ctx.Context, "No earlier step of the self flow signed the user in")
		t.failStep(execResp, &ErrTOTPFirstFactorRequired)
		return nil, nil
	}
	result, svcErr := t.authnProvider.InitiateEnrollment(ctx.Context, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{EntityID: userID}, nil)
	if svcErr != nil {
		execResp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession] = ""
		switch svcErr.Code {
		case authnprovidercm.ErrorCodeCredentialsReadOnly:
			logger.Debug(ctx.Context, "No authenticator app can be set up for a declarative user",
				log.MaskedString(log.LoggerKeyUserID, userID))
			t.failStep(execResp, &ErrTOTPDeclarativeUser)
			return nil, nil
		case authnprovidercm.ErrorCodeAlreadyEnrolled:
			logger.Debug(ctx.Context, "The user has an authenticator app by now",
				log.MaskedString(log.LoggerKeyUserID, userID))
			t.failStep(execResp, &ErrTOTPAlreadyEnrolled)
			return nil, nil
		}
		_, err := t.refuseClientError(ctx, execResp, svcErr, "start the authenticator app enrollment", logger)
		return nil, err
	}
	data, ok := result.(*totp.EnrollmentStartData)
	if !ok || data == nil {
		return nil, errors.New("unexpected response type from InitiateEnrollment")
	}
	execResp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession] = data.SessionToken
	return data, nil
}

// restartEnrollment starts a new enrollment and asks for its first code, telling the user with promptErr why
// the QR code changed.
func (t *totpAuthExecutor) restartEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, promptErr *tidcommon.ServiceError, logger *log.Logger) (*providers.ExecutorResponse, error) {
	data, err := t.startEnrollment(ctx, execResp, userID, logger)
	if err != nil || data == nil {
		return execResp, err
	}
	t.promptEnrollment(ctx, execResp, data, promptErr)
	return execResp, nil
}

// resumeEnrollment asks again for the first code of the pending enrollment, whose QR code the authn provider
// manager returns again. When that enrollment expired or ran out of attempts, a new one starts, and the user is
// told the QR code changed so they replace the old entry.
func (t *totpAuthExecutor) resumeEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID, sessionToken string, promptErr *tidcommon.ServiceError,
	logger *log.Logger) (*providers.ExecutorResponse, error) {
	result, svcErr := t.authnProvider.InitiateEnrollment(ctx.Context, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentResumeRequest{EntityID: userID, SessionToken: sessionToken}, nil)
	if svcErr != nil {
		if svcErr.Code == authnprovidercm.ErrorCodeEnrollmentSessionEnded {
			logger.Debug(ctx.Context, "Pending authenticator app enrollment ended; starting a new one",
				log.MaskedString(log.LoggerKeyUserID, userID))
			return t.restartEnrollment(ctx, execResp, userID, &ErrTOTPEnrollmentRestarted, logger)
		}
		_, err := t.refuseClientError(ctx, execResp, svcErr, "resume the authenticator app enrollment", logger)
		return execResp, err
	}
	data, ok := result.(*totp.EnrollmentStartData)
	if !ok || data == nil {
		return execResp, errors.New("unexpected response type from InitiateEnrollment")
	}
	t.promptEnrollment(ctx, execResp, data, promptErr)
	return execResp, nil
}

// refuseClientError fails the step for a refusal the authn provider manager returns, and reports it as refused: a
// stated hold with its own error, and any other client error, such as a user deleted after the first factor, as
// a missing first factor. A server error is returned as an error.
func (t *totpAuthExecutor) refuseClientError(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	svcErr *tidcommon.ServiceError, action string, logger *log.Logger) (bool, error) {
	if svcErr.Type != tidcommon.ClientErrorType {
		return false, fmt.Errorf("failed to %s: %s", action, svcErr.ErrorDescription.DefaultValue)
	}
	logger.Debug(ctx.Context, "Authenticator app step refused", log.String("action", action),
		log.String("errorCode", svcErr.Code))
	t.failStep(execResp, cmp.Or(statedHold(svcErr), &ErrTOTPFirstFactorRequired))
	return true, nil
}

// needsSignIn reports whether this is a self flow that no earlier step signed the user in to. Setting an app up
// needs that sign-in, as other changes to the user do.
func (t *totpAuthExecutor) needsSignIn(ctx *providers.NodeContext) bool {
	return ctx.GetSelfFlowUser() != "" && !ctx.AuthUser.IsAuthenticated()
}

// failStep ends the step with an error.
func (t *totpAuthExecutor) failStep(execResp *providers.ExecutorResponse, svcErr *tidcommon.ServiceError) {
	execResp.Status = providers.ExecFailure
	execResp.Error = svcErr
}

// promptEnrollment asks for the first code, with the QR code and manual key and the time the session has left.
func (t *totpAuthExecutor) promptEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	data *totp.EnrollmentStartData, promptErr *tidcommon.ServiceError) {
	execResp.Status = providers.ExecUserInputRequired
	execResp.Inputs = t.GetRequiredInputs(ctx)
	execResp.Error = promptErr
	t.setEnrollmentData(execResp, data)
}

// promptCode asks an enrolled user for a code, naming the entry by the issuer the app was enrolled with when it
// is known.
func (t *totpAuthExecutor) promptCode(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	issuer string, promptErr *tidcommon.ServiceError) {
	execResp.Status = providers.ExecUserInputRequired
	execResp.Inputs = t.GetRequiredInputs(ctx)
	execResp.Error = promptErr
	t.setEntry(execResp, issuer)
}

// setEntry names the user's authenticator app entry for the code prompt, when the issuer it was enrolled with is
// known: as the raw issuer, and as a one-row key-value list. A list of strings always encodes.
func (t *totpAuthExecutor) setEntry(execResp *providers.ExecutorResponse, issuer string) {
	if issuer == "" {
		return
	}
	execResp.AdditionalData[common.DataTOTPIssuer] = issuer
	entry, _ := json.Marshal([]map[string]string{{"label": totpEntryLabel, "value": issuer}})
	execResp.AdditionalData[common.DataTOTPEntry] = string(entry)
}

// setEnrollmentData adds what the enrollment prompt draws: the QR code, the secret, and the time left.
func (t *totpAuthExecutor) setEnrollmentData(execResp *providers.ExecutorResponse,
	data *totp.EnrollmentStartData) {
	execResp.AdditionalData[common.DataTOTPURI] = data.URI
	execResp.AdditionalData[common.DataTOTPSecret] = data.Secret
	execResp.AdditionalData[common.DataTOTPExpiresIn] = strconv.FormatInt(data.ExpiresIn, 10)
}
