// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderidengine

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
<<<<<<< HEAD
	"io"
=======
	"errors"
>>>>>>> 349806008 (Fixes #5734)
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thunder-id/thunderid/tests/mocks/authzdetailprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzdetailtypeprovidermock"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/executor"
	systemconfig "github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/cors"
	joseconfig "github.com/thunder-id/thunderid/internal/system/jose/config"
	"github.com/thunder-id/thunderid/internal/system/kmprovider"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/log/rollingfile"
	"github.com/thunder-id/thunderid/internal/vc/verifier"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/attestationprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/attributeverificationprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/providermock"
	"github.com/thunder-id/thunderid/tests/mocks/authzmock"
	"github.com/thunder-id/thunderid/tests/mocks/captchamock"
	"github.com/thunder-id/thunderid/tests/mocks/consentprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/designprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/executormock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/flowexecmock"
	"github.com/thunder-id/thunderid/tests/mocks/i18nprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernanceprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/idpprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/observabilityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/permissionprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/resourceserverprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/runtimestoreprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/vcverifierclientconfigprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/vcverifierprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/vc/verifiermock"
)

const testKeyID = "test-key"

type EngineTestSuite struct {
	suite.Suite
}

func TestEngineSuite(t *testing.T) {
	suite.Run(t, new(EngineTestSuite))
}

func newTestObservabilityProvider(t *testing.T) providers.ObservabilityProvider {
	mockObs := observabilityprovidermock.NewObservabilityProviderMock(t)
	mockObs.On("IsEnabled").Return(false).Maybe()
	return mockObs
}

func newTestAuthzProvider(t *testing.T) providers.AuthorizationProvider {
	return authzmock.NewAuthorizationProviderMock(t)
}

func newTestDefaultAuthnProvider(t *testing.T) providers.AuthnProviderInterface {
	return providermock.NewAuthnProviderInterfaceMock(t)
}

func newTestAttestationProvider(t *testing.T) providers.AttestationProvider {
	return attestationprovidermock.NewAttestationProviderMock(t)
}

func newTestCaptchaValidationProvider(t *testing.T) providers.CaptchaValidationProvider {
	return captchamock.NewCaptchaValidationProviderMock(t)
}

func newTestRuntimeCryptoProvider(t *testing.T) kmprovider.RuntimeCryptoProvider {
	return cryptomock.NewRuntimeCryptoProviderMock(t)
}

func newTestExecutor(t *testing.T, name string) providers.Executor {
	mockExec := coremock.NewExecutorInterfaceMock(t)
	mockExec.On("GetName").Return(name).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeUtility).Maybe()
	return mockExec
}

func newTestIDPProvider(t *testing.T) providers.IDPProvider {
	return idpprovidermock.NewIDPProviderMock(t)
}

func newTestRuntimeStoreProvider(t *testing.T) providers.RuntimeStoreProvider {
	return runtimestoreprovidermock.NewRuntimeStoreProviderMock(t)
}

func validEngineContext(t *testing.T) *engineContext {
	return &engineContext{
		serverHome:            "/tmp/server",
		serverConfig:          engineconfig.ServerConfig{Identifier: "test-server"},
		encryptionConfig:      engineconfig.EncryptionConfig{Key: "test-encryption-key"},
		observabilitySvc:      newTestObservabilityProvider(t),
		authzProvider:         newTestAuthzProvider(t),
		actorProvider:         actorprovidermock.NewActorProviderMock(t),
		resourceProvider:      resourceserverprovidermock.NewResourceServerProviderMock(t),
		ouProvider:            ouprovidermock.NewOrganizationUnitProviderMock(t),
		designResolveProvider: designprovidermock.NewDesignProviderMock(t),
		flowProvider:          flowexecmock.NewFlowProviderMock(t),
		i18nProvider:          i18nprovidermock.NewI18nProviderMock(t),
		idpProvider:           idpprovidermock.NewIDPProviderMock(t),
		consentProvider:       consentprovidermock.NewConsentProviderMock(t),
		defaultAuthnProvider:  newTestDefaultAuthnProvider(t),
<<<<<<< HEAD
		identityGovernance:    identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(t),
=======
		verifierClientConfigProvider: vcverifierclientconfigprovidermock.
			NewVCVerifierClientConfigProviderMock(t),
>>>>>>> 349806008 (Fixes #5734)
	}
}

func (suite *EngineTestSuite) TestValidateEngineContext() {
	suite.T().Run("valid context passes", func(t *testing.T) {
		assert.NoError(t, validateEngineContext(validEngineContext(t)))
	})

	suite.T().Run("missing identity governance provider is optional", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.identityGovernance = nil
		assert.NoError(t, validateEngineContext(ctx))
	})

	suite.T().Run("missing server home", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.serverHome = ""
		assert.ErrorContains(t, validateEngineContext(ctx), "server home directory")
	})

	suite.T().Run("missing server identifier", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.serverConfig.Identifier = ""
		assert.ErrorContains(t, validateEngineContext(ctx), "server identifier")
	})

	suite.T().Run("missing observability provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.observabilitySvc = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "observability provider")
	})

	suite.T().Run("missing authorization provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.authzProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "authorization provider")
	})

	suite.T().Run("missing actor provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.actorProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "actor provider")
	})

	suite.T().Run("missing resource provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.resourceProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "resource server provider")
	})

	suite.T().Run("missing organization unit provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.ouProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "organization unit provider")
	})

	suite.T().Run("missing design provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.designResolveProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "design provider")
	})

	suite.T().Run("missing flow provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.flowProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "flow provider")
	})

	suite.T().Run("missing i18n provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.i18nProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "i18n provider")
	})

	suite.T().Run("missing idp provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.idpProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "idp provider")
	})

	suite.T().Run("missing consent provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.consentProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "consent provider")
	})

	suite.T().Run("missing default authn provider", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.defaultAuthnProvider = nil
		assert.ErrorContains(t, validateEngineContext(ctx), "default authentication provider")
	})

	suite.T().Run("verifier client config provider is optional", func(t *testing.T) {
		ctx := validEngineContext(t)
		ctx.verifierClientConfigProvider = nil
		assert.NoError(t, validateEngineContext(ctx))
	})
}

