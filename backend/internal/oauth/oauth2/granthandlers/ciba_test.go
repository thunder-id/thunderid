// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package granthandlers

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/attributecache"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/ciba"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/dpop"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	sharedrevocation "github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/tests/mocks/attributecachemock"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/sessionmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/cibamock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/tokenservicemock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcemock"
)

type CIBAGrantHandlerTestSuite struct {
	suite.Suite
	handler              GrantHandlerInterface
	mockCIBAService      *cibamock.CIBAServiceInterfaceMock
	mockTokenBuilder     *tokenservicemock.TokenBuilderInterfaceMock
	mockAttrCacheService *attributecachemock.AttributeCacheServiceInterfaceMock
	mockResource         *resourcemock.ResourceServiceInterfaceMock
	mockEnforcement      *revocationmock.EnforcementServiceInterfaceMock
	oauthApp             *providers.OAuthClient
	tokenReq             *model.TokenRequest
}

func TestCIBAGrantHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(CIBAGrantHandlerTestSuite))
}

func (suite *CIBAGrantHandlerTestSuite) SetupTest() {
	suite.mockCIBAService = cibamock.NewCIBAServiceInterfaceMock(suite.T())
	suite.mockTokenBuilder = tokenservicemock.NewTokenBuilderInterfaceMock(suite.T())
	suite.mockAttrCacheService = attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())
	suite.mockResource = resourcemock.NewResourceServiceInterfaceMock(suite.T())
	suite.mockEnforcement = revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	suite.handler = newCIBAGrantHandler(suite.mockCIBAService, suite.mockTokenBuilder,
		suite.mockAttrCacheService, suite.mockResource, nil, noAuthzDetails(), nil)
	suite.oauthApp = &providers.OAuthClient{
		ClientID: "client-1",
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"profile": {"name", "given_name", "family_name", "picture"},
			"email":   {"email", "email_verified"},
		},
	}
	suite.tokenReq = &model.TokenRequest{
		GrantType: string(providers.GrantTypeCIBA),
		ClientID:  "client-1",
		AuthReqID: "auth-req-1",
	}
}

func (suite *CIBAGrantHandlerTestSuite) pendingRecord() *ciba.CIBAAuthRequest {
	return &ciba.CIBAAuthRequest{
		AuthReqID:        "auth-req-1",
		ClientID:         "client-1",
		UserID:           "user-1",
		AuthorizedScopes: "openid profile",
		State:            ciba.CIBAStatePending,
		ExpiryTime:       time.Now().Add(2 * time.Minute),
	}
}

const testCIBAResourceURL = "https://api.example.com"

// boundAuthenticatedRecord returns an authenticated record bound to testCIBAResourceURL.
func (suite *CIBAGrantHandlerTestSuite) boundAuthenticatedRecord(scopes string) *ciba.CIBAAuthRequest {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthorizedScopes = scopes
	record.Resources = []string{testCIBAResourceURL}
	return record
}

