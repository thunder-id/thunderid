// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	entitystore "github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// entityFileBasedStore implements entityStoreInterface using an in-memory file-based store.
type entityFileBasedStore struct {
	*declarativeresource.GenericFileBasedStore
}

// newEntityFileBasedStore creates a new instance of a file-based entity store.
func newEntityFileBasedStore() *entityFileBasedStore {
	genericStore := declarativeresource.NewGenericFileBasedStore(entitystore.KeyTypeEntity)
	return &entityFileBasedStore{
		GenericFileBasedStore: genericStore,
	}
}

// Create implements declarativeresource.Storer interface for resource loader.
func (f *entityFileBasedStore) Create(id string, data interface{}) error {
	resource, ok := data.(*entityStoreEntry)
	if !ok {
		declarativeresource.LogTypeAssertionError("entity", id)
		return errors.New("invalid data type: expected *entityStoreEntry")
	}
	return f.GenericFileBasedStore.Create(id, resource)
}

// CreateEntity implements entityStoreInterface.
func (f *entityFileBasedStore) CreateEntity(ctx context.Context, entity providers.Entity,
	credentials json.RawMessage, systemCredentials json.RawMessage) error {
	resource := &entityStoreEntry{
		Entity:            entity,
		Credentials:       credentials,
		SystemCredentials: systemCredentials,
	}
	return f.GenericFileBasedStore.Create(entity.ID, resource)
}

// GetEntity retrieves an entity by ID.
func (f *entityFileBasedStore) GetEntity(ctx context.Context, id string) (providers.Entity, error) {
	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		return providers.Entity{}, ErrEntityNotFound
	}
	resource, ok := data.(*entityStoreEntry)
	if !ok {
		declarativeresource.LogTypeAssertionError("entity", id)
		return providers.Entity{}, errors.New("entity data corrupted")
	}
	return resource.Entity, nil
}

// GetEntityWithCredentials retrieves an entity with credentials from the file store.
func (f *entityFileBasedStore) GetEntityWithCredentials(ctx context.Context, id string) (
	*entityWithCredentials, error) {
	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		return nil, ErrEntityNotFound
	}
	resource, ok := data.(*entityStoreEntry)
	if !ok {
		declarativeresource.LogTypeAssertionError("entity", id)
		return nil, errors.New("entity data corrupted")
	}
	return &entityWithCredentials{
		Entity:            &resource.Entity,
		SchemaCredentials: resource.Credentials,
		SystemCredentials: resource.SystemCredentials,
	}, nil
}

// UpdateEntity is not supported in file-based store.
func (f *entityFileBasedStore) UpdateEntity(ctx context.Context, entity *providers.Entity) error {
	return errors.New("UpdateEntity is not supported in file-based store")
}

// UpdateAttributes is not supported in file-based store.
func (f *entityFileBasedStore) UpdateAttributes(
	ctx context.Context, entityID string, attributes json.RawMessage) error {
	return errors.New("UpdateAttributes is not supported in file-based store")
}

// UpdateSystemAttributes is not supported in file-based store.
func (f *entityFileBasedStore) UpdateSystemAttributes(ctx context.Context, entityID string,
	attrs json.RawMessage) error {
	return errors.New("UpdateSystemAttributes is not supported in file-based store")
}

// UpdateOwnership is not supported in file-based store.
func (f *entityFileBasedStore) UpdateOwnership(ctx context.Context, entityID, ouID, projectID string) error {
	return errors.New("UpdateOwnership is not supported in file-based store")
}

// UpdateCredentials is not supported in file-based store.
func (f *entityFileBasedStore) UpdateCredentials(ctx context.Context, entityID string,
	creds json.RawMessage) error {
	return errors.New("UpdateCredentials is not supported in file-based store")
}

// UpdateSystemCredentials is not supported in file-based store.
func (f *entityFileBasedStore) UpdateSystemCredentials(ctx context.Context, entityID string,
	creds json.RawMessage) error {
	return errors.New("UpdateSystemCredentials is not supported in file-based store")
}

// DeleteEntity is not supported in file-based store.
func (f *entityFileBasedStore) DeleteEntity(ctx context.Context, id string) error {
	return errors.New("DeleteEntity is not supported in file-based store")
}

// LockEntity is not supported in file-based store.
func (f *entityFileBasedStore) LockEntity(ctx context.Context, id string) (providers.Entity, error) {
	return providers.Entity{}, errors.New("LockEntity is not supported in file-based store")
}

