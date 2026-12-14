// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package jwt

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	httpservice "github.com/thunder-id/thunderid/internal/system/http"
	joseconfig "github.com/thunder-id/thunderid/internal/system/jose/config"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
)

const (
	testAudience     = "test-audience"
	testIssuer       = "test-issuer"
	testAud          = "test-aud"
	testIss          = "test-iss"
	wrongAudience    = "wrong-audience"
	wrongIssuer      = "wrong-issuer"
	expectedAudience = "expected-audience"
	expectedIssuer   = "expected-issuer"
)

var testSupportedSigningAlgs = []string{
	string(jws.RS256), string(jws.RS512), string(jws.PS256), string(jws.PS384),
	string(jws.ES256), string(jws.ES384), string(jws.ES512),
	string(jws.EdDSA), string(jws.MLDSA44), string(jws.MLDSA65), string(jws.MLDSA87),
}

type JWTServiceTestSuite struct {
	suite.Suite
	jwtService     *jwtService
	testPrivateKey *rsa.PrivateKey
	testKeyPath    string
	tempFiles      []string
}

func TestJWTServiceSuite(t *testing.T) {
	suite.Run(t, new(JWTServiceTestSuite))
}

func (suite *JWTServiceTestSuite) SetupSuite() {
	// Generate a test RSA private key
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	assert.NoError(suite.T(), err)
	suite.testPrivateKey = privateKey

	// Create a temporary private key file
	tempFile, err := os.CreateTemp("", "test_key_*.pem")
	assert.NoError(suite.T(), err)
	suite.testKeyPath = tempFile.Name()

	// Encode the private key to PEM
	privateKeyBytes := x509.MarshalPKCS1PrivateKey(privateKey)
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: privateKeyBytes,
	})

	// Write to file
	_, err = tempFile.Write(privateKeyPEM)
	assert.NoError(suite.T(), err)
	err = tempFile.Close()
	assert.NoError(suite.T(), err)
}

func (suite *JWTServiceTestSuite) TearDownSuite() {
	err := os.Remove(suite.testKeyPath)
	assert.NoError(suite.T(), err)
}

func (suite *JWTServiceTestSuite) AfterTest(_, _ string) {
	// Clean up any temporary files created during tests
	for _, file := range suite.tempFiles {
		err := os.Remove(file)
		if err != nil {
			suite.T().Logf("Failed to remove temp file %s: %v", file, err)
		}
	}
	suite.tempFiles = nil
}

func (suite *JWTServiceTestSuite) SetupTest() {
	// The JWT service reads no global config; the runtime is initialized only so
	// the HTTP clients can read the TLS min-version config.
	config.ResetServerRuntime()
	if err := config.InitializeServerRuntime("", &config.Config{}); err != nil {
		suite.T().Fatalf("Failed to initialize server runtime: %v", err)
	}

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		Sign(mock.Anything, providers.KeyRef{KeyID: "test-kid"}, string(jws.RS256), mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ providers.KeyRef, _ string, content []byte,
		) ([]byte, error) {
			return cryptolib.Generate(content, cryptolib.RSASHA256, suite.testPrivateKey)
		}).Maybe()
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, filter providers.PublicKeyFilter,
		) ([]providers.PublicKeyInfo, error) {
			// The suite configures a single RS256 key, mirroring a deployment with one signing key.
			if filter.Algorithm != "" && filter.Algorithm != string(cryptolib.AlgorithmRS256) {
				return nil, nil
			}
			return []providers.PublicKeyInfo{
				{
					KeyID:      "test-kid",
					Algorithm:  string(cryptolib.AlgorithmRS256),
					PublicKey:  &suite.testPrivateKey.PublicKey,
					Thumbprint: "test-kid",
				},
			}, nil
		}).Maybe()
	cryptoMock.EXPECT().
		Verify(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, keyRef providers.KeyRef, alg string, content []byte, sig []byte,
		) error {
			signAlg, err := cryptolib.SignAlgorithmFor(cryptolib.Algorithm(alg))
			if err != nil {
				return fmt.Errorf("%w: %q", providers.ErrUnsupportedAlgorithm, alg)
			}
			if keyRef.PublicKey != nil {
				return cryptolib.Verify(content, sig, signAlg, keyRef.PublicKey)
			}
			if keyRef.PublicKeyJWK != nil {
				pubKey, err := defaultkm.JWKToPublicKey(keyRef.PublicKeyJWK)
				if err != nil {
					return fmt.Errorf("invalid JWK public key: %w", err)
				}
				return cryptolib.Verify(content, sig, signAlg, pubKey)
			}
			if keyRef.KeyID != "test-kid" {
				return fmt.Errorf("%w: kid=%s", providers.ErrKeyNotFound, keyRef.KeyID)
			}
			return cryptolib.Verify(content, sig, signAlg, &suite.testPrivateKey.PublicKey)
		}).Maybe()

	suite.jwtService = &jwtService{
		cryptoProvider: cryptoMock,
		cfg: joseconfig.Config{
			Issuer:         "https://auth.example.com",
			ValidityPeriod: 3600, // Default validity period
			PreferredKeyID: "test-kid",
			Leeway:         30, // 30 seconds leeway for clock skew
		},
		keyRef:     providers.KeyRef{KeyID: "test-kid"},
		jwsAlg:     string(jws.RS256),
		kid:        "test-kid",
		logger:     log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
		httpClient: httpservice.Initialize(true).NewHTTPClient(10 * time.Second),
		// The client and trusted clients are guarded here, so a test proves which client a call uses.
		clientHTTPClient:  httpservice.Initialize(false).NewHTTPClient(10 * time.Second),
		trustedHTTPClient: httpservice.Initialize(false).NewHTTPClient(10 * time.Second),
	}
}

func (suite *JWTServiceTestSuite) TestNewJWTService() {
	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
		Return([]providers.PublicKeyInfo{
			{
				KeyID:      "test-kid",
				Algorithm:  string(cryptolib.AlgorithmRS256),
				PublicKey:  &suite.testPrivateKey.PublicKey,
				Thumbprint: "test-kid",
			},
		}, nil)
	cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return(testSupportedSigningAlgs)

	cfg := joseconfig.Config{PreferredKeyID: "test-kid"}
	service, err := Initialize(cryptoMock, cfg, httpservice.Initialize(true), httpservice.Initialize(false))
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), service)
	assert.Implements(suite.T(), (*JWTServiceInterface)(nil), service)
}

