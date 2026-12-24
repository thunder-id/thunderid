// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package role

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/mocks/database/modelmock"
	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"

	"github.com/thunder-id/thunderid/internal/system/config"
	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

const testDeploymentID = "test-deployment-id"

// mockResult is a simple mock implementation of sql.Result.
type mockResult struct {
	lastInsertID int64
	rowsAffected int64
}

func (m *mockResult) LastInsertId() (int64, error) {
	return m.lastInsertID, nil
}

func (m *mockResult) RowsAffected() (int64, error) {
	return m.rowsAffected, nil
}

var _ sql.Result = (*mockResult)(nil)

// RoleStoreTestSuite is the test suite for roleStore.
type RoleStoreTestSuite struct {
	suite.Suite
	mockDBProvider *providermock.DBProviderInterfaceMock
	mockDBClient   *providermock.DBClientInterfaceMock
	mockTx         *modelmock.TxInterfaceMock
	store          *roleStore
}

// TestRoleStoreTestSuite runs the test suite.
func TestRoleStoreTestSuite(t *testing.T) {
	suite.Run(t, new(RoleStoreTestSuite))
}

// SetupTest sets up the test suite.
func (suite *RoleStoreTestSuite) SetupTest() {
	loadRuntimeForScope()
	suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
	suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
	suite.mockTx = modelmock.NewTxInterfaceMock(suite.T())
	suite.store = &roleStore{
		dbProvider: suite.mockDBProvider,
	}
}

func (suite *RoleStoreTestSuite) TestGetRoleListCount() {
	testCases := []struct {
		name          string
		setupMocks    func()
		expectedCount int
		shouldErr     bool
		checkError    func(error) bool
	}{
		{
			name: "Success",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCount, testDeploymentID).
					Return([]map[string]interface{}{
						{"total": int64(10)},
					}, nil)
			},
			expectedCount: 10,
			shouldErr:     false,
		},
		{
			name: "QueryError",
			setupMocks: func() {
				queryError := errors.New("query error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCount, testDeploymentID).
					Return(nil, queryError)
			},
			expectedCount: 0,
			shouldErr:     true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to execute count query")
				return true
			},
		},
		{
			name: "DBClientError",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			expectedCount: 0,
			shouldErr:     true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			// Create fresh mocks for each test case
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			count, err := suite.store.GetRoleListCount(context.Background())

			if tc.shouldErr {
				suite.Error(err)
				suite.Equal(tc.expectedCount, count)
				if tc.checkError != nil {
					tc.checkError(err)
				}
			} else {
				suite.NoError(err)
				suite.Equal(tc.expectedCount, count)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetRoleList() {
	testCases := []struct {
		name          string
		limit         int
		offset        int
		setupMocks    func()
		expectedRoles []Role
		shouldErr     bool
		checkError    func(error) bool
	}{
		{
			name:   "Success",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleList, 10, 0, testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
						{"id": "role2", "name": "User", "description": "User role", "ou_id": "ou1"},
					}, nil)
			},
			expectedRoles: []Role{
				{ID: "role1", Name: "Admin"},
				{ID: "role2", Name: "User"},
			},
			shouldErr: false,
		},
		{
			name:   "QueryError",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				queryError := errors.New("query error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleList, 10, 0, testDeploymentID).
					Return(nil, queryError)
			},
			shouldErr: true,
		},
		{
			name:   "InvalidRowData",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleList, 10, 0, testDeploymentID).
					Return([]map[string]interface{}{
						{
							"id": 123, "name": "Admin",
							"description": "Admin role", "ou_id": "ou1",
						},
					}, nil)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to build role from result row")
				return true
			},
		},
		{
			name:   "DBClientError",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			// Create fresh mocks for each test case
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			roles, err := suite.store.GetRoleList(context.Background(), tc.limit, tc.offset)

			if tc.shouldErr {
				suite.Error(err)
				suite.Nil(roles)
				if tc.checkError != nil {
					tc.checkError(err)
				}
			} else {
				suite.NoError(err)
				suite.Len(roles, len(tc.expectedRoles))
				if len(tc.expectedRoles) > 0 {
					suite.Equal(tc.expectedRoles[0].ID, roles[0].ID)
					suite.Equal(tc.expectedRoles[0].Name, roles[0].Name)
				}
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetRoleListCountByOUID() {
	testCases := []struct {
		name          string
		setupMocks    func()
		expectedCount int
		shouldErr     bool
		checkError    func(error) bool
	}{
		{
			name: "Success",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.
					On("QueryContext", mock.Anything, queryGetRoleListCountByOUID, "ou1", testDeploymentID).
					Return([]map[string]interface{}{
						{"total": int64(3)},
					}, nil)
			},
			expectedCount: 3,
			shouldErr:     false,
		},
		{
			name: "QueryError",
			setupMocks: func() {
				queryError := errors.New("query error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.
					On("QueryContext", mock.Anything, queryGetRoleListCountByOUID, "ou1", testDeploymentID).
					Return(nil, queryError)
			},
			expectedCount: 0,
			shouldErr:     true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to execute count query")
				return true
			},
		},
		{
			name: "DBClientError",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			expectedCount: 0,
			shouldErr:     true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			count, err := suite.store.GetRoleListCountByOUID(context.Background(), "ou1")

			if tc.shouldErr {
				suite.Error(err)
				suite.Equal(tc.expectedCount, count)
				if tc.checkError != nil {
					tc.checkError(err)
				}
			} else {
				suite.NoError(err)
				suite.Equal(tc.expectedCount, count)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetRoleListByOUID() {
	testCases := []struct {
		name          string
		limit         int
		offset        int
		setupMocks    func()
		expectedRoles []Role
		shouldErr     bool
		checkError    func(error) bool
	}{
		{
			name:   "Success",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.
					On("QueryContext", mock.Anything, queryGetRoleListByOUID, "ou1", 10, 0, testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
					}, nil)
			},
			expectedRoles: []Role{
				{ID: "role1", Name: "Admin"},
			},
			shouldErr: false,
		},
		{
			name:   "QueryError",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				queryError := errors.New("query error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.
					On("QueryContext", mock.Anything, queryGetRoleListByOUID, "ou1", 10, 0, testDeploymentID).
					Return(nil, queryError)
			},
			shouldErr: true,
		},
		{
			name:   "InvalidRowData",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.
					On("QueryContext", mock.Anything, queryGetRoleListByOUID, "ou1", 10, 0, testDeploymentID).
					Return([]map[string]interface{}{
						{
							"id": 123, "name": "Admin",
							"description": "Admin role", "ou_id": "ou1",
						},
					}, nil)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to build role from result row")
				return true
			},
		},
		{
			name:   "DBClientError",
			limit:  10,
			offset: 0,
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			roles, err := suite.store.GetRoleListByOUID(context.Background(), "ou1", tc.limit, tc.offset)

			if tc.shouldErr {
				suite.Error(err)
				suite.Nil(roles)
				if tc.checkError != nil {
					tc.checkError(err)
				}
			} else {
				suite.NoError(err)
				suite.Len(roles, len(tc.expectedRoles))
				if len(tc.expectedRoles) > 0 {
					suite.Equal(tc.expectedRoles[0].ID, roles[0].ID)
					suite.Equal(tc.expectedRoles[0].Name, roles[0].Name)
				}
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestCreateRole() {
	testCases := []struct {
		name       string
		roleID     string
		roleDetail RoleCreationDetail
		setupMocks func()
		shouldErr  bool
		checkError func(error) bool
	}{
		{
			name:   "Success",
			roleID: "role1",
			roleDetail: RoleCreationDetail{
				Name:        "Test Role",
				Description: "Test Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{
					{ResourceServerID: "rs1", Permissions: []string{"perm1", "perm2"}},
				},
				Assignments: []RoleAssignment{{ID: "user1", Type: assigneeTypeEntity}},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRole, "role1", "ou1", nil,
					"Test Role",
					"Test Description", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm2", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRoleAssignment, "role1",
					"ou1", assigneeTypeEntity, "user1", "", testDeploymentID).Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "MultipleResourceServers",
			roleID: "role1",
			roleDetail: RoleCreationDetail{
				Name:        "Test Role",
				Description: "Test Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{
					{ResourceServerID: "rs1", Permissions: []string{"perm1"}},
					{ResourceServerID: "rs2", Permissions: []string{"perm2", "perm3"}},
				},
				Assignments: []RoleAssignment{},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRole, "role1", "ou1", nil,
					"Test Role",
					"Test Description", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs2",
					"perm2", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs2",
					"perm3", testDeploymentID).Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "ExecError",
			roleID: "role1",
			roleDetail: RoleCreationDetail{
				Name:        "Test Role",
				Description: "Test Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{},
				Assignments: []RoleAssignment{},
			},
			setupMocks: func() {
				execError := errors.New("insert failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRole, "role1", "ou1", nil,
					"Test Role",
					"Test Description", testDeploymentID).Return(int64(0), execError)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to execute query")
				return true
			},
		},
		{
			name:   "PermissionError",
			roleID: "role1",
			roleDetail: RoleCreationDetail{
				Name:        "Test Role",
				Description: "Test Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{
					{ResourceServerID: "rs1", Permissions: []string{"perm1"}},
				},
				Assignments: []RoleAssignment{},
			},
			setupMocks: func() {
				permError := errors.New("permission insert failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRole, "role1", "ou1", nil,
					"Test Role",
					"Test Description", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).Return(int64(0), permError)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to add permission to role")
				return true
			},
		},
		{
			name:   "AssignmentError",
			roleID: "role1",
			roleDetail: RoleCreationDetail{
				Name:        "Test Role",
				Description: "Test Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{},
				Assignments: []RoleAssignment{{ID: "user1", Type: assigneeTypeEntity}},
			},
			setupMocks: func() {
				assignError := errors.New("assignment insert failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRole, "role1", "ou1", nil,
					"Test Role",
					"Test Description", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRoleAssignment, "role1",
					"ou1", assigneeTypeEntity, "user1", "", testDeploymentID).
					Return(int64(0), assignError)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to add assignment to role")
				return true
			},
		},
		{
			name:       "DBClientError",
			roleID:     "role1",
			roleDetail: RoleCreationDetail{},
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			// Create fresh mocks for each test case
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.mockTx = modelmock.NewTxInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			err := suite.store.CreateRole(context.Background(), tc.roleID, tc.roleDetail)

			if tc.shouldErr {
				suite.Error(err)
				if tc.checkError != nil {
					tc.checkError(err)
				}
			} else {
				suite.NoError(err)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetRole() {
	testCases := []struct {
		name               string
		roleID             string
		setupMocks         func()
		expectedRole       *RoleWithPermissions
		shouldErr          bool
		checkError         func(error) bool
		checkPermissions   bool
		expectedPermCount  int
		expectedPermLength []int
	}{
		{
			name:   "Success",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
					}, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolePermissions, "role1",
					testDeploymentID).
					Return([]map[string]interface{}{
						{"resource_server_id": "rs1", "permission": "perm1"},
						{"resource_server_id": "rs1", "permission": "perm2"},
					}, nil)
			},
			expectedRole: &RoleWithPermissions{
				ID:   "role1",
				Name: "Admin",
			},
			shouldErr:          false,
			checkPermissions:   true,
			expectedPermCount:  1,
			expectedPermLength: []int{2},
		},
		{
			name:   "MultipleResourceServers",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
					}, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolePermissions, "role1",
					testDeploymentID).
					Return([]map[string]interface{}{
						{"resource_server_id": "rs1", "permission": "read:users"},
						{"resource_server_id": "rs1", "permission": "write:users"},
						{"resource_server_id": "rs2", "permission": "read:posts"},
						{"resource_server_id": "rs2", "permission": "write:posts"},
					}, nil)
			},
			shouldErr:          false,
			checkPermissions:   true,
			expectedPermCount:  2,
			expectedPermLength: []int{2, 2},
		},
		{
			name:   "EmptyPermissions",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1",
					testDeploymentID).Return([]map[string]interface{}{
					{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
				}, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolePermissions, "role1",
					testDeploymentID).
					Return([]map[string]interface{}{}, nil)
			},
			shouldErr:         false,
			checkPermissions:  true,
			expectedPermCount: 0,
		},
		{
			name:   "NotFound",
			roleID: "nonexistent",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "nonexistent",
					testDeploymentID).
					Return([]map[string]interface{}{}, nil)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Equal(ErrRoleNotFound, err)
				return true
			},
		},
		{
			name:   "MultipleResults",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1",
					testDeploymentID).Return([]map[string]interface{}{
					{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
					{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
				}, nil)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "unexpected number of results")
				return true
			},
		},
		{
			name:   "InvalidPermissionType",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1",
					testDeploymentID).Return([]map[string]interface{}{
					{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
				}, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolePermissions, "role1",
					testDeploymentID).Return([]map[string]interface{}{
					{"resource_server_id": "rs1", "permission": 123}, // Invalid type
				}, nil)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to parse permission as string")
				return true
			},
		},
		{
			name:   "PermissionsQueryError",
			roleID: "role1",
			setupMocks: func() {
				dbError := errors.New("database query error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1",
					testDeploymentID).Return([]map[string]interface{}{
					{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
				}, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolePermissions, "role1",
					testDeploymentID).
					Return(nil, dbError)
			},
			shouldErr: true,
			checkError: func(err error) bool {
				suite.Contains(err.Error(), "failed to get role permissions")
				return true
			},
		},
		{
			name:   "DBClientError",
			roleID: "role1",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
		{
			name:   "QueryError",
			roleID: "role1",
			setupMocks: func() {
				queryError := errors.New("query failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1", testDeploymentID).
					Return(nil, queryError)
			},
			shouldErr: true,
		},
		{
			name:   "InvalidRowData",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleByID, "role1",
					testDeploymentID).Return([]map[string]interface{}{
					{"id": 123, "name": "Admin", "description": "Admin role", "ou_id": "ou1"}, // Invalid type
				}, nil)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			// Create fresh mocks for each test case
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			role, err := suite.store.GetRole(context.Background(), tc.roleID)

			if tc.shouldErr {
				suite.Error(err)
				suite.Empty(role.ID)
				if tc.checkError != nil {
					tc.checkError(err)
				}
			} else {
				suite.NoError(err)
				if tc.expectedRole != nil {
					suite.Equal(tc.expectedRole.ID, role.ID)
					suite.Equal(tc.expectedRole.Name, role.Name)
				}
				if tc.checkPermissions {
					suite.Len(role.Permissions, tc.expectedPermCount)
					for i, expectedLen := range tc.expectedPermLength {
						suite.Len(role.Permissions[i].Permissions, expectedLen)
					}
				}
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestIsRoleExist() {
	testCases := []struct {
		name          string
		roleID        string
		setupMocks    func()
		expectedExist bool
		shouldErr     bool
	}{
		{
			name:   "Exists",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleExists, "role1", testDeploymentID).
					Return([]map[string]interface{}{
						{"count": int64(1)},
					}, nil)
			},
			expectedExist: true,
			shouldErr:     false,
		},
		{
			name:   "DoesNotExist",
			roleID: "nonexistent",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleExists, "nonexistent",
					testDeploymentID).
					Return([]map[string]interface{}{
						{"count": int64(0)},
					}, nil)
			},
			expectedExist: false,
			shouldErr:     false,
		},
		{
			name:   "QueryError",
			roleID: "role1",
			setupMocks: func() {
				queryError := errors.New("query failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleExists, "role1", testDeploymentID).
					Return(nil, queryError)
			},
			expectedExist: false,
			shouldErr:     true,
		},
		{
			name:   "DBClientError",
			roleID: "role1",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			expectedExist: false,
			shouldErr:     true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			exists, err := suite.store.IsRoleExist(context.Background(), tc.roleID)

			if tc.shouldErr {
				suite.Error(err)
				suite.Equal(tc.expectedExist, exists)
			} else {
				suite.NoError(err)
				suite.Equal(tc.expectedExist, exists)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetRoleAssignments_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignments, "role1", 10, 0, testDeploymentID).
		Return([]map[string]interface{}{
			{"assignee_id": "user1", "assignee_type": "entity", "assignment_ou_id": "ou1", "sharing_policy_id": ""},
			{"assignee_id": "group1", "assignee_type": "group", "assignment_ou_id": "ou1", "sharing_policy_id": ""},
		}, nil)

	assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "", 10, 0)

	suite.NoError(err)
	suite.Len(assignments, 2)
	suite.Equal("user1", assignments[0].ID)
	suite.Equal(assigneeTypeEntity, assignments[0].Type)
}

func (suite *RoleStoreTestSuite) TestGetRoleAssignmentsCount_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignmentsCount, "role1", testDeploymentID).
		Return([]map[string]interface{}{
			{"total": int64(5)},
		}, nil)

	count, err := suite.store.GetRoleAssignmentsCount(context.Background(), "role1", "")

	suite.NoError(err)
	suite.Equal(5, count)
}

