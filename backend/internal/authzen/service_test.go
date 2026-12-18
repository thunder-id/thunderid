// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authzen

import (
	"context"
	"encoding/json"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/resource"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

const (
	testSubjectType       = "user"
	testSubjectID         = "user1"
	testResourceServerID  = "rs1"
	testBookingResourceID = "booking1"
	testBookingReadAction = "booking:read"
)

type ServiceTestSuite struct {
	suite.Suite
	authzMock          *authzmock.AuthorizationProviderMock
	entityProviderMock *entityprovidermock.EntityProviderInterfaceMock
	governanceMock     *identitygovernancemock.IdentityGovernanceServiceInterfaceMock
	resourceMock       *resourcemock.ResourceServiceInterfaceMock
	service            AuthZENServiceInterface
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (s *ServiceTestSuite) SetupTest() {
	s.authzMock = authzmock.NewAuthorizationProviderMock(s.T())
	s.entityProviderMock = entityprovidermock.NewEntityProviderInterfaceMock(s.T())
	s.governanceMock = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(s.T())
	s.resourceMock = resourcemock.NewResourceServiceInterfaceMock(s.T())
	s.service = newService(s.authzMock, s.entityProviderMock, s.governanceMock, s.resourceMock)
}

func (s *ServiceTestSuite) mockValidSubject() {
<<<<<<< HEAD
	s.mockValidSubjectProfile()
	s.mockNoHold(testSubjectID)
}

// mockValidSubjectProfile makes the test subject resolve to a user profile.
func (s *ServiceTestSuite) mockValidSubjectProfile() {
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, testSubjectID).Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, testSubjectID).Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       testSubjectID,
		Category: providers.EntityCategory(testSubjectType),
	}, nil)
}

// mockNoHold makes governance report each subject as not suspended.
func (s *ServiceTestSuite) mockNoHold(subjectIDs ...string) {
	for _, subjectID := range subjectIDs {
		s.governanceMock.On("AccessHold", mock.Anything, subjectID).Return(providers.AccessRefusalReason(""), nil)
	}
}

func (s *ServiceTestSuite) mockValidAction(permission string) {
	s.resourceMock.On("ValidatePermissions", mock.Anything, testResourceServerID, []string{permission}).
		Return([]string{}, nil)
}

func (s *ServiceTestSuite) mockResourceServerIdentifier(identifier string) {
	s.resourceMock.On("GetResourceServerByIdentifier", mock.Anything, identifier).
		Return(&providers.ResourceServer{ID: testResourceServerID, Identifier: identifier}, nil).Once()
}

func (s *ServiceTestSuite) TestEvaluateAccessAllowed() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
<<<<<<< HEAD
	s.mockValidSubject()
=======
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{
		{ID: "group1"},
		{ID: "group1"},
		{ID: "group2"},
	}, nil)
	s.authzMock.On("EvaluateAccess", mock.Anything, providers.AccessEvaluationRequest{
		Subject: providers.Subject{Category: "user", ID: "user1", GroupIDs: []string{"group1", "group2"}},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         testResourceServerID,
			ResourceID: testBookingResourceID,
			Properties: nil,
		},
		Permission: providers.Permission{Name: testBookingReadAction},
	}).Return(&providers.AccessEvaluationResponse{Decision: true}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.True(resp.Decision)
	s.Nil(resp.Context)
}

func (s *ServiceTestSuite) TestEvaluateAccessPassesPropertiesToAuthz() {
	subjectProperties := map[string]interface{}{"department": "Sales"}
	resourceProperties := map[string]interface{}{"owner": "user1"}
	actionProperties := map[string]interface{}{"method": "GET"}
	req := AccessEvaluationRequest{
		Subject: Subject{
			Type:       "user",
			ID:         "user1",
			Properties: subjectProperties,
		},
		Resource: Resource{
			Type:       "booking",
			ID:         testBookingResourceID,
			Properties: resourceProperties,
		},
		Action: Action{
			Name:       testBookingReadAction,
			Properties: actionProperties,
		},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.authzMock.On("EvaluateAccess", mock.Anything, providers.AccessEvaluationRequest{
		Subject: providers.Subject{
			Category:   "user",
			ID:         "user1",
			GroupIDs:   []string{},
			Properties: subjectProperties,
		},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         testResourceServerID,
			ResourceID: testBookingResourceID,
			Properties: map[string]interface{}{"owner": "user1"},
		},
		Permission: providers.Permission{
			Name:       testBookingReadAction,
			Properties: actionProperties,
		},
	}).Return(&providers.AccessEvaluationResponse{Decision: true}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.True(resp.Decision)
}

func (s *ServiceTestSuite) TestEvaluateAccessDenied() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: "booking:delete"},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction("booking:delete")
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.authzMock.On("EvaluateAccess", mock.Anything, providers.AccessEvaluationRequest{
		Subject: providers.Subject{Category: "user", ID: "user1", GroupIDs: []string{}},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         testResourceServerID,
			ResourceID: testBookingResourceID,
			Properties: nil,
		},
		Permission: providers.Permission{Name: "booking:delete"},
	}).Return(&providers.AccessEvaluationResponse{Decision: false}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.False(resp.Decision)
	s.assertDecisionContext(resp.Context)
}

