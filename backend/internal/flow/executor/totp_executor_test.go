// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/authn/totp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

const (
	testTOTPUserID       = "totp-user-1"
	testTOTPSession      = "totp-session-1"
	testTOTPNewSession   = "totp-session-2"
	testTOTPCode         = "492039"
	testTOTPIssuer       = "Acme"
	testTOTPURI          = "otpauth://totp/Acme:alice?secret=AAAA&issuer=Acme"
	testTOTPManualKey    = "AAAA"
	testTOTPNewURI       = "otpauth://totp/Acme:alice?secret=BBBB&issuer=Acme"
	testTOTPNewManualKey = "BBBB"
)

type TOTPAuthExecutorTestSuite struct {
	suite.Suite
	authnProvider *managermock.AuthnProviderManagerMock
	executor      *totpAuthExecutor
}

func TestTOTPAuthExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(TOTPAuthExecutorTestSuite))
}

func (s *TOTPAuthExecutorTestSuite) SetupTest() {
	s.authnProvider = managermock.NewAuthnProviderManagerMock(s.T())
	flowFactory := coremock.NewFlowFactoryInterfaceMock(s.T())
	base := coremock.NewExecutorInterfaceMock(s.T())
	base.On("GetName").Return(ExecutorNameTOTPAuth).Maybe()
	// The prompt asks for the inputs the executor declares.
	var defaultInputs []providers.Input
	base.On("GetRequiredInputs", mock.Anything).Return(func(*providers.NodeContext) []providers.Input {
		return defaultInputs
	}).Maybe()
	flowFactory.On("CreateExecutor", ExecutorNameTOTPAuth, providers.ExecutorTypeAuthentication,
		mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { defaultInputs, _ = args.Get(2).([]providers.Input) }).Return(base)
	s.executor = newTOTPAuthExecutor(flowFactory, s.authnProvider, newAccessGuard(admitAllAccess(s.T())))
}

// nodeContext returns a step in the given mode for a user an earlier step authenticated.
func (s *TOTPAuthExecutorTestSuite) nodeContext(mode string, inputs, runtime map[string]string) *providers.NodeContext {
	if inputs == nil {
		inputs = map[string]string{}
	}
	if runtime == nil {
		runtime = map[string]string{}
	}
	return &providers.NodeContext{
		Context:      context.Background(),
		ExecutionID:  "execution-1",
		ExecutorMode: mode,
		FlowType:     providers.FlowTypeAuthentication,
		AuthUser:     newPasskeyAuthenticatedUser(),
		UserInputs:   inputs,
		RuntimeData:  runtime,
	}
}

// withCode returns the inputs that submit the test code.
func withCode() map[string]string {
	return map[string]string{userInputTOTP: testTOTPCode}
}

// inSession returns the runtime data of a step that started an enrollment.
func inSession() map[string]string {
	return map[string]string{common.RuntimeKeyTOTPEnrollmentSession: testTOTPSession}
}

