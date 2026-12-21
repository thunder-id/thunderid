// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// entityCompositeStore implements a composite store that combines file-based (immutable) and
// database (mutable) stores.
type entityCompositeStore struct {
	fileStore entityStoreInterface
	dbStore   entityStoreInterface
}

// newEntityCompositeStore creates a new composite store with both file-based and database stores.
func newEntityCompositeStore(fileStore, dbStore entityStoreInterface) *entityCompositeStore {
	return &entityCompositeStore{
		fileStore: fileStore,
		dbStore:   dbStore,
	}
}

// CreateEntity creates a new entity in the database store only.
func (c *entityCompositeStore) CreateEntity(ctx context.Context, entity providers.Entity,
	credentials json.RawMessage, systemCredentials json.RawMessage) error {
	return c.dbStore.CreateEntity(ctx, entity, credentials, systemCredentials)
}

// GetEntity retrieves an entity by ID from either store (DB first, then file fallback).
func (c *entityCompositeStore) GetEntity(ctx context.Context, id string) (providers.Entity, error) {
	return declarativeresource.CompositeGetHelper(
		func() (providers.Entity, error) { return c.dbStore.GetEntity(ctx, id) },
		func() (providers.Entity, error) {
			entity, err := c.fileStore.GetEntity(ctx, id)
			if err != nil {
				return providers.Entity{}, err
			}
			entity.IsReadOnly = true
			return entity, nil
		},
		ErrEntityNotFound,
	)
}

// GetEntityWithCredentials retrieves an entity with credentials from either store.
func (c *entityCompositeStore) GetEntityWithCredentials(ctx context.Context, id string) (
	*entityWithCredentials, error) {
	result, err := c.dbStore.GetEntityWithCredentials(ctx, id)
	if err == nil {
		return result, nil
	}
	if !errors.Is(err, ErrEntityNotFound) {
		return nil, err
	}

	result, err = c.fileStore.GetEntityWithCredentials(ctx, id)
	if err != nil {
		return nil, err
	}
	result.Entity.IsReadOnly = true
	return result, nil
}

// UpdateEntity fully updates an entity in the database store only.
func (c *entityCompositeStore) UpdateEntity(ctx context.Context, entity *providers.Entity) error {
	return c.dbStore.UpdateEntity(ctx, entity)
}

// UpdateAttributes updates only the schema attributes in the database store only.
func (c *entityCompositeStore) UpdateAttributes(
	ctx context.Context, entityID string, attributes json.RawMessage) error {
	return c.dbStore.UpdateAttributes(ctx, entityID, attributes)
}

// UpdateSystemAttributes updates system attributes in the database store only.
func (c *entityCompositeStore) UpdateSystemAttributes(ctx context.Context, entityID string,
	attrs json.RawMessage) error {
	return c.dbStore.UpdateSystemAttributes(ctx, entityID, attrs)
}

// UpdateOwnership updates the organization unit and project in the database store only.
func (c *entityCompositeStore) UpdateOwnership(ctx context.Context, entityID, ouID, projectID string) error {
	return c.dbStore.UpdateOwnership(ctx, entityID, ouID, projectID)
}

// UpdateCredentials updates credentials in the database store only.
func (c *entityCompositeStore) UpdateCredentials(ctx context.Context, entityID string,
	creds json.RawMessage) error {
	return c.dbStore.UpdateCredentials(ctx, entityID, creds)
}

// UpdateSystemCredentials updates system credentials in the database store only.
func (c *entityCompositeStore) UpdateSystemCredentials(ctx context.Context, entityID string,
	creds json.RawMessage) error {
	return c.dbStore.UpdateSystemCredentials(ctx, entityID, creds)
}

// DeleteEntity deletes an entity from the database store only.
func (c *entityCompositeStore) DeleteEntity(ctx context.Context, id string) error {
	return c.dbStore.DeleteEntity(ctx, id)
}

// LockEntity locks an entity in the database store only.
func (c *entityCompositeStore) LockEntity(ctx context.Context, id string) (providers.Entity, error) {
	return c.dbStore.LockEntity(ctx, id)
}

// LockEntityWithCredentials locks an entity in the database store only and returns its credentials.
func (c *entityCompositeStore) LockEntityWithCredentials(ctx context.Context,
	id string) (*entityWithCredentials, error) {
	return c.dbStore.LockEntityWithCredentials(ctx, id)
}

