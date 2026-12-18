// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authzdetailcommon "github.com/thunder-id/thunderid/internal/authzdetail/common"
	authzdetailexec "github.com/thunder-id/thunderid/internal/authzdetail/exec"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/config"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

// nolint:gosec // Test token, not a real credential
const testJWTToken = "test-jwt-token-123"
const testResourceURL = "https://mcp.example.com/mcp"
const testEntityID = "agent-entity-123"

// testAppOUID is the organization unit owning the suite's application.
const testAppOUID = "ou-app-owner"

// Default target resource server resolved for requests without a resource parameter.
const defaultRSID = "rs-1"
const defaultRSIdentifier = "https://api.example.com"

type ClientCredentialsGrantHandlerTestSuite struct {
	suite.Suite
	mockJWTService      *jwtmock.JWTServiceInterfaceMock
	mockTokenBuilder    *tokenservicemock.TokenBuilderInterfaceMock
	mockOUService       *ouprovidermock.OrganizationUnitProviderMock
	mockAuthzService    *authzmock.AuthorizationProviderMock
	mockEntityProvider  *actorprovidermock.ActorProviderMock
	mockResourceService *resourcemock.ResourceServiceInterfaceMock
	handler             *clientCredentialsGrantHandler
	oauthApp            *providers.OAuthClient
}

func TestClientCredentialsGrantHandlerSuite(t *testing.T) {
	suite.Run(t, new(ClientCredentialsGrantHandlerTestSuite))
}

func (suite *ClientCredentialsGrantHandlerTestSuite) SetupTest() {
	// Initialize Runtime for tests
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://auth.example.com",
			ValidityPeriod: 3600,
		},
	}
	err := config.InitializeServerRuntime("", testConfig)
	assert.NoError(suite.T(), err)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
	suite.mockOUService = ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	suite.mockAuthzService = authzmock.NewAuthorizationProviderMock(suite.T())
	suite.mockEntityProvider = actorprovidermock.NewActorProviderMock(suite.T())
	suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())

	// Explicit resource resolves to an RS whose ID and Identifier are the identifier; an empty
	// identifier resolves to the configured default resource server, as the default-aware provider does.
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, mock.Anything).
		Return(func(_ context.Context, identifier string) *providers.ResourceServer {
			if identifier == "" {
				return &providers.ResourceServer{ID: defaultRSID, Identifier: defaultRSIdentifier}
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

	suite.handler = &clientCredentialsGrantHandler{
		authzDetails:    noAuthzDetails(),
		tokenBuilder:    suite.mockTokenBuilder,
		ouService:       suite.mockOUService,
		authzService:    suite.mockAuthzService,
		actorProvider:   suite.mockEntityProvider,
		resourceService: suite.mockResourceService,
	}
	suite.mockEntityProvider.On("GetActorGroups", mock.Anything, mock.Anything).
		Return([]providers.EntityGroup{}, nil).Maybe()

	suite.oauthApp = &providers.OAuthClient{
		ID:                      testEntityID,
		OUID:                    testAppOUID,
		ClientID:                testClientID,
		RedirectURIs:            []string{"https://example.com/callback"},
		GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
		ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
	}
}

// mockEvaluateAccessBatch stubs EvaluateAccessBatch, asserting each evaluation targets the given
// resource server ID and counts only the role assignments made in assignmentOUID (any organization
// unit when it is empty), and returning the given authorized scopes as allowed.
func mockEvaluateAccessBatch(
	authzService *authzmock.AuthorizationProviderMock,
	entityID string,
	assignmentOUID string,
	resourceServerID string,
	requestedScopes []string,
	authorizedScopes []string,
) {
	authorizedScopeSet := make(map[string]bool, len(authorizedScopes))
	for _, scope := range authorizedScopes {
		authorizedScopeSet[scope] = true
	}

	evaluations := make([]providers.AccessEvaluationResponse, 0, len(requestedScopes))
	for _, scope := range requestedScopes {
		evaluations = append(evaluations, providers.AccessEvaluationResponse{
			Decision: authorizedScopeSet[scope],
		})
	}

	authzService.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			if len(req.Evaluations) != len(requestedScopes) {
				return false
			}
			for i, scope := range requestedScopes {
				evaluation := req.Evaluations[i]
				if evaluation.Subject.ID != entityID ||
					evaluation.OUID != assignmentOUID ||
					len(evaluation.Subject.GroupIDs) != 0 ||
					evaluation.ResourceServer.ID != resourceServerID ||
					evaluation.Permission.Name != scope {
					return false
				}
			}
			return true
		})).
		Return(&providers.AccessEvaluationsResponse{Evaluations: evaluations}, nil)
}

