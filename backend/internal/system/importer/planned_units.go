// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"slices"

	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// plannedUnits are the organization units a dry run would create, by id and by handle, and the projects it would
// create, by id, with the resource types each would manage. A dry run writes nothing, so a resource that the same
// import places in one of them would otherwise be checked against a unit or project that is not there yet, though
// the real import creates it before the resource.
type plannedUnits struct {
	byID     map[string]bool
	byHandle map[string]string
	projects map[string][]security.ResourceType
	// projectsRequired is set on a deployment that requires projects, where every project manages every
	// resource type.
	projectsRequired bool
}

type plannedUnitsKey struct{}

// newPlannedUnits returns an empty set of planned units and projects.
func newPlannedUnits(projectsRequired bool) *plannedUnits {
	return &plannedUnits{byID: map[string]bool{}, byHandle: map[string]string{},
		projects: map[string][]security.ResourceType{}, projectsRequired: projectsRequired}
}

// withPlannedUnits returns a context that carries the units a dry run would create.
func withPlannedUnits(ctx context.Context, units *plannedUnits) context.Context {
	return context.WithValue(ctx, plannedUnitsKey{}, units)
}

// plannedUnitsOf returns the units a dry run would create, or nil outside a dry run.
func plannedUnitsOf(ctx context.Context) *plannedUnits {
	units, _ := ctx.Value(plannedUnitsKey{}).(*plannedUnits)
	return units
}

// add records a unit the dry run would create.
func (p *plannedUnits) add(id, handle string) {
	if id != "" {
		p.byID[id] = true
	}
	if handle != "" {
		p.byHandle[handle] = id
	}
}

// record adds a unit or project the dry run would create, as its document names it; anything else it leaves out.
func (p *plannedUnits) record(doc parsedDocument, outcome ImportItemOutcome) {
	if p == nil || outcome.Status != statusSuccess {
		return
	}
	if doc.ResourceType == resourceTypeProject {
		if outcome.ResourceID != "" {
			p.projects[outcome.ResourceID] = p.resolveManagedTypes(doc)
		}
		return
	}
	if doc.ResourceType != resourceTypeOrganizationUnit {
		return
	}
	var unit struct {
		ID     string `yaml:"id"`
		Handle string `yaml:"handle"`
	}
	if err := doc.Node.Decode(&unit); err == nil {
		p.add(unit.ID, unit.Handle)
	}
}

// resolveManagedTypes returns the resource types a project document would manage once the import creates it, as
// the project service resolves them: every type where projects are required, otherwise the declared ones, which
// are none when the document declares none.
func (p *plannedUnits) resolveManagedTypes(doc parsedDocument) []security.ResourceType {
	if p.projectsRequired {
		return projectscope.ManagedTypes()
	}
	var project projectDocument
	if err := doc.Node.Decode(&project); err != nil {
		return nil
	}
	resolved := []security.ResourceType{}
	for _, known := range projectscope.ManagedTypes() {
		if slices.Contains(project.ManagedTypes, string(known)) {
			resolved = append(resolved, known)
		}
	}
	return resolved
}

// resolve returns the id of the planned unit a resource names by id, or by handle when it names no id.
func (p *plannedUnits) resolve(id, handle string) (string, bool) {
	if p == nil {
		return "", false
	}
	if id != "" {
		return id, p.byID[id]
	}
	planned, ok := p.byHandle[handle]
	return planned, ok && handle != ""
}

// hasProject reports whether the dry run would create the project.
func (p *plannedUnits) hasProject(id string) bool {
	if p == nil || id == "" {
		return false
	}
	_, ok := p.projects[id]
	return ok
}

// projectManages reports whether a project the dry run would create manages the resource type.
func (p *plannedUnits) projectManages(id string, resourceType security.ResourceType) bool {
	return p.hasProject(id) && slices.Contains(p.projects[id], resourceType)
}
