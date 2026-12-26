// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package tokenservice

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/idp"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/constants"
	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/utils"
	sharedrevocation "github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/jtimock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
)

const (
	testJWTTokenString = "test.jwt.token"     //nolint:gosec // Test token, not a real credential
	invalidJWTFormat   = "invalid.jwt.format" //nolint:gosec // Test token, not a real credential
	testClientID       = "client123"
)

type TokenValidatorTestSuite struct {
	suite.Suite
	mockJWTService         *jwtmock.JWTServiceInterfaceMock
	mockEnforcementService *revocationmock.EnforcementServiceInterfaceMock
	mockJTIStore           *jtimock.JTIStoreInterfaceMock
	validator              *tokenValidator
	oauthApp               *providers.OAuthClient
}

func TestTokenValidatorTestSuite(t *testing.T) {
	suite.Run(t, new(TokenValidatorTestSuite))
}

func (suite *TokenValidatorTestSuite) SetupTest() {
	config.ResetServerRuntime()

	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://example.com",
			ValidityPeriod: 3600,
			Audience:       "application", // Default audience for tests
			Leeway:         30,            // 30 seconds leeway for clock skew
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockEnforcementService = revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	// Default: tokens are not revoked. Individual tests override this to exercise revocation.
	suite.mockEnforcementService.On("EnsureNotRevoked", mock.Anything, mock.Anything).Return(nil).Maybe()
	suite.mockJTIStore = jtimock.NewJTIStoreInterfaceMock(suite.T())
	// Default: every assertion is being redeemed for the first time. Replay tests override this.
	suite.mockJTIStore.On("RecordJTI", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(true, nil).Maybe()
	suite.validator = &tokenValidator{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{
				Issuer:         "https://example.com",
				ValidityPeriod: 3600,
				Audience:       "application",
				Leeway:         30,
			},
		},
		jwtService:         suite.mockJWTService,
		enforcementService: suite.mockEnforcementService,
		jtiStore:           suite.mockJTIStore,
	}

	suite.oauthApp = &providers.OAuthClient{
		ClientID: "test-client",
	}
}

// Helper function to create a test JWT token
func (suite *TokenValidatorTestSuite) createTestJWT(claims map[string]interface{}) string {
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
	}

	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	return fmt.Sprintf("%s.%s.signature", headerB64, claimsB64)
}

// getDefaultAudience returns the configured default audience from the validator cfg.
func (suite *TokenValidatorTestSuite) getDefaultAudience() string {
	defaultAudience := suite.validator.cfg.JWT.Audience
	if defaultAudience == "" {
		suite.T().Skip("Default audience not configured in validator cfg")
		return ""
	}
	return defaultAudience
}

const testThunderIssuer = "https://thunder.io"

func (suite *TokenValidatorTestSuite) TestIsSelfIssuer_WithValidDeploymentIssuer() {
	suite.validator.cfg.JWT.Issuer = testThunderIssuer
	result := suite.validator.isSelfIssuer(testThunderIssuer)

	assert.True(suite.T(), result)
}

func (suite *TokenValidatorTestSuite) TestIsSelfIssuer_WithInvalidIssuer() {
	suite.validator.cfg.JWT.Issuer = testThunderIssuer
	result := suite.validator.isSelfIssuer("https://evil.example.com")

	assert.False(suite.T(), result)
}

func (suite *TokenValidatorTestSuite) TestIsSelfIssuer_WithEmptyIssuer() {
	suite.validator.cfg.JWT.Issuer = testThunderIssuer
	result := suite.validator.isSelfIssuer("")

	assert.False(suite.T(), result)
}

// ============================================================================
// ValidateSubjectToken Tests - Success Cases
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Success_BasicToken() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":   "user123",
		"iss":   "https://example.com",
		"aud":   defaultAudience, // Use default audience for the issuer
		"exp":   float64(now + 3600),
		"nbf":   float64(now - 60),
		"scope": "read write",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// A self-issued token's aci claim is carried on the claims, so token exchange can resolve a mapped
// sub to its entity.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Success_CarriesAttributeCacheID() {
	now := time.Now().Unix()
	token := suite.createTestJWT(map[string]interface{}{
		"sub": "user@example.com",
		"iss": "https://example.com",
		"aud": suite.getDefaultAudience(),
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"aci": "cache-1",
	})
	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "cache-1", result.AttributeCacheID)
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Success_WithTokenConfig() {
	// App with token config should still validate using server-level issuer from config
	customOAuthApp := &providers.OAuthClient{
		ClientID: "test-client",
		Token:    &providers.OAuthTokenConfig{},
	}

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, customOAuthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Success_WithoutNbfClaim() {
	defaultAudience := suite.getDefaultAudience()

	// nbf is optional, should succeed without it
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience, // Use default audience for the issuer
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Success_WithEmptyScopes() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience, // Use default audience for the issuer
		"exp": float64(now + 3600),
		// No scope claim
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestExtractSubjectTokenClaims_MapsReservedSubClaimToAttributes() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":        "user123",
		"iss":        "https://example.com",
		"aud":        suite.getDefaultAudience(),
		"exp":        float64(now + 3600),
		"given_name": "Jane",
	}
	mappings := []providers.AttributeMapping{
		{ExternalAttribute: "sub", LocalAttribute: "username"},
		{ExternalAttribute: "sub", LocalAttribute: "email"},
		{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
	}

	result, err := suite.validator.extractSubjectTokenClaims(
		"", "https://example.com", claims, suite.oauthApp, mappings, MappedAuthorization{})

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	// The sub value flows into every attribute it is mapped to.
	assert.Equal(suite.T(), "user123", result.UserAttributes["username"])
	assert.Equal(suite.T(), "user123", result.UserAttributes["email"])
	assert.Equal(suite.T(), "Jane", result.UserAttributes["firstName"])
	// Reserved claims are still filtered out of the attribute set.
	assert.NotContains(suite.T(), result.UserAttributes, "sub")
	// Mappings copy rather than rename, so the source claim survives alongside the local attribute.
	assert.Equal(suite.T(), "Jane", result.UserAttributes["given_name"])
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_InvalidJWTFormat() {
	token := invalidJWTFormat

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to decode token")
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_MalformedJWT() {
	token := "not-a-jwt-at-all" //nolint:gosec // Test token, not a real credential

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to decode token")
}

// An ID-JAG is an authorization grant, not a subject token; ValidateSubjectToken must reject any token
// whose typ header marks it as an ID-JAG before any signature or claim processing (typ confusion).
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_IDJAGTypRejected() {
	header := map[string]interface{}{"alg": "RS256", "typ": jwt.TokenTypeIDJAG}
	claims := map[string]interface{}{
		"iss": suite.validator.cfg.JWT.Issuer,
		"sub": "user123",
		"exp": float64(time.Now().Unix() + 3600),
	}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	token := fmt.Sprintf("%s.%s.signature",
		base64.RawURLEncoding.EncodeToString(headerJSON),
		base64.RawURLEncoding.EncodeToString(claimsJSON))

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(),
		`a token of type "oauth-id-jag+jwt" cannot be presented as a subject_token`)
}

// A self-issued back-channel logout token is rejected on its typ header before its signature is checked.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_LogoutTokenTypRejected() {
	header := map[string]interface{}{"alg": "RS256", "typ": jwt.TokenTypeLogout}
	claims := map[string]interface{}{
		"iss": suite.validator.cfg.JWT.Issuer,
		"sub": "user123",
		"aud": testAppID,
		"sid": "session-1",
		"exp": float64(time.Now().Unix() + 120),
	}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	token := fmt.Sprintf("%s.%s.signature",
		base64.RawURLEncoding.EncodeToString(headerJSON),
		base64.RawURLEncoding.EncodeToString(claimsJSON))

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), `a token of type "logout+jwt" cannot be presented as a subject_token`)
	suite.mockJWTService.AssertNotCalled(suite.T(), "VerifyJWTSignature", mock.Anything, mock.Anything)
}

// A self-issued token whose typ is neither the generic nor an access token type is refused before its
// signature is checked, so a token type added later with its own typ is not exchangeable by default.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_UnlistedSelfIssuedTypRejected() {
	header := map[string]interface{}{"alg": "RS256", "typ": "example+jwt"}
	claims := map[string]interface{}{
		"iss": suite.validator.cfg.JWT.Issuer,
		"sub": "user123",
		"aud": testAppID,
		"exp": float64(time.Now().Unix() + 3600),
	}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	token := fmt.Sprintf("%s.%s.signature",
		base64.RawURLEncoding.EncodeToString(headerJSON),
		base64.RawURLEncoding.EncodeToString(claimsJSON))

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), `a token of type "example+jwt" cannot be presented as a subject_token`)
	suite.mockJWTService.AssertNotCalled(suite.T(), "VerifyJWTSignature", mock.Anything, mock.Anything)
}

// ============================================================================
// ValidateSubjectToken Tests - Issuer Validation Errors
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_MissingIssuerClaim() {
	claims := map[string]interface{}{
		"sub": "user123",
		// Missing iss claim
	}
	token := suite.createTestJWT(claims)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing 'iss' claim")
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_InvalidIssuerType() {
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": 12345, // Wrong type
	}
	token := suite.createTestJWT(claims)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing 'iss' claim")
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_UntrustedIssuer() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://evil-issuer.com",
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to exchange token for issuer")
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_InvalidSignature() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "SIGNATURE_VERIFICATION_FAILED",
			Error: tidcommon.I18nMessage{
				Key: "error.test.signature_verification_failed", DefaultValue: "Signature verification failed",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key:          "error.test.the_jwt_signature_verification_failed",
				DefaultValue: "The JWT signature verification failed",
			},
		})

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid subject token signature")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// ValidateSubjectToken Tests - Claims Validation Errors
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_MissingSubClaim() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"iss": "https://example.com",
		"exp": float64(now + 3600),
		// Missing sub claim
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_InvalidSubType() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": 12345, // Wrong type
		"iss": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_ExpiredToken() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now - 3600), // Expired
		"nbf": float64(now - 7200),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token has expired")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_NotYetValid() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now + 3600),
		"nbf": float64(now + 1800), // Not yet valid
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token not yet valid")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestVerifyTokenSignatureByIssuer_Success_ServerIssuer() {
	token := testJWTTokenString

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	err := suite.validator.verifyTokenSignatureByIssuer(context.Background(), token, "https://example.com")

	assert.NoError(suite.T(), err)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestVerifyTokenSignatureByIssuer_Success_WithTokenConfig() {
	// Server-level issuer is used for signature verification regardless of app token config
	token := testJWTTokenString

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	err := suite.validator.verifyTokenSignatureByIssuer(context.Background(), token, "https://example.com")

	assert.NoError(suite.T(), err)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestVerifyTokenSignatureByIssuer_Error_SignatureFailure() {
	token := testJWTTokenString

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "SIGNATURE_MISMATCH",
			Error: tidcommon.I18nMessage{
				Key: "error.test.signature_mismatch", DefaultValue: "Signature mismatch",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.the_jwt_signature_does_not_match", DefaultValue: "The JWT signature does not match",
			},
		})

	err := suite.validator.verifyTokenSignatureByIssuer(context.Background(), token, "https://example.com")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "failed to verify token signature")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestVerifyTokenSignatureByIssuer_Error_ExternalIssuerNotSupported() {
	// External issuer (not in trusted server issuers)
	token := testJWTTokenString

	err := suite.validator.verifyTokenSignatureByIssuer(context.Background(), token, "https://external-idp.com")

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "no verification method configured for issuer")
	assert.Contains(suite.T(), err.Error(), "https://external-idp.com")
}