// LockEntityWithCredentials is not supported in file-based store.
func (f *entityFileBasedStore) LockEntityWithCredentials(ctx context.Context,
	id string) (*entityWithCredentials, error) {
	return nil, errors.New("LockEntityWithCredentials is not supported in file-based store")
}

// ResolveLinkedAccounts finds the declarative entities linked to a subject at a connection.
func (f *entityFileBasedStore) ResolveLinkedAccounts(ctx context.Context,
	idpID, sub string) ([]string, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	var matches []string
	for _, resource := range resources {
		if len(resource.Entity.SystemAttributes) == 0 {
			continue
		}
		var attrs map[string]interface{}
		if err := json.Unmarshal(resource.Entity.SystemAttributes, &attrs); err != nil {
			continue
		}
		links, ok := attrs[authnprovidercm.SystemAttrLinkedIDs].(map[string]interface{})
		if !ok {
			continue
		}
		if hasLinkedSubject(links, idpID, sub) {
			matches = append(matches, resource.Entity.ID)
		}
	}
	return matches, nil
}

// IdentifyEntity identifies an entity with the given filters by linear search.
func (f *entityFileBasedStore) IdentifyEntity(ctx context.Context,
	filters map[string]interface{}) (*string, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	var matches []string
	for _, resource := range resources {
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, filters) {
			matches = append(matches, resource.Entity.ID)
		}
	}

	if len(matches) == 0 {
		return nil, ErrEntityNotFound
	}
	if len(matches) > 1 {
		return nil, ErrAmbiguousEntity
	}

	return &matches[0], nil
}

// SearchEntities searches for all entities matching the provided filters from the file store.
func (f *entityFileBasedStore) SearchEntities(ctx context.Context,
	filters map[string]interface{}) ([]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	var matched []providers.Entity
	for _, resource := range resources {
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, filters) {
			matched = append(matched, resource.Entity)
		}
	}

	if len(matched) == 0 {
		return nil, ErrEntityNotFound
	}

	return matched, nil
}

// FindEntityIDsOfTypeInOU returns the IDs of up to limit entities of the category and type, owned by the
// organization unit, whose attributes match every filter.
func (f *entityFileBasedStore) FindEntityIDsOfTypeInOU(ctx context.Context, category, entityType, ouID string,
	filters map[string]interface{}, limit int) ([]string, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0)
	for _, resource := range resources {
		if len(ids) >= limit {
			break
		}
		e := resource.Entity
		if string(e.Category) != category || e.Type != entityType || e.OUID != ouID {
			continue
		}
		if matchesFilters(e.Attributes, filters) {
			ids = append(ids, e.ID)
		}
	}
	return ids, nil
}

// GetEntityListCount retrieves the total count of entities from the file store.
func (f *entityFileBasedStore) GetEntityListCount(ctx context.Context, category string,
	filters map[string]interface{}) (int, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return 0, err
	}

	count := 0
	for _, resource := range resources {
		if string(resource.Entity.Category) != category {
			continue
		}
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, filters) {
			count++
		}
	}
	return count, nil
}

// GetEntityList retrieves entities from the file store with pagination and filtering.
func (f *entityFileBasedStore) GetEntityList(ctx context.Context, category string,
	limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	entities := make([]providers.Entity, 0)
	for _, resource := range resources {
		if string(resource.Entity.Category) != category {
			continue
		}
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, filters) {
			entities = append(entities, resource.Entity)
		}
	}

	return applyPagination(entities, limit, offset), nil
}

// GetEntityListCountByOUIDs retrieves the total count of entities by OU IDs.
func (f *entityFileBasedStore) GetEntityListCountByOUIDs(ctx context.Context, category string,
	ouIDs []string, filters map[string]interface{}) (int, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return 0, err
	}

	ouIDSet := make(map[string]struct{}, len(ouIDs))
	for _, id := range ouIDs {
		ouIDSet[id] = struct{}{}
	}

	count := 0
	for _, resource := range resources {
		if string(resource.Entity.Category) != category {
			continue
		}
		if _, ok := ouIDSet[resource.Entity.OUID]; !ok {
			continue
		}
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, filters) {
			count++
		}
	}
	return count, nil
}

// GetEntityListCountByProject retrieves the number of entities of a category in a project, narrowed to
// the given organization units when ouIDs is not nil.
func (f *entityFileBasedStore) GetEntityListCountByProject(ctx context.Context, category, projectID string,
	ouIDs []string) (int, error) {
	entities, err := f.listProjectEntities(category, projectID, ouIDs)
	if err != nil {
		return 0, err
	}
	return len(entities), nil
}

