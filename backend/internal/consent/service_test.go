// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package consent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/transactionmock"
)

type offlineSessionTerminatorFunc func(context.Context, string) error

func (f offlineSessionTerminatorFunc) TerminateByConsentID(ctx context.Context, consentID string) error {
	return f(ctx, consentID)
}

type ConsentServiceTestSuite struct {
	suite.Suite
	mockStore          *consentStoreInterfaceMock
	mockInboundClients *InboundClientProviderMock
	service            *consentService
}

func TestConsentServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ConsentServiceTestSuite))
}

func (s *ConsentServiceTestSuite) SetupTest() {
	s.mockStore = newConsentStoreInterfaceMock(s.T())
	s.mockInboundClients = NewInboundClientProviderMock(s.T())
	s.service = &consentService{
		consentStore:          s.mockStore,
		transactioner:         transaction.NewNoOpTransactioner(),
		inboundClientProvider: s.mockInboundClients,
		bus:                   newDiscardingBus(s.T()),
		logger:                log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ConsentService")),
	}
}

// ListPurposes tests

func (s *ConsentServiceTestSuite) TestListPurposes_GroupScoped() {
	s.mockInboundClients.On("GetInboundClientAttributes", mock.Anything, "app1").
		Return(&inboundmodel.InboundClientAttributes{
			InboundClientID: "app1", Attributes: []string{"phone", "email"},
		}, nil)

	purposes, svcErr := s.service.ListPurposes(context.Background(), PurposeFilter{GroupID: "app1"})

	s.Nil(svcErr)
	s.Len(purposes, 1)
	s.Equal(AttributePurposeName("app1"), purposes[0].Name)
	s.Equal("app1", purposes[0].GroupID)
	// Elements are sorted by name.
	s.Len(purposes[0].Elements, 2)
	s.Equal("email", purposes[0].Elements[0].Name)
	s.Equal("phone", purposes[0].Elements[1].Name)
	s.Equal(NamespaceAttribute, purposes[0].Elements[0].Namespace)
}

func (s *ConsentServiceTestSuite) TestListPurposes_GroupScoped_NoAttributes() {
	s.mockInboundClients.On("GetInboundClientAttributes", mock.Anything, "app1").
		Return(&inboundmodel.InboundClientAttributes{InboundClientID: "app1", Attributes: nil}, nil)

	purposes, svcErr := s.service.ListPurposes(context.Background(), PurposeFilter{GroupID: "app1"})

	s.Nil(svcErr)
	s.Empty(purposes)
}

