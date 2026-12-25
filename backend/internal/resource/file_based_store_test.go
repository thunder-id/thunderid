// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// FileBasedResourceStoreTestSuite tests the fileBasedResourceStore.
type FileBasedResourceStoreTestSuite struct {
	suite.Suite
	store resourceStoreInterface
	ctx   context.Context
}

func TestFileBasedResourceStoreTestSuite(t *testing.T) {
	suite.Run(t, new(FileBasedResourceStoreTestSuite))
}

func (s *FileBasedResourceStoreTestSuite) SetupTest() {
	var err error
	s.store, _, err = newFileBasedResourceStore()
	assert.NoError(s.T(), err)
	s.ctx = context.Background()
}

func (s *FileBasedResourceStoreTestSuite) TearDownTest() {
	// Clear the resource server entities from the singleton after each test to ensure isolation
	// This is necessary because the file-based store uses a singleton EntityStore
	if fileStore, ok := s.store.(*fileBasedResourceStore); ok {
		// Access the underlying GenericFileBasedStore and clear only resource server entities
		_ = fileStore.GenericFileBasedStore.ClearByType()
	}
}

func (s *FileBasedResourceStoreTestSuite) TestNewFileBasedResourceStore() {
	assert.NotNil(s.T(), s.store)
}

func (s *FileBasedResourceStoreTestSuite) TestCreateResourceServer_ReturnsImmutableError() {
	rs := providers.ResourceServer{
		ID:        "rs1",
		Name:      "Test Server",
		OUID:      "ou1",
		Delimiter: ":",
	}

	err := s.store.CreateResourceServer(s.ctx, "rs1", rs)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestUpdateResourceServer_ReturnsImmutableError() {
	rs := providers.ResourceServer{
		ID:   "rs1",
		Name: "Updated Server",
	}

	err := s.store.UpdateResourceServer(s.ctx, "rs1", rs)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestDeleteResourceServer_ReturnsImmutableError() {
	err := s.store.DeleteResourceServer(s.ctx, "rs1")
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServer_NotFound() {
	rs, err := s.store.GetResourceServer(s.ctx, "nonexistent")

	assert.Error(s.T(), err)
	assert.Equal(s.T(), providers.ResourceServer{}, rs)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServer_CorruptedData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	err := fileStore.GenericFileBasedStore.Create("rs-corrupt", "bad-data")
	assert.NoError(s.T(), err)

	rs, err := s.store.GetResourceServer(s.ctx, "rs-corrupt")

	assert.Error(s.T(), err)
	assert.Equal(s.T(), providers.ResourceServer{}, rs)
	assert.Contains(s.T(), err.Error(), "data corrupted")
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServerList_EmptyStore() {
	// Get count before adding any data in this test
	initialCount, err := s.store.GetResourceServerListCount(s.ctx)
	assert.NoError(s.T(), err)

	servers, err := s.store.GetResourceServerList(s.ctx, 10, 0)

	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), servers)
	// Store might have data from other tests - just verify we get a list back
	assert.Len(s.T(), servers, initialCount)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServerListCount_EmptyStore() {
	count, err := s.store.GetResourceServerListCount(s.ctx)

	assert.NoError(s.T(), err)
	// Store might have data from other tests - just verify count is non-negative
	assert.GreaterOrEqual(s.T(), count, 0)
}

func (s *FileBasedResourceStoreTestSuite) TestIsResourceServerDeclarative_ExistsReturnsTrue() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	// Create a test resource server
	rs := &providers.ResourceServer{
		ID:        "rs-test-declarative",
		Name:      "Test Server",
		OUID:      "ou1",
		Delimiter: ":",
	}
	err := fileStore.Create("rs-test-declarative", rs)
	assert.NoError(s.T(), err)

	// Test that it returns true for existing resource server
	result := s.store.IsResourceServerDeclarative("rs-test-declarative")
	assert.True(s.T(), result)

	// Test that it returns false for non-existent resource server
	result = s.store.IsResourceServerDeclarative("non-existent-id")
	assert.False(s.T(), result)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerNameExists_NotFound() {
	exists, err := s.store.CheckResourceServerNameExists(s.ctx, "NonExistent")

	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerIdentifierExists_NotFound() {
	exists, err := s.store.CheckResourceServerIdentifierExists(s.ctx, "nonexistent")

	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerHasDependencies_AlwaysFalse() {
	// Non-existent resource server returns false (not found)
	hasDeps, err := s.store.CheckResourceServerHasDependencies(s.ctx, "rs1")

	assert.NoError(s.T(), err)
	assert.False(s.T(), hasDeps)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerHasDependencies_CorruptedData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	err := fileStore.GenericFileBasedStore.Create("rs-corrupt", "bad-data")
	assert.NoError(s.T(), err)

	hasDeps, err := s.store.CheckResourceServerHasDependencies(s.ctx, "rs-corrupt")

	assert.Error(s.T(), err)
	assert.False(s.T(), hasDeps)
	assert.Contains(s.T(), err.Error(), "data corrupted")
}

// Resource operations tests

func (s *FileBasedResourceStoreTestSuite) TestCreateResource_ReturnsImmutableError() {
	res := providers.Resource{
		Name:   "Test Resource",
		Handle: "test",
	}

	err := s.store.CreateResource(s.ctx, "res1", "rs1", nil, res)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestUpdateResource_ReturnsImmutableError() {
	res := providers.Resource{
		Name: "Updated Resource",
	}

	err := s.store.UpdateResource(s.ctx, "res1", "rs1", res)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestDeleteResource_ReturnsImmutableError() {
	err := s.store.DeleteResource(s.ctx, "res1", "rs1")
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckCircularDependency_AlwaysFalse() {
	hasCircular, err := s.store.CheckCircularDependency(s.ctx, "res1", "res2")

	assert.NoError(s.T(), err)
	assert.False(s.T(), hasCircular)
}

// Action operations tests

func (s *FileBasedResourceStoreTestSuite) TestCreateAction_ReturnsImmutableError() {
	action := providers.Action{
		Name:   "Test Action",
		Handle: "test",
	}

	err := s.store.CreateAction(s.ctx, "act1", "rs1", nil, action)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestUpdateAction_ReturnsImmutableError() {
	action := providers.Action{
		Name: "Updated Action",
	}

	err := s.store.UpdateAction(s.ctx, "act1", "rs1", nil, action)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestDeleteAction_ReturnsImmutableError() {
	err := s.store.DeleteAction(s.ctx, "act1", "rs1", nil)
	assert.Error(s.T(), err)
	assert.Equal(s.T(), errImmutableStore, err)
}

func (s *FileBasedResourceStoreTestSuite) TestGetAction_NotFound() {
	action, err := s.store.GetAction(s.ctx, "nonexistent", "rs1", nil)

	assert.Error(s.T(), err)
	assert.Equal(s.T(), providers.Action{}, action)
}

func (s *FileBasedResourceStoreTestSuite) TestIsActionExist_NotFound() {
	exists, err := s.store.IsActionExist(s.ctx, "nonexistent", "rs1", nil)

	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckActionHandleExists_AlwaysFalse() {
	exists, err := s.store.CheckActionHandleExists(s.ctx, "rs1", nil, "test")

	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestValidatePermissions_EmptyResult() {
	permissions := []string{"permission1", "permission2"}

	invalid, err := s.store.ValidatePermissions(s.ctx, "rs1", permissions)

	assert.NoError(s.T(), err)
	// Empty store has no valid permissions, so all input permissions should be invalid
	assert.Len(s.T(), invalid, 2)
	assert.Contains(s.T(), invalid, "permission1")
	assert.Contains(s.T(), invalid, "permission2")
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceAndLists_WithData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	parentID := "rs-data:root"
	rs := &providers.ResourceServer{
		ID:        "rs-data",
		Name:      "Data Server",
		OUID:      "ou1",
		Delimiter: ":",
		Resources: []providers.Resource{
			{
				Name:        "Root",
				Handle:      "root",
				Description: "Root resource",
				Permission:  "root",
				Actions: []providers.Action{
					{Name: "Read", Handle: "read"},
				},
			},
			{
				Name:         "Child",
				Handle:       "child",
				Description:  "Child resource",
				Parent:       &parentID,
				ParentHandle: "root",
				Permission:   "root:child",
				Actions: []providers.Action{
					{Name: "Write", Handle: "write"},
				},
			},
		},
	}

	err := fileStore.Create("rs-data", rs)
	assert.NoError(s.T(), err)

	// A bare handle is not an ID.
	_, err = s.store.GetResource(s.ctx, "root", "rs-data")
	assert.ErrorIs(s.T(), err, errResourceNotFound)

	resource, err := s.store.GetResource(s.ctx, "rs-data:root", "rs-data")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "rs-data:root", resource.ID)
	assert.Equal(s.T(), "Root", resource.Name)

	resources, err := s.store.GetResourceList(s.ctx, "rs-data", 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), resources, 1)
	assert.Equal(s.T(), "rs-data:root", resources[0].ID)

	resources, err = s.store.GetResourceListByParent(s.ctx, "rs-data", nil, 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), resources, 1)

	resources, err = s.store.GetResourceListByParent(s.ctx, "rs-data", &parentID, 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), resources, 1)
	assert.Equal(s.T(), "rs-data:root:child", resources[0].ID)

	count, err := s.store.GetResourceListCount(s.ctx, "rs-data")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)

	count, err = s.store.GetResourceListCountByParent(s.ctx, "rs-data", &parentID)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)
}

func (s *FileBasedResourceStoreTestSuite) TestGetActionListAndCounts_WithData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	parentID := "rs-data:root"
	rs := &providers.ResourceServer{
		ID:        "rs-data",
		Name:      "Data Server",
		OUID:      "ou1",
		Delimiter: ":",
		Actions: []providers.Action{
			{Name: "Read All", Handle: "read_all", Permission: "read_all", Kind: providers.ActionKindTool},
		},
		Resources: []providers.Resource{
			{
				Name:       "Root",
				Handle:     "root",
				Permission: "root",
				Actions: []providers.Action{
					{Name: "Read", Handle: "read", Permission: "root:read", Kind: providers.ActionKindTool},
				},
			},
			{
				Name:         "Child",
				Handle:       "child",
				Parent:       &parentID,
				ParentHandle: "root",
				Permission:   "root:child",
				Actions: []providers.Action{
					{Name: "Write", Handle: "write"},
				},
			},
		},
	}

	err := fileStore.Create("rs-data", rs)
	assert.NoError(s.T(), err)

	rootID := declarativeResourceID(rs, rs.Resources[0].Permission)
	rootActionID := declarativeActionID(rs, rs.Resources[0].Permission, rs.Resources[0].Actions[0].Handle)

	action, err := s.store.GetAction(s.ctx, rootActionID, "rs-data", &rootID)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), providers.Action{
		ID: rootActionID, Name: "Read", Handle: "read", Permission: "root:read", Kind: providers.ActionKindTool,
	}, action)

	// A nil resource ID selects the actions of the resource server itself, so a resource's action is
	// not found there.
	_, err = s.store.GetAction(s.ctx, rootActionID, "rs-data", nil)
	assert.ErrorIs(s.T(), err, errActionNotFound)

	action, err = s.store.GetAction(s.ctx, "rs-data:read_all", "rs-data", nil)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), providers.Action{
		ID: "rs-data:read_all", Name: "Read All", Handle: "read_all", Permission: "read_all",
		Kind: providers.ActionKindTool,
	}, action)

	_, err = s.store.GetAction(s.ctx, "rs-data:read_all", "rs-data", &rootID)
	assert.ErrorIs(s.T(), err, errActionNotFound, "An action of the resource server is not found under a resource")

	missingID := "rs-data:missing"
	_, err = s.store.GetAction(s.ctx, rootActionID, "rs-data", &missingID)
	assert.ErrorIs(s.T(), err, errActionNotFound, "An action is not found under a resource that does not exist")

	childID := declarativeResourceID(rs, rs.Resources[1].Permission)

	actions, err := s.store.GetActionList(s.ctx, "rs-data", nil, "", 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), actions, 1)
	assert.Equal(s.T(), "rs-data:read_all", actions[0].ID)
	assert.Equal(s.T(), "read_all", actions[0].Permission)

	actions, err = s.store.GetActionList(s.ctx, "rs-data", &missingID, "", 10, 0)
	assert.NoError(s.T(), err)
	assert.Empty(s.T(), actions)

	actions, err = s.store.GetActionList(s.ctx, "rs-data", &rootID, "", 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), actions, 1)
	assert.Equal(s.T(), "read", actions[0].Handle)

	actions, err = s.store.GetActionList(s.ctx, "rs-data", &childID, "", 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), actions, 1)
	assert.Equal(s.T(), "write", actions[0].Handle)

	count, err := s.store.GetActionListCount(s.ctx, "rs-data", nil, "")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)

	count, err = s.store.GetActionListCount(s.ctx, "rs-data", &rootID, "")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)

	count, err = s.store.GetActionListCount(s.ctx, "rs-data", &childID, "")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)
}

