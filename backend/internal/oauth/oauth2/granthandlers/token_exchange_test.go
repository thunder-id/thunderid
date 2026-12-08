// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/actorprovider"
	"github.com/thunder-id/thunderid/internal/attributecache"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/authz"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/config"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/attributecachemock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	oauthauthzmock "github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

const (
	testTokenExchangeJWT = "test-token-exchange-jwt" //nolint:gosec
	testScopeReadWrite   = "read write"
	testCustomIssuer     = "https://custom.issuer.com"
	// testExternalSubjectIssuer issues subject tokens as a trusted external identity provider.
	testExternalSubjectIssuer = "https://external-idp.example.com"
	testUserEmail             = "user@example.com"
	testClientID              = "client123"
	testUserID                = "user123"
	testScopeRead             = "read"
	testScopeWrite            = "write"
	// testTokenExchangeDefaultRSID / testTokenExchangeDefaultRSAudience model the
	// deployment-configured default resource server used when a request carries no explicit
	// resource parameter.
	testTokenExchangeDefaultRSID       = "rs-1"
	testTokenExchangeDefaultRSAudience = "https://default-rs.example.com" // #nosec G101 -- resource identifier URL.
)

type TokenExchangeGrantHandlerTestSuite struct {
	suite.Suite
	mockJWTService      *jwtmock.JWTServiceInterfaceMock
	mockTokenBuilder    *tokenservicemock.TokenBuilderInterfaceMock
	mockTokenValidator  *tokenservicemock.TokenValidatorInterfaceMock
	mockResourceService *resourcemock.ResourceServiceInterfaceMock
	handler             *tokenExchangeGrantHandler
	oauthApp            *providers.OAuthClient
}

func TestTokenExchangeGrantHandlerSuite(t *testing.T) {
	suite.Run(t, new(TokenExchangeGrantHandlerTestSuite))
}

func (suite *TokenExchangeGrantHandlerTestSuite) SetupTest() {
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://auth.example.com",
			ValidityPeriod: 3600,
			Audience:       "application", // Default audience for tests
		},
	}
	err := config.InitializeServerRuntime("", testConfig)
	assert.NoError(suite.T(), err)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
	suite.mockTokenValidator = tokenservicemock.NewTokenValidatorInterfaceMock(suite.T())
	suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())
	// Explicit resource parameter resolves to an RS whose identifier equals the resource URI; an
	// empty identifier resolves to the configured default resource server, as the default-aware
	// provider does.
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, mock.Anything).
		Return(func(_ context.Context, identifier string) *providers.ResourceServer {
			if identifier == "" {
				return &providers.ResourceServer{
					ID:         testTokenExchangeDefaultRSID,
					Identifier: testTokenExchangeDefaultRSAudience,
				}
			}
			return &providers.ResourceServer{ID: identifier, Identifier: identifier}
		}, func(_ context.Context, _ string) *tidcommon.ServiceError {
			return nil
		}).Maybe()
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string{}, nil).Maybe()
	suite.handler = &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: suite.mockResourceService,
		cfg:             oauthconfig.Config{JWT: engineconfig.JWTConfig{Issuer: testCustomIssuer}},
	}

	suite.oauthApp = &providers.OAuthClient{
		ID:            "app123",
		ClientID:      testClientID,
		RedirectURIs:  []string{"https://example.com/callback"},
		GrantTypes:    []providers.GrantType{providers.GrantTypeTokenExchange},
		ResponseTypes: []providers.ResponseType{providers.ResponseTypeCode},
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"profile": {"name", "given_name", "family_name", "picture"},
			"email":   {"email", "email_verified"},
		},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					ValidityPeriod: 7200,
					Attributes:     []string{"email", "name", "given_name", "family_name", "organization"},
				},
			},
		},
	}
}

// getDefaultAudience is a helper function to get the configured default audience from runtime.
func (suite *TokenExchangeGrantHandlerTestSuite) getDefaultAudience() string {
	runtime := config.GetServerRuntime()
	if runtime == nil {
		suite.T().Skip("Server runtime not initialized")
		return ""
	}
	defaultAudience := runtime.Config.JWT.Audience
	if defaultAudience == "" {
		suite.T().Skip("Default audience not configured in runtime")
		return ""
	}
	return defaultAudience
}

// Helper function to create a test JWT token
func (suite *TokenExchangeGrantHandlerTestSuite) createTestJWT(claims map[string]interface{}) string {
	return suite.createTestJWTWithTyp("at+jwt", claims)
}

func (suite *TokenExchangeGrantHandlerTestSuite) createTestJWTWithTyp(
	typ string, claims map[string]interface{}) string {
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": typ,
	}

	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	return fmt.Sprintf("%s.%s.signature", headerB64, claimsB64)
}

// Helper function to create a basic token request for testing
func (suite *TokenExchangeGrantHandlerTestSuite) createBasicTokenRequest(subjectToken string) *model.TokenRequest {
	return &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
}

// Helper function to setup token validator and token builder mocks for successful token generation with audience check
func (suite *TokenExchangeGrantHandlerTestSuite) setupSuccessfulJWTMock(
	subjectToken string,
	expectedAudience string,
	now int64,
) {
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read", "write"},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// Token is bound to exactly one resource server; audience is a single value.
			return ctx.Subject == testUserID &&
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == expectedAudience
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)
}

// Helper function to setup token validator and token builder mocks for successful token generation with scope check
func (suite *TokenExchangeGrantHandlerTestSuite) setupSuccessfulJWTMockWithScope(
	subjectToken string,
	expectedAudience string,
	expectedScope string,
	now int64,
) {
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         tokenservice.ParseScopes(expectedScope),
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID && (len(ctx.Audiences) > 0 && ctx.Audiences[0] == expectedAudience) &&
				tokenservice.JoinScopes(ctx.Scopes) == expectedScope
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    tokenservice.ParseScopes(expectedScope),
		ClientID:  testClientID,
	}, nil)
}

// TestNewTokenExchangeGrantHandler tests the constructor
func (suite *TokenExchangeGrantHandlerTestSuite) TestNewTokenExchangeGrantHandler() {
	handler := newTokenExchangeGrantHandler(suite.mockTokenBuilder, suite.mockTokenValidator,
		suite.mockResourceService, nil, nil, nil, nil, nil, nil, oauthconfig.Config{})
	assert.NotNil(suite.T(), handler)
	assert.Implements(suite.T(), (*GrantHandlerInterface)(nil), handler)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_Success() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		ClientSecret:     "secret123",
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.Nil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_MetadataDocumentClient() {
	cimdApp := *suite.oauthApp
	cimdApp.ClientIDMetadataDocument = true

	ordinary := suite.createBasicTokenRequest("subject-token")
	result := suite.handler.ValidateGrant(context.Background(), ordinary, &cimdApp)
	suite.Require().NotNil(result)
	assert.Equal(suite.T(), constants.ErrorUnauthorizedClient, result.Error)

	idJag := suite.createBasicTokenRequest("subject-token")
	idJag.SubjectTokenType = string(constants.TokenTypeIdentifierIDToken)
	idJag.RequestedTokenType = string(constants.TokenTypeIdentifierIDJAG)
	assert.Nil(suite.T(), suite.handler.ValidateGrant(context.Background(), idJag, &cimdApp))
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_WrongGrantType() {
	tokenRequest := &model.TokenRequest{
		GrantType:        "authorization_code",
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorUnsupportedGrantType, result.Error)
	assert.Equal(suite.T(), "Unsupported grant type", result.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_MissingSubjectToken() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Equal(suite.T(), "Missing required parameter: subject_token", result.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_MissingSubjectTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: "",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Equal(suite.T(), "Missing required parameter: subject_token_type", result.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_UnsupportedSubjectTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: "urn:ietf:params:oauth:token-type:saml2",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Contains(suite.T(), result.ErrorDescription, "Unsupported subject_token_type")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_MissingActorTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       "actor-token",
		ActorTokenType:   "",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Equal(suite.T(), "actor_token_type is required when actor_token is provided", result.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_UnsupportedActorTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       "actor-token",
		ActorTokenType:   "urn:ietf:params:oauth:token-type:saml1",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Contains(suite.T(), result.ErrorDescription, "Unsupported actor_token_type")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_ActorTokenTypeWithoutActorToken() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       "",
		ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Equal(suite.T(), "actor_token_type must not be provided without actor_token", result.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_InvalidResourceURI() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Resources:        []string{"not-a-valid-uri"},
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, result.Error)
	assert.Contains(suite.T(), result.ErrorDescription, "Invalid resource parameter")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_ResourceURIWithFragment() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Resources:        []string{"https://api.example.com/resource#fragment"},
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, result.Error)
	assert.Contains(suite.T(), result.ErrorDescription, "must not contain a fragment component")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_ValidResourceURI() {
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Resources:        []string{"https://api.example.com/resource"},
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.Nil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_UnsupportedRequestedTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: "urn:ietf:params:oauth:token-type:saml2",
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Contains(suite.T(), result.ErrorDescription, "Unsupported requested_token_type")
}

// ============================================================================
// HandleGrant Tests - Success Cases
// ============================================================================

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_Basic() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"aud":   "app123",
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write",
		"email": "user@example.com",
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read", "write"},
			UserAttributes: map[string]interface{}{"email": testUserEmail},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID &&
				// No resource parameter → token is bound to the configured default resource server.
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == testTokenExchangeDefaultRSAudience &&
				ctx.ClientID == testClientID &&
				ctx.SubjectAttributes["email"] == testUserEmail &&
				tokenservice.JoinScopes(ctx.Scopes) == testScopeReadWrite
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
		UserAttributes: map[string]interface{}{
			"email": "user@example.com",
		},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), testTokenExchangeJWT, result.AccessToken.Token)
	assert.Equal(suite.T(), constants.TokenTypeBearer, result.AccessToken.TokenType)
	assert.Equal(suite.T(), int64(7200), result.AccessToken.ExpiresIn)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AssertionCapsTokenAtSessionDeadline() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123", "iss": testCustomIssuer, "aud": "app123",
		"exp": float64(now + 3600), "nbf": float64(now - 60), "scope": "read write",
	})
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
	deadline := time.Now().Add(30 * time.Minute).UTC()
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).Return(deadline, true, nil).Once()
	suite.handler.ssoSession = sessions
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read", "write"}, SessionID: testSessionID,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SessionDeadline.Equal(deadline)
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, TokenType: constants.TokenTypeBearer,
		ExpiresIn: 1800}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal(testTokenExchangeJWT, result.AccessToken.Token)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AssertionWithEndedSessionIsRefused() {
	cases := []struct {
		name     string
		live     bool
		readErr  error
		buildErr error
		expError string
	}{
		{name: "ended before the exchange", expError: constants.ErrorInvalidRequest},
		{name: "ended while the token is built", live: true, buildErr: tokenservice.ErrSessionEnded,
			expError: constants.ErrorInvalidRequest},
		{name: "session read fails", readErr: errors.New("db down"), expError: constants.ErrorServerError},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			now := time.Now().Unix()
			subjectToken := suite.createTestJWT(map[string]interface{}{
				"sub": "user123", "iss": testCustomIssuer, "aud": "app123",
				"exp": float64(now + 3600), "nbf": float64(now - 60), "scope": "read write",
			})
			tokenRequest := &model.TokenRequest{
				GrantType:        string(providers.GrantTypeTokenExchange),
				ClientID:         testClientID,
				SubjectToken:     subjectToken,
				SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
			}
			sessions := sessionmock.NewServiceMock(suite.T())
			sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).
				Return(time.Now().Add(time.Minute).UTC(), tc.live, tc.readErr).Once()
			suite.handler.ssoSession = sessions
			suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
				Return(&tokenservice.SubjectTokenClaims{
					Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read", "write"},
					SessionID: testSessionID,
				}, nil)
			if tc.buildErr != nil {
				suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
					Return((*model.TokenDTO)(nil), tc.buildErr)
			}

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			suite.Nil(result)
			suite.Require().NotNil(errResp)
			suite.Equal(tc.expError, errResp.Error)
			if tc.buildErr == nil {
				suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
			}
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_CapsTokenAtSubjectAccessTokenExpiry() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123", "iss": testCustomIssuer, "aud": "app123",
		"exp": float64(now + 600), "nbf": float64(now - 60), "scope": "read write",
	})
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
	expiry := time.Unix(now+600, 0)
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read", "write"}, AccessTokenExpiry: expiry,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectTokenExpiry.Equal(expiry) && ctx.SessionDeadline.IsZero()
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, TokenType: constants.TokenTypeBearer,
		ExpiresIn: 600}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal(testTokenExchangeJWT, result.AccessToken.Token)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectTokenExpiredWhileBuildingIsRefused() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123", "iss": testCustomIssuer, "aud": "app123",
		"exp": float64(now + 1), "nbf": float64(now - 60), "scope": "read write",
	})
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read", "write"},
			AccessTokenExpiry: time.Unix(now+1, 0),
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return((*model.TokenDTO)(nil), tokenservice.ErrTokenExpired)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	suite.Nil(result)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidRequest, errResp.Error)
	suite.Equal("The subject_token has expired", errResp.ErrorDescription)
}