func TestBuildAccessEvaluationsRequestUsesEntityCategory(t *testing.T) {
	for _, test := range []struct {
		category providers.EntityCategory
		typeName string
	}{
		{category: providers.EntityCategoryApp, typeName: providers.EntityCategoryApp.String()},
		{category: providers.EntityCategoryAgent, typeName: providers.EntityCategoryAgent.String()},
		{category: providers.EntityCategoryUser, typeName: providers.EntityCategoryUser.String()},
	} {
		request := tokenservice.BuildAccessEvaluationsRequest(
			"entity-1", test.category.String(), nil, nil, []string{"bookings:view"}, "rs-1", nil,
		)

		assert.Len(t, request.Evaluations, 1)
		assert.Equal(t, test.typeName, request.Evaluations[0].Subject.Category)
	}
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestNewClientCredentialsGrantHandler() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	handler := newClientCredentialsGrantHandler(
		suite.mockTokenBuilder, suite.mockOUService, suite.mockAuthzService,
		suite.mockEntityProvider, suite.mockResourceService, governance, noAuthzDetails())
	assert.NotNil(suite.T(), handler)
	assert.Implements(suite.T(), (*GrantHandlerInterface)(nil), handler)
	assert.Equal(suite.T(), governance, handler.(*clientCredentialsGrantHandler).governance)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestValidateGrant_Success() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.Nil(suite.T(), result)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestValidateGrant_WrongGrantType() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "authorization_code",
		ClientID:     testClientID,
		ClientSecret: "secret123",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorUnsupportedGrantType, result.Error)
	assert.Equal(suite.T(), "Unsupported grant type", result.ErrorDescription)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestValidateGrant_PublicClientRefused() {
	app := *suite.oauthApp
	app.PublicClient = true
	app.TokenEndpointAuthMethod = providers.TokenEndpointAuthMethodNone
	tokenRequest := &model.TokenRequest{
		GrantType: "client_credentials",
		ClientID:  testClientID,
		Scope:     "read",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, &app)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidClient, result.Error)
	assert.Equal(suite.T(), "The client_credentials grant requires a confidential client", result.ErrorDescription)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_Success() {
	testCases := []struct {
		name              string
		scope             string
		expectedJWTClaims map[string]interface{}
		expectedScopes    []string
		expectedAudience  string
	}{
		{
			name:              "WithValidScope",
			scope:             "read write",
			expectedJWTClaims: map[string]interface{}{"scope": "read write"},
			expectedScopes:    []string{"read", "write"},
			expectedAudience:  defaultRSIdentifier,
		},
		{
			// No scopes and no resource: not bound to a resource server, so aud is the client_id.
			name:              "WithoutScope",
			scope:             "",
			expectedJWTClaims: map[string]interface{}{},
			expectedScopes:    []string{},
			expectedAudience:  testClientID,
		},
		{
			name:              "WithWhitespaceScope",
			scope:             "   ",
			expectedJWTClaims: map[string]interface{}{},
			expectedScopes:    []string{},
			expectedAudience:  testClientID,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			// Reset mocks for each test case
			suite.mockJWTService.Mock = mock.Mock{}
			suite.mockAuthzService.Mock = mock.Mock{}

			tokenRequest := &model.TokenRequest{
				GrantType:    "client_credentials",
				ClientID:     testClientID,
				ClientSecret: "secret123",
				Scope:        tc.scope,
			}

			// Mock authz service for non-OIDC scopes. No resource param -> default RS.
			if len(tc.expectedScopes) > 0 {
				mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
					tc.expectedScopes, tc.expectedScopes)
			}

			expectedToken := testJWTToken
			suite.mockTokenBuilder.On("BuildAccessToken",
				mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					return ctx.Subject == testEntityID &&
						(len(ctx.Audiences) == 1 && ctx.Audiences[0] == tc.expectedAudience) &&
						ctx.ClientID == testClientID &&
						tokenservice.JoinScopes(ctx.Scopes) == tokenservice.JoinScopes(tc.expectedScopes)
				})).Return(&model.TokenDTO{
				Token:     expectedToken,
				TokenType: constants.TokenTypeBearer,
				IssuedAt:  int64(1234567890),
				ExpiresIn: 3600,
				Scopes:    tc.expectedScopes,
				ClientID:  testClientID,
				Subject:   testEntityID,
				Audiences: []string{tc.expectedAudience},
			}, nil)

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			assert.Nil(t, errResp)
			assert.NotNil(t, result)
			assert.Equal(t, expectedToken, result.AccessToken.Token)
			assert.Equal(t, constants.TokenTypeBearer, result.AccessToken.TokenType)
			assert.Equal(t, int64(3600), result.AccessToken.ExpiresIn)
			assert.Equal(t, tc.expectedScopes, result.AccessToken.Scopes)
			assert.Equal(t, testClientID, result.AccessToken.ClientID)

			// The sub claim must be the resource entity ID, not the OAuth client_id.
			assert.Equal(t, testEntityID, result.AccessToken.Subject)
			assert.NotEqual(t, result.AccessToken.ClientID, result.AccessToken.Subject)
			// The token is bound to a single audience: the target resource server, or the client_id
			// when there are no scopes to bind to a resource server.
			assert.Equal(t, []string{tc.expectedAudience}, result.AccessToken.Audiences)

			suite.mockTokenBuilder.AssertExpectations(t)
		})
	}
}

