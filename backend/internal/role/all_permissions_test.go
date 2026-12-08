// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package role

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/groupmock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const (
	testRSSystem  = "01900000-0000-7000-8000-000000000020"
	testRSPayroll = "01900000-0000-7000-8000-0000000000aa"
)

// ---------------------------------------------------------------------------
// buildAllPermissionsForAssigneesQuery
// ---------------------------------------------------------------------------

func TestBuildAllPermissionsForAssigneesQuery(t *testing.T) {
	const deploymentID = "test-deployment"

	t.Run("NoEntityAndNoGroupsYieldsMatchNothingQuery", func(t *testing.T) {
		query, args := buildAllPermissionsForAssigneesQuery("", nil, deploymentID)

		assert.Equal(t, "RLQ-ROLE_MGT-26", query.ID)
		assert.Empty(t, args)
		assert.Contains(t, query.Query, "WHERE 1=0")
	})

	t.Run("ProjectsResourceServerAlongsidePermission", func(t *testing.T) {
		query, _ := buildAllPermissionsForAssigneesQuery("user1", nil, deploymentID)

		assert.Contains(t, query.Query, "ra.ASSIGNMENT_OU_ID")
		assert.Contains(t, query.Query, "rp.RESOURCE_SERVER_ID")
		assert.Contains(t, query.Query, "rp.PERMISSION")
	})

	// The point of this query is to enumerate, so neither filter may appear.
	t.Run("AppliesNoResourceServerOrPermissionFilter", func(t *testing.T) {
		query, _ := buildAllPermissionsForAssigneesQuery("user1", []string{"grp1"}, deploymentID)

		assert.NotContains(t, query.Query, "rp.PERMISSION IN")
		assert.NotContains(t, query.Query, "rp.RESOURCE_SERVER_ID =")
	})

	t.Run("EntityOnly", func(t *testing.T) {
		query, args := buildAllPermissionsForAssigneesQuery("user1", nil, deploymentID)

		assert.Contains(t, query.Query, "ra.ASSIGNEE_TYPE = 'entity' AND ra.ASSIGNEE_ID = $1")
		assert.Contains(t, query.Query, "AND rp.DEPLOYMENT_ID = $2")
		assert.NotContains(t, query.Query, "ASSIGNEE_TYPE = 'group'")
		assert.Equal(t, []interface{}{"user1", deploymentID}, args)
	})

	t.Run("GroupsOnly", func(t *testing.T) {
		query, args := buildAllPermissionsForAssigneesQuery("", []string{"grp1", "grp2"}, deploymentID)

		assert.Contains(t, query.Query, "ra.ASSIGNEE_ID IN ($1, $2)")
		assert.Contains(t, query.Query, "AND rp.DEPLOYMENT_ID = $3")
		assert.NotContains(t, query.Query, "ASSIGNEE_TYPE = 'entity'")
		assert.Equal(t, []interface{}{"grp1", "grp2", deploymentID}, args)
	})

	t.Run("EntityAndGroupsAreOred", func(t *testing.T) {
		query, args := buildAllPermissionsForAssigneesQuery("user1", []string{"grp1", "grp2"}, deploymentID)

		assert.Contains(t, query.Query, " OR ")
		assert.Contains(t, query.Query, "ra.ASSIGNEE_ID = $1")
		assert.Contains(t, query.Query, "ra.ASSIGNEE_ID IN ($2, $3)")
		assert.Contains(t, query.Query, "AND rp.DEPLOYMENT_ID = $4")
		assert.Equal(t, []interface{}{"user1", "grp1", "grp2", deploymentID}, args)
	})

	// DEPLOYMENT_ID is the last parameter and occurs three times (twice in the join, once in WHERE).
	// Every earlier argument is bound once by its positional index 1..len(args)-1.
	t.Run("PlaceholdersMatchArgs", func(t *testing.T) {
		placeholderPattern := regexp.MustCompile(`\$(\d+)`)
		for _, n := range []int{0, 1, 3, 12} {
			groupIDs := make([]string, n)
			for i := range groupIDs {
				groupIDs[i] = fmt.Sprintf("grp%d", i)
			}
			query, args := buildAllPermissionsForAssigneesQuery("user1", groupIDs, deploymentID)

			require.Len(t, args, n+2, "args for %d groups: entity + groups + deployment", n)
			assert.Equal(t, deploymentID, args[len(args)-1], "deployment ID must be the last argument")

			matches := placeholderPattern.FindAllStringSubmatch(query.Query, -1)
			require.Len(t, matches, len(args)+2,
				"placeholder count must equal three deployment IDs plus one per earlier arg, for %d groups", n)

			counts := make(map[int]int, len(args))
			for _, m := range matches {
				idx, err := strconv.Atoi(m[1])
				require.NoError(t, err)
				require.True(t, idx >= 1 && idx <= len(args),
					"placeholder $%d out of range 1..%d for %d groups", idx, len(args), n)
				counts[idx]++
			}

			for i := 1; i < len(args); i++ {
				assert.Equal(t, 1, counts[i], "arg $%d must occur once for %d groups", i, n)
			}
			assert.Equal(t, 3, counts[len(args)],
				"deployment placeholder $%d must occur three times for %d groups", len(args), n)
		}
	})

	t.Run("OrdersDeterministically", func(t *testing.T) {
		query, _ := buildAllPermissionsForAssigneesQuery("user1", nil, deploymentID)

		assert.Contains(t, query.Query, "ORDER BY ra.ASSIGNMENT_OU_ID, rp.RESOURCE_SERVER_ID, rp.PERMISSION")
	})
}

