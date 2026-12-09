// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowhandoff

import (
	"fmt"
	"net/http"

	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	"github.com/thunder-id/thunderid/internal/system/middleware"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize creates the flow handoff service and registers the invitation API. It returns the service and, for the
// flow's handoff and invite steps only, the recorder that writes its records.
func Initialize(mux *http.ServeMux, authz sysauthz.SystemAuthorizationServiceInterface,
	serverConfig flowconfig.ServerConfigReader, cryptoSvc providers.RuntimeCryptoProvider) (
	FlowHandoffServiceInterface, HandoffRecorderInterface) {
	service := newFlowHandoffService(newHandoffStore(), authz, serverConfig, cryptoSvc)
	registerRoutes(mux, newInvitationHandler(service))
	return service, service
}

// SetFlowRunner gives the service the flow execution service that starts and ends runs of the flow that recorded a
// handoff. It is bound once that service exists, since the flow's executors record handoffs through this one.
func SetFlowRunner(service FlowHandoffServiceInterface, runner flowRunner) error {
	s, ok := service.(*flowHandoffService)
	if !ok {
		return fmt.Errorf("flow handoff service does not support flow runner injection")
	}
	s.runner = runner
	return nil
}

// registerRoutes registers the invitation management routes.
func registerRoutes(mux *http.ServeMux, handler *invitationHandler) {
	readOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"GET"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	writeOpts := middleware.CORSOptions{
		AllowedMethods:   []string{"POST"},
		AllowedHeaders:   middleware.DefaultAllowedHeaders,
		AllowCredentials: true,
		MaxAge:           600,
	}
	noContent := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

	mux.HandleFunc(middleware.WithCORS("GET /users/invitations", handler.HandleListRequest, readOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/invitations", noContent, readOpts))
	mux.HandleFunc(middleware.WithCORS("GET /users/invitations/{id}", handler.HandleGetRequest, readOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/invitations/{id}", noContent, readOpts))
	mux.HandleFunc(middleware.WithCORS("POST /users/invitations/{id}/resend", handler.HandleResendRequest, writeOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/invitations/{id}/resend", noContent, writeOpts))
	mux.HandleFunc(middleware.WithCORS("POST /users/invitations/{id}/revoke", handler.HandleRevokeRequest, writeOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /users/invitations/{id}/revoke", noContent, writeOpts))
	mux.HandleFunc(middleware.WithCORS("POST /flow/handoffs/{id}/resume", handler.HandleResumeRequest, writeOpts))
	mux.HandleFunc(middleware.WithCORS("OPTIONS /flow/handoffs/{id}/resume", noContent, writeOpts))
}