// A revoked subject token is rejected (RFC 7009 deny-list enforcement).
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_RevokedSubjectToken() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   "https://auth.example.com",
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read",
	})
	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, revocation.ErrTokenRevoked)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "subject_token")
}

// A revoked actor token is rejected even when the subject token is valid — enforcement runs on
// both tokens in a delegation exchange.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_RevokedActorToken() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123", "iss": "https://auth.example.com",
		"exp": float64(now + 3600), "nbf": float64(now - 60), "scope": "read",
	})
	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "svc123", "iss": "https://auth.example.com",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.ActorToken = actorToken
	tokenRequest.ActorTokenType = string(constants.TokenTypeIdentifierAccessToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: "https://auth.example.com", Scopes: []string{"read"},
			JTI: "subject-jti-ok",
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(nil, revocation.ErrTokenRevoked)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "actor_token")
}

// When the deny list cannot be consulted for the subject token, the exchange fails closed with
// server_error rather than issuing a token whose revocation status is unknown.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectTokenEnforcementUnavailableFailsClosed() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   "https://auth.example.com",
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read",
	})
	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, revocation.ErrEnforcementUnavailable)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
}

// The actor token path also fails closed with server_error when the deny list is unavailable, even
// though the subject token validates.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorTokenEnforcementUnavailableFailsClosed() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123", "iss": "https://auth.example.com",
		"exp": float64(now + 3600), "nbf": float64(now - 60), "scope": "read",
	})
	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "svc123", "iss": "https://auth.example.com",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.ActorToken = actorToken
	tokenRequest.ActorTokenType = string(constants.TokenTypeIdentifierAccessToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: "https://auth.example.com", Scopes: []string{"read"},
			JTI: "subject-jti-ok",
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(nil, revocation.ErrEnforcementUnavailable)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithScopeDownscoping() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write delete",
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Scope = testScopeReadWrite

	suite.setupSuccessfulJWTMockWithScope(subjectToken, testTokenExchangeDefaultRSAudience, testScopeReadWrite, now)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

// TestHandleGrant_PreservesOIDCScopes_DownscopesPermissions verifies token exchange keeps OIDC
// scopes (governed by the app's OIDC scope configuration) while downscoping non-OIDC permission
// scopes to the target resource server. Regression: a resource server that defines no OIDC scope
// must not cause openid/profile to be dropped from the exchanged token.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_PreservesOIDCScopes_DownscopesPermissions() {
	now := time.Now().Unix()
	resourceURI := "https://rs.example.com"
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "openid profile read write",
	})

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"openid", "profile", "read", "write"},
			UserAttributes: map[string]interface{}{},
		}, nil)

	// The target RS defines only "read" (no OIDC scopes, no "write"). DownscopeToResourceServer must
	// drop "write" and must never be asked to validate openid/profile.
	suite.mockResourceService.ExpectedCalls = nil
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, resourceURI).
		Return(&providers.ResourceServer{ID: resourceURI, Identifier: resourceURI}, (*tidcommon.ServiceError)(nil))
	rsPermissions := map[string]struct{}{"read": {}}
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, resourceURI, mock.Anything).
		Return(func(_ context.Context, _ string, permissions []string) []string {
			invalid := []string{}
			for _, p := range permissions {
				if _, ok := rsPermissions[p]; !ok {
					invalid = append(invalid, p)
				}
			}
			return invalid
		}, func(_ context.Context, _ string, _ []string) *tidcommon.ServiceError { return nil })

	// OIDC scopes (openid, profile) are preserved; only "read" survives resource downscoping.
	const expectedScope = "openid profile read"
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == resourceURI &&
				tokenservice.JoinScopes(ctx.Scopes) == expectedScope
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    tokenservice.ParseScopes(expectedScope),
		ClientID:  testClientID,
	}, nil)

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{resourceURI}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"openid", "profile", "read"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithActorToken() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "service456",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       actorToken,
		ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "service456",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID &&
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == testClientID &&
				ctx.ActorClaims != nil &&
				ctx.ActorClaims.Sub == "service456" &&
				ctx.ActorClaims.Iss == testCustomIssuer
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithActorChaining() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"act": map[string]interface{}{
			"sub": "service789",
			"iss": "https://existing-actor.com",
		},
	})

	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "service456",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       actorToken,
		ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "user123",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct: map[string]interface{}{
				"sub": "service789",
				"iss": "https://existing-actor.com",
			},
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "service456",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			if ctx.ActorClaims == nil {
				return false
			}
			// The new actor heads the chain, with the subject token's actor beneath it
			return ctx.ActorClaims.Sub == "service456" && ctx.ActorClaims.Iss == testCustomIssuer &&
				ctx.ActorClaims.NestedAct["sub"] == "service789" &&
				ctx.ActorClaims.NestedAct["iss"] == "https://existing-actor.com"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// With no actor_token, the act claim follows the authenticated client: an agent exchanging a
// user's token always gets an OBO actor claim naming itself, while an application gets one only
// when it opts in through includeActClaim. The implicit actor heads the subject token's chain, and a
// client that records no actor does not carry that chain forward.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ImplicitActorClaim_WithoutActorToken() {
	const actAppID = "act-entity-id"
	priorActor := map[string]interface{}{"sub": "earlier-agent"}
	testCases := []struct {
		name            string
		entityCategory  providers.EntityCategory
		includeActClaim bool
		subjectAct      map[string]interface{}
		expectActor     bool
		expectedNested  map[string]interface{}
	}{
		{name: "AgentClientAlwaysAppendsActor", entityCategory: providers.EntityCategoryAgent,
			includeActClaim: false, expectActor: true},
		{name: "AppClientWithoutFlagOmitsActor", entityCategory: providers.EntityCategoryApp,
			includeActClaim: false, expectActor: false},
		{name: "AppClientWithFlagAppendsActor", entityCategory: providers.EntityCategoryApp,
			includeActClaim: true, expectActor: true},
		{name: "AgentNestsPriorActor", entityCategory: providers.EntityCategoryAgent,
			subjectAct: priorActor, expectActor: true, expectedNested: priorActor},
		{name: "AppClientWithFlagNestsPriorActor", entityCategory: providers.EntityCategoryApp,
			includeActClaim: true, subjectAct: priorActor, expectActor: true, expectedNested: priorActor},
		{name: "AgentReExchangingOwnTokenIsNotRepeated", entityCategory: providers.EntityCategoryAgent,
			subjectAct: map[string]interface{}{"sub": actAppID}, expectActor: true},
		{name: "AppClientWithoutFlagDropsChain", entityCategory: providers.EntityCategoryApp,
			subjectAct: priorActor, expectActor: false},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			suite.oauthApp.ID = actAppID
			suite.oauthApp.EntityCategory = tc.entityCategory
			suite.oauthApp.IncludeActClaim = tc.includeActClaim

			now := time.Now().Unix()
			subjectToken := suite.createTestJWT(map[string]interface{}{
				"sub": testUserID,
				"iss": testCustomIssuer,
				"exp": float64(now + 3600),
			})
			tokenRequest := suite.createBasicTokenRequest(subjectToken)

			suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
				Return(&tokenservice.SubjectTokenClaims{
					Sub:            testUserID,
					Iss:            testCustomIssuer,
					UserAttributes: map[string]interface{}{},
					NestedAct:      tc.subjectAct,
				}, nil)

			var capturedActor *tokenservice.SubjectTokenClaims
			suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					capturedActor = ctx.ActorClaims
					return ctx.Subject == testUserID
				})).Return(&model.TokenDTO{
				Token:     testTokenExchangeJWT,
				TokenType: constants.TokenTypeBearer,
				IssuedAt:  now,
				ExpiresIn: 7200,
				ClientID:  testClientID,
			}, nil)

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			assert.Nil(suite.T(), errResp)
			assert.NotNil(suite.T(), result)
			if tc.expectActor {
				suite.Require().NotNil(capturedActor)
				assert.Equal(suite.T(), actAppID, capturedActor.Sub)
				assert.Empty(suite.T(), capturedActor.Iss)
				assert.Equal(suite.T(), tc.expectedNested, capturedActor.NestedAct)
			} else {
				assert.Nil(suite.T(), capturedActor)
			}
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestExtendDelegationChain() {
	const (
		serverIssuer = testCustomIssuer
		otherIssuer  = "https://other-issuer.example.com"
	)
	priorChain := map[string]interface{}{"sub": "earlier-actor"}
	actorChain := map[string]interface{}{"sub": "actor-of-actor"}
	testCases := []struct {
		name       string
		actor      *tokenservice.SubjectTokenClaims
		subjectIss string
		subjectAct map[string]interface{}
		expected   map[string]interface{}
	}{
		{name: "NoSubjectChainKeepsActorChain",
			actor:    &tokenservice.SubjectTokenClaims{Sub: "actor", NestedAct: actorChain},
			expected: actorChain},
		{name: "SubjectChainNestedUnderActor",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor", Iss: serverIssuer},
			subjectAct: priorChain,
			expected:   priorChain},
		{name: "SubjectChainReplacesActorChain",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor", NestedAct: actorChain},
			subjectAct: priorChain,
			expected:   priorChain},
		{name: "ExternalSubjectChainIsNotCarried",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor", NestedAct: actorChain},
			subjectIss: otherIssuer,
			subjectAct: priorChain,
			expected:   actorChain},
		{name: "SameActorKeepsOnlyPriorActors",
			actor: &tokenservice.SubjectTokenClaims{Sub: "actor", Iss: serverIssuer},
			subjectAct: map[string]interface{}{
				"sub": "actor", "iss": serverIssuer, "act": priorChain},
			expected: priorChain},
		{name: "SameActorDropsActorChain",
			actor: &tokenservice.SubjectTokenClaims{Sub: "actor", Iss: serverIssuer,
				NestedAct: actorChain},
			subjectAct: map[string]interface{}{"sub": "actor"},
			expected:   nil},
		{name: "ActorTokenMatchesImplicitHead",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor", Iss: serverIssuer},
			subjectAct: map[string]interface{}{"sub": "actor"},
			expected:   nil},
		{name: "ImplicitActorMatchesHeadFromThisServer",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor"},
			subjectAct: map[string]interface{}{"sub": "actor", "iss": serverIssuer},
			expected:   nil},
		{name: "ImplicitActorDoesNotMatchHeadFromAnotherIssuer",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor"},
			subjectAct: map[string]interface{}{"sub": "actor", "iss": otherIssuer},
			expected:   map[string]interface{}{"sub": "actor", "iss": otherIssuer}},
		{name: "ActorFromAnotherIssuerDoesNotMatchImplicitHead",
			actor:      &tokenservice.SubjectTokenClaims{Sub: "actor", Iss: otherIssuer},
			subjectAct: map[string]interface{}{"sub": "actor"},
			expected:   map[string]interface{}{"sub": "actor"}},
		// The act claim names an external identity provider's subject by that provider, so the same
		// actor presented again is recognized at the head of the chain.
		{name: "ExternalSubjectActorMatchesHeadNamingItsIdP",
			actor: &tokenservice.SubjectTokenClaims{Sub: "actor", Iss: serverIssuer, SourceIDP: otherIssuer},
			subjectAct: map[string]interface{}{
				"sub": "actor", "iss": otherIssuer, "act": priorChain},
			expected: priorChain},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			subjectIss := serverIssuer
			if tc.subjectIss != "" {
				subjectIss = tc.subjectIss
			}
			subject := &tokenservice.SubjectTokenClaims{Sub: testUserID, Iss: subjectIss, NestedAct: tc.subjectAct}

			extendDelegationChain(tc.actor, subject, serverIssuer)
			assert.Equal(suite.T(), tc.expected, tc.actor.NestedAct)
		})
	}

	suite.NotPanics(func() {
		extendDelegationChain(nil, &tokenservice.SubjectTokenClaims{Iss: serverIssuer, NestedAct: priorChain},
			serverIssuer)
	})
}

// An explicit actor_token identifies the acting party, so it takes precedence over the implicit
// client actor an agent would otherwise contribute.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorTokenTakesPrecedenceOverImplicitActor() {
	suite.oauthApp.ID = "act-entity-id"
	suite.oauthApp.EntityCategory = providers.EntityCategoryAgent

	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
	})
	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "service456",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.ActorToken = actorToken
	tokenRequest.ActorTokenType = string(constants.TokenTypeIdentifierAccessToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "service456",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)

	var capturedActor *tokenservice.SubjectTokenClaims
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedActor = ctx.ActorClaims
			return ctx.Subject == testUserID
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	suite.Require().NotNil(capturedActor)
	assert.Equal(suite.T(), "service456", capturedActor.Sub)
	assert.Equal(suite.T(), testCustomIssuer, capturedActor.Iss)
}

