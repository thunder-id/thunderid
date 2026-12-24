// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
)

type TaskExecutionNodeTestSuite struct {
	suite.Suite
	mockExecutor *ExecutorInterfaceMock
}

func TestTaskExecutionNodeTestSuite(t *testing.T) {
	suite.Run(t, new(TaskExecutionNodeTestSuite))
}

func (s *TaskExecutionNodeTestSuite) SetupTest() {
	s.mockExecutor = NewExecutorInterfaceMock(s.T())
}

func (s *TaskExecutionNodeTestSuite) TestNewTaskExecutionNode() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{"key": "value"}, true, false)

	s.NotNil(node)
	s.Equal("task-1", node.GetID())
	s.Equal(common.NodeTypeTaskExecution, node.GetType())
	s.True(node.IsStartNode())
	s.False(node.IsFinalNode())
}

func (s *TaskExecutionNodeTestSuite) TestExecutorMethods() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, ok := node.(ExecutorBackedNodeInterface)
	s.True(ok)

	s.Empty(execNode.GetExecutorName())
	s.Nil(execNode.GetExecutor())

	execNode.SetExecutorName("test-executor")
	s.Equal("test-executor", execNode.GetExecutorName())

	s.mockExecutor.On("GetName").Return("mock-executor")
	execNode.SetExecutor(s.mockExecutor)
	s.NotNil(execNode.GetExecutor())
	s.Equal("mock-executor", execNode.GetExecutorName())
}

func (s *TaskExecutionNodeTestSuite) TestExecuteNoExecutor() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	ctx := &providers.NodeContext{ExecutionID: "test-flow"}

	resp, err := node.Execute(ctx)

	s.NotNil(err)
	s.Nil(resp)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteSuccess() {
	tests := []struct {
		name           string
		setupMock      func(*ExecutorInterfaceMock)
		expectedStatus common.NodeStatus
		expectedType   common.NodeResponseType
	}{
		{
			name: "Complete execution",
			setupMock: func(m *ExecutorInterfaceMock) {
				m.On("GetName").Return("test-executor").Once()
				m.On("Execute", mock.Anything).Return(
					&providers.ExecutorResponse{
						Status:         providers.ExecComplete,
						AdditionalData: map[string]string{"key": "value"},
						RuntimeData:    map[string]string{"runtime": "data"},
					}, nil,
				).Once()
			},
			expectedStatus: common.NodeStatusComplete,
			expectedType:   "",
		},
		{
			name: "User input required",
			setupMock: func(m *ExecutorInterfaceMock) {
				m.On("GetName").Return("test-executor").Once()
				m.On("Execute", mock.Anything).Return(
					&providers.ExecutorResponse{
						Status: providers.ExecUserInputRequired,
						Inputs: []providers.Input{{Identifier: "username", Required: true}},
					}, nil,
				).Once()
			},
			expectedStatus: common.NodeStatusIncomplete,
			expectedType:   common.NodeResponseTypeView,
		},
		{
			name: "External redirection",
			setupMock: func(m *ExecutorInterfaceMock) {
				m.On("GetName").Return("test-executor").Once()
				m.On("Execute", mock.Anything).Return(
					&providers.ExecutorResponse{
						Status:      providers.ExecExternalRedirection,
						RedirectURL: "https://example.com/auth",
					}, nil,
				).Once()
			},
			expectedStatus: common.NodeStatusIncomplete,
			expectedType:   common.NodeResponseTypeRedirection,
		},
		{
			name: "Retry execution",
			setupMock: func(m *ExecutorInterfaceMock) {
				m.On("GetName").Return("test-executor").Once()
				m.On("Execute", mock.Anything).Return(
					&providers.ExecutorResponse{Status: providers.ExecRetry},
					nil,
				).Once()
			},
			expectedStatus: common.NodeStatusIncomplete,
			expectedType:   common.NodeResponseTypeRetry,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			mockExec := NewExecutorInterfaceMock(s.T())
			node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
			execNode, _ := node.(ExecutorBackedNodeInterface)
			tt.setupMock(mockExec)
			execNode.SetExecutor(mockExec)

			ctx := &providers.NodeContext{ExecutionID: "test-flow"}
			resp, err := node.Execute(ctx)

			s.Nil(err)
			s.NotNil(resp)
			s.Equal(tt.expectedStatus, resp.Status)
			s.Equal(tt.expectedType, resp.Type)
		})
	}
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailure() {
	s.mockExecutor.On("GetName").Return("test-executor").Once()
	s.mockExecutor.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "AUTH_FAILED"}},
		},
		nil,
	).Once()

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetExecutor(s.mockExecutor)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusFailure, resp.Status)
	s.Equal("AUTH_FAILED", resp.Error.Error.DefaultValue)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithOnFailureHandler() {
	s.mockExecutor.On("GetName").Return("test-executor").Once()
	s.mockExecutor.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "AUTH_FAILED"}},
		},
		nil,
	).Once()

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetOnFailure("error-prompt")
	execNode.SetExecutor(s.mockExecutor)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("error-prompt", resp.NextNodeID)
	s.Equal("AUTH_FAILED", resp.Error.Error.DefaultValue)
	s.NotNil(resp.RuntimeData)
	var svcErr217 tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr217))
	s.Equal("AUTH_FAILED", svcErr217.Error.DefaultValue)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteExecutorError() {
	s.mockExecutor.On("GetName").Return("test-executor").Once()
	s.mockExecutor.On("Execute", mock.Anything).Return(nil, assert.AnError).Once()

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetExecutor(s.mockExecutor)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.NotNil(err)
	s.Nil(resp)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteNilExecutorResponse() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	s.mockExecutor.On("GetName").Return("test-executor").Once()
	s.mockExecutor.On("Execute", mock.Anything).Return(nil, nil).Once()
	execNode.SetExecutor(s.mockExecutor)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.NotNil(err)
	s.Nil(resp)
}

