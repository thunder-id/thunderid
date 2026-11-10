// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"context"
	"fmt"
	"time"

	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const storeLoggerComponentName = "GroupStore"

var buildBulkGroupExistsQueryFunc = buildBulkGroupExistsQuery

// groupStoreInterface defines the interface for group store operations.
type groupStoreInterface interface {
	GetGroupListCount(ctx context.Context) (int, error)
	GetGroupList(ctx context.Context, limit, offset int) ([]GroupBasicDAO, error)
	GetGroupListCountOutsideProjects(ctx context.Context) (int, error)
	GetGroupListOutsideProjects(ctx context.Context, limit, offset int) ([]GroupBasicDAO, error)
	GetGroupListCountByOUIDs(ctx context.Context, ouIDs []string) (int, error)
	GetGroupListByOUIDs(ctx context.Context, ouIDs []string, limit, offset int) ([]GroupBasicDAO, error)
	GetGroupListCountByProject(ctx context.Context, projectID string, ouIDs []string) (int, error)
	GetGroupListByProject(ctx context.Context, projectID string, ouIDs []string, limit, offset int) (
		[]GroupBasicDAO, error)
	CreateGroup(ctx context.Context, group GroupDAO) error
	GetGroup(ctx context.Context, id string) (GroupDAO, error)
	GetGroupMembers(ctx context.Context, groupID string, limit, offset int) ([]Member, error)
	GetGroupMemberCount(ctx context.Context, groupID string) (int, error)
	GetGroupMember(ctx context.Context, groupID, memberID string) (*Member, error)
	UpdateGroup(ctx context.Context, group GroupDAO) error
	DeleteGroup(ctx context.Context, id string) error
	ValidateGroupIDs(ctx context.Context, groupIDs []string) ([]string, error)
	CheckGroupNameConflictForCreate(ctx context.Context, name string, oUID string) error
	CheckGroupNameConflictForUpdate(ctx context.Context, name string, oUID string, groupID string) error
	GetGroupsByOrganizationUnitCount(ctx context.Context, oUID string) (int, error)
	GetGroupsByOrganizationUnit(
		ctx context.Context, oUID string, limit, offset int) ([]GroupBasicDAO, error)
	AddGroupMembers(ctx context.Context, groupID string, members []Member) error
	RemoveGroupMembers(ctx context.Context, groupID string, members []Member) error
	DeleteMembershipsByMember(ctx context.Context, memberType, memberID string) (int64, error)
	GetMemberGroupIDs(ctx context.Context, memberType, memberID string) ([]string, error)
	GetGroupsByIDs(ctx context.Context, groupIDs []string) ([]GroupBasicDAO, error)
	GetGroupsByNames(ctx context.Context, names []string) ([]GroupBasicDAO, error)
	IsGroupDeclarative(ctx context.Context, id string) (bool, error)
	IsGroupMemberDeclarative(ctx context.Context, groupID, memberID string) (bool, error)
	GetTransitiveGroupsForEntity(ctx context.Context, entityID string) ([]providers.EntityGroup, error)
	GetTransitiveAncestorGroups(ctx context.Context, groupID string) ([]string, error)
	GetDirectGroupParents(ctx context.Context, groupIDs []string) ([]string, error)
}

// maxGroupNestingDepth bounds a walk through group nesting, up or down, so a pathologically deep chain
// cannot turn an authorization check into an unbounded sequence of queries. Cycles are handled by the visited set.
const maxGroupNestingDepth = 32

