// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	entitypkg "github.com/thunder-id/thunderid/internal/entity"
	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const testRevocationOtherOU = "22222222-2222-2222-2222-222222222222"

// ServiceRevocationTestSuite checks whether a caller may revoke a user's tokens and sessions.
type ServiceRevocationTestSuite struct {
	suite.Suite
	entities *entitymock.EntityServiceInterfaceMock
	authz    *sysauthzmock.SystemAuthorizationServiceInterfaceMock
	sharing  *sharingmock.SharingServiceInterfaceMock
	service  *userService
}

func TestServiceRevocationTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceRevocationTestSuite))
}

func (s *ServiceRevocationTestSuite) SetupTest() {
	s.reset()
}

func (s *ServiceRevocationTestSuite) SetupSubTest() {
	s.reset()
}

func (s *ServiceRevocationTestSuite) reset() {
	s.entities = entitymock.NewEntityServiceInterfaceMock(s.T())
	s.authz = sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())
	s.sharing = sharingmock.NewSharingServiceInterfaceMock(s.T())
	s.service = &userService{entityService: s.entities, authzService: s.authz, sharingService: s.sharing,
		logger: log.GetLogger()}
}

// controlled makes svcTestUserID1 a user of testOrgID whom the caller may update and control.
func (s *ServiceRevocationTestSuite) controlled() {
	s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).Return(&providers.Entity{
		Category: providers.EntityCategoryUser, ID: svcTestUserID1, OUID: testOrgID, Type: testUserType,
	}, nil).Once()
	s.authz.On("IsActionAllowed", mock.Anything, security.ActionUpdateUser, mock.Anything).
		Return(true, (*tidcommon.ServiceError)(nil)).Once()
	s.authz.On("CanControlEntity", mock.Anything, svcTestUserID1).Return(nil).Once()
}

// caller makes the entity layer hold the administrator as an entity of category in ouID.
func (s *ServiceRevocationTestSuite) caller(category providers.EntityCategory, ouID string) {
	s.entities.On("GetEntityProfile", mock.Anything, svcTestAdminID).Return(&providers.Entity{
		Category: category, ID: svcTestAdminID, OUID: ouID,
	}, nil).Once()
}

// recorded is the context of a continuation the flow engine rebuilt for the administrator, recorded in testOrgID.
func recorded() context.Context {
	return security.WithRecordedCaller(context.Background(), svcTestAdminID, testOrgID, nil)
}

// A caller who may update and control the user may revoke, even when the user's record can't be edited.
func (s *ServiceRevocationTestSuite) TestAllowsACallerWhoMayUpdateAndControlTheUser() {
	s.controlled()

	s.Nil(s.service.ValidateUserRevocation(adminContext(), svcTestUserID1))
}

func (s *ServiceRevocationTestSuite) TestRefusesWhatTheCallerMayNotDo() {
	s.Run("unknown user", func() {
		s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).
			Return(nil, entitypkg.ErrEntityNotFound).Once()

		s.Equal(&ErrorUserNotFound, s.service.ValidateUserRevocation(adminContext(), svcTestUserID1))
	})
	s.Run("not a user", func() {
		s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).Return(&providers.Entity{
			Category: providers.EntityCategoryAgent, ID: svcTestUserID1, OUID: testOrgID}, nil).Once()

		s.Equal(&ErrorUserNotFound, s.service.ValidateUserRevocation(adminContext(), svcTestUserID1))
	})
	s.Run("may not update", func() {
		s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).Return(&providers.Entity{
			Category: providers.EntityCategoryUser, ID: svcTestUserID1, OUID: testOrgID}, nil).Once()
		s.authz.On("IsActionAllowed", mock.Anything, security.ActionUpdateUser, mock.Anything).
			Return(false, (*tidcommon.ServiceError)(nil)).Once()
		s.authz.On("GetBoundary", mock.Anything).
			Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment}).Once()

		s.NotNil(s.service.ValidateUserRevocation(adminContext(), svcTestUserID1))
	})
	s.Run("may not control", func() {
		s.entities.On("GetEntityProfile", mock.Anything, svcTestUserID1).Return(&providers.Entity{
			Category: providers.EntityCategoryUser, ID: svcTestUserID1, OUID: testOrgID}, nil).Once()
		s.authz.On("IsActionAllowed", mock.Anything, security.ActionUpdateUser, mock.Anything).
			Return(true, (*tidcommon.ServiceError)(nil)).Once()
		s.authz.On("CanControlEntity", mock.Anything, svcTestUserID1).Return(&tidcommon.ErrorUnauthorized).Once()

		s.Equal(&tidcommon.ErrorUnauthorized, s.service.ValidateUserRevocation(adminContext(), svcTestUserID1))
	})
}

