// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package usermgtprovider

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/user"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/usermock"
)

const (
	testUserID   = "user-id-123"
	testUserOUID = "ou-id-abc"
	testUserType = "customer"
)

type DefaultUserMgtProviderTestSuite struct {
	suite.Suite
	mockService *usermock.UserServiceInterfaceMock
	provider    providers.UserMgtProvider
}

func (suite *DefaultUserMgtProviderTestSuite) SetupTest() {
	suite.mockService = usermock.NewUserServiceInterfaceMock(suite.T())
	suite.provider = newDefaultUserMgtProvider(suite.mockService)
}

func TestDefaultUserMgtProviderTestSuite(t *testing.T) {
	suite.Run(t, new(DefaultUserMgtProviderTestSuite))
}

func newTestRequest() *providers.User {
	return &providers.User{
		OUID:       testUserOUID,
		Type:       testUserType,
		Attributes: []byte(`{"email":"a@b.com"}`),
	}
}

// A valid request reaches the user service unmodified and its response is returned to the caller.
func (suite *DefaultUserMgtProviderTestSuite) TestCreateUserDelegatesAndReturnsUser() {
	requested := newTestRequest()
	created := &providers.User{
		ID:   testUserID,
		OUID: testUserOUID,
		Type: testUserType,
	}

	suite.mockService.On("CreateUser", mock.Anything, requested).Return(created, nil).Once()

	resp, svcErr := suite.provider.CreateUser(context.Background(), requested)

	suite.Nil(svcErr)
	suite.Equal(testUserID, resp.ID)
	suite.Equal(testUserOUID, resp.OUID)
	suite.Equal(testUserType, resp.Type)
}

func (suite *DefaultUserMgtProviderTestSuite) TestCreateUserWithNilUserIsRejectedBeforeDelegation() {
	resp, svcErr := suite.provider.CreateUser(context.Background(), nil)

	suite.Nil(resp)
	suite.NotNil(svcErr)
	suite.Equal(ErrorInvalidRequestFormat.Code, svcErr.Code)
	suite.mockService.AssertNotCalled(suite.T(), "CreateUser", mock.Anything, mock.Anything)
}

// Failures raised by the user service must reach the caller with their original code. A runtime
// caller distinguishes an attribute clash it can retry with different input from a configuration
// problem it cannot, so collapsing these into one generic error would remove its only signal.
func (suite *DefaultUserMgtProviderTestSuite) TestCreateUserPreservesServiceErrors() {
	tests := []struct {
		name     string
		scenario string
		svcErr   *tidcommon.ServiceError
	}{
		{
			name:     "AttributeConflict",
			scenario: "another user already holds the unique attribute value",
			svcErr:   &user.ErrorAttributeConflict,
		},
		{
			name:     "OrganizationUnitNotFound",
			scenario: "the target organization unit does not exist",
			svcErr:   &user.ErrorOrganizationUnitNotFound,
		},
		{
			name:     "UserTypeNotFound",
			scenario: "the requested user type is not registered",
			svcErr:   &user.ErrorEntityTypeNotFound,
		},
		{
			name:     "SchemaValidationFailed",
			scenario: "the attributes do not satisfy the user type schema",
			svcErr:   &user.ErrorSchemaValidationFailed,
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			mockService := usermock.NewUserServiceInterfaceMock(suite.T())
			provider := newDefaultUserMgtProvider(mockService)
			mockService.On("CreateUser", mock.Anything, mock.Anything).
				Return(nil, tt.svcErr).Once()

			resp, svcErr := provider.CreateUser(context.Background(), newTestRequest())

			suite.Nil(resp)
			suite.NotNil(svcErr, tt.scenario)
			suite.Equal(tt.svcErr.Code, svcErr.Code, tt.scenario)
			suite.Equal(tidcommon.ClientErrorType, svcErr.Type, tt.scenario)
		})
	}
}

// A system failure must stay a server error. Reporting an outage as a client error would tell the
// caller to change its input when retrying is the correct response.
func (suite *DefaultUserMgtProviderTestSuite) TestCreateUserPreservesServerErrors() {
	suite.mockService.On("CreateUser", mock.Anything, mock.Anything).
		Return(nil, &tidcommon.InternalServerError).Once()

	resp, svcErr := suite.provider.CreateUser(context.Background(), newTestRequest())

	suite.Nil(resp)
	suite.NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	suite.Equal(tidcommon.ServerErrorType, svcErr.Type)
}

