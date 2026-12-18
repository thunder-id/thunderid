// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/mocks/database/providermock"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/deployment"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
)

// ThemeStoreTestSuite contains tests for the theme store.
type ThemeStoreTestSuite struct {
	suite.Suite
	mockDBProvider *providermock.DBProviderInterfaceMock
	mockDBClient   *providermock.DBClientInterfaceMock
	store          *themeMgtStore
}

func TestThemeStoreTestSuite(t *testing.T) {
	suite.Run(t, new(ThemeStoreTestSuite))
}

func (suite *ThemeStoreTestSuite) SetupTest() {
	// The store resolves its deployment from the loaded runtime rather than holding one, and
	// other suites in this package reset the runtime, so load it per test.
	config.ResetServerRuntime()
	_ = config.InitializeServerRuntime("", &config.Config{
		Server: engineconfig.ServerConfig{Identifier: "test-deployment"},
	})
	suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
	suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
	suite.store = &themeMgtStore{
		dbProvider: suite.mockDBProvider,
	}
}

// Test GetThemeListCount - Success
func (suite *ThemeStoreTestSuite) TestThemeListOrdering() {
	const order = " ORDER BY CREATED_AT DESC, ID DESC LIMIT "

	suite.Contains(queryGetThemeList.Query, order)
	suite.Contains(queryGetThemeListByProject.Query, order)
	suite.Contains(queryGetThemeListOutsideProjects.Query, order)
}

func (suite *ThemeStoreTestSuite) TestGetThemeListCount_Success() {
	results := []map[string]interface{}{
		{"total": int64(5)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "test-deployment").Return(results, nil)

	count, err := suite.store.GetThemeListCount(context.Background())

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 5, count)
}

// Test GetThemeListCount - DB client error
func (suite *ThemeStoreTestSuite) TestGetThemeListCount_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	count, err := suite.store.GetThemeListCount(context.Background())

	assert.Error(suite.T(), err)
	assert.Equal(suite.T(), 0, count)
}

// Test GetThemeListCount - Query error
func (suite *ThemeStoreTestSuite) TestGetThemeListCount_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "test-deployment").
		Return(nil, errors.New("query error"))

	count, err := suite.store.GetThemeListCount(context.Background())

	assert.Error(suite.T(), err)
	assert.Equal(suite.T(), 0, count)
}

// Test GetThemeList - Success
func (suite *ThemeStoreTestSuite) TestGetThemeList_Success() {
	results := []map[string]interface{}{
		{
			"id":           "theme-1",
			"handle":       "theme-one",
			"display_name": "Theme 1",
			"description":  "Description 1",
			"theme": `{"defaultColorScheme":"light",` +
				`"colorSchemes":{"light":{"palette":{"primary":{"main":"#ff7300"}}}}}`,
			"created_at": "2024-01-15T10:30:00Z",
			"updated_at": "2024-01-15T10:30:00Z",
		},
		{
			"id":           "theme-2",
			"handle":       "theme-two",
			"display_name": "Theme 2",
			"description":  "Description 2",
			"theme": `{"defaultColorScheme":"dark",` +
				`"colorSchemes":{"dark":{"palette":{"primary":{"main":"#bb86fc"}}}}}`,
			"created_at": "2024-01-15T10:30:00Z",
			"updated_at": "2024-01-15T10:30:00Z",
		},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, 10, 0, "test-deployment").Return(results, nil)

	themes, err := suite.store.GetThemeList(context.Background(), 10, 0)

	assert.NoError(suite.T(), err)
	assert.Len(suite.T(), themes, 2)
	assert.Equal(suite.T(), "theme-1", themes[0].ID)
	assert.Equal(suite.T(), "Theme 1", themes[0].DisplayName)
	assert.NotNil(suite.T(), themes[0].Theme)
}

// Test GetThemeList - DB client error
func (suite *ThemeStoreTestSuite) TestGetThemeList_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	themes, err := suite.store.GetThemeList(context.Background(), 10, 0)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), themes)
}