func (suite *TokenValidatorTestSuite) TestFederationScenario_DecodeBeforeVerify() {
	defaultAudience := suite.getDefaultAudience()

	// This test verifies the decode-first approach for federation
	// Token with valid issuer should pass issuer check before signature verification
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience, // Use default audience for the issuer
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	// Signature verification should be called AFTER issuer validation
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestFederationScenario_FailFastOnUntrustedIssuer() {
	// Token with untrusted issuer should fail before signature verification
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://untrusted-issuer.com",
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	// Should not call VerifyJWTSignature because issuer check fails first
	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to exchange token for issuer")
	// VerifyJWTSignature should NOT have been called
	suite.mockJWTService.AssertNotCalled(suite.T(), "VerifyJWTSignature")
}

func (suite *TokenValidatorTestSuite) TestFederationScenario_OnlyServerIssuerIsValid() {
	// Only the server-level issuer from config is accepted; app-level issuers are no longer supported
	appWithTokenConfig := &providers.OAuthClient{
		ClientID: "test-client",
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{},
		},
	}

	now := time.Now().Unix()

	// Test token from server issuer (matches config-level issuer)
	claimsValid := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now + 3600),
	}
	tokenValid := suite.createTestJWT(claimsValid)
	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, tokenValid).Return(nil)

	resultValid, errValid := suite.validator.ValidateSubjectToken(
		context.Background(), tokenValid, appWithTokenConfig)
	assert.NoError(suite.T(), errValid)
	assert.NotNil(suite.T(), resultValid)

	// Test token from unknown issuer (not in valid issuers - should fail)
	claimsInvalid := map[string]interface{}{
		"sub": "user456",
		"iss": "https://unknown-issuer.com",
		"exp": float64(now + 3600),
	}
	tokenInvalid := suite.createTestJWT(claimsInvalid)

	resultInvalid, errInvalid := suite.validator.ValidateSubjectToken(
		context.Background(), tokenInvalid, appWithTokenConfig)
	assert.Error(suite.T(), errInvalid)
	assert.Nil(suite.T(), resultInvalid)
	assert.Contains(suite.T(), errInvalid.Error(), "failed to exchange token for issuer")
	// VerifyJWTSignature should NOT have been called for untrusted issuer
	suite.mockJWTService.AssertNotCalled(suite.T(), "VerifyJWTSignature", tokenInvalid)

	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestFederationScenario_FutureExternalIssuerSupport() {
	// This test documents the intended behavior for future external issuer support
	// When JWKS support is added, verifyTokenSignatureByIssuer should use JWKS endpoint

	token := testJWTTokenString
	externalIssuer := "https://external-idp.com"

	// Currently returns error because no JWKS support yet
	err := suite.validator.verifyTokenSignatureByIssuer(context.Background(), token, externalIssuer)

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "no verification method configured")

	// TODO: When JWKS support is added, this should:
	// 1. Fetch JWKS from external issuer's .well-known endpoint
	// 2. Verify signature using public key from JWKS
	// 3. Return nil on success
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Security_RejectsTokenWithoutExp() {
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		// Missing exp claim - security risk
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	// Should reject tokens without expiration
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_EdgeCase_VeryLongToken() {
	defaultAudience := suite.getDefaultAudience()
	now := time.Now().Unix()
	largeClaims := map[string]interface{}{
		"sub":   "user123",
		"iss":   "https://example.com",
		"aud":   defaultAudience, // Use default audience for the issuer
		"exp":   float64(now + 3600),
		"large": string(make([]byte, 10000)), // 10KB of data
	}
	token := suite.createTestJWT(largeClaims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// §1 — Auth-assertion multi-aud rejection test
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_AuthAssertion_RejectsMultiAud() {
	// Auth assertions with more than one audience element must be rejected (defense-in-depth;
	// auth assertions are a narrow control surface).
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       []interface{}{"a", "b"},
		"exp":       float64(now + 3600),
		"assurance": "high", // marks this as an auth assertion
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "auth assertion must have a single audience")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// §1 — Non-assertion multi-aud tests
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_NonAssertion_AcceptsMultiAud() {
	// Non-assertion subject tokens with a multi-value aud are accepted when at least one element
	// matches the requesting app's EntityID or the configured default audience.
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": []interface{}{"x", "y"},
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	oauthAppWithID := &providers.OAuthClient{
		ClientID: "test-client",
		ID:       "x", // Matches one element of the aud array.
	}

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, oauthAppWithID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"x", "y"}, result.Aud)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_NonAssertion_ToleratesMalformedAud() {
	// Non-assertion subject tokens with a malformed aud (wrong type) do NOT return an error;
	// Aud is set to nil/empty for legacy tolerance. Downstream code treats nil Aud as
	// "no declared audience".
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": 123, // numeric — wrong type, silently ignored
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.Aud)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// ValidateIDJAGSubjectToken Tests (draft-ietf-oauth-identity-assertion-authz-grant)
// The ID-JAG issuance leg requires a genuine self-issued ID token as the subject_token.
// ============================================================================

// A genuine self-issued ID token (typ=JWT, no access_token_sub, sub set, aud contains the client)
// is accepted and its claims are returned.
func (suite *TokenValidatorTestSuite) TestValidateIDJAGSubjectToken_Success() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": testClientID,
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateIDJAGSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	assert.Equal(suite.T(), []string{testClientID}, result.Aud)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Core token-laundering regression: an access token (typ=at+jwt) whose sub and aud=[client_id]
// would satisfy the ID-JAG client binding under the old aud-only logic is rejected on its typ
// header, before any signature verification, because it is not a genuine ID token. This is the
// re-audiencing hop the RFC 8693 token-exchange path could otherwise produce.
func (suite *TokenValidatorTestSuite) TestValidateIDJAGSubjectToken_RejectsAccessTokenTyp() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": testClientID,
		"exp": float64(now + 3600),
	}
	token := suite.createTestAccessToken(claims)

	result, err := suite.validator.ValidateIDJAGSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "must be an ID token")
}

// A refresh token minted before rt+jwt carries typ=JWT (shared with ID tokens) but a top-level
// access_token_sub claim; it is rejected so a refresh token cannot be laundered into an ID-JAG.
func (suite *TokenValidatorTestSuite) TestValidateIDJAGSubjectToken_RejectsRefreshTokenShape() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              testClientID,
		"iss":              "https://example.com",
		"aud":              testClientID,
		"access_token_sub": "user123",
		"exp":              float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	result, err := suite.validator.ValidateIDJAGSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "refresh token")
}

// A token whose typ header marks it as an ID-JAG (oauth-id-jag+jwt) is rejected; only typ=JWT is
// accepted on the ID-JAG subject-token path.
func (suite *TokenValidatorTestSuite) TestValidateIDJAGSubjectToken_RejectsIDJAGTyp() {
	header := map[string]interface{}{"alg": "RS256", "typ": jwt.TokenTypeIDJAG}
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": testClientID,
		"exp": float64(time.Now().Unix() + 3600),
	}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	token := fmt.Sprintf("%s.%s.signature",
		base64.RawURLEncoding.EncodeToString(headerJSON),
		base64.RawURLEncoding.EncodeToString(claimsJSON))

	result, err := suite.validator.ValidateIDJAGSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "must be an ID token")
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_Basic() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read write",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		"aci":              "test-cache-id",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), []string{testAppID}, result.Audiences)
	assert.Equal(suite.T(), "authorization_code", result.GrantType)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	assert.Equal(suite.T(), "test-cache-id", result.AttributeCacheID)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_ExpiredWithinLeeway() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now - 10),
		"iat":              float64(now - 3600),
		"access_token_sub": "user123",
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.ErrorIs(suite.T(), err, ErrTokenExpired)
	assert.Nil(suite.T(), result)
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithActorSub() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read write",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		"act_sub":          "act-entity-id",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "act-entity-id", result.ActorSub)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithoutUserAttributes() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read write",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "", result.AttributeCacheID)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_EmptyScopes() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_InvalidSignature() {
	token := "invalid.token.signature"

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "SIGNATURE_VERIFICATION_FAILED",
			Error: tidcommon.I18nMessage{
				Key: "error.test.signature_verification_failed", DefaultValue: "Signature verification failed",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key:          "error.test.the_jwt_signature_verification_failed",
				DefaultValue: "The JWT signature verification failed",
			},
		})

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid refresh token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_InvalidJWTFormat() {
	token := invalidJWTFormat

	// VerifyJWT is called first and should fail for invalid format
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			Code: "INVALID_JWT_FORMAT",
			Error: tidcommon.I18nMessage{
				Key: "error.test.invalid_jwt_format", DefaultValue: "Invalid JWT format",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.the_jwt_format_is_invalid", DefaultValue: "The JWT format is invalid",
			},
		})

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid refresh token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_DecodeFailure() {
	// Invalid base64 in payload
	//nolint:gosec // Test token, not a real credential
	token := "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.invalid-base64.signature"

	// VerifyJWT is called first and should fail for invalid base64
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "INVALID_JWT_SIGNATURE",
			Error: tidcommon.I18nMessage{
				Key: "error.test.invalid_jwt_signature", DefaultValue: "Invalid JWT signature",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.the_jwt_signature_is_invalid", DefaultValue: "The JWT signature is invalid",
			},
		})

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid refresh token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_MissingIat() {
	// iat is optional per RFC 7519, so refresh token should work without it
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "test-client",
		"iss": "https://example.com",
		"aud": "test-client",
		"exp": float64(now + 3600),
		// Missing iat - should be allowed
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), int64(0), result.Iat) // iat should be 0 when missing
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_ExpiredToken() {
	// VerifyJWT validates exp claim, so it should return an error for expired tokens
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now - 3600), // Expired
		"nbf":              float64(now - 7200), // Required by VerifyJWT
		"iat":              float64(now - 7200),
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	// VerifyJWT should catch expired tokens
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").
		Return(&tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "TOKEN_EXPIRED",
			Error: tidcommon.I18nMessage{Key: "error.test.token_has_expired", DefaultValue: "Token has expired"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.the_token_has_expired", DefaultValue: "The token has expired",
			},
		})

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid refresh token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_NotYetValid() {
	// VerifyJWT validates nbf claim, so it should return an error for not yet valid tokens
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"nbf":              float64(now + 1800), // Not yet valid
		"iat":              float64(now),
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	// VerifyJWT should catch not yet valid tokens
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			Code: "TOKEN_NOT_VALID_YET",
			Error: tidcommon.I18nMessage{
				Key: "error.test.token_not_valid_yet", DefaultValue: "Token not valid yet",
			},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.token_not_valid_yet_nbf", DefaultValue: "Token not valid yet (nbf)",
			},
		})

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid refresh token")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_MissingSub() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		// Missing sub
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// Validation is client-agnostic so introspection can reuse it: a refresh token issued to another
// client validates here and reports its owner, leaving the binding to the redeeming caller.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_ReportsClientID() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "other-client",
		"iss":              "https://example.com",
		"aud":              "other-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "other-client", result.ClientID)
	assert.Equal(suite.T(), "user123", result.Sub)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_MissingAccessTokenSub() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		// Missing access_token_sub
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'access_token_sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_MissingAccessTokenAud() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"access_token_sub": "user123",
		"grant_type":       "authorization_code",
		// Missing access_token_aud
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'access_token_aud' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_MissingGrantType() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		// Missing grant_type
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'grant_type' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithClaimsLocales() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                         "test-client",
		"iss":                         "https://example.com",
		"aud":                         "test-client",
		"exp":                         float64(now + 3600),
		"iat":                         float64(now),
		"scope":                       "read write",
		"access_token_sub":            "user123",
		"access_token_aud":            testAppID,
		"grant_type":                  "authorization_code",
		"aci":                         "test-cache-id",
		"access_token_claims_locales": "en-US fr-CA ja",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), []string{testAppID}, result.Audiences)
	assert.Equal(suite.T(), "authorization_code", result.GrantType)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	assert.Equal(suite.T(), "test-cache-id", result.AttributeCacheID)
	assert.Equal(suite.T(), "en-US fr-CA ja", result.ClaimsLocales)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithDPoPJkt() {
	const testJkt = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		"dpop_jkt":         testJkt,
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), testJkt, result.DPoPJkt)
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithoutDPoPJkt() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.DPoPJkt)
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithAuthorizationDetails() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		constants.ClaimRefreshAuthorizationDetails: []interface{}{
			map[string]interface{}{"type": "payment_initiation", "id": "d1"},
		},
		constants.ClaimRefreshAuthorizationDetailVersions: map[string]interface{}{
			"payment_initiation": map[string]interface{}{"id": "type-2", "version": float64(2)},
		},
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.Require().Len(result.AuthorizationDetails, 1)
	assert.JSONEq(suite.T(), `{"type":"payment_initiation","id":"d1"}`, string(result.AuthorizationDetails[0].Value))
	detail := result.AuthorizationDetails[0]
	detail.Value = testPaymentDetails[0].Value
	assert.Equal(suite.T(), testPaymentDetails[0], detail)
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_AuthorizationDetailsWithoutVersions() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		constants.ClaimRefreshAuthorizationDetails: []interface{}{
			map[string]interface{}{"type": "payment_initiation", "amount": 9007199254740995},
		},
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	suite.Require().Len(result.AuthorizationDetails, 1)
	assert.Equal(suite.T(), "payment_initiation", result.AuthorizationDetails[0].Type)
	assert.Empty(suite.T(), result.AuthorizationDetails[0].TypeID, "no type version was recorded")
	assert.Contains(suite.T(), string(result.AuthorizationDetails[0].Value), "9007199254740995",
		"numbers are kept exactly")
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_MalformedAuthorizationDetails() {
	for name, extra := range map[string]map[string]interface{}{
		"details not a list":    {constants.ClaimRefreshAuthorizationDetails: "payment"},
		"detail not an object":  {constants.ClaimRefreshAuthorizationDetails: []interface{}{"payment"}},
		"versions not a object": {constants.ClaimRefreshAuthorizationDetailVersions: []interface{}{"payment"}},
	} {
		now := time.Now().Unix()
		claims := map[string]interface{}{
			"sub":              "test-client",
			"iss":              "https://example.com",
			"aud":              "test-client",
			"exp":              float64(now + 3600),
			"iat":              float64(now),
			"scope":            "read",
			"access_token_sub": "user123",
			"access_token_aud": testAppID,
			"grant_type":       "authorization_code",
		}
		for k, v := range extra {
			claims[k] = v
		}
		token := suite.createTestJWT(claims)
		suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

		_, err := suite.validator.ValidateRefreshToken(context.Background(), token)
		assert.Error(suite.T(), err, name)
	}
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_WithoutAuthorizationDetails() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "read",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), result.AuthorizationDetails)
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_ReadsAuthTime() {
	tests := []struct {
		name     string
		authTime interface{}
		want     int64
	}{
		{"auth time stamped", float64(1700000000), 1700000000},
		{"no auth time", nil, 0},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			now := time.Now().Unix()
			claims := map[string]interface{}{
				"sub":              "test-client",
				"iss":              "https://example.com",
				"aud":              "test-client",
				"exp":              float64(now + 3600),
				"iat":              float64(now),
				"scope":            "read",
				"access_token_sub": "user123",
				"access_token_aud": testAppID,
				"grant_type":       "authorization_code",
			}
			if tt.authTime != nil {
				claims[constants.ClaimAuthTime] = tt.authTime
			}
			token := suite.createTestJWT(claims)

			suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

			result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tt.want, result.AuthTime)
		})
	}
}

