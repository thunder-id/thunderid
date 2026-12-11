// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
)

type UserTypeResolverTestSuite struct {
	suite.Suite
	mockEntityTypeService *entitytypemock.EntityTypeServiceInterfaceMock
	mockFlowFactory       *coremock.FlowFactoryInterfaceMock
	mockOUService         *ouprovidermock.OrganizationUnitProviderMock
	executor              *userTypeResolver
}

func TestUserTypeResolverSuite(t *testing.T) {
	suite.Run(t, new(UserTypeResolverTestSuite))
}

func (suite *UserTypeResolverTestSuite) SetupTest() {
	suite.mockEntityTypeService = entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())

	defaultInputs := []providers.Input{
		{
			Ref:        "usertype_input",
			Identifier: userTypeKey,
			Type:       "SELECT",
			Required:   true,
		},
	}

	// Mock the CreateExecutor method to return a base executor
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameUserTypeResolver, providers.ExecutorTypeRegistration,
		defaultInputs, []providers.Input{}, mock.Anything).
		Return(createMockUserTypeResolverExecutor(suite.T()))

	suite.mockOUService = ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	suite.executor = newUserTypeResolver(suite.mockFlowFactory, suite.mockEntityTypeService, suite.mockOUService)
}

func createMockUserTypeResolverExecutor(t *testing.T) providers.Executor {
	defaultInputs := []providers.Input{
		{
			Ref:        "usertype_input",
			Identifier: userTypeKey,
			Type:       "SELECT",
			Required:   true,
		},
	}
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(ExecutorNameUserTypeResolver).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeRegistration).Maybe()
	mockExec.On("GetDefaultInputs").Return(defaultInputs).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()

	// HasRequiredInputs returns true if userType input is present
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) bool {
			if val, ok := ctx.UserInputs[userTypeKey]; ok && val != "" {
				return true
			}
			return false
		},
	).Maybe()

	return mockExec
}

func (suite *UserTypeResolverTestSuite) TestNewUserTypeResolver() {
	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockEntityTypeService := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())

	defaultInputs := []providers.Input{
		{
			Ref:        "usertype_input",
			Identifier: userTypeKey,
			Type:       "SELECT",
			Required:   true,
		},
	}

	mockFlowFactory.On("CreateExecutor", ExecutorNameUserTypeResolver, providers.ExecutorTypeRegistration,
		defaultInputs, []providers.Input{}, mock.Anything).
		Return(createMockUserTypeResolverExecutor(suite.T()))

	mockOUService := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	executor := newUserTypeResolver(mockFlowFactory, mockEntityTypeService, mockOUService)

	assert.NotNil(suite.T(), executor)
	assert.Equal(suite.T(), ExecutorNameUserTypeResolver, executor.GetName())
}

func (suite *UserTypeResolverTestSuite) TestExecute_AuthenticationFlow_WithAllowedUserTypes() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		RuntimeData: map[string]string{},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Empty(suite.T(), result.RuntimeData[categoryTypeKey])
	assert.Empty(suite.T(), result.RuntimeData[categoryNameKey])
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeByHandle")
}

func (suite *UserTypeResolverTestSuite) TestExecute_AuthenticationFlow_NoAllowedUserTypes() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{},
			},
		},
		RuntimeData: map[string]string{},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrAuthNotAvailableForApp.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeByHandle")
}

