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
	"github.com/thunder-id/thunderid/tests/mocks/authn/totpmock"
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
	totpService   *totpmock.TOTPServiceInterfaceMock
	executor      *totpAuthExecutor
}

func TestTOTPAuthExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(TOTPAuthExecutorTestSuite))
}

func (s *TOTPAuthExecutorTestSuite) SetupTest() {
	s.authnProvider = managermock.NewAuthnProviderManagerMock(s.T())
	s.totpService = totpmock.NewTOTPServiceInterfaceMock(s.T())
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
	s.executor = newTOTPAuthExecutor(flowFactory, s.authnProvider, s.totpService,
		newAccessGuard(admitAllAccess(s.T())))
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
	return map[string]string{inputTOTPCode: testTOTPCode}
}

// inSession returns the runtime data of a step that started an enrollment.
func inSession() map[string]string {
	return map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}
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

// enrolled makes the user hold an app enrolled under testTOTPIssuer, or none.
func (s *TOTPAuthExecutorTestSuite) enrolled(enrolled bool) {
	enrollment := &totp.Enrollment{}
	if enrolled {
		enrollment = &totp.Enrollment{Enrolled: true, Issuer: testTOTPIssuer}
	}
	s.totpService.On("GetEnrollment", mock.Anything, testTOTPUserID).Return(enrollment, nil).Once()
}

func (s *TOTPAuthExecutorTestSuite) startsEnrollment(sessionToken, uri, key string) {
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{UserID: testTOTPUserID}, (*providers.AuthnMetadata)(nil)).
		Return(&totp.EnrollmentStartData{URI: uri, ManualEntryKey: key, SessionToken: sessionToken,
			ExpiresIn: 300}, nil).Once()
}

func (s *TOTPAuthExecutorTestSuite) refusesToStart(svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP, mock.Anything,
		mock.Anything).Return(nil, svcErr).Once()
}

func (s *TOTPAuthExecutorTestSuite) resumes(data *totp.EnrollmentStartData, svcErr *tidcommon.ServiceError) {
	s.totpService.On("ResumeEnrollment", mock.Anything, &totp.EnrollmentResumeRequest{
		UserID: testTOTPUserID, SessionToken: testTOTPSession,
	}).Return(data, svcErr).Once()
}

func (s *TOTPAuthExecutorTestSuite) resumesThePendingQRCode() {
	s.resumes(&totp.EnrollmentStartData{URI: testTOTPURI, ManualEntryKey: testTOTPManualKey,
		SessionToken: testTOTPSession, ExpiresIn: 300}, nil)
}

func (s *TOTPAuthExecutorTestSuite) enrolls(authUser providers.AuthUser, svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("Enroll", mock.Anything, map[string]interface{}(nil), map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.EnrollmentFinishRequest{
			UserID: testTOTPUserID, SessionToken: testTOTPSession, Code: testTOTPCode,
		},
	}, (*providers.RequestedAttributes)(nil), (*providers.AuthnMetadata)(nil), mock.Anything).
		Return(authUser, providers.AuthenticatedClaims{"userId": testTOTPUserID}, svcErr).Once()
}

func (s *TOTPAuthExecutorTestSuite) verifies(svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}(nil), map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.VerifyRequest{UserID: testTOTPUserID, Code: testTOTPCode},
	}, (*providers.RequestedAttributes)(nil), (*providers.AuthnMetadata)(nil), mock.Anything).
		Return(totpAuthenticatedUser(), providers.AuthenticatedClaims{"userId": testTOTPUserID}, svcErr).Once()
}

// assertEnrollmentData checks the step carries the given QR data.
func (s *TOTPAuthExecutorTestSuite) assertEnrollmentData(resp *providers.ExecutorResponse, uri, key string) {
	s.Equal(uri, resp.AdditionalData[dataTOTPURI])
	s.Equal(key, resp.AdditionalData[dataTOTPManualKey])
	s.Equal("300", resp.AdditionalData[dataTOTPExpiresIn])
}

