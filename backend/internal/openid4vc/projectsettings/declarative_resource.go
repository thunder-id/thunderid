// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

const (
	// ResourceType is the resource_type of VC settings document.
	ResourceType      = "openid4vc_settings"
	paramType         = "OpenID4VCSettings"
	resourceDirectory = "openid4vc_settings"
)

// exportedOpenID4VCSettings is a settings record as its export writes it: the settings as a mapping.
type exportedOpenID4VCSettings struct {
	ID        string                 `yaml:"id"`
	ProjectID string                 `yaml:"projectId"`
	Settings  map[string]interface{} `yaml:"settings"`
}

// openID4VCSettingsExporter implements declarativeresource.ResourceExporter for VC settings.
type openID4VCSettingsExporter struct {
	service OpenID4VCSettingsServiceInterface
}

// newOpenID4VCSettingsExporter creates the exporter.
func newOpenID4VCSettingsExporter(service OpenID4VCSettingsServiceInterface) *openID4VCSettingsExporter {
	return &openID4VCSettingsExporter{service: service}
}

// GetResourceType returns the resource type of VC settings.
func (e *openID4VCSettingsExporter) GetResourceType() string {
	return ResourceType
}

// GetParameterizerType returns the parameterizer type of VC settings.
func (e *openID4VCSettingsExporter) GetParameterizerType() string {
	return paramType
}

// GetAllResourceIDs returns the IDs of every settings record.
func (e *openID4VCSettingsExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	const pageSize = 100
	var ids []string
	for offset := 0; ; offset += pageSize {
		list, err := e.service.GetSettingsList(ctx, pageSize, offset)
		if err != nil {
			return nil, err
		}
		for _, profile := range list.OpenID4VCSettings {
			ids = append(ids, profile.ID)
		}
		if list.Count < pageSize {
			break
		}
	}
	return ids, nil
}

// GetResourceByID returns a settings record as its export writes it, named by its project.
func (e *openID4VCSettingsExporter) GetResourceByID(ctx context.Context, id string) (
	interface{}, string, *tidcommon.ServiceError) {
	profile, svcErr := e.service.GetSettings(ctx, id)
	if svcErr != nil {
		return nil, "", svcErr
	}
	settings := map[string]interface{}{}
	if len(profile.Settings) > 0 {
		if err := json.Unmarshal(profile.Settings, &settings); err != nil {
			return nil, "", &tidcommon.InternalServerError
		}
	}
	return &exportedOpenID4VCSettings{ID: profile.ID, ProjectID: profile.ProjectID, Settings: settings},
		profileName(profile.ProjectID), nil
}

// profileName is the name a settings record is shown by: it is the VC settings of its project.
func profileName(projectID string) string {
	return "openid4vc-settings-" + projectID
}

// ValidateResource validates an exported settings record and returns its name.
func (e *openID4VCSettingsExporter) ValidateResource(ctx context.Context, resource interface{}, id string,
	logger *log.Logger) (string, *declarativeresource.ExportError) {
	profile, ok := resource.(*exportedOpenID4VCSettings)
	if !ok {
		return "", declarativeresource.CreateTypeError(ResourceType, id)
	}
	name := profileName(profile.ProjectID)
	if err := declarativeresource.ValidateResourceName(ctx, name, ResourceType, id,
		"OPENID4VC_SETTINGS_VALIDATION_ERROR", logger); err != nil {
		return "", err
	}
	return name, nil
}

// GetResourceRules returns the parameterization rules of VC settings: none.
func (e *openID4VCSettingsExporter) GetResourceRules() *declarativeresource.ResourceRules {
	return &declarativeresource.ResourceRules{}
}

// ViewResource shows an exported settings record as a read of it returns it.
func (e *openID4VCSettingsExporter) ViewResource(_ context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(doc *openID4VCSettingsDocument) (interface{}, error) {
		settings, err := settingsJSONFromValue(doc.Settings)
		if err != nil {
			return nil, err
		}
		return OpenID4VCSettings{ID: doc.ID, ProjectID: doc.ProjectID, Settings: settings}, nil
	})
}

// settingsJSONFromValue converts a document's settings, a mapping or a JSON string, into JSON.
func settingsJSONFromValue(value interface{}) (json.RawMessage, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case string:
		return json.RawMessage(v), nil
	default:
		settings, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal settings to JSON: %w", err)
		}
		return settings, nil
	}
}