func (suite *UserTypeResolverTestSuite) TestExecute_UnsupportedFlowType() {
	testCases := []struct {
		name     string
		flowType providers.FlowType
	}{
		{
			name:     "UnknownFlowType",
			flowType: providers.FlowType("UNKNOWN"),
		},
		{
			name:     "EmptyFlowType",
			flowType: providers.FlowType(""),
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()

			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    tc.flowType,
				Application: providers.Application{
					InboundAuthProfile: providers.InboundAuthProfile{
						AllowedUserTypes: []string{"employee"},
					},
				},
				RuntimeData: map[string]string{},
			}

			result, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.NotNil(suite.T(), result)
			assert.Equal(suite.T(), providers.ExecComplete, result.Status)
			assert.Empty(suite.T(), result.RuntimeData[categoryTypeKey])
			assert.Empty(suite.T(), result.RuntimeData[categoryNameKey])
			suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeByHandle")
		})
	}
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserTypeProvidedInInput_Success() {
	testCases := []struct {
		name             string
		allowedUserTypes []string
		providedUserType string
		expectedOUID     string
	}{
		{
			name:             "Valid user type with OU",
			allowedUserTypes: []string{"employee", "customer"},
			providedUserType: "employee",
			expectedOUID:     "ou-123",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()

			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeRegistration,
				Application: providers.Application{
					InboundAuthProfile: providers.InboundAuthProfile{
						AllowedUserTypes: tc.allowedUserTypes,
					},
				},
				UserInputs: map[string]string{
					userTypeKey: tc.providedUserType,
				},
				RuntimeData: map[string]string{},
			}

			entityType := &entitytype.EntityType{
				ID:                    "schema-123",
				Handle:                tc.providedUserType,
				OUID:                  tc.expectedOUID,
				AllowSelfRegistration: true,
			}
			suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, tc.providedUserType).
				Return(entityType, nil)

			result, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.NotNil(suite.T(), result)
			assert.Equal(suite.T(), providers.ExecComplete, result.Status)
			assert.Equal(suite.T(), tc.providedUserType, result.RuntimeData[categoryTypeKey])
			assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
			assert.Equal(suite.T(), tc.expectedOUID, result.RuntimeData[defaultOUIDKey])

			suite.mockEntityTypeService.AssertExpectations(suite.T())
		})
	}
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserTypeProvidedInInput_NoOU() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{},
	}

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "",
		AllowSelfRegistration: true,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(entityType, nil)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "no organization unit found for user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserTypeProvidedInInput_NotAllowed() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		UserInputs: map[string]string{
			userTypeKey: "partner",
		},
		RuntimeData: map[string]string{},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrUserTypeNotAllowed.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeByHandle")
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserTypeProvidedInInput_OUResolutionFails() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee"},
			},
		},
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{},
	}

	svcErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "SCHEMA-500",
		Error: tidcommon.I18nMessage{
			Key: "error.test.internal_server_error", DefaultValue: "Internal Server Error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_retrieve_ou", DefaultValue: "Failed to retrieve OU",
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(nil, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to resolve user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_NoAllowedUserTypes() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrSelfRegNotAvailableForApp.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeByHandle")
}

func (suite *UserTypeResolverTestSuite) TestExecute_SingleAllowedUserType_Success() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "ou-123",
		AllowSelfRegistration: true,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(entityType, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-123", result.RuntimeData[defaultOUIDKey])

	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_SingleAllowedUserType_NoOU() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "",
		AllowSelfRegistration: true,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(entityType, nil)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "no organization unit found for user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_SingleAllowedUserType_OUResolutionFails() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	svcErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "SCHEMA-500",
		Error: tidcommon.I18nMessage{
			Key: "error.test.internal_server_error", DefaultValue: "Internal Server Error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_retrieve_ou", DefaultValue: "Failed to retrieve OU",
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(nil, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to resolve user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_MultipleAllowedUserTypes_PromptUser() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer", "partner"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// Mock all three user types with self registration enabled
	for _, userType := range []string{"employee", "customer", "partner"} {
		entityType := &entitytype.EntityType{
			ID:                    "schema-" + userType,
			Handle:                userType,
			OUID:                  "ou-" + userType,
			AllowSelfRegistration: true,
		}
		suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, userType).
			Return(entityType, nil)
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, result.Status)
	assert.NotEmpty(suite.T(), result.Inputs)
	assert.Len(suite.T(), result.Inputs, 1)

	requiredInput := result.Inputs[0]
	assert.Equal(suite.T(), userTypeKey, requiredInput.Identifier)
	assert.Equal(suite.T(), "SELECT", requiredInput.Type)
	assert.Equal(suite.T(), "usertype_input", requiredInput.Ref)
	assert.True(suite.T(), requiredInput.Required)
	assert.ElementsMatch(suite.T(), []string{"employee", "customer", "partner"}, requiredInput.Options)

	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_EmptyUserTypeInput() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		UserInputs: map[string]string{
			userTypeKey: "",
		},
		RuntimeData: map[string]string{},
	}

	// Mock both user types with self registration enabled
	for _, userType := range []string{"employee", "customer"} {
		entityType := &entitytype.EntityType{
			ID:                    "schema-" + userType,
			Handle:                userType,
			OUID:                  "ou-" + userType,
			AllowSelfRegistration: true,
		}
		suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, userType).
			Return(entityType, nil)
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, result.Status)
	assert.NotEmpty(suite.T(), result.Inputs)
	assert.Len(suite.T(), result.Inputs, 1)

	requiredInput := result.Inputs[0]
	assert.Equal(suite.T(), userTypeKey, requiredInput.Identifier)
	assert.Equal(suite.T(), "SELECT", requiredInput.Type)

	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserTypeProvidedInInput_SelfRegistrationDisabled() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee"},
			},
		},
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{},
	}

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "ou-123",
		AllowSelfRegistration: false,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything, mock.Anything, "employee").
		Return(entityType, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrSelfRegDisabledForUserType.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_SingleAllowedUserType_SelfRegistrationDisabled() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "ou-123",
		AllowSelfRegistration: false,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything, mock.Anything, "employee").
		Return(entityType, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrSelfRegDisabledForUserType.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_MultipleAllowedUserTypes_OnlyOneSelfRegEnabled() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer", "partner"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// Only customer has self-registration enabled
	employeeSchema := &entitytype.EntityType{
		ID:                    "schema-employee",
		Handle:                "employee",
		OUID:                  "ou-employee",
		AllowSelfRegistration: false,
	}
	customerSchema := &entitytype.EntityType{
		ID:                    "schema-customer",
		Handle:                "customer",
		OUID:                  "ou-customer",
		AllowSelfRegistration: true,
	}
	partnerSchema := &entitytype.EntityType{
		ID:                    "schema-partner",
		Handle:                "partner",
		OUID:                  "ou-partner",
		AllowSelfRegistration: false,
	}

	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(employeeSchema, nil)
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "customer").
		Return(customerSchema, nil)
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "partner").
		Return(partnerSchema, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "customer", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-customer", result.RuntimeData[defaultOUIDKey])
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_MultipleAllowedUserTypes_NoSelfRegEnabled() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// None have self-registration enabled
	employeeSchema := &entitytype.EntityType{
		ID:                    "schema-employee",
		Handle:                "employee",
		OUID:                  "ou-employee",
		AllowSelfRegistration: false,
	}
	customerSchema := &entitytype.EntityType{
		ID:                    "schema-customer",
		Handle:                "customer",
		OUID:                  "ou-customer",
		AllowSelfRegistration: false,
	}

	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(employeeSchema, nil)
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "customer").
		Return(customerSchema, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrSelfRegNotAvailableForApp.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_MultipleAllowedUserTypes_SchemaResolutionFails() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// First schema succeeds, second fails
	employeeSchema := &entitytype.EntityType{
		ID:                    "schema-employee",
		Handle:                "employee",
		OUID:                  "ou-employee",
		AllowSelfRegistration: true,
	}
	svcErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "SCHEMA-500",
		Error: tidcommon.I18nMessage{
			Key: "error.test.internal_server_error", DefaultValue: "Internal Server Error",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_retrieve_schema", DefaultValue: "Failed to retrieve schema",
		},
	}

	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(employeeSchema, nil)
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "customer").
		Return(nil, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to resolve user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_RegistrationFlow_NodeAllowedUserTypes_FiltersAppAllowed() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer", "partner"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee", "customer"},
		},
	}

	// Mock schemas for the two filtered user types
	employeeSchema := &entitytype.EntityType{Handle: "employee", OUID: "ou-123", AllowSelfRegistration: true}
	customerSchema := &entitytype.EntityType{Handle: "customer", OUID: "ou-456", AllowSelfRegistration: true}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(employeeSchema, nil)
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "customer").
		Return(customerSchema, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, result.Status)
	assert.Len(suite.T(), result.Inputs, 1)
	assert.ElementsMatch(suite.T(), []string{"employee", "customer"}, result.Inputs[0].Options)
}