// A scopeless request (not bound to a resource server) uses the app's configured default audience
// for the aud claim instead of the client_id.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_ScopelessUsesConfiguredDefaultAudience() {
	suite.mockJWTService.Mock = mock.Mock{}
	suite.oauthApp.Token = &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			DefaultAudience: "https://api.example.com/booking",
		},
	}

	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "",
	}

	expectedAudiences := []string{"https://api.example.com/booking"}
	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testEntityID &&
				slices.Equal(ctx.Audiences, expectedAudiences) &&
				ctx.ClientID == testClientID &&
				len(ctx.Scopes) == 0
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
		Subject:   testEntityID,
		Audiences: expectedAudiences,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedAudiences, result.AccessToken.Audiences)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_JWTGenerationError() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read"}, []string{"read"})

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("JWT generation failed"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	assert.Equal(suite.T(), "Failed to generate token", errResp.ErrorDescription)

	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_NilTokenAttributes() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read"}, []string{"read"})

	expectedToken := testJWTToken
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testEntityID &&
				(len(ctx.Audiences) == 1 && ctx.Audiences[0] == defaultRSIdentifier) &&
				tokenservice.JoinScopes(ctx.Scopes) == testScopeRead
		})).Return(&model.TokenDTO{
		Token:     expectedToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		ClientID:  "client123",
		Subject:   testEntityID,
		Audiences: []string{defaultRSIdentifier},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.AccessToken.Token)

	// The sub claim must be the resource entity ID, not the OAuth client_id.
	assert.Equal(suite.T(), testEntityID, result.AccessToken.Subject)
	assert.Equal(suite.T(), []string{defaultRSIdentifier}, result.AccessToken.Audiences)

	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_TokenTimingValidation() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read"}, []string{"read"})

	expectedToken := testJWTToken
	now := time.Now().Unix()
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{
			Token:     expectedToken,
			TokenType: constants.TokenTypeBearer,
			IssuedAt:  now,
			ExpiresIn: 3600,
			Scopes:    []string{"read"},
			ClientID:  testClientID,
		}, nil)

	startTime := time.Now().Unix()
	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)
	endTime := time.Now().Unix()

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)

	// Verify the issued time is within reasonable bounds
	assert.GreaterOrEqual(suite.T(), result.AccessToken.IssuedAt, startTime)
	assert.LessOrEqual(suite.T(), result.AccessToken.IssuedAt, endTime)

	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_ClientAttributeError() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	oauthAppWithOU := &providers.OAuthClient{
		ID:                      "app123",
		ClientID:                testClientID,
		OUID:                    "ou-456",
		GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				ClientConfig: &providers.AccessTokenSubConfig{Attributes: []string{constants.ClaimOUID}},
			},
		},
	}

	mockEvaluateAccessBatch(suite.mockAuthzService, oauthAppWithOU.ID, oauthAppWithOU.OUID,
		defaultRSID, []string{"read"}, []string{"read"})

	suite.mockOUService.On("GetOrganizationUnit", context.Background(), "ou-456").Return(
		providers.OrganizationUnit{},
		&tidcommon.ServiceError{
			Code:  "OU-0001",
			Error: tidcommon.I18nMessage{Key: "error.test.not_found", DefaultValue: "not found"},
		},
	)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, oauthAppWithOU)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	assert.Equal(suite.T(), "Failed to generate token", errResp.ErrorDescription)
}

