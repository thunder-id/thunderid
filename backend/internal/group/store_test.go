// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"

	"github.com/thunder-id/thunderid/internal/system/config"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

type GroupStoreTestSuite struct {
	suite.Suite
}

func TestGroupStoreTestSuite(t *testing.T) {
	suite.Run(t, new(GroupStoreTestSuite))
}

const queryGroupExistsID = "GRQ-GROUP_MGT-18"
const testDeploymentID = "test-deployment-id"

type validateGroupIDsSetupFn func(
	*providermock.DBProviderInterfaceMock,
	*providermock.DBClientInterfaceMock,
)

type validateGroupIDsOverrideFn func(*bool) func()

type validateGroupIDsPostAssertFn func(
	*testing.T,
	*providermock.DBProviderInterfaceMock,
	*providermock.DBClientInterfaceMock,
	bool,
)

func assertBuilderErrorPostconditions(
	t *testing.T,
	providerMock *providermock.DBProviderInterfaceMock,
	dbClientMock *providermock.DBClientInterfaceMock,
	builderCalled bool,
) {
	require.True(t, builderCalled)
	dbClientMock.AssertNotCalled(t, "QueryContext", mock.Anything, mock.Anything, mock.Anything)
}

func assertEmptyInputPostconditions(
	t *testing.T,
	providerMock *providermock.DBProviderInterfaceMock,
	dbClientMock *providermock.DBClientInterfaceMock,
	builderCalled bool,
) {
	require.False(t, builderCalled)
	providerMock.AssertNotCalled(t, "GetEntityDBClient", mock.Anything)
	dbClientMock.AssertNotCalled(t, "QueryContext", mock.Anything, mock.Anything, mock.Anything)
}

type groupConflictTestCase struct {
	name          string
	setupDB       func(*providermock.DBClientInterfaceMock)
	setupProvider func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
	invoke        func(*groupStore, *providermock.DBClientInterfaceMock) error
	expectErr     string
	expectErrIs   error
}

