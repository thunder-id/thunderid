// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package jwt

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
)

type JWTUtilsTestSuite struct {
	suite.Suite
	rsaPrivateKey *rsa.PrivateKey
	rsaPublicKey  *rsa.PublicKey
	validJWT      string
	invalidJWT    string
	testServer    *httptest.Server
}

func TestJWTUtilsSuite(t *testing.T) {
	suite.Run(t, new(JWTUtilsTestSuite))
}

func (suite *JWTUtilsTestSuite) SetupTest() {
	err := config.InitializeServerRuntime("", &config.Config{
		JWT: engineconfig.JWTConfig{},
	})
	assert.NoError(suite.T(), err)

	// Generate RSA key pair for testing
	suite.rsaPrivateKey, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		suite.T().Fatalf("Failed to generate RSA key: %v", err)
	}
	suite.rsaPublicKey = &suite.rsaPrivateKey.PublicKey

	// Create a valid JWT token
	suite.validJWT = suite.createValidJWT()

	// Create an invalid JWT token
	suite.invalidJWT = "invalid.jwt.token"
}

func (suite *JWTUtilsTestSuite) TearDownTest() {
	// Clean up the test server
	if suite.testServer != nil {
		suite.testServer.Close()
	}
}

// Helper method to create a valid JWT token for testing
func (suite *JWTUtilsTestSuite) createValidJWT() string {
	header := map[string]interface{}{
		"alg": jws.RS256,
		"typ": "JWT",
		"kid": "test-key-id",
	}

	payload := map[string]interface{}{
		"sub":  "1234567890",
		"name": "Test User",
		"iat":  time.Now().Unix(),
		"exp":  time.Now().Add(time.Hour).Unix(),
	}

	headerJSON, _ := json.Marshal(header)
	payloadJSON, _ := json.Marshal(payload)

	headerBase64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadBase64 := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := headerBase64 + "." + payloadBase64

	signature, err := cryptolib.Generate([]byte(signingInput), cryptolib.RSASHA256, suite.rsaPrivateKey)
	if err != nil {
		suite.T().Fatalf("Failed to sign JWT: %v", err)
	}
	signatureBase64 := base64.RawURLEncoding.EncodeToString(signature)

	return headerBase64 + "." + payloadBase64 + "." + signatureBase64
}

func (suite *JWTUtilsTestSuite) TestDecodeJWT() {
	tests := []struct {
		name            string
		token           string
		expectError     bool
		expectedHeader  map[string]interface{}
		expectedPayload map[string]interface{}
		errorContains   string
	}{
		{
			name: "WithValidToken",
			token: "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." +
				"eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ.signature",
			expectError:    false,
			expectedHeader: map[string]interface{}{"alg": "HS256", "typ": "JWT"},
			expectedPayload: map[string]interface{}{"sub": "1234567890", "name": "John Doe",
				"iat": float64(1516239022)},
		},
		{
			name:          "WithInvalidTokenFormat",
			token:         "part1.part2",
			expectError:   true,
			errorContains: "invalid JWT format",
		},
		{
			name:        "WithInvalidBase64InHeader",
			token:       "invalid_base64.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signature",
			expectError: true,
		},
		{
			name:        "WithInvalidBase64InPayload",
			token:       "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.invalid_base64.signature",
			expectError: true,
		},
		{
			name:        "WithInvalidJSONInHeader",
			token:       "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVH0.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signature",
			expectError: true,
		},
		{
			name:        "WithInvalidJSONInPayload",
			token:       "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0c.signature",
			expectError: true,
		},
		{
			name:          "EmptyToken",
			token:         "",
			expectError:   true,
			errorContains: "invalid JWT format",
		},
	}

	for _, tc := range tests {
		suite.T().Run(tc.name, func(t *testing.T) {
			header, payload, err := DecodeJWT(tc.token)

			if tc.expectError {
				assert.Error(t, err)
				if tc.errorContains != "" {
					assert.Contains(t, err.Error(), tc.errorContains)
				}
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tc.expectedHeader, header)
				assert.Equal(t, tc.expectedPayload, payload)
			}
		})
	}
}

