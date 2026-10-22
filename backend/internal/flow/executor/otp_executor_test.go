// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/flow/common"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authn/otpmock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
)

const testOTPUserID = "user-abc-123"

type OTPExecutorTestSuite struct {
	suite.Suite
	mockOTPService     *otpmock.OTPAuthnServiceInterfaceMock
	mockAuthnProvider  *managermock.AuthnProviderManagerMock
	mockFlowFactory    *coremock.FlowFactoryInterfaceMock
	mockEntityProvider *entityprovidermock.EntityProviderInterfaceMock
	mockBaseExec       *coremock.ExecutorInterfaceMock
	executor           *otpExecutor
}

func TestOTPExecutorSuite(t *testing.T) {
	suite.Run(t, new(OTPExecutorTestSuite))
}

func (suite *OTPExecutorTestSuite) SetupTest() {
	suite.mockOTPService = otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())

	defaultInputs := []providers.Input{
		{
			Ref:        "otp_input",
			Identifier: userInputOTP,
			Type:       providers.InputTypeOTP,
			Required:   true,
		},
	}
	prerequisites := []providers.Input{
		{
			Identifier: common.RuntimeKeyOTPSessionToken,
			Type:       providers.InputTypeHidden,
			Required:   true,
		},
	}

	suite.mockBaseExec = coremock.NewExecutorInterfaceMock(suite.T())
	suite.mockBaseExec.On("GetName").Return(ExecutorNameOTPExecutor).Maybe()
	suite.mockBaseExec.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	suite.mockBaseExec.On("GetDefaultInputs").Return(defaultInputs).Maybe()
	suite.mockBaseExec.On("GetRequiredInputs", mock.Anything).Return(defaultInputs).Maybe()
	suite.mockBaseExec.On("GetPrerequisites").Return(prerequisites).Maybe()
	suite.mockBaseExec.On("ValidatePrerequisites", mock.Anything, mock.Anything, mock.Anything).Return(true).Maybe()

	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameOTPExecutor, providers.ExecutorTypeAuthentication,
		defaultInputs, prerequisites, mock.Anything).Return(suite.mockBaseExec)

	suite.executor = newOTPExecutor(suite.mockFlowFactory, suite.mockOTPService,
		suite.mockAuthnProvider, suite.mockEntityProvider, newAccessGuard(admitAllAccess(suite.T())))
	suite.executor.Executor = suite.mockBaseExec
}

// Generate mode tests

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_UserInputRequired_NoSearchAttrs() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-1",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Len(suite.T(), resp.Inputs, 1)
	assert.Equal(suite.T(), common.AttributeMobileNumber, resp.Inputs[0].Identifier)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_UserInputRequired_WhenNodeInputsEmpty() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-1b",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs:   nil,
		UserInputs:   map[string]string{},
		RuntimeData:  map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Len(suite.T(), resp.Inputs, 1)
	assert.Equal(suite.T(), common.AttributeMobileNumber, resp.Inputs[0].Identifier)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Success_UserIdentifiedAndOTPGenerated() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		mock.MatchedBy(func(attrs map[string]interface{}) bool {
			_, hasMobile := attrs[common.AttributeMobileNumber]
			return hasMobile
		})).Return(&userID, nil)

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-tok-1", "654321", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-2",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
			{Ref: "otp_input", Identifier: userInputOTP, Type: providers.InputTypeOTP, Required: true},
		},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData: map[string]string{common.RuntimeKeyOTPFailedVerifyCount: "2"},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-tok-1", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
	assert.Equal(suite.T(), "1", resp.RuntimeData[common.RuntimeKeyOTPAttemptCount])
	failedCount, reset := resp.RuntimeData[common.RuntimeKeyOTPFailedVerifyCount]
	assert.True(suite.T(), reset, "a new code must reset the wrong-code count")
	assert.Equal(suite.T(), "", failedCount)
	assert.Equal(suite.T(), "6", resp.AdditionalData[common.DataOTPLength])
	assert.Equal(suite.T(), "true", resp.AdditionalData[common.DataOTPNumericOnly])
	fwdData, ok := resp.ForwardedData[common.ForwardedDataKeyTemplateData].(map[string]interface{})
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), "654321", fwdData[common.ForwardedDataKeyOTPCode])
	assert.Equal(suite.T(), "5 minutes", fwdData[common.ForwardedDataKeyExpiryTime])
}

// heldOTPGenerate runs a generate step for a user the flow already resolved, as in a second factor,
// under the given governance answer.
func (suite *OTPExecutorTestSuite) heldOTPGenerate(governance providers.IdentityGovernanceProvider,
	runtime map[string]string) (*providers.ExecutorResponse, error) {
	suite.executor.accessGuard = newAccessGuard(governance)
	runtime[userAttributeUserID] = testOTPUserID
	return suite.executor.Execute(&providers.NodeContext{
		ExecutionID:  "exec-held",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{},
		RuntimeData:  runtime,
	})
}

// dispatchDecision expects one dispatch check of the resolved user's one-time password.
func (suite *OTPExecutorTestSuite) dispatchDecision(decision providers.AccessDecision,
	fault *tidcommon.ServiceError) providers.IdentityGovernanceProvider {
	return expectAccess(suite.T(), testOTPUserID, providers.AccessPlaneDispatch, providers.AuthenticationMethodOTP,
		decision, fault)
}