func (suite *GroupStoreTestSuite) runGroupNameConflictTestCases(testCases []groupConflictTestCase) {
	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setupDB != nil {
				tc.setupDB(dbClientMock)
			}
			if tc.setupProvider != nil {
				tc.setupProvider(providerMock, dbClientMock)
			}

			err := tc.invoke(store, dbClientMock)

			switch {
			case tc.expectErrIs != nil:
				suite.Require().ErrorIs(err, tc.expectErrIs)
			case tc.expectErr != "":
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			default:
				suite.Require().NoError(err)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupListCount() {
	testCases := []struct {
		name      string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		wantErr   string
		wantCount int
	}{
		{
			name: "success",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupListCount, testDeploymentID).
					Return([]map[string]interface{}{{"total": int64(7)}}, nil).
					Once()
			},
			wantCount: 7,
		},
		{
			name: "client error",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("no client")).
					Once()
			},
			wantErr:   "failed to get database client",
			wantCount: 0,
		},
		{
			name: "query error",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupListCount, testDeploymentID).
					Return(nil, errors.New("boom")).
					Once()
			},
			wantErr:   "boom",
			wantCount: 0,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			count, err := store.GetGroupListCount(context.Background())

			if tc.wantErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.wantErr)
			} else {
				suite.Require().NoError(err)
			}
			suite.Require().Equal(tc.wantCount, count)

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupList() {
	type expectedGroup struct {
		id   string
		name string
		ouID string
	}

	testCases := []struct {
		name       string
		limit      int
		offset     int
		setup      func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		wantErr    string
		wantGroups []expectedGroup
	}{
		{
			name:   "success",
			limit:  5,
			offset: 0,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				rows := []map[string]interface{}{
					{
						"id":          "g1",
						"name":        "Group 1",
						"description": "Desc 1",
						"ou_id":       "ou-1",
					},
					{
						"id":          "g2",
						"name":        "Group 2",
						"description": "Desc 2",
						"ou_id":       "ou-2",
					},
				}

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupList, 5, 0, testDeploymentID).
					Return(rows, nil).
					Once()
			},
			wantGroups: []expectedGroup{
				{id: "g1", name: "Group 1", ouID: "ou-1"},
				{id: "g2", name: "Group 2", ouID: "ou-2"},
			},
		},
		{
			name:   "provider error",
			limit:  1,
			offset: 0,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("boom")).
					Once()
			},
			wantErr: "failed to get database client",
		},
		{
			name:   "query error",
			limit:  1,
			offset: 0,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupList, 1, 0, testDeploymentID).
					Return(nil, errors.New("query fail")).
					Once()
			},
			wantErr: "failed to execute group list query",
		},
		{
			name:   "invalid row",
			limit:  1,
			offset: 0,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupList, 1, 0, testDeploymentID).
					Return([]map[string]interface{}{
						{
							"id":   "g1",
							"name": "Group 1",
							// Missing description to trigger validation error
							"ou_id": "ou-1",
						},
					}, nil).
					Once()
			},
			wantErr: "failed to build group from result row",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			groups, err := store.GetGroupList(context.Background(), tc.limit, tc.offset)

			if tc.wantErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.wantErr)
				suite.Require().Nil(groups)
			} else {
				suite.Require().NoError(err)
				suite.Require().Len(groups, len(tc.wantGroups))
				for idx, expected := range tc.wantGroups {
					suite.Require().Equal(expected.id, groups[idx].ID)
					suite.Require().Equal(expected.name, groups[idx].Name)
					suite.Require().Equal(expected.ouID, groups[idx].OUID)
				}
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_CreateGroup() {
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroup() {
	type groupAssertion func(GroupDAO)

	testCases := []struct {
		name        string
		groupID     string
		setup       func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr   string
		expectErrIs error
		assertGroup groupAssertion
	}{
		{
			name:    "success",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupByID, "grp-001", testDeploymentID).
					Return([]map[string]interface{}{
						{
							"id":          "grp-001",
							"name":        "Engineering",
							"description": "Core team",
							"ou_id":       "ou-1",
						},
					}, nil).
					Once()
			},
			assertGroup: func(group GroupDAO) {
				suite.Require().Equal("Engineering", group.Name)
				suite.Require().Equal("ou-1", group.OUID)
			},
		},
		{
			name:    "database client error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name:    "result build error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupByID, "grp-001", testDeploymentID).
					Return([]map[string]interface{}{{"name": "group"}}, nil).
					Once()
			},
			expectErr: "failed to parse id",
		},
		{
			name:    "query error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupByID, "grp-001", testDeploymentID).
					Return(nil, errors.New("query fail")).
					Once()
			},
			expectErr: "failed to execute query",
		},
		{
			name:    "unexpected multiple results",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupByID, "grp-001", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "grp-001"},
						{"id": "grp-002"},
					}, nil).
					Once()
			},
			expectErr: "unexpected number of results",
		},
		{
			name:    "group not found",
			groupID: "grp-404",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupByID, "grp-404", testDeploymentID).
					Return([]map[string]interface{}{}, nil).
					Once()
			},
			expectErrIs: ErrGroupNotFound,
			assertGroup: func(group GroupDAO) {
				suite.Require().Empty(group.ID)
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			group, err := store.GetGroup(context.Background(), tc.groupID)

			switch {
			case tc.expectErrIs != nil:
				suite.Require().ErrorIs(err, tc.expectErrIs)
			case tc.expectErr != "":
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			default:
				suite.Require().NoError(err)
			}

			if tc.assertGroup != nil {
				tc.assertGroup(group)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_IsGroupMemberDeclarative() {
	declared, err := (&groupStore{}).IsGroupMemberDeclarative(context.Background(), "grp-001", "usr-001")

	suite.NoError(err)
	suite.False(declared, "the database store never declares a member")
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupMembers() {
	testCases := []struct {
		name       string
		groupID    string
		limit      int
		offset     int
		setup      func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr  string
		assertList func([]Member)
	}{
		{
			name:    "success",
			groupID: "grp-001",
			limit:   2,
			offset:  0,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMembers, "grp-001", 2, 0, testDeploymentID).
					Return([]map[string]interface{}{
						{"member_id": "usr-1", "member_type": "entity"},
						{"member_id": "grp-2", "member_type": "group"},
					}, nil).
					Once()
			},
			assertList: func(members []Member) {
				suite.Require().Len(members, 2)
				suite.Require().Equal(memberTypeEntity, members[0].Type)
				suite.Require().Equal("grp-2", members[1].ID)
			},
		},
		{
			name:    "query error",
			groupID: "grp-001",
			limit:   2,
			offset:  0,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMembers, "grp-001", 2, 0, testDeploymentID).
					Return(nil, errors.New("query failed")).
					Once()
			},
			expectErr: "failed to get group members",
		},
		{
			name:    "database client error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			members, err := store.GetGroupMembers(context.Background(), tc.groupID, tc.limit, tc.offset)

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
				suite.Require().Nil(members)
			} else {
				suite.Require().NoError(err)
				tc.assertList(members)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupMember() {
	testCases := []struct {
		name      string
		rows      []map[string]interface{}
		queryErr  error
		clientErr error
		expect    *Member
		expectErr string
	}{
		{
			name:   "found",
			rows:   []map[string]interface{}{{"member_id": "grp-2", "member_type": "group"}},
			expect: &Member{ID: "grp-2", Type: MemberTypeGroup},
		},
		{name: "not a member", rows: []map[string]interface{}{}},
		{name: "invalid result format", rows: []map[string]interface{}{{"member_id": 1, "member_type": "group"}}},
		{name: "query error", queryErr: errors.New("query fail"), expectErr: "failed to get group member"},
		{name: "database client error", clientErr: errors.New("client fail"),
			expectErr: "failed to get database client"},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			if tc.clientErr != nil {
				providerMock.On("GetEntityDBClient").Return(nil, tc.clientErr).Once()
			} else {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMember, "grp-001", "grp-2", testDeploymentID).
					Return(tc.rows, tc.queryErr).
					Once()
			}
			store := &groupStore{dbProvider: providerMock}

			member, err := store.GetGroupMember(context.Background(), "grp-001", "grp-2")

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
				suite.Require().Nil(member)
				return
			}
			suite.Require().NoError(err)
			suite.Require().Equal(tc.expect, member)
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupMemberCount() {
	testCases := []struct {
		name      string
		groupID   string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr string
		expect    int
	}{
		{
			name:    "success",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMemberCount, "grp-001", testDeploymentID).
					Return([]map[string]interface{}{
						{"total": int64(3)},
					}, nil).
					Once()
			},
			expect: 3,
		},
		{
			name:    "query error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMemberCount, "grp-001", testDeploymentID).
					Return(nil, errors.New("query fail")).
					Once()
			},
			expectErr: "failed to get group member count",
		},
		{
			name:    "database client error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name:    "empty result",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMemberCount, "grp-001", testDeploymentID).
					Return([]map[string]interface{}{}, nil).
					Once()
			},
			expect: 0,
		},
		{
			name:    "invalid result format",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupMemberCount, "grp-001", testDeploymentID).
					Return([]map[string]interface{}{{"total": "invalid"}}, nil).
					Once()
			},
			expect: 0,
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			count, err := store.GetGroupMemberCount(context.Background(), tc.groupID)

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			} else {
				suite.Require().NoError(err)
				suite.Require().Equal(tc.expect, count)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_UpdateGroup() {
	groupDAO := GroupDAO{
		ID:          "grp-001",
		Name:        "Engineering",
		Description: "Core",
		OUID:        "ou-1",
	}

	groupMinimal := GroupDAO{ID: "grp-001"}

	testCases := []struct {
		name        string
		group       GroupDAO
		setup       func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr   string
		expectErrIs error
	}{
		{
			name:  "rows affected zero",
			group: groupDAO,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryUpdateGroup,
						groupDAO.ID,
						groupDAO.OUID,
						nil,
						groupDAO.Name,
						groupDAO.Description,
						mock.Anything,
						testDeploymentID,
					).
					Return(int64(0), nil).
					Once()
			},
			expectErrIs: ErrGroupNotFound,
		},
		{
			name:  "database client error",
			group: groupMinimal,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name:  "update error",
			group: groupMinimal,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryUpdateGroup,
						groupMinimal.ID,
						groupMinimal.OUID,
						nil,
						groupMinimal.Name,
						groupMinimal.Description,
						mock.Anything,
						testDeploymentID,
					).
					Return(int64(0), errors.New("update fail")).
					Once()
			},
			expectErr: "failed to execute query",
		},
		{
			name:  "success",
			group: groupDAO,
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryUpdateGroup,
						groupDAO.ID,
						groupDAO.OUID,
						nil,
						groupDAO.Name,
						groupDAO.Description,
						mock.Anything,
						testDeploymentID,
					).
					Return(int64(1), nil).
					Once()
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())

			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			err := store.UpdateGroup(context.Background(), tc.group)

			switch {
			case tc.expectErrIs != nil:
				suite.Require().ErrorIs(err, tc.expectErrIs)
			case tc.expectErr != "":
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			default:
				suite.Require().NoError(err)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_DeleteGroup() {
	testCases := []struct {
		name      string
		groupID   string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr string
	}{
		{
			name:    "database client error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name:    "delete members error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryDeleteGroupMembers,
						"grp-001",
						testDeploymentID,
					).
					Return(int64(0), errors.New("delete fail")).
					Once()
			},
			expectErr: "failed to delete group members",
		},
		{
			name:    "delete group exec error",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryDeleteGroupMembers,
						"grp-001",
						testDeploymentID,
					).
					Return(int64(1), nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryDeleteGroup,
						"grp-001",
						testDeploymentID,
					).
					Return(int64(0), errors.New("delete fail")).
					Once()
			},
			expectErr: "failed to execute query",
		},
		{
			name:    "success",
			groupID: "grp-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryDeleteGroupMembers,
						"grp-001",
						testDeploymentID,
					).
					Return(int64(1), nil).
					Once()
				dbClientMock.
					On(
						"ExecuteContext",
						mock.Anything,
						QueryDeleteGroup,
						"grp-001",
						testDeploymentID,
					).
					Return(int64(1), nil).
					Once()
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())

			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			err := store.DeleteGroup(context.Background(), tc.groupID)

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			} else {
				suite.Require().NoError(err)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_ValidateGroupIDs() {
	t := suite.T()
	type testCase struct {
		name            string
		groupIDs        []string
		setup           validateGroupIDsSetupFn
		overrideBuilder validateGroupIDsOverrideFn
		wantInvalid     []string
		wantErr         string
		postAssert      validateGroupIDsPostAssertFn
	}

	queryMatcher := func() interface{} {
		return mock.MatchedBy(func(q dbmodel.DBQuery) bool { return q.ID == queryGroupExistsID })
	}

	testCases := []testCase{
		{
			name:     "returns missing IDs",
			groupIDs: []string{"grp-1", "grp-2"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, queryMatcher(), "grp-1", "grp-2", testDeploymentID).
					Return([]map[string]interface{}{{"id": "grp-1"}}, nil).
					Once()
			},
			wantInvalid: []string{"grp-2"},
		},
		{
			name:     "preserves invalid order including empty IDs",
			groupIDs: []string{"grp-miss", "", "grp-hit"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, queryMatcher(), "grp-miss", "", "grp-hit", testDeploymentID).
					Return([]map[string]interface{}{{"id": "grp-hit"}}, nil).
					Once()
			},
			wantInvalid: []string{"grp-miss", ""},
		},
		{
			name:     "query error",
			groupIDs: []string{"grp-1"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, queryMatcher(), "grp-1", testDeploymentID).
					Return(nil, errors.New("query fail")).
					Once()
			},
			wantErr: "failed to execute query",
		},
		{
			name:     "builder error",
			groupIDs: []string{"grp-1"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()
			},
			overrideBuilder: func(builderCalled *bool) func() {
				originalBuilder := buildBulkGroupExistsQueryFunc
				buildBulkGroupExistsQueryFunc = func(
					groupIDs []string, deploymentID string,
				) (dbmodel.DBQuery, []interface{}, error) {
					if builderCalled != nil {
						*builderCalled = true
					}
					return dbmodel.DBQuery{}, nil, errors.New("builder fail")
				}
				return func() { buildBulkGroupExistsQueryFunc = originalBuilder }
			},
			wantErr:    "failed to build bulk group exists query",
			postAssert: assertBuilderErrorPostconditions,
		},
		{
			name:     "db client error",
			groupIDs: []string{"grp-1"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			wantErr: "failed to get database client",
		},
		{
			name:        "empty input returns immediately",
			groupIDs:    []string{},
			wantInvalid: []string{},
			overrideBuilder: func(builderCalled *bool) func() {
				originalBuilder := buildBulkGroupExistsQueryFunc
				buildBulkGroupExistsQueryFunc = func(
					groupIDs []string, deploymentID string,
				) (dbmodel.DBQuery, []interface{}, error) {
					if builderCalled != nil {
						*builderCalled = true
					}
					return originalBuilder(groupIDs, deploymentID)
				}
				return func() { buildBulkGroupExistsQueryFunc = originalBuilder }
			},
			postAssert: assertEmptyInputPostconditions,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			providerMock := providermock.NewDBProviderInterfaceMock(t)
			dbClientMock := providermock.NewDBClientInterfaceMock(t)

			var builderCalled bool
			if tc.overrideBuilder != nil {
				restore := tc.overrideBuilder(&builderCalled)
				t.Cleanup(restore)
			}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			store := &groupStore{dbProvider: providerMock}
			invalid, err := store.ValidateGroupIDs(context.Background(), tc.groupIDs)

			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				require.Nil(t, invalid)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.wantInvalid, invalid)
			}

			if tc.postAssert != nil {
				tc.postAssert(t, providerMock, dbClientMock, builderCalled)
			}

			providerMock.AssertExpectations(t)
			dbClientMock.AssertExpectations(t)
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupsByOrganizationUnitCount() {
	testCases := []struct {
		name      string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr string
		expected  int
	}{
		{
			name: "database client error",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name: "query error",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupsByOrganizationUnitCount, "ou-1", testDeploymentID).
					Return(nil, errors.New("query fail")).
					Once()
			},
			expectErr: "failed to get group count by organization unit",
		},
		{
			name: "empty result",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupsByOrganizationUnitCount, "ou-1", testDeploymentID).
					Return([]map[string]interface{}{}, nil).
					Once()
			},
			expected: 0,
		},
		{
			name: "unexpected format",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On("QueryContext", mock.Anything, QueryGetGroupsByOrganizationUnitCount, "ou-1", testDeploymentID).
					Return([]map[string]interface{}{{"total": "not-number"}}, nil).
					Once()
			},
			expectErr: "unexpected response format",
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			count, err := store.GetGroupsByOrganizationUnitCount(context.Background(), "ou-1")

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			} else {
				suite.Require().NoError(err)
				suite.Require().Equal(tc.expected, count)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupsByOrganizationUnit() {
	testCases := []struct {
		name      string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr string
		assert    func([]GroupBasicDAO)
	}{
		{
			name: "database client error",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name: "query error",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryGetGroupsByOrganizationUnit,
						"ou-1",
						10,
						0,
						testDeploymentID,
					).
					Return(nil, errors.New("query fail")).
					Once()
			},
			expectErr: "failed to get groups by organization unit",
		},
		{
			name: "success",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(dbClientMock, nil).
					Once()

				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryGetGroupsByOrganizationUnit,
						"ou-1",
						10,
						0,
						testDeploymentID,
					).
					Return([]map[string]interface{}{
						{"id": "grp-1", "ou_id": "ou-1", "name": "g1", "description": "desc"},
					}, nil).
					Once()
			},
			assert: func(groups []GroupBasicDAO) {
				suite.Require().Len(groups, 1)
				suite.Require().Equal("g1", groups[0].Name)
				suite.Require().Equal("desc", groups[0].Description)
			},
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			groups, err := store.GetGroupsByOrganizationUnit(context.Background(), "ou-1", 10, 0)

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
				suite.Require().Nil(groups)
			} else {
				suite.Require().NoError(err)
				tc.assert(groups)
			}

			providerMock.AssertExpectations(suite.T())
			dbClientMock.AssertExpectations(suite.T())
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_CheckGroupNameConflictForCreate() {
	testCases := []groupConflictTestCase{
		{
			name: "conflict detected",
			setupDB: func(dbClientMock *providermock.DBClientInterfaceMock) {
				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryCheckGroupNameConflict,
						"engineering",
						"ou-1",
						testDeploymentID,
					).
					Return([]map[string]interface{}{{"count": int64(1)}}, nil).
					Once()
			},
			invoke: func(_ *groupStore, dbClientMock *providermock.DBClientInterfaceMock) error {
				return checkGroupNameConflictForCreate(
					context.Background(),
					dbClientMock,
					"engineering",
					"ou-1",
					testDeploymentID,
				)
			},
			expectErrIs: ErrGroupNameConflict,
		},
		{
			name: "query error",
			setupDB: func(dbClientMock *providermock.DBClientInterfaceMock) {
				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryCheckGroupNameConflict,
						"engineering",
						"ou-1",
						testDeploymentID,
					).
					Return(nil, errors.New("query fail")).
					Once()
			},
			invoke: func(_ *groupStore, dbClientMock *providermock.DBClientInterfaceMock) error {
				return checkGroupNameConflictForCreate(
					context.Background(),
					dbClientMock,
					"engineering",
					"ou-1",
					testDeploymentID,
				)
			},
			expectErr: "failed to check group name conflict",
		},
		{
			name: "no conflict",
			setupDB: func(dbClientMock *providermock.DBClientInterfaceMock) {
				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryCheckGroupNameConflict,
						"engineering",
						"ou-1",
						testDeploymentID,
					).
					Return([]map[string]interface{}{{"count": int64(0)}}, nil).
					Once()
			},
			invoke: func(_ *groupStore, dbClientMock *providermock.DBClientInterfaceMock) error {
				return checkGroupNameConflictForCreate(
					context.Background(),
					dbClientMock,
					"engineering",
					"ou-1",
					testDeploymentID,
				)
			},
		},
		{
			name: "database client error",
			setupProvider: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			invoke: func(store *groupStore, _ *providermock.DBClientInterfaceMock) error {
				return store.CheckGroupNameConflictForCreate(
					context.Background(),
					"engineering",
					"ou-1",
				)
			},
			expectErr: "failed to get database client",
		},
	}

	suite.runGroupNameConflictTestCases(testCases)
}

