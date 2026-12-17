// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/system/cache"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
)

// Initialize initializes the organization unit service and registers its routes.
// It returns the service, a hierarchy resolver (for injection into the authz service to
// avoid an import cycle), and the declarative resource exporter. servesProjects is set on a deployment that
// serves projects, which injects the project check with SetProjectChecker once the project service is
// initialized. There, every organization unit but the system one belongs to a project. bus is required: the
// service publishes the audit event of every organization unit it creates, updates or deletes on it.
func Initialize(
	mux *http.ServeMux,
	mcpServer *mcp.Server,
	cacheManager cache.CacheManagerInterface,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	servesProjects bool,
	projectsRequired bool,
	bus eventbus.EventBusInterface,
) (ConfigurableOUService, sysauthz.OUHierarchyResolver, HierarchyEnumeratorInterface,
	declarativeresource.ResourceExporter, error) {
	if bus == nil {
		return nil, nil, nil, nil, errNilEventBus
	}
	projectRequired := servesProjects && projectsRequired && projectscope.RequiredInProject(security.ResourceTypeOU)
	ouStore, transactioner, err := initializeStore(cacheManager, projectRequired)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	ouService := newOrganizationUnitService(authzService, ouStore, transactioner, projectRequired, bus)
	ouService.(*organizationUnitService).managed = managedresource.GetStore()

	ouHandler := newOrganizationUnitHandler(ouService)
	registerRoutes(mux, ouHandler)

	if mcpServer != nil {
		registerMCPTools(mcpServer, ouService)
	}

	// Create the hierarchy resolver backed directly by the store (no authz checks) so
	// the authz service can traverse the OU tree without recursive authorization calls.
	hierarchyResolver := newOUHierarchyAdapter(ouStore)

	// Downward traversal is a separate capability: it answers which units a change reaches, which
	// is not an access decision and so does not belong on the resolver above.
	hierarchyEnumerator := newOUHierarchyEnumerator(ouStore)

	// Create and return exporter
	exporter := newOUExporter(ouService)
	return ouService, hierarchyResolver, hierarchyEnumerator, exporter, nil
}

// SetExporterDesignChecker gives the exporter Initialize returned the check that clears a deleted theme or layout.
// The inbound client service holds it and starts after organization units, so it is set once it exists.
func SetExporterDesignChecker(exporter declarativeresource.ResourceExporter, design designChecker) error {
	e, ok := exporter.(*ouExporter)
	if !ok {
		return fmt.Errorf("organization unit exporter does not support design checker injection")
	}
	e.design = design
	return nil
}

// Store Selection (based on organization_unit.store configuration):
//
// 1. MUTABLE mode (store: "mutable"):
//   - Uses database store only (organizationUnitStore)
//   - Supports full CRUD operations (Create/Read/Update/Delete)
//   - All OUs are mutable
//   - Export functionality exports DB-backed OUs
//
// 2. IMMUTABLE mode (store: "declarative"):
//   - Uses file-based store only (from YAML resources)
//   - All OUs are immutable (read-only)
//   - No create/update/delete operations allowed
//   - Export functionality not applicable
//
// 3. COMPOSITE mode (store: "composite" - hybrid):
//   - Uses both file-based store (immutable) + database store (mutable)
//   - YAML resources are loaded into file-based store (immutable, read-only)
//   - Database store handles runtime OUs (mutable)
//   - Reads check both stores (merged results)
//   - Writes only go to database store
//   - Declarative OUs cannot be updated or deleted
//   - Export only exports DB-backed OUs (not YAML)
//
// Configuration Fallback:
// - If organization_unit.store is not specified, falls back to global immutable_resources.enabled:
//   - If immutable_resources.enabled = true: behaves as IMMUTABLE mode
//   - If immutable_resources.enabled = false: behaves as MUTABLE mode
func initializeStore(
	cacheManager cache.CacheManagerInterface, projectRequired bool,
) (organizationUnitStoreInterface, providers.Transactioner, error) {
	storeMode := getOrganizationUnitStoreMode()

	switch storeMode {
	case serverconst.StoreModeComposite:
		fileStore, _ := newFileBasedStore()
		dbStore, transactioner, err := newOrganizationUnitStore()
		if err != nil {
			return nil, nil, err
		}
		cachedDBStore := wrapWithCache(dbStore, cacheManager)
		ouStore := newCompositeOUStore(fileStore, cachedDBStore)
		if err := loadDeclarativeResources(fileStore, cachedDBStore, projectRequired); err != nil {
			return nil, nil, err
		}
		return ouStore, transactioner, nil

	case serverconst.StoreModeDeclarative:
		fileStore, transactioner := newFileBasedStore()
		if err := loadDeclarativeResources(fileStore, nil, projectRequired); err != nil {
			return nil, nil, err
		}
		return fileStore, transactioner, nil

	default:
		dbStore, transactioner, err := newOrganizationUnitStore()
		if err != nil {
			return nil, nil, err
		}
		return wrapWithCache(dbStore, cacheManager), transactioner, nil
	}
}

