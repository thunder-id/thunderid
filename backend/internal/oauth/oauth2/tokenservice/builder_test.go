// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	certmodel "github.com/thunder-id/thunderid/internal/cert"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/jwksresolver"
	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jwe"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/httpmock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwemock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
)

const (
	testAccessToken  = "test-access-token"  //nolint:gosec // Test token, not a real credential
	testRefreshToken = "test-refresh-token" //nolint:gosec // Test token, not a real credential
	testIDToken      = "test-id-token"      //nolint:gosec // Test token, not a real credential
	testUserName     = "John Doe"
	testAppID        = "app123"
	testCacheID      = "test-cache-id"
	testIDJAGAud     = "https://rs.example.com"
)

type TokenBuilderTestSuite struct {
	suite.Suite
	mockJWTService *jwtmock.JWTServiceInterfaceMock
	builder        *tokenBuilder
	oauthApp       *providers.OAuthClient
}

func TestTokenBuilderTestSuite(t *testing.T) {
	suite.Run(t, new(TokenBuilderTestSuite))
}

func (suite *TokenBuilderTestSuite) SetupTest() {
	// Initialize Runtime for tests
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://example.com",
			ValidityPeriod: 3600,
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.builder = &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{
				Issuer:         "https://example.com",
				ValidityPeriod: 3600,
			},
		},
		jwtService: suite.mockJWTService,
	}

	suite.oauthApp = &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					ValidityPeriod: 3600,
					Attributes:     []string{"name"}, // Configure user attributes for tests
				},
			},
		},
	}
}

func (suite *TokenBuilderTestSuite) TestNewTokenBuilder() {
	jwtService := jwtmock.NewJWTServiceInterfaceMock(suite.T())
	builder := newTokenBuilder(oauthconfig.Config{
		JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
	}, jwtService, nil, nil, nil, nil)

	assert.NotNil(suite.T(), builder)
	assert.Implements(suite.T(), (*TokenBuilderInterface)(nil), builder)
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_Basic() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read", "write"},
		SubjectAttributes: map[string]interface{}{"name": testUserName},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["scope"] == "read write" &&
				claims["client_id"] == "test-client" &&
				claims["grant_type"] == string(providers.GrantTypeAuthorizationCode) &&
				claims["name"] == testUserName
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.Token)
	assert.Equal(suite.T(), constants.TokenTypeBearer, result.TokenType)
	assert.Equal(suite.T(), expectedIat, result.IssuedAt)
	assert.Equal(suite.T(), int64(3600), result.ExpiresIn)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	assert.Equal(suite.T(), "test-client", result.ClientID)
	assert.Equal(suite.T(), map[string]interface{}{"name": testUserName}, result.UserAttributes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The authenticated client is the actor on the OBO grants, so its resource ID is reported without
// consulting the actor provider.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_CarriesActorSubOntoTokenDTO() {
	suite.oauthApp.ID = "agent-entity-1"
	ctx := &AccessTokenBuildContext{
		Subject:     "user123",
		Audiences:   []string{"app123"},
		ClientID:    "test-client",
		GrantType:   string(providers.GrantTypeAuthorizationCode),
		OAuthApp:    suite.oauthApp,
		ActorClaims: &SubjectTokenClaims{Sub: "agent-entity-1"},
	}

	suite.mockJWTService.On("GenerateJWTAt", mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "agent-entity-1", result.ActorSub)
	assert.True(suite.T(), result.Delegated)
}

// actorFor reads an actor written as sub, sub@issuer or sub#identity-provider.
func actorFor(actor string) *SubjectTokenClaims {
	if sub, iss, found := strings.Cut(actor, "@"); found {
		return &SubjectTokenClaims{Sub: sub, Iss: iss}
	}
	if sub, idp, found := strings.Cut(actor, "#"); found {
		return &SubjectTokenClaims{Sub: sub, SourceIDP: idp}
	}
	return &SubjectTokenClaims{Sub: actor}
}

// A token an agent obtains for a user carries, inside act, the owner claims the agent's own token selects, read
// from the agent as its own token reads them: never for another actor, and never owner_verified for a declarative
// agent.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ActCarriesTheActingAgentsOwnerClaims() {
	const verifiedOwner = `{"owner":{"id":"a@example.com","idType":"email","isLocal":false},` +
		`"attributeVerification":{"owner":{"verifiedAt":"2026-11-17T06:19:41Z"}}}`
	const unverifiedOwner = `{"owner":{"id":"a@example.com","idType":"email","isLocal":false}}`
	tests := []struct {
		name       string
		selected   []string
		actor      string
		readOnly   bool
		sysAttrs   string
		wantClaims map[string]interface{}
	}{
		{"verified owner", []string{"owner", "owner_verified"}, "agent-entity-1", false, verifiedOwner,
			map[string]interface{}{"owner": "a@example.com", "owner_verified": true}},
		{"unverified owner", []string{"owner_verified"}, "agent-entity-1", false, unverifiedOwner,
			map[string]interface{}{"owner_verified": false}},
		{"nothing selected", []string{"sub_type"}, "agent-entity-1", false, verifiedOwner,
			map[string]interface{}{}},
		{"another actor", []string{"owner", "owner_verified"}, "someone-else", false, verifiedOwner,
			map[string]interface{}{}},
		{"actor issued here", []string{"owner_verified"}, "agent-entity-1@https://example.com", false, verifiedOwner,
			map[string]interface{}{"owner_verified": true}},
		{"actor from another issuer", []string{"owner", "owner_verified"}, "agent-entity-1@https://other.example",
			false, verifiedOwner, map[string]interface{}{}},
		{"actor from an external identity provider", []string{"owner", "owner_verified"},
			"agent-entity-1#https://idp.example", false, verifiedOwner, map[string]interface{}{}},
		{"declarative agent", []string{"owner", "owner_verified"}, "agent-entity-1", true, unverifiedOwner,
			map[string]interface{}{"owner": "a@example.com"}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			actors := actorprovidermock.NewActorProviderMock(suite.T())
			actors.On("GetActor", mock.Anything, "agent-entity-1").Return(&providers.Entity{
				ID: "agent-entity-1", Category: providers.EntityCategoryAgent, IsReadOnly: tc.readOnly,
				SystemAttributes: []byte(tc.sysAttrs),
			}, (*tidcommon.ServiceError)(nil)).Maybe()
			actors.On("GetActor", mock.Anything, mock.Anything).
				Return((*providers.Entity)(nil), (*tidcommon.ServiceError)(nil)).Maybe()
			suite.builder.actorProvider = actors
			app := newOAuthAppForOwnAttributes(tc.selected)
			app.ID = "agent-entity-1"
			var act map[string]interface{}
			suite.mockJWTService.On("GenerateJWTAt", mock.Anything, "user123", mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					act, _ = args.Get(5).(map[string]interface{})["act"].(map[string]interface{})
				}).Return(testAccessToken, time.Now().Unix(), nil)

			_, err := suite.builder.BuildAccessToken(context.Background(), &AccessTokenBuildContext{
				Subject: "user123", Audiences: []string{"app123"}, ClientID: "test-client",
				GrantType: string(providers.GrantTypeAuthorizationCode), OAuthApp: app,
				ActorClaims: actorFor(tc.actor),
			})

			suite.Require().NoError(err)
			suite.Require().NotNil(act)
			for _, name := range []string{"owner", "owner_verified"} {
				want, wanted := tc.wantClaims[name]
				got, found := act[name]
				suite.Equal(wanted, found, name)
				suite.Equal(want, got, name)
			}
		})
	}
}

