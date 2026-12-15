// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	authzdetailexec "github.com/thunder-id/thunderid/internal/authzdetail/exec"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	sharedrevocation "github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/config"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/tests/mocks/attributecachemock"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

// noAuthzDetails refuses every detail; the server runtime must be initialized first.
func noAuthzDetails() providers.AuthorizationDetailProvider {
	return authzdetailexec.Initialize(nil, time.Second, httpservice.Initialize(false))
}

const (
	oidcReadWriteScopes         = "openid read write"
	testCodeChallenge           = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	testCodeChallengeMethodS256 = "S256"
	testClientCallbackURL       = "https://client.example.com/callback"
	testCacheID                 = "test-cache-id"
	testDPoPThumbprint          = "thumbprint-abc"
	testDefaultRSID             = "default-rs-id"
	testDefaultRSIdentifier     = "https://default.example.com/api"
)

// convertToStringSlice converts groups from various formats to []string for testing.
func convertToStringSlice(groups interface{}) []string {
	if groups == nil {
		return nil
	}
	switch v := groups.(type) {
	case []string:
		return v
	case []interface{}:
		result := make([]string, 0, len(v))
		for _, item := range v {
			if str, ok := item.(string); ok {
				result = append(result, str)
			}
		}
		return result
	default:
		return nil
	}
}

type AuthorizationCodeGrantHandlerTestSuite struct {
	suite.Suite
	handler              *authorizationCodeGrantHandler
	mockJWTService       *jwtmock.JWTServiceInterfaceMock
	mockTokenBuilder     *tokenservicemock.TokenBuilderInterfaceMock
	mockAuthzService     *authzmock.AuthorizeServiceInterfaceMock
	mockAttrCacheService *attributecachemock.AttributeCacheServiceInterfaceMock
	mockResourceService  *resourcemock.ResourceServiceInterfaceMock
	mockEnforcement      *revocationmock.EnforcementServiceInterfaceMock
	oauthApp             *providers.OAuthClient
	testAuthzCode        authz.AuthorizationCode
	testTokenReq         *model.TokenRequest
}

func TestAuthorizationCodeGrantHandlerSuite(t *testing.T) {
	suite.Run(t, new(AuthorizationCodeGrantHandlerTestSuite))
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) SetupTest() {
	// Initialize Runtime config with basic test config
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
	suite.mockAuthzService = authzmock.NewAuthorizeServiceInterfaceMock(suite.T())
	suite.mockAttrCacheService = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
	suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())
	suite.mockEnforcement = revocationmock.NewEnforcementServiceInterfaceMock(suite.T())

	// Resolve any explicit resource identifier to an echo RS (ID == Identifier); an empty identifier
	// resolves to the configured default resource server, as the default-aware provider does.
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, mock.Anything).
		Return(func(_ context.Context, identifier string) *providers.ResourceServer {
			if identifier == "" {
				return &providers.ResourceServer{ID: testDefaultRSID, Identifier: testDefaultRSIdentifier}
			}
			return &providers.ResourceServer{ID: identifier, Identifier: identifier}
		}, func(_ context.Context, _ string) *tidcommon.ServiceError {
			return nil
		}).Maybe()
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string{}, nil).Maybe()
	// A request acting for an organization unit may use every resource server unless a test says otherwise.
	suite.mockResourceService.On("IsResourceServerAvailableInOU", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()

	suite.handler = &authorizationCodeGrantHandler{
		authzDetails:    noAuthzDetails(),
		tokenBuilder:    suite.mockTokenBuilder,
		authzService:    suite.mockAuthzService,
		attributeCache:  suite.mockAttrCacheService,
		resourceService: suite.mockResourceService,
	}

	suite.oauthApp = &providers.OAuthClient{
		ClientID: testClientID,

		RedirectURIs:  []string{"https://client.example.com/callback"},
		GrantTypes:    []providers.GrantType{providers.GrantTypeAuthorizationCode},
		ResponseTypes: []providers.ResponseType{providers.ResponseTypeCode},
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"profile": {"name", "given_name", "family_name", "picture"},
			"email":   {"email", "email_verified"},
		},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					Attributes: []string{"email", "username"},
				},
			},
		},
	}

	suite.testTokenReq = &model.TokenRequest{
		GrantType:   string(providers.GrantTypeAuthorizationCode),
		ClientID:    testClientID,
		Code:        "test-auth-code",
		RedirectURI: "https://client.example.com/callback",
	}

	suite.testAuthzCode = authz.AuthorizationCode{
		CodeID:              "test-code-id",
		Code:                "test-auth-code",
		ClientID:            testClientID,
		RedirectURI:         "https://client.example.com/callback",
		RedirectURIProvided: true,
		AuthorizedUserID:    testUserID,
		AttributeCacheID:    "",
		TimeCreated:         time.Now().Add(-5 * time.Minute),
		ExpiryTime:          time.Now().Add(5 * time.Minute),
		Scopes:              "read write",
		State:               authz.AuthCodeStateActive,
	}
}

