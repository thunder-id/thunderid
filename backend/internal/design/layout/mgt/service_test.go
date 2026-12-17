// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package layoutmgt

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

// Test Suite
type LayoutServiceTestSuite struct {
	suite.Suite
	mockStore *layoutMgtStoreInterfaceMock
	service   LayoutMgtServiceInterface
}

func TestLayoutServiceTestSuite(t *testing.T) {
	suite.Run(t, new(LayoutServiceTestSuite))
}

func (suite *LayoutServiceTestSuite) SetupTest() {
	// Initialize config runtime with default values
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	if err != nil {
		suite.Fail("Failed to initialize runtime", err)
	}

	suite.mockStore = newLayoutMgtStoreInterfaceMock(suite.T())
	suite.service = newLayoutMgtService(suite.mockStore, discardingBus{}, nil, false, allowAllAuthz(suite.T()))
}

// Test GetLayoutList - Success
func (suite *LayoutServiceTestSuite) TestGetLayoutList_Success() {
	layouts := []Layout{
		{
			ID:          "layout-1",
			DisplayName: "Classic Layout",
			Description: "A classic layout",
			Layout:      json.RawMessage(`{"structure": "centered"}`),
		},
		{
			ID:          "layout-2",
			DisplayName: "Modern Layout",
			Description: "A modern layout",
			Layout:      json.RawMessage(`{"structure": "sidebar"}`),
		},
	}

	suite.mockStore.On("GetLayoutListCount", testCtx()).Return(2, nil)
	suite.mockStore.On("GetLayoutList", testCtx(), 10, 0).Return(layouts, nil)

	result, err := suite.service.GetLayoutList(testCtx(), 10, 0)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), 2, result.TotalResults)
	assert.Equal(suite.T(), 2, result.Count)
	assert.Equal(suite.T(), 1, result.StartIndex)
	assert.Len(suite.T(), result.Layouts, 2)
}

// Test GetLayoutList - Store Count Error
func (suite *LayoutServiceTestSuite) TestGetLayoutList_CountError() {
	suite.mockStore.On("GetLayoutListCount", testCtx()).Return(0, errors.New("database error"))

	result, err := suite.service.GetLayoutList(testCtx(), 10, 0)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// Test GetLayoutList - Store Error
func (suite *LayoutServiceTestSuite) TestGetLayoutList_StoreError() {
	suite.mockStore.On("GetLayoutListCount", testCtx()).Return(2, nil)
	suite.mockStore.On("GetLayoutList", testCtx(), 10, 0).Return(nil, errors.New("database error"))

	result, err := suite.service.GetLayoutList(testCtx(), 10, 0)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// Test GetLayoutList - Invalid Pagination
func (suite *LayoutServiceTestSuite) TestGetLayoutList_InvalidLimit() {
	result, err := suite.service.GetLayoutList(testCtx(), -1, 0)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1009", err.Code)
}

func (suite *LayoutServiceTestSuite) TestGetLayoutList_InvalidOffset() {
	result, err := suite.service.GetLayoutList(testCtx(), 10, -1)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1010", err.Code)
}

// Test CreateLayout - Success
func (suite *LayoutServiceTestSuite) TestCreateLayout_Success() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "new-layout",
		DisplayName: "New Layout",
		Description: "A new layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "new-layout", "").Return(false, nil)
	suite.mockStore.On("CreateLayout", testCtx(), mock.AnythingOfType("string"),
		mock.AnythingOfType("CreateLayoutRequest")).Return(nil)

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "new-layout", result.Handle)
	assert.Equal(suite.T(), "New Layout", result.DisplayName)
	assert.Equal(suite.T(), "A new layout", result.Description)
	assert.NotEmpty(suite.T(), result.ID)
}

// Test CreateLayout - Honors the provided ID
func (suite *LayoutServiceTestSuite) TestCreateLayout_HonorsProvidedID() {
	layoutRequest := CreateLayoutRequestWithID{
		ID:          "provided-layout-id",
		Handle:      "new-layout",
		DisplayName: "New Layout",
		Description: "A new layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "new-layout", "").Return(false, nil)
	suite.mockStore.On("CreateLayout", testCtx(), "provided-layout-id",
		mock.AnythingOfType("CreateLayoutRequest")).Return(nil)

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "provided-layout-id", result.ID)
}

// Test CreateLayout - Missing Display Name
func (suite *LayoutServiceTestSuite) TestCreateLayout_MissingDisplayName() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "my-layout",
		DisplayName: "",
		Description: "A layout without name",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1005", err.Code)
}