// The RFC 8693 audience parameter is ignored: with no resource parameter, the token is bound to
// the configured default resource server, not the requested audience.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AudienceParameterIgnored() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Audiences = []string{"https://api.example.com"}

	suite.setupSuccessfulJWTMock(subjectToken, testTokenExchangeDefaultRSAudience, now)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithResourceParameter() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{"https://resource.example.com"}

	suite.setupSuccessfulJWTMock(subjectToken, "https://resource.example.com", now)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithMultipleSpacesInScope() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write",
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Scope = "  read    write  "

	suite.setupSuccessfulJWTMockWithScope(subjectToken, testTokenExchangeDefaultRSAudience, testScopeReadWrite, now)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_PreservesUserAttributes() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"email": "user@example.com",
		"name":  "Test User",
		"roles": []string{"admin", "user"},
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{},
			UserAttributes: map[string]interface{}{
				"email": testUserEmail,
				"name":  "Test User",
				"roles": []string{"admin", "user"},
			},
			NestedAct: nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID &&
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == testClientID &&
				ctx.SubjectAttributes["email"] == "user@example.com" &&
				ctx.SubjectAttributes["name"] == "Test User"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
		UserAttributes: map[string]interface{}{
			"email": "user@example.com",
			"name":  "Test User",
		},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), testUserEmail, result.AccessToken.UserAttributes["email"])
	assert.Equal(suite.T(), "Test User", result.AccessToken.UserAttributes["name"])
}

// ============================================================================
// HandleGrant Tests - Error Cases
// ============================================================================

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidSubjectToken_SignatureError() {
	now := time.Now().Unix()
	// Create a token that decodes successfully and has valid issuer, but invalid signature
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	// Token will pass issuer validation but fail signature verification
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, errors.New("invalid subject token signature: invalid signature"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
}

// A caller cannot tell an expired token from an untrusted issuer or an audience mismatch when every
// rejection collapses into one description, so each attributable reason gets its own.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectTokenRejectionReasonIsReported() {
	testCases := []struct {
		name                string
		validationErr       error
		expectedDescription string
	}{
		{
			name:                "Expired",
			validationErr:       tokenservice.ErrTokenExpired,
			expectedDescription: "The subject_token has expired",
		},
		{
			name:                "UntrustedIssuer",
			validationErr:       fmt.Errorf("%w: unknown issuer", tokenservice.ErrIssuerNotTrusted),
			expectedDescription: "The subject_token issuer is not registered as a trusted token exchange issuer",
		},
		{
			name:          "AudienceNotAccepted",
			validationErr: fmt.Errorf("%w: audience mismatch", tokenservice.ErrAudienceNotAccepted),
			expectedDescription: "The subject_token audience does not contain this server's issuer or the " +
				"trusted token audience configured for its issuer",
		},
		{
			name:                "UnattributedFailureKeepsGenericDescription",
			validationErr:       errors.New("something else went wrong"),
			expectedDescription: "Invalid subject_token",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()

			subjectToken := suite.createTestJWT(map[string]interface{}{
				"sub": "user123",
				"iss": testCustomIssuer,
				"exp": float64(time.Now().Unix() + 3600),
			})
			tokenRequest := &model.TokenRequest{
				GrantType:        string(providers.GrantTypeTokenExchange),
				ClientID:         testClientID,
				SubjectToken:     subjectToken,
				SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
			}
			suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
				Return(nil, tc.validationErr)

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			assert.Nil(suite.T(), result)
			assert.NotNil(suite.T(), errResp)
			assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
			assert.Equal(suite.T(), tc.expectedDescription, errResp.ErrorDescription)
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidSubjectToken_MissingSubClaim() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, errors.New("missing or invalid 'sub' claim"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidSubjectToken_DecodeError() {
	// The header must be well-formed so the token reaches the validator: a token declared as an
	// access token is type-checked first, and an undecodable header is rejected there instead.
	subjectToken := suite.createTestJWTWithTyp("at+jwt", map[string]interface{}{"sub": "user123"})
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	// Mock token validator to return decode error
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, errors.New("invalid token format"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidSubjectToken_Expired() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now - 3600),
		"nbf": float64(now - 7200),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, errors.New("token has expired"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidSubjectToken_NotYetValid() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now + 1800),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, errors.New("token not yet valid"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidActorToken() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	// Create a valid JWT format actor token that passes issuer validation but fails signature verification
	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "service456",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       actorToken,
		ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(nil, errors.New("invalid subject token signature: invalid signature"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid actor_token", errResp.ErrorDescription)
}

// The actor_token rejection reason is reported the same way as the subject_token above.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorTokenRejectionReasonIsReported() {
	testCases := []struct {
		name                string
		validationErr       error
		expectedDescription string
	}{
		{
			name:                "Expired",
			validationErr:       tokenservice.ErrTokenExpired,
			expectedDescription: "The actor_token has expired",
		},
		{
			name:                "UntrustedIssuer",
			validationErr:       fmt.Errorf("%w: unknown issuer", tokenservice.ErrIssuerNotTrusted),
			expectedDescription: "The actor_token issuer is not registered as a trusted token exchange issuer",
		},
		{
			name:          "AudienceNotAccepted",
			validationErr: fmt.Errorf("%w: audience mismatch", tokenservice.ErrAudienceNotAccepted),
			expectedDescription: "The actor_token audience does not contain this server's issuer or the " +
				"trusted token audience configured for its issuer",
		},
		{
			name:                "UnattributedFailureKeepsGenericDescription",
			validationErr:       errors.New("something else went wrong"),
			expectedDescription: "Invalid actor_token",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.SetupTest()

			now := time.Now().Unix()
			subjectToken := suite.createTestJWT(map[string]interface{}{
				"sub": "user123",
				"iss": testCustomIssuer,
				"exp": float64(now + 3600),
			})
			actorToken := suite.createTestJWT(map[string]interface{}{
				"sub": "service456",
				"iss": testCustomIssuer,
				"exp": float64(now + 3600),
			})
			tokenRequest := &model.TokenRequest{
				GrantType:        string(providers.GrantTypeTokenExchange),
				ClientID:         testClientID,
				SubjectToken:     subjectToken,
				SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
				ActorToken:       actorToken,
				ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
			}
			suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
				Return(&tokenservice.SubjectTokenClaims{
					Sub:            testUserID,
					Iss:            testCustomIssuer,
					UserAttributes: map[string]interface{}{},
				}, nil)
			suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
				Return(nil, tc.validationErr)

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			assert.Nil(suite.T(), result)
			assert.NotNil(suite.T(), errResp)
			assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
			assert.Equal(suite.T(), tc.expectedDescription, errResp.ErrorDescription)
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InvalidScope() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write",
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Scope:            "read write delete", // "delete" is not in subject token
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read", "write"},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	// Expect token generation with only valid scopes ("read write", filtering out "delete")
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// Verify only valid scopes are included (filtering out "delete")
			return tokenservice.JoinScopes(ctx.Scopes) == testScopeReadWrite
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	// Should succeed with only valid scopes filtered in
	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

// An id_token (typ "JWT") presented as subject_token_type=access_token is rejected per RFC 9068: an
// access token must carry the at+jwt typ header. This is the reported confusion vector where an
// id_token is exchanged under the access_token type.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDTokenAsAccessTokenRejected() {
	now := time.Now().Unix()
	// createTestJWTWithTyp stamps "JWT" (an id token), but the request declares access_token.
	subjectToken := suite.createTestJWTWithTyp("JWT", map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read",
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read"},
		}, nil).Maybe()

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "at+jwt")
}

// A token with no typ header presented as subject_token_type=access_token is rejected. This is the
// exact reported scenario: an external id_token (no typ) exchanged under the access_token type.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_NoTypAsAccessTokenRejected() {
	now := time.Now().Unix()
	// A JWT with only alg/kid in the header, no typ (as issued by some external IdPs for id tokens).
	claims := map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read",
	}
	headerJSON, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "kid": "abc"})
	claimsJSON, _ := json.Marshal(claims)
	subjectToken := fmt.Sprintf("%s.%s.signature",
		base64.RawURLEncoding.EncodeToString(headerJSON),
		base64.RawURLEncoding.EncodeToString(claimsJSON))

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read"},
		}, nil).Maybe()

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "at+jwt")
}

// A subject token whose typ header is not access-token-constrained is accepted for exchange:
// subject_token_type=jwt is never typ-constrained (a plain "JWT" external token is fine), and an
// access token presented with the RFC 9068 media-type form "application/at+jwt" is also accepted.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AcceptedSubjectTokenTypes() {
	cases := []struct {
		name             string
		typ              string
		subjectTokenType constants.TokenTypeIdentifier
	}{
		{"plain JWT under jwt type", "JWT", constants.TokenTypeIdentifierJWT},
		{"media-type access token", "application/at+jwt", constants.TokenTypeIdentifierAccessToken},
		{"uppercase access token typ", "AT+JWT", constants.TokenTypeIdentifierAccessToken},
		{"uppercase media-type access token", "application/AT+JWT", constants.TokenTypeIdentifierAccessToken},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			now := time.Now().Unix()
			subjectToken := suite.createTestJWTWithTyp(tc.typ, map[string]interface{}{
				"sub":   "user123",
				"iss":   testCustomIssuer,
				"exp":   float64(now + 3600),
				"nbf":   float64(now - 60),
				"scope": "read",
			})

			tokenRequest := &model.TokenRequest{
				GrantType:        string(providers.GrantTypeTokenExchange),
				ClientID:         testClientID,
				SubjectToken:     subjectToken,
				SubjectTokenType: string(tc.subjectTokenType),
			}

			suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
				Return(&tokenservice.SubjectTokenClaims{
					Sub:    testUserID,
					Iss:    testCustomIssuer,
					Scopes: []string{"read"},
				}, nil)
			suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
				Return(&model.TokenDTO{
					Token:     testTokenExchangeJWT,
					TokenType: constants.TokenTypeBearer,
					IssuedAt:  now,
					ExpiresIn: 7200,
					Scopes:    []string{"read"},
					ClientID:  testClientID,
				}, nil)

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			assert.Nil(suite.T(), errResp)
			assert.NotNil(suite.T(), result)
		})
	}
}