// Test CreateTheme - Success
func (suite *ThemeStoreTestSuite) TestCreateTheme_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", mock.Anything, "theme-1", "classic", "Test", "Desc",
		mock.Anything, nil, "test-deployment").Return(int64(1), nil)

	err := suite.store.CreateTheme(context.Background(), "theme-1", CreateThemeRequest{
		Handle:      "classic",
		DisplayName: "Test",
		Description: "Desc",
		Theme:       json.RawMessage(`{"colors": {"primary": "#007bff"}}`),
	})

	assert.NoError(suite.T(), err)
}

// Test GetTheme - Success
func (suite *ThemeStoreTestSuite) TestGetTheme_Success() {
	results := []map[string]interface{}{
		{
			"id":           "theme-123",
			"handle":       "classic",
			"display_name": "Test Theme",
			"description":  "A test theme",
			"theme":        `{"colors": {"primary": "#007bff"}}`,
			"created_at":   "2024-01-15T10:30:00Z",
			"updated_at":   "2024-01-15T10:30:00Z",
		},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "theme-123", "test-deployment").Return(results, nil)

	theme, err := suite.store.GetTheme(context.Background(), "theme-123")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "theme-123", theme.ID)
	assert.Equal(suite.T(), "Test Theme", theme.DisplayName)
}

// Test GetTheme - Not found
func (suite *ThemeStoreTestSuite) TestGetTheme_NotFound() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "non-existent", "test-deployment").
		Return([]map[string]interface{}{}, nil)

	_, err := suite.store.GetTheme(context.Background(), "non-existent")

	assert.Error(suite.T(), err)
	assert.True(suite.T(), errors.Is(err, errThemeNotFound))
}

// Test GetTheme - Multiple results (unexpected)
func (suite *ThemeStoreTestSuite) TestGetTheme_MultipleResults() {
	results := []map[string]interface{}{
		{"id": "1", "display_name": "A", "description": "X", "theme": `{}`},
		{"id": "2", "display_name": "B", "description": "Y", "theme": `{}`},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "theme-123", "test-deployment").Return(results, nil)

	_, err := suite.store.GetTheme(context.Background(), "theme-123")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "unexpected number of results")
}

// Test IsThemeExist - Exists
func (suite *ThemeStoreTestSuite) TestIsThemeExist_True() {
	results := []map[string]interface{}{
		{"total": int64(1)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "theme-123", "test-deployment").Return(results, nil)

	exists, err := suite.store.IsThemeExist(context.Background(), "theme-123")

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), exists)
}

// Test IsThemeExist - Not exists
func (suite *ThemeStoreTestSuite) TestIsThemeExist_False() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "non-existent", "test-deployment").
		Return([]map[string]interface{}{}, nil)

	exists, err := suite.store.IsThemeExist(context.Background(), "non-existent")

	assert.NoError(suite.T(), err)
	assert.False(suite.T(), exists)
}

// Test DeleteTheme - Success
func (suite *ThemeStoreTestSuite) TestDeleteTheme_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", mock.Anything, "theme-123", "test-deployment").
		Return(int64(1), nil)

	err := suite.store.DeleteTheme(context.Background(), "theme-123")

	assert.NoError(suite.T(), err)
}

// Test parseCountResult helper
func (suite *ThemeStoreTestSuite) TestParseCountResult_Int64() {
	results := []map[string]interface{}{{"total": int64(42)}}
	count, err := parseCountResult(results)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 42, count)
}

func (suite *ThemeStoreTestSuite) TestParseCountResult_Int() {
	results := []map[string]interface{}{{"total": 10}}
	count, err := parseCountResult(results)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 10, count)
}

func (suite *ThemeStoreTestSuite) TestParseCountResult_Float64() {
	results := []map[string]interface{}{{"total": float64(7)}}
	count, err := parseCountResult(results)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 7, count)
}

func (suite *ThemeStoreTestSuite) TestParseCountResult_CountField() {
	results := []map[string]interface{}{{"count": int64(3)}}
	count, err := parseCountResult(results)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 3, count)
}

