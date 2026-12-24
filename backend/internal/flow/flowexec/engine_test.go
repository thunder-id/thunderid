// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executor"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/executormock"
	"github.com/thunder-id/thunderid/tests/mocks/observability/observabilitymock"
)

type EngineTestSuite struct {
	suite.Suite
}

func TestEngineTestSuite(t *testing.T) {
	suite.Run(t, new(EngineTestSuite))
}

func newAuthenticatedAuthUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`))
	return authUser
}

func (s *EngineTestSuite) TestGetNodeInputs_ExecutorBackedNode() {
	t := s.T()
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	expectedInputs := []providers.Input{
		{Identifier: "username", Type: "string", Required: true},
		{Identifier: "password", Type: "string", Required: true},
	}
	mockNode.On("GetInputs").Return(expectedInputs)

	inputs := getNodeInputs(mockNode)

	s.NotNil(inputs)
	s.Len(inputs, 2)
	s.Equal("username", inputs[0].Identifier)
	s.Equal("password", inputs[1].Identifier)
}

func (s *EngineTestSuite) TestGetNodeInputs_PromptNode() {
	t := s.T()
	mockNode := coremock.NewPromptNodeInterfaceMock(t)
	prompts := []common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "email", Type: "string", Required: true},
			},
		},
		{
			Inputs: []providers.Input{
				{Identifier: "code", Type: "string", Required: true},
			},
		},
	}
	mockNode.On("GetPrompts").Return(prompts)

	inputs := getNodeInputs(mockNode)

	s.NotNil(inputs)
	s.Len(inputs, 2)
	s.Equal("email", inputs[0].Identifier)
	s.Equal("code", inputs[1].Identifier)
}

func (s *EngineTestSuite) TestGetNodeInputs_RegularNode() {
	mockNode := coremock.NewNodeInterfaceMock(s.T())

	inputs := getNodeInputs(mockNode)

	s.Nil(inputs)
}

func (s *EngineTestSuite) TestGetNodeInputs_NilNode() {
	inputs := getNodeInputs(nil)

	s.Nil(inputs)
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_AdditionalData() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		RuntimeData: make(map[string]string),
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
		AdditionalData: map[string]string{
			"passkeyChallenge":       `{"challenge": "abc123"}`,
			"passkeyCreationOptions": `{"rpId": "example.com"}`,
		},
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.NotNil(ctx.AdditionalData)
	s.Equal(`{"challenge": "abc123"}`, ctx.AdditionalData["passkeyChallenge"])
	s.Equal(`{"rpId": "example.com"}`, ctx.AdditionalData["passkeyCreationOptions"])
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_MergesAdditionalData() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		RuntimeData: make(map[string]string),
		AdditionalData: map[string]string{
			"existingKey": "existingValue",
		},
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
		AdditionalData: map[string]string{
			"newKey": "newValue",
		},
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.NotNil(ctx.AdditionalData)
	s.Equal("existingValue", ctx.AdditionalData["existingKey"])
	s.Equal("newValue", ctx.AdditionalData["newKey"])
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_ClearsActionOnComplete() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentAction: "someAction",
		RuntimeData:   make(map[string]string),
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.Empty(ctx.CurrentAction)
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_ClearsActionOnForward() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentAction: "someAction",
		RuntimeData:   make(map[string]string),
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusForward,
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.Empty(ctx.CurrentAction)
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_PreservesActionOnIncomplete() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentAction: "passkeyChallenge",
		RuntimeData:   make(map[string]string),
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusIncomplete,
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.Equal("passkeyChallenge", ctx.CurrentAction)
}

func (s *EngineTestSuite) TestTrackPresentedOptionalInputs_MergesOptionalInputIdentifiers() {
	fe := &flowEngine{}
	ctx := &EngineContext{
		RuntimeData: map[string]string{
			common.RuntimeKeyPresentedOptionalInputs: "nickname",
		},
	}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusIncomplete,
		Type:   common.NodeResponseTypeView,
		Inputs: []providers.Input{
			{Identifier: "given_name", Required: false},
			{Identifier: "username", Required: true},
		},
	}

	fe.trackPresentedOptionalInputs(ctx, nodeResp)

	presented := core.ParsePresentedOptionalInputIdentifiers(
		nodeResp.RuntimeData[common.RuntimeKeyPresentedOptionalInputs])
	s.Contains(presented, "nickname")
	s.Contains(presented, "given_name")
}

func (s *EngineTestSuite) TestTrackPresentedOptionalInputs_SkipsNonPromptResponses() {
	fe := &flowEngine{}
	ctx := &EngineContext{
		RuntimeData: map[string]string{
			common.RuntimeKeyPresentedOptionalInputs: "nickname",
		},
	}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusForward,
		Type:   common.NodeResponseTypeView,
		Inputs: []providers.Input{
			{Identifier: "given_name", Required: false},
		},
	}

	fe.trackPresentedOptionalInputs(ctx, nodeResp)

	s.Nil(nodeResp.RuntimeData)
}

func (s *EngineTestSuite) TestResolveStepForRedirection_WithAdditionalData() {
	fe := &flowEngine{}

	ctx := &EngineContext{
		AdditionalData: map[string]string{
			"passkeyChallenge": `{"challenge": "xyz789"}`,
			"sessionToken":     "abc123",
		},
	}

	nodeResp := &common.NodeResponse{
		RedirectURL: "https://example.com/auth",
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepForRedirection(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.Equal("https://example.com/auth", flowStep.Data.RedirectURL)
	s.NotNil(flowStep.Data.AdditionalData)
	s.Equal(`{"challenge": "xyz789"}`, flowStep.Data.AdditionalData["passkeyChallenge"])
	s.Equal("abc123", flowStep.Data.AdditionalData["sessionToken"])
}

func (s *EngineTestSuite) TestResolveStepForRedirection_NoAdditionalData() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		RedirectURL: "https://example.com/auth",
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepForRedirection(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.Equal("https://example.com/auth", flowStep.Data.RedirectURL)
	s.Nil(flowStep.Data.AdditionalData)
}

func (s *EngineTestSuite) TestResolveStepForRedirection_NilNodeResponse() {
	fe := &flowEngine{}
	ctx := &EngineContext{}
	flowStep := &FlowStep{}

	err := fe.resolveStepForRedirection(ctx, nil, flowStep)

	s.Error(err)
	s.Contains(err.Error(), "node response is nil")
}

func (s *EngineTestSuite) TestResolveStepForRedirection_EmptyRedirectURL() {
	fe := &flowEngine{}
	ctx := &EngineContext{}
	nodeResp := &common.NodeResponse{
		RedirectURL: "",
	}
	flowStep := &FlowStep{}

	err := fe.resolveStepForRedirection(ctx, nodeResp, flowStep)

	s.Error(err)
	s.Contains(err.Error(), "redirect URL not found")
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_WithAdditionalData() {
	fe := &flowEngine{}

	ctx := &EngineContext{
		AdditionalData: map[string]string{
			"passkeyCreationOptions": `{"rpId": "example.com"}`,
		},
	}

	nodeResp := &common.NodeResponse{
		Inputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.NotNil(flowStep.Data.AdditionalData)
	s.Equal(`{"rpId": "example.com"}`, flowStep.Data.AdditionalData["passkeyCreationOptions"])
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_WithActions() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		Actions: []common.Action{
			{Ref: "submit-action", NextNode: "next-node"},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.Len(flowStep.Data.Actions, 1)
	s.Equal("submit-action", flowStep.Data.Actions[0].Ref)
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_NilNodeResponse() {
	fe := &flowEngine{}
	ctx := &EngineContext{}
	flowStep := &FlowStep{}

	err := fe.resolveStepDetailsForPrompt(ctx, nil, flowStep)

	s.Error(err)
	s.Contains(err.Error(), "node response is nil")
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_NoInputsOrActions() {
	fe := &flowEngine{}
	ctx := &EngineContext{}
	nodeResp := &common.NodeResponse{}
	flowStep := &FlowStep{}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.Error(err)
	s.Contains(err.Error(), "no required data or actions found")
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_RuntimeData() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		RuntimeData: map[string]string{"existing": "value"},
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
		RuntimeData: map[string]string{
			"newKey": "newValue",
		},
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.Equal("value", ctx.RuntimeData["existing"])
	s.Equal("newValue", ctx.RuntimeData["newKey"])
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_RuntimeDataNilContext() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{} // No RuntimeData initialized

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
		RuntimeData: map[string]string{
			"userID": "user-123",
		},
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.NotNil(ctx.RuntimeData)
	s.Equal("user-123", ctx.RuntimeData["userID"])
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_Assertion() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		Status:    common.NodeStatusComplete,
		Assertion: "test-assertion-token",
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.Equal("test-assertion-token", ctx.Assertion)
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_SetsAuthUserWhenAuthenticated() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{}
	nodeResp := &common.NodeResponse{
		Status:   common.NodeStatusComplete,
		AuthUser: newAuthenticatedAuthUser(),
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.True(ctx.AuthUser.IsAuthenticated())
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_PreservesAuthUserWhenNotAuthenticated() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	existingAuthUser := newAuthenticatedAuthUser()
	ctx := &EngineContext{
		AuthUser: existingAuthUser,
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.True(ctx.AuthUser.IsAuthenticated())
	existingJSON, err := json.Marshal(&existingAuthUser)
	s.NoError(err)
	updatedJSON, err := json.Marshal(&ctx.AuthUser)
	s.NoError(err)
	s.JSONEq(string(existingJSON), string(updatedJSON))
}

func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_ReplacesAuthUserWhenAuthenticated() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		AuthUser: newAuthenticatedAuthUser(),
	}

	var newAuthUser providers.AuthUser
	err := newAuthUser.UnmarshalJSON([]byte(
		`{"default":{"entityReference":{"entityId":"user-456"},"attributes":{}}}`))
	s.NoError(err)

	nodeResp := &common.NodeResponse{
		Status:   common.NodeStatusComplete,
		AuthUser: newAuthUser,
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	s.True(ctx.AuthUser.IsAuthenticated())
	updatedJSON, err := json.Marshal(&ctx.AuthUser)
	s.NoError(err)
	expectedJSON, err := json.Marshal(&newAuthUser)
	s.NoError(err)
	s.JSONEq(string(expectedJSON), string(updatedJSON))
}

// An unlinked federated identity is what the linking executor matches on and what provisioning
// records the link for. Dropping it at the node boundary loses both, so it has to carry.
func (s *EngineTestSuite) TestUpdateContextWithNodeResponse_SetsPendingFederatedAuthUser() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	var pendingAuthUser providers.AuthUser
	err := pendingAuthUser.UnmarshalJSON([]byte(
		`{"default":{"entityReferenceToken":{"federatedIdpId":"idp-1","sub":"sub-1"},` +
			`"attributeToken":{"federatedIdpId":"idp-1","sub":"sub-1"}}}`))
	s.NoError(err)

	ctx := &EngineContext{}
	nodeResp := &common.NodeResponse{
		Status:   common.NodeStatusComplete,
		AuthUser: pendingAuthUser,
	}

	fe.updateContextWithNodeResponse(ctx, nodeResp)

	state, ok := ctx.AuthUser.StateFor("default")
	s.True(ok)
	s.Equal(map[string]interface{}{"federatedIdpId": "idp-1", "sub": "sub-1"}, state.EntityReferenceToken)
}

func (s *EngineTestSuite) TestResolveStepForRedirection_WithInputs() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		RedirectURL: "https://example.com/auth",
		Inputs: []providers.Input{
			{Identifier: "code", Type: "string", Required: true},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepForRedirection(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.Len(flowStep.Data.Inputs, 1)
	s.Equal("code", flowStep.Data.Inputs[0].Identifier)
	s.Equal(providers.FlowStatusIncomplete, flowStep.Status)
	s.Equal(common.StepTypeRedirection, flowStep.Type)
}

func (s *EngineTestSuite) TestResolveStepForRedirection_AppendsInputs() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		RedirectURL: "https://example.com/auth",
		Inputs: []providers.Input{
			{Identifier: "code", Type: "string", Required: true},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{
			Inputs: []providers.Input{
				{Identifier: "state", Type: "string", Required: true},
			},
		},
	}

	err := fe.resolveStepForRedirection(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.Len(flowStep.Data.Inputs, 2)
}

func (s *EngineTestSuite) TestReplayPromptInputs_RestoresInputsForPausedPrompt() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("prompt-attrs").Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:             context.Background(),
		CurrentNode:         mockCurrentNode,
		CurrentPromptNodeID: "prompt-attrs",
		CurrentPromptInputs: []providers.Input{{Identifier: "given_name", Required: true}},
	}

	fe.replayPromptInputs(ctx)

	replayed, ok := ctx.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	s.True(ok)
	s.Len(replayed, 1)
	s.Equal("given_name", replayed[0].Identifier)
}

func (s *EngineTestSuite) TestReplayPromptInputs_SkipsDifferentNode() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("some-other-node").Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:             context.Background(),
		CurrentNode:         mockCurrentNode,
		CurrentPromptNodeID: "prompt-attrs",
		CurrentPromptInputs: []providers.Input{{Identifier: "given_name", Required: true}},
	}

	fe.replayPromptInputs(ctx)

	s.Nil(ctx.ForwardedData)
}

func (s *EngineTestSuite) TestReplayPromptInputs_SkipsWhenActionSelected() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("prompt-attrs").Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:             context.Background(),
		CurrentNode:         mockCurrentNode,
		CurrentAction:       "action_google",
		CurrentPromptNodeID: "prompt-attrs",
		CurrentPromptInputs: []providers.Input{{Identifier: "username", Required: true}},
	}

	fe.replayPromptInputs(ctx)

	// Selecting an action advances the flow: the prompt must evaluate against that action's own
	// inputs, so an action declaring none must not be blocked by the previous rendering.
	s.Nil(ctx.ForwardedData)
}

func (s *EngineTestSuite) TestReplayPromptInputs_KeepsFreshForwardedInputs() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("prompt-attrs").Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	fresh := []providers.Input{{Identifier: "family_name", Required: true}}
	ctx := &EngineContext{
		Context:             context.Background(),
		CurrentNode:         mockCurrentNode,
		CurrentPromptNodeID: "prompt-attrs",
		CurrentPromptInputs: []providers.Input{{Identifier: "given_name", Required: true}},
		ForwardedData:       map[string]interface{}{common.ForwardedDataKeyInputs: fresh},
	}

	fe.replayPromptInputs(ctx)

	// An upstream executor ran in this traversal, so its inputs win over the recorded ones.
	replayed, ok := ctx.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	s.True(ok)
	s.Len(replayed, 1)
	s.Equal("family_name", replayed[0].Identifier)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_DropsCallerPausedPrompt() {
	t := s.T()
	mockCallNode := coremock.NewNodeInterfaceMock(t)
	mockCallNode.On("GetID").Return("call_mfa").Maybe()

	// The callee's first prompt reuses the caller's prompt ID: node IDs are graph-local, so
	// conventional names collide across flows.
	mockStartNode := coremock.NewNodeInterfaceMock(t)
	mockStartNode.On("GetID").Return("prompt_credentials").Maybe()

	mockCalleeGraph := coremock.NewGraphInterfaceMock(t)
	mockCalleeGraph.On("GetType").Return(providers.FlowTypeAuthentication).Maybe()
	mockCalleeGraph.On("GetStartNode").Return(mockStartNode, nil).Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:             context.Background(),
		CurrentNode:         mockCallNode,
		CurrentPromptNodeID: "prompt_credentials",
		CurrentPromptInputs: []providers.Input{{Identifier: "given_name", Required: true}},
	}

	_, svcErr := fe.switchContextToCallee(ctx, &common.NodeResponse{}, mockCalleeGraph,
		providers.FlowTypeAuthentication, 1, log.GetLogger())
	s.Nil(svcErr)

	s.Empty(ctx.CurrentPromptNodeID)
	s.Nil(ctx.CurrentPromptInputs)

	// The callee's colliding prompt must not inherit the caller's inputs.
	ctx.CurrentNode = mockStartNode
	fe.replayPromptInputs(ctx)
	s.Nil(ctx.ForwardedData)
}

func (s *EngineTestSuite) TestPopFrame_DropsCalleePausedPrompt() {
	t := s.T()
	mockCallerNode := coremock.NewNodeInterfaceMock(t)
	mockCallerNode.On("GetID").Return("prompt_credentials").Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		CurrentNode: mockCallerNode,
	}
	ctx.pushFrame("call_mfa")

	// The callee paused on a prompt whose ID collides with a node in the caller graph.
	ctx.CurrentPromptNodeID = "prompt_credentials"
	ctx.CurrentPromptInputs = []providers.Input{{Identifier: "given_name", Required: true}}

	s.NotNil(ctx.popFrame())

	s.Empty(ctx.CurrentPromptNodeID)
	s.Nil(ctx.CurrentPromptInputs)

	// Back in the caller, the callee's record must not replay into the colliding node.
	fe.replayPromptInputs(ctx)
	s.Nil(ctx.ForwardedData)
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_WithMeta() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		Inputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		Meta: map[string]interface{}{
			"title":       "Login",
			"description": "Enter your credentials",
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.NotNil(flowStep.Data.Meta)
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_WithError() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		Inputs: []providers.Input{
			{Identifier: "otp", Type: "string", Required: true},
		},
		Error: &tidcommon.ServiceError{
			Code: "FET-1008",
			Error: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.invalid_otp",
				DefaultValue: "Invalid OTP provided",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.invalid_otp_desc",
				DefaultValue: "The one-time password provided is invalid or has expired",
			},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.NotNil(flowStep.Error)
	s.Equal("FET-1008", flowStep.Error.Code)
	s.Equal("Invalid OTP provided", flowStep.Error.Error.DefaultValue)
	s.Equal(providers.FlowStatusIncomplete, flowStep.Status)
	s.Equal(common.StepTypeView, flowStep.Type)
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_AppendsInputs() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		Inputs: []providers.Input{
			{Identifier: "password", Type: "string", Required: true},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{
			Inputs: []providers.Input{
				{Identifier: "username", Type: "string", Required: true},
			},
		},
	}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.NoError(err)
	s.Len(flowStep.Data.Inputs, 2)
}

func (s *EngineTestSuite) TestResolveStepDetailsForPrompt_ExistingActions() {
	fe := &flowEngine{}

	ctx := &EngineContext{}

	nodeResp := &common.NodeResponse{
		Actions: []common.Action{
			{Ref: "submit-action"},
		},
	}

	flowStep := &FlowStep{
		Data: FlowData{
			Actions: []common.Action{
				{Ref: "existing-action"},
			},
		},
	}

	err := fe.resolveStepDetailsForPrompt(ctx, nodeResp, flowStep)

	s.NoError(err)
	// Actions are replaced, not appended
	s.Len(flowStep.Data.Actions, 1)
	s.Equal("submit-action", flowStep.Data.Actions[0].Ref)
}

func (s *EngineTestSuite) TestGetNodeInputs_PromptNodeEmptyInputs() {
	mockNode := coremock.NewPromptNodeInterfaceMock(s.T())
	prompts := []common.Prompt{
		{
			Inputs: []providers.Input{},
		},
	}
	mockNode.On("GetPrompts").Return(prompts)

	inputs := getNodeInputs(mockNode)

	s.Nil(inputs)
}

func (s *EngineTestSuite) TestClearSensitiveInputs_AuthFlowRemovesPassword() {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "username", Type: "TEXT_INPUT", Required: true},
		{Identifier: "password", Type: providers.InputTypePassword, Required: true},
	})
	mockNode.On("GetExecutor").Return(nil).Maybe()

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"username": "testuser",
			"password": "secret123",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	s.Equal("testuser", ctx.UserInputs["username"])
	_, exists := ctx.UserInputs["password"]
	s.False(exists)
}

func (s *EngineTestSuite) TestClearSensitiveInputs_AuthFlowRemovesOTP() {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "otp", Type: providers.InputTypeOTP, Required: true},
	})
	mockNode.On("GetExecutor").Return(nil).Maybe()

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"otp": "123456",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	_, exists := ctx.UserInputs["otp"]
	s.False(exists)
}

func (s *EngineTestSuite) TestClearSensitiveInputs_RegistrationFlowRetainsPassword() {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "password", Type: providers.InputTypePassword, Required: true},
	}).Maybe()

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"password": "secret123",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	s.Equal("secret123", ctx.UserInputs["password"])
}

func (s *EngineTestSuite) TestClearSensitiveInputs_NoNodeInputs() {
	mockNode := coremock.NewNodeInterfaceMock(s.T())

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"password": "secret123",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	// Password should remain since the node has no declared inputs
	s.Equal("secret123", ctx.UserInputs["password"])
}

func (s *EngineTestSuite) TestClearSensitiveInputs_NonSensitiveInputsRetained() {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "username", Type: "TEXT_INPUT", Required: true},
	})
	mockNode.On("GetExecutor").Return(nil).Maybe()

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"username": "testuser",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	s.Equal("testuser", ctx.UserInputs["username"])
}

func (s *EngineTestSuite) TestClearSensitiveInputs_NoNodeInputsUsesExecutorDefaults() {
	// Node has no configured inputs, but executor defaults have PASSWORD_INPUT.
	mockExecutor := coremock.NewExecutorInterfaceMock(s.T())
	mockExecutor.On("GetDefaultInputs").Return([]providers.Input{
		{Identifier: "username", Type: "string", Required: true},
		{Identifier: "password", Type: providers.InputTypePassword, Required: true},
	})

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetInputs").Return([]providers.Input{})
	mockNode.On("GetExecutor").Return(mockExecutor)

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"username": "testuser",
			"password": "secret123",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	s.Equal("testuser", ctx.UserInputs["username"])
	_, exists := ctx.UserInputs["password"]
	s.False(exists)
}

// inputsTestGraph returns a graph with the given interceptors per mode and none for the other modes.
func (s *EngineTestSuite) inputsTestGraph(
	interceptors map[providers.InterceptorMode][]core.InterceptorUnitInterface) *coremock.GraphInterfaceMock {
	graph := coremock.NewGraphInterfaceMock(s.T())
	for _, mode := range []providers.InterceptorMode{providers.InterceptorModePreRequest,
		providers.InterceptorModePreNode, providers.InterceptorModePostNode, providers.InterceptorModePostRequest} {
		units := interceptors[mode]
		if units == nil {
			units = []core.InterceptorUnitInterface{}
		}
		graph.On("GetInterceptors", mode).Return(units).Maybe()
	}
	return graph
}

// promptNodeAsking returns a prompt node with the given ID whose single prompt asks for the given inputs.
func (s *EngineTestSuite) promptNodeAsking(id string, inputs ...providers.Input) *coremock.PromptNodeInterfaceMock {
	node := coremock.NewPromptNodeInterfaceMock(s.T())
	node.On("GetID").Return(id).Maybe()
	node.On("GetType").Return(common.NodeTypePrompt).Maybe()
	node.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	node.On("GetPrompts").Return([]common.Prompt{{Inputs: inputs}}).Maybe()
	return node
}

// interceptorUnit returns an interceptor unit of the given scope that declares the given inputs.
func (s *EngineTestSuite) interceptorUnit(name string, scope providers.InterceptorScope, applyTo []string,
	inputs ...providers.Input) *coremock.InterceptorUnitInterfaceMock {
	ic := coremock.NewInterceptorInterfaceMock(s.T())
	ic.On("GetInputs").Return(inputs).Maybe()
	unit := coremock.NewInterceptorUnitInterfaceMock(s.T())
	unit.On("GetName").Return(name).Maybe()
	unit.On("GetScope").Return(scope).Maybe()
	unit.On("GetApplyTo").Return(applyTo).Maybe()
	unit.On("GetInterceptor").Return(ic).Maybe()
	return unit
}

// dropUnusedInputsAtPause drops the unused inputs the way the engine does when the flow pauses on flowStep.
func dropUnusedInputsAtPause(ctx *EngineContext, flowStep *FlowStep) {
	fe := &flowEngine{logger: log.GetLogger()}
	fe.dropUnusedInputs(ctx, fe.pausedStepInputs(ctx, flowStep))
}

// ran records the given nodes as executed in the current request, the way the engine records each node it runs.
func ran(ctx *EngineContext, nodes ...core.NodeInterface) {
	if ctx.executedNodes == nil {
		ctx.executedNodes = make(map[core.NodeInterface]struct{})
	}
	for _, node := range nodes {
		ctx.executedNodes[node] = struct{}{}
	}
}

// submitted returns the given identifiers as a set of submitted inputs.
func submitted(identifiers ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(identifiers))
	for _, identifier := range identifiers {
		set[identifier] = struct{}{}
	}
	return set
}

func (s *EngineTestSuite) TestDropUnusedInputs_KeepsInputsThePausedStepAsksFor() {
	ctx := &EngineContext{
		Context:  context.Background(),
		FlowType: providers.FlowTypeAuthentication,
		Graph:    s.inputsTestGraph(nil),
		CurrentNode: s.promptNodeAsking("prompt_password",
			providers.Input{Identifier: "password", Type: providers.InputTypePassword, Required: true}),
		UserInputs: map[string]string{
			"username": "alice", "password": "secret", "given_name": "Alice", "nickname": "al"},
		additionalInputs: submitted("password", "given_name", "nickname"),
	}
	flowStep := &FlowStep{Type: common.StepTypeView,
		Data: FlowData{Inputs: []providers.Input{{Identifier: "given_name", Type: "TEXT_INPUT"}}}}

	dropUnusedInputsAtPause(ctx, flowStep)

	s.Equal(map[string]string{"username": "alice", "password": "secret", "given_name": "Alice"}, ctx.UserInputs,
		"Inputs of earlier requests are kept")
}

func (s *EngineTestSuite) TestDropUnusedInputs_KeepsApplicableInterceptorInputs() {
	captcha := providers.Input{Identifier: "captcha_token", Type: "HIDDEN"}
	otherNodeInput := providers.Input{Identifier: "other_node_input", Type: "HIDDEN"}
	ctx := &EngineContext{
		Context:  context.Background(),
		FlowType: providers.FlowTypeRegistration,
		Graph: s.inputsTestGraph(map[providers.InterceptorMode][]core.InterceptorUnitInterface{
			providers.InterceptorModePreRequest: {s.interceptorUnit("request-check", "", nil, captcha)},
			providers.InterceptorModePreNode: {s.interceptorUnit("node-check", providers.InterceptorScopeSelected,
				[]string{"other_node"}, otherNodeInput)},
		}),
		CurrentNode:      s.promptNodeAsking("prompt_email", providers.Input{Identifier: "email", Type: "EMAIL_INPUT"}),
		UserInputs:       map[string]string{"captcha_token": "c", "other_node_input": "o", "email": "a@example.com"},
		additionalInputs: submitted("captcha_token", "other_node_input", "email"),
	}

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"captcha_token": "c", "email": "a@example.com"}, ctx.UserInputs)
}

func (s *EngineTestSuite) TestDropUnusedInputs_DropsInputsNoNodeUsed() {
	identifyNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	identifyNode.On("GetID").Return("identify_user").Maybe()
	identifyNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	identifyNode.On("GetInputs").Return([]providers.Input{{Identifier: "username", Type: "TEXT_INPUT"}})
	ctx := &EngineContext{
		Context:          context.Background(),
		FlowType:         providers.FlowTypeRecovery,
		Graph:            s.inputsTestGraph(nil),
		CurrentNode:      s.promptNodeAsking("verify", providers.Input{Identifier: "inviteToken", Type: "HIDDEN"}),
		UserInputs:       map[string]string{"username": "alice", "password": "secret", "given_name": "Alice"},
		additionalInputs: submitted("username", "password", "given_name"),
		consumedInputs:   map[string]struct{}{"given_name": {}},
	}
	ran(ctx, identifyNode)

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"username": "alice", "given_name": "Alice"}, ctx.UserInputs)
}

func (s *EngineTestSuite) TestDropUnusedInputs_PromptThatRanCountsOnlyConsumedInputs() {
	signInPrompt := s.promptNodeAsking("prompt_credentials",
		providers.Input{Identifier: "username", Type: "TEXT_INPUT"},
		providers.Input{Identifier: "password", Type: providers.InputTypePassword})
	ctx := &EngineContext{
		Context:          context.Background(),
		FlowType:         providers.FlowTypeAuthentication,
		Graph:            s.inputsTestGraph(nil),
		CurrentNode:      s.promptNodeAsking("prompt_otp", providers.Input{Identifier: "otp", Type: "OTP_INPUT"}),
		UserInputs:       map[string]string{"username": "alice", "password": "secret"},
		additionalInputs: submitted("username", "password"),
		consumedInputs:   map[string]struct{}{"username": {}},
	}
	ran(ctx, signInPrompt)

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"username": "alice"}, ctx.UserInputs)
}

// A node a condition skipped did not use its inputs, so they are dropped when the flow pauses.
func (s *EngineTestSuite) TestDropUnusedInputs_SkippedNodeDoesNotKeepItsInputs() {
	otpPrompt := s.promptNodeAsking("prompt_otp", providers.Input{Identifier: "otp", Type: "OTP_INPUT"})
	skippedNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	skippedNode.On("GetID").Return("collect_nickname").Maybe()
	skippedNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	skippedNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	skippedNode.On("GetInputs").Return([]providers.Input{{Identifier: "nickname", Type: "TEXT_INPUT"}}).Maybe()
	skippedNode.On("ShouldExecute", mock.Anything).Return(false)
	skippedNode.On("GetCondition").Return(&core.NodeCondition{OnSkip: "prompt_otp"})
	graph := s.inputsTestGraph(nil)
	graph.On("GetNode", "prompt_otp").Return(otpPrompt, true)
	graph.On("GetID").Return("flow-skip-inputs").Maybe()
	fe := &flowEngine{logger: log.GetLogger(), observabilitySvc: setupNodePackageMockObs(s.T())}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-skip-inputs",
		FlowType:         providers.FlowTypeAuthentication,
		Graph:            graph,
		CurrentNode:      skippedNode,
		UserInputs:       map[string]string{"nickname": "al"},
		additionalInputs: submitted("nickname"),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	nextNode, exit, svcErr := fe.executeNodePackage(ctx, skippedNode, &FlowStep{}, 0)
	s.Require().Nil(svcErr)
	s.Require().False(exit)
	s.Require().Equal(otpPrompt, nextNode)
	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Empty(ctx.UserInputs)
}

// A node of the calling flow that ran in the request before a CALL counts like any other.
func (s *EngineTestSuite) TestDropUnusedInputs_KeepsInputsOfACallingFlowNode() {
	callerNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	callerNode.On("GetID").Return("identify_user").Maybe()
	callerNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	callerNode.On("GetInputs").Return([]providers.Input{{Identifier: "username", Type: "TEXT_INPUT"}})
	ctx := &EngineContext{
		Context:          context.Background(),
		FlowType:         providers.FlowTypeRecovery,
		Graph:            s.inputsTestGraph(nil),
		CurrentNode:      s.promptNodeAsking("email_sent"),
		UserInputs:       map[string]string{"username": "alice", "password": "secret"},
		additionalInputs: submitted("username", "password"),
	}
	ran(ctx, callerNode)

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"username": "alice"}, ctx.UserInputs)
}

// Only the request that starts a flow can set the authorization params, so they are kept until the authorization
// step runs.
func (s *EngineTestSuite) TestDropUnusedInputs_KeepsAuthorizationParams() {
	ctx := &EngineContext{
		Context:  context.Background(),
		FlowType: providers.FlowTypeAuthentication,
		Graph:    s.inputsTestGraph(nil),
		CurrentNode: s.promptNodeAsking("prompt_credentials",
			providers.Input{Identifier: "username", Type: "TEXT_INPUT"}),
		UserInputs: map[string]string{common.RuntimeKeyRequestedPermissions: "read",
			common.RuntimeKeyResourceServerIdentifier: "docs", "nickname": "al"},
		additionalInputs: submitted(common.RuntimeKeyRequestedPermissions, common.RuntimeKeyResourceServerIdentifier,
			"nickname"),
	}

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{common.RuntimeKeyRequestedPermissions: "read",
		common.RuntimeKeyResourceServerIdentifier: "docs"}, ctx.UserInputs)
}

// A redirection step keeps only what its node declares, like any other pause.
func (s *EngineTestSuite) TestDropUnusedInputs_RedirectionKeepsOnlyDeclaredInputs() {
	redirectNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	redirectNode.On("GetID").Return("google_auth").Maybe()
	redirectNode.On("GetType").Return(common.NodeTypeTaskExecution)
	redirectNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	redirectNode.On("GetExecutor").Return(nil).Maybe()
	redirectNode.On("GetExecutorName").Return("").Maybe()
	redirectNode.On("GetInputs").Return([]providers.Input{{Identifier: "code", Type: "HIDDEN"}})
	ctx := &EngineContext{
		Context:          context.Background(),
		FlowType:         providers.FlowTypeRegistration,
		Graph:            s.inputsTestGraph(nil),
		CurrentNode:      redirectNode,
		UserInputs:       map[string]string{"code": "c", "password": "secret"},
		additionalInputs: submitted("code", "password"),
	}

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeRedirection})

	s.Equal(map[string]string{"code": "c"}, ctx.UserInputs)
}

func (s *EngineTestSuite) TestRecordRequestedInputs() {
	requested := map[string]struct{}{"password": {}, "given_name": {}}
	tests := []struct {
		name     string
		flowType providers.FlowType
		stepType common.FlowStepType
		expected map[string]struct{}
	}{
		{"recovery records the paused step's inputs", providers.FlowTypeRecovery, common.StepTypeView, requested},
		{"authentication records the paused step's inputs", providers.FlowTypeAuthentication,
			common.StepTypeView, requested},
		{"a redirection is not limited", providers.FlowTypeRegistration, common.StepTypeRedirection, nil},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := &EngineContext{FlowType: tt.flowType, requestedInputs: map[string]struct{}{"email": {}}}

			(&flowEngine{}).recordRequestedInputs(ctx, &FlowStep{Type: tt.stepType}, requested)

			s.Equal(tt.expected, ctx.requestedInputs)
		})
	}
}

// The node and POST_REQUEST interceptors of a calling flow run once the called flow returns, so their inputs are
// recorded too.
func (s *EngineTestSuite) TestRecordRequestedInputs_TakesCallingFlowInterceptorInputs() {
	captcha := providers.Input{Identifier: "captcha_token", Type: "HIDDEN"}
	exitToken := providers.Input{Identifier: "exit_token", Type: "HIDDEN"}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeRecovery,
		Graph:    s.inputsTestGraph(nil),
		frameStack: []*frame{{graph: s.inputsTestGraph(map[providers.InterceptorMode][]core.InterceptorUnitInterface{
			providers.InterceptorModePostNode: {s.interceptorUnit("captcha", providers.InterceptorScopeSelected,
				[]string{"credentials_auth"}, captcha)},
			providers.InterceptorModePostRequest: {s.interceptorUnit("request-exit", "", nil, exitToken)},
		})}},
	}

	(&flowEngine{}).recordRequestedInputs(ctx, &FlowStep{Type: common.StepTypeView},
		map[string]struct{}{"otp": {}})

	s.Equal(map[string]struct{}{"captcha_token": {}, "exit_token": {}, "otp": {}}, ctx.requestedInputs)
}

// A node interceptor can run on a node the next request reaches past the paused step, so its inputs are recorded.
func (s *EngineTestSuite) TestRecordRequestedInputs_TakesNodeInterceptorInputs() {
	captcha := providers.Input{Identifier: "captcha_token", Type: "HIDDEN"}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeAuthentication,
		Graph: s.inputsTestGraph(map[providers.InterceptorMode][]core.InterceptorUnitInterface{
			providers.InterceptorModePreNode: {s.interceptorUnit("captcha", providers.InterceptorScopeSelected,
				[]string{"credentials_auth"}, captcha)},
		}),
	}

	(&flowEngine{}).recordRequestedInputs(ctx, &FlowStep{Type: common.StepTypeView},
		map[string]struct{}{"password": {}})

	s.Equal(map[string]struct{}{"captcha_token": {}, "password": {}}, ctx.requestedInputs)
}

func (s *EngineTestSuite) TestOnlyRequestedInputs() {
	inputs := map[string]string{"otp": "123456", "email": "other@example.com",
		common.RuntimeKeyRequestedPermissions: "read", common.RuntimeKeyResourceServerIdentifier: "docs"}
	tests := []struct {
		name      string
		requested map[string]struct{}
		expected  map[string]string
	}{
		{"keeps the requested inputs", map[string]struct{}{"otp": {}}, map[string]string{"otp": "123456"}},
		{"a step asking nothing accepts nothing", map[string]struct{}{}, map[string]string{}},
		{"no record accepts all but the authorization params", nil,
			map[string]string{"otp": "123456", "email": "other@example.com"}},
		{"a recorded authorization param is still left out",
			map[string]struct{}{"otp": {}, common.RuntimeKeyRequestedPermissions: {}},
			map[string]string{"otp": "123456"}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := &EngineContext{FlowType: providers.FlowTypeAuthentication, requestedInputs: tt.requested}
			s.Equal(tt.expected, ctx.onlyRequestedInputs(inputs))
		})
	}
}

// An interceptor input of a node that ran counts only when the interceptor consumed it.
func (s *EngineTestSuite) TestDropUnusedInputs_NodeInterceptorInputCountsWhenConsumed() {
	signInPrompt := s.promptNodeAsking("prompt_credentials",
		providers.Input{Identifier: "username", Type: "TEXT_INPUT"},
		providers.Input{Identifier: "password", Type: providers.InputTypePassword})
	captcha := providers.Input{Identifier: "captcha_token", Type: "HIDDEN"}
	tests := []struct {
		name     string
		consumed map[string]struct{}
		expected map[string]string
	}{
		{"consumed", map[string]struct{}{"captcha_token": {}}, map[string]string{"captcha_token": "c"}},
		{"not consumed", nil, map[string]string{}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			ctx := &EngineContext{
				Context:  context.Background(),
				FlowType: providers.FlowTypeAuthentication,
				Graph: s.inputsTestGraph(map[providers.InterceptorMode][]core.InterceptorUnitInterface{
					providers.InterceptorModePreNode: {s.interceptorUnit("captcha", providers.InterceptorScopeSelected,
						[]string{"prompt_credentials"}, captcha)},
				}),
				CurrentNode: s.promptNodeAsking("prompt_otp",
					providers.Input{Identifier: "otp", Type: "OTP_INPUT"}),
				UserInputs:       map[string]string{"captcha_token": "c", "password": "secret"},
				additionalInputs: submitted("captcha_token", "password"),
				consumedInputs:   tt.consumed,
			}
			ran(ctx, signInPrompt)

			dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

			s.Equal(tt.expected, ctx.UserInputs)
		})
	}
}

func (s *EngineTestSuite) TestDropUnusedInputs_NothingSubmittedKeepsInputs() {
	ctx := &EngineContext{
		FlowType:   providers.FlowTypeRegistration,
		UserInputs: map[string]string{"email": "alice@example.com"},
	}

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"email": "alice@example.com"}, ctx.UserInputs)
}

func (s *EngineTestSuite) TestDropUnusedInputs_KeepsExecutorDefaultInputs() {
	mockExecutor := coremock.NewExecutorInterfaceMock(s.T())
	mockExecutor.On("GetDefaultInputs").Return([]providers.Input{{Identifier: "inviteToken", Type: "HIDDEN"}})
	verifyNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	verifyNode.On("GetID").Return("verify").Maybe()
	verifyNode.On("GetType").Return(common.NodeTypeTaskExecution)
	verifyNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	verifyNode.On("GetInputs").Return([]providers.Input{})
	verifyNode.On("GetExecutor").Return(mockExecutor)
	ctx := &EngineContext{
		Context:          context.Background(),
		FlowType:         providers.FlowTypeRegistration,
		Graph:            s.inputsTestGraph(nil),
		CurrentNode:      verifyNode,
		UserInputs:       map[string]string{"inviteToken": "t", "password": "secret"},
		additionalInputs: submitted("inviteToken", "password"),
	}

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"inviteToken": "t"}, ctx.UserInputs)
}

func (s *EngineTestSuite) TestDropUnusedInputs_NodeWithoutExecutorKeepsDeclaredInputs() {
	verifyNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	verifyNode.On("GetID").Return("verify").Maybe()
	verifyNode.On("GetType").Return(common.NodeTypeTaskExecution)
	verifyNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	verifyNode.On("GetExecutor").Return(nil)
	verifyNode.On("GetExecutorName").Return("")
	verifyNode.On("GetInputs").Return([]providers.Input{{Identifier: "inviteToken", Type: "HIDDEN"}})
	ctx := &EngineContext{
		Context:          context.Background(),
		FlowType:         providers.FlowTypeRecovery,
		Graph:            s.inputsTestGraph(nil),
		CurrentNode:      verifyNode,
		UserInputs:       map[string]string{"inviteToken": "t", "password": "secret"},
		additionalInputs: submitted("inviteToken", "password"),
	}

	dropUnusedInputsAtPause(ctx, &FlowStep{Type: common.StepTypeView})

	s.Equal(map[string]string{"inviteToken": "t"}, ctx.UserInputs)
}

func (s *EngineTestSuite) TestClearSensitiveInputs_UserOnboardingFlowRetainsPassword() {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "password", Type: providers.InputTypePassword, Required: true},
	}).Maybe()

	fe := &flowEngine{}
	ctx := &EngineContext{
		FlowType: providers.FlowTypeUserOnboarding,
		UserInputs: map[string]string{
			"password": "secret123",
		},
	}

	fe.clearSensitiveInputs(ctx, mockNode)

	s.Equal("secret123", ctx.UserInputs["password"])
}

// Tests for one-time-use cleanup

func (s *EngineTestSuite) TestClearNodePackageOneTimeUseInputs_ClearsSignaledNodeInput() {
	t := s.T()

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "challenge", Type: "TEXT_INPUT", OneTimeUse: true},
		{Identifier: "username", Type: "TEXT_INPUT"},
	})

	fe := &flowEngine{}
	ctx := &EngineContext{
		UserInputs:     map[string]string{"challenge": "abc123", "username": "testuser"},
		consumedInputs: map[string]struct{}{"challenge": {}},
	}

	fe.clearNodePackageOneTimeUseInputs(ctx, mockNode)

	_, challengeExists := ctx.UserInputs["challenge"]
	s.False(challengeExists, "signaled OneTimeUse node input should be removed")
	s.Equal("testuser", ctx.UserInputs["username"], "non-OneTimeUse input should be preserved")
}

func (s *EngineTestSuite) TestClearNodePackageOneTimeUseInputs_FallsBackToExecutorDefaults() {
	t := s.T()

	mockExecutor := coremock.NewExecutorInterfaceMock(t)
	mockExecutor.On("GetDefaultInputs").Return([]providers.Input{
		{Identifier: "challenge", Type: "TEXT_INPUT", OneTimeUse: true},
	})

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetInputs").Return([]providers.Input(nil))
	mockNode.On("GetExecutor").Return(mockExecutor)

	fe := &flowEngine{}
	ctx := &EngineContext{
		UserInputs:     map[string]string{"challenge": "abc123"},
		consumedInputs: map[string]struct{}{"challenge": {}},
	}

	fe.clearNodePackageOneTimeUseInputs(ctx, mockNode)

	_, exists := ctx.UserInputs["challenge"]
	s.False(exists)
}

func (s *EngineTestSuite) TestClearNodePackageOneTimeUseInputs_IgnoresNonOneTimeUseSignals() {
	t := s.T()

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "username", Type: "TEXT_INPUT"},
	})

	fe := &flowEngine{}
	ctx := &EngineContext{
		UserInputs:     map[string]string{"username": "testuser"},
		consumedInputs: map[string]struct{}{"username": {}},
	}

	fe.clearNodePackageOneTimeUseInputs(ctx, mockNode)

	s.Equal("testuser", ctx.UserInputs["username"],
		"identifier not declared as OneTimeUse should not be cleared even if signaled")
}

func (s *EngineTestSuite) TestClearNodePackageOneTimeUseInputs_NoPendingIsNoop() {
	t := s.T()

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)

	fe := &flowEngine{}
	ctx := &EngineContext{
		UserInputs: map[string]string{"challenge": "abc123"},
	}

	fe.clearNodePackageOneTimeUseInputs(ctx, mockNode)

	s.Equal("abc123", ctx.UserInputs["challenge"])
}

func (s *EngineTestSuite) TestClearNodePackageOneTimeUseInputs_ClearsInterceptorDeclaredInput() {
	t := s.T()

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetInputs").Return([]providers.Input{{Identifier: "username", Type: "TEXT_INPUT"}})
	mockNode.On("GetID").Return("node-1")
	mockNode.On("GetProperties").Return(map[string]interface{}(nil))

	interceptorMock := coremock.NewInterceptorInterfaceMock(t)
	interceptorMock.On("GetInputs").Return([]providers.Input{
		{Identifier: "challenge", Type: "TEXT_INPUT", OneTimeUse: true},
	})

	unit := newTestInterceptorUnitMock(t, "captcha", providers.InterceptorModePreNode,
		providers.InterceptorScopeAll, nil)
	unit.SetInterceptor(interceptorMock)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetInterceptors", providers.InterceptorModePreNode).
		Return([]core.InterceptorUnitInterface{unit})
	mockGraph.On("GetInterceptors", providers.InterceptorModePostNode).
		Return([]core.InterceptorUnitInterface{})

	fe := &flowEngine{}
	ctx := &EngineContext{
		Graph:          mockGraph,
		UserInputs:     map[string]string{"challenge": "abc123", "username": "testuser"},
		consumedInputs: map[string]struct{}{"challenge": {}},
	}

	fe.clearNodePackageOneTimeUseInputs(ctx, mockNode)

	_, challengeExists := ctx.UserInputs["challenge"]
	s.False(challengeExists,
		"OneTimeUse input declared by a scoped interceptor should be cleared when signaled")
	s.Equal("testuser", ctx.UserInputs["username"])
}

func (s *EngineTestSuite) TestClearRequestPackageOneTimeUseInputs_ClearsSignaledInput() {
	t := s.T()

	interceptorMock := coremock.NewInterceptorInterfaceMock(t)
	interceptorMock.On("GetInputs").Return([]providers.Input{
		{Identifier: "captchaToken", Type: "TEXT_INPUT", OneTimeUse: true},
	})

	unit := newTestInterceptorUnitMock(t, "captcha", providers.InterceptorModePreRequest,
		providers.InterceptorScopeAll, nil)
	unit.SetInterceptor(interceptorMock)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetInterceptors", providers.InterceptorModePreRequest).
		Return([]core.InterceptorUnitInterface{unit})
	mockGraph.On("GetInterceptors", providers.InterceptorModePostRequest).
		Return([]core.InterceptorUnitInterface{})

	fe := &flowEngine{}
	ctx := &EngineContext{
		Graph:          mockGraph,
		UserInputs:     map[string]string{"captchaToken": "abc123"},
		consumedInputs: map[string]struct{}{"captchaToken": {}},
	}

	fe.clearRequestPackageOneTimeUseInputs(ctx)

	_, exists := ctx.UserInputs["captchaToken"]
	s.False(exists)
}

func (s *EngineTestSuite) TestClearRequestPackageOneTimeUseInputs_KeepsUndeclaredInputs() {
	t := s.T()

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetInterceptors", providers.InterceptorModePreRequest).
		Return([]core.InterceptorUnitInterface{})
	mockGraph.On("GetInterceptors", providers.InterceptorModePostRequest).
		Return([]core.InterceptorUnitInterface{})

	fe := &flowEngine{}
	ctx := &EngineContext{
		Graph:          mockGraph,
		UserInputs:     map[string]string{"leftover": "value"},
		consumedInputs: map[string]struct{}{"leftover": {}},
	}

	fe.clearRequestPackageOneTimeUseInputs(ctx)

	s.Equal("value", ctx.UserInputs["leftover"],
		"unmatched identifiers should not be deleted from UserInputs")
}

func (s *EngineTestSuite) TestClearNodePackageOneTimeUseInputs_PreservesUnmatchedForRequestScope() {
	t := s.T()

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetInputs").Return([]providers.Input{
		{Identifier: "challenge", Type: "TEXT_INPUT", OneTimeUse: true},
	})
	mockNode.On("GetID").Return("node-1")
	mockNode.On("GetProperties").Return(map[string]interface{}(nil))

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetInterceptors", providers.InterceptorModePreNode).
		Return([]core.InterceptorUnitInterface{})
	mockGraph.On("GetInterceptors", providers.InterceptorModePostNode).
		Return([]core.InterceptorUnitInterface{})

	fe := &flowEngine{}
	ctx := &EngineContext{
		Graph:          mockGraph,
		UserInputs:     map[string]string{"challenge": "abc123", "captchaToken": "xyz"},
		consumedInputs: map[string]struct{}{"challenge": {}, "captchaToken": {}},
	}

	fe.clearNodePackageOneTimeUseInputs(ctx, mockNode)

	_, challengeExists := ctx.UserInputs["challenge"]
	s.False(challengeExists, "node-scope OneTimeUse identifier should be cleared")
	s.Equal("xyz", ctx.UserInputs["captchaToken"],
		"identifier not declared for this node is left for the request-scope cleanup")
}

// Tests for display-only prompt node handling

func (s *EngineTestSuite) TestIsDisplayOnlyPromptNode_WithDisplayOnlyPrompt() {
	t := s.T()
	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("IsDisplayOnly").Return(true)

	fe := &flowEngine{}
	result := fe.isDisplayOnlyPromptNode(mockPromptNode)

	s.True(result)
}

func (s *EngineTestSuite) TestIsDisplayOnlyPromptNode_WithRegularPrompt() {
	t := s.T()
	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("IsDisplayOnly").Return(false)

	fe := &flowEngine{}
	result := fe.isDisplayOnlyPromptNode(mockPromptNode)

	s.False(result)
}

func (s *EngineTestSuite) TestIsDisplayOnlyPromptNode_WithNonPromptNode() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{}
	result := fe.isDisplayOnlyPromptNode(mockNode)

	s.False(result)
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_ForwardToNextNode() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("GetNextNode").Return("next-node")

	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockNextNode.On("GetType").Return(common.NodeTypePrompt)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "next-node").Return(mockNextNode, true)
	mockGraph.On("HasSegments").Return(false)

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentNode:    mockPromptNode,
		Graph:          mockGraph,
		AdditionalData: map[string]string{"ctx_key": "ctx_value"},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	nodeResp := &common.NodeResponse{
		Status:         common.NodeStatusComplete,
		Meta:           map[string]interface{}{"components": []interface{}{}},
		AdditionalData: map[string]string{"msg_key": "msg_value"},
	}

	nextNode, complete, err := fe.handleDisplayOnlyPromptResponse(ctx, nodeResp, flowStep, nil)

	s.Nil(err)
	s.False(complete)
	s.Nil(nextNode)
	s.Equal(providers.FlowStatusIncomplete, flowStep.Status)
	s.Equal(common.StepTypeView, flowStep.Type)
	s.Equal(map[string]interface{}{"components": []interface{}{}}, flowStep.Data.Meta)
	s.Contains(flowStep.Data.AdditionalData, "ctx_key")
	s.Contains(flowStep.Data.AdditionalData, "msg_key")
	s.Equal(mockNextNode, ctx.CurrentNode)
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_ForwardToEndNode() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("GetNextNode").Return("end-node")

	mockEndNode := coremock.NewNodeInterfaceMock(t)
	mockEndNode.On("GetType").Return(common.NodeTypeEnd)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "end-node").Return(mockEndNode, true)

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentNode:    mockPromptNode,
		Graph:          mockGraph,
		AdditionalData: map[string]string{"key": "value"},
	}

	flowStep := &FlowStep{
		Data: FlowData{},
	}

	nodeResp := &common.NodeResponse{
		Status:         common.NodeStatusComplete,
		Meta:           map[string]interface{}{"meta_key": "meta_value"},
		AdditionalData: map[string]string{"response_key": "response_value"},
	}

	nextNode, complete, err := fe.handleDisplayOnlyPromptResponse(ctx, nodeResp, flowStep, nil)

	s.Nil(err)
	s.True(complete, "Should complete flow when forwarding to END node")
	s.Nil(nextNode)
	s.Equal(providers.FlowStatusComplete, flowStep.Status)
	// Context AdditionalData is copied to flowStep
	s.Contains(flowStep.Data.AdditionalData, "key")
	s.Equal("value", flowStep.Data.AdditionalData["key"])
	s.Equal(map[string]interface{}{"meta_key": "meta_value"}, flowStep.Data.Meta)
	// Node response AdditionalData is also merged
	s.Contains(flowStep.Data.AdditionalData, "response_key")
	s.Equal("response_value", flowStep.Data.AdditionalData["response_key"])
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_DeviceGrantPromptCompletesFlow() {
	t := s.T()
	prompt := coremock.NewPromptNodeInterfaceMock(t)
	prompt.On("GetNextNode").Return("end")
	end := coremock.NewNodeInterfaceMock(t)
	end.On("GetType").Return(common.NodeTypeEnd)
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetNode", "end").Return(end, true)
	ctx := &EngineContext{CurrentNode: prompt, Graph: graph, FlowType: providers.FlowTypeDeviceGrant}
	step := &FlowStep{Data: FlowData{}}
	meta := map[string]interface{}{"components": []interface{}{"failure message"}}

	next, continueExecution, err := (&flowEngine{}).handleDisplayOnlyPromptResponse(ctx,
		&common.NodeResponse{Status: common.NodeStatusComplete, Meta: meta}, step, log.GetLogger())

	s.Nil(err)
	s.Nil(next)
	s.True(continueExecution)
	s.Equal(providers.FlowStatusComplete, step.Status)
	s.Equal(meta, step.Data.Meta)
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_UnknownNextNode() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("GetNextNode").Return("unknown-node")

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "unknown-node").Return(nil, false)

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentNode: mockPromptNode,
		Graph:       mockGraph,
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}

	logger := log.GetLogger()
	nextNode, complete, err := fe.handleDisplayOnlyPromptResponse(ctx, nodeResp, nil, logger)

	s.NotNil(err)
	s.False(complete)
	s.Nil(nextNode)
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_MergesAdditionalData() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("GetNextNode").Return("end-node")

	mockEndNode := coremock.NewNodeInterfaceMock(t)
	mockEndNode.On("GetType").Return(common.NodeTypeEnd)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "end-node").Return(mockEndNode, true)

	fe := &flowEngine{
		observabilitySvc: mockObservability,
	}

	ctx := &EngineContext{
		CurrentNode:    mockPromptNode,
		Graph:          mockGraph,
		AdditionalData: map[string]string{"existing_key": "existing_value"},
	}

	flowStep := &FlowStep{
		Data: FlowData{
			AdditionalData: map[string]string{"flow_key": "flow_value"},
		},
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
		AdditionalData: map[string]string{
			"response_key": "response_value",
		},
	}

	nextNode, complete, err := fe.handleDisplayOnlyPromptResponse(ctx, nodeResp, flowStep, nil)

	s.Nil(err)
	s.True(complete)
	s.Nil(nextNode)
	// Verify merged data
	s.Equal(providers.FlowStatusComplete, flowStep.Status)
}

func (s *EngineTestSuite) TestIsSegmentRestartAllowed_NoSegments() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	fe := &flowEngine{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}
	ctx := &EngineContext{Graph: mockGraph, CurrentSegmentID: "seg-1"}

	s.False(fe.isSegmentRestartAllowed(ctx, fe.logger))
}

func (s *EngineTestSuite) TestIsSegmentRestartAllowed_EmptySegmentID() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(true)

	fe := &flowEngine{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}
	ctx := &EngineContext{Graph: mockGraph, CurrentSegmentID: ""}

	s.False(fe.isSegmentRestartAllowed(ctx, fe.logger))
}

func (s *EngineTestSuite) TestIsSegmentRestartAllowed_SegmentNotFound() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(true)
	mockGraph.On("GetSegmentByID", "seg-1").Return((*core.Segment)(nil))

	fe := &flowEngine{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}
	ctx := &EngineContext{Graph: mockGraph, CurrentSegmentID: "seg-1"}

	s.False(fe.isSegmentRestartAllowed(ctx, fe.logger))
}

func (s *EngineTestSuite) TestIsSegmentRestartAllowed_StartNodeNotFound() {
	t := s.T()
	seg := &core.Segment{ID: "seg-1", StartNodeID: "task-node"}

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(true)
	mockGraph.On("GetSegmentByID", "seg-1").Return(seg)
	mockGraph.On("GetNode", "task-node").Return(nil, false)

	fe := &flowEngine{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}
	ctx := &EngineContext{Graph: mockGraph, CurrentSegmentID: "seg-1"}

	s.False(fe.isSegmentRestartAllowed(ctx, fe.logger))
}

func (s *EngineTestSuite) TestIsSegmentRestartAllowed_NilPolicy() {
	t := s.T()
	seg := &core.Segment{ID: "seg-1", StartNodeID: "prompt-node"}

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetType").Return(common.NodeTypePrompt)
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil))

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(true)
	mockGraph.On("GetSegmentByID", "seg-1").Return(seg)
	mockGraph.On("GetNode", "prompt-node").Return(mockNode, true)

	fe := &flowEngine{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}
	ctx := &EngineContext{Graph: mockGraph, CurrentSegmentID: "seg-1"}

	s.False(fe.isSegmentRestartAllowed(ctx, fe.logger))
}

func (s *EngineTestSuite) TestIsSegmentRestartAllowed_PolicyAllowsRestartFlag() {
	tests := []struct {
		name          string
		allowRestart  bool
		expectAllowed bool
	}{
		{"policy disallows restart", false, false},
		{"policy allows restart", true, true},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			t := s.T()
			seg := &core.Segment{ID: "seg-1", StartNodeID: "task-node"}
			policy := &providers.ExecutionPolicy{SkipChallengeValidation: true, AllowSegmentRestart: tt.allowRestart}

			mockNode := coremock.NewNodeInterfaceMock(t)
			mockNode.On("GetType").Return(common.NodeTypePrompt)
			mockNode.On("GetExecutionPolicy").Return(policy)

			mockGraph := coremock.NewGraphInterfaceMock(t)
			mockGraph.On("HasSegments").Return(true)
			mockGraph.On("GetSegmentByID", "seg-1").Return(seg)
			mockGraph.On("GetNode", "task-node").Return(mockNode, true)

			fe := &flowEngine{
				logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
			}
			ctx := &EngineContext{Graph: mockGraph, CurrentSegmentID: "seg-1"}

			s.Equal(tt.expectAllowed, fe.isSegmentRestartAllowed(ctx, fe.logger))
		})
	}
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_ForwardToNextNode_SetsSegmentID() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("GetNextNode").Return("next-node")

	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockNextNode.On("GetType").Return(common.NodeTypePrompt)
	mockNextNode.On("GetID").Return("next-node")

	seg := &core.Segment{ID: "seg-1", StartNodeID: "next-node"}

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "next-node").Return(mockNextNode, true)
	mockGraph.On("HasSegments").Return(true)
	mockGraph.On("GetSegmentByStartNode", "next-node").Return(seg)

	fe := &flowEngine{observabilitySvc: mockObservability}
	ctx := &EngineContext{
		CurrentNode: mockPromptNode,
		Graph:       mockGraph,
	}

	_, complete, err := fe.handleDisplayOnlyPromptResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}, &FlowStep{Data: FlowData{}}, nil)

	s.Nil(err)
	s.False(complete)
	s.Equal("seg-1", ctx.CurrentSegmentID)
}

func (s *EngineTestSuite) TestHandleDisplayOnlyPromptResponse_ForwardToNextNode_SegmentNotFound_KeepsEmptyID() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	mockPromptNode := coremock.NewPromptNodeInterfaceMock(t)
	mockPromptNode.On("GetNextNode").Return("next-node")

	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockNextNode.On("GetType").Return(common.NodeTypePrompt)
	mockNextNode.On("GetID").Return("next-node")

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "next-node").Return(mockNextNode, true)
	mockGraph.On("HasSegments").Return(true)
	mockGraph.On("GetSegmentByStartNode", "next-node").Return((*core.Segment)(nil))

	fe := &flowEngine{observabilitySvc: mockObservability}
	ctx := &EngineContext{
		CurrentNode: mockPromptNode,
		Graph:       mockGraph,
	}

	_, complete, err := fe.handleDisplayOnlyPromptResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}, &FlowStep{Data: FlowData{}}, nil)

	s.Nil(err)
	s.False(complete)
	s.Equal("", ctx.CurrentSegmentID)
}

func (s *EngineTestSuite) TestPublishNodeExecutionCompletedEvent_NodeRespErrorPublished() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(true)

	var capturedEvent *providers.Event
	mockObservability.On("PublishEvent", mock.Anything, mock.AnythingOfType("*providers.Event")).
		Run(func(args mock.Arguments) {
			capturedEvent = args.Get(1).(*providers.Event)
		}).Return()

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("test-node")
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)

	ctx := &EngineContext{
		ExecutionID: "exec-123",
		FlowType:    providers.FlowTypeAuthentication,
		AppID:       "app-456",
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"test-node": {
				Step: 1,
				Executions: []providers.ExecutionAttempt{
					{Attempt: 1},
				},
			},
		},
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusIncomplete,
		Error: &tidcommon.ServiceError{
			Code: "FET-1008",
			Error: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.invalid_otp",
				DefaultValue: "Invalid OTP provided",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.invalid_otp_desc",
				DefaultValue: "The one-time password provided is invalid or has expired",
			},
		},
	}

	publishNodeExecutionCompletedEvent(ctx, mockNode, nodeResp, nil, 1000, 2000, mockObservability)

	s.NotNil(capturedEvent)
	s.Equal(string(event.EventTypeFlowNodeExecutionCompleted), capturedEvent.Type)
	s.Equal(providers.StatusSuccess, capturedEvent.Status)

	errorData, ok := capturedEvent.Data[event.DataKey.Error].(map[string]interface{})
	s.True(ok)
	s.Equal("FET-1008", errorData["code"])

	message, ok := errorData["message"].(map[string]string)
	s.True(ok)
	s.Equal("flows.executor.errors.invalid_otp", message["key"])
	s.Equal("Invalid OTP provided", message["defaultValue"])

	description, ok := errorData["description"].(map[string]string)
	s.True(ok)
	s.Equal("flows.executor.errors.invalid_otp_desc", description["key"])
	s.Equal("The one-time password provided is invalid or has expired", description["defaultValue"])
}

func (s *EngineTestSuite) TestPublishNodeExecutionCompletedEvent_NodeErrTakesPrecedenceOverNodeRespError() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(true)

	var capturedEvent *providers.Event
	mockObservability.On("PublishEvent", mock.Anything, mock.AnythingOfType("*providers.Event")).
		Run(func(args mock.Arguments) {
			capturedEvent = args.Get(1).(*providers.Event)
		}).Return()

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("test-node")
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)

	ctx := &EngineContext{
		ExecutionID: "exec-123",
		FlowType:    providers.FlowTypeAuthentication,
		AppID:       "app-456",
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"test-node": {
				Step:       1,
				Executions: []providers.ExecutionAttempt{{Attempt: 1}},
			},
		},
	}

	nodeErr := &tidcommon.ServiceError{
		Code: "SVC-50001",
		Error: tidcommon.I18nMessage{
			Key:          "service.errors.internal",
			DefaultValue: "Internal server error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "service.errors.internal_desc",
			DefaultValue: "An unexpected error occurred",
		},
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusFailure,
		Error: &tidcommon.ServiceError{
			Code: "FET-1008",
			Error: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.invalid_otp",
				DefaultValue: "Invalid OTP provided",
			},
		},
	}

	publishNodeExecutionCompletedEvent(ctx, mockNode, nodeResp, nodeErr, 1000, 2000, mockObservability)

	s.NotNil(capturedEvent)
	s.Equal(string(event.EventTypeFlowNodeExecutionFailed), capturedEvent.Type)
	s.Equal(providers.StatusFailure, capturedEvent.Status)

	errorData, ok := capturedEvent.Data[event.DataKey.Error].(map[string]interface{})
	s.True(ok)
	s.Equal("SVC-50001", errorData["code"], "nodeErr should take precedence over nodeResp.Error")
}

func (s *EngineTestSuite) TestPublishNodeExecutionCompletedEvent_NoErrorPublishedWhenBothNil() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(true)

	var capturedEvent *providers.Event
	mockObservability.On("PublishEvent", mock.Anything, mock.AnythingOfType("*providers.Event")).
		Run(func(args mock.Arguments) {
			capturedEvent = args.Get(1).(*providers.Event)
		}).Return()

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("test-node")
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)

	ctx := &EngineContext{
		ExecutionID: "exec-123",
		FlowType:    providers.FlowTypeAuthentication,
		AppID:       "app-456",
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"test-node": {
				Step:       1,
				Executions: []providers.ExecutionAttempt{{Attempt: 1}},
			},
		},
	}

	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}

	publishNodeExecutionCompletedEvent(ctx, mockNode, nodeResp, nil, 1000, 2000, mockObservability)

	s.NotNil(capturedEvent)
	s.Equal(string(event.EventTypeFlowNodeExecutionCompleted), capturedEvent.Type)
	s.Equal(providers.StatusSuccess, capturedEvent.Status)
	_, hasError := capturedEvent.Data[event.DataKey.Error]
	s.False(hasError)
}

func (s *EngineTestSuite) TestProcessNodeResponseErrorForEventPublish_ReturnsErrorDetails() {
	nodeResp := &common.NodeResponse{
		Error: &tidcommon.ServiceError{
			Code: "FET-1021",
			Error: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.auth_failed",
				DefaultValue: "Authentication failed",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key:          "flows.executor.errors.auth_failed_desc",
				DefaultValue: "The authentication attempt was unsuccessful",
			},
		},
	}

	result := processNodeResponseErrorForEventPublish(nodeResp)

	s.NotNil(result)
	s.Equal("FET-1021", result["code"])

	message, ok := result["message"].(map[string]string)
	s.True(ok)
	s.Equal("flows.executor.errors.auth_failed", message["key"])
	s.Equal("Authentication failed", message["defaultValue"])

	description, ok := result["description"].(map[string]string)
	s.True(ok)
	s.Equal("flows.executor.errors.auth_failed_desc", description["key"])
	s.Equal("The authentication attempt was unsuccessful", description["defaultValue"])
}

func (s *EngineTestSuite) TestProcessNodeResponseErrorForEventPublish_NilNodeResponse() {
	result := processNodeResponseErrorForEventPublish(nil)
	s.Nil(result)
}

func (s *EngineTestSuite) TestProcessNodeResponseErrorForEventPublish_NilError() {
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusComplete,
	}

	result := processNodeResponseErrorForEventPublish(nodeResp)
	s.Nil(result)
}

func (s *EngineTestSuite) TestProcessServiceErrorForEventPublish_ReturnsErrorDetails() {
	svcErr := &tidcommon.ServiceError{
		Code: "SVC-50001",
		Error: tidcommon.I18nMessage{
			Key:          "service.errors.internal",
			DefaultValue: "Internal server error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "service.errors.internal_desc",
			DefaultValue: "An unexpected error occurred",
		},
	}

	result := processServiceErrorForEventPublish(svcErr)

	s.NotNil(result)
	s.Equal("SVC-50001", result["code"])

	message, ok := result["message"].(map[string]string)
	s.True(ok)
	s.Equal("service.errors.internal", message["key"])
	s.Equal("Internal server error", message["defaultValue"])

	description, ok := result["description"].(map[string]string)
	s.True(ok)
	s.Equal("service.errors.internal_desc", description["key"])
	s.Equal("An unexpected error occurred", description["defaultValue"])
}

func (s *EngineTestSuite) TestProcessServiceErrorForEventPublish_NilError() {
	result := processServiceErrorForEventPublish(nil)
	s.Nil(result)
}

// --- newFlowEngine ---

func (s *EngineTestSuite) TestNewFlowEngine() {
	t := s.T()
	mockRegistry := executormock.NewExecutorRegistryInterfaceMock(t)
	mockInterceptorRunner := NewInterceptorRunnerInterfaceMock(t)
	mockObs := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockFlowProvider := NewFlowProviderMock(t)
	mockGraphBuilder := NewGraphBuilderInterfaceMock(t)

	engine := newFlowEngine(mockRegistry, mockInterceptorRunner, mockObs, mockFlowProvider, mockGraphBuilder, nil)
	s.NotNil(engine)
}

// --- setCurrentExecutionNode ---

func (s *EngineTestSuite) TestSetCurrentExecutionNode_NilGraph() {
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background()}
	err := fe.setCurrentExecutionNode(ctx, log.GetLogger())
	s.NotNil(err)
}

func (s *EngineTestSuite) TestSetCurrentExecutionNode_GetStartNodeError() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetStartNode").Return(nil, errors.New("no start node"))

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context: context.Background(),
		Graph:   mockGraph,
	}
	err := fe.setCurrentExecutionNode(ctx, log.GetLogger())
	s.NotNil(err)
}

func (s *EngineTestSuite) TestSetCurrentExecutionNode_ExistingNode() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:          context.Background(),
		Graph:            mockGraph,
		CurrentNode:      mockNode,
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}
	err := fe.setCurrentExecutionNode(ctx, log.GetLogger())
	s.Nil(err)
}

// --- getExecutorByName ---

func (s *EngineTestSuite) TestGetExecutorByName_Success() {
	t := s.T()
	mockRegistry := executormock.NewExecutorRegistryInterfaceMock(t)
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockRegistry.EXPECT().GetExecutor("myExecutor").Return(mockExec, nil)

	fe := &flowEngine{executorRegistry: mockRegistry, logger: log.GetLogger()}
	exec, err := fe.getExecutorByName("myExecutor")
	s.Nil(err)
	s.Equal(mockExec, exec)
}

func (s *EngineTestSuite) TestGetExecutorByName_Error() {
	t := s.T()
	mockRegistry := executormock.NewExecutorRegistryInterfaceMock(t)
	mockRegistry.EXPECT().GetExecutor("unknown").Return(nil, errors.New("not found"))

	fe := &flowEngine{executorRegistry: mockRegistry, logger: log.GetLogger()}
	exec, err := fe.getExecutorByName("unknown")
	s.Nil(exec)
	s.NotNil(err)
}

// --- resolveToNextNode ---

func (s *EngineTestSuite) TestResolveToNextNode_NilResponse() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockGraph}

	next, err := fe.resolveToNextNode(ctx, nil)
	s.Nil(err)
	s.Nil(next)
}

func (s *EngineTestSuite) TestResolveToNextNode_EmptyNextNodeID() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockGraph}

	next, err := fe.resolveToNextNode(ctx, &common.NodeResponse{NextNodeID: ""})
	s.Nil(err)
	s.Nil(next)
}

func (s *EngineTestSuite) TestResolveToNextNode_NodeNotFound() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "missing-node").Return(nil, false)
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockGraph}

	next, err := fe.resolveToNextNode(ctx, &common.NodeResponse{NextNodeID: "missing-node"})
	s.Nil(next)
	s.NotNil(err)
}

func (s *EngineTestSuite) TestResolveToNextNode_Success() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("next-node")
	mockGraph.On("GetNode", "next-node").Return(mockNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockGraph}

	next, err := fe.resolveToNextNode(ctx, &common.NodeResponse{NextNodeID: "next-node"})
	s.Nil(err)
	s.Equal(mockNode, next)
}

// --- handleCompletedResponse ---

func (s *EngineTestSuite) TestHandleCompletedResponse_NoNextNode() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", mock.Anything).Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context: context.Background(),
		Graph:   mockGraph,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusComplete,
		NextNodeID: "end-node",
	}
	next, err := fe.handleCompletedResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
}

func (s *EngineTestSuite) TestHandleCompletedResponse_WithNextNode() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("next-node")
	mockGraph.On("GetNode", "next-node").Return(mockNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context: context.Background(),
		Graph:   mockGraph,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusComplete,
		NextNodeID: "next-node",
	}
	next, err := fe.handleCompletedResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(err)
	s.Equal(mockNode, next)
}

// --- handleIncompleteResponse ---

func (s *EngineTestSuite) TestHandleIncompleteResponse_RedirectionType() {
	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	ctx := &EngineContext{Context: context.Background()}
	nodeResp := &common.NodeResponse{
		Status:      common.NodeStatusIncomplete,
		Type:        common.NodeResponseTypeRedirection,
		RedirectURL: "https://example.com/redirect",
	}
	err := fe.handleIncompleteResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(err)
	s.Equal(providers.FlowStatusIncomplete, flowStep.Status)
	s.Equal(common.StepTypeRedirection, flowStep.Type)
}

func (s *EngineTestSuite) TestHandleIncompleteResponse_UnsupportedType() {
	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	ctx := &EngineContext{Context: context.Background()}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusIncomplete,
		Type:   "UNSUPPORTED_TYPE",
	}
	err := fe.handleIncompleteResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.NotNil(err)
}

// --- handleForwardResponse ---

func (s *EngineTestSuite) TestHandleForwardResponse_Success() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("forward-node")
	mockGraph.On("GetNode", "forward-node").Return(mockNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context: context.Background(),
		Graph:   mockGraph,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusForward,
		NextNodeID: "forward-node",
	}
	next, err := fe.handleForwardResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(err)
	s.Equal(mockNode, next)
}

func (s *EngineTestSuite) TestHandleForwardResponse_NodeNotFound() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "missing").Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context: context.Background(),
		Graph:   mockGraph,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusForward,
		NextNodeID: "missing",
	}
	next, err := fe.handleForwardResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
}

// --- skipToNextNode ---

func (s *EngineTestSuite) TestSkipToNextNode_NoCondition() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetCondition").Return((*core.NodeCondition)(nil))

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background()}

	next, err := fe.skipToNextNode(ctx, mockNode, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
}

func (s *EngineTestSuite) TestSkipToNextNode_EmptyOnSkip() {
	t := s.T()
	cond := &core.NodeCondition{OnSkip: ""}
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetCondition").Return(cond)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background()}

	next, err := fe.skipToNextNode(ctx, mockNode, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
}

func (s *EngineTestSuite) TestSkipToNextNode_NodeNotFound() {
	t := s.T()
	cond := &core.NodeCondition{OnSkip: "skip-target"}
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetCondition").Return(cond)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("GetNode", "skip-target").Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockGraph}

	next, err := fe.skipToNextNode(ctx, mockNode, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
}

// --- processNodeResponse ---

func (s *EngineTestSuite) TestProcessNodeResponse_EmptyStatus() {
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background()}
	nodeResp := &common.NodeResponse{Status: ""}
	flowStep := &FlowStep{}
	_, _, err := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.NotNil(err)
}

func (s *EngineTestSuite) TestProcessNodeResponse_FailureStatus() {
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background()}
	svcErr := &tidcommon.ServiceError{Code: "err-1"}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusFailure,
		Error:  svcErr,
	}
	flowStep := &FlowStep{}
	next, continueExec, err := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(err)
	s.False(continueExec)
	s.Nil(next)
	s.Equal(providers.FlowStatusError, flowStep.Status)
	s.False(ctx.rolledBack)
}

// ouCreated is the change the OU executor reports for the OU it created.
var ouCreated = providers.RollbackAction{Action: "create", Ref: "ou-1"}

// ouCreatedEntry is the OU creation node's record of the OU it created.
var ouCreatedEntry = rollbackEntry{FlowID: "flow-1", NodeID: "ou_creation", Action: ouCreated}

// newRollbackNode returns a task execution node, with its executor set, that undoes the given change once.
func (s *EngineTestSuite) newRollbackNode(action providers.RollbackAction,
	rollbackErr error) *coremock.ExecutorBackedNodeInterfaceMock {
	n := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	n.On("GetType").Return(common.NodeTypeTaskExecution)
	n.On("GetExecutor").Return(coremock.NewExecutorInterfaceMock(s.T()))
	n.On("Rollback", mock.Anything, &providers.RollbackContext{Action: action}).Return(rollbackErr).Once()
	return n
}

func (s *EngineTestSuite) TestRecordRollback() {
	testCases := []struct {
		name     string
		actions  []providers.RollbackAction
		expected []rollbackEntry
	}{
		{
			name: "Node reports its changes in order",
			actions: []providers.RollbackAction{
				{Action: "create", Ref: "user-1"},
				{Action: "assign", Ref: "group-1", Data: map[string]string{"userId": "user-1"}},
			},
			expected: []rollbackEntry{
				{FlowID: "flow-1", NodeID: "provisioning", Action: providers.RollbackAction{Action: "create",
					Ref: "user-1"}},
				{FlowID: "flow-1", NodeID: "provisioning", Action: providers.RollbackAction{Action: "assign",
					Ref: "group-1", Data: map[string]string{"userId": "user-1"}}},
			},
		},
		{
			name: "Node reports nothing",
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			graph := coremock.NewGraphInterfaceMock(s.T())
			graph.On("GetID").Return("flow-1").Maybe()
			node := coremock.NewNodeInterfaceMock(s.T())
			node.On("GetID").Return("provisioning").Maybe()
			fe := &flowEngine{logger: log.GetLogger()}
			ctx := &EngineContext{Context: context.Background(), Graph: graph}

			fe.recordRollback(ctx, node, &common.NodeResponse{RollbackActions: tc.actions})

			s.Equal(tc.expected, ctx.rollbacks)
		})
	}
}

func (s *EngineTestSuite) TestProcessNodeResponse_FailureStatus_RollsBackNewestFirst() {
	t := s.T()
	var order []string
	record := func(args mock.Arguments) {
		order = append(order, args.Get(1).(*providers.RollbackContext).Action.Ref)
	}
	ref := func(r string) providers.RollbackAction { return providers.RollbackAction{Action: "create", Ref: r} }

	// The node whose executor is not set yet has the engine set it before undoing its change.
	ouExec := coremock.NewExecutorInterfaceMock(t)
	mockRegistry := executormock.NewExecutorRegistryInterfaceMock(t)
	mockRegistry.EXPECT().GetExecutor("OUExecutor").Return(ouExec, nil)
	first := coremock.NewExecutorBackedNodeInterfaceMock(t)
	first.On("GetType").Return(common.NodeTypeTaskExecution)
	first.On("GetExecutor").Return(nil)
	first.On("GetExecutorName").Return("OUExecutor")
	first.On("SetExecutor", ouExec).Once()
	first.On("Rollback", mock.Anything, &providers.RollbackContext{Action: ref("ref-4")}).Run(record).Return(nil).Once()
	second := coremock.NewNodeInterfaceMock(t)
	second.On("GetType").Return(common.NodeTypePrompt)
	second.On("Rollback", mock.Anything, &providers.RollbackContext{Action: ref("ref-2")}).Run(record).
		Return(errors.New("rollback failed")).Once()
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetID").Return("flow-1")
	graph.On("GetNode", "missing").Return(nil, false)
	graph.On("GetNode", "first").Return(first, true)
	graph.On("GetNode", "second").Return(second, true)

	// A node whose executor cannot be constructed is skipped.
	mockRegistry.EXPECT().GetExecutor("Unknown").Return(nil, errors.New("not registered"))
	noExec := coremock.NewExecutorBackedNodeInterfaceMock(t)
	noExec.On("GetType").Return(common.NodeTypeTaskExecution)
	noExec.On("GetExecutor").Return(nil)
	noExec.On("GetExecutorName").Return("Unknown")
	graph.On("GetNode", "no-exec").Return(noExec, true)

	// A node in another flow is found in that flow's graph, which is loaded once.
	sub := coremock.NewExecutorBackedNodeInterfaceMock(t)
	sub.On("GetType").Return(common.NodeTypeTaskExecution)
	sub.On("GetExecutor").Return(coremock.NewExecutorInterfaceMock(t))
	sub.On("Rollback", mock.Anything, &providers.RollbackContext{Action: ref("ref-3")}).Run(record).Return(nil).Once()
	sub.On("Rollback", mock.Anything, &providers.RollbackContext{Action: ref("ref-1")}).Run(record).Return(nil).Once()
	subFlow := &providers.CompleteFlowDefinition{ID: "flow-3"}
	subGraph := coremock.NewGraphInterfaceMock(t)
	subGraph.On("GetNode", "sub").Return(sub, true)
	flowProvider := NewFlowProviderMock(t)
	flowProvider.On("GetFlow", mock.Anything, "flow-2").Return(nil, &tidcommon.ServiceError{Code: "FLW-1"}).Once()
	flowProvider.On("GetFlow", mock.Anything, "flow-3").Return(subFlow, nil).Once()
	graphBuilder := NewGraphBuilderInterfaceMock(t)
	graphBuilder.On("GetGraph", mock.Anything, subFlow).Return(subGraph, nil).Once()

	// A flow whose graph cannot be built is skipped.
	brokenFlow := &providers.CompleteFlowDefinition{ID: "flow-4"}
	flowProvider.On("GetFlow", mock.Anything, "flow-4").Return(brokenFlow, nil).Once()
	graphBuilder.On("GetGraph", mock.Anything, brokenFlow).Return(nil, &tidcommon.ServiceError{Code: "FLW-2"}).Once()

	fe := &flowEngine{executorRegistry: mockRegistry, flowProvider: flowProvider, graphBuilder: graphBuilder,
		logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: graph, rollbacks: []rollbackEntry{
		{FlowID: "flow-1", NodeID: "missing", Action: ref("ref-0")},
		{FlowID: "flow-2", NodeID: "gone", Action: ref("ref-x")},
		{FlowID: "flow-4", NodeID: "broken", Action: ref("ref-y")},
		{FlowID: "flow-1", NodeID: "no-exec", Action: ref("ref-z")},
		{FlowID: "flow-3", NodeID: "sub", Action: ref("ref-1")},
		{FlowID: "flow-1", NodeID: "second", Action: ref("ref-2")},
		{FlowID: "flow-3", NodeID: "sub", Action: ref("ref-3")},
		{FlowID: "flow-1", NodeID: "first", Action: ref("ref-4")},
	}}
	nodeErr := &tidcommon.ServiceError{Code: "err-1"}
	flowStep := &FlowStep{}

	next, continueExec, svcErr := fe.processNodeResponse(ctx,
		&common.NodeResponse{Status: common.NodeStatusFailure, Error: nodeErr}, flowStep, log.GetLogger())

	s.Nil(svcErr)
	s.False(continueExec)
	s.Nil(next)
	s.Equal(providers.FlowStatusError, flowStep.Status)
	s.Equal(nodeErr, flowStep.Error)
	s.Equal([]string{"ref-4", "ref-3", "ref-2", "ref-1"}, order)
	s.Nil(ctx.rollbacks)
	s.True(ctx.rolledBack)
}

func (s *EngineTestSuite) TestProcessNodeResponse_ForwardStatus_KeepsRollbacks() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockGraph.On("GetNode", "retry-prompt").Return(mockNextNode, true)
	mockNextNode.On("GetID").Return("retry-prompt").Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	rollbacks := []rollbackEntry{ouCreatedEntry}
	ctx := &EngineContext{Context: context.Background(), Graph: mockGraph, rollbacks: rollbacks}

	_, _, svcErr := fe.processNodeResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusForward, NextNodeID: "retry-prompt",
		Error: &tidcommon.ServiceError{Code: "err-1"},
	}, &FlowStep{}, log.GetLogger())

	s.Nil(svcErr)
	s.Equal(rollbacks, ctx.rollbacks)
}

func (s *EngineTestSuite) TestProcessNodeResponse_CompleteStatus() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockNextNode.On("GetID").Return("next-node")
	mockGraph.On("GetNode", "next-node").Return(mockNextNode, true)

	// Use a NodeInterface mock — type assertion to PromptNodeInterface will fail (it's not one),
	// so isDisplayOnlyPromptNode returns false without calling GetType.
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		Graph:       mockGraph,
		CurrentNode: mockCurrentNode,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusComplete,
		NextNodeID: "next-node",
	}
	flowStep := &FlowStep{}
	next, continueExec, err := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(err)
	s.True(continueExec)
	s.Equal(mockNextNode, next)
}

func (s *EngineTestSuite) TestProcessNodeResponse_LiftsSessionHandleOntoStep() {
	type emission struct{ handle, expiresAt string }
	cases := []struct {
		name          string
		presented     string
		emitted       []emission
		wantReused    bool
		wantExpiresAt time.Time
	}{
		{"a minted handle", "", []emission{{"handle-1", ""}}, false, time.Time{}},
		{"a handle other than the presented one", "handle-0", []emission{{"handle-1", ""}}, false, time.Time{}},
		{"the presented handle", "handle-1", []emission{{"handle-1", ""}}, true, time.Time{}},
		{"a session minted earlier in the step and then joined", "",
			[]emission{{"handle-1", ""}, {"handle-1", ""}}, false, time.Time{}},
		{"the session's end", "", []emission{{"handle-1", "1700028800"}}, false, time.Unix(1700028800, 0)},
		{"an unreadable end", "", []emission{{"handle-1", "tomorrow"}}, false, time.Time{}},
		{"a later handle without an end", "",
			[]emission{{"handle-1", "1700028800"}, {"handle-1", ""}}, false, time.Time{}},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			t := s.T()
			mockGraph := coremock.NewGraphInterfaceMock(t)
			mockGraph.On("GetID").Return("sign-in-flow")
			mockNextNode := coremock.NewNodeInterfaceMock(t)
			mockNextNode.On("GetID").Return("next-node")
			mockGraph.On("GetNode", "next-node").Return(mockNextNode, true)
			fe := &flowEngine{logger: log.GetLogger()}
			ctx := &EngineContext{
				Context:     context.Background(),
				Graph:       mockGraph,
				CurrentNode: coremock.NewNodeInterfaceMock(t),
				SSOHandleIn: tc.presented,
			}
			flowStep := &FlowStep{}

			for _, e := range tc.emitted {
				engineData := map[string]string{common.RuntimeKeySSOSessionHandle: e.handle}
				if e.expiresAt != "" {
					engineData[common.RuntimeKeySSOSessionExpiresAt] = e.expiresAt
				}
				_, continueExec, err := fe.processNodeResponse(ctx, &common.NodeResponse{
					Status:     common.NodeStatusComplete,
					NextNodeID: "next-node",
					EngineData: engineData,
				}, flowStep, log.GetLogger())
				s.Require().Nil(err)
				s.Require().True(continueExec)
			}

			s.Equal("handle-1", flowStep.SSOHandleOut)
			s.Equal("sign-in-flow", flowStep.SSOFlowID)
			s.Equal(tc.wantReused, flowStep.SSOHandleReused)
			s.True(tc.wantExpiresAt.Equal(flowStep.SSOHandleExpiresAt), "got %v", flowStep.SSOHandleExpiresAt)
		})
	}
}

func (s *EngineTestSuite) TestProcessNodeResponse_IncompleteViewStatus() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		CurrentNode: mockCurrentNode,
	}
	nodeResp := &common.NodeResponse{
		Status:      common.NodeStatusIncomplete,
		Type:        common.NodeResponseTypeRedirection,
		RedirectURL: "https://example.com",
	}
	flowStep := &FlowStep{}
	next, continueExec, err := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(err)
	s.False(continueExec)
	s.Nil(next)
}

func (s *EngineTestSuite) TestProcessNodeResponse_UnsupportedStatus() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		CurrentNode: mockCurrentNode,
	}
	nodeResp := &common.NodeResponse{
		Status: "UNKNOWN_STATUS",
	}
	flowStep := &FlowStep{}
	_, _, err := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.NotNil(err)
}

// --- recordNodeExecution ---

func (s *EngineTestSuite) TestRecordNodeExecution_NewRecord() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1")
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)

	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusComplete}
	recordNodeExecution(ctx, mockNode, nodeResp, nil, 100, 200)

	record, exists := ctx.ExecutionHistory["node-1"]
	s.True(exists)
	s.NotNil(record)
	s.Equal(1, len(record.Executions))
}

func (s *EngineTestSuite) TestRecordNodeExecution_ExistingRecord() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1")

	existing := &providers.NodeExecutionRecord{
		NodeID:     "node-1",
		Executions: make([]providers.ExecutionAttempt, 0),
	}
	ctx := &EngineContext{
		Context: context.Background(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"node-1": existing,
		},
	}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusIncomplete}
	recordNodeExecution(ctx, mockNode, nodeResp, nil, 100, 200)

	s.Equal(1, len(existing.Executions))
}

// --- createExecutionRecord ---

func (s *EngineTestSuite) TestCreateExecutionRecord_BasicNode() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1")
	// Return a non-task-execution type so we skip executor-related code
	mockNode.On("GetType").Return(common.NodeTypePrompt)

	record := createExecutionRecord(mockNode, 1)
	s.Equal("node-1", record.NodeID)
	s.Equal(1, record.Step)
}

// --- createExecutionAttempt ---

func (s *EngineTestSuite) TestCreateExecutionAttempt_WithError() {
	nodeRecord := &providers.NodeExecutionRecord{Executions: make([]providers.ExecutionAttempt, 0)}
	svcErr := &tidcommon.ServiceError{Code: "err-1"}

	attempt := createExecutionAttempt(nodeRecord, nil, svcErr, 100, 200)
	s.Equal(providers.FlowStatusError, attempt.Status)
	s.Equal(1, attempt.Attempt)
}

func (s *EngineTestSuite) TestCreateExecutionAttempt_CompleteResponse() {
	nodeRecord := &providers.NodeExecutionRecord{Executions: make([]providers.ExecutionAttempt, 0)}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusComplete}

	attempt := createExecutionAttempt(nodeRecord, nodeResp, nil, 100, 200)
	s.Equal(providers.FlowStatusComplete, attempt.Status)
}

func (s *EngineTestSuite) TestCreateExecutionAttempt_IncompleteResponse() {
	nodeRecord := &providers.NodeExecutionRecord{Executions: make([]providers.ExecutionAttempt, 0)}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusIncomplete}

	attempt := createExecutionAttempt(nodeRecord, nodeResp, nil, 100, 200)
	s.Equal(providers.FlowStatusIncomplete, attempt.Status)
}

func (s *EngineTestSuite) TestCreateExecutionAttempt_FailureResponse() {
	nodeRecord := &providers.NodeExecutionRecord{Executions: make([]providers.ExecutionAttempt, 0)}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusFailure}

	attempt := createExecutionAttempt(nodeRecord, nodeResp, nil, 100, 200)
	s.Equal(providers.FlowStatusError, attempt.Status)
}

// --- setNodeExecutor ---

func (s *EngineTestSuite) TestSetNodeExecutor_NonTaskNode() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetType").Return(common.NodeTypePrompt)

	fe := &flowEngine{logger: log.GetLogger()}
	err := fe.setNodeExecutor(context.Background(), mockNode, log.GetLogger())
	s.Nil(err)
}

func (s *EngineTestSuite) TestSetNodeExecutor_NotExecutorBacked() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)

	fe := &flowEngine{logger: log.GetLogger()}
	err := fe.setNodeExecutor(context.Background(), mockNode, log.GetLogger())
	s.NotNil(err)
}

func (s *EngineTestSuite) TestSetNodeExecutor_ExecutorAlreadySet() {
	t := s.T()
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)
	mockNode.On("GetExecutor").Return(mockExec)

	fe := &flowEngine{logger: log.GetLogger()}
	err := fe.setNodeExecutor(context.Background(), mockNode, log.GetLogger())
	s.Nil(err)
}

func (s *EngineTestSuite) TestSetNodeExecutor_ExecutorNameEmpty() {
	t := s.T()
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)
	mockNode.On("GetExecutor").Return(nil)
	mockNode.On("GetExecutorName").Return("")

	fe := &flowEngine{logger: log.GetLogger()}
	err := fe.setNodeExecutor(context.Background(), mockNode, log.GetLogger())
	s.NotNil(err)
}

func (s *EngineTestSuite) TestSetNodeExecutor_RegistryError() {
	t := s.T()
	mockRegistry := executormock.NewExecutorRegistryInterfaceMock(t)
	mockRegistry.EXPECT().GetExecutor("myExec").Return(nil, errors.New("not found"))

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)
	mockNode.On("GetExecutor").Return(nil)
	mockNode.On("GetExecutorName").Return("myExec")

	fe := &flowEngine{executorRegistry: mockRegistry, logger: log.GetLogger()}
	err := fe.setNodeExecutor(context.Background(), mockNode, log.GetLogger())
	s.NotNil(err)
}

// --- handleIncompleteResponse (view type) ---

func (s *EngineTestSuite) TestHandleIncompleteResponse_ViewType() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		CurrentNode: mockCurrentNode,
	}
	flowStep := &FlowStep{}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusIncomplete,
		Type:   common.NodeResponseTypeView,
		Inputs: []providers.Input{{Identifier: "username", Required: true}},
	}
	mockCurrentNode.On("GetID").Return("prompt-node").Maybe()

	err := fe.handleIncompleteResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(err)
	s.Equal(providers.FlowStatusIncomplete, flowStep.Status)
	s.Equal("prompt-node", ctx.CurrentPromptNodeID)
	s.Len(ctx.CurrentPromptInputs, 1)
}

func (s *EngineTestSuite) TestHandleIncompleteResponse_RedirectionError() {
	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	ctx := &EngineContext{Context: context.Background()}
	// Empty RedirectURL will cause resolveStepForRedirection to return an error.
	nodeResp := &common.NodeResponse{
		Status:      common.NodeStatusIncomplete,
		Type:        common.NodeResponseTypeRedirection,
		RedirectURL: "",
	}
	err := fe.handleIncompleteResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.NotNil(err)
}

func (s *EngineTestSuite) TestHandleIncompleteResponse_ViewTypeError() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		CurrentNode: mockCurrentNode,
	}
	flowStep := &FlowStep{}
	// Empty Inputs and Actions will cause resolveStepDetailsForPrompt to return an error.
	nodeResp := &common.NodeResponse{
		Status:  common.NodeStatusIncomplete,
		Type:    common.NodeResponseTypeView,
		Inputs:  nil,
		Actions: nil,
	}
	err := fe.handleIncompleteResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.NotNil(err)
}

// --- createExecutionRecord with executor ---

func (s *EngineTestSuite) TestCreateExecutionRecord_TaskNodeWithExecutor() {
	t := s.T()
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return("PasswordExecutor")
	mockExec.On("GetType").Return(providers.ExecutorType("AUTHENTICATOR"))

	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-exec")
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution)
	mockNode.On("GetExecutor").Return(mockExec)
	mockNode.On("GetMode").Return("").Maybe()

	record := createExecutionRecord(mockNode, 2)
	s.Equal("node-exec", record.NodeID)
	s.Equal(2, record.Step)
	s.Equal("PasswordExecutor", record.ExecutorName)
}

// --- processNodeResponse (Forward status) ---

func (s *EngineTestSuite) TestProcessNodeResponse_ForwardStatus() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockNextNode.On("GetID").Return("forward-node")
	mockGraph.On("GetNode", "forward-node").Return(mockNextNode, true)

	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		Graph:       mockGraph,
		CurrentNode: mockCurrentNode,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusForward,
		NextNodeID: "forward-node",
	}
	flowStep := &FlowStep{}
	next, continueExec, err := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(err)
	s.True(continueExec)
	s.Equal(mockNextNode, next)
}

// --- setCurrentExecutionNode (with nil history) ---

func (s *EngineTestSuite) TestSetCurrentExecutionNode_InitializesHistory() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockGraph.On("GetStartNode").Return(mockNode, nil)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:          context.Background(),
		Graph:            mockGraph,
		ExecutionHistory: nil,
	}
	err := fe.setCurrentExecutionNode(ctx, log.GetLogger())
	s.Nil(err)
	s.NotNil(ctx.ExecutionHistory)
	s.Equal(mockNode, ctx.CurrentNode)
}

// --- handleForwardResponse with error in nodeResp ---

func (s *EngineTestSuite) TestHandleForwardResponse_WithErrorMsg() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockNextNode.On("GetID").Return("next")
	mockGraph.On("GetNode", "next").Return(mockNextNode, true)

	svcErr := &tidcommon.ServiceError{Code: "err-1"}
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context: context.Background(),
		Graph:   mockGraph,
	}
	nodeResp := &common.NodeResponse{
		Status:     common.NodeStatusForward,
		NextNodeID: "next",
		Error:      svcErr,
	}
	next, err := fe.handleForwardResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(err)
	s.Equal(mockNextNode, next)
}

// --- publishNodeExecutionCompletedEvent ---

func (s *EngineTestSuite) TestPublishNodeExecutionCompletedEvent_NilRecord() {
	t := s.T()
	mockObs := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObs.EXPECT().IsEnabled().Return(true)
	// No PublishEvent call expected because record is nil.

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-no-record")

	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-1",
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}
	// Calling with nil nodeResp and nil nodeErr, but no history entry for the node.
	publishNodeExecutionCompletedEvent(ctx, mockNode, nil, nil, 1000, 1100, mockObs)
}

func (s *EngineTestSuite) TestPublishNodeExecutionCompletedEvent_DefaultStatus() {
	t := s.T()
	mockObs := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObs.EXPECT().IsEnabled().Return(true)
	mockObs.EXPECT().PublishEvent(mock.Anything, mock.Anything).Maybe()

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-default")
	mockNode.On("GetType").Return(common.NodeTypePrompt)

	ctx := &EngineContext{
		Context:     context.Background(),
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"node-default": {NodeID: "node-default", Step: 1, Executions: []providers.ExecutionAttempt{{Attempt: 1}}},
		},
	}
	// Use an unrecognized NodeStatus to hit the default branch.
	nodeResp := &common.NodeResponse{Status: common.NodeStatus("UNKNOWN_STATUS")}
	publishNodeExecutionCompletedEvent(ctx, mockNode, nodeResp, nil, 1000, 1100, mockObs)
}

// --- Execute (flowEngine) ---

// executeNodePackage coverage

// setupNodePackageMockObs returns an observability mock that reports disabled so publish
// helpers short-circuit; the engine still calls IsEnabled.
func setupNodePackageMockObs(t *testing.T) *observabilitymock.ObservabilityServiceInterfaceMock {
	m := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	m.EXPECT().IsEnabled().Return(false).Maybe()
	return m
}

func (s *EngineTestSuite) TestExecuteNodePackage_SkipsNodeWhenShouldExecuteFalse() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("n1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeStart).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(false)
	mockNode.On("GetCondition").Return(&core.NodeCondition{OnSkip: ""}).Maybe()

	fe := &flowEngine{
		logger:           log.GetLogger(),
		observabilitySvc: setupNodePackageMockObs(t),
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-skip",
		CurrentNode:      mockNode,
		UserInputs:       map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	nextNode, exit, err := fe.executeNodePackage(ctx, mockNode, &FlowStep{}, 0)

	s.Nil(nextNode)
	s.False(exit)
	s.NotNil(err, "missing OnSkip target should surface an internal server error")
}

// executeNodePackageCapturingContext runs one node and returns the context the engine handed it.
func (s *EngineTestSuite) executeNodePackageCapturingContext(flowType providers.FlowType,
	app providers.Application, requiredSubjectID string, mutate ...func(*EngineContext)) context.Context {
	t := s.T()
	var captured context.Context
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("n1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeStart).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		captured = args.Get(0).(*providers.NodeContext).Context
	}).Return(&common.NodeResponse{Status: common.NodeStatusComplete}, nil)

	fe := &flowEngine{
		logger:           log.GetLogger(),
		observabilitySvc: setupNodePackageMockObs(t),
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-constraints",
		FlowType:         flowType,
		Application:      app,
		CurrentNode:      mockNode,
		UserInputs:       map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}
	ctx.RequiredSubjectID = requiredSubjectID
	for _, apply := range mutate {
		apply(ctx)
	}

	_, _, err := fe.executeNodePackage(ctx, mockNode, &FlowStep{}, 0)
	s.Nil(err)
	s.Require().NotNil(captured)
	return captured
}

func (s *EngineTestSuite) TestExecuteNodePackage_CarriesSubjectTypeConstraintsOnAuthenticationFlow() {
	app := providers.Application{}
	app.AllowedUserTypes = []string{"customer"}
	app.AllowedAgentTypes = []string{"default"}

	nodeCtx := s.executeNodePackageCapturingContext(providers.FlowTypeAuthentication, app, "")

	constraints, ok := authnprovidercm.SubjectTypeConstraintsFrom(nodeCtx)
	s.True(ok)
	s.Equal([]string{"customer"}, constraints.AllowedUserTypes)
	s.Equal([]string{"default"}, constraints.AllowedAgentTypes)
	s.Empty(constraints.RequiredSubjectID)
}

// A personal agent's owner, resolved when the context loads, reaches the authn providers as the only
// subject they accept.
func (s *EngineTestSuite) TestExecuteNodePackage_CarriesRequiredSubjectOnAuthenticationFlow() {
	nodeCtx := s.executeNodePackageCapturingContext(providers.FlowTypeAuthentication,
		providers.Application{}, "owner-1")

	constraints, ok := authnprovidercm.SubjectTypeConstraintsFrom(nodeCtx)
	s.True(ok)
	s.Equal("owner-1", constraints.RequiredSubjectID)
}

// The user a CIBA request names reaches the authn providers as a subject they accept, next to the required one.
func (s *EngineTestSuite) TestExecuteNodePackage_CarriesTheRequestedSubjectOnAuthenticationFlow() {
	nodeCtx := s.executeNodePackageCapturingContext(providers.FlowTypeAuthentication, providers.Application{},
		"owner-1", func(ctx *EngineContext) {
			ctx.RuntimeData = map[string]string{common.RuntimeKeyRequestedSubjectID: "user-1"}
		})

	constraints, ok := authnprovidercm.SubjectTypeConstraintsFrom(nodeCtx)
	s.True(ok)
	s.Equal("owner-1", constraints.RequiredSubjectID)
	s.Equal("user-1", constraints.RequestedSubjectID)
}

// A CIBA flow identifies the user a request names, so the application's subject types bind it as they bind a
// sign-in.
func (s *EngineTestSuite) TestExecuteNodePackage_CarriesSubjectTypeConstraintsOnCIBAFlow() {
	app := providers.Application{}
	app.AllowedUserTypes = []string{"customer"}

	nodeCtx := s.executeNodePackageCapturingContext(providers.FlowTypeCIBA, app, "")

	constraints, ok := authnprovidercm.SubjectTypeConstraintsFrom(nodeCtx)
	s.True(ok)
	s.Equal([]string{"customer"}, constraints.AllowedUserTypes)
}

func (s *EngineTestSuite) TestExecuteNodePackage_OmitsSubjectTypeConstraintsOnOtherFlowTypes() {
	app := providers.Application{}
	app.AllowedAgentTypes = []string{"default"}

	nodeCtx := s.executeNodePackageCapturingContext(providers.FlowTypeRegistration, app, "")

	_, ok := authnprovidercm.SubjectTypeConstraintsFrom(nodeCtx)
	s.False(ok)
}

// A recovery flow and an administrator-initiated flow, whose user recovers access through it, are marked so
// their proofs are checked at the recovery plane.
func (s *EngineTestSuite) TestExecuteNodePackage_MarksRecoveryFlow() {
	for _, flowType := range []providers.FlowType{providers.FlowTypeRecovery, providers.FlowTypeAdminInitiated} {
		nodeCtx := s.executeNodePackageCapturingContext(flowType, providers.Application{}, "")

		s.True(authnprovidercm.IsRecoveryProof(nodeCtx), string(flowType))
	}
}

func (s *EngineTestSuite) TestExecuteNodePackage_DoesNotMarkOtherFlowsAsRecovery() {
	for _, flowType := range []providers.FlowType{providers.FlowTypeAuthentication,
		providers.FlowTypeAdministration, providers.FlowTypeSelf} {
		nodeCtx := s.executeNodePackageCapturingContext(flowType, providers.Application{}, "")

		s.False(authnprovidercm.IsRecoveryProof(nodeCtx), string(flowType))
	}
}

// A recovery flow a self flow calls checks the signed-in user as in sign-in, so it is not marked.
func (s *EngineTestSuite) TestExecuteNodePackage_DoesNotMarkARecoveryFlowASelfFlowCalls() {
	nodeCtx := s.executeNodePackageCapturingContext(providers.FlowTypeRecovery, providers.Application{}, "",
		func(ctx *EngineContext) { ctx.frameStack = []*frame{{flowType: providers.FlowTypeSelf}} })

	s.False(authnprovidercm.IsRecoveryProof(nodeCtx))
}

func (s *EngineTestSuite) TestExecuteNodePackage_CompletesAndReturnsNilNextNode() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("n1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeStart).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("Execute", mock.Anything).Return(&common.NodeResponse{
		Status: common.NodeStatusComplete,
	}, nil)

	fe := &flowEngine{
		logger:           log.GetLogger(),
		observabilitySvc: setupNodePackageMockObs(t),
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-happy",
		CurrentNode:      mockNode,
		UserInputs:       map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	nextNode, exit, err := fe.executeNodePackage(ctx, mockNode, &FlowStep{}, 0)

	s.Nil(err)
	s.False(exit)
	s.Nil(nextNode, "empty NextNodeID resolves to nil")
}

func (s *EngineTestSuite) TestExecuteNodePackage_NodeExecuteErrorPropagates() {
	t := s.T()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("n1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeStart).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	execErr := &tidcommon.ServiceError{Code: "boom"}
	mockNode.On("Execute", mock.Anything).Return((*common.NodeResponse)(nil), execErr)

	fe := &flowEngine{
		logger:           log.GetLogger(),
		observabilitySvc: setupNodePackageMockObs(t),
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-err",
		CurrentNode:      mockNode,
		UserInputs:       map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	nextNode, exit, err := fe.executeNodePackage(ctx, mockNode, &FlowStep{}, 0)

	s.Nil(nextNode)
	s.False(exit)
	s.Same(execErr, err)
}

func (s *EngineTestSuite) TestExecuteNodePackage_IncompleteExitClearsNodeScopeBeforeRequestScope() {
	t := s.T()

	// Interceptor declares "captcha" as OneTimeUse and the node signals it consumed on Execute.
	interceptorMock := coremock.NewInterceptorInterfaceMock(t)
	interceptorMock.On("GetInputs").Return([]providers.Input{
		{Identifier: "captcha", Type: "TEXT_INPUT", OneTimeUse: true},
	}).Maybe()

	unit := newTestInterceptorUnitMock(t, "captcha-intr", providers.InterceptorModePreNode,
		providers.InterceptorScopeAll, nil)
	unit.SetInterceptor(interceptorMock)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false).Maybe()
	mockGraph.On("GetID").Return("flow-incomplete").Maybe()
	mockGraph.On("GetInterceptors", providers.InterceptorModePreNode).
		Return([]core.InterceptorUnitInterface{unit}).Maybe()
	mockGraph.On("GetInterceptors", providers.InterceptorModePostNode).
		Return([]core.InterceptorUnitInterface{}).Maybe()
	mockGraph.On("GetInterceptors", providers.InterceptorModePreRequest).
		Return([]core.InterceptorUnitInterface{}).Maybe()
	mockGraph.On("GetInterceptors", providers.InterceptorModePostRequest).
		Return([]core.InterceptorUnitInterface{}).Maybe()

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("n1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeStart).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	mockNode.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		nodeCtx := args.Get(0).(*providers.NodeContext)
		nodeCtx.AppendConsumedInputs([]string{"captcha"})
	}).Return(&common.NodeResponse{
		Status: common.NodeStatusIncomplete,
		Type:   common.NodeResponseTypeView,
		Inputs: []providers.Input{{Identifier: "email", Required: true}},
	}, nil)

	mockRunner := NewInterceptorRunnerInterfaceMock(t)
	mockRunner.On("runInterceptors", mock.Anything, mock.Anything).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	fe := &flowEngine{
		logger:            log.GetLogger(),
		observabilitySvc:  setupNodePackageMockObs(t),
		interceptorRunner: mockRunner,
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-incomplete",
		Graph:            mockGraph,
		CurrentNode:      mockNode,
		UserInputs:       map[string]string{"captcha": "abc", "email": "e@x"},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	nextNode, exit, err := fe.executeNodePackage(ctx, mockNode, &FlowStep{}, 0)

	s.Nil(err)
	s.True(exit, "incomplete node response must signal flow exit")
	s.Nil(nextNode)
	_, captchaStillHere := ctx.UserInputs["captcha"]
	s.False(captchaStillHere,
		"node-scope OneTimeUse input must be cleared before request-scope cleanup wipes the list")
	s.Equal("e@x", ctx.UserInputs["email"], "non-OneTimeUse input should remain")
	s.Equal(map[string]struct{}{"captcha": {}}, ctx.consumedInputs,
		"the consumed input stays recorded for the request after the one time use cleanup")
}

// A node reads the bound subject; a write on its node context never reaches the engine.
func (s *EngineTestSuite) TestExecuteNodePackage_BoundSubjectIsReadOnlyForNodes() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false).Maybe()
	mockGraph.On("GetID").Return("self-flow").Maybe()
	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{}).Maybe()
	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("prepare").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeStart).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	var seen string
	mockNode.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		nodeCtx := args.Get(0).(*providers.NodeContext)
		seen = nodeCtx.GetBoundSubject()
		nodeCtx.SetBoundSubject("user-2")
	}).Return(&common.NodeResponse{Status: common.NodeStatusIncomplete, Type: common.NodeResponseTypeView,
		Inputs: []providers.Input{{Identifier: "attribute", Required: true}}}, nil)
	mockRunner := NewInterceptorRunnerInterfaceMock(t)
	mockRunner.On("runInterceptors", mock.Anything, mock.Anything).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)
	fe := &flowEngine{logger: log.GetLogger(), observabilitySvc: setupNodePackageMockObs(t),
		interceptorRunner: mockRunner}
	ctx := &EngineContext{Context: context.Background(), ExecutionID: "exec-bound", Graph: mockGraph,
		CurrentNode: mockNode, UserInputs: map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{}, boundSubject: "user-1"}

	_, _, err := fe.executeNodePackage(ctx, mockNode, &FlowStep{}, 0)

	s.Nil(err)
	s.Equal("user-1", seen)
	s.Equal("user-1", ctx.boundSubject)
}

// Only a self flow start binds a user: an execution started as another type that CALLs a
// self flow runs the callee with the callee's type and no bound user.
func (s *EngineTestSuite) TestCalledSelfFlowHasNoBoundSubject() {
	t := s.T()
	callerGraph := coremock.NewGraphInterfaceMock(t)
	callNode := coremock.NewCallNodeInterfaceMock(t)
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	calleeStart := coremock.NewNodeInterfaceMock(t)
	flowProvider := NewFlowProviderMock(t)
	graphBuilder := NewGraphBuilderInterfaceMock(t)
	callNode.On("GetID").Return("call")
	flow := &providers.CompleteFlowDefinition{ID: "self-flow", FlowType: providers.FlowTypeSelf}
	flowProvider.On("GetFlow", mock.Anything, "self-flow").Return(flow, nil)
	graphBuilder.On("GetGraph", mock.Anything, flow).Return(calleeGraph, nil)
	calleeGraph.On("GetType").Return(providers.FlowTypeSelf)
	calleeGraph.On("GetStartNode").Return(calleeStart, nil)
	engine := &flowEngine{logger: log.GetLogger(), flowProvider: flowProvider, graphBuilder: graphBuilder}
	ctx := &EngineContext{Context: context.Background(), Graph: callerGraph, CurrentNode: callNode,
		FlowType: providers.FlowTypeAuthentication}

	_, svcErr := engine.handleCallResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusCall, CallTargetFlowID: "self-flow",
	}, log.GetLogger())

	s.Nil(svcErr)
	s.Equal(providers.FlowTypeSelf, ctx.FlowType)
	s.Empty(ctx.boundSubject)
}

// A flow running with the system's authority cannot call a flow that acts for its caller, while one acting for
// its caller may call a flow of either kind.
func (s *EngineTestSuite) TestCallTargetMustNotActForTheCallerOfASystemAuthorityFlow() {
	for _, tc := range []struct {
		name       string
		rootType   providers.FlowType
		calleeType providers.FlowType
		refused    bool
	}{
		{"registration calls administration", providers.FlowTypeRegistration, providers.FlowTypeAdministration, true},
		{"authentication calls onboarding", providers.FlowTypeAuthentication, providers.FlowTypeUserOnboarding, true},
		{"system calls invitation", providers.FlowTypeSystem, providers.FlowTypeInvitation, true},
		{"administration calls authentication", providers.FlowTypeAdministration, providers.FlowTypeAuthentication,
			false},
		{"authentication calls authentication", providers.FlowTypeAuthentication, providers.FlowTypeAuthentication,
			false},
	} {
		s.Run(tc.name, func() {
			t := s.T()
			callNode := coremock.NewCallNodeInterfaceMock(t)
			flowProvider := NewFlowProviderMock(t)
			graphBuilder := NewGraphBuilderInterfaceMock(t)
			flow := &providers.CompleteFlowDefinition{ID: "callee-flow", FlowType: tc.calleeType}
			flowProvider.On("GetFlow", mock.Anything, "callee-flow").Return(flow, nil)
			if !tc.refused {
				calleeGraph := coremock.NewGraphInterfaceMock(t)
				callNode.On("GetID").Return("call")
				graphBuilder.On("GetGraph", mock.Anything, flow).Return(calleeGraph, nil)
				calleeGraph.On("GetType").Return(tc.calleeType).Maybe()
				calleeGraph.On("GetStartNode").Return(coremock.NewNodeInterfaceMock(t), nil)
			}
			engine := &flowEngine{logger: log.GetLogger(), flowProvider: flowProvider, graphBuilder: graphBuilder}
			ctx := &EngineContext{Context: context.Background(), Graph: coremock.NewGraphInterfaceMock(t),
				CurrentNode: callNode, FlowType: tc.rootType}

			_, svcErr := engine.handleCallResponse(ctx, &common.NodeResponse{
				Status: common.NodeStatusCall, CallTargetFlowID: "callee-flow",
			}, log.GetLogger())

			if tc.refused {
				s.Require().NotNil(svcErr)
				s.Equal(ErrorCallTargetNotPermitted.Code, svcErr.Code)
				graphBuilder.AssertNotCalled(t, "GetGraph", mock.Anything, mock.Anything)
				return
			}
			s.Nil(svcErr)
		})
	}
}

func (s *EngineTestSuite) TestBoundSubjectSurvivesCallAndReturn() {
	t := s.T()
	callerGraph := coremock.NewGraphInterfaceMock(t)
	callNode := coremock.NewCallNodeInterfaceMock(t)
	nextNode := coremock.NewNodeInterfaceMock(t)
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	calleeStart := coremock.NewNodeInterfaceMock(t)
	flowProvider := NewFlowProviderMock(t)
	graphBuilder := NewGraphBuilderInterfaceMock(t)

	callNode.On("GetID").Return("call")
	callerGraph.On("GetNode", "call").Return(callNode, true)
	callNode.On("GetOnSuccess").Return("record")
	callerGraph.On("GetNode", "record").Return(nextNode, true)
	flow := &providers.CompleteFlowDefinition{ID: "callee-flow", FlowType: providers.FlowTypeAuthentication}
	flowProvider.On("GetFlow", mock.Anything, "callee-flow").Return(flow, nil)
	graphBuilder.On("GetGraph", mock.Anything, flow).Return(calleeGraph, nil)
	calleeGraph.On("GetType").Return(providers.FlowTypeAuthentication)
	calleeGraph.On("GetStartNode").Return(calleeStart, nil)
	engine := &flowEngine{logger: log.GetLogger(), flowProvider: flowProvider, graphBuilder: graphBuilder}
	ctx := &EngineContext{Context: context.Background(), Graph: callerGraph, CurrentNode: callNode,
		FlowType: providers.FlowTypeSelf, boundSubject: "user-1"}

	_, svcErr := engine.handleCallResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusCall, CallTargetFlowID: "callee-flow",
	}, log.GetLogger())
	s.Nil(svcErr)
	s.Equal("user-1", ctx.boundSubject)

	ctx.CurrentNode = calleeStart
	next, svcErr := engine.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(svcErr)
	s.Equal(nextNode, next)
	s.Equal(providers.FlowTypeSelf, ctx.FlowType)
	s.Equal("user-1", ctx.boundSubject)
}

func (s *EngineTestSuite) TestFlowEngineExecute_NilGraph() {
	t := s.T()
	mockObs := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObs.EXPECT().IsEnabled().Return(false).Maybe()

	fe := &flowEngine{
		logger:           log.GetLogger(),
		observabilitySvc: mockObs,
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-1",
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	_, err := fe.Execute(ctx)
	s.NotNil(err)
}

func (s *EngineTestSuite) TestFlowEngineExecute_ServiceErrorRollsBack() {
	t := s.T()
	mockObs := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObs.EXPECT().IsEnabled().Return(false).Maybe()
	flow := &providers.CompleteFlowDefinition{ID: "flow-1"}
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetNode", "ou_creation").Return(s.newRollbackNode(ouCreated, nil), true)
	flowProvider := NewFlowProviderMock(t)
	flowProvider.On("GetFlow", mock.Anything, "flow-1").Return(flow, nil)
	graphBuilder := NewGraphBuilderInterfaceMock(t)
	graphBuilder.On("GetGraph", mock.Anything, flow).Return(graph, nil)

	fe := &flowEngine{flowProvider: flowProvider, graphBuilder: graphBuilder, logger: log.GetLogger(),
		observabilitySvc: mockObs}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-1",
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		rollbacks:        []rollbackEntry{ouCreatedEntry},
	}

	_, err := fe.Execute(ctx)

	s.NotNil(err)
	s.True(ctx.rolledBack)
	s.Nil(ctx.rollbacks)
}

func (s *EngineTestSuite) TestFlowEngineExecute_FailsWhenNodeExceedsVisitLimit() {
	t := s.T()
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false).Maybe()
	mockGraph.On("GetID").Return("auth-flow").Maybe()
	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{}).Maybe()

	taskNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	taskNode.On("GetID").Return("credentials_auth").Maybe()
	taskNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	taskNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	taskNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockExecutor := coremock.NewExecutorInterfaceMock(t)
	mockExecutor.On("GetName").Return("CredentialsAuthExecutor").Maybe()
	mockExecutor.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	taskNode.On("GetExecutor").Return(mockExecutor).Maybe()
	taskNode.On("GetInputs").Return([]providers.Input{{Identifier: "", Required: true}}).Maybe()
	taskNode.On("GetMode").Return("").Maybe()
	taskNode.On("ShouldExecute", mock.Anything).Return(true)
	// The executor keeps asking for an input the prompt never collects.
	taskNode.On("Execute", mock.Anything).Return(&common.NodeResponse{
		Status:     common.NodeStatusForward,
		NextNodeID: "prompt_credentials",
	}, nil).Times(maxNodeVisitsPerRequest)

	promptNode := coremock.NewPromptNodeInterfaceMock(t)
	promptNode.On("GetID").Return("prompt_credentials").Maybe()
	promptNode.On("GetType").Return(common.NodeTypePrompt).Maybe()
	promptNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	promptNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	promptNode.On("GetPrompts").Return([]common.Prompt{}).Maybe()
	promptNode.On("IsDisplayOnly").Return(false).Maybe()
	promptNode.On("ShouldExecute", mock.Anything).Return(true)
	// The prompt already holds its inputs, so it completes without pausing.
	promptNode.On("Execute", mock.Anything).Return(&common.NodeResponse{
		Status:     common.NodeStatusComplete,
		NextNodeID: "credentials_auth",
	}, nil).Times(maxNodeVisitsPerRequest)

	mockGraph.On("GetNode", "prompt_credentials").Return(promptNode, true).Maybe()
	mockGraph.On("GetNode", "credentials_auth").Return(taskNode, true).Maybe()

	mockRunner := NewInterceptorRunnerInterfaceMock(t)
	mockRunner.On("runInterceptors", mock.Anything, mock.Anything).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	fe := &flowEngine{
		logger:            log.GetLogger(),
		observabilitySvc:  setupNodePackageMockObs(t),
		interceptorRunner: mockRunner,
	}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-loop",
		FlowType:         providers.FlowTypeAuthentication,
		Graph:            mockGraph,
		CurrentNode:      taskNode,
		UserInputs:       map[string]string{"username": "alice", "password": "secret"},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}

	_, err := fe.Execute(ctx)

	s.NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *EngineTestSuite) TestFlowEngineExecute_DropsSubmittedInputsNothingUsedUnlessComplete() {
	dropped := map[string]string{"username": "alice", "email": "e@x"}
	tests := []struct {
		name     string
		flowType providers.FlowType
		nodeResp *common.NodeResponse
		status   providers.FlowStatus
		expected map[string]string
	}{
		{"pause", providers.FlowTypeAuthentication, &common.NodeResponse{
			Status: common.NodeStatusIncomplete,
			Type:   common.NodeResponseTypeView,
			Inputs: []providers.Input{{Identifier: "email", Required: true}},
		}, providers.FlowStatusIncomplete, dropped},
		{"error step", providers.FlowTypeAuthentication, &common.NodeResponse{
			Status: common.NodeStatusFailure,
			Error:  &tidcommon.InternalServerError,
		}, providers.FlowStatusError, dropped},
		{"registration error step", providers.FlowTypeRegistration, &common.NodeResponse{
			Status: common.NodeStatusFailure,
			Error:  &tidcommon.InternalServerError,
		}, providers.FlowStatusError, dropped},
		{"complete", providers.FlowTypeAuthentication, &common.NodeResponse{
			Status: common.NodeStatusComplete,
		}, providers.FlowStatusComplete, map[string]string{"username": "alice", "email": "e@x", "nickname": "al"}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			t := s.T()
			mockGraph := coremock.NewGraphInterfaceMock(t)
			mockGraph.On("HasSegments").Return(false).Maybe()
			mockGraph.On("GetID").Return("auth-flow").Maybe()
			mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{}).Maybe()

			emailInput := []providers.Input{{Identifier: "email", Type: "EMAIL_INPUT"}}
			mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
			mockNode.On("GetID").Return("collect_email").Maybe()
			mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
			mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
			mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
			mockExecutor := coremock.NewExecutorInterfaceMock(t)
			mockExecutor.On("GetName").Return("EmailCollector").Maybe()
			mockExecutor.On("GetType").Return(providers.ExecutorTypeUtility).Maybe()
			mockNode.On("GetExecutor").Return(mockExecutor).Maybe()
			mockNode.On("GetMode").Return("").Maybe()
			mockNode.On("GetInputs").Return(emailInput).Maybe()
			mockNode.On("ShouldExecute", mock.Anything).Return(true)
			mockNode.On("Execute", mock.Anything).Return(tt.nodeResp, nil)

			mockRunner := NewInterceptorRunnerInterfaceMock(t)
			mockRunner.On("runInterceptors", mock.Anything, mock.Anything).
				Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

			fe := &flowEngine{
				logger:            log.GetLogger(),
				observabilitySvc:  setupNodePackageMockObs(t),
				interceptorRunner: mockRunner,
			}
			ctx := &EngineContext{
				Context:          context.Background(),
				ExecutionID:      "exec-pause",
				FlowType:         tt.flowType,
				Graph:            mockGraph,
				CurrentNode:      mockNode,
				UserInputs:       map[string]string{"username": "alice", "email": "e@x", "nickname": "al"},
				additionalInputs: submitted("email", "nickname"),
				ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
			}

			flowStep, err := fe.Execute(ctx)

			s.Nil(err)
			s.Equal(tt.status, flowStep.Status)
			s.Equal(tt.expected, ctx.UserInputs)
		})
	}
}

// Tests for runInterceptors

func (s *EngineTestSuite) TestRunInterceptors_RecordsConsumedInputs() {
	t := s.T()
	mockRunner := NewInterceptorRunnerInterfaceMock(t)
	mockRunner.On("runInterceptors", providers.InterceptorModePreRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Run(func(args mock.Arguments) {
			args.Get(1).(*InterceptorRunnerContext).AppendConsumedInputs([]string{"captcha_token"})
		}).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false).Maybe()
	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "captcha", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	fe := &flowEngine{
		interceptorRunner: mockRunner,
		logger:            log.GetLogger(),
	}
	ctx := &EngineContext{
		ExecutionID: "exec-captcha",
		FlowType:    providers.FlowTypeRegistration,
		Graph:       mockGraph,
		UserInputs:  map[string]string{"captcha_token": "t"},
	}

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreRequest, ctx, nil, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
	s.Equal(map[string]struct{}{"captcha_token": {}}, ctx.consumedInputs)
}

func (s *EngineTestSuite) TestRunInterceptors_NilGraph() {
	fe := &flowEngine{
		logger: log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	ctx := &EngineContext{
		Graph: nil,
	}

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreRequest, ctx, nil, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
}

func (s *EngineTestSuite) TestRunInterceptors_PreRequest_Success() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID:           "exec-001",
		AppID:                 "app-001",
		FlowType:              providers.FlowTypeAuthentication,
		CurrentNode:           mockNode,
		Graph:                 mockGraph,
		RuntimeData:           map[string]string{"existingKey": "existingValue"},
		InterceptorSharedData: map[string]string{"shared": "data"},
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePreRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status:        common.InterceptorStatusComplete,
			EngineOutputs: map[string]string{"outputKey": "outputValue"},
		}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreRequest, ctx, nil, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
	s.Equal("existingValue", ctx.RuntimeData["existingKey"])
	s.Equal("outputValue", ctx.RuntimeData["outputKey"])
}

func (s *EngineTestSuite) TestRunInterceptors_ReturnsError() {
	tests := []struct {
		name        string
		mode        providers.InterceptorMode
		executionID string
		errCode     string
		errKey      string
		errDefault  string
	}{
		{
			name:        "PreRequest",
			mode:        providers.InterceptorModePreRequest,
			executionID: "exec-002",
			errCode:     "INT-001",
			errKey:      "error.interceptor.failed",
			errDefault:  "Interceptor failed",
		},
		{
			name:        "PostRequest",
			mode:        providers.InterceptorModePostRequest,
			executionID: "exec-006",
			errCode:     "INT-002",
			errKey:      "error.interceptor.post_request_failed",
			errDefault:  "Post-request interceptor failed",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			t := s.T()
			mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

			mockGraph := coremock.NewGraphInterfaceMock(t)
			mockGraph.On("HasSegments").Return(false)

			mockNode := coremock.NewNodeInterfaceMock(t)
			mockNode.On("GetID").Return("node-1").Maybe()
			mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
			mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
			mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

			fe := &flowEngine{
				interceptorRunner: mockInterceptorSvc,
				logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
			}

			svcErr := &tidcommon.ServiceError{
				Code: tc.errCode,
				Error: tidcommon.I18nMessage{
					Key:          tc.errKey,
					DefaultValue: tc.errDefault,
				},
			}

			mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
				newTestInterceptorUnitMock(
					t,
					"stub",
					providers.InterceptorMode(""),
					providers.InterceptorScope(""),
					nil,
				),
			})

			ctx := &EngineContext{
				ExecutionID: tc.executionID,
				CurrentNode: mockNode,
				Graph:       mockGraph,
			}

			mockInterceptorSvc.On("runInterceptors", tc.mode,
				mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
				Return((*common.InterceptorResponse)(nil), svcErr)

			continueExec, err := fe.runInterceptors(tc.mode, ctx, nil, &FlowStep{})

			s.False(continueExec)
			s.NotNil(err)
			s.Equal(tc.errCode, err.Code)
		})
	}
}

func (s *EngineTestSuite) TestRunInterceptors_PreNode_UsesProvidedNode() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("node-1").Maybe()
	mockCurrentNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockCurrentNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockCurrentNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockTargetNode := coremock.NewNodeInterfaceMock(t)
	mockTargetNode.On("GetID").Return("target-node-id")
	mockTargetNode.On("GetType").Return(common.NodeTypeTaskExecution)
	mockTargetNode.On("GetProperties").Return(map[string]interface{}(nil))
	mockTargetNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil))

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-003",
		CurrentNode: mockCurrentNode,
		Graph:       mockGraph,
	}

	// Capture the invocation context to verify the target node's fields are used, not CurrentNode's.
	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePreNode,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Run(func(args mock.Arguments) {
			execCtx := args.Get(1).(*InterceptorRunnerContext)
			s.Equal("target-node-id", execCtx.CurrentNodeID, "Should use the provided node, not CurrentNode")
			s.Equal(common.NodeTypeTaskExecution, execCtx.NodeType)
		}).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreNode, ctx, mockTargetNode, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
}

func (s *EngineTestSuite) TestRunInterceptors_PostNode_UsesProvidedNode() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("node-1").Maybe()
	mockCurrentNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockCurrentNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockCurrentNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockTargetNode := coremock.NewNodeInterfaceMock(t)
	mockTargetNode.On("GetID").Return("target-node-id")
	mockTargetNode.On("GetType").Return(common.NodeTypeTaskExecution)
	mockTargetNode.On("GetProperties").Return(map[string]interface{}(nil))
	mockTargetNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil))

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-004",
		CurrentNode: mockCurrentNode,
		Graph:       mockGraph,
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostNode,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Run(func(args mock.Arguments) {
			execCtx := args.Get(1).(*InterceptorRunnerContext)
			s.Equal("target-node-id", execCtx.CurrentNodeID)
			s.Equal(common.NodeTypeTaskExecution, execCtx.NodeType)
		}).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePostNode, ctx, mockTargetNode, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
}

func (s *EngineTestSuite) TestRunInterceptors_PostRequest_Success() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID:           "exec-005",
		CurrentNode:           mockNode,
		Graph:                 mockGraph,
		RuntimeData:           map[string]string{},
		InterceptorSharedData: map[string]string{},
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status:        common.InterceptorStatusComplete,
			EngineOutputs: map[string]string{"challengeToken": "rotated-token"},
		}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePostRequest, ctx, nil, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
	s.Equal("rotated-token", ctx.RuntimeData["challengeToken"])
}

func (s *EngineTestSuite) TestRunInterceptors_NoOutputs_RuntimeDataUnchanged() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-007",
		CurrentNode: mockNode,
		Graph:       mockGraph,
		RuntimeData: map[string]string{"existing": "value"},
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePreRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreRequest, ctx, nil, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
	s.Len(ctx.RuntimeData, 1)
	s.Equal("value", ctx.RuntimeData["existing"])
}

func (s *EngineTestSuite) TestRunInterceptors_NilSharedData_InitializesEmptyMap() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID:           "exec-008",
		CurrentNode:           mockNode,
		Graph:                 mockGraph,
		InterceptorSharedData: nil, // Nil shared data
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePreNode,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Run(func(args mock.Arguments) {
			execCtx := args.Get(1).(*InterceptorRunnerContext)
			s.NotNil(execCtx.SharedData, "SharedData should be initialized to empty map when nil")
		}).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreNode, ctx, mockNode, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
}

func (s *EngineTestSuite) TestRunInterceptors_ClonesContextFields() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID:           "exec-009",
		AppID:                 "app-009",
		FlowType:              providers.FlowTypeAuthentication,
		CurrentNode:           mockNode,
		Graph:                 mockGraph,
		UserInputs:            map[string]string{"username": "testuser"},
		AdditionalData:        map[string]string{"key": "val"},
		InterceptorSharedData: map[string]string{"shared": "data"},
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePreRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Run(func(args mock.Arguments) {
			execCtx := args.Get(1).(*InterceptorRunnerContext)
			s.Equal("exec-009", execCtx.ExecutionID)
			s.Equal("app-009", execCtx.AppID)
			s.Equal(providers.FlowTypeAuthentication, execCtx.FlowType)
			s.Equal("testuser", execCtx.UserInputs["username"])
			s.Equal("val", execCtx.AdditionalData["key"])
			s.Equal("data", execCtx.SharedData["shared"])

			// Verify cloned maps are independent of original.
			execCtx.UserInputs["mutated"] = "yes"
			execCtx.AdditionalData["mutated"] = "yes"
		}).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreRequest, ctx, nil, &FlowStep{})

	s.True(continueExec)
	s.Nil(err)
	_, exists := ctx.UserInputs["mutated"]
	s.False(exists, "Original UserInputs should not be mutated")
	_, exists = ctx.AdditionalData["mutated"]
	s.False(exists, "Original AdditionalData should not be mutated")
}

func (s *EngineTestSuite) TestRunInterceptors_NodeFailure_ReturnsError() {
	tests := []struct {
		name           string
		mode           providers.InterceptorMode
		errCode        string
		errKey         string
		errDefault     string
		executionID    string
		runtimeDataKey string
		runtimeDataVal string
	}{
		{
			name:           "PreNode",
			mode:           providers.InterceptorModePreNode,
			errCode:        "INT-PRE-NODE",
			errKey:         "error.interceptor.pre_node_failed",
			errDefault:     "Pre-node interceptor blocked execution",
			executionID:    "exec-prenode-fail",
			runtimeDataKey: "before",
			runtimeDataVal: "value",
		},
		{
			name:           "PostNode",
			mode:           providers.InterceptorModePostNode,
			errCode:        "INT-POST-NODE",
			errKey:         "error.interceptor.post_node_failed",
			errDefault:     "Post-node interceptor rejected response",
			executionID:    "exec-postnode-fail",
			runtimeDataKey: "existing",
			runtimeDataVal: "data",
		},
	}

	for _, tc := range tests {
		s.Run(tc.name, func() {
			t := s.T()
			mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

			mockGraph := coremock.NewGraphInterfaceMock(t)
			mockGraph.On("HasSegments").Return(false)

			mockNode := coremock.NewNodeInterfaceMock(t)
			mockNode.On("GetID").Return("node-1").Maybe()
			mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
			mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
			mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

			fe := &flowEngine{
				interceptorRunner: mockInterceptorSvc,
				logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
			}

			svcErr := &tidcommon.ServiceError{
				Code: tc.errCode,
				Error: tidcommon.I18nMessage{
					Key:          tc.errKey,
					DefaultValue: tc.errDefault,
				},
			}

			mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
				newTestInterceptorUnitMock(
					t,
					"stub",
					providers.InterceptorMode(""),
					providers.InterceptorScope(""),
					nil,
				),
			})

			ctx := &EngineContext{
				ExecutionID: tc.executionID,
				CurrentNode: mockNode,
				Graph:       mockGraph,
				RuntimeData: map[string]string{tc.runtimeDataKey: tc.runtimeDataVal},
			}

			mockInterceptorSvc.On("runInterceptors", tc.mode,
				mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
				Return((*common.InterceptorResponse)(nil), svcErr)

			continueExec, err := fe.runInterceptors(tc.mode, ctx, mockNode, &FlowStep{})

			s.False(continueExec)
			s.NotNil(err)
			s.Equal(tc.errCode, err.Code)
			// RuntimeData should not be modified on failure.
			s.Len(ctx.RuntimeData, 1)
			s.Equal(tc.runtimeDataVal, ctx.RuntimeData[tc.runtimeDataKey])
		})
	}
}

func (s *EngineTestSuite) TestRunInterceptors_Failure_NilRuntimeData_NoMergeAttempt() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	svcErr := &tidcommon.ServiceError{
		Code: "INT-NIL-RT",
		Error: tidcommon.I18nMessage{
			Key:          "error.interceptor.nil_runtime",
			DefaultValue: "Failed with nil runtime data",
		},
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-nil-rt",
		CurrentNode: mockNode,
		Graph:       mockGraph,
		RuntimeData: nil, // nil RuntimeData
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return((*common.InterceptorResponse)(nil), svcErr)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePostRequest, ctx, nil, &FlowStep{})

	s.False(continueExec)
	s.NotNil(err)
	s.Equal("INT-NIL-RT", err.Code)
	s.Nil(ctx.RuntimeData, "RuntimeData should remain nil on failure")
}

func (s *EngineTestSuite) TestRunInterceptors_Failure_PreservesFullErrorDetails() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	svcErr := &tidcommon.ServiceError{
		Code: "INT-CAPTCHA-001",
		Error: tidcommon.I18nMessage{
			Key:          "error.interceptor.captcha_failed",
			DefaultValue: "CAPTCHA verification failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.interceptor.captcha_failed_desc",
			DefaultValue: "The CAPTCHA response was invalid or expired",
		},
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-full-err",
		CurrentNode: mockNode,
		Graph:       mockGraph,
	}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePreNode,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return((*common.InterceptorResponse)(nil), svcErr)

	continueExec, err := fe.runInterceptors(providers.InterceptorModePreNode, ctx, mockNode, &FlowStep{})

	s.False(continueExec)
	s.NotNil(err)
	s.Equal("INT-CAPTCHA-001", err.Code)
	s.Equal("error.interceptor.captcha_failed", err.Error.Key)
	s.Equal("CAPTCHA verification failed", err.Error.DefaultValue)
	s.Equal("error.interceptor.captcha_failed_desc", err.ErrorDescription.Key)
	s.Equal("The CAPTCHA response was invalid or expired", err.ErrorDescription.DefaultValue)
}

func (s *EngineTestSuite) TestRunInterceptors_Failure_AllModes() {
	modes := []providers.InterceptorMode{
		providers.InterceptorModePreRequest,
		providers.InterceptorModePreNode,
		providers.InterceptorModePostNode,
		providers.InterceptorModePostRequest,
	}

	for _, mode := range modes {
		s.Run(string(mode), func() {
			t := s.T()
			mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

			mockGraph := coremock.NewGraphInterfaceMock(t)
			mockGraph.On("HasSegments").Return(false)

			mockNode := coremock.NewNodeInterfaceMock(t)
			mockNode.On("GetID").Return("node-1").Maybe()
			mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
			mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
			mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

			fe := &flowEngine{
				interceptorRunner: mockInterceptorSvc,
				logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
			}

			svcErr := &tidcommon.ServiceError{
				Code: "INT-" + string(mode),
				Error: tidcommon.I18nMessage{
					Key:          "error.interceptor." + string(mode),
					DefaultValue: "Interceptor failed for " + string(mode),
				},
			}

			mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
				newTestInterceptorUnitMock(
					t,
					"stub",
					providers.InterceptorMode(""),
					providers.InterceptorScope(""),
					nil,
				),
			})

			ctx := &EngineContext{
				ExecutionID: "exec-" + string(mode),
				CurrentNode: mockNode,
				Graph:       mockGraph,
			}

			mockInterceptorSvc.On("runInterceptors", mode,
				mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
				Return((*common.InterceptorResponse)(nil), svcErr)

			continueExec, err := fe.runInterceptors(mode, ctx, mockNode, &FlowStep{})

			s.False(continueExec)
			s.NotNil(err)
			s.Equal("INT-"+string(mode), err.Code)
		})
	}
}

// Tests for runPostRequestInterceptorsOnExit

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_Success_ContinuesExecution() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-ok",
		CurrentNode: mockNode,
		Graph:       mockGraph,
		RuntimeData: map[string]string{"key": "value"},
	}

	flowStep := &FlowStep{Status: providers.FlowStatusComplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status:        common.InterceptorStatusComplete,
			EngineOutputs: map[string]string{"token": "rotated"},
		}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.True(continueExec)
	s.Nil(svcErr)
	s.Equal("rotated", ctx.RuntimeData["token"])
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_InterceptorError_PublishesFailure() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(true)
	mockObservability.On("PublishEvent", mock.Anything, mock.AnythingOfType("*providers.Event")).Return()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	svcErr := &tidcommon.ServiceError{
		Code: "INT-POST-ERR",
		Error: tidcommon.I18nMessage{
			Key:          "error.interceptor.post_request",
			DefaultValue: "Post-request interceptor error",
		},
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-err",
		CurrentNode: mockNode,
		Graph:       mockGraph,
		FlowType:    providers.FlowTypeAuthentication,
		AppID:       "app-001",
	}

	flowStep := &FlowStep{Status: providers.FlowStatusIncomplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return((*common.InterceptorResponse)(nil), svcErr)

	continueExec, err := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.False(continueExec)
	s.NotNil(err)
	s.Equal("INT-POST-ERR", err.Code)
	mockObservability.AssertCalled(t, "PublishEvent", mock.Anything, mock.AnythingOfType("*providers.Event"))
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_Incomplete_StopsExecution() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-incomplete",
		CurrentNode: mockNode,
		Graph:       mockGraph,
	}

	flowStep := &FlowStep{Status: providers.FlowStatusComplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status: common.InterceptorStatusIncomplete,
		}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.False(continueExec)
	s.Nil(svcErr)
	s.Equal(providers.FlowStatusIncomplete, flowStep.Status)
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_Fail_PublishesFlowFailure() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	var capturedEvent *providers.Event
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(true)
	mockObservability.On("PublishEvent", mock.Anything, mock.AnythingOfType("*providers.Event")).
		Run(func(args mock.Arguments) {
			capturedEvent = args.Get(1).(*providers.Event)
		}).Return()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	interceptorErr := &tidcommon.ServiceError{
		Code: "INT-FAIL-001",
		Error: tidcommon.I18nMessage{
			Key:          "error.interceptor.blocked",
			DefaultValue: "Interceptor blocked the flow",
		},
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-fail",
		CurrentNode: mockNode,
		Graph:       mockGraph,
		FlowType:    providers.FlowTypeAuthentication,
		AppID:       "app-002",
	}

	flowStep := &FlowStep{}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status: common.InterceptorStatusFailure,
			Error:  interceptorErr,
		}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.False(continueExec)
	s.Nil(svcErr)
	s.Equal(providers.FlowStatusError, flowStep.Status)
	s.NotNil(flowStep.Error)
	s.Equal("INT-FAIL-001", flowStep.Error.Code)
	// Flow error status should trigger event publication
	s.NotNil(capturedEvent)
	s.Equal(string(event.EventTypeFlowFailed), capturedEvent.Type)
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_Incomplete_NoEventWhenNotError() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-no-event",
		CurrentNode: mockNode,
		Graph:       mockGraph,
	}

	flowStep := &FlowStep{Status: providers.FlowStatusIncomplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status: common.InterceptorStatusIncomplete,
		}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.False(continueExec)
	s.Nil(svcErr)
	// No PublishEvent call should be made since status is INCOMPLETE, not ERROR
	mockObservability.AssertNotCalled(t, "PublishEvent", mock.Anything, mock.Anything)
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_UpdatesFlowStepFields() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-fields",
		CurrentNode: mockNode,
		Graph:       mockGraph,
	}

	flowStep := &FlowStep{Status: providers.FlowStatusComplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status:         common.InterceptorStatusComplete,
			ChallengeToken: "new-challenge-token",
			FieldErrors: []common.FieldError{
				{Identifier: "email", Message: "invalid format"},
			},
		}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.True(continueExec)
	s.Nil(svcErr)
	s.Equal("new-challenge-token", flowStep.ChallengeToken)
	s.Len(flowStep.Data.FieldErrors, 1)
	s.Equal("email", flowStep.Data.FieldErrors[0].Identifier)
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_NilGraph_SkipsInterceptors() {
	t := s.T()
	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		observabilitySvc: mockObservability,
		logger:           log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-nil-graph",
		Graph:       nil,
	}

	flowStep := &FlowStep{Status: providers.FlowStatusComplete}

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.True(continueExec)
	s.Nil(svcErr)
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_MergesEngineOutputsToRuntimeData() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-merge",
		CurrentNode: mockNode,
		Graph:       mockGraph,
		RuntimeData: map[string]string{"existing": "data"},
	}

	flowStep := &FlowStep{Status: providers.FlowStatusComplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Return(&common.InterceptorResponse{
			Status:        common.InterceptorStatusComplete,
			EngineOutputs: map[string]string{"newKey": "newValue", "anotherKey": "anotherValue"},
		}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.True(continueExec)
	s.Nil(svcErr)
	s.Equal("data", ctx.RuntimeData["existing"])
	s.Equal("newValue", ctx.RuntimeData["newKey"])
	s.Equal("anotherValue", ctx.RuntimeData["anotherKey"])
}

func (s *EngineTestSuite) TestRunPostRequestInterceptorsOnExit_PassesFlowStatusToInterceptorContext() {
	t := s.T()
	mockInterceptorSvc := NewInterceptorRunnerInterfaceMock(t)

	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false)

	mockNode := coremock.NewNodeInterfaceMock(t)
	mockNode.On("GetID").Return("node-1").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()

	mockObservability := observabilitymock.NewObservabilityServiceInterfaceMock(t)
	mockObservability.On("IsEnabled").Return(false).Maybe()

	fe := &flowEngine{
		interceptorRunner: mockInterceptorSvc,
		observabilitySvc:  mockObservability,
		logger:            log.GetLogger().With(log.String(log.LoggerKeyComponentName, "FlowEngine")),
	}

	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{
		newTestInterceptorUnitMock(t, "stub", providers.InterceptorMode(""), providers.InterceptorScope(""), nil),
	})

	ctx := &EngineContext{
		ExecutionID: "exec-post-exit-status",
		CurrentNode: mockNode,
		Graph:       mockGraph,
	}

	flowStep := &FlowStep{Status: providers.FlowStatusComplete}

	mockInterceptorSvc.On("runInterceptors", providers.InterceptorModePostRequest,
		mock.AnythingOfType("*flowexec.InterceptorRunnerContext")).
		Run(func(args mock.Arguments) {
			execCtx := args.Get(1).(*InterceptorRunnerContext)
			s.Equal(providers.FlowStatusComplete, execCtx.FlowStatus,
				"Interceptor context should receive current flow status")
		}).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	continueExec, svcErr := fe.runPostRequestInterceptorsOnExit(ctx, flowStep, 1000)

	s.True(continueExec)
	s.Nil(svcErr)
}

// --- handleCallResponse ---

func (s *EngineTestSuite) TestHandleCallResponse_DepthExceeded() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), CurrentNode: mockCurrentNode}

	// Fill the stack to maxCallDepth.
	for i := 0; i < maxCallDepth; i++ {
		ctx.pushFrame("call-node-1")
	}

	nodeResp := &common.NodeResponse{
		Status:           common.NodeStatusCall,
		CallTargetFlowID: "target-flow",
	}
	next, svcErr := fe.handleCallResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(next)
	s.NotNil(svcErr)
	s.Equal(ErrorMaxCallDepthExceeded.Code, svcErr.Code)
}

func (s *EngineTestSuite) TestHandleCallResponse_FlowProviderError() {
	t := s.T()
	mockFlowProvider := NewFlowProviderMock(t)
	mockGraphBuilder := NewGraphBuilderInterfaceMock(t)

	svcErr := &tidcommon.ServiceError{Code: "not-found"}
	mockFlowProvider.On("GetFlow", mock.Anything, "target-flow").Return(nil, svcErr)

	fe := &flowEngine{
		logger:       log.GetLogger(),
		flowProvider: mockFlowProvider,
		graphBuilder: mockGraphBuilder,
	}
	ctx := &EngineContext{Context: context.Background()}

	nodeResp := &common.NodeResponse{
		Status:           common.NodeStatusCall,
		CallTargetFlowID: "target-flow",
	}
	next, err := fe.handleCallResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *EngineTestSuite) TestHandleCallResponse_GraphBuilderError() {
	t := s.T()
	mockFlowProvider := NewFlowProviderMock(t)
	mockGraphBuilder := NewGraphBuilderInterfaceMock(t)

	flow := &providers.CompleteFlowDefinition{ID: "target-flow"}
	mockFlowProvider.On("GetFlow", mock.Anything, "target-flow").Return(flow, nil)
	graphErr := &tidcommon.ServiceError{Code: "graph-err"}
	mockGraphBuilder.On("GetGraph", mock.Anything, flow).Return(nil, graphErr)

	fe := &flowEngine{
		logger:       log.GetLogger(),
		flowProvider: mockFlowProvider,
		graphBuilder: mockGraphBuilder,
	}
	ctx := &EngineContext{Context: context.Background()}

	nodeResp := &common.NodeResponse{
		Status:           common.NodeStatusCall,
		CallTargetFlowID: "target-flow",
	}
	next, err := fe.handleCallResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *EngineTestSuite) TestHandleCallResponse_NoStartNode() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("call-node-1")
	mockFlowProvider := NewFlowProviderMock(t)
	mockGraphBuilder := NewGraphBuilderInterfaceMock(t)
	mockCalleeGraph := coremock.NewGraphInterfaceMock(t)

	flow := &providers.CompleteFlowDefinition{ID: "target-flow", FlowType: providers.FlowTypeRegistration}
	mockFlowProvider.On("GetFlow", mock.Anything, "target-flow").Return(flow, nil)
	mockGraphBuilder.On("GetGraph", mock.Anything, flow).Return(mockCalleeGraph, nil)
	mockCalleeGraph.On("GetType").Return(providers.FlowTypeRegistration)
	mockCalleeGraph.On("GetStartNode").Return(nil, errors.New("no start node"))

	fe := &flowEngine{
		logger:       log.GetLogger(),
		flowProvider: mockFlowProvider,
		graphBuilder: mockGraphBuilder,
	}
	ctx := &EngineContext{Context: context.Background(), CurrentNode: mockCurrentNode}

	nodeResp := &common.NodeResponse{
		Status:           common.NodeStatusCall,
		CallTargetFlowID: "target-flow",
	}
	next, err := fe.handleCallResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(next)
	s.NotNil(err)
}

func (s *EngineTestSuite) TestHandleCallResponse_Success() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)
	mockCurrentNode.On("GetID").Return("call-node-1")
	mockFlowProvider := NewFlowProviderMock(t)
	mockGraphBuilder := NewGraphBuilderInterfaceMock(t)
	mockCalleeGraph := coremock.NewGraphInterfaceMock(t)
	mockStartNode := coremock.NewNodeInterfaceMock(t)

	flow := &providers.CompleteFlowDefinition{ID: "target-flow", FlowType: providers.FlowTypeRegistration}
	mockFlowProvider.On("GetFlow", mock.Anything, "target-flow").Return(flow, nil)
	mockGraphBuilder.On("GetGraph", mock.Anything, flow).Return(mockCalleeGraph, nil)
	mockCalleeGraph.On("GetType").Return(providers.FlowTypeRegistration)
	mockCalleeGraph.On("GetStartNode").Return(mockStartNode, nil)

	fe := &flowEngine{
		logger:       log.GetLogger(),
		flowProvider: mockFlowProvider,
		graphBuilder: mockGraphBuilder,
	}
	ctx := &EngineContext{
		Context:     context.Background(),
		CurrentNode: mockCurrentNode,
		FlowType:    providers.FlowTypeAuthentication,
	}

	nodeResp := &common.NodeResponse{
		Status:           common.NodeStatusCall,
		CallTargetFlowID: "target-flow",
	}
	next, err := fe.handleCallResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(err)
	s.Equal(mockStartNode, next)
	s.Equal(1, ctx.frameDepth())
	s.Equal(mockCalleeGraph, ctx.Graph)
	s.Equal(providers.FlowTypeRegistration, ctx.FlowType)
	s.Equal(mockStartNode, ctx.CurrentNode)
}

func (s *EngineTestSuite) TestHandleCallResponse_FixedAuthenticationFlowUsesDeviceContext() {
	t := s.T()
	flowProvider := NewFlowProviderMock(t)
	flow := &providers.CompleteFlowDefinition{ID: "app-auth-flow", FlowType: providers.FlowTypeAuthentication,
		ActiveVersion: 2}
	flowProvider.EXPECT().GetFlow(mock.Anything, "app-auth-flow").Return(flow, nil)
	graphBuilder := NewGraphBuilderInterfaceMock(t)
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	startNode := coremock.NewNodeInterfaceMock(t)
	graphBuilder.EXPECT().GetGraph(mock.Anything, flow).Return(calleeGraph, nil)
	calleeGraph.EXPECT().GetType().Return(providers.FlowTypeAuthentication)
	calleeGraph.EXPECT().GetStartNode().Return(startNode, nil)
	callNode := coremock.NewCallNodeInterfaceMock(t)
	callNode.EXPECT().GetID().Return("call-app")
	callNode.EXPECT().GetOnSuccess().Return("end")
	callerGraph := coremock.NewGraphInterfaceMock(t)
	callerGraph.EXPECT().GetNode("call-app").Return(callNode, true)
	endNode := coremock.NewNodeInterfaceMock(t)
	callerGraph.EXPECT().GetNode("end").Return(endNode, true)
	ctx := &EngineContext{Context: context.Background(), FlowType: providers.FlowTypeDeviceGrant,
		AppID: "verified-app", Application: providers.Application{ID: "verified-app",
			InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "app-auth-flow"}},
		Graph: callerGraph, CurrentNode: callNode, sharedRuntimeData: map[string]string{
			common.RuntimeKeyAuthorizationRequestID:     "device-request",
			common.RuntimeKeyCallbackType:               string(providers.GrantTypeDeviceCode),
			common.RuntimeKeyRequestedPermissions:       "booking:read",
			common.RuntimeKeyResourceServerIdentifier:   "https://api.example.com",
			common.RuntimeKeyRequiredOptionalAttributes: "email",
		}}
	engine := &flowEngine{logger: log.GetLogger(),
		flowProvider: flowProvider, graphBuilder: graphBuilder}
	next, err := engine.handleCallResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusCall, CallTargetFlowID: "app-auth-flow",
	}, log.GetLogger())
	s.Nil(err)
	s.Equal(startNode, next)
	s.Equal("verified-app", ctx.AppID)
	s.Equal("app-auth-flow", ctx.Application.AuthFlowID)
	s.Equal(2, ctx.SSOFlowVersion)
	s.Empty(ctx.RuntimeData)
	s.Equal("device-request", ctx.sharedRuntimeData[common.RuntimeKeyAuthorizationRequestID])
	s.Equal(string(providers.GrantTypeDeviceCode), ctx.sharedRuntimeData[common.RuntimeKeyCallbackType])
	s.Equal("booking:read", ctx.sharedRuntimeData[common.RuntimeKeyRequestedPermissions])
	s.Equal("https://api.example.com", ctx.sharedRuntimeData[common.RuntimeKeyResourceServerIdentifier])
	s.Equal("email", ctx.sharedRuntimeData[common.RuntimeKeyRequiredOptionalAttributes])
	s.Equal(1, ctx.frameDepth())
	returned, err := engine.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(err)
	s.Equal(endNode, returned)
	s.Equal(callerGraph, ctx.Graph)
	s.Equal(providers.FlowTypeDeviceGrant, ctx.FlowType)
	s.Empty(ctx.RuntimeData)
	s.Equal("device-request", ctx.sharedRuntimeData[common.RuntimeKeyAuthorizationRequestID])
	s.Zero(ctx.SSOFlowVersion)
}

func (s *EngineTestSuite) TestSharedRuntimeDataSurvivesAdministrationFlowCallAndReturn() {
	t := s.T()
	callerGraph := coremock.NewGraphInterfaceMock(t)
	callNode := coremock.NewCallNodeInterfaceMock(t)
	deleteNode := coremock.NewNodeInterfaceMock(t)
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	calleeStart := coremock.NewNodeInterfaceMock(t)
	flowProvider := NewFlowProviderMock(t)
	graphBuilder := NewGraphBuilderInterfaceMock(t)

	callNode.On("GetID").Return("revoke-call")
	callerGraph.On("GetNode", "revoke-call").Return(callNode, true)
	callNode.On("GetOnSuccess").Return("delete-user")
	callerGraph.On("GetNode", "delete-user").Return(deleteNode, true)
	flow := &providers.CompleteFlowDefinition{ID: "revocation-flow", FlowType: providers.FlowTypeAdministration}
	flowProvider.On("GetFlow", mock.Anything, "revocation-flow").Return(flow, nil)
	graphBuilder.On("GetGraph", mock.Anything, flow).Return(calleeGraph, nil)
	calleeGraph.On("GetType").Return(providers.FlowTypeAdministration)
	calleeGraph.On("GetStartNode").Return(calleeStart, nil)

	engine := &flowEngine{
		logger: log.GetLogger(), flowProvider: flowProvider, graphBuilder: graphBuilder,
	}
	ctx := &EngineContext{
		Context: context.Background(), Graph: callerGraph, CurrentNode: callNode,
		FlowType: providers.FlowTypeAdministration,
	}
	engine.updateContextWithNodeResponse(ctx, &common.NodeResponse{
		SharedRuntimeData: map[string]string{"revocation.plan": `{"criteria":[{"type":"subject","value":"user-123"}]}`},
	})

	_, svcErr := engine.handleCallResponse(ctx, &common.NodeResponse{
		Status: common.NodeStatusCall, CallTargetFlowID: "revocation-flow",
	}, log.GetLogger())
	s.Nil(svcErr)
	s.Equal(`{"criteria":[{"type":"subject","value":"user-123"}]}`,
		ctx.sharedRuntimeData["revocation.plan"])

	ctx.CurrentNode = calleeStart
	next, svcErr := engine.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(svcErr)
	s.Equal(deleteNode, next)
	s.Equal(`{"criteria":[{"type":"subject","value":"user-123"}]}`,
		ctx.sharedRuntimeData["revocation.plan"])
}

// --- handleCalleeReturn ---

func (s *EngineTestSuite) TestHandleCalleeReturn_Success() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnSuccess").Return("next-node")
	mockCallerGraph.On("GetNode", "next-node").Return(mockNextNode, true)

	fe := &flowEngine{logger: log.GetLogger()}

	// Simulate caller context.
	ctx := &EngineContext{
		Context:  context.Background(),
		Graph:    mockCallerGraph,
		FlowType: providers.FlowTypeAuthentication,
	}
	ctx.pushFrame("call-node-1")

	// Simulate being in callee now.
	ctx.Graph = coremock.NewGraphInterfaceMock(t)
	ctx.AdditionalData = map[string]string{}

	next, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(svcErr)
	s.Equal(mockNextNode, next)
	s.Equal(0, ctx.frameDepth())
	s.Equal(mockCallerGraph, ctx.Graph)
}

func (s *EngineTestSuite) TestHandleCalleeReturn_CallerCallNodeNotFound() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallerGraph.On("GetNode", "call-node-1").Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(next)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeReturn_CallerResumeNodeNotCallNode() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockNonCallNode := coremock.NewNodeInterfaceMock(t)
	mockCallerGraph.On("GetNode", "call-node-1").Return(mockNonCallNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(next)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeReturn_OnSuccessNodeNotFound() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnSuccess").Return("next-node")
	mockCallerGraph.On("GetNode", "next-node").Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(next)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeReturn_AdditionalDataMerge() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnSuccess").Return("next-node")
	mockCallerGraph.On("GetNode", "next-node").Return(mockNextNode, true)

	fe := &flowEngine{logger: log.GetLogger()}

	// Caller had additionalData = {"caller-key": "caller-val", "shared": "caller"}.
	ctx := &EngineContext{
		Context:        context.Background(),
		Graph:          mockCallerGraph,
		AdditionalData: map[string]string{"caller-key": "caller-val", "shared": "caller"},
	}
	ctx.pushFrame("call-node-1")

	// Callee mutates the shared AdditionalData map in-place (adds a key, overrides "shared").
	ctx.Graph = coremock.NewGraphInterfaceMock(t)
	ctx.AdditionalData["callee-key"] = "callee-val"
	ctx.AdditionalData["shared"] = "callee"

	_, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(svcErr)

	// Callee overrides "shared"; caller-key survives; callee-key is added.
	s.Equal("caller-val", ctx.AdditionalData["caller-key"])
	s.Equal("callee-val", ctx.AdditionalData["callee-key"])
	s.Equal("callee", ctx.AdditionalData["shared"])
}

// --- handleCalleeFailure ---

func (s *EngineTestSuite) TestHandleCalleeFailure_NoOnFailure() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnFailure").Return("")
	mockCallerGraph.On("GetID").Return("caller-flow")
	calleeFlow := &providers.CompleteFlowDefinition{ID: "flow-1"}
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	calleeGraph.On("GetNode", "ou_creation").Return(s.newRollbackNode(ouCreated, nil), true)
	flowProvider := NewFlowProviderMock(t)
	flowProvider.On("GetFlow", mock.Anything, "flow-1").Return(calleeFlow, nil)
	graphBuilder := NewGraphBuilderInterfaceMock(t)
	graphBuilder.On("GetGraph", mock.Anything, calleeFlow).Return(calleeGraph, nil)

	fe := &flowEngine{flowProvider: flowProvider, graphBuilder: graphBuilder, logger: log.GetLogger()}
	flowStep := &FlowStep{}

	callerErr := &tidcommon.ServiceError{Code: "callee-failed"}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusFailure,
		Error:  callerErr,
	}

	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph,
		rollbacks: []rollbackEntry{ouCreatedEntry}}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, continueExec, svcErr := fe.handleCalleeFailure(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(next)
	s.False(continueExec)
	s.Nil(svcErr)
	s.Equal(providers.FlowStatusError, flowStep.Status)
	s.Equal(callerErr, flowStep.Error)
	s.Nil(ctx.rollbacks)
}

func (s *EngineTestSuite) TestHandleCalleeFailure_WithOnFailure() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)
	mockFailureNode := coremock.NewNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnFailure").Return("failure-node")
	mockCallerGraph.On("GetNode", "failure-node").Return(mockFailureNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}

	callerErr := &tidcommon.ServiceError{Code: "callee-failed"}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusFailure,
		Error:  callerErr,
	}

	rollbacks := []rollbackEntry{ouCreatedEntry}
	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph, rollbacks: rollbacks}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, continueExec, svcErr := fe.handleCalleeFailure(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(svcErr)
	s.True(continueExec)
	s.Equal(mockFailureNode, next)
	s.NotNil(ctx.CurrentNodeResponse)
	s.Equal(common.NodeStatusForward, ctx.CurrentNodeResponse.Status)
	s.Equal(callerErr, ctx.CurrentNodeResponse.Error)
	s.Equal(rollbacks, ctx.rollbacks)
}

func (s *EngineTestSuite) TestHandleCalleeFailure_DeviceGrantRoutesToConfiguredFailureNode() {
	t := s.T()
	callerGraph := coremock.NewGraphInterfaceMock(t)
	callNode := coremock.NewCallNodeInterfaceMock(t)
	failurePrompt := coremock.NewNodeInterfaceMock(t)
	callerGraph.On("GetNode", "call-app").Return(callNode, true)
	callNode.On("GetOnFailure").Return("failure-prompt")
	callerGraph.On("GetNode", "failure-prompt").Return(failurePrompt, true)
	ctx := &EngineContext{Context: context.Background(), Graph: callerGraph,
		FlowType: providers.FlowTypeDeviceGrant, RuntimeData: map[string]string{
			common.RuntimeKeyAuthorizationRequestID: "device-request",
			common.RuntimeKeyCallbackType:           string(providers.GrantTypeDeviceCode),
		}}
	ctx.pushFrame("call-app")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)
	ctx.FlowType = providers.FlowTypeAuthentication
	step := &FlowStep{}
	denied := &tidcommon.ServiceError{Code: "consent-denied"}

	next, continueExecution, err := (&flowEngine{}).handleCalleeFailure(ctx,
		&common.NodeResponse{Status: common.NodeStatusFailure, Error: denied}, step, log.GetLogger())

	s.Nil(err)
	s.True(continueExecution)
	s.Equal(failurePrompt, next)
	s.Nil(step.Error)
}

func (s *EngineTestSuite) TestHandleCalleeFailure_CallNodeNotFound() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallerGraph.On("GetNode", "call-node-1").Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusFailure}

	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, continueExec, svcErr := fe.handleCalleeFailure(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(next)
	s.False(continueExec)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeReturn_FrameUnderflow() {
	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background()}

	next, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(next)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeReturn_EmptyOnSuccess() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnSuccess").Return("")

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)
	ctx.AdditionalData = map[string]string{}

	next, svcErr := fe.handleCalleeReturn(ctx, log.GetLogger())
	s.Nil(next)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeFailure_FrameUnderflow() {
	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusFailure}
	ctx := &EngineContext{Context: context.Background()}

	next, continueExec, svcErr := fe.handleCalleeFailure(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(next)
	s.False(continueExec)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeFailure_CallerResumeNodeNotCallNode() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockNonCallNode := coremock.NewNodeInterfaceMock(t)
	mockCallerGraph.On("GetNode", "call-node-1").Return(mockNonCallNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusFailure}

	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, continueExec, svcErr := fe.handleCalleeFailure(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(next)
	s.False(continueExec)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestHandleCalleeFailure_OnFailureNodeNotFound() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnFailure").Return("missing-node")
	mockCallerGraph.On("GetNode", "missing-node").Return(nil, false)

	fe := &flowEngine{logger: log.GetLogger()}
	flowStep := &FlowStep{}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusFailure}

	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	next, continueExec, svcErr := fe.handleCalleeFailure(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(next)
	s.False(continueExec)
	s.NotNil(svcErr)
}

// --- processNodeResponse with frame stack ---

func (s *EngineTestSuite) TestProcessNodeResponse_CallStatus_DepthExceeded() {
	t := s.T()
	mockCurrentNode := coremock.NewNodeInterfaceMock(t)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), CurrentNode: mockCurrentNode}

	for i := 0; i < maxCallDepth; i++ {
		ctx.pushFrame("call-node-1")
	}

	nodeResp := &common.NodeResponse{
		Status:           common.NodeStatusCall,
		CallTargetFlowID: "target-flow",
	}
	flowStep := &FlowStep{}
	next, continueExec, svcErr := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(next)
	s.False(continueExec)
	s.NotNil(svcErr)
}

func (s *EngineTestSuite) TestProcessNodeResponse_FailureStatus_WithFrameStack() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)
	mockFailureNode := coremock.NewNodeInterfaceMock(t)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnFailure").Return("failure-node")
	mockCallerGraph.On("GetNode", "failure-node").Return(mockFailureNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: mockCallerGraph}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)

	callerErr := &tidcommon.ServiceError{Code: "callee-failed"}
	nodeResp := &common.NodeResponse{
		Status: common.NodeStatusFailure,
		Error:  callerErr,
	}
	flowStep := &FlowStep{}
	next, continueExec, svcErr := fe.processNodeResponse(ctx, nodeResp, flowStep, log.GetLogger())
	s.Nil(svcErr)
	s.True(continueExec)
	s.Equal(mockFailureNode, next)
}

func (s *EngineTestSuite) TestHandleCompletedResponse_EndNodeWithFrameStack() {
	t := s.T()
	mockCallerGraph := coremock.NewGraphInterfaceMock(t)
	mockCallNode := coremock.NewCallNodeInterfaceMock(t)
	mockNextNode := coremock.NewNodeInterfaceMock(t)
	mockEndNode := coremock.NewNodeInterfaceMock(t)
	mockEndNode.On("GetType").Return(common.NodeTypeEnd)

	mockCallerGraph.On("GetNode", "call-node-1").Return(mockCallNode, true)
	mockCallNode.On("GetOnSuccess").Return("next-node")
	mockCallerGraph.On("GetNode", "next-node").Return(mockNextNode, true)

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:     context.Background(),
		Graph:       mockCallerGraph,
		CurrentNode: mockEndNode,
	}
	ctx.pushFrame("call-node-1")
	ctx.Graph = coremock.NewGraphInterfaceMock(t)
	ctx.CurrentNode = mockEndNode
	ctx.AdditionalData = map[string]string{}

	nodeResp := &common.NodeResponse{Status: common.NodeStatusComplete}
	next, svcErr := fe.handleCompletedResponse(ctx, nodeResp, log.GetLogger())
	s.Nil(svcErr)
	s.Equal(mockNextNode, next)
	s.Equal(0, ctx.frameDepth())
}

// setupCapturingObservability returns a mock observability service that records every published
// event, so tests can assert on the data an event carries rather than only that it was published.
func setupCapturingObservability(t *testing.T) (
	*observabilitymock.ObservabilityServiceInterfaceMock, *[]*providers.Event) {
	t.Helper()

	// setupMockObservability is called for its side effect of initializing the server runtime with
	// observability enabled; its mock registers a catch-all PublishEvent that would shadow the
	// capturing expectation below, so a dedicated mock is used here.
	setupMockObservability(t)

	captured := &[]*providers.Event{}
	mockObs := &observabilitymock.ObservabilityServiceInterfaceMock{}
	mockObs.On("IsEnabled").Return(true).Maybe()
	mockObs.
		On("PublishEvent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*captured = append(*captured, args.Get(1).(*providers.Event))
		}).
		Return().Maybe()

	return mockObs, captured
}

const testRequestTraceID = "request-trace-1"

// agentFlowContext returns an engine context for an authentication flow driven by an agent that has
// authenticated a user. The subject is recorded on AuthUser, which is where the authentication
// executors put it — EngineContext.AuthenticatedUser is never written during execution, so a test
// that seeds it would assert against a path production never takes.
func agentFlowContext() *EngineContext {
	ctx := &EngineContext{
		ExecutionID: "flow-exec-1",
		TraceID:     testRequestTraceID,
		FlowType:    providers.FlowTypeAuthentication,
		AppID:       "agent-entity-1",
		Application: providers.Application{
			ID:             "agent-entity-1",
			EntityCategory: providers.EntityCategoryAgent,
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{
					Type:        providers.OAuthInboundAuthType,
					OAuthConfig: &providers.OAuthConfigWithSecret{ClientID: "agent-client-id"},
				},
			},
		},
		ExecutionHistory: make(map[string]*providers.NodeExecutionRecord),
	}
	ctx.AuthUser.SetStateFor("credentials", providers.AuthState{
		EntityReference: &providers.EntityReference{
			EntityID:       "user-123",
			EntityCategory: string(providers.EntityCategoryUser),
			EntityType:     "Person",
		},
	})
	return ctx
}

func TestFlowStartedEvent_ReportsPrincipalAndCorrelation(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	publishFlowStartedEvent(agentFlowContext(), mockObs)

	if len(*captured) != 1 {
		t.Fatalf("expected 1 published event, got %d", len(*captured))
	}
	evt := (*captured)[0]

	if evt.TraceID != testRequestTraceID {
		t.Errorf("TraceID = %q, want the request trace id %q", evt.TraceID, testRequestTraceID)
	}

	assertEventData(t, evt, map[string]interface{}{
		event.DataKey.ActorType:     event.PrincipalTypeAgent,
		event.DataKey.ClientID:      "agent-client-id",
		event.DataKey.EntityID:      "agent-entity-1",
		event.DataKey.CorrelationID: "flow-exec-1",
		event.DataKey.Subject:       "user-123",
		event.DataKey.SubjectType:   event.PrincipalTypeUser,
	})
}

// subjectFlowContext returns a minimal context whose only authenticated subject is the given entity
// reference, isolating the subject fields from the application-side ones.
func subjectFlowContext(ref providers.EntityReference) *EngineContext {
	ctx := &EngineContext{
		ExecutionID:      "flow-exec-3",
		FlowType:         providers.FlowTypeAuthentication,
		AppID:            "app-3",
		ExecutionHistory: make(map[string]*providers.NodeExecutionRecord),
	}
	ctx.AuthUser.SetStateFor("credentials", providers.AuthState{EntityReference: &ref})
	return ctx
}

// The authentication executors record the resolved entity on AuthUser; AuthenticatedUser carries no
// id during execution, so the subject must be read from AuthUser for it to appear at all.
func TestFlowStartedEvent_SubjectComesFromAuthUser(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	publishFlowStartedEvent(subjectFlowContext(providers.EntityReference{
		EntityID:       "user-999",
		EntityCategory: string(providers.EntityCategoryUser),
		EntityType:     "Person",
	}), mockObs)

	assertEventData(t, (*captured)[0], map[string]interface{}{
		event.DataKey.Subject:     "user-999",
		event.DataKey.SubjectType: event.PrincipalTypeUser,
	})
}

// An agent can authenticate through a flow, so the subject category must come from the resolved
// entity reference rather than being assumed to be a user.
func TestFlowStartedEvent_AgentSubjectReportsAgentCategory(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	publishFlowStartedEvent(subjectFlowContext(providers.EntityReference{
		EntityID:       "agent-999",
		EntityCategory: string(providers.EntityCategoryAgent),
	}), mockObs)

	assertEventData(t, (*captured)[0], map[string]interface{}{
		event.DataKey.Subject:     "agent-999",
		event.DataKey.SubjectType: event.PrincipalTypeAgent,
	})
}

func TestFlowStartedEvent_SubjectTypeOmittedWhenCategoryUnknown(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	publishFlowStartedEvent(subjectFlowContext(providers.EntityReference{EntityID: "user-999"}), mockObs)

	evt := (*captured)[0]
	if got, ok := evt.Data[event.DataKey.SubjectType]; ok {
		t.Errorf("subject_type should be omitted when the category is unknown, got %v", got)
	}
	assertEventData(t, evt, map[string]interface{}{event.DataKey.Subject: "user-999"})
}

// The entity vocabulary spells an application "app" while the reported principal type spells it
// "application", matching the token's sub_type claim. The events must carry the claim's spelling.
func TestFlowStartedEvent_ApplicationReportsApplicationActorType(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	ctx := agentFlowContext()
	ctx.Application.EntityCategory = providers.EntityCategoryApp

	publishFlowStartedEvent(ctx, mockObs)

	assertEventData(t, (*captured)[0], map[string]interface{}{
		event.DataKey.ActorType: event.PrincipalTypeApplication,
	})
}

func TestFlowStartedEvent_OmitsUnknownPrincipalAndSubjectFields(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	ctx := &EngineContext{
		ExecutionID:      "flow-exec-2",
		FlowType:         providers.FlowTypeRegistration,
		AppID:            "app-2",
		ExecutionHistory: make(map[string]*providers.NodeExecutionRecord),
	}

	publishFlowStartedEvent(ctx, mockObs)

	evt := (*captured)[0]
	for _, key := range []string{
		event.DataKey.ActorType, event.DataKey.ClientID,
		event.DataKey.Subject, event.DataKey.SubjectType,
	} {
		if _, ok := evt.Data[key]; ok {
			t.Errorf("expected %q to be omitted, got %v", key, evt.Data[key])
		}
	}
	if evt.Data[event.DataKey.CorrelationID] != "flow-exec-2" {
		t.Errorf("correlation_id = %v, want %q", evt.Data[event.DataKey.CorrelationID], "flow-exec-2")
	}
}

func TestNodeExecutionStartedEvent_ReportsSubjectAndPrincipal(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	node := coremock.NewNodeInterfaceMock(t)
	node.On("GetID").Return("node-1")
	node.On("GetType").Return(common.NodeTypeTaskExecution)

	publishNodeExecutionStartedEvent(agentFlowContext(), node, mockObs)

	if evt := (*captured)[0]; evt.TraceID != testRequestTraceID {
		t.Errorf("TraceID = %q, want the request trace id %q", evt.TraceID, testRequestTraceID)
	}
	assertEventData(t, (*captured)[0], map[string]interface{}{
		event.DataKey.ActorType:     string(providers.EntityCategoryAgent),
		event.DataKey.ClientID:      "agent-client-id",
		event.DataKey.CorrelationID: "flow-exec-1",
		event.DataKey.Subject:       "user-123",
		event.DataKey.SubjectType:   string(providers.EntityCategoryUser),
	})
}

// The engine merges a node's AuthUser into the context only after the node-completed event is
// published, so the node that authenticates the subject must report it from its own response.
// Otherwise the subject first appears one node later and the authenticating node's event — the one an
// auditor reads to see who authenticated — carries none.
func TestNodeExecutionCompletedEvent_SubjectComesFromTheNodeResponse(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	node := coremock.NewNodeInterfaceMock(t)
	node.On("GetID").Return("credentials_auth")
	node.On("GetType").Return(common.NodeTypeTaskExecution)

	// The context has no subject yet, exactly as during the authenticating node's own completion.
	ctx := &EngineContext{
		ExecutionID:      "flow-exec-4",
		FlowType:         providers.FlowTypeAuthentication,
		AppID:            "app-4",
		ExecutionHistory: make(map[string]*providers.NodeExecutionRecord),
	}
	recordNodeExecution(ctx, node, &common.NodeResponse{Status: common.NodeStatusComplete}, nil, 0, 1)

	nodeResp := &common.NodeResponse{Status: common.NodeStatusComplete}
	nodeResp.AuthUser.SetStateFor("credentials", providers.AuthState{
		EntityReference: &providers.EntityReference{
			EntityID:       "user-777",
			EntityCategory: string(providers.EntityCategoryUser),
		},
	})

	publishNodeExecutionCompletedEvent(ctx, node, nodeResp, nil, 0, 1, mockObs)

	assertEventData(t, (*captured)[0], map[string]interface{}{
		event.DataKey.NodeID:      "credentials_auth",
		event.DataKey.Subject:     "user-777",
		event.DataKey.SubjectType: event.PrincipalTypeUser,
	})
}

func TestFlowCompletedEvent_ReportsPrincipalAndCorrelation(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	publishFlowCompletedEvent(agentFlowContext(), 0, 5, mockObs)

	assertEventData(t, (*captured)[0], map[string]interface{}{
		event.DataKey.ActorType:     string(providers.EntityCategoryAgent),
		event.DataKey.CorrelationID: "flow-exec-1",
		event.DataKey.Subject:       "user-123",
	})
}

func TestFlowFailedEvent_CarriesTheRequestTrace(t *testing.T) {
	mockObs, captured := setupCapturingObservability(t)
	defer config.ResetServerRuntime()

	publishFlowFailedEvent(agentFlowContext(), nil, 0, 5, mockObs)

	evt := (*captured)[0]
	if evt.TraceID != testRequestTraceID {
		t.Errorf("TraceID = %q, want the request trace id %q", evt.TraceID, testRequestTraceID)
	}
	assertEventData(t, evt, map[string]interface{}{
		event.DataKey.ActorType:     string(providers.EntityCategoryAgent),
		event.DataKey.CorrelationID: "flow-exec-1",
	})
}

// assertEventData checks that the event carries each expected key with the expected value.
func assertEventData(t *testing.T, evt *providers.Event, want map[string]interface{}) {
	t.Helper()

	for key, wantValue := range want {
		got, ok := evt.Data[key]
		if !ok {
			t.Errorf("event data is missing key %q", key)
			continue
		}
		if got != wantValue {
			t.Errorf("event data %q = %v, want %v", key, got, wantValue)
		}
	}
}

func (s *EngineTestSuite) variablesNodeAndResponse() (core.NodeInterface, *common.NodeResponse) {
	factory, _ := core.Initialize(cache.Initialize(engineconfig.CacheConfig{}, "test-deployment"))
	properties, err := core.PropertiesFor([]providers.VariableDefinition{
		{Identifier: "supportEmail", Type: providers.InputTypeEmail, DefaultValue: "support@example.com"},
		{Identifier: "otp", Type: providers.InputTypeNumber, DefaultValue: 120.0},
	})
	s.Require().NoError(err)
	node, err := factory.CreateNode("vars", string(common.NodeTypeVariables), properties, false, false)
	s.Require().NoError(err)
	resp, svcErr := node.Execute(&providers.NodeContext{Context: context.Background(), ExecutionID: "e"})
	s.Require().Nil(svcErr)
	return node, resp
}

func (s *EngineTestSuite) unsetConnectionNodeAndResponse() (core.NodeInterface, *common.NodeResponse) {
	factory, _ := core.Initialize(cache.Initialize(engineconfig.CacheConfig{}, "test-deployment"))
	properties, err := core.PropertiesFor([]providers.VariableDefinition{
		{Identifier: "social", Type: providers.InputTypeConnectionSelect, Category: "IDENTITY_PROVIDER",
			DefaultValue: ""},
	})
	s.Require().NoError(err)
	node, err := factory.CreateNode("vars", string(common.NodeTypeVariables), properties, false, false)
	s.Require().NoError(err)
	resp, svcErr := node.Execute(&providers.NodeContext{Context: context.Background(), ExecutionID: "e"})
	s.Require().Nil(svcErr)
	return node, resp
}

func (s *EngineTestSuite) TestApplyVariableValues_StopsWhenAConnectionIsStillNotSet() {
	t := s.T()
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetID").Return("flow-1")
	app := providers.Application{ID: "app-1", OUID: "ou-parent"}

	s.Run("the unit set none", func() {
		node, resp := s.unsetConnectionNodeAndResponse()
		values := newVariableValueProviderMock(t)
		values.EXPECT().GetEffectiveVariableValues(mock.Anything, "flow-1", app, "ou-child").
			Return(map[string]string{}, nil)
		fe := &flowEngine{variableValuesProvider: values, logger: log.GetLogger()}
		ctx := &EngineContext{Context: context.Background(), Graph: graph, Application: app,
			RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-child"}}

		s.Equal(&ErrorFlowConnectionNotSet, fe.applyVariableValues(ctx, node, resp, fe.logger))
	})

	s.Run("the node routes to its onFailure node", func() {
		node, resp := s.unsetConnectionNodeAndResponse()
		node.(core.VariablesNodeInterface).SetOnFailure("retry-prompt")
		values := newVariableValueProviderMock(t)
		values.EXPECT().GetEffectiveVariableValues(mock.Anything, "flow-1", app, "ou-child").
			Return(map[string]string{}, nil)
		fe := &flowEngine{variableValuesProvider: values, logger: log.GetLogger()}
		resolver := coremock.NewExecutorBackedNodeInterfaceMock(t)
		resolver.On("GetExecutorName").Return(executormeta.ExecutorNameOUResolver)
		resolver.On("GetInputs").Return([]providers.Input{{Identifier: "orgHandle"}})
		other := coremock.NewExecutorBackedNodeInterfaceMock(t)
		other.On("GetExecutorName").Return("BasicAuthExecutor")
		nodesGraph := coremock.NewGraphInterfaceMock(t)
		nodesGraph.On("GetID").Return("flow-1")
		nodesGraph.On("GetNodes").Return(map[string]core.NodeInterface{"resolve": resolver, "login": other})
		ctx := &EngineContext{Context: context.Background(), Graph: nodesGraph, Application: app,
			RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-child"},
			UserInputs: map[string]string{
				"ouHandle": "child-ou", "orgHandle": "child-ou", "username": "alice"}}

		s.Nil(fe.applyVariableValues(ctx, node, resp, fe.logger))
		s.Equal(map[string]string{"username": "alice"}, ctx.UserInputs)
		s.NotContains(ctx.RuntimeData, common.RuntimeKeyOUID)
		s.Equal(common.NodeStatusForward, resp.Status)
		s.Equal("retry-prompt", resp.NextNodeID)
		s.Equal(&ErrorFlowConnectionNotSet, resp.Error)
		s.Contains(resp.RuntimeData["failureReasonJSON"], ErrorFlowConnectionNotSet.Code)
	})

	s.Run("an organization unit fixed before the flow stays when the node routes to its onFailure node", func() {
		node, resp := s.unsetConnectionNodeAndResponse()
		node.(core.VariablesNodeInterface).SetOnFailure("retry-prompt")
		values := newVariableValueProviderMock(t)
		values.EXPECT().GetEffectiveVariableValues(mock.Anything, "flow-1", app, "ou-child").
			Return(map[string]string{}, nil)
		fe := &flowEngine{variableValuesProvider: values, logger: log.GetLogger()}
		emptyGraph := coremock.NewGraphInterfaceMock(t)
		emptyGraph.On("GetID").Return("flow-1")
		emptyGraph.On("GetNodes").Return(map[string]core.NodeInterface{})
		ctx := &EngineContext{Context: context.Background(), Graph: emptyGraph, Application: app,
			RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-child", common.RuntimeKeyOUFixed: "true"}}

		s.Nil(fe.applyVariableValues(ctx, node, resp, fe.logger))
		s.Equal("ou-child", ctx.RuntimeData[common.RuntimeKeyOUID])
	})

	s.Run("an engine with no values to apply", func() {
		node, resp := s.unsetConnectionNodeAndResponse()
		fe := &flowEngine{logger: log.GetLogger()}
		ctx := &EngineContext{Context: context.Background(), Graph: graph, Application: app,
			RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-child"}}

		s.Equal(&ErrorFlowConnectionNotSet, fe.applyVariableValues(ctx, node, resp, fe.logger))
	})

	s.Run("the unit set its own", func() {
		node, resp := s.unsetConnectionNodeAndResponse()
		values := newVariableValueProviderMock(t)
		values.EXPECT().GetEffectiveVariableValues(mock.Anything, "flow-1", app, "ou-child").
			Return(map[string]string{"social": "c-child"}, nil)
		fe := &flowEngine{variableValuesProvider: values, logger: log.GetLogger()}
		ctx := &EngineContext{Context: context.Background(), Graph: graph, Application: app,
			RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-child"}}

		s.Nil(fe.applyVariableValues(ctx, node, resp, fe.logger))
		s.Equal(`"c-child"`, resp.RuntimeData["var.social"])
	})
}

func (s *EngineTestSuite) TestApplyVariableValues_UsesTheValuesOfTheUnitAPromptPicked() {
	t := s.T()
	node, resp := s.variablesNodeAndResponse()
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetID").Return("flow-1")
	app := providers.Application{ID: "app-1", OUID: "ou-parent"}
	values := newVariableValueProviderMock(t)
	values.EXPECT().GetEffectiveVariableValues(mock.Anything, "flow-1", app, "ou-picked").
		Return(map[string]string{"otp": "60"}, nil)
	fe := &flowEngine{variableValuesProvider: values, logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: graph, Application: app,
		RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-picked"}}

	svcErr := fe.applyVariableValues(ctx, node, resp, fe.logger)

	s.Nil(svcErr)
	s.Equal("60", resp.RuntimeData["var.otp"])
	s.Equal(`"support@example.com"`, resp.RuntimeData["var.supportEmail"])
}

func (s *EngineTestSuite) TestApplyVariableValues_LeavesTheDefaultsWhenThereIsNothingToApply() {
	t := s.T()
	node, resp := s.variablesNodeAndResponse()
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetID").Return("flow-1").Maybe()
	app := providers.Application{ID: "app-1", OUID: "ou-owner"}

	cases := map[string]struct {
		engine *flowEngine
		picked string
	}{
		"no provider": {&flowEngine{logger: log.GetLogger()}, "ou-child"},
		// The owner of the application is not a unit to resolve for: the mock has no expectation, so the test fails
		// if the values are asked for.
		"no unit picked": {
			&flowEngine{variableValuesProvider: newVariableValueProviderMock(t), logger: log.GetLogger()}, "",
		},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			ctx := &EngineContext{Context: context.Background(), Graph: graph, Application: app,
				RuntimeData: map[string]string{common.RuntimeKeyOUID: tc.picked}}

			s.Nil(tc.engine.applyVariableValues(ctx, node, resp, tc.engine.logger))
			s.Equal("120", resp.RuntimeData["var.otp"])
		})
	}
}

func (s *EngineTestSuite) TestApplyVariableValues_IgnoresOtherNodes() {
	t := s.T()
	other := coremock.NewNodeInterfaceMock(t)
	other.On("GetType").Return(common.NodeTypeTaskExecution)
	// The mock has no expectation, so the test fails if the values are asked for.
	fe := &flowEngine{variableValuesProvider: newVariableValueProviderMock(t), logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Application: providers.Application{OUID: "ou-child"},
		RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-child"}}

	s.Nil(fe.applyVariableValues(ctx, other, &common.NodeResponse{}, fe.logger))
}

func (s *EngineTestSuite) TestApplyVariableValues_FailsWhenTheValuesCannotBeRead() {
	t := s.T()
	node, resp := s.variablesNodeAndResponse()
	graph := coremock.NewGraphInterfaceMock(t)
	graph.On("GetID").Return("flow-1")
	app := providers.Application{ID: "app-1", OUID: "ou-parent"}
	values := newVariableValueProviderMock(t)
	values.EXPECT().GetEffectiveVariableValues(mock.Anything, "flow-1", app, "ou-picked").
		Return(nil, &tidcommon.InternalServerError)
	fe := &flowEngine{variableValuesProvider: values, logger: log.GetLogger()}
	ctx := &EngineContext{Context: context.Background(), Graph: graph, Application: app,
		RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-picked"}}

	svcErr := fe.applyVariableValues(ctx, node, resp, fe.logger)

	s.Equal(&tidcommon.InternalServerError, svcErr)
	s.Equal("120", resp.RuntimeData["var.otp"],
		"the owner's default is not used in place of a value that cannot be read")
}

func (s *EngineTestSuite) TestNewFlowEngine_UsesTheVariableValuesItIsGiven() {
	values := newVariableValueProviderMock(s.T())
	engine := newFlowEngine(nil, nil, nil, NewFlowProviderMock(s.T()), nil, values).(*flowEngine)
	s.Same(values, engine.variableValuesProvider)

	s.Nil(newFlowEngine(nil, nil, nil, NewFlowProviderMock(s.T()), nil, nil).(*flowEngine).
		variableValuesProvider, "an engine given none leaves every flow on the owner's defaults")
}

// captureStepContext runs a node whose condition skips it and returns the context the engine built
// for the step.
func (s *EngineTestSuite) captureStepContext(ctx *EngineContext) context.Context {
	node := coremock.NewNodeInterfaceMock(s.T())
	node.On("GetID").Return("node-1").Maybe()
	node.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	node.On("GetCondition").Return(nil).Maybe()
	var stepCtx context.Context
	node.On("ShouldExecute", mock.Anything).Run(func(args mock.Arguments) {
		stepCtx = args.Get(0).(*providers.NodeContext).Context
	}).Return(false)
	ctx.CurrentNode = node
	if ctx.Context == nil {
		ctx.Context = context.Background()
	}

	fe := &flowEngine{logger: log.GetLogger()}
	_, _, _ = fe.executeNodePackage(ctx, node, &FlowStep{}, 0)
	s.NotNil(stepCtx)
	return stepCtx
}

func (s *EngineTestSuite) TestStepContext_CarriesSignInBoundaryOnlyWhenBounded() {
	bounded := &EngineContext{AppID: "app-1", SignInBounded: true, RuntimeData: map[string]string{}}
	boundary, ok := authnprovidercm.SignInBoundaryFrom(s.captureStepContext(bounded))
	s.True(ok)
	s.Equal(authnprovidercm.SignInBoundary{ApplicationID: "app-1"}, boundary)

	unbounded := &EngineContext{AppID: "app-1", RuntimeData: map[string]string{}}
	_, ok = authnprovidercm.SignInBoundaryFrom(s.captureStepContext(unbounded))
	s.False(ok)
}

func (s *EngineTestSuite) TestStepContext_SignInBoundaryFollowsRuntimeOUID() {
	ctx := &EngineContext{AppID: "app-1", SignInBounded: true, RuntimeData: map[string]string{}}
	boundary, _ := authnprovidercm.SignInBoundaryFrom(s.captureStepContext(ctx))
	s.Empty(boundary.OUID)

	ctx.RuntimeData[common.RuntimeKeyOUID] = "ou-7"
	boundary, ok := authnprovidercm.SignInBoundaryFrom(s.captureStepContext(ctx))
	s.True(ok)
	s.Equal(authnprovidercm.SignInBoundary{OUID: "ou-7", ApplicationID: "app-1"}, boundary)
}

// The subject an earlier step signed in rides on the boundary of the next step.
func (s *EngineTestSuite) TestStepContext_SignInBoundaryCarriesTheSignedInSubject() {
	ctx := &EngineContext{AppID: "app-1", SignInBounded: true, RuntimeData: map[string]string{}}
	boundary, _ := authnprovidercm.SignInBoundaryFrom(s.captureStepContext(ctx))
	s.Empty(boundary.EntityID)

	ctx.AuthUser = signedInAuthUser()
	boundary, ok := authnprovidercm.SignInBoundaryFrom(s.captureStepContext(ctx))
	s.True(ok)
	s.Equal(authnprovidercm.SignInBoundary{ApplicationID: "app-1", EntityID: signedInUserID}, boundary)
}

// An organization unit a node returns, such as the one a reused session follows, bounds the next step.
func (s *EngineTestSuite) TestStepContext_SignInBoundaryFollowsAnOUIDTheLastNodeSet() {
	ctx := &EngineContext{AppID: "app-1", SignInBounded: true, RuntimeData: map[string]string{}}
	fe := &flowEngine{logger: log.GetLogger()}

	fe.updateContextWithNodeResponse(ctx, &common.NodeResponse{
		Status:      common.NodeStatusComplete,
		RuntimeData: map[string]string{common.RuntimeKeyOUID: "ou-last"},
	})

	boundary, ok := authnprovidercm.SignInBoundaryFrom(s.captureStepContext(ctx))
	s.True(ok)
	s.Equal(authnprovidercm.SignInBoundary{OUID: "ou-last", ApplicationID: "app-1"}, boundary)
}

// switchToCallee builds a caller with the given boundedness, switches it to a callee of calleeType and
// returns the context.
func (s *EngineTestSuite) switchToCallee(callerBounded bool, calleeType providers.FlowType) *EngineContext {
	t := s.T()
	mockCallNode := coremock.NewNodeInterfaceMock(t)
	mockCallNode.On("GetID").Return("call_node").Maybe()
	mockStartNode := coremock.NewNodeInterfaceMock(t)
	mockStartNode.On("GetID").Return("start").Maybe()
	mockCalleeGraph := coremock.NewGraphInterfaceMock(t)
	mockCalleeGraph.On("GetType").Return(calleeType).Maybe()
	mockCalleeGraph.On("GetStartNode").Return(mockStartNode, nil).Maybe()

	fe := &flowEngine{logger: log.GetLogger()}
	ctx := &EngineContext{
		Context:       context.Background(),
		CurrentNode:   mockCallNode,
		FlowType:      providers.FlowTypeAuthentication,
		SignInBounded: callerBounded,
	}
	_, svcErr := fe.switchContextToCallee(ctx, &common.NodeResponse{}, mockCalleeGraph, calleeType, 1,
		log.GetLogger())
	s.Nil(svcErr)
	return ctx
}

func (s *EngineTestSuite) TestSwitchContextToCallee_BoundedSignInCallingRegistrationRunsUnbounded() {
	ctx := s.switchToCallee(true, providers.FlowTypeRegistration)
	s.False(ctx.SignInBounded)

	ctx.popFrame()
	s.True(ctx.SignInBounded)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_SignInCallingAuthenticationIsBounded() {
	ctx := s.switchToCallee(true, providers.FlowTypeAuthentication)
	s.True(ctx.SignInBounded)

	ctx.popFrame()
	s.True(ctx.SignInBounded)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_UnboundedCallerCallingAuthenticationRunsUnbounded() {
	ctx := s.switchToCallee(false, providers.FlowTypeAuthentication)
	s.False(ctx.SignInBounded)

	ctx.popFrame()
	s.False(ctx.SignInBounded)
}

const (
	calleeAppID   = "callee-app"
	calleeAppOUID = "callee-app-ou"
)

// signedInUserID is the user signedInAuthUser holds.
const signedInUserID = "user-1"

// signedInAuthUser is a user the default provider signed in and resolved.
func signedInAuthUser() providers.AuthUser {
	var authUser providers.AuthUser
	authUser.SetStateFor("default", providers.AuthState{
		EntityReference: &providers.EntityReference{EntityID: signedInUserID, EntityCategory: "user"},
		Attributes:      &providers.AttributesResponse{},
	})
	return authUser
}

// signInCallee is a bounded sign-in caller of calleeAppID that has called a sign-in flow.
type signInCallee struct {
	engine      *flowEngine
	ctx         *EngineContext
	callerGraph *coremock.GraphInterfaceMock
	callNode    *coremock.CallNodeInterfaceMock
	onSuccess   *coremock.NodeInterfaceMock
}

// callSignIn switches the bounded sign-in caller into a sign-in callee.
func (s *EngineTestSuite) callSignIn() *signInCallee {
	t := s.T()
	c := &signInCallee{
		callerGraph: coremock.NewGraphInterfaceMock(t),
		callNode:    coremock.NewCallNodeInterfaceMock(t),
		onSuccess:   coremock.NewNodeInterfaceMock(t),
	}
	c.callNode.On("GetID").Return("sign-in-call").Maybe()
	c.callerGraph.On("GetNode", "sign-in-call").Return(c.callNode, true).Maybe()
	c.callNode.On("GetOnSuccess").Return("after-sign-in").Maybe()
	c.callerGraph.On("GetNode", "after-sign-in").Return(c.onSuccess, true).Maybe()
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	calleeGraph.On("GetType").Return(providers.FlowTypeAuthentication)
	calleeGraph.On("GetStartNode").Return(coremock.NewNodeInterfaceMock(t), nil)

	c.engine = &flowEngine{logger: log.GetLogger()}
	c.ctx = &EngineContext{
		Context:       context.Background(),
		AppID:         calleeAppID,
		Application:   providers.Application{ID: calleeAppID, OUID: calleeAppOUID},
		FlowType:      providers.FlowTypeAuthentication,
		SignInBounded: true,
		Graph:         c.callerGraph,
		CurrentNode:   c.callNode,
		RuntimeData:   map[string]string{},
		AuthUser:      signedInAuthUser(),
	}
	_, svcErr := c.engine.switchContextToCallee(c.ctx, &common.NodeResponse{}, calleeGraph,
		providers.FlowTypeAuthentication, 1, log.GetLogger())
	s.Require().Nil(svcErr)
	s.Require().True(c.ctx.SignInBounded)
	return c
}

// end runs the callee's END node after the callee signed the user in with an assertion and a session handle.
func (c *signInCallee) end(t *testing.T) (core.NodeInterface, bool, *FlowStep, *tidcommon.ServiceError) {
	endNode := coremock.NewNodeInterfaceMock(t)
	endNode.On("GetType").Return(common.NodeTypeEnd)
	c.ctx.CurrentNode = endNode
	c.ctx.Assertion = "callee-assertion"
	step := &FlowStep{SSOHandleOut: "callee-handle", SSOFlowID: "sign-in-flow"}
	next, cont, svcErr := c.engine.processNodeResponse(c.ctx,
		&common.NodeResponse{Status: common.NodeStatusComplete}, step, log.GetLogger())
	return next, cont, step, svcErr
}

// calleeOf switches a caller of calleeAppID with the given type, boundedness and ouId into a callee of calleeType.
func (s *EngineTestSuite) calleeOf(callerType providers.FlowType, callerBounded bool, callerOUID string,
	calleeType providers.FlowType) *EngineContext {
	runtimeData := map[string]string{}
	if callerOUID != "" {
		runtimeData[common.RuntimeKeyOUID] = callerOUID
	}
	return s.calleeWithRuntimeData(callerType, callerBounded, runtimeData, calleeType)
}

// calleeWithRuntimeData is calleeOf for a caller holding the given runtime data.
func (s *EngineTestSuite) calleeWithRuntimeData(callerType providers.FlowType, callerBounded bool,
	runtimeData map[string]string, calleeType providers.FlowType) *EngineContext {
	t := s.T()
	callNode := coremock.NewNodeInterfaceMock(t)
	callNode.On("GetID").Return("call").Maybe()
	calleeGraph := coremock.NewGraphInterfaceMock(t)
	calleeGraph.On("GetType").Return(calleeType)
	calleeGraph.On("GetStartNode").Return(coremock.NewNodeInterfaceMock(t), nil)
	ctx := &EngineContext{
		Context:       context.Background(),
		AppID:         calleeAppID,
		Application:   providers.Application{ID: calleeAppID, OUID: calleeAppOUID},
		FlowType:      callerType,
		SignInBounded: callerBounded,
		CurrentNode:   callNode,
		RuntimeData:   runtimeData,
	}
	fe := &flowEngine{logger: log.GetLogger()}
	_, svcErr := fe.switchContextToCallee(ctx, &common.NodeResponse{}, calleeGraph, calleeType, 1, log.GetLogger())
	s.Require().Nil(svcErr)
	return ctx
}

func (s *EngineTestSuite) TestSwitchContextToCallee_SignInCalleeKeepsTheOUItsSignInCallerDecided() {
	ctx := s.calleeOf(providers.FlowTypeAuthentication, true, "caller-ou", providers.FlowTypeAuthentication)

	s.True(ctx.SignInBounded)
	s.Equal("caller-ou", ctx.RuntimeData[common.RuntimeKeyOUID])

	ctx.popFrame()
	s.Equal("caller-ou", ctx.RuntimeData[common.RuntimeKeyOUID])
}

func (s *EngineTestSuite) TestSwitchContextToCallee_SignInCalleeKeepsTheOUFixedMarkOfItsCaller() {
	ctx := s.calleeWithRuntimeData(providers.FlowTypeAuthentication, true,
		map[string]string{common.RuntimeKeyOUID: "caller-ou", common.RuntimeKeyOUFixed: "true"},
		providers.FlowTypeAuthentication)

	s.Equal("caller-ou", ctx.RuntimeData[common.RuntimeKeyOUID])
	s.Equal("true", ctx.RuntimeData[common.RuntimeKeyOUFixed])

	ctx.popFrame()
	s.Equal("true", ctx.RuntimeData[common.RuntimeKeyOUFixed])
}

func (s *EngineTestSuite) TestSwitchContextToCallee_SignInCalleeOfACallerThatPickedItsOUHasNoFixedMark() {
	ctx := s.calleeOf(providers.FlowTypeAuthentication, true, "caller-ou", providers.FlowTypeAuthentication)

	s.NotContains(ctx.RuntimeData, common.RuntimeKeyOUFixed)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_SignInCallerWithoutAnOUPassesNone() {
	ctx := s.calleeOf(providers.FlowTypeAuthentication, true, "", providers.FlowTypeAuthentication)

	s.True(ctx.SignInBounded)
	s.NotContains(ctx.RuntimeData, common.RuntimeKeyOUID)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_RegistrationCallerCallingSignInRunsUnboundedWithoutItsOU() {
	ctx := s.calleeOf(providers.FlowTypeRegistration, false, "target-ou", providers.FlowTypeAuthentication)

	s.False(ctx.SignInBounded)
	s.NotContains(ctx.RuntimeData, common.RuntimeKeyOUID)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_SignInCallersOUDoesNotBindANonSignInCallee() {
	ctx := s.calleeOf(providers.FlowTypeAuthentication, true, "caller-ou", providers.FlowTypeRegistration)

	s.False(ctx.SignInBounded)
	s.NotContains(ctx.RuntimeData, common.RuntimeKeyOUID)
}

// refuseAtAssertion fails the callee's assertion node with refusal after the callee signed the user in with an
// assertion and a session handle.
func (c *signInCallee) refuseAtAssertion(t *testing.T, refusal *tidcommon.ServiceError) (
	core.NodeInterface, bool, *FlowStep, *tidcommon.ServiceError) {
	c.ctx.CurrentNode = coremock.NewNodeInterfaceMock(t)
	c.ctx.Assertion = "callee-assertion"
	step := &FlowStep{SSOHandleOut: "callee-handle", SSOFlowID: "sign-in-flow"}
	next, cont, svcErr := c.engine.processNodeResponse(c.ctx,
		&common.NodeResponse{Status: common.NodeStatusFailure, Error: refusal}, step, log.GetLogger())
	return next, cont, step, svcErr
}

// signInBoundaryRefusals are the errors a node refuses a sign-in for its organization unit boundary with.
var signInBoundaryRefusals = []*tidcommon.ServiceError{
	&executor.ErrOrganizationNotResolved,
	&executor.ErrNoAccessToApplication,
}

// A sign-in callee that ends returns to the caller's onSuccess with its user, assertion and handle, without the
// OU provider being asked about its organization unit.
func (s *EngineTestSuite) TestProcessNodeResponse_SignInCalleeReturnsWithoutABoundaryCheck() {
	c := s.callSignIn()

	next, cont, step, svcErr := c.end(s.T())

	s.Nil(svcErr)
	s.True(cont)
	s.Equal(c.onSuccess, next)
	s.Equal(0, c.ctx.frameDepth())
	s.True(c.ctx.AuthUser.IsAuthenticated())
	s.Equal("callee-assertion", c.ctx.Assertion)
	s.Equal("callee-handle", step.SSOHandleOut)
	s.Empty(step.Status)
}

// A sign-in refused after its Session node minted a session handle ends in error with no user, assertion or handle,
// so the client is handed no session.
func (s *EngineTestSuite) TestProcessNodeResponse_RefusedSignInDropsItsUserAndSessionHandle() {
	for _, refusal := range signInBoundaryRefusals {
		s.Run(refusal.Code, func() {
			t := s.T()
			sessionNode := coremock.NewNodeInterfaceMock(t)
			assertNode := coremock.NewNodeInterfaceMock(t)
			assertNode.On("GetID").Return("auth_assert").Maybe()
			graph := coremock.NewGraphInterfaceMock(t)
			graph.On("GetID").Return("sign-in-flow").Maybe()
			graph.On("GetNode", "auth_assert").Return(assertNode, true)
			fe := &flowEngine{logger: log.GetLogger()}
			ctx := &EngineContext{
				Context:       context.Background(),
				FlowType:      providers.FlowTypeAuthentication,
				SignInBounded: true,
				Graph:         graph,
				CurrentNode:   sessionNode,
				AuthUser:      signedInAuthUser(),
			}
			step := &FlowStep{}

			next, cont, svcErr := fe.processNodeResponse(ctx, &common.NodeResponse{
				Status:     common.NodeStatusComplete,
				NextNodeID: "auth_assert",
				EngineData: map[string]string{
					common.RuntimeKeySSOSessionHandle:    "minted-handle",
					common.RuntimeKeySSOSessionExpiresAt: "1700028800",
				},
			}, step, log.GetLogger())
			s.Require().Nil(svcErr)
			s.Require().True(cont)
			s.Require().Equal(assertNode, next)
			s.Require().Equal("minted-handle", step.SSOHandleOut)
			s.Require().False(step.SSOHandleExpiresAt.IsZero())

			next, cont, svcErr = fe.processNodeResponse(ctx,
				&common.NodeResponse{Status: common.NodeStatusFailure, Error: refusal}, step, log.GetLogger())

			s.Nil(svcErr)
			s.False(cont)
			s.Nil(next)
			s.Equal(providers.FlowStatusError, step.Status)
			s.Equal(refusal, step.Error)
			s.Empty(step.Assertion)
			s.Empty(step.SSOHandleOut)
			s.Empty(step.SSOFlowID)
			s.True(step.SSOHandleExpiresAt.IsZero())
			s.False(ctx.AuthUser.IsAuthenticated())
			s.Empty(ctx.Assertion)
		})
	}
}

// A sign-in callee refused at its assertion node fails to its caller like any failed callee, with no user,
// assertion or handle.
func (s *EngineTestSuite) TestProcessNodeResponse_RefusedSignInCalleeTakesTheFailurePath() {
	for _, refusal := range signInBoundaryRefusals {
		s.Run(refusal.Code+" with an onFailure route", func() {
			c := s.callSignIn()
			failed := coremock.NewNodeInterfaceMock(s.T())
			c.callNode.On("GetOnFailure").Return("sign-in-failed")
			c.callerGraph.On("GetNode", "sign-in-failed").Return(failed, true)

			next, cont, step, svcErr := c.refuseAtAssertion(s.T(), refusal)

			s.Nil(svcErr)
			s.True(cont)
			s.Equal(failed, next)
			s.Require().NotNil(c.ctx.CurrentNodeResponse)
			s.Equal(refusal, c.ctx.CurrentNodeResponse.Error)
			s.Equal(0, c.ctx.frameDepth())
			s.True(c.ctx.SignInBounded)
			s.False(c.ctx.AuthUser.IsAuthenticated())
			s.Empty(c.ctx.Assertion)
			s.Empty(step.SSOHandleOut)
			s.Empty(step.SSOFlowID)
		})

		s.Run(refusal.Code+" without an onFailure route", func() {
			c := s.callSignIn()
			c.callNode.On("GetOnFailure").Return("")

			next, cont, step, svcErr := c.refuseAtAssertion(s.T(), refusal)

			s.Nil(svcErr)
			s.False(cont)
			s.Nil(next)
			s.Equal(providers.FlowStatusError, step.Status)
			s.Equal(refusal, step.Error)
			s.Empty(c.ctx.Assertion)
			s.Empty(step.SSOHandleOut)
		})
	}
}

// The caller's onFailure route after a sign-in callee refused at its assertion node sees no signed-in user.
func (s *EngineTestSuite) TestProcessNodeResponse_RefusedSignInCalleeLeavesNoUserForTheFailureRoute() {
	c := s.callSignIn()
	assertNode := coremock.NewNodeInterfaceMock(s.T())
	assertNode.On("GetID").Return("assert-after-failure")
	assertNode.On("GetType").Return(common.NodeTypeTaskExecution)
	assertNode.On("GetCondition").Return(nil)
	var seen *providers.AuthUser
	assertNode.On("ShouldExecute", mock.Anything).Run(func(args mock.Arguments) {
		authUser := args.Get(0).(*providers.NodeContext).AuthUser
		seen = &authUser
	}).Return(false)
	c.callNode.On("GetOnFailure").Return("assert-after-failure")
	c.callerGraph.On("GetNode", "assert-after-failure").Return(assertNode, true)
	c.callerGraph.On("GetID").Return("sign-in-flow")
	s.Require().True(c.ctx.AuthUser.IsAuthenticated())

	next, cont, step, svcErr := c.refuseAtAssertion(s.T(), &executor.ErrNoAccessToApplication)
	s.Require().Nil(svcErr)
	s.Require().True(cont)
	s.Require().Equal(assertNode, next)
	_, _, _ = c.engine.executeNodePackage(c.ctx, assertNode, step, 0)

	s.Require().NotNil(seen)
	s.False(seen.IsAuthenticated())
	s.Empty(seen.ProviderNames())
	s.Empty(c.ctx.Assertion)
}

func (s *EngineTestSuite) TestSwitchContextToCallee_CarriesTheUserARequestNames() {
	ctx := s.calleeWithRuntimeData(providers.FlowTypeCIBA, false,
		map[string]string{common.RuntimeKeyRequestedSubjectID: "user-123", "other": "kept in the caller"},
		providers.FlowTypeAuthentication)

	s.Equal("user-123", ctx.RuntimeData[common.RuntimeKeyRequestedSubjectID])
	s.NotContains(ctx.RuntimeData, "other")

	ctx.popFrame()
	s.Equal("user-123", ctx.RuntimeData[common.RuntimeKeyRequestedSubjectID])
	s.Equal("kept in the caller", ctx.RuntimeData["other"])
}

func (s *EngineTestSuite) TestSwitchContextToCallee_RequestNamingNoUserCarriesNone() {
	ctx := s.calleeWithRuntimeData(providers.FlowTypeCIBA, false, map[string]string{"other": "x"},
		providers.FlowTypeAuthentication)

	s.NotContains(ctx.RuntimeData, common.RuntimeKeyRequestedSubjectID)
}

// selfFlowAuthUser is an AuthUser whose sign-in resolved the given user.
func selfFlowAuthUser(userID string) providers.AuthUser {
	var authUser providers.AuthUser
	authUser.SetStateFor("default", providers.AuthState{
		EntityReference: &providers.EntityReference{EntityID: userID,
			EntityCategory: string(providers.EntityCategoryUser)},
		Attributes: &providers.AttributesResponse{}})
	return authUser
}

// A self flow acts only for its bound user: a node that authenticates or resolves anyone else fails with the
// authentication failure and changes nothing; other flows and the bound user pass unchanged.
func (s *EngineTestSuite) TestRefuseAnotherSelfSubject() {
	twoStates := selfFlowAuthUser("u1")
	twoStates.SetStateFor("other", providers.AuthState{
		EntityReference: &providers.EntityReference{EntityID: "u2"}, Attributes: &providers.AttributesResponse{}})
	incompleteState := selfFlowAuthUser("u1")
	incompleteState.SetStateFor("other",
		providers.AuthState{EntityReference: &providers.EntityReference{EntityID: "u2"}})
	cases := map[string]struct {
		flowType providers.FlowType
		authUser providers.AuthUser
		userID   *string
		refused  bool
	}{
		"bound user signs in":                 {providers.FlowTypeSelf, selfFlowAuthUser("u1"), nil, false},
		"no sign-in":                          {providers.FlowTypeSelf, providers.AuthUser{}, nil, false},
		"bound user resolved":                 {providers.FlowTypeSelf, providers.AuthUser{}, new("u1"), false},
		"no user resolved":                    {providers.FlowTypeSelf, providers.AuthUser{}, new(""), false},
		"another user signs in":               {providers.FlowTypeSelf, selfFlowAuthUser("u2"), nil, true},
		"another user resolved":               {providers.FlowTypeSelf, providers.AuthUser{}, new("u2"), true},
		"another user in a second state":      {providers.FlowTypeSelf, twoStates, nil, true},
		"another user in an incomplete state": {providers.FlowTypeSelf, incompleteState, nil, true},
		"sign-in without a resolved id":       {providers.FlowTypeSelf, newAuthenticatedAuthUser(), nil, true},
		"another user in a sign-in flow": {providers.FlowTypeAuthentication, selfFlowAuthUser("u2"),
			new("u2"), false},
		"another user in an administrator-initiated flow": {providers.FlowTypeAdminInitiated,
			selfFlowAuthUser("u2"), new("u2"), false},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			ctx := &EngineContext{FlowType: tc.flowType, boundSubject: "u1", RuntimeData: map[string]string{}}
			nodeResp := &common.NodeResponse{Status: common.NodeStatusComplete, NextNodeID: "next",
				AuthUser: tc.authUser, RuntimeData: map[string]string{}, Assertion: "assertion"}
			if tc.userID != nil {
				nodeResp.RuntimeData[authnprovidercm.UserAttributeUserID] = *tc.userID
			}

			got := refuseAnotherSelfSubject(ctx, nodeResp)

			if !tc.refused {
				s.Same(nodeResp, got)
				return
			}
			s.Equal(common.NodeStatusFailure, got.Status)
			s.Require().NotNil(got.Error)
			s.Equal(executor.ErrEntityAuthFailed.Code, got.Error.Code)
			s.Equal("user", got.Error.Error.Params["entity"])
			s.Empty(got.NextNodeID)
			s.Empty(got.Assertion)
			s.False(got.AuthUser.IsAuthenticated())

			(&flowEngine{}).updateContextWithNodeResponse(ctx, got)
			s.Empty(ctx.RuntimeData[authnprovidercm.UserAttributeUserID], "no other user is kept as the resolved user")
			s.False(ctx.AuthUser.IsAuthenticated(), "the other user is not adopted")
		})
	}
}

func (s *EngineTestSuite) TestRefuseAnotherSelfSubject_InAFlowASelfFlowCalled() {
	ctx := &EngineContext{FlowType: providers.FlowTypeAuthentication, boundSubject: "u1",
		frameStack: []*frame{{flowType: providers.FlowTypeSelf}}}
	nodeResp := &common.NodeResponse{Status: common.NodeStatusComplete,
		AuthUser: selfFlowAuthUser("u2"), RuntimeData: map[string]string{}}

	got := refuseAnotherSelfSubject(ctx, nodeResp)

	s.Equal(common.NodeStatusFailure, got.Status)
	s.Equal(executor.ErrEntityAuthFailed.Code, got.Error.Code)
}

// selfFlowTestNode is a task node returning resp, which records the node context it ran with in nodeCtx.
func selfFlowTestNode(t *testing.T, resp *common.NodeResponse,
	nodeCtx **providers.NodeContext) *coremock.ExecutorBackedNodeInterfaceMock {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(t)
	mockNode.On("GetID").Return("authenticate").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockExecutor := coremock.NewExecutorInterfaceMock(t)
	mockExecutor.On("GetName").Return("CredentialsAuthExecutor").Maybe()
	mockExecutor.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	mockExecutor.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockNode.On("GetExecutor").Return(mockExecutor).Maybe()
	mockNode.On("GetMode").Return("").Maybe()
	mockNode.On("GetInputs").Return([]providers.Input{}).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	mockNode.On("Execute", mock.Anything).Run(func(args mock.Arguments) {
		*nodeCtx = args.Get(0).(*providers.NodeContext)
	}).Return(resp, nil).Once()
	return mockNode
}

// selfFlowTestEngine runs node as the current node of an execution of flowType bound to u1, under frames.
func selfFlowTestEngine(t *testing.T, flowType providers.FlowType, frames []*frame,
	node core.NodeInterface) (*flowEngine, *EngineContext) {
	mockGraph := coremock.NewGraphInterfaceMock(t)
	mockGraph.On("HasSegments").Return(false).Maybe()
	mockGraph.On("GetID").Return("self-flow").Maybe()
	mockGraph.On("GetInterceptors", mock.Anything).Return([]core.InterceptorUnitInterface{}).Maybe()
	mockRunner := NewInterceptorRunnerInterfaceMock(t)
	mockRunner.On("runInterceptors", mock.Anything, mock.Anything).
		Return(&common.InterceptorResponse{Status: common.InterceptorStatusComplete}, nil)

	fe := &flowEngine{logger: log.GetLogger(), observabilitySvc: setupNodePackageMockObs(t),
		interceptorRunner: mockRunner}
	ctx := &EngineContext{
		Context:          context.Background(),
		ExecutionID:      "exec-self",
		FlowType:         flowType,
		boundSubject:     "u1",
		frameStack:       frames,
		Graph:            mockGraph,
		CurrentNode:      node,
		UserInputs:       map[string]string{},
		RuntimeData:      map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}
	return fe, ctx
}

// A self flow, and every flow it calls, gives its nodes the bound user as the self flow user; other flows give none.
func (s *EngineTestSuite) TestExecute_NodeContextCarriesTheSelfFlowUser() {
	for name, tc := range map[string]struct {
		flowType providers.FlowType
		frames   []*frame
		want     string
	}{
		"a self flow": {providers.FlowTypeSelf, nil, "u1"},
		"a flow that a self flow calls": {providers.FlowTypeAuthentication,
			[]*frame{{flowType: providers.FlowTypeSelf}}, "u1"},
		"an administrator-initiated flow": {providers.FlowTypeAdminInitiated, nil, ""},
		"a flow an administrator flow calls": {providers.FlowTypeAuthentication,
			[]*frame{{flowType: providers.FlowTypeAdminInitiated}}, ""},
	} {
		s.Run(name, func() {
			var nodeCtx *providers.NodeContext
			node := selfFlowTestNode(s.T(), &common.NodeResponse{Status: common.NodeStatusIncomplete,
				Type: common.NodeResponseTypeView, RuntimeData: map[string]string{},
				Inputs: []providers.Input{{Identifier: "password", Type: "PASSWORD_INPUT", Required: true}}}, &nodeCtx)
			fe, ctx := selfFlowTestEngine(s.T(), tc.flowType, tc.frames, node)

			_, _ = fe.Execute(ctx)

			s.Require().NotNil(nodeCtx)
			s.Equal(tc.want, nodeCtx.GetSelfFlowUser())
			s.Empty(nodeCtx.RuntimeData[authnprovidercm.UserAttributeUserID], "no step is given a signed-in user")
		})
	}
}

// A node of a self flow that signs another user in ends the flow with the authentication failure; the engine
// neither adopts that user nor moves to the node's next node, and records the node as failed.
func (s *EngineTestSuite) TestExecute_SelfFlowNodeSigningInAnotherUserEndsTheFlow() {
	var nodeCtx *providers.NodeContext
	node := selfFlowTestNode(s.T(), &common.NodeResponse{Status: common.NodeStatusComplete, NextNodeID: "next",
		AuthUser: selfFlowAuthUser("u2"), RuntimeData: map[string]string{authnprovidercm.UserAttributeUserID: "u2"},
		Assertion: "assertion"}, &nodeCtx)
	fe, ctx := selfFlowTestEngine(s.T(), providers.FlowTypeSelf, nil, node)

	flowStep, err := fe.Execute(ctx)

	s.Nil(err)
	s.Equal(providers.FlowStatusError, flowStep.Status)
	s.Require().NotNil(flowStep.Error)
	s.Equal(executor.ErrEntityAuthFailed.Code, flowStep.Error.Code)
	s.False(ctx.AuthUser.IsAuthenticated())
	s.Empty(ctx.Assertion)
	s.Empty(ctx.RuntimeData[authnprovidercm.UserAttributeUserID])
	s.Require().Contains(ctx.ExecutionHistory, "authenticate")
	s.Equal(providers.FlowStatusError, ctx.ExecutionHistory["authenticate"].Status)
}

// A refused node of a self flow leaves the flow's signed-in user as it was, even when the node wrote
// another user's sign-in into the AuthUser it was given.
func (s *EngineTestSuite) TestExecute_RefusedSelfFlowNodeLeavesTheSignedInUser() {
	mockNode := coremock.NewExecutorBackedNodeInterfaceMock(s.T())
	mockNode.On("GetID").Return("authenticate").Maybe()
	mockNode.On("GetType").Return(common.NodeTypeTaskExecution).Maybe()
	mockNode.On("GetProperties").Return(map[string]interface{}(nil)).Maybe()
	mockNode.On("GetExecutionPolicy").Return((*providers.ExecutionPolicy)(nil)).Maybe()
	mockExecutor := coremock.NewExecutorInterfaceMock(s.T())
	mockExecutor.On("GetName").Return("CredentialsAuthExecutor").Maybe()
	mockExecutor.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	mockExecutor.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockNode.On("GetExecutor").Return(mockExecutor).Maybe()
	mockNode.On("GetMode").Return("").Maybe()
	mockNode.On("GetInputs").Return([]providers.Input{}).Maybe()
	mockNode.On("ShouldExecute", mock.Anything).Return(true)
	mockNode.On("Execute", mock.Anything).Return(
		func(nodeCtx *providers.NodeContext) *common.NodeResponse {
			nodeCtx.AuthUser.SetStateFor("default", providers.AuthState{
				EntityReference: &providers.EntityReference{EntityID: "u2"},
				Attributes:      &providers.AttributesResponse{}})
			return &common.NodeResponse{Status: common.NodeStatusComplete, NextNodeID: "next",
				AuthUser: nodeCtx.AuthUser, RuntimeData: map[string]string{}}
		}, nil).Once()
	fe, ctx := selfFlowTestEngine(s.T(), providers.FlowTypeSelf, nil, mockNode)
	ctx.AuthUser = selfFlowAuthUser("u1")

	flowStep, err := fe.Execute(ctx)

	s.Nil(err)
	s.Equal(providers.FlowStatusError, flowStep.Status)
	state, ok := ctx.AuthUser.StateFor("default")
	s.Require().True(ok)
	s.Equal("u1", state.EntityReference.EntityID)
}