// ResourceServer Parameter Tests (RFC 8707) for Client Credentials Grant

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_WithResourceParameter() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
		Resources:    []string{testResourceURL},
	}

	// The explicit resource resolves to an RS whose ID and Identifier equal the resource URL;
	// authz must be evaluated against that RS ID.
	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, testResourceURL,
		[]string{"read"}, []string{"read"})

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return ctx.Subject == testEntityID &&
				len(ctx.Audiences) == 1 &&
				ctx.Audiences[0] == testResourceURL
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		ClientID:  "client123",
		Subject:   testEntityID,
		Audiences: []string{testResourceURL},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)

	// aud contains only the resolved RS identifier (single-audience binding).
	assert.Equal(suite.T(), []string{testResourceURL}, capturedAudiences)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_WithoutResourceParameter() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	// No resource param -> default RS resolved via server-config; authz targets the default RS ID.
	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read"}, []string{"read"})

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return ctx.Subject == testEntityID &&
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == defaultRSIdentifier
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		ClientID:  "client123",
		Subject:   testEntityID,
		Audiences: []string{defaultRSIdentifier},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)

	// With no resource param the token is bound to the configured default resource server.
	assert.Equal(suite.T(), []string{defaultRSIdentifier}, capturedAudiences)
	assert.Equal(suite.T(), []string{defaultRSIdentifier}, result.AccessToken.Audiences)
}

// App Authorization Integration Tests — verify scope filtering via RBAC roles

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_PartialScopeAuthorization() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read write delete",
	}

	// App is only authorized for "read" and "write" via its role assignments.
	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read", "write", "delete"}, []string{"read", "write"})

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == tokenservice.JoinScopes([]string{"read", "write"})
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_NoAuthorizedScopes() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "admin:full",
	}

	// App has no role granting "admin:full".
	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"admin:full"}, []string{})

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Scopes) == 0
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.AccessToken.Scopes)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthzServiceError() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return((*providers.AccessEvaluationsResponse)(nil),
			&tidcommon.ServiceError{
				Code: "AUTHZ-0001",
				Error: tidcommon.I18nMessage{
					Key: "error.test.authorization_check_failed", DefaultValue: "authorization check failed",
				},
			})

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_EmptyScope_SkipsAuthzCall() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "",
	}

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Scopes) == 0
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	// Verify authz service was NOT called when no scopes requested.
	suite.mockAuthzService.AssertNotCalled(suite.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// Only an agent's token for an organization unit counts the roles held in that unit. Without a named unit an
// agent counts its own unit's roles, and an application always does.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_EvaluatesRolesInTheTokensUnit() {
	testCases := []struct {
		name        string
		category    providers.EntityCategory
		accessingOU string
		wantOU      string
	}{
		{name: "AgentTokenForAUnit", category: providers.EntityCategoryAgent, accessingOU: "ou-shared",
			wantOU: "ou-shared"},
		{name: "AgentTokenWithNoUnit", category: providers.EntityCategoryAgent, wantOU: testAppOUID},
		{name: "ApplicationTokenForAUnit", category: providers.EntityCategoryApp, accessingOU: "ou-shared",
			wantOU: testAppOUID},
	}
	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.mockAuthzService.Mock = mock.Mock{}
			suite.mockTokenBuilder.Mock = mock.Mock{}
			client := *suite.oauthApp
			client.EntityCategory = tc.category
			mockEvaluateAccessBatch(suite.mockAuthzService, client.ID, tc.wantOU, defaultRSID,
				[]string{testScopeRead}, []string{testScopeRead})
			suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					return tokenservice.JoinScopes(ctx.Scopes) == testScopeRead
				})).Return(&model.TokenDTO{Token: testJWTToken, TokenType: constants.TokenTypeBearer,
				Scopes: []string{testScopeRead}, ClientID: testClientID}, nil)
			ctx := context.Background()
			if tc.accessingOU != "" {
				ctx = syscontext.WithAccessingOUID(ctx, tc.accessingOU)
			}

			result, errResp := suite.handler.HandleGrant(ctx, &model.TokenRequest{
				GrantType: "client_credentials", ClientID: testClientID, ClientSecret: "secret123",
				Scope: testScopeRead,
			}, &client)

			suite.Require().Nil(errResp)
			suite.Equal([]string{testScopeRead}, result.AccessToken.Scopes)
		})
	}
}