func (suite *ThemeStoreTestSuite) TestParseCountResult_Empty() {
	results := []map[string]interface{}{}
	_, err := parseCountResult(results)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestParseCountResult_MissingField() {
	results := []map[string]interface{}{{"other": int64(1)}}
	_, err := parseCountResult(results)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestParseCountResult_UnsupportedType() {
	results := []map[string]interface{}{{"total": "invalid"}}
	_, err := parseCountResult(results)
	assert.Error(suite.T(), err)
}

// Test buildThemeListItemFromResultRow helper
func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_Success() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "A description",
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeListItemFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "theme-1", theme.ID)
	assert.Equal(suite.T(), "Test Theme", theme.DisplayName)
	assert.Equal(suite.T(), "A description", theme.Description)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_MissingID() {
	row := map[string]interface{}{
		"display_name": "Test",
		"description":  "Desc",
	}

	_, err := suite.store.buildThemeListItemFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_MissingHandle() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"display_name": "Test",
		"description":  "Desc",
	}

	_, err := suite.store.buildThemeListItemFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_MissingDisplayName() {
	row := map[string]interface{}{
		"id":          "theme-1",
		"handle":      "classic",
		"description": "Desc",
	}

	_, err := suite.store.buildThemeListItemFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_MissingDescription() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test",
	}

	_, err := suite.store.buildThemeListItemFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_WithThemeString() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "A description",
		"theme": `{"defaultColorScheme":"light",` +
			`"colorSchemes":{"light":{"palette":{"primary":{"main":"#ff7300"}}}}}`,
		"created_at": "2024-01-15T10:30:00Z",
		"updated_at": "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeListItemFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), theme.Theme)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_WithThemeBytes() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "A description",
		"theme":        []byte(`{"defaultColorScheme":"light"}`),
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeListItemFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), theme.Theme)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_WithoutThemeColumn() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "A description",
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeListItemFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), theme.Theme)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeListItemFromResultRow_NullThemeColumn() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "A description",
		"theme":        nil,
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeListItemFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), theme.Theme)
}

// Test buildThemeFromResultRow helper
func (suite *ThemeStoreTestSuite) TestBuildThemeFromResultRow_StringTheme() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "A description",
		"theme":        `{"colors": {"primary": "#007bff"}}`,
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "theme-1", theme.ID)
	assert.NotNil(suite.T(), theme.Theme)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeFromResultRow_ByteTheme() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"description":  "Desc",
		"theme":        []byte(`{"colors": {}}`),
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), theme.Theme)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeFromResultRow_MissingTheme() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"display_name": "Test",
		"description":  "Desc",
	}

	_, err := suite.store.buildThemeFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeFromResultRow_UnsupportedThemeType() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"display_name": "Test",
		"description":  "Desc",
		"theme":        12345,
	}

	_, err := suite.store.buildThemeFromResultRow(row)
	assert.Error(suite.T(), err)
}

// Test IsThemeHandleConflict - Conflict found
func (suite *ThemeStoreTestSuite) TestIsThemeHandleConflict_Conflict() {
	results := []map[string]interface{}{
		{"total": int64(1)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "classic", "test-deployment", "").Return(results, nil)

	conflict, err := suite.store.IsThemeHandleConflict(context.Background(), "classic", "")

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), conflict)
}

// Test IsThemeHandleConflict - No conflict
func (suite *ThemeStoreTestSuite) TestIsThemeHandleConflict_NoConflict() {
	results := []map[string]interface{}{
		{"total": int64(0)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "unique-handle", "test-deployment", "theme-1").Return(results, nil)

	conflict, err := suite.store.IsThemeHandleConflict(context.Background(), "unique-handle", "theme-1")

	assert.NoError(suite.T(), err)
	assert.False(suite.T(), conflict)
}

// Test IsThemeHandleConflict - DB client error
func (suite *ThemeStoreTestSuite) TestIsThemeHandleConflict_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	conflict, err := suite.store.IsThemeHandleConflict(context.Background(), "classic", "")

	assert.Error(suite.T(), err)
	assert.False(suite.T(), conflict)
}

// Test IsThemeHandleConflict - Query error
func (suite *ThemeStoreTestSuite) TestIsThemeHandleConflict_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "classic", "test-deployment", "").
		Return(nil, errors.New("query error"))

	conflict, err := suite.store.IsThemeHandleConflict(context.Background(), "classic", "")

	assert.Error(suite.T(), err)
	assert.False(suite.T(), conflict)
}

