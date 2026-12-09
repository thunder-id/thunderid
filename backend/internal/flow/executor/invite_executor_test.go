// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"testing"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flowhandoff"
	notifcm "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/attributeverificationprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/notification/notificationmock"
)

type InviteExecutorTestSuite struct {
	suite.Suite
	mockFlowFactory *coremock.FlowFactoryInterfaceMock
	executor        *inviteExecutor
	// recordExecutor keeps handoff records through links.
	recordExecutor *inviteExecutor
	recordBase     *coremock.ExecutorInterfaceMock
	links          *handoffLinksMock
}

func (suite *InviteExecutorTestSuite) SetupTest() {
	// Initialize runtime config for tests
	err := config.InitializeServerRuntime(".", &config.Config{
		GateClient: engineconfig.GateClientConfig{
			Scheme:   "https",
			Hostname: "localhost",
			Port:     5190,
			Path:     "/gate",
		},
	})
	suite.Require().NoError(err)

	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockBaseExecutor := coremock.NewExecutorInterfaceMock(suite.T())

	// Set up expectations for CreateExecutor (called in constructor)
	suite.mockFlowFactory.On("CreateExecutor",
		ExecutorNameInviteExecutor,
		providers.ExecutorTypeUtility,
		[]providers.Input{
			{
				Identifier: userInputInviteToken,
				Type:       "HIDDEN",
				Required:   true,
			},
		},
		[]providers.Input{}, mock.Anything).Return(mockBaseExecutor)

	suite.executor = newInviteExecutor(suite.mockFlowFactory, nil)

	recordFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	suite.recordBase = coremock.NewExecutorInterfaceMock(suite.T())
	recordFactory.On("CreateExecutor", ExecutorNameInviteExecutor, providers.ExecutorTypeUtility, mock.Anything,
		mock.Anything, mock.Anything).Return(suite.recordBase)
	suite.links = newHandoffLinksMock(suite.T())
	suite.recordExecutor = newInviteExecutor(recordFactory, suite.links)
}

func (suite *InviteExecutorTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		EntityID:     "test-app-id",
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotEmpty(suite.T(), resp.RuntimeData[common.RuntimeKeyStoredInviteToken])
	assert.NotEmpty(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink])
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "inviteToken=")
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "executionId=test-flow-id")
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "applicationId=test-app-id")
	assert.Empty(suite.T(), resp.AdditionalData[common.DataInviteLink])
}

// The admin who sends an onboarding link gets it back, for a screen that shows it when no email can be sent.
func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_OnboardingExposesTheInviteLink() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		EntityID:     "test-app-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotEmpty(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink])
	assert.Equal(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink],
		resp.AdditionalData[common.DataInviteLink])
}