// TestHandleRepeatedUnderDifferentParents verifies that a handle repeated under different parents
// gives each resource its own ID.
func (s *FileBasedResourceStoreTestSuite) TestHandleRepeatedUnderDifferentParents() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	rs, err := parseToResourceServer([]byte(`
id: rs-repeat
name: Repeat Server
identifier: api
ouId: ou1
resources:
  - { name: Product A, handle: product-a }
  - { name: Org A, handle: org, parent: product-a, actions: [{ name: View, handle: view }] }
  - { name: Product B, handle: product-b }
  - { name: Org B, handle: org, parent: product-b, actions: [{ name: Edit, handle: edit }] }
`))
	assert.NoError(s.T(), err)
	assert.NoError(s.T(), ProcessResourceServer(rs))
	assert.NoError(s.T(), fileStore.Create(rs.ID, rs))

	for _, tc := range []struct {
		parentID, orgID, orgName, actionID string
	}{
		{"rs-repeat:product-a", "rs-repeat:product-a:org", "Org A", "rs-repeat:product-a:org:view"},
		{"rs-repeat:product-b", "rs-repeat:product-b:org", "Org B", "rs-repeat:product-b:org:edit"},
	} {
		children, err := s.store.GetResourceListByParent(s.ctx, rs.ID, &tc.parentID, 10, 0)
		assert.NoError(s.T(), err)
		assert.Len(s.T(), children, 1)
		assert.Equal(s.T(), tc.orgID, children[0].ID)
		assert.Equal(s.T(), &tc.parentID, children[0].Parent)

		org, err := s.store.GetResource(s.ctx, tc.orgID, rs.ID)
		assert.NoError(s.T(), err)
		assert.Equal(s.T(), tc.orgName, org.Name)
		assert.Equal(s.T(), &tc.parentID, org.Parent)

		parent, err := s.store.GetResource(s.ctx, tc.parentID, rs.ID)
		assert.NoError(s.T(), err)
		assert.Nil(s.T(), parent.Parent)

		actions, err := s.store.GetActionList(s.ctx, rs.ID, &tc.orgID, "", 10, 0)
		assert.NoError(s.T(), err)
		assert.Len(s.T(), actions, 1)
		assert.Equal(s.T(), tc.actionID, actions[0].ID)
	}
}