// An agent's token for an organization unit has its authorization details decided in that unit as well.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AgentDetailsForAUnitAreDecidedThere() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	agent := *suite.oauthApp
	agent.EntityCategory = providers.EntityCategoryAgent
	inUnit := providers.EntityReference{EntityID: agent.ID, EntityCategory: string(agent.EntityCategory),
		OUID: "ou-shared"}
	authzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testAuthorizationDetails)).
		Return(testPreparedDetails, nil)
	authzDetails.EXPECT().ProcessAuthorizationDetails(mock.Anything, mock.Anything, inUnit, agent.ClientID, inUnit,
		mock.Anything).Return(admitted(`{"type":"payment_initiation","amount":"10"}`), nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: testJWTToken, TokenType: constants.TokenTypeBearer, ClientID: testClientID}, nil)

	_, errResp := suite.handler.HandleGrant(syscontext.WithAccessingOUID(context.Background(), "ou-shared"),
		&model.TokenRequest{GrantType: "client_credentials", ClientID: testClientID, ClientSecret: "secret123",
			AuthorizationDetails: testAuthorizationDetails}, &agent)

	suite.Nil(errResp)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AgentOwnAttributes_EmbeddedInClientAttributes() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "",
	}

	agentApp := &providers.OAuthClient{
		ID:                      testEntityID,
		ClientID:                testClientID,
		EntityCategory:          providers.EntityCategoryAgent,
		GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				ClientConfig: &providers.AccessTokenSubConfig{Attributes: []string{"modelProvider"}},
			},
		},
	}

	suite.mockEntityProvider.On("GetActor", mock.Anything, agentApp.ID).Return(&providers.Entity{
		ID:         agentApp.ID,
		Attributes: []byte(`{"modelProvider":"anthropic"}`),
	}, (*tidcommon.ServiceError)(nil))

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectAttributes["modelProvider"] == "anthropic"
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, agentApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AgentSystemAttributes_Embedded() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "",
	}

	agentApp := &providers.OAuthClient{
		ID:                      testEntityID,
		ClientID:                testClientID,
		EntityCategory:          providers.EntityCategoryAgent,
		GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				ClientConfig: &providers.AccessTokenSubConfig{Attributes: []string{"name", "owner"}},
			},
		},
	}

	suite.mockEntityProvider.On("GetActor", mock.Anything, agentApp.ID).Return(&providers.Entity{
<<<<<<< HEAD
		ID:         agentApp.ID,
		Category:   providers.EntityCategoryAgent,
		Attributes: []byte(`{"name":"Ledger Agent"}`),
		SystemAttributes: []byte(`{"owner":{"id":"user-123","idType":"uuid","isLocal":true},` +
			`"clientId":"cid"}`),
=======
		ID:               agentApp.ID,
		Category:         providers.EntityCategoryAgent,
		SystemAttributes: []byte(`{"name":"Ledger Agent","owner":"user-123","clientId":"cid"}`),
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	}, (*tidcommon.ServiceError)(nil))

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectAttributes["name"] == "Ledger Agent" &&
				ctx.SubjectAttributes["owner"] == "user-123" &&
				ctx.SubjectAttributes["clientId"] == nil
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, agentApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_ApplicationSystemAttributes_NotEmbedded() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "",
	}

	appApp := &providers.OAuthClient{
		ID:                      testEntityID,
		ClientID:                testClientID,
		EntityCategory:          providers.EntityCategoryApp,
		GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				ClientConfig: &providers.AccessTokenSubConfig{Attributes: []string{"name", "owner"}},
			},
		},
	}

	// Applications store name in SystemAttributes too; the category gate must keep it out of the token.
	suite.mockEntityProvider.On("GetActor", mock.Anything, appApp.ID).Return(&providers.Entity{
		ID:               appApp.ID,
		Category:         providers.EntityCategoryApp,
		SystemAttributes: []byte(`{"name":"My Application","clientId":"cid"}`),
	}, (*tidcommon.ServiceError)(nil))

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectAttributes["name"] == nil && ctx.SubjectAttributes["owner"] == nil
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, appApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// Single-audience token binding tests (RFC 8707 + single-RS resolution).