func (suite *JWTServiceTestSuite) TestInitScenarios() {
	testCases := []struct {
		name           string
		setupFunc      func() (string, *rsa.PrivateKey)
		expectSuccess  bool
		expectedErrMsg string
	}{
		{
			name: "Success",
			setupFunc: func() (string, *rsa.PrivateKey) {
				return suite.testKeyPath, suite.testPrivateKey
			},
			expectSuccess:  true,
			expectedErrMsg: "",
		},
		{
			name: "GetPublicKeysError",
			setupFunc: func() (string, *rsa.PrivateKey) {
				return suite.testKeyPath, suite.testPrivateKey
			},
			expectSuccess:  false,
			expectedErrMsg: "failed to retrieve public key",
		},
		{
			name: "NoPublicKeyFound",
			setupFunc: func() (string, *rsa.PrivateKey) {
				return suite.testKeyPath, suite.testPrivateKey
			},
			expectSuccess:  false,
			expectedErrMsg: "no public key found",
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			_, privateKey := tc.setupFunc()

			cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(t)

			switch tc.name {
			case "GetPublicKeysError":
				cryptoMock.EXPECT().
					GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
					Return(nil, errors.New("provider unavailable"))
			case "NoPublicKeyFound":
				cryptoMock.EXPECT().
					GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
					Return([]providers.PublicKeyInfo{}, nil)
			default:
				cryptoMock.EXPECT().
					GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
					Return([]providers.PublicKeyInfo{
						{
							KeyID:      "test-kid",
							Algorithm:  string(cryptolib.AlgorithmRS256),
							PublicKey:  &privateKey.PublicKey,
							Thumbprint: "test-kid",
						},
					}, nil)
				cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return(testSupportedSigningAlgs)
			}

			cfg := joseconfig.Config{PreferredKeyID: "test-kid"}
			service, err := Initialize(cryptoMock, cfg, httpservice.Initialize(true), httpservice.Initialize(false))

			if tc.expectSuccess {
				assert.NoError(t, err)
				assert.NotNil(t, service)
			} else {
				assert.Error(t, err)
				if tc.expectedErrMsg != "" {
					assert.Contains(t, err.Error(), tc.expectedErrMsg)
				}
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestGenerateJWTScenarios() {
	testCases := []struct {
		name               string
		sub                string
		iss                string
		validity           int64
		claims             map[string]interface{}
		setupMock          func() func() // Returns cleanup function
		setupService       func() *jwtService
		expectError        bool
		errorCode          string
		validateSuccess    func(t *testing.T, token string, iat int64)
		useDefaultValidity bool
	}{
		{
			name:     "AudAsString",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims: map[string]interface{}{
				"aud":   testAudience,
				"name":  "John Doe",
				"email": "john@example.com",
			},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				assert.Len(t, parts, 3)

				headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
				assert.NoError(t, err)

				var header map[string]string
				err = json.Unmarshal(headerBytes, &header)
				assert.NoError(t, err)

				assert.Equal(t, "RS256", header["alg"])
				assert.Equal(t, "JWT", header["typ"])
				assert.Equal(t, "test-kid", header["kid"])

				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				assert.Equal(t, "test-subject", payload["sub"])
				assert.Equal(t, testAudience, payload["aud"])
				assert.Equal(t, testIssuer, payload["iss"])
				assert.NotEmpty(t, payload["jti"])

				// Check claims
				assert.Equal(t, "John Doe", payload["name"])
				assert.Equal(t, "john@example.com", payload["email"])

				assert.True(t, payload["exp"].(float64) > float64(time.Now().Unix()))
				assert.True(t, payload["exp"].(float64) <= float64(time.Now().Unix()+3600+5))
			},
		},
		{
			name:     "AudAsSlice",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims: map[string]interface{}{
				"aud": []string{testAudience, "second-audience"},
			},
			setupMock:    func() func() { return func() {} },
			setupService: func() *jwtService { return suite.jwtService },
			expectError:  false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				auds, ok := payload["aud"].([]interface{})
				assert.True(t, ok)
				assert.Len(t, auds, 2)
				assert.Equal(t, testAudience, auds[0])
				assert.Equal(t, "second-audience", auds[1])
			},
		},
		{
			name:     "DefaultClaimConflictOverwritten",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims: map[string]interface{}{
				"aud":    testAudience,
				"sub":    "claim-subject",
				"iss":    "claim-issuer",
				"exp":    int64(123),
				"iat":    int64(123),
				"nbf":    int64(123),
				"jti":    "claim-jti",
				"custom": "value",
			},
			setupMock:    func() func() { return func() {} },
			setupService: func() *jwtService { return suite.jwtService },
			expectError:  false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				assert.Equal(t, "test-subject", payload["sub"])
				assert.Equal(t, testIssuer, payload["iss"])
				assert.NotEqual(t, "claim-jti", payload["jti"])
				assert.NotEmpty(t, payload["jti"])
				assert.NotEqual(t, float64(123), payload["exp"])
				assert.NotEqual(t, float64(123), payload["iat"])
				assert.NotEqual(t, float64(123), payload["nbf"])
				assert.True(t, payload["exp"].(float64) > float64(time.Now().Unix()))
				assert.Equal(t, "value", payload["custom"])
			},
		},
		{
			name:     "MissingAud",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims:   map[string]interface{}{"name": "no-aud"},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: true,
			errorCode:   "SSE-5000",
		},
		{
			name:     "WrongTypeAud",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims:   map[string]interface{}{"aud": 12345},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: true,
			errorCode:   "SSE-5000",
		},
		{
			name:     "DefaultValidity",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 0, // Should use default
			claims:   map[string]interface{}{"aud": testAudience},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError:        false,
			useDefaultValidity: true,
		},
		{
			name:     "DefaultIssuer",
			sub:      "test-subject",
			iss:      "", // Should use default
			validity: 3600,
			claims:   map[string]interface{}{"aud": testAudience},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: false,
		},
		{
			name:      "NilCryptoProvider",
			sub:       "sub",
			iss:       "iss",
			validity:  3600,
			claims:    map[string]interface{}{"aud": "aud"},
			setupMock: func() func() { return func() {} },
			setupService: func() *jwtService {
				return &jwtService{
					cryptoProvider: nil,
					logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
				}
			},
			expectError: true,
			errorCode:   "SSE-5000",
		},
		{
			name:     "SigningError",
			sub:      "sub",
			iss:      "iss",
			validity: 3600,
			claims:   map[string]interface{}{"aud": "aud"},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
				cryptoMock.EXPECT().Sign(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(nil, errors.New("signing failed"))
				return &jwtService{
					cryptoProvider: cryptoMock,
					keyRef:         providers.KeyRef{KeyID: "test-kid"},
					logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
				}
			},
			expectError: true,
		},
		{
			name:     "LongValidityPeriod",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 86400, // 24 hours
			claims:   map[string]interface{}{"aud": testAudience},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				exp := int64(payload["exp"].(float64))
				assert.True(t, exp-iat >= 86400-5) // Allow 5 second tolerance
			},
		},
		{
			name:     "ComplexClaims",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims: map[string]interface{}{
				"aud":    testAudience,
				"roles":  []string{"admin", "user"},
				"nested": map[string]interface{}{"key": "value"},
				"number": 42,
				"bool":   true,
			},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				roles := payload["roles"].([]interface{})
				assert.Len(t, roles, 2)
				assert.Equal(t, "admin", roles[0])
				assert.Equal(t, "user", roles[1])

				nested := payload["nested"].(map[string]interface{})
				assert.Equal(t, "value", nested["key"])

				assert.Equal(t, float64(42), payload["number"])
				assert.Equal(t, true, payload["bool"])
			},
		},
		{
			name:     "EmptySubject",
			sub:      "",
			iss:      testIssuer,
			validity: 3600,
			claims:   map[string]interface{}{"aud": testAudience},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				_, hasSub := payload["sub"]
				assert.False(t, hasSub, "sub claim should be omitted when the subject is empty")
			},
		},
		{
			name:     "SpecialCharactersInClaims",
			sub:      "test-subject",
			iss:      testIssuer,
			validity: 3600,
			claims: map[string]interface{}{
				"aud":   testAudience,
				"email": "test+special@example.com",
				"name":  "Test User / Admin",
			},
			setupMock: func() func() {
				return func() {}
			},
			setupService: func() *jwtService {
				return suite.jwtService
			},
			expectError: false,
			validateSuccess: func(t *testing.T, token string, iat int64) {
				parts := strings.Split(token, ".")
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				assert.Equal(t, "test+special@example.com", payload["email"])
				assert.Equal(t, "Test User / Admin", payload["name"])
			},
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			cleanup := tc.setupMock()
			defer cleanup() // Ensure cleanup runs regardless of test outcome

			jwtService := tc.setupService()

			token, iat, err := jwtService.GenerateJWT(
				context.Background(), tc.sub, tc.iss, tc.validity, tc.claims, TokenTypeJWT, "")

			if tc.expectError {
				assert.NotNil(t, err)
				if tc.errorCode != "" {
					assert.Equal(t, tc.errorCode, err.Code)
				}
				assert.Empty(t, token)
				assert.Equal(t, int64(0), iat)
				return
			}

			assert.Nil(t, err)
			assert.NotEmpty(t, token)
			assert.True(t, iat > 0)

			parts := strings.Split(token, ".")
			assert.Len(t, parts, 3)

			if tc.validateSuccess != nil {
				tc.validateSuccess(t, token, iat)
			}

			if tc.useDefaultValidity {
				payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
				assert.NoError(t, err)

				var payload map[string]interface{}
				err = json.Unmarshal(payloadBytes, &payload)
				assert.NoError(t, err)

				now := time.Now().Unix()
				assert.True(t, payload["exp"].(float64) >= float64(now+3600-5))
				assert.True(t, payload["exp"].(float64) <= float64(now+3600+5))
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWT() {
	testCases := []struct {
		name          string
		setupFunc     func() (string, string, string)
		expectError   bool
		expectedError tidcommon.ServiceError
	}{
		{
			name: "ValidJWT",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, aud, iss
			},
			expectError: false,
		},
		{
			name: "ValidJWTWithEmptyExpectedAudience",
			setupFunc: func() (string, string, string) {
				iss := testIssuer
				token := suite.createBasicJWT("any-audience", iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, "", iss
			},
			expectError: false,
		},
		{
			name: "ValidJWTWithEmptyExpectedIssuer",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				token := suite.createBasicJWT(aud, "any-issuer",
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, aud, ""
			},
			expectError: false,
		},
		{
			name: "InvalidJWTFormat",
			setupFunc: func() (string, string, string) {
				return suite.createMalformedJWT(), testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "InvalidSignature",
			setupFunc: func() (string, string, string) {
				token := suite.createBasicJWT(testAud, testIss, time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				parts := strings.Split(token, ".")
				if len(parts) == 3 {
					token = parts[0] + "." + parts[1] + ".invalidSignature123"
				}
				return token, testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "ExpiredToken",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				expiredTime := time.Now().Add(-time.Hour).Unix()
				token := suite.createBasicJWT(aud, iss,
					expiredTime, time.Now().Add(-2*time.Hour).Unix())
				return token, aud, iss
			},
			expectError:   true,
			expectedError: ErrorTokenExpired,
		},
		{
			name: "TokenNotValidYet",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				futureTime := time.Now().Add(time.Hour).Unix()
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(2*time.Hour).Unix(), futureTime)
				return token, aud, iss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidAudience",
			setupFunc: func() (string, string, string) {
				aud := wrongAudience
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, expectedAudience, iss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidIssuer",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := wrongIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, aud, expectedIssuer
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "PublicKeyNotAvailable",
			setupFunc: func() (string, string, string) {
				token := suite.createBasicJWT(testAudience, testIssuer,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, testAudience, testIssuer
			},
			expectError:   true,
			expectedError: tidcommon.InternalServerError,
		},
		{
			name: "BothAudienceAndIssuerEmpty",
			setupFunc: func() (string, string, string) {
				token := suite.createBasicJWT("any-aud", "any-iss",
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, "", ""
			},
			expectError: false,
		},
		{
			name: "TokenExpiringInOneSecond",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Second).Unix(), time.Now().Unix())
				return token, aud, iss
			},
			expectError: false,
		},
		{
			name: "TokenValidFromOneSecondAgo",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Add(-time.Second).Unix())
				return token, aud, iss
			},
			expectError: false,
		},
		{
			name: "EmptyToken",
			setupFunc: func() (string, string, string) {
				return "", testAudience, testIssuer
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "TokenWithOnlyTwoParts",
			setupFunc: func() (string, string, string) {
				return "header.payload", testAudience, testIssuer
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			token, expectedAud, expectedIss := tc.setupFunc()

			jwtSvc := suite.jwtService
			if tc.name == "PublicKeyNotAvailable" {
				jwtSvc = &jwtService{
					cryptoProvider: nil,
					logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
				}
			}

			err := jwtSvc.VerifyJWT(context.Background(), token, expectedAud, expectedIss)

			if tc.expectError {
				assert.NotNil(t, err)
				assert.Equal(t, tc.expectedError, *err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTWithPublicKey() {
	testCases := []struct {
		name          string
		setupFunc     func() (string, crypto.PublicKey, string, string)
		expectError   bool
		expectedError tidcommon.ServiceError
	}{
		{
			name: "ValidJWT",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				aud := testAudience
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, &suite.testPrivateKey.PublicKey, aud, iss
			},
			expectError: false,
		},
		{
			name: "ValidJWTWithEmptyExpectedAudience",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				iss := testIssuer
				token := suite.createBasicJWT("any-audience", iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, &suite.testPrivateKey.PublicKey, "", iss
			},
			expectError: false,
		},
		{
			name: "ValidJWTWithEmptyExpectedIssuer",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				aud := testAudience
				token := suite.createBasicJWT(aud, "any-issuer",
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, &suite.testPrivateKey.PublicKey, aud, ""
			},
			expectError: false,
		},
		{
			name: "InvalidJWTFormat",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				return suite.createMalformedJWT(), &suite.testPrivateKey.PublicKey, testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidSignature",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				token := suite.createBasicJWT(testAud, testIss, time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				parts := strings.Split(token, ".")
				if len(parts) == 3 {
					token = parts[0] + "." + parts[1] + ".invalidSignature123"
				}
				return token, &suite.testPrivateKey.PublicKey, testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "ExpiredToken",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				aud := testAudience
				iss := testIssuer
				expiredTime := time.Now().Add(-time.Hour).Unix()
				token := suite.createBasicJWT(aud, iss,
					expiredTime, time.Now().Add(-2*time.Hour).Unix())
				return token, &suite.testPrivateKey.PublicKey, aud, iss
			},
			expectError:   true,
			expectedError: ErrorTokenExpired,
		},
		{
			name: "TokenNotValidYet",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				aud := testAudience
				iss := testIssuer
				futureTime := time.Now().Add(time.Hour).Unix()
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(2*time.Hour).Unix(), futureTime)
				return token, &suite.testPrivateKey.PublicKey, aud, iss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidAudience",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				aud := "wrong-audience"
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, &suite.testPrivateKey.PublicKey, "expected-audience", iss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidIssuer",
			setupFunc: func() (string, crypto.PublicKey, string, string) {
				aud := testAudience
				iss := "wrong-issuer"
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())
				return token, &suite.testPrivateKey.PublicKey, aud, "expected-issuer"
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			token, pubKey, expectedAud, expectedIss := tc.setupFunc()

			err := suite.jwtService.VerifyJWTWithPublicKey(
				context.Background(),
				token,
				providers.KeyRef{PublicKey: pubKey},
				expectedAud,
				expectedIss)

			if tc.expectError {
				assert.NotNil(t, err)
				assert.Equal(t, tc.expectedError, *err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTWithJWKS() {
	testCases := []struct {
		name          string
		setupFunc     func() (string, string, string, string)
		expectError   bool
		expectedError tidcommon.ServiceError
	}{
		{
			name: "ValidJWTWithJWKS",
			setupFunc: func() (string, string, string, string) {
				aud := testAudience
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, aud, iss
			},
			expectError: false,
		},
		{
			name: "ValidJWTWithEmptyExpectedClaims",
			setupFunc: func() (string, string, string, string) {
				token := suite.createBasicJWT("any-aud", "any-iss",
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, "", "" // Empty expected aud and iss
			},
			expectError: false,
		},
		{
			name: "InvalidJWTFormat",
			setupFunc: func() (string, string, string, string) {
				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return suite.createMalformedJWT(), mockServer.URL, testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidSignatureWithJWKS",
			setupFunc: func() (string, string, string, string) {
				// Create a valid token first, then invalidate the signature
				token := suite.createBasicJWT(testAud, testIss, time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				// Replace signature to make it invalid
				parts := strings.Split(token, ".")
				if len(parts) == 3 {
					token = parts[0] + "." + parts[1] + ".invalidSignature123"
				}

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "ExpiredTokenWithJWKS",
			setupFunc: func() (string, string, string, string) {
				aud := testAudience
				iss := testIssuer
				expiredTime := time.Now().Add(-time.Hour).Unix() // Expired 1 hour ago
				token := suite.createBasicJWT(aud, iss,
					expiredTime, time.Now().Add(-2*time.Hour).Unix())

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, aud, iss
			},
			expectError:   true,
			expectedError: ErrorTokenExpired,
		},
		{
			name: "TokenNotValidYetWithJWKS",
			setupFunc: func() (string, string, string, string) {
				aud := testAudience
				iss := testIssuer
				futureTime := time.Now().Add(time.Hour).Unix() // Valid 1 hour from now
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(2*time.Hour).Unix(), futureTime)

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, aud, iss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidAudienceWithJWKS",
			setupFunc: func() (string, string, string, string) {
				aud := "wrong-audience"
				iss := testIssuer
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, "expected-audience", iss
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidIssuerWithJWKS",
			setupFunc: func() (string, string, string, string) {
				aud := testAudience
				iss := "wrong-issuer"
				token := suite.createBasicJWT(aud, iss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				mockServer := suite.mockJWKSServer()
				suite.T().Cleanup(mockServer.Close)

				return token, mockServer.URL, aud, "expected-issuer"
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "JWKSNetworkError",
			setupFunc: func() (string, string, string, string) {
				token := suite.createBasicJWT(testAud, testIss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				return token, "http://localhost:99999/invalid", testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "JWKSHTTPError",
			setupFunc: func() (string, string, string, string) {
				token := suite.createBasicJWT(testAud, testIss,
					time.Now().Add(time.Hour).Unix(), time.Now().Unix())

				// Create a server that returns 404
				errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusNotFound)
				}))
				suite.T().Cleanup(errorServer.Close)

				return token, errorServer.URL, testAud, testIss
			},
			expectError:   true,
			expectedError: ErrorInvalidTokenSignature,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			token, jwksURL, expectedAud, expectedIss := tc.setupFunc()

			err := suite.jwtService.VerifyJWTWithJWKS(context.Background(), token, jwksURL, expectedAud, expectedIss)

			if tc.expectError {
				assert.NotNil(t, err)
				assert.Equal(t, tc.expectedError, *err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTClaimsEdgeCases() {
	testCases := []struct {
		name          string
		setupFunc     func(t *testing.T) string
		expectedAud   string
		expectedIss   string
		expectError   bool
		expectedError tidcommon.ServiceError
	}{
		{
			name: "MissingExpClaim",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": testAudience,
					"iss": testIssuer,
					"iat": time.Now().Unix(),
					"nbf": time.Now().Unix(),
					// Missing exp claim
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "MissingNbfClaim",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": testAudience,
					"iss": testIssuer,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
					// Missing nbf claim
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud: testAudience,
			expectedIss: testIssuer,
			expectError: false,
		},
		{
			name: "AudClaimAsArrayContainingExpected",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": []interface{}{testAudience, "https://example.auth0.com/userinfo"},
					"iss": testIssuer,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud: testAudience,
			expectedIss: testIssuer,
			expectError: false,
		},
		{
			name: "AudClaimAsArrayWithoutExpected",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": []interface{}{"https://other.example.com", "https://example.auth0.com/userinfo"},
					"iss": testIssuer,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "MissingAudClaim",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"iss": testIssuer,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
					"nbf": time.Now().Unix(),
					// Missing aud claim
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "MissingIssClaim",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": testAudience,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
					"nbf": time.Now().Unix(),
					// Missing iss claim
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidExpClaimType",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": testAudience,
					"iss": testIssuer,
					"exp": "invalid-exp-type", // Wrong type
					"iat": time.Now().Unix(),
					"nbf": time.Now().Unix(),
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidNbfClaimType",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": testAudience,
					"iss": testIssuer,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
					"nbf": "invalid-nbf-type", // Wrong type
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidAudClaimType",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": 12345, // Wrong type
					"iss": testIssuer,
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
					"nbf": time.Now().Unix(),
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "InvalidIssClaimType",
			setupFunc: func(t *testing.T) string {
				payload := map[string]interface{}{
					"sub": "test-subject",
					"aud": testAudience,
					"iss": 12345, // Wrong type
					"exp": time.Now().Add(time.Hour).Unix(),
					"iat": time.Now().Unix(),
					"nbf": time.Now().Unix(),
				}
				return suite.createJWTWithCustomPayload(t, payload)
			},
			expectedAud:   testAudience,
			expectedIss:   testIssuer,
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			token := tc.setupFunc(t)
			publicKey := &suite.testPrivateKey.PublicKey

			err := suite.jwtService.VerifyJWTWithPublicKey(
				context.Background(),
				token,
				providers.KeyRef{PublicKey: publicKey},
				tc.expectedAud,
				tc.expectedIss)

			if tc.expectError {
				assert.NotNil(t, err)
				assert.Equal(t, tc.expectedError, *err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignature() {
	testCases := []struct {
		name        string
		setupFunc   func() string
		setupSvc    func() *jwtService
		expectError bool
	}{
		{
			name: "ValidToken",
			setupFunc: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			setupSvc:    func() *jwtService { return suite.jwtService },
			expectError: false,
		},
		{
			name: "InvalidToken",
			setupFunc: func() string {
				return "invalid.token"
			},
			setupSvc:    func() *jwtService { return suite.jwtService },
			expectError: true,
		},
		{
			name: "TamperedToken",
			setupFunc: func() string {
				parts := make([]string, 0, 3)
				for _, part := range []string{"header", "payload", "signature"} {
					jsonData, _ := json.Marshal(map[string]string{"tampered": part})
					parts = append(parts, base64.RawURLEncoding.EncodeToString(jsonData))
				}
				return parts[0] + "." + parts[1] + "." + parts[2]
			},
			setupSvc:    func() *jwtService { return suite.jwtService },
			expectError: true,
		},
		{
			name: "NilCryptoProvider",
			setupFunc: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			setupSvc: func() *jwtService {
				return &jwtService{
					cryptoProvider: nil,
					logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
				}
			},
			expectError: true,
		},
		{
			name: "NoMatchingKey",
			setupFunc: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			setupSvc: func() *jwtService {
				cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
				cryptoMock.EXPECT().
					Verify(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(fmt.Errorf("%w: kid=unknown", providers.ErrKeyNotFound))
				return &jwtService{
					cryptoProvider: cryptoMock,
					jwsAlg:         string(jws.RS256),
					kid:            "test-kid",
					logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
				}
			},
			expectError: true,
		},
		{
			name: "UnsupportedAlgorithm",
			setupFunc: func() string {
				// Craft a token with an unsupported alg header
				header := map[string]interface{}{"alg": "none", "typ": "JWT", "kid": "test-kid"}
				headerJSON, _ := json.Marshal(header)
				payload := map[string]interface{}{"sub": "test"}
				payloadJSON, _ := json.Marshal(payload)
				h := base64.RawURLEncoding.EncodeToString(headerJSON)
				p := base64.RawURLEncoding.EncodeToString(payloadJSON)
				sig := base64.RawURLEncoding.EncodeToString([]byte("fakesig"))
				return h + "." + p + "." + sig
			},
			setupSvc:    func() *jwtService { return suite.jwtService },
			expectError: true,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			token := tc.setupFunc()
			jwtSvc := tc.setupSvc()

			err := jwtSvc.VerifyJWTSignature(context.Background(), token)
			if tc.expectError {
				assert.NotNil(t, err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithPublicKey() {
	validToken, _, err := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	assert.Nil(suite.T(), err)

	wrongKey, _ := rsa.GenerateKey(rand.Reader, 2048)

	parts := make([]string, 0, 3)
	for _, part := range []string{"header", "payload", "signature"} {
		jsonData, _ := json.Marshal(map[string]string{"tampered": part})
		parts = append(parts, base64.RawURLEncoding.EncodeToString(jsonData))
	}
	tamperedToken := parts[0] + "." + parts[1] + "." + parts[2]

	testCases := []struct {
		name        string
		token       string
		publicKey   crypto.PublicKey
		expectError bool
	}{
		{"ValidToken", validToken, &suite.testPrivateKey.PublicKey, false},
		{"WrongKey", validToken, &wrongKey.PublicKey, true},
		{"InvalidToken", "invalid.token", &suite.testPrivateKey.PublicKey, true},
		{"TamperedToken", tamperedToken, &suite.testPrivateKey.PublicKey, true},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			err := suite.jwtService.VerifyJWTSignatureWithPublicKey(context.Background(), tc.token,
				providers.KeyRef{PublicKey: tc.publicKey})
			if tc.expectError {
				assert.NotNil(t, err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestGenerateJWTAtStampsTheGivenTime() {
	token, iat, svcErr := suite.jwtService.GenerateJWTAt(context.Background(), "test-subject", testIssuer,
		time.Unix(1_700_000_000, 600_000_000), 300, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	require.Nil(suite.T(), svcErr)

	payloadJSON, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	require.NoError(suite.T(), err)
	var payload map[string]interface{}
	require.NoError(suite.T(), json.Unmarshal(payloadJSON, &payload))
	assert.Equal(suite.T(), int64(1_700_000_000), iat)
	assert.Equal(suite.T(), float64(1_700_000_000), payload["iat"])
	assert.Equal(suite.T(), float64(1_700_000_000), payload["nbf"])
	assert.Equal(suite.T(), float64(1_700_000_300), payload["exp"])
}

// TestGenerateJWTKeyLookupFailure covers the signing path when the configured keys cannot be read,
// which is a server fault rather than an unusable client algorithm.
func (suite *JWTServiceTestSuite) TestGenerateJWTKeyLookupFailure() {
	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{Algorithm: string(jws.ES256)}).
		Return(nil, errors.New("keystore unavailable")).Once()

	jwtSvc := &jwtService{
		cryptoProvider: cryptoMock,
		cfg:            joseconfig.Config{Issuer: testIssuer, ValidityPeriod: 3600},
		keyRef:         providers.KeyRef{KeyID: "test-kid"},
		jwsAlg:         string(jws.RS256),
		kid:            "test-kid",
		logger:         log.GetLogger(),
	}

	_, _, svcErr := jwtSvc.GenerateJWT(context.Background(), "test-subject", testIssuer, 3600,
		map[string]interface{}{"aud": testAudience}, TokenTypeJWT, string(jws.ES256))

	require.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// TestGenerateJWTSelectsKeyForAlg verifies that a requested algorithm is signed with the
// configured key for that algorithm, and that the "kid" header identifies that key rather than
// the preferred key. A mismatched kid would produce a token no client could verify.
func (suite *JWTServiceTestSuite) TestGenerateJWTSelectsKeyForAlg() {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(suite.T(), err)

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{Algorithm: string(jws.ES256)}).
		Return([]providers.PublicKeyInfo{
			{
				KeyID:      "ecdsa-key",
				Algorithm:  string(jws.ES256),
				PublicKey:  &ecKey.PublicKey,
				Thumbprint: "ecdsa-thumbprint",
			},
		}, nil).Once()
	cryptoMock.EXPECT().
		Sign(mock.Anything, providers.KeyRef{KeyID: "ecdsa-key"}, string(jws.ES256), mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ providers.KeyRef, _ string, content []byte,
		) ([]byte, error) {
			return cryptolib.Generate(content, cryptolib.ECDSASHA256, ecKey)
		}).Once()

	jwtSvc := &jwtService{
		cryptoProvider: cryptoMock,
		cfg:            joseconfig.Config{Issuer: testIssuer, ValidityPeriod: 3600},
		keyRef:         providers.KeyRef{KeyID: "test-kid"},
		jwsAlg:         string(jws.RS256),
		kid:            "test-kid",
		logger:         log.GetLogger(),
	}

	token, _, svcErr := jwtSvc.GenerateJWT(context.Background(), "test-subject", testIssuer, 3600,
		map[string]interface{}{"aud": testAudience}, TokenTypeJWT, string(jws.ES256))
	require.Nil(suite.T(), svcErr)

	parts := strings.Split(token, ".")
	require.Len(suite.T(), parts, 3)
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	require.NoError(suite.T(), err)

	var header map[string]string
	require.NoError(suite.T(), json.Unmarshal(headerJSON, &header))
	assert.Equal(suite.T(), string(jws.ES256), header["alg"])
	assert.Equal(suite.T(), "ecdsa-thumbprint", header["kid"], "kid must identify the signing key")

	// The signature must verify against the EC key that produced it.
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(suite.T(), err)
	assert.NoError(suite.T(), cryptolib.Verify(
		[]byte(parts[0]+"."+parts[1]), sig, cryptolib.ECDSASHA256, &ecKey.PublicKey))
}

// TestGenerateJWTSelectsLowestKeyIDForAlg verifies that when several keys share the requested
// algorithm, the key with the lowest key ID signs, whatever order the provider returns them in.
func (suite *JWTServiceTestSuite) TestGenerateJWTSelectsLowestKeyIDForAlg() {
	keyA, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(suite.T(), err)
	keyB, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(suite.T(), err)

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{Algorithm: string(jws.ES256)}).
		Return([]providers.PublicKeyInfo{
			{KeyID: "ec-key-b", Algorithm: string(jws.ES256), PublicKey: &keyB.PublicKey, Thumbprint: "thumb-b"},
			{KeyID: "ec-key-a", Algorithm: string(jws.ES256), PublicKey: &keyA.PublicKey, Thumbprint: "thumb-a"},
		}, nil).Once()
	cryptoMock.EXPECT().
		Sign(mock.Anything, providers.KeyRef{KeyID: "ec-key-a"}, string(jws.ES256), mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ providers.KeyRef, _ string, content []byte,
		) ([]byte, error) {
			return cryptolib.Generate(content, cryptolib.ECDSASHA256, keyA)
		}).Once()

	jwtSvc := &jwtService{
		cryptoProvider: cryptoMock,
		cfg:            joseconfig.Config{Issuer: testIssuer, ValidityPeriod: 3600},
		keyRef:         providers.KeyRef{KeyID: "test-kid"},
		jwsAlg:         string(jws.RS256),
		kid:            "test-kid",
		logger:         log.GetLogger(),
	}

	token, _, svcErr := jwtSvc.GenerateJWT(context.Background(), "test-subject", testIssuer, 3600,
		map[string]interface{}{"aud": testAudience}, TokenTypeJWT, string(jws.ES256))
	require.Nil(suite.T(), svcErr)

	parts := strings.Split(token, ".")
	require.Len(suite.T(), parts, 3)
	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	require.NoError(suite.T(), err)
	var header map[string]string
	require.NoError(suite.T(), json.Unmarshal(headerJSON, &header))
	assert.Equal(suite.T(), "thumb-a", header["kid"])
}

// TestGenerateJWTUnsupportedAlgOverride covers algorithms with no configured signing key. The
// suite has only an RS256 key, so both values are unusable and must be rejected.
func (suite *JWTServiceTestSuite) TestGenerateJWTUnsupportedAlgOverride() {
	for _, alg := range []string{"ES256", "invalid"} {
		suite.T().Run(alg, func(t *testing.T) {
			_, _, err := suite.jwtService.GenerateJWT(context.Background(),
				"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, alg)
			require.NotNil(t, err)
			assert.Equal(t, ErrorUnsupportedJWSAlgorithm.Code, err.Code)
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureUnsupportedAlgFromProvider() {
	token, _, genErr := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	assert.Nil(suite.T(), genErr)

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		Verify(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(fmt.Errorf("%w: %q", providers.ErrUnsupportedAlgorithm, "none"))
	jwtSvc := &jwtService{
		cryptoProvider: cryptoMock,
		jwsAlg:         string(jws.RS256),
		kid:            "test-kid",
		logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
	}

	err := jwtSvc.VerifyJWTSignature(context.Background(), token)
	require.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorUnsupportedJWSAlgorithm.Code, err.Code)
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithPublicKeyUnsupportedAlg() {
	token := suite.createJWTWithCustomHeader(map[string]interface{}{
		"alg": "none",
		"typ": "JWT",
		"kid": "test-kid",
	})

	err := suite.jwtService.VerifyJWTSignatureWithPublicKey(context.Background(), token,
		providers.KeyRef{PublicKey: &suite.testPrivateKey.PublicKey})
	require.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorUnsupportedJWSAlgorithm.Code, err.Code)
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithPublicKeyKeyNotFound() {
	token := suite.createJWTWithCustomHeader(map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
		"kid": "test-kid",
	})

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		Verify(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(fmt.Errorf("%w: kid=%s", providers.ErrKeyNotFound, "test-kid"))
	jwtSvc := &jwtService{
		cryptoProvider: cryptoMock,
		jwsAlg:         string(jws.RS256),
		kid:            "test-kid",
		logger:         log.GetLogger().With(log.String(log.LoggerKeyComponentName, "JWTService")),
	}

	err := jwtSvc.VerifyJWTSignatureWithPublicKey(context.Background(), token,
		providers.KeyRef{PublicKey: &suite.testPrivateKey.PublicKey})
	require.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorNoMatchingJWKFound.Code, err.Code)
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKS() {
	token, _, err := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	assert.Nil(suite.T(), err)

	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	err = suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, testServer.URL)
	assert.Nil(suite.T(), err)
}

// A JWKS an administrator configures and a client's JWKS URI are fetched through the outbound guard,
// and one the deployment sets, such as the trusted issuer's, without it.
func (suite *JWTServiceTestSuite) TestVerifyJWTWithJWKS_GuardsOnlyConfiguredJWKS() {
	token, _, err := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	suite.Require().Nil(err)
	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	guarded := &jwtService{
		cryptoProvider:    suite.jwtService.cryptoProvider,
		cfg:               suite.jwtService.cfg,
		keyRef:            suite.jwtService.keyRef,
		jwsAlg:            suite.jwtService.jwsAlg,
		kid:               suite.jwtService.kid,
		logger:            suite.jwtService.logger,
		httpClient:        httpservice.Initialize(false).NewHTTPClient(10 * time.Second),
		clientHTTPClient:  httpservice.Initialize(false).NewHTTPClient(10 * time.Second),
		trustedHTTPClient: httpservice.Initialize(false).NewUnguardedHTTPClient(10 * time.Second),
	}

	// httptest binds to 127.0.0.1, which the guard refuses.
	assert.NotNil(suite.T(), guarded.VerifyJWTWithJWKS(context.Background(), token, testServer.URL,
		testAudience, testIssuer))
	assert.NotNil(suite.T(), guarded.VerifyJWTWithClientJWKS(context.Background(), token, testServer.URL,
		testAudience, testIssuer))
	assert.NotNil(suite.T(), guarded.VerifyJWTSignatureWithJWKS(context.Background(), token, testServer.URL))
	assert.Nil(suite.T(), guarded.VerifyJWTWithTrustedJWKS(context.Background(), token, testServer.URL,
		testAudience, testIssuer))
}

// A client's JWKS URI is always fetched through the guard, even where the deployment allows
// administrator-configured destinations on private addresses.
func (suite *JWTServiceTestSuite) TestVerifyJWTWithClientJWKS_RefusesPrivateAddresses() {
	token, _, err := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	suite.Require().Nil(err)
	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	// The administrator-configured client allows private addresses in this suite, the client one never.
	assert.Nil(suite.T(), suite.jwtService.VerifyJWTWithJWKS(context.Background(), token, testServer.URL,
		testAudience, testIssuer))
	assert.NotNil(suite.T(), suite.jwtService.VerifyJWTWithClientJWKS(context.Background(), token,
		testServer.URL, testAudience, testIssuer))
}

// The JWKS cache is keyed by the client as well as the URL, so a JWKS one client fetched is not served
// to a call that must fetch it through another, guarded client.
func (suite *JWTServiceTestSuite) TestJWKSCacheIsKeyedByClient() {
	suite.jwtService.cfg.JWKSCacheTTL = 300 * time.Second
	token, _, err := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	suite.Require().Nil(err)
	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	suite.Require().Nil(suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, testServer.URL))

	assert.NotNil(suite.T(), suite.jwtService.VerifyJWTWithClientJWKS(context.Background(), token,
		testServer.URL, testAudience, testIssuer))
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKSUsesCache() {
	// Verifies the in-process JWKS cache contract:
	//   1. First fetch for a given URL hits the network.
	//   2. Subsequent fetches for the same URL hit the cache and do NOT re-fetch.
	//   3. A different URL is keyed independently — fetching it does NOT consume the
	//      cached entry from another URL, and asking for the original URL again still
	//      returns its own cached value (one fetch each).
	//
	// Point 3 catches a buggy cache that stores or returns entries without keying by
	// URL — without it, a single shared `cached` slot would still pass points 1 and 2.
	//
	// The default SetupTest config has JWKSCacheTTL == 0, which would cause the cache to
	// expire instantly (Now().Before(Now()) == false). Inject a positive TTL here so the
	// cache actually retains entries.
	suite.jwtService.cfg.JWKSCacheTTL = 300 * time.Second

	jwksData := suite.createMockJWKSData()
	makeServer := func(counter *int32) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(counter, 1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			if _, writeErr := fmt.Fprintln(w, jwksData); writeErr != nil {
				suite.T().Errorf("Failed to write JWKS response: %v", writeErr)
			}
		}))
	}

	var fetchCountA, fetchCountB int32
	serverA := makeServer(&fetchCountA)
	defer serverA.Close()
	serverB := makeServer(&fetchCountB)
	defer serverB.Close()

	token, _, genErr := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	assert.Nil(suite.T(), genErr)

	// 1. First call against serverA — cache miss, one fetch.
	assert.Nil(suite.T(), suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, serverA.URL))
	assert.Equal(suite.T(), int32(1), atomic.LoadInt32(&fetchCountA),
		"first call to serverA should fetch JWKS once")
	assert.Equal(suite.T(), int32(0), atomic.LoadInt32(&fetchCountB),
		"serverB should not have been touched yet")

	// 2. Second call against serverA — cache hit, no additional fetch.
	assert.Nil(suite.T(), suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, serverA.URL))
	assert.Equal(suite.T(), int32(1), atomic.LoadInt32(&fetchCountA),
		"second call to serverA should hit the cache, not re-fetch")

	// 3a. First call against serverB — must miss the cache (different URL key) and
	//     fetch independently. A buggy cache that returns any entry would skip this
	//     fetch and the count would stay at 0.
	assert.Nil(suite.T(), suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, serverB.URL))
	assert.Equal(suite.T(), int32(1), atomic.LoadInt32(&fetchCountB),
		"first call to serverB should fetch independently (cache is keyed by URL)")
	assert.Equal(suite.T(), int32(1), atomic.LoadInt32(&fetchCountA),
		"fetching serverB must not provoke a re-fetch of serverA")

	// 3b. Going back to serverA must STILL be a cache hit — the serverB fetch must
	//     not have evicted or overwritten serverA's cache entry.
	assert.Nil(suite.T(), suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, serverA.URL))
	assert.Equal(suite.T(), int32(1), atomic.LoadInt32(&fetchCountA),
		"serverA's cache entry must survive an unrelated fetch of serverB")
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKSInvalidToken() {
	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	testCases := []struct {
		name  string
		token string
	}{
		{"EmptyToken", ""},
		{"MalformedToken", "not.valid.jwt"},
		{"InvalidFormat", "header.payload"},                 // Missing signature part
		{"CorruptedHeader", "aGVhZGVyCg.payload.signature"}, // Non-decodable header
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			err := suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), tc.token, testServer.URL)
			assert.NotNil(t, err)
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKSKeyIDNotFound() {
	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	nonExistentKidJWT := suite.createJWTWithCustomHeader(map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
		"kid": "non-existent-key-id",
	})

	err := suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), nonExistentKidJWT, testServer.URL)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorNoMatchingJWKFound, *err)
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKSNoKeyID() {
	testServer := suite.mockJWKSServer()
	defer testServer.Close()

	noKidJWT := suite.createJWTWithCustomHeader(map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
		// No kid field
	})

	err := suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), noKidJWT, testServer.URL)
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorDecodingJWTHeader, *err)
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKSHTTPErrors() {
	testCases := []struct {
		name          string
		setupServer   func() *httptest.Server
		setupToken    func() string
		expectedError tidcommon.ServiceError
	}{
		{
			name: "HTTPError404",
			setupServer: func() *httptest.Server {
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusNotFound)
				}))
			},
			setupToken: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			expectedError: ErrorFailedToGetJWKS,
		},
		{
			name: "InvalidJSONResponse",
			setupServer: func() *httptest.Server {
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					if _, err := w.Write([]byte("invalid json")); err != nil {
						suite.T().Errorf("Failed to write response: %v", err)
					}
				}))
			},
			setupToken: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			expectedError: ErrorFailedToParseJWKS,
		},
		{
			name: "JWKSWithoutMatchingKid",
			setupServer: func() *httptest.Server {
				// Create JWKS with different kid
				jwks := map[string]interface{}{
					"keys": []interface{}{
						map[string]interface{}{
							"kty": "RSA",
							"kid": "different-kid",
							"n":   "some-n",
							"e":   "AQAB",
						},
					},
				}
				jwksData, _ := json.Marshal(jwks)
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					if _, err := w.Write(jwksData); err != nil {
						suite.T().Errorf("Failed to write response: %v", err)
					}
				}))
			},
			setupToken: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			expectedError: ErrorNoMatchingJWKFound,
		},
		{
			name: "InvalidJWKFormat",
			setupServer: func() *httptest.Server {
				// Create JWKS with invalid JWK (missing n and e)
				jwks := map[string]interface{}{
					"keys": []interface{}{
						map[string]interface{}{
							"kty": "RSA",
							"kid": "test-kid",
							// Missing n and e
						},
					},
				}
				jwksData, _ := json.Marshal(jwks)
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusOK)
					if _, err := w.Write(jwksData); err != nil {
						suite.T().Errorf("Failed to write response: %v", err)
					}
				}))
			},
			setupToken: func() string {
				token, _, err := suite.jwtService.GenerateJWT(context.Background(),
					"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
				assert.Nil(suite.T(), err)
				return token
			},
			// JWK parsing is now performed by the crypto provider at signature-verification
			// time rather than eagerly when the JWKS is fetched, so a malformed JWK surfaces
			// as a signature verification failure.
			expectedError: ErrorInvalidTokenSignature,
		},
		{
			name: "InvalidTokenSignature",
			setupServer: func() *httptest.Server {
				return suite.mockJWKSServer()
			},
			setupToken: func() string {
				// Create a token with wrong signature
				token := suite.createJWTWithCustomHeader(map[string]interface{}{
					"alg": "RS256",
					"typ": "JWT",
					"kid": "test-kid",
				})
				// Modify the last part (signature) to make it invalid
				parts := strings.Split(token, ".")
				parts[2] = "invalid-signature"
				return strings.Join(parts, ".")
			},
			expectedError: ErrorInvalidTokenSignature,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			testServer := tc.setupServer()
			defer testServer.Close()

			token := tc.setupToken()

			err := suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, testServer.URL)
			assert.NotNil(t, err)
			assert.Equal(t, tc.expectedError, *err)
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithJWKSNetworkError() {
	// Test with invalid URL to trigger network error
	token, _, err := suite.jwtService.GenerateJWT(context.Background(),
		"test-subject", testIssuer, 3600, map[string]interface{}{"aud": testAudience}, TokenTypeJWT, "")
	assert.Nil(suite.T(), err)

	err = suite.jwtService.VerifyJWTSignatureWithJWKS(context.Background(), token, "http://localhost:99999/invalid")
	assert.NotNil(suite.T(), err)
	assert.Equal(suite.T(), ErrorFailedToGetJWKS, *err)
}

// Helper method to create a JWT with a custom header
func (suite *JWTServiceTestSuite) createJWTWithCustomHeader(header map[string]interface{}) string {
	// Create payload
	payload := map[string]interface{}{
		"sub":  "1234567890",
		"name": "Test User",
		"iat":  time.Now().Unix(),
		"exp":  time.Now().Add(time.Hour).Unix(),
	}

	headerJSON, _ := json.Marshal(header)
	payloadJSON, _ := json.Marshal(payload)

	// Encode header and payload
	headerBase64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadBase64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	// Create signature input
	signingInput := headerBase64 + "." + payloadBase64

	// Sign
	signature, err := cryptolib.Generate([]byte(signingInput), cryptolib.RSASHA256, suite.testPrivateKey)
	if err != nil {
		suite.T().Fatalf("Failed to sign JWT for signing input %q: %v", signingInput, err)
	}

	// Encode signature
	signatureBase64 := base64.RawURLEncoding.EncodeToString(signature)

	// Create full JWT
	return headerBase64 + "." + payloadBase64 + "." + signatureBase64
}

// Helper method to create mock JWKS data
func (suite *JWTServiceTestSuite) createMockJWKSData() string {
	n := base64.RawURLEncoding.EncodeToString(suite.testPrivateKey.PublicKey.N.Bytes())

	// Convert exponent to bytes
	eBytes := []byte{1, 0, 1} // 65537 in big-endian
	e := base64.RawURLEncoding.EncodeToString(eBytes)

	jwk := map[string]interface{}{
		"kty": "RSA",
		"n":   n,
		"e":   e,
		"kid": "test-kid",
		"use": "sig",
		"alg": "RS256",
	}

	jwks := map[string]interface{}{
		"keys": []interface{}{jwk},
	}

	jwksData, _ := json.Marshal(jwks)
	return string(jwksData)
}

// Helper method to mock a JWKS server
func (suite *JWTServiceTestSuite) mockJWKSServer() *httptest.Server {
	jwksData := suite.createMockJWKSData()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if _, err := fmt.Fprintln(w, jwksData); err != nil {
			suite.T().Errorf("Failed to write JWKS response: %v", err)
		}
	}))

	return server
}

// Helper method to create a JWT with custom claims and validity
func (suite *JWTServiceTestSuite) createJWTWithClaims(sub, aud, iss string, exp int64, nbf int64,
	customClaims map[string]interface{}) string {
	// Create payload
	payload := map[string]interface{}{
		"sub": sub,
		"aud": aud,
		"iss": iss,
		"exp": exp,
		"iat": time.Now().Unix(),
		"nbf": nbf,
		"jti": "test-jti-" + fmt.Sprintf("%d", time.Now().UnixNano()),
	}

	// Add custom claims if provided
	for k, v := range customClaims {
		payload[k] = v
	}

	// Create header
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
		"kid": "test-kid",
	}

	headerJSON, _ := json.Marshal(header)
	payloadJSON, _ := json.Marshal(payload)

	// Encode header and payload
	headerBase64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadBase64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	// Create signature input
	signingInput := headerBase64 + "." + payloadBase64

	// Sign
	signature, err := cryptolib.Generate([]byte(signingInput), cryptolib.RSASHA256, suite.testPrivateKey)
	if err != nil {
		suite.T().Fatalf("Failed to sign JWT for signing input %q: %v", signingInput, err)
	}

	// Encode signature
	signatureBase64 := base64.RawURLEncoding.EncodeToString(signature)

	// Create full JWT
	return headerBase64 + "." + payloadBase64 + "." + signatureBase64
}

// Helper method to create an invalid JWT (malformed)
func (suite *JWTServiceTestSuite) createMalformedJWT() string {
	return "invalid.jwt"
}

// Helper method to create a JWT with custom payload for testing edge cases
func (suite *JWTServiceTestSuite) createJWTWithCustomPayload(t *testing.T, payload map[string]interface{}) string {
	t.Helper()

	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
		"kid": "test-kid",
	}

	headerJSON, _ := json.Marshal(header)
	payloadJSON, _ := json.Marshal(payload)

	headerBase64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadBase64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	signingInput := headerBase64 + "." + payloadBase64
	signature, err := cryptolib.Generate([]byte(signingInput), cryptolib.RSASHA256, suite.testPrivateKey)
	if err != nil {
		t.Fatalf("Failed to sign JWT for signing input %q: %v", signingInput, err)
	}
	signatureBase64 := base64.RawURLEncoding.EncodeToString(signature)

	return headerBase64 + "." + payloadBase64 + "." + signatureBase64
}

// Helper method to create a JWT with basic claims for testing
func (suite *JWTServiceTestSuite) createBasicJWT(aud, iss string, exp int64, nbf int64) string {
	return suite.createJWTWithClaims("test-subject", aud, iss, exp, nbf, nil)
}

func (suite *JWTServiceTestSuite) TestInitWithECDSAKeys() {
	testCases := []struct {
		name            string
		curve           elliptic.Curve
		expectedAlg     jws.Algorithm
		expectedSignAlg cryptolib.SignAlgorithm
	}{
		{
			name:            "P256Key",
			curve:           elliptic.P256(),
			expectedAlg:     jws.ES256,
			expectedSignAlg: cryptolib.ECDSASHA256,
		},
		{
			name:            "P384Key",
			curve:           elliptic.P384(),
			expectedAlg:     jws.ES384,
			expectedSignAlg: cryptolib.ECDSASHA384,
		},
		{
			name:            "P521Key",
			curve:           elliptic.P521(),
			expectedAlg:     jws.ES512,
			expectedSignAlg: cryptolib.ECDSASHA512,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			ecKey, err := ecdsa.GenerateKey(tc.curve, rand.Reader)
			assert.NoError(t, err)

			alg := cryptolib.Algorithm(string(tc.expectedAlg))
			cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(t)
			cryptoMock.EXPECT().
				GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
				Return([]providers.PublicKeyInfo{{
					KeyID:      "test-kid",
					Algorithm:  string(alg),
					PublicKey:  &ecKey.PublicKey,
					Thumbprint: "test-kid",
				}}, nil)
			cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return(testSupportedSigningAlgs)
			cryptoMock.EXPECT().
				Sign(mock.Anything, providers.KeyRef{KeyID: "test-kid"}, string(tc.expectedAlg), mock.Anything).
				RunAndReturn(func(
					_ context.Context, _ providers.KeyRef, _ string, content []byte,
				) ([]byte, error) {
					return cryptolib.Generate(content, tc.expectedSignAlg, ecKey)
				}).Maybe()
			cryptoMock.EXPECT().
				Verify(
					mock.Anything, providers.KeyRef{KeyID: "test-kid"}, string(tc.expectedAlg),
					mock.Anything, mock.Anything,
				).
				RunAndReturn(func(
					_ context.Context, _ providers.KeyRef, _ string, content []byte, sig []byte,
				) error {
					return cryptolib.Verify(content, sig, tc.expectedSignAlg, &ecKey.PublicKey)
				}).Maybe()

			cfg := joseconfig.Config{PreferredKeyID: "test-kid"}
			service, err := Initialize(cryptoMock, cfg, httpservice.Initialize(true), httpservice.Initialize(false))

			assert.NoError(t, err)
			assert.NotNil(t, service)

			jwtSvc, ok := service.(*jwtService)
			assert.True(t, ok)
			assert.Equal(t, string(tc.expectedAlg), jwtSvc.jwsAlg)

			token, _, svcErr := service.GenerateJWT(context.Background(),
				"test-subject", "test-iss", 3600, map[string]interface{}{"aud": "test-aud"}, TokenTypeJWT, "")
			assert.Nil(t, svcErr)
			assert.NotEmpty(t, token)

			header, err := DecodeJWTHeader(token)
			assert.NoError(t, err)
			assert.Equal(t, string(tc.expectedAlg), header["alg"])

			svcErr = service.VerifyJWTSignature(context.Background(), token)
			assert.Nil(t, svcErr)
		})
	}
}

func (suite *JWTServiceTestSuite) TestInitWithEd25519Key() {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	assert.NoError(suite.T(), err)

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
		Return([]providers.PublicKeyInfo{{
			KeyID:      "test-kid",
			Algorithm:  string(cryptolib.AlgorithmEdDSA),
			PublicKey:  priv.Public(),
			Thumbprint: "test-kid",
		}}, nil)
	cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return(testSupportedSigningAlgs)
	cryptoMock.EXPECT().
		Sign(mock.Anything, providers.KeyRef{KeyID: "test-kid"}, string(jws.EdDSA), mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ providers.KeyRef, _ string, content []byte,
		) ([]byte, error) {
			return cryptolib.Generate(content, cryptolib.ED25519, priv)
		}).Maybe()
	cryptoMock.EXPECT().
		Verify(mock.Anything, providers.KeyRef{KeyID: "test-kid"}, string(jws.EdDSA), mock.Anything, mock.Anything).
		RunAndReturn(func(
			_ context.Context, _ providers.KeyRef, _ string, content []byte, sig []byte,
		) error {
			return cryptolib.Verify(content, sig, cryptolib.ED25519, priv.Public())
		}).Maybe()

	cfg := joseconfig.Config{PreferredKeyID: "test-kid"}
	service, err := Initialize(cryptoMock, cfg, httpservice.Initialize(true), httpservice.Initialize(false))
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), service)

	jwtSvc, ok := service.(*jwtService)
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), string(jws.EdDSA), jwtSvc.jwsAlg)

	token, _, svcErr := service.GenerateJWT(context.Background(),
		"test-subject", "test-iss", 3600, map[string]interface{}{"aud": "test-aud"}, TokenTypeJWT, "")
	assert.Nil(suite.T(), svcErr)
	assert.NotEmpty(suite.T(), token)

	header, err := DecodeJWTHeader(token)
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "EdDSA", header["alg"])

	svcErr = service.VerifyJWTSignature(context.Background(), token)
	assert.Nil(suite.T(), svcErr)
}

func (suite *JWTServiceTestSuite) TestInitWithECPrivateKeyFormat() {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	assert.NoError(suite.T(), err)

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
		Return([]providers.PublicKeyInfo{{
			KeyID:      "test-kid",
			Algorithm:  string(cryptolib.AlgorithmES256),
			PublicKey:  &ecKey.PublicKey,
			Thumbprint: "test-kid",
		}}, nil)
	cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return(testSupportedSigningAlgs)

	cfg := joseconfig.Config{PreferredKeyID: "test-kid"}
	service, err := Initialize(cryptoMock, cfg, httpservice.Initialize(true), httpservice.Initialize(false))

	assert.NoError(suite.T(), err)

	jwtSvc, ok := service.(*jwtService)
	assert.True(suite.T(), ok)
	assert.Equal(suite.T(), string(jws.ES256), jwtSvc.jwsAlg)
}

func (suite *JWTServiceTestSuite) TestInitWithUnsupportedECCurve() {
	ecKey, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	assert.NoError(suite.T(), err)

	cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	cryptoMock.EXPECT().
		GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: "test-kid"}).
		Return([]providers.PublicKeyInfo{{
			KeyID:      "test-kid",
			Algorithm:  string(cryptolib.Algorithm("EC-P224")),
			PublicKey:  &ecKey.PublicKey,
			Thumbprint: "test-kid",
		}}, nil)
	cryptoMock.EXPECT().GetSupportedSigningAlgorithms().Return(testSupportedSigningAlgs)

	cfg := joseconfig.Config{PreferredKeyID: "test-kid"}
	_, err = Initialize(cryptoMock, cfg, httpservice.Initialize(true), httpservice.Initialize(false))

	assert.Error(suite.T(), err)
	assert.Contains(suite.T(), err.Error(), "unsupported algorithm")
}

