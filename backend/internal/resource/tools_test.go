// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	toolOrdersAPI = "https://api.example.com/orders"
	toolOrdersRS  = "rs-orders"
	toolMCPServer = "https://mcp.example.com/mcp"
	toolMCPRS     = "rs-mcp"
)

var noToolError = (*tidcommon.ServiceError)(nil)

type ResourceToolsTestSuite struct {
	suite.Suite
	resources *ResourceServiceInterfaceMock
	session   *mcp.ClientSession
}

func TestResourceToolsTestSuite(t *testing.T) {
	suite.Run(t, new(ResourceToolsTestSuite))
}

func (s *ResourceToolsTestSuite) SetupTest() {
	s.connect(true)
}

// connect registers the tools over mocked services and connects an in-memory MCP client. revokes is true
// on a server that issues tokens, as a data plane does.
func (s *ResourceToolsTestSuite) connect(revokes bool) {
	s.resources = NewResourceServiceInterfaceMock(s.T())
	orders := &providers.ResourceServer{ID: toolOrdersRS, Identifier: toolOrdersAPI, Name: "Orders",
		Type: providers.ResourceServerTypeAPI, Delimiter: ":", OUID: "ou-1"}
	messaging := &providers.ResourceServer{ID: toolMCPRS, Identifier: toolMCPServer, Name: "Messaging",
		Type: providers.ResourceServerTypeMCP, Delimiter: ":", OUID: "ou-1"}
	for _, server := range []*providers.ResourceServer{orders, messaging} {
		s.resources.On("GetResourceServerByIdentifier", mock.Anything, server.Identifier).Return(server,
			noToolError).Maybe()
		s.resources.On("GetResourceServer", mock.Anything, server.ID).Return(server, noToolError).Maybe()
		s.resources.On("GetResourceServerForChange", mock.Anything, server.ID, mock.Anything).Return(server,
			noToolError).Maybe()
		s.resources.On("IsResourceServerDeclarative", server.ID).Return(false).Maybe()
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	RegisterMCPTools(server, s.resources, revokes)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(context.Background(), serverTransport, nil)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	s.session, err = client.Connect(context.Background(), clientTransport, nil)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = s.session.Close() })
}

// offers makes a resource server's permissions read back once: the actions on the server itself, its
// resources, and each resource's actions by its ID.
func (s *ResourceToolsTestSuite) offers(serverID string, own []providers.Action, resources []providers.Resource,
	onResource map[string][]providers.Action) {
	s.resources.On("GetActionList", mock.Anything, serverID, (*string)(nil), providers.ActionKind(""), 100, 0).
		Return(&ActionList{TotalResults: len(own), Actions: own}, noToolError).Once()
	s.resources.On("GetAllResourceList", mock.Anything, serverID).Return(resources, noToolError).Once()
	for _, resource := range resources {
		s.resources.On("GetActionList", mock.Anything, serverID, onResourceID(resource.ID),
			providers.ActionKind(""), 100, 0).Return(&ActionList{TotalResults: len(onResource[resource.ID]),
			Actions: onResource[resource.ID]}, noToolError).Once()
	}
}

// ordersPermissions makes the orders API read back once with refund on itself, and orders:read and
// orders:items:read under the resources orders and orders:items.
func (s *ResourceToolsTestSuite) ordersPermissions() {
	s.offers(toolOrdersRS, []providers.Action{{ID: "act-refund", Name: "Refund", Handle: "refund",
		Permission: "refund"}},
		[]providers.Resource{
			{ID: "res-items", Name: "Items", Handle: "items", Permission: "orders:items"},
			{ID: "res-orders", Name: "Orders", Handle: "orders", Permission: "orders"}},
		map[string][]providers.Action{
			"res-orders": {{ID: "act-read", Name: "Read", Handle: "read", Permission: "orders:read"}},
			"res-items":  {{ID: "act-items-read", Name: "Read", Handle: "read", Permission: "orders:items:read"}},
		})
}

// messagingPermissions makes the MCP server read back once with the tool send_message and the resource
// inbox.
func (s *ResourceToolsTestSuite) messagingPermissions() {
	s.offers(toolMCPRS, []providers.Action{
		{ID: "act-send", Name: "send_message", Handle: "send_message", Permission: "send_message",
			Kind: providers.ActionKindTool},
		{ID: "act-inbox", Name: "inbox", Handle: "inbox", Permission: "inbox", Kind: providers.ActionKindResource},
	}, []providers.Resource{}, nil)
}

func onResourceID(id string) any {
	return mock.MatchedBy(func(resourceID *string) bool { return resourceID != nil && *resourceID == id })
}

func (s *ResourceToolsTestSuite) call(name string, args map[string]any) *mcp.CallToolResult {
	result, err := s.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	s.Require().NoError(err)
	return result
}

func (s *ResourceToolsTestSuite) structured(result *mcp.CallToolResult, out any) {
	s.Require().False(result.IsError, "tool returned an error: %v", result.Content)
	raw, err := json.Marshal(result.StructuredContent)
	s.Require().NoError(err)
	s.Require().NoError(json.Unmarshal(raw, out))
}

func (s *ResourceToolsTestSuite) errorText(result *mcp.CallToolResult) string {
	s.Require().True(result.IsError)
	text, ok := result.Content[0].(*mcp.TextContent)
	s.Require().True(ok)
	return text.Text
}

func (s *ResourceToolsTestSuite) TestRegisterMCPTools() {
	result, err := s.session.ListTools(context.Background(), nil)
	s.Require().NoError(err)
	tools := map[string]*mcp.Tool{}
	for _, t := range result.Tools {
		tools[t.Name] = t
		s.NotContains(t.Description, "—", t.Name)
		s.NotContains(t.Description, "--", t.Name)
		s.False(*t.Annotations.OpenWorldHint, t.Name)
	}
	s.Len(tools, 7)
	for _, name := range []string{"list_resource_servers", "list_resource_server_permissions",
		"get_resource_server"} {
		s.True(tools[name].Annotations.ReadOnlyHint, name)
	}
	s.False(*tools["register_resource_server"].Annotations.DestructiveHint)
	s.False(tools["register_resource_server"].Annotations.IdempotentHint)
	for _, name := range []string{"update_resource_server", "update_resource_server_permissions",
		"delete_resource_server"} {
		s.True(*tools[name].Annotations.DestructiveHint, name)
	}
	s.True(tools["update_resource_server"].Annotations.IdempotentHint)
	s.False(tools["update_resource_server_permissions"].Annotations.IdempotentHint)
	s.Contains(tools["update_resource_server_permissions"].Description, revokingRemovalNotice)
}

