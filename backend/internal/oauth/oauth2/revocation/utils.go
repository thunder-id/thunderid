// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import "github.com/thunder-id/thunderid/internal/system/eventbus/security"

// isPublishedCriterion reports whether a criterion is announced: only the types token validation
// enforces, and a scope or organization unit type only when the writer gave the claims its digest stands for.
func isPublishedCriterion(criterionType CriterionType, claims CriterionClaims) bool {
	switch criterionType {
	case CriterionTypeTokenFamily, CriterionTypeSubject, CriterionTypeApplicationKey:
		return true
	case CriterionTypeEntityScope:
		return claims.Subject != "" && claims.Audience != "" && claims.Scope != ""
	case CriterionTypeEntityScopeSubtree:
		return claims.Subject != "" && claims.Audience != "" && claims.Scope != "" && claims.Delimiter != ""
	case CriterionTypeScope:
		return claims.Audience != "" && claims.Scope != ""
	case CriterionTypeSubjectOU:
		return claims.Subject != "" && claims.OUID != ""
	case CriterionTypeApplicationKeyOU:
		return claims.ClientID != "" && claims.OUID != ""
	case CriterionTypeEntityScopeOU:
		return claims.Subject != "" && claims.Audience != "" && claims.Scope != "" && claims.OUID != ""
	case CriterionTypeEntityScopeSubtreeOU:
		return claims.Subject != "" && claims.Audience != "" && claims.Scope != "" && claims.Delimiter != "" &&
			claims.OUID != ""
	default:
		return false
	}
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
func criterionEntry(row revocationCriterion, claims CriterionClaims) security.RevocationEntry {
	entry := security.RevocationEntry{ExpiresAt: row.ExpiryTime}
	if isBoundaryReason(row.Reason) {
		entry.Cutoff = row.RevokedAt
	}
	switch row.Type {
	case CriterionTypeTokenFamily:
		entry.Kind, entry.TokenFamily = security.EntryKindTokenFamily, row.Value
	case CriterionTypeSubject:
		entry.Kind, entry.Subject = security.EntryKindSubject, row.Value
	case CriterionTypeApplicationKey:
		entry.Kind, entry.ClientID = security.EntryKindClient, row.Value
	case CriterionTypeEntityScope, CriterionTypeEntityScopeOU:
		entry.Kind = security.EntryKindSubjectScope
		entry.Subject, entry.Audience, entry.Scope = claims.Subject, claims.Audience, claims.Scope
	case CriterionTypeEntityScopeSubtree, CriterionTypeEntityScopeSubtreeOU:
		entry.Kind = security.EntryKindSubjectScopeSubtree
		entry.Subject, entry.Audience, entry.Scope = claims.Subject, claims.Audience, claims.Scope
		entry.ScopeDelimiter = claims.Delimiter
	case CriterionTypeScope:
		entry.Kind = security.EntryKindScope
		entry.Audience, entry.Scope = claims.Audience, claims.Scope
	case CriterionTypeSubjectOU:
		entry.Kind, entry.Subject = security.EntryKindSubject, claims.Subject
	case CriterionTypeApplicationKeyOU:
		entry.Kind, entry.ClientID = security.EntryKindClient, claims.ClientID
	}
	if isOUCriterion(row.Type) {
		entry.OUID = claims.OUID
	}
	return entry
}
