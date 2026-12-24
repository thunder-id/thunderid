// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"fmt"
	"testing"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/notification"
	notifcm "github.com/thunder-id/thunderid/internal/notification/common"
	notificationconfig "github.com/thunder-id/thunderid/internal/notification/config"
	"github.com/thunder-id/thunderid/internal/notificationtemplate"
	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/notification/notificationmock"
	"github.com/thunder-id/thunderid/tests/mocks/serverconfigmock"
	"github.com/thunder-id/thunderid/tests/testhelpers"
)

// Flow template property values (used directly as template handles).
const (
	emailUserInviteProperty = "user-invite"
	emailUserInviteHandle   = "user-invite"
	emailSelfRegProperty    = "self-registration"
	emailSelfRegHandle      = "self-registration"
	testDefaultSenderID     = "default-sender"
)

type EmailExecutorTestSuite struct {
	suite.Suite
	mockFlowFactory      *coremock.FlowFactoryInterfaceMock
	mockNotifSenderSvc   *notificationmock.NotificationSenderServiceInterfaceMock
	mockTemplateRenderer *notificationTemplateRendererMock
	mockEntityProvider   *entityprovidermock.EntityProviderInterfaceMock
	mockAuthnProvider    *managermock.AuthnProviderManagerMock
	mockServerConfig     *serverconfigmock.ServerConfigServiceMock
	executor             *emailExecutor
}