// An actor that resolves to no entity is withheld, but the issuance is still reported as delegated:
// the identifier is dropped, not the fact.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_UnresolvableActorIsWithheldButStaysDelegated() {
	ctx := &AccessTokenBuildContext{
		Subject:     "user123",
		Audiences:   []string{"app123"},
		ClientID:    "test-client",
		GrantType:   string(providers.GrantTypeTokenExchange),
		OAuthApp:    suite.oauthApp,
		ActorClaims: &SubjectTokenClaims{Sub: "svc@example.com"},
	}

	suite.mockJWTService.On("GenerateJWTAt", mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result.ActorSub)
	assert.True(suite.T(), result.Delegated)
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_NoActorClaimsLeavesActorSubEmpty() {
	ctx := &AccessTokenBuildContext{
		Subject:   "agent-entity-1",
		Audiences: []string{"app123"},
		ClientID:  "test-client",
		GrantType: string(providers.GrantTypeClientCredentials),
		OAuthApp:  suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt", mock.Anything, "agent-entity-1", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result.ActorSub)
	assert.False(suite.T(), result.Delegated)
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ClientAttributes_MergesOUAndOwnClaims() {
	ctx := &AccessTokenBuildContext{
		Subject:   "agent123",
		Audiences: []string{"agent123"},
		ClientID:  "test-client",
		Scopes:    []string{"read"},
		GrantType: string(providers.GrantTypeClientCredentials),
		OAuthApp:  suite.oauthApp,
		SubjectAttributes: map[string]interface{}{
			"ouId":          "ou-456",
			"ouName":        "Engineering",
			"ouHandle":      "eng",
			"modelProvider": "anthropic",
		},
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"agent123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["ouId"] == "ou-456" && claims["ouName"] == "Engineering" &&
				claims["ouHandle"] == "eng" && claims["modelProvider"] == "anthropic"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// clientCredentialsCtxWithCategory builds a client_credentials context for the given entity category,
// with sub_type selected as creation seeds it.
func (suite *TokenBuilderTestSuite) clientCredentialsCtxWithCategory(
	category providers.EntityCategory,
) *AccessTokenBuildContext {
	return suite.clientCredentialsCtxWithAttributes(category, []string{constants.ClaimSubType})
}

// clientCredentialsCtxWithAttributes builds a client_credentials context with the given category and
// client-token attribute selection.
func (suite *TokenBuilderTestSuite) clientCredentialsCtxWithAttributes(
	category providers.EntityCategory, clientAttributes []string,
) *AccessTokenBuildContext {
	oauthApp := *suite.oauthApp
	oauthApp.EntityCategory = category
	oauthApp.Token = &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			ClientConfig: &providers.AccessTokenSubConfig{Attributes: clientAttributes},
		},
	}

	return &AccessTokenBuildContext{
		Subject:   "entity123",
		Audiences: []string{"https://api.example.com"},
		ClientID:  "test-client",
		Scopes:    []string{"read"},
		GrantType: string(providers.GrantTypeClientCredentials),
		OAuthApp:  &oauthApp,
	}
}

// expectSubTypeClaim asserts the generated claims carry the expected sub_type value. An empty
// expectation asserts the claim is absent.
func (suite *TokenBuilderTestSuite) expectSubTypeClaim(expected string) {
	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			subType, ok := claims[constants.ClaimSubType]
			if expected == "" {
				return !ok
			}
			return ok && subType == expected
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)
}

// An agent's client_credentials token carries sub_type=agent, so it is distinguishable from an M2M
// application token of identical shape.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_Agent() {
	suite.expectSubTypeClaim(constants.SubTypeAgent)

	result, err := suite.builder.BuildAccessToken(context.Background(),
		suite.clientCredentialsCtxWithCategory(providers.EntityCategoryAgent))

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_App() {
	suite.expectSubTypeClaim(constants.SubTypeApp)

	result, err := suite.builder.BuildAccessToken(context.Background(),
		suite.clientCredentialsCtxWithCategory(providers.EntityCategoryApp))

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A category that is not a client identity class omits the claim rather than guessing.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_OmittedForNonClientCategory() {
	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(),
		suite.clientCredentialsCtxWithCategory(providers.EntityCategoryUser))

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_OmittedWhenCategoryUnset() {
	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(),
		suite.clientCredentialsCtxWithCategory(""))

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A client whose selection omits sub_type receives a token without it.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_OmittedWhenNotSelected() {
	for _, category := range []providers.EntityCategory{providers.EntityCategoryAgent, providers.EntityCategoryApp} {
		suite.Run(string(category), func() {
			suite.SetupTest()
			buildCtx := suite.clientCredentialsCtxWithAttributes(category, []string{constants.ClaimOUID})

			suite.expectSubTypeClaim("")

			result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

			assert.NoError(suite.T(), err)
			assert.NotNil(suite.T(), result)
			suite.mockJWTService.AssertExpectations(suite.T())
		})
	}
}

// A client with no client-token configuration predates the claim, so it is not restored at issuance.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_OmittedWithoutClientConfig() {
	buildCtx := suite.clientCredentialsCtxWithCategory(providers.EntityCategoryAgent)
	buildCtx.OAuthApp.Token = nil

	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The selection is read from the client sub-config, so a user-token setting cannot decide it.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_NotSelectedByUserConfigAttribute() {
	buildCtx := suite.clientCredentialsCtxWithAttributes(providers.EntityCategoryAgent, nil)
	buildCtx.OAuthApp.Token.AccessToken.UserConfig = &providers.AccessTokenSubConfig{
		Attributes: []string{constants.ClaimSubType},
	}

	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Only client_credentials makes the client the subject, so a user-subject token carries no sub_type.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_OmittedForUserSubjectGrant() {
	buildCtx := suite.clientCredentialsCtxWithCategory(providers.EntityCategoryAgent)
	buildCtx.GrantType = string(providers.GrantTypeAuthorizationCode)

	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Every builder-written claim must be immune to a configured attribute of the same name, whether it is
// written before the merge (scope, client_id, grant_type) or after it (act, cnf, idp, aci).
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_BuilderOwnedClaims_NotSuppliableByAttributes() {
	forged := "FORGED"
	attrs := map[string]interface{}{"email": "real@example.com"}
	for name := range builderOwnedClaimNames() {
		attrs[name] = forged
	}

	buildCtx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"https://api.example.com"},
		ClientID:          "real-client",
		Scopes:            []string{"read"},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
		SubjectAttributes: attrs,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			for name := range builderOwnedClaimNames() {
				if claims[name] == forged {
					return false
				}
			}
			// A non-reserved attribute still rides through untouched.
			return claims["email"] == "real@example.com"
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The scope write is conditional, so a scopeless token must still not carry an attribute-supplied one.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ScopelessToken_RejectsAttributeScope() {
	buildCtx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"https://api.example.com"},
		ClientID:          "real-client",
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
		SubjectAttributes: map[string]interface{}{"scope": "admin:everything"},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, present := claims["scope"]
			return !present
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The OU claims are deliberately not builder-owned, so they must still reach a user-subject token.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_OUClaims_StillDeliveredByAttributes() {
	buildCtx := &AccessTokenBuildContext{
		Subject:   "user123",
		Audiences: []string{"https://api.example.com"},
		ClientID:  "real-client",
		Scopes:    []string{"read"},
		GrantType: string(providers.GrantTypeAuthorizationCode),
		OAuthApp:  suite.oauthApp,
		SubjectAttributes: map[string]interface{}{
			constants.ClaimOUID:     "ou-1",
			constants.ClaimOUName:   "Engineering",
			constants.ClaimOUHandle: "eng",
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[constants.ClaimOUID] == "ou-1" &&
				claims[constants.ClaimOUName] == "Engineering" &&
				claims[constants.ClaimOUHandle] == "eng"
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Literals, not constants, so a rename of the emitted vocabulary fails here instead of passing.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_WireValues() {
	for category, expected := range map[providers.EntityCategory]string{
		providers.EntityCategoryAgent: "agent",
		providers.EntityCategoryApp:   "application",
	} {
		suite.Run(string(category), func() {
			suite.SetupTest()
			suite.expectSubTypeClaim(expected)

			_, err := suite.builder.BuildAccessToken(context.Background(),
				suite.clientCredentialsCtxWithCategory(category))

			assert.NoError(suite.T(), err)
			suite.mockJWTService.AssertExpectations(suite.T())
		})
	}
}

// With no OAuth client there is no identity class to state, so the claim is omitted.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_OmittedWithoutOAuthApp() {
	buildCtx := suite.clientCredentialsCtxWithCategory(providers.EntityCategoryAgent)
	buildCtx.OAuthApp = nil

	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// No configured attribute may introduce the claim on a grant that does not stamp it.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_StrippedFromUserSubjectToken() {
	buildCtx := suite.clientCredentialsCtxWithCategory(providers.EntityCategoryAgent)
	buildCtx.GrantType = string(providers.GrantTypeAuthorizationCode)
	buildCtx.SubjectAttributes = map[string]interface{}{constants.ClaimSubType: constants.SubTypeApp}

	suite.expectSubTypeClaim("")

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The claim is set after the merge, so an attribute of that name cannot make an agent an application.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_SubType_NotSpoofableByAttribute() {
	buildCtx := suite.clientCredentialsCtxWithCategory(providers.EntityCategoryAgent)
	buildCtx.SubjectAttributes = map[string]interface{}{constants.ClaimSubType: constants.SubTypeApp}

	suite.expectSubTypeClaim(constants.SubTypeAgent)

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A jwt-bearer-grant (ID-JAG) access token carries the source IdP issuer as the `idp` claim so
// downstream consumers can distinguish a federated principal from a local one.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_WithSourceIDP() {
	ctx := &AccessTokenBuildContext{
		Subject:           "ext-user-123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeJWTBearer),
		OAuthApp:          suite.oauthApp,
		SourceIDP:         "https://idp.example.com",
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"ext-user-123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[constants.ClaimIDP] == "https://idp.example.com"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_UserAttributes_EmbedsComputedOUClaims() {
	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"email", "ouId"}},
			},
		},
	}
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{"email": "a@b.com", "ouId": "ou-789"},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          oauthApp,
		ValidityPeriod:    oauthApp.UserAccessTokenConfig().ValidityPeriodOrZero(),
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["email"] == "a@b.com" && claims["ouId"] == "ou-789"
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The `idp` claim is only emitted when SourceIDP is set, so ordinary grants do not carry it.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_NoSourceIDPOmitsClaim() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasIDP := claims[constants.ClaimIDP]
			return !hasIDP
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_WithActorClaim() {
	actorClaims := &SubjectTokenClaims{
		Sub:            "actor123",
		Iss:            "https://actor-issuer.com",
		Aud:            nil,
		UserAttributes: map[string]interface{}{},
		NestedAct:      nil,
	}

	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeTokenExchange),
		OAuthApp:          suite.oauthApp,
		ActorClaims:       actorClaims,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			act, ok := claims["act"].(map[string]interface{})
			return ok && act["sub"] == "actor123" && act["iss"] == "https://actor-issuer.com"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_WithNestedActorClaim() {
	nestedActorClaims := &SubjectTokenClaims{
		Sub:            "nested-actor",
		Iss:            "https://nested-issuer.com",
		Aud:            nil,
		UserAttributes: map[string]interface{}{},
		NestedAct: map[string]interface{}{
			"sub": "original-actor",
		},
	}

	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeTokenExchange),
		OAuthApp:          suite.oauthApp,
		ActorClaims:       nestedActorClaims,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			act, ok := claims["act"].(map[string]interface{})
			return ok && act["sub"] == "nested-actor" && act["act"] != nil
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_EmptyScopes() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasScope := claims["scope"]
			return !hasScope
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_EmptyClientID() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasClientID := claims["client_id"]
			return !hasClientID
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_EmptyGrantType() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         "",
		OAuthApp:          suite.oauthApp,
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasGrantType := claims["grant_type"]
			return !hasGrantType
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_CustomValidityPeriod() {
	customOAuthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					ValidityPeriod: 7200,
				},
			},
		},
	}

	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          customOAuthApp,
		ValidityPeriod:    customOAuthApp.UserAccessTokenConfig().ValidityPeriodOrZero(),
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com", // Server-level issuer always used
		mock.Anything,
		int64(7200),
		mock.Anything, mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(7200), result.ExpiresIn)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Error_NilContext() {
	result, err := suite.builder.BuildAccessToken(context.Background(), nil)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "build context cannot be nil")
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Error_JWTGenerationFailed() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]interface{}{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("", int64(0), &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "JWT_GENERATION_FAILED",
		Error: tidcommon.I18nMessage{
			Key: "error.test.jwt_generation_failed", DefaultValue: "JWT generation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_generate_jwt_token", DefaultValue: "Failed to generate JWT token",
		},
	})

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to generate access token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_WithClaimsLocales() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"openid", "profile"},
		SubjectAttributes: map[string]interface{}{"name": testUserName},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
		ClaimsLocales:     "en-US fr-CA ja",
	}

	expectedToken := testAccessToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["scope"] == "openid profile" &&
				claims["client_id"] == "test-client" &&
				claims["grant_type"] == string(providers.GrantTypeAuthorizationCode) &&
				claims["name"] == testUserName &&
				claims["claims_locales"] == "en-US fr-CA ja"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.Token)
	assert.Equal(suite.T(), "en-US fr-CA ja", result.ClaimsLocales)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_WithDPoPJkt() {
	const testJkt = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"

	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]any{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
		DPoPJkt:           testJkt,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]any) bool {
			cnf, ok := claims["cnf"].(map[string]any)
			return ok && cnf["jkt"] == testJkt
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), constants.TokenTypeDPoP, result.TokenType)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_Success_WithoutDPoPJkt_BearerType() {
	ctx := &AccessTokenBuildContext{
		Subject:           "user123",
		Audiences:         []string{"app123"},
		ClientID:          "test-client",
		Scopes:            []string{"read"},
		SubjectAttributes: map[string]any{},
		GrantType:         string(providers.GrantTypeAuthorizationCode),
		OAuthApp:          suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]any) bool {
			_, hasCnf := claims["cnf"]
			return !hasCnf
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), constants.TokenTypeBearer, result.TokenType)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_Basic() {
	// Create OAuth app with user attributes configured
	oauthAppWithUserAttrs := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					ValidityPeriod: 3600,
					Attributes:     []string{"name"}, // Configure user attributes
				},
			},
		},
	}

	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read", "write"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     testCacheID,
		OAuthApp:             oauthAppWithUserAttrs,
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["scope"] == "read write" &&
				claims["access_token_sub"] == "user123" &&
				reflect.DeepEqual(claims["access_token_aud"], []string{testAppID}) &&
				claims["grant_type"] == string(providers.GrantTypeAuthorizationCode) &&
				claims["aci"] == testCacheID
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.Token)
	assert.Equal(suite.T(), expectedIat, result.IssuedAt)
	assert.Equal(suite.T(), int64(3600), result.ExpiresIn)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	assert.Equal(suite.T(), "test-client", result.ClientID)
	assert.Equal(suite.T(), []string{"https://example.com"}, result.Audiences)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_RotationInheritsExpiry() {
	// A rotated token inherits the expiry of the token it replaces, so its validity is the time
	// remaining on the grant rather than a fresh period.
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		ExpiresAt:            time.Now().Unix() + 1000,
	}
	var exp, validity int64
	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "test-client", "https://example.com",
		mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything,
	).Run(func(args mock.Arguments) {
		validity = args.Get(4).(int64)
		exp = args.Get(3).(time.Time).Unix() + validity
	}).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), ctx.ExpiresAt, exp)
	assert.Equal(suite.T(), validity, result.ExpiresIn)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_RotationPastExpiry_Errors() {
	// Once the inherited expiry has passed there is no lifetime left to grant, so rotation fails
	// rather than silently minting a fresh period.
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		ExpiresAt:            time.Now().Unix() - 1,
	}

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "reached its expiry")
	suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithDPoPJkt() {
	const testJkt = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"

	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		OAuthApp:             suite.oauthApp,
		DPoPJkt:              testJkt,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["dpop_jkt"] == testJkt
		}), mock.Anything, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithoutDPoPJkt() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		OAuthApp:             suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, has := claims["dpop_jkt"]
			return !has
		}), mock.Anything, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithActorSub() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		OAuthApp:             suite.oauthApp,
		ActorSub:             "act-entity-id",
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["act_sub"] == "act-entity-id"
		}), mock.Anything, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithoutUserAttributes() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     "",
		OAuthApp:             suite.oauthApp,
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasAttrCacheID := claims["aci"]
			return !hasAttrCacheID
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithNilOAuthApp() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     testCacheID,
		OAuthApp:             nil,
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["aci"] == testCacheID
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_EmptyScopes() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     "",
		OAuthApp:             suite.oauthApp,
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasScope := claims["scope"]
			return !hasScope
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithTokenConfig() {
	customOAuthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{},
		},
	}

	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     "",
		OAuthApp:             customOAuthApp,
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithNilAccessToken() {
	oauthAppWithNilAccessToken := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			// Token exists but AccessToken is nil
			AccessToken: nil,
		},
	}

	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     testCacheID,
		OAuthApp:             oauthAppWithNilAccessToken,
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["aci"] == testCacheID
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Error_NilContext() {
	result, err := suite.builder.BuildRefreshToken(context.Background(), nil)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "build context cannot be nil")
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Error_JWTGenerationFailed() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     "",
		OAuthApp:             suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("", int64(0), &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "JWT_GENERATION_FAILED",
		Error: tidcommon.I18nMessage{
			Key: "error.test.jwt_generation_failed", DefaultValue: "JWT generation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_generate_jwt_token", DefaultValue: "Failed to generate JWT token",
		},
	})

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to generate refresh token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_Success_WithClaimsLocales() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"openid", "profile"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		AttributeCacheID:     "",
		OAuthApp:             suite.oauthApp,
		ClaimsLocales:        "en-US fr-CA ja",
	}

	expectedToken := testRefreshToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["scope"] == "openid profile" &&
				claims["access_token_sub"] == "user123" &&
				reflect.DeepEqual(claims["access_token_aud"], []string{testAppID}) &&
				claims["grant_type"] == string(providers.GrantTypeAuthorizationCode) &&
				claims["access_token_claims_locales"] == "en-US fr-CA ja"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.Token)
	assert.Equal(suite.T(), "en-US fr-CA ja", result.ClaimsLocales)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// BuildIDToken Tests - Success Cases
// ============================================================================

