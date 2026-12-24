// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	"context"
	"encoding/json"
	"testing"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/attributecache"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/system/config"
	syscontext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/attributecachemock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

func (suite *UtilsTestSuite) SetupTest() {
	config.ResetServerRuntime()

	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)
}

func (suite *UtilsTestSuite) TestReservedAccessTokenClaimNames_IncludesAuthorizationDetails() {
	reserved := ReservedAccessTokenClaimNames()

	assert.True(suite.T(), reserved[constants.ClaimAuthorizationDetails])
	assert.True(suite.T(), builderOwnedClaimNames()[constants.ClaimAuthorizationDetails])
}

func (suite *UtilsTestSuite) TestIDJAGIdentityClaims_WithoutIDTokenConfiguration() {
	attrs := map[string]interface{}{"email": "user@example.com"}
	tests := []struct {
		name     string
		oauthApp *providers.OAuthClient
	}{
		{"no client", nil},
		{"no token configuration", &providers.OAuthClient{}},
		{"no ID token configuration", &providers.OAuthClient{Token: &providers.OAuthTokenConfig{}}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			assert.Empty(suite.T(), idjagIdentityClaims(attrs, tc.oauthApp))
		})
	}
}

func (suite *UtilsTestSuite) TestJoinScopes_WithMultipleScopes() {
	scopes := []string{"read", "write", "admin"}
	result := JoinScopes(scopes)

	assert.Equal(suite.T(), "read write admin", result)
}

func (suite *UtilsTestSuite) TestJoinScopes_WithSingleScope() {
	scopes := []string{"read"}
	result := JoinScopes(scopes)

	assert.Equal(suite.T(), "read", result)
}

func (suite *UtilsTestSuite) TestJoinScopes_WithEmptySlice() {
	scopes := []string{}
	result := JoinScopes(scopes)

	assert.Equal(suite.T(), "", result)
}

func (suite *UtilsTestSuite) TestJoinScopes_WithNilSlice() {
	scopes := []string(nil)
	result := JoinScopes(scopes)

	assert.Equal(suite.T(), "", result)
}

// ============================================================================
// getStandardJWTClaims Tests
// ============================================================================

func (suite *UtilsTestSuite) TestgetStandardJWTClaims_ContainsAllStandardClaims() {
	claims := getStandardJWTClaims()

	assert.True(suite.T(), claims["sub"])
	assert.True(suite.T(), claims["iss"])
	assert.True(suite.T(), claims["aud"])
	assert.True(suite.T(), claims["exp"])
	assert.True(suite.T(), claims["nbf"])
	assert.True(suite.T(), claims["iat"])
	assert.True(suite.T(), claims["jti"])
	assert.True(suite.T(), claims["scope"])
	assert.True(suite.T(), claims["client_id"])
	assert.True(suite.T(), claims["act"])
}

func (suite *UtilsTestSuite) TestgetStandardJWTClaims_ReturnsNewMap() {
	claims1 := getStandardJWTClaims()
	claims2 := getStandardJWTClaims()

	// Should be independent - modifying one shouldn't affect the other
	claims1["test"] = true
	assert.NotContains(suite.T(), claims2, "test")
}

func (suite *UtilsTestSuite) TestExtractUserAttributes_WithStandardClaimsOnly() {
	claims := map[string]interface{}{
		"sub":   "user123",
		"iss":   "https://thunder.io",
		"aud":   "app123",
		"exp":   1234567890,
		"scope": "read write",
	}

	result := ExtractUserAttributes(claims)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestExtractUserAttributes_WithCustomClaims() {
	claims := map[string]interface{}{
		"sub":    "user123",
		"iss":    "https://thunder.io",
		"aud":    "app123",
		"exp":    1234567890,
		"scope":  "read write",
		"name":   "John Doe",
		"email":  "john@example.com",
		"groups": []string{"admin", "user"},
	}

	result := ExtractUserAttributes(claims)

	assert.Equal(suite.T(), "John Doe", result["name"])
	assert.Equal(suite.T(), "john@example.com", result["email"])
	assert.Equal(suite.T(), []string{"admin", "user"}, result["groups"])
	assert.NotContains(suite.T(), result, "sub")
	assert.NotContains(suite.T(), result, "iss")
	assert.NotContains(suite.T(), result, "aud")
	assert.NotContains(suite.T(), result, "exp")
	assert.NotContains(suite.T(), result, "scope")
}

func (suite *UtilsTestSuite) TestExtractUserAttributes_WithRefreshTokenSpecificClaims() {
	claims := map[string]interface{}{
		"sub":                          "user123",
		"iss":                          "https://thunder.io",
		"aud":                          "app123",
		"exp":                          1234567890,
		"scope":                        "read write",
		"grant_type":                   "authorization_code",
		"access_token_sub":             "user123",
		"access_token_aud":             "app123",
		"access_token_user_attributes": map[string]interface{}{"name": "John"},
		"name":                         "John Doe",
		"email":                        "john@example.com",
	}

	result := ExtractUserAttributes(claims)

	// Should include refresh token specific claims as they're not standard JWT claims
	assert.Equal(suite.T(), "John Doe", result["name"])
	assert.Equal(suite.T(), "john@example.com", result["email"])
	assert.Equal(suite.T(), "authorization_code", result["grant_type"])
	assert.Equal(suite.T(), "user123", result["access_token_sub"])
	assert.Equal(suite.T(), "app123", result["access_token_aud"])
}

func (suite *UtilsTestSuite) TestExtractUserAttributes_EmptyClaims() {
	claims := map[string]interface{}{}

	result := ExtractUserAttributes(claims)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestExtractUserAttributes_NilClaims() {
	claims := map[string]interface{}(nil)

	result := ExtractUserAttributes(claims)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestextractInt64Claim_WithIntType() {
	claims := map[string]interface{}{
		"iat": int(1234567890),
	}

	result, err := extractInt64Claim(claims, "iat")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), int64(1234567890), result)
}

func (suite *UtilsTestSuite) TestextractInt64Claim_WithInt64Type() {
	claims := map[string]interface{}{
		"iat": int64(1234567890),
	}

	result, err := extractInt64Claim(claims, "iat")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), int64(1234567890), result)
}

func (suite *UtilsTestSuite) TestextractInt64Claim_WithInvalidType() {
	claims := map[string]interface{}{
		"iat": "not-a-number",
	}

	result, err := extractInt64Claim(claims, "iat")

	assert.Error(suite.T(), err)
	assert.Equal(suite.T(), int64(0), result)
	assert.Contains(suite.T(), err.Error(), "not a number")
}

func (suite *UtilsTestSuite) TestParseScopes_WithMultipleSpaces() {
	scopeString := "read  write   admin"
	result := ParseScopes(scopeString)

	assert.Equal(suite.T(), []string{"read", "write", "admin"}, result)
}