func (s *ServiceTestSuite) TestEvaluateAccessProviderNotImplementedUsesEmptyGroups() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "app", ID: "app1"},
		Resource: Resource{Type: "report", ID: "report1"},
		Action:   Action{Name: "report:read"},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "app1").Return(
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "app1").Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		(*providers.Entity)(nil),
		entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeNotImplemented, "not implemented", "not implemented"),
	)
	s.mockNoHold("app1")
	s.mockResourceServerIdentifier("report")
	s.mockValidAction("report:read")
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "app1").Return(
		[]providers.EntityGroup(nil),
		entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeNotImplemented, "not implemented", "not implemented"),
	)
	s.authzMock.On("EvaluateAccess", mock.Anything, providers.AccessEvaluationRequest{
		Subject: providers.Subject{Category: "app", ID: "app1", GroupIDs: []string{}},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         testResourceServerID,
			ResourceID: "report1",
			Properties: nil,
		},
		Permission: providers.Permission{Name: "report:read"},
	}).Return(&providers.AccessEvaluationResponse{Decision: true}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.True(resp.Decision)
}

func (s *ServiceTestSuite) TestEvaluateAccessInfersSubjectTypeWhenTypeEmpty() {
	req := AccessEvaluationRequest{
		Subject:  Subject{ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.authzMock.On("EvaluateAccess", mock.Anything, providers.AccessEvaluationRequest{
		Subject: providers.Subject{Category: "user", ID: "user1", GroupIDs: []string{}},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         testResourceServerID,
			ResourceID: testBookingResourceID,
			Properties: nil,
		},
		Permission: providers.Permission{Name: testBookingReadAction},
	}).Return(&providers.AccessEvaluationResponse{Decision: true}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.True(resp.Decision)
}

func (s *ServiceTestSuite) TestEvaluateAccessGroupResolutionFailure() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return(
		[]providers.EntityGroup(nil),
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "failed", "failed"),
	)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccess", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessAuthorizationFailure() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.authzMock.On("EvaluateAccess", mock.Anything, providers.AccessEvaluationRequest{
		Subject: providers.Subject{Category: "user", ID: "user1", GroupIDs: []string{}},
		ResourceServer: providers.AccessEvaluationResourceServer{
			ID:         testResourceServerID,
			ResourceID: testBookingResourceID,
			Properties: nil,
		},
		Permission: providers.Permission{Name: testBookingReadAction},
	}).Return((*providers.AccessEvaluationResponse)(nil), &tidcommon.InternalServerError)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestEvaluateAccessValidationErrors() {
	tests := []struct {
		name string
		req  AccessEvaluationRequest
		code string
	}{
		{
			name: "missing subject",
			req: AccessEvaluationRequest{
				Resource: Resource{Type: "booking", ID: testBookingResourceID},
				Action:   Action{Name: "read"},
			},
			code: ErrorMissingSubject.Code,
		},
		{
			name: "missing resource",
			req: AccessEvaluationRequest{
				Subject: Subject{ID: "user1"},
				Action:  Action{Name: "read"},
			},
			code: ErrorMissingResource.Code,
		},
		{
			name: "missing resource type",
			req: AccessEvaluationRequest{
				Subject:  Subject{ID: "user1"},
				Resource: Resource{ID: testBookingResourceID},
				Action:   Action{Name: "read"},
			},
			code: ErrorMissingResource.Code,
		},
		{
			name: "missing action",
			req: AccessEvaluationRequest{
				Subject:  Subject{ID: "user1"},
				Resource: Resource{Type: "booking", ID: testBookingResourceID},
			},
			code: ErrorMissingAction.Code,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			resp, svcErr := s.service.EvaluateAccess(context.Background(), tc.req)

			s.Nil(resp)
			s.NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestEvaluateAccessInvalidSubjectType() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "agent", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testResourceServerID},
		Action:   Action{Name: testBookingReadAction},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user1").Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "user1").Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       "user1",
		Category: providers.EntityCategoryUser,
	}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidSubject.Code, svcErr.Code)
	s.resourceMock.AssertNotCalled(s.T(), "ValidatePermissions", mock.Anything, mock.Anything, mock.Anything)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccess", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessInvalidAction() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: "booking:write"},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.resourceMock.On("ValidatePermissions", mock.Anything, testResourceServerID, []string{"booking:write"}).
		Return([]string{"booking:write"}, nil)

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.False(resp.Decision)
	s.assertErrorContext(resp.Context)
	s.entityProviderMock.AssertNotCalled(s.T(), "GetTransitiveEntityGroups", mock.Anything)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccess", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessUnknownResourceReturnsErrorContext() {
	req := AccessEvaluationRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "unknown", ID: testBookingResourceID},
		Action:   Action{Name: "unknown:read"},
	}

	s.mockValidSubject()
	s.resourceMock.On("GetResourceServerByIdentifier", mock.Anything, "unknown").
		Return((*providers.ResourceServer)(nil), &resource.ErrorResourceServerNotFound).Once()

	resp, svcErr := s.service.EvaluateAccess(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.False(resp.Decision)
	s.assertErrorContextWithMessage(resp.Context, "Resource not found")
	s.resourceMock.AssertNotCalled(s.T(), "ValidatePermissions", mock.Anything, mock.Anything, mock.Anything)
	s.entityProviderMock.AssertNotCalled(s.T(), "GetTransitiveEntityGroups", mock.Anything)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccess", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchPreservesOrder() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: testSubjectID},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: testSubjectID},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:delete"},
			},
		},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, testSubjectID).Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, testSubjectID).Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       testSubjectID,
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.mockNoHold(testSubjectID)
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.mockValidAction("booking:delete")
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, testSubjectID).
		Return([]providers.EntityGroup{}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 2 &&
				req.Evaluations[0].Subject.ID == testSubjectID &&
				req.Evaluations[0].ResourceServer.ID == testResourceServerID &&
				req.Evaluations[0].Permission.Name == testBookingReadAction &&
				req.Evaluations[1].Permission.Name == "booking:delete"
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: true},
				{Decision: false},
			},
		}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 2)
	s.True(resp.Evaluations[0].Decision)
	s.False(resp.Evaluations[1].Decision)
	s.Nil(resp.Evaluations[0].Context)
	s.assertDecisionContext(resp.Evaluations[1].Context)
	s.entityProviderMock.AssertNumberOfCalls(s.T(), "GetTransitiveEntityGroups", 1)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchInfersSubjectTypeOnce() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{ID: testSubjectID},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{ID: testSubjectID},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:create"},
			},
		},
	}

