// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application

import (
	"context"
	"fmt"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/application/model"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/system/filter"
	"github.com/thunder-id/thunderid/internal/system/mcp/tool"
)

// applicationTools provides MCP tools for managing  applications.
type applicationTools struct {
	appService ApplicationServiceInterface
}

// registerMCPTools registers all application MCP tools with the server.
func registerMCPTools(server *mcp.Server, appService ApplicationServiceInterface) {
	tools := &applicationTools{
		appService: appService,
	}

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_applications",
		Description: `List all registered applications.

Behavior:
- With ouId, lists the applications the organization unit owns, followed by the ones shared into it.
- With projectId, lists the project's applications, narrowed to ouId when given.
  A project that does not exist has no applications.
- Without projectId or ouId, a Control Plane where projects are optional leaves out the applications of
  projects, unless includeAll is set.`,
		Annotations: &mcp.ToolAnnotations{
			Title:        "List Applications",
			ReadOnlyHint: true,
		},
	}, tools.listApplications)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_application_by_id",
		Description: `Retrieve full details of an application by ID including OAuth settings, ` +
			`customizations, and flow associations.`,
		Annotations: &mcp.ToolAnnotations{
			Title:        "Get Application by ID",
			ReadOnlyHint: true,
		},
	}, tools.getApplicationByID)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_application_by_client_id",
		Description: `Retrieve full details of an application by client_id including OAuth ` +
			`settings, customizations, and flow associations.`,
		Annotations: &mcp.ToolAnnotations{
			Title:        "Get Application by Client ID",
			ReadOnlyHint: true,
		},
	}, tools.getApplicationByClientID)

	mcp.AddTool(server, &mcp.Tool{
		Name: "create_application",
		Description: `Create a new application optionally with OAuth configuration.

Use get_application_templates to get pre-configured minimal templates for common app types (SPA, Mobile, Server, M2M).

Prerequisites:
- Create flows first using create_flow if custom authentication/registration flows are needed.
- Use list_themes to pick a theme and set themeId before creating the application
  (skip for M2M — no login page).

Behavior:
- If auth_flow_id is omitted, the default authentication flow is used.
- If user_attributes are omitted in token configs, defaults are applied.
- themeId (Go: InboundAuthProfile.ThemeID) controls the login page appearance. It is a top-level
  field in the request body, not nested under inboundAuthProfile.`,
		InputSchema: getCreateAppSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Create Application",
			DestructiveHint: new(false),
			IdempotentHint:  false,
		},
	}, tools.createApplication)

	mcp.AddTool(server, &mcp.Tool{
		Name: "update_application",
		Description: `Update an existing application (full replacement).

Provide the COMPLETE application object to update the application.

Workflow:
1. Use get_application_by_id to get current state
2. Modify the fields you want to change
3. Send the complete object back

Any field not provided will be reset to empty/default, except projectId: leaving it out keeps the
application in its project. status is read-only: it may be sent back as returned and is ignored.`,
		InputSchema: getUpdateAppSchema(),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Update Application",
			DestructiveHint: new(true),
			IdempotentHint:  true,
		},
	}, tools.updateApplication)

	mcp.AddTool(server, &mcp.Tool{
		Name: "regenerate_application_secret",
		Description: `Replace an application's client secret with a newly generated one and return it.

Behavior:
- Only an application that authenticates with a client secret has one to regenerate.
- The old secret stops working at once. Where the server revokes tokens, the tokens it issued are revoked too,
  and the notice says whether they were.
- The new secret is returned only this once.`,
		Annotations: &mcp.ToolAnnotations{
			Title:           "Regenerate Application Secret",
			DestructiveHint: new(true),
			IdempotentHint:  false,
		},
	}, tools.regenerateApplicationSecret)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_application_templates",
		Description: `Get minimal OAuth configuration templates for common application types.

Templates contain ONLY the required fields to create each app type. ` +
			`Optional fields with service-layer defaults are omitted.

Theme: SPA, Mobile, and Server templates include a themeId field that controls the ` +
			`visual appearance of the hosted login page. ` +
			`Call list_themes first to see available themes, then replace the ` +
			`<THEME_ID> placeholder with the ID of the desired theme. ` +
			`Omit themeId to use the system default theme. ` +
			`M2M templates do not include themeId — M2M apps have no login page.

Prompt the user for any missing required placeholders.`,
		Annotations: &mcp.ToolAnnotations{
			Title:        "Get Application Templates",
			ReadOnlyHint: true,
		},
	}, tools.getApplicationTemplates)
}

// listApplications handles the list_applications tool call.
func (t *applicationTools) listApplications(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input model.ApplicationListInput,
) (*mcp.CallToolResult, model.ApplicationListOutput, error) {
	var filters map[string]interface{}
	if input.OUID != "" {
		filters = map[string]interface{}{filter.AttributeOUID: input.OUID}
	}

	var listResponse *model.ApplicationListResponse
	var svcErr *tidcommon.ServiceError
	if input.ProjectID != "" {
		listResponse, svcErr = t.appService.GetApplicationListByProject(ctx, input.ProjectID, filters)
	} else {
		listResponse, svcErr = t.appService.GetOrganizationApplicationList(ctx, filters, input.IncludeAll)
	}
	if svcErr != nil {
		return nil, model.ApplicationListOutput{},
			fmt.Errorf("failed to list applications: %s", svcErr.ErrorDescription)
	}

	return nil, model.ApplicationListOutput{
		TotalCount:   listResponse.TotalResults,
		Applications: listResponse.Applications,
	}, nil
}