// ============================================================================
// ValidateAuthAssertion Tests - Single Use
// ============================================================================

// authAssertionClaims returns the claims of a valid auth assertion audienced to the test app.
func (suite *TokenValidatorTestSuite) authAssertionClaims() map[string]interface{} {
	now := time.Now().Unix()
	return map[string]interface{}{
		"sub":                    "user123",
		"iss":                    "https://example.com",
		"aud":                    testAppID,
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"jti":                    "assertion-jti-1",
		"assurance":              map[string]interface{}{"aal": "AAL1", "ial": "IAL1"},
		"authorized_permissions": "read:documents",
	}
}

// expectJTIRecord installs a fresh replay-store mock carrying one explicit expectation. SetupTest
// registers a permissive catch-all so the existing assertion tests need no replay setup, and testify
// matches the first registered expectation — so a replacement mock, not an extra expectation, is what
// lets these tests control the outcome.
func (suite *TokenValidatorTestSuite) expectJTIRecord(jtiValue string, inserted bool, recordErr error) {
	suite.mockJTIStore = jtimock.NewJTIStoreInterfaceMock(suite.T())
	suite.validator.jtiStore = suite.mockJTIStore
	suite.mockJTIStore.On("RecordJTI", mock.Anything, utils.NamespaceAuthAssertion, jtiValue,
		mock.AnythingOfType("time.Time")).Return(inserted, recordErr).Once()
}

// An assertion is redeemable once: its jti is recorded in the shared replay store, under the
// namespace both redemption paths use, so a second redemption anywhere is refused.
func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_RecordsJTIForReplayDetection() {
	token := suite.createTestJWT(suite.authAssertionClaims())
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	suite.expectJTIRecord("assertion-jti-1", true, nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJTIStore.AssertExpectations(suite.T())
}

// A replayed assertion is refused rather than exchanged a second time.
func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_ReplayedAssertionIsRejected() {
	token := suite.createTestJWT(suite.authAssertionClaims())
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	suite.expectJTIRecord("assertion-jti-1", false, nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.ErrorIs(suite.T(), err, ErrAssertionReplayed)
	assert.Nil(suite.T(), result)
}

// A replay store failure fails closed: an assertion that cannot be recorded is not redeemable, so an
// outage cannot be turned into unlimited replay.
func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_ReplayStoreFailureIsRejected() {
	token := suite.createTestJWT(suite.authAssertionClaims())
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	suite.expectJTIRecord("assertion-jti-1", false, errors.New("store unavailable"))

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
}

// The actor slot identifies the party doing the acting; it is not a slot for redeeming a credential.
// An auth assertion is a credential awaiting redemption, so it has no business there and is rejected
// outright rather than merely left unspent — which would have left it replayable in that slot.
func (suite *TokenValidatorTestSuite) TestValidateActorToken_RejectsAuthAssertion() {
	token := suite.createTestJWT(suite.authAssertionClaims())
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)
	suite.mockJTIStore = jtimock.NewJTIStoreInterfaceMock(suite.T())
	suite.validator.jtiStore = suite.mockJTIStore

	result, err := suite.validator.ValidateActorToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	// Rejected, not redeemed: the assertion must not be spent by being presented in the wrong slot.
	suite.mockJTIStore.AssertNotCalled(suite.T(), "RecordJTI")
}

// A token that is not an auth assertion remains a valid actor token.
func (suite *TokenValidatorTestSuite) TestValidateActorToken_AcceptsNonAssertion() {
	claims := suite.authAssertionClaims()
	delete(claims, "assurance")
	delete(claims, "authorized_permissions")
	token := suite.createTestJWT(claims)
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateActorToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
}

// The actor slot is validated exactly as the subject slot is, so a rejection there is not weakened by
// skipping consumption.
func (suite *TokenValidatorTestSuite) TestValidateActorToken_RejectsInvalidSignature() {
	token := suite.createTestJWT(suite.authAssertionClaims())
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(&tidcommon.ServiceError{
		Type:  tidcommon.ServerErrorType,
		Code:  "INVALID_SIGNATURE",
		Error: tidcommon.I18nMessage{DefaultValue: "Invalid signature"},
	})

	result, err := suite.validator.ValidateActorToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
}

// A subject token that is not an auth assertion (no assurance claim) is not single-use: an ID token
// remains exchangeable for its lifetime, so the replay store is never consulted for one.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_NonAssertionDoesNotConsumeJTI() {
	claims := suite.authAssertionClaims()
	delete(claims, "assurance")
	delete(claims, "authorized_permissions")
	token := suite.createTestJWT(claims)
	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockJTIStore.AssertNotCalled(suite.T(), "RecordJTI")
}

// A self-issued auth assertion yields AuthTime from its auth_time, else its iat; another self-issued token
// keeps its auth_time.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_AuthTime() {
	tests := []struct {
		name      string
		assertion bool
		claims    map[string]interface{}
		want      int64
	}{
		{"assertion with auth_time", true,
			map[string]interface{}{constants.ClaimAuthTime: float64(1700000000), "iat": float64(1700000500)},
			1700000000},
		{"assertion with iat only", true, map[string]interface{}{"iat": float64(1700000500)}, 1700000500},
		{"token with auth_time", false, map[string]interface{}{constants.ClaimAuthTime: float64(1700000000)},
			1700000000},
		{"token without auth_time", false, map[string]interface{}{}, 0},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			claims := suite.authAssertionClaims()
			if !tt.assertion {
				delete(claims, "assurance")
				delete(claims, "authorized_permissions")
			}
			for name, value := range tt.claims {
				claims[name] = value
			}
			token := suite.createTestJWT(claims)
			suite.oauthApp.ID = testAppID

			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

			result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), tt.want, result.AuthTime)
		})
	}
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_SessionID() {
	tests := []struct {
		name      string
		assertion bool
		sid       string
		want      string
	}{
		{"assertion", true, "sess-1", "sess-1"},
		{"ID token", false, "sess-1", "sess-1"},
		{"ID token without sid", false, "", ""},
	}
	for _, tt := range tests {
		suite.Run(tt.name, func() {
			suite.SetupTest()
			claims := suite.authAssertionClaims()
			if !tt.assertion {
				delete(claims, "assurance")
				delete(claims, "authorized_permissions")
			}
			if tt.sid != "" {
				claims[constants.ClaimSessionID] = tt.sid
			}
			token := suite.createTestJWT(claims)
			suite.oauthApp.ID = testAppID

			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

			result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			suite.Require().NoError(err)
			suite.Equal(tt.want, result.SessionID)
		})
	}
}