// resolveTransitiveGroupAncestors returns the IDs of all groups containing groupID, directly or
// through further nesting. groupID itself is excluded.
//
// The walk proceeds one level at a time so the composite store can union both stores at each hop,
// which is what makes a nesting chain that crosses the database and declarative stores resolvable.
// The result must be complete, since callers rely on it for an authorization decision.
func resolveTransitiveGroupAncestors(
	ctx context.Context, store groupStoreInterface, groupID string,
) ([]string, error) {
	visited := map[string]bool{groupID: true}
	ancestors := make([]string, 0)
	frontier := []string{groupID}

	for depth := 0; depth < maxGroupNestingDepth && len(frontier) > 0; depth++ {
		parents, err := store.GetDirectGroupParents(ctx, frontier)
		if err != nil {
			return nil, fmt.Errorf("failed to resolve group ancestors: %w", err)
		}

		next := make([]string, 0, len(parents))
		for _, parentID := range parents {
			if visited[parentID] {
				continue
			}
			visited[parentID] = true
			ancestors = append(ancestors, parentID)
			next = append(next, parentID)
		}
		frontier = next
	}

	if len(frontier) > 0 {
		return nil, fmt.Errorf("group nesting exceeds the maximum supported depth of %d",
			maxGroupNestingDepth)
	}

	return ancestors, nil
}

// groupStore is the default implementation of groupStoreInterface.
type groupStore struct {
	dbProvider provider.DBProviderInterface
}

// newGroupStore creates a new instance of groupStore.
func newGroupStore() groupStoreInterface {
	return &groupStore{
		dbProvider: provider.GetDBProvider(),
	}
}

// scope returns the deployment id this request acts for, falling back to the configured
// identifier for a context that never passed through the edge.
func (s *groupStore) scope(ctx context.Context) string {
	return deployment.Resolve(ctx)
}

// GetGroupListCount retrieves the total count of root groups.
func (s *groupStore) GetGroupListCount(ctx context.Context) (int, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	countResults, err := dbClient.QueryContext(ctx, QueryGetGroupListCount, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute group list count query: %w", err)
	}

	var totalCount int
	if len(countResults) > 0 {
		if total, ok := countResults[0]["total"].(int64); ok {
			totalCount = int(total)
		}
	}

	return totalCount, nil
}

// GetGroupList retrieves root groups.
func (s *groupStore) GetGroupList(ctx context.Context, limit, offset int) ([]GroupBasicDAO, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, QueryGetGroupList, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute group list query: %w", err)
	}

	groups := make([]GroupBasicDAO, 0)
	for _, row := range results {
		group, err := buildGroupFromResultRow(row)
		if err != nil {
			return nil, fmt.Errorf("failed to build group from result row: %w", err)
		}

		groupBasic := GroupBasicDAO{
			ID:          group.ID,
			Name:        group.Name,
			Description: group.Description,
			OUID:        group.OUID,
			ProjectID:   group.ProjectID,
		}

		groups = append(groups, groupBasic)
	}

	return groups, nil
}

// GetGroupListCountOutsideProjects retrieves the total count of groups that belong to no project.
func (s *groupStore) GetGroupListCountOutsideProjects(ctx context.Context) (int, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	countResults, err := dbClient.QueryContext(ctx, QueryGetGroupListCountOutsideProjects, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to execute group list count outside projects query: %w", err)
	}

	var totalCount int
	if len(countResults) > 0 {
		if total, ok := countResults[0]["total"].(int64); ok {
			totalCount = int(total)
		}
	}

	return totalCount, nil
}

// GetGroupListOutsideProjects retrieves the groups that belong to no project with pagination.
func (s *groupStore) GetGroupListOutsideProjects(ctx context.Context, limit, offset int) ([]GroupBasicDAO, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}
	results, err := dbClient.QueryContext(ctx, QueryGetGroupListOutsideProjects, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to execute group list outside projects query: %w", err)
	}

	groups := make([]GroupBasicDAO, 0, len(results))
	for _, row := range results {
		group, err := buildGroupFromResultRow(row)
		if err != nil {
			return nil, fmt.Errorf("failed to build group from result row: %w", err)
		}
		groups = append(groups, GroupBasicDAO{
			ID:          group.ID,
			Name:        group.Name,
			Description: group.Description,
			OUID:        group.OUID,
			ProjectID:   group.ProjectID,
		})
	}

	return groups, nil
}