func (suite *RoleStoreTestSuite) TestDeleteRole() {
	testCases := []struct {
		name       string
		roleID     string
		setupMocks func()
		shouldErr  bool
	}{
		{
			name:   "Success",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRole, "role1", testDeploymentID).
					Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "NotFound",
			roleID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRole, "role1", testDeploymentID).
					Return(int64(0), nil)
			},
			shouldErr: false,
		},
		{
			name:   "ExecuteError",
			roleID: "role1",
			setupMocks: func() {
				execError := errors.New("delete failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRole, "role1", testDeploymentID).
					Return(int64(0), execError)
			},
			shouldErr: true,
		},
		{
			name:   "DBClientError",
			roleID: "role1",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			err := suite.store.DeleteRole(context.Background(), tc.roleID)

			if tc.shouldErr {
				suite.Error(err)
			} else {
				suite.NoError(err)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestUpdateRole() {
	testCases := []struct {
		name         string
		roleID       string
		roleDetail   RoleUpdateDetail
		setupMocks   func()
		shouldErr    bool
		errorMessage string
	}{
		{
			name:   "Success",
			roleID: "role1",
			roleDetail: RoleUpdateDetail{
				Name:        "Updated Role",
				Description: "Updated Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{
					{ResourceServerID: "rs1", Permissions: []string{"perm1"}},
				},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryUpdateRole, "ou1", nil, "Updated Role",
					"Updated Description", "role1", testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissions, "role1",
					testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).
					Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "NotFound",
			roleID: "nonexistent",
			roleDetail: RoleUpdateDetail{
				Name:        "Updated Role",
				Description: "Updated Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryUpdateRole, "ou1", nil, "Updated Role",
					"Updated Description", "nonexistent", testDeploymentID).
					Return(int64(0), nil)
			},
			shouldErr:    true,
			errorMessage: ErrRoleNotFound.Error(),
		},
		{
			name:   "MultipleResourceServers",
			roleID: "role1",
			roleDetail: RoleUpdateDetail{
				Name:        "Updated Role",
				Description: "Updated Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{
					{ResourceServerID: "rs1", Permissions: []string{"perm1"}},
					{ResourceServerID: "rs2", Permissions: []string{"perm2"}},
				},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryUpdateRole, "ou1", nil, "Updated Role",
					"Updated Description", "role1", testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissions, "role1",
					testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs2",
					"perm2", testDeploymentID).
					Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "DeletePermissionsError",
			roleID: "role1",
			roleDetail: RoleUpdateDetail{
				Name:        "Updated Role",
				Description: "Updated Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{},
			},
			setupMocks: func() {
				deleteError := errors.New("delete permissions failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryUpdateRole, "ou1", nil, "Updated Role",
					"Updated Description", "role1", testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissions, "role1",
					testDeploymentID).
					Return(int64(0), deleteError)
			},
			shouldErr:    true,
			errorMessage: "failed to delete existing role permissions",
		},
		{
			name:   "AddPermissionsError",
			roleID: "role1",
			roleDetail: RoleUpdateDetail{
				Name:        "Updated Role",
				Description: "Updated Description",
				OUID:        "ou1",
				Permissions: []ResourcePermissions{
					{ResourceServerID: "rs1", Permissions: []string{"perm1"}},
				},
			},
			setupMocks: func() {
				addError := errors.New("add permissions failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryUpdateRole, "ou1", nil, "Updated Role",
					"Updated Description", "role1", testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissions, "role1",
					testDeploymentID).Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).
					Return(int64(0), addError)
			},
			shouldErr:    true,
			errorMessage: "failed to assign permissions to role",
		},
		{
			name:       "DBClientError",
			roleID:     "role1",
			roleDetail: RoleUpdateDetail{},
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.mockTx = modelmock.NewTxInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			err := suite.store.UpdateRole(context.Background(), tc.roleID, tc.roleDetail)

			if tc.shouldErr {
				suite.Error(err)
				if tc.errorMessage != "" {
					suite.Contains(err.Error(), tc.errorMessage)
				}
			} else {
				suite.NoError(err)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestAddAssignments() {
	testCases := []struct {
		name         string
		roleID       string
		assignments  []RoleAssignment
		setupMocks   func()
		shouldErr    bool
		errorMessage string
	}{
		{
			name:   "Success",
			roleID: "role1",
			assignments: []RoleAssignment{
				{ID: testUserID1, Type: assigneeTypeEntity, OUID: "ou1"},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRoleAssignment, "role1",
					"ou1", assigneeTypeEntity, testUserID1, "", testDeploymentID).Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "ExecError",
			roleID: "role1",
			assignments: []RoleAssignment{
				{ID: testUserID1, Type: assigneeTypeEntity, OUID: "ou1"},
			},
			setupMocks: func() {
				execError := errors.New("insert failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRoleAssignment, "role1",
					"ou1", assigneeTypeEntity, testUserID1, "", testDeploymentID).Return(int64(0), execError)
			},
			shouldErr:    true,
			errorMessage: "failed to add assignment to role",
		},
		{
			name:        "DBClientError",
			roleID:      "role1",
			assignments: []RoleAssignment{},
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.mockTx = modelmock.NewTxInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			err := suite.store.AddAssignments(context.Background(), tc.roleID, tc.assignments)

			if tc.shouldErr {
				suite.Error(err)
				if tc.errorMessage != "" {
					suite.Contains(err.Error(), tc.errorMessage)
				}
			} else {
				suite.NoError(err)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestRemoveAssignments() {
	testCases := []struct {
		name         string
		roleID       string
		assignments  []RoleAssignment
		setupMocks   func()
		shouldErr    bool
		errorMessage string
	}{
		{
			name:   "Success",
			roleID: "role1",
			assignments: []RoleAssignment{
				{ID: "user1", Type: assigneeTypeEntity, OUID: "ou1"},
			},
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRoleAssignmentsByIDs, "role1",
					"ou1", assigneeTypeEntity, "user1", testDeploymentID).Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:   "ExecError",
			roleID: "role1",
			assignments: []RoleAssignment{
				{ID: "user1", Type: assigneeTypeEntity, OUID: "ou1"},
			},
			setupMocks: func() {
				execError := errors.New("delete failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRoleAssignmentsByIDs, "role1",
					"ou1", assigneeTypeEntity, "user1", testDeploymentID).Return(int64(0), execError)
			},
			shouldErr:    true,
			errorMessage: "failed to remove assignment from role",
		},
		{
			name:        "DBClientError",
			roleID:      "role1",
			assignments: []RoleAssignment{},
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			shouldErr: true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.mockTx = modelmock.NewTxInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			err := suite.store.RemoveAssignments(context.Background(), tc.roleID, tc.assignments)

			if tc.shouldErr {
				suite.Error(err)
				if tc.errorMessage != "" {
					suite.Contains(err.Error(), tc.errorMessage)
				}
			} else {
				suite.NoError(err)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestCheckRoleNameExists() {
	testCases := []struct {
		name          string
		ouID          string
		roleName      string
		setupMocks    func()
		expectedExist bool
		shouldErr     bool
	}{
		{
			name:     "Exists",
			ouID:     "ou1",
			roleName: "Admin",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleNameExists, "ou1", "Admin",
					testDeploymentID).
					Return([]map[string]interface{}{
						{"count": int64(1)},
					}, nil)
			},
			expectedExist: true,
			shouldErr:     false,
		},
		{
			name:     "DoesNotExist",
			ouID:     "ou1",
			roleName: "Admin",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleNameExists, "ou1", "Admin",
					testDeploymentID).
					Return([]map[string]interface{}{
						{"count": int64(0)},
					}, nil)
			},
			expectedExist: false,
			shouldErr:     false,
		},
		{
			name:     "QueryError",
			ouID:     "ou1",
			roleName: "Admin",
			setupMocks: func() {
				queryError := errors.New("query failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleNameExists, "ou1", "Admin",
					testDeploymentID).
					Return(nil, queryError)
			},
			expectedExist: false,
			shouldErr:     true,
		},
		{
			name:     "DBClientError",
			ouID:     "ou1",
			roleName: "Admin",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			expectedExist: false,
			shouldErr:     true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			exists, err := suite.store.CheckRoleNameExists(context.Background(), tc.ouID, tc.roleName)

			if tc.shouldErr {
				suite.Error(err)
				suite.Equal(tc.expectedExist, exists)
			} else {
				suite.NoError(err)
				suite.Equal(tc.expectedExist, exists)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestCheckRoleNameExistsExcludingID() {
	testCases := []struct {
		name          string
		ouID          string
		roleName      string
		excludeID     string
		setupMocks    func()
		expectedExist bool
		shouldErr     bool
	}{
		{
			name:      "DoesNotExist",
			ouID:      "ou1",
			roleName:  "Admin",
			excludeID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleNameExistsExcludingID, "ou1",
					"Admin", "role1", testDeploymentID).Return([]map[string]interface{}{
					{"count": int64(0)},
				}, nil)
			},
			expectedExist: false,
			shouldErr:     false,
		},
		{
			name:      "Exists",
			ouID:      "ou1",
			roleName:  "Admin",
			excludeID: "role1",
			setupMocks: func() {
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleNameExistsExcludingID, "ou1",
					"Admin", "role1", testDeploymentID).Return([]map[string]interface{}{
					{"count": int64(1)},
				}, nil)
			},
			expectedExist: true,
			shouldErr:     false,
		},
		{
			name:      "QueryError",
			ouID:      "ou1",
			roleName:  "Admin",
			excludeID: "role1",
			setupMocks: func() {
				queryError := errors.New("query failed")
				suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
				suite.mockDBClient.On("QueryContext", mock.Anything, queryCheckRoleNameExistsExcludingID, "ou1",
					"Admin", "role1", testDeploymentID).Return(nil, queryError)
			},
			expectedExist: false,
			shouldErr:     true,
		},
		{
			name:      "DBClientError",
			ouID:      "ou1",
			roleName:  "Admin",
			excludeID: "role1",
			setupMocks: func() {
				dbError := errors.New("db client error")
				suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)
			},
			expectedExist: false,
			shouldErr:     true,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
			suite.store = &roleStore{
				dbProvider: suite.mockDBProvider,
			}

			tc.setupMocks()

			exists, err := suite.store.CheckRoleNameExistsExcludingID(context.Background(), tc.ouID, tc.roleName,
				tc.excludeID)

			if tc.shouldErr {
				suite.Error(err)
				suite.Equal(tc.expectedExist, exists)
			} else {
				suite.NoError(err)
				suite.Equal(tc.expectedExist, exists)
			}
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_Success() {
	userID := testUserID1
	groupIDs := []string{"group1"}
	requestedPermissions := []string{"perm1", "perm2"}

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(
			[]map[string]interface{}{
				{"permission": "perm1"},
			}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), userID, groupIDs, nil, "", "", requestedPermissions)

	suite.NoError(err)
	suite.Len(permissions, 1)
	suite.Equal("perm1", permissions[0])
}

// An organization unit restricts both the entity's own assignments and its groups' to the ones made
// there.
func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_RestrictedToAnOU() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything,
		mock.MatchedBy(func(q dbmodel.DBQuery) bool {
			return strings.Contains(q.PostgresQuery, "ra.ASSIGNEE_ID = $2 AND ra.ASSIGNMENT_OU_ID = $3)") &&
				strings.Contains(q.PostgresQuery, "ra.ASSIGNEE_ID IN ($4) AND ra.ASSIGNMENT_OU_ID = $5)") &&
				strings.Count(q.SQLiteQuery, "ra.ASSIGNMENT_OU_ID = ?") == 2
		}),
		testDeploymentID, testUserID1, "ou-1", "group1", "ou-1", "perm1").
		Return([]map[string]interface{}{{"permission": "perm1"}}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), testUserID1, []string{"group1"}, nil, "ou-1", "", []string{"perm1"})

	suite.NoError(err)
	suite.Equal([]string{"perm1"}, permissions)
}

// An organization unit restricts the role names read for an entity and its groups to the assignments
// made there.
func (suite *RoleStoreTestSuite) TestGetUserRoles_RestrictedToAnOU() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything,
		mock.MatchedBy(func(q dbmodel.DBQuery) bool {
			return strings.Contains(q.PostgresQuery, "ra.ASSIGNEE_ID = $2 AND ra.ASSIGNMENT_OU_ID = $3)") &&
				strings.Contains(q.PostgresQuery, "ra.ASSIGNEE_ID IN ($4) AND ra.ASSIGNMENT_OU_ID = $5)") &&
				strings.Count(q.SQLiteQuery, "ra.ASSIGNMENT_OU_ID = ?") == 2
		}),
		testDeploymentID, testUserID1, "ou-1", "group1", "ou-1").
		Return([]map[string]interface{}{{"name": "Admin"}}, nil)

	roles, err := suite.store.GetUserRoles(context.Background(), testUserID1, []string{"group1"}, "ou-1")

	suite.NoError(err)
	suite.Equal([]string{"Admin"}, roles)
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_NilGroupsHandled() {
	userID := testUserID1
	requestedPermissions := []string{"perm1"}

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, mock.Anything, mock.Anything).
		Return([]map[string]interface{}{{"permission": "perm1"}}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), userID, nil, nil, "", "", requestedPermissions)

	suite.NoError(err)
	suite.Len(permissions, 1)
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_QueryError() {
	userID := testUserID1
	groupIDs := []string{"group1"}
	requestedPermissions := []string{"perm1"}

	queryError := errors.New("query failed")
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(nil, queryError)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), userID, groupIDs, nil, "", "", requestedPermissions)

	suite.Error(err)
	suite.Nil(permissions)
	suite.Contains(err.Error(), "failed to get authorized permissions")
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_DBClientError() {
	userID := testUserID1
	groupIDs := []string{"group1"}
	requestedPermissions := []string{"perm1"}

	dbError := errors.New("db client error")
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), userID, groupIDs, nil, "", "", requestedPermissions)

	suite.Error(err)
	suite.Nil(permissions)
}

