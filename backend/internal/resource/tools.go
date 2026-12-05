// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/mcp/tool"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// resourceTools carries the services the resource server MCP tools call.
type resourceTools struct {
	resourceService ResourceServiceInterface
	// revokesOnRemoval is false on a server that issues no tokens, where a removal revokes nothing.
	revokesOnRemoval bool
}

// listResourceServerPermissionsMCPInput is the input of the list_resource_server_permissions tool.
//
//nolint:lll
type listResourceServerPermissionsMCPInput struct {
	ResourceServer string `json:"resourceServer" jsonschema:"Identifier of the resource server, an API or MCP server, such as https://api.example.com/orders or https://mcp.example.com/mcp"`
}

// listResourceServersMCPInput is the input of the list_resource_servers tool.
//
//nolint:lll
type listResourceServersMCPInput struct {
	Name      string `json:"name,omitempty" jsonschema:"Part of the resource server's name or identifier, in any case, such as orders"`
	Type      string `json:"type,omitempty" jsonschema:"Kind of resource server to list: API, MCP (an MCP server) or CUSTOM"`
	ProjectID string `json:"projectId,omitempty" jsonschema:"ID of a project, from list_projects, to list only the resource servers in that project"`
	OUID      string `json:"ouId,omitempty" jsonschema:"ID of an organization unit, to list the resource servers it owns and then the ones shared with it: the ones a role in that unit can grant. With projectId, only the project's resource servers that unit owns."`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum number of resource servers to return, at most 100, and 30 when not given. Only without name and type: a search returns every match."`
	Offset    int    `json:"offset,omitempty" jsonschema:"Number of resource servers to skip. Only without name and type."`
}

// getResourceServerMCPInput is the input of the get_resource_server tool.
//
//nolint:lll
type getResourceServerMCPInput struct {
	ResourceServer string `json:"resourceServer,omitempty" jsonschema:"Identifier of the resource server, such as https://api.example.com/orders or https://mcp.example.com/mcp"`
	ID             string `json:"id,omitempty" jsonschema:"ID of the resource server, instead of its identifier"`
}

// registerResourceServerMCPInput is the input of the register_resource_server tool.
//
//nolint:lll
type registerResourceServerMCPInput struct {
	Name                    string   `json:"name" jsonschema:"Name of the resource server, unique on this server, such as Orders API"`
	Identifier              string   `json:"identifier" jsonschema:"Identifier clients ask for tokens for, unique on this server. An MCP server's is its URL, such as https://mcp.example.com/mcp."`
	Description             string   `json:"description,omitempty" jsonschema:"What the resource server is"`
	Type                    string   `json:"type,omitempty" jsonschema:"API, MCP for an MCP server, or CUSTOM, the default"`
	Delimiter               string   `json:"delimiter,omitempty" jsonschema:"Character that separates the parts of a permission, one of . _ : - /. Defaults to the server's configured delimiter. Can't change later."`
	HierarchicalPermissions bool     `json:"hierarchicalPermissions,omitempty" jsonschema:"Whether granting a permission also grants the permissions beneath it, so orders grants orders:read. Can't change later."`
	OUID                    string   `json:"ouId,omitempty" jsonschema:"ID of the organization unit that owns the resource server. Defaults to the system organization unit."`
	ProjectID               string   `json:"projectId,omitempty" jsonschema:"ID of the project to register the resource server in, from list_projects. ouId must then be the system organization unit or one of the project's."`
	Permissions             []string `json:"permissions,omitempty" jsonschema:"For an API or custom resource server, the permissions it offers, such as orders:read and orders:write. The last part is the action, and the parts before it are resources."`
	Tools                   []string `json:"tools,omitempty" jsonschema:"For an MCP server, the names of the tools it checks a permission for, exactly as the MCP server names them, such as send_message"`
	Resources               []string `json:"resources,omitempty" jsonschema:"For an MCP server, the names of the MCP resources it checks a permission for. A name, not the resource's URI."`
}

// updateResourceServerMCPInput is the input of the update_resource_server tool.
//
//nolint:lll
type updateResourceServerMCPInput struct {
	ResourceServer      string  `json:"resourceServer,omitempty" jsonschema:"Current identifier of the resource server to change"`
	ID                  string  `json:"id,omitempty" jsonschema:"ID of the resource server to change, instead of its identifier"`
	Name                string  `json:"name,omitempty" jsonschema:"New name"`
	Description         *string `json:"description,omitempty" jsonschema:"New description. An empty string removes it."`
	Identifier          string  `json:"identifier,omitempty" jsonschema:"New identifier. Clients must then ask for tokens for the new one."`
	OUID                string  `json:"ouId,omitempty" jsonschema:"ID of the organization unit to move the resource server to"`
	ProjectID           string  `json:"projectId,omitempty" jsonschema:"ID of the project to move the resource server to, from list_projects"`
	AuthorizationEngine string  `json:"authorizationEngine,omitempty" jsonschema:"What decides a request's permissions: rbac, from the roles the caller holds, or authzen_pdp, an AuthZEN policy decision point"`
	PDPConnectionID     string  `json:"pdpConnectionId,omitempty" jsonschema:"ID of the AuthZEN PDP connection, with authorizationEngine authzen_pdp"`
}

// updateResourceServerPermissionsMCPInput is the input of the update_resource_server_permissions tool.
//
//nolint:lll
type updateResourceServerPermissionsMCPInput struct {
	ResourceServer  string   `json:"resourceServer,omitempty" jsonschema:"Identifier of the resource server"`
	ID              string   `json:"id,omitempty" jsonschema:"ID of the resource server, instead of its identifier"`
	Add             []string `json:"add,omitempty" jsonschema:"For an API or custom resource server, permissions to add, such as orders:refund"`
	Remove          []string `json:"remove,omitempty" jsonschema:"For an API or custom resource server, permissions to remove. A resource is removed with every permission beneath it."`
	AddTools        []string `json:"addTools,omitempty" jsonschema:"For an MCP server, names of tools to add"`
	RemoveTools     []string `json:"removeTools,omitempty" jsonschema:"For an MCP server, names of tools to remove"`
	AddResources    []string `json:"addResources,omitempty" jsonschema:"For an MCP server, names of MCP resources to add"`
	RemoveResources []string `json:"removeResources,omitempty" jsonschema:"For an MCP server, names of MCP resources to remove"`
	RemoveGroups    []string `json:"removeGroups,omitempty" jsonschema:"For an MCP server, groups of its tools and resources to remove, each with everything in it. get_resource_server lists a group as a resource."`
}

// deleteResourceServerMCPInput is the input of the delete_resource_server tool.
//
//nolint:lll
type deleteResourceServerMCPInput struct {
	ResourceServer string `json:"resourceServer,omitempty" jsonschema:"Identifier of the resource server to delete"`
	ID             string `json:"id,omitempty" jsonschema:"ID of the resource server to delete, instead of its identifier"`
}

