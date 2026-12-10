// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/internal/attributeverification"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize initializes the user service and registers its routes.
//
// valueCapturer is optional. Given one, the service hands it every credential it sets on a user, so
// the values the user's export refers to are kept where a reference finds them. bus is required: the
// service publishes the audit event of every user it creates, updates or deletes on it.
func Initialize(
	mux *http.ServeMux,
	entityService entity.EntityServiceInterface,
	ouService oupkg.OrganizationUnitServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	governance identitygovernance.IdentityGovernanceServiceInterface,
	verification attributeverification.AttributeVerificationServiceInterface,
	sharingService sharing.SharingServiceInterface,
	valueCapturer declarativeresource.ValueCapturer,
	bus eventbus.EventBusInterface,
	projectValidator projectOUValidator,
) (ConfigurableUserService, oupkg.OUUserResolver, declarativeresource.ResourceExporter, error) {
	if bus == nil {
		return nil, nil, nil, errNilEventBus
	}

	// Step 1: Create service with entity service
	userService := newUserService(authzService, entityService, ouService, entityTypeService, governance,
		verification, valueCapturer, sharingService, bus, projectValidator)
	userService.managed = managedresource.GetStore()
	sharingService.RegisterResourceType(userService.sharingDeclaration)
	entityService.RegisterSharedCategory(providers.EntityCategoryUser, UserSharingType)

	// Step 2: Load user-specific indexed attributes into the entity store.
	if err := entityService.LoadIndexedAttributes(getUserIndexedAttributes()); err != nil {
		return nil, nil, nil, err
	}

	// Step 3: Load declarative resources if user store mode requires it.
	storeMode := getUserStoreMode()
	if storeMode == serverconst.StoreModeDeclarative || storeMode == serverconst.StoreModeComposite {
		if err := entityService.LoadDeclarativeResources(makeUserDeclarativeConfig(userService)); err != nil {
			return nil, nil, nil, err
		}
		// After the users, since a declared policy names a user that must already be there. The roles a declared
		// policy mandates are applied once SetRoleAssignmentService injects roles, which load after users.
		if err := sharingService.LoadDeclarativeResources(
			context.Background(), makeUserSharingConfig(userService)); err != nil {
			return nil, nil, nil, err
		}
	}

	userHandler := newUserHandler(userService)
	registerRoutes(mux, userHandler)

	// Create resolver for OU package to query user data without cross-DB access
	ouUserResolver := newOUUserResolver(entityService, entityTypeService)

	// Create and return exporter
	exporter := newUserExporter(userService, entityService, sharingService)
	return userService, ouUserResolver, exporter, nil
}

// SetSelfFlowHandleProvider gives the user service the provider that names the self-service flows GET /users/me/meta
// returns. It is bound after the service, once flow management exists.
func SetSelfFlowHandleProvider(service UserServiceInterface, provider selfFlowHandleProvider) error {
	us, ok := service.(*userService)
	if !ok {
		return fmt.Errorf("user service does not support self flow handle provider injection")
	}
	us.selfFlowHandles = provider
	return nil
}

// RegisterSelfTOTPRoutes registers the routes through which a signed-in user reads, sets up and removes their own
// authenticator app. Only a server that signs users in registers them, after binding the authenticator app service
// to the entity service, and only when the authenticator app is not routed to another authentication provider.
func RegisterSelfTOTPRoutes(mux *http.ServeMux, service UserServiceInterface) {
	handler := newUserHandler(service)
	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		ExposedHeaders:   []string{serverconst.WWWAuthenticateHeaderName},
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/me/totp", handler.HandleSelfTOTPGetRequest, opts))
	mux.HandleFunc(middleware.WithCORS("DELETE /users/me/totp", handler.HandleSelfTOTPDeleteRequest, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/totp", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, opts))

	optsRegister := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		ExposedHeaders:   []string{serverconst.WWWAuthenticateHeaderName},
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST /users/me/totp/register/start",
		handler.HandleSelfTOTPRegisterStartRequest, optsRegister))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/totp/register/start",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, optsRegister))
	mux.HandleFunc(middleware.WithCORS("POST /users/me/totp/register/finish",
		handler.HandleSelfTOTPRegisterFinishRequest, optsRegister))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/totp/register/finish",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, optsRegister))
}

// getUserStoreMode determines the store mode for users from config.
func getUserStoreMode() serverconst.StoreMode {
	store := strings.ToLower(strings.TrimSpace(config.GetServerRuntime().Config.User.Store))
	switch serverconst.StoreMode(store) {
	case serverconst.StoreModeMutable, serverconst.StoreModeDeclarative, serverconst.StoreModeComposite:
		return serverconst.StoreMode(store)
	}
	if declarativeresource.IsDeclarativeModeEnabled() {
		return serverconst.StoreModeDeclarative
	}
	return serverconst.StoreModeMutable
}

// isDeclarativeModeEnabled reports whether users load from resource files only.
func isDeclarativeModeEnabled() bool {
	return getUserStoreMode() == serverconst.StoreModeDeclarative
}

