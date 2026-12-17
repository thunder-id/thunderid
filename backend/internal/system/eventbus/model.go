// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"context"
	"time"
)

// Guarantee is how the events of a category reach its subscribers.
type Guarantee string

const (
	// BestEffort delivers from an in-memory queue on the publishing node. A full queue, an abrupt stop, or a
	// failed delivery loses the event.
	BestEffort Guarantee = "best_effort"
	// AtLeastOnce records the event in the EVENT_DELIVERY table when it is published, one row per subscriber,
	// and delivers it from there until the subscriber accepts it. Any node can deliver any row.
	AtLeastOnce Guarantee = "at_least_once"
)

// Category is the purpose of an event, for example audit. A payload of a category puts the event in it.
type Category string

// Envelope holds the fields the framework fills in on every event.
type Envelope struct {
	// ID is unique per event, a UUID v7 so that IDs sort by time.
	ID string `json:"id"`
	// Name identifies the attempted action, for example user.create.
	Name string `json:"name"`
	// Category is the category of the payload delivered with this envelope.
	Category Category `json:"category"`
	// Time is when the event was published, in UTC to the microsecond.
	Time time.Time `json:"time"`
	// TraceID is the correlation ID of the request. A caller can supply it, so it is not trusted.
	TraceID string `json:"traceId,omitempty"`
}

// DeliveryFunc receives an event for one subscriber. Its ctx is canceled when Stop gives up waiting.
type DeliveryFunc func(ctx context.Context, env Envelope, payload Payload) error

// delivery is one event on its way to one subscriber, with only that subscriber's payload.
type delivery struct {
	env     Envelope
	payload Payload
}

// storedPayload is a payload read back from an EVENT_DELIVERY row. The subscriber decodes it into its own
// payload type, so the bus needs no registry of payload types.
type storedPayload struct {
	category Category
	data     []byte
}

// Category implements Payload.
func (p storedPayload) Category() Category {
	return p.category
}

// durableDelivery is one event on its way to one at-least-once subscriber, before it is recorded.
type durableDelivery struct {
	sub     *subscription
	env     Envelope
	payload Payload
}

// permanentError marks a failed delivery that can never succeed, so it is not retried.
type permanentError struct {
	err error
}

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent marks err as a failure no retry can fix, such as a payload the subscriber cannot read. An
// at-least-once row that fails with it is marked failed at once.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err: err}
}
