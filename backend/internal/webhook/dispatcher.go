// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"sync"
	"time"

	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
)

// dispatcher sends deliveries from a queue with a pool of workers, and schedules each retry with a timer.
// The queue and the timers are in memory, so a delivery still pending at shutdown is lost.
type dispatcher struct {
	store  *memoryStore
	client syshttp.HTTPClientInterface
	logger *log.Logger
	queue  chan string
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu     sync.Mutex
	timers map[string]*time.Timer
}

// newDispatcher creates a dispatcher. start runs its workers.
func newDispatcher(store *memoryStore, client syshttp.HTTPClientInterface, logger *log.Logger) *dispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	return &dispatcher{
		store:  store,
		client: client,
		logger: logger,
		queue:  make(chan string, queueSize),
		ctx:    ctx,
		cancel: cancel,
		timers: make(map[string]*time.Timer),
	}
}

// start runs the delivery workers.
func (d *dispatcher) start() {
	for range workerCount {
		d.wg.Go(d.run)
	}
}

// Stop stops the workers and the retry timers, waiting at most stopWait for requests in flight.
func (d *dispatcher) Stop() {
	d.cancel()
	d.mu.Lock()
	for id, timer := range d.timers {
		timer.Stop()
		delete(d.timers, id)
	}
	d.mu.Unlock()

	done := make(chan struct{})
	go func() {
		d.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopWait):
		d.logger.Warn(context.Background(), "Webhook workers did not stop in time")
	}
}

// enqueue hands the delivery with id to a worker, or retries the hand-over shortly when the queue is full.
func (d *dispatcher) enqueue(id string) {
	select {
	case d.queue <- id:
	case <-d.ctx.Done():
	default:
		d.schedule(id, requeueDelay)
	}
}

// schedule enqueues the delivery with id after delay.
func (d *dispatcher) schedule(id string, delay time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctx.Err() != nil {
		return
	}
	d.timers[id] = time.AfterFunc(delay, func() {
		d.mu.Lock()
		delete(d.timers, id)
		d.mu.Unlock()
		d.enqueue(id)
	})
}

// run takes deliveries from the queue until the dispatcher stops.
func (d *dispatcher) run() {
	for {
		select {
		case <-d.ctx.Done():
			return
		case id := <-d.queue:
			d.attempt(id)
		}
	}
}

// attempt sends one delivery and records the outcome: delivered, a scheduled retry, or failed.
func (d *dispatcher) attempt(id string) {
	record, ok := d.store.getDelivery(id)
	if !ok || record.delivery.Status != deliveryStatusPending {
		return
	}
	sub, ok := d.store.getSubscription(record.subscriptionID)
	if !ok || sub.subscription.Status != subscriptionStatusEnabled {
		d.store.updateDelivery(id, func(delivery *Delivery) {
			delivery.Status = deliveryStatusCancelled
			delivery.NextAttemptAt = nil
		})
		return
	}

	statusCode, err := d.send(d.ctx, sub, id, record.body)
	if d.ctx.Err() != nil {
		return
	}

	var retryAt *time.Time
	updated := d.store.updateDelivery(id, func(delivery *Delivery) {
		delivery.Attempts++
		delivery.LastStatusCode = statusCode
		delivery.LastError = ""
		delivery.NextAttemptAt = nil
		switch {
		case err == nil && statusCode >= 200 && statusCode < 300:
			delivery.Status = deliveryStatusDelivered
		case err == nil && statusCode == http.StatusGone:
			delivery.Status = deliveryStatusFailed
		case delivery.Attempts > len(retrySchedule):
			delivery.Status = deliveryStatusFailed
			if err != nil {
				delivery.LastError = errorKind(err)
			}
		default:
			if err != nil {
				delivery.LastError = errorKind(err)
			}
			next := time.Now().UTC().Add(withJitter(retrySchedule[delivery.Attempts-1]))
			delivery.NextAttemptAt = &next
			retryAt = &next
		}
	})

	if err == nil && statusCode == http.StatusGone {
		d.store.updateSubscription(sub.subscription.ID, func(s *storedSubscription) {
			s.subscription.Status = subscriptionStatusDisabled
			s.subscription.DisabledReason = disabledReasonGone
		})
		d.logger.Warn(d.ctx, "Webhook endpoint returned 410, subscription disabled",
			log.String("subscriptionID", sub.subscription.ID))
	}
	if retryAt != nil {
		d.schedule(id, time.Until(*retryAt))
	}
	d.logger.Debug(d.ctx, "Webhook delivery attempted", log.String("deliveryID", id),
		log.String("status", updated.Status), log.Int("statusCode", statusCode))
}

// send POSTs body to the subscription's endpoint, signed with its active secrets, and returns the status code.
func (d *dispatcher) send(ctx context.Context, sub storedSubscription, msgID string, body []byte) (int, error) {
	timestamp := time.Now().Unix()
	signature, err := signatureHeader(activeSecrets(sub, time.Now()), msgID, timestamp, body)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.subscription.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(headerWebhookID, msgID)
	req.Header.Set(headerWebhookTimestamp, strconv.FormatInt(timestamp, 10))
	req.Header.Set(headerWebhookSignature, signature)

	resp, err := d.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBodyBytes))
	return resp.StatusCode, nil
}

// activeSecrets returns the secrets a delivery is signed with: the current one, and the previous one
// while its overlap lasts.
func activeSecrets(sub storedSubscription, now time.Time) []string {
	secrets := []string{sub.secret}
	expiresAt := sub.subscription.PreviousSecretExpiresAt
	if sub.previousSecret != "" && expiresAt != nil && now.Before(*expiresAt) {
		secrets = append(secrets, sub.previousSecret)
	}
	return secrets
}

// errorKind names a failed request without its detail, which can hold the receiver's address.
func errorKind(err error) string {
	var timeoutErr interface{ Timeout() bool }
	if errors.As(err, &timeoutErr) && timeoutErr.Timeout() {
		return "timeout"
	}
	return "connection_error"
}
