// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package layoutmgt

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

// LayoutStoreTestSuite contains tests for the layout store.
type LayoutStoreTestSuite struct {
	suite.Suite
	mockDBProvider *providermock.DBProviderInterfaceMock
	mockDBClient   *providermock.DBClientInterfaceMock
	store          *layoutMgtStore
}

func TestLayoutStoreTestSuite(t *testing.T) {
	suite.Run(t, new(LayoutStoreTestSuite))
}

func (suite *LayoutStoreTestSuite) SetupTest() {
	// The store resolves its deployment from the loaded runtime rather than holding one, and
	// other suites in this package reset the runtime, so load it per test.
	config.ResetServerRuntime()
	_ = config.InitializeServerRuntime("", &config.Config{
		Server: engineconfig.ServerConfig{Identifier: "test-deployment"},
	})
	suite.mockDBProvider = providermock.NewDBProviderInterfaceMock(suite.T())
	suite.mockDBClient = providermock.NewDBClientInterfaceMock(suite.T())
	suite.store = &layoutMgtStore{
		dbProvider: suite.mockDBProvider,
	}
}

// Test GetLayoutListCount - Success
func (suite *LayoutStoreTestSuite) TestLayoutListOrdering() {
	const order = " ORDER BY CREATED_AT DESC, ID DESC LIMIT "

	suite.Contains(queryGetLayoutList.Query, order)
	suite.Contains(queryGetLayoutListByProject.Query, order)
	suite.Contains(queryGetLayoutListOutsideProjects.Query, order)
}

func (suite *LayoutStoreTestSuite) TestGetLayoutListCount_Success() {
	results := []map[string]interface{}{
		{"total": int64(5)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "test-deployment").Return(results, nil)

	count, err := suite.store.GetLayoutListCount(context.Background())

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 5, count)
}

// Test GetLayoutListCount - DB client error
func (suite *LayoutStoreTestSuite) TestGetLayoutListCount_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	count, err := suite.store.GetLayoutListCount(context.Background())

	assert.Error(suite.T(), err)
	assert.Equal(suite.T(), 0, count)
}

// Test GetLayoutListCount - Query error
func (suite *LayoutStoreTestSuite) TestGetLayoutListCount_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "test-deployment").
		Return(nil, errors.New("query error"))

	count, err := suite.store.GetLayoutListCount(context.Background())

	assert.Error(suite.T(), err)
	assert.Equal(suite.T(), 0, count)
}

// Test GetLayoutList - Success
func (suite *LayoutStoreTestSuite) TestGetLayoutList_Success() {
	results := []map[string]interface{}{
		{
			"id":           "layout-1",
			"handle":       "layout-one",
			"display_name": "Layout 1",
			"description":  "Description 1",
			"created_at":   "2024-01-15T10:30:00Z",
			"updated_at":   "2024-01-15T10:30:00Z",
		},
		{
			"id":           "layout-2",
			"handle":       "layout-two",
			"display_name": "Layout 2",
			"description":  "Description 2",
			"created_at":   "2024-01-15T10:30:00Z",
			"updated_at":   "2024-01-15T10:30:00Z",
		},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, 10, 0, "test-deployment").Return(results, nil)

	layouts, err := suite.store.GetLayoutList(context.Background(), 10, 0)

	assert.NoError(suite.T(), err)
	assert.Len(suite.T(), layouts, 2)
	assert.Equal(suite.T(), "layout-1", layouts[0].ID)
	assert.Equal(suite.T(), "Layout 1", layouts[0].DisplayName)
}

// Test GetLayoutList - DB client error
func (suite *LayoutStoreTestSuite) TestGetLayoutList_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	layouts, err := suite.store.GetLayoutList(context.Background(), 10, 0)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), layouts)
}

// Test CreateLayout - Success
func (suite *LayoutStoreTestSuite) TestCreateLayout_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", mock.Anything, "layout-1", "classic", "Test", "Desc",
		mock.Anything, "proj-1", "test-deployment").Return(int64(1), nil)

	err := suite.store.CreateLayout(context.Background(), "layout-1", CreateLayoutRequest{
		Handle:      "classic",
		DisplayName: "Test",
		Description: "Desc",
		ProjectID:   "proj-1",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	})

	assert.NoError(suite.T(), err)
}

