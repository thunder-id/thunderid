// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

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
	resourceTypeTheme = "theme"
	paramTypeTheme    = "Theme"
)

// themeExporter implements declarativeresource.ResourceExporter for themes.
type themeExporter struct {
	service ThemeMgtServiceInterface
}

var _ declarativeresource.ProjectScopedExporter = (*themeExporter)(nil)

// newThemeExporter creates a new theme exporter.
func newThemeExporter(service ThemeMgtServiceInterface) *themeExporter {
	return &themeExporter{service: service}
}

// GetResourceType returns the resource type for themes.
func (e *themeExporter) GetResourceType() string {
	return resourceTypeTheme
}

// GetParameterizerType returns the parameterizer type for themes.
func (e *themeExporter) GetParameterizerType() string {
	return paramTypeTheme
}

// GetAllResourceIDs retrieves all theme IDs from the database store.
// In composite mode, this excludes declarative (YAML-based) themes.
func (e *themeExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	return themeIDs(func(limit, offset int) (*ThemeList, *tidcommon.ServiceError) {
		return e.service.GetThemeList(ctx, limit, offset)
	})
}

// GetProjectResourceIDs returns the IDs of the project's themes, read as GetAllResourceIDs reads them.
func (e *themeExporter) GetProjectResourceIDs(ctx context.Context,
	projectID string) ([]string, *tidcommon.ServiceError) {
	return themeIDs(func(limit, offset int) (*ThemeList, *tidcommon.ServiceError) {
		return e.service.GetThemeListByProject(ctx, projectID, limit, offset)
	})
}

// GetResourceProjectID returns the project an exported theme belongs to.
func (e *themeExporter) GetResourceProjectID(resource interface{}) string {
	if theme, ok := resource.(*Theme); ok {
		return theme.ProjectID
	}
	return ""
}

// themeIDs pages through a theme list and returns the IDs of its themes.
func themeIDs(
	list func(limit, offset int) (*ThemeList, *tidcommon.ServiceError),
) ([]string, *tidcommon.ServiceError) {
	const pageSize = 100
	var allIDs []string
	offset := 0

	for {
		themeList, err := list(pageSize, offset)
		if err != nil {
			return nil, err
		}

		// Accumulate IDs from this page
		for _, theme := range themeList.Themes {
			allIDs = append(allIDs, theme.ID)
		}

		// Stop if we got fewer items than requested (last page)
		if themeList.Count < pageSize {
			break
		}

		// Move to next page
		offset += pageSize
	}

	return allIDs, nil
}

// GetResourceByID retrieves a theme by its ID.
func (e *themeExporter) GetResourceByID(ctx context.Context, id string) (
	interface{}, string, *tidcommon.ServiceError,
) {
	theme, err := e.service.GetTheme(ctx, id)
	if err != nil {
		return nil, "", err
	}
	return theme, theme.DisplayName, nil
}

// ValidateResource validates a theme resource.
func (e *themeExporter) ValidateResource(ctx context.Context,
	resource interface{}, id string, logger *log.Logger,
) (string, *declarativeresource.ExportError) {
	theme, ok := resource.(*Theme)
	if !ok {
		return "", declarativeresource.CreateTypeError(resourceTypeTheme, id)
	}

	err := declarativeresource.ValidateResourceName(ctx,
		theme.DisplayName, resourceTypeTheme, id, "THEME_VALIDATION_ERROR", logger,
	)
	if err != nil {
		return "", err
	}

	if len(theme.Theme) == 0 {
		logger.Warn(ctx, "Theme has no theme configuration",
			log.String("themeID", id), log.String("displayName", theme.DisplayName))
	}

	return theme.DisplayName, nil
}

// ViewResource shows an exported theme as a read of it returns it. The export writes the theme
// configuration as a JSON string, which is read back as the theme loader reads it.
func (e *themeExporter) ViewResource(_ context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(exported *exportedTheme) (interface{}, error) {
		themeJSON, err := themeJSONFromValue(exported.Theme)
		if err != nil {
			return nil, err
		}
		return toThemeGetResponse(&Theme{
			ID:          exported.ID,
			Handle:      exported.Handle,
			DisplayName: exported.DisplayName,
			Description: exported.Description,
			ProjectID:   exported.ProjectID,
			Theme:       themeJSON,
			CreatedAt:   exported.CreatedAt,
			UpdatedAt:   exported.UpdatedAt,
		}), nil
	})
}

// exportedTheme is a theme as its export writes it.
type exportedTheme struct {
	themeRequestWithID `yaml:",inline"`
	CreatedAt          string `yaml:"createdAt"`
	UpdatedAt          string `yaml:"updatedAt"`
}