func (suite *EmailExecutorTestSuite) SetupTest() {
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockBaseExecutor := coremock.NewExecutorInterfaceMock(suite.T())
	suite.mockNotifSenderSvc = notificationmock.NewNotificationSenderServiceInterfaceMock(suite.T())
	suite.mockTemplateRenderer = newNotificationTemplateRendererMock(suite.T())
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.mockServerConfig = serverconfigmock.NewServerConfigServiceMock(suite.T())
	suite.mockServerConfig.On("GetMergedConfig", mock.Anything, string(serverconfig.ConfigNameNotification)).
		Return(notificationconfig.NotificationSectionConfig{DefaultEmailSenderID: testDefaultSenderID}, nil).Maybe()

	suite.mockFlowFactory.On("CreateExecutor",
		ExecutorNameEmailExecutor,
		providers.ExecutorTypeUtility,
		[]providers.Input{
			{Identifier: userAttributeEmail, Type: providers.InputTypeEmail, Required: true},
		},
		[]providers.Input{},
		mock.Anything,
	).Return(mockBaseExecutor)

	suite.executor = newEmailExecutor(
		suite.mockFlowFactory,
		suite.mockNotifSenderSvc,
		suite.mockTemplateRenderer,
		suite.mockEntityProvider,
		suite.mockAuthnProvider,
		suite.mockServerConfig,
	)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_UserInviteTemplate_Success() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"user@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueTrue, resp.AdditionalData[common.DataEmailSent])
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_SelfRegistration_InviteLinkNotExposed() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailSelfRegProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailSelfRegHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "Complete Your Registration",
		Body:    "<html><body>Click to register</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"user@example.com"},
		Subject: "Complete Your Registration",
		Body:    "<html><body>Click to register</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueTrue, resp.AdditionalData[common.DataEmailSent])
	suite.Empty(resp.AdditionalData[common.DataInviteLink])
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_UsesRuntimeRecipientOverUserInput() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			"email":                     "runtime@example.com",
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				"email":                     "runtime@example.com",
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"runtime@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_EmailFromRuntimeData() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: make(map[string]string),
		RuntimeData: map[string]string{
			"email":                     "runtime@example.com",
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				"email":                     "runtime@example.com",
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"runtime@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_MissingRecipient() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: make(map[string]string),
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal("Email recipient is required", resp.Error.Error.DefaultValue)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_MissingInviteLink() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: make(map[string]string),
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{Data: map[string]string{}},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"user@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_SelfRegistration_MissingInviteLink() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: make(map[string]string),
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailSelfRegProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailSelfRegHandle,
		notificationtemplate.RenderInput{Data: map[string]string{}},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "Complete Your Registration",
		Body:    "<html><body>Click to register</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"user@example.com"},
		Subject: "Complete Your Registration",
		Body:    "<html><body>Click to register</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_MissingTemplateProperty_Fails() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Contains(err.Error(), "missing required property: emailTemplate")
	suite.Nil(resp)
	suite.mockTemplateRenderer.AssertNumberOfCalls(suite.T(), "Resolve", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_EmptyTemplateString_Fails() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": "",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Contains(err.Error(), "email template property is empty in node configuration")
	suite.Nil(resp)
	suite.mockTemplateRenderer.AssertNumberOfCalls(suite.T(), "Resolve", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_InvalidTemplateType_ReturnsError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": 123,
		},
	}

	resp, err := suite.executor.Execute(ctx)
	if suite.Error(err) {
		suite.Contains(err.Error(), "invalid type for emailTemplate")
	}
	suite.Nil(resp)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_TemplateRenderError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(nil, &tidcommon.ServiceError{Code: "TMP-5000"})

	resp, err := suite.executor.Execute(ctx)
	if suite.Error(err) {
		suite.Contains(err.Error(), "failed to render email template: TMP-5000")
	}
	suite.Nil(resp)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NilTemplateRenderer() {
	mockBaseExecutor := coremock.NewExecutorInterfaceMock(suite.T())
	mockFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFactory.On("CreateExecutor",
		ExecutorNameEmailExecutor,
		providers.ExecutorTypeUtility,
		[]providers.Input{
			{Identifier: userAttributeEmail, Type: providers.InputTypeEmail, Required: true},
		},
		[]providers.Input{},
		mock.Anything,
	).Return(mockBaseExecutor)

	noServiceExecutor := newEmailExecutor(mockFactory, suite.mockNotifSenderSvc, nil, suite.mockEntityProvider,
		nil, nil)

	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	resp, err := noServiceExecutor.Execute(ctx)
	if suite.Error(err) {
		suite.Contains(err.Error(), "template renderer is not configured")
	}
	suite.Nil(resp)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ClientError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"user@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return(&notification.ErrorInvalidProvider)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailProviderNotConfigured.Error.DefaultValue, resp.Error.Error.DefaultValue)
	// Undelivered, the invite link goes to the screen that shows it instead.
	suite.Equal("https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		resp.AdditionalData[common.DataInviteLink])
}

// bestEffortContext is a send-mode node with a recipient and the named properties.
func bestEffortContext(properties map[string]interface{}) *providers.NodeContext {
	return &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs:     map[string]string{"email": "user@example.com"},
		NodeProperties: properties,
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_BestEffortCompletesWhenSendFails() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty, "bestEffort": true})
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle, mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Return(&notification.ErrorMessageDeliveryFailed)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Nil(resp.Error)
	suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
	suite.Nil(resp.SharedRuntimeData, "a best-effort send that failed must record no send")
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_BestEffortCompletesWithoutAUsableProvider() {
	for name, senderID := range map[string]string{"default sender unusable": "", "named sender unusable": "sender-1"} {
		suite.Run(name, func() {
			suite.SetupTest()
			properties := map[string]interface{}{"emailTemplate": emailUserInviteProperty, "bestEffort": true}
			wantSender := testDefaultSenderID
			if senderID != "" {
				properties["senderId"] = senderID
				wantSender = senderID
			}
			suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
				emailUserInviteHandle, mock.Anything).
				Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
			suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, wantSender, mock.Anything).
				Return(&notification.ErrorInvalidProvider).Once()

			resp, err := suite.executor.Execute(bestEffortContext(properties))

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_BestEffortCompletesWhenRenderFails() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty, "bestEffort": true})
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle, mock.Anything).
		Return(nil, &tidcommon.ServiceError{Code: "NTPL-404"})

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_BestEffortCompletesWithNoRecipient() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty, "bestEffort": true})
	ctx.UserInputs = nil

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_BestEffortCompletesWhenPreparationFails() {
	sendable := map[string]interface{}{"emailTemplate": emailUserInviteProperty, "bestEffort": true}
	lookupFails := bestEffortContext(sendable)
	lookupFails.UserInputs = nil
	lookupFails.RuntimeData = map[string]string{userAttributeUserID: "test-user-id"}
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
		nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "provider error", "system failure")).Once()
	noSender, noRenderer := *suite.executor, *suite.executor
	noSender.notifSenderSvc = nil
	noRenderer.templateRenderer = nil

	cases := []struct {
		name     string
		executor *emailExecutor
		ctx      *providers.NodeContext
	}{
		{name: "no sender service", executor: &noSender, ctx: bestEffortContext(sendable)},
		{name: "no template renderer", executor: &noRenderer, ctx: bestEffortContext(sendable)},
		{name: "recipient lookup", executor: suite.executor, ctx: lookupFails},
		{name: "missing template", executor: suite.executor,
			ctx: bestEffortContext(map[string]interface{}{"bestEffort": true})},
		{name: "empty template", executor: suite.executor,
			ctx: bestEffortContext(map[string]interface{}{"emailTemplate": "", "bestEffort": true})},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			resp, err := tc.executor.Execute(tc.ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_WithoutBestEffortASendFailureStillFails() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty})
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle, mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Return(&notification.ErrorInvalidProvider)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailProviderNotConfigured.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.Nil(resp.SharedRuntimeData, "a failed send must record no send")
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ClientErrorsBecomeProviderNotConfigured() {
	cases := []struct {
		name    string
		sendErr *tidcommon.ServiceError
	}{
		{"UnsupportedChannel", &notification.ErrorUnsupportedChannel},
		{"SenderTypeMismatch", &notification.ErrorRequestedSenderIsNotOfExpectedType},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()

			ctx := &providers.NodeContext{
				ExecutionID:  "test-execution-id",
				ExecutorMode: ExecutorModeSend,
				NodeInputs: []providers.Input{
					{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
				},
				UserInputs: map[string]string{
					"email": "user@example.com",
				},
				RuntimeData: map[string]string{
					common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
				},
				NodeProperties: map[string]interface{}{
					"emailTemplate": emailUserInviteProperty,
				},
			}

			suite.mockTemplateRenderer.On("Resolve",
				ctx.Context,
				notificationtemplate.ChannelTypeEmail,
				emailUserInviteHandle,
				notificationtemplate.RenderInput{
					Data: map[string]string{
						common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?" +
							"executionId=test&inviteToken=abc",
					},
				},
			).Return(&notificationtemplate.ResolvedContent{
				Subject: "You're Invited to Register",
				Body:    "<html><body>Complete Registration</body></html>",
			}, nil)

			expectedEmail := notifcm.EmailData{
				To:      []string{"user@example.com"},
				Subject: "You're Invited to Register",
				Body:    "<html><body>Complete Registration</body></html>",
				IsHTML:  true,
			}
			suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
				Return(tc.sendErr)

			resp, err := suite.executor.Execute(ctx)

			suite.NoError(err)
			suite.Equal(providers.ExecFailure, resp.Status)
			suite.Equal(ErrEmailProviderNotConfigured.Error.DefaultValue, resp.Error.Error.DefaultValue)
			suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_DeliveryFailureFailsTheStep() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"user@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return(&notification.ErrorMessageDeliveryFailed)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailDeliveryFailed.Code, resp.Error.Code)
	suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
	suite.Equal("https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		resp.AdditionalData[common.DataInviteLink], "the onboarding admin gets the link the email could not carry")
	suite.Nil(resp.SharedRuntimeData, "a failed send must record no send")
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ServerErrorReturnsError() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty})
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle, mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Return(&tidcommon.InternalServerError)

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NoProviderConfigured_ReturnsFailure() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		mock.Anything,
	).Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)

	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Return(&notification.ErrorSenderNotFound)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
	suite.Equal(ErrEmailProviderNotConfigured.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

// undeliveredLinkByFlowType maps each flow type to the invite link a failed send returns: only the user onboarding
// and invitation administrators get one, for the screen that shows it instead.
func undeliveredLinkByFlowType(link string) map[providers.FlowType]string {
	return map[providers.FlowType]string{
		providers.FlowTypeUserOnboarding: link,
		providers.FlowTypeInvitation:     link,
		providers.FlowTypeAdminInitiated: "",
		providers.FlowTypeRecovery:       "",
		providers.FlowTypeRegistration:   "",
		providers.FlowTypeSelf:           "",
		providers.FlowTypeAuthentication: "",
		"":                               "",
	}
}

// flowTypeTestName names a subtest after its flow type, or "no flow type" when it has none.
func flowTypeTestName(flowType providers.FlowType) string {
	if flowType == "" {
		return "no flow type"
	}
	return string(flowType)
}

// An undelivered link reaches only the screen of the administrator who sends a user onboarding or invitation
// invite; every other flow delivers its link by email alone.
func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NoProviderConfigured_UndeliveredLink() {
	link := "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc"
	for flowType, want := range undeliveredLinkByFlowType(link) {
		suite.Run(flowTypeTestName(flowType), func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID:  "test-execution-id",
				FlowType:     flowType,
				ExecutorMode: ExecutorModeSend,
				NodeInputs:   []providers.Input{{Identifier: "email", Type: providers.InputTypeEmail, Required: true}},
				UserInputs:   map[string]string{"email": "user@example.com"},
				RuntimeData:  map[string]string{common.RuntimeKeyInviteLink: link},
				NodeProperties: map[string]interface{}{
					"emailTemplate": emailUserInviteProperty,
				},
			}
			suite.mockTemplateRenderer.On("Resolve", ctx.Context, notificationtemplate.ChannelTypeEmail,
				emailUserInviteHandle, mock.Anything).
				Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
			suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
				Return(&notification.ErrorSenderNotFound)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecFailure, resp.Status)
			suite.Equal(ErrEmailProviderNotConfigured.Error.DefaultValue, resp.Error.Error.DefaultValue)
			suite.Equal(want, resp.AdditionalData[common.DataInviteLink])
		})
	}
}