// ============================================================================
// ValidateAuthAssertion Tests - Success Cases
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Success_WithAppID() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    "user123",
		"iss":                    "https://example.com",
		"aud":                    testAppID, // Matches client app_id
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"assurance":              map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
		"authorized_permissions": "read:documents write:documents",
		"userType":               "person",
		// Every assertion this server mints carries a jti; it is what makes the assertion single-use.
		"jti": "auth-assertion-with-app-id",
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID
	suite.oauthApp.ClientID = testClientID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	assert.Equal(suite.T(), []string{testAppID}, result.Aud)
	assert.Equal(suite.T(), []string{"read:documents", "write:documents"}, result.Scopes)
	assert.Equal(suite.T(), "person", result.UserAttributes["userType"])
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Success_WithEmptyScopes() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience, // Use default audience
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		// No authorized_permissions or scope
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), []string{}, result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Success_WithScopeClaim() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    "user123",
		"iss":                    "https://example.com",
		"aud":                    defaultAudience, // Use default audience
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"scope":                  "openid profile", // Standard scope claim takes priority
		"authorized_permissions": "read:documents write:documents",
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"openid", "profile"}, result.Scopes) // scope claim takes priority
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Success_WithUserAttributes() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    "user123",
		"iss":                    "https://example.com",
		"aud":                    defaultAudience, // Use default audience
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"authorized_permissions": "read write",
		"userType":               "person",
		"email":                  "user@example.com",
		"customAttr":             "customValue",
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "person", result.UserAttributes["userType"])
	assert.Equal(suite.T(), "user@example.com", result.UserAttributes["email"])
	assert.Equal(suite.T(), "customValue", result.UserAttributes["customAttr"])
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// ValidateAuthAssertion Tests - Error Cases
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_MissingAudience() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		// Missing aud claim
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing 'aud' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_AudienceMismatch() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       "different-app-id", // Doesn't match default audience or client app_id
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID
	suite.oauthApp.ClientID = testClientID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), "auth assertion audience mismatch", err.Error())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Success_WithDefaultAudience() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience, // Matches configured default audience
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID // Different from audience
	suite.oauthApp.ClientID = testClientID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	assert.Equal(suite.T(), []string{defaultAudience}, result.Aud)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_InvalidJWTFormat() {
	token := invalidJWTFormat

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to decode token")
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_MissingIssuer() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		// Missing iss claim
		"aud": "app123",
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing 'iss' claim")
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_ExpiredToken() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": "app123",
		"exp": float64(now - 3600), // Expired
		"nbf": float64(now - 7200),
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token has expired")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_InvalidIssuer() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://invalid-issuer.com", // Not in valid issuers
		"aud": "app123",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to exchange token for issuer")
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_InvalidSignature() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": "app123",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(&tidcommon.ServiceError{
		Type:  tidcommon.ServerErrorType,
		Code:  "INVALID_SIGNATURE",
		Error: tidcommon.I18nMessage{Key: "error.test.invalid_signature", DefaultValue: "Invalid signature"},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.test.the_jwt_signature_is_invalid", DefaultValue: "The JWT signature is invalid",
		},
	})

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid subject token signature")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_InvalidSubType() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": 12345, // Invalid type - should be string
		"iss": "https://example.com",
		"aud": "app123",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_TokenNotYetValid() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": "app123",
		"exp": float64(now + 3600),
		"nbf": float64(now + 60), // Not yet valid - nbf is in the future
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token not yet valid")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_MissingExp() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": "app123",
		// Missing exp claim
		"nbf": float64(now - 60),
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing or invalid 'exp' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Error_InvalidAudType() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       12345, // Invalid type - should be string
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL1", "ial": "IAL1"}, // Make it an auth assertion
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "claim aud has unsupported type")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAuthAssertion_Success_WithEmptyAuthorizedPermissions() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    "user123",
		"iss":                    "https://example.com",
		"aud":                    defaultAudience, // Use default audience
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"authorized_permissions": "", // Empty string
	}
	token := suite.createTestJWT(claims)

	suite.oauthApp.ID = testAppID

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{}, result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// Leeway Tests - Time-based claim validation with clock skew tolerance
// ============================================================================

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_SelfIssued_ExpiredWithinLeeway_ShouldFail() {
	now := time.Now().Unix()
	// A self-issued token expires at its exp, even within the 30 second leeway.
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": suite.getDefaultAudience(),
		"exp": float64(now - 10),
		"nbf": float64(now - 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.ErrorIs(suite.T(), err, ErrTokenExpired)
	assert.Nil(suite.T(), result)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Leeway_ExpiredBeyondLeeway_ShouldFail() {
	now := time.Now().Unix()
	// Token expired 60 seconds ago, leeway is 30 seconds - should fail
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now - 60), // Expired 60 seconds ago
		"nbf": float64(now - 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token has expired")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Leeway_NbfInFutureWithinLeeway_ShouldPass() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	// Token nbf is 10 seconds in future, but leeway is 30 seconds - should pass
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience,
		"exp": float64(now + 3600),
		"nbf": float64(now + 10), // Not valid for another 10 seconds
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Leeway_NbfInFutureBeyondLeeway_ShouldFail() {
	now := time.Now().Unix()
	// Token nbf is 60 seconds in future, leeway is 30 seconds - should fail
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"exp": float64(now + 3600),
		"nbf": float64(now + 60), // Not valid for another 60 seconds
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token not yet valid")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Leeway_ExpirationBoundary_ShouldFail() {
	testCases := []struct {
		name      string
		leeway    int64
		expOffset int64 // offset from now in seconds (negative = expired)
		desc      string
	}{
		{
			name:      "ZeroLeeway_ExpiredOneSecondAgo",
			leeway:    0,
			expOffset: -1,
			desc:      "Token expired 1 second ago with zero leeway should fail",
		},
		{
			name:      "ExactlyAtBoundary",
			leeway:    30,
			expOffset: -30,
			desc:      "Token exp exactly at leeway boundary (now >= exp + leeway) should fail",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.validator.cfg.JWT.Leeway = tc.leeway

			now := time.Now().Unix()
			claims := map[string]interface{}{
				"sub": "user123",
				"iss": "https://example.com",
				"exp": float64(now + tc.expOffset),
				"nbf": float64(now - 3600),
			}
			token := suite.createTestJWT(claims)

			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil).Once()

			result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			assert.Error(suite.T(), err, tc.desc)
			assert.Nil(suite.T(), result)
			assert.Contains(suite.T(), err.Error(), "token has expired")
		})
	}
}

// createTestAccessToken creates a test JWT token with the "at+jwt" typ header.
func (suite *TokenValidatorTestSuite) createTestAccessToken(
	claims map[string]interface{},
) string {
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "at+jwt",
	}

	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	return fmt.Sprintf("%s.%s.signature", headerB64, claimsB64)
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Success() {
	claims := map[string]interface{}{
		"sub":        "user123",
		"iss":        "https://example.com",
		"aud":        "test-app",
		"scope":      "openid profile",
		"client_id":  "test-client",
		"grant_type": "authorization_code",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	assert.Equal(suite.T(), []string{"test-app"}, result.Aud)
	assert.Equal(suite.T(), "test-client", result.ClientID)
	assert.Equal(suite.T(), "authorization_code", result.GrantType)
	assert.Equal(suite.T(), []string{"openid", "profile"}, result.Scopes)
	assert.NotNil(suite.T(), result.Claims)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Success_MinClaims() {
	// Token with only the mandatory claims and no optional ones.
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "test-client",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user123", result.Sub)
	assert.Equal(suite.T(), "https://example.com", result.Iss)
	assert.Equal(suite.T(), []string{"test-app"}, result.Aud)
	assert.Equal(suite.T(), "test-client", result.ClientID)
	assert.Empty(suite.T(), result.GrantType)
	assert.Empty(suite.T(), result.Scopes)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// revocationEnforcementCase describes a deny-list enforcement outcome for table-driven tests.
type revocationEnforcementCase struct {
	name        string
	jti         string
	returnedErr error
}

// revocationEnforcementCases returns the revoked and enforcement-unavailable cases, using jtiPrefix
// to keep jti values distinct per token type.
func revocationEnforcementCases(jtiPrefix string) []revocationEnforcementCase {
	return []revocationEnforcementCase{
		{"revoked", jtiPrefix + "-jti-revoked", revocation.ErrTokenRevoked},
		{"enforcement unavailable", jtiPrefix + "-jti-unknown", revocation.ErrEnforcementUnavailable},
	}
}

// validatorWithEnforcement builds a tokenValidator whose enforcement service returns returnedErr for
// the given jti, reusing the suite's JWT service.
func (suite *TokenValidatorTestSuite) validatorWithEnforcement(
	jti string, returnedErr error,
) *tokenValidator {
	enforcement := revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	enforcement.On("EnsureNotRevoked", mock.Anything,
		mock.MatchedBy(func(identity revocation.RevocationIdentity) bool {
			return identity.JTI == jti
		})).Return(returnedErr)
	return &tokenValidator{
		cfg:                suite.validator.cfg,
		jwtService:         suite.mockJWTService,
		enforcementService: enforcement,
	}
}

// A revoked access token surfaces revocation.ErrTokenRevoked from the validator, since enforcement
// runs as the final step of validation.
func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Revoked() {
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "test-client",
		"jti":       "at-jti-revoked",
		"tfid":      "tfid-at-revoked",
	}
	token := suite.createTestAccessToken(claims)
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	// The token's tfid claim must reach the enforcement service verbatim so family-scoped revocation works.
	enforcement := revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	enforcement.On("EnsureNotRevoked", mock.Anything, mock.MatchedBy(func(identity revocation.RevocationIdentity) bool {
		return identity.JTI == "at-jti-revoked" && len(identity.Criteria) > 0 &&
			identity.Criteria[0].Type == revocation.CriterionTypeTokenFamily &&
			identity.Criteria[0].Value == "tfid-at-revoked"
	})).
		Return(revocation.ErrTokenRevoked)
	validator := &tokenValidator{
		cfg:                suite.validator.cfg,
		jwtService:         suite.mockJWTService,
		enforcementService: enforcement,
	}

	result, err := validator.ValidateAccessToken(context.Background(), token)

	assert.Nil(suite.T(), result)
	assert.ErrorIs(suite.T(), err, revocation.ErrTokenRevoked)
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_RefreshTokenUsesAccessTokenSubject() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":              "oauth-client",
		"access_token_sub": "user-123",
		"iat":              float64(1_700_000_000),
	}, "refresh-jti", "refresh-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type: revocation.CriterionTypeSubject, Value: "user-123",
	})
	assert.NotContains(suite.T(), identity.Criteria, revocation.Criterion{
		Type: revocation.CriterionTypeSubject, Value: "oauth-client",
	})
}

// An access token carries the owning client in client_id, so app.key is taken from there and sub is left
// to the subject dimension.
func (suite *TokenValidatorTestSuite) TestRevocationIdentity_AccessTokenAppKeyFromClientID() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"client_id": "oauth-client",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type: revocation.CriterionTypeApplicationKey, Value: "oauth-client",
	})
	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type: revocation.CriterionTypeSubject, Value: "user-123",
	})
}

// A refresh token carries no client_id and is minted with the owning client as sub, so app.key falls back
// to sub there. Without this, refresh tokens would escape application revocation entirely.
func (suite *TokenValidatorTestSuite) TestRevocationIdentity_RefreshTokenAppKeyFallsBackToSub() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":              "oauth-client",
		"access_token_sub": "user-123",
		"iat":              float64(1_700_000_000),
	}, "refresh-jti", "refresh-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type: revocation.CriterionTypeApplicationKey, Value: "oauth-client",
	})
}

// The sub fallback must not apply to an access token, where sub holds the end user rather than the client.
// Treating it as a client id would put a user identifier into the app.key dimension.
func (suite *TokenValidatorTestSuite) TestRevocationIdentity_AccessTokenWithoutClientIDHasNoAppKey() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub": "user-123",
		"iat": float64(1_700_000_000),
	}, "at-jti", "")
	suite.Require().NoError(err)

	for _, criterion := range identity.Criteria {
		assert.NotEqual(suite.T(), revocation.CriterionTypeApplicationKey, criterion.Type,
			"an access token with no client_id must contribute no app.key criterion")
	}
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_AccessTokenIsCheckedWithinItsUnit() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"client_id": "oauth-client",
		"ouId":      "ou-a",
		"aud":       "https://api.example.com",
		"scope":     "orders:read",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	for _, criterion := range revocation.OUCriteria("user-123", "oauth-client", "ou-a",
		[]string{"https://api.example.com"}, []string{"orders:read"}) {
		assert.Contains(suite.T(), identity.Criteria, criterion)
	}
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_RefreshTokenIsCheckedWithinItsAccessTokensUnit() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":                "oauth-client",
		"access_token_sub":   "user-123",
		"access_token_ou_id": "ou-a",
		"iat":                float64(1_700_000_000),
	}, "refresh-jti", "refresh-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type: revocation.CriterionTypeSubjectOU, Value: sharedrevocation.SubjectOUCriterionValue("user-123", "ou-a"),
	})
	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeApplicationKeyOU,
		Value: sharedrevocation.ApplicationKeyOUCriterionValue("oauth-client", "ou-a"),
	})
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_TokenStatingNoUnitHasNoUnitCriteria() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"client_id": "oauth-client",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	for _, criterion := range identity.Criteria {
		assert.NotContains(suite.T(), []revocation.CriterionType{revocation.CriterionTypeSubjectOU,
			revocation.CriterionTypeApplicationKeyOU}, criterion.Type)
	}
}

// When the deny list cannot be consulted, the validator surfaces revocation.ErrEnforcementUnavailable
// (fail-closed) rather than returning claims.
func (suite *TokenValidatorTestSuite) TestValidateAccessToken_EnforcementUnavailable() {
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "test-client",
		"jti":       "at-jti-unknown",
	}
	token := suite.createTestAccessToken(claims)
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	enforcement := revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	enforcement.On("EnsureNotRevoked", mock.Anything,
		mock.MatchedBy(func(identity revocation.RevocationIdentity) bool {
			return identity.JTI == "at-jti-unknown"
		})).
		Return(revocation.ErrEnforcementUnavailable)
	validator := &tokenValidator{
		cfg:                suite.validator.cfg,
		jwtService:         suite.mockJWTService,
		enforcementService: enforcement,
	}

	result, err := validator.ValidateAccessToken(context.Background(), token)

	assert.Nil(suite.T(), result)
	assert.ErrorIs(suite.T(), err, revocation.ErrEnforcementUnavailable)
}

