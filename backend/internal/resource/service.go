// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package resource implements the resource management service.
package resource

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	flowcommon "github.com/thunder-id/thunderid/internal/flow/common"
	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/filter"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/utils"
	"github.com/thunder-id/thunderid/internal/system/valueref"
)

const (
	loggerComponentName = "ResourceMgtService"

	// validPermissionCharacters defines the allowed characters for permission strings.
	// Allowed: a-z A-Z 0-9 and delimiter characters (. _ : - /)
	validPermissionCharacters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" +
		serverconst.ValidPermissionDelimiters
)

// projectIDQueryParam is the query parameter that lists the resource servers of one project.
const projectIDQueryParam = "projectId"

// IsPermissionDelimiter reports whether r is one of the allowed delimiter characters in a
// permission string (see serverconst.ValidPermissionDelimiters).
func IsPermissionDelimiter(r rune) bool {
	return strings.ContainsRune(serverconst.ValidPermissionDelimiters, r)
}

// ResourceServiceInterface defines the interface for the resource service.
type ResourceServiceInterface interface {
	// Resource Server operations
	CreateResourceServer(
		ctx context.Context,
		rs providers.ResourceServer,
	) (*providers.ResourceServer, *tidcommon.ServiceError)
	GetResourceServer(ctx context.Context, id string) (*providers.ResourceServer, *tidcommon.ServiceError)
	GetResourceServerList(ctx context.Context, limit, offset int) (*ResourceServerList, *tidcommon.ServiceError)
	// GetOrganizationResourceServerList is the organization-view listing. On a deployment that serves
	// projects, it leaves out the resource servers of a project unless includeAll is set.
	GetOrganizationResourceServerList(
		ctx context.Context, limit, offset int, includeAll bool,
	) (*ResourceServerList, *tidcommon.ServiceError)
	GetResourceServerListByOUID(
		ctx context.Context, ouID string, limit, offset int,
	) (*ResourceServerList, *tidcommon.ServiceError)
	GetResourceServerListByProject(
		ctx context.Context, projectID, ouID string, limit, offset int,
	) (*ResourceServerList, *tidcommon.ServiceError)
	// ProjectHasResourceServers reports whether any resource server, runtime or declared, belongs to the
	// project.
	ProjectHasResourceServers(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError)
	UpdateResourceServer(
		ctx context.Context, id string, rs providers.ResourceServer,
	) (*providers.ResourceServer, *tidcommon.ServiceError)
	DeleteResourceServer(ctx context.Context, id string) *tidcommon.ServiceError
	GetResourceServerByIdentifier(
		ctx context.Context, identifier string,
	) (*providers.ResourceServer, *tidcommon.ServiceError)
	IsResourceServerDeclarative(id string) bool

	// Resource operations
	CreateResource(ctx context.Context, resourceServerID string, res providers.Resource) (
		*providers.Resource, *tidcommon.ServiceError)
	GetResource(ctx context.Context, resourceServerID, id string) (*providers.Resource, *tidcommon.ServiceError)
	GetResourceList(
		ctx context.Context, resourceServerID string, parentID *string, limit, offset int,
	) (*ResourceList, *tidcommon.ServiceError)
	GetAllResourceList(
		ctx context.Context, resourceServerID string,
	) ([]providers.Resource, *tidcommon.ServiceError)
	GetDeclaredPermissions(ctx context.Context, resourceServerID string, roots []string) (
		[]string, *tidcommon.ServiceError)
	UpdateResource(
		ctx context.Context, resourceServerID, id string, res providers.Resource,
	) (*providers.Resource, *tidcommon.ServiceError)
	DeleteResource(ctx context.Context, resourceServerID, id string) *tidcommon.ServiceError

	// Action operations
	CreateAction(
		ctx context.Context, resourceServerID string, resourceID *string, action providers.Action,
	) (*providers.Action, *tidcommon.ServiceError)
	GetAction(
		ctx context.Context, resourceServerID string, resourceID *string, id string,
	) (*providers.Action, *tidcommon.ServiceError)
	GetActionList(
		ctx context.Context, resourceServerID string, resourceID *string, kind providers.ActionKind, limit, offset int,
	) (*ActionList, *tidcommon.ServiceError)
	UpdateAction(
		ctx context.Context, resourceServerID string, resourceID *string, id string, action providers.Action,
	) (*providers.Action, *tidcommon.ServiceError)
	DeleteAction(ctx context.Context, resourceServerID string, resourceID *string,
		id string) *tidcommon.ServiceError
	// ValidateDeleteAction reports whether the action may be deleted and returns the scope it retires.
	ValidateDeleteAction(ctx context.Context, resourceServerID string, resourceID *string,
		id string) (*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	// GetUnshareRevocationTarget returns the audience whose tokens an organization unit losing the resource server
	// loses with it.
	GetUnshareRevocationTarget(ctx context.Context, resourceServerID string) (
		*revocation.AccessRevocationTarget, *tidcommon.ServiceError)
	ValidatePermissions(
		ctx context.Context, resourceServerID string, permissions []string,
	) ([]string, *tidcommon.ServiceError)
	// IsResourceServerAvailableInOU reports whether the organization unit owns the resource server or a sharing
	// policy of it reaches the unit.
	IsResourceServerAvailableInOU(
		ctx context.Context, resourceServerID, ouID string,
	) (bool, *tidcommon.ServiceError)
	// ValidatePermissionsInOU validates permissions the organization unit uses: it refuses a resource server the
	// unit may not use, and otherwise returns the permissions the resource server does not define.
	ValidatePermissionsInOU(
		ctx context.Context, resourceServerID, ouID string, permissions []string,
	) ([]string, *tidcommon.ServiceError)

	// ResolveResourceServerOUHandle resolves ou_handle to an OU ID on the given resource server
	// in-place. Called by the declarative loader validator so that file-based resource servers
	// support ou_handle.
	ResolveResourceServerOUHandle(
		ctx context.Context, rs *providers.ResourceServer,
	) *tidcommon.ServiceError

	// Sharing policies decide which organization units a resource server is shared with.
	CreateSharingPolicy(ctx context.Context, resourceServerID string, req sharing.PolicyRequest) (
		sharing.Policy, *tidcommon.ServiceError)
	GetSharingPolicy(ctx context.Context, resourceServerID, policyID string) (
		sharing.Policy, *tidcommon.ServiceError)
	ListSharingPolicies(ctx context.Context, resourceServerID string, limit, offset int) (
		sharing.PolicyList, *tidcommon.ServiceError)
	UpdateSharingPolicy(ctx context.Context, resourceServerID, policyID string, req sharing.PolicyRequest) (
		sharing.Policy, *tidcommon.ServiceError)
	DeleteSharingPolicy(ctx context.Context, resourceServerID, policyID string) *tidcommon.ServiceError
	ResolveSharingOverlay(ctx context.Context, resourceServerID, ouID string) (
		sharing.ResolvedOverlay, *tidcommon.ServiceError)

	SetDependencyRegistry(r resourcedependency.Registry)
	GetResourceDependencies(
		ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error)
	CascadeDeleteDependencies(ctx context.Context, resourceType, id string) (int, error)
}

// resourceService is the default implementation of ResourceServiceInterface.
type resourceService struct {
	logger             log.Logger
	resourceStore      resourceStoreInterface
	ouService          oupkg.OrganizationUnitServiceInterface
	authZENPDPService  authZENPDPConnectionLookup
	defaultDelimiter   string
	transactioner      providers.Transactioner
	dependencyRegistry resourcedependency.Registry
	valueCapturer      declarativeresource.ValueCapturer
	// projectValidator is nil on a deployment that serves no projects.
	projectValidator projectOUValidator
	// keepsReferences is set on a control plane, which keeps a value reference where a value belongs.
	keepsReferences bool
	bus             eventbus.EventBusInterface
	authzService    sysauthz.SystemAuthorizationServiceInterface
	sharingService  sharing.SharingServiceInterface
	// systemFlows is nil where system flows are off.
	systemFlows systemFlowProvider
	// managed says which resource servers a control plane deployed, which stay read only here with their
	// resources and actions. Nil where nothing is deployed from one.
	managed managedresource.StoreInterface
	// serverConfig is nil until the service manager injects it with SetServerConfigProvider. While it is nil, a
	// resource server cannot be deleted, since the default resource server setting cannot be checked.
	serverConfig serverConfigProvider
}

// projectOUValidator checks the project of a resource scoped to a project, and that its organization unit exists.
type projectOUValidator interface {
	ValidateProjectOU(ctx context.Context, projectID, ouID string,
		resourceType security.ResourceType) *tidcommon.ServiceError
}

// systemFlowProvider runs a system flow to completion. The flow engine implements it.
type systemFlowProvider interface {
	ExecuteSystemFlow(ctx context.Context, sysCtx *flowcommon.SystemFlowContext) (*flowcommon.SystemFlowResult,
		*tidcommon.ServiceError)
}

// serverConfigProvider reads and updates the server configuration sections. The server config service implements it.
type serverConfigProvider interface {
	GetConfig(ctx context.Context, name serverconfig.ConfigName) (
		serverconfig.ServerConfigLayers, *tidcommon.ServiceError)
	UpdateConfig(ctx context.Context, name serverconfig.ConfigName,
		updater serverconfig.ConfigUpdater) *tidcommon.ServiceError
}

// authZENPDPConnectionLookup retrieves AuthZEN PDP connections for resource-server validation.
type authZENPDPConnectionLookup interface {
	GetAuthZENPDP(ctx context.Context, id string) (*authzenpdp.AuthZENPDPConnection, *tidcommon.ServiceError)
}

// SetDependencyRegistry injects the dependency registry. Called by servicemanager after the
// provider services are initialized to avoid a cyclic import.
func (rs *resourceService) SetDependencyRegistry(r resourcedependency.Registry) {
	rs.dependencyRegistry = r
}

// ensureNoBlockingDependencies refuses deletion when other resources depend on the target
// (behaviorOnDelete == restrict). Because deletion is destructive, it fails closed: if dependency
// data cannot be determined, the deletion is refused rather than allowed.
func (rs *resourceService) ensureNoBlockingDependencies(
	ctx context.Context, resourceType, id string,
) *tidcommon.ServiceError {
	if rs.dependencyRegistry == nil {
		rs.logger.Error(ctx, "Dependency registry not set; refusing to delete",
			log.String("resourceType", resourceType), log.String("id", id))
		return &tidcommon.InternalServerError
	}

	deps, err := rs.dependencyRegistry.GetDependencies(ctx, resourceType, id)
	if err != nil {
		rs.logger.Error(ctx, "Failed to evaluate dependencies",
			log.String("resourceType", resourceType), log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	// Fail closed: nil TotalResults means a provider failed to report, so usage is unknown.
	if deps == nil || deps.TotalResults == nil {
		rs.logger.Error(ctx, "Dependency data unavailable; refusing to delete",
			log.String("resourceType", resourceType), log.String("id", id))
		return &tidcommon.InternalServerError
	}

	if len(resourcedependency.BlockingUsages(deps)) == 0 {
		return nil
	}

	return &ErrorCannotDelete
}

// cascadeDeleteDependents removes the references that other resources (such as role permissions)
// hold on the deleted target. It is called inside the delete transaction, after the target row is
// gone, so that providers resolving references against this service no longer see the target and
// roll back with the delete when cleanup fails.
func (rs *resourceService) cascadeDeleteDependents(ctx context.Context, resourceType, id string) error {
	if rs.dependencyRegistry == nil {
		rs.logger.Error(ctx, "Dependency registry not set; cannot cascade-delete dependents",
			log.String("resourceType", resourceType), log.String("id", id))
		return errDependencyRegistryNotSet
	}

	if _, err := rs.dependencyRegistry.CascadeDelete(ctx, resourceType, id); err != nil {
		rs.logger.Error(ctx, "Failed to cascade-delete dependents",
			log.String("resourceType", resourceType), log.String("id", id), log.Error(err))
		return err
	}

	return nil
}

// GetResourceDependencies implements resourcedependency.Provider. A resource server is blocked from
// deletion while it still has resources or resource-server-level actions; a resource is blocked while
// it still has sub-resources or actions. These dependents live in the same store, so their existence
// is resolved directly and reported as a single restrict usage. A resource server is also reported with the
// default resource server setting when that names it. Other resource types have no dependencies here, except an
// organization unit, which is blocked from deletion while it owns resource servers.
func (rs *resourceService) GetResourceDependencies(
	ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error) {
	var hasDeps bool
	var err error
	switch resourceType {
	case resourcedependency.ResourceTypeOU:
		return rs.organizationUnitUsages(ctx, id)
	case resourcedependency.ResourceTypeResourceServer:
		hasDeps, err = rs.resourceStore.CheckResourceServerHasDependencies(ctx, id)
	case resourcedependency.ResourceTypeResource:
		hasDeps, err = rs.resourceStore.CheckResourceHasDependencies(ctx, id)
	default:
		return []resourcedependency.ResourceDependency{}, nil
	}
	if err != nil {
		return nil, err
	}

	deps := make([]resourcedependency.ResourceDependency, 0, 2)
	if hasDeps {
		deps = append(deps, resourcedependency.ResourceDependency{
			ResourceType:     resourcedependency.ResourceTypeResource,
			ID:               id,
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		})
	}
	if resourceType == resourcedependency.ResourceTypeResourceServer {
		defaultUsages, err := rs.defaultResourceServerUsages(ctx, id)
		if err != nil {
			return nil, err
		}
		deps = append(deps, defaultUsages...)
	}
	return deps, nil
}

// CascadeDeleteDependencies implements resourcedependency.CascadeDeleter. It clears the default resource server
// setting when it names the deleted resource server. It does not trust the cached setting to say whether it does:
// the update is conditional on what the database holds, so a node that has not yet seen another node's write still
// clears it. A setting that a declarative document sets is left alone, since runtime writes to it are refused: the
// document blocks the deletion when it names the resource server. It returns how many settings it cleared.
func (rs *resourceService) CascadeDeleteDependencies(ctx context.Context, resourceType, id string) (int, error) {
	if resourceType != resourcedependency.ResourceTypeResourceServer {
		return 0, nil
	}
	readOnly, _, err := rs.defaultResourceServerLayers(ctx)
	if err != nil {
		return 0, err
	}
	if readOnly.ResourceServerID != "" {
		return 0, nil
	}

	clearing := &clearDefaultResourceServer{resourceServerID: id}
	if svcErr := rs.serverConfig.UpdateConfig(ctx, serverconfig.ConfigNameDefaultResourceServer,
		clearing); svcErr != nil {
		// A server that keeps its configuration only in declarative documents has no writable setting to clear.
		if svcErr.Code == serverconfig.ErrorDeclarativeConfig.Code {
			return 0, nil
		}
		return 0, fmt.Errorf("failed to clear the default resource server: %s", svcErr.Error.DefaultValue)
	}
	if clearing.cleared {
		return 1, nil
	}
	return 0, nil
}

// organizationUnitUsages reports the resource servers an organization unit owns. The number scanned is bounded
// by MaxCompositeStoreRecords.
func (rs *resourceService) organizationUnitUsages(
	ctx context.Context, ouID string) ([]resourcedependency.ResourceDependency, error) {
	servers, err := rs.resourceStore.GetResourceServerListByOUID(ctx, ouID, serverconst.MaxCompositeStoreRecords, 0)
	if err != nil {
		return nil, err
	}
	deps := make([]resourcedependency.ResourceDependency, 0, len(servers))
	for _, server := range servers {
		deps = append(deps, resourcedependency.ResourceDependency{
			ResourceType:     resourcedependency.ResourceTypeResourceServer,
			ID:               server.ID,
			DisplayName:      server.Name,
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		})
	}
	return deps, nil
}

// defaultResourceServerUsages reports the default resource server setting as a dependent of the resource server it
// names. A setting that a declarative document sets cannot be cleared at runtime, so it blocks the deletion of the
// resource server it names; otherwise the writable setting is cleared with it (see CascadeDeleteDependencies).
func (rs *resourceService) defaultResourceServerUsages(
	ctx context.Context, id string) ([]resourcedependency.ResourceDependency, error) {
	readOnly, writable, err := rs.defaultResourceServerLayers(ctx)
	if err != nil {
		return nil, err
	}

	behavior := ""
	switch {
	case readOnly.ResourceServerID != "":
		if readOnly.ResourceServerID == id {
			behavior = resourcedependency.BehaviorRestrict
		}
	case writable.ResourceServerID == id:
		behavior = resourcedependency.BehaviorCascade
	}
	if behavior == "" {
		return nil, nil
	}
	return []resourcedependency.ResourceDependency{{
		ResourceType:     resourcedependency.ResourceTypeServerConfig,
		ID:               string(serverconfig.ConfigNameDefaultResourceServer),
		DisplayName:      string(serverconfig.ConfigNameDefaultResourceServer),
		BehaviorOnDelete: behavior,
	}}, nil
}

// defaultResourceServerLayers reads the read-only (declarative) and then the writable layer of the default
// resource server section.
func (rs *resourceService) defaultResourceServerLayers(
	ctx context.Context) (DefaultResourceServerConfig, DefaultResourceServerConfig, error) {
	if rs.serverConfig == nil {
		rs.logger.Error(ctx, "Server config provider not set; cannot read the default resource server")
		return DefaultResourceServerConfig{}, DefaultResourceServerConfig{}, errServerConfigProviderNotSet
	}
	section, svcErr := rs.serverConfig.GetConfig(ctx, serverconfig.ConfigNameDefaultResourceServer)
	if svcErr != nil {
		return DefaultResourceServerConfig{}, DefaultResourceServerConfig{},
			fmt.Errorf("failed to read the default resource server: %s", svcErr.Error.DefaultValue)
	}
	readOnly, _ := section.ReadOnly.(DefaultResourceServerConfig)
	writable, _ := section.Writable.(DefaultResourceServerConfig)
	return readOnly, writable, nil
}

// newResourceService creates a new instance of ResourceService.
func newResourceService(
	ouService oupkg.OrganizationUnitServiceInterface,
	resourceStore resourceStoreInterface,
	transactionerInstance providers.Transactioner,
	authZENPDPService authZENPDPConnectionLookup,
	valueCapturer declarativeresource.ValueCapturer,
	projectValidator projectOUValidator,
	bus eventbus.EventBusInterface,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	sharingService sharing.SharingServiceInterface,
	options ...Option,
) (*resourceService, error) {
	// Load default delimiter from config
	defaultDelimiter := getDefaultDelimiter()
	if err := validateDelimiter(defaultDelimiter); err != nil {
		return nil, fmt.Errorf("configured permission delimiter is invalid")
	}

	service := &resourceService{
		logger:            *log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)),
		resourceStore:     resourceStore,
		ouService:         ouService,
		authZENPDPService: authZENPDPService,
		defaultDelimiter:  defaultDelimiter,
		transactioner:     transactionerInstance,
		valueCapturer:     valueCapturer,
		projectValidator:  projectValidator,
		bus:               bus,
		authzService:      authzService,
		sharingService:    sharingService,
	}
	for _, option := range options {
		option(service)
	}
	return service, nil
}

// refuseManaged refuses a change to a resource server a control plane deployed, or to its resources or
// actions, unless the change is the managed import's: only a deploy from the control plane changes them.
func (rs *resourceService) refuseManaged(ctx context.Context, resourceServerID string) *tidcommon.ServiceError {
	managed, err := managedresource.IsReadOnly(ctx, rs.managed, resourceServerID,
		managedresource.TypeResourceServer)
	if err != nil {
		rs.logger.Error(ctx, "Failed to read whether a control plane deployed the resource server",
			log.String("resourceServerID", resourceServerID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if managed {
		return ErrorManagedResourceServer.WithParams(map[string]string{"id": resourceServerID})
	}
	return nil
}

// withManaged reports a resource server a control plane deployed as read only. A failed read of that is
// logged and taken as not: every write to such a server is refused whatever the read says.
func (rs *resourceService) withManaged(ctx context.Context, resourceServer *providers.ResourceServer) (
	*providers.ResourceServer, *tidcommon.ServiceError) {
	deployed, err := managedresource.IsDeployed(ctx, rs.managed, resourceServer.ID,
		managedresource.TypeResourceServer)
	if err != nil {
		rs.logger.Error(ctx, "Failed to read whether a control plane deployed the resource server",
			log.String("resourceServerID", resourceServer.ID), log.Error(err))
	}
	if deployed {
		resourceServer.IsReadOnly = true
	}
	return resourceServer, nil
}

// markManaged reports the listed resource servers a control plane deployed as read only.
func (rs *resourceService) markManaged(ctx context.Context, resourceServers []providers.ResourceServer) {
	if err := managedresource.MarkDeployed(ctx, rs.managed, resourceServers,
		func(r *providers.ResourceServer) string { return r.ID },
		func(r *providers.ResourceServer) { r.IsReadOnly = true },
		managedresource.TypeResourceServer); err != nil {
		// Every write to such a server is refused whatever the list says, so it is served without the flag.
		rs.logger.Error(ctx, "Failed to read which resource servers a control plane deployed", log.Error(err))
	}
}

// Resource Server Methods

// CreateResourceServer creates a new resource server.
func (rs *resourceService) CreateResourceServer(
	ctx context.Context,
	resourceServer providers.ResourceServer,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	created, svcErr := rs.createResourceServer(ctx, resourceServer)
	var id string
	if svcErr == nil {
		id = created.ID
	}
	rs.publishEvent(ctx, audit.EventResourceServerCreate, audit.TargetTypeResourceServer, audit.ActionCreate, id,
		svcErr)
	return created, svcErr
}

// createResourceServer creates a new resource server without publishing its audit event.
func (rs *resourceService) createResourceServer(
	ctx context.Context,
	resourceServer providers.ResourceServer,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	rs.logger.Debug(ctx, "Creating resource server", log.String("name", resourceServer.Name))

	if resourceServer.AuthorizationEngine.Type == "" {
		resourceServer.AuthorizationEngine.Type = providers.AuthorizationEngineTypeRBAC
	}
	if svcErr := rs.validateAuthorizationEngine(ctx, &resourceServer.AuthorizationEngine); svcErr != nil {
		return nil, svcErr
	}
	if err := rs.validateResourceServerCreate(resourceServer); err != nil {
		return nil, err
	}
	// A resource server that names no organization unit goes to the system organization unit.
	if resourceServer.OUID == "" {
		systemOUID, svcErr := rs.ouService.GetSystemOUID(ctx)
		if svcErr != nil {
			return nil, svcErr
		}
		resourceServer.OUID = systemOUID
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionCreateResourceServer,
		resourceServer.OUID); svcErr != nil {
		return nil, svcErr
	}
	// A project checks that the resource server's organization unit exists.
	if resourceServer.ProjectID != "" {
		if svcErr := rs.validateProjectOU(ctx, resourceServer.ProjectID, resourceServer.OUID); svcErr != nil {
			return nil, svcErr
		}
	}

	// Validate organization unit exists
	_, svcErr := rs.ouService.GetOrganizationUnit(ctx, resourceServer.OUID)
	if svcErr != nil {
		if svcErr.Code == oupkg.ErrorOrganizationUnitNotFound.Code {
			rs.logger.Debug(ctx, "Organization unit not found", log.String("ouID", resourceServer.OUID))
			return nil, &ErrorOrganizationUnitNotFound
		}
		rs.logger.Error(ctx, "Failed to validate organization unit",
			log.String("error", svcErr.Error.DefaultValue))
		return nil, &tidcommon.InternalServerError
	}

	// Check name uniqueness
	nameExists, err := rs.resourceStore.CheckResourceServerNameExists(ctx, resourceServer.Name)
	if err != nil {
		rs.logger.Error(ctx, "Failed to check resource server name", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if nameExists {
		rs.logger.Debug(ctx, "Resource server name already exists", log.String("name", resourceServer.Name))
		return nil, &ErrorNameConflict
	}

	// Check identifier uniqueness
	identifierExists, err := rs.resourceStore.CheckResourceServerIdentifierExists(ctx, resourceServer.Identifier)
	if err != nil {
		rs.logger.Error(ctx, "Failed to check resource server identifier", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if identifierExists {
		rs.logger.Debug(ctx, "Resource server identifier already exists",
			log.String("identifier", resourceServer.Identifier))
		return nil, &ErrorIdentifierConflict
	}

	if resourceServer.Type == "" {
		resourceServer.Type = providers.ResourceServerTypeCustom
	}

	// Set default delimiter if not provided
	if resourceServer.Delimiter == "" {
		resourceServer.Delimiter = rs.defaultDelimiter
	}

	id := resourceServer.ID
	if id == "" {
		var err error
		id, err = utils.GenerateUUIDv7()
		if err != nil {
			rs.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
	} else {
		_, svcErr := rs.getResourceServer(ctx, id)
		if svcErr != nil && svcErr.Code != ErrorResourceServerNotFound.Code {
			return nil, svcErr
		}
		if svcErr == nil {
			rs.logger.Debug(ctx, "Resource server ID already exists", log.String("id", id))
			return nil, &ErrorResourceServerIDConflict
		}
	}

	// Use transaction for write operation
	var createdRS *providers.ResourceServer
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.CreateResourceServer(txCtx, id, resourceServer); err != nil {
			rs.logger.Error(ctx, "Failed to create resource server", log.Error(err))
			return err
		}

		createdRS = &providers.ResourceServer{
			ID:                      id,
			Name:                    resourceServer.Name,
			Description:             resourceServer.Description,
			Identifier:              resourceServer.Identifier,
			Type:                    resourceServer.Type,
			OUID:                    resourceServer.OUID,
			ProjectID:               resourceServer.ProjectID,
			Delimiter:               resourceServer.Delimiter,
			HierarchicalPermissions: resourceServer.HierarchicalPermissions,
			AuthorizationEngine:     resourceServer.AuthorizationEngine,
		}
		return nil
	}); err != nil {
		return nil, &tidcommon.InternalServerError
	}

	rs.logger.Debug(ctx, "Successfully created resource server", log.String("id", id))
	rs.captureValues(ctx, createdRS)
	return createdRS, nil
}

// GetResourceServer retrieves a resource server by ID.
func (rs *resourceService) GetResourceServer(
	ctx context.Context, id string,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	resourceServer, svcErr := rs.getResourceServer(ctx, id)
	if svcErr != nil {
		return nil, svcErr
	}
	ouID, svcErr := rs.readableInOU(ctx, resourceServer)
	if svcErr != nil {
		return nil, svcErr
	}
	if ouID != "" {
		markSharedInOU(resourceServer, ouID)
		return resourceServer, nil
	}
	// Read in its owning organization unit, as a shared resource server is read in the one it is shared with.
	resourceServer.IsOwnedByOU = new(true)
	return resourceServer, nil
}

// readableInOU checks the caller may read the resource server. A caller confined to an organization unit the
// resource server is shared with reads it there: the unit is returned, and is empty for a read in the owner's unit.
func (rs *resourceService) readableInOU(
	ctx context.Context, resourceServer *providers.ResourceServer,
) (string, *tidcommon.ServiceError) {
	refusal := rs.checkResourceServerAccess(ctx, security.ActionReadResourceServer, resourceServer.OUID)
	if refusal == nil {
		return "", nil
	}
	ouID, svcErr := sharing.SharedIntoCallerOU(ctx, rs.authzService, rs.sharingService, &rs.logger,
		ResourceServerSharingType, resourceServer.ID, resourceServer.OUID, refusal)
	if svcErr != nil {
		return "", svcErr
	}
	if ouID == "" {
		return "", refusal
	}
	// A shared resource server is read in the caller's unit only by a caller who may read resource servers there.
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionReadResourceServer, ouID); svcErr != nil {
		return "", svcErr
	}
	return ouID, nil
}

// markSharedInOU shows a resource server as an organization unit it is shared with sees it: under that unit, and
// read only there.
func markSharedInOU(resourceServer *providers.ResourceServer, ouID string) {
	resourceServer.OUID = ouID
	resourceServer.IsReadOnly = true
	resourceServer.IsOwnedByOU = new(false)
}

// getResourceServer retrieves a resource server by its id without checking the caller.
func (rs *resourceService) getResourceServer(
	ctx context.Context, id string,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	if id == "" {
		return nil, &ErrorMissingID
	}

	resourceServer, err := rs.resourceStore.GetResourceServer(ctx, id)
	if err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			rs.logger.Debug(ctx, "Resource server not found", log.String("id", id))
			return nil, &ErrorResourceServerNotFound
		}
		rs.logger.Error(ctx, "Failed to get resource server", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return rs.withManaged(ctx, &resourceServer)
}

// GetResourceServerByIdentifier retrieves a resource server by its identifier.
func (rs *resourceService) GetResourceServerByIdentifier(
	ctx context.Context, identifier string,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	if identifier == "" {
		return nil, &ErrorResourceServerNotFound
	}

	resourceServer, err := rs.resourceStore.GetResourceServerByIdentifier(ctx, identifier)
	if err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			rs.logger.Debug(ctx, "Resource server not found for identifier",
				log.String("identifier", identifier))
			return nil, &ErrorResourceServerNotFound
		}
		rs.logger.Error(ctx, "Failed to get resource server by identifier", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return rs.withManaged(ctx, &resourceServer)
}

// GetResourceServerList retrieves a paginated list of resource servers.
func (rs *resourceService) GetResourceServerList(
	ctx context.Context, limit, offset int,
) (*ResourceServerList, *tidcommon.ServiceError) {
	return rs.listResourceServers(ctx, limit, offset, false, "")
}

// GetOrganizationResourceServerList retrieves the organization-view paginated list of resource servers. On a
// deployment that serves projects, it leaves out the resource servers of a project unless includeAll is set.
func (rs *resourceService) GetOrganizationResourceServerList(
	ctx context.Context, limit, offset int, includeAll bool,
) (*ResourceServerList, *tidcommon.ServiceError) {
	return rs.listResourceServers(ctx, limit, offset, !includeAll && rs.projectValidator != nil,
		utils.IncludeAllQueryParam(includeAll))
}

// listResourceServers retrieves a paginated list of resource servers, leaving out the resource servers of a
// project from the organization-wide listing when excludeProjects is set. extraQuery is appended to the
// pagination links.
func (rs *resourceService) listResourceServers(
	ctx context.Context, limit, offset int, excludeProjects bool, extraQuery string,
) (*ResourceServerList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}
	ouID, visible, svcErr := sysauthz.ResolveListOU(ctx, rs.authzService, &rs.logger,
		security.ActionListResourceServers, "")
	if svcErr != nil {
		return nil, svcErr
	}
	if !visible {
		return emptyResourceServerList(limit, offset, ""), nil
	}
	// A caller confined to an organization unit lists what that unit sees: the resource servers it owns, then the
	// ones shared with it.
	if ouID != "" {
		return rs.listResourceServersInOU(ctx, ouID, limit, offset, "")
	}

	countFn, listFn := rs.resourceStore.GetResourceServerListCount, rs.resourceStore.GetResourceServerList
	if excludeProjects {
		countFn = rs.resourceStore.GetResourceServerListCountOutsideProjects
		listFn = rs.resourceStore.GetResourceServerListOutsideProjects
	}

	totalCount, err := countFn(ctx)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to get resource server count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	resourceServers, err := listFn(ctx, limit, offset)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to list resource servers", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	rs.markManaged(ctx, resourceServers)
	response := &ResourceServerList{
		TotalResults:    totalCount,
		ResourceServers: resourceServers,
		StartIndex:      offset + 1,
		Count:           len(resourceServers),
		Links:           utils.BuildPaginationLinks("/resource-servers", limit, offset, totalCount, extraQuery),
	}

	return response, nil
}

// ouResourceServerListError answers a failure to list the resource servers of an organization unit.
func (rs *resourceService) ouResourceServerListError(ctx context.Context, ouID string,
	err error) *tidcommon.ServiceError {
	if errors.Is(err, errResultLimitExceededInCompositeMode) {
		return &ErrResultLimitExceededInCompositeMode
	}
	rs.logger.Error(ctx, "Failed to list resource servers in organization unit",
		log.String("ouID", ouID), log.Error(err))
	return &tidcommon.InternalServerError
}

// GetResourceServerListByOUID retrieves a paginated list of the resource servers an organization unit owns, followed
// by the ones shared with it.
func (rs *resourceService) GetResourceServerListByOUID(
	ctx context.Context, ouID string, limit, offset int,
) (*ResourceServerList, *tidcommon.ServiceError) {
	if ouID == "" {
		return nil, &ErrorInvalidRequestFormat
	}
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}
	_, visible, svcErr := sysauthz.ResolveListOU(ctx, rs.authzService, &rs.logger, security.ActionListResourceServers,
		ouID)
	if svcErr != nil {
		return nil, svcErr
	}
	if !visible {
		return emptyResourceServerList(limit, offset,
			utils.FilterQueryParam(map[string]any{filter.AttributeOUID: ouID})), nil
	}
	return rs.listResourceServersInOU(ctx, ouID, limit, offset,
		utils.FilterQueryParam(map[string]any{filter.AttributeOUID: ouID}))
}

// listResourceServersInOU lists the resource servers an organization unit owns, followed by the ones shared with it,
// for a caller already allowed to list them. A shared resource server is listed under the unit it is shared with,
// and is read only there.
func (rs *resourceService) listResourceServersInOU(
	ctx context.Context, ouID string, limit, offset int, linkFilter string,
) (*ResourceServerList, *tidcommon.ServiceError) {
	ownedCount, err := rs.resourceStore.GetResourceServerListCountByOUID(ctx, ouID)
	if err != nil {
		return nil, rs.ouResourceServerListError(ctx, ouID, err)
	}
	sharedIDs, svcErr := rs.sharingService.ListVisibleResourceIDs(ctx, ResourceServerSharingType, ouID)
	if svcErr != nil {
		// An organization unit that does not exist has nothing shared with it.
		if svcErr.Code != oupkg.ErrorOrganizationUnitNotFound.Code {
			return nil, translateSharingError(svcErr)
		}
		sharedIDs = nil
	}

	owned, shared, err := utils.PaginateOwnedThenShared(
		ownedCount,
		func(limit, offset int) ([]providers.ResourceServer, error) {
			return rs.resourceStore.GetResourceServerListByOUID(ctx, ouID, limit, offset)
		},
		sharedIDs,
		func(ids []string) ([]providers.ResourceServer, error) { return rs.loadResourceServers(ctx, ids) },
		func(server providers.ResourceServer) string { return server.ID },
		limit, offset,
	)
	if err != nil {
		return nil, rs.ouResourceServerListError(ctx, ouID, err)
	}

	rs.markManaged(ctx, owned)
	for i := range owned {
		owned[i].IsOwnedByOU = new(true)
	}
	for i := range shared {
		markSharedInOU(&shared[i], ouID)
	}
	resourceServers := slices.Concat(owned, shared)
	totalCount := ownedCount + len(sharedIDs)
	return &ResourceServerList{
		TotalResults:    totalCount,
		ResourceServers: resourceServers,
		StartIndex:      offset + 1,
		Count:           len(resourceServers),
		Links:           utils.BuildPaginationLinks("/resource-servers", limit, offset, totalCount, linkFilter),
	}, nil
}

// loadResourceServers reads resource servers by ID in one read, in the order of the IDs, leaving out one that no
// longer exists.
func (rs *resourceService) loadResourceServers(
	ctx context.Context, ids []string,
) ([]providers.ResourceServer, error) {
	found, err := rs.resourceStore.GetResourceServersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]providers.ResourceServer, len(found))
	for _, server := range found {
		byID[server.ID] = server
	}
	servers := make([]providers.ResourceServer, 0, len(ids))
	for _, id := range ids {
		if server, ok := byID[id]; ok {
			servers = append(servers, server)
		}
	}
	return servers, nil
}

// GetResourceServerListByProject retrieves a paginated list of the resource servers of a project, narrowed
// to the ones an organization unit owns when ouID is set. A project that does not exist has none.
func (rs *resourceService) GetResourceServerListByProject(
	ctx context.Context, projectID, ouID string, limit, offset int,
) (*ResourceServerList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	extraQuery := "&" + projectIDQueryParam + "=" + url.QueryEscape(projectID)
	if ouID != "" {
		extraQuery += utils.FilterQueryParam(map[string]any{filter.AttributeOUID: ouID})
	}
	ouID, visible, svcErr := sysauthz.ResolveListOU(ctx, rs.authzService, &rs.logger,
		security.ActionListResourceServers, ouID)
	if svcErr != nil {
		return nil, svcErr
	}
	if projectID == "" || !visible {
		return &ResourceServerList{
			ResourceServers: []providers.ResourceServer{},
			StartIndex:      offset + 1,
			Links:           utils.BuildPaginationLinks("/resource-servers", limit, offset, 0, extraQuery),
		}, nil
	}

	totalCount, err := rs.resourceStore.GetResourceServerListCountByProject(ctx, projectID, ouID)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to get resource server count in project",
			log.String("projectID", projectID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	resourceServers, err := rs.resourceStore.GetResourceServerListByProject(ctx, projectID, ouID, limit, offset)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to list resource servers in project",
			log.String("projectID", projectID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	rs.markManaged(ctx, resourceServers)
	return &ResourceServerList{
		TotalResults:    totalCount,
		ResourceServers: resourceServers,
		StartIndex:      offset + 1,
		Count:           len(resourceServers),
		Links:           utils.BuildPaginationLinks("/resource-servers", limit, offset, totalCount, extraQuery),
	}, nil
}

// ProjectHasResourceServers reports whether any resource server, runtime or declared, belongs to the project.
// A project with more resource servers than the composite store can count has resource servers.
func (rs *resourceService) ProjectHasResourceServers(ctx context.Context, projectID string) (bool,
	*tidcommon.ServiceError) {
	count, err := rs.resourceStore.GetResourceServerListCountByProject(ctx, projectID, "")
	if errors.Is(err, errResultLimitExceededInCompositeMode) {
		return true, nil
	}
	if err != nil {
		rs.logger.Error(ctx, "Failed to count the resource servers of a project",
			log.String("projectID", projectID), log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return count > 0, nil
}

// validateProjectOU checks a resource server's project and that its organization unit exists, which may be any
// organization unit. It returns ErrorInvalidProject when no such project exists, and ErrorOUNotInProject when the
// organization unit does not exist.
// A project that does not manage the type returns the project service's error as it is.
//
// A deployment that serves no projects, such as a Data Plane, cannot check the project. It keeps the
// project ID and organization unit as given so that imported configuration retains them.
func (rs *resourceService) validateProjectOU(ctx context.Context, projectID, ouID string) *tidcommon.ServiceError {
	if rs.projectValidator == nil {
		return nil
	}
	svcErr := rs.projectValidator.ValidateProjectOU(ctx, projectID, ouID, security.ResourceTypeResourceServer)
	switch {
	case svcErr == nil:
		return nil
	case svcErr.Code == projectscope.ProjectNotFoundErrorCode:
		return &ErrorInvalidProject
	case svcErr.Code == projectscope.OUNotInProjectErrorCode:
		return &ErrorOUNotInProject
	case svcErr.Code == projectscope.TypeNotManagedErrorCode:
		return svcErr
	default:
		return &tidcommon.InternalServerError
	}
}

// UpdateResourceServer updates a resource server.
func (rs *resourceService) UpdateResourceServer(
	ctx context.Context,
	id string, resourceServer providers.ResourceServer,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	updated, svcErr := rs.updateResourceServer(ctx, id, resourceServer)
	rs.publishEvent(ctx, audit.EventResourceServerUpdate, audit.TargetTypeResourceServer, audit.ActionUpdate, id,
		svcErr)
	return updated, svcErr
}

// refuseImmutable refuses a change to a resource server deployed by a control plane, or declared in a file.
func (rs *resourceService) refuseImmutable(ctx context.Context, id string) *tidcommon.ServiceError {
	if svcErr := rs.refuseManaged(ctx, id); svcErr != nil {
		return svcErr
	}
	if rs.IsResourceServerDeclarative(id) {
		rs.logger.Debug(ctx, "Cannot modify declarative resource server", log.String("id", id))
		return ErrorImmutableResourceServer.WithParams(map[string]string{"id": id})
	}
	return nil
}

// updateResourceServer updates a resource server without publishing its audit event.
func (rs *resourceService) updateResourceServer(
	ctx context.Context,
	id string, resourceServer providers.ResourceServer,
) (*providers.ResourceServer, *tidcommon.ServiceError) {
	if id == "" {
		return nil, &ErrorMissingID
	}

	if err := rs.validateResourceServerUpdate(resourceServer); err != nil {
		return nil, err
	}

	existingResServer, err := rs.resourceStore.GetResourceServer(ctx, id)
	if err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			rs.logger.Debug(ctx, "Resource server not found", log.String("id", id))
			return nil, &ErrorResourceServerNotFound
		}
		rs.logger.Error(ctx, "Failed to check resource server existence", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer,
		existingResServer.OUID); svcErr != nil {
		return nil, svcErr
	}

	if svcErr := rs.refuseImmutable(ctx, id); svcErr != nil {
		return nil, svcErr
	}

	// An update that names no organization unit keeps the resource server in its own, and one that names no
	// project keeps it in its project.
	if svcErr := rs.resolveUpdateOU(ctx, existingResServer.OUID, &resourceServer); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.resolveUpdateProject(ctx, &existingResServer, &resourceServer); svcErr != nil {
		return nil, svcErr
	}

	// Delimiter is always preserved from the existing record
	resourceServer.Delimiter = existingResServer.Delimiter
	resourceServer.HierarchicalPermissions = existingResServer.HierarchicalPermissions

	// Type is immutable and always preserved from the existing record
	resourceServer.Type = existingResServer.Type

	if resourceServer.AuthorizationEngine.Type == "" {
		resourceServer.AuthorizationEngine = existingResServer.AuthorizationEngine
	}
	if resourceServer.AuthorizationEngine.Type == "" {
		resourceServer.AuthorizationEngine.Type = providers.AuthorizationEngineTypeRBAC
	}
	if svcErr := rs.validateAuthorizationEngine(ctx, &resourceServer.AuthorizationEngine); svcErr != nil {
		return nil, svcErr
	}

	// Identifier: preserve existing if not provided; check uniqueness if changed
	if resourceServer.Identifier == "" {
		resourceServer.Identifier = existingResServer.Identifier
	} else if resourceServer.Identifier != existingResServer.Identifier {
		if hasInvalidMCPIdentifier(resourceServer.Type, resourceServer.Identifier, rs.keepsReferences) {
			return nil, &ErrorInvalidMCPIdentifier
		}
		var identifierExists bool
		var err error
		// An equivalent spelling of the current identifier only conflicts with a server that has it exactly.
		if normalizeResourceIdentifier(resourceServer.Identifier) ==
			normalizeResourceIdentifier(existingResServer.Identifier) {
			_, err = rs.resourceStore.GetResourceServerByIdentifier(ctx, resourceServer.Identifier)
			identifierExists = err == nil
			if errors.Is(err, errResourceServerNotFound) {
				err = nil
			}
		} else {
			identifierExists, err = rs.resourceStore.CheckResourceServerIdentifierExists(
				ctx, resourceServer.Identifier)
		}
		if err != nil {
			rs.logger.Error(ctx, "Failed to check resource server identifier", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if identifierExists {
			rs.logger.Debug(ctx, "Resource server identifier already exists",
				log.String("identifier", resourceServer.Identifier))
			return nil, &ErrorIdentifierConflict
		}
	}

	// Validate organization unit
	_, svcErr := rs.ouService.GetOrganizationUnit(ctx, resourceServer.OUID)
	if svcErr != nil {
		if svcErr.Code == oupkg.ErrorOrganizationUnitNotFound.Code {
			return nil, &ErrorOrganizationUnitNotFound
		}
		return nil, &tidcommon.InternalServerError
	}

	// Check name uniqueness, if changed
	if existingResServer.Name != resourceServer.Name {
		nameExists, err := rs.resourceStore.CheckResourceServerNameExists(ctx, resourceServer.Name)
		if err != nil {
			rs.logger.Error(ctx, "Failed to check resource server name", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if nameExists {
			return nil, &ErrorNameConflict
		}
	}

	if svcErr := rs.requireResourceServerMovable(ctx, id, &existingResServer, &resourceServer); svcErr != nil {
		return nil, svcErr
	}

	var updatedRS *providers.ResourceServer
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.UpdateResourceServer(txCtx, id, resourceServer); err != nil {
			rs.logger.Error(ctx, "Failed to update resource server", log.Error(err))
			return err
		}

		updatedRS = &providers.ResourceServer{
			ID:                      id,
			Name:                    resourceServer.Name,
			Description:             resourceServer.Description,
			Identifier:              resourceServer.Identifier,
			Type:                    resourceServer.Type,
			OUID:                    resourceServer.OUID,
			ProjectID:               resourceServer.ProjectID,
			Delimiter:               resourceServer.Delimiter,
			HierarchicalPermissions: resourceServer.HierarchicalPermissions,
			AuthorizationEngine:     resourceServer.AuthorizationEngine,
		}
		return nil
	}); err != nil {
		return nil, &tidcommon.InternalServerError
	}

	rs.captureValues(ctx, updatedRS)
	return updatedRS, nil
}

// DeleteResourceServer deletes a resource server.
func (rs *resourceService) DeleteResourceServer(ctx context.Context, id string) *tidcommon.ServiceError {
	svcErr := rs.deleteResourceServer(ctx, id)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errResourceServerNotFoundNoop {
		return nil
	}
	rs.publishEvent(ctx, audit.EventResourceServerDelete, audit.TargetTypeResourceServer, audit.ActionDelete, id,
		svcErr)
	return svcErr
}

// deleteResourceServer deletes a resource server without publishing its audit event.
func (rs *resourceService) deleteResourceServer(ctx context.Context, id string) *tidcommon.ServiceError {
	if id == "" {
		return &ErrorMissingID
	}

	// Check if resource server is declarative (immutable)
	if rs.IsResourceServerDeclarative(id) {
		rs.logger.Debug(ctx, "Cannot delete declarative resource server", log.String("id", id))
		return ErrorImmutableResourceServer.WithParams(map[string]string{"id": id})
	}

	existing, err := rs.resourceStore.GetResourceServer(ctx, id)
	if err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			return errResourceServerNotFoundNoop // Idempotent delete
		}
		rs.logger.Error(ctx, "Failed to check resource server existence", log.Error(err))
		return &tidcommon.InternalServerError
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionDeleteResourceServer,
		existing.OUID); svcErr != nil {
		return svcErr
	}
	if svcErr := rs.refuseManaged(ctx, id); svcErr != nil {
		return svcErr
	}

	// Refuse deletion when resources or actions still depend on this resource server. Dependencies
	// are aggregated through the dependency registry.
	if svcErr := rs.ensureNoBlockingDependencies(
		ctx, resourcedependency.ResourceTypeResourceServer, id); svcErr != nil {
		return svcErr
	}

	// Use transaction for write operation
	var sharingErr *tidcommon.ServiceError
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.DeleteResourceServer(txCtx, id); err != nil {
			rs.logger.Error(ctx, "Failed to delete resource server", log.Error(err))
			return err
		}
		// The sharing policies recorded against the resource server go with it, so one later created with
		// the same id does not come back already shared.
		if svcErr := rs.sharingService.DeletePoliciesForResource(
			txCtx, ResourceServerSharingType, id); svcErr != nil {
			sharingErr = svcErr
			return errSharingPolicyRemovalRefused
		}
		return rs.cascadeDeleteDependents(txCtx, resourcedependency.ResourceTypeResourceServer, id)
	}); err != nil {
		if sharingErr != nil {
			return translateSharingError(sharingErr)
		}
		return &tidcommon.InternalServerError
	}

	return nil
}

// IsResourceServerDeclarative checks if a resource server is declarative (immutable).
func (rs *resourceService) IsResourceServerDeclarative(id string) bool {
	return rs.resourceStore.IsResourceServerDeclarative(id)
}

// Resource operations

// CreateResource creates a new resource under a resource server.
func (rs *resourceService) CreateResource(
	ctx context.Context,
	resourceServerID string, resource providers.Resource,
) (*providers.Resource, *tidcommon.ServiceError) {
	created, svcErr := rs.createResource(ctx, resourceServerID, resource)
	var id string
	if svcErr == nil {
		id = created.ID
	}
	rs.publishEvent(ctx, audit.EventResourceServerResourceCreate, audit.TargetTypeResource, audit.ActionCreate, id,
		svcErr)
	return created, svcErr
}

// createResource creates a new resource under a resource server without publishing its audit event.
func (rs *resourceService) createResource(
	ctx context.Context,
	resourceServerID string, resource providers.Resource,
) (*providers.Resource, *tidcommon.ServiceError) {
	// Validate resource server exists
	resourceServer, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID,
		security.ActionUpdateResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return nil, svcErr
	}

	if err := rs.validateResourceCreate(resource, resourceServer.Delimiter); err != nil {
		return nil, err
	}

	// Validate parent if specified
	var parentResource *providers.Resource
	if resource.Parent != nil {
		res, err := rs.resourceStore.GetResource(ctx, *resource.Parent, resourceServerID)
		if err != nil {
			if errors.Is(err, errResourceNotFound) {
				return nil, &ErrorParentResourceNotFound
			}
			rs.logger.Error(ctx, "Failed to check parent resource", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		parentResource = &res
	}

	// Check handle uniqueness under parent
	handleExists, err := rs.resourceStore.CheckResourceHandleExists(
		ctx, resourceServerID, resource.Handle, resource.Parent,
	)
	if err != nil {
		rs.logger.Error(ctx, "Failed to check resource handle", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if handleExists {
		return nil, &ErrorHandleConflict
	}

	// For MCP resource servers, a resource (group) and an action (tool/resource) in the same parent
	// context must not share a handle, since they would derive an identical permission string.
	if resourceServer.Type == providers.ResourceServerTypeMCP {
		actionHandleExists, err := rs.resourceStore.CheckActionHandleExists(
			ctx, resourceServerID, resource.Parent, resource.Handle,
		)
		if err != nil {
			rs.logger.Error(ctx, "Failed to check action handle", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if actionHandleExists {
			return nil, &ErrorHandleConflict
		}
	}

	// Derive permission string based on hierarchy
	resource.Permission = derivePermission(resourceServer, parentResource, resource.Handle)

	id, err := utils.GenerateUUIDv7()
	if err != nil {
		rs.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Use transaction for write operation
	var createdResource *providers.Resource
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.CreateResource(
			txCtx, id, resourceServerID, resource.Parent, resource,
		); err != nil {
			rs.logger.Error(ctx, "Failed to create resource", log.Error(err))
			return err
		}

		createdResource = &providers.Resource{
			ID:          id,
			Name:        resource.Name,
			Handle:      resource.Handle,
			Description: resource.Description,
			Parent:      resource.Parent,
			Permission:  resource.Permission,
		}
		return nil
	}); err != nil {
		return nil, &tidcommon.InternalServerError
	}

	return createdResource, nil
}

// GetResource retrieves a resource by ID.
func (rs *resourceService) GetResource(
	ctx context.Context, resourceServerID, id string,
) (*providers.Resource, *tidcommon.ServiceError) {
	if id == "" || resourceServerID == "" {
		return nil, &ErrorMissingID
	}

	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionReadResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}

	resource, err := rs.resourceStore.GetResource(ctx, id, resourceServerID)
	if err != nil {
		if errors.Is(err, errResourceNotFound) {
			return nil, &ErrorResourceNotFound
		}
		rs.logger.Error(ctx, "Failed to get resource", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return &resource, nil
}

// GetResourceList retrieves a paginated list of resources.
func (rs *resourceService) GetResourceList(
	ctx context.Context,
	resourceServerID string, parentID *string, limit, offset int,
) (*ResourceList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}
	if resourceServerID == "" {
		return nil, &ErrorMissingID
	}
	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionReadResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}

	var totalCount int
	var resources []providers.Resource

	// Resolve parent if specified
	if parentID != nil {
		// ParentID specified - validate it exists
		_, svcErr := rs.validateAndGetResourceByID(ctx, *parentID, resourceServerID)
		if svcErr != nil {
			return nil, svcErr
		}
	}

	totalCount, err := rs.resourceStore.GetResourceListCountByParent(ctx, resourceServerID, parentID)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to get top-level resource count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	resources, err = rs.resourceStore.GetResourceListByParent(ctx, resourceServerID, parentID, limit, offset)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to list resources", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	baseURL := fmt.Sprintf("/resource-servers/%s/resources", resourceServerID)
	response := &ResourceList{
		TotalResults: totalCount,
		Resources:    resources,
		StartIndex:   offset + 1,
		Count:        len(resources),
		Links:        utils.BuildPaginationLinks(baseURL, limit, offset, totalCount, ""),
	}

	return response, nil
}

// GetAllResourceList retrieves all resources for a resource server without pagination.
func (rs *resourceService) GetAllResourceList(
	ctx context.Context, resourceServerID string,
) ([]providers.Resource, *tidcommon.ServiceError) {
	if resourceServerID == "" {
		return nil, &ErrorMissingID
	}
	if _, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID,
		security.ActionReadResourceServer); svcErr != nil {
		return nil, svcErr
	}

	totalCount, err := rs.resourceStore.GetResourceListCount(ctx, resourceServerID)
	if err != nil {
		rs.logger.Error(ctx, "Failed to get resource count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if totalCount == 0 {
		return []providers.Resource{}, nil
	}

	resources, err := rs.resourceStore.GetResourceList(ctx, resourceServerID, totalCount, 0)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to list all resources", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return resources, nil
}

// UpdateResource updates a resource.
func (rs *resourceService) UpdateResource(
	ctx context.Context,
	resourceServerID, id string, resource providers.Resource,
) (*providers.Resource, *tidcommon.ServiceError) {
	updated, svcErr := rs.updateResource(ctx, resourceServerID, id, resource)
	rs.publishEvent(ctx, audit.EventResourceServerResourceUpdate, audit.TargetTypeResource, audit.ActionUpdate, id,
		svcErr)
	return updated, svcErr
}

// updateResource updates a resource without publishing its audit event.
func (rs *resourceService) updateResource(
	ctx context.Context,
	resourceServerID, id string, resource providers.Resource,
) (*providers.Resource, *tidcommon.ServiceError) {
	if id == "" || resourceServerID == "" {
		return nil, &ErrorMissingID
	}

	// Check if resource server is declarative (immutable)
	if rs.IsResourceServerDeclarative(resourceServerID) {
		rs.logger.Debug(ctx,
			"Cannot modify resource in declarative resource server",
			log.String("resourceServerID", resourceServerID),
		)
		return nil, ErrorImmutableResource.WithParams(map[string]string{"id": id})
	}

	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionUpdateResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return nil, svcErr
	}

	// Validate resource exists
	currentResource, err := rs.resourceStore.GetResource(ctx, id, resourceServerID)
	if err != nil {
		if errors.Is(err, errResourceNotFound) {
			return nil, &ErrorResourceNotFound
		}
		rs.logger.Error(ctx, "Failed to check resource existence", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Update only mutable fields (name and description)
	// Note: handle and parent are immutable and preserved from current resource
	updateResource := providers.Resource{
		Name:        resource.Name,          // Mutable
		Handle:      currentResource.Handle, // Immutable - preserve
		Description: resource.Description,
		Parent:      currentResource.Parent, // Immutable - preserve
	}

	// Use transaction for write operation
	var updatedResource *providers.Resource
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.UpdateResource(txCtx, id, resourceServerID, updateResource); err != nil {
			rs.logger.Error(ctx, "Failed to update resource", log.Error(err))
			return err
		}

		updatedResource = &providers.Resource{
			ID:          id,
			Name:        updateResource.Name,
			Handle:      updateResource.Handle,
			Description: updateResource.Description,
			Parent:      updateResource.Parent,
		}
		return nil
	}); err != nil {
		return nil, &tidcommon.InternalServerError
	}

	return updatedResource, nil
}

// DeleteResource deletes a resource.
func (rs *resourceService) DeleteResource(
	ctx context.Context, resourceServerID, id string) *tidcommon.ServiceError {
	svcErr := rs.deleteResource(ctx, resourceServerID, id)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errResourceNotFoundNoop {
		return nil
	}
	rs.publishEvent(ctx, audit.EventResourceServerResourceDelete, audit.TargetTypeResource, audit.ActionDelete, id,
		svcErr)
	return svcErr
}

// deleteResource deletes a resource without publishing its audit event.
func (rs *resourceService) deleteResource(
	ctx context.Context, resourceServerID, id string) *tidcommon.ServiceError {
	if id == "" || resourceServerID == "" {
		return &ErrorMissingID
	}

	// Check if resource server is declarative (immutable)
	if rs.IsResourceServerDeclarative(resourceServerID) {
		rs.logger.Debug(ctx,
			"Cannot delete resource in declarative resource server",
			log.String("resourceServerID", resourceServerID),
		)
		return ErrorImmutableResource.WithParams(map[string]string{"id": id})
	}

	// Validate resource server exists
	resourceServer, err := rs.resourceStore.GetResourceServer(ctx, resourceServerID)
	if err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			return errResourceNotFoundNoop // Idempotent delete
		}
		rs.logger.Error(ctx, "Failed to check resource server", log.Error(err))
		return &tidcommon.InternalServerError
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer,
		resourceServer.OUID); svcErr != nil {
		return svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return svcErr
	}

	// Check resource exists
	if _, err := rs.resourceStore.GetResource(ctx, id, resourceServerID); err != nil {
		if errors.Is(err, errResourceNotFound) {
			return errResourceNotFoundNoop // Idempotent delete
		}
		rs.logger.Error(ctx, "Failed to check resource existence", log.Error(err))
		return &tidcommon.InternalServerError
	}

	// Refuse deletion when sub-resources or actions still depend on this resource. Dependencies are
	// aggregated through the dependency registry.
	if svcErr := rs.ensureNoBlockingDependencies(ctx, resourcedependency.ResourceTypeResource, id); svcErr != nil {
		return svcErr
	}

	// Use transaction for write operation
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.DeleteResource(txCtx, id, resourceServerID); err != nil {
			rs.logger.Error(ctx, "Failed to delete resource", log.Error(err))
			return err
		}
		return rs.cascadeDeleteDependents(txCtx, resourcedependency.ResourceTypeResource, id)
	}); err != nil {
		return &tidcommon.InternalServerError
	}

	return nil
}

// providers.Action Methods

// CreateAction creates an action.
// If resourceID is nil, creates action at resource server level.
// If resourceID is provided, creates action at resource level.
func (rs *resourceService) CreateAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, action providers.Action,
) (*providers.Action, *tidcommon.ServiceError) {
	created, svcErr := rs.createAction(ctx, resourceServerID, resourceID, action)
	var id string
	if svcErr == nil {
		id = created.ID
	}
	rs.publishEvent(ctx, audit.EventResourceServerActionCreate, audit.TargetTypeAction, audit.ActionCreate, id,
		svcErr)
	return created, svcErr
}

