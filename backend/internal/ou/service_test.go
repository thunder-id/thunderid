// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

// stubDependencyRegistry is a minimal resourcedependency.Registry for delete tests.
type stubDependencyRegistry struct {
	resp *resourcedependency.DependenciesResponse
	err  error
}

func (s *stubDependencyRegistry) RegisterProvider(resourcedependency.Provider) {}

func (s *stubDependencyRegistry) GetDependencies(
	context.Context, string, string) (*resourcedependency.DependenciesResponse, error) {
	return s.resp, s.err
}

func (s *stubDependencyRegistry) CascadeDelete(context.Context, string, string) (int, error) {
	return 0, nil
}

func (s *stubDependencyRegistry) SuspensionDependents(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (s *stubDependencyRegistry) ValidateReferenceUpdate(
	context.Context, string, string) *tidcommon.ServiceError {
	return nil
}

func (s *stubDependencyRegistry) HasDependenciesInOU(_ context.Context, _, _, _ string) (bool, error) {
	return false, nil
}

type OrganizationUnitServiceTestSuite struct {
	suite.Suite
}

var testParentID = "parent"
var testOUID = "ou-1"
var testMidID = "mid-1"
var testGrandID = "grand"

func TestOUService_OrganizationUnitServiceTestSuite_Run(t *testing.T) {
	suite.Run(t, new(OrganizationUnitServiceTestSuite))
}

func (suite *OrganizationUnitServiceTestSuite) SetupTest() {
	// Initialize server runtime with declarative mode disabled by default
	config.ResetServerRuntime()
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	_ = config.InitializeServerRuntime("/tmp/test", testConfig)
}

func (suite *OrganizationUnitServiceTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

type ouListExpectations struct {
	totalResults int
	count        int
	startIndex   int
	handles      []string
	linkRels     []string
	linkHrefs    []string
}

type pathListTestConfig[Resp any] struct {
	invalidPath    string
	validPath      string
	validPathSlice []string
	limit          int
	offset         int
	setupSuccess   func(*organizationUnitStoreInterfaceMock)
	assertSuccess  func(Resp)
	invoke         func(*organizationUnitService, string, int, int) (Resp, *tidcommon.ServiceError)
}

type pathListInvoker[Resp any] func(*organizationUnitService, string, int, int) (Resp, *tidcommon.ServiceError)

// runOUPathListTests de-duplicates the repeated path-based list scenarios across children/users/groups.
func runOUPathListTests[Resp any](suite *OrganizationUnitServiceTestSuite, cfg pathListTestConfig[Resp]) {
	suite.Run("invalid path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := cfg.invoke(service, cfg.invalidPath, cfg.limit, cfg.offset)

		suite.Require().Nil(resp)
		suite.Require().Equal(ErrorInvalidHandlePath, *err)
		store.AssertNumberOfCalls(suite.T(), "GetOrganizationUnitByPath", 0)
	})

	suite.Run("not found", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, cfg.validPathSlice).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		resp, err := cfg.invoke(service, cfg.validPath, cfg.limit, cfg.offset)

		suite.Require().Nil(resp)
		suite.Require().Equal(ErrorOrganizationUnitNotFound, *err)
	})

	suite.Run("store error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, cfg.validPathSlice).
			Return(OrganizationUnit{}, errors.New("boom")).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		resp, err := cfg.invoke(service, cfg.validPath, cfg.limit, cfg.offset)

		suite.Require().Nil(resp)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("success", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		if cfg.setupSuccess != nil {
			cfg.setupSuccess(store)
		}

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		resp, err := cfg.invoke(service, cfg.validPath, cfg.limit, cfg.offset)

		suite.Require().Nil(err)
		if cfg.assertSuccess != nil {
			cfg.assertSuccess(resp)
		} else {
			suite.Require().NotNil(resp)
		}
	})
}

func setupDefaultPathSuccess(
	store *organizationUnitStoreInterfaceMock,
	limit, offset int,
	listMethod string,
	listReturn interface{},
	countMethod string,
	countReturn interface{},
	extraArgs ...interface{},
) {
	store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
		Return(OrganizationUnit{ID: "ou-1"}, nil).
		Once()
	store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
		Return(true, nil).
		Once()
	listArgs := append([]interface{}{mock.Anything, "ou-1", limit, offset}, extraArgs...)
	store.On(listMethod, listArgs...).
		Return(listReturn, nil).
		Once()
	countArgs := append([]interface{}{mock.Anything, "ou-1"}, extraArgs...)
	store.On(countMethod, countArgs...).
		Return(countReturn, nil).
		Once()
}

func newDefaultPathListConfig[Resp any](
	invalidPath string,
	limit, offset int,
	listMethod string,
	listReturn interface{},
	countMethod string,
	countReturn interface{},
	assert func(Resp),
	invoker pathListInvoker[Resp],
	extraListArgs ...interface{},
) pathListTestConfig[Resp] {
	return pathListTestConfig[Resp]{
		invalidPath:    invalidPath,
		validPath:      "root",
		validPathSlice: []string{"root"},
		limit:          limit,
		offset:         offset,
		setupSuccess: func(store *organizationUnitStoreInterfaceMock) {
			setupDefaultPathSuccess(
				store, limit, offset, listMethod, listReturn,
				countMethod, countReturn, extraListArgs...)
		},
		assertSuccess: assert,
		invoke:        invoker,
	}
}

func invokeChildrenByPath(
	service *organizationUnitService,
	path string,
	limit, offset int,
) (*OrganizationUnitListResponse, *tidcommon.ServiceError) {
	return service.GetOrganizationUnitChildrenByPath(context.Background(), path, limit, offset, nil)
}

func (suite *OrganizationUnitServiceTestSuite) newService(
	store *organizationUnitStoreInterfaceMock,
	authzService *sysauthzmock.SystemAuthorizationServiceInterfaceMock,
) *organizationUnitService {
	return suite.newServiceWithResolvers(store, authzService, nil, nil)
}

func (suite *OrganizationUnitServiceTestSuite) newServiceWithResolvers(
	store *organizationUnitStoreInterfaceMock,
	authzService *sysauthzmock.SystemAuthorizationServiceInterfaceMock,
	userResolver OUUserResolver,
	groupResolver OUGroupResolver,
) *organizationUnitService {
	mtx := new(mockTransactioner)
	mtx.On("Transact", mock.Anything, mock.Anything).Return(nil).Maybe()
	return &organizationUnitService{
		ouStore:       store,
		authzService:  authzService,
		transactioner: mtx,
		userResolver:  userResolver,
		groupResolver: groupResolver,
		bus:           discardingBus{},
		entityStore:   newUntypedOUEntityStore(suite.T()),
	}
}

func (suite *OrganizationUnitServiceTestSuite) newServiceWithRoleResolver(
	store *organizationUnitStoreInterfaceMock,
	authzService *sysauthzmock.SystemAuthorizationServiceInterfaceMock,
	roleResolver OURoleResolver,
) *organizationUnitService {
	mtx := new(mockTransactioner)
	mtx.On("Transact", mock.Anything, mock.Anything).Return(nil).Maybe()
	return &organizationUnitService{
		ouStore:       store,
		authzService:  authzService,
		transactioner: mtx,
		roleResolver:  roleResolver,
		bus:           discardingBus{},
		entityStore:   newUntypedOUEntityStore(suite.T()),
	}
}

// newUntypedOUEntityStore returns an entity store for organization units that have no type.
func newUntypedOUEntityStore(t interface {
	mock.TestingT
	Cleanup(func())
}) *OUEntityStoreMock {
	entityStore := NewOUEntityStoreMock(t)
	entityStore.On("GetOUEntity", mock.Anything, mock.Anything).Return("", json.RawMessage(nil), nil).Maybe()
	return entityStore
}

type mockTransactioner struct {
	mock.Mock
}

func (m *mockTransactioner) Transact(ctx context.Context, fn func(context.Context) error) error {
	args := m.Called(ctx, fn)
	if args.Get(0) == nil {
		return fn(ctx)
	}
	return args.Error(0)
}

func newAllowAllAuthz(t interface {
	mock.TestingT
	Cleanup(func())
}) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
		Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).Maybe()
	authzMock.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment}).Maybe()
	return authzMock
}

