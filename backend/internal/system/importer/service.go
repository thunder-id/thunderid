// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	agentmodel "github.com/thunder-id/thunderid/internal/agent/model"
	"github.com/thunder-id/thunderid/internal/application"
	appmodel "github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	layoutmgt "github.com/thunder-id/thunderid/internal/design/layout/mgt"
	thememgt "github.com/thunder-id/thunderid/internal/design/theme/mgt"
	"github.com/thunder-id/thunderid/internal/entitytype"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	"github.com/thunder-id/thunderid/internal/notification"
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/openid4vc/projectsettings"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/secretresolver"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/presentation"
)

type applicationAdapter interface {
	CreateApplication(ctx context.Context, app *appmodel.ApplicationDTO) (
		*appmodel.ApplicationDTO,
		*tidcommon.ServiceError,
	)
	GetApplication(ctx context.Context, appID string) (*providers.Application, *tidcommon.ServiceError)
	UpdateApplication(ctx context.Context, appID string, app *appmodel.ApplicationDTO) (
		*appmodel.ApplicationDTO,
		*tidcommon.ServiceError,
	)
	DeleteApplication(ctx context.Context, appID string) *tidcommon.ServiceError
}

type idpAdapter interface {
	CreateIdentityProvider(ctx context.Context, idp *providers.IDPDTO) (*providers.IDPDTO, *tidcommon.ServiceError)
	GetIdentityProvider(ctx context.Context, idpID string) (*providers.IDPDTO, *tidcommon.ServiceError)
	GetIdentityProviderByName(ctx context.Context, idpName string) (*providers.IDPDTO, *tidcommon.ServiceError)
	UpdateIdentityProvider(ctx context.Context, idpID string, idpDTO *providers.IDPDTO) (
		*providers.IDPDTO,
		*tidcommon.ServiceError,
	)
	DeleteIdentityProvider(ctx context.Context, idpID string) *tidcommon.ServiceError
	ResolveIdentityProviderOU(ctx context.Context, idp *providers.IDPDTO) *tidcommon.ServiceError
}

// senderAdapter is the subset of notification.NotificationSenderMgtSvcInterface the importer
// needs to import a connection document that resolves to a message notification sender.
type senderAdapter interface {
	CreateSender(ctx context.Context, sender ncommon.NotificationSenderDTO) (
		*ncommon.NotificationSenderDTO,
		*tidcommon.ServiceError,
	)
	GetSender(ctx context.Context, id string) (*ncommon.NotificationSenderDTO, *tidcommon.ServiceError)
	UpdateSender(ctx context.Context, id string, sender ncommon.NotificationSenderDTO) (
		*ncommon.NotificationSenderDTO,
		*tidcommon.ServiceError,
	)
	DeleteSender(ctx context.Context, id string) *tidcommon.ServiceError
	ResolveSenderOU(ctx context.Context, sender *ncommon.NotificationSenderDTO) *tidcommon.ServiceError
}

// authZENPDPAdapter defines the AuthZEN PDP connection operations required by the importer.
type authZENPDPAdapter interface {
	CreateAuthZENPDPConnection(
		ctx context.Context,
		request authzenpdp.ConnectionRequest,
	) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError)
	GetAuthZENPDP(ctx context.Context, id string) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError)
	UpdateAuthZENPDPConnection(
		ctx context.Context,
		id string,
		request authzenpdp.ConnectionRequest,
	) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError)
	DeleteAuthZENPDPConnection(ctx context.Context, id string) *tidcommon.ServiceError
	ResolveConnectionOU(ctx context.Context, connection *authzenpdp.AuthZENPDPConnection) *tidcommon.ServiceError
}

// httpConnectionAdapter defines the HTTP connection operations required by the importer.
type httpConnectionAdapter interface {
	CreateHTTPConnection(ctx context.Context, connection httpconnection.HTTPConnection) (
		*httpconnection.HTTPConnection, *tidcommon.ServiceError)
	GetHTTPConnection(ctx context.Context, id string) (*httpconnection.HTTPConnection, *tidcommon.ServiceError)
	UpdateHTTPConnection(ctx context.Context, existing *httpconnection.HTTPConnection,
		connection httpconnection.HTTPConnection) (*httpconnection.HTTPConnection, *tidcommon.ServiceError)
	DeleteHTTPConnection(ctx context.Context, id string) *tidcommon.ServiceError
	ResolveConnectionOU(ctx context.Context, connection *httpconnection.HTTPConnection) *tidcommon.ServiceError
	ValidateHTTPConnectionCreate(ctx context.Context, connection *httpconnection.HTTPConnection) *tidcommon.ServiceError
	ValidateHTTPConnectionUpdate(ctx context.Context, existing *httpconnection.HTTPConnection,
		connection httpconnection.HTTPConnection) *tidcommon.ServiceError
}

type flowAdapter interface {
	CreateFlow(ctx context.Context, flowDef *flowmgt.FlowDefinition) (
		*providers.CompleteFlowDefinition,
		*tidcommon.ServiceError,
	)
	GetFlow(ctx context.Context, flowID string) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError)
	GetFlowByHandle(ctx context.Context, handle string, flowType providers.FlowType) (*providers.CompleteFlowDefinition,
		*tidcommon.ServiceError)
	UpdateFlow(ctx context.Context, flowID string, flowDef *flowmgt.FlowDefinition) (*providers.CompleteFlowDefinition,
		*tidcommon.ServiceError)
	UpdateFlowWithSharing(
		ctx context.Context, flowID string, flowDef *flowmgt.FlowDefinition, policies []sharing.PolicyRequest,
	) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError)
	DeleteFlow(ctx context.Context, flowID string) *tidcommon.ServiceError
	ResolveFlowOU(ctx context.Context, flowDef *flowmgt.FlowDefinition) *tidcommon.ServiceError
	ValidateSharingPolicies(
		ctx context.Context, flowID string, policies []sharing.PolicyRequest) *tidcommon.ServiceError
	SetVariables(ctx context.Context, flowID, ouID string, req flowmgt.SetVariablesRequest) (
		*flowmgt.VariablesResponse, *tidcommon.ServiceError)
}

type ouAdapter interface {
	CreateOrganizationUnit(ctx context.Context, request ou.OrganizationUnitRequestWithID) (
		ou.OrganizationUnit,
		*tidcommon.ServiceError,
	)
	GetOrganizationUnit(ctx context.Context, id string) (ou.OrganizationUnit, *tidcommon.ServiceError)
	GetOrganizationUnitByPath(ctx context.Context, handlePath string) (
		ou.OrganizationUnit,
		*tidcommon.ServiceError,
	)
	UpdateOrganizationUnit(ctx context.Context, id string, request ou.OrganizationUnitRequestWithID) (
		ou.OrganizationUnit,
		*tidcommon.ServiceError)
	DeleteOrganizationUnit(ctx context.Context, id string) *tidcommon.ServiceError
	GetSystemOUID(ctx context.Context) (string, *tidcommon.ServiceError)
}