// GetEntityListByProject retrieves a page of the entities of a category in a project, narrowed to the
// given organization units when ouIDs is not nil.
func (f *entityFileBasedStore) GetEntityListByProject(ctx context.Context, category, projectID string,
	ouIDs []string, limit, offset int) ([]providers.Entity, error) {
	entities, err := f.listProjectEntities(category, projectID, ouIDs)
	if err != nil {
		return nil, err
	}
	return applyPagination(entities, limit, offset), nil
}

// GetEntityListCountOutsideProjects retrieves the number of entities of a category that belong to no
// project.
func (f *entityFileBasedStore) GetEntityListCountOutsideProjects(ctx context.Context, category string,
	filters map[string]interface{}) (int, error) {
	entities, err := f.listEntitiesOutsideProjects(category, filters)
	if err != nil {
		return 0, err
	}
	return len(entities), nil
}

// GetEntityListOutsideProjects retrieves a page of the entities of a category that belong to no
// project.
func (f *entityFileBasedStore) GetEntityListOutsideProjects(ctx context.Context, category string,
	limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	entities, err := f.listEntitiesOutsideProjects(category, filters)
	if err != nil {
		return nil, err
	}
	return applyPagination(entities, limit, offset), nil
}

// listEntitiesOutsideProjects returns the entities of a category that belong to no project and match
// the filters.
func (f *entityFileBasedStore) listEntitiesOutsideProjects(category string,
	filters map[string]interface{}) ([]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}
	entities := make([]providers.Entity, 0)
	for _, resource := range resources {
		e := resource.Entity
		if string(e.Category) != category || e.ProjectID != "" {
			continue
		}
		if matchesFilters(mergeJSONObjects(e.Attributes, e.SystemAttributes), filters) {
			entities = append(entities, e)
		}
	}
	return entities, nil
}

// ProjectHasEntities reports whether any entity, of any category, is in a project.
func (f *entityFileBasedStore) ProjectHasEntities(ctx context.Context, projectID string) (bool, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return false, err
	}
	for _, resource := range resources {
		if resource.Entity.ProjectID == projectID {
			return true, nil
		}
	}
	return false, nil
}

// listProjectEntities returns the entities of a category in a project, narrowed to the given
// organization units when ouIDs is not nil.
func (f *entityFileBasedStore) listProjectEntities(category, projectID string, ouIDs []string) (
	[]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}
	entities := make([]providers.Entity, 0)
	for _, resource := range resources {
		e := resource.Entity
		if string(e.Category) != category || e.ProjectID != projectID ||
			(ouIDs != nil && !slices.Contains(ouIDs, e.OUID)) {
			continue
		}
		entities = append(entities, e)
	}
	return entities, nil
}

// GetEntityListByOUIDs retrieves entities scoped to OU IDs with pagination and filtering.
func (f *entityFileBasedStore) GetEntityListByOUIDs(ctx context.Context, category string,
	ouIDs []string, limit, offset int, filters map[string]interface{}) ([]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	ouIDSet := make(map[string]struct{}, len(ouIDs))
	for _, id := range ouIDs {
		ouIDSet[id] = struct{}{}
	}

	entities := make([]providers.Entity, 0)
	for _, resource := range resources {
		if string(resource.Entity.Category) != category {
			continue
		}
		if _, ok := ouIDSet[resource.Entity.OUID]; !ok {
			continue
		}
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, filters) {
			entities = append(entities, resource.Entity)
		}
	}

	return applyPagination(entities, limit, offset), nil
}

// GetEntityListCountBySystemAttributes retrieves the number of entities a system attribute query
// selects from the file store.
func (f *entityFileBasedStore) GetEntityListCountBySystemAttributes(ctx context.Context, category string,
	sysQuery SystemAttributeQuery) (int, error) {
	entities, err := f.listBySystemAttributes(category, sysQuery)
	if err != nil {
		return 0, err
	}
	return len(entities), nil
}

// GetEntityListBySystemAttributes retrieves the entities a system attribute query selects from the
// file store, with pagination.
func (f *entityFileBasedStore) GetEntityListBySystemAttributes(ctx context.Context, category string,
	sysQuery SystemAttributeQuery, limit, offset int) ([]providers.Entity, error) {
	entities, err := f.listBySystemAttributes(category, sysQuery)
	if err != nil {
		return nil, err
	}
	return applyPagination(entities, limit, offset), nil
}