func (suite *OrganizationUnitServiceTestSuite) assertOUListResponse(
	resp *OrganizationUnitListResponse,
	expected *ouListExpectations,
) {
	suite.Require().NotNil(resp)
	suite.Require().Equal(expected.totalResults, resp.TotalResults)
	suite.Require().Equal(expected.count, resp.Count)
	suite.Require().Equal(expected.startIndex, resp.StartIndex)
	suite.Require().Len(resp.OrganizationUnits, len(expected.handles))
	for idx, handle := range expected.handles {
		suite.Require().Equal(handle, resp.OrganizationUnits[idx].Handle)
	}
	suite.Require().Len(resp.Links, len(expected.linkRels))
	for idx := range expected.linkRels {
		suite.Require().Equal(expected.linkRels[idx], resp.Links[idx].Rel)
		suite.Require().Equal(expected.linkHrefs[idx], resp.Links[idx].Href)
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitList() {
	testCases := []struct {
		name       string
		limit      int
		offset     int
		filterExpr *tidcommon.FilterGroup
		setup      func(*organizationUnitStoreInterfaceMock)
		wantErr    *tidcommon.ServiceError
		wantResult *ouListExpectations
	}{
		{
			name:   "success",
			limit:  2,
			offset: 1,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).
					Return(3, nil).
					Once()
				store.On("GetOrganizationUnitList", mock.Anything, 2, 1, mock.Anything).
					Return([]OrganizationUnitBasic{
						{ID: "ou-1", Handle: "root", Name: "Root"},
						{ID: "ou-2", Handle: "child", Name: "Child"},
					}, nil).
					Once()
			},
			wantResult: &ouListExpectations{
				totalResults: 3,
				count:        2,
				startIndex:   2,
				handles:      []string{"root", "child"},
				linkRels:     []string{"first", "prev", "last"},
				linkHrefs: []string{
					"/organization-units?offset=0&limit=2",
					"/organization-units?offset=0&limit=2",
					"/organization-units?offset=2&limit=2",
				},
			},
		},
		{
			name:    "invalid pagination",
			limit:   0,
			offset:  0,
			wantErr: &ErrorInvalidLimit,
		},
		{
			name:   "invalid filter attribute",
			limit:  5,
			offset: 0,
			filterExpr: &tidcommon.FilterGroup{Clauses: []tidcommon.FilterClause{
				{Expr: tidcommon.FilterExpression{Attribute: "id", Operator: tidcommon.OperatorEq, Value: "ou-1"}},
			}},
			wantErr: &ErrorInvalidFilter,
		},
		{
			name:   "count failure",
			limit:  5,
			offset: 0,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).
					Return(0, errors.New("count failed")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:   "list failure",
			limit:  5,
			offset: 0,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).
					Return(10, nil).
					Once()
				store.On("GetOrganizationUnitList", mock.Anything, 5, 0, mock.Anything).
					Return(nil, errors.New("list failed")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.setup != nil {
				tc.setup(store)
			}

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			resp, err := service.GetOrganizationUnitList(context.Background(), tc.limit, tc.offset, tc.filterExpr)

			if tc.wantErr != nil {
				suite.Require().Nil(resp)
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.assertOUListResponse(resp, tc.wantResult)
			}

			if tc.wantErr == &ErrorInvalidLimit || tc.wantErr == &ErrorInvalidFilter {
				store.AssertNumberOfCalls(suite.T(), "GetOrganizationUnitListCount", 0)
			}
			store.AssertExpectations(suite.T())
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationOUList() {
	rootList := []OrganizationUnitBasic{{ID: "ou-1", Handle: "root", Name: "Root"}}

	suite.Run("leaves out the organization units of a project by default", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountOutsideProjects", mock.Anything, mock.Anything).Return(1, nil).Once()
		store.On("GetOrganizationUnitListOutsideProjects", mock.Anything, 10, 0, mock.Anything).
			Return(rootList, nil).Once()
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))
		service.projectRequired = false

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, false)

		suite.Require().Nil(err)
		suite.Equal(1, resp.TotalResults)
		suite.Equal(rootList, resp.OrganizationUnits)
		store.AssertNotCalled(suite.T(), "GetOrganizationUnitListCount", mock.Anything, mock.Anything)
	})

	suite.Run("lists every organization unit where projects are required", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).Return(1, nil).Once()
		store.On("GetOrganizationUnitList", mock.Anything, 10, 0, mock.Anything).Return(rootList, nil).Once()
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, false)

		suite.Require().Nil(err)
		suite.Equal(rootList, resp.OrganizationUnits)
		store.AssertNotCalled(suite.T(), "GetOrganizationUnitListCountOutsideProjects", mock.Anything, mock.Anything)
	})

	suite.Run("lists every organization unit with includeAll", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).Return(3, nil).Once()
		store.On("GetOrganizationUnitList", mock.Anything, 1, 1, mock.Anything).Return(rootList, nil).Once()
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))
		service.projectRequired = false

		resp, err := service.GetOrganizationOUList(context.Background(), 1, 1, nil, true)

		suite.Require().Nil(err)
		suite.Equal(3, resp.TotalResults)
		suite.Require().NotEmpty(resp.Links)
		for _, link := range resp.Links {
			suite.Contains(link.Href, "includeAll=true")
		}
	})

	suite.Run("leaves out project organization units on a deployment without a project checker", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountOutsideProjects", mock.Anything, mock.Anything).Return(1, nil).Once()
		store.On("GetOrganizationUnitListOutsideProjects", mock.Anything, 10, 0, mock.Anything).
			Return(rootList, nil).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, false)

		suite.Require().Nil(err)
		suite.Equal(rootList, resp.OrganizationUnits)
		store.AssertNotCalled(suite.T(), "GetOrganizationUnitListCount", mock.Anything, mock.Anything)
	})

	suite.Run("lists every organization unit with includeAll on a deployment without a project checker", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).Return(1, nil).Once()
		store.On("GetOrganizationUnitList", mock.Anything, 10, 0, mock.Anything).Return(rootList, nil).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, true)

		suite.Require().Nil(err)
		suite.Equal(rootList, resp.OrganizationUnits)
	})

	suite.Run("a caller limited to some organization units lists those units", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		projectUnit := []OrganizationUnitBasic{{ID: "ou-p", Handle: "shop", Name: "Shop", ProjectID: "project-1"}}
		store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-p"}).Return(projectUnit, nil).Once()
		authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
			Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{"ou-p"}}, nil).Once()
		service := suite.newService(store, authz)
		service.SetProjectChecker(newProjectCheckerMock(suite.T()))

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, false)

		suite.Require().Nil(err)
		suite.Equal(projectUnit, resp.OrganizationUnits)
	})

	suite.Run("count failure", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountOutsideProjects", mock.Anything, mock.Anything).
			Return(0, errors.New("count failed")).Once()
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))
		service.projectRequired = false

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, false)

		suite.Nil(resp)
		suite.Require().NotNil(err)
		suite.Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("list failure", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountOutsideProjects", mock.Anything, mock.Anything).Return(2, nil).Once()
		store.On("GetOrganizationUnitListOutsideProjects", mock.Anything, 10, 0, mock.Anything).
			Return(nil, ErrResultLimitExceededInCompositeMode).Once()
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))
		service.projectRequired = false

		resp, err := service.GetOrganizationOUList(context.Background(), 10, 0, nil, false)

		suite.Nil(resp)
		suite.Require().NotNil(err)
		suite.Equal(ErrorResultLimitExceeded, *err)
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_SetResolvers() {
	service := &organizationUnitService{bus: discardingBus{}}

	userResolver := new(OUUserResolverMock)
	groupResolver := new(OUGroupResolverMock)

	service.SetOUUserResolver(userResolver)
	service.SetOUGroupResolver(groupResolver)

	suite.Require().Equal(userResolver, service.userResolver)
	suite.Require().Equal(groupResolver, service.groupResolver)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_CreateOrganizationUnit() {
	parentID := testParentOUID
	validRequest := OrganizationUnitRequestWithID{
		Handle:      "finance",
		Name:        "Finance",
		Description: "desc",
	}

	testCases := []struct {
		name    string
		request OrganizationUnitRequestWithID
		setup   func(*organizationUnitStoreInterfaceMock)
		wantErr *tidcommon.ServiceError
	}{
		{
			name:    "invalid name",
			request: OrganizationUnitRequestWithID{Handle: "handle", Name: "  "},
			wantErr: &ErrorInvalidRequestFormat,
		},
		{
			name:    "invalid handle",
			request: OrganizationUnitRequestWithID{Handle: " ", Name: "Finance"},
			wantErr: &ErrorInvalidRequestFormat,
		},
		{
			name: "parent existence check error",
			request: OrganizationUnitRequestWithID{
				Handle: "finance",
				Name:   "Finance",
				Parent: &parentID,
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, parentID).
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "parent not found",
			request: OrganizationUnitRequestWithID{
				Handle: "finance",
				Name:   "Finance",
				Parent: &parentID,
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, parentID).
					Return(false, nil).
					Once()
			},
			wantErr: &ErrorParentOrganizationUnitNotFound,
		},
		{
			name:    "name conflict error",
			request: validRequest,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(true, nil).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNameConflict,
		},
		{
			name:    "name conflict check failure",
			request: validRequest,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, errors.New("name check failed")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:    "handle conflict",
			request: validRequest,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(true, nil).
					Once()
			},
			wantErr: &ErrorOrganizationUnitHandleConflict,
		},
		{
			name:    "handle conflict check failure",
			request: validRequest,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(false, errors.New("handle check failed")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:    "create failure",
			request: validRequest,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CreateOrganizationUnit", mock.Anything, mock.AnythingOfType("OrganizationUnit")).
					Return(errors.New("insert failed")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:    "success",
			request: validRequest,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CreateOrganizationUnit", mock.Anything,
					mock.MatchedBy(func(ou OrganizationUnit) bool {
						return ou.Name == "Finance" && ou.Handle == "finance"
					})).
					Return(nil).
					Once()
			},
		},
		{
			name: "success with design fields",
			request: OrganizationUnitRequestWithID{
				Handle:                    "finance",
				Name:                      "Finance",
				ThemeID:                   "theme-123",
				LayoutID:                  "layout-456",
				AuthFlowID:                "auth-flow-123",
				RegistrationFlowID:        "reg-flow-123",
				IsRegistrationFlowEnabled: true,
				RecoveryFlowID:            "recovery-flow-123",
				IsRecoveryFlowEnabled:     true,
				SignOutFlowID:             "signout-flow-123",
				LogoURL:                   "https://example.com/logo.png",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(false, nil).
					Once()
				store.On("CreateOrganizationUnit", mock.Anything,
					mock.MatchedBy(func(ou OrganizationUnit) bool {
						return ou.Name == "Finance" && ou.Handle == "finance" &&
							ou.ThemeID == "theme-123" && ou.LayoutID == "layout-456" &&
							ou.AuthFlowID == "auth-flow-123" &&
							ou.RegistrationFlowID == "reg-flow-123" &&
							ou.IsRegistrationFlowEnabled &&
							ou.RecoveryFlowID == "recovery-flow-123" &&
							ou.IsRecoveryFlowEnabled &&
							ou.SignOutFlowID == "signout-flow-123" &&
							ou.LogoURL == "https://example.com/logo.png"
					})).
					Return(nil).
					Once()
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.setup != nil {
				tc.setup(store)
			}

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			result, err := service.CreateOrganizationUnit(context.Background(), tc.request)

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().Equal(tc.request.Name, result.Name)
				suite.Require().Equal(tc.request.Handle, result.Handle)
				suite.Require().NotEmpty(result.ID)
			}

			if tc.wantErr == &ErrorInvalidRequestFormat {
				store.AssertNumberOfCalls(suite.T(), "CheckOrganizationUnitNameConflict", 0)
			}
			store.AssertExpectations(suite.T())
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnit() {
	testCases := []struct {
		name         string
		setup        func(*organizationUnitStoreInterfaceMock)
		wantErr      *tidcommon.ServiceError
		wantReadOnly bool
	}{
		{
			name: "success",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(OrganizationUnit{ID: "ou-1", Name: "Root"}, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
			},
		},
		{
			name: "success declarative organization unit is read-only",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(OrganizationUnit{ID: "ou-1", Name: "Root"}, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(true).
					Once()
			},
			wantReadOnly: true,
		},
		{
			name: "not found",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name: "store error",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(OrganizationUnit{}, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			tc.setup(store)

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			result, err := service.GetOrganizationUnit(context.Background(), "ou-1")

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().Equal("ou-1", result.ID)
				suite.Require().Equal(tc.wantReadOnly, result.IsReadOnly)
			}
		})
	}
}

// A handle path that names no organization unit is refused, as a path out of reach is, for a caller confined to the
// organization unit its token names, so a path tells it nothing about units outside its reach. A caller holding the
// system root permission, or one the deployment does not confine, is told the unit is not found.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_PathNamingNoUnitForAConfinedCaller() {
	security.ForEachPermissionPlaneForTest(func(plane string) {
		if plane != "DataPlane" {
			return
		}
		confined := func(permissions ...string) context.Context {
			return security.WithSecurityContextTest(context.Background(),
				security.NewSecurityContextForTest("admin-1", "ou-1", "", permissions, nil))
		}
		tests := []struct {
			name     string
			ctx      context.Context
			boundary sysauthz.BoundaryType
			want     tidcommon.ServiceError
		}{
			{name: "org in a unit", ctx: confined("org"), boundary: sysauthz.BoundaryTypeOU,
				want: tidcommon.ErrorUnauthorized},
			{name: "system in a unit", ctx: confined("system"), boundary: sysauthz.BoundaryTypeOU,
				want: ErrorOrganizationUnitNotFound},
			{name: "runtime", ctx: security.WithRuntimeContext(confined("org")), boundary: sysauthz.BoundaryTypeOU,
				want: ErrorOrganizationUnitNotFound},
			{name: "deployment boundary", ctx: confined("org"), boundary: sysauthz.BoundaryTypeDeployment,
				want: ErrorOrganizationUnitNotFound},
		}
		for _, tc := range tests {
			suite.Run(tc.name, func() {
				store := newOrganizationUnitStoreInterfaceMock(suite.T())
				store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root", "gone"}).
					Return(OrganizationUnit{}, ErrOrganizationUnitNotFound)
				authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
				authz.On("GetBoundary", mock.Anything).
					Return(sysauthz.Boundary{Type: tc.boundary, OUID: "ou-1"}).Maybe()
				service := suite.newService(store, authz)

				_, err := service.GetOrganizationUnitByPath(tc.ctx, "root/gone")
				suite.Require().NotNil(err)
				suite.Equal(tc.want.Code, err.Code)

				_, err = service.GetOrganizationUnitChildrenByPath(tc.ctx, "root/gone", 10, 0, nil)
				suite.Require().NotNil(err)
				suite.Equal(tc.want.Code, err.Code)
			})
		}
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitByPath() {
	testCases := []struct {
		name         string
		path         string
		setup        func(*organizationUnitStoreInterfaceMock)
		wantErr      *tidcommon.ServiceError
		wantReadOnly bool
	}{
		{
			name:    "invalid path",
			path:    "   ",
			wantErr: &ErrorInvalidHandlePath,
		},
		{
			name: "not found",
			path: "/root/child/",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.
					On("GetOrganizationUnitByPath", mock.Anything, []string{"root", "child"}).
					Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name: "store error",
			path: "root",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
					Return(OrganizationUnit{}, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "success",
			path: "root",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
					Return(OrganizationUnit{ID: "ou-1", Handle: "root"}, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
			},
		},
		{
			name: "success declarative organization unit is read-only",
			path: "root",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
					Return(OrganizationUnit{ID: "ou-1", Handle: "root"}, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(true).
					Once()
			},
			wantReadOnly: true,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.setup != nil {
				tc.setup(store)
			}

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			result, err := service.GetOrganizationUnitByPath(context.Background(), tc.path)

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().Equal("ou-1", result.ID)
				suite.Require().Equal(tc.wantReadOnly, result.IsReadOnly)
			}

			if tc.wantErr == &ErrorInvalidHandlePath {
				store.AssertNumberOfCalls(suite.T(), "GetOrganizationUnitByPath", 0)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_IsOrganizationUnitExists() {
	testCases := []struct {
		name    string
		setup   func(*organizationUnitStoreInterfaceMock)
		wantErr *tidcommon.ServiceError
		want    bool
	}{
		{
			name: "success",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).
					Once()
			},
			want: true,
		},
		{
			name: "store error",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			tc.setup(store)

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			result, err := service.IsOrganizationUnitExists(context.Background(), "ou-1")

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().Equal(tc.want, result)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_IsParent() {
	parentID := "parent-1"
	childID := "child-1"

	suite.Run("returns true when IDs are equal", func() {
		service := suite.newService(newOrganizationUnitStoreInterfaceMock(suite.T()), newAllowAllAuthz(suite.T()))

		result, err := service.IsParent(context.Background(), parentID, parentID)

		suite.Require().True(result)
		suite.Require().Nil(err)
	})

	suite.Run("returns true for direct parent", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, childID).
			Return(OrganizationUnit{ID: childID, Parent: &parentID}, nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		result, err := service.IsParent(context.Background(), parentID, childID)

		suite.Require().True(result)
		suite.Require().Nil(err)
	})

	suite.Run("returns true for ancestor", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, childID).
			Return(OrganizationUnit{ID: childID, Parent: &testMidID}, nil).
			Once()
		store.On("GetOrganizationUnit", mock.Anything, "mid-1").
			Return(OrganizationUnit{ID: "mid-1", Parent: &parentID}, nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		result, err := service.IsParent(context.Background(), parentID, childID)

		suite.Require().True(result)
		suite.Require().Nil(err)
	})

	suite.Run("returns false when parent not in hierarchy", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, childID).
			Return(OrganizationUnit{ID: childID, Parent: &testMidID}, nil).
			Once()
		store.On("GetOrganizationUnit", mock.Anything, "mid-1").
			Return(OrganizationUnit{ID: "mid-1"}, nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		result, err := service.IsParent(context.Background(), parentID, childID)

		suite.Require().False(result)
		suite.Require().Nil(err)
	})

	suite.Run("returns error when child not found", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, childID).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		result, err := service.IsParent(context.Background(), parentID, childID)

		suite.Require().False(result)
		suite.Require().Equal(ErrorOrganizationUnitNotFound, *err)
	})

	suite.Run("returns error on store failure", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, childID).
			Return(OrganizationUnit{}, errors.New("boom")).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		result, err := service.IsParent(context.Background(), parentID, childID)

		suite.Require().False(result)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_UpdateOrganizationUnit() {
	parentID := testParentID
	tests := []struct {
		name    string
		id      string
		request OrganizationUnitRequestWithID
		setup   func(*organizationUnitStoreInterfaceMock)
		wantErr *tidcommon.ServiceError
		assert  func(OrganizationUnit)
	}{
		{
			name: "success",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle:      "root",
				Name:        "Root",
				Description: "updated",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{
					ID:          "ou-1",
					Handle:      "root",
					Name:        "Root",
					Description: "old",
				}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("UpdateOrganizationUnit", mock.Anything, mock.Anything).
					Return(nil).
					Once()
			},
			assert: func(ou OrganizationUnit) {
				suite.Equal("updated", ou.Description)
			},
		},
		{
			name: "success with design fields",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle:                    "root",
				Name:                      "Root",
				ThemeID:                   "theme-new",
				LayoutID:                  "layout-new",
				AuthFlowID:                "auth-flow-new",
				RegistrationFlowID:        "reg-flow-new",
				IsRegistrationFlowEnabled: true,
				RecoveryFlowID:            "recovery-flow-new",
				IsRecoveryFlowEnabled:     true,
				SignOutFlowID:             "signout-flow-new",
				LogoURL:                   "https://example.com/new-logo.png",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{
					ID:                        "ou-1",
					Handle:                    "root",
					Name:                      "Root",
					ThemeID:                   "theme-old",
					LayoutID:                  "layout-old",
					AuthFlowID:                "auth-flow-old",
					RegistrationFlowID:        "reg-flow-old",
					IsRegistrationFlowEnabled: false,
					RecoveryFlowID:            "recovery-flow-old",
					IsRecoveryFlowEnabled:     false,
					SignOutFlowID:             "signout-flow-old",
					LogoURL:                   "https://example.com/old-logo.png",
				}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("UpdateOrganizationUnit", mock.Anything, mock.Anything).
					Return(nil).
					Once()
			},
			assert: func(ou OrganizationUnit) {
				suite.Equal("theme-new", ou.ThemeID)
				suite.Equal("layout-new", ou.LayoutID)
				suite.Equal("auth-flow-new", ou.AuthFlowID)
				suite.Equal("reg-flow-new", ou.RegistrationFlowID)
				suite.True(ou.IsRegistrationFlowEnabled)
				suite.Equal("recovery-flow-new", ou.RecoveryFlowID)
				suite.True(ou.IsRecoveryFlowEnabled)
				suite.Equal("signout-flow-new", ou.SignOutFlowID)
				suite.Equal("https://example.com/new-logo.png", ou.LogoURL)
			},
		},
		{
			name: "not found on fetch",
			id:   "missing",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnit", mock.Anything, "missing").
					Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name: "fetch failure",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(OrganizationUnit{}, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "invalid handle",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: " ",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
			},
			wantErr: &ErrorInvalidRequestFormat,
		},
		{
			name: "parent existence check failure",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
				Parent: &parentID,
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("IsOrganizationUnitExists", mock.Anything, parentID).
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "parent not found",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
				Parent: &parentID,
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("IsOrganizationUnitExists", mock.Anything, parentID).
					Return(false, nil).
					Once()
			},
			wantErr: &ErrorParentOrganizationUnitNotFound,
		},
		{
			name: "circular dependency",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
				Parent: &testOUID,
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).
					Once()
			},
			wantErr: &ErrorCircularDependency,
		},
		{
			name: "name conflict",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Finance",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(true, nil).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNameConflict,
		},
		{
			name: "name conflict check failure",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Finance",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "handle conflict",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "finance",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(true, nil).
					Once()
			},
			wantErr: &ErrorOrganizationUnitHandleConflict,
		},
		{
			name: "handle conflict check failure",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "finance",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "update returns not found",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("UpdateOrganizationUnit", mock.Anything, mock.AnythingOfType("OrganizationUnit")).
					Return(ErrOrganizationUnitNotFound).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name: "update failure",
			id:   "ou-1",
			request: OrganizationUnitRequestWithID{
				Handle: "root",
				Name:   "Root",
			},
			setup: func(store *organizationUnitStoreInterfaceMock) {
				existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
				store.On("GetOrganizationUnit", mock.Anything, "ou-1").
					Return(existing, nil).
					Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).
					Once()
				store.On("UpdateOrganizationUnit", mock.Anything, mock.AnythingOfType("OrganizationUnit")).
					Return(errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
	}

	for _, tc := range tests {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.setup != nil {
				tc.setup(store)
			}

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			result, err := service.UpdateOrganizationUnit(context.Background(), tc.id, tc.request)

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				if tc.assert != nil {
					tc.assert(result)
				}
			}

			store.AssertExpectations(suite.T())
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_UpdateOrganizationUnitByPath() {
	request := OrganizationUnitRequestWithID{Handle: "root", Name: "Root"}

	suite.Run("invalid path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.UpdateOrganizationUnitByPath(context.Background(), "   ", request)

		suite.Require().Equal(ErrorInvalidHandlePath, *err)
		store.AssertNumberOfCalls(suite.T(), "GetOrganizationUnitByPath", 0)
	})

	suite.Run("not found", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		_, err := service.UpdateOrganizationUnitByPath(context.Background(), "root", request)

		suite.Require().Equal(ErrorOrganizationUnitNotFound, *err)
	})

	suite.Run("get by path error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, errors.New("boom")).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		_, err := service.UpdateOrganizationUnitByPath(context.Background(), "root", request)

		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("success", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(existing, nil).
			Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
			Return(false).
			Twice() // Called in UpdateOrganizationUnitByPath and updateOUInternal
		store.On("UpdateOrganizationUnit", mock.Anything, mock.AnythingOfType("OrganizationUnit")).
			Return(nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		result, err := service.UpdateOrganizationUnitByPath(context.Background(), "root", request)

		suite.Require().Nil(err)
		suite.Require().Equal("ou-1", result.ID)
	})

	suite.Run("declarative resource cannot be updated", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		existing := OrganizationUnit{ID: "ou-1", Handle: "root", Name: "Root"}
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(existing, nil).
			Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
			Return(true).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		_, err := service.UpdateOrganizationUnitByPath(context.Background(), "root", request)

		suite.Require().Equal(ErrorCannotModifyDeclarativeResource, *err)
		store.AssertNumberOfCalls(suite.T(), "UpdateOrganizationUnit", 0)
	})
}

// blockingDeps builds a dependency response containing a single restrict usage.
func blockingDeps() *resourcedependency.DependenciesResponse {
	total := 1
	return &resourcedependency.DependenciesResponse{
		TotalResults: &total,
		Count:        1,
		Usages: []resourcedependency.ResourceDependency{{
			ResourceType:     resourcedependency.ResourceTypeUser,
			ID:               "user-1",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		}},
	}
}