func (s *TaskExecutionNodeTestSuite) TestExecutePopulatedNodeProperties() {
	mockExec := NewExecutorInterfaceMock(s.T())

	props := map[string]interface{}{"k": "v"}
	node := newTaskExecutionNode("task-props", props, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(props, ctx.NodeProperties)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteResolvesVariablePlaceholders() {
	mockExec := NewExecutorInterfaceMock(s.T())

	props := map[string]interface{}{
		"validitySeconds": "{{var(otpValidity)}}",
		"greeting":        "Hello {{var(brand)}}",
		"untouched":       "{{ctx(ouId)}}",
	}
	node := newTaskExecutionNode("task-vars", props, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()
	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		RuntimeData: map[string]string{"var.otpValidity": "120", "var.brand": `"acme"`},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(float64(120), ctx.NodeProperties["validitySeconds"])
	s.Equal("Hello acme", ctx.NodeProperties["greeting"])
	s.Equal("{{ctx(ouId)}}", ctx.NodeProperties["untouched"])
	s.Equal("{{var(otpValidity)}}", node.GetProperties()["validitySeconds"],
		"the node's own properties are not changed")
}

func (s *TaskExecutionNodeTestSuite) TestBuildNodeResponse() {
	tests := []struct {
		name         string
		execStatus   providers.ExecutorStatus
		nodeStatus   common.NodeStatus
		responseType common.NodeResponseType
	}{
		{"ExecComplete", providers.ExecComplete, common.NodeStatusComplete, ""},
		{"ExecUserInputRequired", providers.ExecUserInputRequired, common.NodeStatusIncomplete,
			common.NodeResponseTypeView},
		{"ExecExternalRedirection", providers.ExecExternalRedirection, common.NodeStatusIncomplete,
			common.NodeResponseTypeRedirection},
		{"ExecRetry", providers.ExecRetry, common.NodeStatusIncomplete, common.NodeResponseTypeRetry},
		{"ExecFailure", providers.ExecFailure, common.NodeStatusFailure, ""},
		{"Unknown status", providers.ExecutorStatus("UNKNOWN"), common.NodeStatusIncomplete, ""},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false).(*taskExecutionNode)
			execResp := &providers.ExecutorResponse{Status: tt.execStatus}
			nodeResp := node.buildNodeResponse(execResp)

			s.NotNil(nodeResp)
			s.Equal(tt.nodeStatus, nodeResp.Status)
			s.Equal(tt.responseType, nodeResp.Type)
			s.NotNil(nodeResp.AdditionalData)
			s.NotNil(nodeResp.RuntimeData)
			s.NotNil(nodeResp.Inputs)
			s.NotNil(nodeResp.Actions)
		})
	}
}

func (s *TaskExecutionNodeTestSuite) TestModeMethods() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, ok := node.(ExecutorBackedNodeInterface)
	s.True(ok)

	// Test default mode is empty
	s.Empty(execNode.GetMode())

	// Test setting mode
	execNode.SetMode("send")
	s.Equal("send", execNode.GetMode())

	// Test updating mode
	execNode.SetMode("verify")
	s.Equal("verify", execNode.GetMode())
}

func (s *TaskExecutionNodeTestSuite) TestExecuteWithMode() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	// Set mode
	execNode.SetMode("send")

	var capturedCtx *providers.NodeContext
	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		capturedCtx = args.Get(0).(*providers.NodeContext)
	}).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.NotNil(capturedCtx)
	s.Equal("send", capturedCtx.ExecutorMode, "Mode should be set in context before calling executor")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteEnrichesRuntimeData() {
	mockExec := NewExecutorInterfaceMock(s.T())
	props := map[string]interface{}{
		"idpId":    "idp-123",
		"senderId": "sender-456",
	}
	node := newTaskExecutionNode("task-1", props, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	var capturedCtx *providers.NodeContext
	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		capturedCtx = args.Get(0).(*providers.NodeContext)
	}).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		EntityID:    "app-789",
		RuntimeData: map[string]string{"existing": "value"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.NotNil(capturedCtx)
	s.Equal("value", capturedCtx.RuntimeData["existing"])
	s.Equal("app-789", capturedCtx.RuntimeData["applicationId"])
	s.Equal("idp-123", capturedCtx.RuntimeData["idpId"])
	s.Equal("sender-456", capturedCtx.RuntimeData["senderId"])
	s.Equal("app-789", ctx.RuntimeData["applicationId"])
}