// When token revocation is disabled, enforcementService is nil. Validation must still succeed
// rather than dereferencing the nil service.
func (suite *TokenValidatorTestSuite) TestValidateAccessToken_NilEnforcementService_Succeeds() {
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "test-client",
		"jti":       "at-jti-no-enforcement",
	}
	token := suite.createTestAccessToken(claims)
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	validator := &tokenValidator{
		cfg:        suite.validator.cfg,
		jwtService: suite.mockJWTService,
	}

	result, err := validator.ValidateAccessToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
}

// Refresh token validation enforces the deny list as its final step: a revoked token surfaces
// revocation.ErrTokenRevoked and an unavailable deny list fails closed with
// revocation.ErrEnforcementUnavailable rather than returning claims.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_RevocationEnforced() {
	for _, tc := range revocationEnforcementCases("rt") {
		suite.Run(tc.name, func() {
			now := time.Now().Unix()
			claims := map[string]interface{}{
				"sub":              "test-client",
				"iss":              "https://example.com",
				"aud":              "test-client",
				"exp":              float64(now + 3600),
				"iat":              float64(now),
				"scope":            "read write",
				"access_token_sub": "user123",
				"access_token_aud": testAppID,
				"grant_type":       "authorization_code",
				"jti":              tc.jti,
			}
			token := suite.createTestJWT(claims)
			suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

			validator := suite.validatorWithEnforcement(tc.jti, tc.returnedErr)
			result, err := validator.ValidateRefreshToken(context.Background(), token)

			assert.Nil(suite.T(), result)
			assert.ErrorIs(suite.T(), err, tc.returnedErr)
		})
	}
}

// Self-issued subject token validation enforces the deny list after the signature and claim checks,
// surfacing revocation.ErrTokenRevoked for a revoked token and failing closed with
// revocation.ErrEnforcementUnavailable when the deny list is unavailable.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_SelfIssued_RevocationEnforced() {
	for _, tc := range revocationEnforcementCases("st") {
		suite.Run(tc.name, func() {
			defaultAudience := suite.getDefaultAudience()
			now := time.Now().Unix()
			claims := map[string]interface{}{
				"sub":   "user123",
				"iss":   "https://example.com",
				"aud":   defaultAudience,
				"exp":   float64(now + 3600),
				"nbf":   float64(now - 60),
				"scope": "read write",
				"jti":   tc.jti,
			}
			token := suite.createTestJWT(claims)
			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

			validator := suite.validatorWithEnforcement(tc.jti, tc.returnedErr)
			result, err := validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			assert.Nil(suite.T(), result)
			assert.ErrorIs(suite.T(), err, tc.returnedErr)
		})
	}
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_VerifyFails() {
	token := "invalid.token.signature"

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").
		Return(&tidcommon.ServiceError{
			Type: tidcommon.ServerErrorType,
			Code: "JWT-1004",
			Error: tidcommon.I18nMessage{
				Key: "error.test.invalid_token_signature", DefaultValue: "Invalid token signature",
			},
		})

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(),
		"access token verification failed")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_ExpBoundary() {
	now := time.Now()
	cases := []struct {
		name  string
		exp   time.Time
		valid bool
	}{
		{name: "past exp within leeway", exp: now.Add(-15 * time.Second)},
		{name: "at exp", exp: now},
		{name: "before exp", exp: now.Add(time.Minute), valid: true},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			token := suite.createTestAccessToken(map[string]interface{}{
				"sub":       "user123",
				"iss":       "https://example.com",
				"aud":       "test-app",
				"client_id": "test-client",
				"exp":       float64(tc.exp.Unix()),
			})
			suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

			result, err := suite.validator.ValidateAccessToken(context.Background(), token)

			if tc.valid {
				suite.NoError(err)
				suite.Equal("user123", result.Sub)
				return
			}
			suite.ErrorIs(err, ErrTokenExpired)
			suite.Nil(result)
		})
	}
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_WrongTyp() {
	// Token with typ "JWT" instead of "at+jwt" should be rejected.
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
	}
	token := suite.createTestJWT(claims) // Uses typ: "JWT"

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid token type")
	assert.Contains(suite.T(), err.Error(), "at+jwt")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_MissingTyp() {
	// Token without a typ header should be rejected.
	header := map[string]interface{}{
		"alg": "RS256",
	}
	claims := map[string]interface{}{
		"sub": "user123",
	}

	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)
	token := fmt.Sprintf("%s.%s.signature", headerB64, claimsB64)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid token type")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_MissingSub() {
	claims := map[string]interface{}{
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "test-client",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing required 'sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_MissingAud() {
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"client_id": "test-client",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing required 'aud' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_MissingIss() {
	claims := map[string]interface{}{
		"sub":       "user123",
		"aud":       "test-app",
		"client_id": "test-client",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing required 'iss' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_MissingClientID() {
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": "test-app",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing required 'client_id' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_EmptySub() {
	claims := map[string]interface{}{
		"sub":       "",
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "test-client",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing required 'sub' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateAccessToken_Error_EmptyClientID() {
	claims := map[string]interface{}{
		"sub":       "user123",
		"iss":       "https://example.com",
		"aud":       "test-app",
		"client_id": "",
	}
	token := suite.createTestAccessToken(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateAccessToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "missing required 'client_id' claim")
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ============================================================================
// External IDP Token Exchange Tests — audience validates against server issuer
// ============================================================================

const (
	testExternalIssuer       = "https://external-idp.example.com"
	testExternalJWKS         = "https://external-idp.example.com/.well-known/jwks.json"
	testTrustedTokenAudience = "google-client-id.apps.googleusercontent.com"
)

type ExternalIDPValidatorTestSuite struct {
	suite.Suite
	mockJWTService         *jwtmock.JWTServiceInterfaceMock
	mockIDPService         *idpmock.IDPServiceInterfaceMock
	mockEnforcementService *revocationmock.EnforcementServiceInterfaceMock
	validator              *tokenValidator
	oauthApp               *providers.OAuthClient
}

func TestExternalIDPValidatorTestSuite(t *testing.T) {
	suite.Run(t, new(ExternalIDPValidatorTestSuite))
}

func (suite *ExternalIDPValidatorTestSuite) SetupTest() {
	config.ResetServerRuntime()
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://example.com",
			ValidityPeriod: 3600,
			Audience:       "application",
			Leeway:         30,
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockIDPService = idpmock.NewIDPServiceInterfaceMock(suite.T())
	suite.mockIDPService.On("ResolveDirectAuthorizationTargets", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil, (*tidcommon.ServiceError)(nil)).Maybe()
	suite.mockEnforcementService = revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	suite.mockEnforcementService.On("EnsureNotRevoked", mock.Anything, mock.Anything).Return(nil).Maybe()
	suite.validator = &tokenValidator{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{
				Issuer:         "https://example.com",
				ValidityPeriod: 3600,
				Audience:       "application",
				Leeway:         30,
			},
		},
		jwtService:         suite.mockJWTService,
		idpService:         suite.mockIDPService,
		enforcementService: suite.mockEnforcementService,
	}
	suite.oauthApp = &providers.OAuthClient{
		ClientID: "test-client",
	}
}

// buildExternalIDPDTOs builds a minimal []providers.IDPDTO for the standard test external IDP.
func buildExternalIDPDTOs() []providers.IDPDTO {
	propTokenExchange, _ := cmodels.NewProperty(idp.PropTokenExchangeEnabled, "true", false)
	propJWKS, _ := cmodels.NewProperty(idp.PropJwksEndpoint, testExternalJWKS, false)
	propIssuer, _ := cmodels.NewProperty(idp.PropIssuer, testExternalIssuer, false)
	return []providers.IDPDTO{
		{Properties: []cmodels.Property{*propTokenExchange, *propJWKS, *propIssuer}},
	}
}

func buildExternalIDPDTOsWithAudience() []providers.IDPDTO {
	idpDTOs := buildExternalIDPDTOs()
	propAudience, _ := cmodels.NewProperty(idp.PropTrustedTokenAudience, testTrustedTokenAudience, false)
	idpDTOs[0].Properties = append(idpDTOs[0].Properties, *propAudience)
	return idpDTOs
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalToken_ExpiredWithinLeeway_ShouldPass() {
	now := time.Now().Unix()
	// An external issuer's clock can differ from ours, so its exp gets the 30 second leeway.
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now - 15),
		"nbf": float64(now - 3600),
	}
	token := suite.createExternalJWT(claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildExternalIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
}

func (suite *ExternalIDPValidatorTestSuite) validateConfiguredAudienceSubjectToken(
	aud interface{},
) *SubjectTokenClaims {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": aud,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOsWithAudience()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
	return result
}

func (suite *ExternalIDPValidatorTestSuite) validateRejectedExternalAudience(
	aud interface{},
	idpDTOs []providers.IDPDTO,
) {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": aud,
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createExternalJWT(claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(),
		"external token audience does not contain expected server issuer")
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// createExternalJWT creates a signed-looking JWT for an external IDP test.
func (suite *ExternalIDPValidatorTestSuite) createExternalJWT(claims map[string]interface{}) string {
	return suite.createExternalJWTWithTyp(jwt.TokenTypeJWT, claims)
}

func (suite *ExternalIDPValidatorTestSuite) createExternalJWTWithTyp(
	typ string, claims map[string]interface{},
) string {
	header := map[string]interface{}{"alg": "RS256", "typ": typ}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)
	return fmt.Sprintf("%s.%s.signature", headerB64, claimsB64)
}

// The refresh token rejection is scoped to our own issuer. An external IDP's typ header is not ours
// to interpret: rt+jwt from a trusted external issuer describes that issuer's token, not one of our
// refresh tokens, so it is validated on its own terms rather than refused.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_RTJWTTypNotRefused() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createExternalJWTWithTyp(jwt.TokenTypeRefreshToken, claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
}

// The same, for the legacy shape: a generic typ plus an access_token_sub claim marks one of our
// pre-rt+jwt refresh tokens, but on an external issuer's token that claim name carries no such
// meaning and must not trigger the rejection.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_AccessTokenSubNotRefused() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "ext-user-123",
		"iss":              testExternalIssuer,
		"aud":              "https://example.com",
		"exp":              float64(now + 3600),
		"nbf":              float64(now - 60),
		"access_token_sub": "someone-else",
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
}

// An external issuer's auth_time describes a sign-in there, so the exchange does not carry it.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_AuthTimeNotCarried() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "ext-user-123",
		"iss":       testExternalIssuer,
		"aud":       "https://example.com",
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"auth_time": float64(now - 10),
	}
	token := suite.createExternalJWT(claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildExternalIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.Zero(suite.T(), result.AuthTime)
}

// Another issuer's access token keeps no expiry: its exp caps nothing exchanged from it.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_AccessTokenExpiryNotCarried() {
	now := time.Now().Unix()
	token := suite.createExternalJWTWithTyp(jwt.TokenTypeAccessToken, map[string]interface{}{
		"sub": "ext-user-123", "iss": testExternalIssuer, "aud": "https://example.com",
		"exp": float64(now + 3600), "nbf": float64(now - 60),
	})

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildExternalIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	suite.Require().NoError(err)
	suite.True(result.AccessTokenExpiry.IsZero())
}

// Another issuer's sid names a session there, so no session of ours caps a token exchanged from it.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_SessionIDNotCarried() {
	now := time.Now().Unix()
	token := suite.createExternalJWT(map[string]interface{}{
		"sub": "ext-user-123", "iss": testExternalIssuer, "aud": "https://example.com",
		"exp": float64(now + 3600), "nbf": float64(now - 60), "sid": "ext-sess-1",
	})

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildExternalIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	suite.Require().NoError(err)
	suite.Empty(result.SessionID)
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Success_AudIsServerIssuer() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
	assert.Equal(suite.T(), testExternalIssuer, result.Iss)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Success_AudArrayHasServerIssuer() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": []interface{}{"https://example.com", "other-audience"},
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// ID-JAGs may only be issued for self-issued subject tokens. A token that passes the generic
// ValidateSubjectToken checks (valid external-issuer signature and audience) is still rejected by
// ValidateIDJAGSubjectToken because its issuer is not this server's own configured issuer.
func (suite *ExternalIDPValidatorTestSuite) TestValidateIDJAGSubjectToken_ExternalIDP_Error_NotSelfIssuer() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateIDJAGSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "subject_token must be issued by this server")
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Success_ConfiguredAudience() {
	result := suite.validateConfiguredAudienceSubjectToken(testTrustedTokenAudience)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Success_ServerIssuerAud() {
	result := suite.validateConfiguredAudienceSubjectToken("https://example.com")
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Success_ConfiguredAudienceList() {
	result := suite.validateConfiguredAudienceSubjectToken([]interface{}{testTrustedTokenAudience, "other-audience"})
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_AudNotServerIssuer() {
	suite.validateRejectedExternalAudience("some-client-id", buildExternalIDPDTOs())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_AudNotConfiguredAudience() {
	suite.validateRejectedExternalAudience("unexpected-client-id", buildExternalIDPDTOsWithAudience())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_MissingAudClaim() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"exp": float64(now + 3600),
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to extract audience from external token")
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_InvalidSignature() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).
		Return(&tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "SIGNATURE_VERIFICATION_FAILED",
			Error: tidcommon.I18nMessage{Key: "error.test.sig_failed", DefaultValue: "Signature verification failed"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.sig_failed_desc", DefaultValue: "JWT signature verification failed",
			},
		})

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid subject token signature")
	// Direct mapping must not resolve (real DB lookups) before the signature verification fails.
	suite.mockIDPService.AssertNotCalled(suite.T(), "ResolveDirectAuthorizationTargets",
		mock.Anything, mock.Anything, mock.Anything)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_TokenExchangeNotEnabled() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createExternalJWT(claims)

	propTokenExchange, _ := cmodels.NewProperty(idp.PropTokenExchangeEnabled, "false", false)
	propJWKS, _ := cmodels.NewProperty(idp.PropJwksEndpoint, testExternalJWKS, false)
	propIssuer, _ := cmodels.NewProperty(idp.PropIssuer, testExternalIssuer, false)
	idpDTOs := []providers.IDPDTO{
		{Properties: []cmodels.Property{*propTokenExchange, *propJWKS, *propIssuer}},
	}

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "token exchange not enabled")
	suite.mockIDPService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_NoJWKSEndpoint() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": testExternalIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createExternalJWT(claims)

	propTokenExchange, _ := cmodels.NewProperty(idp.PropTokenExchangeEnabled, "true", false)
	propIssuer, _ := cmodels.NewProperty(idp.PropIssuer, testExternalIssuer, false)
	idpDTOs := []providers.IDPDTO{
		{Properties: []cmodels.Property{*propTokenExchange, *propIssuer}},
	}

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "no JWKS endpoint configured")
	suite.mockIDPService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Error_IDPNotFound() {
	unknownIssuer := "https://unknown-idp.example.com"

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "ext-user-123",
		"iss": unknownIssuer,
		"aud": "https://example.com",
		"exp": float64(now + 3600),
	}
	token := suite.createExternalJWT(claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, unknownIssuer).
		Return(nil, &tidcommon.ServiceError{
			Type:  tidcommon.ClientErrorType,
			Code:  "IDP_NOT_FOUND",
			Error: tidcommon.I18nMessage{Key: "error.test.idp_not_found", DefaultValue: "IDP not found"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.idp_not_found_desc", DefaultValue: "No IDP found for the given issuer",
			},
		})

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to exchange token for issuer")
	suite.mockIDPService.AssertExpectations(suite.T())
}

