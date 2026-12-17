// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"encoding/json"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/attributecache"
	authnassert "github.com/thunder-id/thunderid/internal/authn/assert"
	authncm "github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/session"
	"github.com/thunder-id/thunderid/internal/group"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	oauth2const "github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/tests/mocks/attributecachemock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/assertmock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/groupmock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/resourceserverprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/rolemock"
)

const (
	testEmail      = "test@example.com"
	testNameValue  = "Test"
	testAuthOUID   = "ou-123"
	testAssertOUID = "ou-789"
)

type AuthAssertExecutorTestSuite struct {
	suite.Suite
	mockJWTService        *jwtmock.JWTServiceInterfaceMock
	mockOUService         *ouprovidermock.OrganizationUnitProviderMock
	mockAssertGenerator   *assertmock.AuthAssertGeneratorInterfaceMock
	mockAuthnProvider     *managermock.AuthnProviderManagerMock
	mockEntityProvider    *entityprovidermock.EntityProviderInterfaceMock
	mockFlowFactory       *coremock.FlowFactoryInterfaceMock
	mockAttributeCacheSvc *attributecachemock.AttributeCacheServiceInterfaceMock
	mockRoleService       *rolemock.RoleServiceInterfaceMock
	mockGroupService      *groupmock.GroupServiceInterfaceMock
	mockEntityTypeService *entitytypemock.EntityTypeServiceInterfaceMock
	mockResourceService   *resourceserverprovidermock.ResourceServerProviderMock
	executor              *authAssertExecutor
}

func TestAuthAssertExecutorSuite(t *testing.T) {
	suite.Run(t, new(AuthAssertExecutorTestSuite))
}

func (suite *AuthAssertExecutorTestSuite) SetupSubTest() {
	suite.SetupTest()
}

func (suite *AuthAssertExecutorTestSuite) SetupTest() {
	// Initialize runtime for JWT config access
	_ = initializeTestRuntime()

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockOUService = ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	suite.mockAssertGenerator = assertmock.NewAuthAssertGeneratorInterfaceMock(suite.T())
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	suite.mockAttributeCacheSvc = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
	suite.mockRoleService = rolemock.NewRoleServiceInterfaceMock(suite.T())
	suite.mockGroupService = groupmock.NewGroupServiceInterfaceMock(suite.T())
	suite.mockEntityTypeService = entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	suite.mockResourceService = resourceserverprovidermock.NewResourceServerProviderMock(suite.T())

	mockExec := createMockExecutorSimple(suite.T(), ExecutorNameAuthAssert, providers.ExecutorTypeUtility)
	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameAuthAssert, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).Return(mockExec)

	suite.executor = newAuthAssertExecutor(suite.mockFlowFactory, suite.mockJWTService,
		suite.mockOUService, suite.mockAssertGenerator, suite.mockAuthnProvider, suite.mockEntityProvider,
		suite.mockAttributeCacheSvc, suite.mockRoleService, suite.mockGroupService,
		suite.mockEntityTypeService, suite.mockResourceService, newAccessGuard(admitAllAccess(suite.T())), nil,
		false)
}

func createMockExecutorSimple(t *testing.T, name string,
	executorType providers.ExecutorType) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(name).Maybe()
	mockExec.On("GetType").Return(executorType).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	return mockExec
}

func initializeTestRuntime() error {
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://auth.example.com",
			ValidityPeriod: 3600,
		},
	}
	return config.InitializeServerRuntime("/tmp/test", testConfig)
}

func newTestAuthenticatedAuthUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`))
	return authUser
}

func (suite *AuthAssertExecutorTestSuite) setupGetEntityReference(entityType, ouID string) {
	entityRef := &providers.EntityReference{
		EntityID:   "user-123",
		EntityType: entityType,
		OUID:       ouID,
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, entityRef, (*tidcommon.ServiceError)(nil))
}

func (suite *AuthAssertExecutorTestSuite) setupGetUserAttributesEmpty() {
	suite.mockAuthnProvider.On("GetUserAttributes", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{},
			(*providers.AttributesResponse)(nil), (*tidcommon.ServiceError)(nil))
}

func (suite *AuthAssertExecutorTestSuite) setupGetUserAttributesWith(
	attrs map[string]*providers.AttributeResponse,
) {
	resp := &providers.AttributesResponse{
		Attributes: attrs,
	}
	suite.mockAuthnProvider.On("GetUserAttributes", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, resp, (*tidcommon.ServiceError)(nil))
}

func (suite *AuthAssertExecutorTestSuite) TestNewAuthAssertExecutor() {
	assert.NotNil(suite.T(), suite.executor)
	assert.NotNil(suite.T(), suite.executor.jwtService)
	assert.NotNil(suite.T(), suite.executor.authnProvider)
	assert.NotNil(suite.T(), suite.executor.entityProvider)
	assert.NotNil(suite.T(), suite.executor.authAssertGenerator)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_UserAuthenticated_Success() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"node1": {
				ExecutorName: ExecutorNameCredentialsAuth,
				ExecutorType: providers.ExecutorTypeAuthentication,
				Status:       providers.FlowStatusComplete,
				Step:         1,
				EndTime:      1234567890,
			},
		},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"userType", "ouId"},
				},
			},
		},
	}

	suite.setupGetEntityReference("INTERNAL", testAuthOUID)

	suite.setupGetUserAttributesEmpty()

	suite.mockAssertGenerator.On(
		"GenerateAssertion",
		mock.Anything,
		mock.MatchedBy(func(refs []authncm.AuthenticatorReference) bool {
			return len(refs) == 1 && refs[0].Authenticator == authncm.AuthenticatorCredentials
		})).Return(&authnassert.AssertionResult{
		Context: &authnassert.AssuranceContext{},
	}, nil)

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, testAuthOUID).
		Return(providers.OrganizationUnit{ID: testAuthOUID}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "jwt-token", resp.Assertion)
	suite.mockAssertGenerator.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_UserNotAuthenticated() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		FlowType:    providers.FlowTypeAuthentication,
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrUserNotAuthenticated.Error.DefaultValue, resp.Error.Error.DefaultValue)
}

// A provider rejecting the entity-reference fetch as a client error is the identity naming no local
// user, which is the caller's input. It has to reach the flow as its own client error: wrapping it
// in a plain error loses the classification and the whole execution answers 500.
func (suite *AuthAssertExecutorTestSuite) TestExecute_EntityReferenceClientErrorFailsAsClientError() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.EntityReference)(nil),
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1009"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err, "a client error must not escape as an executor fault")
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrFailedToIdentifyEntity.Code, resp.Error.Code)
	assert.Equal(suite.T(), tidcommon.ClientErrorType, resp.Error.Type)
}

// A server error on the same fetch stays a server error: the execution collapsing to 500 is correct
// there, and the classification is what tells the two apart.
func (suite *AuthAssertExecutorTestSuite) TestExecute_EntityReferenceServerErrorStaysAFault() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.EntityReference)(nil),
			&tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "AUTHN-MGR-5000"})

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
}

// The attribute fetch on the same path had the same collapse, so it carries its own client error too.
func (suite *AuthAssertExecutorTestSuite) TestExecute_UserAttributesClientErrorFailsAsClientError() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.mockAuthnProvider.On("GetUserAttributes", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.AttributesResponse)(nil),
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1009"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrAttributeRetrievalFailed.Code, resp.Error.Code)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAuthorizedPermissions() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			"authorized_permissions": "read:documents write:documents",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			perms, ok := claims["authorized_permissions"]
			return ok && perms == "read:documents write:documents"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "jwt-token", resp.Assertion)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_CarriesExecutionIDAsCorrelationID() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimCorrelationID] == "flow-123"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The assertion's sub is the token subject, which an application can map to an attribute such as an
// email address. sub_id and sub_type carry the entity's own identity beside it, so token issuance
// can report an opaque subject rather than the mapped attribute.
func (suite *AuthAssertExecutorTestSuite) TestExecute_CarriesSubjectIdentityBesideAMappedSubject() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				SubjectAttribute: map[string]string{"Person": "email"},
			},
		},
	}

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{
			EntityID:       testUserID,
			EntityType:     "Person",
			EntityCategory: string(providers.EntityCategoryUser),
		}, (*tidcommon.ServiceError)(nil))
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: "alice@example.com"},
	})

	// The token subject is the mapped attribute, while sub_id stays the resource ID.
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "alice@example.com", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimSubjectID] == testUserID &&
				claims[oauth2const.ClaimSubjectType] == string(providers.EntityCategoryUser)
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// App Native flows embed the subject's attributes in the assertion. A schema attribute named after a
// server-derived claim must not replace it: the replaced sub_id would reach the authorization code
// and be reported as the event's subject, which is the disclosure the claim exists to avoid.
func (suite *AuthAssertExecutorTestSuite) TestExecute_AttributeCannotOverwriteSubjectIdentityClaims() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
		// No cache TTL puts the executor on the App Native path, which merges the resolved attributes
		// straight into the assertion claims. The attribute must also be requested, or it is filtered
		// out before the merge and the collision never arises.
		RuntimeData: map[string]string{
			common.RuntimeKeyRequiredEssentialAttributes: oauth2const.ClaimSubjectID,
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		oauth2const.ClaimSubjectID: {Value: "attacker-supplied"},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimSubjectID] == testUserID
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithUserAttributes() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email", "phone"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
		"phone": {Value: "1234567890"},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["email"] == testEmail && claims["phone"] == "1234567890"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_JWTGenerationFails() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return("", int64(0), &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "JWT_GENERATION_FAILED",
		Error: tidcommon.I18nMessage{
			Key: "error.test.jwt_generation_failed", DefaultValue: "JWT generation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_generate_jwt_token", DefaultValue: "Failed to generate JWT token",
		},
	})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to generate JWT token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_AssertionGenerationFails_ServerError() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{
			"node1": {
				ExecutorName: ExecutorNameCredentialsAuth,
				ExecutorType: providers.ExecutorTypeAuthentication,
				Status:       providers.FlowStatusComplete,
				Step:         1,
			},
		},
		Application: providers.Application{},
	}

	// The subject is resolved before the assertion is generated.
	suite.setupGetEntityReference("", "")
	suite.mockAssertGenerator.On("GenerateAssertion", mock.Anything, mock.Anything).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Error: tidcommon.I18nMessage{Key: "error.test.internal_error", DefaultValue: "internal error"},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	suite.mockAssertGenerator.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExtractAuthenticatorReferences() {
	history := map[string]*providers.NodeExecutionRecord{
		"node1": {
			ExecutorName: ExecutorNameCredentialsAuth,
			ExecutorType: providers.ExecutorTypeAuthentication,
			Status:       providers.FlowStatusComplete,
			Step:         3,
			EndTime:      1000,
		},
		"node2": {
			ExecutorName: ExecutorNameOTPExecutor,
			ExecutorType: providers.ExecutorTypeAuthentication,
			Status:       providers.FlowStatusComplete,
			Step:         1,
			EndTime:      2000,
		},
		"node3": {
			ExecutorName: ExecutorNameProvisioning,
			ExecutorType: providers.ExecutorTypeRegistration,
			Status:       providers.FlowStatusComplete,
			Step:         2,
		},
		"node4": {
			ExecutorName: ExecutorNameOAuth,
			ExecutorType: providers.ExecutorTypeAuthentication,
			Status:       providers.FlowStatusError,
			Step:         4,
		},
	}

	refs := suite.executor.extractAuthenticatorReferences(history, nil)

	assert.Len(suite.T(), refs, 2)
	assert.Equal(suite.T(), authncm.AuthenticatorOTP, refs[0].Authenticator)
	assert.Equal(suite.T(), 1, refs[0].Step)
	assert.Equal(suite.T(), authncm.AuthenticatorCredentials, refs[1].Authenticator)
	assert.Equal(suite.T(), 2, refs[1].Step)
}

func (suite *AuthAssertExecutorTestSuite) TestExtractAuthenticatorReferences_EmptyHistory() {
	history := map[string]*providers.NodeExecutionRecord{}

	refs := suite.executor.extractAuthenticatorReferences(history, nil)

	assert.Empty(suite.T(), refs)
}

func (suite *AuthAssertExecutorTestSuite) TestExtractAuthenticatorReferences_UnknownExecutor() {
	history := map[string]*providers.NodeExecutionRecord{
		"node1": {
			ExecutorName: "UnknownExecutor",
			ExecutorType: providers.ExecutorTypeAuthentication,
			Status:       providers.FlowStatusComplete,
			Step:         1,
		},
	}

	refs := suite.executor.extractAuthenticatorReferences(history, nil)

	assert.Empty(suite.T(), refs)
}

func (suite *AuthAssertExecutorTestSuite) TestExtractAuthenticatorReferences_OTPGenerateVerifyMode() {
	history := map[string]*providers.NodeExecutionRecord{
		"otp_generate_node": {
			ExecutorName: ExecutorNameOTPExecutor,
			ExecutorType: providers.ExecutorTypeAuthentication,
			ExecutorMode: ExecutorModeGenerate,
			Status:       providers.FlowStatusComplete,
			Step:         1,
			EndTime:      1000,
		},
		"otp_verify_node": {
			ExecutorName: ExecutorNameOTPExecutor,
			ExecutorType: providers.ExecutorTypeAuthentication,
			ExecutorMode: ExecutorModeVerify,
			Status:       providers.FlowStatusComplete,
			Step:         2,
			EndTime:      2000,
		},
	}

	refs := suite.executor.extractAuthenticatorReferences(history, nil)

	// Should only have one OTP authenticator reference, not two
	assert.Len(suite.T(), refs, 1)
	assert.Equal(suite.T(), authncm.AuthenticatorOTP, refs[0].Authenticator)
	assert.Equal(suite.T(), 1, refs[0].Step)
}

// A step a non-candidate passed during linking verification is not a factor.
func (suite *AuthAssertExecutorTestSuite) TestExtractAuthenticatorReferences_VoidedAttemptIsNotAFactor() {
	history := map[string]*providers.NodeExecutionRecord{
		"password": completedAuthRecord(ExecutorNameCredentialsAuth, 1),
		"otp":      completedAuthRecord(ExecutorNameOTPExecutor, 1),
	}

	refs := suite.executor.extractAuthenticatorReferences(history, map[string]int{"password": 1})
	suite.Len(refs, 1)
	suite.Equal(authncm.AuthenticatorOTP, refs[0].Authenticator)
}

func (suite *AuthAssertExecutorTestSuite) TestExtractAuthenticatorReferences_TOTPChallengeIsNotAFactor() {
	challenge := &providers.NodeExecutionRecord{
		ExecutorName: ExecutorNameTOTPAuth,
		ExecutorType: providers.ExecutorTypeAuthentication,
		ExecutorMode: ExecutorModeChallenge,
		Status:       providers.FlowStatusComplete,
		Step:         2,
		EndTime:      2000,
	}
	password := &providers.NodeExecutionRecord{
		ExecutorName: ExecutorNameCredentialsAuth,
		ExecutorType: providers.ExecutorTypeAuthentication,
		Status:       providers.FlowStatusComplete,
		Step:         1,
		EndTime:      1000,
	}

	refs := suite.executor.extractAuthenticatorReferences(map[string]*providers.NodeExecutionRecord{
		"password": password, "totp_challenge": challenge,
	}, nil)
	suite.Len(refs, 1)
	suite.Equal(authncm.AuthenticatorCredentials, refs[0].Authenticator)

	for _, mode := range []string{ExecutorModeVerify, ExecutorModeRegister} {
		refs = suite.executor.extractAuthenticatorReferences(map[string]*providers.NodeExecutionRecord{
			"password": password, "totp_challenge": challenge,
			"totp_" + mode: {
				ExecutorName: ExecutorNameTOTPAuth,
				ExecutorType: providers.ExecutorTypeAuthentication,
				ExecutorMode: mode,
				Status:       providers.FlowStatusComplete,
				Step:         3,
				EndTime:      3000,
			},
		}, nil)
		suite.Len(refs, 2, mode)
		suite.Equal(authncm.AuthenticatorTOTP, refs[1].Authenticator, mode)
		suite.Equal(int64(3000), refs[1].Timestamp, mode)
	}
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_OUClaims_BoundaryVsUnbounded() {
	tests := []struct {
		name      string
		ctx       context.Context
		decidedOU string
		wantOU    string
		wantName  string
	}{
		{"unbounded uses the user's own OU", context.Background(), "", "ou-own", "Own"},
		{"bounded uses the decided OU", authnprovidercm.WithSignInBoundary(context.Background(),
			authnprovidercm.SignInBoundary{OUID: "ou-decided", ApplicationID: "app-1"}), "ou-decided",
			"ou-decided", "Decided"},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			ctx := &providers.NodeContext{
				Context:          tt.ctx,
				ExecutionID:      "flow-123",
				EntityID:         "app-123",
				FlowType:         providers.FlowTypeAuthentication,
				AuthUser:         newTestAuthenticatedAuthUser(),
				RuntimeData:      map[string]string{},
				ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
				Application: providers.Application{
					InboundAuthProfile: providers.InboundAuthProfile{
						Assertion: &inboundmodel.AssertionConfig{
							UserAttributes: []string{oauth2const.ClaimOUID, oauth2const.ClaimOUName,
								oauth2const.ClaimOUHandle},
						},
					},
				},
			}

			if tt.decidedOU != "" {
				ctx.RuntimeData[common.RuntimeKeyOUID] = tt.decidedOU
				suite.mockOUService.On("IsEligibleOU", mock.Anything, tt.decidedOU).Return(true, nil).Once()
			}
			suite.setupGetEntityReference("EXTERNAL", "ou-own")
			suite.setupGetUserAttributesEmpty()
			suite.mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-own").
				Return(providers.OrganizationUnit{ID: "ou-own", Name: "Own", Handle: "own"}, nil).Maybe()
			suite.mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-decided").
				Return(providers.OrganizationUnit{ID: "ou-decided", Name: "Decided", Handle: "decided"}, nil).Maybe()
			suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
				mock.MatchedBy(func(claims map[string]interface{}) bool {
					return claims[oauth2const.ClaimOUID] == tt.wantOU &&
						claims[oauth2const.ClaimOUName] == tt.wantName &&
						claims[oauth2const.ClaimOUHandle] == strings.ToLower(tt.wantName)
				}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

			resp, err := suite.executor.Execute(ctx)

			suite.NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.mockJWTService.AssertExpectations(suite.T())
		})
	}
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithUserTypeAndOU() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"userType", "ouId"},
				},
			},
		},
	}

	suite.setupGetEntityReference("EXTERNAL", "ou-456")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimUserType] == "EXTERNAL" && claims[oauth2const.ClaimOUID] == "ou-456"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-456").
		Return(providers.OrganizationUnit{ID: "ou-456"}, nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithCustomTokenConfig() {
	// App-level assertion config (validity period only — issuer defaults inside the JWT service)
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					ValidityPeriod: 7200,
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", "", int64(7200),
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(7200), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithOUNameAndHandle() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"ouId", "ouName", "ouHandle"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", testAssertOUID)
	suite.setupGetUserAttributesEmpty()

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, testAssertOUID).Return(providers.OrganizationUnit{
		ID:     testAssertOUID,
		Name:   "Engineering",
		Handle: "eng",
	}, nil)

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimOUID] == testAssertOUID &&
				claims[oauth2const.ClaimOUName] == "Engineering" &&
				claims[oauth2const.ClaimOUHandle] == "eng"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "jwt-token", resp.Assertion)
	suite.mockOUService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_AppendUserDetailsToClaimsFails() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email"},
				},
			},
		},
	}

	// Test case: GetEntityReference returns server error
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.EntityReference)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "ENTITY_REF_FAILED",
			Error: tidcommon.I18nMessage{
				Key: "error.test.entity_ref_failed", DefaultValue: "entity ref failed",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.something_went_wrong", DefaultValue: "something went wrong",
			},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "something went wrong while fetching entity references")
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_AppendOUDetailsToClaimsFails() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.ClaimOUID},
				},
			},
		},
	}

	suite.setupGetEntityReference("", testAuthOUID)
	suite.setupGetUserAttributesEmpty()

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, testAuthOUID).
		Return(providers.OrganizationUnit{}, &tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{Key: "error.test.ou_not_found", DefaultValue: "ou_not_found"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.organization_unit_not_found", DefaultValue: "organization unit not found",
			},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to fetch organization unit details")
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestAppendUserDetailsToClaims_GetUserAttributesFails() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email", "phone"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.mockAuthnProvider.On("GetUserAttributes", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.AttributesResponse)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "ATTRIBUTES_FETCH_FAILED",
			Error: tidcommon.I18nMessage{
				Key: "error.test.failed_to_fetch_attributes", DefaultValue: "failed to fetch attributes",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.something_went_wrong", DefaultValue: "something went wrong",
			},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "something went wrong while fetching user attributes")
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestAppendOUDetailsToClaims_GetOrganizationUnitFails() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.ClaimOUID},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "ou-invalid")
	suite.setupGetUserAttributesEmpty()

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-invalid").
		Return(providers.OrganizationUnit{}, &tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{Key: "error.test.ou_not_found", DefaultValue: "ou_not_found"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.organization_unit_does_not_exist", DefaultValue: "organization unit does not exist",
			},
		})

	_, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to fetch organization unit details")
	assert.Contains(suite.T(), err.Error(), "organization unit does not exist")
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithConfiguredUserAttributes() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			// Token config with user attributes configured
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email", "username", "given_name"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email":      {Value: testEmail},
		"username":   {Value: "testuser"},
		"given_name": {Value: testNameValue},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// Should contain the configured user attributes from the authn provider
			hasEmail := claims["email"] == testEmail
			hasUsername := claims["username"] == "testuser"
			hasFirstName := claims["given_name"] == testNameValue
			return hasEmail && hasUsername && hasFirstName
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithGroups() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.UserAttributeGroups},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	userGroups := []providers.EntityGroup{
		{Name: "admin"},
		{Name: "developer"},
		{Name: "viewer"},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return(userGroups, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// Should contain groups claim
			groups, ok := claims[oauth2const.UserAttributeGroups].([]string)
			if !ok {
				return false
			}
			return len(groups) == 3 && groups[0] == "admin" && groups[1] == "developer" && groups[2] == "viewer"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithGroups_EmptyGroups() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.UserAttributeGroups},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return([]providers.EntityGroup{}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// Should NOT contain groups claim when groups list is empty
			_, ok := claims[oauth2const.UserAttributeGroups]
			return !ok
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithGroups_GetUserGroupsFails() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.UserAttributeGroups},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").Return(
		nil, &entityprovider.EntityProviderError{
			Message: "failed to fetch groups", Description: "database error",
		})

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
	assert.Contains(suite.T(), err.Error(), "something went wrong while fetching user groups")
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_EmptyConsentedAttributes() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{
			common.RuntimeKeyRequiredEssentialAttributes: "email name",
			common.RuntimeKeyConsentedAttributes:         "",
		},
	}

	result := suite.executor.getRequiredUserAttributes(ctx)

	assert.Empty(suite.T(), result)
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_ConsentedAttributesIntersectRequested() {
	suite.Run("runtime attributes", func() {
		ctx := &providers.NodeContext{
			Context:     context.Background(),
			ExecutionID: "flow-123",
			RuntimeData: map[string]string{
				common.RuntimeKeyRequiredEssentialAttributes: "email",
				common.RuntimeKeyRequiredOptionalAttributes:  "address name",
				common.RuntimeKeyConsentedAttributes:         "phone email name",
			},
		}

		result := suite.executor.getRequiredUserAttributes(ctx)

		suite.Equal([]string{"email", "name"}, result)
	})

	suite.Run("application assertion attributes", func() {
		assertionAttrs := []string{"email", "address"}
		ctx := &providers.NodeContext{
			Context:     context.Background(),
			ExecutionID: "flow-123",
			RuntimeData: map[string]string{
				common.RuntimeKeyConsentedAttributes: "email phone",
			},
			Application: providers.Application{
				InboundAuthProfile: providers.InboundAuthProfile{
					Assertion: &inboundmodel.AssertionConfig{UserAttributes: assertionAttrs},
				},
			},
		}

		result := suite.executor.getRequiredUserAttributes(ctx)

		suite.Equal([]string{"email"}, result)
		suite.Equal([]string{"email", "address"}, assertionAttrs)
	})
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_RuntimeEssentialOnly() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{
			common.RuntimeKeyRequiredEssentialAttributes: "email name",
		},
	}

	result := suite.executor.getRequiredUserAttributes(ctx)

	assert.Equal(suite.T(), []string{"email", "name"}, result)
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_RuntimeOptionalOnly() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{
			common.RuntimeKeyRequiredOptionalAttributes: "email phone",
		},
	}

	result := suite.executor.getRequiredUserAttributes(ctx)

	assert.Equal(suite.T(), []string{"email", "phone"}, result)
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_RuntimeEssentialAndOptional() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{
			common.RuntimeKeyRequiredEssentialAttributes: "email",
			common.RuntimeKeyRequiredOptionalAttributes:  "phone name",
		},
	}

	result := suite.executor.getRequiredUserAttributes(ctx)

	assert.Equal(suite.T(), []string{"email", "phone", "name"}, result)
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_FallbackToAssertion() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{UserAttributes: []string{"email", "phone"}},
			},
		},
	}

	result := suite.executor.getRequiredUserAttributes(ctx)

	assert.Equal(suite.T(), []string{"email", "phone"}, result)
}

func (suite *AuthAssertExecutorTestSuite) TestGetRequiredUserAttributes_NoRuntimeOrAssertion() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		RuntimeData: map[string]string{},
		Application: providers.Application{},
	}

	result := suite.executor.getRequiredUserAttributes(ctx)

	assert.Empty(suite.T(), result)
}

// ----- Execute with Consented Attributes in RuntimeData -----

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithConsentedAttributes_FiltersUserAttrs() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyConsentedAttributes: "email name",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email", "phone", "name"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
		"name":  {Value: testNameValue},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// Should only have email and name (consented), NOT phone
			_, hasPhone := claims["phone"]
			hasEmail := claims["email"] == testEmail
			hasName := claims["name"] == testNameValue
			return hasEmail && hasName && !hasPhone
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithEmptyConsentedAttributes() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyConsentedAttributes: "", // Consent ran but no attrs approved
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithoutConsentedAttributes() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		RuntimeData:      map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_CarriesGrantedAuthorizationDetails() {
	granted := `[{"id":"d-1","type":"payment_initiation","value":{"amount":10}}]`
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		RuntimeData:      map[string]string{common.RuntimeKeyConsentedAuthorizationDetails: granted},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			claim, ok := claims[oauth2const.ClaimGrantedAuthorizationDetails].(json.RawMessage)
			return ok && string(claim) == granted
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.True(suite.T(), reservedAssertionClaims[oauth2const.ClaimGrantedAuthorizationDetails],
		"an attribute must not replace the granted details")
}

// ----- Execute with Attribute Cache TTL in RuntimeData -----

// The cache entry records who the attributes belong to. A grant that later holds only the entry's id
// can then report the subject even when the token's sub is a mapped attribute, which is the only
// server-side record of the resource ID once the token carries none.
func (suite *AuthAssertExecutorTestSuite) TestExecute_AttributeCacheRecordsTheSubjectIdentity() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
		},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{UserAttributes: []string{"email"}},
			},
		},
	}

	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{
			EntityID:       testUserID,
			EntityCategory: "user",
			EntityType:     "Person",
		}, (*tidcommon.ServiceError)(nil))
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
	})

	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
		mock.MatchedBy(func(cache *attributecache.AttributeCache) bool {
			return cache.SubjectID == testUserID && cache.SubjectCategory == "user"
		})).Return(&attributecache.AttributeCache{ID: "cache-abc"}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_AttrsStoredInCacheNotJWT() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		SharedRuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email", "phone"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
		"phone": {Value: "1234567890"},
	})

	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
		mock.MatchedBy(func(cache *attributecache.AttributeCache) bool {
			return cache.TTLSeconds == 300 &&
				cache.Attributes["email"] == testEmail &&
				cache.Attributes["phone"] == "1234567890"
		})).Return(&attributecache.AttributeCache{ID: "cache-abc"}, nil)
	// In the OAuth cache path, only aci goes into the JWT; individual attrs go to cache.
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasEmail := claims["email"]
			_, hasPhone := claims["phone"]
			return claims["aci"] == "cache-abc" && !hasEmail && !hasPhone
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_NilUserAttributes_NoAttrsCopied() {
	// Use runtime essential attributes so resolvedAttributes is non-empty and cache is created,
	// but Assertion.UserAttributes is nil so no individual attrs should be copied to JWT.
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
			common.RuntimeKeyRequiredEssentialAttributes:   "email",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: nil,
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
	})

	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything, mock.Anything).
		Return(&attributecache.AttributeCache{ID: "cache-xyz"}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// aci present, but no individual attribute claims
			_, hasEmail := claims["email"]
			return claims["aci"] == "cache-xyz" && !hasEmail
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_OnlyResolvedAttrsStoredInCache() {
	// resolved attributes only contain "email"; "phone" is configured but not found in authn provider
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "600",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{"email", "phone"},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
	})

	// Cache should only contain resolved attrs (email, not phone)
	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
		mock.MatchedBy(func(cache *attributecache.AttributeCache) bool {
			_, hasPhone := cache.Attributes["phone"]
			return cache.Attributes["email"] == testEmail && !hasPhone
		})).Return(&attributecache.AttributeCache{ID: "cache-def"}, nil)
	// JWT should only contain aci, not individual attrs
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasEmail := claims["email"]
			_, hasPhone := claims["phone"]
			return claims["aci"] == "cache-def" && !hasEmail && !hasPhone
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_NilAssertion_NoAttrsCopied() {
	// Use runtime essential attributes so resolvedAttributes is non-empty and cache is created,
	// but Assertion is nil so no individual attrs should be copied to JWT.
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
			common.RuntimeKeyRequiredEssentialAttributes:   "email",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: nil,
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
	})

	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything, mock.Anything).
		Return(&attributecache.AttributeCache{ID: "cache-nil"}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasEmail := claims["email"]
			return claims["aci"] == "cache-nil" && !hasEmail
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ----- resolveUserAttributes: groups, userType, OU handling -----

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithGroups() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	userGroups := []providers.EntityGroup{
		{Name: "admin"},
		{Name: "developer"},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return(userGroups, nil)

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.UserAttributeGroups},
		nil, "user-123", "", "", "")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	groups, ok := attrs[oauth2const.UserAttributeGroups].([]string)
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), []string{"admin", "developer"}, groups)
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

// The role service narrows the roles to the boundary's organization unit itself, so the executor passes
// no assignment OU and the decided OU still reaches the service on the context.
func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_Roles_DecidedOUReachesTheServiceOnTheContext() {
	boundaryCtx := authnprovidercm.WithSignInBoundary(context.Background(),
		authnprovidercm.SignInBoundary{OUID: "ou-decided", ApplicationID: "app-1"})
	ctx := &providers.NodeContext{ExecutionID: "flow-123", Context: boundaryCtx, RuntimeData: map[string]string{}}
	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return([]providers.EntityGroup{{ID: "group-1", Name: "admin"}}, nil)
	suite.mockRoleService.On("GetUserRoles", mock.MatchedBy(func(c context.Context) bool {
		boundary, bounded := authnprovidercm.SignInBoundaryFrom(c)
		return bounded && boundary.OUID == "ou-decided"
	}), "user-123", []string{"group-1"}, "").Return([]string{"editor"}, nil)

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.UserAttributeRoles},
		nil, "user-123", "", "", "")

	suite.NoError(err)
	suite.Equal([]string{"editor"}, attrs[oauth2const.UserAttributeRoles])
	suite.mockRoleService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithGroups_FetchError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return(nil, &entityprovider.EntityProviderError{Message: "groups_fetch_failed", Description: "database error"})

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.UserAttributeGroups},
		nil, "user-123", "", "", "")

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), attrs)
	assert.Contains(suite.T(), err.Error(), "something went wrong while fetching user groups")
	suite.mockEntityProvider.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithGroups_EmptyUserID_GroupsSkipped() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.UserAttributeGroups},
		nil, "", "", "", "")

	assert.NoError(suite.T(), err)
	// Groups attribute should not be present when UserID is empty
	_, hasGroups := attrs[oauth2const.UserAttributeGroups]
	assert.False(suite.T(), hasGroups)
	suite.mockEntityProvider.AssertNotCalled(suite.T(), "GetTransitiveEntityGroups")
}

// A linked sign-in resolves to a local user, so the stored profile wins over a conflicting claim from
// the identity provider. The claim still fills an attribute the profile does not hold.
func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_StoredProfileWinsOverExternalClaim() {
	execResp := &providers.ExecutorResponse{}
	connection := &providers.IDPDTO{ID: "idp-a"}
	suite.Require().NoError(setExternalIdentity(execResp, connection, "sub-1", map[string]interface{}{
		"email":   "alice.personal@gmail.com",
		"picture": "https://example.com/alice.png",
	}))
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: execResp.RuntimeData,
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{"email", "picture"},
		map[string]interface{}{"email": "alice@corp.com"}, "user-123", "", "", "")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "alice@corp.com", attrs["email"])
	assert.Equal(suite.T(), "https://example.com/alice.png", attrs["picture"])
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_ExtensionAnswerDoesNotReplaceProfile() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{
			"extension.pin_check.email": "mallory@example.com",
			"extension.pin_check.pin":   "1234",
		},
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{"email", "pin"},
		map[string]interface{}{"email": "alice@corp.com"}, "user-123", "", "", "")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), map[string]interface{}{"email": "alice@corp.com"}, attrs)
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithUserType() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.ClaimUserType},
		nil, "user-123", "", "INTERNAL", "")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	assert.Equal(suite.T(), "INTERNAL", attrs[oauth2const.ClaimUserType])
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_UserType_EmitsDisplayName() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	suite.mockEntityTypeService.On("GetEntityTypeByHandle",
		mock.Anything, entitytype.TypeCategoryUser, "retail-customer").
		Return(&entitytype.EntityType{Handle: "retail-customer", DisplayName: "Retail Customer"}, nil)

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.ClaimUserType},
		nil, "user-123", string(providers.EntityCategoryUser), "retail-customer", "")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	assert.Equal(suite.T(), "Retail Customer", attrs[oauth2const.ClaimUserType])
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_UserTypeHandleAndName_Separately() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	suite.mockEntityTypeService.On("GetEntityTypeByHandle",
		mock.Anything, entitytype.TypeCategoryUser, "retail-customer").
		Return(&entitytype.EntityType{Handle: "retail-customer", DisplayName: "Retail Customer"}, nil)

	attrs, err := suite.executor.resolveUserAttributes(ctx,
		[]string{oauth2const.ClaimUserTypeHandle, oauth2const.ClaimUserTypeName},
		nil, "user-123", string(providers.EntityCategoryUser), "retail-customer", "")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	assert.Equal(suite.T(), "retail-customer", attrs[oauth2const.ClaimUserTypeHandle])
	assert.Equal(suite.T(), "Retail Customer", attrs[oauth2const.ClaimUserTypeName])
	_, hasLegacy := attrs[oauth2const.ClaimUserType]
	assert.False(suite.T(), hasLegacy, "legacy userType claim is not emitted when not configured")
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_UserType_LookupFailure_ReturnsError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything, entitytype.TypeCategoryUser, "person").
		Return((*entitytype.EntityType)(nil), &tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{DefaultValue: "not found"},
		})

	configured := []string{
		oauth2const.ClaimUserType,
		oauth2const.ClaimUserTypeHandle,
		oauth2const.ClaimUserTypeName,
	}
	attrs, err := suite.executor.resolveUserAttributes(ctx, configured,
		nil, "user-123", string(providers.EntityCategoryUser), "person", "")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to fetch entity type details for handle person")
	assert.Nil(suite.T(), attrs)
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_UserTypeHandleOnly_SkipsLookup() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.ClaimUserTypeHandle},
		nil, "user-123", string(providers.EntityCategoryUser), "person", "")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "person", attrs[oauth2const.ClaimUserTypeHandle])
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeByHandle",
		mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithEmptyUserType_NotAdded() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.ClaimUserType},
		nil, "user-123", "", "", "")

	assert.NoError(suite.T(), err)
	_, hasUserType := attrs[oauth2const.ClaimUserType]
	assert.False(suite.T(), hasUserType)
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithOUDetails() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, testAuthOUID).
		Return(providers.OrganizationUnit{ID: testAuthOUID, Name: "Engineering", Handle: "eng"}, nil)

	attrs, err := suite.executor.resolveUserAttributes(ctx,
		[]string{oauth2const.ClaimOUID, oauth2const.ClaimOUName, oauth2const.ClaimOUHandle},
		nil, "user-123", "", "", testAuthOUID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	assert.Equal(suite.T(), testAuthOUID, attrs[oauth2const.ClaimOUID])
	assert.Equal(suite.T(), "Engineering", attrs[oauth2const.ClaimOUName])
	assert.Equal(suite.T(), "eng", attrs[oauth2const.ClaimOUHandle])
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithOUDetails_FetchError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, "ou-invalid").
		Return(providers.OrganizationUnit{}, &tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{Key: "error.test.ou_not_found", DefaultValue: "ou_not_found"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.organization_unit_not_found", DefaultValue: "organization unit not found",
			},
		})

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.ClaimOUID},
		nil, "user-123", "", "", "ou-invalid")

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), attrs)
	assert.Contains(suite.T(), err.Error(), "failed to fetch organization unit details")
	suite.mockOUService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_WithOUDetails_EmptyOUID_OUDetailsSkipped() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.ClaimOUID},
		nil, "user-123", "", "", "")

	assert.NoError(suite.T(), err)
	_, hasOUID := attrs[oauth2const.ClaimOUID]
	assert.False(suite.T(), hasOUID)
	suite.mockOUService.AssertNotCalled(suite.T(), "GetOrganizationUnit")
}

// TestResolveUserAttributes_RawJWT_BypassesRequestedAttributesAllowList verifies that an opaque
// JWT/JWE returned by the identity system (the `_jwt` pseudo-claim) is passed through as the sole
// result, even though it is never itself a requested attribute and requestedAttributes is empty.
func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_RawJWT_BypassesRequestedAttributesAllowList() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}

	fetchedAttributes := map[string]interface{}{
		providers.RawJWTAttributeKey: "header.payload.signature",
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, nil, fetchedAttributes, "user-123", "", "", "")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), map[string]interface{}{
		providers.RawJWTAttributeKey: "header.payload.signature",
	}, attrs)
}

// ----- Execute with Attribute Cache: groups/userType/OU now go into cache -----

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_GroupsIncludedInCache() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.UserAttributeGroups},
				},
			},
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	userGroups := []providers.EntityGroup{
		{Name: "admin"},
		{Name: "developer"},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return(userGroups, nil)
	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
		mock.MatchedBy(func(cache *attributecache.AttributeCache) bool {
			groups, ok := cache.Attributes[oauth2const.UserAttributeGroups].([]string)
			return ok && len(groups) == 2
		})).Return(&attributecache.AttributeCache{ID: "cache-groups"}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasGroups := claims[oauth2const.UserAttributeGroups]
			return claims["aci"] == "cache-groups" && !hasGroups
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockEntityProvider.AssertExpectations(suite.T())
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_UserTypeIncludedInCache() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.ClaimUserType},
				},
			},
		},
	}

	suite.setupGetEntityReference("EXTERNAL", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
		mock.MatchedBy(func(cache *attributecache.AttributeCache) bool {
			return cache.Attributes[oauth2const.ClaimUserType] == "EXTERNAL"
		})).Return(&attributecache.AttributeCache{ID: "cache-usertype"}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasUserType := claims[oauth2const.ClaimUserType]
			return claims["aci"] == "cache-usertype" && !hasUserType
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_OUDetailsIncludedInCache() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{
					UserAttributes: []string{oauth2const.ClaimOUID, oauth2const.ClaimOUName},
				},
			},
		},
	}

	suite.setupGetEntityReference("", testAuthOUID)
	suite.setupGetUserAttributesEmpty()

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, testAuthOUID).
		Return(providers.OrganizationUnit{ID: testAuthOUID, Name: "Engineering"}, nil)
	suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
		mock.MatchedBy(func(cache *attributecache.AttributeCache) bool {
			return cache.Attributes[oauth2const.ClaimOUID] == testAuthOUID &&
				cache.Attributes[oauth2const.ClaimOUName] == "Engineering"
		})).Return(&attributecache.AttributeCache{ID: "cache-ou"}, nil)
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasOUID := claims[oauth2const.ClaimOUID]
			return claims["aci"] == "cache-ou" && !hasOUID
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockOUService.AssertExpectations(suite.T())
	suite.mockAttributeCacheSvc.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithRuntimeRequiredEssentialAndOptionalAttributes() {
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyRequiredEssentialAttributes: "email",
			common.RuntimeKeyRequiredOptionalAttributes:  "name",
		},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{UserAttributes: []string{"email", "phone", "name"}},
			},
		},
	}

	suite.setupGetEntityReference("", "")

	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail},
		"name":  {Value: testNameValue},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasPhone := claims["phone"]
			return claims["email"] == testEmail && claims["name"] == testNameValue && !hasPhone
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

// ----- resolvePermissionsForClaim -----

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_PrefersConsented() {
	ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
		common.RuntimeKeyConsentedPermissions: "booking:read",
		"authorized_permissions":              "booking:read booking:write",
		common.RuntimeKeyRequestedPermissions: "booking:read booking:write booking:cancel",
	}}
	permissions, err := suite.executor.resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	suite.Equal("booking:read", permissions)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_ConsentedEmptyStillPreferredOverAuthorized() {
	// Consent step ran but the user denied every permission. The empty value must be used so
	// the JWT does not leak authorized but not consented permissions.
	ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
		common.RuntimeKeyConsentedPermissions: "",
		"authorized_permissions":              "booking:read",
	}}
	permissions, err := suite.executor.resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	suite.Empty(permissions)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_ConsentedWithoutAuthorizedReturnsEmpty() {
	ctx := &providers.NodeContext{RuntimeData: map[string]string{
		common.RuntimeKeyConsentedPermissions: "booking:read",
	}}
	permissions, err := (&authAssertExecutor{}).resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	suite.Empty(permissions)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_FallsBackToAuthorized() {
	ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
		"authorized_permissions":              "booking:read",
		common.RuntimeKeyRequestedPermissions: "booking:read booking:write",
	}}
	permissions, err := suite.executor.resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	suite.Equal("booking:read", permissions)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_RequestedAloneNeverLeaksToClaim() {
	// Raw requested permissions must NEVER end up in the JWT claim without going through
	// the authz executor. Regression: when a user has no authorized permissions, an empty
	// claim must be emitted so token endpoint clears PermissionScopes correctly.
	ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
		common.RuntimeKeyRequestedPermissions: "booking:read booking:write",
	}}
	permissions, err := suite.executor.resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	suite.Empty(permissions)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_NoKeysReturnsEmpty() {
	ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{}}
	permissions, err := suite.executor.resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	suite.Empty(permissions)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_IntersectsConsentedWithAuthorized() {
	// Stale-permission scenario: the consent record has a permission ("write") the user no
	// longer holds in this session. The intersection must drop it from the JWT.
	ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
		common.RuntimeKeyConsentedPermissions: "read write cancel",
		"authorized_permissions":              "read cancel",
	}}
	got, err := suite.executor.resolvePermissionsForClaim(ctx)
	suite.NoError(err)
	assert.Equal(suite.T(), "read cancel", got)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_ResolvesPermissionHierarchyFromResourceServer() {
	ctx := &providers.NodeContext{
		Context: context.Background(), ExecutionID: "flow-123", EntityID: "app-123",
		FlowType: providers.FlowTypeAuthentication, AuthUser: newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{
			"authorized_permissions":              "reports:view invoices:view",
			common.RuntimeKeyConsentedPermissions: "reports",
			common.RuntimeKeyResourceServerID:     "api",
		},
	}
	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()
	suite.mockResourceService.On("GetResourceServer", mock.MatchedBy(security.IsRuntimeContext), "api").Return(
		&providers.ResourceServer{ID: "api", Delimiter: ":", HierarchicalPermissions: true}, nil).Once()
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["authorized_permissions"] == "reports:view"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil).Once()

	response, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Require().NotNil(response)
	suite.Equal(providers.ExecComplete, response.Status)
	suite.Equal("jwt-token", response.Assertion)
}

func (suite *AuthAssertExecutorTestSuite) TestResolvePermissionsForClaim_UsesResourceServerSettings() {
	for _, test := range []struct {
		name, authorized, consented, delimiter, expected string
		hierarchical                                     bool
	}{
		{"parent approval", "reports:view reports:export", "reports", ":", "reports:view reports:export", true},
		{"only approved branch", "reports:view invoices:view", "reports", ":", "reports:view", true},
		{"exact server", "reports:view", "reports", ":", "", false},
		{"exact approval", "reports:view", "reports:view", ":", "reports:view", false},
		{"custom delimiter", "reports/view reports:export", "reports", "/", "reports/view", true},
	} {
		suite.Run(test.name, func() {
			suite.mockResourceService.On("GetResourceServer", mock.Anything, "api").Return(
				&providers.ResourceServer{ID: "api", Delimiter: test.delimiter,
					HierarchicalPermissions: test.hierarchical}, nil).Once()
			ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
				"authorized_permissions":              test.authorized,
				common.RuntimeKeyConsentedPermissions: test.consented,
				common.RuntimeKeyResourceServerID:     "api",
			}}

			permissions, err := suite.executor.resolvePermissionsForClaim(ctx)

			suite.NoError(err)
			suite.Equal(test.expected, permissions)
		})
	}
}

func (suite *AuthAssertExecutorTestSuite) TestGenerateAuthAssertion_FailsOnPermissionMetadataError() {
	for _, test := range []struct {
		name            string
		svcErr          *tidcommon.ServiceError
		missingProvider bool
	}{
		{name: "read failure", svcErr: &tidcommon.InternalServerError},
		{name: "deleted server", svcErr: &tidcommon.ServiceError{Type: tidcommon.ClientErrorType}},
		{name: "missing server"},
		{name: "missing provider", missingProvider: true},
	} {
		suite.Run(test.name, func() {
			if test.missingProvider {
				suite.executor.resourceService = nil
			} else {
				suite.mockResourceService.On("GetResourceServer", mock.Anything, "api").
					Return((*providers.ResourceServer)(nil), test.svcErr).Once()
			}
			ctx := &providers.NodeContext{Context: context.Background(), RuntimeData: map[string]string{
				"authorized_permissions":              "reports:view",
				common.RuntimeKeyConsentedPermissions: "reports",
				common.RuntimeKeyResourceServerID:     "api",
			}}

			token, err := suite.executor.generateAuthAssertion(ctx, &providers.ExecutorResponse{},
				&providers.EntityReference{}, sessionBinding{}, suite.executor.logger)

			suite.Error(err)
			suite.Empty(token)
			suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWT", mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AuthAssertExecutorTestSuite) TestConsentedSubset_EmptyInputs() {
	assert.Equal(suite.T(), "", consentedSubset("", "a b", ""))
	assert.Equal(suite.T(), "", consentedSubset("a b", "", ""))
	assert.Equal(suite.T(), "", consentedSubset("", "", ""))
}

func (suite *AuthAssertExecutorTestSuite) TestConsentedSubset_PreservesOrderOfFirstArg() {
	assert.Equal(suite.T(), "c a", consentedSubset("c a b", "a c", ""))
}

func (suite *AuthAssertExecutorTestSuite) TestConsentedSubset_DropsDuplicates() {
	// Defensive dedup: if `a` has duplicates, each token appears at most once in the result.
	assert.Equal(suite.T(), "x y", consentedSubset("x y x y", "x y", ""))
}

func (suite *AuthAssertExecutorTestSuite) TestConsentedSubset_NoOverlap() {
	assert.Equal(suite.T(), "", consentedSubset("a b", "c d", ""))
}

func (suite *AuthAssertExecutorTestSuite) TestResolveSubject() {
	const defaultSub = "entity-123"
	tests := []struct {
		name     string
		mapping  map[string]string
		userType string
		attrs    map[string]interface{}
		want     string
	}{
		{"nil mapping", nil, "employee", map[string]interface{}{"email": "a@b.com"}, defaultSub},
		{"no mapping for user type", map[string]string{"customer": "email"}, "employee",
			map[string]interface{}{"email": "a@b.com"}, defaultSub},
		{"empty mapped attribute name", map[string]string{"employee": ""}, "employee",
			map[string]interface{}{"email": "a@b.com"}, defaultSub},
		{"mapped attribute missing from attrs", map[string]string{"employee": "email"}, "employee",
			map[string]interface{}{}, defaultSub},
		{"mapped attribute is non-string", map[string]string{"employee": "age"}, "employee",
			map[string]interface{}{"age": 42}, defaultSub},
		{"mapped attribute is empty string", map[string]string{"employee": "email"}, "employee",
			map[string]interface{}{"email": ""}, defaultSub},
		{"mapped attribute resolved", map[string]string{"employee": "email"}, "employee",
			map[string]interface{}{"email": "u@corp.com"}, "u@corp.com"},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, resolveSubject(tc.mapping, tc.userType, tc.attrs, defaultSub))
		})
	}
}

// TestExecute_ResolvesMappedSubjectFromUnreleasedAttribute verifies resolve-then-drop: the mapped
// attribute is fetched and used as the assertion subject even though it is not released to the
// client, and it does not leak into the assertion claims.
func (suite *AuthAssertExecutorTestSuite) TestExecute_ResolvesMappedSubjectFromUnreleasedAttribute() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		NodeProperties:   map[string]interface{}{},
		RuntimeData:      map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				// external_id is mapped as the subject but NOT released via UserAttributes.
				SubjectAttribute: map[string]string{"INTERNAL": "external_id"},
				Assertion:        &inboundmodel.AssertionConfig{UserAttributes: []string{}},
			},
		},
	}

	suite.setupGetEntityReference("INTERNAL", testAuthOUID)
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"external_id": {Value: "ext-987"},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "ext-987", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, leaked := claims["external_id"]
			return !leaked
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), resp)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "jwt-token", resp.Assertion)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The Session node publishes the SSO session id on RuntimeData; the assertion carries it as the sid
// claim so the authorization code, and in turn the ID token, name the session for logout.
func (suite *AuthAssertExecutorTestSuite) TestExecute_CarriesSSOSessionIDAsSidClaim() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
		RuntimeData:      map[string]string{common.RuntimeKeySSOSessionID: "sess-1"},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimSessionID] == "sess-1"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A login that records no session, here with no session service wired, carries no sid at all rather than a
// synthesized one that no termination could ever reference.
func (suite *AuthAssertExecutorTestSuite) TestExecute_OmitsSidClaimWithoutSession() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, has := claims[oauth2const.ClaimSessionID]
			return !has
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A schema attribute named sid must not displace the session id: it would point the ID token, and any
// logout notification derived from it, at a session the grant does not belong to.
func (suite *AuthAssertExecutorTestSuite) TestExecute_AttributeCannotOverwriteSidClaim() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
		RuntimeData: map[string]string{
			common.RuntimeKeySSOSessionID:                "sess-1",
			common.RuntimeKeyRequiredEssentialAttributes: oauth2const.ClaimSessionID,
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		oauth2const.ClaimSessionID: {Value: "attacker-supplied"},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimSessionID] == "sess-1"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A schema attribute named tfid must not displace the token family, or ending the session would miss the grant.
func (suite *AuthAssertExecutorTestSuite) TestExecute_AttributeCannotOverwriteTokenFamilyClaim() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{},
		RuntimeData: map[string]string{
			common.RuntimeKeySSOSessionID:                "sess-1",
			common.RuntimeKeyTokenFamilyID:               "tfid-1",
			common.RuntimeKeyRequiredEssentialAttributes: oauth2const.ClaimTokenFamilyID,
		},
	}

	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		oauth2const.ClaimTokenFamilyID: {Value: "attacker-supplied"},
	})

	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[oauth2const.ClaimTokenFamilyID] == "tfid-1"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// newGovernedExecutor rebuilds the suite's executor over the governance provider.
func (suite *AuthAssertExecutorTestSuite) newGovernedExecutor(governance providers.IdentityGovernanceProvider) {
	suite.executor = newAuthAssertExecutor(suite.mockFlowFactory, suite.mockJWTService,
		suite.mockOUService, suite.mockAssertGenerator, suite.mockAuthnProvider,
		suite.mockEntityProvider, suite.mockAttributeCacheSvc, suite.mockRoleService, suite.mockGroupService,
		suite.mockEntityTypeService, suite.mockResourceService, newAccessGuard(governance), nil, false)
}

// governedAssertionContext is an authenticated assertion node context.
func governedAssertionContext() *providers.NodeContext {
	return &providers.NodeContext{
		ExecutionID: "flow-123",
		EntityID:    "app-123",
		Context:     context.Background(),
		AuthUser:    newTestAuthenticatedAuthUser(),
		RuntimeData: map[string]string{},
	}
}

// expectAssertedUser stubs the entity reference, attributes and JWT for a successful assertion of the
// test user.
func (suite *AuthAssertExecutorTestSuite) expectAssertedUser() {
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{
			EntityID: testUserID, EntityCategory: "user", EntityType: "Person",
		}, (*tidcommon.ServiceError)(nil)).Once()
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{})
	suite.mockJWTService.On("GenerateJWT", mock.Anything, testUserID, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)
}

// expectHeldUser stubs the entity reference of the test user for an assertion that is refused.
func (suite *AuthAssertExecutorTestSuite) expectHeldUser() {
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{
			EntityID: testUserID, EntityCategory: "user", EntityType: "Person",
		}, (*tidcommon.ServiceError)(nil))
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_RecordsAccessGrantedForTheAdmittedSubject() {
	governance := expectSignIn(suite.T(), testUserID, providers.AccessDecision{Admitted: true}, nil)
	governance.EXPECT().RecordLogin(mock.Anything, testUserID).Return(nil).Once()
	suite.newGovernedExecutor(governance)
	suite.expectAssertedUser()

	resp, err := suite.executor.Execute(governedAssertionContext())

	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	governance.AssertExpectations(suite.T())
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_WithoutGovernanceAsserts() {
	suite.newGovernedExecutor(nil)
	suite.expectAssertedUser()

	resp, err := suite.executor.Execute(governedAssertionContext())

	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "jwt-token", resp.Assertion)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_UnreadableAuthorityIsAServerFault() {
	governance := expectSignIn(suite.T(), testUserID, providers.AccessDecision{}, &tidcommon.InternalServerError)
	suite.newGovernedExecutor(governance)
	suite.expectHeldUser()

	_, err := suite.executor.Execute(governedAssertionContext())

	suite.Require().Error(err)
	governance.AssertNotCalled(suite.T(), "RecordLogin", mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_RefusesAHeldSubjectAndRecordsNothing() {
	for name, test := range map[string]struct {
		decision providers.AccessDecision
		want     string
	}{
		"no hold named": {providers.AccessDecision{}, ErrInvalidCredentials.Code},
		"lock":          {providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}, ErrAccountLocked.Code},
		"suspension": {providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended},
			ErrAccountSuspended.Code},
	} {
		suite.Run(name, func() {
			governance := expectSignIn(suite.T(), testUserID, test.decision, nil)
			suite.newGovernedExecutor(governance)
			suite.expectHeldUser()

			resp, err := suite.executor.Execute(governedAssertionContext())

			suite.Require().NoError(err)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			assert.Equal(suite.T(), test.want, resp.Error.Code)
			governance.AssertNotCalled(suite.T(), "RecordLogin", mock.Anything, mock.Anything)
		})
	}
}

// The assertion is never signed for an entity the governance provider was not asked about.
func (suite *AuthAssertExecutorTestSuite) TestExecute_UnresolvedEntityReferenceIsAFault() {
	for name, test := range map[string]struct {
		entityRef *providers.EntityReference
		svcErr    *tidcommon.ServiceError
	}{
		"server error":  {nil, &tidcommon.InternalServerError},
		"nil reference": {nil, nil},
	} {
		suite.Run(name, func() {
			governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
			suite.newGovernedExecutor(governance)
			suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
				Return(providers.AuthUser{}, test.entityRef, test.svcErr).Once()

			resp, err := suite.executor.Execute(governedAssertionContext())

			suite.Require().Error(err)
			assert.Nil(suite.T(), resp)
			governance.AssertNotCalled(suite.T(), "AdmitSignIn", mock.Anything, mock.Anything)
			suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWT", mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// boundedAssertionContext is a sign-in bounded to ouID for app-1 that has signed user-123 in, with ouID decided.
func boundedAssertionContext(ouID string) (*providers.NodeContext, authnprovidercm.SignInBoundary) {
	boundary := authnprovidercm.SignInBoundary{OUID: ouID, ApplicationID: "app-1", EntityID: "user-123"}
	return &providers.NodeContext{
		Context:          authnprovidercm.WithSignInBoundary(context.Background(), boundary),
		ExecutionID:      "flow-123",
		EntityID:         "app-1",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		RuntimeData:      map[string]string{common.RuntimeKeyOUID: ouID},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}, boundary
}

// inBoundary matches a context carrying exactly the given sign-in boundary.
func inBoundary(boundary authnprovidercm.SignInBoundary) any {
	return mock.MatchedBy(func(c context.Context) bool {
		b, ok := authnprovidercm.SignInBoundaryFrom(c)
		return ok && b == boundary
	})
}

// assertNoAssertionGenerated checks that no assertion was signed.
func (suite *AuthAssertExecutorTestSuite) assertNoAssertionGenerated() {
	suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWT", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_UnboundedSignInSkipsTheBoundaryCheck() {
	ctx := &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-1",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		RuntimeData:      map[string]string{},
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
	}
	suite.setupGetEntityReference("INTERNAL", testAuthOUID)
	suite.setupGetUserAttributesEmpty()
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("jwt-token", resp.Assertion)
	suite.mockOUService.AssertNotCalled(suite.T(), "IsEligibleOU", mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_BoundedSignInWithNoOUDecidedIsRefused() {
	ctx, _ := boundedAssertionContext("")
	suite.setupGetEntityReference("INTERNAL", testAuthOUID)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(&ErrOrganizationNotResolved, resp.Error)
	suite.Empty(resp.Assertion)
	suite.mockOUService.AssertNotCalled(suite.T(), "IsEligibleOU", mock.Anything, mock.Anything)
	suite.assertNoAssertionGenerated()
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_BoundedSignInInAnIneligibleOUIsRefused() {
	ctx, boundary := boundedAssertionContext(testAssertOUID)
	suite.setupGetEntityReference("INTERNAL", testAuthOUID)
	suite.mockOUService.On("IsEligibleOU", inBoundary(boundary), testAssertOUID).Return(false, nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(&ErrNoAccessToApplication, resp.Error)
	suite.Empty(resp.Assertion)
	suite.assertNoAssertionGenerated()
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_BoundedSignInInAnEligibleOUIsAsserted() {
	ctx, boundary := boundedAssertionContext(testAssertOUID)
	suite.setupGetEntityReference("INTERNAL", testAuthOUID)
	suite.setupGetUserAttributesEmpty()
	suite.mockOUService.On("IsEligibleOU", inBoundary(boundary), testAssertOUID).Return(true, nil).Once()
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Nil(resp.Error)
	suite.Equal("jwt-token", resp.Assertion)
}

// A failed eligibility check is a server fault, never a refusal or an assertion.
func (suite *AuthAssertExecutorTestSuite) TestExecute_BoundaryCheckFailureIsAFault() {
	ctx, _ := boundedAssertionContext(testAssertOUID)
	suite.setupGetEntityReference("INTERNAL", testAuthOUID)
	suite.mockOUService.On("IsEligibleOU", mock.Anything, testAssertOUID).
		Return(false, &tidcommon.InternalServerError).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().Error(err)
	suite.Nil(resp)
	suite.assertNoAssertionGenerated()
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_VerificationClaims() {
	contactSchema := []entitytype.AttributeInfo{
		{Attribute: "email", Type: "email"},
		{Attribute: "mobile", Type: "mobile"},
		{Attribute: "nickname", Type: "string"},
	}
	verifiedEmail := map[string]*providers.AttributeResponse{
		"email": {Value: testEmail,
			AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: true}},
		"mobile": {Value: "+94771234567",
			AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: false}},
		"nickname": {Value: "ally",
			AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: true}},
	}
	tests := []struct {
		name        string
		requested   []string
		runtimeData map[string]string
		schema      []entitytype.AttributeInfo
		fetched     map[string]*providers.AttributeResponse
		want        map[string]interface{}
		absent      []string
	}{
		{
			name:      "verified and unverified contacts",
			requested: []string{"email", "email_verified", "mobile", "mobile_verified"},
			schema:    contactSchema,
			fetched:   verifiedEmail,
			want:      map[string]interface{}{"email_verified": true, "mobile_verified": false},
		},
		{
			name:      "verified mobile",
			requested: []string{"mobile", "mobile_verified"},
			schema:    contactSchema,
			fetched: map[string]*providers.AttributeResponse{
				"mobile": {Value: "+94771234567",
					AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: true}},
			},
			want: map[string]interface{}{"mobile_verified": true},
		},
		{
			name:        "contact not released",
			requested:   []string{"mobile", "email_verified"},
			runtimeData: map[string]string{"email_verified": "true"},
			schema:      contactSchema,
			fetched:     verifiedEmail,
			absent:      []string{"email_verified"},
		},
		{
			name:      "not a contact",
			requested: []string{"nickname", "nickname_verified"},
			schema:    contactSchema,
			fetched:   verifiedEmail,
			absent:    []string{"nickname_verified"},
		},
		{
			name:        "released value differs from the verified one",
			requested:   []string{"email", "email_verified"},
			runtimeData: map[string]string{"email": "other@example.com"},
			schema:      contactSchema,
			fetched:     verifiedEmail,
			want:        map[string]interface{}{"email": "other@example.com", "email_verified": false},
		},
		{
			name:        "runtime data does not set the server claim",
			requested:   []string{"mobile", "mobile_verified"},
			runtimeData: map[string]string{"mobile_verified": "true"},
			schema:      contactSchema,
			fetched:     verifiedEmail,
			want:        map[string]interface{}{"mobile_verified": false},
		},
		{
			name:      "schema defines the claim",
			requested: []string{"email", "email_verified"},
			schema: append(slices.Clone(contactSchema),
				entitytype.AttributeInfo{Attribute: "email_verified", Type: "string"}),
			fetched: map[string]*providers.AttributeResponse{
				"email": {Value: testEmail,
					AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: true}},
				"email_verified": {Value: "false"},
			},
			want: map[string]interface{}{"email_verified": "false"},
		},
		{
			name:      "schema defines the claim without a stored value",
			requested: []string{"email", "email_verified"},
			schema: append(slices.Clone(contactSchema),
				entitytype.AttributeInfo{Attribute: "email_verified", Type: "boolean"}),
			fetched: verifiedEmail,
			absent:  []string{"email_verified"},
		},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			ctx := newVerificationClaimContext(tc.requested, tc.runtimeData)
			suite.setupUserEntityReference()
			suite.setupGetUserAttributesWith(tc.fetched)
			suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryUser, "person",
				entitytype.AttributeFilter{AllowNonCredential: true}).Return(tc.schema, nil).Once()
			var claims map[string]interface{}
			suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
				mock.MatchedBy(func(c map[string]interface{}) bool {
					claims = c
					return true
				}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			for name, value := range tc.want {
				suite.Equal(value, claims[name], name)
			}
			for _, name := range tc.absent {
				suite.NotContains(claims, name)
			}
		})
	}
}

// Session values win over the stored profile and keep their type, and the claim record is only the last
// fallback.
func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_SessionAttributesWin() {
	execResp := &providers.ExecutorResponse{}
	connection := &providers.IDPDTO{ID: "idp-a"}
	suite.Require().NoError(setExternalIdentity(execResp, connection, "sub-1", map[string]interface{}{
		"email": "claim@example.com", "nickname": "claimed",
	}))
	suite.Require().NoError(writeSessionValues(execResp, &authnprovidercm.SessionValues{
		Attributes: map[string]interface{}{
			"email": "alice.personal@gmail.com", "verified": true, "teams": []interface{}{"a", "b"},
		},
	}))
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: execResp.RuntimeData,
	}

	attrs, err := suite.executor.resolveUserAttributes(ctx, []string{"email", "phone", "verified", "teams", "nickname"},
		map[string]interface{}{"email": "alice@corp.com", "phone": "1234", "verified": false, "teams": []string{"c"}},
		"user-123", "", "", "")

	suite.Require().NoError(err)
	suite.Equal(map[string]interface{}{"email": "alice.personal@gmail.com", "phone": "1234", "verified": true,
		"teams": []interface{}{"a", "b"}, "nickname": "claimed"}, attrs)
}

// The authorization a federated sign-in grants for the session only is cached under the reserved key, so
// a refresh can re-check scopes against it. Session-only groups and roles are cached only when the
// sign-in kept them to the session, and mapped permissions always.
func (suite *AuthAssertExecutorTestSuite) TestExecute_WithAttributeCache_CachesSessionGrants() {
	permissions := `[{"type":"permission","resourceServerId":"rs-1","permission":"read"}]`
	tests := []struct {
		name        string
		sessionOnly bool
		expected    *attributecache.SessionGrants
	}{
		{"session only", true, &attributecache.SessionGrants{
			GroupIDs: []string{"group-mapped"}, RoleIDs: []string{"role-mapped"},
			Permissions: []providers.AuthorizationTarget{
				{Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: "read"}},
		}},
		{"stored", false, &attributecache.SessionGrants{
			GroupIDs: []string{},
			RoleIDs:  []string{},
			Permissions: []providers.AuthorizationTarget{
				{Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: "read"}},
		}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			runtimeData := map[string]string{
				common.RuntimeKeyUserAttributesCacheTTLSeconds: "300",
				common.RuntimeKeyMappedPermissions:             permissions,
			}
			if tc.sessionOnly {
				runtimeData[common.RuntimeKeySessionGroupIDs] = "group-mapped group-parent"
				runtimeData[common.RuntimeKeySessionDirectGroupIDs] = "group-mapped"
				runtimeData[common.RuntimeKeySessionRoleIDs] = "role-mapped"
			}
			ctx := &providers.NodeContext{
				ExecutionID:      "flow-123",
				EntityID:         "app-123",
				Context:          context.Background(),
				AuthUser:         newTestAuthenticatedAuthUser(),
				RuntimeData:      runtimeData,
				ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
				Application: providers.Application{
					InboundAuthProfile: providers.InboundAuthProfile{
						Assertion: &inboundmodel.AssertionConfig{},
					},
				},
			}
			suite.setupGetEntityReference("", "")
			suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{})

			var cached *attributecache.AttributeCache
			suite.mockAttributeCacheSvc.On("CreateAttributeCache", mock.Anything,
				mock.MatchedBy(func(c *attributecache.AttributeCache) bool {
					cached = c
					return true
				})).Return(&attributecache.AttributeCache{ID: "cache-xyz"}, nil)
			suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
				mock.MatchedBy(func(claims map[string]interface{}) bool {
					_, leaked := claims["__session_grants"]
					return claims["aci"] == "cache-xyz" && !leaked
				}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Empty(cached.Attributes)
			suite.Equal(tc.expected, cached.SessionGrants)
		})
	}
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_VerificationClaims_SchemaNotReadUnlessRequested() {
	ctx := newVerificationClaimContext([]string{"email"}, nil)
	suite.setupUserEntityReference()
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{"email": {Value: testEmail}})
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetAttributes", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

// An opaque JWT/JWE passes through as the whole payload, so no verification claim is added to it.
func (suite *AuthAssertExecutorTestSuite) TestExecute_VerificationClaims_NotAddedToARawJWT() {
	ctx := newVerificationClaimContext([]string{"email", "email_verified"}, nil)
	suite.setupUserEntityReference()
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		providers.RawJWTAttributeKey: {Value: "header.payload.signature"},
		"email": {Value: testEmail,
			AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: true}},
	})
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(c map[string]interface{}) bool {
			_, hasClaim := c["email_verified"]
			return c[providers.RawJWTAttributeKey] == "header.payload.signature" && !hasClaim
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetAttributes", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_VerificationClaims_NotForAgents() {
	ctx := newVerificationClaimContext([]string{"email", "email_verified"}, nil)
	suite.assertGenericVerificationName(ctx, string(providers.EntityCategoryAgent), "assistant")
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_VerificationClaims_WithoutEntityTypeService() {
	suite.executor.entityTypeService = nil
	ctx := newVerificationClaimContext([]string{"email", "email_verified"}, nil)
	suite.assertGenericVerificationName(ctx, string(providers.EntityCategoryUser), "person")
}

// assertGenericVerificationName checks that, without a server verification claim, email_verified
// resolves like any attribute: from runtime data, not from the provider's verification.
func (suite *AuthAssertExecutorTestSuite) assertGenericVerificationName(ctx *providers.NodeContext,
	category, entityType string) {
	ctx.RuntimeData = map[string]string{"email_verified": "from-flow"}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-123",
			EntityCategory: category, EntityType: entityType},
			(*tidcommon.ServiceError)(nil))
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{
		"email": {Value: testEmail, AssuranceMetadataResponse: &providers.AssuranceMetadataResponse{IsVerified: true}},
	})
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.MatchedBy(func(c map[string]interface{}) bool {
			return c["email_verified"] == "from-flow"
		}), mock.Anything, mock.Anything).Return("jwt-token", int64(3600), nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetAttributes", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_VerificationClaims_SchemaReadFails() {
	ctx := newVerificationClaimContext([]string{"email", "email_verified"}, nil)
	suite.setupUserEntityReference()
	suite.setupGetUserAttributesWith(map[string]*providers.AttributeResponse{"email": {Value: testEmail}})
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryUser, "person",
		mock.Anything).Return(nil, &tidcommon.InternalServerError).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.Error(err)
	suite.Nil(resp)
	suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWT", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// setupUserEntityReference resolves the authenticated user to a user of the person type.
func (suite *AuthAssertExecutorTestSuite) setupUserEntityReference() {
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-123",
			EntityCategory: string(providers.EntityCategoryUser), EntityType: "person"},
			(*tidcommon.ServiceError)(nil))
}

// newVerificationClaimContext builds an authentication context that releases the given attributes.
func newVerificationClaimContext(requested []string, runtimeData map[string]string) *providers.NodeContext {
	return &providers.NodeContext{
		Context:          context.Background(),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		RuntimeData:      runtimeData,
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application: providers.Application{
			InboundAuthProfile: providers.InboundAuthProfile{
				Assertion: &inboundmodel.AssertionConfig{UserAttributes: requested},
			},
		},
	}
}

// A permission the subject approved answers for the ones it carries, so a consent given at the
// resource is not undone by the token being issued for something beneath it.
func (suite *AuthAssertExecutorTestSuite) TestConsentedSubset_ConsentToAResourceCoversWhatIsBeneathIt() {
	assert.Equal(suite.T(), "reservations:create reservations:view",
		consentedSubset("reservations:create reservations:view", "reservations", ":"))
}

// Without a delimiter the comparison is exact, which is what a resource server whose permissions do
// not nest gets, and what a flow with no authorization step gets.
func (suite *AuthAssertExecutorTestSuite) TestConsentedSubset_ExactWithoutADelimiter() {
	assert.Equal(suite.T(), "", consentedSubset("reservations:create", "reservations", ""))
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_SessionOnlyAddsMappedGroupsAndRoles() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{
			common.RuntimeKeySessionGroupIDs: "stored-group mapped-group parent-group",
			common.RuntimeKeySessionRoleIDs:  "mapped-role deleted-role",
		},
	}
	storedGroups := []providers.EntityGroup{{ID: "stored-group", Name: "stored"}}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").Return(storedGroups, nil)
	suite.mockGroupService.On("GetGroupsByIDs", mock.Anything, []string{"mapped-group", "parent-group"}).
		Return(map[string]*group.Group{
			"mapped-group": {ID: "mapped-group", Name: "mapped"},
			"parent-group": {ID: "parent-group", Name: "parent"},
		}, (*tidcommon.ServiceError)(nil))
	suite.mockRoleService.On("GetUserRoles", mock.Anything, "user-123",
		[]string{"stored-group", "mapped-group", "parent-group"}, "").Return([]string{"group-role"}, nil)
	suite.mockRoleService.On("GetRolesByIDs", mock.Anything, []string{"mapped-role", "deleted-role"}).
		Return(map[string]*role.Role{"mapped-role": {ID: "mapped-role", Name: "mapped-role-name"}},
			(*tidcommon.ServiceError)(nil))

	attrs, err := suite.executor.resolveUserAttributes(ctx,
		[]string{oauth2const.UserAttributeGroups, oauth2const.UserAttributeRoles}, nil, "user-123", "", "", "")

	suite.Require().NoError(err)
	suite.Equal([]string{"stored", "mapped", "parent"}, attrs[oauth2const.UserAttributeGroups])
	suite.Equal([]string{"group-role", "mapped-role-name"}, attrs[oauth2const.UserAttributeRoles])
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_StoredGroupsAndRolesIgnoreMapping() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{
			common.RuntimeKeyMappedPermissions: "[]",
		},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return([]providers.EntityGroup{{ID: "stored-group", Name: "stored"}}, nil)
	suite.mockRoleService.On("GetUserRoles", mock.Anything, "user-123", []string{"stored-group"}, "").
		Return([]string{"stored-role"}, nil)

	attrs, err := suite.executor.resolveUserAttributes(ctx,
		[]string{oauth2const.UserAttributeGroups, oauth2const.UserAttributeRoles}, nil, "user-123", "", "", "")

	suite.Require().NoError(err)
	suite.Equal([]string{"stored"}, attrs[oauth2const.UserAttributeGroups])
	suite.Equal([]string{"stored-role"}, attrs[oauth2const.UserAttributeRoles])
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_SessionOnlyMappedGroupFetchError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{common.RuntimeKeySessionGroupIDs: "mapped-group"},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return([]providers.EntityGroup{}, nil)
	suite.mockGroupService.On("GetGroupsByIDs", mock.Anything, []string{"mapped-group"}).
		Return((map[string]*group.Group)(nil), &tidcommon.InternalServerError)

	_, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.UserAttributeGroups},
		nil, "user-123", "", "", "")

	suite.ErrorContains(err, "failed to fetch mapped groups")
}

func (suite *AuthAssertExecutorTestSuite) TestResolveUserAttributes_SessionOnlyMappedRoleFetchError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-123",
		Context:     context.Background(),
		RuntimeData: map[string]string{common.RuntimeKeySessionRoleIDs: "mapped-role"},
	}

	suite.mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "user-123").
		Return([]providers.EntityGroup{}, nil)
	suite.mockRoleService.On("GetUserRoles", mock.Anything, "user-123", []string{}, "").Return([]string{}, nil)
	suite.mockRoleService.On("GetRolesByIDs", mock.Anything, []string{"mapped-role"}).
		Return(map[string]*role.Role(nil), &tidcommon.InternalServerError)

	_, err := suite.executor.resolveUserAttributes(ctx, []string{oauth2const.UserAttributeRoles},
		nil, "user-123", "", "", "")

	suite.ErrorContains(err, "failed to fetch mapped roles")
}

// newExecutorWithSessionService rebuilds the suite's executor over the session service, with tracking on.
func (suite *AuthAssertExecutorTestSuite) newExecutorWithSessionService(sessionService session.Service) {
	suite.newExecutorWithSessionTracking(sessionService, true)
}

// newExecutorWithSessionTracking rebuilds the suite's executor over the session service and tracking switch.
func (suite *AuthAssertExecutorTestSuite) newExecutorWithSessionTracking(sessionService session.Service,
	tracking bool) {
	suite.executor = newAuthAssertExecutor(suite.mockFlowFactory, suite.mockJWTService,
		suite.mockOUService, suite.mockAssertGenerator, suite.mockAuthnProvider,
		suite.mockEntityProvider, suite.mockAttributeCacheSvc, suite.mockRoleService, suite.mockGroupService,
		suite.mockEntityTypeService, suite.mockResourceService, newAccessGuard(admitAllAccess(suite.T())),
		sessionService, tracking)
}

// directSessionContext is an authenticated assertion context for an application signing in through a flow
// that left the given runtime data.
func directSessionContext(runtimeData map[string]string) *providers.NodeContext {
	return &providers.NodeContext{
		Context: session.WithSSOInputs(context.Background(),
			session.SSOInputs{FlowID: "flow-1", FlowVersion: 2}),
		ExecutionID:      "flow-123",
		EntityID:         "app-123",
		FlowType:         providers.FlowTypeAuthentication,
		AuthUser:         newTestAuthenticatedAuthUser(),
		ExecutionHistory: map[string]*providers.NodeExecutionRecord{},
		Application:      providers.Application{ID: "app-123"},
		RuntimeData:      runtimeData,
	}
}

// expectAssertion stubs a successful assertion and returns the claims it is generated with.
func (suite *AuthAssertExecutorTestSuite) expectAssertion() map[string]interface{} {
	suite.setupGetUserAttributesEmpty()
	claims := map[string]interface{}{}
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { maps.Copy(claims, args.Get(4).(map[string]interface{})) }).
		Return("jwt-token", int64(3600), nil)
	return claims
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_RecordsDirectSessionWithoutSessionNode() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionService(sessionService)
	var recorded session.CreateDirectInput
	sessionService.On("CreateDirect", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { recorded = args.Get(1).(session.CreateDirectInput) }).
		Return(nil)
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).Return(providers.AuthUser{},
		&providers.EntityReference{EntityID: "user-123", EntityCategory: "user"}, (*tidcommon.ServiceError)(nil))
	claims := suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{}))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Require().NotEmpty(recorded.SessionID)
	suite.Require().NotEmpty(recorded.TokenFamilyID)
	suite.Equal("user-123", recorded.SubjectID)
	suite.Equal(providers.EntityCategoryUser, recorded.SubjectCategory, "the session's audit record names the subject")
	suite.Equal("flow-1", recorded.FlowID)
	suite.Equal(2, recorded.FlowVersion)
	suite.Equal("app-123", recorded.AppID)
	suite.Equal(recorded.SessionID, claims[oauth2const.ClaimSessionID])
	suite.Equal(recorded.TokenFamilyID, claims[oauth2const.ClaimTokenFamilyID])
	suite.NotContains(resp.RuntimeData, common.RuntimeKeySSOSessionID, "a later assertion must record its own")
}

// A family a Session node offered, such as on a save skipped for another subject, may be that subject's.
func (suite *AuthAssertExecutorTestSuite) TestExecute_DirectSessionGetsItsOwnTokenFamily() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionService(sessionService)
	var recorded session.CreateDirectInput
	sessionService.On("CreateDirect", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { recorded = args.Get(1).(session.CreateDirectInput) }).
		Return(nil)
	suite.setupGetEntityReference("", "")
	claims := suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{
		common.RuntimeKeyTokenFamilyID: "tfid-1",
	}))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.NotEqual("tfid-1", recorded.TokenFamilyID)
	suite.Equal(recorded.TokenFamilyID, claims[oauth2const.ClaimTokenFamilyID])
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_RecordsNoDirectSessionOverASessionNodeSession() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionService(sessionService)
	suite.setupGetEntityReference("", "")
	claims := suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{
		common.RuntimeKeySSOSessionID:  "sess-1",
		common.RuntimeKeyTokenFamilyID: "tfid-1",
	}))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("sess-1", claims[oauth2const.ClaimSessionID])
	suite.Equal("tfid-1", claims[oauth2const.ClaimTokenFamilyID])
	sessionService.AssertNotCalled(suite.T(), "CreateDirect", mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_RecordsNoDirectSessionWithoutAnApplication() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionService(sessionService)
	suite.setupGetEntityReference("", "")
	claims := suite.expectAssertion()
	ctx := directSessionContext(map[string]string{})
	ctx.Application = providers.Application{}

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.NotContains(claims, oauth2const.ClaimSessionID)
	suite.NotContains(claims, oauth2const.ClaimTokenFamilyID)
	sessionService.AssertNotCalled(suite.T(), "CreateDirect", mock.Anything, mock.Anything)
}

// A login whose session can't be recorded fails, rather than issuing a grant that no sign-out could end.
func (suite *AuthAssertExecutorTestSuite) TestExecute_FailsWhenTheDirectSessionCannotBeRecorded() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionService(sessionService)
	sessionService.On("CreateDirect", mock.Anything, mock.Anything).Return(errors.New("db down"))
	suite.setupGetEntityReference("", "")
	suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{}))

	suite.Error(err)
	suite.Nil(resp)
}

// A login whose assertion fails records no session.
func (suite *AuthAssertExecutorTestSuite) TestExecute_RecordsNoDirectSessionWhenTheAssertionFails() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionService(sessionService)
	suite.setupGetEntityReference("", "")
	suite.setupGetUserAttributesEmpty()
	suite.mockJWTService.On("GenerateJWT", mock.Anything, "user-123", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("", int64(0), &tidcommon.InternalServerError)

	_, err := suite.executor.Execute(directSessionContext(map[string]string{}))

	suite.Error(err)
	sessionService.AssertNotCalled(suite.T(), "CreateDirect", mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_TrackingOffRecordsNoDirectSession() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionTracking(sessionService, false)
	suite.setupGetEntityReference("", "")
	claims := suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{}))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.NotContains(claims, oauth2const.ClaimSessionID)
	suite.NotContains(claims, oauth2const.ClaimTokenFamilyID)
	sessionService.AssertNotCalled(suite.T(), "CreateDirect", mock.Anything, mock.Anything)
}

// With tracking off, a family a Session node offered on a skipped save still stays off the assertion.
func (suite *AuthAssertExecutorTestSuite) TestExecute_TrackingOffDropsAnOfferedTokenFamily() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionTracking(sessionService, false)
	suite.setupGetEntityReference("", "")
	claims := suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{
		common.RuntimeKeyTokenFamilyID: "tfid-1",
	}))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.NotContains(claims, oauth2const.ClaimSessionID)
	suite.NotContains(claims, oauth2const.ClaimTokenFamilyID)
	sessionService.AssertNotCalled(suite.T(), "CreateDirect", mock.Anything, mock.Anything)
}

func (suite *AuthAssertExecutorTestSuite) TestExecute_TrackingOffKeepsTheSessionNodeSession() {
	sessionService := sessionmock.NewServiceMock(suite.T())
	suite.newExecutorWithSessionTracking(sessionService, false)
	suite.setupGetEntityReference("", "")
	claims := suite.expectAssertion()

	resp, err := suite.executor.Execute(directSessionContext(map[string]string{
		common.RuntimeKeySSOSessionID:  "sess-1",
		common.RuntimeKeyTokenFamilyID: "tfid-1",
	}))

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("sess-1", claims[oauth2const.ClaimSessionID])
	suite.Equal("tfid-1", claims[oauth2const.ClaimTokenFamilyID])
	sessionService.AssertNotCalled(suite.T(), "CreateDirect", mock.Anything, mock.Anything)
}