// emptyDeps builds a dependency response with no usages.
func emptyDeps() *resourcedependency.DependenciesResponse {
	total := 0
	return &resourcedependency.DependenciesResponse{TotalResults: &total}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_DeleteOrganizationUnit() {
	testCases := []struct {
		name     string
		setup    func(*organizationUnitStoreInterfaceMock)
		registry resourcedependency.Registry
		wantErr  *tidcommon.ServiceError
	}{
		{
			name: "existence check error",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "not found",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, nil).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name: "has blocking dependencies",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).Once()
			},
			registry: &stubDependencyRegistry{resp: blockingDeps()},
			wantErr:  &ErrorCannotDeleteOrganizationUnit,
		},
		{
			name: "dependency data unavailable",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).Once()
			},
			registry: &stubDependencyRegistry{resp: &resourcedependency.DependenciesResponse{}},
			wantErr:  &tidcommon.InternalServerError,
		},
		{
			name: "delete failure",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).Once()
				store.On("DeleteOrganizationUnit", mock.Anything, "ou-1").
					Return(errors.New("boom")).Once()
			},
			registry: &stubDependencyRegistry{resp: emptyDeps()},
			wantErr:  &tidcommon.InternalServerError,
		},
		{
			name: "delete not found",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).Once()
				store.On("DeleteOrganizationUnit", mock.Anything, "ou-1").
					Return(ErrOrganizationUnitNotFound).Once()
			},
			registry: &stubDependencyRegistry{resp: emptyDeps()},
			wantErr:  &ErrorOrganizationUnitNotFound,
		},
		{
			name: "success",
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
				store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
					Return(false).Once()
				store.On("DeleteOrganizationUnit", mock.Anything, "ou-1").
					Return(nil).Once()
			},
			registry: &stubDependencyRegistry{resp: emptyDeps()},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			tc.setup(store)

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			if tc.registry != nil {
				service.SetDependencyRegistry(tc.registry)
			}
			err := service.DeleteOrganizationUnit(context.Background(), "ou-1")

			if tc.wantErr != nil {
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetResourceDependencies() {
	suite.Run("reports child organization units as restrict", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitChildrenList",
			mock.Anything, "ou-1", serverconst.MaxCompositeStoreRecords, 0, mock.Anything).
			Return([]OrganizationUnitBasic{{ID: "child-1", Name: "Child 1"}}, nil).Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		deps, err := service.GetResourceDependencies(
			context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

		suite.Require().NoError(err)
		suite.Require().Len(deps, 1)
		suite.Require().Equal(resourcedependency.ResourceTypeOU, deps[0].ResourceType)
		suite.Require().Equal("child-1", deps[0].ID)
		suite.Require().Equal(resourcedependency.BehaviorRestrict, deps[0].BehaviorOnDelete)
	})

	suite.Run("ignores non-organization-unit targets", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		deps, err := service.GetResourceDependencies(
			context.Background(), resourcedependency.ResourceTypeUser, "user-1")

		suite.Require().NoError(err)
		suite.Require().Empty(deps)
	})

	suite.Run("store error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitChildrenList",
			mock.Anything, "ou-1", serverconst.MaxCompositeStoreRecords, 0, mock.Anything).
			Return([]OrganizationUnitBasic(nil), errors.New("boom")).Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		deps, err := service.GetResourceDependencies(
			context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

		suite.Require().Error(err)
		suite.Require().Nil(deps)
	})
}

// The system organization unit is the one the configuration names, and it must exist.
// The project an organization unit belongs to is read without checking the caller's access.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitProjectID() {
	for name, tc := range map[string]struct {
		ou       OrganizationUnit
		storeErr error
		expected string
		err      *tidcommon.ServiceError
	}{
		"a unit in a project":  {ou: OrganizationUnit{ID: testOUID, ProjectID: testProjectID}, expected: testProjectID},
		"a unit in no project": {ou: OrganizationUnit{ID: testOUID}},
		"a unit that does not exist": {
			storeErr: ErrOrganizationUnitNotFound, err: &ErrorOrganizationUnitNotFound,
		},
		"a store error": {storeErr: errors.New("boom"), err: &tidcommon.InternalServerError},
	} {
		suite.Run(name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			store.On("GetOrganizationUnit", mock.Anything, testOUID).Return(tc.ou, tc.storeErr).Once()
			service := suite.newService(store, sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T()))

			projectID, err := service.GetOrganizationUnitProjectID(context.Background(), testOUID)

			suite.Equal(tc.err, err)
			suite.Equal(tc.expected, projectID)
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetSystemOUID() {
	for name, tc := range map[string]struct {
		systemOUID string
		exists     bool
		storeErr   error
		expectErr  bool
	}{
		"configured and present": {systemOUID: "ou-1", exists: true},
		"not configured":         {expectErr: true},
		"missing":                {systemOUID: "ou-1", expectErr: true},
		"store failure":          {systemOUID: "ou-1", storeErr: errors.New("boom"), expectErr: true},
	} {
		suite.Run(name, func() {
			config.ResetServerRuntime()
			cfg := &config.Config{}
			cfg.Server.SystemOUID = tc.systemOUID
			suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", cfg))
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.systemOUID != "" {
				store.On("IsOrganizationUnitExists", mock.Anything, tc.systemOUID).Return(tc.exists, tc.storeErr).Once()
			}
			service := suite.newService(store, newAllowAllAuthz(suite.T()))

			ouID, svcErr := service.GetSystemOUID(context.Background())

			if tc.expectErr {
				suite.Empty(ouID)
				suite.Equal(&tidcommon.InternalServerError, svcErr)
				return
			}
			suite.Nil(svcErr)
			suite.Equal(tc.systemOUID, ouID)
		})
	}
}

// The system organization unit cannot be deleted, by ID or by path, whatever depends on it.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_DeleteSystemOrganizationUnit() {
	config.ResetServerRuntime()
	cfg := &config.Config{}
	cfg.Server.SystemOUID = "ou-1"
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", cfg))

	suite.Run("by ID", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").Return(true, nil).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		service.SetDependencyRegistry(&stubDependencyRegistry{resp: emptyDeps()})

		err := service.DeleteOrganizationUnit(context.Background(), "ou-1")

		suite.Require().NotNil(err)
		suite.Equal(ErrorCannotDeleteSystemOU, *err)
		store.AssertNotCalled(suite.T(), "DeleteOrganizationUnit", mock.Anything, mock.Anything)
	})
	suite.Run("by path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"default"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").Return(false).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		service.SetDependencyRegistry(&stubDependencyRegistry{resp: emptyDeps()})

		err := service.DeleteOrganizationUnitByPath(context.Background(), "default")

		suite.Require().NotNil(err)
		suite.Equal(ErrorCannotDeleteSystemOU, *err)
		store.AssertNotCalled(suite.T(), "DeleteOrganizationUnit", mock.Anything, mock.Anything)
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_DeleteOrganizationUnitByPath() {
	suite.Run("invalid path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		err := service.DeleteOrganizationUnitByPath(context.Background(), "  ")

		suite.Require().Equal(ErrorInvalidHandlePath, *err)
		store.AssertNumberOfCalls(suite.T(), "GetOrganizationUnitByPath", 0)
	})

	suite.Run("not found", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		err := service.DeleteOrganizationUnitByPath(context.Background(), "root")

		suite.Require().Equal(ErrorOrganizationUnitNotFound, *err)
	})

	suite.Run("get by path error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, errors.New("boom")).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		err := service.DeleteOrganizationUnitByPath(context.Background(), "root")

		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("cannot delete - has blocking dependencies", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
			Return(false).Twice()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		service.SetDependencyRegistry(&stubDependencyRegistry{resp: blockingDeps()})
		err := service.DeleteOrganizationUnitByPath(context.Background(), "root")

		suite.Require().Equal(ErrorCannotDeleteOrganizationUnit, *err)
	})

	suite.Run("success", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
			Return(false).Twice()
		store.On("DeleteOrganizationUnit", mock.Anything, "ou-1").
			Return(nil).Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		service.SetDependencyRegistry(&stubDependencyRegistry{resp: emptyDeps()})
		err := service.DeleteOrganizationUnitByPath(context.Background(), "root")

		suite.Require().Nil(err)
	})

	suite.Run("declarative resource cannot be deleted", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").
			Return(true).Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		err := service.DeleteOrganizationUnitByPath(context.Background(), "root")

		suite.Require().Equal(ErrorCannotModifyDeclarativeResource, *err)
		store.AssertNumberOfCalls(suite.T(), "GetOrganizationUnitChildrenCount", 0)
		store.AssertNumberOfCalls(suite.T(), "DeleteOrganizationUnit", 0)
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitChildren() {
	testCases := []struct {
		name       string
		limit      int
		offset     int
		filterExpr *tidcommon.FilterGroup
		setup      func(*organizationUnitStoreInterfaceMock)
		wantErr    *tidcommon.ServiceError
		wantResult *ouListExpectations
	}{
		{
			name:    "invalid pagination",
			limit:   0,
			offset:  0,
			wantErr: &ErrorInvalidLimit,
		},
		{
			name:  "invalid filter attribute",
			limit: 5,
			filterExpr: &tidcommon.FilterGroup{Clauses: []tidcommon.FilterClause{
				{Expr: tidcommon.FilterExpression{Attribute: "id", Operator: tidcommon.OperatorEq, Value: "ou-1"}},
			}},
			wantErr: &ErrorInvalidFilter,
		},
		{
			name:  "ou not found",
			limit: 5,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, nil).
					Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name:  "existence check error",
			limit: 5,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "list failure",
			limit: 5,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).
					Once()
				store.On("GetOrganizationUnitChildrenList", mock.Anything, "ou-1", 5, 0, mock.Anything).
					Return(nil, errors.New("list fail")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "composite limit exceeded",
			limit: 5,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).
					Once()
				store.On("GetOrganizationUnitChildrenList", mock.Anything, "ou-1", 5, 0, mock.Anything).
					Return(nil, ErrResultLimitExceededInCompositeMode).
					Once()
			},
			wantErr: &ErrorResultLimitExceeded,
		},
		{
			name:  "count failure",
			limit: 5,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).
					Once()
				store.On("GetOrganizationUnitChildrenList", mock.Anything, "ou-1", 5, 0, mock.Anything).
					Return([]OrganizationUnitBasic{}, nil).
					Once()
				store.On("GetOrganizationUnitChildrenCount", mock.Anything, "ou-1", mock.Anything).
					Return(0, errors.New("count fail")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "success",
			limit: 2,
			setup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).
					Once()
				store.On("GetOrganizationUnitChildrenList", mock.Anything, "ou-1", 2, 0, mock.Anything).
					Return([]OrganizationUnitBasic{
						{ID: "child-1", Handle: "finance", Name: "Finance"},
					}, nil).
					Once()
				store.On("GetOrganizationUnitChildrenCount", mock.Anything, "ou-1", mock.Anything).
					Return(1, nil).
					Once()
			},
			wantResult: &ouListExpectations{
				totalResults: 1,
				count:        1,
				startIndex:   1,
				handles:      []string{"finance"},
				linkRels:     []string{},
				linkHrefs:    []string{},
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.setup != nil {
				tc.setup(store)
			}

			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			resp, err := service.GetOrganizationUnitChildren(
				context.Background(), "ou-1", tc.limit, tc.offset, tc.filterExpr,
			)

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.assertOUListResponse(resp, tc.wantResult)
				for _, child := range resp.OrganizationUnits {
					suite.Require().NotNil(child.Parent, "a child names the unit it was listed under")
					suite.Equal("ou-1", *child.Parent)
				}
			}

			if tc.wantErr == &ErrorInvalidLimit || tc.wantErr == &ErrorInvalidFilter {
				store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_validateOUHandle() {
	service := &organizationUnitService{bus: discardingBus{}}

	suite.Run("blank handle", func() {
		err := service.validateOUHandle("   ")
		suite.Require().Equal(ErrorInvalidRequestFormat, *err)
	})

	suite.Run("handle with slash", func() {
		err := service.validateOUHandle("root/child")
		suite.Require().Equal(ErrorInvalidRequestFormat, *err)
	})

	suite.Run("valid handle", func() {
		err := service.validateOUHandle("finance")
		suite.Require().Nil(err)
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitChildrenByPath() {
	config := newDefaultPathListConfig[*OrganizationUnitListResponse](
		" ",
		5,
		0,
		"GetOrganizationUnitChildrenList",
		[]OrganizationUnitBasic{},
		"GetOrganizationUnitChildrenCount",
		0,
		func(resp *OrganizationUnitListResponse) {
			suite.Require().NotNil(resp)
		},
		invokeChildrenByPath,
		mock.Anything, // filter arg
	)
	runOUPathListTests(suite, config)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsers() {
	testCases := []struct {
		name          string
		limit         int
		offset        int
		storeSetup    func(*organizationUnitStoreInterfaceMock)
		resolverSetup func(*OUUserResolverMock)
		nilResolver   bool
		wantErr       *tidcommon.ServiceError
	}{
		{
			name:    "invalid pagination",
			limit:   0,
			offset:  0,
			wantErr: &ErrorInvalidLimit,
		},
		{
			name:        "nil user resolver",
			limit:       5,
			nilResolver: true,
			wantErr:     &tidcommon.InternalServerError,
		},
		{
			name:  "not found",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, nil).Once()
			},
			wantErr: &ErrorOrganizationUnitNotFound,
		},
		{
			name:  "existence error",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(false, errors.New("boom")).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "list error",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
			},
			resolverSetup: func(ur *OUUserResolverMock) {
				ur.On("GetUserListByOUID", mock.Anything, "ou-1", 5, 0, false).
					Return([]User(nil), 0, errors.New("list")).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "success",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
			},
			resolverSetup: func(ur *OUUserResolverMock) {
				ur.On("GetUserListByOUID", mock.Anything, "ou-1", 5, 0, false).
					Return([]User{{ID: "user-1", IsOwnedByOU: true}, {ID: "user-2"}}, 2, nil).Once()
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.storeSetup != nil {
				tc.storeSetup(store)
			}

			var userRes OUUserResolver
			if !tc.nilResolver {
				mock := new(OUUserResolverMock)
				if tc.resolverSetup != nil {
					tc.resolverSetup(mock)
				}
				userRes = mock
			}

			service := suite.newServiceWithResolvers(
				store, newAllowAllAuthz(suite.T()), userRes, nil,
			)
			resp, err := service.GetOrganizationUnitUsers(context.Background(), "ou-1", tc.limit, tc.offset, false)

			if tc.wantErr != nil {
				suite.Require().Nil(resp)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().Equal(2, resp.TotalResults)
				suite.Require().Len(resp.Users, 2)
			}

			if tc.wantErr == &ErrorInvalidLimit {
				store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsers_WithDisplay() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
		Return(true, nil).Once()

	userRes := NewOUUserResolverMock(suite.T())
	userRes.On("GetUserListByOUID", mock.Anything, "ou-1", 5, 0, true).
		Return([]User{
			{ID: "user-1", Type: "employee", Display: "alice@example.com", IsOwnedByOU: true},
			{ID: "user-2", Type: "contractor", Display: "Bob Smith"},
		}, 2, nil).Once()

	service := suite.newServiceWithResolvers(
		store, newAllowAllAuthz(suite.T()), userRes, nil,
	)

	resp, err := service.GetOrganizationUnitUsers(context.Background(), "ou-1", 5, 0, true)
	suite.Require().Nil(err)
	suite.Require().Len(resp.Users, 2)
	suite.Equal("employee", resp.Users[0].Type)
	suite.Equal("alice@example.com", resp.Users[0].Display)
	suite.Equal("contractor", resp.Users[1].Type)
	suite.Equal("Bob Smith", resp.Users[1].Display)
	suite.True(resp.Users[0].IsOwnedByOU)
	suite.False(resp.Users[1].IsOwnedByOU)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsers_WithDisplay_FallbackToID() {
	// When the resolver cannot resolve a display attribute (schema error or attribute mismatch),
	// it falls back to the user ID. The OU service simply passes through whatever the resolver returns.
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
		Return(true, nil).Once()

	userRes := NewOUUserResolverMock(suite.T())
	userRes.On("GetUserListByOUID", mock.Anything, "ou-1", 5, 0, true).
		Return([]User{
			{ID: "user-1", Type: "employee", Display: "user-1"},
		}, 1, nil).Once()

	service := suite.newServiceWithResolvers(
		store, newAllowAllAuthz(suite.T()), userRes, nil,
	)

	resp, err := service.GetOrganizationUnitUsers(context.Background(), "ou-1", 5, 0, true)
	suite.Require().Nil(err)
	suite.Require().Len(resp.Users, 1)
	suite.Equal("user-1", resp.Users[0].Display)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsers_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Once()

	userRes := NewOUUserResolverMock(suite.T())
	service := suite.newServiceWithResolvers(store, authzMock, userRes, nil)

	resp, err := service.GetOrganizationUnitUsers(context.Background(), "ou-1", 5, 0, false)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Type, err.Type)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Error.DefaultValue, err.Error.DefaultValue)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.ErrorDescription.DefaultValue,
		err.ErrorDescription.DefaultValue)

	// Verify no store or resolver calls were made
	store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitGroups_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Once()

	groupRes := new(OUGroupResolverMock)
	service := suite.newServiceWithResolvers(store, authzMock, nil, groupRes)

	resp, err := service.GetOrganizationUnitGroups(context.Background(), "ou-1", 5, 0)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Type, err.Type)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Error.DefaultValue, err.Error.DefaultValue)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.ErrorDescription.DefaultValue,
		err.ErrorDescription.DefaultValue)

	store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsers_AuthzError() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, &tidcommon.ServiceError{
			Code:  "500",
			Error: tidcommon.I18nMessage{DefaultValue: "authz service unavailable"},
		}).Once()

	userRes := NewOUUserResolverMock(suite.T())
	service := suite.newServiceWithResolvers(store, authzMock, userRes, nil)

	resp, err := service.GetOrganizationUnitUsers(context.Background(), "ou-1", 5, 0, false)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.InternalServerError, *err)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitChildren_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Once()

	service := suite.newService(store, authzMock)

	resp, err := service.GetOrganizationUnitChildren(context.Background(), "ou-1", 5, 0, nil)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Type, err.Type)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Error.DefaultValue, err.Error.DefaultValue)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.ErrorDescription.DefaultValue,
		err.ErrorDescription.DefaultValue)

	store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitChildren_AuthzError() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, &tidcommon.ServiceError{
			Code:  "500",
			Error: tidcommon.I18nMessage{DefaultValue: "authz service unavailable"},
		}).Once()

	service := suite.newService(store, authzMock)

	resp, err := service.GetOrganizationUnitChildren(context.Background(), "ou-1", 5, 0, nil)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.InternalServerError, *err)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitGroups_AuthzError() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, &tidcommon.ServiceError{
			Code:  "500",
			Error: tidcommon.I18nMessage{DefaultValue: "authz service unavailable"},
		}).Once()

	groupRes := new(OUGroupResolverMock)
	service := suite.newServiceWithResolvers(store, authzMock, nil, groupRes)

	resp, err := service.GetOrganizationUnitGroups(context.Background(), "ou-1", 5, 0)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.InternalServerError, *err)
}

