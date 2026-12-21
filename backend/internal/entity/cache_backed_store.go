// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"context"
	"encoding/json"

	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// defaultCacheableIdentifiers lists the filter keys eligible for single-key
// IdentifyEntity cache lookups.
var defaultCacheableIdentifiers = []string{"clientId"}

// cacheBackedEntityStore wraps an entityStoreInterface with in-memory caching
// for individual entity lookups by ID and identifier filter resolution.
type cacheBackedEntityStore struct {
	entityByIDCache                cache.CacheInterface[*providers.Entity]
	entityWithCredentialsByIDCache cache.CacheInterface[*entityWithCredentials]
	entityIDByIdentifierCache      cache.CacheInterface[*string]
	cacheableIdentifiers           map[string]bool
	store                          entityStoreInterface
	logger                         *log.Logger
}

// newCacheBackedEntityStore wraps a store with read-through caching.
func newCacheBackedEntityStore(store entityStoreInterface,
	entityByIDCache cache.CacheInterface[*providers.Entity],
	entityWithCredentialsByIDCache cache.CacheInterface[*entityWithCredentials],
	entityIDByIdentifierCache cache.CacheInterface[*string]) entityStoreInterface {
	idSet := make(map[string]bool, len(defaultCacheableIdentifiers))
	for _, id := range defaultCacheableIdentifiers {
		idSet[id] = true
	}
	return &cacheBackedEntityStore{
		entityByIDCache:                entityByIDCache,
		entityWithCredentialsByIDCache: entityWithCredentialsByIDCache,
		entityIDByIdentifierCache:      entityIDByIdentifierCache,
		cacheableIdentifiers:           idSet,
		store:                          store,
		logger: log.GetLogger().With(
			log.String(log.LoggerKeyComponentName, "CacheBackedEntityStore")),
	}
}

func (s *cacheBackedEntityStore) CreateEntity(ctx context.Context, entity providers.Entity,
	credentials json.RawMessage, systemCredentials json.RawMessage) error {
	if err := s.store.CreateEntity(ctx, entity, credentials, systemCredentials); err != nil {
		return err
	}
	s.cacheEntityByID(ctx, &entity)
	s.cacheEntityIDByIdentifiers(ctx, &entity)
	return nil
}

func (s *cacheBackedEntityStore) GetEntity(ctx context.Context, id string) (providers.Entity, error) {
	cacheKey := cache.CacheKey{Key: id}
	if cached, ok := s.entityByIDCache.Get(ctx, cacheKey); ok {
		return *cached, nil
	}

	entity, err := s.store.GetEntity(ctx, id)
	if err != nil {
		return entity, err
	}

	s.cacheEntityByID(ctx, &entity)
	return entity, nil
}

func (s *cacheBackedEntityStore) GetEntityWithCredentials(ctx context.Context,
	id string) (*entityWithCredentials, error) {
	cacheKey := cache.CacheKey{Key: id}
	if cached, ok := s.entityWithCredentialsByIDCache.Get(ctx, cacheKey); ok {
		return cached, nil
	}

	result, err := s.store.GetEntityWithCredentials(ctx, id)
	if err != nil {
		return nil, err
	}

	s.cacheEntityWithCredentialsByID(ctx, result)
	return result, nil
}

func (s *cacheBackedEntityStore) UpdateEntity(ctx context.Context, entity *providers.Entity) error {
	s.invalidateIdentifierCache(ctx, entity.ID)
	s.invalidateEntityByID(ctx, entity.ID)

	if err := s.store.UpdateEntity(ctx, entity); err != nil {
		return err
	}

	s.cacheEntityByID(ctx, entity)
	s.cacheEntityIDByIdentifiers(ctx, entity)
	return nil
}

func (s *cacheBackedEntityStore) UpdateAttributes(ctx context.Context,
	entityID string, attributes json.RawMessage) error {
	s.invalidateIdentifierCache(ctx, entityID)
	s.invalidateEntityByID(ctx, entityID)

	return s.store.UpdateAttributes(ctx, entityID, attributes)
}

func (s *cacheBackedEntityStore) UpdateSystemAttributes(ctx context.Context,
	entityID string, attrs json.RawMessage) error {
	s.invalidateIdentifierCache(ctx, entityID)
	s.invalidateEntityByID(ctx, entityID)

	return s.store.UpdateSystemAttributes(ctx, entityID, attrs)
}

func (s *cacheBackedEntityStore) UpdateOwnership(ctx context.Context, entityID, ouID, projectID string) error {
	s.invalidateEntityByID(ctx, entityID)

	return s.store.UpdateOwnership(ctx, entityID, ouID, projectID)
}

