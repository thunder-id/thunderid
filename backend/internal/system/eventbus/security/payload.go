// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package security is the security category of the event bus: changes that tokens issued earlier must
// reflect. Its payloads use exported fields, so a subscriber can store or send them as they are.
package security

import (
	"time"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

var _ eventbus.Payload = TokenRevocation{}

// TokenRevocation is the security view of one revocation call: the deny-list entries it wrote, in the
// terms of the token claims they match. Its slice is shared by every subscriber, which must not change it.
type TokenRevocation struct {
	// TransactionID is unique per revocation call, so a receiver can tie split deliveries together.
	TransactionID string
	Entries       []RevocationEntry
}

// RevocationEntry is one deny-list entry. Only the claims its Kind matches on are set, except Subject and
// ClientID, which are set where known.
type RevocationEntry struct {
	Kind EntryKind
	// JTI is the jti claim of the revoked token.
	JTI string
	// TokenFamily is the tfid claim of the revoked grant.
	TokenFamily string
	// Subject is the sub claim of the revoked tokens.
	Subject string
	// ClientID is the client_id claim of the revoked tokens.
	ClientID string
	// Audience is the resource server, for the scope kinds.
	Audience string
	// Scope is the revoked scope, or for EntryKindSubjectScopeSubtree the subtree root.
	Scope string
	// ScopeDelimiter separates the levels of a subtree, for EntryKindSubjectScopeSubtree.
	ScopeDelimiter string
	// OUID, when set, limits the entry to tokens issued in that organization unit, by their ouId claim.
	OUID string
	// Cutoff, when set, limits the entry to tokens issued at or before it. When zero, the entry matches
	// every token, whenever it was issued.
	Cutoff time.Time
	// ExpiresAt is when a receiver may forget the entry: no token it matches is valid after it.
	ExpiresAt time.Time
}

// Category implements eventbus.Payload.
func (TokenRevocation) Category() eventbus.Category {
	return CategorySecurity
}
