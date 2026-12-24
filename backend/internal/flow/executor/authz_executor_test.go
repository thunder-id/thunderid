// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/role"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/rolemock"
)

const testExistingUser123ID = "existing-user-123"
const testUser123ID = "user123"

// createTestAuthzExecutor creates an authorization executor with a permissive resource provider that
// resolves any identifier to a resource server whose ID equals the identifier, so tests can pass a
// readable identifier and assert on the resolved ID directly.
func createTestAuthzExecutor(t *testing.T,
	mockAuthzService *authzmock.AuthorizationProviderMock,
	mockEntityProvider *entityprovidermock.EntityProviderInterfaceMock,
	mockAuthnProvider *managermock.AuthnProviderManagerMock) *authorizationExecutor {
	mockResource := resourcemock.NewResourceServiceInterfaceMock(t)
	mockResource.On("GetResourceServerByIdentifier", mock.Anything, mock.Anything).
		Return(func(_ context.Context, identifier string) *providers.ResourceServer {
			return &providers.ResourceServer{ID: identifier, Identifier: identifier}
		}, func(_ context.Context, _ string) *tidcommon.ServiceError { return nil }).Maybe()
	return createTestAuthzExecutorWithResource(t, mockAuthzService, mockEntityProvider, mockAuthnProvider, mockResource)
}

// createTestAuthzExecutorWithResource creates an authorization executor with a caller-supplied resource
// provider, used by tests that exercise default resource server resolution (an empty identifier
// resolved by a default-aware provider).
func createTestAuthzExecutorWithResource(t *testing.T,
	mockAuthzService *authzmock.AuthorizationProviderMock,
	mockEntityProvider *entityprovidermock.EntityProviderInterfaceMock,
	mockAuthnProvider *managermock.AuthnProviderManagerMock,
	resourceService providers.ResourceServerProvider) *authorizationExecutor {
	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(t)

	// Mock the CreateExecutor method to return a base executor
	mockFlowFactory.On("CreateExecutor", ExecutorNameAuthorization, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(createMockExecutor(t, "AuthorizationExecutor", providers.ExecutorTypeUtility))

	return newAuthorizationExecutor(mockFlowFactory, mockAuthzService, mockEntityProvider, mockAuthnProvider,
		resourceService, nil)
}

// newAuthzAuthenticatedAuthUser creates an AuthUser that returns true for IsAuthenticated().
func newAuthzAuthenticatedAuthUser() providers.AuthUser {
	var authUser providers.AuthUser
	_ = authUser.UnmarshalJSON([]byte(`{"default":{"entityReferenceToken":"tok","attributeToken":"tok"}}`))
	return authUser
}

// createMockExecutor creates a mock executor for testing purposes
func createMockExecutor(t *testing.T, name string, executorType providers.ExecutorType) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(name).Maybe()
	mockExec.On("GetType").Return(executorType).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()
	return mockExec
}

func TestNewAuthorizationExecutor(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	assert.NotNil(t, executor)
	assert.Equal(t, "AuthorizationExecutor", executor.GetName())
	prerequisites := executor.GetPrerequisites()
	assert.Empty(t, prerequisites)
}