func (suite *UserTypeResolverTestSuite) TestExecute_RegistrationFlow_NodeAllowedUserTypes_SingleAutoSelect() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer", "partner"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee"},
		},
	}

	mockSchema := &entitytype.EntityType{Handle: "employee", OUID: "ou-123", AllowSelfRegistration: true}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", ctx.Context, mock.Anything, "employee").
		Return(mockSchema, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-123", result.RuntimeData[defaultOUIDKey])
}

func (suite *UserTypeResolverTestSuite) TestExecute_RegistrationFlow_NodeAllowedUserTypes_NoneMatchApp() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer"},
			},
		},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"partner"},
		},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrNoValidUserTypes.Error.DefaultValue, result.Error.Error.DefaultValue)
}

func (suite *UserTypeResolverTestSuite) TestExecute_RegistrationFlow_NodeAllowedUserTypes_InputValidation() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes: []string{"employee", "customer", "partner"},
			},
		},
		UserInputs:  map[string]string{userTypeKey: "partner"},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee", "customer"},
		},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	// "partner" is in application allowed but NOT in node allowed, so resolveUserTypeFromInput
	// won't find it in the filtered allowed list
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrUserTypeNotAllowed.Error.DefaultValue, result.Error.Error.DefaultValue)
}

func (suite *UserTypeResolverTestSuite) TestEntityTypeAndOU_Success() {
	suite.SetupTest()

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "ou-123",
		AllowSelfRegistration: true,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", context.Background(), mock.Anything, "employee").
		Return(entityType, nil)

	schema, ouID, err := suite.executor.entityTypeAndOU(context.Background(), entitytype.TypeCategoryUser, "employee")

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), schema)
	assert.Equal(suite.T(), "ou-123", ouID)
	assert.Equal(suite.T(), "employee", schema.Handle)
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestEntityTypeAndOU_NoOUFound() {
	suite.SetupTest()

	entityType := &entitytype.EntityType{
		ID:                    "schema-123",
		Handle:                "employee",
		OUID:                  "",
		AllowSelfRegistration: true,
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", context.Background(), mock.Anything, "employee").
		Return(entityType, nil)

	schema, ouID, err := suite.executor.entityTypeAndOU(context.Background(), entitytype.TypeCategoryUser, "employee")

	assert.NotNil(suite.T(), err)
	assert.Nil(suite.T(), schema)
	assert.Equal(suite.T(), "", ouID)
	assert.Contains(suite.T(), err.Error(), "no organization unit found for user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestEntityTypeAndOU_SchemaNotFound() {
	suite.SetupTest()

	svcErr := &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "SCHEMA-404",
		Error: tidcommon.I18nMessage{Key: "error.test.not_found", DefaultValue: "Not Found"},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.user_type_not_found", DefaultValue: "User type not found",
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", context.Background(), mock.Anything, "employee").
		Return(nil, svcErr)

	schema, ouID, err := suite.executor.entityTypeAndOU(context.Background(), entitytype.TypeCategoryUser, "employee")

	assert.NotNil(suite.T(), err)
	assert.Nil(suite.T(), schema)
	assert.Equal(suite.T(), "", ouID)
	assert.Contains(suite.T(), err.Error(), "failed to resolve user type")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_UserTypeProvided_Success() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding, // User Onboarding Flow
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{},
	}

	entityType := &entitytype.EntityType{
		ID:     "schema-123",
		Handle: "employee",
		OUID:   "ou-123",
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, mock.Anything, "employee").
		Return(entityType, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-123", result.RuntimeData[defaultOUIDKey])

	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_UserTypeProvided_Invalid() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs: map[string]string{
			userTypeKey: "invalid_user",
		},
		RuntimeData: map[string]string{},
	}

	// Mock schema retrieval failing
	svcErr := &tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "SCHEMA-404",
		Error: tidcommon.I18nMessage{Key: "error.test.not_found", DefaultValue: "Not Found"},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.user_type_not_found", DefaultValue: "User type not found",
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, mock.Anything, "invalid_user").
		Return(nil, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err) // Logic returns ExecFailure, not error
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrInvalidUserType.Error.DefaultValue, result.Error.Error.DefaultValue)

	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_NoUserType_SchemaListEmpty() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// Mock GetEntityTypeList returning empty list
	emptyList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(emptyList, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrNoUserTypesAvailable.Error.DefaultValue, result.Error.Error.DefaultValue)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_NoUserType_SchemaListError() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	svcErr := &tidcommon.ServiceError{
		Type:  tidcommon.ServerErrorType,
		Error: tidcommon.I18nMessage{Key: "error.test.simulated_error", DefaultValue: "Simulated Error"},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(nil, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrUserTypeRetrievalFailed.Error.DefaultValue, result.Error.Error.DefaultValue)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_NoUserType_SingleSchema_AutoSelect() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// Mock GetEntityTypeList returning a single schema
	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "ou-123"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-123", result.RuntimeData[defaultOUIDKey])
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_NoUserType_PromptUser() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}

	// Mock GetEntityTypeList returning schemas
	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee"},
			{Handle: "customer"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, result.Status)
	assert.Len(suite.T(), result.Inputs, 1)

	// Verify options in the prompt
	requiredInput := result.Inputs[0]
	assert.Equal(suite.T(), userTypeKey, requiredInput.Identifier)
	assert.ElementsMatch(suite.T(), []string{"employee", "customer"}, requiredInput.Options)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_AllowedUserTypes_SingleAutoSelect() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee"},
		},
	}

	// Mock GetEntityTypeList returning multiple schemas
	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "ou-123"},
			{Handle: "customer", OUID: "ou-456"},
			{Handle: "partner", OUID: "ou-789"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-123", result.RuntimeData[defaultOUIDKey])
}