// expectResourceServer stubs the stored-resource resolution for a bound record, with all permissions valid.
func (suite *CIBAGrantHandlerTestSuite) expectResourceServer() {
	suite.mockResource.EXPECT().GetResourceServerByIdentifier(mock.Anything, testCIBAResourceURL).
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: testCIBAResourceURL}, nil)
	suite.mockResource.EXPECT().ValidatePermissions(mock.Anything, "rs-1", mock.Anything).
		Return([]string{}, nil)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_Success() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)

	errResp := suite.handler.ValidateGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_WrongGrantType() {
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeRefreshToken), AuthReqID: "x"}
	errResp := suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorUnsupportedGrantType, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_MissingAuthReqID() {
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeCIBA)}
	errResp := suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidRequest, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_PublicClientRefused() {
	app := *suite.oauthApp
	app.PublicClient = true
	app.TokenEndpointAuthMethod = providers.TokenEndpointAuthMethodNone

	errResp := suite.handler.ValidateGrant(context.Background(), suite.tokenReq, &app)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidClient, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_RequestNotFound() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(nil, ciba.ErrCIBARequestNotFound)

	errResp := suite.handler.ValidateGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_ClientMismatch() {
	record := suite.pendingRecord()
	record.ClientID = "other-client"
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	errResp := suite.handler.ValidateGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_StoreError() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(nil, errors.New("db error"))

	errResp := suite.handler.ValidateGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Pending() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.mockCIBAService.EXPECT().UpdateLastPolled(mock.Anything, "auth-req-1",
		mock.AnythingOfType("time.Time")).Return(nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorAuthorizationPending, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_IntervalElapsedReturnsPending() {
	record := suite.pendingRecord()
	record.LastPolledAt = time.Now().Add(
		-time.Duration(constants.CIBADefaultIntervalSeconds+1) * time.Second)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockCIBAService.EXPECT().UpdateLastPolled(mock.Anything, "auth-req-1",
		mock.AnythingOfType("time.Time")).Return(nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorAuthorizationPending, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_SlowDown() {
	record := suite.pendingRecord()
	record.LastPolledAt = time.Now().Add(-1 * time.Second)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockCIBAService.EXPECT().UpdateLastPolled(mock.Anything, "auth-req-1",
		mock.AnythingOfType("time.Time")).Return(nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorSlowDown, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Expired() {
	record := suite.pendingRecord()
	record.ExpiryTime = time.Now().Add(-1 * time.Minute)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockCIBAService.EXPECT().UpdateState(mock.Anything, "auth-req-1", ciba.CIBAStateExpired).Return(nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorExpiredToken, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Denied() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateDenied
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorAccessDenied, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Failed() {
	// A server-side flow failure surfaces as server_error, which the token endpoint maps to HTTP 500.
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateFailed
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Consumed() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateConsumed
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_IssuesTokens() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AttributeCacheID = "cache-1"
	record.CompletedACR = "urn:acr:pwd"
	record.AuthTime = time.Now()
	record.SubjectID = "entity-1"
	record.SubjectCategory = string(providers.EntityCategoryUser)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockAttrCacheService.EXPECT().GetAttributeCache(mock.Anything, "cache-1").Return(
		&attributecache.AttributeCache{ID: "cache-1", Attributes: map[string]interface{}{"email": "a@b.c"}},
		nil)
	// The subject's resource ID and category recorded at the callback spare the builder a lookup.
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.Subject == "user-1" && ctx.ClientID == "client-1" &&
				ctx.GrantType == string(providers.GrantTypeCIBA) && ctx.SubjectEntityID == "entity-1" &&
				ctx.SubjectCategory == string(providers.EntityCategoryUser)
		})).Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer", ExpiresIn: 3600}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.IDTokenBuildContext) bool {
			return ctx.Subject == "user-1" && ctx.CompletedACR == "urn:acr:pwd"
		})).Return(&model.TokenDTO{Token: "id-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal("access-token", resp.AccessToken.Token)
	suite.Equal("id-token", resp.IDToken.Token)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_AccessTokenCarriesAuthTime() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthTime = time.Now().Add(-time.Minute)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool { return ctx.AuthTime == record.AuthTime.Unix() })).
		Return(&model.TokenDTO{Token: "access-token"}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "id-token"}, nil).Maybe()
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Require().Nil(errResp)
	suite.Equal("access-token", resp.AccessToken.Token)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_DeniedCarriesTheReason() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateDenied
	record.FailureDescription = "The requested authorization details were refused: over limit"
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	_, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorAccessDenied, errResp.Error)
	suite.Equal(record.FailureDescription, errResp.ErrorDescription)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_IssuesAuthorizationDetails() {
	granted := []providers.AuthorizationDetail{{Type: "payment_initiation", TypeID: "type-2", TypeVersion: 2,
		Value: json.RawMessage(`{"type":"payment_initiation","amount":35}`), Admitted: true}}
	modified := json.RawMessage(`[{"type":"payment_initiation","amount":20}]`)
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	handler := newCIBAGrantHandler(suite.mockCIBAService, suite.mockTokenBuilder, suite.mockAttrCacheService,
		suite.mockResource, nil, authzDetails, nil)
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthorizationDetails = granted
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	tokenReq := *suite.tokenReq
	tokenReq.AuthorizationDetails = `[{"type":"payment_initiation","amount":20}]`
	authzDetails.EXPECT().ModifyAuthorizationDetails(mock.Anything, granted,
		tokenReq.AuthorizationDetails).Return(modified, nil).Once()
	authzDetails.EXPECT().RefreshableAuthorizationDetails(mock.Anything, granted).Return(nil, nil).Once()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return string(ctx.AuthorizationDetails) == string(modified)
		})).Return(&model.TokenDTO{Token: "access-token", AuthorizationDetails: modified}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "id-token"}, nil).Maybe()
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := handler.HandleGrant(context.Background(), &tokenReq, suite.oauthApp)
	suite.Require().Nil(errResp)
	suite.Equal(modified, resp.AccessToken.AuthorizationDetails)
	suite.Nil(resp.RefreshableAuthorizationDetails, "a one-off detail is not renewed by the refresh token")
}