// createAction creates an action without publishing its audit event.
func (rs *resourceService) createAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, action providers.Action,
) (*providers.Action, *tidcommon.ServiceError) {
	// Validate resource server exists
	resourceServer, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID,
		security.ActionUpdateResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return nil, svcErr
	}

	// Validate resource if provided
	var resource *providers.Resource
	if resourceID != nil {
		res, svcErr := rs.validateAndGetResourceByID(ctx, *resourceID, resourceServerID)
		if svcErr != nil {
			return nil, svcErr
		}
		resource = &res
	}

	if err := rs.validateActionCreate(action, resourceServer.Delimiter); err != nil {
		return nil, err
	}

	if resourceServer.Type == providers.ResourceServerTypeMCP && action.Kind == "" {
		action.Kind = providers.ActionKindTool
	}
	if svcErr := rs.validateActionKind(action.Kind); svcErr != nil {
		return nil, svcErr
	}

	// Check handle uniqueness
	handleExists, err := rs.resourceStore.CheckActionHandleExists(
		ctx, resourceServerID, resourceID, action.Handle,
	)
	if err != nil {
		rs.logger.Error(ctx, "Failed to check action handle", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if handleExists {
		return nil, &ErrorHandleConflict
	}

	// For MCP resource servers, an action (tool/resource) and a resource (group) in the same parent
	// context must not share a handle, since they would derive an identical permission string.
	if resourceServer.Type == providers.ResourceServerTypeMCP {
		resHandleExists, err := rs.resourceStore.CheckResourceHandleExists(
			ctx, resourceServerID, action.Handle, resourceID,
		)
		if err != nil {
			rs.logger.Error(ctx, "Failed to check resource handle", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		if resHandleExists {
			return nil, &ErrorHandleConflict
		}
	}

	// Derive permission string based on hierarchy
	action.Permission = derivePermission(resourceServer, resource, action.Handle)

	id, err := utils.GenerateUUIDv7()
	if err != nil {
		rs.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Use transaction for write operation
	var createdAction *providers.Action
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.CreateAction(txCtx, id, resourceServerID, resourceID, action); err != nil {
			rs.logger.Error(ctx, "Failed to create action", log.Error(err))
			return err
		}

		createdAction = &providers.Action{
			ID:          id,
			Name:        action.Name,
			Handle:      action.Handle,
			Description: action.Description,
			Permission:  action.Permission,
			Kind:        action.Kind,
		}
		return nil
	}); err != nil {
		return nil, &tidcommon.InternalServerError
	}

	return createdAction, nil
}

// GetAction retrieves an action by ID.
// If resourceID is nil, retrieves action at resource server level.
// If resourceID is provided, retrieves action at resource level.
func (rs *resourceService) GetAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string,
) (*providers.Action, *tidcommon.ServiceError) {
	if id == "" || resourceServerID == "" {
		return nil, &ErrorMissingID
	}

	if resourceID != nil && *resourceID == "" {
		return nil, &ErrorMissingID
	}

	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionReadResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}
	return rs.getAction(ctx, resourceServerID, resourceID, id)
}