func TestAuthorizationExecutor_Execute_Success(t *testing.T) {
	// Setup
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents delete:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
			"groups": `["group1", "group2"]`,
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 3 &&
				req.Evaluations[0].Subject.ID == testUser123ID &&
				len(req.Evaluations[0].Subject.GroupIDs) == 2 &&
				req.Evaluations[0].Subject.GroupIDs[0] == "group1" &&
				req.Evaluations[0].Subject.GroupIDs[1] == "group2" &&
				req.Evaluations[0].ResourceServer.ID == "rs-1" &&
				req.Evaluations[0].Permission.Name == "read:documents" &&
				req.Evaluations[1].Permission.Name == "write:documents" &&
				req.Evaluations[2].Permission.Name == "delete:documents"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{
			{Decision: true},
			{Decision: true},
			{Decision: false},
		},
	}, nil)

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert
	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read:documents write:documents", resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_ScopesEvaluationToResourceServer(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read",
			common.RuntimeKeyResourceServerIdentifier: "rs-B",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	// The evaluation must be scoped to the requested resource server.
	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 &&
				req.Evaluations[0].ResourceServer.ID == "rs-B" &&
				req.Evaluations[0].Permission.Name == "read"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: false}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	// The user holds "read" on a different resource server, so it is dropped for rs-B.
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_AuthorizationDetailsInEvaluationContext(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	requestedPayment := `{"type":"payment_initiation","instructedAmount":{"currency":"EUR","amount":"123.50"}}`
	requestedAccount := `{"type":"account_information","actions":["list_accounts"]}`
	encodedDetails, err := json.Marshal([]providers.AuthorizationDetail{
		{
			ID: "detail-internal-1", Type: "payment_initiation", TypeID: "type-internal-1", TypeVersion: 1,
			Requested: json.RawMessage(requestedPayment), Value: json.RawMessage(requestedPayment),
		},
		{
			ID: "detail-internal-2", Type: "account_information", TypeID: "type-internal-2", TypeVersion: 1,
			Requested: json.RawMessage(requestedAccount), Value: json.RawMessage(requestedAccount),
		},
	})
	assert.NoError(t, err)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                        "read write",
			common.RuntimeKeyResourceServerIdentifier:      "rs-A",
			common.RuntimeKeyRequestedAuthorizationDetails: string(encodedDetails),
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	var captured providers.AccessEvaluationsRequest
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			captured = args.Get(1).(providers.AccessEvaluationsRequest)
		}).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: true}, {Decision: true}},
		}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Len(t, captured.Evaluations, 2)
	for _, evaluation := range captured.Evaluations {
		contextDetails, ok := evaluation.Context[providers.AccessEvaluationContextAuthorizationDetails]
		assert.True(t, ok)
		encoded, isRaw := contextDetails.(json.RawMessage)
		assert.True(t, isRaw, "the details are passed as one encoded JSON array")
		assert.JSONEq(t, "["+requestedPayment+","+requestedAccount+"]", string(encoded))
		assert.NotContains(t, string(encoded), "detail-internal-1")
		assert.NotContains(t, string(encoded), "type-internal-1")
		assert.NotContains(t, string(encoded), "typeId")
	}

	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_NoAuthorizationDetailsLeavesEvaluationContextEmpty(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read",
			common.RuntimeKeyResourceServerIdentifier: "rs-A",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			if len(req.Evaluations) != 1 {
				return false
			}
			_, ok := req.Evaluations[0].Context[providers.AccessEvaluationContextAuthorizationDetails]
			return !ok && req.Evaluations[0].Context == nil
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, providers.ExecComplete, resp.Status)

	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_MalformedAuthorizationDetailsReturnsError(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                        "read",
			common.RuntimeKeyResourceServerIdentifier:      "rs-A",
			common.RuntimeKeyRequestedAuthorizationDetails: "not-json",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	resp, err := executor.Execute(ctx)

	assert.Error(t, err)
	assert.Nil(t, resp)
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func TestAuthorizationExecutor_Execute_DropsPermissionsWhenNoResourceServerBinding(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	// No server config service, so no default resource server fallback is possible.
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			// Permission scopes present but no resource server binding (runtime data or input) and no
			// configured default: the executor drops the permissions instead of evaluating unscoped.
			requestedPermissionsKey: "read write",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	// No permission scopes are authorized when there is no resource server binding.
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])
	// The authorization service must not be consulted with an empty resource server id.
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