// ProjectAdapter imports declared projects. Only the Control Plane serves projects, so the all-in-one
// server passes none, skips project documents and imports organization units alone.
type ProjectAdapter interface {
	ProjectExists(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
	ImportProject(ctx context.Context, id, handle, displayName, description string, managedTypes []string,
		upsert bool) (bool, *tidcommon.ServiceError)
	PreviewImportProject(ctx context.Context, id, handle, displayName, description string, managedTypes []string,
		upsert bool) ([]string, bool, *tidcommon.ServiceError)
}

type entityTypeAdapter interface {
	CreateEntityType(ctx context.Context, category entitytype.TypeCategory,
		request entitytype.CreateEntityTypeRequestWithID) (*entitytype.EntityType,
		*tidcommon.ServiceError)
	GetEntityType(ctx context.Context, category entitytype.TypeCategory, schemaID string,
		includeDisplay bool) (*entitytype.EntityType,
		*tidcommon.ServiceError)
	GetEntityTypeByHandle(ctx context.Context, category entitytype.TypeCategory,
		handle string) (*entitytype.EntityType, *tidcommon.ServiceError)
	UpdateEntityType(ctx context.Context, category entitytype.TypeCategory, schemaID string,
		request entitytype.UpdateEntityTypeRequest) (
		*entitytype.EntityType,
		*tidcommon.ServiceError)
	DeleteEntityType(ctx context.Context, category entitytype.TypeCategory, schemaID string) *tidcommon.ServiceError
}

type roleAdapter interface {
	CreateRole(ctx context.Context, role role.RoleCreationDetail) (*role.RoleWithPermissionsAndAssignments,
		*tidcommon.ServiceError)
	GetRoleWithPermissions(ctx context.Context, id string) (*role.RoleWithPermissions, *tidcommon.ServiceError)
	UpdateRoleWithPermissions(ctx context.Context, id string, role role.RoleUpdateDetail) (*role.RoleWithPermissions,
		*tidcommon.ServiceError)
	DeleteRole(ctx context.Context, id string) *tidcommon.ServiceError
}

type roleAssignmentAdapter interface {
	AddAssigneesToRoles(ctx context.Context, assignments []role.RoleAssignment,
		roleIDs []string) *tidcommon.ServiceError
	GetDirectAssignment(ctx context.Context, id, ouID, assigneeID string) (
		*role.RoleAssignmentWithDisplay, *tidcommon.ServiceError)
	ValidateRemoveAssignment(ctx context.Context, id, ouID, assigneeID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	RemoveAssignments(ctx context.Context, id, ouID string, assignments []role.RoleAssignment) *tidcommon.ServiceError
	ResolveAssignmentOUs(ctx context.Context, assignments []role.RoleAssignment) (
		[]role.RoleAssignment, *tidcommon.ServiceError)
}

// sharingPolicyAdapter applies the sharing policies a document carries for one resource.
type sharingPolicyAdapter interface {
	ReplacePoliciesForResource(ctx context.Context, rt sharing.ResourceType, resourceID, owningOUID string,
		requests []sharing.PolicyRequest) (sharing.PolicyReplay, *sharing.PolicyReplayError)
	RemovePolicies(ctx context.Context, rt sharing.ResourceType, resourceID string,
		initiatingOUIDs, stillNamed []string) (sharing.PolicyReplay, *sharing.PolicyReplayError)
}

type groupAdapter interface {
	CreateGroup(ctx context.Context, request group.CreateGroupRequest) (*group.Group, *tidcommon.ServiceError)
	GetGroup(ctx context.Context, groupID string, includeDisplay bool) (*group.Group, *tidcommon.ServiceError)
	UpdateGroup(ctx context.Context, groupID string, request group.UpdateGroupRequest) (
		*group.Group, *tidcommon.ServiceError)
	AddGroupMembers(ctx context.Context, groupID string, members []group.Member) (
		*group.Group, *tidcommon.ServiceError)
	GetDirectGroupMember(ctx context.Context, groupID, memberID string) (*group.Member, *tidcommon.ServiceError)
	RemoveGroupMembers(ctx context.Context, groupID string, members []group.Member) (
		*group.Group, *tidcommon.ServiceError)
	DeleteGroup(ctx context.Context, groupID string) *tidcommon.ServiceError
}

type resourceServerAdapter interface {
	CreateResourceServer(ctx context.Context, rs providers.ResourceServer) (*providers.ResourceServer,
		*tidcommon.ServiceError)
	GetResourceServer(ctx context.Context, id string) (*providers.ResourceServer, *tidcommon.ServiceError)
	UpdateResourceServer(ctx context.Context, id string, rs providers.ResourceServer) (*providers.ResourceServer,
		*tidcommon.ServiceError)
	CreateResource(ctx context.Context, resourceServerID string, res providers.Resource) (
		*providers.Resource, *tidcommon.ServiceError)
	GetResourceList(ctx context.Context, resourceServerID string, parentID *string, limit, offset int) (
		*resource.ResourceList, *tidcommon.ServiceError)
	CreateAction(ctx context.Context, resourceServerID string, resourceID *string, action providers.Action) (
		*providers.Action, *tidcommon.ServiceError)
	GetAllResourceList(ctx context.Context, resourceServerID string) ([]providers.Resource, *tidcommon.ServiceError)
	GetActionList(
		ctx context.Context, resourceServerID string, resourceID *string, kind providers.ActionKind, limit, offset int,
	) (*resource.ActionList, *tidcommon.ServiceError)
	DeleteResource(ctx context.Context, resourceServerID, id string) *tidcommon.ServiceError
	DeleteAction(ctx context.Context, resourceServerID string, resourceID *string, id string) *tidcommon.ServiceError
	DeleteResourceServer(ctx context.Context, id string) *tidcommon.ServiceError
}

type authorizationDetailTypeAdapter interface {
	CreateAuthorizationDetailType(ctx context.Context, t providers.AuthorizationDetailType) (
		*providers.AuthorizationDetailType, *tidcommon.ServiceError)
	GetAuthorizationDetailType(ctx context.Context, id string) (*providers.AuthorizationDetailType,
		*tidcommon.ServiceError)
	UpdateAuthorizationDetailType(ctx context.Context, id string, t providers.AuthorizationDetailType) (
		*providers.AuthorizationDetailType, *tidcommon.ServiceError)
	GetAuthorizationDetailTypeByValue(ctx context.Context, value string) (*providers.AuthorizationDetailType,
		*tidcommon.ServiceError)
	ValidateAuthorizationDetailType(ctx context.Context, t providers.AuthorizationDetailType) *tidcommon.ServiceError
	DeleteAuthorizationDetailType(ctx context.Context, id string) *tidcommon.ServiceError
}

type themeAdapter interface {
	CreateTheme(ctx context.Context,
		theme thememgt.CreateThemeRequestWithID) (*thememgt.Theme, *tidcommon.ServiceError)
	GetTheme(ctx context.Context, id string) (*thememgt.Theme, *tidcommon.ServiceError)
	UpdateTheme(ctx context.Context,
		id string, theme thememgt.UpdateThemeRequest) (*thememgt.Theme, *tidcommon.ServiceError)
	DeleteTheme(ctx context.Context, id string) *tidcommon.ServiceError
}

type layoutAdapter interface {
	CreateLayout(ctx context.Context,
		layout layoutmgt.CreateLayoutRequestWithID) (*layoutmgt.Layout, *tidcommon.ServiceError)
	GetLayout(ctx context.Context, id string) (*layoutmgt.Layout, *tidcommon.ServiceError)
	UpdateLayout(ctx context.Context,
		id string, layout layoutmgt.UpdateLayoutRequest) (*layoutmgt.Layout, *tidcommon.ServiceError)
	DeleteLayout(ctx context.Context, id string) *tidcommon.ServiceError
}

type openID4VCSettingsAdapter interface {
	CreateSettings(ctx context.Context,
		profile projectsettings.CreateOpenID4VCSettingsRequestWithID) (*projectsettings.OpenID4VCSettings,
		*tidcommon.ServiceError)
	GetSettings(ctx context.Context, id string) (*projectsettings.OpenID4VCSettings, *tidcommon.ServiceError)
	UpdateSettings(ctx context.Context,
		id string, profile projectsettings.UpdateOpenID4VCSettingsRequest) (*projectsettings.OpenID4VCSettings,
		*tidcommon.ServiceError)
	DeleteSettings(ctx context.Context, id string) *tidcommon.ServiceError
}

type userAdapter interface {
	CreateUser(ctx context.Context, user *providers.User) (*providers.User, *tidcommon.ServiceError)
	GetUser(ctx context.Context, userID string, includeDisplay bool) (*providers.User, *tidcommon.ServiceError)
	UpdateUser(ctx context.Context, userID string, user *providers.User) (*providers.User, *tidcommon.ServiceError)
	DeleteUser(ctx context.Context, userID string) *tidcommon.ServiceError
	UpdateUserCredentials(ctx context.Context, userID string, credentials json.RawMessage) *tidcommon.ServiceError
}

type translationAdapter interface {
	SetTranslationOverrides(ctx context.Context, language string, translations map[string]map[string]string) (
		*providers.LanguageTranslationsResponse,
		*tidcommon.ServiceError)
	ClearTranslationOverrides(ctx context.Context, language string) *tidcommon.ServiceError
}

type agentAdapter interface {
	CreateAgent(ctx context.Context, agent *providers.Agent) (
		*agentmodel.AgentCompleteResponse, *tidcommon.ServiceError)
	GetAgent(ctx context.Context, agentID string, includeDisplay bool) (
		*agentmodel.AgentGetResponse, *tidcommon.ServiceError)
	UpdateAgent(ctx context.Context, agentID string, req *agentmodel.UpdateAgentRequest) (
		*agentmodel.AgentCompleteResponse, *tidcommon.ServiceError)
	UpdateAgentCredentials(ctx context.Context, agentID string, credentials json.RawMessage) *tidcommon.ServiceError
	DeleteAgent(ctx context.Context, agentID string) *tidcommon.ServiceError
}

type presentationDefinitionAdapter interface {
	CreatePresentationDefinition(ctx context.Context, dto *presentation.PresentationDefinitionDTO) (
		*presentation.PresentationDefinitionDTO, *tidcommon.ServiceError)
	GetPresentationDefinition(ctx context.Context, id string) (
		*presentation.PresentationDefinitionDTO, *tidcommon.ServiceError)
	UpdatePresentationDefinition(ctx context.Context, id string, dto *presentation.PresentationDefinitionDTO) (
		*presentation.PresentationDefinitionDTO, *tidcommon.ServiceError)
	DeletePresentationDefinition(ctx context.Context, id string) *tidcommon.ServiceError
}

type credentialConfigurationAdapter interface {
	CreateCredentialConfiguration(ctx context.Context, dto *credential.CredentialConfigurationDTO) (
		*credential.CredentialConfigurationDTO, *tidcommon.ServiceError)
	GetCredentialConfiguration(ctx context.Context, id string) (
		*credential.CredentialConfigurationDTO, *tidcommon.ServiceError)
	UpdateCredentialConfiguration(ctx context.Context, id string, dto *credential.CredentialConfigurationDTO) (
		*credential.CredentialConfigurationDTO, *tidcommon.ServiceError)
	DeleteCredentialConfiguration(ctx context.Context, id string) *tidcommon.ServiceError
}

// notificationTemplateAdapter exposes the service methods needed by the importer.
type notificationTemplateAdapter interface {
	GetTemplateByHandle(ctx context.Context, channel notificationtemplate.ChannelType, handle string) (
		*notificationtemplate.Template, *tidcommon.ServiceError)
	ValidateTemplate(ctx context.Context, channel notificationtemplate.ChannelType,
		request notificationtemplate.CreateTemplateRequest) *tidcommon.ServiceError
	CreateTemplate(ctx context.Context, channel notificationtemplate.ChannelType,
		request notificationtemplate.CreateTemplateRequest) (*notificationtemplate.Template, *tidcommon.ServiceError)
	UpdateTemplate(ctx context.Context, channel notificationtemplate.ChannelType, id string,
		request notificationtemplate.UpdateTemplateRequest) (*notificationtemplate.Template, *tidcommon.ServiceError)
	DeleteTemplate(ctx context.Context, channel notificationtemplate.ChannelType, id string) *tidcommon.ServiceError
}

// ImportServiceInterface defines runtime resource import and declarative resource deletion operations.
type ImportServiceInterface interface {
	ImportResources(ctx context.Context, request *ImportRequest) (*ImportResponse, *tidcommon.ServiceError)
	DeleteResource(ctx context.Context, request *DeleteResourceRequest) (
		*DeleteResourceResponse,
		*tidcommon.ServiceError,
	)
}

const (
	importTargetRuntime           = "runtime"
	importTargetFile              = "file"
	invalidOAuthConfigurationCode = "APP-1024"
)

type importService struct {
	applicationService             applicationAdapter
	idpService                     idpAdapter
	senderService                  senderAdapter
	authZENPDPService              authZENPDPAdapter
	flowService                    flowAdapter
	ouService                      ouAdapter
	projectService                 ProjectAdapter
	entityTypeService              entityTypeAdapter
	roleService                    roleAdapter
	roleAssignmentService          roleAssignmentAdapter
	sharingService                 sharingPolicyAdapter
	groupService                   groupAdapter
	resourceService                resourceServerAdapter
	themeService                   themeAdapter
	layoutService                  layoutAdapter
	openID4VCSettingsService       openID4VCSettingsAdapter
	userService                    userAdapter
	translationService             translationAdapter
	agentService                   agentAdapter
	presentationDefinitionService  presentationDefinitionAdapter
	credentialConfigurationService credentialConfigurationAdapter
	serverConfigService            serverConfigAdapter
	gatewayService                 gatewayAdapter
	notifTemplateService           notificationTemplateAdapter
	authorizationDetailTypeService authorizationDetailTypeAdapter
	httpConnectionService          httpConnectionAdapter
	bus                            eventbus.EventBusInterface
	// references replaces a var: or sec: reference with the value this deployment holds. Nil leaves
	// references in place, which is what a control plane wants: it keeps configuration as references
	// and holds no values.
	references *secretresolver.Resolver
	// managed records what a managed import writes as deployed by a control plane. Nil marks nothing.
	managed managedresource.StoreInterface
	// runtime imports what a control plane's operator imports, other than what the control plane keeps
	// itself, to the default gateway, where the configuration is authored. Nil where this deployment holds
	// the configuration it imports.
	runtime RuntimeTarget
}

func newImportService(
	applicationService applicationAdapter,
	idpService idpAdapter,
	senderService senderAdapter,
	flowService flowAdapter,
	ouService ouAdapter,
	entityTypeService entityTypeAdapter,
	roleService roleAdapter,
	roleAssignmentService roleAssignmentAdapter,
	groupService groupAdapter,
	resourceService resourceServerAdapter,
	themeService themeAdapter,
	layoutService layoutAdapter,
	userService userAdapter,
	translationService translationAdapter,
	agentService agentAdapter,
	presentationDefinitionService presentationDefinitionAdapter,
	credentialConfigurationService credentialConfigurationAdapter,
	serverConfigService serverConfigAdapter,
	gatewayService gatewayAdapter,
	notifTemplateService notificationTemplateAdapter,
	bus eventbus.EventBusInterface,
	authZENPDPServices ...authZENPDPAdapter,
) ImportServiceInterface {
	var authZENPDPService authZENPDPAdapter
	if len(authZENPDPServices) > 0 {
		authZENPDPService = authZENPDPServices[0]
	}
	return &importService{
		applicationService:             applicationService,
		idpService:                     idpService,
		senderService:                  senderService,
		authZENPDPService:              authZENPDPService,
		flowService:                    flowService,
		ouService:                      ouService,
		entityTypeService:              entityTypeService,
		roleService:                    roleService,
		roleAssignmentService:          roleAssignmentService,
		groupService:                   groupService,
		resourceService:                resourceService,
		themeService:                   themeService,
		layoutService:                  layoutService,
		userService:                    userService,
		translationService:             translationService,
		agentService:                   agentService,
		presentationDefinitionService:  presentationDefinitionService,
		credentialConfigurationService: credentialConfigurationService,
		serverConfigService:            serverConfigService,
		gatewayService:                 gatewayService,
		notifTemplateService:           notifTemplateService,
		bus:                            bus,
	}
}

// ImportResources imports the resources the request carries and removes the ones it names. Each
// resource is recorded by the service that writes it; the request itself is recorded once, as failed
// when any of its items failed, and a dry run, which writes nothing, is recorded too.
func (s *importService) ImportResources(
	ctx context.Context, request *ImportRequest,
) (*ImportResponse, *tidcommon.ServiceError) {
	var response *ImportResponse
	var svcErr *tidcommon.ServiceError
	switch {
	case s.runtime != nil && request != nil && !request.Managed && security.GetToken(ctx) != "" &&
		(request.ProjectID != "" || (request.Options != nil && request.Options.ThroughDefaultGateway)):
		response, svcErr = s.importThroughRuntime(ctx, request)
	case request != nil && request.ProjectID != "":
		svcErr = &ErrorProjectImportNotServed
	case s.runtime != nil && request != nil && request.Options != nil && request.Options.ThroughDefaultGateway:
		svcErr = &ErrorForwardingNeedsToken
	default:
		response, svcErr = s.importResources(ctx, request)
	}
	itemFailed := response != nil && response.Summary != nil && response.Summary.Failed > 0
	dryRun := request != nil && request.DryRun
	s.publishConfigurationEvent(ctx, audit.EventConfigurationImport, audit.ActionImport, svcErr, itemFailed,
		map[string]string{audit.DetailDryRun: strconv.FormatBool(dryRun)})
	return response, svcErr
}

// importResources imports the resources the request carries without publishing its audit event.
// withImportDefaults returns the options of a request with what it leaves out filled in: upsert and continue on error
// are on, and the target is the runtime.
func withImportDefaults(options *ImportOptions) *ImportOptions {
	if options == nil {
		options = &ImportOptions{}
	}
	if options.Upsert == nil {
		upsertEnabled := true
		options.Upsert = &upsertEnabled
	}
	if options.ContinueOnError == nil {
		continueOnErrorEnabled := true
		options.ContinueOnError = &continueOnErrorEnabled
	}
	if options.Target == "" {
		options.Target = importTargetRuntime
	}
	return options
}

// withForcedSharingEdits marks the context when the request asks for sharing edits the API refuses to be applied.
func withForcedSharingEdits(ctx context.Context, options *ImportOptions) context.Context {
	if options.ForceSharingEdits {
		return sharing.WithForcedEdits(ctx)
	}
	return ctx
}

// listRemovedSharing lists on a successful outcome what the replays run for its document removed to match it.
func listRemovedSharing(outcome *ImportItemOutcome, report *sharing.ReplayReport) {
	if outcome.Status != statusSuccess {
		return
	}
	for _, removed := range report.Removed() {
		outcome.RemovedSharing = append(outcome.RemovedSharing, RemovedSharingPolicy{
			PolicyID: removed.PolicyID, InitiatingOUID: removed.InitiatingOUID, Reshare: removed.Reshare})
	}
}

// emptyContentError is returned for an import that carries nothing to import or remove.
func emptyContentError() *tidcommon.ServiceError {
	return tidcommon.CustomServiceError(ErrorInvalidImportRequest,
		tidcommon.I18nMessage{Key: "error.import.emptyContent", DefaultValue: "import content cannot be empty"})
}

func (s *importService) importResources(
	ctx context.Context, request *ImportRequest,
) (*ImportResponse, *tidcommon.ServiceError) {
	if request == nil || (request.Content == "" && len(request.Deletions) == 0) {
		return nil, emptyContentError()
	}

	options := withImportDefaults(request.Options)
	ctx = withForcedSharingEdits(ctx, options)
	ctx = withManagedImport(ctx, request)
	if options.Target == importTargetFile {
		return nil, tidcommon.CustomServiceError(
			ErrorInvalidImportRequest,
			tidcommon.I18nMessage{
				Key:          "error.import.fileTargetNotSupported",
				DefaultValue: "file target is not supported; use runtime target",
			},
		)
	}

	// A request may carry only deletions, in which case there is no payload to resolve or parse.
	var docs []parsedDocument
	if request.Content != "" {
		resolvedContent, err := resolveTemplate(request.Content, request.Variables)
		if err != nil {
			log.GetLogger().Warn(ctx, "Import template resolution failed", log.String("error", err.Error()))
			return nil, &ErrorTemplateResolutionFailed
		}

		docs, err = parseDocuments(resolvedContent)
		if err != nil {
			log.GetLogger().Warn(ctx, "Import YAML parsing failed", log.String("error", err.Error()))
			return nil, &ErrorInvalidYAMLContent
		}
	}

	plan := newRemovalPlan(request.SharingRemovals, docs, request.DryRun)

	results := make([]ImportItemOutcome, 0, len(docs))
	imported := 0
	failed := 0
	flowIDAliases := make(map[string]string)
	var mandating []userSharingReplay
	var links []linkedDocument
	if request.DryRun {
		ctx = withPlannedUnits(ctx, newPlannedUnits())
	}

	orderedDocs := orderDocumentsByDependencies(docs)

	for _, doc := range orderedDocs {
		originalFlowID := ""
		if doc.ResourceType == resourceTypeFlow {
			var flowReq providers.CompleteFlowDefinition
			if err := doc.Node.Decode(&flowReq); err == nil {
				originalFlowID = flowReq.ID
			}
		}

		pendingBefore := len(mandating)
		docCtx, replayReport := sharing.WithReplayReport(ctx)
		outcome, resolved := s.resolveReferences(docCtx, doc)
		if resolved {
			outcome = s.importDocument(docCtx, doc, options, request.DryRun, flowIDAliases, &mandating,
				plan)
		}
		listRemovedSharing(&outcome, replayReport)
		outcome = s.markManaged(ctx, request, doc.ResourceType, outcome)
		if outcome.Status == statusSuccess {
			switch doc.ResourceType {
			case resourceTypeUser, resourceTypeAgent, resourceTypeApplication:
				if _, present := documentState(doc); present {
					outcome.Message = strings.TrimSpace(outcome.Message +
						" State in the document was ignored; a new identity starts ACTIVE " +
						"and an existing identity keeps its state")
				}
			}
		}
		results = append(results, outcome)
		if needsLinking(doc, outcome, request.DryRun) {
			links = append(links, linkedDocument{doc: doc, resultIndex: len(results) - 1})
		}
		for i := pendingBefore; i < len(mandating); i++ {
			mandating[i].resultIndex = len(results) - 1
		}

		plannedUnitsOf(ctx).record(doc, outcome)

		if doc.ResourceType == resourceTypeFlow && outcome.Status == statusSuccess && originalFlowID != "" &&
			outcome.ResourceID != "" && originalFlowID != outcome.ResourceID {
			flowIDAliases[originalFlowID] = outcome.ResourceID
		}

		if outcome.Status == statusSuccess {
			imported++
		} else {
			failed++
			if !options.IsContinueOnErrorEnabled() {
				break
			}
		}
	}

	// Groups and roles are imported before the flows that name them, and so before the applications, users and agents
	// their members and assignments name. Those are added now.
	unlinked := s.linkGroupsAndRoles(ctx, links, results)
	imported -= unlinked
	failed += unlinked

	// The sharing policies of a user that mandate roles are replayed now, once the roles' members and assignments are
	// added, for every user imported, whatever failed after it.
	refused := s.replayMandatingUserSharing(ctx, mandating, results)
	imported -= refused
	failed += refused

	// A policy the document dropped is removed once its resource is written, and a refusal turns the resource's
	// outcome into a failure, so it is counted as one.
	refusedRemovals := s.removeDroppedSharing(ctx, plan, results, request.DryRun)
	imported -= refusedRemovals
	failed += refusedRemovals

	// Deletions run after the upserts so that resources moved or replaced by this same request are in
	// place before their predecessors are pruned.
	deleted := 0
	if len(request.Deletions) > 0 && (failed == 0 || options.IsContinueOnErrorEnabled()) {
		deleteOutcomes, deleteCount, deleteFailures := s.deleteResources(ctx, request.Deletions, options,
			request.DryRun)
		results = append(results, deleteOutcomes...)
		deleted = deleteCount
		failed += deleteFailures
	}

	return &ImportResponse{
		Summary: &ImportSummary{
			TotalDocuments: len(docs),
			Imported:       imported,
			Deleted:        deleted,
			Failed:         failed,
			ImportedAt:     time.Now().UTC(),
		},
		Results:                 results,
		SharingRemovalsAccepted: len(request.SharingRemovals) > 0,
	}, nil
}

// resolveReferences replaces the var: and sec: references in a document with the values this
// deployment holds, before the document is imported. The service writing the resource then stores each
// value as it stores any other.
//
// A document whose references the store does not all hold is refused, naming them, rather than written
// with the reference text where a value belongs: a client secret stored as "sec:NAME" would reject
// every authentication, for a reason that no longer mentions the name.
//
// A document that refers to a secret from a field that is not a credential is refused too, before
// the store is read: resolved there, the secret would be stored as an ordinary value and could be
// read back by whoever wrote the document.
func (s *importService) resolveReferences(ctx context.Context, doc parsedDocument) (ImportItemOutcome, bool) {
	if s.references == nil {
		return ImportItemOutcome{}, true
	}
	err := s.references.ResolveDocument(ctx, doc.ResourceType, doc.Node)
	if err == nil {
		return ImportItemOutcome{}, true
	}
	outcome := ImportItemOutcome{
		ResourceType: doc.ResourceType,
		ResourceName: documentName(doc),
		Status:       statusFailed,
		Code:         ErrorUnresolvedReference.Code,
		Message:      err.Error(),
	}
	var misplaced *secretresolver.MisplacedSecretError
	if errors.As(err, &misplaced) {
		outcome.Code = ErrorMisplacedSecret.Code
		return outcome, false
	}
	var unresolved *secretresolver.UnresolvedError
	if !errors.As(err, &unresolved) {
		log.GetLogger().Error(ctx, "Failed to resolve the references in an imported document", log.Error(err))
		outcome.Message = "the values this resource refers to could not be read"
	}
	return outcome, false
}

// documentName reads a document's top-level name, for naming it in an outcome before it is decoded.
func documentName(doc parsedDocument) string {
	var named struct {
		Name string `yaml:"name"`
	}
	if doc.Node == nil || doc.Node.Decode(&named) != nil {
		return ""
	}
	return named.Name
}

// DeleteResource deletes the declarative resource file the request names.
func (s *importService) DeleteResource(
	ctx context.Context, request *DeleteResourceRequest,
) (*DeleteResourceResponse, *tidcommon.ServiceError) {
	response, svcErr := s.deleteResource(ctx, request)
	s.publishConfigurationEvent(ctx, audit.EventConfigurationDelete, audit.ActionDelete, svcErr, false, nil)
	return response, svcErr
}

// deleteResource deletes the declarative resource file the request names without publishing its audit
// event.
func (s *importService) deleteResource(
	ctx context.Context, request *DeleteResourceRequest,
) (*DeleteResourceResponse, *tidcommon.ServiceError) {
	if request == nil || request.ResourceType == "" || request.ResourceKey == "" {
		return nil, tidcommon.CustomServiceError(
			ErrorInvalidImportRequest,
			tidcommon.I18nMessage{
				Key:          "error.import.missingDeleteFields",
				DefaultValue: "resourceType and resourceKey are required",
			},
		)
	}

	deletedFile, svcErr := deleteFileBackedResource(ctx, request.ResourceType, request.ResourceKey)
	if svcErr != nil {
		return nil, svcErr
	}

	return &DeleteResourceResponse{
		ResourceType: request.ResourceType,
		ResourceKey:  request.ResourceKey,
		DeletedFile:  deletedFile,
	}, nil
}

// publishConfigurationEvent publishes the audit event of a request on the configuration as a whole, after
// it completed or was refused. The event names no resource: what a request carries is never recorded.
func (s *importService) publishConfigurationEvent(ctx context.Context, name string, action audit.Action,
	svcErr *tidcommon.ServiceError, itemFailed bool, details map[string]string) {
	target := audit.Ref{Type: audit.TargetTypeConfiguration}
	eventbus.TryPublish(ctx, s.bus, eventbus.NewEvent(ctx, name).With(
		audit.BatchPayload(ctx, target, action, svcErr, itemFailed).WithDetails(details)))
}

func (s *importService) importDocument(
	ctx context.Context, doc parsedDocument, options *ImportOptions, dryRun bool, flowIDAliases map[string]string,
	mandating *[]userSharingReplay, plan *removalPlan,
) ImportItemOutcome {
	switch doc.ResourceType {
	case resourceTypeApplication:
		return s.importApplication(ctx, doc, options, dryRun, flowIDAliases)
	case resourceTypeConnection:
		return s.importConnection(ctx, doc, options, dryRun)
	case resourceTypeFlow:
		return s.importFlow(ctx, doc, options, dryRun, plan)
	case resourceTypeOrganizationUnit:
		return s.importOrganizationUnit(ctx, doc, options, dryRun)
	case resourceTypeProject:
		return s.importProject(ctx, doc, options, dryRun)
	case resourceTypeEntityType:
		return s.importEntityType(ctx, doc, options, dryRun)
	case resourceTypeAgentType:
		return s.importEntityType(ctx, doc, options, dryRun)
	case resourceTypeRole:
		return s.importRole(ctx, doc, options, dryRun)
	case resourceTypeGroup:
		return s.importGroup(ctx, doc, options, dryRun)
	case resourceTypeResourceServer:
		return s.importResourceServer(ctx, doc, options, dryRun, plan)
	case resourceTypeAuthorizationDetailType:
		return s.importAuthorizationDetailType(ctx, doc, options, dryRun)
	case resourceTypeTheme:
		return s.importTheme(ctx, doc, options, dryRun)
	case resourceTypeLayout:
		return s.importLayout(ctx, doc, options, dryRun)
	case resourceTypeOpenID4VCSettings:
		return s.importOpenID4VCSettings(ctx, doc, options, dryRun)
	case resourceTypeUser:
		return s.importUser(ctx, doc, options, dryRun, mandating)
	case resourceTypeTranslation:
		return s.importTranslation(ctx, doc, dryRun)
	case resourceTypeAgent:
		return s.importAgent(ctx, doc, options, dryRun, flowIDAliases)
	case resourceTypePresentationDefinition:
		return s.importPresentationDefinition(ctx, doc, options, dryRun)
	case resourceTypeCredentialConfiguration:
		return s.importCredentialConfiguration(ctx, doc, options, dryRun)
	case resourceTypeServerConfig:
		return s.importServerConfig(ctx, doc, dryRun)
	case resourceTypeGateway:
		return s.importGateway(ctx, doc, options, dryRun)
	case resourceTypeNotificationTemplate:
		return s.importNotificationTemplate(ctx, doc, options, dryRun)
	default:
		return ImportItemOutcome{
			ResourceType: doc.ResourceType,
			Status:       statusFailed,
			Code:         ErrorInvalidImportRequest.Code,
			Message:      "unsupported resource document",
		}
	}
}

// importConnection imports a "connection" document, dispatching to the adapter of the service that
// holds the DTO connection.ParseConnectionFromNode resolves. The sharing policies the document
// carries are replayed once the connection is written.
func (s *importService) importConnection(
	ctx context.Context, doc parsedDocument, options *ImportOptions, dryRun bool,
) ImportItemOutcome {
	resource, err := connection.ParseConnectionFromNode(doc.Node)
	if err != nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeConnection,
			Status:       statusFailed,
			Code:         ErrorInvalidYAMLContent.Code,
			Message:      fmt.Sprintf("failed to decode connection document: %v", err),
		}
	}

	switch dto := resource.(type) {
	case *authzenpdp.AuthZENPDPConnection:
		outcome := s.importConnectionAuthZENPDP(ctx, dto, options, dryRun)
		return s.applyConnectionSharing(ctx, doc, outcome, dto.OUID, dryRun)
	case *httpconnection.HTTPConnection:
		outcome := s.importConnectionHTTP(ctx, dto, options, dryRun)
		return s.applyConnectionSharing(ctx, doc, outcome, dto.OUID, dryRun)
	case *providers.IDPDTO:
		outcome := s.importConnectionIDP(ctx, dto, options, dryRun)
		return s.applyConnectionSharing(ctx, doc, outcome, dto.OUID, dryRun)
	case *ncommon.NotificationSenderDTO:
		outcome := s.importConnectionSender(ctx, dto, options, dryRun)
		return s.applyConnectionSharing(ctx, doc, outcome, dto.OUID, dryRun)
	default:
		return ImportItemOutcome{
			ResourceType: resourceTypeConnection,
			Status:       statusFailed,
			Code:         ErrorInvalidImportRequest.Code,
			Message:      "unsupported connection document",
		}
	}
}

