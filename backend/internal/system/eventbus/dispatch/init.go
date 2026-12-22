// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package dispatch is event dispatch: it sends selected event bus events to HTTP receivers outside the
// server, such as API gateways. Each configured dispatcher sends one event to one receiver, through an
// adapter that builds the requests that receiver expects. Delivery is best effort: one attempt, no retry.
package dispatch

import (
	"context"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// Initialize validates every dispatcher in cfg and registers each as its own event bus subscription. Any
// invalid dispatcher is an error, returned before any is registered. With event dispatch off it registers
// nothing. It starts no goroutine: dispatchers run on their subscriptions' workers. Dispatchers build their
// clients from outboundClients; a relative CA file is read from serverHome.
func Initialize(cfg config.EventDispatchConfig, serverHome string, registry eventbus.RegistryInterface,
	outboundClients syshttp.OutboundClientFactoryInterface, adapters ...AdapterInterface) error {
	if !cfg.IsEnabled() {
		return nil
	}
	dispatchers, err := buildDispatchers(cfg, serverHome, outboundClients, adapters)
	if err != nil {
		return err
	}
	for _, d := range dispatchers {
		if err := registry.Register(d.category, subscriptionIDPrefix+d.id, d.handle); err != nil {
			return fmt.Errorf("dispatcher %s could not subscribe: %w", d.id, err)
		}
	}
	return nil
}

// buildDispatchers validates cfg and builds its dispatchers.
func buildDispatchers(cfg config.EventDispatchConfig, serverHome string,
	outboundClients syshttp.OutboundClientFactoryInterface, adapters []AdapterInterface) ([]*dispatcher, error) {
	// Checked in seconds, before the conversion, which would overflow for a large value.
	if cfg.RequestTimeout < minRequestTimeoutSeconds || cfg.RequestTimeout > maxRequestTimeoutSeconds {
		return nil, errInvalidRequestTimeout
	}
	timeout := time.Duration(cfg.RequestTimeout) * time.Second
	byName := make(map[string]AdapterInterface, len(adapters))
	for _, adapter := range adapters {
		if _, exists := byName[adapter.Name()]; exists {
			return nil, fmt.Errorf("%w: %s", errDuplicateAdapter, adapter.Name())
		}
		byName[adapter.Name()] = adapter
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "EventDispatch"))
	dispatchers := make([]*dispatcher, 0, len(cfg.Dispatchers))
	seen := make(map[string]struct{}, len(cfg.Dispatchers))
	for _, dc := range cfg.Dispatchers {
		if !isValidDispatcherID(dc.ID) {
			return nil, fmt.Errorf("%w: %q", errInvalidDispatcherID, dc.ID)
		}
		if _, exists := seen[dc.ID]; exists {
			return nil, fmt.Errorf("%w: %s", errDuplicateDispatcherID, dc.ID)
		}
		seen[dc.ID] = struct{}{}
		d, err := buildDispatcher(dc, byName, outboundClients, timeout, serverHome, logger)
		if err != nil {
			return nil, fmt.Errorf("dispatcher %s: %w", dc.ID, err)
		}
		dispatchers = append(dispatchers, d)
	}
	return dispatchers, nil
}

// buildDispatcher validates one dispatcher's settings and builds it.
func buildDispatcher(dc config.EventDispatcherConfig, adapters map[string]AdapterInterface,
	outboundClients syshttp.OutboundClientFactoryInterface, timeout time.Duration, serverHome string,
	logger *log.Logger) (*dispatcher, error) {
	adapter, ok := adapters[dc.Adapter]
	if !ok {
		return nil, fmt.Errorf("%w: %q", errUnknownAdapter, dc.Adapter)
	}
	category, ok := adapter.Events()[dc.Event]
	if !ok {
		return nil, fmt.Errorf("%w: adapter %s, event %q", errUnsupportedEvent, dc.Adapter, dc.Event)
	}
	target, err := parseReceiverURL(dc.URL)
	if err != nil {
		return nil, err
	}
	auth, err := newAuthenticator(dc.Authentication)
	if err != nil {
		return nil, err
	}
	client, err := newHTTPClient(outboundClients, timeout, dc.TLS.CAFile, serverHome)
	if err != nil {
		return nil, err
	}
	renderer, err := adapter.CreateRenderer(Receiver{DispatcherID: dc.ID, URL: target.String()}, dc.Settings)
	if err != nil {
		return nil, fmt.Errorf("invalid settings for adapter %s: %w", dc.Adapter, err)
	}
	logger.Debug(context.Background(), "Built an event dispatcher", log.String("dispatcherID", dc.ID),
		log.String("event", dc.Event), log.String("adapter", dc.Adapter))
	return &dispatcher{id: dc.ID, event: dc.Event, category: category, url: target, renderer: renderer,
		client: client, auth: auth, logger: logger}, nil
}
