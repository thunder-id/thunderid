// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thememgt

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
)

// Test Suite
type ThemeHandlerTestSuite struct {
	suite.Suite
}

func TestThemeHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(ThemeHandlerTestSuite))
}

// mockThemeService implements ThemeMgtServiceInterface for handler tests
type mockThemeService struct {
	getThemeListFunc          func(limit, offset int) (*ThemeList, *tidcommon.ServiceError)
	getThemeListByProjectFunc func(projectID string, limit, offset int) (*ThemeList, *tidcommon.ServiceError)
	getOrgThemeListFunc       func(limit, offset int, includeAll bool) (*ThemeList, *tidcommon.ServiceError)
	createThemeFunc           func(theme CreateThemeRequestWithID) (*Theme, *tidcommon.ServiceError)
	getThemeFunc              func(id string) (*Theme, *tidcommon.ServiceError)
	updateThemeFunc           func(id string, theme UpdateThemeRequest) (*Theme, *tidcommon.ServiceError)
	deleteThemeFunc           func(id string) *tidcommon.ServiceError
	isThemeExistFunc          func(id string) (bool, *tidcommon.ServiceError)
	getThemeUsagesFunc        func(id string, limit, offset int) (
		*resourcedependency.DependenciesResponse, *tidcommon.ServiceError)
}

func (m *mockThemeService) GetThemeList(_ context.Context, limit, offset int) (*ThemeList, *tidcommon.ServiceError) {
	return m.getThemeListFunc(limit, offset)
}

func (m *mockThemeService) GetOrganizationThemeList(
	_ context.Context, limit, offset int, includeAll bool) (*ThemeList, *tidcommon.ServiceError) {
	return m.getOrgThemeListFunc(limit, offset, includeAll)
}

func (m *mockThemeService) GetThemeListByProject(
	_ context.Context, projectID string, limit, offset int) (*ThemeList, *tidcommon.ServiceError) {
	return m.getThemeListByProjectFunc(projectID, limit, offset)
}

func (m *mockThemeService) ProjectHasThemes(_ context.Context, _ string) (bool, *tidcommon.ServiceError) {
	return false, nil
}

func (m *mockThemeService) CreateTheme(
	_ context.Context, theme CreateThemeRequestWithID) (*Theme, *tidcommon.ServiceError) {
	return m.createThemeFunc(theme)
}

func (m *mockThemeService) GetTheme(_ context.Context, id string) (*Theme, *tidcommon.ServiceError) {
	return m.getThemeFunc(id)
}

func (m *mockThemeService) UpdateTheme(
	_ context.Context, id string, theme UpdateThemeRequest) (*Theme, *tidcommon.ServiceError) {
	return m.updateThemeFunc(id, theme)
}

func (m *mockThemeService) DeleteTheme(_ context.Context, id string) *tidcommon.ServiceError {
	return m.deleteThemeFunc(id)
}

func (m *mockThemeService) IsThemeExist(_ context.Context, id string) (bool, *tidcommon.ServiceError) {
	return m.isThemeExistFunc(id)
}

func (m *mockThemeService) SetDependencyRegistry(_ resourcedependency.Registry) {}

func (m *mockThemeService) GetThemeUsages(
	_ context.Context, id string, limit, offset int,
) (*resourcedependency.DependenciesResponse, *tidcommon.ServiceError) {
	if m.getThemeUsagesFunc != nil {
		return m.getThemeUsagesFunc(id, limit, offset)
	}
	return nil, nil
}

// Test HandleThemeListRequest - Success
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_Success() {
	themeList := &ThemeList{
		TotalResults: 2,
		StartIndex:   1,
		Count:        2,
		Themes: []Theme{
			{ID: "theme-1", DisplayName: "Theme 1", Description: "Desc 1"},
			{ID: "theme-2", DisplayName: "Theme 2", Description: "Desc 2"},
		},
		Links: []Link{},
	}

	mockSvc := &mockThemeService{
		getOrgThemeListFunc: func(limit, offset int, _ bool) (*ThemeList, *tidcommon.ServiceError) {
			return themeList, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	req := httptest.NewRequest(http.MethodGet, "/design/themes?limit=10&offset=0", nil)
	w := httptest.NewRecorder()

	handler.HandleThemeListRequest(w, req)

	assert.Equal(suite.T(), http.StatusOK, w.Code)

	var response ThemeListResponse
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), 2, response.TotalResults)
	assert.Len(suite.T(), response.Themes, 2)
}

