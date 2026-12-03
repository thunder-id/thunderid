// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package backchannel

import (
	"time"

	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// Initialize builds the dispatcher. The composition root registers it on the session termination hook, starts it once
// the server is about to serve, and stops it during graceful shutdown. Logout tokens are delivered through a client
// from outbound that follows no redirects, and each participant's outcome is audited on bus. While back-channel logout
// is disabled, it returns a stand-in that only audits each participant as not supported.
func Initialize(
	tokens tokenservice.TokenBuilderInterface,
	clients providers.ActorProvider,
	events providers.ObservabilityProvider,
	bus eventbus.EventBusInterface,
	cfg oauthconfig.Config,
	outbound syshttp.OutboundClientFactoryInterface,
) DispatcherInterface {
	bcl := cfg.OAuth.Logout.Backchannel
	if !bcl.IsEnabled() {
		return &disabledDispatcher{bus: bus}
	}
	httpClient := outbound.NewHTTPClientWithoutRedirects(time.Duration(bcl.RequestTimeout) * time.Second)
	return newDispatcher(bcl, tokens, clients, httpClient, events, bus)
}