// The admin who invites does not get the link, with which they could accept for an existing user; the email step
// surfaces it only when no email can be sent.
func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_InvitationKeepsTheInviteLinkFromTheAdmin() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		EntityID:     "test-app-id",
		FlowType:     providers.FlowTypeInvitation,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotEmpty(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink])
	assert.Empty(suite.T(), resp.AdditionalData[common.DataInviteLink])
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_ExposeInviteLinkReturnsTheLink() {
	ctx := &providers.NodeContext{
		ExecutionID:    "test-flow-id",
		EntityID:       "test-app-id",
		FlowType:       providers.FlowTypeRegistration,
		ExecutorMode:   ExecutorModeGenerate,
		NodeProperties: map[string]interface{}{propertyKeyExposeInviteLink: true},
		UserInputs:     make(map[string]string),
		RuntimeData:    make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.NotEmpty(resp.RuntimeData[common.RuntimeKeyInviteLink])
	suite.Equal(resp.RuntimeData[common.RuntimeKeyInviteLink], resp.AdditionalData[common.DataInviteLink])
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_ExposeInviteLinkUnsetOrFalseKeepsTheLink() {
	for name, properties := range map[string]map[string]interface{}{
		"unset":      nil,
		"false":      {propertyKeyExposeInviteLink: false},
		"not a bool": {propertyKeyExposeInviteLink: "true"},
	} {
		suite.Run(name, func() {
			ctx := &providers.NodeContext{
				ExecutionID:    "test-flow-id",
				FlowType:       providers.FlowTypeRegistration,
				ExecutorMode:   ExecutorModeGenerate,
				NodeProperties: properties,
				UserInputs:     make(map[string]string),
				RuntimeData:    make(map[string]string),
			}

			resp, err := suite.executor.Execute(ctx)

			suite.NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.NotContains(resp.AdditionalData, common.DataInviteLink)
		})
	}
}

// Outside registration the link proves control of an account, such as a password reset or a sign-in, or an
// invitation an admin could accept for an existing user, so exposeInviteLink is ignored.
func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_ExposeInviteLinkIgnoredInOtherFlowTypes() {
	for _, flowType := range []providers.FlowType{
		providers.FlowTypeInvitation, providers.FlowTypeRecovery, providers.FlowTypeAuthentication,
		providers.FlowTypeAdminInitiated, providers.FlowTypeSelf,
	} {
		suite.Run(string(flowType), func() {
			ctx := &providers.NodeContext{
				ExecutionID:    "test-flow-id",
				FlowType:       flowType,
				ExecutorMode:   ExecutorModeGenerate,
				NodeProperties: map[string]interface{}{propertyKeyExposeInviteLink: true},
				UserInputs:     make(map[string]string),
				RuntimeData:    make(map[string]string),
			}

			resp, err := suite.executor.Execute(ctx)

			suite.NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.NotEmpty(resp.RuntimeData[common.RuntimeKeyInviteLink])
			suite.NotContains(resp.AdditionalData, common.DataInviteLink)
		})
	}
}

// A pinned verification keeps the link even when the node sets exposeInviteLink: whoever started the flow would
// otherwise pass it without the email.
func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_ExposeInviteLinkIgnoredForPinnedVerification() {
	ctx := &providers.NodeContext{
		ExecutionID:       "test-flow-id",
		FlowType:          providers.FlowTypeRegistration,
		ExecutorMode:      ExecutorModeGenerate,
		NodeProperties:    map[string]interface{}{propertyKeyExposeInviteLink: true},
		UserInputs:        make(map[string]string),
		RuntimeData:       make(map[string]string),
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.NotEmpty(resp.RuntimeData[common.RuntimeKeyInviteLink])
	suite.NotContains(resp.AdditionalData, common.DataInviteLink)
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_ExposeInviteLinkCorruptEvidenceIsAnError() {
	ctx := &providers.NodeContext{
		ExecutionID:       "test-flow-id",
		FlowType:          providers.FlowTypeRegistration,
		ExecutorMode:      ExecutorModeGenerate,
		NodeProperties:    map[string]interface{}{propertyKeyExposeInviteLink: true},
		UserInputs:        make(map[string]string),
		RuntimeData:       make(map[string]string),
		SharedRuntimeData: map[string]string{common.RuntimeKeyAttributeVerificationEvidence: "{"},
	}

	_, err := suite.executor.Execute(ctx)

	suite.Error(err)
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_Idempotency() {
	existingToken := "existing-token-123"
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData: map[string]string{
			common.RuntimeKeyStoredInviteToken: existingToken,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), existingToken, resp.RuntimeData[common.RuntimeKeyStoredInviteToken])
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], existingToken)
	assert.Empty(suite.T(), resp.AdditionalData[common.DataInviteLink])
}

func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_NoTokenProvided() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		ExecutorMode: ExecutorModeVerify,
		UserInputs:   make(map[string]string),
		RuntimeData: map[string]string{
			common.RuntimeKeyStoredInviteToken: "stored-token",
		},
	}

	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(false)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
}

func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_ValidationSuccess() {
	token := "valid-token"
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputInviteToken: token,
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyStoredInviteToken: token,
		},
	}

	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_ValidationFailure_Mismatch() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputInviteToken: "wrong-token",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyStoredInviteToken: "correct-token",
		},
	}

	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrInvalidInviteToken.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_ValidationFailure_NoStoredToken() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputInviteToken: "some-token",
		},
		RuntimeData: make(map[string]string),
	}

	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrInvalidInviteToken.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

func (suite *InviteExecutorTestSuite) TestExecute_InvalidMode() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		ExecutorMode: "invalid",
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
	assert.Contains(suite.T(), err.Error(), "invalid executor mode for InviteExecutor")
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_PopulatesTemplateData() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeGenerate,
		FlowType:     providers.FlowTypeRegistration,
		RuntimeData:  make(map[string]string),
		Application: providers.Application{
			Name: "Test App",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)

	// 1. Ensure TemplateName is completely gone
	_, hasTemplateName := resp.ForwardedData["templateName"]
	suite.False(hasTemplateName, "Template name should no longer be set by Invite Executor")

	// 2. Ensure TemplateData IS set with the link
	templateData, ok := resp.ForwardedData[common.ForwardedDataKeyTemplateData].(map[string]interface{})
	suite.True(ok, "Expected template data to be map[string]interface{}")
	suite.NotEmpty(templateData["inviteLink"], "inviteLink must be present")
	suite.Equal("Test App", templateData["appName"])
}