// totpAuthenticatedUser is the authenticated state the authn provider returns for a code, distinct from the first
// factor's, so a test sees which state the step keeps.
func totpAuthenticatedUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"totp","attributeToken":"totp"}}`))
	return authUser
}

// resolvesUser makes the authenticated state name the test user.
func (s *TOTPAuthExecutorTestSuite) resolvesUser() {
	s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(newPasskeyAuthenticatedUser(), &providers.EntityReference{EntityID: testTOTPUserID}, nil).Once()
}

// startsAuthentication makes a sign-in start return the given result for the test user.
func (s *TOTPAuthExecutorTestSuite) startsAuthentication(result any, svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("InitiateAuthentication", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		&totp.AuthenticationStartRequest{EntityID: testTOTPUserID}, (*providers.AuthnMetadata)(nil)).
		Return(result, svcErr).Once()
}

// enrolled makes the user hold an app enrolled under testTOTPIssuer, or none.
func (s *TOTPAuthExecutorTestSuite) enrolled(enrolled bool) {
	if enrolled {
		s.startsAuthentication(&totp.AuthenticationStartData{Issuer: testTOTPIssuer}, nil)
		return
	}
	s.startsAuthentication(nil, providerRefusal(authnprovidercm.ErrorCodeNotEnrolled))
}

func (s *TOTPAuthExecutorTestSuite) startsEnrollment(sessionToken, uri, key string) {
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{EntityID: testTOTPUserID}, (*providers.AuthnMetadata)(nil)).
		Return(&totp.EnrollmentStartData{URI: uri, Secret: key, SessionToken: sessionToken,
			ExpiresIn: 300}, nil).Once()
}

func (s *TOTPAuthExecutorTestSuite) refusesToStart(svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{EntityID: testTOTPUserID}, (*providers.AuthnMetadata)(nil)).
		Return(nil, svcErr).Once()
}

func (s *TOTPAuthExecutorTestSuite) resumes(data *totp.EnrollmentStartData, svcErr *tidcommon.ServiceError) {
	var result any
	if data != nil {
		result = data
	}
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentResumeRequest{EntityID: testTOTPUserID, SessionToken: testTOTPSession},
		(*providers.AuthnMetadata)(nil)).Return(result, svcErr).Once()
}

// assertNoSignInStarted checks the step never reached the authenticator app.
func (s *TOTPAuthExecutorTestSuite) assertNoSignInStarted() {
	s.authnProvider.AssertNotCalled(s.T(), "InitiateAuthentication", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

// assertNoEnrollmentStarted checks the step started no new enrollment.
func (s *TOTPAuthExecutorTestSuite) assertNoEnrollmentStarted() {
	s.authnProvider.AssertNotCalled(s.T(), "InitiateEnrollment", mock.Anything, mock.Anything,
		&totp.EnrollmentStartRequest{EntityID: testTOTPUserID}, mock.Anything)
}

func (s *TOTPAuthExecutorTestSuite) resumesThePendingQRCode() {
	s.resumes(&totp.EnrollmentStartData{URI: testTOTPURI, Secret: testTOTPManualKey,
		SessionToken: testTOTPSession, ExpiresIn: 300}, nil)
}

func (s *TOTPAuthExecutorTestSuite) enrolls(authUser providers.AuthUser, svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("Enroll", mock.Anything, map[string]interface{}(nil), map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.EnrollmentFinishRequest{
			EntityID: testTOTPUserID, SessionToken: testTOTPSession, Code: testTOTPCode,
		},
	}, (*providers.RequestedAttributes)(nil), (*providers.AuthnMetadata)(nil), mock.Anything).
		Return(authUser, providers.AuthenticatedClaims{"userId": testTOTPUserID}, svcErr).Once()
}

func (s *TOTPAuthExecutorTestSuite) verifies(svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}(nil), map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.AuthenticationRequest{EntityID: testTOTPUserID, Code: testTOTPCode},
	}, (*providers.RequestedAttributes)(nil), (*providers.AuthnMetadata)(nil), mock.Anything).
		Return(totpAuthenticatedUser(), providers.AuthenticatedClaims{"userId": testTOTPUserID}, svcErr).Once()
}

// assertEnrollmentData checks the step carries the given QR data.
func (s *TOTPAuthExecutorTestSuite) assertEnrollmentData(resp *providers.ExecutorResponse, uri, key string) {
	s.Equal(uri, resp.AdditionalData[common.DataTOTPURI])
	s.Equal(key, resp.AdditionalData[common.DataTOTPSecret])
	s.Equal("300", resp.AdditionalData[common.DataTOTPExpiresIn])
}

// assertEntry checks the step names the authenticator app entry by the given issuer, raw and as a one-row
// key-value list.
func (s *TOTPAuthExecutorTestSuite) assertEntry(resp *providers.ExecutorResponse, issuer string) {
	s.Equal(issuer, resp.AdditionalData[common.DataTOTPIssuer])
	var rows []map[string]string
	s.Require().NoError(json.Unmarshal([]byte(resp.AdditionalData[common.DataTOTPEntry]), &rows),
		"the entry must be a JSON key-value list")
	s.Equal([]map[string]string{{"label": "{{ t(elements:forms.totp.entry.label) }}", "value": issuer}}, rows)
}

// assertEnrollmentPrompt checks the step asks for the first code with the given QR data.
func (s *TOTPAuthExecutorTestSuite) assertEnrollmentPrompt(resp *providers.ExecutorResponse, uri, key string) {
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.assertEnrollmentData(resp, uri, key)
	s.Require().Len(resp.Inputs, 1)
	s.Equal(userInputTOTP, resp.Inputs[0].Identifier)
	s.True(resp.Inputs[0].OneTimeUse, "the engine clears the code once a step used it")
}

func (s *TOTPAuthExecutorTestSuite) TestRefusesAnotherMode() {
	s.resolvesUser()

	_, err := s.executor.Execute(s.nodeContext("remove", nil, nil))

	s.Error(err)
}

// A user who was only identified, or whose authenticated state names no user, never reaches the app.
func (s *TOTPAuthExecutorTestSuite) TestRequiresAnAuthenticatedUser() {
	for _, mode := range []string{ExecutorModeChallenge, ExecutorModeVerify, ExecutorModeRegister} {
		s.Run(mode+" not authenticated", func() {
			ctx := s.nodeContext(mode, nil, map[string]string{userAttributeUserID: testTOTPUserID})
			ctx.AuthUser = providers.AuthUser{}

			resp, err := s.executor.Execute(ctx)

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
		})
	}
	s.Run("no user in the authenticated state", func() {
		s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(newPasskeyAuthenticatedUser(), (*providers.EntityReference)(nil), nil).Once()

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
	})
	// A user deleted after the first factor fails the step rather than the request.
	s.Run("a user deleted after the first factor", func() {
		s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(providers.AuthUser{}, (*providers.EntityReference)(nil), &tidcommon.ServiceError{
				Type: tidcommon.ClientErrorType, Code: authnprovidercm.ErrorCodeUserNotFound,
			}).Once()

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, resp.Status)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
	})
	s.assertNoSignInStarted()
}

// A stated hold fails the step before the app is reached.
func (s *TOTPAuthExecutorTestSuite) TestStatedHold() {
	for _, mode := range []string{ExecutorModeVerify, ExecutorModeRegister} {
		s.Run(mode, func() {
			s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID,
				providers.AccessPlaneDispatch, providers.AuthenticationMethodTOTP,
				providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended}, nil))
			s.resolvesUser()

			resp, err := s.executor.Execute(s.nodeContext(mode, withCode(), inSession()))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(ErrAccountSuspended.Code, resp.Error.Code)
		})
	}
	s.assertNoSignInStarted()
}

// A code submitted while a hold that names none lasts is answered exactly as a wrong code, without being checked,
// so the hold is not revealed.
func (s *TOTPAuthExecutorTestSuite) TestACodeFromAUserHeldWithoutAReason() {
	s.Run("verify", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.enrolled(true)

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, withCode(), nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecUserInputRequired, resp.Status)
		s.Equal(ErrInvalidTOTPCode.Code, resp.Error.Code)
		s.assertEntry(resp, testTOTPIssuer)
		s.authnProvider.AssertNotCalled(s.T(), "AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
			mock.Anything, mock.Anything, mock.Anything)
	})
	s.Run("register", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.resumesThePendingQRCode()

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, withCode(), inSession()))

		s.Require().NoError(err)
		s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
		s.Equal(ErrInvalidTOTPCode.Code, resp.Error.Code)
		s.authnProvider.AssertNotCalled(s.T(), "Enroll", mock.Anything, mock.Anything, mock.Anything,
			mock.Anything, mock.Anything, mock.Anything)
	})
}

// A hold that names none is not revealed before a code is entered: verify and register ask for one as usual, as
// when a flow reaches them straight from the first factor.
func (s *TOTPAuthExecutorTestSuite) TestHeldUserIsAskedForACode() {
	s.Run("verify", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.enrolled(true)

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecUserInputRequired, resp.Status)
		s.Nil(resp.Error)
	})
	s.Run("register", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.resumesThePendingQRCode()

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, nil, inSession()))

		s.Require().NoError(err)
		s.Equal(providers.ExecUserInputRequired, resp.Status)
		s.Nil(resp.Error)
	})
}

// The challenge refuses a stated hold right after the first factor. A hold that names none is left to verify,
// which answers it as a wrong code, so the challenge does not reveal it.
func (s *TOTPAuthExecutorTestSuite) TestChallengeForAHeldUser() {
	s.Run("a stated hold names itself", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP,
			providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended}, nil))
		s.resolvesUser()

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, resp.Status)
		s.Equal(ErrAccountSuspended.Code, resp.Error.Code)
		s.assertNoSignInStarted()
	})
	s.Run("a hold that names none lets the challenge run", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.enrolled(true)

		resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecComplete, resp.Status)
		s.Nil(resp.Error)
	})
}

// A user with an app goes on to the code prompt, which names the entry the app was enrolled with.
func (s *TOTPAuthExecutorTestSuite) TestChallengeForAUserWithAnApp() {
	s.resolvesUser()
	s.enrolled(true)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Nil(resp.Error)
	s.assertEntry(resp, testTOTPIssuer)
}

// An issuer with characters JSON escapes still gives a valid key-value list, on the challenge and on verify's
// prompt.
func (s *TOTPAuthExecutorTestSuite) TestTheEntryOfAnIssuerWithSpecialCharacters() {
	const issuer = `Acme "Corp" <a&b> \ 1`
	for _, mode := range []string{ExecutorModeChallenge, ExecutorModeVerify} {
		s.Run(mode, func() {
			s.resolvesUser()
			s.startsAuthentication(&totp.AuthenticationStartData{Issuer: issuer}, nil)

			resp, err := s.executor.Execute(s.nodeContext(mode, nil, nil))

			s.Require().NoError(err)
			s.assertEntry(resp, issuer)
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestChallengeForAUserWithAnAppEnrolledWithNoIssuer() {
	s.resolvesUser()
	s.startsAuthentication(&totp.AuthenticationStartData{}, nil)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.NotContains(resp.AdditionalData, common.DataTOTPIssuer)
	s.NotContains(resp.AdditionalData, common.DataTOTPEntry)
}

// A user without an app gets an enrollment started and is asked for its first code, with its QR code and no
// error, so the flow's onIncomplete prompt shows the QR code.
func (s *TOTPAuthExecutorTestSuite) TestChallengeForAUserWithoutAnAppStartsAnEnrollment() {
	s.resolvesUser()
	s.enrolled(false)
	s.startsEnrollment(testTOTPSession, testTOTPURI, testTOTPManualKey)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Nil(resp.Error)
	s.Equal(testTOTPSession, resp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession])
}

func (s *TOTPAuthExecutorTestSuite) TestChallengeThatCannotStartAnEnrollment() {
	cases := map[string]struct {
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"the user has an app by now": {providerRefusal(authnprovidercm.ErrorCodeAlreadyEnrolled),
			ErrTOTPAlreadyEnrolled.Code},
		"stated hold":     {&authnprovidermgr.ErrorAccountSuspended, ErrAccountSuspended.Code},
		"another refusal": {&authncm.ErrorUserNotFound, ErrTOTPFirstFactorRequired.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.resolvesUser()
			s.enrolled(false)
			s.refusesToStart(tc.svcErr)

			resp, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
			s.Empty(resp.AdditionalData[common.DataTOTPURI])
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestVerifyAsksForACode() {
	s.resolvesUser()
	s.enrolled(true)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Empty(resp.AdditionalData[common.DataTOTPURI])
	s.assertEntry(resp, testTOTPIssuer)
	s.Nil(resp.Error)
}

// A correct code reads the app only to check the code, never to name its entry.
func (s *TOTPAuthExecutorTestSuite) TestVerifyWithACorrectCode() {
	s.resolvesUser()
	s.verifies(nil)

	ctx := s.nodeContext(ExecutorModeVerify, withCode(), nil)
	resp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]string{userInputTOTP}, ctx.GetConsumedInputs(), "a later step never reads the code again")
	s.Equal(totpAuthenticatedUser(), resp.AuthUser, "the state the code produced, not the first factor's")
	s.Equal(testTOTPUserID, resp.RuntimeData["userId"])
	s.assertNoSignInStarted()
}

func (s *TOTPAuthExecutorTestSuite) TestVerifyWithAWrongCode() {
	s.resolvesUser()
	s.enrolled(true)
	s.verifies(&authnprovidermgr.ErrorAuthenticationFailed)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, withCode(), nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Equal(ErrInvalidTOTPCode.Code, resp.Error.Code)
	s.assertEntry(resp, testTOTPIssuer)
}

// A hold that the code itself brings on, as the wrong code that locks the method, fails the step.
func (s *TOTPAuthExecutorTestSuite) TestVerifyRefusedByAStatedHold() {
	s.resolvesUser()
	s.verifies(&authnprovidermgr.ErrorAccountLocked)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, withCode(), nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrAccountLocked.Code, resp.Error.Code)
}

// A user deleted after the first factor fails the step as if no first factor was given.
func (s *TOTPAuthExecutorTestSuite) TestVerifyForAUserWhoCannotStartASignIn() {
	s.resolvesUser()
	s.startsAuthentication(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType,
		Code: authnprovidercm.ErrorCodeUserNotFound})

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
}

// A code from a user who has no app, such as one whose app was removed meanwhile, fails the step.
func (s *TOTPAuthExecutorTestSuite) TestVerifyForAUserWithoutAnApp() {
	s.resolvesUser()
	s.verifies(&authnprovidermgr.ErrorAuthenticationFailed)
	s.enrolled(false)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, withCode(), nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Nil(resp.Error)
}

// Reached without a code, register shows the pending QR code without starting another enrollment.
func (s *TOTPAuthExecutorTestSuite) TestRegisterAsksForTheFirstCode() {
	s.resolvesUser()
	s.resumesThePendingQRCode()

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, nil, inSession()))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Nil(resp.Error)
	s.assertNoEnrollmentStarted()
}

// A flow that reaches register with no pending enrollment starts one there.
func (s *TOTPAuthExecutorTestSuite) TestRegisterWithoutAnEnrollmentStartsOne() {
	s.resolvesUser()
	s.startsEnrollment(testTOTPSession, testTOTPURI, testTOTPManualKey)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, nil, nil))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Equal(testTOTPSession, resp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession])
	s.Nil(resp.Error)
}

func (s *TOTPAuthExecutorTestSuite) TestRegisterWithACorrectCode() {
	s.resolvesUser()
	s.enrolls(totpAuthenticatedUser(), nil)

	ctx := s.nodeContext(ExecutorModeRegister, withCode(), inSession())
	resp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]string{userInputTOTP}, ctx.GetConsumedInputs(), "a later step never reads the code again")
	s.Require().Contains(resp.RuntimeData, common.RuntimeKeyTOTPEnrollmentSession,
		"the session key is cleared, not left out")
	s.Empty(resp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession], "the session key is cleared")
	s.Equal(totpAuthenticatedUser(), resp.AuthUser, "the state the enrollment produced, not the first factor's")
	s.Equal(testTOTPUserID, resp.RuntimeData["userId"])
}

// A wrong code shows the same QR code again, so the entry the user already scanned keeps working.
func (s *TOTPAuthExecutorTestSuite) TestRegisterWithAWrongCodeShowsTheSameQRCode() {
	s.resolvesUser()
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumesThePendingQRCode()

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, withCode(), inSession()))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Equal(ErrInvalidTOTPCode.Code, resp.Error.Code)
	s.assertNoEnrollmentStarted()
}

func (s *TOTPAuthExecutorTestSuite) TestRegisterRefusedByAStatedHold() {
	s.resolvesUser()
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorAccountSuspended)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, withCode(), inSession()))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrAccountSuspended.Code, resp.Error.Code)
	s.Empty(resp.AdditionalData[common.DataTOTPURI])
}

// A pending enrollment that cannot be read again for another reason fails the step.
func (s *TOTPAuthExecutorTestSuite) TestRegisterThatCannotResume() {
	s.resolvesUser()
	s.resumes(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType,
		Code: authnprovidercm.ErrorCodeUserNotFound})

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, nil, inSession()))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
}

// When the session expired or ran out of attempts, a new enrollment starts and the user is told the QR
// code changed.
func (s *TOTPAuthExecutorTestSuite) TestRegisterPastItsSessionStartsAgain() {
	s.resolvesUser()
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumes(nil, providerRefusal(authnprovidercm.ErrorCodeEnrollmentSessionEnded))
	s.startsEnrollment(testTOTPNewSession, testTOTPNewURI, testTOTPNewManualKey)

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, withCode(), inSession()))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPNewURI, testTOTPNewManualKey)
	s.Equal(testTOTPNewSession, resp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession])
	s.Equal(ErrTOTPEnrollmentRestarted.Code, resp.Error.Code)
}

// A user who set an app up through another sign-in meanwhile cannot start a new enrollment, so the step fails.
func (s *TOTPAuthExecutorTestSuite) TestRegisterAfterAnotherEnrollmentFinished() {
	s.resolvesUser()
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumes(nil, providerRefusal(authnprovidercm.ErrorCodeEnrollmentSessionEnded))
	s.refusesToStart(providerRefusal(authnprovidercm.ErrorCodeAlreadyEnrolled))

	resp, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, withCode(), inSession()))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrTOTPAlreadyEnrolled.Code, resp.Error.Code)
	s.Require().Contains(resp.RuntimeData, common.RuntimeKeyTOTPEnrollmentSession,
		"the session key is cleared, not left out")
	s.Empty(resp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession])
}

// A user declared in a resource file cannot have an app stored, so neither step that would start an enrollment
// shows a QR code.
func (s *TOTPAuthExecutorTestSuite) TestADeclarativeUserIsNotShownAQRCode() {
	for _, mode := range []string{ExecutorModeChallenge, ExecutorModeRegister} {
		s.Run(mode, func() {
			s.resolvesUser()
			if mode == ExecutorModeChallenge {
				s.enrolled(false)
			}
			s.refusesToStart(providerRefusal(authnprovidercm.ErrorCodeCredentialsReadOnly))

			resp, err := s.executor.Execute(s.nodeContext(mode, nil, nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(ErrTOTPDeclarativeUser.Code, resp.Error.Code)
			s.Empty(resp.AdditionalData[common.DataTOTPURI])
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestServerErrorsFailTheStep() {
	serverErr := &tidcommon.InternalServerError
	s.Run("resolving the user", func() {
		s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(providers.AuthUser{}, (*providers.EntityReference)(nil), serverErr).Once()
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))
		s.Error(err)
	})
	for _, mode := range []string{ExecutorModeChallenge, ExecutorModeVerify} {
		s.Run("starting a sign-in in "+mode, func() {
			s.resolvesUser()
			s.startsAuthentication(nil, serverErr)
			_, err := s.executor.Execute(s.nodeContext(mode, nil, nil))
			s.Error(err)
		})
		s.Run("an unexpected sign-in start result in "+mode, func() {
			s.resolvesUser()
			s.startsAuthentication("not sign-in data", nil)
			_, err := s.executor.Execute(s.nodeContext(mode, nil, nil))
			s.Error(err)
		})
	}
	s.Run("verifying a code", func() {
		s.resolvesUser()
		s.verifies(serverErr)
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, withCode(), nil))
		s.Error(err)
	})
	s.Run("starting an enrollment", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.refusesToStart(serverErr)
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))
		s.Error(err)
	})
	s.Run("an unexpected start result", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP, mock.Anything,
			mock.Anything).Return("not enrollment data", nil).Once()
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeChallenge, nil, nil))
		s.Error(err)
	})
	s.Run("finishing an enrollment", func() {
		s.resolvesUser()
		s.enrolls(providers.AuthUser{}, serverErr)
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, withCode(), inSession()))
		s.Error(err)
	})
	s.Run("resuming an enrollment", func() {
		s.resolvesUser()
		s.resumes(nil, serverErr)
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, nil, inSession()))
		s.Error(err)
	})
	s.Run("an unexpected resume result", func() {
		s.resolvesUser()
		s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
			&totp.EnrollmentResumeRequest{EntityID: testTOTPUserID, SessionToken: testTOTPSession}, mock.Anything).
			Return("not enrollment data", nil).Once()
		_, err := s.executor.Execute(s.nodeContext(ExecutorModeRegister, nil, inSession()))
		s.Error(err)
	})
}

func (s *TOTPAuthExecutorTestSuite) TestAnUnreadableHoldFailsTheStep() {
	s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
		providers.AuthenticationMethodTOTP, providers.AccessDecision{}, &tidcommon.InternalServerError))
	s.resolvesUser()

	_, err := s.executor.Execute(s.nodeContext(ExecutorModeVerify, nil, nil))

	s.Error(err)
}

// A completed TOTP step is recorded as the TOTP authenticator in the sign-in assertion.
func (s *TOTPAuthExecutorTestSuite) TestIsRecordedAsTheTOTPAuthenticator() {
	s.Equal(authncm.AuthenticatorTOTP, getAuthnServiceName(ExecutorNameTOTPAuth))
}

// providerRefusal is a client error the authn provider manager returns with a provider code.
func providerRefusal(code string) *tidcommon.ServiceError {
	return &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: code}
}

// selfFlowContext returns a step of a self flow for the test user with no earlier sign-in.
func (s *TOTPAuthExecutorTestSuite) selfFlowContext(mode string, inputs map[string]string) *providers.NodeContext {
	ctx := s.nodeContext(mode, inputs, nil)
	ctx.FlowType = providers.FlowTypeSelf
	ctx.AuthUser = providers.AuthUser{}
	ctx.SetSelfFlowUser(testTOTPUserID)
	return ctx
}

// A self flow checks the self flow user's code with no earlier sign-in: the token is the first factor.
func (s *TOTPAuthExecutorTestSuite) TestSelfFlowVerifiesTheSelfFlowUsersCode() {
	s.verifies(nil)

	s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
		providers.AuthenticationMethodTOTP, providers.AccessDecision{Admitted: true}, nil))

	resp, err := s.executor.Execute(s.selfFlowContext(ExecutorModeVerify, withCode()))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal(totpAuthenticatedUser(), resp.AuthUser)
	s.authnProvider.AssertNotCalled(s.T(), "GetEntityReference", mock.Anything, mock.Anything)
}

// Enrolling changes the user, so a self flow with no earlier sign-in starts no enrollment.
func (s *TOTPAuthExecutorTestSuite) TestSelfFlowEnrollsOnlyAfterASignIn() {
	s.Run("register", func() {
		s.SetupTest()
		resp, err := s.executor.Execute(s.selfFlowContext(ExecutorModeRegister, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, resp.Status)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
		s.assertNoEnrollmentStarted()
	})
	s.Run("challenge for a user with no app", func() {
		s.SetupTest()
		s.enrolled(false)
		resp, err := s.executor.Execute(s.selfFlowContext(ExecutorModeChallenge, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, resp.Status)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
		s.assertNoEnrollmentStarted()
	})
}

// A self flow checks a lock on the self flow user at the dispatch plane before the code.
func (s *TOTPAuthExecutorTestSuite) TestSelfFlowUserLockedAtDispatch() {
	s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
		providers.AuthenticationMethodTOTP, providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}, nil))

	resp, err := s.executor.Execute(s.selfFlowContext(ExecutorModeVerify, withCode()))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrAccountLocked.Code, resp.Error.Code)
	s.authnProvider.AssertNotCalled(s.T(), "AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

// A self flow with no earlier sign-in asks a user with no app to sign in first, since setting one up needs it.
func (s *TOTPAuthExecutorTestSuite) TestSelfFlowVerifyForAUserWithNoApp() {
	s.enrolled(false)

	resp, err := s.executor.Execute(s.selfFlowContext(ExecutorModeVerify, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
}

// A setup a self flow started after a sign-in does not finish once the flow no longer holds that sign-in.
func (s *TOTPAuthExecutorTestSuite) TestSelfFlowEnrollmentFinishesOnlyWhileSignedIn() {
	ctx := s.selfFlowContext(ExecutorModeRegister, withCode())
	ctx.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession] = testTOTPSession

	resp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
	s.Equal("", resp.RuntimeData[common.RuntimeKeyTOTPEnrollmentSession], "the pending setup is dropped")
	s.authnProvider.AssertNotCalled(s.T(), "Enroll", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}