// GetGroupListCountByOUIDs retrieves the total count of groups belonging to a set of OUs.
func (s *groupStore) GetGroupListCountByOUIDs(ctx context.Context, ouIDs []string) (int, error) {
	if len(ouIDs) == 0 {
		return 0, nil
	}

	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client for counter query: %w", err)
	}

	query, args := buildGetGroupsCountByOUIDsQuery(ouIDs, s.scope(ctx))

	var count int
	countResults, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}

	if len(countResults) > 0 {
		if countVal, ok := countResults[0]["total"].(int64); ok {
			count = int(countVal)
		} else if countVal, ok := countResults[0]["total"].(float64); ok { // sqlite count result type
			count = int(countVal)
		}
	}

	return count, nil
}

// GetGroupListByOUIDs retrieves groups belonging to a set of OUs with pagination.
func (s *groupStore) GetGroupListByOUIDs(
	ctx context.Context, ouIDs []string, limit, offset int) ([]GroupBasicDAO, error) {
	if len(ouIDs) == 0 {
		return []GroupBasicDAO{}, nil
	}

	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client for query: %w", err)
	}
	query, args := buildGetGroupsByOUIDsQuery(ouIDs, limit, offset, s.scope(ctx))

	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	groups := make([]GroupBasicDAO, 0, len(results))
	for _, row := range results {
		group, err := buildGroupFromResultRow(row)
		if err != nil {
			return nil, fmt.Errorf("failed to build group from result row: %w", err)
		}

		groupBasic := GroupBasicDAO{
			ID:          group.ID,
			Name:        group.Name,
			Description: group.Description,
			OUID:        group.OUID,
			ProjectID:   group.ProjectID,
		}

		groups = append(groups, groupBasic)
	}

	return groups, nil
}

// GetGroupListCountByProject retrieves the total count of the groups of a project, narrowed to the ones the
// given organization units own when ouIDs is not empty.
func (s *groupStore) GetGroupListCountByProject(ctx context.Context, projectID string, ouIDs []string) (int, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client for counter query: %w", err)
	}

	query, args := buildGetGroupsCountByProjectQuery(projectID, ouIDs, s.scope(ctx))
	countResults, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}

	var count int
	if len(countResults) > 0 {
		if countVal, ok := countResults[0]["total"].(int64); ok {
			count = int(countVal)
		} else if countVal, ok := countResults[0]["total"].(float64); ok { // sqlite count result type
			count = int(countVal)
		}
	}
	return count, nil
}

// GetGroupListByProject retrieves the groups of a project with pagination, narrowed to the ones the given
// organization units own when ouIDs is not empty.
func (s *groupStore) GetGroupListByProject(
	ctx context.Context, projectID string, ouIDs []string, limit, offset int) ([]GroupBasicDAO, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client for query: %w", err)
	}

	query, args := buildGetGroupsByProjectQuery(projectID, ouIDs, limit, offset, s.scope(ctx))
	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	groups := make([]GroupBasicDAO, 0, len(results))
	for _, row := range results {
		group, err := buildGroupFromResultRow(row)
		if err != nil {
			return nil, fmt.Errorf("failed to build group from result row: %w", err)
		}
		groups = append(groups, GroupBasicDAO{
			ID:          group.ID,
			Name:        group.Name,
			Description: group.Description,
			OUID:        group.OUID,
			ProjectID:   group.ProjectID,
		})
	}
	return groups, nil
}

// CreateGroup adds a new group record to the database.
func (s *groupStore) CreateGroup(ctx context.Context, group GroupDAO) error {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	now := time.Now().UTC()
	_, err = dbClient.ExecuteContext(
		ctx,
		QueryCreateGroup,
		group.ID,
		group.OUID,
		nullableString(group.ProjectID),
		group.Name,
		group.Description,
		s.scope(ctx),
		now,
		now,
	)
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	err = addMembersToGroup(ctx, dbClient, group.ID, group.Members, s.scope(ctx))
	if err != nil {
		return err
	}

	return nil
}

