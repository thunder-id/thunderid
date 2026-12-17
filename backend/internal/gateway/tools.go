// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/system/export"
	"github.com/thunder-id/thunderid/internal/variablestore"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// gatewayTools serve, as MCP tools, what the gateway, configuration version and gateway store APIs
// serve over REST: the gateways and what each runs, the captured versions, deploying a version,
// promoting what one gateway runs to another, rolling a gateway back, and the values a gateway fills
// configuration with.
//
// Each tool answers with the body its REST endpoint answers with, so a client that works with one
// works with the other: a list is given under a key, since a tool answers with an object.
type gatewayTools struct {
	gateways ServiceInterface
	versions VersionServiceInterface
	applied  AppliedConfigurationServiceInterface
	stores   StoreServiceInterface
}

// restBody is a tool's answer: the REST endpoint's body as an object.
type restBody = map[string]any

type gatewayInput struct {
	GatewayID string `json:"gatewayId" jsonschema:"The ID of the gateway"`
}

type versionInput struct {
	//nolint:lll
	Version string `json:"version" jsonschema:"The version's hash, a prefix of at least seven of its characters, latest, or current (the configuration as it stands, not captured)"`
}

type captureInput struct {
	Name string `json:"name,omitempty" jsonschema:"A name for the version"`
	Note string `json:"note,omitempty" jsonschema:"What the version is for"`
	//nolint:lll
	Selection *export.ExportRequest `json:"selection,omitempty" jsonschema:"The resources to capture, by type, each a list of IDs or [\"*\"], with what they name. Defaults to every resource"`
	//nolint:lll
	DryRun bool `json:"dryRun,omitempty" jsonschema:"Answer with what the capture would hold, its documents and hash, and keep nothing"`
}

type diffInput struct {
	GatewayID string `json:"gatewayId" jsonschema:"The ID of the gateway"`
	//nolint:lll
	Version string `json:"version,omitempty" jsonschema:"The version's hash or a prefix of it, or latest. Defaults to latest"`
	//nolint:lll
	Project string `json:"project,omitempty" jsonschema:"The ID of a project to scope it to: its own resources, what they need that the gateway lacks, and shared resources only when selected"`
}

type deployInput struct {
	GatewayID string `json:"gatewayId" jsonschema:"The ID of the gateway to deploy to"`
	//nolint:lll
	Version string `json:"version,omitempty" jsonschema:"The version's hash or a prefix of it, or latest. Defaults to latest"`
	DryRun  bool   `json:"dryRun,omitempty" jsonschema:"Report what the deploy would do, changing nothing"`
	//nolint:lll
	Selection *[]string `json:"selection,omitempty" jsonschema:"The keys, from a dry run's changes, of the changes to deploy in this deploy only, with what they need. With a project the selection is not widened: it must name what its changes need that the gateway lacks or refused, except a change in the other section, which its own project deploys first (GTW-1039). Omit to deploy every change"`
	//nolint:lll
	ConfirmRemovals bool `json:"confirmRemovals,omitempty" jsonschema:"Allow a deploy that removes more resources than the deployment's threshold. Set it only after a dry run showed the removals and the user agreed"`
	//nolint:lll
	Project string `json:"project,omitempty" jsonschema:"The ID of a project to scope it to: its own resources, what they need that the gateway lacks, and shared resources only when selected"`
}

type promoteInput struct {
	SourceGatewayID string `json:"sourceGatewayId" jsonschema:"The ID of the gateway whose running version is promoted"`
	TargetGatewayID string `json:"targetGatewayId" jsonschema:"The ID of the gateway to promote it to"`
	DryRun          bool   `json:"dryRun,omitempty" jsonschema:"Report what the promotion would do, changing nothing"`
	//nolint:lll
	ConfirmRemovals bool `json:"confirmRemovals,omitempty" jsonschema:"Allow a promotion that removes more resources than the deployment's threshold. Set it only after a dry run showed the removals and the user agreed"`
	//nolint:lll
	Project string `json:"project,omitempty" jsonschema:"The ID of a project to scope it to: its own resources, what they need that the gateway lacks, and shared resources only when selected"`
	//nolint:lll
	Selection *[]string `json:"selection,omitempty" jsonschema:"With a project, the keys of the changes to promote in place of the project's own and what they need"`
}