// The RFC 9068 access-token typ enforcement applies to the actor_token as well: an id_token (typ
// "JWT") presented as actor_token_type=access_token is rejected.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorTokenIDTokenAsAccessTokenRejected() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123", "iss": testCustomIssuer,
		"exp": float64(now + 3600), "nbf": float64(now - 60), "scope": "read",
	})
	// Actor token is an id token (typ "JWT") but declared as an access token.
	actorToken := suite.createTestJWTWithTyp("JWT", map[string]interface{}{
		"sub": "svc123", "iss": testCustomIssuer,
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.ActorToken = actorToken
	tokenRequest.ActorTokenType = string(constants.TokenTypeIdentifierAccessToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testCustomIssuer, Scopes: []string{"read"},
		}, nil).Maybe()
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: "svc123", Iss: testCustomIssuer,
		}, nil).Maybe()

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "actor_token")
	assert.Contains(suite.T(), errResp.ErrorDescription, "at+jwt")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ScopeEscalationPrevention() {
	now := time.Now().Unix()
	// Subject token has NO scopes
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	// Request tries to add scopes
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Scope:            "read write",
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{}, // No scopes in subject token
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidScope, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "Cannot request scopes when the subject token has no scopes")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_JWTGenerationError() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to sign token"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	assert.Equal(suite.T(), "Failed to generate token", errResp.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_UsesDefaultConfig() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": "https://auth.example.com", // Use default config issuer since oauthApp has no Token config
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	// Use app without custom token config
	oauthAppNoConfig := &providers.OAuthClient{
		ClientID:   testClientID,
		GrantTypes: []providers.GrantType{providers.GrantTypeTokenExchange},
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, oauthAppNoConfig).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{
			Token:     testTokenExchangeJWT,
			TokenType: constants.TokenTypeBearer,
			IssuedAt:  now,
			ExpiresIn: 3600,
			Scopes:    []string{},
			ClientID:  testClientID,
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, oauthAppNoConfig)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithJWTTokenType() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierJWT),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{
			Token:     testTokenExchangeJWT,
			TokenType: constants.TokenTypeBearer,
			IssuedAt:  now,
			ExpiresIn: 7200,
			Scopes:    []string{},
			ClientID:  testClientID,
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.NotEmpty(suite.T(), result.AccessToken.Token)
	// IssuedTokenType is determined at the token handler level, not the grant handler level
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_UnsupportedIDTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDToken),
	}

	errResp := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "Unsupported requested_token_type")
	assert.Contains(suite.T(), errResp.ErrorDescription, "Only access tokens, JWT tokens, and ID-JAGs are supported")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_UnsupportedRefreshTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierRefreshToken),
	}

	// Test ValidateGrant first (which is called before HandleGrant in production)
	errResp := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "Unsupported requested_token_type")
	assert.Contains(suite.T(), errResp.ErrorDescription, "Only access tokens, JWT tokens, and ID-JAGs are supported")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestRFC8693_CompleteTokenExchangeFlow() {
	// RFC 8693 Section 2.2: Verify all required response parameters
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"aud":   "original-audience",
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write",
		"email": "user@example.com",
		"name":  "John Doe",
	})

	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Audiences:          []string{"https://target-service.com"},
		Scope:              "read",
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{"read", "write"},
			UserAttributes: map[string]interface{}{
				"email": testUserEmail,
				"name":  "John Doe",
			},
			NestedAct: nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// The audience parameter is ignored; with no resource parameter the token is bound to
			// the configured default resource server.
			return ctx.Subject == testUserID &&
				len(ctx.Audiences) == 1 &&
				ctx.Audiences[0] == testTokenExchangeDefaultRSAudience &&
				ctx.ClientID == testClientID &&
				tokenservice.JoinScopes(ctx.Scopes) == testScopeRead &&
				ctx.SubjectAttributes["email"] == "user@example.com" &&
				ctx.SubjectAttributes["name"] == "John Doe"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
		UserAttributes: map[string]interface{}{
			"email": "user@example.com",
			"name":  "John Doe",
		},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	// RFC 8693 Section 2.2: Verify required response parameters
	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.NotEmpty(suite.T(), result.AccessToken.Token)                             // access_token - REQUIRED
	assert.Equal(suite.T(), constants.TokenTypeBearer, result.AccessToken.TokenType) // token_type - REQUIRED
	assert.NotZero(suite.T(), result.AccessToken.ExpiresIn)                          // expires_in - RECOMMENDED
	assert.Equal(suite.T(), []string{"read"}, result.AccessToken.Scopes)
	// issued_token_type - REQUIRED
	// IssuedTokenType is determined at the token handler level, not the grant handler level
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AudienceIgnoredWhenResourcePresent() {
	// The audience parameter is ignored even when combined with a resource parameter: the token is
	// bound to the single resolved resource server only.
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"aud": "token-audience",
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Audiences:        []string{"request-audience"},
		Resources:        []string{"https://resource.example.com"},
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// audience parameter dropped; aud is the resolved resource server only.
			return ctx.Subject == testUserID &&
				len(ctx.Audiences) == 1 &&
				ctx.Audiences[0] == "https://resource.example.com"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestRFC8693_ActorDelegationChain() {
	// RFC 8693 Section 4.1: Test nested actor delegation chains
	now := time.Now().Unix()

	// Subject token with existing actor
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"act": map[string]interface{}{
			"sub": "previous-actor",
			"iss": "https://previous-issuer.com",
		},
	})

	// Actor token with its own actor chain
	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "current-actor",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"act": map[string]interface{}{
			"sub": "actor-of-actor",
			"iss": "https://nested-issuer.com",
		},
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       actorToken,
		ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "user123",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct: map[string]interface{}{
				"sub": "previous-actor",
				"iss": "https://previous-issuer.com",
			},
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "current-actor",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct: map[string]interface{}{
				"sub": "actor-of-actor",
				"iss": "https://nested-issuer.com",
			},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// Verify nested delegation chain per RFC 8693
			if ctx.ActorClaims == nil {
				return false
			}
			// Current actor
			if ctx.ActorClaims.Sub != "current-actor" || ctx.ActorClaims.Iss != testCustomIssuer {
				return false
			}
			// The subject token's chain wins over the actor token's own act claim
			return ctx.ActorClaims.NestedAct["sub"] == "previous-actor" &&
				ctx.ActorClaims.NestedAct["iss"] == "https://previous-issuer.com"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_Success_WithActorTokenHasActButSubjectHasNoAct() {
	// Test case: Actor token has its own act claim, but subject token has no act claim
	now := time.Now().Unix()

	// Subject token WITHOUT act claim
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	// Actor token WITH its own act claim
	actorToken := suite.createTestJWT(map[string]interface{}{
		"sub": "current-actor",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"act": map[string]interface{}{
			"sub": "actor-of-actor",
			"iss": "https://nested-issuer.com",
		},
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		ActorToken:       actorToken,
		ActorTokenType:   string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, actorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            "current-actor",
			Iss:            testCustomIssuer,
			UserAttributes: map[string]interface{}{},
			NestedAct: map[string]interface{}{
				"sub": "actor-of-actor",
				"iss": "https://nested-issuer.com",
			},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// Verify actor claim structure
			if ctx.ActorClaims == nil {
				return false
			}
			// Current actor should be present
			if ctx.ActorClaims.Sub != "current-actor" || ctx.ActorClaims.Iss != testCustomIssuer {
				return false
			}
			// Actor's act claim should be preserved directly
			if len(ctx.ActorClaims.NestedAct) > 0 {
				nestedAct := ctx.ActorClaims.NestedAct
				nestedSub := nestedAct["sub"] == "actor-of-actor"
				nestedIss := nestedAct["iss"] == "https://nested-issuer.com"
				if !nestedSub || !nestedIss {
					return false
				}
				// Subject has no act claim, so it should not be nested
				_, hasFurtherNesting := ctx.ActorClaims.NestedAct["act"]
				return !hasFurtherNesting
			}
			return false
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestRFC8693_ScopeDownscopingEnforcement() {
	// RFC 8693 Section 5: Verify scope downscoping (security consideration)
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   "user123",
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write delete",
	})

	// Test 1: Valid downscoping (subset of scopes)
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Scope:            "read",
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read", "write", "delete"},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == testScopeRead
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestRFC8693_ResourceParameterValidation() {
	// RFC 8693 Section 2.1: Resource must be absolute URI without fragment
	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     "subject-token",
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
		Resources:        []string{"https://api.example.com/v1/resource"},
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.Nil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestRFC8693_NoTokenLinkage() {
	// RFC 8693 Section 2.1: "exchange has no impact on the validity of the subject token"
	// This is a design verification test - token exchange should not invalidate input tokens
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": "user123",
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(&model.TokenDTO{
			Token:     testTokenExchangeJWT,
			TokenType: constants.TokenTypeBearer,
			IssuedAt:  now,
			ExpiresIn: 7200,
			Scopes:    []string{},
			ClientID:  testClientID,
		}, nil)

	result1, errResp1 := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp1)
	assert.NotNil(suite.T(), result1)

	// Use same subject token again - should succeed (no linkage/invalidation)
	result2, errResp2 := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp2)
	assert.NotNil(suite.T(), result2)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestRFC8693_ClaimPreservation() {
	// Verify non-standard claims are preserved through token exchange
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":          "user123",
		"iss":          testCustomIssuer,
		"exp":          float64(now + 3600),
		"nbf":          float64(now - 60),
		"email":        "user@example.com",
		"given_name":   "John",
		"family_name":  "Doe",
		"roles":        []interface{}{"admin", "user"},
		"organization": "ACME Corp",
	})

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{},
			UserAttributes: map[string]interface{}{
				"email":        "user@example.com",
				"given_name":   "John",
				"family_name":  "Doe",
				"roles":        []interface{}{"admin", "user"},
				"organization": "ACME Corp",
			},
			NestedAct: nil,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			// Verify all custom claims are preserved in user attributes
			return ctx.SubjectAttributes["email"] == testUserEmail &&
				ctx.SubjectAttributes["given_name"] == "John" &&
				ctx.SubjectAttributes["family_name"] == "Doe" &&
				ctx.SubjectAttributes["organization"] == "ACME Corp"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{},
		ClientID:  testClientID,
		UserAttributes: map[string]interface{}{
			"email":        "user@example.com",
			"given_name":   "John",
			"family_name":  "Doe",
			"roles":        []interface{}{"admin", "user"},
			"organization": "ACME Corp",
		},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)

	// Verify user attributes in response
	assert.Equal(suite.T(), testUserEmail, result.AccessToken.UserAttributes["email"])
	assert.Equal(suite.T(), "John", result.AccessToken.UserAttributes["given_name"])
	assert.Equal(suite.T(), "Doe", result.AccessToken.UserAttributes["family_name"])
	assert.Equal(suite.T(), "ACME Corp", result.AccessToken.UserAttributes["organization"])
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestIsSupportedTokenType() {
	assert.True(suite.T(), constants.TokenTypeIdentifierAccessToken.IsValid())
	assert.True(suite.T(), constants.TokenTypeIdentifierRefreshToken.IsValid())
	assert.True(suite.T(), constants.TokenTypeIdentifierIDToken.IsValid())
	assert.True(suite.T(), constants.TokenTypeIdentifierJWT.IsValid())
	assert.False(suite.T(), constants.TokenTypeIdentifier("urn:ietf:params:oauth:token-type:saml2").IsValid())
	assert.False(suite.T(), constants.TokenTypeIdentifier("invalid").IsValid())
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestExtractUserAttributes() {
	claims := map[string]interface{}{
		"sub":       testUserID,
		"iss":       "issuer",
		"aud":       "audience",
		"exp":       float64(123456789),
		"nbf":       float64(123456789),
		"iat":       float64(123456789),
		"jti":       "jwt-id",
		"scope":     "read write",
		"client_id": testClientID,
		"act":       map[string]interface{}{"sub": "actor"},
		"email":     testUserEmail,
		"name":      "Test User",
		"custom":    "value",
	}

	// Use the utility function from tokenservice
	userAttrs := tokenservice.ExtractUserAttributes(claims)

	assert.Equal(suite.T(), 3, len(userAttrs))
	assert.Equal(suite.T(), testUserEmail, userAttrs["email"])
	assert.Equal(suite.T(), "Test User", userAttrs["name"])
	assert.Equal(suite.T(), "value", userAttrs["custom"])
	assert.NotContains(suite.T(), userAttrs, "sub")
	assert.NotContains(suite.T(), userAttrs, "iss")
	assert.NotContains(suite.T(), userAttrs, "scope")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ServerAuthAssertion_Success() {
	defaultAudience := suite.getDefaultAudience()
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    testUserID,
		"iss":                    testCustomIssuer,
		"aud":                    defaultAudience, // Match default audience
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"assurance":              map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
		"authorized_permissions": "read:documents write:documents",
		"userType":               "person",
	}
	subjectToken := suite.createTestJWT(claims)

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierJWT),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Aud:            []string{defaultAudience},
			Scopes:         []string{"read:documents", "write:documents"}, // Mapped from authorized_permissions
			UserAttributes: map[string]interface{}{"userType": "person"},
			NestedAct:      nil,
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID &&
				len(ctx.Scopes) == 2 &&
				ctx.Scopes[0] == "read:documents" &&
				ctx.Scopes[1] == "write:documents"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read:documents", "write:documents"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), testTokenExchangeJWT, result.AccessToken.Token)
	assert.Equal(suite.T(), []string{"read:documents", "write:documents"}, result.AccessToken.Scopes)
	suite.mockTokenValidator.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ServerAuthAssertion_AudienceMismatch() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       testUserID,
		"iss":       testCustomIssuer,
		"aud":       "different-audience", // Doesn't match default audience or client app_id
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
	}
	subjectToken := suite.createTestJWT(claims)

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierJWT),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, fmt.Errorf("auth assertion audience mismatch"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
	suite.mockTokenValidator.AssertExpectations(suite.T())
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ServerAuthAssertion_MissingAudience() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		// Missing aud claim
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
	}
	subjectToken := suite.createTestJWT(claims)

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierJWT),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, fmt.Errorf("server auth assertion is missing 'aud' claim"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Equal(suite.T(), "Invalid subject_token", errResp.ErrorDescription)
	suite.mockTokenValidator.AssertExpectations(suite.T())
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ServerAuthAssertion_ClientIDMatch() {
	defaultAudience := suite.getDefaultAudience()
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    testUserID,
		"iss":                    testCustomIssuer,
		"aud":                    defaultAudience, // Match default audience
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"assurance":              map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
		"authorized_permissions": "read write",
	}
	subjectToken := suite.createTestJWT(claims)

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierJWT),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Aud:            []string{defaultAudience},
			Scopes:         []string{"read", "write"},
			UserAttributes: map[string]interface{}{},
			NestedAct:      nil,
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	suite.mockTokenValidator.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ServerAuthAssertion_WithClientAppID() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    testUserID,
		"iss":                    testCustomIssuer,
		"aud":                    suite.oauthApp.ID, // Match client app_id
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"assurance":              map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
		"authorized_permissions": "read:documents write:documents",
		"userType":               "person",
	}
	subjectToken := suite.createTestJWT(claims)

	tokenRequest := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierJWT),
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Aud:            []string{suite.oauthApp.ID},
			Scopes:         []string{"read:documents", "write:documents"},
			UserAttributes: map[string]interface{}{"userType": "person"},
			NestedAct:      nil,
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testUserID &&
				len(ctx.Scopes) == 2 &&
				ctx.Scopes[0] == "read:documents" &&
				ctx.Scopes[1] == "write:documents"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read:documents", "write:documents"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), testTokenExchangeJWT, result.AccessToken.Token)
	assert.Equal(suite.T(), []string{"read:documents", "write:documents"}, result.AccessToken.Scopes)
	suite.mockTokenValidator.AssertExpectations(suite.T())
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// ============================================================================
// Single-audience token binding — the token is bound to exactly one resource server
// (RFC 8707 resource parameter or the configured default). The RFC 8693 audience parameter
// is ignored.
// ============================================================================

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SingleResource_AudIsResolvedRS() { //nolint:dupl
	// One resource=https://rs01 (registered) → aud = [testRS01URI].
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_MultipleResources_InvalidTarget() {
	// More than one resource parameter → invalid_target (a token binds to a single RS).
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI, testRS02URI}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_NoResource_DefaultRSAud() { //nolint:dupl
	// Permission scope, no resource parameter, and a default RS configured use the default RS as aud.
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read"},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testTokenExchangeDefaultRSAudience
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_NoResource_NoDefaultConfigured_InvalidTarget() {
	// Permission scope, no resource parameter, and no default RS configured → invalid_target.
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	// Fresh resource mock so the default-resolution stub from SetupTest is not used; resolving the
	// empty identifier yields a client error (no default RS configured), mapped to invalid_target.
	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, "").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RES-1003"})
	h := &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: rsvc,
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{"read"},
			UserAttributes: map[string]interface{}{},
		}, nil)

	result, errResp := h.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AudienceParamIgnored_NoResource() { //nolint:dupl
	// audience parameter supplied, no resource → audience ignored, aud = [testTokenExchangeDefaultRSAudience].
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Audiences = []string{"https://other-service.example.com"}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read"},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testTokenExchangeDefaultRSAudience
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AudienceParamIgnored_WithResource() { //nolint:dupl
	// audience parameter supplied with a resource → audience ignored, aud = [testRS01URI].
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Audiences = []string{"https://other-service.example.com"}
	tokenRequest.Resources = []string{testRS01URI}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// ============================================================================
// RFC 8707 §2.2 — per-RS scope downscoping in token_exchange
// ============================================================================

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_RFC8707_Resource_ScopesNarrowedToRSPermissions() {
	// Subject token has [read, write, admin]; RS defines [read, write].
	// Expect token scopes = [read, write] (admin dropped by RS intersection).
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write admin",
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI}

	// Use a fresh resource service mock so the catch-all from SetupTest does not shadow
	// the specific ValidatePermissions expectation.
	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRS01URI).
		Return(&providers.ResourceServer{ID: testRS01URI, Identifier: testRS01URI}, nil)
	// RS only defines [read, write]; ValidatePermissions returns the invalid one (admin).
	rsvc.On("ValidatePermissions", mock.Anything, testRS01URI, []string{"read", "write", "admin"}).
		Return([]string{"admin"}, nil)
	h := &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: rsvc,
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{"read", "write", "admin"},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == testScopeReadWrite
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := h.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_RFC8707_ScopeNotOnRS_Dropped() {
	// Subject token [read, write, admin], explicit scope=read write, RS defines [read].
	// getScopes gives [read, write] (admin not in scope param); RS intersection drops write → [read].
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write admin",
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI}
	tokenRequest.Scope = "read write"

	// Use a fresh resource service mock so the catch-all from SetupTest does not shadow
	// the specific ValidatePermissions expectation.
	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRS01URI).
		Return(&providers.ResourceServer{ID: testRS01URI, Identifier: testRS01URI}, nil)
	// RS defines [read] only; ValidatePermissions returns [write] as invalid.
	rsvc.On("ValidatePermissions", mock.Anything, testRS01URI, []string{"read", "write"}).
		Return([]string{"write"}, nil)
	h := &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: rsvc,
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{"read", "write", "admin"},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == testScopeRead
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := h.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_RFC8707_ResourceOmitted_ScopesUnchanged() {
	// No resource param → ComputeRSValidScopes is never called; scopes come straight from getScopes.
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write",
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"read", "write"},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == testScopeReadWrite
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeBearer,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read", "write"},
		ClientID:  testClientID,
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "write"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DPoPProof_PropagatesJktToBuilder() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"scope": "read",
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{"read"},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == "thumbprint-tx"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeDPoP,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
	}, nil)

	ctx := dpop.WithJkt(context.Background(), "thumbprint-tx")
	result, errResp := suite.handler.HandleGrant(ctx, tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, result.AccessToken.TokenType)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_BoundSubjectToken_ProofMatches_Success() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"scope": "read",
		"cnf":   map[string]interface{}{"jkt": "thumbprint-tx"},
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{"read"},
			CnfJkt: "thumbprint-tx",
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == "thumbprint-tx"
		})).Return(&model.TokenDTO{
		Token:     testTokenExchangeJWT,
		TokenType: constants.TokenTypeDPoP,
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
		ClientID:  testClientID,
	}, nil)

	ctx := dpop.WithJkt(context.Background(), "thumbprint-tx")
	result, errResp := suite.handler.HandleGrant(ctx, tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, result.AccessToken.TokenType)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_BoundSubjectToken_NoProof_InvalidDPoPProof() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"scope": "read",
		"cnf":   map[string]interface{}{"jkt": "thumbprint-tx"},
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{"read"},
			CnfJkt: "thumbprint-tx",
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "DPoP proof required")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_BoundSubjectToken_ProofMismatch_InvalidDPoPProof() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"scope": "read",
		"cnf":   map[string]interface{}{"jkt": "thumbprint-tx"},
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:    testUserID,
			Iss:    testCustomIssuer,
			Scopes: []string{"read"},
			CnfJkt: "thumbprint-tx",
		}, nil)

	ctx := dpop.WithJkt(context.Background(), "thumbprint-other")
	result, errResp := suite.handler.HandleGrant(ctx, tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "does not match")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_RFC8707_MultipleResources_InvalidTarget() {
	// A token binds to exactly one resource server, so multiple resource indicators are rejected.
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub":   testUserID,
		"iss":   testCustomIssuer,
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write admin",
	})

	const testRS02URI = "https://rs02.example.com"

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI, testRS02URI}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{"read", "write", "admin"},
			UserAttributes: map[string]interface{}{},
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DownscopeValidationError() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})
	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{"https://rs.example.com"}

	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, "https://rs.example.com").
		Return(&providers.ResourceServer{ID: "rs-x", Identifier: "https://rs.example.com"}, nil)
	rsvc.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string(nil), &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "RES-5001"})
	handler := &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: rsvc,
	}
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Scopes:         []string{"read"},
			UserAttributes: map[string]interface{}{},
		}, nil)

	result, errResp := handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
}

