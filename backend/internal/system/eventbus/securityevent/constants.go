// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package securityevent

import "github.com/thunder-id/thunderid/internal/system/eventbus"

// CategorySecurity is the category of security payloads: changes that tokens issued earlier must reflect,
// such as revocations.
const CategorySecurity eventbus.Category = "security"

// EventTokenRevocation names the recording of token revocations, whatever change caused them. It
// carries a TokenRevocation payload.
const EventTokenRevocation = "token.revocation"

// EntryKind names what a revocation entry matches, in the terms of the token claims it compares.
type EntryKind string

const (
	// EntryKindToken matches one token by its jti claim.
	EntryKindToken EntryKind = "token"
	// EntryKindTokenFamily matches every token of one authorization grant by its tfid claim.
	EntryKindTokenFamily EntryKind = "token_family"
	// EntryKindSubject matches every token of one subject by its sub claim.
	EntryKindSubject EntryKind = "subject"
	// EntryKindClient matches every token of one client by its client_id claim.
	EntryKindClient EntryKind = "client"
	// EntryKindSubjectScope matches one subject's tokens carrying one scope for one audience.
	EntryKindSubjectScope EntryKind = "subject_scope"
	// EntryKindSubjectScopeSubtree matches one subject's tokens carrying a scope under a subtree root for
	// one audience.
	EntryKindSubjectScopeSubtree EntryKind = "subject_scope_subtree"
	// EntryKindScope matches every token carrying one scope for one audience.
	EntryKindScope EntryKind = "scope"
)