// A withheld code is generated but not delivered, so the step answers as a sent code does.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_HeldSkipsDelivery() {
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID, authnprovidercm.UserAttributeUserID,
		mock.Anything).Return("session-tok-1", "654321", int64(300), (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.heldOTPGenerate(suite.dispatchDecision(providers.AccessDecision{}, nil),
		map[string]string{})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Nil(resp.Error)
	suite.Equal("session-tok-1", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
	suite.Equal(dataValueTrue, resp.RuntimeData[common.RuntimeKeySkipDelivery])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_HeldStatesTheHold() {
	resp, err := suite.heldOTPGenerate(suite.dispatchDecision(
		providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended}, nil), map[string]string{})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrAccountSuspended.Code, resp.Error.Code)
	suite.mockOTPService.AssertNotCalled(suite.T(), "GenerateOTP",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_GovernanceFaultIsAnError() {
	resp, err := suite.heldOTPGenerate(suite.dispatchDecision(providers.AccessDecision{},
		&tidcommon.InternalServerError), map[string]string{})

	suite.Error(err)
	suite.Nil(resp)
	suite.mockOTPService.AssertNotCalled(suite.T(), "GenerateOTP",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A recovery flow checks the code at the recovery plane, where a lock gives way, so it is delivered.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_RecoveryFlowChecksTheRecoveryPlane() {
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testOTPUserID,
		providers.AccessPlaneRecovery, providers.AuthenticationMethodOTP,
		providers.AccessDecision{Admitted: true}, nil))
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID, authnprovidercm.UserAttributeUserID,
		mock.Anything).Return("session-tok-3", "654321", int64(300), (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(&providers.NodeContext{
		ExecutionID:  "exec-recovery",
		FlowType:     providers.FlowTypeRecovery,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{},
		RuntimeData:  map[string]string{userAttributeUserID: testOTPUserID},
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("session-tok-3", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
	suite.NotEqual(dataValueTrue, resp.RuntimeData[common.RuntimeKeySkipDelivery])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_ResendAfterHoldLiftsDelivers() {
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID, authnprovidercm.UserAttributeUserID,
		mock.Anything).Return("session-tok-2", "654321", int64(300), (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.heldOTPGenerate(admitAllAccess(suite.T()),
		map[string]string{common.RuntimeKeySkipDelivery: dataValueTrue})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("", resp.RuntimeData[common.RuntimeKeySkipDelivery])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PublishesConfiguredOTPLength() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&userID, nil)

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-tok-len-8", "12345678", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-otp-len-8",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		NodeProperties: map[string]interface{}{propertyKeyOTPLength: 8},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "8", resp.AdditionalData[common.DataOTPLength])
}

// The otpLength property is clamped by the OTP service and falls back to the server default when
// out of range, so the published length must come from the generated value rather than the property.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PublishedLengthFollowsGeneratedValue() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&userID, nil)

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-tok-clamped", "654321", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-otp-len-clamped",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		NodeProperties: map[string]interface{}{propertyKeyOTPLength: 99},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "6", resp.AdditionalData[common.DataOTPLength])
}

// The otpUseNumericOnly property is merged with the server default inside the OTP service, so the
// published flag must come from the generated value rather than the property.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PublishesNumericOnlyFalseForAlphanumericOTP() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&userID, nil)

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-tok-alnum", "K7GX2M", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-otp-alnum",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		NodeProperties: map[string]interface{}{propertyKeyOTPUseNumericOnly: false},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "6", resp.AdditionalData[common.DataOTPLength])
	assert.Equal(suite.T(), "false", resp.AdditionalData[common.DataOTPNumericOnly])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_MultipleInputs_IdentifiesUserByAllAttrs() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		mock.MatchedBy(func(attrs map[string]interface{}) bool {
			_, hasMobile := attrs[common.AttributeMobileNumber]
			_, hasEmail := attrs["email"]
			return hasMobile && hasEmail
		})).Return(&userID, nil)

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-tok-2", "111222", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-3",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
			{Ref: "email_input", Identifier: "email", Type: providers.InputTypeEmail, Required: true},
			{Ref: "otp_input", Identifier: userInputOTP, Type: providers.InputTypeOTP, Required: true},
		},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
			"email":                      "user@example.com",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-tok-2", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_UserNotFound_ReturnsFailure() {
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-4",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+9999999999",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.NotNil(suite.T(), resp.Error)
	assert.Equal(suite.T(), ErrEntityNotFound.Code, resp.Error.Code)
	assert.NotContains(suite.T(), resp.AdditionalData, common.DataOTPLength)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_UserNotFound_UsesMobileDestValue() {
	// A recipient that is not an entity ID is never checked.
	unchecked := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	suite.executor.accessGuard = newAccessGuard(unchecked)
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		mock.MatchedBy(func(attrs map[string]interface{}) bool {
			_, hasMobile := attrs[common.AttributeMobileNumber]
			return hasMobile
		})).Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, "+1234567890",
		common.AttributeMobileNumber, mock.Anything).
		Return("session-reg-1", "777888", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-reg-1",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
			{Ref: "otp_input", Identifier: userInputOTP, Type: providers.InputTypeOTP, Required: true},
		},
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-reg-1", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
	fwdData, ok := resp.ForwardedData[common.ForwardedDataKeyTemplateData].(map[string]interface{})
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), "777888", fwdData[common.ForwardedDataKeyOTPCode])
	assert.Equal(suite.T(), "5 minutes", fwdData[common.ForwardedDataKeyExpiryTime])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_UserNotFound_NoPhoneValue_ReturnsInputRequired() {
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		mock.MatchedBy(func(attrs map[string]interface{}) bool {
			_, hasUsername := attrs["username"]
			return hasUsername
		})).Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-reg-2",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "username_input", Identifier: "username", Type: providers.InputTypeText, Required: true},
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs: map[string]string{
			"username": "john",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
}

// A node that declares no inputs prompts for the default mobile number, so the number submitted at that
// prompt is the destination.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_NoNodeInputs_UsesDefaultMobileInput() {
	unchecked := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	suite.executor.accessGuard = newAccessGuard(unchecked)
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{common.AttributeMobileNumber: "+1234567890"}).
		Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})
	suite.mockOTPService.On("GenerateOTP", mock.Anything, "+1234567890",
		common.AttributeMobileNumber, mock.Anything).
		Return("session-reg-3", "777888", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-reg-3",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData:  map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-reg-3", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_MaxAttemptsReached_ReturnsFailure() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-5",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPAttemptCount: "3",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.NotNil(suite.T(), resp.Error)
	assert.NotContains(suite.T(), resp.AdditionalData, common.DataOTPLength)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_MaxAttemptsFromNodeProperties() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-5b",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeProperties: map[string]interface{}{
			common.NodePropertyMaxAttempts: "2",
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPAttemptCount: "2",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.NotNil(suite.T(), resp.Error)
}

// Verify mode tests

func (suite *OTPExecutorTestSuite) TestExecuteVerify_OTPInputRequired_WhenNoOTPProvided() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-6",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs:   map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPSessionToken: "session-tok-1",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.NotNil(suite.T(), resp.Error)
	assert.Equal(suite.T(), ErrInvalidOTP.Code, resp.Error.Code)
}

func (suite *OTPExecutorTestSuite) TestExecuteVerify_OTPInRuntimeDataButNotUserInputs_ReturnsInputRequired() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-otp-collision",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs:   map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPSessionToken: "session-tok-1",
			common.ForwardedDataKeyOTPCode:   "123456",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.NotNil(suite.T(), resp.Error)
	assert.Equal(suite.T(), ErrInvalidOTP.Code, resp.Error.Code)
}