func (suite *UserTypeResolverTestSuite) TestFlowSelectsTheOnlyAllowedTypeOnTheSecondPage() {
	const pageSize = serverconst.MaxPageSize
	selected := fmt.Sprintf("type-%03d", pageSize+1)
	firstPage := make([]entitytype.EntityTypeListItem, pageSize)
	for i := range firstPage {
		firstPage[i] = entitytype.EntityTypeListItem{Handle: fmt.Sprintf("type-%03d", i+1), OUID: "ou-1"}
	}

	for _, flowType := range []providers.FlowType{providers.FlowTypeUserOnboarding, providers.FlowTypeInvitation} {
		suite.Run(string(flowType), func() {
			suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
				entitytype.TypeCategoryUser, pageSize, 0, false).
				Return(&entitytype.EntityTypeListResponse{Types: firstPage, TotalResults: pageSize + 1}, nil).Once()
			suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
				entitytype.TypeCategoryUser, pageSize, pageSize, false).
				Return(&entitytype.EntityTypeListResponse{
					Types:        []entitytype.EntityTypeListItem{{Handle: selected, OUID: "ou-1"}},
					TotalResults: pageSize + 1,
				}, nil).Once()
			ctx := &providers.NodeContext{
				Context:  context.Background(),
				FlowType: flowType,
				NodeProperties: map[string]interface{}{
					propertyKeyAllowedUserTypes: []interface{}{selected},
				},
			}

			result, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Require().NotNil(result)
			suite.Require().Equal(providers.ExecComplete, result.Status)
			suite.Equal(selected, result.RuntimeData[categoryTypeKey])
			suite.Equal("ou-1", result.RuntimeData[defaultOUIDKey])
		})
	}
}

