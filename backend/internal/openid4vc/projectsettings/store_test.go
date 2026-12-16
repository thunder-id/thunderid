// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/config"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"
)

func newDBStore(t *testing.T) (*openID4VCSettingsStore, *providermock.DBClientInterfaceMock) {
	t.Helper()
	config.ResetServerRuntime()
	require.NoError(t, config.InitializeServerRuntime("", &config.Config{
		Server: engineconfig.ServerConfig{Identifier: "test-deployment"},
	}))
	t.Cleanup(config.ResetServerRuntime)
	dbProvider := providermock.NewDBProviderInterfaceMock(t)
	dbClient := providermock.NewDBClientInterfaceMock(t)
	dbProvider.On("GetConfigDBClient").Return(dbClient, nil)
	return &openID4VCSettingsStore{dbProvider: dbProvider}, dbClient
}

func TestDBStoreCreateAndRead(t *testing.T) {
	store, dbClient := newDBStore(t)
	ctx := context.Background()

	dbClient.On("Execute", queryCreateSettings, "profile-1", testProjectID, validSettings, "test-deployment").
		Return(int64(1), nil).Once()
	require.NoError(t, store.CreateSettings(ctx, OpenID4VCSettings{ID: "profile-1", ProjectID: testProjectID,
		Settings: json.RawMessage(validSettings)}))

	row := map[string]interface{}{"id": "profile-1", "project_id": testProjectID,
		"settings": []byte(validSettings), "created_at": "2026-01-01", "updated_at": "2026-01-02"}
	dbClient.On("Query", queryGetSettingsByProject, testProjectID, "test-deployment").
		Return([]map[string]interface{}{row}, nil).Once()
	profile, err := store.GetSettingsByProject(ctx, testProjectID)
	require.NoError(t, err)
	assert.Equal(t, "profile-1", profile.ID)
	assert.JSONEq(t, validSettings, string(profile.Settings))
	assert.Equal(t, "2026-01-02", profile.UpdatedAt)

	dbClient.On("Query", queryGetSettingsByID, "missing", "test-deployment").
		Return([]map[string]interface{}{}, nil).Once()
	_, err = store.GetSettings(ctx, "missing")
	assert.ErrorIs(t, err, errSettingsNotFound)

	dbClient.On("Query", queryGetSettingsListCount, "test-deployment").
		Return([]map[string]interface{}{{"total": int64(3)}}, nil).Once()
	count, err := store.GetSettingsListCount(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, count)

	dbClient.On("Execute", queryUpdateSettings, `{}`, "profile-1", "test-deployment").Return(int64(1), nil).Once()
	require.NoError(t, store.UpdateSettings(ctx, "profile-1", json.RawMessage(`{}`)))

	dbClient.On("Execute", queryDeleteSettings, "profile-1", "test-deployment").
		Return(int64(0), errors.New("db down")).Once()
	assert.Error(t, store.DeleteSettings(ctx, "profile-1"))
	assert.False(t, store.IsSettingsDeclarative(ctx, "profile-1"))
}

func newTestFileStore(t *testing.T) *openID4VCSettingsFileBasedStore {
	t.Helper()
	return &openID4VCSettingsFileBasedStore{
		GenericFileBasedStore: declarativeresource.NewGenericFileBasedStoreForTest(entity.KeyTypeOpenID4VCSettings),
	}
}

