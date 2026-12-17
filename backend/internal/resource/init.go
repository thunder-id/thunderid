// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"context"
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/sharing"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Option adjusts the resource service for the plane it runs on.
type Option func(*resourceService)

// KeepingValueReferences is for a control plane, which keeps a reference to the identifier each
// deployment holds where the identifier belongs.
func KeepingValueReferences() Option {
	return func(s *resourceService) { s.keepsReferences = true }
}

// Initialize initializes the resource service and registers its routes.
// Returns the service interface and resource server exporter for declarative resource export functionality.
//
// valueCapturer is optional. Given one, the service hands it every resource server it creates or
// changes, so the values the resource server's export refers to are kept where a reference finds them.
// projectValidator is nil on a deployment that serves no projects, where a project ID is kept unchecked.
//
// bus is required: the service publishes the audit event of every resource server, resource and action
// it creates, updates or deletes on it.
func Initialize(
	mux *http.ServeMux,
	ouService oupkg.OrganizationUnitServiceInterface,
	authZENPDPService authzenpdp.AuthZENPDPServiceInterface,
	valueCapturer declarativeresource.ValueCapturer,
	projectValidator projectOUValidator,
	bus eventbus.EventBusInterface,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	sharingService sharing.SharingServiceInterface,
	options ...Option,
) (ResourceServiceInterface, declarativeresource.ResourceExporter, error) {
	if bus == nil {
		return nil, nil, errNilEventBus
	}

	// Initialize store and transactioner based on store mode
	resourceStore, transactioner, err := initializeStore()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to initialize resource store: %w", err)
	}

	options = append(options, func(s *resourceService) { s.managed = managedresource.GetStore() })
	resourceService, err := newResourceService(ouService, resourceStore, transactioner, authZENPDPService,
		valueCapturer, projectValidator, bus, authzService, sharingService, options...)
	if err != nil {
		return nil, nil, err
	}
	// Registered before declarative resources load, because loading seeds the sharing policies those
	// resource servers declare.
	sharingService.RegisterResourceType(newResourceServerSharingDeclaration(resourceService))

	// Load declarative resources if applicable (declarative or composite mode)
	storeMode := getResourceStoreMode()
	if storeMode == serverconst.StoreModeDeclarative || storeMode == serverconst.StoreModeComposite {
		if err := loadDeclarativeResources(resourceStore, resourceService); err != nil {
			return nil, nil, fmt.Errorf("failed to load declarative resources: %w", err)
		}
		// One document, read once per thing it carries: the resource server, then its sharing policies.
		if err := sharingService.LoadDeclarativeResources(
			context.Background(), makeResourceServerSharingConfig(resourceService)); err != nil {
			return nil, nil, fmt.Errorf("failed to load declarative resource server sharing policies: %w", err)
		}
	}

	// Create exporter for declarative resource export functionality
	exporter := newResourceServerExporter(resourceService, sharingService)

	resourceHandler := newResourceHandler(resourceService)
	registerRoutes(mux, resourceHandler)

	return resourceService, exporter, nil
}

// initializeStore creates and initializes the appropriate store based on configuration.
func initializeStore() (resourceStoreInterface, providers.Transactioner, error) {
	storeMode := getResourceStoreMode()

	switch storeMode {
	case serverconst.StoreModeMutable:
		return newResourceStore()
	case serverconst.StoreModeDeclarative:
		return newFileBasedResourceStore()
	case serverconst.StoreModeComposite:
		fileStore, _, err := newFileBasedResourceStore()
		if err != nil {
			return nil, nil, fmt.Errorf("failed to create file-based store: %w", err)
		}
		dbStore, transactioner, err := newResourceStore()
		if err != nil {
			return nil, nil, err
		}
		return newCompositeResourceStore(fileStore, dbStore), transactioner, nil
	default:
		return nil, nil, fmt.Errorf("unsupported store mode: %s", storeMode)
	}
}