func (suite *GroupStoreTestSuite) TestGroupStore_CheckGroupNameConflictForUpdate() {
	testCases := []groupConflictTestCase{
		{
			name: "success",
			setupDB: func(dbClientMock *providermock.DBClientInterfaceMock) {
				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryCheckGroupNameConflictForUpdate,
						"engineering",
						"ou-1",
						"grp-1",
						testDeploymentID,
					).
					Return([]map[string]interface{}{{"count": int64(0)}}, nil).
					Once()
			},
			invoke: func(_ *groupStore, dbClientMock *providermock.DBClientInterfaceMock) error {
				return checkGroupNameConflictForUpdate(
					context.Background(),
					dbClientMock,
					"engineering",
					"ou-1",
					"grp-1",
					testDeploymentID,
				)
			},
		},
		{
			name: "conflict detected",
			setupDB: func(dbClientMock *providermock.DBClientInterfaceMock) {
				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryCheckGroupNameConflictForUpdate,
						"engineering",
						"ou-1",
						"grp-1",
						testDeploymentID,
					).
					Return([]map[string]interface{}{{"count": int64(1)}}, nil).
					Once()
			},
			invoke: func(_ *groupStore, dbClientMock *providermock.DBClientInterfaceMock) error {
				return checkGroupNameConflictForUpdate(
					context.Background(),
					dbClientMock,
					"engineering",
					"ou-1",
					"grp-1",
					testDeploymentID,
				)
			},
			expectErrIs: ErrGroupNameConflict,
		},
		{
			name: "query error",
			setupDB: func(dbClientMock *providermock.DBClientInterfaceMock) {
				dbClientMock.
					On(
						"QueryContext",
						mock.Anything,
						QueryCheckGroupNameConflictForUpdate,
						"engineering",
						"ou-1",
						"grp-1",
						testDeploymentID,
					).
					Return(nil, errors.New("query fail")).
					Once()
			},
			invoke: func(_ *groupStore, dbClientMock *providermock.DBClientInterfaceMock) error {
				return checkGroupNameConflictForUpdate(
					context.Background(),
					dbClientMock,
					"engineering",
					"ou-1",
					"grp-1",
					testDeploymentID,
				)
			},
			expectErr: "failed to check group name conflict",
		},
		{
			name: "database client error",
			setupProvider: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.
					On("GetEntityDBClient").
					Return(nil, errors.New("client fail")).
					Once()
			},
			invoke: func(store *groupStore, _ *providermock.DBClientInterfaceMock) error {
				return store.CheckGroupNameConflictForUpdate(
					context.Background(),
					"engineering",
					"ou-1",
					"grp-1",
				)
			},
			expectErr: "failed to get database client",
		},
	}

	suite.runGroupNameConflictTestCases(testCases)
}