<<<<<<< HEAD
	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.mockValidAction("booking:create")
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, testSubjectID).
		Return([]providers.EntityGroup{}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 2 &&
				req.Evaluations[0].Subject.Category == testSubjectType &&
				req.Evaluations[1].Subject.Category == testSubjectType
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}, {Decision: true}},
	}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.True(resp.Evaluations[0].Decision)
	s.True(resp.Evaluations[1].Decision)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchAppliesTopLevelDefaults() {
	req := AccessEvaluationsRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: "booking:create"},
		Context:  map[string]interface{}{"ip": "10.0.0.1"},
		Evaluations: []AccessEvaluationsItem{
			{Action: &Action{Name: testBookingReadAction}},
			{},
		},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.mockValidAction("booking:create")
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, testSubjectID).
		Return([]providers.EntityGroup{}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 2 &&
				req.Evaluations[0].Subject.ID == testSubjectID &&
				req.Evaluations[0].Permission.Name == testBookingReadAction &&
				req.Evaluations[0].ResourceServer.ResourceID == testBookingResourceID &&
				req.Evaluations[0].Context["ip"] == "10.0.0.1" &&
				req.Evaluations[1].Subject.ID == testSubjectID &&
				req.Evaluations[1].Permission.Name == "booking:create"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}, {Decision: false}},
	}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 2)
	s.True(resp.Evaluations[0].Decision)
	s.False(resp.Evaluations[1].Decision)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchEvaluationMemberReplacesDefault() {
	req := AccessEvaluationsRequest{
		Subject:  Subject{Type: testSubjectType, ID: "other-user"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
		Evaluations: []AccessEvaluationsItem{
			{Subject: &Subject{Type: testSubjectType, ID: testSubjectID}},
		},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, testSubjectID).
		Return([]providers.EntityGroup{}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 && req.Evaluations[0].Subject.ID == testSubjectID
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.True(resp.Evaluations[0].Decision)
	s.entityProviderMock.AssertNotCalled(s.T(), "GetEntityProfile", mock.Anything, "other-user")
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchPartialMemberDoesNotTakeDefault() {
	req := AccessEvaluationsRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
		Evaluations: []AccessEvaluationsItem{
			{Resource: &Resource{ID: "booking-2"}},
		},
	}

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.Len(resp.Evaluations, 1)
	s.False(resp.Evaluations[0].Decision)
	s.assertErrorContextWithMessage(resp.Evaluations[0].Context, ErrorMissingResource.Error.DefaultValue)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchEmptyMemberDoesNotTakeDefault() {
	tests := []struct {
		name     string
		item     string
		expected string
	}{
		{"empty subject", `{"subject":{}}`, ErrorMissingSubject.Error.DefaultValue},
		{"empty resource", `{"resource":{}}`, ErrorMissingResource.Error.DefaultValue},
		{"empty action", `{"action":{}}`, ErrorMissingAction.Error.DefaultValue},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			var req AccessEvaluationsRequest
			s.Require().NoError(json.Unmarshal([]byte(`{
				"subject": {"type": "user", "id": "`+testSubjectID+`"},
				"resource": {"type": "booking", "id": "`+testBookingResourceID+`"},
				"action": {"name": "`+testBookingReadAction+`"},
				"evaluations": [`+tc.item+`]
			}`), &req))

			resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

			s.Nil(svcErr)
			s.Len(resp.Evaluations, 1)
			s.False(resp.Evaluations[0].Decision)
			s.assertErrorContextWithMessage(resp.Evaluations[0].Context, tc.expected)
		})
	}
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchInvalidEvaluationsSemantic() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{{
			Subject:  &Subject{Type: testSubjectType, ID: testSubjectID},
			Resource: &Resource{Type: "booking", ID: testBookingResourceID},
			Action:   &Action{Name: testBookingReadAction},
		}},
		Options: EvaluationsOptions{EvaluationsSemantic: "bogus_value"},
	}

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidEvaluationsSemantic.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchDenyOnFirstDenyStopsAtTheDeny() {
	req := AccessEvaluationsRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Evaluations: []AccessEvaluationsItem{
			{Action: &Action{Name: testBookingReadAction}},
			{Action: &Action{Name: "booking:write"}},
			{Action: &Action{Name: testBookingReadAction}},
		},
		Options: EvaluationsOptions{EvaluationsSemantic: evaluationsSemanticDenyOnFirstDeny},
	}

	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.mockValidAction("booking:write")
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, testSubjectID).
		Return([]providers.EntityGroup{}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: true}, {Decision: false}, {Decision: true}},
		}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.Len(resp.Evaluations, 2)
	s.True(resp.Evaluations[0].Decision)
	s.False(resp.Evaluations[1].Decision)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchDenyOnFirstDenySkipsItemsAfterAnEarlyDeny() {
	req := AccessEvaluationsRequest{
		Subject: Subject{Type: testSubjectType, ID: testSubjectID},
		Evaluations: []AccessEvaluationsItem{
			{Resource: &Resource{Type: "booking"}, Action: &Action{}},
			{Resource: &Resource{Type: "invoice"}, Action: &Action{Name: testBookingReadAction}},
		},
		Options: EvaluationsOptions{EvaluationsSemantic: evaluationsSemanticDenyOnFirstDeny},
	}
	s.resourceMock.On("GetResourceServerByIdentifier", mock.Anything, "invoice").
		Return((*providers.ResourceServer)(nil), &tidcommon.InternalServerError).Maybe()

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.Len(resp.Evaluations, 1)
	s.False(resp.Evaluations[0].Decision)
	s.resourceMock.AssertNotCalled(s.T(), "GetResourceServerByIdentifier", mock.Anything, "invoice")
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestTruncateAtShortCircuit() {
	permit, deny := AccessEvaluationResponse{Decision: true}, AccessEvaluationResponse{Decision: false}
	tests := []struct {
		name      string
		semantic  string
		responses []AccessEvaluationResponse
		expected  int
	}{
		{"execute_all keeps every decision", evaluationsSemanticExecuteAll,
			[]AccessEvaluationResponse{deny, permit, deny}, 3},
		{"deny_on_first_deny stops at the first deny", evaluationsSemanticDenyOnFirstDeny,
			[]AccessEvaluationResponse{permit, deny, permit}, 2},
		{"deny_on_first_deny without a deny keeps every decision", evaluationsSemanticDenyOnFirstDeny,
			[]AccessEvaluationResponse{permit, permit}, 2},
		{"permit_on_first_permit stops at the first permit", evaluationsSemanticPermitOnFirstPermit,
			[]AccessEvaluationResponse{deny, permit, deny}, 2},
		{"permit_on_first_permit without a permit keeps every decision", evaluationsSemanticPermitOnFirstPermit,
			[]AccessEvaluationResponse{deny, deny}, 2},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			s.Len(truncateAtShortCircuit(tc.responses, tc.semantic), tc.expected)
		})
	}
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchInvalidActionReturnsFalse() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:archive"},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:delete"},
			},
		},
	}

	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user1").Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "user1").Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       "user1",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.mockNoHold("user1")
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.resourceMock.On("ValidatePermissions", mock.Anything, testResourceServerID, []string{"booking:archive"}).
		Return([]string{"booking:archive"}, nil)
	s.mockValidAction("booking:delete")