func (s *cacheBackedEntityStore) UpdateCredentials(ctx context.Context,
	entityID string, creds json.RawMessage) error {
	s.invalidateEntityByID(ctx, entityID)

	return s.store.UpdateCredentials(ctx, entityID, creds)
}

func (s *cacheBackedEntityStore) UpdateSystemCredentials(ctx context.Context,
	entityID string, creds json.RawMessage) error {
	s.invalidateEntityByID(ctx, entityID)

	return s.store.UpdateSystemCredentials(ctx, entityID, creds)
}

func (s *cacheBackedEntityStore) DeleteEntity(ctx context.Context, id string) error {
	// Invalidate identifier cache before the store delete so the store fallback
	// can still fetch the entity if the by-ID cache is cold.
	s.invalidateIdentifierCache(ctx, id)

	if err := s.store.DeleteEntity(ctx, id); err != nil {
		return err
	}

	s.invalidateEntityByID(ctx, id)
	return nil
}

// LockEntity passes through to the wrapped store and does not cache the entity it returns. The
// caller reads under the lock to modify the entity, so a cached copy, which a concurrent reader can
// fill with a pre-commit value, would let that write drop another writer's change.
func (s *cacheBackedEntityStore) LockEntity(ctx context.Context, id string) (providers.Entity, error) {
	return s.store.LockEntity(ctx, id)
}

// LockEntityWithCredentials passes through to the wrapped store and does not cache what it returns, for
// the reason LockEntity does not.
func (s *cacheBackedEntityStore) LockEntityWithCredentials(ctx context.Context,
	id string) (*entityWithCredentials, error) {
	return s.store.LockEntityWithCredentials(ctx, id)
}

// ResolveLinkedAccounts passes through to the wrapped store without caching.
func (s *cacheBackedEntityStore) ResolveLinkedAccounts(ctx context.Context,
	idpID, sub string) ([]string, error) {
	return s.store.ResolveLinkedAccounts(ctx, idpID, sub)
}

func (s *cacheBackedEntityStore) IdentifyEntity(ctx context.Context,
	filters map[string]interface{}) (*string, error) {
	if len(filters) == 1 {
		for filterKey, filterVal := range filters {
			val, ok := filterVal.(string)
			if !ok || val == "" || !s.cacheableIdentifiers[filterKey] {
				return s.store.IdentifyEntity(ctx, filters)
			}
			compositeKey := identifierCacheKey(filterKey, val)
			if cached, hit := s.entityIDByIdentifierCache.Get(ctx, compositeKey); hit {
				return cached, nil
			}

			entityID, err := s.store.IdentifyEntity(ctx, filters)
			if err != nil || entityID == nil {
				return entityID, err
			}

			if err := s.entityIDByIdentifierCache.Set(ctx,
				compositeKey, entityID); err != nil {
				s.logger.Error(ctx, "Failed to cache entity ID by identifier",
					log.String("key", filterKey), log.String("value", val), log.Error(err))
			}
			return entityID, nil
		}
	}

	return s.store.IdentifyEntity(ctx, filters)
}

// Pass-through methods.

func (s *cacheBackedEntityStore) SearchEntities(ctx context.Context,
	filters map[string]interface{}) ([]providers.Entity, error) {
	return s.store.SearchEntities(ctx, filters)
}

func (s *cacheBackedEntityStore) FindEntityIDsOfTypeInOU(ctx context.Context, category, entityType, ouID string,
	filters map[string]interface{}, limit int) ([]string, error) {
	return s.store.FindEntityIDsOfTypeInOU(ctx, category, entityType, ouID, filters, limit)
}

func (s *cacheBackedEntityStore) GetEntityListCount(ctx context.Context,
	category string, filters map[string]interface{}) (int, error) {
	return s.store.GetEntityListCount(ctx, category, filters)
}

func (s *cacheBackedEntityStore) GetEntityList(ctx context.Context,
	category string, limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	return s.store.GetEntityList(ctx, category, limit, offset, filters)
}

func (s *cacheBackedEntityStore) GetEntityListCountByOUIDs(ctx context.Context,
	category string, ouIDs []string, filters map[string]interface{}) (int, error) {
	return s.store.GetEntityListCountByOUIDs(ctx, category, ouIDs, filters)
}

func (s *cacheBackedEntityStore) GetEntityListByOUIDs(ctx context.Context,
	category string, ouIDs []string, limit, offset int,
	filters map[string]interface{}) ([]providers.Entity, error) {
	return s.store.GetEntityListByOUIDs(ctx, category, ouIDs, limit, offset, filters)
}