func (suite *UtilsTestSuite) TestParseScopes_WithLeadingTrailingSpaces() {
	scopeString := "  read write  "
	result := ParseScopes(scopeString)

	assert.Equal(suite.T(), []string{"read", "write"}, result)
}

func (suite *UtilsTestSuite) TestParseScopes_WithSingleScope() {
	scopeString := "read"
	result := ParseScopes(scopeString)

	assert.Equal(suite.T(), []string{"read"}, result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithValidScope() {
	claims := map[string]interface{}{
		"scope": "read write admin",
	}

	result := extractScopesFromClaims(claims, false)

	assert.Equal(suite.T(), []string{"read", "write", "admin"}, result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithEmptyScopeString() {
	claims := map[string]interface{}{
		"scope": "", // Empty string
	}

	result := extractScopesFromClaims(claims, false)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithInvalidScopeType() {
	claims := map[string]interface{}{
		"scope": 12345, // Invalid type (not string)
	}

	result := extractScopesFromClaims(claims, false)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithNoScopeButAuthorizedPermissions_IsAuthAssertion() {
	claims := map[string]interface{}{
		"authorized_permissions": "read:documents write:documents",
	}

	result := extractScopesFromClaims(claims, true)

	assert.Equal(suite.T(), []string{"read:documents", "write:documents"}, result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithNoScopeButAuthorizedPermissions_NotAuthAssertion() {
	claims := map[string]interface{}{
		"authorized_permissions": "read:documents write:documents",
	}

	result := extractScopesFromClaims(claims, false)

	assert.Empty(suite.T(), result) // Should not use authorized_permissions when not auth assertion
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithEmptyScopeButAuthorizedPermissions_IsAuthAssertion() {
	claims := map[string]interface{}{
		"scope":                  "", // Empty scope
		"authorized_permissions": "read write",
	}

	result := extractScopesFromClaims(claims, true)

	assert.Equal(suite.T(), []string{"read", "write"}, result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithEmptyAuthorizedPermissions_IsAuthAssertion() {
	claims := map[string]interface{}{
		"authorized_permissions": "", // Empty string
	}

	result := extractScopesFromClaims(claims, true)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithInvalidAuthorizedPermissionsType_IsAuthAssertion() {
	claims := map[string]interface{}{
		"authorized_permissions": 12345, // Invalid type (not string)
	}

	result := extractScopesFromClaims(claims, true)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_WithNoScopeAndNoAuthorizedPermissions() {
	claims := map[string]interface{}{
		// No scope or authorized_permissions
	}

	result := extractScopesFromClaims(claims, true)

	assert.Empty(suite.T(), result)
}

func (suite *UtilsTestSuite) TestextractScopesFromClaims_ScopeTakesPriorityOverAuthorizedPermissions() {
	claims := map[string]interface{}{
		"scope":                  "openid profile",
		"authorized_permissions": "read:documents write:documents",
	}

	result := extractScopesFromClaims(claims, true)

	// Scope should take priority
	assert.Equal(suite.T(), []string{"openid", "profile"}, result)
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_GetAttributeCacheError() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return error
	serverErr := &tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "CACHE_NOT_FOUND",
		Error: tidcommon.I18nMessage{
			Key:          "cache_not_found",
			DefaultValue: "Cache not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "cache_not_found_desc",
			DefaultValue: "cache not found",
		},
	}
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(nil, serverErr)

	_, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		[]string{constants.ClaimUserType}, "cache-key-123")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to fetch attribute cache")

	mockAttrCacheService.AssertExpectations(suite.T())
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_EmptyCacheKey() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// When cache key is empty, no cache lookup should happen
	attrs, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		[]string{constants.ClaimUserType}, "")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	assert.Empty(suite.T(), attrs) // No attributes when cache key is empty and no claims allowed

	// Verify GetAttributeCache was NOT called
	mockAttrCacheService.AssertNotCalled(suite.T(), "GetAttributeCache", mock.Anything, mock.Anything)
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_NilCacheAttributes() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return cache with nil attributes — must be treated as an error
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(&attributecache.AttributeCache{
			ID:         "cache-key-123",
			Attributes: nil,
		}, nil)

	allowedClaims := []string{constants.ClaimUserType}
	_, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		allowedClaims, "cache-key-123")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "attribute cache not found for key")

	mockAttrCacheService.AssertExpectations(suite.T())
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_EmptyAllowedClaims() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return cached attributes
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(&attributecache.AttributeCache{
			ID: "cache-key-123",
			Attributes: map[string]interface{}{
				"email":                 "test@example.com",
				constants.ClaimUserType: "local",
				constants.ClaimOUID:     "ou-123",
			},
		}, nil)

	// Empty allowedClaims - no claims should be returned
	attrs, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		[]string{}, "cache-key-123")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	// No attributes should be present when allowedClaims is empty
	assert.Empty(suite.T(), attrs)

	mockAttrCacheService.AssertExpectations(suite.T())
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_RawJWTIncludedRegardlessOfAllowedClaims() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return a cache holding only the opaque JWT pseudo-claim
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(&attributecache.AttributeCache{
			ID: "cache-key-123",
			Attributes: map[string]interface{}{
				providers.RawJWTAttributeKey: "header.payload.signature",
			},
		}, nil)

	// Empty allowedClaims — _jwt is not a configured claim, so it must still come through
	attrs, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		[]string{}, "cache-key-123")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "header.payload.signature", attrs[providers.RawJWTAttributeKey])

	mockAttrCacheService.AssertExpectations(suite.T())
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_NilAllowedClaims() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return cached attributes
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(&attributecache.AttributeCache{
			ID: "cache-key-123",
			Attributes: map[string]interface{}{
				"email":                 "test@example.com",
				constants.ClaimUserType: "local",
				constants.ClaimOUID:     "ou-123",
			},
		}, nil)

	// Nil allowedClaims - no claims should be returned
	attrs, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		nil, "cache-key-123")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	// No attributes should be present when allowedClaims is nil
	assert.Empty(suite.T(), attrs)

	mockAttrCacheService.AssertExpectations(suite.T())
}

func (suite *UtilsTestSuite) TestFetchUserAttributes_CacheWithoutUserType() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return cache without userType
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(&attributecache.AttributeCache{
			ID: "cache-key-123",
			Attributes: map[string]interface{}{
				"email":             "test@example.com",
				constants.ClaimOUID: "ou-123",
			},
		}, nil)

	allowedClaims := []string{constants.ClaimUserType, constants.ClaimOUID}
	attrs, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		allowedClaims, "cache-key-123")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	// userType should not be present since it's not in cache
	assert.Nil(suite.T(), attrs[constants.ClaimUserType])
	// ouId should be present
	assert.Equal(suite.T(), "ou-123", attrs[constants.ClaimOUID])

	mockAttrCacheService.AssertExpectations(suite.T())
}

//nolint:dupl // Similar test structure but different scenario (cache without OUID)
func (suite *UtilsTestSuite) TestFetchUserAttributes_CacheWithoutOUID() {
	mockAttrCacheService := attributecachemock.NewAttributeCacheServiceInterfaceMock(suite.T())

	// Mock GetAttributeCache to return cache without OUID
	mockAttrCacheService.On("GetAttributeCache", mock.Anything, "cache-key-123").
		Return(&attributecache.AttributeCache{
			ID: "cache-key-123",
			Attributes: map[string]interface{}{
				"email":                 "test@example.com",
				constants.ClaimUserType: "local",
			},
		}, nil)

	allowedClaims := []string{constants.ClaimUserType, constants.ClaimOUID}
	attrs, err := FetchUserAttributes(context.Background(), mockAttrCacheService,
		allowedClaims, "cache-key-123")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), attrs)
	// userType should be present
	assert.Equal(suite.T(), "local", attrs[constants.ClaimUserType])
	// ouId should not be present since it's not in cache
	assert.Nil(suite.T(), attrs[constants.ClaimOUID])

	mockAttrCacheService.AssertExpectations(suite.T())
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_RefreshToken_WithServerLevelConfig() {
	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
	}
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
		OAuth: engineconfig.OAuthConfig{
			RefreshToken: engineconfig.RefreshTokenConfig{
				ValidityPeriod: 86400,
			},
		},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeRefresh, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(86400), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_RefreshToken_WithoutServerLevelConfig() {
	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
	}
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeRefresh, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(3600), result.ValidityPeriod)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_RefreshToken_WithNilOAuthApp() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
		OAuth: engineconfig.OAuthConfig{
			RefreshToken: engineconfig.RefreshTokenConfig{
				ValidityPeriod: 604800,
			},
		},
	}

	result := ResolveTokenConfig(cfg, nil, TokenTypeRefresh, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(604800), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_RefreshToken_WithTokenConfig() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
		OAuth: engineconfig.OAuthConfig{
			RefreshToken: engineconfig.RefreshTokenConfig{
				ValidityPeriod: 86400,
			},
		},
	}

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token:    &providers.OAuthTokenConfig{},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeRefresh, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(86400), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_AccessToken_WithNilOAuthApp() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	result := ResolveTokenConfig(cfg, nil, TokenTypeAccess, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(3600), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_AccessToken_WithNilToken() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token:    nil,
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeAccess, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(3600), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_AccessToken_WithAppLevelConfig() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{
					ValidityPeriod: 7200,
				},
			},
		},
	}

	result := ResolveTokenConfig(
		cfg, oauthApp, TokenTypeAccess, oauthApp.UserAccessTokenConfig().ValidityPeriodOrZero())

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(7200), result.ValidityPeriod)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_IDToken_WithNilOAuthApp() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	result := ResolveTokenConfig(cfg, nil, TokenTypeID, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(3600), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_IDToken_WithNilToken() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token:    nil,
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeID, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(3600), result.ValidityPeriod)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_IDToken_WithAppLevelConfig() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			IDToken: &providers.IDTokenConfig{
				ValidityPeriod: 1800,
			},
		},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeID, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), int64(1800), result.ValidityPeriod)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_WithCustomIssuer_NilOAuthApp() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	result := ResolveTokenConfig(cfg, nil, TokenTypeAccess, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_WithTokenConfig_UsesServerIssuer() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
	}

	oauthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token:    &providers.OAuthTokenConfig{},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeAccess, 0)

	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "https://thunder.io", result.Issuer)
}

