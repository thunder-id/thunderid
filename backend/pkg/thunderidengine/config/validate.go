// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package config validates the Thunder ID engine configuration.
package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpguts"
)

const schemeHTTPS = "https"
const schemeHTTP = "http"
const localhost = "localhost"

// Values of server.security.authzen_auth_mode.
const (
	// AuthZENAuthModeDirectAuthSecret gates the AuthZEN access endpoints with the Direct Auth Secret.
	AuthZENAuthModeDirectAuthSecret = "direct_auth_secret"
	// AuthZENAuthModeBearer gates the AuthZEN access endpoints with a bearer access token.
	AuthZENAuthModeBearer = "bearer"
)

// Validate checks the security configuration for correctness, including any nested
// sections that expose their own Validate method.
func (c *SecurityConfig) Validate() error {
	switch c.AuthZENAuthMode {
	case "", AuthZENAuthModeDirectAuthSecret, AuthZENAuthModeBearer:
	default:
		return fmt.Errorf("server.security.authzen_auth_mode must be %q or %q (got %q)",
			AuthZENAuthModeDirectAuthSecret, AuthZENAuthModeBearer, c.AuthZENAuthMode)
	}
	if c.JWKSCacheTTL < 0 {
		return fmt.Errorf("server.security.jwks_cache_ttl must be non-negative (got %d)", c.JWKSCacheTTL)
	}
	if err := c.TokenRevocation.Validate(); err != nil {
		return err
	}
	if err := c.REST.Validate(); err != nil {
		return err
	}
	if err := c.MCP.Validate(); err != nil {
		return err
	}
	return c.TrustedIssuer.Validate()
}

// Validate checks the server configuration for correctness: the security section and the trusted
// proxies.
func (c *ServerConfig) Validate() error {
	if err := c.SecurityConfig.Validate(); err != nil {
		return err
	}
	return c.validateTrustedProxies()
}

// validateTrustedProxies checks each server.trusted_proxies entry. An omitted header is valid: it means
// x-forwarded-for.
func (c *ServerConfig) validateTrustedProxies() error {
	for i, proxy := range c.TrustedProxies {
		if _, err := proxy.Range(); err != nil {
			return fmt.Errorf("invalid server.trusted_proxies[%d]: %w", i, err)
		}
		if proxy.Header == "" {
			continue
		}
		if !httpguts.ValidHeaderFieldName(proxy.Header) {
			return fmt.Errorf("invalid server.trusted_proxies[%d]: header %q is not a valid header name",
				i, proxy.Header)
		}
		// The RFC 7239 value (for=192.0.2.60;proto=https) is not a plain IP, so reading it as one would
		// fail on every request.
		if strings.EqualFold(proxy.Header, "forwarded") {
			return fmt.Errorf("invalid server.trusted_proxies[%d]: header %q is not supported; "+
				"use \"x-forwarded-for\"", i, proxy.Header)
		}
	}
	return nil
}

// Range parses CIDR into the range client addresses are matched against. Addresses are matched in
// their IPv4 form, so an IPv4-mapped range is returned as its IPv4 range, and one shorter than /96 is
// rejected since it could never match.
func (c *TrustedProxyConfig) Range() (netip.Prefix, error) {
	cidr, err := netip.ParsePrefix(c.CIDR)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("cidr %q is not a valid CIDR range", c.CIDR)
	}
	if cidr.Addr().Is4In6() {
		if cidr.Bits() < 96 {
			return netip.Prefix{}, fmt.Errorf("cidr %q is an IPv4-mapped range shorter than /96", c.CIDR)
		}
		cidr = netip.PrefixFrom(cidr.Addr().Unmap(), cidr.Bits()-96)
	}
	return cidr, nil
}

// Validate checks the REST API gate configuration; an absent audience leaves it unchecked.
func (c *RESTConfig) Validate() error {
	return validateOptionalAudience("server.security.rest.audience", c.Audience,
		"omit it to leave the audience unchecked")
}