// ---------------------------------------------------------------------------
// resourcePermissionsFromMap / mergePermissionsByOU
// ---------------------------------------------------------------------------

func TestResourcePermissionsFromMap(t *testing.T) {
	t.Run("EmptyMapYieldsEmptySlice", func(t *testing.T) {
		assert.Empty(t, resourcePermissionsFromMap(map[string][]string{}))
	})

	t.Run("DeduplicatesAndSorts", func(t *testing.T) {
		result := resourcePermissionsFromMap(map[string][]string{
			testRSPayroll: {"payroll:write", "payroll:read", "payroll:read"},
			testRSSystem:  {"system:user"},
		})

		require.Len(t, result, 2)
		// Resource servers are sorted by ID. testRSSystem ends in "...20" and testRSPayroll in
		// "...aa", and '2' < 'a', so the system resource server comes first.
		assert.Equal(t, testRSSystem, result[0].ResourceServerID)
		assert.Equal(t, testRSPayroll, result[1].ResourceServerID)
		assert.Equal(t, []string{"system:user"}, result[0].Permissions)
		assert.Equal(t, []string{"payroll:read", "payroll:write"}, result[1].Permissions)
	})
}

func TestMergePermissionsByOU(t *testing.T) {
	inUnit := func(ouID, resourceServerID string, permissions ...string) map[string][]ResourcePermissions {
		return map[string][]ResourcePermissions{
			ouID: {{ResourceServerID: resourceServerID, Permissions: permissions}},
		}
	}

	t.Run("UnionsAcrossSourcesPerOrganizationUnit", func(t *testing.T) {
		result := mergePermissionsByOU(
			inUnit("ou-1", testRSSystem, "system:user"),
			inUnit("ou-1", testRSSystem, "system:group"),
			inUnit("ou-2", testRSPayroll, "payroll:read"),
		)

		assert.Equal(t, map[string][]ResourcePermissions{
			"ou-1": {{ResourceServerID: testRSSystem, Permissions: []string{"system:group", "system:user"}}},
			"ou-2": {{ResourceServerID: testRSPayroll, Permissions: []string{"payroll:read"}}},
		}, result)
	})

	t.Run("DeduplicatesOverlapBetweenSources", func(t *testing.T) {
		result := mergePermissionsByOU(inUnit("ou-1", testRSSystem, "system"), inUnit("ou-1", testRSSystem, "system"))

		assert.Equal(t, []string{"system"}, result["ou-1"][0].Permissions)
	})

	t.Run("NoSourcesYieldsEmpty", func(t *testing.T) {
		assert.Empty(t, mergePermissionsByOU())
	})
}

// ---------------------------------------------------------------------------
// compositeRoleStore.GetAllPermissionsForAssignees
// ---------------------------------------------------------------------------

