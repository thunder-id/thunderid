// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/mcp/tool"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// defaultConnectionOUHandle is the handle of the organization unit that owns a connection created without ouId.
const defaultConnectionOUHandle = "default"

// Names of the connection types whose rules differ in more than their fields.
const (
	connectionTypeGoogle = "google"
	connectionTypeGitHub = "github"
	connectionTypeOIDC   = "oidc"
)

// idpConnectionDetailUsages is the get_idp_connection detail that lists what uses the connection.
const idpConnectionDetailUsages = "usages"

// Names of the connection fields that vary by type, as the tools take and return them.
const (
	fieldAuthorizationEndpoint = "authorizationEndpoint"
	fieldTokenEndpoint         = "tokenEndpoint"
	fieldUserInfoEndpoint      = "userInfoEndpoint"
	fieldJwksEndpoint          = "jwksEndpoint"
	fieldIssuer                = "issuer"
	fieldTokenExchangeEnabled  = "tokenExchangeEnabled"
	fieldTrustedTokenAudience  = "trustedTokenAudience"
	fieldIDJagEnabled          = "idJagEnabled"
	fieldDescription           = "description"
	fieldScopes                = "scopes"
	fieldPrompt                = "prompt"
	fieldAttributeConfig       = "attributeConfiguration"
)

// idpConnectionTools provides the MCP tools for connections to external identity providers, such as Google
// sign-in or enterprise single sign-on. They go through the same service and request mapping as the
// /connections handlers, so the organization unit checks, the refusal of connections deployed by a control plane,
// secret retention and masking are the API's.
type idpConnectionTools struct {
	svc *service
}

// idpConnectionRule says which type-specific fields a connection type takes. Endpoints in required must be given
// when the connection is created.
type idpConnectionRule struct {
	required []string
	optional []string
}

// idpConnectionRules maps each connection type to the fields it takes beyond the ones every type takes.
var idpConnectionRules = map[string]idpConnectionRule{
	connectionTypeGoogle: {optional: []string{fieldJwksEndpoint, fieldIssuer, fieldTokenExchangeEnabled}},
	"github":             {},
	connectionTypeOIDC: {
		required: []string{fieldAuthorizationEndpoint, fieldTokenEndpoint},
		optional: []string{fieldUserInfoEndpoint, fieldJwksEndpoint, fieldIssuer, fieldTokenExchangeEnabled,
			fieldTrustedTokenAudience, fieldIDJagEnabled},
	},
	"oauth": {
		required: []string{fieldAuthorizationEndpoint, fieldTokenEndpoint},
		optional: []string{fieldUserInfoEndpoint},
	},
}

// idpConnectionTypes are the connection types the tools manage, in the order the list shows them.
var idpConnectionTypes = []string{connectionTypeGoogle, connectionTypeGitHub, connectionTypeOIDC, "oauth"}

// idpCommonOptionalFields are the optional fields every connection type takes.
var idpCommonOptionalFields = []string{fieldDescription, fieldScopes, fieldPrompt, fieldAttributeConfig}

// idpConnectionMCPInput is the create and update tool input. type is only for create, and id and clear only for
// update.
//
//nolint:lll
type idpConnectionMCPInput struct {
	ID                     string                            `json:"id,omitempty" jsonschema:"ID of the connection to change, from list_idp_connections"`
	Type                   string                            `json:"type,omitempty" jsonschema:"Kind of connection. google and github sign users in with those accounts. oidc connects any OpenID Connect provider, such as Okta or Microsoft Entra ID, and oauth any OAuth 2.0 provider that has no OpenID Connect. Can't be changed afterwards."`
	Name                   string                            `json:"name,omitempty" jsonschema:"Name administrators see, unique among connections"`
	Description            string                            `json:"description,omitempty" jsonschema:"What the connection is for"`
	OUID                   string                            `json:"ouId,omitempty" jsonschema:"ID of the organization unit that owns the connection. Defaults to the Default organization unit. Can't be changed afterwards."`
	ClientID               string                            `json:"clientId,omitempty" jsonschema:"Client ID of the app registered at the provider"`
	ClientSecret           string                            `json:"clientSecret,omitempty" jsonschema:"Client secret of the app registered at the provider. It is sent to the provider's token endpoint, stored encrypted and never returned: reads show ******. Never send ******. Leave it out on update to keep the stored one."`
	RedirectURI            string                            `json:"redirectUri,omitempty" jsonschema:"Where the provider sends users back after they sign in. Defaults to this deployment's sign-in callback, and the result returns it to register at the provider."`
	Scopes                 []string                          `json:"scopes,omitempty" jsonschema:"Scopes requested from the provider. google and oidc always include openid."`
	Prompt                 string                            `json:"prompt,omitempty" jsonschema:"Value for the provider's prompt parameter, such as select_account to always show the account chooser"`
	AuthorizationEndpoint  string                            `json:"authorizationEndpoint,omitempty" jsonschema:"oidc and oauth, required on create. Provider URL where users sign in. google and github already know theirs."`
	TokenEndpoint          string                            `json:"tokenEndpoint,omitempty" jsonschema:"oidc and oauth, required on create. Provider URL the client secret is sent to. Moving it to another origin (scheme, host or port) needs clientSecret again on update. google and github already know theirs."`
	UserInfoEndpoint       string                            `json:"userInfoEndpoint,omitempty" jsonschema:"oidc and oauth. Provider URL that returns the user's profile, which fills the user's attributes. An oauth provider without one carries the user in its access token."`
	JwksEndpoint           string                            `json:"jwksEndpoint,omitempty" jsonschema:"google and oidc. Provider URL of the keys its tokens are signed with, to verify them."`
	Issuer                 string                            `json:"issuer,omitempty" jsonschema:"google and oidc. Issuer the provider's tokens name, to verify them."`
	TokenExchangeEnabled   *bool                             `json:"tokenExchangeEnabled,omitempty" jsonschema:"google and oidc. Lets an app swap a token this provider issued for one from this server. Needs issuer and jwksEndpoint."`
	TrustedTokenAudience   string                            `json:"trustedTokenAudience,omitempty" jsonschema:"oidc. Audience a provider token must carry to be accepted for token exchange. Setting it turns token exchange on."`
	IDJagEnabled           *bool                             `json:"idJagEnabled,omitempty" jsonschema:"oidc. Trusts ID tokens this provider issued as identity assertions for the jwt-bearer grant (ID-JAG). Needs issuer and jwksEndpoint."`
	AttributeConfiguration *providers.AttributeConfiguration `json:"attributeConfiguration,omitempty" jsonschema:"How a user who signs in through the provider is matched to and filled in on a local user: which user type, which attributes, account linking and what stays in sync. On update it is replaced as a whole, so read it with get_idp_connection and send the complete section."`
	Clear                  []string                          `json:"clear,omitempty" jsonschema:"Update only. Optional fields to remove, by name, such as prompt or jwksEndpoint. A field left out keeps its value, and an empty string doesn't clear it. The required fields can't be cleared."`
}

