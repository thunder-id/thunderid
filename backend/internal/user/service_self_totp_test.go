// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
	"github.com/thunder-id/thunderid/tests/mocks/managedresourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

type ServiceSelfTOTPTestSuite struct {
	suite.Suite
	entities   *entitymock.EntityServiceInterfaceMock
	authz      *sysauthzmock.SystemAuthorizationServiceInterfaceMock
	governance *identitygovernancemock.IdentityGovernanceServiceInterfaceMock
	managed    *managedresourcemock.StoreInterfaceMock
	service    *userService
	published  func() []publishedUserEvent
}

func TestServiceSelfTOTPTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceSelfTOTPTestSuite))
}

func (s *ServiceSelfTOTPTestSuite) SetupTest() {
	s.reset()
}

func (s *ServiceSelfTOTPTestSuite) SetupSubTest() {
	s.reset()
}

func (s *ServiceSelfTOTPTestSuite) reset() {
	withSelfServiceMaxAge(s.T(), 600)
	s.entities = entitymock.NewEntityServiceInterfaceMock(s.T())
	s.authz = sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())
	s.governance = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(s.T())
	s.managed = managedresourcemock.NewStoreInterfaceMock(s.T())
	bus, published := newRecordingBus(s.T())
	s.published = published
	s.service = &userService{entityService: s.entities, authzService: s.authz, governance: s.governance,
		managed: s.managed, bus: bus, logger: log.GetLogger()}
}

// writable lets the signed-in user change their own credentials.
func (s *ServiceSelfTOTPTestSuite) writable() {
	s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).Return(&providers.Entity{
		Category: providers.EntityCategoryUser, ID: svcTestUserID1, OUID: testOrgID, Type: testUserType,
	}, nil).Once()
	s.authz.On("IsActionAllowed", mock.Anything, security.ActionUpdateUser, mock.Anything).
		Return(true, (*tidcommon.ServiceError)(nil)).Once()
	s.authz.On("CanControlEntity", mock.Anything, svcTestUserID1).Return(nil).Once()
	s.entities.On("IsEntityDeclarative", mock.Anything, svcTestUserID1).Return(false, nil).Once()
	s.managed.EXPECT().IsManaged(mock.Anything, svcTestUserID1, managedresource.TypeUser).Return(false, nil).Once()
}

// readOnly makes the signed-in user declared in a resource file, or deployed by a control plane.
func (s *ServiceSelfTOTPTestSuite) readOnly(declarative bool) {
	s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).Return(&providers.Entity{
		Category: providers.EntityCategoryUser, ID: svcTestUserID1, OUID: testOrgID, Type: testUserType,
	}, nil).Once()
	s.authz.On("IsActionAllowed", mock.Anything, security.ActionUpdateUser, mock.Anything).
		Return(true, (*tidcommon.ServiceError)(nil)).Once()
	s.authz.On("CanControlEntity", mock.Anything, svcTestUserID1).Return(nil).Once()
	s.entities.On("IsEntityDeclarative", mock.Anything, svcTestUserID1).Return(declarative, nil).Once()
	if !declarative {
		s.managed.EXPECT().IsManaged(mock.Anything, svcTestUserID1, managedresource.TypeUser).Return(true, nil).Once()
	}
}