// ParseDocument reads VC settings document, as a declarative resource file or an import writes it.
func ParseDocument(node *yaml.Node) (CreateOpenID4VCSettingsRequestWithID, error) {
	var doc openID4VCSettingsDocument
	if err := node.Decode(&doc); err != nil {
		return CreateOpenID4VCSettingsRequestWithID{}, err
	}
	settings, err := settingsJSONFromValue(doc.Settings)
	if err != nil {
		return CreateOpenID4VCSettingsRequestWithID{}, err
	}
	return CreateOpenID4VCSettingsRequestWithID{ID: doc.ID, ProjectID: doc.ProjectID, Settings: settings}, nil
}

// loadDeclarativeResources loads the settings records of the declarative resource files. dbStore, when set, is
// checked for an ID or project the files repeat, in composite mode.
func loadDeclarativeResources(fileStore, dbStore openID4VCSettingsStoreInterface) error {
	fileBasedStore, ok := fileStore.(*openID4VCSettingsFileBasedStore)
	if !ok {
		return fmt.Errorf("failed to assert fileStore to *openID4VCSettingsFileBasedStore")
	}
	projects := map[string]string{}
	resourceConfig := declarativeresource.ResourceConfig{
		ResourceType:  "OpenID4VCSettings",
		DirectoryName: resourceDirectory,
		Parser:        parseSettingsFile,
		Validator: func(data interface{}) error {
			return validateDeclarativeSettings(data, dbStore, projects)
		},
		IDExtractor: func(data interface{}) string {
			if profile, ok := data.(*OpenID4VCSettings); ok {
				return profile.ID
			}
			return ""
		},
	}
	loader := declarativeresource.NewResourceLoader(resourceConfig, fileBasedStore)
	if err := loader.LoadResources(); err != nil {
		return fmt.Errorf("failed to load VC settings resources: %w", err)
	}
	return nil
}

// parseSettingsFile parses a declarative resource file into a settings record.
func parseSettingsFile(data []byte) (interface{}, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if len(root.Content) == 0 {
		return nil, fmt.Errorf("empty VC settings document")
	}
	req, err := ParseDocument(root.Content[0])
	if err != nil {
		return nil, err
	}
	return &OpenID4VCSettings{ID: req.ID, ProjectID: req.ProjectID, Settings: req.Settings}, nil
}

// validateDeclarativeSettings validates a declarative settings record as it is loaded. projects records the
// project of each settings record loaded so far, so a second file for one project is refused. The settings are
// checked over the deployment.yaml base: declarative settings records load before the server configuration.
func validateDeclarativeSettings(data interface{}, dbStore openID4VCSettingsStoreInterface,
	projects map[string]string) error {
	// Declarative resources load outside any request, so the configured identifier applies.
	ctx := context.Background()
	profile, ok := data.(*OpenID4VCSettings)
	if !ok {
		return fmt.Errorf("invalid type: expected *OpenID4VCSettings")
	}
	if strings.TrimSpace(profile.ID) == "" {
		return fmt.Errorf("VC settings ID is required")
	}
	if strings.TrimSpace(profile.ProjectID) == "" {
		return fmt.Errorf("VC settings '%s' must name its projectId", profile.ID)
	}
	if other, seen := projects[profile.ProjectID]; seen && other != profile.ID {
		return fmt.Errorf("VC settings '%s' and '%s' both belong to project '%s'; a project has one",
			other, profile.ID, profile.ProjectID)
	}
	settings, svcErr := normalizeSettings(ctx, profile.Settings)
	if svcErr != nil {
		return fmt.Errorf("invalid settings in VC settings '%s': %s", profile.ID, svcErr.ErrorDescription.DefaultValue)
	}
	profile.Settings = settings

	if dbStore != nil {
		exists, err := dbStore.IsSettingsExist(ctx, profile.ID)
		if err != nil {
			return fmt.Errorf("failed to check for duplicate VC settings ID '%s': %w", profile.ID, err)
		}
		if exists {
			return fmt.Errorf("VC settings with ID '%s' already exists in database", profile.ID)
		}
		if _, err := dbStore.GetSettingsByProject(ctx, profile.ProjectID); err == nil {
			return fmt.Errorf("project '%s' of VC settings '%s' already has a profile in database",
				profile.ProjectID, profile.ID)
		}
	}
	projects[profile.ProjectID] = profile.ID
	return nil
}