// GetGroup retrieves a group by its id.
func (s *groupStore) GetGroup(ctx context.Context, id string) (GroupDAO, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return GroupDAO{}, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, QueryGetGroupByID, id, s.scope(ctx))
	if err != nil {
		return GroupDAO{}, fmt.Errorf("failed to execute query: %w", err)
	}

	if len(results) == 0 {
		return GroupDAO{}, ErrGroupNotFound
	}

	if len(results) != 1 {
		return GroupDAO{}, fmt.Errorf("unexpected number of results: %d", len(results))
	}

	row := results[0]
	group, err := buildGroupFromResultRow(row)
	if err != nil {
		return GroupDAO{}, err
	}

	return group, nil
}

// GetGroupMembers retrieves members of a group with pagination.
func (s *groupStore) GetGroupMembers(ctx context.Context, groupID string, limit, offset int) ([]Member, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, QueryGetGroupMembers, groupID, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get group members: %w", err)
	}

	members := make([]Member, 0)
	for _, row := range results {
		if memberID, ok := row["member_id"].(string); ok {
			if memberType, ok := row["member_type"].(string); ok {
				members = append(members, Member{
					ID:   memberID,
					Type: MemberType(memberType),
				})
			}
		}
	}

	return members, nil
}

// GetGroupMemberCount retrieves the total count of members in a group.
func (s *groupStore) GetGroupMemberCount(ctx context.Context, groupID string) (int, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	countResults, err := dbClient.QueryContext(ctx, QueryGetGroupMemberCount, groupID, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to get group member count: %w", err)
	}

	if len(countResults) == 0 {
		return 0, nil
	}

	if count, ok := countResults[0]["total"].(int64); ok {
		return int(count), nil
	}

	return 0, nil
}

// GetGroupMember retrieves the group's direct member with the given ID, or nil when there is none.
func (s *groupStore) GetGroupMember(ctx context.Context, groupID, memberID string) (*Member, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, QueryGetGroupMember, groupID, memberID, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get group member: %w", err)
	}

	for _, row := range results {
		id, idOK := row["member_id"].(string)
		memberType, typeOK := row["member_type"].(string)
		if idOK && typeOK {
			return &Member{ID: id, Type: MemberType(memberType)}, nil
		}
	}
	return nil, nil
}

// UpdateGroup updates an existing group.
func (s *groupStore) UpdateGroup(ctx context.Context, group GroupDAO) error {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	resultRows, err := dbClient.ExecuteContext(
		ctx,
		QueryUpdateGroup,
		group.ID,
		group.OUID,
		nullableString(group.ProjectID),
		group.Name,
		group.Description,
		time.Now().UTC(),
		s.scope(ctx),
	)
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	if resultRows == 0 {
		return ErrGroupNotFound
	}

	return nil
}

// DeleteGroup deletes a group.
func (s *groupStore) DeleteGroup(ctx context.Context, id string) error {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, storeLoggerComponentName))

	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	_, err = dbClient.ExecuteContext(ctx, QueryDeleteGroupMembers, id, s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to delete group members: %w", err)
	}

	result, err := dbClient.ExecuteContext(ctx, QueryDeleteGroup, id, s.scope(ctx))
	if err != nil {
		return fmt.Errorf("failed to execute query: %w", err)
	}

	if result == 0 {
		logger.Debug(ctx, "Group not found with id: "+id)
	}

	return nil
}

// ValidateGroupIDs checks if all provided group IDs exist.
func (s *groupStore) ValidateGroupIDs(ctx context.Context, groupIDs []string) ([]string, error) {
	if len(groupIDs) == 0 {
		return []string{}, nil
	}

	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	query, args, err := buildBulkGroupExistsQueryFunc(groupIDs, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to build bulk group exists query: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to execute query: %w", err)
	}

	existingGroupIDs := make(map[string]bool)
	for _, row := range results {
		if groupID, ok := row["id"].(string); ok {
			existingGroupIDs[groupID] = true
		}
	}

	var invalidGroupIDs []string
	for _, groupID := range groupIDs {
		if !existingGroupIDs[groupID] {
			invalidGroupIDs = append(invalidGroupIDs, groupID)
		}
	}

	return invalidGroupIDs, nil
}