func (s *ServiceSelfTOTPTestSuite) TestGetSelfTOTPEnrollment() {
	s.Run("enrolled", func() {
		s.entities.On("GetTOTPEnrollment", mock.Anything, svcTestUserID1).Return(&entity.TOTPEnrollment{
			Enrolled: true, EnrolledAt: time.Date(2026, 11, 26, 16, 12, 7, 0, time.FixedZone("IST", 19800)),
		}, nil).Once()
		got, svcErr := s.service.GetSelfTOTPEnrollment(selfContext(time.Hour))
		s.Require().Nil(svcErr)
		s.Equal(&SelfTOTPEnrollment{Enrolled: true, EnrolledAt: "2026-11-26T10:42:07Z"}, got)
	})
	s.Run("not enrolled", func() {
		s.entities.On("GetTOTPEnrollment", mock.Anything, svcTestUserID1).Return(&entity.TOTPEnrollment{}, nil).Once()
		got, svcErr := s.service.GetSelfTOTPEnrollment(selfContext(time.Hour))
		s.Require().Nil(svcErr)
		s.Equal(&SelfTOTPEnrollment{}, got)
	})
	s.Run("user no longer exists", func() {
		s.entities.On("GetTOTPEnrollment", mock.Anything, svcTestUserID1).Return(nil, entity.ErrEntityNotFound).Once()
		_, svcErr := s.service.GetSelfTOTPEnrollment(selfContext(time.Hour))
		s.Equal(&ErrorUserNotFound, svcErr)
	})
	s.Run("read failure", func() {
		s.entities.On("GetTOTPEnrollment", mock.Anything, svcTestUserID1).
			Return(nil, errors.New("store unavailable")).Once()
		_, svcErr := s.service.GetSelfTOTPEnrollment(selfContext(time.Hour))
		s.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

func (s *ServiceSelfTOTPTestSuite) TestStartSelfTOTPEnrollment() {
	s.writable()
	s.entities.On("StartTOTPEnrollment", mock.Anything, svcTestUserID1).Return(&entity.TOTPEnrollmentStart{
		URI: "otpauth://totp/Acme:alice?secret=JBSWY3DP", Secret: "JBSWY3DP", ExpiresIn: 300,
	}, nil).Once()

	got, svcErr := s.service.StartSelfTOTPEnrollment(selfContext(time.Minute))

	s.Require().Nil(svcErr)
	s.Equal(&SelfTOTPEnrollmentStart{OTPAuthURI: "otpauth://totp/Acme:alice?secret=JBSWY3DP", Secret: "JBSWY3DP",
		ExpiresIn: 300}, got)
}

func (s *ServiceSelfTOTPTestSuite) TestStartSelfTOTPEnrollment_Refused() {
	cases := []struct {
		name     string
		authAgo  time.Duration
		arrange  func()
		startErr error
		wantErr  string
	}{
		{name: "sign-in too old", authAgo: time.Hour, arrange: func() {},
			wantErr: apierror.ErrRecentAuthenticationRequired.Code},
		{name: "declarative user", arrange: func() { s.readOnly(true) },
			wantErr: ErrorCannotModifyDeclarativeResource.Code},
		// An app set up for a user a control plane deployed could never be removed here, so none is set up.
		{name: "user a control plane deployed", arrange: func() { s.readOnly(false) },
			wantErr: ErrorManagedUser.Code},
		{name: "already set up", arrange: s.writable, startErr: entity.ErrTOTPAlreadyEnrolled,
			wantErr: ErrorTOTPAlreadyEnrolled.Code},
		{name: "suspended", arrange: s.writable, startErr: entity.ErrEntitySuspended,
			wantErr: ErrorUserSuspended.Code},
		{name: "lifespan ended", arrange: s.writable, startErr: entity.ErrEntityExpired,
			wantErr: ErrorUserExpired.Code},
		{name: "server failure", arrange: s.writable, startErr: errors.New("store unavailable"),
			wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			tc.arrange()
			if tc.startErr != nil {
				s.entities.On("StartTOTPEnrollment", mock.Anything, svcTestUserID1).Return(nil, tc.startErr).Once()
			}

			got, svcErr := s.service.StartSelfTOTPEnrollment(selfContext(tc.authAgo))

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
			if tc.startErr == nil {
				s.entities.AssertNotCalled(s.T(), "StartTOTPEnrollment", mock.Anything, mock.Anything)
			}
		})
	}
}

// requireEnrollEvent checks that the attempt published one enrollment event with the outcome.
func (s *ServiceSelfTOTPTestSuite) requireEnrollEvent(outcome audit.Outcome) {
	events := s.published()
	s.Require().Len(events, 1)
	s.Equal(audit.EventUserCredentialEnroll, events[0].name)
	s.Equal(audit.Ref{Type: audit.TargetTypeUser, ID: svcTestUserID1}, events[0].payload.Target())
	s.Equal(outcome, events[0].payload.Outcome())
	s.Equal(map[string]string{audit.DetailCredentialType: "totp"}, events[0].payload.Details())
}

// Finishing needs no recent sign-in: only a setup the user started with one is finished.
func (s *ServiceSelfTOTPTestSuite) TestFinishSelfTOTPEnrollment() {
	s.writable()
	s.entities.On("FinishTOTPEnrollment", mock.Anything, svcTestUserID1, "492039").Return(nil).Once()
	s.entities.On("GetTOTPEnrollment", mock.Anything, svcTestUserID1).Return(&entity.TOTPEnrollment{
		Enrolled: true, EnrolledAt: time.Date(2026, 11, 26, 10, 42, 7, 0, time.UTC),
	}, nil).Once()

	got, svcErr := s.service.FinishSelfTOTPEnrollment(selfContext(time.Hour),
		SelfTOTPEnrollmentFinishRequest{Code: "492039"})

	s.Require().Nil(svcErr)
	s.Equal(&SelfTOTPEnrollment{Enrolled: true, EnrolledAt: "2026-11-26T10:42:07Z"}, got)
	s.requireEnrollEvent(audit.OutcomeSucceeded)
}

// The app is stored before the read fails, so the response still reports it.
func (s *ServiceSelfTOTPTestSuite) TestFinishSelfTOTPEnrollment_ReadAfterStoreFails() {
	s.writable()
	s.entities.On("FinishTOTPEnrollment", mock.Anything, svcTestUserID1, "492039").Return(nil).Once()
	s.entities.On("GetTOTPEnrollment", mock.Anything, svcTestUserID1).
		Return(nil, errors.New("store unavailable")).Once()

	got, svcErr := s.service.FinishSelfTOTPEnrollment(selfContext(time.Hour),
		SelfTOTPEnrollmentFinishRequest{Code: "492039"})

	s.Require().Nil(svcErr)
	s.Equal(&SelfTOTPEnrollment{Enrolled: true}, got)
	s.requireEnrollEvent(audit.OutcomeSucceeded)
}

// Every refused finish is audited.
func (s *ServiceSelfTOTPTestSuite) TestFinishSelfTOTPEnrollment_Refused() {
	cases := []struct {
		name      string
		code      string
		arrange   func()
		finishErr error
		wantErr   string
		outcome   audit.Outcome
	}{
		{name: "no code", code: "  ", arrange: func() {}, wantErr: ErrorInvalidRequestFormat.Code,
			outcome: audit.OutcomeFailed("usr_1001")},
		{name: "declarative user", code: "492039", arrange: func() { s.readOnly(true) },
			wantErr: ErrorCannotModifyDeclarativeResource.Code, outcome: audit.OutcomeFailed("usr_1025")},
		{name: "wrong code", code: "000000", arrange: s.writable, finishErr: entity.ErrInvalidTOTPCode,
			wantErr: ErrorInvalidTOTPCode.Code, outcome: audit.OutcomeFailed("usr_1051")},
		{name: "setup ended", code: "492039", arrange: s.writable, finishErr: entity.ErrTOTPEnrollmentEnded,
			wantErr: ErrorInvalidTOTPEnrollmentSession.Code, outcome: audit.OutcomeFailed("usr_1052")},
		{name: "set up meanwhile", code: "492039", arrange: s.writable, finishErr: entity.ErrTOTPAlreadyEnrolled,
			wantErr: ErrorTOTPAlreadyEnrolled.Code, outcome: audit.OutcomeFailed("usr_1053")},
		{name: "suspended after the start", code: "492039", arrange: s.writable, finishErr: entity.ErrEntitySuspended,
			wantErr: ErrorUserSuspended.Code, outcome: audit.OutcomeDenied("account_suspended")},
		{name: "lifespan ended after the start", code: "492039", arrange: s.writable,
			finishErr: entity.ErrEntityExpired, wantErr: ErrorUserExpired.Code,
			outcome: audit.OutcomeFailed("usr_1055")},
		{name: "server failure", code: "492039", arrange: s.writable, finishErr: errors.New("store unavailable"),
			wantErr: tidcommon.InternalServerError.Code, outcome: audit.OutcomeFailed("sse_5000")},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			tc.arrange()
			if tc.finishErr != nil {
				s.entities.On("FinishTOTPEnrollment", mock.Anything, svcTestUserID1, tc.code).
					Return(tc.finishErr).Once()
			}

			got, svcErr := s.service.FinishSelfTOTPEnrollment(selfContext(time.Hour),
				SelfTOTPEnrollmentFinishRequest{Code: tc.code})

			s.Nil(got)
			s.Require().NotNil(svcErr)
			s.Equal(tc.wantErr, svcErr.Code)
			s.requireEnrollEvent(tc.outcome)
		})
	}
}

