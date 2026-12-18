// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/managedresourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

func createReq(projectID, settings string) CreateOpenID4VCSettingsRequestWithID {
	return CreateOpenID4VCSettingsRequestWithID{ProjectID: projectID, Settings: json.RawMessage(settings)}
}

func TestCreateSettingsStoresCompactSettings(t *testing.T) {
	svc, store, bus := newTestService(t, fakeProjects{testProjectID: true})

	created, svcErr := svc.CreateSettings(context.Background(),
		createReq(testProjectID, "{ \"preAuthorizedCode\" : {\"codeTtlSeconds\": 300, \"txCodeLength\": 6} }"))

	require.Nil(t, svcErr)
	require.NotEmpty(t, created.ID)
	assert.Equal(t, testProjectID, created.ProjectID)
	assert.Equal(t, validSettings, string(created.Settings))
	assert.NotEmpty(t, created.CreatedAt, "the created profile is read back with its timestamps")
	assert.Equal(t, validSettings, string(store.profiles[created.ID].Settings))
	assert.Equal(t, 1, bus.count())
}

func TestCreateSettingsKeepsAGivenID(t *testing.T) {
	svc, _, _ := newTestService(t, nil)

	created, svcErr := svc.CreateSettings(context.Background(), CreateOpenID4VCSettingsRequestWithID{
		ID: "profile-1", ProjectID: testProjectID, Settings: json.RawMessage(validSettings)})

	require.Nil(t, svcErr)
	assert.Equal(t, "profile-1", created.ID)

	_, svcErr = svc.CreateSettings(context.Background(), CreateOpenID4VCSettingsRequestWithID{
		ID: "profile-1", ProjectID: "proj-2", Settings: json.RawMessage(validSettings)})
	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorAlreadyExists.Code, svcErr.Code)
}

func TestCreateSettingsRefusesAnIDLongerThanTheColumn(t *testing.T) {
	svc, _, _ := newTestService(t, nil)

	_, svcErr := svc.CreateSettings(context.Background(), CreateOpenID4VCSettingsRequestWithID{
		ID: strings.Repeat("a", maxSettingsIDLength+1), ProjectID: testProjectID,
		Settings: json.RawMessage(validSettings)})

	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorInvalidID.Code, svcErr.Code)
}

func TestCreateSettingsRefusesInvalidRequests(t *testing.T) {
	cases := map[string]struct {
		req  CreateOpenID4VCSettingsRequestWithID
		code string
	}{
		"no project":      {createReq("", validSettings), ErrorProjectRequired.Code},
		"unknown project": {createReq("proj-unknown", validSettings), ErrorInvalidProject.Code},
		"too long a project": {
			createReq("0123456789012345678901234567890123456789", validSettings), ErrorInvalidProject.Code},
		"no settings":   {createReq(testProjectID, ""), ErrorMissingSettings.Code},
		"null settings": {createReq(testProjectID, "null"), ErrorMissingSettings.Code},
		"settings not an object": {
			createReq(testProjectID, `["preAuthorizedCode"]`), ErrorMissingSettings.Code},
		"status list": {
			createReq(testProjectID, `{"statusList":{"enabled":false}}`), ErrorInvalidSettings.Code},
		"unknown field": {
			createReq(testProjectID, `{"preAuthorizedCode":{"codeTtlSecond":300}}`), ErrorInvalidSettings.Code},
		"unknown block": {
			createReq(testProjectID, `{"walletProvider":{"trustedCertificates":[]}}`), ErrorInvalidSettings.Code},
		"out of range": {
			createReq(testProjectID, `{"preAuthorizedCode":{"txCodeLength":99}}`), ErrorInvalidSettings.Code},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc, store, _ := newTestService(t, fakeProjects{testProjectID: true})

			_, svcErr := svc.CreateSettings(context.Background(), tc.req)

			require.NotNil(t, svcErr)
			assert.Equal(t, tc.code, svcErr.Code)
			assert.Empty(t, store.profiles)
		})
	}
}

func TestInvalidSettingsAreDescribedByTheReason(t *testing.T) {
	svc, _, _ := newTestService(t, nil)

	_, svcErr := svc.CreateSettings(context.Background(),
		createReq(testProjectID, `{"statusList":{"enabled":false}}`))
	require.NotNil(t, svcErr)
	assert.Contains(t, svcErr.ErrorDescription.DefaultValue, "statusList")

	_, svcErr = svc.CreateSettings(context.Background(), createReq(testProjectID, `{"bogus":{}}`))
	require.NotNil(t, svcErr)
	assert.Contains(t, svcErr.ErrorDescription.DefaultValue, "bogus")
}

func TestAProjectHasOneSettings(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	_, svcErr := svc.CreateSettings(context.Background(), createReq(testProjectID, validSettings))
	require.Nil(t, svcErr)

	_, svcErr = svc.CreateSettings(context.Background(), createReq(testProjectID, `{}`))

	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorProjectHasSettings.Code, svcErr.Code)
	assert.Len(t, store.profiles, 1)

	has, svcErr := svc.ProjectHasSettings(context.Background(), testProjectID)
	require.Nil(t, svcErr)
	assert.True(t, has)
	has, svcErr = svc.ProjectHasSettings(context.Background(), "proj-2")
	require.Nil(t, svcErr)
	assert.False(t, has)
}