// runResolverPathListTests runs common path-based list tests for user/group resolver-backed endpoints.
func (suite *OrganizationUnitServiceTestSuite) runResolverPathListTests(
	invalidPath string,
	makeResolvers func() (OUUserResolver, OUGroupResolver),
	errorResolvers func() (OUUserResolver, OUGroupResolver),
	setupResolvers func() (OUUserResolver, OUGroupResolver),
	invoke func(*organizationUnitService, string, int, int) (interface{}, *tidcommon.ServiceError),
) {
	suite.Run("invalid path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := invoke(service, invalidPath, 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(ErrorInvalidHandlePath, *err)
	})

	suite.Run("nil resolver", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newServiceWithResolvers(store, newAllowAllAuthz(suite.T()), nil, nil)

		resp, err := invoke(service, "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("not found", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).Once()

		userRes, groupRes := makeResolvers()
		service := suite.newServiceWithResolvers(store, newAllowAllAuthz(suite.T()), userRes, groupRes)
		resp, err := invoke(service, "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(ErrorOrganizationUnitNotFound, *err)
	})

	suite.Run("store error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, errors.New("db connection failed")).Once()

		userRes, groupRes := makeResolvers()
		service := suite.newServiceWithResolvers(store, newAllowAllAuthz(suite.T()), userRes, groupRes)
		resp, err := invoke(service, "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("resolver error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
			Return(true, nil).Once()

		userRes, groupRes := errorResolvers()
		service := suite.newServiceWithResolvers(store, newAllowAllAuthz(suite.T()), userRes, groupRes)
		resp, err := invoke(service, "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("success", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
			Return(true, nil).Once()

		userRes, groupRes := setupResolvers()
		service := suite.newServiceWithResolvers(
			store, newAllowAllAuthz(suite.T()), userRes, groupRes,
		)
		resp, err := invoke(service, "root", 5, 0)
		suite.Require().Nil(err)
		suite.Require().NotNil(resp)
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsersByPath() {
	suite.runResolverPathListTests("   ",
		func() (OUUserResolver, OUGroupResolver) {
			return NewOUUserResolverMock(suite.T()), nil
		},
		func() (OUUserResolver, OUGroupResolver) {
			userRes := NewOUUserResolverMock(suite.T())
			userRes.On("GetUserListByOUID", mock.Anything, "ou-1", 5, 0, false).
				Return(nil, 0, errors.New("resolver unavailable")).Once()
			return userRes, nil
		},
		func() (OUUserResolver, OUGroupResolver) {
			userRes := new(OUUserResolverMock)
			userRes.On("GetUserListByOUID", mock.Anything, "ou-1", 5, 0, false).
				Return([]User{}, 0, nil).Once()
			return userRes, nil
		},
		func(svc *organizationUnitService, path string, limit,
			offset int) (interface{}, *tidcommon.ServiceError) {
			return svc.GetOrganizationUnitUsersByPath(context.Background(), path, limit, offset, false)
		},
	)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsersByPath_WithDisplay() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("GetOrganizationUnitByPath", mock.Anything, []string{"engineering"}).
		Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
	store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
		Return(true, nil).Once()

	userRes := NewOUUserResolverMock(suite.T())
	userRes.On("GetUserListByOUID", mock.Anything, "ou-1", 2, 0, true).
		Return([]User{
			{ID: "user-1", Type: "employee", Display: "alice@example.com"},
			{ID: "user-2", Type: "employee", Display: "bob@example.com"},
		}, 4, nil).Once()

	service := suite.newServiceWithResolvers(
		store, newAllowAllAuthz(suite.T()), userRes, nil,
	)

	resp, err := service.GetOrganizationUnitUsersByPath(
		context.Background(), "engineering", 2, 0, true,
	)
	suite.Require().Nil(err)
	suite.Require().Len(resp.Users, 2)
	suite.Equal("employee", resp.Users[0].Type)
	suite.Equal("alice@example.com", resp.Users[0].Display)
	suite.Equal("employee", resp.Users[1].Type)
	suite.Equal("bob@example.com", resp.Users[1].Display)

	// Verify pagination links preserve the include=display query parameter and use the tree path
	suite.Require().NotEmpty(resp.Links)
	for _, link := range resp.Links {
		suite.Contains(link.Href, "include=display",
			"pagination link %q should preserve include=display", link.Rel)
		suite.Contains(link.Href, "/organization-units/tree/engineering/users",
			"pagination link %q href must use tree path, got %q", link.Rel, link.Href)
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitRoles_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, security.ActionReadRole, mock.Anything).
		Return(false, nil).Once()

	service := suite.newServiceWithResolvers(store, authzMock, nil, nil)
	service.roleResolver = NewOURoleResolverMock(suite.T())

	resp, err := service.GetOrganizationUnitRoles(context.Background(), "ou-1", 5, 0)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
	store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitRolesByPath_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
		Return(OrganizationUnit{ID: "ou-1"}, nil).Once()

	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, security.ActionReadRole, mock.Anything).
		Return(false, nil).Once()

	service := suite.newServiceWithResolvers(store, authzMock, nil, nil)
	service.roleResolver = NewOURoleResolverMock(suite.T())

	resp, err := service.GetOrganizationUnitRolesByPath(context.Background(), "root", 5, 0)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitUsersByPath_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
		Return(OrganizationUnit{ID: "ou-1"}, nil).Once()

	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Once()

	userRes := NewOUUserResolverMock(suite.T())
	service := suite.newServiceWithResolvers(store, authzMock, userRes, nil)

	resp, err := service.GetOrganizationUnitUsersByPath(context.Background(), "root", 5, 0, false)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitGroups() {
	testCases := []struct {
		name          string
		limit         int
		offset        int
		storeSetup    func(*organizationUnitStoreInterfaceMock)
		resolverSetup func(*OUGroupResolverMock)
		nilResolver   bool
		wantErr       *tidcommon.ServiceError
		assert        func(*GroupListResponse)
	}{
		{
			name:    "invalid pagination",
			limit:   0,
			wantErr: &ErrorInvalidLimit,
		},
		{
			name:        "nil group resolver",
			limit:       5,
			nilResolver: true,
			wantErr:     &tidcommon.InternalServerError,
		},
		{
			name:  "list error",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
			},
			resolverSetup: func(gr *OUGroupResolverMock) {
				gr.On("GetGroupListByOUID", mock.Anything, "ou-1", 5, 0).
					Return([]Group(nil), errors.New("boom")).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "success",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
			},
			resolverSetup: func(gr *OUGroupResolverMock) {
				gr.On("GetGroupListByOUID", mock.Anything, "ou-1", 5, 0).
					Return([]Group{{ID: "g1"}}, nil).Once()
				gr.On("GetGroupCountByOUID", mock.Anything, "ou-1").
					Return(1, nil).Once()
			},
			assert: func(resp *GroupListResponse) {
				suite.Require().Equal(1, resp.TotalResults)
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.storeSetup != nil {
				tc.storeSetup(store)
			}

			var groupRes OUGroupResolver
			if !tc.nilResolver {
				mock := new(OUGroupResolverMock)
				if tc.resolverSetup != nil {
					tc.resolverSetup(mock)
				}
				groupRes = mock
			}

			service := suite.newServiceWithResolvers(
				store, newAllowAllAuthz(suite.T()), nil, groupRes,
			)
			resp, err := service.GetOrganizationUnitGroups(context.Background(), "ou-1", tc.limit, tc.offset)

			if tc.wantErr != nil {
				suite.Require().Nil(resp)
				suite.Require().Equal(*tc.wantErr, *err)
				if tc.wantErr == &ErrorInvalidLimit {
					store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
				}
				return
			}

			suite.Require().Nil(err)
			if tc.assert != nil {
				tc.assert(resp)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_BuildUserListResponse() {
	users := []User{{ID: "u1"}, {ID: "u2"}}
	resp, err := buildUserListResponse("/organization-units", users, 10, 5, 0, false)
	suite.Nil(err)
	suite.NotNil(resp)
	suite.Equal(10, resp.TotalResults)
	suite.Equal(2, resp.Count)
	suite.Equal(1, resp.StartIndex)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_BuildGroupListResponse_InvalidType() {
	resp, err := buildGroupListResponse("/organization-units", 123, 10, 5, 0)
	suite.Nil(resp)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError, *err)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_BuildOrganizationUnitListResponse_InvalidType() {
	resp, err := buildOrganizationUnitListResponse("/organization-units", struct{}{}, 10, 5, 0)
	suite.Nil(resp)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError, *err)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitGroupsByPath() {
	suite.runResolverPathListTests("  ",
		func() (OUUserResolver, OUGroupResolver) {
			return nil, NewOUGroupResolverMock(suite.T())
		},
		func() (OUUserResolver, OUGroupResolver) {
			groupRes := NewOUGroupResolverMock(suite.T())
			groupRes.On("GetGroupListByOUID", mock.Anything, "ou-1", 5, 0).
				Return(nil, errors.New("resolver unavailable")).Once()
			return nil, groupRes
		},
		func() (OUUserResolver, OUGroupResolver) {
			groupRes := new(OUGroupResolverMock)
			groupRes.On("GetGroupListByOUID", mock.Anything, "ou-1", 5, 0).
				Return([]Group{}, nil).Once()
			groupRes.On("GetGroupCountByOUID", mock.Anything, "ou-1").
				Return(0, nil).Once()
			return nil, groupRes
		},
		func(svc *organizationUnitService, path string, limit,
			offset int) (interface{}, *tidcommon.ServiceError) {
			return svc.GetOrganizationUnitGroupsByPath(context.Background(), path, limit, offset)
		},
	)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitGroupsByPath_LinksUseTreePath() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("GetOrganizationUnitByPath", mock.Anything, []string{"finance"}).
		Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
	store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
		Return(true, nil).Once()

	groupRes := NewOUGroupResolverMock(suite.T())
	groupRes.On("GetGroupListByOUID", mock.Anything, "ou-1", 2, 2).
		Return([]Group{{ID: "g1"}, {ID: "g2"}}, nil).Once()
	groupRes.On("GetGroupCountByOUID", mock.Anything, "ou-1").
		Return(5, nil).Once()

	service := suite.newServiceWithResolvers(store, newAllowAllAuthz(suite.T()), nil, groupRes)
	resp, err := service.GetOrganizationUnitGroupsByPath(context.Background(), "finance", 2, 2)
	suite.Require().Nil(err)
	suite.Require().NotNil(resp)
	suite.Require().Equal(5, resp.TotalResults)
	suite.Require().Len(resp.Links, 4)
	for _, link := range resp.Links {
		suite.Contains(link.Href, "/organization-units/tree/finance/groups",
			"link %q href must use tree path, got %q", link.Rel, link.Href)
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitGroupsByPath_AccessDenied() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
		Return(OrganizationUnit{ID: "ou-1"}, nil).Once()

	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, nil).Once()

	groupRes := NewOUGroupResolverMock(suite.T())
	service := suite.newServiceWithResolvers(store, authzMock, nil, groupRes)

	resp, err := service.GetOrganizationUnitGroupsByPath(context.Background(), "root", 5, 0)
	suite.Require().Nil(resp)
	suite.Require().Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitRoles() {
	testCases := []struct {
		name          string
		limit         int
		offset        int
		storeSetup    func(*organizationUnitStoreInterfaceMock)
		resolverSetup func(*OURoleResolverMock)
		nilResolver   bool
		wantErr       *tidcommon.ServiceError
		assert        func(*RoleListResponse)
	}{
		{
			name:    "invalid pagination",
			limit:   0,
			wantErr: &ErrorInvalidLimit,
		},
		{
			name:        "nil role resolver",
			limit:       5,
			nilResolver: true,
			wantErr:     &tidcommon.InternalServerError,
		},
		{
			name:  "list error",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
			},
			resolverSetup: func(rr *OURoleResolverMock) {
				rr.On("GetRoleListByOUID", mock.Anything, "ou-1", 5, 0).
					Return([]Role(nil), 0, errors.New("boom")).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:  "success",
			limit: 5,
			storeSetup: func(store *organizationUnitStoreInterfaceMock) {
				store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
					Return(true, nil).Once()
			},
			resolverSetup: func(rr *OURoleResolverMock) {
				rr.On("GetRoleListByOUID", mock.Anything, "ou-1", 5, 0).
					Return([]Role{{ID: "r1", Name: "Admin", IsOwnedByOU: true}, {ID: "r2", Name: "Shared"}}, 2, nil).
					Once()
			},
			assert: func(resp *RoleListResponse) {
				suite.Require().Equal(2, resp.TotalResults)
				suite.Require().Equal("Admin", resp.Roles[0].Name)
				suite.Require().True(resp.Roles[0].IsOwnedByOU)
				suite.Require().False(resp.Roles[1].IsOwnedByOU, "a role shared with the unit is listed after its own")
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.storeSetup != nil {
				tc.storeSetup(store)
			}

			var roleRes OURoleResolver
			if !tc.nilResolver {
				mock := new(OURoleResolverMock)
				if tc.resolverSetup != nil {
					tc.resolverSetup(mock)
				}
				roleRes = mock
			}

			service := suite.newServiceWithRoleResolver(store, newAllowAllAuthz(suite.T()), roleRes)
			resp, err := service.GetOrganizationUnitRoles(context.Background(), "ou-1", tc.limit, tc.offset)

			if tc.wantErr != nil {
				suite.Require().Nil(resp)
				suite.Require().Equal(*tc.wantErr, *err)
				if tc.wantErr == &ErrorInvalidLimit {
					store.AssertNumberOfCalls(suite.T(), "IsOrganizationUnitExists", 0)
				}
				return
			}

			suite.Require().Nil(err)
			if tc.assert != nil {
				tc.assert(resp)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitRolesByPath() {
	suite.Run("invalid path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := service.GetOrganizationUnitRolesByPath(context.Background(), "   ", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(ErrorInvalidHandlePath, *err)
	})

	suite.Run("nil role resolver", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newServiceWithRoleResolver(store, newAllowAllAuthz(suite.T()), nil)

		resp, err := service.GetOrganizationUnitRolesByPath(context.Background(), "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("not found", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).Once()

		roleRes := new(OURoleResolverMock)
		service := suite.newServiceWithRoleResolver(store, newAllowAllAuthz(suite.T()), roleRes)
		resp, err := service.GetOrganizationUnitRolesByPath(context.Background(), "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(ErrorOrganizationUnitNotFound, *err)
	})

	suite.Run("store error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"root"}).
			Return(OrganizationUnit{}, errors.New("db connection failed")).Once()

		roleRes := new(OURoleResolverMock)
		service := suite.newServiceWithRoleResolver(store, newAllowAllAuthz(suite.T()), roleRes)
		resp, err := service.GetOrganizationUnitRolesByPath(context.Background(), "root", 5, 0)
		suite.Require().Nil(resp)
		suite.Require().Equal(tidcommon.InternalServerError, *err)
	})

	suite.Run("success links use tree path", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitByPath", mock.Anything, []string{"plain-llamas-lead"}).
			Return(OrganizationUnit{ID: "ou-1"}, nil).Once()
		store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").
			Return(true, nil).Once()

		roleRes := new(OURoleResolverMock)
		roleRes.On("GetRoleListByOUID", mock.Anything, "ou-1", 2, 2).
			Return([]Role{{ID: "r1", Name: "Admin"}, {ID: "r2", Name: "Editor"}}, 5, nil).Once()

		service := suite.newServiceWithRoleResolver(store, newAllowAllAuthz(suite.T()), roleRes)
		resp, err := service.GetOrganizationUnitRolesByPath(context.Background(), "plain-llamas-lead", 2, 2)
		suite.Require().Nil(err)
		suite.Require().NotNil(resp)
		suite.Require().Equal(5, resp.TotalResults)
		suite.Require().Len(resp.Links, 4)
		for _, link := range resp.Links {
			suite.Require().Contains(link.Href, "/organization-units/tree/plain-llamas-lead/roles",
				"link %q href must use tree path, got %q", link.Rel, link.Href)
		}
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_BuildRoleListResponse_InvalidType() {
	resp, err := buildRoleListResponse("/organization-units", 123, 10, 5, 0)
	suite.Nil(resp)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError, *err)
}

func TestOUService_ValidateAndProcessHandlePath(t *testing.T) {
	t.Run("invalid path", func(t *testing.T) {
		handles, err := validateAndProcessHandlePath("   ")

		require.Nil(t, handles)
		require.Equal(t, &ErrorInvalidHandlePath, err)
	})

	t.Run("only slashes", func(t *testing.T) {
		handles, err := validateAndProcessHandlePath("///")

		require.Nil(t, handles)
		require.Equal(t, &ErrorInvalidHandlePath, err)
	})

	t.Run("success", func(t *testing.T) {
		handles, err := validateAndProcessHandlePath(" /root/ child / ")

		require.Nil(t, err)
		require.Equal(t, []string{"root", "child"}, handles)
	})

	t.Run("ignores empty segments", func(t *testing.T) {
		handles, err := validateAndProcessHandlePath("root//child")

		require.Nil(t, err)
		require.Equal(t, []string{"root", "child"}, handles)
	})
}

func TestOUService_ValidatePaginationParams(t *testing.T) {
	require.Equal(t, &ErrorInvalidLimit, validatePaginationParams(0, 0))
	require.Equal(t, &ErrorInvalidLimit, validatePaginationParams(serverconst.MaxPageSize+1, 0))
	require.Equal(t, &ErrorInvalidOffset, validatePaginationParams(10, -1))
	require.Nil(t, validatePaginationParams(10, 0))
}

func TestOUService_BuildPaginationLinks(t *testing.T) {
	links := utils.BuildPaginationLinks("/organization-units", 5, 5, 20, "")
	require.Len(t, links, 4)
	require.Equal(t, "first", links[0].Rel)
	require.Equal(t, "/organization-units?offset=0&limit=5", links[0].Href)

	require.Equal(t, "prev", links[1].Rel)
	require.Equal(t, "/organization-units?offset=0&limit=5", links[1].Href)

	require.Equal(t, "next", links[2].Rel)
	require.Equal(t, "/organization-units?offset=10&limit=5", links[2].Href)

	require.Equal(t, "last", links[3].Rel)
	require.Equal(t, "/organization-units?offset=15&limit=5", links[3].Href)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_CheckCircularDependency() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	service := suite.newService(store, newAllowAllAuthz(suite.T()))
	parentID := testParentID

	store.On("GetOrganizationUnit", mock.Anything, parentID).
		Return(OrganizationUnit{ID: parentID, Parent: &testGrandID}, nil).
		Once()
	store.On("GetOrganizationUnit", mock.Anything, "grand").
		Return(OrganizationUnit{ID: "grand", Parent: &testOUID}, nil).
		Once()

	err := service.checkCircularDependency(context.Background(), "ou-1", &parentID)

	suite.Require().Equal(&ErrorCircularDependency, err)

	store2 := newOrganizationUnitStoreInterfaceMock(suite.T())
	service2 := suite.newService(store2, newAllowAllAuthz(suite.T()))
	store2.On("GetOrganizationUnit", mock.Anything, parentID).
		Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).
		Once()

	err = service2.checkCircularDependency(context.Background(), "ou-1", &parentID)
	suite.Require().Nil(err)

	store3 := newOrganizationUnitStoreInterfaceMock(suite.T())
	service3 := suite.newService(store3, newAllowAllAuthz(suite.T()))
	store3.On("GetOrganizationUnit", mock.Anything, parentID).
		Return(OrganizationUnit{}, errors.New("boom")).
		Once()

	err = service3.checkCircularDependency(context.Background(), "ou-1", &parentID)
	suite.Require().Equal(&tidcommon.InternalServerError, err)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_UpdateOrganizationUnit_SameParent() {
	parentID := testParentOUID

	suite.Run("skips conflict checks when name handle and parent unchanged", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		existing := OrganizationUnit{
			ID:          testOUID,
			Handle:      "finance",
			Name:        "Finance",
			Description: "old",
			Parent:      &parentID,
		}
		store.On("GetOrganizationUnit", mock.Anything, testOUID).
			Return(existing, nil).
			Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testOUID).
			Return(false).
			Once()
		store.On("IsOrganizationUnitExists", mock.Anything, parentID).
			Return(true, nil).
			Once()
		// checkCircularDependency walks up from parent
		store.On("GetOrganizationUnit", mock.Anything, parentID).
			Return(OrganizationUnit{ID: parentID, Parent: nil}, nil).
			Once()
		store.On("UpdateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
			return ou.ID == testOUID && ou.Description == "updated" && *ou.Parent == parentID
		})).
			Return(nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		result, err := service.UpdateOrganizationUnit(
			context.Background(),
			testOUID,
			OrganizationUnitRequestWithID{
				Handle:      "finance",
				Name:        "Finance",
				Description: "updated",
				Parent:      &parentID,
			},
		)

		suite.Require().Nil(err)
		suite.Require().Equal("updated", result.Description)
		store.AssertNumberOfCalls(suite.T(), "CheckOrganizationUnitNameConflict", 0)
		store.AssertNumberOfCalls(suite.T(), "CheckOrganizationUnitHandleConflict", 0)
		store.AssertExpectations(suite.T())
	})

	suite.Run("runs conflict checks when parent changes from nil to value", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		existing := OrganizationUnit{
			ID:     testOUID,
			Handle: "finance",
			Name:   "Finance",
			Parent: nil,
		}
		store.On("GetOrganizationUnit", mock.Anything, testOUID).
			Return(existing, nil).
			Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testOUID).
			Return(false).
			Once()
		store.On("IsOrganizationUnitExists", mock.Anything, parentID).
			Return(true, nil).
			Once()
		// checkCircularDependency walks up from parent
		store.On("GetOrganizationUnit", mock.Anything, parentID).
			Return(OrganizationUnit{ID: parentID, Parent: nil}, nil).
			Once()
		store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", mock.MatchedBy(func(p *string) bool {
			return p != nil && *p == parentID
		})).
			Return(false, nil).
			Once()
		store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", mock.MatchedBy(func(p *string) bool {
			return p != nil && *p == parentID
		})).
			Return(false, nil).
			Once()
		store.On("UpdateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
			return ou.ID == testOUID && *ou.Parent == parentID
		})).
			Return(nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		result, err := service.UpdateOrganizationUnit(
			context.Background(),
			testOUID,
			OrganizationUnitRequestWithID{
				Handle: "finance",
				Name:   "Finance",
				Parent: &parentID,
			},
		)

		suite.Require().Nil(err)
		suite.Require().Equal(testOUID, result.ID)
		store.AssertExpectations(suite.T())
	})

	suite.Run("runs conflict checks when parent changes from value to nil", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		existing := OrganizationUnit{
			ID:     testOUID,
			Handle: "finance",
			Name:   "Finance",
			Parent: &parentID,
		}
		store.On("GetOrganizationUnit", mock.Anything, testOUID).
			Return(existing, nil).
			Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testOUID).
			Return(false).
			Once()
		store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", (*string)(nil)).
			Return(false, nil).
			Once()
		store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", (*string)(nil)).
			Return(false, nil).
			Once()
		store.On("UpdateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
			return ou.ID == testOUID && ou.Parent == nil
		})).
			Return(nil).
			Once()

		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		result, err := service.UpdateOrganizationUnit(
			context.Background(),
			testOUID,
			OrganizationUnitRequestWithID{
				Handle: "finance",
				Name:   "Finance",
				Parent: nil,
			},
		)

		suite.Require().Nil(err)
		suite.Require().Equal(testOUID, result.ID)
		store.AssertExpectations(suite.T())
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_UpdateOrganizationUnit_ParentChangeAuthz() {
	parentID := testParentOUID
	otherParentID := "other-parent"

	tests := []struct {
		name          string
		existing      *string
		requested     *string
		checksCreate  bool
		createAllowed bool
	}{
		{name: "moving to root is refused without root creation", existing: &parentID, requested: nil,
			checksCreate: true, createAllowed: false},
		{name: "moving to root is allowed with root creation", existing: &parentID, requested: nil,
			checksCreate: true, createAllowed: true},
		{name: "moving under another parent is refused without creation there", existing: &parentID,
			requested: &otherParentID, checksCreate: true, createAllowed: false},
		{name: "moving under another parent is allowed with creation there", existing: &parentID,
			requested: &otherParentID, checksCreate: true, createAllowed: true},
		{name: "updating a root without moving it needs only the update", existing: nil, requested: nil},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			store.On("GetOrganizationUnit", mock.Anything, testOUID).
				Return(OrganizationUnit{ID: testOUID, Handle: "finance", Name: "Finance", Parent: tc.existing}, nil).
				Once()
			store.On("IsOrganizationUnitDeclarative", mock.Anything, testOUID).Return(false).Once()
			wantUpdated := !tc.checksCreate || tc.createAllowed
			if wantUpdated {
				if tc.requested != nil {
					store.On("IsOrganizationUnitExists", mock.Anything, *tc.requested).Return(true, nil).Once()
					store.On("GetOrganizationUnit", mock.Anything, *tc.requested).
						Return(OrganizationUnit{ID: *tc.requested}, nil).Once()
				}
				if !stringPtrEqual(tc.existing, tc.requested) {
					store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", tc.requested).
						Return(false, nil).Once()
					store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", tc.requested).
						Return(false, nil).Once()
				}
				store.On("UpdateOrganizationUnit", mock.Anything, mock.Anything).Return(nil).Once()
			}

			// The mock refuses any call it does not expect, so an update that is not a move fails if it checks
			// creation.
			authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
			authzMock.On("IsActionAllowed", mock.Anything, security.ActionUpdateOU,
				mock.MatchedBy(func(c *sysauthz.ActionContext) bool { return c.OUID == testOUID })).
				Return(true, nil).Once()
			if tc.checksCreate {
				newParentID := ""
				if tc.requested != nil {
					newParentID = *tc.requested
				}
				authzMock.On("IsActionAllowed", mock.Anything, security.ActionCreateOU,
					mock.MatchedBy(func(c *sysauthz.ActionContext) bool { return c.OUID == newParentID })).
					Return(tc.createAllowed, nil).Once()
			}

			service := suite.newService(store, authzMock)
			_, err := service.UpdateOrganizationUnit(context.Background(), testOUID,
				OrganizationUnitRequestWithID{Handle: "finance", Name: "Finance", Parent: tc.requested})

			if wantUpdated {
				suite.Require().Nil(err)
			} else {
				suite.Require().NotNil(err)
				suite.Equal(tidcommon.ErrorUnauthorized.Code, err.Code)
				store.AssertNotCalled(suite.T(), "UpdateOrganizationUnit", mock.Anything, mock.Anything)
			}
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_StringPtrEqual() {
	suite.Run("both nil", func() {
		suite.Require().True(stringPtrEqual(nil, nil))
	})

	suite.Run("first nil", func() {
		b := "value"
		suite.Require().False(stringPtrEqual(nil, &b))
	})

	suite.Run("second nil", func() {
		a := "value"
		suite.Require().False(stringPtrEqual(&a, nil))
	})

	suite.Run("equal values", func() {
		a := "same"
		b := "same"
		suite.Require().True(stringPtrEqual(&a, &b))
	})

	suite.Run("different values", func() {
		a := "one"
		b := "two"
		suite.Require().False(stringPtrEqual(&a, &b))
	})
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitList_Authz() {
	testCases := []struct {
		name       string
		limit      int
		offset     int
		setupStore func(*organizationUnitStoreInterfaceMock)
		setupAuthz func(*sysauthzmock.SystemAuthorizationServiceInterfaceMock)
		wantErr    *tidcommon.ServiceError
		wantTotal  int
	}{
		{
			name:   "authz error",
			limit:  10,
			offset: 0,
			setupAuthz: func(authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock) {
				authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
					Return((*sysauthz.AccessibleResources)(nil), &tidcommon.InternalServerError).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:   "filtered empty",
			limit:  10,
			offset: 0,
			setupAuthz: func(authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock) {
				authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
					Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{}}, nil).
					Once()
			},
			wantTotal: 0,
		},
		{
			name:   "filtered with ids",
			limit:  10,
			offset: 0,
			setupAuthz: func(authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock) {
				authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
					Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{"ou-1"}}, nil).
					Once()
			},
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1"}).
					Return([]OrganizationUnitBasic{{ID: "ou-1"}}, nil).
					Once()
			},
			wantTotal: 1,
		},
		{
			name:   "list all out of bounds",
			limit:  10,
			offset: 0,
			setupAuthz: func(authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock) {
				authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
					Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).
					Once()
			},
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).Return(0, nil).Once()
				store.On("GetOrganizationUnitList", mock.Anything, 10, 0, mock.Anything).
					Return([]OrganizationUnitBasic{}, ErrResultLimitExceededInCompositeMode).
					Once()
			},
			wantErr: &ErrorResultLimitExceeded,
		},
		{
			name:   "list all count out of bounds",
			limit:  10,
			offset: 0,
			setupAuthz: func(authz *sysauthzmock.SystemAuthorizationServiceInterfaceMock) {
				authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
					Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).
					Once()
			},
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitListCount", mock.Anything, mock.Anything).
					Return(0, ErrResultLimitExceededInCompositeMode).
					Once()
			},
			wantErr: &ErrorResultLimitExceeded,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())

			if tc.setupStore != nil {
				tc.setupStore(store)
			}
			if tc.setupAuthz != nil {
				tc.setupAuthz(authz)
			}

			service := &organizationUnitService{ouStore: store, authzService: authz, bus: discardingBus{}}
			resp, err := service.GetOrganizationUnitList(context.Background(), tc.limit, tc.offset, nil)

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().NotNil(resp)
				suite.Require().Equal(tc.wantTotal, resp.TotalResults)
			}
			store.AssertExpectations(suite.T())
			authz.AssertExpectations(suite.T())
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_listAccessibleOrganizationUnits() {
	testCases := []struct {
		name       string
		ids        []string
		limit      int
		offset     int
		filter     *tidcommon.FilterGroup
		setupStore func(*organizationUnitStoreInterfaceMock)
		wantErr    *tidcommon.ServiceError
		wantTotal  int
		wantCount  int
	}{
		{
			name:      "empty ids",
			ids:       []string{},
			limit:     10,
			offset:    0,
			wantTotal: 0,
			wantCount: 0,
		},
		{
			name:      "offset greater than total",
			ids:       []string{"ou-1"},
			limit:     10,
			offset:    5,
			wantTotal: 1,
			wantCount: 0,
		},
		{
			name:   "store error",
			ids:    []string{"ou-1"},
			limit:  10,
			offset: 0,
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1"}).
					Return([]OrganizationUnitBasic{}, errors.New("boom")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:   "success pagination",
			ids:    []string{"ou-1", "ou-2", "ou-3"},
			limit:  2,
			offset: 1,
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-2", "ou-3"}).
					Return([]OrganizationUnitBasic{{ID: "ou-2"}, {ID: "ou-3"}}, nil).
					Once()
			},
			wantTotal: 3,
			wantCount: 2,
		},
		{
			name:   "filter match — returns filtered subset",
			ids:    []string{"ou-1", "ou-2"},
			limit:  10,
			offset: 0,
			filter: &tidcommon.FilterGroup{Clauses: []tidcommon.FilterClause{
				{
					Expr: tidcommon.FilterExpression{
						Attribute: "name",
						Operator:  tidcommon.OperatorEq,
						Value:     "Engineering",
					},
				},
			}},
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1", "ou-2"}).
					Return([]OrganizationUnitBasic{
						{ID: "ou-1", Name: "Engineering"},
						{ID: "ou-2", Name: "Sales"},
					}, nil).
					Once()
			},
			wantTotal: 1,
			wantCount: 1,
		},
		{
			name:   "filter no match — returns empty",
			ids:    []string{"ou-1", "ou-2"},
			limit:  10,
			offset: 0,
			filter: &tidcommon.FilterGroup{Clauses: []tidcommon.FilterClause{
				{
					Expr: tidcommon.FilterExpression{
						Attribute: "name",
						Operator:  tidcommon.OperatorEq,
						Value:     "__no_match__",
					},
				},
			}},
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1", "ou-2"}).
					Return([]OrganizationUnitBasic{
						{ID: "ou-1", Name: "Engineering"},
						{ID: "ou-2", Name: "Sales"},
					}, nil).
					Once()
			},
			wantTotal: 0,
			wantCount: 0,
		},
		{
			name:   "filter store error",
			ids:    []string{"ou-1"},
			limit:  10,
			offset: 0,
			filter: &tidcommon.FilterGroup{Clauses: []tidcommon.FilterClause{
				{
					Expr: tidcommon.FilterExpression{
						Attribute: "name",
						Operator:  tidcommon.OperatorEq,
						Value:     "Engineering",
					},
				},
			}},
			setupStore: func(store *organizationUnitStoreInterfaceMock) {
				store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1"}).
					Return(nil, errors.New("db error")).
					Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			if tc.setupStore != nil {
				tc.setupStore(store)
			}
			service := &organizationUnitService{ouStore: store, bus: discardingBus{}}
			resp, err := service.listAccessibleOrganizationUnits(
				context.Background(), tc.ids, "", tc.limit, tc.offset, tc.filter)

			if tc.wantErr != nil {
				suite.Require().NotNil(err)
				suite.Require().Equal(*tc.wantErr, *err)
			} else {
				suite.Require().Nil(err)
				suite.Require().NotNil(resp)
				suite.Require().Equal(tc.wantTotal, resp.TotalResults)
				suite.Require().Equal(tc.wantCount, resp.Count)
			}
			store.AssertExpectations(suite.T())
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_IsOrganizationUnitDeclarative() {
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").Return(true).Once()

	service := &organizationUnitService{ouStore: store, bus: discardingBus{}}
	res := service.IsOrganizationUnitDeclarative(context.Background(), "ou-1")
	suite.Require().True(res)
	store.AssertExpectations(suite.T())
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitHandlesByIDs() {
	suite.Run("empty ids returns empty map", func() {
		service := &organizationUnitService{bus: discardingBus{}}
		result, svcErr := service.GetOrganizationUnitHandlesByIDs(
			context.Background(), []string{})
		suite.Require().Nil(svcErr)
		suite.Require().Empty(result)
	})

	suite.Run("success", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1", "ou-2"}).
			Return([]OrganizationUnitBasic{
				{ID: "ou-1", Handle: "handle-1"},
				{ID: "ou-2", Handle: "handle-2"},
			}, nil).Once()

		service := &organizationUnitService{ouStore: store, bus: discardingBus{}}
		result, svcErr := service.GetOrganizationUnitHandlesByIDs(
			context.Background(), []string{"ou-1", "ou-2"})
		suite.Require().Nil(svcErr)
		suite.Require().Len(result, 2)
		suite.Equal("handle-1", result["ou-1"])
		suite.Equal("handle-2", result["ou-2"])
		store.AssertExpectations(suite.T())
	})

	suite.Run("store error returns internal server error", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-1"}).
			Return(nil, errors.New("db error")).Once()

		service := &organizationUnitService{ouStore: store, bus: discardingBus{}}
		result, svcErr := service.GetOrganizationUnitHandlesByIDs(
			context.Background(), []string{"ou-1"})
		suite.Require().Nil(result)
		suite.Require().NotNil(svcErr)
		suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		store.AssertExpectations(suite.T())
	})
}

func TestConfiguredSystemOUID(t *testing.T) {
	t.Cleanup(config.ResetServerRuntime)

	config.ResetServerRuntime()
	assert.Empty(t, configuredSystemOUID(), "no runtime names no system organization unit")

	cfg := &config.Config{}
	cfg.Server.SystemOUID = "system-ou"
	require.NoError(t, config.InitializeServerRuntime("/tmp/test", cfg))
	assert.Equal(t, "system-ou", configuredSystemOUID())
}

const (
	testProjectID      = "019a0000-0000-7000-8000-0000000000a1"
	testOtherProjectID = "019a0000-0000-7000-8000-0000000000a2"
	testSystemOUID     = "system-ou"
)

// useSystemOU names the system organization unit in the deployment configuration.
func (suite *OrganizationUnitServiceTestSuite) useSystemOU() {
	config.ResetServerRuntime()
	cfg := &config.Config{}
	cfg.Server.SystemOUID = testSystemOUID
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", cfg))
}

// newProjectService builds a service on a deployment that serves projects, checking them with checker.
func (suite *OrganizationUnitServiceTestSuite) newProjectService(
	store *organizationUnitStoreInterfaceMock, checker projectChecker,
) *organizationUnitService {
	service := suite.newService(store, newAllowAllAuthz(suite.T()))
	service.projectRequired = true
	service.hierarchy = newOUHierarchyEnumerator(store)
	service.SetProjectChecker(checker)
	return service
}

// expectCreate expects a root or child organization unit to be created in the given project.
func expectCreate(store *organizationUnitStoreInterfaceMock, parent *string, projectID string) {
	store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Finance", parent).Return(false, nil).Once()
	store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "finance", parent).Return(false, nil).Once()
	store.On("CreateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
		return ou.ProjectID == projectID
	})).Return(nil).Once()
}

