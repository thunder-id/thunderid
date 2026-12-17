// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"context"
	"errors"
	"time"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/eventbus/webhookevent"
)

// fakeRegistry stands in for the event bus: it keeps the fan-out's delivery function, so a test hands it
// events directly, as the bus's at-least-once worker does, without a database.
type fakeRegistry struct {
	guarantees map[eventbus.Category]eventbus.Guarantee
	deliver    eventbus.DeliveryFunc
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{guarantees: make(map[eventbus.Category]eventbus.Guarantee)}
}

func (r *fakeRegistry) Register(category eventbus.Category, _ string, fn eventbus.DeliveryFunc) error {
	if category != webhookevent.Category {
		return errors.New("unexpected category")
	}
	r.deliver = fn
	return nil
}

func (r *fakeRegistry) SetGuarantee(category eventbus.Category, guarantee eventbus.Guarantee) error {
	r.guarantees[category] = guarantee
	return nil
}

// handOver gives the fan-out the webhook payload of an audit event named name, as the bus would after an
// emitter attached it, and returns the fan-out's result. An event that carries no webhook payload is not
// handed over.
func (r *fakeRegistry) handOver(eventID, name string, payload audit.Payload) error {
	webhookPayload, ok := webhookevent.FromAudit(name, payload)
	if !ok {
		return nil
	}
	env := eventbus.Envelope{ID: eventID, Name: name, Category: webhookevent.Category, Time: time.Now().UTC()}
	return r.deliver(context.Background(), env, webhookPayload)
}