// applyConnectionSharing replays the sharing policies a connection document carries, after the connection
// itself is written, since a policy names the resource it governs. A refusal on a create undoes it: the
// caller is told the document failed and gets no id back, so a connection left behind would hold the name
// a retry needs. The owning organization unit is the one the import resolved on the connection.
func (s *importService) applyConnectionSharing(
	ctx context.Context, doc parsedDocument, outcome ImportItemOutcome, owningOUID string, dryRun bool,
) ImportItemOutcome {
	if dryRun || outcome.Status != statusSuccess {
		return outcome
	}
	policies, err := connection.ParseConnectionSharingPolicies(doc.Node)
	if err != nil {
		return decodeErrorOutcome(resourceTypeConnection, outcome.ResourceID, outcome.ResourceName, err)
	}
	refused := s.applySharingPolicies(ctx, connection.ConnectionSharingType, resourceTypeConnection,
		outcome.ResourceID, outcome.ResourceName, owningOUID, policies, outcome.Operation)
	if refused == nil {
		return outcome
	}
	if outcome.Operation == operationCreate {
		if delErr := s.deleteConnection(ctx, outcome.ResourceID); delErr != nil {
			log.GetLogger().Error(ctx, "Failed to remove a connection whose sharing policies were refused",
				log.String("connectionID", outcome.ResourceID), log.String("code", delErr.Code))
		}
	}
	return *refused
}

