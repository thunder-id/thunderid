// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/webhookevent"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/middleware"
)

// subscriberID is the stable subscriber ID of the webhook fan-out on the event bus.
const subscriberID = "webhook-fanout"

// StopperInterface stops the delivery workers.
type StopperInterface interface {
	// Stop stops the delivery workers, waiting a bounded time for requests in flight.
	Stop()
}

// Initialize creates the webhook service, makes the webhook category at-least-once and subscribes the fan-out
// to it on the bus that registry belongs to, starts the delivery workers, and registers the management routes.
// Deliveries go through clients, which refuse private addresses unless the deployment allows them.
func Initialize(mux *http.ServeMux, registry eventbus.RegistryInterface,
	clients syshttp.OutboundClientFactoryInterface, cfg Config) (WebhookServiceInterface, StopperInterface, error) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	store := newMemoryStore()
	dispatcher := newDispatcher(store, clients.NewHTTPClientWithoutRedirects(requestTimeout), logger)
	service := newWebhookService(cfg, store, dispatcher, logger)

	if err := registry.SetGuarantee(webhookevent.Category, eventbus.AtLeastOnce); err != nil {
		return nil, nil, fmt.Errorf("failed to make the webhook category at-least-once: %w", err)
	}
	if err := eventbus.Subscribe[webhookevent.Payload](registry, subscriberID,
		eventListener{service: service}); err != nil {
		return nil, nil, fmt.Errorf("failed to subscribe the webhook fan-out: %w", err)
	}
	dispatcher.start()
	registerRoutes(mux, newWebhookHandler(service))
	return service, dispatcher, nil
}

// registerRoutes registers the webhook management routes.
func registerRoutes(mux *http.ServeMux, h *webhookHandler) {
	cors := func(methods ...string) middleware.CORSOptions {
		return middleware.CORSOptions{
			AllowedMethods:   methods,
			AllowedHeaders:   middleware.DefaultAllowedHeaders,
			AllowCredentials: true,
			MaxAge:           600,
		}
	}
	noContent := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	route := func(path string, opts middleware.CORSOptions, handlers map[string]http.HandlerFunc) {
		for method, handler := range handlers {
			mux.HandleFunc(middleware.WithCORS(method+" "+path, handler, opts))
		}
		mux.HandleFunc(middleware.WithCORS("OPTIONS "+path, noContent, opts))
	}

	route("/webhook-event-types", cors("GET"), map[string]http.HandlerFunc{
		"GET": h.HandleEventTypesRequest,
	})
	route("/webhook-subscriptions", cors("GET", "POST"), map[string]http.HandlerFunc{
		"GET":  h.HandleListRequest,
		"POST": h.HandleCreateRequest,
	})
	route("/webhook-subscriptions/{id}", cors("GET", "PUT", "DELETE"), map[string]http.HandlerFunc{
		"GET":    h.HandleGetRequest,
		"PUT":    h.HandleUpdateRequest,
		"DELETE": h.HandleDeleteRequest,
	})
	route("/webhook-subscriptions/{id}/rotate-secret", cors("POST"), map[string]http.HandlerFunc{
		"POST": h.HandleRotateSecretRequest,
	})
	route("/webhook-subscriptions/{id}/test", cors("POST"), map[string]http.HandlerFunc{
		"POST": h.HandleTestRequest,
	})
	route("/webhook-subscriptions/{id}/deliveries", cors("GET"), map[string]http.HandlerFunc{
		"GET": h.HandleDeliveriesRequest,
	})
	route("/webhook-subscriptions/{id}/deliveries/{deliveryId}/redeliver", cors("POST"),
		map[string]http.HandlerFunc{"POST": h.HandleRedeliverRequest})
}