// Test buildRoleBasicInfoFromResultRow

func (suite *RoleStoreTestSuite) TestBuildRoleBasicInfoFromResultRow_Success() {
	row := map[string]interface{}{
		"id":          "role1",
		"name":        "Admin",
		"description": "Admin role",
		"ou_id":       "ou1",
	}

	role, err := buildRoleBasicInfoFromResultRow(row)

	suite.NoError(err)
	suite.Equal("role1", role.ID)
	suite.Equal("Admin", role.Name)
	suite.Equal("Admin role", role.Description)
	suite.Equal("ou1", role.OUID)
}

func (suite *RoleStoreTestSuite) TestBuildRoleBasicInfoFromResultRow_InvalidData() {
	row := map[string]interface{}{
		"id":          123, // Invalid type
		"name":        "Admin",
		"description": "Admin role",
		"ou_id":       "ou1",
	}

	role, err := buildRoleBasicInfoFromResultRow(row)

	suite.Error(err)
	suite.Empty(role.ID)
}

// Test Helper Functions

func (suite *RoleStoreTestSuite) TestGetConfigDBClient_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)

	client, err := suite.store.getConfigDBClient()

	suite.NoError(err)
	suite.NotNil(client)
	suite.Equal(suite.mockDBClient, client)
}

func (suite *RoleStoreTestSuite) TestGetConfigDBClient_Error() {
	dbError := errors.New("database connection error")
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)

	client, err := suite.store.getConfigDBClient()

	suite.Error(err)
	suite.Nil(client)
	suite.Contains(err.Error(), "failed to get database client")
}

func (suite *RoleStoreTestSuite) TestParseCountResult_Success() {
	results := []map[string]interface{}{
		{"total": int64(42)},
	}

	count, err := parseCountResult(results)

	suite.NoError(err)
	suite.Equal(42, count)
}

