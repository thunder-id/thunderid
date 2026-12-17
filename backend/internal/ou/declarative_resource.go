// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"context"
	"fmt"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"gopkg.in/yaml.v3"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
)

const (
	resourceTypeOU = "organization_unit"
	paramTypeOU    = "OrganizationUnit"
)

// ouExporter implements declarativeresource.ResourceExporter for organization units.
type ouExporter struct {
	service OrganizationUnitServiceInterface
	design  designChecker
}

// designChecker clears a theme or layout ID whose theme or layout was deleted.
type designChecker interface {
	DropDeletedDesign(ctx context.Context, themeID, layoutID string) (string, string)
}

var _ declarativeresource.ProjectScopedExporter = (*ouExporter)(nil)

// newOUExporter creates a new OU exporter.
func newOUExporter(service OrganizationUnitServiceInterface) *ouExporter {
	return &ouExporter{service: service}
}

// NewOUExporterForTest creates a new OU exporter for testing purposes.
func NewOUExporterForTest(service OrganizationUnitServiceInterface) *ouExporter {
	if !testing.Testing() {
		panic("only for tests!")
	}
	return newOUExporter(service)
}

// GetResourceType returns the resource type for organization units.
func (e *ouExporter) GetResourceType() string {
	return resourceTypeOU
}

// GetParameterizerType returns the parameterizer type for organization units.
func (e *ouExporter) GetParameterizerType() string {
	return paramTypeOU
}

// GetAllResourceIDs retrieves all organization unit IDs from the database store.
// Note: This only exports DB-backed OUs (runtime OUs). YAML-based declarative resources
// are not included in the export as they are already defined in YAML files.
func (e *ouExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	// Get all OUs by requesting a large limit from the service
	// In composite mode, this returns OUs from both file-based and database stores
	ous, err := e.service.GetOrganizationUnitList(ctx, serverconst.MaxPageSize, 0, nil)
	if err != nil {
		return nil, err
	}
	return e.mutableOUIDs(ctx, ous)
}

// GetProjectResourceIDs returns the IDs of the project's organization units: its top organization units and
// their children, leaving out declarative ones as GetAllResourceIDs does. A child of a project's organization
// unit is always in the same project. The system organization unit belongs to no project.
func (e *ouExporter) GetProjectResourceIDs(ctx context.Context,
	projectID string) ([]string, *tidcommon.ServiceError) {
	ous := &OrganizationUnitListResponse{}
	for offset := 0; ; {
		page, err := e.service.GetOrganizationUnitListByProject(ctx, projectID, serverconst.MaxPageSize, offset, nil)
		if err != nil {
			return nil, err
		}
		ous.OrganizationUnits = append(ous.OrganizationUnits, page.OrganizationUnits...)
		offset += len(page.OrganizationUnits)
		if len(page.OrganizationUnits) == 0 || offset >= page.TotalResults {
			break
		}
	}
	return e.mutableOUIDs(ctx, ous)
}

// GetResourceProjectID returns the project an exported organization unit belongs to.
func (e *ouExporter) GetResourceProjectID(resource interface{}) string {
	if ou, ok := resource.(*OrganizationUnit); ok {
		return ou.ProjectID
	}
	return ""
}