func (suite *OTPExecutorTestSuite) TestExecuteVerify_Success() {
	userID := testOTPUserID

	suite.mockAuthnProvider.On("AuthenticateUser",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(
			providers.AuthUser{},
			providers.AuthenticatedClaims{userAttributeUserID: userID},
			(*tidcommon.ServiceError)(nil),
		)

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-7",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputOTP: "654321",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPSessionToken: "session-tok-1",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
	assert.Equal(suite.T(), userID, resp.RuntimeData[userAttributeUserID])
}

// Every refusal re-prompts; only a stated hold replaces the wrong-code error.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_RefusalsRepromptWithTheirError() {
	cases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{name: "wrong code", svcErr: &authnprovidermgr.ErrorAuthenticationFailed, wantCode: ErrInvalidOTP.Code},
		{name: "invalid request", svcErr: &authnprovidermgr.ErrorInvalidRequest, wantCode: ErrInvalidOTP.Code},
		{name: "stated lock", svcErr: &authnprovidermgr.ErrorAccountLocked, wantCode: ErrAccountLocked.Code},
		{name: "stated suspension", svcErr: &authnprovidermgr.ErrorAccountSuspended,
			wantCode: ErrAccountSuspended.Code},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.mockAuthnProvider.On("AuthenticateUser",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
				mock.Anything).
				Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil), tc.svcErr)

			resp, err := suite.executor.Execute(&providers.NodeContext{
				ExecutionID:  "exec-8",
				FlowType:     providers.FlowTypeAuthentication,
				ExecutorMode: ExecutorModeVerify,
				UserInputs:   map[string]string{userInputOTP: "000000"},
				RuntimeData: map[string]string{
					common.RuntimeKeyOTPSessionToken: "session-tok-1",
				},
			})

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
			assert.NotNil(suite.T(), resp.Error)
			assert.Equal(suite.T(), tc.wantCode, resp.Error.Code)
		})
	}
}

func (suite *OTPExecutorTestSuite) TestExecuteVerify_MissingSessionToken_AsksForTheCodeAgain() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-9",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputOTP: "654321",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Require().NotNil(resp.Error)
	suite.Equal(ErrInvalidOTP.Code, resp.Error.Code)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *OTPExecutorTestSuite) TestExecuteVerify_PrerequisiteNotMet_ReturnsFailure() {
	freshMock := coremock.NewExecutorInterfaceMock(suite.T())
	freshMock.On("ValidatePrerequisites", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			execResp, _ := args.Get(1).(*providers.ExecutorResponse)
			if execResp != nil {
				execResp.Status = providers.ExecFailure
			}
		}).Return(false)

	exec := &otpExecutor{
		Executor:       freshMock,
		entityProvider: suite.mockEntityProvider,
		otpService:     suite.mockOTPService,
		authnProvider:  suite.mockAuthnProvider,
		logger:         suite.executor.logger,
	}

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-prereq",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputOTP: "654321",
		},
		RuntimeData: map[string]string{},
	}

	resp, err := exec.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	freshMock.AssertNotCalled(suite.T(), "HasRequiredInputs", mock.Anything, mock.Anything)
}

// Invalid mode

func (suite *OTPExecutorTestSuite) TestExecute_InvalidMode_ReturnsError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-10",
		ExecutorMode: "unknown",
		UserInputs:   map[string]string{},
		RuntimeData:  map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.NotNil(suite.T(), resp)
}

// buildSearchAttributes

func (suite *OTPExecutorTestSuite) TestBuildSearchAttributes_SkipsOTPIdentifier() {
	ctx := &providers.NodeContext{
		NodeInputs: []providers.Input{
			{Identifier: userInputOTP, Type: providers.InputTypeOTP},
			{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone},
		},
		UserInputs: map[string]string{
			userInputOTP:                 "123456",
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData:   map[string]string{},
		ForwardedData: map[string]interface{}{},
	}

	attrs := suite.executor.buildSearchAttributes(ctx)

	assert.NotContains(suite.T(), attrs, userInputOTP)
	assert.Contains(suite.T(), attrs, common.AttributeMobileNumber)
	assert.Equal(suite.T(), "+1234567890", attrs[common.AttributeMobileNumber])
}

func (suite *OTPExecutorTestSuite) TestBuildSearchAttributes_FallsBackToRuntimeData() {
	ctx := &providers.NodeContext{
		NodeInputs: []providers.Input{
			{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone},
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			common.AttributeMobileNumber: "+9876543210",
		},
		ForwardedData: map[string]interface{}{},
	}

	attrs := suite.executor.buildSearchAttributes(ctx)

	assert.Equal(suite.T(), "+9876543210", attrs[common.AttributeMobileNumber])
}

func (suite *OTPExecutorTestSuite) TestBuildSearchAttributes_FallsBackToMobileNumber_WhenNodeInputsEmpty() {
	ctx := &providers.NodeContext{
		NodeInputs: nil,
		UserInputs: map[string]string{
			common.AttributeMobileNumber: "+1234567890",
		},
		RuntimeData:   map[string]string{},
		ForwardedData: map[string]interface{}{},
	}

	attrs := suite.executor.buildSearchAttributes(ctx)

	assert.Contains(suite.T(), attrs, common.AttributeMobileNumber)
	assert.Equal(suite.T(), "+1234567890", attrs[common.AttributeMobileNumber])
}

// getGenerateInputs tests

func (suite *OTPExecutorTestSuite) TestGetGenerateInputs_ReturnsNodeInputs_WhenNonEmpty() {
	ctx := &providers.NodeContext{
		NodeInputs: []providers.Input{
			{Identifier: "email", Type: providers.InputTypeEmail, Required: true},
		},
	}

	inputs := suite.executor.getGenerateInputs(ctx)

	assert.Equal(suite.T(), ctx.NodeInputs, inputs)
}

func (suite *OTPExecutorTestSuite) TestGetGenerateInputs_ReturnsMobileNumberFallback_WhenEmpty() {
	ctx := &providers.NodeContext{NodeInputs: nil}

	inputs := suite.executor.getGenerateInputs(ctx)

	assert.Len(suite.T(), inputs, 1)
	assert.Equal(suite.T(), common.AttributeMobileNumber, inputs[0].Identifier)
	assert.Equal(suite.T(), providers.InputTypePhone, inputs[0].Type)
	assert.True(suite.T(), inputs[0].Required)
}

// resolveUserID: authenticated user path

func (suite *OTPExecutorTestSuite) TestResolveUserID_AuthenticatedUser_ReturnsEntityID() {
	entityID := testOTPUserID
	authUser := providers.AuthUser{}
	authUser.SetStateFor("default", providers.AuthState{
		EntityReference: &providers.EntityReference{EntityID: entityID},
		Attributes:      &providers.AttributesResponse{},
	})

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: entityID}, (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-auth-user",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		AuthUser:     authUser,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, entityID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-auth-tok", "112233", int64(300), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-auth-tok", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

func (suite *OTPExecutorTestSuite) TestResolveUserID_AuthenticatedUser_EntityRefError_FallsThrough() {
	authUser := providers.AuthUser{}
	authUser.SetStateFor("default", providers.AuthState{
		EntityReference: &providers.EntityReference{EntityID: "some-id"},
		Attributes:      &providers.AttributesResponse{},
	})

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.EntityReference)(nil), &tidcommon.InternalServerError)

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		mock.MatchedBy(func(attrs map[string]interface{}) bool {
			_, hasMobile := attrs[common.AttributeMobileNumber]
			return hasMobile
		})).Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-auth-err",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		AuthUser:     authUser,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityNotFound.Code, resp.Error.Code)
}