// A CIBA access token is sender-constrained to the key the client proved possession of when polling
// the token endpoint, so a stolen token cannot be replayed without the matching DPoP proof.
func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_BindsDPoPJkt() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == "test-jkt"
		})).Return(&model.TokenDTO{Token: "access-token", TokenType: "DPoP"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	ctx := dpop.WithJkt(context.Background(), "test-jkt")
	resp, errResp := suite.handler.HandleGrant(ctx, suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal("access-token", resp.AccessToken.Token)
}

// Without a verified DPoP proof the access token stays unbound, so non-DPoP clients are unaffected.
func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_NoProofLeavesTokenUnbound() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.DPoPJkt == ""
		})).Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal("access-token", resp.AccessToken.Token)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_CarriesTheTokenFamily() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	record.TokenFamilyID = testGrantTokenFamilyID
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return ctx.TokenFamilyID == testGrantTokenFamilyID
		})).Return(&model.TokenDTO{Token: "access-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_RevokedTokenFamilyIsRefused() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	record.TokenFamilyID = testGrantTokenFamilyID
	record.AuthTime = time.Now().Add(-time.Minute)

	resp, errResp := suite.pollAgainstDenyList(record, denyListLookup(revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{Type: revocation.CriterionTypeTokenFamily, Value: testGrantTokenFamilyID},
		Reason:    revocation.RevocationReasonSessionLogout,
		Cutoff:    record.AuthTime.Add(30 * time.Second),
	}))

	suite.Nil(resp)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_NoOpenIDSkipsIDToken() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).Return(
		&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal("access-token", resp.AccessToken.Token)
	suite.Empty(resp.IDToken.Token)
}

// An unbound OIDC-only CIBA access token uses the app's configured default audience for the aud
// claim instead of the client_id.
func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_UsesConfiguredDefaultAudience() {
	suite.oauthApp.Token = &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{DefaultAudience: "https://api.example.com"},
	}
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthorizedScopes = constants.ScopeOpenID
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			return len(ctx.Audiences) == 1 && ctx.Audiences[0] == "https://api.example.com"
		})).Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "id-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal("access-token", resp.AccessToken.Token)
}