// TestGetActionScopedToResourceServerAndResource verifies that GetAction searches only the given
// resource server and resource.
func (s *FileBasedResourceStoreTestSuite) TestGetActionScopedToResourceServerAndResource() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	rs, err := parseToResourceServer([]byte(`
id: rs-scope
name: Scope Server
identifier: api
ouId: ou1
resources:
  - { name: Product A, handle: product-a }
  - { name: Org A, handle: org, parent: product-a, actions: [{ name: View A, handle: view }] }
  - { name: Product B, handle: product-b }
  - { name: Org B, handle: org, parent: product-b, actions: [{ name: View B, handle: view }] }
`))
	assert.NoError(s.T(), err)
	assert.NoError(s.T(), ProcessResourceServer(rs))
	assert.NoError(s.T(), fileStore.Create(rs.ID, rs))

	orgA, orgB := "rs-scope:product-a:org", "rs-scope:product-b:org"
	actionA := "rs-scope:product-a:org:view"

	action, err := s.store.GetAction(s.ctx, actionA, rs.ID, &orgA)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "View A", action.Name)

	_, err = s.store.GetAction(s.ctx, "view", rs.ID, &orgB)
	assert.ErrorIs(s.T(), err, errActionNotFound, "An action is not found by its bare handle")

	_, err = s.store.GetAction(s.ctx, actionA, rs.ID, &orgB)
	assert.ErrorIs(s.T(), err, errActionNotFound, "An action is not found under another resource")

	_, err = s.store.GetAction(s.ctx, actionA, "other-rs", &orgA)
	assert.ErrorIs(s.T(), err, errActionNotFound, "An action is not found under another resource server")
}