// getAction reads an action of a resource server without checking the caller may read the server.
func (rs *resourceService) getAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string,
) (*providers.Action, *tidcommon.ServiceError) {
	// Validate resource if provided
	var resID *string
	if resourceID != nil {
		_, svcErr := rs.validateAndGetResourceByID(ctx, *resourceID, resourceServerID)
		if svcErr != nil {
			return nil, svcErr
		}
		resID = resourceID
	}

	action, err := rs.resourceStore.GetAction(ctx, id, resourceServerID, resID)
	if err != nil {
		if errors.Is(err, errActionNotFound) {
			return nil, &ErrorActionNotFound
		}
		rs.logger.Error(ctx, "Failed to get action", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return &action, nil
}

// GetActionList retrieves a paginated list of actions.
// If resourceID is nil, retrieves actions at resource server level.
// If resourceID is provided, retrieves actions at resource level.
// If kind is non-empty, only actions of that kind are returned.
func (rs *resourceService) GetActionList(
	ctx context.Context,
	resourceServerID string, resourceID *string, kind providers.ActionKind, limit, offset int,
) (*ActionList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	if resourceServerID == "" {
		return nil, &ErrorMissingID
	}

	if resourceID != nil && *resourceID == "" {
		return nil, &ErrorMissingID
	}

	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionReadResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}

	// Validate resource if provided
	var resID *string
	if resourceID != nil {
		_, svcErr := rs.validateAndGetResourceByID(ctx, *resourceID, resourceServerID)
		if svcErr != nil {
			return nil, svcErr
		}
		resID = resourceID
	}

	totalCount, err := rs.resourceStore.GetActionListCount(ctx, resourceServerID, resID, kind)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to get action count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	actions, err := rs.resourceStore.GetActionList(ctx, resourceServerID, resID, kind, limit, offset)
	if err != nil {
		if errors.Is(err, errResultLimitExceededInCompositeMode) {
			return nil, &ErrResultLimitExceededInCompositeMode
		}
		rs.logger.Error(ctx, "Failed to list actions", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Build base URL based on whether resource ID is provided
	var baseURL string
	if resourceID == nil {
		baseURL = fmt.Sprintf("/resource-servers/%s/actions", resourceServerID)
	} else {
		baseURL = fmt.Sprintf("/resource-servers/%s/resources/%s/actions", resourceServerID, *resourceID)
	}

	response := &ActionList{
		TotalResults: totalCount,
		Actions:      actions,
		StartIndex:   offset + 1,
		Count:        len(actions),
		Links:        utils.BuildPaginationLinks(baseURL, limit, offset, totalCount, ""),
	}

	return response, nil
}

// UpdateAction updates an action.
// If resourceID is nil, updates action at resource server level.
// If resourceID is provided, updates action at resource level.
func (rs *resourceService) UpdateAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string, action providers.Action,
) (*providers.Action, *tidcommon.ServiceError) {
	updated, svcErr := rs.updateAction(ctx, resourceServerID, resourceID, id, action)
	rs.publishEvent(ctx, audit.EventResourceServerActionUpdate, audit.TargetTypeAction, audit.ActionUpdate, id,
		svcErr)
	return updated, svcErr
}

// updateAction updates an action without publishing its audit event.
func (rs *resourceService) updateAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string, action providers.Action,
) (*providers.Action, *tidcommon.ServiceError) {
	if id == "" || resourceServerID == "" {
		return nil, &ErrorMissingID
	}

	if resourceID != nil && *resourceID == "" {
		return nil, &ErrorMissingID
	}

	// Check if resource server is declarative (immutable)
	if rs.IsResourceServerDeclarative(resourceServerID) {
		return nil, ErrorImmutableAction.WithParams(map[string]string{"id": id})
	}
	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionUpdateResourceServer)
	if svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return nil, svcErr
	}

	// Validate resource if provided
	var resID *string
	if resourceID != nil {
		_, svcErr := rs.validateAndGetResourceByID(ctx, *resourceID, resourceServerID)
		if svcErr != nil {
			return nil, svcErr
		}
		resID = resourceID
	}

	// Get current action to preserve immutable fields
	currentAction, err := rs.resourceStore.GetAction(ctx, id, resourceServerID, resID)
	if err != nil {
		if errors.Is(err, errActionNotFound) {
			return nil, &ErrorActionNotFound
		}
		rs.logger.Error(ctx, "Failed to get action", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Kind is immutable; reject any explicit change and preserve the stored value.
	if action.Kind != "" && action.Kind != currentAction.Kind {
		return nil, &ErrorInvalidRequestFormat
	}

	// Update only name and description (handle and kind are immutable)
	updateAction := providers.Action{
		Name:        action.Name,
		Handle:      currentAction.Handle, // Immutable - preserve
		Description: action.Description,
		Kind:        currentAction.Kind, // Immutable - preserve
	}

	// Use transaction for write operation
	var updatedAction *providers.Action
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.UpdateAction(
			txCtx, id, resourceServerID, resID, updateAction,
		); err != nil {
			rs.logger.Error(ctx, "Failed to update action", log.Error(err))
			return err
		}

		updatedAction = &providers.Action{
			ID:          id,
			Name:        updateAction.Name,
			Handle:      updateAction.Handle,
			Description: updateAction.Description,
			Kind:        updateAction.Kind,
		}
		return nil
	}); err != nil {
		return nil, &tidcommon.InternalServerError
	}

	return updatedAction, nil
}

