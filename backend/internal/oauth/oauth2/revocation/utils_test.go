// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

// The scope and organization unit types are enforced but announced only with their claims, so a writer that
// leaves the claims out is reported. The plain types need none, and types ThunderID does not enforce are never
// announced, so neither is reported.
func (s *UtilsTestSuite) TestNeedsClaims() {
	for criterionType, want := range map[CriterionType]bool{
		CriterionTypeEntityScope:          true,
		CriterionTypeEntityScopeSubtree:   true,
		CriterionTypeScope:                true,
		CriterionTypeSubjectOU:            true,
		CriterionTypeApplicationKeyOU:     true,
		CriterionTypeEntityScopeOU:        true,
		CriterionTypeEntityScopeSubtreeOU: true,
		CriterionTypeTokenFamily:          false,
		CriterionTypeSubject:              false,
		CriterionTypeApplicationKey:       false,
		CriterionTypeRole:                 false,
		CriterionTypeOrganizationUnit:     false,
	} {
		s.Equal(want, needsClaims(criterionType), criterionType)
	}
}

// A row is announced only when its entry has every value its kind matches on; an organization unit row also
// needs its unit, so it never widens to every unit.
func (s *UtilsTestSuite) TestPublishedEntry() {
	claims := CriterionClaims{Subject: "user-1", ClientID: "client-1", Audience: "https://api.example.com",
		Scope: "write", Delimiter: ":", OUID: "ou-1"}
	scopeOnly := CriterionClaims{Subject: "user-1", Audience: "a", Scope: "s"}
	for name, tc := range map[string]struct {
		row    revocationCriterion
		claims CriterionClaims
		want   bool
	}{
		"plain subject": {revocationCriterion{Type: CriterionTypeSubject, Value: "user-1"},
			CriterionClaims{}, true},
		"scope with claims":         {revocationCriterion{Type: CriterionTypeEntityScope}, claims, true},
		"scope without claims":      {revocationCriterion{Type: CriterionTypeEntityScope}, CriterionClaims{}, false},
		"subtree without delimiter": {revocationCriterion{Type: CriterionTypeEntityScopeSubtree}, scopeOnly, false},
		"unit subject with unit":    {revocationCriterion{Type: CriterionTypeSubjectOU}, claims, true},
		"unit subject without unit": {revocationCriterion{Type: CriterionTypeSubjectOU},
			CriterionClaims{Subject: "user-1"}, false},
		"unit scope without unit": {revocationCriterion{Type: CriterionTypeEntityScopeOU}, scopeOnly, false},
		"type not enforced":       {revocationCriterion{Type: CriterionTypeRole, Value: "role-1"}, claims, false},
	} {
		_, published := publishedEntry(tc.row, tc.claims)
		s.Equal(tc.want, published, name)
	}
}