// importConnectionAuthZENPDP creates or updates an AuthZEN PDP connection from an import document.
func (s *importService) importConnectionAuthZENPDP(
	ctx context.Context, req *authzenpdp.AuthZENPDPConnection, options *ImportOptions, dryRun bool,
) ImportItemOutcome {
	if s.authZENPDPService == nil {
		return unsupportedAdapterOutcome(resourceTypeConnection, "AuthZEN PDP")
	}
	if svcErr := s.authZENPDPService.ResolveConnectionOU(ctx, req); svcErr != nil {
		return authZENPDPImportServiceError(req, operationCreate, svcErr)
	}
	if options.IsUpsertEnabled() && req.ID != "" {
		existing, svcErr := s.authZENPDPService.GetAuthZENPDP(ctx, req.ID)
		if svcErr != nil {
			return authZENPDPImportServiceError(req, operationUpdate, svcErr)
		}
		if existing != nil {
			if dryRun {
				// The owner cannot change, so an update that names another one is refused here as the real apply
				// would refuse it.
				if existing.OUID != req.OUID {
					return authZENPDPImportServiceError(req, operationUpdate, &authzenpdp.ErrorOUUpdateNotAllowed)
				}
				return successOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate)
			}
			if _, svcErr := s.authZENPDPService.UpdateAuthZENPDPConnection(
				ctx, req.ID, authZENPDPConnectionRequest(req)); svcErr != nil {
				return authZENPDPImportServiceError(req, operationUpdate, svcErr)
			}
			return successOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate)
		}
	}
	if dryRun {
		return successOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate)
	}
	created, svcErr := s.authZENPDPService.CreateAuthZENPDPConnection(
		ctx, authZENPDPConnectionRequest(req))
	if svcErr != nil {
		return authZENPDPImportServiceError(req, operationCreate, svcErr)
	}
	return successOutcome(resourceTypeConnection, created.ID, created.Name, operationCreate)
}