// buildExternalIDPDTOsWithMappings builds an external IDP with an attribute mapping.
func buildExternalIDPDTOsWithMappings(mappings []providers.AttributeMapping) []providers.IDPDTO {
	dtos := buildExternalIDPDTOs()
	dtos[0].AttributeConfiguration = &providers.AttributeConfiguration{
		UserTypeResolution:        &providers.UserTypeResolution{Default: "person"},
		UserTypeAttributeMappings: []providers.UserTypeAttributeMapping{{UserType: "person", Attributes: mappings}},
	}
	return dtos
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Mappings_Renamed() {
	now := time.Now().Unix()
	externalAttribute := "https://claims.example.com/email"
	claims := map[string]interface{}{
		"sub":             "ext-user-123",
		"iss":             testExternalIssuer,
		"aud":             "https://example.com",
		"exp":             float64(now + 3600),
		externalAttribute: "user@example.com",
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOsWithMappings(
		[]providers.AttributeMapping{{ExternalAttribute: externalAttribute, LocalAttribute: "email"}})

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user@example.com", result.UserAttributes["email"])
	// Mappings copy rather than rename, so the source claim survives alongside the local attribute.
	assert.Equal(suite.T(), "user@example.com", result.UserAttributes[externalAttribute])
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_Mappings_ResolvedByClaim() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "ext-user-123",
		"iss":       testExternalIssuer,
		"aud":       "https://example.com",
		"exp":       float64(now + 3600),
		"user_type": "staff",
		"emp_id":    "E-42",
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()
	idpDTOs[0].AttributeConfiguration = &providers.AttributeConfiguration{
		UserTypeResolution: &providers.UserTypeResolution{
			Default:           "person",
			ExternalAttribute: "user_type",
			ValueMapping:      map[string]string{"staff": "employee"},
		},
		UserTypeAttributeMappings: []providers.UserTypeAttributeMapping{
			{UserType: "person", Attributes: []providers.AttributeMapping{}},
			{UserType: "employee", Attributes: []providers.AttributeMapping{
				{ExternalAttribute: "emp_id", LocalAttribute: "employeeNumber"}}},
		},
	}

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	// The claim-resolved "employee" user type's mapping is applied, not the default's.
	assert.Equal(suite.T(), "E-42", result.UserAttributes["employeeNumber"])
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_NoMappings_Verbatim() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":   "ext-user-123",
		"iss":   testExternalIssuer,
		"aud":   "https://example.com",
		"exp":   float64(now + 3600),
		"email": "user@example.com",
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "user@example.com", result.UserAttributes["email"])
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_PopulatesCnfJkt() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience,
		"exp": float64(now + 3600),
		"cnf": map[string]interface{}{"jkt": "thumbprint-abc"},
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "thumbprint-abc", result.CnfJkt)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_NoCnf_EmptyJkt() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience,
		"exp": float64(now + 3600),
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.CnfJkt)
}

func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_MalformedCnf_Error() {
	defaultAudience := suite.getDefaultAudience()

	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "user123",
		"iss": "https://example.com",
		"aud": defaultAudience,
		"exp": float64(now + 3600),
		"cnf": "not-an-object",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
}

// ============================================================================
// ID-JAG Assertion Validation Tests (draft-ietf-oauth-identity-assertion-authz-grant)
// The server issuer configured for these tests is "https://example.com".
// ============================================================================

type IDJAGValidatorTestSuite struct {
	suite.Suite
	mockJWTService         *jwtmock.JWTServiceInterfaceMock
	mockIDPService         *idpmock.IDPServiceInterfaceMock
	mockEnforcementService *revocationmock.EnforcementServiceInterfaceMock
	mockJTIStore           *jtimock.JTIStoreInterfaceMock
	validator              *tokenValidator
}

func TestIDJAGValidatorTestSuite(t *testing.T) {
	suite.Run(t, new(IDJAGValidatorTestSuite))
}

func (suite *IDJAGValidatorTestSuite) SetupTest() {
	config.ResetServerRuntime()
	testConfig := &config.Config{
		JWT: engineconfig.JWTConfig{
			Issuer:         "https://example.com",
			ValidityPeriod: 3600,
			Audience:       "application",
			Leeway:         30,
		},
	}
	_ = config.InitializeServerRuntime("test", testConfig)

	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.mockIDPService = idpmock.NewIDPServiceInterfaceMock(suite.T())
	suite.mockIDPService.On("ResolveDirectAuthorizationTargets", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, nil, (*tidcommon.ServiceError)(nil)).Maybe()
	suite.mockEnforcementService = revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	suite.mockEnforcementService.On("EnsureNotRevoked", mock.Anything, mock.Anything).Return(nil).Maybe()
	suite.mockJTIStore = jtimock.NewJTIStoreInterfaceMock(suite.T())
	suite.validator = &tokenValidator{
		cfg: oauthconfig.Config{
			JWT: engineconfig.JWTConfig{
				Issuer:         "https://example.com",
				ValidityPeriod: 3600,
				Audience:       "application",
				Leeway:         30,
			},
		},
		jwtService:         suite.mockJWTService,
		idpService:         suite.mockIDPService,
		enforcementService: suite.mockEnforcementService,
		jtiStore:           suite.mockJTIStore,
	}
}

// buildIDJAGIDPDTOs builds a []providers.IDPDTO for a trusted external IdP with ID-JAG enabled.
func buildIDJAGIDPDTOs() []providers.IDPDTO {
	propIDJag, _ := cmodels.NewProperty(idp.PropIDJagEnabled, "true", false)
	propJWKS, _ := cmodels.NewProperty(idp.PropJwksEndpoint, testExternalJWKS, false)
	propIssuer, _ := cmodels.NewProperty(idp.PropIssuer, testExternalIssuer, false)
	return []providers.IDPDTO{
		{Properties: []cmodels.Property{*propIDJag, *propJWKS, *propIssuer}},
	}
}

// createAssertion builds a JWT with the given typ header and claims for ID-JAG assertion tests.
func (suite *IDJAGValidatorTestSuite) createAssertion(typ string, claims map[string]interface{}) string {
	header := map[string]interface{}{"alg": "RS256", "typ": typ}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)
	return fmt.Sprintf("%s.%s.signature", headerB64, claimsB64)
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_Success() {
	claims := suite.idjagClaims()
	claims["scope"] = JoinScopes([]string{"read", "write"})
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(true, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
	assert.Equal(suite.T(), testExternalIssuer, result.Iss)
	assert.Equal(suite.T(), []string{"read", "write"}, result.Scopes)
	assert.Equal(suite.T(), testIDJAGAssertionJTI, result.JTI)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_SingleResourceClaim() {
	claims := suite.idjagClaims()
	claims["resource"] = "https://rs01.example.com"
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(true, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"https://rs01.example.com"}, result.Resources)
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_MultipleResourcesClaim() {
	claims := suite.idjagClaims()
	claims["resource"] = []string{"https://rs01.example.com", "https://rs02.example.com"}
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(true, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), []string{"https://rs01.example.com", "https://rs02.example.com"}, result.Resources)
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_NoResourceClaim() {
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, suite.idjagClaims())

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(true, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.Resources)
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_WrongTyp() {
	assertion := suite.createAssertion(jwt.TokenTypeJWT, suite.idjagClaims())

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "unsupported assertion type")
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_UntrustedIssuer() {
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, suite.idjagClaims())

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return([]providers.IDPDTO{}, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "untrusted assertion issuer")
	suite.mockIDPService.AssertExpectations(suite.T())
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_IDJagNotEnabled() {
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, suite.idjagClaims())

	// IdP has token exchange enabled but NOT ID-JAG.
	propTokenExchange, _ := cmodels.NewProperty(idp.PropTokenExchangeEnabled, "true", false)
	propJWKS, _ := cmodels.NewProperty(idp.PropJwksEndpoint, testExternalJWKS, false)
	propIssuer, _ := cmodels.NewProperty(idp.PropIssuer, testExternalIssuer, false)
	idpDTOs := []providers.IDPDTO{
		{Properties: []cmodels.Property{*propTokenExchange, *propJWKS, *propIssuer}},
	}
	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "ID-JAG not enabled")
	suite.mockIDPService.AssertExpectations(suite.T())
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_InvalidSignature() {
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, suite.idjagClaims())

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).
		Return(&tidcommon.ServiceError{
			Type:  tidcommon.ServerErrorType,
			Code:  "SIGNATURE_VERIFICATION_FAILED",
			Error: tidcommon.I18nMessage{Key: "error.test.sig_failed", DefaultValue: "Signature verification failed"},
			ErrorDescription: tidcommon.I18nMessage{
				Key: "error.test.sig_failed_desc", DefaultValue: "JWT signature verification failed",
			},
		})

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "invalid assertion signature")
	// Direct mapping must not resolve (real DB lookups) before the signature verification fails.
	suite.mockIDPService.AssertNotCalled(suite.T(), "ResolveDirectAuthorizationTargets",
		mock.Anything, mock.Anything, mock.Anything)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// assertRejectsSignedAssertion configures a trusted, ID-JAG-enabled issuer whose signature verifies,