func (suite *UserTypeResolverTestSuite) TestOnboardingStopsAtAnExactPageBoundary() {
	const pageSize = serverconst.MaxPageSize
	types := make([]entitytype.EntityTypeListItem, 2*pageSize)
	for i := range types {
		types[i] = entitytype.EntityTypeListItem{Handle: fmt.Sprintf("type-%03d", i+1), OUID: "ou-1"}
	}
	for offset := 0; offset < len(types); offset += pageSize {
		suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
			entitytype.TypeCategoryUser, pageSize, offset, false).
			Return(&entitytype.EntityTypeListResponse{
				Types:        types[offset : offset+pageSize],
				TotalResults: len(types),
			}, nil).Once()
	}
	ctx := &providers.NodeContext{Context: context.Background(), FlowType: providers.FlowTypeUserOnboarding}

	result, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecUserInputRequired, result.Status)
	suite.Require().Len(result.Inputs, 1)
	suite.Require().Len(result.Inputs[0].Options, len(types))
	for i, item := range types {
		suite.Equal(item.Handle, result.Inputs[0].Options[i])
	}
}

func (suite *UserTypeResolverTestSuite) TestInvitationResolvesAnAllowedTypeOnceWhenPagesOverlap() {
	const pageSize = serverconst.MaxPageSize
	firstPage := make([]entitytype.EntityTypeListItem, pageSize)
	for i := range firstPage {
		firstPage[i] = entitytype.EntityTypeListItem{Handle: fmt.Sprintf("type-%03d", i+1), OUID: "ou-1"}
	}
	selected := firstPage[pageSize-1]
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
		entitytype.TypeCategoryUser, pageSize, 0, false).
		Return(&entitytype.EntityTypeListResponse{Types: firstPage, TotalResults: pageSize + 1}, nil).Once()
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
		entitytype.TypeCategoryUser, pageSize, pageSize, false).
		Return(&entitytype.EntityTypeListResponse{
			Types:        []entitytype.EntityTypeListItem{selected},
			TotalResults: pageSize + 1,
		}, nil).Once()
	ctx := &providers.NodeContext{
		Context:  context.Background(),
		FlowType: providers.FlowTypeInvitation,
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{selected.Handle},
		},
	}

	result, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecComplete, result.Status)
	suite.Equal(selected.Handle, result.RuntimeData[categoryTypeKey])
	suite.Empty(result.Inputs)
}

func (suite *UserTypeResolverTestSuite) TestOnboardingAppliesOUFilterAfterAShortPage() {
	const (
		pageSize   = serverconst.MaxPageSize
		selectedOU = "ou-child"
		ancestorOU = "ou-parent"
		ancestor   = "parent-type"
	)
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
		entitytype.TypeCategoryUser, pageSize, 0, false).
		Return(&entitytype.EntityTypeListResponse{
			Types:        []entitytype.EntityTypeListItem{{Handle: "unrelated-type", OUID: "ou-other"}},
			TotalResults: pageSize + 1,
		}, nil).Once()
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
		entitytype.TypeCategoryUser, pageSize, pageSize, false).
		Return(&entitytype.EntityTypeListResponse{
			Types:        []entitytype.EntityTypeListItem{{Handle: ancestor, OUID: ancestorOU}},
			TotalResults: pageSize + 1,
		}, nil).Once()
	suite.mockOUService.On("IsParent", runtimeContext, "ou-other", selectedOU).Return(false, nil).Once()
	suite.mockOUService.On("IsParent", runtimeContext, ancestorOU, selectedOU).Return(true, nil).Once()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		FlowType:    providers.FlowTypeUserOnboarding,
		RuntimeData: map[string]string{ouIDKey: selectedOU},
	}

	result, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecComplete, result.Status)
	suite.Equal(ancestor, result.RuntimeData[categoryTypeKey])
	suite.Equal(ancestorOU, result.RuntimeData[defaultOUIDKey])
}

