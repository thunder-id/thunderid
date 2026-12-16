// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/security"
)

// templateVariablePattern matches only uppercase-only parameter names in the exact forms
// "{{.NAME}}" and "{{- range .NAME}}". This relies on variable names being upper case, as
// varname.DeriveVariableName writes them, and on parameterizer.go only emitting those two template
// forms. Adding lowercase names or new actions like "if"/"with" will
// require updating this regex.
var templateVariablePattern = regexp.MustCompile(`\{\{\.([A-Z0-9_]+)\}\}|\{\{\-\s*range\s+\.([A-Z0-9_]+)\s*\}\}`)

// codeResourceNotInProject marks a resource an export limited to a project names but the project does not
// hold.
const codeResourceNotInProject = "RESOURCE_NOT_IN_PROJECT"

const (
	formatYAML = "yaml"
	formatJSON = "json"

	resourceTypeApplication             = "application"
	resourceTypeConnection              = "connection"
	resourceTypeUserType                = "user_type"
	resourceTypeAgentType               = "agent_type"
	resourceTypeOU                      = "organization_unit"
	resourceTypeProject                 = "project"
	resourceTypeUser                    = "user"
	resourceTypeGroup                   = "group"
	resourceTypeResourceServer          = "resource_server"
	resourceTypeAuthorizationDetailType = "authorization_detail_type"
	resourceTypeRole                    = "role"
	resourceTypeFlow                    = "flow"
	resourceTypeTranslation             = "translation"
	resourceTypeLayout                  = "layout"
	resourceTypeTheme                   = "theme"
	resourceTypeAgent                   = "agent"
	resourceTypeServerConfig            = "server_config"
	resourceTypeCredentialConfiguration = "credential_configuration" //nolint:gosec
	resourceTypePresentationDefinition  = "presentation_definition"
	resourceTypeNotificationTemplate    = "notification_template"
	resourceTypeOpenID4VCSettings       = "openid4vc_settings"
)

// parameterizerInterface defines the interface for template parameterization.
type parameterizerInterface interface {
	ToParameterizedYAML(ctx context.Context, obj interface{},
		resourceType, resourceID string,
		rules *declarativeresource.ResourceRules) (string, map[string]string, map[string]bool, error)
	PlaceholderValues(ctx context.Context, obj interface{},
		resourceType, resourceID string,
		rules *declarativeresource.ResourceRules) (map[string]string, map[string]string, error)
}

// ExportServiceInterface defines the interface for the export service.
type ExportServiceInterface interface {
	ExportResources(ctx context.Context, request *ExportRequest) (*ExportResponse, *tidcommon.ServiceError)
	// ReadResources answers as ExportResources does without recording an export, for a caller that
	// reads the configuration on the deployment's behalf, such as a gateway capturing a version.
	ReadResources(ctx context.Context, request *ExportRequest) (*ExportResponse, *tidcommon.ServiceError)
	// PlaceholderValues returns the values an export of one resource would refer to by name, as
	// variables and secrets keyed by the name the export writes, without exporting anything.
	//
	// It reads the resource it is given rather than the stored one, so a caller that has just
	// written a resource can pass what it wrote, including a value no read returns. The resource
	// must be of the type the exporter registered for resourceType reads back.
	PlaceholderValues(ctx context.Context, resourceType string, resource interface{}) (
		map[string]string, map[string]string, error)
}