// wrapWithCache wraps the given store with a cache-backed store if a cache manager is provided.
func wrapWithCache(
	store organizationUnitStoreInterface, cacheManager cache.CacheManagerInterface,
) organizationUnitStoreInterface {
	if cacheManager == nil {
		return store
	}
	ouByIDCache := cache.GetCache[*OrganizationUnit](cacheManager, "OUByIDCache")
	ouByHandleParentCache := cache.GetCache[*OrganizationUnit](cacheManager, "OUByHandleParentCache")
	return newCacheBackedOUStore(store, ouByIDCache, ouByHandleParentCache)
}

// registerRoutes registers the routes for organization unit management operations.
func registerRoutes(mux *http.ServeMux, ouHandler *organizationUnitHandler) {
	corsOptions1 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST /organization-units",
		ouHandler.HandleOUPostRequest, corsOptions1))
	mux.HandleFunc(middleware.WithCORS("GET /organization-units",
		ouHandler.HandleOUListRequest, corsOptions1))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /organization-units",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, corsOptions1))

	corsOptions2 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /organization-units/",
		func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/organization-units/")
			segments := strings.Split(path, "/")
			r.SetPathValue("id", segments[0])

			if len(segments) == 1 {
				ouHandler.HandleOUGetRequest(w, r)
			} else if len(segments) == 2 {
				switch segments[1] {
				case "ous":
					ouHandler.HandleOUChildrenListRequest(w, r)
				case "users":
					ouHandler.HandleOUUsersListRequest(w, r)
				case "groups":
					ouHandler.HandleOUGroupsListRequest(w, r)
				case "roles":
					ouHandler.HandleOURolesListRequest(w, r)
				default:
					http.NotFound(w, r)
				}
			} else {
				http.NotFound(w, r)
			}
		}, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /organization-units/",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("PUT /organization-units/{id}",
		ouHandler.HandleOUPutRequest, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("DELETE /organization-units/{id}",
		ouHandler.HandleOUDeleteRequest, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /organization-units/{id}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, corsOptions2))

	mux.HandleFunc(middleware.WithCORS("GET /organization-units/tree/{path...}",
		func(w http.ResponseWriter, r *http.Request) {
			pathValue := r.PathValue("path")
			handlers := map[string]func(http.ResponseWriter, *http.Request){
				"/ous":    ouHandler.HandleOUChildrenListByPathRequest,
				"/users":  ouHandler.HandleOUUsersListByPathRequest,
				"/groups": ouHandler.HandleOUGroupsListByPathRequest,
				"/roles":  ouHandler.HandleOURolesListByPathRequest,
			}

			for suffix, handlerFunc := range handlers {
				if strings.HasSuffix(pathValue, suffix) {
					newPath := strings.TrimSuffix(pathValue, suffix)
					r.SetPathValue("path", newPath)
					handlerFunc(w, r)
					return
				}
			}

			newPath := "/organization-units/tree/" + pathValue
			r.URL.Path = newPath
			ouHandler.HandleOUGetByPathRequest(w, r)
		}, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("PUT /organization-units/tree/{path...}",
		ouHandler.HandleOUPutByPathRequest, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("DELETE /organization-units/tree/{path...}",
		ouHandler.HandleOUDeleteByPathRequest, corsOptions2))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /organization-units/tree/{path...}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, corsOptions2))
}