// importConnectionHTTP creates or updates an HTTP connection from an import document. An update keeps
// a stored secret the document omits under the same rule the connection API applies.
func (s *importService) importConnectionHTTP(
	ctx context.Context, req *httpconnection.HTTPConnection, options *ImportOptions, dryRun bool,
) ImportItemOutcome {
	if s.httpConnectionService == nil {
		return unsupportedAdapterOutcome(resourceTypeConnection, "HTTP connection")
	}
	if svcErr := s.httpConnectionService.ResolveConnectionOU(ctx, req); svcErr != nil {
		return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate, svcErr)
	}
	if options.IsUpsertEnabled() && req.ID != "" {
		existing, svcErr := s.httpConnectionService.GetHTTPConnection(ctx, req.ID)
		if svcErr == nil {
			if dryRun {
				svcErr = s.httpConnectionService.ValidateHTTPConnectionUpdate(ctx, existing, *req)
				return dryRunHTTPConnectionOutcome(req, operationUpdate, svcErr)
			}
			updated, svcErr := s.httpConnectionService.UpdateHTTPConnection(ctx, existing, *req)
			if svcErr != nil {
				return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
			}
			return successOutcome(resourceTypeConnection, updated.ID, updated.Name, operationUpdate)
		}
		if !isNotFoundServiceError(svcErr) {
			return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
		}
	}
	if dryRun {
		return dryRunHTTPConnectionOutcome(req, operationCreate,
			s.httpConnectionService.ValidateHTTPConnectionCreate(ctx, req))
	}
	created, svcErr := s.httpConnectionService.CreateHTTPConnection(ctx, *req)
	if svcErr != nil {
		return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate, svcErr)
	}
	return successOutcome(resourceTypeConnection, created.ID, created.Name, operationCreate)
}

// dryRunHTTPConnectionOutcome reports the outcome the service's validation gave the connection.
func dryRunHTTPConnectionOutcome(req *httpconnection.HTTPConnection, operation string,
	svcErr *tidcommon.ServiceError) ImportItemOutcome {
	if svcErr != nil {
		return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operation, svcErr)
	}
	return successOutcome(resourceTypeConnection, req.ID, req.Name, operation)
}

// authZENPDPConnectionRequest converts an imported connection into the service request shape.
func authZENPDPConnectionRequest(connection *authzenpdp.AuthZENPDPConnection) authzenpdp.ConnectionRequest {
	return authzenpdp.ConnectionRequest{
		ID:                       connection.ID,
		Name:                     connection.Name,
		Description:              connection.Description,
		OUID:                     connection.OUID,
		OUHandle:                 connection.OUHandle,
		Endpoint:                 connection.Endpoint,
		BatchEndpoint:            connection.BatchEndpoint,
		TimeoutMS:                connection.TimeoutMS,
		RetryCount:               &connection.RetryCount,
		SubjectAttributeMappings: connection.SubjectAttributeMappings,
	}
}

// authZENPDPImportServiceError converts a service error into an import outcome.
func authZENPDPImportServiceError(
	req *authzenpdp.AuthZENPDPConnection, operation string, svcErr *tidcommon.ServiceError,
) ImportItemOutcome {
	return ImportItemOutcome{
		ResourceType: resourceTypeConnection,
		ResourceID:   req.ID,
		ResourceName: req.Name,
		Operation:    operation,
		Status:       statusFailed,
		Code:         svcErr.Code,
		Message:      svcErr.Error.DefaultValue,
	}
}

func (s *importService) importConnectionIDP(
	ctx context.Context, req *providers.IDPDTO, options *ImportOptions, dryRun bool,
) ImportItemOutcome {
	ctx = idp.WithExpiredCertificatesAllowed(ctx)
	if s.idpService == nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeConnection,
			Status:       statusFailed,
			Code:         ErrorInvalidImportRequest.Code,
			Message:      "identity provider adapter is not configured",
		}
	}

	if svcErr := s.idpService.ResolveIdentityProviderOU(ctx, req); svcErr != nil {
		return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate, svcErr)
	}

	if dryRun {
		if options.IsUpsertEnabled() && req.ID != "" {
			existing, svcErr := s.idpService.GetIdentityProvider(ctx, req.ID)
			if svcErr == nil {
				// The owner cannot change, so an update that names another one is refused here as the real apply
				// would refuse it.
				if existing != nil && existing.OUID != req.OUID {
					return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate,
						&idp.ErrorIDPOUUpdateNotAllowed)
				}
				if existing != nil {
					if immutableErr := idp.ValidateImmutableFields(req, existing); immutableErr != nil {
						return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate,
							immutableErr)
					}
				}
				return successOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate)
			}

			if !isNotFoundServiceError(svcErr) {
				return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
			}
		}

		return successOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate)
	}

	if options.IsUpsertEnabled() && req.ID != "" {
		// The upsert looks the identity provider up rather than attempting an update, so a create is not
		// preceded by an audited failed update.
		_, svcErr := s.idpService.GetIdentityProvider(ctx, req.ID)
		if svcErr == nil {
			var updated *providers.IDPDTO
			if updated, svcErr = s.idpService.UpdateIdentityProvider(ctx, req.ID, req); svcErr != nil {
				return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
			}
			return ImportItemOutcome{
				ResourceType: resourceTypeConnection,
				ResourceID:   updated.ID,
				ResourceName: updated.Name,
				Operation:    operationUpdate,
				Status:       statusSuccess,
			}
		}

		if !isNotFoundServiceError(svcErr) {
			return ImportItemOutcome{
				ResourceType: resourceTypeConnection,
				ResourceID:   req.ID,
				ResourceName: req.Name,
				Operation:    operationUpdate,
				Status:       statusFailed,
				Code:         svcErr.Code,
				Message:      svcErr.Error.DefaultValue,
			}
		}
	}

	created, svcErr := s.idpService.CreateIdentityProvider(ctx, req)
	if svcErr != nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeConnection,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Operation:    operationCreate,
			Status:       statusFailed,
			Code:         svcErr.Code,
			Message:      svcErr.Error.DefaultValue,
		}
	}

	return ImportItemOutcome{
		ResourceType: resourceTypeConnection,
		ResourceID:   created.ID,
		ResourceName: created.Name,
		Operation:    operationCreate,
		Status:       statusSuccess,
	}
}

func (s *importService) importConnectionSender(
	ctx context.Context, req *ncommon.NotificationSenderDTO, options *ImportOptions, dryRun bool,
) ImportItemOutcome {
	if s.senderService == nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeConnection,
			Status:       statusFailed,
			Code:         ErrorInvalidImportRequest.Code,
			Message:      "notification sender adapter is not configured",
		}
	}

	if svcErr := s.senderService.ResolveSenderOU(ctx, req); svcErr != nil {
		return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate, svcErr)
	}

	if dryRun {
		if options.IsUpsertEnabled() && req.ID != "" {
			existing, svcErr := s.senderService.GetSender(ctx, req.ID)
			if svcErr == nil {
				if existing != nil && existing.OUID != req.OUID {
					return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate,
						&notification.ErrorSenderOUUpdateNotAllowed)
				}
				return successOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate)
			}

			if !isNotFoundServiceError(svcErr) {
				return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
			}
		}

		return successOutcome(resourceTypeConnection, req.ID, req.Name, operationCreate)
	}

	// The upsert looks the sender up rather than attempting an update, so a create is not preceded by an
	// audited failed update.
	exists := false
	if options.IsUpsertEnabled() && req.ID != "" {
		_, svcErr := s.senderService.GetSender(ctx, req.ID)
		if svcErr != nil && !isNotFoundServiceError(svcErr) {
			return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
		}
		exists = svcErr == nil
	}

	if exists {
		updated, svcErr := s.senderService.UpdateSender(ctx, req.ID, *req)
		if svcErr == nil {
			return ImportItemOutcome{
				ResourceType: resourceTypeConnection,
				ResourceID:   updated.ID,
				ResourceName: updated.Name,
				Operation:    operationUpdate,
				Status:       statusSuccess,
			}
		}

		return serviceErrorOutcome(resourceTypeConnection, req.ID, req.Name, operationUpdate, svcErr)
	}

	created, svcErr := s.senderService.CreateSender(ctx, *req)
	if svcErr != nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeConnection,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Operation:    operationCreate,
			Status:       statusFailed,
			Code:         svcErr.Code,
			Message:      svcErr.Error.DefaultValue,
		}
	}

	return ImportItemOutcome{
		ResourceType: resourceTypeConnection,
		ResourceID:   created.ID,
		ResourceName: created.Name,
		Operation:    operationCreate,
		Status:       statusSuccess,
	}
}