func (s *TaskExecutionNodeTestSuite) TestOnSuccessMethods() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, ok := node.(ExecutorBackedNodeInterface)
	s.True(ok)

	// Test default onSuccess is empty
	s.Empty(execNode.GetOnSuccess())

	// Test setting onSuccess
	execNode.SetOnSuccess("success-node")
	s.Equal("success-node", execNode.GetOnSuccess())

	// Test updating onSuccess
	execNode.SetOnSuccess("another-success-node")
	s.Equal("another-success-node", execNode.GetOnSuccess())
}

func (s *TaskExecutionNodeTestSuite) TestOnFailureMethods() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, ok := node.(ExecutorBackedNodeInterface)
	s.True(ok)

	// Test default onFailure is empty
	s.Empty(execNode.GetOnFailure())

	// Test setting onFailure
	execNode.SetOnFailure("failure-node")
	s.Equal("failure-node", execNode.GetOnFailure())

	// Test updating onFailure
	execNode.SetOnFailure("another-failure-node")
	s.Equal("another-failure-node", execNode.GetOnFailure())
}

func (s *TaskExecutionNodeTestSuite) TestExecuteWithOnSuccess() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	// Set onSuccess handler
	execNode.SetOnSuccess("success-node")

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("success-node", resp.NextNodeID, "OnSuccess node should be set as next node")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteWithEmptyNodeProperties() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", nil, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	var capturedCtx *providers.NodeContext
	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		capturedCtx = args.Get(0).(*providers.NodeContext)
	}).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.NotNil(capturedCtx)
	s.NotNil(capturedCtx.NodeProperties, "NodeProperties should be initialized even if empty")
	s.Empty(capturedCtx.NodeProperties)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithoutOnFailureHandler() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "AUTH_FAILED"}},
		},
		nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusFailure, resp.Status, "Status should remain failure without onFailure handler")
	s.Empty(resp.NextNodeID, "NextNodeID should not be set without onFailure handler")
	s.Equal("AUTH_FAILED", resp.Error.Error.DefaultValue)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteCompleteWithoutOnSuccess() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Empty(resp.NextNodeID, "NextNodeID should not be set without onSuccess handler")
}

func (s *TaskExecutionNodeTestSuite) TestBuildNodeResponseWithNilMaps() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false).(*taskExecutionNode)
	execResp := &providers.ExecutorResponse{
		Status:         providers.ExecComplete,
		AdditionalData: nil,
		RuntimeData:    nil,
		Inputs:         nil,
	}

	nodeResp := node.buildNodeResponse(execResp)

	s.NotNil(nodeResp)
	s.NotNil(nodeResp.AdditionalData, "AdditionalData should be initialized")
	s.NotNil(nodeResp.RuntimeData, "RuntimeData should be initialized")
	s.NotNil(nodeResp.Inputs, "Inputs should be initialized")
	s.NotNil(nodeResp.Actions, "Actions should be initialized")
	s.Empty(nodeResp.AdditionalData)
	s.Empty(nodeResp.RuntimeData)
	s.Empty(nodeResp.Inputs)
	s.Empty(nodeResp.Actions)
}

