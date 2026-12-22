// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package securityevent is the security category of the event bus: changes that tokens issued earlier must
// reflect. Its payloads use exported fields, so a subscriber can store or send them as they are.
package securityevent

import (
	"slices"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
)

var _ eventbus.Payload = TokenRevocation{}

// Category implements eventbus.Payload.
func (TokenRevocation) Category() eventbus.Category {
	return CategorySecurity
}

// IsComplete reports whether the entry has every claim value its Kind matches on, so a receiver can apply
// it. An entry of an unknown Kind is never complete.
func (e RevocationEntry) IsComplete() bool {
	var required []string
	switch e.Kind {
	case EntryKindToken:
		required = []string{e.JTI}
	case EntryKindTokenFamily:
		required = []string{e.TokenFamily}
	case EntryKindSubject:
		required = []string{e.Subject}
	case EntryKindClient:
		required = []string{e.ClientID}
	case EntryKindSubjectScope:
		required = []string{e.Subject, e.Audience, e.Scope}
	case EntryKindSubjectScopeSubtree:
		required = []string{e.Subject, e.Audience, e.Scope, e.ScopeDelimiter}
	case EntryKindScope:
		required = []string{e.Audience, e.Scope}
	default:
		return false
	}
	return !slices.Contains(required, "")
}
