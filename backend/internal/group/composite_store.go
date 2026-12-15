// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package group

import (
	"context"
	"maps"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// compositeGroupStore implements a composite store that combines file-based (immutable) and
// database (mutable) stores.
// - Read operations query both stores and merge results
// - Write operations (Create/Update/Delete) only affect the database store
// - Declarative groups (from YAML files) cannot be modified or deleted
type compositeGroupStore struct {
	fileStore groupStoreInterface
	dbStore   groupStoreInterface
}

// newCompositeGroupStore creates a new composite store backed by both file and database stores.
func newCompositeGroupStore(fileStore, dbStore groupStoreInterface) groupStoreInterface {
	return &compositeGroupStore{
		fileStore: fileStore,
		dbStore:   dbStore,
	}
}

// GetGroupListCount returns the total count of unique groups across both stores.
func (c *compositeGroupStore) GetGroupListCount(ctx context.Context) (int, error) {
	capCount := func(fn func(context.Context) (int, error)) func() (int, error) {
		return func() (int, error) {
			count, err := fn(ctx)
			if err != nil {
				return 0, err
			}
			return min(count, serverconst.MaxCompositeStoreRecords), nil
		}
	}
	groups, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		capCount(c.dbStore.GetGroupListCount),
		capCount(c.fileStore.GetGroupListCount),
		func(count int) ([]GroupBasicDAO, error) { return c.dbStore.GetGroupList(ctx, count, 0) },
		func(count int) ([]GroupBasicDAO, error) { return c.fileStore.GetGroupList(ctx, count, 0) },
		mergeGroupBasicDAOs,
		serverconst.MaxCompositeStoreRecords+1,
		0,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return 0, err
	}
	if limitExceeded {
		return 0, errResultLimitExceededInCompositeMode
	}

	return len(groups), nil
}

// GetGroupList returns a paginated merged list of groups from both stores.
func (c *compositeGroupStore) GetGroupList(ctx context.Context, limit, offset int) ([]GroupBasicDAO, error) {
	return c.mergeGroupLists(ctx, c.dbStore.GetGroupListCount, c.fileStore.GetGroupListCount,
		c.dbStore.GetGroupList, c.fileStore.GetGroupList, limit, offset)
}

// GetGroupListCountOutsideProjects returns the total count of unique groups that belong to no project
// across both stores.
func (c *compositeGroupStore) GetGroupListCountOutsideProjects(ctx context.Context) (int, error) {
	groups, err := c.GetGroupListOutsideProjects(ctx, serverconst.MaxCompositeStoreRecords+1, 0)
	if err != nil {
		return 0, err
	}
	return len(groups), nil
}

// GetGroupListOutsideProjects returns a paginated merged list of the groups that belong to no project from
// both stores.
func (c *compositeGroupStore) GetGroupListOutsideProjects(
	ctx context.Context, limit, offset int,
) ([]GroupBasicDAO, error) {
	return c.mergeGroupLists(ctx, c.dbStore.GetGroupListCountOutsideProjects,
		c.fileStore.GetGroupListCountOutsideProjects, c.dbStore.GetGroupListOutsideProjects,
		c.fileStore.GetGroupListOutsideProjects, limit, offset)
}

// mergeGroupLists merges a page of groups from the given database and file store functions, refusing a
// listing past the composite record limit.
func (c *compositeGroupStore) mergeGroupLists(
	ctx context.Context,
	dbCount, fileCount func(context.Context) (int, error),
	dbList, fileList func(context.Context, int, int) ([]GroupBasicDAO, error),
	limit, offset int,
) ([]GroupBasicDAO, error) {
	capCount := func(fn func(context.Context) (int, error)) func() (int, error) {
		return func() (int, error) {
			count, err := fn(ctx)
			if err != nil {
				return 0, err
			}
			return min(count, serverconst.MaxCompositeStoreRecords), nil
		}
	}
	groups, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		capCount(dbCount),
		capCount(fileCount),
		func(count int) ([]GroupBasicDAO, error) { return dbList(ctx, count, 0) },
		func(count int) ([]GroupBasicDAO, error) { return fileList(ctx, count, 0) },
		mergeGroupBasicDAOs,
		limit,
		offset,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return nil, err
	}
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}
	return groups, nil
}

