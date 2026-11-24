// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/user"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/agentmgtprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/groupmock"
	"github.com/thunder-id/thunderid/tests/mocks/rolemock"
	"github.com/thunder-id/thunderid/tests/mocks/usermgtprovidermock"
)

const (
	testUserType            = "INTERNAL"
	testAgentType           = "SERVICE_AGENT"
	testNewAgentID          = "agent-new"
	testNewUserID           = "user-new"
	methodGetRequiredInputs = "GetRequiredInputs"
	attributeEmail          = "email"
	attributePassword       = "password"
	attributePin            = "pin"
)

type ProvisioningExecutorTestSuite struct {
	suite.Suite
	mockGroupService          *groupmock.GroupServiceInterfaceMock
	mockRoleService           *rolemock.RoleServiceInterfaceMock
	mockRoleAssignmentService *rolemock.RoleAssignmentServiceInterfaceMock
	mockFlowFactory           *coremock.FlowFactoryInterfaceMock
	mockEntityProvider        *entityprovidermock.EntityProviderInterfaceMock
	mockUserMgtProvider       *usermgtprovidermock.UserMgtProviderMock
	mockAgentMgtProvider      *agentmgtprovidermock.AgentMgtProviderMock
	mockEntityTypeService     *entitytypemock.EntityTypeServiceInterfaceMock
	mockAuthnProvider         *managermock.AuthnProviderManagerMock
	executor                  *provisioningExecutor
	// ownSignIn turns off the catch-all sign-in expectation, for a test that sets its own.
	ownSignIn bool
}

func TestProvisioningExecutorSuite(t *testing.T) {
	suite.Run(t, new(ProvisioningExecutorTestSuite))
}

func (suite *ProvisioningExecutorTestSuite) SetupTest() {
	suite.mockGroupService = groupmock.NewGroupServiceInterfaceMock(suite.T())
	suite.mockRoleService = rolemock.NewRoleServiceInterfaceMock(suite.T())
	suite.mockRoleAssignmentService = rolemock.NewRoleAssignmentServiceInterfaceMock(suite.T())
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	suite.mockUserMgtProvider = usermgtprovidermock.NewUserMgtProviderMock(suite.T())
	suite.mockAgentMgtProvider = agentmgtprovidermock.NewAgentMgtProviderMock(suite.T())
	suite.mockEntityTypeService = entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.ownSignIn = false
	suite.mockAuthnProvider.On("AuthenticateUser",
		mock.MatchedBy(func(any) bool { return !suite.ownSignIn }), mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), providers.AuthenticatedClaims{},
			(*tidcommon.ServiceError)(nil)).Maybe()

	// Mock the embedded identifying executor first
	identifyingMock := suite.createMockIdentifyingExecutor()
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameIdentifying, providers.ExecutorTypeUtility,
		mock.Anything, mock.Anything, mock.Anything).Return(identifyingMock).Maybe()

	mockExec := suite.createMockProvisioningExecutor()
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameProvisioning, providers.ExecutorTypeRegistration,
		[]providers.Input{}, []providers.Input{}, mock.Anything).Return(mockExec)

	suite.executor = newProvisioningExecutor(suite.mockFlowFactory,
		suite.mockGroupService, suite.mockRoleService, suite.mockRoleAssignmentService, suite.mockEntityProvider,
		suite.mockUserMgtProvider, suite.mockAgentMgtProvider, suite.mockEntityTypeService,
		suite.mockAuthnProvider)
}

// expectSchemaForProvisioning sets up the schema service mocks for Execute tests.
// The (true,true) mock covers both HasRequiredInputs and getAttributesForProvisioning.
// This version does NOT include credentials - use expectSchemaWithCredentials if needed.
func (suite *ProvisioningExecutorTestSuite) expectSchemaForProvisioning() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Required: false},
			{Attribute: attributeEmail, Required: false},
			{Attribute: "sub", Required: false},
		}, nil).Maybe()
}

// expectSchemaForAgentProvisioning sets up the agent type schema mock for agent-mode Execute tests.
func (suite *ProvisioningExecutorTestSuite) expectSchemaForAgentProvisioning() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "name", Required: true}, {Attribute: "model", Required: false},
		}, nil).Maybe()
}

// expectProvisionedSignIn requires the created entity to be signed in with the provisioned-entity
// credential, in place of the suite's catch-all expectation.
func (suite *ProvisioningExecutorTestSuite) expectProvisionedSignIn(entityID string) {
	suite.ownSignIn = true
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: entityID},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), providers.AuthenticatedClaims{}, (*tidcommon.ServiceError)(nil)).Once()
}

// expectNoExistingUserFor mocks the existing-user lookup over attrs as finding nothing.
func (suite *ProvisioningExecutorTestSuite) expectNoExistingUserFor(attrs map[string]interface{}) {
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
}

func (suite *ProvisioningExecutorTestSuite) createMockIdentifyingExecutor() providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(suite.T())
	mockExec.On("GetName").Return(ExecutorNameIdentifying).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeUtility).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	return mockExec
}

func (suite *ProvisioningExecutorTestSuite) createMockProvisioningExecutor() providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(suite.T())
	mockExec.On("GetName").Return(ExecutorNameProvisioning).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeRegistration).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse) bool {
			if len(ctx.NodeInputs) == 0 {
				return true
			}
			for _, input := range ctx.NodeInputs {
				if _, ok := ctx.UserInputs[input.Identifier]; !ok {
					if _, ok := ctx.RuntimeData[input.Identifier]; !ok {
						execResp.Inputs = append(execResp.Inputs, input)
					}
				}
			}
			return len(execResp.Inputs) == 0
		}).Maybe()
	// Stands in for the embedded base (internal/flow/core/executor.go), which the mocked base
	// intercepts: a pre-resolved user ID in runtime data wins, then the resolved entity reference.
	mockExec.On("GetUserIDFromContext", mock.Anything, mock.Anything, mock.Anything).Return(
		func(ctx *providers.NodeContext, execResp *providers.ExecutorResponse,
			authnProvider providers.AuthnProviderManager) string {
			if val, ok := ctx.RuntimeData[userAttributeUserID]; ok && val != "" {
				return val
			}
			if authnProvider == nil || !ctx.AuthUser.IsAuthenticated() {
				return ""
			}
			authUser, entityRef, err := authnProvider.GetEntityReference(ctx.Context, ctx.AuthUser)
			execResp.AuthUser = authUser
			if err != nil || entityRef == nil {
				return ""
			}
			return entityRef.EntityID
		}).Maybe()
	mockExec.On("GetInputs", mock.Anything).Return([]providers.Input{}).Maybe()
	mockExec.On(methodGetRequiredInputs, mock.Anything).Return([]providers.Input{}).Maybe()
	return mockExec
}

<<<<<<< HEAD
=======
// A federated sign-in that account linking resolved to an existing user is not provisioned, even
// when the provider's claims would not identify that user.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_ResolvedUserSkipsProvisioning() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		RuntimeData: map[string]string{
			userAttributeUserID:                          "existing-user-id",
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
			attributeEmail:                               "a@example.com",
			"sub":                                        "federated-sub",
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Nil(suite.T(), resp.Error)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything)
}

// A federated sign-in that account linking resolved reaches provisioning through the AuthUser's
// entity reference, with no user ID in runtime data.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_ResolvedEntityReferenceSkipsProvisioning() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
			attributeEmail: "a@example.com",
			"sub":          "federated-sub",
		},
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), &providers.EntityReference{EntityID: testExistingUserID},
			(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Nil(suite.T(), resp.Error)
	assert.True(suite.T(), resp.AuthUser.IsAuthenticated())
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything)
}

// newResolvedCrossOUAuthnContext returns a sign-in resolved to testExistingUserID, eligible for
// provisioning into testOUID, with cross-OU provisioning set to crossOU.
func newResolvedCrossOUAuthnContext(crossOU bool) *providers.NodeContext {
	return &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		RuntimeData: map[string]string{
			userAttributeUserID: testExistingUserID,
			ouIDKey:             testOUID,
			userTypeKey:         testUserType,
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
			attributeEmail: "a@example.com",
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: crossOU,
		},
	}
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_ResolvedUserInTargetOU_SkipsProvisioning() {
	suite.mockEntityProvider.On("GetEntity", mock.Anything, testExistingUserID).
		Return(&providers.Entity{ID: testExistingUserID, OUID: testOUID}, nil)

	resp, err := suite.executor.Execute(newResolvedCrossOUAuthnContext(true))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Nil(suite.T(), resp.Error)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_ResolvedUserOutsideTargetOU_NoCrossOU_Skips() {
	resp, err := suite.executor.Execute(newResolvedCrossOUAuthnContext(false))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Nil(suite.T(), resp.Error)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "GetEntity", mock.Anything)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_ResolvedUserOutsideTargetOU_Provisions() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{attributeEmail: "a@example.com"}
	suite.mockEntityProvider.On("GetEntity", mock.Anything, testExistingUserID).
		Return(&providers.Entity{ID: testExistingUserID, OUID: "ou-source"}, nil)
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "not found", ""))
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
		return u.OUID == testOUID
	}), mock.Anything).Return(&providers.Entity{ID: testNewUserID, Type: testUserType, OUID: testOUID}, nil)

	resp, err := suite.executor.Execute(newResolvedCrossOUAuthnContext(true))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Nil(suite.T(), resp.Error)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyUserAutoProvisioned])
}

// Uniqueness spans OUs, so a unique attribute the resolved user holds fails cross-OU provisioning.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_CrossOUConflict_Fails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{attributeEmail: "a@example.com"}
	suite.mockEntityProvider.On("GetEntity", mock.Anything, testExistingUserID).
		Return(&providers.Entity{ID: testExistingUserID, OUID: "ou-source"}, nil)
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "not found", ""))
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeAttributeConflict, "Attribute conflict", ""))

	resp, err := suite.executor.Execute(newResolvedCrossOUAuthnContext(true))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrProvisioningAttributeConflict.Code, resp.Error.Code)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Authentication_ResolvedUserLookupError() {
	suite.mockEntityProvider.On("GetEntity", mock.Anything, testExistingUserID).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "db down", ""))

	resp, err := suite.executor.Execute(newResolvedCrossOUAuthnContext(true))

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
}

>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
func (suite *ProvisioningExecutorTestSuite) TestExecute_NonRegistrationFlow() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Success() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser", attributeEmail: "new@example.com"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username":     "newuser",
			attributeEmail: "new@example.com",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "test-group-id",
			"assignRole":  "test-role-id",
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		"username":     "newuser",
		attributeEmail: "new@example.com",
	}).Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == testOUID && u.Type == testUserType
		})).Return(createdUser, nil)
	// A user the node creates is signed in with the provisioned-entity credential.
	suite.expectProvisionedSignIn(testNewUserID)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
		return u.OUID == testOUID && u.Type == testUserType
	}), mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"test-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}}, []string{"test-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
}

// Answered with the authentication error, as any failed sign-in of the created user is.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AFaultSigningInTheCreatedUserFailsTheNode() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser", attributeEmail: "new@example.com"}
	attrsJSON, _ := json.Marshal(attrs)
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser", attributeEmail: "new@example.com"},
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryTypeKey: testUserType},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
	}
	suite.expectNoExistingUserFor(attrs)
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
		Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType, Attributes: attrsJSON}, nil)
	suite.ownSignIn = true
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: testNewUserID},
		mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{}, &tidcommon.InternalServerError).Once()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAuthFailed.Code, resp.Error.Code)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// TestExecute_ResolvedEntityReference_SkipsIdentify verifies a local user resolved by account
// linking is used as-is, even when a second connection reports a different username.
func (suite *ProvisioningExecutorTestSuite) TestExecute_ResolvedEntityReference_SkipsIdentify() {
	suite.expectSchemaForProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
			categoryTypeKey: testUserType,
			"username":      "github-login",
			attributeEmail:  "existing@example.com",
		},
		NodeInputs: []providers.Input{},
	}

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), &providers.EntityReference{EntityID: testExistingUser123ID},
			(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Nil(suite.T(), resp.Error)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// TestExecute_PreResolvedUserIDInRuntimeData_SkipsIdentify verifies a user ID an earlier node put
// in runtime data is used without an attribute lookup.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PreResolvedUserIDInRuntimeData_SkipsIdentify() {
	suite.expectSchemaForProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username":     "newuser",
			attributeEmail: "new@example.com",
		},
		RuntimeData: map[string]string{
			ouIDKey:             testOUID,
			categoryTypeKey:     testUserType,
			userAttributeUserID: testExistingUser123ID,
		},
		NodeInputs: []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_UserAlreadyExists() {
	suite.expectSchemaForProvisioning()
	nodeInputs := []providers.Input{{Identifier: "username", Type: "string", Required: true}}
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "existinguser",
		},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  nodeInputs,
	}

	// Override GetRequiredInputs to return node inputs so the retry path is exercised
	provMock := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	for _, call := range provMock.ExpectedCalls {
		if call.Method == methodGetRequiredInputs {
			call.Unset()
		}
	}
	provMock.On(methodGetRequiredInputs, mock.Anything).Return(nodeInputs).Maybe()

	userID := "user-existing"
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		"username": "existinguser",
	}).Return(&userID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Contains(suite.T(), resp.Error.Error.String(), "The user already exists")
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_NoUserAttributes() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		NodeInputs:  []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CreateUserFails() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "newuser",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
		Return(nil, &tidcommon.InternalServerError)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "creation failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	// The user service error reaches the flow unchanged instead of being flattened.
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, resp.Error.Code)
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CreateUserFails_AttributeConflict() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "existinguser",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
		Return(nil, &user.ErrorAttributeConflict)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeAttributeConflict, "Attribute conflict", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrProvisioningAttributeConflict.Code, resp.Error.Code)
	assert.Equal(suite.T(), ErrProvisioningAttributeConflict.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_AttributesFromAuthUser() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		NodeInputs:  []providers.Input{{Identifier: attributeEmail, Type: "string", Required: true}},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}

	execResp := &providers.ExecutorResponse{
		RuntimeData: make(map[string]string),
	}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result)
	assert.Empty(suite.T(), execResp.Inputs)
}

// TestHasRequiredInputs_PromptsBooleanAttributeAsCheckbox verifies that a missing boolean schema
// attribute is prompted with a boolean input type rather than as free text, so the client can
// render a control that produces a value the schema accepts.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_PromptsBooleanAttributeAsCheckbox() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Type: model.TypeString, Required: true},
			{Attribute: "active", Type: model.TypeBoolean, Required: true},
			{Attribute: "age", Type: model.TypeNumber, Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		NodeInputs:  []providers.Input{},
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}

	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	promptedTypes := make(map[string]string, len(execResp.Inputs))
	for _, input := range execResp.Inputs {
		promptedTypes[input.Identifier] = input.Type
	}
	assert.Equal(suite.T(), providers.InputTypeText, promptedTypes["username"])
	assert.Equal(suite.T(), providers.InputTypeBoolean, promptedTypes["active"])
	assert.Equal(suite.T(), providers.InputTypeNumber, promptedTypes["age"])
}

// TestGetAttributesForProvisioning_ConvertsToSchemaTypes verifies that collected values, which the
// engine carries as strings, reach the store as the types the schema declares.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_ConvertsToSchemaTypes() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Type: model.TypeString, Required: true},
			{Attribute: "active", Type: model.TypeBoolean, Required: true},
			{Attribute: "verified", Type: model.TypeBoolean, Required: true},
			{Attribute: "age", Type: model.TypeNumber, Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			"username": "testuser",
			"active":   "true",
			"age":      "42",
		},
		RuntimeData: map[string]string{categoryTypeKey: testUserType, "verified": "false"},
		NodeInputs:  []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "testuser", result["username"])
	assert.Equal(suite.T(), true, result["active"])
	assert.Equal(suite.T(), false, result["verified"])
	assert.Equal(suite.T(), float64(42), result["age"])
}

// A claim fills an identifying attribute the flow did not collect, but never a credential: a password
// an external party chose is not one the End-User set.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_ExternalClaims() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Type: model.TypeString, Required: true},
			{Attribute: "password", Type: model.TypeString, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1",
				map[string]interface{}{"username": "claimed", "password": "chosen-by-idp"}),
		},
		NodeInputs: []providers.Input{},
	}

	identifying, credentials, err := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "claimed", identifying["username"])
	assert.Empty(suite.T(), credentials)
}

// A connection that keeps the attributes to the session stores only the required claims. Any other
// mode, and a credential issuer, store every claim the schema has, typed by the attribute and leaving
// out a value of the wrong shape.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_ClaimsFollowTheAttributesSyncMode() {
	claims := map[string]interface{}{
		"username": "claimed", "nickname": "nick", "tags": []interface{}{"a", "b"}, "age": 42,
		"title": map[string]interface{}{"prefix": "Dr"},
	}
	all := map[string]interface{}{
		"username": "claimed", "nickname": "nick", "tags": []interface{}{"a", "b"}, "age": float64(42),
	}
	cases := []struct {
		name     string
		identity core.ExternalIdentity
		want     map[string]interface{}
	}{
		{"override received", core.ExternalIdentity{IdpID: "idp-1", Sub: "sub-1", Claims: claims,
			AttributesSync: providers.SyncModeOverrideReceived}, all},
		{"no sync", core.ExternalIdentity{IdpID: "idp-1", Sub: "sub-1", Claims: claims,
			AttributesSync: providers.SyncModeNoSync}, all},
		{"session only", core.ExternalIdentity{IdpID: "idp-1", Sub: "sub-1", Claims: claims,
			AttributesSync: providers.SyncModeSessionOnly}, map[string]interface{}{"username": "claimed"}},
		{"credential issuer", core.ExternalIdentity{Claims: claims}, all},
	}
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Type: model.TypeString, Required: true},
			{Attribute: "nickname", Type: model.TypeString},
			{Attribute: "tags", Type: model.TypeArray},
			{Attribute: "age", Type: model.TypeNumber},
			{Attribute: "title", Type: model.TypeString},
		}, nil)

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			encoded, err := json.Marshal(tc.identity)
			suite.Require().NoError(err)
			ctx := &providers.NodeContext{
				RuntimeData: map[string]string{
					categoryTypeKey:                   testUserType,
					common.RuntimeKeyExternalIdentity: string(encoded),
				},
				NodeInputs: []providers.Input{},
			}

			identifying, _, err := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

			suite.Require().NoError(err)
			suite.Equal(tc.want, identifying)
		})
	}
}

// A claim never stands in for a credential, so a password the flow has not collected is still prompted
// even when the external identity asserts one.
func (suite *ProvisioningExecutorTestSuite) TestBuildMissingInputs_ExternalClaimDoesNotSatisfyCredential() {
	ctx := &providers.NodeContext{
		RuntimeData: map[string]string{
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1",
				map[string]interface{}{"username": "claimed", "password": "chosen-by-idp"}),
		},
	}

	credRequired, _, ncRequired, _ := suite.executor.buildMissingInputs(ctx, []model.AttributeInfo{
		{Attribute: "username", Type: model.TypeString, Required: true},
		{Attribute: "password", Type: model.TypeString, Required: true, Credential: true},
	}, map[string]providers.Input{})

	assert.Empty(suite.T(), ncRequired)
	assert.Len(suite.T(), credRequired, 1)
	assert.Equal(suite.T(), "password", credRequired[0].Identifier)
}

// A claim of the wrong shape for its attribute can't be stored, so the attribute is still prompted.
func (suite *ProvisioningExecutorTestSuite) TestBuildMissingInputs_ClaimOfTheWrongShapeIsPrompted() {
	ctx := &providers.NodeContext{
		RuntimeData: map[string]string{
			common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1",
				map[string]interface{}{"username": "claimed", "title": map[string]interface{}{"prefix": "Dr"}}),
		},
	}

	_, _, ncRequired, _ := suite.executor.buildMissingInputs(ctx, []model.AttributeInfo{
		{Attribute: "username", Type: model.TypeString, Required: true},
		{Attribute: "title", Type: model.TypeString, Required: true},
	}, map[string]providers.Input{})

	suite.Require().Len(ncRequired, 1)
	suite.Equal("title", ncRequired[0].Identifier)
}