<<<<<<< HEAD
=======
func TestAuthorizationExecutor_Execute_ResolvesResourceServerByPermissionsWhenNoIdentifier(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockResource := resourcemock.NewResourceServiceInterfaceMock(t)
	mockResource.On("GetResourceServerByPermissions", mock.Anything, "", []string{"read"}).
		Return(&providers.ResourceServer{ID: "rs-by-perm"}, nil)
	executor := createTestAuthzExecutorWithResource(
		t, mockAuthzService, mockEntityProvider, mockAuthnProvider, mockResource)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{requestedPermissionsKey: "read"},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
		Return([]providers.EntityGroup{}, nil)
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 && req.Evaluations[0].ResourceServer.ID == "rs-by-perm"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read", resp.RuntimeData[authorizedPermissionsKey])
	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_DropsPermissionsWhenPermissionsAreAmbiguous(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockResource := resourcemock.NewResourceServiceInterfaceMock(t)
	mockResource.On("GetResourceServerByPermissions", mock.Anything, "", []string{"read"}).
		Return(nil, &tidcommon.ErrorAmbiguousPermissions)
	executor := createTestAuthzExecutorWithResource(
		t, mockAuthzService, mockEntityProvider, mockAuthnProvider, mockResource)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{requestedPermissionsKey: "read"},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func TestAuthorizationExecutor_Execute_DropsPermissionsWhenProviderReturnsNoResourceServer(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockResource := resourcemock.NewResourceServiceInterfaceMock(t)
	mockResource.On("GetResourceServerByPermissions", mock.Anything, "", []string{"read"}).
		Return(nil, nil)
	executor := createTestAuthzExecutorWithResource(
		t, mockAuthzService, mockEntityProvider, mockAuthnProvider, mockResource)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{requestedPermissionsKey: "read"},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

>>>>>>> 545577dc8 (Add POST /openid4vp/request endpoint)
func TestAuthorizationExecutor_Execute_DropsPermissionsWhenResourceServiceUnavailable(t *testing.T) {
	// The embedded engine may construct the executor without a resource server service. A
	// permission-bearing request that carries a resource server identifier must fail closed (drop the
	// permissions) rather than panic on the nil service.
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)

	mockFlowFactory := coremock.NewFlowFactoryInterfaceMock(t)
	mockFlowFactory.On("CreateExecutor", ExecutorNameAuthorization, providers.ExecutorTypeUtility,
		[]providers.Input{}, []providers.Input{}, mock.Anything).
		Return(createMockExecutor(t, "AuthorizationExecutor", providers.ExecutorTypeUtility))
	// nil resource service, mirroring an embedded engine setup with no resource provider configured.
	executor := newAuthorizationExecutor(mockFlowFactory, mockAuthzService, mockEntityProvider,
		mockAuthnProvider, nil, nil)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read write",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.NotNil(t, resp)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	// No permission scopes are authorized when the resource server cannot be resolved.
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])
	// The authorization service must not be consulted with an empty resource server id.
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

func TestAuthorizationExecutor_Execute_ResourceServerFromUserInputFallback(t *testing.T) {
	// A direct /flow/execute request supplies the resource server binding as an input (not runtime
	// data). The executor must honor it, mirroring how requested_permissions falls back to inputs.
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{requestedPermissionsKey: "read"},
		UserInputs:  map[string]string{common.RuntimeKeyResourceServerIdentifier: "rs-input"},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
		Return([]providers.EntityGroup{}, nil)
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 && req.Evaluations[0].ResourceServer.ID == "rs-input"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read", resp.RuntimeData[authorizedPermissionsKey])
	assert.Equal(t, []string{common.RuntimeKeyResourceServerIdentifier}, ctx.GetConsumedInputs())
	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_DefaultResourceServerFallback(t *testing.T) {
	// No explicit binding in runtime data or inputs: the executor falls back to the configured default
	// resource server and scopes the evaluation to it.
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	// A default-aware provider resolves the empty identifier to the configured default resource server.
	mockResource := resourcemock.NewResourceServiceInterfaceMock(t)
	mockResource.On("GetResourceServerByIdentifier", mock.Anything, "").
		Return(&providers.ResourceServer{ID: "rs-default", Identifier: "rs-default"}, nil)

	executor := createTestAuthzExecutorWithResource(
		t, mockAuthzService, mockEntityProvider, mockAuthnProvider, mockResource)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{requestedPermissionsKey: "read"},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
		Return([]providers.EntityGroup{}, nil)
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 && req.Evaluations[0].ResourceServer.ID == "rs-default"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read", resp.RuntimeData[authorizedPermissionsKey])
	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_PartialPermissions(t *testing.T) {
	// Setup - user requests multiple permissions but only gets some
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents delete:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	// User only has read permission
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).Return(
		&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: true},
				{Decision: false},
				{Decision: false},
			},
		}, nil)

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should succeed with partial permissions
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read:documents", resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertExpectations(t)
	mockEntityProvider.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_UsesOnlyTypedAlternatives(t *testing.T) {
	for _, tc := range []struct {
		name     string
		decision bool
		typed    []string
		want     string
	}{
		{"context cannot grant", false, nil, ""},
		{"typed alternatives", false, []string{"reports:view"}, "reports:view"},
		{"approval keeps requested scope", true, []string{"reports:view"}, "reports"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			authzProvider := authzmock.NewAuthorizationProviderMock(t)
			entityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
			authnProvider := managermock.NewAuthnProviderManagerMock(t)
			executor := createTestAuthzExecutor(t, authzProvider, entityProvider, authnProvider)
			authUser := newAuthzAuthenticatedAuthUser()
			ctx := &providers.NodeContext{
				Context: context.Background(), AuthUser: authUser, FlowType: providers.FlowTypeAuthentication,
				RuntimeData: map[string]string{
					requestedPermissionsKey:                   "reports",
					common.RuntimeKeyResourceServerIdentifier: "rs-1",
				},
			}
			authnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
				Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
			entityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
				Return([]providers.EntityGroup{}, nil)
			authzProvider.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
				Return(&providers.AccessEvaluationsResponse{Evaluations: []providers.AccessEvaluationResponse{{
					Decision:       tc.decision,
					GrantedInstead: tc.typed,
					Context: map[string]interface{}{
						"granted_instead": []string{"admin:everything"},
					},
				}}}, nil)

			response, err := executor.Execute(ctx)
			assert.NoError(t, err)
			assert.Equal(t, providers.ExecComplete, response.Status)
			assert.Equal(t, tc.want, response.RuntimeData[authorizedPermissionsKey])
		})
	}
}