// ============================================================================
// ID-JAG Issuance Tests (draft-ietf-oauth-identity-assertion-authz-grant)
// The server issuer configured in SetupTest is testIDJAGServerIssuer.
// ============================================================================

const testIDJAGServerIssuer = "https://auth.example.com"
const testIDJAGAudience = "https://rs.example.com"

func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_IDJAGRequestedTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.Nil(suite.T(), result)
}

// An ID-JAG request must present an ID token as the subject_token; any other subject_token_type is
// rejected as invalid_request per the draft's restriction to identity assertions.
func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_IDJAGWrongSubjectTokenType() {
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
	}

	result := suite.handler.ValidateGrant(context.Background(), tokenRequest, suite.oauthApp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, result.Error)
	assert.Contains(suite.T(), result.ErrorDescription,
		"ID-JAG requests require subject_token_type urn:ietf:params:oauth:token-type:id_token")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_Success() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": testClientID,
		"exp": float64(now + 3600),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
		Scope:              testScopeRead,
	}

	subjectAttributes := map[string]interface{}{"email": "user@example.com"}
	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testIDJAGServerIssuer,
			Aud:            []string{testClientID},
			UserAttributes: subjectAttributes,
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.IDJAGBuildContext) bool {
			return ctx.Subject == testUserID &&
				ctx.Audience == testIDJAGAudience &&
				ctx.ClientID == testClientID &&
				tokenservice.JoinScopes(ctx.Scopes) == testScopeRead &&
				assert.ObjectsAreEqual(subjectAttributes, ctx.UserAttributes)
		})).Return(&model.TokenDTO{
		Token:     "test-id-jag",
		TokenType: constants.TokenTypeNA,
		IssuedAt:  now,
		ExpiresIn: 300,
		Scopes:    []string{testScopeRead},
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testIDJAGAudience},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "test-id-jag", result.AccessToken.Token)
	assert.Equal(suite.T(), constants.TokenTypeNA, result.AccessToken.TokenType)
	assert.Equal(suite.T(), testClientID, result.AccessToken.ClientID)
	assert.Equal(suite.T(), testUserID, result.AccessToken.Subject)
	assert.Equal(suite.T(), []string{testIDJAGAudience}, result.AccessToken.Audiences)
	assert.Equal(suite.T(), []string{testScopeRead}, result.AccessToken.Scopes)
	// No refresh token is issued for ID-JAGs.
	assert.Empty(suite.T(), result.RefreshToken.Token)
}

// idjagRequestWithSession returns an ID-JAG request whose subject ID token names testSessionID, with the
// client set up for ID-JAGs and the validator returning that sid.
func (suite *TokenExchangeGrantHandlerTestSuite) idjagRequestWithSession() *model.TokenRequest {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{Enabled: true, AllowedAudiences: []string{testIDJAGAudience}}
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID, "iss": testIDJAGServerIssuer, "aud": testClientID,
		"exp": float64(time.Now().Unix() + 3600), "sid": testSessionID,
	})
	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID, Iss: testIDJAGServerIssuer, Aud: []string{testClientID}, SessionID: testSessionID,
		}, nil)
	return &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_CappedAtSessionDeadline() {
	tokenRequest := suite.idjagRequestWithSession()
	deadline := time.Now().Add(2 * time.Minute).UTC()
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).Return(deadline, true, nil).Once()
	suite.handler.ssoSession = sessions
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.IDJAGBuildContext) bool {
			return ctx.SessionDeadline.Equal(deadline)
		})).Return(&model.TokenDTO{Token: "test-id-jag", TokenType: constants.TokenTypeNA, ExpiresIn: 120}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal("test-id-jag", result.AccessToken.Token)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_RefusedOnceSessionEnded() {
	cases := []struct {
		name     string
		live     bool
		readErr  error
		buildErr error
		expError string
	}{
		{name: "ended before the request", expError: constants.ErrorInvalidRequest},
		{name: "ended while the ID-JAG is built", live: true, buildErr: tokenservice.ErrSessionEnded,
			expError: constants.ErrorInvalidRequest},
		{name: "session read fails", readErr: errors.New("db down"), expError: constants.ErrorServerError},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			tokenRequest := suite.idjagRequestWithSession()
			sessions := sessionmock.NewServiceMock(suite.T())
			sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).
				Return(time.Now().Add(time.Minute).UTC(), tc.live, tc.readErr).Once()
			suite.handler.ssoSession = sessions
			if tc.buildErr != nil {
				suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything, mock.Anything).
					Return((*model.TokenDTO)(nil), tc.buildErr)
			}

			result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

			suite.Nil(result)
			suite.Require().NotNil(errResp)
			suite.Equal(tc.expError, errResp.Error)
			if tc.expError == constants.ErrorInvalidRequest {
				suite.Equal("The subject_token's session has ended", errResp.ErrorDescription)
			}
			if tc.buildErr == nil {
				suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildIDJAG", mock.Anything, mock.Anything)
			}
		})
	}
}

// RFC 8707: a resource parameter present on an ID-JAG request is embedded in the issued ID-JAG's
// resource claim, threaded through IDJAGBuildContext.Resources.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_ResourcePresent_ThreadedToBuildContext() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": testClientID,
		"exp": float64(now + 3600),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
		Resources:          []string{testRS01URI},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{testClientID},
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.IDJAGBuildContext) bool {
			return len(ctx.Resources) == 1 && ctx.Resources[0] == testRS01URI
		})).Return(&model.TokenDTO{
		Token:     "test-id-jag",
		TokenType: constants.TokenTypeNA,
		IssuedAt:  now,
		ExpiresIn: 300,
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testIDJAGAudience},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// RFC 8707: when no resource parameter is present, the ID-JAG is still valid and no Resources are
// threaded to the build context.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_ResourceAbsent_BuildContextEmpty() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": testClientID,
		"exp": float64(now + 3600),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{testClientID},
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.IDJAGBuildContext) bool {
			return len(ctx.Resources) == 0
		})).Return(&model.TokenDTO{
		Token:     "test-id-jag",
		TokenType: constants.TokenTypeNA,
		IssuedAt:  now,
		ExpiresIn: 300,
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testIDJAGAudience},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// RFC 8707 §2: an invalid resource URI (not an absolute URI) is rejected as invalid_target before any
// subject token validation occurs.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_InvalidResourceURIRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
		Resources:          []string{"not-a-valid-uri"},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	suite.mockTokenValidator.AssertNotCalled(suite.T(), "ValidateIDJAGSubjectToken",
		mock.Anything, mock.Anything, mock.Anything)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_AudienceNotAllowed() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{"https://evil.example.com"},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_MissingAudience() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "audience parameter is required")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_SubjectTokenValidationFailedRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
	})

	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	// ValidateIDJAGSubjectToken rejects external-issuer (and other invalid) subject tokens itself; the
	// handler maps any validation failure to a single invalid_request response.
	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(nil, fmt.Errorf("subject_token must be issued by this server, got issuer %q", testCustomIssuer))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "subject_token must be an ID token issued to this client")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_NoIDJAGConfigRejected() {
	// suite.oauthApp has no IDJAG config configured in SetupTest.
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "not permitted to request ID-JAGs")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_DisabledRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          false,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "not permitted to request ID-JAGs")
}

