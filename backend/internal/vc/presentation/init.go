// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
<<<<<<< HEAD
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
=======
	"github.com/thunder-id/thunderid/internal/vc/truststore"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
>>>>>>> 349806008 (Fixes #5734)
)

// Initialize builds the presentation-definition store and service, registers the
// management API routes, and returns the service for the verifier engine to read
// definitions from along with the exporter used for declarative-resource export.
// The store is private to this package.
//
// Store Selection (based on openid4vp.store configuration):
//
//  1. MUTABLE mode (store: "mutable"): database store only, full CRUD.
//  2. DECLARATIVE mode (store: "declarative"): file-based store only, read-only;
//     YAML resources are loaded into the file store.
//  3. COMPOSITE mode (store: "composite"): file-based (immutable) + database (mutable),
//     reads merged, writes routed to the database, declarative definitions immutable.
//
// When openid4vp.store is unset, it falls back to global declarative_resources.enabled
// (enabled => declarative, disabled => mutable).
//
// The single service built here is shared by both the management API and the
<<<<<<< HEAD
// verifier engine, which resolves definitions through it on demand.
//
// projectValidator is nil on a deployment that serves no projects.
func Initialize(
	mux *http.ServeMux, ouService ou.OrganizationUnitServiceInterface,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	projectValidator projectOUValidator,
) (PresentationDefinitionServiceInterface, declarativeresource.ResourceExporter, error) {
	store, fileStore, dbStore, err := initializeStore()
	if err != nil {
		return nil, nil, err
	}
	projectRequired := projectValidator != nil &&
		projectscope.ProjectRequired(security.ResourceTypeVerifiableCredential)
	svc := newPresentationDefinitionService(store, ouService, authzService, projectValidator,
		projectRequired)
	setManagedStore(svc, managedresource.GetStore())
	if fileStore != nil {
		if err := loadDeclarativeResources(fileStore, dbStore, svc); err != nil {
			return nil, nil, err
		}
	}
=======
// verifier engine, which resolves definitions through it on demand as a
// VCVerifierClientConfigProvider. The registration certificate is loaded once here,
// so a missing or empty file fails startup, as does the pre-registered client_id_scheme
// without a client_id.
func Initialize(
	mux *http.ServeMux, ouService ou.OrganizationUnitServiceInterface,
	trustStore truststore.TrustStoreInterface, serverHome string,
	cfg config.OpenID4VPConfig,
) (PresentationDefinitionServiceInterface, providers.VCVerifierClientConfigProvider,
	declarativeresource.ResourceExporter, error) {
	if providers.ClientIDScheme(cfg.ClientIDScheme) == providers.ClientIDSchemePreRegistered && cfg.ClientID == "" {
		return nil, nil, nil, fmt.Errorf("openid4vp: client_id is required for the %q client_id_scheme",
			cfg.ClientIDScheme)
	}
	verifierInfo, err := loadVerifierInfo(cfg.RegistrationCertFile, serverHome)
	if err != nil {
		return nil, nil, nil, err
	}
	store, err := initializeStore(cfg, trustStore)
	if err != nil {
		return nil, nil, nil, err
	}
	svc := newPresentationDefinitionService(store, ouService, trustStore, cfg, verifierInfo)
>>>>>>> 349806008 (Fixes #5734)
	registerRoutes(mux, newDefinitionHandler(svc))
	return svc, svc, newDefinitionExporter(svc), nil
}

// registerRoutes registers the management endpoints. These are
// admin-facing and intentionally NOT in the public-paths allowlist, so the
// platform auth middleware protects them.
func registerRoutes(mux *http.ServeMux, h *definitionHandler) {
	collectionOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	resourceOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}

	mux.HandleFunc(middleware.WithCORS("POST "+definitionsPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleCreate)).ServeHTTP, collectionOpts))
	mux.HandleFunc(middleware.WithCORS("GET "+definitionsPath,
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleList)).ServeHTTP, collectionOpts))
	mux.HandleFunc(middleware.WithCORS("GET "+definitionsPath+"/{id}",
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleGet)).ServeHTTP, resourceOpts))
	mux.HandleFunc(middleware.WithCORS("PUT "+definitionsPath+"/{id}",
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleUpdate)).ServeHTTP, resourceOpts))
	mux.HandleFunc(middleware.WithCORS("DELETE "+definitionsPath+"/{id}",
		middleware.CorrelationIDMiddleware(http.HandlerFunc(h.HandleDelete)).ServeHTTP, resourceOpts))

	mux.HandleFunc(middleware.WithCORS("OPTIONS "+definitionsPath,
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, collectionOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS "+definitionsPath+"/{id}",
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, resourceOpts))
}