// CheckGroupNameConflictForCreate checks if the new group name conflicts with existing groups
// in the same organization unit.
func (s *groupStore) CheckGroupNameConflictForCreate(
	ctx context.Context, name string, oUID string) error {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	return checkGroupNameConflictForCreate(ctx, dbClient, name, oUID, s.scope(ctx))
}

// CheckGroupNameConflictForUpdate checks if the new group name conflicts with other groups
// in the same organization unit.
func (s *groupStore) CheckGroupNameConflictForUpdate(
	ctx context.Context, name string, oUID string, groupID string) error {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	return checkGroupNameConflictForUpdate(ctx, dbClient, name, oUID, groupID, s.scope(ctx))
}

// GetGroupsByOrganizationUnitCount retrieves the total count of groups in a specific organization unit.
func (s *groupStore) GetGroupsByOrganizationUnitCount(ctx context.Context, oUID string) (int, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	countResults, err := dbClient.QueryContext(
		ctx, QueryGetGroupsByOrganizationUnitCount, oUID, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to get group count by organization unit: %w", err)
	}

	if len(countResults) == 0 {
		return 0, nil
	}

	if count, ok := countResults[0]["total"].(int64); ok {
		return int(count), nil
	}

	return 0, fmt.Errorf("unexpected response format for group count")
}

// GetGroupsByOrganizationUnit retrieves a list of groups in a specific organization unit with pagination.
func (s *groupStore) GetGroupsByOrganizationUnit(
	ctx context.Context, oUID string, limit, offset int,
) ([]GroupBasicDAO, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(
		ctx, QueryGetGroupsByOrganizationUnit, oUID, limit, offset, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get groups by organization unit: %w", err)
	}

	groups := make([]GroupBasicDAO, 0, len(results))
	for _, result := range results {
		group, err := buildGroupFromResultRow(result)
		if err != nil {
			return nil, fmt.Errorf("failed to build group from result row: %w", err)
		}

		groups = append(groups, GroupBasicDAO{
			ID:          group.ID,
			OUID:        group.OUID,
			ProjectID:   group.ProjectID,
			Name:        group.Name,
			Description: group.Description,
		})
	}

	return groups, nil
}

// AddGroupMembers adds members to a group.
func (s *groupStore) AddGroupMembers(ctx context.Context, groupID string, members []Member) error {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	return addMembersToGroup(ctx, dbClient, groupID, members, s.scope(ctx))
}

// RemoveGroupMembers removes members from a group.
func (s *groupStore) RemoveGroupMembers(ctx context.Context, groupID string, members []Member) error {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return fmt.Errorf("failed to get database client: %w", err)
	}

	for _, member := range members {
		_, err := dbClient.ExecuteContext(
			ctx, QueryDeleteGroupMember,
			groupID, member.Type, member.ID, s.scope(ctx),
		)
		if err != nil {
			return fmt.Errorf("failed to remove member from group: %w", err)
		}
	}

	return nil
}

// DeleteMembershipsByMember deletes all group memberships held by a given member principal across
// groups, returning the number removed.
func (s *groupStore) DeleteMembershipsByMember(
	ctx context.Context, memberType, memberID string) (int64, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return 0, fmt.Errorf("failed to get database client: %w", err)
	}

	rowsAffected, err := dbClient.ExecuteContext(
		ctx, QueryDeleteGroupMembershipsByMember, memberType, memberID, s.scope(ctx))
	if err != nil {
		return 0, fmt.Errorf("failed to delete memberships for member: %w", err)
	}
	return rowsAffected, nil
}

// GetMemberGroupIDs returns the IDs of the groups a member directly belongs to.
func (s *groupStore) GetMemberGroupIDs(ctx context.Context, memberType, memberID string) ([]string, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, QueryGetMemberGroupIDs, memberType, memberID, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get member groups: %w", err)
	}

	groupIDs := make([]string, 0, len(results))
	for _, row := range results {
		groupID, ok := row["group_id"].(string)
		if !ok {
			return nil, fmt.Errorf("failed to parse group_id as string")
		}
		groupIDs = append(groupIDs, groupID)
	}
	return groupIDs, nil
}