func (s *TaskExecutionNodeTestSuite) TestBuildNodeResponsePreservesExecutorData() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false).(*taskExecutionNode)
	execResp := &providers.ExecutorResponse{
		Status:         providers.ExecComplete,
		Error:          &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "TEST_FAILURE"}},
		Inputs:         []providers.Input{{Identifier: "email", Required: true}},
		AdditionalData: map[string]string{"key1": "value1"},
		RedirectURL:    "https://example.com",
		RuntimeData:    map[string]string{"runtime": "data"},
		Assertion:      "assertion-token",
		RollbackData:   providers.RollbackData{Actions: []providers.RollbackAction{{Action: "create", Ref: "ou-1"}}},
	}

	nodeResp := node.buildNodeResponse(execResp)

	s.NotNil(nodeResp)
	s.Equal("TEST_FAILURE", nodeResp.Error.Error.DefaultValue)
	s.Equal(1, len(nodeResp.Inputs))
	s.Equal("email", nodeResp.Inputs[0].Identifier)
	s.Equal("value1", nodeResp.AdditionalData["key1"])
	s.Equal("https://example.com", nodeResp.RedirectURL)
	s.Equal("data", nodeResp.RuntimeData["runtime"])
	s.Equal("assertion-token", nodeResp.Assertion)
	s.Equal(execResp.RollbackData.Actions, nodeResp.RollbackActions)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithOnFailureStoresFailureReason() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("error-handler")

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status:      providers.ExecFailure,
			Error:       &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "CUSTOM_ERROR"}},
			RuntimeData: map[string]string{"existing": "data"},
		},
		nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("error-handler", resp.NextNodeID)
	s.Equal("CUSTOM_ERROR", resp.Error.Error.DefaultValue)
	var svcErr598 tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr598))
	s.Equal("CUSTOM_ERROR", svcErr598.Error.DefaultValue, "Failure reason should be stored in RuntimeData")
	s.Equal("data", resp.RuntimeData["existing"], "Existing runtime data should be preserved")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithOnFailureInitializesRuntimeData() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("error-handler")

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status:      providers.ExecFailure,
			Error:       &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "CUSTOM_ERROR"}},
			RuntimeData: nil, // RuntimeData is nil
		},
		nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("error-handler", resp.NextNodeID)
	s.Equal("CUSTOM_ERROR", resp.Error.Error.DefaultValue)
	s.NotNil(resp.RuntimeData, "RuntimeData should be initialized if nil")
	var svcErr630 tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr630))
	s.Equal("CUSTOM_ERROR", svcErr630.Error.DefaultValue, "Failure reason should be stored in RuntimeData")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithNilErrorAndOnFailure() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("error-handler")

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  nil, // No error — onFailure handler should still be triggered
		},
		nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status, "Should forward to onFailure handler even without error")
	s.Equal("error-handler", resp.NextNodeID, "NextNodeID should be set to onFailure handler")
	s.Nil(resp.Error, "Error should remain nil")
	s.NotContains(resp.RuntimeData, "failureReasonJSON",
		"failureReasonJSON should not be set when Error is nil")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithOnFailureClearsNodeInputs() {
	mockExec := NewExecutorInterfaceMock(s.T())

	inputs := []providers.Input{
		{Identifier: "email", Required: true},
	}

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("prompt-email")
	execNode.(*taskExecutionNode).inputs = inputs

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error: &tidcommon.ServiceError{
				Error: tidcommon.I18nMessage{DefaultValue: "A user with this email already exists"},
			},
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"email": "existing@example.com",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("prompt-email", resp.NextNodeID)
	var svcErr698 tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr698))
	s.Equal("A user with this email already exists", svcErr698.Error.DefaultValue)
	s.Empty(ctx.UserInputs["email"], "Email should be cleared from UserInputs on onFailure")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithOnFailureNoNodeInputsPreservesUserInputs() {
	mockExec := NewExecutorInterfaceMock(s.T())

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("error-handler")
	// No inputs configured on the node

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "SOME_ERROR"}},
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("error-handler", resp.NextNodeID)
	s.Equal("user@example.com", ctx.UserInputs["email"],
		"UserInputs should be preserved when no node inputs are configured")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteFailureWithOnFailureClearsMultipleInputsPreservesOthers() {
	mockExec := NewExecutorInterfaceMock(s.T())

	inputs := []providers.Input{
		{Identifier: "username", Required: true},
		{Identifier: "password", Required: true},
	}

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("error-handler")
	execNode.(*taskExecutionNode).inputs = inputs

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "AUTH_FAILED"}},
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username":    "testuser",
			"password":    "wrongpassword",
			"remember_me": "true",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("error-handler", resp.NextNodeID)
	s.Empty(ctx.UserInputs["username"], "Node input 'username' should be cleared")
	s.Empty(ctx.UserInputs["password"], "Node input 'password' should be cleared")
	s.Equal("true", ctx.UserInputs["remember_me"],
		"Non-node user inputs should be preserved after onFailure")
}

func (s *TaskExecutionNodeTestSuite) TestOnIncomplete() {
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, ok := node.(ExecutorBackedNodeInterface)
	s.True(ok)

	// Test default onIncomplete is empty
	s.Empty(execNode.GetOnIncomplete())

	// Test setting onIncomplete
	execNode.SetOnIncomplete("prompt-node")
	s.Equal("prompt-node", execNode.GetOnIncomplete())

	// Test updating onIncomplete
	execNode.SetOnIncomplete("another-prompt-node")
	s.Equal("another-prompt-node", execNode.GetOnIncomplete())
}

func (s *TaskExecutionNodeTestSuite) TestExecuteIncompleteWithOnIncompleteHandler() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnIncomplete("prompt-credentials")

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecUserInputRequired,
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status, "Should forward to onIncomplete node")
	s.Equal("prompt-credentials", resp.NextNodeID)
}