func (suite *EngineTestSuite) TestApplyCustomExecutors() {
	suite.T().Run("no custom executors is a no-op", func(t *testing.T) {
		ctx := &engineContext{execRegistry: executormock.NewExecutorRegistryInterfaceMock(t)}
		assert.NoError(t, ctx.applyCustomExecutors())
	})

	suite.T().Run("nil executor registry returns error", func(t *testing.T) {
		ctx := &engineContext{
			customExecutors: map[string]providers.Executor{
				"custom": newTestExecutor(t, "custom"),
			},
		}
		assert.ErrorContains(t, ctx.applyCustomExecutors(), "executor registry is nil")
	})

	suite.T().Run("registers custom executors", func(t *testing.T) {
		reg := executormock.NewExecutorRegistryInterfaceMock(t)
		ex := newTestExecutor(t, "MyExecutor")
		reg.On("RegisterExecutor", "MyExecutor", ex).Once()
		ctx := &engineContext{
			execRegistry:    reg,
			customExecutors: map[string]providers.Executor{"MyExecutor": ex},
		}
		require.NoError(t, ctx.applyCustomExecutors())
	})
}

func (suite *EngineTestSuite) TestInitOpenID4VP_SkippedWithoutVerifierClientConfigProvider() {
	ctx := &engineContext{
		vcVerifiers: map[string]providers.VCVerifierProvider{
			verifier.FormatSDJWTVC: vcverifierprovidermock.NewVCVerifierProviderMock(suite.T()),
		},
	}
	suite.NoError(ctx.initOpenID4VP(http.NewServeMux()))
	suite.Nil(ctx.verifierRegistry)
	suite.Nil(ctx.openid4vpService)
}

func (suite *EngineTestSuite) TestInitOpenID4VP_InvalidTrustAnchor() {
	ctx := &engineContext{
		verifierClientConfigProvider: vcverifierclientconfigprovidermock.
			NewVCVerifierClientConfigProviderMock(suite.T()),
		openid4vpConfig: engineconfig.OpenID4VPConfig{
			TrustedAnchors: []engineconfig.TrustedAnchorEntry{{Name: "anchor"}},
		},
	}
	err := ctx.initOpenID4VP(http.NewServeMux())
	suite.ErrorContains(err, "failed to initialize trust anchor store")
	suite.Nil(ctx.verifierRegistry)
	suite.Nil(ctx.openid4vpService)
}

func (suite *EngineTestSuite) TestInitOpenID4VP_RegisterVCVerifiersFails() {
	ctx := &engineContext{
		verifierClientConfigProvider: vcverifierclientconfigprovidermock.
			NewVCVerifierClientConfigProviderMock(suite.T()),
		vcVerifiers: map[string]providers.VCVerifierProvider{verifier.FormatSDJWTVC: nil},
	}
	err := ctx.initOpenID4VP(http.NewServeMux())
	suite.ErrorContains(err, "failed to register VC verifiers")
	suite.Nil(ctx.openid4vpService)
}

func (suite *EngineTestSuite) TestInitOpenID4VP_ProvidedVerifierReplacesBuiltIn() {
	custom := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())
	ctx := &engineContext{
		verifierClientConfigProvider: vcverifierclientconfigprovidermock.
			NewVCVerifierClientConfigProviderMock(suite.T()),
		vcVerifiers: map[string]providers.VCVerifierProvider{verifier.FormatSDJWTVC: custom},
	}
	// The service setup fails without a signing key, after the verifiers are registered.
	_ = ctx.initOpenID4VP(http.NewServeMux())
	suite.Require().NotNil(ctx.verifierRegistry)
	got, err := ctx.verifierRegistry.GetVerifier(verifier.FormatSDJWTVC)
	suite.Require().NoError(err)
	suite.Same(custom, got)
}

func (suite *EngineTestSuite) TestInitOpenID4VP_ServiceInitFails() {
	ctx := &engineContext{
		verifierClientConfigProvider: vcverifierclientconfigprovidermock.
			NewVCVerifierClientConfigProviderMock(suite.T()),
	}
	err := ctx.initOpenID4VP(http.NewServeMux())
	suite.ErrorContains(err, "failed to initialize OpenID4VP verifier service")
	suite.NotNil(ctx.verifierRegistry)
	suite.Nil(ctx.openid4vpService)
}

func (suite *EngineTestSuite) TestRegisterVCVerifiers() {
	suite.T().Run("no verifiers", func(t *testing.T) {
		ctx := &engineContext{}
		assert.NoError(t, ctx.registerVCVerifiers())
	})

	suite.T().Run("nil registry", func(t *testing.T) {
		ctx := &engineContext{vcVerifiers: map[string]providers.VCVerifierProvider{
			"custom": vcverifierprovidermock.NewVCVerifierProviderMock(t),
		}}
		assert.ErrorContains(t, ctx.registerVCVerifiers(), "verifier registry is nil")
	})

	suite.T().Run("register failure", func(t *testing.T) {
		v := vcverifierprovidermock.NewVCVerifierProviderMock(t)
		registry := verifiermock.NewVCVerifierRegistryInterfaceMock(t)
		registry.EXPECT().Register("custom", v).Return(errors.New("duplicate"))
		ctx := &engineContext{
			verifierRegistry: registry,
			vcVerifiers:      map[string]providers.VCVerifierProvider{"custom": v},
		}
		assert.ErrorContains(t, ctx.registerVCVerifiers(), "failed to register VC verifier 'custom'")
	})

	suite.T().Run("registers all verifiers", func(t *testing.T) {
		v1 := vcverifierprovidermock.NewVCVerifierProviderMock(t)
		v2 := vcverifierprovidermock.NewVCVerifierProviderMock(t)
		registry := verifiermock.NewVCVerifierRegistryInterfaceMock(t)
		registry.EXPECT().Register("custom-1", v1).Return(nil)
		registry.EXPECT().Register("custom-2", v2).Return(nil)
		ctx := &engineContext{
			verifierRegistry: registry,
			vcVerifiers:      map[string]providers.VCVerifierProvider{"custom-1": v1, "custom-2": v2},
		}
		assert.NoError(t, ctx.registerVCVerifiers())
	})
}