// resourceServerMCPItem is one resource server in a list.
type resourceServerMCPItem struct {
	ResourceServer string `json:"resourceServer"`
	Name           string `json:"name"`
	Type           string `json:"type"`
	Description    string `json:"description,omitempty"`
	OUID           string `json:"ouId"`
	ProjectID      string `json:"projectId,omitempty"`
	Shared         bool   `json:"shared,omitempty"`
}

// resourceServerListMCPResponse is the list_resource_servers output.
type resourceServerListMCPResponse struct {
	TotalResults    int                     `json:"totalResults"`
	ResourceServers []resourceServerMCPItem `json:"resourceServers"`
}

// resourceServerPermissionMCPItem is one permission a resource server offers.
type resourceServerPermissionMCPItem struct {
	Permission  string `json:"permission"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Kind is tool or resource for a permission on an MCP server's tool or resource, and empty otherwise.
	Kind string `json:"kind,omitempty"`
}

// resourceServerPermissionsMCPResponse is the list_resource_server_permissions output.
type resourceServerPermissionsMCPResponse struct {
	ResourceServer string                            `json:"resourceServer"`
	Name           string                            `json:"name"`
	Type           string                            `json:"type"`
	TotalResults   int                               `json:"totalResults"`
	Permissions    []resourceServerPermissionMCPItem `json:"permissions"`
}

// resourceServerPermissionGroupMCPItem is the permissions on the resource server itself, or on one of its
// resources, which is a permission of its own.
type resourceServerPermissionGroupMCPItem struct {
	// Resource is the resource's permission, and empty for the permissions on the resource server itself.
	Resource    string                            `json:"resource,omitempty"`
	Name        string                            `json:"name,omitempty"`
	Description string                            `json:"description,omitempty"`
	Permissions []resourceServerPermissionMCPItem `json:"permissions"`
}

// resourceServerMCPDetails is one resource server with its permissions grouped by resource.
type resourceServerMCPDetails struct {
	ID                      string                                 `json:"id"`
	ResourceServer          string                                 `json:"resourceServer"`
	Name                    string                                 `json:"name"`
	Description             string                                 `json:"description,omitempty"`
	Type                    string                                 `json:"type"`
	Delimiter               string                                 `json:"delimiter"`
	HierarchicalPermissions bool                                   `json:"hierarchicalPermissions"`
	OUID                    string                                 `json:"ouId"`
	ProjectID               string                                 `json:"projectId,omitempty"`
	AuthorizationEngine     string                                 `json:"authorizationEngine"`
	PDPConnectionID         string                                 `json:"pdpConnectionId,omitempty"`
	ReadOnly                bool                                   `json:"readOnly"`
	TotalPermissions        int                                    `json:"totalPermissions"`
	Permissions             []resourceServerPermissionGroupMCPItem `json:"permissions"`
}

// updateResourceServerMCPResponse is the update_resource_server output.
type updateResourceServerMCPResponse struct {
	ResourceServer resourceServerMCPDetails `json:"resourceServer"`
	Notice         string                   `json:"notice,omitempty"`
}

// updateResourceServerPermissionsMCPResponse is the update_resource_server_permissions output.
type updateResourceServerPermissionsMCPResponse struct {
	ResourceServer resourceServerMCPDetails `json:"resourceServer"`
	Added          []string                 `json:"added"`
	Removed        []string                 `json:"removed"`
	// Unchanged lists what was asked to be added and was already there.
	Unchanged []string `json:"unchanged,omitempty"`
	Notice    string   `json:"notice,omitempty"`
}

// deleteResourceServerMCPResponse is the delete_resource_server output.
type deleteResourceServerMCPResponse struct {
	ID             string `json:"id"`
	ResourceServer string `json:"resourceServer"`
	Deleted        bool   `json:"deleted"`
}

// serverPermissions is what a resource server offers: its resources, and the actions on it and on each
// resource.
type serverPermissions struct {
	resources []providers.Resource
	// actions holds the actions by the ID of the resource they are on, and "" for the server's own.
	actions map[string][]providers.Action
}

// permissionAddition is a resource or an action to add to a resource server.
type permissionAddition struct {
	permission string
	handle     string
	// parent is the permission of the resource it goes under, and empty for the resource server itself.
	parent   string
	resource bool
	kind     providers.ActionKind
}

// permissionRemovals is what removing a set of permissions deletes, in the order it is deleted.
type permissionRemovals struct {
	actions []providers.Action
	// actionResource holds the ID of the resource each action is on, and "" for the server's own.
	actionResource map[string]string
	// resources are ordered deepest first, so a resource goes after everything beneath it.
	resources []providers.Resource
}

// revokingRemovalNotice describes what removing a permission does on a server that issues tokens. The
// resource service revokes the tokens carrying an action it deletes, but not those carrying a resource's own
// permission.
const revokingRemovalNotice = "Removing an action, including each one beneath a removed resource, revokes " +
	"the tokens that carried it. Tokens that carry a removed resource's own permission stay valid until they " +
	"expire."

// directRemovalNotice describes what removing a permission does on a server that issues no tokens, such as
// a control plane.
const directRemovalNotice = "This server issues no tokens, so removals are written directly, " +
	"without the token revocation a data plane performs."

// RegisterMCPTools registers the resource server MCP tools with the server. revokesOnRemoval is false on a
// server that issues no tokens, where a removal revokes nothing.
func RegisterMCPTools(server *mcp.Server, resourceService ResourceServiceInterface, revokesOnRemoval bool) {
	tools := &resourceTools{resourceService: resourceService, revokesOnRemoval: revokesOnRemoval}

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_resource_servers",
		Description: `Find the resource servers whose permissions roles grant: the APIs and MCP servers this ` +
			`server protects, such as "the orders API" or "our messaging MCP server". name matches part of a ` +
			`resource server's name or identifier in any case, type lists only APIs, MCP servers or custom ` +
			`ones, and projectId lists only a project's resource servers. ouId lists the resource servers an ` +
			`organization unit owns, then the ones shared with it, marked shared: a role in that unit can grant ` +
			`permissions only of these. Returns each one's identifier, which ` +
			`get_resource_server, list_resource_server_permissions, list_roles, create_role and ` +
			`update_role_permissions take, its type and its project. A search by name or type returns every ` +
			`match. Without one, the resource servers are paged with limit and offset, and totalResults counts ` +
			`them all.`,
		InputSchema: tool.GenerateSchema[listResourceServersMCPInput](
			tool.WithEnum("", "type", resourceServerTypeNames())),
		Annotations: &mcp.ToolAnnotations{
			Title: "List Resource Servers", ReadOnlyHint: true, OpenWorldHint: new(false)},
	}, tools.listResourceServers)

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_resource_server_permissions",
		Description: `List the permissions a resource server offers, by its identifier, such as ` +
			`https://api.example.com/orders; find the identifier with list_resource_servers. For an MCP server, ` +
			`kind says whether a permission is for a tool or a resource. Use these exact strings in ` +
			`create_role and update_role_permissions instead of guessing them. Returns every permission, and ` +
			`totalResults counts them.`,
		InputSchema: tool.GenerateSchema[listResourceServerPermissionsMCPInput](),
		Annotations: &mcp.ToolAnnotations{
			Title: "List Resource Server Permissions", ReadOnlyHint: true, OpenWorldHint: new(false)},
	}, tools.listResourceServerPermissions)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_resource_server",
		Description: `Get one resource server, an API or MCP server, by its identifier or ID: its type, ` +
			`delimiter, whether its permissions are hierarchical, organization unit, project, authorization ` +
			`engine, whether it is read-only, and its permissions grouped by resource. A resource is a ` +
			`permission of its own. For an MCP server, kind says whether a permission is for a tool or a ` +
			`resource. Use list_roles with a permission to find the roles that grant it.`,
		InputSchema: tool.GenerateSchema[getResourceServerMCPInput](),
		Annotations: &mcp.ToolAnnotations{
			Title: "Get Resource Server", ReadOnlyHint: true, OpenWorldHint: new(false)},
	}, tools.getResourceServer)

	mcp.AddTool(server, &mcp.Tool{
		Name: "register_resource_server",
		Description: `Register an API or MCP server this server issues tokens for, with every permission it ` +
			`checks, in one call. type is API, MCP for an MCP server, or CUSTOM when not given. An API or custom ` +
			`resource server takes permissions as strings, such as orders:read: the last part is the action ` +
			`and the parts before it are resources, created as needed. An MCP server takes the names of its ` +
			`tools and resources instead, exactly as it checks them, such as send_message; a name can't ` +
			`contain the delimiter. An MCP server's identifier is its URL. delimiter and ` +
			`hierarchicalPermissions can't change later. Without ouId, the resource server goes in the system ` +
			`organization unit. Returns the resource ` +
			`server with each permission exactly as a token carries it. Use create_role to grant them.`,
		InputSchema: tool.GenerateSchema[registerResourceServerMCPInput](
			tool.WithEnum("", "type", resourceServerTypeNames())),
		Annotations: &mcp.ToolAnnotations{Title: "Register Resource Server", DestructiveHint: new(false),
			OpenWorldHint: new(false)},
	}, tools.registerResourceServer)

	mcp.AddTool(server, &mcp.Tool{
		Name: "update_resource_server",
		Description: `Change a resource server's name, description, identifier, organization unit or ` +
			`project, or what decides its requests' permissions: rbac, the roles the caller holds, or ` +
			`authzen_pdp with the ID of an AuthZEN PDP connection. Only what is given changes. The type, ` +
			`delimiter and hierarchicalPermissions can't change, and a resource server can't leave its project. ` +
			`Clients asking for tokens for the old identifier stop getting them. A read-only resource server, ` +
			`declared in a file or deployed from a control plane, can't be changed here. Use ` +
			`update_resource_server_permissions for its permissions.`,
		InputSchema: tool.GenerateSchema[updateResourceServerMCPInput](
			tool.WithEnum("", "authorizationEngine", []string{providers.AuthorizationEngineTypeRBAC,
				providers.AuthorizationEngineTypeAuthZENPDP})),
		Annotations: &mcp.ToolAnnotations{Title: "Update Resource Server", DestructiveHint: new(true),
			IdempotentHint: true, OpenWorldHint: new(false)},
	}, tools.updateResourceServer)

	mcp.AddTool(server, &mcp.Tool{
		Name: "update_resource_server_permissions",
		Description: `Add and remove a resource server's permissions without resending the rest. An API or ` +
			`custom resource server takes add and remove, as permission strings such as orders:refund; ` +
			`removing a resource removes every permission beneath it. An MCP server takes addTools, ` +
			`removeTools, addResources and removeResources, by name, and removeGroups to remove a group of its ` +
			`tools and resources with everything in it. Every name to remove must be one the ` +
			`resource server has, and every problem in the request is reported before anything changes. ` +
			`Removals run first. ` + tools.removalNotice() + ` Returns the resource server, what was added ` +
			`and removed, and what was already there.`,
		InputSchema: tool.GenerateSchema[updateResourceServerPermissionsMCPInput](),
		Annotations: &mcp.ToolAnnotations{Title: "Update Resource Server Permissions",
			DestructiveHint: new(true), OpenWorldHint: new(false)},
	}, tools.updateResourceServerPermissions)

	mcp.AddTool(server, &mcp.Tool{
		Name: "delete_resource_server",
		Description: `Delete a resource server that has no permissions left. One that still has permissions ` +
			`is refused: remove them first with update_resource_server_permissions. ` + tools.removalNotice() +
			` Roles lose what they granted on it.`,
		InputSchema: tool.GenerateSchema[deleteResourceServerMCPInput](),
		Annotations: &mcp.ToolAnnotations{Title: "Delete Resource Server", DestructiveHint: new(true),
			OpenWorldHint: new(false)},
	}, tools.deleteResourceServer)
}

