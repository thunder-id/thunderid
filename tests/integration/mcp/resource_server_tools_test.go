// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mcp

import (
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// resourceServerToolsServer is a resource server as the resource server tools return it.
type resourceServerToolsServer struct {
	ID               string `json:"id"`
	ResourceServer   string `json:"resourceServer"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Type             string `json:"type"`
	OUID             string `json:"ouId"`
	ReadOnly         bool   `json:"readOnly"`
	TotalPermissions int    `json:"totalPermissions"`
	Permissions      []struct {
		Resource    string `json:"resource"`
		Permissions []struct {
			Permission string `json:"permission"`
			Kind       string `json:"kind"`
		} `json:"permissions"`
	} `json:"permissions"`
}

// permissionsOf returns every permission a resource server offers, resources included, with each one's kind.
func permissionsOf(server resourceServerToolsServer) map[string]string {
	permissions := map[string]string{}
	for _, group := range server.Permissions {
		if group.Resource != "" {
			permissions[group.Resource] = ""
		}
		for _, p := range group.Permissions {
			permissions[p.Permission] = p.Kind
		}
	}
	return permissions
}

// deleteResourceServerAtEnd deletes the resource server with the identifier when the test ends, if it exists.
func (ts *MCPTestSuite) deleteResourceServerAtEnd(identifier string) {
	ts.T().Cleanup(func() {
		if id, err := testutils.GetResourceServerByIdentifier(identifier); err == nil && id != "" {
			_ = testutils.DeleteResourceServerWithChildren(id)
		}
	})
}

// The resource server tools carry an API through its life over MCP: register it with its permissions, read it
// back, rename it, add and remove permissions, the resource service running its action deletion system flow,
// remove a resource with everything beneath it, and delete it once it has none left.
func (ts *MCPTestSuite) TestResourceServerTools_APILifecycle() {
	token := ts.mcpScopedAdminToken()
	identifier := fmt.Sprintf("https://mcp-rs-tools-%d.example.com/orders", time.Now().UnixNano())
	ts.deleteResourceServerAtEnd(identifier)

	result, raw := ts.callMCPTool(token, "register_resource_server", map[string]any{
		"name": "MCP Resource Server Tools Orders", "identifier": identifier, "type": "API", "ouId": ts.ouID,
		"permissions": []string{"orders:read", "orders:write", "refund"},
	})
	var registered resourceServerToolsServer
	ts.decodeToolResult(result, raw, &registered)
	ts.Require().NotEmpty(registered.ID)
	ts.Equal("API", registered.Type)
	ts.Equal(ts.ouID, registered.OUID)
	ts.Equal(map[string]string{"orders": "", "orders:read": "", "orders:write": "", "refund": ""},
		permissionsOf(registered), raw)

	result, raw = ts.callMCPTool(token, "get_resource_server", map[string]any{"resourceServer": identifier})
	var read resourceServerToolsServer
	ts.decodeToolResult(result, raw, &read)
	ts.Equal(registered.ID, read.ID)
	ts.Equal(4, read.TotalPermissions, raw)

	result, raw = ts.callMCPTool(token, "update_resource_server", map[string]any{
		"id": registered.ID, "name": "MCP Resource Server Tools Orders v2", "description": "Orders",
	})
	var renamed struct {
		ResourceServer resourceServerToolsServer `json:"resourceServer"`
	}
	ts.decodeToolResult(result, raw, &renamed)
	ts.Equal("MCP Resource Server Tools Orders v2", renamed.ResourceServer.Name)
	ts.Equal("Orders", renamed.ResourceServer.Description)
	ts.Equal(identifier, renamed.ResourceServer.ResourceServer, "an identifier not given is kept")

	result, raw = ts.callMCPTool(token, "update_resource_server_permissions", map[string]any{
		"resourceServer": identifier, "add": []string{"orders:refund", "orders:read"}, "remove": []string{"refund"},
	})
	var changed struct {
		ResourceServer resourceServerToolsServer `json:"resourceServer"`
		Added          []string                  `json:"added"`
		Removed        []string                  `json:"removed"`
		Unchanged      []string                  `json:"unchanged"`
		Notice         string                    `json:"notice"`
	}
	ts.decodeToolResult(result, raw, &changed)
	ts.Equal([]string{"orders:refund"}, changed.Added)
	ts.Equal([]string{"refund"}, changed.Removed)
	ts.Equal([]string{"orders:read"}, changed.Unchanged)
	ts.Contains(changed.Notice, "revokes the tokens that carried it", "a data plane removal says what it revoked")
	ts.Equal(map[string]string{"orders": "", "orders:read": "", "orders:write": "", "orders:refund": ""},
		permissionsOf(changed.ResourceServer), raw)

	refused := ts.requireToolError(token, "delete_resource_server", map[string]any{"resourceServer": identifier})
	ts.Contains(refused, "still has 4 permissions")

	result, raw = ts.callMCPTool(token, "update_resource_server_permissions", map[string]any{
		"id": registered.ID, "remove": []string{"orders"},
	})
	changed.Removed = nil
	ts.decodeToolResult(result, raw, &changed)
	ts.ElementsMatch([]string{"orders:read", "orders:write", "orders:refund", "orders"}, changed.Removed)
	ts.Equal(0, changed.ResourceServer.TotalPermissions, raw)

	result, raw = ts.callMCPTool(token, "delete_resource_server", map[string]any{"resourceServer": identifier})
	var deleted struct {
		Deleted bool `json:"deleted"`
	}
	ts.decodeToolResult(result, raw, &deleted)
	ts.True(deleted.Deleted)
	_, err := testutils.GetResourceServerByIdentifier(identifier)
	ts.Error(err, "the resource server must be gone")
}

// An MCP server is registered with its tools and resources by name, each kept as its kind, and the tools
// refuse what the server can't hold, reporting every problem at once.
func (ts *MCPTestSuite) TestResourceServerTools_MCPServer() {
	token := ts.mcpScopedAdminToken()
	identifier := fmt.Sprintf("https://mcp-rs-tools-%d.example.com/mcp", time.Now().UnixNano())
	ts.deleteResourceServerAtEnd(identifier)

	refused := ts.requireToolError(token, "register_resource_server", map[string]any{
		"name": "MCP Resource Server Tools Chat", "identifier": "chat-server", "type": "MCP", "ouId": ts.ouID,
		"tools": []string{"send:message"},
	})
	ts.Contains(refused, "http or https URL")
	ts.Contains(refused, "contains the delimiter")

	result, raw := ts.callMCPTool(token, "register_resource_server", map[string]any{
		"name": "MCP Resource Server Tools Chat", "identifier": identifier, "type": "MCP", "ouId": ts.ouID,
		"tools": []string{"send_message", "list_messages"}, "resources": []string{"inbox"},
	})
	var registered resourceServerToolsServer
	ts.decodeToolResult(result, raw, &registered)
	ts.Equal("MCP", registered.Type)
	ts.Equal(map[string]string{"send_message": "tool", "list_messages": "tool", "inbox": "resource"},
		permissionsOf(registered), raw)

	result, raw = ts.callMCPTool(token, "list_resource_server_permissions", map[string]any{
		"resourceServer": identifier})
	var listed struct {
		TotalResults int `json:"totalResults"`
	}
	ts.decodeToolResult(result, raw, &listed)
	ts.Equal(3, listed.TotalResults, raw)

	refused = ts.requireToolError(token, "update_resource_server_permissions", map[string]any{
		"resourceServer": identifier, "removeTools": []string{"inbox"}, "add": []string{"x"},
	})
	ts.Contains(refused, "isn't a tool of this MCP server")
	ts.Contains(refused, "not add and remove")

	result, raw = ts.callMCPTool(token, "update_resource_server_permissions", map[string]any{
		"resourceServer": identifier, "removeTools": []string{"list_messages"},
		"addResources": []string{"outbox"},
	})
	var changed struct {
		ResourceServer resourceServerToolsServer `json:"resourceServer"`
	}
	ts.decodeToolResult(result, raw, &changed)
	ts.Equal(map[string]string{"send_message": "tool", "inbox": "resource", "outbox": "resource"},
		permissionsOf(changed.ResourceServer), raw)
}