func TestCompositeGetAllPermissionsForAssignees(t *testing.T) {
	ctx := context.Background()

	newComposite := func(t *testing.T) (*roleStoreInterfaceMock, *roleStoreInterfaceMock, roleStoreInterface) {
		dbStore := newRoleStoreInterfaceMock(t)
		fileStore := newRoleStoreInterfaceMock(t)
		return dbStore, fileStore, newCompositeRoleStore(fileStore, dbStore)
	}

	t.Run("NoEntityAndNoGroupsShortCircuits", func(t *testing.T) {
		_, _, store := newComposite(t)

		result, err := store.GetAllPermissionsForAssignees(ctx, "", nil)

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("UnionsDatabaseAndDeclarativeSources", func(t *testing.T) {
		dbStore, fileStore, store := newComposite(t)
		dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{"ou-1": {
				{ResourceServerID: testRSSystem, Permissions: []string{"system:group"}},
			}}, nil).Once()
		fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{"ou-1": {
				{ResourceServerID: testRSSystem, Permissions: []string{"system:user"}},
			}}, nil).Once()
		dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
			Return(map[string][]string{}, nil).Once()

		result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

		require.NoError(t, err)
		require.Len(t, result["ou-1"], 1)
		assert.Equal(t, []string{"system:group", "system:user"}, result["ou-1"][0].Permissions)
	})

	// The third source: a declarative role definition whose assignment was added at runtime and
	// therefore lives in the database. Neither store sees this on its own.
	t.Run("IncludesCrossStoreDeclarativeRoleWithDatabaseAssignment", func(t *testing.T) {
		dbStore, fileStore, store := newComposite(t)
		dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
			Return(map[string][]string{"declarativeRole": {"ou-1", "ou-2"}}, nil).Once()
		fileStore.EXPECT().IsRoleExist(ctx, "declarativeRole").Return(true, nil).Once()
		fileStore.EXPECT().GetRole(ctx, "declarativeRole").Return(RoleWithPermissions{
			ID: "declarativeRole",
			Permissions: []ResourcePermissions{
				{ResourceServerID: testRSSystem, Permissions: []string{"system"}},
			},
		}, nil).Once()

		result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

		require.NoError(t, err)
		assert.Equal(t, map[string][]ResourcePermissions{
			"ou-1": {{ResourceServerID: testRSSystem, Permissions: []string{"system"}}},
			"ou-2": {{ResourceServerID: testRSSystem, Permissions: []string{"system"}}},
		}, result, "a declarative role assigned at runtime must still be reported, in each unit it is assigned in")
	})

	t.Run("SkipsDatabaseOnlyRolesInCrossStorePass", func(t *testing.T) {
		dbStore, fileStore, store := newComposite(t)
		dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
			Return(map[string][]string{"dbRole": {"ou-1"}}, nil).Once()
		fileStore.EXPECT().IsRoleExist(ctx, "dbRole").Return(false, nil).Once()

		result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	t.Run("SkipsRemovedDeclarativeRole", func(t *testing.T) {
		dbStore, fileStore, store := newComposite(t)
		dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
			Return(map[string][]string{"gone": {"ou-1"}}, nil).Once()
		fileStore.EXPECT().IsRoleExist(ctx, "gone").Return(true, nil).Once()
		fileStore.EXPECT().GetRole(ctx, "gone").Return(RoleWithPermissions{}, ErrRoleNotFound).Once()

		result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

		require.NoError(t, err)
		assert.Empty(t, result)
	})

	// A storage failure must not read as "holds nothing": the caller compares this against the
	// permissions a grant would transfer, so an empty set would wrongly permit the grant.
	t.Run("UnexpectedFileStoreErrorPropagates", func(t *testing.T) {
		dbStore, fileStore, store := newComposite(t)
		dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
			Return(map[string][]string{"r1": {"ou-1"}}, nil).Once()
		fileStore.EXPECT().IsRoleExist(ctx, "r1").Return(true, nil).Once()
		fileStore.EXPECT().GetRole(ctx, "r1").
			Return(RoleWithPermissions{}, errors.New("disk failure")).Once()

		result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

		require.Error(t, err)
		assert.Nil(t, result)
	})

	t.Run("DatabaseStoreErrorPropagates", func(t *testing.T) {
		dbStore, _, store := newComposite(t)
		dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(nil, errors.New("db down")).Once()

		result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

		require.Error(t, err)
		assert.Nil(t, result)
	})
}

// ---------------------------------------------------------------------------
// roleService.GetAllPermissions
// ---------------------------------------------------------------------------

func TestRoleServiceGetAllPermissions(t *testing.T) {
	ctx := context.Background()

	// availableIn answers that every organization unit may use every resource server except the one unavailable
	// names for it.
	availableIn := func(t *testing.T, unavailable map[string]string) *resourcemock.ResourceServiceInterfaceMock {
		resources := resourcemock.NewResourceServiceInterfaceMock(t)
		resources.EXPECT().IsResourceServerAvailableInOU(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
			func(_ context.Context, resourceServerID, ouID string) (bool, *tidcommon.ServiceError) {
				return unavailable[ouID] != resourceServerID, nil
			}).Maybe()
		return resources
	}
	twoUnits := map[string][]ResourcePermissions{
		"ou-1": {
			{ResourceServerID: testRSSystem, Permissions: []string{"system:group"}},
			{ResourceServerID: testRSPayroll, Permissions: []string{"payroll:read"}},
		},
		"ou-2": {{ResourceServerID: testRSSystem, Permissions: []string{"system:group", "system:user"}}},
	}

	t.Run("MergesEveryAssignmentUnitKeyedByResourceServer", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		store.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{"grp1"}).Return(twoUnits, nil).Once()
		svc := &roleService{roleStore: store}

		result, svcErr := svc.GetAllPermissions(ctx, "user1", []string{"grp1"})

		require.Nil(t, svcErr)
		assert.Equal(t, []string{"system:group", "system:user"}, result[testRSSystem])
		assert.Equal(t, []string{"payroll:read"}, result[testRSPayroll])
	})

	// What may be used counts, in each organization unit a role is assigned in, only the permissions of the
	// resource servers that unit may use, and each unit and resource server is asked about once.
	t.Run("UsableCountsOnlyResourceServersEachAssignmentUnitMayUse", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		store.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).Return(twoUnits, nil).Once()
		resources := availableIn(t, map[string]string{"ou-1": testRSPayroll})
		svc := &roleService{roleStore: store, resourceService: resources}

		result, svcErr := svc.GetUsablePermissions(ctx, "user1", nil)

		require.Nil(t, svcErr)
		assert.Equal(t, []string{"system:group", "system:user"}, result[testRSSystem])
		assert.NotContains(t, result, testRSPayroll, "ou-1 may not use the payroll resource server")
		resources.AssertNumberOfCalls(t, "IsResourceServerAvailableInOU", 3)
	})

	// Unlike GetAuthorizedPermissionsByResourceServer, holding nothing is a valid answer rather
	// than a missing-argument error.
	t.Run("NoEntityAndNoGroupsIsAnEmptySetNotAnError", func(t *testing.T) {
		svc := &roleService{roleStore: newRoleStoreInterfaceMock(t)}

		result, svcErr := svc.GetAllPermissions(ctx, "", nil)

		require.Nil(t, svcErr)
		assert.Empty(t, result)
	})

	t.Run("NilGroupsIsNormalized", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		store.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(map[string][]ResourcePermissions{}, nil).Once()
		svc := &roleService{roleStore: store}

		result, svcErr := svc.GetAllPermissions(ctx, "user1", nil)

		require.Nil(t, svcErr)
		assert.Empty(t, result)
	})

	t.Run("StoreErrorBecomesInternalServerErrorAndNilSet", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		store.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
			Return(nil, errors.New("db down")).Once()
		svc := &roleService{roleStore: store}

		result, svcErr := svc.GetAllPermissions(ctx, "user1", []string{})

		require.NotNil(t, svcErr)
		assert.Nil(t, result, "a failed lookup must not be reported as an empty permission set")
	})

	t.Run("UsableAvailabilityLookupErrorBecomesInternalServerError", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		store.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).Return(twoUnits, nil).Once()
		resources := resourcemock.NewResourceServiceInterfaceMock(t)
		resources.EXPECT().IsResourceServerAvailableInOU(mock.Anything, mock.Anything, mock.Anything).
			Return(false, &tidcommon.InternalServerError).Once()
		svc := &roleService{roleStore: store, resourceService: resources}

		result, svcErr := svc.GetUsablePermissions(ctx, "user1", []string{})

		require.NotNil(t, svcErr)
		assert.Equal(t, tidcommon.InternalServerError.Code, svcErr.Code)
		assert.Nil(t, result)
	})
}

