// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package declarativeresource

import (
	"context"
	"fmt"

	"gopkg.in/yaml.v3"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/valueref"
	"github.com/thunder-id/thunderid/internal/system/varname"
)

// ResourceRules defines variables and array variables to parameterize for a resource type.
type ResourceRules struct {
	Variables      []string `yaml:"Variables,omitempty"`
	ArrayVariables []string `yaml:"ArrayVariables,omitempty"`
	// SecretVariables are parameterized exactly as Variables are, and additionally reported as
	// credentials.
	//
	// The distinction is not cosmetic. A value placed in a data plane's variable collection is
	// returned by a read; one placed in its secret collection never is. A client secret listed
	// under Variables would therefore be readable by anything allowed to list variables, which is
	// the difference the two collections exist to make.
	//
	// A dynamic property carries this on itself, through IsSecret. A field named by a rule has
	// nothing to carry it, so it is named here instead.
	SecretVariables       []string `yaml:"SecretVariables,omitempty"`
	DynamicPropertyFields []string `yaml:"DynamicPropertyFields,omitempty"`
}

// ResourceExporter defines the interface that each resource type must implement
// to be exportable. This makes it easy to add new resources to the export functionality.
type ResourceExporter interface {
	// GetResourceType returns the type identifier for this resource (e.g., "application", "identity_provider")
	GetResourceType() string

	// GetParameterizerType returns the type name used by the parameterizer (e.g., "Application", "IdentityProvider")
	GetParameterizerType() string

	// GetAllResourceIDs retrieves all resource IDs for wildcard export
	GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError)

	// GetResourceByID retrieves a single resource by its ID
	// Returns: resource object, resource name, error
	GetResourceByID(ctx context.Context, id string) (interface{}, string, *tidcommon.ServiceError)

	// ValidateResource validates the resource and extracts its name
	// Returns: resource name, export error
	ValidateResource(ctx context.Context, resource interface{}, id string, logger *log.Logger) (string, *ExportError)

	// GetResourceRules returns the parameterization rules for this resource type
	GetResourceRules() *ResourceRules
}

// ProjectScopedExporter is implemented by an exporter whose resources can belong to a project, so that an
// export can be limited to the resources of one project.
type ProjectScopedExporter interface {
	// GetProjectResourceIDs returns the IDs of the resources that belong to the project.
	GetProjectResourceIDs(ctx context.Context, projectID string) ([]string, *tidcommon.ServiceError)
	// GetResourceProjectID returns the ID of the project a resource the exporter read belongs to, or ""
	// when it belongs to no project.
	GetResourceProjectID(resource interface{}) string
}

// PerResourceRuler is an optional interface that an exporter can implement to provide
// resource-instance-specific parameterization rules. When implemented, the export service
// will call GetResourceRulesForResource instead of GetResourceRules, allowing the exporter
// to tailor rules based on the resource's own data (e.g. omit client_secret for public clients).
type PerResourceRuler interface {
	GetResourceRulesForResource(ctx context.Context, resource interface{}) *ResourceRules
}

// ResourceIdentifier is implemented by an exporter whose export names values, so that the ID a name is
// derived from can be read from a resource the exporter was handed rather than looked up.
//
// A value captured as the resource is written is named from the resource itself, and must get the
// same name an export of that resource writes.
type ResourceIdentifier interface {
	// GetResourceID returns the ID of the resource, or "" when the value is not one the exporter reads.
	GetResourceID(resource interface{}) string
}

// SecretFieldLister names the fields of an exported document that hold a credential: the only
// places an import may put the value a "sec:" reference names.
//
// Each field is a path from the document root, keys joined by dots, with "[]" standing for any
// item of a list, such as "inboundAuthConfig[].config.clientSecret". A trailing ".*" names every
// key of a mapping, for a map of credentials keyed by name, and a leading "!" excludes one field
// of it. The paths are the YAML side of the
// exporter's SecretVariables, which is where its reference export writes "sec:" placeholders.
type SecretFieldLister interface {
	SecretFields() []string
}

// SecretFieldsOf collects, by resource type, the secret fields of every exporter that names them.
// A resource type absent from the result has no field that may hold a secret.
func SecretFieldsOf(exporters []ResourceExporter) map[string][]string {
	fields := map[string][]string{}
	for _, exporter := range exporters {
		if lister, ok := exporter.(SecretFieldLister); ok {
			fields[exporter.GetResourceType()] = append(fields[exporter.GetResourceType()], lister.SecretFields()...)
		}
	}
	return fields
}