// GetGroupListCountByOUIDs returns the count of unique groups belonging to any of the given OUs.
func (c *compositeGroupStore) GetGroupListCountByOUIDs(ctx context.Context, ouIDs []string) (int, error) {
	capCount := func(fn func(context.Context, []string) (int, error)) func() (int, error) {
		return func() (int, error) {
			count, err := fn(ctx, ouIDs)
			if err != nil {
				return 0, err
			}
			return min(count, serverconst.MaxCompositeStoreRecords), nil
		}
	}
	groups, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		capCount(c.dbStore.GetGroupListCountByOUIDs),
		capCount(c.fileStore.GetGroupListCountByOUIDs),
		func(count int) ([]GroupBasicDAO, error) {
			return c.dbStore.GetGroupListByOUIDs(ctx, ouIDs, count, 0)
		},
		func(count int) ([]GroupBasicDAO, error) {
			return c.fileStore.GetGroupListByOUIDs(ctx, ouIDs, count, 0)
		},
		mergeGroupBasicDAOs,
		serverconst.MaxCompositeStoreRecords+1,
		0,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return 0, err
	}
	if limitExceeded {
		return 0, errResultLimitExceededInCompositeMode
	}

	return len(groups), nil
}

// GetGroupListByOUIDs returns a paginated merged list of groups belonging to any of the given OUs.
func (c *compositeGroupStore) GetGroupListByOUIDs(
	ctx context.Context, ouIDs []string, limit, offset int,
) ([]GroupBasicDAO, error) {
	capCount := func(fn func(context.Context, []string) (int, error)) func() (int, error) {
		return func() (int, error) {
			count, err := fn(ctx, ouIDs)
			if err != nil {
				return 0, err
			}
			return min(count, serverconst.MaxCompositeStoreRecords), nil
		}
	}
	groups, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		capCount(c.dbStore.GetGroupListCountByOUIDs),
		capCount(c.fileStore.GetGroupListCountByOUIDs),
		func(count int) ([]GroupBasicDAO, error) {
			return c.dbStore.GetGroupListByOUIDs(ctx, ouIDs, count, 0)
		},
		func(count int) ([]GroupBasicDAO, error) {
			return c.fileStore.GetGroupListByOUIDs(ctx, ouIDs, count, 0)
		},
		mergeGroupBasicDAOs,
		limit,
		offset,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return nil, err
	}
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}

	return groups, nil
}

// GetGroupListCountByProject returns the count of the groups of a project across both stores, narrowed to the
// ones the given organization units own when ouIDs is not empty. A group ID is unique across the stores, so
// the counts add up exactly.
func (c *compositeGroupStore) GetGroupListCountByProject(
	ctx context.Context, projectID string, ouIDs []string,
) (int, error) {
	dbCount, err := c.dbStore.GetGroupListCountByProject(ctx, projectID, ouIDs)
	if err != nil {
		return 0, err
	}
	fileCount, err := c.fileStore.GetGroupListCountByProject(ctx, projectID, ouIDs)
	if err != nil {
		return 0, err
	}
	if dbCount+fileCount > serverconst.MaxCompositeStoreRecords {
		return 0, errResultLimitExceededInCompositeMode
	}
	return dbCount + fileCount, nil
}

// GetGroupListByProject retrieves the groups of a project from both stores and merges them, narrowed to the
// ones the given organization units own when ouIDs is not empty.
func (c *compositeGroupStore) GetGroupListByProject(
	ctx context.Context, projectID string, ouIDs []string, limit, offset int,
) ([]GroupBasicDAO, error) {
	groups, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetGroupListCountByProject(ctx, projectID, ouIDs) },
		func() (int, error) { return c.fileStore.GetGroupListCountByProject(ctx, projectID, ouIDs) },
		func(count int) ([]GroupBasicDAO, error) {
			return c.dbStore.GetGroupListByProject(ctx, projectID, ouIDs, count, 0)
		},
		func(count int) ([]GroupBasicDAO, error) {
			return c.fileStore.GetGroupListByProject(ctx, projectID, ouIDs, count, 0)
		},
		mergeGroupBasicDAOs,
		limit,
		offset,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return nil, err
	}
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}
	return groups, nil
}

