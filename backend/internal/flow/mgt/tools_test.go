// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/mcp/tool"
	"github.com/thunder-id/thunderid/internal/system/security"
)

type FlowToolsTestSuite struct {
	suite.Suite
}

func TestFlowToolsTestSuite(t *testing.T) {
	suite.Run(t, new(FlowToolsTestSuite))
}

func (suite *FlowToolsTestSuite) TestNewFlowTools() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	assert.NotNil(suite.T(), tools)
	assert.Equal(suite.T(), mockService, tools.flowService)
}

func (suite *FlowToolsTestSuite) TestListFlows_Success() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	expectedFlows := []BasicFlowDefinition{
		{
			ID:       "flow1",
			Handle:   "basic-login",
			Name:     "Basic Login",
			FlowType: providers.FlowTypeAuthentication,
		},
		{
			ID:       "flow2",
			Handle:   "registration",
			Name:     "User Registration",
			FlowType: providers.FlowTypeRegistration,
		},
	}

	mockService.On("ListOrganizationFlows", mock.Anything, 30, 0, providers.FlowType(""), false).Return(
		&FlowListResponse{
			TotalResults: 2,
			Flows:        expectedFlows,
		}, nil)

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := listFlowsInput{
		PaginationInput: tool.PaginationInput{Limit: 0, Offset: 0},
		FlowType:        "",
	}

	result, output, err := tools.listFlows(ctx, req, input)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), 2, output.TotalCount)
	assert.Len(suite.T(), output.Flows, 2)
	assert.Equal(suite.T(), "flow1", output.Flows[0].ID)

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestListFlows_WithFilter() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	expectedFlows := []BasicFlowDefinition{
		{
			ID:       "flow1",
			Handle:   "basic-login",
			Name:     "Basic Login",
			FlowType: providers.FlowTypeAuthentication,
		},
	}

	mockService.On(
		"ListOrganizationFlows",
		mock.Anything,
		30,
		0,
		providers.FlowTypeAuthentication,
		false,
	).Return(&FlowListResponse{
		TotalResults: 1,
		Flows:        expectedFlows,
	}, nil)

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := listFlowsInput{
		PaginationInput: tool.PaginationInput{Limit: 0, Offset: 0},
		FlowType:        string(providers.FlowTypeAuthentication),
	}

	result, output, err := tools.listFlows(ctx, req, input)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), 1, output.TotalCount)
	assert.Len(suite.T(), output.Flows, 1)

	mockService.AssertExpectations(suite.T())
}

// include_all lists the flows of projects too.
func (suite *FlowToolsTestSuite) TestListFlows_IncludeAll() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}
	mockService.On("ListOrganizationFlows", mock.Anything, 30, 0, providers.FlowType(""), true).
		Return(&FlowListResponse{TotalResults: 1, Flows: []BasicFlowDefinition{{ID: "flow1"}}}, nil)

	_, output, err := tools.listFlows(context.Background(), &mcp.CallToolRequest{}, listFlowsInput{IncludeAll: true})

	suite.Require().NoError(err)
	suite.Equal(1, output.TotalCount)
}