// The act claim follows the authenticated client, not the grant: an agent polling the CIBA token
// endpoint always gets an OBO actor claim naming itself, while an application gets one only when it
// opts in through includeActClaim.
func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_ActorClaim() {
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
			suite.SetupTest()
			suite.oauthApp.ID = actAppID
			suite.oauthApp.EntityCategory = tc.entityCategory
			suite.oauthApp.IncludeActClaim = tc.includeActClaim

			record := suite.pendingRecord()
			record.State = ciba.CIBAStateAuthenticated
			record.AuthorizedScopes = constants.ScopeOpenID
			suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

			var capturedActor *tokenservice.SubjectTokenClaims
			suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
				func(ctx *tokenservice.AccessTokenBuildContext) bool {
					capturedActor = ctx.ActorClaims
					return ctx.GrantType == string(providers.GrantTypeCIBA)
				})).Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
			suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).
				Return(&model.TokenDTO{Token: "id-token"}, nil)
			suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

			resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
			suite.Nil(errResp)
			suite.NotNil(resp)

			if tc.expectActor {
				suite.Require().NotNil(capturedActor)
				suite.Equal(actAppID, capturedActor.Sub)
				suite.Empty(capturedActor.Iss)
			} else {
				suite.Nil(capturedActor)
			}
		})
	}
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_OneTimeUseRace() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).Return(
		&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(false, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_AttributeCacheError() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AttributeCacheID = "cache-1"
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockAttrCacheService.EXPECT().GetAttributeCache(mock.Anything, "cache-1").Return(nil,
		&tidcommon.ServiceError{Code: "AC-1"})

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_AccessTokenError() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).Return(nil,
		errors.New("build error"))

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_IDTokenError() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).Return(
		&model.TokenDTO{Token: "access-token"}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).Return(nil,
		errors.New("id token error"))

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_MarkConsumedError() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).Return(
		&model.TokenDTO{Token: "access-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(false,
		errors.New("db error"))

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_StoreError() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(nil, errors.New("db error"))

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_RequestNotFound() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(nil, ciba.ErrCIBARequestNotFound)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Pending_UpdateLastPolledFails_StillReturnsPending() {
	// UpdateLastPolled failure is logged but must not affect the pending/slow_down response.
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	suite.mockCIBAService.EXPECT().UpdateLastPolled(mock.Anything, "auth-req-1",
		mock.AnythingOfType("time.Time")).Return(errors.New("redis unavailable"))

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorAuthorizationPending, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_BoundTokenHasResourceAudience() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	var capturedCtx *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedCtx = ctx
			return true
		})).Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal([]string{testCIBAResourceURL}, capturedCtx.Audiences)
	suite.Equal([]string{"read"}, capturedCtx.Scopes)
	suite.Equal([]string{testCIBAResourceURL}, resp.AccessToken.OriginalAudiences)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_UnboundOIDCOnlyKeepsClientAudience() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	var capturedCtx *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedCtx = ctx
			return true
		})).Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer"}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).Return(
		&model.TokenDTO{Token: "id-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal([]string{"client-1"}, capturedCtx.Audiences)
	suite.Equal([]string{"client-1"}, resp.AccessToken.OriginalAudiences)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_UnboundWithPermissionScopesRejected() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthorizedScopes = "openid read"
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_PermissionScopesOutsideRSOmitted() {
	record := suite.boundAuthenticatedRecord("read write")
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockResource.EXPECT().GetResourceServerByIdentifier(mock.Anything, testCIBAResourceURL).
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: testCIBAResourceURL}, nil)
	suite.mockResource.EXPECT().ValidatePermissions(mock.Anything, "rs-1", mock.Anything).
		Return([]string{"write"}, nil)
	var capturedCtx *tokenservice.AccessTokenBuildContext
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool {
			capturedCtx = ctx
			return true
		})).Return(&model.TokenDTO{Token: "access-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(errResp)
	suite.NotNil(resp)
	suite.Equal([]string{"read"}, capturedCtx.Scopes)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_StoredResourceLookupFails() {
	record := suite.boundAuthenticatedRecord(testScopeRead)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockResource.EXPECT().GetResourceServerByIdentifier(mock.Anything, testCIBAResourceURL).
		Return(nil, &tidcommon.ServiceError{Code: "RS-5000", Type: tidcommon.ServerErrorType})

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
	suite.Nil(resp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_MatchingPollingResource() {
	record := suite.pendingRecord()
	record.Resources = []string{testCIBAResourceURL}
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeCIBA), ClientID: "client-1",
		AuthReqID: "auth-req-1", Resources: []string{testCIBAResourceURL}}

	suite.Nil(suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp))
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_MismatchedPollingResource() {
	record := suite.pendingRecord()
	record.Resources = []string{testCIBAResourceURL}
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeCIBA), ClientID: "client-1",
		AuthReqID: "auth-req-1", Resources: []string{"https://other.example.com"}}

	errResp := suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_PollingResourceOnUnbound() {
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(suite.pendingRecord(), nil)
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeCIBA), ClientID: "client-1",
		AuthReqID: "auth-req-1", Resources: []string{testCIBAResourceURL}}

	errResp := suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_DuplicatePollingResource() {
	record := suite.pendingRecord()
	record.Resources = []string{testCIBAResourceURL}
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeCIBA), ClientID: "client-1",
		AuthReqID: "auth-req-1", Resources: []string{testCIBAResourceURL, testCIBAResourceURL}}

	errResp := suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidTarget, errResp.Error)
}