// registerRoutes registers all routes for the resource management API.
func registerRoutes(mux *http.ServeMux, handler *resourceHandler) {
	// Resource Server routes
	resourceServerOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers",
		handler.HandleResourceServerListRequest, resourceServerOpts))
	mux.HandleFunc(middleware.WithCORS("POST /resource-servers",
		handler.HandleResourceServerPostRequest, resourceServerOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, resourceServerOpts))

	resourceServerDetailOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{id}",
		handler.HandleResourceServerGetRequest, resourceServerDetailOpts))
	mux.HandleFunc(middleware.WithCORS("PUT /resource-servers/{id}",
		handler.HandleResourceServerPutRequest, resourceServerDetailOpts))
	mux.HandleFunc(middleware.WithCORS("DELETE /resource-servers/{id}",
		handler.HandleResourceServerDeleteRequest, resourceServerDetailOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{id}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, resourceServerDetailOpts))

	// Sharing policies live under the resource server they govern: a policy has no life of its own.
	sharingPolicyOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("POST /resource-servers/{id}/sharing-policies",
		handler.HandleSharingPolicyPostRequest, sharingPolicyOpts))
	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{id}/sharing-policies",
		handler.HandleSharingPolicyListRequest, sharingPolicyOpts))
	// Without its own preflight route this collection falls to OPTIONS /resource-servers/{id}, which does not
	// allow POST, and the browser blocks the create.
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{id}/sharing-policies",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, sharingPolicyOpts))
	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{id}/overlay-rules",
		handler.HandleOverlayRuleGetRequest, sharingPolicyOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{id}/overlay-rules",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, sharingPolicyOpts))

	sharingPolicyDetailOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{id}/sharing-policies/{policyId}",
		handler.HandleSharingPolicyGetRequest, sharingPolicyDetailOpts))
	mux.HandleFunc(middleware.WithCORS("PUT /resource-servers/{id}/sharing-policies/{policyId}",
		handler.HandleSharingPolicyPutRequest, sharingPolicyDetailOpts))
	mux.HandleFunc(middleware.WithCORS("DELETE /resource-servers/{id}/sharing-policies/{policyId}",
		handler.HandleSharingPolicyDeleteRequest, sharingPolicyDetailOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{id}/sharing-policies/{policyId}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, sharingPolicyDetailOpts))

	// Resource routes
	resourceOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{rsId}/resources",
		handler.HandleResourceListRequest, resourceOpts))
	mux.HandleFunc(middleware.WithCORS("POST /resource-servers/{rsId}/resources",
		handler.HandleResourcePostRequest, resourceOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{rsId}/resources",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, resourceOpts))

	resourceDetailOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{rsId}/resources/{id}",
		handler.HandleResourceGetRequest, resourceDetailOpts))
	mux.HandleFunc(middleware.WithCORS("PUT /resource-servers/{rsId}/resources/{id}",
		handler.HandleResourcePutRequest, resourceDetailOpts))
	mux.HandleFunc(middleware.WithCORS("DELETE /resource-servers/{rsId}/resources/{id}",
		handler.HandleResourceDeleteRequest, resourceDetailOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{rsId}/resources/{id}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, resourceDetailOpts))

	// Action routes (Resource Server level)
	actionRSOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{rsId}/actions",
		handler.HandleActionListAtResourceServerRequest, actionRSOpts))
	mux.HandleFunc(middleware.WithCORS("POST /resource-servers/{rsId}/actions",
		handler.HandleActionPostAtResourceServerRequest, actionRSOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{rsId}/actions",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, actionRSOpts))

	actionRSDetailOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{rsId}/actions/{id}",
		handler.HandleActionGetAtResourceServerRequest, actionRSDetailOpts))
	mux.HandleFunc(middleware.WithCORS("PUT /resource-servers/{rsId}/actions/{id}",
		handler.HandleActionPutAtResourceServerRequest, actionRSDetailOpts))
	mux.HandleFunc(middleware.WithCORS("DELETE /resource-servers/{rsId}/actions/{id}",
		handler.HandleActionDeleteAtResourceServerRequest, actionRSDetailOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{rsId}/actions/{id}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, actionRSDetailOpts))

	// Action routes (Resource level)
	actionResourceOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{rsId}/resources/{resourceId}/actions",
		handler.HandleActionListAtResourceRequest, actionResourceOpts))
	mux.HandleFunc(middleware.WithCORS("POST /resource-servers/{rsId}/resources/{resourceId}/actions",
		handler.HandleActionPostAtResourceRequest, actionResourceOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{rsId}/resources/{resourceId}/actions",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, actionResourceOpts))

	actionResourceDetailOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("GET /resource-servers/{rsId}/resources/{resourceId}/actions/{id}",
		handler.HandleActionGetAtResourceRequest, actionResourceDetailOpts))
	mux.HandleFunc(middleware.WithCORS("PUT /resource-servers/{rsId}/resources/{resourceId}/actions/{id}",
		handler.HandleActionPutAtResourceRequest, actionResourceDetailOpts))
	mux.HandleFunc(middleware.WithCORS("DELETE /resource-servers/{rsId}/resources/{resourceId}/actions/{id}",
		handler.HandleActionDeleteAtResourceRequest, actionResourceDetailOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /resource-servers/{rsId}/resources/{resourceId}/actions/{id}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, actionResourceDetailOpts))
}

// SetServerConfigProvider gives the resource service the server config service, which it uses to check and clear the
// default resource server setting when it deletes a resource server. It is bound after the service, since the server
// config service is built after this one: the default resource server section it serves validates against this
// service. A service that cannot take it is reported rather than left without one, and a resource server is not
// deleted while none is bound.
func SetServerConfigProvider(service ResourceServiceInterface, provider serverConfigProvider) error {
	rs, ok := service.(*resourceService)
	if !ok {
		return fmt.Errorf("resource service does not support server config provider injection")
	}
	if provider == nil {
		return fmt.Errorf("server config provider is required")
	}
	rs.serverConfig = provider
	return nil
}

// SetSystemFlowProvider gives the resource service the engine that runs the system flows around its
// writes. It is bound after the service, once the engine exists, and only on a server that issues
// tokens. A service that cannot take it is reported rather than left without one.
func SetSystemFlowProvider(service ResourceServiceInterface, provider systemFlowProvider) error {
	rs, ok := service.(*resourceService)
	if !ok {
		return fmt.Errorf("resource service does not support system flow provider injection")
	}
	rs.systemFlows = provider
	return nil
}