func (suite *FlowToolsTestSuite) TestListFlows_Error() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	mockService.On("ListOrganizationFlows", mock.Anything, 30, 0, providers.FlowType(""), false).
		Return(nil, &tidcommon.ServiceError{
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.database_error", DefaultValue: "database error"},
		})

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := listFlowsInput{
		PaginationInput: tool.PaginationInput{Limit: 0, Offset: 0},
		FlowType:        "",
	}

	result, output, err := tools.listFlows(ctx, req, input)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), flowListOutput{}, output)
	assert.Contains(suite.T(), err.Error(), "failed to list flows")

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestGetFlowByHandle_Success() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	expectedFlow := &providers.CompleteFlowDefinition{
		ID:       "flow123",
		Handle:   "basic-login",
		Name:     "Basic Login Flow",
		FlowType: providers.FlowTypeAuthentication,
		Nodes: []providers.NodeDefinition{
			{
				ID:   "start",
				Type: "START",
			},
			{
				ID:   "end",
				Type: "END",
			},
		},
	}

	mockService.On(
		"GetFlowByHandle",
		mock.Anything,
		"basic-login",
		providers.FlowTypeAuthentication,
	).Return(expectedFlow, nil)

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := getFlowByHandleInput{
		Handle:   "basic-login",
		FlowType: string(providers.FlowTypeAuthentication),
	}

	result, output, err := tools.getFlowByHandle(ctx, req, input)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), expectedFlow, output)

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestGetFlowByHandle_Error() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	mockService.On(
		"GetFlowByHandle",
		mock.Anything,
		"nonexistent",
		providers.FlowTypeAuthentication,
	).Return(nil, &tidcommon.ServiceError{
		ErrorDescription: tidcommon.I18nMessage{Key: "error.test.flow_not_found", DefaultValue: "flow not found"},
	})

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := getFlowByHandleInput{
		Handle:   "nonexistent",
		FlowType: string(providers.FlowTypeAuthentication),
	}

	result, output, err := tools.getFlowByHandle(ctx, req, input)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), output)
	assert.Contains(suite.T(), err.Error(), "failed to get flow by handle")

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestGetFlowByID_Success() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	expectedFlow := &providers.CompleteFlowDefinition{
		ID:       "flow123",
		Handle:   "basic-login",
		Name:     "Basic Login Flow",
		FlowType: providers.FlowTypeAuthentication,
	}

	mockService.On("GetFlow", mock.Anything, "flow123").Return(expectedFlow, nil)

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := tool.IDInput{ID: "flow123"}

	result, output, err := tools.getFlowByID(ctx, req, input)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), expectedFlow, output)

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestGetFlowByID_Error() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	mockService.On("GetFlow", mock.Anything, "flow123").Return(nil, &tidcommon.ServiceError{
		ErrorDescription: tidcommon.I18nMessage{Key: "error.test.flow_not_found", DefaultValue: "flow not found"},
	})

	ctx := context.Background()
	req := &mcp.CallToolRequest{}
	input := tool.IDInput{ID: "flow123"}

	result, output, err := tools.getFlowByID(ctx, req, input)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), output)
	assert.Contains(suite.T(), err.Error(), "failed to get flow")

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestCreateFlow_Success() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	inputFlow := FlowDefinition{
		Handle:   "new-flow",
		Name:     "New Flow",
		FlowType: providers.FlowTypeAuthentication,
		Nodes: []providers.NodeDefinition{
			{
				ID:   "start",
				Type: "START",
			},
			{
				ID:   "end",
				Type: "END",
			},
		},
	}

	createdFlow := &providers.CompleteFlowDefinition{
		ID:       "new-flow-id",
		Handle:   "new-flow",
		Name:     "New Flow",
		FlowType: providers.FlowTypeAuthentication,
		Nodes:    inputFlow.Nodes,
	}

	mockService.On("CreateFlow", mock.Anything, &inputFlow).Return(createdFlow, nil)

	ctx := context.Background()
	req := &mcp.CallToolRequest{}

	result, output, err := tools.createFlow(ctx, req, inputFlow)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), createdFlow, output)

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestCreateFlow_Error() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	inputFlow := FlowDefinition{
		Handle:   "invalid-flow",
		Name:     "Invalid Flow",
		FlowType: providers.FlowTypeAuthentication,
	}

	mockService.On("CreateFlow", mock.Anything, &inputFlow).Return(nil, &tidcommon.ServiceError{
		ErrorDescription: tidcommon.I18nMessage{Key: "error.test.validation_error", DefaultValue: "validation error"},
	})

	ctx := context.Background()
	req := &mcp.CallToolRequest{}

	result, output, err := tools.createFlow(ctx, req, inputFlow)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), output)
	assert.Contains(suite.T(), err.Error(), "failed to create flow")

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestUpdateFlow_Success() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	currentFlow := &providers.CompleteFlowDefinition{
		ID:       "flow123",
		Handle:   "existing-flow",
		Name:     "Old Name",
		FlowType: providers.FlowTypeAuthentication,
		OUID:     "ou-1",
		Nodes: []providers.NodeDefinition{
			{
				ID:   "start",
				Type: "START",
			},
		},
	}

	inputUpdate := updateFlowInput{
		ID:   "flow123",
		Name: "Updated Name",
		Nodes: []providers.NodeDefinition{
			{
				ID:   "start",
				Type: "START",
			},
			{
				ID:   "end",
				Type: "END",
			},
		},
	}

	updatedFlow := &providers.CompleteFlowDefinition{
		ID:       "flow123",
		Handle:   "existing-flow",
		Name:     "Updated Name",
		FlowType: providers.FlowTypeAuthentication,
		OUID:     "ou-1",
		Nodes:    inputUpdate.Nodes,
	}

	mockService.On("GetFlow", mock.Anything, "flow123").Return(currentFlow, nil)
	mockService.On("UpdateFlow", mock.Anything, "flow123", &FlowDefinition{
		Handle:   "existing-flow",
		FlowType: providers.FlowTypeAuthentication,
		OUID:     "ou-1",
		Name:     "Updated Name",
		Nodes:    inputUpdate.Nodes,
	}).Return(updatedFlow, nil)

	ctx := context.Background()
	req := &mcp.CallToolRequest{}

	result, output, err := tools.updateFlow(ctx, req, inputUpdate)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), updatedFlow, output)

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestUpdateFlow_GetFlowError() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	inputUpdate := updateFlowInput{
		ID:   "flow123",
		Name: "Updated Name",
		Nodes: []providers.NodeDefinition{
			{
				ID:   "start",
				Type: "START",
			},
		},
	}

	mockService.On("GetFlow", mock.Anything, "flow123").Return(nil, &tidcommon.ServiceError{
		ErrorDescription: tidcommon.I18nMessage{Key: "error.test.flow_not_found", DefaultValue: "flow not found"},
	})

	ctx := context.Background()
	req := &mcp.CallToolRequest{}

	result, output, err := tools.updateFlow(ctx, req, inputUpdate)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), output)
	assert.Contains(suite.T(), err.Error(), "failed to get flow")

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestUpdateFlow_UpdateError() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	currentFlow := &providers.CompleteFlowDefinition{
		ID:       "flow123",
		Handle:   "existing-flow",
		Name:     "Old Name",
		FlowType: providers.FlowTypeAuthentication,
	}

	inputUpdate := updateFlowInput{
		ID:   "flow123",
		Name: "Updated Name",
		Nodes: []providers.NodeDefinition{
			{
				ID:   "start",
				Type: "START",
			},
		},
	}

	mockService.On("GetFlow", mock.Anything, "flow123").Return(currentFlow, nil)
	mockService.On("UpdateFlow", mock.Anything, "flow123", &FlowDefinition{
		Handle:   "existing-flow",
		FlowType: providers.FlowTypeAuthentication,
		Name:     "Updated Name",
		Nodes:    inputUpdate.Nodes,
	}).Return(nil, &tidcommon.ServiceError{
		ErrorDescription: tidcommon.I18nMessage{Key: "error.test.validation_error", DefaultValue: "validation error"},
	})

	ctx := context.Background()
	req := &mcp.CallToolRequest{}

	result, output, err := tools.updateFlow(ctx, req, inputUpdate)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), output)
	assert.Contains(suite.T(), err.Error(), "failed to update flow")

	mockService.AssertExpectations(suite.T())
}

