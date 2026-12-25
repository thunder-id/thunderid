// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/attributecache"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/attributecachemock"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
	"github.com/thunder-id/thunderid/tests/testhelpers"
)

// testUserID and testAudience are declared in tokenexchange_test.go
const testRefreshTokenUserID = "test-user-id"
const testRefreshTokenAudience = "test-audience"
const testRefreshTokenClientID = "test-client-id"
const testRS01URI = "https://rs01.example.com"
const testAppEntityID = "app-entity-id"
const testRS02URI = "https://rs02.example.com"

func boolPtr(b bool) *bool { return &b }

type RefreshTokenGrantHandlerTestSuite struct {
	testCfg oauthconfig.Config
	suite.Suite
	handler              *refreshTokenGrantHandler
	mockJWTService       *jwtmock.JWTServiceInterfaceMock
	mockTokenBuilder     *tokenservicemock.TokenBuilderInterfaceMock
	mockTokenValidator   *tokenservicemock.TokenValidatorInterfaceMock
	mockAttrCacheService *attributecachemock.AttributeCacheServiceInterfaceMock
	mockResourceService  *resourcemock.ResourceServiceInterfaceMock
	mockAuthzService     *authzmock.AuthorizationProviderMock
	mockActorProvider    *actorprovidermock.ActorProviderMock
	mockRefreshRevoker   *revocationmock.RefreshTokenRevokerInterfaceMock
	mockCriteriaRevoker  *revocationmock.CriteriaRevokerInterfaceMock
	mockOUService        *ouprovidermock.OrganizationUnitProviderMock
	oauthApp             *providers.OAuthClient
	validRefreshToken    string
	validClaims          map[string]interface{}
	testTokenReq         *model.TokenRequest
}

func TestRefreshTokenGrantHandlerSuite(t *testing.T) {
	suite.Run(t, new(RefreshTokenGrantHandlerTestSuite))
}

func (suite *RefreshTokenGrantHandlerTestSuite) SetupTest() {
	// Reset server runtime before initializing with test config
	config.ResetServerRuntime()

	// Initialize Runtime config with basic test config
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
		OAuth: config.OAuthConfig{
			RefreshToken: engineconfig.RefreshTokenConfig{
				ValidityPeriod: 86400,
				RenewOnGrant:   false,
			},
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.testCfg = testhelpers.OAuthConfig()
	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
	suite.mockTokenValidator = tokenservicemock.NewTokenValidatorInterfaceMock(suite.T())
	suite.mockAttrCacheService = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
	suite.mockResourceService = resourcemock.NewResourceServiceInterfaceMock(suite.T())
	suite.mockAuthzService = authzmock.NewAuthorizationProviderMock(suite.T())
	suite.mockActorProvider = actorprovidermock.NewActorProviderMock(suite.T())
	suite.mockRefreshRevoker = revocationmock.NewRefreshTokenRevokerInterfaceMock(suite.T())
	suite.mockCriteriaRevoker = revocationmock.NewCriteriaRevokerInterfaceMock(suite.T())
	suite.mockOUService = ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, mock.Anything).
		Return(func(_ context.Context, identifier string) *providers.ResourceServer {
			return &providers.ResourceServer{ID: identifier, Identifier: identifier}
		}, func(_ context.Context, _ string) *tidcommon.ServiceError {
			return nil
		}).Maybe()
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string{}, nil).Maybe()

	suite.installPermissiveAuthzStubs()

	suite.rebuildHandlerWithConfig()

	suite.oauthApp = &providers.OAuthClient{
		ClientID:                testRefreshTokenClientID,
		GrantTypes:              []providers.GrantType{providers.GrantTypeRefreshToken},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"profile": {"name", "given_name", "family_name", "picture"},
			"email":   {"email", "email_verified"},
		},
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					Attributes: []string{"email", "username"},
				},
			},
		},
	}

	suite.validRefreshToken = "valid.refresh.token"
	now := time.Now().Unix()
	suite.validClaims = map[string]interface{}{
		"iat":              float64(now - 3600),
		"exp":              float64(now + 86400),
		"client_id":        testRefreshTokenClientID,
		"grant_type":       "authorization_code",
		"scopes":           "read write",
		"access_token_sub": testRefreshTokenUserID,
		"access_token_aud": testRefreshTokenAudience,
	}

	suite.testTokenReq = &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
	}
}

// allowAllEvaluations authorizes every permission in the evaluation request.
func allowAllEvaluations(_ context.Context,
	request providers.AccessEvaluationsRequest) *providers.AccessEvaluationsResponse {
	evaluations := make([]providers.AccessEvaluationResponse, 0, len(request.Evaluations))
	for range request.Evaluations {
		evaluations = append(evaluations, providers.AccessEvaluationResponse{Decision: true})
	}
	return &providers.AccessEvaluationsResponse{Evaluations: evaluations}
}

// installPermissiveAuthzStubs defaults the subject to one that still exists, has had no credential
// change, and still holds every permission scope on the refresh token, so tests that are not about
// re-authorization or credential changes keep exercising the scopes they set up.
func (suite *RefreshTokenGrantHandlerTestSuite) installPermissiveAuthzStubs() {
	suite.mockActorProvider.On("GetActor", mock.Anything, mock.Anything).
		Return(func(_ context.Context, actorID string) *providers.Entity {
			return &providers.Entity{ID: actorID}
		}, nil).Maybe()
	suite.mockActorProvider.On("GetActorGroups", mock.Anything, mock.Anything).
		Return([]providers.EntityGroup{}, nil).Maybe()
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(allowAllEvaluations, nil).Maybe()
	suite.mockActorProvider.On("GetInboundClientByID", mock.Anything, mock.Anything).
		Return(&providers.InboundClient{}, nil).Maybe()
}

func (suite *RefreshTokenGrantHandlerTestSuite) rebuildHandlerWithConfig() {
	suite.handler = newRefreshTokenGrantHandler(
		suite.mockJWTService,
		suite.mockTokenBuilder,
		suite.mockTokenValidator,
		suite.mockAttrCacheService,
		suite.mockResourceService,
		suite.mockAuthzService,
		suite.mockActorProvider,
		suite.mockRefreshRevoker,
		suite.mockCriteriaRevoker, noAuthzDetails(), suite.mockOUService, nil,
		suite.testCfg,
	).(*refreshTokenGrantHandler)
}

func (suite *RefreshTokenGrantHandlerTestSuite) withAuthorizationDetails(details []providers.AuthorizationDetail) {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	authzDetails.EXPECT().RefreshableAuthorizationDetails(mock.Anything, details).
		Return(details, nil).Once()
	suite.withAuthorizationDetailService(authzDetails)
}