const (
	testBCCAppID = "app-123"
	testBCCOUID  = "ou-456"
)

func newOAuthAppForClientAttributes(ouID string) *providers.OAuthClient {
	return newOAuthAppForClientAttributesWith(ouID,
		[]string{constants.ClaimOUID, constants.ClaimOUName, constants.ClaimOUHandle})
}

func newOAuthAppForClientAttributesWith(ouID string, clientAttributes []string) *providers.OAuthClient {
	return &providers.OAuthClient{
		ID:   testBCCAppID,
		OUID: ouID,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				ClientConfig: &providers.AccessTokenSubConfig{Attributes: clientAttributes},
			},
		},
	}
}

// The organization claims name the organization the token is for. When the request named one
// through /ou/{ouId}, that is the accessing unit rather than the application's own: an M2M service
// acting for a customer must not stamp its own organization onto that customer's token.
func (suite *UtilsTestSuite) TestBuildClientEffectiveOUAttributes_TheAccessingOUWins() {
	const accessingOUID = "customer-a"
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	ous.On("GetOrganizationUnit", mock.Anything, accessingOUID).Return(providers.OrganizationUnit{
		ID: accessingOUID, Name: "Customer A", Handle: "customer-a",
	}, (*tidcommon.ServiceError)(nil))

	ctx := syscontext.WithAccessingOUID(context.Background(), accessingOUID)
	claims, err := BuildClientEffectiveOUAttributes(ctx, newOAuthAppForClientAttributes(testBCCOUID), ous)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), accessingOUID, claims[constants.ClaimOUID])
	assert.Equal(suite.T(), "Customer A", claims[constants.ClaimOUName])
	ous.AssertNotCalled(suite.T(), "GetOrganizationUnit", mock.Anything, testBCCOUID)
}