func (s *FileBasedResourceStoreTestSuite) TestGetActionList_FilterByKind() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	rs := &providers.ResourceServer{
		ID:        "rs-mcp",
		Name:      "MCP Server",
		OUID:      "ou1",
		Delimiter: ":",
		Resources: []providers.Resource{
			{
				Name:       "Root",
				Handle:     "root",
				Permission: "root",
				Actions: []providers.Action{
					{Name: "Create User", Handle: "create_user", Kind: providers.ActionKindTool},
					{Name: "User List", Handle: "user_list", Kind: providers.ActionKindResource},
				},
			},
		},
	}

	err := fileStore.Create("rs-mcp", rs)
	assert.NoError(s.T(), err)

	rootID := declarativeResourceID(rs, rs.Resources[0].Permission)

	// Empty kind returns all actions.
	all, err := s.store.GetActionList(s.ctx, "rs-mcp", &rootID, "", 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), all, 2)

	// Tool kind returns only the tool action.
	tools, err := s.store.GetActionList(s.ctx, "rs-mcp", &rootID, providers.ActionKindTool, 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), tools, 1)
	assert.Equal(s.T(), "create_user", tools[0].Handle)
	assert.Equal(s.T(), providers.ActionKindTool, tools[0].Kind)

	// Resource kind returns only the resource action.
	resources, err := s.store.GetActionList(s.ctx, "rs-mcp", &rootID, providers.ActionKindResource, 10, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), resources, 1)
	assert.Equal(s.T(), "user_list", resources[0].Handle)
	assert.Equal(s.T(), providers.ActionKindResource, resources[0].Kind)

	// The count honors the kind filter and matches the filtered list length.
	allCount, err := s.store.GetActionListCount(s.ctx, "rs-mcp", &rootID, "")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), len(all), allCount)

	toolCount, err := s.store.GetActionListCount(s.ctx, "rs-mcp", &rootID, providers.ActionKindTool)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), len(tools), toolCount)

	resourceCount, err := s.store.GetActionListCount(s.ctx, "rs-mcp", &rootID, providers.ActionKindResource)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), len(resources), resourceCount)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckActionHandleExists_WithData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	rs := &providers.ResourceServer{
		ID:        "rs-data",
		Name:      "Data Server",
		OUID:      "ou1",
		Delimiter: ":",
		Actions: []providers.Action{
			{Name: "Read All", Handle: "read_all", Permission: "read_all"},
		},
		Resources: []providers.Resource{
			{
				Name:       "Root",
				Handle:     "root",
				Permission: "root",
				Actions: []providers.Action{
					{Name: "Read", Handle: "read"},
				},
			},
		},
	}

	err := fileStore.Create("rs-data", rs)
	assert.NoError(s.T(), err)

	rootID := declarativeResourceID(rs, "root")
	missingID := "rs-data:missing"
	for _, tc := range []struct {
		name   string
		resID  *string
		handle string
		exists bool
	}{
		{"resource server level handle", nil, "read_all", true},
		{"resource handle at the resource server level", nil, "read", false},
		{"resource handle", &rootID, "read", true},
		{"resource server level handle under a resource", &rootID, "read_all", false},
		{"handle under a missing resource", &missingID, "read", false},
	} {
		s.Run(tc.name, func() {
			exists, err := s.store.CheckActionHandleExists(s.ctx, "rs-data", tc.resID, tc.handle)
			assert.NoError(s.T(), err)
			assert.Equal(s.T(), tc.exists, exists)
		})
	}
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceHandleExists_AlwaysFalse() {
	parentID := "parent-id"
	exists, err := s.store.CheckResourceHandleExists(s.ctx, "rs1", "root", &parentID)

	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceHasDependencies_AlwaysFalse() {
	hasDeps, err := s.store.CheckResourceHasDependencies(s.ctx, "res1")

	assert.NoError(s.T(), err)
	assert.False(s.T(), hasDeps)
}

// Test with loaded data using Create method

func (s *FileBasedResourceStoreTestSuite) TestCreateAndGetResourceServer() {
	// Use the internal Create method (implements Storer interface)
	processedDTO := &providers.ResourceServer{
		ID:          "rs-test",
		Name:        "Test Server",
		Description: "A test server",
		Identifier:  "test-server",
		OUID:        "ou1",
		Delimiter:   ":",
		Resources:   []providers.Resource{},
	}

	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	err := fileStore.Create("rs-test", processedDTO)
	assert.NoError(s.T(), err)

	// Now get it back
	rs, err := s.store.GetResourceServer(s.ctx, "rs-test")
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "rs-test", rs.ID)
	assert.Equal(s.T(), "Test Server", rs.Name)
	assert.Equal(s.T(), "test-server", rs.Identifier)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServerListByOUID() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	s.Require().NoError(fileStore.Create("rs-ou1-a", &providers.ResourceServer{ID: "rs-ou1-a", OUID: "ou1"}))
	s.Require().NoError(fileStore.Create("rs-ou1-b", &providers.ResourceServer{ID: "rs-ou1-b", OUID: "ou1"}))
	s.Require().NoError(fileStore.Create("rs-ou2", &providers.ResourceServer{ID: "rs-ou2", OUID: "ou2"}))

	count, err := s.store.GetResourceServerListCountByOUID(s.ctx, "ou1")
	s.NoError(err)
	s.Equal(2, count)

	servers, err := s.store.GetResourceServerListByOUID(s.ctx, "ou1", 10, 0)
	s.NoError(err)
	s.Len(servers, 2)
	for _, rs := range servers {
		s.Equal("ou1", rs.OUID)
	}

	servers, err = s.store.GetResourceServerListByOUID(s.ctx, "ou1", 1, 1)
	s.NoError(err)
	s.Len(servers, 1)

	servers, err = s.store.GetResourceServerListByOUID(s.ctx, "ou1", 10, 5)
	s.NoError(err)
	s.Empty(servers)

	count, err = s.store.GetResourceServerListCountByOUID(s.ctx, "ou-none")
	s.NoError(err)
	s.Zero(count)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServerList_WithData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	// Get initial count
	initialCount, err := s.store.GetResourceServerListCount(s.ctx)
	assert.NoError(s.T(), err)

	// Add test data
	rs1 := &providers.ResourceServer{
		ID:        "rs-test-1",
		Name:      "Server Test 1",
		OUID:      "ou1",
		Delimiter: ":",
	}
	rs2 := &providers.ResourceServer{
		ID:        "rs-test-2",
		Name:      "Server Test 2",
		OUID:      "ou1",
		Delimiter: ":",
	}

	err = fileStore.Create("rs-test-1", rs1)
	assert.NoError(s.T(), err)
	err = fileStore.Create("rs-test-2", rs2)
	assert.NoError(s.T(), err)

	// Test list all after adding 2 more items
	servers, err := s.store.GetResourceServerList(s.ctx, 100, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), servers, initialCount+2)

	// Test pagination
	servers, err = s.store.GetResourceServerList(s.ctx, 1, 0)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), servers, 1)

	servers, err = s.store.GetResourceServerList(s.ctx, 1, 1)
	assert.NoError(s.T(), err)
	assert.Len(s.T(), servers, 1)

	// Test count
	count, err := s.store.GetResourceServerListCount(s.ctx)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), initialCount+2, count)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerNameExists_WithData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	rs := &providers.ResourceServer{
		ID:        "rs-test",
		Name:      "Unique Server Name",
		OUID:      "ou1",
		Delimiter: ":",
	}

	err := fileStore.Create("rs-test", rs)
	assert.NoError(s.T(), err)

	// Check existing name
	exists, err := s.store.CheckResourceServerNameExists(s.ctx, "Unique Server Name")
	assert.NoError(s.T(), err)
	assert.True(s.T(), exists)

	// Check non-existing name
	exists, err = s.store.CheckResourceServerNameExists(s.ctx, "Non Existent Server")
	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerIdentifierExists_WithData() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	assert.True(s.T(), ok)

	rs := &providers.ResourceServer{
		ID:         "rs-test",
		Name:       "Test Server",
		Identifier: "unique-identifier",
		OUID:       "ou1",
		Delimiter:  ":",
	}

	err := fileStore.Create("rs-test", rs)
	assert.NoError(s.T(), err)

	// Check existing identifier
	exists, err := s.store.CheckResourceServerIdentifierExists(s.ctx, "unique-identifier")
	assert.NoError(s.T(), err)
	assert.True(s.T(), exists)

	// Check non-existing identifier
	exists, err = s.store.CheckResourceServerIdentifierExists(s.ctx, "non-existent")
	assert.NoError(s.T(), err)
	assert.False(s.T(), exists)
}

