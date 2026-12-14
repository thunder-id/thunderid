// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/graphbuilder"
	"github.com/thunder-id/thunderid/internal/flow/interceptor"
	"github.com/thunder-id/thunderid/internal/sharing"

	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
)

// Initialize initializes the flow management service and registers HTTP routes. withSystemFlows loads
// the system flows, for a server that executes flows. bus is required: the service publishes the audit
// event of every flow it creates, updates, deletes or restores on it. projectValidator is nil on a
// deployment that serves no projects, where a project ID is kept unchecked.
func Initialize(
	mux *http.ServeMux,
	mcpServer *mcp.Server,
	cacheManager cache.CacheManagerInterface,
	flowFactory core.FlowFactoryInterface,
	executorRegistry core.ExecutorMetadataProvider,
	interceptorRegistry interceptor.InterceptorRegistryInterface,
	graphBuilder graphbuilder.GraphBuilderInterface,
	serverConfigSvc flowconfig.ServerConfigReader,
	ouSvc ouProvider,
	templateResolver notificationTemplateProvider,
	connectionProvider httpConnectionProvider,
	configHandler *FlowConfigHandler,
	idpProvider idpProvider,
	groupProvider groupProvider,
	roleProvider roleProvider,
	withSystemFlows bool,
	sharingSvc sharing.SharingServiceInterface,
	bus eventbus.EventBusInterface,
	projectValidator projectOUValidator,
	projectsRequired bool,
	authzService sysauthz.SystemAuthorizationServiceInterface,
) (FlowMgtServiceInterface, declarativeresource.ResourceExporter, error) {
	if bus == nil {
		return nil, nil, errNilEventBus
	}
	flowValidator := newFlowValidator(executorRegistry, interceptorRegistry, graphBuilder, connectionProvider,
		idpProvider, groupProvider, roleProvider)
	store, compositeStore, transactioner, err := initializeStore(cacheManager, flowValidator, ouSvc)
	if err != nil {
		return nil, nil, err
	}

	// Registered before the declarative flows load, because loading seeds the sharing policies they declare.
	sharingSvc.RegisterResourceType(newFlowSharingDeclaration(store, sharingSvc))

	// A server that executes no flows has no system flows to load.
	var systemFlows map[string]json.RawMessage
	if withSystemFlows {
		// Startup has no request to take a context from.
		systemFlows, err = loadSystemFlows(context.Background(), systemFlowFiles, flowValidator)
		if err != nil {
			return nil, nil, err
		}
	}

	inferenceService := newFlowInferenceService()
	service := newFlowMgtService(
		store, inferenceService, graphBuilder, executorRegistry,
		interceptorRegistry, flowValidator, compositeStore, transactioner, serverConfigSvc, ouSvc,
		templateResolver, systemFlows, sharingSvc, idpProvider, bus, projectValidator, authzService,
	)
	service.managed = managedresource.GetStore()
	service.projectRequired = projectValidator != nil && projectsRequired &&
		projectscope.RequiredInProject(security.ResourceTypeFlow)
	if err := service.loadDeclarativeSharing(); err != nil {
		return nil, nil, err
	}

	// TODO: Check whether this can be improved to avoid injecting configHandler to flow mgt service
	if configHandler != nil {
		configHandler.SetHandleValidator(func(ctx context.Context, handle string, flowType providers.FlowType) bool {
			_, svcErr := service.getFlowByHandle(ctx, handle, flowType)
			return svcErr == nil
		})
	}

	handler := newFlowMgtHandler(service)
	registerRoutes(mux, handler)
	registerSharingRoutes(mux, handler)

	// Register MCP tools
	if mcpServer != nil {
		registerMCPTools(mcpServer, service)
	}

	// Create and return exporter
	return service, newFlowGraphExporter(service, sharingSvc), nil
}