// With no recipient to send to, the invite link likewise reaches only the user onboarding and invitation
// administrators.
func (suite *EmailExecutorTestSuite) TestExecute_SendMode_MissingRecipient_UndeliveredLink() {
	link := "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc"
	for flowType, want := range undeliveredLinkByFlowType(link) {
		suite.Run(flowTypeTestName(flowType), func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID:  "test-execution-id",
				FlowType:     flowType,
				ExecutorMode: ExecutorModeSend,
				NodeInputs:   []providers.Input{{Identifier: "email", Type: providers.InputTypeEmail, Required: true}},
				UserInputs:   map[string]string{},
				RuntimeData:  map[string]string{common.RuntimeKeyInviteLink: link},
				NodeProperties: map[string]interface{}{
					"emailTemplate": emailUserInviteProperty,
				},
			}

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecFailure, resp.Status)
			suite.Equal(ErrEmailRecipientMissing.Error.DefaultValue, resp.Error.Error.DefaultValue)
			suite.Equal(want, resp.AdditionalData[common.DataInviteLink])
			suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
		})
	}
}

// A configured senderId is used instead of the default sender.
func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ConfiguredSenderID() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": "USER_INVITE",
			"senderId":      "smtp-sender-001",
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		"USER_INVITE",
		mock.Anything,
	).Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)

	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, "smtp-sender-001", mock.Anything).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueTrue, resp.AdditionalData[common.DataEmailSent])
	suite.mockServerConfig.AssertNotCalled(suite.T(), "GetMergedConfig", mock.Anything, mock.Anything)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_BlankSenderIDUsesTheDefaultSender() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty, "senderId": "  "})
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle, mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Return((*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueTrue, resp.AdditionalData[common.DataEmailSent])
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_UnusableDefaultSenderFailsTheStepWithAWarning() {
	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty, "bestEffort": false})
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle, mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "s", Body: "b"}, nil)
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Return(&notification.ErrorSenderNotFound).Once()

	var resp *providers.ExecutorResponse
	var err error
	logs := testhelpers.CaptureLogs(suite.T(), "warn", func() {
		resp, err = suite.executor.Execute(ctx)
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailProviderNotConfigured.Code, resp.Error.Code)
	suite.Contains(logs, "the default email sender cannot be used")
	suite.Contains(logs, notification.ErrorSenderNotFound.Code)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NoSenderAndNoDefaultSender() {
	sections := map[string]any{
		"default sender empty":       notificationconfig.NotificationSectionConfig{},
		"notification section unset": nil,
	}
	for name, section := range sections {
		for _, bestEffort := range []bool{false, true} {
			suite.Run(fmt.Sprintf("%s, bestEffort %t", name, bestEffort), func() {
				suite.SetupTest()
				suite.mockServerConfig.ExpectedCalls = nil
				suite.mockServerConfig.On("GetMergedConfig", mock.Anything,
					string(serverconfig.ConfigNameNotification)).Return(section, nil).Once()
				ctx := bestEffortContext(map[string]interface{}{
					"emailTemplate": emailUserInviteProperty, "bestEffort": bestEffort})

				resp, err := suite.executor.Execute(ctx)

				suite.Require().NoError(err)
				suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
				if bestEffort {
					suite.Equal(providers.ExecComplete, resp.Status)
					suite.Nil(resp.Error)
				} else {
					suite.Equal(providers.ExecFailure, resp.Status)
					suite.Equal(ErrEmailProviderNotConfigured.Code, resp.Error.Code)
				}
				suite.mockTemplateRenderer.AssertNotCalled(suite.T(), "Resolve",
					mock.Anything, mock.Anything, mock.Anything, mock.Anything)
				suite.mockNotifSenderSvc.AssertNotCalled(suite.T(), "SendEmail",
					mock.Anything, mock.Anything, mock.Anything)
			})
		}
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_DefaultSenderReadFails() {
	suite.mockServerConfig.ExpectedCalls = nil
	suite.mockServerConfig.On("GetMergedConfig", mock.Anything, string(serverconfig.ConfigNameNotification)).
		Return(nil, &tidcommon.InternalServerError).Once()

	ctx := bestEffortContext(map[string]interface{}{"emailTemplate": emailUserInviteProperty})

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
	suite.mockNotifSenderSvc.AssertNotCalled(suite.T(), "SendEmail", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NonStringSenderID_ReturnsError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": "USER_INVITE",
			"senderId":      123,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NilSenderService_ReturnsError() {
	mockBaseExecutor := coremock.NewExecutorInterfaceMock(suite.T())
	mockFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFactory.On("CreateExecutor",
		ExecutorNameEmailExecutor,
		providers.ExecutorTypeUtility,
		[]providers.Input{
			{Identifier: userAttributeEmail, Type: providers.InputTypeEmail, Required: true},
		},
		[]providers.Input{},
		mock.Anything,
	).Return(mockBaseExecutor)

	noSenderExecutor := newEmailExecutor(mockFactory, nil, suite.mockTemplateRenderer, suite.mockEntityProvider,
		nil, nil)

	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs:     map[string]string{"email": "user@example.com"},
		NodeProperties: map[string]interface{}{"emailTemplate": "USER_INVITE"},
	}

	resp, err := noSenderExecutor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_CustomEmailIdentifier() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "workemail", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"workemail": "workmail@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:8090/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.assertExecuteSendSuccess(ctx, "workmail@example.com")
}

func (suite *EmailExecutorTestSuite) TestExecute_InvalidMode() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: "invalid",
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs:  make(map[string]string),
		RuntimeData: make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)
	if suite.Error(err) {
		suite.Contains(err.Error(), "invalid executor mode for EmailExecutor")
	}
	suite.Nil(resp)
}

func (suite *EmailExecutorTestSuite) assertExecuteSendSuccess(ctx *providers.NodeContext, expectedRecipient string) {
	// Dynamically build the strictly expected template data from the provided ctx
	expectedTemplateData := map[string]string{}
	if ctx.RuntimeData != nil {
		for k, v := range ctx.RuntimeData {
			expectedTemplateData[k] = fmt.Sprintf("%v", v)
		}
	}
	if ctx.Application.Name != "" {
		expectedTemplateData["appName"] = ctx.Application.Name
	}

	suite.mockTemplateRenderer.On("Resolve",
		mock.Anything,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{Data: expectedTemplateData},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited",
		Body:    "<html><body>Registration</body></html>",
	}, nil)

	var sentEmail notifcm.EmailData
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, mock.Anything).
		Run(func(args mock.Arguments) {
			sentEmail = args.Get(2).(notifcm.EmailData)
		}).Return(nil)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal([]string{expectedRecipient}, sentEmail.To)
	suite.Equal(map[string]string{common.RuntimeKeyDeliveredRecipients: deliveredTo(suite.T(), expectedRecipient)},
		resp.SharedRuntimeData, "a send must record where it went")
}