func (suite *EngineTestSuite) TestWithVCVerifierProviders_MergesIntoExistingMap() {
	v1 := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())
	v2 := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())
	v3 := vcverifierprovidermock.NewVCVerifierProviderMock(suite.T())

	var ctx engineContext
	WithVCVerifierProviders(map[string]providers.VCVerifierProvider{"a": v1, "b": v2})(&ctx)
	WithVCVerifierProviders(map[string]providers.VCVerifierProvider{"b": v3})(&ctx)

	suite.Len(ctx.vcVerifiers, 2)
	suite.Same(v1, ctx.vcVerifiers["a"])
	suite.Same(v3, ctx.vcVerifiers["b"])
}

func (suite *EngineTestSuite) TestEngineOptions() {
	var ctx engineContext

	serverCfg := engineconfig.ServerConfig{Identifier: "srv-1"}
	cacheCfg := engineconfig.CacheConfig{Type: "memory"}
	oauthCfg := engineconfig.OAuthConfig{}
	jwtCfg := engineconfig.JWTConfig{Issuer: "issuer"}
	flowCfg := engineconfig.FlowConfig{Store: "memory"}
	obsCfg := engineconfig.ObservabilityConfig{Enabled: true}
	logCfg := engineconfig.LogConfig{Level: "debug", Format: "json"}
	gateClientCfg := engineconfig.GateClientConfig{Hostname: "localhost", Port: 9090}
	keyConfigs := []engineconfig.KeyConfig{{ID: "key-1", CertFile: "cert.pem", KeyFile: "key.pem"}}
	encryptionCfg := engineconfig.EncryptionConfig{Key: "secret"}
	idpProvider := newTestIDPProvider(suite.T())
	runtimeStoreProvider := newTestRuntimeStoreProvider(suite.T())
	customExec := map[string]providers.Executor{"custom": newTestExecutor(suite.T(), "custom")}

	opts := []Option{
		WithServerHome("/home"),
		WithServerConfig(serverCfg),
		WithCacheConfig(cacheCfg),
		WithOAuthConfig(oauthCfg),
		WithJWTConfig(jwtCfg),
		WithFlowConfig(flowCfg),
		WithObservabilityConfig(obsCfg),
		WithLogConfig(logCfg),
		WithGateClientConfig(gateClientCfg),
		WithRuntimeTransientDBType("redis"),
		WithKeyConfigs(keyConfigs),
		WithEncryptionConfig(encryptionCfg),
		WithActorProvider(nil),
		WithResourceProvider(nil),
		WithOUProvider(nil),
		WithDesignResolveProvider(nil),
		WithFlowProvider(nil),
		WithI18nProvider(nil),
		WithIDPProvider(idpProvider),
		WithConsentProvider(nil),
		WithCustomExecutors(customExec),
		WithObservabilityProvider(newTestObservabilityProvider(suite.T())),
		WithAuthorizationProvider(newTestAuthzProvider(suite.T())),
		WithRuntimeStoreProvider(runtimeStoreProvider),
		WithDefaultAuthnProvider(newTestDefaultAuthnProvider(suite.T())),
		WithAttestationProvider(newTestAttestationProvider(suite.T())),
		WithCaptchaValidationProvider(newTestCaptchaValidationProvider(suite.T())),
		WithRuntimeCryptoProvider(newTestRuntimeCryptoProvider(suite.T())),
	}
	for _, opt := range opts {
		opt(&ctx)
	}

	assert.Equal(suite.T(), "/home", ctx.serverHome)
	assert.Equal(suite.T(), serverCfg, ctx.serverConfig)
	assert.Equal(suite.T(), cacheCfg, ctx.cacheConfig)
	assert.Equal(suite.T(), oauthCfg, ctx.oauthConfig)
	assert.Equal(suite.T(), jwtCfg, ctx.jwtConfig)
	assert.Equal(suite.T(), flowCfg, ctx.flowConfig)
	assert.Equal(suite.T(), obsCfg, ctx.observabilityConfig)
	assert.Equal(suite.T(), logCfg, ctx.logConfig)
	assert.Equal(suite.T(), gateClientCfg, ctx.gateClientConfig)
	assert.Equal(suite.T(), "redis", ctx.runtimeTransientDBType)
	assert.Equal(suite.T(), keyConfigs, ctx.keyConfigs)
	assert.Equal(suite.T(), encryptionCfg, ctx.encryptionConfig)
	assert.Equal(suite.T(), idpProvider, ctx.idpProvider)
	assert.Equal(suite.T(), runtimeStoreProvider, ctx.runtimeStoreProvider)
	assert.Equal(suite.T(), customExec["custom"], ctx.customExecutors["custom"])
	assert.NotNil(suite.T(), ctx.observabilitySvc)
	assert.NotNil(suite.T(), ctx.authzProvider)
	assert.NotNil(suite.T(), ctx.defaultAuthnProvider)
	assert.NotNil(suite.T(), ctx.attestationProvider)
	assert.NotNil(suite.T(), ctx.captchaValidationProvider)
	assert.NotNil(suite.T(), ctx.runtimeCryptoSvc)
}

func (suite *EngineTestSuite) TestJOSEConfig() {
	ctx := &engineContext{
		jwtConfig: engineconfig.JWTConfig{
			Issuer:         "https://auth.example.com",
			ValidityPeriod: 3600,
			Audience:       "https://api.example.com",
			PreferredKeyID: "key-1",
			Leeway:         30,
		},
		serverConfig: engineconfig.ServerConfig{
			SecurityConfig: engineconfig.SecurityConfig{JWKSCacheTTL: 120},
		},
	}

	expected := joseconfig.Config{
		Issuer:         "https://auth.example.com",
		ValidityPeriod: 3600,
		Audience:       "https://api.example.com",
		PreferredKeyID: "key-1",
		Leeway:         30,
		JWKSCacheTTL:   120 * time.Second,
	}
	assert.Equal(suite.T(), expected, ctx.joseConfig())
}

func (suite *EngineTestSuite) TestWithCustomExecutors_MergesIntoExistingMap() {
	var ctx engineContext
	ctx.customExecutors = map[string]providers.Executor{
		"existing": newTestExecutor(suite.T(), "existing"),
	}

	WithCustomExecutors(map[string]providers.Executor{
		"new": newTestExecutor(suite.T(), "new"),
	})(&ctx)

	assert.Len(suite.T(), ctx.customExecutors, 2)
	assert.Equal(suite.T(), "existing", ctx.customExecutors["existing"].GetName())
	assert.Equal(suite.T(), "new", ctx.customExecutors["new"].GetName())
}