// CreateGroup creates a group in the database store only.
func (c *compositeGroupStore) CreateGroup(ctx context.Context, group GroupDAO) error {
	return c.dbStore.CreateGroup(ctx, group)
}

// GetGroup retrieves a group from either store, checking the database store first.
func (c *compositeGroupStore) GetGroup(ctx context.Context, id string) (GroupDAO, error) {
	grp, err := declarativeresource.CompositeGetHelper(
		func() (*GroupDAO, error) {
			g, err := c.dbStore.GetGroup(ctx, id)
			return &g, err
		},
		func() (*GroupDAO, error) {
			g, err := c.fileStore.GetGroup(ctx, id)
			return &g, err
		},
		ErrGroupNotFound,
	)
	if grp != nil {
		return *grp, err
	}
	return GroupDAO{}, err
}

// GetGroupMembers returns a paginated merged list of members from both stores.
// DB members take precedence over file-based members with the same ID+Type.
func (c *compositeGroupStore) GetGroupMembers(
	ctx context.Context, groupID string, limit, offset int,
) ([]Member, error) {
	return compositeMergeByID(
		ctx, groupID,
		c.dbStore.GetGroupMemberCount, c.fileStore.GetGroupMemberCount,
		c.dbStore.GetGroupMembers, c.fileStore.GetGroupMembers,
		mergeMembers,
		limit, offset, refuseStoreOverLimit,
	)
}

// GetGroupMemberCount returns the total count of unique members across both stores.
func (c *compositeGroupStore) GetGroupMemberCount(ctx context.Context, groupID string) (int, error) {
	members, err := c.GetGroupMembers(ctx, groupID, serverconst.MaxCompositeStoreRecords+1, 0)
	if err != nil {
		return 0, err
	}
	return len(members), nil
}

// GetGroupMember returns the group's direct member with the given ID from either store, checking the
// database store first.
func (c *compositeGroupStore) GetGroupMember(ctx context.Context, groupID, memberID string) (*Member, error) {
	member, err := c.dbStore.GetGroupMember(ctx, groupID, memberID)
	if err != nil || member != nil {
		return member, err
	}
	return c.fileStore.GetGroupMember(ctx, groupID, memberID)
}

// UpdateGroup updates a group in the database store only.
// Immutability checks are handled at the service layer.
func (c *compositeGroupStore) UpdateGroup(ctx context.Context, group GroupDAO) error {
	return c.dbStore.UpdateGroup(ctx, group)
}

// DeleteGroup deletes a group from the database store only.
// Immutability checks are handled at the service layer.
func (c *compositeGroupStore) DeleteGroup(ctx context.Context, id string) error {
	return c.dbStore.DeleteGroup(ctx, id)
}

// ValidateGroupIDs checks if all provided group IDs exist in either store.
func (c *compositeGroupStore) ValidateGroupIDs(ctx context.Context, groupIDs []string) ([]string, error) {
	dbInvalid, err := c.dbStore.ValidateGroupIDs(ctx, groupIDs)
	if err != nil {
		return nil, err
	}
	if len(dbInvalid) == 0 {
		return []string{}, nil
	}

	// Re-check IDs that the DB store did not find against the file store.
	fileInvalid, err := c.fileStore.ValidateGroupIDs(ctx, dbInvalid)
	if err != nil {
		return nil, err
	}

	return fileInvalid, nil
}

