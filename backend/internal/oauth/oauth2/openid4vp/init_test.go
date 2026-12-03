// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/vc/verifier"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/vcverifierclientconfigprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/verifiermock"
)

const testSigningKeyID = "signing-key"

type OpenID4VPInitTestSuite struct {
	suite.Suite
}

func TestOpenID4VPInitTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPInitTestSuite))
}

// newTestSigningCertDER returns a self-signed ECDSA certificate carrying dnsNames as SAN entries.
func newTestSigningCertDER(t *testing.T, dnsNames ...string) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test-verifier"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     dnsNames,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return der
}

// newInitCryptoProvider returns a crypto provider mock that serves keys for the signing key lookup.
func newInitCryptoProvider(
	t *testing.T, keys []providers.PublicKeyInfo, err error, algs ...string,
) *cryptomock.RuntimeCryptoProviderMock {
	t.Helper()
	m := cryptomock.NewRuntimeCryptoProviderMock(t)
	m.EXPECT().GetPublicKeys(mock.Anything, providers.PublicKeyFilter{KeyID: testSigningKeyID}).
		Return(keys, err).Maybe()
	m.EXPECT().GetSupportedSigningAlgorithms().Return(algs).Maybe()
	return m
}

func (suite *OpenID4VPInitTestSuite) initialize(
	mux *http.ServeMux, cryptoProvider providers.RuntimeCryptoProvider, withRegistry bool,
) (OpenID4VPServiceInterface, error) {
	configProvider := vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(suite.T())
	var registry verifier.VCVerifierRegistryInterface
	if withRegistry {
		registry = verifiermock.NewVCVerifierRegistryInterfaceMock(suite.T())
	}
	return Initialize(mux, "https://verifier.example/", "", cryptoProvider, nil,
		engineconfig.OpenID4VPConfig{SigningKeyID: testSigningKeyID}, configProvider, nil, registry, nil)
}

// Initialize fails when no signing key is configured.
func (suite *OpenID4VPInitTestSuite) TestInitializeRequiresSigningKeyID() {
	svc, err := Initialize(http.NewServeMux(), "https://verifier.example", "", nil, nil,
		engineconfig.OpenID4VPConfig{}, nil, nil, nil, nil)
	suite.Require().Error(err)
	suite.ErrorIs(err, ErrPolicy)
	suite.Nil(svc)
}

func (suite *OpenID4VPInitTestSuite) TestInitializeSigningKeyErrors() {
	certDER := newTestSigningCertDER(suite.T(), "verifier.example")
	for _, tc := range []struct {
		name     string
		keys     []providers.PublicKeyInfo
		err      error
		algs     []string
		isPolicy bool
	}{
		{name: "key lookup fails", err: errors.New("boom")},
		{name: "no key found", isPolicy: true},
		{
			name:     "unsupported algorithm",
			keys:     []providers.PublicKeyInfo{{KeyID: testSigningKeyID, Algorithm: "HS256", CertificateDER: certDER}},
			algs:     []string{"ES256"},
			isPolicy: true,
		},
		{
			name:     "not certificate backed",
			keys:     []providers.PublicKeyInfo{{KeyID: testSigningKeyID, Algorithm: "ES256"}},
			algs:     []string{"ES256"},
			isPolicy: true,
		},
	} {
		suite.Run(tc.name, func() {
			provider := newInitCryptoProvider(suite.T(), tc.keys, tc.err, tc.algs...)
			svc, err := suite.initialize(http.NewServeMux(), provider, true)
			suite.Require().Error(err)
			suite.Nil(svc)
			if tc.isPolicy {
				suite.ErrorIs(err, ErrPolicy)
			} else {
				suite.ErrorContains(err, "failed to load signing key")
			}
		})
	}
}

// Initialize surfaces service construction failures, such as a missing verifier registry.
func (suite *OpenID4VPInitTestSuite) TestInitializeServiceConstructionFails() {
	certDER := newTestSigningCertDER(suite.T(), "verifier.example")
	provider := newInitCryptoProvider(suite.T(),
		[]providers.PublicKeyInfo{{KeyID: testSigningKeyID, Algorithm: "ES256", CertificateDER: certDER}},
		nil, "ES256")
	svc, err := suite.initialize(http.NewServeMux(), provider, false)
	suite.Require().ErrorIs(err, ErrPolicy)
	suite.Nil(svc)
}