func (suite *UserTypeResolverTestSuite) TestOnboardingFailsWhenALaterTypePageCannotBeRead() {
	const pageSize = serverconst.MaxPageSize
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
		entitytype.TypeCategoryUser, pageSize, 0, false).
		Return(&entitytype.EntityTypeListResponse{
			Types:        []entitytype.EntityTypeListItem{{Handle: "first-type", OUID: "ou-1"}},
			TotalResults: pageSize + 1,
		}, nil).Once()
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext,
		entitytype.TypeCategoryUser, pageSize, pageSize, false).
		Return(nil, &tidcommon.InternalServerError).Once()
	ctx := &providers.NodeContext{Context: context.Background(), FlowType: providers.FlowTypeUserOnboarding}

	result, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecFailure, result.Status)
	suite.Require().NotNil(result.Error)
	suite.Equal(ErrUserTypeRetrievalFailed.Code, result.Error.Code)
	suite.Empty(result.Inputs)
	suite.NotContains(result.RuntimeData, categoryTypeKey)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_AllowedUserTypes_MultiplePrompt() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee", "customer"},
		},
	}

	// Mock GetEntityTypeList returning multiple schemas including non-allowed ones
	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "ou-123"},
			{Handle: "customer", OUID: "ou-456"},
			{Handle: "partner", OUID: "ou-789"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, result.Status)
	assert.Len(suite.T(), result.Inputs, 1)

	requiredInput := result.Inputs[0]
	assert.ElementsMatch(suite.T(), []string{"employee", "customer"}, requiredInput.Options)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_AllowedUserTypes_NoneValidInSystem() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"nonexistent"},
		},
	}

	// Mock GetEntityTypeList returning schemas that don't match the allowed list
	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "ou-123"},
			{Handle: "customer", OUID: "ou-456"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrNoValidUserTypes.Error.DefaultValue, result.Error.Error.DefaultValue)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_AllowedUserTypes_InputNotInAllowed() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{userTypeKey: "partner"},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee", "customer"},
		},
	}

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrUserTypeNotAllowed.Error.DefaultValue, result.Error.Error.DefaultValue)
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboardingFlow_AllowedUserTypes_InputInAllowed() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{userTypeKey: "employee"},
		RuntimeData: map[string]string{},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee", "customer"},
		},
	}

	mockSchema := &entitytype.EntityType{Handle: "employee", OUID: "ou-123"}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, mock.Anything, "employee").
		Return(mockSchema, nil)

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "ou-123", result.RuntimeData[defaultOUIDKey])
}

func (suite *UserTypeResolverTestSuite) TestPrompt_ForwardsInputsInForwardedData() {
	suite.SetupTest()

	options := []string{"employee", "customer", "partner"}
	execResp := &providers.ExecutorResponse{
		ForwardedData: map[string]interface{}{},
	}

	suite.executor.prompt(&providers.NodeContext{Context: context.Background()}, entitytype.TypeCategoryUser,
		options, suite.executor.GetDefaultInputs(), execResp, suite.executor.logger)

	// Verify status and inputs are set
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)
	assert.Len(suite.T(), execResp.Inputs, 1)
	assert.Equal(suite.T(), userTypeKey, execResp.Inputs[0].Identifier)
	assert.ElementsMatch(suite.T(), options, execResp.Inputs[0].Options)

	// Verify ForwardedData is set with inputs
	assert.NotNil(suite.T(), execResp.ForwardedData)
	forwardedInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs]
	assert.True(suite.T(), ok, "ForwardedData should contain 'inputs' key")

	// Type assert and verify
	inputsSlice, ok := forwardedInputs.([]providers.Input)
	assert.True(suite.T(), ok, "ForwardedData['inputs'] should be []providers.Input")
	assert.Len(suite.T(), inputsSlice, 1)
	assert.Equal(suite.T(), userTypeKey, inputsSlice[0].Identifier)
	assert.ElementsMatch(suite.T(), options, inputsSlice[0].Options)
}