// generateSelfSignedCertFiles writes a throwaway self-signed cert/key pair to dir and returns
// their PEM-encoded certificate contents, so callers can also seed it as a trust anchor
// (e.g. the Apple App Attest root) without needing a real one.
func generateSelfSignedCertFiles(t *testing.T, dir, certFile, keyFile string) []byte {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialNumberLimit)
	require.NoError(t, err)

	template := x509.Certificate{
		SerialNumber:          serialNumber,
		Subject:               pkix.Name{CommonName: "engine-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		BasicConstraintsValid: true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privateKey.PublicKey, privateKey)
	require.NoError(t, err)

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(privateKey)})

	require.NoError(t, os.WriteFile(filepath.Join(dir, certFile), certPEM, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, keyFile), keyPEM, 0o600))

	return certPEM
}

// TestNew_HappyPath drives New() through its full initialization sequence, using a real
// self-signed key pair for the default crypto provider and an injected runtime store to avoid
// needing a real database. The global system runtime config is seeded directly (rather than
// through New()'s Option API) because New() does not yet expose a way to configure Apple App
// Attest, which attestation.Initialize requires; seeding it first makes New()'s own
// (sync.Once-guarded) call to InitializeServerRuntime a no-op that keeps this pre-seeded config.
func (suite *EngineTestSuite) TestNew_HappyPath() {
	t := suite.T()
	tempDir := t.TempDir()

	keyID := testKeyID
	certPEM := generateSelfSignedCertFiles(t, tempDir, "cert.pem", "key.pem")
	keyConfigs := []engineconfig.KeyConfig{{ID: keyID, CertFile: "cert.pem", KeyFile: "key.pem"}}

	systemconfig.ResetServerRuntime()
	t.Cleanup(systemconfig.ResetServerRuntime)
	require.NoError(t, systemconfig.InitializeServerRuntime(tempDir, &systemconfig.Config{
		GateClient: engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"},
		Crypto: systemconfig.CryptoConfig{
			Keys:       keyConfigs,
			Encryption: engineconfig.EncryptionConfig{Key: "000102030405060708090a0b0c0d0e0f"},
		},
		Attestation: systemconfig.AttestationConfig{
			Apple: systemconfig.AppleAttestationConfig{RootCertificate: string(certPEM)},
		},
	}))

	runtimeStoreProvider := newTestRuntimeStoreProvider(t)

	mux := http.NewServeMux()
	eng := New(mux,
		WithServerHome(tempDir),
		WithServerConfig(engineconfig.ServerConfig{Identifier: "test-engine"}),
		WithObservabilityProvider(newTestObservabilityProvider(t)),
		WithAuthorizationProvider(newTestAuthzProvider(t)),
		WithKeyConfigs(keyConfigs),
		WithJWTConfig(engineconfig.JWTConfig{Issuer: "test-issuer", PreferredKeyID: keyID, ValidityPeriod: 3600}),
		WithRuntimeStoreProvider(runtimeStoreProvider),
		WithRuntimeTransientDBType("memory"),
		WithEncryptionConfig(engineconfig.EncryptionConfig{Key: "test-encryption-key"}),
		WithGateClientConfig(engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"}),
		WithCacheConfig(engineconfig.CacheConfig{Disabled: true}),
		WithLogConfig(engineconfig.LogConfig{Level: "info", Format: "json"}),
		WithIDPProvider(newTestIDPProvider(t)),
		WithActorProvider(actorprovidermock.NewActorProviderMock(t)),
		WithDefaultAuthnProvider(newTestDefaultAuthnProvider(t)),
		WithResourceProvider(resourceserverprovidermock.NewResourceServerProviderMock(t)),
		WithOUProvider(ouprovidermock.NewOrganizationUnitProviderMock(t)),
		WithDesignResolveProvider(designprovidermock.NewDesignProviderMock(t)),
		WithFlowProvider(flowexecmock.NewFlowProviderMock(t)),
		WithI18nProvider(i18nprovidermock.NewI18nProviderMock(t)),
		WithConsentProvider(consentprovidermock.NewConsentProviderMock(t)),
		WithOpenID4VPConfig(engineconfig.OpenID4VPConfig{SigningKeyID: keyID}),
		WithVerifierClientConfigProvider(
			vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(t)),
		// Restrict to built-in executors that only depend on FlowFactory; the others assume
		// non-nil typed provider dependencies (e.g. the GitHub/Google/OIDC auth executors) that
		// this minimal test setup does not wire up.
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{"InviteExecutor", "PermissionValidator"}}),
	)

	require.NotNil(t, eng)
	require.NotNil(t, eng.engineCtx)
	assert.Nil(t, eng.engineCtx.identityGovernance)
	assert.NotNil(t, eng.engineCtx.runtimeCryptoSvc)
	assert.NotNil(t, eng.engineCtx.jwtService)
	assert.NotNil(t, eng.engineCtx.jweService)
	assert.NotNil(t, eng.engineCtx.flowFactory)
	assert.NotNil(t, eng.engineCtx.execRegistry)
	assert.NotNil(t, eng.engineCtx.interceptorRegistry)
	assert.NotNil(t, eng.engineCtx.graphBuilder)
	assert.NotNil(t, eng.engineCtx.flowExecService)
	assert.NotNil(t, eng.engineCtx.dpopVerifier)
	assert.NotNil(t, eng.engineCtx.attributeCacheService)
	assert.NotNil(t, eng.engineCtx.authAssertGen)
	assert.Equal(t, runtimeStoreProvider, eng.engineCtx.runtimeStoreProvider)
<<<<<<< HEAD
	assert.Nil(t, eng.engineCtx.authorizationDetailTypes,
		"without a registry, no authorization details types are registered")
	assert.NotNil(t, eng.engineCtx.authzDetailProvider, "without a provider, the built-in processing is used")
}

func (suite *EngineTestSuite) TestWithAuthorizationDetailTypeProvider() {
	types := authzdetailtypeprovidermock.NewAuthorizationDetailTypeProviderMock(suite.T())
	ctx := &engineContext{}

	WithAuthorizationDetailTypeProvider(types)(ctx)

	suite.Equal(types, ctx.authorizationDetailTypes)
}