func TestFileStoreIsReadOnly(t *testing.T) {
	initRuntime(t, "declarative")
	store := newTestFileStore(t)
	ctx := context.Background()
	require.NoError(t, store.Create("profile-1", &OpenID4VCSettings{ProjectID: testProjectID,
		Settings: json.RawMessage(validSettings)}))

	profile, err := store.GetSettingsByProject(ctx, testProjectID)
	require.NoError(t, err)
	assert.Equal(t, "profile-1", profile.ID)
	_, err = store.GetSettingsByProject(ctx, "proj-2")
	assert.ErrorIs(t, err, errSettingsNotFound)
	assert.True(t, store.IsSettingsDeclarative(ctx, "profile-1"))
	assert.Error(t, store.UpdateSettings(ctx, "profile-1", json.RawMessage(`{}`)))
	assert.Error(t, store.DeleteSettings(ctx, "profile-1"))

	list, err := store.GetSettingsList(ctx, 10, 0)
	require.NoError(t, err)
	assert.Len(t, list, 1)
	count, err := store.GetSettingsListCount(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestCompositeStore(t *testing.T) {
	initRuntime(t, "composite")
	fileStore := newTestFileStore(t)
	dbStore := newFakeStore()
	store := newCompositeOpenID4VCSettingsStore(fileStore, dbStore)
	ctx := context.Background()
	require.NoError(t, fileStore.Create("file-1", &OpenID4VCSettings{ProjectID: "proj-file", Settings: []byte(`{}`)}))
	require.NoError(t, store.CreateSettings(ctx, OpenID4VCSettings{ID: "db-1", ProjectID: "proj-db",
		Settings: []byte(`{}`)}))

	fromFile, err := store.GetSettings(ctx, "file-1")
	require.NoError(t, err)
	assert.True(t, fromFile.IsReadOnly)
	fromDB, err := store.GetSettings(ctx, "db-1")
	require.NoError(t, err)
	assert.False(t, fromDB.IsReadOnly)

	byProject, err := store.GetSettingsByProject(ctx, "proj-file")
	require.NoError(t, err)
	assert.True(t, byProject.IsReadOnly)
	byProject, err = store.GetSettingsByProject(ctx, "proj-db")
	require.NoError(t, err)
	assert.Equal(t, "db-1", byProject.ID)

	list, err := store.GetSettingsList(ctx, 10, 0)
	require.NoError(t, err)
	assert.Len(t, list, 2)

	assert.True(t, store.IsSettingsDeclarative(ctx, "file-1"))
	assert.ErrorIs(t, store.UpdateSettings(ctx, "file-1", []byte(`{}`)), errCannotUpdateDeclarativeSettings)
	assert.ErrorIs(t, store.DeleteSettings(ctx, "file-1"), errCannotDeleteDeclarativeSettings)
	require.NoError(t, store.UpdateSettings(ctx, "db-1", []byte(validSettings)))
	require.NoError(t, store.DeleteSettings(ctx, "db-1"))

	// A declarative settings record is refused through the service too.
	svc := newOpenID4VCSettingsService(store, &recordingBus{}, nil, allowAllAuthz(t))
	_, svcErr := svc.UpdateSettings(ctx, "file-1", UpdateOpenID4VCSettingsRequest{Settings: []byte(validSettings)})
	assert.Equal(t, ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
	// And the project of a declarative settings record takes no second one.
	_, svcErr = svc.CreateSettings(ctx, createReq("proj-file", validSettings))
	assert.Equal(t, ErrorProjectHasSettings.Code, svcErr.Code)
	settings, found, err := svc.ProjectSettings(ctx, "proj-file")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Nil(t, settings.PreAuthorizedCode)
}

func TestParseDocumentReadsAMappingOrAJSONString(t *testing.T) {
	for name, doc := range map[string]string{
		"mapping": "resource_type: openid4vc_settings\nid: p-1\nprojectId: proj-1\nsettings:\n" +
			"  preAuthorizedCode:\n    codeTtlSeconds: 300\n    txCodeLength: 6\n",
		"string": "resource_type: openid4vc_settings\nid: p-1\nprojectId: proj-1\nsettings: '" + validSettings + "'\n",
	} {
		t.Run(name, func(t *testing.T) {
			var root yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(doc), &root))
			req, err := ParseDocument(root.Content[0])
			require.NoError(t, err)
			assert.Equal(t, "p-1", req.ID)
			assert.Equal(t, "proj-1", req.ProjectID)
			assert.JSONEq(t, validSettings, string(req.Settings))
		})
	}
}

func TestDeclarativeSettingsValidation(t *testing.T) {
	initRuntime(t, "declarative")
	projects := map[string]string{}
	profile := func(id, project, settings string) *OpenID4VCSettings {
		return &OpenID4VCSettings{ID: id, ProjectID: project, Settings: json.RawMessage(settings)}
	}

	require.NoError(t, validateDeclarativeSettings(profile("p-1", "proj-1", validSettings), nil, projects))
	assert.ErrorContains(t, validateDeclarativeSettings(profile("p-2", "proj-1", `{}`), nil, projects),
		"a project has one")
	assert.Error(t, validateDeclarativeSettings(profile("", "proj-3", `{}`), nil, projects))
	assert.ErrorContains(t, validateDeclarativeSettings(profile("p-4", "", `{}`), nil, projects), "projectId")
	assert.ErrorContains(t, validateDeclarativeSettings(profile("p-5", "proj-5", `{"statusList":{}}`), nil,
		projects), "statusList")

	dbStore := newFakeStore()
	dbStore.profiles["p-6"] = OpenID4VCSettings{ID: "p-6", ProjectID: "proj-db"}
	assert.ErrorContains(t, validateDeclarativeSettings(profile("p-6", "proj-6", `{}`), dbStore, projects),
		"already exists")
	assert.ErrorContains(t, validateDeclarativeSettings(profile("p-7", "proj-db", `{}`), dbStore, projects),
		"already has a profile")
}

func TestExporter(t *testing.T) {
	svc, store, _ := newTestService(t, nil)
	store.profiles["p-1"] = OpenID4VCSettings{ID: "p-1", ProjectID: testProjectID, Settings: []byte(validSettings)}
	exporter := newOpenID4VCSettingsExporter(svc)
	ctx := context.Background()

	assert.Equal(t, ResourceType, exporter.GetResourceType())
	ids, svcErr := exporter.GetAllResourceIDs(ctx)
	require.Nil(t, svcErr)
	assert.Equal(t, []string{"p-1"}, ids)

	resource, name, svcErr := exporter.GetResourceByID(ctx, "p-1")
	require.Nil(t, svcErr)
	exported, ok := resource.(*exportedOpenID4VCSettings)
	require.True(t, ok)
	assert.Equal(t, testProjectID, exported.ProjectID)
	assert.Contains(t, exported.Settings, "preAuthorizedCode")
	validated, exportErr := exporter.ValidateResource(ctx, resource, "p-1", svc.logger)
	assert.Nil(t, exportErr)
	assert.Equal(t, name, validated)

	_, _, svcErr = exporter.GetResourceByID(ctx, "missing")
	assert.Equal(t, ErrorNotFound.Code, svcErr.Code)

	document, err := yaml.Marshal(exported)
	require.NoError(t, err)
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal(document, &root))
	view, err := exporter.ViewResource(ctx, root.Content[0])
	require.NoError(t, err)
	viewed, ok := view.(OpenID4VCSettings)
	require.True(t, ok)
	assert.Equal(t, "p-1", viewed.ID)
	assert.JSONEq(t, validSettings, string(viewed.Settings))
}

