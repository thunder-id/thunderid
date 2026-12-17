// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"context"
	"errors"
	"fmt"
	"strings"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"gopkg.in/yaml.v3"
)

const (
	resourceTypePresentationDefinition = "presentation_definition"
	paramTypePresentationDefinition    = "PresentationDefinition"
)

// definitionExporter implements declarativeresource.ResourceExporter for
// OpenID4VP presentation definitions, reading them through the service.
type definitionExporter struct {
	service PresentationDefinitionServiceInterface
}

var _ declarativeresource.ProjectScopedExporter = (*definitionExporter)(nil)

// newDefinitionExporter creates a new presentation-definition exporter.
func newDefinitionExporter(service PresentationDefinitionServiceInterface) *definitionExporter {
	return &definitionExporter{service: service}
}

// GetResourceType returns the resource type identifier for presentation definitions.
func (e *definitionExporter) GetResourceType() string {
	return resourceTypePresentationDefinition
}

// GetParameterizerType returns the parameterizer type name for presentation definitions.
func (e *definitionExporter) GetParameterizerType() string {
	return paramTypePresentationDefinition
}

// GetAllResourceIDs returns the IDs of all mutable (database-backed) presentation
// definitions, excluding any declarative (file-based) definitions.
func (e *definitionExporter) GetAllResourceIDs(ctx context.Context) ([]string, *tidcommon.ServiceError) {
	defs, err := e.service.ListPresentationDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	return e.mutableIDs(ctx, defs, "")
}

// GetProjectResourceIDs returns the IDs of the project's presentation definitions, leaving out declarative ones as
// GetAllResourceIDs does. The service lists every presentation definition, so the list is filtered by project.
func (e *definitionExporter) GetProjectResourceIDs(ctx context.Context,
	projectID string) ([]string, *tidcommon.ServiceError) {
	if projectID == "" {
		return []string{}, nil
	}
	defs, err := e.service.ListPresentationDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	return e.mutableIDs(ctx, defs, projectID)
}

// GetResourceProjectID returns the project an exported presentation definition belongs to.
func (e *definitionExporter) GetResourceProjectID(resource interface{}) string {
	if dto, ok := resource.(*PresentationDefinitionDTO); ok {
		return dto.ProjectID
	}
	return ""
}

// mutableIDs returns the IDs of the database-backed presentation definitions in a list, keeping only those of the
// project when projectID is set.
func (e *definitionExporter) mutableIDs(ctx context.Context, defs []PresentationDefinitionDTO,
	projectID string) ([]string, *tidcommon.ServiceError) {
	ids := make([]string, 0, len(defs))
	for _, dto := range defs {
		if projectID != "" && dto.ProjectID != projectID {
			continue
		}
		isDeclarative, svcErr := e.service.IsPresentationDefinitionDeclarative(ctx, dto.ID)
		if svcErr != nil {
			return nil, svcErr
		}
		if !isDeclarative {
			ids = append(ids, dto.ID)
		}
	}
	return ids, nil
}

// GetResourceByID retrieves a presentation definition by its ID for export.
// The handle is the stable identifier and is returned as the resource name.
func (e *definitionExporter) GetResourceByID(ctx context.Context, id string) (
	interface{}, string, *tidcommon.ServiceError,
) {
	dto, err := e.service.GetPresentationDefinition(ctx, id)
	if err != nil {
		return nil, "", err
	}
	dto.OUHandle = ""
	dto.EnforceTrustedIssuer = true
	return dto, dto.Handle, nil
}

// ValidateResource validates a presentation definition resource prior to export,
// extracting its handle as the stable resource name.
func (e *definitionExporter) ValidateResource(ctx context.Context,
	resource interface{}, id string, logger *log.Logger) (string, *declarativeresource.ExportError) {
	dto, ok := resource.(*PresentationDefinitionDTO)
	if !ok {
		return "", declarativeresource.CreateTypeError(resourceTypePresentationDefinition, id)
	}

	if err := declarativeresource.ValidateResourceName(ctx,
		dto.Handle, resourceTypePresentationDefinition, id, "VP_DEFINITION_VALIDATION_ERROR", logger); err != nil {
		return "", err
	}

	return dto.Handle, nil
}