// TestBuildIDToken_UsesConfiguredSigningAlg verifies that a client's configured ID token signing
// algorithm reaches the JWT service, and that an unconfigured client still signs with the
// server's preferred key (passed as an empty algorithm).
func (suite *TokenBuilderTestSuite) TestBuildIDToken_UsesConfiguredSigningAlg() {
	testCases := []struct {
		name        string
		idTokenCfg  *providers.IDTokenConfig
		expectedAlg string
	}{
		{
			name:        "ConfiguredAlgIsUsed",
			idTokenCfg:  &providers.IDTokenConfig{SigningAlg: "ES256"},
			expectedAlg: "ES256",
		},
		{
			name:        "NoTokenConfigFallsBackToServerDefault",
			idTokenCfg:  nil,
			expectedAlg: "",
		},
		{
			name:        "EmptyConfiguredAlgFallsBackToServerDefault",
			idTokenCfg:  &providers.IDTokenConfig{},
			expectedAlg: "",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			mockJWT := jwtmock.NewJWTServiceInterfaceMock(suite.T())
			builder := &tokenBuilder{jwtService: mockJWT, cfg: suite.builder.cfg}

			oauthApp := &providers.OAuthClient{ClientID: "app123"}
			if tc.idTokenCfg != nil {
				oauthApp.Token = &providers.OAuthTokenConfig{IDToken: tc.idTokenCfg}
			}

			mockJWT.EXPECT().GenerateJWTAt(
				mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
				mock.Anything, mock.Anything, tc.expectedAlg,
			).Return(testIDToken, time.Now().Unix(), nil).Once()

			result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
				Subject:  "user123",
				Audience: "app123",
				Scopes:   []string{"openid"},
				OAuthApp: oauthApp,
			})

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), testIDToken, result.Token)
		})
	}
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_Basic() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile"},
		UserAttributes: map[string]interface{}{"sub": "user123", "name": testUserName},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       suite.oauthApp,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// sub is passed as first arg to GenerateJWT, not in claims map
			return claims["auth_time"] == ctx.AuthTime
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.Token)
	assert.Equal(suite.T(), "", result.TokenType) // ID tokens are not bearer tokens
	assert.Equal(suite.T(), expectedIat, result.IssuedAt)
	assert.Equal(suite.T(), int64(3600), result.ExpiresIn)
	assert.Equal(suite.T(), []string{"openid", "profile"}, result.Scopes)
	assert.Equal(suite.T(), "app123", result.ClientID)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_WithNonce() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid"},
		UserAttributes: map[string]interface{}{"sub": "user123"},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       suite.oauthApp,
		Nonce:          "test-nonce-123",
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["nonce"] == "test-nonce-123"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_WithoutNonce() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid"},
		UserAttributes: map[string]interface{}{"sub": "user123"},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       suite.oauthApp,
		Nonce:          "",
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, exists := claims["nonce"]
			return !exists
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_NoAuthTime() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid"},
		UserAttributes: map[string]interface{}{"sub": "user123"},
		AuthTime:       0,
		OAuthApp:       suite.oauthApp,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasAuthTime := claims["auth_time"]
			return !hasAuthTime
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_WithScopeClaims() {
	oauthAppWithScopeClaims := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				UserAttributes: []string{"name", "email"},
			},
		},
		ScopeClaims: map[string][]string{
			"profile": {"name", "email"},
		},
	}

	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile"},
		UserAttributes: map[string]interface{}{"sub": "user123", "name": testUserName, "email": "john@example.com"},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       oauthAppWithScopeClaims,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["name"] == testUserName && claims["email"] == "john@example.com"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_WithStandardOIDCScopes() {
	oauthAppWithUserAttrs := &providers.OAuthClient{
		ClientID: "test-client",
		ScopeClaims: map[string][]string{
			"openid":  {"sub"},
			"profile": {"name"},
			"email":   {"email", "email_verified"},
		},
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				UserAttributes: []string{"name", "email"},
			},
		},
	}

	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile", "email"}, // Added email scope
		UserAttributes: map[string]interface{}{"sub": "user123", "name": testUserName, "email": "john@example.com"},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       oauthAppWithUserAttrs,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			// Check that both name (from profile scope) and email (from email scope) are present
			return claims["name"] == testUserName && claims["email"] == "john@example.com"
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_NoUserAttributes() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid"},
		UserAttributes: nil,
		AuthTime:       time.Now().Unix(),
		OAuthApp:       suite.oauthApp,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["auth_time"] == ctx.AuthTime
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_EmptyUserAttributes() {
	oauthAppWithEmptyUserAttrs := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				UserAttributes: []string{},
			},
		},
	}

	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile"},
		UserAttributes: map[string]interface{}{"name": testUserName},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       oauthAppWithEmptyUserAttrs,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasName := claims["name"]
			return claims["auth_time"] == ctx.AuthTime &&
				!hasName // Should not include name if not in UserAttributes config
		}), mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_CustomValidityPeriod() {
	oauthAppWithCustomValidity := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 7200,
			},
		},
	}

	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid"},
		UserAttributes: map[string]interface{}{"sub": "user123"},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       oauthAppWithCustomValidity,
	}

	expectedToken := testIDToken
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(7200),
		mock.Anything, mock.Anything, mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(7200), result.ExpiresIn)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_NeverIncludesActClaim() {
	oauthAppOptedIntoActor := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				UserAttributes: []string{"name", "email"},
			},
		},
		ScopeClaims: map[string][]string{
			"profile": {"name", "email"},
		},
	}

	ctx := &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "app123",
		Scopes:   []string{"openid", "profile"},
		UserAttributes: map[string]interface{}{
			"sub":   "user123",
			"name":  testUserName,
			"email": "john@example.com",
		},
		AuthTime: time.Now().Unix(),
		OAuthApp: oauthAppOptedIntoActor,
	}

	var capturedClaims map[string]interface{}
	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			capturedClaims = claims
			return true
		}), mock.Anything, mock.Anything,
	).Return(testIDToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	_, hasAct := capturedClaims["act"]
	assert.False(suite.T(), hasAct, "ID token claims must never include the act actor claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Error_NilContext() {
	result, err := suite.builder.BuildIDToken(context.Background(), nil)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "build context cannot be nil")
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_Error_JWTGenerationFailed() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid"},
		UserAttributes: map[string]interface{}{"sub": "user123"},
		AuthTime:       time.Now().Unix(),
		OAuthApp:       suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("", int64(0), &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "JWT_GENERATION_FAILED",
		Error: tidcommon.I18nMessage{
			Key: "error.test.jwt_generation_failed", DefaultValue: "JWT generation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_generate_jwt_token", DefaultValue: "Failed to generate JWT token",
		},
	})

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to generate ID token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// BuildIDToken — JWE encryption tests
// ============================================================================

const testJWKSURIForBuilder = "https://rp.example.com/jwks" //nolint:gosec // test URI

// TestBuildIDToken_Success_WithEncryption_InlineJWKS verifies that BuildIDToken produces a JWE
// (5 dot-separated parts) when id_token encryption is configured with an inline JWKS cert.
// It also asserts that the payload passed to Encrypt is the signed JWS (3 dot-separated parts)
// and that the alg/enc/cty values are forwarded correctly.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_WithEncryption_InlineJWKS() {
	privateKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	pubJWKS := testRSAPublicKeyToJWKS(&privateKey.PublicKey, "enc")

	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())
	const signedJWS = "header.payload.signature"
	const encryptedJWE = "a.b.c.d.e"

	mockJWE.On("Encrypt",
		mock.Anything, mock.MatchedBy(func(payload []byte) bool {
			// Payload must be the signed JWS — three dot-separated parts.
			return strings.Count(string(payload), ".") == 2
		}),
		mock.Anything,
		"RSA-OAEP-256",
		jwe.ContentEncAlgorithm("A256GCM"),
		"JWT",
		mock.Anything,
	).Return(encryptedJWE, (*tidcommon.ServiceError)(nil))

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				ResponseType:   providers.IDTokenResponseTypeJWE,
				EncryptionAlg:  "RSA-OAEP-256",
				EncryptionEnc:  "A256GCM",
			},
		},
		Certificate: &inboundmodel.Certificate{
			Type:  certmodel.CertificateTypeJWKS,
			Value: pubJWKS,
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return(signedJWS, time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService:   suite.mockJWTService,
		jweService:   mockJWE,
		jwksResolver: jwksresolver.Initialize(nil),
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), encryptedJWE, result.Token)
	mockJWE.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// TestBuildIDToken_Error_EncryptionKeyNotFound verifies that when the JWKS contains no enc-capable
// key (e.g. all keys have use=sig), BuildIDToken returns an error without calling Encrypt.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_Error_EncryptionKeyNotFound() {
	privateKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	sigOnlyJWKS := testRSAPublicKeyToJWKS(&privateKey.PublicKey, "sig")

	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				ResponseType:   providers.IDTokenResponseTypeJWE,
				EncryptionAlg:  "RSA-OAEP-256",
				EncryptionEnc:  "A256GCM",
			},
		},
		Certificate: &inboundmodel.Certificate{
			Type:  certmodel.CertificateTypeJWKS,
			Value: sigOnlyJWKS,
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("header.payload.signature", time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService:   suite.mockJWTService,
		jweService:   mockJWE,
		jwksResolver: jwksresolver.Initialize(nil),
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to resolve ID token encryption key")
	// Encrypt must not be called when key resolution fails.
	mockJWE.AssertNotCalled(suite.T(), "Encrypt")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// TestBuildIDToken_Error_EncryptionFailed verifies that a JWE Encrypt failure is propagated.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_Error_EncryptionFailed() {
	privateKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	pubJWKS := testRSAPublicKeyToJWKS(&privateKey.PublicKey, "enc")

	encErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "JWE_ENCRYPT_FAILED",
		Error: tidcommon.I18nMessage{
			Key: "error.jwe.encrypt_failed", DefaultValue: "JWE encryption failed",
		},
	}
	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())
	mockJWE.On("Encrypt",
		mock.Anything, mock.Anything, mock.Anything,
		"RSA-OAEP-256",
		jwe.ContentEncAlgorithm("A256GCM"),
		"JWT",
		mock.Anything,
	).Return("", encErr)

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				ResponseType:   providers.IDTokenResponseTypeJWE,
				EncryptionAlg:  "RSA-OAEP-256",
				EncryptionEnc:  "A256GCM",
			},
		},
		Certificate: &inboundmodel.Certificate{
			Type:  certmodel.CertificateTypeJWKS,
			Value: pubJWKS,
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("header.payload.signature", time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService:   suite.mockJWTService,
		jweService:   mockJWE,
		jwksResolver: jwksresolver.Initialize(nil),
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to encrypt ID token")
	mockJWE.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// TestBuildIDToken_Success_WithEncryption_JWKSURI verifies that the builder fetches the JWKS
// via the HTTP client when the certificate type is JWKS_URI, then encrypts the ID token.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_Success_WithEncryption_JWKSURI() {
	privateKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	pubJWKS := testRSAPublicKeyToJWKS(&privateKey.PublicKey, "enc")
	const encryptedJWE = "a.b.c.d.e"

	mockHTTP := httpmock.NewHTTPClientInterfaceMock(suite.T())
	mockHTTP.On("Do", mock.MatchedBy(func(req *http.Request) bool {
		return req.URL.String() == testJWKSURIForBuilder && req.Method == http.MethodGet
	})).Return(
		&http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(pubJWKS)),
		}, nil,
	)

	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())
	mockJWE.On("Encrypt",
		mock.Anything, mock.Anything, mock.Anything,
		"RSA-OAEP-256",
		jwe.ContentEncAlgorithm("A256GCM"),
		"JWT",
		mock.Anything,
	).Return(encryptedJWE, (*tidcommon.ServiceError)(nil))

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				ResponseType:   providers.IDTokenResponseTypeJWE,
				EncryptionAlg:  "RSA-OAEP-256",
				EncryptionEnc:  "A256GCM",
			},
		},
		Certificate: &inboundmodel.Certificate{
			Type:  certmodel.CertificateTypeJWKSURI,
			Value: testJWKSURIForBuilder,
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("header.payload.signature", time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService:   suite.mockJWTService,
		jweService:   mockJWE,
		jwksResolver: jwksresolver.Initialize(mockHTTP),
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), encryptedJWE, result.Token)
	mockHTTP.AssertExpectations(suite.T())
	mockJWE.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// TestBuildIDToken_Error_NilJWEService verifies the nil-jweService guard returns an error
// instead of panicking when encryption is configured.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_Error_NilJWEService() {
	privateKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	pubJWKS := testRSAPublicKeyToJWKS(&privateKey.PublicKey, "enc")

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				ResponseType:   providers.IDTokenResponseTypeJWE,
				EncryptionAlg:  "RSA-OAEP-256",
				EncryptionEnc:  "A256GCM",
			},
		},
		Certificate: &inboundmodel.Certificate{
			Type:  certmodel.CertificateTypeJWKS,
			Value: pubJWKS,
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("header.payload.signature", time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService: suite.mockJWTService,
		jweService: nil,
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "JWE service is not configured")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// TestBuildIDToken_NoEncryptionAlg verifies that the JWE block is skipped when EncryptionAlg is empty.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_NoEncryptionAlg() {
	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				EncryptionAlg:  "", // no encryption
			},
		},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("header.payload.signature", time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService: suite.mockJWTService,
		jweService: nil,
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "header.payload.signature", result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// TestBuildIDToken_Error_UnsupportedCertType verifies error propagation when cert type is unsupported.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_Error_UnsupportedCertType() {
	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 3600,
				ResponseType:   providers.IDTokenResponseTypeJWE,
				EncryptionAlg:  "RSA-OAEP-256",
				EncryptionEnc:  "A256GCM",
			},
		},
		Certificate: &inboundmodel.Certificate{
			Type:  "UNKNOWN",
			Value: "{}",
		},
	}

	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, int64(3600),
		mock.Anything, mock.Anything, mock.Anything,
	).Return("header.payload.signature", time.Now().Unix(), (*tidcommon.ServiceError)(nil))

	builder := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService:   suite.mockJWTService,
		jweService:   mockJWE,
		jwksResolver: jwksresolver.Initialize(nil),
	}

	result, err := builder.BuildIDToken(context.Background(), &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "test-client",
		Scopes:   []string{"openid"},
		OAuthApp: oauthApp,
	})

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to resolve ID token encryption key")
	mockJWE.AssertNotCalled(suite.T(), "Encrypt")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// BuildIDJAG Tests (draft-ietf-oauth-identity-assertion-authz-grant)