// projectChecker reports whether a project exists.
type projectChecker interface {
	ProjectExists(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
}

// exportService implements the ExportServiceInterface.
type exportService struct {
	parameterizer parameterizerInterface
	registry      *resourceExporterRegistry
	bus           eventbus.EventBusInterface
	// projects checks the project an export is limited to. Nil on a deployment that serves no projects.
	projects projectChecker
	// runtime exports what a control plane's operator asks for from the default gateway, where the
	// configuration is authored. Nil where this deployment holds the configuration it exports.
	runtime RuntimeSource
}

// newExportService creates a new instance of exportService.
func newExportService(
	exporters []declarativeresource.ResourceExporter, param parameterizerInterface, bus eventbus.EventBusInterface,
	projects projectChecker, runtime RuntimeSource,
) ExportServiceInterface {
	// Create registry and register all exporters
	registry := newResourceExporterRegistry()
	for _, exporter := range exporters {
		registry.Register(exporter)
	}

	return &exportService{
		parameterizer: param,
		registry:      registry,
		bus:           bus,
		projects:      projects,
		runtime:       runtime,
	}
}

// ExportResources exports the specified resources as YAML files. The request is recorded once, as failed
// when any resource it names could not be exported; what it names and what it returns are never recorded.
//
// Value references are exported to the management API key alone, and the key is exported nothing else,
// so it never reads a value.
func (es *exportService) ExportResources(
	ctx context.Context, request *ExportRequest,
) (*ExportResponse, *tidcommon.ServiceError) {
	references := request != nil && request.Options != nil && request.Options.ValueReferences
	forwarded := es.runtime != nil && request != nil && request.Options != nil &&
		request.Options.ThroughDefaultGateway
	var response *ExportResponse
	var svcErr *tidcommon.ServiceError
	switch {
	case forwarded && security.GetToken(ctx) == "":
		svcErr = &ErrorForwardingNeedsToken
	case references && !security.IsManagementAPIKey(ctx):
		svcErr = &ErrorValueReferencesNeedManagementKey
	case !references && security.IsManagementAPIKey(ctx):
		svcErr = &ErrorManagementKeyNeedsValueReferences
	case references:
		response, svcErr = es.exportResources(declarativeresource.WithValueReferences(ctx), request)
	case forwarded:
		response, svcErr = es.exportThroughRuntime(ctx, request)
	default:
		response, svcErr = es.exportResources(ctx, request)
	}
	itemFailed := response != nil && response.Summary != nil && len(response.Summary.Errors) > 0
	target := audit.Ref{Type: audit.TargetTypeConfiguration}
	eventbus.TryPublish(ctx, es.bus, eventbus.NewEvent(ctx, audit.EventConfigurationExport).With(
		audit.BatchPayload(ctx, target, audit.ActionExport, svcErr, itemFailed)))
	return response, svcErr
}

// ReadResources exports the specified resources as YAML files without publishing an audit event.
func (es *exportService) ReadResources(
	ctx context.Context, request *ExportRequest,
) (*ExportResponse, *tidcommon.ServiceError) {
	return es.exportResources(ctx, request)
}

// exportResources exports the specified resources as YAML files without publishing an audit event.
func (es *exportService) exportResources(
	ctx context.Context, request *ExportRequest,
) (*ExportResponse, *tidcommon.ServiceError) {
	return es.exportResourcesReporting(ctx, request, nil)
}

// exportResourcesReporting exports as exportResources does. For an export that holds no resource, it sets
// failed, when given, to the resources that could not be exported, for a caller that takes resources from
// elsewhere too.
func (es *exportService) exportResourcesReporting(
	ctx context.Context, request *ExportRequest, failed *[]ExportError,
) (*ExportResponse, *tidcommon.ServiceError) {
	if request == nil {
		return nil, tidcommon.CustomServiceError(ErrorInvalidRequest, tidcommon.I18nMessage{
			Key:          "error.exportservice.nil_request_description",
			DefaultValue: "Export request cannot be nil",
		})
	}

	if svcErr := es.checkProject(ctx, request.ProjectID); svcErr != nil {
		return nil, svcErr
	}

	// Set default options if not provided
	options := request.Options
	if options == nil {
		options = &ExportOptions{
			Format: formatYAML,
		}
	}
	if options.Format == "" {
		options.Format = formatYAML
	}

	var exportFiles []ExportFile
	var exportErrors []declarativeresource.ExportError
	allVariables := make(map[string]string)
	resourceCounts := make(map[string]int)

	// Map resource types to their IDs from the request
	resourceMap := selection(request)

	// Export resources using the registry
	resourceTypes := make([]string, 0, len(resourceMap))
	for k := range resourceMap {
		resourceTypes = append(resourceTypes, k)
	}
	sort.Strings(resourceTypes)

	// Which resource claimed each template variable, across the whole export. A name is claimed once:
	// two resources sharing one would import with each other's value, and the later one would also
	// overwrite the earlier value collected for the environment file.
	variableOwners := make(map[string]string)

	for _, resourceType := range resourceTypes {
		resourceIDs := resourceMap[resourceType]
		if len(resourceIDs) == 0 {
			continue
		}

		exporter, exists := es.registry.Get(resourceType)
		if !exists {
			log.GetLogger().Warn(ctx, "No exporter registered for resource type",
				log.String("resourceType", resourceType))
			continue
		}

		files, vars, errors, duplicate := es.exportResourcesWithExporter(ctx, exporter, resourceIDs, options,
			variableOwners, request.ProjectID)
		if duplicate != nil {
			return nil, duplicateVariableError(duplicate)
		}
		exportFiles = append(exportFiles, files...)
		for k, v := range vars {
			allVariables[k] = v
		}
		if outside := notInProject(errors); outside != nil {
			return nil, ErrorResourceNotInProject.WithParams(
				map[string]string{"type": outside.ResourceType, "id": outside.ResourceID})
		}
		exportErrors = append(exportErrors, errors...)
		resourceCounts[resourceType] = len(files)
	}

	// What the selection names comes with it, so it can be imported where those are not held. A request
	// that takes every resource of every type has nothing more to add.
	if options.IncludeDependencies && len(exportFiles) > 0 {
		files, vars, errors, duplicate := es.includeDependencies(ctx, resourceMap, exportFiles, options,
			variableOwners, request.ProjectID)
		if duplicate != nil {
			return nil, duplicateVariableError(duplicate)
		}
		for _, file := range files {
			resourceCounts[file.ResourceType]++
		}
		exportFiles = append(exportFiles, files...)
		for k, v := range vars {
			allVariables[k] = v
		}
		exportErrors = append(exportErrors, errors...)
	}

	if len(exportFiles) == 0 {
		if failed != nil {
			*failed = exportErrors
		}
		return nil, noResourcesError()
	}

	// Calculate total size
	var totalSize int64
	for i := range exportFiles {
		exportFiles[i].Size = int64(len(exportFiles[i].Content))
		totalSize += exportFiles[i].Size
	}

	envFile := es.generateEnvFile(exportFiles, allVariables)

	totalFilesCount := len(exportFiles)
	if envFile != nil {
		totalFilesCount++
		totalSize += envFile.Size
	}

	summary := &ExportSummary{
		TotalFiles:    totalFilesCount,
		TotalSize:     totalSize,
		ExportedAt:    time.Now().UTC().Format(time.RFC3339),
		ResourceTypes: resourceCounts,
		Errors:        exportErrors,
	}

	return &ExportResponse{
		Files:   exportFiles,
		EnvFile: envFile,
		Summary: summary,
	}, nil
}

// noResourcesError is returned for an export that holds no resource.
func noResourcesError() *tidcommon.ServiceError {
	return tidcommon.CustomServiceError(ErrorNoResourcesFound, tidcommon.I18nMessage{
		Key:          "error.exportservice.no_valid_resources_for_export_description",
		DefaultValue: "No valid resources found for export",
	})
}

// generateEnvFile extracts template variable names from exported files and builds a .env
// payload, populating each entry with its original value where available.
func (es *exportService) generateEnvFile(files []ExportFile, variables map[string]string) *EnvironmentFile {
	variablesSet := make(map[string]struct{})
	// A list the resource does not have is still a range over its variable, which an import cannot
	// range over as no value, so it is written as an empty list.
	ranged := make(map[string]bool)

	for _, file := range files {
		matches := templateVariablePattern.FindAllStringSubmatch(file.Content, -1)
		for _, match := range matches {
			for i := 1; i < len(match); i++ {
				if match[i] == "" {
					continue
				}
				variablesSet[match[i]] = struct{}{}
				if i == 2 {
					ranged[match[i]] = true
				}
			}
		}
	}

	if len(variablesSet) == 0 {
		return nil
	}

	varNames := make([]string, 0, len(variablesSet))
	for varName := range variablesSet {
		varNames = append(varNames, varName)
	}
	sort.Strings(varNames)

	var contentBuilder strings.Builder
	for _, varName := range varNames {
		contentBuilder.WriteString(varName)
		contentBuilder.WriteString("=")
		value := variables[varName]
		if value == "" && ranged[varName] {
			value = "[]"
		}
		contentBuilder.WriteString(value)
		contentBuilder.WriteString("\n")
	}

	content := contentBuilder.String()
	return &EnvironmentFile{
		FileName: ".env",
		Content:  content,
		Size:     int64(len(content)),
	}
}

// exportResourcesWithExporter exports resources using a registered exporter.
func (es *exportService) exportResourcesWithExporter(
	ctx context.Context,
	exporter declarativeresource.ResourceExporter,
	resourceIDs []string,
	options *ExportOptions,
	variableOwners map[string]string,
	projectID string,
) ([]ExportFile, map[string]string, []declarativeresource.ExportError, *duplicateVariable) {
	logger := log.GetLogger().With(log.String("component", "ExportService"))
	resourceType := exporter.GetResourceType()
	exportFiles := make([]ExportFile, 0, len(resourceIDs))
	exportErrors := make([]declarativeresource.ExportError, 0, len(resourceIDs))
	variableValues := make(map[string]string)
	scoped, projectScoped := exporter.(declarativeresource.ProjectScopedExporter)
	var resourceIDList []string
	if slices.Equal(resourceIDs, []string{"*"}) {
		var ids []string
		var err *tidcommon.ServiceError
		switch {
		case projectID == "":
			ids, err = exporter.GetAllResourceIDs(ctx)
		case projectScoped:
			ids, err = scoped.GetProjectResourceIDs(ctx, projectID)
		default:
			// A type that cannot belong to a project has nothing in one.
			return []ExportFile{}, variableValues, []declarativeresource.ExportError{}, nil
		}
		if err != nil {
			logger.Warn(ctx, "Failed to get all resources",
				log.String("resourceType", resourceType), log.Any("error", err))
			return []ExportFile{}, variableValues, []declarativeresource.ExportError{}, nil
		}
		resourceIDList = ids
	} else {
		resourceIDList = resourceIDs
	}

	for _, resourceID := range resourceIDList {
		// Get the resource
		resource, _, svcErr := exporter.GetResourceByID(ctx, resourceID)
		if svcErr != nil {
			logger.Warn(ctx, "Failed to get resource for export",
				log.String("resourceType", resourceType),
				log.String("resourceID", resourceID),
				log.String("error", svcErr.Error.DefaultValue))
			exportErrors = append(exportErrors, declarativeresource.ExportError{
				ResourceType: resourceType,
				ResourceID:   resourceID,
				Error:        svcErr.Error.DefaultValue,
				Code:         svcErr.Code,
			})
			continue
		}
		if projectID != "" && belongsToAnotherProject(scoped, projectScoped, resource, projectID) {
			exportErrors = append(exportErrors, declarativeresource.ExportError{
				ResourceType: resourceType,
				ResourceID:   resourceID,
				Error:        "The resource does not belong to the project",
				Code:         codeResourceNotInProject,
			})
			continue
		}
		// Validate resource
		validatedName, exportErr := exporter.ValidateResource(ctx, resource, resourceID, logger)
		if exportErr != nil {
			exportErrors = append(exportErrors, *exportErr)
			continue
		}

		// Convert to export format based on options
		var content string
		var fileName string

		if options.Format == formatJSON {
			// Convert to JSON format (could be implemented later)
			logger.Warn(ctx, "JSON format not yet implemented, falling back to YAML")
			options.Format = formatYAML
		}

		templateContent, vars, err := es.generateTemplateFromStruct(ctx,
			resource, exporter.GetParameterizerType(), resourceID, exporter)
		if err != nil {
			logger.Warn(ctx, "Failed to generate template from struct",
				log.String("resourceType", resourceType),
				log.String("resourceID", resourceID),
				log.String("error", err.Error()))
			exportErrors = append(exportErrors, declarativeresource.ExportError{
				ResourceType: resourceType,
				ResourceID:   resourceID,
				Error:        "The resource could not be exported",
				Code:         "TemplateGenerationError",
			})
			continue
		}
		owner := resourceType + "/" + resourceID
		if clash, previous := claimedElsewhere(templateContent, variableOwners, owner); clash != "" {
			return exportFiles, variableValues, exportErrors,
				&duplicateVariable{owner: owner, previous: previous, name: clash}
		}
		claimVariables(templateContent, variableOwners, owner)

		for k, v := range vars {
			variableValues[k] = v
		}
		content = addResourceTypeField(templateContent, resourceType)

		// Determine file name and folder path based on options
		fileName = es.generateFileName(validatedName, resourceType, resourceID, options)
		folderPath := es.generateFolderPath(resourceType, options)

		// Create export file
		exportFile := ExportFile{
			FileName:     fileName,
			Content:      content,
			FolderPath:   folderPath,
			ResourceType: resourceType,
			ResourceID:   resourceID,
		}
		exportFiles = append(exportFiles, exportFile)
	}

	return exportFiles, variableValues, exportErrors, nil
}

// notInProject returns the first error that names a resource outside the project the export is limited to.
func notInProject(errors []declarativeresource.ExportError) *declarativeresource.ExportError {
	for i := range errors {
		if errors[i].Code == codeResourceNotInProject {
			return &errors[i]
		}
	}
	return nil
}

// belongsToAnotherProject reports whether an export limited to projectID must leave out a resource it names.
// A resource at the organization level is let through, as the project's resources may use it.
func belongsToAnotherProject(scoped declarativeresource.ProjectScopedExporter, projectScoped bool,
	resource interface{}, projectID string) bool {
	if !projectScoped {
		return false
	}
	owner := scoped.GetResourceProjectID(resource)
	return owner != "" && owner != projectID
}

// withProject adds the project an export is limited to, so the export always carries the project's own
// document.
func withProject(projects []string, projectID string) []string {
	if projectID == "" || slices.Contains(projects, "*") || slices.Contains(projects, projectID) {
		return projects
	}
	return append(slices.Clone(projects), projectID)
}

// checkProject refuses an export limited to a project that does not exist, or limited to a project on a
// deployment that serves no projects.
func (es *exportService) checkProject(ctx context.Context, projectID string) *tidcommon.ServiceError {
	if projectID == "" {
		return nil
	}
	if es.projects == nil {
		return &ErrorProjectsNotServed
	}
	exists, svcErr := es.projects.ProjectExists(ctx, projectID)
	if svcErr != nil {
		return &tidcommon.InternalServerError
	}
	if !exists {
		return &ErrorProjectNotFound
	}
	return nil
}

// PlaceholderValues names each value the way an export of the resource would, from the resource's own
// type and ID.
func (es *exportService) PlaceholderValues(ctx context.Context, resourceType string,
	resource interface{}) (map[string]string, map[string]string, error) {
	exporter, exists := es.registry.Get(resourceType)
	if !exists {
		return nil, nil, fmt.Errorf("no exporter is registered for resource type %q", resourceType)
	}
	logger := log.GetLogger().With(log.String("component", "ExportService"))
	_, exportErr := exporter.ValidateResource(ctx, resource, "", logger)
	if exportErr != nil {
		return nil, nil, fmt.Errorf("the %s cannot be exported: %s", resourceType, exportErr.Error)
	}
	return es.parameterizer.PlaceholderValues(ctx, resource, exporter.GetParameterizerType(),
		resourceIDOf(exporter, resource), rulesFor(ctx, exporter, resource))
}

// resourceIDOf returns the ID of a resource, read by an exporter that can, or "" when it cannot.
func resourceIDOf(exporter declarativeresource.ResourceExporter, resource interface{}) string {
	if identifier, ok := exporter.(declarativeresource.ResourceIdentifier); ok {
		return identifier.GetResourceID(resource)
	}
	return ""
}

// rulesFor returns the parameterization rules an exporter applies to one resource.
func rulesFor(ctx context.Context, exporter declarativeresource.ResourceExporter,
	data interface{}) *declarativeresource.ResourceRules {
	if pr, ok := exporter.(declarativeresource.PerResourceRuler); ok {
		return pr.GetResourceRulesForResource(ctx, data)
	}
	return exporter.GetResourceRules()
}

func (es *exportService) generateTemplateFromStruct(ctx context.Context, data interface{},
	paramResourceType, resourceID string,
	exporter declarativeresource.ResourceExporter) (string, map[string]string, error) {
	template, vars, _, err := es.parameterizer.ToParameterizedYAML(ctx,
		data, paramResourceType, resourceID, rulesFor(ctx, exporter, data))
	if err != nil {
		return "", nil, err
	}
	return template, vars, nil
}

func addResourceTypeField(content, resourceType string) string {
	fieldLine := "resource_type: " + resourceType
	if strings.HasPrefix(content, fieldLine+"\n") || content == fieldLine {
		return content
	}
	return fieldLine + "\n" + content
}

// sanitizeFileName sanitizes a filename by removing invalid characters.
func sanitizeFileName(name string) string {
	// Replace spaces with underscores and remove special characters
	sanitized := strings.ReplaceAll(name, " ", "_")
	// Remove any characters that are not alphanumeric, hyphens, or underscores
	var result strings.Builder
	for _, char := range sanitized {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' {
			result.WriteRune(char)
		}
	}
	sanitizedName := result.String()
	if sanitizedName == "" {
		sanitizedName = "resource"
	}
	return sanitizedName
}