func (suite *RefreshTokenGrantHandlerTestSuite) withAuthorizationDetailService(
	authzDetails *authzdetailprovidermock.AuthorizationDetailProviderMock) {
	suite.handler = newRefreshTokenGrantHandler(
		suite.mockJWTService,
		suite.mockTokenBuilder,
		suite.mockTokenValidator,
		suite.mockAttrCacheService,
		suite.mockResourceService,
		suite.mockAuthzService,
		suite.mockActorProvider,
		suite.mockRefreshRevoker,
		suite.mockCriteriaRevoker, authzDetails, suite.mockOUService, nil,
		suite.testCfg,
	).(*refreshTokenGrantHandler)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestNewRefreshTokenGrantHandler() {
	handler := newRefreshTokenGrantHandler(suite.mockJWTService,
		suite.mockTokenBuilder,
		suite.mockTokenValidator,
		suite.mockAttrCacheService,
		suite.mockResourceService, suite.mockAuthzService,
		suite.mockActorProvider, suite.mockRefreshRevoker,
		suite.mockCriteriaRevoker, noAuthzDetails(), suite.mockOUService, nil, testhelpers.OAuthConfig())
	assert.NotNil(suite.T(), handler)
	assert.Implements(suite.T(), (*RefreshTokenGrantHandlerInterface)(nil), handler)
}

// A replayed (already-revoked) refresh token triggers a family revoke and is rejected as invalid_grant.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ReplayRevokesTokenFamily() {
	suite.testCfg.OAuth.Revocation.TokenFamily.OnRefreshReplay = boolPtr(true)
	suite.rebuildHandlerWithConfig()

	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"jti-old","tfid":"tfid-reuse"}`))
	reusedToken := "eyJhbGciOiJub25lIn0." + payload + ".sig"
	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testClientID,
		RefreshToken: reusedToken,
	}

	suite.mockTokenValidator.On("ValidateRefreshToken", mock.Anything, reusedToken).
		Return(nil, revocation.ErrTokenIDRevoked)
	suite.mockCriteriaRevoker.On("RevokeTokenFamily", mock.Anything, "tfid-reuse",
		revocation.RevocationReasonRefreshReplay).Return(nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	suite.mockCriteriaRevoker.AssertExpectations(suite.T())
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_CriteriaRevokedDoesNotRevokeTokenFamily() {
	suite.testCfg.OAuth.Revocation.TokenFamily.OnRefreshReplay = boolPtr(true)
	suite.rebuildHandlerWithConfig()

	payload := base64.RawURLEncoding.EncodeToString([]byte(
		`{"jti":"jti-current","tfid":"tfid-live","access_token_sub":"user-1",` +
			`"access_token_aud":"https://api.example.com","scope":"read"}`))
	narrowedToken := "eyJhbGciOiJub25lIn0." + payload + ".sig"
	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testClientID,
		RefreshToken: narrowedToken,
	}

	suite.mockTokenValidator.On("ValidateRefreshToken", mock.Anything, narrowedToken).
		Return(nil, revocation.ErrTokenRevoked)

	resp, errResp := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	suite.mockCriteriaRevoker.AssertNotCalled(suite.T(), "RevokeTokenFamily", mock.Anything, mock.Anything,
		mock.Anything)
}

// Validation is client-agnostic so introspection can reuse it, which puts the ownership check on the
// grant handler: a refresh token issued to another client is rejected as invalid_grant and no token
// is minted.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_TokenIssuedToAnotherClient_IsRejected() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  "another-client",
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
		}, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateGrant_Success() {
	err := suite.handler.ValidateGrant(context.Background(), suite.testTokenReq, suite.oauthApp)
	assert.Nil(suite.T(), err)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateGrant_InvalidGrantType() {
	tokenReq := &model.TokenRequest{
		GrantType:    "invalid_grant",
		ClientID:     testRefreshTokenClientID,
		RefreshToken: "token",
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorUnsupportedGrantType, err.Error)
	assert.Equal(suite.T(), "Unsupported grant type", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateGrant_MissingRefreshToken() {
	tokenReq := &model.TokenRequest{
		GrantType: string(providers.GrantTypeRefreshToken),
		ClientID:  testRefreshTokenClientID,
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, err.Error)
	assert.Equal(suite.T(), "Refresh token is required", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateGrant_MissingClientID() {
	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		RefreshToken: "token",
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidRequest, err.Error)
	assert.Equal(suite.T(), "Client ID is required", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_InvalidSignature() {
	// Mock token validator to return error (simulating signature verification failure)
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(nil, errors.New("public key not available"))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid refresh token", err.ErrorDescription)
}

// A revoked refresh token is rejected with invalid_grant. The validator enforces the RFC 7009 deny
// list and surfaces ErrTokenRevoked, which the grant handler maps to invalid_grant.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RevokedRefreshToken() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(nil, revocation.ErrTokenRevoked)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
}

// When the deny list cannot be consulted, the validator surfaces ErrEnforcementUnavailable and the
// refresh grant fails closed with server_error.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_EnforcementUnavailableFailsClosed() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(nil, revocation.ErrEnforcementUnavailable)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_Success() {
	// Mock token builder for refresh token generation
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.ClientID == testRefreshTokenClientID &&
				ctx.GrantType == "authorization_code" &&
				ctx.AccessTokenSubject == testRefreshTokenUserID &&
				ctx.TokenFamilyID == "tfid-issue-refresh" &&
				len(ctx.AccessTokenAudiences) == 1 && ctx.AccessTokenAudiences[0] == testRefreshTokenAudience
		})).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		TokenType: "",
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		Scopes:    []string{"read", "write"},
		ClientID:  testRefreshTokenClientID,
	}, nil)

	tokenResponse := &model.TokenResponseDTO{}

	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read", "write"}, nil, "", "", "tfid-issue-refresh", 0)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), tokenResponse.RefreshToken)
	assert.Equal(suite.T(), "new.refresh.token", tokenResponse.RefreshToken.Token)
	assert.Equal(suite.T(), "", tokenResponse.RefreshToken.TokenType)
	assert.Equal(suite.T(), int64(1234567890), tokenResponse.RefreshToken.IssuedAt)
	assert.Equal(suite.T(), int64(3600), tokenResponse.RefreshToken.ExpiresIn)
	assert.Equal(suite.T(), []string{"read", "write"}, tokenResponse.RefreshToken.Scopes)
	assert.Equal(suite.T(), testRefreshTokenClientID, tokenResponse.RefreshToken.ClientID)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_CarriesGrantedAuthorizationDetails() {
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return assert.ObjectsAreEqual(testPaymentDetails, ctx.AuthorizationDetails)
		})).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  int64(1234567890),
		ExpiresIn: 3600,
		ClientID:  testRefreshTokenClientID,
	}, nil)

	// The access token carries a modification of the grant; the refresh token keeps the whole grant.
	tokenResponse := &model.TokenResponseDTO{
		AccessToken:                     model.TokenDTO{AuthorizationDetails: json.RawMessage(`[]`)},
		RefreshableAuthorizationDetails: testPaymentDetails,
	}

	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), "new.refresh.token", tokenResponse.RefreshToken.Token)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_JWTGenerationError() {
	// Mock token builder to return error
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("JWT generation failed"))

	tokenResponse := &model.TokenResponseDTO{}

	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp, "", nil,
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to generate refresh token", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_WithEmptyTokenAttributes() {
	// Mock token builder with matcher that checks for empty sub and aud
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.AccessTokenSubject == "" && len(ctx.AccessTokenAudiences) == 0
		})).Return(&model.TokenDTO{
		Token:    "new.refresh.token",
		IssuedAt: int64(1234567890),
	}, nil)

	tokenResponse := &model.TokenResponseDTO{}

	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp, "", nil,
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.Nil(suite.T(), err)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_WithClaimsLocales() {
	// Mock token builder with matcher that checks claimsLocales is propagated
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.ClientID == testRefreshTokenClientID &&
				ctx.GrantType == "authorization_code" &&
				ctx.AccessTokenSubject == testRefreshTokenUserID &&
				len(ctx.AccessTokenAudiences) == 1 && ctx.AccessTokenAudiences[0] == testRefreshTokenAudience &&
				ctx.ClaimsLocales == "en-US fr-CA ja"
		})).Return(&model.TokenDTO{
		Token:         "new.refresh.token",
		IssuedAt:      int64(1234567890),
		ExpiresIn:     3600,
		ClaimsLocales: "en-US fr-CA ja",
	}, nil)

	tokenResponse := &model.TokenResponseDTO{}

	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read"}, nil, "en-US fr-CA ja", "", "", 0)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), tokenResponse.RefreshToken)
	assert.Equal(suite.T(), "en-US fr-CA ja", tokenResponse.RefreshToken.ClaimsLocales)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_AgentClientFreezesActorSub() {
	const actAppID = "act-entity-id"
	agentApp := &providers.OAuthClient{
		ID:                      actAppID,
		ClientID:                testRefreshTokenClientID,
		EntityCategory:          "agent",
		GrantTypes:              []providers.GrantType{providers.GrantTypeRefreshToken},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
	}

	var capturedActorSub string
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			capturedActorSub = ctx.ActorSub
			return true
		})).Return(&model.TokenDTO{
		Token:    "new.refresh.token",
		IssuedAt: int64(1234567890),
	}, nil)

	tokenResponse := &model.TokenResponseDTO{}
	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, agentApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), actAppID, capturedActorSub)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_AppClientWithoutFlagOmitsActorSub() {
	appApp := &providers.OAuthClient{
		ID:                      testAppEntityID,
		ClientID:                testRefreshTokenClientID,
		EntityCategory:          "app",
		IncludeActClaim:         false,
		GrantTypes:              []providers.GrantType{providers.GrantTypeRefreshToken},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
	}

	var capturedActorSub string
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			capturedActorSub = ctx.ActorSub
			return true
		})).Return(&model.TokenDTO{
		Token:    "new.refresh.token",
		IssuedAt: int64(1234567890),
	}, nil)

	tokenResponse := &model.TokenResponseDTO{}
	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, appApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.Nil(suite.T(), err)
	assert.Empty(suite.T(), capturedActorSub)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ReplaysActorSubFromStoredMarker() {
	const actAppID = "act-entity-id"
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
			ActorSub:         actAppID,
		}, nil)

	var capturedActor *tokenservice.SubjectTokenClaims
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedActor = ctx.ActorClaims
			return ctx.Subject == testRefreshTokenUserID
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.NotNil(suite.T(), capturedActor)
	assert.Equal(suite.T(), actAppID, capturedActor.Sub)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoActorSubMarker_OmitsActorEvenWhenFlagOn() {
	// Freeze-at-issuance: a refresh token issued without the marker must not gain an act claim
	// even if the client now opts into act claims.
	appWithFlagOn := &providers.OAuthClient{
		ID:                      testAppEntityID,
		ClientID:                testRefreshTokenClientID,
		EntityCategory:          "app",
		IncludeActClaim:         true,
		GrantTypes:              []providers.GrantType{providers.GrantTypeRefreshToken},
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
	}

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	var capturedActor *tokenservice.SubjectTokenClaims
	hadActor := false
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedActor = ctx.ActorClaims
			hadActor = true
			return ctx.Subject == testRefreshTokenUserID
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, appWithFlagOn)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.True(suite.T(), hadActor)
	assert.Nil(suite.T(), capturedActor)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_Success_WithRenewOnGrantDisabled() {
	// Mock successful refresh token validation
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testRefreshTokenUserID &&
				ctx.ClientID == testRefreshTokenClientID &&
				len(ctx.Scopes) == 1 && ctx.Scopes[0] == testScopeRead
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	assert.Equal(suite.T(), suite.validRefreshToken, response.RefreshToken.Token)
	assert.Equal(suite.T(), []string{"read", "write"}, response.RefreshToken.Scopes)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RenewRevokesConsumedRefreshToken() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.testCfg.OAuth.RefreshToken.RevokePreviousOnRenew = boolPtr(true)
	suite.rebuildHandlerWithConfig()

	consumedJTI := "consumed-rt-jti"
	exp := int64(suite.validClaims["exp"].(float64))
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			JTI:       consumedJTI,
			Exp:       exp,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600, Scopes: []string{"read"},
	}, nil)
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400, Scopes: []string{"read", "write"},
	}, nil)
	// Single-use: the consumed refresh token is revoked by its own jti and original expiry.
	suite.mockRefreshRevoker.
		On("RevokeRefreshToken", mock.Anything, consumedJTI, time.Unix(exp, 0).UTC()).
		Return(nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
	suite.mockRefreshRevoker.AssertCalled(suite.T(), "RevokeRefreshToken",
		mock.Anything, consumedJTI, time.Unix(exp, 0).UTC())
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ConcurrentRotationReplayRevokesTokenFamily() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.testCfg.OAuth.RefreshToken.RevokePreviousOnRenew = boolPtr(true)
	suite.testCfg.OAuth.Revocation.TokenFamily.OnRefreshReplay = boolPtr(true)
	suite.rebuildHandlerWithConfig()

	consumedJTI := "concurrent-refresh-jti"
	tokenFamilyID := "concurrent-refresh-family"
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"jti":"` + consumedJTI + `","tfid":"` + tokenFamilyID + `"}`))
	refreshToken := "eyJhbGciOiJub25lIn0." + payload + ".sig"
	req := *suite.testTokenReq
	req.RefreshToken = refreshToken
	exp := int64(suite.validClaims["exp"].(float64))
	suite.mockTokenValidator.On("ValidateRefreshToken", mock.Anything, refreshToken).Return(&tokenservice.RefreshTokenClaims{
		ClientID: testRefreshTokenClientID, Sub: testRefreshTokenUserID,
		Audiences: []string{testRefreshTokenAudience}, Scopes: []string{"read", "write"},
		GrantType: "authorization_code", Iat: int64(suite.validClaims["iat"].(float64)),
		JTI: consumedJTI, Exp: exp,
	}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "discarded.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600, Scopes: []string{"read"},
	}, nil)
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "discarded.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400, Scopes: []string{"read", "write"},
	}, nil)
	suite.mockRefreshRevoker.On("RevokeRefreshToken", mock.Anything, consumedJTI, time.Unix(exp, 0).UTC()).
		Return(revocation.ErrRefreshTokenAlreadyConsumed)
	suite.mockCriteriaRevoker.On("RevokeTokenFamily", mock.Anything, tokenFamilyID,
		revocation.RevocationReasonRefreshReplay).Return(nil)

	response, errResp := suite.handler.HandleGrant(context.Background(), &req, suite.oauthApp)

	assert.Nil(suite.T(), response, "a losing concurrent rotation must not return newly minted tokens")
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	suite.mockCriteriaRevoker.AssertExpectations(suite.T())
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RenewRevokeFailureFailsClosed() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.testCfg.OAuth.RefreshToken.RevokePreviousOnRenew = boolPtr(true)
	suite.rebuildHandlerWithConfig()

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			JTI:       "consumed-rt-jti",
			Exp:       int64(suite.validClaims["exp"].(float64)),
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600, Scopes: []string{"read"},
	}, nil)
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400, Scopes: []string{"read", "write"},
	}, nil)
	// The deny-list write fails; the rotation must fail closed rather than leave the old token usable.
	suite.mockRefreshRevoker.
		On("RevokeRefreshToken", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("runtime persistent database unavailable"))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RevokePreviousOnRenew_NilRefreshRevoker() {
	// When the token_revocation feature is disabled, refreshRevoker is nil even though
	// renew_on_grant/revoke_previous_on_renew are independently configured. The handler must
	// skip revocation rather than dereference the nil revoker.
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.testCfg.OAuth.RefreshToken.RevokePreviousOnRenew = boolPtr(true)
	suite.handler = newRefreshTokenGrantHandler(
		suite.mockJWTService,
		suite.mockTokenBuilder,
		suite.mockTokenValidator,
		suite.mockAttrCacheService,
		suite.mockResourceService,
		suite.mockAuthzService,
		suite.mockActorProvider,
		nil,
		nil,
		noAuthzDetails(),
		suite.mockOUService, nil,
		suite.testCfg,
	).(*refreshTokenGrantHandler)

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			JTI:       "consumed-rt-jti",
			Exp:       int64(suite.validClaims["exp"].(float64)),
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600, Scopes: []string{"read"},
	}, nil)
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400, Scopes: []string{"read", "write"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_Success_WithRenewOnGrantEnabled() {
	// Enable RenewOnGrant in config
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	// Mock successful refresh token validation
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:          "new.access.token",
		IssuedAt:       time.Now().Unix(),
		ExpiresIn:      3600,
		Scopes:         []string{"read"},
		UserAttributes: map[string]interface{}{"email": "test@example.com"},
	}, nil)

	// Mock successful refresh token generation
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.AccessTokenSubject == testRefreshTokenUserID &&
				len(ctx.AccessTokenAudiences) == 1 && ctx.AccessTokenAudiences[0] == testRefreshTokenAudience
		})).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 86400,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_CarriesAuthorizationDetailsForward() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	details := testPaymentDetails
	suite.withAuthorizationDetails(details)

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:             testRefreshTokenClientID,
			Sub:                  testRefreshTokenUserID,
			Audiences:            []string{testRefreshTokenAudience},
			Scopes:               []string{"read", "write"},
			GrantType:            "authorization_code",
			Iat:                  int64(suite.validClaims["iat"].(float64)),
			AuthorizationDetails: details,
		}, nil)

	var accessCtx *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			accessCtx = ctx
			return true
		})).Return(&model.TokenDTO{
		Token:                "new.access.token",
		IssuedAt:             time.Now().Unix(),
		ExpiresIn:            3600,
		Scopes:               []string{"read"},
		AuthorizationDetails: json.RawMessage(testPaymentValues),
	}, nil)

	var refreshCtx *tokenservice.RefreshTokenBuildContext
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			refreshCtx = ctx
			return true
		})).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 86400,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), testPaymentValues, string(accessCtx.AuthorizationDetails))
	assert.Equal(suite.T(), details, refreshCtx.AuthorizationDetails)
	assert.Equal(suite.T(), testPaymentValues, string(response.AccessToken.AuthorizationDetails))
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_GetAttributeCacheError() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	cacheErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "ACS-2001",
		Error: tidcommon.I18nMessage{
			Key:          "error.attributecache.internal_server_error",
			DefaultValue: "Internal server error",
		},
	}
	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return((*attributecache.AttributeCache)(nil), cacheErr).Once()

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to get user attributes from attribute cache", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_BuildAccessTokenError() {
	// Mock successful refresh token validation
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock failed access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to sign JWT"))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to generate access token", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_IssueRefreshTokenError() {
	// Enable RenewOnGrant in config
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	// Mock successful refresh token validation
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:          "new.access.token",
		IssuedAt:       time.Now().Unix(),
		ExpiresIn:      3600,
		Scopes:         []string{"read"},
		UserAttributes: map[string]interface{}{},
	}, nil)

	// Mock failed refresh token generation
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("refresh token generation failed"))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to generate refresh token", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ExtractIatClaimError() {
	// RenewOnGrant is disabled by default in SetupTest

	// Mock validator to return error when iat is missing (validation fails)
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(nil, errors.New("missing or invalid 'iat' claim"))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Invalid refresh token", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateAndApplyScopes_NoScopesRequested() {
	refreshTokenScopes := []string{"read", "write", "delete"}
	logger := log.GetLogger()

	result, errResp := suite.handler.validateAndApplyScopes(
		context.Background(), "", refreshTokenScopes, nil, ":", logger)

	assert.Nil(suite.T(), errResp)
	assert.Equal(suite.T(), refreshTokenScopes, result)
	assert.Len(suite.T(), result, 3)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateAndApplyScopes_RequestedScopesSubset() {
	refreshTokenScopes := []string{"read", "write", "delete"}
	logger := log.GetLogger()

	result, errResp := suite.handler.validateAndApplyScopes(
		context.Background(),
		"read write",
		refreshTokenScopes,
		nil,
		":",
		logger)

	assert.Nil(suite.T(), errResp)
	assert.Len(suite.T(), result, 2)
	assert.Contains(suite.T(), result, "read")
	assert.Contains(suite.T(), result, "write")
	assert.NotContains(suite.T(), result, "delete")
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateAndApplyScopes_SomeRequestedScopesNotInRefreshToken() {
	refreshTokenScopes := []string{"read", "write"}
	logger := log.GetLogger()

	result, errResp := suite.handler.validateAndApplyScopes(
		context.Background(),
		"read write delete admin",
		refreshTokenScopes,
		nil,
		":",
		logger)

	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidScope, errResp.Error)
	assert.Nil(suite.T(), result)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateAndApplyScopes_NoMatchingScopes() {
	refreshTokenScopes := []string{"read", "write"}
	logger := log.GetLogger()

	result, errResp := suite.handler.validateAndApplyScopes(
		context.Background(),
		"admin delete",
		refreshTokenScopes,
		nil,
		":",
		logger)

	assert.NotNil(suite.T(), errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidScope, errResp.Error)
	assert.Nil(suite.T(), result)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_IDTokenGenerated_WhenOpenIDScopePresent() {
	// Mock successful refresh token validation with openid scope
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"openid", "read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:          "new.access.token",
		IssuedAt:       time.Now().Unix(),
		ExpiresIn:      3600,
		Scopes:         []string{"openid", "read"},
		UserAttributes: map[string]interface{}{"email": "test@example.com"},
	}, nil)

	// Mock successful ID token generation
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.IDTokenBuildContext) bool {
			return ctx.Subject == testRefreshTokenUserID &&
				ctx.Audience == testRefreshTokenClientID &&
				len(ctx.Scopes) == 2 &&
				ctx.AuthTime == 0 // auth_time is not set during refresh (per OIDC spec)
		})).Return(&model.TokenDTO{
		Token:     "new.id.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"openid", "read"},
		ClientID:  testRefreshTokenClientID,
		Subject:   testRefreshTokenUserID,
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "openid read",
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	assert.Equal(suite.T(), "new.id.token", response.IDToken.Token)
	assert.Equal(suite.T(), testRefreshTokenUserID, response.IDToken.Subject)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoIDToken_WhenOpenIDScopeAbsent() {
	// Mock successful refresh token validation without openid scope
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == testRefreshTokenUserID &&
				ctx.ClientID == testRefreshTokenClientID &&
				len(ctx.Scopes) == 1 && ctx.Scopes[0] == testScopeRead
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	// ID token should be empty when openid scope is not present
	assert.Empty(suite.T(), response.IDToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_IDTokenGenerationError() {
	// Mock successful refresh token validation with openid scope
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"openid", "read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"openid", "read"},
	}, nil)

	// Mock failed ID token generation
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to generate ID token"))

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "openid read",
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to generate token", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoRenewOnGrant_ReusesExistingRefreshToken() {
	// RenewOnGrant is false by default in SetupTest.
	// iat = now-3600, refreshValidity = 86400 → refresh remaining ≈ 82800 s.
	// Access token ExpiresIn is 0 (< 82800), so the cache is extended to the refresh
	// token's remaining lifetime (~82800 s).

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
			Exp:              int64(suite.validClaims["iat"].(float64)) + 86400,
		}, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: map[string]interface{}{}},
			(*tidcommon.ServiceError)(nil)).Once()

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:    "new.access.token",
		IssuedAt: time.Now().Unix(),
		Scopes:   []string{"read"},
	}, nil)

	// TTL ≈ 82800 + buffer(60) = 82860; allow ±2 s for execution time between test setup and handler call.
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 })).
		Return((*tidcommon.ServiceError)(nil))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), suite.validRefreshToken, response.RefreshToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ExtendsCache_WhenAccessTokenOutlivesRefreshToken() {
	// iat = now-83000, refreshValidity = 86400 → refresh remaining = 3400 s.
	// Access token ExpiresIn = 7200 > 3400, so the cache must be extended to 7200 s.

	now := time.Now().Unix()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              now - 83000,
		}, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: map[string]interface{}{}},
			(*tidcommon.ServiceError)(nil)).Once()

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
	}, nil)

	// Access token expiry (now+7200) > refresh token expiry (now+3400) → TTL = 7200 + buffer(60) = 7260.
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID, 7260).
		Return((*tidcommon.ServiceError)(nil))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), suite.validRefreshToken, response.RefreshToken.Token)
	suite.mockAttrCacheService.AssertCalled(suite.T(), "ExtendAttributeCacheTTL", mock.Anything, testCacheID, 7260)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoRenewOnGrant_ExtendCacheTTLError() {
	// Same near-expiry scenario: access token outlives the refresh token, but
	// ExtendAttributeCacheTTL fails → handler returns a server error.

	now := time.Now().Unix()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              now - 83000,
		}, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: map[string]interface{}{}},
			(*tidcommon.ServiceError)(nil)).Once()

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  now,
		ExpiresIn: 7200,
		Scopes:    []string{"read"},
	}, nil)

	extendErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "ACS-2001",
		Error: tidcommon.I18nMessage{
			Key:          "error.attributecache.internal_server_error",
			DefaultValue: "Internal server error",
		},
	}
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID, 7260).
		Return(extendErr)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to extend attribute cache TTL", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RenewOnGrant_ExtendsAttributeCacheTTL() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
			Exp:              int64(suite.validClaims["iat"].(float64)) + 86400,
		}, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: map[string]interface{}{}},
			(*tidcommon.ServiceError)(nil)).Once()

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:          "new.access.token",
		IssuedAt:       time.Now().Unix(),
		ExpiresIn:      3600,
		Scopes:         []string{"read"},
		UserAttributes: map[string]interface{}{"aci": testCacheID},
	}, nil)

	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 86400,
		Scopes:    []string{"read"},
	}, nil)

	// The rotated token inherits the replaced token's expiry (iat+86400), so the cache is extended
	// to that expiry (~82800) + buffer(60), not to a fresh validity period.
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 })).
		Return((*tidcommon.ServiceError)(nil))

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
	suite.mockAttrCacheService.AssertCalled(suite.T(), "ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 }))
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RenewOnGrant_ExtendAttributeCacheTTLError() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
			Exp:              int64(suite.validClaims["iat"].(float64)) + 86400,
		}, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, Attributes: map[string]interface{}{}},
			(*tidcommon.ServiceError)(nil)).Once()

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:          "new.access.token",
		IssuedAt:       time.Now().Unix(),
		ExpiresIn:      3600,
		Scopes:         []string{"read"},
		UserAttributes: map[string]interface{}{"aci": testCacheID},
	}, nil)

	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 86400,
		Scopes:    []string{"read"},
	}, nil)

	extendErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "ACS-2001",
		Error: tidcommon.I18nMessage{
			Key:          "error.attributecache.internal_server_error",
			DefaultValue: "Internal server error",
		},
	}
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 })).
		Return(extendErr)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	assert.Equal(suite.T(), "Failed to extend attribute cache TTL", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ExtendsCache_EvenWhenCurrentTTLAlreadySufficient() {
	// extendCacheTTL does not currently inspect cacheEntry.TTLSeconds, so ExtendAttributeCacheTTL
	// is called unconditionally regardless of the current TTL (100000).

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{
			ID:         testCacheID,
			Attributes: map[string]interface{}{},
			TTLSeconds: 100000,
		}, (*tidcommon.ServiceError)(nil)).Once()

	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID, mock.Anything).
		Return((*tidcommon.ServiceError)(nil)).Once()

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	suite.mockAttrCacheService.AssertCalled(suite.T(), "ExtendAttributeCacheTTL",
		mock.Anything, testCacheID, mock.Anything)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestExtendCacheTTL_NilCacheEntry_NoOp() {
	result := suite.handler.extendCacheTTL(
		context.Background(), nil,
		time.Now().Unix()+82800, 3600, testCacheID, log.GetLogger(),
	)

	assert.Nil(suite.T(), result)
	suite.mockAttrCacheService.AssertNotCalled(suite.T(), "ExtendAttributeCacheTTL")
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestExtendCacheTTL_ExtendsRegardlessOfCurrentTTL() {
	// extendCacheTTL does not currently inspect cacheEntry.TTLSeconds (200000), so the extend
	// call is always made.
	cacheEntry := &attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 200000}

	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID, mock.Anything).
		Return((*tidcommon.ServiceError)(nil)).Once()

	result := suite.handler.extendCacheTTL(
		context.Background(), cacheEntry,
		time.Now().Unix()+82800, 3600, testCacheID, log.GetLogger(),
	)

	assert.Nil(suite.T(), result)
	suite.mockAttrCacheService.AssertCalled(suite.T(), "ExtendAttributeCacheTTL",
		mock.Anything, testCacheID, mock.Anything)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestExtendCacheTTL_RefreshOutlivesAccess_ExtendsToRefreshExpiry() {
	// refresh expiry is now+82800. accessExpiresIn=3600 < 82800.
	// desiredTTL ≈ 82800 + 60 = 82860 (±1 for clock drift).
	cacheEntry := &attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 0}

	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 })).
		Return((*tidcommon.ServiceError)(nil))

	result := suite.handler.extendCacheTTL(
		context.Background(), cacheEntry,
		time.Now().Unix()+82800, 3600, testCacheID, log.GetLogger(),
	)

	assert.Nil(suite.T(), result)
	suite.mockAttrCacheService.AssertCalled(suite.T(), "ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 }))
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestExtendCacheTTL_AccessOutlivesRefresh_ExtendsToAccessExpiry() {
	// refresh expiry is now+3400. accessExpiresIn=7200 > 3400.
	// desiredTTL = 7200 + 60 = 7260.
	cacheEntry := &attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 0}

	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID, 7260).
		Return((*tidcommon.ServiceError)(nil))

	result := suite.handler.extendCacheTTL(
		context.Background(), cacheEntry,
		time.Now().Unix()+3400, 7200, testCacheID, log.GetLogger(),
	)

	assert.Nil(suite.T(), result)
	suite.mockAttrCacheService.AssertCalled(suite.T(), "ExtendAttributeCacheTTL", mock.Anything, testCacheID, 7260)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestExtendCacheTTL_RotationDoesNotExtendBeyondInheritedExpiry() {
	// A rotated token inherits the replaced token's expiry, so the cache is extended to that expiry
	// (now+82800 → 82860) rather than to a fresh validity period (86460).
	cacheEntry := &attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 0}

	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID,
		mock.MatchedBy(func(ttl int) bool { return ttl >= 82858 && ttl <= 82862 })).
		Return((*tidcommon.ServiceError)(nil))

	result := suite.handler.extendCacheTTL(
		context.Background(), cacheEntry,
		time.Now().Unix()+82800, 3600, testCacheID, log.GetLogger(),
	)

	assert.Nil(suite.T(), result)
	suite.mockAttrCacheService.AssertNotCalled(suite.T(), "ExtendAttributeCacheTTL", mock.Anything, testCacheID, 86460)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestExtendCacheTTL_ExtendFails_ReturnsServerError() {
	cacheEntry := &attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 0}

	extendErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "ACS-2001",
		Error: tidcommon.I18nMessage{
			Key:          "error.attributecache.internal_server_error",
			DefaultValue: "Internal server error",
		},
	}
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, testCacheID, mock.Anything).
		Return(extendErr)

	result := suite.handler.extendCacheTTL(
		context.Background(), cacheEntry,
		time.Now().Unix()+3400, 7200, testCacheID, log.GetLogger(),
	)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.ErrorServerError, result.Error)
	assert.Equal(suite.T(), "Failed to extend attribute cache TTL", result.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_IDTokenWithRenewOnGrant() {
	// Enable RenewOnGrant in config
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	// Mock successful refresh token validation with openid scope
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"openid", "read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	// Mock successful access token generation
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:          "new.access.token",
		IssuedAt:       time.Now().Unix(),
		ExpiresIn:      3600,
		Scopes:         []string{"openid", "read"},
		UserAttributes: map[string]interface{}{"email": "test@example.com"},
	}, nil)

	// Mock successful ID token generation
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.IDTokenBuildContext) bool {
			return ctx.Subject == testRefreshTokenUserID &&
				ctx.Audience == testRefreshTokenClientID
		})).Return(&model.TokenDTO{
		Token:     "new.id.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"openid", "read"},
		ClientID:  testRefreshTokenClientID,
		Subject:   testRefreshTokenUserID,
	}, nil)

	// Mock successful refresh token generation
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 86400,
		Scopes:    []string{"openid", "read"},
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "openid read",
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	assert.Equal(suite.T(), "new.id.token", response.IDToken.Token)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
}