// stubDefaultResourceServer wires the resource mock so that a request carrying no resource (empty
// identifier) resolves to the configured default resource server.
func (suite *AuthorizationCodeGrantHandlerTestSuite) stubDefaultResourceServer() {
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, mock.Anything).
		Return(func(_ context.Context, identifier string) *providers.ResourceServer {
			if identifier == "" {
				return &providers.ResourceServer{ID: testDefaultRSID, Identifier: testDefaultRSIdentifier}
			}
			return &providers.ResourceServer{ID: identifier, Identifier: identifier}
		}, func(_ context.Context, _ string) *tidcommon.ServiceError {
			return nil
		}).Maybe()
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string{}, nil).Maybe()
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestNewAuthorizationCodeGrantHandler() {
	handler := newAuthorizationCodeGrantHandler(suite.mockAuthzService, suite.mockTokenBuilder,
		suite.mockAttrCacheService, suite.mockResourceService, suite.mockEnforcement, nil, noAuthzDetails())
	assert.NotNil(suite.T(), handler)
	assert.Implements(suite.T(), (*GrantHandlerInterface)(nil), handler)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_Success() {
	err := suite.handler.ValidateGrant(context.Background(), suite.testTokenReq, suite.oauthApp)
	assert.Nil(suite.T(), err)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_MissingGrantType() {
	tokenReq := &model.TokenRequest{
		GrantType: "", // Missing grant type
		ClientID:  testClientID,
		Code:      "test-code",
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, err.Error)
	assert.Equal(suite.T(), "Missing grant_type parameter", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_UnsupportedGrantType() {
	tokenReq := &model.TokenRequest{
		GrantType: string(providers.GrantTypeClientCredentials), // Wrong grant type
		ClientID:  testClientID,
		Code:      "test-code",
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorUnsupportedGrantType, err.Error)
	assert.Equal(suite.T(), "Unsupported grant type", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_MissingAuthorizationCode() {
	tokenReq := &model.TokenRequest{
		GrantType: string(providers.GrantTypeAuthorizationCode),
		ClientID:  testClientID,
		Code:      "", // Missing authorization code
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, err.Error)
	assert.Equal(suite.T(), "Authorization code is required", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_MissingClientID() {
	tokenReq := &model.TokenRequest{
		GrantType: string(providers.GrantTypeAuthorizationCode),
		ClientID:  "", // Missing client ID
		Code:      "test-code",
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidClient, err.Error)
	assert.Equal(suite.T(), "client_id is required", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_OmittedRedirectURI() {
	tokenReq := &model.TokenRequest{
		GrantType:   string(providers.GrantTypeAuthorizationCode),
		ClientID:    testClientID,
		Code:        "test-code",
		RedirectURI: "",
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.Nil(suite.T(), err)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_RedirectURIOmittedAtAuthorizeAndToken() {
	// Auth code records that redirect_uri was not provided at authorize.
	codeNotProvided := suite.testAuthzCode
	codeNotProvided.RedirectURIProvided = false

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&codeNotProvided, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
		Subject:   testUserID,
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType: string(providers.GrantTypeAuthorizationCode),
		ClientID:  testClientID,
		Code:      "test-auth-code",
		// RedirectURI omitted at the token endpoint.
	}

	result, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "test-jwt-token", result.AccessToken.Token)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_Success() {
	// Create authorization code with resource
	authCodeWithResource := suite.testAuthzCode
	authCodeWithResource.Resources = []string{testResourceURL}

	// Mock authorization code store to return valid code with resource
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithResource, nil)

	// Mock token builder to generate access token
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID &&
				len(ctx.Audiences) == 1 &&
				ctx.Audiences[0] == testResourceURL &&
				ctx.ClientID == testClientID &&
				ctx.GrantType == string(providers.GrantTypeAuthorizationCode)
		})).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testResourceURL},
	}, nil)

	// Create token request with matching resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "test-jwt-token", result.AccessToken.Token)
	assert.Equal(suite.T(), constants.TokenTypeBearer, result.AccessToken.TokenType)
	assert.Equal(suite.T(), int64(3600), result.AccessToken.ExpiresIn)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
	assert.Equal(suite.T(), testClientID, result.AccessToken.ClientID)

	// Check token attributes
	assert.Equal(suite.T(), testUserID, result.AccessToken.Subject)
	assert.Contains(suite.T(), result.AccessToken.Audiences, testResourceURL)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_ActorClaim() {
	const actAppID = "act-entity-id"
	testCases := []struct {
		name            string
		entityCategory  providers.EntityCategory
		includeActClaim bool
		expectActor     bool
	}{
		{name: "AgentClientAlwaysAppendsActor", entityCategory: providers.EntityCategoryAgent,
			includeActClaim: false, expectActor: true},
		{name: "AppClientWithoutFlagOmitsActor", entityCategory: providers.EntityCategoryApp,
			includeActClaim: false, expectActor: false},
		{name: "AppClientWithFlagAppendsActor", entityCategory: providers.EntityCategoryApp,
			includeActClaim: true, expectActor: true},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockAuthzService = authzmock.NewAuthorizeServiceInterfaceMock(suite.T())
			suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
			suite.mockAttrCacheService = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
			suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())
			suite.stubDefaultResourceServer()
			suite.handler = &authorizationCodeGrantHandler{
				authzDetails:    noAuthzDetails(),
				tokenBuilder:    suite.mockTokenBuilder,
				authzService:    suite.mockAuthzService,
				attributeCache:  suite.mockAttrCacheService,
				resourceService: suite.mockResourceService,
			}

			oauthApp := &providers.OAuthClient{
				ID:                      actAppID,
				ClientID:                testClientID,
				EntityCategory:          tc.entityCategory,
				IncludeActClaim:         tc.includeActClaim,
				RedirectURIs:            []string{"https://client.example.com/callback"},
				GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
				ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
			}

			suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
				Return(&suite.testAuthzCode, nil)

			var capturedActor *tokenservice.SubjectTokenClaims
			suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					capturedActor = ctx.ActorClaims
					return ctx.GrantType == string(providers.GrantTypeAuthorizationCode)
				})).Return(&model.TokenDTO{
				Token:     "test-jwt-token",
				TokenType: constants.TokenTypeBearer,
				IssuedAt:  time.Now().Unix(),
				ExpiresIn: 3600,
				Scopes:    []string{"read", "write"},
				ClientID:  testClientID,
			}, nil)

			result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, oauthApp)

			assert.Nil(suite.T(), err)
			assert.NotNil(suite.T(), result)
			if tc.expectActor {
				assert.NotNil(suite.T(), capturedActor)
				assert.Equal(suite.T(), actAppID, capturedActor.Sub)
				assert.Empty(suite.T(), capturedActor.Iss)
			} else {
				assert.Nil(suite.T(), capturedActor)
			}

			suite.mockTokenBuilder.AssertExpectations(suite.T())
		})
	}
}