// GetEntityListCountBySystemAttributesAndOUIDs retrieves the number of entities a system attribute query
// selects within the given organization units from the file store.
func (f *entityFileBasedStore) GetEntityListCountBySystemAttributesAndOUIDs(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, ouIDs []string) (int, error) {
	entities, err := f.listBySystemAttributesInOUs(category, sysQuery, ouIDs)
	if err != nil {
		return 0, err
	}
	return len(entities), nil
}

// GetEntityListBySystemAttributesAndOUIDs retrieves the entities a system attribute query selects within
// the given organization units from the file store, with pagination.
func (f *entityFileBasedStore) GetEntityListBySystemAttributesAndOUIDs(ctx context.Context,
	category string, sysQuery SystemAttributeQuery, ouIDs []string, limit, offset int) (
	[]providers.Entity, error) {
	entities, err := f.listBySystemAttributesInOUs(category, sysQuery, ouIDs)
	if err != nil {
		return nil, err
	}
	return applyPagination(entities, limit, offset), nil
}

// GetEntityListByType retrieves up to limit entities of a category that are of the given type from the
// file store.
func (f *entityFileBasedStore) GetEntityListByType(ctx context.Context, category, entityType string,
	limit int) ([]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	entities := make([]providers.Entity, 0)
	for _, resource := range resources {
		if string(resource.Entity.Category) == category && resource.Entity.Type == entityType {
			entities = append(entities, resource.Entity)
		}
	}
	return applyPagination(entities, limit, 0), nil
}

// listBySystemAttributesInOUs returns the entities a system attribute query selects that belong to one
// of the given organization units.
func (f *entityFileBasedStore) listBySystemAttributesInOUs(category string,
	sysQuery SystemAttributeQuery, ouIDs []string) ([]providers.Entity, error) {
	entities, err := f.listBySystemAttributes(category, sysQuery)
	if err != nil {
		return nil, err
	}

	ouIDSet := make(map[string]struct{}, len(ouIDs))
	for _, id := range ouIDs {
		ouIDSet[id] = struct{}{}
	}
	inOUs := make([]providers.Entity, 0, len(entities))
	for _, e := range entities {
		if _, ok := ouIDSet[e.OUID]; ok {
			inOUs = append(inOUs, e)
		}
	}
	return inOUs, nil
}

// listBySystemAttributes returns the entities of a category that a system attribute query selects. The
// system attribute values are matched against the system attributes only, and the other filters the
// way the list filters match them.
func (f *entityFileBasedStore) listBySystemAttributes(category string,
	sysQuery SystemAttributeQuery) ([]providers.Entity, error) {
	resources, err := f.listEntityResources()
	if err != nil {
		return nil, err
	}

	entities := make([]providers.Entity, 0)
	for _, resource := range resources {
		if string(resource.Entity.Category) != category {
			continue
		}
		if len(sysQuery.SystemAttributes) == 0 ||
			!matchesFilters(resource.Entity.SystemAttributes, sysQuery.SystemAttributes) {
			continue
		}
		combined := mergeJSONObjects(resource.Entity.Attributes, resource.Entity.SystemAttributes)
		if matchesFilters(combined, sysQuery.Attributes) {
			entities = append(entities, resource.Entity)
		}
	}
	return entities, nil
}

// GetGroupCountForEntity returns 0 for file-based store (groups are for mutable entities only).
func (f *entityFileBasedStore) GetGroupCountForEntity(ctx context.Context, entityID string) (int, error) {
	return 0, nil
}

// GetEntityGroups returns empty for file-based store (groups are for mutable entities only).
func (f *entityFileBasedStore) GetEntityGroups(ctx context.Context, entityID string,
	limit, offset int) ([]providers.EntityGroup, error) {
	return []providers.EntityGroup{}, nil
}

// ValidateEntityIDs checks if all provided entity IDs exist.
func (f *entityFileBasedStore) ValidateEntityIDs(ctx context.Context, entityIDs []string) ([]string, error) {
	invalid := make([]string, 0)
	for _, id := range entityIDs {
		_, err := f.GetEntity(ctx, id)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				invalid = append(invalid, id)
				continue
			}
			return nil, err
		}
	}
	return invalid, nil
}

// GetEntitiesByIDs retrieves entities by a list of IDs from the file store.
func (f *entityFileBasedStore) GetEntitiesByIDs(ctx context.Context, entityIDs []string) ([]providers.Entity, error) {
	if len(entityIDs) == 0 {
		return []providers.Entity{}, nil
	}

	entities := make([]providers.Entity, 0, len(entityIDs))
	for _, id := range entityIDs {
		entity, err := f.GetEntity(ctx, id)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				continue
			}
			return nil, err
		}
		entities = append(entities, entity)
	}

	return entities, nil
}