// Validate checks the MCP configuration; an absent audience falls back to the derived identifier.
func (c *MCPConfig) Validate() error {
	return validateOptionalAudience("server.security.mcp.audience", c.Audience,
		"omit it to use the server's own MCP resource identifier")
}

// validateOptionalAudience normalises and checks a configured audience; absent is always valid.
// Surrounding whitespace is trimmed rather than rejected, since it is never meaningful in an
// identifier. Only an empty value is an error, and only because it is the one that fails open: it
// leaves the gate unenforced. A merely malformed audience needs no check here, because it fails
// closed — no token can carry it, so every request is rejected until it is corrected.
func validateOptionalAudience(field string, audience *string, omitHint string) error {
	if audience == nil {
		return nil
	}
	*audience = strings.TrimSpace(*audience)
	if *audience == "" {
		return fmt.Errorf("%s must not be empty; %s", field, omitHint)
	}
	return nil
}

// Validate checks the token-revocation configuration. It runs only when the feature is enabled: an
// unsupported source is rejected, a negative sync interval is rejected, and a non-positive interval
// otherwise falls back to the default.
func (c *TokenRevocationConfig) Validate() error {
	if !c.IsEnabled() {
		return nil
	}
	if c.SyncIntervalSeconds < 0 {
		return fmt.Errorf(
			"server.security.token_revocation.sync_interval_seconds must be non-negative (got %d)",
			c.SyncIntervalSeconds)
	}
	if c.Source != "" && c.Source != tokenRevocationSourceDB {
		return fmt.Errorf(
			"server.security.token_revocation.source %q is not supported (supported: %q)",
			c.Source, tokenRevocationSourceDB)
	}
	return nil
}

// maxProcessorTimeout caps the processor timeout in seconds, since the call blocks an interactive login.
const maxProcessorTimeout = 30

// Validate checks that the authorization details processor timeout, when set, is within bounds.
func (c *AuthorizationDetailsConfig) Validate() error {
	if c.ProcessorTimeout == 0 {
		return nil
	}
	if c.ProcessorTimeout < 0 || c.ProcessorTimeout > maxProcessorTimeout {
		return fmt.Errorf("oauth.authorization_details.processor_timeout must be between 1 and %d (got %d)",
			maxProcessorTimeout, c.ProcessorTimeout)
	}
	return nil
}

// ValidateProtectedResources checks that each oauth.protected_resources entry is an RFC 9728 resource
// identifier: an https URL with a host and no fragment.
func ValidateProtectedResources(resources []string) error {
	for i, resource := range resources {
		parsed, err := url.Parse(resource)
		if err != nil || parsed.Scheme != schemeHTTPS || parsed.Host == "" || strings.Contains(resource, "#") {
			return fmt.Errorf("oauth.protected_resources[%d] must be an https URL without a fragment (got %q)",
				i, resource)
		}
	}
	return nil
}

// Upper bounds for the back-channel logout retry settings. The retry wait doubles per attempt, so
// without them a large max_attempts or retry_delay overflows the wait to zero or less and the
// remaining attempts fire back to back. At the bounds the longest wait is 60s x 2^8, about 4.3 hours.
const (
	maxBackchannelRequestTimeout = 30
	maxBackchannelMaxAttempts    = 10
	maxBackchannelRetryDelay     = 60
)