// removalNotice describes what a removal does on this server.
func (t *resourceTools) removalNotice() string {
	if !t.revokesOnRemoval {
		return directRemovalNotice
	}
	return revokingRemovalNotice
}

// listResourceServers handles the list_resource_servers tool call. Without a name or a type, the resource
// service pages the resource servers. The resource service has no search by name or type, so a search
// reads every page, matches here, and returns every match.
func (t *resourceTools) listResourceServers(ctx context.Context, _ *mcp.CallToolRequest,
	input listResourceServersMCPInput) (*mcp.CallToolResult, *resourceServerListMCPResponse, error) {
	wanted := strings.ToLower(strings.TrimSpace(input.Name))
	// A project's resource servers come from the project's own listing.
	list := func(limit, offset int) (*ResourceServerList, *tidcommon.ServiceError) {
		if input.ProjectID != "" {
			return t.resourceService.GetResourceServerListByProject(ctx, input.ProjectID, input.OUID, limit, offset)
		}
		if input.OUID != "" {
			return t.resourceService.GetResourceServerListByOUID(ctx, input.OUID, limit, offset)
		}
		return t.resourceService.GetResourceServerList(ctx, limit, offset)
	}
	if wanted == "" && input.Type == "" {
		limit, err := pageLimit(input.Limit, input.Offset)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to list resource servers: %w", err)
		}
		page, svcErr := list(limit, input.Offset)
		if svcErr != nil {
			return nil, nil, fmt.Errorf("failed to list resource servers: %s", svcErr.ErrorDescription)
		}
		servers := make([]resourceServerMCPItem, 0, len(page.ResourceServers))
		for _, server := range page.ResourceServers {
			servers = append(servers, resourceServerItemOf(server))
		}
		return nil, &resourceServerListMCPResponse{TotalResults: page.TotalResults, ResourceServers: servers}, nil
	}
	if input.Limit != 0 || input.Offset != 0 {
		return nil, nil, errors.New("failed to list resource servers: a search by name or type returns every " +
			"match, so limit and offset can't be used with it")
	}

	servers := []resourceServerMCPItem{}
	for offset := 0; ; {
		page, svcErr := list(serverconst.MaxPageSize, offset)
		if svcErr != nil {
			return nil, nil, fmt.Errorf("failed to list resource servers: %s", svcErr.ErrorDescription)
		}
		for _, server := range page.ResourceServers {
			item := resourceServerItemOf(server)
			if input.Type != "" && item.Type != input.Type {
				continue
			}
			if wanted == "" || strings.Contains(strings.ToLower(server.Name), wanted) ||
				strings.Contains(strings.ToLower(server.Identifier), wanted) {
				servers = append(servers, item)
			}
		}
		offset += len(page.ResourceServers)
		if len(page.ResourceServers) == 0 || offset >= page.TotalResults {
			break
		}
	}
	slices.SortFunc(servers, func(a, b resourceServerMCPItem) int { return strings.Compare(a.Name, b.Name) })
	return nil, &resourceServerListMCPResponse{TotalResults: len(servers), ResourceServers: servers}, nil
}