// On a deployment that serves projects, an organization unit belongs to an existing project, and its parent is
// in the same project.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_CreateOrganizationUnit_Project() {
	parentID := testParentOUID
	request := func(projectID string, parent *string) OrganizationUnitRequestWithID {
		return OrganizationUnitRequestWithID{Handle: "finance", Name: "Finance", ProjectID: projectID, Parent: parent}
	}

	suite.Run("requires a project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))

		_, err := service.CreateOrganizationUnit(context.Background(), request("", nil))

		suite.Equal(&ErrorProjectRequired, err)
	})

	suite.Run("refuses a project that does not exist", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID,
			security.ResourceTypeOU).Return(notFoundProject()).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, nil))

		suite.Equal(&ErrorInvalidProject, err)
	})

	suite.Run("refuses a project that does not manage organization units", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).
			Return(typeNotManaged()).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, nil))

		suite.Equal(typeNotManaged(), err)
	})

	suite.Run("fails when the project cannot be checked", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).
			Return(&tidcommon.InternalServerError).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, nil))

		suite.Equal(&tidcommon.InternalServerError, err)
	})

	suite.Run("refuses a parent in another project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("IsOrganizationUnitExists", mock.Anything, parentID).Return(true, nil).Once()
		store.On("GetOrganizationUnit", mock.Anything, parentID).
			Return(OrganizationUnit{ID: parentID, ProjectID: testOtherProjectID}, nil).Once()
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).Return(nil).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, &parentID))

		suite.Equal(&ErrorParentInAnotherProject, err)
	})

	suite.Run("fails when the parent cannot be read", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("IsOrganizationUnitExists", mock.Anything, parentID).Return(true, nil).Once()
		store.On("GetOrganizationUnit", mock.Anything, parentID).Return(OrganizationUnit{}, errors.New("boom")).Once()
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).Return(nil).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, &parentID))

		suite.Equal(&tidcommon.InternalServerError, err)
	})

	suite.Run("creates a child in its parent's project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("IsOrganizationUnitExists", mock.Anything, parentID).Return(true, nil).Once()
		store.On("GetOrganizationUnit", mock.Anything, parentID).
			Return(OrganizationUnit{ID: parentID, ProjectID: testProjectID}, nil).Once()
		expectCreate(store, &parentID, testProjectID)
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).Return(nil).Once()
		service := suite.newProjectService(store, checker)

		created, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, &parentID))

		suite.Nil(err)
		suite.Equal(testProjectID, created.ProjectID)
	})

	suite.Run("creates a unit under the system organization unit", func() {
		suite.useSystemOU()
		defer suite.SetupTest()
		systemOUID := testSystemOUID
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("IsOrganizationUnitExists", mock.Anything, systemOUID).Return(true, nil).Once()
		store.On("GetOrganizationUnit", mock.Anything, systemOUID).
			Return(OrganizationUnit{ID: systemOUID}, nil).Once()
		expectCreate(store, &systemOUID, testProjectID)
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).Return(nil).Once()
		service := suite.newProjectService(store, checker)

		created, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, &systemOUID))

		suite.Nil(err)
		suite.Equal(testProjectID, created.ProjectID)
	})

	suite.Run("refuses a project ID longer than the column on a deployment without projects", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.CreateOrganizationUnit(context.Background(),
			request("019a0000-0000-7000-8000-0000000000a1-too-long", nil))

		suite.Equal(&ErrorInvalidProject, err)
	})

	suite.Run("keeps the project unchecked on a deployment without projects", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectCreate(store, nil, testProjectID)
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		created, err := service.CreateOrganizationUnit(context.Background(), request(testProjectID, nil))

		suite.Nil(err)
		suite.Equal(testProjectID, created.ProjectID)
	})
}