func (suite *RoleStoreTestSuite) TestParseCountResult_EmptyResults() {
	results := []map[string]interface{}{}

	count, err := parseCountResult(results)

	suite.NoError(err)
	suite.Equal(0, count)
}

func (suite *RoleStoreTestSuite) TestParseCountResult_TypeAssertionError() {
	results := []map[string]interface{}{
		{"total": "not_a_number"},
	}

	count, err := parseCountResult(results)

	suite.Error(err)
	suite.Equal(0, count)
	suite.Contains(err.Error(), "failed to parse total")
}

func (suite *RoleStoreTestSuite) TestParseBoolFromCount_True() {
	results := []map[string]interface{}{
		{"count": int64(5)},
	}

	exists, err := parseBoolFromCount(results)

	suite.NoError(err)
	suite.True(exists)
}

func (suite *RoleStoreTestSuite) TestParseBoolFromCount_False() {
	results := []map[string]interface{}{
		{"count": int64(0)},
	}

	exists, err := parseBoolFromCount(results)

	suite.NoError(err)
	suite.False(exists)
}

func (suite *RoleStoreTestSuite) TestParseBoolFromCount_EmptyResults() {
	results := []map[string]interface{}{}

	exists, err := parseBoolFromCount(results)

	suite.NoError(err)
	suite.False(exists)
}

func (suite *RoleStoreTestSuite) TestParseBoolFromCount_TypeError() {
	results := []map[string]interface{}{
		{"count": "invalid"},
	}

	exists, err := parseBoolFromCount(results)

	suite.Error(err)
	suite.False(exists)
}

func (suite *RoleStoreTestSuite) TestParseStringField_Success() {
	row := map[string]interface{}{
		"name": "test_value",
	}

	value, err := parseStringField(row, "name")

	suite.NoError(err)
	suite.Equal("test_value", value)
}

func (suite *RoleStoreTestSuite) TestParseStringField_TypeError() {
	row := map[string]interface{}{
		"name": 123,
	}

	value, err := parseStringField(row, "name")

	suite.Error(err)
	suite.Empty(value)
	suite.Contains(err.Error(), "failed to parse name")
}

func (suite *RoleStoreTestSuite) TestParseStringFields_Success() {
	row := map[string]interface{}{
		"id":          "role1",
		"name":        "Admin",
		"description": "Admin role",
		"ou_id":       "ou1",
	}

	values, err := parseStringFields(row, "id", "name", "description", "ou_id")

	suite.NoError(err)
	suite.Len(values, 4)
	suite.Equal("role1", values[0])
	suite.Equal("Admin", values[1])
	suite.Equal("Admin role", values[2])
	suite.Equal("ou1", values[3])
}

func (suite *RoleStoreTestSuite) TestParseStringFields_PartialError() {
	row := map[string]interface{}{
		"id":   "role1",
		"name": 123, // Invalid type
	}

	values, err := parseStringFields(row, "id", "name")

	suite.Error(err)
	suite.Nil(values)
	suite.Contains(err.Error(), "failed to parse name")
}

// Tests for addPermissionsToRole with resource servers

func (suite *RoleStoreTestSuite) TestAddPermissionsToRole() {
	testCases := []struct {
		name         string
		permissions  []ResourcePermissions
		setupMocks   func()
		shouldErr    bool
		errorMessage string
	}{
		{
			name: "MultipleResourceServers",
			permissions: []ResourcePermissions{
				{ResourceServerID: "rs1", Permissions: []string{"perm1", "perm2"}},
				{ResourceServerID: "rs2", Permissions: []string{"perm3"}},
			},
			setupMocks: func() {
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm2", testDeploymentID).
					Return(int64(1), nil)
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs2",
					"perm3", testDeploymentID).
					Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name: "EmptyResourceServerID",
			permissions: []ResourcePermissions{
				{ResourceServerID: "", Permissions: []string{"legacy:perm"}},
			},
			setupMocks: func() {
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "",
					"legacy:perm", testDeploymentID).
					Return(int64(1), nil)
			},
			shouldErr: false,
		},
		{
			name:        "EmptyPermissionsList",
			permissions: []ResourcePermissions{},
			setupMocks:  func() {},
			shouldErr:   false,
		},
		{
			name: "ExecError",
			permissions: []ResourcePermissions{
				{ResourceServerID: "rs1", Permissions: []string{"perm1"}},
			},
			setupMocks: func() {
				execError := errors.New("insert permission failed")
				suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRolePermission, "role1", "rs1",
					"perm1", testDeploymentID).
					Return(int64(0), execError)
			},
			shouldErr:    true,
			errorMessage: "failed to add permission to role",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())

			if tc.setupMocks != nil {
				tc.setupMocks()
			}

			err := addPermissionsToRole(context.Background(), suite.mockDBClient, "role1", tc.permissions,
				testDeploymentID)

			if tc.shouldErr {
				suite.Error(err)
				if tc.errorMessage != "" {
					suite.Contains(err.Error(), tc.errorMessage)
				}
			} else {
				suite.NoError(err)
			}
		})
	}
}

// Tests for UpdateRole with resource servers

// Tests for GetAuthorizedPermissions edge cases

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_EmptyGroupIDs() {
	userID := "user1"
	requestedPermissions := []string{"perm1"}

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, mock.Anything, mock.Anything).
		Return([]map[string]interface{}{{"permission": "perm1"}}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), userID, []string{}, nil, "", "", requestedPermissions)

	suite.NoError(err)
	suite.Len(permissions, 1)
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_EmptyUserID() {
	groupIDs := []string{"group1"}
	requestedPermissions := []string{"perm1"}

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, mock.Anything, mock.Anything).
		Return([]map[string]interface{}{{"permission": "perm1"}}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), "", groupIDs, nil, "", "", requestedPermissions)

	suite.NoError(err)
	suite.Len(permissions, 1)
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_MultipleGroups() {
	userID := "user1"
	groupIDs := []string{"group1", "group2", "group3"}
	requestedPermissions := []string{"perm1", "perm2"}

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return([]map[string]interface{}{
			{"permission": "perm1"},
			{"permission": "perm2"},
		}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), userID, groupIDs, nil, "", "", requestedPermissions)

	suite.NoError(err)
	suite.Len(permissions, 2)
}

func (suite *RoleStoreTestSuite) TestGetAuthorizedPermissions_InvalidPermissionType() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).
		Return([]map[string]interface{}{
			{"permission": 123}, // Invalid type
		}, nil)

	permissions, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(), "user1", []string{"group1"}, nil, "", "", []string{"perm1"})

	suite.NoError(err)
	suite.Len(permissions, 0) // Non-string permissions are skipped
}

// Additional edge case tests

func (suite *RoleStoreTestSuite) TestGetRoleAssignments_InvalidAssigneeID() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignments, "role1", 10, 0, testDeploymentID).
		Return([]map[string]interface{}{
			{"assignee_id": 123, "assignee_type": "user", "assignment_ou_id": "ou1"}, // Invalid type
		}, nil)

	assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "", 10, 0)

	suite.Error(err)
	suite.Nil(assignments)
}

func (suite *RoleStoreTestSuite) TestGetRoleAssignments_InvalidAssigneeType() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignments, "role1", 10, 0, testDeploymentID).
		Return([]map[string]interface{}{
			{"assignee_id": "user1", "assignee_type": 456, "assignment_ou_id": "ou1"}, // Invalid type
		}, nil)

	assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "", 10, 0)

	suite.Error(err)
	suite.Nil(assignments)
}

func (suite *RoleStoreTestSuite) TestGetRoleAssignments_QueryError() {
	queryError := errors.New("query failed")
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignments, "role1", 10, 0, testDeploymentID).
		Return(nil, queryError)

	assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "", 10, 0)

	suite.Error(err)
	suite.Nil(assignments)
}

func (suite *RoleStoreTestSuite) TestGetRoleAssignmentsCount_QueryError() {
	queryError := errors.New("query failed")
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignmentsCount, "role1", testDeploymentID).
		Return(nil, queryError)

	count, err := suite.store.GetRoleAssignmentsCount(context.Background(), "role1", "")

	suite.Error(err)
	suite.Equal(0, count)
}
func (suite *RoleStoreTestSuite) TestGetRoleAssignments_DBClientError() {
	dbError := errors.New("db client error")
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)

	assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "", 10, 0)

	suite.Error(err)
	suite.Nil(assignments)
}

func (suite *RoleStoreTestSuite) TestGetRoleAssignmentsCount_DBClientError() {
	dbError := errors.New("db client error")
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)

	count, err := suite.store.GetRoleAssignmentsCount(context.Background(), "role1", "")

	suite.Error(err)
	suite.Equal(0, count)
}

// --- GetDirectEntityRoleIDs ---

func (suite *RoleStoreTestSuite) TestGetDirectEntityRoleIDs() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetDirectEntityRoleIDs, testUserID1, "ou-1",
		testDeploymentID).Return([]map[string]interface{}{{"role_id": "role-a"}}, nil).Once()

	roleIDs, err := suite.store.GetDirectEntityRoleIDs(context.Background(), testUserID1, "ou-1")

	suite.NoError(err)
	suite.Equal([]string{"role-a"}, roleIDs)
	suite.Contains(queryGetDirectEntityRoleIDs.Query, "SHARING_POLICY_ID = ''")
}

func (suite *RoleStoreTestSuite) TestGetDirectEntityRoleIDs_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetDirectEntityRoleIDs, testUserID1, "ou-1",
		testDeploymentID).Return(nil, errors.New("db error")).Once()

	roleIDs, err := suite.store.GetDirectEntityRoleIDs(context.Background(), testUserID1, "ou-1")

	suite.Error(err)
	suite.Nil(roleIDs)
}