// Test CreateLayout - Missing Handle
func (suite *LayoutServiceTestSuite) TestCreateLayout_MissingHandle() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "",
		DisplayName: "My Layout",
		Description: "A layout without handle",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1017", err.Code)
}

// Test CreateLayout - Duplicate Handle
func (suite *LayoutServiceTestSuite) TestCreateLayout_DuplicateHandle() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "existing-layout",
		DisplayName: "My Layout",
		Description: "A layout with duplicate handle",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "existing-layout", "").Return(true, nil)

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1016", err.Code)
}

// Test CreateLayout - Declarative mode enabled
func (suite *LayoutServiceTestSuite) TestCreateLayout_DeclarativeModeEnabled() {
	runtime := config.GetServerRuntime()
	runtime.Config.Layout.Store = "declarative"

	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "declarative-layout",
		DisplayName: "Declarative Layout",
		Description: "Should be blocked",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1015", err.Code)
}

// Test CreateLayout - Invalid Layout JSON
func (suite *LayoutServiceTestSuite) TestCreateLayout_InvalidJSON() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "Invalid JSON layout",
		Layout:      json.RawMessage(`{invalid json}`),
	}

	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "my-layout", "").Return(false, nil)

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1007", err.Code)
}

// Test CreateLayout - Store Error
func (suite *LayoutServiceTestSuite) TestCreateLayout_StoreError() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "my-layout", "").Return(false, nil)
	suite.mockStore.On("CreateLayout", testCtx(), mock.AnythingOfType("string"),
		mock.AnythingOfType("CreateLayoutRequest")).
		Return(errors.New("database error"))

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// Test GetLayout - Success
func (suite *LayoutServiceTestSuite) TestGetLayout_Success() {
	layout := Layout{
		ID:          "layout-123",
		DisplayName: "Test Layout",
		Description: "A test layout",
		Layout:      json.RawMessage(`{"structure": "centered"}`),
	}

	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(layout, nil)

	result, err := suite.service.GetLayout(testCtx(), "layout-123")

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "layout-123", result.ID)
	assert.Equal(suite.T(), "Test Layout", result.DisplayName)
}

// Test GetLayout - Invalid ID
func (suite *LayoutServiceTestSuite) TestGetLayout_InvalidID() {
	result, err := suite.service.GetLayout(testCtx(), "")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1002", err.Code)
}

// Test GetLayout - Not Found
func (suite *LayoutServiceTestSuite) TestGetLayout_NotFound() {
	suite.mockStore.On("GetLayout", testCtx(), "non-existent").Return(Layout{}, errLayoutNotFound)

	result, err := suite.service.GetLayout(testCtx(), "non-existent")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1003", err.Code)
}

// Test GetLayout - Store Error
func (suite *LayoutServiceTestSuite) TestGetLayout_StoreError() {
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(Layout{}, errors.New("database error"))

	result, err := suite.service.GetLayout(testCtx(), "layout-123")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// Test UpdateLayout - Success
func (suite *LayoutServiceTestSuite) TestUpdateLayout_Success() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "my-layout",
		DisplayName: "Updated Layout",
		Description: "An updated layout",
		Layout:      json.RawMessage(`{"structure": "flex"}`),
	}
	existingLayout := Layout{
		ID:     "layout-123",
		Handle: "my-layout",
	}

	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(existingLayout, nil)
	suite.mockStore.On("UpdateLayout", testCtx(), "layout-123", updateRequest).Return(nil)

	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", updateRequest)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "layout-123", result.ID)
	assert.Equal(suite.T(), "my-layout", result.Handle)
	assert.Equal(suite.T(), "Updated Layout", result.DisplayName)
}

// Test UpdateLayout - Omitted Handle uses existing handle
func (suite *LayoutServiceTestSuite) TestUpdateLayout_OmittedHandle_UsesExisting() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "",
		DisplayName: "Updated Layout",
		Description: "An updated layout",
		Layout:      json.RawMessage(`{"structure": "flex"}`),
	}
	existingLayout := Layout{
		ID:     "layout-123",
		Handle: "existing-handle",
	}

	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(existingLayout, nil)
	suite.mockStore.On("UpdateLayout", testCtx(), "layout-123", updateRequest).Return(nil)

	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", updateRequest)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "existing-handle", result.Handle)
}

// Test UpdateLayout - Invalid ID
func (suite *LayoutServiceTestSuite) TestUpdateLayout_InvalidID() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	result, err := suite.service.UpdateLayout(testCtx(), "", updateRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1002", err.Code)
}

