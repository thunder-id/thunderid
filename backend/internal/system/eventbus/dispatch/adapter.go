// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dispatch

import (
	"context"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

// AdapterInterface renders events for one kind of receiver. It holds no state of its own and is shared by
// every dispatcher that names it.
type AdapterInterface interface {
	// Name is the value of a dispatcher's adapter key, for example "set".
	Name() string
	// Events returns the events the adapter can render, each with the category it is published in.
	Events() map[string]eventbus.Category
	// CreateRenderer parses one dispatcher's settings and returns its renderer for that receiver. Unknown or
	// invalid settings are an error, which stops startup.
	CreateRenderer(receiver Receiver, settings map[string]interface{}) (RendererInterface, error)
}

// RendererInterface builds the requests for one event, for one dispatcher.
type RendererInterface interface {
	// Build returns zero, one or many requests: zero when the receiver can act on nothing in the event,
	// many when the adapter splits it. It has no side effects and runs on the dispatcher's worker only.
	Build(ctx context.Context, env eventbus.Envelope, payload eventbus.Payload) ([]Request, error)
}