// Test UpdateTheme - DB client error
func (suite *ThemeStoreTestSuite) TestUpdateTheme_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	err := suite.store.UpdateTheme(context.Background(), "theme-1", UpdateThemeRequest{
		DisplayName: "Updated",
		Description: "Updated Desc",
		Theme:       json.RawMessage(`{"colors": {}}`),
	})

	assert.Error(suite.T(), err)
}

// Test DeleteTheme - DB client error
func (suite *ThemeStoreTestSuite) TestDeleteTheme_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	err := suite.store.DeleteTheme(context.Background(), "theme-1")

	assert.Error(suite.T(), err)
}

func (suite *ThemeStoreTestSuite) TestBuildThemeFromResultRow_OptionalDescription() {
	row := map[string]interface{}{
		"id":           "theme-1",
		"handle":       "classic",
		"display_name": "Test Theme",
		"theme":        `{"colors": {}}`,
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	theme, err := suite.store.buildThemeFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "", theme.Description)
}

// A request names the deployment it acts for, and the store must scope by that rather than by the
// identifier this server was configured with. Getting this wrong reads another deployment's rows,
// which no other assertion here would catch: every other test runs on an unscoped context, where
// the two values coincide.
func (suite *ThemeStoreTestSuite) TestGetThemeListCount_ScopesByTheRequestDeployment() {
	results := []map[string]interface{}{{"total": int64(5)}}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "acme").Return(results, nil)

	count, err := suite.store.GetThemeListCount(deployment.WithID(context.Background(), "acme"))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 5, count)
}

// A theme in a project is stored with its project ID.
func (suite *ThemeStoreTestSuite) TestCreateTheme_InProject() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", queryCreateTheme, "theme-1", "classic", "Test", "",
		mock.Anything, "project-1", "test-deployment").Return(int64(1), nil)

	err := suite.store.CreateTheme(context.Background(), "theme-1", CreateThemeRequest{
		Handle:      "classic",
		DisplayName: "Test",
		ProjectID:   "project-1",
		Theme:       json.RawMessage(`{}`),
	})

	assert.NoError(suite.T(), err)
}

// An update writes the project ID, and an empty one as NULL.
func (suite *ThemeStoreTestSuite) TestUpdateTheme_ProjectID() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", queryUpdateTheme, "Test", "", mock.Anything, "project-1",
		"theme-1", "test-deployment").Return(int64(1), nil).Once()
	suite.mockDBClient.On("Execute", queryUpdateTheme, "Test", "", mock.Anything, nil,
		"theme-1", "test-deployment").Return(int64(1), nil).Once()

	suite.NoError(suite.store.UpdateTheme(context.Background(), "theme-1",
		UpdateThemeRequest{DisplayName: "Test", ProjectID: "project-1", Theme: json.RawMessage(`{}`)}))
	suite.NoError(suite.store.UpdateTheme(context.Background(), "theme-1",
		UpdateThemeRequest{DisplayName: "Test", Theme: json.RawMessage(`{}`)}))
}

// A read returns the project ID, and none for a theme whose PROJECT_ID is NULL.
func (suite *ThemeStoreTestSuite) TestGetTheme_ProjectID() {
	row := func(projectID interface{}) []map[string]interface{} {
		return []map[string]interface{}{{
			"id": "theme-1", "handle": "classic", "display_name": "Test", "description": "",
			"project_id": projectID, "theme": `{}`,
			"created_at": "2024-01-15T10:30:00Z", "updated_at": "2024-01-15T10:30:00Z",
		}}
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetThemeByID, "theme-1", "test-deployment").
		Return(row("project-1"), nil).Once()
	suite.mockDBClient.On("Query", queryGetThemeByID, "theme-1", "test-deployment").
		Return(row(nil), nil).Once()

	inProject, err := suite.store.GetTheme(context.Background(), "theme-1")
	suite.NoError(err)
	suite.Equal("project-1", inProject.ProjectID)

	unscoped, err := suite.store.GetTheme(context.Background(), "theme-1")
	suite.NoError(err)
	suite.Empty(unscoped.ProjectID)
}

