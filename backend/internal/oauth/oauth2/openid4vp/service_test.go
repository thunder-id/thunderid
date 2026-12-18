// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	authncommon "github.com/thunder-id/thunderid/internal/authn/common"
	"github.com/thunder-id/thunderid/internal/system/cryptolib"
	"github.com/thunder-id/thunderid/internal/system/jose/jws"
	"github.com/thunder-id/thunderid/internal/system/jose/sdjwt"
	"github.com/thunder-id/thunderid/internal/vc/truststore"
	"github.com/thunder-id/thunderid/internal/vc/verifier"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/i18nprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/vcverifierclientconfigprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/vcverifierprovidermock"
)

type OpenID4VPServiceTestSuite struct {
	suite.Suite
}

func TestOpenID4VPServiceTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPServiceTestSuite))
}

// newStatefulStore returns an openID4VPStoreInterface mock backed by entries, so
// round-trip tests can read back the service-generated request state.
func newStatefulStore(t *testing.T, entries map[string]*RequestState) *openID4VPStoreInterfaceMock {
	t.Helper()
	m := newOpenID4VPStoreInterfaceMock(t)
	m.EXPECT().SaveRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, st *RequestState) error {
			entries[st.State] = st
			return nil
		}).Maybe()
	m.EXPECT().GetRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, state string) (*RequestState, bool) {
			st, ok := entries[state]
			if !ok {
				return nil, false
			}
			// Return a copy, as the runtime store decodes a fresh value on every read.
			cp := *st
			return &cp, true
		}).Maybe()
	m.EXPECT().DeleteRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, state string) error {
			delete(entries, state)
			return nil
		}).Maybe()
	m.EXPECT().TakeRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, state string) (bool, error) {
			_, ok := entries[state]
			delete(entries, state)
			return ok, nil
		}).Maybe()
	m.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, st *RequestState) (bool, error) {
			current, ok := entries[st.State]
			if !ok || current.Revision != st.Revision {
				return false, nil
			}
			st.Revision = nextRevision(st.Revision)
			cp := *st
			entries[st.State] = &cp
			return true, nil
		}).Maybe()
	return m
}

// newStatefulVerifierConfigProvider returns a VCVerifierClientConfigProvider mock backed by
// byID, returning a client error for unseeded verifier IDs.
func newStatefulVerifierConfigProvider(
	t *testing.T, byID map[string]providers.VCVerifierClientConfig,
) *vcverifierclientconfigprovidermock.VCVerifierClientConfigProviderMock {
	t.Helper()
	m := vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(t)
	m.EXPECT().GetVCVerifierClientConfigByID(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, id string) (*providers.VCVerifierClientConfig, *tidcommon.ServiceError) {
			cfg, ok := byID[id]
			if !ok {
				return nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "NOT-FOUND"}
			}
			return &cfg, nil
		}).Maybe()
	return m
}

// testVerifierConfig returns a single-credential SD-JWT VC verifier configuration requesting claims.
func testVerifierConfig(claims ...string) providers.VCVerifierClientConfig {
	dcqlClaims := make([]providers.DCQLClaimsQuery, 0, len(claims))
	for _, c := range claims {
		dcqlClaims = append(dcqlClaims, providers.DCQLClaimsQuery{Path: []interface{}{c}})
	}
	return providers.VCVerifierClientConfig{
		VerifierID:     testDefinitionID,
		ClientIDScheme: providers.ClientIDSchemePreRegistered,
		ClientID:       testClientID,
		DCQL: providers.DCQLQuery{Credentials: []providers.DCQLCredentialQuery{{
			ID:     credentialID,
			Format: verifier.FormatSDJWTVC,
			Meta:   &providers.DCQLMeta{VCTValues: []string{testVCT}},
			Claims: dcqlClaims,
		}}},
	}
}

// newTestCryptoProvider returns a mock RuntimeCryptoProvider that signs with key (ES256).
func newTestCryptoProvider(t *testing.T, key *ecdsa.PrivateKey) providers.RuntimeCryptoProvider {
	t.Helper()
	if key == nil {
		var err error
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		require.NoError(t, err)
	}
	provider := cryptomock.NewRuntimeCryptoProviderMock(t)
	provider.EXPECT().Sign(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ providers.KeyRef, _ string, data []byte) ([]byte, error) {
			h := sha256.Sum256(data)
			return ecdsa.SignASN1(rand.Reader, key, h[:])
		}).Maybe()
	return provider
}

// fabricateResponseJWE encrypts plaintext to recipientPub as an ECDH-ES/A128GCM
// JWE, mirroring what an OpenID4VP wallet posts to response_uri.
func fabricateResponseJWE(t *testing.T, recipientPub *ecdsa.PublicKey, plaintext []byte) string {
	t.Helper()
	params := cryptolib.AlgorithmParams{
		Algorithm: cryptolib.AlgorithmECDHES,
		ECDHES:    cryptolib.ECDHESParams{ContentEncryptionAlgorithm: cryptolib.Algorithm("A128GCM")},
	}
	encryptedKey, details, err := cryptolib.Encrypt(recipientPub, &params, nil)
	require.NoError(t, err)

	epk := details.EPK.(*ecdh.PublicKey)
	raw := epk.Bytes()
	require.Len(t, raw, 65)
	header := map[string]interface{}{
		"typ": "JWE", "alg": "ECDH-ES", "enc": "A128GCM",
		"epk": map[string]interface{}{
			"kty": "EC", "crv": "P-256",
			"x": base64.RawURLEncoding.EncodeToString(raw[1:33]),
			"y": base64.RawURLEncoding.EncodeToString(raw[33:]),
		},
	}
	headerJSON, err := json.Marshal(header)
	require.NoError(t, err)
	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)

	block, err := aes.NewCipher(details.CEK)
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	iv := make([]byte, gcm.NonceSize())
	_, err = rand.Read(iv)
	require.NoError(t, err)
	sealed := gcm.Seal(nil, iv, plaintext, []byte(headerB64))
	ciphertext := sealed[:len(sealed)-gcm.Overhead()]
	tag := sealed[len(sealed)-gcm.Overhead():]

	return strings.Join([]string{
		headerB64,
		base64.RawURLEncoding.EncodeToString(encryptedKey),
		base64.RawURLEncoding.EncodeToString(iv),
		base64.RawURLEncoding.EncodeToString(ciphertext),
		base64.RawURLEncoding.EncodeToString(tag),
	}, ".")
}

func newTestService(t *testing.T, b *pidBuilder) (*openid4vpService, map[string]*RequestState) {
	t.Helper()
	svc, store, _ := newTestServiceWithDefs(t, b)
	return svc, store
}

// newTestServiceWithDefs is newTestService plus the live verifier config map, so tests
// can mutate the seeded config before initiating (the provider mock reads the map at
// call time).
func newTestServiceWithDefs(
	t *testing.T, b *pidBuilder,
) (*openid4vpService, map[string]*RequestState, map[string]providers.VCVerifierClientConfig) {
	t.Helper()
	signerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	stateEntries := map[string]*RequestState{}
	store := newStatefulStore(t, stateEntries)
	cfg := testEngineConfig()
	byHandle := map[string]providers.VCVerifierClientConfig{
		testDefinitionID: testVerifierConfig("given_name", "family_name", "birthdate"),
	}
	defStore := newStatefulVerifierConfigProvider(t, byHandle)
	provider := newTestCryptoProvider(t, signerKey)
	svc, err := newOpenID4VPService(cfg, store, provider, providers.KeyRef{KeyID: "test-key"}, "ES256", nil,
		b.verifiers(), defStore, nil, testRequestURL, testResponseURL, "", nil)
	require.NoError(t, err)
	return svc, stateEntries, byHandle
}

// testEngineConfig returns the engine configuration used by the service tests: key binding and
// issuer trust enforced, with a five minute request state TTL.
func testEngineConfig() engineconfig.OpenID4VPConfig {
	enforceKeyBinding := true
	return engineconfig.OpenID4VPConfig{
		StateTTLSeconds:        300,
		ResponseCodeTTLSeconds: 60,
		UserCodeTTLSeconds:     120,
		UserCodeMaxAttempts:    3,
		EnforceTrustedIssuer:   true,
		EnforceKeyBinding:      &enforceKeyBinding,
	}
}

// testDefinitionID is the definition handle, which in the management model also
// serves as the DCQL credential id the wallet keys its vp_token by.
const testDefinitionID = credentialID

func (suite *OpenID4VPServiceTestSuite) TestNewServiceValidation() {
	provider := newTestCryptoProvider(suite.T(), nil)
	store := newOpenID4VPStoreInterfaceMock(suite.T())
	defStore := vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(suite.T())
	cfg := testEngineConfig()
	keyRef := providers.KeyRef{KeyID: "test-key"}
	b := newPIDBuilder(suite.T())
	verifiers := b.verifiers()

	newSvc := func(
		st openID4VPStoreInterface, cp providers.RuntimeCryptoProvider,
		vf verifier.VCVerifierRegistryInterface, ds providers.VCVerifierClientConfigProvider,
		requestURL, responseURL string,
	) (*openid4vpService, error) {
		return newOpenID4VPService(cfg, st, cp, keyRef, "ES256", nil, vf, ds, nil, requestURL, responseURL, "", nil)
	}

	for _, tc := range []struct {
		name string
		call func() (*openid4vpService, error)
	}{
		{"missing store", func() (*openid4vpService, error) {
			return newSvc(nil, provider, verifiers, defStore, testRequestURL, testResponseURL)
		}},
		{"missing crypto provider", func() (*openid4vpService, error) {
			return newSvc(store, nil, verifiers, defStore, testRequestURL, testResponseURL)
		}},
		{"missing verifier config provider", func() (*openid4vpService, error) {
			return newSvc(store, provider, verifiers, nil, testRequestURL, testResponseURL)
		}},
		{"missing verifier registry", func() (*openid4vpService, error) {
			return newSvc(store, provider, nil, defStore, testRequestURL, testResponseURL)
		}},
		{"missing request URL", func() (*openid4vpService, error) {
			return newSvc(store, provider, verifiers, defStore, "", testResponseURL)
		}},
		{"missing response URL", func() (*openid4vpService, error) {
			return newSvc(store, provider, verifiers, defStore, testRequestURL, "")
		}},
	} {
		suite.Run(tc.name, func() {
			_, err := tc.call()
			suite.ErrorIs(err, ErrPolicy)
		})
	}

	svc, err := newSvc(store, provider, verifiers, defStore, testRequestURL, testResponseURL)
	suite.Require().NoError(err)
	suite.Equal(300, svc.cfg.StateTTLSeconds)
	suite.Equal(testRequestURL, svc.requestURL)
	suite.Equal(testResponseURL, svc.responseURL)
}

func (suite *OpenID4VPServiceTestSuite) TestPollInterval() {
	svc := &openid4vpService{cfg: engineconfig.OpenID4VPConfig{
		Polling: engineconfig.OpenID4VPPollingConfig{PendingIntervalSeconds: 5, ActiveIntervalSeconds: 2},
	}}
	for status, expected := range map[Status]time.Duration{
		StatusPending:        5 * time.Second,
		StatusStarted:        2 * time.Second,
		StatusReceived:       2 * time.Second,
		StatusVerified:       2 * time.Second,
		StatusUserCodeIssued: 0,
		StatusCompleted:      0,
		StatusFailed:         0,
		StatusExpired:        0,
	} {
		suite.Equal(expected, svc.PollInterval(status), string(status))
	}
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateStoresPendingState() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	suite.NotEmpty(init.State)
	suite.Equal(testAudience, init.ClientID)
	suite.Contains(init.RequestURI, "state=")

	rs := store[init.State]
	suite.Require().NotNil(rs)
	suite.Equal(StatusPending, rs.Status)
	suite.NotEmpty(rs.Nonce)
	suite.NotNil(rs.EphemeralKey)
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectBuildsSignedJAR() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)

	parts := strings.Split(jar, ".")
	suite.Require().Len(parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	suite.Require().NoError(err)
	var claims map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payloadJSON, &claims))

	suite.Equal(string(providers.ResponseModeDirectPostJWT), claims["response_mode"])
	suite.Equal(testAudience, claims["client_id"])
	suite.Equal(init.State, claims["state"])
	suite.Equal(store[init.State].Nonce, claims["nonce"])
	suite.Contains(claims["response_uri"], "state=")
	suite.Contains(claims, "dcql_query")
	suite.Contains(claims, "client_metadata")
	suite.NotContains(claims, "wallet_nonce")
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectEchoesWalletNonce() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "wallet-nonce-1")
	suite.Require().Nil(svcErr)

	parts := strings.Split(jar, ".")
	suite.Require().Len(parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	suite.Require().NoError(err)
	var claims map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payloadJSON, &claims))
	suite.Equal("wallet-nonce-1", claims["wallet_nonce"])
}