func (suite *JWTServiceTestSuite) TestVerifyJWTSignatureWithPublicKeyAlgorithmDetection() {
	// Test that VerifyJWTSignatureWithPublicKey correctly detects algorithm from header
	testCases := []struct {
		name        string
		setupKey    func() (crypto.PrivateKey, crypto.PublicKey, cryptolib.SignAlgorithm, jws.Algorithm)
		expectError bool
	}{
		{
			name: "jws.RS256Token",
			setupKey: func() (crypto.PrivateKey, crypto.PublicKey, cryptolib.SignAlgorithm, jws.Algorithm) {
				key, _ := rsa.GenerateKey(rand.Reader, 2048)
				return key, &key.PublicKey, cryptolib.RSASHA256, jws.RS256
			},
			expectError: false,
		},
		{
			name: "jws.ES256Token",
			setupKey: func() (crypto.PrivateKey, crypto.PublicKey, cryptolib.SignAlgorithm, jws.Algorithm) {
				key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
				return key, &key.PublicKey, cryptolib.ECDSASHA256, jws.ES256
			},
			expectError: false,
		},
		{
			name: "jws.EdDSAToken",
			setupKey: func() (crypto.PrivateKey, crypto.PublicKey, cryptolib.SignAlgorithm, jws.Algorithm) {
				_, priv, _ := ed25519.GenerateKey(rand.Reader)
				return priv, priv.Public(), cryptolib.ED25519, jws.EdDSA
			},
			expectError: false,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			priv, pub, signAlg, jwsAlg := tc.setupKey()
			cryptoMock := cryptomock.NewRuntimeCryptoProviderMock(t)
			keyRef := providers.KeyRef{KeyID: "test-sign-key"}
			cryptoMock.EXPECT().Sign(mock.Anything, keyRef, string(jwsAlg), mock.Anything).
				RunAndReturn(func(
					_ context.Context, _ providers.KeyRef, _ string, content []byte,
				) ([]byte, error) {
					return cryptolib.Generate(content, signAlg, priv)
				}).Maybe()
			cryptoMock.EXPECT().Verify(mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				RunAndReturn(func(
					_ context.Context, verifyKeyRef providers.KeyRef, _ string, content []byte, sig []byte,
				) error {
					return cryptolib.Verify(content, sig, signAlg, verifyKeyRef.PublicKey)
				}).Maybe()
			jwtService := &jwtService{
				cryptoProvider: cryptoMock,
				keyRef:         keyRef,
				jwsAlg:         string(jwsAlg),
			}

			// Generate token
			token, _, err := jwtService.GenerateJWT(context.Background(),
				"test-sub", "test-iss", 3600, map[string]interface{}{"aud": "test-aud"}, TokenTypeJWT, "")
			assert.Nil(t, err)

			// Verify with public key (should detect algorithm from header)
			err = jwtService.VerifyJWTSignatureWithPublicKey(context.Background(), token,
				providers.KeyRef{PublicKey: pub})
			if tc.expectError {
				assert.NotNil(t, err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTWithLeeway() {
	// Test that leeway is applied correctly to time-based claims
	testCases := []struct {
		name          string
		setupFunc     func() (string, string, string)
		setupConfig   func()
		expectError   bool
		expectedError tidcommon.ServiceError
	}{
		{
			name: "TokenExpiredWithinLeeway_ShouldPass",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				// Token expired 10 seconds ago, but leeway is 30 seconds
				expiredTime := time.Now().Add(-10 * time.Second).Unix()
				token := suite.createBasicJWT(aud, iss, expiredTime, time.Now().Add(-time.Hour).Unix())
				return token, aud, iss
			},
			setupConfig: func() {
				// Leeway of 30 seconds is already configured in SetupTest
			},
			expectError: false,
		},
		{
			name: "TokenExpiredBeyondLeeway_ShouldFail",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				// Token expired 60 seconds ago, leeway is 30 seconds
				expiredTime := time.Now().Add(-60 * time.Second).Unix()
				token := suite.createBasicJWT(aud, iss, expiredTime, time.Now().Add(-time.Hour).Unix())
				return token, aud, iss
			},
			setupConfig: func() {
				// Leeway of 30 seconds is already configured in SetupTest
			},
			expectError:   true,
			expectedError: ErrorTokenExpired,
		},
		{
			name: "TokenNbfInFutureWithinLeeway_ShouldPass",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				// Token nbf is 10 seconds in the future, but leeway is 30 seconds
				nbfTime := time.Now().Add(10 * time.Second).Unix()
				token := suite.createBasicJWT(aud, iss, time.Now().Add(time.Hour).Unix(), nbfTime)
				return token, aud, iss
			},
			setupConfig: func() {
				// Leeway of 30 seconds is already configured in SetupTest
			},
			expectError: false,
		},
		{
			name: "TokenNbfInFutureBeyondLeeway_ShouldFail",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				// Token nbf is 60 seconds in the future, leeway is 30 seconds
				nbfTime := time.Now().Add(60 * time.Second).Unix()
				token := suite.createBasicJWT(aud, iss, time.Now().Add(time.Hour).Unix(), nbfTime)
				return token, aud, iss
			},
			setupConfig: func() {
				// Leeway of 30 seconds is already configured in SetupTest
			},
			expectError:   true,
			expectedError: ErrorInvalidJWTFormat,
		},
		{
			name: "TokenExpiredExactlyAtLeewayBoundary_ShouldFail",
			setupFunc: func() (string, string, string) {
				aud := testAudience
				iss := testIssuer
				// Token expired exactly 31 seconds ago (just beyond 30s leeway)
				expiredTime := time.Now().Add(-31 * time.Second).Unix()
				token := suite.createBasicJWT(aud, iss, expiredTime, time.Now().Add(-time.Hour).Unix())
				return token, aud, iss
			},
			setupConfig: func() {
				// Leeway of 30 seconds is already configured in SetupTest
			},
			expectError:   true,
			expectedError: ErrorTokenExpired,
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			tc.setupConfig()
			token, expectedAud, expectedIss := tc.setupFunc()

			err := suite.jwtService.VerifyJWT(context.Background(), token, expectedAud, expectedIss)

			if tc.expectError {
				assert.NotNil(t, err)
				assert.Equal(t, tc.expectedError, *err)
			} else {
				assert.Nil(t, err)
			}
		})
	}
}

func (suite *JWTServiceTestSuite) TestVerifyJWTWithZeroLeeway() {
	// Test behavior when leeway is set to 0
	suite.jwtService.cfg.Leeway = 0

	// Token expired 1 second ago should fail with zero leeway
	expiredTime := time.Now().Add(-1 * time.Second).Unix()
	token := suite.createBasicJWT(testAudience, testIssuer, expiredTime, time.Now().Add(-time.Hour).Unix())

	svcErr := suite.jwtService.VerifyJWT(context.Background(), token, testAudience, testIssuer)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorTokenExpired, *svcErr)
}
