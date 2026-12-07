// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	"context"
	"fmt"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/system/mcp/tool"
)

// flowTools provides MCP tools for managing authentication flows.
type flowTools struct {
	flowService FlowMgtServiceInterface
}

// registerMCPTools registers all flow tools with the MCP server.
func registerMCPTools(server *mcp.Server, flowService FlowMgtServiceInterface) {
	tools := &flowTools{
		flowService: flowService,
	}

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_flows",
		Description: `List available flows. Supports optional filtering by flow_type.

Behavior:
- With project_id, lists only the flows of the project. A project that does not exist has no flows.
- Without project_id, a Control Plane where projects are optional leaves out the flows of projects, unless
  include_all is set.`,
		InputSchema: getListFlowsSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:        "List Flows",
			ReadOnlyHint: true,
		},
	}, tools.listFlows)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_flow_by_handle",
		Description: `Retrieve a complete definition of a flow by its handle (human-readable identifier).`,
		InputSchema: getFlowByHandleSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:        "Get Flow by Handle",
			ReadOnlyHint: true,
		},
	}, tools.getFlowByHandle)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_flow_by_id",
		Description: `Retrieve a complete definition of a flow by its unique ID (UUID).`,
		InputSchema: getFlowByIDSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:        "Get Flow by ID",
			ReadOnlyHint: true,
		},
	}, tools.getFlowByID)

	mcp.AddTool(server, &mcp.Tool{
		Name: "create_flow",
		Description: `Create a new authentication or registration flow.

Prerequisites:
- For SMS/Email OTP: Must create notification sender first using create_notification_sender if not already available.
- Review existing similar flows by get_flow_by_handle to understand patterns and node structures

Key Requirements:
- Handle: Lowercase alphanumeric, dashes/underscores allowed (not at start/end). Unique per flow type.
- Owner: Give ouId, projectId, or both. projectId is required where the deployment requires projects.
  With only projectId, the flow is placed in the system organization unit. With both, the organization
  unit must belong to the project.
- Structure: Must include START and END nodes with at least one functional node in between.
- Node types: START, END, TASK_EXECUTION, PROMPT.
- PROMPT nodes: Require 'meta.components' array for UI rendering.
- Transitions: Use onSuccess/onFailure node IDs to define the path.`,
		InputSchema: getCreateFlowSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Create Flow",
			DestructiveHint: new(false),
			IdempotentHint:  false,
		},
	}, tools.createFlow)

	mcp.AddTool(server, &mcp.Tool{
		Name: "update_flow",
		Description: `Update an existing flow definition (full replacement for updateable fields).

Provide the COMPLETE flow object to update the flow. Use get_flow_by_handle first to get current state (including ID).

Workflow:
1. Use get_flow_by_handle to get current flow
2. Modify name and/or nodes as needed
3. Send the complete updated object back

Flow versions are automatically tracked. Updating creates a new version.`,
		InputSchema: getUpdateFlowSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Update Flow",
			DestructiveHint: new(true),
			IdempotentHint:  true,
		},
	}, tools.updateFlow)
}

// ListFlows handles the list_flows tool call.
func (t *flowTools) listFlows(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input listFlowsInput,
) (*mcp.CallToolResult, flowListOutput, error) {
	limit := input.Limit
	if limit <= 0 {
		limit = 30
	}

	flowType := providers.FlowType(input.FlowType)

	var listResponse *FlowListResponse
	var svcErr *tidcommon.ServiceError
	if input.ProjectID != "" {
		listResponse, svcErr = t.flowService.ListFlowsByProject(ctx, input.ProjectID, "", flowType, limit, input.Offset)
	} else {
		listResponse, svcErr = t.flowService.ListOrganizationFlows(ctx, limit, input.Offset, flowType, input.IncludeAll)
	}
	if svcErr != nil {
		return nil, flowListOutput{}, fmt.Errorf("failed to list flows: %s", svcErr.ErrorDescription)
	}

	return nil, flowListOutput{
		TotalCount: listResponse.TotalResults,
		Flows:      listResponse.Flows,
	}, nil
}

