// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package interceptor

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/captchamock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

type CaptchaInterceptorTestSuite struct {
	suite.Suite
	captchaService *captchamock.CaptchaValidationProviderMock
	interceptor    *captchaInterceptor
}

func TestCaptchaInterceptorSuite(t *testing.T) {
	suite.Run(t, new(CaptchaInterceptorTestSuite))
}

func (s *CaptchaInterceptorTestSuite) SetupTest() {
	s.captchaService = captchamock.NewCaptchaValidationProviderMock(s.T())
	s.interceptor = newCaptchaInterceptor(newCaptchaMockFlowFactory(s.T()), s.captchaService)
}

// --- Execute mode guard ---

func (s *CaptchaInterceptorTestSuite) TestExecute_NonPreNodeMode_FailsWithoutServiceCall() {
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreRequest,
		ExecutionID: "exec-1",
		UserInputs:  map[string]string{captchaTokenFieldKey: "token"},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), common.InterceptorStatusFailure, result.Status)
	s.captchaService.AssertNotCalled(s.T(), "Verify", mock.Anything, mock.Anything)
}

// --- Token presence ---

func (s *CaptchaInterceptorTestSuite) TestExecute_MissingToken_FailsWithoutCallingService() {
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), common.InterceptorStatusFailure, result.Status)
	assert.Equal(s.T(), &ErrorCaptchaInvalid, result.Error)
	s.captchaService.AssertNotCalled(s.T(), "Verify", mock.Anything, mock.Anything)
}

// --- Input declaration ---

func (s *CaptchaInterceptorTestSuite) TestGetInputs_DeclaresOneTimeUseCaptchaToken() {
	inputs := s.interceptor.GetInputs()

	assert.Len(s.T(), inputs, 1)
	assert.Equal(s.T(), captchaTokenFieldKey, inputs[0].Identifier)
	assert.True(s.T(), inputs[0].OneTimeUse)
}

// --- Input consumption ---

func (s *CaptchaInterceptorTestSuite) TestExecute_ValidToken_ConsumesToken() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("valid-token")).
		Return(&providers.CaptchaVerificationResult{Success: true}, nil)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "valid-token"},
	}

	_, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Contains(s.T(), ctx.GetConsumedInputs(), captchaTokenFieldKey)
}

// --- Verification verdicts ---

func (s *CaptchaInterceptorTestSuite) TestExecute_ValidToken_Passes() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("valid-token")).
		Return(&providers.CaptchaVerificationResult{Success: true}, nil)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "valid-token"},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), common.InterceptorStatusComplete, result.Status)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_NegativeVerdict_Fails() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("bad-token")).
		Return(&providers.CaptchaVerificationResult{Success: false}, nil)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "bad-token"},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), common.InterceptorStatusFailure, result.Status)
	assert.Equal(s.T(), &ErrorCaptchaInvalid, result.Error)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_NilResult_Fails() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("bad-token")).Return(nil, nil)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "bad-token"},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), common.InterceptorStatusFailure, result.Status)
	assert.Equal(s.T(), &ErrorCaptchaInvalid, result.Error)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_OperationalError_ReturnsError() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("any-token")).
		Return(nil, &tidcommon.InternalServerError)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "any-token"},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.Error(s.T(), err)
	assert.Nil(s.T(), result)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_UnusableDeclaration_ReturnsError() {
	for name, properties := range map[string]map[string]interface{}{
		"no properties":   nil,
		"no connection":   {},
		"not a string":    {PropertyKeyConnectionID: 7},
		"empty value":     {PropertyKeyConnectionID: ""},
		"another trigger": {PropertyKeyConnectionID: "captcha-1", PropertyKeyTrigger: "after_failures"},
	} {
		ctx := &core.InterceptorContext{
			Mode:        providers.InterceptorModePreNode,
			ExecutionID: "exec-1",
			Properties:  properties,
			UserInputs:  map[string]string{captchaTokenFieldKey: "valid-token"},
		}

		result, err := s.interceptor.Execute(ctx)

		assert.Error(s.T(), err, name)
		assert.Nil(s.T(), result, name)
	}
	s.captchaService.AssertNotCalled(s.T(), "Verify", mock.Anything, mock.Anything)
}

// --- Verified requests ---

func (s *CaptchaInterceptorTestSuite) TestExecute_ValidToken_RecordsTheRequestAsVerified() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("valid-token")).
		Return(&providers.CaptchaVerificationResult{Success: true}, nil)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "valid-token"},
		RequestData: map[string]string{},
	}

	_, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), map[string]string{captchaVerifiedKey: "captcha-1 login"}, ctx.RequestData)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_NegativeVerdict_DoesNotRecordTheRequestAsVerified() {
	s.captchaService.On("Verify", mock.Anything, verifyRequest("bad-token")).
		Return(&providers.CaptchaVerificationResult{Success: false}, nil)
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{captchaTokenFieldKey: "bad-token"},
		RequestData: map[string]string{},
	}

	_, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Empty(s.T(), ctx.RequestData)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_VerifiedEarlierInTheRequest_PassesWithoutAToken() {
	ctx := &core.InterceptorContext{
		Mode:        providers.InterceptorModePreNode,
		ExecutionID: "exec-1",
		FlowType:    providers.FlowTypeAuthentication,
		Properties:  captchaProperties(),
		UserInputs:  map[string]string{},
		RequestData: map[string]string{captchaVerifiedKey: "captcha-1 login"},
	}

	result, err := s.interceptor.Execute(ctx)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), common.InterceptorStatusComplete, result.Status)
	s.captchaService.AssertNotCalled(s.T(), "Verify", mock.Anything, mock.Anything)
}