func (suite *GroupStoreTestSuite) TestGroupStore_BuildGroupFromResultRowValidationErrors() {
	testCases := []struct {
		name    string
		row     map[string]interface{}
		wantErr string
	}{
		{
			name:    "missing group ID",
			row:     map[string]interface{}{},
			wantErr: "id",
		},
		{
			name: "missing name",
			row: map[string]interface{}{
				"id": "grp-1",
			},
			wantErr: "name",
		},
		{
			name: "missing description",
			row: map[string]interface{}{
				"id":   "grp-1",
				"name": "group",
			},
			wantErr: "description",
		},
		{
			name: "missing organization unit ID",
			row: map[string]interface{}{
				"id":          "grp-1",
				"name":        "group",
				"description": "desc",
			},
			wantErr: "ou_id",
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			_, err := buildGroupFromResultRow(tc.row)
			suite.Require().Error(err)
			suite.Require().Contains(err.Error(), tc.wantErr)
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_BuildBulkGroupExistsQueryEmpty() {
	t := suite.T()
	_, _, err := buildBulkGroupExistsQuery([]string{}, testDeploymentID)
	require.Error(t, err)
	require.Contains(t, err.Error(), "groupIDs list cannot be empty")
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupsByIDs() {
	t := suite.T()

	queryMatcher := func() interface{} {
		return mock.MatchedBy(func(q dbmodel.DBQuery) bool { return q.ID == "GRQ-GROUP_MGT-19" })
	}

	type testCase struct {
		name      string
		groupIDs  []string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		wantCount int
		wantErr   string
	}

	testCases := []testCase{
		{
			name:      "empty input returns empty slice",
			groupIDs:  []string{},
			wantCount: 0,
		},
		{
			name:     "success with multiple groups",
			groupIDs: []string{"grp-1", "grp-2"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, queryMatcher(), "grp-1", "grp-2", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "grp-1", "ou_id": "ou-1", "name": "Group One", "description": "First group"},
						{"id": "grp-2", "ou_id": "ou-1", "name": "Group Two", "description": "Second group"},
					}, nil).Once()
			},
			wantCount: 2,
		},
		{
			name:     "partial results - some IDs not found",
			groupIDs: []string{"grp-1", "grp-missing"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On(
					"QueryContext", mock.Anything, queryMatcher(), "grp-1", "grp-missing", testDeploymentID,
				).
					Return([]map[string]interface{}{
						{"id": "grp-1", "ou_id": "ou-1", "name": "Group One", "description": "First group"},
					}, nil).Once()
			},
			wantCount: 1,
		},
		{
			name:     "query error",
			groupIDs: []string{"grp-1"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, queryMatcher(), "grp-1", testDeploymentID).
					Return(nil, errors.New("query fail")).Once()
			},
			wantErr: "failed to execute query",
		},
		{
			name:     "db client error",
			groupIDs: []string{"grp-1"},
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(nil, errors.New("client fail")).Once()
			},
			wantErr: "failed to get database client",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			providerMock := providermock.NewDBProviderInterfaceMock(t)
			dbClientMock := providermock.NewDBClientInterfaceMock(t)

			if tc.setup != nil {
				tc.setup(providerMock, dbClientMock)
			}

			store := &groupStore{dbProvider: providerMock}
			groups, err := store.GetGroupsByIDs(context.Background(), tc.groupIDs)

			if tc.wantErr != "" {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.wantErr)
				require.Nil(t, groups)
			} else {
				require.NoError(t, err)
				require.Len(t, groups, tc.wantCount)
			}

			providerMock.AssertExpectations(t)
			dbClientMock.AssertExpectations(t)
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_AddMembersToGroupReturnsError() {
	t := suite.T()
	dbClientMock := providermock.NewDBClientInterfaceMock(t)

	dbClientMock.
		On(
			"ExecuteContext",
			mock.Anything,
			QueryAddMemberToGroup,
			"grp-001",
			mock.Anything, // MemberType to avoid type mismatch
			"usr-1",
			testDeploymentID,
			mock.Anything, // CREATED_AT
			mock.Anything, // UPDATED_AT
		).
		Return(int64(0), errors.New("insert fail")).
		Once()

	err := addMembersToGroup(
		context.Background(),
		dbClientMock,
		"grp-001",
		[]Member{{ID: "usr-1", Type: memberTypeEntity}},
		testDeploymentID,
	)

	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to add member to group")
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetTransitiveGroupsForEntity() {
	testCases := []struct {
		name          string
		entityID      string
		setup         func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		expectErr     string
		assertResults func([]providers.EntityGroup)
	}{
		{
			name:     "success - single group",
			entityID: "user-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything,
					QueryGetTransitiveGroupsForMember, "user-001", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "grp-001", "name": "Administrators", "ou_id": "ou-1"},
					}, nil).Once()
			},
			assertResults: func(groups []providers.EntityGroup) {
				suite.Require().Len(groups, 1)
				suite.Require().Equal("grp-001", groups[0].ID)
				suite.Require().Equal("Administrators", groups[0].Name)
				suite.Require().Equal("ou-1", groups[0].OUID)
			},
		},
		{
			name:     "success - no groups",
			entityID: "user-002",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything,
					QueryGetTransitiveGroupsForMember, "user-002", testDeploymentID).
					Return([]map[string]interface{}{}, nil).Once()
			},
			assertResults: func(groups []providers.EntityGroup) {
				suite.Require().Empty(groups)
			},
		},
		{
			name:     "database client error",
			entityID: "user-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(nil, errors.New("client fail")).Once()
			},
			expectErr: "failed to get database client",
		},
		{
			name:     "query error",
			entityID: "user-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything,
					QueryGetTransitiveGroupsForMember, "user-001", testDeploymentID).
					Return(nil, errors.New("query fail")).Once()
			},
			expectErr: "failed to get transitive groups for entity",
		},
		{
			name:     "parse error - id not string",
			entityID: "user-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything,
					QueryGetTransitiveGroupsForMember, "user-001", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": 123, "name": "Admins", "ou_id": "ou-1"},
					}, nil).Once()
			},
			expectErr: "failed to parse group id as string",
		},
		{
			name:     "parse error - name not string",
			entityID: "user-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything,
					QueryGetTransitiveGroupsForMember, "user-001", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "grp-001", "name": 42, "ou_id": "ou-1"},
					}, nil).Once()
			},
			expectErr: "failed to parse group name as string",
		},
		{
			name:     "parse error - ou_id not string",
			entityID: "user-001",
			setup: func(
				providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock,
			) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything,
					QueryGetTransitiveGroupsForMember, "user-001", testDeploymentID).
					Return([]map[string]interface{}{
						{"id": "grp-001", "name": "Admins", "ou_id": true},
					}, nil).Once()
			},
			expectErr: "failed to parse group ou_id as string",
		},
	}

	for _, tc := range testCases {
		tc := tc
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}

			tc.setup(providerMock, dbClientMock)

			groups, err := store.GetTransitiveGroupsForEntity(context.Background(), tc.entityID)

			if tc.expectErr != "" {
				suite.Require().Error(err)
				suite.Require().Contains(err.Error(), tc.expectErr)
			} else {
				suite.Require().NoError(err)
				if tc.assertResults != nil {
					tc.assertResults(groups)
				}
			}
		})
	}
}