// executeRedirection runs a node whose executor, named executorName, answers with a redirection while the node
// has an onIncomplete target.
func (s *TaskExecutionNodeTestSuite) executeRedirection(executorName string) *common.NodeResponse {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnIncomplete("prompt-code")

	mockExec.On("GetName").Return(executorName).Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status:      providers.ExecExternalRedirection,
			RedirectURL: "https://pin.example.com/entry",
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	resp, err := node.Execute(&providers.NodeContext{ExecutionID: "test-flow"})

	s.Nil(err)
	s.Require().NotNil(resp)
	return resp
}

func (s *TaskExecutionNodeTestSuite) TestExecuteExtensionRedirectionIsNotForwardedToOnIncomplete() {
	for _, executorName := range []string{executormeta.ExecutorNameExtension,
		executormeta.ExecutorNameExtensionFederation} {
		s.Run(executorName, func() {
			resp := s.executeRedirection(executorName)

			s.Equal(common.NodeStatusIncomplete, resp.Status, "A redirection pauses on this node")
			s.Equal(common.NodeResponseTypeRedirection, resp.Type)
			s.Equal("https://pin.example.com/entry", resp.RedirectURL)
			s.Empty(resp.NextNodeID)
		})
	}
}

func (s *TaskExecutionNodeTestSuite) TestExecuteOtherRedirectionIsForwardedToOnIncomplete() {
	resp := s.executeRedirection(executormeta.ExecutorNameOAuth)

	s.Equal(common.NodeStatusForward, resp.Status, "Other executors keep forwarding to onIncomplete")
	s.Equal("prompt-code", resp.NextNodeID)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteRedirectionWithAnErrorIsNotForwardedToOnFailure() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetOnFailure("error-handler")
	returnRefused := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RETURN_REFUSED"}
	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status:      providers.ExecExternalRedirection,
			RedirectURL: "https://pin.example.com/entry",
			Error:       returnRefused,
		}, nil,
	).Once()
	execNode.SetExecutor(mockExec)

	resp, err := node.Execute(&providers.NodeContext{ExecutionID: "test-flow"})

	s.Nil(err)
	s.Require().NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status, "A redirection carrying an error pauses on this node")
	s.Equal(common.NodeResponseTypeRedirection, resp.Type)
	s.Equal("https://pin.example.com/entry", resp.RedirectURL)
	s.Equal(returnRefused, resp.Error)
	s.Empty(resp.NextNodeID)
	s.NotContains(resp.RuntimeData, "failureReasonJSON")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteExecutorErrorIsNotForwardedToOnFailure() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetOnFailure("error-handler")
	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(nil, assert.AnError).Once()
	execNode.SetExecutor(mockExec)

	resp, err := node.Execute(&providers.NodeContext{ExecutionID: "test-flow"})

	s.Nil(resp, "An executor error ends the flow rather than taking the failure route")
	s.Equal(&tidcommon.InternalServerError, err)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteIncompleteWithOnIncompleteAndFailureReason() {
	mockExec := NewExecutorInterfaceMock(s.T())

	inputs := []providers.Input{
		{Identifier: "username", Required: true},
		{Identifier: "password", Required: true},
	}

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnIncomplete("prompt-credentials")
	execNode.(*taskExecutionNode).inputs = inputs

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecUserInputRequired,
			Inputs: inputs,
			Error: &tidcommon.ServiceError{
				Error: tidcommon.I18nMessage{DefaultValue: "Invalid credentials provided"},
			},
			RuntimeData: map[string]string{"existing": "data"},
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "testuser",
			"password": "wrongpassword",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status, "Should forward to onIncomplete node")
	s.Equal("prompt-credentials", resp.NextNodeID)
	s.Equal("Invalid credentials provided", resp.Error.Error.DefaultValue)
	var svcErr822 tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr822))
	s.Equal("Invalid credentials provided", svcErr822.Error.DefaultValue,
		"Failure reason should be propagated to RuntimeData")
	s.Equal("data", resp.RuntimeData["existing"], "Existing runtime data should be preserved")

	// Verify user inputs consumed by the executor are cleared
	s.Empty(ctx.UserInputs["username"], "Username should be cleared from UserInputs")
	s.Empty(ctx.UserInputs["password"], "Password should be cleared from UserInputs")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteIncompleteWithOnIncompleteAndFailureReasonNilRuntimeData() {
	mockExec := NewExecutorInterfaceMock(s.T())

	inputs := []providers.Input{
		{Identifier: "username", Required: true},
	}

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnIncomplete("prompt-credentials")
	execNode.(*taskExecutionNode).inputs = inputs

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status:      providers.ExecUserInputRequired,
			Inputs:      inputs,
			Error:       &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "User not found"}},
			RuntimeData: nil, // nil RuntimeData
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "nonexistent",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("prompt-credentials", resp.NextNodeID)
	s.NotNil(resp.RuntimeData, "RuntimeData should be initialized when nil")
	var svcErr869 tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr869))
	s.Equal("User not found", svcErr869.Error.DefaultValue,
		"Failure reason should be stored even when RuntimeData was nil")
	s.Empty(ctx.UserInputs["username"], "Username should be cleared from UserInputs")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteIncompleteWithOnIncompleteNoFailureReason() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnIncomplete("prompt-credentials")
	execNode.(*taskExecutionNode).inputs = []providers.Input{
		{Identifier: "username", Required: true},
	}

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecUserInputRequired,
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
			// No FailureReason
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "testuser",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status)
	s.Equal("prompt-credentials", resp.NextNodeID)
	s.Nil(resp.Error, "No failure error should be set")
	// UserInputs should NOT be cleared when there's no failure reason
	s.Equal("testuser", ctx.UserInputs["username"],
		"UserInputs should not be cleared without failure reason")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteIncompleteWithErrorAndBothOnFailureAndOnIncomplete() {
	mockExec := NewExecutorInterfaceMock(s.T())

	inputs := []providers.Input{
		{Identifier: "username", Required: true},
	}

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	execNode.SetOnFailure("error-handler")
	execNode.SetOnIncomplete("prompt-credentials")
	execNode.(*taskExecutionNode).inputs = inputs

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecUserInputRequired,
			Inputs: inputs,
			Error: &tidcommon.ServiceError{
				Error: tidcommon.I18nMessage{DefaultValue: "Invalid credentials"},
			},
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "testuser",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusForward, resp.Status, "Should forward to onIncomplete, not onFailure")
	s.Equal("prompt-credentials", resp.NextNodeID, "Should go to onIncomplete node, not onFailure")
	s.Equal("Invalid credentials", resp.Error.Error.DefaultValue)
	var svcErr tidcommon.ServiceError
	s.NoError(json.Unmarshal([]byte(resp.RuntimeData["failureReasonJSON"]), &svcErr))
	s.Equal("Invalid credentials", svcErr.Error.DefaultValue)
	s.Empty(ctx.UserInputs["username"], "Username should be cleared from UserInputs")
}