// ValidateEntityIDsInOUs checks which of the provided entity IDs belong to the given OU scope.
func (f *entityFileBasedStore) ValidateEntityIDsInOUs(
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
		e, err := f.GetEntity(ctx, id)
		if err != nil {
			if errors.Is(err, ErrEntityNotFound) {
				outOfScope = append(outOfScope, id)
				continue
			}
			return nil, err
		}
		if !ouSet[e.OUID] {
			outOfScope = append(outOfScope, id)
		}
	}
	return outOfScope, nil
}

// IsEntityDeclarative checks if an entity exists in the file store (all file entities are declarative).
func (f *entityFileBasedStore) IsEntityDeclarative(ctx context.Context, id string) (bool, error) {
	_, err := f.GetEntity(ctx, id)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrEntityNotFound) {
		return false, nil
	}
	return false, err
}

// GetIndexedAttributes returns nil for file-based store (no indexed attributes).
func (f *entityFileBasedStore) GetIndexedAttributes() map[string]bool {
	return nil
}

// LoadIndexedAttributes is a no-op for the file-based store.
func (f *entityFileBasedStore) LoadIndexedAttributes(_ []string) error {
	return nil
}

// listEntityResources lists all entity resources from the in-memory store.
func (f *entityFileBasedStore) listEntityResources() ([]*entityStoreEntry, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	resources := make([]*entityStoreEntry, 0, len(list))
	for _, item := range list {
		resource, ok := item.Data.(*entityStoreEntry)
		if !ok {
			declarativeresource.LogTypeAssertionError("entity", item.ID.ID)
			return nil, errors.New("entity data corrupted")
		}
		resources = append(resources, resource)
	}

	return resources, nil
}

func applyPagination(entities []providers.Entity, limit, offset int) []providers.Entity {
	if limit < 0 {
		return []providers.Entity{}
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(entities) {
		return []providers.Entity{}
	}

	end := offset + limit
	if limit == 0 {
		end = len(entities)
	}
	if end > len(entities) {
		end = len(entities)
	}

	return entities[offset:end]
}

// mergeJSONObjects merges two JSON objects into one. Keys in override take precedence over base.
func mergeJSONObjects(base, override json.RawMessage) json.RawMessage {
	if len(base) == 0 {
		return override
	}
	if len(override) == 0 {
		return base
	}
	var baseMap, overrideMap map[string]interface{}
	if err := json.Unmarshal(base, &baseMap); err != nil {
		return base
	}
	if err := json.Unmarshal(override, &overrideMap); err != nil {
		return base
	}
	for k, v := range overrideMap {
		baseMap[k] = v
	}
	merged, err := json.Marshal(baseMap)
	if err != nil {
		return base
	}
	return merged
}

func matchesFilters(attributes json.RawMessage, filters map[string]interface{}) bool {
	if len(filters) == 0 {
		return true
	}
	if len(attributes) == 0 {
		return false
	}

	var attrsMap map[string]interface{}
	if err := json.Unmarshal(attributes, &attrsMap); err != nil {
		return false
	}

	for key, expected := range filters {
		value, ok := getNestedValue(attrsMap, key)
		if !ok || !matchesValue(value, expected) {
			return false
		}
	}

	return true
}

// matchesValue reports whether an attribute value matches a filter value. An array matches when
// any of its elements does, the same way the DB store indexes each array element separately.
func matchesValue(value interface{}, expected interface{}) bool {
	items, ok := value.([]interface{})
	if !ok {
		return valuesEqual(value, expected)
	}
	for _, item := range items {
		if valuesEqual(item, expected) {
			return true
		}
	}
	return false
}

func getNestedValue(data map[string]interface{}, key string) (interface{}, bool) {
	parts := strings.Split(key, ".")
	current := interface{}(data)

	for _, part := range parts {
		obj, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		value, exists := obj[part]
		if !exists {
			return nil, false
		}
		current = value
	}

	return current, true
}

func valuesEqual(actual interface{}, expected interface{}) bool {
	switch actualValue := actual.(type) {
	case float64:
		switch expectedValue := expected.(type) {
		case int64:
			return actualValue == float64(expectedValue)
		case float64:
			return actualValue == expectedValue
		case int:
			return actualValue == float64(expectedValue)
		}
	case string:
		if expectedValue, ok := expected.(string); ok {
			return actualValue == expectedValue
		}
	case bool:
		if expectedValue, ok := expected.(bool); ok {
			return actualValue == expectedValue
		}
	}

	return false
}
