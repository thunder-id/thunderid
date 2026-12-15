// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thunder-id/thunderid/internal/system/security"
)

// A planned unit is found by its id, or by its handle when a resource names no id; outside a dry run, and for a
// unit the import does not create, nothing is.
func TestPlannedUnitsResolveWhatTheDryRunCreates(t *testing.T) {
	ctx := withPlannedUnits(context.Background(), newPlannedUnits())
	plannedUnitsOf(ctx).add("ou-1", "team")

	id, ok := plannedUnitsOf(ctx).resolve("ou-1", "")
	assert.True(t, ok)
	assert.Equal(t, "ou-1", id)
	id, ok = plannedUnitsOf(ctx).resolve("", "team")
	assert.True(t, ok)
	assert.Equal(t, "ou-1", id)

	_, ok = plannedUnitsOf(ctx).resolve("ou-2", "team")
	assert.False(t, ok, "an id names its unit even when the handle is planned")
	_, ok = plannedUnitsOf(ctx).resolve("", "")
	assert.False(t, ok)
	_, ok = plannedUnitsOf(context.Background()).resolve("ou-1", "")
	assert.False(t, ok, "a unit was planned outside a dry run")
}

// A project the dry run creates or updates is planned with the types it would manage; outside a dry run, and for
// a project it does not import, nothing is.
func TestPlannedUnitsTrackTheTypesOfThePlannedProjects(t *testing.T) {
	for name, tc := range map[string]struct {
		managedTypes []string
		manages      []security.ResourceType
		refuses      []security.ResourceType
	}{
		"some types": {[]string{"app", "flow"},
			[]security.ResourceType{security.ResourceTypeApplication, security.ResourceTypeFlow},
			[]security.ResourceType{security.ResourceTypeAuthorizationDetailType}},
		"no types": {[]string{}, nil, []security.ResourceType{security.ResourceTypeFlow}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := withPlannedUnits(context.Background(), newPlannedUnits())
			plannedUnitsOf(ctx).addProject("project-1", tc.managedTypes)

			assert.True(t, plannedUnitsOf(ctx).hasProject("project-1"))
			for _, managed := range tc.manages {
				assert.True(t, plannedUnitsOf(ctx).projectManages("project-1", managed), managed)
			}
			for _, refused := range tc.refuses {
				assert.False(t, plannedUnitsOf(ctx).projectManages("project-1", refused), refused)
			}
			assert.False(t, plannedUnitsOf(ctx).hasProject("project-2"))
			assert.False(t, plannedUnitsOf(ctx).hasProject(""))
			_, ok := plannedUnitsOf(ctx).resolve("project-1", "")
			assert.False(t, ok, "a project is not an organization unit")
		})
	}

	plannedUnitsOf(context.Background()).addProject("project-1", []string{"flow"})
	assert.False(t, plannedUnitsOf(context.Background()).hasProject("project-1"), "a project planned outside a dry run")
	assert.False(t, plannedUnitsOf(context.Background()).projectManages("project-1", security.ResourceTypeFlow))
}