// Test GetLayout - Success
func (suite *LayoutStoreTestSuite) TestGetLayout_Success() {
	results := []map[string]interface{}{
		{
			"id":           "layout-123",
			"handle":       "classic",
			"display_name": "Test Layout",
			"description":  "A test layout",
			"layout":       `{"structure": "centered"}`,
			"created_at":   "2024-01-15T10:30:00Z",
			"updated_at":   "2024-01-15T10:30:00Z",
		},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "layout-123", "test-deployment").Return(results, nil)

	layout, err := suite.store.GetLayout(context.Background(), "layout-123")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "layout-123", layout.ID)
	assert.Equal(suite.T(), "Test Layout", layout.DisplayName)
}

// Test GetLayout - Not found
func (suite *LayoutStoreTestSuite) TestGetLayout_NotFound() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "non-existent", "test-deployment").
		Return([]map[string]interface{}{}, nil)

	_, err := suite.store.GetLayout(context.Background(), "non-existent")

	assert.Error(suite.T(), err)
	assert.True(suite.T(), errors.Is(err, errLayoutNotFound))
}

// Test GetLayout - Multiple results (unexpected)
func (suite *LayoutStoreTestSuite) TestGetLayout_MultipleResults() {
	results := []map[string]interface{}{
		{"id": "1", "display_name": "A", "description": "X", "layout": `{}`},
		{"id": "2", "display_name": "B", "description": "Y", "layout": `{}`},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "layout-123", "test-deployment").Return(results, nil)

	_, err := suite.store.GetLayout(context.Background(), "layout-123")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "unexpected number of results")
}

// Test IsLayoutExist - Exists
func (suite *LayoutStoreTestSuite) TestIsLayoutExist_True() {
	results := []map[string]interface{}{
		{"total": int64(1)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "layout-123", "test-deployment").Return(results, nil)

	exists, err := suite.store.IsLayoutExist(context.Background(), "layout-123")

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), exists)
}

// Test IsLayoutExist - Not exists
func (suite *LayoutStoreTestSuite) TestIsLayoutExist_False() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "non-existent", "test-deployment").
		Return([]map[string]interface{}{}, nil)

	exists, err := suite.store.IsLayoutExist(context.Background(), "non-existent")

	assert.NoError(suite.T(), err)
	assert.False(suite.T(), exists)
}

// Test DeleteLayout - Success
func (suite *LayoutStoreTestSuite) TestDeleteLayout_Success() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", mock.Anything, "layout-123", "test-deployment").
		Return(int64(1), nil)

	err := suite.store.DeleteLayout(context.Background(), "layout-123")

	assert.NoError(suite.T(), err)
}

// Test parseCountResult helper
func (suite *LayoutStoreTestSuite) TestParseCountResult_Int64() {
	results := []map[string]interface{}{{"total": int64(42)}}
	count, err := parseCountResult(results)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 42, count)
}

func (suite *LayoutStoreTestSuite) TestParseCountResult_Int() {
	results := []map[string]interface{}{{"total": 10}}
	count, err := parseCountResult(results)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 10, count)
}

func (suite *LayoutStoreTestSuite) TestParseCountResult_Empty() {
	results := []map[string]interface{}{}
	_, err := parseCountResult(results)
	assert.Error(suite.T(), err)
}

func (suite *LayoutStoreTestSuite) TestParseCountResult_MissingField() {
	results := []map[string]interface{}{{"count": int64(1)}}
	_, err := parseCountResult(results)
	assert.Error(suite.T(), err)
}

func (suite *LayoutStoreTestSuite) TestParseCountResult_UnsupportedType() {
	results := []map[string]interface{}{{"total": "invalid"}}
	_, err := parseCountResult(results)
	assert.Error(suite.T(), err)
}

// Test buildLayoutListItemFromResultRow helper
func (suite *LayoutStoreTestSuite) TestBuildLayoutListItemFromResultRow_Success() {
	row := map[string]interface{}{
		"id":           "layout-1",
		"handle":       "classic",
		"display_name": "Test Layout",
		"description":  "A description",
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	layout, err := suite.store.buildLayoutListItemFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "layout-1", layout.ID)
	assert.Equal(suite.T(), "Test Layout", layout.DisplayName)
	assert.Equal(suite.T(), "A description", layout.Description)
}

func (suite *LayoutStoreTestSuite) TestBuildLayoutListItemFromResultRow_MissingID() {
	row := map[string]interface{}{
		"display_name": "Test",
		"description":  "Desc",
	}

	_, err := suite.store.buildLayoutListItemFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *LayoutStoreTestSuite) TestBuildLayoutListItemFromResultRow_MissingDisplayName() {
	row := map[string]interface{}{
		"id":          "layout-1",
		"handle":      "classic",
		"description": "Desc",
	}

	_, err := suite.store.buildLayoutListItemFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *LayoutStoreTestSuite) TestBuildLayoutListItemFromResultRow_NilDescription() {
	row := map[string]interface{}{
		"id":           "layout-1",
		"handle":       "classic",
		"display_name": "Test",
		"description":  nil,
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	layout, err := suite.store.buildLayoutListItemFromResultRow(row)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "", layout.Description)
}