// ============================================================================

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_Success() {
	scopeStr := JoinScopes([]string{"read", "write"})
	ctx := &IDJAGBuildContext{
		Subject:  "user123",
		Audience: testIDJAGAud,
		ClientID: suite.oauthApp.ClientID,
		Scopes:   []string{"read", "write"},
		OAuthApp: suite.oauthApp,
	}

	expectedToken := "test-id-jag"
	expectedIat := time.Now().Unix()

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims["aud"] == testIDJAGAud &&
				claims["client_id"] == suite.oauthApp.ClientID &&
				claims["scope"] == scopeStr
		}),
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return(expectedToken, expectedIat, nil)

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), expectedToken, result.Token)
	assert.Equal(suite.T(), constants.TokenTypeNA, result.TokenType)
	assert.Equal(suite.T(), expectedIat, result.IssuedAt)
	assert.Equal(suite.T(), providers.DefaultIDJAGValidityPeriod, result.ExpiresIn)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	assert.Equal(suite.T(), suite.oauthApp.ClientID, result.ClientID)
	assert.Equal(suite.T(), "user123", result.Subject)
	assert.Equal(suite.T(), []string{testIDJAGAud}, result.Audiences)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_CustomValidityPeriod() {
	suite.oauthApp.Token.IDJAG = &providers.IDJAGConfig{
		AllowedAudiences: []string{testIDJAGAud},
		ValidityPeriod:   600,
	}
	ctx := &IDJAGBuildContext{
		Subject:  "user123",
		Audience: testIDJAGAud,
		ClientID: suite.oauthApp.ClientID,
		OAuthApp: suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(600),
		mock.Anything,
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return("test-id-jag", time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(600), result.ExpiresIn)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_EmptyScope_OmitsScopeClaim() {
	ctx := &IDJAGBuildContext{
		Subject:  "user123",
		Audience: testIDJAGAud,
		ClientID: suite.oauthApp.ClientID,
		OAuthApp: suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasScope := claims["scope"]
			return !hasScope && claims["aud"] == testIDJAGAud
		}),
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return("test-id-jag", time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_SingleResource_ClaimIsString() {
	ctx := &IDJAGBuildContext{
		Subject:   "user123",
		Audience:  testIDJAGAud,
		ClientID:  suite.oauthApp.ClientID,
		Resources: []string{"https://rs01.example.com"},
		OAuthApp:  suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			resource, ok := claims["resource"].(string)
			return ok && resource == "https://rs01.example.com"
		}),
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return("test-id-jag", time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_MultipleResources_ClaimIsArray() {
	resources := []string{"https://rs01.example.com", "https://rs02.example.com"}
	ctx := &IDJAGBuildContext{
		Subject:   "user123",
		Audience:  testIDJAGAud,
		ClientID:  suite.oauthApp.ClientID,
		Resources: resources,
		OAuthApp:  suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			resourceClaim, ok := claims["resource"].([]string)
			return ok && assert.ObjectsAreEqual(resources, resourceClaim)
		}),
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return("test-id-jag", time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_NoResources_OmitsResourceClaim() {
	ctx := &IDJAGBuildContext{
		Subject:  "user123",
		Audience: testIDJAGAud,
		ClientID: suite.oauthApp.ClientID,
		OAuthApp: suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasResource := claims["resource"]
			return !hasResource
		}),
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return("test-id-jag", time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_CopiesIDTokenAttributes() {
	suite.oauthApp.Token.IDToken = &providers.IDTokenConfig{
		UserAttributes: []string{"email", "given_name", "roles", "groups", "aud_sub", "resource", "nonce", "sid"},
	}
	ctx := &IDJAGBuildContext{
		Subject:   "user123",
		Audience:  testIDJAGAud,
		ClientID:  suite.oauthApp.ClientID,
		Resources: []string{"https://rs01.example.com"},
		UserAttributes: map[string]interface{}{
			"email":      "user@example.com",
			"given_name": "Ada",
			"phone":      "+94770000000",
			"roles":      []interface{}{"admin"},
			"groups":     []interface{}{"staff"},
			"aud_sub":    "other-account",
			"resource":   "https://other.example.com",
			"nonce":      "n-0S6_WzA2Mj",
			"sid":        "session-1",
			"auth_time":  float64(1311280970),
		},
		OAuthApp: suite.oauthApp,
	}

	var issued map[string]interface{}
	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.Anything,
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Run(func(args mock.Arguments) {
		issued = args.Get(5).(map[string]interface{})
	}).Return("test-id-jag", time.Now().Unix(), nil)

	_, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), map[string]interface{}{
		"aud":        testIDJAGAud,
		"client_id":  suite.oauthApp.ClientID,
		"resource":   "https://rs01.example.com",
		"email":      "user@example.com",
		"given_name": "Ada",
	}, issued)
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_NoIDTokenAttributes_CopiesNone() {
	ctx := &IDJAGBuildContext{
		Subject:        "user123",
		Audience:       testIDJAGAud,
		ClientID:       suite.oauthApp.ClientID,
		UserAttributes: map[string]interface{}{"email": "user@example.com"},
		OAuthApp:       suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		providers.DefaultIDJAGValidityPeriod,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, hasEmail := claims["email"]
			return !hasEmail
		}),
		jwt.TokenTypeIDJAG,
		mock.Anything,
	).Return("test-id-jag", time.Now().Unix(), nil)

	_, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_Error_NilContext() {
	result, err := suite.builder.BuildIDJAG(context.Background(), nil)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "build context cannot be nil")
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_Error_JWTGenerationFailed() {
	ctx := &IDJAGBuildContext{
		Subject:  "user123",
		Audience: testIDJAGAud,
		ClientID: suite.oauthApp.ClientID,
		OAuthApp: suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything,
	).Return("", int64(0), &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "JWT_GENERATION_FAILED",
		Error: tidcommon.I18nMessage{
			Key: "error.test.jwt_generation_failed", DefaultValue: "JWT generation failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.failed_to_generate_jwt_token", DefaultValue: "Failed to generate JWT token",
		},
	})

	result, err := suite.builder.BuildIDJAG(context.Background(), ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to generate ID-JAG")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// testRSAPublicKeyToJWKS builds a minimal RSA JWKS JSON string for tests.
// Pass use="" to omit the 'use' field.
func testRSAPublicKeyToJWKS(pub *rsa.PublicKey, use string) string {
	eBytes := big.NewInt(int64(pub.E)).Bytes()
	key := map[string]interface{}{
		"kty": "RSA",
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(eBytes),
	}
	if use != "" {
		key["use"] = use
	}
	b, _ := json.Marshal(map[string]interface{}{"keys": []interface{}{key}})
	return string(b)
}

const (
	subjectIdentityClientID = "client-entity-1"
	subjectIdentityUserID   = "user-entity-1"
)

// authorization_code carries both values on the flow assertion, so the login path resolves nothing.
// The builder is given no actor provider here: needing one would mean the fast path is not taken.
func TestResolveSubjectIdentity_CarriedFromTheAssertion(t *testing.T) {
	tb := &tokenBuilder{}

	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject:         "alice@example.com",
		SubjectEntityID: subjectIdentityUserID,
		SubjectCategory: string(providers.EntityCategoryUser),
	})

	// The mapped subject attribute is reported as the resource ID, never as the token's own sub.
	assert.Equal(t, subjectIdentityUserID, id)
	assert.Equal(t, string(providers.EntityCategoryUser), category)
}

// An assertion that carried the ID but no category still reports the subject; only the category is
// resolved.
func TestResolveSubjectIdentity_AssertionIDWithoutCategory(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	actors.On("GetActor", mock.Anything, subjectIdentityUserID).
		Return(&providers.Entity{ID: subjectIdentityUserID, Category: providers.EntityCategoryUser},
			(*tidcommon.ServiceError)(nil))
	tb := &tokenBuilder{actorProvider: actors}

	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		SubjectEntityID: subjectIdentityUserID,
	})

	assert.Equal(t, subjectIdentityUserID, id)
	assert.Equal(t, string(providers.EntityCategoryUser), category)
}

// A client_credentials token is issued about the client itself, so both values are known without
// resolving anything.
func TestResolveSubjectIdentity_SubjectIsTheClient(t *testing.T) {
	tb := &tokenBuilder{}

	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject: subjectIdentityClientID,
		OAuthApp: &providers.OAuthClient{
			ID:             subjectIdentityClientID,
			EntityCategory: providers.EntityCategoryAgent,
		},
	})

	assert.Equal(t, subjectIdentityClientID, id)
	assert.Equal(t, string(providers.EntityCategoryAgent), category)
}

// An agent can be a token subject as well as a token requester: agent A exchanging a subject token
// minted for agent B must report an agent subject, not a user.
func TestResolveSubjectIdentity_AgentSubjectOfAnExchange(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	actors.On("GetActor", mock.Anything, "agent-b").
		Return(&providers.Entity{ID: "agent-b", Category: providers.EntityCategoryAgent},
			(*tidcommon.ServiceError)(nil))
	tb := &tokenBuilder{actorProvider: actors}

	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject:  "agent-b",
		OAuthApp: &providers.OAuthClient{ID: subjectIdentityClientID, EntityCategory: providers.EntityCategoryAgent},
	})

	assert.Equal(t, "agent-b", id)
	assert.Equal(t, string(providers.EntityCategoryAgent), category)
}

// An external identity provider's subject names no local entity even when it equals one's ID, so it is
// neither looked up nor reported.
func TestResolveSubjectIdentity_ExternalSubjectIsNotResolved(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	tb := &tokenBuilder{actorProvider: actors}

	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject:   subjectIdentityUserID,
		SourceIDP: "https://idp.example.com",
		OAuthApp:  &providers.OAuthClient{ID: subjectIdentityClientID},
	})

	assert.Empty(t, id)
	assert.Empty(t, category)

	// Nor is it taken for the client when it equals the client's ID.
	id, category = tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject:   subjectIdentityClientID,
		SourceIDP: "https://idp.example.com",
		OAuthApp:  &providers.OAuthClient{ID: subjectIdentityClientID, EntityCategory: providers.EntityCategoryApp},
	})

	assert.Empty(t, id)
	assert.Empty(t, category)
	actors.AssertNotCalled(t, "GetActor", mock.Anything, mock.Anything)
}

// An actor token issued here for an external identity provider's subject names that provider as the
// actor's issuer, so the act claim does not present the external sub as a local one, and the actor is
// not resolved to a local entity.
func TestBuildAccessToken_ExternalSubjectActorNamesItsIdP(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	jwtService := jwtmock.NewJWTServiceInterfaceMock(t)
	tb := &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService:    jwtService,
		actorProvider: actors,
	}
	actors.On("GetActor", mock.Anything, mock.Anything).
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Code: "ENTITY-404"}).Maybe()
	jwtService.On("GenerateJWTAt", mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			act, ok := claims["act"].(map[string]interface{})
			return ok && act["sub"] == subjectIdentityUserID && act["iss"] == "https://idp.example.com"
		}), mock.Anything, mock.Anything).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := tb.BuildAccessToken(context.Background(), &AccessTokenBuildContext{
		Subject:   "user123",
		Audiences: []string{"app123"},
		ClientID:  "test-client",
		GrantType: string(providers.GrantTypeTokenExchange),
		OAuthApp:  &providers.OAuthClient{ID: subjectIdentityClientID},
		ActorClaims: &SubjectTokenClaims{
			Sub: subjectIdentityUserID, Iss: "https://example.com", SourceIDP: "https://idp.example.com",
		},
	})

	assert.NoError(t, err)
	assert.Empty(t, result.ActorSub)
	assert.True(t, result.Delegated)
	actors.AssertNotCalled(t, "GetActor", mock.Anything, subjectIdentityUserID)
}

// On an exchange the subject arrives as the presented token's sub, which is a mapped attribute when
// the issuing application configured one. It resolves to no entity, and both fields are left empty
// so the attribute — an email address here — is never published.
func TestResolveSubjectIdentity_MappedAttributeIsNotReported(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	actors.On("GetActor", mock.Anything, "alice@example.com").
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Code: "ENTITY-404"})
	tb := &tokenBuilder{actorProvider: actors}

	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject:  "alice@example.com",
		OAuthApp: &providers.OAuthClient{ID: subjectIdentityClientID},
	})

	assert.Empty(t, id)
	assert.Empty(t, category)
}

func TestResolveSubjectIdentity_NoProviderOrNoSubject(t *testing.T) {
	tb := &tokenBuilder{}

	// A subject that is not the client cannot be resolved without a provider, so it is not reported.
	id, category := tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{
		Subject:  subjectIdentityUserID,
		OAuthApp: &providers.OAuthClient{ID: subjectIdentityClientID},
	})
	assert.Empty(t, id)
	assert.Empty(t, category)

	// No subject at all.
	id, category = tb.resolveSubjectIdentity(context.Background(), &AccessTokenBuildContext{})
	assert.Empty(t, id)
	assert.Empty(t, category)
}

// The OBO grants (authorization_code, CIBA, refresh, and token exchange without an actor_token) name
// the authenticated client as the actor, which is already a resource ID. The builder is given no
// actor provider here: needing one would mean the fast path is not taken.
func TestResolveActorIdentity_ActorIsTheClient(t *testing.T) {
	tb := &tokenBuilder{}

	id := tb.resolveActorIdentity(context.Background(), &AccessTokenBuildContext{
		OAuthApp: &providers.OAuthClient{
			ID:             subjectIdentityClientID,
			EntityCategory: providers.EntityCategoryAgent,
		},
	}, subjectIdentityClientID)

	assert.Equal(t, subjectIdentityClientID, id)
}

// An actor_token presented by a different principal resolves through the provider, so a genuine
// entity is reported.
func TestResolveActorIdentity_ActorTokenNamesAnEntity(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	actors.On("GetActor", mock.Anything, "agent-b").
		Return(&providers.Entity{ID: "agent-b", Category: providers.EntityCategoryAgent},
			(*tidcommon.ServiceError)(nil))
	tb := &tokenBuilder{actorProvider: actors}

	id := tb.resolveActorIdentity(context.Background(), &AccessTokenBuildContext{
		OAuthApp: &providers.OAuthClient{ID: subjectIdentityClientID},
	}, "agent-b")

	assert.Equal(t, "agent-b", id)
}