// ============================================================================
// §5 — resource parameter in refresh_token grant (RFC 8707 §2.1)
// ============================================================================

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateGrant_MalformedResourceURI_ReturnsInvalidTarget() {
	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Resources:    []string{"not-an-absolute-uri"},
	}

	err := suite.handler.ValidateGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_MatchingResource_ReusesBoundAudience() {
	// Refresh token is bound to a single audience (rs01); request resource=[rs01] matches → issued aud=[rs01].
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
		Resources:    []string{testRS01URI},
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DifferentResource_InvalidTarget() {
	// Refresh token is bound to rs01; request resource=[rs02] does not match → invalid_target.
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
		Resources:    []string{testRS02URI},
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
	assert.Equal(suite.T(), "Requested resource does not match the refresh token audience", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_MultipleResources_InvalidTarget() {
	// More than one resource parameter is not supported → invalid_target.
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
		Resources:    []string{testRS01URI, testRS02URI},
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
	assert.Equal(suite.T(), "Only a single resource parameter is supported", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoResourceParam_ReusesBoundAudience() {
	// No resource param → issued aud equals the single bound audience (rs01).
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NonSingleAudience_InvalidGrant() {
	// A refresh token that is not bound to exactly one audience is rejected as invalid_grant.
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI, testRS02URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "Refresh token is not bound to a single resource server", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_BoundResourceServerGone_InvalidTarget() {
	// The resource server bound to the refresh token no longer exists → invalid_target, before the
	// attribute cache is read, so a cache entry gone with it does not turn this into a server error.
	suite.mockResourceService.ExpectedCalls = nil
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, testRS01URI).
		Return((*providers.ResourceServer)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			Code: "RS-1001",
			Error: tidcommon.I18nMessage{
				Key:          "error.resource.not_found",
				DefaultValue: "Resource server not found",
			},
		})

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "cache-gone",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidTarget, err.Error)
	assert.Equal(suite.T(), "The resource server bound to the refresh token no longer exists", err.ErrorDescription)
	suite.mockAttrCacheService.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RenewOnGrant_PreservesSingleAudience() {
	// When renewRefreshToken=true, the new refresh token must carry the SAME single bound audience.
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	// The new refresh token carries the same single audience [rs01].
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return len(ctx.AccessTokenAudiences) == 1 && ctx.AccessTokenAudiences[0] == testRS01URI
		})).Return(&model.TokenDTO{
		Token:     "new.refresh.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 86400,
		Scopes:    []string{"read"},
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
		Resources:    []string{testRS01URI},
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ScopeDownscopedToBoundResourceServer() {
	// Refresh token bound to rs01 with scopes [read write]. ValidatePermissions reports "write"
	// as invalid for rs01, so the non-OIDC scope is downscoped and the access token carries only "read".
	suite.mockResourceService.ExpectedCalls = nil
	suite.mockResourceService.On("GetResourceServerByIdentifier", mock.Anything, testRS01URI).
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: testRS01URI}, nil)
	suite.mockResourceService.On("ValidatePermissions", mock.Anything, "rs-1", mock.Anything).
		Return([]string{"write"}, nil)

	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRS01URI},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: "",
			Iat:              int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == testRS01URI &&
				len(ctx.Scopes) == 1 && ctx.Scopes[0] == testScopeRead
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read write",
		Resources:    []string{testRS01URI},
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
}

const testRefreshTokenJkt = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I" // #nosec G101

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DPoPBoundRT_MissingProof_Rejected() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			DPoPJkt:   testRefreshTokenJkt,
		}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "DPoP proof required for this refresh token", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DPoPBoundRT_WrongKey_Rejected() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			DPoPJkt:   testRefreshTokenJkt,
		}, nil)

	ctx := dpop.WithJkt(context.Background(), "different-jkt")
	response, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
	assert.Equal(suite.T(), "DPoP proof key does not match refresh token binding", err.ErrorDescription)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DPoPBoundRT_ValidProof_AccessTokenBound() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			DPoPJkt:   testRefreshTokenJkt,
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == testRefreshTokenJkt
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		TokenType: constants.TokenTypeDPoP,
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testRefreshTokenJkt)
	response, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, response.AccessToken.TokenType)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_UnboundRT_NoProof_Succeeds() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == ""
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Empty(suite.T(), response.AccessToken.TokenType)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_UnboundRT_VoluntaryProof_AccessTokenBound() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == testRefreshTokenJkt
		})).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		TokenType: constants.TokenTypeDPoP,
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testRefreshTokenJkt)
	response, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, response.AccessToken.TokenType)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DPoPBoundRT_RenewOnGrant_RotatesJkt_PublicClient() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	suite.oauthApp.PublicClient = true
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			DPoPJkt:   testRefreshTokenJkt,
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
		TokenType: constants.TokenTypeDPoP,
	}, nil)

	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.DPoPJkt == testRefreshTokenJkt
		})).Return(&model.TokenDTO{
		Token:    "new.refresh.token",
		IssuedAt: time.Now().Unix(),
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testRefreshTokenJkt)
	response, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RenewOnGrant_ConfidentialClient_RTNotBound() {
	// Confidential clients never receive a bound refresh token, even when a DPoP
	// proof is presented at /token.
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()

	suite.oauthApp.PublicClient = false
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.DPoPJkt == ""
		})).Return(&model.TokenDTO{
		Token:    "new.refresh.token",
		IssuedAt: time.Now().Unix(),
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testRefreshTokenJkt)
	response, err := suite.handler.HandleGrant(ctx, suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_PublicClient_BindsJkt() {
	suite.oauthApp.PublicClient = true

	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.DPoPJkt == testRefreshTokenJkt
		})).Return(&model.TokenDTO{
		Token:    "rotated.refresh.token",
		IssuedAt: time.Now().Unix(),
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testRefreshTokenJkt)
	tokenResponse := &model.TokenResponseDTO{}

	err := suite.handler.IssueRefreshToken(ctx, tokenResponse, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.Nil(suite.T(), err)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_ConfidentialClient_DoesNotBindJkt() {
	suite.oauthApp.PublicClient = false

	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.DPoPJkt == ""
		})).Return(&model.TokenDTO{
		Token:    "rotated.refresh.token",
		IssuedAt: time.Now().Unix(),
	}, nil)

	ctx := dpop.WithJkt(context.Background(), testRefreshTokenJkt)
	tokenResponse := &model.TokenResponseDTO{}

	err := suite.handler.IssueRefreshToken(ctx, tokenResponse, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"read"}, nil, "", "", "", 0)

	assert.Nil(suite.T(), err)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// Resource-server binding error paths on refresh.