// A deployment with ID-JAG issuance off refuses a client that has ID-JAG enabled with the same error as
// a client without it, before the subject token is validated.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_IssuanceDisabledForDeploymentRejected() {
	suite.handler.cfg.OAuth.IDJAG.Issuance.Enabled = new(false)
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	assert.Equal(suite.T(), "The client is not permitted to request ID-JAGs", errResp.ErrorDescription)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_InvalidSubjectToken() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, "subject-token", suite.oauthApp).
		Return(nil, errors.New("invalid signature"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription,
		"subject_token must be an ID token issued to this client")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_SubjectTokenEnforcementUnavailable() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, "subject-token", suite.oauthApp).
		Return(nil, revocation.ErrEnforcementUnavailable)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_BuildError() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": testClientID,
		"exp": float64(time.Now().Unix() + 3600),
	})
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{testClientID},
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything, mock.Anything).
		Return(nil, errors.New("signing failed"))

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
}

// A public (none-auth) client cannot request ID-JAGs; the grant requires a confidential client.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_PublicClientRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	suite.oauthApp.TokenEndpointAuthMethod = providers.TokenEndpointAuthMethodNone
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidClient, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "confidential client")
}

// An ID-JAG must target a single RS; supplying more than one audience is rejected as invalid_target.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_MultipleAudiencesRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       "subject-token",
		SubjectTokenType:   string(constants.TokenTypeIdentifierAccessToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience, "https://rs2.example.com"},
	}

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription, "Exactly one audience")
}

// The subject token must be bound to the authenticated client: its aud must contain the client_id.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_SubjectTokenAudMismatchRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": "another-client",
		"exp": float64(time.Now().Unix() + 3600),
	})
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{"another-client"},
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription,
		"subject_token audience does not match the authenticated client")
}

// An empty subject-token audience does not satisfy the client binding and is rejected.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_SubjectTokenEmptyAudRejected() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"exp": float64(time.Now().Unix() + 3600),
	})
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
		}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, errResp.Error)
	assert.Contains(suite.T(), errResp.ErrorDescription,
		"subject_token audience does not match the authenticated client")
}

// A subject token whose multi-valued aud includes the authenticated client satisfies the binding.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_SubjectTokenMultiAudContainingClientAccepted() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": []string{"another-client", testClientID},
		"exp": float64(now + 3600),
	})
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
		Scope:              testScopeRead,
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{"another-client", testClientID},
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.IDJAGBuildContext) bool {
			return ctx.Subject == testUserID && ctx.Audience == testIDJAGAudience
		})).Return(&model.TokenDTO{
		Token:     "test-id-jag",
		TokenType: constants.TokenTypeNA,
		IssuedAt:  now,
		ExpiresIn: 300,
		Scopes:    []string{testScopeRead},
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testIDJAGAudience},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "test-id-jag", result.AccessToken.Token)
}

// All requested scopes are granted as-is; ID-JAG no longer applies a per-application scope allowlist.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_ScopesPassthrough() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": testClientID,
		"exp": float64(now + 3600),
	})
	tokenRequest := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
		Scope:              "read delete",
	}

	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{testClientID},
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.IDJAGBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == "read delete"
		})).Return(&model.TokenDTO{
		Token:     "test-id-jag",
		TokenType: constants.TokenTypeNA,
		IssuedAt:  now,
		ExpiresIn: 300,
		Scopes:    []string{"read", "delete"},
		ClientID:  testClientID,
		Subject:   testUserID,
		Audiences: []string{testIDJAGAudience},
	}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read", "delete"}, result.AccessToken.Scopes)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_OIDCOnly_NoResource_AudIsClientID() {
	// Only OIDC scopes and no resource: the exchanged token is not bound to a resource server, so
	// its audience is the client_id and it carries the OIDC scopes.
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testCustomIssuer,
			Scopes:         []string{"openid"},
			UserAttributes: map[string]interface{}{},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testClientID &&
				tokenservice.JoinScopes(ctx.Scopes) == "openid"
		})).Return(&model.TokenDTO{Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// TestHandleGrant_MappedRoleGrantsScopeBeyondSubjectTokenScope covers a federated subject token whose
// own scope claim carries nothing ThunderID recognizes, but whose issuer resolved an
// AuthorizationRuleMapping role from the token's claims. The requested permission scope is granted by
// evaluating that mapped role against the RBAC engine with no local entity id, since token exchange
// never resolves the subject token's sub to a local entity.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_MappedRoleGrantsScopeBeyondSubjectTokenScope() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI}
	tokenRequest.Scope = testScopeWrite

	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRS01URI).
		Return(&providers.ResourceServer{ID: testRS01URI, Identifier: testRS01URI}, nil)
	rsvc.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string{}, nil)
	mockAuthzService := authzmock.NewAuthorizationProviderMock(suite.T())
	h := &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: rsvc,
		authzService:    mockAuthzService,
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testExternalSubjectIssuer,
			UserAttributes: map[string]interface{}{},
			Authorization: tokenservice.MappedAuthorization{
				Targets: []providers.AuthorizationTarget{
					{Type: providers.AuthorizationTargetRole, ID: "role-writer"},
				},
			},
		}, nil)
	mockAuthzService.On("EvaluateAccessBatch", mock.Anything,
		mock.MatchedBy(func(req providers.AccessEvaluationsRequest) bool {
			return len(req.Evaluations) == 1 &&
				req.Evaluations[0].Subject.ID == "" &&
				assert.ObjectsAreEqual([]string{"role-writer"}, req.Evaluations[0].Subject.RoleIDs) &&
				req.Evaluations[0].Permission.Name == testScopeWrite &&
				req.Evaluations[0].ResourceServer.ID == testRS01URI
		})).Return(&providers.AccessEvaluationsResponse{
		Evaluations: []providers.AccessEvaluationResponse{{Decision: true}},
	}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == testScopeWrite
		})).Return(&model.TokenDTO{
		Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200, Scopes: []string{testScopeWrite},
	}, nil)

	result, errResp := h.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{testScopeWrite}, result.AccessToken.Scopes)
}

// TestHandleGrant_MappedPermissionGrantsDirectlyNoEngineCall covers a mapped permission
// target (not a role or group): it must be granted by direct union, without ever calling the RBAC
// engine, since a permission target names no role or group to resolve.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_MappedPermissionGrantsDirectlyNoEngineCall() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testCustomIssuer,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})

	tokenRequest := suite.createBasicTokenRequest(subjectToken)
	tokenRequest.Resources = []string{testRS01URI}
	tokenRequest.Scope = "read"

	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRS01URI).
		Return(&providers.ResourceServer{ID: testRS01URI, Identifier: testRS01URI}, nil)
	rsvc.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string{}, nil)
	// No .On("EvaluateAccessBatch", ...) expectation: a call would fail the mock, proving the direct
	// permission grant never reaches the engine.
	mockAuthzService := authzmock.NewAuthorizationProviderMock(suite.T())
	h := &tokenExchangeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		tokenValidator:  suite.mockTokenValidator,
		resourceService: rsvc,
		authzService:    mockAuthzService,
	}

	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:            testUserID,
			Iss:            testExternalSubjectIssuer,
			UserAttributes: map[string]interface{}{},
			Authorization: tokenservice.MappedAuthorization{
				Targets: []providers.AuthorizationTarget{
					{Type: providers.AuthorizationTargetPermission, ResourceServerID: testRS01URI, Permission: "read"},
				},
			},
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return tokenservice.JoinScopes(ctx.Scopes) == "read"
		})).Return(&model.TokenDTO{
		Token: testTokenExchangeJWT, IssuedAt: now, ExpiresIn: 7200, Scopes: []string{"read"},
	}, nil)

	result, errResp := h.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"read"}, result.AccessToken.Scopes)
}

// TestGetScopes_MappedAuthorizationIsSingleAuthority is a direct unit test of the getScopes gate:
// when the issuing connection has AuthorizationRuleMapping configured, the subject token's own scope
// claim is not consulted at all. A requested scope passes through unfiltered, without the subset
// check against subjectScopes that would otherwise reject everything when subjectScopes is empty,
// and an unscoped request yields no permission scopes rather than falling back to subjectScopes.
func (suite *TokenExchangeGrantHandlerTestSuite) TestGetScopes_MappedAuthorizationIsSingleAuthority() {
	tokenRequest := &model.TokenRequest{Scope: testScopeWrite}

	_, errResp := suite.handler.getScopes(tokenRequest, nil, nil, ":", false)
	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidScope, errResp.Error)

	scopes, errResp := suite.handler.getScopes(tokenRequest, nil, nil, ":", true)
	assert.Nil(suite.T(), errResp)
	assert.Equal(suite.T(), []string{testScopeWrite}, scopes)

	unscopedRequest := &model.TokenRequest{Scope: ""}
	scopes, errResp = suite.handler.getScopes(unscopedRequest, nil, nil, ":", true)
	assert.Nil(suite.T(), errResp)
	assert.Empty(suite.T(), scopes)
}

// deviceSecretSessions is the SSO sessions the device secret in the token exchange tests carries.
var deviceSecretSessions = []model.SessionData{{FlowIdentifier: "77e0937879f72858", SessionHandle: "handle-abc"}}