// A claim named after the entity type key does not choose the type the user is created as.
func (suite *ProvisioningExecutorTestSuite) TestGetEntityType_IgnoresExternalClaim() {
	ctx := &providers.NodeContext{RuntimeData: map[string]string{
		common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-1", "sub-1",
			map[string]interface{}{categoryTypeKey: "admin"}),
	}}

	assert.Equal(suite.T(), "", suite.executor.getEntityType(ctx))
}

// TestGetAttributesForProvisioning_UnparseableBooleanIsPassedThrough verifies that a value that
// does not parse is left as-is, so schema validation reports it instead of a zero value being
// silently substituted.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_UnparseableBooleanIsPassedThrough() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "active", Type: model.TypeBoolean, Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs:  map[string]string{"active": "affirmative"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "affirmative", result["active"])
}

// TestGetAttributesForProvisioning_SchemaEmpty_ReturnsEmpty verifies that when the schema
// is unavailable (no categoryTypeKey → getEntityType returns ""), an empty map is returned.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_SchemaEmpty_ReturnsEmpty() {
	ctx := &providers.NodeContext{
		UserInputs:  map[string]string{"username": "testuser", attributeEmail: "test@example.com"},
		RuntimeData: map[string]string{},
		NodeInputs:  []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Empty(suite.T(), result)
}

// TestGetAttributesForProvisioning_SchemaWhitelist_ExcludesNonSchemaAttrs verifies that the schema
// acts as a whitelist — attributes not in the schema are excluded even if present in context.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_SchemaWhitelist_ExcludesNonSchemaAttrs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: "username", Required: true}}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			"username": "testuser",
			"userID":   "user-123",
			"code":     "auth-code",
		},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "testuser", result["username"])
	assert.NotContains(suite.T(), result, "userID")
	assert.NotContains(suite.T(), result, "code")
	assert.Equal(suite.T(), []string{"username"}, ctx.GetConsumedInputs(),
		"Only the submitted schema attributes are consumed")
}

func (suite *ProvisioningExecutorTestSuite) TestApplyPinnedValue() {
	schema := []entitytype.AttributeInfo{{Attribute: attributeEmail, Type: "email"}}
	pinned := func(subject string) map[string]string {
		shared, err := sharedVerificationEvidence(verificationEvidence{Pin: &providers.AttributeVerificationPin{
			Subject: subject, Attribute: attributeEmail, Value: "alice@example.com",
			Channel: providers.VerificationChannelEmail,
		}})
		suite.Require().NoError(err)
		return shared
	}
	tests := []struct {
		name      string
		shared    map[string]string
		collected string
		expected  string
	}{
		{"a different value is replaced by the pinned one", pinned(""), "mallory@example.com",
			"alice@example.com"},
		{"the same address in another form is kept", pinned(""), "alice@EXAMPLE.com", "alice@EXAMPLE.com"},
		{"a pin on an existing user changes nothing", pinned("user-1"), "mallory@example.com",
			"mallory@example.com"},
		{"no pin changes nothing", nil, "mallory@example.com", "mallory@example.com"},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			ctx := &providers.NodeContext{SharedRuntimeData: tt.shared}
			attrs := map[string]interface{}{attributeEmail: tt.collected}

			suite.Require().NoError(applyPinnedValue(ctx, schema, attrs))
			suite.Equal(tt.expected, attrs[attributeEmail])
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestCollectedValue_ConsumesTheSubmittedValueItReturns() {
	tests := []struct {
		name       string
		nodeInputs []providers.Input
		runtime    map[string]string
		expected   string
		consumed   []string
	}{
		{"submitted value", nil, map[string]string{}, "submitted", []string{"description"}},
		{"resolved value wins", nil, map[string]string{"description": "resolved"}, "resolved", nil},
		{"constant input is read first",
			[]providers.Input{{Identifier: "description", Constant: true}},
			map[string]string{"description": "resolved"}, "submitted", []string{"description"}},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			ctx := &providers.NodeContext{
				NodeInputs:  tt.nodeInputs,
				UserInputs:  map[string]string{"description": "submitted"},
				RuntimeData: tt.runtime,
			}

			assert.Equal(suite.T(), tt.expected, collectedValue(ctx, "description"))
			assert.Equal(suite.T(), tt.consumed, ctx.GetConsumedInputs())
		})
	}
}

// TestGetAttributesForProvisioning_RequiredAttrsFromMultipleSources verifies that required schema
// attributes are resolved from UserInputs and RuntimeData.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_RequiredAttrsFromMultipleSources() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Required: true},
			{Attribute: attributeEmail, Required: true},
			{Attribute: "given_name", Required: true},
			{Attribute: "phone", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{"username": "testuser"},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			attributeEmail:  "auth@example.com",
			"given_name":    "Test",
			"phone":         "+1234567890",
		},
		NodeInputs: []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "testuser", result["username"])
	assert.Equal(suite.T(), "auth@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "Test", result["given_name"])
	assert.Equal(suite.T(), "+1234567890", result["phone"])
}

// TestGetAttributesForProvisioning_ContextPriority verifies priority: UserInputs wins over
// AuthenticatedUser.Attributes which wins over RuntimeData (first non-empty source wins).
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_ContextPriority() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "name", Required: true},
			{Attribute: "phone", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{attributeEmail: "userinput@example.com"},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			attributeEmail:  "runtime@example.com",
			"name":          "Authn Name",
			"phone":         "+1234567890",
		},
		NodeInputs: []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	// UserInputs is checked first — wins for email.
	assert.Equal(suite.T(), "userinput@example.com", result[attributeEmail])
	// Only in RuntimeData — comes from there.
	assert.Equal(suite.T(), "Authn Name", result["name"])
	// Only in RuntimeData — comes from there.
	assert.Equal(suite.T(), "+1234567890", result["phone"])
}

// TestGetAttributesForProvisioning_AllAttrsCollectedWhenNoNodeInputs verifies that when
// node inputs are empty, all schema attrs with available values are collected (both required and optional).
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_AllAttrsCollectedWhenNoNodeInputs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "phone", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			"phone":         "+1234567890",
		},
		NodeInputs: []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "user@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "+1234567890", result["phone"],
		"optional attr with a value must be collected when node inputs are empty")
}

// TestGetAttributesForProvisioning_OptionalAttrCollectedWhenInNodeInputs verifies that an optional
// schema attr is collected when it is explicitly listed in node inputs.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_OptionalAttrCollectedWhenInNodeInputs() {
	nodeInputs := []providers.Input{
		{Identifier: attributeEmail, Type: "EMAIL_INPUT", Required: true},
		{Identifier: "phone", Type: "TEXT_INPUT", Required: false},
	}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "phone", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			attributeEmail: "user@example.com",
			"phone":        "+1234567890",
		},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  nodeInputs,
	}

	result, _, _ := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "user@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "+1234567890", result["phone"],
		"optional attr in node inputs must be collected")
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_EmptyCredentialFallsBackToRuntime() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			attributePassword: "",
		},
		RuntimeData: map[string]string{
			categoryTypeKey:   testUserType,
			attributePassword: "runtime-secret",
		},
		NodeInputs: []providers.Input{},
	}

	_, credentialAttrs, err := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "runtime-secret", credentialAttrs[attributePassword])
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_CredentialFromUserInputs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			attributePassword: "input-secret",
		},
		RuntimeData: map[string]string{
			categoryTypeKey:   testUserType,
			attributePassword: "runtime-secret",
		},
		NodeInputs: []providers.Input{},
	}

	_, credentialAttrs, err := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "input-secret", credentialAttrs[attributePassword])
}

// newExecutorWithNodeInputs creates a provisioningExecutor whose embedded ExecutorInterface
// returns the given inputs from GetRequiredInputs.
func (suite *ProvisioningExecutorTestSuite) newExecutorWithNodeInputs(inputs []providers.Input) *provisioningExecutor {
	mockExec := coremock.NewExecutorInterfaceMock(suite.T())
	mockExec.On("GetRequiredInputs", mock.Anything).Return(inputs).Maybe()
	mockExec.On("HasRequiredInputs", mock.Anything, mock.Anything).Return(true).Maybe()

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockFlowFactory.On("CreateExecutor", ExecutorNameProvisioning, providers.ExecutorTypeRegistration,
		mock.Anything, mock.Anything, mock.Anything).Return(mockExec)

	identifyingMock := suite.createMockIdentifyingExecutor()
	mockFlowFactory.On("CreateExecutor", ExecutorNameIdentifying, providers.ExecutorTypeUtility,
		mock.Anything, mock.Anything, mock.Anything).Return(identifyingMock).Maybe()

	return newProvisioningExecutor(mockFlowFactory,
		suite.mockGroupService, suite.mockRoleService, suite.mockRoleAssignmentService, suite.mockEntityProvider,
		suite.mockUserMgtProvider, suite.mockAgentMgtProvider, suite.mockEntityTypeService,
		suite.mockAuthnProvider)
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_FilteredPath_RequiredAttrFromUserInputs() {
	nodeInputs := []providers.Input{
		{Identifier: "username", Type: "TEXT_INPUT", Required: true},
		{Identifier: attributeEmail, Type: "EMAIL_INPUT", Required: true},
	}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Required: true},
			{Attribute: attributeEmail, Required: true},
			{Attribute: "mobile_number", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			"username":      "testuser",
			attributeEmail:  "test@example.com",
			"mobile_number": "0771234567",
		},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  nodeInputs,
	}

	result, _, _ := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "testuser", result["username"])
	assert.Equal(suite.T(), "test@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "0771234567", result["mobile_number"],
		"required schema attr from UserInputs must be included even though it is not in node inputs")
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_FilteredPath_RequiredAttrFromAuthnAttrs() {
	nodeInputs := []providers.Input{
		{Identifier: "username", Type: "TEXT_INPUT", Required: true},
	}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Required: true},
			{Attribute: attributeEmail, Required: true},
			{Attribute: "given_name", Required: true},
			{Attribute: "mobile_number", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{"username": "testuser"},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			attributeEmail:  "federated@example.com",
			"given_name":    "Test",
			"mobile_number": "0779876543",
		},
		NodeInputs: nodeInputs,
	}

	result, _, _ := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "testuser", result["username"])
	assert.Equal(suite.T(), "federated@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "Test", result["given_name"])
	assert.Equal(suite.T(), "0779876543", result["mobile_number"])
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_FilteredPath_UserInputTakesPriority() {
	nodeInputs := []providers.Input{
		{Identifier: attributeEmail, Type: "EMAIL_INPUT", Required: true},
	}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "username", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{attributeEmail: "userinput@example.com"},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			"username":      "federateduser",
		},
		NodeInputs: nodeInputs,
	}

	result, _, _ := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "userinput@example.com", result[attributeEmail],
		"UserInputs must win over RuntimeData for the same key")
	assert.Equal(suite.T(), "federateduser", result["username"],
		"required schema attr from RuntimeData must still be included")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_AllowRegistrationWithExistingUser_SkipsProvisioning() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "existinguser",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyAllowRegistrationWithExistingUser: dataValueTrue,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
	}

	userID := testExistingUser123ID
	attrs := map[string]interface{}{
		"username": "existinguser",
	}
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&userID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_NewUser_NoGroupOrRoleProperties() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username":     "newuser",
			attributeEmail: "new@example.com",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
		// No NodeProperties - should skip group/role assignment
	}

	attrs := map[string]interface{}{
		"username":     "newuser",
		attributeEmail: "new@example.com",
	}
	attrsJSON, _ := json.Marshal(attrs)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.MatchedBy(func(u *providers.User) bool {
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		return u.OUID == testOUID && u.Type == testUserType
	})).Return(createdUser, nil)

	// No group/role assignment mocks - assignments should be skipped

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockEntityProvider.AssertExpectations(suite.T())

	// Verify no group/role methods were called
	suite.mockGroupService.AssertNotCalled(suite.T(), "AddMembersToGroups")
	suite.mockRoleAssignmentService.AssertNotCalled(suite.T(), "AddAssigneesToRoles")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_NewUser_CarriesTheProjectTheFlowWasStartedIn() {
	for name, projectID := range map[string]string{"in a project": "project-1", "in no project": ""} {
		suite.Run(name, func() {
			suite.expectSchemaForProvisioning()
			runtimeData := map[string]string{
				ouIDKey:         testOUID,
				categoryTypeKey: testUserType,
			}
			if projectID != "" {
				runtimeData[common.RuntimeKeyProjectID] = projectID
			}
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeUserOnboarding,
				UserInputs: map[string]string{
					"username":     "newuser",
					attributeEmail: "new@example.com",
				},
				RuntimeData: runtimeData,
				NodeInputs: []providers.Input{
					{Identifier: "username", Type: "string", Required: true},
					{Identifier: attributeEmail, Type: "string", Required: true},
				},
			}
			attrs := map[string]interface{}{"username": "newuser", attributeEmail: "new@example.com"}
			suite.expectNoExistingUserFor(attrs)
			suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.MatchedBy(func(u *providers.User) bool {
				return u.ProjectID == projectID
			})).Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType}, nil).Once()

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_UserEligibleForProvisioning() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"username":     "provisioneduser",
			attributeEmail: "provisioned@example.com",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptionalCredentials: false,
		},
	}

	attrs := map[string]interface{}{
		"username":     "provisioneduser",
		attributeEmail: "provisioned@example.com",
	}
	attrsJSON, _ := json.Marshal(attrs)

	createdUser := &providers.User{
		ID:         "user-provisioned",
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.MatchedBy(func(u *providers.User) bool {
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		return u.OUID == testOUID && u.Type == testUserType
	})).Return(createdUser, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyUserAutoProvisioned])
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_UserAutoProvisionedFlag_SetAfterCreation() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser", attributeEmail: "new@example.com"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"username":     "newuser",
			attributeEmail: "new@example.com",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptionalCredentials: false,
		},
	}

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyUserAutoProvisioned],
		"userAutoProvisioned flag should be set to true after successful provisioning")
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_MissingInputs_MissingOUID() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "newuser"}).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == ""
		})).Return(nil, &user.ErrorInvalidOUID).Once()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	// The organization unit is validated by the user service, whose error reaches the flow intact.
	assert.Equal(suite.T(), user.ErrorInvalidOUID.Code, resp.Error.Code)
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

// An ordinary user-provisioning flow must reach the user management provider with the organization
// unit and user type resolved from the node. This is the regression guard for existing provisioning
// flows.
func (suite *ProvisioningExecutorTestSuite) TestExecute_UserProvisioning_DelegatesToUserMgtProvider() {
	suite.expectSchemaForProvisioning()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.User
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			received = args.Get(1).(*providers.User)
		}).
		Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType}, nil).Once()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.NotEqual(suite.T(), providers.ExecFailure, resp.Status)

	// The request carries exactly what the node resolved; the user service owns the rest.
	assert.NotNil(suite.T(), received)
	assert.Equal(suite.T(), testOUID, received.OUID)
	assert.Equal(suite.T(), testUserType, received.Type)
	assert.JSONEq(suite.T(), `{"username":"newuser"}`, string(received.Attributes))
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_MissingInputs_MissingUserType() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{ouIDKey: testOUID},
		NodeInputs:  []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CreateUserFailures() {
	suite.expectSchemaForProvisioning()
	tests := []struct {
		name               string
		createdUser        *providers.User
		createUserError    *tidcommon.ServiceError
		expectedFailReason string
	}{
		{
			// The user service error reaches the flow unchanged rather than being flattened.
			name:               "ServiceReturnsError",
			createdUser:        nil,
			createUserError:    &tidcommon.InternalServerError,
			expectedFailReason: tidcommon.InternalServerError.Error.DefaultValue,
		},
		{
			name:               "CreatedUserIsNil",
			createdUser:        nil,
			createUserError:    nil,
			expectedFailReason: ErrProvisioningFailed.Error.DefaultValue,
		},
		{
			name: "CreatedUserHasEmptyID",
			createdUser: &providers.User{
				ID:         "",
				OUID:       testOUID,
				Type:       testUserType,
				Attributes: []byte(`{"username":"newuser"}`),
			},
			createUserError:    nil,
			expectedFailReason: ErrProvisioningFailed.Error.DefaultValue,
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			// Clear expectations before each test
			suite.mockEntityProvider.ExpectedCalls = nil
			suite.mockUserMgtProvider.ExpectedCalls = nil

			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeRegistration,
				UserInputs: map[string]string{
					"username": "newuser",
				},
				RuntimeData: map[string]string{
					ouIDKey:         testOUID,
					categoryTypeKey: testUserType,
				},
				NodeInputs: []providers.Input{
					{Identifier: "username", Type: "string", Required: true},
				},
			}

			attrs := map[string]interface{}{
				"username": "newuser",
			}
<<<<<<< HEAD
			suite.expectNoExistingUserFor(attrs)
			suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
=======
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
				entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
			suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
				Return(tt.createdUser, tt.createUserError)

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.NotNil(suite.T(), resp)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			assert.Equal(suite.T(), tt.expectedFailReason, resp.Error.Error.DefaultValue)
			suite.mockEntityProvider.AssertExpectations(suite.T())
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestGetOUID() {
	tests := []struct {
		name        string
		runtimeData map[string]string
		userInputs  map[string]string
		expected    string
	}{
		{
			name: "RuntimeOUIDTakesPriority",
			runtimeData: map[string]string{
				ouIDKey:        "ou-from-resolver",
				defaultOUIDKey: "ou-from-usertype",
			},
			userInputs: map[string]string{
				ouIDKey: "ou-from-userinput",
			},
			expected: "ou-from-resolver",
		},
		{
			name: "DefaultOUIDWhenNoExplicitOUID",
			runtimeData: map[string]string{
				defaultOUIDKey: "ou-from-usertype",
			},
			expected: "ou-from-usertype",
		},
		{
			name:        "ReturnsEmptyWhenNotFound",
			runtimeData: map[string]string{},
			expected:    "",
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			ctx := &providers.NodeContext{
				RuntimeData: tt.runtimeData,
				UserInputs:  tt.userInputs,
			}

			ouID, err := suite.executor.getOUID(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tt.expected, ouID)
		})
	}
}

// Each category carries the type to provision into under its own runtime key.
func (suite *ProvisioningExecutorTestSuite) TestGetEntityType() {
	tests := []struct {
		name        string
		category    entitytype.TypeCategory
		runtimeData map[string]string
		expected    string
	}{
		{
			name: "Found",
			runtimeData: map[string]string{
				categoryTypeKey: "CUSTOM_USER_TYPE",
			},
			expected: "CUSTOM_USER_TYPE",
		},
		{
			name:        "NotFound",
			runtimeData: map[string]string{},
			expected:    "",
		},
		{
			// The slot is category-neutral, so an agent run reads what its resolver wrote without
			// the reader knowing which category produced it.
			name: "AgentTypeReadsTheSameSlot",
			runtimeData: map[string]string{
				categoryTypeKey: "CUSTOM_AGENT_TYPE",
			},
			expected: "CUSTOM_AGENT_TYPE",
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			ctx := &providers.NodeContext{
				RuntimeData: tt.runtimeData,
			}

			entityType := suite.executor.getEntityType(ctx)

			assert.Equal(suite.T(), tt.expected, entityType)
		})
	}
}

// The category a type resolver put in the runtime data names the category, and a run that has none
// keeps the default category.
func (suite *ProvisioningExecutorTestSuite) TestResolveCategory() {
	tests := []struct {
		name        string
		runtimeData map[string]string
		expected    entitytype.TypeCategory
		expectErr   bool
	}{
		{name: "NoRuntimeCategoryUsesDefault", expected: defaultProvisioningCategory},
		{
			name:        "EmptyRuntimeCategoryUsesDefault",
			runtimeData: map[string]string{categoryNameKey: ""},
			expected:    defaultProvisioningCategory,
		},
		{
			name:        "UserCategory",
			runtimeData: map[string]string{categoryNameKey: "user"},
			expected:    entitytype.TypeCategoryUser,
		},
		{
			name:        "AgentCategory",
			runtimeData: map[string]string{categoryNameKey: "agent"},
			expected:    entitytype.TypeCategoryAgent,
		},
		{
			name:        "UnknownCategory",
			runtimeData: map[string]string{categoryNameKey: "machine"},
			expectErr:   true,
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			category, err := categoryFromContext(&providers.NodeContext{RuntimeData: tt.runtimeData})

			if tt.expectErr {
				assert.Error(suite.T(), err)
				return
			}
			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tt.expected, category)
		})
	}
}