// idpConnectionMCPOutput is a connection as the tools return it, with the client secret masked.
type idpConnectionMCPOutput struct {
	ID                       string                                   `json:"id"`
	Type                     string                                   `json:"type"`
	Name                     string                                   `json:"name"`
	Description              string                                   `json:"description,omitempty"`
	OUID                     string                                   `json:"ouId"`
	Shared                   bool                                     `json:"shared"`
	DeployedFromControlPlane bool                                     `json:"deployedFromControlPlane"`
	ClientID                 string                                   `json:"clientId"`
	ClientSecret             string                                   `json:"clientSecret"`
	RedirectURI              string                                   `json:"redirectUri"`
	Scopes                   []string                                 `json:"scopes,omitempty"`
	Prompt                   string                                   `json:"prompt,omitempty"`
	AuthorizationEndpoint    string                                   `json:"authorizationEndpoint,omitempty"`
	TokenEndpoint            string                                   `json:"tokenEndpoint,omitempty"`
	UserInfoEndpoint         string                                   `json:"userInfoEndpoint,omitempty"`
	JwksEndpoint             string                                   `json:"jwksEndpoint,omitempty"`
	Issuer                   string                                   `json:"issuer,omitempty"`
	TokenExchangeEnabled     *bool                                    `json:"tokenExchangeEnabled,omitempty"`
	TrustedTokenAudience     string                                   `json:"trustedTokenAudience,omitempty"`
	IDJagEnabled             *bool                                    `json:"idJagEnabled,omitempty"`
	AttributeConfiguration   *providers.AttributeConfiguration        `json:"attributeConfiguration,omitempty"`
	Usages                   *resourcedependency.DependenciesResponse `json:"usages,omitempty"`
	Notice                   string                                   `json:"notice,omitempty"`
}

// listIDPConnectionsMCPInput is the input of the list_idp_connections tool.
//
//nolint:lll
type listIDPConnectionsMCPInput struct {
	Type string `json:"type,omitempty" jsonschema:"Only connections of this kind: google, github, oidc or oauth"`
}

// getIDPConnectionMCPInput is the input of the get_idp_connection tool.
//
//nolint:lll
type getIDPConnectionMCPInput struct {
	ID      string   `json:"id" jsonschema:"ID of the connection, from list_idp_connections or create_idp_connection"`
	Include []string `json:"include,omitempty" jsonschema:"Details to add. usages: the apps, flows and other resources that use the connection."`
}

// idpConnectionMCPItem is one connection in the list.
type idpConnectionMCPItem struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Description              string `json:"description,omitempty"`
	Type                     string `json:"type"`
	OUID                     string `json:"ouId"`
	Shared                   bool   `json:"shared"`
	DeployedFromControlPlane bool   `json:"deployedFromControlPlane"`
}

// idpConnectionListMCPResponse is the list_idp_connections output.
type idpConnectionListMCPResponse struct {
	TotalResults int                    `json:"totalResults"`
	Connections  []idpConnectionMCPItem `json:"connections"`
}

