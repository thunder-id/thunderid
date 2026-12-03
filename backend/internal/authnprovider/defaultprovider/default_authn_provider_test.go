// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package defaultprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/authn/otp"
	"github.com/thunder-id/thunderid/internal/authn/passkey"
	"github.com/thunder-id/thunderid/internal/authn/totp"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/tests/mocks/attributeverificationmock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/commonmock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/magiclinkmock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/openid4vpmock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/otpmock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/passkeymock"
	"github.com/thunder-id/thunderid/tests/mocks/authn/totpmock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
)

type DefaultAuthnProviderTestSuite struct {
	suite.Suite
	mockService      *entitymock.EntityServiceInterfaceMock
	mockPasskey      *passkeymock.PasskeyServiceInterfaceMock
	mockFederated    *commonmock.FederatedAuthenticatorMock
	mockOTP          *otpmock.OTPAuthnServiceInterfaceMock
	mockGovernance   *identitygovernancemock.IdentityGovernanceServiceInterfaceMock
	mockVerification *attributeverificationmock.AttributeVerificationServiceInterfaceMock
	provider         providers.AuthnProviderInterface
}

func (suite *DefaultAuthnProviderTestSuite) SetupTest() {
	suite.mockService = entitymock.NewEntityServiceInterfaceMock(suite.T())
	suite.mockPasskey = passkeymock.NewPasskeyServiceInterfaceMock(suite.T())
	suite.mockFederated = commonmock.NewFederatedAuthenticatorMock(suite.T())
	suite.mockOTP = otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	suite.mockGovernance = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	suite.mockVerification = attributeverificationmock.NewAttributeVerificationServiceInterfaceMock(suite.T())
	suite.mockVerification.On("GetVerifiedAttributes", mock.Anything, mock.Anything).
		Return(map[string]providers.VerifiedAttribute{}).Maybe()
	suite.provider = Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)
}