<<<<<<< HEAD
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").
		Return([]providers.EntityGroup{}, nil).Once()
=======
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil).
		Once()
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 2 &&
				req.Evaluations[0].Permission.Name == testBookingReadAction &&
				req.Evaluations[1].Permission.Name == "booking:delete"
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: true},
				{Decision: true},
			},
		}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 3)
	s.True(resp.Evaluations[0].Decision)
	s.False(resp.Evaluations[1].Decision)
	s.True(resp.Evaluations[2].Decision)
	s.Nil(resp.Evaluations[0].Context)
	s.assertErrorContext(resp.Evaluations[1].Context)
	s.Nil(resp.Evaluations[2].Context)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchInvalidSubjectReturnsItemError() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "agent", ID: "agent1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
		},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "agent1").Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "agent1").Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       "agent1",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.mockValidSubject()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
<<<<<<< HEAD
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").
		Return([]providers.EntityGroup{}, nil).Once()
=======
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil).
		Once()
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 &&
				req.Evaluations[0].Subject.ID == "user1" &&
				req.Evaluations[0].Permission.Name == testBookingReadAction
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
		}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 2)
	s.False(resp.Evaluations[0].Decision)
	s.assertErrorContextWithMessage(resp.Evaluations[0].Context, ErrorInvalidSubject.Error.DefaultValue)
	s.True(resp.Evaluations[1].Decision)
	s.Nil(resp.Evaluations[1].Context)
	s.entityProviderMock.AssertNotCalled(s.T(), "GetTransitiveEntityGroups", "agent1")
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchGroupResolutionFailureReturnsItemError() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user2"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
		},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user1").Return(&providers.Entity{
		ID:       "user1",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user2").Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "user1").Return(&providers.Entity{
		ID:       "user1",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.entityProviderMock.On("GetEntity", mock.Anything, "user2").Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       "user2",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.mockNoHold("user1", "user2")
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return(
		[]providers.EntityGroup(nil),
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "failed", "failed"),
	).Once()
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user2").Return([]providers.EntityGroup{
		{ID: "group1"},
	}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 &&
				req.Evaluations[0].Subject.ID == "user2" &&
				len(req.Evaluations[0].Subject.GroupIDs) == 1 &&
				req.Evaluations[0].Subject.GroupIDs[0] == "group1" &&
				req.Evaluations[0].Permission.Name == testBookingReadAction
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
		}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 2)
	s.False(resp.Evaluations[0].Decision)
	s.assertErrorContextWithMessage(resp.Evaluations[0].Context, tidcommon.InternalServerError.Error.DefaultValue)
	s.True(resp.Evaluations[1].Decision)
	s.Nil(resp.Evaluations[1].Context)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchMissingActionReturnsItemError() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
			},
		},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user1").Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "user1").Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       "user1",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.mockNoHold("user1")
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
<<<<<<< HEAD
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").
		Return([]providers.EntityGroup{}, nil).Once()
