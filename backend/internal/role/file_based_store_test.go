// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package role

import (
	"context"
	"testing"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
	"github.com/thunder-id/thunderid/internal/system/log"

	"github.com/stretchr/testify/suite"
)

// RoleFileBasedStoreTestSuite contains tests for the file-based role store.
type RoleFileBasedStoreTestSuite struct {
	suite.Suite
	store *fileBasedStore
}

func TestRoleFileBasedStoreTestSuite(t *testing.T) {
	suite.Run(t, new(RoleFileBasedStoreTestSuite))
}

func (suite *RoleFileBasedStoreTestSuite) SetupTest() {
	genericStore := declarativeresource.NewGenericFileBasedStoreForTest(entity.KeyTypeRole)
	suite.store = &fileBasedStore{GenericFileBasedStore: genericStore, logger: log.GetLogger()}
}

func (suite *RoleFileBasedStoreTestSuite) seedRole(role RoleWithPermissionsAndAssignments) {
	err := suite.store.GenericFileBasedStore.Create(role.ID, &role)
	suite.Require().NoError(err)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleListCountAndList() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role2",
		Name: "Viewer",
		OUID: "ou1",
	})

	count, err := suite.store.GetRoleListCount(context.Background())

	suite.NoError(err)
	suite.Equal(2, count)

	roles, err := suite.store.GetRoleList(context.Background(), 10, 0)

	suite.NoError(err)
	suite.Len(roles, 2)
	roleIDs := map[string]bool{}
	for _, role := range roles {
		roleIDs[role.ID] = true
		suite.True(role.IsReadOnly, "a declarative role is read-only")
	}
	suite.True(roleIDs["role1"])
	suite.True(roleIDs["role2"])

	pagedRoles, err := suite.store.GetRoleList(context.Background(), 1, 1)

	suite.NoError(err)
	suite.Len(pagedRoles, 1)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleListOutsideProjects() {
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role1", Name: "Admin", OUID: "ou1"})
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role2", Name: "Viewer", OUID: "ou2"})
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role3", Name: "Shop Admin", OUID: "ou1",
		ProjectID: "proj1"})

	count, err := suite.store.GetRoleListCountOutsideProjects(context.Background())
	suite.NoError(err)
	suite.Equal(2, count)

	roles, err := suite.store.GetRoleListOutsideProjects(context.Background(), 10, 0)
	suite.NoError(err)
	suite.Len(roles, 2)
	for _, role := range roles {
		suite.NotEqual("role3", role.ID)
		suite.Empty(role.ProjectID)
		suite.True(role.IsReadOnly, "a declarative role is read-only")
	}

	paged, err := suite.store.GetRoleListOutsideProjects(context.Background(), 1, 1)
	suite.NoError(err)
	suite.Len(paged, 1)

	for _, page := range []struct{ limit, offset int }{{0, 0}, {-1, 0}, {10, 2}, {10, -1}} {
		roles, err = suite.store.GetRoleListOutsideProjects(context.Background(), page.limit, page.offset)
		suite.NoError(err)
		if page.offset < 0 {
			suite.Len(roles, 2)
		} else {
			suite.Empty(roles)
		}
	}
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleListCountByOUIDAndListByOUID() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role2",
		Name: "Viewer",
		OUID: "ou1",
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role3",
		Name: "OtherOUAdmin",
		OUID: "ou2",
	})

	count, err := suite.store.GetRoleListCountByOUID(context.Background(), "ou1")

	suite.NoError(err)
	suite.Equal(2, count)

	roles, err := suite.store.GetRoleListByOUID(context.Background(), "ou1", 10, 0)

	suite.NoError(err)
	suite.Len(roles, 2)
	roleIDs := map[string]bool{}
	for _, role := range roles {
		roleIDs[role.ID] = true
		suite.Equal("ou1", role.OUID)
		suite.True(role.IsReadOnly, "a declarative role is read-only")
	}
	suite.True(roleIDs["role1"])
	suite.True(roleIDs["role2"])

	pagedRoles, err := suite.store.GetRoleListByOUID(context.Background(), "ou1", 1, 1)

	suite.NoError(err)
	suite.Len(pagedRoles, 1)

	otherOUCount, err := suite.store.GetRoleListCountByOUID(context.Background(), "ou2")

	suite.NoError(err)
	suite.Equal(1, otherOUCount)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleListByOUID_NoMatches() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
	})

	roles, err := suite.store.GetRoleListByOUID(context.Background(), "nonexistent-ou", 10, 0)

	suite.NoError(err)
	suite.Empty(roles)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleAndExistence() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:          "role1",
		Name:        "Admin",
		OUID:        "ou1",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs1", Permissions: []string{"perm1"}}},
	})

	role, err := suite.store.GetRole(context.Background(), "role1")

	suite.NoError(err)
	suite.Equal("role1", role.ID)
	suite.Len(role.Permissions, 1)

	exists, err := suite.store.IsRoleExist(context.Background(), "role1")
	suite.NoError(err)
	suite.True(exists)

	exists, err = suite.store.IsRoleExist(context.Background(), "missing")
	suite.NoError(err)
	suite.False(exists)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleAssignmentsAndCount() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
		Assignments: []RoleAssignment{
			{ID: "user1", Type: assigneeTypeEntity},
			{ID: "group1", Type: AssigneeTypeGroup},
		},
	})

	count, err := suite.store.GetRoleAssignmentsCount(context.Background(), "role1", "")

	suite.NoError(err)
	suite.Equal(2, count)

	assignments, err := suite.store.GetRoleAssignments(context.Background(), "role1", "", 1, 1)

	suite.NoError(err)
	suite.Len(assignments, 1)
	suite.Equal("group1", assignments[0].ID)
}