// An actor_token's sub is that token's own subject, which is a mapped attribute when the issuing
// application configured one. It resolves to no entity and is left empty, so the attribute, an email
// address here, is never published.
func TestResolveActorIdentity_MappedAttributeIsNotReported(t *testing.T) {
	actors := actorprovidermock.NewActorProviderMock(t)
	actors.On("GetActor", mock.Anything, "svc@example.com").
		Return((*providers.Entity)(nil), &tidcommon.ServiceError{Code: "ENTITY-404"})
	tb := &tokenBuilder{actorProvider: actors}

	id := tb.resolveActorIdentity(context.Background(), &AccessTokenBuildContext{
		OAuthApp: &providers.OAuthClient{ID: subjectIdentityClientID},
	}, "svc@example.com")

	assert.Empty(t, id)
}

// An actor from an external identity provider names no local entity, even when its sub equals the
// client's ID.
func TestResolveActorIdentity_ExternalActorIsNotReported(t *testing.T) {
	tb := &tokenBuilder{}

	id := tb.resolveActorIdentity(context.Background(), &AccessTokenBuildContext{
		OAuthApp:    &providers.OAuthClient{ID: subjectIdentityClientID},
		ActorClaims: &SubjectTokenClaims{Sub: subjectIdentityClientID, SourceIDP: "https://idp.example.com"},
	}, subjectIdentityClientID)

	assert.Empty(t, id)
}

func TestResolveActorIdentity_NoProviderOrNoActor(t *testing.T) {
	tb := &tokenBuilder{}

	// An actor that is not the client cannot be resolved without a provider, so it is not reported.
	id := tb.resolveActorIdentity(context.Background(), &AccessTokenBuildContext{
		OAuthApp: &providers.OAuthClient{ID: subjectIdentityClientID},
	}, "agent-b")
	assert.Empty(t, id)

	// No actor at all.
	id = tb.resolveActorIdentity(context.Background(), &AccessTokenBuildContext{}, "")
	assert.Empty(t, id)
}

// testSessionID is the SSO session id the ID and refresh token tests carry through the sid path.
const testSessionID = "sess-1"

func (suite *TokenBuilderTestSuite) TestBuildIDToken_CarriesSessionIDAsSid() {
	ctx := &IDTokenBuildContext{
		Subject:   "user123",
		Audience:  "app123",
		Scopes:    []string{"openid"},
		OAuthApp:  suite.oauthApp,
		SessionID: testSessionID,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[constants.ClaimSessionID] == testSessionID
		}), mock.Anything, mock.Anything,
	).Return(testIDToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testIDToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_OmitsSidWithoutSession() {
	ctx := &IDTokenBuildContext{
		Subject:  "user123",
		Audience: "app123",
		Scopes:   []string{"openid"},
		OAuthApp: suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"user123",
		"https://example.com",
		mock.Anything,
		int64(3600),
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, has := claims[constants.ClaimSessionID]
			return !has
		}), mock.Anything, mock.Anything,
	).Return(testIDToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testIDToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_CarriesSessionID() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"openid"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		OAuthApp:             suite.oauthApp,
		SessionID:            testSessionID,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything,
		"test-client",
		"https://example.com",
		mock.Anything,
		mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[constants.ClaimSessionID] == testSessionID
		}), mock.Anything, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testRefreshToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_CarriesTheIssuingOU() {
	tests := []struct {
		name string
		ouID string
	}{
		{"issuing OU known", "ou-issued"},
		{"no issuing OU", ""},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			ctx := &RefreshTokenBuildContext{
				ClientID:             "test-client",
				Scopes:               []string{"openid"},
				GrantType:            string(providers.GrantTypeAuthorizationCode),
				AccessTokenSubject:   "user123",
				AccessTokenAudiences: []string{"app123"},
				OAuthApp:             suite.oauthApp,
				OUID:                 tt.ouID,
			}

			suite.mockJWTService.On("GenerateJWTAt",
				mock.Anything,
				"test-client",
				"https://example.com",
				mock.Anything,
				mock.Anything,
				mock.MatchedBy(func(claims map[string]interface{}) bool {
					ouID, stamped := claims[constants.ClaimAccessTokenOUID]
					if tt.ouID == "" {
						return !stamped
					}
					return ouID == tt.ouID
				}), mock.Anything, mock.Anything,
			).Return(testRefreshToken, time.Now().Unix(), nil)

			result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), testRefreshToken, result.Token)
			suite.mockJWTService.AssertExpectations(suite.T())
		})
	}
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_CarriesAuthTime() {
	const authTime = int64(1700000000)
	tests := []struct {
		name       string
		authTime   int64
		attributes map[string]interface{}
	}{
		{"auth time set", authTime, map[string]interface{}{}},
		{"no auth time", 0, map[string]interface{}{}},
		{"attribute does not set auth time", authTime,
			map[string]interface{}{constants.ClaimAuthTime: "attribute-value"}},
		{"attribute does not add auth time", 0, map[string]interface{}{constants.ClaimAuthTime: "attribute-value"}},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			buildCtx := &AccessTokenBuildContext{
				Subject:           "user123",
				Audiences:         []string{testAppID},
				ClientID:          "test-client",
				Scopes:            []string{"read"},
				GrantType:         string(providers.GrantTypeAuthorizationCode),
				OAuthApp:          suite.oauthApp,
				SubjectAttributes: tt.attributes,
				AuthTime:          tt.authTime,
			}

			suite.mockJWTService.On("GenerateJWTAt",
				mock.Anything, "user123", "https://example.com", mock.Anything, mock.Anything,
				mock.MatchedBy(func(claims map[string]interface{}) bool {
					value, stamped := claims[constants.ClaimAuthTime]
					if tt.authTime == 0 {
						return !stamped
					}
					return value == tt.authTime
				}), mock.Anything, mock.Anything,
			).Return(testAccessToken, time.Now().Unix(), nil)

			result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tt.authTime, result.AuthTime)
			suite.mockJWTService.AssertExpectations(suite.T())
		})
	}
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_CarriesAuthTime() {
	tests := []struct {
		name     string
		authTime int64
	}{
		{"auth time set", 1700000000},
		{"no auth time", 0},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			ctx := &RefreshTokenBuildContext{
				ClientID:             "test-client",
				Scopes:               []string{"openid"},
				GrantType:            string(providers.GrantTypeAuthorizationCode),
				AccessTokenSubject:   "user123",
				AccessTokenAudiences: []string{testAppID},
				OAuthApp:             suite.oauthApp,
				AuthTime:             tt.authTime,
			}

			suite.mockJWTService.On("GenerateJWTAt",
				mock.Anything, "test-client", "https://example.com", mock.Anything, mock.Anything,
				mock.MatchedBy(func(claims map[string]interface{}) bool {
					value, stamped := claims[constants.ClaimAuthTime]
					if tt.authTime == 0 {
						return !stamped
					}
					return value == tt.authTime
				}), mock.Anything, mock.Anything,
			).Return(testRefreshToken, time.Now().Unix(), nil)

			result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), testRefreshToken, result.Token)
			suite.mockJWTService.AssertExpectations(suite.T())
		})
	}
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_CarriesAuthorizationDetails() {
	details := json.RawMessage(`[{"type":"payment_initiation","id":"d1"}]`)
	buildCtx := &AccessTokenBuildContext{
		Subject:              "user123",
		Audiences:            []string{"app123"},
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		OAuthApp:             suite.oauthApp,
		AuthorizationDetails: details,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			value, ok := claims[constants.ClaimAuthorizationDetails].(json.RawMessage)
			return ok && string(value) == string(details)
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), details, result.AuthorizationDetails)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_OmitsAuthorizationDetailsWhenNone() {
	buildCtx := &AccessTokenBuildContext{
		Subject:   "user123",
		Audiences: []string{"app123"},
		ClientID:  "test-client",
		Scopes:    []string{"read"},
		GrantType: string(providers.GrantTypeAuthorizationCode),
		OAuthApp:  suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", "https://example.com", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, exists := claims[constants.ClaimAuthorizationDetails]
			return !exists
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildAccessToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), result.AuthorizationDetails)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_CarriesAuthorizationDetails() {
	buildCtx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		OAuthApp:             suite.oauthApp,
		AuthorizationDetails: testPaymentDetails,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "test-client", "https://example.com", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			value, ok := claims[constants.ClaimRefreshAuthorizationDetails].(json.RawMessage)
			_, onAccessClaim := claims[constants.ClaimAuthorizationDetails]
			versions, err := json.Marshal(claims[constants.ClaimRefreshAuthorizationDetailVersions])
			return ok && string(value) == `[{"type":"payment_initiation","id":"d1"}]` && !onAccessClaim &&
				err == nil && string(versions) == `{"payment_initiation":{"id":"type-2","version":2}}`
		}), mock.Anything, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testRefreshToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_OmitsAuthorizationDetailsWhenNone() {
	buildCtx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{"app123"},
		OAuthApp:             suite.oauthApp,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "test-client", "https://example.com", mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, exists := claims[constants.ClaimRefreshAuthorizationDetails]
			_, versionsExist := claims[constants.ClaimRefreshAuthorizationDetailVersions]
			return !exists && !versionsExist
		}), mock.Anything, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	_, err := suite.builder.BuildRefreshToken(context.Background(), buildCtx)

	assert.NoError(suite.T(), err)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// sidAllowListedApp is an application that allow-lists a user attribute named sid for the ID token,
// the configuration under which the attribute merge would otherwise emit a user-supplied sid.
func sidAllowListedApp() *providers.OAuthClient {
	return &providers.OAuthClient{
		ClientID:    "test-client",
		ScopeClaims: map[string][]string{"profile": {constants.ClaimSessionID}},
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{UserAttributes: []string{constants.ClaimSessionID}},
		},
	}
}

// An allow-listed user attribute named sid must not displace the session id.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_UserAttributeCannotOverwriteSid() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile"},
		UserAttributes: map[string]interface{}{constants.ClaimSessionID: "attacker-supplied"},
		OAuthApp:       sidAllowListedApp(),
		SessionID:      testSessionID,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			return claims[constants.ClaimSessionID] == testSessionID
		}), mock.Anything, mock.Anything,
	).Return(testIDToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testIDToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Every claim the ID-token builder writes itself must be immune to an allow-listed attribute of the
// same name, whether the builder set it or not.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_BuilderOwnedClaims_NotSuppliableByAttributes() {
	forged := "FORGED"
	owned := builderOwnedIDTokenClaimNames()
	names := make([]string, 0, len(owned))
	attrs := map[string]interface{}{"email": "real@example.com"}
	for name := range owned {
		names = append(names, name)
		attrs[name] = forged
	}
	app := &providers.OAuthClient{
		ClientID:    "test-client",
		ScopeClaims: map[string][]string{"profile": append([]string{"email"}, names...)},
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{UserAttributes: append([]string{"email"}, names...)},
		},
	}
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile"},
		UserAttributes: attrs,
		OAuthApp:       app,
		AuthTime:       1700000000,
		Nonce:          "real-nonce",
		SessionID:      testSessionID,
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			for name := range owned {
				if claims[name] == forged {
					return false
				}
			}
			_, hasACR := claims["acr"]
			return claims["auth_time"] == int64(1700000000) && claims[constants.RequestParamNonce] == "real-nonce" &&
				claims[constants.ClaimSessionID] == testSessionID && !hasACR &&
				claims["email"] == "real@example.com"
		}), mock.Anything, mock.Anything,
	).Return(testIDToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testIDToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// With no session, an allow-listed user attribute named sid must not be emitted in its place.
func (suite *TokenBuilderTestSuite) TestBuildIDToken_UserAttributeCannotSynthesizeSidWithoutSession() {
	ctx := &IDTokenBuildContext{
		Subject:        "user123",
		Audience:       "app123",
		Scopes:         []string{"openid", "profile"},
		UserAttributes: map[string]interface{}{constants.ClaimSessionID: "attacker-supplied"},
		OAuthApp:       sidAllowListedApp(),
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, "user123", mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			_, has := claims[constants.ClaimSessionID]
			return !has
		}), mock.Anything, mock.Anything,
	).Return(testIDToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildIDToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testIDToken, result.Token)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Refresh tokens are minted with the rt+jwt typ so they are self-identifying: a validator that
// whitelists the types it accepts rejects one by default, rather than by remembering to check the
// access_token_sub claim. The other BuildRefreshToken tests pass mock.Anything for the typ argument,
// so this is the only assertion tying the minted type to the constant.
func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_MintsRTJWTTyp() {
	ctx := &RefreshTokenBuildContext{
		ClientID:             "test-client",
		Scopes:               []string{"read"},
		GrantType:            string(providers.GrantTypeAuthorizationCode),
		AccessTokenSubject:   "user123",
		AccessTokenAudiences: []string{testAppID},
		OAuthApp:             &providers.OAuthClient{ClientID: "test-client"},
	}

	suite.mockJWTService.On("GenerateJWTAt",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		jwt.TokenTypeRefreshToken, mock.Anything,
	).Return(testRefreshToken, time.Now().Unix(), nil)

	result, err := suite.builder.BuildRefreshToken(context.Background(), ctx)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ----- BuildLogoutToken -----

const (
	logoutTestClientID  = "rp-client"
	logoutTestSubjectID = "user-1"
	logoutTestSessionID = "01a0d89e-fc9a-7049-885d-00ebaa20ab41"
	logoutSignedToken   = "signed.logout.token"
)

func (suite *TokenBuilderTestSuite) newLogoutBuilder(validity int64, jweService jwe.JWEServiceInterface) *tokenBuilder {
	cfg := oauthconfig.Config{JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600}}
	cfg.OAuth.Logout.Backchannel.TokenValidityPeriod = validity
	return &tokenBuilder{cfg: cfg, jwtService: suite.mockJWTService, jweService: jweService,
		jwksResolver: jwksresolver.Initialize(nil)}
}