func (s *importService) importFlow(
	ctx context.Context, doc parsedDocument, options *ImportOptions, dryRun bool, plan *removalPlan,
) ImportItemOutcome {
	policies, values, err := flowmgt.ParseFlowSharing(doc.Node)
	if err != nil {
		var head struct {
			ID   string `yaml:"id"`
			Name string `yaml:"name"`
		}
		_ = doc.Node.Decode(&head)
		return decodeErrorOutcome(resourceTypeFlow, head.ID, head.Name, err)
	}

	outcome := s.importFlowDefinition(ctx, doc, options, dryRun, policies, plan)
	if dryRun || outcome.Status != statusSuccess {
		return outcome
	}
	// An update carries its sharing policies in the same transaction as the flow, so only a create is left to apply.
	if outcome.Operation != operationUpdate {
		if outcome = s.applyFlowSharing(ctx, outcome, policies); outcome.Status != statusSuccess {
			return outcome
		}
	}
	return s.applyFlowVariableValues(ctx, outcome, values)
}

// applyFlowSharing replays the sharing policies a flow document carries after a create, since a policy names the
// resource it governs. The terms are checked against the variables the flow declares first. Any failure undoes the
// create, whether the terms are refused or the flow cannot be read back: the caller is told the document failed and
// gets no id back, so a flow left behind would hold the handle a retry needs. An update does not come through here,
// as it applies the policies in the transaction that updates the flow.
func (s *importService) applyFlowSharing(
	ctx context.Context, outcome ImportItemOutcome, policies []sharing.PolicyRequest,
) ImportItemOutcome {
	if len(policies) == 0 {
		return outcome
	}

	var refused *ImportItemOutcome
	if svcErr := s.flowService.ValidateSharingPolicies(ctx, outcome.ResourceID, policies); svcErr != nil {
		failed := serviceErrorOutcome(
			resourceTypeFlow, outcome.ResourceID, outcome.ResourceName, outcome.Operation, svcErr)
		refused = &failed
	} else if flow, svcErr := s.flowService.GetFlow(ctx, outcome.ResourceID); svcErr != nil {
		failed := serviceErrorOutcome(
			resourceTypeFlow, outcome.ResourceID, outcome.ResourceName, outcome.Operation, svcErr)
		refused = &failed
	} else {
		refused = s.applySharingPolicies(ctx, flowmgt.FlowSharingType, resourceTypeFlow,
			outcome.ResourceID, outcome.ResourceName, flow.OUID, policies, outcome.Operation)
	}
	if refused == nil {
		return outcome
	}
	s.undoFlowCreate(ctx, outcome.ResourceID, "sharing policies were refused")
	return *refused
}

// applyFlowVariableValues sets the values the organization units saved for a flow, once its policies are in place,
// since a unit may hold only what its rules let it. Each unit's values replace what it held, and a unit the document
// does not name keeps its own. The values are checked as they would be if the unit set them through the API. A refusal
// undoes a create, for the reason a refused policy does, and leaves an update as it was written: the flow and its
// policies are already in.
func (s *importService) applyFlowVariableValues(
	ctx context.Context, outcome ImportItemOutcome, values []flowmgt.FlowUnitValues,
) ImportItemOutcome {
	for _, unit := range values {
		_, svcErr := s.flowService.SetVariables(ctx, outcome.ResourceID, unit.OUID, flowmgt.SetVariablesRequest(unit))
		if svcErr == nil {
			continue
		}
		if outcome.Operation == operationCreate {
			s.undoFlowCreate(ctx, outcome.ResourceID, "variable values were refused")
		}
		return serviceErrorOutcome(
			resourceTypeFlow, outcome.ResourceID, outcome.ResourceName, outcome.Operation, svcErr)
	}
	return outcome
}

// undoFlowCreate removes a flow a failed document just created. The caller is told the document failed and gets no id
// back, so a flow left behind would hold the handle a retry needs.
func (s *importService) undoFlowCreate(ctx context.Context, flowID, reason string) {
	if delErr := s.flowService.DeleteFlow(ctx, flowID); delErr != nil {
		log.GetLogger().Error(ctx, "Failed to remove a flow whose document was refused: "+reason,
			log.String("flowID", flowID), log.String("code", delErr.Code))
	}
}

// updateImportedFlow updates a flow from a document. The sharing policies the document carries go in with the flow, in
// one transaction, and are checked against the new definition rather than against the policies the flow holds.
func (s *importService) updateImportedFlow(
	ctx context.Context, flowID string, flowDef *flowmgt.FlowDefinition, policies []sharing.PolicyRequest,
) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
	if len(policies) == 0 {
		return s.flowService.UpdateFlow(ctx, flowID, flowDef)
	}
	return s.flowService.UpdateFlowWithSharing(ctx, flowID, flowDef, policies)
}

// resolveFlowOU resolves the unit a flow is owned by. The same dry run writes a project it creates or updates
// first, as the real import finds it, so such a project is checked by the types it would manage once written,
// not as it is stored. A flow that names only the project is owned by the system unit, which is then taken as
// the real resolution takes it.
func (s *importService) resolveFlowOU(ctx context.Context, flowDef *flowmgt.FlowDefinition) *tidcommon.ServiceError {
	svcErr := s.flowService.ResolveFlowOU(ctx, flowDef)
	planned := plannedUnitsOf(ctx)
	if s.ouService == nil || !planned.hasProject(flowDef.ProjectID) {
		return svcErr
	}
	if !planned.projectManages(flowDef.ProjectID, security.ResourceTypeFlow) {
		return &projectscope.ErrorTypeNotManaged
	}
	if svcErr == nil || (svcErr.Code != flowmgt.ErrorInvalidProject.Code &&
		svcErr.Code != projectscope.TypeNotManagedErrorCode) {
		return svcErr
	}
	if flowDef.OUID == "" && flowDef.OUHandle == "" {
		systemOUID, svcErr := s.ouService.GetSystemOUID(ctx)
		if svcErr != nil {
			return svcErr
		}
		flowDef.OUID = systemOUID
		return nil
	}
	projectID := flowDef.ProjectID
	flowDef.ProjectID = ""
	defer func() { flowDef.ProjectID = projectID }()
	return s.flowService.ResolveFlowOU(ctx, flowDef)
}

// existingFlowInProject returns the flow an upsert updates, found by ID and then by handle, when it is already in the
// project the document names. An update keeps a flow in its project without checking the project again.
func (s *importService) existingFlowInProject(ctx context.Context, options *ImportOptions,
	req *providers.CompleteFlowDefinition) *providers.CompleteFlowDefinition {
	if !options.IsUpsertEnabled() || req.ProjectID == "" {
		return nil
	}
	var existing *providers.CompleteFlowDefinition
	var svcErr *tidcommon.ServiceError
	if req.ID != "" {
		existing, svcErr = s.flowService.GetFlow(ctx, req.ID)
	}
	if req.ID == "" || svcErr != nil {
		existing, svcErr = s.flowService.GetFlowByHandle(ctx, req.Handle, req.FlowType)
	}
	if svcErr != nil || existing == nil || existing.ProjectID != req.ProjectID {
		return nil
	}
	return existing
}

// resolveImportedFlowOU resolves the unit of an imported flow: in its project for an upsert that leaves it there,
// otherwise as a new flow.
func (s *importService) resolveImportedFlowOU(ctx context.Context, options *ImportOptions,
	req *providers.CompleteFlowDefinition, flowDef *flowmgt.FlowDefinition) *tidcommon.ServiceError {
	if existing := s.existingFlowInProject(ctx, options, req); existing != nil {
		return s.resolveFlowOUInItsProject(ctx, flowDef, existing)
	}
	return s.resolveFlowOU(ctx, flowDef)
}

// resolveFlowOUInItsProject resolves the unit of a flow an upsert updates in the project it is already in. As the
// update does, it skips the project check and keeps the flow's unit when the document names none.
func (s *importService) resolveFlowOUInItsProject(ctx context.Context, flowDef *flowmgt.FlowDefinition,
	existing *providers.CompleteFlowDefinition) *tidcommon.ServiceError {
	if flowDef.OUID == "" && flowDef.OUHandle == "" {
		flowDef.OUID = existing.OUID
	}
	projectID := flowDef.ProjectID
	flowDef.ProjectID = ""
	defer func() { flowDef.ProjectID = projectID }()
	return s.flowService.ResolveFlowOU(ctx, flowDef)
}

