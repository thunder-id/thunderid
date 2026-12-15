// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
)

// projectDocument is a declared project with the ID another system gave it.
type projectDocument struct {
	ID           string   `yaml:"id"`
	Handle       string   `yaml:"handle"`
	DisplayName  string   `yaml:"displayName"`
	Description  string   `yaml:"description"`
	ManagedTypes []string `yaml:"managedTypes"`
}

// importProject imports a declared project. Where projects are not served the document is skipped,
// so a Control Plane export applies to a Data Plane unchanged.
func (s *importService) importProject(
	ctx context.Context, doc parsedDocument, options *ImportOptions, dryRun bool,
) ImportItemOutcome {
	var req projectDocument
	if err := doc.Node.Decode(&req); err != nil {
		return decodeErrorOutcome(resourceTypeProject, req.ID, req.DisplayName, err)
	}

	if s.projectService == nil {
		outcome := successOutcome(resourceTypeProject, req.ID, req.DisplayName, operationSkip)
		outcome.Message = "Projects are served only by a Control Plane; the project was not imported"
		return outcome
	}

	if dryRun {
		managedTypes, created, svcErr := s.projectService.PreviewImportProject(ctx, req.ID, req.Handle,
			req.DisplayName, req.Description, req.ManagedTypes, options.IsUpsertEnabled())
		// Without upsert the import only creates, so a conflict is reported against the create, as for
		// other resources.
		operation := operationUpdate
		if created || !options.IsUpsertEnabled() {
			operation = operationCreate
		}
		if svcErr != nil {
			return serviceErrorOutcome(resourceTypeProject, req.ID, req.DisplayName, operation, svcErr)
		}
		plannedUnitsOf(ctx).addProject(req.ID, managedTypes)
		return successOutcome(resourceTypeProject, req.ID, req.DisplayName, operation)
	}

	created, svcErr := s.projectService.ImportProject(ctx, req.ID, req.Handle, req.DisplayName,
		req.Description, req.ManagedTypes, options.IsUpsertEnabled())
	operation := operationUpdate
	if created {
		operation = operationCreate
	}
	if svcErr != nil {
		return serviceErrorOutcome(resourceTypeProject, req.ID, req.DisplayName, operation, svcErr)
	}
	return successOutcome(resourceTypeProject, req.ID, req.DisplayName, operation)
}