func TestAuthorizationExecutor_Execute_NoPermissions(t *testing.T) {
	// Setup - user has no permissions at all
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).Return(
		&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{
				{Decision: false},
				{Decision: false},
			},
		}, nil)

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should succeed with empty permissions
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "", resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertExpectations(t)
	mockEntityProvider.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_NotAuthenticated(t *testing.T) {
	// Setup - user not authenticated
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		RuntimeData: make(map[string]string),
	}

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should FAIL (changed behavior from original design)
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecFailure, resp.Status)
	assert.Equal(t, ErrUserNotAuthenticated.Code, resp.Error.Code)

	// Service should NOT be called
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch")
}

func TestAuthorizationExecutor_Execute_ServiceError(t *testing.T) {
	// Setup - service returns error
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).Return(
		nil, &tidcommon.ServiceError{
			Error: tidcommon.I18nMessage{Key: "error.test.service_error", DefaultValue: "service error"},
		})

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should fail the flow
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecFailure, resp.Status)

	mockAuthzService.AssertExpectations(t)
	mockEntityProvider.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_GroupExtractionError(t *testing.T) {
	// Setup - user group retrieval fails and execution should fail before authz service call
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError,
			"failed to retrieve groups",
			"failed to retrieve groups"))

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert
	assert.Error(t, err)
	assert.Nil(t, resp)

	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch")
	mockEntityProvider.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_NoRequestedPermissions(t *testing.T) {
	// This test verifies behavior when extractRequestedPermissions returns empty
	// The service should NOT be called, and should return early with ExecComplete

	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: make(map[string]string), // No requestedPermissionsKey
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should return early without calling service
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])

	// Service should NOT be called
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch")
}

func TestAuthorizationExecutor_ExtractGroupIDs_NoGroupsInContext(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		RuntimeData: make(map[string]string),
	}

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	groupIDs, err := executor.extractGroupIDs(ctx, testUser123ID)
	assert.NoError(t, err)
	assert.Empty(t, groupIDs)
}

func TestAuthorizationExecutor_ExtractGroupIDs_FromRuntimeData(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context: context.Background(),
		RuntimeData: map[string]string{
			"groups": `["runtime-group1", "runtime-group2"]`,
		},
	}

	groupIDs, err := executor.extractGroupIDs(ctx, testUser123ID)
	assert.NoError(t, err)
	assert.Equal(t, []string{"runtime-group1", "runtime-group2"}, groupIDs)
}

func TestExtractRequestedPermissions(t *testing.T) {
	tests := []struct {
		name        string
		runtimeData map[string]string
		UserInputs  map[string]string
		expected    []string
		consumed    []string
	}{
		{
			name: "Space-separated permissions",
			runtimeData: map[string]string{
				requestedPermissionsKey: "read:documents write:documents delete:documents",
			},
			expected: []string{"read:documents", "write:documents", "delete:documents"},
		},
		{
			name: "Single permission",
			runtimeData: map[string]string{
				requestedPermissionsKey: "read:documents",
			},
			expected: []string{"read:documents"},
		},
		{
			name:        "No requested permissions",
			runtimeData: map[string]string{},
			expected:    []string{},
		},
		{
			name: "Empty string",
			runtimeData: map[string]string{
				requestedPermissionsKey: "",
			},
			expected: []string{},
		},
		{
			name: "Permissions from User Inputs",
			UserInputs: map[string]string{
				requestedPermissionsKey: "edit:documents share:documents",
			},
			expected: []string{"edit:documents", "share:documents"},
			consumed: []string{requestedPermissionsKey},
		},
		{
			name: "Permissions Priority to Runtime Data",
			runtimeData: map[string]string{
				requestedPermissionsKey: "view:documents delete:documents",
			},
			UserInputs: map[string]string{
				requestedPermissionsKey: "edit:documents share:documents",
			},
			expected: []string{"view:documents", "delete:documents"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &providers.NodeContext{
				Context:     context.Background(),
				FlowType:    providers.FlowTypeAuthentication,
				RuntimeData: tt.runtimeData,
				UserInputs:  tt.UserInputs,
			}

			permissions := extractRequestedPermissions(ctx)
			assert.Equal(t, tt.expected, permissions)
			assert.Equal(t, tt.consumed, ctx.GetConsumedInputs())
		})
	}
}