// The code carries the subject resolved during login. Reporting it depends on the handler passing it
// to the builder, so assert on the build context rather than on the response: without it the builder
// falls back to resolving the token subject, which is a mapped attribute on some deployments and
// resolves to nothing, silently dropping the subject from the issuance events.
func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_PassesCodeSubjectToTheBuilder() {
	authCode := suite.testAuthzCode
	authCode.SubjectID = "user-entity-1"
	authCode.SubjectCategory = string(providers.EntityCategoryUser)

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(tokenCtx *tokenservice.AccessTokenBuildContext) bool {
			return tokenCtx.SubjectEntityID == "user-entity-1" &&
				tokenCtx.SubjectCategory == string(providers.EntityCategoryUser)
		})).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		ClientID:  testClientID,
		Subject:   testUserID,
	}, nil)

	_, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_PassesCodeAuthorizationDetailsToTheBuilder() {
	details := json.RawMessage(testPaymentValues)
	authCode := suite.testAuthzCode
	authCode.AuthorizationDetails = testPaymentDetails

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(tokenCtx *tokenservice.AccessTokenBuildContext) bool {
			return string(tokenCtx.AuthorizationDetails) == testPaymentValues
		})).Return(&model.TokenDTO{
		Token:                "test-jwt-token",
		TokenType:            constants.TokenTypeBearer,
		IssuedAt:             time.Now().Unix(),
		ExpiresIn:            3600,
		ClientID:             testClientID,
		Subject:              testUserID,
		AuthorizationDetails: details,
	}, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), details, result.AccessToken.AuthorizationDetails)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_RefreshCarriesOnlyReusableDetails() {
	details := json.RawMessage(`[{"type":"payment_initiation"},{"type":"account_information"}]`)
	account := providers.AuthorizationDetail{Type: "account_information", TypeID: "type-3", TypeVersion: 1,
		Value: json.RawMessage(`{"type":"account_information"}`), Admitted: true}
	refreshable := []providers.AuthorizationDetail{account}
	authCode := suite.testAuthzCode
	authCode.AuthorizationDetails = []providers.AuthorizationDetail{{Type: "payment_initiation", TypeID: "type-2",
		TypeVersion: 2, Value: json.RawMessage(`{"type":"payment_initiation"}`), Admitted: true}, account}
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	authzDetails.EXPECT().RefreshableAuthorizationDetails(mock.Anything, authCode.AuthorizationDetails).
		Return(refreshable, nil).Once()
	handler := newAuthorizationCodeGrantHandler(
		suite.mockAuthzService, suite.mockTokenBuilder, suite.mockAttrCacheService, suite.mockResourceService,
		suite.mockEnforcement, nil, authzDetails)
	suite.mockEnforcement.EXPECT().EnsureNotRevoked(mock.Anything, mock.Anything).Return(nil)

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(tokenCtx *tokenservice.AccessTokenBuildContext) bool {
			return string(tokenCtx.AuthorizationDetails) == string(details)
		})).Return(&model.TokenDTO{
		Token: "test-jwt-token", TokenType: constants.TokenTypeBearer, IssuedAt: time.Now().Unix(),
		ExpiresIn: 3600, ClientID: testClientID, Subject: testUserID, AuthorizationDetails: details,
	}, nil)

	result, err := handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), details, result.AccessToken.AuthorizationDetails)
	assert.Equal(suite.T(), refreshable, result.RefreshableAuthorizationDetails,
		"the refresh token keeps only the renewed details")
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_CarriesCodeCorrelationID() {
	authCode := suite.testAuthzCode
	authCode.CorrelationID = "flow-exec-1"

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		ClientID:  testClientID,
		Subject:   testUserID,
	}, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), "flow-exec-1", result.CorrelationID)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_InvalidAuthorizationCode() {
	// Mock authorization code store to return error
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(nil, errors.New("invalid authorization code"))

	// Create token request with matching resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid authorization code", err.ErrorDescription)

	suite.mockAuthzService.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_JWTGenerationError() {
	// Mock authorization code store to return valid code
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&suite.testAuthzCode, nil)

	// Mock token builder to fail token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("jwt generation failed"))

	// Create token request with matching resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to generate token", err.ErrorDescription)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_EmptyScopes() {
	// Test with empty scopes
	authzCodeWithEmptyScopes := suite.testAuthzCode
	authzCodeWithEmptyScopes.Scopes = ""

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeWithEmptyScopes, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	// Create token request with matching resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.AccessToken.Scopes)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_NilTokenAttributes() {
	// Test with nil token attributes
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&suite.testAuthzCode, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testClientID},
	}, nil)

	// Create token request with matching resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)

	// Check token attributes
	assert.Equal(suite.T(), testUserID, result.AccessToken.Subject)
	assert.Contains(suite.T(), result.AccessToken.Audiences, testClientID)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_Success() {
	err := validateAuthorizationCode(suite.testTokenReq, suite.testAuthzCode)
	assert.Nil(suite.T(), err)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_WrongClientID() {
	invalidTokenReq := &model.TokenRequest{
		ClientID: "wrong-client-id", // Wrong client ID
	}

	err := validateAuthorizationCode(invalidTokenReq, suite.testAuthzCode)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid authorization code", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_WrongRedirectURI() {
	invalidTokenReq := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "https://wrong.example.com/callback", // Wrong redirect URI
	}

	err := validateAuthorizationCode(invalidTokenReq, suite.testAuthzCode)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid redirect URI", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_RedirectURINotProvided() {
	codeNotProvided := suite.testAuthzCode
	codeNotProvided.RedirectURIProvided = false

	// Token endpoint omits redirect_uri — must succeed.
	tokenReqOmitted := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "",
	}
	assert.Nil(suite.T(), validateAuthorizationCode(tokenReqOmitted, codeNotProvided))

	// Token endpoint sends a different value — also succeeds (comparison skipped).
	tokenReqOther := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "https://any.example.com/callback",
	}
	assert.Nil(suite.T(), validateAuthorizationCode(tokenReqOther, codeNotProvided))
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_RedirectURIProvidedRequiresMatch() {
	// Token endpoint sends a mismatched value — invalid_grant.
	tokenReqMismatch := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "https://wrong.example.com/callback",
	}
	err := validateAuthorizationCode(tokenReqMismatch, suite.testAuthzCode)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid redirect URI", err.ErrorDescription)

	// Token endpoint omits redirect_uri — also invalid_grant, since the stored
	// value cannot be matched.
	tokenReqOmitted := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "",
	}
	err = validateAuthorizationCode(tokenReqOmitted, suite.testAuthzCode)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid redirect URI", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_ExpiredCode() {
	expiredCode := suite.testAuthzCode
	expiredCode.ExpiryTime = time.Now().Add(-5 * time.Minute) // Expired

	err := validateAuthorizationCode(suite.testTokenReq, expiredCode)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Expired authorization code", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_WithGroups() {
	testCases := []struct {
		name                 string
		includeInAccessToken bool
		includeInIDToken     bool
		includeOpenIDScope   bool
		scopeClaimsForGroups bool
		expectedGroups       []string
		description          string
	}{
		{
			name:                 "Groups in access token with ID token config",
			includeInAccessToken: true,
			includeInIDToken:     true,
			includeOpenIDScope:   false,
			scopeClaimsForGroups: false,
			expectedGroups:       []string{"Admin", "Users"},
			description: "Should include groups in access token when configured (IDToken config " +
				"present but openid scope not requested)",
		},
		{
			name:                 "Groups in both access and ID tokens",
			includeInAccessToken: true,
			includeInIDToken:     true,
			includeOpenIDScope:   true,
			scopeClaimsForGroups: true,
			expectedGroups:       []string{"Admin", "Users"},
			description: "Should include groups in both tokens when configured with openid scope and scope" +
				"claims",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			// Reset mocks for each test case
			suite.mockAuthzService = authzmock.NewAuthorizeServiceInterfaceMock(suite.T())
			suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
			suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
			suite.mockAttrCacheService = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
			suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())
			suite.stubDefaultResourceServer()
			suite.handler = &authorizationCodeGrantHandler{
				authzDetails:    noAuthzDetails(),
				tokenBuilder:    suite.mockTokenBuilder,
				authzService:    suite.mockAuthzService,
				attributeCache:  suite.mockAttrCacheService,
				resourceService: suite.mockResourceService,
			}

			accessTokenAttrs := []string{"email", "username"}
			if tc.includeInAccessToken {
				accessTokenAttrs = append(accessTokenAttrs, constants.UserAttributeGroups)
			}
			var idTokenConfig *providers.IDTokenConfig
			var scopeClaims map[string][]string
			if tc.includeInIDToken {
				if tc.scopeClaimsForGroups {
					// Include groups in ID token config with scope claims mapping
					idTokenConfig = &providers.IDTokenConfig{
						UserAttributes: []string{"email", "username", constants.UserAttributeGroups},
					}
					scopeClaims = map[string][]string{
						"openid": {"email", "username", constants.UserAttributeGroups},
					}
				} else {
					idTokenConfig = &providers.IDTokenConfig{
						UserAttributes: []string{"email", "username"},
					}
				}
			}

			oauthAppWithGroups := &providers.OAuthClient{
				ClientID: testClientID,

				RedirectURIs:            []string{"https://client.example.com/callback"},
				GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
				ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
				Token: &providers.OAuthTokenConfig{
					AccessToken: &providers.AccessTokenConfig{
						UserConfig: &providers.AccessTokenSubConfig{
							Attributes: accessTokenAttrs,
						},
					},
					IDToken: idTokenConfig,
				},
				ScopeClaims: scopeClaims,
			}

			authzCode := suite.testAuthzCode
			if tc.includeOpenIDScope {
				authzCode.Scopes = oidcReadWriteScopes
			}

			// Add user attributes to authz code via attribute cache
			authzCode.AttributeCacheID = testCacheID
			expectedAttrs := map[string]interface{}{
				"email":    "test@example.com",
				"username": "testuser",
			}
			if len(tc.expectedGroups) > 0 {
				expectedAttrs[constants.UserAttributeGroups] = tc.expectedGroups
			}
			suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
				Return(&attributecache.AttributeCache{
					ID:         testCacheID,
					Attributes: expectedAttrs,
				}, (*tidcommon.ServiceError)(nil)).Once()

			suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
				Return(&authzCode, nil)

			// Groups come from the authorization code (extracted from assertion during authorization)
			// No need to fetch from DB

			var capturedAccessTokenClaims map[string]interface{}
			var capturedIDTokenClaims map[string]interface{}

			// Mock access token generation - use function return to access context at call time
			suite.mockTokenBuilder.On("BuildAccessToken",
				mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					// Capture user attributes and groups (simulate filtering that happens in BuildAccessToken)
					capturedAccessTokenClaims = make(map[string]interface{})
					for k, v := range ctx.SubjectAttributes {
						capturedAccessTokenClaims[k] = v
					}
					// Verify GrantType is authorization_code
					return ctx.GrantType == string(providers.GrantTypeAuthorizationCode)
				})).Return(func(_ context.Context, ctx *tokenservice.AccessTokenBuildContext) (*model.TokenDTO, error) {
				// Simulate filtering that happens in BuildAccessToken
				userAttrs := make(map[string]interface{})
				for k, v := range ctx.SubjectAttributes {
					userAttrs[k] = v
				}
				return &model.TokenDTO{
					Token:          "test-jwt-token",
					TokenType:      constants.TokenTypeBearer,
					IssuedAt:       time.Now().Unix(),
					ExpiresIn:      3600,
					Scopes:         []string{"read", "write"},
					ClientID:       testClientID,
					UserAttributes: userAttrs,
				}, nil
			}).Once()

			// Mock ID token generation if openid scope is present
			if tc.includeOpenIDScope {
				suite.mockTokenBuilder.On("BuildIDToken",
					mock.Anything,
					mock.MatchedBy(func(ctx *tokenservice.IDTokenBuildContext) bool {
						// Capture ID token claims
						capturedIDTokenClaims = make(map[string]interface{})
						for k, v := range ctx.UserAttributes {
							capturedIDTokenClaims[k] = v
						}
						// Groups are already in UserAttributes if configured
						// Token builder will extract and add them if needed
						return true
					})).Return(&model.TokenDTO{
					Token:     "test-id-token",
					TokenType: "",
					IssuedAt:  time.Now().Unix(),
					ExpiresIn: 3600,
					Scopes:    []string{"read", "write", "openid"},
					ClientID:  testClientID,
				}, nil).Once()
			}

			result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, oauthAppWithGroups)

			assert.Nil(suite.T(), err, tc.description)
			assert.NotNil(suite.T(), result, tc.description)

			// Verify access token groups
			if tc.includeInAccessToken {
				assert.NotNil(suite.T(), capturedAccessTokenClaims[constants.UserAttributeGroups], tc.description)
				groupsInClaims := convertToStringSlice(capturedAccessTokenClaims[constants.UserAttributeGroups])
				assert.Equal(suite.T(), tc.expectedGroups, groupsInClaims, tc.description)

				assert.NotNil(suite.T(),
					result.AccessToken.UserAttributes[constants.UserAttributeGroups], tc.description)
				groupsInAttrs := convertToStringSlice(result.AccessToken.UserAttributes[constants.UserAttributeGroups])
				assert.Equal(suite.T(), tc.expectedGroups, groupsInAttrs, tc.description)
			} else {
				assert.Nil(suite.T(), capturedAccessTokenClaims[constants.UserAttributeGroups], tc.description)
				assert.Nil(suite.T(), result.AccessToken.UserAttributes[constants.UserAttributeGroups], tc.description)
			}

			// Verify ID token groups
			if tc.includeInIDToken && tc.includeOpenIDScope && tc.scopeClaimsForGroups {
				assert.NotNil(suite.T(), result.IDToken.Token, tc.description)
				assert.NotNil(suite.T(), capturedIDTokenClaims[constants.UserAttributeGroups], tc.description)
				groupsInIDToken := convertToStringSlice(capturedIDTokenClaims[constants.UserAttributeGroups])
				assert.Equal(suite.T(), tc.expectedGroups, groupsInIDToken, tc.description)
			} else if tc.includeOpenIDScope {
				assert.NotNil(suite.T(), result.IDToken.Token, tc.description)
			} else {
				assert.Empty(suite.T(), result.IDToken.Token, tc.description)
			}

			suite.mockAuthzService.AssertExpectations(suite.T())
			suite.mockTokenBuilder.AssertExpectations(suite.T())
		})
	}
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_WithEmptyGroups() {
	testCases := []struct {
		name                 string
		includeInAccessToken bool
		includeInIDToken     bool
		includeOpenIDScope   bool
		scopeClaimsForGroups bool
		description          string
	}{
		{
			name:                 "Empty groups in access token",
			includeInAccessToken: true,
			includeInIDToken:     true,
			includeOpenIDScope:   false,
			scopeClaimsForGroups: false,
			description:          "Should not include groups claim in access token when user has no groups",
		},
		{
			name:                 "Empty groups with both tokens",
			includeInAccessToken: true,
			includeInIDToken:     true,
			includeOpenIDScope:   true,
			scopeClaimsForGroups: true,
			description:          "Should not include groups claim in either token when user has no groups",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockAuthzService = authzmock.NewAuthorizeServiceInterfaceMock(suite.T())
			suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
			suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
			suite.mockAttrCacheService = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
			suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())
			suite.stubDefaultResourceServer()
			suite.handler = &authorizationCodeGrantHandler{
				authzDetails:    noAuthzDetails(),
				tokenBuilder:    suite.mockTokenBuilder,
				authzService:    suite.mockAuthzService,
				attributeCache:  suite.mockAttrCacheService,
				resourceService: suite.mockResourceService,
			}

			accessTokenAttrs := []string{"email", "username"}
			if tc.includeInAccessToken {
				accessTokenAttrs = append(accessTokenAttrs, constants.UserAttributeGroups)
			}
			var idTokenConfig *providers.IDTokenConfig
			var scopeClaims map[string][]string
			if tc.includeInIDToken {
				if tc.scopeClaimsForGroups {
					idTokenConfig = &providers.IDTokenConfig{
						UserAttributes: []string{"email", "username", constants.UserAttributeGroups},
					}
					scopeClaims = map[string][]string{
						"openid": {"email", "username", constants.UserAttributeGroups},
					}
				} else {
					idTokenConfig = &providers.IDTokenConfig{
						UserAttributes: []string{"email", "username"},
					}
				}
			}

			oauthAppWithGroups := &providers.OAuthClient{
				ClientID: testClientID,

				RedirectURIs:            []string{"https://client.example.com/callback"},
				GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
				ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
				Token: &providers.OAuthTokenConfig{
					AccessToken: &providers.AccessTokenConfig{
						UserConfig: &providers.AccessTokenSubConfig{
							Attributes: accessTokenAttrs,
						},
					},
					IDToken: idTokenConfig,
				},
				ScopeClaims: scopeClaims,
			}

			authzCode := suite.testAuthzCode
			if tc.includeOpenIDScope {
				authzCode.Scopes = oidcReadWriteScopes
			}

			// Add user attributes to authz code via attribute cache (groups will be empty/not present)
			authzCode.AttributeCacheID = testCacheID
			suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
				Return(&attributecache.AttributeCache{
					ID: testCacheID,
					Attributes: map[string]interface{}{
						"email":    "test@example.com",
						"username": "testuser",
					},
				}, (*tidcommon.ServiceError)(nil)).Once()
			// Empty groups - not added to Attributes (user has no groups)

			suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
				Return(&authzCode, nil)

			// Groups come from the authorization code (extracted from assertion during authorization)
			// If groups are not in auth code, user has no groups (empty array)
			// No need to fetch from DB

			var capturedAccessTokenClaims map[string]interface{}
			var capturedIDTokenClaims map[string]interface{}

			// Mock access token generation - use function return to access context at call time
			suite.mockTokenBuilder.On("BuildAccessToken",
				mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					// Capture user attributes which contain groups
					capturedAccessTokenClaims = make(map[string]interface{})
					for k, v := range ctx.SubjectAttributes {
						capturedAccessTokenClaims[k] = v
					}
					// Verify GrantType is authorization_code
					return ctx.GrantType == string(providers.GrantTypeAuthorizationCode)
				})).Return(func(_ context.Context, ctx *tokenservice.AccessTokenBuildContext) (*model.TokenDTO, error) {
				// Return user attributes from the actual call context
				userAttrs := make(map[string]interface{})
				for k, v := range ctx.SubjectAttributes {
					userAttrs[k] = v
				}
				return &model.TokenDTO{
					Token:          "test-jwt-token",
					TokenType:      constants.TokenTypeBearer,
					IssuedAt:       time.Now().Unix(),
					ExpiresIn:      3600,
					Scopes:         []string{"read", "write"},
					ClientID:       testClientID,
					UserAttributes: userAttrs,
				}, nil
			}).Once()

			// Mock ID token generation if openid scope is present
			if tc.includeOpenIDScope {
				suite.mockTokenBuilder.On("BuildIDToken",
					mock.Anything,
					mock.MatchedBy(func(ctx *tokenservice.IDTokenBuildContext) bool {
						// Capture ID token claims from user attributes
						capturedIDTokenClaims = ctx.UserAttributes
						return true
					})).Return(&model.TokenDTO{
					Token:     "test-id-token",
					TokenType: "",
					IssuedAt:  time.Now().Unix(),
					ExpiresIn: 3600,
					Scopes:    []string{"read", "write", "openid"},
					ClientID:  testClientID,
				}, nil).Once()
			}

			result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, oauthAppWithGroups)

			assert.Nil(suite.T(), err, tc.description)
			assert.NotNil(suite.T(), result, tc.description)

			assert.Nil(suite.T(), capturedAccessTokenClaims[constants.UserAttributeGroups], tc.description)
			assert.Nil(suite.T(), result.AccessToken.UserAttributes[constants.UserAttributeGroups], tc.description)

			// Verify ID token
			if tc.includeOpenIDScope {
				assert.NotNil(suite.T(), result.IDToken.Token, tc.description)
				assert.Nil(suite.T(), capturedIDTokenClaims[constants.UserAttributeGroups], tc.description)
			} else {
				assert.Empty(suite.T(), result.IDToken.Token, tc.description)
			}

			suite.mockAuthzService.AssertExpectations(suite.T())
			suite.mockTokenBuilder.AssertExpectations(suite.T())
		})
	}
}