func (s *CaptchaInterceptorTestSuite) TestExecute_VerifiedForAnotherConnectionOrAction_NeedsAToken() {
	for name, tc := range map[string]struct {
		verified string
		flowType providers.FlowType
	}{
		"another connection": {"captcha-2 login", providers.FlowTypeAuthentication},
		"another action":     {"captcha-1 login", providers.FlowTypeRegistration},
	} {
		ctx := &core.InterceptorContext{
			Mode:        providers.InterceptorModePreNode,
			ExecutionID: "exec-1",
			FlowType:    tc.flowType,
			Properties:  captchaProperties(),
			UserInputs:  map[string]string{},
			RequestData: map[string]string{captchaVerifiedKey: tc.verified},
		}

		result, err := s.interceptor.Execute(ctx)

		assert.NoError(s.T(), err, name)
		assert.Equal(s.T(), common.InterceptorStatusFailure, result.Status, name)
		assert.Equal(s.T(), &ErrorCaptchaInvalid, result.Error, name)
	}
	s.captchaService.AssertNotCalled(s.T(), "Verify", mock.Anything, mock.Anything)
}

func TestCaptchaAction(t *testing.T) {
	for flowType, want := range map[providers.FlowType]string{
		providers.FlowTypeAuthentication: "login",
		providers.FlowTypeRegistration:   "signup",
		providers.FlowTypeRecovery:       "recovery",
		providers.FlowTypeUserOnboarding: "user_onboarding",
		providers.FlowTypeInvitation:     "invitation",
	} {
		assert.Equal(t, want, captchaAction(flowType), flowType)
	}
}

func TestParseCaptchaProperties(t *testing.T) {
	props, invalid := ParseCaptchaProperties(map[string]interface{}{
		PropertyKeyConnectionID: "captcha-1", PropertyKeyTrigger: "always",
	})
	assert.Empty(t, invalid)
	assert.Equal(t, CaptchaProperties{ConnectionID: "captcha-1"}, props)

	for name, tc := range map[string]struct {
		properties  map[string]interface{}
		wantInvalid string
	}{
		"no connection":     {map[string]interface{}{}, PropertyKeyConnectionID},
		"connection number": {map[string]interface{}{PropertyKeyConnectionID: 7}, PropertyKeyConnectionID},
		"other trigger": {
			map[string]interface{}{PropertyKeyConnectionID: "c", PropertyKeyTrigger: "after_failures"},
			PropertyKeyTrigger,
		},
	} {
		_, invalid := ParseCaptchaProperties(tc.properties)
		assert.Equal(t, tc.wantInvalid, invalid, name)
	}
}

// --- Mock helpers ---

// captchaProperties returns the properties of a captcha interceptor declaration.
func captchaProperties() map[string]interface{} {
	return map[string]interface{}{PropertyKeyConnectionID: "captcha-1"}
}

// verifyRequest returns the verification request the interceptor builds for a token.
func verifyRequest(token string) providers.CaptchaVerificationRequest {
	return providers.CaptchaVerificationRequest{ConnectionID: "captcha-1", Token: token, ExpectedAction: "login"}
}

func newCaptchaMockFlowFactory(t interface {
	mock.TestingT
	Cleanup(func())
}) *coremock.FlowFactoryInterfaceMock {
	factoryMock := coremock.NewFlowFactoryInterfaceMock(t)

	baseMock := coremock.NewInterceptorInterfaceMock(t)
	baseMock.On("GetName").Return(CaptchaInterceptor).Maybe()
	baseMock.On("IsDefault").Return(false).Maybe()
	baseMock.On("GetPriority").Return(BasePriorityConfigurable).Maybe()
	factoryMock.On("CreateInterceptor", CaptchaInterceptor, false, BasePriorityConfigurable).
		Return(baseMock).Maybe()

	return factoryMock
}

// --- Prompt data ---

func (s *CaptchaInterceptorTestSuite) TestGetPromptData_GivesTheChallengeWithTheFlowsAction() {
	s.captchaService.EXPECT().GetChallenge(mock.Anything, "captcha-1").Return(
		&providers.CaptchaChallenge{Provider: "recaptcha", KeyType: "score", SiteKey: "site",
			ScriptURL: "https://www.google.com/recaptcha/api.js?render=site"}, nil)

	data, err := s.interceptor.GetPromptData(context.Background(), providers.FlowTypeRegistration,
		captchaProperties())

	assert.NoError(s.T(), err)
	assert.Len(s.T(), data, 1)
	assert.JSONEq(s.T(), `{"provider":"recaptcha","keyType":"score","siteKey":"site","action":"signup",
		"scriptUrl":"https://www.google.com/recaptcha/api.js?render=site"}`, data["captcha"])
}

func (s *CaptchaInterceptorTestSuite) TestGetPromptData_FailsForABadDeclarationOrConnection() {
	_, err := s.interceptor.GetPromptData(context.Background(), providers.FlowTypeAuthentication,
		map[string]interface{}{})
	assert.Error(s.T(), err)

	s.captchaService.EXPECT().GetChallenge(mock.Anything, "captcha-1").Return(nil, &tidcommon.InternalServerError)
	_, err = s.interceptor.GetPromptData(context.Background(), providers.FlowTypeAuthentication,
		captchaProperties())
	assert.Error(s.T(), err)
}

func (s *CaptchaInterceptorTestSuite) TestGetPromptData_FailsWhenTheProviderGivesNoChallenge() {
	s.captchaService.EXPECT().GetChallenge(mock.Anything, "captcha-1").Return(nil, nil)

	data, err := s.interceptor.GetPromptData(context.Background(), providers.FlowTypeAuthentication,
		captchaProperties())

	assert.Error(s.T(), err)
	assert.Nil(s.T(), data)
}