// expectLogoutJWT expects one logout-typed GenerateJWT call and records the claims it was asked to sign.
func (suite *TokenBuilderTestSuite) expectLogoutJWT(validity int64, alg string) *map[string]interface{} {
	var got map[string]interface{}
	suite.mockJWTService.EXPECT().
		GenerateJWT(mock.Anything, logoutTestSubjectID, "https://example.com", validity, mock.Anything,
			jwt.TokenTypeLogout, alg).
		Run(func(_ context.Context, _, _ string, _ int64, claims map[string]interface{}, _, _ string) {
			got = claims
		}).Return(logoutSignedToken, int64(1700000000), nil).Once()
	return &got
}

func logoutCtx(client *providers.OAuthClient) *LogoutTokenBuildContext {
	return &LogoutTokenBuildContext{OAuthApp: client, SubjectID: logoutTestSubjectID, SessionID: logoutTestSessionID}
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_ClaimShape() {
	claims := suite.expectLogoutJWT(120, "")

	result, err := suite.newLogoutBuilder(120, nil).
		BuildLogoutToken(context.Background(), logoutCtx(&providers.OAuthClient{ClientID: logoutTestClientID}))

	suite.Require().NoError(err)
	suite.Equal(logoutSignedToken, result.Token)
	suite.Equal(int64(120), result.ExpiresIn)
	suite.Equal(logoutTestSubjectID, result.Subject)
	suite.Equal(logoutTestClientID, (*claims)["aud"])
	suite.Equal(logoutTestSessionID, (*claims)["sid"])
	events, ok := (*claims)["events"].(map[string]interface{})
	suite.Require().True(ok, "events must be an object")
	suite.Len(events, 1)
	suite.Equal(map[string]interface{}{}, events[eventBackchannelLogout], "the member value is an empty object")
	suite.NotContains(*claims, "nonce", "a logout token must never carry nonce")
	suite.NotContains(*claims, "sub", "sub is the positional argument, not a claim map entry")
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_UsesTheClientsIDTokenSigningAlgorithm() {
	client := &providers.OAuthClient{ClientID: logoutTestClientID,
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{SigningAlg: "ES256"}}}
	suite.expectLogoutJWT(60, "ES256")

	_, err := suite.newLogoutBuilder(60, nil).BuildLogoutToken(context.Background(), logoutCtx(client))

	suite.NoError(err)
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_RejectsMissingInputs() {
	b := suite.newLogoutBuilder(120, nil)
	cases := []struct {
		name string
		ctx  *LogoutTokenBuildContext
	}{
		{"nil context", nil},
		{"nil client", &LogoutTokenBuildContext{SubjectID: logoutTestSubjectID, SessionID: logoutTestSessionID}},
		{"client without id", logoutCtx(&providers.OAuthClient{})},
		{"empty subject", &LogoutTokenBuildContext{OAuthApp: &providers.OAuthClient{ClientID: logoutTestClientID},
			SessionID: logoutTestSessionID}},
		{"empty session", &LogoutTokenBuildContext{OAuthApp: &providers.OAuthClient{ClientID: logoutTestClientID},
			SubjectID: logoutTestSubjectID}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			_, err := b.BuildLogoutToken(context.Background(), tc.ctx)
			suite.Error(err)
		})
	}
	suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWT")
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_SigningFailurePropagates() {
	suite.mockJWTService.EXPECT().GenerateJWT(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("", 0, &tidcommon.InternalServerError).Once()

	_, err := suite.newLogoutBuilder(120, nil).
		BuildLogoutToken(context.Background(), logoutCtx(&providers.OAuthClient{ClientID: logoutTestClientID}))

	suite.Error(err)
}

// logoutEncryptingClient is a client that negotiated JWE ID tokens with an inline RSA JWKS.
func logoutEncryptingClient(t *testing.T) *providers.OAuthClient {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return &providers.OAuthClient{
		ClientID: logoutTestClientID,
		Token: &providers.OAuthTokenConfig{IDToken: &providers.IDTokenConfig{
			ResponseType:  providers.IDTokenResponseTypeJWE,
			EncryptionAlg: "RSA-OAEP-256",
			EncryptionEnc: "A256GCM",
		}},
		Certificate: &inboundmodel.Certificate{Type: certmodel.CertificateTypeJWKS,
			Value: testRSAPublicKeyToJWKS(&key.PublicKey, "enc")},
	}
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_EncryptsForAClientThatEncryptsIDTokensAndReplicatesIss() {
	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())
	suite.expectLogoutJWT(120, "")
	var header map[string]interface{}
	mockJWE.EXPECT().Encrypt(mock.Anything, []byte(logoutSignedToken), mock.Anything, "RSA-OAEP-256",
		jwe.ContentEncAlgorithm("A256GCM"), "JWT", mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ []byte, key *providers.KeyRef, _ string, _ jwe.ContentEncAlgorithm,
			_, _ string, opts ...jwe.EncryptOption) {
			suite.NotNil(key.PublicKeyJWK, "the client's key is resolved from its certificate")
			header = map[string]interface{}{}
			for _, opt := range opts {
				opt(header)
			}
		}).Return("encrypted.logout.token", nil).Once()

	result, err := suite.newLogoutBuilder(120, mockJWE).
		BuildLogoutToken(context.Background(), logoutCtx(logoutEncryptingClient(suite.T())))

	suite.Require().NoError(err)
	suite.Equal("encrypted.logout.token", result.Token)
	suite.Equal("https://example.com", header["iss"], "iss is replicated in the JWE protected header")
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_EncryptingClientWithoutJWEServiceFails() {
	suite.expectLogoutJWT(120, "")

	_, err := suite.newLogoutBuilder(120, nil).
		BuildLogoutToken(context.Background(), logoutCtx(logoutEncryptingClient(suite.T())))

	suite.Error(err, "signing only would be rejected by a client that negotiated encryption")
}

func (suite *TokenBuilderTestSuite) TestBuildLogoutToken_EncryptionFailurePropagates() {
	mockJWE := jwemock.NewJWEServiceInterfaceMock(suite.T())
	suite.expectLogoutJWT(120, "")
	mockJWE.EXPECT().Encrypt(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("", &tidcommon.InternalServerError).Once()

	_, err := suite.newLogoutBuilder(120, mockJWE).
		BuildLogoutToken(context.Background(), logoutCtx(logoutEncryptingClient(suite.T())))

	suite.Error(err)
}

// OUAttributesTestSuite covers how the builder places the organization claims the grant handler
// resolved. The builder does not decide which organization unit they describe, only that they win.
type OUAttributesTestSuite struct {
	suite.Suite
	jwtService *jwtmock.JWTServiceInterfaceMock
	builder    *tokenBuilder
}

func TestOUAttributesTestSuite(t *testing.T) {
	suite.Run(t, new(OUAttributesTestSuite))
}

func (s *OUAttributesTestSuite) SetupTest() {
	_ = config.InitializeServerRuntime("test", &config.Config{
		JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
	})
	s.jwtService = jwtmock.NewJWTServiceInterfaceMock(s.T())
	s.builder = &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: "https://example.com", ValidityPeriod: 3600},
		},
		jwtService: s.jwtService,
	}
}

// issue builds one access token and returns the claims the builder handed the signer.
func (s *OUAttributesTestSuite) issue(subjectAttributes, ouAttributes map[string]interface{},
) map[string]interface{} {
	var seen map[string]interface{}
	s.jwtService.On("GenerateJWTAt", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.MatchedBy(func(claims map[string]interface{}) bool {
			seen = claims
			return true
		}), mock.Anything, mock.Anything,
	).Return(testAccessToken, time.Now().Unix(), nil)

	_, err := s.builder.BuildAccessToken(context.Background(), &AccessTokenBuildContext{
		Subject:           "app123",
		ClientID:          "test-client",
		SubjectAttributes: subjectAttributes,
		OUAttributes:      ouAttributes,
		GrantType:         string(providers.GrantTypeClientCredentials),
		OAuthApp:          &providers.OAuthClient{ClientID: "test-client"},
	})
	s.Require().NoError(err)
	return seen
}

// The organization claims win over any the subject's own attributes carried. Both channels can
// supply them, and the token has to state the organization it was issued for rather than whichever
// of the two merged last.
func (s *OUAttributesTestSuite) TestTheyWinOverTheSubjectsOwn() {
	claims := s.issue(
		map[string]interface{}{
			constants.ClaimOUID:   "owner-ou",
			constants.ClaimOUName: "Owner",
			"name":                testUserName,
		},
		map[string]interface{}{
			constants.ClaimOUID:   "customer-a",
			constants.ClaimOUName: "Customer A",
		},
	)

	s.Equal("customer-a", claims[constants.ClaimOUID])
	s.Equal("Customer A", claims[constants.ClaimOUName])
	s.Equal(testUserName, claims["name"], "the subject's other attributes are left alone")
}

// A grant that resolves none leaves the subject's own organization claims exactly as they were, so
// the grants that do not serve the /ou/{ouId} route keep answering as they always have.
func (s *OUAttributesTestSuite) TestWithoutThemTheSubjectsOwnStand() {
	claims := s.issue(map[string]interface{}{
		constants.ClaimOUID:     "owner-ou",
		constants.ClaimOUHandle: "owner",
	}, nil)

	s.Equal("owner-ou", claims[constants.ClaimOUID])
	s.Equal("owner", claims[constants.ClaimOUHandle])
}

// A claim the resolver did not supply is not erased. An organization unit with no handle leaves the
// subject's handle standing rather than blanking it, because the two channels are merged, not
// swapped.
func (s *OUAttributesTestSuite) TestOnlyTheClaimsSuppliedAreReplaced() {
	claims := s.issue(
		map[string]interface{}{constants.ClaimOUID: "owner-ou", constants.ClaimOUHandle: "owner"},
		map[string]interface{}{constants.ClaimOUID: "customer-a"},
	)

	s.Equal("customer-a", claims[constants.ClaimOUID])
	s.Equal("owner", claims[constants.ClaimOUHandle])
}

// ----- BuildDeviceSecret -----

const deviceSecretSignedToken = "signed.sso.session.token"

func deviceSecretCtx(client *providers.OAuthClient) *DeviceSecretBuildContext {
	return &DeviceSecretBuildContext{OAuthApp: client, SubjectID: logoutTestSubjectID,
		SessionData: []oauth2model.SessionData{
			{FlowIdentifier: "77e0937879f72858", SessionHandle: "handle-abc"},
			{FlowIdentifier: "f51bdb0f22d906bb", SessionHandle: "handle-def"},
		}, ValidityPeriod: 600}
}

func (suite *TokenBuilderTestSuite) TestBuildDeviceSecret_ClaimShape() {
	var claims map[string]interface{}
	suite.mockJWTService.EXPECT().
		GenerateJWT(mock.Anything, logoutTestSubjectID, "https://example.com", int64(600), mock.Anything,
			jwt.TokenTypeDeviceSecret, "").
		Run(func(_ context.Context, _, _ string, _ int64, got map[string]interface{}, _, _ string) {
			claims = got
		}).Return(deviceSecretSignedToken, int64(1700000000), nil).Once()

	result, err := suite.newLogoutBuilder(120, nil).
		BuildDeviceSecret(context.Background(), deviceSecretCtx(&providers.OAuthClient{ClientID: logoutTestClientID}))

	suite.Require().NoError(err)
	suite.Equal(deviceSecretSignedToken, result.Token)
	suite.Equal(int64(600), result.ExpiresIn)
	suite.Equal(map[string]interface{}{
		"aud": "https://example.com",
		"session_data": []map[string]string{
			{"flow_identifier": "77e0937879f72858", "session_handle": "handle-abc"},
			{"flow_identifier": "f51bdb0f22d906bb", "session_handle": "handle-def"},
		},
	}, claims)
}

func (suite *TokenBuilderTestSuite) TestBuildDeviceSecret_RejectsMissingInputs() {
	b := suite.newLogoutBuilder(120, nil)
	client := &providers.OAuthClient{ClientID: logoutTestClientID}
	noSubject := deviceSecretCtx(client)
	noSubject.SubjectID = ""
	noSession := deviceSecretCtx(client)
	noSession.SessionData = nil
	noValidity := deviceSecretCtx(client)
	noValidity.ValidityPeriod = 0
	cases := []struct {
		name string
		ctx  *DeviceSecretBuildContext
	}{
		{"nil context", nil},
		{"client without id", deviceSecretCtx(&providers.OAuthClient{})},
		{"no subject", noSubject},
		{"no session", noSession},
		{"no validity left", noValidity},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			_, err := b.BuildDeviceSecret(context.Background(), tc.ctx)
			suite.Error(err)
		})
	}
	suite.mockJWTService.AssertNotCalled(suite.T(), "GenerateJWT")
}

func (suite *TokenBuilderTestSuite) TestBuildDeviceSecret_SigningFailurePropagates() {
	suite.mockJWTService.EXPECT().GenerateJWT(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).Return("", 0, &tidcommon.InternalServerError).Once()

	_, err := suite.newLogoutBuilder(120, nil).
		BuildDeviceSecret(context.Background(), deviceSecretCtx(&providers.OAuthClient{ClientID: logoutTestClientID}))

	suite.Error(err)
}

// testPaymentDetails is a granted detail as a refresh token carries it.
var testPaymentDetails = []providers.AuthorizationDetail{{
	Type: "payment_initiation", TypeID: "type-2", TypeVersion: 2,
	Value: json.RawMessage(`{"type":"payment_initiation","id":"d1"}`), Admitted: true,
}}

