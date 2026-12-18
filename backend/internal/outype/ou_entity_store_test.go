// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package outype

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
)

const (
	testOUTypeHandle = "partner"
	testProjectID    = "8f3c2a10-6f0e-4c2b-9a51-2f7d1b3c4e5a"
)

var testAttributes = json.RawMessage(`{"registrationNo":"REG-1"}`)

type OUEntityStoreTestSuite struct {
	suite.Suite
	entities    *entitymock.EntityServiceInterfaceMock
	entityTypes *entitytypemock.EntityTypeServiceInterfaceMock
	store       *ouEntityStore
}

func TestOUEntityStoreTestSuite(t *testing.T) {
	suite.Run(t, new(OUEntityStoreTestSuite))
}

func (s *OUEntityStoreTestSuite) SetupTest() {
	s.entities = entitymock.NewEntityServiceInterfaceMock(s.T())
	s.entityTypes = entitytypemock.NewEntityTypeServiceInterfaceMock(s.T())
	s.store = newOUEntityStore(s.entities, s.entityTypes)
}

func (s *OUEntityStoreTestSuite) expectSchemaCheck(valid bool, svcErr *tidcommon.ServiceError) {
	s.entityTypes.On("ValidateEntity", mock.Anything, entitytype.TypeCategoryOU, testOUTypeHandle,
		testAttributes, false).Return(valid, svcErr).Once()
}

func (s *OUEntityStoreTestSuite) TestValidateOUEntity_Valid() {
	s.expectSchemaCheck(true, nil)

	s.Nil(s.store.ValidateOUEntity(context.Background(), testOUTypeHandle, testAttributes))
}

func (s *OUEntityStoreTestSuite) TestValidateOUEntity_SchemaErrors() {
	cases := []struct {
		name   string
		valid  bool
		svcErr *tidcommon.ServiceError
		want   *tidcommon.ServiceError
	}{
		{"unknown type", false, &entitytype.ErrorEntityTypeNotFound, &ou.ErrorInvalidOUType},
		{"attributes do not match", false, nil, &ou.ErrorInvalidOUAttributes},
		{"server error", false, &tidcommon.InternalServerError, &tidcommon.InternalServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.expectSchemaCheck(tc.valid, tc.svcErr)

			s.Equal(tc.want, s.store.ValidateOUEntity(context.Background(), testOUTypeHandle, testAttributes))
		})
	}
}

func (s *OUEntityStoreTestSuite) TestGetOUTypeOwner() {
	cases := []struct {
		name      string
		ouType    *entitytype.EntityType
		svcErr    *tidcommon.ServiceError
		wantOwner string
		wantErr   *tidcommon.ServiceError
	}{
		{"owner", &entitytype.EntityType{OUID: testOUID}, nil, testOUID, nil},
		{"unknown type", nil, &entitytype.ErrorEntityTypeNotFound, "", &ou.ErrorInvalidOUType},
		{"server error", nil, &tidcommon.InternalServerError, "", &tidcommon.InternalServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.entityTypes.On("GetEntityTypeSchema", mock.Anything, entitytype.TypeCategoryOU, testOUTypeHandle).
				Return(tc.ouType, tc.svcErr).Once()

			owner, err := s.store.GetOUTypeOwner(context.Background(), testOUTypeHandle)

			s.Equal(tc.wantOwner, owner)
			s.Equal(tc.wantErr, err)
		})
	}
}

func (s *OUEntityStoreTestSuite) TestCreateOUEntity_CreatesTheEntityOfTheUnit() {
	s.entities.On("CreateEntity", mock.Anything, &providers.Entity{
		ID:         testOUID,
		Category:   providers.EntityCategoryOU,
		Type:       testOUTypeHandle,
		OUID:       testOUID,
		ProjectID:  testProjectID,
		Attributes: testAttributes,
	}, json.RawMessage(nil), (*providers.LinkedAccount)(nil)).Return(&providers.Entity{ID: testOUID}, nil).Once()

	s.Nil(s.store.CreateOUEntity(context.Background(), testOUID, testProjectID, testOUTypeHandle, testAttributes))
}