// GetResourceRules returns the parameterization rules for presentation definitions.
// The claim/value constraint blob (ClaimValues) is the free-form, deployment-specific
// field treated as a dynamic property field.
func (e *definitionExporter) GetResourceRules() *declarativeresource.ResourceRules {
	return &declarativeresource.ResourceRules{
		DynamicPropertyFields: []string{"ClaimValues"},
	}
}

// ViewResource shows an exported presentation definition as a read of it returns it.
func (e *definitionExporter) ViewResource(ctx context.Context, document *yaml.Node) (interface{}, error) {
	return declarativeresource.DecodeView(document, func(dto *PresentationDefinitionDTO) (interface{}, error) {
		resolved, svcErr := e.service.ResolveIssuers(ctx, dto)
		if svcErr != nil {
			return nil, errors.New(svcErr.Error.DefaultValue)
		}
		return toResponse(*dto, resolved.CanSignIn), nil
	})
}

// definitionRequestWithID is the YAML shape of a declarative presentation
// definition: the management request body plus the stable resource ID. The
// claim sets, claim/value constraints and trust fields mirror the JSON request.
type definitionRequestWithID struct {
	ID              string              `yaml:"id"`
	Handle          string              `yaml:"handle"`
	OUID            string              `yaml:"ouId"`
	OUHandle        string              `yaml:"ouHandle"`
	ProjectID       string              `yaml:"projectId"`
	Name            string              `yaml:"name"`
	Description     string              `yaml:"description"`
	VCT             string              `yaml:"vct"`
	Format          string              `yaml:"format"`
	RequestedClaims []string            `yaml:"requestedClaims"`
	MandatoryClaims []string            `yaml:"mandatoryClaims"`
	OptionalClaims  []string            `yaml:"optionalClaims"`
	ClaimValues     map[string][]string `yaml:"claimValues"`
	TrustedIssuers  []string            `yaml:"trustedIssuers"`
}

// loadDeclarativeResources loads declarative presentation-definition resources from YAML files
// into the file store. The dbStore parameter is optional and is used only for duplicate checking
// in composite mode. The service parameter resolves ouHandle to ouId.
func loadDeclarativeResources(
	fileStore *definitionFileBasedStore, dbStore definitionStoreInterface,
	service presentationDefinitionDeclarativeService,
) error {
	resourceConfig := declarativeresource.ResourceConfig{
		ResourceType:  paramTypePresentationDefinition,
		DirectoryName: "presentation_definitions",
		Parser:        parseToDefinitionDTOWrapper,
		Validator: func(dto interface{}) error {
			return validateDefinitionWrapper(dto, fileStore, dbStore, service)
		},
		IDExtractor: func(dto interface{}) string {
			return dto.(*PresentationDefinitionDTO).ID
		},
	}

	loader := declarativeresource.NewResourceLoader(resourceConfig, &definitionStorer{store: fileStore})
	if err := loader.LoadResources(); err != nil {
		return fmt.Errorf("failed to load presentation definition resources: %w", err)
	}

	return nil
}

// parseToDefinitionDTOWrapper wraps parseToDefinitionDTO to match the expected signature.
func parseToDefinitionDTOWrapper(data []byte) (interface{}, error) {
	return parseToDefinitionDTO(data)
}

// parseToDefinitionDTO unmarshals YAML data into a presentation definition DTO.
func parseToDefinitionDTO(data []byte) (*PresentationDefinitionDTO, error) {
	var req definitionRequestWithID
	if err := yaml.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	return buildDefinitionDTOFromRequest(req), nil
}

// buildDefinitionDTOFromRequest maps a parsed YAML request to a managed DTO,
// applying the same field mapping the management API uses in requestToDTO.
func buildDefinitionDTOFromRequest(req definitionRequestWithID) *PresentationDefinitionDTO {
	return &PresentationDefinitionDTO{
		ID:              req.ID,
		Handle:          req.Handle,
		OUID:            req.OUID,
		OUHandle:        req.OUHandle,
		ProjectID:       req.ProjectID,
		Name:            req.Name,
		Description:     req.Description,
		VCT:             req.VCT,
		Format:          req.Format,
		RequestedClaims: req.RequestedClaims,
		MandatoryClaims: req.MandatoryClaims,
		OptionalClaims:  req.OptionalClaims,
		ClaimValues:     req.ClaimValues,
		TrustedIssuers:  req.TrustedIssuers,
	}
}