// Validate checks the back-channel logout configuration when delivery is enabled: every tuning
// value must be positive, and the retry settings must stay within their upper bounds.
func (c *BackchannelLogoutConfig) Validate() error {
	if !c.IsEnabled() {
		return nil
	}
	positive := []struct {
		name  string
		value int64
	}{
		{"token_validity_period", c.TokenValidityPeriod},
		{"request_timeout", c.RequestTimeout},
		{"max_attempts", int64(c.MaxAttempts)},
		{"retry_delay", c.RetryDelay},
		{"max_in_flight", int64(c.MaxInFlight)},
		{"queue_size", int64(c.QueueSize)},
	}
	for _, f := range positive {
		if f.value <= 0 {
			return fmt.Errorf("oauth.logout.backchannel.%s must be positive (got %d)", f.name, f.value)
		}
	}
	bounded := []struct {
		name       string
		value, max int64
	}{
		{"request_timeout", c.RequestTimeout, maxBackchannelRequestTimeout},
		{"max_attempts", int64(c.MaxAttempts), maxBackchannelMaxAttempts},
		{"retry_delay", c.RetryDelay, maxBackchannelRetryDelay},
	}
	for _, f := range bounded {
		if f.value > f.max {
			return fmt.Errorf("oauth.logout.backchannel.%s must be at most %d (got %d)", f.name, f.max, f.value)
		}
	}
	return nil
}

// IsConfigured reports whether any DPoP field has been set. When false, callers should
// skip validation: this matches the convention used by TrustedIssuerConfig and keeps
// config-loading tests that omit the dpop section working without surprise failures.
func (c *DPoPConfig) IsConfigured() bool {
	return c.Required || c.IatWindow != 0 || c.Leeway != 0 ||
		c.MaxJTILength != 0 || len(c.AllowedAlgs) > 0
}

// Validate ensures DPoP configuration values are within accepted bounds and the
// allowed_algs list contains only asymmetric JWS algorithms supported for DPoP.
func (c *DPoPConfig) Validate() error {
	if !c.IsConfigured() {
		return nil
	}
	if c.IatWindow <= 0 {
		return fmt.Errorf("oauth.dpop.iat_window must be greater than 0")
	}
	if c.Leeway < 0 {
		return fmt.Errorf("oauth.dpop.leeway must be greater than or equal to 0")
	}
	if c.MaxJTILength <= 0 {
		return fmt.Errorf("oauth.dpop.max_jti_length must be greater than 0")
	}
	if len(c.AllowedAlgs) == 0 {
		return fmt.Errorf("oauth.dpop.allowed_algs must contain at least one algorithm")
	}
	supported := map[string]struct{}{
		"ES256": {}, "ES384": {}, "ES512": {},
		"PS256": {},
		"RS256": {}, "RS512": {},
		"EdDSA":     {},
		"ML-DSA-44": {}, "ML-DSA-65": {}, "ML-DSA-87": {},
	}
	for _, alg := range c.AllowedAlgs {
		if _, ok := supported[alg]; !ok {
			return fmt.Errorf("oauth.dpop.allowed_algs contains unsupported or symmetric algorithm: %q", alg)
		}
	}
	return nil
}

// IsConfigured reports whether any ClientAssertion field has been set.
func (c *ClientAssertionConfig) IsConfigured() bool {
	return c.MaxLifetime != 0 || c.MaxIatAge != 0
}

// Validate ensures the client assertion validation policy values are within accepted bounds.
func (c *ClientAssertionConfig) Validate() error {
	if !c.IsConfigured() {
		return nil
	}
	if c.MaxLifetime <= 0 {
		return fmt.Errorf("oauth.client_assertion.max_lifetime must be greater than 0")
	}
	if c.MaxIatAge <= 0 {
		return fmt.Errorf("oauth.client_assertion.max_iat_age must be greater than 0")
	}
	return nil
}

// IsConfigured reports whether the trusted issuer feature is configured and active.
// Setting issuer is the activation signal; jwks_url and audience are then required.
func (c *TrustedIssuerConfig) IsConfigured() bool {
	return c.Issuer != ""
}

