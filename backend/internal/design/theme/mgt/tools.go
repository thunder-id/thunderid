// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/mcp/tool"
)

type themeTools struct {
	themeMgtService ThemeMgtServiceInterface
}

// themeSummary is the MCP list-response item. It omits the raw theme JSON blob
// so the output schema is derivable without json.RawMessage (which the schema
// generator misidentifies as an array of bytes).
type themeSummary struct {
	ID          string `json:"id"`
	Handle      string `json:"handle"`
	DisplayName string `json:"displayName"`
	Description string `json:"description,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	IsReadOnly  bool   `json:"isReadOnly"`
	CreatedAt   string `json:"createdAt,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// themeListMCPInput is the MCP list tool input.
type themeListMCPInput struct {
	ProjectID  string `json:"projectId,omitempty" jsonschema:"Project ID. Lists only its themes."`
	IncludeAll bool   `json:"includeAll,omitempty" jsonschema:"Without projectId, also list the themes of projects."`
}

// themeListMCPResponse is the MCP list tool output.
type themeListMCPResponse struct {
	TotalResults int            `json:"totalResults"`
	Themes       []themeSummary `json:"themes"`
}

// themeDetailMCPResponse is the MCP get tool output. The Theme config field is
// typed as map[string]interface{} so the schema generator emits {"type":"object"}
// instead of the array-of-bytes schema that json.RawMessage would produce, or
// the empty schema {} that interface{} would produce (both rejected by Claude).
type themeDetailMCPResponse struct {
	ID          string                 `json:"id"`
	Handle      string                 `json:"handle"`
	DisplayName string                 `json:"displayName"`
	Description string                 `json:"description,omitempty"`
	ProjectID   string                 `json:"projectId,omitempty"`
	Theme       map[string]interface{} `json:"theme,omitempty"`
	IsReadOnly  bool                   `json:"isReadOnly"`
	CreatedAt   string                 `json:"createdAt,omitempty"`
	UpdatedAt   string                 `json:"updatedAt,omitempty"`
}

// registerMCPTools registers all theme MCP tools with the server.
func registerMCPTools(server *mcp.Server, themeMgtService ThemeMgtServiceInterface) {
	tools := &themeTools{themeMgtService: themeMgtService}

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_themes",
		Description: `List all themes with summary information (ID, handle, display name). ` +
			`Pass projectId to list only the themes of a project. ` +
			`Without it, a Control Plane where projects are optional lists only the themes outside projects, ` +
			`unless includeAll is set. ` +
			`Use get_theme_by_id to retrieve full color and typography configuration for a specific theme.`,
		Annotations: &mcp.ToolAnnotations{
			Title:        "List Themes",
			ReadOnlyHint: true,
		},
	}, tools.listThemes)

	mcp.AddTool(server, &mcp.Tool{
		Name:        "get_theme_by_id",
		Description: `Retrieve full details of a theme by ID including color schemes and typography configuration.`,
		Annotations: &mcp.ToolAnnotations{
			Title:        "Get Theme by ID",
			ReadOnlyHint: true,
		},
	}, tools.getThemeByID)
}

// listThemes handles the list_themes tool call.
func (t *themeTools) listThemes(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input themeListMCPInput,
) (*mcp.CallToolResult, *themeListMCPResponse, error) {
	var summaries []themeSummary
	var totalResults int
	offset := 0

	for {
		var resp *ThemeList
		var svcErr *tidcommon.ServiceError
		if input.ProjectID != "" {
			resp, svcErr = t.themeMgtService.GetThemeListByProject(ctx, input.ProjectID, serverconst.MaxPageSize,
				offset)
		} else {
			resp, svcErr = t.themeMgtService.GetOrganizationThemeList(ctx, serverconst.MaxPageSize, offset,
				input.IncludeAll)
		}
		if svcErr != nil {
			return nil, nil, fmt.Errorf("failed to list themes: %s", svcErr.ErrorDescription)
		}
		if offset == 0 {
			totalResults = resp.TotalResults
		}
		for _, th := range resp.Themes {
			summaries = append(summaries, themeSummary{
				ID:          th.ID,
				Handle:      th.Handle,
				DisplayName: th.DisplayName,
				Description: th.Description,
				ProjectID:   th.ProjectID,
				IsReadOnly:  th.IsReadOnly,
				CreatedAt:   th.CreatedAt,
				UpdatedAt:   th.UpdatedAt,
			})
		}
		offset += len(resp.Themes)
		if offset >= totalResults || len(resp.Themes) == 0 {
			break
		}
	}

	return nil, &themeListMCPResponse{
		TotalResults: totalResults,
		Themes:       summaries,
	}, nil
}

// getThemeByID handles the get_theme_by_id tool call.
func (t *themeTools) getThemeByID(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	input tool.IDInput,
) (*mcp.CallToolResult, *themeDetailMCPResponse, error) {
	theme, svcErr := t.themeMgtService.GetTheme(ctx, input.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get theme: %s", svcErr.ErrorDescription)
	}

	detail := &themeDetailMCPResponse{
		ID:          theme.ID,
		Handle:      theme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		ProjectID:   theme.ProjectID,
		IsReadOnly:  theme.IsReadOnly,
		CreatedAt:   theme.CreatedAt,
		UpdatedAt:   theme.UpdatedAt,
	}

	if len(theme.Theme) > 0 {
		var themeConfig map[string]interface{}
		if err := json.Unmarshal(theme.Theme, &themeConfig); err != nil {
			return nil, nil, fmt.Errorf("failed to parse theme config: %w", err)
		}
		detail.Theme = themeConfig
	}

	return nil, detail, nil
}