type rollbackInput struct {
	GatewayID string `json:"gatewayId" jsonschema:"The ID of the gateway to roll back"`
	DryRun    bool   `json:"dryRun,omitempty" jsonschema:"Report what the rollback would do, changing nothing"`
	//nolint:lll
	ConfirmRemovals bool `json:"confirmRemovals,omitempty" jsonschema:"Allow a rollback that removes more resources than the deployment's threshold. Set it only after a dry run showed the removals and the user agreed"`
}

type listValuesInput struct {
	GatewayID string `json:"gatewayId" jsonschema:"The ID of the gateway"`
	Limit     int    `json:"limit,omitempty" jsonschema:"The most values to return"`
	Offset    int    `json:"offset,omitempty" jsonschema:"How many values to skip"`
	Names     string `json:"names,omitempty" jsonschema:"Comma-separated names to return, leaving the others out"`
	//nolint:lll
	Filter string `json:"filter,omitempty" jsonschema:"A filter expression selecting the values to return, as the REST filter parameter takes"`
}

type setValueInput struct {
	GatewayID   string `json:"gatewayId" jsonschema:"The ID of the gateway"`
	Name        string `json:"name" jsonschema:"The value's name, as a configuration version refers to it"`
	Value       string `json:"value" jsonschema:"The value"`
	Description string `json:"description,omitempty" jsonschema:"What the value is for"`
}

type valueNameInput struct {
	GatewayID string `json:"gatewayId" jsonschema:"The ID of the gateway"`
	Name      string `json:"name" jsonschema:"The value's name"`
}

// captureSchema describes a capture's input without the export options of its selection, which a
// capture replaces with its own.
func captureSchema() *jsonschema.Schema {
	schema, err := jsonschema.For[captureInput](nil)
	if err != nil {
		// As mcp.AddTool does for an input it cannot describe: a programming error found at start-up.
		panic(fmt.Sprintf("capture_configuration_version: cannot describe the input: %v", err))
	}
	export.WithoutOptions(schema.Properties["selection"])
	return schema
}