// GetResourceRules returns the parameterization rules for themes.
func (e *themeExporter) GetResourceRules() *declarativeresource.ResourceRules {
	return &declarativeresource.ResourceRules{}
}

// loadDeclarativeResources loads declarative theme resources from files.
// The dbStore parameter is optional (can be nil) and is used for duplicate checking in composite mode.
func loadDeclarativeResources(fileStore themeMgtStoreInterface, dbStore themeMgtStoreInterface) error {
	// Type assert to access Storer interface for resource loading
	fileBasedStore, ok := fileStore.(*themeFileBasedStore)
	if !ok {
		return fmt.Errorf("failed to assert fileStore to *themeFileBasedStore")
	}

	resourceConfig := declarativeresource.ResourceConfig{
		ResourceType:  "Theme",
		DirectoryName: "themes",
		Parser:        parseToThemeWrapper,
		Validator: func(data interface{}) error {
			return validateThemeWrapper(data, dbStore)
		},
		IDExtractor: func(data interface{}) string {
			if theme, ok := data.(*Theme); ok {
				return theme.ID
			}
			return ""
		},
	}

	loader := declarativeresource.NewResourceLoader(resourceConfig, fileBasedStore)
	if err := loader.LoadResources(); err != nil {
		return fmt.Errorf("failed to load theme resources: %w", err)
	}

	return nil
}

// parseToThemeWrapper wraps parseToTheme to match ResourceConfig.Parser signature.
func parseToThemeWrapper(data []byte) (interface{}, error) {
	return parseToTheme(data)
}

// themeJSONFromValue converts a document's theme value, a JSON string or a map structure, into
// JSON bytes.
func themeJSONFromValue(value interface{}) (json.RawMessage, error) {
	var themeJSON json.RawMessage
	if value != nil {
		// Handle both map structure and string format
		switch v := value.(type) {
		case string:
			// JSON string format
			themeJSON = []byte(v)
		default:
			// Map structure - marshal to JSON
			themeBytes, err := json.Marshal(value)
			if err != nil {
				return nil, fmt.Errorf("failed to marshal theme to JSON: %w", err)
			}
			themeJSON = themeBytes
		}
	}
	return themeJSON, nil
}

// parseToTheme converts YAML data into a Theme object.
func parseToTheme(data []byte) (*Theme, error) {
	var themeRequest themeRequestWithID

	err := yaml.Unmarshal(data, &themeRequest)
	if err != nil {
		return nil, err
	}

	themeJSON, err := themeJSONFromValue(themeRequest.Theme)
	if err != nil {
		return nil, err
	}

	theme := &Theme{
		ID:          themeRequest.ID,
		DisplayName: themeRequest.DisplayName,
		Description: themeRequest.Description,
		ProjectID:   themeRequest.ProjectID,
		Theme:       themeJSON,
		CreatedAt:   "",
		UpdatedAt:   "",
	}

	return theme, nil
}

// validateThemeWrapper wraps validateThemeForDeclarativeResource to match ResourceConfig.Validator signature.
// It also checks for duplicates across database stores in composite mode.
func validateThemeWrapper(dto interface{}, dbStore themeMgtStoreInterface) error {
	// Declarative resources are validated as they are loaded, outside any request, so there
	// is no context to carry a deployment id and the configured identifier applies.
	ctx := context.Background()
	theme, ok := dto.(*Theme)
	if !ok {
		return fmt.Errorf("invalid type: expected *Theme")
	}

	// Basic validation
	if err := validateThemeForDeclarativeResource(theme); err != nil {
		return err
	}

	// In composite mode, check for duplicates in database store
	if dbStore != nil {
		exists, err := dbStore.IsThemeExist(ctx, theme.ID)
		if err != nil {
			return fmt.Errorf("failed to check for duplicate theme ID '%s': %w", theme.ID, err)
		}
		if exists {
			return fmt.Errorf("theme with ID '%s' already exists in database", theme.ID)
		}
	}

	return nil
}

// validateThemeForDeclarativeResource validates a theme for declarative resource loading.
func validateThemeForDeclarativeResource(theme *Theme) error {
	if strings.TrimSpace(theme.DisplayName) == "" {
		return fmt.Errorf("theme display name is required")
	}

	if strings.TrimSpace(theme.ID) == "" {
		return fmt.Errorf("theme ID is required")
	}

	if len(theme.Theme) == 0 {
		return fmt.Errorf("theme configuration is required for '%s'", theme.DisplayName)
	}

	// Validate that theme is valid JSON
	var themeConfig interface{}
	if err := json.Unmarshal(theme.Theme, &themeConfig); err != nil {
		return fmt.Errorf("invalid theme JSON for '%s': %w", theme.DisplayName, err)
	}

	return nil
}