// fakeOUs is an OU service that knows the project of each unit it lists.
type fakeOUs map[string]string

func (f fakeOUs) GetOrganizationUnitProjectID(_ context.Context, id string) (string, *tidcommon.ServiceError) {
	if id == "broken" {
		return "", &tidcommon.InternalServerError
	}
	projectID, ok := f[id]
	if !ok {
		return "", &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "OU-404"}
	}
	return projectID, nil
}

// GetSystemOUID names "ou-system" as the system organization unit, which lists no project.
func (f fakeOUs) GetSystemOUID(context.Context) (string, *tidcommon.ServiceError) {
	return "ou-system", nil
}

func TestOUResolver(t *testing.T) {
	resolver := NewOUResolver(fakeOUs{"ou-1": testProjectID, "ou-2": ""}, "OU-404")
	ctx := context.Background()

	projectID, err := resolver.ProjectOfOU(ctx, "ou-1")
	require.NoError(t, err)
	assert.Equal(t, testProjectID, projectID)
	projectID, err = resolver.ProjectOfOU(ctx, "ou-2")
	require.NoError(t, err)
	assert.Empty(t, projectID)
	projectID, err = resolver.ProjectOfOU(ctx, "gone")
	require.NoError(t, err)
	assert.Empty(t, projectID)
	_, err = resolver.ProjectOfOU(ctx, "broken")
	assert.Error(t, err)
}

// An organization unit is in a project when it belongs to it, or is the system organization unit, which every
// project includes. One of another project, one in none and one that does not exist are outside it.
func TestOUResolverOUInProject(t *testing.T) {
	resolver := NewOUResolver(fakeOUs{"ou-1": testProjectID, "ou-other": "proj-2", "ou-none": ""}, "OU-404")
	ctx := context.Background()

	for ou, want := range map[string]bool{
		"ou-1": true, "ou-system": true, "ou-other": false, "ou-none": false, "gone": false, "": false,
	} {
		in, err := resolver.OUInProject(ctx, ou, testProjectID)
		require.NoError(t, err, ou)
		assert.Equal(t, want, in, ou)
	}
	// A failure to read the unit is returned, not read as "outside" or "inside".
	_, err := resolver.OUInProject(ctx, "broken", testProjectID)
	assert.Error(t, err)
}