// ResolveLinkedAccounts returns the entities linked to a subject at a connection in both stores. An
// entity in both stores is returned once, so it does not read as several holders.
func (c *entityCompositeStore) ResolveLinkedAccounts(ctx context.Context,
	idpID, sub string) ([]string, error) {
	dbIDs, err := c.dbStore.ResolveLinkedAccounts(ctx, idpID, sub)
	if err != nil {
		return nil, err
	}
	fileIDs, err := c.fileStore.ResolveLinkedAccounts(ctx, idpID, sub)
	if err != nil {
		return nil, err
	}
	for _, id := range fileIDs {
		if !slices.Contains(dbIDs, id) {
			dbIDs = append(dbIDs, id)
		}
	}
	return dbIDs, nil
}

// IdentifyEntity identifies an entity from either store (DB first, then file fallback).
func (c *entityCompositeStore) IdentifyEntity(ctx context.Context,
	filters map[string]interface{}) (*string, error) {
	return declarativeresource.CompositeGetHelper(
		func() (*string, error) { return c.dbStore.IdentifyEntity(ctx, filters) },
		func() (*string, error) { return c.fileStore.IdentifyEntity(ctx, filters) },
		ErrEntityNotFound,
	)
}

// SearchEntities searches for entities matching the given filters from both stores.
func (c *entityCompositeStore) SearchEntities(ctx context.Context,
	filters map[string]interface{}) ([]providers.Entity, error) {
	var allEntities []providers.Entity

	dbEntities, err := c.dbStore.SearchEntities(ctx, filters)
	if err != nil && !errors.Is(err, ErrEntityNotFound) {
		return nil, err
	}
	if len(dbEntities) > 0 {
		allEntities = append(allEntities, dbEntities...)
	}

	fileEntities, err := c.fileStore.SearchEntities(ctx, filters)
	if err != nil && !errors.Is(err, ErrEntityNotFound) {
		return nil, err
	}
	if len(fileEntities) > 0 {
		allEntities = append(allEntities, fileEntities...)
	}

	if len(allEntities) == 0 {
		return nil, ErrEntityNotFound
	}

	return mergeAndDeduplicateEntities(dbEntities, fileEntities), nil
}

// FindEntityIDsOfTypeInOU returns the IDs of up to limit entities of the category and type, owned by the
// organization unit, whose attributes match every filter, from both stores.
func (c *entityCompositeStore) FindEntityIDsOfTypeInOU(ctx context.Context, category, entityType, ouID string,
	filters map[string]interface{}, limit int) ([]string, error) {
	ids, err := c.dbStore.FindEntityIDsOfTypeInOU(ctx, category, entityType, ouID, filters, limit)
	if err != nil {
		return nil, err
	}
	fileIDs, err := c.fileStore.FindEntityIDsOfTypeInOU(ctx, category, entityType, ouID, filters, limit)
	if err != nil {
		return nil, err
	}
	for _, id := range fileIDs {
		if len(ids) >= limit {
			break
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// GetEntityListCount retrieves the total count of entities from both stores.
func (c *entityCompositeStore) GetEntityListCount(ctx context.Context, category string,
	filters map[string]interface{}) (int, error) {
	return c.getDistinctEntityCount(
		func() (int, error) { return c.dbStore.GetEntityListCount(ctx, category, filters) },
		func() (int, error) { return c.fileStore.GetEntityListCount(ctx, category, filters) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityList(ctx, category, count, 0, filters)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityList(ctx, category, count, 0, filters)
		},
	)
}

// GetEntityList retrieves entities from both stores with pagination.
func (c *entityCompositeStore) GetEntityList(ctx context.Context, category string,
	limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	entities, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetEntityListCount(ctx, category, filters) },
		func() (int, error) { return c.fileStore.GetEntityListCount(ctx, category, filters) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityList(ctx, category, count, 0, filters)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityList(ctx, category, count, 0, filters)
		},
		mergeAndDeduplicateEntities,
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
	return entities, nil
}

// GetEntityListCountBySystemAttributes retrieves the number of entities a system attribute query
// selects from both stores.
func (c *entityCompositeStore) GetEntityListCountBySystemAttributes(ctx context.Context, category string,
	sysQuery SystemAttributeQuery) (int, error) {
	return c.getDistinctEntityCount(
		func() (int, error) { return c.dbStore.GetEntityListCountBySystemAttributes(ctx, category, sysQuery) },
		func() (int, error) { return c.fileStore.GetEntityListCountBySystemAttributes(ctx, category, sysQuery) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListBySystemAttributes(ctx, category, sysQuery, count, 0)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListBySystemAttributes(ctx, category, sysQuery, count, 0)
		},
	)
}

// GetEntityListBySystemAttributes retrieves the entities a system attribute query selects from both
// stores with pagination.
func (c *entityCompositeStore) GetEntityListBySystemAttributes(ctx context.Context, category string,
	sysQuery SystemAttributeQuery, limit, offset int) ([]providers.Entity, error) {
	entities, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetEntityListCountBySystemAttributes(ctx, category, sysQuery) },
		func() (int, error) { return c.fileStore.GetEntityListCountBySystemAttributes(ctx, category, sysQuery) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListBySystemAttributes(ctx, category, sysQuery, count, 0)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListBySystemAttributes(ctx, category, sysQuery, count, 0)
		},
		mergeAndDeduplicateEntities,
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
	return entities, nil
}

// GetEntityListCountBySystemAttributesAndOUIDs retrieves the number of entities a system attribute query
// selects within the given organization units from both stores.
func (c *entityCompositeStore) GetEntityListCountBySystemAttributesAndOUIDs(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, ouIDs []string) (int, error) {
	return c.getDistinctEntityCount(
		func() (int, error) {
			return c.dbStore.GetEntityListCountBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs)
		},
		func() (int, error) {
			return c.fileStore.GetEntityListCountBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs)
		},
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs, count, 0)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs, count, 0)
		},
	)
}