=======
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil).
		Once()
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 &&
				req.Evaluations[0].Permission.Name == testBookingReadAction
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: true},
			},
		}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 2)
	s.True(resp.Evaluations[0].Decision)
	s.False(resp.Evaluations[1].Decision)
	s.Nil(resp.Evaluations[0].Context)
	s.assertErrorContext(resp.Evaluations[1].Context)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchAllInvalidActionsReturnsFalseWithoutAuthorizationCall() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:archive"},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:export"},
			},
		},
	}

<<<<<<< HEAD
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user1").Return(&providers.Entity{
=======
	s.entityProviderMock.On("GetEntity", mock.Anything, "user1").Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		ID:       "user1",
		Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.mockNoHold("user1")
	s.mockResourceServerIdentifier("booking")
	s.resourceMock.On("ValidatePermissions", mock.Anything, testResourceServerID, []string{"booking:archive"}).
		Return([]string{"booking:archive"}, nil)
	s.resourceMock.On("ValidatePermissions", mock.Anything, testResourceServerID, []string{"booking:export"}).
		Return([]string{"booking:export"}, nil)

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Evaluations, 2)
	s.False(resp.Evaluations[0].Decision)
	s.False(resp.Evaluations[1].Decision)
	s.assertErrorContext(resp.Evaluations[0].Context)
	s.assertErrorContext(resp.Evaluations[1].Context)
	s.entityProviderMock.AssertNotCalled(s.T(), "GetTransitiveEntityGroups", mock.Anything)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchMissingEvaluations() {
	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), AccessEvaluationsRequest{})

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(ErrorMissingEvaluations.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestSearchActionsReturnsAuthorizedActions() {
	req := AccessActionSearchRequest{
		Subject:  Subject{ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	}

<<<<<<< HEAD
	s.mockValidSubject()
=======
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{
		{ID: "group1"},
	}, nil)
	s.mockResourceServerIdentifier("booking")
	bookingResourceID := testBookingResourceID
	invoiceResourceID := "invoice1"
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, (*string)(nil),
		providers.ActionKind(""), mock.Anything, 0).
		Return(&resource.ActionList{
			Actions: []providers.Action{
				{Handle: "read", Permission: "booking:booking:read"},
				{Handle: "read-duplicate", Permission: "booking:booking:read"},
			},
		}, nil)
	s.resourceMock.On("GetResourceList", mock.Anything, testResourceServerID, (*string)(nil), mock.Anything, 0).
		Return(&resource.ResourceList{
			Resources: []providers.Resource{
				{ID: bookingResourceID},
				{ID: invoiceResourceID},
			},
		}, nil)
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, &bookingResourceID,
		providers.ActionKind(""), mock.Anything, 0).
		Return(&resource.ActionList{
			Actions: []providers.Action{
				{Handle: "delete", Permission: "booking:booking:delete"},
			},
		}, nil)
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, &invoiceResourceID,
		providers.ActionKind(""), mock.Anything, 0).
		Return(&resource.ActionList{
			Actions: []providers.Action{
				{Handle: "approve", Permission: "invoice:invoice:approve"},
			},
		}, nil)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 3 &&
				req.Evaluations[0].Subject.ID == "user1" &&
				req.Evaluations[0].Subject.Category == testSubjectType &&
				req.Evaluations[0].Subject.GroupIDs[0] == "group1" &&
				req.Evaluations[0].ResourceServer.ID == testResourceServerID &&
				req.Evaluations[0].Permission.Name == "booking:booking:read" &&
				req.Evaluations[1].Permission.Name == "booking:booking:delete" &&
				req.Evaluations[2].Permission.Name == "invoice:invoice:approve"
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: true},
				{Decision: false},
				{Decision: true},
			},
		}, nil)

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Results, 2)
	s.Equal("booking:booking:read", resp.Results[0].Name)
	s.Equal("invoice:invoice:approve", resp.Results[1].Name)
}