// Resource Parameter Tests (RFC 8707)

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_ResourceParameterMismatch() {
	// Set up auth code with different resource than token request
	authCodeWithResource := suite.testAuthzCode
	authCodeWithResource.Resources = []string{"https://api.example.com/resource"}

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithResource, nil)

	// Create token request with different resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.NotNil(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
	assert.Equal(suite.T(), "Resource parameter mismatch", err.ErrorDescription)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_ResourceParameterMatch() {
	// Set up auth code with resource parameter
	authCodeWithResource := suite.testAuthzCode
	authCodeWithResource.Resources = []string{testResourceURL}

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithResource, nil)

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return true
		})).Return(&model.TokenDTO{
		Token:     "mock-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	// Create token request with matching resource
	tokenReqWithResource := *suite.testTokenReq
	tokenReqWithResource.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReqWithResource, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{testResourceURL}, capturedAudiences)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_NoResourceParameter() {
	// Auth code without resource parameter, token request also sends no resource.
	// The token binds to the deployment's configured default resource server.
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&suite.testAuthzCode, nil)

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return true
		})).Return(&model.TokenDTO{
		Token:     "mock-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	// Token request sends no resource parameter.
	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)

	// Audience binds to the default resource server when no resource is supplied.
	assert.Equal(suite.T(), []string{testDefaultRSIdentifier}, capturedAudiences)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_FetchUserOUFailed() {
	suite.T().Skip("OU service is no longer used - OU details are retrieved from authz code " +
		"which comes from JWT claims")
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_IDTokenGenerationFailed() {
	// Create auth code with openid scope
	authzCodeWithOpenID := suite.testAuthzCode
	authzCodeWithOpenID.Scopes = oidcReadWriteScopes

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeWithOpenID, nil)

	// Mock access token generation succeeds
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"openid", "read", "write"},
		ClientID:  testClientID,
	}, nil)

	// Mock ID token generation fails
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to generate ID token"))

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to generate token", err.ErrorDescription)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_ResourceWithFragment() {
	// Test resource parameter with fragment component
	tokenReq := &model.TokenRequest{
		GrantType:   string(providers.GrantTypeAuthorizationCode),
		ClientID:    testClientID,
		Code:        "test-code",
		RedirectURI: "https://client.example.com/callback",
		Resources:   []string{"https://api.example.com/resource#fragment"}, // Fragment not allowed
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
	assert.Contains(suite.T(), err.ErrorDescription, "fragment component")
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateGrant_ResourceParseError() {
	// Test resource parameter that fails to parse
	tokenReq := &model.TokenRequest{
		GrantType:   string(providers.GrantTypeAuthorizationCode),
		ClientID:    testClientID,
		Code:        "test-code",
		RedirectURI: "https://client.example.com/callback",
		Resources:   []string{"://invalid-uri"}, // Invalid URI format
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_FetchUserGroupsError() {
	// Test that groups are retrieved from authorization code (not fetched from DB)
	// Create OAuth app with groups configured
	oauthAppWithGroups := &providers.OAuthClient{
		ClientID: testClientID,

		RedirectURIs:            []string{"https://client.example.com/callback"},
		GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
		ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					Attributes: []string{"email", "username", constants.UserAttributeGroups},
				},
			},
		},
	}

	// Add groups to auth code via attribute cache (from assertion)
	authzCodeWithGroups := suite.testAuthzCode
	authzCodeWithGroups.AttributeCacheID = testCacheID
	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{
			ID: testCacheID,
			Attributes: map[string]interface{}{
				"email":    "test@example.com",
				"username": "testuser",
				"groups":   []string{"Admin", "Users"},
			},
		}, (*tidcommon.ServiceError)(nil))

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeWithGroups, nil)

	// Groups come from the authorization code (extracted from assertion during authorization)
	// Token builder will extract groups from UserAttributes - verify groups are in UserAttributes
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// Verify groups are in UserAttributes (will be extracted by token builder)
			groupsValue, ok := ctx.SubjectAttributes[constants.UserAttributeGroups]
			if !ok {
				return false
			}
			groupsArray := convertToStringSlice(groupsValue)
			return len(groupsArray) == 2 &&
				groupsArray[0] == "Admin" &&
				groupsArray[1] == "Users"
		})).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, oauthAppWithGroups)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "test-jwt-token", result.AccessToken.Token)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// The organization unit scoped endpoint redeems a code only when its sign-in recorded that unit as ouId; the