func (suite *CIBAGrantHandlerTestSuite) TestValidateGrant_InvalidPollingResourceURI() {
	record := suite.pendingRecord()
	record.Resources = []string{testCIBAResourceURL}
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	req := &model.TokenRequest{GrantType: string(providers.GrantTypeCIBA), ClientID: "client-1",
		AuthReqID: "auth-req-1", Resources: []string{"/relative-path"}}

	errResp := suite.handler.ValidateGrant(context.Background(), req, suite.oauthApp)
	suite.NotNil(errResp)
	suite.Equal(constants.ErrorInvalidTarget, errResp.Error)
}

// The session id recorded at callback reaches the ID token and the grant response, so a CIBA client's
// ID token names the session like an authorization-code client's does.
func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_Authenticated_CarriesSessionID() {
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthTime = time.Now()
	record.SessionID = "sess-1"
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer", ExpiresIn: 3600}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.IDTokenBuildContext) bool { return ctx.SessionID == "sess-1" })).
		Return(&model.TokenDTO{Token: "id-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)

	suite.Nil(errResp)
	suite.Require().NotNil(resp)
	suite.Equal("sess-1", resp.SessionID)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_CapsTokensAtSessionDeadline() {
	deadline := time.Now().Add(30 * time.Minute).UTC()
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).Return(deadline, true, nil).Once()
	handler := newCIBAGrantHandler(suite.mockCIBAService, suite.mockTokenBuilder, suite.mockAttrCacheService,
		suite.mockResource, nil, noAuthzDetails(), sessions)
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthTime = time.Now()
	record.SessionID = testSessionID
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.MatchedBy(
		func(ctx *tokenservice.AccessTokenBuildContext) bool { return ctx.SessionDeadline.Equal(deadline) })).
		Return(&model.TokenDTO{Token: "access-token", TokenType: "Bearer", ExpiresIn: 1800}, nil)
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "id-token"}, nil)
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil)

	resp, errResp := handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)

	suite.Nil(errResp)
	suite.Require().NotNil(resp)
	suite.Equal(deadline, resp.SessionDeadline)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_EndedSessionRefusesTokens() {
	sessions := sessionmock.NewServiceMock(suite.T())
	sessions.EXPECT().AbsoluteDeadline(mock.Anything, testSessionID, mock.Anything).
		Return(time.Time{}, false, nil).Once()
	handler := newCIBAGrantHandler(suite.mockCIBAService, suite.mockTokenBuilder, suite.mockAttrCacheService,
		suite.mockResource, nil, noAuthzDetails(), sessions)
	record := suite.pendingRecord()
	record.State = ciba.CIBAStateAuthenticated
	record.AuthTime = time.Now()
	record.SessionID = testSessionID
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)

	resp, errResp := handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)

	suite.Nil(resp)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
}