// importFlowDefinition creates or updates the flow a "flow" document describes.
func (s *importService) importFlowDefinition(
	ctx context.Context, doc parsedDocument, options *ImportOptions, dryRun bool, policies []sharing.PolicyRequest,
	plan *removalPlan,
) ImportItemOutcome {
	if s.flowService == nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeFlow,
			Status:       statusFailed,
			Code:         ErrorInvalidImportRequest.Code,
			Message:      "flow adapter is not configured",
		}
	}

	var req providers.CompleteFlowDefinition
	if err := doc.Node.Decode(&req); err != nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeFlow,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Status:       statusFailed,
			Code:         ErrorInvalidYAMLContent.Code,
			Message:      fmt.Sprintf("failed to decode flow document: %v", err),
		}
	}

	flowDef := &flowmgt.FlowDefinition{
		ID:        req.ID,
		Handle:    req.Handle,
		Name:      req.Name,
		FlowType:  req.FlowType,
		Nodes:     req.Nodes,
		OUID:      req.OUID,
		OUHandle:  req.OUHandle,
		ProjectID: req.ProjectID,
	}

	svcErr := s.resolveImportedFlowOU(ctx, options, &req, flowDef)
	if svcErr != nil {
		// A dry run takes a unit the same import creates first as there, as the real import finds it.
		planned, ok := plannedUnitsOf(ctx).resolve(flowDef.OUID, flowDef.OUHandle)
		if !dryRun || !ok || svcErr.Code != flowmgt.ErrorInvalidFlowOU.Code {
			return serviceErrorOutcome(resourceTypeFlow, req.ID, req.Name, operationCreate, svcErr)
		}
		flowDef.OUID = planned
		flowDef.OUHandle = ""
	}

	if dryRun {
		if options.IsUpsertEnabled() && req.ID != "" {
			existing, svcErr := s.flowService.GetFlow(ctx, req.ID)
			if svcErr == nil {
				// The owner cannot change, so an update that names another one is refused here as the real apply
				// would refuse it.
				if existing != nil && existing.OUID != flowDef.OUID {
					return serviceErrorOutcome(resourceTypeFlow, req.ID, req.Name, operationUpdate,
						&flowmgt.ErrorOUUpdateNotAllowed)
				}
				return successOutcome(resourceTypeFlow, req.ID, req.Name, operationUpdate)
			}

			if !isNotFoundServiceError(svcErr) {
				return serviceErrorOutcome(resourceTypeFlow, req.ID, req.Name, operationUpdate, svcErr)
			}

			existingByHandle, handleErr := s.flowService.GetFlowByHandle(ctx, req.Handle, req.FlowType)
			if handleErr == nil {
				if refusal := s.refuseUnmarkedAdoption(ctx, existingByHandle.ID); refusal != nil {
					return serviceErrorOutcome(resourceTypeFlow, existingByHandle.ID, req.Name,
						operationUpdate, refusal)
				}
				if existingByHandle.OUID != flowDef.OUID {
					return serviceErrorOutcome(resourceTypeFlow, existingByHandle.ID, req.Name, operationUpdate,
						&flowmgt.ErrorOUUpdateNotAllowed)
				}
				return successOutcome(resourceTypeFlow, existingByHandle.ID, req.Name, operationUpdate)
			}

			if !isNotFoundServiceError(handleErr) {
				return serviceErrorOutcome(resourceTypeFlow, req.ID, req.Name, operationUpdate, handleErr)
			}
		}

		return successOutcome(resourceTypeFlow, req.ID, req.Name, operationCreate)
	}

	if options.IsUpsertEnabled() && req.ID != "" {
		// The flow is looked up, by ID and then by handle as the dry run does, before it is updated or created,
		// so the flow service never records a failed update or create on the way to the one that is applied.
		existingID := ""
		if _, svcErr := s.flowService.GetFlow(ctx, req.ID); svcErr == nil {
			existingID = req.ID
		} else if !isNotFoundServiceError(svcErr) {
			return serviceErrorOutcome(resourceTypeFlow, req.ID, req.Name, operationUpdate, svcErr)
		} else if existingByHandle, handleErr := s.flowService.GetFlowByHandle(
			ctx, req.Handle, req.FlowType); handleErr == nil {
			if refusal := s.refuseUnmarkedAdoption(ctx, existingByHandle.ID); refusal != nil {
				return serviceErrorOutcome(resourceTypeFlow, existingByHandle.ID, req.Name, operationUpdate, refusal)
			}
			existingID = existingByHandle.ID
		} else if !isNotFoundServiceError(handleErr) {
			return serviceErrorOutcome(resourceTypeFlow, req.ID, req.Name, operationUpdate, handleErr)
		}

		if existingID != "" {
			// The policies the document dropped go before the flow is written. The write checks the policies the flow
			// holds against its new definition, and one the document drops may no longer fit it.
			var removed []RemovedSharingPolicy
			if initiators := plan.initiators(resourceTypeFlow, req.ID, existingID); len(initiators) > 0 {
				var failure *sharingRemovalFailure
				if removed, failure = s.removeSharingOf(ctx, resourceTypeFlow, existingID, initiators,
					plan.stillNamed(resourceTypeFlow, req.ID, existingID)); failure != nil {
					return ImportItemOutcome{ResourceType: resourceTypeFlow, ResourceID: existingID,
						ResourceName: req.Name, Operation: operationUpdate, Status: statusFailed, Code: failure.Code,
						Message: failure.Message}
				}
			}
			updated, svcErr := s.updateImportedFlow(ctx, existingID, flowDef, policies)
			if svcErr != nil {
				failed := serviceErrorOutcome(resourceTypeFlow, existingID, req.Name, operationUpdate, svcErr)
				failed.RemovedSharing = removed
				return failed
			}
			return ImportItemOutcome{
				ResourceType:   resourceTypeFlow,
				ResourceID:     updated.ID,
				ResourceName:   updated.Name,
				Operation:      operationUpdate,
				Status:         statusSuccess,
				RemovedSharing: removed,
			}
		}
	}

	created, svcErr := s.flowService.CreateFlow(ctx, flowDef)
	if svcErr != nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeFlow,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Operation:    operationCreate,
			Status:       statusFailed,
			Code:         svcErr.Code,
			Message:      svcErr.Error.DefaultValue,
		}
	}

	return ImportItemOutcome{
		ResourceType: resourceTypeFlow,
		ResourceID:   created.ID,
		ResourceName: created.Name,
		Operation:    operationCreate,
		Status:       statusSuccess,
	}
}

var resourceDependencyOrder = []string{
	// A gateway refers to no other resource and nothing refers to it, so its position is free.
	// First keeps it out of the way of the ordering that does matter.
	resourceTypeGateway,
	// Before everything that is placed in a project, organization units included.
	resourceTypeProject,
	// After the project an authorization details type belongs to, so a project and its types import together and
	// a removal takes the types off before the project, which is not deleted while it still has them.
	resourceTypeAuthorizationDetailType,
	resourceTypeOrganizationUnit,
	resourceTypeEntityType,
	resourceTypeAgentType,
	resourceTypeConnection,
	resourceTypeResourceServer,
	// After the organization unit that holds a template, which is not deleted while it does, and before the flows
	// that send it, so a flow is removed before the template it names.
	resourceTypeNotificationTemplate,
	resourceTypeFlow,
	resourceTypeTheme,
	resourceTypeLayout,
	// After the project it belongs to, so a removal takes the profile off before the project, which is not
	// deleted while it still has one.
	resourceTypeOpenID4VCSettings,
	resourceTypeApplication,
	resourceTypeUser,
	resourceTypeAgent,
	resourceTypeGroup,
	resourceTypeRole,
	resourceTypeTranslation,
	resourceTypePresentationDefinition,
	resourceTypeCredentialConfiguration,
}

// importDependencyOrder is the order an import writes resources in: resourceDependencyOrder with groups and roles
// before the flows that may assign them. A group's members and a role's assignments name resources imported after the
// flows, so those are added in a later pass, after the agents. A deletion keeps resourceDependencyOrder.
var importDependencyOrder = groupsAndRolesBeforeFlows(resourceDependencyOrder)

// groupsAndRolesBeforeFlows returns order with the groups and roles moved to just before the flows.
func groupsAndRolesBeforeFlows(order []string) []string {
	moved := []string{resourceTypeGroup, resourceTypeRole}
	result := make([]string, 0, len(order))
	for _, resourceType := range order {
		if slices.Contains(moved, resourceType) {
			continue
		}
		if resourceType == resourceTypeFlow {
			result = append(result, moved...)
		}
		result = append(result, resourceType)
	}
	return result
}

func orderDocumentsByDependencies(docs []parsedDocument) []parsedDocument {
	priority := make(map[string]int, len(importDependencyOrder))
	for i, resourceType := range importDependencyOrder {
		priority[resourceType] = i
	}

	ordered := make([]parsedDocument, len(docs))
	copy(ordered, docs)

	sort.SliceStable(ordered, func(i, j int) bool {
		pi, okI := priority[ordered[i].ResourceType]
		if !okI {
			pi = len(priority) + 1
		}
		pj, okJ := priority[ordered[j].ResourceType]
		if !okJ {
			pj = len(priority) + 1
		}
		if pi != pj {
			return pi < pj
		}
		return ordered[i].Sequence < ordered[j].Sequence
	})

	return orderFlowsByCalls(ordered)
}

