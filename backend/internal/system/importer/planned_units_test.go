// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/security"
)

// projectDoc returns a project document parsed from its YAML body.
func projectDoc(t *testing.T, body string) parsedDocument {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(body), &root))
	return parsedDocument{ResourceType: resourceTypeProject, Node: root.Content[0]}
}

// A planned unit is found by its id, or by its handle when a resource names no id; outside a dry run, and for a
// unit the import does not create, nothing is.
func TestPlannedUnitsResolveWhatTheDryRunCreates(t *testing.T) {
	ctx := withPlannedUnits(context.Background(), newPlannedUnits(false))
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

// A project is planned once its document imports in the dry run; a failed one, and one outside a dry run, is not.
func TestPlannedUnitsRecordTheProjectsTheDryRunCreates(t *testing.T) {
	ctx := withPlannedUnits(context.Background(), newPlannedUnits(false))
	doc := projectDoc(t, "id: project-1\n")
	plannedUnitsOf(ctx).record(doc, ImportItemOutcome{ResourceID: "project-1", Status: statusSuccess})
	plannedUnitsOf(ctx).record(doc, ImportItemOutcome{ResourceID: "project-2", Status: statusFailed})

	assert.True(t, plannedUnitsOf(ctx).hasProject("project-1"))
	assert.False(t, plannedUnitsOf(ctx).hasProject("project-2"))
	assert.False(t, plannedUnitsOf(ctx).hasProject(""))
	_, ok := plannedUnitsOf(ctx).resolve("project-1", "")
	assert.False(t, ok, "a project is not an organization unit")
	assert.False(t, plannedUnitsOf(context.Background()).hasProject("project-1"))
}

// A planned project manages the types it declares, in the order a project keeps them, and none when it declares
// none; where projects are required it manages every type whatever it declares.
func TestPlannedUnitsResolveTheTypesAPlannedProjectManages(t *testing.T) {
	for name, tc := range map[string]struct {
		required bool
		body     string
		manages  []security.ResourceType
		refuses  []security.ResourceType
	}{
		"declared": {false, "managedTypes:\n  - flow\n  - unknown\n  - app\n",
			[]security.ResourceType{security.ResourceTypeApplication, security.ResourceTypeFlow},
			[]security.ResourceType{security.ResourceTypeAuthorizationDetailType}},
		"omitted where optional": {false, "handle: shop\n", nil,
			[]security.ResourceType{security.ResourceTypeFlow, security.ResourceTypeApplication}},
		"omitted where required": {true, "handle: shop\n",
			[]security.ResourceType{security.ResourceTypeFlow, security.ResourceTypeAuthorizationDetailType}, nil},
		"declared where required": {true, "managedTypes:\n  - app\n",
			[]security.ResourceType{security.ResourceTypeFlow, security.ResourceTypeApplication}, nil},
	} {
		ctx := withPlannedUnits(context.Background(), newPlannedUnits(tc.required))
		plannedUnitsOf(ctx).record(projectDoc(t, tc.body),
			ImportItemOutcome{ResourceID: "project-1", Status: statusSuccess})

		assert.True(t, plannedUnitsOf(ctx).hasProject("project-1"), name)
		for _, managed := range tc.manages {
			assert.True(t, plannedUnitsOf(ctx).projectManages("project-1", managed), "%s: %s", name, managed)
		}
		for _, refused := range tc.refuses {
			assert.False(t, plannedUnitsOf(ctx).projectManages("project-1", refused), "%s: %s", name, refused)
		}
		assert.False(t, plannedUnitsOf(ctx).projectManages("project-2", security.ResourceTypeFlow), name)
	}
	assert.False(t, plannedUnitsOf(context.Background()).projectManages("project-1", security.ResourceTypeFlow))
}