// mutableOUIDs returns the IDs of the database-backed organization units in a list and of their
// database-backed descendants.
func (e *ouExporter) mutableOUIDs(ctx context.Context,
	ous *OrganizationUnitListResponse) ([]string, *tidcommon.ServiceError) {
	// Collect only mutable OUs (exclude immutable OUs from file store)
	// In composite mode, we need to filter out declarative resources
	ids := make([]string, 0, len(ous.OrganizationUnits))
	for _, ouBasic := range ous.OrganizationUnits {
		// Only include mutable OUs (exclude immutable ones)
		if !e.service.IsOrganizationUnitDeclarative(ctx, ouBasic.ID) {
			ids = append(ids, ouBasic.ID)
		}
	}

	// Also get all child OUs recursively (only mutable ones). The IDs keep the order they are found
	// in, each parent before its children, so the same OUs always export in the same order; an
	// export named by its content, as a configuration version is, changes only when they do.
	seen := make(map[string]bool)
	result := make([]string, 0, len(ids))
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	for _, id := range ids {
		add(id)
		childIDs, err := e.getAllChildIDs(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, childID := range childIDs {
			add(childID)
		}
	}

	return result, nil
}

// getAllChildIDs recursively retrieves all child OU IDs (excluding immutable ones).
func (e *ouExporter) getAllChildIDs(ctx context.Context, parentID string) ([]string, *tidcommon.ServiceError) {
	children, err := e.service.GetOrganizationUnitChildren(ctx, parentID, serverconst.MaxPageSize, 0, nil)
	if err != nil {
		return nil, err
	}

	allIDs := []string{}
	for _, childBasic := range children.OrganizationUnits {
		// Only include mutable children (exclude immutable ones)
		if !e.service.IsOrganizationUnitDeclarative(ctx, childBasic.ID) {
			allIDs = append(allIDs, childBasic.ID)
			grandchildIDs, err := e.getAllChildIDs(ctx, childBasic.ID)
			if err != nil {
				return nil, err
			}
			allIDs = append(allIDs, grandchildIDs...)
		}
	}

	return allIDs, nil
}

// GetResourceByID retrieves an organization unit by its ID.
func (e *ouExporter) GetResourceByID(
	ctx context.Context, id string) (interface{}, string, *tidcommon.ServiceError) {
	ou, err := e.service.GetOrganizationUnit(ctx, id)
	if err != nil {
		return nil, "", err
	}
	e.dropDeletedDesign(ctx, &ou)
	return &ou, ou.Name, nil
}

// dropDeletedDesign leaves out a theme or layout deleted since the organization unit chose it.
func (e *ouExporter) dropDeletedDesign(ctx context.Context, ou *OrganizationUnit) {
	if e.design != nil {
		ou.ThemeID, ou.LayoutID = e.design.DropDeletedDesign(ctx, ou.ThemeID, ou.LayoutID)
	}
}

// ValidateResource validates an organization unit resource.
func (e *ouExporter) ValidateResource(ctx context.Context,
	resource interface{}, id string, logger *log.Logger,
) (string, *declarativeresource.ExportError) {
	ou, ok := resource.(*OrganizationUnit)
	if !ok {
		return "", declarativeresource.CreateTypeError(resourceTypeOU, id)
	}

	if err := declarativeresource.ValidateResourceName(ctx,
		ou.Name, resourceTypeOU, id, "OU_VALIDATION_ERROR", logger); err != nil {
		return "", err
	}

	return ou.Name, nil
}

// ViewResource shows an exported organization unit as a read of it returns it. Its children, users
// and groups are resources of their own, so an organization unit has no parts.
func (e *ouExporter) ViewResource(_ context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(ou *OrganizationUnit) (interface{}, error) {
		return *ou, nil
	})
}

// GetResourceRules returns the parameterization rules for organization units.
func (e *ouExporter) GetResourceRules() *declarativeresource.ResourceRules {
	// OUs typically don't have parameterizable fields
	return &declarativeresource.ResourceRules{
		Variables:      []string{},
		ArrayVariables: []string{},
	}
}

// loadDeclarativeResources loads immutable organization unit resources from files.
// The dbStore parameter is optional (can be nil) and is used for duplicate checking in composite mode.
// requireProject refuses a declared organization unit, other than the system one, that names no project.
func loadDeclarativeResources(
	fileStore organizationUnitStoreInterface, dbStore organizationUnitStoreInterface, requireProject bool,
) error {
	// Type assert to get the file-based store for resource loading
	store, ok := fileStore.(*fileBasedStore)
	if !ok {
		return fmt.Errorf("fileStore must be a file-based store implementation")
	}

	resourceConfig := declarativeresource.ResourceConfig{
		ResourceType:  "OrganizationUnit",
		DirectoryName: "organization_units",
		Parser:        parseToOUWrapper,
		Validator: func(data interface{}) error {
			return validateOUWrapper(data, store, dbStore, requireProject)
		},
		IDExtractor: func(data interface{}) string {
			return data.(*OrganizationUnit).ID
		},
	}

	loader := declarativeresource.NewResourceLoader(resourceConfig, store)
	if err := loader.LoadResources(); err != nil {
		return fmt.Errorf("failed to load organization unit resources: %w", err)
	}

	if requireProject {
		return validateDeclaredOUPlacement(store, dbStore)
	}
	return nil
}

