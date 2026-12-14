// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package layoutmgt provides layout management functionality.
package layoutmgt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"unicode/utf8"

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

const loggerComponentName = "LayoutMgtService"

// projectIDQueryParam is the query parameter that lists the layouts of one project.
const projectIDQueryParam = "projectId"

// maxProjectIDLength is the length of the PROJECT_ID column. A longer project ID names no project.
const maxProjectIDLength = 36

// LayoutMgtServiceInterface defines the interface for the layout management service.
type LayoutMgtServiceInterface interface {
	GetLayoutList(ctx context.Context, limit, offset int) (*LayoutList, *tidcommon.ServiceError)
	// GetOrganizationLayoutList lists the layouts for the organization view. Where projects are optional it leaves out
	// the layouts of a project unless includeAll is set.
	GetOrganizationLayoutList(ctx context.Context, limit, offset int, includeAll bool) (*LayoutList,
		*tidcommon.ServiceError)
	GetLayoutListByProject(ctx context.Context, projectID string, limit, offset int) (*LayoutList,
		*tidcommon.ServiceError)
	ProjectHasLayouts(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError)
	CreateLayout(ctx context.Context, layout CreateLayoutRequestWithID) (*Layout, *tidcommon.ServiceError)
	GetLayout(ctx context.Context, id string) (*Layout, *tidcommon.ServiceError)
	UpdateLayout(ctx context.Context, id string, layout UpdateLayoutRequest) (*Layout, *tidcommon.ServiceError)
	DeleteLayout(ctx context.Context, id string) *tidcommon.ServiceError
	IsLayoutExist(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
	SetDependencyRegistry(r resourcedependency.Registry)
	GetLayoutUsages(ctx context.Context, id string, limit, offset int) (
		*resourcedependency.DependenciesResponse, *tidcommon.ServiceError)
}

// layoutMgtService is the default implementation of the LayoutMgtServiceInterface.
type layoutMgtService struct {
	authzService       sysauthz.SystemAuthorizationServiceInterface
	layoutMgtStore     layoutMgtStoreInterface
	dependencyRegistry resourcedependency.Registry
	// projectChecker is nil on a deployment that serves no projects.
	projectChecker projectChecker
	// projectRequired is set on a deployment that serves projects, where every layout belongs to one.
	projectRequired bool
	logger          *log.Logger
	bus             eventbus.EventBusInterface
	// managed says which layouts a control plane deployed, which stay read only here. Nil where nothing
	// is deployed from one.
	managed managedresource.StoreInterface
}

// setManagedStore gives the service the record of what a control plane deployed.
func setManagedStore(service LayoutMgtServiceInterface, managed managedresource.StoreInterface) {
	if ls, ok := service.(*layoutMgtService); ok {
		ls.managed = managed
	}
}

// projectChecker checks that the project a layout names exists and manages design.
type projectChecker interface {
	ValidateProjectType(ctx context.Context, projectID string,
		resourceType security.ResourceType) *tidcommon.ServiceError
}

// newLayoutMgtService creates a new instance of LayoutMgtService with injected dependencies.
func newLayoutMgtService(layoutMgtStore layoutMgtStoreInterface, bus eventbus.EventBusInterface,
	projectChecker projectChecker, projectRequired bool,
	authzService sysauthz.SystemAuthorizationServiceInterface) LayoutMgtServiceInterface {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	return &layoutMgtService{
		authzService:    authzService,
		layoutMgtStore:  layoutMgtStore,
		projectChecker:  projectChecker,
		projectRequired: projectRequired,
		logger:          logger,
		bus:             bus,
	}
}

// GetLayoutList retrieves a list of layout configurations.
func (ls *layoutMgtService) GetLayoutList(ctx context.Context, limit, offset int) (*LayoutList,
	*tidcommon.ServiceError) {
	return ls.listLayouts(ctx, limit, offset, false, "")
}

// GetOrganizationLayoutList retrieves the layouts for the organization view. Where projects are optional, the listing
// leaves out the layouts of a project unless includeAll is set.
func (ls *layoutMgtService) GetOrganizationLayoutList(ctx context.Context, limit, offset int, includeAll bool) (
	*LayoutList, *tidcommon.ServiceError) {
	return ls.listLayouts(ctx, limit, offset, !includeAll && ls.projectChecker != nil && !ls.projectRequired,
		utils.IncludeAllQueryParam(includeAll))
}

// listLayouts lists layouts, leaving the layouts of a project out when excludeProjects is set. extraQuery
// is carried into the pagination links.
func (ls *layoutMgtService) listLayouts(ctx context.Context, limit, offset int, excludeProjects bool,
	extraQuery string) (*LayoutList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	var totalCount int
	var err error
	if excludeProjects {
		totalCount, err = ls.layoutMgtStore.GetLayoutListCountOutsideProjects(ctx)
	} else {
		totalCount, err = ls.layoutMgtStore.GetLayoutListCount(ctx)
	}
	if err != nil {
		ls.logger.Error(ctx, "Failed to get layout count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	var layouts []Layout
	if excludeProjects {
		layouts, err = ls.layoutMgtStore.GetLayoutListOutsideProjects(ctx, limit, offset)
	} else {
		layouts, err = ls.layoutMgtStore.GetLayoutList(ctx, limit, offset)
	}
	if err != nil {
		ls.logger.Error(ctx, "Failed to list layouts", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	if err := managedresource.MarkDeployed(ctx, ls.managed, layouts,
		func(t *Layout) string { return t.ID }, func(t *Layout) { t.IsReadOnly = true },
		managedresource.TypeLayout); err != nil {
		// Every write to such a layout is refused whatever the list says, so it is served without the flag.
		ls.logger.Error(ctx, "Failed to read which layouts a control plane deployed", log.Error(err))
	}

	response := &LayoutList{
		TotalResults: totalCount,
		Layouts:      layouts,
		StartIndex:   offset + 1,
		Count:        len(layouts),
		Links:        buildPaginationLinks(limit, offset, totalCount, extraQuery),
	}

	return response, nil
}

// GetLayoutListByProject retrieves the layouts of a project. A project that does not exist has none.
func (ls *layoutMgtService) GetLayoutListByProject(ctx context.Context, projectID string, limit, offset int) (
	*LayoutList, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	extraQuery := "&" + projectIDQueryParam + "=" + url.QueryEscape(projectID)
	if projectID == "" {
		return &LayoutList{
			Layouts:    []Layout{},
			StartIndex: offset + 1,
			Links:      buildPaginationLinks(limit, offset, 0, extraQuery),
		}, nil
	}

	totalCount, err := ls.layoutMgtStore.GetLayoutListCountByProject(ctx, projectID)
	if err != nil {
		ls.logger.Error(ctx, "Failed to get layout count in project", log.String("projectID", projectID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	layouts, err := ls.layoutMgtStore.GetLayoutListByProject(ctx, projectID, limit, offset)
	if err != nil {
		ls.logger.Error(ctx, "Failed to list layouts in project", log.String("projectID", projectID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return &LayoutList{
		TotalResults: totalCount,
		Layouts:      layouts,
		StartIndex:   offset + 1,
		Count:        len(layouts),
		Links:        buildPaginationLinks(limit, offset, totalCount, extraQuery),
	}, nil
}

// ProjectHasLayouts reports whether any layout belongs to the project.
func (ls *layoutMgtService) ProjectHasLayouts(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError) {
	count, err := ls.layoutMgtStore.GetLayoutListCountByProject(ctx, projectID)
	if err != nil {
		ls.logger.Error(ctx, "Failed to count the layouts of a project", log.String("projectID", projectID),
			log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return count > 0, nil
}

// CreateLayout creates a new layout configuration.
func (ls *layoutMgtService) CreateLayout(ctx context.Context, layout CreateLayoutRequestWithID) (*Layout,
	*tidcommon.ServiceError) {
	created, svcErr := ls.createLayout(ctx, layout)
	var layoutID string
	if svcErr == nil {
		layoutID = created.ID
	}
	ls.publishLayoutEvent(ctx, audit.EventLayoutCreate, audit.ActionCreate, layoutID, svcErr)
	return created, svcErr
}

// createLayout creates a new layout configuration without publishing its audit event.
func (ls *layoutMgtService) createLayout(ctx context.Context, layout CreateLayoutRequestWithID) (*Layout,
	*tidcommon.ServiceError) {
	ls.logger.Debug(ctx, "Creating layout configuration")

	if svcErr := ls.checkWriteAccess(ctx, security.ActionCreateDesign); svcErr != nil {
		return nil, svcErr
	}

	if layout.DisplayName == "" {
		return nil, &ErrorMissingDisplayName
	}

	if layout.Handle == "" {
		return nil, &ErrorMissingLayoutHandle
	}

	// Check if store is in pure declarative mode
	if isDeclarativeModeEnabled() {
		return nil, &ErrorCannotModifyDeclarativeResource
	}

	// Where projects are served, a layout belongs to one.
	if layout.ProjectID == "" && ls.projectRequired {
		return nil, &ErrorProjectRequired
	}
	if layout.ProjectID != "" {
		if err := ls.validateProject(ctx, layout.ProjectID); err != nil {
			return nil, err
		}
	}

	conflict, err := ls.layoutMgtStore.IsLayoutHandleConflict(ctx, layout.Handle, "")
	if err != nil {
		ls.logger.Error(ctx, "Failed to check layout handle conflict", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if conflict {
		return nil, &ErrorDuplicateLayoutHandle
	}

	if err := ls.validateLayoutPreferences(ctx, layout.Layout); err != nil {
		return nil, err
	}

	id := layout.ID
	if id == "" {
		var err error
		id, err = utils.GenerateUUIDv7()
		if err != nil {
			ls.logger.Error(ctx, "Failed to generate UUID", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
	}

	storeReq := CreateLayoutRequest{
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		ProjectID:   layout.ProjectID,
		Layout:      layout.Layout,
	}

	if err := ls.layoutMgtStore.CreateLayout(ctx, id, storeReq); err != nil {
		ls.logger.Error(ctx, "Failed to create layout", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	createdLayout := &Layout{
		ID:          id,
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		ProjectID:   layout.ProjectID,
		Layout:      layout.Layout,
	}

	ls.logger.Debug(ctx, "Successfully created layout", log.String("id", id))
	return createdLayout, nil
}

// GetLayout retrieves a specific layout configuration by its id.
func (ls *layoutMgtService) GetLayout(ctx context.Context, id string) (*Layout, *tidcommon.ServiceError) {
	ls.logger.Debug(ctx, "Retrieving layout", log.String("id", id))

	if id == "" {
		return nil, &ErrorInvalidLayoutID
	}

	layout, err := ls.layoutMgtStore.GetLayout(ctx, id)
	if err != nil {
		if errors.Is(err, errLayoutNotFound) {
			ls.logger.Debug(ctx, "Layout not found", log.String("id", id))
			return nil, &ErrorLayoutNotFound
		}
		ls.logger.Error(ctx, "Failed to retrieve layout", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	if !layout.IsReadOnly {
		deployed, err := managedresource.IsDeployed(ctx, ls.managed, id, managedresource.TypeLayout)
		if err != nil {
			// Every write to such a layout is refused whatever the read says, so it is served without the flag.
			ls.logger.Error(ctx, "Failed to read whether a control plane deployed the layout",
				log.String("id", id), log.Error(err))
		}
		layout.IsReadOnly = deployed
	}

	ls.logger.Debug(ctx, "Successfully retrieved layout", log.String("id", layout.ID))
	return &layout, nil
}

// refuseManaged refuses a change to a layout a control plane deployed, unless the change is the managed
// import's: only a deploy from the control plane changes or removes it.
func (ls *layoutMgtService) refuseManaged(ctx context.Context, id string) *tidcommon.ServiceError {
	managed, err := managedresource.IsReadOnly(ctx, ls.managed, id, managedresource.TypeLayout)
	if err != nil {
		ls.logger.Error(ctx, "Failed to read whether a control plane deployed the layout",
			log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if managed {
		return &ErrorManagedLayout
	}
	return nil
}

// UpdateLayout updates an existing layout configuration.
func (ls *layoutMgtService) UpdateLayout(ctx context.Context,
	id string, layout UpdateLayoutRequest) (*Layout, *tidcommon.ServiceError) {
	updated, svcErr := ls.updateLayout(ctx, id, layout)
	ls.publishLayoutEvent(ctx, audit.EventLayoutUpdate, audit.ActionUpdate, id, svcErr)
	return updated, svcErr
}

// updateLayout updates an existing layout configuration without publishing its audit event.
func (ls *layoutMgtService) updateLayout(ctx context.Context,
	id string, layout UpdateLayoutRequest) (*Layout, *tidcommon.ServiceError) {
	ls.logger.Debug(ctx, "Updating layout", log.String("id", id))

	if svcErr := ls.checkWriteAccess(ctx, security.ActionUpdateDesign); svcErr != nil {
		return nil, svcErr
	}

	if id == "" {
		return nil, &ErrorInvalidLayoutID
	}

	if layout.DisplayName == "" {
		return nil, &ErrorMissingDisplayName
	}

	// Check if the layout is declarative (read-only)
	if ls.layoutMgtStore.IsLayoutDeclarative(ctx, id) {
		return nil, &ErrorCannotModifyDeclarativeResource
	}
	if svcErr := ls.refuseManaged(ctx, id); svcErr != nil {
		return nil, svcErr
	}

	// Fetch existing layout to enforce handle immutability
	existingLayout, err := ls.layoutMgtStore.GetLayout(ctx, id)
	if err != nil {
		if errors.Is(err, errLayoutNotFound) {
			return nil, &ErrorLayoutNotFound
		}
		ls.logger.Error(ctx, "Failed to retrieve layout", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Handle is immutable; reject if a different value is provided
	if layout.Handle != "" && layout.Handle != existingLayout.Handle {
		return nil, &ErrorLayoutHandleImmutable
	}

	// An update that names no project keeps the layout in its project. The project is checked only when the
	// update moves the layout to another one, so a layout whose project is gone can still be edited.
	if layout.ProjectID == "" {
		layout.ProjectID = existingLayout.ProjectID
	} else if layout.ProjectID != existingLayout.ProjectID {
		if err := ls.validateProject(ctx, layout.ProjectID); err != nil {
			return nil, err
		}
	}

	if err := ls.validateLayoutPreferences(ctx, layout.Layout); err != nil {
		return nil, err
	}

	if err := ls.layoutMgtStore.UpdateLayout(ctx, id, layout); err != nil {
		ls.logger.Error(ctx, "Failed to update layout", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	updatedLayout := &Layout{
		ID:          id,
		Handle:      existingLayout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		ProjectID:   layout.ProjectID,
		Layout:      layout.Layout,
	}

	ls.logger.Debug(ctx, "Successfully updated layout", log.String("id", id))
	return updatedLayout, nil
}

// DeleteLayout deletes a layout configuration.
func (ls *layoutMgtService) DeleteLayout(ctx context.Context, id string) *tidcommon.ServiceError {
	svcErr := ls.deleteLayout(ctx, id)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errLayoutNotFoundNoop {
		return nil
	}
	ls.publishLayoutEvent(ctx, audit.EventLayoutDelete, audit.ActionDelete, id, svcErr)
	return svcErr
}

// deleteLayout deletes a layout configuration without publishing its audit event.
func (ls *layoutMgtService) deleteLayout(ctx context.Context, id string) *tidcommon.ServiceError {
	ls.logger.Debug(ctx, "Deleting layout", log.String("id", id))

	if svcErr := ls.checkWriteAccess(ctx, security.ActionDeleteDesign); svcErr != nil {
		return svcErr
	}

	if id == "" {
		return &ErrorInvalidLayoutID
	}

	// Check if the layout is declarative (read-only)
	if ls.layoutMgtStore.IsLayoutDeclarative(ctx, id) {
		return &ErrorCannotModifyDeclarativeResource
	}
	if svcErr := ls.refuseManaged(ctx, id); svcErr != nil {
		return svcErr
	}

	// Check if layout exists. Return success for non-existing layouts (idempotent delete).
	exists, err := ls.layoutMgtStore.IsLayoutExist(ctx, id)
	if err != nil {
		ls.logger.Error(ctx, "Failed to check layout existence", log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}

	if !exists {
		ls.logger.Debug(ctx, "Layout not found for deletion, returning success", log.String("id", id))
		return errLayoutNotFoundNoop
	}

	// A layout can be deleted even while applications reference it: those applications keep their
	// reference and fall back to the system default layout at read time (see the design resolve
	// service). References are surfaced informationally through GetLayoutUsages.
	if err := ls.layoutMgtStore.DeleteLayout(ctx, id); err != nil {
		ls.logger.Error(ctx, "Failed to delete layout", log.String("id", id), log.Error(err))
		return &tidcommon.InternalServerError
	}

	ls.logger.Debug(ctx, "Successfully deleted layout", log.String("id", id))
	return nil
}

// publishLayoutEvent publishes the audit event of an attempt on the layout with id, after the change was
// stored or refused. Only the ID is recorded, never the layout's handle, names or content.
func (ls *layoutMgtService) publishLayoutEvent(ctx context.Context, name string, action audit.Action,
	id string, svcErr *tidcommon.ServiceError) {
	// A failed attempt keeps the ID the caller asked for, even one that matches no layout, as forensic
	// evidence of what was probed; the payload caps it and the sink escapes it.
	target := audit.Ref{Type: audit.TargetTypeLayout, ID: id}
	eventbus.TryPublish(ctx, ls.bus,
		eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// IsLayoutExist checks if a layout exists.
func (ls *layoutMgtService) IsLayoutExist(ctx context.Context, id string) (bool, *tidcommon.ServiceError) {
	if id == "" {
		return false, &ErrorInvalidLayoutID
	}

	exists, err := ls.layoutMgtStore.IsLayoutExist(ctx, id)
	if err != nil {
		ls.logger.Error(ctx, "Failed to check layout existence", log.String("id", id), log.Error(err))
		return false, &tidcommon.InternalServerError
	}

	return exists, nil
}

// SetDependencyRegistry injects the dependency registry. Called by servicemanager after the
// provider services are initialized to avoid a cyclic import.
func (ls *layoutMgtService) SetDependencyRegistry(r resourcedependency.Registry) {
	ls.dependencyRegistry = r
}

// GetLayoutUsages returns the resources that reference this layout.
func (ls *layoutMgtService) GetLayoutUsages(
	ctx context.Context, id string, limit, offset int,
) (*resourcedependency.DependenciesResponse, *tidcommon.ServiceError) {
	if id == "" {
		return nil, &ErrorInvalidLayoutID
	}

	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	exists, err := ls.layoutMgtStore.IsLayoutExist(ctx, id)
	if err != nil {
		ls.logger.Error(ctx, "Failed to check layout existence", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if !exists {
		return nil, &ErrorLayoutNotFound
	}

	if ls.dependencyRegistry == nil {
		ls.logger.Warn(ctx, "Dependency registry not set; returning unknown dependencies", log.String("id", id))
		return &resourcedependency.DependenciesResponse{
			TotalResults: nil,
			Count:        0,
			Summary:      nil,
			Usages:       []resourcedependency.ResourceDependency{},
		}, nil
	}

	result, err := ls.dependencyRegistry.GetDependencies(ctx, resourcedependency.ResourceTypeLayout, id)
	if err != nil {
		ls.logger.Error(ctx, "Failed to get layout usages", log.String("id", id), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return resourcedependency.PaginateUsages(result, limit, offset), nil
}

// validateProject checks that the project a layout names exists and manages design. It returns
// ErrorInvalidProject when the project does not exist, and the project service's error as it is when the
// project does not manage design.
//
// A deployment that serves no projects, such as a Data Plane, cannot check the project. It keeps the project
// ID as given so that imported configuration retains it.
func (ls *layoutMgtService) validateProject(ctx context.Context, projectID string) *tidcommon.ServiceError {
	// The column holds 36 characters, so a longer ID is refused on every deployment, checked or not.
	if utf8.RuneCountInString(projectID) > maxProjectIDLength {
		return &ErrorInvalidProject
	}
	if ls.projectChecker == nil {
		return nil
	}
	svcErr := ls.projectChecker.ValidateProjectType(ctx, projectID, security.ResourceTypeDesign)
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

// validateLayoutPreferences validates the layout JSON.
func (ls *layoutMgtService) validateLayoutPreferences(
	ctx context.Context, layout json.RawMessage) *tidcommon.ServiceError {
	if len(layout) == 0 {
		return &ErrorMissingLayout
	}

	var result map[string]interface{}
	if err := json.Unmarshal(layout, &result); err != nil {
		ls.logger.Debug(ctx, "Invalid layout JSON", log.Error(err))
		return &ErrorInvalidLayoutFormat
	}

	return nil
}

// checkWriteAccess refuses a caller who may not write a layout.
func (ls *layoutMgtService) checkWriteAccess(ctx context.Context, action security.Action) *tidcommon.ServiceError {
	allowed, svcErr := ls.authzService.IsActionAllowed(ctx, action,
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
			Key:          "error.layoutservice.invalid_limit_value_description",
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
// page of a filtered list links to the next page of the same list.
func buildPaginationLinks(limit, offset, totalCount int, extraQuery string) []Link {
	links := make([]Link, 0)

	// Previous link
	if offset > 0 {
		prevOffset := offset - limit
		if prevOffset < 0 {
			prevOffset = 0
		}
		links = append(links, Link{
			Href: fmt.Sprintf("/design/layouts?limit=%d&offset=%d%s", limit, prevOffset, extraQuery),
			Rel:  "previous",
		})
	}

	// Next link
	if offset+limit < totalCount {
		nextOffset := offset + limit
		links = append(links, Link{
			Href: fmt.Sprintf("/design/layouts?limit=%d&offset=%d%s", limit, nextOffset, extraQuery),
			Rel:  "next",
		})
	}

	return links
}
