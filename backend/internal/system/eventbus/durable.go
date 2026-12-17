// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

// record writes one EVENT_DELIVERY row for each at-least-once delivery, in one transaction, and wakes the
// subscribers' workers. The rows are written on a context of their own, so a client that disconnects
// after the change committed does not lose the event, and a transaction on the caller's context is not reused.
func (s *eventBusService) record(ctx context.Context, deliveries []durableDelivery) error {
	payloads := make(map[Category][]byte)
	rows := make([]DeliveryRow, 0, len(deliveries))
	for _, d := range deliveries {
		data, ok := payloads[d.env.Category]
		if !ok {
			var err error
			if data, err = json.Marshal(d.payload); err != nil {
				return fmt.Errorf("failed to serialize a payload of category %s: %w", d.env.Category, err)
			}
			payloads[d.env.Category] = data
		}
		envelope, err := json.Marshal(d.env)
		if err != nil {
			return fmt.Errorf("failed to serialize an envelope: %w", err)
		}
		id, err := utils.GenerateUUIDv7()
		if err != nil {
			return fmt.Errorf("%w: %w", errEventID, err)
		}
		rows = append(rows, DeliveryRow{
			ID:           id,
			EventID:      d.env.ID,
			SubscriberID: d.sub.id,
			Envelope:     envelope,
			Payload:      data,
		})
	}
	if s.store == nil {
		return errNoDeliveryStore
	}
	if err := s.store.Insert(context.Background(), deployment.Resolve(ctx), rows, time.Now().UTC()); err != nil {
		return err
	}
	for _, d := range deliveries {
		d.sub.wake()
	}
	return nil
}

// wake tells the subscriber's at-least-once worker that a row is due, without blocking.
func (s *subscription) wake() {
	select {
	case s.woken <- struct{}{}:
	default:
	}
}

// runDurable claims and delivers the subscriber's due rows until the bus stops. It waits for a wake or the
// poll interval when no row is due.
func (s *subscription) runDurable(bus *eventBusService) {
	deploymentID := deployment.Resolve(context.Background())
	for {
		if bus.ctx.Err() != nil {
			return
		}
		delivered := s.deliverNext(bus, deploymentID)
		if delivered {
			continue
		}
		select {
		case <-bus.stopping:
			return
		case <-s.woken:
		case <-time.After(pollInterval):
		}
	}
}

// deliverNext delivers the subscriber's next due row and records the result. It reports whether a row was
// found, so the worker goes straight on to the next one.
func (s *subscription) deliverNext(bus *eventBusService, deploymentID string) bool {
	ctx := context.Background()
	now := time.Now().UTC()
	row, err := bus.store.Claim(ctx, deploymentID, s.id, bus.workerID, now, now.Add(claimTimeout))
	if err != nil {
		s.logger.Error(ctx, "Failed to claim an event delivery", log.Error(err))
		return false
	}
	if row == nil {
		return false
	}

	var env Envelope
	if err := json.Unmarshal(row.Envelope, &env); err != nil {
		s.finish(ctx, bus, deploymentID, row, env, Permanent(fmt.Errorf("unreadable envelope: %w", err)))
		return true
	}
	deliveryCtx, cancel := context.WithTimeout(sysContext.WithTraceID(bus.ctx, env.TraceID), deliveryTimeout)
	err = s.call(deliveryCtx, delivery{env: env, payload: storedPayload{category: env.Category, data: row.Payload}})
	cancel()
	s.finish(ctx, bus, deploymentID, row, env, err)
	return true
}

// call delivers one event and turns a panic into an error.
func (s *subscription) call(ctx context.Context, d delivery) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("subscriber panicked: %v", r)
		}
	}()
	return s.deliver(ctx, d.env, d.payload)
}

// finish deletes a delivered row, retries a failed one after a backoff, and marks it failed after the last
// attempt or a permanent error.
func (s *subscription) finish(ctx context.Context, bus *eventBusService, deploymentID string, row *DeliveryRow,
	env Envelope, deliveryErr error) {
	fields := []log.Field{log.String("eventID", row.EventID), log.String("event", env.Name),
		log.Int("attempt", row.Attempts)}
	var storeErr error
	var permanent permanentError
	switch {
	case deliveryErr == nil:
		storeErr = bus.store.Remove(ctx, deploymentID, row.ID, bus.workerID)
	case errors.As(deliveryErr, &permanent) || row.Attempts >= maxAttempts:
		s.logger.Error(ctx, "Event delivery failed and will not be retried", append(fields, log.Error(deliveryErr))...)
		storeErr = bus.store.Fail(ctx, deploymentID, row.ID, bus.workerID, deliveryErr.Error())
	default:
		s.logger.Warn(ctx, "Event delivery failed and will be retried", append(fields, log.Error(deliveryErr))...)
		storeErr = bus.store.Release(ctx, deploymentID, row.ID, bus.workerID,
			time.Now().UTC().Add(backoff(row.Attempts)), deliveryErr.Error())
	}
	if storeErr != nil {
		// The row keeps its claim, so it is delivered again once the claim expires.
		s.logger.Error(ctx, "Failed to record the result of an event delivery", append(fields, log.Error(storeErr))...)
	}
}

// backoff returns the wait after the given attempt: initialBackoff doubled for each earlier attempt, up to
// maxBackoff.
func backoff(attempt int) time.Duration {
	wait := initialBackoff
	for i := 1; i < attempt && wait < maxBackoff; i++ {
		wait *= 2
	}
	return min(wait, maxBackoff)
}
