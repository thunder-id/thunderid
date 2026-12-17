// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package layoutmgt

import (
	"context"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
)

// compositeLayoutStore implements a composite store that combines file-based (immutable) and
// database (mutable) stores.
// - Read operations query both stores and merge results
// - Write operations (Create/Update/Delete) only affect the database store
// - Declarative layouts (from YAML files) cannot be modified or deleted
type compositeLayoutStore struct {
	fileStore layoutMgtStoreInterface
	dbStore   layoutMgtStoreInterface
}

// newCompositeLayoutStore creates a new composite store with both file-based and database stores.
func newCompositeLayoutStore(fileStore, dbStore layoutMgtStoreInterface) *compositeLayoutStore {
	return &compositeLayoutStore{
		fileStore: fileStore,
		dbStore:   dbStore,
	}
}

// GetLayoutListCount retrieves the total count of layouts from both stores.
func (c *compositeLayoutStore) GetLayoutListCount(ctx context.Context) (int, error) {
	return declarativeresource.CompositeMergeCountHelper(
		func() (int, error) { return c.dbStore.GetLayoutListCount(ctx) },
		func() (int, error) { return c.fileStore.GetLayoutListCount(ctx) },
	)
}

// GetLayoutList retrieves layouts from both stores with pagination.
// Applies the 1000-record limit in composite mode to prevent memory exhaustion.
// Returns errResultLimitExceededInCompositeMode if the limit is exceeded.
func (c *compositeLayoutStore) GetLayoutList(ctx context.Context, limit, offset int) ([]Layout, error) {
	items, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetLayoutListCount(ctx) },
		func() (int, error) { return c.fileStore.GetLayoutListCount(ctx) },
		func(count int) ([]Layout, error) { return c.dbStore.GetLayoutList(ctx, count, 0) },
		func(count int) ([]Layout, error) { return c.fileStore.GetLayoutList(ctx, count, 0) },
		mergeAndDeduplicateLayouts,
		limit,
		offset,
		serverconst.MaxCompositeStoreRecords, // Apply 1000-record limit
	)
	if err != nil {
		return nil, err
	}
	// Return limit exceeded as an error
	if limitExceeded {
		return nil, errResultLimitExceededInCompositeMode
	}
	return items, nil
}

// GetLayoutListCountByProject retrieves the number of layouts of a project from both stores. A layout ID
// is unique across the stores, so the counts add up exactly.
func (c *compositeLayoutStore) GetLayoutListCountByProject(ctx context.Context, projectID string) (int, error) {
	return declarativeresource.CompositeMergeCountHelper(
		func() (int, error) { return c.dbStore.GetLayoutListCountByProject(ctx, projectID) },
		func() (int, error) { return c.fileStore.GetLayoutListCountByProject(ctx, projectID) },
	)
}

// GetLayoutListByProject retrieves a page of the layouts of a project from both stores, applying the same
// record limit as GetLayoutList.
func (c *compositeLayoutStore) GetLayoutListByProject(ctx context.Context, projectID string, limit, offset int) (
	[]Layout, error) {
	items, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetLayoutListCountByProject(ctx, projectID) },
		func() (int, error) { return c.fileStore.GetLayoutListCountByProject(ctx, projectID) },
		func(count int) ([]Layout, error) { return c.dbStore.GetLayoutListByProject(ctx, projectID, count, 0) },
		func(count int) ([]Layout, error) { return c.fileStore.GetLayoutListByProject(ctx, projectID, count, 0) },
		mergeAndDeduplicateLayouts,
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
	return items, nil
}

// GetLayoutListCountOutsideProjects retrieves the number of layouts that belong to no project from both
// stores.
func (c *compositeLayoutStore) GetLayoutListCountOutsideProjects(ctx context.Context) (int, error) {
	return declarativeresource.CompositeMergeCountHelper(
		func() (int, error) { return c.dbStore.GetLayoutListCountOutsideProjects(ctx) },
		func() (int, error) { return c.fileStore.GetLayoutListCountOutsideProjects(ctx) },
	)
}

// GetLayoutListOutsideProjects retrieves a page of the layouts that belong to no project from both stores,
// applying the same record limit as GetLayoutList.
func (c *compositeLayoutStore) GetLayoutListOutsideProjects(ctx context.Context, limit, offset int) (
	[]Layout, error) {
	items, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetLayoutListCountOutsideProjects(ctx) },
		func() (int, error) { return c.fileStore.GetLayoutListCountOutsideProjects(ctx) },
		func(count int) ([]Layout, error) { return c.dbStore.GetLayoutListOutsideProjects(ctx, count, 0) },
		func(count int) ([]Layout, error) { return c.fileStore.GetLayoutListOutsideProjects(ctx, count, 0) },
		mergeAndDeduplicateLayouts,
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
	return items, nil
}