func (suite *OpenID4VPInitTestSuite) TestInitializeSuccess() {
	certDER := newTestSigningCertDER(suite.T(), "verifier.example")
	for _, tc := range []struct {
		name  string
		chain [][]byte
	}{
		{name: "leaf only falls back to certificate"},
		{name: "explicit chain", chain: [][]byte{certDER, certDER}},
	} {
		suite.Run(tc.name, func() {
			provider := newInitCryptoProvider(suite.T(), []providers.PublicKeyInfo{{
				KeyID: testSigningKeyID, Algorithm: "ES256", CertificateDER: certDER,
				CertificateChainDER: tc.chain,
			}}, nil, "ES256")
			mux := http.NewServeMux()
			svc, err := suite.initialize(mux, provider, true)
			suite.Require().NoError(err)
			suite.Require().NotNil(svc)

			impl, ok := svc.(*openid4vpService)
			suite.Require().True(ok)
			suite.Equal("https://verifier.example"+requestURIPath, impl.requestURL)
			suite.Equal("https://verifier.example"+responseURIPath, impl.responseURL)
			suite.Equal("https://verifier.example", impl.issuerURL)
			suite.Equal("ES256", impl.signingAlg)
			expectedLen := len(tc.chain)
			if expectedLen == 0 {
				expectedLen = 1
			}
			suite.Len(impl.x5c, expectedLen)

			for _, path := range []string{requestURIPath, responseURIPath, responseCodeURIPath} {
				req := httptest.NewRequest(http.MethodOptions, path, nil)
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, req)
				suite.Equal(http.StatusNoContent, rec.Code, path)
			}
		})
	}
}

// Initialize fills TTLs, attempt limits and polling intervals left unset, and keeps configured values.
func (suite *OpenID4VPInitTestSuite) TestApplyDefaults() {
	cfg := applyDefaults(engineconfig.OpenID4VPConfig{})
	suite.Equal(defaultStateTTLSeconds, cfg.StateTTLSeconds)
	suite.Equal(defaultResponseCodeTTLSeconds, cfg.ResponseCodeTTLSeconds)
	suite.Equal(defaultUserCodeTTLSeconds, cfg.UserCodeTTLSeconds)
	suite.Equal(defaultUserCodeMaxAttempts, cfg.UserCodeMaxAttempts)
	suite.Equal(defaultPendingIntervalSeconds, cfg.Polling.PendingIntervalSeconds)
	suite.Equal(defaultActiveIntervalSeconds, cfg.Polling.ActiveIntervalSeconds)

	cfg = applyDefaults(engineconfig.OpenID4VPConfig{
		StateTTLSeconds: 10, ResponseCodeTTLSeconds: 11, UserCodeTTLSeconds: 12, UserCodeMaxAttempts: 5,
		Polling: engineconfig.OpenID4VPPollingConfig{PendingIntervalSeconds: 6, ActiveIntervalSeconds: 7},
	})
	suite.Equal(10, cfg.StateTTLSeconds)
	suite.Equal(11, cfg.ResponseCodeTTLSeconds)
	suite.Equal(12, cfg.UserCodeTTLSeconds)
	suite.Equal(5, cfg.UserCodeMaxAttempts)
	suite.Equal(6, cfg.Polling.PendingIntervalSeconds)
	suite.Equal(7, cfg.Polling.ActiveIntervalSeconds)
}

