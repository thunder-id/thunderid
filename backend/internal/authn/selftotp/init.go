// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package selftotp

import (
	"net/http"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/internal/authn/totp"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/user"
)

// Initialize registers the routes through which a signed-in user manages their own authenticator app.
func Initialize(
	mux *http.ServeMux,
	userService user.UserServiceInterface,
	totpService totp.TOTPServiceInterface,
	authnProvider providers.AuthnProviderManager,
	governance identitygovernance.IdentityGovernanceServiceInterface,
) {
	handler := newSelfTOTPHandler(newSelfTOTPService(userService, totpService, authnProvider, governance))

	opts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET", "DELETE"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		ExposedHeaders:   []string{serverconst.WWWAuthenticateHeaderName},
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("GET /users/me/totp", handler.HandleGetRequest, opts))
	mux.HandleFunc(middleware.WithCORS("DELETE /users/me/totp", handler.HandleDeleteRequest, opts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/totp", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, opts))

	optsChange := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		ExposedHeaders:   []string{serverconst.WWWAuthenticateHeaderName},
		AllowCredentials: true,
		MaxAge:           600,
	}
	mux.HandleFunc(middleware.WithCORS("POST /users/me/totp/register/start",
		handler.HandleRegisterStartRequest, optsChange))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/totp/register/start",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, optsChange))
	mux.HandleFunc(middleware.WithCORS("POST /users/me/totp/register/finish",
		handler.HandleRegisterFinishRequest, optsChange))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/me/totp/register/finish",
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}, optsChange))
}