func (suite *EngineTestSuite) TestWithAuthorizationDetailProvider() {
	provider := authzdetailprovidermock.NewAuthorizationDetailProviderMock(suite.T())
	ctx := &engineContext{}

	WithAuthorizationDetailProvider(provider)(ctx)

	suite.Equal(provider, ctx.authzDetailProvider)
}

func (suite *EngineTestSuite) TestWithPermissionProvider() {
	provider := permissionprovidermock.NewPermissionProviderMock(suite.T())
	ctx := &engineContext{}

	WithPermissionProvider(provider)(ctx)

	suite.Equal(provider, ctx.permissionProvider)
=======

	// The OpenID4VP verifier is set up before the executors, and only its protocol routes are
	// registered.
	assert.NotNil(t, eng.engineCtx.openid4vpService)
	for _, path := range []string{"/openid4vp/request", "/openid4vp/response", "/openid4vp/response-code"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, path, nil))
		assert.Equal(t, http.StatusNoContent, rec.Code, path)
	}
	for _, path := range []string{"/openid4vp/initiate", "/openid4vp/trust-anchors"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, path, nil))
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
	}
>>>>>>> 349806008 (Fixes #5734)
}

// TestNew_InitializesRuntimeStoreWhenNotInjected drives New() without WithRuntimeStoreProvider,
// exercising the branch that falls back to runtimestore.Initialize() when no provider was
// supplied by the caller. A SQLite-backed runtime transient datasource is seeded so the real
// dbstore implementation can initialize against a throwaway file in the test's temp dir.
func (suite *EngineTestSuite) TestNew_InitializesRuntimeStoreWhenNotInjected() {
	t := suite.T()
	tempDir := t.TempDir()

	keyID := testKeyID
	certPEM := generateSelfSignedCertFiles(t, tempDir, "cert.pem", "key.pem")
	keyConfigs := []engineconfig.KeyConfig{{ID: keyID, CertFile: "cert.pem", KeyFile: "key.pem"}}

	systemconfig.ResetServerRuntime()
	t.Cleanup(systemconfig.ResetServerRuntime)
	require.NoError(t, systemconfig.InitializeServerRuntime(tempDir, &systemconfig.Config{
		GateClient: engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"},
		Crypto: systemconfig.CryptoConfig{
			Keys:       keyConfigs,
			Encryption: engineconfig.EncryptionConfig{Key: "000102030405060708090a0b0c0d0e0f"},
		},
		Attestation: systemconfig.AttestationConfig{
			Apple: systemconfig.AppleAttestationConfig{RootCertificate: string(certPEM)},
		},
		Database: systemconfig.DatabaseConfig{
			RuntimeTransient: systemconfig.DataSource{
				Type:   "sqlite",
				SQLite: systemconfig.SQLiteDataSource{Path: "runtime.db"},
			},
		},
	}))

	mux := http.NewServeMux()
	eng := New(mux,
		WithServerHome(tempDir),
		WithServerConfig(engineconfig.ServerConfig{Identifier: "test-engine"}),
		WithObservabilityProvider(newTestObservabilityProvider(t)),
		WithAuthorizationProvider(newTestAuthzProvider(t)),
		WithKeyConfigs(keyConfigs),
		WithJWTConfig(engineconfig.JWTConfig{Issuer: "test-issuer", PreferredKeyID: keyID, ValidityPeriod: 3600}),
		WithEncryptionConfig(engineconfig.EncryptionConfig{Key: "test-encryption-key"}),
		WithGateClientConfig(engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"}),
		WithCacheConfig(engineconfig.CacheConfig{Disabled: true}),
		WithIDPProvider(newTestIDPProvider(t)),
		WithActorProvider(actorprovidermock.NewActorProviderMock(t)),
		WithDefaultAuthnProvider(newTestDefaultAuthnProvider(t)),
		WithResourceProvider(resourceserverprovidermock.NewResourceServerProviderMock(t)),
		WithOUProvider(ouprovidermock.NewOrganizationUnitProviderMock(t)),
		WithDesignResolveProvider(designprovidermock.NewDesignProviderMock(t)),
		WithFlowProvider(flowexecmock.NewFlowProviderMock(t)),
		WithI18nProvider(i18nprovidermock.NewI18nProviderMock(t)),
		WithConsentProvider(consentprovidermock.NewConsentProviderMock(t)),
		WithOpenID4VPConfig(engineconfig.OpenID4VPConfig{SigningKeyID: keyID}),
		WithVerifierClientConfigProvider(
			vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(t)),
		// Restrict to built-in executors that only depend on FlowFactory; the others assume
		// non-nil typed provider dependencies (e.g. the GitHub/Google/OIDC auth executors) that
		// this minimal test setup does not wire up.
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{"InviteExecutor", "PermissionValidator"}}),
	)

	require.NotNil(t, eng)
	require.NotNil(t, eng.engineCtx)
	assert.NotNil(t, eng.engineCtx.runtimeStoreProvider)
	assert.NotNil(t, eng.engineCtx.transactioner)
}

func (suite *EngineTestSuite) TestWithCustomAuthnProvider_AccumulatesByName() {
	var ctx engineContext

	WithCustomAuthnProvider("acme", providers.CustomAuthnProvider{
		Instance: newTestDefaultAuthnProvider(suite.T()),
		Creds:    []string{"password"},
	})(&ctx)
	WithCustomAuthnProvider("beta", providers.CustomAuthnProvider{
		Instance: newTestDefaultAuthnProvider(suite.T()),
		Creds:    []string{"otp"},
	})(&ctx)

	require.Len(suite.T(), ctx.customAuthnProviders, 2)
	assert.Equal(suite.T(), []string{"password"}, ctx.customAuthnProviders["acme"].Creds)
	assert.Equal(suite.T(), []string{"otp"}, ctx.customAuthnProviders["beta"].Creds)
	assert.NotNil(suite.T(), ctx.customAuthnProviders["acme"].Instance)
}

// mustMatch parses origin and reports whether matcher allows it.
func mustMatch(t *testing.T, matcher *cors.Matcher, origin string) bool {
	t.Helper()
	parsed, err := cors.ParseOrigin(origin)
	require.NoError(t, err)
	allow, _ := matcher.Match(parsed)
	return allow
}

