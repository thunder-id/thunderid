// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package notificationtemplate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
)

// templateFileBasedStore holds file-declared templates in memory. Read-only; writes are refused.
type templateFileBasedStore struct {
	*declarativeresource.GenericFileBasedStore
}

// newFileBasedTemplateStore creates a file store over the shared declarative-resource store.
func newFileBasedTemplateStore() *templateFileBasedStore {
	return &templateFileBasedStore{
		GenericFileBasedStore: declarativeresource.NewGenericFileBasedStore(entity.KeyTypeNotificationTemplate),
	}
}

// CreateTemplate refuses: the file store is read-only; only the loader populates it (via put).
func (f *templateFileBasedStore) CreateTemplate(_ context.Context, _ templateDAO) error {
	return errDeclarativeTemplate
}

// GetTemplate returns a declared template by channel and id. Entries are keyed by id in put, so this
// is a direct id lookup rather than a scan.
func (f *templateFileBasedStore) GetTemplate(_ context.Context, channel ChannelType, id string) (templateDAO, error) {
	item, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		if errors.Is(err, entity.ErrEntityNotFound) {
			return templateDAO{}, errTemplateNotFound
		}
		return templateDAO{}, err
	}
	t, ok := item.(*templateDAO)
	if !ok {
		declarativeresource.LogTypeAssertionError(paramTypeNotificationTemplate, id)
		return templateDAO{}, errTemplateNotFound
	}
	if t.Channel != channel {
		return templateDAO{}, errTemplateNotFound
	}
	return *t, nil
}

// GetTemplateByHandle returns a declared template by channel and handle.
func (f *templateFileBasedStore) GetTemplateByHandle(_ context.Context, channel ChannelType, handle string) (
	templateDAO, error) {
	all, err := f.listAll()
	if err != nil {
		return templateDAO{}, err
	}
	for _, t := range all {
		if t.Channel == channel && t.Handle == handle {
			return t, nil
		}
	}
	return templateDAO{}, errTemplateNotFound
}

// ListTemplates returns a page of declared templates of a channel.
func (f *templateFileBasedStore) ListTemplates(_ context.Context, channel ChannelType, limit, offset int) (
	[]templateDAO, error) {
	filtered, err := f.listByChannel(channel)
	if err != nil {
		return nil, err
	}
	if offset >= len(filtered) {
		return []templateDAO{}, nil
	}
	end := min(offset+limit, len(filtered))
	return filtered[offset:end], nil
}

// CountTemplates returns the number of declared templates of a channel.
func (f *templateFileBasedStore) CountTemplates(_ context.Context, channel ChannelType) (int, error) {
	filtered, err := f.listByChannel(channel)
	if err != nil {
		return 0, err
	}
	return len(filtered), nil
}

// ListTemplatesOutsideProjects returns a page of the declared templates of a channel that belong to no
// project.
func (f *templateFileBasedStore) ListTemplatesOutsideProjects(ctx context.Context, channel ChannelType,
	limit, offset int) ([]templateDAO, error) {
	return f.ListTemplatesByProject(ctx, channel, "", limit, offset)
}

// CountTemplatesOutsideProjects returns the number of declared templates of a channel that belong to no
// project.
func (f *templateFileBasedStore) CountTemplatesOutsideProjects(ctx context.Context, channel ChannelType) (
	int, error) {
	return f.CountTemplatesByProject(ctx, channel, "")
}

// ListTemplatesByOUIDs returns a page of the declared templates of a channel the given organization units
// own.
func (f *templateFileBasedStore) ListTemplatesByOUIDs(_ context.Context, channel ChannelType, ouIDs []string,
	limit, offset int) ([]templateDAO, error) {
	filtered, err := f.listByChannelAndOUs(channel, ouIDs)
	if err != nil {
		return nil, err
	}
	if offset >= len(filtered) {
		return []templateDAO{}, nil
	}
	end := min(offset+limit, len(filtered))
	return filtered[offset:end], nil
}

// CountTemplatesByOUIDs returns the number of declared templates of a channel the given organization units
// own.
func (f *templateFileBasedStore) CountTemplatesByOUIDs(_ context.Context, channel ChannelType, ouIDs []string) (
	int, error) {
	filtered, err := f.listByChannelAndOUs(channel, ouIDs)
	if err != nil {
		return 0, err
	}
	return len(filtered), nil
}