// assertEntry checks the step names the authenticator app entry by the given issuer, raw and as a one-row
// key-value list.
func (s *TOTPAuthExecutorTestSuite) assertEntry(resp *providers.ExecutorResponse, issuer string) {
	s.Equal(issuer, resp.AdditionalData[dataTOTPIssuer])
	var rows []map[string]string
	s.Require().NoError(json.Unmarshal([]byte(resp.AdditionalData[dataTOTPEntry]), &rows),
		"the entry must be a JSON key-value list")
	s.Equal([]map[string]string{{"label": "{{ t(signin:forms.totp.entry.label) }}", "value": issuer}}, rows)
}

// assertEnrollmentPrompt checks the step asks for the first code with the given QR data.
func (s *TOTPAuthExecutorTestSuite) assertEnrollmentPrompt(resp *providers.ExecutorResponse, uri, key string) {
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.assertEnrollmentData(resp, uri, key)
	s.Require().Len(resp.Inputs, 1)
	s.Equal(inputTOTPCode, resp.Inputs[0].Identifier)
	s.True(resp.Inputs[0].OneTimeUse, "the engine clears the code once a step used it")
}

func (s *TOTPAuthExecutorTestSuite) TestRefusesAnotherMode() {
	_, err := s.executor.Execute(s.nodeContext("remove", nil, nil))

	s.Error(err)
}

// A user who was only identified, or whose authenticated state names no user, never reaches the app.
func (s *TOTPAuthExecutorTestSuite) TestRequiresAnAuthenticatedUser() {
	for _, mode := range []string{totpExecutorModeChallenge, totpExecutorModeVerify, totpExecutorModeRegister} {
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

		resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
	})
	s.totpService.AssertNotCalled(s.T(), "GetEnrollment", mock.Anything, mock.Anything)
}

func (s *TOTPAuthExecutorTestSuite) TestHeldUser() {
	cases := map[string]struct {
		decision providers.AccessDecision
		inputs   map[string]string
		wantCode string
	}{
		"no stated hold answers a code as a wrong code": {providers.AccessDecision{}, withCode(),
			ErrInvalidTOTPCode.Code},
		"a stated hold names itself": {providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended},
			nil, ErrAccountSuspended.Code},
	}
	for name, tc := range cases {
		for _, mode := range []string{totpExecutorModeVerify, totpExecutorModeRegister} {
			s.Run(name+" in "+mode, func() {
				s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID,
					providers.AccessPlaneDispatch, providers.AuthenticationMethodTOTP, tc.decision, nil))
				s.resolvesUser()

				resp, err := s.executor.Execute(s.nodeContext(mode, tc.inputs, inSession()))

				s.Require().NoError(err)
				s.Equal(providers.ExecFailure, resp.Status)
				s.Equal(tc.wantCode, resp.Error.Code)
			})
		}
	}
	s.totpService.AssertNotCalled(s.T(), "GetEnrollment", mock.Anything, mock.Anything)
}

// A hold that names none is not revealed before a code is entered: verify and register ask for one as usual, as
// when a flow reaches them straight from the first factor.
func (s *TOTPAuthExecutorTestSuite) TestHeldUserIsAskedForACode() {
	s.Run("verify", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.enrolled(true)

		resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeVerify, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecUserInputRequired, resp.Status)
		s.Nil(resp.Error)
	})
	s.Run("register", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.resumesThePendingQRCode()

		resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, nil, inSession()))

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

		resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, resp.Status)
		s.Equal(ErrAccountSuspended.Code, resp.Error.Code)
		s.totpService.AssertNotCalled(s.T(), "GetEnrollment", mock.Anything, mock.Anything)
	})
	s.Run("a hold that names none lets the challenge run", func() {
		s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
			providers.AuthenticationMethodTOTP, providers.AccessDecision{}, nil))
		s.resolvesUser()
		s.enrolled(true)

		resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

		s.Require().NoError(err)
		s.Equal(providers.ExecComplete, resp.Status)
		s.Nil(resp.Error)
	})
}

