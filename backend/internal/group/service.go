// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package group provides group management functionality.
package group

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	agentcommon "github.com/thunder-id/thunderid/internal/agent/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/sharing"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/filter"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/utils"
)

const loggerComponentName = "GroupMgtService"

// RoleAssignmentResolver reports whether a group is assigned roles. Implemented by the role
// assignment service and injected after role initialization to avoid a circular import.
type RoleAssignmentResolver interface {
	HasGroupRoleAssignments(ctx context.Context, groupID string) (bool, *tidcommon.ServiceError)
}

// GroupServiceInterface defines the interface for the group service.
type GroupServiceInterface interface {
	GetGroupList(ctx context.Context, limit, offset int, filters map[string]interface{},
		includeDisplay bool) (*GroupListResponse, *tidcommon.ServiceError)
	// GetOrganizationGroupList is the organization-view listing. It lists the same groups as GetGroupList,
	// except that a caller who can list every group sees only the groups outside projects on a deployment that
	// serves projects, unless includeAll is set.
	GetOrganizationGroupList(ctx context.Context, limit, offset int, filters map[string]interface{},
		includeDisplay, includeAll bool) (*GroupListResponse, *tidcommon.ServiceError)
	GetGroupListByProject(ctx context.Context, projectID string, limit, offset int,
		filters map[string]interface{}, includeDisplay bool) (*GroupListResponse, *tidcommon.ServiceError)
	// ProjectHasGroups reports whether any group, runtime or declared, belongs to the project.
	ProjectHasGroups(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError)
	GetGroupsByPath(ctx context.Context, handlePath string, limit, offset int, includeDisplay bool) (
		*GroupListResponse, *tidcommon.ServiceError)
	CreateGroup(ctx context.Context, request CreateGroupRequest) (*Group, *tidcommon.ServiceError)
	CreateGroupByPath(ctx context.Context, handlePath string, request CreateGroupByPathRequest) (
		*Group, *tidcommon.ServiceError)
	GetGroup(ctx context.Context, groupID string, includeDisplay bool) (*Group, *tidcommon.ServiceError)
	UpdateGroup(ctx context.Context, groupID string, request UpdateGroupRequest) (
		*Group, *tidcommon.ServiceError)
	DeleteGroup(ctx context.Context, groupID string) *tidcommon.ServiceError
	// ValidateDeleteGroup runs the checks DeleteGroup runs before it changes anything.
	ValidateDeleteGroup(ctx context.Context, groupID string) *tidcommon.ServiceError
	GetGroupMembers(ctx context.Context, groupID string, limit, offset int, includeDisplay bool) (
		*MemberListResponse, *tidcommon.ServiceError)
	// GetDirectGroupMember returns the group's direct member with the given ID, or nil when there is none.
	GetDirectGroupMember(ctx context.Context, groupID, memberID string) (*Member, *tidcommon.ServiceError)
	ValidateGroupIDs(ctx context.Context, groupIDs []string) *tidcommon.ServiceError
	// IsGroupDeclarative reports whether the group is defined in a declarative (YAML) file.
	IsGroupDeclarative(ctx context.Context, id string) (bool, *tidcommon.ServiceError)
	// GetTransitiveAncestorGroups returns the IDs of every group containing the given group,
	// directly or through nesting, excluding the group itself. It performs no authorization check
	// of its own: the authorization layer calls it, so gating it would be circular.
	GetTransitiveAncestorGroups(ctx context.Context, groupID string) ([]string, *tidcommon.ServiceError)
	// GetTransitiveMemberEntities returns the distinct IDs of the non-group members reachable from the
	// group, directly or through nesting. Nesting too deep to expand is refused rather than truncated.
	GetTransitiveMemberEntities(ctx context.Context, groupID string) ([]string, *tidcommon.ServiceError)
	GetGroupsByIDs(ctx context.Context, groupIDs []string) (map[string]*Group, *tidcommon.ServiceError)
	// GetGroupsByNames returns the groups an organization unit owns that match each name, keyed by name.
	// A name is not guaranteed unique: the caller decides how to handle more than one match for a name.
	GetGroupsByNames(
		ctx context.Context, names []string, ouID string) (map[string][]*Group, *tidcommon.ServiceError)
	AddGroupMembers(ctx context.Context, groupID string, members []Member) (*Group, *tidcommon.ServiceError)
	RemoveGroupMembers(ctx context.Context, groupID string, members []Member) (*Group, *tidcommon.ServiceError)
	// ValidateRemoveGroupMembers runs the checks RemoveGroupMembers runs before it changes anything.
	ValidateRemoveGroupMembers(ctx context.Context, groupID string, members []Member) *tidcommon.ServiceError
	AddMemberToExistingGroups(ctx context.Context, member Member, groupIDs []string) *tidcommon.ServiceError
	// GetMemberGroupIDs returns the IDs of the groups the member directly belongs to. It performs no
	// authorization check of its own.
	GetMemberGroupIDs(ctx context.Context, member Member) ([]string, *tidcommon.ServiceError)
	// IsDeclarativeOnly reports whether groups are kept only in declarative files, which hold no
	// writable memberships.
	IsDeclarativeOnly() bool
	AddMembersToGroups(ctx context.Context, members []Member,
		groupIDs []string) *tidcommon.ServiceError
	GetResourceDependencies(
		ctx context.Context, resourceType, id string) ([]resourcedependency.ResourceDependency, error)
	CascadeDeleteDependencies(ctx context.Context, resourceType, id string) (int, error)
	SetDependencyRegistry(r resourcedependency.Registry)
	SetRoleAssignmentResolver(r RoleAssignmentResolver)
}

// projectOUValidator checks that the organization unit of a resource scoped to a project belongs to it.
type projectOUValidator interface {
	ValidateProjectOU(ctx context.Context, projectID, ouID string,
		resourceType security.ResourceType) *tidcommon.ServiceError
}

// groupService is the default implementation of the GroupServiceInterface.
type groupService struct {
	groupStore         groupStoreInterface
	ouService          oupkg.OrganizationUnitServiceInterface
	entityService      entity.EntityServiceInterface
	entityTypeService  entitytype.EntityTypeServiceInterface
	transactioner      providers.Transactioner
	authzService       sysauthz.SystemAuthorizationServiceInterface
	dependencyRegistry resourcedependency.Registry
	sharingService     sharing.SharingServiceInterface
	roleAssignments    RoleAssignmentResolver
	bus                eventbus.EventBusInterface
	// systemFlows is nil where system flows are off.
	systemFlows systemFlowProvider
	// projectValidator is nil on a deployment that serves no projects.
	projectValidator projectOUValidator
	// managed says which groups and members a control plane deployed, which stay read only here. Nil
	// where nothing is deployed from one.
	managed managedresource.StoreInterface
	logger  *log.Logger
}

// newGroupServiceWithStore creates a new instance of GroupService with an externally provided store.
func newGroupServiceWithStore(
	store groupStoreInterface,
	ouService oupkg.OrganizationUnitServiceInterface,
	entityService entity.EntityServiceInterface,
	entityTypeService entitytype.EntityTypeServiceInterface,
	authzService sysauthz.SystemAuthorizationServiceInterface,
	transactioner providers.Transactioner,
	sharingService sharing.SharingServiceInterface,
	bus eventbus.EventBusInterface,
	projectValidator projectOUValidator,
) *groupService {
	return &groupService{
		groupStore:        store,
		ouService:         ouService,
		entityService:     entityService,
		entityTypeService: entityTypeService,
		authzService:      authzService,
		transactioner:     transactioner,
		sharingService:    sharingService,
		bus:               bus,
		projectValidator:  projectValidator,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)),
	}
}

// GetGroupList retrieves a list of groups. limit should be a positive integer & offset should be non-negative
// integer. An organization unit filter lists the groups that unit owns.
func (gs *groupService) GetGroupList(ctx context.Context, limit, offset int, filters map[string]interface{},
	includeDisplay bool) (*GroupListResponse, *tidcommon.ServiceError) {
	return gs.getGroupList(ctx, limit, offset, filters, includeDisplay, false, "")
}

// GetOrganizationGroupList retrieves the organization-view list of groups. On a deployment that serves
// projects, a caller who can list every group sees only the groups outside projects unless includeAll is set.
func (gs *groupService) GetOrganizationGroupList(ctx context.Context, limit, offset int,
	filters map[string]interface{}, includeDisplay, includeAll bool) (*GroupListResponse, *tidcommon.ServiceError) {
	return gs.getGroupList(ctx, limit, offset, filters, includeDisplay,
		!includeAll && gs.projectValidator != nil, utils.IncludeAllQueryParam(includeAll))
}

// getGroupList lists groups for GetGroupList and GetOrganizationGroupList. excludeProjects leaves out the
// groups of projects when the caller can list every group, and linkQuery is appended to the pagination links.
func (gs *groupService) getGroupList(ctx context.Context, limit, offset int, filters map[string]interface{},
	includeDisplay, excludeProjects bool, linkQuery string) (*GroupListResponse, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	ouID, rest, err := filter.SplitOUIDFilter(filters)
	if err != nil || len(rest) > 0 {
		return nil, &ErrorInvalidFilter
	}
	listQuery := utils.FilterQueryParam(filters) + utils.DisplayQueryParam(includeDisplay) + linkQuery

	accessibleOUs, svcErr := gs.getAccessibleOUs(ctx, security.ActionListGroups)
	if svcErr != nil {
		return nil, svcErr
	}

	if ouID != "" {
		// An organization unit the caller cannot list groups from has none to show.
		if !accessibleOUs.AllAllowed && !slices.Contains(accessibleOUs.IDs, ouID) {
			return gs.listGroupsByOUIDs(ctx, nil, limit, offset, includeDisplay, listQuery)
		}
		return gs.listGroupsByOUIDs(ctx, []string{ouID}, limit, offset, includeDisplay, listQuery)
	}

	if accessibleOUs.AllAllowed {
		return gs.listAllGroups(ctx, limit, offset, includeDisplay, excludeProjects, listQuery)
	}

	return gs.listGroupsByOUIDs(ctx, accessibleOUs.IDs, limit, offset, includeDisplay, listQuery)
}