// An application with no organization unit of its own still answers for one the request named,
// which is why the two guards are separate rather than one combined check.
func (suite *UtilsTestSuite) TestBuildClientEffectiveOUAttributes_AnOUlessAppAnswersForTheAccessingOU() {
	const accessingOUID = "customer-a"
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	ous.On("GetOrganizationUnit", mock.Anything, accessingOUID).Return(providers.OrganizationUnit{
		ID: accessingOUID, Name: "Customer A",
	}, (*tidcommon.ServiceError)(nil))

	ctx := syscontext.WithAccessingOUID(context.Background(), accessingOUID)
	claims, err := BuildClientEffectiveOUAttributes(ctx, newOAuthAppForClientAttributes(""), ous)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), accessingOUID, claims[constants.ClaimOUID])
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_NoOUID_ReturnsNil() {
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	app := newOAuthAppForClientAttributes("")
	claims, err := BuildClientEffectiveOUAttributes(context.Background(), app, ous)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_NilOAuthApp_ReturnsNil() {
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	claims, err := BuildClientEffectiveOUAttributes(context.Background(), nil, ous)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_HappyPath() {
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	ous.On("GetOrganizationUnit", context.Background(), testBCCOUID).Return(providers.OrganizationUnit{
		ID:     testBCCOUID,
		Name:   "Engineering",
		Handle: "eng",
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForClientAttributes(testBCCOUID)
	claims, err := BuildClientEffectiveOUAttributes(context.Background(), app, ous)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claims)
	assert.Equal(suite.T(), testBCCOUID, claims[constants.ClaimOUID])
	assert.Equal(suite.T(), "Engineering", claims[constants.ClaimOUName])
	assert.Equal(suite.T(), "eng", claims[constants.ClaimOUHandle])
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_OULookupError_ReturnsError() {
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	ous.On("GetOrganizationUnit", context.Background(), testBCCOUID).Return(
		providers.OrganizationUnit{},
		&tidcommon.ServiceError{
			Code:  "OU-0001",
			Error: tidcommon.I18nMessage{Key: "error.test.not_found", DefaultValue: "not found"},
		},
	)

	app := newOAuthAppForClientAttributes(testBCCOUID)
	claims, err := BuildClientEffectiveOUAttributes(context.Background(), app, ous)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_NilOUService_ReturnsNil() {
	app := newOAuthAppForClientAttributes(testBCCOUID)
	claims, err := BuildClientEffectiveOUAttributes(context.Background(), app, nil)
	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_OUAttributes_SkippedWhenNotRequested() {
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	app := newOAuthAppForClientAttributesWith(testBCCOUID, nil)
	claims, err := BuildClientEffectiveOUAttributes(context.Background(), app, ous)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
	ous.AssertNotCalled(suite.T(), "GetOrganizationUnit")
}

// A client asking only for organization claims needs no entity read: those are resolved from the
// organization unit service, separately, and nothing here comes from the entity record.
func (suite *UtilsTestSuite) TestBuildClientAttributes_OUOnly_SkipsEntityFetch() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())

	app := newOAuthAppForClientAttributesWith(testBCCOUID,
		[]string{constants.ClaimOUID, constants.ClaimOUName, constants.ClaimOUHandle})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims, "the organization claims are not this function's to return")
	actors.AssertNotCalled(suite.T(), "GetActor", mock.Anything, mock.Anything)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_OUAttributes_PartialSelection() {
	ous := ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	ous.On("GetOrganizationUnit", context.Background(), testBCCOUID).Return(providers.OrganizationUnit{
		ID:     testBCCOUID,
		Name:   "Engineering",
		Handle: "eng",
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForClientAttributesWith(testBCCOUID, []string{constants.ClaimOUID})
	claims, err := BuildClientEffectiveOUAttributes(context.Background(), app, ous)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), testBCCOUID, claims[constants.ClaimOUID])
	assert.NotContains(suite.T(), claims, constants.ClaimOUName)
	assert.NotContains(suite.T(), claims, constants.ClaimOUHandle)
}

func newOAuthAppForOwnAttributes(clientAttributes []string) *providers.OAuthClient {
	return &providers.OAuthClient{
		ID:             testBCCAppID,
		EntityCategory: providers.EntityCategoryAgent,
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				ClientConfig: &providers.AccessTokenSubConfig{Attributes: clientAttributes},
			},
		},
	}
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_ResolvesRegardlessOfEntityCategory() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:         testBCCAppID,
		Attributes: []byte(`{"modelProvider":"anthropic"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"modelProvider"})
	app.EntityCategory = providers.EntityCategoryUser
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "anthropic", claims["modelProvider"])
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_NoClientAttributesConfigured_ReturnsNil() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())

	app := newOAuthAppForOwnAttributes(nil)
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_AgentOwnAttributes_HappyPath() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:         testBCCAppID,
		Attributes: []byte(`{"modelProvider":"anthropic","model":"claude","unrequested":"x"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"modelProvider", "model"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "anthropic", claims["modelProvider"])
	assert.Equal(suite.T(), "claude", claims["model"])
	assert.NotContains(suite.T(), claims, "unrequested")
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_AgentOwnAttributes_SkipsReservedClaimNames() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:         testBCCAppID,
		Attributes: []byte(`{"scope":"malicious-override","modelProvider":"anthropic"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"scope", "modelProvider"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "anthropic", claims["modelProvider"])
	assert.NotContains(suite.T(), claims, "scope")
}

// sub_type is reserved, so an agent cannot surface a schema attribute of that name.
func (suite *UtilsTestSuite) TestBuildClientAttributes_AgentOwnAttributes_SkipsSubType() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:         testBCCAppID,
		Attributes: []byte(`{"sub_type":"app","modelProvider":"anthropic"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"sub_type", "modelProvider"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "anthropic", claims["modelProvider"])
	assert.NotContains(suite.T(), claims, "sub_type")
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_AgentSystemAttributes_HappyPath() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
<<<<<<< HEAD
		ID:         testBCCAppID,
		Category:   providers.EntityCategoryAgent,
		Attributes: []byte(`{"modelProvider":"anthropic","name":"Ledger Agent"}`),
		SystemAttributes: []byte(`{"owner":{"id":"user-123","idType":"uuid","isLocal":true},` +
			`"clientId":"cid","description":"d"}`),
=======
		ID:               testBCCAppID,
		Category:         providers.EntityCategoryAgent,
		Attributes:       []byte(`{"modelProvider":"anthropic"}`),
		SystemAttributes: []byte(`{"name":"Ledger Agent","owner":"user-123","clientId":"cid","description":"d"}`),
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"modelProvider", "name", "owner"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "anthropic", claims["modelProvider"])
	assert.Equal(suite.T(), "Ledger Agent", claims["name"])
	assert.Equal(suite.T(), "user-123", claims["owner"])
	assert.NotContains(suite.T(), claims, "clientId")
	assert.NotContains(suite.T(), claims, "description")
}

// owner_verified states whether an owner that can be verified is, and is left out for any other owner.
func (suite *UtilsTestSuite) TestBuildClientAttributes_OwnerVerifiedClaim() {
	const verification = `,"attributeVerification":{"owner":{"verifiedAt":"2026-11-17T06:19:41Z"}}}`
	tests := []struct {
		name      string
		sysAttrs  string
		wantClaim interface{}
	}{
		{"verified email owner", `{"owner":{"id":"a@example.com","idType":"email","isLocal":false}` + verification,
			true},
		{"verified mobile owner", `{"owner":{"id":"+94771234567","idType":"mobile","isLocal":false}` + verification,
			true},
		{"unverified external owner", `{"owner":{"id":"a@example.com","idType":"email","isLocal":false}}`, false},
		{"unreadable verification",
			`{"owner":{"id":"a@example.com","idType":"email","isLocal":false},"attributeVerification":[]}`, false},
		{"local owner", `{"owner":{"id":"user-123","idType":"uuid","isLocal":true}` + verification, nil},
		{"external subject", `{"owner":{"id":"sub-1","idType":"uuid","isLocal":false}` + verification, nil},
		{"referenced owner", `{"owner":{"id":"var:OWNER_ID","idType":"email","isLocal":false}` + verification,
			nil},
		{"no owner", `{"clientId":"cid"}`, nil},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			actors := actorprovidermock.NewActorProviderMock(suite.T())
			actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
				ID:               testBCCAppID,
				Category:         providers.EntityCategoryAgent,
				SystemAttributes: []byte(tc.sysAttrs),
			}, (*tidcommon.ServiceError)(nil))

			claims, err := BuildClientAttributes(
				context.Background(), newOAuthAppForOwnAttributes([]string{"owner_verified"}), actors)

			assert.NoError(suite.T(), err)
			if tc.wantClaim == nil {
				assert.NotContains(suite.T(), claims, "owner_verified")
				return
			}
			assert.Equal(suite.T(), tc.wantClaim, claims["owner_verified"])
		})
	}
}