// A federated identity with no local user yet resolves to no reference and no error, so the user is
// identified from the inputs instead.
func (suite *OTPExecutorTestSuite) TestResolveUserID_AuthenticatedUser_UnresolvedEntityRef_FallsThrough() {
	authUser := providers.AuthUser{}
	authUser.SetStateFor("default", providers.AuthState{
		EntityReferenceToken: "pending-federated-identity",
		Attributes:           &providers.AttributesResponse{},
	})

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, (*providers.EntityReference)(nil), (*tidcommon.ServiceError)(nil))

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		mock.MatchedBy(func(attrs map[string]interface{}) bool {
			_, hasMobile := attrs[common.AttributeMobileNumber]
			return hasMobile
		})).Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-auth-unresolved",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		AuthUser:     authUser,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityNotFound.Code, resp.Error.Code)
}

// resolveUserID: IdentifyEntity returns non-nil pointer to empty string

func (suite *OTPExecutorTestSuite) TestResolveUserID_IdentifyEntityReturnsEmptyString_ReturnsFailure() {
	emptyID := ""
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&emptyID, nil)

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-empty-id",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData: map[string]string{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityNotFound.Code, resp.Error.Code)
}

// buildSearchAttributes: ForwardedData fallback path

func (suite *OTPExecutorTestSuite) TestBuildSearchAttributes_FallsBackToForwardedData() {
	ctx := &providers.NodeContext{
		NodeInputs: []providers.Input{
			{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		ForwardedData: map[string]interface{}{
			common.AttributeMobileNumber: "+5551234567",
		},
	}

	attrs := suite.executor.buildSearchAttributes(ctx)

	assert.Equal(suite.T(), "+5551234567", attrs[common.AttributeMobileNumber])
}

// executeGenerate: GenerateOTP service error path

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_GenerateOTPError_ReturnsError() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&userID, nil)

	svcErr := tidcommon.ServiceError{
		Code:             "OTP-ERR",
		ErrorDescription: tidcommon.I18nMessage{DefaultValue: "otp generation failed"},
	}
	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("", "", int64(0), &svcErr)

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-gen-err",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData: map[string]string{},
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
}

// validateAttempts: invalid count string

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_InvalidAttemptCount_ReturnsError() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-bad-count",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPAttemptCount: "not-a-number",
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
}

// getMaxOTPAttempts: int and float64 NodeProperties

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_MaxAttemptsFromNodeProperties_IntType() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-max-int",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeProperties: map[string]interface{}{
			common.NodePropertyMaxAttempts: 1,
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPAttemptCount: "1",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_MaxAttemptsFromNodeProperties_Float64Type() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-max-float",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeProperties: map[string]interface{}{
			common.NodePropertyMaxAttempts: float64(1),
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPAttemptCount: "1",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_MaxAttemptsFromNodeProperties_InvalidStringFallsBack() {
	userID := testOTPUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&userID, nil)
	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, userID, authnprovidercm.UserAttributeUserID,
		mock.Anything).
		Return("session-tok-fb", "999111", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-max-invalid",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeProperties: map[string]interface{}{
			common.NodePropertyMaxAttempts: "not-a-number",
		},
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData: map[string]string{common.RuntimeKeyOTPAttemptCount: "0"},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

// resolveOTPDestination: RuntimeData and ForwardedData paths

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_DestinationFromRuntimeData() {
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, "+9876543210",
		common.AttributeMobileNumber, mock.Anything).
		Return("session-rt", "445566", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-reg-rt",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			common.AttributeMobileNumber: "+9876543210",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-rt", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_DestinationFromForwardedData() {
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound})

	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, "+1112223333",
		common.AttributeMobileNumber, mock.Anything).
		Return("session-fwd", "334455", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-reg-fwd",
		FlowType:     providers.FlowTypeRegistration,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		ForwardedData: map[string]interface{}{
			common.AttributeMobileNumber: "+1112223333",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-fwd", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Authentication_ClaimDoesNotIdentifyUser() {
	ctx := &providers.NodeContext{
		ExecutionID:  "exec-claim-auth",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-a", "sub-1",
				map[string]interface{}{common.AttributeMobileNumber: "+1234567890"}),
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Empty(suite.T(), resp.Inputs)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
	suite.mockOTPService.AssertNotCalled(suite.T(), "GenerateOTP",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Authentication_AsksForInputTheClaimsDoNotSupply() {
	username := providers.Input{Identifier: "username", Type: providers.InputTypeText, Required: true}
	optionalUsername := username
	optionalUsername.Required = false
	mobile := providers.Input{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone, Required: true}
	cases := []struct {
		name       string
		inputs     []providers.Input
		claims     map[string]interface{}
		wantStatus providers.ExecutorStatus
	}{
		{
			name: "required input missing", inputs: []providers.Input{username, mobile},
			claims:     map[string]interface{}{common.AttributeMobileNumber: "+1234567890"},
			wantStatus: providers.ExecUserInputRequired,
		},
		{
			name: "only an optional input missing", inputs: []providers.Input{optionalUsername, mobile},
			claims:     map[string]interface{}{common.AttributeMobileNumber: "+1234567890"},
			wantStatus: providers.ExecFailure,
		},
		{
			name: "every input claimed", inputs: []providers.Input{username, mobile},
			claims: map[string]interface{}{
				common.AttributeMobileNumber: "+1234567890", "username": "claimed",
			},
			wantStatus: providers.ExecFailure,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			resp, err := suite.executor.Execute(&providers.NodeContext{
				ExecutionID:  "exec-claim-partial",
				FlowType:     providers.FlowTypeAuthentication,
				ExecutorMode: ExecutorModeGenerate,
				NodeInputs:   tc.inputs,
				UserInputs:   map[string]string{},
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-a", "sub-1", tc.claims),
				},
			})

			suite.Require().NoError(err)
			suite.Equal(tc.wantStatus, resp.Status)
			if tc.wantStatus == providers.ExecUserInputRequired {
				suite.Nil(resp.Error)
				suite.Equal(tc.inputs, resp.Inputs)
				return
			}
			suite.Require().NotNil(resp.Error)
			suite.Empty(resp.Inputs)
		})
	}
}

func (suite *OTPExecutorTestSuite) TestResolveOTPDestination_ClaimIsAFallbackAcrossInputs() {
	mobile := providers.Input{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone}
	email := providers.Input{Identifier: common.AttributeEmail, Type: providers.InputTypeEmail}
	claim := externalIdentityEntry("idp-a", "sub-1",
		map[string]interface{}{common.AttributeMobileNumber: "+1234567890"})
	cases := []struct {
		name        string
		userInputs  map[string]string
		runtimeData map[string]string
		forwarded   map[string]interface{}
		wantAttr    string
		wantValue   string
	}{
		{
			name:       "typed value of a later input",
			userInputs: map[string]string{common.AttributeEmail: "typed@example.com"},
			wantAttr:   common.AttributeEmail, wantValue: "typed@example.com",
		},
		{
			name:        "runtime value of a later input",
			runtimeData: map[string]string{common.AttributeEmail: "runtime@example.com"},
			wantAttr:    common.AttributeEmail, wantValue: "runtime@example.com",
		},
		{
			name:      "claim over a forwarded value",
			forwarded: map[string]interface{}{common.AttributeMobileNumber: "+1999999999"},
			wantAttr:  common.AttributeMobileNumber, wantValue: "+1234567890",
		},
		{name: "claim alone", wantAttr: common.AttributeMobileNumber, wantValue: "+1234567890"},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			runtimeData := map[string]string{common.RuntimeKeyExternalIdentity: claim}
			for key, value := range tc.runtimeData {
				runtimeData[key] = value
			}
			attr, value := suite.executor.resolveOTPDestination(&providers.NodeContext{
				NodeInputs:    []providers.Input{mobile, email},
				UserInputs:    tc.userInputs,
				RuntimeData:   runtimeData,
				ForwardedData: tc.forwarded,
			})
			suite.Equal(tc.wantAttr, attr)
			suite.Equal(tc.wantValue, value)
		})
	}
}

