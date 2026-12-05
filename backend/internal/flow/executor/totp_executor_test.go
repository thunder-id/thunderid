// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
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
	base.On("GetRequiredInputs", mock.Anything).Return([]providers.Input{
		{Identifier: inputTOTPCode, Type: providers.InputTypeOTP, Required: true},
	}).Maybe()
	flowFactory.On("CreateExecutor", ExecutorNameTOTPAuth, providers.ExecutorTypeAuthentication,
		mock.Anything, mock.Anything, mock.Anything).Return(base)
	s.executor = newTOTPAuthExecutor(flowFactory, s.authnProvider, s.totpService,
		newAccessGuard(admitAllAccess(s.T())))
}

// nodeContext returns a verify step for a user an earlier step authenticated.
func (s *TOTPAuthExecutorTestSuite) nodeContext(inputs, runtime map[string]string) *providers.NodeContext {
	if inputs == nil {
		inputs = map[string]string{}
	}
	if runtime == nil {
		runtime = map[string]string{}
	}
	return &providers.NodeContext{
		Context:      context.Background(),
		ExecutionID:  "execution-1",
		ExecutorMode: totpExecutorModeVerify,
		FlowType:     providers.FlowTypeAuthentication,
		AuthUser:     newPasskeyAuthenticatedUser(),
		UserInputs:   inputs,
		RuntimeData:  runtime,
	}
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

func (s *TOTPAuthExecutorTestSuite) resumes(data *totp.EnrollmentStartData, svcErr *tidcommon.ServiceError) {
	s.totpService.On("ResumeEnrollment", mock.Anything, &totp.EnrollmentResumeRequest{
		UserID: testTOTPUserID, SessionToken: testTOTPSession,
	}).Return(data, svcErr).Once()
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

// assertEnrollmentPrompt checks the step asks for the first code with the given QR data.
func (s *TOTPAuthExecutorTestSuite) assertEnrollmentPrompt(resp *providers.ExecutorResponse, sessionToken,
	uri, key string) {
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Equal(dataValueTrue, resp.RuntimeData[runtimeTOTPEnrolling])
	s.Equal(uri, resp.AdditionalData[dataTOTPURI])
	s.Equal(key, resp.AdditionalData[dataTOTPManualKey])
	s.Equal("300", resp.AdditionalData[dataTOTPExpiresIn])
	if sessionToken != "" {
		s.Equal(sessionToken, resp.RuntimeData[runtimeTOTPEnrollmentSession])
	}
	s.Require().Len(resp.Inputs, 1)
	s.Equal(inputTOTPCode, resp.Inputs[0].Identifier)
}

func (s *TOTPAuthExecutorTestSuite) TestRefusesAnotherMode() {
	ctx := s.nodeContext(nil, nil)
	ctx.ExecutorMode = "remove"

	_, err := s.executor.Execute(ctx)

	s.Error(err)
}

// A user who was only identified, or whose authenticated state names no user, never reaches a code.
func (s *TOTPAuthExecutorTestSuite) TestRequiresAnAuthenticatedUser() {
	s.Run("not authenticated", func() {
		ctx := s.nodeContext(nil, map[string]string{userAttributeUserID: testTOTPUserID})
		ctx.AuthUser = providers.AuthUser{}

		resp, err := s.executor.Execute(ctx)

		s.Require().NoError(err)
		s.Equal(providers.ExecFailure, resp.Status)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
	})
	s.Run("no user in the authenticated state", func() {
		s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(newPasskeyAuthenticatedUser(), (*providers.EntityReference)(nil), nil).Once()

		resp, err := s.executor.Execute(s.nodeContext(nil, nil))

		s.Require().NoError(err)
		s.Equal(ErrTOTPFirstFactorRequired.Code, resp.Error.Code)
	})
	s.totpService.AssertNotCalled(s.T(), "GetEnrollment", mock.Anything, mock.Anything)
}

func (s *TOTPAuthExecutorTestSuite) TestHeldUser() {
	cases := map[string]struct {
		decision providers.AccessDecision
		wantCode string
	}{
		"no stated hold answers as a wrong code": {providers.AccessDecision{}, ErrInvalidTOTPCode.Code},
		"a stated hold names itself": {providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended},
			ErrAccountSuspended.Code},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			s.executor.accessGuard = newAccessGuard(expectAccess(s.T(), testTOTPUserID,
				providers.AccessPlaneDispatch, providers.AuthenticationMethodTOTP, tc.decision, nil))
			s.resolvesUser()

			resp, err := s.executor.Execute(s.nodeContext(nil, nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
		})
	}
	s.totpService.AssertNotCalled(s.T(), "GetEnrollment", mock.Anything, mock.Anything)
}

func (s *TOTPAuthExecutorTestSuite) TestEnrolledUserIsAskedForACode() {
	s.resolvesUser()
	s.enrolled(true)

	resp, err := s.executor.Execute(s.nodeContext(nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Empty(resp.RuntimeData[runtimeTOTPEnrolling], "the code prompt, not the enrollment prompt")
	s.Empty(resp.AdditionalData[dataTOTPURI])
	s.Equal(testTOTPIssuer, resp.AdditionalData[dataTOTPIssuer], "the prompt names the entry the app was added as")
	s.Nil(resp.Error)
}

func (s *TOTPAuthExecutorTestSuite) TestEnrolledUserWithACorrectCode() {
	s.resolvesUser()
	s.enrolled(true)
	s.verifies(nil)

	resp, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode}, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal(totpAuthenticatedUser(), resp.AuthUser, "the state the code produced, not the first factor's")
	s.Equal(testTOTPUserID, resp.RuntimeData["userId"])
}

func (s *TOTPAuthExecutorTestSuite) TestEnrolledUserWithARefusedCode() {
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

			resp, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode}, nil))

			s.Require().NoError(err)
			s.Equal(providers.ExecUserInputRequired, resp.Status)
			s.Equal(tc.wantCode, resp.Error.Code)
			s.Equal(testTOTPIssuer, resp.AdditionalData[dataTOTPIssuer])
		})
	}
}

