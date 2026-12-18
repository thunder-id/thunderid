// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"net/http"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
)

// Initialize initializes the VC settings service and registers its routes. bus is required: the
// service publishes the audit event of every settings record it creates, updates or deletes on it.
//
// projectChecker is nil on a deployment that serves no projects, such as a Data Plane, where the project
// a settings record names is kept unchecked. A settings record always names its project.
//
// The returned service is also the openid4vc.ProjectSource a plane that serves VC settings installs.
func Initialize(mux *http.ServeMux, bus eventbus.EventBusInterface, projectChecker projectChecker,
	authzService sysauthz.SystemAuthorizationServiceInterface) (
	OpenID4VCSettingsServiceInterface, declarativeresource.ResourceExporter, error) {
	if bus == nil {
		return nil, nil, errNilEventBus
	}

	store, err := initializeStore()
	if err != nil {
		return nil, nil, err
	}

	service := newOpenID4VCSettingsService(store, bus, projectChecker, authzService)
	service.managed = managedresource.GetStore()
	registerRoutes(mux, newOpenID4VCSettingsHandler(service))

	return service, newOpenID4VCSettingsExporter(service), nil
}

// initializeStore selects the store by the openid4vc_settings.store configuration, as the layout store is:
// mutable (database), declarative (resource files, read only) or composite (both; files read only).
// Without the setting, the global declarative_resources.enabled decides between declarative and mutable.
func initializeStore() (openID4VCSettingsStoreInterface, error) {
	switch getStoreMode() {
	case serverconst.StoreModeComposite:
		fileStore := newOpenID4VCSettingsFileBasedStore()
		dbStore := newOpenID4VCSettingsStore()
		if err := loadDeclarativeResources(fileStore, dbStore); err != nil {
			return nil, err
		}
		return newCompositeOpenID4VCSettingsStore(fileStore, dbStore), nil
	case serverconst.StoreModeDeclarative:
		fileStore := newOpenID4VCSettingsFileBasedStore()
		if err := loadDeclarativeResources(fileStore, nil); err != nil {
			return nil, err
		}
		return fileStore, nil
	default:
		return newOpenID4VCSettingsStore(), nil
	}
}

// registerRoutes registers the routes of the VC settings API.
func registerRoutes(mux *http.ServeMux, handler *openID4VCSettingsHandler) {
	collection := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST "+basePath, handler.HandlePostRequest, collection))
	mux.HandleFunc(middleware.WithCORS("GET "+basePath, handler.HandleListRequest, collection))
	mux.HandleFunc(middleware.WithCORS("OPTIONS "+basePath, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, collection))

	item := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET "+basePath+"/{id}", handler.HandleGetRequest, item))
	mux.HandleFunc(middleware.WithCORS("PUT "+basePath+"/{id}", handler.HandlePutRequest, item))
	mux.HandleFunc(middleware.WithCORS("DELETE "+basePath+"/{id}", handler.HandleDeleteRequest, item))
	mux.HandleFunc(middleware.WithCORS("OPTIONS "+basePath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, item))
}