// then asserts that ValidateIDJAGAssertion rejects the given claims with an error containing errSub.
// It covers the post-signature validation checks (time, audience, client binding).
func (suite *IDJAGValidatorTestSuite) assertRejectsSignedAssertion(
	claims map[string]interface{}, errSub string) {
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)
	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), errSub)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *IDJAGValidatorTestSuite) idjagClaims() map[string]interface{} {
	now := time.Now().Unix()
	return map[string]interface{}{
		"sub":       "ext-user-123",
		"iss":       testExternalIssuer,
		"aud":       "https://example.com",
		"client_id": testClientID,
		"jti":       testIDJAGAssertionJTI,
		"iat":       float64(now),
		"exp":       float64(now + 300),
	}
}

const testIDJAGAssertionJTI = "assertion-jti-1" //nolint:gosec // Test identifier, not a credential

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_MissingJTI() {
	claims := suite.idjagClaims()
	delete(claims, "jti")
	suite.assertRejectsSignedAssertion(claims, "missing 'jti' claim")
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_MissingIAT() {
	claims := suite.idjagClaims()
	delete(claims, "iat")
	suite.assertRejectsSignedAssertion(claims, "missing 'iat' claim")
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_Expired() {
	claims := suite.idjagClaims()
	claims["exp"] = float64(time.Now().Unix() - 3600)
	suite.assertRejectsSignedAssertion(claims, "token has expired")
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_AudMismatch() {
	claims := suite.idjagClaims()
	claims["aud"] = "https://not-this-server.example.com"
	suite.assertRejectsSignedAssertion(claims, "assertion audience does not match server issuer")
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_ClientIDMismatch() {
	claims := suite.idjagClaims()
	claims["client_id"] = "a-different-client"
	suite.assertRejectsSignedAssertion(claims, "does not match the authenticated client")
	// A presenter that is not the bound client must not consume the assertion's jti.
	suite.mockJTIStore.AssertNotCalled(suite.T(), "RecordJTI",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_MissingClientIDClaim() {
	claims := suite.idjagClaims()
	delete(claims, "client_id")
	suite.assertRejectsSignedAssertion(claims, "missing 'client_id' claim")
}

// The draft allows aud to be an array only if it contains exactly one element; a two-element aud is
// rejected even when one element matches the server issuer.
func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_MultiValuedAudRejected() {
	claims := suite.idjagClaims()
	claims["aud"] = []string{"https://example.com", "https://other.example.com"}
	suite.assertRejectsSignedAssertion(claims, "assertion must have exactly one audience")
}

// A single-element aud array is equivalent to a string audience and is accepted.
func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_SingleElementAudArrayAccepted() {
	claims := suite.idjagClaims()
	claims["aud"] = []string{"https://example.com"}
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(true, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_ReplayedJTI() {
	claims := suite.idjagClaims()
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(false, nil)

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.ErrorIs(suite.T(), err, ErrAssertionReplayed)
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_JTIStoreError() {
	claims := suite.idjagClaims()
	assertion := suite.createAssertion(jwt.TokenTypeIDJAG, claims)

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(buildIDJAGIDPDTOs(), nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, assertion, testExternalJWKS).Return(nil)
	suite.mockJTIStore.On("RecordJTI", mock.Anything, idjagJTINamespace, testIDJAGAssertionJTI,
		mock.AnythingOfType("time.Time")).Return(false, fmt.Errorf("store unavailable"))

	result, err := suite.validator.ValidateIDJAGAssertion(context.Background(), assertion, testClientID)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to record assertion jti")
}

func (suite *IDJAGValidatorTestSuite) TestValidateIDJAGAssertion_JTIExceedsMaxLength() {
	claims := suite.idjagClaims()
	claims["jti"] = strings.Repeat("a", 257)
	suite.assertRejectsSignedAssertion(claims, "assertion 'jti' exceeds maximum length")
}

// An external IdP's "assurance" claim must not mark its token as one of this server's auth
// assertions. The claim name is not reserved — an IdP may legitimately use it to convey a NIST
// 800-63 assurance level — and misreading it subjects the token to the auth assertion audience
// rules, which require a single aud equal to cfg.JWT.Audience ("application") or the client's app
// ID. An external token has no reason to satisfy that, and has already been checked against
// validateExternalTokenAudience, which accepts the server issuer instead.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_AssuranceNotAssertion() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "ext-user-123",
		"iss":       testExternalIssuer,
		"aud":       "https://example.com",
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL2", "ial": "IAL2"},
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
	assert.Equal(suite.T(), testExternalIssuer, result.Iss)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// The multi-audience form of the same case. validateExternalTokenAudience accepts an aud list
// containing the server issuer, but the auth assertion branch rejects len(aud) > 1 outright, so a
// misclassified external token fails on a rule that was never meant to apply to it.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_AssuranceAudList() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":       "ext-user-123",
		"iss":       testExternalIssuer,
		"aud":       []interface{}{"https://example.com", "other-audience"},
		"exp":       float64(now + 3600),
		"nbf":       float64(now - 60),
		"assurance": map[string]interface{}{"aal": "AAL2", "ial": "IAL2"},
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "ext-user-123", result.Sub)
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

// An external token carrying "assurance" must not have authorized_permissions read as its scopes.
// That claim is a source of scopes only for this server's own auth assertions; for an external
// issuer it is an unrelated claim whose meaning is that issuer's, not ours.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIDP_AssuranceIgnoresAuthzPerms() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                    "ext-user-123",
		"iss":                    testExternalIssuer,
		"aud":                    "https://example.com",
		"exp":                    float64(now + 3600),
		"nbf":                    float64(now - 60),
		"assurance":              map[string]interface{}{"aal": "AAL2", "ial": "IAL2"},
		"authorized_permissions": "admin:write admin:delete",
	}
	token := suite.createExternalJWT(claims)
	idpDTOs := buildExternalIDPDTOs()

	suite.mockIDPService.On("GetIdentityProvidersByProperty", context.Background(),
		idp.PropIssuer, testExternalIssuer).Return(idpDTOs, nil)
	suite.mockJWTService.On("VerifyJWTSignatureWithJWKS", mock.Anything, token, testExternalJWKS).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result.Scopes, "authorized_permissions must not become scopes for an external token")
	suite.mockIDPService.AssertExpectations(suite.T())
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_RestoresSessionID() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "openid",
		"access_token_sub": "user123",
		"access_token_aud": testAppID,
		"grant_type":       "authorization_code",
		"sid":              "sess-1",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "sess-1", result.SessionID)
	suite.mockJWTService.AssertExpectations(suite.T())
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_RestoresTheIssuingOU() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub":                "test-client",
		"iss":                "https://example.com",
		"aud":                "test-client",
		"exp":                float64(now + 3600),
		"iat":                float64(now),
		"scope":              "openid",
		"access_token_sub":   "user123",
		"access_token_aud":   testAppID,
		"grant_type":         "authorization_code",
		"access_token_ou_id": "ou-issued",
	}
	token := suite.createTestJWT(claims)

	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "ou-issued", result.OUID)
	suite.mockJWTService.AssertExpectations(suite.T())
}

// createTestJWTWithTyp builds a test token with an explicit typ header, for the refresh token typ
// migration: refresh tokens are minted rt+jwt, and those minted before it carry the generic type.
func (suite *TokenValidatorTestSuite) createTestJWTWithTyp(typ string, claims map[string]interface{}) string {
	headerJSON, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": typ})
	claimsJSON, _ := json.Marshal(claims)
	return fmt.Sprintf("%s.%s.signature",
		base64.RawURLEncoding.EncodeToString(headerJSON),
		base64.RawURLEncoding.EncodeToString(claimsJSON))
}

// refreshTokenClaims returns the claim shape BuildRefreshToken produces: the OAuth client in sub,
// the end user in access_token_sub.
func refreshTokenClaims() map[string]interface{} {
	now := time.Now().Unix()
	return map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "https://example.com",
		"exp":              float64(now + 86400),
		"nbf":              float64(now - 60),
		"iat":              float64(now - 60),
		"jti":              "refresh-jti-1",
		"access_token_sub": "real-user-999",
		"access_token_aud": []interface{}{"https://api.example.com"},
		"grant_type":       "authorization_code",
		"scope":            "openid profile",
	}
}

// A refresh token minted with the rt+jwt typ validates on the refresh grant.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_RTJWTTyp() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeRefreshToken, refreshTokenClaims())
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "real-user-999", result.Sub, "Sub must be the end user, not the client")
	assert.Equal(suite.T(), "test-client", result.ClientID)
}

// A refresh token minted before rt+jwt carries the generic typ and must keep validating for the
// length of the migration window.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Success_LegacyJWTTyp() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeJWT, refreshTokenClaims())
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "real-user-999", result.Sub)
}

// An access token is not a refresh token, whatever its claims: at+jwt is refused on the refresh grant.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_AccessTokenTyp() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeAccessToken, refreshTokenClaims())
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "not a refresh token")
}

// A refresh token is not a subject token. Its sub is the OAuth client, so redeeming one on token
// exchange would mint a token attributed to the client rather than the end user, and would sidestep
// the client binding the refresh grant enforces. Covers the rt+jwt form.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_RefreshTokenRTJWT() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeRefreshToken, refreshTokenClaims())

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), `a token of type "rt+jwt" cannot be presented as a subject_token`)
}

// The same, for a refresh token minted before rt+jwt: the generic typ plus access_token_sub.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_RefreshTokenLegacyTyp() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeJWT, refreshTokenClaims())

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "refresh token cannot be presented as a subject_token")
}

// The access token of a pre-authorized code is limited to the credentials of its offer, a limit an exchanged token
// would lose. It is refused in both slots, whichever issuer it comes from.
func (suite *TokenValidatorTestSuite) TestValidateExchangeToken_Error_PreAuthorizedCodeToken() {
	for typ, issuer := range map[string]string{
		jwt.TokenTypeAccessToken: suite.validator.cfg.JWT.Issuer, jwt.TokenTypeJWT: "https://other.example",
	} {
		token := suite.createTestJWTWithTyp(typ, map[string]interface{}{
			"iss":        issuer,
			"sub":        "user123",
			"aud":        testAppID,
			"exp":        float64(time.Now().Unix() + 3600),
			"grant_type": string(providers.GrantTypePreAuthorizedCode),
		})

		_, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)
		assert.ErrorContains(suite.T(), err, "the access token of a pre-authorized code cannot be exchanged", issuer)
		_, err = suite.validator.ValidateActorToken(context.Background(), token, suite.oauthApp)
		assert.ErrorContains(suite.T(), err, "the access token of a pre-authorized code cannot be exchanged", issuer)
	}
}

// A refresh token is refused in the actor slot for the same reasons.
func (suite *TokenValidatorTestSuite) TestValidateActorToken_Error_RefreshToken() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeRefreshToken, refreshTokenClaims())

	result, err := suite.validator.ValidateActorToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), `a token of type "rt+jwt" cannot be presented as a subject_token`)
}

// An ID token remains a valid subject token: its sub is the end user, so the exchange is the
// documented "act on behalf of a user you hold an id_token for" case. Guards against the refresh
// token rejection above over-matching on the shared generic typ.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Success_IDTokenStillAccepted() {
	now := time.Now().Unix()
	claims := map[string]interface{}{
		"sub": "real-user-999",
		"iss": "https://example.com",
		"aud": "test-client",
		"exp": float64(now + 3600),
		"nbf": float64(now - 60),
		"jti": "id-token-jti-1",
	}
	token := suite.createTestJWTWithTyp(jwt.TokenTypeJWT, claims)
	suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), "real-user-999", result.Sub)
}

