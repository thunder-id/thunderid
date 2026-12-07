// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package layoutmgt

import (
	"context"
	"errors"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
)

type layoutFileBasedStore struct {
	*declarativeresource.GenericFileBasedStore
}

// Create implements declarativeresource.Storer interface for resource loader
func (f *layoutFileBasedStore) Create(id string, data interface{}) error {
	// The declarative loader has no request behind it, so the configured identifier applies.
	ctx := context.Background()
	layout, ok := data.(*Layout)
	if !ok {
		declarativeresource.LogTypeAssertionError("layout", id)
		return errors.New("invalid data type: expected *Layout")
	}
	createReq := CreateLayoutRequest{
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		ProjectID:   layout.ProjectID,
		Layout:      layout.Layout,
	}
	return f.CreateLayout(ctx, id, createReq)
}

// CreateLayout implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) CreateLayout(ctx context.Context, id string, layout CreateLayoutRequest) error {
	layoutData := &Layout{
		ID:          id,
		Handle:      layout.Handle,
		DisplayName: layout.DisplayName,
		Description: layout.Description,
		ProjectID:   layout.ProjectID,
		Layout:      layout.Layout,
		CreatedAt:   "",
		UpdatedAt:   "",
	}
	return f.GenericFileBasedStore.Create(id, layoutData)
}

// DeleteLayout implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) DeleteLayout(ctx context.Context, id string) error {
	return errors.New("deleteLayout is not supported in file-based store")
}

// GetLayout implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayout(ctx context.Context, id string) (Layout, error) {
	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		return Layout{}, errLayoutNotFound
	}
	layout, ok := data.(*Layout)
	if !ok {
		declarativeresource.LogTypeAssertionError("layout", id)
		return Layout{}, errors.New("layout data corrupted")
	}
	return *layout, nil
}

// GetLayoutList implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayoutList(ctx context.Context, limit, offset int) ([]Layout, error) {
	// Validate input parameters to prevent panics
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		return []Layout{}, nil
	}

	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	layoutList := make([]Layout, 0)
	for _, item := range list {
		if layout, ok := item.Data.(*Layout); ok {
			layoutList = append(layoutList, *layout)
		}
	}

	// Apply pagination
	start := offset
	if start >= len(layoutList) {
		return []Layout{}, nil
	}

	end := start + limit
	if end > len(layoutList) {
		end = len(layoutList)
	}
	return layoutList[start:end], nil
}

// GetLayoutListByProject implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayoutListByProject(ctx context.Context, projectID string, limit, offset int) (
	[]Layout, error) {
	layouts, err := f.layoutsByProject(projectID)
	if err != nil {
		return nil, err
	}

	start := max(offset, 0)
	if start >= len(layouts) {
		return []Layout{}, nil
	}
	end := min(start+max(limit, 0), len(layouts))
	return layouts[start:end], nil
}

// GetLayoutListCountByProject implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayoutListCountByProject(ctx context.Context, projectID string) (int, error) {
	layouts, err := f.layoutsByProject(projectID)
	if err != nil {
		return 0, err
	}
	return len(layouts), nil
}

// GetLayoutListOutsideProjects implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayoutListOutsideProjects(ctx context.Context, limit, offset int) ([]Layout,
	error) {
	return f.GetLayoutListByProject(ctx, "", limit, offset)
}

// GetLayoutListCountOutsideProjects implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayoutListCountOutsideProjects(ctx context.Context) (int, error) {
	return f.GetLayoutListCountByProject(ctx, "")
}

// layoutsByProject returns the declarative layouts of a project.
func (f *layoutFileBasedStore) layoutsByProject(projectID string) ([]Layout, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}

	layouts := make([]Layout, 0, len(list))
	for _, item := range list {
		if layout, ok := item.Data.(*Layout); ok && layout.ProjectID == projectID {
			layouts = append(layouts, *layout)
		}
	}
	return layouts, nil
}

// GetLayoutListCount implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) GetLayoutListCount(ctx context.Context) (int, error) {
	count, err := f.GenericFileBasedStore.Count()
	if err != nil {
		return 0, err
	}
	return count, nil
}

// IsLayoutExist implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) IsLayoutExist(ctx context.Context, id string) (bool, error) {
	_, err := f.GetLayout(ctx, id)
	if err != nil {
		return false, nil
	}
	return true, nil
}

// UpdateLayout implements layoutMgtStoreInterface.
func (f *layoutFileBasedStore) UpdateLayout(ctx context.Context, id string, layout UpdateLayoutRequest) error {
	return errors.New("updateLayout is not supported in file-based store")
}

// IsLayoutDeclarative checks if a layout is immutable (in file-based store, all layouts are immutable).
func (f *layoutFileBasedStore) IsLayoutDeclarative(ctx context.Context, id string) bool {
	return true
}

// IsLayoutHandleConflict checks if a layout handle already exists (excluding a specific ID).
func (f *layoutFileBasedStore) IsLayoutHandleConflict(ctx context.Context, handle string, excludeID string) (bool,
	error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return false, err
	}
	for _, item := range list {
		if layout, ok := item.Data.(*Layout); ok {
			if layout.Handle == handle && layout.ID != excludeID {
				return true, nil
			}
		}
	}
	return false, nil
}

// newLayoutFileBasedStore creates a new instance of a file-based store.
func newLayoutFileBasedStore() layoutMgtStoreInterface {
	genericStore := declarativeresource.NewGenericFileBasedStore(entity.KeyTypeLayout)
	return &layoutFileBasedStore{
		GenericFileBasedStore: genericStore,
	}
}