// The interface entry point carries no category, so it resolves one itself and fails the node when
// the runtime data names an unknown category.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_UnknownCategory_ReturnsFailure() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryNameKey: "machine", categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{}

	assert.False(suite.T(), suite.executor.HasRequiredInputs(ctx, execResp))
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_UnknownCategory_ReturnsError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryNameKey: "machine", categoryTypeKey: testUserType},
	}

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// Creating the entity is the one category-bound step. A category with no creator fails there,
// after the category-independent preparation has run.
// An agent-mode node reaches the agent management provider with the target the node resolved, the
// schema attributes it collected, and the agent's own fields the flow collected. It publishes the
// generated identifier and client credentials, which the create response is the only chance to read.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DelegatesToAgentMgtProvider() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			received = args.Get(1).(*providers.Agent)
		}).
		Return(&providers.Agent{
			ID: testNewAgentID,
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{
					Type: providers.OAuthInboundAuthType,
					OAuthConfig: &providers.OAuthConfigWithSecret{
						ClientID:     "client-abc",
						ClientSecret: "secret-xyz",
					},
				},
			},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model":        "claude",
			"name":         "support-bot",
			descriptionKey: "Handles support tickets",
			logoURLKey:     "https://example.com/logo.png",
		},
		RuntimeData: map[string]string{
			ouIDKey:                    testOUID,
			categoryNameKey:            string(entitytype.TypeCategoryAgent),
			categoryTypeKey:            testAgentType,
			ownerIDKey:                 "user-owner-1",
			common.RuntimeKeyProjectID: "project-1",
		},
		NodeInputs: []providers.Input{{Identifier: "model", Type: "string", Required: true}},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.NotEqual(suite.T(), providers.ExecFailure, resp.Status)

	// The target and the agent's own fields are forwarded as collected; the agent service validates them.
	require.NotNil(suite.T(), received)
	assert.Equal(suite.T(), testOUID, received.OUID)
	assert.Equal(suite.T(), "project-1", received.ProjectID)
	assert.Equal(suite.T(), testAgentType, received.Type)
	assert.Equal(suite.T(), "Handles support tickets", received.Description)
	assert.Equal(suite.T(), "https://example.com/logo.png", received.LogoURL)
	require.NotNil(suite.T(), received.Owner)
	assert.Equal(suite.T(), "user-owner-1", received.Owner.ID)
	assert.Equal(suite.T(), providers.AgentOwnerIDTypeUUID, received.Owner.IDType)
	assert.True(suite.T(), received.Owner.Local(), "the resolver only resolves local users")
	// Only schema attributes reach the attributes payload, and the name is one of them.
	assert.JSONEq(suite.T(), `{"model":"claude","name":"support-bot"}`, string(received.Attributes))

	assert.Equal(suite.T(), testNewAgentID, resp.AdditionalData[common.DataAgentID])
	assert.Equal(suite.T(), "client-abc", resp.AdditionalData[common.DataAgentClientID])
	assert.Equal(suite.T(), "secret-xyz", resp.AdditionalData[common.DataAgentClientSecret])
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// An agent given only a name still provisions: the name is a schema attribute, so it reaches the
// create call in the attributes payload and is checked for an existing agent first.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_NameOnlyProvisionsWithNameAttribute() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			received = args.Get(1).(*providers.Agent)
		}).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	require.NotNil(suite.T(), received)
	assert.JSONEq(suite.T(), `{"name":"support-bot"}`, string(received.Attributes))
}

// An attribute the schema restricts to a fixed set is offered as a choice. A prompt node that
// declares the field itself carries empty options and is enriched from these by identifier, which
// is what lets a flow fix the field order without repeating the permitted values.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_EnumAttributeIsOfferedAsSelect() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "modelProvider", Required: false, Type: "string",
				Enum: []string{"openai", "anthropic", "gemini"}},
			{Attribute: "model", Required: false, Type: "string"},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
		UserInputs: map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.False(suite.executor.HasRequiredInputs(ctx, execResp))

	byID := make(map[string]providers.Input, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		byID[inp.Identifier] = inp
	}

	enumInput, ok := byID["modelProvider"]
	suite.Require().True(ok, "the enum attribute must be prompted")
	suite.Equal(providers.InputTypeSelect, enumInput.Type)
	suite.Equal([]string{"openai", "anthropic", "gemini"}, enumInput.Options,
		"options must keep the order the schema declared them in")
	suite.Equal("modelProvider", enumInput.Ref,
		"an undeclared select needs its ref set so clients can attach the options to the generated component")

	plainInput, ok := byID["model"]
	suite.Require().True(ok)
	suite.NotEqual(providers.InputTypeSelect, plainInput.Type, "an unconstrained attribute stays free text")
	suite.Empty(plainInput.Options)
	suite.Empty(plainInput.Ref)

	forwarded, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	suite.Require().True(ok)
	var forwardedEnum *providers.Input
	for i := range forwarded {
		if forwarded[i].Identifier == "modelProvider" {
			forwardedEnum = &forwarded[i]
		}
	}
	suite.Require().NotNil(forwardedEnum, "the enum attribute must reach the prompt through forwarded data")
	suite.Equal(providers.InputTypeSelect, forwardedEnum.Type)
	suite.Equal([]string{"openai", "anthropic", "gemini"}, forwardedEnum.Options)
}

// inputByIdentifier returns the requested input with the given identifier, failing the test when
// the executor did not request it.
func inputByIdentifier(
	suite *ProvisioningExecutorTestSuite, inputs []providers.Input, identifier string,
) providers.Input {
	for _, input := range inputs {
		if input.Identifier == identifier {
			return input
		}
	}
	suite.FailNow("input was not requested", identifier)
	return providers.Input{}
}

// The enum handling is shared with the user category, so a missing user attribute that the schema
// restricts is offered as a select with its ref set too.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_EnumAttributeIsOfferedAsSelect_ForUsers() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "tier", Required: true, Type: "string", Enum: []string{"free", "pro"}},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.False(suite.executor.HasRequiredInputs(ctx, execResp))

	input := inputByIdentifier(suite, execResp.Inputs, "tier")
	suite.Equal(providers.InputTypeSelect, input.Type)
	suite.Equal([]string{"free", "pro"}, input.Options)
	suite.True(input.Required)
	suite.Equal("tier", input.Ref)
}

// A required enum attribute is a select as well, and is requested ahead of the optional ones.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_RequiredEnumAttributeIsOfferedAsSelect() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "function", Required: true, Type: "string", Enum: []string{"support", "research"}},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.False(suite.executor.HasRequiredInputs(ctx, execResp))

	input := inputByIdentifier(suite, execResp.Inputs, "function")
	suite.Equal(providers.InputTypeSelect, input.Type)
	suite.Equal([]string{"support", "research"}, input.Options)
	suite.True(input.Required)
	suite.Equal("function", input.Ref)
}

// A field the node declares keeps the ref the flow gave it, and still takes its options from the
// schema, so the flow need not repeat the permitted values.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_DeclaredEnumAttributeKeepsItsRef() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "function", Required: false, Type: "string", Enum: []string{"support", "research"}},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "function", Ref: "input_function", Type: providers.InputTypeText},
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.False(suite.executor.HasRequiredInputs(ctx, execResp))

	input := inputByIdentifier(suite, execResp.Inputs, "function")
	suite.Equal(providers.InputTypeSelect, input.Type)
	suite.Equal([]string{"support", "research"}, input.Options)
	suite.Equal("input_function", input.Ref)
}

// A user carries no record fields of its own, so empty attribute maps really do mean nothing was
// supplied and the node must still fail.
func (suite *ProvisioningExecutorTestSuite) TestExecute_UserProvisioning_NoAttributesStillFails() {
	suite.expectSchemaForProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"name": "not-a-user-field"},
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrProvisioningAttrsMissing.Code, resp.Error.Code)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// A provisioned agent is attached to groups and roles as an agent principal. The mapping functions
// are covered separately; this asserts the executor actually applies them, because a correct
// mapping wired to the wrong call would still hand the services a user principal.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_AssignsAsAnAgentPrincipal() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	suite.mockGroupService.On("AddMembersToGroups", mock.Anything,
		[]group.Member{{ID: testNewAgentID, Type: group.MemberTypeAgent}}, []string{"agent-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewAgentID, Type: role.AssigneeTypeAgent}}, []string{"agent-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		NodeProperties: map[string]interface{}{
			common.NodePropertyAssignGroup: "agent-group-id",
			common.NodePropertyAssignRole:  "agent-role-id",
		},
		UserInputs: map[string]string{"name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
}

// isNotDelegated matches an agent that acts on its own behalf.
func isNotDelegated(agent *providers.Agent) bool {
	return !agent.Delegated
}

// Redirect URIs arrive as one comma-separated value and belong to a delegated agent, whose other
// on-behalf-of inputs are supplied here so the table stays about how the value is split.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RedirectURIsInput() {
	tests := []struct {
		name     string
		input    string
		expected []string
	}{
		{name: "SingleURIIsForwarded", input: "https://a.example.com/cb",
			expected: []string{"https://a.example.com/cb"}},
		{name: "SeveralURIsAreSplitAndTrimmed", input: " https://a.example.com/cb , https://b.example.com/cb ",
			expected: []string{"https://a.example.com/cb", "https://b.example.com/cb"}},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			suite.expectSchemaForAgentProvisioning()
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
				entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

			var received *providers.Agent
			suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					received = args.Get(1).(*providers.Agent)
				}).
				Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeAdministration,
				UserInputs: map[string]string{
					"model": "claude", "name": "support-bot", delegatedKey: dataValueTrue,
					redirectURIsKey: tt.input, authFlowIDKey: "login-flow-1", allowedUserTypesKey: "employee",
				},
				RuntimeData: map[string]string{
					ouIDKey:         testOUID,
					categoryNameKey: string(entitytype.TypeCategoryAgent),
					categoryTypeKey: testAgentType,
				},
				NodeInputs: []providers.Input{},
			}

			_, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			require.NotNil(suite.T(), received)
			require.Len(suite.T(), received.InboundAuthConfig, 1)
			require.NotNil(suite.T(), received.InboundAuthConfig[0].OAuthConfig)
			assert.Equal(suite.T(), tt.expected, received.InboundAuthConfig[0].OAuthConfig.RedirectURIs)
			// The shape is the provider's to derive, so nothing else is set here.
			assert.Empty(suite.T(), received.InboundAuthConfig[0].OAuthConfig.GrantTypes)
		})
	}
}

// A list of separators carries no redirect URI, so with delegation on it is requested again rather
// than reaching the service as an agent with no callback.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_SeparatorsOnlyIsNotARedirectURI() {
	suite.expectSchemaForAgentProvisioning()

	execResp, err := suite.executor.Execute(&providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot", delegatedKey: dataValueTrue,
			redirectURIsKey: " , ", authFlowIDKey: "login-flow-1", allowedUserTypesKey: "employee",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	})

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)
	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, input := range execResp.Inputs {
		identifiers = append(identifiers, input.Identifier)
	}
	assert.Equal(suite.T(), []string{redirectURIsKey}, identifiers)
	suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
		mock.Anything, mock.Anything, mock.Anything)
}

// A value that is not a boolean is refused rather than read as false. Silently provisioning an
// agent on its own behalf would give a caller who asked for delegation the opposite of it.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RejectsAnUnreadableDelegatedValue() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot", delegatedKey: "yes",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	require.NotNil(suite.T(), execResp.Error)
	assert.Equal(suite.T(), ErrInvalidFlagValue.Code, execResp.Error.Code)
	assert.Equal(suite.T(), delegatedKey, execResp.Error.Error.Params["attribute"],
		"the error names the input that could not be read")
	suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
		mock.Anything, mock.Anything, mock.Anything)
}

// A delegated agent needs somewhere to send the user back to, a login flow to sign them in through,
// and a user type that may do so, so all three stop being optional the moment the flow reports
// delegation. They are asked for rather than defaulted, each as the input type that lets the client
// offer a real choice, and the agent is not created until they arrive.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DelegatedRequestsTheOnBehalfOfInputs() {
	suite.expectSchemaForAgentProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"model": "claude", "name": "support-bot", delegatedKey: dataValueTrue},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)

	expected := map[string]string{
		redirectURIsKey:     providers.InputTypeText,
		authFlowIDKey:       providers.InputTypeAuthFlowSelect,
		allowedUserTypesKey: providers.InputTypeUserTypeSelect,
	}
	requested := make(map[string]providers.Input, len(execResp.Inputs))
	for _, input := range execResp.Inputs {
		requested[input.Identifier] = input
	}
	for key, inputType := range expected {
		input, ok := requested[key]
		require.True(suite.T(), ok, "%s is asked for", key)
		assert.Equal(suite.T(), inputType, input.Type)
		assert.True(suite.T(), input.Required)
	}

	// Forwarded so the prompt node renders it alongside whatever else is outstanding.
	forwarded, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	require.True(suite.T(), ok)
	forwardedIdentifiers := make([]string, 0, len(forwarded))
	for _, input := range forwarded {
		forwardedIdentifiers = append(forwardedIdentifiers, input.Identifier)
	}
	for key := range expected {
		assert.Contains(suite.T(), forwardedIdentifiers, key)
	}
}

// What the flow already holds is not asked for again.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DelegatedAsksOnlyForWhatIsMissing() {
	suite.expectSchemaForAgentProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot", delegatedKey: dataValueTrue,
			redirectURIsKey: "https://example.com/cb", authFlowIDKey: "login-flow-1",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)
	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, input := range execResp.Inputs {
		identifiers = append(identifiers, input.Identifier)
	}
	assert.Equal(suite.T(), []string{allowedUserTypesKey}, identifiers)
}

// Without delegation the redirect URI stays optional, so its absence must not hold up the create.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RedirectURIOptionalWhenNotDelegated() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.MatchedBy(isNotDelegated)).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"model": "claude", "name": "support-bot", delegatedKey: dataValueFalse},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	suite.mockAgentMgtProvider.AssertExpectations(suite.T())
}

// An agent that acts on its own behalf neither asks for the on-behalf-of inputs nor carries any that
// the flow collected before the choice changed.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_NotDelegatedIgnoresOnBehalfOfInputs() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.MatchedBy(isNotDelegated)).
		Run(func(args mock.Arguments) { received = args.Get(1).(*providers.Agent) }).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot", delegatedKey: dataValueFalse,
			redirectURIsKey: "https://a.example.com/cb", authFlowIDKey: "login-flow-1", allowedUserTypesKey: "employee",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), received)
	assert.Empty(suite.T(), received.AuthFlowID)
	assert.Empty(suite.T(), received.AllowedUserTypes)
	require.Len(suite.T(), received.InboundAuthConfig, 1, "an OAuth client is always requested")
	require.NotNil(suite.T(), received.InboundAuthConfig[0].OAuthConfig)
	assert.Empty(suite.T(), received.InboundAuthConfig[0].OAuthConfig.RedirectURIs,
		"the callback belongs to a delegated agent only")
	assert.Empty(suite.T(), received.InboundAuthConfig[0].OAuthConfig.GrantTypes,
		"the grant types are the agent service's to choose")
}

// The mode comes from the first value that is not empty: what an executor resolved, what the
// caller submitted, the node's delegated property, then false. An explicit false therefore beats
// a property that says true.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DelegationPrecedence() {
	tests := []struct {
		name     string
		runtime  string
		input    string
		property interface{}
		expected bool
	}{
		{name: "NothingSetIsNotDelegated", expected: false},
		{name: "PropertyTrueDelegates", property: true, expected: true},
		{name: "PropertyFalseDoesNot", property: false, expected: false},
		{name: "InputFalseBeatsPropertyTrue", input: dataValueFalse, property: true, expected: false},
		{name: "InputTrueBeatsPropertyFalse", input: dataValueTrue, property: false, expected: true},
		{name: "EmptyInputFallsThroughToProperty", input: "", property: true, expected: true},
		{name: "RuntimeBeatsInput", runtime: dataValueFalse, input: dataValueTrue, expected: false},
		{name: "RuntimeBeatsProperty", runtime: dataValueTrue, property: false, expected: true},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			suite.expectSchemaForAgentProvisioning()
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
				entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

			var receivedDelegated bool
			suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) { receivedDelegated = args.Get(1).(*providers.Agent).Delegated }).
				Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

			properties := map[string]interface{}{}
			if tt.property != nil {
				properties[propertyKeyDelegated] = tt.property
			}
			// The on-behalf-of inputs are always supplied so the table stays about the mode.
			userInputs := map[string]string{
				"model": "claude", "name": "support-bot", redirectURIsKey: "https://example.com/cb",
				authFlowIDKey: "login-flow-1", allowedUserTypesKey: "employee",
			}
			if tt.input != "" {
				userInputs[delegatedKey] = tt.input
			}
			runtime := map[string]string{
				ouIDKey:         testOUID,
				categoryNameKey: string(entitytype.TypeCategoryAgent),
				categoryTypeKey: testAgentType,
			}
			if tt.runtime != "" {
				runtime[delegatedKey] = tt.runtime
			}

			_, err := suite.executor.Execute(&providers.NodeContext{
				ExecutionID:    "flow-123",
				FlowType:       providers.FlowTypeAdministration,
				NodeProperties: properties,
				UserInputs:     userInputs,
				RuntimeData:    runtime,
			})

			assert.NoError(suite.T(), err)
			suite.mockAgentMgtProvider.AssertNumberOfCalls(suite.T(), "CreateAgent", 1)
			assert.Equal(suite.T(), tt.expected, receivedDelegated)
		})
	}
}

// Delegation from the node property alone asks for the on-behalf-of inputs just as a submitted
// value does, since the flow never gets the chance to ask for the choice.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_PropertyDelegationRequestsTheInputs() {
	suite.expectSchemaForAgentProvisioning()

	execResp, err := suite.executor.Execute(&providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		NodeProperties: map[string]interface{}{
			propertyKeyDelegated: true,
		},
		UserInputs: map[string]string{"model": "claude", "name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	})

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)
	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, input := range execResp.Inputs {
		identifiers = append(identifiers, input.Identifier)
	}
	assert.ElementsMatch(suite.T(), []string{redirectURIsKey, authFlowIDKey, allowedUserTypesKey}, identifiers)
}

// A property that is not a boolean is refused rather than read as a mode.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RejectsANonBooleanDelegatedProperty() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	execResp, err := suite.executor.Execute(&providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		NodeProperties: map[string]interface{}{
			propertyKeyDelegated: "yes",
		},
		UserInputs: map[string]string{"model": "claude", "name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	})

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	require.NotNil(suite.T(), execResp.Error)
	assert.Equal(suite.T(), ErrInvalidFlagValue.Code, execResp.Error.Code)
	assert.Equal(suite.T(), propertyKeyDelegated, execResp.Error.Error.Params["attribute"])
	suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
		mock.Anything, mock.Anything, mock.Anything)
}

// Record fields are what provisioning reads off the entity rather than out of its schema, so a
// flow that collected only one of them still has something to provision.
func (suite *ProvisioningExecutorTestSuite) TestHasRecordValues() {
	for _, key := range []string{
		ownerIDKey, delegatedKey, redirectURIsKey, authFlowIDKey, allowedUserTypesKey, publicKeyKey, jwksURIKey,
	} {
		suite.Run(key, func() {
			ctx := &providers.NodeContext{UserInputs: map[string]string{key: "value"}}

			assert.True(suite.T(), hasRecordValues(ctx, entitytype.TypeCategoryAgent))
			// A user carries every value in its schema, so it has no record fields of its own.
			assert.False(suite.T(), hasRecordValues(ctx, entitytype.TypeCategoryUser))
		})
	}

	empty := &providers.NodeContext{UserInputs: map[string]string{}}
	assert.False(suite.T(), hasRecordValues(empty, entitytype.TypeCategoryAgent))
}