// Test buildLayoutFromResultRow helper
func (suite *LayoutStoreTestSuite) TestBuildLayoutFromResultRow_StringLayout() {
	row := map[string]interface{}{
		"id":           "layout-1",
		"display_name": "Test Layout",
		"description":  "A description",
		"layout":       `{"structure": "centered"}`,
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	layout, err := suite.store.buildLayoutFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "layout-1", layout.ID)
	assert.NotNil(suite.T(), layout.Layout)
}

func (suite *LayoutStoreTestSuite) TestBuildLayoutFromResultRow_ByteLayout() {
	row := map[string]interface{}{
		"id":           "layout-1",
		"display_name": "Test Layout",
		"description":  "Desc",
		"layout":       []byte(`{"structure": "grid"}`),
		"created_at":   "2024-01-15T10:30:00Z",
		"updated_at":   "2024-01-15T10:30:00Z",
	}

	layout, err := suite.store.buildLayoutFromResultRow(row)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), layout.Layout)
}

func (suite *LayoutStoreTestSuite) TestBuildLayoutFromResultRow_MissingLayout() {
	row := map[string]interface{}{
		"id":           "layout-1",
		"display_name": "Test",
		"description":  "Desc",
	}

	_, err := suite.store.buildLayoutFromResultRow(row)
	assert.Error(suite.T(), err)
}

func (suite *LayoutStoreTestSuite) TestBuildLayoutFromResultRow_UnsupportedLayoutType() {
	row := map[string]interface{}{
		"id":           "layout-1",
		"display_name": "Test",
		"description":  "Desc",
		"layout":       12345,
	}

	_, err := suite.store.buildLayoutFromResultRow(row)
	assert.Error(suite.T(), err)
}

// Test IsLayoutHandleConflict - Conflict found
func (suite *LayoutStoreTestSuite) TestIsLayoutHandleConflict_Conflict() {
	results := []map[string]interface{}{
		{"total": int64(1)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "classic", "test-deployment", "").Return(results, nil)

	conflict, err := suite.store.IsLayoutHandleConflict(context.Background(), "classic", "")

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), conflict)
}

// Test IsLayoutHandleConflict - No conflict
func (suite *LayoutStoreTestSuite) TestIsLayoutHandleConflict_NoConflict() {
	results := []map[string]interface{}{
		{"total": int64(0)},
	}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "unique-handle", "test-deployment", "layout-1").Return(results, nil)

	conflict, err := suite.store.IsLayoutHandleConflict(context.Background(), "unique-handle", "layout-1")

	assert.NoError(suite.T(), err)
	assert.False(suite.T(), conflict)
}

// Test IsLayoutHandleConflict - DB client error
func (suite *LayoutStoreTestSuite) TestIsLayoutHandleConflict_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	conflict, err := suite.store.IsLayoutHandleConflict(context.Background(), "classic", "")

	assert.Error(suite.T(), err)
	assert.False(suite.T(), conflict)
}

// Test IsLayoutHandleConflict - Query error
func (suite *LayoutStoreTestSuite) TestIsLayoutHandleConflict_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "classic", "test-deployment", "").
		Return(nil, errors.New("query error"))

	conflict, err := suite.store.IsLayoutHandleConflict(context.Background(), "classic", "")

	assert.Error(suite.T(), err)
	assert.False(suite.T(), conflict)
}

// Test UpdateLayout - DB client error
func (suite *LayoutStoreTestSuite) TestUpdateLayout_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	err := suite.store.UpdateLayout(context.Background(), "layout-1", UpdateLayoutRequest{
		DisplayName: "Updated",
		Description: "Updated Desc",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	})

	assert.Error(suite.T(), err)
}

// Test DeleteLayout - DB client error
func (suite *LayoutStoreTestSuite) TestDeleteLayout_DBClientError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error"))

	err := suite.store.DeleteLayout(context.Background(), "layout-1")

	assert.Error(suite.T(), err)
}