// registerIDPConnectionMCPTools registers the identity provider connection MCP tools with the server.
func registerIDPConnectionMCPTools(server *mcp.Server, svc *service) {
	tools := &idpConnectionTools{svc: svc}
	types := idpConnectionTypes

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_idp_connections",
		Description: `Find the connections that let users sign in with an external identity provider, such as ` +
			`Google, GitHub or a company's single sign-on. Use it to check whether a provider is already ` +
			`connected before creating one. Returns each connection's ID, name, type, organization unit, ` +
			`whether it is shared from another organization unit and whether a control plane deployed it. ` +
			`The list isn't paged.`,
		InputSchema: tool.GenerateSchema[listIDPConnectionsMCPInput](tool.WithEnum("", "type", types)),
		Annotations: &mcp.ToolAnnotations{
			Title: "List Identity Provider Connections", ReadOnlyHint: true, OpenWorldHint: new(false)},
	}, tools.listIDPConnections)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_idp_connection",
		Description: `Get one connection to an external identity provider, with every setting. The client ` +
			`secret is returned as ******. With include usages, also the apps, flows and other resources that ` +
			`use it, which shows what changing it affects.`,
		InputSchema: tool.GenerateSchema[getIDPConnectionMCPInput](
			tool.WithEnum("", "include", []string{idpConnectionDetailUsages})),
		Annotations: &mcp.ToolAnnotations{
			Title: "Get Identity Provider Connection", ReadOnlyHint: true, OpenWorldHint: new(false)},
	}, tools.getIDPConnection)

	mcp.AddTool(server, &mcp.Tool{
		Name: "create_idp_connection",
		Description: `Add sign-in with an external identity provider, such as Google, GitHub or a company's ` +
			`single sign-on, by creating a connection to it. Register the app at the provider first and give ` +
			`its client ID and client secret. google and github need nothing else, because they know their ` +
			`endpoints. oidc and oauth also need authorizationEndpoint and tokenEndpoint. An oidc connection ` +
			`with idJagEnabled true only trusts tokens from the provider, so it needs issuer and jwksEndpoint ` +
			`instead of the client and sign-in endpoints. Without redirectUri, ` +
			`the connection uses this deployment's sign-in callback, and the result returns it to register at ` +
			`the provider. Without ouId, the connection goes in the Default organization unit. A request with ` +
			`anything wrong creates nothing, and the error names every problem. Creating a connection doesn't ` +
			`turn sign-in on: the connection only signs users in once the sign-in flow of an application uses ` +
			`it. The client secret is stored encrypted and never returned. Check list_idp_connections first, ` +
			`as a name that is taken is refused.`,
		InputSchema: tool.GenerateSchema[idpConnectionMCPInput](
			tool.WithEnum("", "type", types),
			tool.WithRemove("", "id", "clear"),
			tool.WithRequired("", "type", "name")),
		Annotations: &mcp.ToolAnnotations{
			Title: "Create Identity Provider Connection", DestructiveHint: new(false), IdempotentHint: false,
			OpenWorldHint: new(false)},
	}, tools.createIDPConnection)

	mcp.AddTool(server, &mcp.Tool{
		Name: "update_idp_connection",
		Description: `Change a connection to an external identity provider, such as rotating its client secret ` +
			`or adding a scope. Send only what changes: a field left out keeps its value, and clear removes ` +
			`optional fields by name. Sending clientSecret replaces the stored secret, and leaving it out keeps ` +
			`it, except when tokenEndpoint moves to another origin (scheme, host or port), which needs ` +
			`clientSecret again so the stored one isn't sent there. The type and the organization unit can't ` +
			`change. attributeConfiguration is replaced as a whole when given. Changes apply to the next ` +
			`sign-in through the connection. A ` +
			`connection a control plane deployed, one shared from another organization unit and one declared in ` +
			`a file are refused.`,
		InputSchema: tool.GenerateSchema[idpConnectionMCPInput](
			tool.WithRemove("", "type"),
			tool.WithRequired("", "id")),
		Annotations: &mcp.ToolAnnotations{
			Title: "Update Identity Provider Connection", DestructiveHint: new(true), IdempotentHint: true,
			OpenWorldHint: new(false)},
	}, tools.updateIDPConnection)
}

// listIDPConnections handles the list_idp_connections tool call.
func (t *idpConnectionTools) listIDPConnections(ctx context.Context, _ *mcp.CallToolRequest,
	input listIDPConnectionsMCPInput) (*mcp.CallToolResult, *idpConnectionListMCPResponse, error) {
	wanted := idpConnectionTypes
	if input.Type != "" {
		if _, ok := idpTypeForConnectionType(input.Type); !ok {
			return nil, nil, fmt.Errorf("failed to list connections: type must be one of %s",
				strings.Join(idpConnectionTypes, ", "))
		}
		wanted = []string{input.Type}
	}

	items := []idpConnectionMCPItem{}
	for _, connectionType := range wanted {
		idpType, _ := idpTypeForConnectionType(connectionType)
		instances, svcErr := t.svc.listByType(ctx, idpType)
		if svcErr != nil {
			return nil, nil, fmt.Errorf("failed to list connections: %s", svcErr.ErrorDescription)
		}
		for _, instance := range instances {
			items = append(items, idpConnectionMCPItem{
				ID: instance.ID, Name: instance.Name, Description: instance.Description, Type: instance.Type,
				OUID: instance.OUID, Shared: instance.IsOwnedByOU != nil && !*instance.IsOwnedByOU,
			})
		}
	}
	err := managedresource.MarkDeployed(ctx, t.svc.managed, items,
		func(item *idpConnectionMCPItem) string { return item.ID },
		func(item *idpConnectionMCPItem) { item.DeployedFromControlPlane = true },
		managedresource.TypeConnection)
	if err != nil {
		return nil, nil, internalFailure("list connections")
	}
	return nil, &idpConnectionListMCPResponse{TotalResults: len(items), Connections: items}, nil
}

// getIDPConnection handles the get_idp_connection tool call.
func (t *idpConnectionTools) getIDPConnection(ctx context.Context, _ *mcp.CallToolRequest,
	input getIDPConnectionMCPInput) (*mcp.CallToolResult, *idpConnectionMCPOutput, error) {
	for _, detail := range input.Include {
		if detail != idpConnectionDetailUsages {
			return nil, nil, fmt.Errorf("failed to get the connection: include can only be %s",
				idpConnectionDetailUsages)
		}
	}
	dto, owned, svcErr := t.readConnection(ctx, input.ID)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to get the connection: %s", svcErr.ErrorDescription)
	}
	out, err := t.output(ctx, dto)
	if err != nil {
		return nil, nil, internalFailure("get the connection")
	}
	out.Shared = !owned
	if slices.Contains(input.Include, idpConnectionDetailUsages) {
		usages, svcErr := t.svc.usagesByType(ctx, dto.Type, dto.ID)
		if svcErr != nil {
			return nil, nil, fmt.Errorf("failed to get the connection: %s", svcErr.ErrorDescription)
		}
		out.Usages = usages
	}
	return nil, out, nil
}