func (s *ResourceToolsTestSuite) TestGetResourceServer() {
	s.Run("by identifier, grouped by resource", func() {
		s.ordersPermissions()
		var out resourceServerMCPDetails
		s.structured(s.call("get_resource_server", map[string]any{"resourceServer": toolOrdersAPI}), &out)
		s.Equal(toolOrdersRS, out.ID)
		s.Equal("API", out.Type)
		s.Equal(":", out.Delimiter)
		s.Equal("rbac", out.AuthorizationEngine)
		s.False(out.ReadOnly)
		s.Equal(5, out.TotalPermissions)
		s.Equal([]resourceServerPermissionGroupMCPItem{
			{Permissions: []resourceServerPermissionMCPItem{{Permission: "refund", Name: "Refund"}}},
			{Resource: "orders", Name: "Orders", Permissions: []resourceServerPermissionMCPItem{
				{Permission: "orders:read", Name: "Read"}}},
			{Resource: "orders:items", Name: "Items", Permissions: []resourceServerPermissionMCPItem{
				{Permission: "orders:items:read", Name: "Read"}}},
		}, out.Permissions)
	})

	s.Run("by ID, an MCP server with its tool and resource", func() {
		s.messagingPermissions()
		var out resourceServerMCPDetails
		s.structured(s.call("get_resource_server", map[string]any{"id": toolMCPRS}), &out)
		s.Equal(toolMCPServer, out.ResourceServer)
		s.Equal([]resourceServerPermissionMCPItem{
			{Permission: "inbox", Name: "inbox", Kind: "resource"},
			{Permission: "send_message", Name: "send_message", Kind: "tool"}}, out.Permissions[0].Permissions)
	})

	s.Run("a read-only resource server", func() {
		s.connect(true)
		s.resources.On("GetResourceServer", mock.Anything, "rs-file").Return(&providers.ResourceServer{
			ID: "rs-file", Identifier: "https://api.example.com/file", IsReadOnly: true,
			AuthorizationEngine: providers.AuthorizationEngineConfig{Type: "authzen_pdp",
				Properties: providers.AuthorizationEngineProperties{PDPConnectionID: "pdp-1"}}}, noToolError).Once()
		s.offers("rs-file", nil, []providers.Resource{}, nil)
		var out resourceServerMCPDetails
		s.structured(s.call("get_resource_server", map[string]any{"id": "rs-file"}), &out)
		s.True(out.ReadOnly)
		s.Equal("CUSTOM", out.Type)
		s.Equal("authzen_pdp", out.AuthorizationEngine)
		s.Equal("pdp-1", out.PDPConnectionID)
		s.Empty(out.Permissions)
	})

	s.Run("exactly one of identifier and ID", func() {
		s.connect(true)
		s.Contains(s.errorText(s.call("get_resource_server", map[string]any{})), "give either resourceServer or id")
		s.Contains(s.errorText(s.call("get_resource_server", map[string]any{"resourceServer": toolOrdersAPI,
			"id": toolOrdersRS})), "give either resourceServer or id")
	})

	s.Run("not found", func() {
		s.connect(true)
		s.resources.On("GetResourceServerByIdentifier", mock.Anything, "https://nowhere").Return(
			(*providers.ResourceServer)(nil), &ErrorResourceServerNotFound).Once()
		s.Contains(s.errorText(s.call("get_resource_server", map[string]any{"resourceServer": "https://nowhere"})),
			"no resource server was found with the identifier https://nowhere")
	})
}

// Without a type or an organization unit, the resource service picks them, as it does for the API.
func (s *ResourceToolsTestSuite) TestRegisterResourceServer_WithPermissions() {
	created := &providers.ResourceServer{ID: "rs-new", Identifier: "https://api.example.com/shop", Name: "Shop",
		Delimiter: ":", OUID: "ou-system"}
	s.resources.On("CreateResourceServer", mock.Anything, mock.MatchedBy(func(rs providers.ResourceServer) bool {
		return rs.Name == "Shop" && rs.Identifier == "https://api.example.com/shop" && rs.Type == "" &&
			rs.OUID == "" && rs.Delimiter == "" && rs.HierarchicalPermissions
	})).Return(created, noToolError).Once()

	var order []string
	record := func(args mock.Arguments) {
		switch v := args.Get(len(args) - 1).(type) {
		case providers.Resource:
			order = append(order, "resource "+v.Handle)
		case providers.Action:
			order = append(order, "action "+v.Handle)
		}
	}
	s.resources.On("CreateResource", mock.Anything, "rs-new", mock.MatchedBy(func(r providers.Resource) bool {
		return r.Handle == "orders" && r.Name == "orders" && r.Parent == nil
	})).Run(record).Return(&providers.Resource{ID: "res-orders"}, noToolError).Once()
	s.resources.On("CreateResource", mock.Anything, "rs-new", mock.MatchedBy(func(r providers.Resource) bool {
		return r.Handle == "items" && r.Parent != nil && *r.Parent == "res-orders"
	})).Run(record).Return(&providers.Resource{ID: "res-items"}, noToolError).Once()
	s.resources.On("CreateAction", mock.Anything, "rs-new", (*string)(nil), providers.Action{Name: "refund",
		Handle: "refund"}).Run(record).Return(&providers.Action{}, noToolError).Once()
	for _, handle := range []string{"read", "write"} {
		s.resources.On("CreateAction", mock.Anything, "rs-new", onResourceID("res-orders"),
			providers.Action{Name: handle, Handle: handle}).Run(record).Return(&providers.Action{}, noToolError).Once()
	}
	s.resources.On("CreateAction", mock.Anything, "rs-new", onResourceID("res-items"),
		providers.Action{Name: "read", Handle: "read"}).Run(record).Return(&providers.Action{}, noToolError).Once()
	s.resources.On("IsResourceServerDeclarative", "rs-new").Return(false).Once()
	s.offers("rs-new", nil, []providers.Resource{}, nil)

	var out resourceServerMCPDetails
	s.structured(s.call("register_resource_server", map[string]any{"name": "Shop",
		"identifier": "https://api.example.com/shop", "hierarchicalPermissions": true,
		"permissions": []string{"orders:write", "orders:read", "refund", "orders:items:read", "orders:read"}}),
		&out)
	s.Equal("rs-new", out.ID)
	s.Equal("ou-system", out.OUID)
	s.Equal("CUSTOM", out.Type)
	s.Equal([]string{"resource orders", "resource items", "action refund", "action read", "action write",
		"action read"}, order, "resources go first, parents before children")
}