func (suite *RoleFileBasedStoreTestSuite) TestCheckRoleNameExists() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role2",
		Name: "Admin",
		OUID: "ou2",
	})

	exists, err := suite.store.CheckRoleNameExists(context.Background(), "ou1", "Admin")

	suite.NoError(err)
	suite.True(exists)

	exists, err = suite.store.CheckRoleNameExists(context.Background(), "ou1", "Missing")

	suite.NoError(err)
	suite.False(exists)
}

func (suite *RoleFileBasedStoreTestSuite) TestCheckRoleNameExistsExcludingID() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role2",
		Name: "Admin",
		OUID: "ou1",
	})

	exists, err := suite.store.CheckRoleNameExistsExcludingID(context.Background(), "ou1", "Admin", "role1")

	suite.NoError(err)
	suite.True(exists)

	exists, err = suite.store.CheckRoleNameExistsExcludingID(context.Background(), "ou1", "Admin", "role2")

	suite.NoError(err)
	suite.True(exists)

	// Test case where the only matching role is the excluded ID (should return false)
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role3",
		Name: "Admin",
		OUID: "ou3",
	})

	exists, err = suite.store.CheckRoleNameExistsExcludingID(context.Background(), "ou3", "Admin", "role3")

	suite.NoError(err)
	suite.False(exists)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetAuthorizedPermissions() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
		Assignments: []RoleAssignment{
			{ID: "user1", Type: assigneeTypeEntity},
			{ID: "group1", Type: AssigneeTypeGroup},
		},
		Permissions: []ResourcePermissions{
			{ResourceServerID: "rs1", Permissions: []string{"perm1", "perm2"}},
		},
	})

	perms, err := suite.store.GetAuthorizedPermissionsByResourceServer(
		context.Background(),
		"user1",
		[]string{"group1"}, nil, "", "",

		[]string{"perm2", "perm3"})

	suite.NoError(err)
	suite.Equal([]string{"perm2"}, perms)
}