// listResourceServerPermissions handles the list_resource_server_permissions tool call. A resource server's
// permissions are its actions and those of each of its resources, which the resource service lists
// separately, so no single paged list holds them all. It returns every permission.
func (t *resourceTools) listResourceServerPermissions(ctx context.Context, _ *mcp.CallToolRequest,
	input listResourceServerPermissionsMCPInput) (*mcp.CallToolResult, *resourceServerPermissionsMCPResponse,
	error) {
	server, svcErr := t.resourceService.GetResourceServerByIdentifier(ctx, input.ResourceServer)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to list resource server permissions: no resource server was found "+
			"with the identifier %s: %s", input.ResourceServer, svcErr.ErrorDescription)
	}
	offered, svcErr := t.readPermissions(ctx, server.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to list resource server permissions: %s", svcErr.ErrorDescription)
	}

	permissions := []resourceServerPermissionMCPItem{}
	for _, group := range offered.groups() {
		if group.Resource != "" {
			permissions = append(permissions, resourceServerPermissionMCPItem{Permission: group.Resource,
				Name: group.Name, Description: group.Description})
		}
		permissions = append(permissions, group.Permissions...)
	}
	slices.SortFunc(permissions, func(a, b resourceServerPermissionMCPItem) int {
		return strings.Compare(a.Permission, b.Permission)
	})
	return nil, &resourceServerPermissionsMCPResponse{ResourceServer: server.Identifier, Name: server.Name,
		Type: typeOf(server), TotalResults: len(permissions), Permissions: permissions}, nil
}

// getResourceServer handles the get_resource_server tool call.
func (t *resourceTools) getResourceServer(ctx context.Context, _ *mcp.CallToolRequest,
	input getResourceServerMCPInput) (*mcp.CallToolResult, *resourceServerMCPDetails, error) {
	server, err := t.findServer(ctx, input.ResourceServer, input.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to get resource server: %w", err)
	}
	details, svcErr := t.describe(ctx, server)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get resource server: %s", svcErr.ErrorDescription)
	}
	return nil, details, nil
}

// registerResourceServer handles the register_resource_server tool call. Every input is checked before
// anything is written; a failure after the resource server is created reports what was added.
func (t *resourceTools) registerResourceServer(ctx context.Context, _ *mcp.CallToolRequest,
	input registerResourceServerMCPInput) (*mcp.CallToolResult, *resourceServerMCPDetails, error) {
	serverType := providers.ResourceServerType(input.Type)
	delimiter := input.Delimiter
	if delimiter == "" {
		delimiter = getDefaultDelimiter()
	}

	var problems []string
	if strings.TrimSpace(input.Name) == "" {
		problems = append(problems, "give a name")
	}
	validDelimiter := validateDelimiter(delimiter) == nil
	if !validDelimiter {
		problems = append(problems, fmt.Sprintf("the delimiter must be one character of %s",
			serverconst.ValidPermissionDelimiters))
	}
	if strings.TrimSpace(input.Identifier) == "" {
		problems = append(problems, "give an identifier")
	} else if hasInvalidMCPIdentifier(serverType, input.Identifier, true) {
		problems = append(problems, "an MCP server's identifier must be its http or https URL, without a fragment")
	}
	var additions []permissionAddition
	none := &serverPermissions{actions: map[string][]providers.Action{}}
	if serverType == providers.ResourceServerTypeMCP {
		if len(input.Permissions) > 0 {
			problems = append(problems, "an MCP server takes tools and resources, not permissions")
		}
		if validDelimiter {
			var found []string
			additions, _, found = planMCPAdditions(delimiter, input.Tools, input.Resources, none)
			problems = append(problems, found...)
		}
	} else {
		if len(input.Tools) > 0 || len(input.Resources) > 0 {
			problems = append(problems, "only an MCP server takes tools and resources; give permissions")
		}
		if validDelimiter {
			var found []string
			additions, _, found = planAdditions(delimiter, input.Permissions, none)
			problems = append(problems, found...)
		}
	}
	if len(problems) > 0 {
		return nil, nil, fmt.Errorf("failed to register resource server: %s", strings.Join(problems, "; "))
	}
	created, svcErr := t.resourceService.CreateResourceServer(ctx, providers.ResourceServer{
		Name: input.Name, Identifier: input.Identifier, Description: input.Description, Type: serverType,
		OUID: input.OUID, ProjectID: input.ProjectID, Delimiter: input.Delimiter,
		HierarchicalPermissions: input.HierarchicalPermissions})
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to register resource server: %s", svcErr.ErrorDescription)
	}
	if added, err := t.add(ctx, created.ID, additions, none); err != nil {
		return nil, nil, fmt.Errorf("registered resource server %s (ID %s) and added %v, but adding the rest "+
			"failed: %w; add them with update_resource_server_permissions", created.Identifier, created.ID,
			added, err)
	}

	// The result shows what was just created, which needs no permission to view resource servers, as with the API.
	details, svcErr := t.describe(security.WithRuntimeContext(ctx), created)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("registered resource server %s (ID %s), but reading it back failed: %s",
			created.Identifier, created.ID, svcErr.ErrorDescription)
	}
	return nil, details, nil
}

// updateResourceServer handles the update_resource_server tool call. The resource service keeps the
// identifier, organization unit, project and authorization engine an update leaves empty, so only those given
// are sent. It replaces the name and description, so those not given are sent back as they were read.
func (t *resourceTools) updateResourceServer(ctx context.Context, _ *mcp.CallToolRequest,
	input updateResourceServerMCPInput) (*mcp.CallToolResult, *updateResourceServerMCPResponse, error) {
	server, err := t.serverToChange(ctx, input.ResourceServer, input.ID, security.ActionUpdateResourceServer)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to update resource server: %w", err)
	}
	if err := t.refuseReadOnly(server); err != nil {
		return nil, nil, fmt.Errorf("failed to update resource server: %w", err)
	}

	changed := providers.ResourceServer{ID: server.ID, Name: server.Name, Description: server.Description,
		Identifier: input.Identifier, OUID: input.OUID, ProjectID: input.ProjectID}
	if input.Name != "" {
		changed.Name = input.Name
	}
	if input.Description != nil {
		changed.Description = *input.Description
	}
	if input.AuthorizationEngine != "" || input.PDPConnectionID != "" {
		engine, err := authorizationEngineOf(server.AuthorizationEngine, input.AuthorizationEngine,
			input.PDPConnectionID)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to update resource server: %w", err)
		}
		changed.AuthorizationEngine = engine
	}
	if input.Name == "" && input.Description == nil && input.Identifier == "" && input.OUID == "" &&
		input.ProjectID == "" && input.AuthorizationEngine == "" && input.PDPConnectionID == "" {
		return nil, nil, errors.New("failed to update resource server: give at least one setting to change")
	}

	updated, svcErr := t.resourceService.UpdateResourceServer(ctx, server.ID, changed)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update resource server: %s", svcErr.ErrorDescription)
	}
	details, svcErr := t.describe(security.WithRuntimeContext(ctx), updated)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("updated resource server %s, but reading it back failed: %s",
			updated.Identifier, svcErr.ErrorDescription)
	}
	out := &updateResourceServerMCPResponse{ResourceServer: *details}
	if updated.Identifier != server.Identifier {
		out.Notice = fmt.Sprintf("Clients must now ask for tokens for %s. Those still asking for %s get none "+
			"for this resource server.", updated.Identifier, server.Identifier)
	}
	return nil, out, nil
}