// Delegated is read from a fixed collected input rather than the entity type schema, and reaches
// the executor as a string. It is parsed the way a boolean schema attribute is, so the casings and
// the 1/0 forms a hand-authored flow may carry are accepted alongside the "true" a checkbox
// submits. Anything unparseable leaves the agent acting on its own behalf, and the input never
// reaches the schema attributes payload.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DelegatedInput() {
	tests := []struct {
		name      string
		delegated string
		expected  bool
	}{
		{name: "AbsentIsNotDelegated", delegated: "", expected: false},
		{name: "TrueIsDelegated", delegated: dataValueTrue, expected: true},
		{name: "FalseIsNotDelegated", delegated: dataValueFalse, expected: false},
		{name: "MixedCaseTrueIsDelegated", delegated: "True", expected: true},
		{name: "UpperCaseTrueIsDelegated", delegated: "TRUE", expected: true},
		{name: "OneIsDelegated", delegated: "1", expected: true},
		{name: "ZeroIsNotDelegated", delegated: "0", expected: false},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			suite.expectSchemaForAgentProvisioning()
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
				entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

			var received *providers.Agent
			var receivedDelegated bool
			suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					received = args.Get(1).(*providers.Agent)
					receivedDelegated = args.Get(1).(*providers.Agent).Delegated
				}).
				Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

			// Delegation requires a redirect URI, a login flow and a user type, so they are always
			// supplied here and the table stays about how the flag itself is parsed.
			userInputs := map[string]string{
				"model": "claude", "name": "support-bot", redirectURIsKey: "https://example.com/cb",
				authFlowIDKey: "login-flow-1", allowedUserTypesKey: "employee",
			}
			if tt.delegated != "" {
				userInputs[delegatedKey] = tt.delegated
			}
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeAdministration,
				UserInputs:  userInputs,
				RuntimeData: map[string]string{
					ouIDKey:         testOUID,
					categoryNameKey: string(entitytype.TypeCategoryAgent),
					categoryTypeKey: testAgentType,
				},
				NodeInputs: []providers.Input{{Identifier: "model", Type: "string", Required: true}},
			}

			_, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			require.NotNil(suite.T(), received)
			assert.Equal(suite.T(), tt.expected, receivedDelegated)
			// The flag steers the agent's auth shape; it is not one of its attributes.
			assert.JSONEq(suite.T(), `{"model":"claude","name":"support-bot"}`, string(received.Attributes))
			if tt.expected {
				assert.Equal(suite.T(), "login-flow-1", received.AuthFlowID)
				assert.Equal(suite.T(), []string{"employee"}, received.AllowedUserTypes)
			} else {
				assert.Empty(suite.T(), received.AuthFlowID)
				assert.Empty(suite.T(), received.AllowedUserTypes)
			}
		})
	}
}

// An agent service failure reaches the flow unchanged, so the caller can tell a name or owner
// violation it can correct from a configuration problem it cannot.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_SurfacesServiceError() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	svcErr := &tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AGT-1003",
		Error: tidcommon.I18nMessage{
			Key: "agent.name_required", DefaultValue: "Agent name is required",
		},
	}
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Return(nil, svcErr).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"model": "claude", "name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{{Identifier: "model", Type: "string", Required: true}},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	require.NotNil(suite.T(), resp.Error)
	assert.Equal(suite.T(), "AGT-1003", resp.Error.Code)
	assert.Equal(suite.T(), "Agent name is required", resp.Error.Error.DefaultValue)
}

// A category with no creator cannot be reached through a node today, but the create step still
// refuses it rather than reporting a missing identifier.
func (suite *ProvisioningExecutorTestSuite) TestCreateEntity_UnsupportedCategory_Fails() {
	execResp := &providers.ExecutorResponse{AdditionalData: map[string]string{}}

	entityID, svcErr := suite.executor.createEntity(&providers.NodeContext{ExecutionID: "flow-123"},
		entitytype.TypeCategory("machine"), map[string]interface{}{}, execResp, suite.executor.logger)

	assert.Empty(suite.T(), entityID)
	require.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrProvisioningFailed.Code, svcErr.Code)
	assert.Equal(suite.T(), "Failed to provision the machine", svcErr.Error.String())
}

// The already-exists errors name the category being provisioned rather than hard-coding "user".
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentAlreadyExists_ErrorNamesTheCategory() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: "username", Required: false}}, nil).Maybe()
	existingID := "agent-existing"
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&existingID, nil)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"username": "newagent", "name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
		NodeInputs: []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	require.NotNil(suite.T(), resp.Error)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	assert.Equal(suite.T(), "The agent already exists", resp.Error.Error.String())
	assert.Equal(suite.T(), "The provided attributes already belong to an existing agent",
		resp.Error.ErrorDescription.String())
}

// With no target in runtime data, the application's allowed user types are the candidate source.
// Exactly one self-registrable type resolves; none or several leave the target unresolved, which is
// not an error.
func (suite *ProvisioningExecutorTestSuite) TestGetDefaultEntityRef_UserCategory() {
	tests := []struct {
		name        string
		allowed     []string
		entityTypes map[string]*entitytype.EntityType
		expected    *entityRef
	}{
		{
			name:     "NoAllowedUserTypes",
			allowed:  nil,
			expected: nil,
		},
		{
			name:    "SingleSelfRegistrableTypeResolves",
			allowed: []string{testUserType},
			entityTypes: map[string]*entitytype.EntityType{
				testUserType: {Handle: testUserType, OUID: testOUID, AllowSelfRegistration: true},
			},
			expected: &entityRef{entityType: testUserType, ouID: testOUID},
		},
		{
			name:    "NoSelfRegistrableType",
			allowed: []string{testUserType},
			entityTypes: map[string]*entitytype.EntityType{
				testUserType: {Handle: testUserType, OUID: testOUID, AllowSelfRegistration: false},
			},
			expected: nil,
		},
		{
			name:    "AmbiguousSelfRegistrableTypes",
			allowed: []string{testUserType, "EXTERNAL"},
			entityTypes: map[string]*entitytype.EntityType{
				testUserType: {Handle: testUserType, OUID: testOUID, AllowSelfRegistration: true},
				"EXTERNAL":   {Handle: "EXTERNAL", OUID: testOUID, AllowSelfRegistration: true},
			},
			expected: nil,
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			for name, et := range tt.entityTypes {
				suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything,
					entitytype.TypeCategoryUser, name).
					Return(et, (*tidcommon.ServiceError)(nil)).Maybe()
			}
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				Application: providers.Application{
					InboundAuthProfile: providers.InboundAuthProfile{AllowedUserTypes: tt.allowed},
				},
			}

			ref, err := suite.executor.getDefaultEntityRef(ctx, entitytype.TypeCategoryUser)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tt.expected, ref)
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestGetDefaultEntityRef_EntityTypeLookupFails() {
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything,
		entitytype.TypeCategoryUser, testUserType).
		Return(nil, &tidcommon.ServiceError{Code: "internal_error",
			Error: tidcommon.I18nMessage{DefaultValue: "boom"}}).Once()
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{AllowedUserTypes: []string{testUserType}},
		},
	}

	ref, err := suite.executor.getDefaultEntityRef(ctx, entitytype.TypeCategoryUser)

	assert.Nil(suite.T(), ref)
	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to retrieve entity type")
}

// A resolver populates the type, and no category has a fixed fallback here.
func (suite *ProvisioningExecutorTestSuite) TestGetEntityType_ComesFromRuntimeData() {
	ctx := &providers.NodeContext{ExecutionID: "flow-123", RuntimeData: map[string]string{}}

	assert.Empty(suite.T(), suite.executor.getEntityType(ctx),
		"an unset type is resolved from the application, not assumed here")

	ctx.RuntimeData[categoryTypeKey] = "from-runtime"
	assert.Equal(suite.T(), "from-runtime", suite.executor.getEntityType(ctx),
		"runtime data still wins when a node resolved a type")
}

// The steps around the create address the provisioned entity as a principal of its own category.
func (suite *ProvisioningExecutorTestSuite) TestCategoryPrincipalTypes() {
	userTraits := traitsFor(entitytype.TypeCategoryUser)
	agentTraits := traitsFor(entitytype.TypeCategoryAgent)

	assert.Equal(suite.T(), group.MemberTypeUser, userTraits.groupMemberType)
	assert.Equal(suite.T(), group.MemberTypeAgent, agentTraits.groupMemberType)
	assert.Equal(suite.T(), role.AssigneeTypeUser, userTraits.roleAssigneeType)
	assert.Equal(suite.T(), role.AssigneeTypeAgent, agentTraits.roleAssigneeType)
	assert.Equal(suite.T(), user.ErrorAttributeConflict.Code, userTraits.attributeConflictCode)
	assert.Equal(suite.T(), agentAttributeConflictCode, agentTraits.attributeConflictCode)
	assert.Equal(suite.T(), propertyKeyAllowedUserTypes, userTraits.allowedTypesProperty)
	assert.Equal(suite.T(), common.NodePropertyAllowedAgentTypes, agentTraits.allowedTypesProperty)
	// An unrecognized category behaves as the user category did before any other was supported.
	// Compared field by field: the traits carry funcs, and funcs are never equal to one another.
	unknown := traitsFor(entitytype.TypeCategory("unknown"))
	assert.Equal(suite.T(), userTraits.groupMemberType, unknown.groupMemberType)
	assert.Equal(suite.T(), userTraits.roleAssigneeType, unknown.roleAssigneeType)
	assert.Equal(suite.T(), userTraits.attributeConflictCode, unknown.attributeConflictCode)
	assert.Equal(suite.T(), userTraits.allowedTypesProperty, unknown.allowedTypesProperty)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_AllAttributesInRuntimeData() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			attributeEmail:  "user@example.com",
			"username":      "testuser",
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: attributeEmail, Type: "string", Required: true},
			{Identifier: "username", Type: "string", Required: true},
		},
	}

	execResp := &providers.ExecutorResponse{
		AdditionalData: make(map[string]string),
		RuntimeData:    make(map[string]string),
	}

	inputRequired := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), inputRequired)
	assert.Equal(suite.T(), 0, len(execResp.Inputs))
}

// Test group assignment failure - provisioning should fail, but role assignment should still be attempted
func (suite *ProvisioningExecutorTestSuite) TestExecute_Failure_GroupAssignmentFails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "newuser",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "test-group-id",
			"assignRole":  "test-role-id",
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"test-group-id"}).
		Return(&tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{Key: "error.test.group_not_found", DefaultValue: "Group not found"},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrProvisioningAssignmentFailed.Error.DefaultValue, resp.Error.Error.DefaultValue)

	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleService.AssertExpectations(suite.T())
}

// Test role assignment failure - provisioning should fail, but group assignment succeeds
func (suite *ProvisioningExecutorTestSuite) TestExecute_Failure_RoleAssignmentFails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "newuser",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "test-group-id",
			"assignRole":  "test-role-id",
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"test-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}}, []string{"test-role-id"}).
		Return(&tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{Key: "error.test.role_not_found", DefaultValue: "Role not found"},
		})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrProvisioningAssignmentFailed.Error.DefaultValue, resp.Error.Error.DefaultValue)

	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
	suite.mockRoleService.AssertExpectations(suite.T())
}

// Test group with existing members - user should be appended
func (suite *ProvisioningExecutorTestSuite) TestExecute_GroupWithExistingMembers() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username": "newuser",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "test-group-id",
			"assignRole":  "test-role-id",
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"test-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}}, []string{"test-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockGroupService.AssertExpectations(suite.T())
}

<<<<<<< HEAD
=======
// Mapped groups and roles are stored on the new account by default. The fixed assignGroup/assignRole
// lists are added strictly, and the mapped ones go through replace with the fixed lists kept.
func (suite *ProvisioningExecutorTestSuite) TestExecute_StoresMappedGroupsAndRoles() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	runtimeData := map[string]string{
		ouIDKey:     testOUID,
		userTypeKey: testUserType,
	}
	for k, v := range seedMappedAuthorizationTargets(suite.T(), []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetRole, ID: "mapped-role-id"},
		{Type: providers.AuthorizationTargetGroup, ID: "mapped-group-id"},
		// A permission target has no seeding equivalent and must be ignored.
		{Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: "read"},
	}) {
		runtimeData[k] = v
	}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: runtimeData,
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "static-group-id",
			"assignRole":  "static-role-id",
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	createdUser := &providers.Entity{
		ID: testNewUserID, OUID: testOUID, Type: testUserType, Attributes: attrsJSON,
	}
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}},
		[]string{"static-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockGroupService.On("AddEntityToGroups", mock.Anything, testNewUserID, providers.EntityCategoryUser,
		[]string{"mapped-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}},
		[]string{"static-role-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddEntityToRoles", mock.Anything, testNewUserID, providers.EntityCategoryUser,
		[]string{"mapped-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
}

// newMappedOnlyProvisioningContext returns a registration context whose only group and role
// assignments come from the authorization mapping.
func (suite *ProvisioningExecutorTestSuite) newMappedOnlyProvisioningContext() *providers.NodeContext {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	runtimeData := map[string]string{
		ouIDKey:     testOUID,
		userTypeKey: testUserType,
	}
	for k, v := range seedMappedAuthorizationTargets(suite.T(), []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetRole, ID: "deleted-role-id"},
		{Type: providers.AuthorizationTargetGroup, ID: "deleted-group-id"},
	}) {
		runtimeData[k] = v
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(&providers.Entity{
		ID: testNewUserID, OUID: testOUID, Type: testUserType, Attributes: attrsJSON,
	}, nil)

	return &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: runtimeData,
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
	}
}

// A mapping that targets a group or role deleted after it was saved doesn't fail provisioning: mapped
// targets skip the strict add, which rejects missing IDs, and go only through the entity add, which
// skips them.
func (suite *ProvisioningExecutorTestSuite) TestExecute_MappedTargetsSkipStrictAdd() {
	ctx := suite.newMappedOnlyProvisioningContext()
	suite.mockGroupService.On("AddEntityToGroups", mock.Anything, testNewUserID, providers.EntityCategoryUser,
		[]string{"deleted-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddEntityToRoles", mock.Anything, testNewUserID, providers.EntityCategoryUser,
		[]string{"deleted-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockGroupService.AssertNotCalled(suite.T(), "AddMembersToGroups", mock.Anything, mock.Anything, mock.Anything)
	suite.mockRoleAssignmentService.AssertNotCalled(suite.T(), "AddAssigneesToRoles",
		mock.Anything, mock.Anything, mock.Anything)
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
}

// A server failure writing mapped groups, other than a missing group, is returned as an error.
func (suite *ProvisioningExecutorTestSuite) TestExecute_MappedGroupWriteFails() {
	ctx := suite.newMappedOnlyProvisioningContext()
	suite.mockGroupService.On("AddEntityToGroups", mock.Anything, testNewUserID, providers.EntityCategoryUser,
		[]string{"deleted-group-id"}).
		Return(&tidcommon.InternalServerError)

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
	suite.mockRoleAssignmentService.AssertNotCalled(suite.T(), "AddEntityToRoles",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// With session only groups and roles, mapped targets carried in runtime data aren't stored: only the
// fixed assignGroup/assignRole lists are applied.
func (suite *ProvisioningExecutorTestSuite) TestExecute_SessionOnlyGroupsAndRoles_MappedTargetsNotStored() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	runtimeData := map[string]string{
		ouIDKey:                                 testOUID,
		userTypeKey:                             testUserType,
		common.RuntimeKeyGroupsAndRolesSyncMode: string(providers.SyncModeSessionOnly),
	}
	for k, v := range seedMappedAuthorizationTargets(suite.T(), []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetRole, ID: "mapped-role-id"},
		{Type: providers.AuthorizationTargetGroup, ID: "mapped-group-id"},
	}) {
		runtimeData[k] = v
	}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: runtimeData,
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "static-group-id",
			"assignRole":  "static-role-id",
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	createdUser := &providers.Entity{
		ID: testNewUserID, OUID: testOUID, Type: testUserType, Attributes: attrsJSON,
	}
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"static-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}}, []string{"static-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
}

>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
// Test authentication flow with auto-provisioning still assigns groups/roles
func (suite *ProvisioningExecutorTestSuite) TestExecute_AuthFlow_AutoProvisioning_AssignsGroupsAndRoles() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "provisioneduser"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"username": "provisioneduser",
		},
		RuntimeData: map[string]string{
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "test-group-id",
			"assignRole":  "test-role-id",
			propertyKeyDynamicInputsIncludeOptionalCredentials: false,
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         "user-provisioned",
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: "user-provisioned", Type: group.MemberTypeUser}}, []string{"test-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: "user-provisioned", Type: role.AssigneeTypeUser}}, []string{"test-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyUserAutoProvisioned])

	// Verify assignments were made
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleService.AssertExpectations(suite.T())
}

// Test successful provisioning with both group and role assignment (detailed verification)
func (suite *ProvisioningExecutorTestSuite) TestExecute_Success_WithGroupAndRoleAssignment() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser", attributeEmail: "new@example.com"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"username":     "newuser",
			attributeEmail: "new@example.com",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "test-group-id",
			"assignRole":  "test-role-id",
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		"username":     "newuser",
		attributeEmail: "new@example.com",
	}).Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}

<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == testOUID && u.Type == testUserType
		})).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
		return u.OUID == testOUID && u.Type == testUserType
	}), mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"test-group-id"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}}, []string{"test-role-id"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)

	// Verify all mocks were called
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleService.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Success_WithMultipleGroupsAndRoles() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser"}
	attrsJSON, _ := json.Marshal(attrs)

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
		},
		NodeProperties: map[string]interface{}{
			"assignGroup": "group-1, group-2",
			"assignRole":  "role-1, role-2",
		},
	}

<<<<<<< HEAD
	suite.expectNoExistingUserFor(attrs)
=======
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	createdUser := &providers.User{
		ID:         testNewUserID,
		OUID:       testOUID,
		Type:       testUserType,
		Attributes: attrsJSON,
	}
<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	suite.mockGroupService.On("AddMembersToGroups",
		mock.Anything, []group.Member{{ID: testNewUserID, Type: group.MemberTypeUser}}, []string{"group-1", "group-2"}).
		Return((*tidcommon.ServiceError)(nil))
	suite.mockRoleAssignmentService.On("AddAssigneesToRoles", mock.Anything,
		[]role.RoleAssignment{{ID: testNewUserID, Type: role.AssigneeTypeUser}}, []string{"role-1", "role-2"}).
		Return((*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)

	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockGroupService.AssertExpectations(suite.T())
	suite.mockRoleAssignmentService.AssertExpectations(suite.T())
}

