// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// WithoutOptions removes the export options from the schema of an export request, which a tool
// answers without: the options are for the management API key and the export itself, not for a caller
// naming resources.
func WithoutOptions(schema *jsonschema.Schema) {
	if schema != nil {
		delete(schema.Properties, "options")
	}
}

// RegisterMCPTools registers the export as an MCP tool that answers as POST /export does.
func RegisterMCPTools(server *mcp.Server, service ExportServiceInterface) {
	inputSchema, err := jsonschema.For[ExportRequest](nil)
	if err != nil {
		// As mcp.AddTool does for an input it cannot describe: a programming error found at start-up.
		panic(fmt.Sprintf("export_configuration: cannot describe the input: %v", err))
	}
	WithoutOptions(inputSchema)
	mcp.AddTool(server, &mcp.Tool{
		InputSchema: inputSchema,
		Name:        "export_configuration",
		Description: `Export resources as declarative YAML, as POST /export does: the resources named by ID, or ` +
			`"*" for every resource of a type, or with projectId every resource of that type in the project. ` +
			`On a control plane values are written as references; elsewhere ` +
			`environment_variables carries the values the YAML refers to, secrets included, so do not repeat it ` +
			`back to the user.`,
		// It changes nothing, but it is not marked read-only: a client runs read-only tools without asking,
		// and an export outside a control plane returns secret values.
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ExportRequest) (
		*mcp.CallToolResult, *JSONExportResponse, error) {
		in.Options = nil
		exported, svcErr := service.ExportResources(ctx, &in)
		if svcErr != nil {
			reason := svcErr.ErrorDescription.String()
			if reason == "" {
				reason = svcErr.Error.String()
			}
			return nil, nil, fmt.Errorf("failed to export: %s (%s)", reason, svcErr.Code)
		}
		answer := &JSONExportResponse{Resources: buildCombinedResources(exported.Files)}
		if exported.EnvFile != nil {
			answer.EnvironmentVariables = exported.EnvFile.Content
		}
		return nil, answer, nil
	})
}
