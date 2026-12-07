// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package layoutmgt

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"

	"gopkg.in/yaml.v3"
)

const (
	resourceTypeLayout = "layout"
	paramTypeLayout    = "Layout"
)

// layoutExporter implements declarativeresource.ResourceExporter for layouts.
type layoutExporter struct {
	service LayoutMgtServiceInterface
}

var _ declarativeresource.ProjectScopedExporter = (*layoutExporter)(nil)

// newLayoutExporter creates a new layout exporter.
func newLayoutExporter(service LayoutMgtServiceInterface) *layoutExporter {
	return &layoutExporter{service: service}
}

// GetResourceType returns the resource type for layouts.
func (e *layoutExporter) GetResourceType() string {
	return resourceTypeLayout
}

// GetParameterizerType returns the parameterizer type for layouts.
func (e *layoutExporter) GetParameterizerType() string {
	return paramTypeLayout
}

// GetAllResourceIDs retrieves all layout IDs from the database store.
// In composite mode, this excludes declarative (YAML-based) layouts.
func (e *layoutExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	return layoutIDs(func(limit, offset int) (*LayoutList, *tidcommon.ServiceError) {
		return e.service.GetLayoutList(ctx, limit, offset)
	})
}

// GetProjectResourceIDs returns the IDs of the project's layouts, read as GetAllResourceIDs reads them.
func (e *layoutExporter) GetProjectResourceIDs(ctx context.Context,
	projectID string) ([]string, *tidcommon.ServiceError) {
	return layoutIDs(func(limit, offset int) (*LayoutList, *tidcommon.ServiceError) {
		return e.service.GetLayoutListByProject(ctx, projectID, limit, offset)
	})
}

// GetResourceProjectID returns the project an exported layout belongs to.
func (e *layoutExporter) GetResourceProjectID(resource interface{}) string {
	if layout, ok := resource.(*Layout); ok {
		return layout.ProjectID
	}
	return ""
}

// layoutIDs pages through a layout list and returns the IDs of its layouts.
func layoutIDs(
	list func(limit, offset int) (*LayoutList, *tidcommon.ServiceError),
) ([]string, *tidcommon.ServiceError) {
	const pageSize = 100
	var allIDs []string
	offset := 0

	for {
		layoutList, err := list(pageSize, offset)
		if err != nil {
			return nil, err
		}

		// Accumulate IDs from this page
		for _, layout := range layoutList.Layouts {
			allIDs = append(allIDs, layout.ID)
		}

		// Stop if we got fewer items than requested (last page)
		if layoutList.Count < pageSize {
			break
		}

		// Move to next page
		offset += pageSize
	}

	return allIDs, nil
}

// GetResourceByID retrieves a layout by its ID.
func (e *layoutExporter) GetResourceByID(ctx context.Context, id string) (
	interface{}, string, *tidcommon.ServiceError,
) {
	layout, err := e.service.GetLayout(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return layout, layout.DisplayName, nil
}

// ValidateResource validates a layout resource.
func (e *layoutExporter) ValidateResource(ctx context.Context,
	resource interface{}, id string, logger *log.Logger,
) (string, *declarativeresource.ExportError) {
	layout, ok := resource.(*Layout)
	if !ok {
		return "", declarativeresource.CreateTypeError(resourceTypeLayout, id)
	}

	err := declarativeresource.ValidateResourceName(ctx,
		layout.DisplayName, resourceTypeLayout, id, "LAYOUT_VALIDATION_ERROR", logger,
	)
	if err != nil {
		return "", err
	}

	if len(layout.Layout) == 0 {
		logger.Warn(ctx, "Layout has no layout configuration",
			log.String("layoutID", id), log.String("displayName", layout.DisplayName))
	}

	return layout.DisplayName, nil
}

// ViewResource shows an exported layout as a read of it returns it. The export writes the layout
// configuration as a JSON string, which is read back as the layout loader reads it.
func (e *layoutExporter) ViewResource(_ context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(exported *exportedLayout) (interface{}, error) {
		layoutJSON, err := layoutJSONFromValue(exported.Layout)
		if err != nil {
			return nil, err
		}
		return toLayoutGetResponse(&Layout{
			ID:          exported.ID,
			Handle:      exported.Handle,
			DisplayName: exported.DisplayName,
			Description: exported.Description,
			ProjectID:   exported.ProjectID,
			Layout:      layoutJSON,
			CreatedAt:   exported.CreatedAt,
			UpdatedAt:   exported.UpdatedAt,
			IsReadOnly:  exported.IsReadOnly,
		}), nil
	})
}

// exportedLayout is a layout as its export writes it.
type exportedLayout struct {
	layoutRequestWithID `yaml:",inline"`
	CreatedAt           string `yaml:"createdAt"`
	UpdatedAt           string `yaml:"updatedAt"`
	IsReadOnly          bool   `yaml:"isReadOnly"`
}

// GetResourceRules returns the parameterization rules for layouts.
func (e *layoutExporter) GetResourceRules() *declarativeresource.ResourceRules {
	return &declarativeresource.ResourceRules{}
}