func (suite *RefreshTokenGrantHandlerTestSuite) refreshClaimsValid() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_BoundResourceServerLookupServerError() {
	suite.refreshClaimsValid()

	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRefreshTokenAudience).
		Return((*providers.ResourceServer)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "RES-5000",
		})
	suite.mockResourceService = rsvc
	suite.rebuildHandlerWithConfig()

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DownscopeValidationError() {
	suite.refreshClaimsValid()

	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRefreshTokenAudience).
		Return(&providers.ResourceServer{ID: testRefreshTokenAudience, Identifier: testRefreshTokenAudience}, nil)
	rsvc.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).
		Return([]string(nil), &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "RES-5001"})
	suite.mockResourceService = rsvc
	suite.rebuildHandlerWithConfig()

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// resetAuthzMocks replaces the permissive authorization stubs installed by SetupTest, so a test can
// assert on the evaluation itself rather than have the catch-all expectation shadow it.
func (suite *RefreshTokenGrantHandlerTestSuite) resetAuthzMocks() {
	suite.mockAuthzService = authzmock.NewAuthorizationProviderMock(suite.T())
	suite.mockActorProvider = actorprovidermock.NewActorProviderMock(suite.T())
	suite.mockActorProvider.On("GetActor", mock.Anything, mock.Anything).
		Return(func(_ context.Context, actorID string) *providers.Entity {
			return &providers.Entity{ID: actorID}
		}, nil).Maybe()
	suite.rebuildHandlerWithConfig()
}