// The system organization unit is shared by every project, so it belongs to none.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_SystemOrganizationUnitInNoProject() {
	suite.useSystemOU()

	suite.Run("is created without a project where projects are required", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectCreate(store, nil, "")
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))

		_, err := service.CreateOrganizationUnit(context.Background(), OrganizationUnitRequestWithID{
			ID: testSystemOUID, Handle: "finance", Name: "Finance",
		})

		suite.Nil(err)
	})

	suite.Run("is not created in a project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))

		_, err := service.CreateOrganizationUnit(context.Background(), OrganizationUnitRequestWithID{
			ID: testSystemOUID, Handle: "finance", Name: "Finance", ProjectID: testProjectID,
		})

		suite.Equal(&ErrorSystemOUInProject, err)
	})

	suite.Run("is not moved into a project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, testSystemOUID).
			Return(OrganizationUnit{ID: testSystemOUID, Handle: "finance", Name: "Finance"}, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testSystemOUID).Return(false).Once()
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))

		_, err := service.UpdateOrganizationUnit(context.Background(), testSystemOUID, OrganizationUnitRequestWithID{
			Handle: "finance", Name: "Finance", ProjectID: testProjectID,
		})

		suite.Equal(&ErrorSystemOUInProject, err)
	})
}

// An update keeps an organization unit in its project unless it names another one, and moves only a unit
// without child organization units.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_UpdateOrganizationUnit_Project() {
	existing := OrganizationUnit{ID: testOUID, Handle: "finance", Name: "Finance", ProjectID: testProjectID}
	expectExisting := func(store *organizationUnitStoreInterfaceMock) {
		store.On("GetOrganizationUnit", mock.Anything, testOUID).Return(existing, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testOUID).Return(false).Once()
	}
	expectUpdate := func(store *organizationUnitStoreInterfaceMock, projectID string) {
		store.On("UpdateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
			return ou.ProjectID == projectID
		})).Return(nil).Once()
	}
	request := func(projectID string, parent *string) OrganizationUnitRequestWithID {
		return OrganizationUnitRequestWithID{Handle: "finance", Name: "Finance", ProjectID: projectID, Parent: parent}
	}

	suite.Run("keeps the project when the update names none", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		expectUpdate(store, testProjectID)
		service := suite.newProjectService(store, newProjectCheckerMock(suite.T()))

		updated, err := service.UpdateOrganizationUnit(context.Background(), testOUID, request("", nil))

		suite.Nil(err)
		suite.Equal(testProjectID, updated.ProjectID)
	})

	moveServiceWith := func(
		store *organizationUnitStoreInterfaceMock, registry resourcedependency.Registry,
	) *organizationUnitService {
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testOtherProjectID,
			security.ResourceTypeOU).Return(nil).Once()
		service := suite.newProjectService(store, checker)
		if registry != nil {
			service.SetDependencyRegistry(registry)
		}
		return service
	}
	moveService := func(store *organizationUnitStoreInterfaceMock) *organizationUnitService {
		return moveServiceWith(store, &stubDependencyRegistry{resp: emptyDeps()})
	}
	expectChildren := func(store *organizationUnitStoreInterfaceMock, parentID string, childIDs ...string) {
		children := make([]OrganizationUnitBasic, 0, len(childIDs))
		for _, id := range childIDs {
			children = append(children, OrganizationUnitBasic{ID: id})
		}
		store.On("GetOrganizationUnitChildrenList", mock.Anything, parentID, hierarchyPageSize, 0,
			(*tidcommon.FilterGroup)(nil)).Return(children, nil).Once()
	}
	expectMoved := func(store *organizationUnitStoreInterfaceMock, id string) {
		store.On("UpdateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
			return ou.ID == id && ou.ProjectID == testOtherProjectID
		})).Return(nil).Once()
	}

	suite.Run("moves a unit and its descendants to another project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		expectChildren(store, testOUID, testCoverageChild1ID)
		expectChildren(store, testCoverageChild1ID, "grandchild-1")
		expectChildren(store, "grandchild-1")
		descendants := []string{testCoverageChild1ID, "grandchild-1"}
		for _, id := range descendants {
			store.On("IsOrganizationUnitDeclarative", mock.Anything, id).Return(false).Once()
		}
		descendantsMoved := store.On("UpdateOrganizationUnitsProject", mock.Anything, descendants,
			testOtherProjectID, mock.AnythingOfType("time.Time")).Return(nil).Once()
		store.On("UpdateOrganizationUnit", mock.Anything, mock.MatchedBy(func(ou OrganizationUnit) bool {
			return ou.ID == testOUID && ou.ProjectID == testOtherProjectID
		})).Return(nil).Once().NotBefore(descendantsMoved)

		updated, err := moveService(store).UpdateOrganizationUnit(context.Background(), testOUID,
			request(testOtherProjectID, nil))

		suite.Nil(err)
		suite.Equal(testOtherProjectID, updated.ProjectID)
		store.AssertExpectations(suite.T())
	})

	suite.Run("moves nothing when a descendant is declarative", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		expectChildren(store, testOUID, testCoverageChild1ID, "child-2")
		expectChildren(store, testCoverageChild1ID)
		expectChildren(store, "child-2")
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testCoverageChild1ID).Return(false).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "child-2").Return(true).Once()

		_, err := moveService(store).UpdateOrganizationUnit(context.Background(), testOUID,
			request(testOtherProjectID, nil))

		suite.Equal(&ErrorCannotModifyDeclarativeResource, err)
		store.AssertNotCalled(suite.T(), "UpdateOrganizationUnitsProject", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything)
		store.AssertNotCalled(suite.T(), "UpdateOrganizationUnit", mock.Anything, mock.Anything)
	})

	suite.Run("fails when the descendants cannot be listed", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		store.On("GetOrganizationUnitChildrenList", mock.Anything, testOUID, hierarchyPageSize, 0,
			(*tidcommon.FilterGroup)(nil)).Return(nil, errors.New("boom")).Once()

		_, err := moveService(store).UpdateOrganizationUnit(context.Background(), testOUID,
			request(testOtherProjectID, nil))

		suite.Equal(&tidcommon.InternalServerError, err)
		store.AssertNotCalled(suite.T(), "UpdateOrganizationUnit", mock.Anything, mock.Anything)
	})

	suite.Run("fails when the descendants cannot be moved", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		expectChildren(store, testOUID, testCoverageChild1ID)
		expectChildren(store, testCoverageChild1ID)
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testCoverageChild1ID).Return(false).Once()
		store.On("UpdateOrganizationUnitsProject", mock.Anything, []string{testCoverageChild1ID},
			testOtherProjectID, mock.AnythingOfType("time.Time")).Return(errors.New("boom")).Once()

		_, err := moveService(store).UpdateOrganizationUnit(context.Background(), testOUID,
			request(testOtherProjectID, nil))

		suite.Equal(&tidcommon.InternalServerError, err)
		store.AssertNotCalled(suite.T(), "UpdateOrganizationUnit", mock.Anything, mock.Anything)
	})

	suite.Run("moves a unit without descendants", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		expectChildren(store, testOUID)
		expectMoved(store, testOUID)

		updated, err := moveService(store).UpdateOrganizationUnit(context.Background(), testOUID,
			request(testOtherProjectID, nil))

		suite.Nil(err)
		suite.Equal(testOtherProjectID, updated.ProjectID)
		store.AssertNotCalled(suite.T(), "UpdateOrganizationUnitsProject", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything)
	})

	suite.Run("moves a unit whose only dependencies are its children", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		expectChildren(store, testOUID, testCoverageChild1ID)
		expectChildren(store, testCoverageChild1ID)
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testCoverageChild1ID).Return(false).Once()
		store.On("UpdateOrganizationUnitsProject", mock.Anything, []string{testCoverageChild1ID},
			testOtherProjectID, mock.AnythingOfType("time.Time")).Return(nil).Once()
		expectMoved(store, testOUID)
		total := 1
		childOnly := &resourcedependency.DependenciesResponse{TotalResults: &total, Count: 1,
			Usages: []resourcedependency.ResourceDependency{{
				ResourceType:     resourcedependency.ResourceTypeOU,
				ID:               testCoverageChild1ID,
				BehaviorOnDelete: resourcedependency.BehaviorRestrict,
			}}}

		_, err := moveServiceWith(store, &stubDependencyRegistry{resp: childOnly}).UpdateOrganizationUnit(
			context.Background(), testOUID, request(testOtherProjectID, nil))

		suite.Nil(err)
	})

	for name, tc := range map[string]struct {
		registry resourcedependency.Registry
		expected *tidcommon.ServiceError
	}{
		"refuses a move while the units hold resources": {
			registry: &stubDependencyRegistry{resp: blockingDeps()}, expected: &ErrorProjectMoveWithResources,
		},
		"refuses a move when the dependencies cannot be read": {
			registry: &stubDependencyRegistry{err: errors.New("boom")}, expected: &tidcommon.InternalServerError,
		},
		"refuses a move when a provider did not report": {
			registry: &stubDependencyRegistry{resp: &resourcedependency.DependenciesResponse{}},
			expected: &tidcommon.InternalServerError,
		},
		"refuses a move without a dependency registry": {expected: &tidcommon.InternalServerError},
	} {
		suite.Run(name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			expectExisting(store)
			expectChildren(store, testOUID)

			_, err := moveServiceWith(store, tc.registry).UpdateOrganizationUnit(context.Background(), testOUID,
				request(testOtherProjectID, nil))

			suite.Equal(tc.expected, err)
			store.AssertNotCalled(suite.T(), "UpdateOrganizationUnit", mock.Anything, mock.Anything)
		})
	}

	suite.Run("places a unit of no project in a project with its resources", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		legacy := existing
		legacy.ProjectID = ""
		store.On("GetOrganizationUnit", mock.Anything, testOUID).Return(legacy, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testOUID).Return(false).Once()
		expectChildren(store, testOUID)
		expectMoved(store, testOUID)

		updated, err := moveServiceWith(store, &stubDependencyRegistry{resp: blockingDeps()}).UpdateOrganizationUnit(
			context.Background(), testOUID, request(testOtherProjectID, nil))

		suite.Nil(err)
		suite.Equal(testOtherProjectID, updated.ProjectID)
	})

	suite.Run("refuses a project that does not exist", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testOtherProjectID,
			security.ResourceTypeOU).Return(notFoundProject()).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.UpdateOrganizationUnit(context.Background(), testOUID, request(testOtherProjectID, nil))

		suite.Equal(&ErrorInvalidProject, err)
	})

	suite.Run("refuses a new parent in another project", func() {
		parentID := testParentOUID
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectExisting(store)
		store.On("IsOrganizationUnitExists", mock.Anything, parentID).Return(true, nil).Once()
		store.On("GetOrganizationUnit", mock.Anything, parentID).
			Return(OrganizationUnit{ID: parentID, ProjectID: testOtherProjectID}, nil).Twice()
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ValidateProjectType(mock.Anything, testProjectID, security.ResourceTypeOU).Return(nil).Once()
		service := suite.newProjectService(store, checker)

		_, err := service.UpdateOrganizationUnit(context.Background(), testOUID, request("", &parentID))

		suite.Equal(&ErrorParentInAnotherProject, err)
	})
}

