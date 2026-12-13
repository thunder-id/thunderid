// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"context"
	"fmt"
	"net/http"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/agent"
	"github.com/thunder-id/thunderid/internal/application"
	"github.com/thunder-id/thunderid/internal/attributeverification"
	authzdetailmgt "github.com/thunder-id/thunderid/internal/authzdetail/mgt"
	"github.com/thunder-id/thunderid/internal/capability"
	"github.com/thunder-id/thunderid/internal/cert"
	"github.com/thunder-id/thunderid/internal/cimd"
	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	layoutmgt "github.com/thunder-id/thunderid/internal/design/layout/mgt"
	thememgt "github.com/thunder-id/thunderid/internal/design/theme/mgt"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	flowcore "github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/flow/graphbuilder"
	"github.com/thunder-id/thunderid/internal/flow/interceptor"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	flowsession "github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/gateway"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundclientconfig "github.com/thunder-id/thunderid/internal/inboundclient/config"
	"github.com/thunder-id/thunderid/internal/notification"
	notificationconfig "github.com/thunder-id/thunderid/internal/notification/config"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/project"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/cors"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/csp"
	dbprovider "github.com/thunder-id/thunderid/internal/system/database/provider"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/export"
	healthcheckservice "github.com/thunder-id/thunderid/internal/system/healthcheck/service"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	i18nmgt "github.com/thunder-id/thunderid/internal/system/i18n/mgt"
	"github.com/thunder-id/thunderid/internal/system/importer"
	"github.com/thunder-id/thunderid/internal/system/jose"
	joseconfig "github.com/thunder-id/thunderid/internal/system/jose/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/kmprovider"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm/pki"
	"github.com/thunder-id/thunderid/internal/system/mcp"
	"github.com/thunder-id/thunderid/internal/system/observability"
	"github.com/thunder-id/thunderid/internal/system/services"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/presentation"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// controlPlaneServices holds what NewControlPlane keeps from building the services: what the Control Plane
// serves, what its middleware needs, and what Shutdown flushes and stops.
type controlPlaneServices struct {
	jwtService       jwt.JWTServiceInterface
	runtimeCryptoSvc kmprovider.RuntimeCryptoProvider
	mcpServer        *mcpsdk.Server
	gatewayStopper   gateway.StopperInterface
	// changeCapture captures the configuration as the current version after each change to it. It wraps the
	// routes inside the middleware, and Shutdown flushes it while the stores are still open.
	changeCapture    *gateway.ChangeCapture
	observabilitySvc observability.ObservabilityServiceInterface
	importService    importer.ImportServiceInterface
}

