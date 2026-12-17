// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

const (
	categoryDurable Category = "test_durable"

	rowStatusPending = "pending"
	rowStatusFailed  = "failed"
)

// durablePayload is a payload of an at-least-once category, with exported fields so that it is stored.
type durablePayload struct {
	Value string `json:"value"`
}

func (durablePayload) Category() Category { return categoryDurable }

// fakeRow is a row of the fake store.
type fakeRow struct {
	DeliveryRow
	status    string
	next      time.Time
	claimedBy string
	lastError string
}

// fakeStore is an in-memory EVENT_DELIVERY table.
type fakeStore struct {
	mu        sync.Mutex
	rows      map[string]*fakeRow
	inserts   int
	insertErr error
}

func newFakeStore() *fakeStore {
	return &fakeStore{rows: make(map[string]*fakeRow)}
}

func (f *fakeStore) Insert(_ context.Context, _ string, rows []DeliveryRow, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.insertErr != nil {
		return f.insertErr
	}
	f.inserts++
	for _, row := range rows {
		f.rows[row.ID] = &fakeRow{DeliveryRow: row, status: rowStatusPending, next: now}
	}
	return nil
}

func (f *fakeStore) Claim(_ context.Context, _, subscriberID, workerID string, now, _ time.Time) (
	*DeliveryRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, row := range f.rows {
		if row.SubscriberID == subscriberID && row.status == rowStatusPending && row.claimedBy == "" &&
			!row.next.After(now) {
			row.claimedBy = workerID
			row.Attempts++
			claimed := row.DeliveryRow
			return &claimed, nil
		}
	}
	return nil, nil
}

func (f *fakeStore) Remove(_ context.Context, _, id, workerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.rows[id]; ok && row.claimedBy == workerID {
		delete(f.rows, id)
	}
	return nil
}

func (f *fakeStore) Release(_ context.Context, _, id, workerID string, next time.Time, lastError string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.rows[id]; ok && row.claimedBy == workerID {
		row.claimedBy, row.next, row.lastError = "", next, lastError
	}
	return nil
}

func (f *fakeStore) Fail(_ context.Context, _, id, workerID, lastError string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if row, ok := f.rows[id]; ok && row.claimedBy == workerID {
		row.claimedBy, row.status, row.lastError = "", rowStatusFailed, lastError
	}
	return nil
}

// snapshot returns a copy of every row of subscriberID.
func (f *fakeStore) snapshot(subscriberID string) []fakeRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []fakeRow
	for _, row := range f.rows {
		if row.SubscriberID == subscriberID {
			rows = append(rows, *row)
		}
	}
	return rows
}

// makeDue makes every released row of subscriberID due now.
func (f *fakeStore) makeDue(subscriberID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, row := range f.rows {
		if row.SubscriberID == subscriberID {
			row.next = time.Time{}
		}
	}
}

// durableSubscriber records what it receives and returns the next queued result.
type durableSubscriber struct {
	mu       sync.Mutex
	received []durablePayload
	ids      []string
	results  []error
}

func (d *durableSubscriber) Handle(_ context.Context, env Envelope, payload durablePayload) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.received = append(d.received, payload)
	d.ids = append(d.ids, env.ID)
	if len(d.results) == 0 {
		return nil
	}
	result := d.results[0]
	d.results = d.results[1:]
	return result
}

func (d *durableSubscriber) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.received)
}

type DurableTestSuite struct {
	suite.Suite
	bus     *eventBusService
	reg     RegistryInterface
	stopper StopperInterface
	store   *fakeStore
}

func TestDurableTestSuite(t *testing.T) {
	suite.Run(t, new(DurableTestSuite))
}

func (s *DurableTestSuite) SetupTest() {
	s.store = newFakeStore()
	bus, reg, stopper := InitializeWithStore(s.store)
	s.bus = bus.(*eventBusService)
	s.reg, s.stopper = reg, stopper
	s.Require().NoError(reg.SetGuarantee(categoryDurable, AtLeastOnce))
}

func (s *DurableTestSuite) TearDownTest() {
	s.stopper.Stop()
}

func (s *DurableTestSuite) subscribe(id string, sub *durableSubscriber) {
	s.Require().NoError(Subscribe[durablePayload](s.reg, id, sub))
}

func (s *DurableTestSuite) publish(value string) {
	ctx := context.Background()
	s.Require().NoError(s.bus.Publish(ctx, NewEvent(ctx, testEventName).With(durablePayload{Value: value})))
}

func (s *DurableTestSuite) TestAnEventIsRecordedDecodedDeliveredAndRemoved() {
	sub := &durableSubscriber{}
	s.subscribe("fan-out", sub)

	s.publish("v1")

	s.Eventually(func() bool { return sub.count() == 1 }, time.Second, 5*time.Millisecond)
	s.Equal([]durablePayload{{Value: "v1"}}, sub.received)
	s.Eventually(func() bool { return len(s.store.snapshot("fan-out")) == 0 }, time.Second, 5*time.Millisecond)
}

