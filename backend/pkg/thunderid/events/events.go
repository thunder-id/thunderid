// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package events holds the events a ThunderID instance publishes to listeners the host registers with
// thunderid.WithEventListener: every attempt ThunderID audits, such as a user created, a sign-in or a token
// issued, whether it succeeded or failed.
package events

import (
	"context"
	"time"
)

// Listener receives events. Events are delivered asynchronously, in order per listener, after the attempt
// they describe has ended; a listener cannot change its outcome. A returned error is logged.
type Listener func(ctx context.Context, event Event) error

// Event is one audited attempt.
type Event struct {
	// ID is unique per event and sorts by time.
	ID string
	// Name identifies the attempt, for example "user.create" or "application.delete".
	Name string
	// Time is when the event was published, in UTC.
	Time time.Time
	// TraceID is the correlation ID of the request, if any. A caller can supply it, so it is not trusted.
	TraceID string
	// Actor is the principal that made the attempt.
	Actor Ref
	// OnBehalfOf is the principal the actor acted for, if any.
	OnBehalfOf Ref
	// Subject is the principal the attempt was about, if different from the target.
	Subject Ref
	// Target is the resource the attempt acted on.
	Target Ref
	// Action is what was attempted, for example "create".
	Action string
	// Result is how the attempt ended: "succeeded", "denied" or "failed".
	Result string
	// Reason is a stable code for why the attempt did not succeed. Empty on success.
	Reason string
	// Details holds further facts about the attempt, by name.
	Details map[string]string
}

// Ref identifies a principal or resource by type and ID. Both are empty when there is none.
type Ref struct {
	// Type is the kind of principal or resource, for example "user" or "application".
	Type string
	// ID is its identifier. An anonymous actor has none.
	ID string
}