// GetFlowByHandle handles the get_flow_by_handle tool call.
func (t *flowTools) getFlowByHandle(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input getFlowByHandleInput,
) (*mcp.CallToolResult, *providers.CompleteFlowDefinition, error) {
	flowType := providers.FlowType(input.FlowType)

	flow, svcErr := t.flowService.GetFlowByHandle(ctx, input.Handle, flowType)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get flow by handle: %s", svcErr.ErrorDescription)
	}

	return nil, flow, nil
}

// GetFlowByID handles the get_flow_by_id tool call.
func (t *flowTools) getFlowByID(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input tool.IDInput,
) (*mcp.CallToolResult, *providers.CompleteFlowDefinition, error) {
	flow, svcErr := t.flowService.GetFlow(ctx, input.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get flow: %s", svcErr.ErrorDescription)
	}

	return nil, flow, nil
}

// CreateFlow handles the create_flow tool call.
func (t *flowTools) createFlow(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input FlowDefinition,
) (*mcp.CallToolResult, *providers.CompleteFlowDefinition, error) {
	createdFlow, svcErr := t.flowService.CreateFlow(ctx, &input)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to create flow: %s", svcErr.ErrorDescription)
	}

	return nil, createdFlow, nil
}

// UpdateFlow handles the update_flow tool call.
func (t *flowTools) updateFlow(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input updateFlowInput,
) (*mcp.CallToolResult, *providers.CompleteFlowDefinition, error) {
	// Get current flow to retrieve immutable fields (handle, flowType)
	currentFlow, svcErr := t.flowService.GetFlow(ctx, input.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get flow: %s", svcErr.ErrorDescription)
	}

	// Build update definition with immutable fields preserved and input fields replaced
	updateDef := &FlowDefinition{
		Handle:       currentFlow.Handle,
		FlowType:     currentFlow.FlowType,
		OUID:         currentFlow.OUID,
		Name:         input.Name,
		Nodes:        input.Nodes,
		Interceptors: input.Interceptors,
	}

	updatedFlow, svcErr := t.flowService.UpdateFlow(ctx, input.ID, updateDef)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update flow: %s", svcErr.ErrorDescription)
	}

	return nil, updatedFlow, nil
}

// getListFlowsSchema generates the schema for list_flows tool.
func getListFlowsSchema() *jsonschema.Schema {
	return tool.GenerateSchema[listFlowsInput](
		tool.WithEnum("", "flow_type",
			[]string{string(providers.FlowTypeAuthentication), string(providers.FlowTypeRegistration)}),
		tool.WithDefault("", "limit", 30),
		tool.WithDefault("", "offset", 0),
	)
}

// getFlowByHandleSchema generates the schema for get_flow_by_handle tool.
func getFlowByHandleSchema() *jsonschema.Schema {
	return tool.GenerateSchema[getFlowByHandleInput](
		tool.WithEnum("", "flow_type",
			[]string{string(providers.FlowTypeAuthentication), string(providers.FlowTypeRegistration)}),
		tool.WithRequired("", "handle", "flow_type"),
	)
}

// getFlowByIDSchema generates the schema for get_flow_by_id tool.
func getFlowByIDSchema() *jsonschema.Schema {
	return tool.GenerateSchema[tool.IDInput](
		tool.WithRequired("", "id"),
	)
}

// getCreateFlowSchema generates the schema for create_flow tool.
func getCreateFlowSchema() *jsonschema.Schema {
	return tool.GenerateSchema[FlowDefinition](
		tool.WithEnum("", "flowType",
			[]string{string(providers.FlowTypeAuthentication), string(providers.FlowTypeRegistration)}),
	)
}

// getUpdateFlowSchema generates the schema for update_flow tool.
func getUpdateFlowSchema() *jsonschema.Schema {
	return tool.GenerateSchema[updateFlowInput](
		tool.WithRequired("", "id", "name", "nodes"),
	)
}