// owner_verified is left out for a declarative agent, whose owner cannot be verified, as a declarative user's
// contacts cannot.
func (suite *UtilsTestSuite) TestBuildClientAttributes_NoOwnerVerifiedClaimForADeclarativeAgent() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:               testBCCAppID,
		Category:         providers.EntityCategoryAgent,
		IsReadOnly:       true,
		SystemAttributes: []byte(`{"owner":{"id":"a@example.com","idType":"email","isLocal":false}}`),
	}, (*tidcommon.ServiceError)(nil))

	claims, err := BuildClientAttributes(
		context.Background(), newOAuthAppForOwnAttributes([]string{"owner_verified"}), actors)

	assert.NoError(suite.T(), err)
	assert.NotContains(suite.T(), claims, "owner_verified")
}

// An agent's own attribute named owner_verified never reaches its token: only the server states the claim, and
// states none for an owner it cannot verify or for a declarative agent.
func (suite *UtilsTestSuite) TestBuildClientAttributes_AnAttributeCannotStateOwnerVerified() {
	for name, entity := range map[string]*providers.Entity{
		"local owner": {ID: testBCCAppID, Category: providers.EntityCategoryAgent,
			Attributes:       []byte(`{"owner_verified":true}`),
			SystemAttributes: []byte(`{"owner":{"id":"user-1","idType":"uuid","isLocal":true}}`)},
		"declarative agent": {ID: testBCCAppID, Category: providers.EntityCategoryAgent, IsReadOnly: true,
			Attributes:       []byte(`{"owner_verified":true}`),
			SystemAttributes: []byte(`{"owner":{"id":"a@example.com","idType":"email","isLocal":false}}`)},
	} {
		suite.Run(name, func() {
			actors := actorprovidermock.NewActorProviderMock(suite.T())
			actors.On("GetActor", mock.Anything, testBCCAppID).Return(entity, (*tidcommon.ServiceError)(nil))

			claims, err := BuildClientAttributes(
				context.Background(), newOAuthAppForOwnAttributes([]string{"owner_verified"}), actors)

			assert.NoError(suite.T(), err)
			assert.NotContains(suite.T(), claims, "owner_verified")
		})
	}
}

// An agent attribute owner_verified: true never stands in for an external owner the server has not verified.
func (suite *UtilsTestSuite) TestBuildClientAttributes_AnUnverifiedOwnerIsFalseDespiteTheAttribute() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:               testBCCAppID,
		Category:         providers.EntityCategoryAgent,
		Attributes:       []byte(`{"owner_verified":true}`),
		SystemAttributes: []byte(`{"owner":{"id":"a@example.com","idType":"email","isLocal":false}}`),
	}, (*tidcommon.ServiceError)(nil))

	claims, err := BuildClientAttributes(
		context.Background(), newOAuthAppForOwnAttributes([]string{"owner_verified"}), actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), false, claims["owner_verified"])
}

// A subject's attribute named owner_verified is never copied into a user-grant token, though the client
// lists it: only the server states owner_verified.
func (suite *UtilsTestSuite) TestFilterAttributesByAllowList_NeverCopiesOwnerVerified() {
	attrs := map[string]interface{}{"email": "a@example.com", "owner_verified": true}
	subConfig := &providers.AccessTokenSubConfig{Attributes: []string{"email", "owner_verified"}}

	filtered := FilterAttributesByAllowList(attrs, subConfig)

	assert.Equal(suite.T(), map[string]interface{}{"email": "a@example.com"}, filtered)
}

// owner_verified is surfaced only when the client's attributes select it.
func (suite *UtilsTestSuite) TestBuildClientAttributes_OwnerVerifiedClaimNotSelected() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:       testBCCAppID,
		Category: providers.EntityCategoryAgent,
		SystemAttributes: []byte(`{"owner":{"id":"a@example.com","idType":"email","isLocal":false},` +
			`"attributeVerification":{"owner":{"verifiedAt":"2026-11-17T06:19:41Z"}}}`),
	}, (*tidcommon.ServiceError)(nil))

	claims, err := BuildClientAttributes(context.Background(), newOAuthAppForOwnAttributes([]string{"owner"}), actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "a@example.com", claims["owner"])
	assert.NotContains(suite.T(), claims, "owner_verified")
}

// The owner is stored as an object; the claim carries only its ID, and nothing when there is none.
func (suite *UtilsTestSuite) TestBuildClientAttributes_OwnerClaimCarriesID() {
	tests := []struct {
		name      string
		sysAttrs  string
		wantClaim interface{}
	}{
		{"local owner", `{"owner":{"id":"user-123","idType":"uuid","isLocal":true}}`, "user-123"},
		{"external owner", `{"owner":{"id":"a@example.com","idType":"email","isLocal":false}}`,
			"a@example.com"},
		{"no owner", `{"clientId":"cid"}`, nil},
		{"not an object", `{"owner":"user-123"}`, nil},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			actors := actorprovidermock.NewActorProviderMock(suite.T())
			actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
				ID:               testBCCAppID,
				Category:         providers.EntityCategoryAgent,
				SystemAttributes: []byte(tc.sysAttrs),
			}, (*tidcommon.ServiceError)(nil))

			claims, err := BuildClientAttributes(
				context.Background(), newOAuthAppForOwnAttributes([]string{"owner"}), actors)

			assert.NoError(suite.T(), err)
			if tc.wantClaim == nil {
				assert.NotContains(suite.T(), claims, "owner")
				return
			}
			assert.Equal(suite.T(), tc.wantClaim, claims["owner"])
		})
	}
}