// TestHandleGrant_ExplicitResource_PopulatesRSIDAndAudience verifies that an explicit resource
// binds both the authz evaluation (ResourceServer.ID) and the token audience to the resolved RS.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_ExplicitResource_PopulatesRSIDAndAudience() {
	const rsIdentifier = "https://rs01.example.com"

	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "r1:s1",
		Resources:    []string{rsIdentifier},
	}

	// The evaluation carries the resolved RS ID (equal to the identifier per the default stub).
	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, rsIdentifier,
		[]string{"r1:s1"}, []string{"r1:s1"})

	var capturedAudiences []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedAudiences = ctx.Audiences
			return true
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"r1:s1"},
		ClientID:  testClientID,
		Subject:   testEntityID,
		Audiences: []string{rsIdentifier},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{rsIdentifier}, capturedAudiences)
	suite.mockAuthzService.AssertExpectations(suite.T())
}

// TestHandleGrant_CollidingPermission_NotAuthorizedOnOtherRS verifies that when the same permission
// string is defined on RS-A and RS-B but the app is granted it only on RS-A, requesting RS-B does
// NOT authorize the colliding permission — the authz evaluation is scoped to RS-B's ID and returns
// Decision:false, so the scope is dropped.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_CollidingPermission_NotAuthorizedOnOtherRS() {
	const rsBIdentifier = "https://rs-b.example.com"

	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "shared:read",
		Resources:    []string{rsBIdentifier},
	}

	// "shared:read" is a valid permission on RS-B (ValidatePermissions returns no invalid),
	// but the app is not granted it there — the evaluation scoped to RS-B returns Decision:false.
	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, rsBIdentifier,
		[]string{"shared:read"}, []string{})

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Scopes) == 0 &&
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == rsBIdentifier
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{},
		ClientID:  testClientID,
		Subject:   testEntityID,
		Audiences: []string{rsBIdentifier},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	// The colliding permission is not granted on RS-B, so it is dropped from the token.
	assert.Empty(suite.T(), result.AccessToken.Scopes)
	suite.mockAuthzService.AssertExpectations(suite.T())
}

// TestHandleGrant_NoResourceNoDefault_InvalidTarget verifies that when no resource parameter is
// supplied and no default resource server is configured, HandleGrant rejects with invalid_target.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_NoResourceNoDefault_InvalidTarget() {
	mockTokenBuilder := tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
	mockAuthzService := authzmock.NewAuthorizationProviderMock(suite.T())
	mockResourceService := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	mockEntityProvider := actorprovidermock.NewActorProviderMock(suite.T())

	handler := &clientCredentialsGrantHandler{
		authzDetails:    noAuthzDetails(),
		tokenBuilder:    mockTokenBuilder,
		ouService:       suite.mockOUService,
		authzService:    mockAuthzService,
		actorProvider:   mockEntityProvider,
		resourceService: mockResourceService,
	}

	// No default resource server configured: the provider resolves the empty identifier to a client
	// error, which HandleGrant maps to invalid_target.
	mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, "").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RES-1003"})

	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	result, errResp := handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_DPoPProof_PropagatesJktToBuilder() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read"}, []string{"read"})

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == "thumbprint-cc"
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeDPoP,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
	}, nil)

	ctx := dpop.WithJkt(context.Background(), "thumbprint-cc")
	result, errResp := suite.handler.HandleGrant(ctx, tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, result.AccessToken.TokenType)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_NoDPoPProof_EmptyJkt() {
	tokenRequest := &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
		Scope:        "read",
	}

	mockEvaluateAccessBatch(suite.mockAuthzService, suite.oauthApp.ID, testAppOUID, defaultRSID,
		[]string{"read"}, []string{"read"})

	suite.mockTokenBuilder.On("BuildAccessToken",
		mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == ""
		})).Return(&model.TokenDTO{
		Token:     testJWTToken,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.TokenTypeBearer, result.AccessToken.TokenType)
}