// CreateLayout creates a new layout in the database store only.
// Conflict checking is handled at the service layer.
func (c *compositeLayoutStore) CreateLayout(ctx context.Context, id string, layout CreateLayoutRequest) error {
	return c.dbStore.CreateLayout(ctx, id, layout)
}

// GetLayout retrieves a layout by ID from either store.
// Checks database store first, then falls back to file store (declarative).
func (c *compositeLayoutStore) GetLayout(ctx context.Context, id string) (Layout, error) {
	layout, err := declarativeresource.CompositeGetHelper(
		func() (Layout, error) {
			layout, err := c.dbStore.GetLayout(ctx, id)
			if err != nil {
				return Layout{}, err
			}
			layout.IsReadOnly = false
			return layout, nil
		},
		func() (Layout, error) {
			layout, err := c.fileStore.GetLayout(ctx, id)
			if err != nil {
				return Layout{}, err
			}
			layout.IsReadOnly = true
			return layout, nil
		},
		errLayoutNotFound,
	)
	return layout, err
}

// IsLayoutExist checks if a layout exists in either store.
func (c *compositeLayoutStore) IsLayoutExist(ctx context.Context, id string) (bool, error) {
	// Check database store first
	exists, err := c.dbStore.IsLayoutExist(ctx, id)
	if err != nil {
		return false, err
	}
	if exists {
		return true, nil
	}

	// Check file store
	return c.fileStore.IsLayoutExist(ctx, id)
}

// UpdateLayout updates a layout in the database store only.
// Returns an error if the layout is declarative (immutable).
func (c *compositeLayoutStore) UpdateLayout(ctx context.Context, id string, layout UpdateLayoutRequest) error {
	return declarativeresource.CompositeUpdateHelper(
		layout,
		func(UpdateLayoutRequest) string { return id },
		func(id string) (bool, error) { return c.fileStore.IsLayoutExist(ctx, id) },
		func(UpdateLayoutRequest) error { return c.dbStore.UpdateLayout(ctx, id, layout) },
		errCannotUpdateDeclarativeLayout,
	)
}

// DeleteLayout deletes a layout from the database store only.
// Returns an error if the layout is declarative (immutable).
func (c *compositeLayoutStore) DeleteLayout(ctx context.Context, id string) error {
	return declarativeresource.CompositeDeleteHelper(
		id,
		func(id string) (bool, error) { return c.fileStore.IsLayoutExist(ctx, id) },
		func(id string) error { return c.dbStore.DeleteLayout(ctx, id) },
		errCannotDeleteDeclarativeLayout,
	)
}

// IsLayoutDeclarative checks if a layout is immutable (exists in file store).
func (c *compositeLayoutStore) IsLayoutDeclarative(ctx context.Context, id string) bool {
	exists, err := c.fileStore.IsLayoutExist(ctx, id)
	return err == nil && exists
}

// IsLayoutHandleConflict checks if a layout handle conflicts in either store.
func (c *compositeLayoutStore) IsLayoutHandleConflict(ctx context.Context, handle string, excludeID string) (bool,
	error) {
	// Check file store first
	conflict, err := c.fileStore.IsLayoutHandleConflict(ctx, handle, excludeID)
	if err != nil {
		return false, err
	}
	if conflict {
		return true, nil
	}
	// Then check db store
	return c.dbStore.IsLayoutHandleConflict(ctx, handle, excludeID)
}

// mergeAndDeduplicateLayouts merges layouts from DB and file stores, removing duplicates.
// File store (declarative) layouts take precedence over DB layouts with the same ID.
func mergeAndDeduplicateLayouts(dbLayouts, fileLayouts []Layout) []Layout {
	// Create a map to track IDs we've seen
	seen := make(map[string]bool)
	merged := make([]Layout, 0, len(dbLayouts)+len(fileLayouts))

	// Add file-based (declarative) layouts first (they take precedence)
	for i := range fileLayouts {
		if !seen[fileLayouts[i].ID] {
			fileLayouts[i].IsReadOnly = true
			merged = append(merged, fileLayouts[i])
			seen[fileLayouts[i].ID] = true
		}
	}

	// Add database layouts (skip if already added from file store)
	for i := range dbLayouts {
		if !seen[dbLayouts[i].ID] {
			dbLayouts[i].IsReadOnly = false
			merged = append(merged, dbLayouts[i])
			seen[dbLayouts[i].ID] = true
		}
	}

	return merged
}