func (s *ServiceTestSuite) TestSearchActionsRejectsMismatchedSubjectType() {
	req := AccessActionSearchRequest{
		Subject:  Subject{Type: "admin", ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	}

	s.entityProviderMock.On("GetEntityProfile", mock.Anything, testSubjectID).Return(&providers.Entity{
		ID:       testSubjectID,
		Category: providers.EntityCategoryUser,
	}, nil)

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidSubject.Code, svcErr.Code)
	s.resourceMock.AssertNotCalled(s.T(), "GetResourceServerByIdentifier",
		mock.Anything, mock.Anything)
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestSearchActionsPaginatesResourceServerActions() {
	req := AccessActionSearchRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	}

<<<<<<< HEAD
	s.mockValidSubject()
=======
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.mockResourceServerIdentifier("booking")
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, (*string)(nil),
		providers.ActionKind(""), serverconst.MaxPageSize, 0).
		Return(&resource.ActionList{
			TotalResults: serverconst.MaxPageSize + 1,
			Count:        serverconst.MaxPageSize,
			Actions: []providers.Action{
				{Handle: "read", Permission: "booking:booking:read"},
			},
		}, nil)
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, (*string)(nil),
		providers.ActionKind(""), serverconst.MaxPageSize, serverconst.MaxPageSize).
		Return(&resource.ActionList{
			TotalResults: serverconst.MaxPageSize + 1,
			Count:        1,
			Actions: []providers.Action{
				{Handle: "write", Permission: "booking:booking:write"},
			},
		}, nil)
	s.resourceMock.On("GetResourceList", mock.Anything, testResourceServerID,
		(*string)(nil), serverconst.MaxPageSize, 0).
		Return(&resource.ResourceList{}, nil)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 2 &&
				req.Evaluations[0].Permission.Name == "booking:booking:read" &&
				req.Evaluations[1].Permission.Name == "booking:booking:write"
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: true},
				{Decision: true},
			},
		}, nil)

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Len(resp.Results, 2)
	s.Equal("booking:booking:read", resp.Results[0].Name)
	s.Equal("booking:booking:write", resp.Results[1].Name)
}

func (s *ServiceTestSuite) TestSearchActionsReturnsEmptyResultsWhenDenied() {
	req := AccessActionSearchRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	}

<<<<<<< HEAD
	s.mockValidSubject()
=======
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.mockResourceServerIdentifier("booking")
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, (*string)(nil),
		providers.ActionKind(""), mock.Anything, 0).
		Return(&resource.ActionList{
			Actions: []providers.Action{
				{Handle: "read", Permission: "booking:booking:read"},
			},
		}, nil)
	s.resourceMock.On("GetResourceList", mock.Anything, testResourceServerID, (*string)(nil), mock.Anything, 0).
		Return(&resource.ResourceList{}, nil)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: false}},
		}, nil)

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(svcErr)
	s.NotNil(resp)
	s.Empty(resp.Results)
}

