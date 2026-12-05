// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// A caller who may change resource servers but not view them makes the same changes through the MCP tools as
// through the API: changing a resource server, its permissions and deleting it need only the permission to make
// the change.
func (ts *ControlPlaneTestSuite) TestResourceServerToolsNeedOnlyTheChangePermission() {
	identifier := fmt.Sprintf("https://cp-rs-tools-%d.example.com/orders", time.Now().UnixNano())
	id, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name: unique("CP resource server tools"), Identifier: identifier, OUID: ts.ouID}, nil)
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if found, err := testutils.GetResourceServerByIdentifier(identifier); err == nil && found != "" {
			_ = testutils.DeleteResourceServerWithChildren(found)
		}
	})
	token := ts.harnessToken(testutils.MCPResourceServerChangeTokenEnv)

	ts.Contains(ts.callMCPTool(token, "get_resource_server", map[string]any{"id": id}), `"isError":true`,
		"the token may not view resource servers")

	message := ts.callMCPTool(token, "update_resource_server", map[string]any{"id": id,
		"description": "Changed without view"})
	ts.NotContains(message, `"isError":true`, message)
	ts.Contains(message, "Changed without view")

	message = ts.callMCPTool(token, "update_resource_server_permissions", map[string]any{
		"resourceServer": identifier, "add": []string{"orders:read", "orders:write"}})
	ts.NotContains(message, `"isError":true`, message)
	ts.Contains(message, `"orders:write"`)

	message = ts.callMCPTool(token, "update_resource_server_permissions", map[string]any{
		"resourceServer": identifier, "remove": []string{"orders"}})
	ts.NotContains(message, `"isError":true`, message)

	message = ts.callMCPTool(token, "delete_resource_server", map[string]any{"id": id})
	ts.NotContains(message, `"isError":true`, message)
	_, err = testutils.GetResourceServerByIdentifier(identifier)
	ts.Error(err, "the resource server must be gone")
}