// bare endpoint redeems any code.
func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_OUScopedEndpointRedeemsOnlyACodeForThatOU() {
	cases := []struct {
		name        string
		accessingOU string
		codeOU      string
		issued      bool
	}{
		{"code issued for the unit", "ou-a", "ou-a", true},
		{"code issued for another unit", "ou-a", "ou-b", false},
		{"code recording no unit", "ou-a", "", false},
		{"bare endpoint", "", "ou-b", true},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			code := suite.testAuthzCode
			code.AttributeCacheID = testCacheID
			attrs := map[string]interface{}{"username": "testuser"}
			if tc.codeOU != "" {
				attrs[constants.ClaimOUID] = tc.codeOU
			}
			suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
				Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: attrs},
					(*tidcommon.ServiceError)(nil))
			suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
				Return(&code, nil)
			if tc.issued {
				suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
					Return(&model.TokenDTO{Token: "test-jwt-token", TokenType: constants.TokenTypeBearer}, nil)
			}
			ctx := context.Background()
			if tc.accessingOU != "" {
				ctx = syscontext.WithAccessingOUID(ctx, tc.accessingOU)
			}

			result, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

			if tc.issued {
				suite.Nil(err)
				suite.Require().NotNil(result)
				suite.Equal("test-jwt-token", result.AccessToken.Token)
				return
			}
			suite.Nil(result)
			suite.Require().NotNil(err)
			suite.Equal(constants.ErrorInvalidGrant, err.Error)
			suite.Equal(constants.OUCodeRefusal, err.ErrorDescription)
			suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
		})
	}
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_AttributeCacheFetchError() {
	authzCodeWithCacheID := suite.testAuthzCode
	authzCodeWithCacheID.AttributeCacheID = testCacheID

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeWithCacheID, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return((*attributecache.AttributeCache)(nil), &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Error: tidcommon.I18nMessage{DefaultValue: "cache error"},
		})

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// createPKCEApp creates a test OAuth app with PKCE required
func (suite *AuthorizationCodeGrantHandlerTestSuite) createPKCEApp() *providers.OAuthClient {
	return &providers.OAuthClient{
		ClientID: testClientID,

		RedirectURIs:            []string{testClientCallbackURL},
		GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
		ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
		PKCERequired:            true,
	}
}