// requireInvalidateEvent checks that the removal published one invalidation event with the outcome, or none.
func (s *ServiceSelfTOTPTestSuite) requireInvalidateEvent(outcome *audit.Outcome) {
	events := s.published()
	if outcome == nil {
		s.Empty(events)
		return
	}
	s.Require().Len(events, 1)
	s.Equal(audit.EventUserCredentialInvalidate, events[0].name)
	s.Equal(*outcome, events[0].payload.Outcome())
	s.Equal(map[string]string{audit.DetailCredentialType: "totp"}, events[0].payload.Details())
}

// releasesLock expects the authenticator app's lock to be released as the server, which governance requires for a
// user governing themselves.
func (s *ServiceSelfTOTPTestSuite) releasesLock(releaseErr *tidcommon.ServiceError) {
	s.governance.On("ReleaseMethodLock", mock.MatchedBy(security.IsRuntimeContext), svcTestUserID1,
		providers.AuthenticationMethodTOTP).Return(releaseErr).Once()
}

// Removing the app releases its lock. With no app the lock is released all the same, so a retry after a failed
// release releases it; nothing is removed, so nothing is audited.
func (s *ServiceSelfTOTPTestSuite) TestRemoveSelfTOTPEnrollment() {
	for name, held := range map[string]bool{"app held": true, "no app": false} {
		s.Run(name, func() {
			s.writable()
			s.entities.On("RemoveSystemCredential", mock.Anything, svcTestUserID1, "totp").Return(held, nil).Once()
			s.entities.On("DiscardTOTPEnrollment", mock.Anything, svcTestUserID1).Once()
			s.releasesLock(nil)

			s.Nil(s.service.RemoveSelfTOTPEnrollment(selfContext(time.Minute)))

			if held {
				s.requireInvalidateEvent(new(audit.OutcomeSucceeded))
			} else {
				s.requireInvalidateEvent(nil)
			}
		})
	}
}