func (suite *GroupStoreTestSuite) TestDeleteMembershipsByMember() {
	suite.Run("success returns rows affected", func() {
		providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
		dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
		providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
		dbClientMock.On("ExecuteContext", mock.Anything, QueryDeleteGroupMembershipsByMember,
			string(memberTypeEntity), "user-1", testDeploymentID).Return(int64(2), nil).Once()

		store := &groupStore{dbProvider: providerMock}
		deleted, err := store.DeleteMembershipsByMember(
			context.Background(), string(memberTypeEntity), "user-1")

		require.NoError(suite.T(), err)
		require.Equal(suite.T(), int64(2), deleted)
	})

	suite.Run("db error is propagated", func() {
		providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
		dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
		providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
		dbClientMock.On("ExecuteContext", mock.Anything, QueryDeleteGroupMembershipsByMember,
			string(memberTypeEntity), "user-1", testDeploymentID).Return(int64(0), errors.New("db error")).Once()

		store := &groupStore{dbProvider: providerMock}
		deleted, err := store.DeleteMembershipsByMember(
			context.Background(), string(memberTypeEntity), "user-1")

		require.Error(suite.T(), err)
		require.Equal(suite.T(), int64(0), deleted)
	})
}

// SetupTest loads a server runtime naming the deployment these tests assert on. The store resolves
// its deployment from the runtime rather than holding one, and other suites in this package reset
// the runtime, so it is loaded per test rather than once for the package.
func (suite *GroupStoreTestSuite) SetupTest() {
	config.ResetServerRuntime()
	_ = config.InitializeServerRuntime("", &config.Config{
		Server: engineconfig.ServerConfig{Identifier: testDeploymentID},
	})
}

