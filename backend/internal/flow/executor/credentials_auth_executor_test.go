// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
)

type CredentialsAuthExecutorTestSuite struct {
	suite.Suite
	mockEntityProvider *entityprovidermock.EntityProviderInterfaceMock
	mockAuthnProvider  *managermock.AuthnProviderManagerMock
	mockFlowFactory    *coremock.FlowFactoryInterfaceMock
	executor           *credentialsAuthExecutor
}

func TestCredentialsAuthExecutorSuite(t *testing.T) {
	suite.Run(t, new(CredentialsAuthExecutorTestSuite))
}

func (suite *CredentialsAuthExecutorTestSuite) SetupTest() {
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())

	defaultInputs := []providers.Input{
		{Identifier: userAttributeUsername, Type: providers.InputTypeText, Required: true},
		{Identifier: userAttributePassword, Type: providers.InputTypePassword, Required: true},
	}

	// Mock the embedded identifying executor first
	identifyingMock := createMockIdentifyingExecutor(suite.T())
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameIdentifying, providers.ExecutorTypeUtility,
		mock.Anything, mock.Anything, mock.Anything).Return(identifyingMock).Maybe()

	mockExec := createMockCredentialsAuthExecutor(suite.T())
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameCredentialsAuth, providers.ExecutorTypeAuthentication,
		defaultInputs, []providers.Input{}, mock.Anything).Return(mockExec)

	suite.executor = newCredentialsAuthExecutor(suite.mockFlowFactory, suite.mockEntityProvider,
		suite.mockAuthnProvider)
}