// CheckGroupNameConflictForCreate checks for name conflicts in either store.
func (c *compositeGroupStore) CheckGroupNameConflictForCreate(
	ctx context.Context, name string, oUID string,
) error {
	if err := c.dbStore.CheckGroupNameConflictForCreate(ctx, name, oUID); err != nil {
		return err
	}
	return c.fileStore.CheckGroupNameConflictForCreate(ctx, name, oUID)
}

// CheckGroupNameConflictForUpdate checks for name conflicts excluding a specific ID in either store.
func (c *compositeGroupStore) CheckGroupNameConflictForUpdate(
	ctx context.Context, name string, oUID string, groupID string,
) error {
	if err := c.dbStore.CheckGroupNameConflictForUpdate(ctx, name, oUID, groupID); err != nil {
		return err
	}
	return c.fileStore.CheckGroupNameConflictForUpdate(ctx, name, oUID, groupID)
}

// GetGroupsByOrganizationUnitCount returns the count of groups in the given OU across both stores.
func (c *compositeGroupStore) GetGroupsByOrganizationUnitCount(ctx context.Context, oUID string) (int, error) {
	groups, err := c.GetGroupsByOrganizationUnit(ctx, oUID, serverconst.MaxCompositeStoreRecords+1, 0)
	if err != nil {
		return 0, err
	}
	return len(groups), nil
}

// GetGroupsByOrganizationUnit returns a paginated merged list of groups in the given OU.
func (c *compositeGroupStore) GetGroupsByOrganizationUnit(
	ctx context.Context, oUID string, limit, offset int,
) ([]GroupBasicDAO, error) {
	return compositeMergeByID(
		ctx, oUID,
		c.dbStore.GetGroupsByOrganizationUnitCount, c.fileStore.GetGroupsByOrganizationUnitCount,
		c.dbStore.GetGroupsByOrganizationUnit, c.fileStore.GetGroupsByOrganizationUnit,
		mergeGroupBasicDAOs,
		limit, offset, clampStoreCounts,
	)
}

// storeCountMode says how compositeMergeByID treats a store whose count alone exceeds the composite limit.
type storeCountMode bool

const (
	// clampStoreCounts reads such a store as its first records, for listings that page.
	clampStoreCounts storeCountMode = true
	// refuseStoreOverLimit refuses the read, for reads that must be complete, such as the members a
	// revocation is planned from.
	refuseStoreOverLimit storeCountMode = false
)

// compositeMergeByID runs a paginated merge across the db and file stores keyed by a single ID.
func compositeMergeByID[T any](
	ctx context.Context, id string,
	dbCount, fileCount func(context.Context, string) (int, error),
	dbList, fileList func(context.Context, string, int, int) ([]T, error),
	merge func([]T, []T) []T,
	limit, offset int, countMode storeCountMode,
) ([]T, error) {
	capCount := func(fn func(context.Context, string) (int, error)) func() (int, error) {
		return func() (int, error) {
			count, err := fn(ctx, id)
			if err != nil || countMode == refuseStoreOverLimit {
				return count, err
			}
			return min(count, serverconst.MaxCompositeStoreRecords), nil
		}
	}
	result, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		capCount(dbCount),
		capCount(fileCount),
		func(count int) ([]T, error) { return dbList(ctx, id, count, 0) },
		func(count int) ([]T, error) { return fileList(ctx, id, count, 0) },
		merge,
		limit,
		offset,
		serverconst.MaxCompositeStoreRecords,
	)
	if err != nil {
		return nil, err
	}
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}
	return result, nil
}

// AddGroupMembers adds members to a group in the database store only.
func (c *compositeGroupStore) AddGroupMembers(ctx context.Context, groupID string, members []Member) error {
	return c.dbStore.AddGroupMembers(ctx, groupID, members)
}

// RemoveGroupMembers removes members from a group in the database store only.
func (c *compositeGroupStore) RemoveGroupMembers(ctx context.Context, groupID string, members []Member) error {
	return c.dbStore.RemoveGroupMembers(ctx, groupID, members)
}

