// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import "github.com/thunder-id/thunderid/internal/system/eventbus/securityevent"

// publishedEntry returns the announced form of a criteria row, and whether it is announced: only when the entry
// has every claim value its kind matches on, which rules out the types token validation does not enforce, and
// a scope or organization unit type whose writer gave no claims. An organization unit type also needs its unit,
// or the entry would match in every unit.
func publishedEntry(row revocationCriterion, claims CriterionClaims) (securityevent.RevocationEntry, bool) {
	entry := criterionEntry(row, claims)
	return entry, entry.IsComplete() && (!isOUCriterion(row.Type) || entry.OUID != "")
}

// needsClaims reports whether a criterion type is enforced but can be announced only with the claims its digest
// stands for: the scope and organization unit types.
func needsClaims(criterionType CriterionType) bool {
	switch criterionType {
	case CriterionTypeEntityScope, CriterionTypeEntityScopeSubtree, CriterionTypeScope:
		return true
	default:
		return isOUCriterion(criterionType)
	}
}

// isOUCriterion reports whether a criterion type is confined to the organization unit a token was issued in.
func isOUCriterion(criterionType CriterionType) bool {
	switch criterionType {
	case CriterionTypeSubjectOU, CriterionTypeApplicationKeyOU, CriterionTypeEntityScopeOU,
		CriterionTypeEntityScopeSubtreeOU:
		return true
	default:
		return false
	}
}

// criterionEntry is the announced form of a criteria deny-list row, in the terms of the claims it matches.
// A boundary row matches only tokens issued at or before its cutoff.
func criterionEntry(row revocationCriterion, claims CriterionClaims) securityevent.RevocationEntry {
	entry := securityevent.RevocationEntry{ExpiresAt: row.ExpiryTime}
	if isBoundaryReason(row.Reason) {
		entry.Cutoff = row.RevokedAt
	}
	switch row.Type {
	case CriterionTypeTokenFamily:
		entry.Kind, entry.TokenFamily = securityevent.EntryKindTokenFamily, row.Value
	case CriterionTypeSubject:
		entry.Kind, entry.Subject = securityevent.EntryKindSubject, row.Value
	case CriterionTypeApplicationKey:
		entry.Kind, entry.ClientID = securityevent.EntryKindClient, row.Value
	case CriterionTypeEntityScope, CriterionTypeEntityScopeOU:
		entry.Kind = securityevent.EntryKindSubjectScope
		entry.Subject, entry.Audience, entry.Scope = claims.Subject, claims.Audience, claims.Scope
	case CriterionTypeEntityScopeSubtree, CriterionTypeEntityScopeSubtreeOU:
		entry.Kind = securityevent.EntryKindSubjectScopeSubtree
		entry.Subject, entry.Audience, entry.Scope = claims.Subject, claims.Audience, claims.Scope
		entry.ScopeDelimiter = claims.Delimiter
	case CriterionTypeScope:
		entry.Kind = securityevent.EntryKindScope
		entry.Audience, entry.Scope = claims.Audience, claims.Scope
	case CriterionTypeSubjectOU:
		entry.Kind, entry.Subject = securityevent.EntryKindSubject, claims.Subject
	case CriterionTypeApplicationKeyOU:
		entry.Kind, entry.ClientID = securityevent.EntryKindClient, claims.ClientID
	}
	if isOUCriterion(row.Type) {
		entry.OUID = claims.OUID
	}
	return entry
}
