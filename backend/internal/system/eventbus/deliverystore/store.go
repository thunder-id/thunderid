// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package deliverystore keeps the event bus's at-least-once deliveries in the EVENT_DELIVERY table of the
// runtime persistent database.
package deliverystore

import (
	"context"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

// maxLastErrorLength is the length of the LAST_ERROR column.
const maxLastErrorLength = 1024

// New returns the store on the runtime persistent database.
func New() eventbus.DeliveryStore {
	return deliveryStore{}
}

// deliveryStore is the eventbus.DeliveryStore on the runtime persistent database.
type deliveryStore struct{}

// client returns the runtime persistent database client.
func (deliveryStore) client() (provider.DBClientInterface, error) {
	client, err := provider.GetDBProvider().GetRuntimePersistentDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get the runtime persistent database client: %w", err)
	}
	return client, nil
}

func (s deliveryStore) Insert(ctx context.Context, deploymentID string, rows []eventbus.DeliveryRow,
	now time.Time) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	transactioner, err := client.GetTransactioner()
	if err != nil {
		return fmt.Errorf("failed to get the transactioner: %w", err)
	}
	return transactioner.Transact(ctx, func(txCtx context.Context) error {
		for _, row := range rows {
			if _, err := client.ExecuteContext(txCtx, queryInsertDelivery, row.ID, row.EventID, row.SubscriberID,
				string(row.Envelope), string(row.Payload), now, deploymentID); err != nil {
				return fmt.Errorf("failed to record an event delivery: %w", err)
			}
		}
		return nil
	})
}

func (s deliveryStore) Claim(ctx context.Context, deploymentID, subscriberID, workerID string,
	now, claimExpiresAt time.Time) (*eventbus.DeliveryRow, error) {
	client, err := s.client()
	if err != nil {
		return nil, err
	}
	// Another node can claim the selected row first, so a lost race selects again.
	for range 3 {
		results, err := client.QueryContext(ctx, querySelectDueDelivery, subscriberID, now, deploymentID)
		if err != nil {
			return nil, fmt.Errorf("failed to select a due event delivery: %w", err)
		}
		if len(results) == 0 {
			return nil, nil
		}
		row := eventbus.DeliveryRow{
			ID:           fmt.Sprint(results[0]["id"]),
			EventID:      fmt.Sprint(results[0]["event_id"]),
			SubscriberID: subscriberID,
			Envelope:     bytesOf(results[0]["envelope"]),
			Payload:      bytesOf(results[0]["payload"]),
			Attempts:     intOf(results[0]["attempts"]) + 1,
		}
		claimed, err := client.ExecuteContext(ctx, queryClaimDelivery, workerID, claimExpiresAt, row.ID,
			now, deploymentID)
		if err != nil {
			return nil, fmt.Errorf("failed to claim an event delivery: %w", err)
		}
		if claimed == 1 {
			return &row, nil
		}
	}
	return nil, nil
}

func (s deliveryStore) Remove(ctx context.Context, deploymentID, id, workerID string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	if _, err := client.ExecuteContext(ctx, queryDeleteDelivery, id, workerID, deploymentID); err != nil {
		return fmt.Errorf("failed to delete a delivered event: %w", err)
	}
	return nil
}

func (s deliveryStore) Release(ctx context.Context, deploymentID, id, workerID string, next time.Time,
	lastError string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	if _, err := client.ExecuteContext(ctx, queryReleaseDelivery, next, truncate(lastError), id, workerID,
		deploymentID); err != nil {
		return fmt.Errorf("failed to release an event delivery: %w", err)
	}
	return nil
}

func (s deliveryStore) Fail(ctx context.Context, deploymentID, id, workerID, lastError string) error {
	client, err := s.client()
	if err != nil {
		return err
	}
	if _, err := client.ExecuteContext(ctx, queryFailDelivery, truncate(lastError), id, workerID,
		deploymentID); err != nil {
		return fmt.Errorf("failed to mark an event delivery failed: %w", err)
	}
	return nil
}

// bytesOf returns a TEXT column's value, which drivers return as a string or as bytes.
func bytesOf(value any) []byte {
	switch v := value.(type) {
	case []byte:
		return v
	case string:
		return []byte(v)
	default:
		return nil
	}
}

// intOf returns an INTEGER column's value.
func intOf(value any) int {
	switch v := value.(type) {
	case int64:
		return int(v)
	case int32:
		return int(v)
	case int:
		return v
	default:
		return 0
	}
}

// truncate cuts an error message to the LAST_ERROR column's length.
func truncate(message string) string {
	if len(message) > maxLastErrorLength {
		return message[:maxLastErrorLength]
	}
	return message
}