// A claim is only a fallback for the recipient, so an address the flow collected is not redirected to
// one the external party asserted.
func (suite *EmailExecutorTestSuite) TestResolveRecipientEmail_UserInputWinsOverExternalClaim() {
	ctx := &providers.NodeContext{
		UserInputs: map[string]string{"email": "entered@example.com"},
		RuntimeData: map[string]string{
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1",
				map[string]interface{}{"email": "claimed@example.com"}),
		},
	}

	recipient, err := suite.executor.resolveRecipientEmail(ctx, &providers.ExecutorResponse{}, log.GetLogger())

	suite.NoError(err)
	suite.Equal("entered@example.com", recipient)

	delete(ctx.UserInputs, "email")
	recipient, err = suite.executor.resolveRecipientEmail(ctx, &providers.ExecutorResponse{}, log.GetLogger())

	suite.NoError(err)
	suite.Equal("claimed@example.com", recipient)
}

func (suite *EmailExecutorTestSuite) TestResolveRecipientEmail_ConstantWinsOverEarlierValues() {
	ctx := &providers.NodeContext{
		NodeInputs:    []providers.Input{{Identifier: "email", Type: providers.InputTypeEmail, Constant: true}},
		UserInputs:    map[string]string{"email": "constant@example.com"},
		RuntimeData:   map[string]string{"email": "runtime@example.com"},
		ForwardedData: map[string]interface{}{"email": "forwarded@example.com"},
	}

	recipient, err := suite.executor.resolveRecipientEmail(ctx, &providers.ExecutorResponse{}, log.GetLogger())

	suite.NoError(err)
	suite.Equal("constant@example.com", recipient)

	ctx.NodeInputs[0].Constant = false
	recipient, err = suite.executor.resolveRecipientEmail(ctx, &providers.ExecutorResponse{}, log.GetLogger())

	suite.NoError(err)
	suite.Equal("forwarded@example.com", recipient)
}