// validateDefinitionWrapper validates a declarative presentation definition: it must carry an ID,
// pass the same field validation the management API applies, resolve to an existing organization
// unit, and not reuse an ID or handle already claimed by another file.
func validateDefinitionWrapper(
	dto interface{}, fileStore *definitionFileBasedStore, dbStore definitionStoreInterface,
	service presentationDefinitionDeclarativeService,
) error {
	def, ok := dto.(*PresentationDefinitionDTO)
	if !ok {
		return fmt.Errorf("invalid type: expected *PresentationDefinitionDTO")
	}
	if def.ID == "" {
		return fmt.Errorf("presentation definition ID is required")
	}
	if svcErr := validateDefinition(def); svcErr != nil {
		return fmt.Errorf("validation failed: %s: %s", svcErr.Error.String(), svcErr.ErrorDescription.String())
	}
	if service != nil {
		if svcErr := service.ResolvePresentationDefinitionOUHandle(context.Background(), def); svcErr != nil {
			if svcErr.Code == ErrorDefinitionProjectRequired.Code {
				return fmt.Errorf("presentation definition '%s' is missing the required projectId", def.Handle)
			}
			if def.ProjectID != "" && def.OUID == "" && strings.TrimSpace(def.OUHandle) == "" {
				return fmt.Errorf("failed to place presentation definition '%s' in the system organization unit",
					def.Handle)
			}
			if def.OUID != "" {
				return fmt.Errorf("organization unit '%s' does not exist for presentation definition '%s'",
					def.OUID, def.Handle)
			}
			return fmt.Errorf("organization unit with handle %q not found for presentation definition '%s'",
				def.OUHandle, def.Handle)
		}
	}
	if strings.TrimSpace(def.OUID) == "" {
		return fmt.Errorf("ouId or ouHandle is required for presentation definition '%s'", def.Handle)
	}
	if service != nil {
		if svcErr := service.ValidateTrustedIssuers(context.Background(), def); svcErr != nil {
			return fmt.Errorf("presentation definition '%s': %s: %s", def.Handle, svcErr.Error.String(),
				svcErr.ErrorDescription.String())
		}
	}
	return checkDuplicateDefinition(context.Background(), def, fileStore, dbStore)
}

// checkDuplicateDefinition rejects a definition whose ID or handle another declarative file already
// claimed, which would otherwise silently overwrite or shadow the earlier one.
func checkDuplicateDefinition(
	ctx context.Context, def *PresentationDefinitionDTO,
	fileStore *definitionFileBasedStore, dbStore definitionStoreInterface,
) error {
	if fileStore != nil {
		if _, err := fileStore.GetPresentationDefinitionByID(ctx, def.ID); err == nil {
			return fmt.Errorf(
				"duplicate presentation definition ID '%s': definition already exists in declarative resources",
				def.ID)
		}
		if _, err := fileStore.GetPresentationDefinitionByHandle(ctx, def.Handle); err == nil {
			return fmt.Errorf(
				"duplicate presentation definition handle '%s': handle already used in declarative resources",
				def.Handle)
		}
	}
	if dbStore != nil {
		_, err := dbStore.GetPresentationDefinitionByID(ctx, def.ID)
		if err == nil {
			return fmt.Errorf(
				"duplicate presentation definition ID '%s': definition already exists in the database store",
				def.ID)
		} else if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("failed to check for duplicate presentation definition ID '%s': %w", def.ID, err)
		}
		_, err = dbStore.GetPresentationDefinitionByHandle(ctx, def.Handle)
		if err == nil {
			return fmt.Errorf(
				"duplicate presentation definition handle '%s': handle already used in the database store",
				def.Handle)
		} else if !errors.Is(err, ErrNotFound) {
			return fmt.Errorf(
				"failed to check for duplicate presentation definition handle '%s': %w", def.Handle, err)
		}
	}
	return nil
}
