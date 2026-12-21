// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package preauthcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// errCodeExists is returned when a code is saved while a record for it already exists.
var errCodeExists = errors.New("pre-authorized code already exists")

// StoreInterface persists pre-authorized codes. Records are keyed by the digest of the code, so a read of
// the store does not reveal redeemable codes.
type StoreInterface interface {
	// Save stores the record of a code until it expires. It fails when the code already has a record.
	Save(ctx context.Context, code string, rec *Record) error
	// Take atomically returns and removes the record of a code, or returns nil when the code is unknown,
	// expired or already taken. Every redemption attempt takes the record first, so concurrent requests
	// for one code are handled one at a time.
	Take(ctx context.Context, code string) (*Record, error)
	// RemoveOffer removes the offer that carried the code in clear, once the code is redeemed or withdrawn.
	RemoveOffer(ctx context.Context, rec *Record) error
}

// store is the runtime store backed StoreInterface.
type store struct {
	runtime providers.RuntimeStoreProvider
}

// newStore creates a pre-authorized code store backed by the runtime store provider.
func newStore(runtime providers.RuntimeStoreProvider) StoreInterface {
	return &store{runtime: runtime}
}

// Save stores the record of a code until it expires.
func (s *store) Save(ctx context.Context, code string, rec *Record) error {
	data, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("failed to marshal pre-authorized code record: %w", err)
	}
	stored, err := s.runtime.PutIfNotExists(ctx, providers.NamespaceVCIPreAuthCode, Digest(code), data,
		ttlUntil(rec.ExpiresAt))
	if err != nil {
		return fmt.Errorf("failed to store pre-authorized code: %w", err)
	}
	if !stored {
		return errCodeExists
	}
	return nil
}

// Take atomically returns and removes the record of a code.
func (s *store) Take(ctx context.Context, code string) (*Record, error) {
	data, err := s.runtime.Take(ctx, providers.NamespaceVCIPreAuthCode, Digest(code))
	if err != nil {
		return nil, fmt.Errorf("failed to take pre-authorized code: %w", err)
	}
	if data == nil {
		return nil, nil
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("failed to decode pre-authorized code record: %w", err)
	}
	if !time.Now().Before(rec.ExpiresAt) {
		return nil, nil
	}
	return &rec, nil
}

// RemoveOffer removes the offer served by reference that carried the code in clear (OpenID4VCI 1.0
// section 4.1.3): once the code is redeemed or withdrawn, nobody should read the offer any more. A wallet
// that mistyped the transaction code can still read it again until then.
func (s *store) RemoveOffer(ctx context.Context, rec *Record) error {
	if rec == nil || rec.OfferID == "" {
		return nil
	}
	if err := s.runtime.Delete(ctx, providers.NamespaceVCIOffer, rec.OfferID); err != nil {
		return fmt.Errorf("failed to remove the credential offer of a pre-authorized code: %w", err)
	}
	return nil
}

// ttlUntil returns the whole seconds remaining until expiresAt, rounded up, with a floor of one second
// so the runtime store always applies a positive TTL.
func ttlUntil(expiresAt time.Time) int64 {
	remaining := time.Until(expiresAt)
	if remaining <= 0 {
		return 1
	}
	return int64((remaining + time.Second - 1) / time.Second)
}