// The request object names the application that started the flow, not the verifier.
func (suite *OpenID4VPServiceTestSuite) TestRequestObjectCarriesRequestingClient() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{
		VerifierID: testDefinitionID,
		Client:     RequestingClient{Name: "Shop", LogoURI: "https://shop.example/logo.png"},
	})
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)

	parts := strings.Split(jar, ".")
	suite.Require().Len(parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	suite.Require().NoError(err)
	var claims map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payloadJSON, &claims))

	meta := claims["client_metadata"].(map[string]interface{})
	suite.Equal("Shop", meta["client_name"])
	suite.Equal("https://shop.example/logo.png", meta["logo_uri"])
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectUnknownState() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)
	_, svcErr := svc.GetRequestObject(context.Background(), "nope", "")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseHappyPath() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	pid, _, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().Nil(svcErr)
	suite.Equal("Erika", pid.Claims["given_name"])

	stored := store[init.State]
	suite.Equal(StatusCompleted, stored.Status)
	suite.NotNil(stored.Result)

	// Result polling reflects completion.
	res, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, res.Status)
}

// verifyWithUserCode runs a request that requires user code confirmation up to a verified wallet
// response, returning the initiation and the response_code from the redirect fragment.
func (suite *OpenID4VPServiceTestSuite) verifyWithUserCode(
	svc *openid4vpService, store map[string]*RequestState, b *pidBuilder,
) (*Initiation, string) {
	svc.cfg.ResultRedirectURI = resultRedirectURIBase
	init, svcErr := svc.Initiate(context.Background(),
		InitiateRequest{VerifierID: testDefinitionID, RequireUserCodeConfirmation: true})
	suite.Require().Nil(svcErr)
	suite.Require().NotEmpty(init.Binding)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, redirect, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().Nil(svcErr)
	u, err := url.Parse(redirect)
	suite.Require().NoError(err)
	suite.Equal(init.State, u.Query().Get("state"))
	fragment, err := url.ParseQuery(u.Fragment)
	suite.Require().NoError(err)
	responseCode := fragment.Get("response_code")
	suite.Require().NotEmpty(responseCode)
	suite.NotContains(u.RawQuery, "response_code")
	return init, responseCode
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseWithUserCodeConfirmationMarksVerified() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, responseCode := suite.verifyWithUserCode(svc, store, b)

	stored := store[init.State]
	suite.Equal(StatusVerified, stored.Status)
	suite.NotNil(stored.Result)
	suite.NotEmpty(stored.ValidatedVP)
	suite.Equal(hashSecret(init.Binding), stored.BindingHash)
	suite.Equal(hashSecret(responseCode), stored.ResponseCodeHash)
	suite.WithinDuration(time.Now().Add(60*time.Second), stored.ResponseCodeExpiresAt, 5*time.Second)

	// A verified request is still waiting for the user code: no result token, and it stays stored.
	res, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusVerified, res.Status)
	suite.Empty(res.ResultToken)
	suite.Contains(store, init.State)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateUserCodeConfirmationRequiresRedirectURI() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(),
		InitiateRequest{VerifierID: testDefinitionID, RequireUserCodeConfirmation: true})
	suite.Nil(init)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	suite.Empty(store)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateWithoutUserCodeConfirmationHasNoBinding() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	suite.Empty(init.Binding)
	suite.Empty(store[init.State].BindingHash)
}

// The wallet must fetch the request object before answering, and can answer only once.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRejectsNonStartedState() {
	for _, status := range []Status{
		StatusPending, StatusReceived, StatusVerified, StatusUserCodeIssued, StatusCompleted, StatusFailed,
	} {
		suite.Run(string(status), func() {
			b := newPIDBuilder(suite.T())
			svc, store := newTestService(suite.T(), b)
			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			store[init.State].Status = status

			_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: "x.y.z.a.b"})
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorUnknownState.Code, svcErr.Code)
			suite.Equal(status, store[init.State].Status)
		})
	}
}

// Returning in the browser that started the request completes it without a user code.
func (suite *OpenID4VPServiceTestSuite) TestExchangeResponseCodeSameDevice() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	init, responseCode := suite.verifyWithUserCode(svc, store, b)

	exchange, svcErr := svc.ExchangeResponseCode(context.Background(), init.State, responseCode, init.Binding)
	suite.Require().Nil(svcErr)
	suite.True(exchange.Completed)
	suite.Empty(exchange.UserCode)
	suite.Equal(StatusCompleted, store[init.State].Status)
	suite.Empty(store[init.State].ResponseCodeHash)
	suite.Empty(store[init.State].UserCodeHash)
}

// Without the binding, or with a wrong one, the exchange issues a user code instead.
func (suite *OpenID4VPServiceTestSuite) TestExchangeResponseCodeCrossDevice() {
	for _, binding := range []string{"", "wrong-binding"} {
		suite.Run("binding="+binding, func() {
			b := newPIDBuilder(suite.T())
			svc, store := newTestService(suite.T(), b)
			init, responseCode := suite.verifyWithUserCode(svc, store, b)

			exchange, svcErr := svc.ExchangeResponseCode(context.Background(), init.State, responseCode, binding)
			suite.Require().Nil(svcErr)
			suite.False(exchange.Completed)
			suite.Regexp(`^[0-9]{6}$`, exchange.UserCode)
			suite.InDelta(120, exchange.ExpiresIn, 2)

			stored := store[init.State]
			suite.Equal(StatusUserCodeIssued, stored.Status)
			suite.Empty(stored.ResponseCodeHash)
			suite.Equal(hashSecret(exchange.UserCode), stored.UserCodeHash)
			suite.Equal(3, stored.UserCodeAttemptsRemaining)
		})
	}
}

// The user code cannot outlive the request it confirms.
func (suite *OpenID4VPServiceTestSuite) TestExchangeResponseCodeBoundsUserCodeByRequestExpiry() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	init, responseCode := suite.verifyWithUserCode(svc, store, b)
	requestExpiry := time.Now().Add(30 * time.Second)
	store[init.State].ExpiresAt = requestExpiry

	exchange, svcErr := svc.ExchangeResponseCode(context.Background(), init.State, responseCode, "")
	suite.Require().Nil(svcErr)
	suite.LessOrEqual(exchange.ExpiresIn, int64(30))
	suite.Equal(requestExpiry, store[init.State].UserCodeExpiresAt)
}

func (suite *OpenID4VPServiceTestSuite) TestExchangeResponseCodeRejections() {
	for _, tc := range []struct {
		name     string
		mutate   func(rs *RequestState)
		code     func(valid string) string
		expected string
	}{
		{"wrong code", nil, func(string) string { return "wrong" }, ErrorInvalidResponseCode.Code},
		{"empty code", nil, func(string) string { return "" }, ErrorInvalidResponseCode.Code},
		{"expired code", func(rs *RequestState) { rs.ResponseCodeExpiresAt = time.Now().Add(-time.Second) },
			func(v string) string { return v }, ErrorInvalidResponseCode.Code},
		{"not verified", func(rs *RequestState) { rs.Status = StatusFailed },
			func(v string) string { return v }, ErrorInvalidResponseCode.Code},
		{"request expired", func(rs *RequestState) { rs.ExpiresAt = time.Now().Add(-time.Second) },
			func(v string) string { return v }, ErrorUnknownState.Code},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, store := newTestService(suite.T(), b)
			init, responseCode := suite.verifyWithUserCode(svc, store, b)
			if tc.mutate != nil {
				tc.mutate(store[init.State])
			}

			exchange, svcErr := svc.ExchangeResponseCode(context.Background(), init.State,
				tc.code(responseCode), "")
			suite.Nil(exchange)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expected, svcErr.Code)
		})
	}
}

// The response_code is single use: a second exchange, including a refresh, is rejected.
func (suite *OpenID4VPServiceTestSuite) TestExchangeResponseCodeSingleUse() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	init, responseCode := suite.verifyWithUserCode(svc, store, b)

	first, svcErr := svc.ExchangeResponseCode(context.Background(), init.State, responseCode, "")
	suite.Require().Nil(svcErr)

	_, svcErr = svc.ExchangeResponseCode(context.Background(), init.State, responseCode, "")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidResponseCode.Code, svcErr.Code)
	suite.Equal(hashSecret(first.UserCode), store[init.State].UserCodeHash)
}

// Two exchanges that read the same state cannot both issue a user code.
func (suite *OpenID4VPServiceTestSuite) TestExchangeResponseCodeLostRace() {
	b := newPIDBuilder(suite.T())
	svc, entries := newTestService(suite.T(), b)
	init, responseCode := suite.verifyWithUserCode(svc, entries, b)

	store := newSingleStateStore(suite.T(), entries[init.State])
	store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).Return(false, nil)
	svc.store = store

	exchange, svcErr := svc.ExchangeResponseCode(context.Background(), init.State, responseCode, "")
	suite.Nil(exchange)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidResponseCode.Code, svcErr.Code)
}

// issueUserCode runs a request up to an issued user code.
func (suite *OpenID4VPServiceTestSuite) issueUserCode() (
	*openid4vpService, map[string]*RequestState, *Initiation, string,
) {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	init, responseCode := suite.verifyWithUserCode(svc, store, b)
	exchange, svcErr := svc.ExchangeResponseCode(context.Background(), init.State, responseCode, "")
	suite.Require().Nil(svcErr)
	return svc, store, init, exchange.UserCode
}

func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeMatch() {
	svc, store, init, userCode := suite.issueUserCode()

	rs, svcErr := svc.ConfirmUserCode(context.Background(), init.State, userCode)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, rs.Status)
	suite.NotNil(rs.Result)
	suite.NotEmpty(rs.ValidatedVP)
	suite.NotContains(store, init.State, "a confirmed request is removed from the store")
}

func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeCountsDownWrongAttempts() {
	svc, store, init, userCode := suite.issueUserCode()

	for attempt := 1; attempt < 3; attempt++ {
		rs, svcErr := svc.ConfirmUserCode(context.Background(), init.State, "wrong")
		suite.Require().NotNil(svcErr)
		suite.Equal(ErrorInvalidUserCode.Code, svcErr.Code)
		suite.Require().NotNil(rs, "a wrong code returns the updated state")
		suite.Equal(3-attempt, rs.UserCodeAttemptsRemaining)
		suite.Equal(3-attempt, store[init.State].UserCodeAttemptsRemaining)
		suite.Equal(StatusUserCodeIssued, store[init.State].Status)
	}

	// The last allowed attempt fails the request, even though the right code is never entered.
	_, svcErr := svc.ConfirmUserCode(context.Background(), init.State, "wrong")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUserCodeRejected.Code, svcErr.Code)
	suite.NotContains(store, init.State)

	_, svcErr = svc.ConfirmUserCode(context.Background(), init.State, userCode)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeExpired() {
	svc, store, init, userCode := suite.issueUserCode()
	store[init.State].UserCodeExpiresAt = time.Now().Add(-time.Second)

	_, svcErr := svc.ConfirmUserCode(context.Background(), init.State, userCode)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUserCodeRejected.Code, svcErr.Code)
	suite.NotContains(store, init.State)
}

// A user code entered before one is issued is rejected without counting as an attempt.
func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeBeforeIssue() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	init, _ := suite.verifyWithUserCode(svc, store, b)

	_, svcErr := svc.ConfirmUserCode(context.Background(), init.State, "123456")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
	suite.Equal(StatusVerified, store[init.State].Status)
	suite.Zero(store[init.State].UserCodeAttemptsRemaining)
}

// An issued user code keeps the request waiting, without a result token.
func (suite *OpenID4VPServiceTestSuite) TestGetResultUserCodeIssued() {
	svc, store, init, _ := suite.issueUserCode()

	res, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusUserCodeIssued, res.Status)
	suite.Empty(res.ResultToken)
	suite.Contains(store, init.State)
}

// A request waiting on an expired response_code or user code fails, instead of waiting until the
// request itself expires.
func (suite *OpenID4VPServiceTestSuite) TestGetResultFailsOnExpiredCode() {
	suite.Run("response code", func() {
		b := newPIDBuilder(suite.T())
		svc, store := newTestService(suite.T(), b)
		init, _ := suite.verifyWithUserCode(svc, store, b)
		store[init.State].ResponseCodeExpiresAt = time.Now().Add(-time.Second)

		res, svcErr := svc.GetResult(context.Background(), init.State)
		suite.Require().Nil(svcErr)
		suite.Equal(StatusFailed, res.Status)
		suite.Equal("response code expired", res.FailureReason)
		suite.NotContains(store, init.State)
	})
	suite.Run("user code", func() {
		svc, store, init, _ := suite.issueUserCode()
		store[init.State].UserCodeExpiresAt = time.Now().Add(-time.Second)

		res, svcErr := svc.GetResult(context.Background(), init.State)
		suite.Require().Nil(svcErr)
		suite.Equal(StatusFailed, res.Status)
		suite.Equal("user code expired", res.FailureReason)
		suite.NotContains(store, init.State)
	})
}

