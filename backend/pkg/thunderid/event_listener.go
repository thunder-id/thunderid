// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"context"
	"fmt"
	"maps"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/pkg/thunderid/events"
)

// eventListenerPrefix namespaces the subscriber IDs of host listeners on the event bus.
const eventListenerPrefix = "host:"

// eventListener delivers audit events to a host listener as public events.
type eventListener struct {
	listener events.Listener
}

// Handle converts the audit event and passes it to the host listener.
func (l eventListener) Handle(ctx context.Context, env eventbus.Envelope, payload audit.Payload) error {
	return l.listener(ctx, toPublicEvent(env, payload))
}

// subscribeEventListeners subscribes every host listener to the audit events on registry.
func subscribeEventListeners(registry eventbus.RegistryInterface, listeners map[string]events.Listener) error {
	for id, listener := range listeners {
		if listener == nil {
			return fmt.Errorf("%w: %s", errNilEventListener, id)
		}
		if err := audit.Subscribe(registry, eventListenerPrefix+id, eventListener{listener: listener}); err != nil {
			return err
		}
	}
	return nil
}

// toPublicEvent converts an audit event to the public event.
func toPublicEvent(env eventbus.Envelope, payload audit.Payload) events.Event {
	actor := payload.Actor()
	outcome := payload.Outcome()
	return events.Event{
		ID:         env.ID,
		Name:       env.Name,
		Time:       env.Time,
		TraceID:    env.TraceID,
		Actor:      events.Ref{Type: string(actor.Type), ID: actor.ID},
		OnBehalfOf: toPublicRef(payload.OnBehalfOf()),
		Subject:    toPublicRef(payload.Subject()),
		Target:     toPublicRef(payload.Target()),
		Action:     string(payload.Action()),
		Result:     string(outcome.Result),
		Reason:     outcome.Reason,
		Details:    maps.Clone(payload.Details()),
	}
}

// toPublicRef converts an audit reference to the public one.
func toPublicRef(ref audit.Ref) events.Ref {
	return events.Ref{Type: ref.Type, ID: ref.ID}
}