// createAuthCodeWithPKCE creates an authorization code with PKCE parameters
func (suite *AuthorizationCodeGrantHandlerTestSuite) createAuthCodeWithPKCE() authz.AuthorizationCode {
	authCodeWithPKCE := suite.testAuthzCode
	authCodeWithPKCE.CodeChallenge = testCodeChallenge
	authCodeWithPKCE.CodeChallengeMethod = testCodeChallengeMethodS256
	return authCodeWithPKCE
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestRetrieveAndValidateAuthCode_PKCERequiredMissingVerifier() {
	// Test PKCE required but code_verifier missing
	pkceApp := suite.createPKCEApp()
	authCodeWithPKCE := suite.createAuthCodeWithPKCE()

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithPKCE, nil)

	tokenReq := *suite.testTokenReq
	tokenReq.CodeVerifier = "" // Missing code verifier

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, pkceApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Contains(suite.T(), err.ErrorDescription, "code_verifier is required")

	suite.mockAuthzService.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestRetrieveAndValidateAuthCode_PKCEValidationFailed() {
	// Test PKCE validation failure
	pkceApp := suite.createPKCEApp()
	authCodeWithPKCE := suite.createAuthCodeWithPKCE()

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithPKCE, nil)

	tokenReq := *suite.testTokenReq
	tokenReq.CodeVerifier = "wrong-verifier-dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" // Wrong verifier

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, pkceApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Contains(suite.T(), err.ErrorDescription, "Invalid code verifier")

	suite.mockAuthzService.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestRetrieveAndValidateAuthCode_CodeChallengeNotRequired() {
	authCodeWithPKCE := suite.testAuthzCode
	authCodeWithPKCE.CodeChallenge = testCodeChallenge
	authCodeWithPKCE.CodeChallengeMethod = testCodeChallengeMethodS256

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithPKCE, nil)

	// Mock token builder
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	tokenReq := *suite.testTokenReq
	tokenReq.CodeVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" // Valid verifier

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, suite.oauthApp)

	// Should succeed even though PKCE is not required, because code challenge was provided
	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)

	suite.mockAuthzService.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_ResourceMismatch() {
	// Test resource parameter mismatch
	authCodeWithResource := suite.testAuthzCode
	authCodeWithResource.Resources = []string{"https://api.example.com/resource"}
	authCodeWithResource.RedirectURI = testClientCallbackURL

	tokenReq := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "https://client.example.com/callback", // Must match auth code
		Resources:   []string{testResourceURL},             // Different resource
	}

	err := validateAuthorizationCode(tokenReq, authCodeWithResource)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
	assert.Equal(suite.T(), "Resource parameter mismatch", err.ErrorDescription)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_ResourceMatch() {
	// Test resource parameter match
	authCodeWithResource := suite.testAuthzCode
	authCodeWithResource.Resources = []string{testResourceURL}
	authCodeWithResource.RedirectURI = testClientCallbackURL // Must match

	tokenReq := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "https://client.example.com/callback", // Must match auth code
		Resources:   []string{testResourceURL},             // Matching resource
	}

	err := validateAuthorizationCode(tokenReq, authCodeWithResource)
	assert.Nil(suite.T(), err)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestValidateAuthorizationCode_EmptyResourceInCode() {
	authCodeWithEmptyResource := suite.testAuthzCode
	authCodeWithEmptyResource.Resources = nil
	authCodeWithEmptyResource.RedirectURI = "https://client.example.com/callback" // Must match

	tokenReq := &model.TokenRequest{
		ClientID:    testClientID,
		RedirectURI: "https://client.example.com/callback", // Must match auth code
		Resources:   []string{testResourceURL},             // Any resource should be OK
	}

	err := validateAuthorizationCode(tokenReq, authCodeWithEmptyResource)
	assert.Nil(suite.T(), err)
}

// §3 — token-request resource subset narrows the issued aud (RFC 8707 §2.1).

const testResourceURL2 = "https://api2.example.com/api"

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_TokenRequestNarrowsResourceSubset() {
	// Authz code has two resources; token request narrows to one.
	// Issued aud must contain only the narrowed RS, not both.
	authCodeWithTwoResources := suite.testAuthzCode
	authCodeWithTwoResources.Resources = []string{testResourceURL, testResourceURL2}

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithTwoResources, nil)

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return true
		})).Return(&model.TokenDTO{
		Token:     "mock-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	tokenReq := *suite.testTokenReq
	tokenReq.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{testResourceURL}, capturedAudiences)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_TokenRequestNoResourceUsesResourceFromCode() {
	// Authz code recorded a single resource; token request sends no resource.
	// The token binds to the resource recorded on the authorization code.
	authCodeWithResource := suite.testAuthzCode
	authCodeWithResource.Resources = []string{testResourceURL}

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithResource, nil)

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return true
		})).Return(&model.TokenDTO{
		Token:     "mock-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	// Token request omits the resource parameter.
	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{testResourceURL}, capturedAudiences)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_MultipleResourcesFromCodeRejected() {
	// Authz code recorded two resources and the token request sends none. Token issuance binds to a
	// single resource server, so the ambiguous multi-resource set is rejected as invalid_target.
	authCodeWithTwoResources := suite.testAuthzCode
	authCodeWithTwoResources.Resources = []string{testResourceURL, testResourceURL2}

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithTwoResources, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_TokenRequestNarrows_ScopesDownscoped() {
	// Authz code has two resources [rs1, rs2] with scopes ["read", "write"].
	// Token request narrows to rs1 only; rs1 only supports "read" (ValidatePermissions returns "write" as invalid).
	// The token binds to rs1 alone: access token carries only "read" (downscoped), aud=[rs1], and
	// OriginalAudiences=[rs1] for refresh-token continuity of the single audience.
	authCodeWithTwoResources := suite.testAuthzCode
	authCodeWithTwoResources.Resources = []string{testResourceURL, testResourceURL2}
	authCodeWithTwoResources.Scopes = testScopeReadWrite

	suite.mockResourceService.ExpectedCalls = nil
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, testResourceURL).
		Return(&providers.ResourceServer{ID: testResourceURL, Identifier: testResourceURL}, nil)
	// rs1 only supports "read"; "write" is invalid.
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, testResourceURL, mock.Anything).
		Return([]string{"write"}, nil)

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeWithTwoResources, nil)

	var capturedAudiences []string
	var capturedScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			capturedScopes = ctx.Scopes
			return true
		})).Return(func(_ context.Context, ctx *tokenservice.AccessTokenBuildContext) (*model.TokenDTO, error) {
		return &model.TokenDTO{
			Token:     "mock-jwt-token",
			TokenType: constants.TokenTypeBearer,
			IssuedAt:  time.Now().Unix(),
			ExpiresIn: 3600,
			Scopes:    ctx.Scopes,
			ClientID:  testClientID,
		}, nil
	})

	tokenReq := *suite.testTokenReq
	tokenReq.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{testResourceURL}, capturedAudiences)
	assert.Equal(suite.T(), []string{"read"}, capturedScopes)
	assert.Equal(suite.T(), []string{testResourceURL}, result.AccessToken.OriginalAudiences)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_TokenRequestNarrowsFromImplicitAllRSSet() {
	// When the auth code carried no resources, the token request may bind to any registered RS by
	// identifier; unknown identifiers are rejected as invalid_target by ResolveTargetResourceServer.
	authCodeNoResources := suite.testAuthzCode
	authCodeNoResources.Resources = nil

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCodeNoResources, nil)

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return true
		})).Return(&model.TokenDTO{
		Token:     "mock-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	tokenReq := *suite.testTokenReq
	tokenReq.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{testResourceURL}, capturedAudiences)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_DPoPBoundCode_NoProof_InvalidGrant() {
	authzCodeBound := suite.testAuthzCode
	authzCodeBound.DPoPJkt = testDPoPThumbprint
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeBound, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Contains(suite.T(), err.ErrorDescription, "DPoP proof required")
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_DPoPBoundCode_ProofMismatch_InvalidGrant() {
	authzCodeBound := suite.testAuthzCode
	authzCodeBound.DPoPJkt = testDPoPThumbprint
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeBound, nil)

	ctx := dpop.WithJkt(context.Background(), "thumbprint-xyz")
	result, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Contains(suite.T(), err.ErrorDescription, "does not match")
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_DPoPBoundCode_ProofMatches_Success() {
	authzCodeBound := suite.testAuthzCode
	authzCodeBound.DPoPJkt = testDPoPThumbprint
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authzCodeBound, nil)

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == testDPoPThumbprint
		})).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeDPoP,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testDPoPThumbprint)
	result, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, result.AccessToken.TokenType)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_DownscopeValidationError() {
	authCode := suite.testAuthzCode
	authCode.Resources = []string{testResourceURL}
	authCode.Scopes = "read write"

	suite.mockResourceService.ExpectedCalls = nil
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, testResourceURL).
		Return(&providers.ResourceServer{ID: testResourceURL, Identifier: testResourceURL}, nil)
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, testResourceURL, mock.Anything).
		Return([]string(nil), &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "RES-5001"})

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)

	tokenReq := *suite.testTokenReq
	tokenReq.Resources = []string{testResourceURL}

	result, err := suite.handler.HandleGrant(context.Background(), &tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// TestResolveAuthTime_ZeroFallsBackToCreation covers codes minted before AuthTime existed as a field:
// they unmarshal from the runtime store with a zero value, so a code still in flight across an
// upgrade must not report a year-1 authentication. Its creation time is the right stand-in, since
// authorization did not consult an existing session for those codes.
func (suite *AuthorizationCodeGrantHandlerTestSuite) TestResolveAuthTime_ZeroFallsBackToCreation() {
	created := time.Now().Add(-2 * time.Minute)
	code := &authz.AuthorizationCode{TimeCreated: created}

	got := resolveAuthTime(code)

	suite.Equal(created.Unix(), got, "a zero AuthTime should fall back to the code's creation time")
	suite.Positive(got, "the fallback must never yield a negative Unix timestamp")
}

// TestResolveAuthTime_PrefersAuthTime verifies the normal path: when the field is set it wins, which
// is what keeps auth_time stable across a reused session.
func (suite *AuthorizationCodeGrantHandlerTestSuite) TestResolveAuthTime_PrefersAuthTime() {
	authenticated := time.Now().Add(-time.Hour)
	code := &authz.AuthorizationCode{
		TimeCreated: time.Now(),
		AuthTime:    authenticated,
	}

	got := resolveAuthTime(code)

	suite.Equal(authenticated.Unix(), got,
		"auth_time must report the authentication, not when the code was minted")
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_AccessTokenCarriesAuthTime() {
	authenticated := time.Now().Add(-time.Hour)
	code := suite.testAuthzCode
	code.AuthTime = authenticated
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&code, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.AuthTime == authenticated.Unix()
		})).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		ClientID:  testClientID,
		Subject:   testUserID,
	}, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Nil(err)
	suite.NotNil(result)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// testSessionID is the SSO session id the grant tests carry through the sid path.
