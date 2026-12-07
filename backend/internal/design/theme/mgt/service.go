// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package thememgt provides theme management functionality.
package thememgt

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

const loggerComponentName = "ThemeMgtService"

// projectIDQueryParam is the query parameter that lists the themes of one project.
const projectIDQueryParam = "projectId"

// maxProjectIDLength is the length of the PROJECT_ID column of THEME.
const maxProjectIDLength = 36

// ThemeMgtServiceInterface defines the interface for the theme management service.
type ThemeMgtServiceInterface interface {
	GetThemeList(ctx context.Context, limit, offset int) (*ThemeList, *tidcommon.ServiceError)
	// GetOrganizationThemeList lists the themes for the organization view. Where projects are optional it leaves out
	// the themes of a project unless includeAll is set.
	GetOrganizationThemeList(ctx context.Context, limit, offset int, includeAll bool) (*ThemeList,
		*tidcommon.ServiceError)
	GetThemeListByProject(ctx context.Context, projectID string, limit, offset int) (*ThemeList,
		*tidcommon.ServiceError)
	ProjectHasThemes(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError)
	CreateTheme(ctx context.Context, theme CreateThemeRequestWithID) (*Theme, *tidcommon.ServiceError)
	GetTheme(ctx context.Context, id string) (*Theme, *tidcommon.ServiceError)
	UpdateTheme(ctx context.Context, id string, theme UpdateThemeRequest) (*Theme, *tidcommon.ServiceError)
	DeleteTheme(ctx context.Context, id string) *tidcommon.ServiceError
	IsThemeExist(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
	SetDependencyRegistry(r resourcedependency.Registry)
	GetThemeUsages(ctx context.Context, id string, limit, offset int) (
		*resourcedependency.DependenciesResponse, *tidcommon.ServiceError)
}

// themeMgtService is the default implementation of the ThemeMgtServiceInterface.
type themeMgtService struct {
	authzService       sysauthz.SystemAuthorizationServiceInterface
	themeMgtStore      themeMgtStoreInterface
	dependencyRegistry resourcedependency.Registry
	// projectChecker is nil on a deployment that serves no projects.
	projectChecker projectChecker
	// projectRequired is set on a deployment that serves projects, where every theme belongs to one.
	projectRequired bool
	logger          *log.Logger
	bus             eventbus.EventBusInterface
	// managed says which themes a control plane deployed, which stay read only here. Nil where nothing
	// is deployed from one.
	managed managedresource.StoreInterface
}

// setManagedStore gives the service the record of what a control plane deployed.
func setManagedStore(service ThemeMgtServiceInterface, managed managedresource.StoreInterface) {
	if ts, ok := service.(*themeMgtService); ok {
		ts.managed = managed
	}
}

// setProjectRequired sets whether every theme must be created in a project.
func setProjectRequired(service ThemeMgtServiceInterface, required bool) {
	if ts, ok := service.(*themeMgtService); ok {
		ts.projectRequired = required
	}
}

// projectChecker checks that the project a theme names exists and manages design.
type projectChecker interface {
	ValidateProjectType(ctx context.Context, projectID string,
		resourceType security.ResourceType) *tidcommon.ServiceError
}

// newThemeMgtService creates a new instance of ThemeMgtService with injected dependencies.
func newThemeMgtService(themeMgtStore themeMgtStoreInterface, bus eventbus.EventBusInterface,
	projectChecker projectChecker, authzService sysauthz.SystemAuthorizationServiceInterface) ThemeMgtServiceInterface {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	return &themeMgtService{
		authzService:   authzService,
		themeMgtStore:  themeMgtStore,
		projectChecker: projectChecker,
		logger:         logger,
		bus:            bus,
	}
}

// GetThemeList retrieves a list of theme configurations.
func (ts *themeMgtService) GetThemeList(ctx context.Context, limit, offset int) (*ThemeList, *tidcommon.ServiceError) {
	return ts.listThemes(ctx, limit, offset, false, "")
}

// GetOrganizationThemeList retrieves the themes for the organization view. Where projects are optional, the listing
// leaves out the themes of a project unless includeAll is set.
func (ts *themeMgtService) GetOrganizationThemeList(ctx context.Context, limit, offset int, includeAll bool) (
	*ThemeList, *tidcommon.ServiceError) {
	return ts.listThemes(ctx, limit, offset, !includeAll && ts.projectChecker != nil && !ts.projectRequired,
		utils.IncludeAllQueryParam(includeAll))
}

// listThemes lists themes, leaving the themes of a project out when excludeProjects is set. extraQuery is
// carried into the pagination links.
func (ts *themeMgtService) listThemes(ctx context.Context, limit, offset int, excludeProjects bool,
	extraQuery string) (*ThemeList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	var totalCount int
	var err error
	if excludeProjects {
		totalCount, err = ts.themeMgtStore.GetThemeListCountOutsideProjects(ctx)
	} else {
		totalCount, err = ts.themeMgtStore.GetThemeListCount(ctx)
	}
	if err != nil {
		ts.logger.Error(ctx, "Failed to get theme count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	var themes []Theme
	if excludeProjects {
		themes, err = ts.themeMgtStore.GetThemeListOutsideProjects(ctx, limit, offset)
	} else {
		themes, err = ts.themeMgtStore.GetThemeList(ctx, limit, offset)
	}
	if err != nil {
		ts.logger.Error(ctx, "Failed to list themes", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	if err := managedresource.MarkDeployed(ctx, ts.managed, themes,
		func(t *Theme) string { return t.ID }, func(t *Theme) { t.IsReadOnly = true },
		managedresource.TypeTheme); err != nil {
		// Every write to such a theme is refused whatever the list says, so it is served without the flag.
		ts.logger.Error(ctx, "Failed to read which themes a control plane deployed", log.Error(err))
	}

	response := &ThemeList{
		TotalResults: totalCount,
		Themes:       themes,
		StartIndex:   offset + 1,
		Count:        len(themes),
		Links:        buildPaginationLinks(limit, offset, totalCount, extraQuery),
	}

	return response, nil
}

// GetThemeListByProject retrieves the themes of a project. A project that does not exist has none.
func (ts *themeMgtService) GetThemeListByProject(ctx context.Context, projectID string, limit, offset int) (
	*ThemeList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	extraQuery := "&" + projectIDQueryParam + "=" + url.QueryEscape(projectID)
	if projectID == "" {
		return &ThemeList{
			Themes:     []Theme{},
			StartIndex: offset + 1,
			Links:      buildPaginationLinks(limit, offset, 0, extraQuery),
		}, nil
	}

	totalCount, err := ts.themeMgtStore.GetThemeListCountByProject(ctx, projectID)
	if err != nil {
		ts.logger.Error(ctx, "Failed to get theme count in project", log.String("projectID", projectID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	themes, err := ts.themeMgtStore.GetThemeListByProject(ctx, projectID, limit, offset)
	if err != nil {
		ts.logger.Error(ctx, "Failed to list themes in project", log.String("projectID", projectID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return &ThemeList{
		TotalResults: totalCount,
		Themes:       themes,
		StartIndex:   offset + 1,
		Count:        len(themes),
		Links:        buildPaginationLinks(limit, offset, totalCount, extraQuery),
	}, nil
}

// ProjectHasThemes reports whether any theme belongs to the project.
func (ts *themeMgtService) ProjectHasThemes(ctx context.Context, projectID string) (bool,
	*tidcommon.ServiceError) {
	count, err := ts.themeMgtStore.GetThemeListCountByProject(ctx, projectID)
	if err != nil {
		ts.logger.Error(ctx, "Failed to count themes in project", log.String("projectID", projectID),
			log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return count > 0, nil
}

// CreateTheme creates a new theme configuration.
func (ts *themeMgtService) CreateTheme(ctx context.Context, theme CreateThemeRequestWithID) (*Theme,
	*tidcommon.ServiceError) {
	created, svcErr := ts.createTheme(ctx, theme)
	var themeID string
	if svcErr == nil {
		themeID = created.ID
	}
	ts.publishThemeEvent(ctx, audit.EventThemeCreate, audit.ActionCreate, themeID, svcErr)
	return created, svcErr
}

// createTheme creates a new theme configuration without publishing its audit event.
func (ts *themeMgtService) createTheme(ctx context.Context, theme CreateThemeRequestWithID) (*Theme,
	*tidcommon.ServiceError) {
	ts.logger.Debug(ctx, "Creating theme configuration")

	if svcErr := ts.checkWriteAccess(ctx, security.ActionCreateDesign); svcErr != nil {
		return nil, svcErr
	}

	if theme.DisplayName == "" {
		return nil, &ErrorMissingDisplayName
	}

	if theme.Handle == "" {
		return nil, &ErrorMissingThemeHandle
	}

	// Check if store is in pure declarative mode
	if isDeclarativeModeEnabled() {
		return nil, &ErrorCannotModifyDeclarativeResource
	}

	conflict, err := ts.themeMgtStore.IsThemeHandleConflict(ctx, theme.Handle, "")
	if err != nil {
		ts.logger.Error(ctx, "Failed to check theme handle conflict", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if conflict {
		return nil, &ErrorDuplicateThemeHandle
	}

	if err := ts.validateThemePreferences(ctx, theme.Theme); err != nil {
		return nil, err
	}

	// A deployment that serves projects keeps every theme in one.
	if theme.ProjectID == "" {
		if ts.projectRequired {
			return nil, &ErrorProjectRequired
		}
	} else if err := ts.validateProject(ctx, theme.ProjectID); err != nil {
		return nil, err
	}

	id := theme.ID
	if id == "" {
		var err error
		id, err = utils.GenerateUUIDv7()
		if err != nil {
			ts.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
	}

	storeReq := CreateThemeRequest{
		Handle:      theme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		ProjectID:   theme.ProjectID,
		Theme:       theme.Theme,
	}

	if err := ts.themeMgtStore.CreateTheme(ctx, id, storeReq); err != nil {
		ts.logger.Error(ctx, "Failed to create theme", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	createdTheme := &Theme{
		ID:          id,
		Handle:      theme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		ProjectID:   theme.ProjectID,
		Theme:       theme.Theme,
	}

	ts.logger.Debug(ctx, "Successfully created theme", log.String("id", id))
	return createdTheme, nil
}

// GetTheme retrieves a specific theme configuration by its id.
func (ts *themeMgtService) GetTheme(ctx context.Context, id string) (*Theme, *tidcommon.ServiceError) {
	ts.logger.Debug(ctx, "Retrieving theme", log.String("id", id))

	if id == "" {
		return nil, &ErrorInvalidThemeID
	}

	theme, err := ts.themeMgtStore.GetTheme(ctx, id)
	if err != nil {
		if errors.Is(err, errThemeNotFound) {
			ts.logger.Debug(ctx, "Theme not found", log.String("id", id))
			return nil, &ErrorThemeNotFound
		}
		ts.logger.Error(ctx, "Failed to retrieve theme", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	if !theme.IsReadOnly {
		deployed, err := managedresource.IsDeployed(ctx, ts.managed, id, managedresource.TypeTheme)
		if err != nil {
			// Every write to such a theme is refused whatever the read says, so it is served without the flag.
			ts.logger.Error(ctx, "Failed to read whether a control plane deployed the theme",
				log.String("id", id), log.Error(err))
		}
		theme.IsReadOnly = deployed
	}

	ts.logger.Debug(ctx, "Successfully retrieved theme", log.String("id", theme.ID))
	return &theme, nil
}

// refuseManaged refuses a change to a theme a control plane deployed, unless the change is the managed
// import's: only a deploy from the control plane changes or removes it.
func (ts *themeMgtService) refuseManaged(ctx context.Context, id string) *tidcommon.ServiceError {
	managed, err := managedresource.IsReadOnly(ctx, ts.managed, id, managedresource.TypeTheme)
	if err != nil {
		ts.logger.Error(ctx, "Failed to read whether a control plane deployed the theme",
			log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if managed {
		return &ErrorManagedTheme
	}
	return nil
}

// UpdateTheme updates an existing theme configuration.
func (ts *themeMgtService) UpdateTheme(ctx context.Context, id string, theme UpdateThemeRequest) (*Theme,
	*tidcommon.ServiceError) {
	updated, svcErr := ts.updateTheme(ctx, id, theme)
	ts.publishThemeEvent(ctx, audit.EventThemeUpdate, audit.ActionUpdate, id, svcErr)
	return updated, svcErr
}

// updateTheme updates an existing theme configuration without publishing its audit event.
func (ts *themeMgtService) updateTheme(ctx context.Context, id string, theme UpdateThemeRequest) (*Theme,
	*tidcommon.ServiceError) {
	ts.logger.Debug(ctx, "Updating theme", log.String("id", id))

	if svcErr := ts.checkWriteAccess(ctx, security.ActionUpdateDesign); svcErr != nil {
		return nil, svcErr
	}

	if id == "" {
		return nil, &ErrorInvalidThemeID
	}

	if theme.DisplayName == "" {
		return nil, &ErrorMissingDisplayName
	}

	// Check if the theme is declarative (read-only)
	if ts.themeMgtStore.IsThemeDeclarative(ctx, id) {
		return nil, &ErrorCannotModifyDeclarativeResource
	}
	if svcErr := ts.refuseManaged(ctx, id); svcErr != nil {
		return nil, svcErr
	}

	// Fetch existing theme to enforce handle immutability
	existingTheme, err := ts.themeMgtStore.GetTheme(ctx, id)
	if err != nil {
		if errors.Is(err, errThemeNotFound) {
			return nil, &ErrorThemeNotFound
		}
		ts.logger.Error(ctx, "Failed to retrieve theme", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Handle is immutable; reject if a different value is provided
	if theme.Handle != "" && theme.Handle != existingTheme.Handle {
		return nil, &ErrorThemeHandleImmutable
	}

	if err := ts.validateThemePreferences(ctx, theme.Theme); err != nil {
		return nil, err
	}

	// An update that names no project keeps the theme in its project. The project is checked only when the
	// update moves the theme to another one, so a theme whose project is gone can still be edited.
	if theme.ProjectID == "" {
		theme.ProjectID = existingTheme.ProjectID
	} else if theme.ProjectID != existingTheme.ProjectID {
		if err := ts.validateProject(ctx, theme.ProjectID); err != nil {
			return nil, err
		}
	}

	if err := ts.themeMgtStore.UpdateTheme(ctx, id, theme); err != nil {
		ts.logger.Error(ctx, "Failed to update theme", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	updatedTheme := &Theme{
		ID:          id,
		Handle:      existingTheme.Handle,
		DisplayName: theme.DisplayName,
		Description: theme.Description,
		ProjectID:   theme.ProjectID,
		Theme:       theme.Theme,
	}

	ts.logger.Debug(ctx, "Successfully updated theme", log.String("id", id))
	return updatedTheme, nil
}

// DeleteTheme deletes a theme configuration.
func (ts *themeMgtService) DeleteTheme(ctx context.Context, id string) *tidcommon.ServiceError {
	svcErr := ts.deleteTheme(ctx, id)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errThemeNotFoundNoop {
		return nil
	}
	ts.publishThemeEvent(ctx, audit.EventThemeDelete, audit.ActionDelete, id, svcErr)
	return svcErr
}

// deleteTheme deletes a theme configuration without publishing its audit event.
func (ts *themeMgtService) deleteTheme(ctx context.Context, id string) *tidcommon.ServiceError {
	ts.logger.Debug(ctx, "Deleting theme", log.String("id", id))

	if svcErr := ts.checkWriteAccess(ctx, security.ActionDeleteDesign); svcErr != nil {
		return svcErr
	}

	if id == "" {
		return &ErrorInvalidThemeID
	}

	// Check if the theme is declarative (read-only)
	if ts.themeMgtStore.IsThemeDeclarative(ctx, id) {
		return &ErrorCannotModifyDeclarativeResource
	}
	if svcErr := ts.refuseManaged(ctx, id); svcErr != nil {
		return svcErr
	}

	// Check if theme exists. Return success for non-existing themes (idempotent delete).
	exists, err := ts.themeMgtStore.IsThemeExist(ctx, id)
	if err != nil {
		ts.logger.Error(ctx, "Failed to check theme existence", log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}

	if !exists {
		ts.logger.Debug(ctx, "Theme not found for deletion, returning success", log.String("id", id))
		return errThemeNotFoundNoop
	}

	// A theme can be deleted even while applications reference it: those applications keep their
	// reference and fall back to the system default theme at read time (see the design resolve
	// service). References are surfaced informationally through GetThemeUsages.
	if err := ts.themeMgtStore.DeleteTheme(ctx, id); err != nil {
		ts.logger.Error(ctx, "Failed to delete theme", log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}

	ts.logger.Debug(ctx, "Successfully deleted theme", log.String("id", id))
	return nil
}

// publishThemeEvent publishes the audit event of an attempt on the theme with id, after the change was
// stored or refused. Only the ID is recorded, never the theme's handle, names or content.
func (ts *themeMgtService) publishThemeEvent(ctx context.Context, name string, action audit.Action,
	id string, svcErr *tidcommon.ServiceError) {
	// A failed attempt keeps the ID the caller asked for, even one that matches no theme, as forensic
	// evidence of what was probed; the payload caps it and the sink escapes it.
	target := audit.Ref{Type: audit.TargetTypeTheme, ID: id}
	eventbus.TryPublish(ctx, ts.bus,
		eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// IsThemeExist checks if a theme exists.
func (ts *themeMgtService) IsThemeExist(ctx context.Context, id string) (bool, *tidcommon.ServiceError) {
	if id == "" {
		return false, &ErrorInvalidThemeID
	}

	exists, err := ts.themeMgtStore.IsThemeExist(ctx, id)
	if err != nil {
		ts.logger.Error(ctx, "Failed to check theme existence", log.String("id", id), log.Error(err))
		return false, &tidcommon.InternalServerError
	}

	return exists, nil
}

// SetDependencyRegistry injects the dependency registry. Called by servicemanager after the
// provider services are initialized to avoid a cyclic import.
func (ts *themeMgtService) SetDependencyRegistry(r resourcedependency.Registry) {
	ts.dependencyRegistry = r
}

// GetThemeUsages returns the resources that reference this theme.
func (ts *themeMgtService) GetThemeUsages(
	ctx context.Context, id string, limit, offset int,
) (*resourcedependency.DependenciesResponse, *tidcommon.ServiceError) {
	if id == "" {
		return nil, &ErrorInvalidThemeID
	}

	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	exists, err := ts.themeMgtStore.IsThemeExist(ctx, id)
	if err != nil {
		ts.logger.Error(ctx, "Failed to check theme existence", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if !exists {
		return nil, &ErrorThemeNotFound
	}

	if ts.dependencyRegistry == nil {
		ts.logger.Warn(ctx, "Dependency registry not set; returning unknown dependencies", log.String("id", id))
		return &resourcedependency.DependenciesResponse{
			TotalResults: nil,
			Count:        0,
			Summary:      nil,
			Usages:       []resourcedependency.ResourceDependency{},
		}, nil
	}

	result, err := ts.dependencyRegistry.GetDependencies(ctx, resourcedependency.ResourceTypeTheme, id)
	if err != nil {
		ts.logger.Error(ctx, "Failed to get theme usages", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return resourcedependency.PaginateUsages(result, limit, offset), nil
}

// validateProject checks that the project a theme names exists and manages design. It returns
// ErrorInvalidProject when the project does not exist, and the project service's error as it is when the
// project does not manage design.
//
// A deployment that serves no projects, such as a Data Plane, cannot check that the project exists. It keeps a
// project ID that fits the column as given, so that imported configuration retains it.
func (ts *themeMgtService) validateProject(ctx context.Context, projectID string) *tidcommon.ServiceError {
	if len(projectID) > maxProjectIDLength {
		return &ErrorInvalidProject
	}
	if ts.projectChecker == nil {
		return nil
	}
	svcErr := ts.projectChecker.ValidateProjectType(ctx, projectID, security.ResourceTypeDesign)
	switch {
	case svcErr == nil:
		return nil
	case svcErr.Code == projectscope.ProjectNotFoundErrorCode:
		return &ErrorInvalidProject
	case svcErr.Code == projectscope.TypeNotManagedErrorCode:
		return svcErr
	default:
		return &tidcommon.InternalServerError
	}
}

// validateThemePreferences validates the theme JSON.
func (ts *themeMgtService) validateThemePreferences(
	ctx context.Context, theme json.RawMessage) *tidcommon.ServiceError {
	if len(theme) == 0 {
		return &ErrorMissingTheme
	}

	var result map[string]interface{}
	if err := json.Unmarshal(theme, &result); err != nil {
		ts.logger.Debug(ctx, "Invalid theme JSON", log.Error(err))
		return &ErrorInvalidThemeFormat
	}

	return nil
}

// checkWriteAccess refuses a caller who may not write a theme.
func (ts *themeMgtService) checkWriteAccess(ctx context.Context, action security.Action) *tidcommon.ServiceError {
	allowed, svcErr := ts.authzService.IsActionAllowed(ctx, action,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeDesign})
	if svcErr != nil {
		return &tidcommon.InternalServerError
	}
	if !allowed {
		return &tidcommon.ErrorUnauthorized
	}
	return nil
}

// validatePaginationParams validates limit and offset parameters.
func validatePaginationParams(limit, offset int) *tidcommon.ServiceError {
	if limit < 1 || limit > serverconst.MaxPageSize {
		return tidcommon.CustomServiceError(ErrorInvalidLimitValue, tidcommon.I18nMessage{
			Key:          "error.themeservice.invalid_limit_value_description",
			DefaultValue: "Limit must be between 1 and {{param(max)}}",
			Params:       map[string]string{"max": strconv.Itoa(serverconst.MaxPageSize)},
		})
	}

	if offset < 0 {
		return &ErrorInvalidOffsetValue
	}

	return nil
}

// buildPaginationLinks builds pagination links for the response. extraQuery is appended to each link, so a
// project's list links to the next page of the same project.
func buildPaginationLinks(limit, offset, totalCount int, extraQuery string) []Link {
	shared := utils.BuildPaginationLinks("/design/themes", limit, offset, totalCount, extraQuery)
	links := make([]Link, 0, len(shared))
	for _, link := range shared {
		links = append(links, Link(link))
	}
	return links
}