// loadDeclarativeResources loads declarative layout resources from files.
// The dbStore parameter is optional (can be nil) and is used for duplicate checking in composite mode.
func loadDeclarativeResources(
	fileStore layoutMgtStoreInterface, dbStore layoutMgtStoreInterface, requireProject bool) error {
	// Type assert to access Storer interface for resource loading
	fileBasedStore, ok := fileStore.(*layoutFileBasedStore)
	if !ok {
		return fmt.Errorf("failed to assert fileStore to *layoutFileBasedStore")
	}

	resourceConfig := declarativeresource.ResourceConfig{
		ResourceType:  "Layout",
		DirectoryName: "layouts",
		Parser:        parseToLayoutWrapper,
		Validator: func(data interface{}) error {
			return validateLayoutWrapper(data, dbStore, requireProject)
		},
		IDExtractor: func(data interface{}) string {
			if layout, ok := data.(*Layout); ok {
				return layout.ID
			}
			return ""
		},
	}

	loader := declarativeresource.NewResourceLoader(resourceConfig, fileBasedStore)
	if err := loader.LoadResources(); err != nil {
		return fmt.Errorf("failed to load layout resources: %w", err)
	}

	return nil
}

// parseToLayoutWrapper wraps parseToLayout to match ResourceConfig.Parser signature.
func parseToLayoutWrapper(data []byte) (interface{}, error) {
	return parseToLayout(data)
}

// layoutJSONFromValue converts a document's layout value, a JSON string or a map structure, into
// JSON bytes.
func layoutJSONFromValue(value interface{}) (json.RawMessage, error) {
	var layoutJSON json.RawMessage
	if value != nil {
		// Handle both map structure and string format
		switch v := value.(type) {
		case string:
			// JSON string format
			layoutJSON = []byte(v)
		default:
			// Map structure - marshal to JSON
			layoutBytes, err := json.Marshal(value)
			if err != nil {
				return nil, fmt.Errorf("failed to marshal layout to JSON: %w", err)
			}
			layoutJSON = layoutBytes
		}
	}
	return layoutJSON, nil
}

// parseToLayout converts YAML data into a Layout object.
func parseToLayout(data []byte) (*Layout, error) {
	var layoutRequest layoutRequestWithID

	err := yaml.Unmarshal(data, &layoutRequest)
	if err != nil {
		return nil, err
	}

	layoutJSON, err := layoutJSONFromValue(layoutRequest.Layout)
	if err != nil {
		return nil, err
	}

	layout := &Layout{
		ID:          layoutRequest.ID,
		DisplayName: layoutRequest.DisplayName,
		Description: layoutRequest.Description,
		ProjectID:   layoutRequest.ProjectID,
		Layout:      layoutJSON,
		CreatedAt:   "",
		UpdatedAt:   "",
	}

	return layout, nil
}

// validateLayoutWrapper wraps validateLayoutForDeclarativeResource to match ResourceConfig.Validator signature.
// It also checks for duplicates across database stores in composite mode.
func validateLayoutWrapper(dto interface{}, dbStore layoutMgtStoreInterface, requireProject bool) error {
	// Declarative resources are validated as they are loaded, outside any request, so there
	// is no context to carry a deployment id and the configured identifier applies.
	ctx := context.Background()
	layout, ok := dto.(*Layout)
	if !ok {
		return fmt.Errorf("invalid type: expected *Layout")
	}

	// Basic validation
	if err := validateLayoutForDeclarativeResource(layout); err != nil {
		return err
	}
	// Where projects are served, a layout file names its project. It is not checked here: declarative
	// layouts load before the projects do.
	if requireProject && layout.ProjectID == "" {
		return fmt.Errorf("layout '%s' must name its projectId", layout.ID)
	}

	// In composite mode, check for duplicates in database store
	if dbStore != nil {
		exists, err := dbStore.IsLayoutExist(ctx, layout.ID)
		if err != nil {
			return fmt.Errorf("failed to check for duplicate layout ID '%s': %w", layout.ID, err)
		}
		if exists {
			return fmt.Errorf("layout with ID '%s' already exists in database", layout.ID)
		}
	}

	return nil
}

// validateLayoutForDeclarativeResource validates a layout for declarative resource loading.
func validateLayoutForDeclarativeResource(layout *Layout) error {
	if strings.TrimSpace(layout.DisplayName) == "" {
		return fmt.Errorf("layout display name is required")
	}

	if strings.TrimSpace(layout.ID) == "" {
		return fmt.Errorf("layout ID is required")
	}

	if len(layout.Layout) == 0 {
		return fmt.Errorf("layout configuration is required for '%s'", layout.DisplayName)
	}

	// Validate that layout is valid JSON
	var layoutConfig interface{}
	if err := json.Unmarshal(layout.Layout, &layoutConfig); err != nil {
		return fmt.Errorf("invalid layout JSON for '%s': %w", layout.DisplayName, err)
	}

	return nil
}