// getApplicationByID handles the get_application_by_id tool call.
func (t *applicationTools) getApplicationByID(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input tool.IDInput,
) (*mcp.CallToolResult, *providers.Application, error) {
	app, svcErr := t.appService.GetApplication(ctx, input.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get application: %s", svcErr.ErrorDescription)
	}

	return nil, toolView(app), nil
}

// getApplicationByClientID handles the get_application_by_client_id tool call.
func (t *applicationTools) getApplicationByClientID(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input model.ClientIDInput,
) (*mcp.CallToolResult, *providers.Application, error) {
	// Get OAuth application to find app ID
	oauthApp, svcErr := t.appService.GetOAuthApplication(ctx, input.ClientID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get OAuth application: %s", svcErr.ErrorDescription)
	}

	// Get full application details
	app, svcErr := t.appService.GetApplication(ctx, oauthApp.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get application: %s", svcErr.ErrorDescription)
	}

	return nil, toolView(app), nil
}

// toolView returns a copy of the application without the subject attribute mapping, which the application
// API leaves out of what it returns and update_application does not accept.
func toolView(app *providers.Application) *providers.Application {
	view := *app
	view.SubjectAttribute = nil
	return &view
}

// createApplication handles the create_application tool call.
func (t *applicationTools) createApplication(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input model.ApplicationDTO,
) (*mcp.CallToolResult, *model.ApplicationDTO, error) {
	// Not part of the tool input; see getCommonSchemaModifiers.
	input.SubjectAttribute = nil
	createdApp, svcErr := t.appService.CreateApplication(ctx, &input)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to create application: %s", svcErr.ErrorDescription)
	}

	return nil, createdApp, nil
}

// updateApplication handles the update_application tool call with complete replacement.
func (t *applicationTools) updateApplication(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input model.ApplicationDTO,
) (*mcp.CallToolResult, *model.ApplicationDTO, error) {
	// Not part of the tool input; see getCommonSchemaModifiers.
	input.SubjectAttribute = nil
	updatedApp, svcErr := t.appService.UpdateApplication(ctx, input.ID, &input)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update application: %s", svcErr.ErrorDescription)
	}

	return nil, updatedApp, nil
}

// regenerateApplicationSecret handles the regenerate_application_secret tool call.
func (t *applicationTools) regenerateApplicationSecret(
	ctx context.Context,
	req *mcp.CallToolRequest,
	input tool.IDInput,
) (*mcp.CallToolResult, *model.RegenerateClientSecretOutput, error) {
	regenerated, svcErr := t.appService.RegenerateClientSecret(ctx, input.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to regenerate application secret: %s", svcErr.ErrorDescription)
	}

	var notice string
	switch {
	case regenerated.Revoked:
		notice = "The old secret no longer works, and the tokens it issued are revoked. " + clientSecretNotice
	case regenerated.RevocationIncomplete:
		notice = "The old secret no longer works, but revoking the tokens issued while it was replaced failed, so " +
			"those can stay valid until they expire; regenerating again revokes them. " + clientSecretNotice
	default:
		notice = "The old secret no longer works. Tokens it already issued were not revoked and stay valid until " +
			"they expire. " + clientSecretNotice
	}
	return nil, &model.RegenerateClientSecretOutput{ClientSecret: regenerated.ClientSecret,
		RevocationIncomplete: regenerated.RevocationIncomplete, Notice: notice}, nil
}