// validateDeclaredOUPlacement checks, once every file is loaded, that each declared organization unit in a project
// has its parent in the same project or under the system organization unit, as the API requires. The parent may
// be declared in another file or held by the database store. Whether the project exists is not checked here:
// declarative organization units load before the projects do.
func validateDeclaredOUPlacement(fileStore *fileBasedStore, dbStore organizationUnitStoreInterface) error {
	ctx := context.Background()
	list, err := fileStore.GenericFileBasedStore.List()
	if err != nil {
		return fmt.Errorf("failed to list declared organization units: %w", err)
	}
	for _, item := range list {
		ou, ok := item.Data.(*OrganizationUnit)
		if !ok || ou.Parent == nil || ou.ProjectID == "" {
			continue
		}
		parent, err := fileStore.GetOrganizationUnit(ctx, *ou.Parent)
		if err != nil && dbStore != nil {
			parent, err = dbStore.GetOrganizationUnit(ctx, *ou.Parent)
		}
		if err != nil {
			// A parent that exists nowhere is not a placement question.
			continue
		}
		if parent.ProjectID != ou.ProjectID && parent.ID != configuredSystemOUID() {
			return fmt.Errorf("organization unit '%s' in project '%s' has its parent '%s' in another project",
				ou.ID, ou.ProjectID, parent.ID)
		}
	}
	return nil
}

// parseToOUWrapper wraps parseToOU to match the expected signature.
func parseToOUWrapper(data []byte) (interface{}, error) {
	return parseToOU(data)
}

// parseToOU parses YAML data to OrganizationUnit.
func parseToOU(data []byte) (*OrganizationUnit, error) {
	var ou OrganizationUnit
	err := yaml.Unmarshal(data, &ou)
	if err != nil {
		return nil, err
	}

	return &ou, nil
}

// validateOUWrapper wraps validateOU to match ResourceConfig.Validator signature.
// Checks for duplicate IDs in both the file store and optionally the database store.
// In declarative mode, dbStore is nil and only file store is checked.
// In composite mode, both stores are checked to prevent conflicts.
func validateOUWrapper(
	data interface{}, fileStore *fileBasedStore, dbStore organizationUnitStoreInterface, requireProject bool,
) error {
	ou, ok := data.(*OrganizationUnit)
	if !ok {
		return fmt.Errorf("invalid type: expected *OrganizationUnit")
	}

	if ou.ID == "" {
		return fmt.Errorf("organization unit ID is required")
	}

	if ou.Name == "" {
		return fmt.Errorf("organization unit name is required")
	}

	if ou.Handle == "" {
		return fmt.Errorf("organization unit handle is required")
	}

	// Where projects are served, an organization unit file names its project, except the system organization
	// unit, which belongs to no project. The project is not checked here: declarative organization units load
	// before the projects do.
	if ou.ID == configuredSystemOUID() {
		if ou.ProjectID != "" {
			return fmt.Errorf("the system organization unit '%s' cannot name a projectId", ou.ID)
		}
	} else if requireProject && ou.ProjectID == "" {
		return fmt.Errorf("organization unit '%s' must name its projectId", ou.ID)
	}

	// Check for duplicate ID in the file store
	if existingData, err := fileStore.GenericFileBasedStore.Get(ou.ID); err == nil && existingData != nil {
		return fmt.Errorf("duplicate organization unit ID '%s': "+
			"an organization unit with this ID already exists in declarative resources", ou.ID)
	}

	// Check for duplicate ID in the database store (only in composite mode)
	if dbStore != nil {
		exists, err := dbStore.IsOrganizationUnitExists(context.Background(), ou.ID)
		if err != nil {
			return fmt.Errorf("failed to check organization unit existence for ID '%s': %w", ou.ID, err)
		}
		if exists {
			return fmt.Errorf("duplicate organization unit ID '%s': "+
				"an organization unit with this ID already exists in the database store", ou.ID)
		}
	}

	return nil
}
