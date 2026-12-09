// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

type HandoffExecutorTestSuite struct {
	suite.Suite
	handoffs *handoffRecorderMock
	executor *handoffExecutor
}

func TestHandoffExecutorSuite(t *testing.T) {
	suite.Run(t, new(HandoffExecutorTestSuite))
}

func (suite *HandoffExecutorTestSuite) SetupTest() {
	factory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	factory.On("CreateExecutor", ExecutorNameHandoffExecutor, providers.ExecutorTypeUtility, mock.Anything,
		mock.Anything, mock.Anything).Return(coremock.NewExecutorInterfaceMock(suite.T()))
	suite.handoffs = newHandoffRecorderMock(suite.T())
	suite.executor = newHandoffExecutor(factory, suite.handoffs)
}

func (suite *HandoffExecutorTestSuite) nodeContext() *providers.NodeContext {
	return &providers.NodeContext{
		Context: security.WithSecurityContextTest(context.Background(),
			security.NewSecurityContextForTest("admin-1", "ou-1", "", []string{"system:user"}, nil)),
		ExecutionID:       "exec-1",
		FlowID:            "flow-1",
		CurrentNodeID:     "handoff",
		ResumeNodeID:      "verify",
		ResendNodeID:      "send",
		EntityID:          "app-1",
		UserInputs:        map[string]string{"email": "alex@example.com"},
		RuntimeData:       map[string]string{"ouId": "ou-2"},
		SharedRuntimeData: map[string]string{"k": "v"},
	}
}

func (suite *HandoffExecutorTestSuite) TestExecute_RecordsWhatTheStepsAfterItRead() {
	ctx := suite.nodeContext()
	var recorded *common.FlowHandoff
	suite.handoffs.EXPECT().RecordHandoff(mock.Anything, mock.Anything).
		Run(func(_ context.Context, handoff *common.FlowHandoff) { recorded = handoff }).Return(nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Require().NotNil(recorded)
	suite.NotEmpty(recorded.ID)
	suite.Equal(map[string]string{common.RuntimeKeyHandoffID: ""}, resp.SharedRuntimeData,
		"the run lets go of the ID, so going back to the invite step sends a new invitation")
	suite.Equal("flow-1", recorded.FlowID)
	suite.Equal("exec-1", recorded.ExecutionID)
	suite.Equal("verify", recorded.ResumeNodeID)
	suite.Equal("send", recorded.ResendNodeID)
	suite.Equal("app-1", recorded.AppID)
	suite.Equal(ctx.UserInputs, recorded.UserInputs)
	suite.Equal(ctx.RuntimeData, recorded.RuntimeData)
	suite.Equal(map[string]string{"k": "v", common.RuntimeKeyHandoffID: recorded.ID}, recorded.SharedRuntimeData)
	suite.Equal(&common.HandoffCaller{Subject: "admin-1", OUID: "ou-1", Permissions: []string{"system:user"}},
		recorded.Caller)
	suite.Equal(map[string]string{"k": "v"}, ctx.SharedRuntimeData, "the run's own data is not changed")
}

func (suite *HandoffExecutorTestSuite) TestExecute_RecordsUnderTheIDTheInviteStepUsed() {
	ctx := suite.nodeContext()
	ctx.SharedRuntimeData[common.RuntimeKeyHandoffID] = "inv-1"
	ctx.UserInputs["email"] = "sam@example.com"
	suite.handoffs.EXPECT().RecordHandoff(mock.Anything, mock.MatchedBy(func(handoff *common.FlowHandoff) bool {
		return handoff.ID == "inv-1" && handoff.UserInputs["email"] == "sam@example.com"
	})).Return(nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Empty(resp.SharedRuntimeData[common.RuntimeKeyHandoffID])
}

func (suite *HandoffExecutorTestSuite) TestExecute_ACallerWithoutATokenIsNotRecorded() {
	ctx := suite.nodeContext()
	ctx.Context = context.Background()
	suite.handoffs.EXPECT().RecordHandoff(mock.Anything, mock.MatchedBy(
		func(handoff *common.FlowHandoff) bool { return handoff.Caller == nil })).Return(nil).Once()

	_, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
}

func (suite *HandoffExecutorTestSuite) TestExecute_ANodeWithoutOnResumeIsAnError() {
	ctx := suite.nodeContext()
	ctx.ResumeNodeID = ""

	_, err := suite.executor.Execute(ctx)

	suite.Error(err)
}

func (suite *HandoffExecutorTestSuite) TestExecute_InACalledFlowIsAnError() {
	ctx := suite.nodeContext()
	ctx.FlowID = ""

	_, err := suite.executor.Execute(ctx)

	suite.ErrorContains(err, "called flow")
}

func (suite *HandoffExecutorTestSuite) TestExecute_ARecorderFailureIsAnError() {
	suite.handoffs.EXPECT().RecordHandoff(mock.Anything, mock.Anything).
		Return(&tidcommon.InternalServerError).Once()

	_, err := suite.executor.Execute(suite.nodeContext())

	suite.Error(err)
}

func (suite *HandoffExecutorTestSuite) TestExecute_WithoutAHandoffStoreIsAnError() {
	factory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	factory.On("CreateExecutor", ExecutorNameHandoffExecutor, providers.ExecutorTypeUtility, mock.Anything,
		mock.Anything, mock.Anything).Return(coremock.NewExecutorInterfaceMock(suite.T()))

	_, err := newHandoffExecutor(factory, nil).Execute(suite.nodeContext())

	suite.ErrorContains(err, "no handoff store")
}