// createIDPConnection handles the create_idp_connection tool call.
func (t *idpConnectionTools) createIDPConnection(ctx context.Context, _ *mcp.CallToolRequest,
	input idpConnectionMCPInput) (*mcp.CallToolResult, *idpConnectionMCPOutput, error) {
	if _, ok := idpTypeForConnectionType(input.Type); !ok {
		return nil, nil, fmt.Errorf("cannot create the connection, so nothing was created: type must be one of %s",
			strings.Join(idpConnectionTypes, ", "))
	}
	if problems := validateIDPConnectionCreate(input); len(problems) > 0 {
		return nil, nil, fmt.Errorf("cannot create the connection, so nothing was created: %s",
			strings.Join(problems, "; "))
	}
	if input.RedirectURI == "" && (!input.isTrustOnly(input.Type) || strings.TrimSpace(input.ClientID) != "") {
		if input.RedirectURI = defaultIDPRedirectURI(); input.RedirectURI == "" {
			return nil, nil, errors.New("cannot create the connection, so nothing was created: " +
				"this deployment has no sign-in callback to default redirectUri to, so give redirectUri")
		}
	}

	dto, err := input.toDTO(input.Type)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create the connection: %s", idpMappingServiceError(err).ErrorDescription)
	}
	if dto.OUID == "" {
		dto.OUHandle = defaultConnectionOUHandle
		if svcErr := t.svc.idpService.ResolveIdentityProviderOU(ctx, dto); svcErr != nil {
			return nil, nil, fmt.Errorf("failed to create the connection: %s", svcErr.ErrorDescription)
		}
		dto.OUHandle = ""
	}
	created, svcErr := t.svc.create(ctx, dto)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to create the connection: %s", svcErr.ErrorDescription)
	}
	out, err := t.savedOutput(ctx, created)
	if err != nil {
		return nil, nil, internalFailure("create the connection")
	}
	if out.RedirectURI == "" {
		out.Notice = strings.TrimSpace("The connection only trusts tokens the provider issues, and signs no one in. " +
			out.Notice)
		return nil, out, nil
	}
	registerNotice := fmt.Sprintf("Register %s as the redirect URI of the app at the provider. The connection "+
		"doesn't sign anyone in until the sign-in flow of an application uses it: see update_flow and "+
		"update_application.", out.RedirectURI)
	out.Notice = strings.TrimSpace(registerNotice + " " + out.Notice)
	return nil, out, nil
}

// updateIDPConnection handles the update_idp_connection tool call.
func (t *idpConnectionTools) updateIDPConnection(ctx context.Context, _ *mcp.CallToolRequest,
	input idpConnectionMCPInput) (*mcp.CallToolResult, *idpConnectionMCPOutput, error) {
	existing, svcErr := t.svc.idpService.GetIdentityProvider(ctx, input.ID)
	if svcErr == nil {
		if _, ok := idpVendorName(existing.Type); !ok {
			svcErr = &idp.ErrorIDPNotFound
		}
	}
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update the connection: %s", svcErr.ErrorDescription)
	}
	if svcErr := t.svc.checkConnectionWrite(ctx, security.ActionUpdateConnection, existing.ID,
		existing.OUID); svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update the connection: %s", svcErr.ErrorDescription)
	}
	connectionType, _ := idpVendorName(existing.Type)
	if problems := validateIDPConnectionUpdate(connectionType, existing.OUID, input); len(problems) > 0 {
		return nil, nil, fmt.Errorf("cannot update the connection, so nothing was changed: %s",
			strings.Join(problems, "; "))
	}

	merged, err := idpConnectionFromDTO(*existing)
	if err != nil {
		return nil, nil, internalFailure("update the connection")
	}
	merged.ClientSecret = ""
	merged.apply(input)
	if merged.TrustedTokenAudience != "" && slices.Contains(input.Clear, fieldTokenExchangeEnabled) {
		return nil, nil, fmt.Errorf("cannot update the connection, so nothing was changed: %s can't be cleared "+
			"while %s is set, as that turns token exchange on; send %s as false, or clear %s too",
			fieldTokenExchangeEnabled, fieldTrustedTokenAudience, fieldTokenExchangeEnabled,
			fieldTrustedTokenAudience)
	}
	dto, err := merged.toDTO(connectionType)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to update the connection: %s", idpMappingServiceError(err).ErrorDescription)
	}
	if connectionType == connectionTypeGoogle || connectionType == connectionTypeGitHub {
		dto.Properties = keepStoredEndpoints(dto.Properties, existing.Properties)
	}
	updated, svcErr := t.svc.update(ctx, existing.Type, existing.ID, dto)
	if svcErr != nil {
		return nil, nil, fmt.Errorf("failed to update the connection: %s", svcErr.ErrorDescription)
	}
	out, err := t.savedOutput(ctx, updated)
	if err != nil {
		return nil, nil, internalFailure("update the connection")
	}
	return nil, out, nil
}

// keepStoredEndpoints adds the stored sign-in endpoints a google or github update leaves out. These types take no
// endpoint settings, so the request mapping carries none, and the service would reseed the provider defaults over a
// stored override.
func keepStoredEndpoints(properties, stored []cmodels.Property) []cmodels.Property {
	for _, name := range []string{idp.PropAuthorizationEndpoint, idp.PropTokenEndpoint, idp.PropUserInfoEndpoint} {
		if hasProperty(properties, name) {
			continue
		}
		if i := slices.IndexFunc(stored, func(p cmodels.Property) bool { return p.GetName() == name }); i >= 0 {
			properties = append(properties, stored[i])
		}
	}
	return properties
}