// deviceSecretGrant wires the handler for device secrets, with the real code grant issuing the tokens,
// and returns the silent authorizer mock and a request carrying a device secret.
func (suite *TokenExchangeGrantHandlerTestSuite) deviceSecretGrant() (
	*oauthauthzmock.AuthorizeServiceInterfaceMock, *model.TokenRequest) {
	authorizer := oauthauthzmock.NewAuthorizeServiceInterfaceMock(suite.T())
	suite.handler.authorizeService = authorizer
	suite.handler.codeGrant = &authorizationCodeGrantHandler{
		tokenBuilder:    suite.mockTokenBuilder,
		resourceService: suite.mockResourceService,
		authzDetails:    noAuthzDetails(),
	}
	req := suite.createBasicTokenRequest(suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret,
		map[string]interface{}{"sub": testUserID, "session_data": []map[string]string{
			{"flow_identifier": "77e0937879f72858", "session_handle": "handle-abc"}}}))
	req.SubjectTokenType = string(constants.TokenTypeIdentifierJWT)
	req.Scope = "openid"
	return authorizer, req
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretIssuesTokensLikeTheCodeGrant() {
	authorizer, req := suite.deviceSecretGrant()
	suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
		Return(&tokenservice.DeviceSecretClaims{Subject: testUserID, SessionData: deviceSecretSessions}, nil)
	authorizer.EXPECT().AuthorizeWithSSOSession(mock.Anything, suite.oauthApp, authz.SSOSessionAuthorization{
		SessionData: deviceSecretSessions, Scope: "openid",
	}).Return(&authz.AuthorizationCode{
		ClientID: testClientID, AuthorizedUserID: testUserID, SubjectID: testUserID, Scopes: "openid",
		TokenFamilyID: "tfid-1", SessionID: testSessionID, TimeCreated: time.Now(),
	}, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything,
		mock.MatchedBy(func(c *tokenservice.AccessTokenBuildContext) bool {
			return c.Subject == testUserID && c.TokenFamilyID == "tfid-1" &&
				c.GrantType == string(providers.GrantTypeTokenExchange)
		})).Return(&model.TokenDTO{Token: "access-token"}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything,
		mock.MatchedBy(func(c *tokenservice.IDTokenBuildContext) bool { return c.SessionID == testSessionID })).
		Return(&model.TokenDTO{Token: "id-token"}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal("access-token", result.AccessToken.Token)
	suite.Equal("id-token", result.IDToken.Token)
	suite.Equal(testSessionID, result.SessionID)
	suite.True(result.IssuesRefreshToken, "a refresh token follows when the client allows that grant")
	suite.Empty(result.DeviceSecret.Token, "session data is returned on a code exchange only")
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretWithoutOpenIDIssuesNoIDToken() {
	authorizer, req := suite.deviceSecretGrant()
	req.Scope = ""
	suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
		Return(&tokenservice.DeviceSecretClaims{Subject: testUserID, SessionData: deviceSecretSessions}, nil)
	authorizer.EXPECT().AuthorizeWithSSOSession(mock.Anything, suite.oauthApp, authz.SSOSessionAuthorization{
		SessionData: deviceSecretSessions,
	}).Return(&authz.AuthorizationCode{
		ClientID: testClientID, AuthorizedUserID: testUserID, SubjectID: testUserID, SessionID: testSessionID,
		TimeCreated: time.Now(),
	}, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "access-token"}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal("access-token", result.AccessToken.Token)
	suite.Empty(result.IDToken.Token)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildIDToken", mock.Anything, mock.Anything)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretAuthorizationErrors() {
	cases := []struct {
		name     string
		authCode string
		wantCode string
	}{
		{"a flow that needs the user", constants.ErrorLoginRequired, constants.ErrorInteractionRequired},
		{"a server failure", constants.ErrorServerError, constants.ErrorServerError},
		{"a request error passes through", constants.ErrorInvalidTarget, constants.ErrorInvalidTarget},
		{"a sign-in boundary refusal passes through", constants.ErrorInvalidGrant, constants.ErrorInvalidGrant},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			authorizer, req := suite.deviceSecretGrant()
			suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
				Return(&tokenservice.DeviceSecretClaims{Subject: testUserID, SessionData: deviceSecretSessions}, nil).
				Once()
			authorizer.EXPECT().AuthorizeWithSSOSession(mock.Anything, mock.Anything, mock.Anything).
				Return(nil, &authz.AuthorizationError{Code: tc.authCode, Message: "failed"})

			result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

			suite.Nil(result)
			suite.Require().NotNil(errResp)
			suite.Equal(tc.wantCode, errResp.Error)
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretOfAnotherSubjectRefused() {
	cases := []struct {
		name      string
		subjectID string
	}{
		// The session the flow ran on is another user's, posted in place of the subject's own.
		{"the session is another user's", "another-user"},
		{"the code names no user", ""},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			authorizer, req := suite.deviceSecretGrant()
			suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
				Return(&tokenservice.DeviceSecretClaims{Subject: testUserID, SessionData: deviceSecretSessions}, nil).
				Once()
			authorizer.EXPECT().AuthorizeWithSSOSession(mock.Anything, mock.Anything, mock.Anything).
				Return(&authz.AuthorizationCode{
					ClientID: testClientID, AuthorizedUserID: testUserID, SubjectID: tc.subjectID,
				}, nil)

			result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

			suite.Nil(result)
			suite.Require().NotNil(errResp)
			suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
			suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
		})
	}
}

// The exchanging application may map the token subject to another attribute, so the user is matched by
// resource ID.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretMatchesTheUserNotTheTokenSubject() {
	authorizer, req := suite.deviceSecretGrant()
	req.Scope = ""
	suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
		Return(&tokenservice.DeviceSecretClaims{Subject: testUserID, SessionData: deviceSecretSessions}, nil)
	authorizer.EXPECT().AuthorizeWithSSOSession(mock.Anything, suite.oauthApp, mock.Anything).
		Return(&authz.AuthorizationCode{
			ClientID: testClientID, AuthorizedUserID: testUserEmail, SubjectID: testUserID,
			TimeCreated: time.Now(),
		}, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything,
		mock.MatchedBy(func(c *tokenservice.AccessTokenBuildContext) bool { return c.Subject == testUserEmail })).
		Return(&model.TokenDTO{Token: "access-token"}, nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal("access-token", result.AccessToken.Token)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretRequestRefused() {
	cases := []struct {
		name   string
		adjust func(req *model.TokenRequest)
	}{
		{"with an actor token", func(req *model.TokenRequest) {
			req.ActorToken = "actor"
			req.ActorTokenType = string(constants.TokenTypeIdentifierAccessToken)
		}},
		{"for an ID-JAG", func(req *model.TokenRequest) {
			req.RequestedTokenType = string(constants.TokenTypeIdentifierIDJAG)
		}},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			_, req := suite.deviceSecretGrant()
			tc.adjust(req)

			result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

			suite.Nil(result)
			suite.Require().NotNil(errResp)
			suite.Equal(constants.ErrorInvalidRequest, errResp.Error)
		})
	}
}

const (
	testMappedSub     = "agent@example.com"
	testAgentEntityID = "agent-entity"
	testAttrCacheID   = "aci-1"
	testActorToken    = "test-actor-token" //nolint:gosec // Test token, not a real credential
)

// withLifespanMocks gives the suite's handler an actor provider and an attribute cache, which only the
// lifespan resolution of a self-issued token's subject or actor reads.
func (suite *TokenExchangeGrantHandlerTestSuite) withLifespanMocks() (
	*actorprovidermock.ActorProviderMock, *attributecachemock.AttributeCacheServiceInterfaceMock) {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	attrCache := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
	suite.handler.actorProvider = actors
	suite.handler.attrCache = attrCache
	return actors, attrCache
}

func (suite *TokenExchangeGrantHandlerTestSuite) exchangeRequest(withActor bool) *model.TokenRequest {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testMappedSub,
		"iss": testCustomIssuer,
		"aud": "app123",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	})
	req := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
	if withActor {
		req.ActorToken = testActorToken
		req.ActorTokenType = string(constants.TokenTypeIdentifierJWT)
	}
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:              testMappedSub,
			Iss:              testCustomIssuer,
			Scopes:           []string{testScopeRead},
			AttributeCacheID: testAttrCacheID,
		}, nil)
	return req
}

func exchangedToken() *model.TokenDTO {
	return &model.TokenDTO{Token: testTokenExchangeJWT, TokenType: constants.TokenTypeBearer, ExpiresIn: 60}
}

// A self-issued subject token whose sub is a mapped attribute is resolved to its entity through the
// attribute cache entry, so governance checks that entity and caps the exchanged token at its lifespan.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_MappedSubjectResolvedThroughAci() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Type: tidcommon.ClientErrorType})
	attrCache.On("GetAttributeCache", mock.Anything, testAttrCacheID).
		Return(&attributecache.AttributeCache{
			ID: testAttrCacheID, SubjectID: testAgentEntityID, SubjectCategory: string(providers.EntityCategoryAgent),
		}, (*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testMappedSub && ctx.SubjectEntityID == testAgentEntityID &&
				ctx.SubjectCategory == string(providers.EntityCategoryAgent)
		})).Return(exchangedToken(), nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// A provider that answers neither an entity nor an error leaves sub as the resource ID, with no
// category, and reads no attribute cache entry.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectWithoutAProfileKeepsSub() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).Return((*providers.Entity)(nil), (*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectEntityID == testMappedSub && ctx.SubjectCategory == ""
		})).Return(exchangedToken(), nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

// A sub that names an entity needs no attribute cache read.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectNamingAnEntitySkipsAci() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub, Category: providers.EntityCategoryUser},
			(*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectEntityID == testMappedSub && ctx.SubjectCategory == string(providers.EntityCategoryUser)
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

// An aci entry that has expired, or predates entries recording the entity, leaves the subject
// unresolved, so the exchange still succeeds and the builder checks the mapped sub as it stands.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_UnresolvableAciLeavesSubjectUnresolved() {
	tests := []struct {
		name     string
		entry    *attributecache.AttributeCache
		cacheErr *tidcommon.ServiceError
	}{
		{"entry missing", nil, nil},
		{"entry names no subject", &attributecache.AttributeCache{ID: testAttrCacheID}, nil},
		{"entry not found", nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			actors, attrCache := suite.withLifespanMocks()
			req := suite.exchangeRequest(false)
			actors.On("GetActor", mock.Anything, testMappedSub).
				Return((*providers.Entity)(nil), &tidcommon.ServiceError{Type: tidcommon.ClientErrorType})
			attrCache.On("GetAttributeCache", mock.Anything, testAttrCacheID).Return(tc.entry, tc.cacheErr)
			suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					return ctx.Subject == testMappedSub && ctx.SubjectEntityID == "" && ctx.SubjectCategory == ""
				})).Return(exchangedToken(), nil)

			result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

			assert.Nil(suite.T(), errResp)
			assert.NotNil(suite.T(), result)
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretInvalidToken() {
	_, req := suite.deviceSecretGrant()
	suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
		Return(nil, errors.New("bad signature"))

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Nil(result)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidRequest, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretNotAccepted() {
	_, req := suite.deviceSecretGrant()
	suite.handler.codeGrant = nil

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Nil(result)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidRequest, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestIsDeviceSecretSubjectToken() {
	sessionToken := suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, map[string]interface{}{})
	cases := []struct {
		name      string
		tokenType constants.TokenTypeIdentifier
		token     string
		want      bool
	}{
		{"a JWT typed sso-session+jwt", constants.TokenTypeIdentifierJWT, sessionToken, true},
		{"declared as an access token", constants.TokenTypeIdentifierAccessToken, sessionToken, false},
		{"a JWT of another type", constants.TokenTypeIdentifierJWT,
			suite.createTestJWTWithTyp(jwt.TokenTypeJWT, map[string]interface{}{}), false},
		{"not a JWT", constants.TokenTypeIdentifierJWT, "not-a-jwt", false},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			got := isDeviceSecretSubjectToken(&model.TokenRequest{
				SubjectTokenType: string(tc.tokenType), SubjectToken: tc.token})

			suite.Equal(tc.want, got)
		})
	}
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_AciUnavailableIsServerError() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Type: tidcommon.ClientErrorType})
	attrCache.On("GetAttributeCache", mock.Anything, testAttrCacheID).
		Return((*attributecache.AttributeCache)(nil), &tidcommon.InternalServerError)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// An entity provider that cannot look up entities resolves nothing, so the sub falls back to the aci
// entry rather than failing the exchange.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectLookupNotSupportedFallsBackToAci() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return((*providers.Entity)(nil), &actorprovider.ErrorActorLookupNotSupported)
	attrCache.On("GetAttributeCache", mock.Anything, testAttrCacheID).
		Return(&attributecache.AttributeCache{ID: testAttrCacheID, SubjectID: testAgentEntityID},
			(*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectEntityID == testAgentEntityID
		})).Return(exchangedToken(), nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
}

// A lookup that fails, rather than finding nothing, fails the exchange: left unresolved, the subject
// would be neither checked nor capped.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectLookupFailureIsServerError() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).Return((*providers.Entity)(nil), &tidcommon.InternalServerError)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorLookupFailureIsServerError() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(true)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, testActorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: "actor@example.com", Iss: testCustomIssuer, AttributeCacheID: "aci-actor",
		}, nil)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub}, (*tidcommon.ServiceError)(nil))
	actors.On("GetActor", mock.Anything, "actor@example.com").
		Return((*providers.Entity)(nil), &tidcommon.InternalServerError)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// An actor_token's mapped sub is resolved the same way, and passed to the builder as the actor's
// resource ID.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_MappedActorResolvedThroughAci() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(true)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, testActorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: "actor@example.com", Iss: testCustomIssuer, AttributeCacheID: "aci-actor",
		}, nil)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub}, (*tidcommon.ServiceError)(nil))
	actors.On("GetActor", mock.Anything, "actor@example.com").
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Type: tidcommon.ClientErrorType})
	attrCache.On("GetAttributeCache", mock.Anything, "aci-actor").
		Return(&attributecache.AttributeCache{ID: "aci-actor", SubjectID: testAgentEntityID},
			(*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.ActorClaims != nil && ctx.ActorClaims.Sub == "actor@example.com" &&
				ctx.ActorClaims.EntityID == testAgentEntityID
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorAciUnavailableIsServerError() {
	actors, attrCache := suite.withLifespanMocks()
	req := suite.exchangeRequest(true)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, testActorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: "actor@example.com", Iss: testCustomIssuer, AttributeCacheID: "aci-actor",
		}, nil)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub}, (*tidcommon.ServiceError)(nil))
	actors.On("GetActor", mock.Anything, "actor@example.com").
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Type: tidcommon.ClientErrorType})
	attrCache.On("GetAttributeCache", mock.Anything, "aci-actor").
		Return((*attributecache.AttributeCache)(nil), &tidcommon.InternalServerError)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// A sub the actor provider does not resolve, on a token without an aci, leaves the subject unresolved
// without reading the attribute cache.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SubjectWithoutAciLeftUnresolved() {
	actors, attrCache := suite.withLifespanMocks()
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testMappedSub, "iss": testCustomIssuer, "aud": "app123",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	req := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testMappedSub, Iss: testCustomIssuer, Scopes: []string{testScopeRead},
		}, nil)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Type: tidcommon.ClientErrorType})
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testMappedSub && ctx.SubjectEntityID == ""
		})).Return(exchangedToken(), nil)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.NotNil(suite.T(), result)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

// An externally issued token's sub names no local account, even when it equals a local entity's ID, so
// the handler resolves nothing and the builder checks no subject.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ExternalSubjectNotResolved() {
	actors, attrCache := suite.withLifespanMocks()
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID, "iss": "https://external-idp.example.com", "aud": "app123",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	req := &model.TokenRequest{
		GrantType:        string(providers.GrantTypeTokenExchange),
		ClientID:         testClientID,
		SubjectToken:     subjectToken,
		SubjectTokenType: string(constants.TokenTypeIdentifierAccessToken),
	}
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{Sub: testUserID, Iss: "https://external-idp.example.com"}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectEntityID == ""
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	actors.AssertNotCalled(suite.T(), "GetActor", mock.Anything)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