// Cross-OU provisioning tests

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_Success() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}
	attrsJSON, _ := json.Marshal(attrs)

	existingUserID := testExistingUserID
	existingUser := &providers.Entity{
		ID:   existingUserID,
		OUID: "ou-source",
	}

	createdUser := &providers.User{
		ID:         testNewUserID,
		Type:       testUserType,
		OUID:       testOUID,
		Attributes: attrsJSON,
	}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, existingUserID).Return(existingUser, nil)
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == testOUID
		})).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, existingUserID).Return(existingUser, nil)
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
		return u.OUID == testOUID
	}), mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_NotEnabled_Fails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), "The user already exists", resp.Error.Error.String())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_SameOU_Fails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID
	existingUser := &providers.Entity{
		ID:   existingUserID,
		OUID: testOUID, // same as target
	}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, existingUserID).Return(existingUser, nil)
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, existingUserID).Return(existingUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), "The user already exists in the target organization", resp.Error.Error.String())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_NoTargetOU_Fails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			// no ouIDKey — target OU not set
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrCrossOUProvisioningTargetMissing.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_RetryableProvisioningErrors() {
	tests := []struct {
		name           string
		existingUserID string
		expectedReason string
		message        string
	}{
		{
			name:           "User already exists",
			existingUserID: "user-existing",
			expectedReason: "The user already exists",
			message:        "Should return inputs for retry when user already exists in registration flow",
		},
	}

	for _, tt := range tests {
		suite.T().Run(tt.name, func(t *testing.T) {
			suite.SetupTest()
			suite.expectSchemaForProvisioning()

			nodeInputs := []providers.Input{
				{Identifier: "username", Type: "string", Required: true},
			}
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    providers.FlowTypeRegistration,
				UserInputs:  map[string]string{"username": "existinguser"},
				NodeInputs:  nodeInputs,
				RuntimeData: map[string]string{categoryTypeKey: testUserType},
			}

			// Override GetRequiredInputs to return node inputs for this test
			provMock := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
			for _, call := range provMock.ExpectedCalls {
				if call.Method == methodGetRequiredInputs {
					call.Unset()
				}
			}
			provMock.On(methodGetRequiredInputs, mock.Anything).Return(nodeInputs).Maybe()

			existingID := tt.existingUserID
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
				"username": "existinguser",
			}).Return(&existingID, nil)

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(t, err)
			assert.NotNil(t, resp)
			assert.Equal(t, providers.ExecUserInputRequired, resp.Status)
			assert.Equal(t, tt.expectedReason, resp.Error.Error.String(), tt.message)
			assert.NotEmpty(t, resp.Inputs, "Inputs should be re-populated for retry")
			suite.mockEntityProvider.AssertExpectations(t)
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_NotEnabled_AuthnFlow_ReturnsFailure() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
		},
		NodeProperties: map[string]interface{}{},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status,
		"Authentication flow should skip provisioning and return ExecComplete when user already exists")
	assert.Nil(suite.T(), resp.Error, "No error should be set when skipping provisioning in authentication flow")
	assert.Empty(suite.T(), resp.Inputs, "Inputs should not be populated for authentication flows")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_NotEnabled_RegistrationFlow_PopulatesInputs() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID

	nodeInputs := []providers.Input{
		{Identifier: "sub", Type: "string", Required: true},
	}
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		NodeInputs: nodeInputs,
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{},
	}

	// Override GetRequiredInputs to return node inputs
	provMock := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	for _, call := range provMock.ExpectedCalls {
		if call.Method == methodGetRequiredInputs {
			call.Unset()
		}
	}
	provMock.On(methodGetRequiredInputs, mock.Anything).Return(nodeInputs).Maybe()

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), "The user already exists", resp.Error.Error.String())
	assert.NotEmpty(suite.T(), resp.Inputs, "Inputs should be populated so the user can correct their input")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_SameOU_AuthnFlow_ReturnsFailure() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID
	existingUser := &providers.Entity{
		ID:   existingUserID,
		OUID: testOUID, // same as target
	}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
			common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, existingUserID).Return(existingUser, nil)
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, existingUserID).Return(existingUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status,
		"Authentication flow should skip provisioning and return ExecComplete when user exists in target OU")
	assert.Nil(suite.T(), resp.Error, "No error should be set when skipping provisioning in authentication flow")
	assert.Empty(suite.T(), resp.Inputs, "Inputs should not be populated for authentication flows")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_SameOU_RegistrationFlow_PopulatesInputs() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID
	existingUser := &providers.Entity{
		ID:   existingUserID,
		OUID: testOUID, // same as target
	}

	nodeInputs := []providers.Input{
		{Identifier: "sub", Type: "string", Required: true},
	}
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		NodeInputs: nodeInputs,
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	// Override GetRequiredInputs to return node inputs
	provMock := suite.executor.Executor.(*coremock.ExecutorInterfaceMock)
	for _, call := range provMock.ExpectedCalls {
		if call.Method == methodGetRequiredInputs {
			call.Unset()
		}
	}
	provMock.On(methodGetRequiredInputs, mock.Anything).Return(nodeInputs).Maybe()

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, existingUserID).Return(existingUser, nil)
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, existingUserID).Return(existingUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), "The user already exists in the target organization", resp.Error.Error.String())
	assert.NotEmpty(suite.T(), resp.Inputs, "Inputs should be populated so the user can correct their input")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_GetUserError() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	existingUserID := testExistingUserID

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs: map[string]string{
			"sub": "user-sub-123",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(&existingUserID, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, existingUserID).Return(nil,
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, existingUserID).Return(nil,
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "db error", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaAttrSatisfiedByUserInputs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: attributeEmail, DisplayName: "Email"}}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result)
	assert.Empty(suite.T(), execResp.Inputs)
	assert.Nil(suite.T(), execResp.ForwardedData)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaAttrSatisfiedByRuntimeData() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: attributeEmail, DisplayName: ""}}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType, attributeEmail: "user@example.com"},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result)
	assert.Empty(suite.T(), execResp.Inputs)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaAttrSatisfiedByAuthnAttrs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email"},
			{Attribute: "firstName", DisplayName: "First Name"},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result)
	assert.Empty(suite.T(), execResp.Inputs)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaAttrMissing_AppendedToInputsAndForwardedData() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email Address", Required: true},
			{Attribute: "firstName", DisplayName: "", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Len(suite.T(), execResp.Inputs, 2)

	inputMap := make(map[string]providers.Input, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		inputMap[inp.Identifier] = inp
	}

	emailInput, ok := inputMap[attributeEmail]
	assert.True(suite.T(), ok)
	assert.True(suite.T(), emailInput.Required, "required schema attr must have Required=true in the built input")
	assert.Equal(suite.T(), "Email Address", emailInput.DisplayName)

	firstNameInput, ok := inputMap["firstName"]
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), "", firstNameInput.DisplayName)

	assert.NotNil(suite.T(), execResp.ForwardedData)
	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), fwdInputs, 2)
}

// TestHasRequiredInputs_IncludeOptionalTrue_OptionalRenderedAsNotRequired verifies that when
// includeOptional=true, optional schema attrs are forwarded with Required=false.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalTrue_OptionalRenderedAsNotRequired() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	inputMap := make(map[string]providers.Input, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		inputMap[inp.Identifier] = inp
	}
	assert.True(suite.T(), inputMap[attributeEmail].Required, "required attr must be marked required")
	assert.False(suite.T(), inputMap["nickname"].Required,
		"optional attr must be marked not-required so the UI does not force the user to fill it")
}

// TestHasRequiredInputs_IncludeOptionalTrue_SkipsOptionalAlreadyPresented verifies that when
// includeOptional=true an optional attr recorded as already presented in RuntimeData
// is not re-prompted, even if the user left it empty.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalTrue_SkipsOptionalAlreadyPresented() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			// nickname was presented in the previous iteration and the user left it blank.
			common.RuntimeKeyPresentedOptionalInputs: "nickname",
		},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result,
		"must not block when all required attrs are satisfied and optional was already presented")
	assert.Empty(suite.T(), execResp.Inputs,
		"nickname must not be re-prompted once it appears in the presented list")
}

// TestHasRequiredInputs_IncludeOptionalTrue_DoesNotStorePresentedOptionals verifies that
// presented-input tracking is now owned by the flow engine, not provisioning.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalTrue_DoesNotStorePresentedOptionals() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	_, ok := execResp.RuntimeData[common.RuntimeKeyPresentedOptionalInputs]
	assert.False(suite.T(), ok, "provisioning should not write presented-input tracking directly")
}

// TestHasRequiredInputs_IncludeOptionalTrue_RequiredBeforeOptional verifies that required missing
// attrs always appear before optional ones in the prompted list.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalTrue_RequiredBeforeOptional() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "phone", DisplayName: "Phone", Required: false},
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	require := true
	for _, inp := range execResp.Inputs {
		if inp.Required {
			assert.True(suite.T(), require,
				"required attr %q must come before optional attrs", inp.Identifier)
		} else {
			require = false
		}
	}
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaAttrCoveredByNodeInput_NotDuplicated() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: attributeEmail, DisplayName: "Email"}}, nil).Once()

	// email is already a node-defined input — schema must not create a second copy
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{{Identifier: attributeEmail, Type: "string", Required: true}},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result, "node input still missing so overall result is false")
	emailCount := 0
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributeEmail {
			emailCount++
		}
	}
	assert.Equal(suite.T(), 1, emailCount, "email must appear exactly once, not duplicated by schema")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IgnoresAbsentNodeInputWhenSchemaAttrsSatisfied() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: attributeEmail, DisplayName: ""}}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{{Identifier: "username", Required: true}},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result, "schema-absent node input must be ignored; all schema attrs are satisfied")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaServiceError_ReturnsFailure() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Code: "internal_error"}).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result, "schema service error must fail the executor")
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	assert.Empty(suite.T(), execResp.Inputs)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_RequiredCredential_PromptedAsPassword() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Len(suite.T(), execResp.Inputs, 1)
	assert.Equal(suite.T(), attributePassword, execResp.Inputs[0].Identifier)
	assert.Equal(suite.T(), providers.InputTypePassword, execResp.Inputs[0].Type)
	assert.True(suite.T(), execResp.Inputs[0].Required)

	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), fwdInputs, 1)
	assert.Equal(suite.T(), providers.InputTypePassword, fwdInputs[0].Type)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_ConsumesSubmittedAttributes() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{attributePassword: "secret"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Equal(suite.T(), []string{attributePassword}, ctx.GetConsumedInputs())
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_RequiredCredentialSatisfied_ReturnsTrue() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{attributePassword: "secret"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result)
	assert.Empty(suite.T(), execResp.Inputs)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_RequiredCredentialInAuthnAttrs_StillPrompted() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Len(suite.T(), execResp.Inputs, 1)
	assert.Equal(suite.T(), attributePassword, execResp.Inputs[0].Identifier)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_AllCredentials_PromptedByDefault() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		// No includeOptionalCredentials property — defaults to false, only required credentials prompted
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	passwordFound := false
	pinFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributePassword {
			passwordFound = true
			assert.True(suite.T(), inp.Required)
			assert.Equal(suite.T(), providers.InputTypePassword, inp.Type)
		}
		if inp.Identifier == attributePin {
			pinFound = true
			assert.False(suite.T(), inp.Required)
			assert.Equal(suite.T(), providers.InputTypePassword, inp.Type)
		}
	}
	assert.True(suite.T(), passwordFound, "required credential must be prompted by default")
	assert.False(suite.T(), pinFound, "optional credential must NOT be prompted by default")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalCreds_False_OnlyRequired() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptionalCredentials: false,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	// Should still be missing because password and email are required and not satisfied
	assert.False(suite.T(), result)
	passwordFound := false
	pinFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributePassword {
			passwordFound = true
			assert.True(suite.T(), inp.Required)
		}
		if inp.Identifier == attributePin {
			pinFound = true
		}
		if inp.Identifier == attributeEmail {
			assert.True(suite.T(), inp.Required)
		}
	}
	assert.True(suite.T(), passwordFound,
		"required credential must be prompted even when includeOptionalCredentials is false")
	assert.False(suite.T(), pinFound,
		"optional credential must not be prompted when includeOptionalCredentials is false")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptional_IndependentOfCredentials() {
	// includeOptional controls non-credential attrs, includeOptionalCredentials (default false)
	// controls optional credentials independently.
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	nicknameFound := false
	pinFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == "nickname" {
			nicknameFound = true
		}
		if inp.Identifier == attributePin {
			pinFound = true
		}
	}
	assert.True(suite.T(), nicknameFound, "includeOptional must prompt optional non-credential attrs")
	assert.False(suite.T(), pinFound, "optional credentials are NOT prompted by default")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_NodeInputUpgradesOptionalCredentialToRequired() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		// Node marks pin as required even though schema says optional.
		NodeInputs: []providers.Input{{Identifier: attributePin, Type: providers.InputTypePassword, Required: true}},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	pinFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributePin {
			pinFound = true
			assert.True(
				suite.T(), inp.Required,
				"node input upgrading optional credential to required must be honored",
			)
			assert.Equal(suite.T(), providers.InputTypePassword, inp.Type)
		}
	}
	assert.True(suite.T(), pinFound)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_AlreadyPromptedOptionalCredential_Skipped() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			categoryTypeKey:                          testUserType,
			common.RuntimeKeyPresentedOptionalInputs: attributePin,
		},
		NodeInputs: []providers.Input{{Identifier: attributePin, Type: providers.InputTypePassword, Required: false}},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result, "already-prompted optional credential should not block progress")
	for _, inp := range execResp.Inputs {
		assert.NotEqual(
			suite.T(), attributePin, inp.Identifier,
			"already-prompted optional credential must not be re-prompted",
		)
	}
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalCreds_True_AllPrompted() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptionalCredentials: true,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	passwordFound := false
	pinFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributePassword {
			passwordFound = true
			assert.True(suite.T(), inp.Required)
			assert.Equal(suite.T(), providers.InputTypePassword, inp.Type)
		}
		if inp.Identifier == attributePin {
			pinFound = true
			assert.False(suite.T(), inp.Required)
			assert.Equal(suite.T(), providers.InputTypePassword, inp.Type)
		}
	}
	assert.True(suite.T(), passwordFound, "includeOptionalCredentials=true must prompt required credentials")
	assert.True(suite.T(), pinFound, "includeOptionalCredentials=true must prompt optional credentials")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalCredentials_AlreadyPrompted_Skipped() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			categoryTypeKey:                          testUserType,
			common.RuntimeKeyPresentedOptionalInputs: attributePin,
		},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptionalCredentials: true,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result, "already-prompted optional credential should not block")
	for _, inp := range execResp.Inputs {
		assert.NotEqual(suite.T(), attributePin, inp.Identifier,
			"already-prompted optional credential must not be re-prompted")
	}
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalCreds_WithRequired() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptionalCredentials: false,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result, "should still need inputs when password and email are missing")
	emailFound := false
	passwordFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributeEmail {
			emailFound = true
		}
		if inp.Identifier == attributePassword {
			passwordFound = true
		}
	}
	assert.True(suite.T(), emailFound, "non-credential attributes must still be prompted")
	assert.True(suite.T(), passwordFound,
		"required credentials must be prompted even when includeOptionalCredentials=false")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_OptionalCreds_IndependentOfOptional() {
	// includeOptionalCredentials and includeOptional work independently.
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional:            false,
			propertyKeyDynamicInputsIncludeOptionalCredentials: true,
		},
		NodeInputs: []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	pinFound := false
	nicknameFound := false
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributePin {
			pinFound = true
		}
		if inp.Identifier == "nickname" {
			nicknameFound = true
		}
	}
	assert.True(suite.T(), pinFound, "includeOptionalCredentials=true must prompt optional credentials")
	assert.False(suite.T(), nicknameFound, "includeOptional=false must not prompt optional non-credentials")
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_SchemaRequiredCredentialNotLoweredByNodeInput() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		// Node tries to mark schema-required credential as optional — schema wins.
		NodeInputs: []providers.Input{
			{Identifier: attributePassword, Type: providers.InputTypePassword, Required: false},
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	for _, inp := range execResp.Inputs {
		if inp.Identifier == attributePassword {
			assert.True(suite.T(), inp.Required,
				"schema-required credential cannot be lowered to optional by node input")
		}
	}
}

// TestHasRequiredInputs_Ordering verifies the required non-credentials → optional
// non-credentials → required credentials → optional credentials ordering.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_Ordering_NonCredFirst_CredNext() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: attributePin, DisplayName: "PIN", Required: false, Credential: true},
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
		// pin is optional credential listed in node inputs so it will be prompted.
		NodeInputs: []providers.Input{{Identifier: attributePin, Type: providers.InputTypePassword, Required: false}},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	// Expected order: email (req non-cred) → nickname (opt non-cred) → password
	// (req cred) → pin (opt cred)
	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		identifiers = append(identifiers, inp.Identifier)
	}
	assert.Equal(suite.T(), []string{attributeEmail, "nickname", attributePassword, attributePin}, identifiers)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_Ordering_SortedByAttributeWithinGroup() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "phone", DisplayName: "Phone", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
			{Attribute: attributePin, DisplayName: "PIN", Required: true, Credential: true},
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "address", DisplayName: "Address", Required: false},
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
			propertyKeyMaxDynamicInputsPerPrompt:    2,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		identifiers = append(identifiers, inp.Identifier)
	}
	assert.Equal(suite.T(), []string{attributeEmail, "firstName", "phone", "address", "nickname",
		attributePassword, attributePin}, identifiers)

	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), fwdInputs, 2)
	assert.Equal(suite.T(), attributeEmail, fwdInputs[0].Identifier)
	assert.Equal(suite.T(), "firstName", fwdInputs[1].Identifier)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_Ordering_DisplayOrderLeads() {
	zero, one, two := 0, 1, 2
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", DisplayOrder: &two},
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true,
				DisplayOrder: &one},
			{Attribute: "username", DisplayName: "Username", Required: true, DisplayOrder: &zero},
			{Attribute: "address", DisplayName: "Address"},
			{Attribute: "alias", DisplayName: "Alias", DisplayOrder: &two},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		identifiers = append(identifiers, inp.Identifier)
	}
	// Attributes with the same display order follow attribute name.
	assert.Equal(suite.T(), []string{"username", attributePassword, "alias", "nickname", attributeEmail,
		"address"}, identifiers)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_HiddenOnCreate() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true, HiddenOnCreate: true},
			{Attribute: "nickname", DisplayName: "Nickname", HiddenOnCreate: true},
			{Attribute: "address", DisplayName: "Address", HiddenOnCreate: true},
			{Attribute: attributePin, DisplayName: "PIN", Credential: true, HiddenOnCreate: true},
			{Attribute: "firstName", DisplayName: "First Name"},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{{Identifier: "address", Type: providers.InputTypeText}},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional:            true,
			propertyKeyDynamicInputsIncludeOptionalCredentials: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		identifiers = append(identifiers, inp.Identifier)
	}
	// A required attribute and one the node declares are asked for even when hidden.
	assert.Equal(suite.T(), []string{attributeEmail, "address", "firstName"}, identifiers)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_MaxPerPrompt_CapsForwardedPromptBatchOnly() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "phone", DisplayName: "Phone", Required: true},
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
			{Attribute: attributePassword, DisplayName: "Password", Required: true, Credential: true},
			{Attribute: attributePin, DisplayName: "PIN", Required: true, Credential: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyMaxDynamicInputsPerPrompt: 1,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	suite.executor.HasRequiredInputs(ctx, execResp)

	credCount, ncCount := 0, 0
	for _, inp := range execResp.Inputs {
		if inp.Type == providers.InputTypePassword {
			credCount++
		} else {
			ncCount++
		}
	}
	assert.Equal(suite.T(), 2, credCount, "full missing set should retain all credential inputs")
	assert.Equal(suite.T(), 3, ncCount, "full missing set should retain all non-credential inputs")

	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), fwdInputs, 1, "prompt batch should be capped by maxPerPrompt")
	assert.NotEqual(suite.T(), providers.InputTypePassword, fwdInputs[0].Type,
		"first forwarded input should be a non-credential (non-credentials come first)")
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_SchemaFilteredNoNodeInputs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "username", Required: true},
			{Attribute: attributeEmail, Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			"username":    "testuser",
			"extra_field": "should-not-appear",
		},
		RuntimeData: map[string]string{
			categoryTypeKey: testUserType,
			attributeEmail:  "test@example.com",
		},
		NodeInputs: []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "testuser", result["username"])
	assert.Equal(suite.T(), "test@example.com", result[attributeEmail])
	assert.NotContains(suite.T(), result, "extra_field",
		"attrs not defined in schema must be excluded when schema is available")
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_OptionalAttrCollectedWhenNoNodeInputs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "phone", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs:  map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType, "phone": "+1234567890"},
		NodeInputs:  []providers.Input{},
	}

	result, _, _ := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Equal(suite.T(), "user@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "+1234567890", result["phone"],
		"optional schema attr with a value must be collected when node inputs are empty")
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_SchemaServiceError_ReturnsError() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Code: "internal_error"}).Once()

	ctx := &providers.NodeContext{
		UserInputs:  map[string]string{attributeEmail: "user@example.com", "username": "testuser"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}

	result, _, err := suite.executor.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.Nil(suite.T(), result, "schema service error must return nil map")
	assert.Error(suite.T(), err, "schema service error must propagate as an error")
}