// A code goes to a contact only a claim supplies unless the one user holding it is held. That user is
// never recorded as the user the flow acts on.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_DestinationFromClaim() {
	owner := testOTPUserID
	cases := []struct {
		name string
		// ownerID and lookupErr are the answer to the lookup of the contact's owner.
		ownerID    *string
		lookupErr  *entityprovider.EntityProviderError
		decision   *providers.AccessDecision
		wantStatus providers.ExecutorStatus
		wantSkip   bool
		wantError  string
		wantErr    bool
	}{
		{
			name:       "nobody holds the contact",
			lookupErr:  &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound},
			wantStatus: providers.ExecComplete,
		},
		{
			name:       "several users hold the contact",
			lookupErr:  &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeAmbiguousEntity},
			wantStatus: providers.ExecComplete,
		},
		{
			name: "holder admitted", ownerID: &owner, decision: &providers.AccessDecision{Admitted: true},
			wantStatus: providers.ExecComplete,
		},
		{
			name: "holder held, hold not stated", ownerID: &owner, decision: &providers.AccessDecision{},
			wantStatus: providers.ExecComplete, wantSkip: true,
		},
		{
			name: "holder suspended", ownerID: &owner,
			decision:   &providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended},
			wantStatus: providers.ExecFailure, wantError: ErrAccountSuspended.Code,
		},
		{
			name:      "lookup failed",
			lookupErr: &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeSystemError},
			wantErr:   true,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
				map[string]interface{}{common.AttributeMobileNumber: "+1234567890"}).
				Return(tc.ownerID, tc.lookupErr).Once()
			if tc.decision != nil {
				suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testOTPUserID,
					providers.AccessPlaneRecovery, providers.AuthenticationMethodOTP, *tc.decision, nil))
			}
			if tc.wantStatus == providers.ExecComplete {
				suite.mockOTPService.On("GenerateOTP", mock.Anything, "+1234567890",
					common.AttributeMobileNumber, mock.Anything).
					Return("session-claim", "556677", int64(300), (*tidcommon.ServiceError)(nil)).Once()
			}

			resp, err := suite.executor.Execute(&providers.NodeContext{
				ExecutionID:  "exec-reg-claim",
				FlowType:     providers.FlowTypeRegistration,
				ExecutorMode: ExecutorModeGenerate,
				NodeInputs: []providers.Input{
					{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
						Type: providers.InputTypePhone, Required: true},
				},
				UserInputs: map[string]string{},
				RuntimeData: map[string]string{
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-a", "sub-1",
						map[string]interface{}{common.AttributeMobileNumber: "+1234567890"}),
				},
			})

			suite.Require().Equal(tc.wantErr, err != nil)
			if tc.wantErr {
				return
			}
			suite.Equal(tc.wantStatus, resp.Status)
			suite.Empty(resp.Inputs)
			suite.NotContains(resp.RuntimeData, userAttributeUserID)
			suite.Equal(tc.wantSkip, resp.RuntimeData[common.RuntimeKeySkipDelivery] == dataValueTrue)
			if tc.wantError != "" {
				suite.Require().NotNil(resp.Error)
				suite.Equal(tc.wantError, resp.Error.Code)
				return
			}
			suite.Equal("session-claim", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
		})
	}
}