func (suite *InviteExecutorTestSuite) TestGenerateInviteLink_UsesInviteBaseURLProperty() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
		NodeProperties: map[string]interface{}{
			propertyKeyInviteBaseURL: "http://localhost:3000",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "http://localhost:3000?")
}

func (suite *InviteExecutorTestSuite) TestGenerateInviteLink_FallsBackToGateConfigWhenPropertyAbsent() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "https://localhost:5190/gate/invite?")
}

func (suite *InviteExecutorTestSuite) TestGetExecutionPolicy_GenerateMode_ReturnsNil() {
	policy := suite.executor.GetExecutionPolicy(ExecutorModeGenerate)
	assert.Nil(suite.T(), policy)
}

func (suite *InviteExecutorTestSuite) TestGetExecutionPolicy_VerifyMode_SkipsChallengeValidation() {
	policy := suite.executor.GetExecutionPolicy(ExecutorModeVerify)
	assert.NotNil(suite.T(), policy)
	assert.True(suite.T(), policy.SkipChallengeValidation)
}

func (suite *InviteExecutorTestSuite) TestGetExecutionPolicy_VerifyMode_AllowsSegmentRestart() {
	policy := suite.executor.GetExecutionPolicy(ExecutorModeVerify)
	assert.NotNil(suite.T(), policy)
	assert.True(suite.T(), policy.AllowSegmentRestart)
}

func (suite *InviteExecutorTestSuite) TestGetExecutionPolicy_InvalidMode_ReturnsNil() {
	policy := suite.executor.GetExecutionPolicy("invalid-mode")
	assert.Nil(suite.T(), policy)
}

func (suite *InviteExecutorTestSuite) TestGetExecutionPolicy_EmptyMode_ReturnsNil() {
	policy := suite.executor.GetExecutionPolicy("")
	assert.Nil(suite.T(), policy)
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_IncludesAuthReqIDWhenPresent() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		EntityID:     "test-app-id",
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData: map[string]string{
			common.RuntimeKeyAuthorizationRequestID: "ciba-req-123",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "auth_req_id=ciba-req-123")
	assert.Contains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "executionId=test-flow-id")
}

func (suite *InviteExecutorTestSuite) TestExecute_GenerateMode_NoAuthReqIDWhenAbsent() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		EntityID:     "test-app-id",
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotContains(suite.T(), resp.RuntimeData[common.RuntimeKeyInviteLink], "auth_req_id")
}

func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_PinnedContactMarksPassed() {
	ctx := &providers.NodeContext{
		ExecutionID:       "test-flow-id",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeVerify,
		UserInputs:        map[string]string{userInputInviteToken: "invite-1"},
		RuntimeData:       map[string]string{common.RuntimeKeyStoredInviteToken: "invite-1"},
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
	}
	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(&verificationEvidence{Pin: emailPin(), Passed: true}, evidenceIn(suite.T(), resp.SharedRuntimeData))
}

// A token other than the stored one, or none stored, passes nothing for a pinned contact.
func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_PinnedContactWrongTokenDoesNotPass() {
	for name, runtime := range map[string]map[string]string{
		"another token":   {common.RuntimeKeyStoredInviteToken: "invite-1"},
		"no stored token": {},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID:       "test-flow-id",
				FlowType:          providers.FlowTypeSelf,
				ExecutorMode:      ExecutorModeVerify,
				UserInputs:        map[string]string{userInputInviteToken: "invite-other"},
				RuntimeData:       runtime,
				SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
			}
			mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
			mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

			resp, err := suite.executor.Execute(ctx)

			suite.NoError(err)
			suite.Require().Equal(providers.ExecFailure, resp.Status)
			suite.Equal(ErrInvalidInviteToken.Code, resp.Error.Code)
			suite.Nil(resp.SharedRuntimeData)
		})
	}
}

// A cleared stored token matches no token, an empty one included.
func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_ClearedTokenDoesNotPass() {
	ctx := &providers.NodeContext{
		ExecutionID:       "test-flow-id",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeVerify,
		UserInputs:        map[string]string{userInputInviteToken: ""},
		RuntimeData:       map[string]string{common.RuntimeKeyStoredInviteToken: ""},
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
	}
	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Require().Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrInvalidInviteToken.Code, resp.Error.Code)
	suite.Nil(resp.SharedRuntimeData)
}