// internalFailure is the error a tool returns when the service fails in a way the caller can't act on.
func internalFailure(action string) error {
	return fmt.Errorf("failed to %s: %s", action, tidcommon.InternalServerError.ErrorDescription)
}

// readConnection reads a connection of any type the tools manage, and whether the organization unit reading it owns
// it. A connection of another type is not found, as it is not one of these.
func (t *idpConnectionTools) readConnection(ctx context.Context, id string) (*providers.IDPDTO, bool,
	*tidcommon.ServiceError) {
	dto, svcErr := t.svc.idpService.GetIdentityProvider(ctx, id)
	if svcErr != nil {
		return nil, false, svcErr
	}
	if _, ok := idpVendorName(dto.Type); !ok {
		return nil, false, &idp.ErrorIDPNotFound
	}
	return t.svc.getByType(ctx, dto.Type, id)
}

// output renders a connection with its client secret masked, and says whether a control plane deployed it.
func (t *idpConnectionTools) output(ctx context.Context, dto *providers.IDPDTO) (*idpConnectionMCPOutput, error) {
	out, err := renderIDPConnection(dto)
	if err != nil {
		return nil, err
	}
	if out.DeployedFromControlPlane, err = managedresource.IsDeployed(ctx, t.svc.managed, dto.ID,
		managedresource.TypeConnection); err != nil {
		return nil, err
	}
	return out, nil
}

// savedOutput renders a connection that was just written. The write can't be undone, so a failed read of the
// deployed mark doesn't fail the call: the saved connection is returned with a warning instead.
func (t *idpConnectionTools) savedOutput(ctx context.Context, dto *providers.IDPDTO) (*idpConnectionMCPOutput, error) {
	out, err := renderIDPConnection(dto)
	if err != nil {
		return nil, err
	}
	if out.DeployedFromControlPlane, err = managedresource.IsDeployed(ctx, t.svc.managed, dto.ID,
		managedresource.TypeConnection); err != nil {
		out.Notice = "The connection was saved, but whether a control plane deployed it could not be read, so " +
			"deployedFromControlPlane may be wrong. Use get_idp_connection to check."
	}
	return out, nil
}

// renderIDPConnection maps a connection to the tool output, with its client secret masked.
func renderIDPConnection(dto *providers.IDPDTO) (*idpConnectionMCPOutput, error) {
	settings, err := idpConnectionFromDTO(*dto)
	if err != nil {
		return nil, err
	}
	connectionType, _ := idpVendorName(dto.Type)
	return &idpConnectionMCPOutput{
		ID: dto.ID, Type: connectionType, Name: settings.Name, Description: settings.Description, OUID: dto.OUID,
		ClientID: settings.ClientID, ClientSecret: settings.ClientSecret,
		RedirectURI: settings.RedirectURI, Scopes: settings.Scopes, Prompt: settings.Prompt,
		AuthorizationEndpoint: settings.AuthorizationEndpoint, TokenEndpoint: settings.TokenEndpoint,
		UserInfoEndpoint: settings.UserInfoEndpoint, JwksEndpoint: settings.JwksEndpoint, Issuer: settings.Issuer,
		TokenExchangeEnabled: settings.TokenExchangeEnabled, TrustedTokenAudience: settings.TrustedTokenAudience,
		IDJagEnabled: settings.IDJagEnabled, AttributeConfiguration: settings.AttributeConfiguration,
	}, nil
}

// idpTypeForConnectionType returns the identity provider type a connection type name stands for.
func idpTypeForConnectionType(name string) (providers.IDPType, bool) {
	for _, vendor := range idpBackedVendors {
		if vendor.name == name {
			return vendor.idpType, true
		}
	}
	return "", false
}

// defaultIDPRedirectURI returns the sign-in callback of this deployment, or empty when it has none.
func defaultIDPRedirectURI() string {
	if !config.IsServerRuntimeInitialized() {
		return ""
	}
	callback := config.GetServerRuntime().GateClientCallbackURL
	if callback == nil {
		return ""
	}
	return callback.String()
}