// pollAgainstDenyList polls an authenticated record against an enforcing handler, echoing the minted scopes.
func (suite *CIBAGrantHandlerTestSuite) pollAgainstDenyList(record *ciba.CIBAAuthRequest,
	lookup func(context.Context, revocation.RevocationIdentity) error) (*model.TokenResponseDTO, *model.ErrorResponse) {
	suite.handler = newCIBAGrantHandler(suite.mockCIBAService, suite.mockTokenBuilder,
		suite.mockAttrCacheService, suite.mockResource, suite.mockEnforcement, noAuthzDetails(), nil)
	suite.mockCIBAService.EXPECT().GetByAuthReqID(mock.Anything, "auth-req-1").Return(record, nil)
	suite.expectResourceServer()
	suite.mockEnforcement.EXPECT().EnsureNotRevoked(mock.Anything, mock.Anything).RunAndReturn(lookup)
	suite.mockTokenBuilder.EXPECT().BuildAccessToken(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, ctx *tokenservice.AccessTokenBuildContext) (*model.TokenDTO, error) {
			return &model.TokenDTO{Token: "access-token", Scopes: ctx.Scopes}, nil
		}).Maybe()
	suite.mockTokenBuilder.EXPECT().BuildIDToken(mock.Anything, mock.Anything).
		Return(&model.TokenDTO{Token: "id-token"}, nil).Maybe()
	suite.mockCIBAService.EXPECT().MarkConsumed(mock.Anything, "auth-req-1").Return(true, nil).Maybe()

	return suite.handler.HandleGrant(context.Background(), suite.tokenReq, suite.oauthApp)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_ScopeRevokedAfterAuthenticationIsNotMinted() {
	record := suite.boundAuthenticatedRecord(oidcReadWriteScopes)
	record.AuthTime = time.Now().Add(-time.Minute)

	resp, errResp := suite.pollAgainstDenyList(record, denyListLookup(revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue("user-1", testCIBAResourceURL, "write"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: record.AuthTime.Add(30 * time.Second),
	}))

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read"}, resp.AccessToken.Scopes)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_EveryScopeRevokedAfterAuthenticationIsRefused() {
	record := suite.boundAuthenticatedRecord("read write")
	record.AuthTime = time.Now().Add(-time.Minute)
	revokedAfterAuthentication := func(scope string) revocation.CriteriaRevocation {
		return revocation.CriteriaRevocation{
			Criterion: revocation.Criterion{
				Type:  revocation.CriterionTypeEntityScope,
				Value: sharedrevocation.EntityScopeCriterionValue("user-1", testCIBAResourceURL, scope),
			},
			Reason: revocation.RevocationReasonRoleAssignmentRemoved,
			Cutoff: record.AuthTime.Add(30 * time.Second),
		}
	}

	resp, errResp := suite.pollAgainstDenyList(record,
		denyListLookup(revokedAfterAuthentication("read"), revokedAfterAuthentication("write")))

	suite.Nil(resp)
	suite.Equal(&model.ErrorResponse{
		Error: constants.ErrorInvalidGrant, ErrorDescription: "The authorization grant has been revoked"}, errResp)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
	suite.mockCIBAService.AssertNotCalled(suite.T(), "MarkConsumed", mock.Anything, mock.Anything)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_ScopeRevokedBeforeAuthorizationOnAReusedSessionIsMinted() {
	record := suite.boundAuthenticatedRecord(oidcReadWriteScopes)
	record.AuthTime = time.Now().Add(-time.Hour)
	record.AuthorizedAt = time.Now().Add(-time.Minute)

	resp, errResp := suite.pollAgainstDenyList(record, denyListLookup(revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue("user-1", testCIBAResourceURL, "write"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: time.Now().Add(-30 * time.Minute),
	}))

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read", "write"}, resp.AccessToken.Scopes)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_RecordWithoutAuthorizationTimeFallsBackToAuthTime() {
	record := suite.boundAuthenticatedRecord(oidcReadWriteScopes)
	record.AuthTime = time.Now().Add(-time.Hour)

	resp, errResp := suite.pollAgainstDenyList(record, denyListLookup(revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{
			Type:  revocation.CriterionTypeEntityScope,
			Value: sharedrevocation.EntityScopeCriterionValue("user-1", testCIBAResourceURL, "write"),
		},
		Reason: revocation.RevocationReasonRoleAssignmentRemoved,
		Cutoff: time.Now().Add(-30 * time.Minute),
	}))

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read"}, resp.AccessToken.Scopes)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_SubjectRevokedAfterAuthenticationIsRefused() {
	record := suite.boundAuthenticatedRecord(oidcReadWriteScopes)
	record.AuthTime = time.Now().Add(-time.Minute)

	resp, errResp := suite.pollAgainstDenyList(record, denyListLookup(revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: "user-1"},
		Reason:    revocation.RevocationReasonUserDeleted,
		Cutoff:    record.AuthTime.Add(30 * time.Second),
	}))

	suite.Nil(resp)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
	suite.mockCIBAService.AssertNotCalled(suite.T(), "MarkConsumed", mock.Anything, mock.Anything)
}