// The builder refusing an expired agent's token answers invalid_grant, not server_error.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_LifespanEndedIsInvalidGrant() {
	actors, _ := suite.withLifespanMocks()
	req := suite.exchangeRequest(false)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub}, (*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return((*model.TokenDTO)(nil), tokenservice.ErrIssuanceRefused)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_IDJAG_LifespanEndedIsInvalidGrant() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		Enabled:          true,
		AllowedAudiences: []string{testIDJAGAudience},
	}
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID,
		"iss": testIDJAGServerIssuer,
		"aud": testClientID,
		"exp": float64(time.Now().Unix() + 3600),
	})
	req := &model.TokenRequest{
		GrantType:          string(providers.GrantTypeTokenExchange),
		ClientID:           testClientID,
		SubjectToken:       subjectToken,
		SubjectTokenType:   string(constants.TokenTypeIdentifierIDToken),
		RequestedTokenType: string(constants.TokenTypeIdentifierIDJAG),
		Audiences:          []string{testIDJAGAudience},
	}
	suite.mockTokenValidator.On("ValidateIDJAGSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub: testUserID,
			Iss: testIDJAGServerIssuer,
			Aud: []string{testClientID},
		}, nil)
	suite.mockTokenBuilder.On("BuildIDJAG", mock.Anything, mock.Anything).
		Return(nil, tokenservice.ErrIssuanceRefused)

	result, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
}

// An exchanged token always joins the subject token's token family, whether or not the request names an
// actor, so revoking the grant it came from revokes it too. A subject token with no family gives none.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_InheritsSubjectTokenFamily() {
	cases := []struct {
		name          string
		subjectFamily string
	}{
		{"subject token with a family", "tfid-subject"},
		{"subject token without a family", ""},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			now := time.Now().Unix()
			subjectToken := suite.createTestJWT(map[string]interface{}{
				"sub": "user123", "iss": testCustomIssuer,
				"exp": float64(now + 3600), "nbf": float64(now - 60), "scope": "read write",
			})
			suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
				Return(&tokenservice.SubjectTokenClaims{
					Sub:            testUserID,
					Iss:            testCustomIssuer,
					Scopes:         []string{"read", "write"},
					UserAttributes: map[string]interface{}{},
					TokenFamilyID:  tc.subjectFamily,
				}, nil)
			suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
				mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
					return ctx.TokenFamilyID == tc.subjectFamily
				})).Return(&model.TokenDTO{
				Token:     testTokenExchangeJWT,
				TokenType: constants.TokenTypeBearer,
				IssuedAt:  now,
				ExpiresIn: 7200,
				Scopes:    []string{"read", "write"},
				ClientID:  testClientID,
			}, nil)

			result, errResp := suite.handler.HandleGrant(context.Background(),
				suite.createBasicTokenRequest(subjectToken), suite.oauthApp)

			suite.Nil(errResp)
			suite.Require().NotNil(result)
			suite.Empty(result.RefreshToken.Token, "token exchange issues no refresh token")
		})
	}
}

// The organization-unit-scoped endpoint exchanges a device secret only; the bare endpoint is unchanged.
func (suite *TokenExchangeGrantHandlerTestSuite) TestValidateGrant_OrganizationUnitRoute() {
	deviceSecret := suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, map[string]interface{}{})
	cases := []struct {
		name      string
		ouID      string
		tokenType constants.TokenTypeIdentifier
		token     string
		requested constants.TokenTypeIdentifier
		refused   bool
	}{
		{"a device secret on the unit's endpoint", "ou-1", constants.TokenTypeIdentifierJWT, deviceSecret, "",
			false},
		{"an access token on the unit's endpoint", "ou-1", constants.TokenTypeIdentifierAccessToken,
			suite.createTestJWT(map[string]interface{}{}), "", true},
		{"a JWT of another type on the unit's endpoint", "ou-1", constants.TokenTypeIdentifierJWT,
			suite.createTestJWTWithTyp(jwt.TokenTypeJWT, map[string]interface{}{}), "", true},
		{"a device secret declared as an access token on the unit's endpoint", "ou-1",
			constants.TokenTypeIdentifierAccessToken, deviceSecret, "", true},
		{"no subject token on the unit's endpoint", "ou-1", constants.TokenTypeIdentifierJWT, "", "", true},
		{"an ID-JAG request on the unit's endpoint", "ou-1", constants.TokenTypeIdentifierIDToken,
			suite.createTestJWTWithTyp(jwt.TokenTypeJWT, map[string]interface{}{}),
			constants.TokenTypeIdentifierIDJAG, true},
		{"a device secret on the bare endpoint", "", constants.TokenTypeIdentifierJWT, deviceSecret, "", false},
		{"an access token on the bare endpoint", "", constants.TokenTypeIdentifierAccessToken,
			suite.createTestJWT(map[string]interface{}{}), "", false},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			ctx := context.Background()
			if tc.ouID != "" {
				ctx = syscontext.WithAccessingOUID(ctx, tc.ouID)
			}
			req := suite.createBasicTokenRequest(tc.token)
			req.SubjectTokenType = string(tc.tokenType)
			req.RequestedTokenType = string(tc.requested)

			errResp := suite.handler.ValidateGrant(ctx, req, suite.oauthApp)

			if !tc.refused {
				suite.Nil(errResp)
				return
			}
			suite.Require().NotNil(errResp)
			suite.Equal(constants.ErrorInvalidRequest, errResp.Error)
			suite.Equal(constants.OUScopedGrantRefusal, errResp.ErrorDescription)
		})
	}
}

// The organization unit the request names reaches the silent flow, which bounds the sign-in to it.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_DeviceSecretCarriesTheUnitToTheSilentFlow() {
	authorizer, req := suite.deviceSecretGrant()
	req.Scope = ""
	suite.mockTokenValidator.EXPECT().ValidateDeviceSecret(mock.Anything, req.SubjectToken).
		Return(&tokenservice.DeviceSecretClaims{Subject: testUserID, SessionData: deviceSecretSessions}, nil)
	authorizer.EXPECT().AuthorizeWithSSOSession(mock.MatchedBy(func(ctx context.Context) bool {
		return syscontext.GetAccessingOUID(ctx) == "ou-1"
	}), suite.oauthApp, mock.Anything).Return(&authz.AuthorizationCode{
		ClientID: testClientID, AuthorizedUserID: testUserID, SubjectID: testUserID, TimeCreated: time.Now(),
	}, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "access-token"}, nil)

	result, errResp := suite.handler.HandleGrant(syscontext.WithAccessingOUID(context.Background(), "ou-1"), req,
		suite.oauthApp)

	suite.Require().Nil(errResp)
	suite.Equal("access-token", result.AccessToken.Token)
}

// A subject token carrying a resource may be exchanged down to something beneath it, which is the
// safe direction for a delegation token. The reverse is refused.
func (suite *TokenExchangeGrantHandlerTestSuite) TestGetScopes_NarrowsWithinTheSubjectTokensGrant() {
	claims := map[string][]string{"reservations:history": {"email"}}
	tests := []struct {
		name          string
		requested     string
		subjectScopes []string
		want          []string
	}{
		{
			name:          "narrows to a scope beneath one the subject token carries",
			requested:     "reservations:view",
			subjectScopes: []string{"reservations"},
			want:          []string{"reservations:view"},
		},
		{
			name:          "refuses the resource a carried descendant sits under",
			requested:     "reservations",
			subjectScopes: []string{"reservations:view"},
			want:          []string{},
		},
		{
			name:          "refuses a sibling",
			requested:     "reservations:create",
			subjectScopes: []string{"reservations:view"},
			want:          []string{},
		},
		{
			name:          "keeps an exactly carried scope",
			requested:     "reservations:view",
			subjectScopes: []string{"reservations:view"},
			want:          []string{"reservations:view"},
		},
		{
			name:      "unheld custom OIDC scope cannot inherit permission authority",
			requested: "reservations:history", subjectScopes: []string{"reservations"}, want: []string{},
		},
		{
			name:      "explicit custom OIDC scope survives",
			requested: "reservations:history", subjectScopes: []string{"reservations:history"},
			want: []string{"reservations:history"},
		},
		{
			name:      "permission narrowing survives alongside a rejected custom OIDC scope",
			requested: "reservations:history reservations:view", subjectScopes: []string{"reservations"},
			want: []string{"reservations:view"},
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			scopes, errResp := suite.handler.getScopes(
				&model.TokenRequest{Scope: tt.requested}, tt.subjectScopes, claims, ":", false)

			suite.Require().Nil(errResp)
			suite.Equal(tt.want, scopes)
		})
	}
}

// A self-issued subject token issued for an external identity provider's subject keeps naming that
// provider on the exchanged token, and its sub is not resolved to a local entity.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_SelfIssuedExternalSubjectKeepsSourceIDP() {
	actors, attrCache := suite.withLifespanMocks()
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID, "iss": testCustomIssuer, "idp": testExternalSubjectIssuer, "aud": "app123",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	req := suite.createBasicTokenRequest(subjectToken)
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:       testUserID,
			Iss:       testCustomIssuer,
			Scopes:    []string{testScopeRead},
			SourceIDP: testExternalSubjectIssuer,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SourceIDP == testExternalSubjectIssuer && ctx.SubjectEntityID == "" &&
				tokenservice.JoinScopes(ctx.Scopes) == testScopeRead
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Nil(errResp)
	actors.AssertNotCalled(suite.T(), "GetActor", mock.Anything, mock.Anything)
	attrCache.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_PassesSubjectAuthTime() {
	const authTime = int64(1700000000)
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID, "iss": testCustomIssuer, "aud": "app123",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	req := suite.createBasicTokenRequest(subjectToken)
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:      testUserID,
			Iss:      testCustomIssuer,
			Scopes:   []string{testScopeRead},
			AuthTime: authTime,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.AuthTime == authTime
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Nil(errResp)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// An external subject token whose connection has no authorization mapping gets no permission scopes,
// whatever its own scope claim and the request ask for; OIDC scopes are kept. The exchanged token names
// the external issuer as its source IdP.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_UnmappedExternalSubjectGetsOnlyOIDCScopes() {
	now := time.Now().Unix()
	subjectToken := suite.createTestJWT(map[string]interface{}{
		"sub": testUserID, "iss": testExternalSubjectIssuer, "aud": "app123",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})
	req := suite.createBasicTokenRequest(subjectToken)
	req.Scope = "openid read"
	req.Resources = []string{testRS01URI}
	suite.mockTokenValidator.On("ValidateSubjectToken", mock.Anything, subjectToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:       testUserID,
			Iss:       testExternalSubjectIssuer,
			Scopes:    []string{constants.ScopeOpenID, testScopeRead},
			SourceIDP: testExternalSubjectIssuer,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SourceIDP == testExternalSubjectIssuer &&
				tokenservice.JoinScopes(ctx.Scopes) == constants.ScopeOpenID &&
				len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Nil(errResp)
}

// An actor token issued for an external identity provider's subject names no local entity, so the actor
// is not resolved, while the local subject still is.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ExternalSubjectActorIsNotResolved() {
	actors, _ := suite.withLifespanMocks()
	req := suite.exchangeRequest(true)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub, Category: providers.EntityCategoryUser}, nil).Once()
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, testActorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{
			Sub:       testUserID,
			Iss:       testCustomIssuer,
			SourceIDP: testExternalSubjectIssuer,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.SubjectEntityID == testMappedSub && ctx.ActorClaims != nil &&
				ctx.ActorClaims.EntityID == "" && ctx.ActorClaims.SourceIDP == testExternalSubjectIssuer
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Nil(errResp)
	actors.AssertNotCalled(suite.T(), "GetActor", mock.Anything, testUserID)
}

// An actor_token's actor is passed to the builder with the category its lookup found, so the builder
// does not look the actor up again.
func (suite *TokenExchangeGrantHandlerTestSuite) TestHandleGrant_ActorCategoryPassedToBuilder() {
	actors, _ := suite.withLifespanMocks()
	req := suite.exchangeRequest(true)
	suite.mockTokenValidator.On("ValidateActorToken", mock.Anything, testActorToken, suite.oauthApp).
		Return(&tokenservice.SubjectTokenClaims{Sub: "actor-agent-id", Iss: testCustomIssuer}, nil)
	actors.On("GetActor", mock.Anything, testMappedSub).
		Return(&providers.Entity{ID: testMappedSub}, (*tidcommon.ServiceError)(nil))
	actors.On("GetActor", mock.Anything, "actor-agent-id").
		Return(&providers.Entity{ID: "actor-agent-id", Category: providers.EntityCategoryAgent},
			(*tidcommon.ServiceError)(nil))
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything,
		mock.MatchedBy(func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.ActorClaims != nil && ctx.ActorClaims.EntityID == "actor-agent-id" &&
				ctx.ActorClaims.EntityCategory == string(providers.EntityCategoryAgent)
		})).Return(exchangedToken(), nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
}