// toDTO maps the settings through the request mapping of the connection type, so a tool call is mapped and rejected
// as the API's request is.
func (in idpConnectionMCPInput) toDTO(connectionType string) (*providers.IDPDTO, error) {
	switch connectionType {
	case connectionTypeGoogle:
		return googleToIDPDTO(googleConnectionRequest{
			Name: in.Name, Description: in.Description, OUID: in.OUID, ClientID: in.ClientID,
			ClientSecret: in.ClientSecret, RedirectURI: in.RedirectURI, Scopes: in.Scopes, Prompt: in.Prompt,
			JwksEndpoint: in.JwksEndpoint, Issuer: in.Issuer, TokenExchangeEnabled: in.TokenExchangeEnabled,
			AttributeConfiguration: in.AttributeConfiguration,
		})
	case connectionTypeGitHub:
		return githubToIDPDTO(githubConnectionRequest{
			Name: in.Name, Description: in.Description, OUID: in.OUID, ClientID: in.ClientID,
			ClientSecret: in.ClientSecret, RedirectURI: in.RedirectURI, Scopes: in.Scopes, Prompt: in.Prompt,
			AttributeConfiguration: in.AttributeConfiguration,
		})
	case connectionTypeOIDC:
		return oidcToIDPDTO(oidcConnectionRequest{
			Name: in.Name, Description: in.Description, OUID: in.OUID, ClientID: in.ClientID,
			ClientSecret: in.ClientSecret, RedirectURI: in.RedirectURI,
			AuthorizationEndpoint: in.AuthorizationEndpoint, TokenEndpoint: in.TokenEndpoint,
			UserInfoEndpoint: in.UserInfoEndpoint, JwksEndpoint: in.JwksEndpoint, Issuer: in.Issuer,
			Scopes: in.Scopes, Prompt: in.Prompt, TokenExchangeEnabled: in.TokenExchangeEnabled,
			TrustedTokenAudience: in.TrustedTokenAudience, IDJagEnabled: in.IDJagEnabled,
			AttributeConfiguration: in.AttributeConfiguration,
		})
	default:
		return oauthToIDPDTO(oauthConnectionRequest{
			Name: in.Name, Description: in.Description, OUID: in.OUID, ClientID: in.ClientID,
			ClientSecret: in.ClientSecret, RedirectURI: in.RedirectURI,
			AuthorizationEndpoint: in.AuthorizationEndpoint, TokenEndpoint: in.TokenEndpoint,
			UserInfoEndpoint: in.UserInfoEndpoint, Scopes: in.Scopes, Prompt: in.Prompt,
			AttributeConfiguration: in.AttributeConfiguration,
		})
	}
}

// idpConnectionFromDTO maps a stored connection to settings through the response mapping of its type, which masks
// the client secret.
func idpConnectionFromDTO(dto providers.IDPDTO) (idpConnectionMCPInput, error) {
	switch dto.Type {
	case providers.IDPTypeGoogle:
		resp, err := googleFromIDPDTO(dto)
		return idpConnectionMCPInput{Name: resp.Name, Description: resp.Description, ClientID: resp.ClientID,
			ClientSecret: resp.ClientSecret, RedirectURI: resp.RedirectURI, Scopes: resp.Scopes, Prompt: resp.Prompt,
			JwksEndpoint: resp.JwksEndpoint, Issuer: resp.Issuer, TokenExchangeEnabled: resp.TokenExchangeEnabled,
			AttributeConfiguration: resp.AttributeConfiguration}, err
	case providers.IDPTypeGitHub:
		resp, err := githubFromIDPDTO(dto)
		return idpConnectionMCPInput{Name: resp.Name, Description: resp.Description, ClientID: resp.ClientID,
			ClientSecret: resp.ClientSecret, RedirectURI: resp.RedirectURI, Scopes: resp.Scopes, Prompt: resp.Prompt,
			AttributeConfiguration: resp.AttributeConfiguration}, err
	case providers.IDPTypeOIDC:
		resp, err := oidcFromIDPDTO(dto)
		return idpConnectionMCPInput{Name: resp.Name, Description: resp.Description, ClientID: resp.ClientID,
			ClientSecret: resp.ClientSecret, RedirectURI: resp.RedirectURI,
			AuthorizationEndpoint: resp.AuthorizationEndpoint, TokenEndpoint: resp.TokenEndpoint,
			UserInfoEndpoint: resp.UserInfoEndpoint, JwksEndpoint: resp.JwksEndpoint, Issuer: resp.Issuer,
			Scopes: resp.Scopes, Prompt: resp.Prompt, TokenExchangeEnabled: resp.TokenExchangeEnabled,
			TrustedTokenAudience: resp.TrustedTokenAudience, IDJagEnabled: resp.IDJagEnabled,
			AttributeConfiguration: resp.AttributeConfiguration}, err
	default:
		resp, err := oauthFromIDPDTO(dto)
		return idpConnectionMCPInput{Name: resp.Name, Description: resp.Description, ClientID: resp.ClientID,
			ClientSecret: resp.ClientSecret, RedirectURI: resp.RedirectURI,
			AuthorizationEndpoint: resp.AuthorizationEndpoint, TokenEndpoint: resp.TokenEndpoint,
			UserInfoEndpoint: resp.UserInfoEndpoint, Scopes: resp.Scopes, Prompt: resp.Prompt,
			AttributeConfiguration: resp.AttributeConfiguration}, err
	}
}

// apply overlays the fields an update gives on the settings, then removes the fields it clears.
func (in *idpConnectionMCPInput) apply(update idpConnectionMCPInput) {
	setString(&in.Name, update.Name)
	setString(&in.Description, update.Description)
	setString(&in.ClientID, update.ClientID)
	setString(&in.ClientSecret, update.ClientSecret)
	setString(&in.RedirectURI, update.RedirectURI)
	setString(&in.Prompt, update.Prompt)
	setString(&in.AuthorizationEndpoint, update.AuthorizationEndpoint)
	setString(&in.TokenEndpoint, update.TokenEndpoint)
	setString(&in.UserInfoEndpoint, update.UserInfoEndpoint)
	setString(&in.JwksEndpoint, update.JwksEndpoint)
	setString(&in.Issuer, update.Issuer)
	setString(&in.TrustedTokenAudience, update.TrustedTokenAudience)
	if update.Scopes != nil {
		in.Scopes = update.Scopes
	}
	if update.TokenExchangeEnabled != nil {
		in.TokenExchangeEnabled = update.TokenExchangeEnabled
	}
	if update.IDJagEnabled != nil {
		in.IDJagEnabled = update.IDJagEnabled
	}
	if update.AttributeConfiguration != nil {
		in.AttributeConfiguration = update.AttributeConfiguration
	}
	for _, field := range update.Clear {
		in.clearField(field)
	}
}

// setString replaces the target with the value unless the value is empty.
func setString(target *string, value string) {
	if value != "" {
		*target = value
	}
}