// A user with an app goes on to the code prompt, which names the entry the app was enrolled with.
func (s *TOTPAuthExecutorTestSuite) TestChallengeForAUserWithAnApp() {
	s.resolvesUser()
	s.enrolled(true)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Nil(resp.Error)
	s.assertEntry(resp, testTOTPIssuer)
}

// An issuer with characters JSON escapes still gives a valid key-value list, on the challenge and on verify's
// prompt.
func (s *TOTPAuthExecutorTestSuite) TestTheEntryOfAnIssuerWithSpecialCharacters() {
	const issuer = `Acme "Corp" <a&b> \ 1`
	for _, mode := range []string{totpExecutorModeChallenge, totpExecutorModeVerify} {
		s.Run(mode, func() {
			s.resolvesUser()
			s.totpService.On("GetEnrollment", mock.Anything, testTOTPUserID).
				Return(&totp.Enrollment{Enrolled: true, Issuer: issuer}, nil).Once()

			resp, err := s.executor.Execute(s.nodeContext(mode, nil, nil))

			s.Require().NoError(err)
			s.assertEntry(resp, issuer)
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestChallengeForAUserWithAnAppEnrolledWithNoIssuer() {
	s.resolvesUser()
	s.totpService.On("GetEnrollment", mock.Anything, testTOTPUserID).
		Return(&totp.Enrollment{Enrolled: true}, nil).Once()

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.NotContains(resp.AdditionalData, dataTOTPIssuer)
	s.NotContains(resp.AdditionalData, dataTOTPEntry)
}

// A user without an app gets an enrollment started and is asked for its first code, with its QR code and no
// error, so the flow's onIncomplete prompt shows the QR code.
func (s *TOTPAuthExecutorTestSuite) TestChallengeForAUserWithoutAnAppStartsAnEnrollment() {
	s.resolvesUser()
	s.enrolled(false)
	s.startsEnrollment(testTOTPSession, testTOTPURI, testTOTPManualKey)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Nil(resp.Error)
	s.Equal(testTOTPSession, resp.RuntimeData[runtimeTOTPEnrollmentSession])
}

func (s *TOTPAuthExecutorTestSuite) TestChallengeThatCannotStartAnEnrollment() {
	cases := map[string]struct {
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"the user has an app by now": {&authnprovidermgr.ErrorEnrollmentFailed, ErrTOTPAlreadyEnrolled.Code},
		"stated hold":                {&authnprovidermgr.ErrorAccountSuspended, ErrAccountSuspended.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.resolvesUser()
			s.enrolled(false)
			s.refusesToStart(tc.svcErr)

			resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
			s.Empty(resp.AdditionalData[dataTOTPURI])
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestVerifyAsksForACode() {
	s.resolvesUser()
	s.enrolled(true)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeVerify, nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Empty(resp.AdditionalData[dataTOTPURI])
	s.assertEntry(resp, testTOTPIssuer)
	s.Nil(resp.Error)
}

func (s *TOTPAuthExecutorTestSuite) TestVerifyWithACorrectCode() {
	s.resolvesUser()
	s.enrolled(true)
	s.verifies(nil)

	ctx := s.nodeContext(totpExecutorModeVerify, withCode(), nil)
	resp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]string{inputTOTPCode}, ctx.GetConsumedInputs(), "a later step never reads the code again")
	s.Equal(totpAuthenticatedUser(), resp.AuthUser, "the state the code produced, not the first factor's")
	s.Equal(testTOTPUserID, resp.RuntimeData["userId"])
}

func (s *TOTPAuthExecutorTestSuite) TestVerifyWithARefusedCode() {
	cases := map[string]struct {
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"wrong or reused code": {&authnprovidermgr.ErrorAuthenticationFailed, ErrInvalidTOTPCode.Code},
		"stated hold":          {&authnprovidermgr.ErrorAccountLocked, ErrAccountLocked.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.resolvesUser()
			s.enrolled(true)
			s.verifies(tc.svcErr)

			resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeVerify, withCode(), nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecUserInputRequired, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
			s.assertEntry(resp, testTOTPIssuer)
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestVerifyForAUserWithoutAnApp() {
	s.resolvesUser()
	s.enrolled(false)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeVerify, withCode(), nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Nil(resp.Error)
}

// Reached without a code, register shows the pending QR code without starting another enrollment.
func (s *TOTPAuthExecutorTestSuite) TestRegisterAsksForTheFirstCode() {
	s.resolvesUser()
	s.resumesThePendingQRCode()

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, nil, inSession()))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Nil(resp.Error)
	s.authnProvider.AssertNotCalled(s.T(), "InitiateEnrollment", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

// A flow that reaches register with no pending enrollment starts one there.
func (s *TOTPAuthExecutorTestSuite) TestRegisterWithoutAnEnrollmentStartsOne() {
	s.resolvesUser()
	s.enrolled(false)
	s.startsEnrollment(testTOTPSession, testTOTPURI, testTOTPManualKey)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, nil, nil))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
	s.Equal(testTOTPSession, resp.RuntimeData[runtimeTOTPEnrollmentSession])
	s.Nil(resp.Error)
}

func (s *TOTPAuthExecutorTestSuite) TestRegisterWithACorrectCode() {
	s.resolvesUser()
	s.enrolls(totpAuthenticatedUser(), nil)

	ctx := s.nodeContext(totpExecutorModeRegister, withCode(), inSession())
	resp, err := s.executor.Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]string{inputTOTPCode}, ctx.GetConsumedInputs(), "a later step never reads the code again")
	s.Require().Contains(resp.RuntimeData, runtimeTOTPEnrollmentSession, "the session key is cleared, not left out")
	s.Empty(resp.RuntimeData[runtimeTOTPEnrollmentSession], "the session key is cleared")
	s.Equal(totpAuthenticatedUser(), resp.AuthUser, "the state the enrollment produced, not the first factor's")
	s.Equal(testTOTPUserID, resp.RuntimeData["userId"])
}

// A refused code shows the same QR code again, so the entry the user already scanned keeps working.
func (s *TOTPAuthExecutorTestSuite) TestRegisterWithARefusedCodeShowsTheSameQRCode() {
	cases := map[string]struct {
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"wrong code":  {&authnprovidermgr.ErrorEnrollmentFailed, ErrInvalidTOTPCode.Code},
		"stated hold": {&authnprovidermgr.ErrorAccountSuspended, ErrAccountSuspended.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.resolvesUser()
			s.enrolls(providers.AuthUser{}, tc.svcErr)
			s.resumesThePendingQRCode()

			resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, withCode(), inSession()))

			s.Require().NoError(err)
			s.assertEnrollmentPrompt(resp, testTOTPURI, testTOTPManualKey)
			s.Equal(tc.wantCode, resp.Error.Code)
		})
	}
	s.authnProvider.AssertNotCalled(s.T(), "InitiateEnrollment", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

// When the session expired or ran out of attempts, a new enrollment starts and the user is told the QR
// code changed.
func (s *TOTPAuthExecutorTestSuite) TestRegisterPastItsSessionStartsAgain() {
	s.resolvesUser()
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumes(nil, &totp.ErrorInvalidEnrollmentSession)
	s.startsEnrollment(testTOTPNewSession, testTOTPNewURI, testTOTPNewManualKey)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, withCode(), inSession()))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPNewURI, testTOTPNewManualKey)
	s.Equal(testTOTPNewSession, resp.RuntimeData[runtimeTOTPEnrollmentSession])
	s.Equal(ErrTOTPEnrollmentRestarted.Code, resp.Error.Code)
}

