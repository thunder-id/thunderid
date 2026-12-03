// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"cmp"
	"encoding/json"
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

// Executor modes. As with passkeys, one mode decides whether the user has an app and prepares the next step,
// and the others verify a code or finish setting an app up, so each appears as its own step in a flow.
const (
	totpExecutorModeChallenge = "challenge"
	totpExecutorModeVerify    = "verify"
	totpExecutorModeRegister  = "register"
)

// inputTOTPCode is the user input that carries an authenticator app code.
const inputTOTPCode = "totp"

// runtimeTOTPEnrollmentSession holds the session key of a pending enrollment. It stays on the server; the
// secret itself never enters runtime data.
const runtimeTOTPEnrollmentSession = "totpEnrollmentSession"

// Additional data keys the enrollment and code prompts are drawn from.
const (
	dataTOTPURI       = "totpUri"
	dataTOTPManualKey = "totpManualKey"
	dataTOTPExpiresIn = "totpExpiresIn"
	// dataTOTPIssuer names the user's authenticator app entry on the code prompt.
	dataTOTPIssuer = "totpIssuer"
	// dataTOTPEntry names the same entry as a one-row key-value list, for a KEY_VALUE_LIST element to show.
	dataTOTPEntry = "totpEntry"
)

// totpEntryLabel is the label of the row that names the entry, translated by the screen that shows it.
const totpEntryLabel = "{{ t(signin:forms.totp.entry.label) }}"