// A permission scope the subject no longer holds is dropped from the refreshed access token, even
// though it is still carried by the refresh token from the original grant.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DropsScopesNoLongerAuthorized() {
	suite.resetAuthzMocks()
	suite.refreshClaimsValid()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	mockEvaluateAccessBatch(suite.mockAuthzService, testRefreshTokenUserID, "", testRefreshTokenAudience,
		[]string{"read", "write"}, []string{"read"})

	var grantedScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			grantedScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	response, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotNil(response)
	assert.Equal(suite.T(), []string{"read"}, grantedScopes)
	suite.mockAuthzService.AssertExpectations(suite.T())
}

// The rotated refresh token carries the narrowed scopes, so a revoked permission does not come back
// on the next refresh.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RotatedRefreshTokenCarriesNarrowedScopes() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.resetAuthzMocks()
	suite.refreshClaimsValid()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	mockEvaluateAccessBatch(suite.mockAuthzService, testRefreshTokenUserID, "", testRefreshTokenAudience,
		[]string{"read", "write"}, []string{"read"})

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)
	var refreshScopes []string
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			refreshScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{
		Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	response, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotNil(response)
	assert.Equal(suite.T(), []string{"read"}, refreshScopes)
}

// A refresh token that records the OU it was issued in is re-authorized there only, and its rotation keeps it.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ReauthorizesInTheIssuingOU() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.resetAuthzMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			OUID:      "ou-issued",
		}, nil)

	suite.oauthApp.ID = testAppEntityID
	suite.mockOUService.EXPECT().IsEligibleOU(mock.MatchedBy(func(ctx context.Context) bool {
		b, ok := authnprovidercm.SignInBoundaryFrom(ctx)
		return ok && b == authnprovidercm.SignInBoundary{
			OUID: "ou-issued", ApplicationID: testAppEntityID, EntityID: testRefreshTokenUserID}
	}), "ou-issued").Return(true, nil).Once()
	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(
		func(req providers.AccessEvaluationsRequest) bool {
			if len(req.Evaluations) != 2 {
				return false
			}
			for _, e := range req.Evaluations {
				if e.OUID != "ou-issued" {
					return false
				}
			}
			return true
		})).Return(allowAllEvaluations, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)
	var rotatedOUID string
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			rotatedOUID = ctx.OUID
			return true
		})).Return(&model.TokenDTO{
		Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	response, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotNil(response)
	assert.Equal(suite.T(), "ou-issued", rotatedOUID)
	suite.mockAuthzService.AssertExpectations(suite.T())
}

// issuedInOU makes the refresh token record the organization unit it was issued in.
func (suite *RefreshTokenGrantHandlerTestSuite) issuedInOU() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			OUID:      "ou-issued",
		}, nil)
}

// A subject who can no longer sign in to the organization unit the refresh token was issued in, such as one whose
// share into it was removed, gets no new tokens for it.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RefusedWhenTheSubjectLeftTheIssuingOU() {
	suite.issuedInOU()
	suite.mockOUService.EXPECT().IsEligibleOU(mock.Anything, "ou-issued").Return(false, nil).Once()

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Nil(response)
	suite.Require().NotNil(err)
	suite.Equal(constants.ErrorInvalidGrant, err.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_IssuingOUCheckFailureIsAServerError() {
	suite.issuedInOU()
	suite.mockOUService.EXPECT().IsEligibleOU(mock.Anything, "ou-issued").
		Return(false, &tidcommon.InternalServerError).Once()

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Nil(response)
	suite.Require().NotNil(err)
	suite.Equal(constants.ErrorServerError, err.Error)
}

// Permissions held through a group are evaluated, so the subject's transitive group memberships are
// resolved and passed to the authorization service.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_EvaluatesWithSubjectGroups() {
	suite.resetAuthzMocks()
	suite.refreshClaimsValid()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{{ID: "group-1"}, {ID: "group-2"}, {ID: ""}}, nil)

	var evaluatedGroupIDs []string
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(
		func(req providers.AccessEvaluationsRequest) bool {
			suite.Require().NotEmpty(req.Evaluations)
			evaluatedGroupIDs = req.Evaluations[0].Subject.GroupIDs
			return true
		})).Return(allowAllEvaluations, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	_, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), []string{"group-1", "group-2"}, evaluatedGroupIDs)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ReauthorizationCarriesGrantedAuthorizationDetails() {
	suite.resetAuthzMocks()
	value := `{"type":"payment_initiation","instructedAmount":{"amount":"10"}}`
	details := []providers.AuthorizationDetail{{Type: "payment_initiation", TypeID: "type-2", TypeVersion: 2,
		Value: json.RawMessage(value), Admitted: true}}
	suite.withAuthorizationDetails(details)
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:             testRefreshTokenClientID,
			Sub:                  testRefreshTokenUserID,
			Audiences:            []string{testRefreshTokenAudience},
			Scopes:               []string{"read", "write"},
			GrantType:            "authorization_code",
			Iat:                  int64(suite.validClaims["iat"].(float64)),
			AuthorizationDetails: details,
		}, nil)
	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)

	var captured providers.AccessEvaluationsRequest
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(
		func(req providers.AccessEvaluationsRequest) bool {
			captured = req
			return true
		})).Return(allowAllEvaluations, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	_, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotEmpty(captured.Evaluations)
	for _, evaluation := range captured.Evaluations {
		contextDetails, ok := evaluation.Context[providers.AccessEvaluationContextAuthorizationDetails]
		assert.True(suite.T(), ok)
		encoded, marshalErr := json.Marshal(contextDetails)
		assert.NoError(suite.T(), marshalErr)
		assert.Equal(suite.T(), "["+value+"]", string(encoded), "the policy sees the granted values only")
	}
}

// Details whose type was deleted, recreated or made one-off are dropped from both tokens.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_DropsDetailsNoLongerRenewable() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	details := testPaymentDetails
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	authzDetails.EXPECT().RefreshableAuthorizationDetails(mock.Anything, details).
		Return(nil, nil).Once()
	suite.withAuthorizationDetailService(authzDetails)
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:             testRefreshTokenClientID,
			Sub:                  testRefreshTokenUserID,
			Audiences:            []string{testRefreshTokenAudience},
			Scopes:               []string{"read", "write"},
			GrantType:            "authorization_code",
			Iat:                  int64(suite.validClaims["iat"].(float64)),
			AuthorizationDetails: details,
		}, nil)
	var accessCtx *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			accessCtx = ctx
			return true
		})).Return(&model.TokenDTO{Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600}, nil)
	var refreshCtx *tokenservice.RefreshTokenBuildContext
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			refreshCtx = ctx
			return true
		})).Return(&model.TokenDTO{Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400}, nil)

	_, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	suite.Require().Nil(err)
	assert.Empty(suite.T(), accessCtx.AuthorizationDetails)
	assert.Empty(suite.T(), refreshCtx.AuthorizationDetails)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ReauthorizationWithoutAuthorizationDetails() {
	suite.resetAuthzMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)

	var captured providers.AccessEvaluationsRequest
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(
		func(req providers.AccessEvaluationsRequest) bool {
			captured = req
			return true
		})).Return(allowAllEvaluations, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	_, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotEmpty(captured.Evaluations)
	for _, evaluation := range captured.Evaluations {
		_, ok := evaluation.Context[providers.AccessEvaluationContextAuthorizationDetails]
		assert.False(suite.T(), ok)
		assert.Nil(suite.T(), evaluation.Context)
	}
}