// DeleteAction deletes an action.
// If resourceID is nil, deletes action at resource server level.
// If resourceID is provided, deletes action at resource level.
func (rs *resourceService) DeleteAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string,
) *tidcommon.ServiceError {
	inputs, shared, svcErr := rs.deleteAction(ctx, resourceServerID, resourceID, id)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errActionNotFoundNoop {
		return nil
	}
	rs.publishEvent(ctx, audit.EventResourceServerActionDelete, audit.TargetTypeAction, audit.ActionDelete, id,
		svcErr)
	if svcErr != nil {
		return svcErr
	}

	// The cutoff moves once the removal is committed, so a token issued before the action was gone for
	// every request is revoked too. A failure here is reported, but the action is already removed.
	_, svcErr = rs.runSystemFlow(ctx, systemFlowRevocationPost, inputs, shared)
	return svcErr
}

// deleteAction deletes an action without publishing its audit event or running the revocation post flow.
// It returns the post flow's inputs and what the pre flow shared.
func (rs *resourceService) deleteAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string,
) (map[string]string, map[string]string, *tidcommon.ServiceError) {
	if svcErr := rs.validateActionDelete(ctx, resourceServerID, resourceID, id); svcErr != nil {
		return nil, nil, svcErr
	}

	// Validate resource server exists
	_, svcErr := rs.validateAndGetResourceServer(ctx, resourceServerID, security.ActionUpdateResourceServer)
	if svcErr != nil {
		if svcErr.Code == ErrorResourceServerNotFound.Code {
			return nil, nil, errActionNotFoundNoop // Idempotent delete
		}
		return nil, nil, svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return nil, nil, svcErr
	}

	// Validate resource if provided
	var resID *string
	if resourceID != nil {
		_, svcErr := rs.validateAndGetResourceByID(ctx, *resourceID, resourceServerID)
		if svcErr != nil {
			if svcErr.Code == ErrorResourceNotFound.Code {
				return nil, nil, errActionNotFoundNoop // Idempotent delete
			}
			return nil, nil, svcErr
		}
		resID = resourceID
	}

	// Check if action exists
	exists, err := rs.resourceStore.IsActionExist(ctx, id, resourceServerID, resID)
	if err != nil {
		rs.logger.Error(ctx, "Failed to check action existence", log.Error(err))
		return nil, nil, &tidcommon.InternalServerError
	}
	if !exists {
		return nil, nil, errActionNotFoundNoop // Idempotent delete
	}

	// Revokes every token carrying the action's scope before the action is removed.
	inputs := map[string]string{systemFlowInputResourceServer: resourceServerID, systemFlowInputAction: id}
	if resID != nil {
		inputs[systemFlowInputResource] = *resID
	}
	shared, svcErr := rs.runSystemFlow(ctx, systemFlowActionDeletePre, inputs, nil)
	if svcErr != nil {
		return nil, nil, svcErr
	}

	// Use transaction for write operation
	if err := rs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := rs.resourceStore.DeleteAction(txCtx, id, resourceServerID, resID); err != nil {
			rs.logger.Error(ctx, "Failed to delete action", log.Error(err))
			return err
		}
		return rs.cascadeDeleteDependents(txCtx, resourcedependency.ResourceTypeAction, id)
	}); err != nil {
		return nil, nil, &tidcommon.InternalServerError
	}

	return inputs, shared, nil
}