// GetEntityListBySystemAttributesAndOUIDs retrieves the entities a system attribute query selects within
// the given organization units from both stores with pagination.
func (c *entityCompositeStore) GetEntityListBySystemAttributesAndOUIDs(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, ouIDs []string, limit, offset int) (
	[]providers.Entity, error) {
	entities, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) {
			return c.dbStore.GetEntityListCountBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs)
		},
		func() (int, error) {
			return c.fileStore.GetEntityListCountBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs)
		},
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs, count, 0)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs, count, 0)
		},
		mergeAndDeduplicateEntities,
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
	return entities, nil
}

// GetEntityListByType retrieves up to limit entities of a category that are of the given type from both
// stores. It does not page, so it needs no count of either store: its caller lists the entities of a type up
// to a bound, such as MaxCompositeStoreRecords, to report what depends on the type.
func (c *entityCompositeStore) GetEntityListByType(ctx context.Context,
	category, entityType string, limit int) ([]providers.Entity, error) {
	dbEntities, err := c.dbStore.GetEntityListByType(ctx, category, entityType, limit)
	if err != nil {
		return nil, err
	}
	fileEntities, err := c.fileStore.GetEntityListByType(ctx, category, entityType, limit)
	if err != nil {
		return nil, err
	}
	return applyPagination(mergeAndDeduplicateEntities(dbEntities, fileEntities), limit, 0), nil
}

// GetEntityListCountByOUIDs retrieves the total count of entities by OU IDs from both stores.
func (c *entityCompositeStore) GetEntityListCountByOUIDs(ctx context.Context, category string,
	ouIDs []string, filters map[string]interface{}) (int, error) {
	return c.getDistinctEntityCount(
		func() (int, error) { return c.dbStore.GetEntityListCountByOUIDs(ctx, category, ouIDs, filters) },
		func() (int, error) { return c.fileStore.GetEntityListCountByOUIDs(ctx, category, ouIDs, filters) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListByOUIDs(ctx, category, ouIDs, count, 0, filters)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListByOUIDs(ctx, category, ouIDs, count, 0, filters)
		},
	)
}

// GetEntityListCountByProject retrieves the number of entities of a category in a project from both
// stores, narrowed to the given organization units when ouIDs is not nil.
func (c *entityCompositeStore) GetEntityListCountByProject(ctx context.Context, category, projectID string,
	ouIDs []string) (int, error) {
	return c.getDistinctEntityCount(
		func() (int, error) { return c.dbStore.GetEntityListCountByProject(ctx, category, projectID, ouIDs) },
		func() (int, error) { return c.fileStore.GetEntityListCountByProject(ctx, category, projectID, ouIDs) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListByProject(ctx, category, projectID, ouIDs, count, 0)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListByProject(ctx, category, projectID, ouIDs, count, 0)
		},
	)
}

// GetEntityListByProject retrieves a page of the entities of a category in a project from both
// stores, narrowed to the given organization units when ouIDs is not nil.
func (c *entityCompositeStore) GetEntityListByProject(ctx context.Context, category, projectID string, ouIDs []string,
	limit, offset int) ([]providers.Entity, error) {
	entities, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetEntityListCountByProject(ctx, category, projectID, ouIDs) },
		func() (int, error) { return c.fileStore.GetEntityListCountByProject(ctx, category, projectID, ouIDs) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListByProject(ctx, category, projectID, ouIDs, count, 0)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListByProject(ctx, category, projectID, ouIDs, count, 0)
		},
		mergeAndDeduplicateEntities,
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
	return entities, nil
}