// Initialize normalizes request_uri_method, defaulting to get, and rejects unsupported values.
func (suite *OpenID4VPInitTestSuite) TestInitializeRequestURIMethod() {
	certDER := newTestSigningCertDER(suite.T(), "verifier.example")
	keys := []providers.PublicKeyInfo{{KeyID: testSigningKeyID, Algorithm: "ES256", CertificateDER: certDER}}
	initWith := func(method string) (OpenID4VPServiceInterface, error) {
		return Initialize(http.NewServeMux(), "https://verifier.example/", "",
			newInitCryptoProvider(suite.T(), keys, nil, "ES256"), nil,
			engineconfig.OpenID4VPConfig{SigningKeyID: testSigningKeyID, RequestURIMethod: method},
			vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(suite.T()), nil,
			verifiermock.NewVCVerifierRegistryInterfaceMock(suite.T()), nil)
	}

	for in, want := range map[string]string{"": requestURIMethodGet, "POST": requestURIMethodPost} {
		svc, err := initWith(in)
		suite.Require().NoError(err, in)
		impl, ok := svc.(*openid4vpService)
		suite.Require().True(ok)
		suite.Equal(want, impl.cfg.RequestURIMethod, in)
	}

	svc, err := initWith("put")
	suite.Require().ErrorIs(err, ErrPolicy)
	suite.Nil(svc)
}

// The service built by Initialize uses the defaults when the configuration omits them.
func (suite *OpenID4VPInitTestSuite) TestInitializeAppliesDefaults() {
	certDER := newTestSigningCertDER(suite.T(), "verifier.example")
	provider := newInitCryptoProvider(suite.T(), []providers.PublicKeyInfo{{
		KeyID: testSigningKeyID, Algorithm: "ES256", CertificateDER: certDER,
	}}, nil, "ES256")
	svc, err := suite.initialize(http.NewServeMux(), provider, true)
	suite.Require().NoError(err)
	impl, ok := svc.(*openid4vpService)
	suite.Require().True(ok)
	suite.Equal(defaultStateTTLSeconds, impl.cfg.StateTTLSeconds)
	suite.Equal(defaultUserCodeMaxAttempts, impl.cfg.UserCodeMaxAttempts)
}

// ValidateClientID fails for a client_id configuration that cannot form a client_id.
func (suite *OpenID4VPInitTestSuite) TestValidateClientID() {
	withSAN := newTestSigningCertDER(suite.T(), "verifier.example")
	withoutSAN := newTestSigningCertDER(suite.T())
	for _, tc := range []struct {
		name     string
		certDER  []byte
		scheme   providers.ClientIDScheme
		clientID string
		wantErr  bool
	}{
		{name: "default scheme", certDER: withSAN},
		{name: "x509_san_dns", certDER: withSAN, scheme: providers.ClientIDSchemeX509SanDNS},
		{name: "x509_hash", certDER: withoutSAN, scheme: providers.ClientIDSchemeX509Hash},
		{name: "redirect_uri", certDER: withoutSAN, scheme: providers.ClientIDSchemeRedirectURI},
		{name: "pre-registered", certDER: withoutSAN, scheme: providers.ClientIDSchemePreRegistered,
			clientID: "verifier"},
		{name: "unknown scheme", certDER: withSAN, scheme: "x509_sanm_dns", wantErr: true},
		{name: "certificate without SAN", certDER: withoutSAN, wantErr: true},
		{name: "pre-registered without client_id", certDER: withSAN,
			scheme: providers.ClientIDSchemePreRegistered, wantErr: true},
	} {
		suite.Run(tc.name, func() {
			provider := newInitCryptoProvider(suite.T(), []providers.PublicKeyInfo{{
				KeyID: testSigningKeyID, Algorithm: "ES256", CertificateDER: tc.certDER,
			}}, nil, "ES256")
			err := ValidateClientID(provider, testSigningKeyID, tc.scheme, tc.clientID, "https://verifier.example/")
			if tc.wantErr {
				suite.ErrorIs(err, ErrPolicy)
				return
			}
			suite.NoError(err)
		})
	}
}

// ValidateClientID fails when the signing key cannot be loaded.
func (suite *OpenID4VPInitTestSuite) TestValidateClientIDSigningKeyError() {
	provider := newInitCryptoProvider(suite.T(), nil, errors.New("key store down"), "ES256")
	err := ValidateClientID(provider, testSigningKeyID, "", "", "https://verifier.example")
	suite.ErrorContains(err, "key store down")

	suite.ErrorIs(ValidateClientID(provider, "", "", "", "https://verifier.example"), ErrPolicy)
}