func (suite *JWTUtilsTestSuite) TestDecodeJWTClaim() {
	payload := base64.RawURLEncoding.EncodeToString(
		[]byte(`{"sub":"u","details":[{"amount":9007199254740995,"fee":45.00}]}`))
	token := "e30." + payload + ".sig"

	claim, ok, err := DecodeJWTClaim(token, "details")
	suite.Require().NoError(err)
	suite.True(ok)
	suite.Equal(`[{"amount":9007199254740995,"fee":45.00}]`, string(claim), "numbers are kept exactly")

	_, ok, err = DecodeJWTClaim(token, "missing")
	suite.NoError(err)
	suite.False(ok)

	_, _, err = DecodeJWTClaim("not-a-jwt", "details")
	suite.Error(err)
	_, _, err = DecodeJWTClaim("e30.%%%.sig", "details")
	suite.Error(err)
	_, _, err = DecodeJWTClaim("e30."+base64.RawURLEncoding.EncodeToString([]byte("[]"))+".sig", "details")
	suite.Error(err)
}

func (suite *JWTUtilsTestSuite) TestParseJWTClaims() {
	claims, err := DecodeJWTPayload(suite.validJWT)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), claims)
	assert.Equal(suite.T(), "Test User", claims["name"])
	assert.Equal(suite.T(), "1234567890", claims["sub"])
}

func (suite *JWTUtilsTestSuite) TestParseJWTClaimsInvalid() {
	testCases := []struct {
		name  string
		token string
	}{
		{"InvalidFormat", "invalid.format"},
		{"EmptyToken", ""},
		{"MalformedPayload", "header.notbase64encoded.signature"},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			claims, err := DecodeJWTPayload(tc.token)

			assert.Error(t, err)
			assert.Nil(t, claims)
		})
	}
}

func (suite *JWTUtilsTestSuite) TestParseJWTHeader() {
	header, err := DecodeJWTHeader(suite.validJWT)

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), header)
	assert.Equal(suite.T(), string(jws.RS256), header["alg"])
	assert.Equal(suite.T(), "JWT", header["typ"])
	assert.Equal(suite.T(), "test-key-id", header["kid"])
}

func (suite *JWTUtilsTestSuite) TestParseJWTHeaderInvalid() {
	header, err := DecodeJWTHeader(suite.invalidJWT)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), header)
}

func (suite *JWTUtilsTestSuite) TestIsAccessTokenType() {
	suite.True(IsAccessTokenType("at+jwt"))
	suite.True(IsAccessTokenType("AT+JWT"))
	suite.True(IsAccessTokenType("application/at+jwt"))
	suite.False(IsAccessTokenType("JWT"))
	suite.False(IsAccessTokenType("rt+jwt"))
	suite.False(IsAccessTokenType(""))
}

func (suite *JWTUtilsTestSuite) TestValidateTimeClaims() {
	now := time.Unix(1_800_000_000, 0)
	at := func(d time.Duration) float64 { return float64(now.Add(d).Unix()) }

	// unexpired returns a payload with a future exp, overridden by extra.
	unexpired := func(extra map[string]interface{}) map[string]interface{} {
		payload := map[string]interface{}{"exp": at(time.Hour)}
		for k, v := range extra {
			payload[k] = v
		}
		return payload
	}

	tests := []struct {
		name    string
		payload map[string]interface{}
		leeway  time.Duration
		wantErr error
	}{
		{name: "exp absent", payload: map[string]interface{}{}, wantErr: errInvalidClaim},
		{name: "exp not a number", payload: map[string]interface{}{"exp": "soon"}, wantErr: errInvalidClaim},
		{name: "unexpired", payload: unexpired(nil)},
		{name: "expired", payload: unexpired(map[string]interface{}{"exp": at(-time.Second)}),
			wantErr: errClaimExpired},
		{name: "expires now", payload: unexpired(map[string]interface{}{"exp": at(0)}), wantErr: errClaimExpired},
		{name: "expired within leeway", payload: unexpired(map[string]interface{}{"exp": at(-30 * time.Second)}),
			leeway: time.Minute},
		{name: "expired beyond leeway", payload: unexpired(map[string]interface{}{"exp": at(-2 * time.Minute)}),
			leeway: time.Minute, wantErr: errClaimExpired},
		{name: "nbf now", payload: unexpired(map[string]interface{}{"nbf": at(0)})},
		{name: "nbf in future", payload: unexpired(map[string]interface{}{"nbf": at(time.Hour)}),
			wantErr: errClaimNotYetValid},
		{name: "nbf within leeway", payload: unexpired(map[string]interface{}{"nbf": at(30 * time.Second)}),
			leeway: time.Minute},
		{name: "nbf not a number", payload: unexpired(map[string]interface{}{"nbf": true}), wantErr: errInvalidClaim},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			err := ValidateTimeClaims(tc.payload, now, tc.leeway)
			if tc.wantErr != nil {
				suite.ErrorIs(err, tc.wantErr)
				return
			}
			suite.NoError(err)
		})
	}
}