func TestAuthorizationExecutor_ExtractGroupIDs_WithNoGroups(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		RuntimeData: make(map[string]string),
	}

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	groupIDs, err := executor.extractGroupIDs(ctx, testUser123ID)
	assert.NoError(t, err)
	assert.Empty(t, groupIDs)
}

func TestAuthorizationExecutor_Execute_WithMultipleGroups(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents delete:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
			"groups": `["admin", "editor", "viewer"]`,
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)

	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 3 &&
				req.Evaluations[0].Subject.ID == testUser123ID &&
				len(req.Evaluations[0].Subject.GroupIDs) == 3 &&
				req.Evaluations[0].Subject.GroupIDs[0] == "admin" &&
				req.Evaluations[0].Subject.GroupIDs[1] == "editor" &&
				req.Evaluations[0].Subject.GroupIDs[2] == "viewer"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{
			{Decision: true},
			{Decision: true},
			{Decision: true},
		},
	}, nil)

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read:documents write:documents delete:documents", resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertExpectations(t)
}

func TestSetAuthorizedPermissions(t *testing.T) {
	tests := []struct {
		name        string
		permissions []string
		expected    string
	}{
		{
			name:        "Multiple permissions",
			permissions: []string{"read:documents", "write:documents", "delete:documents"},
			expected:    "read:documents write:documents delete:documents",
		},
		{
			name:        "Single permission",
			permissions: []string{"read:documents"},
			expected:    "read:documents",
		},
		{
			name:        "Empty permissions",
			permissions: []string{},
			expected:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			execResp := &providers.ExecutorResponse{
				RuntimeData: make(map[string]string),
			}

			setAuthorizedPermissions(execResp, tt.permissions)
			assert.Equal(t, tt.expected, execResp.RuntimeData[authorizedPermissionsKey])
		})
	}
}

func TestAuthorizationExecutor_Execute_RegistrationFlow_UnauthenticatedWithoutPermissions(t *testing.T) {
	// Setup - registration flow with unauthenticated user and no requested permissions
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-registration-flow",
		FlowType:    providers.FlowTypeRegistration,
		RuntimeData: make(map[string]string),
	}

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should succeed (bypass authentication check for registration)
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])

	// Service should NOT be called since there are no requested permissions
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch")
}

func TestAuthorizationExecutor_Execute_RegistrationFlow_UnauthenticatedWithPermissions(t *testing.T) {
	// Setup - registration flow with unauthenticated user but WITH requested permissions
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-registration-flow",
		FlowType:    providers.FlowTypeRegistration,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents write:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
		},
	}

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - registration flow returns early for unauthenticated users and the authorization service is NOT invoked
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "", resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch")
}

func TestAuthorizationExecutor_Execute_RegistrationFlow_AuthenticatedWithPermissions(t *testing.T) {
	// Setup - registration flow with authenticated user (edge case but possible)
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	existingUserID := testExistingUser123ID
	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-registration-flow",
		FlowType:    providers.FlowTypeRegistration,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:profile write:profile",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
			"groups": `["new-users"]`,
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: existingUserID}, nil)

	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 2 &&
				req.Evaluations[0].Subject.ID == existingUserID &&
				len(req.Evaluations[0].Subject.GroupIDs) == 1 &&
				req.Evaluations[0].Subject.GroupIDs[0] == "new-users"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{
			{Decision: true},
			{Decision: false},
		},
	}, nil)

	// Execute
	resp, err := executor.Execute(ctx)

	// Assert - should succeed and call service
	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read:profile", resp.RuntimeData[authorizedPermissionsKey])

	mockAuthzService.AssertExpectations(t)
}

func TestAuthorizationExecutor_Execute_NonRegistrationFlow_UnauthenticatedShouldFail(t *testing.T) {
	// Setup - non-registration flow types should fail if unauthenticated
	testCases := []struct {
		name     string
		flowType providers.FlowType
	}{
		{
			name:     "Authentication flow",
			flowType: providers.FlowTypeAuthentication,
		},
		{
			name:     "User onboarding flow",
			flowType: providers.FlowTypeUserOnboarding,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockAuthzService := new(authzmock.AuthorizationProviderMock)
			mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
			mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
			executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

			ctx := &providers.NodeContext{
				Context:     context.Background(),
				ExecutionID: "test-flow",
				FlowType:    tc.flowType,
				RuntimeData: map[string]string{
					requestedPermissionsKey: "read:documents",
				},
			}

			// Execute
			resp, err := executor.Execute(ctx)

			// Assert - should fail
			assert.NoError(t, err)
			assert.Equal(t, providers.ExecFailure, resp.Status)
			assert.Equal(t, ErrUserNotAuthenticated.Code, resp.Error.Code)

			// Service should NOT be called
			mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch")
		})
	}
}