// updateResourceServerPermissions handles the update_resource_server_permissions tool call. Every change is
// checked against the resource server's permissions before any is made. Removals run first, each through
// the resource service, which revokes the tokens that carry an action it deletes.
func (t *resourceTools) updateResourceServerPermissions(ctx context.Context, _ *mcp.CallToolRequest,
	input updateResourceServerPermissionsMCPInput) (*mcp.CallToolResult,
	*updateResourceServerPermissionsMCPResponse, error) {
	server, err := t.serverToChange(ctx, input.ResourceServer, input.ID, security.ActionUpdateResourceServer)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to update resource server permissions: %w", err)
	}
	if err := t.refuseReadOnly(server); err != nil {
		return nil, nil, fmt.Errorf("failed to update resource server permissions: %w", err)
	}
	// The caller may change the resource server, so it may read the permissions it changes, as with the API.
	reader := security.WithRuntimeContext(ctx)
	existing, svcErr := t.readPermissions(reader, server.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update resource server permissions: %s", svcErr.ErrorDescription)
	}

	var problems, unchanged []string
	var additions []permissionAddition
	var removals *permissionRemovals
	if server.Type == providers.ResourceServerTypeMCP {
		if len(input.Add) > 0 || len(input.Remove) > 0 {
			problems = append(problems, "an MCP server takes addTools, removeTools, addResources, "+
				"removeResources and removeGroups, not add and remove")
		}
		var found []string
		additions, unchanged, found = planMCPAdditions(server.Delimiter, input.AddTools, input.AddResources,
			existing)
		problems = append(problems, found...)
		var toolRemovals, resourceRemovals []string
		removals, toolRemovals = existing.planMCPRemovals(input.RemoveTools, providers.ActionKindTool)
		problems = append(problems, toolRemovals...)
		more, resourceRemovals := existing.planMCPRemovals(input.RemoveResources, providers.ActionKindResource)
		problems = append(problems, resourceRemovals...)
		removals.merge(more, server.Delimiter)
		groups, groupRemovals := existing.planGroupRemovals(server.Delimiter, input.RemoveGroups)
		problems = append(problems, groupRemovals...)
		removals.merge(groups, server.Delimiter)
	} else {
		if len(input.AddTools) > 0 || len(input.RemoveTools) > 0 || len(input.AddResources) > 0 ||
			len(input.RemoveResources) > 0 || len(input.RemoveGroups) > 0 {
			problems = append(problems, "only an MCP server takes tools, resources and groups; give add and remove")
		}
		var found []string
		additions, unchanged, found = planAdditions(server.Delimiter, input.Add, existing)
		problems = append(problems, found...)
		removals, found = existing.planRemovals(server.Delimiter, input.Remove)
		problems = append(problems, found...)
	}
	problems = append(problems, conflictsOf(server.Delimiter, additions, unchanged, removals)...)
	if len(additions) == 0 && len(removals.actions) == 0 && len(removals.resources) == 0 &&
		len(unchanged) == 0 && len(problems) == 0 {
		problems = append(problems, "give at least one permission to add or remove")
	}
	if len(problems) > 0 {
		return nil, nil, fmt.Errorf("failed to update resource server permissions: %s",
			strings.Join(problems, "; "))
	}

	removed, err := t.remove(ctx, reader, server.ID, removals)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to update resource server permissions: removed %v before "+
			"removing the rest failed: %w", removed, err)
	}
	added, err := t.add(ctx, server.ID, additions, existing)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to update resource server permissions: removed %v and added %v "+
			"before adding the rest failed: %w", removed, added, err)
	}

	details, svcErr := t.describe(reader, server)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("removed %v and added %v, but reading the resource server back failed: %s",
			removed, added, svcErr.ErrorDescription)
	}
	out := &updateResourceServerPermissionsMCPResponse{ResourceServer: *details, Added: added, Removed: removed,
		Unchanged: unchanged}
	if len(removed) > 0 {
		out.Notice = t.removalNotice()
	}
	return nil, out, nil
}

// deleteResourceServer handles the delete_resource_server tool call.
func (t *resourceTools) deleteResourceServer(ctx context.Context, _ *mcp.CallToolRequest,
	input deleteResourceServerMCPInput) (*mcp.CallToolResult, *deleteResourceServerMCPResponse, error) {
	server, err := t.serverToChange(ctx, input.ResourceServer, input.ID, security.ActionDeleteResourceServer)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to delete resource server: %w", err)
	}
	if err := t.refuseReadOnly(server); err != nil {
		return nil, nil, fmt.Errorf("failed to delete resource server: %w", err)
	}
	// The caller may delete the resource server, so it may count what is left on it.
	existing, svcErr := t.readPermissions(security.WithRuntimeContext(ctx), server.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to delete resource server: %s", svcErr.ErrorDescription)
	}
	if count := existing.count(); count > 0 {
		return nil, nil, fmt.Errorf("failed to delete resource server: %s still has %d permissions. Remove "+
			"them first with update_resource_server_permissions. %s", server.Identifier, count, t.removalNotice())
	}
	if svcErr := t.resourceService.DeleteResourceServer(ctx, server.ID); svcErr != nil {
		return nil, nil, fmt.Errorf("failed to delete resource server: %s", svcErr.ErrorDescription)
	}
	return nil, &deleteResourceServerMCPResponse{ID: server.ID, ResourceServer: server.Identifier,
		Deleted: true}, nil
}

// findServer reads the resource server with the given identifier or ID, as the caller may read it.
func (t *resourceTools) findServer(ctx context.Context, identifier, id string) (*providers.ResourceServer,
	error) {
	id, err := t.serverID(ctx, identifier, id)
	if err != nil {
		return nil, err
	}
	server, svcErr := t.resourceService.GetResourceServer(ctx, id)
	if svcErr != nil {
		return nil, errors.New(svcErr.ErrorDescription.String())
	}
	return server, nil
}