func (s *TaskExecutionNodeTestSuite) TestExecuteUserInputRequiredWithNoInputsReturnsServerError() {
	mockExec := NewExecutorInterfaceMock(s.T())
	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecUserInputRequired,
			// No Inputs — broken executor implementation
		}, nil,
	).Once()

	execNode.SetExecutor(mockExec)

	ctx := &providers.NodeContext{ExecutionID: "test-flow"}
	resp, err := node.Execute(ctx)

	s.NotNil(err, "Should return a server error when executor returns VIEW with no inputs")
	s.Nil(resp)
}

func (s *TaskExecutionNodeTestSuite) TestGetExecutionPolicy_NoExecutorReturnsNil() {
	node := newTaskExecutionNode("task-1", make(map[string]interface{}), false, false)

	policy := node.GetExecutionPolicy()
	s.Nil(policy)
}

func (s *TaskExecutionNodeTestSuite) TestGetExecutionPolicy_DelegatedToExecutor() {
	node := newTaskExecutionNode("task-1", make(map[string]interface{}), false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExecutor := NewExecutorInterfaceMock(s.T())
	expectedPolicy := &providers.ExecutionPolicy{SkipChallengeValidation: true}

	mockExecutor.On("GetName").Return("test-executor")
	mockExecutor.On("GetExecutionPolicy", "verify").Return(expectedPolicy)

	execNode.SetMode("verify")
	execNode.SetExecutor(mockExecutor)

	policy := node.GetExecutionPolicy()
	s.NotNil(policy)
	s.True(policy.SkipChallengeValidation)
}

func (s *TaskExecutionNodeTestSuite) TestGetExecutionPolicy_ExecutorReturnsNil() {
	node := newTaskExecutionNode("task-1", make(map[string]interface{}), false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExecutor := NewExecutorInterfaceMock(s.T())

	mockExecutor.On("GetName").Return("test-executor")
	mockExecutor.On("GetExecutionPolicy", "process").Return(nil)

	execNode.SetMode("process")
	execNode.SetExecutor(mockExecutor)

	policy := node.GetExecutionPolicy()
	s.Nil(policy)
}

func (s *TaskExecutionNodeTestSuite) TestGetExecutionPolicy_DifferentModes() {
	testCases := []struct {
		mode     string
		expected *providers.ExecutionPolicy
	}{
		{
			mode:     "generate",
			expected: nil,
		},
		{
			mode:     "verify",
			expected: &providers.ExecutionPolicy{SkipChallengeValidation: true},
		},
		{
			mode:     "validate",
			expected: &providers.ExecutionPolicy{SkipChallengeValidation: false},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.mode, func() {
			node := newTaskExecutionNode("task-1", make(map[string]interface{}), false, false)
			execNode, _ := node.(ExecutorBackedNodeInterface)

			mockExecutor := NewExecutorInterfaceMock(s.T())
			mockExecutor.On("GetName").Return("test-executor")
			mockExecutor.On("GetExecutionPolicy", tc.mode).Return(tc.expected)

			execNode.SetMode(tc.mode)
			execNode.SetExecutor(mockExecutor)

			policy := node.GetExecutionPolicy()

			if tc.expected == nil {
				s.Nil(policy)
			} else {
				s.NotNil(policy)
				s.Equal(tc.expected.SkipChallengeValidation, policy.SkipChallengeValidation)
			}
		})
	}
}

func (s *TaskExecutionNodeTestSuite) TestGetExecutionPolicy_WithEmptyMode() {
	node := newTaskExecutionNode("task-1", make(map[string]interface{}), false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)

	mockExecutor := NewExecutorInterfaceMock(s.T())
	expectedPolicy := &providers.ExecutionPolicy{SkipChallengeValidation: false}

	mockExecutor.On("GetName").Return("test-executor")
	mockExecutor.On("GetExecutionPolicy", "").Return(expectedPolicy)

	execNode.SetExecutor(mockExecutor)
	// SetMode is not called, so mode will be empty string

	policy := node.GetExecutionPolicy()
	s.NotNil(policy)
	s.False(policy.SkipChallengeValidation)
}

// executeWithInputs runs a node with the given inputs and returns the user inputs the executor saw.
func (s *TaskExecutionNodeTestSuite) executeWithInputs(inputs []providers.Input,
	ctx *providers.NodeContext) map[string]string {
	var seen map[string]string
	mockExec := NewExecutorInterfaceMock(s.T())
	mockExec.On("GetName").Return("test-executor").Once()
	mockExec.On("Execute", mock.Anything).Run(func(_ mock.Arguments) {
		seen = maps.Clone(ctx.UserInputs)
	}).Return(&providers.ExecutorResponse{Status: providers.ExecComplete}, nil).Once()

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetInputs(inputs)
	execNode.SetExecutor(mockExec)

	_, err := node.Execute(ctx)
	s.Nil(err)
	return seen
}

func (s *TaskExecutionNodeTestSuite) TestExecuteResolvesInputValues() {
	plain := providers.Input{Identifier: "locale", Type: providers.InputTypeText}
	withDefault := providers.Input{Identifier: "locale", Type: providers.InputTypeText, DefaultValue: "en-US"}
	constant := providers.Input{
		Identifier: "locale", Type: providers.InputTypeText, DefaultValue: "en-US", Constant: true,
	}

	cases := []struct {
		name          string
		input         providers.Input
		userInputs    map[string]string
		runtimeData   map[string]string
		forwardedData map[string]interface{}
		want          map[string]string
	}{
		{
			name:       "input without a default is untouched",
			input:      plain,
			userInputs: map[string]string{},
			want:       map[string]string{},
		},
		{
			name:       "default fills a missing value",
			input:      withDefault,
			userInputs: map[string]string{},
			want:       map[string]string{"locale": "en-US"},
		},
		{
			name:       "default fills an empty value",
			input:      withDefault,
			userInputs: map[string]string{"locale": ""},
			want:       map[string]string{"locale": "en-US"},
		},
		{
			name:       "default is written into a nil user inputs map",
			input:      withDefault,
			userInputs: nil,
			want:       map[string]string{"locale": "en-US"},
		},
		{
			name:       "default keeps a submitted value",
			input:      withDefault,
			userInputs: map[string]string{"locale": "fr-FR"},
			want:       map[string]string{"locale": "fr-FR"},
		},
		{
			name:        "default keeps a runtime value",
			input:       withDefault,
			userInputs:  map[string]string{},
			runtimeData: map[string]string{"locale": "fr-FR"},
			want:        map[string]string{},
		},
		{
			name:          "default keeps a forwarded value",
			input:         withDefault,
			userInputs:    map[string]string{},
			forwardedData: map[string]interface{}{"locale": "fr-FR"},
			want:          map[string]string{},
		},
		{
			name:        "default keeps an external claim",
			input:       withDefault,
			userInputs:  map[string]string{},
			runtimeData: externalIdentityData(map[string]interface{}{"locale": "fr-FR"}),
			want:        map[string]string{},
		},
		{
			name:       "constant replaces a submitted value",
			input:      constant,
			userInputs: map[string]string{"locale": "fr-FR"},
			want:       map[string]string{"locale": "en-US"},
		},
		{
			name:       "constant is written when nothing exists",
			input:      constant,
			userInputs: map[string]string{},
			want:       map[string]string{"locale": "en-US"},
		},
		{
			name:        "constant is written over a runtime value",
			input:       constant,
			userInputs:  map[string]string{},
			runtimeData: map[string]string{"locale": "fr-FR"},
			want:        map[string]string{"locale": "en-US"},
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			ctx := &providers.NodeContext{
				ExecutionID:   "test-flow",
				UserInputs:    tc.userInputs,
				RuntimeData:   tc.runtimeData,
				ForwardedData: tc.forwardedData,
			}

			seen := s.executeWithInputs([]providers.Input{tc.input}, ctx)

			s.Equal(tc.want, seen)
		})
	}
}

func (s *TaskExecutionNodeTestSuite) TestExecuteDefaultsFillOnceWhileConstantsKeepReplacing() {
	input := func(value string, constant bool) []providers.Input {
		return []providers.Input{
			{Identifier: "locale", Type: providers.InputTypeText, DefaultValue: value, Constant: constant},
		}
	}
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}}

	steps := []struct {
		name   string
		inputs []providers.Input
		want   string
	}{
		{"a default fills a missing value", input("D-A", false), "D-A"},
		{"a later default does not replace it", input("D-B", false), "D-A"},
		{"a constant replaces it", input("C-A", true), "C-A"},
		{"a later constant replaces that one", input("C-B", true), "C-B"},
		{"a later default does not replace a constant", input("D-C", false), "C-B"},
	}
	for _, step := range steps {
		s.Equal(map[string]string{"locale": step.want}, s.executeWithInputs(step.inputs, ctx), step.name)
	}
}