func TestDefaultAuthnProviderTestSuite(t *testing.T) {
	suite.Run(t, new(DefaultAuthnProviderTestSuite))
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Success() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID:       "user123",
		EntityCategory: providers.EntityCategoryUser,
		EntityType:     "customer",
		OUID:           "ou1",
	}

	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"email":"test@example.com"}`),
	}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("user123", result.EntityReference.EntityID)
	suite.Equal("user", result.EntityReference.EntityCategory)
	suite.Equal("customer", result.EntityReference.EntityType)
	suite.Equal("ou1", result.EntityReference.OUID)
	suite.NotNil(result.Attributes)
	suite.Len(result.Attributes.Attributes, 1)
	suite.Contains(result.Attributes.Attributes, "email")
	suite.Equal("test@example.com", result.Attributes.Attributes["email"].Value)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_NilCredentials() {
	identifiers := map[string]interface{}{"username": "testuser"}

	result, err := suite.provider.Authenticate(context.Background(), identifiers, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.ClientErrorType, err.Type)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_EntityNotFound() {
	identifiers := map[string]interface{}{"username": "unknown"}
	credentials := map[string]interface{}{"password": "password"}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(nil, "", entity.ErrEntityNotFound).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_AuthenticationFailed() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "wrongpassword"}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(nil, "", entity.ErrAuthenticationFailed).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_AmbiguousEntity() {
	identifiers := map[string]interface{}{"email": "shared@example.com"}
	credentials := map[string]interface{}{"password": "password"}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(nil, "", entity.ErrAmbiguousEntity).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.ClientErrorType, err.Type)
	suite.Equal(authnprovidercm.ErrorCodeAmbiguousUser, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_GenericAuthError() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(nil, "", errors.New("unexpected error")).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_GetEntityFails() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID:       "user123",
		EntityCategory: providers.EntityCategoryUser,
		EntityType:     "customer",
		OUID:           "ou1",
	}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(nil, errors.New("db error")).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_GetEntityEmptyAttributes() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID:       "user123",
		EntityCategory: providers.EntityCategoryUser,
		EntityType:     "customer",
		OUID:           "ou1",
	}

	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: nil,
	}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("user123", result.EntityReference.EntityID)
	suite.NotNil(result.Attributes)
	suite.Len(result.Attributes.Attributes, 0)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_InvalidAttributeJSON() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID:       "user123",
		EntityCategory: providers.EntityCategoryUser,
		EntityType:     "customer",
		OUID:           "ou1",
	}

	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{invalid-json`),
	}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ByPreResolvedUserID_Success() {
	identifiers := map[string]interface{}{"userID": "resolved-user-123"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID:       "resolved-user-123",
		EntityCategory: providers.EntityCategoryUser,
		EntityType:     "customer",
		OUID:           "ou1",
	}

	entityObj := &providers.Entity{
		ID:         "resolved-user-123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"email":"test@example.com"}`),
	}

	suite.mockService.On("AuthenticateEntityByID", mock.Anything, "resolved-user-123", credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "resolved-user-123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("resolved-user-123", result.EntityReference.EntityID)
	suite.Equal("customer", result.EntityReference.EntityType)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ByPreResolvedUserID_InvalidUserID() {
	identifiers := map[string]interface{}{"userID": 123}
	credentials := map[string]interface{}{"password": "password123"}

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ByPreResolvedUserID_EntityNotFound() {
	identifiers := map[string]interface{}{"userID": "missing-user"}
	credentials := map[string]interface{}{"password": "password123"}

	suite.mockService.On("AuthenticateEntityByID", mock.Anything, "missing-user", credentials).
		Return(nil, "", entity.ErrEntityNotFound).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ByPreResolvedUserID_AuthFailed() {
	identifiers := map[string]interface{}{"userID": "user-wrong-pw"}
	credentials := map[string]interface{}{"password": "wrongpassword"}

	suite.mockService.On("AuthenticateEntityByID", mock.Anything, "user-wrong-pw", credentials).
		Return(nil, "", entity.ErrAuthenticationFailed).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_EmptyUserID_FallsBackToIdentify() {
	identifiers := map[string]interface{}{"userID": "", "username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID:       "user123",
		EntityCategory: providers.EntityCategoryUser,
		EntityType:     "customer",
		OUID:           "ou1",
	}

	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"email":"test@example.com"}`),
	}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("user123", result.EntityReference.EntityID)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Provisioning_Success() {
	credentials := map[string]interface{}{
		"provisionedEntityID": "provisioned-user-123",
	}

	entityObj := &providers.Entity{
		ID:         "provisioned-user-123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"email":"test@example.com"}`),
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "provisioned-user-123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("provisioned-user-123", result.EntityReference.EntityID)
	suite.NotNil(result.AuthenticatedClaims)
	suite.Equal("provisioned-user-123", result.AuthenticatedClaims[authnprovidercm.UserAttributeUserID])
	suite.Nil(result.FederatedIdentity)
	suite.Nil(result.Attributes)
	suite.Equal(map[string]interface{}{authnprovidercm.UserAttributeUserID: "provisioned-user-123"},
		result.AttributeToken)
	suite.mockVerification.AssertNotCalled(suite.T(), "GetVerifiedAttributes", mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Provisioning_InvalidPayload() {
	credentials := map[string]interface{}{
		"provisionedEntityID": 123,
	}

	result, err := suite.provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Provisioning_EmptyString() {
	credentials := map[string]interface{}{
		"provisionedEntityID": "",
	}

	result, err := suite.provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Provisioning_GetEntityFails() {
	credentials := map[string]interface{}{
		"provisionedEntityID": "provisioned-user-123",
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "provisioned-user-123").
		Return(nil, errors.New("db error")).Once()

	result, err := suite.provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_IdentifyEntity_ServerError() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
			"otp":          "123456",
		},
	}

	otpToken := map[string]interface{}{"mobile_number": "+1234567890"}

	mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
		Return(&authncommon.AuthnResult{
			Token:               otpToken,
			AuthenticatedClaims: map[string]interface{}{"mobile_number": "+1234567890"},
		}, nil, nil).Once()
	suite.mockService.On("IdentifyEntity", mock.Anything, otpToken).
		Return(nil, errors.New("db error")).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_IdentifyEntity_Success_ThenGetEntity() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
			"otp":          "123456",
		},
	}

	otpToken := map[string]interface{}{"mobile_number": "+1234567890"}

	entityObj := &providers.Entity{
		ID:         "resolved-id",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"name":"test"}`),
	}

	mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
		Return(&authncommon.AuthnResult{
			Token:               otpToken,
			AuthenticatedClaims: map[string]interface{}{"mobile_number": "+1234567890"},
		}, nil, nil).Once()
	suite.mockService.On("IdentifyEntity", mock.Anything, otpToken).
		Return(new("resolved-id"), nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "resolved-id").
		Return(entityObj, nil).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("resolved-id", result.EntityReference.EntityID)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_IdentifyEntity_GetEntityFails() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
			"otp":          "123456",
		},
	}

	otpToken := map[string]interface{}{"mobile_number": "+1234567890"}

	mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
		Return(&authncommon.AuthnResult{
			Token:               otpToken,
			AuthenticatedClaims: map[string]interface{}{"mobile_number": "+1234567890"},
		}, nil, nil).Once()
	suite.mockService.On("IdentifyEntity", mock.Anything, otpToken).
		Return(new("resolved-id"), nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "resolved-id").
		Return(nil, errors.New("db error")).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TokenWithUserID() {
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}

	authResult := &entity.AuthenticateResult{
		EntityID: "user123",
	}

	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		OUID:       "ou1",
		Attributes: json.RawMessage(`{}`),
	}

	suite.mockService.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(authResult, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result)
	suite.NotNil(result.AuthenticatedClaims)
	suite.Equal("user123", result.AuthenticatedClaims[authnprovidercm.UserAttributeUserID])
}

// --- SearchEntityReferences tests ---

func (suite *DefaultAuthnProviderTestSuite) TestSearchEntityReferences_ListsEveryMatch() {
	filters := map[string]interface{}{"costCenter": "CC-1"}
	suite.mockService.On("SearchEntities", mock.Anything, filters).Return([]providers.Entity{
		{ID: "user-1", Category: providers.EntityCategoryUser, Type: "customer", OUID: "ou1"},
		{ID: "user-2", Category: providers.EntityCategoryUser, Type: "customer", OUID: "ou2"},
	}, nil).Once()

	refs, err := suite.provider.SearchEntityReferences(context.Background(), filters)

	suite.Nil(err)
	suite.Equal([]providers.EntityReference{
		{EntityID: "user-1", EntityCategory: "user", EntityType: "customer", OUID: "ou1"},
		{EntityID: "user-2", EntityCategory: "user", EntityType: "customer", OUID: "ou2"},
	}, refs)
}

func (suite *DefaultAuthnProviderTestSuite) TestSearchEntityReferences_NoMatchIsEmpty() {
	filters := map[string]interface{}{"costCenter": "CC-1"}
	suite.mockService.On("SearchEntities", mock.Anything, filters).Return(nil, entity.ErrEntityNotFound).Once()

	refs, err := suite.provider.SearchEntityReferences(context.Background(), filters)

	suite.Nil(err)
	suite.Empty(refs)
}

func (suite *DefaultAuthnProviderTestSuite) TestSearchEntityReferences_StoreFailureIsServerError() {
	filters := map[string]interface{}{"costCenter": "CC-1"}
	suite.mockService.On("SearchEntities", mock.Anything, filters).Return(nil, errors.New("db down")).Once()

	refs, err := suite.provider.SearchEntityReferences(context.Background(), filters)

	suite.Nil(refs)
	if suite.NotNil(err) {
		suite.Equal(tidcommon.InternalServerError.Code, err.Code)
	}
}

// --- GetEntityReference tests ---

func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_Success() {
	token := map[string]interface{}{"userID": "user123"}

	entityObj := &providers.Entity{
		ID:       "user123",
		Category: providers.EntityCategoryUser,
		Type:     "customer",
		OUID:     "ou1",
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	ref, err := suite.provider.GetEntityReference(context.Background(), token)

	suite.Nil(err)
	suite.NotNil(ref)
	suite.Equal("user123", ref.EntityID)
	suite.Equal("user", ref.EntityCategory)
	suite.Equal("customer", ref.EntityType)
	suite.Equal("ou1", ref.OUID)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_InvalidTokenFormat() {
	ref, err := suite.provider.GetEntityReference(context.Background(), "invalid-string-token")

	suite.Nil(ref)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_EntityNotFound() {
	token := map[string]interface{}{"email": "missing@example.com"}

	suite.mockService.On("IdentifyEntity", mock.Anything, token).
		Return(nil, entity.ErrEntityNotFound).Once()

	ref, err := suite.provider.GetEntityReference(context.Background(), token)

	suite.Nil(ref)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_AmbiguousEntity() {
	token := map[string]interface{}{"email": "ambiguous@example.com"}

	suite.mockService.On("IdentifyEntity", mock.Anything, token).
		Return(nil, entity.ErrAmbiguousEntity).Once()

	ref, err := suite.provider.GetEntityReference(context.Background(), token)

	suite.Nil(ref)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAmbiguousUser, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_IdentifyServerError() {
	token := map[string]interface{}{"email": "user1@example.com"}

	suite.mockService.On("IdentifyEntity", mock.Anything, token).
		Return(nil, errors.New("db error")).Once()

	ref, err := suite.provider.GetEntityReference(context.Background(), token)

	suite.Nil(ref)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_GetEntityFails() {
	token := map[string]interface{}{"userID": "user1"}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user1").
		Return(nil, errors.New("db error")).Once()

	ref, err := suite.provider.GetEntityReference(context.Background(), token)

	suite.Nil(ref)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

// --- GetAttributes tests ---

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_Success_All() {
	token := map[string]interface{}{"userID": "user123"}
	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"email":"test@example.com", "age": 30}`),
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(err)
	suite.NotNil(result)
	suite.Equal("test@example.com", result.Attributes["email"].Value)
	suite.Equal(float64(30), result.Attributes["age"].Value)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_Success_Filtered() {
	token := map[string]interface{}{"userID": "user123"}
	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: json.RawMessage(`{"email":"test@example.com", "age": 30}`),
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	reqAttrs := &providers.RequestedAttributes{
		Attributes: map[string]*providers.AttributeMetadataRequest{
			"email": nil,
		},
	}
	result, err := suite.provider.GetAttributes(context.Background(), token, reqAttrs, nil)

	suite.Nil(err)
	suite.NotNil(result)
	suite.Equal("test@example.com", result.Attributes["email"].Value)
	suite.NotContains(result.Attributes, "age")
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_MarksVerifiedContacts() {
	svc := entitymock.NewEntityServiceInterfaceMock(suite.T())
	verification := attributeverificationmock.NewAttributeVerificationServiceInterfaceMock(suite.T())
	provider := Initialize(svc, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(), verification)
	entityObj := &providers.Entity{
		ID:               "user123",
		Category:         providers.EntityCategoryUser,
		Type:             "customer",
		Attributes:       json.RawMessage(`{"email":"test@example.com","mobile":"+94771234567"}`),
		SystemAttributes: json.RawMessage(`{"attributeVerification":{}}`),
	}
	svc.On("GetEntityProfile", mock.Anything, "user123").Return(entityObj, nil).Once()
	verification.On("GetVerifiedAttributes", mock.Anything, *entityObj).
		Return(map[string]providers.VerifiedAttribute{"email": {VerifiedAt: "2026-10-27T00:00:00Z"}}).Once()

	result, err := provider.GetAttributes(context.Background(), map[string]interface{}{"userID": "user123"},
		nil, nil)

	suite.Nil(err)
	suite.True(result.Attributes["email"].AssuranceMetadataResponse.IsVerified)
	suite.False(result.Attributes["mobile"].AssuranceMetadataResponse.IsVerified)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_Consented_MarksVerifiedContacts() {
	svc := entitymock.NewEntityServiceInterfaceMock(suite.T())
	verification := attributeverificationmock.NewAttributeVerificationServiceInterfaceMock(suite.T())
	provider := Initialize(svc, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(), verification)
	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		Attributes: json.RawMessage(`{"email":"test@example.com","mobile":"+94771234567"}`),
	}
	svc.On("GetEntityProfile", mock.Anything, "user123").Return(entityObj, nil).Once()
	verification.On("GetVerifiedAttributes", mock.Anything, *entityObj).
		Return(map[string]providers.VerifiedAttribute{"email": {VerifiedAt: "2026-10-27T00:00:00Z"}}).Once()

	result, err := provider.GetAttributes(context.Background(), map[string]interface{}{"userID": "user123"},
		&providers.RequestedAttributes{Attributes: map[string]*providers.AttributeMetadataRequest{"email": nil}}, nil)

	suite.Nil(err)
	suite.True(result.Attributes["email"].AssuranceMetadataResponse.IsVerified)
	suite.NotContains(result.Attributes, "mobile")
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_MarksVerifiedContacts() {
	svc := entitymock.NewEntityServiceInterfaceMock(suite.T())
	verification := attributeverificationmock.NewAttributeVerificationServiceInterfaceMock(suite.T())
	provider := Initialize(svc, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(), verification)
	identifiers := map[string]interface{}{"username": "testuser"}
	credentials := map[string]interface{}{"password": "password123"}
	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		State:      providers.EntityStateActive,
		Attributes: json.RawMessage(`{"email":"test@example.com","mobile":"+94771234567"}`),
	}
	svc.On("AuthenticateEntity", mock.Anything, identifiers, credentials).
		Return(&entity.AuthenticateResult{EntityID: "user123", EntityCategory: providers.EntityCategoryUser,
			EntityType: "customer"}, "", nil).Once()
	svc.On("GetEntityProfile", mock.Anything, "user123").Return(entityObj, nil).Once()
	verification.On("GetVerifiedAttributes", mock.Anything, *entityObj).
		Return(map[string]providers.VerifiedAttribute{"mobile": {VerifiedAt: "2026-10-27T00:00:00Z"}}).Once()

	result, err := provider.Authenticate(context.Background(), identifiers, credentials, nil)

	suite.Nil(err)
	suite.False(result.Attributes.Attributes["email"].AssuranceMetadataResponse.IsVerified)
	suite.True(result.Attributes.Attributes["mobile"].AssuranceMetadataResponse.IsVerified)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_EmptyAttributes() {
	token := map[string]interface{}{"userID": "user123"}
	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: nil,
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(err)
	suite.NotNil(result)
	suite.Len(result.Attributes, 0)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_InvalidAttributeJSON() {
	token := map[string]interface{}{"userID": "user123"}
	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: json.RawMessage(`{invalid`),
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(entityObj, nil).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_IdentifyEntityFails() {
	token := map[string]interface{}{"email": "test@example.com"}

	suite.mockService.On("IdentifyEntity", mock.Anything, token).
		Return(nil, errors.New("db error")).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_GetEntityFails() {
	token := map[string]interface{}{"userID": "user123"}

	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(nil, errors.New("db error")).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_EntityNotFound() {
	token := map[string]interface{}{"email": "missing@example.com"}

	suite.mockService.On("IdentifyEntity", mock.Anything, token).
		Return(nil, entity.ErrEntityNotFound).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_AmbiguousEntity() {
	token := map[string]interface{}{"email": "ambiguous@example.com"}

	suite.mockService.On("IdentifyEntity", mock.Anything, token).
		Return(nil, entity.ErrAmbiguousEntity).Once()

	result, err := suite.provider.GetAttributes(context.Background(), token, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAmbiguousUser, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_InvalidTokenFormat() {
	result, err := suite.provider.GetAttributes(context.Background(), "invalid-string", nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

// --- OTP authentication tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTP_IncorrectOTP() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
			"otp":          "wrong",
		},
	}

	mockOTP.On("Authenticate", mock.Anything, "tok", "wrong").
		Return(nil, nil, &otp.ErrorIncorrectOTP).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTP_InvalidPayload() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": "not-a-map",
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTP_MissingSessionToken() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"otp": "123456",
		},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTP_MissingOTPValue() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
		},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTP_ClientError_NonIncorrectOTP() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
			"otp":          "123456",
		},
	}

	mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
		Return(nil, nil, &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			Code:             "OTHER-CLIENT-ERROR",
			Error:            tidcommon.I18nMessage{DefaultValue: "Some client error"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Some client error description"},
		}).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTP_ServerError() {
	mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"otp": map[string]interface{}{
			"sessionToken": "tok",
			"otp":          "123456",
		},
	}

	mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
		Return(nil, nil, &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			Code:             "INTERNAL",
			Error:            tidcommon.I18nMessage{DefaultValue: "Internal error"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Something went wrong"},
		}).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

// --- Magic Link authentication tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_MagicLink_AuthenticationFailed() {
	mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, nil, mockML, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"magiclink": map[string]interface{}{
			"token": "expired-token",
		},
	}

	mockML.On("Authenticate", mock.Anything, "expired-token", "").
		Return(nil, &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			Code:             "AUTHN-ML-1002",
			Error:            tidcommon.I18nMessage{DefaultValue: "Expired token"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "The magic link token has expired"},
		}).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_MagicLink_ServerError() {
	mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, nil, mockML, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"magiclink": map[string]interface{}{
			"token": "valid-token",
		},
	}

	mockML.On("Authenticate", mock.Anything, "valid-token", "").
		Return(nil, &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			Code:             "INTERNAL",
			Error:            tidcommon.I18nMessage{DefaultValue: "Internal error"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Something went wrong"},
		}).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_MagicLink_InvalidPayload() {
	mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, nil, mockML, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"magiclink": "not-a-map",
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_MagicLink_MissingToken() {
	mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
	provider := Initialize(suite.mockService, nil, nil, mockML, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"magiclink": map[string]interface{}{},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

// --- Tokenized credential authentication tests (OTP + MagicLink) ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TokenizedAuth_EntityFound() {
	setupOTP := func() (providers.AuthnProviderInterface, map[string]interface{}, map[string]interface{}) {
		mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
		token := map[string]interface{}{"mobile_number": "+1234567890"}
		mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
			Return(&authncommon.AuthnResult{
				Token:               token,
				AuthenticatedClaims: map[string]interface{}{"mobile_number": "+1234567890"},
			}, nil, nil).Once()
		creds := map[string]interface{}{
			"otp": map[string]interface{}{
				"sessionToken": "tok",
				"otp":          "123456",
			},
		}
		return Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
				suite.mockVerification),
			creds, token
	}

	setupMagicLink := func() (providers.AuthnProviderInterface, map[string]interface{}, map[string]interface{}) {
		mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
		token := map[string]interface{}{"email": "test@example.com"}
		mockML.On("Authenticate", mock.Anything, "valid-jwt-token", "").
			Return(&authncommon.AuthnResult{
				Token:               token,
				AuthenticatedClaims: map[string]interface{}{"email": "test@example.com"},
			}, nil).Once()
		creds := map[string]interface{}{
			"magiclink": map[string]interface{}{
				"token":            "valid-jwt-token",
				"subjectAttribute": "",
			},
		}
		provider := Initialize(suite.mockService, nil, nil, mockML, nil, nil, nil, nil, suite.admitAll(),
			suite.mockVerification)
		return provider, creds, token
	}

	tests := []struct {
		name  string
		setup func() (providers.AuthnProviderInterface, map[string]interface{}, map[string]interface{})
	}{
		{name: "OTP", setup: setupOTP},
		{name: "MagicLink", setup: setupMagicLink},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			provider, credentials, token := tc.setup()

			entityObj := &providers.Entity{
				ID:         "u1",
				Category:   providers.EntityCategoryUser,
				Type:       "customer",
				OUID:       "ou1",
				Attributes: json.RawMessage(`{}`),
			}

			suite.mockService.On("IdentifyEntity", mock.Anything, token).
				Return(new("u1"), nil).Once()
			suite.mockService.On("GetEntityProfile", mock.Anything, "u1").Return(entityObj, nil).Once()

			result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

			suite.Nil(err)
			suite.NotNil(result)
			suite.NotNil(result.EntityReference)
			suite.Equal("u1", result.EntityReference.EntityID)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TokenizedAuth_IdentifyEntityErrorReturnsTokens() {
	setupOTP := func() (providers.AuthnProviderInterface, map[string]interface{}, map[string]interface{}) {
		mockOTP := otpmock.NewOTPAuthnServiceInterfaceMock(suite.T())
		token := map[string]interface{}{"mobile_number": "+1234567890"}
		mockOTP.On("Authenticate", mock.Anything, "tok", "123456").
			Return(&authncommon.AuthnResult{
				Token:               token,
				AuthenticatedClaims: map[string]interface{}{"mobile_number": "+1234567890"},
			}, nil, nil).Once()
		creds := map[string]interface{}{
			"otp": map[string]interface{}{
				"sessionToken": "tok",
				"otp":          "123456",
			},
		}
		return Initialize(suite.mockService, nil, mockOTP, nil, nil, nil, nil, nil, suite.admitAll(),
				suite.mockVerification),
			creds, token
	}

	setupMagicLink := func() (providers.AuthnProviderInterface, map[string]interface{}, map[string]interface{}) {
		mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
		token := map[string]interface{}{"email": "test@example.com"}
		mockML.On("Authenticate", mock.Anything, "valid-jwt-token", "email").
			Return(&authncommon.AuthnResult{
				Token:               token,
				AuthenticatedClaims: map[string]interface{}{"email": "test@example.com"},
			}, nil).Once()
		creds := map[string]interface{}{
			"magiclink": map[string]interface{}{
				"token":            "valid-jwt-token",
				"subjectAttribute": "email",
			},
		}
		provider := Initialize(suite.mockService, nil, nil, mockML, nil, nil, nil, nil, suite.admitAll(),
			suite.mockVerification)
		return provider, creds, token
	}

	tests := []struct {
		name        string
		setup       func() (providers.AuthnProviderInterface, map[string]interface{}, map[string]interface{})
		identifyErr error
	}{
		{name: "OTP_EntityNotFound", setup: setupOTP, identifyErr: entity.ErrEntityNotFound},
		{name: "OTP_AmbiguousEntity", setup: setupOTP, identifyErr: entity.ErrAmbiguousEntity},
		{name: "MagicLink_EntityNotFound", setup: setupMagicLink, identifyErr: entity.ErrEntityNotFound},
	}

	for _, tc := range tests {
		suite.Run(tc.name, func() {
			provider, credentials, token := tc.setup()

			suite.mockService.On("IdentifyEntity", mock.Anything, token).
				Return(nil, tc.identifyErr).Once()

			result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

			suite.Nil(err)
			suite.NotNil(result)
			suite.Nil(result.EntityReference)
			suite.NotNil(result.EntityReferenceToken)
			suite.NotNil(result.AttributeToken)
		})
	}
}

// --- Passkey authentication tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Passkey_InvalidPayload() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"passkey": "not-a-passkey-struct",
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Passkey_NilPayload() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"passkey": (*passkey.PasskeyAuthenticationFinishRequest)(nil),
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

// --- OpenID4VP authentication tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OpenID4VP_InvalidPayload() {
	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeOpenID4VP: "not-a-presentation",
	}

	result, err := suite.provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

// --- Federated authentication tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_InvalidPayload() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"federated": "not-a-struct",
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_NilPayload() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"federated": (*authncommon.FederatedAuthCredential)(nil),
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_MissingIDPID() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"federated": &authncommon.FederatedAuthCredential{
			IDPType:           providers.IDPType("google"),
			AuthorizationData: authncommon.AuthorizationData{Code: "auth-code"},
		},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_MissingCode() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"federated": &authncommon.FederatedAuthCredential{
			IDPID:   "idp-1",
			IDPType: providers.IDPType("google"),
		},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_UnsupportedIDPType() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil,
		map[providers.IDPType]authncommon.FederatedAuthenticator{}, nil, suite.admitAll(), suite.mockVerification)

	credentials := map[string]interface{}{
		"federated": &authncommon.FederatedAuthCredential{
			IDPID:             "idp-1",
			IDPType:           providers.IDPType("unsupported"),
			AuthorizationData: authncommon.AuthorizationData{Code: "auth-code"},
		},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_Success() {
	extensionAuth := commonmock.NewExtensionVerifiedAuthenticatorMock(suite.T())
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, extensionAuth, suite.admitAll(),
		suite.mockVerification)
	credential := &authncommon.ExtensionVerifiedCredential{
		ConnectionID: "conn-1", Subject: "ext-42", Claims: map[string]interface{}{"email": "a@example.com"}}
	expected := &authncommon.AuthnResult{Token: map[string]interface{}{"sub": "ext-42"},
		AuthenticatedClaims: map[string]interface{}{"sub": "ext-42"}}
	extensionAuth.EXPECT().Authenticate(mock.Anything, credential).Return(expected, nil)
	suite.mockService.On("IdentifyEntity", mock.Anything, expected.Token).Return(new("local-user-1"), nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "local-user-1").Return(&providers.Entity{
		ID: "local-user-1", Category: providers.EntityCategoryUser, Type: "customer", OUID: "ou1",
		Attributes: json.RawMessage(`{}`)}, nil).Once()

	result, err := provider.Authenticate(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeExtensionVerifiedEntityID: credential}, nil)

	suite.Nil(err)
	suite.Require().NotNil(result)
	suite.Require().NotNil(result.EntityReference)
	suite.Equal("local-user-1", result.EntityReference.EntityID)
}

func (suite *DefaultAuthnProviderTestSuite) authenticateExtensionVerified(
	result *authncommon.AuthnResult) (*providers.AuthnResult, *tidcommon.ServiceError) {
	return suite.authenticateExtensionVerifiedWithClaims(result, nil)
}

// authenticateExtensionVerifiedWithClaims is authenticateExtensionVerified for a service that sent claims.
func (suite *DefaultAuthnProviderTestSuite) authenticateExtensionVerifiedWithClaims(
	result *authncommon.AuthnResult, claims map[string]interface{},
) (*providers.AuthnResult, *tidcommon.ServiceError) {
	extensionAuth := commonmock.NewExtensionVerifiedAuthenticatorMock(suite.T())
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, extensionAuth, suite.admitAll(),
		suite.mockVerification)
	extensionAuth.EXPECT().Authenticate(mock.Anything, mock.Anything).Return(result, nil)
	return provider.Authenticate(context.Background(), nil, map[string]interface{}{
		authnprovidercm.CredentialTypeExtensionVerifiedEntityID: &authncommon.ExtensionVerifiedCredential{
			ConnectionID: "conn-1", Subject: "ext-42", Claims: claims}}, nil)
}

func (suite *DefaultAuthnProviderTestSuite) expectUserProfile(id string, category providers.EntityCategory) {
	suite.mockService.On("GetEntityProfile", mock.Anything, id).Return(&providers.Entity{
		ID: id, Category: category, Type: "customer", OUID: "ou1", Attributes: json.RawMessage(`{}`)}, nil)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_UsernameNamesTheLocalUser() {
	suite.mockService.On("IdentifyEntity", mock.Anything, map[string]interface{}{"username": "alice"}).
		Return(new("u1"), nil).Once()
	suite.expectUserProfile("u1", providers.EntityCategoryUser)

	result, err := suite.authenticateExtensionVerified(&authncommon.AuthnResult{
		Token: map[string]interface{}{"sub": "ext-42",
			authnprovidercm.AccountLinkingFiltersKey: []map[string]interface{}{{"username": "alice"}}},
		AuthenticatedClaims: map[string]interface{}{"sub": "ext-42", "username": "alice"},
	})

	suite.Nil(err)
	suite.Require().NotNil(result.EntityReference)
	suite.Equal("u1", result.EntityReference.EntityID, "a trusted username signs the local user in without a link")
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_NoLinkingFilterMatchesNoOne() {
	suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return(nil, entity.ErrEntityNotFound).Once()

	result, err := suite.authenticateExtensionVerified(&authncommon.AuthnResult{
		Token:               map[string]interface{}{"sub": "ext-42", "federatedIdpID": "conn-1"},
		AuthenticatedClaims: map[string]interface{}{"username": "admin"},
	})

	suite.Nil(err)
	suite.Nil(result.EntityReference, "a configured linking rule that built no filter does not fall back to username")
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything,
		map[string]interface{}{"username": "admin"})
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_UserIDNamesTheLocalUser() {
	suite.expectUserProfile("u7", providers.EntityCategoryUser)

	result, err := suite.authenticateExtensionVerifiedWithClaims(&authncommon.AuthnResult{
		Token:               map[string]interface{}{"sub": "ext-42"},
		AuthenticatedClaims: map[string]interface{}{"username": "ignored"},
	}, map[string]interface{}{"userID": "u7"})

	suite.Nil(err)
	suite.Equal("u7", result.EntityReference.EntityID, "a user ID wins over the username")
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_LinkingFiltersNameTheLocalUser() {
	filter := map[string]interface{}{"email": "alice@example.com"}
	suite.mockService.On("IdentifyEntity", mock.Anything, filter).Return(new("u1"), nil).Once()
	suite.expectUserProfile("u1", providers.EntityCategoryUser)

	result, err := suite.authenticateExtensionVerified(&authncommon.AuthnResult{
		Token: map[string]interface{}{"sub": "ext-42",
			authnprovidercm.AccountLinkingFiltersKey: []map[string]interface{}{filter}},
		AuthenticatedClaims: map[string]interface{}{"username": "someone-else", "email": "alice@example.com"},
	})

	suite.Nil(err)
	suite.Equal("u1", result.EntityReference.EntityID, "the connection's linking attributes replace username")
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_NoMatchLeavesTheIdentityUnresolved() {
	suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return(nil, entity.ErrEntityNotFound).Twice()

	result, err := suite.authenticateExtensionVerified(&authncommon.AuthnResult{
		Token: map[string]interface{}{"sub": "ext-42", "federatedIdpID": "conn-1",
			authnprovidercm.AccountLinkingFiltersKey: []map[string]interface{}{{"username": "nobody"}}},
		AuthenticatedClaims: map[string]interface{}{"username": "nobody"},
	})

	suite.Nil(err)
	suite.Nil(result.EntityReference, "no local user matched, so a provisioning step may create one")
	suite.NotNil(result.EntityReferenceToken)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_AmbiguousMatchIsRefused() {
	suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil, entity.ErrAmbiguousEntity).Once()

	result, err := suite.authenticateExtensionVerified(&authncommon.AuthnResult{
		Token: map[string]interface{}{"sub": "ext-42",
			authnprovidercm.AccountLinkingFiltersKey: []map[string]interface{}{{"username": "alice"}}},
		AuthenticatedClaims: map[string]interface{}{"username": "alice"},
	})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAmbiguousUser, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_NonUserEntityIsRefused() {
	suite.expectUserProfile("agent-1", providers.EntityCategoryAgent)

	result, err := suite.authenticateExtensionVerifiedWithClaims(&authncommon.AuthnResult{
		Token:               map[string]interface{}{"sub": "ext-42"},
		AuthenticatedClaims: map[string]interface{}{},
	}, map[string]interface{}{"userID": "agent-1"})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_UnknownUserIDIsRefused() {
	suite.mockService.On("GetEntityProfile", mock.Anything, "ghost").Return(nil, entity.ErrEntityNotFound).Once()

	result, err := suite.authenticateExtensionVerifiedWithClaims(&authncommon.AuthnResult{
		Token:               map[string]interface{}{"sub": "ext-42", "federatedIdpID": "conn-1"},
		AuthenticatedClaims: map[string]interface{}{},
	}, map[string]interface{}{"userID": "ghost"})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, err.Code,
		"a named user that does not exist cannot fall through to a user the identity's recorded links name")
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_ErrorsAreClassified() {
	cases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{"ClientError", &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "X-1"},
			authnprovidercm.ErrorCodeAuthenticationFailed},
		{"ServerError", &tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			extensionAuth := commonmock.NewExtensionVerifiedAuthenticatorMock(suite.T())
			provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, extensionAuth, suite.admitAll(),
				suite.mockVerification)
			extensionAuth.EXPECT().Authenticate(mock.Anything, mock.Anything).Return(nil, tc.svcErr)

			result, err := provider.Authenticate(context.Background(), nil, map[string]interface{}{
				authnprovidercm.CredentialTypeExtensionVerifiedEntityID: &authncommon.ExtensionVerifiedCredential{
					ConnectionID: "conn-1", Subject: "ext-42"}}, nil)

			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(tc.wantCode, err.Code)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ExtensionVerified_UnavailableIsAServerError() {
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	result, err := provider.Authenticate(context.Background(), nil, map[string]interface{}{
		authnprovidercm.CredentialTypeExtensionVerifiedEntityID: &authncommon.ExtensionVerifiedCredential{
			ConnectionID: "conn-1", Subject: "ext-42"}}, nil)

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(tidcommon.ServerErrorType, err.Type)
}

// --- Passkey success/error tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Passkey_Success() {
	passkeyToken := map[string]interface{}{"userID": "pk-user-1"}
	suite.mockPasskey.On("FinishAuthentication", mock.Anything, mock.Anything).
		Return(&authncommon.AuthnResult{
			Token:               passkeyToken,
			AuthenticatedClaims: map[string]interface{}{"userID": "pk-user-1"},
		}, nil).Once()
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"passkey": &passkey.PasskeyAuthenticationFinishRequest{
			CredentialID: "cred-1",
		},
	}

	entityObj := &providers.Entity{
		ID:         "pk-user-1",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: json.RawMessage(`{}`),
	}

	suite.mockService.On("GetEntityProfile", mock.Anything, "pk-user-1").
		Return(entityObj, nil).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result)
	suite.NotNil(result.EntityReference)
	suite.Equal("pk-user-1", result.EntityReference.EntityID)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Passkey_AuthFailed() {
	suite.mockPasskey.On("FinishAuthentication", mock.Anything, mock.Anything).
		Return(nil, &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			Code:             "PASSKEY-001",
			Error:            tidcommon.I18nMessage{DefaultValue: "Passkey auth failed"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Invalid passkey credential"},
		}).Once()
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"passkey": &passkey.PasskeyAuthenticationFinishRequest{
			CredentialID: "cred-1",
		},
	}

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, err.Code)
}

// --- Federated success/error tests ---

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_Success() {
	fedToken := map[string]interface{}{"sub": "fed-sub-1"}
	suite.mockFederated.On("Authenticate", mock.Anything, "idp-1",
		authncommon.AuthorizationData{Code: "auth-code"}).
		Return(&authncommon.AuthnResult{
			Token:               fedToken,
			AuthenticatedClaims: map[string]interface{}{"sub": "fed-sub-1"},
		}, nil).Once()
	federatedAuths := map[providers.IDPType]authncommon.FederatedAuthenticator{
		providers.IDPType("google"): suite.mockFederated,
	}
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, federatedAuths, nil, suite.admitAll(),
		suite.mockVerification)

	credentials := map[string]interface{}{
		"federated": &authncommon.FederatedAuthCredential{
			IDPID:             "idp-1",
			IDPType:           providers.IDPType("google"),
			AuthorizationData: authncommon.AuthorizationData{Code: "auth-code"},
		},
	}

	entityObj := &providers.Entity{
		ID:         "fed-user-1",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: json.RawMessage(`{}`),
	}

	suite.mockService.On("IdentifyEntity", mock.Anything, fedToken).
		Return(new("fed-user-1"), nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "fed-user-1").
		Return(entityObj, nil).Once()

	result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result)
	suite.NotNil(result.EntityReference)
	suite.Equal("fed-user-1", result.EntityReference.EntityID)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_Federated_Errors() {
	testCases := []struct {
		name         string
		federatedErr *tidcommon.ServiceError
		expectedCode string
	}{
		{"ClientError", &tidcommon.ServiceError{
			Type:             tidcommon.ClientErrorType,
			Code:             "FED-001",
			Error:            tidcommon.I18nMessage{DefaultValue: "Fed auth failed"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Invalid auth code"},
		}, authnprovidercm.ErrorCodeAuthenticationFailed},
		{"TokenRequestRejected", &authncommon.ErrorTokenRequestRejected,
			authnprovidercm.ErrorCodeTokenRequestRejected},
		{"ServerError", &tidcommon.ServiceError{
			Type:             tidcommon.ServerErrorType,
			Code:             "INTERNAL",
			Error:            tidcommon.I18nMessage{DefaultValue: "Internal error"},
			ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Something went wrong"},
		}, tidcommon.InternalServerError.Code},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockFederated.On("Authenticate", mock.Anything, "idp-1",
				authncommon.AuthorizationData{Code: "auth-code"}).
				Return(nil, tc.federatedErr).Once()
			federatedAuths := map[providers.IDPType]authncommon.FederatedAuthenticator{
				providers.IDPType("google"): suite.mockFederated,
			}
			provider := Initialize(suite.mockService, nil, nil, nil, nil, nil, federatedAuths, nil,
				suite.admitAll(),
				suite.mockVerification)

			credentials := map[string]interface{}{
				"federated": &authncommon.FederatedAuthCredential{
					IDPID:             "idp-1",
					IDPType:           providers.IDPType("google"),
					AuthorizationData: authncommon.AuthorizationData{Code: "auth-code"},
				},
			}

			result, err := provider.Authenticate(context.Background(), nil, credentials, nil)

			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(tc.expectedCode, err.Code)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateAuthentication_Passkey() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)
	req := &passkey.PasskeyAuthenticationStartRequest{UserID: "user123", RelyingPartyID: "example.com"}
	startData := &passkey.PasskeyAuthenticationStartData{SessionToken: "sess-1"}
	suite.mockPasskey.On("StartAuthentication", mock.Anything, req).Return(startData, nil).Once()

	result, err := provider.InitiateAuthentication(context.Background(), passkey.CredentialType, req, nil)

	suite.Nil(err)
	suite.Equal(startData, result)
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateAuthentication_UnsupportedType() {
	result, err := suite.provider.InitiateAuthentication(context.Background(), "otp", nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.ServerErrorType, err.Type)
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateAuthentication_InvalidPayload() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	result, err := provider.InitiateAuthentication(context.Background(), passkey.CredentialType, "bad", nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateEnrollment_Passkey() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)
	req := &passkey.PasskeyRegistrationStartRequest{UserID: "user123", RelyingPartyID: "example.com"}
	startData := &passkey.PasskeyRegistrationStartData{SessionToken: "sess-1"}
	suite.mockPasskey.On("StartRegistration", mock.Anything, req).Return(startData, nil).Once()

	result, err := provider.InitiateEnrollment(context.Background(), passkey.CredentialType, req, nil)

	suite.Nil(err)
	suite.Equal(startData, result)
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateEnrollment_InvalidPayload() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	result, err := provider.InitiateEnrollment(context.Background(), passkey.CredentialType, 42, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_PasskeyKeepsAStatedSuspension() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)
	startReq := &passkey.PasskeyRegistrationStartRequest{UserID: "user123", RelyingPartyID: "example.com"}
	finishReq := &passkey.PasskeyRegistrationFinishRequest{CredentialID: "cred-1"}

	for passkeyErr, wantCode := range map[*tidcommon.ServiceError]string{
		&authncommon.ErrorAccountSuspended: authnprovidercm.ErrorCodeAccountSuspended,
		&passkey.ErrorInvalidSessionToken:  authnprovidercm.ErrorCodeEnrollmentFailed,
	} {
		suite.mockPasskey.On("StartRegistration", mock.Anything, startReq).Return(nil, passkeyErr).Once()
		suite.mockPasskey.On("FinishRegistration", mock.Anything, finishReq).Return(nil, passkeyErr).Once()

		_, err := provider.InitiateEnrollment(context.Background(), passkey.CredentialType, startReq, nil)
		suite.Require().NotNil(err)
		suite.Equal(wantCode, err.Code)

		_, err = provider.Enroll(context.Background(), nil,
			map[string]interface{}{"passkey": finishReq}, nil)
		suite.Require().NotNil(err)
		suite.Equal(wantCode, err.Code)
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_Passkey_Success() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)
	req := &passkey.PasskeyRegistrationFinishRequest{CredentialID: "cred-1"}
	credentials := map[string]interface{}{"passkey": req}
	suite.mockPasskey.On("FinishRegistration", mock.Anything, req).
		Return(&authncommon.AuthnResult{
			Token:               map[string]interface{}{"userID": "user123"},
			AuthenticatedClaims: map[string]interface{}{"userID": "user123"},
		}, nil).Once()

	entityObj := &providers.Entity{
		ID:         "user123",
		Category:   providers.EntityCategoryUser,
		Type:       "customer",
		OUID:       "ou1",
		Attributes: json.RawMessage(`{}`),
	}
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").Return(entityObj, nil).Once()

	result, err := provider.Enroll(context.Background(), nil, credentials, nil)

	suite.Nil(err)
	suite.NotNil(result.EntityReference)
	suite.Equal("user123", result.EntityReference.EntityID)
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_NilCredentials() {
	result, err := suite.provider.Enroll(context.Background(), nil, nil, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeEnrollmentFailed, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_Passkey_InvalidPayload() {
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)
	credentials := map[string]interface{}{"passkey": "not-a-request-struct"}

	result, err := provider.Enroll(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_UnsupportedCredential() {
	credentials := map[string]interface{}{"unsupported": "x"}

	result, err := suite.provider.Enroll(context.Background(), nil, credentials, nil)

	suite.Nil(result)
	suite.NotNil(err)
	suite.Equal(tidcommon.ServerErrorType, err.Type)
}

// TestDispatchKeysAreInternalCredentialTypes keeps the credentials authentication API's reject list
// in step with what this provider dispatches on. A key dispatched here but missing from
// InternalCredentialTypes would be selectable by any API client. The dispatch is an if chain rather
// than a table, so both sides are read from the source and compared by constant name.
func (suite *DefaultAuthnProviderTestSuite) TestDispatchKeysAreInternalCredentialTypes() {
	dispatched := suite.dispatchedCredentialConstants("default_authn_provider.go",
		"authenticateWithCredential")
	reserved := suite.listedCredentialConstants("../common/constants.go", "InternalCredentialTypes")

	for _, name := range dispatched {
		suite.Contains(reserved, name,
			"authnprovidercm.%s is dispatched by the default provider but is not listed in "+
				"InternalCredentialTypes, so the credentials authentication API would accept it", name)
	}
}

// dispatchedCredentialConstants returns the authnprovidercm constant names used to index the
// credentials map inside the named function.
func (suite *DefaultAuthnProviderTestSuite) dispatchedCredentialConstants(
	filename, funcName string) []string {
	var fn *ast.FuncDecl
	for _, decl := range suite.parseFile(filename).Decls {
		if decl, ok := decl.(*ast.FuncDecl); ok && decl.Name.Name == funcName {
			fn = decl
			break
		}
	}
	suite.Require().NotNil(fn, "function %s not found in %s", funcName, filename)

	var names []string
	ast.Inspect(fn, func(node ast.Node) bool {
		index, ok := node.(*ast.IndexExpr)
		if !ok {
			return true
		}
		if operand, ok := index.X.(*ast.Ident); !ok || operand.Name != "credentials" {
			return true
		}
		if key, ok := index.Index.(*ast.SelectorExpr); ok {
			if pkg, ok := key.X.(*ast.Ident); ok && pkg.Name == "authnprovidercm" {
				names = append(names, key.Sel.Name)
			}
		}
		return true
	})
	suite.Require().NotEmpty(names, "no credential dispatch keys found in %s", funcName)
	return names
}

// listedCredentialConstants returns the constant names listed in the named []string variable.
func (suite *DefaultAuthnProviderTestSuite) listedCredentialConstants(
	filename, varName string) []string {
	var names []string
	for _, decl := range suite.parseFile(filename).Decls {
		decl, ok := decl.(*ast.GenDecl)
		if !ok || decl.Tok != token.VAR {
			continue
		}
		for _, spec := range decl.Specs {
			spec, ok := spec.(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || spec.Names[0].Name != varName ||
				len(spec.Values) != 1 {
				continue
			}
			literal, ok := spec.Values[0].(*ast.CompositeLit)
			suite.Require().True(ok, "%s is not a composite literal", varName)
			for _, element := range literal.Elts {
				if element, ok := element.(*ast.Ident); ok {
					names = append(names, element.Name)
				}
			}
		}
	}
	suite.Require().NotEmpty(names, "variable %s not found in %s", varName, filename)
	return names
}

// parseFile parses a source file relative to this package's directory.
func (suite *DefaultAuthnProviderTestSuite) parseFile(filename string) *ast.File {
	file, err := parser.ParseFile(token.NewFileSet(), filename, nil, 0)
	suite.Require().NoError(err, "failed to parse %s", filename)
	return file
}

// --- StoreAccountLink ---

func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_ResolvesTokenAndDelegates() {
	suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	entityResult := &providers.Entity{ID: "user123", Category: providers.EntityCategoryUser, Type: "customer"}
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").Return(entityResult, nil)
	suite.mockService.On("LinkAccount", mock.Anything, "user123", "idp-a", "sub-1").Return(nil)

	token := map[string]interface{}{"userID": "user123"}
	suite.Nil(suite.provider.StoreAccountLink(context.Background(), token, "idp-a", "sub-1"))
}

func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_UnresolvableTokenIsClientError() {
	suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil, entity.ErrEntityNotFound)

	token := map[string]interface{}{"email": "nobody@example.com"}
	svcErr := suite.provider.StoreAccountLink(context.Background(), token, "idp-a", "sub-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ClientErrorType, svcErr.Type)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_RejectsNonMapToken() {
	svcErr := suite.provider.StoreAccountLink(context.Background(), "not-a-map", "idp-a", "sub-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeInvalidToken, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_RejectsEmptyIdentity() {
	token := map[string]interface{}{"userID": "user123"}
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest,
		suite.provider.StoreAccountLink(context.Background(), token, "", "sub-1").Code)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest,
		suite.provider.StoreAccountLink(context.Background(), token, "idp-a", "").Code)
}

// Reaching the link limit is about the user's own data, so it is a client error.
func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_LinkLimitIsClientError() {
	entityResult := &providers.Entity{ID: "user123", Category: providers.EntityCategoryUser, Type: "customer"}
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").Return(entityResult, nil)
	suite.mockService.On("LinkAccount", mock.Anything, "user123", "idp-a", "sub-1").
		Return(fmt.Errorf("%w: too many", entity.ErrIndexedValueLimitExceeded))

	token := map[string]interface{}{"userID": "user123"}
	svcErr := suite.provider.StoreAccountLink(context.Background(), token, "idp-a", "sub-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ClientErrorType, svcErr.Type)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, svcErr.Code)
}

// A declarative user is not written to, and the not-implemented code lets the sign-in complete.
func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_DeclarativeUserIsNotImplemented() {
	entityResult := &providers.Entity{ID: "user123", Category: providers.EntityCategoryUser,
		Type: "customer", IsReadOnly: true}
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").Return(entityResult, nil)

	token := map[string]interface{}{"userID": "user123"}
	svcErr := suite.provider.StoreAccountLink(context.Background(), token, "idp-a", "sub-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ClientErrorType, svcErr.Type)
	suite.Equal(authnprovidercm.ErrorCodeNotImplemented, svcErr.Code)
	suite.mockService.AssertNotCalled(suite.T(), "LinkAccount", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

// A storage failure is the provider's own problem, not the caller's.
func (suite *DefaultAuthnProviderTestSuite) TestStoreAccountLink_StoreFailureIsServerError() {
	entityResult := &providers.Entity{ID: "user123", Category: providers.EntityCategoryUser, Type: "customer"}
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").Return(entityResult, nil)
	suite.mockService.On("LinkAccount", mock.Anything, "user123", "idp-a", "sub-1").
		Return(errors.New("boom"))

	token := map[string]interface{}{"userID": "user123"}
	svcErr := suite.provider.StoreAccountLink(context.Background(), token, "idp-a", "sub-1")
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ServerErrorType, svcErr.Type)
}

// --- federated token resolution ---

func federatedToken(extra map[string]interface{}) map[string]interface{} {
	token := map[string]interface{}{
		authnprovidercm.UserAttributeFederatedIdpID: "idp-a",
		authnprovidercm.ClaimSub:                    "sub-1",
	}
	for k, v := range extra {
		token[k] = v
	}
	return token
}

func (suite *DefaultAuthnProviderTestSuite) federatedAuthResult(
	token map[string]interface{},
) (*providers.AuthnResult, *tidcommon.ServiceError) {
	suite.mockFederated.On("Authenticate", mock.Anything, "idp-a", mock.Anything).
		Return(&authncommon.AuthnResult{Token: token}, nil)
	provider := Initialize(suite.mockService, nil, nil, nil, nil, nil,
		map[providers.IDPType]authncommon.FederatedAuthenticator{providers.IDPTypeOAuth: suite.mockFederated},
		nil, suite.admitAll(), suite.mockVerification)

	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeFederated: &authncommon.FederatedAuthCredential{
			IDPID:             "idp-a",
			IDPType:           providers.IDPTypeOAuth,
			AuthorizationData: authncommon.AuthorizationData{Code: "code"},
		},
	}
	return provider.Authenticate(context.Background(), nil, credentials, nil)
}

func (suite *DefaultAuthnProviderTestSuite) TestFederatedToken_ResolvesThroughRecordedLink() {
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").Return([]string{"user123"}, nil)
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(&providers.Entity{ID: "user123", Category: providers.EntityCategoryUser, Type: "customer"}, nil)

	result, svcErr := suite.federatedAuthResult(federatedToken(nil))
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(result.EntityReference)
	suite.Equal("user123", result.EntityReference.EntityID)
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

// A federated sign-in reports the identity it verified, and an attribute token rather than loaded
// attributes, so the attributes load after the authn provider manager syncs the account.
func (suite *DefaultAuthnProviderTestSuite) TestFederatedSignIn_ReportsIdentityAndAttributeToken() {
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").Return([]string{"user123"}, nil)
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(&providers.Entity{ID: "user123", Category: providers.EntityCategoryUser, Type: "customer"}, nil)

	result, svcErr := suite.federatedAuthResult(federatedToken(nil))
	suite.Require().Nil(svcErr)
	suite.Equal(&providers.FederatedIdentity{IdpID: "idp-a", Sub: "sub-1"}, result.FederatedIdentity)
	suite.Nil(result.Attributes)
	suite.Equal(map[string]interface{}{authnprovidercm.UserAttributeUserID: "user123"}, result.AttributeToken)
	suite.mockService.AssertNotCalled(suite.T(), "UpdateAttributes", mock.Anything, mock.Anything, mock.Anything)
	suite.mockVerification.AssertNotCalled(suite.T(), "GetVerifiedAttributes", mock.Anything, mock.Anything)
}

// A recorded link is the only thing that authenticates a federated sign-in here. With none, the
// token comes back untouched for the flow to match on attributes, verify or provision against, even
// when the token carries account-linking attributes that would match an existing user.
func (suite *DefaultAuthnProviderTestSuite) TestFederatedToken_NoLinkPassesTokenThrough() {
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").Return([]string{}, nil)

	token := federatedToken(map[string]interface{}{"email": "user@example.com"})
	result, svcErr := suite.federatedAuthResult(token)
	suite.Require().Nil(svcErr)
	suite.Nil(result.EntityReference)
	suite.Equal(token, result.EntityReferenceToken)
	suite.Equal(token, result.AttributeToken)
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
	suite.mockService.AssertNotCalled(suite.T(), "LinkAccount",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Several users holding the link is for the flow to settle by letting the user pick, so the token is
// handed back as it is for an identity with no link.
func (suite *DefaultAuthnProviderTestSuite) TestFederatedToken_SeveralLinksPassTokenThrough() {
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").
		Return([]string{"user-1", "user-2"}, nil)

	token := federatedToken(nil)
	result, svcErr := suite.federatedAuthResult(token)
	suite.Require().Nil(svcErr)
	suite.Nil(result.EntityReference)
	suite.Equal(token, result.EntityReferenceToken)
	suite.mockService.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestFederatedToken_LinkLookupFailureIsServerError() {
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").
		Return(nil, errors.New("db down"))

	_, svcErr := suite.federatedAuthResult(federatedToken(nil))
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ServerErrorType, svcErr.Type)
}

// GetEntityReference and GetAttributes both resolve whatever token the AuthUser carries. A federated
// token resolves only through its recorded links, never through IdentifyEntity, which would scan
// for keys no index can answer.
func (suite *DefaultAuthnProviderTestSuite) TestGetEntityReference_FederatedTokenResolvesThroughLinks() {
	for name, tc := range map[string]struct {
		linkedIDs []string
		wantCode  string
		wantID    string
	}{
		"no link":       {linkedIDs: []string{}, wantCode: authnprovidercm.ErrorCodeUserNotFound},
		"one link":      {linkedIDs: []string{"user-1"}, wantID: "user-1"},
		"several links": {linkedIDs: []string{"user-1", "user-2"}, wantCode: authnprovidercm.ErrorCodeAmbiguousUser},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").
				Return(tc.linkedIDs, nil).Once()
			if tc.wantID != "" {
				suite.mockService.On("GetEntityProfile", mock.Anything, tc.wantID).
					Return(&providers.Entity{ID: tc.wantID, Category: providers.EntityCategoryUser}, nil).Once()
			}

			ref, svcErr := suite.provider.GetEntityReference(context.Background(), federatedToken(nil))

			if tc.wantCode != "" {
				suite.Require().NotNil(svcErr)
				suite.Equal(tc.wantCode, svcErr.Code)
			} else {
				suite.Require().Nil(svcErr)
				suite.Equal(tc.wantID, ref.EntityID)
			}
			suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestGetAttributes_FederatedTokenReportsNotFound() {
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-a", "sub-1").Return([]string{}, nil)

	_, svcErr := suite.provider.GetAttributes(context.Background(), federatedToken(nil), nil, nil)
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeUserNotFound, svcErr.Code)
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

// An unlinked federated identity resolves to nobody here: the token is handed back on both sides
// and the authenticated claims ride along, so the flow can match, verify or provision on it. The
// provider never matches on attributes, so IdentifyEntity is not consulted for a federated token.
func (suite *DefaultAuthnProviderTestSuite) TestBuildAuthnResult_UnlinkedFederatedTokenPassesThrough() {
	token := map[string]interface{}{
		"federatedIdpId": "idp-github",
		"sub":            "sub-github",
		"email":          "u@example.com",
	}
	claims := map[string]interface{}{"email": "u@example.com"}
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-github", "sub-github").
		Return([]string{}, nil)

	result, svcErr := suite.provider.(*defaultAuthnProvider).buildAuthnResult(context.Background(),
		&authncommon.AuthnResult{Token: token, AuthenticatedClaims: claims}, true)

	assert.Nil(suite.T(), svcErr)
	assert.Nil(suite.T(), result.EntityReference)
	assert.Nil(suite.T(), result.Attributes)
	assert.Equal(suite.T(), token, result.EntityReferenceToken)
	assert.Equal(suite.T(), token, result.AttributeToken)
	assert.Equal(suite.T(), providers.AuthenticatedClaims(claims), result.AuthenticatedClaims)
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

// A recorded link is the previous verification, so it authenticates regardless.
func (suite *DefaultAuthnProviderTestSuite) TestBuildAuthnResult_LinkHitStillAuthenticates() {
	token := map[string]interface{}{"federatedIdpId": "idp-github", "sub": "sub-github"}
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "idp-github", "sub-github").
		Return([]string{"user-1"}, nil)
	suite.mockService.On("GetEntityProfile", mock.Anything, "user-1").
		Return(&providers.Entity{ID: "user-1", Type: "person", OUID: "ou-1"}, nil)

	result, svcErr := suite.provider.(*defaultAuthnProvider).buildAuthnResult(context.Background(),
		&authncommon.AuthnResult{Token: token}, true)

	assert.Nil(suite.T(), svcErr)
	if assert.NotNil(suite.T(), result.EntityReference) {
		assert.Equal(suite.T(), "user-1", result.EntityReference.EntityID)
	}
}

// otpCredentials returns an OTP step's credentials for session-1.
func otpCredentials(code string) map[string]interface{} {
	return map[string]interface{}{
		authnprovidercm.CredentialTypeOTP: map[string]interface{}{"sessionToken": "session-1", "otp": code},
	}
}

// provisionedEntity returns the credential that binds an entity by ID.
func provisionedEntity(entityID string) map[string]interface{} {
	return map[string]interface{}{authnprovidercm.CredentialTypeProvisionedEntityID: entityID}
}

// admitAll returns a governance mock that admits every identity.
func (suite *DefaultAuthnProviderTestSuite) admitAll() *identitygovernancemock.IdentityGovernanceServiceInterfaceMock {
	admitted := providers.AccessDecision{Admitted: true}
	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().AdmitAuthenticationStep(mock.Anything, mock.Anything, mock.Anything).
		Return(admitted, nil).Maybe()
	governance.EXPECT().EvaluateAccess(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(admitted, nil).Maybe()
	governance.EXPECT().RecordFailure(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(admitted, nil).Maybe()
	return governance
}

// governedProvider builds the provider over the suite's entity, OTP and governance mocks.
func (suite *DefaultAuthnProviderTestSuite) governedProvider() providers.AuthnProviderInterface {
	return Initialize(suite.mockService, nil, suite.mockOTP, nil, nil, nil, nil, nil, suite.mockGovernance,
		suite.mockVerification)
}

// authenticate runs an attempt for alice through the governed provider.
func (suite *DefaultAuthnProviderTestSuite) authenticate(ctx context.Context,
	credentials map[string]interface{}) *tidcommon.ServiceError {
	_, svcErr := suite.governedProvider().Authenticate(ctx,
		map[string]interface{}{"username": "alice"}, credentials, nil)
	return svcErr
}

// expectVerified makes the credential comparison succeed for entityID.
func (suite *DefaultAuthnProviderTestSuite) expectVerified(entityID string, credentials map[string]interface{}) {
	suite.mockService.On("AuthenticateEntity", mock.Anything, mock.Anything, credentials).
		Return(&entity.AuthenticateResult{
			EntityID:       entityID,
			EntityCategory: providers.EntityCategoryUser,
			EntityType:     "person",
		}, "", nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, entityID).
		Return(&providers.Entity{
			ID:         entityID,
			Category:   providers.EntityCategoryUser,
			Type:       "person",
			Attributes: json.RawMessage(`{}`),
		}, nil).Once()
}

// expectProvenMismatch makes the credential comparison fail with evidence naming u1.
func (suite *DefaultAuthnProviderTestSuite) expectProvenMismatch(credentials map[string]interface{}) {
	suite.mockService.On("AuthenticateEntity", mock.Anything, mock.Anything, credentials).
		Return(nil, "u1",
			entity.ErrAuthenticationFailed).Once()
}

// expectCodeVerified makes the OTP 123456 of session-1 verify for entityID.
func (suite *DefaultAuthnProviderTestSuite) expectCodeVerified(entityID string) {
	suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "123456").
		Return(&authncommon.AuthnResult{
			Token: map[string]interface{}{authnprovidercm.UserAttributeUserID: entityID},
		}, (*otp.VerificationFailure)(nil), (*tidcommon.ServiceError)(nil)).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, entityID).
		Return(&providers.Entity{ID: entityID, Attributes: json.RawMessage(`{}`)}, nil).Once()
}

// assertNothingRecorded asserts that no failure reached governance.
func (suite *DefaultAuthnProviderTestSuite) assertNothingRecorded() {
	suite.mockGovernance.AssertNotCalled(suite.T(), "RecordFailure",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// assertNothingChecked asserts that no authentication step reached governance.
func (suite *DefaultAuthnProviderTestSuite) assertNothingChecked() {
	suite.mockGovernance.AssertNotCalled(suite.T(), "AdmitAuthenticationStep",
		mock.Anything, mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_HeldAccountIsRefused() {
	credentials := map[string]interface{}{"password": "correct"}
	suite.expectVerified("held-1", credentials)
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "held-1",
		providers.AuthenticationMethodCredential).
		Return(providers.AccessDecision{Admitted: false}, nil).Once()

	svcErr := suite.authenticate(context.Background(), credentials)
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, svcErr.Code,
		"a refusal that names no hold is the wrong-password answer")
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_StatedHoldKeepsItsOwnCode() {
	credentials := map[string]interface{}{"password": "correct"}
	suite.expectVerified("held-1", credentials)
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "held-1",
		providers.AuthenticationMethodCredential).
		Return(providers.AccessDecision{
			Admitted: false,
			Reason:   providers.AccessRefusalReasonSuspended,
		}, nil).Once()

	svcErr := suite.authenticate(context.Background(), credentials)
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAccountSuspended, svcErr.Code)
	suite.Equal(tidcommon.ClientErrorType, svcErr.Type)
}

func (suite *DefaultAuthnProviderTestSuite) TestRefusal_ReasonPicksTheHeldCode() {
	suspended := refusal(providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended})
	locked := refusal(providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked})
	plain := refusal(providers.AccessDecision{})

	suite.Equal(authnprovidercm.ErrorCodeAccountSuspended, suspended.Code)
	suite.Equal(authnprovidercm.ErrorCodeAccountLocked, locked.Code)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, plain.Code)
	suite.Equal(tidcommon.ClientErrorType, suspended.Type)
	suite.Equal(tidcommon.ClientErrorType, locked.Type)
}

func (suite *DefaultAuthnProviderTestSuite) TestRefusal_UnknownReasonStatesNothing() {
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed,
		refusal(providers.AccessDecision{Reason: "some_future_hold"}).Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_AdmittedAuthenticationSucceeds() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := map[string]interface{}{"password": "correct"}
	suite.expectVerified("u1", credentials)
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.MatchedBy(security.IsRuntimeContext), "u1",
		providers.AuthenticationMethodCredential).
		Return(admitted, nil).Once()

	suite.Nil(suite.authenticate(context.Background(), credentials))
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_HeldAccountGetsOneAnswerWhateverThePassword() {
	heldReasons := []struct {
		name   string
		reason providers.AccessRefusalReason
	}{
		{name: "locked", reason: providers.AccessRefusalReasonLocked},
		{name: "suspended", reason: providers.AccessRefusalReasonSuspended},
	}
	for _, held := range heldReasons {
		reason := held.reason
		suite.Run(held.name, func() {
			suite.SetupTest()
			held := providers.AccessDecision{Reason: reason}
			suite.expectProvenMismatch(map[string]interface{}{"password": "wrong"})
			suite.mockGovernance.On("RecordFailure", mock.MatchedBy(security.IsRuntimeContext), "u1",
				providers.AccessPlaneAuthentication, providers.AuthenticationMethodCredential).Return(held, nil).Once()
			correct := map[string]interface{}{"password": "correct"}
			suite.expectVerified("u1", correct)
			suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1",
				providers.AuthenticationMethodCredential).
				Return(held, nil).Once()

			wrongAnswer := suite.authenticate(context.Background(), map[string]interface{}{"password": "wrong"})
			correctAnswer := suite.authenticate(context.Background(), correct)

			suite.Require().NotNil(wrongAnswer)
			suite.Equal(refusal(held).Code, wrongAnswer.Code)
			suite.Equal(correctAnswer, wrongAnswer, "a wrong and a correct password must get the same answer")
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_HeldAccountGetsOneAnswerWhateverTheCode() {
	heldReasons := []struct {
		name   string
		reason providers.AccessRefusalReason
	}{
		{name: "locked", reason: providers.AccessRefusalReasonLocked},
		{name: "suspended", reason: providers.AccessRefusalReasonSuspended},
	}
	for _, held := range heldReasons {
		reason := held.reason
		suite.Run(held.name, func() {
			suite.SetupTest()
			held := providers.AccessDecision{Reason: reason}
			suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "000000").
				Return(nil, &otp.VerificationFailure{
					RecipientAttr: authnprovidercm.UserAttributeUserID, Recipient: "u1",
				}, &otp.ErrorIncorrectOTP).Once()
			suite.mockGovernance.On("RecordFailure", mock.MatchedBy(security.IsRuntimeContext), "u1",
				providers.AccessPlaneAuthentication, providers.AuthenticationMethodOTP).Return(held, nil).Once()
			suite.expectCodeVerified("u1")
			suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1", providers.AuthenticationMethodOTP).
				Return(held, nil).Once()

			wrongAnswer := suite.authenticate(context.Background(), otpCredentials("000000"))
			correctAnswer := suite.authenticate(context.Background(), otpCredentials("123456"))

			suite.Require().NotNil(wrongAnswer)
			suite.Equal(refusal(held).Code, wrongAnswer.Code)
			suite.Equal(correctAnswer, wrongAnswer, "a wrong and a correct code must get the same answer")
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_AdmittedFailureKeepsThePlainAnswer() {
	admitted := providers.AccessDecision{Admitted: true}
	secret := map[string]interface{}{authnprovidercm.SystemCredentialTypes[0]: "wrong"}
	suite.mockService.On("AuthenticateEntityByID", mock.Anything, "app-1", secret).
		Return(nil, "app-1", entity.ErrAuthenticationFailed).Once()
	suite.mockGovernance.On("RecordFailure", mock.Anything, "app-1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodSystemCredential).
		Return(admitted, nil).Once()

	_, svcErr := suite.governedProvider().Authenticate(context.Background(),
		map[string]interface{}{authnprovidercm.UserAttributeUserID: "app-1"}, secret, nil)

	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecoveryFlow_WrongPasswordMeetsItsLock() {
	recoveryFlow := authnprovidercm.WithRecoveryProof(context.Background())
	suite.expectProvenMismatch(map[string]interface{}{"password": "wrong"})
	suite.mockGovernance.On("RecordFailure", mock.MatchedBy(security.IsRuntimeContext), "u1",
		providers.AccessPlaneRecovery, providers.AuthenticationMethodCredential).
		Return(providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}, nil).Once()

	svcErr := suite.authenticate(recoveryFlow, map[string]interface{}{"password": "wrong"})

	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAccountLocked, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_UnreadableAuthorityOnAFailureRefuses() {
	suite.expectProvenMismatch(map[string]interface{}{"password": "wrong"})
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodCredential).
		Return(providers.AccessDecision{}, &tidcommon.InternalServerError).Once()

	svcErr := suite.authenticate(context.Background(), map[string]interface{}{"password": "wrong"})

	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	suite.Equal(tidcommon.ServerErrorType, svcErr.Type)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecoveryFlow_CodeIsAdmittedAtTheRecoveryPlane() {
	admitted := providers.AccessDecision{Admitted: true}
	recoveryFlow := authnprovidercm.WithRecoveryProof(context.Background())
	suite.expectCodeVerified("u1")
	suite.mockGovernance.On("EvaluateAccess", mock.MatchedBy(security.IsRuntimeContext), "u1",
		providers.AccessPlaneRecovery, providers.AuthenticationMethodOTP).
		Return(admitted, nil).Once()

	suite.Nil(suite.authenticate(recoveryFlow, otpCredentials("123456")))
	suite.assertNothingChecked()
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecoveryFlow_CodeOfASuspendedAccountIsRefused() {
	recoveryFlow := authnprovidercm.WithRecoveryProof(context.Background())
	suite.expectCodeVerified("held-1")
	suite.mockGovernance.On("EvaluateAccess", mock.Anything, "held-1",
		providers.AccessPlaneRecovery, providers.AuthenticationMethodOTP).
		Return(providers.AccessDecision{Admitted: false}, nil).Once()

	svcErr := suite.authenticate(recoveryFlow, otpCredentials("123456"))
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecoveryFlow_WrongCodeIsSubmittedAtTheRecoveryPlane() {
	admitted := providers.AccessDecision{Admitted: true}
	recoveryFlow := authnprovidercm.WithRecoveryProof(context.Background())
	suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "000000").
		Return(nil, &otp.VerificationFailure{
			RecipientAttr: authnprovidercm.UserAttributeUserID, Recipient: "u1",
		}, &otp.ErrorIncorrectOTP).Once()
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneRecovery, providers.AuthenticationMethodOTP).Return(admitted, nil).Once()

	svcErr := suite.authenticate(recoveryFlow, otpCredentials("000000"))
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecoveryFlow_PasswordMeetsItsLock() {
	recoveryFlow := authnprovidercm.WithRecoveryProof(context.Background())
	credentials := map[string]interface{}{"password": "correct"}
	suite.expectVerified("held-1", credentials)
	suite.mockGovernance.On("EvaluateAccess", mock.MatchedBy(security.IsRuntimeContext), "held-1",
		providers.AccessPlaneRecovery, providers.AuthenticationMethodCredential).
		Return(providers.AccessDecision{Admitted: false, Reason: providers.AccessRefusalReasonLocked}, nil).Once()

	svcErr := suite.authenticate(recoveryFlow, credentials)
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAccountLocked, svcErr.Code)
	suite.assertNothingChecked()
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecoveryFlow_WrongPasswordIsSubmittedAtTheRecoveryPlane() {
	admitted := providers.AccessDecision{Admitted: true}
	recoveryFlow := authnprovidercm.WithRecoveryProof(context.Background())
	credentials := map[string]interface{}{"password": "wrong"}
	suite.expectProvenMismatch(credentials)
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneRecovery, providers.AuthenticationMethodCredential).Return(admitted, nil).Once()

	suite.Require().NotNil(suite.authenticate(recoveryFlow, credentials))
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ContactProof_CodeIsCheckedAsAContactProof() {
	admitted := providers.AccessDecision{Admitted: true}
	verification := authnprovidercm.WithContactProof(authnprovidercm.WithRecoveryProof(context.Background()))
	suite.expectCodeVerified("u1")
	suite.mockGovernance.On("EvaluateAccess", mock.MatchedBy(security.IsRuntimeContext), "u1",
		providers.AccessPlaneVerification, providers.AuthenticationMethodOTP).
		Return(admitted, nil).Once()

	suite.Nil(suite.authenticate(verification, otpCredentials("123456")))
	suite.assertNothingChecked()
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ContactProof_WrongCodeIsNotASignInFailure() {
	admitted := providers.AccessDecision{Admitted: true}
	verification := authnprovidercm.WithContactProof(context.Background())
	suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "000000").
		Return(nil, &otp.VerificationFailure{
			RecipientAttr: authnprovidercm.UserAttributeUserID, Recipient: "u1",
		}, &otp.ErrorIncorrectOTP).Once()
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneVerification, providers.AuthenticationMethodOTP).Return(admitted, nil).Once()

	svcErr := suite.authenticate(verification, otpCredentials("000000"))
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, svcErr.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_UnreadableAuthorityRefuses() {
	credentials := map[string]interface{}{"password": "correct"}
	suite.expectVerified("u1", credentials)
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1",
		mock.Anything).Return(providers.AccessDecision{Admitted: false}, &tidcommon.InternalServerError).Once()

	svcErr := suite.authenticate(context.Background(), credentials)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	suite.Equal(tidcommon.ServerErrorType, svcErr.Type)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ChecksTheMethodTheDispatchSelected() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := otpCredentials("123456")
	credentials["password"] = "correct"
	suite.expectCodeVerified("u1")
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1", providers.AuthenticationMethodOTP).
		Return(admitted, nil).Once()

	suite.Nil(suite.authenticate(context.Background(), credentials))
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_ChecksTheDispatchedMethod() {
	admitted := providers.AccessDecision{Admitted: true}
	signedIn := &authncommon.AuthnResult{Token: map[string]interface{}{authnprovidercm.UserAttributeUserID: "u1"}}
	cases := []struct {
		name        string
		credentials map[string]interface{}
		expect      func(mockML *magiclinkmock.MagicLinkAuthnServiceInterfaceMock,
			mockVP *openid4vpmock.OpenID4VPServiceInterfaceMock)
		method providers.AuthenticationMethod
	}{
		{
			name: "passkey",
			credentials: map[string]interface{}{
				authnprovidercm.CredentialTypePasskey: &passkey.PasskeyAuthenticationFinishRequest{CredentialID: "c1"},
			},
			expect: func(*magiclinkmock.MagicLinkAuthnServiceInterfaceMock,
				*openid4vpmock.OpenID4VPServiceInterfaceMock) {
				suite.mockPasskey.On("FinishAuthentication", mock.Anything, mock.Anything).Return(signedIn, nil).Once()
			},
			method: providers.AuthenticationMethodPasskey,
		},
		{
			name: "magic link",
			credentials: map[string]interface{}{
				authnprovidercm.CredentialTypeMagicLink: map[string]interface{}{"token": "link-token"},
			},
			expect: func(mockML *magiclinkmock.MagicLinkAuthnServiceInterfaceMock,
				_ *openid4vpmock.OpenID4VPServiceInterfaceMock) {
				mockML.On("Authenticate", mock.Anything, "link-token", "").Return(signedIn, nil).Once()
			},
			method: providers.AuthenticationMethodMagicLink,
		},
		{
			name: "federated",
			credentials: map[string]interface{}{
				authnprovidercm.CredentialTypeFederated: &authncommon.FederatedAuthCredential{
					IDPID: "idp-1", IDPType: providers.IDPTypeOAuth,
					AuthorizationData: authncommon.AuthorizationData{Code: "auth-code"},
				},
			},
			expect: func(*magiclinkmock.MagicLinkAuthnServiceInterfaceMock,
				*openid4vpmock.OpenID4VPServiceInterfaceMock) {
				suite.mockFederated.On("Authenticate", mock.Anything, "idp-1",
					authncommon.AuthorizationData{Code: "auth-code"}).Return(signedIn, nil).Once()
			},
			method: providers.AuthenticationMethodFederated,
		},
		{
			name: "verifiable presentation",
			credentials: map[string]interface{}{
				authnprovidercm.CredentialTypeOpenID4VP: &authncommon.OpenID4VPCredential{},
			},
			expect: func(_ *magiclinkmock.MagicLinkAuthnServiceInterfaceMock,
				mockVP *openid4vpmock.OpenID4VPServiceInterfaceMock) {
				mockVP.On("Authenticate", mock.Anything, &authncommon.OpenID4VPCredential{}).
					Return(signedIn, nil).Once()
			},
			method: providers.AuthenticationMethodOpenID4VP,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			mockML := magiclinkmock.NewMagicLinkAuthnServiceInterfaceMock(suite.T())
			mockVP := openid4vpmock.NewOpenID4VPServiceInterfaceMock(suite.T())
			provider := Initialize(suite.mockService, suite.mockPasskey, nil, mockML, mockVP, nil,
				map[providers.IDPType]authncommon.FederatedAuthenticator{providers.IDPTypeOAuth: suite.mockFederated},
				nil, suite.mockGovernance, suite.mockVerification)
			tc.expect(mockML, mockVP)
			suite.mockService.On("GetEntityProfile", mock.Anything, "u1").
				Return(&providers.Entity{ID: "u1", Attributes: json.RawMessage(`{}`)}, nil).Once()
			suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1", tc.method).
				Return(admitted, nil).Once()

			result, svcErr := provider.Authenticate(context.Background(), nil, tc.credentials, nil)

			suite.Require().Nil(svcErr)
			suite.Equal("u1", result.EntityReference.EntityID)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestCredentialAuthenticationMethod() {
	cases := []struct {
		name        string
		credentials map[string]interface{}
		method      providers.AuthenticationMethod
	}{
		{name: "password", credentials: map[string]interface{}{"password": "p"},
			method: providers.AuthenticationMethodCredential},
		{name: "other schema secrets", credentials: map[string]interface{}{"pin": "1234", "secretAnswer": "blue"},
			method: providers.AuthenticationMethodCredential},
		{name: "unknown key", credentials: map[string]interface{}{"somethingNew": "x"},
			method: providers.AuthenticationMethodCredential},
		{name: "key named after the account-wide entry",
			credentials: map[string]interface{}{string(identitygovernance.AuthenticationMethodAccount): "x"},
			method:      providers.AuthenticationMethodCredential},
		{name: "system credential beside a password",
			credentials: map[string]interface{}{authnprovidercm.CredentialTypeClientSecret: "s", "password": "p"},
			method:      providers.AuthenticationMethodCredential},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.Equal(tc.method, credentialAuthenticationMethod(tc.credentials))
		})
	}
	for _, credentialType := range authnprovidercm.SystemCredentialTypes {
		suite.Equal(providers.AuthenticationMethodSystemCredential,
			credentialAuthenticationMethod(map[string]interface{}{credentialType: "s"}), credentialType)
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_SubjectWithNoEntityYetIsNotChecked() {
	credentials := map[string]interface{}{"password": "correct"}
	suite.mockService.On("AuthenticateEntity", mock.Anything, mock.Anything, credentials).
		Return(&entity.AuthenticateResult{EntityID: ""}, "", nil).Once()
	suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return(nil, entity.ErrEntityNotFound).Once()

	suite.Nil(suite.authenticate(context.Background(), credentials))
	suite.assertNothingChecked()
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_WrongPasswordIsCountedOnce() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := map[string]interface{}{"password": "wrong"}
	suite.expectProvenMismatch(credentials)
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodCredential).Return(admitted, nil).Once()

	svcErr := suite.authenticate(context.Background(), credentials)
	suite.Require().NotNil(svcErr)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, svcErr.Code)
	suite.assertNothingChecked()
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_EachAttemptCountsExactlyOnce() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := map[string]interface{}{"password": "wrong"}
	const attempts = 4
	for range attempts {
		suite.expectProvenMismatch(credentials)
	}
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodCredential).
		Return(admitted, nil).Times(attempts)

	for range attempts {
		suite.Require().NotNil(suite.authenticate(context.Background(), credentials))
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_OTPFailureIsCountedAgainstItsSessionRecipient() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeOTP: map[string]interface{}{
			"sessionToken": "session-1", "otp": "000000",
		},
	}
	suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "000000").
		Return(nil, &otp.VerificationFailure{
			RecipientAttr: "mobile_number", Recipient: "+1234567890",
		}, &otp.ErrorIncorrectOTP).Once()
	recipientID := "recipient-1"
	suite.mockService.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"mobile_number": "+1234567890"}).
		Return(&recipientID, nil).Once()
	suite.mockGovernance.On("RecordFailure", mock.Anything, "recipient-1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodOTP).Return(admitted, nil).Once()

	suite.Require().NotNil(suite.authenticate(context.Background(), credentials))
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RecipientNamedByUserIDIsTheSubject() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypeOTP: map[string]interface{}{
			"sessionToken": "session-1", "otp": "000000",
		},
	}
	suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "000000").
		Return(nil, &otp.VerificationFailure{
			RecipientAttr: authnprovidercm.UserAttributeUserID, Recipient: "u1",
		}, &otp.ErrorIncorrectOTP).Once()
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodOTP).Return(admitted, nil).Once()

	suite.Require().NotNil(suite.authenticate(context.Background(), credentials))
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_UnresolvableSubjectCountsNothing() {
	cases := []struct {
		name    string
		err     error
		errType tidcommon.ServiceErrorType
	}{
		{name: "nobody", err: entity.ErrEntityNotFound, errType: tidcommon.ClientErrorType},
		{name: "several", err: entity.ErrAmbiguousEntity, errType: tidcommon.ClientErrorType},
		{name: "lookup failure", err: errors.New("the store is unreachable"), errType: tidcommon.ServerErrorType},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			credentials := map[string]interface{}{
				authnprovidercm.CredentialTypeOTP: map[string]interface{}{
					"sessionToken": "session-1", "otp": "000000",
				},
			}
			suite.mockOTP.On("Authenticate", mock.Anything, "session-1", "000000").
				Return(nil, &otp.VerificationFailure{
					RecipientAttr: "mobile_number", Recipient: "+15550000000",
				}, &otp.ErrorIncorrectOTP).Once()
			suite.mockService.On("IdentifyEntity", mock.Anything, mock.Anything).Return(nil, tc.err).Once()

			svcErr := suite.authenticate(context.Background(), credentials)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.errType, svcErr.Type)
			suite.assertNothingRecorded()
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RefusalWithoutEvidenceCountsNothing() {
	credentials := map[string]interface{}{"password": "wrong"}
	suite.mockService.On("AuthenticateEntity", mock.Anything, mock.Anything, credentials).
		Return(nil, "", entity.ErrAuthenticationFailed).Once()

	suite.Require().NotNil(suite.authenticate(context.Background(), credentials))
	suite.assertNothingRecorded()
	suite.mockService.AssertNotCalled(suite.T(), "IdentifyEntity", mock.Anything, mock.Anything)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_NonProofErrorCountsNothing() {
	cases := []struct {
		name string
		err  error
	}{
		{name: "unknown subject", err: entity.ErrEntityNotFound},
		{name: "server fault", err: errors.New("the store is unreachable")},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			credentials := map[string]interface{}{"password": "wrong"}
			suite.mockService.On("AuthenticateEntity", mock.Anything, mock.Anything, credentials).
				Return(nil, "u1", tc.err).Once()

			suite.Require().NotNil(suite.authenticate(context.Background(), credentials))
			suite.assertNothingRecorded()
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_EntityBoundByIDIsAdmittedAsAFederatedSignIn() {
	admitted := providers.AccessDecision{Admitted: true}
	suite.mockService.On("GetEntityProfile", mock.Anything, "u1").
		Return(&providers.Entity{ID: "u1", Attributes: json.RawMessage(`{}`)}, nil).Once()
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.MatchedBy(security.IsRuntimeContext), "u1",
		providers.AuthenticationMethodFederated).Return(admitted, nil).Once()

	result, svcErr := suite.governedProvider().Authenticate(context.Background(), nil, provisionedEntity("u1"), nil)

	suite.Require().Nil(svcErr)
	suite.Equal("u1", result.EntityReference.EntityID)
	suite.assertNothingRecorded()
	suite.mockGovernance.AssertNumberOfCalls(suite.T(), "AdmitAuthenticationStep", 1)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_HeldEntityBoundByIDIsRefused() {
	heldReasons := []struct {
		name   string
		reason providers.AccessRefusalReason
	}{
		{name: "locked", reason: providers.AccessRefusalReasonLocked},
		{name: "suspended", reason: providers.AccessRefusalReasonSuspended},
	}
	for _, held := range heldReasons {
		reason := held.reason
		suite.Run(held.name, func() {
			suite.SetupTest()
			suite.mockService.On("GetEntityProfile", mock.Anything, "u1").
				Return(&providers.Entity{ID: "u1", Attributes: json.RawMessage(`{}`)}, nil).Once()
			suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1",
				providers.AuthenticationMethodFederated).
				Return(providers.AccessDecision{Reason: reason}, nil).Once()

			result, svcErr := suite.governedProvider().Authenticate(context.Background(), nil,
				provisionedEntity("u1"), nil)

			suite.Nil(result)
			suite.Require().NotNil(svcErr)
			suite.Equal(refusal(providers.AccessDecision{Reason: reason}).Code, svcErr.Code)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_RefusalCarriesNoResult() {
	admitted := providers.AccessDecision{Admitted: true}
	credentials := map[string]interface{}{"password": "wrong"}
	suite.expectProvenMismatch(credentials)
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1", mock.Anything, mock.Anything).
		Return(admitted, nil).Once()

	result, svcErr := suite.governedProvider().Authenticate(context.Background(),
		map[string]interface{}{"username": "alice"}, credentials, nil)
	suite.Require().NotNil(svcErr)
	suite.Nil(result)
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_IsNeitherCountedNorChecked() {
	suite.mockPasskey.On("FinishRegistration", mock.Anything, mock.Anything).
		Return(&authncommon.AuthnResult{
			Token:               map[string]interface{}{"userID": "enrolled-1"},
			AuthenticatedClaims: map[string]interface{}{"userID": "enrolled-1"},
		}, nil).Once()
	suite.mockService.On("GetEntityProfile", mock.Anything, "enrolled-1").
		Return(&providers.Entity{ID: "enrolled-1", Category: providers.EntityCategoryUser,
			Attributes: json.RawMessage(`{}`)}, nil).Once()
	provider := Initialize(suite.mockService, suite.mockPasskey, nil, nil, nil, nil, nil, nil, suite.mockGovernance,
		suite.mockVerification)
	credentials := map[string]interface{}{
		authnprovidercm.CredentialTypePasskey: &passkey.PasskeyRegistrationFinishRequest{CredentialID: "cred-1"},
	}

	result, svcErr := provider.Enroll(context.Background(), map[string]interface{}{"username": "alice"},
		credentials, nil)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(result.EntityReference)
	suite.Equal("enrolled-1", result.EntityReference.EntityID)
	suite.assertNothingRecorded()
	suite.assertNothingChecked()
	suite.mockGovernance.AssertNotCalled(suite.T(), "EvaluateAccess",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A verified presentation signs in like a federated identity: it resolves through the recorded link and
// reports the identity it verified, with an attribute token for the manager's sync.
func (suite *DefaultAuthnProviderTestSuite) TestOpenID4VPSignIn_ResolvesAsFederatedIdentity() {
	mockVP := openid4vpmock.NewOpenID4VPServiceInterfaceMock(suite.T())
	cred := &authncommon.OpenID4VPCredential{ConnectionID: "issuer-1", Subject: "national_id:1"}
	mockVP.On("Authenticate", mock.Anything, cred).Return(&authncommon.AuthnResult{
		Token:          map[string]interface{}{"federatedIdpId": "issuer-1", "sub": "national_id:1"},
		ReceivedClaims: map[string]interface{}{"national_id": "1"},
	}, nil)
	suite.mockService.On("ResolveLinkedAccounts", mock.Anything, "issuer-1", "national_id:1").
		Return([]string{"user123"}, nil)
	suite.mockService.On("GetEntityProfile", mock.Anything, "user123").
		Return(&providers.Entity{ID: "user123", Category: providers.EntityCategoryUser, Type: "customer"}, nil)
	provider := Initialize(suite.mockService, nil, nil, nil, mockVP, nil, nil, nil, suite.admitAll(),
		suite.mockVerification)

	result, svcErr := provider.Authenticate(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeOpenID4VP: cred}, nil)

	suite.Require().Nil(svcErr)
	suite.Equal("user123", result.EntityReference.EntityID)
	suite.Equal(&providers.FederatedIdentity{
		IdpID: "issuer-1", Sub: "national_id:1", Claims: map[string]interface{}{"national_id": "1"},
	}, result.FederatedIdentity)
	suite.Nil(result.Attributes)
	suite.Equal(map[string]interface{}{authnprovidercm.UserAttributeUserID: "user123"}, result.AttributeToken)
}

// --- Authenticator app (TOTP) tests ---

// totpProvider builds the provider over the suite's entity and governance mocks and the given TOTP service.
func (suite *DefaultAuthnProviderTestSuite) totpProvider(
	svc *totpmock.TOTPServiceInterfaceMock) providers.AuthnProviderInterface {
	return Initialize(suite.mockService, nil, nil, nil, nil, svc, nil, nil, suite.mockGovernance,
		suite.mockVerification)
}

// totpUser stubs the profile read that builds the result for an authenticated or enrolled user.
func (suite *DefaultAuthnProviderTestSuite) totpUser(userID string) {
	suite.mockService.On("GetEntityProfile", mock.Anything, userID).Return(&providers.Entity{
		ID: userID, Category: providers.EntityCategoryUser, Type: "customer", OUID: "ou1",
		Attributes: json.RawMessage(`{}`),
	}, nil).Once()
}

func totpResult(userID string) *authncommon.AuthnResult {
	return &authncommon.AuthnResult{
		Token:               map[string]interface{}{"userID": userID},
		AuthenticatedClaims: map[string]interface{}{"userID": userID},
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TOTP_Success() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.AuthenticationRequest{EntityID: "u1", Code: "123456"}
	svc.On("Authenticate", mock.Anything, req).Return(totpResult("u1"), nil).Once()
	suite.totpUser("u1")
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1", providers.AuthenticationMethodTOTP).
		Return(providers.AccessDecision{Admitted: true}, nil).Once()

	result, err := suite.totpProvider(svc).Authenticate(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

	suite.Require().Nil(err)
	suite.Equal("u1", result.EntityReference.EntityID)
}

// A wrong or reused code is recorded as a failure of the totp method for the user who presented it.
func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TOTP_WrongCodeCountsTowardTheLock() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.AuthenticationRequest{EntityID: "u1", Code: "000000"}
	svc.On("Authenticate", mock.Anything, req).Return(nil, &totp.ErrorInvalidCode).Once()
	suite.mockGovernance.On("RecordFailure", mock.MatchedBy(security.IsRuntimeContext), "u1",
		providers.AccessPlaneAuthentication, providers.AuthenticationMethodTOTP).
		Return(providers.AccessDecision{Admitted: true}, nil).Once()

	_, err := suite.totpProvider(svc).Authenticate(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

	suite.Require().NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeAuthenticationFailed, err.Code)
}

// The failure that locks the method answers with the lock.
func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TOTP_WrongCodeThatLocks() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.AuthenticationRequest{EntityID: "u1", Code: "000000"}
	held := providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}
	svc.On("Authenticate", mock.Anything, req).Return(nil, &totp.ErrorInvalidCode).Once()
	suite.mockGovernance.On("RecordFailure", mock.Anything, "u1", providers.AccessPlaneAuthentication,
		providers.AuthenticationMethodTOTP).Return(held, nil).Once()

	_, err := suite.totpProvider(svc).Authenticate(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

	suite.Require().NotNil(err)
	suite.Equal(refusal(held).Code, err.Code)
}

// A correct code is refused while the totp method is locked.
func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TOTP_LockedMethodRefusesACorrectCode() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.AuthenticationRequest{EntityID: "u1", Code: "123456"}
	held := providers.AccessDecision{Reason: providers.AccessRefusalReasonLocked}
	svc.On("Authenticate", mock.Anything, req).Return(totpResult("u1"), nil).Once()
	suite.totpUser("u1")
	suite.mockGovernance.On("AdmitAuthenticationStep", mock.Anything, "u1", providers.AuthenticationMethodTOTP).
		Return(held, nil).Once()

	_, err := suite.totpProvider(svc).Authenticate(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

	suite.Require().NotNil(err)
	suite.Equal(refusal(held).Code, err.Code)
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TOTP_ErrorsThatAreNotWrongCodes() {
	for name, tc := range map[string]struct {
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"not enrolled":   {&totp.ErrorNotEnrolled, authnprovidercm.ErrorCodeNotEnrolled},
		"unknown user":   {&authncommon.ErrorUserNotFound, authnprovidercm.ErrorCodeUserNotFound},
		"server failure": {&tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
			req := &totp.AuthenticationRequest{EntityID: "u1", Code: "123456"}
			svc.On("Authenticate", mock.Anything, req).Return(nil, tc.svcErr).Once()

			_, err := suite.totpProvider(svc).Authenticate(context.Background(), nil,
				map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

			suite.Require().NotNil(err)
			suite.Equal(tc.wantCode, err.Code)
			suite.mockGovernance.AssertNotCalled(suite.T(), "RecordFailure", mock.Anything, mock.Anything,
				mock.Anything, mock.Anything)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestAuthenticate_TOTP_InvalidPayload() {
	for name, raw := range map[string]interface{}{
		"wrong type": map[string]interface{}{"code": "123456"},
		"nil":        (*totp.AuthenticationRequest)(nil),
	} {
		suite.Run(name, func() {
			svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
			_, err := suite.totpProvider(svc).Authenticate(context.Background(), nil,
				map[string]interface{}{authnprovidercm.CredentialTypeTOTP: raw}, nil)
			suite.Require().NotNil(err)
			suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
		})
	}
}

// A TOTP sign-in has no challenge to send, so starting it returns the issuer of the user's app.
func (suite *DefaultAuthnProviderTestSuite) TestInitiateAuthentication_TOTP() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	svc.On("GetEnrollment", mock.Anything, "u1").
		Return(&totp.Enrollment{Enrolled: true, Issuer: "Acme Store"}, nil).Once()

	result, err := suite.totpProvider(svc).InitiateAuthentication(context.Background(),
		authnprovidercm.CredentialTypeTOTP, &totp.AuthenticationStartRequest{EntityID: "u1"}, nil)

	suite.Nil(err)
	suite.Equal(&totp.AuthenticationStartData{Issuer: "Acme Store"}, result)
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateAuthentication_TOTP_Refusals() {
	for name, tc := range map[string]struct {
		initData   any
		enrollment *totp.Enrollment
		svcErr     *tidcommon.ServiceError
		wantCode   string
	}{
		"invalid payload": {initData: 42, wantCode: authnprovidercm.ErrorCodeInvalidRequest},
		"nil payload": {initData: (*totp.AuthenticationStartRequest)(nil),
			wantCode: authnprovidercm.ErrorCodeInvalidRequest},
		"no app": {initData: &totp.AuthenticationStartRequest{EntityID: "u1"}, enrollment: &totp.Enrollment{},
			wantCode: authnprovidercm.ErrorCodeNotEnrolled},
		"unknown user": {initData: &totp.AuthenticationStartRequest{EntityID: "u1"},
			svcErr:   &authncommon.ErrorUserNotFound,
			wantCode: authnprovidercm.ErrorCodeUserNotFound},
		"server failure": {initData: &totp.AuthenticationStartRequest{EntityID: "u1"},
			svcErr: &tidcommon.InternalServerError, wantCode: tidcommon.InternalServerError.Code},
	} {
		suite.Run(name, func() {
			svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
			if tc.enrollment != nil || tc.svcErr != nil {
				svc.On("GetEnrollment", mock.Anything, "u1").Return(tc.enrollment, tc.svcErr).Once()
			}
			result, err := suite.totpProvider(svc).InitiateAuthentication(context.Background(),
				authnprovidercm.CredentialTypeTOTP, tc.initData, nil)
			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(tc.wantCode, err.Code)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestInitiateEnrollment_TOTP() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.EnrollmentStartRequest{EntityID: "u1"}
	data := &totp.EnrollmentStartData{SessionToken: "sess-1", ExpiresIn: 300}
	svc.On("StartEnrollment", mock.Anything, req).Return(data, nil).Once()

	result, err := suite.totpProvider(svc).InitiateEnrollment(context.Background(),
		authnprovidercm.CredentialTypeTOTP, req, nil)

	suite.Nil(err)
	suite.Equal(data, result)
}

// With a session key, the QR code of the pending enrollment is returned again.
func (suite *DefaultAuthnProviderTestSuite) TestInitiateEnrollment_TOTP_Resume() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.EnrollmentResumeRequest{EntityID: "u1", SessionToken: "sess-1"}
	data := &totp.EnrollmentStartData{SessionToken: "sess-1", ExpiresIn: 120}
	svc.On("ResumeEnrollment", mock.Anything, req).Return(data, nil).Once()

	result, err := suite.totpProvider(svc).InitiateEnrollment(context.Background(),
		authnprovidercm.CredentialTypeTOTP, req, nil)

	suite.Nil(err)
	suite.Equal(data, result)
}

// The refusals the flow step goes by are returned as they are.
func (suite *DefaultAuthnProviderTestSuite) TestInitiateEnrollment_TOTP_Refusals() {
	start := &totp.EnrollmentStartRequest{EntityID: "u1"}
	resume := &totp.EnrollmentResumeRequest{EntityID: "u1", SessionToken: "sess-1"}
	for name, tc := range map[string]struct {
		initData any
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"invalid payload":    {42, nil, authnprovidercm.ErrorCodeInvalidRequest},
		"nil start payload":  {(*totp.EnrollmentStartRequest)(nil), nil, authnprovidercm.ErrorCodeInvalidRequest},
		"nil resume payload": {(*totp.EnrollmentResumeRequest)(nil), nil, authnprovidercm.ErrorCodeInvalidRequest},
		"already enrolled":   {start, &totp.ErrorAlreadyEnrolled, authnprovidercm.ErrorCodeAlreadyEnrolled},
		"declarative user":   {start, &totp.ErrorDeclarativeUser, authnprovidercm.ErrorCodeCredentialsReadOnly},
		"unknown user":       {start, &authncommon.ErrorUserNotFound, authnprovidercm.ErrorCodeUserNotFound},
		"server failure":     {start, &tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
		"ended enrollment": {resume, &totp.ErrorInvalidEnrollmentSession,
			authnprovidercm.ErrorCodeEnrollmentSessionEnded},
		"unknown user resume": {resume, &authncommon.ErrorUserNotFound, authnprovidercm.ErrorCodeUserNotFound},
	} {
		suite.Run(name, func() {
			svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
			switch {
			case tc.svcErr == nil:
			case tc.initData == resume:
				svc.On("ResumeEnrollment", mock.Anything, tc.initData).Return(nil, tc.svcErr).Once()
			default:
				svc.On("StartEnrollment", mock.Anything, tc.initData).Return(nil, tc.svcErr).Once()
			}
			result, err := suite.totpProvider(svc).InitiateEnrollment(context.Background(),
				authnprovidercm.CredentialTypeTOTP, tc.initData, nil)
			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(tc.wantCode, err.Code)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_TOTP_Success() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
	req := &totp.EnrollmentFinishRequest{EntityID: "u1", SessionToken: "sess-1", Code: "123456"}
	svc.On("FinishEnrollment", mock.Anything, req).Return(totpResult("u1"), nil).Once()
	suite.totpUser("u1")

	result, err := suite.totpProvider(svc).Enroll(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

	suite.Require().Nil(err)
	suite.Equal("u1", result.EntityReference.EntityID)
}

// A wrong code asks for the code again; an invalid session or an existing enrollment starts over.
func (suite *DefaultAuthnProviderTestSuite) TestEnroll_TOTP_Refusals() {
	for name, tc := range map[string]struct {
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		"wrong code":       {&totp.ErrorInvalidCode, authnprovidercm.ErrorCodeEnrollmentFailed},
		"invalid session":  {&totp.ErrorInvalidEnrollmentSession, authnprovidercm.ErrorCodeEnrollmentSessionEnded},
		"already enrolled": {&totp.ErrorAlreadyEnrolled, authnprovidercm.ErrorCodeAlreadyEnrolled},
		"server failure":   {&tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
	} {
		suite.Run(name, func() {
			svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())
			req := &totp.EnrollmentFinishRequest{EntityID: "u1", SessionToken: "sess-1", Code: "000000"}
			svc.On("FinishEnrollment", mock.Anything, req).Return(nil, tc.svcErr).Once()

			_, err := suite.totpProvider(svc).Enroll(context.Background(), nil,
				map[string]interface{}{authnprovidercm.CredentialTypeTOTP: req}, nil)

			suite.Require().NotNil(err)
			suite.Equal(tc.wantCode, err.Code)
		})
	}
}

func (suite *DefaultAuthnProviderTestSuite) TestEnroll_TOTP_InvalidPayload() {
	svc := totpmock.NewTOTPServiceInterfaceMock(suite.T())

	_, err := suite.totpProvider(svc).Enroll(context.Background(), nil,
		map[string]interface{}{authnprovidercm.CredentialTypeTOTP: "not-a-request"}, nil)

	suite.Require().NotNil(err)
	suite.Equal(authnprovidercm.ErrorCodeInvalidRequest, err.Code)
}