// DeleteMembershipsByMember deletes memberships for the member from the database store only.
func (c *compositeGroupStore) DeleteMembershipsByMember(
	ctx context.Context, memberType, memberID string) (int64, error) {
	return c.dbStore.DeleteMembershipsByMember(ctx, memberType, memberID)
}

// GetMemberGroupIDs returns the member's direct group IDs from the database store only, since
// declarative memberships are not writable.
func (c *compositeGroupStore) GetMemberGroupIDs(
	ctx context.Context, memberType, memberID string) ([]string, error) {
	return c.dbStore.GetMemberGroupIDs(ctx, memberType, memberID)
}

// GetGroupsByIDs returns groups matching the given IDs, merged from both stores.
func (c *compositeGroupStore) GetGroupsByIDs(ctx context.Context, groupIDs []string) ([]GroupBasicDAO, error) {
	dbGroups, err := c.dbStore.GetGroupsByIDs(ctx, groupIDs)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(dbGroups))
	for _, g := range dbGroups {
		seen[g.ID] = true
	}

	var missing []string
	for _, id := range groupIDs {
		if !seen[id] {
			missing = append(missing, id)
		}
	}

	if len(missing) == 0 {
		return dbGroups, nil
	}

	fileGroups, err := c.fileStore.GetGroupsByIDs(ctx, missing)
	if err != nil {
		return nil, err
	}

	return append(dbGroups, fileGroups...), nil
}

// GetGroupsByNames returns groups matching the given names from both stores. Unlike GetGroupsByIDs, a
// name is not unique across organization units, so both stores are always queried in full rather than
// stopping once a name is found in one of them.
func (c *compositeGroupStore) GetGroupsByNames(ctx context.Context, names []string) ([]GroupBasicDAO, error) {
	dbGroups, err := c.dbStore.GetGroupsByNames(ctx, names)
	if err != nil {
		return nil, err
	}

	fileGroups, err := c.fileStore.GetGroupsByNames(ctx, names)
	if err != nil {
		return nil, err
	}

	return mergeGroupBasicDAOs(dbGroups, fileGroups), nil
}

// IsGroupDeclarative checks if the group exists in the file-based store.
func (c *compositeGroupStore) IsGroupDeclarative(ctx context.Context, id string) (bool, error) {
	return c.fileStore.IsGroupDeclarative(ctx, id)
}

// IsGroupMemberDeclarative reports whether the member is declared in the file-based store, where it
// cannot be removed. A member added through the API is held by the database store.
func (c *compositeGroupStore) IsGroupMemberDeclarative(ctx context.Context, groupID, memberID string) (bool, error) {
	return c.fileStore.IsGroupMemberDeclarative(ctx, groupID, memberID)
}

// GetTransitiveGroupsForEntity returns all groups an entity belongs to across both stores,
// deduplicating by group ID. DB store covers mutable groups; file store covers declarative ones.
//
// Each store resolves nested group membership only within itself. Mixed-store nesting — a chain
// where a database group is a member of a declarative group or vice versa — is not supported: such
// a chain is only partially resolved because neither store sees the membership edge that crosses
// into the other store. Group nesting chains must stay within a single store.
func (c *compositeGroupStore) GetTransitiveGroupsForEntity(
	ctx context.Context, entityID string,
) ([]providers.EntityGroup, error) {
	dbGroups, err := c.dbStore.GetTransitiveGroupsForEntity(ctx, entityID)
	if err != nil {
		return nil, err
	}

	fileGroups, err := c.fileStore.GetTransitiveGroupsForEntity(ctx, entityID)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(dbGroups))
	result := make([]providers.EntityGroup, 0, len(dbGroups)+len(fileGroups))
	for _, g := range dbGroups {
		result = append(result, g)
		seen[g.ID] = true
	}
	resolvedInDB := maps.Clone(seen)
	for _, g := range fileGroups {
		if !seen[g.ID] {
			result = append(result, g)
			seen[g.ID] = true
		}
	}
	return c.appendDeclarativeGroupsHeldInDB(ctx, entityID, result, seen, resolvedInDB)
}