func (suite *FlowToolsTestSuite) TestRegisterMCPTools() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "test-server",
		Version: "1.0.0",
	}, nil)

	// Register tools
	registerMCPTools(server, mockService)

	// Verify tools are registered by checking server has tools
	// Note: We can't directly verify the tools list without accessing internal server state,
	// but we can verify the function doesn't panic
	assert.NotNil(suite.T(), server)
}

// TestRegisteredToolsRequireFlowPermissions verifies that every flow MCP tool is mapped to a flow
// catalog permission, so none falls back to root by accident, and that each write tool states whether
// it is destructive.
func (suite *FlowToolsTestSuite) TestRegisteredToolsRequireFlowPermissions() {
	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	registerMCPTools(server, NewFlowMgtServiceInterfaceMock(suite.T()))

	ctx := context.Background()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	_, err := server.Connect(ctx, serverTransport, nil)
	suite.Require().NoError(err)
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil).
		Connect(ctx, clientTransport, nil)
	suite.Require().NoError(err)
	defer func() { _ = session.Close() }()
	tools, err := session.ListTools(ctx, nil)
	suite.Require().NoError(err)

	suite.Require().NotEmpty(tools.Tools)
	byName := map[string]*mcp.Tool{}
	for _, registered := range tools.Tools {
		byName[registered.Name] = registered
	}
	for name, destructive := range map[string]bool{"create_flow": false, "update_flow": true} {
		suite.Require().Contains(byName, name)
		suite.Require().NotNil(byName[name].Annotations.DestructiveHint, name)
		suite.Equal(destructive, *byName[name].Annotations.DestructiveHint, name)
	}
	security.ForEachPermissionPlaneForTest(func(plane string) {
		suite.Run(plane, func() {
			p := security.GetSystemPermissions()
			for _, registered := range tools.Tools {
				assert.Contains(suite.T(), []string{p.FlowView, p.FlowCreate, p.FlowUpdate, p.FlowDelete},
					security.ResolveMCPToolPermission(registered.Name),
					"tool %q must require a flow permission", registered.Name)
			}
		})
	})
}