// getUserIndexedAttributes returns the indexed attributes configured for users.
func getUserIndexedAttributes() []string {
	return config.GetServerRuntime().Config.User.IndexedAttributes
}

// registerRoutes registers the routes for user management operations.
func registerRoutes(mux *http.ServeMux, userHandler *userHandler) {
	opts1 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST /users", userHandler.HandleUserPostRequest, opts1))
	mux.HandleFunc(middleware.WithCORS("GET /users", userHandler.HandleUserListRequest, opts1))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, opts1))

	opts2 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT", "DELETE", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/",
		func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/users/")
			segments := strings.Split(path, "/")
			r.SetPathValue("id", segments[0])

			if len(segments) == 1 {
				userHandler.HandleUserGetRequest(w, r)
			} else if len(segments) == 2 && segments[1] == "groups" {
				userHandler.HandleUserGroupsGetRequest(w, r)
			} else if len(segments) == 2 && segments[1] == "usages" {
				userHandler.HandleUserUsagesGetRequest(w, r)
			} else if len(segments) == 2 && segments[1] == "ous" {
				userHandler.HandleUserOrganizationUnitsGetRequest(w, r)
			} else if len(segments) == 2 && segments[1] == sharingPoliciesSegment {
				userHandler.HandleSharingPolicyListRequest(w, r)
			} else if isSharingPolicyPath(segments) {
				r.SetPathValue("policyId", segments[2])
				userHandler.HandleSharingPolicyGetRequest(w, r)
			} else if len(segments) == 2 && segments[1] == "overlay-rules" {
				userHandler.HandleOverlayRuleGetRequest(w, r)
			} else {
				http.NotFound(w, r)
			}
		}, opts2))
	// PUT and DELETE dispatch on the whole path, so a sub-path never reaches the user's own handler.
	mux.HandleFunc(middleware.WithCORS("PUT /users/",
		func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/users/")
			segments := strings.Split(path, "/")
			r.SetPathValue("id", segments[0])

			if len(segments) == 1 {
				userHandler.HandleUserPutRequest(w, r)
			} else if isSharingPolicyPath(segments) {
				r.SetPathValue("policyId", segments[2])
				userHandler.HandleSharingPolicyPutRequest(w, r)
			} else {
				http.NotFound(w, r)
			}
		}, opts2))
	mux.HandleFunc(middleware.WithCORS("DELETE /users/",
		func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/users/")
			segments := strings.Split(path, "/")
			r.SetPathValue("id", segments[0])

			if len(segments) == 1 {
				userHandler.HandleUserDeleteRequest(w, r)
			} else if isSharingPolicyPath(segments) {
				r.SetPathValue("policyId", segments[2])
				userHandler.HandleSharingPolicyDeleteRequest(w, r)
			} else {
				http.NotFound(w, r)
			}
		}, opts2))
	mux.HandleFunc(middleware.WithCORS("POST /users/",
		func(w http.ResponseWriter, r *http.Request) {
			path := strings.TrimPrefix(r.URL.Path, "/users/")
			segments := strings.Split(path, "/")
			if len(segments) == 2 && segments[1] == "update-credentials" {
				r.SetPathValue("id", segments[0])
				userHandler.HandleUserCredentialUpdateRequest(w, r)
			} else if len(segments) == 2 && segments[1] == sharingPoliciesSegment {
				r.SetPathValue("id", segments[0])
				userHandler.HandleSharingPolicyPostRequest(w, r)
			} else {
				http.NotFound(w, r)
			}
		}, opts2))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, opts2))

	optsSelf := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "PUT"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		ExposedHeaders:   []string{serverconst.WWWAuthenticateHeaderName},
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/me", userHandler.HandleSelfUserGetRequest, optsSelf))
	mux.HandleFunc(middleware.WithCORS("PUT /users/me", userHandler.HandleSelfUserPutRequest, optsSelf))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, optsSelf))

	optsMeta := middleware.CORSOptions{
		AllowedMethods:   []string{"GET"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/me/meta", userHandler.HandleSelfUserMetadataGetRequest, optsMeta))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/meta", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, optsMeta))

	mux.HandleFunc(middleware.WithCORS("GET /users/me/ous",
		userHandler.HandleSelfOrganizationUnitsGetRequest, optsMeta))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/ous",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, optsMeta))

	optsSelfCredentials := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		ExposedHeaders:   []string{serverconst.WWWAuthenticateHeaderName},
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST /users/me/update-credentials",
		userHandler.HandleSelfUserCredentialUpdateRequest, optsSelfCredentials))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/update-credentials",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, optsSelfCredentials))

	opts3 := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/tree/{path...}",
		userHandler.HandleUserListByPathRequest, opts3))
	mux.HandleFunc(middleware.WithCORS("POST /users/tree/{path...}",
		userHandler.HandleUserPostByPathRequest, opts3))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/tree/{path...}",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, opts3))
}

// isSharingPolicyPath reports whether path segments name one sharing policy: {id}/sharing-policies/{policyId}.
func isSharingPolicyPath(segments []string) bool {
	return len(segments) == 3 && segments[1] == sharingPoliciesSegment && segments[2] != ""
}
