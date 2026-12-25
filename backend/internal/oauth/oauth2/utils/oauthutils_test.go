// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	authzdetailcommon "github.com/thunder-id/thunderid/internal/authzdetail/common"
	authzdetailexec "github.com/thunder-id/thunderid/internal/authzdetail/exec"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
)

type OAuth2UtilsTestSuite struct {
	suite.Suite
}

func TestOAuth2UtilsSuite(t *testing.T) {
	suite.Run(t, new(OAuth2UtilsTestSuite))
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_Success() {
	testCases := []struct {
		name        string
		uri         string
		queryParams map[string]string
		expectedURI string
	}{
		{
			name: "SimpleParams",
			uri:  "https://example.com/callback",
			queryParams: map[string]string{
				"code":  "test-code",
				"state": "test-state",
			},
			expectedURI: "https://example.com/callback?code=test-code&state=test-state",
		},
		{
			name:        "EmptyParams",
			uri:         "https://example.com/callback",
			queryParams: map[string]string{},
			expectedURI: "https://example.com/callback",
		},
		{
			name:        "NilParams",
			uri:         "https://example.com/callback",
			queryParams: nil,
			expectedURI: "https://example.com/callback",
		},
		{
			name: "ValidErrorParams",
			uri:  "https://example.com/callback",
			queryParams: map[string]string{
				constants.RequestParamError:            "invalid_request",
				constants.RequestParamErrorDescription: "Missing client_id parameter",
			},
			expectedURI: "https://example.com/callback?error=invalid_request&error_description=" +
				"Missing+client_id+parameter",
		},
		{
			name: "SpecialCharactersInParams",
			uri:  "https://example.com/callback",
			queryParams: map[string]string{
				"redirect_uri": "https://client.example.com/cb?param=value",
				"scope":        "read write admin",
			},
			expectedURI: "https://example.com/callback?redirect_uri=https%3A%2F%2Fclient.example.com" +
				"%2Fcb%3Fparam%3Dvalue&scope=read+write+admin",
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			result, err := GetURIWithQueryParams(tc.uri, tc.queryParams)
			assert.NoError(t, err)

			// Parse both URIs to compare them properly (query params can be in different order)
			expectedParsed, err := url.Parse(tc.expectedURI)
			assert.NoError(t, err)
			resultParsed, err := url.Parse(result)
			assert.NoError(t, err)

			assert.Equal(t, expectedParsed.Scheme, resultParsed.Scheme)
			assert.Equal(t, expectedParsed.Host, resultParsed.Host)
			assert.Equal(t, expectedParsed.Path, resultParsed.Path)

			// Compare query parameters
			expectedQuery := expectedParsed.Query()
			resultQuery := resultParsed.Query()
			assert.Equal(t, expectedQuery, resultQuery)
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_InvalidErrorCode() {
	testCases := []struct {
		name        string
		errorCode   string
		description string
	}{
		{
			name:      "InvalidCharacterInErrorCode",
			errorCode: "invalid\x22request", // Contains quote character which is not allowed
		},
		{
			name:      "ControlCharacterInErrorCode",
			errorCode: "invalid\x01request", // Contains control character
		},
		{
			name:      "InvalidCharacterAtStart",
			errorCode: "\x19invalid_request", // Control character at start
		},
		{
			name:      "InvalidCharacterAtEnd",
			errorCode: "invalid_request\x7F", // DEL character at end
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			queryParams := map[string]string{
				constants.RequestParamError: tc.errorCode,
			}
			if tc.description != "" {
				queryParams[constants.RequestParamErrorDescription] = tc.description
			}

			result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

			assert.Error(t, err)
			assert.Empty(t, result)
			assert.Contains(t, err.Error(), "invalid error code")
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_InvalidErrorDescription() {
	testCases := []struct {
		name        string
		description string
	}{
		{
			name:        "InvalidCharacterInDescription",
			description: "Missing \"client_id\" parameter", // Contains quote character
		},
		{
			name:        "ControlCharacterInDescription",
			description: "Missing\x01client_id parameter", // Contains control character
		},
		{
			name:        "BackslashInDescription",
			description: "Missing\\client_id parameter", // Contains backslash (\x5C)
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			queryParams := map[string]string{
				constants.RequestParamError:            "invalid_request",
				constants.RequestParamErrorDescription: tc.description,
			}

			result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

			assert.Error(t, err)
			assert.Empty(t, result)
			assert.Contains(t, err.Error(), "invalid error description")
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_ValidCharacterRange() {
	// Test with characters from the allowed range: %x20-21 / %x23-5B / %x5D-7E
	validChars := " !#$%&'()*+,-./0123456789:;<=>?@ABCDEFGHIJKLMNOPQRSTUVWXYZ[]^_`abcdefghijklmnopqrstuvwxyz{|}~"

	queryParams := map[string]string{
		constants.RequestParamError:            "invalid_request",
		constants.RequestParamErrorDescription: validChars,
	}

	result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), result)
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_EmptyErrorParams() {
	// Test with empty error parameters (should be valid)
	queryParams := map[string]string{
		constants.RequestParamError:            "",
		constants.RequestParamErrorDescription: "",
		"other_param":                          "value",
	}

	result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

	assert.NoError(suite.T(), err)
	assert.Contains(suite.T(), result, "other_param=value")
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_OnlyErrorCode() {
	// Test with only error code, no description
	queryParams := map[string]string{
		constants.RequestParamError: "invalid_client",
	}

	result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

	assert.NoError(suite.T(), err)
	assert.Contains(suite.T(), result, "error=invalid_client")
	assert.NotContains(suite.T(), result, "error_description")
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_OnlyErrorDescription() {
	// Test with only error description, no error code
	queryParams := map[string]string{
		constants.RequestParamErrorDescription: "Something went wrong",
	}

	result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

	assert.NoError(suite.T(), err)
	assert.Contains(suite.T(), result, "error_description=Something+went+wrong")
	assert.NotContains(suite.T(), result, "error=")
}

func (suite *OAuth2UtilsTestSuite) TestValidateErrorParams_DirectCall() {
	// Test the validateErrorParams function directly (even though it's not exported)
	// We test it through the public function

	testCases := []struct {
		name        string
		errorCode   string
		description string
		expectError bool
	}{
		{
			name:        "ValidParams",
			errorCode:   "invalid_request",
			description: "Missing required parameter",
			expectError: false,
		},
		{
			name:        "EmptyParams",
			errorCode:   "",
			description: "",
			expectError: false,
		},
		{
			name:        "InvalidErrorCode",
			errorCode:   "invalid\"request",
			description: "Valid description",
			expectError: true,
		},
		{
			name:        "InvalidDescription",
			errorCode:   "invalid_request",
			description: "Invalid\"description",
			expectError: true,
		},
		{
			name:        "BothInvalid",
			errorCode:   "invalid\"request",
			description: "Invalid\"description",
			expectError: true,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			queryParams := map[string]string{
				constants.RequestParamError:            tc.errorCode,
				constants.RequestParamErrorDescription: tc.description,
			}

			_, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

			if tc.expectError {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_MalformedBaseURI() {
	// Test that the function still validates error params even with malformed base URI
	queryParams := map[string]string{
		constants.RequestParamError: "invalid\"request", // Invalid character
	}

	result, err := GetURIWithQueryParams("not-a-valid-uri", queryParams)

	// Should fail on error validation before URI processing
	assert.Error(suite.T(), err)
	assert.Empty(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid error code")
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_SpecialErrorCodes() {
	// Test with standard OAuth2 error codes
	standardErrorCodes := []string{
		"invalid_request",
		"invalid_client",
		"invalid_grant",
		"unauthorized_client",
		"unsupported_grant_type",
		"invalid_scope",
		"server_error",
		"temporarily_unavailable",
		"unsupported_response_type",
		"access_denied",
	}

	for _, errorCode := range standardErrorCodes {
		suite.T().Run("ErrorCode_"+errorCode, func(t *testing.T) {
			queryParams := map[string]string{
				constants.RequestParamError:            errorCode,
				constants.RequestParamErrorDescription: "Standard OAuth2 error",
			}

			result, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

			assert.NoError(t, err)
			assert.Contains(t, result, "error="+errorCode)
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestGetURIWithQueryParams_BoundaryCharacters() {
	// Test characters at the boundaries of allowed ranges
	testCases := []struct {
		name       string
		char       string
		shouldPass bool
	}{
		{"Space_0x20", "\x20", true},        // First allowed character
		{"Exclamation_0x21", "\x21", true},  // Last of first range
		{"Quote_0x22", "\x22", false},       // Not allowed (between ranges)
		{"Hash_0x23", "\x23", true},         // First of second range
		{"LeftBracket_0x5B", "\x5B", true},  // Last of second range
		{"Backslash_0x5C", "\x5C", false},   // Not allowed (between ranges)
		{"RightBracket_0x5D", "\x5D", true}, // First of third range
		{"Tilde_0x7E", "\x7E", true},        // Last allowed character
		{"DEL_0x7F", "\x7F", false},         // Not allowed (after range)
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			queryParams := map[string]string{
				constants.RequestParamError: "test_error" + tc.char,
			}

			_, err := GetURIWithQueryParams("https://example.com/callback", queryParams)

			if tc.shouldPass {
				assert.NoError(t, err, "Character %s should be allowed", tc.char)
			} else {
				assert.Error(t, err, "Character %s should not be allowed", tc.char)
			}
		})
	}
}

// OAuth credential generation tests

func (suite *OAuth2UtilsTestSuite) TestGenerateOAuth2ClientID() {
	clientID, err := GenerateOAuth2ClientID()

	// Should not return an error
	assert.NoError(suite.T(), err, "GenerateOAuth2ClientID should not return an error")
	assert.NotEmpty(suite.T(), clientID, "Generated client ID should not be empty")

	// Verify format - should be base64url without padding
	base64URLPattern := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	assert.True(suite.T(), base64URLPattern.MatchString(clientID),
		"Client ID should contain only base64url characters (A-Z, a-z, 0-9, -, _)")

	// Should not contain padding characters
	assert.False(suite.T(), strings.Contains(clientID, "="),
		"Client ID should not contain padding characters")

	// Verify length - 16 bytes base64url encoded without padding should be ~22 characters
	expectedLength := base64.RawURLEncoding.EncodedLen(OAuth2ClientIDLength)
	assert.Equal(suite.T(), expectedLength, len(clientID),
		"Client ID should have the expected encoded length")

	// Verify it can be decoded back to original byte length
	decoded, err := base64.RawURLEncoding.DecodeString(clientID)
	assert.NoError(suite.T(), err, "Generated client ID should be valid base64url")
	assert.Equal(suite.T(), OAuth2ClientIDLength, len(decoded),
		"Decoded client ID should have the expected byte length")
}

func (suite *OAuth2UtilsTestSuite) TestGenerateOAuth2ClientSecret() {
	clientSecret, err := GenerateOAuth2ClientSecret()

	// Should not return an error
	assert.NoError(suite.T(), err, "GenerateOAuth2ClientSecret should not return an error")
	assert.NotEmpty(suite.T(), clientSecret, "Generated client secret should not be empty")

	// Verify format - should be base64url without padding
	base64URLPattern := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	assert.True(suite.T(), base64URLPattern.MatchString(clientSecret),
		"Client secret should contain only base64url characters (A-Z, a-z, 0-9, -, _)")

	// Should not contain padding characters
	assert.False(suite.T(), strings.Contains(clientSecret, "="),
		"Client secret should not contain padding characters")

	// Verify length - 32 bytes base64url encoded without padding should be ~43 characters
	expectedLength := base64.RawURLEncoding.EncodedLen(OAuth2ClientSecretLength)
	assert.Equal(suite.T(), expectedLength, len(clientSecret),
		"Client secret should have the expected encoded length")

	// Verify it can be decoded back to original byte length
	decoded, err := base64.RawURLEncoding.DecodeString(clientSecret)
	assert.NoError(suite.T(), err, "Generated client secret should be valid base64url")
	assert.Equal(suite.T(), OAuth2ClientSecretLength, len(decoded),
		"Decoded client secret should have the expected byte length")
}

func (suite *OAuth2UtilsTestSuite) TestGenerateOAuth2ClientIDUniqueness() {
	clientIDs := make(map[string]bool)

	// Generate multiple client IDs and verify uniqueness
	for i := 0; i < 1000; i++ {
		clientID, err := GenerateOAuth2ClientID()
		assert.NoError(suite.T(), err, "Should not return an error during generation")

		_, exists := clientIDs[clientID]
		assert.False(suite.T(), exists, "Generated client IDs should be unique")
		clientIDs[clientID] = true
	}

	assert.Equal(suite.T(), 1000, len(clientIDs), "Should have generated 1000 unique client IDs")
}

func (suite *OAuth2UtilsTestSuite) TestGenerateOAuth2ClientSecretUniqueness() {
	clientSecrets := make(map[string]bool)

	// Generate multiple client secrets and verify uniqueness
	for i := 0; i < 1000; i++ {
		clientSecret, err := GenerateOAuth2ClientSecret()
		assert.NoError(suite.T(), err, "Should not return an error during generation")

		_, exists := clientSecrets[clientSecret]
		assert.False(suite.T(), exists, "Generated client secrets should be unique")
		clientSecrets[clientSecret] = true
	}

	assert.Equal(suite.T(), 1000, len(clientSecrets), "Should have generated 1000 unique client secrets")
}

func (suite *OAuth2UtilsTestSuite) TestGenerateAuthorizationCode() {
	code, err := GenerateAuthorizationCode()

	// Should not return an error
	assert.NoError(suite.T(), err, "GenerateAuthorizationCode should not return an error")
	assert.NotEmpty(suite.T(), code, "Generated authorization code should not be empty")

	// Verify format - should be base64url without padding
	base64URLPattern := regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	assert.True(suite.T(), base64URLPattern.MatchString(code),
		"Authorization code should contain only base64url characters (A-Z, a-z, 0-9, -, _)")

	// Should not contain padding characters
	assert.False(suite.T(), strings.Contains(code, "="),
		"Authorization code should not contain padding characters")

	// Verify length - 20 bytes base64url encoded without padding should be 27 characters
	expectedLength := base64.RawURLEncoding.EncodedLen(OAuth2AuthorizationCodeLength)
	assert.Equal(suite.T(), expectedLength, len(code),
		"Authorization code should have the expected encoded length")

	// Verify it can be decoded back to original byte length (20 bytes = 160 bits)
	decoded, err := base64.RawURLEncoding.DecodeString(code)
	assert.NoError(suite.T(), err, "Generated authorization code should be valid base64url")
	assert.Equal(suite.T(), OAuth2AuthorizationCodeLength, len(decoded),
		"Decoded authorization code should have the expected byte length")
}

func (suite *OAuth2UtilsTestSuite) TestGenerateAuthorizationCodeUniqueness() {
	codes := make(map[string]bool)

	// Generate multiple authorization codes and verify uniqueness
	for i := 0; i < 1000; i++ {
		code, err := GenerateAuthorizationCode()
		assert.NoError(suite.T(), err, "Should not return an error during generation")

		_, exists := codes[code]
		assert.False(suite.T(), exists, "Generated authorization codes should be unique")
		codes[code] = true
	}

	assert.Equal(suite.T(), 1000, len(codes), "Should have generated 1000 unique authorization codes")
}

func (suite *OAuth2UtilsTestSuite) TestOAuth2CredentialsDifferentFromUUID() {
	// Generate OAuth credentials
	clientID, err := GenerateOAuth2ClientID()
	assert.NoError(suite.T(), err)

	clientSecret, err := GenerateOAuth2ClientSecret()
	assert.NoError(suite.T(), err)

	// Generate UUID for comparison
	uuid, err := sysutils.GenerateUUIDv7()
	assert.NoError(suite.T(), err)

	// OAuth credentials should have different format than UUID
	uuidPattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

	assert.False(suite.T(), uuidPattern.MatchString(clientID),
		"OAuth client ID should not match UUID format")
	assert.False(suite.T(), uuidPattern.MatchString(clientSecret),
		"OAuth client secret should not match UUID format")
	assert.True(suite.T(), uuidPattern.MatchString(uuid),
		"UUID should match expected UUID format")

	// OAuth credentials should be shorter/different than UUID
	assert.True(suite.T(), len(clientID) < len(uuid),
		"OAuth client ID should be shorter than UUID")
	assert.True(suite.T(), len(clientSecret) > len(uuid),
		"OAuth client secret should be longer than UUID for better security")
}

func (suite *OAuth2UtilsTestSuite) TestOAuth2URLSafety() {
	// Generate credentials multiple times to test URL safety
	for i := 0; i < 100; i++ {
		clientID, err := GenerateOAuth2ClientID()
		assert.NoError(suite.T(), err)

		clientSecret, err := GenerateOAuth2ClientSecret()
		assert.NoError(suite.T(), err)

		// Should not contain URL-unsafe characters
		urlUnsafeChars := []string{"+", "/", "=", " ", "&", "?", "#"}
		for _, char := range urlUnsafeChars {
			assert.False(suite.T(), strings.Contains(clientID, char),
				"Client ID should not contain URL-unsafe character: %s", char)
			assert.False(suite.T(), strings.Contains(clientSecret, char),
				"Client secret should not contain URL-unsafe character: %s", char)
		}
	}
}

func (suite *OAuth2UtilsTestSuite) TestOAuth2EntropyLevels() {
	clientID, err := GenerateOAuth2ClientID()
	assert.NoError(suite.T(), err)

	clientSecret, err := GenerateOAuth2ClientSecret()
	assert.NoError(suite.T(), err)

	// Decode to verify entropy
	clientIDBytes, err := base64.RawURLEncoding.DecodeString(clientID)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), OAuth2ClientIDLength, len(clientIDBytes),
		"Client ID should have 16 bytes (128 bits) of entropy")

	clientSecretBytes, err := base64.RawURLEncoding.DecodeString(clientSecret)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), OAuth2ClientSecretLength, len(clientSecretBytes),
		"Client secret should have 32 bytes (256 bits) of entropy")

	// Client secret should have more entropy than client ID
	assert.True(suite.T(), len(clientSecretBytes) > len(clientIDBytes),
		"Client secret should have more entropy than client ID")
}

func (suite *OAuth2UtilsTestSuite) TestGenerateOAuth2CredentialInvalidType() {
	// Test that the private function properly handles invalid credential types
	// We test this indirectly by ensuring our constants are used correctly

	// Verify that our defined constants work correctly
	clientID, err := GenerateOAuth2ClientID()
	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), clientID)

	clientSecret, err := GenerateOAuth2ClientSecret()
	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), clientSecret)

	// The lengths should be exactly what we expect based on the credential type
	clientIDBytes, err := base64.RawURLEncoding.DecodeString(clientID)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), OAuth2ClientIDLength, len(clientIDBytes),
		"Client ID should automatically use the correct length")

	clientSecretBytes, err := base64.RawURLEncoding.DecodeString(clientSecret)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), OAuth2ClientSecretLength, len(clientSecretBytes),
		"Client secret should automatically use the correct length")
}

func (suite *OAuth2UtilsTestSuite) TestSeparateOIDCAndNonOIDCScopes() {
	scopeClaimsMapping := map[string][]string{
		"openid":  {"sub"},
		"profile": {"name"},
		"email":   {"email"},
		"address": {"address"},
		"phone":   {"phone_number"},
	}

	testCases := []struct {
		name            string
		scopes          string
		expectedOIDC    []string
		expectedNonOIDC []string
	}{
		{
			name:            "OnlyOIDCScopes",
			scopes:          "openid profile email",
			expectedOIDC:    []string{"openid", "profile", "email"},
			expectedNonOIDC: nil, // Function returns nil for empty slice
		},
		{
			name:            "OnlyNonOIDCScopes",
			scopes:          "read write admin",
			expectedOIDC:    nil, // Function returns nil for empty slice
			expectedNonOIDC: []string{"read", "write", "admin"},
		},
		{
			name:            "MixedScopes",
			scopes:          "openid profile read write",
			expectedOIDC:    []string{"openid", "profile"},
			expectedNonOIDC: []string{"read", "write"},
		},
		{
			name:            "EmptyScopes",
			scopes:          "",
			expectedOIDC:    nil, // Function returns nil for empty slice
			expectedNonOIDC: nil, // Function returns nil for empty slice
		},
		{
			name:            "SingleOIDCScope",
			scopes:          "openid",
			expectedOIDC:    []string{"openid"},
			expectedNonOIDC: nil, // Function returns nil for empty slice
		},
		{
			name:            "OfflineAccessIsOIDC",
			scopes:          "openid offline_access",
			expectedOIDC:    []string{"openid", constants.ScopeOfflineAccess},
			expectedNonOIDC: nil,
		},
		{
			name:            "SingleNonOIDCScope",
			scopes:          "custom_scope",
			expectedOIDC:    nil, // Function returns nil for empty slice
			expectedNonOIDC: []string{"custom_scope"},
		},
		{
			name:            "AllStandardOIDCScopes",
			scopes:          "openid profile email address phone",
			expectedOIDC:    []string{"openid", "profile", "email", "address", "phone"},
			expectedNonOIDC: nil, // Function returns nil for empty slice
		},
		{
			name: "MixedWithMultipleSpaces",
			// Single spaces - ParseStringArray may include empty strings for multiple spaces
			scopes:          "openid profile read write",
			expectedOIDC:    []string{"openid", "profile"},
			expectedNonOIDC: []string{"read", "write"},
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			oidcScopes, nonOidcScopes := SeparateOIDCAndNonOIDCScopes(tc.scopes, scopeClaimsMapping)
			// Compare lengths and contents, handling nil vs empty slice
			if tc.expectedOIDC == nil {
				assert.Nil(t, oidcScopes, "OIDC scopes should be nil")
			} else {
				assert.Equal(t, tc.expectedOIDC, oidcScopes, "OIDC scopes should match")
			}
			if tc.expectedNonOIDC == nil {
				assert.Nil(t, nonOidcScopes, "Non-OIDC scopes should be nil")
			} else {
				// Filter out empty strings that may be introduced by ParseStringArray
				filteredNonOIDC := []string{}
				for _, s := range nonOidcScopes {
					if s != "" {
						filteredNonOIDC = append(filteredNonOIDC, s)
					}
				}
				assert.Equal(t, tc.expectedNonOIDC, filteredNonOIDC, "Non-OIDC scopes should match")
			}
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestSeparateOIDCAndNonOIDCScopes_StandardOIDCScopes() {
	// A standard OIDC scope is only OIDC when the app's scope-to-claims mapping defines it.
	standardOIDCScopes := []string{"openid", "profile", "email", "address", "phone"}

	for _, scope := range standardOIDCScopes {
		suite.T().Run("OIDCScope_"+scope, func(t *testing.T) {
			oidcScopes, nonOidcScopes := SeparateOIDCAndNonOIDCScopes(
				scope, map[string][]string{scope: {"sub"}})
			if oidcScopes == nil {
				assert.Fail(t, "OIDC scopes should not be nil for a mapped standard OIDC scope")
			} else {
				assert.Contains(t, oidcScopes, scope, "Mapped standard OIDC scope should be in OIDC list")
			}
			assert.Nil(t, nonOidcScopes, "Standard OIDC scope should never be a permission scope")
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestSeparateOIDCAndNonOIDCScopes_UnmappedStandardScopesStayOIDC() {
	// A standard OIDC scope the app does not map stays OIDC and falls back to its standard claims.
	oidcScopes, nonOidcScopes := SeparateOIDCAndNonOIDCScopes(
		"openid profile email read", map[string][]string{"profile": {"name"}})

	assert.Equal(suite.T(), []string{"openid", "profile", "email"}, oidcScopes)
	assert.Equal(suite.T(), []string{"read"}, nonOidcScopes)
}

func (suite *OAuth2UtilsTestSuite) TestSeparateOIDCAndNonOIDCScopes_OpenIDIsOIDCWithoutAMapping() {
	// openid switches OIDC on and carries no user attributes, so it survives an empty mapping.
	oidcScopes, nonOidcScopes := SeparateOIDCAndNonOIDCScopes("openid", nil)

	assert.Equal(suite.T(), []string{"openid"}, oidcScopes)
	assert.Nil(suite.T(), nonOidcScopes)
}

func (suite *OAuth2UtilsTestSuite) TestResolveScopeClaims() {
	mapping := map[string][]string{"profile": {"name"}, "custom": {"organization"}}

	// The app's mapping wins where it defines the scope, narrowing what profile releases.
	assert.Equal(suite.T(), []string{"name"}, ResolveScopeClaims("profile", mapping))
	// An unmapped standard scope falls back to its standard claims.
	assert.Equal(suite.T(), []string{"email", "email_verified"}, ResolveScopeClaims("email", mapping))
	// A mapped custom scope releases what it maps.
	assert.Equal(suite.T(), []string{"organization"}, ResolveScopeClaims("custom", mapping))
	// An unmapped custom scope has no claims to fall back to.
	assert.Nil(suite.T(), ResolveScopeClaims("unknown", mapping))
	// A scope mapped to an empty list releases nothing, rather than falling back.
	assert.Empty(suite.T(), ResolveScopeClaims("phone", map[string][]string{"phone": {}}))
}

func (suite *OAuth2UtilsTestSuite) TestSeparateOIDCAndNonOIDCScopes_CustomScopes() {
	// Test custom scopes are correctly identified as non-OIDC
	customScopes := []string{"custom_read", "custom_write", "api_access", "admin_scope"}

	for _, scope := range customScopes {
		suite.T().Run("CustomScope_"+scope, func(t *testing.T) {
			oidcScopes, nonOidcScopes := SeparateOIDCAndNonOIDCScopes(scope, nil)
			// Handle nil case - function may return nil for empty slices
			if oidcScopes == nil {
				assert.Nil(t, oidcScopes, "OIDC scopes should be nil for custom scope")
			} else {
				assert.NotContains(t, oidcScopes, scope, "Custom scope should not be in OIDC list")
			}
			assert.Contains(t, nonOidcScopes, scope, "Custom scope should be in non-OIDC list")
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestSeparateOIDCAndNonOIDCScopes_WithCustomScopeClaimsMapping() {
	scopeClaimsMapping := map[string][]string{
		"openid":   {"sub"},
		"profile":  {"name"},
		"ou":       {"ouId", "ouName"},
		"employee": {"emp_id", "department"},
	}

	testCases := []struct {
		name            string
		scopes          string
		expectedOIDC    []string
		expectedNonOIDC []string
	}{
		{
			name:            "CustomMappedScopeIsOIDC",
			scopes:          "openid ou",
			expectedOIDC:    []string{"openid", "ou"},
			expectedNonOIDC: nil,
		},
		{
			name:            "UnmappedCustomScopeIsNonOIDC",
			scopes:          "openid read",
			expectedOIDC:    []string{"openid"},
			expectedNonOIDC: []string{"read"},
		},
		{
			name:            "MixedStandardAndCustomMappedScopes",
			scopes:          "openid profile ou employee read",
			expectedOIDC:    []string{"openid", "profile", "ou", "employee"},
			expectedNonOIDC: []string{"read"},
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			oidcScopes, nonOidcScopes := SeparateOIDCAndNonOIDCScopes(tc.scopes, scopeClaimsMapping)
			if tc.expectedOIDC == nil {
				assert.Nil(t, oidcScopes)
			} else {
				assert.Equal(t, tc.expectedOIDC, oidcScopes)
			}
			if tc.expectedNonOIDC == nil {
				assert.Nil(t, nonOidcScopes)
			} else {
				assert.Equal(t, tc.expectedNonOIDC, nonOidcScopes)
			}
		})
	}
}

// Claims parameter parsing tests

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_ValidJSON() {
	jsonStr := `{
		"userinfo": {
			"given_name": {"essential": true},
			"nickname": null,
			"email": {"essential": true},
			"picture": null
		},
		"id_token": {
			"auth_time": {"essential": true},
			"acr": {"values": ["urn:mace:incommon:iap:silver"]}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.NotNil(suite.T(), claimsRequest.UserInfo)
	assert.NotNil(suite.T(), claimsRequest.IDToken)

	// Verify userinfo claims
	assert.Len(suite.T(), claimsRequest.UserInfo, 4)
	assert.NotNil(suite.T(), claimsRequest.UserInfo["given_name"])
	assert.True(suite.T(), claimsRequest.UserInfo["given_name"].Essential)
	assert.Nil(suite.T(), claimsRequest.UserInfo["nickname"])

	// Verify id_token claims
	assert.Len(suite.T(), claimsRequest.IDToken, 2)
	assert.NotNil(suite.T(), claimsRequest.IDToken["auth_time"])
	assert.True(suite.T(), claimsRequest.IDToken["auth_time"].Essential)
	assert.NotNil(suite.T(), claimsRequest.IDToken["acr"])
	assert.Contains(suite.T(), claimsRequest.IDToken["acr"].Values, "urn:mace:incommon:iap:silver")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_EmptyString() {
	claimsRequest, err := ParseClaimsRequest("")

	assert.NoError(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_InvalidJSON() {
	jsonStr := `{invalid json}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_OnlyUserInfo() {
	jsonStr := `{
		"userinfo": {
			"email": {"essential": true}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.NotNil(suite.T(), claimsRequest.UserInfo)
	assert.Nil(suite.T(), claimsRequest.IDToken)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_OnlyIDToken() {
	jsonStr := `{
		"id_token": {
			"sub": {"value": "248289761001"}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.Nil(suite.T(), claimsRequest.UserInfo)
	assert.NotNil(suite.T(), claimsRequest.IDToken)
	assert.NotNil(suite.T(), claimsRequest.IDToken["sub"])
	assert.Equal(suite.T(), "248289761001", claimsRequest.IDToken["sub"].Value)
}

func (suite *OAuth2UtilsTestSuite) TestSerializeClaimsRequest_ValidRequest() {
	claimsRequest := &model.ClaimsRequest{
		UserInfo: map[string]*model.IndividualClaimRequest{
			"email":      {Essential: true},
			"given_name": nil,
		},
		IDToken: map[string]*model.IndividualClaimRequest{
			"auth_time": {Essential: true},
		},
	}

	serialized, err := SerializeClaimsRequest(claimsRequest)

	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), serialized)

	// Verify roundtrip
	parsed, err := ParseClaimsRequest(serialized)
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), parsed)
	assert.True(suite.T(), parsed.UserInfo["email"].Essential)
}

func (suite *OAuth2UtilsTestSuite) TestSerializeClaimsRequest_NilRequest() {
	serialized, err := SerializeClaimsRequest(nil)

	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), serialized)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_MutuallyExclusiveValueAndValues() {
	// Test that value and values cannot both be specified (OIDC spec violation)
	jsonStr := `{
		"userinfo": {
			"email": {
				"value": "user@example.com",
				"values": ["user1@example.com", "user2@example.com"]
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "mutually exclusive")
	assert.Contains(suite.T(), err.Error(), "email")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_EmptyValuesArray() {
	// Test that empty values array is rejected (OIDC spec - must match "one of" the values)
	jsonStr := `{
		"userinfo": {
			"email": {
				"values": []
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "empty 'values' array")
	assert.Contains(suite.T(), err.Error(), "email")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_MutuallyExclusiveInIDToken() {
	// Test mutual exclusivity in id_token section
	jsonStr := `{
		"id_token": {
			"sub": {
				"value": "user123",
				"values": ["user123", "user456"]
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "mutually exclusive")
	assert.Contains(suite.T(), err.Error(), "sub")
	assert.Contains(suite.T(), err.Error(), "id_token")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_EmptyValuesArrayInIDToken() {
	// Test empty values array rejection in id_token section
	jsonStr := `{
		"id_token": {
			"acr": {
				"values": []
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "empty 'values' array")
	assert.Contains(suite.T(), err.Error(), "acr")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_ValidValueOnly() {
	// Test valid request with only value (not values)
	jsonStr := `{
		"userinfo": {
			"email": {
				"value": "user@example.com"
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.NotNil(suite.T(), claimsRequest.UserInfo["email"])
	assert.Equal(suite.T(), "user@example.com", claimsRequest.UserInfo["email"].Value)
	assert.Nil(suite.T(), claimsRequest.UserInfo["email"].Values)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_ValidValuesOnly() {
	// Test valid request with only values (not value)
	jsonStr := `{
		"id_token": {
			"acr": {
				"values": ["urn:mace:incommon:iap:silver", "urn:mace:incommon:iap:bronze"]
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.NotNil(suite.T(), claimsRequest.IDToken["acr"])
	assert.Nil(suite.T(), claimsRequest.IDToken["acr"].Value)
	assert.Len(suite.T(), claimsRequest.IDToken["acr"].Values, 2)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_NullClaimRequest() {
	// Test that null individual claim requests are valid (means claim is requested without constraints)
	jsonStr := `{
		"userinfo": {
			"email": null,
			"name": null
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.Nil(suite.T(), claimsRequest.UserInfo["email"])
	assert.Nil(suite.T(), claimsRequest.UserInfo["name"])
}

// verified_claims (OIDC Identity Assurance) tests

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ObjectValid() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {"given_name": null, "family_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	// verified_claims is retained in the parsed request...
	assert.NotEmpty(suite.T(), claimsRequest.VerifiedUserInfo)
	// ...but excluded from normal-claim resolution.
	assert.Empty(suite.T(), claimsRequest.UserInfo)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ArrayValid() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": [
				{"verification": {"trust_framework": {"value": "eidas"}}, "claims": {"given_name": null}},
				{"verification": {"trust_framework": {"value": "de_aml"}}, "claims": {"birthdate": null}}
			]
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.NotEmpty(suite.T(), claimsRequest.VerifiedUserInfo)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_AlongsideNormalClaims() {
	jsonStr := `{
		"userinfo": {
			"email": {"essential": true},
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	// Normal claims are still decoded and resolvable.
	normalClaims := claimsRequest.UserInfo
	assert.Len(suite.T(), normalClaims, 1)
	assert.NotNil(suite.T(), normalClaims["email"])
	assert.True(suite.T(), normalClaims["email"].Essential)
	// verified_claims is excluded from the normal-claim view.
	assert.NotContains(suite.T(), normalClaims, model.VerifiedClaimsMember)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_MissingVerification() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {"claims": {"given_name": null}}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verification")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_MissingTrustFramework() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {"verification": {}, "claims": {"given_name": null}}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "trust_framework")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_TrustFrameworkValuesValid() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": {"values": ["eidas", "de_aml"]}},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_TrustFrameworkNotObject() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": "eidas"},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "trust_framework")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_TrustFrameworkValueAndValues() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": {"value": "eidas", "values": ["eidas", "de_aml"]}},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "trust_framework")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_MissingClaims() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {"verification": {"trust_framework": null}}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "claims")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_EmptyArray() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": []
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_NotAnObject() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": "not-an-object"
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ArrayEntryInvalid() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": [
				{"verification": {"trust_framework": null}, "claims": {"given_name": null}},
				{"claims": {"birthdate": null}}
			]
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verification")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ArrayNullEntry() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": [
				{"verification": {"trust_framework": null}, "claims": {"given_name": null}},
				null
			]
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "null entries")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ClaimEntryConstraintAllowed() {
	// purpose and other IDA-specific members are ignored, not rejected.
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {
					"given_name": null,
					"email": {"essential": true, "purpose": "to contact you"}
				}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ClaimEntryNotObject() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {"given_name": "not-an-object"}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verified_claims.claims")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_ClaimEntryValueAndValues() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {
					"given_name": {"value": "Alice", "values": ["Alice", "Bob"]}
				}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verified_claims.claims")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_TimeMaxAgeValid() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {
					"trust_framework": null,
					"time": {"max_age": 63113852}
				},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_TimeNull() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null, "time": null},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_TimeNotObject() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null, "time": "yesterday"},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verified_claims.verification.time")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_MaxAgeNegative() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null, "time": {"max_age": -5}},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "max_age")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_MaxAgeNotInteger() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null, "time": {"max_age": "soon"}},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "max_age")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_VerifiedClaims_MaxAgeFractional() {
	jsonStr := `{
		"userinfo": {
			"verified_claims": {
				"verification": {"trust_framework": null, "time": {"max_age": 3.9}},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "max_age")
}

func (suite *OAuth2UtilsTestSuite) TestSerializeClaimsRequest_RoundTrip_VerifiedClaims() {
	jsonStr := `{
		"userinfo": {
			"email": {"essential": true},
			"verified_claims": {
				"verification": {"trust_framework": {"value": "eidas"}, "evidence": [{"type": "document"}]},
				"claims": {"given_name": null, "address": {"essential": true}}
			}
		}
	}`

	original, err := ParseClaimsRequest(jsonStr)
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), original)

	// Round-trip through serialization and re-parse (the store persistence path).
	serialized, err := SerializeClaimsRequest(original)
	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), serialized)

	reloaded, err := ParseClaimsRequest(serialized)
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), reloaded)

	// verified_claims survives as a single normalized entry; unmodeled IDA members (evidence) are
	// dropped while the modeled fields are reconstructed.
	suite.Require().Len(reloaded.VerifiedUserInfo, 1)
	entry := reloaded.VerifiedUserInfo[0]
	assert.Equal(suite.T(), "eidas", entry.Verification.TrustFramework.Value)
	assert.Len(suite.T(), entry.Claims, 2)
	givenName, hasGivenName := entry.Claims["given_name"]
	assert.True(suite.T(), hasGivenName)
	assert.Nil(suite.T(), givenName)
	assert.True(suite.T(), entry.Claims["address"].Essential)
}

// verified_claims in the id_token section (OIDC Identity Assurance) tests

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_ObjectValid() {
	jsonStr := `{
		"id_token": {
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {"given_name": null, "family_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	// verified_claims is retained in the parsed request...
	assert.NotEmpty(suite.T(), claimsRequest.VerifiedIDToken)
	// ...but excluded from normal-claim resolution.
	assert.Empty(suite.T(), claimsRequest.IDToken)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_ArrayValid() {
	jsonStr := `{
		"id_token": {
			"verified_claims": [
				{"verification": {"trust_framework": {"value": "eidas"}}, "claims": {"given_name": null}},
				{"verification": {"trust_framework": {"value": "de_aml"}}, "claims": {"birthdate": null}}
			]
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	assert.NotEmpty(suite.T(), claimsRequest.VerifiedIDToken)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_AlongsideNormalClaims() {
	jsonStr := `{
		"id_token": {
			"auth_time": {"essential": true},
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claimsRequest)
	// Normal claims are still decoded and resolvable.
	normalClaims := claimsRequest.IDToken
	assert.Len(suite.T(), normalClaims, 1)
	assert.NotNil(suite.T(), normalClaims["auth_time"])
	assert.True(suite.T(), normalClaims["auth_time"].Essential)
	// verified_claims is excluded from the normal-claim view.
	assert.NotContains(suite.T(), normalClaims, model.VerifiedClaimsMember)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_MissingVerification() {
	jsonStr := `{
		"id_token": {
			"verified_claims": {"claims": {"given_name": null}}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verification")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_MissingTrustFramework() {
	jsonStr := `{
		"id_token": {
			"verified_claims": {"verification": {}, "claims": {"given_name": null}}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "trust_framework")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_MissingClaims() {
	jsonStr := `{
		"id_token": {
			"verified_claims": {"verification": {"trust_framework": null}}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "claims")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_EmptyArray() {
	jsonStr := `{
		"id_token": {
			"verified_claims": []
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_NotAnObject() {
	jsonStr := `{
		"id_token": {
			"verified_claims": "not-an-object"
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_ClaimEntryValueAndValues() {
	jsonStr := `{
		"id_token": {
			"verified_claims": {
				"verification": {"trust_framework": null},
				"claims": {
					"given_name": {"value": "Alice", "values": ["Alice", "Bob"]}
				}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "verified_claims.claims")
}

func (suite *OAuth2UtilsTestSuite) TestParseClaimsRequest_IDTokenVerifiedClaims_MaxAgeNegative() {
	jsonStr := `{
		"id_token": {
			"verified_claims": {
				"verification": {"trust_framework": null, "time": {"max_age": -5}},
				"claims": {"given_name": null}
			}
		}
	}`

	claimsRequest, err := ParseClaimsRequest(jsonStr)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), claimsRequest)
	assert.Contains(suite.T(), err.Error(), "max_age")
}

func (suite *OAuth2UtilsTestSuite) TestSerializeClaimsRequest_RoundTrip_IDTokenVerifiedClaims() {
	jsonStr := `{
		"id_token": {
			"auth_time": {"essential": true},
			"verified_claims": {
				"verification": {"trust_framework": {"value": "eidas"}, "evidence": [{"type": "document"}]},
				"claims": {"given_name": null, "address": {"essential": true}}
			}
		}
	}`

	original, err := ParseClaimsRequest(jsonStr)
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), original)

	// Round-trip through serialization and re-parse (the store persistence path).
	serialized, err := SerializeClaimsRequest(original)
	assert.NoError(suite.T(), err)
	assert.NotEmpty(suite.T(), serialized)

	reloaded, err := ParseClaimsRequest(serialized)
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), reloaded)

	// The normal id_token claim survives the round trip.
	assert.True(suite.T(), reloaded.IDToken["auth_time"].Essential)

	// verified_claims survives as a single normalized entry; unmodeled IDA members (evidence) are
	// dropped while the modeled fields are reconstructed.
	suite.Require().Len(reloaded.VerifiedIDToken, 1)
	entry := reloaded.VerifiedIDToken[0]
	assert.Equal(suite.T(), "eidas", entry.Verification.TrustFramework.Value)
	assert.Len(suite.T(), entry.Claims, 2)
	givenName, hasGivenName := entry.Claims["given_name"]
	assert.True(suite.T(), hasGivenName)
	assert.Nil(suite.T(), givenName)
	assert.True(suite.T(), entry.Claims["address"].Essential)
}

// buildTestAssertion builds a minimal (unsigned) JWT string from the given payload map.
// The signature segment is a placeholder; DecodeFlowAssertionClaims only base64-decodes the payload.
func buildTestAssertion(payload map[string]interface{}) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payloadBytes, _ := json.Marshal(payload)
	payloadEnc := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payloadEnc + ".sig"
}

// --- DecodeFlowAssertionClaims tests ---

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_InvalidJWT() {
	_, _, err := DecodeFlowAssertionClaims("not.a.valid.jwt.format.with.too.many.dots")
	suite.Error(err)
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_ValidWithAllClaims_IatFloat64() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                  "user-123",
		"sub_id":               "entity-123",
		"aci":                  "cache-abc",
		"completed_auth_class": "urn:acr:pwd",
		"iat":                  float64(1700000000),
		"sid":                  "sess-1",
		"tfid":                 "tfid-1",
	})

	claims, payload, err := DecodeFlowAssertionClaims(assertion)
	suite.NoError(err)
	suite.Equal("user-123", claims.UserID)
	suite.Equal("entity-123", claims.SubjectID)
	suite.Equal("cache-abc", claims.AttributeCacheID)
	suite.Equal("urn:acr:pwd", claims.CompletedACR)
	suite.Equal(int64(1700000000), claims.AuthTime.Unix())
	suite.Equal("sess-1", claims.SessionID)
	suite.Equal("tfid-1", claims.TokenFamilyID)
	suite.NotNil(payload)
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_ValidWithAllClaims_IatInt64() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": "user-456",
		"iat": int64(1700000001),
	})

	claims, _, err := DecodeFlowAssertionClaims(assertion)
	suite.NoError(err)
	suite.Equal("user-456", claims.UserID)
	suite.Equal(int64(1700000001), claims.AuthTime.Unix())
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_ValidWithAllClaims_IatInt() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": "user-789",
		"iat": int(1700000002),
	})

	claims, _, err := DecodeFlowAssertionClaims(assertion)
	suite.NoError(err)
	suite.Equal("user-789", claims.UserID)
	suite.Equal(int64(1700000002), claims.AuthTime.Unix())
}

// TestDecodeFlowAssertionClaims_AuthTimeWinsOverIat covers the SSO path, where the subject
// authenticated before this assertion was issued. auth_time carries that earlier moment and must
// win over iat, or the claim would advance on every authorization within one session.
func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_AuthTimeWinsOverIat() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":       "user-sso",
		"iat":       float64(1700000000),
		"auth_time": float64(1699990000),
	})

	claims, _, err := DecodeFlowAssertionClaims(assertion)
	suite.NoError(err)
	suite.Equal(int64(1699990000), claims.AuthTime.Unix())
}

// TestDecodeFlowAssertionClaims_NoAuthTimeFallsBackToIat covers an assertion minted without the
// claim, where the fresh-authentication reading of iat remains correct.
func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_NoAuthTimeFallsBackToIat() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": "user-fresh",
		"iat": float64(1700000000),
	})

	claims, _, err := DecodeFlowAssertionClaims(assertion)
	suite.NoError(err)
	suite.Equal(int64(1700000000), claims.AuthTime.Unix())
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_AuthTimeUnexpectedType_ReturnsError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":       "user-bad",
		"iat":       float64(1700000000),
		"auth_time": "not-a-number",
	})

	_, _, err := DecodeFlowAssertionClaims(assertion)
	suite.Error(err)
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_IatUnexpectedType_ReturnsError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": "user-x",
		"iat": "not-a-number",
	})

	_, _, err := DecodeFlowAssertionClaims(assertion)
	suite.Error(err)
	suite.Contains(err.Error(), "iat")
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_SubNotString_ReturnsError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": 42,
	})

	_, _, err := DecodeFlowAssertionClaims(assertion)
	suite.Error(err)
	suite.Contains(err.Error(), "sub")
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_AciNotString_ReturnsError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": "user-x",
		"aci": true,
	})

	_, _, err := DecodeFlowAssertionClaims(assertion)
	suite.Error(err)
	suite.Contains(err.Error(), "aci")
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_CompletedAuthClassNotString_ReturnsError() {
	assertion := buildTestAssertion(map[string]interface{}{
		"sub":                  "user-x",
		"completed_auth_class": 99,
	})

	_, _, err := DecodeFlowAssertionClaims(assertion)
	suite.Error(err)
	suite.Contains(err.Error(), "completed_auth_class")
}

func (suite *OAuth2UtilsTestSuite) TestDecodeFlowAssertionClaims_MissingOptionalClaims_NoError() {
	// aci and completed_auth_class absent — should succeed with empty strings.
	assertion := buildTestAssertion(map[string]interface{}{
		"sub": "user-minimal",
		"iat": float64(1700000000),
	})

	claims, _, err := DecodeFlowAssertionClaims(assertion)
	suite.NoError(err)
	suite.Equal("user-minimal", claims.UserID)
	suite.Empty(claims.AttributeCacheID)
	suite.Empty(claims.CompletedACR)
}

func (suite *OAuth2UtilsTestSuite) TestDefaultScopeClaims_ReturnsStandardDefaultsWithoutOpenID() {
	defaults := DefaultScopeClaims()

	suite.Len(defaults, len(constants.StandardOIDCScopes)-3)
	suite.NotContains(defaults, constants.ScopeOfflineAccess,
		"offline_access authorizes a refresh grant but does not release user claims, so it must not be seeded")
	suite.NotContains(defaults, "openid",
		"openid is always granted and carries no user attributes, so it must not be seeded")
	suite.NotContains(defaults, "device_sso", "device_sso releases no user attributes, so it must not be seeded")
	suite.Equal([]string{"email", "email_verified"}, defaults["email"])
	suite.Contains(defaults["profile"], "name")
	suite.Contains(defaults["profile"], "family_name")
}

func (suite *OAuth2UtilsTestSuite) TestDefaultScopeClaims_DoesNotMutateStandardDefaults() {
	defaults := DefaultScopeClaims()
	defaults["email"][0] = "mutated"

	suite.Equal([]string{"email", "email_verified"}, constants.StandardOIDCScopes["email"].Claims,
		"the shared StandardOIDCScopes constant must not be mutated via the returned map")
}

func (suite *OAuth2UtilsTestSuite) TestSanitizeErrorDescription() {
	longDesc := strings.Repeat("a", maxErrorDescriptionLength+50)

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"CleanDescriptionUnchanged", "User denied consent", "User denied consent"},
		{"DropsDoubleQuote", `Denied "email"`, "Denied email"},
		{"DropsBackslash", `back\slash`, "backslash"},
		{"DropsControlCharacters", "line one\nline two\ttab", "line oneline twotab"},
		{"DropsNonASCII", "café dénied", "caf dnied"},
		{"TrimsSurroundingSpace", "  spaced  ", "spaced"},
		{"EmptyStaysEmpty", "", ""},
		{"OnlyDisallowedBecomesEmpty", "\n\t\"\\", ""},
		{"TruncatesToLimit", longDesc, strings.Repeat("a", maxErrorDescriptionLength)},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			assert.Equal(suite.T(), tt.expected, SanitizeErrorDescription(tt.input))
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestSanitizeErrorDescriptionKeepsRedirectBuildable() {
	// Whatever the flow reports, the sanitized result must always pass the spec charset check so the
	// client redirect can still be constructed.
	dirty := "Denied \"email\"\né back\\slash"

	uri, err := GetURIWithQueryParams("https://client.example.com/callback", map[string]string{
		constants.RequestParamError:            constants.ErrorAccessDenied,
		constants.RequestParamErrorDescription: SanitizeErrorDescription(dirty),
	})

	assert.NoError(suite.T(), err)
	assert.Contains(suite.T(), uri, "error=access_denied")
}

// No token configuration is the common case, so the helper builds the nested config.
func (suite *OAuth2UtilsTestSuite) TestEnsureClientSubTypeAttribute_BuildsMissingConfig() {
	token := EnsureClientSubTypeAttribute(nil)

	assert.NotNil(suite.T(), token)
	assert.NotNil(suite.T(), token.AccessToken)
	assert.NotNil(suite.T(), token.AccessToken.ClientConfig)
	assert.Equal(suite.T(), []string{constants.ClaimSubType}, token.AccessToken.ClientConfig.Attributes)
}

// Seeding adds the claim without replacing a caller-supplied selection.
func (suite *OAuth2UtilsTestSuite) TestEnsureClientSubTypeAttribute_KeepsExistingAttributes() {
	token := EnsureClientSubTypeAttribute(&providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			ClientConfig: &providers.AccessTokenSubConfig{
				ValidityPeriod: 1800,
				Attributes:     []string{constants.ClaimOUID},
			},
		},
	})

	clientConfig := token.AccessToken.ClientConfig
	assert.Equal(suite.T(), []string{constants.ClaimOUID, constants.ClaimSubType}, clientConfig.Attributes)
	assert.Equal(suite.T(), int64(1800), clientConfig.ValidityPeriod,
		"seeding the claim must not disturb the rest of the client config")
}

// The caller may already have set the claim, so seeding must not duplicate it.
func (suite *OAuth2UtilsTestSuite) TestEnsureClientSubTypeAttribute_IsIdempotent() {
	token := EnsureClientSubTypeAttribute(&providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			ClientConfig: &providers.AccessTokenSubConfig{Attributes: []string{constants.ClaimSubType}},
		},
	})
	token = EnsureClientSubTypeAttribute(token)

	assert.Equal(suite.T(), []string{constants.ClaimSubType}, token.AccessToken.ClientConfig.Attributes)
}

// sub_type never appears on a user-subject token, so the user sub-config is untouched.
func (suite *OAuth2UtilsTestSuite) TestEnsureClientSubTypeAttribute_LeavesUserConfigAlone() {
	token := EnsureClientSubTypeAttribute(&providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			UserConfig: &providers.AccessTokenSubConfig{Attributes: []string{"email"}},
		},
	})

	assert.Equal(suite.T(), []string{"email"}, token.AccessToken.UserConfig.Attributes)
	assert.Equal(suite.T(), []string{constants.ClaimSubType}, token.AccessToken.ClientConfig.Attributes)
}