func (s *ResourceToolsTestSuite) TestRegisterResourceServer_MCP() {
	created := &providers.ResourceServer{ID: "rs-chat", Identifier: "https://chat.example.com/mcp",
		Type: providers.ResourceServerTypeMCP, Delimiter: ":", OUID: "ou-system", ProjectID: "p-1"}
	s.resources.On("CreateResourceServer", mock.Anything, mock.MatchedBy(func(rs providers.ResourceServer) bool {
		return rs.Type == providers.ResourceServerTypeMCP && rs.OUID == "" && rs.ProjectID == "p-1"
	})).Return(created, noToolError).Once()
	for name, kind := range map[string]providers.ActionKind{"send_message": providers.ActionKindTool,
		"list_messages": providers.ActionKindTool, "inbox": providers.ActionKindResource} {
		s.resources.On("CreateAction", mock.Anything, "rs-chat", (*string)(nil), providers.Action{Name: name,
			Handle: name, Kind: kind}).Return(&providers.Action{}, noToolError).Once()
	}
	s.resources.On("IsResourceServerDeclarative", "rs-chat").Return(false).Once()
	s.offers("rs-chat", nil, []providers.Resource{}, nil)

	var out resourceServerMCPDetails
	s.structured(s.call("register_resource_server", map[string]any{"name": "Chat",
		"identifier": "https://chat.example.com/mcp", "type": "MCP", "projectId": "p-1",
		"tools": []string{"send_message", "list_messages", "send_message"}, "resources": []string{"inbox"}}), &out)
	s.Equal("ou-system", out.OUID)
	s.Equal("p-1", out.ProjectID)
}

func (s *ResourceToolsTestSuite) TestRegisterResourceServer_ReportsEveryProblem() {
	text := s.errorText(s.call("register_resource_server", map[string]any{"name": "Chat",
		"identifier": "chat-server", "type": "MCP", "permissions": []string{"chat:send"},
		"tools": []string{"send:message"}}))
	s.Contains(text, "an MCP server's identifier must be its http or https URL")
	s.Contains(text, "an MCP server takes tools and resources, not permissions")
	s.Contains(text, `"send:message" contains the delimiter ":"`)

	text = s.errorText(s.call("register_resource_server", map[string]any{"name": "Chat",
		"identifier": "https://chat.example.com/mcp", "type": "MCP", "tools": []string{"send:message", "inbox"},
		"resources": []string{"inbox", "bad name"}}))
	s.Contains(text, `"send:message" contains the delimiter ":"`)
	s.Contains(text, `"inbox" is named as both a tool and a resource`)
	s.Contains(text, `"bad name" can only use letters, digits and`)

	text = s.errorText(s.call("register_resource_server", map[string]any{"name": "Shop",
		"identifier": "https://api.example.com/shop", "tools": []string{"send"},
		"permissions": []string{"orders::read", "orders:"}}))
	s.Contains(text, "only an MCP server takes tools and resources")

	text = s.errorText(s.call("register_resource_server", map[string]any{"name": "Shop",
		"identifier": "https://api.example.com/shop", "permissions": []string{"orders::read", "orders:"}}))
	s.Contains(text, `"orders::read" has an empty part`)
	s.Contains(text, `"orders:" has an empty part`)

	text = s.errorText(s.call("register_resource_server", map[string]any{"name": " ", "identifier": "",
		"delimiter": "|"}))
	s.Contains(text, "give a name")
	s.Contains(text, "give an identifier")
	s.Contains(text, "the delimiter must be one character of")
	s.Contains(s.errorText(s.call("register_resource_server", map[string]any{"name": "Shop",
		"identifier": "https://api.example.com/shop", "type": "GRPC"})), "type")
	s.resources.AssertNotCalled(s.T(), "CreateResourceServer", mock.Anything, mock.Anything)
}

func (s *ResourceToolsTestSuite) TestRegisterResourceServer_Failures() {
	s.Run("the service refuses the resource server", func() {
		s.resources.On("CreateResourceServer", mock.Anything, mock.Anything).Return(
			(*providers.ResourceServer)(nil), &ErrorIdentifierConflict).Once()
		s.Contains(s.errorText(s.call("register_resource_server", map[string]any{"name": "Shop", "ouId": "ou-1",
			"identifier": toolOrdersAPI})), "failed to register resource server")
	})

	s.Run("a permission fails after the resource server is created", func() {
		s.connect(true)
		s.resources.On("CreateResourceServer", mock.Anything, mock.Anything).Return(&providers.ResourceServer{
			ID: "rs-new", Identifier: "https://api.example.com/shop"}, noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, "rs-new", (*string)(nil), providers.Action{Name: "read",
			Handle: "read"}).Return(&providers.Action{}, noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, "rs-new", (*string)(nil), providers.Action{Name: "write",
			Handle: "write"}).Return((*providers.Action)(nil), &tidcommon.InternalServerError).Once()
		text := s.errorText(s.call("register_resource_server", map[string]any{"name": "Shop", "ouId": "ou-1",
			"identifier": "https://api.example.com/shop", "permissions": []string{"read", "write"}}))
		s.Contains(text, "registered resource server https://api.example.com/shop (ID rs-new) and added [read]")
		s.Contains(text, "update_resource_server_permissions")
	})
}

func (s *ResourceToolsTestSuite) TestUpdateResourceServer() {
	s.Run("only what is given changes", func() {
		// The service keeps the identifier, organization unit and project an update leaves empty.
		s.resources.On("UpdateResourceServer", mock.Anything, toolOrdersRS, providers.ResourceServer{
			ID: toolOrdersRS, Name: "Orders v2", AuthorizationEngine: providers.AuthorizationEngineConfig{
				Type:       "authzen_pdp",
				Properties: providers.AuthorizationEngineProperties{PDPConnectionID: "pdp-1"}}}).Return(
			&providers.ResourceServer{ID: toolOrdersRS, Name: "Orders v2", Identifier: toolOrdersAPI},
			noToolError).Once()
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
		var out updateResourceServerMCPResponse
		s.structured(s.call("update_resource_server", map[string]any{"resourceServer": toolOrdersAPI,
			"name": "Orders v2", "authorizationEngine": "authzen_pdp", "pdpConnectionId": "pdp-1"}), &out)
		s.Equal("Orders v2", out.ResourceServer.Name)
		s.Empty(out.Notice)
	})

	s.Run("a new identifier and an empty description", func() {
		s.connect(true)
		s.resources.On("UpdateResourceServer", mock.Anything, toolOrdersRS, mock.MatchedBy(
			func(rs providers.ResourceServer) bool {
				return rs.Identifier == "https://api.example.com/orders/v2" && rs.Description == "" &&
					rs.Name == "Orders" && rs.OUID == "" && rs.AuthorizationEngine.Type == ""
			})).Return(&providers.ResourceServer{ID: toolOrdersRS, Name: "Orders",
			Identifier: "https://api.example.com/orders/v2"}, noToolError).Once()
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
		var out updateResourceServerMCPResponse
		s.structured(s.call("update_resource_server", map[string]any{"id": toolOrdersRS,
			"identifier": "https://api.example.com/orders/v2", "description": ""}), &out)
		s.Contains(out.Notice, "Clients must now ask for tokens for https://api.example.com/orders/v2")
	})

	s.Run("refused before the service is called", func() {
		s.connect(true)
		s.Contains(s.errorText(s.call("update_resource_server", map[string]any{"id": toolOrdersRS})),
			"give at least one setting to change")
		s.Contains(s.errorText(s.call("update_resource_server", map[string]any{"id": toolOrdersRS,
			"authorizationEngine": "authzen_pdp"})), "authzen_pdp needs pdpConnectionId")
		s.Contains(s.errorText(s.call("update_resource_server", map[string]any{"id": toolOrdersRS,
			"pdpConnectionId": "pdp-1"})), "pdpConnectionId is only for authorizationEngine authzen_pdp")
		s.resources.AssertNotCalled(s.T(), "UpdateResourceServer", mock.Anything, mock.Anything, mock.Anything)
	})

	s.Run("the service refuses", func() {
		s.connect(true)
		s.resources.On("UpdateResourceServer", mock.Anything, toolOrdersRS, mock.Anything).Return(
			(*providers.ResourceServer)(nil), &ErrorNameConflict).Once()
		s.Contains(s.errorText(s.call("update_resource_server", map[string]any{"id": toolOrdersRS,
			"name": "Taken"})), "failed to update resource server")
	})
}