// keyValueRow is one row of a key-value list a KEY_VALUE_LIST element shows.
type keyValueRow struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// totpAuthExecutor asks for an authenticator app code as a second factor, and sets an app up first when the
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
	// The code is used once, so a later step in the same flow never reads it again.
	defaultInputs := []providers.Input{
		{Identifier: inputTOTPCode, Type: providers.InputTypeOTP, Required: true, OneTimeUse: true},
	}
	base := flowFactory.CreateExecutor(ExecutorNameTOTPAuth, providers.ExecutorTypeAuthentication,
		defaultInputs, []providers.Input{}, &providers.ExecutorMeta{
			SupportedModes: []string{
				totpExecutorModeChallenge,
				totpExecutorModeVerify,
				totpExecutorModeRegister,
			},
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

// Execute runs the step's mode for the user an earlier step authenticated, so a code is never the only factor.
func (t *totpAuthExecutor) Execute(ctx *providers.NodeContext) (*providers.ExecutorResponse, error) {
	logger := t.logger.With(log.String(log.LoggerKeyExecutionID, ctx.ExecutionID))
	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
		AuthUser:       ctx.AuthUser,
	}

	var run func(*providers.NodeContext, *providers.ExecutorResponse, string, *log.Logger) (
		*providers.ExecutorResponse, error)
	switch ctx.ExecutorMode {
	case totpExecutorModeChallenge:
		run = t.challenge
	case totpExecutorModeVerify:
		run = t.verify
	case totpExecutorModeRegister:
		run = t.register
	default:
		return execResp, fmt.Errorf("invalid executor mode: %s", ctx.ExecutorMode)
	}

	userID, refused, err := t.resolveUser(ctx, execResp, logger)
	if err != nil || refused {
		return execResp, err
	}
	// A hold that states its reason is refused at once, so a locked user learns of it right after the first factor.
	// A hold that names none is answered as a wrong code once a code is submitted, so it is not revealed before
	// one is entered, whichever step comes first.
	statedOnly := ctx.ExecutorMode == totpExecutorModeChallenge || ctx.UserInputs[inputTOTPCode] == ""
	refused, err = t.refuseHeld(ctx, execResp, userID, statedOnly, logger)
	if err != nil || refused {
		return execResp, err
	}
	return run(ctx, execResp, userID, logger)
}

// resolveUser resolves the user an earlier step authenticated. The user comes from the authenticated state,
// never from an identified user ID in runtime data.
func (t *totpAuthExecutor) resolveUser(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	logger *log.Logger) (string, bool, error) {
	if !ctx.AuthUser.IsAuthenticated() {
		logger.Debug(ctx.Context, "No earlier step authenticated the user")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrTOTPFirstFactorRequired
		return "", true, nil
	}
	authUser, entityRef, svcErr := t.authnProvider.GetEntityReference(ctx.Context, ctx.AuthUser)
	if svcErr != nil {
		return "", false, fmt.Errorf("failed to resolve the authenticated user: %s",
			svcErr.ErrorDescription.DefaultValue)
	}
	execResp.AuthUser = authUser
	if entityRef == nil || entityRef.EntityID == "" {
		logger.Debug(ctx.Context, "The authenticated state names no user")
		execResp.Status = providers.ExecFailure
		execResp.Error = &ErrTOTPFirstFactorRequired
		return "", true, nil
	}
	return entityRef.EntityID, false, nil
}

// refuseHeld fails the step for a user the authenticator app method is held for. A refusal that names no hold
// answers as a wrong code, or, with statedOnly, lets the step run.
func (t *totpAuthExecutor) refuseHeld(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, statedOnly bool, logger *log.Logger) (bool, error) {
	withheld, stated, fault := t.accessGuard.heldAtDispatch(ctx.Context, userID,
		providers.AuthenticationMethodTOTP, ctx.FlowType, logger)
	if fault != nil {
		return false, fault
	}
	if withheld && (stated != nil || !statedOnly) {
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(stated, &ErrInvalidTOTPCode)
		return true, nil
	}
	return false, nil
}

// challenge decides which way the flow goes: it completes for a user who has an app, naming the entry for the
// code prompt that follows, and for one who has none it starts an enrollment and asks for its first code, so the
// flow's onIncomplete prompt shows the QR code. It fails only with an error, so onFailure never shows a prompt
// with nothing to draw.
func (t *totpAuthExecutor) challenge(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*providers.ExecutorResponse, error) {
	enrollment, err := t.readEnrollment(ctx, userID)
	if err != nil {
		return execResp, err
	}
	if enrollment.Enrolled {
		setEntry(execResp, enrollment.Issuer)
		execResp.Status = providers.ExecComplete
		return execResp, nil
	}
	if refuseDeclarative(ctx, execResp, enrollment, userID, logger) {
		return execResp, nil
	}

	logger.Debug(ctx.Context, "The user has no authenticator app", log.MaskedString(log.LoggerKeyUserID, userID))
	return t.restartEnrollment(ctx, execResp, userID, nil, logger)
}

// verify asks for a code, or checks the submitted one through the authn provider manager, which has identity
// governance admit a correct code and count a wrong or reused one. It fails without an error for a user who has
// no app.
func (t *totpAuthExecutor) verify(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*providers.ExecutorResponse, error) {
	enrollment, err := t.readEnrollment(ctx, userID)
	if err != nil {
		return execResp, err
	}
	if !enrollment.Enrolled {
		execResp.Status = providers.ExecFailure
		return execResp, nil
	}
	code, _ := ctx.ConsumeInput(inputTOTPCode)
	if code == "" {
		t.promptCode(ctx, execResp, enrollment.Issuer, nil)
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
			t.promptCode(ctx, execResp, enrollment.Issuer, stated)
			return execResp, nil
		}
		if svcErr.Type == tidcommon.ClientErrorType {
			logger.Debug(ctx.Context, "Authenticator app code refused", log.MaskedString(log.LoggerKeyUserID, userID))
			t.promptCode(ctx, execResp, enrollment.Issuer, &ErrInvalidTOTPCode)
			return execResp, nil
		}
		return execResp, fmt.Errorf("failed to verify the authenticator app code: %s",
			svcErr.ErrorDescription.DefaultValue)
	}

	execResp.AuthUser = authUser
	addClaims(execResp, claims)
	execResp.Status = providers.ExecComplete
	return execResp, nil
}

// register finishes the pending enrollment with the submitted code, or asks for the first code with its QR code.
// A wrong code shows the same QR code again, so the entry the user already scanned keeps working. A flow that
// reaches it with no pending enrollment starts one.
func (t *totpAuthExecutor) register(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*providers.ExecutorResponse, error) {
	sessionToken := ctx.RuntimeData[runtimeTOTPEnrollmentSession]
	if sessionToken == "" {
		enrollment, err := t.readEnrollment(ctx, userID)
		if err != nil {
			return execResp, err
		}
		if refuseDeclarative(ctx, execResp, enrollment, userID, logger) {
			return execResp, nil
		}
		return t.restartEnrollment(ctx, execResp, userID, nil, logger)
	}
	code, _ := ctx.ConsumeInput(inputTOTPCode)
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
	execResp.Status = providers.ExecComplete
	logger.Debug(ctx.Context, "Authenticator app enrolled", log.MaskedString(log.LoggerKeyUserID, userID))
	return execResp, nil
}

// readEnrollment reads whether the user has an app enrolled.
func (t *totpAuthExecutor) readEnrollment(ctx *providers.NodeContext, userID string) (*totp.Enrollment, error) {
	enrollment, svcErr := t.totpService.GetEnrollment(ctx.Context, userID)
	if svcErr != nil {
		return nil, fmt.Errorf("failed to read the authenticator app enrollment: %s",
			svcErr.ErrorDescription.DefaultValue)
	}
	return enrollment, nil
}