// clearField removes the optional field of the given name.
func (in *idpConnectionMCPInput) clearField(name string) {
	switch name {
	case fieldDescription:
		in.Description = ""
	case fieldScopes:
		in.Scopes = nil
	case fieldPrompt:
		in.Prompt = ""
	case fieldAttributeConfig:
		in.AttributeConfiguration = nil
	case fieldUserInfoEndpoint:
		in.UserInfoEndpoint = ""
	case fieldJwksEndpoint:
		in.JwksEndpoint = ""
	case fieldIssuer:
		in.Issuer = ""
	case fieldTokenExchangeEnabled:
		in.TokenExchangeEnabled = nil
	case fieldTrustedTokenAudience:
		in.TrustedTokenAudience = ""
	case fieldIDJagEnabled:
		in.IDJagEnabled = nil
	}
}

// givenFields returns the names of the optional fields the input gives.
func (in idpConnectionMCPInput) givenFields() []string {
	given := []struct {
		name string
		set  bool
	}{
		{fieldDescription, in.Description != ""},
		{fieldScopes, in.Scopes != nil},
		{fieldPrompt, in.Prompt != ""},
		{fieldAttributeConfig, in.AttributeConfiguration != nil},
		{fieldAuthorizationEndpoint, in.AuthorizationEndpoint != ""},
		{fieldTokenEndpoint, in.TokenEndpoint != ""},
		{fieldUserInfoEndpoint, in.UserInfoEndpoint != ""},
		{fieldJwksEndpoint, in.JwksEndpoint != ""},
		{fieldIssuer, in.Issuer != ""},
		{fieldTokenExchangeEnabled, in.TokenExchangeEnabled != nil},
		{fieldTrustedTokenAudience, in.TrustedTokenAudience != ""},
		{fieldIDJagEnabled, in.IDJagEnabled != nil},
	}
	var names []string
	for _, field := range given {
		if field.set {
			names = append(names, field.name)
		}
	}
	return names
}

// stringField returns the trimmed value of an endpoint or issuer field, as the request mapping reads it.
func (in idpConnectionMCPInput) stringField(name string) string {
	switch name {
	case fieldAuthorizationEndpoint:
		return strings.TrimSpace(in.AuthorizationEndpoint)
	case fieldTokenEndpoint:
		return strings.TrimSpace(in.TokenEndpoint)
	case fieldUserInfoEndpoint:
		return strings.TrimSpace(in.UserInfoEndpoint)
	case fieldJwksEndpoint:
		return strings.TrimSpace(in.JwksEndpoint)
	case fieldIssuer:
		return strings.TrimSpace(in.Issuer)
	}
	return ""
}

// turnsOnTokenExchange reports whether a new connection takes token exchange settings that need an issuer and a
// jwks endpoint: the flag set to true, a trusted audience that switches it on, or an ID-JAG setting. Only the
// settings the connection type takes count, as the others are refused on their own.
func (in idpConnectionMCPInput) turnsOnTokenExchange(rule idpConnectionRule) bool {
	if in.IDJagEnabled != nil && rule.takesField(fieldIDJagEnabled) {
		return true
	}
	if in.TokenExchangeEnabled != nil && rule.takesField(fieldTokenExchangeEnabled) {
		return *in.TokenExchangeEnabled
	}
	return rule.takesField(fieldTrustedTokenAudience) && strings.TrimSpace(in.TrustedTokenAudience) != ""
}

// isTrustOnly reports whether the input is an oidc connection the service accepts without client credentials or
// sign-in endpoints: one with token exchange on, as the flag or a trusted audience says, or with an ID-JAG
// setting. It then needs an issuer and a jwks endpoint instead.
func (in idpConnectionMCPInput) isTrustOnly(connectionType string) bool {
	return connectionType == connectionTypeOIDC && in.turnsOnTokenExchange(idpConnectionRules[connectionType])
}

// hasEffectiveScope reports whether any of the scopes is more than blank, as a list of blanks maps to no scopes.
func hasEffectiveScope(scopes []string) bool {
	return slices.ContainsFunc(scopes, func(scope string) bool { return strings.TrimSpace(scope) != "" })
}

// blankFields returns a problem for each text field that is given but blank, as the request mapping drops a blank
// value and the call would otherwise report a change that does not happen. Fields in skip are already reported.
func (in idpConnectionMCPInput) blankFields(skip map[string]bool) []string {
	var problems []string
	for _, field := range []struct{ name, value string }{
		{"name", in.Name}, {"clientId", in.ClientID}, {"clientSecret", in.ClientSecret},
		{"redirectUri", in.RedirectURI}, {fieldPrompt, in.Prompt},
		{fieldAuthorizationEndpoint, in.AuthorizationEndpoint}, {fieldTokenEndpoint, in.TokenEndpoint},
		{fieldUserInfoEndpoint, in.UserInfoEndpoint}, {fieldJwksEndpoint, in.JwksEndpoint},
		{fieldIssuer, in.Issuer}, {fieldTrustedTokenAudience, in.TrustedTokenAudience},
	} {
		if field.value != "" && strings.TrimSpace(field.value) == "" && !skip[field.name] {
			problems = append(problems, fmt.Sprintf("%s is blank, so leave it out, or use clear to remove an "+
				"optional field", field.name))
		}
	}
	return problems
}

// typeSpecificFieldsSet returns the names of the type-specific fields the input gives.
func (in idpConnectionMCPInput) typeSpecificFieldsSet() []string {
	return slices.DeleteFunc(in.givenFields(), func(name string) bool {
		return slices.Contains(idpCommonOptionalFields, name)
	})
}