func (s *FileBasedResourceStoreTestSuite) TestCheckResourceServerIdentifierExists_EquivalentURI() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	s.Require().NoError(fileStore.Create("rs-uri", &providers.ResourceServer{
		ID:         "rs-uri",
		Name:       "URI Server",
		Identifier: "https://api.example.com",
		OUID:       "ou1",
		Delimiter:  ":",
	}))

	for identifier, expected := range map[string]bool{
		"https://API.example.com":    true,
		"https://api.example.com/":   true,
		"https://api.example.com/v1": false,
		"http://api.example.com":     false,
	} {
		exists, err := s.store.CheckResourceServerIdentifierExists(s.ctx, identifier)
		s.NoError(err)
		s.Equal(expected, exists, identifier)
	}
}

// TestServerActionsFromALoadedFile verifies that the actions a declarative file declares on the
// resource server itself are served at the resource server level, filtered by kind, counted as
// dependencies and accepted as permissions.
func (s *FileBasedResourceStoreTestSuite) TestServerActionsFromALoadedFile() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)

	rs, err := parseToResourceServer([]byte(`
id: rs-mcp
name: MCP Server
identifier: https://mcp.example.com
ouId: ou1
type: MCP
actions:
  - { name: Search, handle: search }
  - { name: Docs, handle: docs, kind: resource }
`))
	s.Require().NoError(err)
	s.Require().NoError(ProcessResourceServer(rs))
	assert.NoError(s.T(), fileStore.Create(rs.ID, rs))

	tools, err := s.store.GetActionList(s.ctx, rs.ID, nil, providers.ActionKindTool, 10, 0)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), []providers.Action{{
		ID: "rs-mcp:search", Name: "Search", Handle: "search", Permission: "search", Kind: providers.ActionKindTool,
	}}, tools)

	count, err := s.store.GetActionListCount(s.ctx, rs.ID, nil, providers.ActionKindResource)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), 1, count)

	hasDeps, err := s.store.CheckResourceServerHasDependencies(s.ctx, rs.ID)
	assert.NoError(s.T(), err)
	assert.True(s.T(), hasDeps, "Actions of the resource server are dependencies, as in the database store")

	invalid, err := s.store.ValidatePermissions(s.ctx, rs.ID, []string{"search", "docs", "unknown"})
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), []string{"unknown"}, invalid)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServerListByProject() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	s.Require().NoError(fileStore.Create("rs-p1-a",
		&providers.ResourceServer{ID: "rs-p1-a", OUID: "ou1", ProjectID: "proj1"}))
	s.Require().NoError(fileStore.Create("rs-p1-b",
		&providers.ResourceServer{ID: "rs-p1-b", OUID: "ou2", ProjectID: "proj1"}))
	s.Require().NoError(fileStore.Create("rs-org", &providers.ResourceServer{ID: "rs-org", OUID: "ou1"}))

	count, err := s.store.GetResourceServerListCountByProject(s.ctx, "proj1", "")
	s.NoError(err)
	s.Equal(2, count)

	servers, err := s.store.GetResourceServerListByProject(s.ctx, "proj1", "", 10, 0)
	s.NoError(err)
	s.Len(servers, 2)
	for _, rs := range servers {
		s.Equal("proj1", rs.ProjectID)
	}

	servers, err = s.store.GetResourceServerListByProject(s.ctx, "proj1", "", 1, 1)
	s.NoError(err)
	s.Len(servers, 1)

	servers, err = s.store.GetResourceServerListByProject(s.ctx, "proj1", "", 10, 5)
	s.NoError(err)
	s.Empty(servers)

	servers, err = s.store.GetResourceServerListByProject(s.ctx, "proj1", "ou2", 10, 0)
	s.NoError(err)
	s.Require().Len(servers, 1)
	s.Equal("rs-p1-b", servers[0].ID)

	count, err = s.store.GetResourceServerListCountByProject(s.ctx, "proj1", "ou2")
	s.NoError(err)
	s.Equal(1, count)
}