// GetEntityListCountOutsideProjects retrieves the number of entities of a category that belong to no
// project from both stores.
func (c *entityCompositeStore) GetEntityListCountOutsideProjects(ctx context.Context, category string,
	filters map[string]interface{}) (int, error) {
	dbCount, fileCount, dbList, fileList := c.outsideProjectsCountAndListFuncs(ctx, category, filters)
	return c.getDistinctEntityCount(dbCount, fileCount, dbList, fileList)
}

// GetEntityListOutsideProjects retrieves a page of the entities of a category that belong to no
// project from both stores.
func (c *entityCompositeStore) GetEntityListOutsideProjects(ctx context.Context, category string,
	limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	dbCount, fileCount, dbList, fileList := c.outsideProjectsCountAndListFuncs(ctx, category, filters)
	entities, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		dbCount, fileCount, dbList, fileList, mergeAndDeduplicateEntities,
		limit, offset, serverconst.MaxCompositeStoreRecords)
	if err != nil {
		return nil, err
	}
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}
	return entities, nil
}

// outsideProjectsCountAndListFuncs returns the count and list functions of the database and file stores
// for the entities of a category that belong to no project.
func (c *entityCompositeStore) outsideProjectsCountAndListFuncs(ctx context.Context, category string,
	filters map[string]interface{}) (
	dbCount, fileCount func() (int, error), dbList, fileList func(int) ([]providers.Entity, error),
) {
	dbCount = func() (int, error) {
		return c.dbStore.GetEntityListCountOutsideProjects(ctx, category, filters)
	}
	fileCount = func() (int, error) {
		return c.fileStore.GetEntityListCountOutsideProjects(ctx, category, filters)
	}
	dbList = func(count int) ([]providers.Entity, error) {
		return c.dbStore.GetEntityListOutsideProjects(ctx, category, count, 0, filters)
	}
	fileList = func(count int) ([]providers.Entity, error) {
		return c.fileStore.GetEntityListOutsideProjects(ctx, category, count, 0, filters)
	}
	return dbCount, fileCount, dbList, fileList
}

// ProjectHasEntities reports whether any entity, of any category, is in a project in either store.
func (c *entityCompositeStore) ProjectHasEntities(ctx context.Context, projectID string) (bool, error) {
	found, err := c.dbStore.ProjectHasEntities(ctx, projectID)
	if err != nil || found {
		return found, err
	}
	return c.fileStore.ProjectHasEntities(ctx, projectID)
}

// GetEntityListByOUIDs retrieves entities scoped to OU IDs from both stores with pagination.
func (c *entityCompositeStore) GetEntityListByOUIDs(ctx context.Context, category string,
	ouIDs []string, limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	entities, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetEntityListCountByOUIDs(ctx, category, ouIDs, filters) },
		func() (int, error) { return c.fileStore.GetEntityListCountByOUIDs(ctx, category, ouIDs, filters) },
		func(count int) ([]providers.Entity, error) {
			return c.dbStore.GetEntityListByOUIDs(ctx, category, ouIDs, count, 0, filters)
		},
		func(count int) ([]providers.Entity, error) {
			return c.fileStore.GetEntityListByOUIDs(ctx, category, ouIDs, count, 0, filters)
		},
		mergeAndDeduplicateEntities,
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
	return entities, nil
}

// ValidateEntityIDs checks if all provided entity IDs exist in either store.
func (c *entityCompositeStore) ValidateEntityIDs(ctx context.Context, entityIDs []string) ([]string, error) {
	invalidIDs := make([]string, 0)

	for _, id := range entityIDs {
		_, err := c.GetEntity(ctx, id)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				invalidIDs = append(invalidIDs, id)
				continue
			}
			return nil, err
		}
	}

	return invalidIDs, nil
}

// GetEntitiesByIDs retrieves entities by a list of IDs from both stores.
func (c *entityCompositeStore) GetEntitiesByIDs(ctx context.Context, entityIDs []string) ([]providers.Entity, error) {
	if len(entityIDs) == 0 {
		return []providers.Entity{}, nil
	}

	dbEntities, err := c.dbStore.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		return nil, err
	}

	fileEntities, err := c.fileStore.GetEntitiesByIDs(ctx, entityIDs)
	if err != nil {
		return nil, err
	}

	return mergeAndDeduplicateEntities(dbEntities, fileEntities), nil
}