// newCredentialsAuthAuthenticatedUser creates an AuthUser that returns true for IsAuthenticated().
func newCredentialsAuthAuthenticatedUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`))
	return authUser
}

func createMockIdentifyingExecutor(t *testing.T) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(ExecutorNameIdentifying).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeUtility).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	return mockExec
}

func createMockExecutorWithCustomInputs(t *testing.T, name string,
	inputs []providers.Input) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(name).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	mockExec.On("GetDefaultInputs").Return(inputs).Maybe()
	mockExec.On("GetRequiredInputs", mock.Anything).Return(inputs).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) bool {
			for _, input := range inputs {
				if input.Required {
					value, exists := ctx.UserInputs[input.Identifier]
					if !exists || value == "" {
						execResp.Inputs = inputs
						execResp.Status = providers.ExecUserInputRequired
						return false
					}
				}
			}
			return true
		}).Maybe()
	return mockExec
}

func createMockCredentialsAuthExecutor(t *testing.T) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(ExecutorNameCredentialsAuth).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeAuthentication).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{
		{Identifier: userAttributeUsername, Type: providers.InputTypeText, Required: true},
		{Identifier: userAttributePassword, Type: providers.InputTypePassword, Required: true},
	}).Maybe()
	mockExec.On("GetRequiredInputs", mock.Anything).Return([]providers.Input{
		{Identifier: userAttributeUsername, Type: providers.InputTypeText, Required: true},
		{Identifier: userAttributePassword, Type: providers.InputTypePassword, Required: true},
	}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) bool {
			username, hasUsername := ctx.UserInputs[userAttributeUsername]
			password, hasPassword := ctx.UserInputs[userAttributePassword]
			if !hasUsername || username == "" || !hasPassword || password == "" {
				execResp.Inputs = []providers.Input{
					{Identifier: userAttributeUsername, Type: providers.InputTypeText, Required: true},
					{Identifier: userAttributePassword, Type: providers.InputTypePassword, Required: true},
				}
				execResp.Status = providers.ExecUserInputRequired
				return false
			}
			return true
		}).Maybe()
	return mockExec
}

func (suite *CredentialsAuthExecutorTestSuite) TestNewCredentialsAuthExecutor() {
	assert.NotNil(suite.T(), suite.executor)
	assert.NotNil(suite.T(), suite.executor.authnProvider)
	assert.NotNil(suite.T(), suite.executor.entityProvider)
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_Success_AuthenticationFlow() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
		RuntimeData: make(map[string]string),
	}

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_Success_WithEmailAttribute() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"email":    "test@example.com",
			"password": "password123",
		},
		RuntimeData: make(map[string]string),
	}

	// Override GetRequiredInputs to return email and password as required fields
	originalInputs := []providers.Input{
		{Identifier: "email", Type: providers.InputTypeText, Required: true},
		{Identifier: "password", Type: providers.InputTypePassword, Required: true},
	}
	suite.executor.Executor = createMockExecutorWithCustomInputs(
		suite.T(), ExecutorNameCredentialsAuth, originalInputs)

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		"email": "test@example.com",
	}, map[string]interface{}{
		"password": "password123",
	}, mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_Success_RegistrationFlow() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			userAttributeUsername: "newuser",
			userAttributePassword: "password123",
		},
		RuntimeData: make(map[string]string),
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		userAttributeUsername: "newuser",
	}).Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.False(suite.T(), resp.AuthUser.IsAuthenticated())
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_RegistrationFlow_LinkingVerificationAuthenticates() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
		RuntimeData: map[string]string{common.RuntimeKeyLinkingVerificationRequested: dataValueTrue},
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).
		Return(newCredentialsAuthAuthenticatedUser(), providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
	suite.mockAuthnProvider.AssertExpectations(suite.T())
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_Success_WithMultipleAttributes() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"email":    "test@example.com",
			"phone":    "+1234567890",
			"password": "password123",
		},
		RuntimeData: make(map[string]string),
	}

	// Override GetRequiredInputs to return email, phone, and password as required fields
	customInputs := []providers.Input{
		{Identifier: "email", Type: providers.InputTypeText, Required: true},
		{Identifier: "phone", Type: providers.InputTypeText, Required: true},
		{Identifier: "password", Type: providers.InputTypePassword, Required: true},
	}
	suite.executor.Executor = createMockExecutorWithCustomInputs(
		suite.T(), ExecutorNameCredentialsAuth, customInputs)

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		"email": "test@example.com",
		"phone": "+1234567890",
	}, map[string]interface{}{
		"password": "password123",
	}, mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_UserInputRequired() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs:  map[string]string{},
		RuntimeData: make(map[string]string),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.NotEmpty(suite.T(), resp.Inputs)
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_AuthenticationFailed() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "wrongpassword",
		},
		RuntimeData: make(map[string]string),
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "wrongpassword",
	}, mock.Anything, mock.Anything, mock.Anything).Return(providers.AuthUser{},
		(providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.invalid_credentials", DefaultValue: "Invalid credentials",
			},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), ErrEntityAuthFailed.Code, resp.Error.Code)
	assert.NotEmpty(suite.T(), resp.Inputs, "Inputs should be re-populated for retry")
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_UserNotFound_AuthenticationFlow() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "nonexistent",
			userAttributePassword: "password123",
		},
		RuntimeData: make(map[string]string),
	}

	// Authenticate internally calls IdentifyEntity and returns user not found error
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "nonexistent",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).Return(providers.AuthUser{},
		(providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.user_not_found", DefaultValue: "User not found"},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), ErrEntityAuthFailed.Code, resp.Error.Code,
		"Failure reason should contain authentication failure message")
	assert.NotEmpty(suite.T(), resp.Inputs, "Inputs should be re-populated for retry")
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_UserAlreadyExists_RegistrationFlow() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			userAttributeUsername: "existinguser",
			userAttributePassword: "password123",
		},
		RuntimeData: make(map[string]string),
	}

	userID := testUserID
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		userAttributeUsername: "existinguser",
	}).Return(&userID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_ServiceError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
		RuntimeData: make(map[string]string),
	}

	// Authenticate returns a server error (e.g., database error)
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).Return(providers.AuthUser{},
		(providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Error: tidcommon.I18nMessage{Key: "error.test.database_error", DefaultValue: "database error"},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_AuthenticationServiceError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
		RuntimeData: make(map[string]string),
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Error: tidcommon.I18nMessage{
				Key: "error.test.internal_server_error", DefaultValue: "internal server error",
			},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAuthFailed.Code, resp.Error.Code)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestAuthenticateUser_SuccessfulAuthentication() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
	}

	execResp := &providers.ExecutorResponse{
		RuntimeData: make(map[string]string),
	}

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	err := suite.executor.authenticateUser(ctx, execResp)

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), execResp.AuthUser.IsAuthenticated())
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestAuthenticateUser_Success_WithAuthenticatedClaims() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
	}

	execResp := &providers.ExecutorResponse{
		RuntimeData: make(map[string]string),
	}

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	runtimeAttrs := providers.AuthenticatedClaims{
		"username": "testuser",
		"email":    "fetched@example.com",
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).Return(authenticatedAuthUser, runtimeAttrs, nil)

	err := suite.executor.authenticateUser(ctx, execResp)

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), execResp.AuthUser.IsAuthenticated())
	assert.Equal(suite.T(), "testuser", execResp.RuntimeData["username"])
	assert.Equal(suite.T(), "fetched@example.com", execResp.RuntimeData["email"])
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestAuthenticateUser_AuthenticationFlow_NoRedundantIdentifyEntity() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
	}

	execResp := &providers.ExecutorResponse{
		RuntimeData: make(map[string]string),
	}

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	err := suite.executor.authenticateUser(ctx, execResp)

	assert.NoError(suite.T(), err)
	assert.True(suite.T(), execResp.AuthUser.IsAuthenticated())
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestAuthenticateUser_RegistrationFlow_CallsIdentifyEntity() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			userAttributeUsername: "newuser",
			userAttributePassword: "password123",
		},
	}

	execResp := &providers.ExecutorResponse{
		RuntimeData: make(map[string]string),
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		userAttributeUsername: "newuser",
	}).Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	err := suite.executor.authenticateUser(ctx, execResp)

	assert.NoError(suite.T(), err)
	assert.False(suite.T(), execResp.AuthUser.IsAuthenticated())
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser")
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_RetryableAuthenticationErrors() {
	tests := []struct {
		name              string
		username          string
		password          string
		errorCode         string
		expectedErrorCode string
		message           string
	}{
		{
			name:              "Invalid credentials",
			username:          "testuser",
			password:          "wrongpassword",
			errorCode:         authnprovidermgr.ErrorAuthenticationFailed.Code,
			expectedErrorCode: ErrInvalidCredentials.Code,
			message:           "Should return specific failure reason for invalid credentials",
		},
		{
			name:              "User not found",
			username:          "nonexistent",
			password:          "password123",
			errorCode:         authnprovidermgr.ErrorUserNotFound.Code,
			expectedErrorCode: ErrEntityNotFound.Code,
			message:           "Should return specific failure reason for user not found",
		},
	}

	for _, tt := range tests {
		suite.T().Run(tt.name, func(t *testing.T) {
			suite.mockAuthnProvider.ExpectedCalls = nil
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeAuthentication,
				UserInputs: map[string]string{
					userAttributeUsername: tt.username,
					userAttributePassword: tt.password,
				},
				RuntimeData: make(map[string]string),
			}

			suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
				userAttributeUsername: tt.username,
			}, map[string]interface{}{
				userAttributePassword: tt.password,
			}, mock.Anything, mock.Anything, mock.Anything).Return(
				providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
					Type: tidcommon.ClientErrorType,
					Code: tt.errorCode,
				})

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(t, err)
			assert.NotNil(t, resp)
			assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
			assert.Equal(t, tt.expectedErrorCode, resp.Error.Code, tt.message)
			assert.NotEmpty(t, resp.Inputs, "Inputs should be re-populated for retry")
			assert.Len(t, resp.Inputs, 2, "Should include both username and password inputs")
			suite.mockAuthnProvider.AssertExpectations(t)
		})
	}
}

func (suite *CredentialsAuthExecutorTestSuite) TestGetAuthenticatedUser_ClientError_ReturnsInputsForRetry() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributeUsername: "testuser",
			userAttributePassword: "password123",
		},
	}

	execResp := &providers.ExecutorResponse{
		RuntimeData: make(map[string]string),
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, map[string]interface{}{
		userAttributeUsername: "testuser",
	}, map[string]interface{}{
		userAttributePassword: "password123",
	}, mock.Anything, mock.Anything, mock.Anything).Return(
		providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			Code:             authnprovidermgr.ErrorAuthenticationFailed.Code,
			ErrorDescription: tidcommon.I18nMessage{Key: "error.test.wrong_password", DefaultValue: "wrong password"},
		})

	err := suite.executor.authenticateUser(ctx, execResp)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status,
		"Should return ExecUserInputRequired for invalid credentials")
	assert.Equal(suite.T(), ErrInvalidCredentials.Code, execResp.Error.Code)
	assert.NotEmpty(suite.T(), execResp.Inputs, "Inputs should be re-populated for retry")
	assert.Len(suite.T(), execResp.Inputs, 2, "Should include both username and password inputs")
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_PreResolvedUser_RequestsPassword() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			userAttributeUserID: "pre-resolved-user-123",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Len(suite.T(), resp.Inputs, 1)
	assert.Equal(suite.T(), userAttributePassword, resp.Inputs[0].Identifier)
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_PreResolvedUser_WithPassword() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributePassword: "password123",
		},
		RuntimeData: map[string]string{
			userAttributeUserID: "pre-resolved-user-123",
		},
		Application: providers.Application{},
	}

	authenticatedAuthUser := newCredentialsAuthAuthenticatedUser()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
		map[string]interface{}{userAttributeUserID: "pre-resolved-user-123"},
		map[string]interface{}{userAttributePassword: "password123"},
		mock.Anything, mock.Anything, mock.Anything).
		Return(authenticatedAuthUser, providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
}

// A flow a CIBA request calls has no identify step of its own, so the user the request names is the one whose
// credentials it checks.
func (suite *CredentialsAuthExecutorTestSuite) TestExecute_RequestedSubject_IsTheUserWhoseCredentialsAreChecked() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributePassword: "password123",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedSubjectID: "requested-user-123",
		},
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
		map[string]interface{}{userAttributeUserID: "requested-user-123"},
		map[string]interface{}{userAttributePassword: "password123"},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newCredentialsAuthAuthenticatedUser(), providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_RequestedSubject_AsksOnlyForThePassword() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedSubjectID: "requested-user-123",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Len(suite.T(), resp.Inputs, 1)
	assert.Equal(suite.T(), userAttributePassword, resp.Inputs[0].Identifier)
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_SelfFlowUser_AsksOnlyForThePassword() {
	for name, flowType := range map[string]providers.FlowType{
		"in a self flow":                   providers.FlowTypeSelf,
		"in a flow that a self flow calls": providers.FlowTypeAuthentication,
	} {
		suite.Run(name, func() {
			ctx := &providers.NodeContext{ExecutionID: "flow-123", FlowType: flowType,
				UserInputs: map[string]string{}, RuntimeData: map[string]string{}}
			ctx.SetSelfFlowUser("self-user-123")

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecUserInputRequired, resp.Status)
			suite.Require().Len(resp.Inputs, 1)
			suite.Equal(userAttributePassword, resp.Inputs[0].Identifier)
		})
	}
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_SelfFlowUser_IsTheUserWhoseCredentialsAreChecked() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeSelf,
		UserInputs:  map[string]string{userAttributeUsername: "someone-else", userAttributePassword: "password123"},
		RuntimeData: map[string]string{userAttributeUserID: "identified-user-123"},
	}
	ctx.SetSelfFlowUser("self-user-123")

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
		mock.MatchedBy(func(identifiers map[string]interface{}) bool {
			return identifiers[userAttributeUserID] == "self-user-123"
		}),
		map[string]interface{}{userAttributePassword: "password123"},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newCredentialsAuthAuthenticatedUser(), providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_SelfFlowUser_WinsOverASubmittedUserID() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeSelf,
		UserInputs:  map[string]string{userAttributeUserID: "identified-user", userAttributePassword: "password123"},
		RuntimeData: map[string]string{},
	}
	ctx.SetSelfFlowUser("self-user-123")
	suite.executor.Executor = createMockExecutorWithCustomInputs(suite.T(), ExecutorNameCredentialsAuth,
		[]providers.Input{
			{Identifier: userAttributeUserID, Type: providers.InputTypeText, Required: true},
			{Identifier: userAttributePassword, Type: providers.InputTypePassword, Required: true},
		})

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
		map[string]interface{}{userAttributeUserID: "self-user-123"},
		map[string]interface{}{userAttributePassword: "password123"},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newCredentialsAuthAuthenticatedUser(), providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// In a registration flow a self flow calls, the step finds the signed-in user and fails, checking no password.
func (suite *CredentialsAuthExecutorTestSuite) TestExecute_SelfFlowUser_InARegistrationFlowFindsTheUser() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{userAttributeUsername: "new-user", userAttributePassword: "password123"},
		RuntimeData: map[string]string{},
	}
	ctx.SetSelfFlowUser("self-user-123")
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, "self-user-123").
		Return(&providers.Entity{ID: "self-user-123", Category: providers.EntityCategoryUser}, nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrEntityAlreadyExists.Code, resp.Error.Code)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *CredentialsAuthExecutorTestSuite) TestExecute_OwnIdentifiedUser_WinsOverTheRequestedSubject() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			userAttributePassword: "password123",
		},
		RuntimeData: map[string]string{
			userAttributeUserID:                 "own-user-123",
			common.RuntimeKeyRequestedSubjectID: "requested-user-123",
		},
	}

	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
		map[string]interface{}{userAttributeUserID: "own-user-123"},
		map[string]interface{}{userAttributePassword: "password123"},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newCredentialsAuthAuthenticatedUser(), providers.AuthenticatedClaims{}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// Once the user is known, a failed attempt asks for the credentials again and not for the identifier.
func (suite *CredentialsAuthExecutorTestSuite) TestExecute_RequestedSubject_RetryAsksOnlyForTheCredentials() {
	cases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{name: "a wrong password", svcErr: &authnprovidermgr.ErrorAuthenticationFailed,
			wantCode: ErrInvalidCredentials.Code},
		{name: "a stated lock", svcErr: &authnprovidermgr.ErrorAccountLocked, wantCode: ErrAccountLocked.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeAuthentication,
				UserInputs:  map[string]string{userAttributePassword: "password123"},
				RuntimeData: map[string]string{common.RuntimeKeyRequestedSubjectID: "requested-user-123"},
			}
			execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}
			suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
				map[string]interface{}{userAttributeUserID: "requested-user-123"},
				map[string]interface{}{userAttributePassword: "password123"},
				mock.Anything, mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), tc.svcErr)

			err := suite.executor.authenticateUser(ctx, execResp)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)
			assert.Equal(suite.T(), tc.wantCode, execResp.Error.Code)
			assert.Len(suite.T(), execResp.Inputs, 1)
			if len(execResp.Inputs) == 1 {
				assert.Equal(suite.T(), userAttributePassword, execResp.Inputs[0].Identifier)
			}
		})
	}
}

// A stated hold re-prompts, so the form still offers recovery.
func (suite *CredentialsAuthExecutorTestSuite) TestExecute_StatedHoldsDifferFromEachOther() {
	cases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{name: "a stated lock", svcErr: &authnprovidermgr.ErrorAccountLocked, wantCode: ErrAccountLocked.Code},
		{name: "a stated suspension", svcErr: &authnprovidermgr.ErrorAccountSuspended,
			wantCode: ErrAccountSuspended.Code},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything,
				map[string]interface{}{userAttributeUsername: "testuser"},
				map[string]interface{}{userAttributePassword: "correcthorse"},
				mock.Anything, mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, (providers.AuthenticatedClaims)(nil), tc.svcErr).Once()

			resp, err := suite.executor.Execute(&providers.NodeContext{
				ExecutionID: "flow-hold",
				FlowType:    providers.FlowTypeAuthentication,
				UserInputs: map[string]string{
					userAttributeUsername: "testuser",
					userAttributePassword: "correcthorse",
				},
				RuntimeData: make(map[string]string),
			})

			suite.Require().NoError(err)
			suite.Equal(providers.ExecUserInputRequired, resp.Status)
			suite.Require().NotNil(resp.Error)
			suite.Equal(tc.wantCode, resp.Error.Code)
			suite.NotEmpty(resp.Inputs)
		})
	}
}
