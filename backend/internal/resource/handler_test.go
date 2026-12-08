// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package resource

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

const (
	testResourceID = "res-123"
)

// HandlerTestSuite is the test suite for resource handler tests
type HandlerTestSuite struct {
	suite.Suite
	mockService *ResourceServiceInterfaceMock
	handler     *resourceHandler
}

// SetupTest runs before each test
func (suite *HandlerTestSuite) SetupTest() {
	suite.mockService = new(ResourceServiceInterfaceMock)
	suite.handler = newResourceHandler(suite.mockService)
}

// TestHandlerTestSuite runs the test suite
func TestHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(HandlerTestSuite))
}

// Resource Server Handler Tests

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_Success() {
	resourceServers := []providers.ResourceServer{
		{ID: "rs-1", Name: "RS 1"},
		{ID: "rs-2", Name: "RS 2"},
	}
	links := []utils.Link{
		{Href: "/resource-servers?limit=30&offset=0", Rel: "self"},
	}
	suite.mockService.On("GetOrganizationResourceServerList", mock.Anything,
		30, 0, false).Return(&ResourceServerList{
		TotalResults:    2,
		StartIndex:      1,
		Count:           2,
		ResourceServers: resourceServers,
		Links:           links,
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers", nil)
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ResourceServerListResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal(2, resp.TotalResults)
	suite.Equal(2, len(resp.ResourceServers))
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_IncludeAll() {
	testCases := []struct {
		name       string
		query      string
		includeAll bool
	}{
		{name: "True", query: "?includeAll=true", includeAll: true},
		{name: "False", query: "?includeAll=false", includeAll: false},
		{name: "UpperCase", query: "?includeAll=TRUE", includeAll: true},
		{name: "One", query: "?includeAll=1", includeAll: true},
		{name: "Missing", query: "", includeAll: false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.mockService.On("GetOrganizationResourceServerList", mock.Anything, 30, 0, tc.includeAll).
				Return(&ResourceServerList{ResourceServers: []providers.ResourceServer{}}, nil).Once()

			w := httptest.NewRecorder()
			suite.handler.HandleResourceServerListRequest(w,
				httptest.NewRequest("GET", "/resource-servers"+tc.query, nil))

			suite.Equal(http.StatusOK, w.Code)
			suite.mockService.AssertExpectations(suite.T())
		})
	}
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_InvalidIncludeAll() {
	w := httptest.NewRecorder()
	suite.handler.HandleResourceServerListRequest(w,
		httptest.NewRequest("GET", "/resource-servers?includeAll=yes", nil))

	suite.Equal(http.StatusBadRequest, w.Code)
	suite.Contains(w.Body.String(), ErrorInvalidIncludeAll.Code)
	suite.mockService.AssertNotCalled(suite.T(), "GetOrganizationResourceServerList")
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_InvalidLimit() {
	req := httptest.NewRequest("GET", "/resource-servers?limit=invalid", nil)
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerListRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_Error() {
	suite.mockService.On("GetOrganizationResourceServerList", mock.Anything,
		30, 0, false).Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers", nil)
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerListRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPostRequest_Success() {
	reqBody := CreateResourceServerRequest{
		Name:        "test-rs",
		Description: "Test",
		Identifier:  "test-identifier",
		Type:        providers.ResourceServerTypeMCP,
		OUID:        "ou-123",
	}

	suite.mockService.On("CreateResourceServer", mock.Anything,
		mock.MatchedBy(func(rs providers.ResourceServer) bool {
			return rs.Name == "test-rs" && rs.Type == providers.ResourceServerTypeMCP
		})).Return(&providers.ResourceServer{
		ID:          "rs-123",
		Name:        "test-rs",
		Description: "Test",
		Type:        providers.ResourceServerTypeMCP,
		OUID:        "ou-123",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers", bytes.NewReader(body))
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPostRequest(w, req)

	suite.Equal(http.StatusCreated, w.Code)
	var resp ResourceServerResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal("rs-123", resp.ID)
	suite.Equal("test-rs", resp.Name)
	suite.Equal(providers.ResourceServerTypeMCP, resp.Type)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPostRequest_InvalidJSON() {
	req := httptest.NewRequest("POST", "/resource-servers", bytes.NewReader([]byte("invalid json")))
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPostRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerGetRequest_Success() {
	suite.mockService.On("GetResourceServer", mock.Anything,
		"rs-123").Return(&providers.ResourceServer{
		ID:   "rs-123",
		Name: "test-rs",
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerGetRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ResourceServerResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal("rs-123", resp.ID)
}

func (suite *HandlerTestSuite) TestHandleResourceServerGetRequest_DefaultsTypeToCustom() {
	suite.mockService.On("GetResourceServer", mock.Anything,
		"rs-123").Return(&providers.ResourceServer{
		ID:   "rs-123",
		Name: "legacy-rs",
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerGetRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ResourceServerResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal(providers.ResourceServerTypeCustom, resp.Type)
}

func (suite *HandlerTestSuite) TestHandleResourceServerGetRequest_NotFound() {
	suite.mockService.On("GetResourceServer", mock.Anything,
		"rs-123").Return(nil, &ErrorResourceServerNotFound)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerGetRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPutRequest_Success() {
	reqBody := UpdateResourceServerRequest{
		Name:       "updated-rs",
		Identifier: "test-identifier",
		OUID:       "ou-123",
	}

	suite.mockService.On("UpdateResourceServer", mock.Anything,
		"rs-123", mock.Anything).Return(&providers.ResourceServer{
		ID:   "rs-123",
		Name: "updated-rs",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123", bytes.NewReader(body))
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPutRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPutRequestAuthZENPDP() {
	reqBody := UpdateResourceServerRequest{
		Name: "authzen-pdp",
		OUID: "ou-123",
		AuthorizationEngine: providers.AuthorizationEngineConfig{
			Type: providers.AuthorizationEngineTypeAuthZENPDP,
			Properties: providers.AuthorizationEngineProperties{
				PDPConnectionID: "pdp-123",
			},
		},
	}
	suite.mockService.On(
		"UpdateResourceServer",
		mock.Anything,
		"rs-123",
		mock.MatchedBy(func(rs providers.ResourceServer) bool {
			return rs.AuthorizationEngine.Type == providers.AuthorizationEngineTypeAuthZENPDP &&
				rs.AuthorizationEngine.Properties.PDPConnectionID == "pdp-123"
		}),
	).Return(&providers.ResourceServer{ID: "rs-123", Name: reqBody.Name}, nil)

	body, err := json.Marshal(reqBody)
	suite.Require().NoError(err)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123", bytes.NewReader(body))
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPutRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerDeleteRequest_Success() {
	suite.mockService.On("DeleteResourceServer", mock.Anything,
		"rs-123").Return(nil)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerDeleteRequest(w, req)

	suite.Equal(http.StatusNoContent, w.Code)
}

// Resource Handler Tests

func (suite *HandlerTestSuite) TestHandleResourceListRequest_Success() {
	resources := []providers.Resource{
		{ID: "res-1", Name: "Resource 1"},
		{ID: "res-2", Name: "Resource 2"},
	}
	links := []utils.Link{
		{Href: "/resource-servers?limit=30&offset=0", Rel: "self"},
	}
	suite.mockService.On("GetResourceList", mock.Anything,
		"rs-123", (*string)(nil), 30, 0).Return(&ResourceList{
		TotalResults: 2,
		StartIndex:   1,
		Count:        2,
		Resources:    resources,
		Links:        links,
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ResourceListResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal(2, resp.TotalResults)
}

func (suite *HandlerTestSuite) TestHandleResourceListRequest_WithParentFilter() {
	emptyStr := ""
	suite.mockService.On("GetResourceList", mock.Anything,
		"rs-123", &emptyStr, 30, 0).Return(&ResourceList{
		TotalResults: 1,
		Resources:    []providers.Resource{{ID: "res-1"}},
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources?parentId=", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceListRequest_WithParentUUID() {
	parentUUID := "parent-uuid-123"
	suite.mockService.On("GetResourceList", mock.Anything,
		"rs-123", &parentUUID, 30, 0).Return(&ResourceList{
		TotalResults: 2,
		Resources:    []providers.Resource{{ID: "res-1"}, {ID: "res-2"}},
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources?parentId=parent-uuid-123", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourcePostRequest_Success() {
	reqBody := CreateResourceRequest{
		Name:   "test-resource",
		Handle: "test-handle",
	}

	suite.mockService.On("CreateResource", mock.Anything,
		"rs-123", mock.Anything).Return(&providers.Resource{
		ID:     "res-123",
		Name:   "test-resource",
		Handle: "test-handle",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/resources", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourcePostRequest(w, req)

	suite.Equal(http.StatusCreated, w.Code)
	var resp ResourceResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal("res-123", resp.ID)
	suite.Equal("test-handle", resp.Handle)
}

func (suite *HandlerTestSuite) TestHandleResourceGetRequest_Success() {
	suite.mockService.On("GetResource", mock.Anything,
		"rs-123", "res-123").Return(&providers.Resource{
		ID:   "res-123",
		Name: "test-resource",
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceGetRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourcePutRequest_Success() {
	reqBody := UpdateResourceRequest{
		Name:        "updated-resource-name",
		Description: "updated description",
	}

	suite.mockService.On("UpdateResource", mock.Anything,
		"rs-123", "res-123", mock.Anything).Return(&providers.Resource{
		ID:          "res-123",
		Description: "updated description",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123/resources/res-123", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourcePutRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceDeleteRequest_Success() {
	suite.mockService.On("DeleteResource", mock.Anything,
		"rs-123", "res-123").Return(nil)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/resources/res-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceDeleteRequest(w, req)

	suite.Equal(http.StatusNoContent, w.Code)
}

// Action Handler Tests (Resource Server Level)

func (suite *HandlerTestSuite) TestHandleActionListAtResourceServerRequest_Success() {
	actions := []providers.Action{
		{ID: "action-1", Name: "Action 1"},
		{ID: "action-2", Name: "Action 2"},
	}
	links := []utils.Link{
		{Href: "/resource-servers?limit=30&offset=0", Rel: "self"},
	}
	var nilResourceID *string
	suite.mockService.On("GetActionList", mock.Anything,
		"rs-123", nilResourceID, providers.ActionKind(""), 30, 0).Return(&ActionList{
		TotalResults: 2,
		StartIndex:   1,
		Count:        2,
		Actions:      actions,
		Links:        links,
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceServerRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ActionListResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal(2, resp.TotalResults)
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceServerRequest_WithKindFilter() {
	var nilResourceID *string
	suite.mockService.On("GetActionList", mock.Anything,
		"rs-123", nilResourceID, providers.ActionKindTool, 30, 0).Return(&ActionList{
		TotalResults: 1,
		StartIndex:   1,
		Count:        1,
		Actions:      []providers.Action{{ID: "action-1", Name: "Tool 1", Kind: providers.ActionKindTool}},
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions?kind=tool", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceServerRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	suite.mockService.AssertExpectations(suite.T())
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceServerRequest_InvalidKind() {
	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions?kind=bogus", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceServerRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
	suite.mockService.AssertNotCalled(suite.T(), "GetActionList")
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceServerRequest_KindPromptRejected() {
	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions?kind=prompt", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceServerRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
	suite.mockService.AssertNotCalled(suite.T(), "GetActionList")
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceRequest_WithKindFilter() {
	resourceID := testResourceID
	suite.mockService.On("GetActionList", mock.Anything,
		"rs-123", &resourceID, providers.ActionKindResource, 30, 0).Return(&ActionList{
		TotalResults: 1,
		Actions:      []providers.Action{{ID: "action-1", Name: "Resource 1", Kind: providers.ActionKindResource}},
	}, nil)

	req := httptest.NewRequest(
		"GET", "/resource-servers/rs-123/resources/res-123/actions?kind=resource", nil,
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	suite.mockService.AssertExpectations(suite.T())
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceRequest_InvalidKind() {
	req := httptest.NewRequest(
		"GET", "/resource-servers/rs-123/resources/res-123/actions?kind=bogus", nil,
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
	suite.mockService.AssertNotCalled(suite.T(), "GetActionList")
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceServerRequest_Success() {
	reqBody := CreateActionRequest{
		Name:   "test-action",
		Handle: "test-handle",
	}

	var nilResourceID *string
	suite.mockService.On("CreateAction", mock.Anything,
		"rs-123", nilResourceID, mock.Anything).Return(&providers.Action{
		ID:     "action-123",
		Name:   "test-action",
		Handle: "test-handle",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/actions", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceServerRequest(w, req)

	suite.Equal(http.StatusCreated, w.Code)
	var resp ActionResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal("action-123", resp.ID)
	suite.Equal("test-handle", resp.Handle)
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceServerRequest_WithKind() {
	reqBody := CreateActionRequest{
		Name:   "test-tool",
		Handle: "test-tool-handle",
		Kind:   providers.ActionKindTool,
	}

	var nilResourceID *string
	suite.mockService.On("CreateAction", mock.Anything,
		"rs-123", nilResourceID, mock.MatchedBy(func(a providers.Action) bool {
			return a.Kind == providers.ActionKindTool
		})).Return(&providers.Action{
		ID:     "action-123",
		Name:   "test-tool",
		Handle: "test-tool-handle",
		Kind:   providers.ActionKindTool,
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/actions", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceServerRequest(w, req)

	suite.Equal(http.StatusCreated, w.Code)
	suite.Contains(w.Body.String(), `"kind":"tool"`)
	var resp ActionResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal(providers.ActionKindTool, resp.Kind)
	suite.mockService.AssertExpectations(suite.T())
}

func (suite *HandlerTestSuite) TestHandleActionGetAtResourceServerRequest_Success() {
	var nilResourceID *string
	suite.mockService.On("GetAction", mock.Anything,
		"rs-123", nilResourceID, "action-123").Return(&providers.Action{
		ID:   "action-123",
		Name: "test-action",
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionGetAtResourceServerRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceServerRequest_Success() {
	reqBody := UpdateActionRequest{
		Name:        "updated-action-name",
		Description: "updated description",
	}

	var nilResourceID *string
	suite.mockService.On("UpdateAction", mock.Anything,
		"rs-123", nilResourceID, "action-123", mock.Anything).Return(&providers.Action{
		ID:          "action-123",
		Description: "updated description",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123/actions/action-123", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceServerRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionDeleteAtResourceServerRequest_Success() {
	var nilResourceID *string
	suite.mockService.On("DeleteAction", mock.Anything,
		"rs-123", nilResourceID, "action-123").Return(nil)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionDeleteAtResourceServerRequest(w, req)

	suite.Equal(http.StatusNoContent, w.Code)
}

// Action Handler Tests (Resource Level)

func (suite *HandlerTestSuite) TestHandleActionListAtResourceRequest_Success() {
	actions := []providers.Action{
		{ID: "action-1", Name: "Action 1"},
	}

	resourceID := testResourceID
	suite.mockService.On("GetActionList", mock.Anything,
		"rs-123", &resourceID, providers.ActionKind(""), 30, 0).Return(&ActionList{
		TotalResults: 1,
		Actions:      actions,
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123/actions", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceRequest_Success() {
	reqBody := CreateActionRequest{
		Name:   "test-action",
		Handle: "test-handle",
	}

	resourceID := testResourceID
	suite.mockService.On("CreateAction", mock.Anything,
		"rs-123", &resourceID, mock.Anything).Return(&providers.Action{
		ID:     "action-123",
		Name:   "test-action",
		Handle: "test-handle",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/resources/res-123/actions", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceRequest(w, req)

	suite.Equal(http.StatusCreated, w.Code)
	var resp ActionResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal("action-123", resp.ID)
	suite.Equal("test-handle", resp.Handle)
}

func (suite *HandlerTestSuite) TestHandleActionGetAtResourceRequest_Success() {
	resourceID := testResourceID
	suite.mockService.On("GetAction", mock.Anything,
		"rs-123", &resourceID, "action-123").Return(&providers.Action{
		ID:   "action-123",
		Name: "test-action",
	}, nil)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", "res-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionGetAtResourceRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
}

// Helper Function Tests

func (suite *HandlerTestSuite) TestParsePaginationParams_Success() {
	req := httptest.NewRequest("GET", "/test?limit=50&offset=10", nil)

	limit, offset, err := parsePaginationParams(req.URL.Query())

	suite.Nil(err)
	suite.Equal(50, limit)
	suite.Equal(10, offset)
}

func (suite *HandlerTestSuite) TestParsePaginationParams_Defaults() {
	req := httptest.NewRequest("GET", "/test", nil)

	limit, offset, err := parsePaginationParams(req.URL.Query())

	suite.Nil(err)
	suite.Equal(30, limit) // Default page size
	suite.Equal(0, offset)
}

func (suite *HandlerTestSuite) TestParsePaginationParams_InvalidLimit() {
	req := httptest.NewRequest("GET", "/test?limit=invalid", nil)

	_, _, err := parsePaginationParams(req.URL.Query())

	suite.NotNil(err)
	suite.Equal(ErrorInvalidLimit.Code, err.Code)
}

func (suite *HandlerTestSuite) TestParsePaginationParams_InvalidOffset() {
	req := httptest.NewRequest("GET", "/test?offset=invalid", nil)

	_, _, err := parsePaginationParams(req.URL.Query())

	suite.NotNil(err)
	suite.Equal(ErrorInvalidOffset.Code, err.Code)
}

func (suite *HandlerTestSuite) TestParsePaginationParams_NegativeOffset() {
	req := httptest.NewRequest("GET", "/test?offset=-1", nil)

	_, _, err := parsePaginationParams(req.URL.Query())

	suite.NotNil(err)
	suite.Equal(ErrorInvalidOffset.Code, err.Code)
}

// Sanitization Tests

func (suite *HandlerTestSuite) TestSanitizeCreateResourceServerRequest() {
	input := &CreateResourceServerRequest{
		Name:        "  test-rs  ",
		Description: "  Test Description  ",
		OUID:        "  ou-123  ",
	}

	result := sanitizeCreateResourceServerRequest(input)

	// Verify exact trimmed values
	suite.Equal("test-rs", result.Name)
	suite.Equal("Test Description", result.Description)
	suite.Equal("ou-123", result.OUID)
}

func (suite *HandlerTestSuite) TestSanitizeCreateResourceRequest_WithParent() {
	parentID := "  parent-123  "
	input := &CreateResourceRequest{
		Name:   "  test-resource  ",
		Handle: "  test-handle  ",
		Parent: &parentID,
	}

	result := sanitizeCreateResourceRequest(input)

	suite.NotNil(result.Parent)
	suite.Equal("test-resource", result.Name)
	suite.Equal("test-handle", result.Handle)
	suite.Equal("parent-123", *result.Parent)
}

func (suite *HandlerTestSuite) TestSanitizeCreateResourceRequest_NullParent() {
	input := &CreateResourceRequest{
		Name:   "test-resource",
		Handle: "test-handle",
		Parent: nil,
	}

	result := sanitizeCreateResourceRequest(input)

	suite.Nil(result.Parent)
	suite.Equal("test-handle", result.Handle)
}

// Error Handling Tests

func (suite *HandlerTestSuite) TestHandleError_NotFoundStatus() {
	suite.mockService.On("GetResourceServer", mock.Anything,
		"rs-123").Return(nil, &ErrorResourceServerNotFound)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerGetRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleError_ConflictStatus() {
	reqBody := CreateResourceServerRequest{
		Name:       "test-rs",
		Identifier: "test-identifier",
		OUID:       "ou-123",
	}

	suite.mockService.On("CreateResourceServer", mock.Anything,
		mock.Anything).Return(nil, &ErrorHandleConflict)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers", bytes.NewReader(body))
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPostRequest(w, req)

	suite.Equal(http.StatusConflict, w.Code)
}

func (suite *HandlerTestSuite) TestHandleError_BadRequestStatus() {
	reqBody := CreateResourceServerRequest{
		Name: "",
		OUID: "ou-123",
	}

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers", bytes.NewReader(body))
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPostRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

// HandleActionPutAtResourceRequest Tests

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceRequest_Success() {
	reqBody := UpdateActionRequest{
		Name:        "updated-action-name",
		Description: "Updated description",
	}

	resourceID := testResourceID
	suite.mockService.On("UpdateAction", mock.Anything,
		"rs-123", &resourceID, "action-123", mock.Anything).Return(&providers.Action{
		ID:          "action-123",
		Name:        "test-action",
		Description: "Updated description",
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(
		"PUT", "/resource-servers/rs-123/resources/res-123/actions/action-123", bytes.NewReader(body),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ActionResponse
	err := json.Unmarshal(w.Body.Bytes(), &resp)
	suite.NoError(err)
	suite.Equal("action-123", resp.ID)
	suite.Equal("Updated description", resp.Description)
}

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceRequest_InvalidJSON() {
	req := httptest.NewRequest(
		"PUT", "/resource-servers/rs-123/resources/res-123/actions/action-123",
		bytes.NewReader([]byte("invalid json")),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceRequest_NotFound() {
	reqBody := UpdateActionRequest{
		Name:        "updated-action-name",
		Description: "Updated description",
	}

	resourceID := testResourceID
	suite.mockService.On("UpdateAction", mock.Anything,
		"rs-123", &resourceID, "action-123",
		mock.Anything).Return(nil, &ErrorActionNotFound)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(
		"PUT", "/resource-servers/rs-123/resources/res-123/actions/action-123", bytes.NewReader(body),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceRequest_ServiceError() {
	reqBody := UpdateActionRequest{
		Name:        "updated-action-name",
		Description: "Updated description",
	}

	resourceID := testResourceID
	suite.mockService.On("UpdateAction", mock.Anything,
		"rs-123", &resourceID, "action-123",
		mock.Anything).Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(
		"PUT", "/resource-servers/rs-123/resources/res-123/actions/action-123", bytes.NewReader(body),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

// HandleActionDeleteAtResourceRequest Tests

func (suite *HandlerTestSuite) TestHandleActionDeleteAtResourceRequest_Success() {
	resourceID := testResourceID
	suite.mockService.On("DeleteAction", mock.Anything,
		"rs-123", &resourceID, "action-123").Return(nil)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/resources/res-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionDeleteAtResourceRequest(w, req)

	suite.Equal(http.StatusNoContent, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionDeleteAtResourceRequest_NotFound() {
	resourceID := testResourceID
	suite.mockService.On("DeleteAction", mock.Anything,
		"rs-123", &resourceID, "action-123").Return(&ErrorActionNotFound)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/resources/res-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionDeleteAtResourceRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionDeleteAtResourceRequest_ServiceError() {
	resourceID := testResourceID
	suite.mockService.On("DeleteAction", mock.Anything,
		"rs-123", &resourceID, "action-123").
		Return(&tidcommon.InternalServerError)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/resources/res-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionDeleteAtResourceRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

// Additional edge case tests for better coverage

func (suite *HandlerTestSuite) TestHandleResourceServerPutRequest_InvalidJSON() {
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123", bytes.NewReader([]byte("invalid json")))
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPutRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPutRequest_ServiceError() {
	reqBody := UpdateResourceServerRequest{
		Name:       "updated-rs",
		Identifier: "test-identifier",
		OUID:       "ou-123",
	}

	suite.mockService.On("UpdateResourceServer", mock.Anything,
		"rs-123", mock.Anything).Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123", bytes.NewReader(body))
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPutRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerDeleteRequest_ServiceError() {
	suite.mockService.On("DeleteResourceServer", mock.Anything,
		"rs-123").Return(&tidcommon.InternalServerError)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerDeleteRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceListRequest_InvalidLimit() {
	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources?limit=invalid", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceListRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceListRequest_ServiceError() {
	suite.mockService.On("GetResourceList", mock.Anything,
		"rs-123", (*string)(nil), 30, 0).
		Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceListRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourcePostRequest_InvalidJSON() {
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/resources", bytes.NewReader([]byte("invalid json")))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourcePostRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourcePostRequest_ServiceError() {
	reqBody := CreateResourceRequest{
		Name:   "test-resource",
		Handle: "test-handle",
	}

	suite.mockService.On("CreateResource", mock.Anything,
		"rs-123", mock.Anything).Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/resources", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourcePostRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceGetRequest_NotFound() {
	suite.mockService.On("GetResource", mock.Anything,
		"rs-123", "res-123").Return(nil, &ErrorResourceNotFound)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceGetRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceGetRequest_ServiceError() {
	suite.mockService.On("GetResource", mock.Anything,
		"rs-123", "res-123").Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceGetRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourcePutRequest_InvalidJSON() {
	req := httptest.NewRequest(
		"PUT", "/resource-servers/rs-123/resources/res-123", bytes.NewReader([]byte("invalid json")),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourcePutRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourcePutRequest_ServiceError() {
	reqBody := UpdateResourceRequest{
		Name:        "updated-resource-name",
		Description: "updated",
	}

	suite.mockService.On("UpdateResource", mock.Anything,
		"rs-123", "res-123", mock.Anything).
		Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123/resources/res-123", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourcePutRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceDeleteRequest_ServiceError() {
	suite.mockService.On("DeleteResource", mock.Anything,
		"rs-123", "res-123").Return(&tidcommon.InternalServerError)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/resources/res-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "res-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceDeleteRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceServerRequest_InvalidLimit() {
	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions?limit=invalid", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceServerRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceServerRequest_ServiceError() {
	var nilResourceID *string
	suite.mockService.On("GetActionList", mock.Anything,
		"rs-123", nilResourceID, providers.ActionKind(""), 30, 0).Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions", nil)
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceServerRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceServerRequest_InvalidJSON() {
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/actions", bytes.NewReader([]byte("invalid json")))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceServerRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceServerRequest_ServiceError() {
	reqBody := CreateActionRequest{
		Name:   "test-action",
		Handle: "test-handle",
	}

	var nilResourceID *string
	suite.mockService.On("CreateAction", mock.Anything,
		"rs-123", nilResourceID, mock.Anything).
		Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/actions", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceServerRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionGetAtResourceServerRequest_NotFound() {
	var nilResourceID *string
	suite.mockService.On("GetAction", mock.Anything,
		"rs-123", nilResourceID, "action-123").Return(nil, &ErrorActionNotFound)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionGetAtResourceServerRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionGetAtResourceServerRequest_ServiceError() {
	var nilResourceID *string
	suite.mockService.On("GetAction", mock.Anything,
		"rs-123", nilResourceID, "action-123").
		Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionGetAtResourceServerRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceServerRequest_InvalidJSON() {
	req := httptest.NewRequest(
		"PUT", "/resource-servers/rs-123/actions/action-123", bytes.NewReader([]byte("invalid json")),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceServerRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPutAtResourceServerRequest_ServiceError() {
	reqBody := UpdateActionRequest{
		Name:        "updated-action-name",
		Description: "updated",
	}

	var nilResourceID *string
	suite.mockService.On("UpdateAction", mock.Anything,
		"rs-123", nilResourceID, "action-123",
		mock.Anything).Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123/actions/action-123", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionPutAtResourceServerRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionDeleteAtResourceServerRequest_ServiceError() {
	var nilResourceID *string
	suite.mockService.On("DeleteAction", mock.Anything,
		"rs-123", nilResourceID, "action-123").
		Return(&tidcommon.InternalServerError)

	req := httptest.NewRequest("DELETE", "/resource-servers/rs-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionDeleteAtResourceServerRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceRequest_InvalidLimit() {
	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123/actions?limit=invalid", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionListAtResourceRequest_ServiceError() {
	resourceID := testResourceID
	suite.mockService.On("GetActionList", mock.Anything,
		"rs-123", &resourceID, providers.ActionKind(""), 30, 0).
		Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123/actions", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	w := httptest.NewRecorder()

	suite.handler.HandleActionListAtResourceRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceRequest_InvalidJSON() {
	req := httptest.NewRequest(
		"POST", "/resource-servers/rs-123/resources/res-123/actions", bytes.NewReader([]byte("invalid json")),
	)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionPostAtResourceRequest_ServiceError() {
	reqBody := CreateActionRequest{
		Name:   "test-action",
		Handle: "test-handle",
	}

	resourceID := testResourceID
	suite.mockService.On("CreateAction", mock.Anything,
		"rs-123", &resourceID, mock.Anything).
		Return(nil, &tidcommon.InternalServerError)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers/rs-123/resources/res-123/actions", bytes.NewReader(body))
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	w := httptest.NewRecorder()

	suite.handler.HandleActionPostAtResourceRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionGetAtResourceRequest_NotFound() {
	resourceID := testResourceID
	suite.mockService.On("GetAction", mock.Anything,
		"rs-123", &resourceID, "action-123").Return(nil, &ErrorActionNotFound)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionGetAtResourceRequest(w, req)

	suite.Equal(http.StatusNotFound, w.Code)
}

func (suite *HandlerTestSuite) TestHandleActionGetAtResourceRequest_ServiceError() {
	resourceID := testResourceID
	suite.mockService.On("GetAction", mock.Anything,
		"rs-123", &resourceID, "action-123").
		Return(nil, &tidcommon.InternalServerError)

	req := httptest.NewRequest("GET", "/resource-servers/rs-123/resources/res-123/actions/action-123", nil)
	req.SetPathValue("rsId", "rs-123")
	req.SetPathValue("resourceId", testResourceID)
	req.SetPathValue("id", "action-123")
	w := httptest.NewRecorder()

	suite.handler.HandleActionGetAtResourceRequest(w, req)

	suite.Equal(http.StatusInternalServerError, w.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_ByProject() {
	suite.mockService.On("GetResourceServerListByProject", mock.Anything, testProjectID, "", 30, 0).
		Return(&ResourceServerList{
			TotalResults:    1,
			StartIndex:      1,
			Count:           1,
			ResourceServers: []providers.ResourceServer{{ID: "rs-1", Name: "RS 1", ProjectID: testProjectID}},
		}, nil)

	req := httptest.NewRequest("GET", "/resource-servers?projectId="+testProjectID, nil)
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ResourceServerListResponse
	suite.NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	suite.Require().Len(resp.ResourceServers, 1)
	suite.Equal(testProjectID, resp.ResourceServers[0].ProjectID)
	suite.mockService.AssertNotCalled(suite.T(), "GetOrganizationResourceServerList", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPostRequest_WithProject() {
	reqBody := CreateResourceServerRequest{
		Name:       "test-rs",
		Identifier: "test-identifier",
		ProjectID:  testProjectID,
	}
	suite.mockService.On("CreateResourceServer", mock.Anything,
		mock.MatchedBy(func(rs providers.ResourceServer) bool {
			return rs.ProjectID == testProjectID && rs.OUID == ""
		})).Return(&providers.ResourceServer{
		ID: "rs-123", Name: "test-rs", Identifier: "test-identifier", OUID: "ou-system", ProjectID: testProjectID,
	}, nil)

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest("POST", "/resource-servers", bytes.NewReader(body))
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPostRequest(w, req)

	suite.Equal(http.StatusCreated, w.Code)
	var resp ResourceServerResponse
	suite.NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	suite.Equal(testProjectID, resp.ProjectID)
	suite.Equal("ou-system", resp.OUID)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPostRequest_InvalidProject() {
	suite.mockService.On("CreateResourceServer", mock.Anything, mock.Anything).Return(nil, &ErrorInvalidProject)

	body, _ := json.Marshal(CreateResourceServerRequest{
		Name: "test-rs", Identifier: "test-identifier", ProjectID: "missing",
	})
	req := httptest.NewRequest("POST", "/resource-servers", bytes.NewReader(body))
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPostRequest(w, req)

	suite.Equal(http.StatusBadRequest, w.Code)
	suite.Contains(w.Body.String(), ErrorInvalidProject.Code)
}

func (suite *HandlerTestSuite) TestHandleResourceServerPutRequest_WithProject() {
	suite.mockService.On("UpdateResourceServer", mock.Anything, "rs-123",
		mock.MatchedBy(func(rs providers.ResourceServer) bool {
			return rs.ProjectID == testProjectID && rs.OUID == "ou-123"
		})).Return(&providers.ResourceServer{
		ID: "rs-123", Name: "test-rs", OUID: "ou-123", ProjectID: testProjectID,
	}, nil)

	body, _ := json.Marshal(UpdateResourceServerRequest{Name: "test-rs", OUID: "ou-123", ProjectID: testProjectID})
	req := httptest.NewRequest("PUT", "/resource-servers/rs-123", bytes.NewReader(body))
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleResourceServerPutRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	var resp ResourceServerResponse
	suite.NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	suite.Equal(testProjectID, resp.ProjectID)
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_OUFilter() {
	ouFilter := "&filter=" + url.QueryEscape(`ouId eq "ou-1"`)
	list := &ResourceServerList{ResourceServers: []providers.ResourceServer{{ID: "rs-1", OUID: "ou-1"}}}

	suite.Run("WithProject", func() {
		suite.SetupTest()
		suite.mockService.On("GetResourceServerListByProject", mock.Anything, testProjectID, "ou-1", 30, 0).
			Return(list, nil)

		w := httptest.NewRecorder()
		suite.handler.HandleResourceServerListRequest(w,
			httptest.NewRequest("GET", "/resource-servers?projectId="+testProjectID+ouFilter, nil))

		suite.Equal(http.StatusOK, w.Code)
	})

	suite.Run("WithoutProject", func() {
		suite.SetupTest()
		suite.mockService.On("GetResourceServerListByOUID", mock.Anything, "ou-1", 30, 0).Return(list, nil)

		w := httptest.NewRecorder()
		suite.handler.HandleResourceServerListRequest(w,
			httptest.NewRequest("GET", "/resource-servers?limit=30"+ouFilter, nil))

		suite.Equal(http.StatusOK, w.Code)
		suite.mockService.AssertNotCalled(suite.T(), "GetOrganizationResourceServerList", mock.Anything,
			mock.Anything, mock.Anything, mock.Anything)
	})
}

func (suite *HandlerTestSuite) TestHandleResourceServerListRequest_InvalidFilter() {
	testCases := []struct {
		name   string
		filter string
	}{
		{name: "OtherAttribute", filter: `name eq "orders"`},
		{name: "UnsupportedOperator", filter: `ouId co "ou-1"`},
		{name: "Malformed", filter: `ouId eq`},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			w := httptest.NewRecorder()
			suite.handler.HandleResourceServerListRequest(w,
				httptest.NewRequest("GET", "/resource-servers?filter="+url.QueryEscape(tc.filter), nil))

			suite.Equal(http.StatusBadRequest, w.Code)
			suite.Contains(w.Body.String(), ErrorInvalidFilter.Code)
		})
	}
}

func (suite *HandlerTestSuite) TestHandleSharingPolicyPostRequest() {
	suite.Run("records the policy", func() {
		suite.SetupTest()
		suite.mockService.On("CreateSharingPolicy", mock.Anything, "rs-123", mock.MatchedBy(
			func(req sharing.PolicyRequest) bool {
				return req.ChildUnits != nil && req.ChildUnits.Mode == sharing.ChildUnitsAll
			})).Return(sharing.Policy{ID: "policy-1", ResourceID: "rs-123"}, nil)
		req := httptest.NewRequest(http.MethodPost, "/resource-servers/rs-123/sharing-policies",
			strings.NewReader(`{"childUnits":{"mode":"all"}}`))
		req.SetPathValue("id", "rs-123")
		w := httptest.NewRecorder()

		suite.handler.HandleSharingPolicyPostRequest(w, req)

		suite.Equal(http.StatusCreated, w.Code)
		suite.Contains(w.Body.String(), `"id":"policy-1"`)
	})
	suite.Run("refuses a deployment-wide reach", func() {
		suite.SetupTest()
		req := httptest.NewRequest(http.MethodPost, "/resource-servers/rs-123/sharing-policies",
			strings.NewReader(`{"allUnits":{}}`))
		req.SetPathValue("id", "rs-123")
		w := httptest.NewRecorder()

		suite.handler.HandleSharingPolicyPostRequest(w, req)

		suite.Equal(http.StatusBadRequest, w.Code)
		suite.Contains(w.Body.String(), ErrorDeploymentWideSharingNotAllowed.Code)
		suite.mockService.AssertNotCalled(suite.T(), "CreateSharingPolicy", mock.Anything, mock.Anything,
			mock.Anything)
	})
	suite.Run("refuses a malformed body", func() {
		suite.SetupTest()
		req := httptest.NewRequest(http.MethodPost, "/resource-servers/rs-123/sharing-policies",
			strings.NewReader(`{`))
		req.SetPathValue("id", "rs-123")
		w := httptest.NewRecorder()

		suite.handler.HandleSharingPolicyPostRequest(w, req)

		suite.Equal(http.StatusBadRequest, w.Code)
	})
	suite.Run("an existing policy of the organization unit", func() {
		suite.SetupTest()
		suite.mockService.On("CreateSharingPolicy", mock.Anything, "rs-123", mock.Anything).
			Return(sharing.Policy{}, &ErrorSharingPolicyExists)
		req := httptest.NewRequest(http.MethodPost, "/resource-servers/rs-123/sharing-policies",
			strings.NewReader(`{"childUnits":{"mode":"all"}}`))
		req.SetPathValue("id", "rs-123")
		w := httptest.NewRecorder()

		suite.handler.HandleSharingPolicyPostRequest(w, req)

		suite.Equal(http.StatusConflict, w.Code)
	})
}

func (suite *HandlerTestSuite) TestHandleSharingPolicyListRequest() {
	suite.mockService.On("ListSharingPolicies", mock.Anything, "rs-123", 30, 0).Return(sharing.PolicyList{
		TotalResults: 1, StartIndex: 1, Count: 1, Policies: []sharing.Policy{{ID: "policy-1"}},
	}, nil)
	req := httptest.NewRequest(http.MethodGet, "/resource-servers/rs-123/sharing-policies?limit=30", nil)
	req.SetPathValue("id", "rs-123")
	w := httptest.NewRecorder()

	suite.handler.HandleSharingPolicyListRequest(w, req)

	suite.Equal(http.StatusOK, w.Code)
	suite.Contains(w.Body.String(), `"totalResults":1`)
}

func (suite *HandlerTestSuite) TestHandleSharingPolicyGetRequest() {
	suite.Run("returns the policy", func() {
		suite.SetupTest()
		suite.mockService.On("GetSharingPolicy", mock.Anything, "rs-123", "policy-1").
			Return(sharing.Policy{ID: "policy-1"}, nil)
		req := httptest.NewRequest(http.MethodGet, "/resource-servers/rs-123/sharing-policies/policy-1", nil)
		req.SetPathValue("id", "rs-123")
		req.SetPathValue("policyId", "policy-1")
		w := httptest.NewRecorder()

		suite.handler.HandleSharingPolicyGetRequest(w, req)

		suite.Equal(http.StatusOK, w.Code)
	})
	suite.Run("an unknown policy", func() {
		suite.SetupTest()
		suite.mockService.On("GetSharingPolicy", mock.Anything, "rs-123", "policy-1").
			Return(sharing.Policy{}, &ErrorSharingPolicyNotFound)
		req := httptest.NewRequest(http.MethodGet, "/resource-servers/rs-123/sharing-policies/policy-1", nil)
		req.SetPathValue("id", "rs-123")
		req.SetPathValue("policyId", "policy-1")
		w := httptest.NewRecorder()

		suite.handler.HandleSharingPolicyGetRequest(w, req)

		suite.Equal(http.StatusNotFound, w.Code)
	})
}

func (suite *HandlerTestSuite) TestHandleSharingPolicyPutRequest() {
	suite.mockService.On("UpdateSharingPolicy", mock.Anything, "rs-123", "policy-1", mock.MatchedBy(
		func(req sharing.PolicyRequest) bool { return req.Version == 2 })).
		Return(sharing.Policy{}, &ErrorSharingPolicyVersionMismatch)
	req := httptest.NewRequest(http.MethodPut, "/resource-servers/rs-123/sharing-policies/policy-1",
		strings.NewReader(`{"version":2,"childUnits":{"mode":"all"}}`))
	req.SetPathValue("id", "rs-123")
	req.SetPathValue("policyId", "policy-1")
	w := httptest.NewRecorder()

	suite.handler.HandleSharingPolicyPutRequest(w, req)

	suite.Equal(http.StatusConflict, w.Code)
}

func (suite *HandlerTestSuite) TestHandleSharingPolicyDeleteRequest() {
	suite.mockService.On("DeleteSharingPolicy", mock.Anything, "rs-123", "policy-1").Return(nil)
	req := httptest.NewRequest(http.MethodDelete, "/resource-servers/rs-123/sharing-policies/policy-1", nil)
	req.SetPathValue("id", "rs-123")
	req.SetPathValue("policyId", "policy-1")
	w := httptest.NewRecorder()

	suite.handler.HandleSharingPolicyDeleteRequest(w, req)

	suite.Equal(http.StatusNoContent, w.Code)
}

func (suite *HandlerTestSuite) TestHandleOverlayRuleGetRequest() {
	suite.Run("a reached organization unit", func() {
		suite.SetupTest()
		suite.mockService.On("ResolveSharingOverlay", mock.Anything, "rs-123", "ou-child").
			Return(sharing.ResolvedOverlay{OUID: "ou-child", Visible: true}, nil)
		req := httptest.NewRequest(http.MethodGet, "/resource-servers/rs-123/overlay-rules?ouId=ou-child", nil)
		req.SetPathValue("id", "rs-123")
		w := httptest.NewRecorder()

		suite.handler.HandleOverlayRuleGetRequest(w, req)

		suite.Equal(http.StatusOK, w.Code)
	})
	suite.Run("an organization unit never reached", func() {
		suite.SetupTest()
		suite.mockService.On("ResolveSharingOverlay", mock.Anything, "rs-123", "ou-child").
			Return(sharing.ResolvedOverlay{}, &ErrorResourceServerNotSharedToOU)
		req := httptest.NewRequest(http.MethodGet, "/resource-servers/rs-123/overlay-rules?ouId=ou-child", nil)
		req.SetPathValue("id", "rs-123")
		w := httptest.NewRecorder()

		suite.handler.HandleOverlayRuleGetRequest(w, req)

		suite.Equal(http.StatusNotFound, w.Code)
	})
}

// A read in an organization unit says whether the unit owns each resource server or is shared it; any other read
// says neither.
func (suite *HandlerTestSuite) TestToResourceServerListResponse_Ownership() {
	inOU := toResourceServerListResponse(&ResourceServerList{ResourceServers: []providers.ResourceServer{
		{ID: "rs-own", IsOwnedByOU: new(true)}, {ID: "rs-shared", IsReadOnly: true, IsOwnedByOU: new(false)},
	}})
	suite.Require().Len(inOU.ResourceServers, 2)
	suite.Equal(new(true), inOU.ResourceServers[0].IsOwnedByOU)
	suite.Equal(new(false), inOU.ResourceServers[1].IsOwnedByOU)
	suite.True(inOU.ResourceServers[1].IsReadOnly)

	plain := toResourceServerListResponse(&ResourceServerList{ResourceServers: []providers.ResourceServer{
		{ID: "rs-own"}}})
	suite.Nil(plain.ResourceServers[0].IsOwnedByOU)
}