func (s *TaskExecutionNodeTestSuite) TestExecuteConstantWithoutDefaultFailsWithServerError() {
	mockExec := NewExecutorInterfaceMock(s.T())
	mockExec.On("GetName").Return("test-executor").Once()

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetInputs([]providers.Input{{Identifier: "locale", Type: providers.InputTypeText, Constant: true}})
	execNode.SetExecutor(mockExec)

	resp, err := node.Execute(&providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}})

	s.Nil(resp)
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
	mockExec.AssertNotCalled(s.T(), "Execute", mock.Anything)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteWithoutNodeInputsLeavesUserInputs() {
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{"locale": "fr-FR"}}

	seen := s.executeWithInputs(nil, ctx)

	s.Equal(map[string]string{"locale": "fr-FR"}, seen)
}

func (s *TaskExecutionNodeTestSuite) TestExecuteConstantIsWrittenAgainOnReentryAfterFailure() {
	var seen []map[string]string
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{"locale": "fr-FR"}}

	mockExec := NewExecutorInterfaceMock(s.T())
	mockExec.On("GetName").Return("test-executor").Once()
	record := func(_ mock.Arguments) { seen = append(seen, maps.Clone(ctx.UserInputs)) }
	mockExec.On("Execute", mock.Anything).Run(record).Return(
		&providers.ExecutorResponse{
			Status: providers.ExecFailure,
			Error:  &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "failed"}},
		}, nil,
	).Once()
	mockExec.On("Execute", mock.Anything).Run(record).Return(
		&providers.ExecutorResponse{Status: providers.ExecComplete}, nil,
	).Once()

	node := newTaskExecutionNode("task-1", map[string]interface{}{}, false, false)
	execNode, _ := node.(ExecutorBackedNodeInterface)
	execNode.SetOnFailure("prompt-locale")
	execNode.SetInputs([]providers.Input{
		{Identifier: "locale", Type: providers.InputTypeText, DefaultValue: "en-US", Constant: true},
	})
	execNode.SetExecutor(mockExec)

	_, err := node.Execute(ctx)
	s.Nil(err)
	s.NotContains(ctx.UserInputs, "locale")

	ctx.UserInputs["locale"] = "de-DE"
	_, err = node.Execute(ctx)
	s.Nil(err)

	s.Require().Len(seen, 2)
	s.Equal("en-US", seen[0]["locale"])
	s.Equal("en-US", seen[1]["locale"])
}