// A search that matched nobody covered the contact only when it searched on that contact alone, so a
// contact entered next to another attribute still has its owner checked for a hold.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_Registration_ChecksOwnerOfContactSearchedWithOthers() {
	owner := testOTPUserID
	notFound := &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeEntityNotFound}
	contact := map[string]interface{}{common.AttributeMobileNumber: "+1234567890"}
	cases := []struct {
		name       string
		userInputs map[string]string
		forwarded  map[string]interface{}
		// claim is the mobile number the external identity carries.
		claim    string
		searched map[string]interface{}
		wantSkip bool
	}{
		{
			name:       "searched with another attribute",
			userInputs: map[string]string{common.AttributeMobileNumber: "+1234567890", "username": "newcomer"},
			searched: map[string]interface{}{
				common.AttributeMobileNumber: "+1234567890", "username": "newcomer",
			},
			wantSkip: true,
		},
		{
			name:      "searched with another value",
			forwarded: map[string]interface{}{common.AttributeMobileNumber: "+1999999999"},
			claim:     "+1234567890",
			searched:  map[string]interface{}{common.AttributeMobileNumber: "+1999999999"},
			wantSkip:  true,
		},
		{
			name:       "searched alone",
			userInputs: map[string]string{common.AttributeMobileNumber: "+1234567890"},
			searched:   contact,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, tc.searched).
				Return((*string)(nil), notFound).Once()
			if tc.wantSkip {
				suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, contact).
					Return(&owner, (*entityprovider.EntityProviderError)(nil)).Once()
				suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testOTPUserID,
					providers.AccessPlaneRecovery, providers.AuthenticationMethodOTP, providers.AccessDecision{}, nil))
			}
			suite.mockOTPService.On("GenerateOTP", mock.Anything, "+1234567890",
				common.AttributeMobileNumber, mock.Anything).
				Return("session-contact", "556677", int64(300), (*tidcommon.ServiceError)(nil)).Once()

			runtimeData := map[string]string{}
			if tc.claim != "" {
				runtimeData[common.RuntimeKeyExternalIdentity] = externalIdentityEntry("idp-a", "sub-1",
					map[string]interface{}{common.AttributeMobileNumber: tc.claim})
			}
			resp, err := suite.executor.Execute(&providers.NodeContext{
				ExecutionID:  "exec-reg-contact",
				FlowType:     providers.FlowTypeRegistration,
				ExecutorMode: ExecutorModeGenerate,
				NodeInputs: []providers.Input{
					{Identifier: "username", Type: providers.InputTypeText, Required: true},
					{Identifier: common.AttributeMobileNumber, Type: providers.InputTypePhone, Required: true},
				},
				UserInputs:    tc.userInputs,
				RuntimeData:   runtimeData,
				ForwardedData: tc.forwarded,
			})

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.NotContains(resp.RuntimeData, userAttributeUserID)
			suite.Equal(tc.wantSkip, resp.RuntimeData[common.RuntimeKeySkipDelivery] == dataValueTrue)
			suite.mockEntityProvider.AssertExpectations(suite.T())
		})
	}
}

// resolveUserID: userID already in RuntimeData (early return path)

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_UserIDAlreadyInRuntimeData() {
	suite.mockOTPService.On("GenerateOTP",
		mock.Anything, testOTPUserID,
		authnprovidercm.UserAttributeUserID, mock.Anything).
		Return("session-cached", "221100", int64(300), (*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-cached-uid",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			"userID": testOTPUserID,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "session-cached", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

// resolveUserID: non-EntityNotFound provider error propagates up

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_IdentifyEntitySystemError_ReturnsError() {
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return((*string)(nil), &entityprovider.EntityProviderError{Code: entityprovider.ErrorCodeSystemError})

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-sys-err",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		NodeInputs: []providers.Input{
			{Ref: "mobile_input", Identifier: common.AttributeMobileNumber,
				Type: providers.InputTypePhone, Required: true},
		},
		UserInputs:  map[string]string{common.AttributeMobileNumber: "+1234567890"},
		RuntimeData: map[string]string{},
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
}

// getAuthenticatedUser: AuthenticateUser returns an unexpected (non-auth-failed) error

func (suite *OTPExecutorTestSuite) TestExecuteVerify_AuthenticateUserUnexpectedError_ReturnsError() {
	unexpectedErr := tidcommon.ServiceError{
		Code:             "AUTHN-9999",
		ErrorDescription: tidcommon.I18nMessage{DefaultValue: "unexpected authn error"},
	}
	suite.mockAuthnProvider.On("AuthenticateUser",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(
			providers.AuthUser{},
			providers.AuthenticatedClaims(nil),
			&unexpectedErr,
		)

	ctx := &providers.NodeContext{
		ExecutionID:  "exec-verify-unexpected",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs: map[string]string{
			userInputOTP: "654321",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyOTPSessionToken: "session-tok-1",
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
}

// --- resolveOTPProperties tests ---

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_AllValid() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength:                8,
			propertyKeyOTPUseNumericOnly:        true,
			propertyKeyOTPValidityPeriodSeconds: 120,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.Length)
	suite.Equal(8, *cfg.Length)
	suite.NotNil(cfg.UseNumericOnly)
	suite.True(*cfg.UseNumericOnly)
	suite.NotNil(cfg.ValidityPeriodSeconds)
	suite.Equal(120, *cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_NoProperties() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.Nil(cfg)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_OnlyLength() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength: 6,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.Length)
	suite.Equal(6, *cfg.Length)
	suite.Nil(cfg.UseNumericOnly)
	suite.Nil(cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_OnlyNumericOnly() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPUseNumericOnly: false,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.Nil(cfg.Length)
	suite.NotNil(cfg.UseNumericOnly)
	suite.False(*cfg.UseNumericOnly)
	suite.Nil(cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_OnlyValidity() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPValidityPeriodSeconds: 60,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.Nil(cfg.Length)
	suite.Nil(cfg.UseNumericOnly)
	suite.NotNil(cfg.ValidityPeriodSeconds)
	suite.Equal(60, *cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_LengthBelowMin() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength: 3,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.Length)
	suite.Equal(3, *cfg.Length)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_LengthAboveMax() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength: 11,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.Length)
	suite.Equal(11, *cfg.Length)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_ValidityBelowMin() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPValidityPeriodSeconds: 29,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.ValidityPeriodSeconds)
	suite.Equal(29, *cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_ValidityAboveMax() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPValidityPeriodSeconds: 601,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.ValidityPeriodSeconds)
	suite.Equal(601, *cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_InvalidBool() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPUseNumericOnly: "not-a-bool",
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.Nil(cfg)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_InvalidLengthType() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength: "abc",
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.Nil(cfg)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_MixedValidAndInvalid() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength:                8,
			propertyKeyOTPValidityPeriodSeconds: 29,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.NotNil(cfg)
	suite.NotNil(cfg.Length)
	suite.Equal(8, *cfg.Length)
	suite.Nil(cfg.UseNumericOnly)
	suite.NotNil(cfg.ValidityPeriodSeconds)
	suite.Equal(29, *cfg.ValidityPeriodSeconds)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_FractionalLength() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPLength: 4.9,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.Nil(cfg)
}

func (suite *OTPExecutorTestSuite) TestResolveOTPProperties_FractionalValidity() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			propertyKeyOTPValidityPeriodSeconds: 30.9,
		},
	}

	cfg := suite.executor.resolveOTPProperties(ctx)

	suite.Nil(cfg)
}

// --- pinned contact tests ---

// signedInUser is an AuthUser a CALLed sign-in left on the flow.
func signedInUser() providers.AuthUser {
	authUser := providers.AuthUser{}
	authUser.SetStateFor("default", providers.AuthState{
		EntityReference: &providers.EntityReference{EntityID: "someone-else"},
		Attributes:      &providers.AttributesResponse{},
	})
	return authUser
}

func (suite *OTPExecutorTestSuite) decodedOTPEvidence(resp *providers.ExecutorResponse) *verificationEvidence {
	return evidenceIn(suite.T(), resp.SharedRuntimeData)
}

// A new code for a pinned contact must be passed again: a pass of an earlier code no longer counts,
// and a proof not yet passed is left as it is.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PinnedContactResetsAPassedProof() {
	for name, test := range map[string]struct {
		passed bool
		want   *verificationEvidence
	}{
		"passed":     {true, &verificationEvidence{Pin: emailPin()}},
		"not passed": {false, nil},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID,
				authnprovidercm.UserAttributeUserID, mock.Anything).
				Return("session-new", "221100", int64(300), (*tidcommon.ServiceError)(nil)).Once()

			resp, err := suite.executor.Execute(&providers.NodeContext{
				Context:           context.Background(),
				ExecutionID:       "exec-pin-generate",
				FlowType:          providers.FlowTypeSelf,
				ExecutorMode:      ExecutorModeGenerate,
				UserInputs:        map[string]string{},
				RuntimeData:       map[string]string{userAttributeUserID: testOTPUserID},
				SharedRuntimeData: pinnedEmailEvidence(suite.T(), test.passed),
			})

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Equal("session-new", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
			if test.want == nil {
				suite.Nil(resp.SharedRuntimeData)
				return
			}
			suite.Equal(test.want, suite.decodedOTPEvidence(resp))
		})
	}
}