func (suite *RoleFileBasedStoreTestSuite) TestImmutability() {
	// Seed a role for testing
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "immutable-role",
		Name: "Test Role",
		OUID: "ou1",
	})

	// Test CreateRole returns error
	err := suite.store.CreateRole(context.Background(), "new-role", RoleCreationDetail{
		Name: "New Role",
		OUID: "ou1",
	})
	suite.Error(err)

	// Test UpdateRole returns error
	err = suite.store.UpdateRole(context.Background(), "immutable-role", RoleUpdateDetail{
		Description: "Updated description",
	})
	suite.Error(err)

	// Test DeleteRole returns error
	err = suite.store.DeleteRole(context.Background(), "immutable-role")
	suite.Error(err)

	// Test AddAssignments returns error
	err = suite.store.AddAssignments(context.Background(), "immutable-role", []RoleAssignment{
		{ID: "user1", Type: assigneeTypeEntity},
	})
	suite.Error(err)

	// Test RemoveAssignments returns error
	err = suite.store.RemoveAssignments(context.Background(), "immutable-role", []RoleAssignment{
		{ID: "user1", Type: assigneeTypeEntity},
	})
	suite.Error(err)
}

func (suite *RoleFileBasedStoreTestSuite) TestIsRoleDeclarative() {
	// Seed a role
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "declarative-role",
		Name: "Declarative Role",
		OUID: "ou1",
	})

	// Test IsRoleDeclarative returns true for seeded role
	isDeclarative, err := suite.store.IsRoleDeclarative(context.Background(), "declarative-role")
	suite.NoError(err)
	suite.True(isDeclarative)

	// Test IsRoleDeclarative returns false for nonexistent role
	isDeclarative, err = suite.store.IsRoleDeclarative(context.Background(), "nonexistent")
	suite.NoError(err)
	suite.False(isDeclarative)
}

// TestCreate_ImplementsStorer tests the Create method from the declarativeresource.Storer interface
func (suite *RoleFileBasedStoreTestSuite) TestCreate_ImplementsStorer() {
	role := &RoleWithPermissionsAndAssignments{
		ID:          "test-role-create",
		Name:        "Test Role Create",
		Description: "Test create implementation",
		OUID:        "ou1",
	}

	err := suite.store.Create("test-role-create", role)
	suite.NoError(err)

	// Verify the role was created
	retrievedRole, err := suite.store.GetRole(context.Background(), "test-role-create")
	suite.NoError(err)
	suite.Equal("test-role-create", retrievedRole.ID)
	suite.Equal("Test Role Create", retrievedRole.Name)
}

// TestCreate_InvalidData tests Create with invalid data type
func (suite *RoleFileBasedStoreTestSuite) TestCreate_InvalidData() {
	err := suite.store.Create("invalid-role", "invalid string data")
	suite.Error(err)
	suite.Equal("role data corrupted", err.Error())
}

// TestCreate_SetsIDFromParameter tests Create sets ID from parameter if not in data
func (suite *RoleFileBasedStoreTestSuite) TestCreate_SetsIDFromParameter() {
	role := &RoleWithPermissionsAndAssignments{
		Name: "Role with ID from param",
		OUID: "ou1",
		// ID is empty, should be set from parameter
	}

	err := suite.store.Create("param-role-id", role)
	suite.NoError(err)

	// Verify the role ID was set from parameter
	retrievedRole, err := suite.store.GetRole(context.Background(), "param-role-id")
	suite.NoError(err)
	suite.Equal("param-role-id", retrievedRole.ID)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetEntityRoleIDs_DeclaredAssignments() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "r1", Name: "R1", OUID: "ou1",
		Assignments: []RoleAssignment{
			{ID: "user-x", Type: assigneeTypeEntity},
			{ID: "group-y", Type: AssigneeTypeGroup, OUID: "ou2"},
		},
	})

	cases := []struct {
		name     string
		entityID string
		groupIDs []string
		ouID     string
		expected []string
	}{
		{"direct and group assignment deduplicated", "user-x", []string{"group-y"}, "", []string{"r1"}},
		{"unassigned subject", "user-z", []string{"group-z"}, "", []string{}},
		{"group assignment", "", []string{"group-y"}, "ou2", []string{"r1"}},
		{"owner unit fallback", "user-x", nil, "ou1", []string{"r1"}},
		{"other unit excluded", "user-x", nil, "ou2", []string{}},
		{"group in other unit excluded", "", []string{"group-y"}, "ou1", []string{}},
		{"empty subject", "", nil, "", []string{}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), tc.entityID, tc.groupIDs, tc.ouID)
			suite.NoError(err)
			suite.ElementsMatch(tc.expected, roleIDs)
		})
	}
}