func (suite *FlowToolsTestSuite) TestGetListFlowsSchema() {
	schema := getListFlowsSchema()

	assert.NotNil(suite.T(), schema)
}

func (suite *FlowToolsTestSuite) TestGetFlowByHandleSchema() {
	schema := getFlowByHandleSchema()

	assert.NotNil(suite.T(), schema)
}

func (suite *FlowToolsTestSuite) TestGetFlowByIDSchema() {
	schema := getFlowByIDSchema()

	assert.NotNil(suite.T(), schema)
}

func (suite *FlowToolsTestSuite) TestGetCreateFlowSchema() {
	schema := getCreateFlowSchema()

	assert.NotNil(suite.T(), schema)
	assert.NotContains(suite.T(), schema.Required, "ouId")
	assert.Contains(suite.T(), schema.Properties, "projectId")
}

func (suite *FlowToolsTestSuite) TestGetUpdateFlowSchema() {
	schema := getUpdateFlowSchema()

	assert.NotNil(suite.T(), schema)
}

func (suite *FlowToolsTestSuite) TestListFlows_ForAProject() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	expectedFlows := []BasicFlowDefinition{{ID: "flow1", ProjectID: "project-1"}}
	mockService.EXPECT().ListFlowsByProject(mock.Anything, "project-1", "",
		providers.FlowTypeAuthentication, 30, 0).Return(&FlowListResponse{TotalResults: 1, Flows: expectedFlows}, nil)

	result, output, err := tools.listFlows(context.Background(), &mcp.CallToolRequest{}, listFlowsInput{
		FlowType:  string(providers.FlowTypeAuthentication),
		ProjectID: "project-1",
	})

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), 1, output.TotalCount)
	assert.Equal(suite.T(), expectedFlows, output.Flows)
}

func (suite *FlowToolsTestSuite) TestListFlows_ForAProjectError() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	mockService.EXPECT().ListFlowsByProject(mock.Anything, "project-1", "", providers.FlowType(""), 30, 0).
		Return(nil, &tidcommon.InternalServerError)

	_, _, err := tools.listFlows(context.Background(), &mcp.CallToolRequest{}, listFlowsInput{ProjectID: "project-1"})

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to list flows")
}

func (suite *FlowToolsTestSuite) TestCreateFlow_WithProject() {
	mockService := NewFlowMgtServiceInterfaceMock(suite.T())
	tools := &flowTools{flowService: mockService}

	input := FlowDefinition{
		Handle:    "basic-login",
		Name:      "Basic Login",
		FlowType:  providers.FlowTypeAuthentication,
		ProjectID: "project-1",
	}
	mockService.EXPECT().CreateFlow(mock.Anything, &input).Return(&providers.CompleteFlowDefinition{
		ID:        "flow1",
		ProjectID: "project-1",
	}, nil)

	_, output, err := tools.createFlow(context.Background(), &mcp.CallToolRequest{}, input)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "project-1", output.ProjectID)
}

func (suite *FlowToolsTestSuite) TestGetListFlowsSchema_HasProjectID() {
	schema := getListFlowsSchema()

	assert.Contains(suite.T(), schema.Properties, "project_id")
}