// refuseDeclarative fails the step for a user with no app who is declared in a resource file, whose credentials
// cannot be changed, so they are never shown a QR code for an app that could not be stored.
func refuseDeclarative(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	enrollment *totp.Enrollment, userID string, logger *log.Logger) bool {
	if !enrollment.Declarative {
		return false
	}
	logger.Debug(ctx.Context, "No authenticator app can be set up for a declarative user",
		log.MaskedString(log.LoggerKeyUserID, userID))
	execResp.Status = providers.ExecFailure
	execResp.Error = &ErrTOTPDeclarativeUser
	return true
}

// startEnrollment starts an enrollment through the authn provider manager and keeps its session key. It
// returns no data, with the step failed, when a stated hold refuses it or the user has an app by now, as when
// another enrollment finished meanwhile.
func (t *totpAuthExecutor) startEnrollment(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	userID string, logger *log.Logger) (*totp.EnrollmentStartData, error) {
	result, svcErr := t.authnProvider.InitiateEnrollment(ctx.Context, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{UserID: userID}, nil)
	if svcErr != nil {
		if svcErr.Type != tidcommon.ClientErrorType {
			return nil, fmt.Errorf("failed to start the authenticator app enrollment: %s",
				svcErr.ErrorDescription.DefaultValue)
		}
		logger.Debug(ctx.Context, "Authenticator app enrollment could not start",
			log.MaskedString(log.LoggerKeyUserID, userID))
		execResp.Status = providers.ExecFailure
		execResp.Error = cmp.Or(statedHold(svcErr), &ErrTOTPAlreadyEnrolled)
		execResp.RuntimeData[runtimeTOTPEnrollmentSession] = ""
		return nil, nil
	}
	data, ok := result.(*totp.EnrollmentStartData)
	if !ok || data == nil {
		return nil, errors.New("unexpected response type from InitiateEnrollment")
	}
	execResp.RuntimeData[runtimeTOTPEnrollmentSession] = data.SessionToken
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

// resumeEnrollment asks again for the first code of the pending enrollment. When that enrollment expired or ran
// out of attempts, a new one starts, and the user is told the QR code changed so they replace the old entry.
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
			return t.restartEnrollment(ctx, execResp, userID, &ErrTOTPEnrollmentRestarted, logger)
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
	setEnrollmentData(execResp, data)
}

// promptCode asks an enrolled user for a code, naming the entry by the issuer the app was enrolled with when it
// is known.
func (t *totpAuthExecutor) promptCode(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
	issuer string, promptErr *tidcommon.ServiceError) {
	execResp.Status = providers.ExecUserInputRequired
	execResp.Inputs = t.GetRequiredInputs(ctx)
	execResp.Error = promptErr
	setEntry(execResp, issuer)
}

// provesNoFactor reports whether a completed authentication step proved no factor, so neither the sign-in
// assertion nor the SSO session counts it: a TOTP challenge completes for a user who has an app without checking
// a code.
func provesNoFactor(record *providers.NodeExecutionRecord) bool {
	return record.ExecutorName == ExecutorNameTOTPAuth && record.ExecutorMode == totpExecutorModeChallenge
}

// setEntry names the user's authenticator app entry for the code prompt, when the issuer it was enrolled with is
// known: as the raw issuer, and as a one-row key-value list. A list of strings always encodes.
func setEntry(execResp *providers.ExecutorResponse, issuer string) {
	if issuer == "" {
		return
	}
	execResp.AdditionalData[dataTOTPIssuer] = issuer
	entry, _ := json.Marshal([]keyValueRow{{Label: totpEntryLabel, Value: issuer}})
	execResp.AdditionalData[dataTOTPEntry] = string(entry)
}

// setEnrollmentData adds what the enrollment prompt draws: the QR code, the manual key, and the time left.
func setEnrollmentData(execResp *providers.ExecutorResponse, data *totp.EnrollmentStartData) {
	execResp.AdditionalData[dataTOTPURI] = data.URI
	execResp.AdditionalData[dataTOTPManualKey] = data.ManualEntryKey
	execResp.AdditionalData[dataTOTPExpiresIn] = strconv.FormatInt(data.ExpiresIn, 10)
}

// addClaims copies the claims an authentication produced into runtime data.
func addClaims(execResp *providers.ExecutorResponse, claims providers.AuthenticatedClaims) {
	for key, value := range claims {
		execResp.RuntimeData[key] = systemutils.ConvertInterfaceValueToString(value)
	}
}