// generateFileName generates a file name based on naming pattern and options.
// nolint:unparam
func (es *exportService) generateFileName(
	resourceName, resourceType, resourceID string, options *ExportOptions) string {
	// Get file extension based on format
	ext := ".yaml"
	if options.Format == "json" {
		ext = ".json"
	}

	// Use custom naming pattern if provided
	if options.FolderStructure != nil && options.FolderStructure.FileNamingPattern != "" {
		pattern := options.FolderStructure.FileNamingPattern
		pattern = strings.ReplaceAll(pattern, "${name}", sanitizeFileName(resourceName))
		pattern = strings.ReplaceAll(pattern, "${type}", resourceType)
		pattern = strings.ReplaceAll(pattern, "${id}", resourceID)
		return pattern + ext
	}

	// Default naming: sanitized resource name
	return sanitizeFileName(resourceName) + ext
}

// generateFolderPath generates the folder path for a resource based on options.
// nolint:unparam
func (es *exportService) generateFolderPath(resourceType string, options *ExportOptions) string {
	if options.FolderStructure == nil {
		return "" // No folder structure
	}

	// Check for custom structure first
	if options.FolderStructure.CustomStructure != nil {
		if customPath, exists := options.FolderStructure.CustomStructure[resourceType]; exists {
			return customPath
		}
	}

	// Group by type if enabled
	if options.FolderStructure.GroupByType {
		return resourceType + "s" // applications, groups, users, etc.
	}

	return ""
}