func (suite *UserTypeResolverTestSuite) TestPrompt_WithEmptyOptions() {
	suite.SetupTest()

	options := []string{}
	execResp := &providers.ExecutorResponse{
		ForwardedData: map[string]interface{}{},
	}

	suite.executor.prompt(&providers.NodeContext{Context: context.Background()}, entitytype.TypeCategoryUser,
		options, suite.executor.GetDefaultInputs(), execResp, suite.executor.logger)

	// Verify status is set
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)
	assert.Len(suite.T(), execResp.Inputs, 1)

	// Verify ForwardedData is still set even with empty options
	assert.NotNil(suite.T(), execResp.ForwardedData)
	forwardedInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs]
	assert.True(suite.T(), ok, "ForwardedData should contain 'inputs' key even with empty options")

	inputsSlice, ok := forwardedInputs.([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), inputsSlice, 1)
	assert.Empty(suite.T(), inputsSlice[0].Options)
}

func (suite *UserTypeResolverTestSuite) TestPrompt_PreservesExistingForwardedData() {
	suite.SetupTest()

	options := []string{"employee"}
	execResp := &providers.ExecutorResponse{
		ForwardedData: map[string]interface{}{
			"existingKey": "existingValue",
		},
	}

	suite.executor.prompt(&providers.NodeContext{Context: context.Background()}, entitytype.TypeCategoryUser,
		options, suite.executor.GetDefaultInputs(), execResp, suite.executor.logger)

	// Verify existing ForwardedData is preserved
	assert.NotNil(suite.T(), execResp.ForwardedData)
	assert.Equal(suite.T(), "existingValue", execResp.ForwardedData["existingKey"])

	// Verify new inputs key is added
	forwardedInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs]
	assert.True(suite.T(), ok)
	assert.NotNil(suite.T(), forwardedInputs)
}

// --- OU-first flow tests (UserOnboarding with ouId in RuntimeData) ---

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_UserTypeValidForOU() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{
			ouIDKey: "child-ou-456",
		},
	}

	entityType := &entitytype.EntityType{
		ID:     "schema-123",
		Handle: "employee",
		OUID:   "parent-ou-123",
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, mock.Anything, "employee").
		Return(entityType, nil)
	suite.mockOUService.On("IsParent", mock.Anything, "parent-ou-123", "child-ou-456").
		Return(true, (*tidcommon.ServiceError)(nil))

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "parent-ou-123", result.RuntimeData[defaultOUIDKey])
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_UserTypeNotValidForOU() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{
			ouIDKey: "unrelated-ou-789",
		},
	}

	entityType := &entitytype.EntityType{
		ID:     "schema-123",
		Handle: "employee",
		OUID:   "parent-ou-123",
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, mock.Anything, "employee").
		Return(entityType, nil)
	suite.mockOUService.On("IsParent", mock.Anything, "parent-ou-123", "unrelated-ou-789").
		Return(false, (*tidcommon.ServiceError)(nil))

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrUserTypeNotValidForOU.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_IsParentServiceError() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs: map[string]string{
			userTypeKey: "employee",
		},
		RuntimeData: map[string]string{
			ouIDKey: "child-ou-456",
		},
	}

	entityType := &entitytype.EntityType{
		ID:     "schema-123",
		Handle: "employee",
		OUID:   "parent-ou-123",
	}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, mock.Anything, "employee").
		Return(entityType, nil)
	svcErr := &tidcommon.ServiceError{
		Type:  tidcommon.ServerErrorType,
		Error: tidcommon.I18nMessage{Key: "error.test.internal_error", DefaultValue: "internal error"},
	}
	suite.mockOUService.On("IsParent", mock.Anything, "parent-ou-123", "child-ou-456").
		Return(false, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to validate user type against selected OU")
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_FiltersSchemasByOU() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey: "child-ou-456",
		},
	}

	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "parent-ou-123"},
			{Handle: "customer", OUID: "other-ou-789"},
			{Handle: "partner", OUID: "parent-ou-123"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	// employee's OU is ancestor of selected OU
	suite.mockOUService.On("IsParent", mock.Anything, "parent-ou-123", "child-ou-456").
		Return(true, (*tidcommon.ServiceError)(nil))
	// customer's OU is NOT ancestor of selected OU
	suite.mockOUService.On("IsParent", mock.Anything, "other-ou-789", "child-ou-456").
		Return(false, (*tidcommon.ServiceError)(nil))

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, result.Status)
	assert.Len(suite.T(), result.Inputs, 1)
	// Only employee and partner should remain (both have parent-ou-123)
	assert.ElementsMatch(suite.T(), []string{"employee", "partner"}, result.Inputs[0].Options)
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_FiltersSchemasToSingle_AutoSelect() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey: "child-ou-456",
		},
	}

	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "parent-ou-123"},
			{Handle: "customer", OUID: "other-ou-789"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	suite.mockOUService.On("IsParent", mock.Anything, "parent-ou-123", "child-ou-456").
		Return(true, (*tidcommon.ServiceError)(nil))
	suite.mockOUService.On("IsParent", mock.Anything, "other-ou-789", "child-ou-456").
		Return(false, (*tidcommon.ServiceError)(nil))

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecComplete, result.Status)
	assert.Equal(suite.T(), "employee", result.RuntimeData[categoryTypeKey])
	assert.Equal(suite.T(), string(entitytype.TypeCategoryUser), result.RuntimeData[categoryNameKey])
	assert.Equal(suite.T(), "parent-ou-123", result.RuntimeData[defaultOUIDKey])
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_AllSchemasFilteredOut() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey: "unrelated-ou-999",
		},
	}

	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "ou-123"},
			{Handle: "customer", OUID: "ou-456"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	suite.mockOUService.On("IsParent", mock.Anything, "ou-123", "unrelated-ou-999").
		Return(false, (*tidcommon.ServiceError)(nil))
	suite.mockOUService.On("IsParent", mock.Anything, "ou-456", "unrelated-ou-999").
		Return(false, (*tidcommon.ServiceError)(nil))

	result, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, result.Status)
	assert.Equal(suite.T(), ErrNoValidUserTypes.Error.DefaultValue, result.Error.Error.DefaultValue)
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *UserTypeResolverTestSuite) TestExecute_UserOnboarding_OUFirst_IsParentErrorAbortsFiltering() {
	suite.SetupTest()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeUserOnboarding,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey: "child-ou-456",
		},
	}

	schemaList := &entitytype.EntityTypeListResponse{
		Types: []entitytype.EntityTypeListItem{
			{Handle: "employee", OUID: "parent-ou-123"},
			{Handle: "customer", OUID: "error-ou"},
		},
	}
	suite.mockEntityTypeService.On("GetEntityTypeList", runtimeContext, mock.Anything, 100, 0, false).
		Return(schemaList, nil)

	suite.mockOUService.On("IsParent", mock.Anything, "parent-ou-123", "child-ou-456").
		Return(true, (*tidcommon.ServiceError)(nil))
	svcErr := &tidcommon.ServiceError{
		Type:  tidcommon.ServerErrorType,
		Error: tidcommon.I18nMessage{Key: "error.test.internal_error", DefaultValue: "internal error"},
	}
	suite.mockOUService.On("IsParent", mock.Anything, "error-ou", "child-ou-456").
		Return(false, svcErr)

	result, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to check OU ancestry for schema customer")
	suite.mockOUService.AssertExpectations(suite.T())
}