// initializeStore builds the presentation-definition store based on the configured store mode.
<<<<<<< HEAD
func initializeStore() (definitionStoreInterface, *definitionFileBasedStore, definitionStoreInterface, error) {
	storeMode, err := getDefinitionStoreMode()
=======
// Declarative definitions must name configured trust anchors of trustStore.
func initializeStore(
	cfg config.OpenID4VPConfig, trustStore truststore.TrustStoreInterface,
) (definitionStoreInterface, error) {
	storeMode, err := getDefinitionStoreMode(cfg)
>>>>>>> 349806008 (Fixes #5734)
	if err != nil {
		return nil, nil, nil, err
	}

	switch storeMode {
	case serverconst.StoreModeComposite:
		fileStore := newDefinitionFileBasedStore()
		dbStore := newDefinitionStore()
<<<<<<< HEAD
		return newCompositeDefinitionStore(fileStore, dbStore), fileStore, dbStore, nil

	case serverconst.StoreModeDeclarative:
		fileStore := newDefinitionFileBasedStore()
		return fileStore, fileStore, nil, nil
=======
		if err := loadDeclarativeResources(&definitionStorer{store: fileStore}, trustStore); err != nil {
			return nil, err
		}
		return newCompositeDefinitionStore(fileStore, dbStore), nil

	case serverconst.StoreModeDeclarative:
		fileStore := newDefinitionFileBasedStore()
		if err := loadDeclarativeResources(&definitionStorer{store: fileStore}, trustStore); err != nil {
			return nil, err
		}
		return fileStore, nil
>>>>>>> 349806008 (Fixes #5734)

	default:
		return newDefinitionStore(), nil, nil, nil
	}
}

// isDeclarativeModeEnabled checks if immutable-only store mode is enabled for presentation definitions.
func isDeclarativeModeEnabled() bool {
	mode, err := getDefinitionStoreMode()
	return err == nil && mode == serverconst.StoreModeDeclarative
}

// getDefinitionStoreMode determines the store mode for presentation definitions.
//
// Resolution order:
//  1. If OpenID4VP.Store is explicitly configured, validate and use it — an
//     unrecognized value is a hard error so the server cannot boot silently with a
//     mistyped mode.
//  2. Otherwise, fall back to global DeclarativeResources.Enabled:
//     - If enabled: return "declarative"
//     - If disabled: return "mutable"
//
// Returns normalized store mode: "mutable", "declarative", or "composite".
func getDefinitionStoreMode(cfg config.OpenID4VPConfig) (serverconst.StoreMode, error) {
	if cfg.Store != "" {
		mode := serverconst.StoreMode(strings.ToLower(strings.TrimSpace(cfg.Store)))
		switch mode {
		case serverconst.StoreModeMutable, serverconst.StoreModeDeclarative, serverconst.StoreModeComposite:
			return mode, nil
		default:
			return "", fmt.Errorf("invalid openid4vp store mode %q: must be one of %q, %q, or %q",
				cfg.Store,
				serverconst.StoreModeMutable,
				serverconst.StoreModeDeclarative,
				serverconst.StoreModeComposite,
			)
		}
	}

	if declarativeresource.IsDeclarativeModeEnabled() {
		return serverconst.StoreModeDeclarative, nil
	}

	return serverconst.StoreModeMutable, nil
}