func TestCreateSettingsIsRefusedInDeclarativeMode(t *testing.T) {
	svc, _, _ := newTestService(t, nil)
	initRuntime(t, "declarative")

	_, svcErr := svc.CreateSettings(context.Background(), createReq(testProjectID, validSettings))

	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

func TestWritesNeedPermission(t *testing.T) {
	initRuntime(t, "mutable")
	authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	authz.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	store := newFakeStore()
	svc := newOpenID4VCSettingsService(store, &recordingBus{}, nil, authz)
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID, Settings: []byte(`{}`)}

	_, svcErr := svc.CreateSettings(context.Background(), createReq(testProjectID, validSettings))
	assert.Equal(t, tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	_, svcErr = svc.UpdateSettings(context.Background(), "profile-1",
		UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(validSettings)})
	assert.Equal(t, tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	svcErr = svc.DeleteSettings(context.Background(), "profile-1")
	assert.Equal(t, tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	assert.Len(t, store.profiles, 1)
}

func TestUpdateSettings(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID, Settings: []byte(`{}`),
		CreatedAt: "2026-01-01T00:00:00Z"}

	updated, svcErr := svc.UpdateSettings(context.Background(), "profile-1",
		UpdateOpenID4VCSettingsRequest{ProjectID: testProjectID, Settings: json.RawMessage(validSettings)})

	require.Nil(t, svcErr)
	assert.Equal(t, validSettings, string(updated.Settings))
	assert.Equal(t, testProjectID, updated.ProjectID)
	assert.Equal(t, "2026-01-02T00:00:00Z", updated.UpdatedAt)

	_, svcErr = svc.UpdateSettings(context.Background(), "profile-1",
		UpdateOpenID4VCSettingsRequest{ProjectID: "proj-2", Settings: json.RawMessage(validSettings)})
	assert.Equal(t, ErrorProjectImmutable.Code, svcErr.Code)

	_, svcErr = svc.UpdateSettings(context.Background(), "profile-1",
		UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(`{"statusList":{}}`)})
	assert.Equal(t, ErrorInvalidSettings.Code, svcErr.Code)

	_, svcErr = svc.UpdateSettings(context.Background(), "missing",
		UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(validSettings)})
	assert.Equal(t, ErrorNotFound.Code, svcErr.Code)
}

func TestDeclarativeSettingsAreReadOnly(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID, Settings: []byte(`{}`)}
	store.declarative["profile-1"] = true

	_, svcErr := svc.UpdateSettings(context.Background(), "profile-1",
		UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(validSettings)})
	assert.Equal(t, ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
	svcErr = svc.DeleteSettings(context.Background(), "profile-1")
	assert.Equal(t, ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)

	profile, svcErr := svc.GetSettings(context.Background(), "profile-1")
	require.Nil(t, svcErr)
	assert.True(t, profile.IsReadOnly)
}

func TestManagedSettingsChangeOnlyThroughTheManagedImport(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	managed := managedresourcemock.NewStoreInterfaceMock(t)
	svc.managed = managed
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID, Settings: []byte(`{}`)}
	ctx := context.Background()

	managed.EXPECT().IsManaged(ctx, "profile-1", managedresource.TypeOpenID4VCSettings).Return(true, nil)

	_, svcErr := svc.UpdateSettings(ctx, "profile-1",
		UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(validSettings)})
	assert.Equal(t, ErrorManagedSettings.Code, svcErr.Code)
	svcErr = svc.DeleteSettings(ctx, "profile-1")
	assert.Equal(t, ErrorManagedSettings.Code, svcErr.Code)
	profile, svcErr := svc.GetSettings(ctx, "profile-1")
	require.Nil(t, svcErr)
	assert.True(t, profile.IsReadOnly)

	importCtx := managedresource.WithManagedImport(ctx)
	_, svcErr = svc.UpdateSettings(importCtx, "profile-1",
		UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(validSettings)})
	assert.Nil(t, svcErr)
}

func TestDeleteSettings(t *testing.T) {
	svc, store, bus := newTestService(t, nil)
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID, Settings: []byte(`{}`)}

	require.Nil(t, svc.DeleteSettings(context.Background(), "profile-1"))
	assert.Empty(t, store.profiles)
	assert.Equal(t, 1, bus.count())

	// Deleting what does not exist succeeds, and records nothing.
	require.Nil(t, svc.DeleteSettings(context.Background(), "profile-1"))
	assert.Equal(t, 1, bus.count())
}

