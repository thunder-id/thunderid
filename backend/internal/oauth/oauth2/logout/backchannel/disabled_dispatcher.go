// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package backchannel

import (
	"context"

	"github.com/thunder-id/thunderid/internal/flow/session"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

// disabledDispatcher stands in for the dispatcher while back-channel logout is disabled. It asks no application to
// sign out, so it audits each application of an ended session once as not supported, as the dispatcher audits one
// that registered no URI.
type disabledDispatcher struct {
	bus eventbus.EventBusInterface
}

// OnEvent implements eventlistener.Listener.
func (d *disabledDispatcher) OnEvent(ctx context.Context, ended session.TerminatedSession) {
	traceID := syscontext.GetTraceID(ctx)
	seen := make(map[string]bool, len(ended.Participants))
	for _, p := range ended.Participants {
		if seen[p.AppID] {
			continue
		}
		seen[p.AppID] = true
		auditNotification(d.bus, &job{traceID: traceID, sessionID: ended.SessionID, appID: p.AppID,
			trigger: ended.Reason}, notificationNotSupported, "")
	}
}

// Start implements DispatcherInterface. There is nothing to start.
func (d *disabledDispatcher) Start(context.Context) {}

// Stop implements DispatcherInterface. There is nothing to stop.
func (d *disabledDispatcher) Stop() {}