func (suite *InviteExecutorTestSuite) TestExecute_VerifyMode_CorruptEvidenceIsAnError() {
	ctx := &providers.NodeContext{
		ExecutionID:       "test-flow-id",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeVerify,
		UserInputs:        map[string]string{userInputInviteToken: "invite-1"},
		RuntimeData:       map[string]string{common.RuntimeKeyStoredInviteToken: "invite-1"},
		SharedRuntimeData: map[string]string{common.RuntimeKeyAttributeVerificationEvidence: "{"},
	}
	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true).Maybe()

	_, err := suite.executor.Execute(ctx)

	suite.Error(err)
}

// Without a pin, generate and verify behave as before in a self flow: the stored token is
// reused and no evidence is written.
func (suite *InviteExecutorTestSuite) TestExecute_WithoutPinBehavesAsBefore() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-flow-id",
		FlowType:     providers.FlowTypeSelf,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{userInputInviteToken: "invite-1"},
		RuntimeData:  map[string]string{common.RuntimeKeyStoredInviteToken: "invite-1"},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("invite-1", resp.RuntimeData[common.RuntimeKeyStoredInviteToken])
	suite.Empty(resp.SharedRuntimeData)

	ctx.ExecutorMode = ExecutorModeVerify
	mockExecutor := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	mockExecutor.On("HasRequiredInputs", ctx, mock.Anything).Return(true)

	resp, err = suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Empty(resp.SharedRuntimeData)
}

// The email link reaches only the pinned address, and nothing is recorded before the link is confirmed.
func (suite *InviteExecutorTestSuite) TestExecute_PinnedContactRecordsOnlyAfterVerify() {
	config.ResetServerRuntime()
	factory := newVerificationTestFactory(suite.T())
	provider := attributeverificationprovidermock.NewAttributeVerificationProviderMock(suite.T())
	verification := newAttributeVerificationExecutor(factory, provider, nil, newAccessGuard(nil))
	invite := newInviteExecutor(factory, nil)
	sender := notificationmock.NewNotificationSenderServiceInterfaceMock(suite.T())
	renderer := newNotificationTemplateRendererMock(suite.T())
	email := newEmailExecutor(factory, sender, renderer, nil, nil)
	pin := providers.AttributeVerificationPin{Subject: "user-a", Attribute: "workEmail",
		Value: "User@example.com", Channel: providers.VerificationChannelEmail}
	provider.On("PrepareAttributeVerification", mock.Anything, existingRequest(pin.Subject, pin.Attribute)).
		Return(&pin, nil).Once()
	provider.On("RecordAttributeVerification", mock.Anything, pin).Return(nil).Once()
	renderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail, "verify-email", mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "Verify", Body: "link"}, nil).Once()
	sender.On("SendEmail", mock.Anything, "", mock.MatchedBy(func(sent notifcm.EmailData) bool {
		return len(sent.To) == 1 && sent.To[0] == pin.Value
	})).Return((*tidcommon.ServiceError)(nil)).Once()
	ctx := selfPrepareContext(pin.Subject, map[string]string{"attribute": pin.Attribute}, map[string]string{})
	ctx.UserInputs[userAttributeEmail] = "other@example.com"

	prepared, err := verification.Execute(ctx)
	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecComplete, prepared.Status)
	suite.NotContains(prepared.RuntimeData, userAttributeEmail)
	suite.NotContains(prepared.RuntimeData, pin.Attribute)
	suite.ElementsMatch([]string{"attribute"}, ctx.GetConsumedInputs())
	applyVerificationResponse(ctx, prepared)

	ctx.ExecutorMode = ExecutorModeGenerate
	generated, err := invite.Execute(ctx)
	suite.Require().NoError(err)
	applyVerificationResponse(ctx, generated)
	token := ctx.RuntimeData[common.RuntimeKeyStoredInviteToken]
	suite.Require().NotEmpty(token)
	suite.NotContains(generated.AdditionalData, common.DataInviteLink)

	ctx.ExecutorMode = ExecutorModeSend
	ctx.NodeProperties = map[string]interface{}{propertyKeyEmailTemplate: "verify-email"}
	delivered, err := email.Execute(ctx)
	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecComplete, delivered.Status, "the link must go to the pinned address")
	applyVerificationResponse(ctx, delivered)

	ctx.ExecutorMode = ExecutorModeRecord
	beforeConfirmation, err := verification.Execute(ctx)
	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecFailure, beforeConfirmation.Status)
	provider.AssertNotCalled(suite.T(), "RecordAttributeVerification", mock.Anything, mock.Anything)

	// The flow confirms the link from the state before that refusal.
	ctx.ExecutorMode = ExecutorModeVerify
	ctx.UserInputs = map[string]string{userInputInviteToken: token}
	verified, err := invite.Execute(ctx)
	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecComplete, verified.Status)
	applyVerificationResponse(ctx, verified)

	ctx.ExecutorMode = ExecutorModeRecord
	ctx.UserInputs = map[string]string{"subject": "user-b", "attribute": "email"}
	recorded, err := verification.Execute(ctx)
	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, recorded.Status)
	suite.Equal(clearedShared(), recorded.SharedRuntimeData)
}