// --- GetEntityRoleIDs ---

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything, mock.Anything,
		testDeploymentID, testUserID1, "group1",
	).Return(
		[]map[string]interface{}{
			{"role_id": "role-a"},
			{"role_id": "role-b"},
		}, nil)

	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), testUserID1, []string{"group1"}, "")

	suite.NoError(err)
	suite.Equal([]string{"role-a", "role-b"}, roleIDs)
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_EntityOnly() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything, mock.Anything, testDeploymentID, testUserID1,
	).Return(
		[]map[string]interface{}{{"role_id": "role-a"}},
		nil,
	)

	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), testUserID1, nil, "")

	suite.NoError(err)
	suite.Equal([]string{"role-a"}, roleIDs)
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_GroupsOnly() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything, mock.Anything, testDeploymentID, "group1", "group2",
	).Return(
		[]map[string]interface{}{{"role_id": "role-c"}},
		nil,
	)

	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), "", []string{"group1", "group2"}, "")

	suite.NoError(err)
	suite.Equal([]string{"role-c"}, roleIDs)
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_EmptyEntityAndGroups_ReturnsEmpty() {
	// Neither entity nor groups → short-circuits without hitting the DB.
	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), "", nil, "")

	suite.NoError(err)
	suite.Empty(roleIDs)
	suite.mockDBProvider.AssertNotCalled(suite.T(), "GetConfigDBClient")
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_QueryError() {
	queryError := errors.New("query failed")
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything, mock.Anything, testDeploymentID, testUserID1,
	).Return(nil, queryError)

	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), testUserID1, nil, "")

	suite.Error(err)
	suite.Nil(roleIDs)
	suite.Contains(err.Error(), "failed to get entity role IDs")
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleAssignmentOUIDs_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything,
		mock.MatchedBy(func(q dbmodel.DBQuery) bool { return q.ID == "RLQ-ROLE_MGT-51" }),
		testDeploymentID, testUserID1, "group1",
	).Return([]map[string]interface{}{
		{"role_id": "role-a", "assignment_ou_id": "ou-1"},
		{"role_id": "role-a", "assignment_ou_id": "ou-2"},
		{"role_id": "role-b", "assignment_ou_id": "ou-1"},
	}, nil)

	ouIDs, err := suite.store.GetEntityRoleAssignmentOUIDs(context.Background(), testUserID1, []string{"group1"})

	suite.NoError(err)
	suite.Equal(map[string][]string{"role-a": {"ou-1", "ou-2"}, "role-b": {"ou-1"}}, ouIDs)
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleAssignmentOUIDs_EmptyEntityAndGroups_ReturnsEmpty() {
	ouIDs, err := suite.store.GetEntityRoleAssignmentOUIDs(context.Background(), "", nil)

	suite.NoError(err)
	suite.Empty(ouIDs)
	suite.mockDBProvider.AssertNotCalled(suite.T(), "GetConfigDBClient")
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleAssignmentOUIDs_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, testUserID1).
		Return(nil, errors.New("query failed"))

	ouIDs, err := suite.store.GetEntityRoleAssignmentOUIDs(context.Background(), testUserID1, nil)

	suite.Error(err)
	suite.Nil(ouIDs)
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleAssignmentOUIDs_MalformedRow() {
	for _, row := range []map[string]interface{}{
		{"role_id": 42, "assignment_ou_id": "ou-1"},
		{"role_id": "role-a", "assignment_ou_id": 42},
	} {
		suite.Run(fmt.Sprint(row), func() {
			suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
			suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, testUserID1).
				Return([]map[string]interface{}{row}, nil).Once()

			ouIDs, err := suite.store.GetEntityRoleAssignmentOUIDs(context.Background(), testUserID1, nil)

			suite.Error(err)
			suite.Nil(ouIDs)
		})
	}
}

// Every permission is reported under the organization unit the role holding it is assigned in.
func (suite *RoleStoreTestSuite) TestGetAllPermissionsForAssignees_GroupsByAssignmentOU() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything,
		mock.MatchedBy(func(q dbmodel.DBQuery) bool { return q.ID == "RLQ-ROLE_MGT-26" }),
		testDeploymentID, testUserID1,
	).Return([]map[string]interface{}{
		{"assignment_ou_id": "ou-1", "resource_server_id": "rs-1", "permission": "read"},
		{"assignment_ou_id": "ou-1", "resource_server_id": "rs-1", "permission": "write"},
		{"assignment_ou_id": "ou-2", "resource_server_id": "rs-1", "permission": "read"},
	}, nil)

	byOU, err := suite.store.GetAllPermissionsForAssignees(context.Background(), testUserID1, nil)

	suite.NoError(err)
	suite.Equal(map[string][]ResourcePermissions{
		"ou-1": {{ResourceServerID: "rs-1", Permissions: []string{"read", "write"}}},
		"ou-2": {{ResourceServerID: "rs-1", Permissions: []string{"read"}}},
	}, byOU)
}

func (suite *RoleStoreTestSuite) TestGetAllPermissionsForAssignees_MalformedRow() {
	for _, row := range []map[string]interface{}{
		{"assignment_ou_id": 42, "resource_server_id": "rs-1", "permission": "read"},
		{"assignment_ou_id": "ou-1", "resource_server_id": 42, "permission": "read"},
		{"assignment_ou_id": "ou-1", "resource_server_id": "rs-1", "permission": 42},
	} {
		suite.Run(fmt.Sprint(row), func() {
			suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
			suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, testUserID1).
				Return([]map[string]interface{}{row}, nil).Once()

			byOU, err := suite.store.GetAllPermissionsForAssignees(context.Background(), testUserID1, nil)

			suite.Error(err)
			suite.Nil(byOU)
		})
	}
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_DBClientError() {
	dbError := errors.New("db client error")
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, dbError)

	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), testUserID1, nil, "")

	suite.Error(err)
	suite.Nil(roleIDs)
}

func (suite *RoleStoreTestSuite) TestGetEntityRoleIDs_IgnoresMalformedRows() {
	// Rows whose role_id is not a string are skipped silently — defensive, mirrors
	// GetUserRoles' behavior for malformed column values.
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On(
		"QueryContext", mock.Anything, mock.Anything, testDeploymentID, testUserID1,
	).Return(
		[]map[string]interface{}{
			{"role_id": "role-a"},
			{"role_id": 123},           // wrong type
			{"other_column": "role-b"}, // wrong column
			{"role_id": "role-c"},
		}, nil,
	)

	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), testUserID1, nil, "")

	suite.NoError(err)
	suite.Equal([]string{"role-a", "role-c"}, roleIDs)
}

func (suite *RoleStoreTestSuite) TestDeleteAssignmentsByAssignee() {
	suite.Run("success returns rows affected", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRoleAssignmentsByAssignee,
			string(assigneeTypeEntity), "user-1", testDeploymentID).Return(int64(2), nil).Once()

		deleted, err := suite.store.DeleteAssignmentsByAssignee(
			context.Background(), string(assigneeTypeEntity), "user-1")

		suite.NoError(err)
		suite.Equal(int64(2), deleted)
	})

	suite.Run("db error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRoleAssignmentsByAssignee,
			string(assigneeTypeEntity), "user-1", testDeploymentID).Return(int64(0), errors.New("db error")).Once()

		deleted, err := suite.store.DeleteAssignmentsByAssignee(
			context.Background(), string(assigneeTypeEntity), "user-1")

		suite.Error(err)
		suite.Equal(int64(0), deleted)
	})
}

func (suite *RoleStoreTestSuite) TestHasAssigneeAssignments() {
	suite.Run("reports an assignment", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryCountAssigneeAssignments,
			string(AssigneeTypeGroup), "group-1", testDeploymentID).
			Return([]map[string]interface{}{{"count": int64(1)}}, nil).Once()

		found, err := suite.store.HasAssigneeAssignments(
			context.Background(), string(AssigneeTypeGroup), "group-1")

		suite.NoError(err)
		suite.True(found)
	})

	suite.Run("reports none when the assignee has no assignment", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryCountAssigneeAssignments,
			string(AssigneeTypeGroup), "group-1", testDeploymentID).
			Return([]map[string]interface{}{{"count": int64(0)}}, nil).Once()

		found, err := suite.store.HasAssigneeAssignments(
			context.Background(), string(AssigneeTypeGroup), "group-1")

		suite.NoError(err)
		suite.False(found)
	})

	suite.Run("db error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryCountAssigneeAssignments,
			string(AssigneeTypeGroup), "group-1", testDeploymentID).
			Return(nil, errors.New("db error")).Once()

		found, err := suite.store.HasAssigneeAssignments(
			context.Background(), string(AssigneeTypeGroup), "group-1")

		suite.Error(err)
		suite.False(found)
	})
}

// Naming an organization unit narrows each assignment read to the assignments made there.
func (suite *RoleStoreTestSuite) TestAssignmentReadsInOU() {
	row := []map[string]interface{}{
		{"assignee_id": "user1", "assignee_type": "entity", "assignment_ou_id": "ou-child", "sharing_policy_id": ""},
	}
	total := []map[string]interface{}{{"total": int64(4)}}

	suite.Run("list", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignmentsInOU,
			"role1", "ou-child", 10, 0, testDeploymentID).Return(row, nil).Once()

		assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "ou-child", 10, 0)

		suite.Require().NoError(err)
		suite.Equal([]RoleAssignment{{ID: "user1", Type: assigneeTypeEntity, OUID: "ou-child"}}, assignments)
	})
	suite.Run("list by type", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignmentsByTypeInOU,
			"role1", "entity", "ou-child", 10, 0, testDeploymentID).Return(row, nil).Once()

		assignments, err := suite.store.GetRoleAssignmentsByType(
			context.Background(), "role1", "ou-child", 10, 0, "entity")

		suite.Require().NoError(err)
		suite.Len(assignments, 1)
	})
	suite.Run("count", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignmentsCountInOU,
			"role1", "ou-child", testDeploymentID).Return(total, nil).Once()

		count, err := suite.store.GetRoleAssignmentsCount(context.Background(), "role1", "ou-child")

		suite.Require().NoError(err)
		suite.Equal(4, count)
	})
	suite.Run("count by type", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleAssignmentsCountByTypeInOU,
			"role1", "group", "ou-child", testDeploymentID).Return(total, nil).Once()

		count, err := suite.store.GetRoleAssignmentsCountByType(context.Background(), "role1", "ou-child", "group")

		suite.Require().NoError(err)
		suite.Equal(4, count)
	})
}