func TestAuthorizationExecutor_ExtractGroupIDs_FromEntityProvider(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		RuntimeData: make(map[string]string), // No groups in runtime data
	}

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "test-user-123").Return(
		[]providers.EntityGroup{
			{ID: "svc-group-1"},
			{ID: "svc-group-2"},
		}, nil)

	groupIDs, err := executor.extractGroupIDs(ctx, "test-user-123")
	assert.NoError(t, err)
	assert.Equal(t, []string{"svc-group-1", "svc-group-2"}, groupIDs)
	mockEntityProvider.AssertExpectations(t)
}

func TestAuthorizationExecutor_ExtractGroupIDs_FromEntityProvider_Error(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	ctx := &providers.NodeContext{
		Context:     context.Background(),
		RuntimeData: make(map[string]string), // No groups in runtime data
	}

	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, "test-user-err").Return(
		nil, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError,
			"failed to retrieve groups",
			"failed to retrieve groups"))

	groupIDs, err := executor.extractGroupIDs(ctx, "test-user-err")
	assert.Error(t, err)
	assert.Nil(t, groupIDs)
	mockEntityProvider.AssertExpectations(t)
}

// seedMappedAuthorizationTargets returns the RuntimeData entry a federated sign-in sets for the
// permissions among targets. Mapped roles and groups reach runtime data only when kept to the session.
func seedMappedAuthorizationTargets(t *testing.T, targets []providers.AuthorizationTarget) map[string]string {
	_, _, permissions := idp.SplitAuthorizationTargets(targets)
	data := map[string]string{}
	if len(permissions) > 0 {
		encoded, err := json.Marshal(permissions)
		assert.NoError(t, err)
		data[common.RuntimeKeyMappedPermissions] = string(encoded)
	}
	return data
}

func TestAuthorizationExecutor_Execute_SessionOnlyMappedRoleAndGroupTargets(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	runtimeData := map[string]string{
		requestedPermissionsKey:                   "read:documents",
		common.RuntimeKeyResourceServerIdentifier: "rs-1",
		common.RuntimeKeySessionGroupIDs:          "group-mapped group-parent",
		common.RuntimeKeySessionRoleIDs:           "role-admin",
	}
	for k, v := range seedMappedAuthorizationTargets(t, []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetRole, ID: "role-admin"},
		{Type: providers.AuthorizationTargetGroup, ID: "group-mapped"},
	}) {
		runtimeData[k] = v
	}
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: runtimeData,
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{{ID: "group-real"}}, nil)

	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			subject := req.Evaluations[0].Subject
			return len(req.Evaluations) == 1 &&
				subject.ID == testUser123ID &&
				assert.ObjectsAreEqual([]string{"role-admin"}, subject.RoleIDs) &&
				assert.ObjectsAreEqual([]string{"group-real", "group-mapped", "group-parent"}, subject.GroupIDs)
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read:documents", resp.RuntimeData[authorizedPermissionsKey])
	mockAuthzService.AssertExpectations(t)
}

// With a decided organization unit, only the session roles assignable in it count, and only those are
// kept for the session.
func TestAuthorizationExecutor_Execute_SessionRolesFilteredToOU(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockRoleAssignment := rolemock.NewRoleAssignmentServiceInterfaceMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)
	executor.roleAssignment = mockRoleAssignment

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
			common.RuntimeKeySessionRoleIDs:           "role-in-ou role-elsewhere",
			ouIDKey:                                   "ou-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
		Return([]providers.EntityGroup{}, nil)
	mockRoleAssignment.On("FilterRolesAssignableInOU", mock.Anything, "ou-1",
		[]string{"role-in-ou", "role-elsewhere"}).Return([]string{"role-in-ou"}, nil)
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return assert.ObjectsAreEqual([]string{"role-in-ou"}, req.Evaluations[0].Subject.RoleIDs) &&
				req.Evaluations[0].OUID == "ou-1"
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "role-in-ou", resp.RuntimeData[common.RuntimeKeySessionRoleIDs])
	mockAuthzService.AssertExpectations(t)
}