// getApplicationTemplates handles the get_application_templates tool call.
// Returns pre-configured templates with placeholder values for common application types.
func (t *applicationTools) getApplicationTemplates(
	ctx context.Context,
	req *mcp.CallToolRequest,
	_ any,
) (*mcp.CallToolResult, map[string]model.ApplicationDTO, error) {
	templates := map[string]model.ApplicationDTO{
		"spa": {
			OUID: "<OU_ID>",
			Name: "<APP_NAME>",
			Type: model.ApplicationTypeBrowser,
			InboundAuthProfile: providers.InboundAuthProfile{
				ThemeID: "<THEME_ID>",
			},
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{
					Type: providers.OAuthInboundAuthType,
					OAuthConfig: &providers.OAuthConfigWithSecret{
						RedirectURIs: []string{"<REDIRECT_URI>"},
						GrantTypes: []providers.GrantType{
							providers.GrantTypeAuthorizationCode,
							providers.GrantTypeRefreshToken,
						},
						TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
						PKCERequired:            true,
						PublicClient:            true,
						Scopes:                  model.DefaultScopes,
						Token: &providers.OAuthTokenConfig{
							IDToken: &providers.IDTokenConfig{
								UserAttributes: model.DefaultUserAttributes,
							},
						},
						UserInfo: &providers.UserInfoConfig{
							ResponseType:   providers.UserInfoResponseTypeJSON,
							UserAttributes: model.DefaultUserAttributes,
						},
					},
				},
			},
		},
		"mobile": {
			OUID: "<OU_ID>",
			Name: "<APP_NAME>",
			Type: model.ApplicationTypeMobile,
			InboundAuthProfile: providers.InboundAuthProfile{
				ThemeID: "<THEME_ID>",
			},
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{
					Type: providers.OAuthInboundAuthType,
					OAuthConfig: &providers.OAuthConfigWithSecret{
						RedirectURIs: []string{"<CUSTOM_SCHEME>://callback"},
						GrantTypes: []providers.GrantType{
							providers.GrantTypeAuthorizationCode,
							providers.GrantTypeRefreshToken,
						},
						TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
						PKCERequired:            true,
						PublicClient:            true,
						Scopes:                  model.DefaultScopes,
						Token: &providers.OAuthTokenConfig{
							IDToken: &providers.IDTokenConfig{
								UserAttributes: model.DefaultUserAttributes,
							},
						},
						UserInfo: &providers.UserInfoConfig{
							ResponseType:   providers.UserInfoResponseTypeJSON,
							UserAttributes: model.DefaultUserAttributes,
						},
					},
				},
			},
		},
		"server": {
			OUID: "<OU_ID>",
			Name: "<APP_NAME>",
			Type: model.ApplicationTypeFullStack,
			InboundAuthProfile: providers.InboundAuthProfile{
				ThemeID: "<THEME_ID>",
			},
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{
					Type: providers.OAuthInboundAuthType,
					OAuthConfig: &providers.OAuthConfigWithSecret{
						RedirectURIs: []string{"<REDIRECT_URI>"},
						GrantTypes: []providers.GrantType{
							providers.GrantTypeAuthorizationCode,
							providers.GrantTypeRefreshToken,
						},
						TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
						PKCERequired:            true,
						Scopes:                  model.DefaultScopes,
						Token: &providers.OAuthTokenConfig{
							IDToken: &providers.IDTokenConfig{
								UserAttributes: model.DefaultUserAttributes,
							},
						},
						UserInfo: &providers.UserInfoConfig{
							ResponseType:   providers.UserInfoResponseTypeJSON,
							UserAttributes: model.DefaultUserAttributes,
						},
					},
				},
			},
		},
		"m2m": {
			OUID: "<OU_ID>",
			Name: "<APP_NAME>",
			Type: model.ApplicationTypeM2M,
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{
					Type: providers.OAuthInboundAuthType,
					OAuthConfig: &providers.OAuthConfigWithSecret{
						GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
						TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
					},
				},
			},
		},
	}

	return nil, templates, nil
}

// getCommonSchemaModifiers returns the common schema modifiers for ApplicationDTO.
//
// The tools configure the same inbound authentication profile as the application API, which does not
// apply the subject attribute mapping, so the mapping is left out of their input.
func getCommonSchemaModifiers() []func(*jsonschema.Schema) {
	oauthCfg := oauthconfig.FromServerRuntime()
	return []func(*jsonschema.Schema){
		tool.WithRemove("", "subjectAttribute"),
		tool.WithEnum("inbound_auth_config.config", "grant_types", oauthCfg.OAuth.AllowedGrantTypes),
		tool.WithEnum("inbound_auth_config.config", "response_types", oauthCfg.OAuth.AllowedResponseTypes),
		tool.WithEnum("inbound_auth_config.config", "token_endpoint_auth_method", oauthCfg.OAuth.AllowedAuthMethods),
		tool.WithEnum("inbound_auth_config", "type", []string{string(providers.OAuthInboundAuthType)}),
	}
}

// getCreateAppSchema generates the schema for create_application tool.
func getCreateAppSchema() *jsonschema.Schema {
	modifiers := getCommonSchemaModifiers()
	modifiers = append(modifiers, tool.WithRemove("", "id"))
	return tool.GenerateSchema[model.ApplicationDTO](modifiers...)
}

// getUpdateAppSchema generates the schema for update_application tool. It also accepts the read-only
// status that get_application_by_id returns, so a get result can be sent back; the update ignores it.
func getUpdateAppSchema() *jsonschema.Schema {
	modifiers := getCommonSchemaModifiers()
	modifiers = append(modifiers, tool.WithRequired("", "id"), withReadOnlyStatus)
	return tool.GenerateSchema[model.ApplicationDTO](modifiers...)
}

// withReadOnlyStatus adds the read-only status property to the update_application schema.
func withReadOnlyStatus(root *jsonschema.Schema) {
	status := tool.GenerateSchema[providers.ApplicationStatusReport]()
	if status == nil {
		return
	}
	status.Description = "Effective access status, as get_application_by_id returns it. Read-only: ignored on update."
	status.ReadOnly = true
	root.Properties["status"] = status
}
