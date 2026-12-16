// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"

// ExportRequest represents the request structure for exporting resources.
type ExportRequest struct {
	Agents                   []string `json:"agents,omitempty"`
	Applications             []string `json:"applications,omitempty"`
	Connections              []string `json:"connections,omitempty"`
	UserTypes                []string `json:"userTypes,omitempty"`
	AgentTypes               []string `json:"agentTypes,omitempty"`
	OrganizationUnits        []string `json:"organizationUnits,omitempty"`
	Projects                 []string `json:"projects,omitempty"`
	Users                    []string `json:"users,omitempty"`
	Groups                   []string `json:"groups,omitempty"`
	ResourceServers          []string `json:"resourceServers,omitempty"`
	AuthorizationDetailTypes []string `json:"authorizationDetailTypes,omitempty"`
	Roles                    []string `json:"roles,omitempty"`
	Flows                    []string `json:"flows,omitempty"`
	Translations             []string `json:"translations,omitempty"`
	Layouts                  []string `json:"layouts,omitempty"`
	Themes                   []string `json:"themes,omitempty"`
	ServerConfigs            []string `json:"serverConfigs,omitempty"`
	CredentialConfigurations []string `json:"credentialConfigurations,omitempty"`
	PresentationDefinitions  []string `json:"presentationDefinitions,omitempty"`
	NotificationTemplates    []string `json:"notificationTemplates,omitempty"`
	OpenID4VCSettings        []string `json:"openID4VCSettings,omitempty"`

	//nolint:lll
	ProjectID string `json:"projectId,omitempty" jsonschema:"ID of a project, from list_projects, to limit the export to it: the project's own document and its resources. A wildcard lists only the project's resources of that type. A resource named by ID that belongs to no project is let through; one in another project refuses the export. Control Plane only."`

	Options *ExportOptions `json:"options,omitempty"`
}

// ExportOptions provides configuration for export behavior.
type ExportOptions struct {
	// IncludeMetadata determines whether to include metadata (creation dates, IDs, etc.)
	IncludeMetadata bool `json:"includeMetadata,omitempty"`

	// IncludeDependencies automatically exports related resources
	IncludeDependencies bool `json:"includeDependencies,omitempty"`

	// ValueReferences writes each value as a reference naming where it is held, and carries no values.
	// Only the management API key asks for it, and the key asks for nothing else.
	ValueReferences bool `json:"valueReferences,omitempty"`

	// ThroughDefaultGateway exports, on a Control Plane, what the Control Plane does not hold from its default
	// gateway, where the configuration is authored, as the caller. A deployment that holds the configuration it
	// exports ignores it.
	ThroughDefaultGateway bool `json:"throughDefaultGateway,omitempty"`

	// Format specifies the output format for individual files (yaml, json)
	Format string `json:"format,omitempty"` // Default: "yaml"

	// Folder structure options
	FolderStructure *FolderStructureOptions `json:"folderStructure,omitempty"`

	// Pagination for bulk exports
	Pagination *PaginationOptions `json:"pagination,omitempty"`
}

// FolderStructureOptions configures how files are organized in exports.
type FolderStructureOptions struct {
	// GroupByType creates separate folders for each resource type
	GroupByType bool `json:"groupByType,omitempty"`

	// CustomStructure allows defining custom folder paths
	CustomStructure map[string]string `json:"customStructure,omitempty"`

	// FileNamingPattern defines how files should be named
	FileNamingPattern string `json:"fileNamingPattern,omitempty"` // e.g., "${name}_${id}", "${type}_${name}"
}

// PaginationOptions configures pagination for bulk exports.
type PaginationOptions struct {
	// Page number (1-based)
	Page int `json:"page,omitempty"`

	// Number of resources per page
	Limit int `json:"limit,omitempty"`
}

// ExportResponse represents the response structure for exporting resources.
type ExportResponse struct {
	Files   []ExportFile     `json:"files"`
	EnvFile *EnvironmentFile `json:"envFile,omitempty"`

	// Summary information about the export
	Summary *ExportSummary `json:"summary,omitempty"`
}

// JSONExportResponse represents the JSON payload returned by the export endpoints.
type JSONExportResponse struct {
	Resources            string `json:"resources,omitempty"`
	EnvironmentVariables string `json:"environment_variables"`
	// Files and Summary are answered to an export of value references, for a caller that keeps each
	// resource's document apart. That answer leaves Resources out, so each document is carried once.
	Files   []ExportFile   `json:"files,omitempty"`
	Summary *ExportSummary `json:"summary,omitempty"`
}

// EnvironmentFile represents a generated .env file containing template variables.
type EnvironmentFile struct {
	FileName string `json:"fileName"`
	Content  string `json:"content"`
	Size     int64  `json:"size,omitempty"`
}

// ExportSummary provides metadata about the export operation.
type ExportSummary struct {
	TotalFiles    int                               `json:"totalFiles"`
	TotalSize     int64                             `json:"totalSizeBytes,omitempty"`
	ExportedAt    string                            `json:"exportedAt,omitempty"`
	ResourceTypes map[string]int                    `json:"resourceTypes,omitempty"` // Type -> count
	Errors        []declarativeresource.ExportError `json:"errors,omitempty"`
	Pagination    *PaginationInfo                   `json:"pagination,omitempty"`
}

// ExportError represents errors that occurred during export.
//
// Deprecated: Use declarativeresource.ExportError instead.
type ExportError = declarativeresource.ExportError

// PaginationInfo provides pagination metadata.
type PaginationInfo struct {
	Page       int  `json:"page"`
	Limit      int  `json:"limit"`
	TotalPages int  `json:"totalPages,omitempty"`
	HasMore    bool `json:"hasMore"`
}

// ExportFile represents a single YAML file in the export response.
type ExportFile struct {
	FileName     string `json:"fileName"`
	Content      string `json:"content"`
	FolderPath   string `json:"folderPath,omitempty"`   // Relative path within the export
	ResourceType string `json:"resourceType,omitempty"` // application, group, user, idp
	ResourceID   string `json:"resourceId,omitempty"`   // ID of the exported resource
	Size         int64  `json:"size,omitempty"`         // File size in bytes
}