func (s *OUEntityStoreTestSuite) TestCreateOUEntity_MapsEntityErrors() {
	cases := []struct {
		name string
		err  error
		want *tidcommon.ServiceError
	}{
		{"schema", entity.ErrSchemaValidationFailed, &ou.ErrorInvalidOUAttributes},
		{"conflict", entity.ErrAttributeConflict, &ou.ErrorOUAttributeConflict},
		{"server", errors.New("db down"), &tidcommon.InternalServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.entities.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, tc.err).Once()

			s.Equal(tc.want,
				s.store.CreateOUEntity(context.Background(), testOUID, testProjectID, testOUTypeHandle, testAttributes))
		})
	}
}

func (s *OUEntityStoreTestSuite) TestGetOUEntity_ReturnsTypeAndAttributes() {
	s.entities.On("GetEntity", mock.Anything, testOUID).
		Return(&providers.Entity{
			ID: testOUID, Category: providers.EntityCategoryOU, Type: testOUTypeHandle, Attributes: testAttributes,
		}, nil).Once()

	ouType, attributes, svcErr := s.store.GetOUEntity(context.Background(), testOUID)

	s.Nil(svcErr)
	s.Equal(testOUTypeHandle, ouType)
	s.Equal(testAttributes, attributes)
}

func (s *OUEntityStoreTestSuite) TestGetOUEntity_UnitWithoutType() {
	s.entities.On("GetEntity", mock.Anything, testOUID).Return(nil, entity.ErrEntityNotFound).Once()

	ouType, attributes, svcErr := s.store.GetOUEntity(context.Background(), testOUID)

	s.Nil(svcErr)
	s.Empty(ouType)
	s.Nil(attributes)
}

func (s *OUEntityStoreTestSuite) TestGetOUEntity_IgnoresEntityOfAnotherCategory() {
	s.entities.On("GetEntity", mock.Anything, testOUID).Return(&providers.Entity{
		ID: testOUID, Category: providers.EntityCategoryUser, Type: "customer", Attributes: testAttributes,
	}, nil).Once()

	ouType, attributes, svcErr := s.store.GetOUEntity(context.Background(), testOUID)

	s.Nil(svcErr)
	s.Empty(ouType)
	s.Nil(attributes)
}

func (s *OUEntityStoreTestSuite) TestGetOUEntity_ServerError() {
	s.entities.On("GetEntity", mock.Anything, testOUID).Return(nil, errors.New("db down")).Once()

	_, _, svcErr := s.store.GetOUEntity(context.Background(), testOUID)

	s.Equal(&tidcommon.InternalServerError, svcErr)
}

func (s *OUEntityStoreTestSuite) TestUpdateOUEntity_ReplacesTypeAndAttributesOnly() {
	systemAttributes := json.RawMessage(`{"kept":true}`)
	s.entities.On("GetEntity", mock.Anything, testOUID).Return(&providers.Entity{
		ID: testOUID, Category: providers.EntityCategoryOU, Type: "old", OUID: testOUID, ProjectID: testProjectID,
		Attributes: json.RawMessage(`{"old":1}`), SystemAttributes: systemAttributes,
	}, nil).Once()
	s.entities.On("UpdateEntity", mock.Anything, testOUID, &providers.Entity{
		ID: testOUID, Category: providers.EntityCategoryOU, Type: testOUTypeHandle, OUID: testOUID,
		ProjectID: testProjectID, Attributes: testAttributes, SystemAttributes: systemAttributes,
	}).Return(&providers.Entity{ID: testOUID}, nil).Once()

	s.Nil(s.store.UpdateOUEntity(context.Background(), testOUID, testOUTypeHandle, testAttributes))
}