// A server error while filtering the session roles is returned, rather than counting roles the unit may
// not hold.
func TestAuthorizationExecutor_Execute_SessionRoleFilterFails(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockRoleAssignment := rolemock.NewRoleAssignmentServiceInterfaceMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)
	executor.roleAssignment = mockRoleAssignment

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
			common.RuntimeKeySessionRoleIDs:           "role-1",
			ouIDKey:                                   "ou-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
		Return([]providers.EntityGroup{}, nil)
	mockRoleAssignment.On("FilterRolesAssignableInOU", mock.Anything, "ou-1", []string{"role-1"}).
		Return(nil, &tidcommon.InternalServerError)

	resp, err := executor.Execute(ctx)

	assert.Error(t, err)
	assert.Nil(t, resp)
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// A client error while filtering the session roles fails the authorization.
func TestAuthorizationExecutor_Execute_SessionRoleFilterClientError(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	mockRoleAssignment := rolemock.NewRoleAssignmentServiceInterfaceMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)
	executor.roleAssignment = mockRoleAssignment

	authUser := newAuthzAuthenticatedAuthUser()
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: map[string]string{
			requestedPermissionsKey:                   "read:documents",
			common.RuntimeKeyResourceServerIdentifier: "rs-1",
			common.RuntimeKeySessionRoleIDs:           "role-1",
			ouIDKey:                                   "ou-1",
		},
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
		Return([]providers.EntityGroup{}, nil)
	mockRoleAssignment.On("FilterRolesAssignableInOU", mock.Anything, "ou-1", []string{"role-1"}).
		Return(nil, &role.ErrorRoleMandatedInOU)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecFailure, resp.Status)
	mockAuthzService.AssertNotCalled(t, "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// Outside session only, the mapped roles and groups are stored on the account, so the permission check
// uses the stored memberships alone.
func TestAuthorizationExecutor_Execute_StoredModesIgnoreMappedRoleAndGroupTargets(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	runtimeData := map[string]string{
		requestedPermissionsKey:                   "read:documents",
		common.RuntimeKeyResourceServerIdentifier: "rs-1",
	}
	for k, v := range seedMappedAuthorizationTargets(t, []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetRole, ID: "role-admin"},
		{Type: providers.AuthorizationTargetGroup, ID: "group-mapped"},
	}) {
		runtimeData[k] = v
	}
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: runtimeData,
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{{ID: "group-real"}}, nil)

	mockAuthzService.On("EvaluateAccessBatch",
		mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			subject := req.Evaluations[0].Subject
			return len(req.Evaluations) == 1 &&
				subject.ID == testUser123ID &&
				len(subject.RoleIDs) == 0 &&
				assert.ObjectsAreEqual([]string{"group-real"}, subject.GroupIDs)
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: false}},
	}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])
	mockAuthzService.AssertExpectations(t)
	mockEntityProvider.AssertNotCalled(t, "GetTransitiveGroupAncestors", mock.Anything, mock.Anything)
}

func TestAuthorizationExecutor_Execute_MappedPermissionTargetUnionsDirectly(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	runtimeData := map[string]string{
		requestedPermissionsKey:                   "read:documents write:documents",
		common.RuntimeKeyResourceServerIdentifier: "rs-1",
	}
	for k, v := range seedMappedAuthorizationTargets(t, []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: "read:documents"},
	}) {
		runtimeData[k] = v
	}
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: runtimeData,
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)

	// The engine denies both; the mapped permission target still grants read:documents directly.
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: false}, {Decision: false}},
		}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Equal(t, "read:documents", resp.RuntimeData[authorizedPermissionsKey])
}

func TestAuthorizationExecutor_Execute_MappedPermissionTargetWrongResourceServerDropped(t *testing.T) {
	mockAuthzService := new(authzmock.AuthorizationProviderMock)
	mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	authUser := newAuthzAuthenticatedAuthUser()
	runtimeData := map[string]string{
		requestedPermissionsKey:                   "read:documents",
		common.RuntimeKeyResourceServerIdentifier: "rs-1",
	}
	for k, v := range seedMappedAuthorizationTargets(t, []providers.AuthorizationTarget{
		{Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-other", Permission: "read:documents"},
	}) {
		runtimeData[k] = v
	}
	ctx := &providers.NodeContext{
		Context:     context.Background(),
		ExecutionID: "test-flow",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authUser,
		RuntimeData: runtimeData,
	}

	mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
	mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
		[]providers.EntityGroup{}, nil)
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: false}},
		}, nil)

	resp, err := executor.Execute(ctx)

	assert.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, resp.Status)
	assert.Empty(t, resp.RuntimeData[authorizedPermissionsKey])
}

func TestAuthorizationExecutor_ExtractMappedPermissions_AbsentOrInvalid(t *testing.T) {
	mockAuthzService := authzmock.NewAuthorizationProviderMock(t)
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(t)
	mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
	executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

	assert.Nil(t, extractMappedPermissions(&providers.NodeContext{
		Context:     context.Background(),
		RuntimeData: map[string]string{},
	}, executor.logger))
	assert.Nil(t, extractMappedPermissions(&providers.NodeContext{
		Context:     context.Background(),
		RuntimeData: map[string]string{common.RuntimeKeyMappedPermissions: "not-json"},
	}, executor.logger))
}