// serverToChange reads the resource server with the given identifier or ID for a change, as the caller may make
// the change the action names. Like the API, a change needs no permission to view resource servers.
func (t *resourceTools) serverToChange(ctx context.Context, identifier, id string, action security.Action) (
	*providers.ResourceServer, error) {
	id, err := t.serverID(ctx, identifier, id)
	if err != nil {
		return nil, err
	}
	server, svcErr := t.resourceService.GetResourceServerForChange(ctx, id, action)
	if svcErr != nil {
		return nil, errors.New(svcErr.ErrorDescription.String())
	}
	return server, nil
}

// serverID returns the ID of the resource server named by exactly one of an identifier and an ID.
func (t *resourceTools) serverID(ctx context.Context, identifier, id string) (string, error) {
	if (identifier == "") == (id == "") {
		return "", errors.New("give either resourceServer or id")
	}
	if id != "" {
		return id, nil
	}
	found, svcErr := t.resourceService.GetResourceServerByIdentifier(ctx, identifier)
	if svcErr != nil {
		return "", fmt.Errorf("no resource server was found with the identifier %s: %s", identifier,
			svcErr.ErrorDescription)
	}
	return found.ID, nil
}

// refuseReadOnly refuses a change to a resource server declared in a file or deployed from a control plane.
func (t *resourceTools) refuseReadOnly(server *providers.ResourceServer) error {
	if t.resourceService.IsResourceServerDeclarative(server.ID) {
		return fmt.Errorf("%s is declared in a file, so it can't be changed here", server.Identifier)
	}
	if server.IsReadOnly {
		return fmt.Errorf("%s was deployed from a control plane, so change it there", server.Identifier)
	}
	return nil
}

// readPermissions reads every resource of a resource server and every action on it and on its resources.
func (t *resourceTools) readPermissions(ctx context.Context, serverID string) (*serverPermissions,
	*tidcommon.ServiceError) {
	offered := &serverPermissions{actions: map[string][]providers.Action{}}
	actionsOn := func(resourceID *string) *tidcommon.ServiceError {
		key := ""
		if resourceID != nil {
			key = *resourceID
		}
		for offset := 0; ; {
			page, svcErr := t.resourceService.GetActionList(ctx, serverID, resourceID, "",
				serverconst.MaxPageSize, offset)
			if svcErr != nil {
				return svcErr
			}
			offered.actions[key] = append(offered.actions[key], page.Actions...)
			offset += len(page.Actions)
			if len(page.Actions) == 0 || offset >= page.TotalResults {
				return nil
			}
		}
	}
	if svcErr := actionsOn(nil); svcErr != nil {
		return nil, svcErr
	}
	resources, svcErr := t.resourceService.GetAllResourceList(ctx, serverID)
	if svcErr != nil {
		return nil, svcErr
	}
	offered.resources = resources
	for _, resource := range resources {
		if svcErr := actionsOn(&resource.ID); svcErr != nil {
			return nil, svcErr
		}
	}
	return offered, nil
}

// describe reads a resource server's permissions and describes it.
func (t *resourceTools) describe(ctx context.Context, server *providers.ResourceServer) (
	*resourceServerMCPDetails, *tidcommon.ServiceError) {
	offered, svcErr := t.readPermissions(ctx, server.ID)
	if svcErr != nil {
		return nil, svcErr
	}
	engine := server.AuthorizationEngine.Type
	if engine == "" {
		engine = providers.AuthorizationEngineTypeRBAC
	}
	return &resourceServerMCPDetails{ID: server.ID, ResourceServer: server.Identifier, Name: server.Name,
		Description: server.Description, Type: typeOf(server), Delimiter: server.Delimiter,
		HierarchicalPermissions: server.HierarchicalPermissions, OUID: server.OUID, ProjectID: server.ProjectID,
		AuthorizationEngine: engine, PDPConnectionID: server.AuthorizationEngine.Properties.PDPConnectionID,
		ReadOnly:         server.IsReadOnly || t.resourceService.IsResourceServerDeclarative(server.ID),
		TotalPermissions: offered.count(), Permissions: offered.groups()}, nil
}

// add creates the planned resources and actions in order, and returns the permissions it added.
func (t *resourceTools) add(ctx context.Context, serverID string, additions []permissionAddition,
	existing *serverPermissions) ([]string, error) {
	resourceIDs := map[string]string{}
	for _, resource := range existing.resources {
		resourceIDs[resource.Permission] = resource.ID
	}
	added := []string{}
	for _, addition := range additions {
		var parent *string
		if addition.parent != "" {
			parent = new(resourceIDs[addition.parent])
		}
		if addition.resource {
			created, svcErr := t.resourceService.CreateResource(ctx, serverID, providers.Resource{
				Name: addition.handle, Handle: addition.handle, Parent: parent})
			if svcErr != nil {
				return added, fmt.Errorf("%s: %s", addition.permission, svcErr.ErrorDescription)
			}
			resourceIDs[addition.permission] = created.ID
		} else if _, svcErr := t.resourceService.CreateAction(ctx, serverID, parent, providers.Action{
			Name: addition.handle, Handle: addition.handle, Kind: addition.kind}); svcErr != nil {
			return added, fmt.Errorf("%s: %s", addition.permission, svcErr.ErrorDescription)
		}
		added = append(added, addition.permission)
	}
	return added, nil
}

// remove deletes the planned actions, then the planned resources deepest first, and returns the
// permissions it removed. reader reads what a failed deletion left, without the caller's permission to view.
func (t *resourceTools) remove(ctx, reader context.Context, serverID string, removals *permissionRemovals) (
	[]string, error) {
	removed := []string{}
	for _, action := range removals.actions {
		var resourceID *string
		if id := removals.actionResource[action.ID]; id != "" {
			resourceID = new(id)
		}
		if svcErr := t.resourceService.DeleteAction(ctx, serverID, resourceID, action.ID); svcErr != nil {
			// The resource service revokes the action's tokens before deleting it, and afterwards also revokes
			// those issued while it was being deleted. That last step fails with the action already gone.
			if _, readErr := t.resourceService.GetAction(reader, serverID, resourceID, action.ID); readErr != nil &&
				readErr.Code == ErrorActionNotFound.Code {
				removed = append(removed, action.Permission)
				return removed, fmt.Errorf("%s was removed, but revoking the tokens issued for it while it was "+
					"being removed failed, so those stay valid until they expire: %s", action.Permission,
					svcErr.ErrorDescription)
			}
			return removed, fmt.Errorf("%s: %s", action.Permission, svcErr.ErrorDescription)
		}
		removed = append(removed, action.Permission)
	}
	for _, resource := range removals.resources {
		if svcErr := t.resourceService.DeleteResource(ctx, serverID, resource.ID); svcErr != nil {
			return removed, fmt.Errorf("%s: %s", resource.Permission, svcErr.ErrorDescription)
		}
		removed = append(removed, resource.Permission)
	}
	return removed, nil
}

// count returns the number of permissions the resource server offers: its resources and its actions.
func (p *serverPermissions) count() int {
	count := len(p.resources)
	for _, actions := range p.actions {
		count += len(actions)
	}
	return count
}