// A subject's declared assignments are made in the role's own organization unit when an assignment names none, and
// the permissions are reported under the unit each assignment is made in.
func (suite *RoleFileBasedStoreTestSuite) TestAssignmentOUIDsAndPermissionsByOU() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "r1", Name: "R1", OUID: "ou1",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs-1", Permissions: []string{"read"}}},
		Assignments: []RoleAssignment{
			{ID: "user-x", Type: assigneeTypeEntity},
			{ID: "group-y", Type: AssigneeTypeGroup, OUID: "ou2"},
		},
	})

	ouIDs, err := suite.store.GetEntityRoleAssignmentOUIDs(context.Background(), "user-x", []string{"group-y"})
	suite.Require().NoError(err)
	suite.Equal(map[string][]string{"r1": {"ou1", "ou2"}}, ouIDs)

	ouIDs, err = suite.store.GetEntityRoleAssignmentOUIDs(context.Background(), "user-z", nil)
	suite.Require().NoError(err)
	suite.Empty(ouIDs)

	byOU, err := suite.store.GetAllPermissionsForAssignees(context.Background(), "user-x", nil)
	suite.Require().NoError(err)
	suite.Equal(map[string][]ResourcePermissions{
		"ou1": {{ResourceServerID: "rs-1", Permissions: []string{"read"}}},
	}, byOU, "user-x's assignment is made in ou1")
}

// Declared assignments can't be removed, so the file store reports none as direct.
func (suite *RoleFileBasedStoreTestSuite) TestGetDirectEntityRoleIDs_IgnoresDeclaredAssignments() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "r1", Name: "R1", OUID: "ou1",
		Assignments: []RoleAssignment{{ID: "user-x", Type: assigneeTypeEntity}},
	})
	suite.Equal([]string{"r1"}, suite.mustEntityRoleIDs("user-x", "ou1"))

	roleIDs, err := suite.store.GetDirectEntityRoleIDs(context.Background(), "user-x", "ou1")

	suite.NoError(err)
	suite.Empty(roleIDs)
}

func (suite *RoleFileBasedStoreTestSuite) mustEntityRoleIDs(entityID, ouID string) []string {
	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), entityID, nil, ouID)
	suite.Require().NoError(err)
	return roleIDs
}

func (suite *RoleFileBasedStoreTestSuite) TestGetEntityRoleIDs_MalformedRole() {
	suite.Require().NoError(suite.store.GenericFileBasedStore.Create("broken-role", "not a role"))
	roleIDs, err := suite.store.GetEntityRoleIDs(context.Background(), "user1", nil, "")
	suite.Error(err)
	suite.Nil(roleIDs)
}

// A malformed declarative role must fail the enumeration rather than being skipped. This method
// feeds the grant checks, where an omitted role understates what is conferred.
func (suite *RoleFileBasedStoreTestSuite) TestGetAllPermissionsForAssignees_MalformedRoleFailsClosed() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "good-role",
		Name: "Good",
		OUID: "ou1",
		Permissions: []ResourcePermissions{
			{ResourceServerID: "rs1", Permissions: []string{"system:user"}},
		},
		Assignments: []RoleAssignment{{ID: "user1", Type: assigneeTypeEntity}},
	})
	// Bypass the typed Create so a malformed entry lands in the store.
	suite.Require().NoError(suite.store.GenericFileBasedStore.Create("broken-role", "not a role"))

	result, err := suite.store.GetAllPermissionsForAssignees(context.Background(), "user1", nil)

	suite.Error(err, "a malformed declarative role must not be silently skipped")
	suite.Nil(result)
}