func (s *cacheBackedEntityStore) GetEntityListCountByProject(ctx context.Context,
	category, projectID string, ouIDs []string) (int, error) {
	return s.store.GetEntityListCountByProject(ctx, category, projectID, ouIDs)
}

func (s *cacheBackedEntityStore) GetEntityListByProject(ctx context.Context,
	category, projectID string, ouIDs []string, limit, offset int) ([]providers.Entity, error) {
	return s.store.GetEntityListByProject(ctx, category, projectID, ouIDs, limit, offset)
}

func (s *cacheBackedEntityStore) GetEntityListCountOutsideProjects(ctx context.Context,
	category string, filters map[string]interface{}) (int, error) {
	return s.store.GetEntityListCountOutsideProjects(ctx, category, filters)
}

func (s *cacheBackedEntityStore) GetEntityListOutsideProjects(ctx context.Context,
	category string, limit, offset int,
	filters map[string]interface{}) ([]providers.Entity, error) {
	return s.store.GetEntityListOutsideProjects(ctx, category, limit, offset, filters)
}

func (s *cacheBackedEntityStore) ProjectHasEntities(ctx context.Context, projectID string) (bool, error) {
	return s.store.ProjectHasEntities(ctx, projectID)
}

func (s *cacheBackedEntityStore) GetEntityListCountBySystemAttributes(ctx context.Context,
	category string, sysQuery SystemAttributeQuery) (int, error) {
	return s.store.GetEntityListCountBySystemAttributes(ctx, category, sysQuery)
}

func (s *cacheBackedEntityStore) GetEntityListBySystemAttributes(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, limit, offset int) ([]providers.Entity, error) {
	return s.store.GetEntityListBySystemAttributes(ctx, category, sysQuery, limit, offset)
}

func (s *cacheBackedEntityStore) GetEntityListCountBySystemAttributesAndOUIDs(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, ouIDs []string) (int, error) {
	return s.store.GetEntityListCountBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs)
}

func (s *cacheBackedEntityStore) GetEntityListBySystemAttributesAndOUIDs(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, ouIDs []string, limit, offset int) (
	[]providers.Entity, error) {
	return s.store.GetEntityListBySystemAttributesAndOUIDs(ctx, category, sysQuery, ouIDs, limit, offset)
}

// GetEntityListByType passes through to the underlying store; the list is not cached.
func (s *cacheBackedEntityStore) GetEntityListByType(ctx context.Context,
	category, entityType string, limit int) ([]providers.Entity, error) {
	return s.store.GetEntityListByType(ctx, category, entityType, limit)
}

func (s *cacheBackedEntityStore) ValidateEntityIDs(ctx context.Context,
	entityIDs []string) ([]string, error) {
	return s.store.ValidateEntityIDs(ctx, entityIDs)
}

func (s *cacheBackedEntityStore) GetEntitiesByIDs(ctx context.Context,
	entityIDs []string) ([]providers.Entity, error) {
	return s.store.GetEntitiesByIDs(ctx, entityIDs)
}

func (s *cacheBackedEntityStore) ValidateEntityIDsInOUs(ctx context.Context,
	entityIDs []string, ouIDs []string) ([]string, error) {
	return s.store.ValidateEntityIDsInOUs(ctx, entityIDs, ouIDs)
}

func (s *cacheBackedEntityStore) GetGroupCountForEntity(ctx context.Context,
	entityID string) (int, error) {
	return s.store.GetGroupCountForEntity(ctx, entityID)
}

func (s *cacheBackedEntityStore) GetEntityGroups(ctx context.Context,
	entityID string, limit, offset int) ([]providers.EntityGroup, error) {
	return s.store.GetEntityGroups(ctx, entityID, limit, offset)
}

func (s *cacheBackedEntityStore) IsEntityDeclarative(ctx context.Context, id string) (bool, error) {
	return s.store.IsEntityDeclarative(ctx, id)
}

func (s *cacheBackedEntityStore) GetIndexedAttributes() map[string]bool {
	return s.store.GetIndexedAttributes()
}

func (s *cacheBackedEntityStore) LoadIndexedAttributes(attributes []string) error {
	return s.store.LoadIndexedAttributes(attributes)
}

// --- Cache helpers ---

func identifierCacheKey(filterKey, filterValue string) cache.CacheKey {
	return cache.CacheKey{Key: filterKey + ":" + filterValue}
}

