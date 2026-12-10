// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package selftotp

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/authn/totp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/tests/mocks/authn/totpmock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
	"github.com/thunder-id/thunderid/tests/mocks/usermock"
)

const (
	testUserID         = "user-1"
	selfTOTPTestMaxAge = 600
)

// withSelfServiceMaxAge sets the self-service maximum authentication age for one test.
func withSelfServiceMaxAge(t *testing.T, maxAge int) {
	config.ResetServerRuntime()
	cfg := &config.Config{}
	cfg.User.SelfService.MaxAuthenticationAgeSeconds = &maxAge
	require.NoError(t, config.InitializeServerRuntime("", cfg))
	t.Cleanup(config.ResetServerRuntime)
}

// selfContext is a request of the user themselves, signed in authAgo before now; a negative authAgo leaves
// auth_time out.
func selfContext(authAgo time.Duration) context.Context {
	attributes := map[string]any{}
	if authAgo >= 0 {
		attributes["auth_time"] = float64(time.Now().Add(-authAgo).Unix())
	}
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest(testUserID, "", "token", nil, attributes))
}

type SelfTOTPServiceTestSuite struct {
	suite.Suite
	userService   *usermock.UserServiceInterfaceMock
	totpService   *totpmock.TOTPServiceInterfaceMock
	authnProvider *managermock.AuthnProviderManagerMock
	governance    *identitygovernancemock.IdentityGovernanceServiceInterfaceMock
	service       selfTOTPServiceInterface
}

func TestSelfTOTPServiceTestSuite(t *testing.T) {
	suite.Run(t, new(SelfTOTPServiceTestSuite))
}

func (s *SelfTOTPServiceTestSuite) SetupTest() {
	withSelfServiceMaxAge(s.T(), selfTOTPTestMaxAge)
	s.userService = usermock.NewUserServiceInterfaceMock(s.T())
	s.totpService = totpmock.NewTOTPServiceInterfaceMock(s.T())
	s.authnProvider = managermock.NewAuthnProviderManagerMock(s.T())
	s.governance = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(s.T())
	s.service = newSelfTOTPService(s.userService, s.totpService, s.authnProvider, s.governance)
}

// noHold has the user neither suspended nor expired.
func (s *SelfTOTPServiceTestSuite) noHold() {
	s.governance.On("AccessHold", mock.Anything, testUserID).
		Return(providers.AccessRefusalReason(""), (*tidcommon.ServiceError)(nil)).Once()
}

// enrollment has the TOTP service report the user's enrollment.
func (s *SelfTOTPServiceTestSuite) enrollment(enrollment *totp.Enrollment) {
	s.totpService.On("GetEnrollment", mock.Anything, testUserID).
		Return(enrollment, (*tidcommon.ServiceError)(nil)).Once()
}

