// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"context"
	"time"
)

// DeliveryRow is one at-least-once delivery: an event recorded for one subscriber.
type DeliveryRow struct {
	ID           string
	EventID      string
	SubscriberID string
	Envelope     []byte
	Payload      []byte
	// Attempts counts the claims of the row, including the current one.
	Attempts int
}

// DeliveryStore persists at-least-once deliveries in the EVENT_DELIVERY table, which every at-least-once
// subscriber shares. The bus does not depend on a database, so the composition root passes one in.
type DeliveryStore interface {
	// Insert records rows in one transaction, so either every subscriber of an event gets its row or none does.
	Insert(ctx context.Context, deploymentID string, rows []DeliveryRow, now time.Time) error
	// Claim claims the subscriber's next due row for workerID until claimExpiresAt, or returns nil when none
	// is due.
	Claim(ctx context.Context, deploymentID, subscriberID, workerID string, now, claimExpiresAt time.Time) (
		*DeliveryRow, error)
	// Remove deletes a delivered row the worker still holds.
	Remove(ctx context.Context, deploymentID, id, workerID string) error
	// Release returns a row the worker holds to pending, due again at next.
	Release(ctx context.Context, deploymentID, id, workerID string, next time.Time, lastError string) error
	// Fail marks a row the worker holds as failed, so it is never claimed again.
	Fail(ctx context.Context, deploymentID, id, workerID, lastError string) error
}