func (suite *EmailExecutorTestSuite) TestResolveTemplateData_ExternalClaims() {
	ctx := &providers.NodeContext{
		Application: providers.Application{Name: "MyApp"},
		RuntimeData: map[string]string{
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1", map[string]interface{}{
				"userID": "victim-id",
				"name":   "Claimed",
				"mobile": float64(94771234567),
			}),
			"userID": "real-id",
			"name":   "",
			"code":   "",
		},
	}

	data := suite.executor.resolveTemplateData(ctx)

	suite.Equal("real-id", data["userID"], "runtime data must win over a claim of the same name")
	suite.Equal("Claimed", data["name"], "an empty runtime value must not hide the claim")
	suite.Contains(data, "code", "an empty runtime value with no claim behind it is still rendered")
	suite.Equal("94771234567", data["mobile"], "numeric claims render as the claim readers see them")
	suite.NotContains(data, common.RuntimeKeyExternalIdentity)
}

func TestEmailExecutorSuite(t *testing.T) {
	suite.Run(t, new(EmailExecutorTestSuite))
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ResolvesEmailFromForwardedData() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		ForwardedData: map[string]interface{}{
			userAttributeEmail: "forwarded@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"forwarded@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_UsesNodePropertiesAndForwardedData() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		ForwardedData: map[string]interface{}{
			userAttributeEmail: "forwarded@example.com",
			common.ForwardedDataKeyTemplateData: map[string]interface{}{
				"magicLink":  "https://localhost:5190/gate/signin?token=abc",
				"expiryTime": "5 minutes",
			},
		},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				"magicLink":  "https://localhost:5190/gate/signin?token=abc",
				"expiryTime": "5 minutes",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "Sign in to your account",
		Body:    "<html><body>Magic Link</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"forwarded@example.com"},
		Subject: "Sign in to your account",
		Body:    "<html><body>Magic Link</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ResolvesEmailUsingConfiguredInputIdentifier() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "workEmail", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"workEmail": "configured@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"configured@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ResolvesEmailFromEntityProvider() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "workEmail", Type: providers.InputTypeEmail, Required: true},
		},
		RuntimeData: map[string]string{
			userAttributeUserID:         "test-db-user-id",
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	mockEntity := &providers.Entity{
		ID:         "test-db-user-id",
		Attributes: []byte(`{"workEmail":"database-resolved@example.com"}`),
	}
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-db-user-id").Return(mockEntity, nil)

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{
			Data: map[string]string{
				userAttributeUserID:         "test-db-user-id",
				common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
			},
		},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
	}, nil)

	expectedEmail := notifcm.EmailData{
		To:      []string{"database-resolved@example.com"},
		Subject: "You're Invited to Register",
		Body:    "<html><body>Complete Registration</body></html>",
		IsHTML:  true,
	}
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID, expectedEmail).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ForwardedDataInvalidType() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		ForwardedData: map[string]interface{}{
			userAttributeEmail: 12345, // invalid type
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailRecipientMissing.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_EntityProviderMissingEmailAttribute() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "workEmail", Type: providers.InputTypeEmail, Required: true},
		},
		RuntimeData: map[string]string{
			userAttributeUserID:         "test-db-user-id",
			common.RuntimeKeyInviteLink: "https://localhost:5190/gate/invite?executionId=test&inviteToken=abc",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	mockEntity := &providers.Entity{
		ID:         "test-db-user-id",
		Attributes: []byte(`{"other":"data"}`),
	}
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-db-user-id").Return(mockEntity, nil)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailRecipientMissing.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_SkipDelivery() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		RuntimeData: map[string]string{
			common.RuntimeKeySkipDelivery: dataValueTrue,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(dataValueTrue, resp.AdditionalData[common.DataEmailSent])
	suite.Nil(resp.SharedRuntimeData, "a skipped send must record no send")
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_EntityProviderError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		RuntimeData: map[string]string{
			userAttributeUserID: "test-user-id",
		},
	}

	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
		nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "provider error", "system failure"))

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
	suite.Contains(err.Error(), "failed to fetch user from entity provider")
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_EntityProviderUserNotFound() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		RuntimeData: map[string]string{
			userAttributeUserID: "non-existent-user-id",
		},
	}

	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "non-existent-user-id").Return(
		nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeEntityNotFound, "user not found", "entity not found"))

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailRecipientMissing.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_NilEntityProvider_ReturnsError() {
	mockBaseExecutor := coremock.NewExecutorInterfaceMock(suite.T())
	mockFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFactory.On("CreateExecutor",
		ExecutorNameEmailExecutor,
		providers.ExecutorTypeUtility,
		[]providers.Input{
			{Identifier: userAttributeEmail, Type: providers.InputTypeEmail, Required: true},
		},
		[]providers.Input{},
		mock.Anything,
	).Return(mockBaseExecutor)

	noProviderExecutor := newEmailExecutor(mockFactory, suite.mockNotifSenderSvc, suite.mockTemplateRenderer,
		nil, nil, nil)

	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		RuntimeData: map[string]string{
			userAttributeUserID: "test-user-id",
		},
	}

	resp, err := noProviderExecutor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
	suite.Contains(err.Error(), "entity provider is not configured for recipient resolution")
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_CustomHandleFromNodeProperty() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		ForwardedData: map[string]interface{}{
			userAttributeEmail: "forwarded@example.com",
		},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			"emailTemplate": "non-existent-template",
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		"non-existent-template",
		notificationtemplate.RenderInput{Data: map[string]string{}},
	).Return(nil, &tidcommon.ServiceError{Code: "TMP-404"})

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Contains(err.Error(), "failed to render email template")
	suite.Nil(resp)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_MissingEmailInputConfig_FallsBackToDefault() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeSend,
		NodeInputs:   []providers.Input{},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{Data: map[string]string{}},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "Invite",
		Body:    "Welcome",
	}, nil)

	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID,
		mock.MatchedBy(func(d notifcm.EmailData) bool {
			return len(d.To) == 1 && d.To[0] == "user@example.com"
		})).Return(nil)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.NotNil(resp)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_ApplicationNameInTemplateData() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		FlowType:     providers.FlowTypeUserOnboarding,
		ExecutorMode: ExecutorModeSend,
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
		UserInputs: map[string]string{
			"email": "user@example.com",
		},
		NodeProperties: map[string]interface{}{
			"emailTemplate": emailUserInviteProperty,
		},
	}
	ctx.Application.Name = "Test Application"

	expectedTemplateData := map[string]string{
		"appName": "Test Application",
	}

	suite.mockTemplateRenderer.On("Resolve",
		ctx.Context,
		notificationtemplate.ChannelTypeEmail,
		emailUserInviteHandle,
		notificationtemplate.RenderInput{Data: expectedTemplateData},
	).Return(&notificationtemplate.ResolvedContent{
		Subject: "Test App Invite",
		Body:    "Welcome to Test App",
	}, nil)

	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID,
		mock.MatchedBy(func(d notifcm.EmailData) bool {
			return len(d.To) == 1 && d.To[0] == "user@example.com"
		})).Return(nil)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.NotNil(resp)
	suite.Equal(providers.ExecComplete, resp.Status)
}