func (s *ServiceTestSuite) TestSearchActionsValidationErrors() {
	tests := []struct {
		name string
		req  AccessActionSearchRequest
		code string
	}{
		{
			name: "missing subject",
			req: AccessActionSearchRequest{
				Resource: Resource{Type: "booking", ID: testBookingResourceID},
			},
			code: ErrorMissingSubject.Code,
		},
		{
			name: "missing resource",
			req: AccessActionSearchRequest{
				Subject: Subject{ID: "user1"},
			},
			code: ErrorMissingResource.Code,
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			resp, svcErr := s.service.SearchActions(context.Background(), tc.req)

			s.Nil(resp)
			s.NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
}

func (s *ServiceTestSuite) TestSearchActionsUnknownResourceReturnsInvalidResource() {
	req := AccessActionSearchRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "unknown", ID: testBookingResourceID},
	}

	s.mockValidSubject()
	s.resourceMock.On("GetResourceServerByIdentifier", mock.Anything, "unknown").
		Return((*providers.ResourceServer)(nil), &resource.ErrorResourceServerNotFound).Once()

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidResource.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestSearchActionsResourceServiceError() {
	req := AccessActionSearchRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	}

<<<<<<< HEAD
	s.mockValidSubject()
=======
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.mockResourceServerIdentifier("booking")
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, (*string)(nil),
		providers.ActionKind(""), mock.Anything, 0).
		Return((*resource.ActionList)(nil), &tidcommon.InternalServerError)

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestSearchActionsAuthorizationServiceError() {
	req := AccessActionSearchRequest{
		Subject:  Subject{Type: "user", ID: "user1"},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	}

<<<<<<< HEAD
	s.mockValidSubject()
=======
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user1").Return([]providers.EntityGroup{}, nil)
	s.mockResourceServerIdentifier("booking")
	s.resourceMock.On("GetActionList", mock.Anything, testResourceServerID, (*string)(nil),
		providers.ActionKind(""), mock.Anything, 0).
		Return(&resource.ActionList{
			Actions: []providers.Action{
				{Handle: "read", Permission: "booking:booking:read"},
			},
		}, nil)
	s.resourceMock.On("GetResourceList", mock.Anything, testResourceServerID, (*string)(nil), mock.Anything, 0).
		Return(&resource.ResourceList{}, nil)
	s.authzMock.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return((*providers.AccessEvaluationsResponse)(nil), &tidcommon.InternalServerError)

	resp, svcErr := s.service.SearchActions(context.Background(), req)

	s.Nil(resp)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestEvaluateAccessDeniesASuspendedSubject() {
	s.mockValidSubjectProfile()
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReasonSuspended, nil).Once()

	resp, svcErr := s.service.EvaluateAccess(context.Background(), AccessEvaluationRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	})

	s.Require().Nil(svcErr)
	s.False(resp.Decision)
	s.Equal("Subject is suspended", resp.Context["reason"])
}

// An expired subject is denied like a suspended one, and the context names the ended lifespan.
func (s *ServiceTestSuite) TestEvaluateAccessDeniesAnExpiredSubject() {
	s.mockValidSubjectProfile()
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReasonExpired, nil).Once()

	resp, svcErr := s.service.EvaluateAccess(context.Background(), AccessEvaluationRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	})

	s.Require().Nil(svcErr)
	s.False(resp.Decision)
	s.Equal("Subject's lifespan has ended", resp.Context["reason"])
}

func (s *ServiceTestSuite) TestEvaluateAccessFailsWhenTheSuspensionCannotBeRead() {
	s.mockValidSubjectProfile()
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReason(""), &tidcommon.InternalServerError).Once()

	resp, svcErr := s.service.EvaluateAccess(context.Background(), AccessEvaluationRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
		Action:   Action{Name: testBookingReadAction},
	})

	s.Nil(resp)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// In a batch, each held subject is denied with the reason for its own hold, read once per subject.