// pollIssuedIn polls an authenticated record whose sign-in recorded ouID against the given deny list.
func (suite *CIBAGrantHandlerTestSuite) pollIssuedIn(ouID string,
	rows ...revocation.CriteriaRevocation) (*model.TokenResponseDTO, *model.ErrorResponse) {
	record := suite.boundAuthenticatedRecord(oidcReadWriteScopes)
	record.AuthTime = time.Now().Add(-time.Minute)
	record.AttributeCacheID = testGrantAttributeCacheID
	suite.mockAttrCacheService.EXPECT().GetAttributeCache(mock.Anything, testGrantAttributeCacheID).Return(
		&attributecache.AttributeCache{ID: testGrantAttributeCacheID, Attributes: map[string]interface{}{"ouId": ouID}},
		nil)
	return suite.pollAgainstDenyList(record, denyListLookup(rows...))
}

// unsharedFromOUA is the row an unshare of testGrantSubject from ou-a writes.
func unsharedFromOUA() revocation.CriteriaRevocation {
	return revocation.CriteriaRevocation{
		Criterion: revocation.Criterion{Type: revocation.CriterionTypeSubjectOU,
			Value: sharedrevocation.SubjectOUCriterionValue(testGrantSubject, "ou-a")},
		Reason: revocation.RevocationReason("resource_unshared"),
		Cutoff: time.Now(),
	}
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_UserUnsharedFromTheRequestsUnitIsRefused() {
	resp, errResp := suite.pollIssuedIn("ou-a", unsharedFromOUA())

	suite.Nil(resp)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorInvalidGrant, errResp.Error)
	suite.mockCIBAService.AssertNotCalled(suite.T(), "MarkConsumed", mock.Anything, mock.Anything)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_UnsharingFromAnotherUnitLeavesTheRequest() {
	resp, errResp := suite.pollIssuedIn("ou-b", unsharedFromOUA())

	suite.Require().Nil(errResp)
	suite.Equal([]string{"openid", "read", "write"}, resp.AccessToken.Scopes)
}

func (suite *CIBAGrantHandlerTestSuite) TestHandleGrant_DenyListUnavailableIsRefused() {
	record := suite.boundAuthenticatedRecord(oidcReadWriteScopes)
	record.AuthTime = time.Now().Add(-time.Minute)

	resp, errResp := suite.pollAgainstDenyList(record, func(context.Context, revocation.RevocationIdentity) error {
		return revocation.ErrEnforcementUnavailable
	})

	suite.Nil(resp)
	suite.Require().NotNil(errResp)
	suite.Equal(constants.ErrorServerError, errResp.Error)
	suite.mockTokenBuilder.AssertNotCalled(suite.T(), "BuildAccessToken", mock.Anything, mock.Anything)
	suite.mockCIBAService.AssertNotCalled(suite.T(), "MarkConsumed", mock.Anything, mock.Anything)
}

func (suite *CIBAGrantHandlerTestSuite) TestIssuedScopesCompactAfterSnapshotChecks() {
	suite.mockResource.EXPECT().GetResourceServerByIdentifier(mock.Anything, testCIBAResourceURL).
		Return(&providers.ResourceServer{ID: "rs-1", Identifier: testCIBAResourceURL,
			HierarchicalPermissions: true, Delimiter: ":"}, nil)
	suite.mockResource.EXPECT().ValidatePermissions(mock.Anything, "rs-1", mock.Anything).
		Return([]string{}, nil)
	record := suite.boundAuthenticatedRecord("openid reservations reservations:create")
	_, scopes, errResp := suite.handler.(*cibaGrantHandler).resolveIssuedAudiencesAndScopes(
		context.Background(), record, suite.oauthApp, record.AuthorizedScopes, "")
	suite.Nil(errResp)
	suite.Equal([]string{"openid", "reservations"}, scopes)
	suite.Equal("openid reservations reservations:create", record.AuthorizedScopes)
}
