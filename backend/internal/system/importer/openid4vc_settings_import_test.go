// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/openid4vc/projectsettings"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// fakeOpenID4VCSettings is an openID4VCSettingsAdapter over a map.
type fakeOpenID4VCSettings struct {
	profiles map[string]projectsettings.OpenID4VCSettings
	deleted  []string
}

func (f *fakeOpenID4VCSettings) CreateSettings(
	_ context.Context, req projectsettings.CreateOpenID4VCSettingsRequestWithID) (
	*projectsettings.OpenID4VCSettings, *tidcommon.ServiceError) {
	p := projectsettings.OpenID4VCSettings{ID: req.ID, ProjectID: req.ProjectID, Settings: req.Settings}
	f.profiles[req.ID] = p
	return &p, nil
}

func (f *fakeOpenID4VCSettings) GetSettings(_ context.Context, id string) (*projectsettings.OpenID4VCSettings,
	*tidcommon.ServiceError) {
	p, ok := f.profiles[id]
	if !ok {
		return nil, &projectsettings.ErrorNotFound
	}
	return &p, nil
}

func (f *fakeOpenID4VCSettings) UpdateSettings(
	_ context.Context, id string, req projectsettings.UpdateOpenID4VCSettingsRequest) (
	*projectsettings.OpenID4VCSettings, *tidcommon.ServiceError) {
	p := f.profiles[id]
	p.Settings = req.Settings
	f.profiles[id] = p
	return &p, nil
}

func (f *fakeOpenID4VCSettings) DeleteSettings(_ context.Context, id string) *tidcommon.ServiceError {
	f.deleted = append(f.deleted, id)
	delete(f.profiles, id)
	return nil
}

const openID4VCSettingsDocument = `resource_type: openid4vc_settings
id: profile-1
projectId: proj-1
settings:
  preAuthorizedCode:
    codeTtlSeconds: 300
`

func TestImportOpenID4VCSettingsCreatesThenUpdates(t *testing.T) {
	profiles := &fakeOpenID4VCSettings{profiles: map[string]projectsettings.OpenID4VCSettings{}}
	svc := &importService{openID4VCSettingsService: profiles}
	docs, err := parseDocuments(openID4VCSettingsDocument)
	require.NoError(t, err)
	require.Len(t, docs, 1)
	require.Equal(t, resourceTypeOpenID4VCSettings, docs[0].ResourceType)
	options := withImportDefaults(nil)

	outcome := svc.importOpenID4VCSettings(context.Background(), docs[0], options, false)
	require.Equal(t, statusSuccess, outcome.Status, outcome.Message)
	assert.Equal(t, operationCreate, outcome.Operation)
	assert.JSONEq(t, `{"preAuthorizedCode":{"codeTtlSeconds":300}}`, string(profiles.profiles["profile-1"].Settings))
	assert.Equal(t, "proj-1", profiles.profiles["profile-1"].ProjectID)

	outcome = svc.importOpenID4VCSettings(context.Background(), docs[0], options, false)
	require.Equal(t, statusSuccess, outcome.Status)
	assert.Equal(t, operationUpdate, outcome.Operation)

	// A dry run writes nothing.
	delete(profiles.profiles, "profile-1")
	outcome = svc.importOpenID4VCSettings(context.Background(), docs[0], options, true)
	require.Equal(t, statusSuccess, outcome.Status)
	assert.Empty(t, profiles.profiles)

	deleter := svc.deleterFor(resourceTypeOpenID4VCSettings)
	require.NotNil(t, deleter)
	require.Nil(t, deleter(context.Background(), "profile-1"))
	assert.Equal(t, []string{"profile-1"}, profiles.deleted)
}

func TestImportOpenID4VCSettingsWithoutTheService(t *testing.T) {
	docs, err := parseDocuments(openID4VCSettingsDocument)
	require.NoError(t, err)

	outcome := (&importService{}).importOpenID4VCSettings(context.Background(), docs[0], withImportDefaults(nil), false)
	assert.Equal(t, statusFailed, outcome.Status)
}