const testSessionID = "sess-1"

// The code's session id reaches both the ID token and the grant response.
func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_CarriesCodeSessionID() {
	authCode := suite.testAuthzCode
	authCode.Scopes = oidcReadWriteScopes
	authCode.SessionID = testSessionID

	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "test-jwt-token",
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"openid", "read", "write"},
		ClientID:  testClientID,
	}, nil)
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.IDTokenBuildContext) bool {
			return ctx.SessionID == testSessionID
		})).Return(&model.TokenDTO{Token: "test-id-token"}, nil)

	result, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), testSessionID, result.SessionID)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_CapsTokensAtSessionDeadline() {
	deadline := time.Now().Add(30 * time.Minute).UTC()
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).Return(deadline, true, nil).Once()
	suite.handler.ssoSession = sessions
	authCode := suite.testAuthzCode
	authCode.SessionID = testSessionID
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool { return ctx.SessionDeadline.Equal(deadline) })).
		Return(&model.TokenDTO{Token: "test-jwt-token", ExpiresIn: 1800, ClientID: testClientID}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal(deadline, result.SessionDeadline)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_EndedSessionRefusesTokens() {
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).
		Return(time.Time{}, false, nil).Once()
	suite.handler.ssoSession = sessions
	authCode := suite.testAuthzCode
	authCode.SessionID = testSessionID
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Nil(result)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// redeemBoundCode redeems a code bound to testResourceURL against the given deny list, echoing the minted scopes.
func (suite *AuthorizationCodeGrantHandlerTestSuite) redeemBoundCode(scopes string,
	rows ...revocation.CriteriaRevocation) (*model.TokenResponseDTO, *model.ErrorResponse) {
	authCode := suite.testAuthzCode
	authCode.Scopes = scopes
	authCode.Resources = []string{testResourceURL}
	authCode.TokenFamilyID = "family-1"
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(
		func(_ context.Context, ctx *tokenservice.AccessTokenBuildContext) (*model.TokenDTO, error) {
			return &model.TokenDTO{Token: "test-jwt-token", Scopes: ctx.Scopes, ClientID: testClientID}, nil
		}).Maybe()
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "test-id-token"}, nil).Maybe()
	suite.mockEnforcement.EXPECT().EnsureNotRevoked(mock.Anything, mock.Anything).
		RunAndReturn(denyListLookup(rows...))
	suite.handler.enforcementService = suite.mockEnforcement

	return suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_ScopeRevokedForSubjectAfterIssueIsNotMinted() {
	result, errResp := suite.redeemBoundCode(oidcReadWriteScopes, revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue(testUserID, testResourceURL, "write"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
	})

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read"}, result.AccessToken.Scopes)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_ScopeRevokedDeploymentWideAfterIssueIsNotMinted() {
	result, errResp := suite.redeemBoundCode(oidcReadWriteScopes, revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeScope,
			Value: sharedrevocation.ScopeCriterionValue(testResourceURL, "read"),
		},
		Reason: revocation.RevocationReasonActionDeleted,
		Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
	})

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "write"}, result.AccessToken.Scopes)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_EveryScopeRevokedAfterIssueIsRefused() {
	revokedAfterIssue := func(scope string) revocation.CriteriaRevocation {
		return revocation.CriteriaRevocation{
			Criterion: revocation.Criterion{
				Type:  revocation.CriterionTypeEntityScope,
				Value: sharedrevocation.EntityScopeCriterionValue(testUserID, testResourceURL, scope),
			},
			Reason: revocation.RevocationReasonRoleAssignmentRemoved,
			Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
		}
	}

	result, errResp := suite.redeemBoundCode("read write", revokedAfterIssue("read"), revokedAfterIssue("write"))

	suite.Nil(result)
	suite.Equal(&model.ErrorResponse{
		Error: constants.ErrorInvalidGrant, ErrorDescription: "The authorization grant has been revoked"}, errResp)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_EveryPermissionRevokedStillMintsOIDCScopes() {
	result, errResp := suite.redeemBoundCode("openid read", revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue(testUserID, testResourceURL, "read"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
	})

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid"}, result.AccessToken.Scopes)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_ScopeRevokedBeforeIssueIsMinted() {
	result, errResp := suite.redeemBoundCode(oidcReadWriteScopes, revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue(testUserID, testResourceURL, "write"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: suite.testAuthzCode.TimeCreated.Add(-time.Minute),
	})

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read", "write"}, result.AccessToken.Scopes)
	suite.mockEnforcement.AssertNumberOfCalls(suite.T(), "EnsureNotRevoked", 1)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_OIDCScopesAreNotRevocationCriteria() {
	result, errResp := suite.redeemBoundCode("openid profile read", revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue(testUserID, testResourceURL, "profile"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
	})

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "profile", "read"}, result.AccessToken.Scopes)
	suite.mockEnforcement.AssertCalled(suite.T(), "EnsureNotRevoked", mock.Anything,
		revocation.RevocationIdentity{
			EstablishedAt: suite.testAuthzCode.TimeCreated.UTC().Truncate(time.Second),
			Criteria: append(revocation.ScopeCriteria(testUserID, []string{testResourceURL}, []string{"read"}),
				[]revocation.Criterion{
					{Type: revocation.CriterionTypeTokenFamily, Value: "family-1"},
					{Type: revocation.CriterionTypeSubject, Value: testUserID},
					{Type: revocation.CriterionTypeApplicationKey, Value: testClientID},
				}...),
		})
}