func (s *ResourceToolsTestSuite) TestReadOnlyResourceServersAreRefused() {
	s.resources.On("GetResourceServerForChange", mock.Anything, "rs-file", mock.Anything).Return(
		&providers.ResourceServer{ID: "rs-file", Identifier: "https://api.example.com/file", IsReadOnly: true},
		noToolError)
	s.resources.On("IsResourceServerDeclarative", "rs-file").Return(true)
	s.resources.On("GetResourceServerForChange", mock.Anything, "rs-deployed", mock.Anything).Return(
		&providers.ResourceServer{ID: "rs-deployed", Identifier: "https://api.example.com/deployed",
			IsReadOnly: true}, noToolError)
	s.resources.On("IsResourceServerDeclarative", "rs-deployed").Return(false)

	for _, call := range []struct {
		name string
		args map[string]any
	}{
		{"update_resource_server", map[string]any{"name": "Changed"}},
		{"update_resource_server_permissions", map[string]any{"add": []string{"x"}}},
		{"delete_resource_server", map[string]any{}},
	} {
		call.args["id"] = "rs-file"
		s.Contains(s.errorText(s.call(call.name, call.args)), "is declared in a file, so it can't be changed here",
			call.name)
		call.args["id"] = "rs-deployed"
		s.Contains(s.errorText(s.call(call.name, call.args)), "was deployed from a control plane, so change it there",
			call.name)
	}
}

func (s *ResourceToolsTestSuite) TestUpdateResourceServerPermissions() {
	s.Run("adds and removes, reporting what was already there", func() {
		s.ordersPermissions()
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-refund").Return(
			noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, toolOrdersRS, onResourceID("res-orders"),
			providers.Action{Name: "write", Handle: "write"}).Return(&providers.Action{}, noToolError).Once()
		s.resources.On("CreateResource", mock.Anything, toolOrdersRS, mock.MatchedBy(func(r providers.Resource) bool {
			return r.Handle == "returns" && r.Parent == nil
		})).Return(&providers.Resource{ID: "res-returns"}, noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, toolOrdersRS, onResourceID("res-returns"),
			providers.Action{Name: "issue", Handle: "issue"}).Return(&providers.Action{}, noToolError).Once()
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)

		var out updateResourceServerPermissionsMCPResponse
		s.structured(s.call("update_resource_server_permissions", map[string]any{"resourceServer": toolOrdersAPI,
			"add":    []string{"orders:write", "orders:read", "orders", "returns:issue"},
			"remove": []string{"refund"}}), &out)
		s.Equal([]string{"returns", "orders:write", "returns:issue"}, out.Added)
		s.Equal([]string{"refund"}, out.Removed)
		s.Equal([]string{"orders:read", "orders"}, out.Unchanged)
		s.Equal(revokingRemovalNotice, out.Notice)
	})

	s.Run("removing a resource removes everything beneath it, deepest first", func() {
		s.connect(true)
		s.ordersPermissions()
		var deleted []string
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, onResourceID("res-orders"), "act-read").
			Run(func(mock.Arguments) { deleted = append(deleted, "orders:read") }).Return(noToolError).Once()
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, onResourceID("res-items"), "act-items-read").
			Run(func(mock.Arguments) { deleted = append(deleted, "orders:items:read") }).Return(noToolError).Once()
		s.resources.On("DeleteResource", mock.Anything, toolOrdersRS, "res-items").
			Run(func(mock.Arguments) { deleted = append(deleted, "orders:items") }).Return(noToolError).Once()
		s.resources.On("DeleteResource", mock.Anything, toolOrdersRS, "res-orders").
			Run(func(mock.Arguments) { deleted = append(deleted, "orders") }).Return(noToolError).Once()
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)

		var out updateResourceServerPermissionsMCPResponse
		s.structured(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"remove": []string{"orders", "orders:read"}}), &out)
		s.Equal(deleted, out.Removed)
		s.Equal("orders", deleted[len(deleted)-1])
		s.Equal("orders:items", deleted[len(deleted)-2])
		s.Equal(revokingRemovalNotice, out.Notice)
	})

	s.Run("every problem is reported before anything changes", func() {
		s.connect(true)
		s.ordersPermissions()
		text := s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"add":         []string{"refund:partial", "orders:items:read:all", "bad name"},
			"remove":      []string{"orders:write", "orders:items"},
			"addTools":    []string{"send"},
			"removeTools": []string{"send"}}))
		s.Contains(text, "only an MCP server takes tools, resources and groups")
		s.Contains(text, `"bad name" can only use letters`)
		s.Contains(text, `"orders:write" isn't a permission of this resource server`)
		s.Contains(text, `"orders:items:read:all" can't be added while "orders:items:read" is removed`)
		s.resources.AssertNotCalled(s.T(), "DeleteAction", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		s.resources.AssertNotCalled(s.T(), "CreateResource", mock.Anything, mock.Anything, mock.Anything)
	})

	s.Run("a permission beneath an action goes under a new resource of the same name", func() {
		s.connect(true)
		s.ordersPermissions()
		s.resources.On("CreateResource", mock.Anything, toolOrdersRS, mock.MatchedBy(func(r providers.Resource) bool {
			return r.Handle == "refund" && r.Parent == nil
		})).Return(&providers.Resource{ID: "res-refund"}, noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, toolOrdersRS, onResourceID("res-refund"),
			providers.Action{Name: "partial", Handle: "partial"}).Return(&providers.Action{}, noToolError).Once()
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
		var out updateResourceServerPermissionsMCPResponse
		s.structured(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"add": []string{"refund:partial"}}), &out)
		s.Equal([]string{"refund", "refund:partial"}, out.Added)
	})

	s.Run("nothing to change", func() {
		s.connect(true)
		s.ordersPermissions()
		s.Contains(s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS})),
			"give at least one permission to add or remove")
	})

	s.Run("a removal fails part way", func() {
		s.connect(true)
		s.ordersPermissions()
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-refund").Return(
			&tidcommon.InternalServerError).Once()
		s.resources.On("GetAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-refund").Return(
			&providers.Action{ID: "act-refund"}, noToolError).Once()
		s.Contains(s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"remove": []string{"refund"}})), "removed [] before removing the rest failed: refund")
	})

	s.Run("an action is deleted but revoking the tokens issued meanwhile fails", func() {
		s.connect(true)
		s.ordersPermissions()
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-refund").Return(
			&tidcommon.InternalServerError).Once()
		s.resources.On("GetAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-refund").Return(
			(*providers.Action)(nil), &ErrorActionNotFound).Once()
		s.Contains(s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"remove": []string{"refund"}})), "removed [refund] before removing the rest failed: refund was "+
			"removed, but revoking the tokens issued for it while it was being removed failed")
	})

	s.Run("a permission that is both an action and a resource is removed as both", func() {
		s.connect(true)
		s.offers(toolOrdersRS, []providers.Action{{ID: "act-orders", Handle: "orders", Permission: "orders"}},
			[]providers.Resource{{ID: "res-orders", Handle: "orders", Permission: "orders"}},
			map[string][]providers.Action{"res-orders": {{ID: "act-read", Handle: "read", Permission: "orders:read"}}})
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-orders").Return(
			noToolError).Once()
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, onResourceID("res-orders"), "act-read").Return(
			noToolError).Once()
		s.resources.On("DeleteResource", mock.Anything, toolOrdersRS, "res-orders").Return(noToolError).Once()
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
		var out updateResourceServerPermissionsMCPResponse
		s.structured(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"remove": []string{"orders"}}), &out)
		s.Equal([]string{"orders", "orders:read", "orders"}, out.Removed)
	})

	s.Run("an addition fails after the removals", func() {
		s.connect(true)
		s.ordersPermissions()
		s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, (*string)(nil), "act-refund").Return(
			noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, toolOrdersRS, (*string)(nil), mock.Anything).Return(
			(*providers.Action)(nil), &tidcommon.InternalServerError).Once()
		s.Contains(s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
			"remove": []string{"refund"}, "add": []string{"cancel"}})),
			"removed [refund] and added [] before adding the rest failed: cancel")
	})
}

