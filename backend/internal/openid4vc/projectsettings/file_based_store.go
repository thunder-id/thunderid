// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"errors"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
)

// openID4VCSettingsFileBasedStore holds the settings records loaded from declarative resource files. They are read
// only.
type openID4VCSettingsFileBasedStore struct {
	*declarativeresource.GenericFileBasedStore
}

// newOpenID4VCSettingsFileBasedStore creates a file-based store.
func newOpenID4VCSettingsFileBasedStore() openID4VCSettingsStoreInterface {
	return &openID4VCSettingsFileBasedStore{
		GenericFileBasedStore: declarativeresource.NewGenericFileBasedStore(entity.KeyTypeOpenID4VCSettings),
	}
}

// Create implements declarativeresource.Storer for the resource loader.
func (f *openID4VCSettingsFileBasedStore) Create(id string, data interface{}) error {
	profile, ok := data.(*OpenID4VCSettings)
	if !ok {
		declarativeresource.LogTypeAssertionError("openid4vc_settings", id)
		return errors.New("invalid data type: expected *OpenID4VCSettings")
	}
	stored := *profile
	stored.ID = id
	// The declarative loader has no request behind it, so the configured identifier applies.
	return f.CreateSettings(context.Background(), stored)
}

// CreateSettings implements openID4VCSettingsStoreInterface.
func (f *openID4VCSettingsFileBasedStore) CreateSettings(_ context.Context, profile OpenID4VCSettings) error {
	stored := profile
	stored.CreatedAt, stored.UpdatedAt = "", ""
	return f.GenericFileBasedStore.Create(profile.ID, &stored)
}

// GetSettings implements openID4VCSettingsStoreInterface.
func (f *openID4VCSettingsFileBasedStore) GetSettings(_ context.Context, id string) (OpenID4VCSettings, error) {
	data, err := f.GenericFileBasedStore.Get(id)
	if err != nil {
		return OpenID4VCSettings{}, errSettingsNotFound
	}
	profile, ok := data.(*OpenID4VCSettings)
	if !ok {
		declarativeresource.LogTypeAssertionError("openid4vc_settings", id)
		return OpenID4VCSettings{}, errors.New("VC settings data corrupted")
	}
	return *profile, nil
}

// GetSettingsByProject implements openID4VCSettingsStoreInterface.
func (f *openID4VCSettingsFileBasedStore) GetSettingsByProject(
	_ context.Context, projectID string) (OpenID4VCSettings, error) {
	profiles, err := f.all()
	if err != nil {
		return OpenID4VCSettings{}, err
	}
	for _, profile := range profiles {
		if profile.ProjectID == projectID {
			return profile, nil
		}
	}
	return OpenID4VCSettings{}, errSettingsNotFound
}

// GetSettingsList implements openID4VCSettingsStoreInterface.
func (f *openID4VCSettingsFileBasedStore) GetSettingsList(
	_ context.Context, limit, offset int) ([]OpenID4VCSettings, error) {
	profiles, err := f.all()
	if err != nil {
		return nil, err
	}
	start := max(offset, 0)
	if limit <= 0 || start >= len(profiles) {
		return []OpenID4VCSettings{}, nil
	}
	end := min(start+limit, len(profiles))
	return profiles[start:end], nil
}

// GetSettingsListCount implements openID4VCSettingsStoreInterface.
func (f *openID4VCSettingsFileBasedStore) GetSettingsListCount(context.Context) (int, error) {
	return f.GenericFileBasedStore.Count()
}

// IsSettingsExist implements openID4VCSettingsStoreInterface.
func (f *openID4VCSettingsFileBasedStore) IsSettingsExist(ctx context.Context, id string) (bool, error) {
	_, err := f.GetSettings(ctx, id)
	return err == nil, nil
}

// UpdateSettings implements openID4VCSettingsStoreInterface. A declarative settings record cannot change.
func (f *openID4VCSettingsFileBasedStore) UpdateSettings(context.Context, string, json.RawMessage) error {
	return errors.New("updateSettings is not supported in file-based store")
}

// DeleteSettings implements openID4VCSettingsStoreInterface. A declarative settings record cannot be deleted.
func (f *openID4VCSettingsFileBasedStore) DeleteSettings(context.Context, string) error {
	return errors.New("deleteSettings is not supported in file-based store")
}

// IsSettingsDeclarative reports true: every settings record in the file-based store is read only.
func (f *openID4VCSettingsFileBasedStore) IsSettingsDeclarative(context.Context, string) bool {
	return true
}

// all returns every declarative settings record.
func (f *openID4VCSettingsFileBasedStore) all() ([]OpenID4VCSettings, error) {
	list, err := f.GenericFileBasedStore.List()
	if err != nil {
		return nil, err
	}
	profiles := make([]OpenID4VCSettings, 0, len(list))
	for _, item := range list {
		if profile, ok := item.Data.(*OpenID4VCSettings); ok {
			profiles = append(profiles, *profile)
		}
	}
	return profiles, nil
}