func (s *TOTPAuthExecutorTestSuite) TestUserWithoutAnAppStartsEnrollment() {
	s.resolvesUser()
	s.enrolled(false)
	s.startsEnrollment(testTOTPSession, testTOTPURI, testTOTPManualKey)

	resp, err := s.executor.Execute(s.nodeContext(nil, nil))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPSession, testTOTPURI, testTOTPManualKey)
	s.Nil(resp.Error)
}

// Returning to the step with no code, as on a reload, shows the pending QR code without starting another.
func (s *TOTPAuthExecutorTestSuite) TestPendingEnrollmentIsShownAgain() {
	s.resolvesUser()
	s.enrolled(false)
	s.resumes(&totp.EnrollmentStartData{URI: testTOTPURI, ManualEntryKey: testTOTPManualKey,
		SessionToken: testTOTPSession, ExpiresIn: 300}, nil)

	resp, err := s.executor.Execute(s.nodeContext(nil,
		map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, "", testTOTPURI, testTOTPManualKey)
	s.authnProvider.AssertNotCalled(s.T(), "InitiateEnrollment", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

func (s *TOTPAuthExecutorTestSuite) TestEnrollmentWithACorrectCode() {
	s.resolvesUser()
	s.enrolled(false)
	s.enrolls(totpAuthenticatedUser(), nil)

	resp, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode},
		map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Empty(resp.RuntimeData[runtimeTOTPEnrollmentSession], "the session key is cleared")
	s.Empty(resp.RuntimeData[runtimeTOTPEnrolling])
	s.Equal(totpAuthenticatedUser(), resp.AuthUser, "the state the enrollment produced, not the first factor's")
	s.Equal(testTOTPUserID, resp.RuntimeData["userId"])
}

// A wrong code shows the same QR code again, so the entry the user already scanned keeps working.
func (s *TOTPAuthExecutorTestSuite) TestEnrollmentWithAWrongCodeShowsTheSameQRCode() {
	s.resolvesUser()
	s.enrolled(false)
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumes(&totp.EnrollmentStartData{URI: testTOTPURI, ManualEntryKey: testTOTPManualKey,
		SessionToken: testTOTPSession, ExpiresIn: 300}, nil)

	resp, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode},
		map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, "", testTOTPURI, testTOTPManualKey)
	s.Equal(ErrInvalidTOTPCode.Code, resp.Error.Code)
	s.authnProvider.AssertNotCalled(s.T(), "InitiateEnrollment", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

// When the session expired or ran out of attempts, a new enrollment starts and the user is told the QR
// code changed.
func (s *TOTPAuthExecutorTestSuite) TestEnrollmentPastItsSessionStartsAgain() {
	s.resolvesUser()
	s.enrolled(false)
	s.enrolls(providers.AuthUser{}, &authnprovidermgr.ErrorEnrollmentFailed)
	s.resumes(nil, &totp.ErrorInvalidEnrollmentSession)
	s.startsEnrollment(testTOTPNewSession, testTOTPNewURI, testTOTPNewManualKey)

	resp, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode},
		map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}))

	s.Require().NoError(err)
	s.assertEnrollmentPrompt(resp, testTOTPNewSession, testTOTPNewURI, testTOTPNewManualKey)
	s.Equal(ErrTOTPEnrollmentRestarted.Code, resp.Error.Code)
}