func (s *ResourceToolsTestSuite) TestUpdateMCPServerPermissions() {
	s.Run("tools and resources by name", func() {
		s.messagingPermissions()
		s.resources.On("DeleteAction", mock.Anything, toolMCPRS, (*string)(nil), "act-send").Return(
			noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, toolMCPRS, (*string)(nil), providers.Action{
			Name: "send_reply", Handle: "send_reply", Kind: providers.ActionKindTool}).Return(&providers.Action{},
			noToolError).Once()
		s.resources.On("CreateAction", mock.Anything, toolMCPRS, (*string)(nil), providers.Action{
			Name: "outbox", Handle: "outbox", Kind: providers.ActionKindResource}).Return(&providers.Action{},
			noToolError).Once()
		s.offers(toolMCPRS, nil, []providers.Resource{}, nil)

		var out updateResourceServerPermissionsMCPResponse
		s.structured(s.call("update_resource_server_permissions", map[string]any{"resourceServer": toolMCPServer,
			"addTools": []string{"send_reply"}, "removeTools": []string{"send_message"},
			"addResources": []string{"outbox", "inbox"}}), &out)
		s.Equal([]string{"send_reply", "outbox"}, out.Added)
		s.Equal([]string{"send_message"}, out.Removed)
		s.Equal([]string{"inbox"}, out.Unchanged)
	})

	s.Run("names of the wrong kind", func() {
		s.connect(true)
		s.messagingPermissions()
		text := s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolMCPRS,
			"add": []string{"x"}, "addTools": []string{"inbox"}, "removeTools": []string{"inbox"},
			"removeResources": []string{"send_message"}}))
		s.Contains(text, "an MCP server takes addTools, removeTools, addResources, removeResources and "+
			"removeGroups")
		s.Contains(text, `"inbox" is already a resource of this MCP server`)
		s.Contains(text, `"inbox" isn't a tool of this MCP server`)
		s.Contains(text, `"send_message" isn't a resource of this MCP server`)
	})

	s.Run("a group is removed with everything in it", func() {
		s.connect(true)
		s.offers(toolMCPRS, nil, []providers.Resource{
			{ID: "res-support", Handle: "support", Permission: "support"},
			{ID: "res-empty", Handle: "empty", Permission: "empty"}},
			map[string][]providers.Action{"res-support": {{ID: "act-reply", Handle: "reply",
				Permission: "support:reply", Kind: providers.ActionKindTool}}})
		s.resources.On("DeleteAction", mock.Anything, toolMCPRS, onResourceID("res-support"), "act-reply").Return(
			noToolError).Once()
		s.resources.On("DeleteResource", mock.Anything, toolMCPRS, "res-support").Return(noToolError).Once()
		s.resources.On("DeleteResource", mock.Anything, toolMCPRS, "res-empty").Return(noToolError).Once()
		s.offers(toolMCPRS, nil, []providers.Resource{}, nil)
		var out updateResourceServerPermissionsMCPResponse
		s.structured(s.call("update_resource_server_permissions", map[string]any{"id": toolMCPRS,
			"removeTools": []string{"support:reply"}, "removeGroups": []string{"support", "empty"}}), &out)
		s.Equal([]string{"support:reply", "support", "empty"}, out.Removed, "a tool named twice is deleted once")
	})

	s.Run("a name that isn't a group", func() {
		s.connect(true)
		s.messagingPermissions()
		s.Contains(s.errorText(s.call("update_resource_server_permissions", map[string]any{"id": toolMCPRS,
			"removeGroups": []string{"inbox"}})), `"inbox" isn't a group of this MCP server`)
	})
}

