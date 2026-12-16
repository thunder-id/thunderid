// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package dpop

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// nonceBytes is the size of the random value behind a DPoP nonce.
const nonceBytes = 16

// nonceIssuer issues and checks the server-provided DPoP nonces of RFC 9449 section 8.
//
// Nonces live in the runtime store, so every node of a deployment accepts the nonces of the others.
// One nonce is handed out for half of its lifetime, then replaced, so the store grows by two entries per
// lifetime rather than one per response, and a nonce a client just received is still good for at least
// half of the lifetime. A client may present a nonce more than once while it is valid (section 8).
type nonceIssuer struct {
	store    providers.RuntimeStoreProvider
	ttl      time.Duration
	now      func() time.Time
	mu       sync.Mutex
	current  string
	rotateAt time.Time
}

func newNonceIssuer(store providers.RuntimeStoreProvider, ttl time.Duration) *nonceIssuer {
	return &nonceIssuer{store: store, ttl: ttl, now: time.Now}
}

// issue returns the nonce to hand out now, creating and storing a new one when the current one is due
// for replacement.
func (n *nonceIssuer) issue(ctx context.Context) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	if n.current != "" && n.now().Before(n.rotateAt) {
		return n.current, nil
	}
	raw := make([]byte, nonceBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("dpop nonce: %w", err)
	}
	nonce := base64.RawURLEncoding.EncodeToString(raw)
	ttlSeconds := int64(n.ttl / time.Second)
	if err := n.store.Put(ctx, providers.NamespaceDPoPNonce, nonce, []byte{1}, ttlSeconds); err != nil {
		return "", fmt.Errorf("dpop nonce store: %w", err)
	}
	n.current = nonce
	n.rotateAt = n.now().Add(n.ttl / 2)
	return nonce, nil
}

// valid reports whether the nonce was issued by this deployment and has not expired.
func (n *nonceIssuer) valid(ctx context.Context, nonce string) (bool, error) {
	if nonce == "" {
		return false, nil
	}
	data, err := n.store.Get(ctx, providers.NamespaceDPoPNonce, nonce)
	if err != nil {
		return false, fmt.Errorf("dpop nonce store: %w", err)
	}
	return data != nil, nil
}