// ---------------------------------------------------------------------------
// Grant checks on the role paths
// ---------------------------------------------------------------------------

// newRefusingRoleAuthz returns an authz mock that refuses every grant check.
func newRefusingRoleAuthz(t *testing.T) sysauthz.SystemAuthorizationServiceInterface {
	mockAuthz := allowOUAccess(sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t))
	mockAuthz.On("CanGrantPermissions", mock.Anything, mock.Anything).
		Return(&sysauthz.ErrorGrantNotPermitted).Maybe()
	mockAuthz.On("CanGrantMembership", mock.Anything, mock.Anything, mock.Anything).
		Return(&sysauthz.ErrorGrantNotPermitted).Maybe()
	return mockAuthz
}

func TestRoleAssignmentGuard(t *testing.T) {
	ctx := context.Background()
	assignments := []RoleAssignment{{ID: "bob", Type: AssigneeTypeUser}}

	// Assigning a role transfers its permissions, so a caller that does not hold them is refused
	// before anything reaches the store.
	t.Run("AddAssignmentsIsRefused", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		txr := &fakeTransactioner{}
		svc := &roleAssignmentService{
			bus:           discardingBus{},
			roleStore:     store,
			transactioner: txr,
			authzService:  newRefusingRoleAuthz(t),
		}

		svcErr := svc.AddAssignments(ctx, "librarianRole", "", assignments)

		require.NotNil(t, svcErr)
		assert.Equal(t, sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
		assert.Zero(t, txr.transactCalls, "no transaction may be opened for a refused grant")
		store.AssertNotCalled(t, "AddAssignments", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("RemoveAssignmentsIsRefused", func(t *testing.T) {
		store := newRoleStoreInterfaceMock(t)
		txr := &fakeTransactioner{}
		svc := &roleAssignmentService{
			bus:           discardingBus{},
			roleStore:     store,
			transactioner: txr,
			authzService:  newRefusingRoleAuthz(t),
		}

		svcErr := svc.RemoveAssignments(ctx, "librarianRole", "", assignments)

		require.NotNil(t, svcErr)
		assert.Equal(t, sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
		assert.Zero(t, txr.transactCalls)
		store.AssertNotCalled(t, "RemoveAssignments", mock.Anything, mock.Anything, mock.Anything)
	})

	// The guard runs before assignee validation, so a refusal cannot be used to probe which
	// principals exist.
	t.Run("GuardRunsBeforeAssigneeValidation", func(t *testing.T) {
		entitySvc := entitymock.NewEntityServiceInterfaceMock(t)
		svc := &roleAssignmentService{
			bus:           discardingBus{},
			roleStore:     newRoleStoreInterfaceMock(t),
			entityService: entitySvc,
			transactioner: &fakeTransactioner{},
			authzService:  newRefusingRoleAuthz(t),
		}

		svcErr := svc.AddAssignments(ctx, "librarianRole", "", assignments)

		require.NotNil(t, svcErr)
		entitySvc.AssertNotCalled(t, "GetEntitiesByIDs", mock.Anything, mock.Anything)
	})
}

func TestToPermissionSet(t *testing.T) {
	t.Run("GroupsByResourceServer", func(t *testing.T) {
		result := toPermissionSet([]ResourcePermissions{
			{ResourceServerID: testRSSystem, Permissions: []string{"system:user"}},
			{ResourceServerID: testRSPayroll, Permissions: []string{"payroll:read"}},
		})

		assert.Equal(t, []string{"system:user"}, result[testRSSystem])
		assert.Equal(t, []string{"payroll:read"}, result[testRSPayroll])
	})

	t.Run("MergesDuplicateResourceServerEntries", func(t *testing.T) {
		result := toPermissionSet([]ResourcePermissions{
			{ResourceServerID: testRSSystem, Permissions: []string{"system:user"}},
			{ResourceServerID: testRSSystem, Permissions: []string{"system:group"}},
		})

		assert.ElementsMatch(t, []string{"system:user", "system:group"}, result[testRSSystem])
	})

	t.Run("EmptyInputYieldsEmptySet", func(t *testing.T) {
		assert.Empty(t, toPermissionSet(nil))
	})
}

// A corrupt declarative role must fail the whole enumeration rather than being skipped. Skipping
// would understate what an assignment confers.
func TestCrossStoreAllPermissions_CorruptRoleFailsClosed(t *testing.T) {
	ctx := context.Background()
	dbStore := newRoleStoreInterfaceMock(t)
	fileStore := newRoleStoreInterfaceMock(t)
	store := newCompositeRoleStore(fileStore, dbStore)

	dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
		Return(map[string][]ResourcePermissions{}, nil).Once()
	fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
		Return(map[string][]ResourcePermissions{}, nil).Once()
	dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
		Return(map[string][]string{"corrupt": {"ou-1"}}, nil).Once()
	fileStore.EXPECT().IsRoleExist(ctx, "corrupt").Return(true, nil).Once()
	fileStore.EXPECT().GetRole(ctx, "corrupt").
		Return(RoleWithPermissions{}, ErrRoleDataCorrupted).Once()

	result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

	require.Error(t, err, "corruption must not be silently skipped")
	assert.Nil(t, result)
}

// A role whose declarative definition was removed after the assignment was made genuinely confers
// nothing, so skipping it remains correct.
func TestCrossStoreAllPermissions_RemovedRoleIsStillSkipped(t *testing.T) {
	ctx := context.Background()
	dbStore := newRoleStoreInterfaceMock(t)
	fileStore := newRoleStoreInterfaceMock(t)
	store := newCompositeRoleStore(fileStore, dbStore)

	dbStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
		Return(map[string][]ResourcePermissions{}, nil).Once()
	fileStore.EXPECT().GetAllPermissionsForAssignees(ctx, "user1", []string{}).
		Return(map[string][]ResourcePermissions{}, nil).Once()
	dbStore.EXPECT().GetEntityRoleAssignmentOUIDs(ctx, "user1", []string{}).
		Return(map[string][]string{"gone": {"ou-1"}}, nil).Once()
	fileStore.EXPECT().IsRoleExist(ctx, "gone").Return(true, nil).Once()
	fileStore.EXPECT().GetRole(ctx, "gone").Return(RoleWithPermissions{}, ErrRoleNotFound).Once()

	result, err := store.GetAllPermissionsForAssignees(ctx, "user1", []string{})

	require.NoError(t, err)
	assert.Empty(t, result)
}

// A role widened between the pre-transaction check and the write must not be assignable on the
// strength of the earlier result. The second CanGrantMembership call, made inside the transaction,
// is what closes that window.
func TestModifyAssignments_RechecksInsideTransaction(t *testing.T) {
	ctx := context.Background()
	store := newRoleStoreInterfaceMock(t)
	txr := &fakeTransactioner{}

	// First call succeeds (pre-transaction), second refuses (inside the transaction), simulating a
	// concurrent role update that widened the role in between.
	authz := allowOUAccess(sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t))
	call := 0
	authz.On("CanGrantMembership", mock.Anything, sysauthz.PrincipalTypeRole, "role1").
		Return(func(context.Context, sysauthz.PrincipalType, string) *tidcommon.ServiceError {
			call++
			if call == 1 {
				return nil
			}
			return &sysauthz.ErrorGrantNotPermitted
		})

	store.EXPECT().GetRole(ctx, "role1").Return(RoleWithPermissions{ID: "role1", OUID: "ou1"}, nil).Once()
	store.EXPECT().AddAssignments(mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()

	groupSvc := groupmock.NewGroupServiceInterfaceMock(t)
	groupSvc.EXPECT().ValidateGroupIDs(ctx, []string{"grp1"}).Return(nil).Once()
	groupSvc.EXPECT().GetGroupsByIDs(ctx, []string{"grp1"}).
		Return(map[string]*group.Group{"grp1": {ID: "grp1", OUID: "ou1"}}, nil).Once()

	svc := &roleAssignmentService{
		bus:           discardingBus{},
		roleStore:     store,
		groupService:  groupSvc,
		transactioner: txr,
		authzService:  authz,
	}
	svcErr := svc.AddAssignments(ctx, "role1", "", []RoleAssignment{{ID: "grp1", Type: AssigneeTypeGroup}})

	require.NotNil(t, svcErr)
	assert.Equal(t, sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code,
		"the in-transaction refusal must surface, not be masked as an internal error")
	assert.Equal(t, 2, call, "the guard must run again inside the transaction")
	store.AssertNotCalled(t, "AddAssignments", mock.Anything, mock.Anything, mock.Anything)
}