func TestInviteExecutorSuite(t *testing.T) {
	suite.Run(t, new(InviteExecutorTestSuite))
}

// handoffData is the shared runtime data of a run that recorded the handoff inv-1, or was started from it.
func handoffData() map[string]string {
	return map[string]string{common.RuntimeKeyHandoffID: "inv-1"}
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_IssuesTheHandoffInvitation() {
	ctx := &providers.NodeContext{
		ExecutionID: "exec-1", CurrentNodeID: "invite_generate", FlowType: providers.FlowTypeInvitation,
		FlowID: "flow-1", ExecutorMode: ExecutorModeGenerate,
		HandsOff: true, SharedRuntimeData: handoffData(),
		UserInputs: map[string]string{userAttributeEmail: "alex@example.com"},
		RuntimeData: map[string]string{
			ouIDKey: "ou-1", categoryTypeKey: "person", common.RuntimeKeyInviter: "admin-1",
		},
	}
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.EXPECT().GetActor(mock.Anything, "admin-1").
		Return(&providers.Entity{ID: "admin-1", Category: providers.EntityCategoryUser}, nil).Once()
	suite.recordExecutor.setActorProvider(actors)
	suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", flowhandoff.IssueRequest{
		OUID: "ou-1", UserType: "person", ContactAttribute: userAttributeEmail, ContactValue: "alex@example.com",
		Channel: flowhandoff.ChannelEmail, InitiatorType: "user", InitiatorID: "admin-1", FlowID: "flow-1",
		FlowType: providers.FlowTypeInvitation,
	}).Return("secret", nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	link := resp.RuntimeData[common.RuntimeKeyInviteLink]
	suite.Contains(link, "invitationId=inv-1")
	suite.Contains(link, "inviteToken=secret")
	suite.NotContains(link, "executionId=")
	suite.Empty(resp.RuntimeData[common.RuntimeKeyStoredInviteToken], "the token is not kept in the execution")
	suite.Equal(handoffData(), resp.SharedRuntimeData, "the handoff step after it records the handoff under this ID")
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_AnInviterThatIsNoEntityHasNoType() {
	ctx := &providers.NodeContext{
		ExecutionID: "exec-1", FlowType: providers.FlowTypeUserOnboarding, FlowID: "flow-1",
		ExecutorMode: ExecutorModeGenerate, HandsOff: true, SharedRuntimeData: handoffData(),
		UserInputs:  map[string]string{userAttributeEmail: "alex@example.com"},
		RuntimeData: map[string]string{ouIDKey: "ou-1", common.RuntimeKeyInviter: "api-key"},
	}
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.EXPECT().GetActor(mock.Anything, "api-key").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "ENT-1001"}).Once()
	suite.recordExecutor.setActorProvider(actors)
	suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", mock.MatchedBy(func(req flowhandoff.IssueRequest) bool {
		return req.InitiatorID == "api-key" && req.InitiatorType == ""
	})).Return("secret", nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_AReplayGivesTheSentInvitationANewLink() {
	shared := handoffData()
	shared[common.RuntimeKeyHandoffReplay] = dataValueTrue
	ctx := &providers.NodeContext{
		ExecutionID: "exec-2", FlowType: providers.FlowTypeUserOnboarding, ExecutorMode: ExecutorModeGenerate,
		HandsOff: true, SharedRuntimeData: shared,
		UserInputs:  map[string]string{userAttributeEmail: "alex@example.com"},
		RuntimeData: map[string]string{ouIDKey: "ou-1", common.RuntimeKeyInviter: "admin-1"},
	}
	suite.links.EXPECT().ReissueLink(mock.Anything, "inv-1").Return("fresh", nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	link := resp.RuntimeData[common.RuntimeKeyInviteLink]
	suite.Contains(link, "invitationId=inv-1")
	suite.Contains(link, "inviteToken=fresh")
	suite.Equal(link, resp.AdditionalData[common.DataInviteLink], "the resend gets the link when it is not sent")
	suite.links.AssertNotCalled(suite.T(), "IssueLink", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_AReplayOfAClosedInvitationFailsTheStep() {
	ctx := &providers.NodeContext{
		FlowType: providers.FlowTypeUserOnboarding, ExecutorMode: ExecutorModeGenerate, HandsOff: true,
		SharedRuntimeData: map[string]string{
			common.RuntimeKeyHandoffID: "inv-1", common.RuntimeKeyHandoffReplay: dataValueTrue,
		},
		RuntimeData: map[string]string{}, UserInputs: map[string]string{},
	}
	suite.links.EXPECT().ReissueLink(mock.Anything, "inv-1").Return("", &flowhandoff.ErrorInvitationClosed).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrInvitationNotIssued.Code, resp.Error.Code)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_AResumedRunWritesANewInvitation() {
	shared := handoffData()
	shared[common.RuntimeKeyHandoffReplay] = dataValueFalse
	ctx := &providers.NodeContext{
		FlowType: providers.FlowTypeUserOnboarding, ExecutorMode: ExecutorModeGenerate, HandsOff: true,
		SharedRuntimeData: shared, RuntimeData: map[string]string{}, UserInputs: map[string]string{},
	}
	suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", mock.Anything).
		Return("", &flowhandoff.ErrorInvitationClosed).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status, "only a resend's replay can give a sent invitation a new link")
	suite.links.AssertNotCalled(suite.T(), "ReissueLink", mock.Anything, mock.Anything)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_AFlowThatHandsOffGetsANewInvitationID() {
	ctx := &providers.NodeContext{
		FlowType: providers.FlowTypeUserOnboarding, ExecutorMode: ExecutorModeGenerate, HandsOff: true,
		RuntimeData: map[string]string{}, UserInputs: map[string]string{userAttributeEmail: "alex@example.com"},
	}
	var issuedID string
	suite.links.EXPECT().IssueLink(mock.Anything, mock.Anything, mock.Anything).
		Run(func(_ context.Context, id string, _ flowhandoff.IssueRequest) { issuedID = id }).
		Return("secret", nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.NotEmpty(issuedID)
	suite.Equal(map[string]string{common.RuntimeKeyHandoffID: issuedID}, resp.SharedRuntimeData)
	suite.Contains(resp.RuntimeData[common.RuntimeKeyInviteLink], "invitationId="+issuedID)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_ARefusedInvitationFailsTheStep() {
	for name, tc := range map[string]struct {
		svcErr *tidcommon.ServiceError
		code   string
	}{
		"already pending": {
			svcErr: &flowhandoff.ErrorInvitationAlreadyPending, code: ErrInvitationAlreadyPending.Code,
		},
		"contact too long": {svcErr: &flowhandoff.ErrorInvalidContact, code: ErrInvitationContactInvalid.Code},
		"closed":           {svcErr: &flowhandoff.ErrorInvitationClosed, code: ErrInvitationNotIssued.Code},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				FlowType: providers.FlowTypeInvitation, ExecutorMode: ExecutorModeGenerate,
				HandsOff: true, SharedRuntimeData: handoffData(), RuntimeData: map[string]string{},
				UserInputs: map[string]string{userAttributeEmail: "alex@example.com"},
			}
			suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", mock.Anything).
				Return("", tc.svcErr).Once()

			resp, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecFailure, resp.Status)
			suite.Equal(tc.code, resp.Error.Code)
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_AStoreFailureIsAnError() {
	ctx := &providers.NodeContext{
		FlowType: providers.FlowTypeInvitation, ExecutorMode: ExecutorModeGenerate,
		HandsOff: true, SharedRuntimeData: handoffData(), RuntimeData: map[string]string{},
		UserInputs: map[string]string{},
	}
	suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", mock.Anything).
		Return("", &tidcommon.InternalServerError).Once()

	_, err := suite.recordExecutor.Execute(ctx)

	suite.Error(err)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_WithoutAHandoffKeepsTheInviteInTheExecution() {
	for _, flowType := range []providers.FlowType{providers.FlowTypeUserOnboarding, providers.FlowTypeRecovery} {
		suite.Run(string(flowType), func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID: "exec-1", FlowType: flowType, ExecutorMode: ExecutorModeGenerate,
				RuntimeData: map[string]string{}, UserInputs: map[string]string{},
			}

			resp, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Contains(resp.RuntimeData[common.RuntimeKeyInviteLink], "executionId=exec-1")
			suite.NotEmpty(resp.RuntimeData[common.RuntimeKeyStoredInviteToken])
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_OnboardingRecordsTheAdminAsInviter() {
	ctx := &providers.NodeContext{
		Context: security.WithSecurityContextTest(context.Background(),
			security.NewSecurityContextForTest("admin-1", "", "", nil, nil)),
		FlowType: providers.FlowTypeUserOnboarding, ExecutorMode: ExecutorModeGenerate, CurrentNodeID: "send",
		HandsOff: true, SharedRuntimeData: handoffData(),
		UserInputs: map[string]string{userAttributeEmail: "input@example.com"},
		RuntimeData: map[string]string{ouIDKey: "ou-1", userAttributeEmail: "runtime@example.com",
			common.RuntimeKeyEntityState: "not_exists", userAttributeUserID: "user-1"},
	}
	suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", flowhandoff.IssueRequest{
		OUID: "ou-1", ContactAttribute: userAttributeEmail, ContactValue: "runtime@example.com",
		Channel: flowhandoff.ChannelEmail, InitiatorID: "admin-1", FlowType: providers.FlowTypeUserOnboarding,
	}).Return("secret", nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(resp.RuntimeData[common.RuntimeKeyInviteLink], resp.AdditionalData[common.DataInviteLink])
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_UnitFallsBackToTheUserTypeUnit() {
	for name, tc := range map[string]struct {
		runtime map[string]string
		ouID    string
	}{
		"user type unit only": {runtime: map[string]string{defaultOUIDKey: "ou-type"}, ouID: "ou-type"},
		"resolved unit first": {runtime: map[string]string{ouIDKey: "ou-1", defaultOUIDKey: "ou-type"}, ouID: "ou-1"},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			runtime := map[string]string{userAttributeEmail: "alex@example.com", common.RuntimeKeyInviter: "admin-1"}
			for k, v := range tc.runtime {
				runtime[k] = v
			}
			ctx := &providers.NodeContext{
				Context:  context.Background(),
				FlowType: providers.FlowTypeUserOnboarding, ExecutorMode: ExecutorModeGenerate, CurrentNodeID: "send",
				HandsOff: true, SharedRuntimeData: handoffData(), RuntimeData: runtime,
			}
			suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", mock.MatchedBy(
				func(req flowhandoff.IssueRequest) bool { return req.OUID == tc.ouID })).
				Return("secret", nil).Once()

			_, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_ContactFallsBackToTheMobileNumber() {
	for name, tc := range map[string]struct {
		runtime   map[string]string
		inputs    map[string]string
		attribute string
		value     string
	}{
		"mobile number": {inputs: map[string]string{common.AttributeMobileNumber: "+94771234567"},
			attribute: common.AttributeMobileNumber, value: "+94771234567"},
		"no contact": {inputs: map[string]string{}},
		"collected mobile number before a submitted email": {
			runtime:   map[string]string{common.AttributeMobileNumber: "+94771234567"},
			inputs:    map[string]string{userAttributeEmail: "other@example.com"},
			attribute: common.AttributeMobileNumber, value: "+94771234567"},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			runtime := tc.runtime
			if runtime == nil {
				runtime = map[string]string{}
			}
			ctx := &providers.NodeContext{FlowType: providers.FlowTypeInvitation, ExecutorMode: ExecutorModeGenerate,
				HandsOff: true, SharedRuntimeData: handoffData(), UserInputs: tc.inputs, RuntimeData: runtime}
			suite.links.EXPECT().IssueLink(mock.Anything, "inv-1", mock.MatchedBy(
				func(req flowhandoff.IssueRequest) bool {
					return req.ContactAttribute == tc.attribute && req.ContactValue == tc.value
				})).Return("secret", nil).Once()

			_, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Verify_ChecksTheTokenAgainstTheInvitation() {
	for _, tc := range []struct {
		name   string
		svcErr *tidcommon.ServiceError
		status providers.ExecutorStatus
		code   string
	}{
		{name: "valid", status: providers.ExecComplete},
		{name: "refused", svcErr: &flowhandoff.ErrorInvitationNotUsable, status: providers.ExecFailure,
			code: ErrInvalidInviteToken.Code},
	} {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutorMode: ExecutorModeVerify,
				UserInputs:   map[string]string{userInputInviteToken: "secret"},
				HandsOff:     true, SharedRuntimeData: handoffData(), RuntimeData: map[string]string{},
			}
			suite.recordBase.On("HasRequiredInputs", ctx, mock.Anything).Return(true)
			suite.links.EXPECT().VerifyLinkToken(mock.Anything, "inv-1", "secret").
				Return(tc.svcErr).Once()

			resp, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(tc.status, resp.Status)
			if tc.code != "" {
				suite.Equal(tc.code, resp.Error.Code)
			}
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Verify_AServerFailureIsAnError() {
	ctx := &providers.NodeContext{
		ExecutorMode: ExecutorModeVerify,
		UserInputs:   map[string]string{userInputInviteToken: "secret"},
		HandsOff:     true, SharedRuntimeData: handoffData(), RuntimeData: map[string]string{},
	}
	suite.recordBase.On("HasRequiredInputs", ctx, mock.Anything).Return(true)
	suite.links.EXPECT().VerifyLinkToken(mock.Anything, "inv-1", "secret").
		Return(&tidcommon.InternalServerError).Once()

	_, err := suite.recordExecutor.Execute(ctx)

	suite.Error(err)
}

func (suite *InviteExecutorTestSuite) TestRecord_Accept_ClosesTheInvitationForTheUser() {
	ctx := &providers.NodeContext{ExecutorMode: ExecutorModeAccept, HandsOff: true, SharedRuntimeData: handoffData(),
		RuntimeData: map[string]string{userAttributeUserID: "user-1"}}
	suite.links.EXPECT().Complete(mock.Anything, "inv-1", "user-1").Return(nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *InviteExecutorTestSuite) TestRecord_Generate_TheStepInputsNameTheContactAttribute() {
	for name, tc := range map[string]struct {
		inputs    []providers.Input
		runtime   map[string]string
		attribute string
		channel   string
	}{
		"email input": {inputs: []providers.Input{{Identifier: "workEmail", Type: providers.InputTypeEmail}},
			runtime:   map[string]string{"workEmail": "alex@example.com", userAttributeEmail: "other@example.com"},
			attribute: "workEmail", channel: flowhandoff.ChannelEmail},
		"phone input": {inputs: []providers.Input{{Identifier: "phone", Type: providers.InputTypePhone}},
			runtime: map[string]string{"phone": "+94771234567"}, attribute: "phone", channel: flowhandoff.ChannelSMS},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				FlowType: providers.FlowTypeInvitation, ExecutorMode: ExecutorModeGenerate,
				HandsOff: true, SharedRuntimeData: handoffData(), RuntimeData: tc.runtime, NodeInputs: tc.inputs,
			}
			suite.links.EXPECT().IssueLink(mock.Anything, "inv-1",
				mock.MatchedBy(func(req flowhandoff.IssueRequest) bool {
					return req.ContactAttribute == tc.attribute && req.ContactValue == tc.runtime[tc.attribute] &&
						req.Channel == tc.channel
				})).Return("secret", nil).Once()

			resp, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Accept_NeedsTheUser() {
	ctx := &providers.NodeContext{ExecutorMode: ExecutorModeAccept, HandsOff: true, SharedRuntimeData: handoffData(),
		RuntimeData: map[string]string{}}

	_, err := suite.recordExecutor.Execute(ctx)

	suite.Error(err, "a flow that accepts before a user is provisioned or identified is misconfigured")
}

func (suite *InviteExecutorTestSuite) TestRecord_Accept_AClosedInvitationFailsTheStep() {
	ctx := &providers.NodeContext{ExecutorMode: ExecutorModeAccept, HandsOff: true, SharedRuntimeData: handoffData(),
		RuntimeData: map[string]string{userAttributeUserID: "user-1"}}
	suite.links.EXPECT().Complete(mock.Anything, "inv-1", "user-1").
		Return(&flowhandoff.ErrorInvitationNotUsable).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrInvitationNotOpen.Code, resp.Error.Code)
}

func (suite *InviteExecutorTestSuite) TestRecord_Decline_ClosesTheInvitation() {
	ctx := &providers.NodeContext{ExecutorMode: ExecutorModeDecline, HandsOff: true, SharedRuntimeData: handoffData(),
		RuntimeData: map[string]string{}}
	suite.links.EXPECT().Decline(mock.Anything, "inv-1").Return(nil).Once()

	resp, err := suite.recordExecutor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *InviteExecutorTestSuite) TestRecord_Decline_AServerFailureIsAnError() {
	ctx := &providers.NodeContext{ExecutorMode: ExecutorModeDecline, HandsOff: true, SharedRuntimeData: handoffData(),
		RuntimeData: map[string]string{}}
	suite.links.EXPECT().Decline(mock.Anything, "inv-1").
		Return(&tidcommon.InternalServerError).Once()

	_, err := suite.recordExecutor.Execute(ctx)

	suite.Error(err)
}

func (suite *InviteExecutorTestSuite) TestRecord_AcceptAndDecline_WithoutAHandoffWriteNothing() {
	for _, mode := range []string{ExecutorModeAccept, ExecutorModeDecline} {
		suite.Run(mode, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{ExecutorMode: mode, RuntimeData: map[string]string{}}

			resp, err := suite.recordExecutor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (suite *InviteExecutorTestSuite) TestRecord_Decline_WithoutTheHandoffServiceWritesNothing() {
	ctx := &providers.NodeContext{ExecutorMode: ExecutorModeDecline, HandsOff: true, SharedRuntimeData: handoffData(),
		RuntimeData: map[string]string{}}

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}