// groups returns the permissions on the resource server itself, then those on each resource, ordered by
// permission.
func (p *serverPermissions) groups() []resourceServerPermissionGroupMCPItem {
	itemsOf := func(actions []providers.Action) []resourceServerPermissionMCPItem {
		items := make([]resourceServerPermissionMCPItem, 0, len(actions))
		for _, action := range actions {
			items = append(items, resourceServerPermissionMCPItem{Permission: action.Permission,
				Name: action.Name, Description: action.Description, Kind: string(action.Kind)})
		}
		slices.SortFunc(items, func(a, b resourceServerPermissionMCPItem) int {
			return strings.Compare(a.Permission, b.Permission)
		})
		return items
	}
	groups := []resourceServerPermissionGroupMCPItem{}
	if own := p.actions[""]; len(own) > 0 {
		groups = append(groups, resourceServerPermissionGroupMCPItem{Permissions: itemsOf(own)})
	}
	resources := slices.Clone(p.resources)
	slices.SortFunc(resources, func(a, b providers.Resource) int { return strings.Compare(a.Permission, b.Permission) })
	for _, resource := range resources {
		groups = append(groups, resourceServerPermissionGroupMCPItem{Resource: resource.Permission,
			Name: resource.Name, Description: resource.Description, Permissions: itemsOf(p.actions[resource.ID])})
	}
	return groups
}

// actionsByPermission returns every action by its permission, with the ID of the resource it is on.
func (p *serverPermissions) actionsByPermission() (map[string]providers.Action, map[string]string) {
	actions := map[string]providers.Action{}
	resourceOf := map[string]string{}
	for resourceID, onResource := range p.actions {
		for _, action := range onResource {
			actions[action.Permission] = action
			resourceOf[action.ID] = resourceID
		}
	}
	return actions, resourceOf
}

// resourcesByPermission returns every resource by its permission.
func (p *serverPermissions) resourcesByPermission() map[string]providers.Resource {
	resources := make(map[string]providers.Resource, len(p.resources))
	for _, resource := range p.resources {
		resources[resource.Permission] = resource
	}
	return resources
}

// planRemovals works out what removing the given permissions deletes: each action named, and each resource
// named with every resource and action beneath it. It reports each name the resource server doesn't have.
func (p *serverPermissions) planRemovals(delimiter string, permissions []string) (*permissionRemovals,
	[]string) {
	actions, resourceOf := p.actionsByPermission()
	resources := p.resourcesByPermission()
	removals := &permissionRemovals{actionResource: resourceOf}
	var problems []string
	seenActions, seenResources := map[string]bool{}, map[string]bool{}
	addAction := func(action providers.Action) {
		if !seenActions[action.ID] {
			seenActions[action.ID] = true
			removals.actions = append(removals.actions, action)
		}
	}
	for _, permission := range permissions {
		// An action and a resource can share a permission, and removing it removes both.
		action, isAction := actions[permission]
		if isAction {
			addAction(action)
		}
		if _, ok := resources[permission]; !ok {
			if !isAction {
				problems = append(problems, fmt.Sprintf("%q isn't a permission of this resource server",
					permission))
			}
			continue
		}
		for _, resource := range p.resources {
			if resource.Permission != permission && !strings.HasPrefix(resource.Permission, permission+delimiter) {
				continue
			}
			for _, action := range p.actions[resource.ID] {
				addAction(action)
			}
			if !seenResources[resource.ID] {
				seenResources[resource.ID] = true
				removals.resources = append(removals.resources, resource)
			}
		}
	}
	slices.SortStableFunc(removals.resources, func(a, b providers.Resource) int {
		return strings.Count(b.Permission, delimiter) - strings.Count(a.Permission, delimiter)
	})
	return removals, problems
}

// planMCPRemovals works out which of an MCP server's tools or resources, by kind, removing the given names
// deletes. It reports each name the server has no tool or resource of that kind for.
func (p *serverPermissions) planMCPRemovals(names []string, kind providers.ActionKind) (*permissionRemovals,
	[]string) {
	actions, resourceOf := p.actionsByPermission()
	removals := &permissionRemovals{actionResource: resourceOf}
	var problems []string
	seen := map[string]bool{}
	for _, name := range names {
		action, ok := actions[name]
		if !ok || action.Kind != kind {
			problems = append(problems, fmt.Sprintf("%q isn't a %s of this MCP server", name, kind))
			continue
		}
		if !seen[action.ID] {
			seen[action.ID] = true
			removals.actions = append(removals.actions, action)
		}
	}
	return removals, problems
}

// planGroupRemovals works out what removing the given groups of an MCP server's tools and resources deletes:
// each group with every group, tool and resource in it. It reports each name that isn't a group.
func (p *serverPermissions) planGroupRemovals(delimiter string, names []string) (*permissionRemovals,
	[]string) {
	groups := p.resourcesByPermission()
	var problems, found []string
	for _, name := range names {
		if _, ok := groups[name]; !ok {
			problems = append(problems, fmt.Sprintf("%q isn't a group of this MCP server", name))
			continue
		}
		found = append(found, name)
	}
	removals, _ := p.planRemovals(delimiter, found)
	return removals, problems
}

// merge adds what other removes, deleting each action and resource once, with the resources deepest first.
func (r *permissionRemovals) merge(other *permissionRemovals, delimiter string) {
	for _, action := range other.actions {
		if !slices.ContainsFunc(r.actions, func(a providers.Action) bool { return a.ID == action.ID }) {
			r.actions = append(r.actions, action)
		}
	}
	for _, resource := range other.resources {
		if !slices.ContainsFunc(r.resources, func(a providers.Resource) bool { return a.ID == resource.ID }) {
			r.resources = append(r.resources, resource)
		}
	}
	slices.SortStableFunc(r.resources, func(a, b providers.Resource) int {
		return strings.Count(b.Permission, delimiter) - strings.Count(a.Permission, delimiter)
	})
}

// planAdditions works out the resources and actions that add the given permission strings to a resource
// server. The last part of a permission is an action, and the parts before it are resources, created when
// missing. A permission that another one extends is a resource. It returns the additions in the order they
// are created, the permissions the resource server already has, and every problem with the request.
func planAdditions(delimiter string, permissions []string, existing *serverPermissions) (
	[]permissionAddition, []string, []string) {
	actions, _ := existing.actionsByPermission()
	resources := existing.resourcesByPermission()
	var problems, unchanged []string

	wanted := []string{}
	for _, permission := range permissions {
		if slices.Contains(wanted, permission) {
			continue
		}
		if problem := checkPermission(permission, delimiter); problem != "" {
			problems = append(problems, problem)
			continue
		}
		wanted = append(wanted, permission)
	}

	// Every part before the last of a permission, and every permission another extends, is a resource.
	newResources := map[string]bool{}
	for _, permission := range wanted {
		parts := strings.Split(permission, delimiter)
		for i := 1; i < len(parts); i++ {
			newResources[strings.Join(parts[:i], delimiter)] = true
		}
	}

	var additions []permissionAddition
	for _, resource := range slices.Sorted(maps.Keys(newResources)) {
		if _, ok := resources[resource]; ok {
			continue
		}
		additions = append(additions, additionOf(resource, delimiter, true, ""))
	}
	for _, permission := range wanted {
		_, isAction := actions[permission]
		_, isResource := resources[permission]
		switch {
		case isAction || isResource:
			unchanged = append(unchanged, permission)
		case !newResources[permission]:
			additions = append(additions, additionOf(permission, delimiter, false, ""))
		}
	}
	slices.SortFunc(additions, func(a, b permissionAddition) int {
		if a.resource != b.resource {
			if a.resource {
				return -1
			}
			return 1
		}
		if depth := strings.Count(a.permission, delimiter) - strings.Count(b.permission, delimiter); depth != 0 {
			return depth
		}
		return strings.Compare(a.permission, b.permission)
	})
	return additions, unchanged, problems
}