func (s *ServiceSelfTOTPTestSuite) TestRemoveSelfTOTPEnrollment_Refused() {
	s.Run("sign-in too old", func() {
		svcErr := s.service.RemoveSelfTOTPEnrollment(selfContext(time.Hour))
		s.Require().NotNil(svcErr)
		s.Equal(apierror.ErrRecentAuthenticationRequired.Code, svcErr.Code)
		s.requireInvalidateEvent(nil)
	})
	s.Run("user a control plane deployed", func() {
		s.readOnly(false)
		svcErr := s.service.RemoveSelfTOTPEnrollment(selfContext(time.Minute))
		s.Require().NotNil(svcErr)
		s.Equal(ErrorManagedUser.Code, svcErr.Code)
		s.requireInvalidateEvent(new(audit.OutcomeFailed("usr_1044")))
		s.entities.AssertNotCalled(s.T(), "DiscardTOTPEnrollment", mock.Anything, mock.Anything)
		s.governance.AssertNotCalled(s.T(), "ReleaseMethodLock", mock.Anything, mock.Anything, mock.Anything)
	})
	s.Run("declarative user", func() {
		s.readOnly(true)
		svcErr := s.service.RemoveSelfTOTPEnrollment(selfContext(time.Minute))
		s.Require().NotNil(svcErr)
		s.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
		s.requireInvalidateEvent(new(audit.OutcomeFailed("usr_1025")))
	})
	s.Run("removal fails", func() {
		s.writable()
		s.entities.On("RemoveSystemCredential", mock.Anything, svcTestUserID1, "totp").
			Return(false, errors.New("store unavailable")).Once()
		s.Equal(&tidcommon.InternalServerError, s.service.RemoveSelfTOTPEnrollment(selfContext(time.Minute)))
		s.requireInvalidateEvent(new(audit.OutcomeFailed("sse_5000")))
		s.entities.AssertNotCalled(s.T(), "DiscardTOTPEnrollment", mock.Anything, mock.Anything)
		s.governance.AssertNotCalled(s.T(), "ReleaseMethodLock", mock.Anything, mock.Anything, mock.Anything)
	})
	s.Run("lock release fails", func() {
		s.writable()
		s.entities.On("RemoveSystemCredential", mock.Anything, svcTestUserID1, "totp").Return(true, nil).Once()
		s.entities.On("DiscardTOTPEnrollment", mock.Anything, svcTestUserID1).Once()
		s.releasesLock(&tidcommon.InternalServerError)
		s.Equal(&tidcommon.InternalServerError, s.service.RemoveSelfTOTPEnrollment(selfContext(time.Minute)))
		s.requireInvalidateEvent(new(audit.OutcomeSucceeded))
	})
}

// Only a credential the server manages is removed this way; one the user's type declares has its own removal.
func (s *ServiceSelfTOTPTestSuite) TestRemoveUserSystemCredentialRefusesADeclaredCredential() {
	removed, svcErr := s.service.removeUserSystemCredential(selfContext(time.Minute), svcTestUserID1, "password")
	s.False(removed)
	s.Equal(&ErrorInvalidCredential, svcErr)
}