// publishEvent publishes the audit event of an attempt on the resource server, resource or action with id,
// after the change committed or was refused. Names, identifiers, handles and permission strings are never
// recorded. A delete removes the permissions roles hold on what it deletes without an event of their
// own: a known limitation.
func (rs *resourceService) publishEvent(ctx context.Context, name, targetType string, action audit.Action,
	id string, svcErr *tidcommon.ServiceError) {
	// A failed attempt keeps the ID the caller asked for, even one that matches nothing, as forensic
	// evidence of what was probed; the payload caps it and the sink escapes it.
	target := audit.Ref{Type: targetType, ID: id}
	eventbus.TryPublish(ctx, rs.bus,
		eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// GetUnshareRevocationTarget returns the resource server's identifier to revoke, read without an access check.
func (rs *resourceService) GetUnshareRevocationTarget(
	ctx context.Context, resourceServerID string,
) (*revocation.AccessRevocationTarget, *tidcommon.ServiceError) {
	resourceServer, svcErr := rs.getResourceServer(ctx, resourceServerID)
	if svcErr != nil {
		return nil, svcErr
	}
	return &revocation.AccessRevocationTarget{Audiences: []string{resourceServer.Identifier}}, nil
}

// ValidateDeleteAction runs DeleteAction's checks and returns the action's scope, revoked deployment-wide.
func (rs *resourceService) ValidateDeleteAction(
	ctx context.Context,
	resourceServerID string, resourceID *string, id string,
) (*revocation.AccessRevocationTarget, *tidcommon.ServiceError) {
	if svcErr := rs.validateActionDelete(ctx, resourceServerID, resourceID, id); svcErr != nil {
		return nil, svcErr
	}

	resourceServer, svcErr := rs.getResourceServer(ctx, resourceServerID)
	if svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer,
		resourceServer.OUID); svcErr != nil {
		return nil, svcErr
	}
	if svcErr := rs.refuseManaged(ctx, resourceServerID); svcErr != nil {
		return nil, svcErr
	}
	action, svcErr := rs.getAction(ctx, resourceServerID, resourceID, id)
	if svcErr != nil {
		return nil, svcErr
	}

	// Without an audience no token can carry the scope, so there is nothing to revoke.
	if resourceServer == nil || resourceServer.Identifier == "" || action == nil || action.Permission == "" {
		return &revocation.AccessRevocationTarget{}, nil
	}
	return &revocation.AccessRevocationTarget{
		Scopes: []revocation.AudienceScope{{Audience: resourceServer.Identifier, Scope: action.Permission}},
	}, nil
}

// ValidatePermissions checks if permissions exist for a given resource server.
// Returns array of invalid permissions (empty if all valid).
func (rs *resourceService) ValidatePermissions(
	ctx context.Context,
	resourceServerID string,
	permissions []string,
) ([]string, *tidcommon.ServiceError) {
	rs.logger.Debug(ctx, "Validating permissions",
		log.String("resourceServerID", resourceServerID),
		log.Int("permissionCount", len(permissions)))

	if len(permissions) == 0 {
		return []string{}, nil
	}

	// Validate resource server exists
	_, err := rs.resourceStore.GetResourceServer(ctx, resourceServerID)
	if err != nil {
		if !errors.Is(err, errResourceServerNotFound) {
			rs.logger.Error(ctx, "Failed to validate resource server existence",
				log.String("resourceServerID", resourceServerID),
				log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		rs.logger.Debug(ctx, "Resource server not found",
			log.String("resourceServerID", resourceServerID))
		// Return all permissions as invalid if resource server doesn't exist
		return permissions, nil
	}

	// Call store to validate permissions
	invalidPermissions, storeErr := rs.resourceStore.ValidatePermissions(ctx, resourceServerID, permissions)
	if storeErr != nil {
		rs.logger.Error(ctx, "Failed to validate permissions in store",
			log.String("resourceServerID", resourceServerID),
			log.Error(storeErr))
		return nil, &tidcommon.InternalServerError
	}

	return invalidPermissions, nil
}

// ResolveResourceServerOUHandle resolves ou_handle to an OU ID on the given resource server
// in-place. Called by the declarative loader validator so that file-based resource servers
// support ou_handle. If both ou_id and ou_handle are provided, ou_id wins and a warning is logged.
func (rs *resourceService) ResolveResourceServerOUHandle(
	ctx context.Context, server *providers.ResourceServer,
) *tidcommon.ServiceError {
	if server.OUID != "" && server.OUHandle != "" {
		rs.logger.Warn(ctx, "Both ou_id and ou_handle provided for resource server; ou_handle ignored",
			log.String("resourceServerID", server.ID), log.String("name", server.Name))
		return nil
	}
	if server.OUID == "" && server.OUHandle != "" {
		if rs.ouService == nil {
			return &tidcommon.InternalServerError
		}
		ou, svcErr := rs.ouService.GetOrganizationUnitByPath(
			security.WithRuntimeContext(ctx), server.OUHandle)
		if svcErr != nil {
			return &ErrorInvalidRequestFormat
		}
		server.OUID = ou.ID
	}
	return nil
}

// runSystemFlow runs a system flow with the given inputs, starting from what an earlier run shared, and
// returns what this run shared. With system flows off it runs nothing.
func (rs *resourceService) runSystemFlow(ctx context.Context, handle string,
	inputs, runtimeData map[string]string) (map[string]string, *tidcommon.ServiceError) {
	if rs.systemFlows == nil {
		return nil, nil
	}
	result, svcErr := rs.systemFlows.ExecuteSystemFlow(ctx, &flowcommon.SystemFlowContext{
		Handle: handle, Inputs: inputs, RuntimeData: runtimeData})
	if svcErr != nil {
		return nil, svcErr
	}
	return result.RuntimeData, nil
}

// Validation helper methods

// validateAndGetResourceServer validates resource server exists and returns it.
func (rs *resourceService) validateAndGetResourceServer(
	ctx context.Context,
	resourceServerID string,
	action security.Action,
) (providers.ResourceServer, *tidcommon.ServiceError) {
	resourceServer, err := rs.resourceStore.GetResourceServer(ctx, resourceServerID)
	if err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			return providers.ResourceServer{}, &ErrorResourceServerNotFound
		}
		rs.logger.Error(ctx, "Failed to check resource server", log.Error(err))
		return providers.ResourceServer{}, &tidcommon.InternalServerError
	}
	// Resources and actions belong to their resource server's organization unit. An organization unit the resource
	// server is shared with reads them too.
	if action == security.ActionReadResourceServer {
		if _, svcErr := rs.readableInOU(ctx, &resourceServer); svcErr != nil {
			return providers.ResourceServer{}, svcErr
		}
		return resourceServer, nil
	}
	if svcErr := rs.checkResourceServerAccess(ctx, action, resourceServer.OUID); svcErr != nil {
		return providers.ResourceServer{}, svcErr
	}
	return resourceServer, nil
}

// validateAndGetResourceByID validates resource exists and returns it.
func (rs *resourceService) validateAndGetResourceByID(
	ctx context.Context,
	resourceID string,
	resourceServerID string,
) (providers.Resource, *tidcommon.ServiceError) {
	resource, err := rs.resourceStore.GetResource(ctx, resourceID, resourceServerID)
	if err != nil {
		if errors.Is(err, errResourceNotFound) {
			return providers.Resource{}, &ErrorResourceNotFound
		}
		rs.logger.Error(ctx, "Failed to check resource", log.Error(err))
		return providers.Resource{}, &tidcommon.InternalServerError
	}
	return resource, nil
}

// validateResourceServerCreate validates the input for creating a resource server.
func (rs *resourceService) validateResourceServerCreate(
	resourceServer providers.ResourceServer,
) *tidcommon.ServiceError {
	if resourceServer.Name == "" {
		return &ErrorInvalidRequestFormat
	}
	if resourceServer.Identifier == "" {
		return &ErrorInvalidRequestFormat
	}
	if resourceServer.Type != "" && !resourceServer.Type.IsValid() {
		return &ErrorInvalidRequestFormat
	}
	if hasInvalidMCPIdentifier(resourceServer.Type, resourceServer.Identifier, rs.keepsReferences) {
		return &ErrorInvalidMCPIdentifier
	}
	if resourceServer.AuthorizationEngine.Type != "" &&
		resourceServer.AuthorizationEngine.Type != providers.AuthorizationEngineTypeRBAC &&
		resourceServer.AuthorizationEngine.Type != providers.AuthorizationEngineTypeAuthZENPDP {
		return &ErrorInvalidRequestFormat
	}
	if resourceServer.Delimiter != "" {
		if err := validateDelimiter(resourceServer.Delimiter); err != nil {
			return err
		}
	}
	return nil
}

// validateResourceServerUpdate validates the input for updating a resource server.
func (rs *resourceService) validateResourceServerUpdate(
	resourceServer providers.ResourceServer,
) *tidcommon.ServiceError {
	if resourceServer.Name == "" {
		return &ErrorInvalidRequestFormat
	}
	if resourceServer.AuthorizationEngine.Type != "" &&
		resourceServer.AuthorizationEngine.Type != providers.AuthorizationEngineTypeRBAC &&
		resourceServer.AuthorizationEngine.Type != providers.AuthorizationEngineTypeAuthZENPDP {
		return &ErrorInvalidRequestFormat
	}
	return nil
}

// validateAuthorizationEngine normalizes and verifies resource-server authorization-engine settings.
func (rs *resourceService) validateAuthorizationEngine(
	ctx context.Context,
	authorizationEngine *providers.AuthorizationEngineConfig,
) *tidcommon.ServiceError {
	switch authorizationEngine.Type {
	case providers.AuthorizationEngineTypeRBAC:
		authorizationEngine.Properties = providers.AuthorizationEngineProperties{}
		return nil
	case providers.AuthorizationEngineTypeAuthZENPDP:
		if err := validateAuthZENPDPConnectionID(authorizationEngine); err != nil {
			return &ErrorInvalidRequestFormat
		}
		if rs.authZENPDPService == nil {
			rs.logger.Error(ctx, "AuthZEN PDP service is not configured")
			return &tidcommon.InternalServerError
		}
		connection, svcErr := rs.authZENPDPService.GetAuthZENPDP(
			ctx, authorizationEngine.Properties.PDPConnectionID)
		if svcErr != nil {
			return svcErr
		}
		if connection == nil {
			return &ErrorInvalidRequestFormat
		}
		return nil
	default:
		return &ErrorInvalidRequestFormat
	}
}

// validateAuthZENPDPConnectionID trims and requires the AuthZEN PDP connection ID.
func validateAuthZENPDPConnectionID(authorizationEngine *providers.AuthorizationEngineConfig) error {
	authorizationEngine.Properties.PDPConnectionID = strings.TrimSpace(
		authorizationEngine.Properties.PDPConnectionID)
	if authorizationEngine.Properties.PDPConnectionID == "" {
		return errors.New("AuthZEN PDP connection ID is required")
	}
	return nil
}

// validateResourceCreate validates the input for creating a resource.
func (rs *resourceService) validateResourceCreate(
	resource providers.Resource,
	delimiter string,
) *tidcommon.ServiceError {
	if resource.Name == "" {
		return &ErrorInvalidRequestFormat
	}
	if resource.Handle == "" {
		return &ErrorInvalidRequestFormat
	}
	// Validate handle
	if err := validateHandle(resource.Handle, delimiter); err != nil {
		return err
	}
	return nil
}

// validateActionCreate validates the input for creating an action.
func (rs *resourceService) validateActionCreate(action providers.Action, delimiter string) *tidcommon.ServiceError {
	if action.Name == "" {
		return &ErrorInvalidRequestFormat
	}
	if action.Handle == "" {
		return &ErrorInvalidRequestFormat
	}
	// Validate handle
	if err := validateHandle(action.Handle, delimiter); err != nil {
		return err
	}
	return nil
}

// validateActionKind rejects a non-empty kind that is not one of the supported values (tool|resource).
// An empty kind is allowed for all resource server types; MCP defaulting is applied by the caller.
func (rs *resourceService) validateActionKind(kind providers.ActionKind) *tidcommon.ServiceError {
	if kind != "" && !kind.IsValid() {
		return &ErrorInvalidRequestFormat
	}
	return nil
}

// validateActionDelete runs the request checks DeleteAction and ValidateDeleteAction share.
func (rs *resourceService) validateActionDelete(
	ctx context.Context, resourceServerID string, resourceID *string, id string,
) *tidcommon.ServiceError {
	if id == "" || resourceServerID == "" {
		return &ErrorMissingID
	}

	if resourceID != nil && *resourceID == "" {
		return &ErrorMissingID
	}

	// Check if resource server is declarative (immutable)
	if rs.IsResourceServerDeclarative(resourceServerID) {
		rs.logger.Debug(ctx,
			"Cannot delete action in declarative resource server",
			log.String("resourceServerID", resourceServerID),
		)
		return ErrorImmutableAction.WithParams(map[string]string{"id": id})
	}
	return nil
}

// validatePaginationParams validates pagination parameters.
func validatePaginationParams(limit, offset int) *tidcommon.ServiceError {
	if limit < 1 || limit > serverconst.MaxPageSize {
		return &ErrorInvalidLimit
	}
	if offset < 0 {
		return &ErrorInvalidOffset
	}

	return nil
}

// isValidPermissionCharacter checks if a character is valid for permission strings.
// Allowed characters: a-z A-Z 0-9 . _ : - /
func isValidPermissionCharacter(c rune) bool {
	return strings.ContainsRune(validPermissionCharacters, c)
}

// validateDelimiter validates delimiter is a single valid delimiter character.
func validateDelimiter(delimiter string) *tidcommon.ServiceError {
	if len(delimiter) != 1 {
		return &ErrorInvalidDelimiter
	}
	if !strings.ContainsRune(serverconst.ValidPermissionDelimiters, rune(delimiter[0])) {
		return &ErrorInvalidDelimiter
	}
	return nil
}

// validateHandle validates a handle string.
func validateHandle(handle string, delimiter string) *tidcommon.ServiceError {
	if len(handle) > 100 {
		return &ErrorInvalidHandle
	}
	for _, c := range handle {
		if !isValidPermissionCharacter(c) {
			return &ErrorInvalidHandle
		}
		if string(c) == delimiter {
			return &ErrorDelimiterInHandle
		}
	}
	return nil
}

// normalizeResourceIdentifier returns the RFC 3986 normal form used to compare resource server identifiers
// for equivalence. A URL with a host and no user info has its scheme and host lowercased, and an http or https
// URL that ends at the host gets "/". Every other character, and any other value, is kept as given.
func normalizeResourceIdentifier(identifier string) string {
	parsed, err := url.Parse(identifier)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.User != nil {
		return identifier
	}

	authority, rest := identifier[len(parsed.Scheme)+len("://"):], ""
	if i := strings.IndexAny(authority, "/?#"); i >= 0 {
		authority, rest = authority[:i], authority[i:]
	} else if parsed.Scheme == "http" || parsed.Scheme == "https" {
		rest = "/"
	}
	return parsed.Scheme + "://" + strings.ToLower(authority) + rest
}

// hasInvalidMCPIdentifier reports whether an MCP resource server identifier is not an http or https
// URL with a host and no fragment. MCP clients send the server's canonical URL as the RFC 8707
// resource parameter, so any other value can never match their token requests. A control plane keeps
// a variable reference where a deployment's identifier belongs; the value it names is checked where it
// is put in, on import into that deployment.
func hasInvalidMCPIdentifier(resourceType providers.ResourceServerType, identifier string,
	keepsReferences bool) bool {
	if resourceType != providers.ResourceServerTypeMCP {
		return false
	}
	if keepsReferences && valueref.IsWellFormedReference(identifier) && !valueref.IsSecretReference(identifier) {
		return false
	}
	// url.Parse reports an empty fragment for a trailing "#" and keeps a "\" in the path, which clients
	// rewrite to "/", so the raw value is checked for both.
	parsed, err := url.Parse(identifier)
	return err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Hostname() == "" || strings.ContainsAny(identifier, "#\\")
}

// getDefaultDelimiter returns the default delimiter from configuration.
func getDefaultDelimiter() string {
	if !config.IsServerRuntimeInitialized() {
		return ":"
	}
	delimiter := config.GetServerRuntime().Config.Resource.DefaultDelimiter
	if delimiter == "" {
		return ":" // Fallback default if not configured
	}
	return delimiter
}

// derivePermission builds permission string for a resource based on parent hierarchy.
func derivePermission(
	resourceServer providers.ResourceServer,
	parentResource *providers.Resource,
	handle string,
) string {
	if parentResource != nil {
		return parentResource.Permission + resourceServer.Delimiter + handle
	}
	return handle
}

// checkResourceServerAccess checks the caller may perform the action on a resource server of the
// organization unit.
func (rs *resourceService) checkResourceServerAccess(ctx context.Context, action security.Action,
	ouID string) *tidcommon.ServiceError {
	allowed, svcErr := rs.authzService.IsActionAllowed(ctx, action,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeResourceServer, OUID: ouID})
	if svcErr != nil {
		rs.logger.Error(ctx, "Failed to check authorization for action",
			log.String("action", string(action)), log.Any("error", svcErr))
		return &tidcommon.InternalServerError
	}
	if !allowed {
		return &tidcommon.ErrorUnauthorized
	}
	return nil
}