func (suite *RoleStoreTestSuite) TestDeleteAssignmentsByRoleID() {
	rows := []map[string]interface{}{
		{"assignee_id": "user1", "assignee_type": "entity", "assignment_ou_id": "ou1", "sharing_policy_id": ""},
		{"assignee_id": "group1", "assignee_type": "group", "assignment_ou_id": "ou1", "sharing_policy_id": ""},
	}
	suite.Run("returns the assignments the delete removed", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryDeleteAllRoleAssignments,
			"role1", testDeploymentID).Return(rows, nil).Once()

		removed, err := suite.store.DeleteAssignmentsByRoleID(context.Background(), "role1")

		suite.Require().NoError(err)
		suite.Equal([]RoleAssignment{
			{ID: "user1", Type: assigneeTypeEntity, OUID: "ou1"},
			{ID: "group1", Type: AssigneeTypeGroup, OUID: "ou1"},
		}, removed)
	})
	suite.Run("delete error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryDeleteAllRoleAssignments,
			"role1", testDeploymentID).Return(nil, errors.New("db error")).Once()

		_, err := suite.store.DeleteAssignmentsByRoleID(context.Background(), "role1")

		suite.ErrorContains(err, "failed to delete assignments")
	})
	suite.Run("malformed row is reported", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryDeleteAllRoleAssignments,
			"role1", testDeploymentID).Return([]map[string]interface{}{{"assignee_id": 1}}, nil).Once()

		_, err := suite.store.DeleteAssignmentsByRoleID(context.Background(), "role1")

		suite.Error(err)
	})
	suite.Run("db client error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("no client")).Once()

		_, err := suite.store.DeleteAssignmentsByRoleID(context.Background(), "role1")

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestDeleteAssignmentsInOU() {
	suite.Run("success returns what was removed", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryDeleteRoleAssignmentsInOU,
			"role1", "ou-child", testDeploymentID).Return([]map[string]interface{}{
			{"assignee_id": "user-1", "assignee_type": "user", "assignment_ou_id": "ou-child", "sharing_policy_id": ""},
		}, nil).Once()

		removed, err := suite.store.DeleteAssignmentsInOU(context.Background(), "role1", "ou-child")

		suite.Require().NoError(err)
		suite.Require().Len(removed, 1)
		suite.Equal("user-1", removed[0].ID)
	})
	suite.Run("db error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryDeleteRoleAssignmentsInOU,
			"role1", "ou-child", testDeploymentID).Return(nil, errors.New("db error")).Once()

		_, err := suite.store.DeleteAssignmentsInOU(context.Background(), "role1", "ou-child")
		suite.Error(err)
	})
	suite.Run("db client error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("no client")).Once()

		_, err := suite.store.DeleteAssignmentsInOU(context.Background(), "role1", "ou-child")
		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestGetRolesByIDs() {
	suite.Run("no ids reads nothing", func() {
		roles, err := suite.store.GetRolesByIDs(context.Background(), nil)

		suite.NoError(err)
		suite.Empty(roles)
	})
	suite.Run("success", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything,
			mock.MatchedBy(func(q dbmodel.DBQuery) bool { return q.ID == "RLQ-ROLE_MGT-35" }),
			"role1", "role2", testDeploymentID).
			Return([]map[string]interface{}{
				{"id": "role1", "ou_id": "ou1", "name": "Admin", "description": ""},
			}, nil).Once()

		roles, err := suite.store.GetRolesByIDs(context.Background(), []string{"role1", "role2"})

		suite.Require().NoError(err)
		suite.Require().Len(roles, 1)
		suite.Equal("role1", roles[0].ID)
		suite.Equal("ou1", roles[0].OUID)
	})
	suite.Run("query error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, "role3", testDeploymentID).
			Return(nil, errors.New("db error")).Once()

		_, err := suite.store.GetRolesByIDs(context.Background(), []string{"role3"})

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestBuildGetRolesByIDsQuery() {
	query, args, err := buildGetRolesByIDsQuery([]string{"a", "b"}, testDeploymentID)

	suite.Require().NoError(err)
	suite.Equal("RLQ-ROLE_MGT-35", query.ID)
	suite.Contains(query.PostgresQuery, "WHERE ID IN ($1,$2) AND DEPLOYMENT_ID = $3")
	suite.Contains(query.SQLiteQuery, "WHERE ID IN (?,?) AND DEPLOYMENT_ID = ?")
	suite.Equal([]interface{}{"a", "b", testDeploymentID}, args)

	_, _, err = buildGetRolesByIDsQuery(nil, testDeploymentID)
	suite.Error(err)
}

func (suite *RoleStoreTestSuite) TestGetReferencedPermissions() {
	suite.Run("groups permissions by resource server", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetReferencedPermissions,
			testDeploymentID).Return([]map[string]interface{}{
			{"resource_server_id": "rs1", "permission": "read"},
			{"resource_server_id": "rs1", "permission": "write"},
			{"resource_server_id": "rs2", "permission": "list"},
		}, nil).Once()

		referenced, err := suite.store.GetReferencedPermissions(context.Background())

		suite.NoError(err)
		suite.Equal([]ResourcePermissions{
			{ResourceServerID: "rs1", Permissions: []string{"read", "write"}},
			{ResourceServerID: "rs2", Permissions: []string{"list"}},
		}, referenced)
	})

	suite.Run("no rows returns empty", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetReferencedPermissions,
			testDeploymentID).Return([]map[string]interface{}{}, nil).Once()

		referenced, err := suite.store.GetReferencedPermissions(context.Background())

		suite.NoError(err)
		suite.Empty(referenced)
	})

	suite.Run("db client error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("client error")).Once()

		referenced, err := suite.store.GetReferencedPermissions(context.Background())

		suite.Error(err)
		suite.Nil(referenced)
	})

	suite.Run("query error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetReferencedPermissions,
			testDeploymentID).Return(nil, errors.New("db error")).Once()

		referenced, err := suite.store.GetReferencedPermissions(context.Background())

		suite.Error(err)
		suite.Nil(referenced)
	})

	suite.Run("malformed resource server id errors", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetReferencedPermissions,
			testDeploymentID).Return([]map[string]interface{}{
			{"resource_server_id": 42, "permission": "read"},
		}, nil).Once()

		referenced, err := suite.store.GetReferencedPermissions(context.Background())

		suite.Error(err)
		suite.Nil(referenced)
	})

	suite.Run("malformed permission errors", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetReferencedPermissions,
			testDeploymentID).Return([]map[string]interface{}{
			{"resource_server_id": "rs1", "permission": 42},
		}, nil).Once()

		referenced, err := suite.store.GetReferencedPermissions(context.Background())

		suite.Error(err)
		suite.Nil(referenced)
	})
}

func (suite *RoleStoreTestSuite) TestDeleteRolePermission() {
	suite.Run("success returns rows affected", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissionByValue,
			"rs1", "read", testDeploymentID).Return(int64(3), nil).Once()

		deleted, err := suite.store.DeleteRolePermission(context.Background(), "rs1", "read")

		suite.NoError(err)
		suite.Equal(int64(3), deleted)
	})

	suite.Run("db client error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("client error")).Once()

		deleted, err := suite.store.DeleteRolePermission(context.Background(), "rs1", "read")

		suite.Error(err)
		suite.Equal(int64(0), deleted)
	})

	suite.Run("db error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissionByValue,
			"rs1", "read", testDeploymentID).Return(int64(0), errors.New("db error")).Once()

		deleted, err := suite.store.DeleteRolePermission(context.Background(), "rs1", "read")

		suite.Error(err)
		suite.Equal(int64(0), deleted)
	})
}

// loadRuntimeForScope loads a server runtime naming the deployment these tests assert on. The store
// resolves its deployment from the runtime rather than holding one, and other suites in this package
// reset the runtime, so it is loaded per test rather than once for the package.
func loadRuntimeForScope() {
	config.ResetServerRuntime()
	_ = config.InitializeServerRuntime("", &config.Config{
		Server: engineconfig.ServerConfig{Identifier: testDeploymentID},
	})
}

const mandatedPolicyID = "policy1"

var mandatedUser = RoleAssignment{ID: "user1", Type: assigneeTypeEntity}

func (suite *RoleStoreTestSuite) expectConfigDBClient() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
}

func (suite *RoleStoreTestSuite) TestAddMandatedAssignments() {
	assignee := RoleAssignment{ID: testUserID1, Type: assigneeTypeEntity}

	suite.Run("Success", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRoleAssignment, "role1", "ou-child",
			assigneeTypeEntity, testUserID1, mandatedPolicyID, testDeploymentID).Return(int64(1), nil).Once()

		suite.NoError(suite.store.AddMandatedAssignments(
			context.Background(), mandatedPolicyID, "role1", "ou-child", assignee))
	})

	suite.Run("EmptyPolicyIDIsRefusedBeforeAnyQuery", func() {
		suite.SetupTest()

		err := suite.store.AddMandatedAssignments(context.Background(), "", "role1", "ou-child", assignee)

		suite.ErrorIs(err, errEmptyPolicyID)
		suite.mockDBProvider.AssertNotCalled(suite.T(), "GetConfigDBClient")
		suite.mockDBClient.AssertNotCalled(suite.T(), "ExecuteContext")
	})

	suite.Run("ExecError", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRoleAssignment, "role1", "ou-child",
			assigneeTypeEntity, testUserID1, mandatedPolicyID, testDeploymentID).
			Return(int64(0), errors.New("insert failed")).Once()

		err := suite.store.AddMandatedAssignments(
			context.Background(), mandatedPolicyID, "role1", "ou-child", assignee)

		suite.Error(err)
		suite.Contains(err.Error(), "failed to add mandated assignment to role")
	})

	suite.Run("DBClientError", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("db client error"))

		suite.Error(suite.store.AddMandatedAssignments(
			context.Background(), mandatedPolicyID, "role1", "ou-child", assignee))
	})
}