// A user who set an app up through another sign-in meanwhile cannot start a new enrollment, so the step fails.
func (s *TOTPAuthExecutorTestSuite) TestRegisterAfterAnotherEnrollmentFinished() {
	s.resolvesUser()
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumes(nil, &totp.ErrorInvalidEnrollmentSession)
	s.refusesToStart(&authnprovidermgr.ErrorEnrollmentFailed)

	resp, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, withCode(), inSession()))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrTOTPAlreadyEnrolled.Code, resp.Error.Code)
	s.Require().Contains(resp.RuntimeData, runtimeTOTPEnrollmentSession, "the session key is cleared, not left out")
	s.Empty(resp.RuntimeData[runtimeTOTPEnrollmentSession])
}

// A user declared in a resource file cannot have an app stored, so neither step that would start an enrollment
// shows a QR code.
func (s *TOTPAuthExecutorTestSuite) TestADeclarativeUserIsNotShownAQRCode() {
	for _, mode := range []string{totpExecutorModeChallenge, totpExecutorModeRegister} {
		s.Run(mode, func() {
			s.resolvesUser()
			s.totpService.On("GetEnrollment", mock.Anything, testTOTPUserID).
				Return(&totp.Enrollment{Declarative: true}, nil).Once()

			resp, err := s.executor.Execute(s.nodeContext(mode, nil, nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(ErrTOTPDeclarativeUser.Code, resp.Error.Code)
			s.Empty(resp.AdditionalData[dataTOTPURI])
		})
	}
	s.authnProvider.AssertNotCalled(s.T(), "InitiateEnrollment", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

func (s *TOTPAuthExecutorTestSuite) TestServerErrorsFailTheStep() {
	serverErr := &tidcommon.InternalServerError
	s.Run("resolving the user", func() {
		s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(providers.AuthUser{}, (*providers.EntityReference)(nil), serverErr).Once()
		_, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))
		s.Error(err)
	})
	for _, mode := range []string{totpExecutorModeChallenge, totpExecutorModeVerify, totpExecutorModeRegister} {
		s.Run("reading the enrollment in "+mode, func() {
			s.resolvesUser()
			s.totpService.On("GetEnrollment", mock.Anything, testTOTPUserID).Return(nil, serverErr).Once()
			_, err := s.executor.Execute(s.nodeContext(mode, nil, nil))
			s.Error(err)
		})
	}
	s.Run("verifying a code", func() {
		s.resolvesUser()
		s.enrolled(true)
		s.verifies(serverErr)
		_, err := s.executor.Execute(s.nodeContext(totpExecutorModeVerify, withCode(), nil))
		s.Error(err)
	})
	s.Run("starting an enrollment", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.refusesToStart(serverErr)
		_, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))
		s.Error(err)
	})
	s.Run("an unexpected start result", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP, mock.Anything,
			mock.Anything).Return("not enrollment data", nil).Once()
		_, err := s.executor.Execute(s.nodeContext(totpExecutorModeChallenge, nil, nil))
		s.Error(err)
	})
	s.Run("finishing an enrollment", func() {
		s.resolvesUser()
		s.enrolls(providers.AuthUser{}, serverErr)
		_, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, withCode(), inSession()))
		s.Error(err)
	})
	s.Run("resuming an enrollment", func() {
		s.resolvesUser()
		s.resumes(nil, serverErr)
		_, err := s.executor.Execute(s.nodeContext(totpExecutorModeRegister, nil, inSession()))
		s.Error(err)
	})
}

func (s *TOTPAuthExecutorTestSuite) TestAnUnreadableHoldFailsTheStep() {
	s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID, providers.AccessPlaneDispatch,
		providers.AuthenticationMethodTOTP, providers.AccessDecision{}, &tidcommon.InternalServerError))
	s.resolvesUser()

	_, err := s.executor.Execute(s.nodeContext(totpExecutorModeVerify, nil, nil))

	s.Error(err)
}

// A completed TOTP step is recorded as the TOTP authenticator in the sign-in assertion.
func (s *TOTPAuthExecutorTestSuite) TestIsRecordedAsTheTOTPAuthenticator() {
	s.Equal(authncm.AuthenticatorTOTP, getAuthnServiceName(ExecutorNameTOTPAuth))
}