func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeRequestStates() {
	for _, tc := range []struct {
		name   string
		mutate func(rs *RequestState)
	}{
		{"unknown", nil},
		{"failed", func(rs *RequestState) { rs.Status = StatusFailed }},
		{"completed", func(rs *RequestState) { rs.Status = StatusCompleted }},
		{"request expired", func(rs *RequestState) { rs.ExpiresAt = time.Now().Add(-time.Second) }},
	} {
		suite.Run(tc.name, func() {
			svc, store, init, userCode := suite.issueUserCode()
			state := init.State
			if tc.mutate == nil {
				state = "unknown"
			} else {
				tc.mutate(store[init.State])
			}

			rs, svcErr := svc.ConfirmUserCode(context.Background(), state, userCode)
			suite.Nil(rs)
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorUnknownState.Code, svcErr.Code)
		})
	}
}

// A wrong attempt that loses a race with another write is retried from a fresh read, so it is counted.
func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeRetriesLostRace() {
	svc, entries, init, _ := suite.issueUserCode()
	stateful := svc.store

	store := newOpenID4VPStoreInterfaceMock(suite.T())
	store.EXPECT().GetRequestState(mock.Anything, init.State).RunAndReturn(stateful.GetRequestState)
	store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).Return(false, nil).Once()
	store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).
		RunAndReturn(stateful.CompareAndSwapRequestState).Once()
	svc.store = store

	_, svcErr := svc.ConfirmUserCode(context.Background(), init.State, "wrong")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidUserCode.Code, svcErr.Code)
	suite.Equal(2, entries[init.State].UserCodeAttemptsRemaining)
}

// A poll that takes the completed state first delivers the result, so the confirmation does not.
func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodeLosesCompletedToPoll() {
	svc, _, init, userCode := suite.issueUserCode()
	stateful := svc.store

	store := newOpenID4VPStoreInterfaceMock(suite.T())
	store.EXPECT().GetRequestState(mock.Anything, init.State).RunAndReturn(stateful.GetRequestState)
	store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).
		RunAndReturn(stateful.CompareAndSwapRequestState)
	store.EXPECT().TakeRequestState(mock.Anything, init.State).Return(false, nil)
	svc.store = store

	rs, svcErr := svc.ConfirmUserCode(context.Background(), init.State, userCode)
	suite.Nil(rs)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestConfirmUserCodePersistFailures() {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"store error", errors.New("store down")},
		{"keeps losing races", nil},
	} {
		suite.Run(tc.name, func() {
			svc, entries, init, userCode := suite.issueUserCode()
			store := newSingleStateStore(suite.T(), entries[init.State])
			store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).Return(false, tc.err)
			svc.store = store

			rs, svcErr := svc.ConfirmUserCode(context.Background(), init.State, userCode)
			suite.Nil(rs)
			suite.Require().NotNil(svcErr)
			suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestGenerateUserCode() {
	seen := map[string]bool{}
	for range 20 {
		code, err := generateUserCode()
		suite.Require().NoError(err)
		suite.Regexp(`^[0-9]{6}$`, code)
		seen[code] = true
	}
	suite.Greater(len(seen), 1)
}

func (suite *OpenID4VPServiceTestSuite) TestSecretMatches() {
	suite.True(secretMatches(hashSecret("s3cret"), "s3cret"))
	suite.False(secretMatches(hashSecret("s3cret"), "other"))
	suite.False(secretMatches("", ""))
	suite.False(secretMatches(hashSecret(""), ""))
}

// The credential query never sets multiple, so a second presentation is rejected even when one is valid.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRejectsMultiplePresentations() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	valid := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{valid, valid}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[init.State].Status)
	suite.Nil(store[init.State].Result)
	suite.Empty(store[init.State].ValidatedVP)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRestrictsTrustedAuthority() {
	b := newPIDBuilder(suite.T())
	svc, store, byHandle := newTestServiceWithDefs(suite.T(), b)

	// The definition enables trust enforcement and pins an anchor the credential's leaf does NOT chain to.
	enforceIssuer := true
	def := byHandle[testDefinitionID]
	def.EnforceTrustedIssuer = &enforceIssuer
	def.TrustedAuthorities = newPIDBuilder(suite.T()).rootAnchors()
	byHandle[testDefinitionID] = def

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "M", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[init.State].Status)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseAcceptsCorrectTrustedAuthority() {
	b := newPIDBuilder(suite.T())
	svc, store, byHandle := newTestServiceWithDefs(suite.T(), b)

	// b.trustStore() names the credential's root "test-root"; pin to it with enforcement enabled.
	enforceIssuer := true
	def := byHandle[testDefinitionID]
	def.EnforceTrustedIssuer = &enforceIssuer
	def.TrustedAuthorities = b.rootAnchors()
	byHandle[testDefinitionID] = def

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "M", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	pid, _, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().Nil(svcErr)
	suite.Equal("Erika", pid.Claims["given_name"])
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectEmitsTrustedAuthorityAKI() {
	b := newPIDBuilder(suite.T())
	svc, _, byHandle := newTestServiceWithDefs(suite.T(), b)

	def := byHandle[testDefinitionID]
	def.TrustedAuthorities = b.rootAnchors()
	ski := base64.RawURLEncoding.EncodeToString(b.rootCert.SubjectKeyId)
	def.DCQL.Credentials[0].TrustedAuthorities = []providers.DCQLTrustedAuthority{{Type: "aki", Values: []string{ski}}}
	byHandle[testDefinitionID] = def

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)

	parts := strings.Split(jar, ".")
	suite.Require().Len(parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	suite.Require().NoError(err)
	var claims map[string]interface{}
	suite.Require().NoError(json.Unmarshal(payloadJSON, &claims))

	dcql := claims["dcql_query"].(map[string]interface{})
	cred := dcql["credentials"].([]interface{})[0].(map[string]interface{})
	authorities := cred["trusted_authorities"].([]interface{})
	suite.Require().Len(authorities, 1)
	entry := authorities[0].(map[string]interface{})
	suite.Equal("aki", entry["type"])
	suite.Equal([]interface{}{ski}, entry["values"])
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseWrongNonceMarksFailed() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	// Presentation bound to a different nonce than the one issued.
	presentation := b.build("attacker-nonce", map[string]interface{}{
		"given_name": "Erika", "family_name": "M", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[init.State].Status)
	suite.NotEmpty(store[init.State].FailureReason)
}

// An issuer credential outside its validity period, or without exp, must not
// complete the transaction, even with a fresh holder proof.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRejectsCredentialOutsideValidity() {
	now := time.Now()
	tests := []struct {
		name          string
		iat, exp, nbf time.Time
	}{
		{name: "expired", iat: now.Add(-2 * time.Hour), exp: now.Add(-time.Hour)},
		{name: "not yet valid", iat: now, exp: now.Add(2 * time.Hour), nbf: now.Add(time.Hour)},
		{name: "issued in the future", iat: now.Add(time.Hour), exp: now.Add(2 * time.Hour)},
		{name: "no expiry", iat: now},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, store := newTestService(suite.T(), b)

			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			store[init.State].Status = StatusStarted
			rs := store[init.State]

			presentation := b.buildWithValidity(rs.Nonce, map[string]interface{}{
				"given_name": "Erika", "family_name": "Mustermann",
			}, tc.iat, tc.exp, tc.nbf)
			jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey,
				responseBody(suite.T(), presentation, init.State))

			_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
			suite.Equal(StatusFailed, store[init.State].Status)
			suite.Nil(store[init.State].Result)
			suite.Contains(store[init.State].FailureReason, "credential is outside its validity period")
		})
	}
}

// A definition changed to a format with no registered verifier after initiation fails the request with an
// internal error.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseUnsupportedFormat() {
	b := newPIDBuilder(suite.T())
	svc, store, byHandle := newTestServiceWithDefs(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	byHandle[testDefinitionID].DCQL.Credentials[0].Format = "mso_mdoc"
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "M", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[init.State].Status)
	suite.Contains(store[init.State].FailureReason, "mso_mdoc")
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseStateMismatch() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	presentation := b.build(rs.Nonce, map[string]interface{}{
		"given_name": "Erika", "family_name": "M", "birthdate": "1984-01-26",
	})
	body, err := json.Marshal(map[string]interface{}{
		"state":    "a-different-state",
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseUndecryptable() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted

	// JWE encrypted to an unrelated key cannot be decrypted by the stored key.
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &other.PublicKey, []byte(`{"state":"x"}`))

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseUnknownState() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)
	_, _, err := svc.SubmitResponse(context.Background(), "nope", walletResponse{Response: "x.y.z.a.b"})
	suite.Require().NotNil(err)
	suite.Equal(ErrorUnknownState.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitErrorMarksFailed() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	svcErr = svc.SubmitError(context.Background(), init.State,
		"access_denied", "The End-User did not give consent")
	suite.Require().Nil(svcErr)

	rs := store[init.State]
	suite.Equal(StatusFailed, rs.Status)
	suite.Contains(rs.FailureReason, "access_denied")
	suite.Contains(rs.FailureReason, "did not give consent")
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitErrorUnknownState() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)
	err := svc.SubmitError(context.Background(), "nope", "access_denied", "")
	suite.Require().NotNil(err)
	suite.Equal(ErrorUnknownState.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestExpiredStateRejected() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	// Force expiry.
	store[init.State].ExpiresAt = time.Now().Add(-time.Minute)

	// GetResult returns StatusExpired without error and deletes the entry.
	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusExpired, rs.Status)
	_, ok := store[init.State]
	suite.False(ok, "expired entry must be deleted by GetResult")
}

func (suite *OpenID4VPServiceTestSuite) TestWalletAuthorizationURI() {
	uri := WalletAuthorizationURI("", "x509_hash:abc", "https://v/req?state=s", "")
	suite.Contains(uri, "openid4vp://?")
	suite.Contains(uri, "client_id=x509_hash%3Aabc")
	suite.Contains(uri, "request_uri=https")
	suite.Contains(uri, "request_uri_method=get")

	uri = WalletAuthorizationURI("", "x509_hash:abc", "https://v/req?state=s", requestURIMethodPost)
	suite.Contains(uri, "request_uri_method=post")
}