// A user enrolled meanwhile, so the enrollment cannot start, is asked for a code instead.
func (s *TOTPAuthExecutorTestSuite) TestEnrollmentThatCannotStartAsksForACode() {
	s.resolvesUser()
	s.enrolled(false)
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP, mock.Anything,
		mock.Anything).Return(nil, &authnprovidermgr.ErrorEnrollmentFailed).Once()

	resp, err := s.executor.Execute(s.nodeContext(nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	s.Empty(resp.RuntimeData[runtimeTOTPEnrolling])
	s.Empty(resp.AdditionalData[dataTOTPURI])
}

func (s *TOTPAuthExecutorTestSuite) TestEnrollmentRefusedByAStatedHold() {
	s.resolvesUser()
	s.enrolled(false)
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP, mock.Anything,
		mock.Anything).Return(nil, &authnprovidermgr.ErrorAccountSuspended).Once()

	resp, err := s.executor.Execute(s.nodeContext(nil, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(ErrAccountSuspended.Code, resp.Error.Code)
}

func (s *TOTPAuthExecutorTestSuite) TestServerErrorsFailTheStep() {
	serverErr := &tidcommon.InternalServerError
	s.Run("reading the enrollment", func() {
		s.resolvesUser()
		s.totpService.On("GetEnrollment", mock.Anything, testTOTPUserID).Return(nil, serverErr).Once()
		_, err := s.executor.Execute(s.nodeContext(nil, nil))
		s.Error(err)
	})
	s.Run("verifying a code", func() {
		s.resolvesUser()
		s.enrolled(true)
		s.verifies(serverErr)
		_, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode}, nil))
		s.Error(err)
	})
	s.Run("starting an enrollment", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
			mock.Anything, mock.Anything).Return(nil, serverErr).Once()
		_, err := s.executor.Execute(s.nodeContext(nil, nil))
		s.Error(err)
	})
	s.Run("finishing an enrollment", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.enrolls(providers.AuthUser{}, serverErr)
		_, err := s.executor.Execute(s.nodeContext(map[string]string{inputTOTPCode: testTOTPCode},
			map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}))
		s.Error(err)
	})
	s.Run("resuming an enrollment", func() {
		s.resolvesUser()
		s.enrolled(false)
		s.resumes(nil, serverErr)
		_, err := s.executor.Execute(s.nodeContext(nil,
			map[string]string{runtimeTOTPEnrollmentSession: testTOTPSession}))
		s.Error(err)
	})
	s.Run("resolving the user", func() {
		s.authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(providers.AuthUser{}, (*providers.EntityReference)(nil), serverErr).Once()
		_, err := s.executor.Execute(s.nodeContext(nil, nil))
		s.Error(err)
	})
}

// A completed TOTP step is recorded as the TOTP authenticator in the sign-in assertion.
func (s *TOTPAuthExecutorTestSuite) TestIsRecordedAsTheTOTPAuthenticator() {
	s.Equal(authncm.AuthenticatorTOTP, getAuthnServiceName(ExecutorNameTOTPAuth))
}
