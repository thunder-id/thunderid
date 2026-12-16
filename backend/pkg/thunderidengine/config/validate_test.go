// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/cors"
)

func boolPtr(b bool) *bool { return &b }

func strPtr(s string) *string { return &s }

type ValidateTestSuite struct {
	suite.Suite
}

func TestValidateSuite(t *testing.T) {
	suite.Run(t, new(ValidateTestSuite))
}

// ----- GetServerURL -----

func (suite *ValidateTestSuite) TestGetServerURL_PublicURL() {
	cfg := &ServerConfig{PublicURL: "https://example.com"}
	assert.Equal(suite.T(), "https://example.com", GetServerURL(cfg))
}

func (suite *ValidateTestSuite) TestGetServerURL_HTTPSScheme() {
	cfg := &ServerConfig{Hostname: "localhost", Port: 9090}
	assert.Equal(suite.T(), "https://localhost:9090", GetServerURL(cfg))
}

func (suite *ValidateTestSuite) TestGetServerURL_HTTPScheme() {
	cfg := &ServerConfig{Hostname: "localhost", Port: 8080, HTTPOnly: true}
	assert.Equal(suite.T(), "http://localhost:8080", GetServerURL(cfg))
}

// ----- TrustedIssuerConfig -----

func (suite *ValidateTestSuite) TestTrustedIssuerConfig_IsConfigured() {
	assert.False(suite.T(), (&TrustedIssuerConfig{}).IsConfigured())
	assert.True(suite.T(), (&TrustedIssuerConfig{Issuer: "https://issuer.example.com"}).IsConfigured())
}

func (suite *ValidateTestSuite) TestTrustedIssuerConfig_Validate() {
	suite.T().Run("unconfigured passes", func(t *testing.T) {
		assert.NoError(t, (&TrustedIssuerConfig{}).Validate())
	})

	suite.T().Run("missing JWKS URL", func(t *testing.T) {
		c := &TrustedIssuerConfig{Issuer: "https://issuer.example.com", Audience: "aud"}
		assert.ErrorContains(t, c.Validate(), "jwks_url must be set")
	})

	suite.T().Run("missing audience", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:  "https://issuer.example.com",
			JWKSURL: "https://issuer.example.com/.well-known/jwks.json",
		}
		assert.ErrorContains(t, c.Validate(), "audience must be set")
	})

	suite.T().Run("HTTPS JWKS URL passes", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:   "https://issuer.example.com",
			JWKSURL:  "https://issuer.example.com/.well-known/jwks.json",
			Audience: "https://api.example.com",
		}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("localhost HTTP JWKS URL passes", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:   "https://issuer.example.com",
			JWKSURL:  "http://localhost:8080/.well-known/jwks.json",
			Audience: "https://api.example.com",
		}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("127.0.0.1 HTTP JWKS URL passes", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:   "https://issuer.example.com",
			JWKSURL:  "http://127.0.0.1:8080/.well-known/jwks.json",
			Audience: "https://api.example.com",
		}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("non-localhost HTTP JWKS URL fails", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:   "https://issuer.example.com",
			JWKSURL:  "http://remote.example.com/.well-known/jwks.json",
			Audience: "https://api.example.com",
		}
		assert.ErrorContains(t, c.Validate(), "https")
	})

	suite.T().Run("unsupported scheme fails", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:   "https://issuer.example.com",
			JWKSURL:  "ftp://issuer.example.com/.well-known/jwks.json",
			Audience: "https://api.example.com",
		}
		assert.ErrorContains(t, c.Validate(), "https scheme")
	})

	suite.T().Run("malformed JWKS URL fails", func(t *testing.T) {
		c := &TrustedIssuerConfig{
			Issuer:   "https://issuer.example.com",
			JWKSURL:  "https://issuer.example.com/%zz",
			Audience: "https://api.example.com",
		}
		assert.ErrorContains(t, c.Validate(), "not a valid URL")
	})
}

// ----- SecurityConfig -----