// claimedElsewhere reports the first template variable in content that another resource already
// claimed, along with that resource. It returns empty strings when nothing is claimed twice.
func claimedElsewhere(content string, owners map[string]string, resourceID string) (string, string) {
	for _, name := range templateVariableNames(content) {
		if previous, taken := owners[name]; taken && previous != resourceID {
			return name, previous
		}
	}
	return "", ""
}

// claimVariables records this resource as the owner of every variable its template names.
func claimVariables(content string, owners map[string]string, resourceID string) {
	for _, name := range templateVariableNames(content) {
		owners[name] = resourceID
	}
}

// claimedVariablePattern matches the template actions an exporter may write into a resource.
//
// It is deliberately broader than templateVariablePattern, whose matching the environment file
// depends on: a spaced or trimmed action still claims its name here rather than slipping past.
var claimedVariablePattern = regexp.MustCompile(`\{\{-?\s*(?:range\s+)?\.([A-Za-z_][A-Za-z0-9_]*)\s*-?\}\}`)

// templateVariableNames returns the distinct variables a template names, in the order they appear.
func templateVariableNames(content string) []string {
	seen := make(map[string]bool)
	var names []string
	for _, match := range claimedVariablePattern.FindAllStringSubmatch(content, -1) {
		for _, name := range match[1:] {
			if name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

// duplicateVariable names two resources that derive one template variable, and the variable itself.
// The name is carried for the log and not returned to the caller, which only needs to know which two
// resources clashed.
type duplicateVariable struct {
	owner    string
	previous string
	name     string
}

// duplicateVariableError is the refusal of an export where two resources derive one template variable.
func duplicateVariableError(duplicate *duplicateVariable) *tidcommon.ServiceError {
	return tidcommon.CustomServiceError(ErrorDuplicateTemplateVariable, tidcommon.I18nMessage{
		Key: "error.exportservice.duplicate_template_variable_description",
		DefaultValue: fmt.Sprintf(
			"%s and %s derive the same template variable, so both would import the same value",
			duplicate.previous, duplicate.owner),
	})
}

// selection maps each resource type to the IDs an export request names of it.
func selection(request *ExportRequest) map[string][]string {
	return map[string][]string{
		resourceTypeApplication:             request.Applications,
		resourceTypeConnection:              request.Connections,
		resourceTypeUserType:                request.UserTypes,
		resourceTypeAgentType:               request.AgentTypes,
		resourceTypeOU:                      request.OrganizationUnits,
		resourceTypeProject:                 withProject(request.Projects, request.ProjectID),
		resourceTypeUser:                    request.Users,
		resourceTypeGroup:                   request.Groups,
		resourceTypeResourceServer:          request.ResourceServers,
		resourceTypeAuthorizationDetailType: request.AuthorizationDetailTypes,
		resourceTypeRole:                    request.Roles,
		resourceTypeFlow:                    request.Flows,
		resourceTypeTranslation:             request.Translations,
		resourceTypeLayout:                  request.Layouts,
		resourceTypeTheme:                   request.Themes,
		resourceTypeAgent:                   request.Agents,
		resourceTypeServerConfig:            request.ServerConfigs,
		resourceTypeCredentialConfiguration: request.CredentialConfigurations,
		resourceTypePresentationDefinition:  request.PresentationDefinitions,
		resourceTypeNotificationTemplate:    request.NotificationTemplates,
		resourceTypeOpenID4VCSettings:       request.OpenID4VCSettings,
	}
}