func (suite *RoleStoreTestSuite) TestListMandatedAssignments() {
	suite.Run("Success", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByPolicy,
			mandatedPolicyID, testDeploymentID).Return([]map[string]interface{}{
			{"role_id": "role1", "assignee_id": testUserID1, "assignee_type": "entity",
				"assignment_ou_id": "ou-child", "sharing_policy_id": mandatedPolicyID},
			{"role_id": "role2", "assignee_id": "group1", "assignee_type": "group",
				"assignment_ou_id": "ou-other", "sharing_policy_id": mandatedPolicyID},
		}, nil).Once()

		got, err := suite.store.ListMandatedAssignments(context.Background(), mandatedPolicyID)

		suite.Require().NoError(err)
		suite.Equal([]MandatedAssignment{
			{RoleID: "role1", Assignment: RoleAssignment{
				ID: testUserID1, Type: assigneeTypeEntity, OUID: "ou-child", PolicyID: mandatedPolicyID}},
			{RoleID: "role2", Assignment: RoleAssignment{
				ID: "group1", Type: AssigneeType("group"), OUID: "ou-other", PolicyID: mandatedPolicyID}},
		}, got)
	})

	suite.Run("EmptyPolicyIDIsRefusedBeforeAnyQuery", func() {
		suite.SetupTest()

		got, err := suite.store.ListMandatedAssignments(context.Background(), "")

		suite.ErrorIs(err, errEmptyPolicyID)
		suite.Nil(got)
		suite.mockDBProvider.AssertNotCalled(suite.T(), "GetConfigDBClient")
	})

	suite.Run("QueryError", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByPolicy,
			mandatedPolicyID, testDeploymentID).Return(nil, errors.New("query failed")).Once()

		_, err := suite.store.ListMandatedAssignments(context.Background(), mandatedPolicyID)

		suite.Error(err)
		suite.Contains(err.Error(), "failed to get mandated assignments")
	})

	suite.Run("RowWithoutRoleIDFailsToParse", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByPolicy,
			mandatedPolicyID, testDeploymentID).Return([]map[string]interface{}{
			{"assignee_id": testUserID1, "assignee_type": "entity", "assignment_ou_id": "ou-child",
				"sharing_policy_id": mandatedPolicyID},
		}, nil).Once()

		_, err := suite.store.ListMandatedAssignments(context.Background(), mandatedPolicyID)

		suite.Error(err)
		suite.Contains(err.Error(), "role_id")
	})

	suite.Run("RowWithoutPolicyIDFailsToParse", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByPolicy,
			mandatedPolicyID, testDeploymentID).Return([]map[string]interface{}{
			{"role_id": "role1", "assignee_id": testUserID1, "assignee_type": "entity",
				"assignment_ou_id": "ou-child"},
		}, nil).Once()

		_, err := suite.store.ListMandatedAssignments(context.Background(), mandatedPolicyID)

		suite.Error(err)
		suite.Contains(err.Error(), "sharing_policy_id")
	})

	suite.Run("DBClientError", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("db client error"))

		_, err := suite.store.ListMandatedAssignments(context.Background(), mandatedPolicyID)

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestListMandatedAssignmentsForRole() {
	rows := []map[string]interface{}{
		{"assignee_id": testUserID1, "assignee_type": "entity", "assignment_ou_id": "ou-child",
			"sharing_policy_id": mandatedPolicyID},
	}
	expected := []RoleAssignment{
		{ID: testUserID1, Type: assigneeTypeEntity, OUID: "ou-child", PolicyID: mandatedPolicyID},
	}

	suite.Run("EveryUnit", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByRole,
			"role1", testDeploymentID).Return(rows, nil).Once()

		got, err := suite.store.ListMandatedAssignmentsForRole(context.Background(), "role1", "")

		suite.Require().NoError(err)
		suite.Equal(expected, got)
	})

	suite.Run("OneUnit", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByRoleInOU,
			"role1", "ou-child", testDeploymentID).Return(rows, nil).Once()

		got, err := suite.store.ListMandatedAssignmentsForRole(context.Background(), "role1", "ou-child")

		suite.Require().NoError(err)
		suite.Equal(expected, got)
	})

	suite.Run("QueryError", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByRole,
			"role1", testDeploymentID).Return(nil, errors.New("query failed")).Once()

		_, err := suite.store.ListMandatedAssignmentsForRole(context.Background(), "role1", "")

		suite.Error(err)
		suite.Contains(err.Error(), "failed to get mandated assignments of role")
	})

	suite.Run("UnparsableRow", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedAssignmentsByRoleInOU,
			"role1", "ou-child", testDeploymentID).Return([]map[string]interface{}{{"assignee_id": 1}}, nil).Once()

		_, err := suite.store.ListMandatedAssignmentsForRole(context.Background(), "role1", "ou-child")

		suite.Error(err)
	})

	suite.Run("DBClientError", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("db client error"))

		_, err := suite.store.ListMandatedAssignmentsForRole(context.Background(), "role1", "")

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestListMandatedRoleUnits() {
	suite.Run("Success", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedRoleUnits, testDeploymentID).
			Return([]map[string]interface{}{
				{"sharing_policy_id": "policy1", "role_id": "role1", "assignment_ou_id": "ou-child"},
				{"sharing_policy_id": "policy2", "role_id": "role1", "assignment_ou_id": "ou-other"},
			}, nil).Once()

		got, err := suite.store.ListMandatedRoleUnits(context.Background())

		suite.Require().NoError(err)
		suite.Equal([]MandatedRoleUnit{
			{PolicyID: "policy1", RoleID: "role1", OUID: "ou-child"},
			{PolicyID: "policy2", RoleID: "role1", OUID: "ou-other"},
		}, got)
	})

	suite.Run("QueryError", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedRoleUnits, testDeploymentID).
			Return(nil, errors.New("query failed")).Once()

		_, err := suite.store.ListMandatedRoleUnits(context.Background())

		suite.Error(err)
		suite.Contains(err.Error(), "failed to get mandated roles")
	})

	suite.Run("UnparsableRow", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetMandatedRoleUnits, testDeploymentID).
			Return([]map[string]interface{}{{"sharing_policy_id": "policy1"}}, nil).Once()

		_, err := suite.store.ListMandatedRoleUnits(context.Background())

		suite.Error(err)
	})

	suite.Run("DBClientError", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("db client error"))

		_, err := suite.store.ListMandatedRoleUnits(context.Background())

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestDeleteMandatedAssignments() {
	testCases := []struct {
		name   string
		filter MandatedFilter
		query  dbmodel.DBQuery
		args   []interface{}
	}{
		{
			name:   "ByPolicy",
			filter: MandatedFilter{},
			query:  queryDeleteMandatedAssignmentsByPolicy,
			args:   []interface{}{mandatedPolicyID, testDeploymentID},
		},
		{
			name:   "ByPolicyAndOU",
			filter: MandatedFilter{OUID: "ou-child"},
			query:  queryDeleteMandatedAssignmentsByPolicyInOU,
			args:   []interface{}{mandatedPolicyID, "ou-child", testDeploymentID},
		},
		{
			name:   "ByPolicyRoleAndOU",
			filter: MandatedFilter{OUID: "ou-child", RoleID: "role1"},
			query:  queryDeleteMandatedAssignmentsByPolicyRoleInOU,
			args:   []interface{}{mandatedPolicyID, "ou-child", "role1", testDeploymentID},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.expectConfigDBClient()
			suite.mockDBClient.On("ExecuteContext",
				append([]interface{}{mock.Anything, tc.query}, tc.args...)...).Return(int64(1), nil).Once()

			suite.NoError(suite.store.DeleteMandatedAssignments(context.Background(), mandatedPolicyID, tc.filter))
		})

		suite.Run(tc.name+"ExecError", func() {
			suite.SetupTest()
			suite.expectConfigDBClient()
			suite.mockDBClient.On("ExecuteContext",
				append([]interface{}{mock.Anything, tc.query}, tc.args...)...).
				Return(int64(0), errors.New("delete failed")).Once()

			err := suite.store.DeleteMandatedAssignments(context.Background(), mandatedPolicyID, tc.filter)

			suite.Error(err)
			suite.Contains(err.Error(), "failed to delete mandated assignments")
		})

		suite.Run(tc.name+"EmptyPolicyIDIsRefusedBeforeAnyQuery", func() {
			suite.SetupTest()

			err := suite.store.DeleteMandatedAssignments(context.Background(), "", tc.filter)

			suite.ErrorIs(err, errEmptyPolicyID)
			suite.mockDBProvider.AssertNotCalled(suite.T(), "GetConfigDBClient")
		})
	}

	suite.Run("RoleWithoutOUIsRefusedBeforeAnyDelete", func() {
		suite.SetupTest()
		suite.expectConfigDBClient()

		err := suite.store.DeleteMandatedAssignments(
			context.Background(), mandatedPolicyID, MandatedFilter{RoleID: "role1"})

		suite.ErrorIs(err, errMandatedRoleWithoutOU)
		suite.mockDBClient.AssertNotCalled(suite.T(), "ExecuteContext")
	})

	suite.Run("DBClientError", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("db client error"))

		suite.Error(suite.store.DeleteMandatedAssignments(context.Background(), mandatedPolicyID, MandatedFilter{}))
	})
}

// A direct removal must never reach a mandated row, and a mandated list must never return a direct one.
func (suite *RoleStoreTestSuite) TestDirectAndMandatedQueriesDiffer() {
	suite.Contains(queryDeleteRoleAssignmentsByIDs.Query, "SHARING_POLICY_ID = ''")
	suite.Contains(queryGetMandatedAssignmentsByRole.Query, "SHARING_POLICY_ID <> ''")
	suite.Contains(queryGetMandatedAssignmentsByRoleInOU.Query, "SHARING_POLICY_ID <> ''")
	suite.Contains(queryGetMandatedRoleUnits.Query, "SHARING_POLICY_ID <> ''")
}

func (suite *RoleStoreTestSuite) TestIsResourceServerUsedInOU() {
	suite.Run("a role of the unit holds a permission of the server", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryCountOUPermissionsOfResourceServer, "rs1", "ou1",
			testDeploymentID).Return([]map[string]interface{}{{"count": int64(2)}}, nil).Once()

		used, err := suite.store.IsResourceServerUsedInOU(context.Background(), "rs1", "ou1")

		suite.NoError(err)
		suite.True(used)
	})

	suite.Run("no role of the unit holds one", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryCountOUPermissionsOfResourceServer, "rs1", "ou2",
			testDeploymentID).Return([]map[string]interface{}{{"count": int64(0)}}, nil).Once()

		used, err := suite.store.IsResourceServerUsedInOU(context.Background(), "rs1", "ou2")

		suite.NoError(err)
		suite.False(used)
	})

	suite.Run("query error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryCountOUPermissionsOfResourceServer, "rs1", "ou3",
			testDeploymentID).Return(nil, errors.New("db down")).Once()

		_, err := suite.store.IsResourceServerUsedInOU(context.Background(), "rs1", "ou3")

		suite.ErrorContains(err, "db down")
	})

	suite.Run("no database client", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("no client")).Once()

		_, err := suite.store.IsResourceServerUsedInOU(context.Background(), "rs1", "ou4")

		suite.ErrorContains(err, "no client")
	})
}

func (suite *RoleStoreTestSuite) TestDeleteResourceServerPermissionsInOU() {
	suite.Run("removes the server's permissions from the unit's roles", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteOUPermissionsOfResourceServer, "rs1", "ou1",
			testDeploymentID).Return(int64(3), nil).Once()

		removed, err := suite.store.DeleteResourceServerPermissionsInOU(context.Background(), "rs1", "ou1")

		suite.NoError(err)
		suite.Equal(int64(3), removed)
	})

	suite.Run("query error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteOUPermissionsOfResourceServer, "rs1", "ou2",
			testDeploymentID).Return(int64(0), errors.New("db down")).Once()

		_, err := suite.store.DeleteResourceServerPermissionsInOU(context.Background(), "rs1", "ou2")

		suite.ErrorContains(err, "db down")
	})

	suite.Run("no database client", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("no client")).Once()

		_, err := suite.store.DeleteResourceServerPermissionsInOU(context.Background(), "rs1", "ou3")

		suite.ErrorContains(err, "no client")
	})
}