func (suite *EngineTestSuite) TestBuildOriginReader() {
	suite.T().Run("empty config returns nil reader", func(t *testing.T) {
		reader, err := buildOriginReader(engineconfig.OriginConfig{})
		require.NoError(t, err)
		assert.Nil(t, reader)
	})

	suite.T().Run("valid config installs matching reader", func(t *testing.T) {
		t.Cleanup(func() { cors.InitializeDynamicMatcher(nil) })

		reader, err := buildOriginReader(engineconfig.OriginConfig{
			AllowedOrigins: []engineconfig.OriginEntry{
				{Origin: "https://app.example.com"},
				{Regex: `^https://[a-z0-9-]+\.staging\.example\.com$`},
			},
		})
		require.NoError(t, err)
		require.NotNil(t, reader)

		cors.InitializeDynamicMatcher(reader)
		matcher := cors.GetDynamicMatcher(context.Background())
		require.NotNil(t, matcher)

		assert.True(t, mustMatch(t, matcher, "https://app.example.com"))
		assert.True(t, mustMatch(t, matcher, "https://foo.staging.example.com"))
		assert.False(t, mustMatch(t, matcher, "https://other.example.com"))
	})

	suite.T().Run("wildcard literal is rejected", func(t *testing.T) {
		reader, err := buildOriginReader(engineconfig.OriginConfig{
			AllowedOrigins: []engineconfig.OriginEntry{{Origin: "*"}},
		})
		assert.Error(t, err)
		assert.Nil(t, reader)
	})

	suite.T().Run("invalid regex is rejected", func(t *testing.T) {
		reader, err := buildOriginReader(engineconfig.OriginConfig{
			AllowedOrigins: []engineconfig.OriginEntry{{Regex: "["}},
		})
		assert.Error(t, err)
		assert.Nil(t, reader)
	})

	suite.T().Run("origin and regex both set is rejected", func(t *testing.T) {
		reader, err := buildOriginReader(engineconfig.OriginConfig{
			AllowedOrigins: []engineconfig.OriginEntry{
				{Origin: "https://app.example.com", Regex: "^https://.*$"},
			},
		})
		assert.Error(t, err)
		assert.Nil(t, reader)
	})
}

// TestNew_AppliesLogFormatToServicesBuiltInsideNew guards the reported defect from the
// engine's side: the format is applied before any service is constructed, and it is
// applied with SetFormat so a host application's own output configuration (here a file
// sink) survives instead of being replaced by a console-only one.
func (suite *EngineTestSuite) TestNew_AppliesLogFormatToServicesBuiltInsideNew() {
	t := suite.T()
	tempDir := t.TempDir()
	logPath := filepath.Join(tempDir, "host.log")

	// The host application configures where records go, before the engine starts.
	logger := log.GetLogger()
	require.NoError(t, logger.Configure(log.OutputOptions{
		FileEnabled: true,
		Format:      "text",
		File:        rollingfile.Config{Path: logPath},
	}))
	t.Cleanup(func() {
		_ = logger.Close()
		_ = logger.Configure(log.OutputOptions{ConsoleEnabled: true, Format: "text"})
	})

	// Derived before the engine applies the format, the way a component of the host
	// application (or of the engine itself) captures its logger at construction time.
	componentLogger := logger.With(log.String(log.LoggerKeyComponentName, "FlowEngine"))

	keyID := testKeyID
	certPEM := generateSelfSignedCertFiles(t, tempDir, "log-cert.pem", "log-key.pem")
	keyConfigs := []engineconfig.KeyConfig{{ID: keyID, CertFile: "log-cert.pem", KeyFile: "log-key.pem"}}

	systemconfig.ResetServerRuntime()
	t.Cleanup(systemconfig.ResetServerRuntime)
	require.NoError(t, systemconfig.InitializeServerRuntime(tempDir, &systemconfig.Config{
		GateClient: engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"},
		Crypto: systemconfig.CryptoConfig{
			Keys:       keyConfigs,
			Encryption: engineconfig.EncryptionConfig{Key: "000102030405060708090a0b0c0d0e0f"},
		},
		Attestation: systemconfig.AttestationConfig{
			Apple: systemconfig.AppleAttestationConfig{RootCertificate: string(certPEM)},
		},
	}))

	eng := New(http.NewServeMux(),
		WithServerHome(tempDir),
		WithServerConfig(engineconfig.ServerConfig{Identifier: "test-engine"}),
		WithObservabilityProvider(newTestObservabilityProvider(t)),
		WithAuthorizationProvider(newTestAuthzProvider(t)),
		WithKeyConfigs(keyConfigs),
		WithJWTConfig(engineconfig.JWTConfig{Issuer: "test-issuer", PreferredKeyID: keyID, ValidityPeriod: 3600}),
		WithRuntimeStoreProvider(newTestRuntimeStoreProvider(t)),
		WithRuntimeTransientDBType("memory"),
		WithEncryptionConfig(engineconfig.EncryptionConfig{Key: "test-encryption-key"}),
		WithGateClientConfig(engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"}),
		WithCacheConfig(engineconfig.CacheConfig{Disabled: true}),
		WithLogConfig(engineconfig.LogConfig{Level: "debug", Format: "json"}),
		WithIDPProvider(newTestIDPProvider(t)),
		WithActorProvider(actorprovidermock.NewActorProviderMock(t)),
		WithDefaultAuthnProvider(newTestDefaultAuthnProvider(t)),
		WithResourceProvider(resourceserverprovidermock.NewResourceServerProviderMock(t)),
		WithOUProvider(ouprovidermock.NewOrganizationUnitProviderMock(t)),
		WithDesignResolveProvider(designprovidermock.NewDesignProviderMock(t)),
		WithFlowProvider(flowexecmock.NewFlowProviderMock(t)),
		WithI18nProvider(i18nprovidermock.NewI18nProviderMock(t)),
		WithConsentProvider(consentprovidermock.NewConsentProviderMock(t)),
		WithOpenID4VPConfig(engineconfig.OpenID4VPConfig{SigningKeyID: keyID}),
		WithVerifierClientConfigProvider(
			vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(t)),
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{"InviteExecutor", "PermissionValidator"}}),
	)
	require.NotNil(t, eng)

	// A logger that already existed when the engine applied the format must follow it.
	componentLogger.Info(context.Background(), "Executing node")

	content, err := os.ReadFile(logPath) // #nosec G304 -- test reads a file under t.TempDir().
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(content)), "\n")
	for _, line := range lines {
		var record map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &record), "every record must be JSON: %s", line)
	}
	assert.Contains(t, string(content), `"msg":"Executing node"`)
}