func (suite *GroupStoreTestSuite) TestGroupStore_CreateGroupWritesTheProject() {
	providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
	dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
	providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
	dbClientMock.On("ExecuteContext", mock.Anything, QueryCreateGroup, "grp-001", "ou-1", "project-1",
		"Engineering", "", testDeploymentID, mock.Anything, mock.Anything).Return(int64(1), nil).Once()
	store := &groupStore{dbProvider: providerMock}

	err := store.CreateGroup(context.Background(),
		GroupDAO{ID: "grp-001", OUID: "ou-1", ProjectID: "project-1", Name: "Engineering"})

	suite.Require().NoError(err)
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupReadsTheProject() {
	providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
	dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
	providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
	dbClientMock.On("QueryContext", mock.Anything, QueryGetGroupByID, "grp-001", testDeploymentID).
		Return([]map[string]interface{}{{"id": "grp-001", "name": "Engineering", "description": "",
			"ou_id": "ou-1", "project_id": "project-1"}}, nil).Once()
	store := &groupStore{dbProvider: providerMock}

	group, err := store.GetGroup(context.Background(), "grp-001")

	suite.Require().NoError(err)
	suite.Require().Equal("project-1", group.ProjectID)
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupListByProject() {
	providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
	dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
	providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Twice()
	countQuery, countArgs := buildGetGroupsCountByProjectQuery("project-1", []string{"ou-1"}, testDeploymentID)
	dbClientMock.On("QueryContext", append([]interface{}{mock.Anything, countQuery}, countArgs...)...).
		Return([]map[string]interface{}{{"total": int64(1)}}, nil).Once()
	listQuery, listArgs := buildGetGroupsByProjectQuery("project-1", []string{"ou-1"}, 10, 0, testDeploymentID)
	dbClientMock.On("QueryContext", append([]interface{}{mock.Anything, listQuery}, listArgs...)...).
		Return([]map[string]interface{}{{"id": "grp-001", "name": "Engineering", "description": "",
			"ou_id": "ou-1", "project_id": "project-1"}}, nil).Once()
	store := &groupStore{dbProvider: providerMock}

	count, err := store.GetGroupListCountByProject(context.Background(), "project-1", []string{"ou-1"})
	suite.Require().NoError(err)
	suite.Require().Equal(1, count)

	groups, err := store.GetGroupListByProject(context.Background(), "project-1", []string{"ou-1"}, 10, 0)
	suite.Require().NoError(err)
	suite.Require().Equal([]GroupBasicDAO{{ID: "grp-001", Name: "Engineering", OUID: "ou-1",
		ProjectID: "project-1"}}, groups)
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupListByProjectErrors() {
	for name, setup := range map[string]func(*providermock.DBProviderInterfaceMock,
		*providermock.DBClientInterfaceMock){
		"client": func(providerMock *providermock.DBProviderInterfaceMock, _ *providermock.DBClientInterfaceMock) {
			providerMock.On("GetEntityDBClient").Return(nil, errors.New("client fail")).Twice()
		},
		"query": func(providerMock *providermock.DBProviderInterfaceMock,
			dbClientMock *providermock.DBClientInterfaceMock) {
			providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Twice()
			dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, errors.New("query fail")).Once()
			dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything).Return(nil, errors.New("query fail")).Once()
		},
	} {
		suite.Run(name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			setup(providerMock, dbClientMock)
			store := &groupStore{dbProvider: providerMock}

			_, err := store.GetGroupListCountByProject(context.Background(), "project-1", nil)
			suite.Require().Error(err)
			_, err = store.GetGroupListByProject(context.Background(), "project-1", nil, 10, 0)
			suite.Require().Error(err)
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupListByProjectRefusesABadRow() {
	providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
	dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
	providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
	dbClientMock.On("QueryContext", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).Return([]map[string]interface{}{{"name": "group"}}, nil).Once()
	store := &groupStore{dbProvider: providerMock}

	_, err := store.GetGroupListByProject(context.Background(), "project-1", nil, 10, 0)

	suite.Require().ErrorContains(err, "failed to build group from result row")
}

func (suite *GroupStoreTestSuite) TestGetMemberGroupIDs() {
	suite.Run("returns group IDs", func() {
		providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
		dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
		providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
		dbClientMock.On("QueryContext", mock.Anything, QueryGetMemberGroupIDs,
			string(memberTypeEntity), "user-1", testDeploymentID).
			Return([]map[string]interface{}{{"group_id": "grp-1"}, {"group_id": "grp-2"}}, nil).Once()

		store := &groupStore{dbProvider: providerMock}
		groupIDs, err := store.GetMemberGroupIDs(context.Background(), string(memberTypeEntity), "user-1")

		require.NoError(suite.T(), err)
		require.Equal(suite.T(), []string{"grp-1", "grp-2"}, groupIDs)
	})

	suite.Run("db error is propagated", func() {
		providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
		dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
		providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
		dbClientMock.On("QueryContext", mock.Anything, QueryGetMemberGroupIDs,
			string(memberTypeEntity), "user-1", testDeploymentID).Return(nil, errors.New("db error")).Once()

		store := &groupStore{dbProvider: providerMock}
		_, err := store.GetMemberGroupIDs(context.Background(), string(memberTypeEntity), "user-1")

		require.Error(suite.T(), err)
	})

	suite.Run("invalid row is rejected", func() {
		providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
		dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
		providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
		dbClientMock.On("QueryContext", mock.Anything, QueryGetMemberGroupIDs,
			string(memberTypeEntity), "user-1", testDeploymentID).
			Return([]map[string]interface{}{{"group_id": 1}}, nil).Once()

		store := &groupStore{dbProvider: providerMock}
		_, err := store.GetMemberGroupIDs(context.Background(), string(memberTypeEntity), "user-1")

		require.Error(suite.T(), err)
	})

	suite.Run("db client error is propagated", func() {
		providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
		providerMock.On("GetEntityDBClient").Return(nil, errors.New("no client")).Once()

		store := &groupStore{dbProvider: providerMock}
		_, err := store.GetMemberGroupIDs(context.Background(), string(memberTypeEntity), "user-1")

		require.Error(suite.T(), err)
	})
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupListCountOutsideProjects() {
	testCases := []struct {
		name      string
		setup     func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		wantCount int
		wantErr   string
	}{
		{
			name: "success",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, QueryGetGroupListCountOutsideProjects,
					testDeploymentID).Return([]map[string]interface{}{{"total": int64(3)}}, nil).Once()
			},
			wantCount: 3,
		},
		{
			name: "provider error",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(nil, errors.New("boom")).Once()
			},
			wantErr: "failed to get database client",
		},
		{
			name: "query error",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, QueryGetGroupListCountOutsideProjects,
					testDeploymentID).Return(nil, errors.New("query fail")).Once()
			},
			wantErr: "failed to execute group list count outside projects query",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}
			tc.setup(providerMock, dbClientMock)

			count, err := store.GetGroupListCountOutsideProjects(context.Background())

			if tc.wantErr != "" {
				suite.Require().ErrorContains(err, tc.wantErr)
				return
			}
			suite.Require().NoError(err)
			suite.Require().Equal(tc.wantCount, count)
		})
	}
}

