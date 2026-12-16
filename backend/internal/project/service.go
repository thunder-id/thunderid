// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package project manages projects. A project groups identity configuration, and its resources carry the
// project ID. They may be placed in any organization unit.
package project

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/thunder-id/thunderid/internal/ou"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	// maxDisplayNameLength is the longest display name a project may have.
	maxDisplayNameLength = 100
	// maxDescriptionLength is the longest description a project may have.
	maxDescriptionLength = 255
)

// ProjectServiceInterface manages projects and resolves the organization units they include.
type ProjectServiceInterface interface {
	CreateProject(ctx context.Context, request ProjectRequest) (*Project, *tidcommon.ServiceError)
	GetProject(ctx context.Context, id string) (*Project, *tidcommon.ServiceError)
	GetProjectList(ctx context.Context, limit, offset int) (*ProjectListResponse, *tidcommon.ServiceError)
	UpdateProject(ctx context.Context, id string, request ProjectRequest) (*Project, *tidcommon.ServiceError)
	DeleteProject(ctx context.Context, id string) *tidcommon.ServiceError
	CheckProjectDeletion(ctx context.Context, id string) *tidcommon.ServiceError
	ValidateProjectOU(ctx context.Context, projectID, ouID string,
		resourceType security.ResourceType) *tidcommon.ServiceError
	ValidateProjectType(ctx context.Context, projectID string,
		resourceType security.ResourceType) *tidcommon.ServiceError
	ProjectExists(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
	ProjectNames(ctx context.Context) (map[string]string, *tidcommon.ServiceError)
	ImportProject(ctx context.Context, id, handle, displayName, description string, managedTypes []string,
		upsert bool) (bool, *tidcommon.ServiceError)
	PreviewImportProject(ctx context.Context, id, handle, displayName, description string, managedTypes []string,
		upsert bool) ([]string, bool, *tidcommon.ServiceError)
	AddResourceCheck(resourceType security.ResourceType, check ResourceCheck)
	AddResourceTypesCheck(check ResourceTypesCheck)
}

// ResourceCheck reports whether any resource of one type, such as a theme, still belongs to a project.
type ResourceCheck func(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError)

// ResourceTypesCheck reports whether any resource of the given types still belongs to a project. It covers
// several types in one call, for resources that are costly to reach, such as those on another plane.
type ResourceTypesCheck func(ctx context.Context, projectID string, resourceTypes []security.ResourceType) (bool,
	*tidcommon.ServiceError)

// projectEntityReader reports whether entities, such as applications or agents, are in a project.
type projectEntityReader interface {
	ProjectHasEntities(ctx context.Context, projectID string) (bool, error)
	GetEntityListCountByProject(ctx context.Context, category providers.EntityCategory, projectID string,
		ouIDs []string) (int, error)
}

// typedResourceCheck is a resource check with the resource type it covers.
type typedResourceCheck struct {
	resourceType security.ResourceType
	check        ResourceCheck
}

// entityCategories maps the resource types kept in the entity store to their entity category.
var entityCategories = map[security.ResourceType]providers.EntityCategory{
	security.ResourceTypeApplication: providers.EntityCategoryApp,
	security.ResourceTypeAgent:       providers.EntityCategoryAgent,
	security.ResourceTypeUser:        providers.EntityCategoryUser,
}

// managedTypeOrder lists the resource types a project can manage, in the order a project keeps them.
var managedTypeOrder = projectscope.ManagedTypes()

// projectService is the default implementation of ProjectServiceInterface.
type projectService struct {
	store         projectStoreInterface
	transactioner providers.Transactioner
	ouService     ou.OrganizationUnitServiceInterface
	entities      projectEntityReader
	// resourceChecks cover the resources kept outside the entity store, which the delete
	// transaction cannot see.
	resourceChecks []typedResourceCheck
	// typesChecks cover several types each. A delete runs them once, for the types the project manages.
	typesChecks []ResourceTypesCheck
	logger      *log.Logger
	bus         eventbus.EventBusInterface
	// managed says which projects a control plane deployed, which stay read only here. Nil where
	// nothing is deployed from one.
	managed managedresource.StoreInterface
	// projectsRequired is set on a deployment that requires projects, where every project manages every
	// resource type.
	projectsRequired bool
}

// newProjectService creates a project service.
func newProjectService(store projectStoreInterface, transactioner providers.Transactioner,
	ouService ou.OrganizationUnitServiceInterface, entities projectEntityReader,
	bus eventbus.EventBusInterface, projectsRequired bool) *projectService {
	return &projectService{
		store:            store,
		transactioner:    transactioner,
		ouService:        ouService,
		entities:         entities,
		bus:              bus,
		projectsRequired: projectsRequired,
		logger:           log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ProjectService")),
	}
}

// CreateProject creates a project. An empty ID in the request gets a generated one.
func (s *projectService) CreateProject(
	ctx context.Context, request ProjectRequest) (*Project, *tidcommon.ServiceError) {
	created, svcErr := s.createRequestedProject(ctx, request)
	return s.publishCreate(ctx, created, svcErr)
}

// createRequestedProject creates a project without publishing its audit event.
func (s *projectService) createRequestedProject(
	ctx context.Context, request ProjectRequest) (*Project, *tidcommon.ServiceError) {
	if request.ID != "" && !utils.IsValidUUID(request.ID) {
		return nil, &ErrorInvalidProjectID
	}
	if svcErr := validateDetails(request); svcErr != nil {
		return nil, svcErr
	}
	if request.ManagedTypes != nil {
		managedTypes, svcErr := s.resolveManagedTypes(request.ManagedTypes)
		if svcErr != nil {
			return nil, svcErr
		}
		request.ManagedTypes = managedTypes
	}
	return s.createProject(ctx, request)
}

// GetProject returns the project with the given ID.
func (s *projectService) GetProject(ctx context.Context, id string) (*Project, *tidcommon.ServiceError) {
	project, err := s.store.GetProject(ctx, id)
	if err != nil {
		return nil, s.mapStoreError(ctx, err, "Failed to get project")
	}
	project = s.withEffectiveTypes(project)
	return &project, nil
}

// ValidateProjectType checks that the project exists and manages the resource type. It returns
// ErrorProjectNotFound when the project does not exist, and projectscope.ErrorTypeNotManaged when it does not
// manage the type.
func (s *projectService) ValidateProjectType(ctx context.Context, projectID string,
	resourceType security.ResourceType) *tidcommon.ServiceError {
	project, err := s.store.GetProject(ctx, projectID)
	if err != nil {
		return s.mapStoreError(ctx, err, "Failed to get project")
	}
	if !s.projectsRequired && !slices.Contains(project.ManagedTypes, string(resourceType)) {
		return &projectscope.ErrorTypeNotManaged
	}
	return nil
}

// ValidateProjectOU checks that the project manages the resource type, as ValidateProjectType does, and that
// the resource's organization unit exists. A resource in a project may be placed in any organization unit: the
// system organization unit, one of the project's own, one at the organization level, or another project's. It
// returns ErrorOUNotInProject when the organization unit does not exist, and a server error when the system
// organization unit is not configured or does not exist.
func (s *projectService) ValidateProjectOU(ctx context.Context, projectID, ouID string,
	resourceType security.ResourceType) *tidcommon.ServiceError {
	if svcErr := s.ValidateProjectType(ctx, projectID, resourceType); svcErr != nil {
		return svcErr
	}
	systemOUID, svcErr := s.ouService.GetSystemOUID(ctx)
	if svcErr != nil {
		return svcErr
	}
	if ouID == systemOUID {
		return nil
	}
	if ouID == "" {
		return &ErrorOUNotInProject
	}
	if _, svcErr := s.ouService.GetOrganizationUnitProjectID(ctx, ouID); svcErr != nil {
		if svcErr.Code == ou.ErrorOrganizationUnitNotFound.Code {
			return &ErrorOUNotInProject
		}
		return svcErr
	}
	return nil
}

// ProjectNames maps each project's id to the name it is shown by: its display name, or its handle when
// it has none.
func (s *projectService) ProjectNames(ctx context.Context) (map[string]string, *tidcommon.ServiceError) {
	names := map[string]string{}
	for offset := 0; ; offset += serverconst.MaxPageSize {
		page, svcErr := s.GetProjectList(ctx, serverconst.MaxPageSize, offset)
		if svcErr != nil {
			return nil, svcErr
		}
		for _, found := range page.Projects {
			name := found.DisplayName
			if name == "" {
				name = found.Handle
			}
			names[found.ID] = name
		}
		if len(page.Projects) < serverconst.MaxPageSize {
			return names, nil
		}
	}
}

// GetProjectList returns a page of projects, oldest first.
func (s *projectService) GetProjectList(
	ctx context.Context, limit, offset int) (*ProjectListResponse, *tidcommon.ServiceError) {
	if limit < 1 || limit > serverconst.MaxPageSize {
		return nil, &ErrorInvalidLimit
	}
	if offset < 0 {
		return nil, &ErrorInvalidOffset
	}

	total, err := s.store.GetProjectListCount(ctx)
	if err != nil {
		s.logger.Error(ctx, "Failed to count projects", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	projects, err := s.store.GetProjectList(ctx, limit, offset)
	if err != nil {
		s.logger.Error(ctx, "Failed to list projects", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	for i := range projects {
		projects[i] = s.withEffectiveTypes(projects[i])
	}
	return &ProjectListResponse{
		TotalResults: total,
		StartIndex:   offset + 1,
		Count:        len(projects),
		Projects:     projects,
		Links:        utils.BuildPaginationLinks(projectsPath, limit, offset, total, ""),
	}, nil
}

// UpdateProject updates the display name and description of a project. The handle cannot change.
func (s *projectService) UpdateProject(
	ctx context.Context, id string, request ProjectRequest) (*Project, *tidcommon.ServiceError) {
	updated, svcErr := s.updateProject(ctx, id, request)
	s.publishProjectEvent(ctx, audit.EventProjectUpdate, audit.ActionUpdate, id, svcErr)
	return updated, svcErr
}

// updateProject updates a project without publishing its audit event.
func (s *projectService) updateProject(
	ctx context.Context, id string, request ProjectRequest) (*Project, *tidcommon.ServiceError) {
	if svcErr := validateDetails(request); svcErr != nil {
		return nil, svcErr
	}

	project, err := s.store.GetProject(ctx, id)
	if err != nil {
		return nil, s.mapStoreError(ctx, err, "Failed to get project")
	}
	if request.Handle != "" && request.Handle != project.Handle {
		return nil, &ErrorHandleChangeNotAllowed
	}
	if svcErr := s.refuseManaged(ctx, id); svcErr != nil {
		return nil, svcErr
	}

	project.DisplayName = request.DisplayName
	project.Description = request.Description
	if request.ManagedTypes != nil {
		managedTypes, svcErr := s.resolveManagedTypes(request.ManagedTypes)
		if svcErr != nil {
			return nil, svcErr
		}
		if svcErr := s.checkRemovedTypes(ctx, id, s.effectiveTypes(project.ManagedTypes),
			managedTypes); svcErr != nil {
			return nil, svcErr
		}
		project.ManagedTypes = managedTypes
	}
	if err := s.store.UpdateProject(ctx, project); err != nil {
		s.logger.Error(ctx, "Failed to update project", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	project = s.withEffectiveTypes(project)
	return &project, nil
}

// DeleteProject deletes a project. It is refused while an application or agent is still in the project,
// or while a registered resource check finds resources of any type in it, such as those a control plane's
// default gateway holds. The application and agent check and the delete run in one transaction in the
// entity database. The resource checks run before that transaction: their resources are in other
// databases, which it cannot cover, so a resource created between a check and the delete keeps the ID of
// the deleted project. Deleting a project that does not exist succeeds.
func (s *projectService) DeleteProject(ctx context.Context, id string) *tidcommon.ServiceError {
	svcErr := s.deleteProject(ctx, id)
	// A delete that found nothing to remove succeeds without an event, so no caller can record a
	// deletion of an ID it made up.
	if svcErr == errProjectNotFoundNoop {
		return nil
	}
	s.publishProjectEvent(ctx, audit.EventProjectDelete, audit.ActionDelete, id, svcErr)
	return svcErr
}

// CheckProjectDeletion reports, without deleting anything, whether DeleteProject would delete the
// project: it returns nil when it would, and the error DeleteProject would return when it would not.
// A project that does not exist is ErrorProjectNotFound.
func (s *projectService) CheckProjectDeletion(ctx context.Context, id string) *tidcommon.ServiceError {
	project, svcErr := s.GetProject(ctx, id)
	if svcErr != nil {
		return svcErr
	}
	if svcErr := s.checkDeletable(ctx, id, project.ManagedTypes); svcErr != nil {
		return svcErr
	}
	return s.checkEntities(ctx, id)
}

// deleteProject deletes a project without publishing its audit event.
func (s *projectService) deleteProject(ctx context.Context, id string) *tidcommon.ServiceError {
	// A resource check can call another plane, which can fail, so a project that does not exist is not
	// checked: its delete succeeds as it would without the checks. The project's managed types say which
	// types the checks that cover several types read.
	var managedTypes []string
	if len(s.resourceChecks) > 0 || len(s.typesChecks) > 0 {
		project, err := s.store.GetProject(ctx, id)
		if err != nil {
			if errors.Is(err, errProjectNotFound) {
				return errProjectNotFoundNoop
			}
			s.logger.Error(ctx, "Failed to read the project to delete", log.String("projectID", id),
				log.Error(err))
			return &tidcommon.InternalServerError
		}
		managedTypes = s.withEffectiveTypes(project).ManagedTypes
	}
	if svcErr := s.checkDeletable(ctx, id, managedTypes); svcErr != nil {
		return svcErr
	}

	var capturedSvcErr *tidcommon.ServiceError
	err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if svcErr := s.checkEntities(txCtx, id); svcErr != nil {
			capturedSvcErr = svcErr
			return errors.New("project cannot be deleted")
		}
		err := s.store.DeleteProject(txCtx, id)
		if errors.Is(err, errProjectNotFound) {
			capturedSvcErr = errProjectNotFoundNoop
		}
		return err
	})
	if capturedSvcErr != nil {
		return capturedSvcErr
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to delete project", log.Error(err))
		return &tidcommon.InternalServerError
	}
	return nil
}

// checkDeletable refuses deleting a project a control plane deployed, or one a registered resource
// check finds resources in. The checks that cover several types read the types the project manages, since a
// project holds resources of no other type. The application and agent check is left to the caller. A check
// that fails returns its own error, which it has logged where it is the server's.
func (s *projectService) checkDeletable(ctx context.Context, id string,
	managedTypes []string) *tidcommon.ServiceError {
	if svcErr := s.refuseManaged(ctx, id); svcErr != nil {
		return svcErr
	}
	for _, entry := range s.resourceChecks {
		hasResources, svcErr := entry.check(ctx, id)
		if svcErr != nil {
			return svcErr
		}
		if hasResources {
			return &ErrorProjectNotEmpty
		}
	}
	hasResources, svcErr := s.runTypesChecks(ctx, id, resourceTypesOf(managedTypes))
	if svcErr != nil {
		return svcErr
	}
	if hasResources {
		return &ErrorProjectNotEmpty
	}
	return nil
}

// runTypesChecks runs the checks that cover several types for the given types.
func (s *projectService) runTypesChecks(ctx context.Context, id string,
	resourceTypes []security.ResourceType) (bool, *tidcommon.ServiceError) {
	if len(resourceTypes) == 0 {
		return false, nil
	}
	for _, check := range s.typesChecks {
		hasResources, svcErr := check(ctx, id, resourceTypes)
		if svcErr != nil || hasResources {
			return hasResources, svcErr
		}
	}
	return false, nil
}

// resourceTypesOf returns the resource types the given managed type names name.
func resourceTypesOf(managedTypes []string) []security.ResourceType {
	resourceTypes := make([]security.ResourceType, 0, len(managedTypes))
	for _, managedType := range managedTypes {
		resourceTypes = append(resourceTypes, security.ResourceType(managedType))
	}
	return resourceTypes
}

// checkEntities refuses deleting a project an application or agent is still in.
func (s *projectService) checkEntities(ctx context.Context, id string) *tidcommon.ServiceError {
	hasEntities, err := s.entities.ProjectHasEntities(ctx, id)
	if err != nil {
		s.logger.Error(ctx, "Failed to check the entities of a project", log.String("projectID", id),
			log.Error(err))
		return &tidcommon.InternalServerError
	}
	if hasEntities {
		return &ErrorProjectNotEmpty
	}
	return nil
}

// AddResourceCheck adds a check that refuses to delete a project while resources of one type still
// belong to it, or to stop managing that type. Checks are added while the server starts, before it
// serves requests.
func (s *projectService) AddResourceCheck(resourceType security.ResourceType, check ResourceCheck) {
	s.resourceChecks = append(s.resourceChecks, typedResourceCheck{resourceType: resourceType, check: check})
}

// AddResourceTypesCheck adds a check that covers several types: it refuses to delete a project while
// resources of a type the project manages still belong to it, or to stop managing a type it finds resources
// of. Checks are added while the server starts, before it serves requests.
func (s *projectService) AddResourceTypesCheck(check ResourceTypesCheck) {
	s.typesChecks = append(s.typesChecks, check)
}

// checkRemovedTypes refuses to stop managing a resource type while the project still has resources of
// it, since the project would no longer show them. Like the resource checks before a delete, it runs outside
// a transaction: the resources are in other databases. A resource of a removed type created between the
// check and the update keeps the project, until the type is managed again.
func (s *projectService) checkRemovedTypes(ctx context.Context, id string,
	current, requested []string) *tidcommon.ServiceError {
	for _, managed := range current {
		if slices.Contains(requested, managed) {
			continue
		}
		hasResources, svcErr := s.projectHasResourcesOfType(ctx, id, security.ResourceType(managed))
		if svcErr != nil {
			return svcErr
		}
		if hasResources {
			return ErrorManagedTypeNotEmpty.WithParams(map[string]string{"type": managed})
		}
	}
	return nil
}

// projectHasResourcesOfType reports whether any resource of the given type belongs to the project.
func (s *projectService) projectHasResourcesOfType(ctx context.Context, id string,
	resourceType security.ResourceType) (bool, *tidcommon.ServiceError) {
	if category, ok := entityCategories[resourceType]; ok {
		count, err := s.entities.GetEntityListCountByProject(ctx, category, id, nil)
		if err != nil {
			s.logger.Error(ctx, "Failed to count the entities of a project", log.String("projectID", id),
				log.Error(err))
			return false, &tidcommon.InternalServerError
		}
		if count > 0 {
			return true, nil
		}
	}
	for _, entry := range s.resourceChecks {
		if entry.resourceType != resourceType {
			continue
		}
		hasResources, svcErr := entry.check(ctx, id)
		if svcErr != nil {
			return false, svcErr
		}
		if hasResources {
			return true, nil
		}
	}
	return s.runTypesChecks(ctx, id, []security.ResourceType{resourceType})
}

// ProjectExists reports whether a project with the given ID exists.
func (s *projectService) ProjectExists(ctx context.Context, id string) (bool, *tidcommon.ServiceError) {
	_, err := s.store.GetProject(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, errProjectNotFound) {
		return false, nil
	}
	s.logger.Error(ctx, "Failed to get project", log.Error(err))
	return false, &tidcommon.InternalServerError
}

// ImportProject brings in a declared project with the ID another system gave it. A project that does
// not exist is created. With upsert, an existing project gets the declared display name, description
// and, when they are declared, managed types; its handle cannot change. It reports whether it created
// the project, or tried to, rather than updating an existing one.
func (s *projectService) ImportProject(ctx context.Context, id, handle, displayName,
	description string, managedTypes []string, upsert bool) (bool, *tidcommon.ServiceError) {
	created, updating, svcErr := s.importProject(ctx, id, handle, displayName, description, managedTypes, upsert)
	// An import is recorded as a create unless it updated, or tried to update, a project that exists.
	if updating {
		s.publishProjectEvent(ctx, audit.EventProjectUpdate, audit.ActionUpdate, id, svcErr)
		return created, svcErr
	}
	var projectID string
	if svcErr == nil {
		projectID = id
	}
	s.publishProjectEvent(ctx, audit.EventProjectCreate, audit.ActionCreate, projectID, svcErr)
	return created, svcErr
}

// importProject imports a project without publishing its audit event. It also reports whether it
// went on to update a project that exists.
func (s *projectService) importProject(ctx context.Context, id, handle, displayName,
	description string, managedTypes []string, upsert bool) (bool, bool, *tidcommon.ServiceError) {
	if !utils.IsValidUUID(id) {
		return false, false, &ErrorInvalidProjectID
	}
	request := ProjectRequest{ID: id, Handle: handle, DisplayName: displayName, Description: description}
	if svcErr := validateDetails(request); svcErr != nil {
		return false, false, svcErr
	}
	if managedTypes != nil {
		resolved, svcErr := s.resolveManagedTypes(managedTypes)
		if svcErr != nil {
			return false, false, svcErr
		}
		request.ManagedTypes = resolved
	}

	_, err := s.store.GetProject(ctx, id)
	if err == nil {
		if !upsert {
			return false, false, &ErrorProjectIDConflict
		}
		_, svcErr := s.updateProject(ctx, id, request)
		return false, true, svcErr
	}
	if !errors.Is(err, errProjectNotFound) {
		s.logger.Error(ctx, "Failed to get project", log.Error(err))
		return false, false, &tidcommon.InternalServerError
	}

	_, svcErr := s.createProject(ctx, request)
	return true, false, svcErr
}

// PreviewImportProject checks a declared project as ImportProject would, without storing it. It returns the
// types the project would manage and whether the import would create it. An import dry run uses it to check
// the resources the same import places in the project.
func (s *projectService) PreviewImportProject(ctx context.Context, id, handle, displayName,
	description string, managedTypes []string, upsert bool) ([]string, bool, *tidcommon.ServiceError) {
	if !utils.IsValidUUID(id) {
		return nil, false, &ErrorInvalidProjectID
	}
	request := ProjectRequest{ID: id, Handle: handle, DisplayName: displayName, Description: description}
	if svcErr := validateDetails(request); svcErr != nil {
		return nil, false, svcErr
	}
	if managedTypes != nil {
		resolved, svcErr := s.resolveManagedTypes(managedTypes)
		if svcErr != nil {
			return nil, false, svcErr
		}
		managedTypes = resolved
	}

	existing, err := s.store.GetProject(ctx, id)
	if errors.Is(err, errProjectNotFound) {
		if !utils.IsValidHandle(handle) {
			return nil, false, &ErrorInvalidHandle
		}
		return s.effectiveTypes(s.managedTypesOrDefault(managedTypes)), true, nil
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to get project", log.Error(err))
		return nil, false, &tidcommon.InternalServerError
	}
	if !upsert {
		return nil, false, &ErrorProjectIDConflict
	}
	if handle != "" && handle != existing.Handle {
		return nil, false, &ErrorHandleChangeNotAllowed
	}
	if svcErr := s.refuseManaged(ctx, id); svcErr != nil {
		return nil, false, svcErr
	}
	if managedTypes == nil {
		return s.effectiveTypes(existing.ManagedTypes), false, nil
	}
	if svcErr := s.checkRemovedTypes(ctx, id, s.effectiveTypes(existing.ManagedTypes),
		managedTypes); svcErr != nil {
		return nil, false, svcErr
	}
	return s.effectiveTypes(managedTypes), false, nil
}

// createProject validates the handle, checks that the project ID and handle are free, and stores the
// project in one transaction. An empty ID gets a generated one.
func (s *projectService) createProject(
	ctx context.Context, request ProjectRequest) (*Project, *tidcommon.ServiceError) {
	if !utils.IsValidHandle(request.Handle) {
		return nil, &ErrorInvalidHandle
	}

	var created *Project
	var capturedSvcErr *tidcommon.ServiceError

	err := s.transactioner.Transact(ctx, func(txCtx context.Context) error {
		projectID := request.ID
		if projectID != "" {
			_, err := s.store.GetProject(txCtx, projectID)
			if err == nil {
				capturedSvcErr = &ErrorProjectIDConflict
				return errors.New("project ID conflict")
			}
			if !errors.Is(err, errProjectNotFound) {
				return err
			}
		} else {
			id, err := utils.GenerateUUIDv7()
			if err != nil {
				return err
			}
			projectID = id
		}

		_, err := s.store.GetProjectByHandle(txCtx, request.Handle)
		if err == nil {
			capturedSvcErr = &ErrorHandleConflict
			return errors.New("project handle conflict")
		}
		if !errors.Is(err, errProjectNotFound) {
			return err
		}

		// Microseconds are the finest precision every supported database keeps, so the time returned
		// here is the time a later read returns.
		project := Project{
			ID:          projectID,
			Handle:      request.Handle,
			DisplayName: request.DisplayName,
			Description: request.Description,
			// A project created without managed types manages none, or every type where projects are required.
			ManagedTypes: s.managedTypesOrDefault(request.ManagedTypes),
			CreatedAt:    time.Now().UTC().Truncate(time.Microsecond),
		}
		// A concurrent create can take the ID or handle after the checks above; the unique indexes
		// still refuse it.
		if err := s.store.CreateProject(txCtx, project); err != nil {
			switch {
			case errors.Is(err, errProjectIDConflict):
				capturedSvcErr = &ErrorProjectIDConflict
			case errors.Is(err, errProjectHandleConflict):
				capturedSvcErr = &ErrorHandleConflict
			}
			return err
		}
		created = &project
		return nil
	})

	if capturedSvcErr != nil {
		return nil, capturedSvcErr
	}
	if err != nil {
		s.logger.Error(ctx, "Failed to create project", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	s.logger.Debug(ctx, "Created project", log.String("projectID", created.ID))
	reported := s.withEffectiveTypes(*created)
	return &reported, nil
}

// publishCreate publishes the audit event of an attempt to create a project and returns its result.
func (s *projectService) publishCreate(ctx context.Context, created *Project,
	svcErr *tidcommon.ServiceError) (*Project, *tidcommon.ServiceError) {
	var projectID string
	if svcErr == nil {
		projectID = created.ID
	}
	s.publishProjectEvent(ctx, audit.EventProjectCreate, audit.ActionCreate, projectID, svcErr)
	return created, svcErr
}

// publishProjectEvent publishes the audit event of an attempt on the project with projectID, after the
// change committed or was refused. The project service has no access check of its own, so nothing it
// records is denied.
func (s *projectService) publishProjectEvent(ctx context.Context, name string, action audit.Action,
	projectID string, svcErr *tidcommon.ServiceError) {
	// A failed attempt keeps the ID the caller asked for, even one that matches no project, as forensic
	// evidence of what was probed; the payload caps it and the sink escapes it.
	target := audit.Ref{Type: audit.TargetTypeProject, ID: projectID}
	eventbus.TryPublish(ctx, s.bus,
		eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// mapStoreError maps a store error to the project service error, logging a server failure.
func (s *projectService) mapStoreError(ctx context.Context, err error, message string) *tidcommon.ServiceError {
	if errors.Is(err, errProjectNotFound) {
		return &ErrorProjectNotFound
	}
	s.logger.Error(ctx, message, log.Error(err))
	return &tidcommon.InternalServerError
}

// resolveManagedTypes returns the types a project stores for the requested ones, refusing a type a project
// cannot manage. Each type is kept once, in managedTypeOrder. A deployment that requires projects stores them
// too, though it reports every type, so a project keeps them if projects become optional.
func (s *projectService) resolveManagedTypes(types []string) ([]string, *tidcommon.ServiceError) {
	for _, requestedType := range types {
		if !slices.Contains(managedTypeOrder, security.ResourceType(requestedType)) {
			return nil, &ErrorInvalidManagedTypes
		}
	}
	resolved := []string{}
	for _, known := range managedTypeOrder {
		if slices.Contains(types, string(known)) {
			resolved = append(resolved, string(known))
		}
	}
	return resolved, nil
}

// managedTypesOrDefault returns the given types, or when none are given, the types a new project manages:
// none, or every type on a deployment that requires projects.
func (s *projectService) managedTypesOrDefault(types []string) []string {
	if types != nil {
		return types
	}
	if s.projectsRequired {
		return allManagedTypes()
	}
	return []string{}
}

// withEffectiveTypes returns the project with the types it manages. On a deployment that requires projects,
// that is every type, whatever the project stored: it may have been created while projects were optional.
func (s *projectService) withEffectiveTypes(project Project) Project {
	project.ManagedTypes = s.effectiveTypes(project.ManagedTypes)
	return project
}

// effectiveTypes returns the types a project that stores the given ones manages: every type on a deployment
// that requires projects, otherwise the stored ones.
func (s *projectService) effectiveTypes(stored []string) []string {
	if s.projectsRequired {
		return allManagedTypes()
	}
	return stored
}

// validateDetails validates the display name and description of a project request.
func validateDetails(request ProjectRequest) *tidcommon.ServiceError {
	if strings.TrimSpace(request.DisplayName) == "" ||
		utf8.RuneCountInString(request.DisplayName) > maxDisplayNameLength {
		return &ErrorInvalidDisplayName
	}
	if utf8.RuneCountInString(request.Description) > maxDescriptionLength {
		return &ErrorInvalidDescription
	}
	return nil
}

// refuseManaged refuses a change to a project a control plane deployed, unless the change is the managed
// import's: only a deploy from the control plane changes or removes it.
func (s *projectService) refuseManaged(ctx context.Context, id string) *tidcommon.ServiceError {
	managed, err := managedresource.IsReadOnly(ctx, s.managed, id, managedresource.TypeProject)
	if err != nil {
		s.logger.Error(ctx, "Failed to read whether a control plane deployed the project",
			log.String("projectID", id), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if managed {
		return &ErrorManagedProject
	}
	return nil
}

// allManagedTypes returns every resource type a project can manage, in the order a project keeps them.
func allManagedTypes() []string {
	types := make([]string, 0, len(managedTypeOrder))
	for _, resourceType := range managedTypeOrder {
		types = append(types, string(resourceType))
	}
	return types
}