// The happy path must still enumerate permissions when every entry parses.
func (suite *RoleFileBasedStoreTestSuite) TestGetAllPermissionsForAssignees_EnumeratesWhenAllEntriesParse() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "ok-role",
		Name: "Ok",
		OUID: "ou1",
		Permissions: []ResourcePermissions{
			{ResourceServerID: "rs1", Permissions: []string{"system:user"}},
		},
		Assignments: []RoleAssignment{{ID: "user2", Type: assigneeTypeEntity}},
	})

	result, err := suite.store.GetAllPermissionsForAssignees(context.Background(), "user2", nil)

	suite.NoError(err)
	suite.Len(result["ou1"], 1)
	suite.Equal([]string{"system:user"}, result["ou1"][0].Permissions)
}

// Declarative role permissions are immutable, so the cascade hooks report nothing and remove
// nothing rather than attempting to mutate the file store.
func (suite *RoleFileBasedStoreTestSuite) TestCascadeHooksAreNoOps() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "declarative-role",
		Name: "Declarative",
		OUID: "ou1",
		Permissions: []ResourcePermissions{
			{ResourceServerID: "rs1", Permissions: []string{"system:user"}},
		},
	})

	referenced, err := suite.store.GetReferencedPermissions(context.Background())
	suite.NoError(err)
	suite.Empty(referenced)

	deleted, err := suite.store.DeleteRolePermission(context.Background(), "rs1", "system:user")
	suite.NoError(err)
	suite.Equal(int64(0), deleted)
}

// A declared assignment is made in the role's owner, and no other organization unit holds one.
func (suite *RoleFileBasedStoreTestSuite) TestDeclaredAssignmentsAreMadeInTheOwner() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role1", Name: "Auditor", OUID: "ou1",
		Assignments: []RoleAssignment{{ID: "user1", Type: assigneeTypeEntity}, {ID: "grp1", Type: AssigneeTypeGroup}},
	})
	ctx := context.Background()

	for _, ouID := range []string{"", "ou1"} {
		assignments, err := suite.store.GetRoleAssignments(ctx, "role1", ouID, 10, 0)
		suite.Require().NoError(err)
		suite.Equal([]RoleAssignment{
			{ID: "user1", Type: assigneeTypeEntity, OUID: "ou1"},
			{ID: "grp1", Type: AssigneeTypeGroup, OUID: "ou1"},
		}, assignments)

		count, err := suite.store.GetRoleAssignmentsCountByType(ctx, "role1", ouID, string(AssigneeTypeGroup))
		suite.Require().NoError(err)
		suite.Equal(1, count)
	}

	assignments, err := suite.store.GetRoleAssignments(ctx, "role1", "ou-child", 10, 0)
	suite.Require().NoError(err)
	suite.Empty(assignments)
	count, err := suite.store.GetRoleAssignmentsCount(ctx, "role1", "ou-child")
	suite.Require().NoError(err)
	suite.Zero(count)

	removed, err := suite.store.DeleteAssignmentsInOU(ctx, "role1", "ou-child")
	suite.NoError(err)
	suite.Empty(removed)
	_, err = suite.store.DeleteAssignmentsByRoleID(ctx, "role1")
	suite.Error(err)
}

// Resource files declare no mandated assignments.
func (suite *RoleFileBasedStoreTestSuite) TestListMandatedAssignmentsForRoleIsEmpty() {
	got, err := suite.store.ListMandatedAssignmentsForRole(context.Background(), "role1", "")

	suite.Require().NoError(err)
	suite.Empty(got)
}

// Resource files declare no mandated roles.
func (suite *RoleFileBasedStoreTestSuite) TestListMandatedRoleUnitsIsEmpty() {
	got, err := suite.store.ListMandatedRoleUnits(context.Background())

	suite.Require().NoError(err)
	suite.Empty(got)
}