// takesField reports whether a connection type takes the type-specific field.
func (r idpConnectionRule) takesField(name string) bool {
	return slices.Contains(r.required, name) || slices.Contains(r.optional, name)
}

// validateIDPConnectionCreate returns every problem that stops a connection from being created.
func validateIDPConnectionCreate(input idpConnectionMCPInput) []string {
	var problems []string
	missing := map[string]bool{}
	trustOnly := input.isTrustOnly(input.Type)
	for _, required := range []struct {
		name, value string
		needed      bool
	}{
		{"name", input.Name, true}, {"clientId", input.ClientID, !trustOnly},
		{"clientSecret", input.ClientSecret, !trustOnly},
	} {
		if required.needed && strings.TrimSpace(required.value) == "" {
			problems = append(problems, required.name+" is required")
			missing[required.name] = true
		}
	}
	rule := idpConnectionRules[input.Type]
	for _, endpoint := range rule.required {
		if !trustOnly && input.stringField(endpoint) == "" {
			problems = append(problems, fmt.Sprintf("%s is required for %s connections", endpoint, input.Type))
			missing[endpoint] = true
		}
	}
	if input.turnsOnTokenExchange(rule) {
		for _, name := range []string{fieldIssuer, fieldJwksEndpoint} {
			if input.stringField(name) == "" && !slices.Contains(rule.required, name) {
				problems = append(problems, fmt.Sprintf("%s is required when token exchange is on", name))
				missing[name] = true
			}
		}
	}
	problems = append(problems, input.blankFields(missing)...)
	if input.ClientSecret == maskedSecretValue {
		problems = append(problems, "clientSecret is the mask a read returns, so send the secret itself")
	}
	problems = append(problems, notTakenFields(input.Type, input)...)
	if input.ID != "" {
		problems = append(problems, "id is only for update_idp_connection")
	}
	if len(input.Clear) > 0 {
		problems = append(problems, "clear is only for update_idp_connection")
	}
	if input.AttributeConfiguration != nil {
		problems = append(problems, idp.InvalidSyncModes(input.AttributeConfiguration)...)
	}
	return problems
}

// validateIDPConnectionUpdate returns every problem that stops a connection from being updated.
func validateIDPConnectionUpdate(connectionType, ownerOUID string, input idpConnectionMCPInput) []string {
	var problems []string
	if input.ClientSecret == maskedSecretValue {
		problems = append(problems, "clientSecret is the mask a read returns, so send the secret itself, "+
			"or leave it out to keep the stored one")
	}
	if input.OUID != "" && input.OUID != ownerOUID {
		problems = append(problems, "ouId can't be changed")
	}
	problems = append(problems, input.blankFields(nil)...)
	problems = append(problems, notTakenFields(connectionType, input)...)
	if input.AttributeConfiguration != nil {
		problems = append(problems, idp.InvalidSyncModes(input.AttributeConfiguration)...)
	}
	clearable := clearableFields(connectionType)
	given := input.givenFields()
	if input.Scopes != nil && !hasEffectiveScope(input.Scopes) && !slices.Contains(clearable, fieldScopes) {
		problems = append(problems, fmt.Sprintf("scopes can't be emptied on a %s connection, as the default "+
			"scopes are applied again; send the scopes you want instead", connectionType))
	}
	for _, field := range input.Clear {
		if field == fieldJwksEndpoint && connectionType == connectionTypeGoogle {
			problems = append(problems, "jwksEndpoint can't be cleared on a google connection, as the provider's "+
				"default endpoint is applied again; send the endpoint you want instead")
		} else if field == fieldScopes && !slices.Contains(clearable, field) {
			problems = append(problems, fmt.Sprintf("scopes can't be cleared on a %s connection, as the default "+
				"scopes are applied again; send the scopes you want instead", connectionType))
		} else if !slices.Contains(clearable, field) {
			problems = append(problems, fmt.Sprintf("%s can't be cleared on a %s connection, only %s",
				field, connectionType, strings.Join(clearable, ", ")))
		} else if slices.Contains(given, field) {
			problems = append(problems, fmt.Sprintf("%s is both given and cleared", field))
		}
	}
	if len(problems) == 0 && !input.changesAnything() {
		problems = append(problems, "no change was given")
	}
	return problems
}

// notTakenFields returns a problem for each type-specific field the connection type doesn't take.
func notTakenFields(connectionType string, input idpConnectionMCPInput) []string {
	rule := idpConnectionRules[connectionType]
	var problems []string
	for _, name := range input.typeSpecificFieldsSet() {
		if !rule.takesField(name) {
			problems = append(problems, fmt.Sprintf("%s doesn't apply to %s connections", name, connectionType))
		}
	}
	return problems
}

// clearableFields returns the optional fields of a connection type, which an update may clear.
func clearableFields(connectionType string) []string {
	rule := idpConnectionRules[connectionType]
	common := slices.Clone(idpCommonOptionalFields)
	if connectionType != "oauth" {
		common = slices.DeleteFunc(common, func(name string) bool { return name == fieldScopes })
	}
	optional := rule.optional
	if connectionType == connectionTypeGoogle {
		optional = slices.DeleteFunc(slices.Clone(optional), func(name string) bool {
			return name == fieldJwksEndpoint
		})
	}
	return append(common, optional...)
}

// changesAnything reports whether an update gives a field or clears one.
func (in idpConnectionMCPInput) changesAnything() bool {
	return len(in.Clear) > 0 || len(in.givenFields()) > 0 || in.Name != "" || in.ClientID != "" ||
		in.ClientSecret != "" || in.RedirectURI != ""
}