// redeemCodeIssuedIn redeems a bound code whose sign-in recorded ouID, against the given deny list.
func (suite *AuthorizationCodeGrantHandlerTestSuite) redeemCodeIssuedIn(ouID string,
	rows ...revocation.CriteriaRevocation) (*model.TokenResponseDTO, *model.ErrorResponse) {
	suite.testAuthzCode.AttributeCacheID = testCacheID
	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: map[string]interface{}{"ouId": ouID}},
			(*tidcommon.ServiceError)(nil))
	return suite.redeemBoundCode(oidcReadWriteScopes, rows...)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_UserUnsharedFromTheCodesUnitIsRefused() {
	result, errResp := suite.redeemCodeIssuedIn("ou-a", revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeSubjectOU,
			Value: sharedrevocation.SubjectOUCriterionValue(testUserID, "ou-a"),
		},
		Reason: revocation.RevocationReason("resource_unshared"),
		Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
	})

	suite.Nil(result)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_UnsharingFromAnotherUnitLeavesTheCode() {
	result, errResp := suite.redeemCodeIssuedIn("ou-b", revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeSubjectOU,
			Value: sharedrevocation.SubjectOUCriterionValue(testUserID, "ou-a"),
		},
		Reason: revocation.RevocationReason("resource_unshared"),
		Cutoff: suite.testAuthzCode.TimeCreated.Add(time.Minute),
	})

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read", "write"}, result.AccessToken.Scopes)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_GrantRevokedAfterIssueIsRefused() {
	testCases := []struct {
		name      string
		criterion revocation.Criterion
		reason    revocation.RevocationReason
	}{
		{"Subject", revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: testUserID},
			revocation.RevocationReasonUserDeleted},
		{"Application", revocation.Criterion{Type: revocation.CriterionTypeApplicationKey, Value: testClientID},
			revocation.RevocationReasonApplicationSecretRegenerated},
		{"TokenFamily", revocation.Criterion{Type: revocation.CriterionTypeTokenFamily, Value: "family-1"},
			revocation.RevocationReasonSessionLogout},
	}
	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()

			result, errResp := suite.redeemBoundCode(oidcReadWriteScopes, revocation.CriteriaRevocation{
				Criterion: tc.criterion,
				Reason:    tc.reason,
				Cutoff:    suite.testAuthzCode.TimeCreated.Add(time.Minute),
			})

			suite.Nil(result)
			suite.Require().NotNil(errResp)
			suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
			suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
		})
	}
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestHandleGrant_DenyListUnavailableIsRefused() {
	authCode := suite.testAuthzCode
	authCode.Resources = []string{testResourceURL}
	suite.mockAuthzService.On("GetAuthorizationCodeDetails", mock.Anything, testClientID, "test-auth-code").
		Return(&authCode, nil)
	suite.mockEnforcement.EXPECT().EnsureNotRevoked(mock.Anything, mock.Anything).
		Return(revocation.ErrEnforcementUnavailable)
	suite.handler.enforcementService = suite.mockEnforcement

	result, errResp := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Nil(result)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// boundSessions is the SSO sessions the callback kept on the test code.
var boundSessions = []model.SessionData{
	{FlowIdentifier: "77e0937879f72858", SessionHandle: "handle-abc"},
	{FlowIdentifier: "f51bdb0f22d906bb", SessionHandle: "handle-def"},
}

// boundCode returns the test code keeping the SSO sessions the callback bound to it.
func (suite *AuthorizationCodeGrantHandlerTestSuite) boundCode() authz.AuthorizationCode {
	code := suite.testAuthzCode
	code.SubjectID = "user-entity-id"
	code.SessionData = boundSessions
	return code
}

// sessionsLastingAnHour gives the handler an SSO session service whose sessions last an hour.
func (suite *AuthorizationCodeGrantHandlerTestSuite) sessionsLastingAnHour() {
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteTimeout(mock.Anything).Return(time.Hour)
	suite.handler.ssoSession = sessions
}

// postedSessions returns sessions as the callback posts them, each saying it has the given seconds left; a nil
// one says nothing.
func postedSessions(expiresIn ...*int64) []model.SessionData {
	sessions := make([]model.SessionData, 0, len(expiresIn))
	for i, seconds := range expiresIn {
		sessions = append(sessions, model.SessionData{
			FlowIdentifier: fmt.Sprintf("flow-%d", i), SessionHandle: "handle", ExpiresIn: seconds,
		})
	}
	return sessions
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestDeviceSecret_LastsUntilItsSessionsEnd() {
	suite.sessionsLastingAnHour()
	code := suite.testAuthzCode
	code.SubjectID = "subject-entity"
	code.TimeCreated = time.Now()
	code.SessionData = postedSessions(new(int64(600)))
	var built *tokenservice.DeviceSecretBuildContext
	suite.mockTokenBuilder.EXPECT().BuildDeviceSecret(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, c *tokenservice.DeviceSecretBuildContext) (*model.TokenDTO, error) {
			built = c
			return &model.TokenDTO{Token: "device-secret"}, nil
		})

	got := suite.handler.deviceSecret(context.Background(), &code, suite.oauthApp, log.GetLogger())

	suite.Equal("device-secret", got.Token)
	suite.Require().NotNil(built)
	suite.Equal("subject-entity", built.SubjectID)
	suite.NotEqual(code.AuthorizedUserID, built.SubjectID)
	suite.Equal(code.SessionData, built.SessionData)
	suite.LessOrEqual(built.ValidityPeriod, int64(600), "the device secret ends with its session, not the validity")
	suite.Positive(built.ValidityPeriod)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestDeviceSecret_NoneWhenItsSessionsHaveEnded() {
	suite.sessionsLastingAnHour()
	code := suite.testAuthzCode
	code.TimeCreated = time.Now().Add(-10 * time.Minute)
	code.SessionData = postedSessions(new(int64(60)), new(int64(120)))

	got := suite.handler.deviceSecret(context.Background(), &code, suite.oauthApp, log.GetLogger())

	suite.Empty(got.Token)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildDeviceSecret", mock.Anything, mock.Anything)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestDeviceSecretLifetime() {
	now := time.Unix(1700000000, 0)
	cases := []struct {
		name      string
		postedAt  time.Time
		expiresIn []*int64
		want      time.Duration
		wantAlive bool
	}{
		{"until its session ends", now, []*int64{new(int64(600))}, 600 * time.Second, true},
		{"until the last of its sessions ends", now, []*int64{new(int64(600)), new(int64(1200))},
			1200 * time.Second, true},
		{"less the time since the sessions were posted", now.Add(-100 * time.Second), []*int64{new(int64(600))},
			500 * time.Second, true},
		{"never longer than the validity", now, []*int64{new(int64(7200))}, time.Hour, true},
		{"a time left beyond the clock is capped", now, []*int64{new(int64(math.MaxInt64))}, time.Hour, true},
		{"the validity when a session does not say", now, []*int64{new(int64(600)), nil}, time.Hour, true},
		{"the validity when the posting time is unknown", time.Time{}, []*int64{new(int64(600))}, time.Hour, true},
		{"an ended session does not extend it", now, []*int64{new(int64(600)), new(int64(0))}, 600 * time.Second, true},
		{"none when every session has ended", now, []*int64{new(int64(0)), new(int64(-5))}, 0, false},
		{"none when the sessions ended since they were posted", now.Add(-10 * time.Minute),
			[]*int64{new(int64(60))}, 0, false},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			got, alive := suite.handler.deviceSecretLifetime(postedSessions(tc.expiresIn...), tc.postedAt, now,
				time.Hour)

			suite.Equal(tc.wantAlive, alive)
			suite.Equal(tc.want, got)
		})
	}
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestDeviceSecret_NoneWhenTheCodeKeepsNoSession() {
	code := suite.testAuthzCode

	got := suite.handler.deviceSecret(context.Background(), &code, suite.oauthApp, log.GetLogger())

	suite.Empty(got.Token)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildDeviceSecret", mock.Anything, mock.Anything)
}

func (suite *AuthorizationCodeGrantHandlerTestSuite) TestDeviceSecret_NoneWithoutASessionService() {
	code := suite.boundCode()

	got := suite.handler.deviceSecret(context.Background(), &code, suite.oauthApp, log.GetLogger())

	suite.Empty(got.Token)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildDeviceSecret", mock.Anything, mock.Anything)
}
