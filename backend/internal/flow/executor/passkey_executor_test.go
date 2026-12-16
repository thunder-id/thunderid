// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/authn/passkey"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

const (
	testPasskeyUserID    = "test-user-123"
	testRelyingPartyID   = "example.com"
	testRelyingPartyName = "Example App"
	testGateHostname     = "signin.example.org"
	testPasskeyFlowID    = "passkey-flow-123"
	testSessionToken     = "session-token-abc"
	// nolint:gosec // G101: This is a test value, not an actual credential
	testCredentialIDValue = "credential-id-xyz"
)

func newPasskeyAuthenticatedUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`))
	return authUser
}

type PasskeyAuthExecutorTestSuite struct {
	suite.Suite
	mockAuthnProvider *managermock.AuthnProviderManagerMock
	mockFlowFactory   *coremock.FlowFactoryInterfaceMock
	executor          *passkeyAuthExecutor
}

func TestPasskeyAuthExecutorSuite(t *testing.T) {
	suite.Run(t, new(PasskeyAuthExecutorTestSuite))
}

func (suite *PasskeyAuthExecutorTestSuite) SetupTest() {
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())

	// Create mock passkey executor base
	mockExec := createMockPasskeyAuthExecutor(suite.T())
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNamePasskeyAuth, providers.ExecutorTypeAuthentication,
		mock.Anything, mock.Anything, mock.Anything).Return(mockExec)

	suite.executor = newPasskeyAuthExecutor(suite.mockFlowFactory, suite.mockAuthnProvider,
		newAccessGuard(admitAllAccess(suite.T())), testGateHostname)
}

// executorWithoutGateHost returns an executor whose deployment has no gate host to fall back to.
func (suite *PasskeyAuthExecutorTestSuite) executorWithoutGateHost() *passkeyAuthExecutor {
	return newPasskeyAuthExecutor(suite.mockFlowFactory, suite.mockAuthnProvider,
		newAccessGuard(admitAllAccess(suite.T())), "")
}

func createMockPasskeyAuthExecutor(t *testing.T) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(ExecutorNamePasskeyAuth).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{
		{Identifier: inputCredentialID, Type: "string", Required: true},
		{Identifier: inputClientDataJSON, Type: "string", Required: true},
		{Identifier: inputAuthenticatorData, Type: "string", Required: true},
		{Identifier: inputSignature, Type: "string", Required: true},
		{Identifier: inputUserHandle, Type: "string", Required: false},
	}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{
		{Identifier: userAttributeUserID, Type: "string", Required: true},
	}).Maybe()
	mockExec.On("GetRequiredInputs", mock.Anything).Return([]providers.Input{
		{Identifier: inputCredentialID, Type: "string", Required: true},
		{Identifier: inputClientDataJSON, Type: "string", Required: true},
		{Identifier: inputAuthenticatorData, Type: "string", Required: true},
		{Identifier: inputSignature, Type: "string", Required: true},
	}).Maybe()
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) bool {
			// Check if all required inputs are present
			requiredInputs := []string{inputCredentialID, inputClientDataJSON, inputAuthenticatorData, inputSignature}
			for _, input := range requiredInputs {
				if _, exists := ctx.UserInputs[input]; !exists {
					execResp.Status = providers.ExecUserInputRequired
					return false
				}
			}
			return true
		}).Maybe()
	mockExec.On("ValidatePrerequisites", mock.Anything, mock.Anything, mock.Anything).Return(true).Maybe()
	mockExec.On("GetUserIDFromContext", mock.Anything, mock.Anything, mock.Anything).Return(
		func(
			ctx *providers.NodeContext,
			execResp *providers.ExecutorResponse,
			_ providers.AuthnProviderManager,
		) string {
			if userID, ok := ctx.RuntimeData[userAttributeUserID]; ok {
				return userID
			}
			if userID, ok := ctx.UserInputs[userAttributeUserID]; ok {
				return userID
			}
			return ""
		}).Maybe()
	return mockExec
}

// Helper to create a node context with common properties
func createPasskeyNodeContext(mode string, flowType providers.FlowType) *providers.NodeContext {
	return &providers.NodeContext{
		ExecutionID:  testPasskeyFlowID,
		FlowType:     flowType,
		ExecutorMode: mode,
		UserInputs:   make(map[string]string),
		RuntimeData:  make(map[string]string),
		NodeProperties: map[string]interface{}{
			"relyingPartyId":   testRelyingPartyID,
			"relyingPartyName": testRelyingPartyName,
		},
	}
}

func (suite *PasskeyAuthExecutorTestSuite) TestNewPasskeyAuthExecutor() {
	assert.NotNil(suite.T(), suite.executor)
	assert.NotNil(suite.T(), suite.executor.authnProvider)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecute_InvalidMode() {
	ctx := createPasskeyNodeContext("invalid_mode", providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "invalid executor mode")
	assert.NotNil(suite.T(), resp)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_Success() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	expectedStartData := &passkey.PasskeyAuthenticationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialRequestOptions: passkey.PublicKeyCredentialRequestOptions{
			Challenge: "dGVzdC1jaGFsbGVuZ2U=",
		},
	}

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyAuthenticationStartRequest) bool {
			return req.UserID == testPasskeyUserID && req.RelyingPartyID == testRelyingPartyID
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), testSessionToken, resp.RuntimeData[runtimePasskeySessionToken])
	assert.NotEmpty(suite.T(), resp.AdditionalData[runtimePasskeyChallenge])
}

// In a self flow the challenge names the self flow user, not a user the flow resolved, and is checked at the
// dispatch plane, as in sign-in. With no relying party on the node and no application, it uses the gate host and the
// deployment's allowed origins.
func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_SelfFlowNamesTheSelfFlowUser() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeSelf)
	delete(ctx.NodeProperties, "relyingPartyId")
	ctx.SetSelfFlowUser(testPasskeyUserID)
	ctx.RuntimeData[userAttributeUserID] = "identified-user"
	ctx.UserInputs["username"] = "not-the-self-flow-user"
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testPasskeyUserID,
		providers.AccessPlaneDispatch, providers.AuthenticationMethodPasskey,
		providers.AccessDecision{Admitted: true}, nil))

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyAuthenticationStartRequest) bool {
			return req.UserID == testPasskeyUserID && req.RelyingPartyID == testGateHostname &&
				len(req.AllowedOrigins) == 0
		}), mock.Anything).Return(&passkey.PasskeyAuthenticationStartData{SessionToken: testSessionToken}, nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(testSessionToken, resp.RuntimeData[runtimePasskeySessionToken])
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_SelfFlowUserLockedAtDispatch() {
	for name, flowType := range map[string]providers.FlowType{
		"a self flow":                  providers.FlowTypeSelf,
		"a recovery flow it calls":     providers.FlowTypeRecovery,
		"a registration flow it calls": providers.FlowTypeRegistration,
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, flowType)
			ctx.SetSelfFlowUser(testPasskeyUserID)
			suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testPasskeyUserID,
				providers.AccessPlaneDispatch, providers.AuthenticationMethodPasskey,
				providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}, nil))

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecFailure, resp.Status)
			suite.Equal(ErrAccountLocked.Code, resp.Error.Code)
			suite.mockAuthnProvider.AssertNotCalled(suite.T(), "InitiateAuthentication",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_MissingUserID() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	// Not setting userID in RuntimeData - this triggers usernameless flow

	expectedStartData := &passkey.PasskeyAuthenticationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialRequestOptions: passkey.PublicKeyCredentialRequestOptions{
			Challenge: "dGVzdC1jaGFsbGVuZ2U=",
		},
	}

	// Mock authn provider for usernameless authentication (empty UserID)
	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyAuthenticationStartRequest) bool {
			return req.UserID == "" && req.RelyingPartyID == testRelyingPartyID
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	// Usernameless flow should succeed
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), testSessionToken, resp.RuntimeData[runtimePasskeySessionToken])
	assert.NotEmpty(suite.T(), resp.AdditionalData[runtimePasskeyChallenge])
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_NoRelyingPartyIDUsesGateHost() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.NodeProperties = map[string]interface{}{}

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyAuthenticationStartRequest) bool {
			return req.RelyingPartyID == testGateHostname
		}), mock.Anything).Return(&passkey.PasskeyAuthenticationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialRequestOptions: passkey.PublicKeyCredentialRequestOptions{
			Challenge: "dGVzdC1jaGFsbGVuZ2U=",
		},
	}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_ServiceError_Client() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(
		nil, &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.user_has_no_registered_passkeys", DefaultValue: "User has no registered passkeys",
			},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Contains(suite.T(), resp.Error.ErrorDescription.DefaultValue, "User has no registered passkeys")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_HeldMatchesNoRegisteredPasskey() {
	noPasskey := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	noPasskey.RuntimeData[userAttributeUserID] = testPasskeyUserID
	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(nil, &tidcommon.ServiceError{
		Type:             tidcommon.ClientErrorType,
		Code:             authnprovidercm.ErrorCodeAuthenticationFailed,
		ErrorDescription: passkey.ErrorNoCredentialsFound.ErrorDescription,
	}).Once()
	want, err := suite.executor.Execute(noPasskey)
	suite.Require().NoError(err)

	held := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	held.RuntimeData[userAttributeUserID] = testPasskeyUserID
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testPasskeyUserID,
		providers.AccessPlaneDispatch, providers.AuthenticationMethodPasskey, providers.AccessDecision{}, nil))
	got, err := suite.executor.Execute(held)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, got.Status)
	suite.Equal(want.Status, got.Status)
	suite.Equal(*want.Error, *got.Error)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_HeldStatesTheHold() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testPasskeyUserID,
		providers.AccessPlaneDispatch, providers.AuthenticationMethodPasskey,
		providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended}, nil))

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrAccountSuspended.Code, resp.Error.Code)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "InitiateAuthentication",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A recovery flow checks the challenge at the recovery plane, where a lock gives way, so it is sent.
func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_RecoveryFlowChecksTheRecoveryPlane() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeRecovery)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testPasskeyUserID,
		providers.AccessPlaneRecovery, providers.AuthenticationMethodPasskey,
		providers.AccessDecision{Admitted: true}, nil))
	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(&passkey.PasskeyAuthenticationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialRequestOptions: passkey.PublicKeyCredentialRequestOptions{
			Challenge: "dGVzdC1jaGFsbGVuZ2U=",
		},
	}, nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(testSessionToken, resp.RuntimeData[runtimePasskeySessionToken])
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_GovernanceFaultIsAnError() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	suite.executor.accessGuard = newAccessGuard(expectAccess(suite.T(), testPasskeyUserID,
		providers.AccessPlaneDispatch, providers.AuthenticationMethodPasskey,
		providers.AccessDecision{}, &tidcommon.InternalServerError))

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "InitiateAuthentication",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_ServiceError_Server() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(
		nil, &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.database_connection_failed", DefaultValue: "Database connection failed",
			},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to start passkey authentication")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_Success() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "eyJ0eXBlIjoid2ViYXV0aG4uZ2V0In0",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "signature-data",
		inputUserHandle:        "user-handle",
	}

	authenticatedAuthUser := newPasskeyAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_MissingInputs() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	// Empty UserInputs triggers UserInputRequired

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Contains(suite.T(), resp.Inputs,
		providers.Input{Identifier: userInputPasskeyError, Required: false},
		"The client should be able to report a failed passkey prompt")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_MissingSessionToken() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	// Not setting session token
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "signature",
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "no session token found")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_InvalidPasskey_ClientError() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "invalid-signature",
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.invalid_signature", DefaultValue: "Invalid signature",
			},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrInvalidPasskey.Code, resp.Error.Code)
	assert.Empty(suite.T(), ctx.UserInputs, "The rejected response must not be checked again on the next attempt")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_ClientReportedFailure() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{userInputPasskeyError: "NotAllowedError"}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrPasskeyAuthFailed.Code, resp.Error.Code)
	assert.Empty(suite.T(), ctx.UserInputs)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_IdentityHeld_RepromptsWithSuspension() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "signature",
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, (providers.AuthenticatedClaims)(nil),
		&authnprovidermgr.ErrorAccountSuspended)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), ErrAccountSuspended.Code, resp.Error.Code)
	assert.Contains(suite.T(), resp.Inputs, providers.Input{Identifier: userInputPasskeyError, Required: false})
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_ServiceError_Server() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "signature",
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.database_error", DefaultValue: "Database error"},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to verify passkey")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_Success() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	expectedStartData := &passkey.PasskeyRegistrationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialCreationOptions: passkey.PublicKeyCredentialCreationOptions{
			Challenge: "cmVnaXN0cmF0aW9uLWNoYWxsZW5nZQ==",
		},
	}

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyRegistrationStartRequest) bool {
			return req.UserID == testPasskeyUserID &&
				req.RelyingPartyID == testRelyingPartyID &&
				req.RelyingPartyName == testRelyingPartyName
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), testSessionToken, resp.RuntimeData[runtimePasskeySessionToken])
	assert.NotEmpty(suite.T(), resp.AdditionalData[runtimePasskeyCreationOptions])
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_MissingUserID() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	// Not setting userID

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrUserIDRequiredForPasskeyReg.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_NoRelyingPartyIDUsesGateHost() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.NodeProperties = map[string]interface{}{}

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyRegistrationStartRequest) bool {
			return req.RelyingPartyID == testGateHostname && req.RelyingPartyName == testGateHostname
		}), mock.Anything).Return(&passkey.PasskeyRegistrationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialCreationOptions: passkey.PublicKeyCredentialCreationOptions{
			Challenge: "cmVnaXN0cmF0aW9uLWNoYWxsZW5nZQ==",
		},
	}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_NoRelyingPartyIDOrGateHost() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.NodeProperties = map[string]interface{}{}

	_, err := suite.executorWithoutGateHost().Execute(ctx)

	assert.ErrorContains(suite.T(), err, "relying party ID is not configured")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_NoRelyingPartyIDOrGateHost() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.NodeProperties = map[string]interface{}{}

	_, err := suite.executorWithoutGateHost().Execute(ctx)

	assert.ErrorContains(suite.T(), err, "relying party ID is not configured")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_NoRelyingPartyNameUsesApplicationName() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.NodeProperties = map[string]interface{}{"relyingPartyId": testRelyingPartyID}
	ctx.Application.Name = "My App"

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyRegistrationStartRequest) bool {
			return req.RelyingPartyName == "My App"
		}), mock.Anything).Return(&passkey.PasskeyRegistrationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialCreationOptions: passkey.PublicKeyCredentialCreationOptions{
			Challenge: "cmVnaXN0cmF0aW9uLWNoYWxsZW5nZQ==",
		},
	}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_ServiceError_Client() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(
		nil, &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.user_not_found", DefaultValue: "User not found"},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_ServiceError_Server() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(
		nil, &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.database_error", DefaultValue: "Database error"},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to start passkey registration")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_DefaultRelyingPartyName() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	// Set only relyingPartyId, not relyingPartyName
	ctx.NodeProperties = map[string]interface{}{
		"relyingPartyId": testRelyingPartyID,
	}

	expectedStartData := &passkey.PasskeyRegistrationStartData{
		SessionToken:                       testSessionToken,
		PublicKeyCredentialCreationOptions: passkey.PublicKeyCredentialCreationOptions{},
	}

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyRegistrationStartRequest) bool {
			// relyingPartyName should default to relyingPartyId
			return req.RelyingPartyName == testRelyingPartyID
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_Success_RegistrationFlow() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "eyJ0eXBlIjoid2ViYXV0aG4uY3JlYXRlIn0",
		inputAttestationObject: "attestation-object-data",
	}

	authUser := newPasskeyAuthenticatedUser()
	claims := providers.AuthenticatedClaims{userAttributeUserID: testPasskeyUserID}
	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(authUser, claims, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	// Completing enrollment authenticates the user and surfaces the claims.
	assert.Equal(suite.T(), testPasskeyUserID, resp.RuntimeData[userAttributeUserID])
	assert.Equal(suite.T(), "", resp.RuntimeData[runtimePasskeySessionToken]) // Should be cleared
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_Success_AuthenticationFlow() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAttestationObject: "attestation-object",
	}

	authUser := newPasskeyAuthenticatedUser()
	claims := providers.AuthenticatedClaims{userAttributeUserID: testPasskeyUserID}
	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(authUser, claims, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_MissingInputs() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	// Empty UserInputs — all required inputs are missing

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	// All missing inputs must be listed so the client knows what to collect
	assert.NotEmpty(suite.T(), resp.Inputs)
	inputIDs := make([]string, 0, len(resp.Inputs))
	for _, input := range resp.Inputs {
		inputIDs = append(inputIDs, input.Identifier)
	}
	assert.Contains(suite.T(), inputIDs, inputCredentialID)
	assert.Contains(suite.T(), inputIDs, inputClientDataJSON)
	assert.Contains(suite.T(), inputIDs, inputAttestationObject)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_PartialInputs() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	// Provide credentialID but omit the other required inputs
	ctx.UserInputs = map[string]string{
		inputCredentialID: testCredentialIDValue,
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	// The full input list is returned so the client can re-render the entire form
	assert.NotEmpty(suite.T(), resp.Inputs)
	inputIDs := make([]string, 0, len(resp.Inputs))
	for _, input := range resp.Inputs {
		inputIDs = append(inputIDs, input.Identifier)
	}
	assert.Contains(suite.T(), inputIDs, inputCredentialID)
	assert.Contains(suite.T(), inputIDs, inputClientDataJSON)
	assert.Contains(suite.T(), inputIDs, inputAttestationObject)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_MissingSessionToken() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	// Not setting session token
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAttestationObject: "attestation-object",
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "no session token found")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_ServiceError_Client() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAttestationObject: "invalid-attestation",
	}

	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, nil, &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.invalid_attestation_object", DefaultValue: "Invalid attestation object",
			},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrPasskeyRegistrationFailed.Code, resp.Error.Code)
	assert.Contains(suite.T(), resp.Error.ErrorDescription.DefaultValue, "Invalid attestation object")
	assert.Empty(suite.T(), ctx.UserInputs, "The rejected response must not be checked again on the next attempt")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_ClientReportedFailure() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{userInputPasskeyError: "NotAllowedError"}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrPasskeyRegistrationFailed.Code, resp.Error.Code)
	assert.Empty(suite.T(), ctx.UserInputs)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "Enroll", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// The start fails the step; the finish re-prompts.
func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStatesASuspension() {
	start := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	start.RuntimeData[userAttributeUserID] = testPasskeyUserID
	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType,
		mock.Anything, mock.Anything).Return(nil, &authnprovidermgr.ErrorAccountSuspended).Once()

	resp, err := suite.executor.Execute(start)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrAccountSuspended.Code, resp.Error.Code)

	finish := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	finish.RuntimeData[userAttributeUserID] = testPasskeyUserID
	finish.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	finish.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAttestationObject: "attestation",
	}
	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, nil, &authnprovidermgr.ErrorAccountSuspended).Once()

	resp, err = suite.executor.Execute(finish)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Equal(ErrAccountSuspended.Code, resp.Error.Code)
	suite.NotEmpty(resp.Inputs)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_ServiceError_Server() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAttestationObject: "attestation-object",
	}

	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, nil, &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.database_error", DefaultValue: "Database error"},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to finish passkey registration")
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyID_FromNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)

	rpID := suite.executor.getRelyingPartyID(ctx)

	assert.Equal(suite.T(), testRelyingPartyID, rpID)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyID_EmptyNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.NodeProperties = nil

	rpID := suite.executor.getRelyingPartyID(ctx)

	assert.Equal(suite.T(), testGateHostname, rpID)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyName_FromNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)

	rpName := suite.executor.getRelyingPartyName(ctx)

	assert.Equal(suite.T(), testRelyingPartyName, rpName)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyName_EmptyNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.NodeProperties = nil

	rpName := suite.executor.getRelyingPartyName(ctx)

	assert.Empty(suite.T(), rpName)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAuthenticatorSelection_FromNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.NodeProperties["authenticatorSelection"] = map[string]interface{}{
		"authenticatorAttachment": "platform",
		"requireResidentKey":      true,
		"residentKey":             "required",
		"userVerification":        "required",
	}

	authSel := suite.executor.getAuthenticatorSelection(ctx)

	assert.NotNil(suite.T(), authSel)
	assert.Equal(suite.T(), "platform", authSel.AuthenticatorAttachment)
	assert.True(suite.T(), authSel.RequireResidentKey)
	assert.Equal(suite.T(), "required", authSel.ResidentKey)
	assert.Equal(suite.T(), "required", authSel.UserVerification)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAuthenticatorSelection_NotConfigured() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	// No authenticatorSelection in node properties

	authSel := suite.executor.getAuthenticatorSelection(ctx)

	assert.Nil(suite.T(), authSel)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAttestation_FromNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.NodeProperties["attestation"] = "direct"

	attestation := suite.executor.getAttestation(ctx)

	assert.Equal(suite.T(), "direct", attestation)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAttestation_DefaultValue() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	// No attestation in node properties

	attestation := suite.executor.getAttestation(ctx)

	assert.Equal(suite.T(), "none", attestation) // Default value
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAttestation_EmptyNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.NodeProperties = nil

	attestation := suite.executor.getAttestation(ctx)

	assert.Equal(suite.T(), "none", attestation)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyID_InvalidType() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	// Set relyingPartyId as wrong type (int instead of string)
	ctx.NodeProperties = map[string]interface{}{
		"relyingPartyId": 12345, // Wrong type
	}

	rpID := suite.executor.getRelyingPartyID(ctx)

	assert.Equal(suite.T(), testGateHostname, rpID)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyID_EmptyStringValue() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.NodeProperties = map[string]interface{}{
		"relyingPartyId": "", // Empty string
	}

	rpID := suite.executor.getRelyingPartyID(ctx)

	assert.Equal(suite.T(), testGateHostname, rpID)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyName_InvalidType() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.NodeProperties = map[string]interface{}{
		"relyingPartyName": 12345, // Wrong type
	}

	rpName := suite.executor.getRelyingPartyName(ctx)

	assert.Empty(suite.T(), rpName)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetRelyingPartyName_EmptyStringValue() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.NodeProperties = map[string]interface{}{
		"relyingPartyName": "", // Empty string
	}

	rpName := suite.executor.getRelyingPartyName(ctx)

	assert.Empty(suite.T(), rpName)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAuthenticatorSelection_InvalidMapType() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	// Set authenticatorSelection as wrong type (string instead of map)
	ctx.NodeProperties["authenticatorSelection"] = "invalid"

	authSel := suite.executor.getAuthenticatorSelection(ctx)

	assert.Nil(suite.T(), authSel)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAuthenticatorSelection_PartialFields() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	// Set only some authenticatorSelection fields
	ctx.NodeProperties["authenticatorSelection"] = map[string]interface{}{
		"authenticatorAttachment": "cross-platform",
		// Missing other fields
	}

	authSel := suite.executor.getAuthenticatorSelection(ctx)

	assert.NotNil(suite.T(), authSel)
	assert.Equal(suite.T(), "cross-platform", authSel.AuthenticatorAttachment)
	assert.False(suite.T(), authSel.RequireResidentKey)
	assert.Empty(suite.T(), authSel.ResidentKey)
	assert.Empty(suite.T(), authSel.UserVerification)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAuthenticatorSelection_EmptyNodeProperties() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.NodeProperties = nil

	authSel := suite.executor.getAuthenticatorSelection(ctx)

	assert.Nil(suite.T(), authSel)
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAttestation_InvalidType() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.NodeProperties["attestation"] = 12345 // Wrong type

	attestation := suite.executor.getAttestation(ctx)

	assert.Equal(suite.T(), "none", attestation) // Should return default
}

func (suite *PasskeyAuthExecutorTestSuite) TestGetAttestation_EmptyStringValue() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.NodeProperties["attestation"] = "" // Empty string

	attestation := suite.executor.getAttestation(ctx)

	assert.Equal(suite.T(), "none", attestation) // Should return default
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_AuthenticateUserServerError() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "eyJ0eXBlIjoid2ViYXV0aG4uZ2V0In0",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "signature-data",
		inputUserHandle:        "user-handle",
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.internal_error", DefaultValue: "Internal error"},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to verify passkey")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_ServiceError_Server_AuthFlow() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "client-data",
		inputAttestationObject: "attestation-object",
	}

	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, nil, &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.database_error", DefaultValue: "Database error"},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to finish passkey registration")
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_UserIDFromUserInputs() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	// Set userID in UserInputs instead of RuntimeData
	ctx.UserInputs[userAttributeUserID] = testPasskeyUserID

	expectedStartData := &passkey.PasskeyAuthenticationStartData{
		SessionToken: testSessionToken,
		PublicKeyCredentialRequestOptions: passkey.PublicKeyCredentialRequestOptions{
			Challenge: "dGVzdC1jaGFsbGVuZ2U=",
		},
	}

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyAuthenticationStartRequest) bool {
			return req.UserID == testPasskeyUserID && req.RelyingPartyID == testRelyingPartyID
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_UserIDFromUserInputs() {
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	// Set userID in UserInputs instead of RuntimeData
	ctx.UserInputs[userAttributeUserID] = testPasskeyUserID

	expectedStartData := &passkey.PasskeyRegistrationStartData{
		SessionToken:                       testSessionToken,
		PublicKeyCredentialCreationOptions: passkey.PublicKeyCredentialCreationOptions{},
	}

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyRegistrationStartRequest) bool {
			return req.UserID == testPasskeyUserID
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

// --- Tests verifying app-level PasskeyAllowedOrigins flows through to request structs ---

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteChallenge_PassesAppAllowedOrigins() {
	appOrigins := []string{"https://app.example.com", "https://mobile.example.com"}
	ctx := createPasskeyNodeContext(passkeyExecutorModeChallenge, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.Application.PasskeyAllowedOrigins = appOrigins

	expectedStartData := &passkey.PasskeyAuthenticationStartData{
		SessionToken:                      testSessionToken,
		PublicKeyCredentialRequestOptions: passkey.PublicKeyCredentialRequestOptions{Challenge: "dGVzdA=="},
	}

	suite.mockAuthnProvider.On("InitiateAuthentication", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyAuthenticationStartRequest) bool {
			return req.RelyingPartyID == testRelyingPartyID &&
				len(req.AllowedOrigins) == 2 &&
				req.AllowedOrigins[0] == appOrigins[0] &&
				req.AllowedOrigins[1] == appOrigins[1]
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteVerify_PassesAppAllowedOrigins() {
	appOrigins := []string{"https://app.example.com"}
	ctx := createPasskeyNodeContext(passkeyExecutorModeVerify, providers.FlowTypeAuthentication)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.Application.PasskeyAllowedOrigins = appOrigins
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "eyJ0eXBlIjoid2ViYXV0aG4uZ2V0In0",
		inputAuthenticatorData: "authenticator-data",
		inputSignature:         "signature-data",
		inputUserHandle:        "user-handle",
	}

	authenticatedAuthUser := newPasskeyAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.MatchedBy(
		func(creds map[string]interface{}) bool {
			req, ok := creds[passkey.CredentialType].(*passkey.PasskeyAuthenticationFinishRequest)
			return ok && len(req.AllowedOrigins) == 1 && req.AllowedOrigins[0] == appOrigins[0]
		}), mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterStart_PassesAppAllowedOrigins() {
	appOrigins := []string{"https://app.example.com"}
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegStart, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.Application.PasskeyAllowedOrigins = appOrigins

	expectedStartData := &passkey.PasskeyRegistrationStartData{
		SessionToken:                       testSessionToken,
		PublicKeyCredentialCreationOptions: passkey.PublicKeyCredentialCreationOptions{Challenge: "cmVnQ2hhbGw="},
	}

	suite.mockAuthnProvider.On("InitiateEnrollment", mock.Anything, passkey.CredentialType, mock.MatchedBy(
		func(req *passkey.PasskeyRegistrationStartRequest) bool {
			return req.UserID == testPasskeyUserID &&
				len(req.AllowedOrigins) == 1 &&
				req.AllowedOrigins[0] == appOrigins[0]
		}), mock.Anything).Return(expectedStartData, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *PasskeyAuthExecutorTestSuite) TestExecuteRegisterFinish_PassesAppAllowedOrigins() {
	appOrigins := []string{"https://app.example.com"}
	ctx := createPasskeyNodeContext(passkeyExecutorModeRegFinish, providers.FlowTypeRegistration)
	ctx.RuntimeData[userAttributeUserID] = testPasskeyUserID
	ctx.RuntimeData[runtimePasskeySessionToken] = testSessionToken
	ctx.Application.PasskeyAllowedOrigins = appOrigins
	ctx.UserInputs = map[string]string{
		inputCredentialID:      testCredentialIDValue,
		inputClientDataJSON:    "eyJ0eXBlIjoid2ViYXV0aG4uY3JlYXRlIn0",
		inputAttestationObject: "attestation-object-data",
	}

	authUser := newPasskeyAuthenticatedUser()
	suite.mockAuthnProvider.On("Enroll", mock.Anything, mock.Anything, mock.MatchedBy(
		func(creds map[string]interface{}) bool {
			req, ok := creds[passkey.CredentialType].(*passkey.PasskeyRegistrationFinishRequest)
			return ok && len(req.AllowedOrigins) == 1 && req.AllowedOrigins[0] == appOrigins[0]
		}), mock.Anything, mock.Anything, mock.Anything).Return(authUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}