// resolveUpdateProject keeps an updated resource server in its project when the update names none. The project is
// checked only when the update changes the project or the organization unit, so a resource server whose project is
// gone can still be edited.
func (rs *resourceService) resolveUpdateProject(ctx context.Context, existing *providers.ResourceServer,
	resourceServer *providers.ResourceServer) *tidcommon.ServiceError {
	if resourceServer.ProjectID == "" {
		resourceServer.ProjectID = existing.ProjectID
	}
	if resourceServer.ProjectID != "" && (resourceServer.ProjectID != existing.ProjectID ||
		resourceServer.OUID != existing.OUID) {
		if svcErr := rs.validateProjectOU(ctx, resourceServer.ProjectID, resourceServer.OUID); svcErr != nil {
			return svcErr
		}
	}
	return nil
}

// resolveUpdateOU keeps an updated resource server in its organization unit when the update names none.
// Moving it places it in another organization unit, which the caller must be allowed to act for too.
func (rs *resourceService) resolveUpdateOU(ctx context.Context, existingOUID string,
	resourceServer *providers.ResourceServer) *tidcommon.ServiceError {
	if resourceServer.OUID == "" {
		resourceServer.OUID = existingOUID
		return nil
	}
	if resourceServer.OUID == existingOUID {
		return nil
	}
	return rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer, resourceServer.OUID)
}