// GetGroupListByProject returns a paginated list of the groups of a project, narrowed to those an
// organization unit owns when the filter names one. A project that does not exist has none. A caller
// limited to some organization units lists only the project's groups in those units.
func (gs *groupService) GetGroupListByProject(ctx context.Context, projectID string, limit, offset int,
	filters map[string]interface{}, includeDisplay bool) (*GroupListResponse, *tidcommon.ServiceError) {
	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	ouID, rest, err := filter.SplitOUIDFilter(filters)
	if err != nil || len(rest) > 0 {
		return nil, &ErrorInvalidFilter
	}
	listQuery := "&" + projectIDQueryParam + "=" + url.QueryEscape(projectID) +
		utils.FilterQueryParam(filters) + utils.DisplayQueryParam(includeDisplay)
	empty := &GroupListResponse{Groups: []GroupBasic{}, StartIndex: offset + 1, Links: []utils.Link{}}
	if projectID == "" {
		return empty, nil
	}

	accessibleOUs, svcErr := gs.getAccessibleOUs(ctx, security.ActionListGroups)
	if svcErr != nil {
		return nil, svcErr
	}
	var ouIDs []string
	switch {
	case ouID != "" && !accessibleOUs.AllAllowed && !slices.Contains(accessibleOUs.IDs, ouID):
		return empty, nil
	case ouID != "":
		ouIDs = []string{ouID}
	case !accessibleOUs.AllAllowed:
		if len(accessibleOUs.IDs) == 0 {
			return empty, nil
		}
		ouIDs = append([]string{}, accessibleOUs.IDs...)
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	totalCount, err := gs.groupStore.GetGroupListCountByProject(ctx, projectID, ouIDs)
	if err != nil {
		logger.Error(ctx, "Failed to count project groups", log.String("projectID", projectID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	groups, err := gs.groupStore.GetGroupListByProject(ctx, projectID, ouIDs, limit, offset)
	if err != nil {
		logger.Error(ctx, "Failed to list project groups", log.String("projectID", projectID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	groupBasics := make([]GroupBasic, 0, len(groups))
	for _, groupDAO := range groups {
		groupBasics = append(groupBasics, buildGroupBasic(groupDAO))
	}
	if includeDisplay {
		gs.populateGroupOUHandles(ctx, groupBasics, logger)
	}

	return &GroupListResponse{
		TotalResults: totalCount,
		Groups:       groupBasics,
		StartIndex:   offset + 1,
		Count:        len(groupBasics),
		Links:        utils.BuildPaginationLinks("/groups", limit, offset, totalCount, listQuery),
	}, nil
}

// ProjectHasGroups reports whether any group, runtime or declared, belongs to the project. A project with more
// groups than the composite store can count has groups.
func (gs *groupService) ProjectHasGroups(ctx context.Context, projectID string) (bool, *tidcommon.ServiceError) {
	count, err := gs.groupStore.GetGroupListCountByProject(ctx, projectID, nil)
	if errors.Is(err, errResultLimitExceededInCompositeMode) {
		return true, nil
	}
	if err != nil {
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)).Error(ctx,
			"Failed to count the groups of a project", log.String("projectID", projectID), log.Error(err))
		return false, &tidcommon.InternalServerError
	}
	return count > 0, nil
}

// listAllGroups lists every group, or only the groups outside projects when excludeProjects is set.
func (gs *groupService) listAllGroups(ctx context.Context, limit, offset int, includeDisplay, excludeProjects bool,
	listQuery string) (*GroupListResponse, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	countGroups, listGroups := gs.groupStore.GetGroupListCount, gs.groupStore.GetGroupList
	if excludeProjects {
		countGroups = gs.groupStore.GetGroupListCountOutsideProjects
		listGroups = gs.groupStore.GetGroupListOutsideProjects
	}
	totalCount, err := countGroups(ctx)
	if err != nil {
		logger.Error(ctx, "Failed to get group count", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	groups, err := listGroups(ctx, limit, offset)
	if err != nil {
		logger.Error(ctx, "Failed to list groups", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	groupBasics := make([]GroupBasic, 0, len(groups))
	for _, groupDAO := range groups {
		groupBasics = append(groupBasics, buildGroupBasic(groupDAO))
	}
	gs.markManagedReadOnly(ctx, groupBasics, logger)

	if includeDisplay {
		gs.populateGroupOUHandles(ctx, groupBasics, logger)
	}

	response := &GroupListResponse{
		TotalResults: totalCount,
		Groups:       groupBasics,
		StartIndex:   offset + 1,
		Count:        len(groupBasics),
		Links:        utils.BuildPaginationLinks("/groups", limit, offset, totalCount, listQuery),
	}

	return response, nil
}

func (gs *groupService) listGroupsByOUIDs(ctx context.Context, ouIDs []string, limit, offset int,
	includeDisplay bool, listQuery string) (*GroupListResponse, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if len(ouIDs) == 0 {
		return &GroupListResponse{
			TotalResults: 0,
			Groups:       []GroupBasic{},
			StartIndex:   offset + 1,
			Count:        0,
			Links:        []utils.Link{},
		}, nil
	}

	totalCount, err := gs.groupStore.GetGroupListCountByOUIDs(ctx, ouIDs)
	if err != nil {
		logger.Error(ctx, "Failed to get group count by OU IDs", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	if totalCount == 0 {
		return &GroupListResponse{
			TotalResults: 0,
			Groups:       []GroupBasic{},
			StartIndex:   offset + 1,
			Count:        0,
			Links:        []utils.Link{},
		}, nil
	}

	groups, err := gs.groupStore.GetGroupListByOUIDs(ctx, ouIDs, limit, offset)
	if err != nil {
		logger.Error(ctx, "Failed to list groups by OU IDs", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	groupBasics := make([]GroupBasic, 0, len(groups))
	for _, groupDAO := range groups {
		groupBasics = append(groupBasics, buildGroupBasic(groupDAO))
	}
	gs.markManagedReadOnly(ctx, groupBasics, logger)

	if includeDisplay {
		gs.populateGroupOUHandles(ctx, groupBasics, logger)
	}

	response := &GroupListResponse{
		TotalResults: totalCount,
		Groups:       groupBasics,
		StartIndex:   offset + 1,
		Count:        len(groupBasics),
		Links:        utils.BuildPaginationLinks("/groups", limit, offset, totalCount, listQuery),
	}

	return response, nil
}

// GetGroupsByPath retrieves a list of groups by hierarchical handle path.
func (gs *groupService) GetGroupsByPath(
	ctx context.Context, handlePath string, limit, offset int, includeDisplay bool,
) (*GroupListResponse, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Getting groups by path", log.String("path", handlePath))

	serviceError := gs.validateAndProcessHandlePath(handlePath)
	if serviceError != nil {
		return nil, serviceError
	}

	ou, svcErr := gs.ouService.GetOrganizationUnitByPath(ctx, handlePath)
	if svcErr != nil {
		if svcErr.Code == oupkg.ErrorOrganizationUnitNotFound.Code {
			return nil, &ErrorGroupNotFound
		}
		return nil, svcErr
	}
	oUID := ou.ID

	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	if err := gs.checkGroupAccess(ctx, security.ActionListGroups, oUID, ""); err != nil {
		return nil, err
	}

	totalCount, err := gs.groupStore.GetGroupsByOrganizationUnitCount(ctx, oUID)
	if err != nil {
		logger.Error(ctx, "Failed to get group count by organization unit", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	groups, err := gs.groupStore.GetGroupsByOrganizationUnit(ctx, oUID, limit, offset)
	if err != nil {
		logger.Error(ctx, "Failed to list groups by organization unit", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	groupBasics := make([]GroupBasic, 0, len(groups))
	for _, groupDAO := range groups {
		g := buildGroupBasic(groupDAO)
		if includeDisplay {
			g.OUHandle = ou.Handle
		}
		groupBasics = append(groupBasics, g)
	}
	gs.markManagedReadOnly(ctx, groupBasics, logger)

	displayQuery := utils.DisplayQueryParam(includeDisplay)
	response := &GroupListResponse{
		TotalResults: totalCount,
		Groups:       groupBasics,
		StartIndex:   offset + 1,
		Count:        len(groupBasics),
		Links:        utils.BuildPaginationLinks("/groups/tree/"+handlePath, limit, offset, totalCount, displayQuery),
	}

	return response, nil
}

// CreateGroup creates a new group with the members it names.
func (gs *groupService) CreateGroup(ctx context.Context, request CreateGroupRequest) (
	*Group, *tidcommon.ServiceError) {
	created, svcErr := gs.createGroup(ctx, request)
	gs.publishCreate(ctx, created, svcErr)
	return created, svcErr
}

// createGroup creates a new group without publishing its audit events.
func (gs *groupService) createGroup(ctx context.Context, request CreateGroupRequest) (
	*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Creating group", log.String("name", request.Name))

	if isGroupDeclarativeModeEnabled() {
		logger.Debug(ctx, "Cannot create group in declarative-only mode")
		return nil, &ErrorDeclarativeModeGroupCreateNotAllowed
	}

	// A group in a project that names no organization unit goes to the system organization unit.
	if request.OUID == "" && request.ProjectID != "" {
		systemOUID, svcErr := gs.ouService.GetSystemOUID(ctx)
		if svcErr != nil {
			return nil, svcErr
		}
		request.OUID = systemOUID
	}

	if err := gs.validateCreateGroupRequest(request); err != nil {
		return nil, err
	}

	if err := gs.validateOU(ctx, request.OUID); err != nil {
		return nil, err
	}

	// A project checks that the group's organization unit belongs to it. A group in no project belongs to
	// the organization.
	if request.ProjectID != "" {
		if err := gs.validateProjectOU(ctx, request.ProjectID, request.OUID); err != nil {
			return nil, err
		}
	}

	if err := gs.checkGroupAccess(ctx, security.ActionCreateGroup, request.OUID, ""); err != nil {
		return nil, err
	}

	if err := gs.validateEntityMembers(ctx, request.Members, request.OUID, true, true); err != nil {
		return nil, err
	}

	_, groupIDs := splitMemberIDs(request.Members)
	if err := gs.validateGroupMembers(ctx, groupIDs, request.OUID, true); err != nil {
		return nil, err
	}

	request.Members = normalizeMembers(request.Members)

	var createdGroup *Group
	var capturedSvcErr *tidcommon.ServiceError

	err := gs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		if err := gs.groupStore.CheckGroupNameConflictForCreate(
			txCtx, request.Name, request.OUID); err != nil {
			if errors.Is(err, ErrGroupNameConflict) {
				logger.Debug(ctx, "Group name conflict detected", log.String("name", request.Name))
				capturedSvcErr = &ErrorGroupNameConflict
				return errors.New("rollback for group name conflict")
			}
			return err
		}

		groupDaoID := request.ID
		if groupDaoID == "" {
			var genErr error
			groupDaoID, genErr = utils.GenerateUUIDv7()
			if genErr != nil {
				return genErr
			}
		}

		groupDAO := GroupDAO{
			ID:          groupDaoID,
			Name:        request.Name,
			Description: request.Description,
			OUID:        request.OUID,
			ProjectID:   request.ProjectID,
			Members:     request.Members,
		}

		if err := gs.groupStore.CreateGroup(txCtx, groupDAO); err != nil {
			return err
		}

		group := convertGroupDAOToGroup(groupDAO)
		createdGroup = &group
		return nil
	})

	if capturedSvcErr != nil {
		return nil, capturedSvcErr
	}

	if err != nil {
		logger.Error(ctx, "Failed to create group", log.Error(err), log.String("name", request.Name))
		return nil, &tidcommon.InternalServerError
	}

	// Resolve member types (entity → user/app) for the API response.
	resolvedMembers, svcErr := gs.resolveMembers(ctx, createdGroup.Members, false, logger)
	if svcErr != nil {
		return nil, svcErr
	}
	createdGroup.Members = resolvedMembers

	logger.Debug(ctx, "Successfully created group",
		log.String("id", createdGroup.ID), log.String("name", createdGroup.Name))
	return createdGroup, nil
}

// CreateGroupByPath creates a new group under the organization unit specified by the handle path.
func (gs *groupService) CreateGroupByPath(
	ctx context.Context, handlePath string, request CreateGroupByPathRequest,
) (*Group, *tidcommon.ServiceError) {
	created, svcErr := gs.createGroupByPath(ctx, handlePath, request)
	gs.publishCreate(ctx, created, svcErr)
	return created, svcErr
}

// createGroupByPath creates a new group under the organization unit specified by the handle path without
// publishing its audit events.
func (gs *groupService) createGroupByPath(
	ctx context.Context, handlePath string, request CreateGroupByPathRequest,
) (*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Creating group by path",
		log.String("path", handlePath), log.String("name", request.Name))

	serviceError := gs.validateAndProcessHandlePath(handlePath)
	if serviceError != nil {
		return nil, serviceError
	}

	ou, svcErr := gs.ouService.GetOrganizationUnitByPath(ctx, handlePath)
	if svcErr != nil {
		if svcErr.Code == oupkg.ErrorOrganizationUnitNotFound.Code {
			return nil, &ErrorGroupNotFound
		}
		return nil, svcErr
	}

	// Convert CreateGroupByPathRequest to CreateGroupRequest
	createRequest := CreateGroupRequest{
		Name:        request.Name,
		Description: request.Description,
		OUID:        ou.ID,
		Members:     request.Members,
	}

	return gs.createGroup(ctx, createRequest)
}

// publishCreate publishes the audit event of an attempt to create a group, and, when it was created, of
// each member it was created with.
func (gs *groupService) publishCreate(ctx context.Context, created *Group, svcErr *tidcommon.ServiceError) {
	var groupID string
	if svcErr == nil {
		groupID = created.ID
	}
	gs.publishGroupEvent(ctx, audit.EventGroupCreate, audit.ActionCreate, groupID, svcErr)
	if svcErr == nil {
		gs.publishMemberEvents(ctx, audit.EventGroupMemberAdd, audit.ActionAdd, groupID, created.Members, nil)
	}
}

// publishGroupEvent publishes the audit event of an attempt on the group with groupID, after the change
// committed or was refused.
func (gs *groupService) publishGroupEvent(ctx context.Context, name string, action audit.Action,
	groupID string, svcErr *tidcommon.ServiceError) {
	target := audit.Ref{Type: audit.TargetTypeGroup, ID: groupID}
	eventbus.TryPublish(ctx, gs.bus,
		eventbus.NewEvent(ctx, name).With(audit.ChangePayload(ctx, target, action, svcErr)))
}

// publishMemberEvents publishes the audit events of an attempt to add members to the group with groupID,
// or remove them, after the change committed or was refused.
func (gs *groupService) publishMemberEvents(ctx context.Context, name string, action audit.Action,
	groupID string, members []Member, svcErr *tidcommon.ServiceError) {
	principals := make([]audit.Ref, 0, len(members))
	for _, m := range members {
		principals = append(principals, audit.PrincipalRef(ctx, string(m.Type), m.ID))
	}
	target := audit.Ref{Type: audit.TargetTypeGroup, ID: groupID}
	for _, payload := range audit.MembershipPayloads(ctx, target, principals, action, svcErr) {
		eventbus.TryPublish(ctx, gs.bus, eventbus.NewEvent(ctx, name).With(payload))
	}
}

// GetGroup retrieves a specific group by its id.
func (gs *groupService) GetGroup(
	ctx context.Context, groupID string, includeDisplay bool,
) (*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Retrieving group", log.String("id", groupID))

	if groupID == "" {
		return nil, &ErrorMissingGroupID
	}

	groupDAO, err := gs.groupStore.GetGroup(ctx, groupID)
	if err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			logger.Debug(ctx, "Group not found", log.String("id", groupID))
			return nil, &ErrorGroupNotFound
		}
		logger.Error(ctx, "Failed to retrieve group", log.String("id", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	if err := gs.checkGroupAccess(ctx, security.ActionReadGroup, groupDAO.OUID, groupID); err != nil {
		return nil, err
	}

	group := convertGroupDAOToGroup(groupDAO)
	if !group.IsReadOnly {
		deployed, err := managedresource.IsDeployed(ctx, gs.managed, groupID, managedresource.TypeGroup)
		if err != nil {
			// Every write to such a group is refused whatever the read says, so it is served without the flag.
			logger.Error(ctx, "Failed to read whether a control plane deployed the group",
				log.String("id", groupID), log.Error(err))
		}
		group.IsReadOnly = deployed
	}

	resolvedMembers, svcErr := gs.resolveMembers(ctx, group.Members, includeDisplay, logger)
	if svcErr != nil {
		return nil, svcErr
	}
	group.Members = resolvedMembers

	if includeDisplay {
		handleMap, svcErr := gs.ouService.GetOrganizationUnitHandlesByIDs(
			ctx, []string{group.OUID})
		if svcErr != nil {
			logger.Warn(ctx, "Failed to resolve OU handle for group, skipping",
				log.String("id", groupID), log.Any("error", svcErr))
		} else if handle, ok := handleMap[group.OUID]; ok {
			group.OUHandle = handle
		}
	}

	logger.Debug(ctx, "Successfully retrieved group",
		log.String("id", group.ID), log.String("name", group.Name))
	return &group, nil
}

// UpdateGroup updates an existing group.
func (gs *groupService) UpdateGroup(
	ctx context.Context, groupID string, request UpdateGroupRequest) (*Group, *tidcommon.ServiceError) {
	updated, svcErr := gs.updateGroup(ctx, groupID, request)
	gs.publishGroupEvent(ctx, audit.EventGroupUpdate, audit.ActionUpdate, groupID, svcErr)
	return updated, svcErr
}

// updateGroup updates an existing group without publishing its audit event.
func (gs *groupService) updateGroup(
	ctx context.Context, groupID string, request UpdateGroupRequest) (*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Updating group", log.String("id", groupID), log.String("name", request.Name))

	if groupID == "" {
		return nil, &ErrorMissingGroupID
	}

	if err := gs.validateUpdateGroupRequest(request); err != nil {
		return nil, err
	}

	if isDeclarative, err := gs.groupStore.IsGroupDeclarative(ctx, groupID); err != nil {
		logger.Warn(ctx, "Failed to check if group is declarative",
			log.String("groupID", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	} else if isDeclarative {
		logger.Debug(ctx, "Cannot update declarative group", log.String("id", groupID))
		return nil, &ErrorImmutableGroup
	}
	if svcErr := gs.refuseManagedGroup(ctx, groupID, logger); svcErr != nil {
		return nil, svcErr
	}

	var updatedGroup *Group
	var capturedSvcErr *tidcommon.ServiceError

	err := gs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		existingGroupDAO, err := gs.groupStore.GetGroup(txCtx, groupID)
		if err != nil {
			if errors.Is(err, ErrGroupNotFound) {
				logger.Debug(ctx, "Group not found", log.String("id", groupID))
				capturedSvcErr = &ErrorGroupNotFound
				return errors.New("rollback for group not found")
			}
			return err
		}

		existingGroup := convertGroupDAOToGroup(existingGroupDAO)
		updateOUID := existingGroupDAO.OUID

		if gs.isOrganizationUnitChanged(existingGroup, request) {
			if err := gs.validateOU(txCtx, request.OUID); err != nil {
				capturedSvcErr = err
				return errors.New("rollback for invalid OU")
			}
			updateOUID = request.OUID
		}

		if err := gs.checkGroupAccess(
			txCtx,
			security.ActionUpdateGroup,
			existingGroupDAO.OUID,
			groupID,
		); err != nil {
			capturedSvcErr = err
			return errors.New("rollback for unauthorized access")
		}

		if updateOUID != existingGroupDAO.OUID {
			if err := gs.checkGroupAccess(
				txCtx,
				security.ActionUpdateGroup,
				updateOUID,
				groupID,
			); err != nil {
				capturedSvcErr = err
				return errors.New("rollback for unauthorized access to target OU")
			}

			if err := gs.validateGroupOUChange(txCtx, groupID); err != nil {
				capturedSvcErr = err
				return errors.New("rollback for group with memberships")
			}
		}

		// An update that names no project keeps the group in its project. A project checks that the group's
		// organization unit belongs to it. It is checked only when the update changes the project or the
		// organization unit, so a group whose project is gone can still be edited.
		updateProjectID := request.ProjectID
		if updateProjectID == "" {
			updateProjectID = existingGroupDAO.ProjectID
		}
		if updateProjectID != "" &&
			(updateProjectID != existingGroupDAO.ProjectID || updateOUID != existingGroupDAO.OUID) {
			if err := gs.validateProjectOU(txCtx, updateProjectID, updateOUID); err != nil {
				capturedSvcErr = err
				return errors.New("rollback for invalid project")
			}
		}

		if existingGroup.Name != request.Name || existingGroup.OUID != request.OUID {
			err := gs.groupStore.CheckGroupNameConflictForUpdate(
				txCtx, request.Name, request.OUID, groupID)
			if err != nil {
				if errors.Is(err, ErrGroupNameConflict) {
					logger.Debug(ctx, "Group name conflict detected during update",
						log.String("name", request.Name))
					capturedSvcErr = &ErrorGroupNameConflict
					return errors.New("rollback for group name conflict")
				}
				return err
			}
		}

		updatedGroupDAO := GroupDAO{
			ID:          existingGroup.ID,
			Name:        request.Name,
			Description: request.Description,
			OUID:        updateOUID,
			ProjectID:   updateProjectID,
		}

		if err := gs.groupStore.UpdateGroup(txCtx, updatedGroupDAO); err != nil {
			return err
		}

		group := convertGroupDAOToGroup(updatedGroupDAO)
		updatedGroup = &group
		return nil
	})

	if capturedSvcErr != nil {
		return nil, capturedSvcErr
	}

	if err != nil {
		logger.Error(ctx, "Failed to update group", log.Error(err), log.String("groupID", groupID))
		return nil, &tidcommon.InternalServerError
	}

	logger.Debug(ctx, "Successfully updated group",
		log.String("id", groupID), log.String("name", request.Name))
	return updatedGroup, nil
}

// DeleteGroup delete the specified group by its id.
// SetDependencyRegistry injects the dependency registry. Called by servicemanager after the
// provider services are initialized to avoid a cyclic import.
func (gs *groupService) SetDependencyRegistry(r resourcedependency.Registry) {
	gs.dependencyRegistry = r
}

// SetRoleAssignmentResolver injects the role assignment resolver. Called by servicemanager after the
// role package is initialized to avoid a cyclic import.
func (gs *groupService) SetRoleAssignmentResolver(r RoleAssignmentResolver) {
	gs.roleAssignments = r
}

// DeleteGroup deletes the group with groupID, with its memberships and role assignments.
func (gs *groupService) DeleteGroup(ctx context.Context, groupID string) *tidcommon.ServiceError {
	svcErr := gs.deleteGroup(ctx, groupID)
	gs.publishGroupEvent(ctx, audit.EventGroupDelete, audit.ActionDelete, groupID, svcErr)
	return svcErr
}

// deleteGroup deletes the group without publishing its audit event.
func (gs *groupService) deleteGroup(ctx context.Context, groupID string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Deleting group", log.String("id", groupID))

	if svcErr := gs.ValidateDeleteGroup(ctx, groupID); svcErr != nil {
		return svcErr
	}

	if gs.dependencyRegistry == nil {
		logger.Error(ctx, "Dependency registry not set; refusing to delete group", log.String("id", groupID))
		return &tidcommon.InternalServerError
	}

	// Revokes what the group passes to its members before anything is removed. It runs before the
	// cascade, which removes the group's role assignments, and a refusal leaves the group as it was.
	inputs := map[string]string{systemFlowInputGroup: groupID}
	shared, svcErr := gs.runSystemFlow(ctx, systemFlowGroupDeletePre, inputs, nil)
	if svcErr != nil {
		return svcErr
	}

	// Remove dependents that must be deleted with the group (its role assignments and its
	// memberships in other groups). This spans other databases, so run it before (and outside) the
	// group-delete transaction: a failure aborts and leaves the group retriable, and the
	// cross-store cleanup does not hold the group transaction open.
	if _, cascadeErr := gs.dependencyRegistry.CascadeDelete(
		ctx, resourcedependency.ResourceTypeGroup, groupID); cascadeErr != nil {
		logger.Error(ctx, "Failed to cascade-delete group dependencies",
			log.String("id", groupID), log.Error(cascadeErr))
		return &tidcommon.InternalServerError
	}

	// Moves the cutoff past the cascade, which removed what granted the revoked scopes, so a token
	// issued while it ran is revoked too. It runs before the group delete, so a failure leaves the
	// group in place and the delete can be retried.
	if _, svcErr := gs.runSystemFlow(ctx, systemFlowRevocationPost, inputs, shared); svcErr != nil {
		return svcErr
	}

	if err := gs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		return gs.groupStore.DeleteGroup(txCtx, groupID)
	}); err != nil {
		logger.Error(ctx, "Failed to delete group", log.Error(err), log.String("groupID", groupID))
		return &tidcommon.InternalServerError
	}

	logger.Debug(ctx, "Successfully deleted group", log.String("id", groupID))
	return nil
}

// ValidateDeleteGroup runs the checks DeleteGroup runs before it changes anything.
func (gs *groupService) ValidateDeleteGroup(ctx context.Context, groupID string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if groupID == "" {
		return &ErrorMissingGroupID
	}

	if isDeclarative, err := gs.groupStore.IsGroupDeclarative(ctx, groupID); err != nil {
		logger.Error(ctx, "Failed to check if group is declarative",
			log.String("groupID", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	} else if isDeclarative {
		logger.Debug(ctx, "Cannot delete declarative group", log.String("id", groupID))
		return &ErrorImmutableGroup
	}
	if svcErr := gs.refuseManagedGroup(ctx, groupID, logger); svcErr != nil {
		return svcErr
	}

	existingGroupDAO, err := gs.groupStore.GetGroup(ctx, groupID)
	if err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			logger.Debug(ctx, "Group not found", log.String("id", groupID))
			return &ErrorGroupNotFound
		}
		logger.Error(ctx, "Failed to delete group", log.Error(err), log.String("groupID", groupID))
		return &tidcommon.InternalServerError
	}

	if svcErr := gs.checkGroupAccess(ctx, security.ActionDeleteGroup, existingGroupDAO.OUID, groupID); svcErr != nil {
		return svcErr
	}
	return gs.authzService.CanGrantMembership(ctx, sysauthz.PrincipalTypeGroup, groupID)
}

// GetGroupMembers retrieves members of a group with pagination.
func (gs *groupService) GetGroupMembers(ctx context.Context, groupID string, limit, offset int,
	includeDisplay bool) (*MemberListResponse, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if err := validatePaginationParams(limit, offset); err != nil {
		return nil, err
	}

	if svcErr := gs.checkGroupReadable(ctx, groupID, logger); svcErr != nil {
		return nil, svcErr
	}

	totalCount, err := gs.groupStore.GetGroupMemberCount(ctx, groupID)
	if err != nil {
		logger.Error(ctx, "Failed to get group member count", log.String("groupID", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	members, err := gs.groupStore.GetGroupMembers(ctx, groupID, limit, offset)
	if err != nil {
		logger.Error(ctx, "Failed to get group members", log.String("groupID", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	// Always resolve member types (entity → user/app) and optionally resolve display names.
	members, svcErr := gs.resolveMembers(ctx, members, includeDisplay, logger)
	if svcErr != nil {
		return nil, svcErr
	}

	baseURL := fmt.Sprintf("/groups/%s/members", groupID)
	links := utils.BuildPaginationLinks(baseURL, limit, offset, totalCount, utils.DisplayQueryParam(includeDisplay))

	response := &MemberListResponse{
		TotalResults: totalCount,
		Members:      members,
		StartIndex:   offset + 1,
		Count:        len(members),
		Links:        links,
	}

	return response, nil
}

// resolveMembers resolves the public member type (user/app) from the internal 'entity' type
// and optionally populates display names.
func (gs *groupService) resolveMembers(
	ctx context.Context, members []Member, includeDisplay bool, logger *log.Logger,
) ([]Member, *tidcommon.ServiceError) {
	if len(members) == 0 {
		return members, nil
	}

	// Separate entity and group member IDs.
	var entityIDs, groupIDs []string
	for _, m := range members {
		switch m.Type {
		case memberTypeEntity:
			entityIDs = append(entityIDs, m.ID)
		case MemberTypeGroup:
			groupIDs = append(groupIDs, m.ID)
		}
	}

	// Batch-fetch entities to resolve category and optionally display names.
	var entityMap map[string]*providers.Entity
	var displays map[string]string
	if len(entityIDs) > 0 {
		entities, err := gs.entityService.GetEntitiesByIDs(ctx, entityIDs)
		if err != nil {
			logger.Error(ctx, "Failed to batch-fetch entities for member resolution", log.Error(err))
			return nil, &tidcommon.InternalServerError
		}
		entityMap = make(map[string]*providers.Entity, len(entities))
		for i := range entities {
			entityMap[entities[i].ID] = &entities[i]
		}
		if includeDisplay {
			displays = entitytype.ResolveEntityDisplays(ctx, entities, gs.entityTypeService, logger)
		}
	}

	// Batch-fetch groups for group member display names.
	var groupsMap map[string]*Group
	if includeDisplay && len(groupIDs) > 0 {
		var svcErr *tidcommon.ServiceError
		groupsMap, svcErr = gs.GetGroupsByIDs(ctx, groupIDs)
		if svcErr != nil {
			logger.Warn(ctx, "Failed to batch-fetch groups for display resolution", log.Any("error", svcErr))
		}
	}

	// Set public type and optionally display on each member.
	// Orphaned entity members (deleted entity with stale assignment row) are dropped.
	resolved := make([]Member, 0, len(members))
	for i := range members {
		switch members[i].Type {
		case memberTypeEntity:
			e, ok := entityMap[members[i].ID]
			if !ok {
				logger.Warn(ctx, "Skipping orphaned entity member", log.String("id", members[i].ID))
				continue
			}
			// Set the public type from the entity category ("user", "app", or "agent").
			members[i].Type = MemberType(e.Category)
			if includeDisplay {
				switch e.Category {
				case providers.EntityCategoryUser, providers.EntityCategoryAgent:
					members[i].Display = displays[e.ID]
				case providers.EntityCategoryApp:
					members[i].Display = resolveAppDisplay(*e)
				}
			}
		case MemberTypeGroup:
			if includeDisplay {
				if groupsMap != nil {
					if g, ok := groupsMap[members[i].ID]; ok && g.Name != "" {
						members[i].Display = g.Name
					} else {
						members[i].Display = members[i].ID
					}
				} else {
					members[i].Display = members[i].ID
				}
			}
		}
		resolved = append(resolved, members[i])
	}
	return resolved, nil
}

// AddGroupMembers adds members to a group.
func (gs *groupService) AddGroupMembers(
	ctx context.Context, groupID string, members []Member) (*Group, *tidcommon.ServiceError) {
	updated, svcErr := gs.addGroupMembers(ctx, groupID, members)
	gs.publishMemberEvents(ctx, audit.EventGroupMemberAdd, audit.ActionAdd, groupID, members, svcErr)
	return updated, svcErr
}

// addGroupMembers adds members to a group without publishing their audit events.
func (gs *groupService) addGroupMembers(
	ctx context.Context, groupID string, members []Member) (*Group, *tidcommon.ServiceError) {
	log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)).
		Debug(ctx, "Adding members to group", log.String("id", groupID))
	return gs.modifyGroupMembers(ctx, groupID, members, false,
		gs.groupStore.AddGroupMembers,
		"Failed to add members to group",
		"Successfully added members to group",
	)
}

// RemoveGroupMembers removes members from a group.
func (gs *groupService) RemoveGroupMembers(
	ctx context.Context, groupID string, members []Member) (*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	logger.Debug(ctx, "Removing members from group", log.String("id", groupID))
	updated, svcErr := gs.modifyGroupMembers(ctx, groupID, members, true,
		gs.groupStore.RemoveGroupMembers,
		"Failed to remove members from group",
		"Successfully removed members from group",
	)
	// The store does not report which members it removed, so the removal of a principal that was not a
	// member is recorded as succeeded: a known limitation.
	gs.publishMemberEvents(ctx, audit.EventGroupMemberRemove, audit.ActionRemove, groupID, members, svcErr)
	return updated, svcErr
}

// ValidateRemoveGroupMembers runs the checks RemoveGroupMembers runs before it changes anything.
func (gs *groupService) ValidateRemoveGroupMembers(
	ctx context.Context, groupID string, members []Member) *tidcommon.ServiceError {
	if _, svcErr := gs.validateMembershipChange(ctx, groupID, members, false, false); svcErr != nil {
		return svcErr
	}
	if svcErr := gs.checkMembersRemovable(ctx, groupID, members); svcErr != nil {
		return svcErr
	}
	return gs.refuseManagedMembers(ctx, groupID, members,
		log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName)))
}

// checkMembersRemovable refuses a removal that names a member the group's declaration lists. Such a
// member cannot be removed, yet the removal system flows would still revoke what it holds. A member
// added to a declarative group through the API is held by the database and can be removed.
func (gs *groupService) checkMembersRemovable(ctx context.Context, groupID string,
	members []Member) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	isDeclarative, err := gs.groupStore.IsGroupDeclarative(ctx, groupID)
	if err != nil {
		logger.Error(ctx, "Failed to check if group is declarative", log.String("groupID", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if !isDeclarative {
		return nil
	}
	for _, member := range members {
		declared, err := gs.groupStore.IsGroupMemberDeclarative(ctx, groupID, member.ID)
		if err != nil {
			logger.Error(ctx, "Failed to check if group member is declarative",
				log.String("groupID", groupID), log.Error(err))
			return &tidcommon.InternalServerError
		}
		if declared {
			logger.Debug(ctx, "Cannot remove a declared member from a declarative group",
				log.String("id", groupID))
			return &ErrorImmutableGroup
		}
	}
	return nil
}

// modifyGroupMembers is the shared implementation for AddGroupMembers and RemoveGroupMembers.
// It validates, normalizes, and applies storeOp inside a transaction, then resolves member types.
// An addition checks the members' organization unit; a removal runs the removal system flows around the write.
func (gs *groupService) modifyGroupMembers(
	ctx context.Context,
	groupID string,
	members []Member,
	removing bool,
	storeOp func(context.Context, string, []Member) error,
	errMsg, successMsg string,
) (*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	isMemberOUCheckRequired := !removing

	checkedOUID, svcErr := gs.validateMembershipChange(ctx, groupID, members, isMemberOUCheckRequired, !removing)
	if svcErr != nil {
		return nil, svcErr
	}

	// After the caller is authorized, so a caller who may not change the group learns nothing of what a
	// control plane deployed to it, and before the members are normalized, which the marks are not.
	if removing {
		if svcErr := gs.refuseManagedMembers(ctx, groupID, members, logger); svcErr != nil {
			return nil, svcErr
		}
	}

	members = normalizeMembers(members)
	var revocations []memberRevocation
	if removing {
		if svcErr := gs.checkMembersRemovable(ctx, groupID, members); svcErr != nil {
			return nil, svcErr
		}
		if members, revocations, svcErr = gs.revokeRemovedMembers(ctx, groupID, members); svcErr != nil {
			return nil, svcErr
		}
	}

	var capturedSvcErr *tidcommon.ServiceError
	var updatedGroupDAO GroupDAO

	err := gs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		existingGroupDAO, err := gs.groupStore.GetGroup(txCtx, groupID)
		if err != nil {
			if errors.Is(err, ErrGroupNotFound) {
				logger.Debug(ctx, "Group not found", log.String("id", groupID))
				capturedSvcErr = &ErrorGroupNotFound
				return errors.New("rollback for group not found")
			}
			return err
		}

		if err := gs.checkGroupAccess(
			txCtx,
			security.ActionUpdateGroup,
			existingGroupDAO.OUID,
			groupID,
		); err != nil {
			capturedSvcErr = err
			return errors.New("rollback for unauthorized access")
		}

		// Re-evaluated inside the transaction, as the access check above is, since the group's
		// assignments may change after the earlier check.
		if svcErr := gs.authzService.CanGrantMembership(
			txCtx, sysauthz.PrincipalTypeGroup, groupID,
		); svcErr != nil {
			capturedSvcErr = svcErr
			return errors.New("rollback for disallowed grant")
		}

		// The members were checked against the group's organization unit before the transaction. A
		// group moved since then is checked again against the unit it is in now.
		if isMemberOUCheckRequired && existingGroupDAO.OUID != checkedOUID {
			if svcErr := gs.validateMembersInGroupOU(txCtx, existingGroupDAO.OUID, members); svcErr != nil {
				capturedSvcErr = svcErr
				return errors.New("rollback for members outside group OU")
			}
		}

		if err := storeOp(txCtx, groupID, members); err != nil {
			return err
		}

		groupDAO, err := gs.groupStore.GetGroup(txCtx, groupID)
		if err != nil {
			return err
		}
		updatedGroupDAO = groupDAO

		return nil
	})

	if capturedSvcErr != nil {
		return nil, capturedSvcErr
	}

	if err != nil {
		logger.Error(ctx, errMsg, log.String("id", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	// Every member is already removed, so every post flow runs even after one fails.
	var postErr *tidcommon.ServiceError
	for _, revoked := range revocations {
		if _, svcErr := gs.runSystemFlow(ctx, systemFlowRevocationPost, revoked.inputs,
			revoked.shared); svcErr != nil && postErr == nil {
			postErr = svcErr
		}
	}
	if postErr != nil {
		return nil, postErr
	}

	updatedGroup := convertGroupDAOToGroup(updatedGroupDAO)
	resolvedMembers, svcErr := gs.resolveMembers(ctx, updatedGroup.Members, false, logger)
	if svcErr != nil {
		return nil, svcErr
	}
	updatedGroup.Members = resolvedMembers
	logger.Debug(ctx, successMsg, log.String("id", groupID))
	return &updatedGroup, nil
}

// revokeRemovedMembers runs the pre flow for each requested member that is a member, and returns those members.
func (gs *groupService) revokeRemovedMembers(ctx context.Context, groupID string, members []Member) (
	[]Member, []memberRevocation, *tidcommon.ServiceError) {
	if gs.systemFlows == nil {
		return members, nil, nil
	}
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	// Each requested member is looked up on its own rather than found in a listing of the group, which
	// the composite store truncates at its record limit.
	seen := make(map[string]bool, len(members))
	removed := make([]Member, 0, len(members))
	var revocations []memberRevocation
	for _, member := range members {
		if seen[member.ID] {
			continue
		}
		seen[member.ID] = true
		current, err := gs.groupStore.GetGroupMember(ctx, groupID, member.ID)
		if err != nil {
			logger.Error(ctx, "Failed to get group member", log.String("groupID", groupID), log.Error(err))
			return nil, nil, &tidcommon.InternalServerError
		}
		if current == nil {
			continue
		}
		inputs := map[string]string{systemFlowInputGroup: groupID, systemFlowInputMember: member.ID}
		shared, svcErr := gs.runSystemFlow(ctx, systemFlowGroupMembershipRemovalPre, inputs, nil)
		if svcErr != nil {
			return nil, nil, svcErr
		}
		removed = append(removed, member)
		revocations = append(revocations, memberRevocation{inputs: inputs, shared: shared})
	}
	return removed, revocations, nil
}

// validateMembershipChange runs the checks shared by adding and removing group members, and returns
// the organization unit the members were checked against. checkOU also refuses members the group's
// organization unit neither owns nor has shared with it, and isAddingOp members that cannot be added to groups.
func (gs *groupService) validateMembershipChange(
	ctx context.Context, groupID string, members []Member, checkOU, isAddingOp bool,
) (string, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if groupID == "" {
		return "", &ErrorMissingGroupID
	}

	if len(members) == 0 {
		return "", &ErrorEmptyMembers
	}

	if svcErr := validateMemberTypes(members); svcErr != nil {
		return "", svcErr
	}

	existingGroup, err := gs.groupStore.GetGroup(ctx, groupID)
	if err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			logger.Debug(ctx, "Group not found", log.String("id", groupID))
			return "", &ErrorGroupNotFound
		}
		logger.Error(ctx, "Failed to fetch group", log.String("id", groupID), log.Error(err))
		return "", &tidcommon.InternalServerError
	}

	if svcErr := gs.checkGroupAccess(ctx, security.ActionUpdateGroup, existingGroup.OUID, groupID); svcErr != nil {
		return "", svcErr
	}

	// Membership conveys every permission the group confers, including through its ancestors.
	// Removal carries the same requirement.
	if svcErr := gs.authzService.CanGrantMembership(
		ctx, sysauthz.PrincipalTypeGroup, groupID,
	); svcErr != nil {
		return "", svcErr
	}

	if svcErr := gs.validateEntityMembers(ctx, members, existingGroup.OUID, checkOU, isAddingOp); svcErr != nil {
		return "", svcErr
	}

	_, groupIDs := splitMemberIDs(members)
	if svcErr := gs.validateGroupMembers(ctx, groupIDs, existingGroup.OUID, checkOU); svcErr != nil {
		return "", svcErr
	}
	return existingGroup.OUID, nil
}

// validateCreateGroupRequest validates the create group request.
func (gs *groupService) validateCreateGroupRequest(request CreateGroupRequest) *tidcommon.ServiceError {
	if request.Name == "" {
		return &ErrorInvalidRequestFormat
	}

	if request.OUID == "" {
		return &ErrorInvalidRequestFormat
	}

	return validateMemberTypes(request.Members)
}

// validateUpdateGroupRequest validates the update group request.
func (gs *groupService) validateUpdateGroupRequest(request UpdateGroupRequest) *tidcommon.ServiceError {
	if request.Name == "" {
		return &ErrorInvalidRequestFormat
	}

	if request.OUID == "" {
		return &ErrorInvalidRequestFormat
	}

	return nil
}

// validateMemberTypes validates that all members have a valid public type ('user', 'app', 'group')
// and a non-empty ID.
func validateMemberTypes(members []Member) *tidcommon.ServiceError {
	for _, member := range members {
		if !member.Type.IsEntityType() && member.Type != MemberTypeGroup {
			return &ErrorInvalidMemberType
		}
		if member.ID == "" {
			return &ErrorInvalidRequestFormat
		}
	}
	return nil
}

// validateEntityMembers validates user, app and agent members before normalization. It checks that
// each exists and that its claimed type matches its category. checkOU also refuses members the
// group's organization unit neither owns nor has shared with it, and isAddingOp members that cannot be added to groups.
func (gs *groupService) validateEntityMembers(
	ctx context.Context, members []Member, groupOUID string, checkOU, isAddingOp bool,
) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	typeByID := make(map[string]MemberType)
	for _, m := range members {
		if m.Type.IsEntityType() {
			if existing, ok := typeByID[m.ID]; ok && existing != m.Type {
				return &ErrorInvalidMemberID
			}
			typeByID[m.ID] = m.Type
		}
	}
	if len(typeByID) == 0 {
		return nil
	}

	entityIDs := make([]string, 0, len(typeByID))
	for id := range typeByID {
		entityIDs = append(entityIDs, id)
	}

	entities, err := gs.entityService.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		logger.Error(ctx, "Failed to fetch entities for member validation", log.Error(err))
		return &tidcommon.InternalServerError
	}

	if len(entities) != len(entityIDs) {
		return &ErrorInvalidMemberID
	}

	for i := range entities {
		claimed := typeByID[entities[i].ID]
		actual := MemberType(entities[i].Category)
		if claimed != actual {
			logger.Debug(ctx, "Member type mismatch", log.String("id", entities[i].ID),
				log.String("claimed", string(claimed)), log.String("actual", string(actual)))
			return &ErrorInvalidMemberID
		}
		if isAddingOp && agentcommon.IsPersonalAgent(entities[i]) {
			return &ErrorPersonalAgentNotAssignable
		}
	}

	if !checkOU {
		return nil
	}
	for i := range entities {
		if entities[i].OUID == groupOUID {
			continue
		}
		shared, sharingErr := gs.isSharedWithOU(ctx, &entities[i], groupOUID)
		if sharingErr != nil {
			logger.Error(ctx, "Failed to check member sharing", log.Error(sharingErr))
			return &tidcommon.InternalServerError
		}
		if !shared {
			return &ErrorMemberOUMismatch
		}
	}
	return nil
}

// validateGroupMembers checks that the group members exist and, with checkOU, that the group's
// organization unit owns each of them. Groups are never shared, so owning is the only way in.
func (gs *groupService) validateGroupMembers(
	ctx context.Context, groupIDs []string, groupOUID string, checkOU bool,
) *tidcommon.ServiceError {
	if len(groupIDs) == 0 {
		return nil
	}
	if !checkOU {
		return gs.ValidateGroupIDs(ctx, groupIDs)
	}

	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	groups, err := gs.groupStore.GetGroupsByIDs(ctx, utils.UniqueStrings(groupIDs))
	if err != nil {
		logger.Error(ctx, "Failed to fetch member groups", log.Error(err))
		return &tidcommon.InternalServerError
	}

	ouByID := make(map[string]string, len(groups))
	for _, g := range groups {
		ouByID[g.ID] = g.OUID
	}
	for _, id := range groupIDs {
		ouID, found := ouByID[id]
		if !found {
			logger.Debug(ctx, "Invalid group IDs found", log.String("groupID", id))
			return &ErrorInvalidGroupMemberID
		}
		if ouID != groupOUID {
			return &ErrorMemberOUMismatch
		}
	}
	return nil
}

// normalizeMembers converts public 'user'/'app' member types to the internal 'entity' type.
func normalizeMembers(members []Member) []Member {
	normalized := make([]Member, len(members))
	for i, m := range members {
		t := m.Type
		if t.IsEntityType() {
			t = memberTypeEntity
		}
		normalized[i] = Member{ID: m.ID, Type: t}
	}
	return normalized
}

// splitMemberIDs separates member IDs into entity member IDs and group member IDs.
func splitMemberIDs(members []Member) (entityIDs, groupIDs []string) {
	for _, m := range members {
		if m.Type == MemberTypeGroup {
			groupIDs = append(groupIDs, m.ID)
		} else {
			entityIDs = append(entityIDs, m.ID)
		}
	}
	return entityIDs, groupIDs
}

// validateMembersInGroupOU rejects members that the group's organization unit neither owns nor has
// shared with it.
func (gs *groupService) validateMembersInGroupOU(
	ctx context.Context, ouID string, members []Member) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	entityIDs, groupIDs := splitMemberIDs(members)
	unavailableIDs, err := gs.findMembersNotAvailableInOU(ctx, ouID, entityIDs, groupIDs)
	if err != nil {
		logger.Error(ctx, "Failed to check member organization units", log.Error(err))
		return &tidcommon.InternalServerError
	}

	if len(unavailableIDs) > 0 {
		return &ErrorMemberOUMismatch
	}
	return nil
}

// validateProjectOU checks that a group's organization unit belongs to its project. It returns
// ErrorInvalidProject when no such project exists, and ErrorOUNotInProject when the organization unit is
// outside the project.
// A project that does not manage the type returns the project service's error as it is.
//
// A deployment that serves no projects, such as a Data Plane, cannot check the project. It keeps the
// project ID and organization unit as given so that imported configuration retains them.
func (gs *groupService) validateProjectOU(ctx context.Context, projectID, ouID string) *tidcommon.ServiceError {
	// The column holds 36 characters, so a longer ID is refused on every deployment, checked or not.
	if utf8.RuneCountInString(projectID) > maxProjectIDLength {
		return &ErrorInvalidProject
	}
	if gs.projectValidator == nil {
		return nil
	}
	svcErr := gs.projectValidator.ValidateProjectOU(ctx, projectID, ouID, security.ResourceTypeGroup)
	switch {
	case svcErr == nil:
		return nil
	case svcErr.Code == projectscope.ProjectNotFoundErrorCode:
		return &ErrorInvalidProject
	case svcErr.Code == projectscope.OUNotInProjectErrorCode:
		return &ErrorOUNotInProject
	case svcErr.Code == projectscope.TypeNotManagedErrorCode:
		return svcErr
	default:
		return &tidcommon.InternalServerError
	}
}

// validateGroupOUChange rejects moving a group that has members, that another group contains, or that
// is assigned roles. A group is assigned roles only in its own organization unit, so moving it would
// carry that unit's roles to the members it gains in the new one.
func (gs *groupService) validateGroupOUChange(ctx context.Context, groupID string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	// A group with more members than the composite store can count has members.
	memberCount, err := gs.groupStore.GetGroupMemberCount(ctx, groupID)
	if errors.Is(err, errResultLimitExceededInCompositeMode) {
		return &ErrorGroupOUChangeNotAllowed
	}
	if err != nil {
		logger.Error(ctx, "Failed to get group member count", log.String("groupID", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	}

	parentIDs, err := gs.groupStore.GetDirectGroupParents(ctx, []string{groupID})
	if err != nil {
		logger.Error(ctx, "Failed to get parent groups", log.String("groupID", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	}

	if memberCount > 0 || len(parentIDs) > 0 {
		return &ErrorGroupOUChangeNotAllowed
	}

	if gs.roleAssignments == nil {
		logger.Error(ctx, "Role assignment resolver not set; refusing to move group", log.String("groupID", groupID))
		return &tidcommon.InternalServerError
	}
	hasRoles, svcErr := gs.roleAssignments.HasGroupRoleAssignments(ctx, groupID)
	if svcErr != nil {
		return svcErr
	}
	if hasRoles {
		return &ErrorGroupOUChangeNotAllowed
	}
	return nil
}

// findMembersNotAvailableInOU returns the IDs of the given entities and groups that ouID neither owns
// nor has shared with it. Groups are never shared, so a group is available only when ouID owns it. IDs
// that no longer resolve are skipped.
func (gs *groupService) findMembersNotAvailableInOU(
	ctx context.Context, ouID string, entityIDs, groupIDs []string) ([]string, error) {
	var unavailableIDs []string

	if len(entityIDs) > 0 {
		entities, err := gs.entityService.GetEntitiesByIDs(ctx, entityIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to get member entities: %w", err)
		}
		for i := range entities {
			if entities[i].OUID == ouID {
				continue
			}
			shared, sharingErr := gs.isSharedWithOU(ctx, &entities[i], ouID)
			if sharingErr != nil {
				return nil, sharingErr
			}
			if !shared {
				unavailableIDs = append(unavailableIDs, entities[i].ID)
			}
		}
	}

	if len(groupIDs) > 0 {
		groups, err := gs.groupStore.GetGroupsByIDs(ctx, groupIDs)
		if err != nil {
			return nil, fmt.Errorf("failed to get member groups: %w", err)
		}
		for _, g := range groups {
			if g.OUID != ouID {
				unavailableIDs = append(unavailableIDs, g.ID)
			}
		}
	}

	return unavailableIDs, nil
}

// isSharedWithOU reports whether a sharing policy reaches ouID with the entity. An entity whose
// category is not registered as shareable with the entity service is never shared.
func (gs *groupService) isSharedWithOU(ctx context.Context, e *providers.Entity, ouID string) (bool, error) {
	if gs.sharingService == nil {
		return false, nil
	}
	rt, shareable := gs.entityService.GetSharedResourceType(e.Category)
	if !shareable {
		return false, nil
	}
	visible, svcErr := gs.sharingService.IsVisible(ctx, rt, e.ID, ouID)
	if svcErr != nil {
		return false, fmt.Errorf("failed to check entity sharing: %s", svcErr.Error.DefaultValue)
	}
	return visible, nil
}

// isOrganizationUnitChanged checks if the organization unit of the group has changed during an update.
func (gs *groupService) isOrganizationUnitChanged(existingGroup Group, request UpdateGroupRequest) bool {
	return existingGroup.OUID != request.OUID
}

// validateOU validates that provided organization unit ID exist.
func (gs *groupService) validateOU(ctx context.Context, ouID string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	isExists, err := gs.ouService.IsOrganizationUnitExists(ctx, ouID)
	if err != nil {
		logger.Error(ctx, "Failed to check organization unit existence", log.Any("error: ", err))
		return &tidcommon.InternalServerError
	}

	if !isExists {
		return &ErrorInvalidOUID
	}

	return nil
}

// resolveAppDisplay extracts a display name for an app entity from its system attributes.
// Falls back to the entity ID if no name is found.
func resolveAppDisplay(e providers.Entity) string {
	if len(e.SystemAttributes) > 0 {
		var sysAttrs map[string]interface{}
		if err := json.Unmarshal(e.SystemAttributes, &sysAttrs); err == nil {
			if name, ok := sysAttrs["name"].(string); ok && name != "" {
				return name
			}
		}
	}
	return e.ID
}

// ValidateGroupIDs validates that all provided group IDs exist.
func (gs *groupService) ValidateGroupIDs(ctx context.Context, groupIDs []string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	invalidGroupIDs, err := gs.groupStore.ValidateGroupIDs(ctx, groupIDs)
	if err != nil {
		logger.Error(ctx, "Failed to validate group IDs", log.Error(err))
		return &tidcommon.InternalServerError
	}

	if len(invalidGroupIDs) > 0 {
		logger.Debug(ctx, "Invalid group IDs found", log.Any("invalidGroupIDs", invalidGroupIDs))
		return &ErrorInvalidGroupMemberID
	}

	return nil
}

// IsGroupDeclarative returns true if the group is declarative.
func (gs *groupService) IsGroupDeclarative(ctx context.Context, id string) (bool, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	isDeclarative, err := gs.groupStore.IsGroupDeclarative(ctx, id)
	if err != nil {
		logger.Warn(ctx, "Failed to check if group is declarative", log.String("groupID", id), log.Error(err))
		return false, &tidcommon.InternalServerError
	}

	return isDeclarative, nil
}

// GetGroupsByIDs retrieves groups by a list of IDs.
func (gs *groupService) GetGroupsByIDs(
	ctx context.Context, groupIDs []string,
) (map[string]*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if len(groupIDs) == 0 {
		return map[string]*Group{}, nil
	}

	// Deduplicate IDs before passing to store.
	seen := make(map[string]struct{}, len(groupIDs))
	uniqueIDs := make([]string, 0, len(groupIDs))
	for _, id := range groupIDs {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			uniqueIDs = append(uniqueIDs, id)
		}
	}

	groupDAOs, err := gs.groupStore.GetGroupsByIDs(ctx, uniqueIDs)
	if err != nil {
		logger.Error(ctx, "Failed to get groups by IDs", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	result := make(map[string]*Group, len(groupDAOs))
	for _, dao := range groupDAOs {
		group := convertGroupDAOToGroup(GroupDAO{
			ID:          dao.ID,
			Name:        dao.Name,
			Description: dao.Description,
			OUID:        dao.OUID,
		})
		result[dao.ID] = &group
	}

	return result, nil
}

// GetGroupsByNames retrieves the groups with the given names that an organization unit owns, keyed by
// name, since groups are never shared. A name may resolve to more than one of them; the caller decides
// how to handle that ambiguity. An empty ouID matches groups in every organization unit.
func (gs *groupService) GetGroupsByNames(
	ctx context.Context, names []string, ouID string,
) (map[string][]*Group, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if len(names) == 0 {
		return map[string][]*Group{}, nil
	}

	seen := make(map[string]struct{}, len(names))
	uniqueNames := make([]string, 0, len(names))
	for _, name := range names {
		if _, ok := seen[name]; !ok {
			seen[name] = struct{}{}
			uniqueNames = append(uniqueNames, name)
		}
	}

	groupDAOs, err := gs.groupStore.GetGroupsByNames(ctx, uniqueNames)
	if err != nil {
		logger.Error(ctx, "Failed to get groups by names", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	result := make(map[string][]*Group, len(groupDAOs))
	for _, dao := range groupDAOs {
		if ouID != "" && dao.OUID != ouID {
			continue
		}
		group := convertGroupDAOToGroup(GroupDAO{
			ID:          dao.ID,
			Name:        dao.Name,
			Description: dao.Description,
			OUID:        dao.OUID,
		})
		result[dao.Name] = append(result[dao.Name], &group)
	}

	return result, nil
}

// AddMembersToGroups adds members to multiple groups in a single transaction. All group IDs are
// validated before the transaction begins; a single failure rolls back all assignments.
func (gs *groupService) AddMembersToGroups(
	ctx context.Context,
	members []Member,
	groupIDs []string,
) *tidcommon.ServiceError {
	svcErr := gs.addMembersToGroups(ctx, members, groupIDs)
	// Published once the transaction is over, so a group whose additions were rolled back is never
	// recorded as gaining members.
	for _, groupID := range utils.UniqueStrings(groupIDs) {
		gs.publishMemberEvents(ctx, audit.EventGroupMemberAdd, audit.ActionAdd, groupID, members, svcErr)
	}
	return svcErr
}

// addMembersToGroups adds members to multiple groups in a single transaction without publishing their
// audit events.
func (gs *groupService) addMembersToGroups(
	ctx context.Context,
	members []Member,
	groupIDs []string,
) *tidcommon.ServiceError {
	if len(groupIDs) == 0 || len(members) == 0 {
		return nil
	}
	if svcErr := gs.ValidateGroupIDs(ctx, groupIDs); svcErr != nil {
		return svcErr
	}
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))
	var capturedSvcErr *tidcommon.ServiceError
	err := gs.transactioner.Transact(ctx, func(txCtx context.Context) error {
		for _, gid := range groupIDs {
			if _, svcErr := gs.addGroupMembers(txCtx, gid, members); svcErr != nil {
				capturedSvcErr = svcErr
				return fmt.Errorf("failed to add members to group %s: %s", gid, svcErr.Error.DefaultValue)
			}
		}
		return nil
	})
	if capturedSvcErr != nil {
		return capturedSvcErr
	}
	if err != nil {
		logger.Error(ctx, "Failed to add members to groups", log.Error(err))
		return &tidcommon.InternalServerError
	}
	return nil
}

// refuseManagedGroup refuses a change to a group a control plane deployed, unless the change is the
// managed import's: only a deploy from the control plane changes or removes such a group.
func (gs *groupService) refuseManagedGroup(
	ctx context.Context, groupID string, logger *log.Logger) *tidcommon.ServiceError {
	readOnly, err := managedresource.IsReadOnly(ctx, gs.managed, groupID, managedresource.TypeGroup)
	if err != nil {
		logger.Error(ctx, "Failed to read whether a control plane deployed the group",
			log.String("groupID", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	if readOnly {
		logger.Debug(ctx, "Cannot change a group a control plane deployed", log.String("id", groupID))
		return &ErrorManagedGroup
	}
	return nil
}

// refuseManagedMembers refuses removing a member a control plane deployed to the group, unless the
// managed import removes it. Members added here stay removable, even on a deployed group.
func (gs *groupService) refuseManagedMembers(
	ctx context.Context, groupID string, members []Member, logger *log.Logger) *tidcommon.ServiceError {
	if gs.managed == nil || managedresource.IsManagedImport(ctx) {
		return nil
	}
	keys, err := gs.managed.PartKeys(ctx, managedresource.TypeGroup, groupID, managedresource.PartMember)
	if err != nil {
		logger.Error(ctx, "Failed to read the members a control plane deployed to the group",
			log.String("groupID", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	}
	deployed := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		deployed[key] = struct{}{}
	}
	for _, member := range members {
		if _, ok := deployed[MemberKey(member)]; ok {
			return &ErrorManagedGroupMember
		}
	}
	return nil
}

// MemberKey is how a member of a group is named among the entries a control plane deployed to it.
func MemberKey(member Member) string {
	return string(member.Type) + "/" + member.ID
}

// ParseMemberKey reads a member back from its MemberKey.
func ParseMemberKey(key string) (Member, bool) {
	memberType, memberID, ok := strings.Cut(key, "/")
	if !ok || memberType == "" || memberID == "" {
		return Member{}, false
	}
	return Member{ID: memberID, Type: MemberType(memberType)}, true
}

// markManagedReadOnly reports the listed groups a control plane deployed as read only.
func (gs *groupService) markManagedReadOnly(ctx context.Context, groups []GroupBasic, logger *log.Logger) {
	if err := managedresource.MarkDeployed(ctx, gs.managed, groups,
		func(g *GroupBasic) string { return g.ID }, func(g *GroupBasic) { g.IsReadOnly = true },
		managedresource.TypeGroup); err != nil {
		// The list is still right about everything else, and every write to such a group is refused
		// whatever the list said, so it is served without the flag rather than failed.
		logger.Error(ctx, "Failed to read which groups a control plane deployed", log.Error(err))
	}
}

// AddMemberToExistingGroups adds member to the groups in groupIDs that still exist and whose
// organization unit owns the member or has it shared with it, skipping the rest. Nothing is written
// when groups are declarative-only, since the declarative store holds no writable memberships.
func (gs *groupService) AddMemberToExistingGroups(
	ctx context.Context, member Member, groupIDs []string,
) *tidcommon.ServiceError {
	if len(groupIDs) == 0 || isGroupDeclarativeModeEnabled() {
		return nil
	}
	groups, svcErr := gs.GetGroupsByIDs(ctx, groupIDs)
	if svcErr != nil {
		return svcErr
	}
	entityIDs, memberGroupIDs := splitMemberIDs([]Member{member})
	available := make([]string, 0, len(groups))
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		unavailableIDs, err := gs.findMembersNotAvailableInOU(ctx, groups[id].OUID, entityIDs, memberGroupIDs)
		if err != nil {
			gs.logger.Error(ctx, "Failed to check member organization units", log.Error(err))
			return &tidcommon.InternalServerError
		}
		if len(unavailableIDs) > 0 {
			gs.logger.Debug(ctx, "Skipping group outside the member's organization units", log.String("groupID", id))
			continue
		}
		available = append(available, id)
	}
	if len(available) == 0 {
		return nil
	}
	return gs.AddMembersToGroups(ctx, []Member{member}, available)
}

// GetMemberGroupIDs returns the IDs of the groups the member directly belongs to.
func (gs *groupService) GetMemberGroupIDs(ctx context.Context, member Member) ([]string, *tidcommon.ServiceError) {
	if svcErr := validateMemberTypes([]Member{member}); svcErr != nil {
		return nil, svcErr
	}
	stored := normalizeMembers([]Member{member})[0]
	groupIDs, err := gs.groupStore.GetMemberGroupIDs(ctx, string(stored.Type), stored.ID)
	if err != nil {
		gs.logger.Error(ctx, "Failed to get the member's groups", log.MaskedString("memberID", member.ID),
			log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	return groupIDs, nil
}

// IsDeclarativeOnly reports whether groups are kept only in declarative files, which hold no writable
// memberships.
func (gs *groupService) IsDeclarativeOnly() bool {
	return isGroupDeclarativeModeEnabled()
}

// convertGroupDAOToGroup constructs a Group from a GroupDAO.
func convertGroupDAOToGroup(groupDAO GroupDAO) Group {
	return Group{
		ID:          groupDAO.ID,
		Name:        groupDAO.Name,
		Description: groupDAO.Description,
		OUID:        groupDAO.OUID,
		ProjectID:   groupDAO.ProjectID,
		Members:     groupDAO.Members,
		IsReadOnly:  groupDAO.IsReadOnly,
	}
}

// buildGroupBasic constructs a GroupBasic from a GroupBasicDAO.
func buildGroupBasic(groupDAO GroupBasicDAO) GroupBasic {
	return GroupBasic{
		ID:          groupDAO.ID,
		Name:        groupDAO.Name,
		Description: groupDAO.Description,
		OUID:        groupDAO.OUID,
		ProjectID:   groupDAO.ProjectID,
		IsReadOnly:  groupDAO.IsReadOnly,
	}
}

// populateGroupOUHandles resolves OU handles for a slice of groups in-place.
func (gs *groupService) populateGroupOUHandles(ctx context.Context, groups []GroupBasic, logger *log.Logger) {
	ouIDs := make([]string, 0, len(groups))
	seen := make(map[string]bool, len(groups))
	for _, g := range groups {
		if g.OUID != "" && !seen[g.OUID] {
			ouIDs = append(ouIDs, g.OUID)
			seen[g.OUID] = true
		}
	}

	handleMap, svcErr := gs.ouService.GetOrganizationUnitHandlesByIDs(ctx, ouIDs)
	if svcErr != nil {
		logger.Warn(ctx, "Failed to resolve OU handles for groups, skipping", log.Any("error", svcErr))
		return
	}

	for i := range groups {
		if handle, ok := handleMap[groups[i].OUID]; ok {
			groups[i].OUHandle = handle
		}
	}
}

// resolveGroupOUHandle resolves ou_handle to ou_id on the given groupDeclarativeResource.
// It is a no-op when ou_id is already set or ou_handle is empty.
// Returns a non-nil error when the OU lookup fails.
func resolveGroupOUHandle(
	ctx context.Context,
	grp *groupDeclarativeResource,
	ouService oupkg.OrganizationUnitServiceInterface,
) error {
	if grp.OUID != "" || grp.OUHandle == "" {
		return nil
	}

	ou, svcErr := ouService.GetOrganizationUnitByPath(security.WithRuntimeContext(ctx), grp.OUHandle)
	if svcErr != nil {
		return fmt.Errorf("organization unit with handle %q not found: %v", grp.OUHandle, svcErr)
	}

	grp.OUID = ou.ID
	return nil
}

// validatePaginationParams validates pagination parameters.
func validatePaginationParams(limit, offset int) *tidcommon.ServiceError {
	if limit < 1 || limit > serverconst.MaxPageSize {
		return &ErrorInvalidLimit
	}
	if offset < 0 {
		return &ErrorInvalidOffset
	}
	return nil
}

// GetTransitiveAncestorGroups returns the IDs of every group containing the given group, directly
// or through nesting. A failure is surfaced as an error, never an empty list, since callers read
// an empty ancestor set as "confers nothing".
func (gs *groupService) GetTransitiveAncestorGroups(
	ctx context.Context, groupID string,
) ([]string, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if groupID == "" {
		return nil, &ErrorMissingGroupID
	}

	ancestors, err := resolveTransitiveGroupAncestors(ctx, gs.groupStore, groupID)
	if err != nil {
		logger.Error(ctx, "Failed to resolve transitive ancestor groups",
			log.String("groupID", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}

	return ancestors, nil
}

// GetTransitiveMemberEntities returns the distinct IDs of the non-group members reachable from the
// group, tolerating membership cycles. Each group is read through GetGroupMembers, so the caller's
// access to every nested group is checked.
func (gs *groupService) GetTransitiveMemberEntities(
	ctx context.Context, groupID string,
) ([]string, *tidcommon.ServiceError) {
	entityIDs := []string{}
	seenEntities := map[string]struct{}{}
	visitedGroups := map[string]struct{}{groupID: {}}
	frontier := []string{groupID}

	for depth := 0; depth < maxGroupNestingDepth && len(frontier) > 0; depth++ {
		next := []string{}
		for _, current := range frontier {
			members, svcErr := gs.allGroupMembers(ctx, current)
			if svcErr != nil {
				return nil, svcErr
			}
			for _, member := range members {
				if member.Type == MemberTypeGroup {
					if _, seen := visitedGroups[member.ID]; seen {
						continue
					}
					visitedGroups[member.ID] = struct{}{}
					next = append(next, member.ID)
					continue
				}
				if _, seen := seenEntities[member.ID]; seen {
					continue
				}
				seenEntities[member.ID] = struct{}{}
				entityIDs = append(entityIDs, member.ID)
			}
		}
		frontier = next
	}

	if len(frontier) > 0 {
		return nil, ErrorGroupNestingTooDeep.WithParams(
			map[string]string{"max": strconv.Itoa(maxGroupNestingDepth)})
	}
	return entityIDs, nil
}

// GetDirectGroupMember returns the group's direct member with the given ID, or nil when there is none.
func (gs *groupService) GetDirectGroupMember(ctx context.Context, groupID, memberID string) (
	*Member, *tidcommon.ServiceError) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	if svcErr := gs.checkGroupReadable(ctx, groupID, logger); svcErr != nil {
		return nil, svcErr
	}

	member, err := gs.groupStore.GetGroupMember(ctx, groupID, memberID)
	if err != nil {
		logger.Error(ctx, "Failed to get group member", log.String("groupID", groupID), log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	if member == nil {
		return nil, nil
	}

	// An orphaned entity member is dropped, as a membership listing drops it.
	resolved, svcErr := gs.resolveMembers(ctx, []Member{*member}, false, logger)
	if svcErr != nil || len(resolved) == 0 {
		return nil, svcErr
	}
	return &resolved[0], nil
}

// checkGroupReadable refuses a missing group ID, a group that does not exist, and a group the caller may
// not read.
func (gs *groupService) checkGroupReadable(ctx context.Context, groupID string,
	logger *log.Logger) *tidcommon.ServiceError {
	if groupID == "" {
		return &ErrorMissingGroupID
	}

	existingGroupDAO, err := gs.groupStore.GetGroup(ctx, groupID)
	if err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			logger.Debug(ctx, "Group not found", log.String("id", groupID))
			return &ErrorGroupNotFound
		}
		logger.Error(ctx, "Failed to retrieve group", log.String("id", groupID), log.Error(err))
		return &tidcommon.InternalServerError
	}

	return gs.checkGroupAccess(ctx, security.ActionReadGroup, existingGroupDAO.OUID, groupID)
}

// allGroupMembers returns every direct member of the group, reading all pages.
func (gs *groupService) allGroupMembers(ctx context.Context, groupID string) (
	[]Member, *tidcommon.ServiceError) {
	members := []Member{}
	for offset := 0; ; offset += serverconst.MaxPageSize {
		page, svcErr := gs.GetGroupMembers(ctx, groupID, serverconst.MaxPageSize, offset, false)
		if svcErr != nil {
			return nil, svcErr
		}
		members = append(members, page.Members...)
		if offset+serverconst.MaxPageSize >= page.TotalResults {
			break
		}
	}
	return members, nil
}

// checkGroupAccess performs an authorization check on the group resource against the current caller.
func (gs *groupService) checkGroupAccess(
	ctx context.Context, action security.Action, ouID string, groupID string) *tidcommon.ServiceError {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, loggerComponentName))

	actionCtx := sysauthz.ActionContext{
		ResourceType: security.ResourceTypeGroup,
		OUID:         ouID,
		ResourceID:   groupID,
	}

	hasAccess, err := gs.authzService.IsActionAllowed(ctx, action, &actionCtx)
	if err != nil {
		logger.Error(ctx, "Failed to check authorization", log.String("err", err.Error.DefaultValue))
		return &tidcommon.InternalServerError
	}
	if !hasAccess {
		return &tidcommon.ErrorUnauthorized
	}
	return nil
}

// getAccessibleOUs retrieves the accessible resources for the group.
func (gs *groupService) getAccessibleOUs(
	ctx context.Context, action security.Action) (*sysauthz.AccessibleResources, *tidcommon.ServiceError) {
	accessibleResources, err := gs.authzService.GetAccessibleResources(ctx, action, security.ResourceTypeOU)
	if err != nil {
		return nil, err
	}
	return accessibleResources, nil
}

// validateAndProcessHandlePath validates and processes the handle path.
func (gs *groupService) validateAndProcessHandlePath(handlePath string) *tidcommon.ServiceError {
	trimmedPath := strings.TrimSpace(handlePath)
	if trimmedPath == "" {
		return &ErrorInvalidRequestFormat
	}

	trimmedPath = strings.Trim(trimmedPath, "/")
	if trimmedPath == "" {
		return &ErrorInvalidRequestFormat
	}

	handles := strings.Split(trimmedPath, "/")
	for _, handle := range handles {
		if strings.TrimSpace(handle) == "" {
			return &ErrorInvalidRequestFormat
		}
	}
	return nil
}

// GetResourceDependencies implements resourcedependency.Provider. Group memberships are cleaned up
// via cascade rather than surfaced as blocking usages, so no dependencies are reported here.
func (gs *groupService) GetResourceDependencies(
	_ context.Context, _, _ string) ([]resourcedependency.ResourceDependency, error) {
	return []resourcedependency.ResourceDependency{}, nil
}

// CascadeDeleteDependencies implements resourcedependency.CascadeDeleter. It removes the group
// memberships held by the given principal when that principal is deleted. Only user, app and agent
// principals (stored as entity members) are handled; other resource types have no memberships.
func (gs *groupService) CascadeDeleteDependencies(
	ctx context.Context, resourceType, id string) (int, error) {
	var memberType MemberType
	switch resourceType {
	case resourcedependency.ResourceTypeUser,
		resourcedependency.ResourceTypeApplication,
		resourcedependency.ResourceTypeAgent:
		memberType = memberTypeEntity
	case resourcedependency.ResourceTypeGroup:
		memberType = MemberTypeGroup
	default:
		return 0, nil
	}

	deleted, err := gs.groupStore.DeleteMembershipsByMember(ctx, string(memberType), id)
	if err != nil {
		return 0, err
	}
	return int(deleted), nil
}