// The groups, roles and permissions a federated sign-in granted for the session only are cached with the
// user attributes, and count when the scopes are re-evaluated on refresh.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_EvaluatesWithSessionGrants() {
	suite.resetAuthzMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read", "write"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
			Exp:              int64(suite.validClaims["iat"].(float64)) + 86400,
		}, nil)
	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 1 << 30,
			Attributes: map[string]interface{}{},
			SessionGrants: &attributecache.SessionGrants{
				GroupIDs: []string{"session-group"},
				RoleIDs:  []string{"session-role"},
				Permissions: []providers.AuthorizationTarget{{
					Type: providers.AuthorizationTargetPermission, ResourceServerID: testRefreshTokenAudience,
					Permission: "write",
				}},
			},
		}, (*tidcommon.ServiceError)(nil)).Once()
	suite.mockAttrCacheService.On("ExtendAttributeCacheTTL", mock.Anything, mock.Anything, mock.Anything).
		Return((*tidcommon.ServiceError)(nil)).Maybe()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{{ID: "group-1"}}, nil)
	suite.mockActorProvider.On("GetTransitiveGroupAncestors", mock.Anything, "session-group").
		Return([]string{"session-parent"}, nil)
	var subject providers.Subject
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.MatchedBy(
		func(req providers.AccessEvaluationsRequest) bool {
			if len(req.Evaluations) != 2 || req.Evaluations[0].Permission.Name != testScopeRead ||
				req.Evaluations[1].Permission.Name != testScopeWrite {
				return false
			}
			subject = req.Evaluations[0].Subject
			return true
		})).Return(&providers.AccessEvaluationsResponse{Evaluations: []providers.AccessEvaluationResponse{
		{Decision: true}, {Decision: false},
	}}, nil).Once()

	var grantedScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			grantedScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	_, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), []string{"group-1", "session-group", "session-parent"}, subject.GroupIDs,
		"the session group's ancestors are resolved at refresh")
	assert.Equal(suite.T(), []string{"session-role"}, subject.RoleIDs)
	assert.Equal(suite.T(), []string{"read", "write"}, grantedScopes,
		"write is denied by the engine but granted by the cached mapped permission")
}

// A session group's ancestors that can't be resolved fail the refresh rather than drop scopes silently.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SessionGroupAncestorsUnavailable() {
	suite.resetAuthzMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:         testRefreshTokenClientID,
			Sub:              testRefreshTokenUserID,
			Audiences:        []string{testRefreshTokenAudience},
			Scopes:           []string{"read"},
			GrantType:        "authorization_code",
			AttributeCacheID: testCacheID,
			Iat:              int64(suite.validClaims["iat"].(float64)),
			Exp:              int64(suite.validClaims["iat"].(float64)) + 86400,
		}, nil)
	suite.mockAttrCacheService.On("GetAttributeCache", mock.Anything, testCacheID).
		Return(&attributecache.AttributeCache{ID: testCacheID, TTLSeconds: 1 << 30,
			Attributes:    map[string]interface{}{},
			SessionGrants: &attributecache.SessionGrants{GroupIDs: []string{"session-group"}},
		}, (*tidcommon.ServiceError)(nil)).Once()
	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	suite.mockActorProvider.On("GetTransitiveGroupAncestors", mock.Anything, "session-group").
		Return(nil, &tidcommon.InternalServerError)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	_, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
	suite.mockAuthzService.AssertNotCalled(suite.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// OIDC scopes are not permission scopes, so they survive even when the subject holds no permissions
// on the bound resource server.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_OIDCScopesSurviveDeauthorization() {
	suite.resetAuthzMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"openid", "read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	mockEvaluateAccessBatch(suite.mockAuthzService, testRefreshTokenUserID, "", testRefreshTokenAudience,
		[]string{"read"}, []string{})

	var grantedScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			grantedScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.id.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	response, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotNil(response)
	assert.Equal(suite.T(), []string{"openid"}, grantedScopes)
	assert.Equal(suite.T(), "new.id.token", response.IDToken.Token)
}

// A token bound to the client rather than a resource server carries no permission scopes, so there is
// nothing to re-evaluate and the authorization service is not called.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoReauthorizationWithoutResourceServer() {
	suite.resetAuthzMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenClientID},
			Scopes:    []string{"openid"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.id.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	_, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.mockAuthzService.AssertNotCalled(suite.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// The authorization decision cannot be skipped when it is unavailable: a failing evaluation must not
// fall back to the scopes frozen in the refresh token.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_AuthorizationFailureFailsClosed() {
	suite.resetAuthzMocks()
	suite.refreshClaimsValid()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "AUTHZ-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "authorization engine unavailable"},
		})

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// Group memberships feed the authorization decision, so failing to resolve them must fail closed too.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_GroupResolutionFailureFailsClosed() {
	suite.resetAuthzMocks()
	suite.refreshClaimsValid()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "ENTITY-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "group lookup failed"},
		})

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// resetActorMocks installs fresh authorization stubs without a catch-all GetActor, so a test can
// control what the credential-change check sees.
func (suite *RefreshTokenGrantHandlerTestSuite) resetActorMocks() {
	suite.mockAuthzService = authzmock.NewAuthorizationProviderMock(suite.T())
	suite.mockActorProvider = actorprovidermock.NewActorProviderMock(suite.T())
	suite.mockActorProvider.On("GetActorGroups", mock.Anything, mock.Anything).
		Return([]providers.EntityGroup{}, nil).Maybe()
	suite.mockAuthzService.On("EvaluateAccessBatch", mock.Anything, mock.Anything).
		Return(allowAllEvaluations, nil).Maybe()
	suite.rebuildHandlerWithConfig()
}

// entityMarkedAt returns an entity whose credential last changed at the given time.
func entityMarkedAt(id string, at time.Time) *providers.Entity {
	attrs, _ := json.Marshal(map[string]interface{}{
		authnprovidercm.SystemAttrCredentialUpdatedAt: at.UTC().Format(time.RFC3339),
	})
	return &providers.Entity{ID: id, SystemAttributes: attrs}
}

// A refresh token established before the user's password was reset is no longer honored.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RejectsTokenPredatingPasswordReset() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(entityMarkedAt(testRefreshTokenUserID, time.Now()), nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
}

// A token established after the reset is the one the user got by re-authenticating, so it stands.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_AllowsTokenIssuedAfterPasswordReset() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(entityMarkedAt(testRefreshTokenUserID, time.Now().Add(-2*time.Hour)), nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
}

// A client secret rotation invalidates the tokens issued to that client, not just the user's.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RejectsTokenPredatingClientSecretRotation() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	appWithID := *suite.oauthApp
	appWithID.ID = testAppEntityID
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(&providers.Entity{ID: testRefreshTokenUserID}, nil)
	suite.mockActorProvider.On("GetActor", mock.Anything, appWithID.ID).
		Return(entityMarkedAt(appWithID.ID, time.Now()), nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, &appWithID)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
}

// An application can map sub to a user attribute, so the token carries a value that is not an entity
// ID. Rejecting those would break every refresh for such an application, so the subject-derived checks
// are skipped instead.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SkipsChecksForMappedSubject() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "ACP-1002",
			Error: tidcommon.I18nMessage{DefaultValue: "Entity not found"},
		})
	suite.mockActorProvider.On("GetInboundClientByID", mock.Anything, mock.Anything).
		Return(&providers.InboundClient{
			SubjectAttribute: map[string]string{"employee": "external_id"},
		}, nil)
	suite.mockActorProvider.On("GetActor", mock.Anything, testAppEntityID).
		Return(&providers.Entity{ID: testAppEntityID}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	appWithID := *suite.oauthApp
	appWithID.ID = testAppEntityID
	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, &appWithID)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	suite.mockAuthzService.AssertNotCalled(suite.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// When the client maps no subject, the token can only have carried an entity ID, so a missing entity
// means the subject is gone and the grant dies with it.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RejectsWhenSubjectNoLongerExists() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "ACP-1002",
			Error: tidcommon.I18nMessage{DefaultValue: "Entity not found"},
		})
	suite.mockActorProvider.On("GetInboundClientByID", mock.Anything, mock.Anything).
		Return(&providers.InboundClient{}, nil)
	suite.mockActorProvider.On("GetActor", mock.Anything, testAppEntityID).
		Return(&providers.Entity{ID: testAppEntityID}, nil).Maybe()

	appWithID := *suite.oauthApp
	appWithID.ID = testAppEntityID
	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, &appWithID)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, err.Error)
}

// A failed lookup must not be read as "no credential change recorded".
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_CredentialLookupFailureFailsClosed() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "ACP-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "entity store unavailable"},
		})

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// A marker the server cannot read is a data fault, not a recorded change. The refresh proceeds
// rather than locking the entity out, so these cases must not reject.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_UnreadableCredentialMarkerAllowsRefresh() {
	for _, systemAttributes := range []string{
		`{"credentialUpdatedAt":"not-a-timestamp"}`,
		`{"credentialUpdatedAt":12345}`,
		`{"credentialUpdatedAt":""}`,
		`not json at all`,
	} {
		suite.resetActorMocks()
		suite.refreshClaimsValid()
		suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
			Return(&providers.Entity{
				ID:               testRefreshTokenUserID,
				SystemAttributes: json.RawMessage(systemAttributes),
			}, nil)
		suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
			Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
		}, nil).Once()

		response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

		assert.Nil(suite.T(), err, "unreadable marker %q must not reject the refresh", systemAttributes)
		assert.NotNil(suite.T(), response)
	}
}

// A subject entity without an ID cannot be an authorization subject. Evaluating one would authorize
// nothing and strip every permission scope, so the granted scopes are kept instead.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SkipsReauthorizationForSubjectWithoutID() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(&providers.Entity{}, nil)

	var grantedScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			grantedScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	req := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
	}
	_, err := suite.handler.HandleGrant(context.Background(), req, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), []string{"read", "write"}, grantedScopes, "scopes must be kept, not stripped")
	suite.mockAuthzService.AssertNotCalled(suite.T(), "EvaluateAccessBatch", mock.Anything, mock.Anything)
}

// Without an actor provider there is nothing to resolve the subject or the client against, so both
// subject-derived checks are skipped rather than failing the grant.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NoActorProviderSkipsSubjectChecks() {
	suite.handler = newRefreshTokenGrantHandler(
		suite.mockJWTService, suite.mockTokenBuilder, suite.mockTokenValidator,
		suite.mockAttrCacheService, suite.mockResourceService, nil, nil,
		suite.mockRefreshRevoker, suite.mockCriteriaRevoker, noAuthzDetails(), suite.mockOUService, nil, suite.testCfg,
	).(*refreshTokenGrantHandler)
	suite.refreshClaimsValid()
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
}

// A token with no subject has nothing to resolve, so the checks are skipped.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_EmptySubjectSkipsChecks() {
	suite.resetActorMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       "",
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	suite.mockActorProvider.AssertNotCalled(suite.T(), "GetActor", mock.Anything, mock.Anything)
}