func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_OptionalAttrCollectedWithoutNodeInput() {
	nodeInputs := []providers.Input{{Identifier: attributeEmail, Required: true}}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "phone", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs:  map[string]string{attributeEmail: "user@example.com", "phone": "+1234567890"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  nodeInputs,
	}

	result, _, err := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "user@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "+1234567890", result["phone"],
		"optional schema attr with a value must be collected even when nodeInputSet is non-empty")
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_GetAttributesError_ReturnsServerError() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{}, nil).Once()
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Code: "internal_error"}).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.Nil(suite.T(), resp)
	assert.Error(suite.T(), err)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_EmptySchemaAttrs_NoUserAttributes() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{}, nil).Once()
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), "No user attributes provided for provisioning", resp.Error.Error.String())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_IdentifyEntity_AmbiguousMatch_ReturnsFailureEarly() {
	suite.expectSchemaForProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"username": "newuser"}).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeAmbiguousEntity, "ambiguous", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.NotEqual(suite.T(), ErrEntityNotFound.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_UnmarshalAttributesError_ReturnsServerError() {
	suite.expectSchemaForProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeInputs: []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "newuser"}).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
		Return(&providers.User{
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
		Return(&providers.Entity{
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
			ID:         testNewUserID,
			OUID:       testOUID,
			Type:       testUserType,
			Attributes: []byte(`invalid json`),
		}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_NilRuntimeData_IsInitialized() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: nil}

	suite.executor.HasRequiredInputs(ctx, execResp)

	assert.NotNil(suite.T(), execResp.RuntimeData)
}

func (suite *ProvisioningExecutorTestSuite) TestGetGroupsToAssign_NonStringValue_ReturnsNil() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			common.NodePropertyAssignGroup: 42,
		},
	}

	result := suite.executor.getGroupsToAssign(ctx)

	assert.Nil(suite.T(), result)
}

func (suite *ProvisioningExecutorTestSuite) TestGetRolesToAssign_NonStringValue_ReturnsNil() {
	ctx := &providers.NodeContext{
		NodeProperties: map[string]interface{}{
			common.NodePropertyAssignRole: true,
		},
	}

	result := suite.executor.getRolesToAssign(ctx)

	assert.Nil(suite.T(), result)
}

func (suite *ProvisioningExecutorTestSuite) TestFetchSchemaAttributeInfos_NilService_ReturnsNil() {
	pe := &provisioningExecutor{
		Executor:                     suite.executor.Executor,
		identifyingExecutorInterface: suite.executor.identifyingExecutorInterface,
		entityProvider:               suite.executor.entityProvider,
		groupService:                 suite.executor.groupService,
		roleService:                  suite.executor.roleService,
		entityTypeService:            nil,
		logger:                       suite.executor.logger,
	}

	ctx := &providers.NodeContext{
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}

	attrs, err := pe.fetchSchemaAttributes(ctx, entitytype.TypeCategoryUser, false, true)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), attrs)
}

func (suite *ProvisioningExecutorTestSuite) TestFetchSchemaAttributeInfos_NonCred_ServiceError_ReturnsError() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Code: "internal_error"}).Once()

	ctx := &providers.NodeContext{
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}

	attrs, err := suite.executor.fetchSchemaAttributes(ctx, entitytype.TypeCategoryUser, false, true)

	assert.Nil(suite.T(), attrs)
	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to fetch schema attributes for entity type")
}

func (suite *ProvisioningExecutorTestSuite) TestFetchSchemaAttributeInfos_Cred_ServiceError_ReturnsError() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true}).
		Return(nil, &tidcommon.ServiceError{Code: "internal_error"}).Once()

	ctx := &providers.NodeContext{
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}

	attrs, err := suite.executor.fetchSchemaAttributes(ctx, entitytype.TypeCategoryUser, true, false)

	assert.Nil(suite.T(), attrs)
	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to fetch schema attributes for entity type")
}

// The user service owns organization-unit and user-type validation. The executor forwards the
// request and surfaces the service's typed error rather than pre-validating and flattening it.
func (suite *ProvisioningExecutorTestSuite) TestCreateUserInStore_MissingUserType_SurfacesServiceError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{ouIDKey: testOUID},
	}
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.Type == ""
		})).Return(nil, &user.ErrorEntityTypeNotFound).Once()

	result, svcErr := suite.executor.createUserInStore(ctx, map[string]interface{}{"username": "testuser"})

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), user.ErrorEntityTypeNotFound.Code, svcErr.Code)
}

func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_MissingUserType_ReturnsFailure() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
}

// TestHasRequiredInputs_IncludeOptionalTrue_PromptsOptionals verifies that when
// includeOptional=true, missing optional schema attributes are also requested via prompt.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalTrue_PromptsOptionals() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		identifiers = append(identifiers, inp.Identifier)
	}
	assert.Contains(suite.T(), identifiers, "nickname",
		"optional attr must be prompted when includeOptional=true")
	assert.NotContains(suite.T(), identifiers, attributeEmail, "already-satisfied attr must not be re-prompted")
}

// TestHasRequiredInputs_IncludeOptionalFalse_SkipsOptionals verifies the default
// behavior: optional schema attrs are not prompted when includeOptional is absent or false.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_IncludeOptionalFalse_SkipsOptionals() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID:    "flow-123",
		FlowType:       providers.FlowTypeRegistration,
		UserInputs:     map[string]string{attributeEmail: "user@example.com"},
		RuntimeData:    map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.True(suite.T(), result)
	assert.Empty(suite.T(), execResp.Inputs)
}

// TestHasRequiredInputs_NodeOptionalAttr_PromptedWithoutIncludeOptional
// verifies that a schema-optional non-credential attr still prompts when the node explicitly asks
// for it, even if includeOptional is absent or false.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_NodeOptionalAttr_PromptedWithoutIncludeOptional() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, DisplayName: "Email", Required: true},
			{Attribute: "nickname", DisplayName: "Nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{attributeEmail: "user@example.com"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs: []providers.Input{
			{Identifier: "nickname", Type: providers.InputTypeText, Required: false},
		},
		NodeProperties: map[string]interface{}{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	require.Len(suite.T(), execResp.Inputs, 1)
	assert.Equal(suite.T(), "nickname", execResp.Inputs[0].Identifier)
	assert.False(suite.T(), execResp.Inputs[0].Required)
	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	require.Len(suite.T(), fwdInputs, 1)
	assert.Equal(suite.T(), "nickname", fwdInputs[0].Identifier)
}

// TestHasRequiredInputs_MaxPerPrompt_LimitsPromptedAttrs verifies that when maxPerPrompt=1,
// only one missing schema attribute is forwarded to the prompt per iteration.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_MaxPerPrompt_LimitsPromptedAttrs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
			{Attribute: "lastName", DisplayName: "Last Name", Required: true},
			{Attribute: "phone", DisplayName: "Phone", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyMaxDynamicInputsPerPrompt: 1,
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Len(suite.T(), execResp.Inputs, 3, "full missing set should be retained on the executor response")
	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), fwdInputs, 1, "only one input should be forwarded to the prompt per iteration")
	assert.Equal(suite.T(), "firstName", fwdInputs[0].Identifier)
}

// TestHasRequiredInputs_MaxPerPrompt_Zero_PromptsAllMissingAttrs verifies that maxPerPrompt=0
// (the default) prompts all missing attributes at once.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_MaxPerPrompt_Zero_PromptsAllMissingAttrs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
			{Attribute: "lastName", DisplayName: "Last Name", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID:    "flow-123",
		FlowType:       providers.FlowTypeRegistration,
		UserInputs:     map[string]string{},
		RuntimeData:    map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Len(suite.T(), execResp.Inputs, 2, "all missing inputs should be prompted when maxPerPrompt is not set")
}

// TestGetAttributesForProvisioning_IncludeOptionalTrue_NoEffect verifies that
// includeOptional=true does not alter schema-backed attribute collection.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_IncludeOptionalTrue_NoEffect() {
	nodeInputs := []providers.Input{
		{Identifier: attributeEmail, Type: "EMAIL_INPUT", Required: true},
	}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			attributeEmail: "user@example.com",
			"nickname":     "nick",
		},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  nodeInputs,
		NodeProperties: map[string]interface{}{
			propertyKeyDynamicInputsIncludeOptional: true,
		},
	}

	result, _, err := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "user@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "nick", result["nickname"],
		"optional attr with a value must be collected regardless of includeOptional")
}

// TestGetAttributesForProvisioning_IncludeOptionalFalse_CollectsOptionals verifies that
// includeOptional=false does not exclude schema-backed values during collection.
func (suite *ProvisioningExecutorTestSuite) TestGetAttributesForProvisioning_IncludeOptionalFalse_CollectsOptionals() {
	nodeInputs := []providers.Input{
		{Identifier: attributeEmail, Type: "EMAIL_INPUT", Required: true},
	}
	exec := suite.newExecutorWithNodeInputs(nodeInputs)

	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: attributeEmail, Required: true},
			{Attribute: "nickname", Required: false},
		}, nil).Once()

	ctx := &providers.NodeContext{
		UserInputs: map[string]string{
			attributeEmail: "user@example.com",
			"nickname":     "nick",
		},
		RuntimeData:    map[string]string{categoryTypeKey: testUserType},
		NodeInputs:     nodeInputs,
		NodeProperties: map[string]interface{}{},
	}

	result, _, err := exec.getAttributesForProvisioning(ctx, entitytype.TypeCategoryUser)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "user@example.com", result[attributeEmail])
	assert.Equal(suite.T(), "nick", result["nickname"],
		"optional attr with a value must be collected regardless of includeOptional")
}

// TestHasRequiredInputs_MaxPerPrompt_Float64_LimitsPromptedAttrs verifies that maxPerPrompt
// supplied as float64 (the type JSON unmarshalling produces) is handled correctly for the
// forwarded prompt batch.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_MaxPerPrompt_Float64_LimitsPromptedAttrs() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
			{Attribute: "lastName", DisplayName: "Last Name", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeProperties: map[string]interface{}{
			propertyKeyMaxDynamicInputsPerPrompt: float64(1),
		},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	assert.Len(suite.T(), execResp.Inputs, 2,
		"full missing set should be retained on the executor response")
	fwdInputs, ok := execResp.ForwardedData[common.ForwardedDataKeyInputs].([]providers.Input)
	assert.True(suite.T(), ok)
	assert.Len(suite.T(), fwdInputs, 1,
		"float64 maxPerPrompt value (from JSON) must cap the forwarded prompt batch")
}

// TestExecute_SchemaErrorOnProvisioning_ReturnsServerError verifies that when getAttributesForProvisioning
// fails with a schema service error, Execute propagates it as a server error.
func (suite *ProvisioningExecutorTestSuite) TestExecute_SchemaErrorOnProvisioning_ReturnsServerError() {
	// HasRequiredInputs: username is satisfied so execution proceeds.
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{{Attribute: "username", Required: true}}, nil).Once()
	// getAttributesForProvisioning: schema service fails.
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return(nil, &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "schema unavailable"}}).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "newuser"},
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryTypeKey: testUserType},
		NodeInputs:  []providers.Input{{Identifier: "username", Type: "string", Required: true}},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.Nil(suite.T(), resp)
	assert.Error(suite.T(), err)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// TestHasRequiredInputs_NoProperties_DefaultBehavior verifies that when no properties are set the
// executor falls back to prompting only required schema attributes, all at once.
func (suite *ProvisioningExecutorTestSuite) TestHasRequiredInputs_NoProperties_DefaultBehavior() {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, mock.Anything, testUserType,
		model.AttributeFilter{AllowCredential: true, AllowNonCredential: true}).
		Return([]model.AttributeInfo{
			{Attribute: "firstName", DisplayName: "First Name", Required: true},
			{Attribute: "lastName", DisplayName: "Last Name", Required: true},
		}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
	}
	execResp := &providers.ExecutorResponse{RuntimeData: make(map[string]string)}

	result := suite.executor.HasRequiredInputs(ctx, execResp)

	assert.False(suite.T(), result)
	ids := make([]string, 0, len(execResp.Inputs))
	for _, inp := range execResp.Inputs {
		ids = append(ids, inp.Identifier)
	}
	assert.Contains(suite.T(), ids, "firstName")
	assert.Contains(suite.T(), ids, "lastName")
	assert.Len(suite.T(), execResp.Inputs, 2,
		"all required missing inputs must be prompted at once when maxPerPrompt is absent")
}

// Ambiguous user (exists in multiple OUs) + cross-OU allowed + no match in target OU → create.
func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_AmbiguousUser_NoMatchInTargetOU_Creates() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}
	attrsJSON, _ := json.Marshal(attrs)

	createdUser := &providers.User{
		ID:         testNewUserID,
		Type:       testUserType,
		OUID:       testOUID,
		Attributes: attrsJSON,
	}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"sub": "user-sub-123"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeAmbiguousEntity, "ambiguous", ""))
	suite.mockEntityProvider.On("SearchEntities", mock.Anything, attrs).
		Return([]*providers.Entity{
			{ID: testExistingUserID, OUID: "ou-toyota"},
			{ID: "other-user-id", OUID: "ou-honda"},
		}, nil)
<<<<<<< HEAD
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == testOUID
		})).Return(createdUser, nil)
=======
	suite.mockEntityProvider.On("CreateEntity", mock.Anything, mock.MatchedBy(func(u *providers.Entity) bool {
		return u.OUID == testOUID
	}), mock.Anything).Return(createdUser, nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

// Ambiguous user + cross-OU allowed + match found in target OU → fail "already exists in target".
func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_AmbiguousUser_MatchInTargetOU_Fails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"sub": "user-sub-123"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeAmbiguousEntity, "ambiguous", ""))
	suite.mockEntityProvider.On("SearchEntities", mock.Anything, attrs).
		Return([]*providers.Entity{
			{ID: testExistingUserID, OUID: testOUID},
			{ID: "other-user-id", OUID: "ou-honda"},
		}, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, testExistingUserID).
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, testExistingUserID).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return(&providers.Entity{ID: testExistingUserID, OUID: testOUID}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), "The user already exists in the target organization", resp.Error.Error.String())
}

// Ambiguous user + cross-OU NOT allowed → fail immediately without searching.
func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_AmbiguousUser_CrossOUNotAllowed_Fails() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"sub": "user-sub-123"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeAmbiguousEntity, "ambiguous", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrAmbiguousEntityIdentity.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

// Ambiguous user + cross-OU allowed + SearchEntities returns error
func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_AmbiguousUser_SearchError_ReturnsServerError() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"sub": "user-sub-123"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeAmbiguousEntity, "ambiguous", ""))
	suite.mockEntityProvider.On("SearchEntities", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "search failed", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
}

// The search for the ambiguous holders is deployment-wide like the existence lookup: holders outside a sign-in
// boundary must still be found, or provisioning reports them as missing.
func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_AmbiguousSearchIsDeploymentWide() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}
	ctx := &providers.NodeContext{
		Context: authnprovidercm.WithSignInBoundary(context.Background(),
			authnprovidercm.SignInBoundary{OUID: testOUID, ApplicationID: "app-1"}),
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"sub": "user-sub-123"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeAmbiguousEntity, "ambiguous", ""))
	var searchCtx context.Context
	suite.mockEntityProvider.On("SearchEntities", mock.Anything, attrs).
		Run(func(args mock.Arguments) { searchCtx = args.Get(0).(context.Context) }).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "search failed", ""))

	_, _ = suite.executor.Execute(ctx)

	suite.Require().NotNil(searchCtx)
	_, bounded := authnprovidercm.SignInBoundaryFrom(searchCtx)
	assert.False(suite.T(), bounded)
}

// Non-ambiguous system error + cross-OU allowed → fail immediately, no search attempted.
func (suite *ProvisioningExecutorTestSuite) TestExecute_CrossOU_SystemError_NoSearchAttempted() {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"sub": "user-sub-123"}

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"sub": "user-sub-123"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryTypeKey: testUserType,
		},
		NodeProperties: map[string]interface{}{
			common.NodePropertyAllowCrossOUProvisioning: true,
		},
	}

	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "db error", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrFailedToIdentifyEntity.Error.DefaultValue, resp.Error.Error.DefaultValue)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "SearchEntities", mock.Anything, mock.Anything)
}

// The name is a required schema attribute, so provisioning asks for it rather than letting the
// create fail.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_NameIsRequired() {
	suite.expectSchemaForAgentProvisioning()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"model": "claude"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, execResp.Status)

	identifiers := make([]string, 0, len(execResp.Inputs))
	for _, input := range execResp.Inputs {
		identifiers = append(identifiers, input.Identifier)
	}
	assert.Contains(suite.T(), identifiers, "name")
	// Not delegated, so the redirect URI is not asked for alongside it.
	assert.NotContains(suite.T(), identifiers, redirectURIsKey)
}

// Description and logo are optional, so their absence must not hold up the create.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DescriptionAndLogoOptional() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.MatchedBy(isNotDelegated)).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{"model": "claude", "name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	suite.mockAgentMgtProvider.AssertExpectations(suite.T())
}

// A collected lifespan end is passed to the agent service, which validates it.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_PassesValidUntil() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { received = args.Get(1).(*providers.Agent) }).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot", validUntilKey: "2030-01-01T00:00:00Z",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), received)
	require.NotNil(suite.T(), received.ValidUntil)
	assert.Equal(suite.T(), "2030-01-01T00:00:00Z", *received.ValidUntil)
}

// The owner carries a check no other step repeats, that it names a user rather than an agent, and
// that check lives in the resolver. A submitted value must therefore never reach the created agent.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_IgnoresSubmittedOwner() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { received = args.Get(1).(*providers.Agent) }).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		// Both the input identifier and the runtime slot are submitted, which the engine merges
		// verbatim. Neither may stand in for a resolved owner.
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot",
			ownerKey: "injected-owner", ownerIDKey: "injected-owner-id",
		},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), received)
	assert.Nil(suite.T(), received.Owner, "an unresolved owner leaves the service to use the caller")
}

// What the resolver verified is what gets provisioned, even when a different owner is submitted.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_UsesResolvedOwner() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { received = args.Get(1).(*providers.Agent) }).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot", ownerKey: "injected-owner",
		},
		RuntimeData: map[string]string{
			ouIDKey: testOUID, categoryNameKey: string(entitytype.TypeCategoryAgent), categoryTypeKey: testAgentType,
			ownerIDKey: "resolved-owner",
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), received)
	require.NotNil(suite.T(), received.Owner)
	assert.Equal(suite.T(), "resolved-owner", received.Owner.ID)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_ConstantsWinOverRuntimeRecordFields() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	var received *providers.Agent
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { received = args.Get(1).(*providers.Agent) }).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()

	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs: map[string]string{
			"model": "claude", "name": "support-bot",
			descriptionKey:  "From the input",
			logoURLKey:      "https://example.com/input.png",
			redirectURIsKey: "https://example.com/input",
			delegatedKey:    dataValueTrue,
			authFlowIDKey:   "login-flow-1", allowedUserTypesKey: "employee",
		},
		NodeInputs: []providers.Input{
			{Identifier: descriptionKey, Constant: true},
			{Identifier: logoURLKey, Constant: true},
			{Identifier: redirectURIsKey, Constant: true},
			{Identifier: delegatedKey, Constant: true},
		},
		RuntimeData: map[string]string{
			ouIDKey: testOUID, categoryNameKey: string(entitytype.TypeCategoryAgent), categoryTypeKey: testAgentType,
			descriptionKey:  "From the runtime",
			logoURLKey:      "https://example.com/runtime.png",
			redirectURIsKey: "https://example.com/runtime",
			delegatedKey:    dataValueFalse,
		},
	}

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), received)
	assert.Equal(suite.T(), "From the input", received.Description)
	assert.Equal(suite.T(), "https://example.com/input.png", received.LogoURL)
	assert.True(suite.T(), received.Delegated)
	require.Len(suite.T(), received.InboundAuthConfig, 1)
	assert.Equal(suite.T(), []string{"https://example.com/input"},
		received.InboundAuthConfig[0].OAuthConfig.RedirectURIs)
}