// The authorization service fills each evaluation's organization unit from the boundary itself, so the
// executor sets none and the decided OU still reaches the service on the context.
func TestAuthorizationExecutor_Execute_EvaluatesInTheDecidedOU(t *testing.T) {
	tests := []struct {
		name   string
		ouID   string
		wantOU string
	}{
		{"decided OU", "ou-A", "ou-A"},
		{"no OU decided", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mockAuthzService := new(authzmock.AuthorizationProviderMock)
			mockEntityProvider := new(entityprovidermock.EntityProviderInterfaceMock)
			mockAuthnProvider := managermock.NewAuthnProviderManagerMock(t)
			executor := createTestAuthzExecutor(t, mockAuthzService, mockEntityProvider, mockAuthnProvider)

			authUser := newAuthzAuthenticatedAuthUser()
			runtimeData := map[string]string{
				requestedPermissionsKey:                   "read write",
				common.RuntimeKeyResourceServerIdentifier: "rs-1",
			}
			if tt.ouID != "" {
				runtimeData[common.RuntimeKeyOUID] = tt.ouID
			}
			ctx := &providers.NodeContext{
				Context:     context.Background(),
				ExecutionID: "test-flow",
				FlowType:    providers.FlowTypeAuthentication,
				AuthUser:    authUser,
				RuntimeData: runtimeData,
			}

			mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
				Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
			mockEntityProvider.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).Return(
				[]providers.EntityGroup{}, nil)
			mockAuthzService.On("EvaluateAccessBatch", mock.Anything,
				mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
					if len(req.Evaluations) != 2 {
						return false
					}
					for _, e := range req.Evaluations {
						if e.OUID != tt.wantOU {
							return false
						}
					}
					return true
				})).Return(&providers.AccessEvaluationsResponse{
				Evaluations: []providers.AccessEvaluationResponse{{Decision: true}, {Decision: true}},
			}, nil)

			resp, err := executor.Execute(ctx)

			assert.NoError(t, err)
			assert.Equal(t, providers.ExecComplete, resp.Status)
			mockAuthzService.AssertExpectations(t)
		})
	}
}

func TestAuthorizationExecutor_Execute_ExactMappedPermissions(t *testing.T) {
	cases := []struct{ name, held, requested, expected string }{
		{"parent does not grant child", "reservations", "reservations:create", ""},
		{"child does not answer parent", "reservations:create", "reservations", ""},
		{"literal child", "reservations:create", "reservations:create", "reservations:create"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			authz := authzmock.NewAuthorizationProviderMock(t)
			entities := entityprovidermock.NewEntityProviderInterfaceMock(t)
			authn := managermock.NewAuthnProviderManagerMock(t)
			resources := resourcemock.NewResourceServiceInterfaceMock(t)
			resources.On("GetResourceServerByIdentifier", mock.Anything, "rs-1").Return(
				&providers.ResourceServer{ID: "rs-1", HierarchicalPermissions: true, Delimiter: ":"}, nil).Once()
			executor := createTestAuthzExecutorWithResource(t, authz, entities, authn, resources)
			authUser := newAuthzAuthenticatedAuthUser()
			authn.On("GetEntityReference", mock.Anything, mock.Anything).
				Return(authUser, &providers.EntityReference{EntityID: testUser123ID}, nil)
			entities.On("GetTransitiveEntityGroups", mock.Anything, testUser123ID).
				Return([]providers.EntityGroup{}, nil)
			authz.On("EvaluateAccessBatch", mock.Anything, mock.Anything).Return(
				&providers.AccessEvaluationsResponse{
					Evaluations: []providers.AccessEvaluationResponse{{Decision: false}},
				}, nil)
			runtimeData := seedMappedAuthorizationTargets(t, []providers.AuthorizationTarget{{
				Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: tc.held,
			}})
			runtimeData[requestedPermissionsKey] = tc.requested
			runtimeData[common.RuntimeKeyResourceServerIdentifier] = "rs-1"
			resp, err := executor.Execute(&providers.NodeContext{
				ExecutionID: "mapped-exact", FlowType: providers.FlowTypeAuthentication,
				AuthUser: authUser, RuntimeData: runtimeData,
			})
			assert.NoError(t, err)
			assert.Equal(t, providers.ExecComplete, resp.Status)
			assert.Equal(t, tc.expected, resp.RuntimeData[authorizedPermissionsKey])
		})
	}
}