// registerMCPTools registers the gateway tools on the server.
func registerMCPTools(server *mcp.Server, tools *gatewayTools) {
	readOnly := &mcp.ToolAnnotations{ReadOnlyHint: true}
	destructive := true

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_gateways",
		Description: `List the gateways (data planes) this deployment deploys configuration to, as GET /gateways ` +
			`does. Each gateway's baseUrl is where applications sign their users in. Where versions are ` +
			`captured from the default gateway, as on a control plane, it is where the configuration is ` +
			`authored and is never deployed to.`,
		Annotations: readOnly,
	}, tools.listGateways)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_gateway_applied_version",
		Description: `Report the version a gateway runs, the one a rollback returns it to, and when and by whom ` +
			`it was deployed, as GET /gateways/{id}/applied-version does.`,
		Annotations: readOnly,
	}, tools.appliedVersion)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_gateway_configuration",
		Description: `Show the configuration a gateway runs, each resource as its own read returns it, as ` +
			`GET /gateways/{id}/applied-configuration does.`,
		Annotations: readOnly,
	}, tools.appliedConfiguration)

	mcp.AddTool(server, &mcp.Tool{
		Name: "list_configuration_versions",
		Description: `List the captured configuration versions, newest first and without their content, as ` +
			`GET /configuration-versions does. A version is named by its hash.`,
		Annotations: readOnly,
	}, tools.listVersions)

	mcp.AddTool(server, &mcp.Tool{
		Name: "get_configuration_version",
		Description: `Read one configuration version with its content and each place it refers to a variable or ` +
			`a secret, as GET /configuration-versions/{version} does.`,
		Annotations: readOnly,
	}, tools.getVersion)

	mcp.AddTool(server, &mcp.Tool{
		Name: "capture_configuration_version",
		Description: `Capture the configuration as it is now as a new version, to deploy to a gateway, as ` +
			`POST /configuration-versions does. A configuration already captured is answered with its version.`,
		InputSchema: captureSchema(),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true},
	}, tools.capture)

	mcp.AddTool(server, &mcp.Tool{
		Name: "diff_version",
		Description: `Report how a version differs from what a gateway runs, resource by resource and line by ` +
			`line, as GET /gateways/{id}/diff does. It changes nothing.`,
		Annotations: readOnly,
	}, tools.diff)

	mcp.AddTool(server, &mcp.Tool{
		Name: "deploy_version",
		Description: `Deploy a configuration version to a gateway, as POST /gateways/{id}/apply does. Where ` +
			`versions are captured from the default gateway, as on a control plane, that gateway is the ` +
			`capture source and is never deployed to: deploy to another gateway.

Run it with dryRun first and show the user what it would add, update and remove, and any values the
gateway is missing. A deploy is refused while the gateway lacks a value the version refers to; set it
on the gateway, then deploy again. The answer's import lists any resource the gateway refused among the
changes this deploy sent; deploying the same version again retries it. A deploy with a selection, or one
that leaves out changes held back from an earlier deploy, sends only part of the version, so an import
with no refusals does not mean the gateway holds all of it: the answer's complete says whether it does,
and diff_version shows what is still owed. Deploying the version a gateway already runs again is also
how values changed on the gateway take effect.`,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, tools.deploy)

	mcp.AddTool(server, &mcp.Tool{
		Name: "promote_gateway",
		Description: `Deploy the version one gateway runs to another, as the Console promotes one stage to the ` +
			`next. It follows the version the source is recorded as running: an addition or update is sent only ` +
			`when the source holds it deployed as that version has it, and what that version no longer has is ` +
			`removed from the target. Changes the target holds back stay out. The target's master records the ` +
			`source gateway's ID as the origin of each resource the promotion writes. A promotion that would leave ` +
			`the target with a resource naming one it does not hold, because the source does not run it as the ` +
			`version has it, is refused (GTW-1042): deploy the version to the source first. Where versions are ` +
			`captured from the default gateway, as on a control plane, that gateway is the capture source: it is ` +
			`never deployed to and runs no version to promote. With a project, a ` +
			`selection, or the defaults, that leaves out a change the source runs, the target lacks and a selected ` +
			`change needs is refused: GTW-1039 when it is another project's own resource, which that project ` +
			`promotes first, and GTW-1040 otherwise.

Run it with dryRun first and show the user what it would change on the target.`,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, tools.promote)

	mcp.AddTool(server, &mcp.Tool{
		Name: "rollback_gateway",
		Description: `Return a gateway to the version it ran before its last deploy, as POST /gateways/{id}/revert ` +
			`does. A gateway rolled back has no earlier version to return to until it is deployed again. Where ` +
			`versions are captured from the default gateway, as on a control plane, that gateway is the capture ` +
			`source and is never deployed to, so it is never rolled back. Run it with dryRun first.`,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, tools.rollback)

	registerValueTools(server, collectionVariables, "variable", tools.listVariables, tools.setVariable,
		tools.deleteVariable)
	registerValueTools(server, collectionSecrets, "secret", tools.listSecrets, tools.setSecret, tools.deleteSecret)
}

// registerValueTools registers the tools for one of a gateway's value collections: its variables or
// its secrets.
func registerValueTools(server *mcp.Server, collection, kind string,
	list mcp.ToolHandlerFor[listValuesInput, restBody], set mcp.ToolHandlerFor[setValueInput, restBody],
	remove mcp.ToolHandlerFor[valueNameInput, restBody]) {
	destructive := true
	listNote := ""
	setNote := ""
	if kind == "secret" {
		listNote = " A secret's value is never returned."
		setNote = " Ask the user for the value rather than making one up, and do not repeat it back."
	}
	mcp.AddTool(server, &mcp.Tool{
		Name: "list_gateway_" + collection,
		Description: fmt.Sprintf(`List the %ss a gateway holds, as GET /gateways/{id}/%s does.%s`,
			kind, collection, listNote),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, list)
	mcp.AddTool(server, &mcp.Tool{
		Name: "set_gateway_" + kind,
		Description: fmt.Sprintf(`Set a %s on a gateway, creating it when the gateway does not hold it, as `+
			`PUT /gateways/{id}/%s/{name} does. A deployed configuration takes it up when a version is deployed `+
			`to the gateway again.%s`, kind, collection, setNote),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, IdempotentHint: true},
	}, set)
	mcp.AddTool(server, &mcp.Tool{
		Name: "delete_gateway_" + kind,
		Description: fmt.Sprintf(`Remove a %s from a gateway, as DELETE /gateways/{id}/%s/{name} does.`,
			kind, collection),
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive},
	}, remove)
}

// asBody gives a REST body as a tool's answer, so the two are the same JSON.
func asBody(value any) (restBody, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	body := restBody{}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	return body, nil
}

// answer is a tool's result: the body, or why the call failed.
func answer(action string, value any, svcErr *tidcommon.ServiceError) (*mcp.CallToolResult, restBody, error) {
	if svcErr != nil {
		return nil, nil, toolError(action, svcErr)
	}
	body, err := asBody(value)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to %s: %w", action, err)
	}
	return nil, body, nil
}