func (suite *ValidateTestSuite) TestSecurityConfig_Validate() {
	suite.T().Run("authzen_auth_mode accepts known values", func(t *testing.T) {
		for _, mode := range []string{"", AuthZENAuthModeDirectAuthSecret, AuthZENAuthModeBearer} {
			assert.NoError(t, (&SecurityConfig{AuthZENAuthMode: mode}).Validate())
		}
	})

	suite.T().Run("authzen_auth_mode rejects unknown value", func(t *testing.T) {
		assert.ErrorContains(t, (&SecurityConfig{AuthZENAuthMode: "both"}).Validate(), "authzen_auth_mode")
	})

	suite.T().Run("negative JWKSCacheTTL fails", func(t *testing.T) {
		assert.ErrorContains(t, (&SecurityConfig{JWKSCacheTTL: -1}).Validate(), "jwks_cache_ttl")
	})

	suite.T().Run("zero JWKSCacheTTL passes", func(t *testing.T) {
		assert.NoError(t, (&SecurityConfig{JWKSCacheTTL: 0}).Validate())
	})

	suite.T().Run("positive JWKSCacheTTL passes", func(t *testing.T) {
		assert.NoError(t, (&SecurityConfig{JWKSCacheTTL: 300}).Validate())
	})

	suite.T().Run("propagates TrustedIssuer error", func(t *testing.T) {
		c := &SecurityConfig{
			TrustedIssuer: TrustedIssuerConfig{Issuer: "https://issuer.example.com"},
		}
		assert.Error(t, c.Validate())
	})

	suite.T().Run("propagates TokenRevocation error", func(t *testing.T) {
		c := &SecurityConfig{
			TokenRevocation: TokenRevocationConfig{Enabled: boolPtr(true), SyncIntervalSeconds: -1},
		}
		assert.ErrorContains(t, c.Validate(), "sync_interval_seconds")
	})

	suite.T().Run("propagates REST error", func(t *testing.T) {
		c := &SecurityConfig{REST: RESTConfig{Audience: strPtr("")}}
		assert.ErrorContains(t, c.Validate(), "rest.audience")
	})

	suite.T().Run("propagates MCP error", func(t *testing.T) {
		c := &SecurityConfig{MCP: MCPConfig{Audience: strPtr("")}}
		assert.ErrorContains(t, c.Validate(), "mcp.audience")
	})
}

// ----- ServerConfig.TrustedProxies -----