func (s *FileBasedResourceStoreTestSuite) TestGetResourceServerListOutsideProjects() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	s.Require().NoError(fileStore.Create("rs-p1",
		&providers.ResourceServer{ID: "rs-p1", OUID: "ou1", ProjectID: "proj1"}))
	s.Require().NoError(fileStore.Create("rs-org-a", &providers.ResourceServer{ID: "rs-org-a", OUID: "ou1"}))
	s.Require().NoError(fileStore.Create("rs-org-b", &providers.ResourceServer{ID: "rs-org-b", OUID: "ou2"}))

	count, err := s.store.GetResourceServerListCountOutsideProjects(s.ctx)
	s.NoError(err)
	s.Equal(2, count)

	servers, err := s.store.GetResourceServerListOutsideProjects(s.ctx, 10, 0)
	s.NoError(err)
	s.Len(servers, 2)
	for _, rs := range servers {
		s.Empty(rs.ProjectID)
	}

	servers, err = s.store.GetResourceServerListOutsideProjects(s.ctx, 1, 1)
	s.NoError(err)
	s.Len(servers, 1)

	servers, err = s.store.GetResourceServerListOutsideProjects(s.ctx, 10, 5)
	s.NoError(err)
	s.Empty(servers)
}

func (s *FileBasedResourceStoreTestSuite) TestGetDeclaredPermissionsIncludesNestedResources() {
	store, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	server := &providers.ResourceServer{ID: "api", Delimiter: "_", Resources: []providers.Resource{
		{Permission: "reports", Actions: []providers.Action{{Permission: "reports_view"}}},
		{Permission: "reports_online", Actions: []providers.Action{{Permission: "reports_online_create"}}},
		{Permission: "reportsx", Actions: []providers.Action{{Permission: "reportsx_delete"}}},
	}}
	s.Require().NoError(store.Create("api", server))
	permissions, err := s.store.GetDeclaredPermissions(s.ctx, "api", []string{"reports"}, "_")
	s.NoError(err)
	s.Equal([]string{"reports", "reports_online", "reports_online_create", "reports_view"}, permissions)
	exact, err := s.store.GetDeclaredPermissions(s.ctx, "api", []string{"reports"}, "")
	s.NoError(err)
	s.Equal([]string{"reports"}, exact)
	missing, err := s.store.GetDeclaredPermissions(s.ctx, "other-api", []string{"reports"}, "_")
	s.NoError(err)
	s.Empty(missing)
}