// Test HandleThemeListRequest - color fields are populated from theme JSON
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_ColorFieldsPopulated() {
	themeList := &ThemeList{
		TotalResults: 1,
		StartIndex:   1,
		Count:        1,
		Themes: []Theme{
			{
				ID:          "theme-1",
				DisplayName: "Theme 1",
				Description: "Desc 1",
				Theme: json.RawMessage(`{
					"defaultColorScheme": "light",
					"colorSchemes": {
						"light": {"palette": {"primary": {"main": "#ff7300"}}}
					}
				}`),
			},
		},
		Links: []Link{},
	}

	mockSvc := &mockThemeService{
		getOrgThemeListFunc: func(limit, offset int, _ bool) (*ThemeList, *tidcommon.ServiceError) {
			return themeList, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	req := httptest.NewRequest(http.MethodGet, "/design/themes", nil)
	w := httptest.NewRecorder()

	handler.HandleThemeListRequest(w, req)

	assert.Equal(suite.T(), http.StatusOK, w.Code)

	var response ThemeListResponse
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Len(suite.T(), response.Themes, 1)
	assert.Equal(suite.T(), "light", response.Themes[0].DefaultColorScheme)
	assert.Equal(suite.T(), "#ff7300", response.Themes[0].PrimaryColor)
}

// Test HandleThemeListRequest - color fields are empty when theme JSON is absent
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_EmptyColorFieldsWhenNoThemeJSON() {
	themeList := &ThemeList{
		TotalResults: 1,
		StartIndex:   1,
		Count:        1,
		Themes: []Theme{
			{ID: "theme-1", DisplayName: "Theme 1", Description: "Desc 1"},
		},
		Links: []Link{},
	}

	mockSvc := &mockThemeService{
		getOrgThemeListFunc: func(limit, offset int, _ bool) (*ThemeList, *tidcommon.ServiceError) {
			return themeList, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	req := httptest.NewRequest(http.MethodGet, "/design/themes", nil)
	w := httptest.NewRecorder()

	handler.HandleThemeListRequest(w, req)

	assert.Equal(suite.T(), http.StatusOK, w.Code)

	var response ThemeListResponse
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Len(suite.T(), response.Themes, 1)
	assert.Equal(suite.T(), "", response.Themes[0].DefaultColorScheme)
	assert.Equal(suite.T(), "", response.Themes[0].PrimaryColor)
}

// Test HandleThemeListRequest - Invalid pagination
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_InvalidLimit() {
	handler := newThemeMgtHandler(&mockThemeService{})
	req := httptest.NewRequest(http.MethodGet, "/design/themes?limit=abc", nil)
	w := httptest.NewRecorder()

	handler.HandleThemeListRequest(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)
}

// Test HandleThemeListRequest - Invalid offset
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_InvalidOffset() {
	handler := newThemeMgtHandler(&mockThemeService{})
	req := httptest.NewRequest(http.MethodGet, "/design/themes?offset=abc", nil)
	w := httptest.NewRecorder()

	handler.HandleThemeListRequest(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)
}

// Test HandleThemeListRequest - Service error
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_ServiceError() {
	mockSvc := &mockThemeService{
		getOrgThemeListFunc: func(limit, offset int, _ bool) (*ThemeList, *tidcommon.ServiceError) {
			return nil, &tidcommon.InternalServerError
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	req := httptest.NewRequest(http.MethodGet, "/design/themes", nil)
	w := httptest.NewRecorder()

	handler.HandleThemeListRequest(w, req)

	assert.Equal(suite.T(), http.StatusInternalServerError, w.Code)
}

// Test HandleThemePostRequest - Success
func (suite *ThemeHandlerTestSuite) TestHandleThemePostRequest_Success() {
	createdTheme := &Theme{
		ID:          "theme-new",
		DisplayName: "New Theme",
		Description: "A new theme",
		Theme:       json.RawMessage(`{"colors": {"primary": "#ff0000"}}`),
	}

	mockSvc := &mockThemeService{
		createThemeFunc: func(theme CreateThemeRequestWithID) (*Theme, *tidcommon.ServiceError) {
			return createdTheme, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	body, _ := json.Marshal(CreateThemeRequest{
		DisplayName: "New Theme",
		Description: "A new theme",
		Theme:       json.RawMessage(`{"colors": {"primary": "#ff0000"}}`),
	})
	req := httptest.NewRequest(http.MethodPost, "/design/themes", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleThemePostRequest(w, req)

	assert.Equal(suite.T(), http.StatusCreated, w.Code)

	var response Theme
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "theme-new", response.ID)
}

// Test HandleThemePostRequest - Invalid JSON body
func (suite *ThemeHandlerTestSuite) TestHandleThemePostRequest_InvalidJSON() {
	handler := newThemeMgtHandler(&mockThemeService{})
	req := httptest.NewRequest(http.MethodPost, "/design/themes", bytes.NewBufferString("{invalid"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleThemePostRequest(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)
}

// Test HandleThemePostRequest - Service error
func (suite *ThemeHandlerTestSuite) TestHandleThemePostRequest_ServiceError() {
	mockSvc := &mockThemeService{
		createThemeFunc: func(theme CreateThemeRequestWithID) (*Theme, *tidcommon.ServiceError) {
			return nil, &tidcommon.InternalServerError
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	body, _ := json.Marshal(CreateThemeRequest{
		DisplayName: "Theme",
		Theme:       json.RawMessage(`{"colors": {}}`),
	})
	req := httptest.NewRequest(http.MethodPost, "/design/themes", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.HandleThemePostRequest(w, req)

	assert.Equal(suite.T(), http.StatusInternalServerError, w.Code)
}

// Test HandleThemeGetRequest - Success
func (suite *ThemeHandlerTestSuite) TestHandleThemeGetRequest_Success() {
	theme := &Theme{
		ID:          "theme-123",
		DisplayName: "Test Theme",
		Description: "A test theme",
		Theme:       json.RawMessage(`{"colors": {"primary": "#007bff"}}`),
	}

	mockSvc := &mockThemeService{
		getThemeFunc: func(id string) (*Theme, *tidcommon.ServiceError) {
			return theme, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /design/themes/{id}", handler.HandleThemeGetRequest)

	req := httptest.NewRequest(http.MethodGet, "/design/themes/theme-123", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusOK, w.Code)

	var response Theme
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "theme-123", response.ID)
}

// Test HandleThemeGetRequest - Not found
func (suite *ThemeHandlerTestSuite) TestHandleThemeGetRequest_NotFound() {
	mockSvc := &mockThemeService{
		getThemeFunc: func(id string) (*Theme, *tidcommon.ServiceError) {
			return nil, &ErrorThemeNotFound
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /design/themes/{id}", handler.HandleThemeGetRequest)

	req := httptest.NewRequest(http.MethodGet, "/design/themes/non-existent", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusNotFound, w.Code)
}

// Test HandleThemePutRequest - Success
func (suite *ThemeHandlerTestSuite) TestHandleThemePutRequest_Success() {
	updatedTheme := &Theme{
		ID:          "theme-123",
		DisplayName: "Updated Theme",
		Description: "Updated desc",
		Theme:       json.RawMessage(`{"colors": {"primary": "#00ff00"}}`),
	}

	mockSvc := &mockThemeService{
		updateThemeFunc: func(id string, theme UpdateThemeRequest) (*Theme, *tidcommon.ServiceError) {
			return updatedTheme, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /design/themes/{id}", handler.HandleThemePutRequest)

	body, _ := json.Marshal(UpdateThemeRequest{
		DisplayName: "Updated Theme",
		Description: "Updated desc",
		Theme:       json.RawMessage(`{"colors": {"primary": "#00ff00"}}`),
	})
	req := httptest.NewRequest(http.MethodPut, "/design/themes/theme-123", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusOK, w.Code)
}

// Test HandleThemePutRequest - Invalid JSON
func (suite *ThemeHandlerTestSuite) TestHandleThemePutRequest_InvalidJSON() {
	handler := newThemeMgtHandler(&mockThemeService{})
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /design/themes/{id}", handler.HandleThemePutRequest)

	req := httptest.NewRequest(http.MethodPut, "/design/themes/theme-123", bytes.NewBufferString("{invalid"))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)
}

// Test HandleThemeDeleteRequest - Success
func (suite *ThemeHandlerTestSuite) TestHandleThemeDeleteRequest_Success() {
	mockSvc := &mockThemeService{
		deleteThemeFunc: func(id string) *tidcommon.ServiceError {
			return nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /design/themes/{id}", handler.HandleThemeDeleteRequest)

	req := httptest.NewRequest(http.MethodDelete, "/design/themes/theme-123", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusNoContent, w.Code)
}

// Test HandleThemeDeleteRequest - Not found (idempotent delete returns 204)
func (suite *ThemeHandlerTestSuite) TestHandleThemeDeleteRequest_NotFound() {
	mockSvc := &mockThemeService{
		deleteThemeFunc: func(id string) *tidcommon.ServiceError {
			return nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /design/themes/{id}", handler.HandleThemeDeleteRequest)

	req := httptest.NewRequest(http.MethodDelete, "/design/themes/non-existent", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusNoContent, w.Code)
}

// Test HandleThemeUsagesGetRequest - Success
func (suite *ThemeHandlerTestSuite) TestHandleThemeUsagesGetRequest_Success() {
	total := 2
	mockSvc := &mockThemeService{
		getThemeUsagesFunc: func(id string, limit, offset int) (
			*resourcedependency.DependenciesResponse, *tidcommon.ServiceError) {
			return &resourcedependency.DependenciesResponse{
				TotalResults: &total,
				Count:        2,
				Summary:      map[string]int{resourcedependency.ResourceTypeApplication: 2},
				Usages: []resourcedependency.ResourceDependency{
					{ResourceType: resourcedependency.ResourceTypeApplication, ID: "app-1",
						DisplayName: "App One", BehaviorOnDelete: resourcedependency.BehaviorFallback},
					{ResourceType: resourcedependency.ResourceTypeApplication, ID: "app-2",
						DisplayName: "App Two", BehaviorOnDelete: resourcedependency.BehaviorFallback},
				},
			}, nil
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /design/themes/{id}/usages", handler.HandleThemeUsagesGetRequest)

	req := httptest.NewRequest(http.MethodGet, "/design/themes/theme-123/usages?limit=10&offset=0", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusOK, w.Code)

	var response resourcedependency.DependenciesResponse
	err := json.Unmarshal(w.Body.Bytes(), &response)
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), response.TotalResults)
	assert.Equal(suite.T(), 2, *response.TotalResults)
	assert.Len(suite.T(), response.Usages, 2)
	assert.Equal(suite.T(), resourcedependency.ResourceTypeApplication, response.Usages[0].ResourceType)
	assert.Equal(suite.T(), resourcedependency.BehaviorFallback, response.Usages[0].BehaviorOnDelete)
}

// Test HandleThemeUsagesGetRequest - Invalid pagination
func (suite *ThemeHandlerTestSuite) TestHandleThemeUsagesGetRequest_InvalidLimit() {
	handler := newThemeMgtHandler(&mockThemeService{})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /design/themes/{id}/usages", handler.HandleThemeUsagesGetRequest)

	req := httptest.NewRequest(http.MethodGet, "/design/themes/theme-123/usages?limit=abc", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusBadRequest, w.Code)
}

// Test HandleThemeUsagesGetRequest - Service error maps to correct status
func (suite *ThemeHandlerTestSuite) TestHandleThemeUsagesGetRequest_NotFound() {
	mockSvc := &mockThemeService{
		getThemeUsagesFunc: func(id string, limit, offset int) (
			*resourcedependency.DependenciesResponse, *tidcommon.ServiceError) {
			return nil, &ErrorThemeNotFound
		},
	}

	handler := newThemeMgtHandler(mockSvc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /design/themes/{id}/usages", handler.HandleThemeUsagesGetRequest)

	req := httptest.NewRequest(http.MethodGet, "/design/themes/missing/usages", nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)

	assert.Equal(suite.T(), http.StatusNotFound, w.Code)
}

// Test parsePaginationParams
func (suite *ThemeHandlerTestSuite) TestParsePaginationParams_Defaults() {
	query := url.Values{}
	limit, offset, err := parsePaginationParams(query)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), 0, offset)
	assert.Greater(suite.T(), limit, 0)
}

func (suite *ThemeHandlerTestSuite) TestParsePaginationParams_ValidValues() {
	query := url.Values{}
	query.Set("limit", "20")
	query.Set("offset", "5")
	limit, offset, err := parsePaginationParams(query)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), 20, limit)
	assert.Equal(suite.T(), 5, offset)
}

func (suite *ThemeHandlerTestSuite) TestParsePaginationParams_InvalidLimit() {
	query := url.Values{}
	query.Set("limit", "abc")
	_, _, err := parsePaginationParams(query)

	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "THM-1010", err.Code)
}

func (suite *ThemeHandlerTestSuite) TestParsePaginationParams_InvalidOffset() {
	query := url.Values{}
	query.Set("offset", "xyz")
	_, _, err := parsePaginationParams(query)

	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), "THM-1011", err.Code)
}

// Test toHTTPLinks
func (suite *ThemeHandlerTestSuite) TestToHTTPLinks() {
	links := []Link{
		{Href: "/design/themes?limit=10&offset=0", Rel: "previous"},
		{Href: "/design/themes?limit=10&offset=20", Rel: "next"},
	}

	result := toHTTPLinks(links)

	assert.Len(suite.T(), result, 2)
	assert.Equal(suite.T(), "/design/themes?limit=10&offset=0", result[0].Href)
	assert.Equal(suite.T(), "previous", result[0].Rel)
}

func (suite *ThemeHandlerTestSuite) TestToHTTPLinks_Empty() {
	result := toHTTPLinks([]Link{})
	assert.Len(suite.T(), result, 0)
}

// Test handleError - status code mapping
func (suite *ThemeHandlerTestSuite) TestHandleError_StatusCodeMapping() {
	tests := []struct {
		name           string
		svcErr         *tidcommon.ServiceError
		expectedStatus int
	}{
		{
			name:           "ThemeNotFound",
			svcErr:         &ErrorThemeNotFound,
			expectedStatus: http.StatusNotFound,
		},
		{
			name:           "Unauthorized",
			svcErr:         &tidcommon.ErrorUnauthorized,
			expectedStatus: http.StatusForbidden,
		},
		{
			name:           "InvalidThemeID",
			svcErr:         &ErrorInvalidThemeID,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "InvalidThemeData",
			svcErr:         &ErrorInvalidThemeData,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "InternalServerError",
			svcErr:         &tidcommon.InternalServerError,
			expectedStatus: http.StatusInternalServerError,
		},
		{
			name: "UnknownClientError",
			svcErr: &tidcommon.ServiceError{
				Type: tidcommon.ClientErrorType,
				Code: "UNKNOWN",
			},
			expectedStatus: http.StatusBadRequest,
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			w := httptest.NewRecorder()
			handleError(context.Background(), w, tc.svcErr)
			assert.Equal(suite.T(), tc.expectedStatus, w.Code)
		})
	}
}

// A list with a projectId lists the themes of that project, and each entry carries it.
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_ByProject() {
	var gotProjectID string
	mockSvc := &mockThemeService{
		getThemeListByProjectFunc: func(projectID string, limit, offset int) (*ThemeList,
			*tidcommon.ServiceError) {
			gotProjectID = projectID
			return &ThemeList{TotalResults: 1, StartIndex: 1, Count: 1,
				Themes: []Theme{{ID: "theme-1", ProjectID: projectID}}}, nil
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/design/themes?projectId=project-1", nil)
	w := httptest.NewRecorder()

	newThemeMgtHandler(mockSvc).HandleThemeListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	suite.Equal("project-1", gotProjectID)
	var response ThemeListResponse
	suite.Require().NoError(json.Unmarshal(w.Body.Bytes(), &response))
	suite.Require().Len(response.Themes, 1)
	suite.Equal("project-1", response.Themes[0].ProjectID)
}

// A list without a projectId passes includeAll to the organization listing, false when it is absent.
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_IncludeAll() {
	for url, want := range map[string]bool{
		"/design/themes":                 false,
		"/design/themes?includeAll=true": true,
		"/design/themes?includeAll=0":    false,
	} {
		var gotIncludeAll *bool
		mockSvc := &mockThemeService{
			getOrgThemeListFunc: func(limit, offset int, includeAll bool) (*ThemeList,
				*tidcommon.ServiceError) {
				gotIncludeAll = &includeAll
				return &ThemeList{Themes: []Theme{}}, nil
			},
		}
		w := httptest.NewRecorder()

		newThemeMgtHandler(mockSvc).HandleThemeListRequest(w, httptest.NewRequest(http.MethodGet, url, nil))

		suite.Equal(http.StatusOK, w.Code, url)
		suite.Require().NotNil(gotIncludeAll, url)
		suite.Equal(want, *gotIncludeAll, url)
	}
}

// An includeAll value that is not a boolean fails the list before it reaches the service.
func (suite *ThemeHandlerTestSuite) TestHandleThemeListRequest_InvalidIncludeAll() {
	w := httptest.NewRecorder()

	newThemeMgtHandler(&mockThemeService{}).HandleThemeListRequest(w,
		httptest.NewRequest(http.MethodGet, "/design/themes?includeAll=maybe", nil))

	suite.Equal(http.StatusBadRequest, w.Code)
	suite.Contains(w.Body.String(), ErrorInvalidIncludeAll.Code)
}

// A create and an update pass the project ID to the service, and the response carries it.
func (suite *ThemeHandlerTestSuite) TestHandleThemeWritesWithProject() {
	mockSvc := &mockThemeService{
		createThemeFunc: func(theme CreateThemeRequestWithID) (*Theme, *tidcommon.ServiceError) {
			return &Theme{ID: "theme-1", Handle: theme.Handle, ProjectID: theme.ProjectID}, nil
		},
		updateThemeFunc: func(id string, theme UpdateThemeRequest) (*Theme, *tidcommon.ServiceError) {
			return &Theme{ID: id, ProjectID: theme.ProjectID}, nil
		},
	}
	handler := newThemeMgtHandler(mockSvc)
	body := `{"handle":"classic","displayName":"Classic","projectId":"project-1","theme":{}}`

	w := httptest.NewRecorder()
	handler.HandleThemePostRequest(w, httptest.NewRequest(http.MethodPost, "/design/themes",
		strings.NewReader(body)))
	suite.Equal(http.StatusCreated, w.Code)
	var created Theme
	suite.Require().NoError(json.Unmarshal(w.Body.Bytes(), &created))
	suite.Equal("project-1", created.ProjectID)

	req := httptest.NewRequest(http.MethodPut, "/design/themes/theme-1", strings.NewReader(body))
	req.SetPathValue("id", "theme-1")
	w = httptest.NewRecorder()
	handler.HandleThemePutRequest(w, req)
	suite.Equal(http.StatusOK, w.Code)
	var updated Theme
	suite.Require().NoError(json.Unmarshal(w.Body.Bytes(), &updated))
	suite.Equal("project-1", updated.ProjectID)
}

// A read of a theme in a project carries the project ID, and one in no project leaves it out.
func (suite *ThemeHandlerTestSuite) TestHandleThemeGetRequest_ProjectID() {
	mockSvc := &mockThemeService{
		getThemeFunc: func(id string) (*Theme, *tidcommon.ServiceError) {
			if id == "scoped" {
				return &Theme{ID: id, ProjectID: "project-1"}, nil
			}
			return &Theme{ID: id}, nil
		},
	}
	handler := newThemeMgtHandler(mockSvc)
	for id, want := range map[string]bool{"scoped": true, "unscoped": false} {
		req := httptest.NewRequest(http.MethodGet, "/design/themes/"+id, nil)
		req.SetPathValue("id", id)
		w := httptest.NewRecorder()
		handler.HandleThemeGetRequest(w, req)
		suite.Equal(http.StatusOK, w.Code)
		suite.Equal(want, strings.Contains(w.Body.String(), `"projectId":"project-1"`), id)
		suite.Equal(want, strings.Contains(w.Body.String(), `"projectId"`), id)
	}
}