// ValidateEntityIDsInOUs checks which of the provided entity IDs belong to the given OU scope.
func (c *entityCompositeStore) ValidateEntityIDsInOUs(
	ctx context.Context, entityIDs []string, ouIDs []string,
) ([]string, error) {
	if len(entityIDs) == 0 {
		return []string{}, nil
	}
	if len(ouIDs) == 0 {
		return append([]string{}, entityIDs...), nil
	}

	ouSet := make(map[string]bool, len(ouIDs))
	for _, ou := range ouIDs {
		ouSet[ou] = true
	}

	outOfScope := make([]string, 0)
	for _, id := range entityIDs {
		entity, err := c.GetEntity(ctx, id)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				outOfScope = append(outOfScope, id)
				continue
			}
			return nil, err
		}
		if !ouSet[entity.OUID] {
			outOfScope = append(outOfScope, id)
		}
	}
	return outOfScope, nil
}

// GetGroupCountForEntity delegates to DB store only (groups are for mutable entities).
func (c *entityCompositeStore) GetGroupCountForEntity(ctx context.Context, entityID string) (int, error) {
	return c.dbStore.GetGroupCountForEntity(ctx, entityID)
}

// GetEntityGroups delegates to DB store only (groups are for mutable entities).
func (c *entityCompositeStore) GetEntityGroups(ctx context.Context, entityID string,
	limit, offset int) ([]providers.EntityGroup, error) {
	return c.dbStore.GetEntityGroups(ctx, entityID, limit, offset)
}

// IsEntityDeclarative checks if an entity is declarative (exists in file store).
func (c *entityCompositeStore) IsEntityDeclarative(ctx context.Context, id string) (bool, error) {
	isDeclarative, err := c.fileStore.IsEntityDeclarative(ctx, id)
	if err != nil {
		return false, err
	}
	if isDeclarative {
		return true, nil
	}
	// Not in file store; check DB to confirm entity exists and is mutable.
	return c.dbStore.IsEntityDeclarative(ctx, id)
}

// GetIndexedAttributes delegates to the database store.
func (c *entityCompositeStore) GetIndexedAttributes() map[string]bool {
	return c.dbStore.GetIndexedAttributes()
}

// LoadIndexedAttributes delegates to the database store.
func (c *entityCompositeStore) LoadIndexedAttributes(attributes []string) error {
	return c.dbStore.LoadIndexedAttributes(attributes)
}

// getDistinctEntityCount retrieves the count of distinct entities from both stores. Entities are
// listed to find the ones both stores hold only when both have matches.
func (c *entityCompositeStore) getDistinctEntityCount(
	dbCount func() (int, error),
	fileCount func() (int, error),
	dbList func(count int) ([]providers.Entity, error),
	fileList func(count int) ([]providers.Entity, error),
) (int, error) {
	count, err := dbCount()
	if err != nil {
		return 0, err
	}
	fileCountValue, err := fileCount()
	if err != nil {
		return 0, err
	}
	if count == 0 || fileCountValue == 0 {
		return count + fileCountValue, nil
	}

	entityIDs := make(map[string]struct{}, count+fileCountValue)
	if count > 0 {
		entities, err := dbList(count)
		if err != nil {
			return 0, err
		}
		for _, e := range entities {
			entityIDs[e.ID] = struct{}{}
		}
	}

	if fileCountValue > 0 {
		entities, err := fileList(fileCountValue)
		if err != nil {
			return 0, err
		}
		for _, e := range entities {
			entityIDs[e.ID] = struct{}{}
		}
	}

	return len(entityIDs), nil
}

// mergeAndDeduplicateEntities merges and deduplicates entities from two lists.
// Database entities take precedence over file-based entities when IDs conflict.
func mergeAndDeduplicateEntities(dbEntities, fileEntities []providers.Entity) []providers.Entity {
	seen := make(map[string]bool)
	result := make([]providers.Entity, 0, len(dbEntities)+len(fileEntities))

	for i := range dbEntities {
		dbEntities[i].IsReadOnly = false
		result = append(result, dbEntities[i])
		seen[dbEntities[i].ID] = true
	}

	for i := range fileEntities {
		if !seen[fileEntities[i].ID] {
			fileEntities[i].IsReadOnly = true
			result = append(result, fileEntities[i])
			seen[fileEntities[i].ID] = true
		}
	}

	return result
}