// sub_valid_until surfaces the stored validUntil, kept in RFC 3339, in Unix seconds like exp and iat, and
// only when the lifespan ends: an unbounded agent, or an end that does not parse, carries no claim.
func (suite *UtilsTestSuite) TestBuildClientAttributes_SubValidUntil() {
	tests := []struct {
		name      string
		sysAttrs  string
		wantClaim interface{}
	}{
		{"bounded", `{"validUntil":"2027-01-27T14:00:00+05:30"}`, int64(1801038600)},
		{"unbounded sentinel", `{"validUntil":"9999-12-31T23:59:59Z"}`, nil},
		{"not stored", `{"owner":{"id":"user-123","idType":"uuid","isLocal":true}}`, nil},
		{"unreadable", `{"validUntil":"2027-01-27"}`, nil},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			actors := actorprovidermock.NewActorProviderMock(suite.T())
			actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
				ID:               testBCCAppID,
				Category:         providers.EntityCategoryAgent,
				SystemAttributes: []byte(tc.sysAttrs),
			}, (*tidcommon.ServiceError)(nil))

			claims, err := BuildClientAttributes(
				context.Background(), newOAuthAppForOwnAttributes([]string{"sub_valid_until"}), actors)

			assert.NoError(suite.T(), err)
			if tc.wantClaim == nil {
				assert.NotContains(suite.T(), claims, "sub_valid_until")
				return
			}
			assert.Equal(suite.T(), tc.wantClaim, claims["sub_valid_until"])
		})
	}
}

// The claim is opt-in: an agent with a lifespan that did not select it carries no sub_valid_until.
func (suite *UtilsTestSuite) TestBuildClientAttributes_SubValidUntilOnlyWhenSelected() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:       testBCCAppID,
		Category: providers.EntityCategoryAgent,
		SystemAttributes: []byte(`{"owner":{"id":"user-123","idType":"uuid","isLocal":true},` +
			`"validUntil":"2027-01-27T08:30:00Z"}`),
	}, (*tidcommon.ServiceError)(nil))

	claims, err := BuildClientAttributes(context.Background(), newOAuthAppForOwnAttributes([]string{"owner"}), actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "user-123", claims["owner"])
	assert.NotContains(suite.T(), claims, "sub_valid_until")
}

// Only an agent has a lifespan to surface; an application client never carries the claim.
func (suite *UtilsTestSuite) TestBuildClientAttributes_SubValidUntilNotForApplications() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:               testBCCAppID,
		Category:         providers.EntityCategoryApp,
		SystemAttributes: []byte(`{"validUntil":"2027-01-27T08:30:00Z"}`),
	}, (*tidcommon.ServiceError)(nil))

	claims, err := BuildClientAttributes(
		context.Background(), newOAuthAppForOwnAttributes([]string{"sub_valid_until"}), actors)

	assert.NoError(suite.T(), err)
	assert.NotContains(suite.T(), claims, "sub_valid_until")
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_GroupsAndRoles_Resolved() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActorGroups", mock.Anything, testBCCAppID).Return([]providers.EntityGroup{
		{ID: "g1", Name: "engineering"},
		{ID: "g2", Name: "admins"},
	}, (*tidcommon.ServiceError)(nil))
	actors.On("GetActorRoles", mock.Anything, testBCCAppID, []string{"g1", "g2"}).
		Return([]string{"admin", "editor"}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"groups", "roles"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.ElementsMatch(suite.T(), []string{"engineering", "admins"}, claims["groups"])
	assert.ElementsMatch(suite.T(), []string{"admin", "editor"}, claims["roles"])
	actors.AssertNotCalled(suite.T(), "GetActor", mock.Anything, mock.Anything)
}