// A placement listing leads with the system organization unit, then lists the project's top organization units.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitPlacementList() {
	systemUnit := OrganizationUnit{ID: testSystemOUID, Handle: "default", Name: "Default"}
	expectSystem := func(store *organizationUnitStoreInterfaceMock) {
		store.On("GetOrganizationUnit", mock.Anything, testSystemOUID).Return(systemUnit, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, testSystemOUID).Return(false).Once()
	}
	expectProject := func(store *organizationUnitStoreInterfaceMock, total, limit, offset int, ids ...string) {
		units := make([]OrganizationUnitBasic, 0, len(ids))
		for _, id := range ids {
			units = append(units, OrganizationUnitBasic{ID: id, ProjectID: testProjectID})
		}
		store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
			(*tidcommon.FilterGroup)(nil)).Return(total, nil).Once()
		store.On("GetOrganizationUnitListByProject", mock.Anything, testProjectID, limit, offset,
			(*tidcommon.FilterGroup)(nil)).Return(units, nil).Once()
	}
	existingProject := func() *projectCheckerMock {
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ProjectExists(mock.Anything, testProjectID).Return(true, nil).Once()
		return checker
	}
	ids := func(resp *OrganizationUnitListResponse) []string {
		out := make([]string, 0, len(resp.OrganizationUnits))
		for _, unit := range resp.OrganizationUnits {
			out = append(out, unit.ID)
		}
		return out
	}

	suite.Run("leads the first page with the system organization unit", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		expectProject(store, 2, 2, 0, "ou-a", "ou-b")
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 3, 0)

		suite.Nil(err)
		suite.Equal([]string{testSystemOUID, "ou-a", "ou-b"}, ids(resp))
		suite.True(resp.OrganizationUnits[0].IsSystem)
		suite.Equal("Default", resp.OrganizationUnits[0].Name)
		suite.False(resp.OrganizationUnits[1].IsSystem)
		suite.Equal(3, resp.TotalResults)
		suite.Equal(3, resp.Count)
	})

	suite.Run("shifts later pages by the system organization unit", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		expectProject(store, 4, 2, 1, "ou-b", "ou-c")
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 2, 2)

		suite.Nil(err)
		suite.Equal([]string{"ou-b", "ou-c"}, ids(resp))
		suite.Equal(5, resp.TotalResults)
	})

	suite.Run("counts the project's units on a page with room for the system one alone", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		expectProject(store, 2, 1, 0, "ou-a")
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 1, 0)

		suite.Nil(err)
		suite.Equal([]string{testSystemOUID}, ids(resp))
		suite.Equal(3, resp.TotalResults)
	})

	suite.Run("lists the system organization unit for a project without units", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		expectProject(store, 0, 9, 0)
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 10, 0)

		suite.Nil(err)
		suite.Equal([]string{testSystemOUID}, ids(resp))
		suite.Equal(1, resp.TotalResults)
	})

	suite.Run("leaves out the system organization unit a caller cannot list", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{"ou-a"}).
			Return([]OrganizationUnitBasic{{ID: "ou-a", ProjectID: testProjectID}}, nil).Once()
		authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
			Return(&sysauthz.AccessibleResources{IDs: []string{"ou-a"}}, nil)
		service := suite.newService(store, authz)
		service.SetProjectChecker(existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 10, 0)

		suite.Nil(err)
		suite.Equal([]string{"ou-a"}, ids(resp))
		suite.Equal(1, resp.TotalResults)
	})

	suite.Run("lists the project's units alone when no system organization unit is configured", func() {
		config.ResetServerRuntime()
		suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{}))
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectProject(store, 1, 10, 0, "ou-a")
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 10, 0)

		suite.Nil(err)
		suite.Equal([]string{"ou-a"}, ids(resp))
	})

	suite.Run("lists none for a project that does not exist or is not named", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		checker := newProjectCheckerMock(suite.T())
		checker.EXPECT().ProjectExists(mock.Anything, testProjectID).Return(false, nil).Once()
		service := suite.newProjectService(store, checker)

		for _, projectID := range []string{testProjectID, ""} {
			resp, err := service.GetOrganizationUnitPlacementList(context.Background(), projectID, "", 10, 0)

			suite.Nil(err)
			suite.Empty(resp.OrganizationUnits)
			suite.Zero(resp.TotalResults)
		}
	})

	for name, tc := range map[string]struct {
		setup    func(*organizationUnitStoreInterfaceMock, *projectCheckerMock)
		limit    int
		expected *tidcommon.ServiceError
	}{
		"refuses an invalid page": {limit: 0, expected: &ErrorInvalidLimit},
		"fails when the project cannot be checked": {
			limit: 10,
			setup: func(_ *organizationUnitStoreInterfaceMock, checker *projectCheckerMock) {
				checker.EXPECT().ProjectExists(mock.Anything, testProjectID).
					Return(false, &tidcommon.InternalServerError).Once()
			},
			expected: &tidcommon.InternalServerError,
		},
		"fails when the system organization unit cannot be read": {
			limit: 10,
			setup: func(store *organizationUnitStoreInterfaceMock, checker *projectCheckerMock) {
				checker.EXPECT().ProjectExists(mock.Anything, testProjectID).Return(true, nil).Once()
				store.On("GetOrganizationUnit", mock.Anything, testSystemOUID).
					Return(OrganizationUnit{}, errors.New("boom")).Once()
			},
			expected: &tidcommon.InternalServerError,
		},
		"fails when the project's units cannot be listed": {
			limit: 10,
			setup: func(store *organizationUnitStoreInterfaceMock, checker *projectCheckerMock) {
				checker.EXPECT().ProjectExists(mock.Anything, testProjectID).Return(true, nil).Once()
				expectSystem(store)
				store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
					(*tidcommon.FilterGroup)(nil)).Return(0, errors.New("boom")).Once()
			},
			expected: &tidcommon.InternalServerError,
		},
	} {
		suite.Run(name, func() {
			suite.useSystemOU()
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			checker := newProjectCheckerMock(suite.T())
			if tc.setup != nil {
				tc.setup(store, checker)
			}
			service := suite.newProjectService(store, checker)

			_, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", tc.limit, 0)

			suite.Equal(tc.expected, err)
		})
	}

	suite.Run("keeps the system organization unit and the project's units under it within the system one", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		systemParent := testSystemOUID
		store.On("GetOrganizationUnitChildrenCountInProject", mock.Anything, testSystemOUID, testProjectID).
			Return(1, nil).Once()
		store.On("GetOrganizationUnitChildrenListInProject", mock.Anything, testSystemOUID, testProjectID, 9, 0).
			Return([]OrganizationUnitBasic{
				{ID: "under-system", ProjectID: testProjectID, Parent: &systemParent},
			}, nil).Once()
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(
			context.Background(), testProjectID, testSystemOUID, 10, 0)

		suite.Nil(err)
		suite.Equal([]string{testSystemOUID, "under-system"}, ids(resp))
		suite.True(resp.OrganizationUnits[0].IsSystem)
		suite.Equal(2, resp.TotalResults)
	})

	suite.Run("pages the placements within the system organization unit", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		systemParent := testSystemOUID
		store.On("GetOrganizationUnitChildrenCountInProject", mock.Anything, testSystemOUID, testProjectID).
			Return(2, nil).Once()
		store.On("GetOrganizationUnitChildrenListInProject", mock.Anything, testSystemOUID, testProjectID, 2, 0).
			Return([]OrganizationUnitBasic{
				{ID: "under-a", ProjectID: testProjectID, Parent: &systemParent},
				{ID: "under-b", ProjectID: testProjectID, Parent: &systemParent},
			}, nil).Once()
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(
			context.Background(), testProjectID, testSystemOUID, 2, 1)

		suite.Nil(err)
		suite.Equal([]string{"under-a", "under-b"}, ids(resp))
		suite.Equal(3, resp.TotalResults)
		suite.Equal(2, resp.StartIndex)
	})

	suite.Run("lists a unit of the project alone within it", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, "project-ou").
			Return(OrganizationUnit{ID: "project-ou", Name: "Retail", ProjectID: testProjectID}, nil).Once()
		store.On("IsOrganizationUnitDeclarative", mock.Anything, "project-ou").Return(false).Once()
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "project-ou", 10, 0)

		suite.Nil(err)
		suite.Equal([]string{"project-ou"}, ids(resp))
		suite.False(resp.OrganizationUnits[0].IsSystem)
		suite.Equal(1, resp.TotalResults)
	})

	for name, unit := range map[string]OrganizationUnit{
		"lists none within a unit of another project": {ID: "other-ou", ProjectID: testOtherProjectID},
		"lists none within a unit of no project":      {ID: "other-ou"},
	} {
		suite.Run(name, func() {
			suite.useSystemOU()
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			store.On("GetOrganizationUnit", mock.Anything, "other-ou").Return(unit, nil).Once()
			service := suite.newProjectService(store, existingProject())

			resp, err := service.GetOrganizationUnitPlacementList(
				context.Background(), testProjectID, "other-ou", 10, 0)

			suite.Nil(err)
			suite.Empty(resp.OrganizationUnits)
			suite.Zero(resp.TotalResults)
		})
	}

	suite.Run("lists none within a unit that does not exist", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, "missing-ou").
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).Once()
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "missing-ou", 10, 0)

		suite.Nil(err)
		suite.Empty(resp.OrganizationUnits)
	})

	suite.Run("lists none within a unit of the project the caller cannot list", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, "project-ou").
			Return(OrganizationUnit{ID: "project-ou", ProjectID: testProjectID}, nil).Once()
		authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
			Return(&sysauthz.AccessibleResources{IDs: []string{"another-ou"}}, nil)
		service := suite.newService(store, authz)
		service.SetProjectChecker(existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "project-ou", 10, 0)

		suite.Nil(err)
		suite.Empty(resp.OrganizationUnits)
	})

	for name, setup := range map[string]func(*organizationUnitStoreInterfaceMock) string{
		"fails when the unit within cannot be read": func(store *organizationUnitStoreInterfaceMock) string {
			store.On("GetOrganizationUnit", mock.Anything, "project-ou").
				Return(OrganizationUnit{}, errors.New("boom")).Once()
			return "project-ou"
		},
		"fails when the project's units under the system one cannot be counted": func(
			store *organizationUnitStoreInterfaceMock) string {
			store.On("GetOrganizationUnitChildrenCountInProject", mock.Anything, testSystemOUID, testProjectID).
				Return(0, errors.New("boom")).Once()
			return testSystemOUID
		},
		"fails when the project's units under the system one cannot be listed": func(
			store *organizationUnitStoreInterfaceMock) string {
			store.On("GetOrganizationUnitChildrenCountInProject", mock.Anything, testSystemOUID, testProjectID).
				Return(1, nil).Once()
			store.On("GetOrganizationUnitChildrenListInProject", mock.Anything, testSystemOUID, testProjectID, 9, 0).
				Return(nil, errors.New("boom")).Once()
			return testSystemOUID
		},
	} {
		suite.Run(name, func() {
			suite.useSystemOU()
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			within := setup(store)
			if within == testSystemOUID {
				expectSystem(store)
			}
			service := suite.newProjectService(store, existingProject())

			_, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, within, 10, 0)

			suite.Equal(&tidcommon.InternalServerError, err)
		})
	}

	suite.Run("refuses the units under the system one past the composite store's limit", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		store.On("GetOrganizationUnitChildrenCountInProject", mock.Anything, testSystemOUID, testProjectID).
			Return(1, nil).Once()
		store.On("GetOrganizationUnitChildrenListInProject", mock.Anything, testSystemOUID, testProjectID, 9, 0).
			Return(nil, ErrResultLimitExceededInCompositeMode).Once()
		service := suite.newProjectService(store, existingProject())

		_, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, testSystemOUID, 10, 0)

		suite.Equal(&ErrorResultLimitExceeded, err)
	})

	suite.Run("refuses the units under the system one when counting them passes the composite store's limit", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		store.On("GetOrganizationUnitChildrenCountInProject", mock.Anything, testSystemOUID, testProjectID).
			Return(0, ErrResultLimitExceededInCompositeMode).Once()
		service := suite.newProjectService(store, existingProject())

		_, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, testSystemOUID, 10, 0)

		suite.Equal(&ErrorResultLimitExceeded, err)
	})

	suite.Run("keeps the units under the system one the caller can list within it", func() {
		suite.useSystemOU()
		systemParent := testSystemOUID
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		expectSystem(store)
		store.On("GetOrganizationUnitsByIDs", mock.Anything, []string{testSystemOUID, "under-system", "project-root",
			"other-under-system"}).Return([]OrganizationUnitBasic{
			{ID: testSystemOUID},
			{ID: "under-system", ProjectID: testProjectID, Parent: &systemParent},
			{ID: "project-root", ProjectID: testProjectID},
			{ID: "other-under-system", ProjectID: testOtherProjectID, Parent: &systemParent},
		}, nil).Once()
		authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authz.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
			Return(&sysauthz.AccessibleResources{
				IDs: []string{testSystemOUID, "under-system", "project-root", "other-under-system"},
			}, nil)
		service := suite.newService(store, authz)
		service.SetProjectChecker(existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(
			context.Background(), testProjectID, testSystemOUID, 10, 0)

		suite.Nil(err)
		suite.Equal([]string{testSystemOUID, "under-system"}, ids(resp))
		suite.Equal(2, resp.TotalResults)
	})

	suite.Run("does not list a system organization unit that does not exist", func() {
		suite.useSystemOU()
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnit", mock.Anything, testSystemOUID).
			Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).Once()
		expectProject(store, 1, 10, 0, "ou-a")
		service := suite.newProjectService(store, existingProject())

		resp, err := service.GetOrganizationUnitPlacementList(context.Background(), testProjectID, "", 10, 0)

		suite.Nil(err)
		suite.Equal([]string{"ou-a"}, ids(resp))
	})
}