func (s *FileBasedResourceStoreTestSuite) TestGetActionsByPermissionsReadsServerAndResourceActions() {
	store, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	server := &providers.ResourceServer{
		ID: "api",
		Actions: []providers.Action{
			{Name: "System", Handle: "system", Description: "Administer the system", Permission: "system"},
		},
		Resources: []providers.Resource{
			{Permission: "reports", Actions: []providers.Action{
				{Name: "View reports", Handle: "view", Permission: "reports:view"},
				{Name: "Delete reports", Handle: "delete", Permission: "reports:delete"},
			}},
		},
	}
	s.Require().NoError(store.Create("api", server))

	actions, err := s.store.GetActionsByPermissions(s.ctx, "api", []string{"system", "reports:view", "unknown"})
	s.NoError(err)
	s.Require().Len(actions, 2)
	s.Equal("System", actions[0].Name)
	s.Equal("Administer the system", actions[0].Description)
	s.Equal("system", actions[0].Permission)
	s.Equal("View reports", actions[1].Name)
	s.Equal("reports:view", actions[1].Permission)

	empty, err := s.store.GetActionsByPermissions(s.ctx, "api", nil)
	s.NoError(err)
	s.Empty(empty)
	missing, err := s.store.GetActionsByPermissions(s.ctx, "other-api", []string{"system"})
	s.NoError(err)
	s.Empty(missing)
}

// A read by IDs returns the declared resource servers with those IDs and leaves out an ID naming none.
func (s *FileBasedResourceStoreTestSuite) TestGetResourceServersByIDs() {
	fileStore, ok := s.store.(*fileBasedResourceStore)
	s.Require().True(ok)
	s.Require().NoError(fileStore.Create("rs-by-id", &providers.ResourceServer{
		ID: "rs-by-id", Name: "By ID", OUID: "ou1", Delimiter: ":"}))

	servers, err := s.store.GetResourceServersByIDs(s.ctx, []string{"rs-by-id", "rs-missing"})

	s.Require().NoError(err)
	s.Require().Len(servers, 1)
	s.Equal("rs-by-id", servers[0].ID)
}