// The client authenticated moments ago, so a failed client lookup is an outage rather than a deleted
// client. It must not be read as "no credential change recorded".
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_ClientLookupFailureFailsClosed() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	appWithID := *suite.oauthApp
	appWithID.ID = testAppEntityID
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(&providers.Entity{ID: testRefreshTokenUserID}, nil)
	suite.mockActorProvider.On("GetActor", mock.Anything, testAppEntityID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "ACP-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "entity store unavailable"},
		})

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, &appWithID)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// Deciding whether an unresolvable subject is a mapped value or a deleted entity depends on reading
// the client's mapping. A failed read cannot be resolved either way, so the grant fails closed.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SubjectMappingLookupFailureFailsClosed() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	appWithID := *suite.oauthApp
	appWithID.ID = testAppEntityID
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "ACP-1002",
			Error: tidcommon.I18nMessage{DefaultValue: "Entity not found"},
		})
	suite.mockActorProvider.On("GetInboundClientByID", mock.Anything, testAppEntityID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "ACP-5000",
			Error: tidcommon.I18nMessage{DefaultValue: "inbound client store unavailable"},
		})

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, &appWithID)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(err)
	assert.Equal(suite.T(), constants.ErrorServerError, err.Error)
}

// A client that cannot be identified cannot be shown to map nothing, so an unresolvable subject is
// skipped rather than rejected.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_UnidentifiableClientSkipsSubjectChecks() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "ACP-1002",
			Error: tidcommon.I18nMessage{DefaultValue: "Entity not found"},
		})
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	// suite.oauthApp carries no entity ID, so the mapping cannot be read.
	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
	suite.mockActorProvider.AssertNotCalled(suite.T(), "GetInboundClientByID", mock.Anything, mock.Anything)
}

// An entity carrying other system attributes but no marker has had no credential change recorded.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SystemAttributesWithoutMarkerAllowRefresh() {
	suite.resetActorMocks()
	suite.refreshClaimsValid()
	suite.mockActorProvider.On("GetActor", mock.Anything, testRefreshTokenUserID).
		Return(&providers.Entity{
			ID:               testRefreshTokenUserID,
			SystemAttributes: json.RawMessage(`{"name":"Some App","clientId":"abc"}`),
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
}

const (
	refreshSubjectEntityID = "user-entity-1"
	refreshCachedSubjectID = "user-entity-2"
)

// The entity resolved while verifying the refresh token is already in hand, so it is preferred over
// the cache entry and costs no further lookup.
func TestSetRefreshSubjectIdentity_PrefersTheResolvedEntity(t *testing.T) {
	tokenCtx := &tokenservice.AccessTokenBuildContext{}

	setRefreshSubjectIdentity(tokenCtx,
		&providers.Entity{ID: refreshSubjectEntityID, Category: providers.EntityCategoryUser},
		&attributecache.AttributeCache{
			SubjectID:       refreshCachedSubjectID,
			SubjectCategory: string(providers.EntityCategoryAgent),
		})

	assert.Equal(t, refreshSubjectEntityID, tokenCtx.SubjectEntityID)
	assert.Equal(t, string(providers.EntityCategoryUser), tokenCtx.SubjectCategory)
}

// A sub mapped to an attribute such as an email address resolves to no entity. The refresh token
// carries no resource ID, so the attribute cache entry written during login is the only server-side
// record of who the token is for.
func TestSetRefreshSubjectIdentity_FallsBackToTheAttributeCache(t *testing.T) {
	tokenCtx := &tokenservice.AccessTokenBuildContext{}

	setRefreshSubjectIdentity(tokenCtx, nil, &attributecache.AttributeCache{
		SubjectID:       refreshCachedSubjectID,
		SubjectCategory: string(providers.EntityCategoryUser),
	})

	assert.Equal(t, refreshCachedSubjectID, tokenCtx.SubjectEntityID)
	assert.Equal(t, string(providers.EntityCategoryUser), tokenCtx.SubjectCategory)
}

// An entry created before the identity was recorded, or one holding attributes for a subject that
// was never resolved, carries no id. Nothing is set, so the builder resolves sub itself.
func TestSetRefreshSubjectIdentity_CacheWithoutAnIdentityLeavesItToTheBuilder(t *testing.T) {
	tokenCtx := &tokenservice.AccessTokenBuildContext{}

	setRefreshSubjectIdentity(tokenCtx, nil, &attributecache.AttributeCache{
		Attributes: map[string]interface{}{"email": "someone@example.com"},
	})

	assert.Empty(t, tokenCtx.SubjectEntityID)
	assert.Empty(t, tokenCtx.SubjectCategory)
}

// An expired or absent cache entry, with no resolvable subject: the subject is genuinely unknown and
// the event omits it rather than reporting the possibly-mapped sub.
func TestSetRefreshSubjectIdentity_NoSourceAtAll(t *testing.T) {
	tokenCtx := &tokenservice.AccessTokenBuildContext{}

	setRefreshSubjectIdentity(tokenCtx, nil, nil)

	assert.Empty(t, tokenCtx.SubjectEntityID)
	assert.Empty(t, tokenCtx.SubjectCategory)
}

// The category is optional: an entry recorded without one still supplies the id, and the builder
// resolves only the category.
func TestSetRefreshSubjectIdentity_CacheIDWithoutCategory(t *testing.T) {
	tokenCtx := &tokenservice.AccessTokenBuildContext{}

	setRefreshSubjectIdentity(tokenCtx, nil,
		&attributecache.AttributeCache{SubjectID: refreshCachedSubjectID})

	assert.Equal(t, refreshCachedSubjectID, tokenCtx.SubjectEntityID)
	assert.Empty(t, tokenCtx.SubjectCategory)
}

// The sid restored from the refresh token reaches the refreshed ID token and the response.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_IDTokenCarriesSessionAndConsentIDs() {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"openid", "read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			SessionID: testSessionID,
			ConsentID: "consent-offline-123",
		}, nil)

	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"openid", "read"},
	}, nil)
	suite.mockTokenBuilder.On("BuildIDToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.IDTokenBuildContext) bool {
			return ctx.SessionID == testSessionID && ctx.ConsentID == "consent-offline-123"
		})).Return(&model.TokenDTO{Token: "new.id.token"}, nil)

	tokenReq := &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "openid read",
	}

	response, err := suite.handler.HandleGrant(context.Background(), tokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), "new.id.token", response.IDToken.Token)
	assert.Equal(suite.T(), testSessionID, response.SessionID)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// stubSessionRefreshToken sets up a valid refresh token issued under testSessionID, for a refresh that is
// rejected before any token is built.
func (suite *RefreshTokenGrantHandlerTestSuite) stubSessionRefreshToken() *model.TokenRequest {
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			SessionID: testSessionID,
		}, nil)
	return &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "read",
	}
}

// stubSessionRefresh sets up a successful refresh of a token issued under testSessionID.
func (suite *RefreshTokenGrantHandlerTestSuite) stubSessionRefresh() *model.TokenRequest {
	tokenRequest := suite.stubSessionRefreshToken()
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)
	return tokenRequest
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RecordsSessionActivity() {
	ssoSession := sessionmock.NewServiceMock(suite.T())
	ssoSession.EXPECT().AbsoluteDeadlineForApp(mock.Anything, testSessionID, mock.Anything, mock.Anything).
		Return(time.Time{}, true, nil).Once()
	ssoSession.EXPECT().RecordActivity(mock.Anything, testSessionID).Return(nil).Once()
	suite.handler.ssoSession = ssoSession

	response, err := suite.handler.HandleGrant(context.Background(), suite.stubSessionRefresh(), suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.NotNil(suite.T(), response)
}

// Recording activity is best-effort: a failure does not fail a refresh that otherwise succeeded.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SessionActivityFailureDoesNotFailRefresh() {
	ssoSession := sessionmock.NewServiceMock(suite.T())
	ssoSession.EXPECT().AbsoluteDeadlineForApp(mock.Anything, testSessionID, mock.Anything, mock.Anything).
		Return(time.Time{}, true, nil).Once()
	ssoSession.EXPECT().RecordActivity(mock.Anything, testSessionID).Return(errors.New("db down")).Once()
	suite.handler.ssoSession = ssoSession

	response, err := suite.handler.HandleGrant(context.Background(), suite.stubSessionRefresh(), suite.oauthApp)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_FailedRefreshDoesNotRecordSessionActivity() {
	ssoSession := sessionmock.NewServiceMock(suite.T())
	suite.handler.ssoSession = ssoSession
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(nil, errors.New("invalid token"))

	_, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.NotNil(suite.T(), err)
	ssoSession.AssertNotCalled(suite.T(), "RecordActivity", mock.Anything, mock.Anything)
}

// A refresh token issued under a session that has ended or expired, or that its client has left, is rejected
// like any other invalid refresh token, without recording activity or building tokens.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SessionNotLiveRejectsRefresh() {
	app := *suite.oauthApp
	app.ID = "app-1"
	ssoSession := sessionmock.NewServiceMock(suite.T())
	ssoSession.EXPECT().AbsoluteDeadlineForApp(mock.Anything, testSessionID, "app-1", mock.Anything).
		Return(time.Time{}, false, nil).Once()
	suite.handler.ssoSession = ssoSession

	response, errResp := suite.handler.HandleGrant(context.Background(), suite.stubSessionRefreshToken(), &app)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorInvalidGrant, errResp.Error)
	assert.Equal(suite.T(), "Invalid refresh token", errResp.ErrorDescription)
	ssoSession.AssertNotCalled(suite.T(), "RecordActivity", mock.Anything, mock.Anything)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// The session store being unreachable fails the refresh closed rather than issuing tokens unchecked.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_SessionCheckFailureFailsClosed() {
	ssoSession := sessionmock.NewServiceMock(suite.T())
	ssoSession.EXPECT().AbsoluteDeadlineForApp(mock.Anything, testSessionID, mock.Anything, mock.Anything).
		Return(time.Time{}, false, errors.New("db down")).Once()
	suite.handler.ssoSession = ssoSession

	response, errResp := suite.handler.HandleGrant(context.Background(), suite.stubSessionRefreshToken(),
		suite.oauthApp)

	assert.Nil(suite.T(), response)
	suite.Require().NotNil(errResp)
	assert.Equal(suite.T(), constants.ErrorServerError, errResp.Error)
	ssoSession.AssertNotCalled(suite.T(), "RecordActivity", mock.Anything, mock.Anything)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// A refresh token issued outside a session carries no sid, so there is no session to check.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RefreshTokenWithoutSessionSkipsCheck() {
	ssoSession := sessionmock.NewServiceMock(suite.T())
	ssoSession.EXPECT().RecordActivity(mock.Anything, "").Return(nil).Once()
	suite.handler.ssoSession = ssoSession
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.Anything).Return(&model.TokenDTO{
		Token:     "new.access.token",
		IssuedAt:  time.Now().Unix(),
		ExpiresIn: 3600,
		Scopes:    []string{"read"},
	}, nil)

	response, errResp := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), errResp)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	ssoSession.AssertNotCalled(suite.T(), "AbsoluteDeadlineForApp", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_CapsTokensAtSessionDeadline() {
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.testCfg.OAuth.RefreshToken.RevokePreviousOnRenew = boolPtr(false)
	suite.rebuildHandlerWithConfig()
	deadline := time.Now().Add(30 * time.Minute).UTC()
	ssoSession := sessionmock.NewServiceMock(suite.T())
	ssoSession.EXPECT().AbsoluteDeadlineForApp(mock.Anything, testSessionID, mock.Anything, mock.Anything).
		Return(deadline, true, nil).Once()
	ssoSession.EXPECT().RecordActivity(mock.Anything, testSessionID).Return(nil).Once()
	suite.handler.ssoSession = ssoSession
	tokenRequest := suite.stubSessionRefreshToken()
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool { return ctx.SessionDeadline.Equal(deadline) })).
		Return(&model.TokenDTO{Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 1800}, nil)
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool { return ctx.SessionDeadline.Equal(deadline) })).
		Return(&model.TokenDTO{Token: "new.refresh.token"}, nil)

	response, errResp := suite.handler.HandleGrant(context.Background(), tokenRequest, suite.oauthApp)

	suite.Require().Nil(errResp)
	assert.Equal(suite.T(), "new.access.token", response.AccessToken.Token)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_CarriesResponseSessionID() {
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool {
			return ctx.SessionID == testSessionID && ctx.TokenFamilyID == "tfid-1"
		})).Return(&model.TokenDTO{Token: "new.refresh.token"}, nil)

	tokenResponse := &model.TokenResponseDTO{SessionID: testSessionID}

	err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"openid"}, nil, "", "", "tfid-1", 0)

	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), "new.refresh.token", tokenResponse.RefreshToken.Token)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// The refresh token records the OU the grant was issued in: the one the response names, else the access token's