// A request names the deployment it acts for, and the store must scope by that rather than by the
// identifier this server was configured with. Getting this wrong reads another deployment's rows,
// which no other assertion here would catch: every other test runs on an unscoped context, where
// the two values coincide.
func (suite *LayoutStoreTestSuite) TestGetLayoutListCount_ScopesByTheRequestDeployment() {
	results := []map[string]interface{}{{"total": int64(5)}}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", mock.Anything, "acme").Return(results, nil)

	count, err := suite.store.GetLayoutListCount(deployment.WithID(context.Background(), "acme"))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 5, count)
}

func (suite *LayoutStoreTestSuite) TestGetLayoutListByProject() {
	results := []map[string]interface{}{{
		"id": "layout-1", "handle": "one", "display_name": "Layout 1", "project_id": "proj-1",
		"created_at": "2024-01-15T10:30:00Z", "updated_at": "2024-01-15T10:30:00Z",
	}}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetLayoutListByProject, "proj-1", 10, 0, "test-deployment").
		Return(results, nil)

	layouts, err := suite.store.GetLayoutListByProject(context.Background(), "proj-1", 10, 0)

	suite.NoError(err)
	suite.Require().Len(layouts, 1)
	suite.Equal("proj-1", layouts[0].ProjectID)
}

func (suite *LayoutStoreTestSuite) TestGetLayoutListCountByProject() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetLayoutListCountByProject, "proj-1", "test-deployment").
		Return([]map[string]interface{}{{"total": int64(4)}}, nil)

	count, err := suite.store.GetLayoutListCountByProject(context.Background(), "proj-1")

	suite.NoError(err)
	suite.Equal(4, count)
}

func (suite *LayoutStoreTestSuite) TestGetLayoutListByProject_QueryError() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetLayoutListByProject, "proj-1", 10, 0, "test-deployment").
		Return(nil, errors.New("query failed"))

	layouts, err := suite.store.GetLayoutListByProject(context.Background(), "proj-1", 10, 0)

	suite.Error(err)
	suite.Nil(layouts)
}

func (suite *LayoutStoreTestSuite) TestGetLayoutListOutsideProjects() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error")).Once()
	layouts, err := suite.store.GetLayoutListOutsideProjects(context.Background(), 10, 0)
	suite.Error(err)
	suite.Nil(layouts)

	results := []map[string]interface{}{{
		"id": "layout-1", "handle": "one", "display_name": "Layout 1",
		"created_at": "2024-01-15T10:30:00Z", "updated_at": "2024-01-15T10:30:00Z",
	}}
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetLayoutListOutsideProjects, 10, 0, "test-deployment").
		Return(results, nil).Once()
	layouts, err = suite.store.GetLayoutListOutsideProjects(context.Background(), 10, 0)
	suite.NoError(err)
	suite.Require().Len(layouts, 1)
	suite.Equal("layout-1", layouts[0].ID)
	suite.Empty(layouts[0].ProjectID)

	suite.mockDBClient.On("Query", queryGetLayoutListOutsideProjects, 10, 0, "test-deployment").
		Return(nil, errors.New("query failed")).Once()
	layouts, err = suite.store.GetLayoutListOutsideProjects(context.Background(), 10, 0)
	suite.Error(err)
	suite.Nil(layouts)
}

func (suite *LayoutStoreTestSuite) TestGetLayoutListCountOutsideProjects() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(nil, errors.New("connection error")).Once()
	_, err := suite.store.GetLayoutListCountOutsideProjects(context.Background())
	suite.Error(err)

	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Query", queryGetLayoutListCountOutsideProjects, "test-deployment").
		Return([]map[string]interface{}{{"total": int64(2)}}, nil).Once()
	count, err := suite.store.GetLayoutListCountOutsideProjects(context.Background())
	suite.NoError(err)
	suite.Equal(2, count)

	suite.mockDBClient.On("Query", queryGetLayoutListCountOutsideProjects, "test-deployment").
		Return(nil, errors.New("query failed")).Once()
	_, err = suite.store.GetLayoutListCountOutsideProjects(context.Background())
	suite.Error(err)
}

func (suite *LayoutStoreTestSuite) TestUpdateLayout_StoresProject() {
	suite.mockDBProvider.On("GetConfigDBClient").Return(suite.mockDBClient, nil)
	suite.mockDBClient.On("Execute", queryUpdateLayout, "Updated", "", mock.Anything, "proj-1", "layout-1",
		"test-deployment").Return(int64(1), nil)

	err := suite.store.UpdateLayout(context.Background(), "layout-1", UpdateLayoutRequest{
		DisplayName: "Updated", ProjectID: "proj-1", Layout: json.RawMessage(`{"a": 1}`),
	})

	suite.NoError(err)
}