func (s *DurableTestSuite) TestEachSubscriberGetsItsOwnRowInOneWriteAndRetriesAlone() {
	ok := &durableSubscriber{}
	failing := &durableSubscriber{results: []error{errHandlerFailed}}
	s.subscribe("ok", ok)
	s.subscribe("failing", failing)

	s.publish("v1")

	s.Equal(1, s.store.inserts)
	s.Eventually(func() bool {
		rows := s.store.snapshot("failing")
		return len(rows) == 1 && rows[0].lastError == errHandlerFailed.Error()
	}, time.Second, 5*time.Millisecond)
	s.Eventually(func() bool { return len(s.store.snapshot("ok")) == 0 }, time.Second, 5*time.Millisecond)

	s.store.makeDue("failing")
	s.bus.subs["failing"].wake()

	s.Eventually(func() bool { return len(s.store.snapshot("failing")) == 0 }, time.Second, 5*time.Millisecond)
	s.Equal(1, ok.count())
	s.Equal(2, failing.count())
	s.Equal(failing.ids[0], failing.ids[1])
}

func (s *DurableTestSuite) TestAPermanentErrorMarksTheRowFailed() {
	sub := &durableSubscriber{results: []error{Permanent(errHandlerFailed)}}
	s.subscribe("fan-out", sub)

	s.publish("v1")

	s.Eventually(func() bool {
		rows := s.store.snapshot("fan-out")
		return len(rows) == 1 && rows[0].status == rowStatusFailed
	}, time.Second, 5*time.Millisecond)
	s.Equal(1, sub.count())
}

func (s *DurableTestSuite) TestTheLastAttemptMarksTheRowFailed() {
	sub := &durableSubscriber{results: []error{errHandlerFailed}}
	s.subscribe("fan-out", sub)
	s.store.mu.Lock()
	s.store.rows["r1"] = &fakeRow{DeliveryRow: DeliveryRow{ID: "r1", SubscriberID: "fan-out",
		Envelope: []byte(`{"id":"e1","name":"user.create","category":"test_durable"}`),
		Payload:  []byte(`{"value":"v1"}`), Attempts: maxAttempts - 1}, status: rowStatusPending}
	s.store.mu.Unlock()

	s.bus.subs["fan-out"].wake()

	s.Eventually(func() bool {
		rows := s.store.snapshot("fan-out")
		return len(rows) == 1 && rows[0].status == rowStatusFailed
	}, time.Second, 5*time.Millisecond)
}

func (s *DurableTestSuite) TestAnUnreadablePayloadIsFailedWithoutRetry() {
	sub := &durableSubscriber{}
	s.subscribe("fan-out", sub)
	s.store.mu.Lock()
	s.store.rows["r1"] = &fakeRow{DeliveryRow: DeliveryRow{ID: "r1", SubscriberID: "fan-out",
		Envelope: []byte(`{"id":"e1","name":"user.create","category":"test_durable"}`),
		Payload:  []byte(`not json`)}, status: rowStatusPending}
	s.store.mu.Unlock()

	s.bus.subs["fan-out"].wake()

	s.Eventually(func() bool {
		rows := s.store.snapshot("fan-out")
		return len(rows) == 1 && rows[0].status == rowStatusFailed
	}, time.Second, 5*time.Millisecond)
	s.Zero(sub.count())
}

func (s *DurableTestSuite) TestAFailedWriteFailsThePublish() {
	s.subscribe("fan-out", &durableSubscriber{})
	s.store.insertErr = errors.New("database unavailable")

	ctx := context.Background()
	err := s.bus.Publish(ctx, NewEvent(ctx, testEventName).With(durablePayload{Value: "v1"}))

	s.ErrorIs(err, s.store.insertErr)
}

func (s *DurableTestSuite) TestABestEffortCategoryOfTheSameEventIsQueued() {
	durable := &durableSubscriber{}
	s.subscribe("fan-out", durable)
	received := make(chan payloadOne, 1)
	s.Require().NoError(s.reg.Register(categoryOne, "queue", func(_ context.Context, _ Envelope, p Payload) error {
		received <- p.(payloadOne)
		return nil
	}))

	ctx := context.Background()
	s.Require().NoError(s.bus.Publish(ctx, NewEvent(ctx, testEventName).
		With(durablePayload{Value: "v1"}).With(payloadOne{value: "q"})))

	s.Equal(payloadOne{value: "q"}, <-received)
	s.Eventually(func() bool { return durable.count() == 1 }, time.Second, 5*time.Millisecond)
	s.Equal(1, s.store.inserts)
}

func (s *DurableTestSuite) TestAGuaranteeIsSetBeforeAnySubscriberRegisters() {
	s.subscribe("fan-out", &durableSubscriber{})

	s.ErrorIs(s.reg.SetGuarantee(categoryDurable, BestEffort), errGuaranteeAfterRegister)
	s.ErrorIs(s.reg.SetGuarantee(categoryTwo, Guarantee("exactly_once")), errUnknownGuarantee)
}

func (s *DurableTestSuite) TestABusWithoutAStoreOffersOnlyBestEffort() {
	_, reg, stopper := Initialize()
	defer stopper.Stop()

	s.ErrorIs(reg.SetGuarantee(categoryDurable, AtLeastOnce), errNoDeliveryStore)
	s.NoError(reg.SetGuarantee(categoryDurable, BestEffort))
}

func (s *DurableTestSuite) TestBackoffDoublesUpToTheCap() {
	s.Equal(initialBackoff, backoff(1))
	s.Equal(2*initialBackoff, backoff(2))
	s.Equal(8*initialBackoff, backoff(4))
	s.Equal(maxBackoff, backoff(maxAttempts))
}

func (s *DurableTestSuite) TestPermanentOfNilIsNil() {
	s.NoError(Permanent(nil))
	s.ErrorIs(Permanent(errHandlerFailed), errHandlerFailed)
}