// A pinned contact's code is checked at the verification plane, where a lock on the one-time password
// gives way, so a locked user still receives it.
func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PinnedContactIsCheckedAtTheVerificationPlane() {
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testOTPUserID,
		providers.AccessPlaneVerification, providers.AuthenticationMethodOTP,
		providers.AccessDecision{Admitted: true}, nil))
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID,
		authnprovidercm.UserAttributeUserID, mock.Anything).
		Return("session-new", "221100", int64(300), (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(&providers.NodeContext{
		Context:           context.Background(),
		ExecutionID:       "exec-pin-locked",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeGenerate,
		UserInputs:        map[string]string{},
		RuntimeData:       map[string]string{userAttributeUserID: testOTPUserID},
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("session-new", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
	suite.NotEqual(dataValueTrue, resp.RuntimeData[common.RuntimeKeySkipDelivery])
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PinnedContactOfASuspendedUserIsRefused() {
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testOTPUserID,
		providers.AccessPlaneVerification, providers.AuthenticationMethodOTP,
		providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended}, nil))

	resp, err := suite.executor.Execute(&providers.NodeContext{
		Context:           context.Background(),
		ExecutionID:       "exec-pin-suspended",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeGenerate,
		UserInputs:        map[string]string{},
		RuntimeData:       map[string]string{userAttributeUserID: testOTPUserID},
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), true),
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrAccountSuspended.Code, resp.Error.Code)
	suite.Empty(resp.SharedRuntimeData)
	suite.mockOTPService.AssertNotCalled(suite.T(), "GenerateOTP",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_WithoutPinWritesNoEvidence() {
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID,
		authnprovidercm.UserAttributeUserID, mock.Anything).
		Return("session-1", "221100", int64(300), (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(&providers.NodeContext{
		Context:      context.Background(),
		ExecutionID:  "exec-no-pin-generate",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{},
		RuntimeData:  map[string]string{userAttributeUserID: testOTPUserID},
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Empty(resp.SharedRuntimeData)
}

func (suite *OTPExecutorTestSuite) TestExecute_CorruptEvidenceIsAnError() {
	for _, mode := range []string{ExecutorModeGenerate, ExecutorModeVerify} {
		suite.Run(mode, func() {
			suite.SetupTest()
			_, err := suite.executor.Execute(&providers.NodeContext{
				Context:      context.Background(),
				ExecutionID:  "exec-corrupt",
				FlowType:     providers.FlowTypeSelf,
				ExecutorMode: mode,
				UserInputs:   map[string]string{userInputOTP: "654321"},
				RuntimeData: map[string]string{userAttributeUserID: testOTPUserID,
					common.RuntimeKeyOTPSessionToken: "session-1"},
				SharedRuntimeData: map[string]string{common.RuntimeKeyAttributeVerificationEvidence: "{"},
			})

			suite.Error(err)
		})
	}
}

// A pinned contact's code is checked as a contact proof: it passes the proof, and it neither signs
// anyone in nor adds the authenticated claims, even when a CALLed sign-in left a user on the flow.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_PinnedContactPassesWithoutSigningIn() {
	for _, flowType := range []providers.FlowType{providers.FlowTypeSelf, providers.FlowTypeAuthentication} {
		suite.Run(string(flowType), func() {
			suite.SetupTest()
			flowUser := signedInUser()
			suite.mockAuthnProvider.On("AuthenticateUser",
				mock.MatchedBy(authnprovidercm.IsContactProof), mock.Anything,
				map[string]interface{}{authnprovidercm.CredentialTypeOTP: map[string]interface{}{
					"sessionToken": "session-1", "otp": "654321"}},
				mock.Anything, mock.Anything, flowUser).
				Return(providers.AuthUser{}, providers.AuthenticatedClaims{userAttributeUserID: testOTPUserID},
					(*tidcommon.ServiceError)(nil)).Once()

			resp, err := suite.executor.Execute(&providers.NodeContext{
				Context:           context.Background(),
				ExecutionID:       "exec-pin-verify",
				FlowType:          flowType,
				ExecutorMode:      ExecutorModeVerify,
				AuthUser:          flowUser,
				UserInputs:        map[string]string{userInputOTP: "654321"},
				RuntimeData:       map[string]string{common.RuntimeKeyOTPSessionToken: "session-1"},
				SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
			})

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Equal(flowUser, resp.AuthUser, "a contact proof must not change the flow's user")
			suite.NotContains(resp.RuntimeData, userAttributeUserID)
			suite.Equal("", resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
			suite.Equal(&verificationEvidence{Pin: emailPin(), Passed: true}, suite.decodedOTPEvidence(resp))
		})
	}
}

func (suite *OTPExecutorTestSuite) TestExecuteVerify_PinnedContactWrongCodeDoesNotPass() {
	suite.mockAuthnProvider.On("AuthenticateUser",
		mock.MatchedBy(authnprovidercm.IsContactProof), mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil),
			&authnprovidermgr.ErrorAuthenticationFailed).Once()

	resp, err := suite.executor.Execute(&providers.NodeContext{
		Context:           context.Background(),
		ExecutionID:       "exec-pin-wrong",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeVerify,
		UserInputs:        map[string]string{userInputOTP: "000000"},
		RuntimeData:       map[string]string{common.RuntimeKeyOTPSessionToken: "session-1"},
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), false),
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Equal(ErrInvalidOTP.Code, resp.Error.Code)
	suite.Empty(resp.SharedRuntimeData)
}

// With maxAttempts on the verify node, a wrong code is counted, and the one that reaches the cap answers
// that the code is void.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_WrongCodesAreCountedUpToMaxAttempts() {
	for failures, wantCode := range map[int]string{0: ErrInvalidOTP.Code, 1: ErrInvalidOTP.Code,
		2: ErrMaxOTPAttemptsReached.Code} {
		suite.Run(strconv.Itoa(failures), func() {
			suite.SetupTest()
			suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil),
					&authnprovidermgr.ErrorAuthenticationFailed).Once()

			resp, err := suite.executor.Execute(cappedVerifyContext("000000", 3, strconv.Itoa(failures)))

			suite.Require().NoError(err)
			suite.Equal(providers.ExecUserInputRequired, resp.Status)
			suite.Equal(wantCode, resp.Error.Code)
			suite.Equal(strconv.Itoa(failures+1), resp.RuntimeData[common.RuntimeKeyOTPFailedVerifyCount])
		})
	}
}

// After the cap, the code is no longer checked, even when it is right, until a new code is generated.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_VoidCodeIsNotChecked() {
	resp, err := suite.executor.Execute(cappedVerifyContext("654321", 3, "3"))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Equal(ErrMaxOTPAttemptsReached.Code, resp.Error.Code)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Without maxAttempts on the verify node, wrong codes are neither counted nor capped.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_WithoutMaxAttemptsWrongCodesAreNotCounted() {
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil),
			&authnprovidermgr.ErrorAuthenticationFailed).Once()

	resp, err := suite.executor.Execute(cappedVerifyContext("000000", 0, "7"))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Equal(ErrInvalidOTP.Code, resp.Error.Code)
	suite.NotContains(resp.RuntimeData, common.RuntimeKeyOTPFailedVerifyCount)
}