// appendDeclarativeGroupsHeldInDB adds to result the declarative groups the entity belongs to through a
// database membership, with their ancestors from both stores. Neither store's own lookup finds them: the
// database one needs the group's row, and the file one reads only declared members. resolvedInDB holds the
// groups the database lookup already resolved with their ancestors; a group the file lookup found still
// has its database ancestors resolved here.
func (c *compositeGroupStore) appendDeclarativeGroupsHeldInDB(ctx context.Context, entityID string,
	result []providers.EntityGroup, seen, resolvedInDB map[string]bool) ([]providers.EntityGroup, error) {
	directIDs, err := c.dbStore.GetMemberGroupIDs(ctx, string(memberTypeEntity), entityID)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, id := range directIDs {
		if resolvedInDB[id] {
			continue
		}
		ancestors, err := resolveTransitiveGroupAncestors(ctx, c, id)
		if err != nil {
			return nil, err
		}
		for _, groupID := range append([]string{id}, ancestors...) {
			if !seen[groupID] {
				seen[groupID] = true
				missing = append(missing, groupID)
			}
		}
	}
	if len(missing) == 0 {
		return result, nil
	}
	groups, err := c.GetGroupsByIDs(ctx, missing)
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		result = append(result, providers.EntityGroup{ID: g.ID, Name: g.Name, OUID: g.OUID})
	}
	return result, nil
}

// GetTransitiveAncestorGroups resolves the ancestor chain of a single group, unlike
// GetTransitiveGroupsForEntity resolving a chain that crosses between the two stores.
func (c *compositeGroupStore) GetTransitiveAncestorGroups(
	ctx context.Context, groupID string,
) ([]string, error) {
	return resolveTransitiveGroupAncestors(ctx, c, groupID)
}

// GetDirectGroupParents returns the deduplicated IDs of groups from both stores that directly
// contain any of the given groups. Unioning at every level is what lets a caller resolve
// mixed-store nesting, which GetTransitiveGroupsForEntity cannot do.
func (c *compositeGroupStore) GetDirectGroupParents(
	ctx context.Context, groupIDs []string,
) ([]string, error) {
	dbParents, err := c.dbStore.GetDirectGroupParents(ctx, groupIDs)
	if err != nil {
		return nil, err
	}

	fileParents, err := c.fileStore.GetDirectGroupParents(ctx, groupIDs)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]bool, len(dbParents)+len(fileParents))
	parents := make([]string, 0, len(dbParents)+len(fileParents))
	for _, id := range append(dbParents, fileParents...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		parents = append(parents, id)
	}
	return parents, nil
}

// mergeMembers deduplicates and merges members from database and file stores.
// Database members take precedence over file-based members with the same ID and type.
func mergeMembers(dbMembers, fileMembers []Member) []Member {
	seen := make(map[string]bool, len(dbMembers))
	result := make([]Member, 0, len(dbMembers)+len(fileMembers))

	for _, m := range dbMembers {
		key := string(m.Type) + ":" + m.ID
		result = append(result, m)
		seen[key] = true
	}

	for _, m := range fileMembers {
		key := string(m.Type) + ":" + m.ID
		if !seen[key] {
			result = append(result, m)
			seen[key] = true
		}
	}

	return result
}

// mergeGroupBasicDAOs deduplicates and merges groups from database and file stores.
// Database groups take precedence over file-based groups with the same ID.
func mergeGroupBasicDAOs(dbGroups, fileGroups []GroupBasicDAO) []GroupBasicDAO {
	seen := make(map[string]bool, len(dbGroups))
	result := make([]GroupBasicDAO, 0, len(dbGroups)+len(fileGroups))

	for i := range dbGroups {
		dbGroups[i].IsReadOnly = false
		result = append(result, dbGroups[i])
		seen[dbGroups[i].ID] = true
	}

	for i := range fileGroups {
		if !seen[fileGroups[i].ID] {
			fileGroups[i].IsReadOnly = true
			result = append(result, fileGroups[i])
			seen[fileGroups[i].ID] = true
		}
	}

	return result
}