// translateSharingError maps a sharing framework error into this service's own codes, except a refusal this
// package's sharing hooks raise and the revocation an unshare runs refusing a change that needs too many entries.
func translateSharingError(svcErr *tidcommon.ServiceError) *tidcommon.ServiceError {
	if svcErr != nil && (slices.Contains(sharingHookRefusals, svcErr.Code) ||
		svcErr.Code == revocation.ErrorEntryLimitExceeded.Code) {
		return svcErr
	}
	return sharingErrors.Translate(svcErr)
}

// CreateSharingPolicy records which organization units a resource server is shared with. A policy is the
// initiating organization unit's decision, so that unit is the one the caller must be allowed to act for.
func (rs *resourceService) CreateSharingPolicy(
	ctx context.Context, resourceServerID string, req sharing.PolicyRequest,
) (sharing.Policy, *tidcommon.ServiceError) {
	policy, svcErr := rs.createSharingPolicy(ctx, resourceServerID, req)
	var policyID string
	if svcErr == nil {
		policyID = policy.ID
	}
	rs.publishSharingPolicyEvent(ctx, audit.EventResourceServerSharingPolicyCreate, audit.ActionCreate,
		resourceServerID, policyID, svcErr)
	return policy, svcErr
}

// createSharingPolicy records a sharing policy of a resource server without publishing its audit event.
func (rs *resourceService) createSharingPolicy(
	ctx context.Context, resourceServerID string, req sharing.PolicyRequest,
) (sharing.Policy, *tidcommon.ServiceError) {
	owningOUID, svcErr := rs.requireSharing(ctx, resourceServerID)
	if svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	initiatingOUID := req.InitiatingOUID
	if initiatingOUID == "" {
		initiatingOUID = owningOUID
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer,
		initiatingOUID); svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	if svcErr := rs.refuseSharingWrite(ctx, resourceServerID, initiatingOUID == owningOUID); svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	policy, svcErr := rs.sharingService.CreatePolicy(ctx, ResourceServerSharingType, resourceServerID,
		owningOUID, req)
	return policy, translateSharingError(svcErr)
}

// GetSharingPolicy returns one of the resource server's sharing policies. The owner sees every decision about
// its resource server; any other organization unit sees its own.
func (rs *resourceService) GetSharingPolicy(
	ctx context.Context, resourceServerID, policyID string,
) (sharing.Policy, *tidcommon.ServiceError) {
	owningOUID, policy, svcErr := rs.requireOwnPolicy(ctx, resourceServerID, policyID)
	if svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	if svcErr := sysauthz.CheckActionInAnyOU(ctx, rs.authzService, &rs.logger, security.ActionReadResourceServer,
		security.ResourceTypeResourceServer, owningOUID, policy.InitiatingOUID); svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	return policy, nil
}

// ListSharingPolicies returns one page of the resource server's sharing policies. A caller who may read
// resource servers in the owning organization unit sees them all; any other caller sees the ones its own
// organization units made.
func (rs *resourceService) ListSharingPolicies(
	ctx context.Context, resourceServerID string, limit, offset int,
) (sharing.PolicyList, *tidcommon.ServiceError) {
	owningOUID, svcErr := rs.requireSharing(ctx, resourceServerID)
	if svcErr != nil {
		return sharing.PolicyList{}, svcErr
	}
	return sharing.ListReadablePolicies(ctx, rs.sharingService, ResourceServerSharingType, resourceServerID,
		owningOUID, limit, offset, func(ouID string) *tidcommon.ServiceError {
			return rs.checkResourceServerAccess(ctx, security.ActionReadResourceServer, ouID)
		}, translateSharingError)
}

// UpdateSharingPolicy replaces a sharing policy's contents. Only the organization unit whose decision it is
// may change it.
func (rs *resourceService) UpdateSharingPolicy(
	ctx context.Context, resourceServerID, policyID string, req sharing.PolicyRequest,
) (sharing.Policy, *tidcommon.ServiceError) {
	updated, svcErr := rs.updateSharingPolicy(ctx, resourceServerID, policyID, req)
	rs.publishSharingPolicyEvent(ctx, audit.EventResourceServerSharingPolicyUpdate, audit.ActionUpdate,
		resourceServerID, policyID, svcErr)
	return updated, svcErr
}

// updateSharingPolicy replaces a sharing policy of a resource server without publishing its audit event.
func (rs *resourceService) updateSharingPolicy(
	ctx context.Context, resourceServerID, policyID string, req sharing.PolicyRequest,
) (sharing.Policy, *tidcommon.ServiceError) {
	owningOUID, policy, svcErr := rs.requireOwnPolicy(ctx, resourceServerID, policyID)
	if svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer,
		policy.InitiatingOUID); svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	if svcErr := rs.refuseSharingWrite(
		ctx, resourceServerID, policy.InitiatingOUID == owningOUID); svcErr != nil {
		return sharing.Policy{}, svcErr
	}
	updated, svcErr := rs.sharingService.UpdatePolicy(ctx, policyID, req)
	return updated, translateSharingError(svcErr)
}

// DeleteSharingPolicy removes a sharing policy and the reshares issued beneath it.
func (rs *resourceService) DeleteSharingPolicy(
	ctx context.Context, resourceServerID, policyID string,
) *tidcommon.ServiceError {
	svcErr := rs.deleteSharingPolicy(ctx, resourceServerID, policyID)
	// A delete that found no policy of the resource server succeeds without an event, so no caller can record
	// a deletion of an ID it made up.
	if svcErr == errSharingPolicyNotFoundNoop {
		return nil
	}
	rs.publishSharingPolicyEvent(ctx, audit.EventResourceServerSharingPolicyDelete, audit.ActionDelete,
		resourceServerID, policyID, svcErr)
	return svcErr
}

// deleteSharingPolicy removes a sharing policy of a resource server without publishing its audit event.
func (rs *resourceService) deleteSharingPolicy(
	ctx context.Context, resourceServerID, policyID string,
) *tidcommon.ServiceError {
	owningOUID, policy, svcErr := rs.requireOwnPolicy(ctx, resourceServerID, policyID)
	if svcErr != nil {
		if svcErr.Code == ErrorSharingPolicyNotFound.Code {
			return errSharingPolicyNotFoundNoop
		}
		return svcErr
	}
	if svcErr := rs.checkResourceServerAccess(ctx, security.ActionUpdateResourceServer,
		policy.InitiatingOUID); svcErr != nil {
		return svcErr
	}
	if svcErr := rs.refuseSharingWrite(
		ctx, resourceServerID, policy.InitiatingOUID == owningOUID); svcErr != nil {
		return svcErr
	}
	if policy.Declared {
		return &ErrorSharingPolicyDeclared
	}
	return translateSharingError(rs.sharingService.DeletePolicy(ctx, policyID))
}