const (
	lifespanIssuer        = "https://example.com"
	lifespanValidity      = int64(1200)
	lifespanAgentClientID = "agent-client"
	lifespanUserID        = "user-1"
)

// newLifespanBuilder returns a builder that asks the given authority about every token it builds. It
// has no actor provider, so the builder reads no entity of its own.
func newLifespanBuilder(t *testing.T, governance providers.IdentityGovernanceProvider) (
	*tokenBuilder, *jwtmock.JWTServiceInterfaceMock) {
	jwtService := jwtmock.NewJWTServiceInterfaceMock(t)
	return &tokenBuilder{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{Issuer: lifespanIssuer, ValidityPeriod: 3600},
		},
		jwtService: jwtService,
		governance: governance,
	}, jwtService
}

// issuanceAuthority returns an authority that answers the issuance-plane check for each entity with
// its decision. An entity it is not told about is unexpected.
func issuanceAuthority(t *testing.T,
	decisions map[string]providers.AccessDecision) *identitygovernanceprovidermock.IdentityGovernanceProviderMock {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(t)
	for entityID, decision := range decisions {
		governance.EXPECT().EvaluateAccess(mock.Anything, entityID, providers.AccessPlaneIssuance,
			providers.AuthenticationMethod("")).Return(decision, nil).Once()
	}
	return governance
}

func admitted(notAfter time.Time) providers.AccessDecision {
	return providers.AccessDecision{Admitted: true, NotAfter: notAfter}
}

// expectSigned expects one token signed for sub with typ, and returns its exp: the issue time the builder
// passes plus the validity.
func expectSigned(jwtService *jwtmock.JWTServiceInterfaceMock, sub, typ, token string) *int64 {
	exp := new(int64)
	jwtService.On("GenerateJWTAt", mock.Anything, sub, lifespanIssuer, mock.Anything, mock.Anything,
		mock.Anything, typ, "").Run(func(args mock.Arguments) {
		*exp = args.Get(3).(time.Time).Unix() + args.Get(4).(int64)
	}).Return(token, time.Now().Unix(), nil)
	return exp
}

func agentClientApp() *providers.OAuthClient {
	return &providers.OAuthClient{
		ID:             lifespanAgentClientID,
		ClientID:       lifespanAgentClientID,
		EntityCategory: providers.EntityCategoryAgent,
	}
}

func (suite *TokenBuilderTestSuite) TestCapAtDeadline() {
	now := time.Unix(1_700_000_000, 600_000_000)
	tests := []struct {
		name     string
		notAfter time.Time
		validity int64
		ended    bool
	}{
		{name: "zero caps nothing", validity: lifespanValidity},
		{name: "a later end keeps the validity", notAfter: now.Add(time.Hour), validity: lifespanValidity},
		{name: "an earlier end shortens it to the end", notAfter: now.Add(5 * time.Minute), validity: 300},
		{name: "an end in the next second leaves one", notAfter: time.Unix(1_700_000_001, 0), validity: 1},
		{name: "an end within the current second refuses", notAfter: now.Add(200 * time.Millisecond), ended: true},
		{name: "a past end refuses", notAfter: now.Add(-time.Minute), ended: true},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			validity, live := capAtDeadline(now, lifespanValidity, tc.notAfter)

			suite.Equal(!tc.ended, live)
			suite.Equal(tc.validity, validity)
		})
	}
}

// The builder checks every party the access token names, by resource ID where the grant resolved one,
// and caps the token at the earliest lifespan end among them.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ChecksEveryPartyAndCapsAtTheEarliestEnd() {
	earliest := time.Now().Add(5 * time.Minute)
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: admitted(earliest.Add(time.Hour)),
		"subject-entity":      admitted(time.Time{}),
		"actor-entity":        admitted(earliest),
		"nested-agent":        admitted(time.Time{}),
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)
	exp := expectSigned(jwtService, "user@example.com", jwt.TokenTypeAccessToken, testAccessToken)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject:         "user@example.com",
		SubjectEntityID: "subject-entity",
		Audiences:       []string{"rs"},
		OAuthApp:        agentClientApp(),
		ValidityPeriod:  lifespanValidity,
		ActorClaims: &SubjectTokenClaims{
			Sub: "actor@example.com", EntityID: "actor-entity",
			NestedAct: map[string]interface{}{"sub": "nested-agent"},
		},
	})

	suite.Require().NoError(err)
	suite.Equal(earliest.Unix(), *exp)
}

// A party the authority does not admit, such as an expired agent, fails issuance without a token.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_RefusedPartyFailsIssuance() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: {Reason: providers.AccessRefusalReasonExpired},
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)

	token, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity,
	})

	suite.Nil(token)
	suite.ErrorIs(err, ErrIssuanceRefused)
	suite.NotErrorIs(err, ErrSessionEnded)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

// An authority that cannot decide fails issuance as a server error, never as a refused party.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_AuthorityFaultFailsIssuance() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	governance.EXPECT().EvaluateAccess(mock.Anything, lifespanAgentClientID, providers.AccessPlaneIssuance,
		providers.AuthenticationMethod("")).Return(providers.AccessDecision{}, &tidcommon.InternalServerError).Once()
	tb, jwtService := newLifespanBuilder(suite.T(), governance)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity,
	})

	suite.Require().Error(err)
	suite.NotErrorIs(err, ErrIssuanceRefused)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_NoAuthorityCapsNothing() {
	tb, jwtService := newLifespanBuilder(suite.T(), nil)
	jwtService.On("GenerateJWTAt", mock.Anything, lifespanAgentClientID, lifespanIssuer, mock.Anything,
		lifespanValidity, mock.Anything, jwt.TokenTypeAccessToken, "").Return(testAccessToken, time.Now().Unix(), nil)

	token, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity,
	})

	suite.Require().NoError(err)
	suite.Equal(lifespanValidity, token.ExpiresIn)
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_ChecksClientSubjectAndActor() {
	end := time.Now().Add(45 * time.Minute)
	earlier := time.Now().Add(30 * time.Minute).Unix()
	tests := []struct {
		name      string
		expiresAt int64
		exp       int64
	}{
		{"first issuance", 0, end.Unix()},
		{"rotation inherits a later expiry", time.Now().Add(time.Hour).Unix(), end.Unix()},
		{"rotation inherits an earlier expiry", earlier, earlier},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
				lifespanAgentClientID: admitted(end),
				"subject-entity":      admitted(time.Time{}),
			})
			tb, jwtService := newLifespanBuilder(suite.T(), governance)
			exp := expectSigned(jwtService, lifespanAgentClientID, jwt.TokenTypeRefreshToken, testRefreshToken)

			_, err := tb.BuildRefreshToken(suite.T().Context(), &RefreshTokenBuildContext{
				ClientID:           lifespanAgentClientID,
				AccessTokenSubject: "user@example.com",
				SubjectEntityID:    "subject-entity",
				ActorSub:           lifespanAgentClientID,
				OAuthApp:           agentClientApp(),
				ExpiresAt:          tc.expiresAt,
			})

			suite.Require().NoError(err)
			suite.Equal(tc.exp, *exp)
		})
	}
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_CapsAtSessionDeadline() {
	deadline := time.Now().Add(5 * time.Minute)
	tb, jwtService := newLifespanBuilder(suite.T(), nil)
	exp := expectSigned(jwtService, lifespanAgentClientID, jwt.TokenTypeAccessToken, testAccessToken)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity, SessionDeadline: deadline,
	})

	suite.Require().NoError(err)
	suite.Equal(deadline.Unix(), *exp)
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_PassedSessionDeadlineRefuses() {
	tb, jwtService := newLifespanBuilder(suite.T(), nil)

	token, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity, SessionDeadline: time.Now().Add(-time.Minute),
	})

	suite.Nil(token)
	suite.ErrorIs(err, ErrSessionEnded)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_CapsAtSessionDeadline() {
	deadline := time.Now().Add(2 * time.Minute)
	tb, jwtService := newLifespanBuilder(suite.T(), nil)
	exp := expectSigned(jwtService, "user123", jwt.TokenTypeIDJAG, "test-id-jag")

	_, err := tb.BuildIDJAG(suite.T().Context(), &IDJAGBuildContext{
		Subject: "user123", Audience: testIDJAGAud, OAuthApp: agentClientApp(), SessionDeadline: deadline,
	})

	suite.Require().NoError(err)
	suite.Equal(deadline.Unix(), *exp)
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_PassedSessionDeadlineRefuses() {
	tb, jwtService := newLifespanBuilder(suite.T(), nil)

	token, err := tb.BuildIDJAG(suite.T().Context(), &IDJAGBuildContext{
		Subject: "user123", Audience: testIDJAGAud, OAuthApp: agentClientApp(),
		SessionDeadline: time.Now().Add(-time.Minute),
	})

	suite.Nil(token)
	suite.ErrorIs(err, ErrSessionEnded)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_CapsAtSubjectTokenExpiry() {
	expiry := time.Now().Add(5 * time.Minute)
	tb, jwtService := newLifespanBuilder(suite.T(), nil)
	exp := expectSigned(jwtService, lifespanAgentClientID, jwt.TokenTypeAccessToken, testAccessToken)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity, SubjectTokenExpiry: expiry,
	})

	suite.Require().NoError(err)
	suite.Equal(expiry.Unix(), *exp)
}

func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ExpiredSubjectTokenRefuses() {
	tb, jwtService := newLifespanBuilder(suite.T(), nil)

	token, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanAgentClientID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity, SubjectTokenExpiry: time.Now().Add(-time.Second),
	})

	suite.Nil(token)
	suite.ErrorIs(err, ErrTokenExpired)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_CapsAtSessionDeadline() {
	deadline := time.Now().Add(45 * time.Minute)
	earlier := time.Now().Add(30 * time.Minute).Unix()
	tests := []struct {
		name      string
		expiresAt int64
		exp       int64
	}{
		{"first issuance", 0, deadline.Unix()},
		{"rotation inherits a later expiry", time.Now().Add(time.Hour).Unix(), deadline.Unix()},
		{"rotation inherits an earlier expiry", earlier, earlier},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tb, jwtService := newLifespanBuilder(suite.T(), nil)
			exp := expectSigned(jwtService, lifespanAgentClientID, jwt.TokenTypeRefreshToken, testRefreshToken)

			_, err := tb.BuildRefreshToken(suite.T().Context(), &RefreshTokenBuildContext{
				ClientID: lifespanAgentClientID, AccessTokenSubject: "user@example.com", OAuthApp: agentClientApp(),
				ExpiresAt: tc.expiresAt, SessionDeadline: deadline,
			})

			suite.Require().NoError(err)
			suite.Equal(tc.exp, *exp)
		})
	}
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_PassedSessionDeadlineRefuses() {
	tb, jwtService := newLifespanBuilder(suite.T(), nil)

	token, err := tb.BuildRefreshToken(suite.T().Context(), &RefreshTokenBuildContext{
		ClientID: lifespanAgentClientID, AccessTokenSubject: "user@example.com", OAuthApp: agentClientApp(),
		SessionDeadline: time.Now().Add(-time.Minute),
	})

	suite.Nil(token)
	suite.ErrorIs(err, ErrSessionEnded)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildRefreshToken_RefusedSubjectFailsIssuance() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: admitted(time.Time{}),
		"subject-entity":      {},
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)

	_, err := tb.BuildRefreshToken(suite.T().Context(), &RefreshTokenBuildContext{
		ClientID: lifespanAgentClientID, AccessTokenSubject: "user@example.com", SubjectEntityID: "subject-entity",
		OAuthApp: agentClientApp(),
	})

	suite.ErrorIs(err, ErrIssuanceRefused)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_ChecksClientAndSubject() {
	end := time.Now().Add(5 * time.Minute)
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		"app":          admitted(time.Time{}),
		"agent-entity": admitted(end),
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)
	exp := expectSigned(jwtService, "agent@example.com", jwt.TokenTypeJWT, testIDToken)

	_, err := tb.BuildIDToken(suite.T().Context(), &IDTokenBuildContext{
		Subject:         "agent@example.com",
		SubjectEntityID: "agent-entity",
		Audience:        "app-client",
		OAuthApp:        &providers.OAuthClient{ID: "app", ClientID: "app-client"},
	})

	suite.Require().NoError(err)
	suite.Equal(end.Unix(), *exp)
}

func (suite *TokenBuilderTestSuite) TestBuildIDToken_RefusedSubjectFailsIssuance() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		"agent-subject": {Reason: providers.AccessRefusalReasonExpired},
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)

	_, err := tb.BuildIDToken(suite.T().Context(), &IDTokenBuildContext{
		Subject: "agent@example.com", SubjectEntityID: "agent-subject", Audience: "app-client",
	})

	suite.ErrorIs(err, ErrIssuanceRefused)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

func idjagClientApp() *providers.OAuthClient {
	app := agentClientApp()
	app.Token = &providers.OAuthTokenConfig{IDJAG: &providers.IDJAGConfig{ValidityPeriod: lifespanValidity}}
	return app
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_ChecksClientAndSubject() {
	end := time.Now().Add(5 * time.Minute)
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: admitted(end),
		lifespanUserID:        admitted(time.Time{}),
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)
	exp := expectSigned(jwtService, lifespanUserID, jwt.TokenTypeIDJAG, testAccessToken)

	_, err := tb.BuildIDJAG(suite.T().Context(), &IDJAGBuildContext{
		Subject: lifespanUserID, Audience: "rs", ClientID: lifespanAgentClientID, OAuthApp: idjagClientApp(),
	})

	suite.Require().NoError(err)
	suite.Equal(end.Unix(), *exp)
}