func (s *TaskExecutionNodeTestSuite) TestRollback() {
	rollbackCtx := &providers.RollbackContext{Action: providers.RollbackAction{Action: "create", Ref: "ou-1"}}
	testCases := []struct {
		name     string
		executor func() providers.Executor
		wantErr  bool
	}{
		{
			name: "Executor undoes the change",
			executor: func() providers.Executor {
				exec := NewRollbackAwareExecutorMock(s.T())
				exec.On("Rollback", mock.Anything, rollbackCtx).Return(nil).Once()
				return exec
			},
		},
		{
			name: "Executor fails to undo the change",
			executor: func() providers.Executor {
				exec := NewRollbackAwareExecutorMock(s.T())
				exec.On("Rollback", mock.Anything, rollbackCtx).Return(errors.New("delete failed")).Once()
				return exec
			},
			wantErr: true,
		},
		{
			name:     "Executor cannot roll back",
			executor: func() providers.Executor { return NewExecutorInterfaceMock(s.T()) },
			wantErr:  true,
		},
		{
			name:     "No executor",
			executor: func() providers.Executor { return nil },
			wantErr:  true,
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			node := newTaskExecutionNode("ou_creation", nil, false, false).(*taskExecutionNode)
			node.SetExecutorName("OUExecutor")
			node.executor = tc.executor()

			err := node.Rollback(context.Background(), rollbackCtx)

			if tc.wantErr {
				s.Error(err)
			} else {
				s.NoError(err)
			}
		})
	}
}