// GetGroupsByIDs retrieves groups by a list of IDs.
func (s *groupStore) GetGroupsByIDs(ctx context.Context, groupIDs []string) ([]GroupBasicDAO, error) {
	return s.getGroupsInBatches(ctx, groupIDs, buildGetGroupsByIDsQuery)
}

// GetGroupsByNames retrieves groups by a list of names, regardless of organization unit.
func (s *groupStore) GetGroupsByNames(ctx context.Context, names []string) ([]GroupBasicDAO, error) {
	return s.getGroupsInBatches(ctx, names, buildGetGroupsByNamesQuery)
}

// getGroupsInBatches runs buildQuery over values in chunks of batchSize, collecting every matching
// group. Shared by GetGroupsByIDs and GetGroupsByNames, which differ only in which query they build.
func (s *groupStore) getGroupsInBatches(
	ctx context.Context, values []string,
	buildQuery func(chunk []string, deploymentID string) (dbmodel.DBQuery, []interface{}, error),
) ([]GroupBasicDAO, error) {
	const batchSize = 100

	if len(values) == 0 {
		return []GroupBasicDAO{}, nil
	}

	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	groups := make([]GroupBasicDAO, 0, len(values))

	for start := 0; start < len(values); start += batchSize {
		end := start + batchSize
		if end > len(values) {
			end = len(values)
		}
		chunk := values[start:end]

		query, args, err := buildQuery(chunk, s.scope(ctx))
		if err != nil {
			return nil, fmt.Errorf("failed to build query: %w", err)
		}

		results, err := dbClient.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("failed to execute query: %w", err)
		}

		for _, row := range results {
			group, err := buildGroupFromResultRow(row)
			if err != nil {
				return nil, fmt.Errorf("failed to build group from result row: %w", err)
			}
			groups = append(groups, GroupBasicDAO{
				ID:          group.ID,
				Name:        group.Name,
				Description: group.Description,
				OUID:        group.OUID,
				ProjectID:   group.ProjectID,
			})
		}
	}

	return groups, nil
}

// IsGroupDeclarative returns false for the database store — database groups are never declarative.
func (s *groupStore) IsGroupDeclarative(ctx context.Context, id string) (bool, error) {
	return false, nil
}

// IsGroupMemberDeclarative returns false for the database store: its memberships are never declared.
func (s *groupStore) IsGroupMemberDeclarative(ctx context.Context, groupID, memberID string) (bool, error) {
	return false, nil
}

// GetTransitiveGroupsForEntity retrieves all groups an entity belongs to, including groups
// inherited through nested group membership, using a recursive CTE.
func (s *groupStore) GetTransitiveGroupsForEntity(
	ctx context.Context, entityID string,
) ([]providers.EntityGroup, error) {
	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	results, err := dbClient.QueryContext(ctx, QueryGetTransitiveGroupsForMember, entityID, s.scope(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get transitive groups for entity: %w", err)
	}

	groups := make([]providers.EntityGroup, 0, len(results))
	for _, row := range results {
		groupID, ok := row["id"].(string)
		if !ok {
			return nil, fmt.Errorf("failed to parse group id as string")
		}
		name, ok := row["name"].(string)
		if !ok {
			return nil, fmt.Errorf("failed to parse group name as string")
		}
		ouID, ok := row["ou_id"].(string)
		if !ok {
			return nil, fmt.Errorf("failed to parse group ou_id as string")
		}
		groups = append(groups, providers.EntityGroup{ID: groupID, Name: name, OUID: ouID})
	}
	return groups, nil
}

// GetTransitiveAncestorGroups resolves the ancestor chain of a single group.
func (s *groupStore) GetTransitiveAncestorGroups(ctx context.Context, groupID string) ([]string, error) {
	return resolveTransitiveGroupAncestors(ctx, s, groupID)
}

// GetDirectGroupParents retrieves the IDs of database groups directly containing any of the given
// groups.
func (s *groupStore) GetDirectGroupParents(ctx context.Context, groupIDs []string) ([]string, error) {
	if len(groupIDs) == 0 {
		return []string{}, nil
	}

	dbClient, err := s.dbProvider.GetEntityDBClient()
	if err != nil {
		return nil, fmt.Errorf("failed to get database client: %w", err)
	}

	query, args := buildGetDirectGroupParentsQuery(groupIDs, s.scope(ctx))
	results, err := dbClient.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get direct group parents: %w", err)
	}

	parents := make([]string, 0, len(results))
	for _, row := range results {
		parentID, ok := row["group_id"].(string)
		if !ok {
			return nil, fmt.Errorf("failed to parse group_id as string")
		}
		parents = append(parents, parentID)
	}
	return parents, nil
}