func (suite *TokenBuilderTestSuite) TestBuildIDJAG_RefusedClientFailsIssuance() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: {Reason: providers.AccessRefusalReasonExpired},
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)

	token, err := tb.BuildIDJAG(suite.T().Context(), &IDJAGBuildContext{
		Subject: lifespanUserID, Audience: "rs", ClientID: lifespanAgentClientID, OAuthApp: idjagClientApp(),
	})

	suite.Nil(token)
	suite.ErrorIs(err, ErrIssuanceRefused)
	jwtService.AssertNotCalled(suite.T(), "GenerateJWTAt")
}

// Within one token request an entity named by several tokens is checked once.
func (suite *TokenBuilderTestSuite) TestAdmitAndCap_MemoizesDecisionsPerRequest() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: admitted(time.Time{}),
		lifespanUserID:        admitted(time.Time{}),
	})
	tb, _ := newLifespanBuilder(suite.T(), governance)
	ctx := WithIssuanceDecisions(suite.T().Context())

	for range 3 {
		_, _, err := tb.admitAndCap(ctx, time.Now(), lifespanValidity, lifespanAgentClientID, lifespanUserID)
		suite.Require().NoError(err)
	}
}

// Without a request memo, and after a fault, every build asks the authority again.
func (suite *TokenBuilderTestSuite) TestAdmitAndCap_AsksAgainWithoutMemoOrAfterFault() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	governance.EXPECT().EvaluateAccess(mock.Anything, lifespanAgentClientID, providers.AccessPlaneIssuance,
		providers.AuthenticationMethod("")).Return(providers.AccessDecision{}, &tidcommon.InternalServerError).Once()
	governance.EXPECT().EvaluateAccess(mock.Anything, lifespanAgentClientID, providers.AccessPlaneIssuance,
		providers.AuthenticationMethod("")).Return(admitted(time.Time{}), nil).Twice()
	tb, _ := newLifespanBuilder(suite.T(), governance)
	memoized := WithIssuanceDecisions(suite.T().Context())

	_, _, err := tb.admitAndCap(memoized, time.Now(), lifespanValidity, lifespanAgentClientID)
	suite.Require().Error(err)
	_, _, err = tb.admitAndCap(memoized, time.Now(), lifespanValidity, lifespanAgentClientID)
	suite.Require().NoError(err)
	_, _, err = tb.admitAndCap(suite.T().Context(), time.Now(), lifespanValidity, lifespanAgentClientID)
	suite.Require().NoError(err)
}

// A subject the grant did not resolve to a local entity, such as an external issuer's sub that equals a
// local entity's ID, is not checked: only the client is.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_UnresolvedSubjectIsNotChecked() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: admitted(time.Time{}),
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)
	jwtService.On("GenerateJWTAt", mock.Anything, lifespanUserID, lifespanIssuer, mock.Anything, lifespanValidity,
		mock.Anything, jwt.TokenTypeAccessToken, "").Return(testAccessToken, time.Now().Unix(), nil)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanUserID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity, ActorClaims: &SubjectTokenClaims{Sub: "external-actor"},
	})

	suite.Require().NoError(err)
}

// A nested actor this server recorded is checked; one an external issuer named is not, even when its sub
// equals a local entity's ID.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ChecksOnlyLocallyRecordedNestedActors() {
	governance := issuanceAuthority(suite.T(), map[string]providers.AccessDecision{
		lifespanAgentClientID: admitted(time.Time{}),
		"actor-entity":        admitted(time.Time{}),
		"local-nested":        admitted(time.Time{}),
		"issued-here":         admitted(time.Time{}),
	})
	tb, jwtService := newLifespanBuilder(suite.T(), governance)
	jwtService.On("GenerateJWTAt", mock.Anything, lifespanUserID, lifespanIssuer, mock.Anything, lifespanValidity,
		mock.Anything, jwt.TokenTypeAccessToken, "").Return(testAccessToken, time.Now().Unix(), nil)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanUserID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		ValidityPeriod: lifespanValidity,
		ActorClaims: &SubjectTokenClaims{
			Sub: "actor@example.com", EntityID: "actor-entity",
			NestedAct: map[string]interface{}{
				"sub": "local-nested",
				"act": map[string]interface{}{
					"sub": "external-equal-to-local", "iss": "https://external-idp.example.com",
					"act": map[string]interface{}{"sub": "issued-here", "iss": lifespanIssuer},
				},
			},
		},
	})

	suite.Require().NoError(err)
}

// The acting agent's lifespan end rides in the act claim, in Unix seconds, so a resource server that
// sees only an on-behalf-of token can tell when the agent stops acting.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ActClaimCarriesActorSubValidUntil() {
	actorEnd := time.Now().Add(time.Hour).Truncate(time.Second)
	tests := []struct {
		name     string
		actor    *SubjectTokenClaims
		oauthApp *providers.OAuthClient
		decision map[string]providers.AccessDecision
		want     bool
	}{
		{
			name:     "actor token agent with a bounded lifespan",
			actor:    &SubjectTokenClaims{Sub: "actor@example.com", EntityID: "actor-entity"},
			oauthApp: &providers.OAuthClient{ID: "app-1", ClientID: "app-1"},
			decision: map[string]providers.AccessDecision{
				"app-1": admitted(time.Time{}), "actor-entity": admitted(actorEnd),
			},
			want: true,
		},
		{
			name:     "client acting as the actor",
			actor:    &SubjectTokenClaims{Sub: lifespanAgentClientID},
			oauthApp: agentClientApp(),
			decision: map[string]providers.AccessDecision{lifespanAgentClientID: admitted(actorEnd)},
			want:     true,
		},
		{
			name:     "client acting as the actor in a token this server issued",
			actor:    &SubjectTokenClaims{Sub: lifespanAgentClientID, Iss: lifespanIssuer},
			oauthApp: agentClientApp(),
			decision: map[string]providers.AccessDecision{lifespanAgentClientID: admitted(actorEnd)},
			want:     true,
		},
		{
			name:     "external actor whose sub equals the client ID",
			actor:    &SubjectTokenClaims{Sub: lifespanAgentClientID, Iss: "https://external.example.com"},
			oauthApp: agentClientApp(),
			decision: map[string]providers.AccessDecision{lifespanAgentClientID: admitted(actorEnd)},
		},
		{
			name:     "unbounded actor",
			actor:    &SubjectTokenClaims{Sub: "actor@example.com", EntityID: "actor-entity"},
			oauthApp: &providers.OAuthClient{ID: "app-1", ClientID: "app-1"},
			decision: map[string]providers.AccessDecision{
				"app-1": admitted(time.Time{}), "actor-entity": admitted(time.Time{}),
			},
		},
		{
			name:     "actor with no local identity",
			actor:    &SubjectTokenClaims{Sub: "external-actor"},
			oauthApp: &providers.OAuthClient{ID: "app-1", ClientID: "app-1"},
			decision: map[string]providers.AccessDecision{"app-1": admitted(time.Time{})},
		},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tb, jwtService := newLifespanBuilder(suite.T(), issuanceAuthority(suite.T(), tc.decision))
			var claims map[string]interface{}
			jwtService.On("GenerateJWTAt", mock.Anything, lifespanUserID, lifespanIssuer, mock.Anything,
				mock.Anything, mock.Anything, jwt.TokenTypeAccessToken, "").
				Run(func(args mock.Arguments) { claims = args.Get(5).(map[string]interface{}) }).
				Return(testAccessToken, time.Now().Unix(), nil)

			_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
				Subject: lifespanUserID, Audiences: []string{"rs"}, OAuthApp: tc.oauthApp,
				ValidityPeriod: lifespanValidity, ActorClaims: tc.actor,
			})

			suite.Require().NoError(err)
			act, _ := claims["act"].(map[string]interface{})
			suite.Require().NotNil(act)
			if tc.want {
				suite.Equal(actorEnd.Unix(), act[constants.ClaimSubValidUntil])
			} else {
				suite.NotContains(act, constants.ClaimSubValidUntil)
			}
			suite.NotContains(claims, constants.ClaimSubValidUntil)
		})
	}
}

// The actor's sub_type rides in the act claim, with the same values and source as the top-level claim,
// so a resource server can tell an acting agent from an acting application without a lookup. It is
// left out for an actor this server cannot classify.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_ActClaimCarriesActorSubType() {
	appClient := &providers.OAuthClient{
		ID: "app-1", ClientID: "app-1", EntityCategory: providers.EntityCategoryApp,
	}
	tests := []struct {
		name     string
		actor    *SubjectTokenClaims
		oauthApp *providers.OAuthClient
		lookup   *providers.Entity // entity the actor provider returns for "actor-entity"; nil for no lookup
		want     string            // expected act.sub_type; "" when the claim must be absent
	}{
		{
			name:     "agent client acting as the actor",
			actor:    &SubjectTokenClaims{Sub: lifespanAgentClientID},
			oauthApp: agentClientApp(),
			want:     constants.SubTypeAgent,
		},
		{
			name:     "application client acting as the actor",
			actor:    &SubjectTokenClaims{Sub: "app-1"},
			oauthApp: appClient,
			want:     constants.SubTypeApp,
		},
		{
			name:     "actor token agent resolved to a local entity",
			actor:    &SubjectTokenClaims{Sub: "actor@example.com", EntityID: "actor-entity"},
			oauthApp: appClient,
			lookup:   &providers.Entity{ID: "actor-entity", Category: providers.EntityCategoryAgent},
			want:     constants.SubTypeAgent,
		},
		{
			name: "actor token agent with the category the handler already found",
			actor: &SubjectTokenClaims{
				Sub: "actor@example.com", EntityID: "actor-entity",
				EntityCategory: string(providers.EntityCategoryAgent),
			},
			oauthApp: appClient,
			want:     constants.SubTypeAgent,
		},
		{
			name:     "actor token user is not a client identity class",
			actor:    &SubjectTokenClaims{Sub: "actor@example.com", EntityID: "actor-entity"},
			oauthApp: appClient,
			lookup:   &providers.Entity{ID: "actor-entity", Category: providers.EntityCategoryUser},
		},
		{
			name:     "external actor whose sub equals the client ID",
			actor:    &SubjectTokenClaims{Sub: lifespanAgentClientID, Iss: "https://external.example.com"},
			oauthApp: agentClientApp(),
		},
		{
			name: "actor issued here for an external identity provider's subject equal to the client ID",
			actor: &SubjectTokenClaims{
				Sub: lifespanAgentClientID, Iss: lifespanIssuer, SourceIDP: "https://idp.example.com",
			},
			oauthApp: agentClientApp(),
		},
		{
			name:     "actor with no local identity",
			actor:    &SubjectTokenClaims{Sub: "external-actor"},
			oauthApp: appClient,
		},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			tb, jwtService := newLifespanBuilder(suite.T(), nil)
			actors := actorprovidermock.NewActorProviderMock(suite.T())
			if tc.lookup != nil {
				actors.On("GetActor", mock.Anything, "actor-entity").
					Return(tc.lookup, (*tidcommon.ServiceError)(nil))
			}
			// The builder also resolves the subject (and, for some actors, the actor's own ID) for
			// observability; those lookups find no entity here.
			actors.On("GetActor", mock.Anything, mock.Anything).
				Return((*providers.Entity)(nil), (*tidcommon.ServiceError)(nil)).Maybe()
			tb.actorProvider = actors

			var claims map[string]interface{}
			jwtService.On("GenerateJWTAt", mock.Anything, lifespanUserID, lifespanIssuer, mock.Anything,
				mock.Anything, mock.Anything, jwt.TokenTypeAccessToken, "").
				Run(func(args mock.Arguments) { claims = args.Get(5).(map[string]interface{}) }).
				Return(testAccessToken, time.Now().Unix(), nil)

			_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
				Subject: lifespanUserID, Audiences: []string{"rs"}, OAuthApp: tc.oauthApp,
				GrantType: string(providers.GrantTypeTokenExchange), ActorClaims: tc.actor,
			})

			suite.Require().NoError(err)
			act, _ := claims["act"].(map[string]interface{})
			suite.Require().NotNil(act)
			if tc.want != "" {
				suite.Equal(tc.want, act[constants.ClaimSubType])
			} else {
				suite.NotContains(act, constants.ClaimSubType)
			}
			suite.NotContains(claims, constants.ClaimSubType, "an on-behalf-of token carries no top-level sub_type")
		})
	}
}

// A nested actor keeps the sub_type the earlier token carried, beside the current actor's own.
func (suite *TokenBuilderTestSuite) TestBuildAccessToken_NestedActKeepsEarlierActorSubType() {
	tb, jwtService := newLifespanBuilder(suite.T(), nil)
	var claims map[string]interface{}
	jwtService.On("GenerateJWTAt", mock.Anything, lifespanUserID, lifespanIssuer, mock.Anything,
		mock.Anything, mock.Anything, jwt.TokenTypeAccessToken, "").
		Run(func(args mock.Arguments) { claims = args.Get(5).(map[string]interface{}) }).
		Return(testAccessToken, time.Now().Unix(), nil)

	_, err := tb.BuildAccessToken(suite.T().Context(), &AccessTokenBuildContext{
		Subject: lifespanUserID, Audiences: []string{"rs"}, OAuthApp: agentClientApp(),
		GrantType: string(providers.GrantTypeTokenExchange),
		ActorClaims: &SubjectTokenClaims{
			Sub:       lifespanAgentClientID,
			NestedAct: map[string]interface{}{"sub": "agent-1", "sub_type": constants.SubTypeAgent},
		},
	})

	suite.Require().NoError(err)
	act, _ := claims["act"].(map[string]interface{})
	suite.Require().NotNil(act)
	suite.Equal(constants.SubTypeAgent, act[constants.ClaimSubType])
	nested, _ := act["act"].(map[string]interface{})
	suite.Require().NotNil(nested)
	suite.Equal(constants.SubTypeAgent, nested[constants.ClaimSubType])
}