func (s *SelfTOTPServiceTestSuite) TestGetEnrollment() {
	tests := []struct {
		name       string
		enrollment *totp.Enrollment
		want       *TOTPEnrollmentResponse
	}{
		{
			name: "enrolled",
			enrollment: &totp.Enrollment{Enrolled: true, EnrolledAt: time.Date(2026, 11, 20, 8, 15, 0, 0, time.UTC),
				Issuer: "Acme"},
			want: &TOTPEnrollmentResponse{Enrolled: true, EnrolledAt: "2026-11-20T08:15:00Z"},
		},
		{
			name:       "not enrolled",
			enrollment: &totp.Enrollment{},
			want:       &TOTPEnrollmentResponse{},
		},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.enrollment(tc.enrollment)

			got, svcErr := s.service.GetEnrollment(selfContext(0), testUserID)

			s.Nil(svcErr)
			s.Equal(tc.want, got)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestGetEnrollment_ReadFailure() {
	tests := []struct {
		name    string
		readErr *tidcommon.ServiceError
		wantErr string
	}{
		{name: "user not found", readErr: &authncommon.ErrorUserNotFound, wantErr: user.ErrorUserNotFound.Code},
		{name: "server error", readErr: &tidcommon.InternalServerError, wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.totpService.On("GetEnrollment", mock.Anything, testUserID).
				Return((*totp.Enrollment)(nil), tc.readErr).Once()

			got, svcErr := s.service.GetEnrollment(selfContext(0), testUserID)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestStartEnrollment() {
	s.noHold()
	s.enrollment(&totp.Enrollment{})
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		&totp.EnrollmentStartRequest{EntityID: testUserID}, (*providers.AuthnMetadata)(nil)).
		Return(&totp.EnrollmentStartData{URI: "otpauth://totp/Acme:alice?secret=KEY", Secret: "KEY",
			SessionToken: "session-1", ExpiresIn: 300}, (*tidcommon.ServiceError)(nil)).Once()

	got, svcErr := s.service.StartEnrollment(selfContext(time.Minute), testUserID)

	s.Nil(svcErr)
	s.Equal(&TOTPEnrollmentStartResponse{OTPAuthURI: "otpauth://totp/Acme:alice?secret=KEY",
		ManualEntryKey: "KEY", SessionToken: "session-1", ExpiresIn: 300}, got)
}

func (s *SelfTOTPServiceTestSuite) TestStartEnrollment_SignInTooOld() {
	tests := []struct {
		name    string
		authAgo time.Duration
	}{
		{name: "older than the maximum age", authAgo: (selfTOTPTestMaxAge + 60) * time.Second},
		{name: "no sign-in time", authAgo: -1},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()

			got, svcErr := s.service.StartEnrollment(selfContext(tc.authAgo), testUserID)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(apierror.ErrRecentAuthenticationRequired.Code, svcErr.Code)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestStartEnrollment_HeldUser() {
	tests := []struct {
		name    string
		hold    providers.AccessRefusalReason
		holdErr *tidcommon.ServiceError
		wantErr string
	}{
		{name: "suspended", hold: providers.AccessRefusalReasonSuspended,
			wantErr: authncommon.ErrorAccountSuspended.Code},
		{name: "expired", hold: providers.AccessRefusalReasonExpired, wantErr: authncommon.ErrorAccountExpired.Code},
		{name: "hold unreadable", holdErr: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.governance.On("AccessHold", mock.Anything, testUserID).Return(tc.hold, tc.holdErr).Once()

			got, svcErr := s.service.StartEnrollment(selfContext(time.Minute), testUserID)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestStartEnrollment_UnavailableEnrollment() {
	tests := []struct {
		name       string
		enrollment *totp.Enrollment
		wantErr    string
	}{
		{name: "already enrolled", enrollment: &totp.Enrollment{Enrolled: true},
			wantErr: user.ErrorTOTPAlreadyEnrolled.Code},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.noHold()
			s.enrollment(tc.enrollment)

			got, svcErr := s.service.StartEnrollment(selfContext(time.Minute), testUserID)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestStartEnrollment_Refused() {
	clientRefusal := func(code string) *tidcommon.ServiceError {
		return &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: code}
	}
	tests := []struct {
		name    string
		refusal *tidcommon.ServiceError
		wantErr string
	}{
		{name: "server error", refusal: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
		{name: "suspended", refusal: &authnprovidermgr.ErrorAccountSuspended,
			wantErr: authncommon.ErrorAccountSuspended.Code},
		{name: "enrolled meanwhile", refusal: clientRefusal(authnprovidercm.ErrorCodeAlreadyEnrolled),
			wantErr: user.ErrorTOTPAlreadyEnrolled.Code},
		{name: "declarative user", refusal: clientRefusal(authnprovidercm.ErrorCodeCredentialsReadOnly),
			wantErr: user.ErrorCannotModifyDeclarativeResource.Code},
		{name: "unknown client error", refusal: clientRefusal(authnprovidercm.ErrorCodeInvalidRequest),
			wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.noHold()
			s.enrollment(&totp.Enrollment{})
			s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
				mock.Anything, mock.Anything).Return(nil, tc.refusal).Once()

			got, svcErr := s.service.StartEnrollment(selfContext(time.Minute), testUserID)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestStartEnrollment_UnexpectedResult() {
	s.noHold()
	s.enrollment(&totp.Enrollment{})
	s.authnProvider.On("InitiateEnrollment", mock.Anything, authnprovidercm.CredentialTypeTOTP,
		mock.Anything, mock.Anything).Return("not setup data", (*tidcommon.ServiceError)(nil)).Once()

	got, svcErr := s.service.StartEnrollment(selfContext(time.Minute), testUserID)

	s.Nil(got)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// enrollResult has the manager's Enroll for the user's setup return svcErr.
func (s *SelfTOTPServiceTestSuite) enrollResult(svcErr *tidcommon.ServiceError) {
	s.authnProvider.On("Enroll", mock.Anything, map[string]interface{}(nil), map[string]interface{}{
		authnprovidercm.CredentialTypeTOTP: &totp.EnrollmentFinishRequest{
			EntityID: testUserID, SessionToken: "session-1", Code: "492039",
		},
	}, (*providers.RequestedAttributes)(nil), (*providers.AuthnMetadata)(nil), providers.AuthUser{}).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil), svcErr).Once()
}

var selfTOTPFinishRequest = TOTPEnrollmentFinishRequest{SessionToken: "session-1", Code: "492039"}

func (s *SelfTOTPServiceTestSuite) TestFinishEnrollment() {
	s.enrollResult(nil)
	s.enrollment(&totp.Enrollment{Enrolled: true, EnrolledAt: time.Date(2026, 11, 26, 10, 42, 7, 0, time.UTC)})

	got, svcErr := s.service.FinishEnrollment(selfContext(0), testUserID, selfTOTPFinishRequest)

	s.Nil(svcErr)
	s.Equal(&TOTPEnrollmentResponse{Enrolled: true, EnrolledAt: "2026-11-26T10:42:07Z"}, got)
}

// The app is stored before the read fails, so the response still reports it.
func (s *SelfTOTPServiceTestSuite) TestFinishEnrollment_ReadAfterStoreFails() {
	s.enrollResult(nil)
	s.totpService.On("GetEnrollment", mock.Anything, testUserID).
		Return((*totp.Enrollment)(nil), &tidcommon.InternalServerError).Once()

	got, svcErr := s.service.FinishEnrollment(selfContext(0), testUserID, selfTOTPFinishRequest)

	s.Nil(svcErr)
	s.Equal(&TOTPEnrollmentResponse{Enrolled: true}, got)
}

func (s *SelfTOTPServiceTestSuite) TestFinishEnrollment_IncompleteRequest() {
	tests := []struct {
		name    string
		request TOTPEnrollmentFinishRequest
	}{
		{name: "no session token", request: TOTPEnrollmentFinishRequest{Code: "492039"}},
		{name: "no code", request: TOTPEnrollmentFinishRequest{SessionToken: "session-1"}},
		{name: "blank code", request: TOTPEnrollmentFinishRequest{SessionToken: "session-1", Code: "  "}},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()

			got, svcErr := s.service.FinishEnrollment(selfContext(0), testUserID, tc.request)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(user.ErrorInvalidRequestFormat.Code, svcErr.Code)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestFinishEnrollment_Refused() {
	tests := []struct {
		name      string
		refusal   *tidcommon.ServiceError
		reread    *totp.Enrollment
		readErr   *tidcommon.ServiceError
		resumeErr *tidcommon.ServiceError
		resumes   bool
		wantErr   string
	}{
		// The manager reports a wrong code, an ended setup and an app set up meanwhile alike.
		{name: "wrong code", refusal: &authnprovidermgr.ErrorEnrollmentFailed, reread: &totp.Enrollment{},
			resumes: true, wantErr: user.ErrorInvalidTOTPCode.Code},
		{name: "setup ended after a wrong code", refusal: &authnprovidermgr.ErrorEnrollmentFailed,
			reread: &totp.Enrollment{}, resumes: true, resumeErr: &totp.ErrorInvalidEnrollmentSession,
			wantErr: user.ErrorInvalidTOTPEnrollmentSession.Code},
		{name: "setup unreadable", refusal: &authnprovidermgr.ErrorEnrollmentFailed,
			reread: &totp.Enrollment{}, resumes: true, resumeErr: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
		{name: "app set up meanwhile, refused as failed", refusal: &authnprovidermgr.ErrorEnrollmentFailed,
			reread: &totp.Enrollment{Enrolled: true}, wantErr: user.ErrorTOTPAlreadyEnrolled.Code},
		{name: "enrollment unreadable after a failure", refusal: &authnprovidermgr.ErrorEnrollmentFailed,
			readErr: &tidcommon.InternalServerError, wantErr: tidcommon.InternalServerError.Code},
		{name: "suspended", refusal: &authnprovidermgr.ErrorAccountSuspended,
			wantErr: authncommon.ErrorAccountSuspended.Code},
		{name: "user not found", refusal: &authnprovidermgr.ErrorUserNotFound, wantErr: user.ErrorUserNotFound.Code},
		// Another setup finished first (AC6.5): the user has an app now.
		{name: "app set up meanwhile", refusal: &authnprovidermgr.ErrorInvalidRequest,
			reread: &totp.Enrollment{Enrolled: true}, wantErr: user.ErrorTOTPAlreadyEnrolled.Code},
		// The setup ended, or is another user's (AC6.4): the user has no app.
		{name: "setup ended", refusal: &authnprovidermgr.ErrorInvalidRequest, reread: &totp.Enrollment{},
			wantErr: user.ErrorInvalidTOTPEnrollmentSession.Code},
		{name: "enrollment unreadable", refusal: &authnprovidermgr.ErrorInvalidRequest,
			readErr: &tidcommon.InternalServerError, wantErr: tidcommon.InternalServerError.Code},
		{name: "server error", refusal: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
		{name: "unknown client error", refusal: &tidcommon.ServiceError{Type: tidcommon.ClientErrorType,
			Code: "AUTHN-MGR-9999"}, wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.enrollResult(tc.refusal)
			if tc.reread != nil || tc.readErr != nil {
				s.totpService.On("GetEnrollment", mock.Anything, testUserID).
					Return(tc.reread, tc.readErr).Once()
			}
			if tc.resumes {
				s.totpService.On("ResumeEnrollment", mock.Anything, &totp.EnrollmentResumeRequest{
					EntityID: testUserID, SessionToken: "session-1",
				}).Return(&totp.EnrollmentStartData{}, tc.resumeErr).Once()
			}

			got, svcErr := s.service.FinishEnrollment(selfContext(0), testUserID, selfTOTPFinishRequest)

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
		})
	}
}

// Removing succeeds whether or not an app was set up: a user with none has nothing to remove.
func (s *SelfTOTPServiceTestSuite) TestRemoveEnrollment() {
	tests := []struct {
		name    string
		removed bool
	}{
		{name: "app set up", removed: true},
		{name: "no app set up"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.userService.On("RemoveUserSystemCredential", mock.Anything, testUserID, user.CredentialTypeTOTP).
				Return(tc.removed, (*tidcommon.ServiceError)(nil)).Once()

			svcErr := s.service.RemoveEnrollment(selfContext(time.Minute), testUserID)

			s.Nil(svcErr)
		})
	}
}

func (s *SelfTOTPServiceTestSuite) TestRemoveEnrollment_SignInTooOld() {
	svcErr := s.service.RemoveEnrollment(selfContext((selfTOTPTestMaxAge+60)*time.Second), testUserID)

	s.Require().NotNil(svcErr)
	s.Equal(apierror.ErrRecentAuthenticationRequired.Code, svcErr.Code)
}

func (s *SelfTOTPServiceTestSuite) TestRemoveEnrollment_Refused() {
	tests := []struct {
		name      string
		removed   bool
		removeErr *tidcommon.ServiceError
		wantErr   string
	}{
		{name: "declarative user", removeErr: &user.ErrorCannotModifyDeclarativeResource,
			wantErr: user.ErrorCannotModifyDeclarativeResource.Code},
		{name: "server error", removeErr: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.userService.On("RemoveUserSystemCredential", mock.Anything, testUserID, user.CredentialTypeTOTP).
				Return(tc.removed, tc.removeErr).Once()

			svcErr := s.service.RemoveEnrollment(selfContext(time.Minute), testUserID)

			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
		})
	}
}
