// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"slices"
	"sync"
	"time"
)

// memoryStore holds subscriptions and deliveries in memory, so both are lost on restart. Every read
// returns a copy, so a caller cannot change what the store holds.
type memoryStore struct {
	mu            sync.RWMutex
	subscriptions map[string]*storedSubscription
	// deliveries holds each subscription's delivery IDs, oldest first.
	deliveries map[string][]string
	records    map[string]*deliveryRecord
}

// newMemoryStore creates an empty store.
func newMemoryStore() *memoryStore {
	return &memoryStore{
		subscriptions: make(map[string]*storedSubscription),
		deliveries:    make(map[string][]string),
		records:       make(map[string]*deliveryRecord),
	}
}

// createSubscription stores a new subscription.
func (s *memoryStore) createSubscription(sub storedSubscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subscriptions[sub.subscription.ID] = copySubscription(&sub)
}

// getSubscription returns the subscription with id, or false when there is none.
func (s *memoryStore) getSubscription(id string) (storedSubscription, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sub, ok := s.subscriptions[id]
	if !ok {
		return storedSubscription{}, false
	}
	return *copySubscription(sub), true
}

// listSubscriptions returns every subscription, newest first.
func (s *memoryStore) listSubscriptions() []storedSubscription {
	s.mu.RLock()
	defer s.mu.RUnlock()
	subs := make([]storedSubscription, 0, len(s.subscriptions))
	for _, sub := range s.subscriptions {
		subs = append(subs, *copySubscription(sub))
	}
	slices.SortFunc(subs, func(a, b storedSubscription) int {
		return b.subscription.CreatedAt.Compare(a.subscription.CreatedAt)
	})
	return subs
}

// updateSubscription applies change to the subscription with id and returns the result, or false when
// there is none.
func (s *memoryStore) updateSubscription(id string, change func(*storedSubscription)) (storedSubscription, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, ok := s.subscriptions[id]
	if !ok {
		return storedSubscription{}, false
	}
	change(sub)
	sub.subscription.UpdatedAt = time.Now().UTC()
	return *copySubscription(sub), true
}

// deleteSubscription removes the subscription with id and its deliveries.
func (s *memoryStore) deleteSubscription(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subscriptions, id)
	for _, deliveryID := range s.deliveries[id] {
		delete(s.records, deliveryID)
	}
	delete(s.deliveries, id)
}

// addDelivery stores a new delivery and reports whether it did, dropping the subscription's oldest finished
// deliveries beyond the limit.
func (s *memoryStore) addDelivery(record deliveryRecord) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := slices.Clone(s.deliveries[record.subscriptionID])
	// The bus can hand an event over again, so one event is recorded once per subscription.
	if slices.ContainsFunc(ids, func(id string) bool {
		return s.records[id].delivery.EventID == record.delivery.EventID
	}) {
		return false
	}
	s.records[record.delivery.ID] = &record
	ids = append(ids, record.delivery.ID)
	for len(ids) > maxDeliveriesPerSubscription {
		oldest := slices.IndexFunc(ids, func(id string) bool {
			return s.records[id].delivery.Status != deliveryStatusPending
		})
		if oldest < 0 {
			break
		}
		delete(s.records, ids[oldest])
		ids = slices.Delete(ids, oldest, oldest+1)
	}
	s.deliveries[record.subscriptionID] = ids
	return true
}

// getDelivery returns the delivery with id, or false when there is none.
func (s *memoryStore) getDelivery(id string) (deliveryRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[id]
	if !ok {
		return deliveryRecord{}, false
	}
	return *record, true
}

// listDeliveries returns a subscription's deliveries, newest first.
func (s *memoryStore) listDeliveries(subscriptionID string) []Delivery {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := s.deliveries[subscriptionID]
	deliveries := make([]Delivery, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		deliveries = append(deliveries, s.records[ids[i]].delivery)
	}
	return deliveries
}

// updateDelivery applies change to the delivery with id and returns the result, or a zero Delivery when there is none.
func (s *memoryStore) updateDelivery(id string, change func(*Delivery)) Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[id]
	if !ok {
		return Delivery{}
	}
	change(&record.delivery)
	record.delivery.UpdatedAt = time.Now().UTC()
	return record.delivery
}

// cancelPending ends the subscription's pending deliveries that match as cancelled and returns their IDs.
func (s *memoryStore) cancelPending(subscriptionID string, match func(Delivery) bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cancelled []string
	now := time.Now().UTC()
	for _, id := range s.deliveries[subscriptionID] {
		record := s.records[id]
		if record.delivery.Status != deliveryStatusPending || !match(record.delivery) {
			continue
		}
		record.delivery.Status = deliveryStatusCancelled
		record.delivery.NextAttemptAt = nil
		record.delivery.UpdatedAt = now
		cancelled = append(cancelled, id)
	}
	return cancelled
}

// copySubscription returns a copy of sub that shares no slice with it.
func copySubscription(sub *storedSubscription) *storedSubscription {
	c := *sub
	c.subscription.EventTypes = slices.Clone(sub.subscription.EventTypes)
	return &c
}