func (s *ConsentServiceTestSuite) TestListPurposes_GroupScoped_ProviderError() {
	s.mockInboundClients.On("GetInboundClientAttributes", mock.Anything, "app1").
		Return(nil, errors.New("boom"))

	purposes, svcErr := s.service.ListPurposes(context.Background(), PurposeFilter{GroupID: "app1"})

	s.Nil(purposes)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestListPurposes_ListAll() {
	s.mockInboundClients.On("ListInboundClientAttributes", mock.Anything).Return([]inboundmodel.InboundClientAttributes{
		{InboundClientID: "app1", Attributes: []string{"email"}},
		{InboundClientID: "app2", Attributes: nil}, // no attributes -> no purpose
		{InboundClientID: "app3", Attributes: []string{"name"}},
	}, nil)

	purposes, svcErr := s.service.ListPurposes(context.Background(), PurposeFilter{})

	s.Nil(svcErr)
	s.Len(purposes, 2)
	names := []string{purposes[0].Name, purposes[1].Name}
	s.Contains(names, AttributePurposeName("app1"))
	s.Contains(names, AttributePurposeName("app3"))
}

func (s *ConsentServiceTestSuite) TestPurposeNames() {
	s.Equal("attributes:app1", AttributePurposeName("app1"))
	s.Equal("attributes:", AttributePurposeName(""))
	s.Equal("permissions:app1", PermissionPurposeName("app1"))
	s.Equal("permissions:", PermissionPurposeName(""))
}

func (s *ConsentServiceTestSuite) TestListPurposes_ListAll_ProviderError() {
	s.mockInboundClients.On("ListInboundClientAttributes", mock.Anything).Return(nil, errors.New("boom"))

	purposes, svcErr := s.service.ListPurposes(context.Background(), PurposeFilter{})

	s.Nil(purposes)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// CreateConsent tests

func (s *ConsentServiceTestSuite) validCreateRequest() *ConsentRequest {
	return &ConsentRequest{
		GroupID:      "app1",
		ValidityTime: 0,
		Purposes: []ConsentPurposeItem{
			{Name: "attributes:app1", Elements: []ConsentElementApproval{
				{Name: "email", Namespace: NamespaceAttribute, IsUserApproved: true},
			}},
		},
		Authorizations: []ConsentAuthorizationRequest{
			{UserID: "user1", Type: AuthorizationTypeAuthorization, Status: AuthorizationStatusApproved},
		},
	}
}

func (s *ConsentServiceTestSuite) TestCreateConsent_Success() {
	s.mockStore.On("CreateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).Return(nil)

	created, svcErr := s.service.CreateConsent(context.Background(), s.validCreateRequest())

	s.Nil(svcErr)
	s.NotNil(created)
	s.NotEmpty(created.ID)
	s.Equal("app1", created.GroupID)
	s.Equal(ConsentStatusActive, created.Status)
	s.Len(created.Authorizations, 1)
	s.NotEmpty(created.Authorizations[0].ID)
	s.Equal("user1", created.Authorizations[0].UserID)
	s.NotZero(created.Authorizations[0].UpdatedTime)
}

func (s *ConsentServiceTestSuite) TestCreateConsent_KeepsProperties() {
	s.mockStore.On("CreateConsent", mock.Anything, mock.MatchedBy(func(c *Consent) bool {
		return c.Properties.OneTime
	})).Return(nil)

	req := s.validCreateRequest()
	req.Properties = ConsentProperties{OneTime: true}

	created, svcErr := s.service.CreateConsent(context.Background(), req)

	s.Nil(svcErr)
	s.True(created.Properties.OneTime)
}

func (s *ConsentServiceTestSuite) TestCreateConsent_StoreError() {
	s.mockStore.On("CreateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).
		Return(errors.New("db down"))

	created, svcErr := s.service.CreateConsent(context.Background(), s.validCreateRequest())

	s.Nil(created)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestCreateConsent_ValidationErrors() {
	cases := []struct {
		name    string
		request *ConsentRequest
		code    string
	}{
		{"nil request", nil, ErrorInvalidRequestFormat.Code},
		{"empty group", &ConsentRequest{GroupID: ""}, ErrorInvalidRequestFormat.Code},
		{
			"empty purpose name",
			&ConsentRequest{GroupID: "app1", Purposes: []ConsentPurposeItem{{Name: ""}}},
			ErrorInvalidRequestFormat.Code,
		},
		{
			"invalid element namespace",
			&ConsentRequest{GroupID: "app1", Purposes: []ConsentPurposeItem{
				{Name: "p", Elements: []ConsentElementApproval{{Name: "email", Namespace: "bogus"}}},
			}},
			ErrorInvalidNamespace.Code,
		},
		{
			"empty authorization user",
			&ConsentRequest{GroupID: "app1", Authorizations: []ConsentAuthorizationRequest{
				{UserID: "", Type: AuthorizationTypeAuthorization, Status: AuthorizationStatusApproved},
			}},
			ErrorInvalidRequestFormat.Code,
		},
		{
			"invalid authorization type",
			&ConsentRequest{GroupID: "app1", Authorizations: []ConsentAuthorizationRequest{
				{UserID: "user1", Type: "bogus", Status: AuthorizationStatusApproved},
			}},
			ErrorInvalidAuthorizationType.Code,
		},
		{
			"invalid authorization status",
			&ConsentRequest{GroupID: "app1", Authorizations: []ConsentAuthorizationRequest{
				{UserID: "user1", Type: AuthorizationTypeAuthorization, Status: "bogus"},
			}},
			ErrorInvalidAuthorizationStatus.Code,
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			created, svcErr := s.service.CreateConsent(context.Background(), tc.request)
			s.Nil(created)
			s.NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
	// No store call should have happened for validation failures.
	s.mockStore.AssertNotCalled(s.T(), "CreateConsent", mock.Anything, mock.Anything)
}

// UpdateConsent tests

func (s *ConsentServiceTestSuite) TestUpdateConsent_MissingID() {
	created, svcErr := s.service.UpdateConsent(context.Background(), "", s.validCreateRequest())

	s.Nil(created)
	s.NotNil(svcErr)
	s.Equal(ErrorMissingConsentID.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_NotFound() {
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(nil, errConsentNotFound)

	created, svcErr := s.service.UpdateConsent(context.Background(), "c1", s.validCreateRequest())

	s.Nil(created)
	s.NotNil(svcErr)
	s.Equal(ErrorConsentNotFound.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_WithdrawsOfflineGrantBeforePersisting() {
	existing := &Consent{
		ID: "c1", GroupID: "app1", Status: ConsentStatusActive,
		Purposes: []ConsentPurposeItem{{Name: PermissionPurposeName("app1"), Elements: []ConsentElementApproval{
			{Name: "offline_access", Namespace: NamespacePermission, IsUserApproved: true},
		}}},
	}
	terminated := false
	s.service.offlineSessionTerminator = offlineSessionTerminatorFunc(func(_ context.Context, id string) error {
		s.Equal("c1", id)
		terminated = true
		return nil
	})
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil).Twice()
	s.mockStore.On("UpdateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).
		Run(func(mock.Arguments) { s.True(terminated, "offline grants must be revoked before consent withdrawal is persisted") }).
		Return(nil)

	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", s.validCreateRequest())

	s.Nil(svcErr)
	s.NotNil(updated)
	s.True(terminated)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_OneTimeConsentWithdrawsDurableOfflineGrant() {
	existing := &Consent{
		ID: "c1", GroupID: "app1", Status: ConsentStatusActive,
		Purposes: []ConsentPurposeItem{{Name: PermissionPurposeName("app1"), Elements: []ConsentElementApproval{
			{Name: "offline_access", Namespace: NamespacePermission, IsUserApproved: true},
		}}},
	}
	terminated := false
	s.service.offlineSessionTerminator = offlineSessionTerminatorFunc(func(_ context.Context, id string) error {
		s.Equal("c1", id)
		terminated = true
		return nil
	})
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil).Twice()
	s.mockStore.On("UpdateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).
		Run(func(mock.Arguments) { s.True(terminated) }).Return(nil)

	req := s.validCreateRequest()
	req.Properties.OneTime = true
	req.Purposes = []ConsentPurposeItem{{Name: PermissionPurposeName("app1"), Elements: []ConsentElementApproval{
		{Name: "offline_access", Namespace: NamespacePermission, IsUserApproved: true},
	}}}
	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", req)

	s.Nil(svcErr)
	s.NotNil(updated)
	s.True(terminated)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_ValidityChangeRevokesExistingOfflineGrant() {
	existing := &Consent{
		ID: "c1", GroupID: "app1", Status: ConsentStatusActive, ValidityTime: 3600,
		Purposes: []ConsentPurposeItem{{Name: PermissionPurposeName("app1"), Elements: []ConsentElementApproval{
			{Name: "offline_access", Namespace: NamespacePermission, IsUserApproved: true},
		}}},
	}
	terminated := false
	s.service.offlineSessionTerminator = offlineSessionTerminatorFunc(func(_ context.Context, id string) error {
		s.Equal("c1", id)
		terminated = true
		return nil
	})
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil).Twice()
	s.mockStore.On("UpdateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).
		Run(func(mock.Arguments) { s.True(terminated) }).Return(nil)

	req := s.validCreateRequest()
	req.ValidityTime = 7200
	req.Purposes = []ConsentPurposeItem{{Name: PermissionPurposeName("app1"), Elements: []ConsentElementApproval{
		{Name: "offline_access", Namespace: NamespacePermission, IsUserApproved: true},
	}}}
	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", req)

	s.Nil(svcErr)
	s.NotNil(updated)
	s.True(terminated)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_RevocationFailureKeepsConsentUnchanged() {
	existing := &Consent{
		ID: "c1", GroupID: "app1", Status: ConsentStatusActive,
		Purposes: []ConsentPurposeItem{{Name: PermissionPurposeName("app1"), Elements: []ConsentElementApproval{
			{Name: "offline_access", Namespace: NamespacePermission, IsUserApproved: true},
		}}},
	}
	s.service.offlineSessionTerminator = offlineSessionTerminatorFunc(func(context.Context, string) error {
		return errors.New("session termination failed")
	})
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil).Once()

	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", s.validCreateRequest())

	s.Nil(updated)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	s.mockStore.AssertNotCalled(s.T(), "UpdateConsent", mock.Anything, mock.Anything)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_Success() {
	existing := &Consent{
		ID:      "c1",
		GroupID: "app1",
		Status:  ConsentStatusActive,
	}
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil)
	s.mockStore.On("UpdateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).Return(nil)

	req := s.validCreateRequest()
	req.ValidityTime = 999

	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", req)

	s.Nil(svcErr)
	s.NotNil(updated)
	s.Equal("c1", updated.ID)
	// GroupID and Status are preserved from the existing record.
	s.Equal("app1", updated.GroupID)
	s.Equal(ConsentStatusActive, updated.Status)
	s.Equal(int64(999), updated.ValidityTime)
	s.Len(updated.Authorizations, 1)
	s.NotEmpty(updated.Authorizations[0].ID)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_ReplacesProperties() {
	existing := &Consent{
		ID:         "c1",
		GroupID:    "app1",
		Status:     ConsentStatusActive,
		Properties: ConsentProperties{OneTime: true},
	}
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil)
	s.mockStore.On("UpdateConsent", mock.Anything, mock.MatchedBy(func(c *Consent) bool {
		return c.Properties == (ConsentProperties{})
	})).Return(nil)

	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", s.validCreateRequest())

	s.Nil(svcErr)
	// A decision that is remembered must not keep the flag of an earlier one time decision.
	s.Equal(ConsentProperties{}, updated.Properties)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_StoreError() {
	existing := &Consent{ID: "c1", GroupID: "app1", Status: ConsentStatusActive}
	s.mockStore.On("GetConsent", mock.Anything, "c1").Return(existing, nil)
	s.mockStore.On("UpdateConsent", mock.Anything, mock.AnythingOfType("*consent.Consent")).
		Return(errors.New("db down"))

	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", s.validCreateRequest())

	s.Nil(updated)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestUpdateConsent_ValidationError() {
	updated, svcErr := s.service.UpdateConsent(context.Background(), "c1", &ConsentRequest{GroupID: ""})

	s.Nil(updated)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidRequestFormat.Code, svcErr.Code)
	s.mockStore.AssertNotCalled(s.T(), "GetConsent", mock.Anything, mock.Anything)
}

// SearchConsents tests

func (s *ConsentServiceTestSuite) TestSearchConsents_InvalidStatusFilter() {
	consents, svcErr := s.service.SearchConsents(context.Background(),
		ConsentFilter{ConsentStatus: "BOGUS"})

	s.Nil(consents)
	s.NotNil(svcErr)
	s.Equal(ErrorInvalidConsentStatus.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestSearchConsents_StoreError() {
	s.mockStore.On("SearchConsents", mock.Anything, mock.Anything).Return(nil, errors.New("db down"))

	consents, svcErr := s.service.SearchConsents(context.Background(), ConsentFilter{GroupID: "app1"})

	s.Nil(consents)
	s.NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ConsentServiceTestSuite) TestSearchConsents_ExpiredStatusDerived() {
	// A consent whose validity time has elapsed is reported as EXPIRED even though it is stored
	// as ACTIVE; a consent with no validity time stays ACTIVE.
	stored := []*Consent{
		{ID: "expired", Status: ConsentStatusActive, ValidityTime: 1},
		{ID: "active", Status: ConsentStatusActive, ValidityTime: 0},
	}
	s.mockStore.On("SearchConsents", mock.Anything, mock.Anything).Return(stored, nil)

	consents, svcErr := s.service.SearchConsents(context.Background(), ConsentFilter{GroupID: "app1"})

	s.Nil(svcErr)
	s.Len(consents, 2)
	byID := map[string]ConsentStatus{}
	for _, c := range consents {
		byID[c.ID] = c.Status
	}
	s.Equal(ConsentStatusExpired, byID["expired"])
	s.Equal(ConsentStatusActive, byID["active"])
}

func (s *ConsentServiceTestSuite) TestSearchConsents_StatusFilterAppliesToEffectiveStatus() {
	stored := []*Consent{
		{ID: "expired", Status: ConsentStatusActive, ValidityTime: 1},
		{ID: "active", Status: ConsentStatusActive, ValidityTime: 0},
	}
	s.mockStore.On("SearchConsents", mock.Anything, mock.Anything).Return(stored, nil)

	// Filtering for ACTIVE must exclude the record that is effectively expired.
	consents, svcErr := s.service.SearchConsents(context.Background(),
		ConsentFilter{GroupID: "app1", ConsentStatus: ConsentStatusActive})

	s.Nil(svcErr)
	s.Len(consents, 1)
	s.Equal("active", consents[0].ID)
}

// effectiveStatus tests

func (s *ConsentServiceTestSuite) TestEffectiveStatus() {
	const now = int64(1000)
	cases := []struct {
		name         string
		status       ConsentStatus
		validityTime int64
		expected     ConsentStatus
	}{
		{"never expires", ConsentStatusActive, 0, ConsentStatusActive},
		{"negative validity never expires", ConsentStatusActive, -5, ConsentStatusActive},
		{"not yet expired", ConsentStatusActive, now + 1, ConsentStatusActive},
		{"boundary equal is expired", ConsentStatusActive, now, ConsentStatusExpired},
		{"past validity is expired", ConsentStatusActive, now - 1, ConsentStatusExpired},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.Equal(tc.expected, effectiveStatus(tc.status, tc.validityTime, now))
		})
	}
}

func (s *ConsentServiceTestSuite) TestBuildAuthorizations_StampsIDAndTime() {
	before := time.Now().Unix()
	auths, err := buildAuthorizations([]ConsentAuthorizationRequest{
		{UserID: "user1", Type: AuthorizationTypeAuthorization, Status: AuthorizationStatusApproved},
	})

	s.NoError(err)
	s.Len(auths, 1)
	s.NotEmpty(auths[0].ID)
	s.Equal("user1", auths[0].UserID)
	s.GreaterOrEqual(auths[0].UpdatedTime, before)
}

func (s *ConsentServiceTestSuite) TestGetResourceDependencies_ReportsNone() {
	dependencies, err := s.service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeUser, "user1")

	s.NoError(err)
	s.NotNil(dependencies)
	s.Empty(dependencies)
}

func (s *ConsentServiceTestSuite) TestCascadeDeleteDependencies_DeletesTheConsents() {
	for _, resourceType := range []string{
		resourcedependency.ResourceTypeUser,
		resourcedependency.ResourceTypeApplication,
		resourcedependency.ResourceTypeAgent,
	} {
		s.Run(resourceType, func() {
			s.mockStore.EXPECT().DeleteConsentsByEntity(mock.Anything, resourceType+"-1").Return(int64(2), nil).Once()

			deleted, err := s.service.CascadeDeleteDependencies(context.Background(), resourceType, resourceType+"-1")

			s.NoError(err)
			s.Equal(2, deleted)
		})
	}
}

func (s *ConsentServiceTestSuite) TestCascadeDeleteDependencies_IgnoresOtherResourceTypes() {
	for _, resourceType := range []string{
		resourcedependency.ResourceTypeGroup,
		resourcedependency.ResourceTypeResourceServer,
		"unknown",
	} {
		s.Run(resourceType, func() {
			deleted, err := s.service.CascadeDeleteDependencies(context.Background(), resourceType, "id-1")

			s.NoError(err)
			s.Zero(deleted)
		})
	}
	s.mockStore.AssertNotCalled(s.T(), "DeleteConsentsByEntity", mock.Anything, mock.Anything)
}

func (s *ConsentServiceTestSuite) TestCascadeDeleteDependencies_StoreError() {
	storeErr := errors.New("boom")
	s.mockStore.EXPECT().DeleteConsentsByEntity(mock.Anything, "user1").Return(int64(0), storeErr).Once()

	deleted, err := s.service.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeUser, "user1")

	s.ErrorIs(err, storeErr)
	s.Zero(deleted)
}

func (s *ConsentServiceTestSuite) TestCascadeDeleteDependencies_CommitError() {
	commitErr := errors.New("commit failed")
	tx := transactionmock.NewTransactionerMock(s.T())
	tx.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, txFunc func(context.Context) error) error {
			s.NoError(txFunc(ctx))
			return commitErr
		}).Once()
	s.service.transactioner = tx
	s.mockStore.EXPECT().DeleteConsentsByEntity(mock.Anything, "user1").Return(int64(1), nil).Once()

	deleted, err := s.service.CascadeDeleteDependencies(
		context.Background(), resourcedependency.ResourceTypeUser, "user1")

	s.ErrorIs(err, commitErr)
	s.Zero(deleted)
}