// toolError turns a service error into what a tool call reports, with its code, as REST reports it.
func toolError(action string, svcErr *tidcommon.ServiceError) error {
	description := svcErr.ErrorDescription.String()
	if description == "" {
		description = svcErr.Error.DefaultValue
	}
	return fmt.Errorf("failed to %s: %s (%s)", action, description, svcErr.Code)
}

func (t *gatewayTools) listGateways(ctx context.Context, _ *mcp.CallToolRequest, _ any,
) (*mcp.CallToolResult, restBody, error) {
	gateways, svcErr := t.gateways.List(ctx)
	return answer("list the gateways", map[string]any{"gateways": gateways}, svcErr)
}

func (t *gatewayTools) appliedVersion(ctx context.Context, _ *mcp.CallToolRequest, in gatewayInput,
) (*mcp.CallToolResult, restBody, error) {
	applied, svcErr := t.versions.GetApplied(ctx, in.GatewayID)
	return answer("read what the gateway runs", applied, svcErr)
}

func (t *gatewayTools) appliedConfiguration(ctx context.Context, _ *mcp.CallToolRequest, in gatewayInput,
) (*mcp.CallToolResult, restBody, error) {
	configuration, svcErr := t.applied.GetAppliedConfiguration(ctx, in.GatewayID)
	return answer("read the configuration the gateway runs", configuration, svcErr)
}

func (t *gatewayTools) listVersions(ctx context.Context, _ *mcp.CallToolRequest, _ any,
) (*mcp.CallToolResult, restBody, error) {
	versions, svcErr := t.versions.ListVersions(ctx)
	return answer("list the versions", map[string]any{"versions": versions}, svcErr)
}

func (t *gatewayTools) getVersion(ctx context.Context, _ *mcp.CallToolRequest, in versionInput,
) (*mcp.CallToolResult, restBody, error) {
	version, svcErr := t.versions.GetVersion(ctx, in.Version)
	return answer("read the version", version, svcErr)
}

func (t *gatewayTools) capture(ctx context.Context, _ *mcp.CallToolRequest, in captureInput,
) (*mcp.CallToolResult, restBody, error) {
	req := CaptureRequest(in)
	if req.Selection != nil {
		selection := *req.Selection
		selection.Options = nil
		req.Selection = &selection
	}
	version, svcErr := t.versions.Capture(ctx, req)
	return answer("capture a version", version, svcErr)
}

func (t *gatewayTools) diff(ctx context.Context, _ *mcp.CallToolRequest, in diffInput,
) (*mcp.CallToolResult, restBody, error) {
	diff, svcErr := t.versions.Diff(ctx, in.GatewayID, in.Version, in.Project)
	return answer("diff the version", diff, svcErr)
}

func (t *gatewayTools) deploy(ctx context.Context, _ *mcp.CallToolRequest, in deployInput,
) (*mcp.CallToolResult, restBody, error) {
	result, svcErr := t.versions.Apply(ctx, in.GatewayID, ApplyRequest{
		Version: in.Version, DryRun: in.DryRun, Selection: in.Selection,
		ConfirmRemovals: in.ConfirmRemovals, Project: in.Project,
	})
	return answer("deploy the version", result, svcErr)
}