func (suite *ValidateTestSuite) TestServerConfig_Validate() {
	suite.T().Run("valid config passes", func(t *testing.T) {
		c := &ServerConfig{TrustedProxies: []TrustedProxyConfig{{CIDR: "10.0.1.0/24"}}}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("propagates security error", func(t *testing.T) {
		c := &ServerConfig{SecurityConfig: SecurityConfig{JWKSCacheTTL: -1}}
		assert.ErrorContains(t, c.Validate(), "jwks_cache_ttl")
	})

	suite.T().Run("propagates trusted proxy error", func(t *testing.T) {
		c := &ServerConfig{TrustedProxies: []TrustedProxyConfig{{CIDR: "10.0.0.5"}}}
		assert.ErrorContains(t, c.Validate(), "trusted_proxies[0]")
	})
}

func (suite *ValidateTestSuite) TestServerConfig_ValidateTrustedProxies() {
	suite.T().Run("valid entries pass", func(t *testing.T) {
		c := &ServerConfig{TrustedProxies: []TrustedProxyConfig{
			{CIDR: "10.0.1.0/24", Header: "X-Real-IP"},
			{CIDR: "2001:db8::/32"},
			{CIDR: "::ffff:10.0.0.0/104"},
		}}
		assert.NoError(t, c.validateTrustedProxies())
	})

	suite.T().Run("no trusted proxies passes", func(t *testing.T) {
		assert.NoError(t, (&ServerConfig{}).validateTrustedProxies())
	})

	tests := []struct {
		name  string
		proxy TrustedProxyConfig
		want  string
	}{
		{"missing cidr fails", TrustedProxyConfig{}, "trusted_proxies[0]: cidr"},
		{"invalid cidr fails", TrustedProxyConfig{CIDR: "10.0.0.0/33"}, "not a valid CIDR range"},
		{"an address without a prefix length fails", TrustedProxyConfig{CIDR: "172.28.0.10"},
			"not a valid CIDR range"},
		{"IPv4-mapped range shorter than /96 fails", TrustedProxyConfig{CIDR: "::ffff:0.0.0.0/95"},
			"IPv4-mapped range shorter than /96"},
		{"invalid header fails", TrustedProxyConfig{CIDR: "10.0.0.0/24", Header: "x real ip"},
			"not a valid header name"},
		{"forwarded is not supported", TrustedProxyConfig{CIDR: "10.0.0.0/24", Header: "Forwarded"},
			`header "Forwarded" is not supported; use "x-forwarded-for"`},
	}
	for _, tc := range tests {
		suite.T().Run(tc.name, func(t *testing.T) {
			c := &ServerConfig{TrustedProxies: []TrustedProxyConfig{tc.proxy}}
			assert.ErrorContains(t, c.validateTrustedProxies(), tc.want)
		})
	}
}

func (suite *ValidateTestSuite) TestTrustedProxyConfig_Range() {
	suite.T().Run("returns the range", func(t *testing.T) {
		r, err := (&TrustedProxyConfig{CIDR: "10.0.1.0/24"}).Range()
		assert.NoError(t, err)
		assert.Equal(t, "10.0.1.0/24", r.String())
	})

	suite.T().Run("returns an IPv4-mapped range as its IPv4 range", func(t *testing.T) {
		r, err := (&TrustedProxyConfig{CIDR: "::ffff:10.0.1.0/120"}).Range()
		assert.NoError(t, err)
		assert.Equal(t, "10.0.1.0/24", r.String())
	})
}

// ----- MCPConfig -----

func (suite *ValidateTestSuite) TestMCPConfig_Validate() {
	suite.T().Run("absent audience passes", func(t *testing.T) {
		assert.NoError(t, (&MCPConfig{}).Validate())
	})

	suite.T().Run("configured audience passes", func(t *testing.T) {
		assert.NoError(t, (&MCPConfig{Audience: strPtr("https://id.example.com/mcp")}).Validate())
	})

	// Unlike REST, omitting the MCP audience does not disable the check — it falls back to the
	// derived resource identifier. An explicitly empty value is still a misconfiguration.
	suite.T().Run("explicitly empty audience fails", func(t *testing.T) {
		assert.ErrorContains(t, (&MCPConfig{Audience: strPtr("")}).Validate(), "mcp.audience")
	})

	// http is accepted: the identifier the server derives for itself is http when
	// server.http_only is set, so configuring that same value explicitly must not be rejected.
	suite.T().Run("http audience passes", func(t *testing.T) {
		assert.NoError(t, (&MCPConfig{Audience: strPtr("http://localhost:8090/mcp")}).Validate())
	})
}

// ----- audience normalisation -----

// Surrounding whitespace is never meaningful in an identifier, and an audience carrying it would
// silently match nothing. Trim it instead of failing startup over a formatting slip.
func (suite *ValidateTestSuite) TestOptionalAudience_TrimsSurroundingWhitespace() {
	cfg := &RESTConfig{Audience: strPtr("  https://localhost:8090/mcp\t")}

	assert.NoError(suite.T(), cfg.Validate())
	assert.Equal(suite.T(), "https://localhost:8090/mcp", *cfg.Audience)
}

// Whitespace-only is empty once trimmed, and empty is the one value that fails open: it would leave
// the gate unenforced rather than merely unmatched.
func (suite *ValidateTestSuite) TestOptionalAudience_WhitespaceOnlyIsEmpty() {
	assert.ErrorContains(suite.T(),
		(&RESTConfig{Audience: strPtr("   ")}).Validate(), "rest.audience")
}

// ----- RESTConfig -----

func (suite *ValidateTestSuite) TestRESTConfig_Validate() {
	suite.T().Run("absent audience passes", func(t *testing.T) {
		assert.NoError(t, (&RESTConfig{}).Validate())
	})

	suite.T().Run("configured audience passes", func(t *testing.T) {
		assert.NoError(t, (&RESTConfig{Audience: strPtr("https://localhost:8090/mcp")}).Validate())
	})

	// An explicitly empty audience must fail startup rather than silently leaving the REST gate
	// unenforced — omitting the key is the way to opt out.
	suite.T().Run("explicitly empty audience fails", func(t *testing.T) {
		assert.ErrorContains(t, (&RESTConfig{Audience: strPtr("")}).Validate(), "rest.audience")
	})
}

// ----- TokenRevocationConfig -----

func (suite *ValidateTestSuite) TestTokenRevocationConfig_Validate() {
	suite.T().Run("disabled skips validation", func(t *testing.T) {
		assert.NoError(t, (&TokenRevocationConfig{Enabled: boolPtr(false), SyncIntervalSeconds: -1}).Validate())
	})

	suite.T().Run("negative interval fails when enabled", func(t *testing.T) {
		assert.ErrorContains(t,
			(&TokenRevocationConfig{Enabled: boolPtr(true), SyncIntervalSeconds: -1}).Validate(),
			"sync_interval_seconds")
	})

	suite.T().Run("zero interval passes when enabled", func(t *testing.T) {
		assert.NoError(t, (&TokenRevocationConfig{Enabled: boolPtr(true), SyncIntervalSeconds: 0}).Validate())
	})

	suite.T().Run("positive interval passes when enabled", func(t *testing.T) {
		assert.NoError(t,
			(&TokenRevocationConfig{Enabled: boolPtr(true), Source: "db", SyncIntervalSeconds: 30}).Validate())
	})

	suite.T().Run("empty source passes when enabled", func(t *testing.T) {
		assert.NoError(t, (&TokenRevocationConfig{Enabled: boolPtr(true), SyncIntervalSeconds: 30}).Validate())
	})

	suite.T().Run("unsupported source fails when enabled", func(t *testing.T) {
		assert.ErrorContains(t,
			(&TokenRevocationConfig{Enabled: boolPtr(true), Source: "events", SyncIntervalSeconds: 30}).Validate(),
			"source")
	})
}

// ----- DPoPConfig -----

func (suite *ValidateTestSuite) TestDPoPConfig_IsConfigured() {
	assert.False(suite.T(), (&DPoPConfig{}).IsConfigured())
	assert.True(suite.T(), (&DPoPConfig{Required: true}).IsConfigured())
	assert.True(suite.T(), (&DPoPConfig{IatWindow: 60}).IsConfigured())
	assert.True(suite.T(), (&DPoPConfig{AllowedAlgs: []string{"ES256"}}).IsConfigured())
}

func (suite *ValidateTestSuite) TestDPoPConfig_Validate() {
	suite.T().Run("unconfigured passes", func(t *testing.T) {
		assert.NoError(t, (&DPoPConfig{}).Validate())
	})

	suite.T().Run("zero IatWindow fails", func(t *testing.T) {
		c := &DPoPConfig{Required: true, MaxJTILength: 128, AllowedAlgs: []string{"ES256"}}
		assert.ErrorContains(t, c.Validate(), "iat_window")
	})

	suite.T().Run("negative Leeway fails", func(t *testing.T) {
		c := &DPoPConfig{IatWindow: 60, Leeway: -1, MaxJTILength: 128, AllowedAlgs: []string{"ES256"}}
		assert.ErrorContains(t, c.Validate(), "leeway")
	})

	suite.T().Run("zero MaxJTILength fails", func(t *testing.T) {
		c := &DPoPConfig{IatWindow: 60, Leeway: 5, AllowedAlgs: []string{"ES256"}}
		assert.ErrorContains(t, c.Validate(), "max_jti_length")
	})

	suite.T().Run("empty AllowedAlgs fails", func(t *testing.T) {
		c := &DPoPConfig{IatWindow: 60, Leeway: 5, MaxJTILength: 128}
		assert.ErrorContains(t, c.Validate(), "allowed_algs")
	})

	suite.T().Run("unsupported algorithm fails", func(t *testing.T) {
		c := &DPoPConfig{IatWindow: 60, Leeway: 5, MaxJTILength: 128, AllowedAlgs: []string{"HS256"}}
		assert.ErrorContains(t, c.Validate(), "HS256")
	})

	suite.T().Run("valid config passes", func(t *testing.T) {
		c := &DPoPConfig{IatWindow: 60, Leeway: 5, MaxJTILength: 128, AllowedAlgs: []string{"ES256", "RS256"}}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("ML-DSA algorithms pass", func(t *testing.T) {
		c := &DPoPConfig{IatWindow: 60, Leeway: 5, MaxJTILength: 128,
			AllowedAlgs: []string{"ML-DSA-44", "ML-DSA-65", "ML-DSA-87"}}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("all supported algorithms pass", func(t *testing.T) {
		algs := []string{"ES256", "ES384", "ES512", "PS256", "RS256", "RS512", "EdDSA"}
		c := &DPoPConfig{IatWindow: 60, MaxJTILength: 128, AllowedAlgs: algs}
		assert.NoError(t, c.Validate())
	})

	suite.T().Run("algorithms unsupported by the runtime verifier fail", func(t *testing.T) {
		for _, alg := range []string{"RS384", "PS384", "PS512"} {
			c := &DPoPConfig{IatWindow: 60, Leeway: 5, MaxJTILength: 128, AllowedAlgs: []string{alg}}
			assert.ErrorContains(t, c.Validate(), alg)
		}
	})
}

// ----- ClientAssertionConfig -----

func (suite *ValidateTestSuite) TestClientAssertionConfig_IsConfigured() {
	assert.False(suite.T(), (&ClientAssertionConfig{}).IsConfigured())
	assert.True(suite.T(), (&ClientAssertionConfig{MaxLifetime: 300}).IsConfigured())
	assert.True(suite.T(), (&ClientAssertionConfig{MaxIatAge: 300}).IsConfigured())
}

func (suite *ValidateTestSuite) TestClientAssertionConfig_Validate() {
	suite.T().Run("unconfigured passes", func(t *testing.T) {
		assert.NoError(t, (&ClientAssertionConfig{}).Validate())
	})

	suite.T().Run("zero MaxLifetime fails", func(t *testing.T) {
		c := &ClientAssertionConfig{MaxIatAge: 300}
		assert.ErrorContains(t, c.Validate(), "max_lifetime")
	})

	suite.T().Run("zero MaxIatAge fails", func(t *testing.T) {
		c := &ClientAssertionConfig{MaxLifetime: 300}
		assert.ErrorContains(t, c.Validate(), "max_iat_age")
	})

	suite.T().Run("valid config passes", func(t *testing.T) {
		c := &ClientAssertionConfig{MaxLifetime: 300, MaxIatAge: 300}
		assert.NoError(t, c.Validate())
	})
}

// ----- AuthClassConfig -----

func (suite *ValidateTestSuite) TestAuthClassConfig_Validate() {
	suite.T().Run("empty config passes", func(t *testing.T) {
		assert.NoError(t, (&AuthClassConfig{}).Validate())
	})

	suite.T().Run("blank AMR entry fails", func(t *testing.T) {
		c := &AuthClassConfig{Amrs: []string{" "}}
		assert.ErrorContains(t, c.Validate(), "AMR entry must not be empty")
	})

	suite.T().Run("blank ACR key fails", func(t *testing.T) {
		c := &AuthClassConfig{
			Amrs:   []string{"pwd"},
			AcrAMR: map[string][]string{" ": {"pwd"}},
		}
		assert.ErrorContains(t, c.Validate(), "ACR value must not be empty")
	})

	suite.T().Run("empty AMR list for ACR fails", func(t *testing.T) {
		c := &AuthClassConfig{
			Amrs:   []string{"pwd"},
			AcrAMR: map[string][]string{"urn:acr:low": {}},
		}
		assert.ErrorContains(t, c.Validate(), "empty AMR list")
	})

	suite.T().Run("blank AMR key in ACR mapping fails", func(t *testing.T) {
		c := &AuthClassConfig{
			Amrs:   []string{"pwd"},
			AcrAMR: map[string][]string{"urn:acr:low": {" "}},
		}
		assert.ErrorContains(t, c.Validate(), "empty AMR key")
	})

	suite.T().Run("unknown AMR key in ACR mapping fails", func(t *testing.T) {
		c := &AuthClassConfig{
			Amrs:   []string{"pwd"},
			AcrAMR: map[string][]string{"urn:acr:low": {"otp"}},
		}
		assert.ErrorContains(t, c.Validate(), "unknown AMR key")
	})

	suite.T().Run("valid config passes", func(t *testing.T) {
		c := &AuthClassConfig{
			Amrs:   []string{"pwd", "otp"},
			AcrAMR: map[string][]string{"urn:acr:low": {"pwd"}, "urn:acr:high": {"pwd", "otp"}},
		}
		assert.NoError(t, c.Validate())
	})
}

// ----- cors.Validate -----

func (suite *ValidateTestSuite) TestCORSConfig_Validate() {
	suite.T().Run("valid literal origins pass", func(t *testing.T) {
		var origins cors.OriginEntries
		suite.Require().NoError(yaml.Unmarshal([]byte(`
- https://example.com
- https://other.example.com
`), &origins))
		assert.NoError(t, cors.Validate(origins))
	})

	suite.T().Run("wildcard origin fails", func(t *testing.T) {
		var origins cors.OriginEntries
		suite.Require().NoError(yaml.Unmarshal([]byte(`- "*"`), &origins))
		assert.Error(t, cors.Validate(origins))
	})

	suite.T().Run("invalid regex fails", func(t *testing.T) {
		var origins cors.OriginEntries
		suite.Require().NoError(yaml.Unmarshal([]byte(`- regex: '['`), &origins))
		assert.Error(t, cors.Validate(origins))
	})
}

// ----- OAuthConfig.SendServerErrorsToClientEnabled -----

// TestOAuthConfig_SendServerErrorsToClientEnabled tests the behavior of the SendServerErrorsToClientEnabled method.
func (suite *ValidateTestSuite) TestOAuthConfig_SendServerErrorsToClientEnabled() {
	enabled, disabled := true, false
	tests := []struct {
		name     string
		value    *bool
		expected bool
	}{
		{"UnsetDefaultsToSuppressing", nil, false},
		{"ExplicitTrue", &enabled, true},
		{"ExplicitFalse", &disabled, false},
	}

	for _, tt := range tests {
		suite.T().Run(tt.name, func(t *testing.T) {
			c := OAuthConfig{SendServerErrorsToClient: tt.value}
			assert.Equal(t, tt.expected, c.SendServerErrorsToClientEnabled())
		})
	}
}

func (suite *ValidateTestSuite) TestBackchannelLogoutConfig_Validate() {
	valid := func() BackchannelLogoutConfig {
		return BackchannelLogoutConfig{Enabled: boolPtr(true), TokenValidityPeriod: 120, RequestTimeout: 5,
			MaxAttempts: 3, RetryDelay: 2, MaxInFlight: 16, QueueSize: 1024}
	}
	suite.T().Run("disabled skips validation", func(t *testing.T) {
		assert.NoError(t, (&BackchannelLogoutConfig{Enabled: boolPtr(false)}).Validate())
	})
	suite.T().Run("defaults pass when enabled", func(t *testing.T) {
		c := valid()
		assert.NoError(t, c.Validate())
	})
	suite.T().Run("each tuning value must be positive", func(t *testing.T) {
		zero := []struct {
			name string
			set  func(*BackchannelLogoutConfig)
		}{
			{"token_validity_period", func(c *BackchannelLogoutConfig) { c.TokenValidityPeriod = 0 }},
			{"request_timeout", func(c *BackchannelLogoutConfig) { c.RequestTimeout = 0 }},
			{"max_attempts", func(c *BackchannelLogoutConfig) { c.MaxAttempts = 0 }},
			{"retry_delay", func(c *BackchannelLogoutConfig) { c.RetryDelay = -1 }},
			{"max_in_flight", func(c *BackchannelLogoutConfig) { c.MaxInFlight = 0 }},
			{"queue_size", func(c *BackchannelLogoutConfig) { c.QueueSize = 0 }},
		}
		for _, tc := range zero {
			c := valid()
			tc.set(&c)
			assert.ErrorContains(t, c.Validate(), tc.name)
		}
	})
	suite.T().Run("retry settings are accepted up to their bounds", func(t *testing.T) {
		c := valid()
		c.RequestTimeout, c.MaxAttempts, c.RetryDelay = 30, 10, 60
		assert.NoError(t, c.Validate())
	})
	suite.T().Run("retry settings above their bounds are rejected", func(t *testing.T) {
		over := []struct {
			name string
			set  func(*BackchannelLogoutConfig)
		}{
			{"request_timeout", func(c *BackchannelLogoutConfig) { c.RequestTimeout = 31 }},
			{"max_attempts", func(c *BackchannelLogoutConfig) { c.MaxAttempts = 11 }},
			{"retry_delay", func(c *BackchannelLogoutConfig) { c.RetryDelay = 61 }},
		}
		for _, tc := range over {
			c := valid()
			tc.set(&c)
			assert.ErrorContains(t, c.Validate(), "oauth.logout.backchannel."+tc.name+" must be at most")
		}
	})
}

func (suite *ValidateTestSuite) TestUserLookupConfig_Validate() {
	issuer := TrustedIssuerConfig{Issuer: "https://issuer.example.com", JWKSURL: "https://issuer.example.com/jwks",
		Audience: "aud"}
	lookup := UserLookupConfig{URL: "https://issuer.example.com/users/{id}",
		TokenURL: "https://issuer.example.com/oauth2/token", ClientID: "lookup", ClientSecret: "s3cret"}

	suite.T().Run("unset passes and leaves users by id", func(t *testing.T) {
		assert.NoError(t, (&UserLookupConfig{}).Validate())
		assert.False(t, (&UserLookupConfig{}).Enabled())
	})

	suite.T().Run("a complete lookup passes, through the trusted issuer", func(t *testing.T) {
		c := issuer
		c.UserLookup = lookup
		assert.NoError(t, c.Validate())
		assert.Equal(t, "https://issuer.example.com/users/u%2F1", c.UserLookup.UserURL("u/1"))
		assert.Equal(t, "username", c.UserLookup.NameAttributeOrDefault())
		assert.Equal(t, 5*time.Minute, c.UserLookup.CacheTTLOrDefault())
	})

	suite.T().Run("the lookup is checked without an issuer too", func(t *testing.T) {
		c := TrustedIssuerConfig{UserLookup: UserLookupConfig{URL: "https://issuer.example.com/users/{id}"}}
		assert.ErrorContains(t, c.Validate(), "token_url is not an http(s) URL")
	})

	suite.T().Run("the URL must carry the id", func(t *testing.T) {
		c := lookup
		c.URL = "https://issuer.example.com/users"
		assert.ErrorContains(t, c.Validate(), "must carry {id}")
	})

	suite.T().Run("the endpoints must be http(s) URLs", func(t *testing.T) {
		c := lookup
		c.TokenURL = "issuer.example.com/token"
		assert.ErrorContains(t, c.Validate(), "token_url is not an http(s) URL")
	})

	suite.T().Run("the client must be set", func(t *testing.T) {
		c := lookup
		c.ClientSecret = ""
		assert.ErrorContains(t, c.Validate(), "client_id and client_secret must be set")
	})

	suite.T().Run("the cache time must not be negative", func(t *testing.T) {
		c := lookup
		c.CacheTTL = -1
		assert.ErrorContains(t, c.Validate(), "cache_ttl must not be negative")
	})
}

func (suite *ValidateTestSuite) TestAuthorizationDetailsConfig_Validate() {
	for _, timeout := range []int64{0, 1, 5, 30} {
		assert.NoError(suite.T(), (&AuthorizationDetailsConfig{ProcessorTimeout: timeout}).Validate(), timeout)
	}
	for _, timeout := range []int64{-1, 31} {
		assert.ErrorContains(suite.T(), (&AuthorizationDetailsConfig{ProcessorTimeout: timeout}).Validate(),
			"oauth.authorization_details.processor_timeout", timeout)
	}
}

func (suite *ValidateTestSuite) TestValidateProtectedResources() {
	assert.NoError(suite.T(), ValidateProtectedResources(nil))
	assert.NoError(suite.T(), ValidateProtectedResources([]string{
		"https://shop.example.com", "https://mcp.example.com:8443/mcp", "https://api.example.com/v1?tenant=a",
	}))
	for _, resource := range []string{
		"http://shop.example.com",
		"https://shop.example.com#fragment",
		"https://shop.example.com#",
		"https:///path",
		"shop.example.com",
		"/relative",
		"",
		"https://shop.example.com/%zz",
	} {
		err := ValidateProtectedResources([]string{"https://ok.example.com", resource})
		assert.ErrorContains(suite.T(), err, "oauth.protected_resources[1]", resource)
	}
}

func (suite *ValidateTestSuite) TestAuthorizationDetailsConfig_IsTypeMetadataEnabled() {
	enabled, disabled := true, false
	assert.True(suite.T(), AuthorizationDetailsConfig{TypeMetadataEnabled: &enabled}.IsTypeMetadataEnabled())
	assert.False(suite.T(), AuthorizationDetailsConfig{TypeMetadataEnabled: &disabled}.IsTypeMetadataEnabled())
	assert.True(suite.T(), AuthorizationDetailsConfig{}.IsTypeMetadataEnabled(), "the endpoint is served by default")
}