// A request without a code asks for it and counts nothing.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_MissingCodeIsNotCounted() {
	resp, err := suite.executor.Execute(cappedVerifyContext("", 3, "1"))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.NotContains(resp.RuntimeData, common.RuntimeKeyOTPFailedVerifyCount)
}

func (suite *OTPExecutorTestSuite) TestExecuteVerify_UnreadableWrongCodeCountIsAnError() {
	_, err := suite.executor.Execute(cappedVerifyContext("000000", 3, "many"))

	suite.Error(err)
}

// cappedVerifyContext returns a sign-in verify request with the code, maxAttempts on the node (none when
// zero) and the wrong codes already entered for the current code.
func cappedVerifyContext(code string, maxAttempts int, failures string) *providers.NodeContext {
	inputs := map[string]string{}
	if code != "" {
		inputs[userInputOTP] = code
	}
	properties := map[string]interface{}{}
	if maxAttempts > 0 {
		properties[common.NodePropertyMaxAttempts] = maxAttempts
	}

	return &providers.NodeContext{
		Context:        context.Background(),
		ExecutionID:    "exec-capped",
		FlowType:       providers.FlowTypeAuthentication,
		ExecutorMode:   ExecutorModeVerify,
		NodeProperties: properties,
		UserInputs:     inputs,
		RuntimeData: map[string]string{common.RuntimeKeyOTPSessionToken: "session-1",
			common.RuntimeKeyOTPFailedVerifyCount: failures},
	}
}

// Without a pin a self flow generates and checks a code as any other flow does: the code is a
// sign-in and no evidence is written.
func (suite *OTPExecutorTestSuite) TestExecute_SelfFlowWithoutPinBehavesAsBefore() {
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID,
		authnprovidercm.UserAttributeUserID, mock.Anything).
		Return("session-1", "221100", int64(300), (*tidcommon.ServiceError)(nil)).Once()
	signedIn := signedInUser()
	suite.mockAuthnProvider.On("AuthenticateUser",
		mock.MatchedBy(func(ctx context.Context) bool { return !authnprovidercm.IsContactProof(ctx) }),
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(signedIn, providers.AuthenticatedClaims{}, (*tidcommon.ServiceError)(nil)).Once()
	ctx := &providers.NodeContext{
		Context:      context.Background(),
		ExecutionID:  "exec-no-pin",
		FlowType:     providers.FlowTypeSelf,
		ExecutorMode: ExecutorModeGenerate,
		UserInputs:   map[string]string{},
		RuntimeData:  map[string]string{userAttributeUserID: testOTPUserID},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Empty(resp.SharedRuntimeData)

	ctx.ExecutorMode = ExecutorModeVerify
	ctx.UserInputs = map[string]string{userInputOTP: "221100"}
	ctx.RuntimeData[common.RuntimeKeyOTPSessionToken] = "session-1"
	resp, err = suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(signedIn, resp.AuthUser)
	suite.Empty(resp.SharedRuntimeData)
}

func (suite *OTPExecutorTestSuite) TestExecuteGenerate_PinnedContactGenerateErrorLeavesEvidence() {
	suite.mockOTPService.On("GenerateOTP", mock.Anything, testOTPUserID,
		authnprovidercm.UserAttributeUserID, mock.Anything).
		Return("", "", int64(0), &tidcommon.InternalServerError).Once()

	resp, err := suite.executor.Execute(&providers.NodeContext{
		Context:           context.Background(),
		ExecutionID:       "exec-pin-generate-error",
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      ExecutorModeGenerate,
		UserInputs:        map[string]string{},
		RuntimeData:       map[string]string{userAttributeUserID: testOTPUserID},
		SharedRuntimeData: pinnedEmailEvidence(suite.T(), true),
	})

	suite.Require().Error(err)
	suite.Empty(resp.SharedRuntimeData)
	suite.Empty(resp.RuntimeData[common.RuntimeKeyOTPSessionToken])
}

// A code in another flow type is a sign-in as before: no contact marker, the user is signed in and
// the claims are kept.
func (suite *OTPExecutorTestSuite) TestExecuteVerify_SignInIsNotAContactProof() {
	signedIn := signedInUser()
	suite.mockAuthnProvider.On("AuthenticateUser",
		mock.MatchedBy(func(ctx context.Context) bool { return !authnprovidercm.IsContactProof(ctx) }),
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(signedIn, providers.AuthenticatedClaims{userAttributeUserID: testOTPUserID},
			(*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(&providers.NodeContext{
		Context:      context.Background(),
		ExecutionID:  "exec-sign-in",
		FlowType:     providers.FlowTypeAuthentication,
		ExecutorMode: ExecutorModeVerify,
		UserInputs:   map[string]string{userInputOTP: "654321"},
		RuntimeData:  map[string]string{common.RuntimeKeyOTPSessionToken: "session-1"},
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(signedIn, resp.AuthUser)
	suite.Equal(testOTPUserID, resp.RuntimeData[userAttributeUserID])
	suite.Empty(resp.SharedRuntimeData)
}