func (s *ResourceToolsTestSuite) TestRemovalNoticeFollowsThePlane() {
	s.connect(false)
	result, err := s.session.ListTools(context.Background(), nil)
	s.Require().NoError(err)
	for _, t := range result.Tools {
		if t.Name == "update_resource_server_permissions" {
			s.Contains(t.Description, directRemovalNotice)
		}
	}

	s.ordersPermissions()
	s.resources.On("DeleteResource", mock.Anything, toolOrdersRS, mock.Anything).Return(noToolError).Twice()
	s.resources.On("DeleteAction", mock.Anything, toolOrdersRS, mock.Anything, mock.Anything).Return(
		noToolError).Twice()
	s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
	var out updateResourceServerPermissionsMCPResponse
	s.structured(s.call("update_resource_server_permissions", map[string]any{"id": toolOrdersRS,
		"remove": []string{"orders"}}), &out)
	s.Equal(directRemovalNotice, out.Notice, "nothing is revoked, so nothing is said to stay valid")
}

func (s *ResourceToolsTestSuite) TestDeleteResourceServer() {
	s.Run("one with permissions is refused", func() {
		s.ordersPermissions()
		s.Contains(s.errorText(s.call("delete_resource_server", map[string]any{"resourceServer": toolOrdersAPI})),
			"still has 5 permissions. Remove them first with update_resource_server_permissions")
		s.resources.AssertNotCalled(s.T(), "DeleteResourceServer", mock.Anything, mock.Anything)
	})

	s.Run("one with none is deleted", func() {
		s.connect(true)
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
		s.resources.On("DeleteResourceServer", mock.Anything, toolOrdersRS).Return(noToolError).Once()
		var out deleteResourceServerMCPResponse
		s.structured(s.call("delete_resource_server", map[string]any{"id": toolOrdersRS}), &out)
		s.Equal(deleteResourceServerMCPResponse{ID: toolOrdersRS, ResourceServer: toolOrdersAPI, Deleted: true}, out)
	})

	s.Run("the service refuses", func() {
		s.connect(true)
		s.offers(toolOrdersRS, nil, []providers.Resource{}, nil)
		s.resources.On("DeleteResourceServer", mock.Anything, toolOrdersRS).Return(&ErrorCannotDelete).Once()
		s.Contains(s.errorText(s.call("delete_resource_server", map[string]any{"id": toolOrdersRS})),
			"failed to delete resource server")
	})

	s.Run("its permissions can't be read", func() {
		s.connect(true)
		s.resources.On("GetActionList", mock.Anything, toolOrdersRS, (*string)(nil), providers.ActionKind(""), 100,
			0).Return((*ActionList)(nil), &tidcommon.InternalServerError).Once()
		s.Contains(s.errorText(s.call("delete_resource_server", map[string]any{"id": toolOrdersRS})),
			"failed to delete resource server")
	})
}

// Every resource server tool needs the permission its API needs, so none falls back to root by accident.
// A change needs only the permission the API needs for it: the tool checks the caller may make the change, then
// reads what it changes without the permission to view resource servers.
func (s *ResourceToolsTestSuite) TestChangesNeedOnlyTheChangePermission() {
	runtime := mock.MatchedBy(security.IsRuntimeContext)
	server := &providers.ResourceServer{ID: "rs-locked", Identifier: "https://api.example.com/locked",
		Delimiter: ":", OUID: "ou-1"}
	for _, call := range []struct {
		name   string
		args   map[string]any
		action security.Action
	}{
		{"update_resource_server_permissions", map[string]any{"remove": []string{"missing"}},
			security.ActionUpdateResourceServer},
		{"delete_resource_server", map[string]any{}, security.ActionDeleteResourceServer},
	} {
		s.Run(call.name+" reads after it may change", func() {
			s.connect(true)
			s.resources.On("GetResourceServerForChange", mock.Anything, "rs-locked", call.action).Return(server,
				noToolError).Once()
			s.resources.On("IsResourceServerDeclarative", "rs-locked").Return(false).Once()
			s.resources.On("GetActionList", runtime, "rs-locked", (*string)(nil), providers.ActionKind(""), 100, 0).
				Return(&ActionList{Actions: []providers.Action{{ID: "act-x", Permission: "x"}}, TotalResults: 1},
					noToolError).Once()
			s.resources.On("GetAllResourceList", runtime, "rs-locked").Return([]providers.Resource{},
				noToolError).Once()
			call.args["id"] = "rs-locked"
			s.call(call.name, call.args)
			s.resources.AssertNotCalled(s.T(), "GetResourceServer", mock.Anything, mock.Anything)
		})

		s.Run(call.name+" reads nothing when it may not change", func() {
			s.connect(true)
			s.resources.On("GetResourceServerForChange", mock.Anything, "rs-locked", call.action).Return(
				(*providers.ResourceServer)(nil), &tidcommon.ErrorUnauthorized).Once()
			call.args["id"] = "rs-locked"
			s.True(s.call(call.name, call.args).IsError)
			s.resources.AssertNotCalled(s.T(), "GetActionList", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything)
		})
	}

	s.Run("update_resource_server keeps the name it read", func() {
		s.connect(true)
		s.resources.On("GetResourceServerForChange", mock.Anything, "rs-locked",
			security.ActionUpdateResourceServer).Return(&providers.ResourceServer{ID: "rs-locked",
			Name: "Locked", Description: "Kept", Identifier: "https://api.example.com/locked"}, noToolError).Once()
		s.resources.On("IsResourceServerDeclarative", "rs-locked").Return(false)
		s.resources.On("UpdateResourceServer", mock.Anything, "rs-locked", providers.ResourceServer{ID: "rs-locked",
			Name: "Locked", Description: "Kept", OUID: "ou-2"}).Return(server, noToolError).Once()
		s.resources.On("GetActionList", runtime, "rs-locked", (*string)(nil), providers.ActionKind(""), 100, 0).
			Return(&ActionList{}, noToolError).Once()
		s.resources.On("GetAllResourceList", runtime, "rs-locked").Return([]providers.Resource{}, noToolError).Once()
		var out updateResourceServerMCPResponse
		s.structured(s.call("update_resource_server", map[string]any{"id": "rs-locked", "ouId": "ou-2"}), &out)
		s.Equal("rs-locked", out.ResourceServer.ID)
	})
}

func (s *ResourceToolsTestSuite) TestToolsRequireTheAPIPermissions() {
	security.ForEachPermissionPlaneForTest(func(plane string) {
		s.Run(plane, func() {
			p := security.GetSystemPermissions()
			for tool, permission := range map[string]string{
				"list_resource_servers":              p.ResourceServerView,
				"list_resource_server_permissions":   p.ResourceServerView,
				"get_resource_server":                p.ResourceServerView,
				"register_resource_server":           p.ResourceServerCreate,
				"update_resource_server":             p.ResourceServerUpdate,
				"update_resource_server_permissions": p.ResourceServerUpdate,
				"delete_resource_server":             p.ResourceServerDelete,
			} {
				s.Equal(permission, security.ResolveMCPToolPermission(tool), tool)
			}
		})
	})
}