// Store Selection (based on flow.store configuration):
//
// 1. MUTABLE mode (store: "mutable"):
//   - Uses database store only
//   - Supports full CRUD operations
//   - All flows are mutable
//
// 2. IMMUTABLE mode (store: "declarative"):
//   - Uses file-based store only
//   - All flows are immutable (read-only)
//   - No create/update/delete operations allowed
//
// 3. COMPOSITE mode (store: "composite" - hybrid):
//   - Uses both file-based store (immutable) + database store (mutable)
//   - YAML resources are loaded into file-based store
//   - Database store handles runtime flows
//   - Reads check both stores (merged results)
//   - Writes only go to database store
//   - Declarative flows cannot be updated or deleted
func initializeStore(
	cacheManager cache.CacheManagerInterface,
	validator FlowValidatorInterface,
	ouSvc ouProvider,
) (flowStoreInterface, *compositeFlowStore, providers.Transactioner, error) {
	var compositeStore *compositeFlowStore

	storeMode := getFlowStoreMode()

	flowByIDCache := cache.GetCache[*providers.CompleteFlowDefinition](cacheManager, "FlowByIDCache")
	flowByHandleCache := cache.GetCache[*providers.CompleteFlowDefinition](cacheManager, "FlowByHandleCache")

	switch storeMode {
	case serverconst.StoreModeComposite:
		fileStore, _ := newFileBasedStore()
		dbStore, transactioner, err := newCacheBackedFlowStore(flowByIDCache, flowByHandleCache)
		if err != nil {
			return nil, nil, nil, err
		}
		compositeStore = newCompositeFlowStore(fileStore, dbStore)
		if err := loadDeclarativeResources(fileStore, compositeStore, validator, ouSvc); err != nil {
			return nil, nil, nil, err
		}
		return compositeStore, compositeStore, transactioner, nil

	case serverconst.StoreModeDeclarative:
		fileStore, transactioner := newFileBasedStore()
		if err := loadDeclarativeResources(fileStore, fileStore, validator, ouSvc); err != nil {
			return nil, nil, nil, err
		}
		return fileStore, nil, transactioner, nil

	default:
		store, transactioner, err := newCacheBackedFlowStore(flowByIDCache, flowByHandleCache)
		if err != nil {
			return nil, nil, nil, err
		}
		if flowValidator, ok := validator.(*flowValidator); ok {
			flowValidator.flowStore = store
		}
		return store, nil, transactioner, nil
	}
}

// getFlowStoreMode determines the store mode for flows.
// Resolution order:
//  1. If Flow.Store is explicitly configured, use it
//  2. Otherwise, fall back to global DeclarativeResources.Enabled
func getFlowStoreMode() serverconst.StoreMode {
	cfg := config.GetServerRuntime().Config
	// Check if service-level configuration is explicitly set
	if cfg.Flow.Store != "" {
		mode := serverconst.StoreMode(strings.ToLower(strings.TrimSpace(cfg.Flow.Store)))
		// Validate and normalize
		switch mode {
		case serverconst.StoreModeMutable, serverconst.StoreModeDeclarative, serverconst.StoreModeComposite:
			return mode
		}
	}

	// Fall back to global declarative resources setting
	if declarativeresource.IsDeclarativeModeEnabled() {
		return serverconst.StoreModeDeclarative
	}

	return serverconst.StoreModeMutable
}

// isCompositeModeEnabled checks if composite store mode is enabled for flows.
func isCompositeModeEnabled() bool {
	return getFlowStoreMode() == serverconst.StoreModeComposite
}

// registerRoutes registers the HTTP routes for flow management.
func registerRoutes(mux *http.ServeMux, handler *flowMgtHandler) {
	opts1 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /flows", handler.listFlows, opts1))
	mux.HandleFunc(middleware.WithCORS("POST /flows", handler.createFlow, opts1))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flows", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, opts1))

	opts2 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /flows/{flowId}", handler.getFlow, opts2))
	mux.HandleFunc(middleware.WithCORS("PUT /flows/{flowId}", handler.updateFlow, opts2))
	mux.HandleFunc(middleware.WithCORS("DELETE /flows/{flowId}", handler.deleteFlow, opts2))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flows/{flowId}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, opts2))

	opts3 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /flows/{flowId}/versions", handler.listFlowVersions, opts3))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flows/{flowId}/versions",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts3),
	)
	mux.HandleFunc(middleware.WithCORS("GET /flows/{flowId}/usages", handler.getFlowUsages, opts3))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flows/{flowId}/usages",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts3),
	)
	mux.HandleFunc(middleware.WithCORS("GET /flows/{flowId}/versions/{version}", handler.getFlowVersion, opts3))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flows/{flowId}/versions/{version}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts3),
	)

	opts4 := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST /flows/{flowId}/restore", handler.restoreFlowVersion, opts4))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flows/{flowId}/restore",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts4),
	)
}