// ReferenceWriter is implemented by an exporter that writes some placeholders itself rather than
// leaving them to the parameterizer, so it can write them in the style the export uses: a value
// reference such as "sec:NAME" where the export writes references, a template placeholder such as
// "{{.NAME}}" where it writes templates.
type ReferenceWriter interface {
	WriteValueReferences(references bool)
}

// valueReferencesKey marks a context whose export writes value references whatever the plane's style.
type valueReferencesKey struct{}

// WithValueReferences returns a context whose export writes value references, as a control plane's
// does, rather than the style the plane exports in.
func WithValueReferences(ctx context.Context) context.Context {
	return context.WithValue(ctx, valueReferencesKey{}, true)
}

// WritesValueReferences reports whether the context's export writes value references.
func WritesValueReferences(ctx context.Context) bool {
	references, _ := ctx.Value(valueReferencesKey{}).(bool)
	return references
}

// CredentialPlaceholders returns the placeholder an export writes for each credential a resource
// holds, keyed by the credential: a secret reference where the export writes references, and a
// template placeholder where it writes templates.
//
// A stored credential is a one-way hash, so its value never leaves. The placeholder names it instead,
// and the importing deployment fills it from its own secrets or variables. An exporter whose
// credentials sit in a map writes these itself, since the parameterizer only rewrites a slice of
// properties and would export a map's values as they are.
func CredentialPlaceholders(resourceType, resourceID string, credentials []string,
	references bool) map[string]interface{} {
	placeholders := make(map[string]interface{}, len(credentials))
	for _, credential := range credentials {
		name := varname.DeriveVariableName(resourceType, resourceID, credential)
		if references {
			placeholders[credential] = valueref.SecretReference(name)
			continue
		}
		placeholders[credential] = fmt.Sprintf("{{.%s}}", name)
	}
	return placeholders
}

// ValueCapturer keeps the values a resource's export refers to by name, so that whatever later
// resolves those names finds them.
//
// A service that writes a resource hands it here once the write has succeeded, while it still holds
// what a read would not return, such as a client secret it has just generated. The resource type is
// the one its exporter is registered under.
//
// It is optional and best-effort: a service with none behaves exactly as before, and a capture that
// fails is logged by the capturer and never fails the write that triggered it.
type ValueCapturer interface {
	CaptureValues(ctx context.Context, resourceType string, resource interface{})
}

// ResourceViewer is implemented by an exporter that can show a document it exported the way the
// resource's own read returns it, so a resource kept in a configuration version can be shown as that
// read would show it. A value reference such as "var:NAME" is shown as it is, not resolved. An error
// means the document does not read as this resource.
type ResourceViewer interface {
	ViewResource(ctx context.Context, document *yaml.Node) (interface{}, error)
}

// ResourcePartViewer is implemented by a ResourceViewer whose resource has parts: collections the
// resource's own API serves apart from it, such as a group's members. ViewResourceParts shows every
// part a document has, keyed by the path below the resource it is served at, each as the read of
// that path returns it.
type ResourcePartViewer interface {
	ViewResourceParts(ctx context.Context, document *yaml.Node) (map[string]interface{}, error)
}

// DecodeView decodes a document into T and shows it with view, so a viewer reads its document the
// way every other viewer does. A document that does not decode as T is refused with the decode error.
func DecodeView[T, V any](document *yaml.Node, view func(*T) (V, error)) (V, error) {
	var decoded T
	if err := document.Decode(&decoded); err != nil {
		var none V
		return none, err
	}
	return view(&decoded)
}

// ExportError represents errors that occurred during export.
type ExportError struct {
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId,omitempty"`
	Error        string `json:"error"`
	Code         string `json:"code,omitempty"`
}

// CreateTypeError creates a standardized type assertion error.
func CreateTypeError(resourceType, resourceID string) *ExportError {
	return &ExportError{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Error:        "Invalid resource type",
		Code:         "INVALID_TYPE",
	}
}

// ValidateResourceName validates that a resource name is not empty and returns an error if it is.
func ValidateResourceName(
	ctx context.Context, name, resourceType, resourceID, errorCode string, logger *log.Logger) *ExportError {
	if name == "" {
		logger.Warn(ctx, resourceType+" missing name, skipping export",
			log.String("resourceID", resourceID))
		return &ExportError{
			ResourceType: resourceType,
			ResourceID:   resourceID,
			Error:        resourceType + " name is empty",
			Code:         errorCode,
		}
	}
	return nil
}