func (s *importService) importApplication(
	ctx context.Context, doc parsedDocument, options *ImportOptions, dryRun bool, flowIDAliases map[string]string,
) ImportItemOutcome {
	var req appmodel.ApplicationRequestWithID
	if err := doc.Node.Decode(&req); err != nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeApplication,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Status:       statusFailed,
			Code:         ErrorInvalidYAMLContent.Code,
			Message:      fmt.Sprintf("failed to decode application document: %v", err),
		}
	}

	if s.applicationService == nil {
		return ImportItemOutcome{
			ResourceType: resourceTypeApplication,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Status:       statusFailed,
			Code:         ErrorAdapterNotConfigured.Code,
			Message:      "application adapter not configured",
		}
	}

	if mappedFlowID, ok := flowIDAliases[req.AuthFlowID]; ok {
		req.AuthFlowID = mappedFlowID
	}
	if mappedFlowID, ok := flowIDAliases[req.DeviceGrantFlowID]; ok {
		req.DeviceGrantFlowID = mappedFlowID
	}
	if mappedFlowID, ok := flowIDAliases[req.CIBAFlowID]; ok {
		req.CIBAFlowID = mappedFlowID
	}
	if mappedFlowID, ok := flowIDAliases[req.RegistrationFlowID]; ok {
		req.RegistrationFlowID = mappedFlowID
	}
	if mappedFlowID, ok := flowIDAliases[req.SignOutFlowID]; ok {
		req.SignOutFlowID = mappedFlowID
	}

	appDTO := applicationRequestToDTO(&req)
	normalizeOAuthConfigForImport(ctx, appDTO)
	// The upsert looks the application up rather than attempting an update, so a create is not preceded
	// by an audited failed update.
	exists := false
	if options.IsUpsertEnabled() && req.ID != "" {
		_, svcErr := s.applicationService.GetApplication(ctx, req.ID)
		if svcErr != nil && !isNotFoundServiceError(svcErr) {
			return serviceErrorOutcome(resourceTypeApplication, req.ID, req.Name, operationUpdate, svcErr)
		}
		exists = svcErr == nil
	}

	if dryRun {
		if exists {
			return successOutcome(resourceTypeApplication, req.ID, req.Name, operationUpdate)
		}
		return successOutcome(resourceTypeApplication, req.ID, req.Name, operationCreate)
	}

	if exists {
		updated, svcErr := s.applicationService.UpdateApplication(ctx, req.ID, appDTO)
		if svcErr == nil {
			stored, getErr := s.applicationService.GetApplication(ctx, updated.ID)
			if getErr != nil {
				return serviceErrorOutcome(resourceTypeApplication, updated.ID, updated.Name,
					operationUpdate, getErr)
			}
			if outcome := s.applySharingPolicies(ctx, application.ApplicationSharingType,
				resourceTypeApplication, updated.ID, updated.Name, stored.OUID,
				req.SharingPolicies, operationUpdate); outcome != nil {
				return *outcome
			}
			return ImportItemOutcome{
				ResourceType: resourceTypeApplication,
				ResourceID:   updated.ID,
				ResourceName: updated.Name,
				Operation:    operationUpdate,
				Status:       statusSuccess,
			}
		}

		return ImportItemOutcome{
			ResourceType: resourceTypeApplication,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Operation:    operationUpdate,
			Status:       statusFailed,
			Code:         svcErr.Code,
			Message:      svcErr.Error.DefaultValue,
		}
	}

	created, svcErr := s.applicationService.CreateApplication(ctx, appDTO)
	if svcErr != nil {
		failureLogFields := []log.Field{
			log.String("appID", req.ID),
			log.String("name", req.Name),
			log.String("code", svcErr.Code),
			log.String("error", svcErr.Error.DefaultValue),
			log.String("authFlowID", appDTO.AuthFlowID),
			log.String("registrationFlowID", appDTO.RegistrationFlowID),
			log.Bool("isRegistrationFlowEnabled", appDTO.IsRegistrationFlowEnabled),
		}
		if svcErr.ErrorDescription.DefaultValue != "" {
			failureLogFields = append(failureLogFields,
				log.String("errorDescription", svcErr.ErrorDescription.DefaultValue))
		}
		if oauthConfig := getOAuthConfigForImportLog(appDTO); oauthConfig != nil {
			failureLogFields = append(failureLogFields,
				log.String("clientID", oauthConfig.ClientID),
				log.Bool("hasClientSecret", oauthConfig.ClientSecret != ""),
				log.Bool("publicClient", oauthConfig.PublicClient),
				log.Bool("pkceRequired", oauthConfig.PKCERequired),
				log.String("tokenEndpointAuthMethod", string(oauthConfig.TokenEndpointAuthMethod)),
				log.Any("grantTypes", oauthConfig.GrantTypes),
				log.Any("responseTypes", oauthConfig.ResponseTypes),
				log.Any("redirectURIs", oauthConfig.RedirectURIs),
			)
		}

		log.GetLogger().Warn(ctx, "Application import create failed", failureLogFields...)

		if svcErr.Code == invalidOAuthConfigurationCode {
			log.GetLogger().Debug(ctx,
				"Application import failed due to invalid OAuth configuration", failureLogFields...)
		}

		return ImportItemOutcome{
			ResourceType: resourceTypeApplication,
			ResourceID:   req.ID,
			ResourceName: req.Name,
			Operation:    operationCreate,
			Status:       statusFailed,
			Code:         svcErr.Code,
			Message:      svcErr.Error.DefaultValue,
		}
	}

	// The policies come after the application exists, because a policy names the resource it
	// governs. A refusal therefore has to undo the create: the caller is told the document failed
	// and gets no id back, so an application left behind would hold the name and client id a retry
	// needs.
	if outcome := s.applySharingPolicies(ctx, application.ApplicationSharingType,
		resourceTypeApplication, created.ID, created.Name, created.OUID,
		req.SharingPolicies, operationCreate); outcome != nil {
		if delErr := s.applicationService.DeleteApplication(ctx, created.ID); delErr != nil {
			log.GetLogger().Error(ctx, "Failed to remove an application whose sharing policies were refused",
				log.String("appID", created.ID), log.String("code", delErr.Code))
		}
		return *outcome
	}

	return ImportItemOutcome{
		ResourceType: resourceTypeApplication,
		ResourceID:   created.ID,
		ResourceName: created.Name,
		Operation:    operationCreate,
		Status:       statusSuccess,
	}
}

func applicationRequestToDTO(req *appmodel.ApplicationRequestWithID) *appmodel.ApplicationDTO {
	appDTO := &appmodel.ApplicationDTO{
		ID:          req.ID,
		OUID:        req.OUID,
		OUHandle:    req.OUHandle,
		ProjectID:   req.ProjectID,
		Name:        req.Name,
		Description: req.Description,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:                req.AuthFlowID,
			AuthFlowHandle:            req.AuthFlowHandle,
			DeviceGrantFlowID:         req.DeviceGrantFlowID,
			DeviceGrantFlowHandle:     req.DeviceGrantFlowHandle,
			CIBAFlowID:                req.CIBAFlowID,
			CIBAFlowHandle:            req.CIBAFlowHandle,
			RegistrationFlowID:        req.RegistrationFlowID,
			RegistrationFlowHandle:    req.RegistrationFlowHandle,
			IsRegistrationFlowEnabled: req.IsRegistrationFlowEnabled,
			RecoveryFlowID:            req.RecoveryFlowID,
			RecoveryFlowHandle:        req.RecoveryFlowHandle,
			IsRecoveryFlowEnabled:     req.IsRecoveryFlowEnabled,
			SignOutFlowID:             req.SignOutFlowID,
			SignOutFlowHandle:         req.SignOutFlowHandle,
			ThemeID:                   req.ThemeID,
			LayoutID:                  req.LayoutID,
			Assertion:                 req.Assertion,
			LoginConsent:              req.LoginConsent,
			AllowedUserTypes:          req.AllowedUserTypes,
			AllowedAgentTypes:         req.AllowedAgentTypes,
			PasskeyAllowedOrigins:     req.PasskeyAllowedOrigins,
			Attestation:               req.Attestation,
		},
		Type:       req.Type,
		Template:   req.Template,
		FlowSecret: req.FlowSecret,
		URL:        req.URL,
		LogoURL:    req.LogoURL,
		TosURI:     req.TosURI,
		PolicyURI:  req.PolicyURI,
		Contacts:   req.Contacts,
		Metadata:   req.Metadata,
	}

	if len(req.InboundAuthConfig) > 0 {
		inboundAuthConfigDTOs := make([]providers.InboundAuthConfigWithSecret, 0, len(req.InboundAuthConfig))
		for _, config := range req.InboundAuthConfig {
			if config.Type != providers.OAuthInboundAuthType || config.OAuthConfig == nil {
				continue
			}

			inboundAuthConfigDTOs = append(inboundAuthConfigDTOs, providers.InboundAuthConfigWithSecret{
				Type: config.Type,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                           config.OAuthConfig.ClientID,
					ClientSecret:                       config.OAuthConfig.ClientSecret,
					RedirectURIs:                       config.OAuthConfig.RedirectURIs,
					PostLogoutRedirectURIs:             config.OAuthConfig.PostLogoutRedirectURIs,
					BackchannelLogoutURI:               config.OAuthConfig.BackchannelLogoutURI,
					GrantTypes:                         config.OAuthConfig.GrantTypes,
					ResponseTypes:                      config.OAuthConfig.ResponseTypes,
					TokenEndpointAuthMethod:            config.OAuthConfig.TokenEndpointAuthMethod,
					PKCERequired:                       config.OAuthConfig.PKCERequired,
					PublicClient:                       config.OAuthConfig.PublicClient,
					RequirePushedAuthorizationRequests: config.OAuthConfig.RequirePushedAuthorizationRequests,
					DPoPBoundAccessTokens:              config.OAuthConfig.DPoPBoundAccessTokens,
					IncludeActClaim:                    config.OAuthConfig.IncludeActClaim,
					ClientIDMetadataDocument:           config.OAuthConfig.ClientIDMetadataDocument,
					Token:                              config.OAuthConfig.Token,
					Scopes:                             config.OAuthConfig.Scopes,
					UserInfo:                           config.OAuthConfig.UserInfo,
					ScopeClaims:                        config.OAuthConfig.ScopeClaims,
					Certificate:                        config.OAuthConfig.Certificate,
					AcrValues:                          config.OAuthConfig.AcrValues,
				},
			})
		}
		appDTO.InboundAuthConfig = inboundAuthConfigDTOs
	}

	return appDTO
}

func getOAuthConfigForImportLog(appDTO *appmodel.ApplicationDTO) *providers.OAuthConfigWithSecret {
	if appDTO == nil {
		return nil
	}

	for _, inboundAuth := range appDTO.InboundAuthConfig {
		if inboundAuth.Type == providers.OAuthInboundAuthType && inboundAuth.OAuthConfig != nil {
			return inboundAuth.OAuthConfig
		}
	}

	return nil
}

func normalizeOAuthConfigForImport(ctx context.Context, appDTO *appmodel.ApplicationDTO) {
	oauthConfig := getOAuthConfigForImportLog(appDTO)
	if oauthConfig == nil {
		return
	}

	if dropUnusedClientSecret(oauthConfig) {
		log.GetLogger().Debug(ctx, "Dropping client_secret for client import that does not use a client secret",
			log.String("appID", appDTO.ID),
			log.String("name", appDTO.Name),
			log.String("clientID", oauthConfig.ClientID),
			log.String("tokenEndpointAuthMethod", string(oauthConfig.TokenEndpointAuthMethod)))
	}
}

// dropUnusedClientSecret clears a client_secret given for a client that does not authenticate with one
// (public, private_key_jwt or none), so an older or hand edited bundle still imports. It reports whether a
// secret was dropped.
func dropUnusedClientSecret(oauthConfig *providers.OAuthConfigWithSecret) bool {
	if oauthConfig == nil || oauthConfig.ClientSecret == "" || inboundclient.UsesClientSecret(oauthConfig) {
		return false
	}
	oauthConfig.ClientSecret = ""
	return true
}

func isNotFoundServiceError(svcErr *tidcommon.ServiceError) bool {
	if svcErr == nil {
		return false
	}
	_, ok := notFoundErrorCodes[svcErr.Code]
	return ok
}