// registerControlPlaneServices builds every service cmd/cpserver builds, registers their routes on mux, and
// returns what the Control Plane keeps. It is copied from cmd/cpserver/servicemanager.go, as services.go is
// copied from cmd/server (design decision 3, limitation L11): when that file changes, check whether this one
// needs the same change.
// nolint:gocyclo // Copied from cmd/cpserver's registerServices: its length is proportional to the number of
// services, and almost every branch is an early exit.
func registerControlPlaneServices(mux *http.ServeMux, cacheManager cache.CacheManagerInterface,
	auditBus eventbus.EventBusInterface) (*controlPlaneServices, error) {
	// Service registration runs during application startup, outside any request.
	ctx := context.Background()

	// Load the server's private key. Here this signs the management API surface's JWTs and provides
	// the config-at-rest encryption key; it issues no end-user access or ID tokens, which are a data
	// plane responsibility.
	pkiService, err := pki.Initialize()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize certificate service: %w", err)
	}

	runtimeCryptoSvc, configCryptoSvc, err := kmprovider.Initialize(pkiService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize key manager provider: %w", err)
	}
	// Inject the ConfigCryptoProvider into cmodels. This breaks the import cycle that would
	// arise if cmodels were to directly import the kmprovider/defaultkm package.
	cmodels.SetConfigCryptoProvider(configCryptoSvc)

	runtime := config.GetServerRuntime()
	joseCfg := joseconfig.Config{
		Issuer:         runtime.Config.JWT.Issuer,
		ValidityPeriod: runtime.Config.JWT.ValidityPeriod,
		Audience:       runtime.Config.JWT.Audience,
		PreferredKeyID: runtime.Config.JWT.PreferredKeyID,
		Leeway:         runtime.Config.JWT.Leeway,
		JWKSCacheTTL:   time.Duration(runtime.Config.Server.SecurityConfig.JWKSCacheTTL) * time.Second,
	}
	// Calls to destinations an administrator configures, such as identity providers' JWKS and
	// notification providers, go through clients from this factory, which refuse private addresses
	// unless the deployment allows them. Calls to destinations a client names, such as its JWKS URI or
	// metadata document, go through strictOutboundClients, which always refuse them.
	outboundClients := httpservice.Initialize(runtime.Config.Server.AllowPrivateAddresses)
	strictOutboundClients := httpservice.Initialize(false)

	jwtService, jweService, err := jose.Initialize(runtimeCryptoSvc, joseCfg, outboundClients, strictOutboundClients)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize JOSE services: %w", err)
	}

	observabilitySvc := observability.Initialize(config.GetServerRuntime().Config.Observability)

	// Initialize MCP server early so packages initializing below can register tools.
	// Route mounting (mcp.Initialize) happens later in main(), once the token-revocation enforcer
	// exists - mcp.DefaultGuard needs it to reject revoked tokens the same way the REST gate does.
	mcpServer := mcp.NewServer()

	changeCapture := gateway.NewChangeCapture()

	// List to collect exporters from each package
	var exporters []declarativeresource.ResourceExporter

	// The services that write a resource whose export refers to a value hand it here, so the value
	// reaches the default gateway's store under the name the export refers to it by. It is bound to the
	// export and the gateways once both exist below, since the export is built from these services.
	valueCapture := gateway.NewValueCapture()

	// A control plane token names the business organization unit that selects the deployment, not an
	// organization unit of this plane, so every caller acts across the whole deployment.
	ouAuthzService, err := sysauthz.InitializeDeploymentBoundedAuthorization()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize system authorization service: %w", err)
	}

	// Initialize i18n service for internationalization support.
	i18nService, i18nExporter, err := i18nmgt.Initialize(mux, config.GetServerRuntime().Config.Translation,
		ouAuthzService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize i18n service: %w", err)
	}
	exporters = append(exporters, i18nExporter)

	ouService, ouHierarchyResolver, ouEnumerator, ouExporter, err := ou.Initialize(
		mux, mcpServer, cacheManager, ouAuthzService, true, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize OrganizationUnitService: %w", err)
	}
	exporters = append(exporters, ouExporter)

	// Complete the two-phase initialization: inject the OU hierarchy resolver into the
	// authz service now that the ou package is ready.
	ouAuthzService.SetOUHierarchyResolver(ouHierarchyResolver)

	// Initialized ahead of the resource types it shares, because each registers itself on startup.
	sharingService, err := sharing.Initialize(cacheManager, ouHierarchyResolver, ouEnumerator,
		runtime.Config.ResourceSharing.AllowChildOUCrossTreeSharing)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize SharingService: %w", err)
	}

	hashCfg, err := buildHashConfig()
	if err != nil {
		return nil, fmt.Errorf("failed to build HashService config: %w", err)
	}
	hashService, err := cryptolib.Initialize(hashCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize HashService: %w", err)
	}

	entityTypeService, entityTypeExporter, agentTypeExporter, err := entitytype.Initialize(
		mux, mcpServer, cacheManager, ouService, ouAuthzService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize EntityTypeService: %w", err)
	}
	exporters = append(exporters, entityTypeExporter)
	exporters = append(exporters, agentTypeExporter)

	entityService, err := entity.Initialize(cacheManager, hashService, entityTypeService, ouService,
		sharingService, observabilitySvc)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize EntityService: %w", err)
	}

	projectService, projectExporter, err := project.Initialize(mux, mcpServer, ouService, entityService,
		auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize ProjectService: %w", err)
	}
	ouService.SetProjectChecker(projectService)
	projectService.AddResourceCheck(ouService.ProjectHasOrganizationUnits)
	exporters = append(exporters, projectExporter)

	entityProvider := entityprovider.InitializeEntityProvider(entityService, ouAuthzService)

	attributeVerificationService := attributeverification.Initialize(entityService, entityTypeService,
		observabilitySvc, ouAuthzService)

	// The accountAccess handler is built over the deployment policy, which must be valid on its own.
	governanceCfg := identitygovernance.FromServerRuntime()
	err = governanceCfg.Validate()
	if err != nil {
		return nil, fmt.Errorf("invalid account_access configuration: %w", err)
	}

	authZENPDPService, err := authzenpdp.Initialize(runtime.Config.AuthZENPDP, entityTypeService, ouService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize AuthZENPDPService: %w", err)
	}

	resourceService, resourceExporter, err := resource.Initialize(mux, ouService, authZENPDPService, valueCapture,
		projectService, auditBus, ouAuthzService, sharingService, resource.KeepingValueReferences())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize Resource Service: %w", err)
	}
	projectService.AddResourceCheck(resourceService.ProjectHasResourceServers)
	exporters = append(exporters, resourceExporter)

	// Initialize authorization details type management.
	authzDetailMgtService, authzDetailExporter, err := authzdetailmgt.Initialize(
		mux, mcpServer, valueCapture, ouAuthzService, projectService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize AuthorizationDetailMgtService: %w", err)
	}
	exporters = append(exporters, authzDetailExporter)
	projectService.AddResourceCheck(authzDetailMgtService.ProjectHasAuthorizationDetailTypes)

	// Notification: only the sender-management (CRUD) service and the notification section handler are
	// kept. The OTP and sender runtime services this returns are data plane concerns and are dropped.
	notifSenderMgtSvc, _, _, notificationConfigHandler, err :=
		notification.Initialize(jwtService, notificationconfig.FromServerRuntime(), ouService, auditBus,
			outboundClients)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize NotificationService: %w", err)
	}

	// Create the flow server-config handler early so it can be registered before serverconfig is
	// initialized. The handle-existence validator is injected in a second phase after flowMgtService
	// is available.
	flowConfigHandler := flowmgt.NewFlowConfigHandler()

	// Server-wide configuration handlers. Every portable section is authored here and exported, the SSO
	// session timeouts and the account access policy included, though this server runs neither.
	flowConfig := flowconfig.FromServerRuntime()
	serverConfigHandlers := map[serverconfig.ConfigName]serverconfig.ServerConfigHandlerInterface{
		serverconfig.ConfigNameCORS:                  cors.OriginHandler{},
		serverconfig.ConfigNameDefaultResourceServer: resource.NewDefaultResourceServerConfigHandler(resourceService),
		serverconfig.ConfigNameSession:               flowsession.InitializeConfigHandler(flowConfig),
		serverconfig.ConfigNameFlow:                  flowConfigHandler,
		serverconfig.ConfigNameCSP:                   csp.PolicyHandler{},
		serverconfig.ConfigNameAccountAccess:         identitygovernance.NewAccountAccessHandler(governanceCfg),
		serverconfig.ConfigNameNotification:          notificationConfigHandler,
		serverconfig.ConfigNameGateway:               gateway.NewSettingsConfigHandler(),
	}
	serverConfigService, serverConfigExporter, err := serverconfig.Initialize(mux, cacheManager, serverConfigHandlers,
		observabilitySvc, auditBus, ouAuthzService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize server config service: %w", err)
	}
	exporters = append(exporters, serverConfigExporter)

	// CORS origins come from the server-config cors section.
	cors.InitializeDynamicMatcher(serverConfigService)

	// The security-headers middleware reads the deny-first CSP policy from the server-config csp section.
	csp.InitializeConfigReader(serverConfigService)

	// Identity governance derives the status management reads report. The Control Plane sends no lock
	// email.
	governanceService, _, err := identitygovernance.Initialize(dbprovider.GetDBProvider(), entityService,
		serverConfigService, governanceCfg, nil, ouAuthzService, observabilitySvc, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize IdentityGovernanceService: %w", err)
	}

	userService, ouUserResolver, userExporter, err := user.Initialize(
		mux, entityService, ouService, entityTypeService, ouAuthzService, governanceService,
		attributeVerificationService, sharingService, valueCapture, auditBus, projectService,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize UserService: %w", err)
	}
	exporters = append(exporters, userExporter)

	groupService, ouGroupResolver, groupExporter, err := group.Initialize(
		mux, dbprovider.GetDBProvider(), ouService, entityService, entityTypeService, ouAuthzService,
		sharingService, auditBus, projectService,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize GroupService: %w", err)
	}
	projectService.AddResourceCheck(groupService.ProjectHasGroups)
	exporters = append(exporters, groupExporter)

	httpConnectionService, err := httpconnection.Initialize(runtime.Config.HTTPConnection, ouService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize HTTPConnectionService: %w", err)
	}

	roleService, roleAssignmentService, ouRoleResolver, roleExporter, err := role.Initialize(
		mux, entityService, groupService, ouService, resourceService, entityTypeService, ouAuthzService,
		sharingService, auditBus, projectService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize RoleService: %w", err)
	}
	projectService.AddResourceCheck(roleService.ProjectHasRoles)
	// The control plane runs no flows, so the role and group tools write removals directly.
	role.RegisterMCPTools(mcpServer, roleService, roleAssignmentService, resourceService, ouService, false)
	group.RegisterMCPTools(mcpServer, groupService, entityService, ouService, false)
	// The control plane creates users directly, so only this plane registers create_user.
	user.RegisterMCPTools(mcpServer, userService, entityService, entityTypeService, roleService, resourceService)
	user.RegisterCreateUserTool(mcpServer, userService, entityService, entityTypeService, ouService)
	exporters = append(exporters, roleExporter)

	// Two-phase initialization: inject user/group/role resolvers into OU service.
	ouService.SetOUUserResolver(ouUserResolver)
	ouService.SetOUGroupResolver(ouGroupResolver)
	ouService.SetOURoleResolver(ouRoleResolver)
	groupService.SetRoleAssignmentResolver(roleAssignmentService)

	// Two-phase initialization: user shares mandate roles through the role assignment service, which is built after
	// users. The declared shares' mandates wait for it.
	err = userService.SetRoleAssignmentService(ctx, roleAssignmentService)
	if err != nil {
		return nil, fmt.Errorf("failed to apply the roles declared user sharing policies mandate: %w", err)
	}

	// Complete the two-phase initialization of the privilege-escalation guard. The resolver spans
	// roles, groups, and entities, so it can only be built once all three are ready. Until it is
	// injected the guard fails closed, so this must not be skipped: granting a permission is
	// authoring, which this plane does, and without the resolver every such grant is refused.
	ouAuthzService.SetPermissionResolver(
		role.NewEffectivePermissionResolver(roleService, groupService, entityService, resourceService))

	idpService, err := idp.Initialize(
		cacheManager, entityTypeService, roleService, groupService, resourceService, ouService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize IDPService: %w", err)
	}

	notifTemplateSvc, _, notifTemplateExporter, err := notificationtemplate.Initialize(
		mux, cacheManager, ouService, ouAuthzService, i18nService, projectService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize NotificationTemplateService: %w", err)
	}
	projectService.AddResourceCheck(notifTemplateSvc.ProjectHasTemplates)
	exporters = append(exporters, notifTemplateExporter)

	// Register the /connections API as a thin layer over the identity-provider and
	// notification-sender management services.
	connectionExporter, ouDependencyProvider, httpConnectionWriter, err := connection.Initialize(
		mux, mcpServer, idpService, notifSenderMgtSvc, resourceService, authZENPDPService, httpConnectionService,
		valueCapture, sharingService, ouAuthzService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize connection declarative resources: %w", err)
	}
	exporters = append(exporters, connectionExporter)

	// Verifiable-credential DEFINITION management. Presentation definitions and credential
	// configurations are authored here; the OpenID4VP verifier and OpenID4VCI issuer runtimes are
	// data plane concerns and are dropped.
	openid4vpDefSvc, vpDefExp, err := presentation.Initialize(mux, ouService, ouAuthzService, projectService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize presentation definition service: %w", err)
	}
	projectService.AddResourceCheck(openid4vpDefSvc.ProjectHasPresentationDefinitions)
	if vpDefExp != nil {
		exporters = append(exporters, vpDefExp)
	}

	openid4vciCredSvc, vciCredExp, err := credential.Initialize(mux, ouService, ouAuthzService, projectService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize credential configuration service: %w", err)
	}
	projectService.AddResourceCheck(openid4vciCredSvc.ProjectHasCredentialConfigurations)
	if vciCredExp != nil {
		exporters = append(exporters, vciCredExp)
	}

	// Flow MANAGEMENT: CRUD plus definition validation, with no execution behind it.
	flowFactory, execRegistry, interceptorRegistry, graphBuilder, err := initializeFlowValidation(cacheManager,
		flowConfig)
	if err != nil {
		return nil, err
	}

	flowMgtService, flowMgtExporter, err := flowmgt.Initialize(
		mux, mcpServer, cacheManager, flowFactory, execRegistry, interceptorRegistry, graphBuilder,
		serverConfigService, ouService, notifTemplateSvc, httpConnectionService, flowConfigHandler, idpService,
		groupService, roleService, false, sharingService, auditBus, projectService, ouAuthzService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize FlowMgtService: %w", err)
	}
	projectService.AddResourceCheck(flowMgtService.ProjectHasFlows)

	exporters = append(exporters, flowMgtExporter)

	certservice, err := cert.Initialize(cacheManager, dbprovider.GetDBProvider())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize CertificateService: %w", err)
	}

	themeMgtService, themeExporter, err := thememgt.Initialize(mux, mcpServer, auditBus, projectService, ouAuthzService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize ThemeMgtService: %w", err)
	}
	projectService.AddResourceCheck(themeMgtService.ProjectHasThemes)
	exporters = append(exporters, themeExporter)

	layoutMgtService, layoutExporter, err := layoutmgt.Initialize(mux, auditBus, projectService, ouAuthzService)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize LayoutMgtService: %w", err)
	}
	projectService.AddResourceCheck(layoutMgtService.ProjectHasLayouts)
	exporters = append(exporters, layoutExporter)

	cimdService := cimd.Initialize(mux, strictOutboundClients)
	inboundClientService, err := inboundclient.Initialize(
		cacheManager, certservice, entityProvider,
		themeMgtService, layoutMgtService, flowMgtService, entityTypeService, runtimeCryptoSvc, jweService,
		cimdService, nil, nil, inboundclientconfig.FromServerRuntime(), inboundclient.KeepingValueReferences())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize InboundClientService: %w", err)
	}

	// TODO: Remove entityService dependency after finalizing declarative resource loading pattern
	// The artifact lifetime resolver is nil: it only bounds how long a revoked token stays on the
	// deny list, and this plane issues and revokes no tokens. application treats nil as "no opinion".
	applicationService, applicationExporter, err := application.Initialize(
		mux, mcpServer, entityService, inboundClientService, ouService, i18nService,
		runtimeCryptoSvc, serverConfigService, nil, sharingService, ouAuthzService, valueCapture,
		governanceService, projectService, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize ApplicationService: %w", err)
	}
	exporters = append(exporters, applicationExporter)

	agentService, agentExporter, err := agent.Initialize(mux, mcpServer, entityService, sharingService,
		inboundClientService, ouService, roleService, resourceService, flowMgtService, ouAuthzService,
		governanceService, valueCapture, entityTypeService, dbprovider.GetDBProvider(), observabilitySvc,
		projectService, auditBus, nil, nil, agent.KeepingValueReferences())
	if err != nil {
		return nil, fmt.Errorf("failed to initialize AgentService: %w", err)
	}
	exporters = append(exporters, agentExporter)
	// The application and agent services decide whether an entity's client secret may be regenerated.
	entityService.RegisterClientSecretHolder(providers.EntityCategoryApp, applicationService)
	entityService.RegisterClientSecretHolder(providers.EntityCategoryAgent, agentService)
	// The control plane creates agents directly. The data plane creates them through its agent
	// onboarding flow instead, which onboard_agents runs, so only this plane registers onboard_agent.
	agent.RegisterOnboardAgentTool(mcpServer, agentService, entityService, entityTypeService, flowMgtService)

	// Wire the dependency registry into the consuming services (two-phase init to avoid cyclic
	// imports). flowMgtService is both a consumer and a provider: it reports which flows reference an
	// identity provider, notification sender or HTTP connection. Every consumer and provider here is
	// a management service.
	registerDependencyRegistry(dependencyConsumers{
		theme:          themeMgtService,
		layout:         layoutMgtService,
		flow:           flowMgtService,
		user:           userService,
		idp:            idpService,
		notifSender:    notifSenderMgtSvc,
		application:    applicationService,
		agent:          agentService,
		group:          groupService,
		ou:             ouService,
		resource:       resourceService,
		notifTemplate:  notifTemplateSvc,
		httpConnection: httpConnectionService,
		entityType:     entityTypeService,
		governance:     governanceService,
	}, applicationService, agentService, flowMgtService, roleAssignmentService, roleService,
		groupService, ouService, ouUserResolver, ouGroupResolver, entityTypeService, resourceService,
		sharingService, notifTemplateSvc, ouDependencyProvider, openid4vpDefSvc, openid4vciCredSvc)

	// Capabilities are answered by the authorization service the management APIs use.
	capability.Initialize(mux, ouAuthzService)

	// Initialize export service with collected exporters
	// This plane authors configuration and does not hold the values it refers to, so an export
	// carries references naming where each value lives rather than the values themselves.
	exportService, err := export.Initialize(mux, exporters, export.ValueReferences, auditBus)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize export service: %w", err)
	}

	// The gateways this control plane administers. Registration is bounded by gateway.max_gateways,
	// which is one unless a deployment raises it.
	gatewayService, gatewayStopper, err := gateway.Initialize(mux, mcpServer, exportService, valueCapture, exporters,
		changeCapture, serverConfigService, projectService, auditBus, outboundClients,
		httpservice.Initialize(runtime.Config.Gateway.AllowPrivateAddresses))
	if err != nil {
		return nil, fmt.Errorf("failed to initialize gateway service: %w", err)
	}

	// Initialize import service
	importService, err := importer.Initialize(
		mux,
		applicationService,
		idpService,
		notifSenderMgtSvc,
		flowMgtService,
		ouService,
		entityTypeService,
		roleService,
		roleAssignmentService,
		groupService,
		resourceService,
		themeMgtService,
		layoutMgtService,
		userService,
		i18nService,
		agentService,
		openid4vpDefSvc,
		openid4vciCredSvc,
		serverConfigService,
		gatewayService,
		notifTemplateSvc,
		authZENPDPService,
		sharingService,
		authzDetailMgtService,
		httpConnectionWriter,
		// Declared projects are imported.
		projectService,
		// A control plane keeps configuration as references and holds no values, so none are resolved.
		nil,
		auditBus,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize import service: %w", err)
	}
	importer.RegisterMCPTools(mcpServer, importService)
	export.RegisterMCPTools(mcpServer, exportService)

	// Register the health service.
	healthSvc := healthcheckservice.Initialize(dbprovider.GetDBProvider(), dbprovider.GetRedisProvider())
	services.NewHealthCheckService(mux, healthSvc)

	return &controlPlaneServices{
		jwtService:       jwtService,
		runtimeCryptoSvc: runtimeCryptoSvc,
		mcpServer:        mcpServer,
		gatewayStopper:   gatewayStopper,
		changeCapture:    changeCapture,
		observabilitySvc: observabilitySvc,
		importService:    importService,
	}, nil
}

// initializeFlowValidation builds the flow services needed to validate a flow definition, without
// an execution engine behind them. The executor registry is the static catalog from
// flow/executormeta rather than the live registry, so no executor is constructed.
func initializeFlowValidation(cacheManager cache.CacheManagerInterface, flowConfig flowconfig.Config) (
	flowcore.FlowFactoryInterface, flowcore.ExecutorMetadataProvider, interceptor.InterceptorRegistryInterface,
	graphbuilder.GraphBuilderInterface, error) {
	flowFactory, graphCache := flowcore.Initialize(cacheManager)

	execRegistry, err := executormeta.NewRegistry(flowConfig.Flow.Executors)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("failed to build the executor metadata registry: %w", err)
	}

	interceptorRegistry, err := interceptor.Initialize(interceptor.InterceptorDependencies{
		FlowFactory: flowFactory,
	}, flowConfig.Flow)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("failed to initialize Interceptor registry: %w", err)
	}

	graphBuilder := graphbuilder.Initialize(flowFactory, execRegistry, interceptorRegistry, graphCache)

	return flowFactory, execRegistry, interceptorRegistry, graphBuilder, nil
}