func (suite *RoleFileBasedStoreTestSuite) TestHasAssigneeAssignments() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role1", Name: "Auditor", OUID: "ou1",
		Assignments: []RoleAssignment{
			{ID: "grp1", Type: AssigneeTypeGroup},
			{ID: "user1", Type: assigneeTypeEntity, OUID: "ou2"},
		},
	})
	ctx := context.Background()

	found, err := suite.store.HasAssigneeAssignments(ctx, string(AssigneeTypeGroup), "grp1")
	suite.Require().NoError(err)
	suite.True(found)

	found, err = suite.store.HasAssigneeAssignments(ctx, string(AssigneeTypeGroup), "grp2")
	suite.Require().NoError(err)
	suite.False(found)

	found, err = suite.store.HasAssigneeAssignments(ctx, string(AssigneeTypeGroup), "user1")
	suite.Require().NoError(err)
	suite.False(found, "an assignment of another assignee type does not count")
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRolesByIDs() {
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role1", Name: "Auditor", OUID: "ou1"})

	roles, err := suite.store.GetRolesByIDs(context.Background(), []string{"role1", "missing"})

	suite.Require().NoError(err)
	suite.Equal([]Role{{ID: "role1", Name: "Auditor", OUID: "ou1"}}, roles)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRolesByPermission() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role1", Name: "Order Viewer", OUID: "ou1",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs1", Permissions: []string{"orders:read"}}},
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role2", Name: "Order Admin", OUID: "ou1",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs1", Permissions: []string{"orders:delete"}}},
	})

	roles, err := suite.store.GetRolesByPermission(context.Background(), "rs1", "orders:read")

	suite.NoError(err)
	suite.Equal([]Role{{ID: "role1", Name: "Order Viewer", OUID: "ou1", IsReadOnly: true}}, roles,
		"a declared role is read-only")
}

// A declared role is immutable, so it keeps the permissions.
func (suite *RoleFileBasedStoreTestSuite) TestDeleteResourceServerPermissionsInOU_KeepsDeclaredRoles() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role1", Name: "Order Viewer", OUID: "ou1",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs1", Permissions: []string{"orders:read"}}},
	})

	removed, err := suite.store.DeleteResourceServerPermissionsInOU(context.Background(), "rs1", "ou1")

	suite.NoError(err)
	suite.Zero(removed)
	used, err := suite.store.IsResourceServerUsedInOU(context.Background(), "rs1", "ou1")
	suite.NoError(err)
	suite.True(used)
}

func (suite *RoleFileBasedStoreTestSuite) TestIsResourceServerUsedInOU() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role1", Name: "Order Viewer", OUID: "ou1",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs1", Permissions: []string{"orders:read"}}},
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "role2", Name: "Empty", OUID: "ou2",
		Permissions: []ResourcePermissions{{ResourceServerID: "rs1", Permissions: []string{}}},
	})

	for _, tc := range []struct {
		name, resourceServerID, ouID string
		want                         bool
	}{
		{name: "a role of the unit holds one", resourceServerID: "rs1", ouID: "ou1", want: true},
		{name: "another server", resourceServerID: "rs2", ouID: "ou1"},
		{name: "a role naming the server with no permission", resourceServerID: "rs1", ouID: "ou2"},
		{name: "a unit with no role", resourceServerID: "rs1", ouID: "ou3"},
	} {
		suite.Run(tc.name, func() {
			used, err := suite.store.IsResourceServerUsedInOU(context.Background(), tc.resourceServerID, tc.ouID)

			suite.NoError(err)
			suite.Equal(tc.want, used)
		})
	}
}