// buildGroupFromResultRow constructs a GroupDAO from a database result row.
func buildGroupFromResultRow(row map[string]interface{}) (GroupDAO, error) {
	groupID, ok := row["id"].(string)
	if !ok {
		return GroupDAO{}, fmt.Errorf("failed to parse id as string")
	}

	name, ok := row["name"].(string)
	if !ok {
		return GroupDAO{}, fmt.Errorf("failed to parse name as string")
	}

	description, ok := row["description"].(string)
	if !ok {
		return GroupDAO{}, fmt.Errorf("failed to parse description as string")
	}

	ouID, ok := row["ou_id"].(string)
	if !ok {
		return GroupDAO{}, fmt.Errorf("failed to parse ou_id as string")
	}

	// A group in no project has no project ID.
	projectID, _ := row["project_id"].(string)

	group := GroupDAO{
		ID:          groupID,
		Name:        name,
		Description: description,
		OUID:        ouID,
		ProjectID:   projectID,
	}

	return group, nil
}

// nullableString stores an empty value as NULL.
func nullableString(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

// addMembersToGroup adds a list of members to a group.
func addMembersToGroup(
	ctx context.Context,
	dbClient provider.DBClientInterface,
	groupID string,
	members []Member,
	deploymentID string,
) error {
	now := time.Now().UTC()
	for _, member := range members {
		_, err := dbClient.ExecuteContext(
			ctx, QueryAddMemberToGroup, groupID, member.Type, member.ID, deploymentID, now, now)
		if err != nil {
			return fmt.Errorf("failed to add member to group: %w", err)
		}
	}
	return nil
}

// checkGroupNameConflictForCreate checks if the new group name conflicts with existing groups
// in the same organization unit.
func checkGroupNameConflictForCreate(
	ctx context.Context,
	dbClient provider.DBClientInterface,
	name string,
	oUID string,
	deploymentID string,
) error {
	var results []map[string]interface{}
	var err error

	results, err = dbClient.QueryContext(ctx, QueryCheckGroupNameConflict, name, oUID, deploymentID)

	if err != nil {
		return fmt.Errorf("failed to check group name conflict: %w", err)
	}

	if len(results) > 0 {
		if count, ok := results[0]["count"].(int64); ok && count > 0 {
			return ErrGroupNameConflict
		}
	}

	return nil
}

// checkGroupNameConflictForUpdate checks if the new group name conflicts with other groups
// in the same organization unit.
func checkGroupNameConflictForUpdate(
	ctx context.Context,
	dbClient provider.DBClientInterface,
	name string,
	oUID string,
	groupID string,
	deploymentID string,
) error {
	var results []map[string]interface{}
	var err error

	results, err = dbClient.QueryContext(
		ctx, QueryCheckGroupNameConflictForUpdate, name, oUID, groupID, deploymentID)

	if err != nil {
		return fmt.Errorf("failed to check group name conflict: %w", err)
	}

	if len(results) > 0 {
		if count, ok := results[0]["count"].(int64); ok && count > 0 {
			return ErrGroupNameConflict
		}
	}

	return nil
}