// planMCPAdditions works out the tools and resources to add to an MCP server, each an action on the server
// itself. It returns the additions, the names the server already has as that kind, and every problem with
// the request.
func planMCPAdditions(delimiter string, tools, resources []string, existing *serverPermissions) (
	[]permissionAddition, []string, []string) {
	actions, _ := existing.actionsByPermission()
	groups := existing.resourcesByPermission()
	var additions []permissionAddition
	var problems, unchanged []string
	seen := map[string]providers.ActionKind{}
	plan := func(names []string, kind providers.ActionKind) {
		for _, name := range names {
			if earlier, ok := seen[name]; ok {
				if earlier != kind {
					problems = append(problems, fmt.Sprintf("%q is named as both a tool and a resource", name))
				}
				continue
			}
			seen[name] = kind
			if strings.Contains(name, delimiter) {
				problems = append(problems, fmt.Sprintf("%q contains the delimiter %q", name, delimiter))
				continue
			}
			if problem := checkPermission(name, delimiter); problem != "" {
				problems = append(problems, problem)
				continue
			}
			if action, ok := actions[name]; ok {
				if action.Kind != kind {
					problems = append(problems, fmt.Sprintf("%q is already a %s of this MCP server", name,
						action.Kind))
					continue
				}
				unchanged = append(unchanged, name)
				continue
			}
			if _, ok := groups[name]; ok {
				problems = append(problems, fmt.Sprintf("%q is already a group of this MCP server's tools", name))
				continue
			}
			additions = append(additions, additionOf(name, delimiter, false, kind))
		}
	}
	plan(tools, providers.ActionKindTool)
	plan(resources, providers.ActionKindResource)
	return additions, unchanged, problems
}

// conflictsOf reports a permission the request both adds and removes, or adds beneath a resource it removes.
func conflictsOf(delimiter string, additions []permissionAddition, unchanged []string,
	removals *permissionRemovals) []string {
	removing := map[string]bool{}
	for _, action := range removals.actions {
		removing[action.Permission] = true
	}
	for _, resource := range removals.resources {
		removing[resource.Permission] = true
	}
	var problems []string
	adding := slices.Clone(unchanged)
	for _, addition := range additions {
		adding = append(adding, addition.permission)
	}
	for _, permission := range adding {
		parts := strings.Split(permission, delimiter)
		for i := len(parts); i > 0; i-- {
			if prefix := strings.Join(parts[:i], delimiter); removing[prefix] {
				problems = append(problems, fmt.Sprintf("%q can't be added while %q is removed", permission,
					prefix))
				break
			}
		}
	}
	return problems
}

// additionOf builds the addition of a permission whose last part is the handle and whose earlier parts
// name the resource it goes under.
func additionOf(permission, delimiter string, resource bool, kind providers.ActionKind) permissionAddition {
	parent, handle := "", permission
	if i := strings.LastIndex(permission, delimiter); i >= 0 {
		parent, handle = permission[:i], permission[i+len(delimiter):]
	}
	return permissionAddition{permission: permission, handle: handle, parent: parent, resource: resource,
		kind: kind}
}

// checkPermission describes what is wrong with a permission string, and returns "" when nothing is.
func checkPermission(permission, delimiter string) string {
	for part := range strings.SplitSeq(permission, delimiter) {
		if part == "" {
			return fmt.Sprintf("%q has an empty part", permission)
		}
		if svcErr := validateHandle(part, delimiter); svcErr != nil {
			return fmt.Sprintf("%q can only use letters, digits and %s, and each part at most 100 characters",
				permission, serverconst.ValidPermissionDelimiters)
		}
	}
	return ""
}

// authorizationEngineOf returns the authorization engine after a change to the engine type, the PDP
// connection or both.
func authorizationEngineOf(current providers.AuthorizationEngineConfig, engine, pdpConnectionID string) (
	providers.AuthorizationEngineConfig, error) {
	if engine == "" && pdpConnectionID == "" {
		return current, nil
	}
	if engine == "" {
		engine = current.Type
	}
	switch engine {
	case providers.AuthorizationEngineTypeAuthZENPDP:
		if pdpConnectionID == "" {
			pdpConnectionID = current.Properties.PDPConnectionID
		}
		if pdpConnectionID == "" {
			return current, errors.New("authzen_pdp needs pdpConnectionId")
		}
		return providers.AuthorizationEngineConfig{Type: engine,
			Properties: providers.AuthorizationEngineProperties{PDPConnectionID: pdpConnectionID}}, nil
	case providers.AuthorizationEngineTypeRBAC, "":
		if pdpConnectionID != "" {
			return current, errors.New("pdpConnectionId is only for authorizationEngine authzen_pdp")
		}
		return providers.AuthorizationEngineConfig{Type: providers.AuthorizationEngineTypeRBAC}, nil
	default:
		return current, fmt.Errorf("authorizationEngine must be %s or %s", providers.AuthorizationEngineTypeRBAC,
			providers.AuthorizationEngineTypeAuthZENPDP)
	}
}

// resourceServerItemOf describes a resource server in a list.
func resourceServerItemOf(server providers.ResourceServer) resourceServerMCPItem {
	return resourceServerMCPItem{ResourceServer: server.Identifier, Name: server.Name, Type: typeOf(&server),
		Description: server.Description, OUID: server.OUID, ProjectID: server.ProjectID,
		Shared: server.IsOwnedByOU != nil && !*server.IsOwnedByOU}
}

// typeOf returns a resource server's type. One without a type is a custom resource server, as the
// resource service stores it.
func typeOf(server *providers.ResourceServer) string {
	if server.Type == "" {
		return string(providers.ResourceServerTypeCustom)
	}
	return string(server.Type)
}

// resourceServerTypeNames lists the resource server types.
func resourceServerTypeNames() []string {
	return []string{string(providers.ResourceServerTypeAPI), string(providers.ResourceServerTypeMCP),
		string(providers.ResourceServerTypeCustom)}
}

// pageLimit checks a limit and an offset, and returns the limit, the default page size when none is given.
func pageLimit(limit, offset int) (int, error) {
	if limit == 0 {
		limit = defaultToolPageSize
	}
	if limit < 0 || limit > serverconst.MaxPageSize || offset < 0 {
		return 0, fmt.Errorf("limit must be 1 to %d and offset 0 or more", serverconst.MaxPageSize)
	}
	return limit, nil
}