// scopelessTokenRequest is a client_credentials request with no scope, so no authorization call is made.
func scopelessTokenRequest() *model.TokenRequest {
	return &model.TokenRequest{
		GrantType:    "client_credentials",
		ClientID:     testClientID,
		ClientSecret: "secret123",
	}
}

// An issued token stamps the client's last login with the client's entity ID.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_RecordsLoginOnSuccess() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	governance.On("RecordLogin", mock.Anything, testEntityID).Return((*tidcommon.ServiceError)(nil)).Once()
	suite.handler.governance = governance
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: testJWTToken, TokenType: constants.TokenTypeBearer}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), scopelessTokenRequest(), suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	governance.AssertExpectations(suite.T())
}

// A failed stamp does not fail the token response.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_RecordLoginFailureStillIssues() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	governance.On("RecordLogin", mock.Anything, testEntityID).Return(&tidcommon.InternalServerError).Once()
	suite.handler.governance = governance
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: testJWTToken, TokenType: constants.TokenTypeBearer}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), scopelessTokenRequest(), suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	suite.Require().NotNil(result)
	assert.Equal(suite.T(), testJWTToken, result.AccessToken.Token)
	governance.AssertExpectations(suite.T())
}

// A grant that issues no token records nothing.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_FailedGrantRecordsNoLogin() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	suite.handler.governance = governance
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("JWT generation failed"))

	result, errResp := suite.handler.HandleGrant(context.Background(), scopelessTokenRequest(), suite.oauthApp)

	assert.Nil(suite.T(), result)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	governance.AssertNotCalled(suite.T(), "RecordLogin", mock.Anything, mock.Anything)
}

// Without governance the grant issues and records nothing.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_NilGovernanceSkipsRecording() {
	suite.handler.governance = nil
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: testJWTToken, TokenType: constants.TokenTypeBearer}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), scopelessTokenRequest(), suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

const testAuthorizationDetails = `[{"type":"payment_initiation","amount":"10"}]`

// testPreparedDetails is the validated test detail as the provider prepares it.
var testPreparedDetails = []providers.AuthorizationDetail{{ID: "d1", Type: "payment_initiation", TypeID: "t1",
	TypeVersion: 1, Requested: json.RawMessage(`{"type":"payment_initiation","amount":"10"}`),
	Value: json.RawMessage(`{"type":"payment_initiation","amount":"10"}`)}}

// withDetailProvider has the provider prepare the requested details, and expects it to decide them with the
// client itself as the subject.
func (suite *ClientCredentialsGrantHandlerTestSuite) withDetailProvider(
	authzDetails *authzdetailprovidermock.AuthorizationDetailProviderMock,
) *authzdetailprovidermock.AuthorizationDetailProviderMock_ProcessAuthorizationDetails_Call {
	authzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testAuthorizationDetails)).
		Return(testPreparedDetails, nil)
	return authzDetails.EXPECT().ProcessAuthorizationDetails(mock.Anything,
		mock.MatchedBy(func(details []providers.AuthorizationDetail) bool {
			return len(details) == 1 && details[0].ID == "d1"
		}),
		suite.clientReference(), suite.oauthApp.ClientID, suite.clientReference(),
		mock.Anything)
}

// clientReference identifies the test client, which is also the subject of a client_credentials request.
func (suite *ClientCredentialsGrantHandlerTestSuite) clientReference() providers.EntityReference {
	return providers.EntityReference{EntityID: suite.oauthApp.ID, EntityCategory: string(suite.oauthApp.EntityCategory),
		OUID: suite.oauthApp.OUID}
}