func TestGetSettingsListByProject(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID, Settings: []byte(`{}`)}
	store.profiles["profile-2"] = OpenID4VCSettings{ID: "profile-2", ProjectID: "proj-2", Settings: []byte(`{}`)}

	list, svcErr := svc.GetSettingsListByProject(context.Background(), testProjectID, 10, 0)
	require.Nil(t, svcErr)
	require.Len(t, list.OpenID4VCSettings, 1)
	assert.Equal(t, "profile-1", list.OpenID4VCSettings[0].ID)
	assert.Equal(t, 1, list.TotalResults)

	list, svcErr = svc.GetSettingsListByProject(context.Background(), "proj-none", 10, 0)
	require.Nil(t, svcErr)
	assert.Empty(t, list.OpenID4VCSettings)

	all, svcErr := svc.GetSettingsList(context.Background(), 10, 0)
	require.Nil(t, svcErr)
	assert.Equal(t, 2, all.TotalResults)

	_, svcErr = svc.GetSettingsList(context.Background(), 0, 0)
	assert.Equal(t, ErrorInvalidLimitValue.Code, svcErr.Code)
	_, svcErr = svc.GetSettingsList(context.Background(), 10, -1)
	assert.Equal(t, ErrorInvalidOffsetValue.Code, svcErr.Code)
}

func TestProjectSettingsAreCachedAndInvalidatedOnWrites(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	ctx := context.Background()

	// A project without a settings record is cached too.
	_, found, err := svc.ProjectSettings(ctx, testProjectID)
	require.NoError(t, err)
	assert.False(t, found)
	_, _, _ = svc.ProjectSettings(ctx, testProjectID)
	assert.Equal(t, 1, store.reads())

	created, svcErr := svc.CreateSettings(ctx, createReq(testProjectID, validSettings))
	require.Nil(t, svcErr)
	readsAfterCreate := store.reads()

	settings, found, err := svc.ProjectSettings(ctx, testProjectID)
	require.NoError(t, err)
	require.True(t, found)
	require.NotNil(t, settings.PreAuthorizedCode)
	assert.Equal(t, 300, settings.PreAuthorizedCode.CodeTTLSeconds)
	_, _, _ = svc.ProjectSettings(ctx, testProjectID)
	assert.Equal(t, readsAfterCreate+1, store.reads(), "the second read is served from memory")

	_, svcErr = svc.UpdateSettings(ctx, created.ID, UpdateOpenID4VCSettingsRequest{
		Settings: json.RawMessage(`{"preAuthorizedCode":{"codeTtlSeconds":120}}`)})
	require.Nil(t, svcErr)
	settings, _, _ = svc.ProjectSettings(ctx, testProjectID)
	assert.Equal(t, 120, settings.PreAuthorizedCode.CodeTTLSeconds)

	require.Nil(t, svc.DeleteSettings(ctx, created.ID))
	_, found, _ = svc.ProjectSettings(ctx, testProjectID)
	assert.False(t, found)
}

func TestProjectSettingsExpire(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	store.profiles["profile-1"] = OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID,
		Settings: []byte(validSettings)}

	_, found, _ := svc.ProjectSettings(context.Background(), testProjectID)
	require.True(t, found)
	// Another server of the deployment deletes it: this one sees it gone once the entry expires.
	delete(store.profiles, "profile-1")
	_, found, _ = svc.ProjectSettings(context.Background(), testProjectID)
	assert.True(t, found)
	now = now.Add(cacheTTL + time.Second)
	_, found, _ = svc.ProjectSettings(context.Background(), testProjectID)
	assert.False(t, found)
}

func TestProjectSettingsReportsAStoreFailure(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	store.failByProject = errors.New("database down")

	_, found, err := svc.ProjectSettings(context.Background(), testProjectID)
	assert.Error(t, err)
	assert.False(t, found)

	_, found, err = svc.ProjectSettings(context.Background(), "")
	assert.NoError(t, err)
	assert.False(t, found)
}

func TestAuditEvents(t *testing.T) {
	initRuntime(t, "mutable")
	bus, events := newAuditBus(t)
	store := newFakeStore()
	svc := newOpenID4VCSettingsService(store, bus, nil, allowAllAuthz(t))
	ctx := context.Background()

	created, svcErr := svc.CreateSettings(ctx, createReq(testProjectID, validSettings))
	require.Nil(t, svcErr)
	_, svcErr = svc.UpdateSettings(ctx, created.ID, UpdateOpenID4VCSettingsRequest{Settings: json.RawMessage(`{}`)})
	require.Nil(t, svcErr)
	require.Nil(t, svc.DeleteSettings(ctx, created.ID))

	recorded := events()
	require.Len(t, recorded, 3)
	assert.Equal(t, audit.EventOpenID4VCSettingsCreate, recorded[0].name)
	assert.Equal(t, audit.EventOpenID4VCSettingsUpdate, recorded[1].name)
	assert.Equal(t, audit.EventOpenID4VCSettingsDelete, recorded[2].name)
	for _, event := range recorded {
		assert.Equal(t, audit.Ref{Type: audit.TargetTypeOpenID4VCSettings, ID: created.ID}, event.payload.Target())
	}
}

func TestInitializeRefusesANilEventBus(t *testing.T) {
	_, _, err := Initialize(nil, nil, nil, nil)
	assert.ErrorIs(t, err, errNilEventBus)
}