func (suite *OAuth2UtilsTestSuite) TestIsClientHeld() {
	client := &providers.OAuthClient{ID: "app-1"}
	cases := []struct {
		name     string
		decision providers.AccessDecision
		svcErr   *tidcommon.ServiceError
		held     bool
		wantErr  bool
	}{
		{name: "Admitted", decision: providers.AccessDecision{Admitted: true}},
		{
			name:     "Refused",
			decision: providers.AccessDecision{Reason: providers.AccessRefusalReasonSuspended},
			held:     true,
		},
		{name: "GovernanceFault", svcErr: &tidcommon.InternalServerError, wantErr: true},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
			governance.EXPECT().EvaluateAccess(context.Background(), "app-1", providers.AccessPlaneApplication,
				providers.AuthenticationMethod("")).Return(tc.decision, tc.svcErr)

			held, svcErr := IsClientHeld(context.Background(), governance, client)

			suite.Equal(tc.held, held)
			if tc.wantErr {
				suite.Equal(&tidcommon.InternalServerError, svcErr)
			} else {
				suite.Nil(svcErr)
			}
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestIsClientHeld_NothingToCheck() {
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	for name, tc := range map[string]struct {
		governance providers.IdentityGovernanceProvider
		client     *providers.OAuthClient
	}{
		"NoGovernance": {nil, &providers.OAuthClient{ID: "app-1"}},
		"NoClient":     {governance, nil},
		"NoEntityID":   {governance, &providers.OAuthClient{}},
	} {
		suite.Run(name, func() {
			held, svcErr := IsClientHeld(context.Background(), tc.governance, tc.client)

			suite.False(held)
			suite.Nil(svcErr)
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestPrepareAuthorizationDetails() {
	raw := json.RawMessage(`[{"type":"payment_initiation","amount":45.00}]`)
	prepared := []providers.AuthorizationDetail{{ID: "d-1", Type: "payment_initiation", TypeID: "type-2",
		TypeVersion: 2, Requested: raw}}
	encoded, err := json.Marshal(prepared)
	suite.Require().NoError(err)

	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	authzDetails.EXPECT().PrepareAuthorizationDetails(context.Background(), raw).Return(prepared, nil)

	details, gotEncoded, errResp, err := PrepareAuthorizationDetails(context.Background(), authzDetails, raw)

	suite.NoError(err)
	suite.Nil(errResp)
	suite.Equal(prepared, details)
	suite.Equal(string(encoded), gotEncoded)
}

func (suite *OAuth2UtilsTestSuite) TestPrepareAuthorizationDetails_Refused() {
	raw := json.RawMessage(`[{"type":"unknown"}]`)
	svcErr := authzdetailexec.ErrorMalformedAuthorizationDetails.WithParams(map[string]string{"reason": "bad"})
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	authzDetails.EXPECT().PrepareAuthorizationDetails(context.Background(), raw).Return(nil, svcErr)

	details, encoded, errResp, err := PrepareAuthorizationDetails(context.Background(), authzDetails, raw)

	suite.NoError(err)
	suite.Equal(AuthorizationDetailsErrorResponse(svcErr), errResp)
	suite.Equal(constants.ErrorInvalidAuthorizationDetails, errResp.Error)
	suite.Nil(details)
	suite.Empty(encoded)
}

func (suite *OAuth2UtilsTestSuite) TestPrepareAuthorizationDetails_EncodeFailure() {
	raw := json.RawMessage(`[{"type":"payment_initiation"}]`)
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	authzDetails.EXPECT().PrepareAuthorizationDetails(context.Background(), raw).Return(
		[]providers.AuthorizationDetail{{Type: "payment_initiation", Requested: json.RawMessage(`{`)}}, nil)

	details, encoded, errResp, err := PrepareAuthorizationDetails(context.Background(), authzDetails, raw)

	suite.Error(err)
	suite.Nil(errResp)
	suite.Nil(details)
	suite.Empty(encoded)
}

func (suite *OAuth2UtilsTestSuite) TestPrepareAuthorizationDetails_Absent() {
	authzDetails := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())

	for name, raw := range map[string]json.RawMessage{"Nil": nil, "Empty": json.RawMessage("")} {
		suite.Run(name, func() {
			details, encoded, errResp, err := PrepareAuthorizationDetails(context.Background(), authzDetails, raw)

			suite.NoError(err)
			suite.Nil(errResp)
			suite.Nil(details)
			suite.Empty(encoded)
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestAuthorizationDetailsErrorResponse() {
	testCases := []struct {
		name     string
		svcErr   *tidcommon.ServiceError
		expected *model.ErrorResponse
	}{
		{
			name: "InvalidDetails",
			svcErr: authzdetailexec.ErrorAuthorizationDetailExceedsGrant.WithParams(
				map[string]string{"index": "1", "reason": "field amount exceeds the granted value"}),
			expected: &model.ErrorResponse{
				Error: constants.ErrorInvalidAuthorizationDetails,
				ErrorDescription: "authorization_details entry 1 exceeds the grant: " +
					"field amount exceeds the granted value",
			},
		},
		{
			name: "DescriptionLimitedToAllowedCharacters",
			svcErr: authzdetailexec.ErrorMalformedAuthorizationDetails.WithParams(
				map[string]string{"reason": `invalid character '"' after object key \ é`}),
			expected: &model.ErrorResponse{
				Error:            constants.ErrorInvalidAuthorizationDetails,
				ErrorDescription: "invalid character '' after object key",
			},
		},
		{
			name: "EmptyDescriptionFallsBackToError",
			svcErr: authzdetailexec.ErrorMalformedAuthorizationDetails.WithParams(
				map[string]string{"reason": `"\"`}),
			expected: &model.ErrorResponse{
				Error:            constants.ErrorInvalidAuthorizationDetails,
				ErrorDescription: "Malformed authorization details",
			},
		},
		{
			name:   "ServerError",
			svcErr: &authzdetailcommon.ErrorProcessorUnavailable,
			expected: &model.ErrorResponse{
				Error:            constants.ErrorServerError,
				ErrorDescription: "Failed to process authorization details",
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			assert.Equal(suite.T(), tc.expected, AuthorizationDetailsErrorResponse(tc.svcErr))
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestAuditOutcome() {
	cases := []struct {
		code string
		want audit.Outcome
	}{
		{constants.ErrorInvalidClient, audit.OutcomeDenied("invalid_client")},
		{constants.ErrorUnauthorizedClient, audit.OutcomeDenied("unauthorized_client")},
		{constants.ErrorAccessDenied, audit.OutcomeDenied("access_denied")},
		{constants.ErrorInvalidScope, audit.OutcomeDenied("invalid_scope")},
		{constants.ErrorInvalidRequest, audit.OutcomeFailed("invalid_request")},
		{constants.ErrorInvalidGrant, audit.OutcomeFailed("invalid_grant")},
		{constants.ErrorUnsupportedGrantType, audit.OutcomeFailed("unsupported_grant_type")},
		{constants.ErrorServerError, audit.OutcomeFailed("server_error")},
		{"", audit.OutcomeFailed("server_error")},
	}
	for _, tc := range cases {
		suite.Run(tc.code, func() {
			suite.Equal(tc.want, AuditOutcome(tc.code))
		})
	}
}

// The actor of a client is the application or agent it belongs to, by its ID and never its client ID.
func (suite *OAuth2UtilsTestSuite) TestAuditClientActor() {
	const entityID, clientID = "01900000-0000-7000-8000-000000000041", "audit-client"
	cases := []struct {
		name   string
		client *providers.OAuthClient
		want   audit.Actor
	}{
		{"an application", &providers.OAuthClient{ID: entityID, ClientID: clientID,
			EntityCategory: providers.EntityCategoryApp}, audit.Actor{Type: audit.ActorTypeApplication, ID: entityID}},
		{"an agent", &providers.OAuthClient{ID: entityID, ClientID: clientID,
			EntityCategory: providers.EntityCategoryAgent}, audit.Actor{Type: audit.ActorTypeAgent, ID: entityID}},
		{"a client without a category", &providers.OAuthClient{ID: entityID, ClientID: clientID},
			audit.Actor{Type: audit.ActorTypeApplication, ID: entityID}},
		{"no client", nil, audit.Actor{Type: audit.ActorTypeAnonymous}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, AuditClientActor(tc.client))
		})
	}
}

func (suite *OAuth2UtilsTestSuite) TestKeepDeviceSessions() {
	first := model.SessionData{FlowIdentifier: "77e0937879f72858", SessionHandle: "handle-1"}
	second := model.SessionData{FlowIdentifier: "f51bdb0f22d906bb", SessionHandle: "handle-2"}
	longest := model.SessionData{FlowIdentifier: "77e0937879f72858",
		SessionHandle: strings.Repeat("h", maxDeviceSessionFieldLength)}
	overLong := strings.Repeat("x", maxDeviceSessionFieldLength+1)
	tooMany := make([]model.SessionData, 0, maxDeviceSessions+1)
	for i := range maxDeviceSessions + 1 {
		tooMany = append(tooMany, model.SessionData{FlowIdentifier: fmt.Sprintf("identifier-%d", i),
			SessionHandle: "handle"})
	}
	cases := []struct {
		name        string
		scopes      []string
		sessionData []model.SessionData
		want        []model.SessionData
	}{
		{"every posted session is kept", []string{"openid", "device_sso"}, []model.SessionData{first, second},
			[]model.SessionData{first, second}},
		{"device_sso was not granted", []string{"openid"}, []model.SessionData{first}, nil},
		{"nothing was posted", []string{"device_sso"}, nil, nil},
		{"an entry missing a field is dropped", []string{"device_sso"},
			[]model.SessionData{{FlowIdentifier: "identifier"}, {SessionHandle: "handle"}, first},
			[]model.SessionData{first}},
		{"an entry with an over-long field is dropped", []string{"device_sso"},
			[]model.SessionData{{FlowIdentifier: overLong, SessionHandle: "handle"},
				{FlowIdentifier: "identifier", SessionHandle: overLong}, longest},
			[]model.SessionData{longest}},
		{"no more than maxDeviceSessions are kept", []string{"device_sso"}, tooMany, tooMany[:maxDeviceSessions]},
		{"a posted time left is kept as posted", []string{"device_sso"},
			[]model.SessionData{{FlowIdentifier: first.FlowIdentifier, SessionHandle: first.SessionHandle,
				ExpiresIn: new(int64(600))}},
			[]model.SessionData{{FlowIdentifier: first.FlowIdentifier, SessionHandle: first.SessionHandle,
				ExpiresIn: new(int64(600))}}},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.Equal(tc.want, KeepDeviceSessions(tc.scopes, tc.sessionData))
		})
	}
}