func (suite *OpenID4VPServiceTestSuite) TestNormalizeRequestURIMethod() {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"", "get"},
		{"get", "get"},
		{"GET", "get"},
		{" Post ", "post"},
	} {
		got, err := normalizeRequestURIMethod(tc.in)
		suite.Require().NoError(err, tc.in)
		suite.Equal(tc.want, got, tc.in)
	}
	_, err := normalizeRequestURIMethod("put")
	suite.ErrorIs(err, ErrPolicy)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateAdvertisesConfiguredRequestURIMethod() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	svc.cfg.RequestURIMethod = requestURIMethodPost

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	suite.Contains(init.WalletURI, "request_uri_method=post")
	suite.Contains(store[init.State].WalletURI, "request_uri_method=post")
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRedirectURI() {
	submitVP := func(svc *openid4vpService, store map[string]*RequestState, b *pidBuilder) (
		string, *tidcommon.ServiceError,
	) {
		init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
		suite.Require().Nil(svcErr)
		store[init.State].Status = StatusStarted
		rs := store[init.State]
		presentation := b.build(rs.Nonce, map[string]interface{}{
			"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
		})
		body, err := json.Marshal(map[string]interface{}{
			"state":    init.State,
			"vp_token": map[string]interface{}{credentialID: []string{presentation}},
		})
		suite.Require().NoError(err)
		jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)
		_, redirect, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
		return redirect, svcErr
	}

	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	// Unconfigured base => no redirect.
	redirect, svcErr := submitVP(svc, store, b)
	suite.Nil(svcErr)
	suite.Empty(redirect)

	// Plain base URL => state appended with ?.
	svc.cfg.ResultRedirectURI = resultRedirectURIBase
	svc, store = newTestService(suite.T(), b)
	svc.cfg.ResultRedirectURI = resultRedirectURIBase
	redirect, svcErr = submitVP(svc, store, b)
	suite.Nil(svcErr)
	suite.Contains(redirect, "state=")
	suite.Contains(redirect, resultRedirectURIBase)

	// Base URL with existing query param => state appended with &.
	svc, store = newTestService(suite.T(), b)
	svc.cfg.ResultRedirectURI = "https://verifier.example/result?ui=qr"
	redirect, svcErr = submitVP(svc, store, b)
	suite.Nil(svcErr)
	suite.Contains(redirect, "ui=qr&state=")
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateRejectsUnknownDefinition() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)

	_, err := svc.Initiate(context.Background(), InitiateRequest{VerifierID: "no-such-def"})
	suite.Require().NotNil(err)
	suite.Equal(ErrorUnknownDefinition.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateVerifierConfigProviderFailures() {
	for _, tc := range []struct {
		name     string
		cfg      *providers.VCVerifierClientConfig
		svcErr   *tidcommon.ServiceError
		wantCode string
	}{
		{"server error", nil, &tidcommon.InternalServerError, tidcommon.InternalServerError.Code},
		{"nil config", nil, nil, ErrorUnknownDefinition.Code},
		{"unsupported DCQL", &providers.VCVerifierClientConfig{VerifierID: testDefinitionID}, nil,
			tidcommon.InternalServerError.Code},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, _ := newTestService(suite.T(), b)
			cfgProvider := vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(suite.T())
			cfgProvider.EXPECT().GetVCVerifierClientConfigByID(mock.Anything, testDefinitionID).
				Return(tc.cfg, tc.svcErr)
			svc.verifierConfigProvider = cfgProvider

			_, err := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().NotNil(err)
			suite.Equal(tc.wantCode, err.Code)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestWithState() {
	suite.Equal("https://x/req?state=abc", withState("https://x/req", "abc"))
	suite.Equal("https://x/req?foo=bar&state=abc", withState("https://x/req?foo=bar", "abc"))
	suite.Contains(withState("https://x/req", "a b"), "state=a+b")
}

func (suite *OpenID4VPServiceTestSuite) TestRandomTokenIsRandomAndBase64URL() {
	a, err := randomToken()
	suite.Require().NoError(err)
	bb, err := randomToken()
	suite.Require().NoError(err)

	suite.NotEqual(a, bb)
	// 32 raw bytes base64url-encoded == 43 chars (no padding).
	suite.Len(a, 43)

	decoded, err := base64.RawURLEncoding.DecodeString(a)
	suite.Require().NoError(err)
	suite.Len(decoded, 32)
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_NilCredential() {
	svc, _ := newTestService(suite.T(), newPIDBuilder(suite.T()))
	result, err := svc.Authenticate(context.Background(), nil)
	suite.Nil(result)
	suite.NotNil(err)
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_ValidCredential() {
	svc, _ := newTestService(suite.T(), newPIDBuilder(suite.T()))
	cred := &authncommon.OpenID4VPCredential{
		Subject:              "sub-42",
		Claims:               map[string]interface{}{"sub": "sub-42", "given_name": "Ada", "family_name": "Lovelace"},
		KeyBindingThumbprint: "jkt-1",
	}
	result, err := svc.Authenticate(context.Background(), cred)
	suite.Require().Nil(err)
	suite.Require().NotNil(result)
	// Identification token keys on subject only so IdentifyEntity matches by sub.
	suite.Equal("sub-42", result.Token["sub"])
	suite.Len(result.Token, 1)
	// AuthenticatedClaims carries subject + all disclosed claims.
	suite.Equal("sub-42", result.AuthenticatedClaims["sub"])
	suite.Equal("Ada", result.AuthenticatedClaims["given_name"])
	suite.Equal("Lovelace", result.AuthenticatedClaims["family_name"])
}

func (suite *OpenID4VPServiceTestSuite) TestAuthenticate_NoSubject() {
	svc, _ := newTestService(suite.T(), newPIDBuilder(suite.T()))
	cred := &authncommon.OpenID4VPCredential{
		Claims: map[string]interface{}{"tax_id": "DE123456"},
	}
	result, err := svc.Authenticate(context.Background(), cred)
	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorVerificationFailed.Code, err.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestGetResultDeletesOnCompleted() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{Claims: map[string]interface{}{"sub": "sub-1"}}

	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, rs.Status)
	suite.NotNil(rs.Result)
	_, ok := store[init.State]
	suite.False(ok, "completed entry must be deleted by GetResult")
}

// Concurrent polls can both read a completed state, but only the one that takes it gets the result.
func (suite *OpenID4VPServiceTestSuite) TestGetResultDeliversCompletedOnce() {
	b := newPIDBuilder(suite.T())
	svc, entries := newTestService(suite.T(), b)
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	entries[init.State].Status = StatusCompleted
	entries[init.State].Result = &VerifiedPresentation{Claims: map[string]interface{}{"sub": "sub-1"}}

	// Both polls read the completed state before either takes it.
	stateful := svc.store
	store := newSingleStateStore(suite.T(), entries[init.State])
	store.EXPECT().TakeRequestState(mock.Anything, init.State).RunAndReturn(stateful.TakeRequestState)
	svc.store = store

	first, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.NotEmpty(first.ResultToken)

	second, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(second)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestGetResultCompletedTakeError() {
	rs := &RequestState{
		State:     "state-take-error",
		Status:    StatusCompleted,
		Result:    &VerifiedPresentation{Claims: map[string]interface{}{"sub": "sub-1"}},
		ExpiresAt: time.Now().Add(time.Minute),
	}
	svc, _ := newTestService(suite.T(), newPIDBuilder(suite.T()))
	svc.jwtSvc = stubResultTokenIssuer(suite.T())
	svc.issuerURL = testIssuerURL
	store := newSingleStateStore(suite.T(), rs)
	store.EXPECT().TakeRequestState(mock.Anything, rs.State).Return(false, errors.New("store down"))
	svc.store = store

	res, svcErr := svc.GetResult(context.Background(), rs.State)
	suite.Nil(res)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestGetResultDeletesOnFailed() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusFailed
	store[init.State].FailureReason = "nonce mismatch"

	rs, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusFailed, rs.Status)
	_, ok := store[init.State]
	suite.False(ok, "failed entry must be deleted by GetResult")
}

func testRequestConfig() requestConfig {
	return requestConfig{
		ClientID:    "x509_hash:abc123",
		ResponseURI: "https://verifier.example/openid4vp/response",
		DCQL: providers.DCQLQuery{Credentials: []providers.DCQLCredentialQuery{{
			ID:     "pid-sd-jwt",
			Format: verifier.FormatSDJWTVC,
			Meta:   &providers.DCQLMeta{VCTValues: []string{"urn:eudi:pid:de:1"}},
			Claims: []providers.DCQLClaimsQuery{
				{Path: []interface{}{"given_name"}},
				{Path: []interface{}{"family_name"}},
				{Path: []interface{}{"birthdate"}},
			},
		}}},
	}
}

func testRequestParams(t *testing.T) requestParams {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	return requestParams{
		Nonce:        "nonce-abc",
		State:        "state-xyz",
		EphemeralKey: &key.PublicKey,
		IssuedAt:     time.Unix(1_700_000_000, 0),
	}
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectHappyPath() {
	params := testRequestParams(suite.T())
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	suite.Equal(ResponseTypeVPToken, req["response_type"])
	suite.Equal(string(providers.ResponseModeDirectPostJWT), req["response_mode"])
	suite.Equal("x509_hash:abc123", req["client_id"])
	suite.Equal("https://verifier.example/openid4vp/response", req["response_uri"])
	suite.Equal("nonce-abc", req["nonce"])
	suite.Equal("state-xyz", req["state"])
	suite.NotContains(req, "aud") // aud is omitted when no audience is configured
	suite.Equal(int64(1_700_000_000), req["iat"])
	suite.Equal(int64(1_700_000_000)+int64(defaultRequestValidity.Seconds()), req["exp"])
	suite.NotContains(req, "verifier_info")

	_, ok := req["dcql_query"].(providers.DCQLQuery)
	suite.True(ok)
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectClientMetadata() {
	params := testRequestParams(suite.T())
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	meta := req["client_metadata"].(map[string]interface{})
	suite.Equal([]string{DefaultResponseEncValue}, meta["encrypted_response_enc_values_supported"])

	// Without format parameters the format is still advertised, as an empty object.
	formats, err := json.Marshal(meta["vp_formats_supported"])
	suite.Require().NoError(err)
	suite.JSONEq(`{"dc+sd-jwt":{}}`, string(formats))

	jwks := meta["jwks"].(map[string]interface{})
	keys := jwks["keys"].([]interface{})
	suite.Require().Len(keys, 1)
	jwk := keys[0].(map[string]interface{})
	suite.Equal("EC", jwk["kty"])
	suite.Equal("P-256", jwk["crv"])
	suite.Equal("enc", jwk["use"])
	suite.Equal("ECDH-ES", jwk["alg"])
	expectedKid, err := jws.ComputeJKT(jwk)
	suite.Require().NoError(err)
	suite.Equal(expectedKid, jwk["kid"])
	suite.NotEmpty(jwk["x"])
	suite.NotEmpty(jwk["y"])
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectClientDisplayMetadata() {
	for _, mode := range []providers.ResponseMode{
		providers.ResponseModeDirectPostJWT, providers.ResponseModeDirectPost,
	} {
		for logoURI, sent := range map[string]bool{
			"https://shop.example/logo.png": true,
			"http://shop.example/logo.png":  false,
			"emoji:🛒":                       false,
			"/logo.png":                     false,
			"":                              false,
		} {
			suite.Run(string(mode)+" "+logoURI, func() {
				cfg := testRequestConfig()
				cfg.ResponseMode = mode
				cfg.ClientName = "Shop"
				cfg.LogoURI = logoURI
				req, err := buildRequestObject(cfg, testRequestParams(suite.T()))
				suite.Require().NoError(err)

				meta := req["client_metadata"].(map[string]interface{})
				suite.Equal("Shop", meta["client_name"])
				if sent {
					suite.Equal(logoURI, meta["logo_uri"])
				} else {
					suite.NotContains(meta, "logo_uri")
				}
			})
		}
	}

	req, err := buildRequestObject(testRequestConfig(), testRequestParams(suite.T()))
	suite.Require().NoError(err)
	suite.NotContains(req["client_metadata"], "client_name")
}

// A wallet cannot resolve an i18n reference, so the application name is resolved to its translation
// in the system default language, and left out when it has none.
func (suite *OpenID4VPServiceTestSuite) TestResolveClientName() {
	svc, _, _ := newTestServiceWithDefs(suite.T(), newPIDBuilder(suite.T()))
	ctx := context.Background()

	suite.Run("plain name", func() {
		svc.i18nProvider = nil
		suite.Equal("Shop", svc.resolveClientName(ctx, "Shop"))
		suite.Equal("", svc.resolveClientName(ctx, ""))
	})

	for _, name := range []string{"{{t(custom:app.123.name)}}", "{{ t(custom:app.123.name) }}"} {
		suite.Run("translated "+name, func() {
			i18n := i18nprovidermock.NewI18nProviderMock(suite.T())
			i18n.EXPECT().ResolveTranslations(ctx, "en-US", "custom").Return(&providers.LanguageTranslationsResponse{
				Language:     "en-US",
				Translations: map[string]map[string]string{"custom": {"app.123.name": "Shop"}},
			}, nil)
			svc.i18nProvider = i18n
			suite.Equal("Shop", svc.resolveClientName(ctx, name))
		})
	}

	suite.Run("no translation", func() {
		i18n := i18nprovidermock.NewI18nProviderMock(suite.T())
		i18n.EXPECT().ResolveTranslations(ctx, "en-US", "custom").Return(&providers.LanguageTranslationsResponse{
			Language:     "en-US",
			Translations: map[string]map[string]string{},
		}, nil)
		svc.i18nProvider = i18n
		suite.Equal("", svc.resolveClientName(ctx, "{{t(custom:app.123.name)}}"))
	})

	suite.Run("resolution error", func() {
		i18n := i18nprovidermock.NewI18nProviderMock(suite.T())
		i18n.EXPECT().ResolveTranslations(ctx, "en-US", "custom").Return(nil, &tidcommon.InternalServerError)
		svc.i18nProvider = i18n
		suite.Equal("", svc.resolveClientName(ctx, "{{t(custom:app.123.name)}}"))
	})

	suite.Run("no i18n provider", func() {
		svc.i18nProvider = nil
		suite.Equal("", svc.resolveClientName(ctx, "{{t(custom:app.123.name)}}"))
	})
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectEphemeralKeyMatchesInput() {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	params := requestParams{
		Nonce: "n", State: "s", EphemeralKey: &key.PublicKey,
	}
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	clientMetadata := req["client_metadata"].(map[string]interface{})
	jwks := clientMetadata["jwks"].(map[string]interface{})
	jwk := jwks["keys"].([]interface{})[0].(map[string]interface{})

	// The advertised JWK coordinates must match the EC public key the wallet
	// will encrypt to.
	raw, err := key.PublicKey.Bytes()
	suite.Require().NoError(err)
	suite.Require().Len(raw, 65)
	suite.Equal(base64.RawURLEncoding.EncodeToString(raw[1:33]), jwk["x"])
	suite.Equal(base64.RawURLEncoding.EncodeToString(raw[33:]), jwk["y"])
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectVerifierInfoAndOverrides() {
	cfg := testRequestConfig()
	cfg.Audience = "https://wallet.example"
	cfg.Validity = 10 * time.Minute
	cfg.ResponseEncValues = []string{"A128GCM", "A256GCM"}
	cfg.VerifierInfo = []interface{}{map[string]interface{}{"registration": "cert"}}

	params := testRequestParams(suite.T())
	req, err := buildRequestObject(cfg, params)
	suite.Require().NoError(err)

	suite.Equal("https://wallet.example", req["aud"])
	suite.Equal(int64(1_700_000_000)+int64((10*time.Minute).Seconds()), req["exp"])
	suite.Contains(req, "verifier_info")

	meta := req["client_metadata"].(map[string]interface{})
	suite.Equal([]string{"A128GCM", "A256GCM"}, meta["encrypted_response_enc_values_supported"])
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectValidation() {
	valid := testRequestParams(suite.T())
	tests := map[string]struct {
		cfg    requestConfig
		params requestParams
	}{
		"missing client_id":    {requestConfig{ResponseURI: "https://x"}, valid},
		"missing response_uri": {requestConfig{ClientID: "x509_hash:x"}, valid},
		"missing nonce":        {testRequestConfig(), requestParams{State: "s", EphemeralKey: valid.EphemeralKey}},
		"missing ephemeral":    {testRequestConfig(), requestParams{Nonce: "n", State: "s"}},
	}
	for name, tc := range tests {
		suite.Run(name, func() {
			_, err := buildRequestObject(tc.cfg, tc.params)
			suite.ErrorIs(err, ErrPolicy)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestEcdsaPublicKeyToEncJWKCurves() {
	cases := []struct {
		name     string
		curve    elliptic.Curve
		expected string
	}{
		{"P-256", elliptic.P256(), "P-256"},
		{"P-384", elliptic.P384(), "P-384"},
		{"P-521", elliptic.P521(), "P-521"},
	}
	for _, c := range cases {
		suite.Run(c.name, func() {
			key, err := ecdsa.GenerateKey(c.curve, rand.Reader)
			suite.Require().NoError(err)
			jwk, err := ecdsaPublicKeyToEncJWK(&key.PublicKey)
			suite.Require().NoError(err)
			suite.Equal("EC", jwk["kty"])
			suite.Equal(c.expected, jwk["crv"])
			expectedKid, err := jws.ComputeJKT(jwk)
			suite.Require().NoError(err)
			suite.Equal(expectedKid, jwk["kid"])
			suite.NotEmpty(jwk["x"])
			suite.NotEmpty(jwk["y"])
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestEcdsaPublicKeyToEncJWKKidDiffersPerKey() {
	key1, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	key2, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	suite.Require().NoError(err)
	jwk1, err := ecdsaPublicKeyToEncJWK(&key1.PublicKey)
	suite.Require().NoError(err)
	jwk2, err := ecdsaPublicKeyToEncJWK(&key2.PublicKey)
	suite.Require().NoError(err)
	suite.True(jws.IsValidJKT(jwk1["kid"].(string)))
	suite.NotEqual(jwk1["kid"], jwk2["kid"])
}

func (suite *OpenID4VPServiceTestSuite) TestEcdsaPublicKeyToEncJWKUnsupportedCurve() {
	key, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	suite.Require().NoError(err)
	_, err = ecdsaPublicKeyToEncJWK(&key.PublicKey)
	suite.ErrorIs(err, ErrPolicy)
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectSerialises() {
	params := testRequestParams(suite.T())
	req, err := buildRequestObject(testRequestConfig(), params)
	suite.Require().NoError(err)

	raw, err := json.Marshal(req)
	suite.Require().NoError(err)
	suite.Contains(string(raw), `"dcql_query"`)
	suite.Contains(string(raw), `"response_mode":"direct_post.jwt"`)
}

// credentialID is the DCQL credential query id used across the package's tests
// (not a credential or secret — gosec false positive).
const credentialID = "pid-sd-jwt" //nolint:gosec // DCQL query id, not a credential

const (
	testVCT         = "urn:eudi:pid:de:1"
	testNonce       = "n-0S6_WzA2Mj"
	testIssuer      = "https://pid.bundesdruckerei.de"
	testClientID    = "test-verifier"
	testAudience    = testClientID
	testIssuerURL   = "https://verifier.example"
	testRequestURL  = testIssuerURL + requestURIPath
	testResponseURL = testIssuerURL + responseURIPath
)

// pidBuilder assembles valid SD-JWT PID credentials backed by a generated
// root CA and issuer certificate, for use as test fixtures.
type pidBuilder struct {
	t          *testing.T
	issuerKey  *ecdsa.PrivateKey
	issuerCert *x509.Certificate
	holderKey  *ecdsa.PrivateKey
	rootCert   *x509.Certificate
}

func newPIDBuilder(t *testing.T) *pidBuilder {
	t.Helper()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-root"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		SubjectKeyId:          []byte{1, 2, 3, 4},
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	require.NoError(t, err)
	rootCert, err := x509.ParseCertificate(rootDER)
	require.NoError(t, err)

	issuerKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	issuerTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "test-issuer"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(10 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		SubjectKeyId:          []byte{5, 6, 7, 8},
		URIs:                  []*url.URL{{Scheme: "https", Host: "pid.bundesdruckerei.de"}},
	}
	issuerDER, err := x509.CreateCertificate(rand.Reader, issuerTmpl, rootCert, &issuerKey.PublicKey, rootKey)
	require.NoError(t, err)
	issuerCert, err := x509.ParseCertificate(issuerDER)
	require.NoError(t, err)

	holderKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	return &pidBuilder{
		t:          t,
		issuerKey:  issuerKey,
		issuerCert: issuerCert,
		holderKey:  holderKey,
		rootCert:   rootCert,
	}
}

func (b *pidBuilder) trustStore() truststore.TrustStoreInterface {
	b.t.Helper()
	path := filepath.Join(b.t.TempDir(), "root.pem")
	require.NoError(b.t, os.WriteFile(path,
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b.rootCert.Raw}), 0o600))
	store, err := truststore.Initialize([]engineconfig.TrustedAnchorEntry{{Name: "test-root", CertFile: path}}, "")
	require.NoError(b.t, err)
	return store
}

// rootAnchors returns the builder's root certificate keyed by its base64url SubjectKeyId.
func (b *pidBuilder) rootAnchors() map[string]*x509.Certificate {
	return map[string]*x509.Certificate{base64.RawURLEncoding.EncodeToString(b.rootCert.SubjectKeyId): b.rootCert}
}

func (b *pidBuilder) verifiers() verifier.VCVerifierRegistryInterface {
	b.t.Helper()
	return verifier.Initialize(b.trustStore(), verifier.Config{Leeway: 30 * time.Second, RequireExpClaim: true})
}

// build creates a valid SD-JWT PID presentation disclosing claims, with a Key
// Binding JWT signed by the holder key using the given nonce.
func (b *pidBuilder) build(nonce string, claims map[string]interface{}) string {
	b.t.Helper()
	now := time.Now()
	return b.buildWithValidity(nonce, claims, now, now.Add(time.Hour), time.Time{})
}

// buildWithValidity is build with explicit issuer iat and exp, and nbf when non-zero.
// A zero exp omits the claim. The Key Binding JWT is always fresh.
func (b *pidBuilder) buildWithValidity(
	nonce string, claims map[string]interface{}, iat, exp, nbf time.Time,
) string {
	b.t.Helper()

	raw, err := b.holderKey.PublicKey.Bytes()
	require.NoError(b.t, err)
	require.Len(b.t, raw, 65)
	cnf := map[string]interface{}{
		"kty": "EC", "crv": "P-256",
		"x": base64.RawURLEncoding.EncodeToString(raw[1:33]),
		"y": base64.RawURLEncoding.EncodeToString(raw[33:]),
	}
	var alwaysVisible map[string]interface{}
	if !nbf.IsZero() {
		alwaysVisible = map[string]interface{}{"nbf": nbf.Unix()}
	}

	combined, _, err := sdjwt.Issue(sdjwt.IssueParams{
		Header: map[string]interface{}{
			"alg": "ES256", "typ": "dc+sd-jwt",
			"x5c": []string{base64.StdEncoding.EncodeToString(b.issuerCert.Raw)},
		},
		Issuer:          testIssuer,
		VCT:             testVCT,
		IssuedAt:        iat,
		ExpiresAt:       exp,
		SelectiveClaims: claims,
		AlwaysVisible:   alwaysVisible,
		ConfirmationJWK: cnf,
	}, func(signingInput string) ([]byte, error) {
		h := sha256.Sum256([]byte(signingInput))
		r, s, signErr := ecdsa.Sign(rand.Reader, b.issuerKey, h[:])
		if signErr != nil {
			return nil, signErr
		}
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
		return sig, nil
	})
	require.NoError(b.t, err)

	sdHash := sha256.Sum256([]byte(combined))
	kbHeader, _ := json.Marshal(map[string]interface{}{"alg": "ES256", "typ": "kb+jwt"})
	kbPayload, _ := json.Marshal(map[string]interface{}{
		"aud":     testAudience,
		"nonce":   nonce,
		"iat":     time.Now().Unix(),
		"sd_hash": base64.RawURLEncoding.EncodeToString(sdHash[:]),
	})
	kbInput := base64.RawURLEncoding.EncodeToString(kbHeader) + "." +
		base64.RawURLEncoding.EncodeToString(kbPayload)
	h := sha256.Sum256([]byte(kbInput))
	r, s, err := ecdsa.Sign(rand.Reader, b.holderKey, h[:])
	require.NoError(b.t, err)
	kbSig := make([]byte, 64)
	r.FillBytes(kbSig[:32])
	s.FillBytes(kbSig[32:])

	return combined + kbInput + "." + base64.RawURLEncoding.EncodeToString(kbSig)
}

// testVerifier wraps the verification path for use in table-driven tests.
type testVerifier struct {
	vcVerifier providers.VCVerifierProvider
	query      providers.DCQLCredentialQuery
}

func newTestVerifier(t *testing.T, b *pidBuilder, query providers.DCQLCredentialQuery) *testVerifier {
	t.Helper()
	vcVerifier, err := b.verifiers().GetVerifier(verifier.FormatSDJWTVC)
	require.NoError(t, err)
	return &testVerifier{vcVerifier: vcVerifier, query: query}
}

func (v *testVerifier) verifyResponse(body []byte, credID, nonce string) (*VerifiedPresentation, error) {
	resp, err := parseAuthorizationResponse(body)
	if err != nil {
		return nil, err
	}
	presentation, err := resp.presentationFor(credID)
	if err != nil {
		return nil, err
	}
	return verifyPresentation(context.Background(), v.vcVerifier, presentation, nonce, testAudience,
		v.query, testEngineConfig(), &providers.VCVerifierClientConfig{})
}

// defaultQuery returns the PID credential query requesting given_name, family_name and birthdate.
func defaultQuery() providers.DCQLCredentialQuery {
	return testVerifierConfig("given_name", "family_name", "birthdate").DCQL.Credentials[0]
}

// responseBody wraps a presentation in a DCQL OpenID4VP authorization response.
func responseBody(t *testing.T, presentation, state string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]interface{}{
		"state":    state,
		"vp_token": map[string]interface{}{credentialID: []string{presentation}},
	})
	require.NoError(t, err)
	return body
}

func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_StringAndObjectPresentations() {
	resp, err := parseAuthorizationResponse(
		[]byte(`{"state":"st","vp_token":{"pid-sd-jwt":["pres-a", {"id":9007199254740993}]}}`))
	suite.Require().NoError(err)
	suite.Equal("st", resp.State)
	suite.Equal([]json.RawMessage{
		json.RawMessage(`"pres-a"`), json.RawMessage(`{"id":9007199254740993}`),
	}, resp.Presentations[credentialID])
}

// Wallets built on earlier OpenID4VP drafts send a single presentation string without the array.
func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_BareStringBecomesList() {
	resp, err := parseAuthorizationResponse([]byte(`{"vp_token":{"pid-sd-jwt":"pres"}}`))
	suite.Require().NoError(err)
	suite.Equal([]json.RawMessage{json.RawMessage(`"pres"`)}, resp.Presentations[credentialID])
}

func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_Errors() {
	cases := map[string][]byte{
		"not json":         []byte(`{not-json`),
		"missing vp_token": []byte(`{"state":"st"}`),
		"bad presentation": []byte(`{"vp_token":{"pid-sd-jwt":123}}`),
		"bare object":      []byte(`{"vp_token":{"pid-sd-jwt":{"proof":{}}}}`),
		"null":             []byte(`{"vp_token":{"pid-sd-jwt":null}}`),
		"empty array":      []byte(`{"vp_token":{"pid-sd-jwt":[]}}`),
		"number element":   []byte(`{"vp_token":{"pid-sd-jwt":["pres",123]}}`),
		"null element":     []byte(`{"vp_token":{"pid-sd-jwt":[null]}}`),
		"array element":    []byte(`{"vp_token":{"pid-sd-jwt":[["pres"]]}}`),
		"vp_token number":  []byte(`{"vp_token":123}`),
	}
	for name, body := range cases {
		suite.Run(name, func() {
			_, err := parseAuthorizationResponse(body)
			suite.ErrorIs(err, ErrInvalidResponse)
		})
	}
}

// A Presentation Exchange response carries a single, un-keyed presentation
// string; it is parsed and resolvable for the requested credential id.
func (suite *OpenID4VPServiceTestSuite) TestParseAuthorizationResponse_RejectsNonDCQL() {
	// A non-keyed vp_token (a bare presentation string, as the removed DIF
	// Presentation Exchange format used) is rejected: OpenID4VP 1.0 requires a
	// DCQL object keyed by credential id.
	_, err := parseAuthorizationResponse([]byte(`{"state":"st","vp_token":"sd-jwt~disc~kb~"}`))
	suite.Require().Error(err)
	suite.ErrorIs(err, ErrInvalidResponse)
}

func (suite *OpenID4VPServiceTestSuite) TestPresentationLookup() {
	resp := &authorizationResponse{Presentations: map[string][]json.RawMessage{
		credentialID: {json.RawMessage(`"only-one"`)},
		"ambiguous":  {json.RawMessage(`"a"`), json.RawMessage(`"b"`)},
		"empty":      {},
	}}

	got, err := resp.presentationFor(credentialID)
	suite.Require().NoError(err)
	suite.Equal(json.RawMessage(`"only-one"`), got)

	// The query never sets multiple, so more than one presentation is rejected.
	_, err = resp.presentationFor("ambiguous")
	suite.ErrorIs(err, ErrInvalidResponse)

	_, err = resp.presentationFor("missing")
	suite.ErrorIs(err, ErrInvalidResponse)

	_, err = resp.presentationFor("empty")
	suite.ErrorIs(err, ErrInvalidResponse)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_HappyPath() {
	b := newPIDBuilder(suite.T())
	v := newTestVerifier(suite.T(), b, defaultQuery())
	presentation := b.build(testNonce, map[string]interface{}{
		"given_name":  "Erika",
		"family_name": "Mustermann",
		"birthdate":   "1984-01-26",
	})
	body := responseBody(suite.T(), presentation, "state-123")

	pid, err := v.verifyResponse(body, credentialID, testNonce)
	suite.Require().NoError(err)
	suite.Equal("Erika", pid.Claims["given_name"])
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_PropagatesVerificationFailure() {
	b := newPIDBuilder(suite.T())
	v := newTestVerifier(suite.T(), b, defaultQuery())
	presentation := b.build("issued-nonce", map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body := responseBody(suite.T(), presentation, "state-123")

	_, err := v.verifyResponse(body, credentialID, "expected-nonce")
	suite.ErrorIs(err, verifier.ErrInvalidCredential)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_MissingCredential() {
	b := newPIDBuilder(suite.T())
	v := newTestVerifier(suite.T(), b, defaultQuery())
	presentation := b.build(testNonce, map[string]interface{}{"given_name": "Erika", "family_name": "M"})
	body := responseBody(suite.T(), presentation, "state-123")

	_, err := v.verifyResponse(body, "other-credential", testNonce)
	suite.ErrorIs(err, ErrInvalidResponse)
}

// queryWithValues returns the default query with the allowed values set on the named claim.
func queryWithValues(claim string, values ...interface{}) providers.DCQLCredentialQuery {
	q := defaultQuery()
	for i := range q.Claims {
		if q.Claims[i].Path[0] == claim {
			q.Claims[i].Values = values
		}
	}
	return q
}

// Allowed claim values in the DCQL query are enforced on the verified claims, and an
// undisclosed constrained optional claim does not fail the claim sets.
func (suite *OpenID4VPServiceTestSuite) TestVerifyResponse_ClaimValues() {
	b := newPIDBuilder(suite.T())
	build := func() string {
		return b.build(testNonce, map[string]interface{}{
			"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
		})
	}

	suite.Run("value outside allowed set rejected", func() {
		v := newTestVerifier(suite.T(), b, queryWithValues("given_name", "Max"))
		_, err := v.verifyResponse(responseBody(suite.T(), build(), "s"), credentialID, testNonce)
		suite.ErrorIs(err, verifier.ErrUnexpectedClaimValue)
		suite.Equal(ErrorVerificationFailed.Code, toServiceError(err).Code)
	})

	suite.Run("value in allowed set accepted", func() {
		v := newTestVerifier(suite.T(), b, queryWithValues("given_name", "Max", "Erika"))
		_, err := v.verifyResponse(responseBody(suite.T(), build(), "s"), credentialID, testNonce)
		suite.Require().NoError(err)
	})

	suite.Run("undisclosed constrained optional claim ignored", func() {
		q := defaultQuery()
		for i := range q.Claims {
			q.Claims[i].ID = fmt.Sprintf("claim_%d", i)
		}
		q.Claims = append(q.Claims, providers.DCQLClaimsQuery{
			ID: "claim_3", Path: []interface{}{"nationality"}, Values: []interface{}{"DE"},
		})
		q.ClaimSets = [][]string{{"claim_0", "claim_1", "claim_2", "claim_3"}, {"claim_0", "claim_1", "claim_2"}}
		v := newTestVerifier(suite.T(), b, q)
		_, err := v.verifyResponse(responseBody(suite.T(), build(), "s"), credentialID, testNonce)
		suite.Require().NoError(err)
	})
}

// stubResultTokenIssuer returns a mock JWT service that emits an unsigned JWT, so
// API tests can decode and assert on the payload without standing up a real signer.
func stubResultTokenIssuer(t *testing.T) *jwtmock.JWTServiceInterfaceMock {
	t.Helper()
	jwtSvc := jwtmock.NewJWTServiceInterfaceMock(t)
	jwtSvc.EXPECT().GenerateJWT(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ string, _ string, _ int64,
			claims map[string]interface{}, _ string, _ string) (string, int64, *tidcommon.ServiceError) {
			payload, _ := json.Marshal(claims)
			header, _ := json.Marshal(map[string]string{"alg": "none", "typ": "JWT"})
			token := base64.RawURLEncoding.EncodeToString(header) + "." +
				base64.RawURLEncoding.EncodeToString(payload) + "."
			return token, 0, nil
		}).Maybe()
	return jwtSvc
}

// failingResultTokenIssuer returns a mock JWT service whose GenerateJWT always fails.
func failingResultTokenIssuer(t *testing.T) *jwtmock.JWTServiceInterfaceMock {
	t.Helper()
	jwtSvc := jwtmock.NewJWTServiceInterfaceMock(t)
	jwtSvc.EXPECT().GenerateJWT(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Return("", int64(0), &tidcommon.InternalServerError).Maybe()
	return jwtSvc
}

// decodeFakeToken decodes the payload of a token produced by stubResultTokenIssuer.
func decodeFakeToken(t *testing.T, token string) map[string]interface{} {
	t.Helper()
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims map[string]interface{}
	require.NoError(t, json.Unmarshal(payload, &claims))
	return claims
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusUnknownTxn() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)

	ts, svcErr := svc.GetResult(context.Background(), "no-such-txn")
	suite.Nil(ts)
	suite.NotNil(svcErr)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusPending() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusPending, ts.Status)
	suite.Empty(ts.ResultToken)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusFailed() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusFailed
	store[init.State].FailureReason = "untrusted_issuer"

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusFailed, ts.Status)
	suite.Equal("untrusted_issuer", ts.FailureReason)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusExpired() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	store[init.State].ExpiresAt = time.Now().Add(-time.Minute)

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusExpired, ts.Status)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusCompletedWithIssuer() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, store := newTestService(t, b)
	svc.jwtSvc = stubResultTokenIssuer(t)
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{
		Subject: "sub",
		Claims:  map[string]interface{}{"sub": "sub", "given_name": "Erika"},
	}

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, ts.Status)
	suite.NotEmpty(ts.ResultToken)

	claims := decodeFakeToken(t, ts.ResultToken)
	suite.Equal(testIssuerURL, claims["aud"])
	suite.Equal(init.State, claims["jti"])
	suite.Equal(init.State, claims["txn"])
	suite.Equal("sub", claims["subject"])
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusCompletedNoIssuer() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{Claims: map[string]interface{}{"sub": "sub"}}

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(ts)
	suite.NotNil(svcErr)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusCompletedIssuerError() {
	t := suite.T()
	b := newPIDBuilder(t)
	svc, store := newTestService(t, b)
	svc.jwtSvc = failingResultTokenIssuer(t)
	svc.issuerURL = testIssuerURL

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	store[init.State].Status = StatusCompleted
	store[init.State].Result = &VerifiedPresentation{Claims: map[string]interface{}{"sub": "sub"}}

	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(ts)
	suite.NotNil(svcErr)
}

func (suite *OpenID4VPServiceTestSuite) TestGetStatusUnknownStatusValue() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	store[init.State].Status = Status("BOGUS")

	// GetResult passes unknown status values through without erroring.
	ts, svcErr := svc.GetResult(context.Background(), init.State)
	suite.Nil(svcErr)
	suite.Equal(Status("BOGUS"), ts.Status)
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateSaveRequestStateFails() {
	b := newPIDBuilder(suite.T())
	svc, _ := newTestService(suite.T(), b)
	store := newOpenID4VPStoreInterfaceMock(suite.T())
	store.EXPECT().SaveRequestState(mock.Anything, mock.Anything).Return(errors.New("store down"))
	svc.store = store

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Nil(init)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestDeriveClientID() {
	certDER := newTestSigningCertDER(suite.T(), "verifier.example", "alt.verifier.example")
	x5c := []string{base64.StdEncoding.EncodeToString(certDER)}
	hash := sha256.Sum256(certDER)

	for _, tc := range []struct {
		name     string
		scheme   providers.ClientIDScheme
		x5c      []string
		expected string
	}{
		{"pre-registered has no prefix", providers.ClientIDSchemePreRegistered, nil, "my-id"},
		{"x509_hash", providers.ClientIDSchemeX509Hash, x5c,
			"x509_hash:" + base64.RawURLEncoding.EncodeToString(hash[:])},
		{"x509_san_dns", providers.ClientIDSchemeX509SanDNS, x5c, "x509_san_dns:verifier.example"},
		{"empty scheme defaults to x509_san_dns", "", x5c, "x509_san_dns:verifier.example"},
		{"redirect_uri", providers.ClientIDSchemeRedirectURI, nil, "redirect_uri:" + testResponseURL},
	} {
		suite.Run(tc.name, func() {
			clientID, err := deriveClientID(tc.scheme, "my-id", tc.x5c, testResponseURL)
			suite.Require().NoError(err)
			suite.Equal(tc.expected, clientID)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestDeriveClientIDErrors() {
	noSANCert := []string{base64.StdEncoding.EncodeToString(newTestSigningCertDER(suite.T()))}
	notACert := []string{base64.StdEncoding.EncodeToString([]byte("not-a-certificate"))}

	for _, tc := range []struct {
		name   string
		scheme providers.ClientIDScheme
		x5c    []string
		errMsg string
	}{
		{"preregistered without prefix is unsupported", "preregistered", nil, "unsupported client_id_scheme"},
		{"x509_hash empty chain", "x509_hash", nil, "signing certificate chain is empty"},
		{"x509_hash bad base64", "x509_hash", []string{"%%%"}, "failed to decode signing certificate"},
		{"x509_san_dns empty chain", "x509_san_dns", nil, "signing certificate chain is empty"},
		{"x509_san_dns unparsable certificate", "x509_san_dns", notACert, "failed to parse signing certificate"},
		{"x509_san_dns without DNS SAN", "x509_san_dns", noSANCert, "no DNS SAN entries"},
		{"unsupported scheme", "did", nil, "unsupported client_id_scheme"},
	} {
		suite.Run(tc.name, func() {
			clientID, err := deriveClientID(tc.scheme, "my-id", tc.x5c, testResponseURL)
			suite.Empty(clientID)
			suite.ErrorContains(err, tc.errMsg)
		})
	}

	suite.Run("pre-registered without client_id", func() {
		clientID, err := deriveClientID(providers.ClientIDSchemePreRegistered, "", nil, testResponseURL)
		suite.Empty(clientID)
		suite.ErrorContains(err, "client_id is required")
	})
}

// newSingleStateStore returns a store mock that serves rs for every lookup.
func newSingleStateStore(t *testing.T, rs *RequestState) *openID4VPStoreInterfaceMock {
	t.Helper()
	m := newOpenID4VPStoreInterfaceMock(t)
	m.EXPECT().GetRequestState(mock.Anything, rs.State).RunAndReturn(
		func(context.Context, string) (*RequestState, bool) {
			cp := *rs
			return &cp, true
		}).Maybe()
	return m
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectRejectsAnsweredState() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusReceived

	_, svcErr = svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorUnknownState.Code, svcErr.Code)
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectCanBeFetchedAgainWhileStarted() {
	b := newPIDBuilder(suite.T())
	svc, store := newTestService(suite.T(), b)

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	first, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)
	suite.Equal(StatusStarted, store[init.State].Status)
	revision := store[init.State].Revision

	second, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)
	suite.Equal(StatusStarted, store[init.State].Status)
	suite.Equal(revision, store[init.State].Revision)

	firstClaims := decodeJWTPayload(suite.T(), first)
	secondClaims := decodeJWTPayload(suite.T(), second)
	suite.Equal(firstClaims["nonce"], secondClaims["nonce"])
	suite.Equal(firstClaims["state"], secondClaims["state"])
	suite.Equal(firstClaims["client_metadata"], secondClaims["client_metadata"])
}

func (suite *OpenID4VPServiceTestSuite) TestRequestObjectMarkStartedFailures() {
	for _, tc := range []struct {
		name     string
		swapped  bool
		err      error
		expected string
	}{
		{"store error", false, errors.New("store down"), tidcommon.InternalServerError.Code},
		{"lost race", false, nil, ErrorUnknownState.Code},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, entries := newTestService(suite.T(), b)
			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)

			store := newSingleStateStore(suite.T(), entries[init.State])
			store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).
				Return(tc.swapped, tc.err)
			svc.store = store

			jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
			suite.Empty(jar)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expected, svcErr.Code)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestBuildRequestObjectRequiresCredentialQuery() {
	cfg := testRequestConfig()
	cfg.DCQL = providers.DCQLQuery{}
	_, err := buildRequestObject(cfg, testRequestParams(suite.T()))
	suite.ErrorIs(err, ErrPolicy)
	suite.ErrorContains(err, "at least one credential query")
}

func (suite *OpenID4VPServiceTestSuite) TestVerifySubject() {
	sub, err := verifySubject(providers.VerifiedCredential{Subject: "s-1", KeyBindingThumbprint: "jkt-1"})
	suite.Require().NoError(err)
	suite.Equal("s-1", sub)

	sub, err = verifySubject(providers.VerifiedCredential{KeyBindingThumbprint: "jkt-1"})
	suite.Require().NoError(err)
	suite.Equal(keyThumbprintURNPrefix+"jkt-1", sub)

	sub, err = verifySubject(providers.VerifiedCredential{})
	suite.ErrorIs(err, verifier.ErrInvalidCredential)
	suite.Equal(ErrorVerificationFailed.Code, toServiceError(err).Code)

	// A credential without the configured subject claim is a verification failure, not a server error.
	missing := fmt.Errorf("%w: personal.id", verifier.ErrMissingSubjectClaim)
	suite.Equal(ErrorVerificationFailed.Code, toServiceError(missing).Code)
	suite.Empty(sub)

	// A claim value outside the query's allowed values is a verification failure.
	disallowed := fmt.Errorf("%w: nationality", verifier.ErrUnexpectedClaimValue)
	suite.Equal(ErrorVerificationFailed.Code, toServiceError(disallowed).Code)

	// Missing expected audience or nonce is a server-side fault, not a verification failure.
	suite.Equal(tidcommon.InternalServerError.Code, toServiceError(sdjwt.ErrInvalidVerifyOptions).Code)
}

// SubmitResponse does not overwrite a request state that another writer changed after it claimed it.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponsePersistFailures() {
	for _, tc := range []struct {
		name     string
		err      error
		expected string
	}{
		{"store error", errors.New("store down"), tidcommon.InternalServerError.Code},
		{"lost race", nil, ErrorUnknownState.Code},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, entries := newTestService(suite.T(), b)
			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			rs := entries[init.State]

			presentation := b.build(rs.Nonce, map[string]interface{}{
				"given_name": "Erika", "family_name": "Mustermann", "birthdate": "1984-01-26",
			})
			body, err := json.Marshal(map[string]interface{}{
				"state":    init.State,
				"vp_token": map[string]interface{}{credentialID: []string{presentation}},
			})
			suite.Require().NoError(err)
			jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)

			rs.Status = StatusStarted
			store := newSingleStateStore(suite.T(), rs)
			store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).Return(true, nil).Once()
			store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).Return(false, tc.err).Once()
			if tc.err != nil {
				// A store error marks the request failed, so the browser polling it stops waiting.
				store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.MatchedBy(func(st *RequestState) bool {
					return st.Status == StatusFailed && st.Result == nil
				})).Return(true, nil).Once()
			}
			svc.store = store

			vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
			suite.Nil(vp)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expected, svcErr.Code)
		})
	}
}

// A failure is not recorded over a request state that another writer changed after it was loaded.
func (suite *OpenID4VPServiceTestSuite) TestFailDoesNotOverwriteConcurrentWrite() {
	b := newPIDBuilder(suite.T())
	svc, entries := newTestService(suite.T(), b)
	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	stale := *entries[init.State]
	entries[init.State].Status = StatusCompleted
	entries[init.State].Revision = nextRevision(stale.Revision)

	err := svc.fail(context.Background(), &stale, ErrInvalidResponse)
	suite.ErrorIs(err, ErrInvalidResponse)
	suite.Equal(StatusCompleted, entries[init.State].Status)
	suite.Empty(entries[init.State].FailureReason)
}

// Each successful write advances the revision, so a later write with the old revision is rejected.
func (suite *OpenID4VPServiceTestSuite) TestRequestObjectAdvancesRevision() {
	b := newPIDBuilder(suite.T())
	svc, entries := newTestService(suite.T(), b)
	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	stale := *entries[init.State]

	_, svcErr = svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)
	suite.Equal(StatusStarted, entries[init.State].Status)
	suite.Equal("1", entries[init.State].Revision)

	stale.Status = StatusFailed
	swapped, err := svc.store.CompareAndSwapRequestState(context.Background(), &stale)
	suite.Require().NoError(err)
	suite.False(swapped)
	suite.Equal(StatusStarted, entries[init.State].Status)
}

// Two concurrent wallet responses read the same started state; only the one that claims it is verified.
func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseClaimFailures() {
	for _, tc := range []struct {
		name     string
		err      error
		expected string
	}{
		{"store error", errors.New("store down"), tidcommon.InternalServerError.Code},
		{"lost race", nil, ErrorUnknownState.Code},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, entries := newTestService(suite.T(), b)
			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			rs := entries[init.State]
			rs.Status = StatusStarted

			store := newSingleStateStore(suite.T(), rs)
			store.EXPECT().CompareAndSwapRequestState(mock.Anything, mock.Anything).Return(false, tc.err).Once()
			svc.store = store

			vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: "x.y.z.a.b"})
			suite.Nil(vp)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expected, svcErr.Code)
		})
	}
}

// A wallet-reported error is accepted only before the wallet has answered.
func (suite *OpenID4VPServiceTestSuite) TestSubmitErrorRejectsAnsweredState() {
	for _, status := range []Status{
		StatusReceived, StatusVerified, StatusUserCodeIssued, StatusCompleted, StatusFailed,
	} {
		suite.Run(string(status), func() {
			b := newPIDBuilder(suite.T())
			svc, store := newTestService(suite.T(), b)
			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			store[init.State].Status = status

			svcErr = svc.SubmitError(context.Background(), init.State, "access_denied", "")
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorUnknownState.Code, svcErr.Code)
			suite.Equal(status, store[init.State].Status)
		})
	}
}

// decodeJWTPayload returns the payload claims of a compact JWS.
func decodeJWTPayload(t *testing.T, token string) map[string]interface{} {
	t.Helper()
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	require.NoError(t, err)
	var claims map[string]interface{}
	require.NoError(t, json.Unmarshal(payloadJSON, &claims))
	return claims
}

// submitPresentation initiates a request for testDefinitionID, marks it started and posts a
// presentation disclosing claims as a direct_post.jwt response.
func (suite *OpenID4VPServiceTestSuite) submitPresentation(
	svc *openid4vpService, store map[string]*RequestState, b *pidBuilder, claims map[string]interface{},
) (*Initiation, *VerifiedPresentation, *tidcommon.ServiceError) {
	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	store[init.State].Status = StatusStarted
	rs := store[init.State]

	body, err := json.Marshal(map[string]interface{}{
		"state":    init.State,
		"vp_token": map[string]interface{}{credentialID: []string{b.build(rs.Nonce, claims)}},
	})
	suite.Require().NoError(err)
	jweToken := fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)
	vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{Response: jweToken})
	return init, vp, svcErr
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRejectsUnrequestedDisclosure() {
	b := newPIDBuilder(suite.T())
	svc, store, defs := newTestServiceWithDefs(suite.T(), b)
	defs[testDefinitionID] = testVerifierConfig("given_name")

	init, vp, svcErr := suite.submitPresentation(svc, store, b, map[string]interface{}{
		"given_name": "Erika", "email": "erika@example.com",
	})
	suite.Nil(vp)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
	suite.Equal(StatusFailed, store[init.State].Status)
	suite.Contains(store[init.State].FailureReason, "email")
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseReturnsOnlyHolderClaims() {
	b := newPIDBuilder(suite.T())
	svc, store, defs := newTestServiceWithDefs(suite.T(), b)
	defs[testDefinitionID] = testVerifierConfig("given_name")

	_, vp, svcErr := suite.submitPresentation(svc, store, b, map[string]interface{}{"given_name": "Erika"})
	suite.Require().Nil(svcErr)
	suite.Equal(map[string]interface{}{"given_name": "Erika"}, vp.Claims)
	suite.Equal([]string{testVCT}, vp.Type)
	suite.NotEmpty(vp.KeyBindingThumbprint)
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyPresentationFlattensAndMapsClaims() {
	vcVerifier := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())
	vcVerifier.EXPECT().Verify(
		mock.Anything, json.RawMessage(`"presentation"`), mock.Anything,
	).Return(providers.VerifiedCredential{
		Issuer:  "https://issuer",
		Subject: "s-1",
		Claims: map[string]interface{}{
			"iss": "https://issuer", "vct": testVCT, "iat": 1, "exp": 2, "cnf": map[string]interface{}{},
			"sub":        "s-1",
			"given_name": "Erika",
			"address":    map[string]interface{}{"locality": "Berlin", "country": "DE"},
		},
	}, nil)

	vp, err := verifyPresentation(context.Background(), vcVerifier, json.RawMessage(`"presentation"`),
		testNonce, testAudience, providers.DCQLCredentialQuery{}, testEngineConfig(), &providers.VCVerifierClientConfig{
			ClaimMappings: map[string]string{"address.locality": "locality", "given_name": "first_name"},
		})
	suite.Require().NoError(err)
	suite.Equal("https://issuer", vp.Issuer)
	suite.Equal(map[string]interface{}{
		"sub":             "s-1",
		"first_name":      "Erika",
		"locality":        "Berlin",
		"address.country": "DE",
	}, vp.Claims)
}

func (suite *OpenID4VPServiceTestSuite) TestMapClaimsPrefersMappedName() {
	suite.Equal(map[string]interface{}{"name": "mapped"}, mapClaims(
		map[string]interface{}{"name": "unmapped", "full_name": "mapped"},
		map[string]string{"full_name": "name"}))
}

func (suite *OpenID4VPServiceTestSuite) TestVerifyPresentationKeyBindingSetting() {
	enabled, disabled := true, false
	for _, tc := range []struct {
		name     string
		override *bool
		expected bool
	}{
		{"engine default", nil, true},
		{"verifier disables", &disabled, false},
		{"verifier enables", &enabled, true},
	} {
		suite.Run(tc.name, func() {
			vcVerifier := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())
			vcVerifier.EXPECT().Verify(mock.Anything, json.RawMessage(`"presentation"`),
				mock.MatchedBy(func(p providers.VCVerifierParams) bool { return p.EnforceKeyBinding == tc.expected }),
			).Return(providers.VerifiedCredential{
				Subject: "s-1", Claims: map[string]interface{}{"sub": "s-1"},
			}, nil)

			_, err := verifyPresentation(context.Background(), vcVerifier, json.RawMessage(`"presentation"`),
				testNonce, testAudience, providers.DCQLCredentialQuery{}, testEngineConfig(),
				&providers.VCVerifierClientConfig{EnforceKeyBinding: tc.override})
			suite.Require().NoError(err)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestDirectPostResponseMode() {
	b := newPIDBuilder(suite.T())
	svc, store, defs := newTestServiceWithDefs(suite.T(), b)
	cfg := testVerifierConfig("given_name")
	cfg.ResponseMode = providers.ResponseModeDirectPost
	defs[testDefinitionID] = cfg

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)
	claims := decodeJWTPayload(suite.T(), jar)
	suite.Equal(string(providers.ResponseModeDirectPost), claims["response_mode"])
	metadata := claims["client_metadata"].(map[string]interface{})
	suite.NotContains(metadata, "jwks")
	suite.NotContains(metadata, "encrypted_response_enc_values_supported")
	suite.Equal(map[string]interface{}{
		verifier.FormatSDJWTVC: map[string]interface{}{
			"sd-jwt_alg_values": []interface{}{"ES256", "EdDSA"},
			"kb-jwt_alg_values": []interface{}{"ES256", "EdDSA"},
		},
	}, metadata["vp_formats_supported"])

	vpToken, err := json.Marshal(map[string]interface{}{
		credentialID: []string{b.build(store[init.State].Nonce, map[string]interface{}{"given_name": "Erika"})},
	})
	suite.Require().NoError(err)
	vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, walletResponse{VPToken: string(vpToken)})
	suite.Require().Nil(svcErr)
	suite.Equal("Erika", vp.Claims["given_name"])
	suite.Equal(StatusCompleted, store[init.State].Status)
}

// A custom verifier's format is the one advertised to the wallet, and an object presentation reaches that
// verifier unchanged and is kept as the validated presentation.
func (suite *OpenID4VPServiceTestSuite) TestCustomVerifierWithObjectPresentation() {
	const format = "ldp_vc"
	svc, store, defs := newTestServiceWithDefs(suite.T(), newPIDBuilder(suite.T()))
	cfg := testVerifierConfig("given_name")
	cfg.ResponseMode = providers.ResponseModeDirectPost
	cfg.DCQL.Credentials[0].Format = format
	cfg.DCQL.Credentials[0].Meta = &providers.DCQLMeta{TypeValues: [][]string{{"https://example.org/PID"}}}
	defs[testDefinitionID] = cfg

	presentation := json.RawMessage(`{"type":["VerifiablePresentation"],"id":9007199254740993}`)
	vcVerifier := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())
	vcVerifier.EXPECT().Verify(mock.Anything, presentation, mock.Anything).Return(providers.VerifiedCredential{
		Format: format, Subject: "s-1", Claims: map[string]interface{}{"given_name": "Erika"},
	}, nil).Once()
	vcVerifier.EXPECT().VPFormatParams().Return(map[string]interface{}{
		"cryptosuite_values": []string{"ecdsa-rdfc-2019"},
	}).Once()
	suite.Require().NoError(svc.verifierRegistry.Register(format, vcVerifier))

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)

	jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
	suite.Require().Nil(svcErr)
	claims := decodeJWTPayload(suite.T(), jar)
	suite.Equal(map[string]interface{}{
		format: map[string]interface{}{"cryptosuite_values": []interface{}{"ecdsa-rdfc-2019"}},
	}, claims["client_metadata"].(map[string]interface{})["vp_formats_supported"])
	query := claims["dcql_query"].(map[string]interface{})["credentials"].([]interface{})[0].(map[string]interface{})
	suite.Equal(map[string]interface{}{
		"type_values": []interface{}{[]interface{}{"https://example.org/PID"}},
	}, query["meta"])

	_, _, svcErr = svc.SubmitResponse(context.Background(), init.State,
		walletResponse{VPToken: `{"` + credentialID + `":[` + string(presentation) + `]}`})
	suite.Require().Nil(svcErr)
	suite.Equal(StatusCompleted, store[init.State].Status)
	suite.Equal(string(presentation), string(store[init.State].ValidatedVP))
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateRejectsFormatWithoutVerifier() {
	svc, store, defs := newTestServiceWithDefs(suite.T(), newPIDBuilder(suite.T()))
	defs[testDefinitionID].DCQL.Credentials[0].Format = "ldp_vc"

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Nil(init)
	suite.Equal(&tidcommon.InternalServerError, svcErr)
	suite.Empty(store, "no request is created")
}

// The verifier configuration can change to an unsupported format after the request was initiated.
func (suite *OpenID4VPServiceTestSuite) TestGetRequestObjectRejectsFormatWithoutVerifier() {
	svc, store, defs := newTestServiceWithDefs(suite.T(), newPIDBuilder(suite.T()))
	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	defs[testDefinitionID].DCQL.Credentials[0].Format = "ldp_vc"

	_, svcErr = svc.GetRequestObject(context.Background(), init.State, "")
	suite.Equal(&tidcommon.InternalServerError, svcErr)
	suite.Equal(StatusFailed, store[init.State].Status, "the polling browser sees the failure")
	suite.NotEmpty(store[init.State].FailureReason)
}

// The verifier configuration can be removed or become invalid after the request was initiated. Only a
// provider server error leaves the request open, since it may be transient.
func (suite *OpenID4VPServiceTestSuite) TestWalletEndpointsVerifierConfigFailures() {
	endpoints := []struct {
		name   string
		status Status
		call   func(svc *openid4vpService, state string) *tidcommon.ServiceError
	}{
		{"GetRequestObject", StatusPending, func(svc *openid4vpService, state string) *tidcommon.ServiceError {
			_, svcErr := svc.GetRequestObject(context.Background(), state, "")
			return svcErr
		}},
		{"SubmitResponse", StatusStarted, func(svc *openid4vpService, state string) *tidcommon.ServiceError {
			_, _, svcErr := svc.SubmitResponse(context.Background(), state, walletResponse{Response: "x"})
			return svcErr
		}},
	}
	for _, tc := range []struct {
		name       string
		cfg        *providers.VCVerifierClientConfig
		svcErr     *tidcommon.ServiceError
		wantCode   string
		wantFailed bool
	}{
		{"removed", nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "NOT-FOUND"},
			ErrorUnknownDefinition.Code, true},
		{"invalid", &providers.VCVerifierClientConfig{VerifierID: testDefinitionID}, nil,
			tidcommon.InternalServerError.Code, true},
		{"server error", nil, &tidcommon.InternalServerError, tidcommon.InternalServerError.Code, false},
	} {
		for _, endpoint := range endpoints {
			suite.Run(endpoint.name+" "+tc.name, func() {
				svc, store := newTestService(suite.T(), newPIDBuilder(suite.T()))
				init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
				suite.Require().Nil(svcErr)
				store[init.State].Status = endpoint.status
				cfgProvider := vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(suite.T())
				cfgProvider.EXPECT().GetVCVerifierClientConfigByID(mock.Anything, testDefinitionID).
					Return(tc.cfg, tc.svcErr)
				svc.verifierConfigProvider = cfgProvider

				svcErr = endpoint.call(svc, init.State)
				suite.Require().NotNil(svcErr)
				suite.Equal(tc.wantCode, svcErr.Code)
				if tc.wantFailed {
					suite.Equal(StatusFailed, store[init.State].Status)
					suite.NotEmpty(store[init.State].FailureReason)
				} else {
					suite.Equal(endpoint.status, store[init.State].Status)
				}
			})
		}
	}
}

// The response mode is fixed when the request is initiated, so a verifier configuration that changes
// it later does not affect the request object or how the wallet response is read.
func (suite *OpenID4VPServiceTestSuite) TestResponseModeKeptWhenConfigurationChanges() {
	for _, tc := range []struct {
		name    string
		initial providers.ResponseMode
		changed providers.ResponseMode
	}{
		{"direct_post.jwt changed to direct_post", providers.ResponseModeDirectPostJWT,
			providers.ResponseModeDirectPost},
		{"direct_post changed to direct_post.jwt", providers.ResponseModeDirectPost,
			providers.ResponseModeDirectPostJWT},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, store, defs := newTestServiceWithDefs(suite.T(), b)
			cfg := testVerifierConfig("given_name")
			cfg.ResponseMode = tc.initial
			defs[testDefinitionID] = cfg

			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			suite.Equal(tc.initial, store[init.State].ResponseMode)
			jar, svcErr := svc.GetRequestObject(context.Background(), init.State, "")
			suite.Require().Nil(svcErr)
			suite.Equal(string(tc.initial), decodeJWTPayload(suite.T(), jar)["response_mode"])

			cfg.ResponseMode = tc.changed
			defs[testDefinitionID] = cfg

			jar, svcErr = svc.GetRequestObject(context.Background(), init.State, "")
			suite.Require().Nil(svcErr)
			suite.Equal(string(tc.initial), decodeJWTPayload(suite.T(), jar)["response_mode"],
				"a repeated fetch carries the original response mode")

			rs := store[init.State]
			vpToken := map[string]interface{}{
				credentialID: []string{b.build(rs.Nonce, map[string]interface{}{"given_name": "Erika"})},
			}
			var resp walletResponse
			if tc.initial == providers.ResponseModeDirectPostJWT {
				body, err := json.Marshal(map[string]interface{}{"state": init.State, "vp_token": vpToken})
				suite.Require().NoError(err)
				resp.Response = fabricateResponseJWE(suite.T(), &rs.EphemeralKey.PublicKey, body)
			} else {
				token, err := json.Marshal(vpToken)
				suite.Require().NoError(err)
				resp.VPToken = string(token)
			}

			vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, resp)
			suite.Require().Nil(svcErr)
			suite.Equal("Erika", vp.Claims["given_name"])
			suite.Equal(StatusCompleted, store[init.State].Status)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestSubmitResponseRejectsOtherResponseMode() {
	for _, tc := range []struct {
		name string
		mode providers.ResponseMode
		resp walletResponse
	}{
		{"cleartext answer to direct_post.jwt", providers.ResponseModeDirectPostJWT,
			walletResponse{VPToken: `{"pid":["x"]}`}},
		{"encrypted answer to direct_post", providers.ResponseModeDirectPost,
			walletResponse{Response: "x.y.z.a.b"}},
		{"invalid vp_token JSON", providers.ResponseModeDirectPost, walletResponse{VPToken: "{"}},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, store, defs := newTestServiceWithDefs(suite.T(), b)
			cfg := testVerifierConfig("given_name")
			cfg.ResponseMode = tc.mode
			defs[testDefinitionID] = cfg

			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Require().Nil(svcErr)
			store[init.State].Status = StatusStarted

			vp, _, svcErr := svc.SubmitResponse(context.Background(), init.State, tc.resp)
			suite.Nil(vp)
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorVerificationFailed.Code, svcErr.Code)
			suite.Equal(StatusFailed, store[init.State].Status)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestResolveVerifierClientConfigValidation() {
	for _, tc := range []struct {
		name   string
		mutate func(*providers.VCVerifierClientConfig)
		errMsg string
	}{
		{"no credential queries", func(c *providers.VCVerifierClientConfig) { c.DCQL.Credentials = nil },
			"has no credential queries"},
		{"unsupported response mode", func(c *providers.VCVerifierClientConfig) { c.ResponseMode = "fragment" },
			"unsupported response mode"},
	} {
		suite.Run(tc.name, func() {
			b := newPIDBuilder(suite.T())
			svc, _, defs := newTestServiceWithDefs(suite.T(), b)
			cfg := testVerifierConfig("given_name")
			tc.mutate(&cfg)
			defs[testDefinitionID] = cfg

			_, err := svc.resolveVerifierClientConfig(context.Background(), testDefinitionID)
			suite.ErrorIs(err, ErrPolicy)
			suite.ErrorContains(err, tc.errMsg)

			init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
			suite.Nil(init)
			suite.Require().NotNil(svcErr)
		})
	}
}

func (suite *OpenID4VPServiceTestSuite) TestInitiateUsesConfiguredWalletURI() {
	b := newPIDBuilder(suite.T())
	svc, store, defs := newTestServiceWithDefs(suite.T(), b)
	cfg := testVerifierConfig("given_name")
	cfg.WalletURI = "haip://"
	defs[testDefinitionID] = cfg

	init, svcErr := svc.Initiate(context.Background(), InitiateRequest{VerifierID: testDefinitionID})
	suite.Require().Nil(svcErr)
	suite.True(strings.HasPrefix(init.WalletURI, "haip://?client_id="))
	suite.Equal(init.WalletURI, store[init.State].WalletURI)
}

func (suite *OpenID4VPServiceTestSuite) TestWalletAuthorizationURIWithQueryInBase() {
	uri := WalletAuthorizationURI("https://wallet.example/authorize?x=1", "cid", "https://v/req", "")
	suite.True(strings.HasPrefix(uri, "https://wallet.example/authorize?x=1&"))
	suite.Contains(uri, "client_id=cid")
}