// ouId claim.
func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_StampsTheIssuingOU() {
	tests := []struct {
		name     string
		response *model.TokenResponseDTO
		wantOUID string
	}{
		{"named by the response", &model.TokenResponseDTO{OUID: "ou-response", AccessToken: model.TokenDTO{
			UserAttributes: map[string]interface{}{constants.ClaimOUID: "ou-claim"}}}, "ou-response"},
		{"from the access token's ouId claim", &model.TokenResponseDTO{AccessToken: model.TokenDTO{
			UserAttributes: map[string]interface{}{constants.ClaimOUID: "ou-claim"}}}, "ou-claim"},
		{"unknown", &model.TokenResponseDTO{}, ""},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
				func(ctx *tokenservice.RefreshTokenBuildContext) bool { return ctx.OUID == tt.wantOUID })).
				Return(&model.TokenDTO{Token: "new.refresh.token"}, nil)

			err := suite.handler.IssueRefreshToken(context.Background(), tt.response, suite.oauthApp,
				testRefreshTokenUserID, []string{testRefreshTokenAudience},
				"authorization_code", []string{"openid"}, nil, "", "", "tfid-1", 0)

			assert.Nil(suite.T(), err)
			suite.mockTokenBuilder.AssertExpectations(suite.T())
		})
	}
}

// A nil response is tolerated rather than panicking on the session id read.
func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_NilResponseDoesNotPanic() {
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool { return ctx.SessionID == "" })).
		Return(&model.TokenDTO{Token: "new.refresh.token"}, nil)

	err := suite.handler.IssueRefreshToken(context.Background(), nil, suite.oauthApp,
		testRefreshTokenUserID, []string{testRefreshTokenAudience},
		"authorization_code", []string{"openid"}, nil, "", "", "tfid-1", 0)

	assert.Nil(suite.T(), err)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

// A refreshed access token and the rotated refresh token keep the original auth_time.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_CarriesAuthTimeForward() {
	const authTime = int64(1700000000)
	suite.testCfg.OAuth.RefreshToken.RenewOnGrant = true
	suite.rebuildHandlerWithConfig()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"read", "write"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
			AuthTime:  authTime,
		}, nil)
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool { return ctx.AuthTime == authTime })).
		Return(&model.TokenDTO{
			Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600, AuthTime: authTime,
		}, nil)
	suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.RefreshTokenBuildContext) bool { return ctx.AuthTime == authTime })).
		Return(&model.TokenDTO{Token: "new.refresh.token", IssuedAt: time.Now().Unix(), ExpiresIn: 86400}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), suite.testTokenReq, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotNil(response)
	assert.Equal(suite.T(), "new.refresh.token", response.RefreshToken.Token)
	suite.mockTokenBuilder.AssertExpectations(suite.T())
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestIssueRefreshToken_StampsTheAccessTokenAuthTime() {
	tests := []struct {
		name     string
		authTime int64
	}{
		{"access token carries auth time", 1700000000},
		{"access token carries none", 0},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			suite.mockTokenBuilder.On("BuildRefreshToken", mock.Anything, mock.MatchedBy(
				func(ctx *tokenservice.RefreshTokenBuildContext) bool { return ctx.AuthTime == tt.authTime })).
				Return(&model.TokenDTO{Token: "new.refresh.token"}, nil)
			tokenResponse := &model.TokenResponseDTO{AccessToken: model.TokenDTO{AuthTime: tt.authTime}}

			err := suite.handler.IssueRefreshToken(context.Background(), tokenResponse, suite.oauthApp,
				testRefreshTokenUserID, []string{testRefreshTokenAudience},
				"authorization_code", []string{"openid"}, nil, "", "", "tfid-1", 0)

			assert.Nil(suite.T(), err)
			suite.mockTokenBuilder.AssertExpectations(suite.T())
		})
	}
}

// testPaymentDetails is a granted payment detail as the token path carries it.
var testPaymentDetails = []providers.AuthorizationDetail{{Type: "payment_initiation", TypeID: "type-2",
	TypeVersion: 2, Value: json.RawMessage(`{"type":"payment_initiation","id":"d1"}`), Admitted: true}}

// testPaymentValues is testPaymentDetails as tokens carry them.
const testPaymentValues = `[{"type":"payment_initiation","id":"d1"}]`

// A grant of a resource lets a refresh narrow to something beneath it, so a client asking for less
// than it holds is answered rather than refused.
func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_NarrowsToAScopeBeneathTheGrant() {
	suite.resetAuthzMocks()
	suite.mockTokenValidator.
		On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
		Return(&tokenservice.RefreshTokenClaims{
			ClientID:  testRefreshTokenClientID,
			Sub:       testRefreshTokenUserID,
			Audiences: []string{testRefreshTokenAudience},
			Scopes:    []string{"reservations"},
			GrantType: "authorization_code",
			Iat:       int64(suite.validClaims["iat"].(float64)),
		}, nil)

	rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
	rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRefreshTokenAudience).
		Return(&providers.ResourceServer{
			ID: testRefreshTokenAudience, Identifier: testRefreshTokenAudience, Delimiter: ":",
			HierarchicalPermissions: true,
		}, nil)
	rsvc.On("ValidatePermissions", mock.Anything, mock.Anything, mock.Anything).Return([]string{}, nil)
	suite.mockResourceService = rsvc
	suite.rebuildHandlerWithConfig()

	suite.mockActorProvider.On("GetActorGroups", mock.Anything, testRefreshTokenUserID).
		Return([]providers.EntityGroup{}, nil)
	mockEvaluateAccessBatch(suite.mockAuthzService, testRefreshTokenUserID, "", testRefreshTokenAudience,
		[]string{"reservations:view"}, []string{"reservations:view"})

	var grantedScopes []string
	suite.mockTokenBuilder.On("BuildAccessToken", mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			grantedScopes = ctx.Scopes
			return true
		})).Return(&model.TokenDTO{
		Token: "new.access.token", IssuedAt: time.Now().Unix(), ExpiresIn: 3600,
	}, nil)

	response, err := suite.handler.HandleGrant(context.Background(), &model.TokenRequest{
		GrantType:    string(providers.GrantTypeRefreshToken),
		ClientID:     testRefreshTokenClientID,
		RefreshToken: suite.validRefreshToken,
		Scope:        "reservations:view",
	}, suite.oauthApp)

	assert.Nil(suite.T(), err)
	suite.Require().NotNil(response)
	assert.Equal(suite.T(), []string{"reservations:view"}, grantedScopes)
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestHandleGrant_RefusesScopeExpansion() {
	for _, tc := range []struct {
		name         string
		granted      string
		requested    string
		hierarchical bool
	}{
		{"upward", "reservations:view", "reservations", true},
		{"exact matching", "reservations", "reservations:view", false},
	} {
		suite.Run(tc.name, func() {
			suite.resetAuthzMocks()
			suite.mockTokenValidator.
				On("ValidateRefreshToken", mock.Anything, suite.validRefreshToken).
				Return(&tokenservice.RefreshTokenClaims{
					ClientID: testRefreshTokenClientID, Sub: testRefreshTokenUserID,
					Audiences: []string{testRefreshTokenAudience}, Scopes: []string{tc.granted},
					GrantType: "authorization_code", Iat: int64(suite.validClaims["iat"].(float64)),
				}, nil).Once()
			rsvc := resourcemock.NewResourceServiceInterfaceMock(suite.T())
			rsvc.On("GetResourceServerByIdentifier", mock.Anything, testRefreshTokenAudience).
				Return(&providers.ResourceServer{
					ID: testRefreshTokenAudience, Identifier: testRefreshTokenAudience, Delimiter: ":",
					HierarchicalPermissions: tc.hierarchical,
				}, nil)
			suite.mockResourceService = rsvc
			suite.rebuildHandlerWithConfig()
			response, err := suite.handler.HandleGrant(context.Background(), &model.TokenRequest{
				GrantType: string(providers.GrantTypeRefreshToken), ClientID: testRefreshTokenClientID,
				RefreshToken: suite.validRefreshToken, Scope: tc.requested,
			}, suite.oauthApp)
			suite.Nil(response)
			suite.Require().NotNil(err)
			suite.Equal(constants.ErrorInvalidScope, err.Error)
		})
	}
}

func (suite *RefreshTokenGrantHandlerTestSuite) TestValidateAndApplyScopes_CustomOIDCBoundary() {
	claims := map[string][]string{"reservations:history": {"email"}}
	for _, tc := range []struct {
		name, requested string
		granted         []string
		invalid         bool
	}{
		{"unheld OIDC child", "reservations:history", []string{"reservations"}, true},
		{"explicit OIDC grant", "reservations:history", []string{"reservations", "reservations:history"}, false},
		{"permission narrowing", "reservations:view", []string{"reservations"}, false},
	} {
		suite.Run(tc.name, func() {
			scopes, errResp := suite.handler.validateAndApplyScopes(context.Background(),
				tc.requested, tc.granted, claims, ":", log.GetLogger())
			if tc.invalid {
				suite.Require().NotNil(errResp)
				suite.Equal(constants.ErrorInvalidScope, errResp.Error)
				suite.Nil(scopes)
			} else {
				suite.Require().Nil(errResp)
				suite.Equal([]string{tc.requested}, scopes)
			}
		})
	}
}