func (s *ServiceTestSuite) TestEvaluateAccessBatchNamesEachSubjectsHold() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "agent", ID: "agent1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "agent", ID: "agent1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:delete"},
			},
		},
	}

	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "user1").Return(&providers.Entity{
		ID: "user1", Category: providers.EntityCategoryUser,
	}, nil).Once()
	s.entityProviderMock.On("GetEntityProfile", mock.Anything, "agent1").Return(&providers.Entity{
		ID: "agent1", Category: providers.EntityCategoryAgent,
	}, nil).Once()
	s.governanceMock.On("AccessHold", mock.Anything, "user1").Return(providers.AccessRefusalReasonSuspended, nil).Once()
	s.governanceMock.On("AccessHold", mock.Anything, "agent1").Return(providers.AccessRefusalReasonExpired, nil).Once()
	s.mockResourceServerIdentifier("booking")

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Require().Nil(svcErr)
	s.Require().Len(resp.Evaluations, 3)
	s.False(resp.Evaluations[0].Decision)
	s.Equal("Subject is suspended", resp.Evaluations[0].Context["reason"])
	for _, i := range []int{1, 2} {
		s.False(resp.Evaluations[i].Decision, "evaluation %d is for the expired subject", i)
		s.Equal("Subject's lifespan has ended", resp.Evaluations[i].Context["reason"])
	}
	s.authzMock.AssertNotCalled(s.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchDeniesOnlyTheSuspendedSubject() {
	req := AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user2"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: testBookingReadAction},
			},
			{
				Subject:  &Subject{Type: "user", ID: "user1"},
				Resource: &Resource{Type: "booking", ID: testBookingResourceID},
				Action:   &Action{Name: "booking:delete"},
			},
		},
	}

	for _, id := range []string{"user1", "user2"} {
		s.entityProviderMock.On("GetEntityProfile", mock.Anything, id).Return(&providers.Entity{
			ID:       id,
			Category: providers.EntityCategoryUser,
		}, nil).Once()
	}
	s.governanceMock.On("AccessHold", mock.Anything, "user1").Return(providers.AccessRefusalReasonSuspended, nil).Once()
	s.governanceMock.On("AccessHold", mock.Anything, "user2").Return(providers.AccessRefusalReason(""), nil).Once()
	s.mockResourceServerIdentifier("booking")
	s.mockValidAction(testBookingReadAction)
	s.entityProviderMock.On("GetTransitiveEntityGroups", mock.Anything, "user2").
		Return([]providers.EntityGroup{}, nil).Once()
	s.authzMock.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 && req.Evaluations[0].Subject.ID == "user2"
		})).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
		}, nil).Once()

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), req)

	s.Require().Nil(svcErr)
	s.Require().Len(resp.Evaluations, 3)
	for _, i := range []int{0, 2} {
		s.False(resp.Evaluations[i].Decision, "evaluation %d is for the suspended subject", i)
		s.Equal("Subject is suspended", resp.Evaluations[i].Context["reason"])
	}
	s.True(resp.Evaluations[1].Decision, "another subject must be decided as usual")
}

func (s *ServiceTestSuite) TestEvaluateAccessBatchFailsWhenTheSuspensionCannotBeRead() {
	s.mockValidSubjectProfile()
	s.mockResourceServerIdentifier("booking")
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReason(""), &tidcommon.InternalServerError).Once()

	resp, svcErr := s.service.EvaluateAccessBatch(context.Background(), AccessEvaluationsRequest{
		Evaluations: []AccessEvaluationsItem{{
			Subject:  &Subject{Type: testSubjectType, ID: testSubjectID},
			Resource: &Resource{Type: "booking", ID: testBookingResourceID},
			Action:   &Action{Name: testBookingReadAction},
		}},
	})

	s.Nil(resp)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ServiceTestSuite) TestSearchActionsReturnsNothingForASuspendedSubject() {
	s.mockValidSubjectProfile()
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReasonSuspended, nil).Once()

	resp, svcErr := s.service.SearchActions(context.Background(), AccessActionSearchRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	})

	s.Require().Nil(svcErr)
	s.Require().NotNil(resp.Results, "an empty list, not a missing one")
	s.Empty(resp.Results)
}

func (s *ServiceTestSuite) TestSearchActionsReturnsNothingForAnExpiredSubject() {
	s.mockValidSubjectProfile()
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReasonExpired, nil).Once()

	resp, svcErr := s.service.SearchActions(context.Background(), AccessActionSearchRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	})

	s.Require().Nil(svcErr)
	s.Require().NotNil(resp.Results, "an empty list, not a missing one")
	s.Empty(resp.Results)
}

func (s *ServiceTestSuite) TestSearchActionsFailsWhenTheSuspensionCannotBeRead() {
	s.mockValidSubjectProfile()
	s.governanceMock.On("AccessHold", mock.Anything, testSubjectID).
		Return(providers.AccessRefusalReason(""), &tidcommon.InternalServerError).Once()

	resp, svcErr := s.service.SearchActions(context.Background(), AccessActionSearchRequest{
		Subject:  Subject{Type: testSubjectType, ID: testSubjectID},
		Resource: Resource{Type: "booking", ID: testBookingResourceID},
	})

	s.Nil(resp)
	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ServiceTestSuite) assertDecisionContext(context map[string]interface{}) {
	s.NotNil(context)
	s.Equal("Subject is not authorized to perform the requested action", context["reason"])
}

func (s *ServiceTestSuite) assertErrorContext(context map[string]interface{}) {
	s.NotNil(context)

	errorContext, ok := context["error"].(map[string]interface{})
	s.True(ok)
	s.NotEmpty(errorContext["message"])
	s.NotContains(errorContext, "status")
}

func (s *ServiceTestSuite) assertErrorContextWithMessage(context map[string]interface{}, message string) {
	s.NotNil(context)

	errorContext, ok := context["error"].(map[string]interface{})
	s.True(ok)
	s.Equal(message, errorContext["message"])
	s.NotContains(errorContext, "status")
}