// A project lists its top organization units: the ones whose parent is not in the project.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_GetOrganizationUnitListByProject() {
	suite.Run("lists none for an empty project ID", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := service.GetOrganizationUnitListByProject(context.Background(), "", 10, 0, nil)

		suite.Nil(err)
		suite.Empty(resp.OrganizationUnits)
		suite.Zero(resp.TotalResults)
	})

	suite.Run("refuses a filter on an unknown attribute", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))
		f := &tidcommon.FilterGroup{Clauses: []tidcommon.FilterClause{
			{Expr: tidcommon.FilterExpression{Attribute: "unknown", Operator: tidcommon.OperatorEq, Value: "x"}},
		}}

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, f)

		suite.Equal(&ErrorInvalidFilter, err)
	})

	suite.Run("refuses an invalid page", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 0, 0, nil)

		suite.Equal(&ErrorInvalidLimit, err)
	})

	suite.Run("lists the project's organization units", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
			(*tidcommon.FilterGroup)(nil)).Return(1, nil).Once()
		store.On("GetOrganizationUnitListByProject", mock.Anything, testProjectID, 10, 0,
			(*tidcommon.FilterGroup)(nil)).
			Return([]OrganizationUnitBasic{{ID: "ou-a", ProjectID: testProjectID}}, nil).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		resp, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, nil)

		suite.Nil(err)
		suite.Equal(1, resp.TotalResults)
		suite.Equal("ou-a", resp.OrganizationUnits[0].ID)
		suite.Equal(testProjectID, resp.OrganizationUnits[0].ProjectID)
	})

	suite.Run("reports a composite count over the limit", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
			(*tidcommon.FilterGroup)(nil)).Return(0, ErrResultLimitExceededInCompositeMode).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, nil)

		suite.Equal(&ErrorResultLimitExceeded, err)
	})

	suite.Run("fails when the project's organization units cannot be counted", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
			(*tidcommon.FilterGroup)(nil)).Return(0, errors.New("boom")).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, nil)

		suite.Equal(&tidcommon.InternalServerError, err)
	})

	suite.Run("reports a composite listing over the limit", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
			(*tidcommon.FilterGroup)(nil)).Return(2000, nil).Once()
		store.On("GetOrganizationUnitListByProject", mock.Anything, testProjectID, 10, 0,
			(*tidcommon.FilterGroup)(nil)).Return(nil, ErrResultLimitExceededInCompositeMode).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, nil)

		suite.Equal(&ErrorResultLimitExceeded, err)
	})

	suite.Run("fails when the project's organization units cannot be listed", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
			(*tidcommon.FilterGroup)(nil)).Return(1, nil).Once()
		store.On("GetOrganizationUnitListByProject", mock.Anything, testProjectID, 10, 0,
			(*tidcommon.FilterGroup)(nil)).Return(nil, errors.New("boom")).Once()
		service := suite.newService(store, newAllowAllAuthz(suite.T()))

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, nil)

		suite.Equal(&tidcommon.InternalServerError, err)
	})

	suite.Run("lists only the accessible organization units in the project", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		ids := []string{"ou-a", "ou-b", "ou-c"}
		store.On("GetOrganizationUnitsByIDs", mock.Anything, ids).Return([]OrganizationUnitBasic{
			{ID: "ou-a", ProjectID: testProjectID}, {ID: "ou-b", ProjectID: testOtherProjectID},
			{ID: "ou-c", ProjectID: testProjectID},
		}, nil).Once()
		authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authz.On("GetAccessibleResources", mock.Anything, security.ActionListOUs, security.ResourceTypeOU).
			Return(&sysauthz.AccessibleResources{IDs: ids}, nil).Once()
		service := suite.newService(store, authz)

		resp, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 1, 0, nil)

		suite.Nil(err)
		suite.Equal(2, resp.TotalResults)
		suite.Equal("ou-a", resp.OrganizationUnits[0].ID)
		suite.Require().NotEmpty(resp.Links)
		suite.Contains(resp.Links[0].Href, "projectId="+testProjectID)
	})

	suite.Run("fails when the accessible organization units cannot be resolved", func() {
		store := newOrganizationUnitStoreInterfaceMock(suite.T())
		authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authz.On("GetAccessibleResources", mock.Anything, security.ActionListOUs, security.ResourceTypeOU).
			Return(nil, &tidcommon.InternalServerError).Once()
		service := suite.newService(store, authz)

		_, err := service.GetOrganizationUnitListByProject(context.Background(), testProjectID, 10, 0, nil)

		suite.Equal(&tidcommon.InternalServerError, err)
	})
}

// A project still has organization units while one of its top organization units remains.
func (suite *OrganizationUnitServiceTestSuite) TestOUService_ProjectHasOrganizationUnits() {
	for name, tc := range map[string]struct {
		count    int
		storeErr error
		expected bool
	}{
		"with organization units":    {count: 1, expected: true},
		"without organization units": {count: 0, expected: false},
		"store failure":              {storeErr: errors.New("boom")},
		"more than a composite read": {storeErr: ErrResultLimitExceededInCompositeMode, expected: true},
	} {
		suite.Run(name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			store.On("GetOrganizationUnitListCountByProject", mock.Anything, testProjectID,
				(*tidcommon.FilterGroup)(nil)).Return(tc.count, tc.storeErr).Once()
			service := suite.newService(store, newAllowAllAuthz(suite.T()))

			has, err := service.ProjectHasOrganizationUnits(context.Background(), testProjectID)

			if tc.storeErr != nil && !tc.expected {
				suite.Equal(&tidcommon.InternalServerError, err)
				return
			}
			suite.Nil(err)
			suite.Equal(tc.expected, has)
		})
	}
}

// notFoundProject is the error the project service returns for a project that does not exist.
func notFoundProject() *tidcommon.ServiceError {
	return &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.ProjectNotFoundErrorCode}
}

// typeNotManaged is the error the project service returns for a project that does not manage the type.
func typeNotManaged() *tidcommon.ServiceError {
	return &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.TypeNotManagedErrorCode}
}

// expectTypedOUCreateChecks sets the store calls a create under parent makes before the organization unit type
// is checked.
func expectTypedOUCreateChecks(store *organizationUnitStoreInterfaceMock, parent *string) {
	if parent != nil {
		store.On("IsOrganizationUnitExists", mock.Anything, *parent).Return(true, nil).Once()
	}
	store.On("CheckOrganizationUnitNameConflict", mock.Anything, "Partner A", parent).Return(false, nil).Once()
	store.On("CheckOrganizationUnitHandleConflict", mock.Anything, "partner-a", parent).Return(false, nil).Once()
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_CreateOrganizationUnit_TypeChecks() {
	parentID := testParentOUID
	grandID := "grand-1"
	attributes := json.RawMessage(`{"registrationNo":"REG-1"}`)
	testCases := []struct {
		name    string
		parent  *string
		ouType  string
		attrs   json.RawMessage
		setup   func(*organizationUnitStoreInterfaceMock, *OUEntityStoreMock)
		wantErr *tidcommon.ServiceError
	}{
		{
			name:    "attributes without a type",
			parent:  &parentID,
			attrs:   attributes,
			wantErr: &ErrorInvalidOUAttributes,
		},
		{
			name:   "unknown type",
			parent: &parentID,
			ouType: "partner",
			attrs:  attributes,
			setup: func(_ *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return("", &ErrorInvalidOUType).Once()
			},
			wantErr: &ErrorInvalidOUType,
		},
		{
			name:   "custom type on a root organization unit",
			ouType: "partner",
			attrs:  attributes,
			setup: func(_ *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return(grandID, nil).Once()
			},
			wantErr: &ErrorOUTypeNotAllowed,
		},
		{
			name:   "type owned outside the ancestors",
			parent: &parentID,
			ouType: "partner",
			attrs:  attributes,
			setup: func(store *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return("other-1", nil).Once()
				store.On("GetOrganizationUnit", mock.Anything, parentID).
					Return(OrganizationUnit{ID: parentID}, nil).Once()
			},
			wantErr: &ErrorOUTypeNotAllowed,
		},
		{
			name:   "hierarchy lookup fails",
			parent: &parentID,
			ouType: "partner",
			attrs:  attributes,
			setup: func(store *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return(grandID, nil).Once()
				store.On("GetOrganizationUnit", mock.Anything, parentID).
					Return(OrganizationUnit{}, errors.New("boom")).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name:   "attributes do not match the schema",
			parent: &parentID,
			ouType: "partner",
			attrs:  attributes,
			setup: func(_ *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return(parentID, nil).Once()
				entityStore.On("ValidateOUEntity", mock.Anything, "partner", attributes).
					Return(&ErrorInvalidOUAttributes).Once()
			},
			wantErr: &ErrorInvalidOUAttributes,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			entityStore := NewOUEntityStoreMock(suite.T())
			service.entityStore = entityStore
			expectTypedOUCreateChecks(store, tc.parent)
			if tc.setup != nil {
				tc.setup(store, entityStore)
			}

			_, err := service.CreateOrganizationUnit(context.Background(), OrganizationUnitRequestWithID{
				Handle: "partner-a", Name: "Partner A", Parent: tc.parent, Type: tc.ouType, Attributes: tc.attrs,
			})

			suite.Require().Equal(tc.wantErr, err)
			store.AssertNotCalled(suite.T(), "CreateOrganizationUnit", mock.Anything, mock.Anything)
			entityStore.AssertNotCalled(suite.T(), "CreateOUEntity",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_CreateOrganizationUnit_WithType() {
	parentID := testParentOUID
	grandID := "grand-1"
	attributes := json.RawMessage(`{"registrationNo":"REG-1"}`)
	testCases := []struct {
		name      string
		parent    *string
		ouType    string
		attrs     json.RawMessage
		wantAttrs json.RawMessage
		setup     func(*organizationUnitStoreInterfaceMock, *OUEntityStoreMock)
	}{
		{
			name:      "type owned by the parent",
			parent:    &parentID,
			ouType:    "partner",
			attrs:     attributes,
			wantAttrs: attributes,
			setup: func(_ *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return(parentID, nil).Once()
			},
		},
		{
			name:      "type owned by a higher ancestor",
			parent:    &parentID,
			ouType:    "partner",
			attrs:     attributes,
			wantAttrs: attributes,
			setup: func(store *organizationUnitStoreInterfaceMock, entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return(grandID, nil).Once()
				store.On("GetOrganizationUnit", mock.Anything, parentID).
					Return(OrganizationUnit{ID: parentID, Parent: &grandID}, nil).Once()
			},
		},
		{
			name:      "default type on a root organization unit, without attributes",
			ouType:    defaultOUTypeHandle,
			wantAttrs: json.RawMessage("{}"),
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			entityStore := NewOUEntityStoreMock(suite.T())
			service.entityStore = entityStore
			expectTypedOUCreateChecks(store, tc.parent)
			if tc.setup != nil {
				tc.setup(store, entityStore)
			}
			entityStore.On("ValidateOUEntity", mock.Anything, tc.ouType, tc.wantAttrs).Return(nil).Once()
			store.On("CreateOrganizationUnit", mock.Anything, mock.AnythingOfType("OrganizationUnit")).
				Return(nil).Once()
			entityStore.On("CreateOUEntity", mock.Anything, mock.AnythingOfType("string"), "", tc.ouType,
				tc.wantAttrs).Return(nil).Once()

			created, err := service.CreateOrganizationUnit(context.Background(), OrganizationUnitRequestWithID{
				Handle: "partner-a", Name: "Partner A", Parent: tc.parent, Type: tc.ouType, Attributes: tc.attrs,
			})

			suite.Require().Nil(err)
			suite.Equal(tc.ouType, created.Type)
			suite.JSONEq(string(tc.wantAttrs), string(created.Attributes))
			entityStore.AssertCalled(suite.T(), "CreateOUEntity", mock.Anything, created.ID, "", tc.ouType,
				tc.wantAttrs)
		})
	}
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_CreateOrganizationUnit_EntityWriteFails() {
	parentID := testParentOUID
	attributes := json.RawMessage(`{"registrationNo":"REG-1"}`)
	store := newOrganizationUnitStoreInterfaceMock(suite.T())
	service := suite.newService(store, newAllowAllAuthz(suite.T()))
	entityStore := NewOUEntityStoreMock(suite.T())
	service.entityStore = entityStore
	expectTypedOUCreateChecks(store, &parentID)
	entityStore.On("GetOUTypeOwner", mock.Anything, "partner").Return(parentID, nil).Once()
	entityStore.On("ValidateOUEntity", mock.Anything, "partner", attributes).Return(nil).Once()
	store.On("CreateOrganizationUnit", mock.Anything, mock.AnythingOfType("OrganizationUnit")).Return(nil).Once()
	entityStore.On("CreateOUEntity", mock.Anything, mock.AnythingOfType("string"), "", "partner", attributes).
		Return(&ErrorOUAttributeConflict).Once()

	_, err := service.CreateOrganizationUnit(context.Background(), OrganizationUnitRequestWithID{
		Handle: "partner-a", Name: "Partner A", Parent: &parentID, Type: "partner", Attributes: attributes,
	})

	suite.Require().Equal(&ErrorOUAttributeConflict, err)
}

func (suite *OrganizationUnitServiceTestSuite) TestOUService_DeleteOrganizationUnit_Entity() {
	testCases := []struct {
		name    string
		setup   func(*OUEntityStoreMock)
		wantErr *tidcommon.ServiceError
	}{
		{
			name: "deletes the entity of a unit with a type",
			setup: func(entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUEntity", mock.Anything, "ou-1").
					Return("partner", json.RawMessage(`{}`), nil).Once()
				entityStore.On("DeleteOUEntity", mock.Anything, "ou-1").Return(nil).Once()
			},
		},
		{
			name: "entity read fails",
			setup: func(entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUEntity", mock.Anything, "ou-1").
					Return("", json.RawMessage(nil), &tidcommon.InternalServerError).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
		{
			name: "entity delete fails",
			setup: func(entityStore *OUEntityStoreMock) {
				entityStore.On("GetOUEntity", mock.Anything, "ou-1").
					Return("partner", json.RawMessage(`{}`), nil).Once()
				entityStore.On("DeleteOUEntity", mock.Anything, "ou-1").
					Return(&tidcommon.InternalServerError).Once()
			},
			wantErr: &tidcommon.InternalServerError,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			store := newOrganizationUnitStoreInterfaceMock(suite.T())
			store.On("IsOrganizationUnitExists", mock.Anything, "ou-1").Return(true, nil).Once()
			store.On("IsOrganizationUnitDeclarative", mock.Anything, "ou-1").Return(false).Once()
			store.On("DeleteOrganizationUnit", mock.Anything, "ou-1").Return(nil).Once()
			service := suite.newService(store, newAllowAllAuthz(suite.T()))
			service.dependencyRegistry = &stubDependencyRegistry{resp: emptyDeps()}
			entityStore := NewOUEntityStoreMock(suite.T())
			service.entityStore = entityStore
			tc.setup(entityStore)

			suite.Require().Equal(tc.wantErr, service.DeleteOrganizationUnit(context.Background(), "ou-1"))
		})
	}
}