func TestAuthorizationEngineOf(t *testing.T) {
	rbac := providers.AuthorizationEngineConfig{Type: providers.AuthorizationEngineTypeRBAC}
	pdp := providers.AuthorizationEngineConfig{Type: providers.AuthorizationEngineTypeAuthZENPDP,
		Properties: providers.AuthorizationEngineProperties{PDPConnectionID: "pdp-1"}}
	cases := []struct {
		name            string
		current         providers.AuthorizationEngineConfig
		engine, pdpConn string
		want            providers.AuthorizationEngineConfig
		wantErr         string
	}{
		{"unchanged", pdp, "", "", pdp, ""},
		{"to rbac", pdp, "rbac", "", rbac, ""},
		{"a new connection keeps the engine", pdp, "", "pdp-2", providers.AuthorizationEngineConfig{
			Type: "authzen_pdp", Properties: providers.AuthorizationEngineProperties{PDPConnectionID: "pdp-2"}}, ""},
		{"to authzen_pdp keeping a connection", pdp, "authzen_pdp", "", pdp, ""},
		{"from none to rbac", providers.AuthorizationEngineConfig{}, "rbac", "", rbac, ""},
		{"a connection on rbac", rbac, "", "pdp-1", rbac, "only for authorizationEngine authzen_pdp"},
		{"an unknown engine", rbac, "opa", "", rbac, "authorizationEngine must be rbac or authzen_pdp"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := authorizationEngineOf(tc.current, tc.engine, tc.pdpConn)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func (s *ResourceToolsTestSuite) TestListAPIPermissions() {
	// The API's own actions come back over two pages.
	s.resources.On("GetActionList", mock.Anything, toolOrdersRS, (*string)(nil), providers.ActionKind(""), 100, 0).
		Return(&ActionList{TotalResults: 2, Actions: []providers.Action{
			{Name: "Read", Permission: "orders:read"}}}, (*tidcommon.ServiceError)(nil)).Once()
	s.resources.On("GetActionList", mock.Anything, toolOrdersRS, (*string)(nil), providers.ActionKind(""), 100, 1).
		Return(&ActionList{TotalResults: 2, Actions: []providers.Action{
			{Name: "Cancel", Permission: "orders:cancel"}}}, (*tidcommon.ServiceError)(nil)).Once()
	s.resources.On("GetAllResourceList", mock.Anything, toolOrdersRS).Return([]providers.Resource{
		{ID: "res-refunds", Name: "Refunds", Permission: "orders:refunds"}}, (*tidcommon.ServiceError)(nil)).Once()
	s.resources.On("GetActionList", mock.Anything, toolOrdersRS, mock.MatchedBy(func(id *string) bool {
		return id != nil && *id == "res-refunds"
	}), providers.ActionKind(""), 100, 0).Return(&ActionList{Actions: []providers.Action{
		{Name: "Issue", Permission: "orders:refunds:issue"}}}, (*tidcommon.ServiceError)(nil)).Once()

	var out resourceServerPermissionsMCPResponse
	s.structured(s.call("list_resource_server_permissions", map[string]any{"resourceServer": toolOrdersAPI}), &out)
	s.Equal("Orders", out.Name)
	permissions := make([]string, 0, len(out.Permissions))
	for _, p := range out.Permissions {
		permissions = append(permissions, p.Permission)
	}
	s.Equal([]string{"orders:cancel", "orders:read", "orders:refunds", "orders:refunds:issue"}, permissions)
}

func (s *ResourceToolsTestSuite) TestListResourceServers_InAProject() {
	s.Run("paged through the project's listing", func() {
		s.resources.On("GetResourceServerListByProject", mock.Anything, "p-1", "", 30, 0).Return(
			&ResourceServerList{TotalResults: 4, ResourceServers: []providers.ResourceServer{
				{Name: "Leave", Identifier: "https://api.example.com/leave", OUID: "ou-sys", ProjectID: "p-1",
					Type: providers.ResourceServerTypeAPI}}}, (*tidcommon.ServiceError)(nil)).Once()
		var out resourceServerListMCPResponse
		s.structured(s.call("list_resource_servers", map[string]any{"projectId": "p-1"}), &out)
		s.Equal(4, out.TotalResults)
		s.Equal([]resourceServerMCPItem{{ResourceServer: "https://api.example.com/leave", Name: "Leave",
			Type: "API", OUID: "ou-sys", ProjectID: "p-1"}}, out.ResourceServers)
		s.resources.AssertNotCalled(s.T(), "GetResourceServerList", mock.Anything, mock.Anything, mock.Anything)
	})

	s.Run("a search reads every page of the project's listing", func() {
		s.connect(true)
		s.resources.On("GetResourceServerListByProject", mock.Anything, "p-1", "", 100, 0).Return(
			&ResourceServerList{TotalResults: 2, ResourceServers: []providers.ResourceServer{
				{Name: "Leave", Identifier: "https://api.example.com/leave", ProjectID: "p-1",
					Type: providers.ResourceServerTypeAPI}}}, (*tidcommon.ServiceError)(nil)).Once()
		s.resources.On("GetResourceServerListByProject", mock.Anything, "p-1", "", 100, 1).Return(
			&ResourceServerList{TotalResults: 2, ResourceServers: []providers.ResourceServer{
				{Name: "Chat", Identifier: "https://chat.example.com/mcp", ProjectID: "p-1",
					Type: providers.ResourceServerTypeMCP}}}, (*tidcommon.ServiceError)(nil)).Once()
		var out resourceServerListMCPResponse
		s.structured(s.call("list_resource_servers", map[string]any{"projectId": "p-1", "type": "MCP"}), &out)
		s.Equal(1, out.TotalResults)
		s.Equal("Chat", out.ResourceServers[0].Name)
	})

	s.Run("a project the service refuses", func() {
		s.connect(true)
		s.resources.On("GetResourceServerListByProject", mock.Anything, "p-1", "", 30, 0).Return(
			(*ResourceServerList)(nil), &tidcommon.InternalServerError).Once()
		s.Contains(s.errorText(s.call("list_resource_servers", map[string]any{"projectId": "p-1"})),
			"failed to list resource servers")
	})
}

func (s *ResourceToolsTestSuite) TestListResourceServers_InAnOrganizationUnit() {
	s.resources.On("GetResourceServerListByOUID", mock.Anything, "ou-1", 30, 0).Return(
		&ResourceServerList{TotalResults: 2, ResourceServers: []providers.ResourceServer{
			{Name: "Orders", Identifier: "https://api.example.com/orders", OUID: "ou-1",
				Type: providers.ResourceServerTypeAPI, IsOwnedByOU: new(true)},
			{Name: "Billing", Identifier: "https://api.example.com/billing", OUID: "ou-1",
				Type: providers.ResourceServerTypeAPI, IsOwnedByOU: new(false)}}},
		(*tidcommon.ServiceError)(nil)).Once()

	var out resourceServerListMCPResponse
	s.structured(s.call("list_resource_servers", map[string]any{"ouId": "ou-1"}), &out)

	s.Equal(2, out.TotalResults)
	s.Equal([]resourceServerMCPItem{
		{ResourceServer: "https://api.example.com/orders", Name: "Orders", Type: "API", OUID: "ou-1"},
		{ResourceServer: "https://api.example.com/billing", Name: "Billing", Type: "API", OUID: "ou-1",
			Shared: true},
	}, out.ResourceServers)
	s.resources.AssertNotCalled(s.T(), "GetResourceServerList", mock.Anything, mock.Anything, mock.Anything)
}

// list_resource_servers pages through the resource service only where it can page, and
// list_resource_server_permissions returns every permission.
func (s *ResourceToolsTestSuite) TestResourceServerListsPageOnlyThroughTheService() {
	s.resources.On("GetResourceServerList", mock.Anything, 1, 1).Return(&ResourceServerList{
		TotalResults: 3, ResourceServers: []providers.ResourceServer{{Name: "B", Identifier: "https://b"}}},
		(*tidcommon.ServiceError)(nil)).Once()
	var apis resourceServerListMCPResponse
	s.structured(s.call("list_resource_servers", map[string]any{"limit": 1, "offset": 1}), &apis)
	s.Equal(3, apis.TotalResults)
	s.Equal([]resourceServerMCPItem{{ResourceServer: "https://b", Name: "B", Type: "CUSTOM"}}, apis.ResourceServers)
	s.Contains(s.errorText(s.call("list_resource_servers", map[string]any{"name": "orders", "limit": 1})),
		"returns every match")

	s.resources.On("GetActionList", mock.Anything, toolOrdersRS, (*string)(nil), providers.ActionKind(""), 100, 0).
		Return(&ActionList{TotalResults: 3, Actions: []providers.Action{
			{Name: "Cancel", Permission: "orders:cancel"}, {Name: "Read", Permission: "orders:read"},
			{Name: "Refund", Permission: "orders:refund"}}}, (*tidcommon.ServiceError)(nil)).Once()
	s.resources.On("GetAllResourceList", mock.Anything, toolOrdersRS).
		Return([]providers.Resource{}, (*tidcommon.ServiceError)(nil)).Once()
	var permissions resourceServerPermissionsMCPResponse
	s.structured(s.call("list_resource_server_permissions", map[string]any{"resourceServer": toolOrdersAPI}),
		&permissions)
	s.Equal(3, permissions.TotalResults)
	s.Equal([]resourceServerPermissionMCPItem{{Permission: "orders:cancel", Name: "Cancel"},
		{Permission: "orders:read", Name: "Read"}, {Permission: "orders:refund", Name: "Refund"}},
		permissions.Permissions)

	s.Contains(s.errorText(s.call("list_resource_servers", map[string]any{"offset": -1})), "offset 0 or more")
}

func (s *ResourceToolsTestSuite) TestListResourceServers() {
	s.resources.On("GetResourceServerList", mock.Anything, 100, 0).Return(&ResourceServerList{
		TotalResults: 3, ResourceServers: []providers.ResourceServer{
			{Name: "Orders", Identifier: toolOrdersAPI, OUID: "ou-1"},
			{Name: "System", Identifier: "https://localhost:8090/mcp", OUID: "ou-1"},
		}}, (*tidcommon.ServiceError)(nil)).Once()
	s.resources.On("GetResourceServerList", mock.Anything, 100, 2).Return(&ResourceServerList{
		TotalResults: 3, ResourceServers: []providers.ResourceServer{
			{Name: "Refund Orders", Identifier: "https://api.example.com/refunds", OUID: "ou-1"},
		}}, (*tidcommon.ServiceError)(nil)).Once()

	var out resourceServerListMCPResponse
	s.structured(s.call("list_resource_servers", map[string]any{"name": "ORDERS"}), &out)
	s.Equal(2, out.TotalResults, "the name matches in any case, across every page")
	s.Equal([]resourceServerMCPItem{{ResourceServer: toolOrdersAPI, Name: "Orders", Type: "CUSTOM", OUID: "ou-1"},
		{ResourceServer: "https://api.example.com/refunds", Name: "Refund Orders", Type: "CUSTOM", OUID: "ou-1"}},
		out.ResourceServers)
}

// An MCP server is listed with its type, type filters the list, and its permissions say whether each is
// for a tool or a resource.
func (s *ResourceToolsTestSuite) TestMCPServers() {
	const mcpServer = "https://mcp.example.com/mcp"
	s.resources.On("GetResourceServerList", mock.Anything, 100, 0).Return(&ResourceServerList{
		TotalResults: 2, ResourceServers: []providers.ResourceServer{
			{Name: "Orders", Identifier: toolOrdersAPI, Type: providers.ResourceServerTypeAPI},
			{Name: "Messaging", Identifier: mcpServer, Type: providers.ResourceServerTypeMCP},
		}}, (*tidcommon.ServiceError)(nil)).Once()
	var listed resourceServerListMCPResponse
	s.structured(s.call("list_resource_servers", map[string]any{"type": "MCP"}), &listed)
	s.Equal([]resourceServerMCPItem{{ResourceServer: mcpServer, Name: "Messaging", Type: "MCP"}},
		listed.ResourceServers)
	s.Contains(s.errorText(s.call("list_resource_servers", map[string]any{"type": "MCP", "limit": 1})),
		"returns every match")

	s.resources.On("GetActionList", mock.Anything, "rs-mcp", (*string)(nil), providers.ActionKind(""), 100, 0).
		Return(&ActionList{TotalResults: 2, Actions: []providers.Action{
			{Name: "Send Message", Permission: "send-message", Kind: providers.ActionKindTool},
			{Name: "Inbox", Permission: "inbox", Kind: providers.ActionKindResource}}},
			(*tidcommon.ServiceError)(nil)).Once()
	s.resources.On("GetAllResourceList", mock.Anything, "rs-mcp").
		Return([]providers.Resource{}, (*tidcommon.ServiceError)(nil)).Once()
	var permissions resourceServerPermissionsMCPResponse
	s.structured(s.call("list_resource_server_permissions", map[string]any{"resourceServer": mcpServer}),
		&permissions)
	s.Equal("MCP", permissions.Type)
	s.Equal([]resourceServerPermissionMCPItem{{Permission: "inbox", Name: "Inbox", Kind: "resource"},
		{Permission: "send-message", Name: "Send Message", Kind: "tool"}}, permissions.Permissions)

	s.Contains(s.errorText(s.call("list_resource_servers", map[string]any{"type": "GRPC"})), "type")
}
