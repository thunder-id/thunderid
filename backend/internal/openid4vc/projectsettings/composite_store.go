// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"errors"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
)

// compositeOpenID4VCSettingsStore combines the file-based (immutable) and database (mutable) stores.
//   - Reads query both stores and merge the results
//   - Writes only go to the database store
//   - Declarative settings records cannot be updated or deleted
type compositeOpenID4VCSettingsStore struct {
	fileStore openID4VCSettingsStoreInterface
	dbStore   openID4VCSettingsStoreInterface
}

// newCompositeOpenID4VCSettingsStore creates a composite store.
func newCompositeOpenID4VCSettingsStore(
	fileStore, dbStore openID4VCSettingsStoreInterface) *compositeOpenID4VCSettingsStore {
	return &compositeOpenID4VCSettingsStore{fileStore: fileStore, dbStore: dbStore}
}

// GetSettingsListCount returns the number of settings records in both stores.
func (c *compositeOpenID4VCSettingsStore) GetSettingsListCount(ctx context.Context) (int, error) {
	return declarativeresource.CompositeMergeCountHelper(
		func() (int, error) { return c.dbStore.GetSettingsListCount(ctx) },
		func() (int, error) { return c.fileStore.GetSettingsListCount(ctx) },
	)
}

// GetSettingsList returns a page of the settings records of both stores, applying the composite record limit.
func (c *compositeOpenID4VCSettingsStore) GetSettingsList(
	ctx context.Context, limit, offset int) ([]OpenID4VCSettings, error) {
	items, limitExceeded, err := declarativeresource.CompositeMergeListHelperWithLimit(
		func() (int, error) { return c.dbStore.GetSettingsListCount(ctx) },
		func() (int, error) { return c.fileStore.GetSettingsListCount(ctx) },
		func(count int) ([]OpenID4VCSettings, error) { return c.dbStore.GetSettingsList(ctx, count, 0) },
		func(count int) ([]OpenID4VCSettings, error) { return c.fileStore.GetSettingsList(ctx, count, 0) },
		mergeAndDeduplicateSettings,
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

// CreateSettings creates a settings record in the database store. Conflicts are checked by the service.
func (c *compositeOpenID4VCSettingsStore) CreateSettings(ctx context.Context, profile OpenID4VCSettings) error {
	return c.dbStore.CreateSettings(ctx, profile)
}

// GetSettings returns a settings record from the database store, or else from the file store.
func (c *compositeOpenID4VCSettingsStore) GetSettings(ctx context.Context, id string) (OpenID4VCSettings, error) {
	return declarativeresource.CompositeGetHelper(
		func() (OpenID4VCSettings, error) {
			profile, err := c.dbStore.GetSettings(ctx, id)
			profile.IsReadOnly = false
			return profile, err
		},
		func() (OpenID4VCSettings, error) {
			profile, err := c.fileStore.GetSettings(ctx, id)
			profile.IsReadOnly = true
			return profile, err
		},
		errSettingsNotFound,
	)
}

// GetSettingsByProject returns the settings record of a project from the file store, or else from the database
// store. A project has one settings record across both stores.
func (c *compositeOpenID4VCSettingsStore) GetSettingsByProject(ctx context.Context, projectID string) (
	OpenID4VCSettings, error) {
	profile, err := c.fileStore.GetSettingsByProject(ctx, projectID)
	if err == nil {
		profile.IsReadOnly = true
		return profile, nil
	}
	if !errors.Is(err, errSettingsNotFound) {
		return OpenID4VCSettings{}, err
	}
	profile, err = c.dbStore.GetSettingsByProject(ctx, projectID)
	if err != nil {
		return OpenID4VCSettings{}, err
	}
	profile.IsReadOnly = false
	return profile, nil
}

// IsSettingsExist reports whether a settings record exists in either store.
func (c *compositeOpenID4VCSettingsStore) IsSettingsExist(ctx context.Context, id string) (bool, error) {
	exists, err := c.dbStore.IsSettingsExist(ctx, id)
	if err != nil || exists {
		return exists, err
	}
	return c.fileStore.IsSettingsExist(ctx, id)
}

// UpdateSettings updates a settings record in the database store. A declarative settings record is refused.
func (c *compositeOpenID4VCSettingsStore) UpdateSettings(
	ctx context.Context, id string, settings json.RawMessage) error {
	return declarativeresource.CompositeUpdateHelper(
		settings,
		func(json.RawMessage) string { return id },
		func(id string) (bool, error) { return c.fileStore.IsSettingsExist(ctx, id) },
		func(json.RawMessage) error { return c.dbStore.UpdateSettings(ctx, id, settings) },
		errCannotUpdateDeclarativeSettings,
	)
}

// DeleteSettings deletes a settings record from the database store. A declarative settings record is refused.
func (c *compositeOpenID4VCSettingsStore) DeleteSettings(ctx context.Context, id string) error {
	return declarativeresource.CompositeDeleteHelper(
		id,
		func(id string) (bool, error) { return c.fileStore.IsSettingsExist(ctx, id) },
		func(id string) error { return c.dbStore.DeleteSettings(ctx, id) },
		errCannotDeleteDeclarativeSettings,
	)
}

// IsSettingsDeclarative reports whether a settings record is in the file store.
func (c *compositeOpenID4VCSettingsStore) IsSettingsDeclarative(ctx context.Context, id string) bool {
	exists, err := c.fileStore.IsSettingsExist(ctx, id)
	return err == nil && exists
}

// mergeAndDeduplicateSettings merges the settings records of both stores. A declarative settings record takes
// precedence
// over a database settings record with the same ID.
func mergeAndDeduplicateSettings(dbSettings, fileSettings []OpenID4VCSettings) []OpenID4VCSettings {
	seen := make(map[string]bool)
	merged := make([]OpenID4VCSettings, 0, len(dbSettings)+len(fileSettings))
	for i := range fileSettings {
		if !seen[fileSettings[i].ID] {
			fileSettings[i].IsReadOnly = true
			merged = append(merged, fileSettings[i])
			seen[fileSettings[i].ID] = true
		}
	}
	for i := range dbSettings {
		if !seen[dbSettings[i].ID] {
			dbSettings[i].IsReadOnly = false
			merged = append(merged, dbSettings[i])
			seen[dbSettings[i].ID] = true
		}
	}
	return merged
}