// admitted returns the test detail as the provider admits it, with the given value.
func admitted(value string) []providers.AuthorizationDetail {
	return []providers.AuthorizationDetail{{ID: "d1", Type: "payment_initiation", Value: json.RawMessage(value),
		Admitted: true}}
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_Success() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		ClientSecret:         "secret123",
		AuthorizationDetails: testAuthorizationDetails,
	}
	value := `{"type":"payment_initiation","amount":"10","debtor":"DE12"}`
	processed := json.RawMessage(`[` + value + `]`)

	suite.withDetailProvider(authzDetails).Return(admitted(value), nil)

	var captured *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			captured = ctx
			return true
		})).Return(&model.TokenDTO{
		Token:                testJWTToken,
		TokenType:            constants.TokenTypeBearer,
		ClientID:             testClientID,
		AuthorizationDetails: processed,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.JSONEq(suite.T(), string(processed), string(captured.AuthorizationDetails),
		"the token carries the details the provider admitted, as it changed them")
	assert.Equal(suite.T(), testEntityID, captured.Subject)
	// Details without a resource bind the token to the default resource server, as permissions do.
	assert.Equal(suite.T(), []string{defaultRSIdentifier}, captured.Audiences)
	assert.Nil(suite.T(), tokenRequest.Resources)
	assert.Equal(suite.T(), processed, result.AccessToken.AuthorizationDetails)
}

// The approved authorization details reach the policy engine as context only.
func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_InEvaluationContext() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		ClientSecret:         "secret123",
		Scope:                "read write",
		AuthorizationDetails: testAuthorizationDetails,
	}
	suite.withDetailProvider(authzDetails).
		Return(admitted(`{"type":"payment_initiation","amount":"10","debtor":"DE12"}`), nil)

	var captured providers.AccessEvaluationsRequest
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			captured = args.Get(1).(providers.AccessEvaluationsRequest)
		}).
		Return(&providers.AccessEvaluationsResponse{
			Evaluations: []providers.AccessEvaluationResponse{{Decision: true}, {Decision: false}},
		}, nil)
	var builtScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			builtScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{Token: testJWTToken, TokenType: constants.TokenTypeBearer}, nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.Len(suite.T(), captured.Evaluations, 2)
	for _, evaluation := range captured.Evaluations {
		contextDetails, ok := evaluation.Context[providers.AccessEvaluationContextAuthorizationDetails]
		assert.True(suite.T(), ok)
		encoded, err := json.Marshal(contextDetails)
		assert.NoError(suite.T(), err)
		assert.JSONEq(suite.T(), `[{"type":"payment_initiation","amount":"10","debtor":"DE12"}]`, string(encoded),
			"the details are sent as the processors approved them")
	}
	assert.Equal(suite.T(), []string{"read"}, builtScopes)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_ExplicitResource() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		Resources:            []string{testResourceURL},
		AuthorizationDetails: testAuthorizationDetails,
	}
	suite.withDetailProvider(authzDetails).
		Return(admitted(`{"type":"payment_initiation","amount":"10"}`), nil)
	var captured *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			captured = ctx
			return true
		})).Return(&model.TokenDTO{Token: testJWTToken, TokenType: constants.TokenTypeBearer}, nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.Equal(suite.T(), []string{testResourceURL}, captured.Audiences)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_NoDefaultResourceServer() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	resourceService := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	resourceService.On("GetResourceServerByIdentifier", mock.Anything, "").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RSE-4041"})
	suite.handler.resourceService = resourceService
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		AuthorizationDetails: testAuthorizationDetails,
	}
	authzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testAuthorizationDetails)).
		Return(testPreparedDetails, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	authzDetails.AssertNotCalled(suite.T(), "ProcessAuthorizationDetails", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_ServiceUnavailable() {
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		AuthorizationDetails: testAuthorizationDetails,
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidAuthorizationDetails, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_ValidationError() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		Resources:            []string{testResourceURL},
		AuthorizationDetails: testAuthorizationDetails,
	}
	authzDetails.EXPECT().PrepareAuthorizationDetails(mock.Anything, json.RawMessage(testAuthorizationDetails)).
		Return(nil, authzdetailexec.ErrorUnknownAuthorizationDetailType.WithParams(
			map[string]string{"index": "0", "type": "payment_initiation"}))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &model.ErrorResponse{
		Error:            constants.ErrorInvalidAuthorizationDetails,
		ErrorDescription: "authorization_details entry 0 names the unknown type payment_initiation",
	}, errResp)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *ClientCredentialsGrantHandlerTestSuite) TestHandleGrant_AuthorizationDetails_ProcessingError() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	suite.handler.authzDetails = authzDetails
	tokenRequest := &model.TokenRequest{
		GrantType:            "client_credentials",
		ClientID:             testClientID,
		AuthorizationDetails: testAuthorizationDetails,
	}
	suite.withDetailProvider(authzDetails).Return(nil, &authzdetailcommon.ErrorProcessorUnavailable)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &model.ErrorResponse{
		Error:            constants.ErrorServerError,
		ErrorDescription: "Failed to process authorization details",
	}, errResp)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}