// A client's groups and roles are those of its own organization unit. A group of an organization
// unit it is shared with is left out, and its roles are read from assignments made in its own.
func (suite *UtilsTestSuite) TestBuildClientAttributes_GroupsAndRoles_OwnOUOnly() {
	base := actorprovidermock.NewActorProviderMock(suite.T())
	base.On("GetActorGroups", mock.Anything, testBCCAppID).Return([]providers.EntityGroup{
		{ID: "g-own", Name: "owners", OUID: "ou-owner"},
		{ID: "g-sharee", Name: "sharee-team", OUID: "ou-child"},
	}, (*tidcommon.ServiceError)(nil))
	inOU := newOuActorRoleProviderMock(suite.T())
	inOU.On("GetActorRolesInOU", mock.Anything, testBCCAppID, []string{"g-own"}, "ou-owner").
		Return([]string{"owner-role"}, (*tidcommon.ServiceError)(nil))
	// The server's own provider reads roles in an organization unit as well.
	actors := struct {
		*actorprovidermock.ActorProviderMock
		*ouActorRoleProviderMock
	}{base, inOU}

	app := newOAuthAppForOwnAttributes([]string{"groups", "roles"})
	app.OUID = "ou-owner"
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"owners"}, claims["groups"])
	assert.Equal(suite.T(), []string{"owner-role"}, claims["roles"])
	base.AssertNotCalled(suite.T(), "GetActorRoles")
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_GroupsOnly_DoesNotResolveRoles() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActorGroups", mock.Anything, testBCCAppID).Return([]providers.EntityGroup{
		{ID: "g1", Name: "engineering"},
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"groups"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.ElementsMatch(suite.T(), []string{"engineering"}, claims["groups"])
	assert.NotContains(suite.T(), claims, "roles")
	actors.AssertNotCalled(suite.T(), "GetActorRoles", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_GroupRoles_SkippedWhenNotRequested() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:         testBCCAppID,
		Category:   providers.EntityCategoryAgent,
		Attributes: []byte(`{"modelProvider":"anthropic"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"modelProvider"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "anthropic", claims["modelProvider"])
	assert.NotContains(suite.T(), claims, "groups")
	assert.NotContains(suite.T(), claims, "roles")
	actors.AssertNotCalled(suite.T(), "GetActorGroups", mock.Anything, mock.Anything)
	actors.AssertNotCalled(suite.T(), "GetActorRoles", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_SystemAttributes_SkippedForNonAgentEntity() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:               testBCCAppID,
		Category:         providers.EntityCategoryApp,
		SystemAttributes: []byte(`{"name":"My App"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"name"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_SystemAttributes_EmptyWhenNotStored() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:       testBCCAppID,
		Category: providers.EntityCategoryAgent,
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"name", "owner"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_StaleSystemNameDoesNotOverrideSchemaName() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(&providers.Entity{
		ID:               testBCCAppID,
		Category:         providers.EntityCategoryAgent,
		Attributes:       []byte(`{"name":"schema-name"}`),
		SystemAttributes: []byte(`{"name":"system-name"}`),
	}, (*tidcommon.ServiceError)(nil))

	app := newOAuthAppForOwnAttributes([]string{"name"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "schema-name", claims["name"])
}

func (suite *UtilsTestSuite) TestBuildClientAttributes_AgentGetActorError_ReturnsError() {
	actors := actorprovidermock.NewActorProviderMock(suite.T())
	actors.On("GetActor", mock.Anything, testBCCAppID).Return(
		(*providers.Entity)(nil),
		&tidcommon.ServiceError{
			Code:  "AGT-0001",
			Error: tidcommon.I18nMessage{Key: "error.test.not_found", DefaultValue: "not found"},
		},
	)

	app := newOAuthAppForOwnAttributes([]string{"modelProvider"})
	claims, err := BuildClientAttributes(context.Background(), app, actors)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claims)
}

// ============================================================================
// §1 — extractAudiences direct unit tests
// ============================================================================

func (suite *UtilsTestSuite) TestExtractAudiences_StringValue() {
	claims := map[string]interface{}{"aud": "x"}
	auds, err := extractAudiences(claims)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"x"}, auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_StringSlice() {
	claims := map[string]interface{}{"aud": []interface{}{"x", "y"}}
	auds, err := extractAudiences(claims)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"x", "y"}, auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_SingleElementSlice() {
	claims := map[string]interface{}{"aud": []interface{}{"x"}}
	auds, err := extractAudiences(claims)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []string{"x"}, auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_EmptyString_ReturnsError() {
	claims := map[string]interface{}{"aud": ""}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_EmptySlice_ReturnsError() {
	claims := map[string]interface{}{"aud": []interface{}{}}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_NilValue_ReturnsError() {
	claims := map[string]interface{}{"aud": nil}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_MissingKey_ReturnsError() {
	claims := map[string]interface{}{}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_WrongType_ReturnsError() {
	claims := map[string]interface{}{"aud": 123}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_MixedSliceNonString_ReturnsError() {
	claims := map[string]interface{}{"aud": []interface{}{"x", 42}}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestExtractAudiences_SliceWithEmptyString_ReturnsError() {
	claims := map[string]interface{}{"aud": []interface{}{"x", ""}}
	auds, err := extractAudiences(claims)
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), auds)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_RefreshToken_WithAppLevelConfig() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
		OAuth: engineconfig.OAuthConfig{
			RefreshToken: engineconfig.RefreshTokenConfig{ValidityPeriod: 86400},
		},
	}

	oauthApp := &providers.OAuthClient{
		Token: &providers.OAuthTokenConfig{
			RefreshToken: &providers.RefreshTokenConfig{
				ValidityPeriod: 7200,
			},
		},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeRefresh, 0)

	suite.Equal(int64(7200), result.ValidityPeriod)
}

func (suite *UtilsTestSuite) TestResolveTokenConfig_RefreshToken_FallsBackToServerConfig() {
	cfg := oauthconfig.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://thunder.io",
			ValidityPeriod: 3600,
		},
		OAuth: engineconfig.OAuthConfig{
			RefreshToken: engineconfig.RefreshTokenConfig{ValidityPeriod: 86400},
		},
	}

	oauthApp := &providers.OAuthClient{
		Token: &providers.OAuthTokenConfig{},
	}

	result := ResolveTokenConfig(cfg, oauthApp, TokenTypeRefresh, 0)

	suite.Equal(int64(86400), result.ValidityPeriod)
}

func (suite *UtilsTestSuite) TestBuildAccessEvaluationsRequest_SetsTheContextOnEveryEvaluation() {
	details := json.RawMessage(`[{"type":"payment_initiation"}]`)
	request := BuildAccessEvaluationsRequest("app-1", "app", nil, nil, []string{"read", "write"}, "rs-1",
		map[string]interface{}{providers.AccessEvaluationContextAuthorizationDetails: details})

	suite.Require().Len(request.Evaluations, 2)
	for _, evaluation := range request.Evaluations {
		suite.Equal(details, evaluation.Context[providers.AccessEvaluationContextAuthorizationDetails])
	}

	request = BuildAccessEvaluationsRequest("app-1", "app", nil, nil, []string{"read"}, "rs-1", nil)
	suite.Nil(request.Evaluations[0].Context, "no context is sent when there is none")
}

// A refused scope that reports permissions the subject holds beneath it yields those instead, so a
// client asking for a resource receives the part of it the subject can satisfy.
func (suite *UtilsTestSuite) TestFilterAuthorizedScopesSubstitutesHeldDescendants() {
	t := suite.T()
	scopes := []string{"reservations", "invoices:read"}
	evaluations := []providers.AccessEvaluationResponse{
		{Decision: false, GrantedInstead: []string{"reservations:create", "reservations:view"}},
		{Decision: true},
	}

	granted := FilterAuthorizedScopes(scopes, evaluations)

	// The resource itself is never substituted in: holding what is beneath it is not holding it.
	assert.Equal(t, []string{"reservations:create", "reservations:view", "invoices:read"}, granted)
}

// A refusal with nothing beneath it contributes nothing, exactly as before.
func (suite *UtilsTestSuite) TestFilterAuthorizedScopesLeavesAPlainRefusalAlone() {
	t := suite.T()
	granted := FilterAuthorizedScopes(
		[]string{"reservations"}, []providers.AccessEvaluationResponse{{Decision: false}})

	assert.Empty(t, granted)
}

func (suite *UtilsTestSuite) TestFilterAuthorizedScopesIgnoresContextAlternatives() {
	for _, tc := range []struct {
		name     string
		decision bool
		typed    []string
		want     []string
	}{
		{"context cannot grant", false, nil, []string{}},
		{"typed alternatives", false, []string{"reports:view"}, []string{"reports:view"}},
		{"approval keeps requested scope", true, []string{"reports:view"}, []string{"reports"}},
	} {
		suite.Run(tc.name, func() {
			result := FilterAuthorizedScopes([]string{"reports"}, []providers.AccessEvaluationResponse{{
				Decision:       tc.decision,
				GrantedInstead: tc.typed,
				Context: map[string]interface{}{
					"granted_instead": []string{"admin:everything"},
				},
			}})
			suite.Equal(tc.want, result)
		})
	}
}

func (suite *UtilsTestSuite) TestApplyMappedAuthorizationDirectTargetsAreExact() {
	for _, tc := range []struct {
		name, held, requested string
		want                  []string
	}{
		{"parent does not grant child", "reservations", "reservations:create", nil},
		{"child does not answer parent", "reservations:create", "reservations", nil},
		{"literal target", "reservations:create", "reservations:create", []string{"reservations:create"}},
	} {
		suite.Run(tc.name, func() {
			authz := authzmock.NewAuthorizationProviderMock(suite.T())
			targets := []providers.AuthorizationTarget{{
				Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: tc.held,
			}}
			granted, err := ApplyMappedAuthorization(
				context.Background(), authz, nil, targets, "rs-1", []string{tc.requested}, true, log.GetLogger())
			suite.Nil(err)
			suite.Equal(tc.want, granted)
		})
	}
}

// The mapping is the sole authority for an external token: no targets grant nothing, and permission
// targets are granted without an authorization provider, which only roles and groups need.
func (suite *UtilsTestSuite) TestApplyMappedAuthorizationWithoutRolesNeedsNoProvider() {
	for _, tc := range []struct {
		name    string
		targets []providers.AuthorizationTarget
		want    []string
	}{
		{"no targets", nil, nil},
		{"permission target", []providers.AuthorizationTarget{{
			Type: providers.AuthorizationTargetPermission, ResourceServerID: "rs-1", Permission: "read",
		}}, []string{"read"}},
	} {
		suite.Run(tc.name, func() {
			granted, err := ApplyMappedAuthorization(
				context.Background(), nil, nil, tc.targets, "rs-1", []string{"read", "write"}, true, log.GetLogger())
			suite.Nil(err)
			suite.Equal(tc.want, granted)
		})
	}
}

func (suite *UtilsTestSuite) TestApplyMappedAuthorizationPreservesRoleAlternatives() {
	authz := authzmock.NewAuthorizationProviderMock(suite.T())
	authz.On("EvaluateAccessBatch", mock.Anything, mock.Anything).Return(
		&providers.AccessEvaluationsResponse{Evaluations: []providers.AccessEvaluationResponse{{
			Decision:       false,
			GrantedInstead: []string{"reservations:view"},
		}}}, nil).Once()
	targets := []providers.AuthorizationTarget{{Type: providers.AuthorizationTargetRole, ID: "role-1"}}
	granted, err := ApplyMappedAuthorization(
		context.Background(), authz, nil, targets, "rs-1", []string{"reservations"}, true, log.GetLogger())
	suite.Nil(err)
	suite.Equal([]string{"reservations:view"}, granted)
}

func (suite *UtilsTestSuite) TestResolveUserAttributesCacheTTL() {
	accessToken := func(validity int64) *providers.OAuthTokenConfig {
		return &providers.OAuthTokenConfig{AccessToken: &providers.AccessTokenConfig{
			UserConfig: &providers.AccessTokenSubConfig{ValidityPeriod: validity},
		}}
	}
	withRefresh := []providers.GrantType{providers.GrantTypeAuthorizationCode, providers.GrantTypeRefreshToken}
	withoutRefresh := []providers.GrantType{providers.GrantTypeAuthorizationCode}
	appRefresh := accessToken(3600)
	appRefresh.RefreshToken = &providers.RefreshTokenConfig{ValidityPeriod: 86400}

	tests := []struct {
		name             string
		serverRefreshTTL int64
		grants           []providers.GrantType
		token            *providers.OAuthTokenConfig
		redemptionWindow int64
		want             int64
	}{
		{"refresh allowed and longer than access", 7200, withRefresh, accessToken(3600), 600, 7860},
		{"refresh allowed and shorter than access", 1800, withRefresh, accessToken(7200), 600, 7860},
		{"refresh allowed with the application's refresh validity", 7200, withRefresh, appRefresh, 600, 87060},
		{"refresh allowed with no refresh validity falls back to JWT", 0, withRefresh, nil, 600, 1560},
		{"refresh not allowed ignores refresh validity", 7200, withoutRefresh, accessToken(3600), 600, 4260},
		{"refresh not allowed with no access validity falls back to JWT", 0, withoutRefresh, accessToken(0), 600, 1560},
		{"no token configuration falls back to JWT", 0, withoutRefresh, nil, 600, 1560},
		{"no access token configuration falls back to JWT", 0, withoutRefresh,
			&providers.OAuthTokenConfig{}, 600, 1560},
		{"the grant's redemption window is added", 0, withoutRefresh, accessToken(3600), 1800, 5460},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			cfg := oauthconfig.Config{
				JWT: engineconfig.JWTConfig{ValidityPeriod: 900},
				OAuth: engineconfig.OAuthConfig{
					RefreshToken: engineconfig.RefreshTokenConfig{ValidityPeriod: tc.serverRefreshTTL},
				},
			}
			app := &providers.OAuthClient{GrantTypes: tc.grants, Token: tc.token}

			assert.Equal(suite.T(), tc.want, ResolveUserAttributesCacheTTL(cfg, app, tc.redemptionWindow))
		})
	}
}

func (suite *UtilsTestSuite) TestResolveBinding() {
	presented := SessionBinding{SessionID: "sess-1", TokenFamilyID: "tfid-1"}
	family := SessionBinding{TokenFamilyID: presented.TokenFamilyID}

	tests := []struct {
		name      string
		grantType providers.GrantType
		from      SessionBinding
		want      SessionBinding
	}{
		{"code keeps the assertion's binding", providers.GrantTypeAuthorizationCode, presented, presented},
		{"CIBA keeps the assertion's binding", providers.GrantTypeCIBA, presented, presented},
		{"device code keeps the assertion's binding", providers.GrantTypeDeviceCode, presented, presented},
		{"refresh keeps the refresh token's binding", providers.GrantTypeRefreshToken, presented, presented},
		{"token exchange keeps the subject token's family", providers.GrantTypeTokenExchange, family, family},
		{"token exchange of an unbound token stays unbound", providers.GrantTypeTokenExchange,
			SessionBinding{}, SessionBinding{}},
		{"client credentials bind nothing", providers.GrantTypeClientCredentials, presented, SessionBinding{}},
		{"JWT bearer binds nothing", providers.GrantTypeJWTBearer, presented, SessionBinding{}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			binding, err := ResolveBinding(tc.grantType, tc.from)

			suite.Require().NoError(err)
			suite.Equal(tc.want, binding)
		})
	}
}

func (suite *UtilsTestSuite) TestResolveBinding_GivesALoginWithoutASessionANewFamily() {
	for _, grantType := range []providers.GrantType{
		providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA, providers.GrantTypeDeviceCode,
	} {
		suite.Run(string(grantType), func() {
			first, err := ResolveBinding(grantType, SessionBinding{})
			suite.Require().NoError(err)
			second, err := ResolveBinding(grantType, SessionBinding{})
			suite.Require().NoError(err)

			suite.Empty(first.SessionID)
			suite.NotEmpty(first.TokenFamilyID)
			suite.NotEqual(first.TokenFamilyID, second.TokenFamilyID)
		})
	}
}

func (suite *UtilsTestSuite) TestResolveBinding_KeepsTheSessionWhenOnlyTheFamilyIsMissing() {
	for _, grantType := range []providers.GrantType{
		providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA, providers.GrantTypeDeviceCode,
	} {
		suite.Run(string(grantType), func() {
			binding, err := ResolveBinding(grantType, SessionBinding{SessionID: "sess-1"})

			suite.Require().NoError(err)
			suite.Equal("sess-1", binding.SessionID)
			suite.NotEmpty(binding.TokenFamilyID)
		})
	}
}

func (suite *UtilsTestSuite) TestResolveBinding_RefusesAGrantTypeWithoutARule() {
	_, err := ResolveBinding(providers.GrantType("implicit"), SessionBinding{})

	suite.Error(err)
}