func (suite *RoleStoreTestSuite) TestGetRolesByPermission() {
	suite.Run("returns the roles granting the permission", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolesByPermission, "rs1", "orders:read",
			testDeploymentID).Return([]map[string]interface{}{
			{"id": "role1", "name": "Order Viewer", "description": "Reads orders", "ou_id": "ou1"},
		}, nil).Once()

		roles, err := suite.store.GetRolesByPermission(context.Background(), "rs1", "orders:read")

		suite.NoError(err)
		suite.Equal([]Role{{ID: "role1", Name: "Order Viewer", Description: "Reads orders", OUID: "ou1"}}, roles)
	})

	suite.Run("query error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRolesByPermission, "rs1", "orders:read",
			testDeploymentID).Return(nil, errors.New("db down")).Once()

		_, err := suite.store.GetRolesByPermission(context.Background(), "rs1", "orders:read")

		suite.ErrorContains(err, "db down")
	})
}
func (suite *RoleStoreTestSuite) TestGetRoleListByProject() {
	ctx := context.Background()

	suite.Run("Project", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListByProject, "proj1", 10, 5,
			testDeploymentID).Return([]map[string]interface{}{
			{"id": "role1", "name": "Admin", "description": "", "ou_id": "ou1", "project_id": "proj1"},
		}, nil)

		roles, err := suite.store.GetRoleListByProject(ctx, "proj1", "", 10, 5)

		suite.NoError(err)
		suite.Require().Len(roles, 1)
		suite.Equal("proj1", roles[0].ProjectID)
	})

	suite.Run("ProjectAndOU", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListByProjectAndOUID, "proj1", "ou1", 10, 5,
			testDeploymentID).Return([]map[string]interface{}{
			{"id": "role1", "name": "Admin", "description": "", "ou_id": "ou1", "project_id": "proj1"},
		}, nil)

		roles, err := suite.store.GetRoleListByProject(ctx, "proj1", "ou1", 10, 5)

		suite.NoError(err)
		suite.Require().Len(roles, 1)
		suite.Equal("ou1", roles[0].OUID)
	})

	suite.Run("QueryError", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListByProject, "proj1", 10, 5,
			testDeploymentID).Return(nil, errors.New("query error"))

		roles, err := suite.store.GetRoleListByProject(ctx, "proj1", "", 10, 5)

		suite.Error(err)
		suite.Nil(roles)
	})

	suite.Run("InvalidRow", func() {
		suite.SetupTest()
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
		suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListByProject, "proj1", 10, 5,
			testDeploymentID).Return([]map[string]interface{}{{"id": 123}}, nil)

		_, err := suite.store.GetRoleListByProject(ctx, "proj1", "", 10, 5)

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestGetRoleListCountByProject() {
	ctx := context.Background()

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCountByProject, "proj1", testDeploymentID).
		Return([]map[string]interface{}{{"total": int64(3)}}, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCountByProjectAndOUID, "proj1", "ou1",
		testDeploymentID).Return([]map[string]interface{}{{"total": int64(1)}}, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCountByProject, "broken", testDeploymentID).
		Return(nil, errors.New("query error"))

	count, err := suite.store.GetRoleListCountByProject(ctx, "proj1", "")
	suite.NoError(err)
	suite.Equal(3, count)

	count, err = suite.store.GetRoleListCountByProject(ctx, "proj1", "ou1")
	suite.NoError(err)
	suite.Equal(1, count)

	_, err = suite.store.GetRoleListCountByProject(ctx, "broken", "")
	suite.Error(err)
}

func (suite *RoleStoreTestSuite) TestGetRoleListCountOutsideProjects() {
	ctx := context.Background()
	suite.Contains(queryGetRoleListCountOutsideProjects.Query, "PROJECT_ID IS NULL")
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCountOutsideProjects, testDeploymentID).
		Return([]map[string]interface{}{{"total": int64(4)}}, nil).Once()

	count, err := suite.store.GetRoleListCountOutsideProjects(ctx)
	suite.NoError(err)
	suite.Equal(4, count)

	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListCountOutsideProjects, testDeploymentID).
		Return(nil, errors.New("query error")).Once()
	_, err = suite.store.GetRoleListCountOutsideProjects(ctx)
	suite.ErrorContains(err, "failed to execute count query")
}

func (suite *RoleStoreTestSuite) TestGetRoleListOutsideProjects() {
	ctx := context.Background()
	suite.Contains(queryGetRoleListOutsideProjects.Query, "PROJECT_ID IS NULL")
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListOutsideProjects, 10, 0, testDeploymentID).
		Return([]map[string]interface{}{
			{"id": "role1", "name": "Admin", "description": "Admin role", "ou_id": "ou1"},
		}, nil).Once()

	roles, err := suite.store.GetRoleListOutsideProjects(ctx, 10, 0)
	suite.NoError(err)
	suite.Equal([]Role{{ID: "role1", Name: "Admin", Description: "Admin role", OUID: "ou1"}}, roles)

	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListOutsideProjects, 10, 0, testDeploymentID).
		Return([]map[string]interface{}{{"id": 123, "name": "Admin", "ou_id": "ou1"}}, nil).Once()
	_, err = suite.store.GetRoleListOutsideProjects(ctx, 10, 0)
	suite.ErrorContains(err, "failed to build role from result row")

	suite.mockDBClient.On("QueryContext", mock.Anything, queryGetRoleListOutsideProjects, 10, 0, testDeploymentID).
		Return(nil, errors.New("query error")).Once()
	_, err = suite.store.GetRoleListOutsideProjects(ctx, 10, 0)
	suite.ErrorContains(err, "failed to execute role list query")
}

func (suite *RoleStoreTestSuite) TestListOutsideProjects_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("db client error"))

	_, err := suite.store.GetRoleListCountOutsideProjects(context.Background())
	suite.Error(err)
	_, err = suite.store.GetRoleListOutsideProjects(context.Background(), 10, 0)
	suite.Error(err)
}

func (suite *RoleStoreTestSuite) TestCreateAndUpdateRoleStoreTheProject() {
	ctx := context.Background()
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("ExecuteContext", mock.Anything, queryCreateRole, "role1", "ou1", "proj1", "Shop Admin",
		"", testDeploymentID).Return(int64(1), nil)
	suite.mockDBClient.On("ExecuteContext", mock.Anything, queryUpdateRole, "ou1", "proj2", "Shop Admin", "",
		"role1", testDeploymentID).Return(int64(1), nil)
	suite.mockDBClient.On("ExecuteContext", mock.Anything, queryDeleteRolePermissions, "role1", testDeploymentID).
		Return(int64(0), nil).Maybe()

	suite.NoError(suite.store.CreateRole(ctx, "role1", RoleCreationDetail{
		Name: "Shop Admin", OUID: "ou1", ProjectID: "proj1",
	}))
	suite.NoError(suite.store.UpdateRole(ctx, "role1", RoleUpdateDetail{
		Name: "Shop Admin", OUID: "ou1", ProjectID: "proj2",
	}))
}

func (suite *RoleStoreTestSuite) TestBuildGetDirectAssignmentsQuery() {
	query, args, err := buildGetDirectAssignmentsQuery("role1", "ou1", []string{"a", "b"}, testDeploymentID)

	suite.Require().NoError(err)
	suite.Equal("RLQ-ROLE_MGT-48", query.ID)
	suite.Contains(query.PostgresQuery, "WHERE ROLE_ID = $1 AND ASSIGNMENT_OU_ID = $2 AND SHARING_POLICY_ID = '' "+
		"AND ASSIGNEE_ID IN ($3,$4) AND DEPLOYMENT_ID = $5")
	suite.Contains(query.SQLiteQuery, "WHERE ROLE_ID = ? AND ASSIGNMENT_OU_ID = ? AND SHARING_POLICY_ID = '' "+
		"AND ASSIGNEE_ID IN (?,?) AND DEPLOYMENT_ID = ?")
	suite.Equal([]interface{}{"role1", "ou1", "a", "b", testDeploymentID}, args)

	_, _, err = buildGetDirectAssignmentsQuery("role1", "ou1", nil, testDeploymentID)
	suite.Error(err)
}

func (suite *RoleStoreTestSuite) TestGetDirectAssignments() {
	suite.Run("returns the named assignees' direct assignments", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, mock.MatchedBy(func(q dbmodel.DBQuery) bool {
			return q.ID == "RLQ-ROLE_MGT-48"
		}), "role1", "ou1", "user1", "user2", testDeploymentID).
			Return([]map[string]interface{}{{"assignee_id": "user1", "assignee_type": "entity",
				"assignment_ou_id": "ou1", "sharing_policy_id": ""}}, nil).Once()

		assignments, err := suite.store.GetDirectAssignments(context.Background(), "role1", "ou1",
			[]string{"user1", "user2"})

		suite.NoError(err)
		suite.Equal([]RoleAssignment{{ID: "user1", Type: assigneeTypeEntity, OUID: "ou1"}}, assignments)
	})
	suite.Run("no assignees reads nothing", func() {
		assignments, err := suite.store.GetDirectAssignments(context.Background(), "role1", "ou1", nil)

		suite.NoError(err)
		suite.Empty(assignments)
	})
	suite.Run("query error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
		suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, "role1", "ou1", "user3",
			testDeploymentID).Return(nil, errors.New("db error")).Once()

		_, err := suite.store.GetDirectAssignments(context.Background(), "role1", "ou1", []string{"user3"})

		suite.Error(err)
	})
	suite.Run("client error is propagated", func() {
		suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("client error")).Once()

		_, err := suite.store.GetDirectAssignments(context.Background(), "role1", "ou1", []string{"user5"})

		suite.Error(err)
	})
}

func (suite *RoleStoreTestSuite) TestGetHeldPermissionsByResourceServer_UsesOneScopedQuery() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil).Once()
	suite.mockDBClient.On("QueryContext", mock.Anything,
		mock.MatchedBy(func(query dbmodel.DBQuery) bool {
			suite.Contains(query.Query, "SELECT DISTINCT rp.PERMISSION")
			suite.Contains(query.Query, "ra.DEPLOYMENT_ID = $1")
			suite.Contains(query.Query, "rp.DEPLOYMENT_ID = $1")
			suite.Contains(query.Query, "ra.ASSIGNEE_ID = $2 AND ra.ASSIGNMENT_OU_ID = $3")
			suite.Contains(query.Query, "ra.ASSIGNEE_ID IN ($4) AND ra.ASSIGNMENT_OU_ID = $5")
			suite.Contains(query.Query, "rp.ROLE_ID IN ($6)")
			suite.Contains(query.Query, "rp.RESOURCE_SERVER_ID = $7")
			suite.NotContains(query.Query, "rp.PERMISSION IN")
			suite.NotContains(query.SQLiteQuery, "rp.PERMISSION IN")
			return true
		}), testDeploymentID, "user-1", "ou-1", "group-1", "ou-1", "mapped-role", "booking-api").
		Return([]map[string]interface{}{
			{"permission": "reservations:create"}, {"permission": "reservations:view"},
		}, nil).Once()
	permissions, err := suite.store.GetHeldPermissionsByResourceServer(
		context.Background(), "user-1", []string{"group-1"}, []string{"mapped-role"}, "ou-1", "booking-api")
	suite.NoError(err)
	suite.Equal([]string{"reservations:create", "reservations:view"}, permissions)
	suite.mockDBClient.AssertNumberOfCalls(suite.T(), "QueryContext", 1)
}

func (suite *RoleStoreTestSuite) TestGetHeldPermissionsByResourceServer_EmptySubjectSkipsQuery() {
	permissions, err := suite.store.GetHeldPermissionsByResourceServer(
		context.Background(), "", nil, nil, "", "booking-api")
	suite.NoError(err)
	suite.Empty(permissions)
	suite.mockDBClient.AssertNotCalled(suite.T(), "QueryContext")
}

func (suite *RoleStoreTestSuite) TestGetHeldPermissionsByResourceServer_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("QueryContext", mock.Anything, mock.Anything, testDeploymentID, "user-1", "booking-api").
		Return(nil, errors.New("read failed")).Once()
	permissions, err := suite.store.GetHeldPermissionsByResourceServer(
		context.Background(), "user-1", nil, nil, "", "booking-api")
	suite.ErrorContains(err, "read failed")
	suite.Nil(permissions)
}