// runtimeContext matches a service call made with the server's authority, as an onboarding flow's reads are.
var runtimeContext = mock.MatchedBy(security.IsRuntimeContext)

// A inviting admin picks a type defined above their own unit, which their own token cannot read.
func (suite *UserTypeResolverTestSuite) TestExecute_UserInvitationFlow_ResolvesOverARuntimeView() {
	ctx := &providers.NodeContext{
		Context:     adminContext(),
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeInvitation,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{ouIDKey: "ou-a"},
		NodeProperties: map[string]interface{}{
			propertyKeyAllowedUserTypes: []interface{}{"employee"},
		},
	}
	runtime := mock.MatchedBy(security.IsRuntimeContext)
	suite.mockEntityTypeService.On("GetEntityTypeList", runtime, entitytype.TypeCategoryUser, 100, 0, false).
		Return(&entitytype.EntityTypeListResponse{
			Types: []entitytype.EntityTypeListItem{{Handle: "employee", OUID: "root-ou"}},
		}, nil)
	suite.mockOUService.On("IsParent", runtime, "root-ou", "ou-a").Return(true, nil)

	result, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, result.Status)
	suite.Equal("employee", result.RuntimeData[categoryTypeKey])
	suite.Equal("root-ou", result.RuntimeData[defaultOUIDKey])
	suite.False(security.IsRuntimeContext(ctx.Context), "the caller's own context must stay as it was")
}

// An invitation flow is bound to one user type, which it must name.
func (suite *UserTypeResolverTestSuite) TestExecute_UserInvitationFlow_MustNameOneType() {
	for name, allowed := range map[string]interface{}{
		"none": nil, "two": []interface{}{"employee", "customer"},
	} {
		suite.Run(name, func() {
			ctx := &providers.NodeContext{
				Context:        adminContext(),
				FlowType:       providers.FlowTypeInvitation,
				UserInputs:     map[string]string{},
				RuntimeData:    map[string]string{ouIDKey: "ou-a"},
				NodeProperties: map[string]interface{}{propertyKeyAllowedUserTypes: allowed},
			}

			result, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecFailure, result.Status)
			suite.Equal(ErrInvitationEntityTypeNotNamed.Code, result.Error.Code)
			suite.Equal(string(entitytype.TypeCategoryUser), result.Error.ErrorDescription.Params["entity"])
		})
	}
}