func (suite *GroupStoreTestSuite) TestGroupStore_GetGroupListOutsideProjects() {
	testCases := []struct {
		name    string
		setup   func(*providermock.DBProviderInterfaceMock, *providermock.DBClientInterfaceMock)
		wantIDs []string
		wantErr string
	}{
		{
			name: "success",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, QueryGetGroupListOutsideProjects, 5, 0,
					testDeploymentID).Return([]map[string]interface{}{
					{"id": "g1", "name": "Group 1", "description": "Desc 1", "ou_id": "ou-1"},
					{"id": "g2", "name": "Group 2", "description": "Desc 2", "ou_id": "ou-2"},
				}, nil).Once()
			},
			wantIDs: []string{"g1", "g2"},
		},
		{
			name: "provider error",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				_ *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(nil, errors.New("boom")).Once()
			},
			wantErr: "failed to get database client",
		},
		{
			name: "query error",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, QueryGetGroupListOutsideProjects, 5, 0,
					testDeploymentID).Return(nil, errors.New("query fail")).Once()
			},
			wantErr: "failed to execute group list outside projects query",
		},
		{
			name: "invalid row",
			setup: func(providerMock *providermock.DBProviderInterfaceMock,
				dbClientMock *providermock.DBClientInterfaceMock) {
				providerMock.On("GetEntityDBClient").Return(dbClientMock, nil).Once()
				dbClientMock.On("QueryContext", mock.Anything, QueryGetGroupListOutsideProjects, 5, 0,
					testDeploymentID).Return([]map[string]interface{}{{"id": "g1", "name": "Group 1"}}, nil).Once()
			},
			wantErr: "failed to build group from result row",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			providerMock := providermock.NewDBProviderInterfaceMock(suite.T())
			dbClientMock := providermock.NewDBClientInterfaceMock(suite.T())
			store := &groupStore{dbProvider: providerMock}
			tc.setup(providerMock, dbClientMock)

			groups, err := store.GetGroupListOutsideProjects(context.Background(), 5, 0)

			if tc.wantErr != "" {
				suite.Require().ErrorContains(err, tc.wantErr)
				suite.Require().Nil(groups)
				return
			}
			suite.Require().NoError(err)
			ids := make([]string, 0, len(groups))
			for _, g := range groups {
				ids = append(ids, g.ID)
			}
			suite.Require().Equal(tc.wantIDs, ids)
		})
	}
}