// ResolveSharingOverlay answers whether one organization unit owns the resource server or is shared it, which
// policies reached it, and the permissions it holds there. A permissions rule that names no value covers the whole
// server, so its value lists every permission the server defines.
func (rs *resourceService) ResolveSharingOverlay(
	ctx context.Context, resourceServerID, ouID string,
) (sharing.ResolvedOverlay, *tidcommon.ServiceError) {
	resourceServer, svcErr := rs.getResourceServer(ctx, resourceServerID)
	if svcErr != nil {
		return sharing.ResolvedOverlay{}, svcErr
	}
	if ouID == "" {
		return sharing.ResolvedOverlay{}, &ErrorMissingOUIDParameter
	}
	if svcErr := sysauthz.CheckActionInAnyOU(ctx, rs.authzService, &rs.logger, security.ActionReadResourceServer,
		security.ResourceTypeResourceServer, resourceServer.OUID, ouID); svcErr != nil {
		return sharing.ResolvedOverlay{}, svcErr
	}
	overlay, svcErr := rs.sharingService.ResolveOverlayRules(ctx, ResourceServerSharingType, resourceServerID,
		ouID)
	if svcErr != nil {
		// An id naming no organization unit leaves nothing to resolve either, and answering it as a malformed
		// policy would describe a mistake the caller did not make.
		if svcErr.Code == oupkg.ErrorOrganizationUnitNotFound.Code {
			return sharing.ResolvedOverlay{}, &ErrorResourceServerNotSharedToOU
		}
		return sharing.ResolvedOverlay{}, translateSharingError(svcErr)
	}
	if !overlay.Visible {
		return sharing.ResolvedOverlay{}, &ErrorResourceServerNotSharedToOU
	}
	rule, ok := overlay.Rules[permissionsFieldKey]
	if !ok || rule.Value != nil {
		return overlay, nil
	}
	permissions, svcErr := rs.listResourceServerPermissions(ctx, resourceServer)
	if svcErr != nil {
		return sharing.ResolvedOverlay{}, svcErr
	}
	// The resolved overlay may be the framework's cached copy, so the filled rule goes into a map of its own.
	rules := maps.Clone(overlay.Rules)
	rule.Value = &permissions
	rules[permissionsFieldKey] = rule
	overlay.Rules = rules
	return overlay, nil
}

// IsResourceServerAvailableInOU reports whether the organization unit owns the resource server or a sharing policy
// of it reaches the unit. It reads the resource server without the caller's authorization: it answers what the unit
// may use, which a token request and a role write both ask whoever the caller is. A request acting for an
// organization unit works the answer out once.
func (rs *resourceService) IsResourceServerAvailableInOU(
	ctx context.Context, resourceServerID, ouID string,
) (bool, *tidcommon.ServiceError) {
	memo := syscontext.GetAccessingOUMemo(ctx)
	memoKey := "resource-server-available:" + resourceServerID + ":" + ouID
	if memo != nil {
		if available, ok := memo.Load(memoKey); ok {
			return available.(bool), nil
		}
	}
	available, svcErr := rs.isResourceServerAvailableInOU(ctx, resourceServerID, ouID)
	if svcErr == nil && memo != nil {
		memo.Store(memoKey, available)
	}
	return available, svcErr
}

// isResourceServerAvailableInOU answers IsResourceServerAvailableInOU.
func (rs *resourceService) isResourceServerAvailableInOU(
	ctx context.Context, resourceServerID, ouID string,
) (bool, *tidcommon.ServiceError) {
	resourceServer, svcErr := rs.getResourceServer(ctx, resourceServerID)
	if svcErr != nil {
		return false, svcErr
	}
	if resourceServer.OUID == ouID {
		return true, nil
	}
	visible, svcErr := rs.sharingService.IsSharedWith(ctx, ResourceServerSharingType, resourceServerID, ouID)
	if svcErr != nil {
		// A unit that does not exist can use nothing.
		if svcErr.Code == oupkg.ErrorOrganizationUnitNotFound.Code {
			return false, nil
		}
		rs.logger.Error(ctx, "Failed to check whether a resource server is shared with an organization unit",
			log.String("resourceServerID", resourceServerID), log.String("ouID", ouID),
			log.String("code", svcErr.Code))
		return false, &tidcommon.InternalServerError
	}
	return visible, nil
}

// ValidatePermissionsInOU validates permissions the organization unit uses: a resource server the unit may not use
// is refused, and otherwise the permissions the resource server does not define are returned.
func (rs *resourceService) ValidatePermissionsInOU(
	ctx context.Context, resourceServerID, ouID string, permissions []string,
) ([]string, *tidcommon.ServiceError) {
	available, svcErr := rs.IsResourceServerAvailableInOU(ctx, resourceServerID, ouID)
	if svcErr != nil {
		// A resource server that does not exist defines none of the permissions, as ValidatePermissions answers.
		if svcErr.Code == ErrorResourceServerNotFound.Code {
			return permissions, nil
		}
		return nil, svcErr
	}
	if !available {
		return nil, &ErrorResourceServerNotSharedToOU
	}
	return rs.ValidatePermissions(ctx, resourceServerID, permissions)
}

// refuseMoveWithDependencies refuses moving a resource server out of an organization unit whose roles still hold its
// permissions: the unit would no longer own it, so those roles would confer none of them.
func (rs *resourceService) refuseMoveWithDependencies(ctx context.Context, resourceServerID, ouID string,
) *tidcommon.ServiceError {
	used, err := rs.isUsedInOU(ctx, resourceServerID, ouID)
	if err != nil {
		rs.logger.Error(ctx, "Failed to check the use of a resource server in its organization unit",
			log.String("resourceServerID", resourceServerID), log.String("ouID", ouID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if used {
		return &errorResourceServerUsedInOU
	}
	return nil
}

// requireResourceServerUnusedInOU refuses taking the resource server from an organization unit whose roles still
// hold its permissions. A resource server being deleted is let through: its delete removes those permissions too.
func (rs *resourceService) requireResourceServerUnusedInOU(ctx context.Context, resourceServerID, ouID string) error {
	if _, err := rs.resourceStore.GetResourceServer(ctx, resourceServerID); err != nil {
		if errors.Is(err, errResourceServerNotFound) {
			return nil
		}
		return fmt.Errorf("failed to read resource server %s: %w", resourceServerID, err)
	}
	used, err := rs.isUsedInOU(ctx, resourceServerID, ouID)
	if err != nil {
		return err
	}
	if used {
		return sharing.NewResourceTypeError(&errorResourceServerUsedInOU)
	}
	return nil
}

// isUsedInOU reports whether roles of the organization unit hold permissions of the resource server.
func (rs *resourceService) isUsedInOU(ctx context.Context, resourceServerID, ouID string) (bool, error) {
	if rs.dependencyRegistry == nil {
		return false, nil
	}
	used, err := rs.dependencyRegistry.HasDependenciesInOU(ctx, resourcedependency.ResourceTypeResourceServer,
		resourceServerID, ouID)
	if err != nil {
		return false, fmt.Errorf("failed to check the use of resource server %s in %s: %w", resourceServerID, ouID,
			err)
	}
	return used, nil
}

// listResourceServerPermissions lists every permission a resource server defines: its own actions, its resources,
// and the actions of each resource.
func (rs *resourceService) listResourceServerPermissions(
	ctx context.Context, resourceServer *providers.ResourceServer,
) ([]string, *tidcommon.ServiceError) {
	actionCount, err := rs.resourceStore.GetActionListCount(ctx, resourceServer.ID, nil, "")
	if err != nil {
		return nil, rs.permissionListingError(ctx, resourceServer.ID, err)
	}
	permissions := []string{}
	if actionCount > 0 {
		actions, err := rs.resourceStore.GetActionList(ctx, resourceServer.ID, nil, "", actionCount, 0)
		if err != nil {
			return nil, rs.permissionListingError(ctx, resourceServer.ID, err)
		}
		for _, action := range actions {
			permissions = append(permissions, action.Permission)
		}
	}

	rootCount, err := rs.resourceStore.GetResourceListCountByParent(ctx, resourceServer.ID, nil)
	if err != nil {
		return nil, rs.permissionListingError(ctx, resourceServer.ID, err)
	}
	if rootCount > 0 {
		roots, err := rs.resourceStore.GetResourceListByParent(ctx, resourceServer.ID, nil, rootCount, 0)
		if err != nil {
			return nil, rs.permissionListingError(ctx, resourceServer.ID, err)
		}
		rootPermissions := make([]string, 0, len(roots))
		for _, root := range roots {
			rootPermissions = append(rootPermissions, root.Permission)
		}
		// The delimiter brings in every resource and action beneath each top-level resource.
		covered, err := rs.resourceStore.GetDeclaredPermissions(
			ctx, resourceServer.ID, rootPermissions, resourceServer.Delimiter)
		if err != nil {
			return nil, rs.permissionListingError(ctx, resourceServer.ID, err)
		}
		permissions = append(permissions, covered...)
	}
	slices.Sort(permissions)
	return slices.Compact(permissions), nil
}

// permissionListingError answers a failure to list a resource server's permissions.
func (rs *resourceService) permissionListingError(
	ctx context.Context, resourceServerID string, err error,
) *tidcommon.ServiceError {
	if errors.Is(err, errResultLimitExceededInCompositeMode) {
		return &ErrResultLimitExceededInCompositeMode
	}
	rs.logger.Error(ctx, "Failed to list the permissions of a resource server",
		log.String("resourceServerID", resourceServerID), log.Error(err))
	return &tidcommon.InternalServerError
}

// refuseSharingWrite refuses a sharing write the resource server's store mode or origin does not allow. When
// resource servers load from files only, all their sharing is declared there. Otherwise the owner's own
// policies of a declared resource server come from its file, and those of one a control plane deployed come
// from the deploy; reshares by the units it reaches stay theirs to manage.
func (rs *resourceService) refuseSharingWrite(
	ctx context.Context, resourceServerID string, ownerIssued bool,
) *tidcommon.ServiceError {
	if getResourceStoreMode() == serverconst.StoreModeDeclarative {
		return ErrorImmutableResourceServer.WithParams(map[string]string{"id": resourceServerID})
	}
	if !ownerIssued {
		return nil
	}
	return rs.refuseImmutable(ctx, resourceServerID)
}

// requireSharing resolves the resource server a sharing call names and returns its owning organization unit,
// so an unknown resource server answers as one rather than as a sharing failure. It reads the resource server
// without the caller's authorization, because a sharing call is authorized against the organization unit
// whose decision it concerns, which need not be the resource server's own.
func (rs *resourceService) requireSharing(
	ctx context.Context, resourceServerID string,
) (string, *tidcommon.ServiceError) {
	resourceServer, svcErr := rs.getResourceServer(ctx, resourceServerID)
	if svcErr != nil {
		return "", svcErr
	}
	return resourceServer.OUID, nil
}

// requireOwnPolicy fetches a policy and refuses one belonging to another resource. Without it a policy id
// alone would reach any policy in the deployment through any resource server's path.
func (rs *resourceService) requireOwnPolicy(
	ctx context.Context, resourceServerID, policyID string,
) (string, sharing.Policy, *tidcommon.ServiceError) {
	owningOUID, svcErr := rs.requireSharing(ctx, resourceServerID)
	if svcErr != nil {
		return "", sharing.Policy{}, svcErr
	}
	policy, svcErr := rs.sharingService.GetPolicy(ctx, policyID)
	if svcErr != nil {
		return "", sharing.Policy{}, translateSharingError(svcErr)
	}
	if policy.ResourceType != ResourceServerSharingType || policy.ResourceID != resourceServerID {
		return "", sharing.Policy{}, &ErrorSharingPolicyNotFound
	}
	return owningOUID, policy, nil
}

// requireResourceServerMovable refuses to move a shared resource server to another organization unit or
// project: its policies were issued against that unit and project.
func (rs *resourceService) requireResourceServerMovable(
	ctx context.Context, resourceServerID string, from, to *providers.ResourceServer,
) *tidcommon.ServiceError {
	if from.OUID == to.OUID && from.ProjectID == to.ProjectID {
		return nil
	}
	policies, svcErr := rs.sharingService.ListPolicies(ctx, ResourceServerSharingType, resourceServerID)
	if svcErr != nil {
		return translateSharingError(svcErr)
	}
	if len(policies) > 0 {
		return &ErrorSharedResourceServerCannotMove
	}
	if from.OUID != to.OUID {
		return rs.refuseMoveWithDependencies(ctx, resourceServerID, from.OUID)
	}
	return nil
}

// publishSharingPolicyEvent publishes the audit event of an attempt on a resource server's sharing policy:
// the policy is the target and the resource server the subject. Reshares the framework re-narrows or removes
// beneath a changed policy write no event of their own.
func (rs *resourceService) publishSharingPolicyEvent(ctx context.Context, name string, action audit.Action,
	resourceServerID, policyID string, svcErr *tidcommon.ServiceError) {
	// A failed attempt keeps the IDs the caller sent, as evidence of what was probed.
	target := audit.Ref{Type: audit.TargetTypeResourceServerSharingPolicy, ID: policyID}
	subject := audit.Ref{Type: audit.TargetTypeResourceServer, ID: resourceServerID}
	eventbus.TryPublish(ctx, rs.bus, eventbus.NewEvent(ctx, name).With(
		audit.ChangePayloadWithSubject(ctx, target, subject, action, svcErr)))
}