// TestNew_ResetsDynamicMatcherWhenOriginConfigEmpty guards against a stale matcher from a
// previous engine leaking into one that never called WithOriginConfig: without an explicit
// reset, that engine would inherit the previous matcher's allowed origins instead of denying
// all cross-origin requests.
func (suite *EngineTestSuite) TestNew_ResetsDynamicMatcherWhenOriginConfigEmpty() {
	t := suite.T()
	t.Cleanup(func() { cors.InitializeDynamicMatcher(nil) })

<<<<<<< HEAD
	eng := newTestEngine(t, WithOriginConfig(engineconfig.OriginConfig{
=======
	newEngine := func(opts ...Option) *Engine {
		tempDir := t.TempDir()
		keyID := testKeyID
		certPEM := generateSelfSignedCertFiles(t, tempDir, "cert.pem", "key.pem")
		keyConfigs := []engineconfig.KeyConfig{{ID: keyID, CertFile: "cert.pem", KeyFile: "key.pem"}}

		systemconfig.ResetServerRuntime()
		t.Cleanup(systemconfig.ResetServerRuntime)
		require.NoError(t, systemconfig.InitializeServerRuntime(tempDir, &systemconfig.Config{
			GateClient: engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"},
			Crypto: systemconfig.CryptoConfig{
				Keys:       keyConfigs,
				Encryption: engineconfig.EncryptionConfig{Key: "000102030405060708090a0b0c0d0e0f"},
			},
			Attestation: systemconfig.AttestationConfig{
				Apple: systemconfig.AppleAttestationConfig{RootCertificate: string(certPEM)},
			},
		}))

		baseOpts := []Option{
			WithServerHome(tempDir),
			WithServerConfig(engineconfig.ServerConfig{Identifier: "test-engine"}),
			WithObservabilityProvider(newTestObservabilityProvider(t)),
			WithAuthorizationProvider(newTestAuthzProvider(t)),
			WithKeyConfigs(keyConfigs),
			WithJWTConfig(engineconfig.JWTConfig{Issuer: "test-issuer", PreferredKeyID: keyID, ValidityPeriod: 3600}),
			WithRuntimeStoreProvider(newTestRuntimeStoreProvider(t)),
			WithRuntimeTransientDBType("memory"),
			WithEncryptionConfig(engineconfig.EncryptionConfig{Key: "test-encryption-key"}),
			WithGateClientConfig(engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"}),
			WithCacheConfig(engineconfig.CacheConfig{Disabled: true}),
			WithLogConfig(engineconfig.LogConfig{Level: "info", Format: "json"}),
			WithIDPProvider(newTestIDPProvider(t)),
			WithActorProvider(actorprovidermock.NewActorProviderMock(t)),
			WithDefaultAuthnProvider(newTestDefaultAuthnProvider(t)),
			WithResourceProvider(resourceserverprovidermock.NewResourceServerProviderMock(t)),
			WithOUProvider(ouprovidermock.NewOrganizationUnitProviderMock(t)),
			WithDesignResolveProvider(designprovidermock.NewDesignProviderMock(t)),
			WithFlowProvider(flowexecmock.NewFlowProviderMock(t)),
			WithI18nProvider(i18nprovidermock.NewI18nProviderMock(t)),
			WithConsentProvider(consentprovidermock.NewConsentProviderMock(t)),
			WithOpenID4VPConfig(engineconfig.OpenID4VPConfig{SigningKeyID: keyID}),
			WithVerifierClientConfigProvider(
				vcverifierclientconfigprovidermock.NewVCVerifierClientConfigProviderMock(t)),
			WithFlowConfig(engineconfig.FlowConfig{Executors: []string{"InviteExecutor", "PermissionValidator"}}),
		}
		return New(http.NewServeMux(), append(baseOpts, opts...)...)
	}

	eng := newEngine(WithOriginConfig(engineconfig.OriginConfig{
>>>>>>> 349806008 (Fixes #5734)
		AllowedOrigins: []engineconfig.OriginEntry{{Origin: "https://app.example.com"}},
	}))
	require.NotNil(t, eng)
	matcher := cors.GetDynamicMatcher(context.Background())
	require.NotNil(t, matcher)
	assert.True(t, mustMatch(t, matcher, "https://app.example.com"))

	eng = newTestEngine(t)
	require.NotNil(t, eng)
	matcher = cors.GetDynamicMatcher(context.Background())
	assert.Nil(t, matcher)
}

// newTestEngine starts an engine with every required provider and a governance provider; opts are
// applied last, so they override those.
func newTestEngine(t *testing.T, opts ...Option) *Engine {
	t.Helper()
	return newTestEngineOn(t, http.NewServeMux(), opts...)
}

// newTestEngineOn starts the engine newTestEngine starts, serving its routes on mux.
func newTestEngineOn(t *testing.T, mux *http.ServeMux, opts ...Option) *Engine {
	t.Helper()
	tempDir := t.TempDir()
	keyID := testKeyID
	certPEM := generateSelfSignedCertFiles(t, tempDir, "cert.pem", "key.pem")
	keyConfigs := []engineconfig.KeyConfig{{ID: keyID, CertFile: "cert.pem", KeyFile: "key.pem"}}

	systemconfig.ResetServerRuntime()
	t.Cleanup(systemconfig.ResetServerRuntime)
	require.NoError(t, systemconfig.InitializeServerRuntime(tempDir, &systemconfig.Config{
		GateClient: engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"},
		Crypto: systemconfig.CryptoConfig{
			Keys:       keyConfigs,
			Encryption: engineconfig.EncryptionConfig{Key: "000102030405060708090a0b0c0d0e0f"},
		},
		Attestation: systemconfig.AttestationConfig{
			Apple: systemconfig.AppleAttestationConfig{RootCertificate: string(certPEM)},
		},
	}))

	baseOpts := []Option{
		WithServerHome(tempDir),
		WithServerConfig(engineconfig.ServerConfig{Identifier: "test-engine"}),
		WithObservabilityProvider(newTestObservabilityProvider(t)),
		WithAuthorizationProvider(newTestAuthzProvider(t)),
		WithKeyConfigs(keyConfigs),
		WithJWTConfig(engineconfig.JWTConfig{Issuer: "test-issuer", PreferredKeyID: keyID, ValidityPeriod: 3600}),
		WithRuntimeStoreProvider(newTestRuntimeStoreProvider(t)),
		WithRuntimeTransientDBType("memory"),
		WithEncryptionConfig(engineconfig.EncryptionConfig{Key: "test-encryption-key"}),
		WithGateClientConfig(engineconfig.GateClientConfig{Hostname: "localhost", Port: 8080, Scheme: "https"}),
		WithCacheConfig(engineconfig.CacheConfig{Disabled: true}),
		WithLogConfig(engineconfig.LogConfig{Level: "info", Format: "json"}),
		WithIDPProvider(newTestIDPProvider(t)),
		WithActorProvider(actorprovidermock.NewActorProviderMock(t)),
		WithDefaultAuthnProvider(newTestDefaultAuthnProvider(t)),
		WithResourceProvider(resourceserverprovidermock.NewResourceServerProviderMock(t)),
		WithOUProvider(ouprovidermock.NewOrganizationUnitProviderMock(t)),
		WithDesignResolveProvider(designprovidermock.NewDesignProviderMock(t)),
		WithFlowProvider(flowexecmock.NewFlowProviderMock(t)),
		WithI18nProvider(i18nprovidermock.NewI18nProviderMock(t)),
		WithConsentProvider(consentprovidermock.NewConsentProviderMock(t)),
		WithIdentityGovernanceProvider(
			identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(t)),
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{"InviteExecutor", "PermissionValidator"}}),
	}
	return New(mux, slices.Concat(baseOpts, opts)...)
}

func (suite *EngineTestSuite) TestNew_PassesIdentityGovernanceToTheExecutors() {
	t := suite.T()
	governance := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(t)
	governance.EXPECT().Unlock(mock.Anything, "u1").Return(nil).Once()

	eng := newTestEngine(t, WithIdentityGovernanceProvider(governance),
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{executor.ExecutorNameIdentityGovernance}}))
	require.NotNil(t, eng)
	governanceExecutor, err := eng.engineCtx.execRegistry.GetExecutor(executor.ExecutorNameIdentityGovernance)
	require.NoError(t, err)

	execResp, err := governanceExecutor.Execute(&providers.NodeContext{
		Context:      context.Background(),
		FlowType:     providers.FlowTypeAdministration,
		ExecutorMode: executor.ExecutorModeUnlock,
		UserInputs:   map[string]string{"subject": "u1"},
	})

	require.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, execResp.Status)
}