func (suite *ThemeStoreTestSuite) TestGetThemeListByProject_Success() {
	results := []map[string]interface{}{{
		"id": "theme-1", "handle": "classic", "display_name": "Test", "description": "",
		"project_id": "project-1", "theme": `{}`,
		"created_at": "2024-01-15T10:30:00Z", "updated_at": "2024-01-15T10:30:00Z",
	}}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetThemeListByProject, 10, 0, "project-1", "test-deployment").
		Return(results, nil)

	themes, err := suite.store.GetThemeListByProject(context.Background(), "project-1", 10, 0)

	suite.NoError(err)
	suite.Require().Len(themes, 1)
	suite.Equal("theme-1", themes[0].ID)
	suite.Equal("project-1", themes[0].ProjectID)
}

func (suite *ThemeStoreTestSuite) TestGetThemeListByProject_Errors() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error")).Once()
	themes, err := suite.store.GetThemeListByProject(context.Background(), "project-1", 10, 0)
	suite.Error(err)
	suite.Nil(themes)

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetThemeListByProject, 10, 0, "project-1", "test-deployment").
		Return(nil, errors.New("query error"))
	themes, err = suite.store.GetThemeListByProject(context.Background(), "project-1", 10, 0)
	suite.Error(err)
	suite.Nil(themes)
}

func (suite *ThemeStoreTestSuite) TestGetThemeListCountByProject() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error")).Once()
	_, err := suite.store.GetThemeListCountByProject(context.Background(), "project-1")
	suite.Error(err)

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetThemeListCountByProject, "project-1", "test-deployment").
		Return([]map[string]interface{}{{"total": int64(3)}}, nil).Once()
	count, err := suite.store.GetThemeListCountByProject(context.Background(), "project-1")
	suite.NoError(err)
	suite.Equal(3, count)

	suite.mockDBClient.On("Query", queryGetThemeListCountByProject, "project-1", "test-deployment").
		Return(nil, errors.New("query error")).Once()
	_, err = suite.store.GetThemeListCountByProject(context.Background(), "project-1")
	suite.Error(err)
}

func (suite *ThemeStoreTestSuite) TestGetThemeListOutsideProjects() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error")).Once()
	themes, err := suite.store.GetThemeListOutsideProjects(context.Background(), 10, 0)
	suite.Error(err)
	suite.Nil(themes)

	results := []map[string]interface{}{{
		"id": "theme-1", "handle": "classic", "display_name": "Test", "description": "", "theme": `{}`,
		"created_at": "2024-01-15T10:30:00Z", "updated_at": "2024-01-15T10:30:00Z",
	}}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetThemeListOutsideProjects, 10, 0, "test-deployment").
		Return(results, nil).Once()
	themes, err = suite.store.GetThemeListOutsideProjects(context.Background(), 10, 0)
	suite.NoError(err)
	suite.Require().Len(themes, 1)
	suite.Equal("theme-1", themes[0].ID)
	suite.Empty(themes[0].ProjectID)

	suite.mockDBClient.On("Query", queryGetThemeListOutsideProjects, 10, 0, "test-deployment").
		Return(nil, errors.New("query error")).Once()
	themes, err = suite.store.GetThemeListOutsideProjects(context.Background(), 10, 0)
	suite.Error(err)
	suite.Nil(themes)
}

func (suite *ThemeStoreTestSuite) TestGetThemeListCountOutsideProjects() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error")).Once()
	_, err := suite.store.GetThemeListCountOutsideProjects(context.Background())
	suite.Error(err)

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetThemeListCountOutsideProjects, "test-deployment").
		Return([]map[string]interface{}{{"total": int64(2)}}, nil).Once()
	count, err := suite.store.GetThemeListCountOutsideProjects(context.Background())
	suite.NoError(err)
	suite.Equal(2, count)

	suite.mockDBClient.On("Query", queryGetThemeListCountOutsideProjects, "test-deployment").
		Return(nil, errors.New("query error")).Once()
	_, err = suite.store.GetThemeListCountOutsideProjects(context.Background())
	suite.Error(err)
}