// The user service authorizes the caller, so it must see the caller's own context, not a runtime one.
func (suite *DefaultUserMgtProviderTestSuite) TestCreateUserPassesTheCallerContext() {
	type ctxKey string
	const traceKey ctxKey = "trace-id"

	callerCtx := context.WithValue(context.Background(), traceKey, "trace-789")

	var observed context.Context
	suite.mockService.On("CreateUser", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			observed = args.Get(0).(context.Context)
		}).
		Return(&providers.User{ID: testUserID}, nil).Once()

	_, svcErr := suite.provider.CreateUser(callerCtx, newTestRequest())

	suite.Nil(svcErr)
	suite.False(security.IsRuntimeContext(observed))
	suite.Equal(callerCtx, observed)
}

// A service that returns neither a user nor an error must not be turned into a fabricated success.
func (suite *DefaultUserMgtProviderTestSuite) TestCreateUserHandlesEmptyServiceResponse() {
	suite.mockService.On("CreateUser", mock.Anything, mock.Anything).
		Return(nil, nil).Once()

	resp, svcErr := suite.provider.CreateUser(context.Background(), newTestRequest())

	suite.Nil(svcErr)
	suite.Nil(resp)
}

// The update reaches the user service with the caller's context, which the flow's type decides, and the service's
// answer is returned unchanged.
func (suite *DefaultUserMgtProviderTestSuite) TestUpdateUserCredentialsDelegatesWithTheCallersContext() {
	credentials := json.RawMessage(`{"password":"Rotated@123"}`)
	for name, svcErr := range map[string]*tidcommon.ServiceError{
		"success": nil,
		"refusal": &user.ErrorInvalidCredentialValue,
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.mockService.On("UpdateUserCredentials",
				mock.MatchedBy(func(ctx context.Context) bool { return !security.IsRuntimeContext(ctx) }),
				testUserID, credentials).Return(svcErr).Once()

			suite.Equal(svcErr, suite.provider.UpdateUserCredentials(context.Background(), testUserID, credentials))
		})
	}
}

// The invalidation, its check and the check that the reset is current reach the user service with the caller's
// context, and the service's answer is returned unchanged.
func (suite *DefaultUserMgtProviderTestSuite) TestCredentialInvalidationDelegatesWithTheCallersContext() {
	type ctxKey string
	callerCtx := context.WithValue(context.Background(), ctxKey("caller"), "admin-1")
	callers := mock.MatchedBy(func(ctx context.Context) bool {
		return !security.IsRuntimeContext(ctx) && ctx.Value(ctxKey("caller")) == "admin-1"
	})
	for name, test := range map[string]struct {
		marker string
		svcErr *tidcommon.ServiceError
	}{
		"success": {marker: "2026-11-12T10:00:00.5Z"},
		"refusal": {svcErr: &user.ErrorInvalidCredential},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.mockService.On("ValidateRemoveUserCredential", callers, testUserID, "password").
				Return(test.svcErr).Once()
			suite.mockService.On("RemoveUserCredential", callers, testUserID, "password").
				Return(test.marker, test.svcErr).Once()
			suite.mockService.On("IsUserCredentialUnchangedSince", callers, testUserID, "m").
				Return(test.svcErr == nil, test.svcErr).Once()
			suite.mockService.On("ValidateUserRevocation", callers, testUserID).Return(test.svcErr).Once()

			suite.Equal(test.svcErr,
				suite.provider.ValidateRemoveUserCredential(callerCtx, testUserID, "password"))
			marker, svcErr := suite.provider.RemoveUserCredential(callerCtx, testUserID, "password")
			suite.Equal(test.marker, marker)
			suite.Equal(test.svcErr, svcErr)
			current, svcErr := suite.provider.IsUserCredentialUnchangedSince(callerCtx, testUserID, "m")
			suite.Equal(test.svcErr == nil, current)
			suite.Equal(test.svcErr, svcErr)
			suite.Equal(test.svcErr, suite.provider.ValidateUserRevocation(callerCtx, testUserID))
		})
	}
}