func (suite *EngineTestSuite) TestIdentityGovernanceOption() {
	provider := identitygovernanceprovidermock.NewIdentityGovernanceProviderMock(suite.T())
	var ctx engineContext
	WithIdentityGovernanceProvider(provider)(&ctx)
	suite.Same(provider, ctx.identityGovernance)
	WithIdentityGovernanceProvider(nil)(&ctx)
	suite.Nil(ctx.identityGovernance)
}

// selfVerificationContext is a prepare node of a self flow bound to u1, asking for its email.
func selfVerificationContext() *providers.NodeContext {
	ctx := &providers.NodeContext{
		Context:           context.Background(),
		FlowType:          providers.FlowTypeSelf,
		ExecutorMode:      executor.ExecutorModePrepare,
		UserInputs:        map[string]string{"attribute": "email"},
		RuntimeData:       map[string]string{},
		SharedRuntimeData: map[string]string{},
	}
	ctx.SetBoundSubject("u1")
	return ctx
}

// The supplied provider pins the contact, and verification runs without a governance provider.
func (suite *EngineTestSuite) TestNew_PassesAttributeVerificationToTheExecutors() {
	t := suite.T()
	verification := attributeverificationprovidermock.NewAttributeVerificationProviderMock(t)
	verification.EXPECT().PrepareAttributeVerification(mock.Anything,
		providers.AttributeVerificationRequest{EntityID: "u1", Attribute: "email"}).
		Return(&providers.AttributeVerificationPin{Subject: "u1", Attribute: "email", Value: "u1@example.com",
			Channel: providers.VerificationChannelEmail}, nil).Once()

	eng := newTestEngine(t, WithAttributeVerificationProvider(verification), WithIdentityGovernanceProvider(nil),
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{executor.ExecutorNameAttributeVerification}}))
	require.NotNil(t, eng)
	verificationExecutor, err := eng.engineCtx.execRegistry.GetExecutor(executor.ExecutorNameAttributeVerification)
	require.NoError(t, err)

	execResp, err := verificationExecutor.Execute(selfVerificationContext())

	require.NoError(t, err)
	assert.Equal(t, providers.ExecComplete, execResp.Status)
}

// Without the provider, a verification node is misconfigured.
func (suite *EngineTestSuite) TestNew_WithoutAttributeVerificationTheExecutorFails() {
	t := suite.T()
	eng := newTestEngine(t,
		WithFlowConfig(engineconfig.FlowConfig{Executors: []string{executor.ExecutorNameAttributeVerification}}))
	require.NotNil(t, eng)
	verificationExecutor, err := eng.engineCtx.execRegistry.GetExecutor(executor.ExecutorNameAttributeVerification)
	require.NoError(t, err)

	execResp, err := verificationExecutor.Execute(selfVerificationContext())

	require.Error(t, err)
	assert.Nil(t, execResp)
}

func (suite *EngineTestSuite) TestAttributeVerificationOption() {
	provider := attributeverificationprovidermock.NewAttributeVerificationProviderMock(suite.T())
	var ctx engineContext
	WithAttributeVerificationProvider(provider)(&ctx)
	suite.Same(provider, ctx.attributeVerification)
	WithAttributeVerificationProvider(nil)(&ctx)
	suite.Nil(ctx.attributeVerification)
}

// The embedded engine subscribes nothing to its event bus, so a request its OAuth services audit, here a
// token request whose client never authenticates, is answered as before and writes no audit line.
func (suite *EngineTestSuite) TestNew_WritesNoAuditLine() {
	t := suite.T()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	original := os.Stdout
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = original })

	mux := http.NewServeMux()
	require.NotNil(t, newTestEngineOn(t, mux))
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/oauth2/token",
		strings.NewReader("grant_type=client_credentials")))

	os.Stdout = original
	require.NoError(t, writer.Close())
	written, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.NotContains(t, string(written), `"log_type":"AUDIT"`)
}
