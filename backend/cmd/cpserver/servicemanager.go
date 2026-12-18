// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package main is the Control Plane (CP) server entry point. It registers only the management
// services: the resource CRUD APIs, the persistence behind them, and management-time validation.
//
// Runtime components are deliberately absent: no OAuth2/OIDC token issuance, no login or
// registration, no flow execution, no authorization evaluation, and no verifiable-credential
// issuance or verification. Anything present in cmd/server/servicemanager.go but absent here is a
// data plane concern that this build drops.
//
// Flow definitions are still validated, from the static executor catalog in flow/executormeta
// rather than from a live executor registry, so the executors and the services they need are never
// constructed or linked.
package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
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
	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/openid4vc/projectsettings"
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
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/mcp"
	"github.com/thunder-id/thunderid/internal/system/observability"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/services"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/presentation"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// observabilitySvc is the observability service instance. This is used for graceful shutdown.
var observabilitySvc observability.ObservabilityServiceInterface

// registerServices registers the Control Plane management services with the provided HTTP
// multiplexer, with the services that audit what they change publishing on auditBus. It also returns
// the import service so the bootstrap subcommand can create default resources in-process through the
// same service instances.
// nolint:gocyclo // This is the main service registration function, so its length is expected to be proportional
// to the number of services. Eventhough it has many branching statements, almost all are early exits so cognitive
// complexity is low.
func registerServices(mux *http.ServeMux, cacheManager cache.CacheManagerInterface,
	auditBus eventbus.EventBusInterface) (
	jwt.JWTServiceInterface, kmprovider.RuntimeCryptoProvider, importer.ImportServiceInterface,
	*mcpsdk.Server, gateway.StopperInterface) {
	logger := log.GetLogger()

	// Service registration runs during application startup, outside any request.
	ctx := context.Background()

	// Load the server's private key. Here this signs the management API surface's JWTs and provides
	// the config-at-rest encryption key; it issues no end-user access or ID tokens, which are a data
	// plane responsibility.
	pkiService, err := pki.Initialize()
	fatalOnError(ctx, logger, err, "Failed to initialize certificate service")

	runtimeCryptoSvc, configCryptoSvc, err := kmprovider.Initialize(pkiService)
	fatalOnError(ctx, logger, err, "Failed to initialize key manager provider")
	// Inject the ConfigCryptoProvider into cmodels. This breaks the import cycle that would
	// arise if cmodels were to directly import the kmprovider/defaultkm package.
	cmodels.SetConfigCryptoProvider(configCryptoSvc)

	runtime := config.GetServerRuntime()
	joseCfg := joseconfig.Config{
		Issuer:                  runtime.Config.JWT.Issuer,
		ValidityPeriod:          runtime.Config.JWT.ValidityPeriod,
		Audience:                runtime.Config.JWT.Audience,
		PreferredKeyID:          runtime.Config.JWT.PreferredKeyID,
		Leeway:                  runtime.Config.JWT.Leeway,
		JWKSCacheTTL:            time.Duration(runtime.Config.Server.SecurityConfig.JWKSCacheTTL) * time.Second,
		TrustedIssuerCACertFile: runtime.Config.Server.SecurityConfig.TrustedIssuer.CACertFile,
	}
	// Calls to destinations an administrator configures, such as identity providers' JWKS and
	// notification providers, go through clients from this factory, which refuse private addresses
	// unless the deployment allows them. Calls to destinations a client names, such as its JWKS URI or
	// metadata document, go through strictOutboundClients, which always refuse them.
	outboundClients := httpservice.Initialize(runtime.Config.Server.AllowPrivateAddresses)
	strictOutboundClients := httpservice.Initialize(false)

	jwtService, jweService, err := jose.Initialize(runtimeCryptoSvc, joseCfg, outboundClients, strictOutboundClients)
	fatalOnError(ctx, logger, err, "Failed to initialize JOSE services")

	observabilitySvc = observability.Initialize(config.GetServerRuntime().Config.Observability)

	// Initialize MCP server early so packages initializing below can register tools.
	// Route mounting (mcp.Initialize) happens later in main(), once the token-revocation enforcer
	// exists - mcp.DefaultGuard needs it to reject revoked tokens the same way the REST gate does.
	mcpServer := mcp.NewServer()

	// List to collect exporters from each package
	var exporters []declarativeresource.ResourceExporter

	// The services that write a resource whose export refers to a value hand it here, so the value
	// reaches the default gateway's store under the name the export refers to it by. It is bound to the
	// export and the gateways once both exist below, since the export is built from these services.
	valueCapture := gateway.NewValueCapture()

	// A control plane token names the business organization unit that selects the deployment, not an
	// organization unit of this plane, so every caller acts across the whole deployment.
	ouAuthzService, err := sysauthz.InitializeDeploymentBoundedAuthorization()
	fatalOnError(ctx, logger, err, "Failed to initialize system authorization service")

	// Initialize i18n service for internationalization support.
	i18nService, i18nExporter, err := i18nmgt.Initialize(mux, config.GetServerRuntime().Config.Translation,
		ouAuthzService)
	fatalOnError(ctx, logger, err, "Failed to initialize i18n service")
	exporters = append(exporters, i18nExporter)

	// Read once and handed to each service that keeps a resource type in a project.
	projectsRequired := runtime.Config.Project.Required

	ouService, ouHierarchyResolver, ouEnumerator, ouExporter, err := ou.Initialize(
		mux, mcpServer, cacheManager, ouAuthzService, true, projectsRequired, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize OrganizationUnitService")
	exporters = append(exporters, ouExporter)

	// Complete the two-phase initialization: inject the OU hierarchy resolver into the
	// authz service now that the ou package is ready.
	ouAuthzService.SetOUHierarchyResolver(ouHierarchyResolver)

	// Initialized ahead of the resource types it shares, because each registers itself on startup.
	sharingService, err := sharing.Initialize(cacheManager, ouHierarchyResolver, ouEnumerator,
		runtime.Config.ResourceSharing.AllowChildOUCrossTreeSharing)
	fatalOnError(ctx, logger, err, "Failed to initialize SharingService")

	hashCfg, err := buildHashConfig()
	fatalOnError(ctx, logger, err, "Failed to build HashService config")
	hashService, err := cryptolib.Initialize(hashCfg)
	fatalOnError(ctx, logger, err, "Failed to initialize HashService")

	entityTypeService, entityTypeExporter, agentTypeExporter, err := entitytype.Initialize(
		mux, mcpServer, cacheManager, ouService, ouAuthzService, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize EntityTypeService")
	exporters = append(exporters, entityTypeExporter)
	exporters = append(exporters, agentTypeExporter)

	entityService, err := entity.Initialize(cacheManager, hashService, entityTypeService, ouService,
		sharingService, observabilitySvc)
	fatalOnError(ctx, logger, err, "Failed to initialize EntityService")

	projectService, projectExporter, err := project.Initialize(mux, mcpServer, ouService, entityService,
		auditBus, projectsRequired)
	fatalOnError(ctx, logger, err, "Failed to initialize ProjectService")
	ouService.SetProjectChecker(projectService)
	projectService.AddResourceCheck(security.ResourceTypeOU, ouService.ProjectHasOrganizationUnits)
	exporters = append(exporters, projectExporter)

	entityProvider := entityprovider.InitializeEntityProvider(entityService, ouAuthzService)

	attributeVerificationService := attributeverification.Initialize(entityService, entityTypeService,
		observabilitySvc, ouAuthzService)

	// The accountAccess handler is built over the deployment policy, which must be valid on its own.
	governanceCfg := identitygovernance.FromServerRuntime()
	err = governanceCfg.Validate()
	fatalOnError(ctx, logger, err, "Invalid account_access configuration")

	authZENPDPService, err := authzenpdp.Initialize(runtime.Config.AuthZENPDP, entityTypeService, ouService, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize AuthZENPDPService")

	resourceService, resourceExporter, err := resource.Initialize(mux, ouService, authZENPDPService, valueCapture,
		projectService, auditBus, ouAuthzService, sharingService, resource.KeepingValueReferences())
	fatalOnError(ctx, logger, err, "Failed to initialize Resource Service")
	projectService.AddResourceCheck(security.ResourceTypeResourceServer, resourceService.ProjectHasResourceServers)
	exporters = append(exporters, resourceExporter)

	// Initialize authorization details type management.
	authzDetailMgtService, authzDetailExporter, err := authzdetailmgt.Initialize(
		mux, mcpServer, valueCapture, ouAuthzService, projectService, projectsRequired)
	fatalOnError(ctx, logger, err, "Failed to initialize AuthorizationDetailMgtService")
	exporters = append(exporters, authzDetailExporter)
	projectService.AddResourceCheck(security.ResourceTypeAuthorizationDetailType,
		authzDetailMgtService.ProjectHasAuthorizationDetailTypes)

	// Notification: only the sender-management (CRUD) service and the notification section handler are
	// kept. The OTP and sender runtime services this returns are data plane concerns and are dropped.
	notifSenderMgtSvc, _, _, notificationConfigHandler, err :=
		notification.Initialize(jwtService, notificationconfig.FromServerRuntime(), ouService, auditBus,
			outboundClients)
	fatalOnError(ctx, logger, err, "Failed to initialize NotificationService")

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
		serverconfig.ConfigNameGateway:               gateway.NewSettingsConfigHandler(runtime.Config.Gateway),
		serverconfig.ConfigNameOpenID4VC:             openid4vc.NewHandler(openid4vc.BaseFrom(&runtime.Config)),
	}
	serverConfigService, serverConfigExporter, err := serverconfig.Initialize(mux, cacheManager, serverConfigHandlers,
		observabilitySvc, auditBus, ouAuthzService)
	fatalOnError(ctx, logger, err, "Failed to initialize server config service")
	exporters = append(exporters, serverConfigExporter)

	// CORS origins come from the server-config cors section.
	cors.InitializeDynamicMatcher(serverConfigService)

	// The security-headers middleware reads the deny-first CSP policy from the server-config csp section.
	csp.InitializeConfigReader(serverConfigService)

	// Identity governance derives the status management reads report. The Control Plane sends no lock
	// email.
	governanceService, _, err := identitygovernance.Initialize(dbprovider.GetDBProvider(), entityService,
		serverConfigService, governanceCfg, nil, ouAuthzService, observabilitySvc, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize IdentityGovernanceService")

	userService, ouUserResolver, userExporter, err := user.Initialize(
		mux, entityService, ouService, entityTypeService, ouAuthzService, governanceService,
		attributeVerificationService, sharingService, valueCapture, auditBus, projectService,
	)
	fatalOnError(ctx, logger, err, "Failed to initialize UserService")
	exporters = append(exporters, userExporter)

	groupService, ouGroupResolver, groupExporter, err := group.Initialize(
		mux, dbprovider.GetDBProvider(), ouService, entityService, entityTypeService, ouAuthzService,
		sharingService, auditBus, projectService,
	)
	fatalOnError(ctx, logger, err, "Failed to initialize GroupService")
	projectService.AddResourceCheck(security.ResourceTypeGroup, groupService.ProjectHasGroups)
	exporters = append(exporters, groupExporter)

	httpConnectionService, err := httpconnection.Initialize(runtime.Config.HTTPConnection, ouService, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize HTTPConnectionService")

	roleService, roleAssignmentService, ouRoleResolver, roleExporter, err := role.Initialize(
		mux, entityService, groupService, ouService, resourceService, entityTypeService, ouAuthzService,
		sharingService, auditBus, projectService)
	fatalOnError(ctx, logger, err, "Failed to initialize RoleService")
	projectService.AddResourceCheck(security.ResourceTypeRole, roleService.ProjectHasRoles)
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
	fatalOnError(ctx, logger, err, "Failed to apply the roles declared user sharing policies mandate")

	// Complete the two-phase initialization of the privilege-escalation guard. The resolver spans
	// roles, groups, and entities, so it can only be built once all three are ready. Until it is
	// injected the guard fails closed, so this must not be skipped: granting a permission is
	// authoring, which this plane does, and without the resolver every such grant is refused.
	ouAuthzService.SetPermissionResolver(
		role.NewEffectivePermissionResolver(roleService, groupService, entityService, resourceService))

	idpService, err := idp.Initialize(
		cacheManager, entityTypeService, roleService, groupService, resourceService, ouService, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize IDPService")

	notifTemplateSvc, _, notifTemplateExporter, err := notificationtemplate.Initialize(
		mux, cacheManager, ouService, ouAuthzService, i18nService, projectService, projectsRequired, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize NotificationTemplateService")
	projectService.AddResourceCheck(security.ResourceTypeNotificationTemplate, notifTemplateSvc.ProjectHasTemplates)
	exporters = append(exporters, notifTemplateExporter)

	// Register the /connections API as a thin layer over the identity-provider and
	// notification-sender management services.
	connectionExporter, ouDependencyProvider, httpConnectionWriter, err := connection.Initialize(
		mux, mcpServer, idpService, notifSenderMgtSvc, resourceService, authZENPDPService, httpConnectionService,
		valueCapture, sharingService, ouAuthzService, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize connection declarative resources")
	exporters = append(exporters, connectionExporter)

	// Verifiable-credential DEFINITION management. Presentation definitions and credential
	// configurations are authored here; the OpenID4VP verifier and OpenID4VCI issuer runtimes are
	// data plane concerns and are dropped.
	openid4vpDefSvc, vpDefExp, err := presentation.Initialize(
		mux, ouService, ouAuthzService, idpService, sharingService, projectService, projectsRequired)
	fatalOnError(ctx, logger, err, "Failed to initialize presentation definition service")
	projectService.AddResourceCheck(security.ResourceTypeVerifiableCredential,
		openid4vpDefSvc.ProjectHasPresentationDefinitions)
	if vpDefExp != nil {
		exporters = append(exporters, vpDefExp)
	}

	openid4vciCredSvc, vciCredExp, err := credential.Initialize(mux, ouService, ouAuthzService, projectService,
		projectsRequired)
	fatalOnError(ctx, logger, err, "Failed to initialize credential configuration service")
	projectService.AddResourceCheck(security.ResourceTypeVerifiableCredential,
		openid4vciCredSvc.ProjectHasCredentialConfigurations)
	if vciCredExp != nil {
		exporters = append(exporters, vciCredExp)
	}

	// Flow MANAGEMENT: CRUD plus definition validation, with no execution behind it.
	flowFactory, execRegistry, interceptorRegistry, graphBuilder := initializeFlowValidation(ctx, logger,
		cacheManager, flowConfig)

	flowMgtService, flowMgtExporter, err := flowmgt.Initialize(
		mux, mcpServer, cacheManager, flowFactory, execRegistry, interceptorRegistry, graphBuilder,
		serverConfigService, ouService, notifTemplateSvc, httpConnectionService, flowConfigHandler, idpService,
		groupService, roleService, false, sharingService, auditBus, projectService, projectsRequired,
		ouAuthzService)
	fatalOnError(ctx, logger, err, "Failed to initialize FlowMgtService")
	err = user.SetSelfFlowHandleProvider(userService, flowMgtService)
	fatalOnError(ctx, logger, err, "Failed to inject the self flow handle provider into the user service")
	projectService.AddResourceCheck(security.ResourceTypeFlow, flowMgtService.ProjectHasFlows)

	exporters = append(exporters, flowMgtExporter)

	certservice, err := cert.Initialize(cacheManager, dbprovider.GetDBProvider())
	fatalOnError(ctx, logger, err, "Failed to initialize CertificateService")

	themeMgtService, themeExporter, err := thememgt.Initialize(mux, mcpServer, auditBus, projectService,
		projectsRequired, ouAuthzService)
	fatalOnError(ctx, logger, err, "Failed to initialize ThemeMgtService")
	projectService.AddResourceCheck(security.ResourceTypeDesign, themeMgtService.ProjectHasThemes)
	exporters = append(exporters, themeExporter)

	layoutMgtService, layoutExporter, err := layoutmgt.Initialize(mux, auditBus, projectService, projectsRequired,
		ouAuthzService)
	fatalOnError(ctx, logger, err, "Failed to initialize LayoutMgtService")
	projectService.AddResourceCheck(security.ResourceTypeDesign, layoutMgtService.ProjectHasLayouts)
	exporters = append(exporters, layoutExporter)

	// The VC settings of each project are authored here and deployed with it. This plane runs no
	// issuance or verification, so it installs no project source.
	openID4VCSettingsService, openID4VCSettingsExporter, err := projectsettings.Initialize(mux, auditBus,
		projectService,
		ouAuthzService)
	fatalOnError(ctx, logger, err, "Failed to initialize OpenID4VCSettingsService")
	projectService.AddResourceCheck(security.ResourceTypeVerifiableCredential,
		openID4VCSettingsService.ProjectHasSettings)
	exporters = append(exporters, openID4VCSettingsExporter)

	cimdService := cimd.Initialize(mux, strictOutboundClients)
	inboundClientService, err := inboundclient.Initialize(
		cacheManager, certservice, entityProvider,
		themeMgtService, layoutMgtService, flowMgtService, entityTypeService, runtimeCryptoSvc, jweService,
		cimdService, nil, nil, inboundclientconfig.FromServerRuntime(), inboundclient.KeepingValueReferences())
	fatalOnError(ctx, logger, err, "Failed to initialize InboundClientService")
	fatalOnError(ctx, logger, ou.SetExporterDesignChecker(ouExporter, inboundClientService),
		"Failed to inject the design checker into the organization unit exporter")

	// TODO: Remove entityService dependency after finalizing declarative resource loading pattern
	// The artifact lifetime resolver is nil: it only bounds how long a revoked token stays on the
	// deny list, and this plane issues and revokes no tokens. application treats nil as "no opinion".
	applicationService, applicationExporter, err := application.Initialize(
		mux, mcpServer, entityService, inboundClientService, ouService, i18nService,
		runtimeCryptoSvc, serverConfigService, nil, sharingService, ouAuthzService, valueCapture,
		governanceService, projectService, projectsRequired, auditBus)
	fatalOnError(ctx, logger, err, "Failed to initialize ApplicationService")
	exporters = append(exporters, applicationExporter)

	agentService, agentExporter, err := agent.Initialize(mux, mcpServer, entityService, sharingService,
		inboundClientService, ouService, roleService, resourceService, flowMgtService, ouAuthzService,
		governanceService, valueCapture, entityTypeService, dbprovider.GetDBProvider(), observabilitySvc,
		projectService, projectsRequired, auditBus, nil, nil, agent.KeepingValueReferences())
	fatalOnError(ctx, logger, err, "Failed to initialize AgentService")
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
	capability.Initialize(mux, ouAuthzService, projectsRequired)

	// The gateways this control plane administers. Registration is bounded by gateway.max_gateways.
	// Versions are captured from the default gateway, where the configuration is authored, so no
	// exporter or value capture of this plane's own is given.
	gatewayService, gatewayStopper, defaultGateway, err := gateway.Initialize(mux, mcpServer, nil, true, nil, exporters,
		serverConfigService, projectService, auditBus, outboundClients,
		httpservice.Initialize(runtime.Config.Gateway.AllowPrivateAddresses))
	fatalOnError(ctx, logger, err, "Failed to initialize gateway service")
	// The configuration is authored on the default gateway, which keeps no projects. A project is not deleted,
	// nor a type removed from it, while the default gateway still holds a resource of that type in the project.
	projectService.AddResourceTypesCheck(defaultGateway.ProjectHasResources)
	// The console works on each gateway's management API from the browser, so the page may connect to
	// every gateway registered, including one registered after the server started.
	csp.InitializeConnectSources("/console/", gatewayOrigins(gatewayService))

	// Initialize export service with collected exporters
	// This plane authors configuration and does not hold the values it refers to, so an export
	// carries references naming where each value lives rather than the values themselves. What an
	// operator exports other than the projects is read from the default gateway, where it is authored.
	exportService, err := export.Initialize(mux, exporters, export.ValueReferences, auditBus, projectService,
		defaultGateway)
	fatalOnError(ctx, logger, err, "Failed to initialize export service")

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
		// What an operator imports other than the projects and gateways goes to the default gateway,
		// where the configuration is authored.
		defaultGateway,
		importer.WithOpenID4VCSettingsService(openID4VCSettingsService),
	)
	fatalOnError(ctx, logger, err, "Failed to initialize import service")
	importer.RegisterMCPTools(mcpServer, importService)
	export.RegisterMCPTools(mcpServer, exportService)

	// Register the health service.
	healthSvc := healthcheckservice.Initialize(dbprovider.GetDBProvider(), dbprovider.GetRedisProvider())
	services.NewHealthCheckService(mux, healthSvc)

	return jwtService, runtimeCryptoSvc, importService, mcpServer, gatewayStopper
}

// initializeFlowValidation builds the flow services needed to validate a flow definition, without
// an execution engine behind them. The executor registry is the static catalog from
// flow/executormeta rather than the live registry, so no executor is constructed and the runtime
// services executors depend on are never linked into this binary.
func initializeFlowValidation(
	ctx context.Context,
	logger *log.Logger,
	cacheManager cache.CacheManagerInterface,
	flowConfig flowconfig.Config,
) (flowcore.FlowFactoryInterface, flowcore.ExecutorMetadataProvider,
	interceptor.InterceptorRegistryInterface, graphbuilder.GraphBuilderInterface) {
	flowFactory, graphCache := flowcore.Initialize(cacheManager)

	execRegistry, err := executormeta.NewRegistry(flowConfig.Flow.Executors)
	fatalOnError(ctx, logger, err, "Failed to build the executor metadata registry")

	interceptorRegistry, err := interceptor.Initialize(interceptor.InterceptorDependencies{
		FlowFactory: flowFactory,
	}, flowConfig.Flow)
	fatalOnError(ctx, logger, err, "Failed to initialize Interceptor registry")

	graphBuilder := graphbuilder.Initialize(flowFactory, execRegistry, interceptorRegistry, graphCache)

	return flowFactory, execRegistry, interceptorRegistry, graphBuilder
}

// dependencyConsumers groups the services that check the dependency registry before deleting their
// own resources.
type dependencyConsumers struct {
	theme          thememgt.ThemeMgtServiceInterface
	layout         layoutmgt.LayoutMgtServiceInterface
	flow           flowmgt.FlowMgtServiceInterface
	user           user.UserServiceInterface
	idp            idp.IDPServiceInterface
	notifSender    notification.NotificationSenderMgtSvcInterface
	application    application.ApplicationServiceInterface
	agent          agent.AgentServiceInterface
	group          group.GroupServiceInterface
	ou             ou.ConfigurableOUService
	resource       resource.ResourceServiceInterface
	notifTemplate  notificationtemplate.NotificationTemplateServiceInterface
	httpConnection httpconnection.HTTPConnectionServiceInterface
	entityType     entitytype.EntityTypeServiceInterface
	governance     identitygovernance.IdentityGovernanceServiceInterface
}

// registerDependencyRegistry builds the dependency registry from the given providers and wires it
// into the consuming services.
func registerDependencyRegistry(consumers dependencyConsumers, providers ...resourcedependency.Provider) {
	registry := resourcedependency.Initialize(providers...)
	consumers.theme.SetDependencyRegistry(registry)
	consumers.layout.SetDependencyRegistry(registry)
	consumers.flow.SetDependencyRegistry(registry)
	consumers.user.SetDependencyRegistry(registry)
	consumers.idp.SetDependencyRegistry(registry)
	consumers.notifSender.SetDependencyRegistry(registry)
	consumers.application.SetDependencyRegistry(registry)
	consumers.agent.SetDependencyRegistry(registry)
	consumers.group.SetDependencyRegistry(registry)
	consumers.ou.SetDependencyRegistry(registry)
	consumers.resource.SetDependencyRegistry(registry)
	consumers.notifTemplate.SetDependencyRegistry(registry)
	consumers.httpConnection.SetDependencyRegistry(registry)
	consumers.entityType.SetDependencyRegistry(registry)
	consumers.governance.SetDependencyRegistry(registry)
}

// unregisterServices unregisters all services that require cleanup during shutdown.
func unregisterServices() {
	observabilitySvc.Shutdown()
}

// fatalOnError logs msg and exits the process if err is non-nil.
func fatalOnError(ctx context.Context, logger *log.Logger, err error, msg string) {
	if err != nil {
		logger.Fatal(ctx, msg, log.Error(err))
	}
}

// buildHashConfig constructs a cryptolib.HashConfig from the server configuration.
func buildHashConfig() (cryptolib.HashConfig, error) {
	cfg := config.GetServerRuntime().Config.Crypto.PasswordHashing
	alg := cryptolib.CredAlgorithm(strings.ToUpper(cfg.Algorithm))
	switch alg {
	case "", cryptolib.SHA256:
		return cryptolib.HashConfig{Algorithm: cryptolib.SHA256, SaltSize: cfg.SHA256.SaltSize}, nil
	case cryptolib.PBKDF2:
		return cryptolib.HashConfig{Algorithm: alg, SaltSize: cfg.PBKDF2.SaltSize,
			Iterations: cfg.PBKDF2.Iterations, KeySize: cfg.PBKDF2.KeySize}, nil
	case cryptolib.ARGON2ID:
		return cryptolib.HashConfig{Algorithm: alg, SaltSize: cfg.Argon2ID.SaltSize,
			Iterations: cfg.Argon2ID.Iterations, Memory: cfg.Argon2ID.Memory,
			Parallelism: cfg.Argon2ID.Parallelism, KeySize: cfg.Argon2ID.KeySize}, nil
	default:
		return cryptolib.HashConfig{}, fmt.Errorf("unrecognized password hashing algorithm %q", cfg.Algorithm)
	}
}