// A rebuilt caller still in its recorded unit, or shared into it, may revoke.
func (s *ServiceRevocationTestSuite) TestAllowsARecordedCallerStillInItsUnit() {
	s.Run("owned by the unit", func() {
		s.controlled()
		s.caller(providers.EntityCategoryUser, testOrgID)

		s.Nil(s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
	s.Run("shared into the unit", func() {
		s.controlled()
		s.caller(providers.EntityCategoryUser, testRevocationOtherOU)
		s.sharing.On("IsVisible", mock.Anything, UserSharingType, svcTestAdminID, testOrgID).
			Return(true, (*tidcommon.ServiceError)(nil)).Once()

		s.Nil(s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
	s.Run("recorded with no unit", func() {
		s.controlled()

		s.Nil(s.service.ValidateUserRevocation(
			security.WithRecordedCaller(context.Background(), svcTestAdminID, "", nil), svcTestUserID1))
	})
}

// The engine refreshes a rebuilt caller's permissions but not its unit, so a caller that left it is refused.
func (s *ServiceRevocationTestSuite) TestRefusesARecordedCallerThatLeftItsUnit() {
	s.Run("moved and not shared", func() {
		s.controlled()
		s.caller(providers.EntityCategoryUser, testRevocationOtherOU)
		s.sharing.On("IsVisible", mock.Anything, UserSharingType, svcTestAdminID, testOrgID).
			Return(false, (*tidcommon.ServiceError)(nil)).Once()

		s.Equal(&tidcommon.ErrorUnauthorized, s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
	s.Run("moved and not a user", func() {
		s.controlled()
		s.caller(providers.EntityCategoryAgent, testRevocationOtherOU)

		s.Equal(&tidcommon.ErrorUnauthorized, s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
	s.Run("deleted", func() {
		s.controlled()
		s.entities.On("GetEntityProfile", mock.Anything, svcTestAdminID).
			Return(nil, entitypkg.ErrEntityNotFound).Once()

		s.Equal(&tidcommon.ErrorUnauthorized, s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
	s.Run("recorded unit deleted", func() {
		s.controlled()
		s.caller(providers.EntityCategoryUser, testRevocationOtherOU)
		s.sharing.On("IsVisible", mock.Anything, UserSharingType, svcTestAdminID, testOrgID).
			Return(false, &oupkg.ErrorOrganizationUnitNotFound).Once()

		s.Equal(&tidcommon.ErrorUnauthorized, s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
}

func (s *ServiceRevocationTestSuite) TestALookupFailureIsAServerError() {
	s.Run("caller lookup", func() {
		s.controlled()
		s.entities.On("GetEntityProfile", mock.Anything, svcTestAdminID).
			Return(nil, errors.New("store down")).Once()

		s.Equal(tidcommon.ServerErrorType, s.service.ValidateUserRevocation(recorded(), svcTestUserID1).Type)
	})
	s.Run("sharing lookup", func() {
		s.controlled()
		s.caller(providers.EntityCategoryUser, testRevocationOtherOU)
		s.sharing.On("IsVisible", mock.Anything, UserSharingType, svcTestAdminID, testOrgID).
			Return(false, &tidcommon.InternalServerError).Once()

		s.Equal(&tidcommon.InternalServerError, s.service.ValidateUserRevocation(recorded(), svcTestUserID1))
	})
}