// A registration flow provisions only personal agents, so an agent without the personal kind is refused.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RefusedInARegistrationFlow() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"name": "support-bot"},
		RuntimeData: map[string]string{
			ouIDKey:         testOUID,
			categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType,
		},
	}

	execResp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), execResp)
	assert.Equal(suite.T(), providers.ExecFailure, execResp.Status)
	require.NotNil(suite.T(), execResp.Error)
	assert.Equal(suite.T(), ErrSelfRegNotSupportedForAgents.Code, execResp.Error.Code)
	suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
		mock.Anything, mock.Anything, mock.Anything)
}

// Only an administration flow provisions an agent, so an agent category in any other flow fails.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RefusedOutsideAdministrationFlows() {
	for _, flowType := range []providers.FlowType{
		providers.FlowTypeAuthentication,
		providers.FlowTypeUserOnboarding,
	} {
		suite.Run(string(flowType), func() {
			ctx := &providers.NodeContext{
				ExecutionID: "flow-123",
				FlowType:    flowType,
				UserInputs:  map[string]string{"name": "support-bot"},
				RuntimeData: map[string]string{
					ouIDKey:         testOUID,
					categoryNameKey: string(entitytype.TypeCategoryAgent),
					categoryTypeKey: testAgentType,
				},
			}

			_, err := suite.executor.Execute(ctx)

			assert.Error(suite.T(), err)
			suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
				mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// The self-registration rule is one rule: an application that admits the type, and a type that
// permits it. Both categories read their own allowed list through the same path.
func (suite *ProvisioningExecutorTestSuite) TestSelfRegistrableEntityTypes_ReadsThePerCategoryAllowedList() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				AllowedUserTypes:  []string{testUserType},
				AllowedAgentTypes: []string{testAgentType},
			},
		},
	}
	for category, name := range map[entitytype.TypeCategory]string{
		entitytype.TypeCategoryUser:  testUserType,
		entitytype.TypeCategoryAgent: testAgentType,
	} {
		suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything, category, name).
			Return(&entitytype.EntityType{Handle: name, OUID: testOUID, AllowSelfRegistration: true},
				(*tidcommon.ServiceError)(nil)).Once()
	}

	userTypes, err := suite.executor.selfRegistrableEntityTypes(ctx, entitytype.TypeCategoryUser)
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), userTypes, 1)
	assert.Equal(suite.T(), testUserType, userTypes[0].Handle)

	agentTypes, err := suite.executor.selfRegistrableEntityTypes(ctx, entitytype.TypeCategoryAgent)
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), agentTypes, 1)
	assert.Equal(suite.T(), testAgentType, agentTypes[0].Handle)
}

// --- federated linking ---

const (
	testFederatedIdpID = "idp-a"
	testFederatedSub   = "sub-1"
)

// federatedTestClaims are the claims the federated connection in these cases asserts.
func federatedTestClaims() map[string]interface{} {
	return map[string]interface{}{
		claimSub:       testFederatedSub,
		"username":     "github-login",
		attributeEmail: "user@example.com",
	}
}

// federatedCtx builds an authentication context carrying a federated identity. resolved decides
// whether a preceding step already found a local user.
func (suite *ProvisioningExecutorTestSuite) federatedCtx(resolved bool) *providers.NodeContext {
	runtime := map[string]string{
		common.RuntimeKeyUserEligibleForProvisioning: dataValueTrue,
		categoryTypeKey: testUserType,
		ouIDKey:         testOUID,
		common.RuntimeKeyExternalIdentity: externalIdentityEntry(testFederatedIdpID, testFederatedSub,
			federatedTestClaims()),
	}
	if resolved {
		runtime[userAttributeUserID] = testExistingUser123ID
	} else {
		// The AuthUser is authenticated but names no local entity yet, which is what the federated
		// branch keys on.
		suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(newAuthenticatedAuthUser(), (*providers.EntityReference)(nil),
				(*tidcommon.ServiceError)(nil)).Maybe()
	}
	return &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newAuthenticatedAuthUser(),
		RuntimeData: runtime,
		NodeInputs:  []providers.Input{},
	}
}

// A preceding step resolved the user, so this node neither provisions nor links. A federated
// identity only resolves a user through a link that is already recorded, and every path that
// settles on an account that already exists records its own link at AccountLinkingExecutor.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_ResolvedUserIsNotLinked() {
	suite.expectSchemaForProvisioning()

	resp, err := suite.executor.Execute(suite.federatedCtx(true))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "LinkAccount",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// The short-circuit runs ahead of the required-input check, so a resolved user is never asked for
// schema attributes they already have.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_ResolvedUserIsNotPrompted() {
	ctx := suite.federatedCtx(true)
	ctx.NodeInputs = []providers.Input{{Identifier: "username", Type: "string", Required: true}}
	ctx.UserInputs = map[string]string{}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Empty(suite.T(), resp.Inputs)
}

// A federated sign-up creates the user with the claims and its link. What the sync at creation keeps to
// the session reaches runtime data.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_CreationStoresTheClaims() {
	suite.expectSchemaForProvisioning()
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			var attrs map[string]interface{}
			_ = json.Unmarshal(u.Attributes, &attrs)
			return attrs["username"] == "github-login" &&
				attrs[attributeEmail] == federatedTestClaims()[attributeEmail] &&
				u.LinkedAccount != nil && u.LinkedAccount.IdpID == testFederatedIdpID
		})).Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType},
		(*tidcommon.ServiceError)(nil))
	suite.ownSignIn = true
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: testNewUserID}, mock.Anything,
		mock.MatchedBy(func(m *providers.AuthnMetadata) bool { return m != nil && m.Created }), mock.Anything).
		Return(newAuthenticatedAuthUser(), providers.AuthenticatedClaims{
			authnprovidercm.ClaimSessionValues: &authnprovidercm.SessionValues{RoleIDs: []string{"role-a"}},
		}, (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(suite.federatedCtx(false))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("role-a", resp.RuntimeData[common.RuntimeKeySessionRoleIDs])
	suite.NotContains(resp.RuntimeData, authnprovidercm.ClaimSessionValues)
}

// A sync at creation that is rejected fails the step with the sync error. The account stays.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_CreationSyncFails() {
	suite.expectSchemaForProvisioning()
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything, mock.Anything).
		Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType},
			(*tidcommon.ServiceError)(nil))
	suite.ownSignIn = true
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims(nil), &authnprovidermgr.ErrorFederatedSyncFailed)

	resp, err := suite.executor.Execute(suite.federatedCtx(false))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrFederatedUserSyncFailed.Code, resp.Error.Code)
}

// A federated identity with no local user is provisioned with its link, which the user service
// records in the same write that creates the user. The attribute lookup is skipped, since on
// this path it would complete the node as whichever user shares an attribute and record nothing.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_ProvisionsAndLinksNewUser() {
	suite.expectSchemaForProvisioning()
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == testOUID && u.Type == testUserType &&
				*u.LinkedAccount == providers.LinkedAccount{IdpID: testFederatedIdpID, Sub: testFederatedSub}
		})).Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType},
		(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(suite.federatedCtx(false))

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyUserAutoProvisioned])
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "LinkAccount",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Several users hold the link and no Resolve User node picked one. Provisioning would add another
// holder on every sign-in, so the node fails instead.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_AmbiguousAuthenticationDoesNotProvision() {
	ctx := suite.federatedCtx(false)
	ctx.RuntimeData[common.RuntimeKeyEntityState] = entityStateAmbiguous

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrAmbiguousEntityIdentity.Code, resp.Error.Code)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser", mock.Anything, mock.Anything)
}

// linkedRegistrationCtx builds a registration context for a returning federated identity whose link
// is already recorded from the first registration, with a required attribute the claims lack. The
// link is held by the given users, or by one user in the target OU when none are given.
func (suite *ProvisioningExecutorTestSuite) linkedRegistrationCtx(holders ...*providers.Entity) *providers.NodeContext {
	ctx := suite.federatedCtx(false)
	ctx.FlowType = providers.FlowTypeRegistration
	ctx.NodeInputs = []providers.Input{{Identifier: "nickname", Type: "string", Required: true}}
	ctx.UserInputs = map[string]string{}
	suite.mockAuthnProvider.ExpectedCalls = nil
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(),
			&providers.EntityReference{EntityID: testExistingUser123ID, OUID: testOUID},
			(*tidcommon.ServiceError)(nil)).Maybe()
	if len(holders) == 0 {
		holders = []*providers.Entity{{ID: testExistingUser123ID, OUID: testOUID}}
	}
	suite.mockEntityProvider.On("GetLinkedEntities", mock.Anything, testFederatedIdpID, testFederatedSub).
		Return(holders, (*entityprovider.EntityProviderError)(nil)).Maybe()
	return ctx
}

// Provisioning a returning federated identity would be a second account for somebody who already
// has one, and no input changes which user its link names. This flow does not allow registration
// with an existing user, so the node fails before prompting for the missing attribute.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationDoesNotDuplicateLinkedUser() {
	resp, err := suite.executor.Execute(suite.linkedRegistrationCtx())

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	assert.Empty(suite.T(), resp.Inputs)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "LinkAccount",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// With registration allowed for an existing user, the returning identity completes as its linked
// user without being prompted for the missing attribute.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationCompletesAsLinkedUser() {
	ctx := suite.linkedRegistrationCtx()
	ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
	// The one holder is bound, which syncs the federated sign-in to it.
	suite.expectProvisionedSignIn(testExistingUser123ID)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Empty(suite.T(), resp.Inputs)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// Without cross-OU provisioning, a user holding the link in another OU still counts as the existing
// user, as an attribute match in another OU does.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationCountsHolderInOtherOU() {
	ctx := suite.linkedRegistrationCtx(&providers.Entity{ID: testExistingUser123ID, OUID: "ou-source"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// With cross-OU provisioning, a user holding the link in another OU does not count, so a new user is
// created in the target OU with the link. The user the AuthUser resolves to is in another OU, so the
// existing-user rules let the registration go ahead.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_CrossOURegistrationCreatesSecondHolder() {
	ctx := suite.linkedRegistrationCtx(&providers.Entity{ID: testExistingUser123ID, OUID: "ou-source"})
	ctx.NodeProperties = map[string]interface{}{common.NodePropertyAllowCrossOUProvisioning: true}
	ctx.NodeInputs = []providers.Input{}
	suite.expectSchemaForProvisioning()
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, testExistingUser123ID).
		Return(&providers.Entity{ID: testExistingUser123ID, OUID: "ou-source"}, nil).Once()
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool {
			return u.OUID == testOUID &&
				*u.LinkedAccount == providers.LinkedAccount{IdpID: testFederatedIdpID, Sub: testFederatedSub}
		})).Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType},
		(*tidcommon.ServiceError)(nil)).Once()
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), providers.AuthenticatedClaims{}, (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockUserMgtProvider.AssertExpectations(suite.T())
}

// A user an earlier node resolved, for example by a verified OTP, is the existing user even when
// nobody holds the federated identity's link yet, so registration does not create a second one.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationHonorsResolvedUser() {
	ctx := suite.linkedRegistrationCtx()
	suite.mockEntityProvider.ExpectedCalls = nil
	suite.mockEntityProvider.On("GetLinkedEntities", mock.Anything, testFederatedIdpID, testFederatedSub).
		Return([]*providers.Entity{}, (*entityprovider.EntityProviderError)(nil)).Once()
	ctx.NodeInputs = []providers.Input{}
	ctx.RuntimeData[userAttributeUserID] = testExistingUser123ID
	suite.expectSchemaForProvisioning()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotEqual(suite.T(), providers.ExecComplete, resp.Status)
	require.NotNil(suite.T(), resp.Error)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser", mock.Anything, mock.Anything)
}

// With cross-OU provisioning on, a linked user already in the target OU still follows the
// existing-user rules.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_CrossOURegistrationInTargetOU() {
	cases := []struct {
		name       string
		allowExist bool
		wantStatus providers.ExecutorStatus
	}{
		{"completes when registration with an existing user is allowed", true, providers.ExecComplete},
		{"fails when registration with an existing user is not allowed", false, providers.ExecFailure},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			ctx := suite.linkedRegistrationCtx(
				&providers.Entity{ID: testExistingUser123ID, OUID: testOUID},
				&providers.Entity{ID: "holder-elsewhere", OUID: "ou-source"})
			ctx.NodeProperties = map[string]interface{}{common.NodePropertyAllowCrossOUProvisioning: true}
			if tc.allowExist {
				ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
				suite.expectProvisionedSignIn(testExistingUser123ID)
			}

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tc.wantStatus, resp.Status)
			if !tc.allowExist {
				assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
			}
			assert.Empty(suite.T(), resp.Inputs)
			suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
		})
	}
}

// Several users holding the link where the registration lands leaves no single user to complete as.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationWithSeveralHoldersFails() {
	ctx := suite.linkedRegistrationCtx(
		&providers.Entity{ID: testExistingUser123ID, OUID: testOUID},
		&providers.Entity{ID: "second-holder", OUID: testOUID})
	ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// When several users hold the link, the AuthUser names none of them, so completing as the one in the
// target OU authenticates it.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_AmbiguousRegistrationBindsTargetOUHolder() {
	ctx := suite.linkedRegistrationCtx(
		&providers.Entity{ID: testExistingUser123ID, OUID: testOUID},
		&providers.Entity{ID: "holder-elsewhere", OUID: "ou-source"})
	ctx.NodeProperties = map[string]interface{}{common.NodePropertyAllowCrossOUProvisioning: true}
	ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
	ctx.RuntimeData[common.RuntimeKeyEntityState] = entityStateAmbiguous
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: testExistingUser123ID},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), providers.AuthenticatedClaims{}, (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_HeldTargetOUHolderStatesTheHold() {
	for code, want := range map[string]string{
		authnprovidermgr.ErrorAccountLocked.Code:        ErrAccountLocked.Code,
		authnprovidermgr.ErrorAccountSuspended.Code:     ErrAccountSuspended.Code,
		authnprovidermgr.ErrorAuthenticationFailed.Code: ErrEntityAuthFailed.Code,
	} {
		suite.Run(code, func() {
			suite.SetupTest()
			ctx := suite.linkedRegistrationCtx(
				&providers.Entity{ID: testExistingUser123ID, OUID: testOUID},
				&providers.Entity{ID: "holder-elsewhere", OUID: "ou-source"})
			ctx.NodeProperties = map[string]interface{}{common.NodePropertyAllowCrossOUProvisioning: true}
			ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
			ctx.RuntimeData[common.RuntimeKeyEntityState] = entityStateAmbiguous
			suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
				map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: testExistingUser123ID},
				mock.Anything, mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, providers.AuthenticatedClaims{},
					&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: code}).Once()

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			assert.Equal(suite.T(), want, resp.Error.Code)
			suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_TargetOUHolderServerFaultIsReturned() {
	ctx := suite.linkedRegistrationCtx(
		&providers.Entity{ID: testExistingUser123ID, OUID: testOUID},
		&providers.Entity{ID: "holder-elsewhere", OUID: "ou-source"})
	ctx.NodeProperties = map[string]interface{}{common.NodePropertyAllowCrossOUProvisioning: true}
	ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
	ctx.RuntimeData[common.RuntimeKeyEntityState] = entityStateAmbiguous
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: testExistingUser123ID},
		mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, providers.AuthenticatedClaims{}, &tidcommon.InternalServerError).Once()

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// Accepting an invitation settles the link's holders as registration does, so an invitee who already
// holds the link in the target OU completes as that user instead of getting a second one there.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_OnboardingBindsTargetOUHolder() {
	ctx := suite.linkedRegistrationCtx(
		&providers.Entity{ID: testExistingUser123ID, OUID: testOUID},
		&providers.Entity{ID: "holder-elsewhere", OUID: "ou-source"})
	ctx.FlowType = providers.FlowTypeUserOnboarding
	ctx.NodeProperties = map[string]interface{}{common.NodePropertyAllowCrossOUProvisioning: true}
	ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
	ctx.RuntimeData[common.RuntimeKeyEntityState] = entityStateAmbiguous
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: testExistingUser123ID},
		mock.Anything, mock.Anything, mock.Anything).
		Return(newAuthenticatedAuthUser(), providers.AuthenticatedClaims{}, (*tidcommon.ServiceError)(nil)).Once()

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// An entity provider that cannot list the link's holders leaves the authentication provider's
// resolution as the only answer.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationFallsBackWithoutHolderListing() {
	ctx := suite.linkedRegistrationCtx()
	suite.mockEntityProvider.ExpectedCalls = nil
	suite.mockEntityProvider.On("GetLinkedEntities", mock.Anything, testFederatedIdpID, testFederatedSub).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeNotImplemented, "", ""))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrEntityAlreadyExists.Code, resp.Error.Code)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationHolderListingFails() {
	ctx := suite.linkedRegistrationCtx()
	suite.mockEntityProvider.ExpectedCalls = nil
	suite.mockEntityProvider.On("GetLinkedEntities", mock.Anything, testFederatedIdpID, testFederatedSub).
		Return(nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "", ""))

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
}

// A verification that failed after a candidate signed in leaves that account signed in and the
// candidates unsettled. Registration fails on the candidates instead of completing as the account.
func (suite *ProvisioningExecutorTestSuite) TestExecute_Federated_RegistrationWithSignedInCandidateFails() {
	ctx := suite.linkedRegistrationCtx()
	ctx.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser] = dataValueTrue
	ctx.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs] = `["` + testExistingUser123ID + `"]`

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrUnverifiedLinkingCandidate.Code, resp.Error.Code)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser")
}

