// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package revocation

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// The scope and organization unit types are enforced but announced only with their claims, so a writer that
// leaves the claims out is reported. The plain types need none, and types ThunderID does not enforce are never
// announced, so neither is reported.
func TestNeedsClaims(t *testing.T) {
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
		assert.Equal(t, want, needsClaims(criterionType), criterionType)
	}
}