// ListTemplatesByProject returns a page of the declared templates of a channel in a project.
func (f *templateFileBasedStore) ListTemplatesByProject(_ context.Context, channel ChannelType, projectID string,
	limit, offset int) ([]templateDAO, error) {
	filtered, err := f.listByChannelAndProject(channel, projectID)
	if err != nil {
		return nil, err
	}
	if offset >= len(filtered) {
		return []templateDAO{}, nil
	}
	end := min(offset+limit, len(filtered))
	return filtered[offset:end], nil
}

// CountTemplatesByProject returns the number of declared templates of a channel in a project.
func (f *templateFileBasedStore) CountTemplatesByProject(_ context.Context, channel ChannelType,
	projectID string) (int, error) {
	filtered, err := f.listByChannelAndProject(channel, projectID)
	if err != nil {
		return 0, err
	}
	return len(filtered), nil
}

// UpdateTemplate refuses; declared templates are read-only.
func (f *templateFileBasedStore) UpdateTemplate(_ context.Context, _ templateDAO) error {
	return errDeclarativeTemplate
}

// DeleteTemplate refuses; declared templates are read-only.
func (f *templateFileBasedStore) DeleteTemplate(_ context.Context, _ ChannelType, _ string) error {
	return errDeclarativeTemplate
}

// IsHandleExists reports whether a declared template in the channel already uses the handle.
func (f *templateFileBasedStore) IsHandleExists(_ context.Context, channel ChannelType, handle string) (bool, error) {
	all, err := f.listAll()
	if err != nil {
		return false, err
	}
	for _, t := range all {
		if t.Channel == channel && t.Handle == handle {
			return true, nil
		}
	}
	return false, nil
}

// Create is the declarative loader's sink: it converts a validated declaration to a DAO and stores it.
// The loader's Validator has already validated and deduped the declaration.
func (f *templateFileBasedStore) Create(_ string, data interface{}) error {
	declared, ok := data.(*declaredNotificationTemplate)
	if !ok {
		return fmt.Errorf("invalid data type: expected *declaredNotificationTemplate")
	}
	dao, err := declaredToDAO(declared)
	if err != nil {
		return err
	}
	return f.put(dao)
}

// put records a declared template; the loader's only way in. Declared templates are always read-only.
func (f *templateFileBasedStore) put(t templateDAO) error {
	stored := t
	stored.IsReadOnly = true
	return f.GenericFileBasedStore.Create(t.ID, &stored)
}

// listAll returns every declared template across all channels.
func (f *templateFileBasedStore) listAll() ([]templateDAO, error) {
	entries, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}
	templates := make([]templateDAO, 0, len(entries))
	for _, item := range entries {
		t, ok := item.Data.(*templateDAO)
		if !ok {
			declarativeresource.LogTypeAssertionError(paramTypeNotificationTemplate, "")
			continue
		}
		templates = append(templates, *t)
	}
	return templates, nil
}

// listByChannelAndOU returns the declared templates of a channel an organization unit owns, ordered by
// handle for stable pagination.
func (f *templateFileBasedStore) listByChannelAndOUs(channel ChannelType, ouIDs []string) ([]templateDAO, error) {
	inChannel, err := f.listByChannel(channel)
	if err != nil {
		return nil, err
	}
	filtered := make([]templateDAO, 0, len(inChannel))
	for _, t := range inChannel {
		if slices.Contains(ouIDs, t.OUID) {
			filtered = append(filtered, t)
		}
	}
	return filtered, nil
}

// listByChannelAndProject returns the declared templates of a channel in a project, ordered by handle for
// stable pagination.
func (f *templateFileBasedStore) listByChannelAndProject(channel ChannelType, projectID string) (
	[]templateDAO, error) {
	inChannel, err := f.listByChannel(channel)
	if err != nil {
		return nil, err
	}
	filtered := make([]templateDAO, 0, len(inChannel))
	for _, t := range inChannel {
		if t.ProjectID == projectID {
			filtered = append(filtered, t)
		}
	}
	return filtered, nil
}

// listByChannel returns a channel's declared templates, ordered by handle for stable pagination.
func (f *templateFileBasedStore) listByChannel(channel ChannelType) ([]templateDAO, error) {
	all, err := f.listAll()
	if err != nil {
		return nil, err
	}
	filtered := make([]templateDAO, 0, len(all))
	for _, t := range all {
		if t.Channel == channel {
			filtered = append(filtered, t)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].Handle < filtered[j].Handle })
	return filtered, nil
}