// OpenID4VP marks users eligible for provisioning but sets no connection id, so it must keep
// using the attribute path rather than falling into the federated branch.
func (suite *ProvisioningExecutorTestSuite) TestExecute_NoFederatedIdentifiers_UsesAttributePath() {
	suite.expectSchemaForProvisioning()

	ctx := suite.federatedCtx(false)
	ctx.RuntimeData[common.RuntimeKeyExternalIdentity] = externalIdentityEntry("", "", federatedTestClaims())
	// Claims are saved for required attributes only.
	ctx.NodeInputs = []providers.Input{
		{Identifier: "username", Required: true}, {Identifier: attributeEmail, Required: true},
		{Identifier: claimSub, Required: true},
	}

	suite.expectNoExistingUserFor(map[string]interface{}{
		"username":     "github-login",
		attributeEmail: "user@example.com",
		claimSub:       testFederatedSub,
	})
	suite.mockUserMgtProvider.On("CreateUser", mock.Anything,
		mock.MatchedBy(func(u *providers.User) bool { return u.LinkedAccount == nil })).
		Return(&providers.User{ID: testNewUserID, OUID: testOUID, Type: testUserType},
			(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "LinkAccount",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

// A candidate was resolved for linking and nobody proved it. Provisioning here would create a
// duplicate of the very account the flow was about to link, so it fails instead, in every flow type.
func (suite *ProvisioningExecutorTestSuite) TestExecute_UnverifiedCandidateFailsClosed() {
	for _, flowType := range []providers.FlowType{
		providers.FlowTypeAuthentication, providers.FlowTypeRegistration,
	} {
		suite.Run(string(flowType), func() {
			ctx := &providers.NodeContext{
				ExecutionID: "flow-1",
				FlowType:    flowType,
				RuntimeData: map[string]string{
					common.RuntimeKeyLinkingCandidateUserIDs: `["user-1"]`,
					common.RuntimeKeyExternalIdentity: externalIdentityEntry("idp-github", "sub-github",
						map[string]interface{}{"sub": "sub-github"}),
				},
			}

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			assert.Equal(suite.T(), ErrUnverifiedLinkingCandidate.Code, resp.Error.Code)
		})
	}
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_ExistenceLookupIsDeploymentWide() {
	suite.expectSchemaForProvisioning()
	nodeInputs := []providers.Input{{Identifier: "username", Type: "string", Required: true}}
	boundedCtx := authnprovidercm.WithSignInBoundary(context.Background(),
		authnprovidercm.SignInBoundary{OUID: testOUID, ApplicationID: "app-1"})
	ctx := &providers.NodeContext{
		Context:     boundedCtx,
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  map[string]string{"username": "existinguser"},
		RuntimeData: map[string]string{categoryTypeKey: testUserType},
		NodeInputs:  nodeInputs,
	}
	userID := "user-existing"
	var lookupCtx context.Context
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, map[string]interface{}{
		"username": "existinguser",
	}).Run(func(args mock.Arguments) { lookupCtx = args.Get(0).(context.Context) }).Return(&userID, nil)

	_, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	suite.Require().NotNil(lookupCtx)
	_, bounded := authnprovidercm.SignInBoundaryFrom(lookupCtx)
	assert.False(suite.T(), bounded)
}

// placementContext provisions a user in a flow that resolved ou-a, whose user type lives in root-ou.
func (suite *ProvisioningExecutorTestSuite) placementContext(flowType providers.FlowType,
	properties map[string]interface{}) *providers.NodeContext {
	suite.expectSchemaForProvisioning()
	attrs := map[string]interface{}{"username": "newuser", attributeEmail: "new@example.com"}
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, attrs).Return(
		nil, entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", "")).Maybe()
	return &providers.NodeContext{
		Context:     adminContext(),
		ExecutionID: "flow-123",
		FlowType:    flowType,
		UserInputs:  map[string]string{"username": "newuser", attributeEmail: "new@example.com"},
		RuntimeData: map[string]string{ouIDKey: "ou-a", defaultOUIDKey: "root-ou", categoryTypeKey: testUserType},
		NodeInputs: []providers.Input{
			{Identifier: "username", Type: "string", Required: true},
			{Identifier: attributeEmail, Type: "string", Required: true},
		},
		NodeProperties: properties,
	}
}

// expectCreateUserIn expects the user created in ouID on the caller's own authority.
func (suite *ProvisioningExecutorTestSuite) expectCreateUserIn(ouID string) {
	suite.mockUserMgtProvider.On("CreateUser",
		mock.MatchedBy(func(ctx context.Context) bool { return !security.IsRuntimeContext(ctx) }),
		mock.MatchedBy(func(u *providers.User) bool { return u.OUID == ouID && u.Type == testUserType })).
		Return(&providers.User{ID: testNewUserID, OUID: ouID, Type: testUserType}, nil).Once()
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_ProvisioningOUUserTypeCreatesInTheUserTypesOU() {
	ctx := suite.placementContext(providers.FlowTypeRegistration,
		map[string]interface{}{propertyKeyProvisioningOU: string(provisioningOUUserType)})
	suite.expectCreateUserIn("root-ou")

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(testNewUserID, resp.RuntimeData[userAttributeUserID])
}

// A sign-in flow runs no type resolver, so the user type's unit is the one the provisioned type belongs to.
func (suite *ProvisioningExecutorTestSuite) TestExecute_ProvisioningOUUserTypeWithoutAResolverUsesTheTypesOwnOU() {
	ctx := suite.placementContext(providers.FlowTypeAuthentication,
		map[string]interface{}{propertyKeyProvisioningOU: string(provisioningOUUserType)})
	delete(ctx.RuntimeData, defaultOUIDKey)
	ctx.RuntimeData[common.RuntimeKeyUserEligibleForProvisioning] = dataValueTrue
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", runtimeContext, entitytype.TypeCategoryUser, testUserType).
		Return(&entitytype.EntityType{Handle: testUserType, OUID: "type-ou"}, (*tidcommon.ServiceError)(nil))
	suite.expectCreateUserIn("type-ou")

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_ProvisioningOUDefaultsToTheResolvedOU() {
	ctx := suite.placementContext(providers.FlowTypeInvitation, nil)
	suite.expectCreateUserIn("ou-a")

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal(testNewUserID, resp.RuntimeData[userAttributeUserID])
}

// Placed in the user type's unit when no type resolves, the user is not created in the resolved unit instead.
func (suite *ProvisioningExecutorTestSuite) TestExecute_ProvisioningOUUserTypeWithoutTheTypesOUFails() {
	ctx := suite.placementContext(providers.FlowTypeInvitation,
		map[string]interface{}{propertyKeyProvisioningOU: string(provisioningOUUserType)})
	delete(ctx.RuntimeData, defaultOUIDKey)
	delete(ctx.RuntimeData, categoryTypeKey)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser", mock.Anything, mock.Anything)
}

func (suite *ProvisioningExecutorTestSuite) TestExecute_ProvisioningOURejectsAnUnknownValue() {
	ctx := suite.placementContext(providers.FlowTypeInvitation,
		map[string]interface{}{propertyKeyProvisioningOU: "elsewhere"})

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.mockUserMgtProvider.AssertNotCalled(suite.T(), "CreateUser", mock.Anything, mock.Anything)
}

// personalAgentRegistrationContext builds a registration node context that provisions a personal agent for
// the signed-in owner, with the given inputs. A submitted owner input is added that differs from the
// signed-in user, so a test can tell that inputs never choose the owner.
func personalAgentRegistrationContext(userInputs map[string]string) *providers.NodeContext {
	if _, ok := userInputs[ownerIDKey]; !ok {
		userInputs[ownerIDKey] = "someone-else"
	}
	if _, ok := userInputs[kindKey]; !ok {
		userInputs[kindKey] = string(providers.AgentKindPersonalAssistant)
	}
	return &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeRegistration,
		UserInputs:  userInputs,
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType},
		AuthUser: newAuthenticatedAuthUser(),
		Application: providers.Application{
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
				Type:        providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{ClientID: testAppClientID},
			}},
		},
	}
}

// expectPersonalAgentCreate has the signed-in user resolve to user-owner-1 and captures the agent the
// provider receives.
func (suite *ProvisioningExecutorTestSuite) expectPersonalAgentCreate() **providers.Agent {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-owner-1"},
			(*tidcommon.ServiceError)(nil))

	received := new(*providers.Agent)
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*received = args.Get(1).(*providers.Agent)
		}).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()
	return received
}

// A personal agent belongs to whoever signed in to the registration, whatever owner was submitted as input,
// and its kind comes from the kind input. The signed-in user stays the flow's user rather than the new agent,
// and no group or role is assigned since the flow sets none.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_CreatesAPersonalAgent() {
	received := suite.expectPersonalAgentCreate()
	ctx := personalAgentRegistrationContext(map[string]string{
		"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb", authFlowHandleKey: "agent-login",
	})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	require.NotNil(suite.T(), *received)
	agent := *received
	require.NotNil(suite.T(), agent.Owner)
	assert.Equal(suite.T(), "user-owner-1", agent.Owner.ID, "the owner is the signed-in user")
	assert.True(suite.T(), agent.Owner.Local(), "the signed-in user is a local owner")
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, agent.Kind)
	assert.Equal(suite.T(), "agent-login", agent.AuthFlowHandle)
	require.Len(suite.T(), agent.InboundAuthConfig, 1)
	assert.Equal(suite.T(), []string{"https://a.example.com/cb"},
		agent.InboundAuthConfig[0].OAuthConfig.RedirectURIs)
	assert.Nil(suite.T(), agent.InboundAuthConfig[0].OAuthConfig.Certificate,
		"without a key the agent service falls back to a client secret")
	assert.Equal(suite.T(), ctx.AuthUser, resp.AuthUser, "the owner stays signed in")
	assert.Equal(suite.T(), testNewAgentID, resp.AdditionalData[common.DataAgentID])
	// The group and role mocks expect nothing, so an assignment would fail the test.
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A federated identity in the flow belongs to the user who signed in to the registration, so the
// existing-user rules for its link holders do not stop the personal agent.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_IgnoresTheOwnersFederatedIdentity() {
	received := suite.expectPersonalAgentCreate()
	ctx := personalAgentRegistrationContext(map[string]string{
		"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb",
	})
	ctx.RuntimeData[common.RuntimeKeyExternalIdentity] = externalIdentityEntry(testFederatedIdpID,
		testFederatedSub, federatedTestClaims())

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	require.NotNil(suite.T(), *received)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "GetLinkedEntities", mock.Anything, mock.Anything)
}

// A public key or a JWKS URI becomes the agent's certificate, which selects private_key_jwt in the
// provider. The agent holds one certificate, so given both, the JWKS URI wins.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_Keys() {
	const jwks = `{"keys":[{"kty":"EC","crv":"P-256","x":"x","y":"y"}]}`
	tests := []struct {
		name     string
		inputs   map[string]string
		expected *providers.Certificate
	}{
		{name: "PublicKey", inputs: map[string]string{publicKeyKey: jwks},
			expected: &providers.Certificate{Type: providers.CertificateTypeJWKS, Value: jwks}},
		{name: "JWKSURI", inputs: map[string]string{jwksURIKey: "https://a.example.com/jwks"},
			expected: &providers.Certificate{
				Type: providers.CertificateTypeJWKSURI, Value: "https://a.example.com/jwks"}},
		{name: "BothPreferTheJWKSURI",
			inputs: map[string]string{publicKeyKey: jwks, jwksURIKey: "https://a.example.com/jwks"},
			expected: &providers.Certificate{
				Type: providers.CertificateTypeJWKSURI, Value: "https://a.example.com/jwks"}},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			received := suite.expectPersonalAgentCreate()
			inputs := map[string]string{"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb"}
			for k, v := range tt.inputs {
				inputs[k] = v
			}

			resp, err := suite.executor.Execute(personalAgentRegistrationContext(inputs))

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
			require.NotNil(suite.T(), *received)
			require.Len(suite.T(), (*received).InboundAuthConfig, 1)
			assert.Equal(suite.T(), tt.expected, (*received).InboundAuthConfig[0].OAuthConfig.Certificate)
		})
	}
}

// testAppClientID is the OAuth client of the application that runs the personal agent registration flow.
const testAppClientID = "registration-app-client"

// tokenContext returns a request context carrying a token for subject issued to the registration
// application, delegated to an actor when delegated is set.
func tokenContext(subject string, delegated bool) context.Context {
	return tokenContextForClient(subject, testAppClientID, delegated)
}

// tokenContextForClient returns a request context carrying a token for subject issued to clientID, delegated
// to an actor when delegated is set. An empty clientID leaves the token without a client_id claim.
func tokenContextForClient(subject, clientID string, delegated bool) context.Context {
	attributes := map[string]interface{}{}
	if clientID != "" {
		attributes["client_id"] = clientID
	}
	if delegated {
		attributes["act"] = map[string]interface{}{"sub": "agent-1"}
	}
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest(subject, testOUID, "token", nil, attributes))
}

// A caller that already has a signed-in user sends that user's token instead of signing them in again,
// and the token's subject owns the agent. A user the flow signed in takes precedence over the token.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_OwnerFromTheToken() {
	inputs := map[string]string{"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb"}

	suite.Run("TokenSubject", func() {
		suite.SetupTest()
		suite.expectSchemaForAgentProvisioning()
		suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
			entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
		var received *providers.Agent
		suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
			Run(func(args mock.Arguments) { received = args.Get(1).(*providers.Agent) }).
			Return(&providers.Agent{ID: testNewAgentID}, nil).Once()
		ctx := personalAgentRegistrationContext(inputs)
		ctx.AuthUser = providers.AuthUser{}
		ctx.Context = tokenContext("user-token-1", false)

		resp, err := suite.executor.Execute(ctx)

		assert.NoError(suite.T(), err)
		assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
		require.NotNil(suite.T(), received)
		assert.Equal(suite.T(), "user-token-1", received.Owner.ID)
		suite.mockAuthnProvider.AssertNotCalled(suite.T(), "GetEntityReference", mock.Anything, mock.Anything)
	})

	suite.Run("SignedInUserWins", func() {
		suite.SetupTest()
		received := suite.expectPersonalAgentCreate()
		ctx := personalAgentRegistrationContext(inputs)
		ctx.Context = tokenContext("user-token-1", false)

		resp, err := suite.executor.Execute(ctx)

		assert.NoError(suite.T(), err)
		assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
		require.NotNil(suite.T(), *received)
		assert.Equal(suite.T(), "user-owner-1", (*received).Owner.ID)
	})

	suite.Run("DelegatedTokenIsRefused", func() {
		suite.SetupTest()
		suite.expectSchemaForAgentProvisioning()
		suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
			entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
		ctx := personalAgentRegistrationContext(inputs)
		ctx.AuthUser = providers.AuthUser{}
		ctx.Context = tokenContext("user-token-1", true)

		resp, err := suite.executor.Execute(ctx)

		assert.NoError(suite.T(), err)
		assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
		assert.Equal(suite.T(), ErrUserNotAuthenticated.Code, resp.Error.Code)
		suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
			mock.Anything, mock.Anything)
	})
}

// A token issued to another application, or one that names no client, cannot register an agent: that
// application could otherwise register agents for its users without their involvement.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_TokenOfAnotherApplicationIsRefused() {
	inputs := map[string]string{"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb"}
	tests := map[string]string{
		"IssuedToAnotherApplication": "another-app-client",
		"NoClientClaim":              "",
	}

	for name, clientID := range tests {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.expectSchemaForAgentProvisioning()
			suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
				entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
			ctx := personalAgentRegistrationContext(inputs)
			ctx.AuthUser = providers.AuthUser{}
			ctx.Context = tokenContextForClient("user-token-1", clientID, false)

			resp, err := suite.executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			require.NotNil(suite.T(), resp.Error)
			assert.Equal(suite.T(), ErrUserNotAuthenticated.Code, resp.Error.Code)
			suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
				mock.Anything, mock.Anything)
		})
	}
}

// With neither a signed-in user nor a token there is nobody to own the agent, so nothing is created.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_RequiresASignedInUser() {
	inputs := map[string]string{"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb"}

	suite.Run("NotAuthenticated", func() {
		suite.SetupTest()
		suite.expectSchemaForAgentProvisioning()
		suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
			entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
		ctx := personalAgentRegistrationContext(inputs)
		ctx.AuthUser = providers.AuthUser{}

		resp, err := suite.executor.Execute(ctx)

		assert.NoError(suite.T(), err)
		assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
		assert.Equal(suite.T(), ErrUserNotAuthenticated.Code, resp.Error.Code)
		suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
			mock.Anything, mock.Anything)
	})

	suite.Run("UnresolvableUser", func() {
		suite.SetupTest()
		suite.expectSchemaForAgentProvisioning()
		suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
			entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
		suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
			Return(providers.AuthUser{}, (*providers.EntityReference)(nil),
				&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})

		resp, err := suite.executor.Execute(personalAgentRegistrationContext(inputs))

		assert.NoError(suite.T(), err)
		assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
		assert.Equal(suite.T(), ErrUserNotAuthenticated.Code, resp.Error.Code)
		suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent",
			mock.Anything, mock.Anything)
	})
}

// Outside an administration flow the owner is the registering user. An owner resolver's selection is not
// used, whatever the request's token holds.
func (suite *ProvisioningExecutorTestSuite) TestExecute_PersonalAgentRegistration_IgnoresSelectedOwner() {
	received := suite.expectAgentCreate()
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-owner-1"},
			(*tidcommon.ServiceError)(nil))
	ctx := personalAgentRegistrationContext(map[string]string{
		"name": "my-assistant", redirectURIsKey: "https://a.example.com/cb"})
	ctx.RuntimeData[ownerIDKey] = "user-alice"
	ctx.Context = security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin-1", testOUID, "token", []string{"system"}, nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	require.NotNil(suite.T(), *received)
	assert.Equal(suite.T(), "user-owner-1", (*received).Owner.ID)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, (*received).Kind)
}

// adminAgentContext builds an administration flow context that provisions an agent with the given inputs.
func adminAgentContext(inputs map[string]string) *providers.NodeContext {
	userInputs := map[string]string{"model": "claude", "name": "support-bot"}
	for k, v := range inputs {
		userInputs[k] = v
	}
	return &providers.NodeContext{
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  userInputs,
		RuntimeData: map[string]string{ouIDKey: testOUID, categoryNameKey: string(entitytype.TypeCategoryAgent),
			categoryTypeKey: testAgentType},
		NodeInputs: []providers.Input{},
	}
}

// expectAgentCreate captures the agent the provider receives.
func (suite *ProvisioningExecutorTestSuite) expectAgentCreate() **providers.Agent {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))
	received := new(*providers.Agent)
	suite.mockAgentMgtProvider.On("CreateAgent", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { *received = args.Get(1).(*providers.Agent) }).
		Return(&providers.Agent{ID: testNewAgentID}, nil).Once()
	return received
}

// An agent is never the flow's signed-in entity, so creating one does not sign in as it.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_DoesNotSignInAsTheAgent() {
	suite.expectAgentCreate()

	resp, err := suite.executor.Execute(adminAgentContext(nil))

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.False(suite.T(), resp.AuthUser.IsAuthenticated(), "the agent is not signed in")
	suite.mockAuthnProvider.AssertNotCalled(suite.T(), "AuthenticateUser", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Any agent may be given a key and whether consent is asked every time; the agent service applies its defaults
// to what is left out. A login flow belongs to an agent that acts for a signed-in user, so one that acts on its
// own behalf is not given it.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_AgentInputs() {
	yes, no := true, false
	tests := map[string]struct {
		inputs      map[string]string
		certificate *providers.Certificate
		consent     *providers.LoginConsentConfig
	}{
		"NoneGiven": {inputs: nil},
		"Key": {inputs: map[string]string{jwksURIKey: "https://a.example.com/jwks"},
			certificate: &providers.Certificate{Type: providers.CertificateTypeJWKSURI,
				Value: "https://a.example.com/jwks"}},
		"LoginFlow": {inputs: map[string]string{authFlowHandleKey: "agent-login"}},
		"AlwaysPromptConsent": {inputs: map[string]string{alwaysPromptConsentKey: "true"},
			consent: &providers.LoginConsentConfig{AlwaysPrompt: &yes}},
		"ConsentRemembered": {inputs: map[string]string{alwaysPromptConsentKey: "false"},
			consent: &providers.LoginConsentConfig{AlwaysPrompt: &no}},
	}
	for name, tt := range tests {
		suite.Run(name, func() {
			suite.SetupTest()
			received := suite.expectAgentCreate()

			resp, err := suite.executor.Execute(adminAgentContext(tt.inputs))

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
			require.NotNil(suite.T(), *received)
			agent := *received
			require.Len(suite.T(), agent.InboundAuthConfig, 1)
			oauthConfig := agent.InboundAuthConfig[0].OAuthConfig
			assert.Equal(suite.T(), tt.certificate, oauthConfig.Certificate)
			if tt.certificate != nil {
				assert.Equal(suite.T(), providers.TokenEndpointAuthMethodPrivateKeyJWT,
					oauthConfig.TokenEndpointAuthMethod)
			}
			assert.Empty(suite.T(), agent.AuthFlowHandle)
			assert.Equal(suite.T(), tt.consent, agent.LoginConsent)
		})
	}
}

// A consent setting that is not a boolean is refused rather than read as false.
func (suite *ProvisioningExecutorTestSuite) TestExecute_AgentProvisioning_RejectsAnUnreadableConsentValue() {
	suite.expectSchemaForAgentProvisioning()
	suite.mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil,
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "", ""))

	resp, err := suite.executor.Execute(adminAgentContext(map[string]string{alwaysPromptConsentKey: "sometimes"}))

	assert.NoError(suite.T(), err)
	require.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	suite.mockAgentMgtProvider.AssertNotCalled(suite.T(), "CreateAgent", mock.Anything, mock.Anything)
}