// Test UpdateLayout - Missing Display Name
func (suite *LayoutServiceTestSuite) TestUpdateLayout_MissingDisplayName() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "my-layout",
		DisplayName: "",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", updateRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1005", err.Code)
}

// Test UpdateLayout - Immutable Handle
func (suite *LayoutServiceTestSuite) TestUpdateLayout_ImmutableHandle() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "different-handle",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}
	existingLayout := Layout{
		ID:     "layout-123",
		Handle: "my-layout",
	}

	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(existingLayout, nil)

	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", updateRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1018", err.Code)
}

// Test UpdateLayout - Not Found
func (suite *LayoutServiceTestSuite) TestUpdateLayout_NotFound() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "non-existent").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "non-existent").Return(Layout{}, errLayoutNotFound)

	result, err := suite.service.UpdateLayout(testCtx(), "non-existent", updateRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1003", err.Code)
}

// Test UpdateLayout - Invalid JSON
func (suite *LayoutServiceTestSuite) TestUpdateLayout_InvalidJSON() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{invalid}`),
	}
	existingLayout := Layout{
		ID:     "layout-123",
		Handle: "my-layout",
	}
	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(existingLayout, nil)
	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", updateRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1007", err.Code)
}

// Test DeleteLayout - Success
func (suite *LayoutServiceTestSuite) TestDeleteLayout_Success() {
	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)
	suite.mockStore.On("DeleteLayout", testCtx(), "layout-123").Return(nil)

	err := suite.service.DeleteLayout(testCtx(), "layout-123")

	assert.Nil(suite.T(), err)
}

// Test DeleteLayout - Invalid ID
func (suite *LayoutServiceTestSuite) TestDeleteLayout_InvalidID() {
	err := suite.service.DeleteLayout(testCtx(), "")

	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "LAY-1002", err.Code)
}

// Test DeleteLayout - Not Found (idempotent delete returns success)
func (suite *LayoutServiceTestSuite) TestDeleteLayout_NotFound() {
	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "non-existent").Return(false)
	suite.mockStore.On("IsLayoutExist", testCtx(), "non-existent").Return(false, nil)

	err := suite.service.DeleteLayout(testCtx(), "non-existent")

	assert.Nil(suite.T(), err)
}

// Test DeleteLayout - Store Error
func (suite *LayoutServiceTestSuite) TestDeleteLayout_StoreError() {
	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)
	suite.mockStore.On("DeleteLayout", testCtx(), "layout-123").Return(errors.New("database error"))

	err := suite.service.DeleteLayout(testCtx(), "layout-123")

	assert.NotNil(suite.T(), err)
}

// Test IsLayoutExist - Exists
func (suite *LayoutServiceTestSuite) TestIsLayoutExist_True() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)

	exists, err := suite.service.IsLayoutExist(testCtx(), "layout-123")

	assert.Nil(suite.T(), err)
	assert.True(suite.T(), exists)
}

// Test IsLayoutExist - Not Exists
func (suite *LayoutServiceTestSuite) TestIsLayoutExist_False() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "non-existent").Return(false, nil)

	exists, err := suite.service.IsLayoutExist(testCtx(), "non-existent")

	assert.Nil(suite.T(), err)
	assert.False(suite.T(), exists)
}

// Test IsLayoutExist - Store Error
func (suite *LayoutServiceTestSuite) TestIsLayoutExist_StoreError() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(false, errors.New("database error"))

	exists, err := suite.service.IsLayoutExist(testCtx(), "layout-123")

	assert.NotNil(suite.T(), err)
	assert.False(suite.T(), exists)
}

// Test CreateLayout - Handle conflict check error
func (suite *LayoutServiceTestSuite) TestCreateLayout_HandleConflictError() {
	layoutRequest := CreateLayoutRequestWithID{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "my-layout", "").Return(false,
		errors.New("database error"))

	result, err := suite.service.CreateLayout(testCtx(), layoutRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// Test UpdateLayout - GetLayout store error
func (suite *LayoutServiceTestSuite) TestUpdateLayout_GetLayoutError() {
	updateRequest := UpdateLayoutRequest{
		Handle:      "my-layout",
		DisplayName: "Layout",
		Description: "A layout",
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}

	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").Return(Layout{}, errors.New("database error"))

	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", updateRequest)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// --- GetLayoutUsages tests ---

// stubUsageRegistry is a minimal resourcedependency.Registry for tests.
type stubUsageRegistry struct {
	resp *resourcedependency.DependenciesResponse
	err  error
}

func (s *stubUsageRegistry) RegisterProvider(resourcedependency.Provider) {}

func (s *stubUsageRegistry) GetDependencies(
	_ context.Context, _, _ string) (*resourcedependency.DependenciesResponse, error) {
	return s.resp, s.err
}

func (s *stubUsageRegistry) CascadeDelete(_ context.Context, _, _ string) (int, error) {
	return 0, nil
}

func (s *stubUsageRegistry) SuspensionDependents(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (s *stubUsageRegistry) ValidateReferenceUpdate(
	_ context.Context, _, _ string) *tidcommon.ServiceError {
	return nil
}

func (s *stubUsageRegistry) HasDependenciesInOU(_ context.Context, _, _, _ string) (bool, error) {
	return false, nil
}

// Test GetLayoutUsages - Empty ID
func (suite *LayoutServiceTestSuite) TestGetLayoutUsages_EmptyID() {
	result, err := suite.service.GetLayoutUsages(testCtx(), "", 10, 0)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorInvalidLayoutID.Code, err.Code)
}

// Test GetLayoutUsages - Layout not found
func (suite *LayoutServiceTestSuite) TestGetLayoutUsages_NotFound() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "missing").Return(false, nil)

	result, err := suite.service.GetLayoutUsages(testCtx(), "missing", 10, 0)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorLayoutNotFound.Code, err.Code)
}

// Test GetLayoutUsages - registry not set returns unknown (nil totalResults)
func (suite *LayoutServiceTestSuite) TestGetLayoutUsages_RegistryNotSet() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)

	result, err := suite.service.GetLayoutUsages(testCtx(), "layout-123", 10, 0)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), result.TotalResults)
	assert.Empty(suite.T(), result.Usages)
}

// Test GetLayoutUsages - registry returns usages
func (suite *LayoutServiceTestSuite) TestGetLayoutUsages_WithUsages() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)
	total := 1
	suite.service.SetDependencyRegistry(&stubUsageRegistry{
		resp: &resourcedependency.DependenciesResponse{
			TotalResults: &total,
			Count:        1,
			Summary:      map[string]int{resourcedependency.ResourceTypeApplication: 1},
			Usages: []resourcedependency.ResourceDependency{
				{ResourceType: resourcedependency.ResourceTypeApplication, ID: "app-1",
					DisplayName: "App One", BehaviorOnDelete: resourcedependency.BehaviorFallback},
			},
		},
	})

	result, err := suite.service.GetLayoutUsages(testCtx(), "layout-123", 10, 0)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), 1, *result.TotalResults)
	assert.Len(suite.T(), result.Usages, 1)
	assert.Equal(suite.T(), resourcedependency.BehaviorFallback, result.Usages[0].BehaviorOnDelete)
}

// Test GetLayoutUsages - pagination narrows the usages window while keeping the full total
func (suite *LayoutServiceTestSuite) TestGetLayoutUsages_Pagination() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)
	total := 3
	suite.service.SetDependencyRegistry(&stubUsageRegistry{
		resp: &resourcedependency.DependenciesResponse{
			TotalResults: &total,
			Count:        3,
			Summary:      map[string]int{resourcedependency.ResourceTypeApplication: 3},
			Usages: []resourcedependency.ResourceDependency{
				{ResourceType: resourcedependency.ResourceTypeApplication, ID: "app-1",
					BehaviorOnDelete: resourcedependency.BehaviorFallback},
				{ResourceType: resourcedependency.ResourceTypeApplication, ID: "app-2",
					BehaviorOnDelete: resourcedependency.BehaviorFallback},
				{ResourceType: resourcedependency.ResourceTypeApplication, ID: "app-3",
					BehaviorOnDelete: resourcedependency.BehaviorFallback},
			},
		},
	})

	result, err := suite.service.GetLayoutUsages(testCtx(), "layout-123", 1, 1)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	// TotalResults reflects the full set; the returned page is a single offset item.
	assert.Equal(suite.T(), 3, *result.TotalResults)
	assert.Equal(suite.T(), 1, result.Count)
	assert.Len(suite.T(), result.Usages, 1)
	assert.Equal(suite.T(), "app-2", result.Usages[0].ID)
}

// Test GetLayoutUsages - registry returns error
func (suite *LayoutServiceTestSuite) TestGetLayoutUsages_RegistryError() {
	suite.mockStore.On("IsLayoutExist", testCtx(), "layout-123").Return(true, nil)
	suite.service.SetDependencyRegistry(&stubUsageRegistry{err: errors.New("registry error")})

	result, err := suite.service.GetLayoutUsages(testCtx(), "layout-123", 10, 0)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

// ctxKeyForTest marks a context so a store expectation can assert the service carried the caller's
// context through, rather than substituting one of its own.
type ctxKeyForTest struct{}

// testCtx returns a context distinguishable from any other, including context.Background().
func testCtx() context.Context {
	return context.WithValue(context.Background(), ctxKeyForTest{}, "carried")
}

const testProjectID = "proj-1"

func (suite *LayoutServiceTestSuite) projectAwareService() (LayoutMgtServiceInterface, *projectCheckerMock) {
	checker := newProjectCheckerMock(suite.T())
	service := newLayoutMgtService(suite.mockStore, discardingBus{}, checker, true, allowAllAuthz(suite.T()))
	return service, checker
}

func (suite *LayoutServiceTestSuite) newLayoutRequest(projectID string) CreateLayoutRequestWithID {
	return CreateLayoutRequestWithID{
		Handle:      "new-layout",
		DisplayName: "New Layout",
		ProjectID:   projectID,
		Layout:      json.RawMessage(`{"structure": "grid"}`),
	}
}

func (suite *LayoutServiceTestSuite) TestCreateLayout_ProjectRequiredWhereProjectsAreServed() {
	service, checker := suite.projectAwareService()

	result, err := service.CreateLayout(testCtx(), suite.newLayoutRequest(""))

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorProjectRequired.Code, err.Code)
	checker.AssertNotCalled(suite.T(), "ValidateProjectType", mock.Anything, mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "CreateLayout", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *LayoutServiceTestSuite) TestCreateLayout_InProject() {
	service, checker := suite.projectAwareService()
	checker.On("ValidateProjectType", testCtx(), testProjectID, security.ResourceTypeDesign).Return(nil)
	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "new-layout", "").Return(false, nil)
	suite.mockStore.On("CreateLayout", testCtx(), mock.AnythingOfType("string"),
		mock.MatchedBy(func(req CreateLayoutRequest) bool { return req.ProjectID == testProjectID })).Return(nil)

	result, err := service.CreateLayout(testCtx(), suite.newLayoutRequest(testProjectID))

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(testProjectID, result.ProjectID)
}

func (suite *LayoutServiceTestSuite) TestCreateLayout_ProjectCheckErrors() {
	testCases := []struct {
		name         string
		checkErr     *tidcommon.ServiceError
		expectedCode string
	}{
		{name: "UnknownProject", checkErr: notFoundProject(), expectedCode: ErrorInvalidProject.Code},
		{name: "DesignNotManaged", checkErr: typeNotManaged(), expectedCode: projectscope.TypeNotManagedErrorCode},
		{name: "CheckFails", checkErr: &tidcommon.InternalServerError,
			expectedCode: tidcommon.InternalServerError.Code},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			service, checker := suite.projectAwareService()
			checker.On("ValidateProjectType", testCtx(), testProjectID, security.ResourceTypeDesign).Return(tc.checkErr)

			result, err := service.CreateLayout(testCtx(), suite.newLayoutRequest(testProjectID))

			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(tc.expectedCode, err.Code)
		})
	}
}

func (suite *LayoutServiceTestSuite) TestCreateLayout_ProjectKeptUncheckedWithoutProjects() {
	suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "new-layout", "").Return(false, nil)
	suite.mockStore.On("CreateLayout", testCtx(), mock.AnythingOfType("string"),
		mock.MatchedBy(func(req CreateLayoutRequest) bool { return req.ProjectID == testProjectID })).Return(nil)

	result, err := suite.service.CreateLayout(testCtx(), suite.newLayoutRequest(testProjectID))

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(testProjectID, result.ProjectID)
}

func (suite *LayoutServiceTestSuite) TestCreateLayout_ProjectIDTooLong() {
	longProjectID := strings.Repeat("p", projectscope.MaxProjectIDLength+1)

	suite.Run("WithoutProjects", func() {
		suite.SetupTest()
		suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "new-layout", "").Return(false, nil).Maybe()

		result, err := suite.service.CreateLayout(testCtx(), suite.newLayoutRequest(longProjectID))

		suite.Nil(result)
		suite.Require().NotNil(err)
		suite.Equal(ErrorInvalidProject.Code, err.Code)
		suite.mockStore.AssertNotCalled(suite.T(), "CreateLayout", mock.Anything, mock.Anything, mock.Anything)
	})

	suite.Run("WithProjects", func() {
		suite.SetupTest()
		service, checker := suite.projectAwareService()
		suite.mockStore.On("IsLayoutHandleConflict", testCtx(), "new-layout", "").Return(false, nil).Maybe()

		result, err := service.CreateLayout(testCtx(), suite.newLayoutRequest(longProjectID))

		suite.Nil(result)
		suite.Require().NotNil(err)
		suite.Equal(ErrorInvalidProject.Code, err.Code)
		checker.AssertNotCalled(suite.T(), "ValidateProjectType", mock.Anything, mock.Anything, mock.Anything)
	})
}

func (suite *LayoutServiceTestSuite) TestUpdateLayout_ProjectIDTooLongWithoutProjects() {
	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").
		Return(Layout{ID: "layout-123", Handle: "my-layout", ProjectID: testProjectID}, nil)

	result, err := suite.service.UpdateLayout(testCtx(), "layout-123", UpdateLayoutRequest{
		DisplayName: "Updated",
		ProjectID:   strings.Repeat("p", projectscope.MaxProjectIDLength+1),
		Layout:      json.RawMessage(`{"a": 1}`),
	})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorInvalidProject.Code, err.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateLayout", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *LayoutServiceTestSuite) TestUpdateLayout_ProjectChanges() {
	testCases := []struct {
		name              string
		requestProjectID  string
		expectedProjectID string
		checksProject     bool
	}{
		{name: "KeepsProjectWhenOmitted", requestProjectID: "", expectedProjectID: testProjectID},
		{name: "KeepsProjectWhenNamedAgain", requestProjectID: testProjectID, expectedProjectID: testProjectID},
		{name: "MovesToAnotherProject", requestProjectID: "proj-2", expectedProjectID: "proj-2",
			checksProject: true},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			service, checker := suite.projectAwareService()
			if tc.checksProject {
				checker.On("ValidateProjectType", testCtx(), tc.expectedProjectID,
					security.ResourceTypeDesign).Return(nil)
			}
			suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
			suite.mockStore.On("GetLayout", testCtx(), "layout-123").
				Return(Layout{ID: "layout-123", Handle: "my-layout", ProjectID: testProjectID}, nil)
			suite.mockStore.On("UpdateLayout", testCtx(), "layout-123",
				mock.MatchedBy(func(req UpdateLayoutRequest) bool { return req.ProjectID == tc.expectedProjectID })).
				Return(nil)

			result, err := service.UpdateLayout(testCtx(), "layout-123", UpdateLayoutRequest{
				DisplayName: "Updated", ProjectID: tc.requestProjectID, Layout: json.RawMessage(`{"a": 1}`),
			})

			suite.Nil(err)
			suite.Require().NotNil(result)
			suite.Equal(tc.expectedProjectID, result.ProjectID)
			if !tc.checksProject {
				checker.AssertNotCalled(suite.T(), "ValidateProjectType", mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func (suite *LayoutServiceTestSuite) TestUpdateLayout_MoveToUnknownProject() {
	service, checker := suite.projectAwareService()
	checker.On("ValidateProjectType", testCtx(), "missing", security.ResourceTypeDesign).Return(notFoundProject())
	suite.mockStore.On("IsLayoutDeclarative", testCtx(), "layout-123").Return(false)
	suite.mockStore.On("GetLayout", testCtx(), "layout-123").
		Return(Layout{ID: "layout-123", Handle: "my-layout", ProjectID: testProjectID}, nil)

	result, err := service.UpdateLayout(testCtx(), "layout-123", UpdateLayoutRequest{
		DisplayName: "Updated", ProjectID: "missing", Layout: json.RawMessage(`{"a": 1}`),
	})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorInvalidProject.Code, err.Code)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateLayout", mock.Anything, mock.Anything, mock.Anything)
}

// On a deployment that serves projects, the organization listing leaves out the layouts of a project.
func (suite *LayoutServiceTestSuite) TestGetOrganizationLayoutList_ExcludesProjectLayouts() {
	service := newLayoutMgtService(suite.mockStore, discardingBus{}, newProjectCheckerMock(suite.T()), false,
		allowAllAuthz(suite.T()))
	layouts := []Layout{{ID: "layout-1"}}
	suite.mockStore.On("GetLayoutListCountOutsideProjects", testCtx()).Return(3, nil)
	suite.mockStore.On("GetLayoutListOutsideProjects", testCtx(), 1, 1).Return(layouts, nil)

	result, err := service.GetOrganizationLayoutList(testCtx(), 1, 1, false)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(3, result.TotalResults)
	suite.Equal(layouts, result.Layouts)
	for _, link := range result.Links {
		suite.NotContains(link.Href, "includeAll")
	}
	suite.mockStore.AssertNotCalled(suite.T(), "GetLayoutList", mock.Anything, mock.Anything, mock.Anything)
}

// includeAll lists every layout, and the pagination links carry it.
func (suite *LayoutServiceTestSuite) TestGetOrganizationLayoutList_IncludeAll() {
	service, _ := suite.projectAwareService()
	layouts := []Layout{{ID: "layout-1", ProjectID: testProjectID}}
	suite.mockStore.On("GetLayoutListCount", testCtx()).Return(3, nil)
	suite.mockStore.On("GetLayoutList", testCtx(), 1, 1).Return(layouts, nil)

	result, err := service.GetOrganizationLayoutList(testCtx(), 1, 1, true)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(layouts, result.Layouts)
	suite.NotEmpty(result.Links)
	for _, link := range result.Links {
		suite.Contains(link.Href, "&includeAll=true")
	}
}

// A deployment without a project checker also leaves project layouts out unless includeAll is set.
func (suite *LayoutServiceTestSuite) TestGetOrganizationLayoutList_NoProjectChecker() {
	suite.mockStore.On("GetLayoutListCountOutsideProjects", testCtx()).Return(1, nil)
	suite.mockStore.On("GetLayoutListOutsideProjects", testCtx(), 10, 0).Return([]Layout{{ID: "layout-1"}}, nil)
	suite.mockStore.On("GetLayoutListCount", testCtx()).Return(2, nil)
	suite.mockStore.On("GetLayoutList", testCtx(), 10, 0).
		Return([]Layout{{ID: "layout-1"}, {ID: "layout-2", ProjectID: testProjectID}}, nil)

	result, err := suite.service.GetOrganizationLayoutList(testCtx(), 10, 0, false)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(1, result.TotalResults)

	result, err = suite.service.GetOrganizationLayoutList(testCtx(), 10, 0, true)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(2, result.TotalResults)
}

// Where projects are required, every layout is in one, so the organization list holds them all.
func (suite *LayoutServiceTestSuite) TestGetOrganizationLayoutList_ProjectsRequiredListsEveryLayout() {
	service, _ := suite.projectAwareService()
	layouts := []Layout{{ID: "layout-1"}}
	suite.mockStore.On("GetLayoutListCount", testCtx()).Return(1, nil)
	suite.mockStore.On("GetLayoutList", testCtx(), 10, 0).Return(layouts, nil)

	result, err := service.GetOrganizationLayoutList(testCtx(), 10, 0, false)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(layouts, result.Layouts)
	suite.mockStore.AssertNotCalled(suite.T(), "GetLayoutListCountOutsideProjects", testCtx())
}

func (suite *LayoutServiceTestSuite) TestGetOrganizationLayoutList_Errors() {
	service := newLayoutMgtService(suite.mockStore, discardingBus{}, newProjectCheckerMock(suite.T()), false,
		allowAllAuthz(suite.T()))
	_, err := service.GetOrganizationLayoutList(testCtx(), 0, 0, false)
	suite.Equal("LAY-1009", err.Code)

	suite.mockStore.On("GetLayoutListCountOutsideProjects", testCtx()).Return(0, errors.New("db")).Once()
	_, err = service.GetOrganizationLayoutList(testCtx(), 10, 0, false)
	suite.Equal(&tidcommon.InternalServerError, err)

	suite.mockStore.On("GetLayoutListCountOutsideProjects", testCtx()).Return(1, nil)
	suite.mockStore.On("GetLayoutListOutsideProjects", testCtx(), 10, 0).Return(nil, errors.New("db"))
	_, err = service.GetOrganizationLayoutList(testCtx(), 10, 0, false)
	suite.Equal(&tidcommon.InternalServerError, err)
}

func (suite *LayoutServiceTestSuite) TestGetLayoutListByProject_Success() {
	layouts := []Layout{{ID: "layout-1", ProjectID: testProjectID}, {ID: "layout-2", ProjectID: testProjectID}}
	suite.mockStore.On("GetLayoutListCountByProject", testCtx(), testProjectID).Return(5, nil)
	suite.mockStore.On("GetLayoutListByProject", testCtx(), testProjectID, 2, 2).Return(layouts, nil)

	result, err := suite.service.GetLayoutListByProject(testCtx(), testProjectID, 2, 2)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Equal(5, result.TotalResults)
	suite.Equal(layouts, result.Layouts)
	suite.Equal(3, result.StartIndex)
	suite.NotEmpty(result.Links)
	for _, link := range result.Links {
		suite.Contains(link.Href, "&projectId="+testProjectID)
	}
}

func (suite *LayoutServiceTestSuite) TestGetLayoutListByProject_EmptyProject() {
	result, err := suite.service.GetLayoutListByProject(testCtx(), "", 10, 0)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Zero(result.TotalResults)
	suite.Empty(result.Layouts)
	suite.mockStore.AssertNotCalled(suite.T(), "GetLayoutListCountByProject", mock.Anything, mock.Anything)
}

func (suite *LayoutServiceTestSuite) TestGetLayoutListByProject_Errors() {
	storeErr := errors.New("db error")
	testCases := []struct {
		name         string
		limit        int
		setup        func()
		expectedCode string
	}{
		{name: "InvalidLimit", limit: 0, setup: func() {}, expectedCode: ErrorInvalidLimitValue.Code},
		{name: "CountError", limit: 10, expectedCode: tidcommon.InternalServerError.Code, setup: func() {
			suite.mockStore.On("GetLayoutListCountByProject", testCtx(), testProjectID).Return(0, storeErr)
		}},
		{name: "ListError", limit: 10, expectedCode: tidcommon.InternalServerError.Code, setup: func() {
			suite.mockStore.On("GetLayoutListCountByProject", testCtx(), testProjectID).Return(1, nil)
			suite.mockStore.On("GetLayoutListByProject", testCtx(), testProjectID, 10, 0).Return(nil, storeErr)
		}},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			tc.setup()

			result, err := suite.service.GetLayoutListByProject(testCtx(), testProjectID, tc.limit, 0)

			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(tc.expectedCode, err.Code)
		})
	}
}

func (suite *LayoutServiceTestSuite) TestProjectHasLayouts() {
	testCases := []struct {
		name     string
		count    int
		expected bool
	}{
		{name: "WithLayouts", count: 2, expected: true},
		{name: "WithoutLayouts", count: 0, expected: false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.mockStore.On("GetLayoutListCountByProject", testCtx(), testProjectID).Return(tc.count, nil)

			hasLayouts, err := suite.service.ProjectHasLayouts(testCtx(), testProjectID)

			suite.Nil(err)
			suite.Equal(tc.expected, hasLayouts)
		})
	}
}

func (suite *LayoutServiceTestSuite) TestProjectHasLayouts_StoreError() {
	suite.mockStore.On("GetLayoutListCountByProject", testCtx(), testProjectID).Return(0, errors.New("db error"))

	hasLayouts, err := suite.service.ProjectHasLayouts(testCtx(), testProjectID)

	suite.False(hasLayouts)
	suite.Require().NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *LayoutServiceTestSuite) TestWritesRefusedWithoutWriteAccess() {
	tests := []struct {
		name     string
		authzErr *tidcommon.ServiceError
		want     *tidcommon.ServiceError
	}{
		{"Denied", nil, &tidcommon.ErrorUnauthorized},
		{"AuthorizationFailure", &tidcommon.InternalServerError, &tidcommon.InternalServerError},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
			for _, action := range []security.Action{
				security.ActionCreateDesign, security.ActionUpdateDesign, security.ActionDeleteDesign,
			} {
				authz.On("IsActionAllowed", mock.Anything, action,
					&sysauthz.ActionContext{ResourceType: security.ResourceTypeDesign}).
					Return(false, tt.authzErr).Once()
			}
			service := newLayoutMgtService(newLayoutMgtStoreInterfaceMock(suite.T()), discardingBus{}, nil, false,
				authz)

			_, err := service.CreateLayout(testCtx(), CreateLayoutRequestWithID{})
			suite.Equal(tt.want, err)
			_, err = service.UpdateLayout(testCtx(), "layout-1", UpdateLayoutRequest{})
			suite.Equal(tt.want, err)
			suite.Equal(tt.want, service.DeleteLayout(testCtx(), "layout-1"))
		})
	}
}

// allowAllAuthz returns an authorization service that allows every action.
func allowAllAuthz(t *testing.T) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	authz.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	return authz
}

// notFoundProject is the error the project service returns for a project that does not exist.
func notFoundProject() *tidcommon.ServiceError {
	return &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.ProjectNotFoundErrorCode}
}

// typeNotManaged is the error the project service returns for a project that does not manage the type.
func typeNotManaged() *tidcommon.ServiceError {
	return &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.TypeNotManagedErrorCode}
}