func (suite *RoleFileBasedStoreTestSuite) TestGetRoleListByProject() {
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role1", Name: "Shop Admin", OUID: "ou1", ProjectID: "proj1"})
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role2", Name: "Shop Viewer", OUID: "ou2", ProjectID: "proj1"})
	suite.seedRole(RoleWithPermissionsAndAssignments{ID: "role3", Name: "Org Admin", OUID: "ou1"})
	ctx := context.Background()

	count, err := suite.store.GetRoleListCountByProject(ctx, "proj1", "")
	suite.NoError(err)
	suite.Equal(2, count)

	roles, err := suite.store.GetRoleListByProject(ctx, "proj1", "", 10, 0)
	suite.NoError(err)
	suite.Len(roles, 2)
	for _, role := range roles {
		suite.Equal("proj1", role.ProjectID)
	}

	roles, err = suite.store.GetRoleListByProject(ctx, "proj1", "ou2", 10, 0)
	suite.NoError(err)
	suite.Require().Len(roles, 1)
	suite.Equal("role2", roles[0].ID)

	roles, err = suite.store.GetRoleListByProject(ctx, "proj1", "", 1, 1)
	suite.NoError(err)
	suite.Len(roles, 1)

	roles, err = suite.store.GetRoleListByProject(ctx, "proj1", "", 10, 5)
	suite.NoError(err)
	suite.Empty(roles)

	role, err := suite.store.GetRole(ctx, "role1")
	suite.NoError(err)
	suite.Equal("proj1", role.ProjectID)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetDirectAssignments() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID:   "role1",
		Name: "Admin",
		OUID: "ou1",
		Assignments: []RoleAssignment{
			{ID: "user1", Type: assigneeTypeEntity},
			{ID: "group1", Type: AssigneeTypeGroup},
			{ID: "user2", Type: assigneeTypeEntity, OUID: "ou2"},
		},
	})

	assignments, err := suite.store.GetDirectAssignments(context.Background(), "role1", "ou1",
		[]string{"user1", "user2", "user3"})

	suite.NoError(err)
	suite.Equal([]RoleAssignment{{ID: "user1", Type: assigneeTypeEntity, OUID: "ou1"}}, assignments)

	assignments, err = suite.store.GetDirectAssignments(context.Background(), "missing", "ou1", []string{"user1"})

	suite.NoError(err)
	suite.Empty(assignments)
}

func (suite *RoleFileBasedStoreTestSuite) TestGetHeldPermissionsByResourceServer_DeclaredAndMappedRoles() {
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "assigned-role", OUID: "ou-1",
		Assignments: []RoleAssignment{
			{ID: "user-1", Type: assigneeTypeEntity, OUID: "ou-1"},
			{ID: "group-1", Type: AssigneeTypeGroup, OUID: "ou-2"},
		},
		Permissions: []ResourcePermissions{
			{ResourceServerID: "booking-api", Permissions: []string{"reservations:view", "reservations:view"}},
			{ResourceServerID: "other-api", Permissions: []string{"other:read"}},
		},
	})
	suite.seedRole(RoleWithPermissionsAndAssignments{
		ID: "mapped-role", OUID: "ou-1",
		Permissions: []ResourcePermissions{
			{ResourceServerID: "booking-api", Permissions: []string{"reservations:create"}},
		},
	})
	tests := []struct {
		name          string
		entityID      string
		groups, roles []string
		ouID          string
		expected      []string
	}{
		{name: "Direct", entityID: "user-1", ouID: "ou-1", expected: []string{"reservations:view"}},
		{name: "Group", groups: []string{"group-1"}, ouID: "ou-2", expected: []string{"reservations:view"}},
		{name: "WrongOU", entityID: "user-1", ouID: "ou-2", expected: []string{}},
		{name: "MappedWithoutAssignments", roles: []string{"mapped-role"}, ouID: "ou-2",
			expected: []string{"reservations:create"}},
		{name: "Combined", entityID: "user-1", groups: []string{"group-1"}, roles: []string{"mapped-role"},
			expected: []string{"reservations:create", "reservations:view"}},
		{name: "NoSubject", expected: []string{}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			permissions, err := suite.store.GetHeldPermissionsByResourceServer(
				context.Background(), tc.entityID, tc.groups, tc.roles, tc.ouID, "booking-api")
			suite.NoError(err)
			if len(tc.expected) == 0 {
				suite.Empty(permissions)
			} else {
				suite.Equal(tc.expected, permissions)
			}
		})
	}
}