func (s *OUEntityStoreTestSuite) TestUpdateOUEntity_UnitWithoutType() {
	s.entities.On("GetEntity", mock.Anything, testOUID).Return(nil, entity.ErrEntityNotFound).Once()

	s.Equal(&ou.ErrorOrganizationUnitNotFound,
		s.store.UpdateOUEntity(context.Background(), testOUID, testOUTypeHandle, testAttributes))
}

func (s *OUEntityStoreTestSuite) TestUpdateOUEntity_IgnoresEntityOfAnotherCategory() {
	s.entities.On("GetEntity", mock.Anything, testOUID).
		Return(&providers.Entity{ID: testOUID, Category: providers.EntityCategoryUser}, nil).Once()

	s.Equal(&ou.ErrorOrganizationUnitNotFound,
		s.store.UpdateOUEntity(context.Background(), testOUID, testOUTypeHandle, testAttributes))
	s.entities.AssertNotCalled(s.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
}

func (s *OUEntityStoreTestSuite) TestUpdateOUEntity_ValueInUse() {
	s.entities.On("GetEntity", mock.Anything, testOUID).
		Return(&providers.Entity{ID: testOUID, Category: providers.EntityCategoryOU}, nil).Once()
	s.entities.On("UpdateEntity", mock.Anything, testOUID, mock.Anything).
		Return(nil, entity.ErrAttributeConflict).Once()

	s.Equal(&ou.ErrorOUAttributeConflict,
		s.store.UpdateOUEntity(context.Background(), testOUID, testOUTypeHandle, testAttributes))
}

func (s *OUEntityStoreTestSuite) TestUpdateOUEntity_ServerErrors() {
	cases := []struct {
		name      string
		getErr    error
		updateErr error
	}{
		{"read fails", errors.New("db down"), nil},
		{"write fails", nil, errors.New("db down")},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			if tc.getErr != nil {
				s.entities.On("GetEntity", mock.Anything, testOUID).Return(nil, tc.getErr).Once()
			} else {
				s.entities.On("GetEntity", mock.Anything, testOUID).
					Return(&providers.Entity{ID: testOUID, Category: providers.EntityCategoryOU}, nil).Once()
				s.entities.On("UpdateEntity", mock.Anything, testOUID, mock.Anything).
					Return(nil, tc.updateErr).Once()
			}

			s.Equal(&tidcommon.InternalServerError,
				s.store.UpdateOUEntity(context.Background(), testOUID, testOUTypeHandle, testAttributes))
			if tc.getErr != nil {
				s.entities.AssertNotCalled(s.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func (s *OUEntityStoreTestSuite) TestDeleteOUEntity() {
	ouEntity := &providers.Entity{ID: testOUID, Category: providers.EntityCategoryOU}
	cases := []struct {
		name      string
		found     *providers.Entity
		getErr    error
		deleteErr error
		want      *tidcommon.ServiceError
	}{
		{name: "deleted", found: ouEntity},
		{name: "unit without type", getErr: entity.ErrEntityNotFound},
		{name: "entity of another category is kept",
			found: &providers.Entity{ID: testOUID, Category: providers.EntityCategoryUser}},
		{name: "read fails", getErr: errors.New("db down"), want: &tidcommon.InternalServerError},
		{name: "already deleted", found: ouEntity, deleteErr: entity.ErrEntityNotFound},
		{name: "delete fails", found: ouEntity, deleteErr: errors.New("db down"),
			want: &tidcommon.InternalServerError},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.entities.On("GetEntity", mock.Anything, testOUID).Return(tc.found, tc.getErr).Once()
			deletes := tc.found != nil && tc.found.Category == providers.EntityCategoryOU
			if deletes {
				s.entities.On("DeleteEntity", mock.Anything, testOUID).Return(tc.deleteErr).Once()
			}

			s.Equal(tc.want, s.store.DeleteOUEntity(context.Background(), testOUID))
			if !deletes {
				s.entities.AssertNotCalled(s.T(), "DeleteEntity", mock.Anything, mock.Anything)
			}
		})
	}
}