// Validate checks the trusted issuer configuration for correctness.
// When issuer is set, jwks_url and audience must also be set.
// JWKS URL must use HTTPS to prevent MITM attacks on public key retrieval.
// HTTP is allowed only for localhost/127.0.0.1 to support local development and tests.
func (c *TrustedIssuerConfig) Validate() error {
	// The lookup is checked whether or not the issuer is set: a lookup half set up would fail every
	// read of who did what, with nothing at start-up to say why.
	if err := c.UserLookup.Validate(); err != nil {
		return err
	}
	if !c.IsConfigured() {
		return nil
	}
	if c.JWKSURL == "" {
		return fmt.Errorf("trusted_issuer.jwks_url must be set when trusted_issuer.issuer is set")
	}
	if c.Audience == "" {
		return fmt.Errorf("trusted_issuer.audience must be set when trusted_issuer.issuer is set")
	}

	parsed, err := url.Parse(c.JWKSURL)
	if err != nil {
		return fmt.Errorf("trusted_issuer.jwks_url is not a valid URL: %w", err)
	}
	switch parsed.Scheme {
	case schemeHTTPS:
		return nil
	case schemeHTTP:
		host := parsed.Hostname()
		if host == localhost || host == "127.0.0.1" || host == "::1" {
			return nil
		}
		return fmt.Errorf(
			"trusted_issuer.jwks_url must use https (got http://%s); "+
				"http is only allowed for localhost", host)
	default:
		return fmt.Errorf("trusted_issuer.jwks_url must use https scheme (got %q)", parsed.Scheme)
	}
}

// Validate checks the ACR-AMR mapping for configuration errors.
func (c *AuthClassConfig) Validate() error {
	amrSet := make(map[string]struct{}, len(c.Amrs))
	for _, amr := range c.Amrs {
		if strings.TrimSpace(amr) == "" {
			return fmt.Errorf("auth_class: AMR entry must not be empty")
		}
		amrSet[amr] = struct{}{}
	}

	if len(c.AcrAMR) == 0 {
		return nil
	}

	for acr, amrKeys := range c.AcrAMR {
		if strings.TrimSpace(acr) == "" {
			return fmt.Errorf("auth_class: ACR value must not be empty")
		}
		if len(amrKeys) == 0 {
			return fmt.Errorf("auth_class: ACR %q has an empty AMR list", acr)
		}
		for _, amrKey := range amrKeys {
			if strings.TrimSpace(amrKey) == "" {
				return fmt.Errorf("auth_class: ACR %q references an empty AMR key", acr)
			}
			if _, ok := amrSet[amrKey]; !ok {
				return fmt.Errorf("auth_class: ACR %q references unknown AMR key %q", acr, amrKey)
			}
		}
	}

	return nil
}

// GetServerURL constructs the server URL from the server configuration.
// It uses PublicURL if set, otherwise constructs from hostname, port, and scheme.
func GetServerURL(server *ServerConfig) string {
	if server.PublicURL != "" {
		return server.PublicURL
	}
	scheme := schemeHTTPS
	if server.HTTPOnly {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s:%d", scheme, server.Hostname, server.Port)
}

// Validate checks the user lookup: when its URL is set, it must carry {id} and be an http(s) URL, and the
// token endpoint and the client that asks it must be set.
func (c *UserLookupConfig) Validate() error {
	if !c.Enabled() {
		return nil
	}
	var problem string
	switch {
	case !strings.Contains(c.URL, "{id}"):
		problem = "url must carry {id} where the user's id goes"
	case !isHTTPURL(c.URL):
		problem = "url is not an http(s) URL"
	case !isHTTPURL(c.TokenURL):
		problem = "token_url is not an http(s) URL"
	case strings.TrimSpace(c.ClientID) == "" || strings.TrimSpace(c.ClientSecret) == "":
		problem = "client_id and client_secret must be set when url is set"
	case c.CacheTTL < 0:
		problem = "cache_ttl must not be negative"
	default:
		return nil
	}
	return fmt.Errorf("trusted_issuer.user_lookup.%s", problem)
}

// isHTTPURL reports whether raw is an absolute http or https URL.
func isHTTPURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (parsed.Scheme == schemeHTTPS || parsed.Scheme == schemeHTTP) && parsed.Host != ""
}