// An email recipient an earlier node set wins over every other source of the address, and the send
// records it. A cleared recipient, or one set for another recipient type, leaves the address to the other
// sources.
func (suite *EmailExecutorTestSuite) TestExecute_SendMode_RecipientSetByAnEarlierNodeWins() {
	const set, runtime = "pinned@example.com", "runtime@example.com"
	for name, test := range map[string]struct {
		recipient string
		arrange   func(ctx *providers.NodeContext)
		want      string
	}{
		"over a constant input": {set, func(ctx *providers.NodeContext) {
			ctx.NodeInputs = []providers.Input{{Identifier: userAttributeEmail, Type: providers.InputTypeEmail,
				Constant: true}}
			ctx.UserInputs[userAttributeEmail] = "constant@example.com"
		}, set},
		"over forwarded data": {set, func(ctx *providers.NodeContext) {
			ctx.ForwardedData = map[string]interface{}{userAttributeEmail: "forwarded@example.com"}
		}, set},
		"over runtime data": {set, func(ctx *providers.NodeContext) {
			ctx.RuntimeData[userAttributeEmail] = "runtime@example.com"
		}, set},
		"over a user input": {set, func(ctx *providers.NodeContext) {
			ctx.UserInputs[userAttributeEmail] = "input@example.com"
		}, set},
		// The suite's entity provider mock fails the test if the profile is read.
		"over the profile": {set, func(ctx *providers.NodeContext) {
			ctx.RuntimeData[userAttributeUserID] = "test-user-id"
		}, set},
		"cleared": {"", func(ctx *providers.NodeContext) {
			ctx.RuntimeData[userAttributeEmail] = runtime
		}, runtime},
		"set for a mobile recipient": {"+94714627887", func(ctx *providers.NodeContext) {
			ctx.RuntimeData[common.RuntimeKeyRecipientType] = entitytypemodel.TypeMobile
			ctx.RuntimeData[userAttributeEmail] = runtime
		}, runtime},
		"set without a recipient type": {set, func(ctx *providers.NodeContext) {
			delete(ctx.RuntimeData, common.RuntimeKeyRecipientType)
			ctx.RuntimeData[userAttributeEmail] = runtime
		}, runtime},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID:  "test-execution-id",
				FlowType:     providers.FlowTypeSelf,
				ExecutorMode: ExecutorModeSend,
				UserInputs:   map[string]string{},
				RuntimeData: map[string]string{common.RuntimeKeyRecipientType: entitytypemodel.TypeEmail,
					common.RuntimeKeyExpectedRecipient: test.recipient},
				NodeProperties: map[string]interface{}{propertyKeyEmailTemplate: "otp"},
			}
			test.arrange(ctx)
			suite.expectEmail(test.want)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Equal(dataValueTrue, resp.AdditionalData[common.DataEmailSent])
			suite.Equal(map[string]string{common.RuntimeKeyDeliveredRecipients: deliveredTo(suite.T(), test.want)},
				resp.SharedRuntimeData, "the send must record where it went")
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_IdentifiedUserGetsTheStoredEmail() {
	const stored = "stored@example.com"
	for name, arrange := range map[string]func(ctx *providers.NodeContext){
		"over a user input": func(ctx *providers.NodeContext) {
			ctx.UserInputs[userAttributeEmail] = testOtherEmail
		},
		"over runtime data": func(ctx *providers.NodeContext) {
			ctx.RuntimeData[userAttributeEmail] = testOtherEmail
		},
		"over forwarded data": func(ctx *providers.NodeContext) {
			ctx.ForwardedData = map[string]interface{}{userAttributeEmail: testOtherEmail}
		},
		"over an external claim": func(ctx *providers.NodeContext) {
			ctx.RuntimeData[common.RuntimeKeyExternalIdentity] = externalIdentityEntry("idp-1", "sub-1",
				map[string]interface{}{userAttributeEmail: testOtherEmail})
		},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID:    "test-execution-id",
				FlowType:       providers.FlowTypeRecovery,
				ExecutorMode:   ExecutorModeSend,
				UserInputs:     map[string]string{},
				RuntimeData:    map[string]string{userAttributeUserID: "test-user-id"},
				NodeProperties: map[string]interface{}{propertyKeyEmailTemplate: "password-recovery"},
			}
			arrange(ctx)
			suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
				&providers.Entity{ID: "test-user-id", Attributes: []byte(`{"email":"` + stored + `"}`)}, nil)
			suite.expectEmail(stored)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_IdentifiedUserWithoutAnEmailGetsNothing() {
	ctx := &providers.NodeContext{
		ExecutionID:    "test-execution-id",
		FlowType:       providers.FlowTypeRecovery,
		ExecutorMode:   ExecutorModeSend,
		UserInputs:     map[string]string{userAttributeEmail: testOtherEmail},
		RuntimeData:    map[string]string{userAttributeUserID: "test-user-id"},
		NodeProperties: map[string]interface{}{propertyKeyEmailTemplate: "password-recovery"},
	}
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
		&providers.Entity{ID: "test-user-id", Attributes: []byte(`{"username":"testuser"}`)}, nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEmailRecipientMissing.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_SignedInUserWithoutAnEmail() {
	for name, test := range map[string]struct {
		signedInAs string
		sent       bool
	}{
		"signed in user gets the submitted email":     {signedInAs: "test-user-id", sent: true},
		"user signed in as someone else gets nothing": {signedInAs: "other-user-id"},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			authUser := newAuthenticatedAuthUser()
			ctx := &providers.NodeContext{
				ExecutionID:    "test-execution-id",
				ExecutorMode:   ExecutorModeSend,
				AuthUser:       authUser,
				UserInputs:     map[string]string{userAttributeEmail: testOtherEmail},
				RuntimeData:    map[string]string{userAttributeUserID: "test-user-id"},
				NodeProperties: map[string]interface{}{propertyKeyEmailTemplate: "magic-link"},
			}
			suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
				&providers.Entity{ID: "test-user-id", Attributes: []byte(`{"username":"testuser"}`)}, nil)
			suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, authUser).Return(authUser,
				&providers.EntityReference{EntityID: test.signedInAs}, (*tidcommon.ServiceError)(nil))
			if test.sent {
				suite.expectEmail(testOtherEmail)
			}

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			if test.sent {
				suite.Equal(providers.ExecComplete, resp.Status)
				return
			}
			suite.Equal(providers.ExecFailure, resp.Status)
			suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_AuthenticatedUserGetsTheStoredEmail() {
	for name, test := range map[string]struct {
		entityRef *providers.EntityReference
		svcErr    *tidcommon.ServiceError
		want      string
	}{
		"with a user account": {
			entityRef: &providers.EntityReference{EntityID: "test-user-id"},
			want:      "stored@example.com",
		},
		"without a user account": {want: testOtherEmail},
		"when the user isn't found": {
			svcErr: &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUP-1001"},
			want:   testOtherEmail,
		},
		"when the lookup fails": {svcErr: &tidcommon.InternalServerError},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			authUser := newAuthenticatedAuthUser()
			suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, authUser).
				Return(authUser, test.entityRef, test.svcErr)
			if test.entityRef != nil {
				suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
					&providers.Entity{ID: "test-user-id", Attributes: []byte(`{"email":"stored@example.com"}`)}, nil)
			}
			ctx := &providers.NodeContext{
				ExecutionID:    "test-execution-id",
				ExecutorMode:   ExecutorModeSend,
				AuthUser:       authUser,
				UserInputs:     map[string]string{userAttributeEmail: testOtherEmail},
				RuntimeData:    map[string]string{},
				NodeProperties: map[string]interface{}{propertyKeyEmailTemplate: "otp"},
			}
			if test.want == "" {
				_, err := suite.executor.Execute(ctx)

				suite.Error(err)
				suite.mockNotifSenderSvc.AssertNumberOfCalls(suite.T(), "SendEmail", 0)
				return
			}
			suite.expectEmail(test.want)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (suite *EmailExecutorTestSuite) TestExecute_SendMode_IdentifiedUserWithoutAnEmailGetsTheClaimedEmail() {
	ctx := &providers.NodeContext{
		ExecutionID:  "test-execution-id",
		ExecutorMode: ExecutorModeSend,
		UserInputs:   map[string]string{userAttributeEmail: testOtherEmail},
		RuntimeData: map[string]string{
			userAttributeUserID: "test-user-id",
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1",
				map[string]interface{}{userAttributeEmail: "claimed@example.com"}),
		},
		NodeProperties: map[string]interface{}{propertyKeyEmailTemplate: "otp"},
	}
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "test-user-id").Return(
		&providers.Entity{ID: "test-user-id", Attributes: []byte(`{"username":"testuser"}`)}, nil)
	suite.expectEmail("claimed@example.com")

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

// expectEmail expects one email to the given address.
func (suite *EmailExecutorTestSuite) expectEmail(recipient string) {
	suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
		mock.Anything, mock.Anything).
		Return(&notificationtemplate.ResolvedContent{Subject: "Code", Body: "code"}, nil).Once()
	suite.mockNotifSenderSvc.On("SendEmail", mock.Anything, testDefaultSenderID,
		mock.MatchedBy(func(email notifcm.EmailData) bool {
			return len(email.To) == 1 && email.To[0] == recipient
		})).Return((*tidcommon.ServiceError)(nil)).Once()
}