// parseEntityAttributes unmarshals the entity's SystemAttributes and Attributes
// into a single merged map. SystemAttributes take precedence on key collisions.
func (s *cacheBackedEntityStore) parseEntityAttributes(
	ctx context.Context, entity *providers.Entity,
) map[string]interface{} {
	if entity == nil {
		return nil
	}
	merged := make(map[string]interface{})
	for _, raw := range []json.RawMessage{entity.Attributes, entity.SystemAttributes} {
		if len(raw) == 0 {
			continue
		}
		var attrs map[string]interface{}
		if err := json.Unmarshal(raw, &attrs); err != nil {
			s.logger.Warn(ctx, "Failed to unmarshal entity attributes for cache key resolution",
				log.MaskedString(log.LoggerKeyEntityID, entity.ID), log.Error(err))
			continue
		}
		for k, v := range attrs {
			merged[k] = v
		}
	}
	return merged
}

func (s *cacheBackedEntityStore) cacheEntityIDByIdentifiers(ctx context.Context, entity *providers.Entity) {
	if entity == nil || entity.ID == "" {
		return
	}
	attrs := s.parseEntityAttributes(ctx, entity)
	for key := range s.cacheableIdentifiers {
		val, _ := attrs[key].(string)
		if val == "" {
			continue
		}
		if err := s.entityIDByIdentifierCache.Set(ctx,
			identifierCacheKey(key, val), &entity.ID); err != nil {
			s.logger.Error(ctx, "Failed to cache entity ID by identifier",
				log.String("key", key), log.String("value", val), log.Error(err))
		}
	}
}

func (s *cacheBackedEntityStore) invalidateIdentifierCache(ctx context.Context, entityID string) {
	if entityID == "" || len(s.cacheableIdentifiers) == 0 {
		return
	}
	var entity *providers.Entity
	if cached, ok := s.entityByIDCache.Get(ctx, cache.CacheKey{Key: entityID}); ok && cached != nil {
		entity = cached
	} else {
		fetched, err := s.store.GetEntity(ctx, entityID)
		if err != nil {
			s.logger.Error(ctx, "Failed to fetch entity for identifier cache invalidation",
				log.MaskedString(log.LoggerKeyEntityID, entityID), log.Error(err))
			return
		}
		entity = &fetched
	}
	attrs := s.parseEntityAttributes(ctx, entity)
	for key := range s.cacheableIdentifiers {
		val, _ := attrs[key].(string)
		if val == "" {
			continue
		}
		if err := s.entityIDByIdentifierCache.Delete(ctx,
			identifierCacheKey(key, val)); err != nil {
			s.logger.Error(ctx, "Failed to invalidate identifier cache",
				log.String("key", key), log.String("value", val), log.Error(err))
		}
	}
}

func (s *cacheBackedEntityStore) cacheEntityByID(ctx context.Context, entity *providers.Entity) {
	if entity == nil || entity.ID == "" {
		return
	}
	if err := s.entityByIDCache.Set(ctx, cache.CacheKey{Key: entity.ID}, entity); err != nil {
		s.logger.Error(ctx, "Failed to cache entity by ID",
			log.MaskedString(log.LoggerKeyEntityID, entity.ID), log.Error(err))
	}
}

func (s *cacheBackedEntityStore) cacheEntityWithCredentialsByID(ctx context.Context,
	ewc *entityWithCredentials) {
	if ewc == nil || ewc.Entity == nil || ewc.Entity.ID == "" {
		return
	}
	if err := s.entityWithCredentialsByIDCache.Set(ctx,
		cache.CacheKey{Key: ewc.Entity.ID}, ewc); err != nil {
		s.logger.Error(ctx, "Failed to cache entity with credentials by ID",
			log.MaskedString(log.LoggerKeyEntityID, ewc.Entity.ID), log.Error(err))
	}
}

func (s *cacheBackedEntityStore) invalidateEntityByID(ctx context.Context, entityID string) {
	if entityID == "" {
		return
	}
	s.deleteEntityByID(ctx, entityID)
	// A read between the write and its commit can cache the row as it was, and a read inside the
	// transaction can cache a row that is rolled back, so the entry is dropped again once the
	// transaction ends.
	transaction.OnTransactionEnd(ctx, func() { s.deleteEntityByID(context.WithoutCancel(ctx), entityID) })
}

// deleteEntityByID drops the cached copies of the entity.
func (s *cacheBackedEntityStore) deleteEntityByID(ctx context.Context, entityID string) {
	if err := s.entityByIDCache.Delete(ctx, cache.CacheKey{Key: entityID}); err != nil {
		s.logger.Error(ctx, "Failed to invalidate entity cache by ID",
			log.MaskedString(log.LoggerKeyEntityID, entityID), log.Error(err))
	}
	if err := s.entityWithCredentialsByIDCache.Delete(ctx, cache.CacheKey{Key: entityID}); err != nil {
		s.logger.Error(ctx, "Failed to invalidate entity with credentials cache by ID",
			log.MaskedString(log.LoggerKeyEntityID, entityID), log.Error(err))
	}
}
