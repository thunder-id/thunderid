// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"net/http"

	"github.com/thunder-id/thunderid/internal/agent"
	"github.com/thunder-id/thunderid/internal/application"
	authzdetailmgt "github.com/thunder-id/thunderid/internal/authzdetail/mgt"
	"github.com/thunder-id/thunderid/internal/connection"
	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	layoutmgt "github.com/thunder-id/thunderid/internal/design/layout/mgt"
	thememgt "github.com/thunder-id/thunderid/internal/design/theme/mgt"
	"github.com/thunder-id/thunderid/internal/entitytype"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	"github.com/thunder-id/thunderid/internal/gateway"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/notification"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/openid4vc/projectsettings"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/resource"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	i18nmgt "github.com/thunder-id/thunderid/internal/system/i18n/mgt"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/secretresolver"
	"github.com/thunder-id/thunderid/internal/user"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	"github.com/thunder-id/thunderid/internal/vc/presentation"
)

// Option sets an optional collaborator of the importer service.
type Option func(*importService)

// WithOpenID4VCSettingsService lets the importer read and write the VC settings of projects. Without it a
// document of that type is refused.
func WithOpenID4VCSettingsService(svc projectsettings.OpenID4VCSettingsServiceInterface) Option {
	return func(s *importService) {
		if svc != nil {
			s.openID4VCSettingsService = svc
		}
	}
}

// Initialize wires the importer service and registers its HTTP routes. bus is required: the service
// publishes the audit event of every import, and of every declarative resource file it deletes, on it.
func Initialize(
	mux *http.ServeMux,
	applicationService application.ApplicationServiceInterface,
	idpService idp.IDPServiceInterface,
	senderService notification.NotificationSenderMgtSvcInterface,
	flowService flowmgt.FlowMgtServiceInterface,
	ouService ou.OrganizationUnitServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	roleService role.RoleServiceInterface,
	roleAssignmentService role.RoleAssignmentServiceInterface,
	groupService group.GroupServiceInterface,
	resourceService resource.ResourceServiceInterface,
	themeService thememgt.ThemeMgtServiceInterface,
	layoutService layoutmgt.LayoutMgtServiceInterface,
	userService user.UserServiceInterface,
	translationService i18nmgt.I18nServiceInterface,
	agentService agent.AgentServiceInterface,
	presentationDefinitionService presentation.PresentationDefinitionServiceInterface,
	credentialConfigurationService credential.CredentialConfigurationServiceInterface,
	serverConfigService serverconfig.ServerConfigService,
	gatewayService gateway.ServiceInterface,
	notifTemplateService notificationtemplate.NotificationTemplateServiceInterface,
	authZENPDPService authzenpdp.AuthZENPDPServiceInterface,
	sharingService sharing.SharingServiceInterface,
	authorizationDetailService authzdetailmgt.AuthorizationDetailMgtServiceInterface,
	httpConnectionService connection.HTTPConnectionWriterInterface,
	projectService ProjectAdapter,
	references *secretresolver.Resolver,
	bus eventbus.EventBusInterface,
	runtime RuntimeTarget,
	options ...Option,
) (ImportServiceInterface, error) {
	if bus == nil {
		return nil, errNilEventBus
	}
	service := newImportService(
		applicationService,
		idpService,
		senderService,
		flowService,
		ouService,
		entityTypeService,
		roleService,
		roleAssignmentService,
		groupService,
		resourceService,
		themeService,
		layoutService,
		userService,
		translationService,
		agentService,
		presentationDefinitionService,
		credentialConfigurationService,
		serverConfigService,
		gatewayService,
		notifTemplateService,
		bus,
		authZENPDPService,
	)
	// Set here rather than passed to newImportService, which every test constructs without one.
	service.(*importService).references = references
	service.(*importService).sharingService = sharingService
	service.(*importService).authorizationDetailTypeService = authorizationDetailService
	service.(*importService).httpConnectionService = httpConnectionService
	service.(*importService).projectService = projectService
	service.(*importService).runtime = runtime
	for _, option := range options {
		option(service.(*importService))
	}
	service.(*importService).managed = managedresource.GetStore()
	importHandler := newImportHandler(service)

	registerRoutes(mux, importHandler)

	return service, nil
}

func registerRoutes(mux *http.ServeMux, importHandler *importHandler) {
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("POST /import",
		importHandler.HandleImportRequest, opts))

	mux.HandleFunc(middleware.WithCORS("OPTIONS /import",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))

	// Only where what a control plane deploys is kept read only: a control plane has no managed import.
	if managedresource.GetStore() != nil {
		mux.HandleFunc(middleware.WithCORS("POST /import/managed",
			importHandler.HandleManagedImportRequest, opts))
		mux.HandleFunc(middleware.WithCORS("OPTIONS /import/managed",
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}, opts))
	}

	mux.HandleFunc(middleware.WithCORS("POST /import/delete",
		importHandler.HandleDeleteImportRequest, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /import/delete",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts))
}