// The rt+jwt form of the same case: an ID-JAG subject token must be an ID token, and the typ check
// refuses a refresh token before its claims are consulted.
func (suite *TokenValidatorTestSuite) TestValidateIDJAGSubjectToken_RejectsRTJWTRefreshToken() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeRefreshToken, refreshTokenClaims())

	result, err := suite.validator.ValidateIDJAGSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "must be an ID token")
}

// A token whose header is not decodable is refused before its claims are read. The signature check
// runs first and is mocked here, so this covers the header decode that the typ check depends on.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_UndecodableHeader() {
	token := "not-base64!!.eyJzdWIiOiJ4In0.signature" //nolint:gosec // Test token, not a real credential
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to decode refresh token header")
}

// A token with a decodable header but an undecodable payload is refused on the refresh grant.
func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_Error_UndecodablePayload() {
	headerJSON, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": jwt.TokenTypeRefreshToken})
	token := base64.RawURLEncoding.EncodeToString(headerJSON) + ".not-base64!!.signature"
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)

	result, err := suite.validator.ValidateRefreshToken(context.Background(), token)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to decode refresh token")
}

// The same on the token exchange path: a subject token whose payload cannot be decoded is refused
// after the header-based typ checks have passed.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_Error_UndecodablePayload() {
	headerJSON, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": jwt.TokenTypeJWT})
	token := base64.RawURLEncoding.EncodeToString(headerJSON) + ".not-base64!!.signature"

	result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), result)
	assert.Contains(suite.T(), err.Error(), "failed to decode token")
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_ScopeCriteriaAreKeyedByAudience() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"aud":       "https://api.dmv.ca.gov",
		"client_id": "ca-dmv-online",
		"scope":     "openid license",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: sharedrevocation.EntityScopeCriterionValue("user-123", "https://api.dmv.ca.gov", "license"),
	})
	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeScope,
		Value: sharedrevocation.ScopeCriterionValue("https://api.dmv.ca.gov", "license"),
	})
	assert.NotContains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: sharedrevocation.EntityScopeCriterionValue("user-123", "https://api.dmv.oh.gov", "license"),
	}, "the same scope on another resource server must not be matched")
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_ScopeCriteriaSurviveAnArrayAudience() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"aud":       []interface{}{"https://api.dmv.ca.gov"},
		"client_id": "ca-dmv-online",
		"scope":     "openid license",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: sharedrevocation.EntityScopeCriterionValue("user-123", "https://api.dmv.ca.gov", "license"),
	}, "an array-encoded audience must key the same criterion a string-encoded one does")
	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeScope,
		Value: sharedrevocation.ScopeCriterionValue("https://api.dmv.ca.gov", "license"),
	})
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_RefreshTokenUsesAccessTokenAudience() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":              "ca-dmv-online",
		"access_token_sub": "user-123",
		"aud":              "https://localhost:8090",
		"access_token_aud": []interface{}{"https://api.dmv.ca.gov"},
		"scope":            "license",
		"iat":              float64(1_700_000_000),
	}, "rt-jti", "rt-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: sharedrevocation.EntityScopeCriterionValue("user-123", "https://api.dmv.ca.gov", "license"),
	})
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_NoScopeCriteriaWithoutScopes() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"aud":       "ca-dmv-online",
		"client_id": "ca-dmv-online",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	for _, criterion := range identity.Criteria {
		assert.NotEqual(suite.T(), revocation.CriterionTypeEntityScope, criterion.Type)
		assert.NotEqual(suite.T(), revocation.CriterionTypeScope, criterion.Type)
	}
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_ScopeCriteriaCoverEveryAudience() {
	identity, err := revocationIdentity(map[string]interface{}{
		"sub":       "user-123",
		"aud":       []interface{}{"https://api.dmv.ca.gov", "https://api.dmv.oh.gov"},
		"client_id": "ca-dmv-online",
		"scope":     "license",
		"iat":       float64(1_700_000_000),
	}, "at-jti", "at-family")
	suite.Require().NoError(err)

	assert.Contains(suite.T(), identity.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: sharedrevocation.EntityScopeCriterionValue("user-123", "https://api.dmv.oh.gov", "license"),
	}, "a scope revoked on any audience the token names must match")
}

func (suite *TokenValidatorTestSuite) TestRevocationIdentity_MalformedAudienceIsAnError() {
	_, err := revocationIdentity(map[string]interface{}{
		"sub":              "ca-dmv-online",
		"access_token_sub": "user-123",
		"access_token_aud": []interface{}{"https://api.dmv.ca.gov", float64(7)},
		"scope":            "license",
		"iat":              float64(1_700_000_000),
	}, "rt-jti", "rt-family")

	assert.ErrorContains(suite.T(), err, "invalid audience claim")
}

func (suite *TokenValidatorTestSuite) TestValidateRefreshToken_MalformedAudienceIsRejectedBeforeEnforcement() {
	now := time.Now().Unix()
	token := suite.createTestJWT(map[string]interface{}{
		"sub":              "test-client",
		"iss":              "https://example.com",
		"aud":              "test-client",
		"exp":              float64(now + 3600),
		"iat":              float64(now),
		"scope":            "license",
		"access_token_sub": "user123",
		"access_token_aud": []interface{}{testAppID, float64(7)},
		"grant_type":       "authorization_code",
		"jti":              "rt-jti-malformed-aud",
	})
	suite.mockJWTService.On("VerifyJWT", mock.Anything, token, "", "https://example.com").Return(nil)
	enforcement := revocationmock.NewEnforcementServiceInterfaceMock(suite.T())
	validator := &tokenValidator{
		cfg:                suite.validator.cfg,
		jwtService:         suite.mockJWTService,
		enforcementService: enforcement,
	}

	result, err := validator.ValidateRefreshToken(context.Background(), token)

	assert.Nil(suite.T(), result)
	assert.ErrorContains(suite.T(), err, "invalid audience claim")
	enforcement.AssertNotCalled(suite.T(), "EnsureNotRevoked", mock.Anything, mock.Anything)
}

// deviceSecretPayload is the payload of a device secret carrying two sessions for user-1.
func deviceSecretPayload() map[string]interface{} {
	return map[string]interface{}{
		"sub": "user-1",
		"session_data": []map[string]string{
			{"flow_identifier": "77e0937879f72858", "session_handle": "handle-abc"},
			{"flow_identifier": "f51bdb0f22d906bb", "session_handle": "handle-def"},
		},
	}
}

func (suite *TokenValidatorTestSuite) TestValidateDeviceSecret_Valid() {
	token := suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, deviceSecretPayload())
	suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, token, "https://example.com", "https://example.com").
		Return(nil)

	claims, err := suite.validator.ValidateDeviceSecret(context.Background(), token)

	suite.Require().NoError(err)
	suite.Equal("user-1", claims.Subject)
	suite.Equal([]oauth2model.SessionData{
		{FlowIdentifier: "77e0937879f72858", SessionHandle: "handle-abc"},
		{FlowIdentifier: "f51bdb0f22d906bb", SessionHandle: "handle-def"},
	}, claims.SessionData)
}

func (suite *TokenValidatorTestSuite) TestValidateDeviceSecret_Rejected() {
	invalid := &tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "invalid"}}
	noSubject := deviceSecretPayload()
	delete(noSubject, "sub")
	noSession := deviceSecretPayload()
	delete(noSession, "session_data")
	noHandle := deviceSecretPayload()
	noHandle["session_data"] = []map[string]string{{"flow_identifier": "77e0937879f72858"}}
	pastExp := deviceSecretPayload()
	pastExp["exp"] = float64(time.Now().Unix() - 10)
	cases := []struct {
		name      string
		token     string
		verified  bool
		verifyErr *tidcommon.ServiceError
	}{
		{"another token type", suite.createTestJWTWithTyp(jwt.TokenTypeJWT, deviceSecretPayload()), false, nil},
		{"not a JWT", "not-a-jwt", false, nil},
		{"a bad signature, issuer, audience or expiry",
			suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, deviceSecretPayload()), true, invalid},
		{"no subject", suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, noSubject), true, nil},
		{"no session", suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, noSession), true, nil},
		{"a session without its handle", suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, noHandle), true, nil},
		{"past exp within the leeway", suite.createTestJWTWithTyp(jwt.TokenTypeDeviceSecret, pastExp), true, nil},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			if tc.verified {
				suite.mockJWTService.EXPECT().VerifyJWT(mock.Anything, tc.token, mock.Anything, mock.Anything).
					Return(tc.verifyErr).Once()
			}

			_, err := suite.validator.ValidateDeviceSecret(context.Background(), tc.token)

			suite.Error(err)
		})
	}
}

// An access token issued for an external identity provider's subject carries that provider in idp, which
// the token builder owns. Exchanging it keeps the provider on the claims. A token for a local subject has
// none, and neither does an ID token, where idp may be a user attribute.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_SelfIssuedCarriesSourceIDP() {
	now := time.Now().Unix()
	for _, tc := range []struct {
		name string
		typ  string
		idp  interface{}
		want string
	}{
		{"ExternalSubject", jwt.TokenTypeAccessToken, "https://partner.example.com", "https://partner.example.com"},
		{"LocalSubject", jwt.TokenTypeAccessToken, nil, ""},
		{"IDTokenAttribute", jwt.TokenTypeJWT, "https://partner.example.com", ""},
	} {
		suite.Run(tc.name, func() {
			claims := map[string]interface{}{
				"sub": "user123",
				"iss": "https://example.com",
				"aud": suite.getDefaultAudience(),
				"exp": float64(now + 3600),
				"nbf": float64(now - 60),
			}
			if tc.idp != nil {
				claims["idp"] = tc.idp
			}
			token := suite.createTestJWTWithTyp(tc.typ, claims)
			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

			result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			suite.Require().NoError(err)
			suite.Equal(tc.want, result.SourceIDP)
		})
	}
}

// An access token issued here keeps its exp, which caps a token exchanged from it. An ID token keeps none.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_SelfIssuedAccessTokenExpiry() {
	now := time.Now().Unix()
	for _, tc := range []struct {
		name string
		typ  string
		want time.Time
	}{
		{"AccessToken", jwt.TokenTypeAccessToken, time.Unix(now+3600, 0)},
		{"IDToken", jwt.TokenTypeJWT, time.Time{}},
	} {
		suite.Run(tc.name, func() {
			token := suite.createTestJWTWithTyp(tc.typ, map[string]interface{}{
				"sub": "user123", "iss": "https://example.com", "aud": suite.getDefaultAudience(),
				"exp": float64(now + 3600), "nbf": float64(now - 60),
			})
			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

			result, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			suite.Require().NoError(err)
			suite.True(tc.want.Equal(result.AccessTokenExpiry), "got %v", result.AccessTokenExpiry)
		})
	}
}

// An access token whose idp claim is empty or not a string is refused rather than read as a token for a
// subject of this deployment.
func (suite *TokenValidatorTestSuite) TestValidateSubjectToken_MalformedSourceIDPRefused() {
	now := time.Now().Unix()
	for name, idp := range map[string]interface{}{"Empty": "", "NotAString": 42} {
		suite.Run(name, func() {
			token := suite.createTestJWTWithTyp(jwt.TokenTypeAccessToken, map[string]interface{}{
				"sub": "user123", "iss": "https://example.com", "aud": suite.getDefaultAudience(),
				"exp": float64(now + 3600), "nbf": float64(now - 60), "idp": idp,
			})
			suite.mockJWTService.On("VerifyJWTSignature", mock.Anything, token).Return(nil)

			_, err := suite.validator.ValidateSubjectToken(context.Background(), token, suite.oauthApp)

			suite.Error(err)
		})
	}
}

// A subject token from an external issuer names that issuer's subject, so the issuer is its source IdP.
func (suite *ExternalIDPValidatorTestSuite) TestValidateSubjectToken_ExternalIssuerIsSourceIDP() {
	result := suite.validateConfiguredAudienceSubjectToken(testTrustedTokenAudience)

	assert.Equal(suite.T(), testExternalIssuer, result.SourceIDP)
}