// testDeliveryEmail is the address the delivered-recipients tests send to.
const testDeliveryEmail = "user@example.com"

// testOtherEmail is an address that is not the user's stored email.
const testOtherEmail = "other@example.com"

// A send adds its recipient to the recipients sent to before it, once, and a list that does not decode
// fails the node before anything is sent.
func (suite *EmailExecutorTestSuite) TestSendAddsToTheDeliveredRecipients() {
	for name, test := range map[string]struct{ earlier, want string }{
		"a new recipient": {deliveredTo(suite.T(), "+94714627887"),
			deliveredTo(suite.T(), "+94714627887", testDeliveryEmail)},
		"a recipient already sent to": {deliveredTo(suite.T(), testDeliveryEmail),
			deliveredTo(suite.T(), testDeliveryEmail)},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := suite.deliveryContext(test.earlier)
			suite.expectEmail(testDeliveryEmail)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Equal(map[string]string{common.RuntimeKeyDeliveredRecipients: test.want}, resp.SharedRuntimeData)
		})
	}

	suite.Run("a list that does not decode", func() {
		suite.SetupTest()
		suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.Anything, mock.Anything).
			Return(&notificationtemplate.ResolvedContent{Subject: "Code", Body: "code"}, nil).Maybe()

		resp, err := suite.executor.Execute(suite.deliveryContext(testDeliveryEmail))

		suite.Error(err)
		suite.Nil(resp)
		suite.mockNotifSenderSvc.AssertNotCalled(suite.T(), "SendEmail", mock.Anything, mock.Anything, mock.Anything)
	})

	suite.Run("a list that does not decode on a best-effort node", func() {
		suite.SetupTest()
		suite.mockTemplateRenderer.On("Resolve", mock.Anything, notificationtemplate.ChannelTypeEmail,
			mock.Anything, mock.Anything).
			Return(&notificationtemplate.ResolvedContent{Subject: "Code", Body: "code"}, nil).Maybe()
		ctx := suite.deliveryContext(testDeliveryEmail)
		ctx.NodeProperties[propertyKeyBestEffort] = true

		resp, err := suite.executor.Execute(ctx)

		suite.Require().NoError(err)
		suite.Equal(providers.ExecComplete, resp.Status)
		suite.Equal(dataValueFalse, resp.AdditionalData[common.DataEmailSent])
		suite.Empty(resp.SharedRuntimeData, "a skipped send must list nothing")
		suite.mockNotifSenderSvc.AssertNotCalled(suite.T(), "SendEmail", mock.Anything, mock.Anything, mock.Anything)
	})
}

// deliveryContext is a send to testDeliveryEmail after earlier sends recorded as the delivered recipients.
func (suite *EmailExecutorTestSuite) deliveryContext(delivered string) *providers.NodeContext {
	return &providers.NodeContext{
		ExecutionID:       "test-execution-id",
		ExecutorMode:      ExecutorModeSend,
		UserInputs:        map[string]string{},
		RuntimeData:       map[string]string{userAttributeEmail: testDeliveryEmail},
		SharedRuntimeData: map[string]string{common.RuntimeKeyDeliveredRecipients: delivered},
		NodeProperties:    map[string]interface{}{propertyKeyEmailTemplate: "otp"},
	}
}