func (t *gatewayTools) promote(ctx context.Context, _ *mcp.CallToolRequest, in promoteInput,
) (*mcp.CallToolResult, restBody, error) {
	result, svcErr := t.versions.Promote(ctx, PromoteRequest(in))
	return answer("promote the version", result, svcErr)
}

func (t *gatewayTools) rollback(ctx context.Context, _ *mcp.CallToolRequest, in rollbackInput,
) (*mcp.CallToolResult, restBody, error) {
	result, svcErr := t.versions.Revert(ctx, in.GatewayID, RevertRequest{
		DryRun: in.DryRun, ConfirmRemovals: in.ConfirmRemovals,
	})
	return answer("roll back the gateway", result, svcErr)
}

// storeAnswer is a tool's result for a call to a gateway's store: the value, nothing for a removal,
// or the gateway's refusal with its own status and body, as REST passes it on.
func storeAnswer[T any](action string, store *StoreAnswer[T], svcErr *tidcommon.ServiceError) (
	*mcp.CallToolResult, restBody, error) {
	switch {
	case svcErr != nil:
		return nil, nil, toolError(action, svcErr)
	case store.Refusal != nil:
		return nil, nil, fmt.Errorf("failed to %s: the gateway refused with %d: %s", action, store.Refusal.Status,
			string(store.Refusal.Body))
	case store.Value == nil:
		return nil, restBody{}, nil
	default:
		return answer(action, store.Value, nil)
	}
}

func listQueryOf(in listValuesInput) StoreListQuery {
	query := StoreListQuery{Names: in.Names, Filter: in.Filter}
	if in.Limit > 0 {
		query.Limit = strconv.Itoa(in.Limit)
	}
	if in.Offset > 0 {
		query.Offset = strconv.Itoa(in.Offset)
	}
	return query
}

func (t *gatewayTools) listVariables(ctx context.Context, _ *mcp.CallToolRequest, in listValuesInput,
) (*mcp.CallToolResult, restBody, error) {
	listed, svcErr := t.stores.ListVariables(ctx, in.GatewayID, listQueryOf(in))
	return storeAnswer("list the gateway's variables", listed, svcErr)
}

func (t *gatewayTools) setVariable(ctx context.Context, _ *mcp.CallToolRequest, in setValueInput,
) (*mcp.CallToolResult, restBody, error) {
	set, svcErr := t.stores.SetVariable(ctx, in.GatewayID, in.Name,
		variablestore.VariableUpdateRequest{Value: in.Value, Description: in.Description})
	return storeAnswer("set the variable", set, svcErr)
}

func (t *gatewayTools) deleteVariable(ctx context.Context, _ *mcp.CallToolRequest, in valueNameInput,
) (*mcp.CallToolResult, restBody, error) {
	removed, svcErr := t.stores.DeleteVariable(ctx, in.GatewayID, in.Name)
	return storeAnswer("remove the variable", removed, svcErr)
}

func (t *gatewayTools) listSecrets(ctx context.Context, _ *mcp.CallToolRequest, in listValuesInput,
) (*mcp.CallToolResult, restBody, error) {
	listed, svcErr := t.stores.ListSecrets(ctx, in.GatewayID, listQueryOf(in))
	return storeAnswer("list the gateway's secrets", listed, svcErr)
}

func (t *gatewayTools) setSecret(ctx context.Context, _ *mcp.CallToolRequest, in setValueInput,
) (*mcp.CallToolResult, restBody, error) {
	set, svcErr := t.stores.SetSecret(ctx, in.GatewayID, in.Name,
		variablestore.SecretUpdateRequest{Value: in.Value, Description: in.Description})
	return storeAnswer("set the secret", set, svcErr)
}

func (t *gatewayTools) deleteSecret(ctx context.Context, _ *mcp.CallToolRequest, in valueNameInput,
) (*mcp.CallToolResult, restBody, error) {
	removed, svcErr := t.stores.DeleteSecret(ctx, in.GatewayID, in.Name)
	return storeAnswer("remove the secret", removed, svcErr)
}
