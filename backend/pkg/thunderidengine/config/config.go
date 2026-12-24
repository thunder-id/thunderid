// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package config holds Thunder ID engine configuration types shared across packages.
package config

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"

	"gopkg.in/yaml.v3"
)

// TrustedIssuerConfig holds configuration for trusted external issuer authentication.
// Setting Issuer activates the feature: the server trusts tokens carrying that iss claim
// and validates them via the external authentication server's JWKS endpoint. When Issuer
// is set, JWKSURL and Audience are required and the server fails to start if either is
// missing.
//
// Per RFC 9068 §2.2 and RFC 8707, the Audience field must be set to this server's own
// identifier (typically its public URL). The frontend must include a matching "resource"
// parameter in the authorization request so the auth server sets the token's "aud" claim
// to this server's identifier.
//
// RequiredClaims enforces that incoming tokens contain specific claims with expected values.
// Each entry specifies a claim name and the value it must hold. If any required claim is
// missing or does not match, the token is rejected.
type TrustedIssuerConfig struct {
	Issuer         string          `yaml:"issuer"          json:"issuer"`
	JWKSURL        string          `yaml:"jwks_url"        json:"jwks_url"`
	Audience       string          `yaml:"audience"        json:"audience"`
	RequiredClaims []RequiredClaim `yaml:"required_claims" json:"required_claims"`
	// CACertFile is a PEM file of the certificate authorities the issuer's endpoints are verified
	// against, for an issuer whose certificate the system does not already trust. Unset, the system's
	// authorities are used.
	CACertFile string `yaml:"ca_cert_file" json:"ca_cert_file"`
	// UserIDClaim names the claim a caller's id is read from where the caller is recorded, such as who
	// captured a configuration version or applied one to a gateway. It defaults to sub.
	UserIDClaim string `yaml:"user_id_claim" json:"user_id_claim"`
	// UserLookup is how a recorded user's id is put a name to when the record is read. Names are not
	// stored; they are read from the issuer's user API with a token the configured client obtains.
	UserLookup UserLookupConfig `yaml:"user_lookup" json:"user_lookup"`
}

// UserIDClaimOrDefault reports the claim a caller's id is read from, sub by default.
func (c TrustedIssuerConfig) UserIDClaimOrDefault() string {
	return cmp.Or(strings.TrimSpace(c.UserIDClaim), "sub")
}

// UserLookupConfig names the trusted issuer's user API and the client that may call it, so a control
// plane shows who captured or applied a version by name without keeping names in its own store.
type UserLookupConfig struct {
	// URL is the issuer's endpoint for one user, with {id} where the user's id goes, such as
	// https://cloud.example.com/users/{id}. Unset, recorded users are shown by id alone.
	URL string `yaml:"url" json:"url"`
	// TokenURL is the issuer's token endpoint, asked for a client credentials token for the lookups.
	TokenURL string `yaml:"token_url" json:"token_url"`
	// ClientID and ClientSecret are the machine-to-machine application registered at the issuer for
	// the lookups.
	ClientID     string `yaml:"client_id"     json:"client_id"`
	ClientSecret string `yaml:"client_secret" json:"client_secret"`
	// Scopes are what the token is asked for, as the user endpoint requires.
	Scopes []string `yaml:"scopes" json:"scopes"`
	// NameAttribute is the attribute of the user the name is read from, username by default.
	NameAttribute string `yaml:"name_attribute" json:"name_attribute"`
	// CacheTTL is how long a name once read is kept, in seconds, 300 by default.
	CacheTTL int `yaml:"cache_ttl" json:"cache_ttl"`
}

// Enabled reports whether recorded users are put a name to at all.
func (c UserLookupConfig) Enabled() bool {
	return strings.TrimSpace(c.URL) != ""
}

// UserURL is the URL of one user's record at the issuer.
func (c UserLookupConfig) UserURL(id string) string {
	return strings.ReplaceAll(strings.TrimSpace(c.URL), "{id}", url.PathEscape(id))
}

// NameAttributeOrDefault reports the attribute a user's name is read from, username by default.
func (c UserLookupConfig) NameAttributeOrDefault() string {
	return cmp.Or(strings.TrimSpace(c.NameAttribute), "username")
}

// CacheTTLOrDefault reports how long a name once read is kept, five minutes by default.
func (c UserLookupConfig) CacheTTLOrDefault() time.Duration {
	return time.Duration(cmp.Or(c.CacheTTL, 300)) * time.Second
}

// SecurityConfig holds the security-related configuration details.
//
// JWKSCacheTTL controls how long fetched JWKS responses are reused from the in-process
// cache before being re-fetched. It is not specific to trusted_issuer: the same cache
// backs every JWKS consumer in the server (trusted issuer validation, federated OIDC
// authenticators such as Google, etc.), so the setting lives at the security level
// rather than nested under any particular consumer. Value is in seconds; zero disables
// the cache; negative values are rejected at load time.
type SecurityConfig struct {
	JWKSCacheTTL           int                   `yaml:"jwks_cache_ttl"           json:"jwks_cache_ttl"`
	TrustedIssuer          TrustedIssuerConfig   `yaml:"trusted_issuer"           json:"trusted_issuer"`
	SystemPermissionPrefix string                `yaml:"system_permission_prefix" json:"system_permission_prefix"`
	TokenRevocation        TokenRevocationConfig `yaml:"token_revocation"         json:"token_revocation"`
	// ManagementAPIKeyHash is the SHA-256 hex digest of a key presented as `API-Key: <key>`, which
	// authenticates a caller on these APIs and no others:
	//
	//     /import, /import/**
	//     /variables, /variables/**
	//     /secrets, /secrets/**
	//
	// Everything else stays behind OAuth. This is the digest, not the key, so a leaked configuration
	// file yields nothing a caller can present. Empty disables it, which is the default.
	//
	// It is one long-lived key that cannot be scoped per caller or revoked without a restart, so
	// prefer an OAuth client wherever one can be obtained. See the deployment configuration guide.
	ManagementAPIKeyHash string `yaml:"management_api_key_hash" json:"management_api_key_hash"`

	// DirectAuthSecret gates the Direct API endpoints (/auth/**, /register/passkey/**, /access/**).
	// When set, callers must present this value in the Direct-Auth-Secret header; when empty, those
	// endpoints are blocked (secure by default).
	DirectAuthSecret string `yaml:"direct_auth_secret" json:"direct_auth_secret"`

	REST RESTConfig `yaml:"rest" json:"rest"`
	MCP  MCPConfig  `yaml:"mcp"  json:"mcp"`
}

// ManagementAPIKeyDigest returns the configured management API key digest with any surrounding
// whitespace and control characters removed, or "" when none is configured. It is the one rule for
// both questions: the key authenticator compares presented keys against this value, and the APIs
// that only the key may call are restricted when it is not empty, so the two always agree.
func (c SecurityConfig) ManagementAPIKeyDigest() string {
	return strings.TrimFunc(c.ManagementAPIKeyHash, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	})
}

// HasManagementAPIKey reports whether a management API key digest is configured. A value of nothing
// but whitespace and control characters counts as unset.
func (c SecurityConfig) HasManagementAPIKey() bool {
	return c.ManagementAPIKeyDigest() != ""
}

// RESTConfig configures the REST API gate. Audience is the RFC 8707 resource indicator a
// self-issued token must carry; nil leaves it unchecked, since REST authorizes by scope.
type RESTConfig struct {
	Audience *string `yaml:"audience" json:"audience"`
}

// MCPConfig configures the MCP server. Audience is the MCP resource identifier: both the required
// token audience and the RFC 9728 published "resource". The MCP spec makes the check mandatory, so
// nil falls back to the derived identifier rather than disabling it.
type MCPConfig struct {
	Audience *string `yaml:"audience" json:"audience"`
}

// TokenRevocationConfig configures the Resource Server's token-revocation enforcement: an in-memory
// cache of revoked tokens synced from a source on a fixed interval. When disabled, protected
// endpoints do not check revocation.
//
// Source selects where the deny list is synced from. Only "db" (the runtime persistent database) is supported
// today; future values may include an endpoint or event stream. SyncIntervalSeconds bounds how stale
// the cache may be; a non-positive value falls back to the built-in default.
type TokenRevocationConfig struct {
	// Enabled uses a pointer so an explicit false in deployment.yaml overrides the
	// default.json default of true; a nil pointer means "not set" and keeps the default.
	Enabled             *bool  `yaml:"enabled"               json:"enabled"`
	Source              string `yaml:"source"                json:"source"`
	SyncIntervalSeconds int    `yaml:"sync_interval_seconds" json:"sync_interval_seconds"`
}

// IsEnabled reports whether Resource Server token-revocation enforcement is enabled,
// defaulting to false when unset (an explicit default lives in default.json).
func (c TokenRevocationConfig) IsEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

// tokenRevocationSourceDB is the operation-database sync source, the only supported
// token_revocation.source value today.
const tokenRevocationSourceDB = "db"

// KeyConfig holds the key configuration details.
type KeyConfig struct {
	ID       string `yaml:"id"        json:"id"`
	CertFile string `yaml:"cert_file" json:"cert_file"`
	KeyFile  string `yaml:"key_file"  json:"key_file"`
}

// CacheProperty defines the properties for individual caches.
type CacheProperty struct {
	Name           string `yaml:"name"            json:"name"`
	Disabled       bool   `yaml:"disabled"        json:"disabled"`
	Size           int    `yaml:"size"            json:"size"`
	TTL            int    `yaml:"ttl"             json:"ttl"`
	EvictionPolicy string `yaml:"eviction_policy" json:"eviction_policy"`
}

// CacheConfig holds the cache configuration details.
type CacheConfig struct {
	Disabled        bool            `yaml:"disabled"             json:"disabled"`
	Type            string          `yaml:"type"                 json:"type"`
	Size            int             `yaml:"size"                 json:"size"`
	TTL             int             `yaml:"ttl"                  json:"ttl"`
	EvictionPolicy  string          `yaml:"eviction_policy"      json:"eviction_policy"`
	CleanupInterval int             `yaml:"cleanup_interval"     json:"cleanup_interval"`
	Properties      []CacheProperty `yaml:"properties,omitempty" json:"properties,omitempty"`
	Redis           RedisConfig     `yaml:"redis"                json:"redis"`
}

// RedisConfig holds the Redis connection configuration.
type RedisConfig struct {
	Address           string         `yaml:"address"              json:"address"`
	Username          string         `yaml:"username"             json:"username"`
	Password          string         `yaml:"password"             json:"password"`
	DB                int            `yaml:"db"                   json:"db"`
	KeyPrefix         string         `yaml:"key_prefix"           json:"key_prefix"`
	MaxRetries        int            `yaml:"max_retries"          json:"max_retries"`
	MinRetryBackoffMS int            `yaml:"min_retry_backoff_ms" json:"min_retry_backoff_ms"`
	MaxRetryBackoffMS int            `yaml:"max_retry_backoff_ms" json:"max_retry_backoff_ms"`
	DialTimeoutMS     int            `yaml:"dial_timeout_ms"      json:"dial_timeout_ms"`
	ReadTimeoutMS     int            `yaml:"read_timeout_ms"      json:"read_timeout_ms"`
	WriteTimeoutMS    int            `yaml:"write_timeout_ms"     json:"write_timeout_ms"`
	TLS               RedisTLSConfig `yaml:"tls" json:"tls"`
}

// RedisTLSConfig holds the TLS settings for a Redis connection.
type RedisTLSConfig struct {
	Enabled            bool   `yaml:"enabled"              json:"enabled"`
	CAFile             string `yaml:"ca_file"              json:"ca_file"`
	CertFile           string `yaml:"cert_file"            json:"cert_file"`
	KeyFile            string `yaml:"key_file"             json:"key_file"`
	ServerName         string `yaml:"server_name"          json:"server_name"`
	InsecureSkipVerify bool   `yaml:"insecure_skip_verify" json:"insecure_skip_verify"`
}

// ServerConfig holds the server configuration details.
type ServerConfig struct {
	Hostname                   string               `yaml:"hostname"   json:"hostname"`
	Port                       int                  `yaml:"port"       json:"port"`
	HTTPOnly                   bool                 `yaml:"http_only"  json:"http_only"`
	PublicURL                  string               `yaml:"public_url" json:"public_url"`
	ProductName                string               `yaml:"product_name" json:"product_name"`
	Identifier                 string               `yaml:"identifier" json:"identifier"`
	SystemOUID                 string               `yaml:"system_ou_id" json:"system_ou_id"`
	SecurityConfig             SecurityConfig       `yaml:"security"   json:"security"`
	EnableOUQualifiedEndpoints bool                 `yaml:"enable_ou_qualified_endpoints" json:"enable_ou_qualified_endpoints"` //nolint:lll // one tag pair
	TrustedProxies             []TrustedProxyConfig `yaml:"trusted_proxies" json:"trusted_proxies"`
	Timeouts                   ServerTimeouts       `yaml:"timeouts"   json:"timeouts"`
	// AllowPrivateAddresses lets calls to administrator-configured destinations reach loopback,
	// link-local, private and other non-public addresses. Off by default.
	AllowPrivateAddresses bool `yaml:"allow_private_addresses" json:"allow_private_addresses"`
}

// TrustedProxyConfig is a reverse proxy, or a range of them, and the header it reports the client IP in.
type TrustedProxyConfig struct {
	// CIDR is the range the proxy connects from, such as "10.0.1.0/24" or "172.28.0.10/32".
	CIDR string `yaml:"cidr" json:"cidr"`
	// Header is the request header the proxy sets the client IP in. Defaults to "x-forwarded-for".
	Header string `yaml:"header" json:"header"`
}

// The timeouts a server uses for a value that is not positive, the same as default.json ships. Go's
// HTTP server reads zero or less as no limit, which for the header read would drop the guard against
// slow clients, so a configuration built without default.json, or a value set to zero or less, falls
// back to these instead.
const (
	defaultReadHeaderTimeout = 10 * time.Second
	defaultWriteTimeout      = 10 * time.Second
	defaultIdleTimeout       = 120 * time.Second
)

// ServerTimeouts bounds how long the HTTP server waits on a connection, in seconds. They apply to
// every route; a route that needs longer to answer extends its own write deadline from its own key.
type ServerTimeouts struct {
	// ReadHeaderSeconds bounds reading a request's headers, which guards against clients that send
	// them slowly to hold connections open.
	ReadHeaderSeconds int `yaml:"read_header_seconds" json:"read_header_seconds"`
	// WriteSeconds bounds a request from the end of its headers until the response is written. A
	// route known to run longer, such as applying a configuration version or the import that applies
	// it, extends its own deadline from its own key rather than raising this one for every route.
	WriteSeconds int `yaml:"write_seconds" json:"write_seconds"`
	// IdleSeconds bounds how long a kept-alive connection waits for its next request.
	IdleSeconds int `yaml:"idle_seconds" json:"idle_seconds"`
}

// ReadHeader is how long the server waits for a request's headers, the default when not positive.
func (t ServerTimeouts) ReadHeader() time.Duration {
	return positiveSeconds(t.ReadHeaderSeconds, defaultReadHeaderTimeout)
}

// Write is how long a request may take to answer after its headers, the default when not positive.
func (t ServerTimeouts) Write() time.Duration {
	return positiveSeconds(t.WriteSeconds, defaultWriteTimeout)
}

// Idle is how long a kept-alive connection waits for its next request, the default when not positive.
func (t ServerTimeouts) Idle() time.Duration {
	return positiveSeconds(t.IdleSeconds, defaultIdleTimeout)
}

// positiveSeconds is seconds as a duration, or fallback when seconds is not positive or too large for a
// duration, which would otherwise wrap around to a value the server reads as no limit.
func positiveSeconds(seconds int, fallback time.Duration) time.Duration {
	if seconds <= 0 || int64(seconds) > int64(math.MaxInt64/time.Second) {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

// GateClientConfig holds the client configuration details.
type GateClientConfig struct {
	Hostname     string `yaml:"hostname"      json:"hostname"`
	Port         int    `yaml:"port"          json:"port"`
	Scheme       string `yaml:"scheme"        json:"scheme"`
	Path         string `yaml:"path"          json:"path"`
	LoginPath    string `yaml:"login_path"    json:"login_path"`
	SignOutPath  string `yaml:"signout_path"   json:"signout_path"`
	ErrorPath    string `yaml:"error_path"    json:"error_path"`
	CallbackPath string `yaml:"callback_path" json:"callback_path"`
}

// EncryptionConfig holds the encryption configuration details.
type EncryptionConfig struct {
	Key string `yaml:"key" json:"key"`
}

// AttributeCacheConfig holds the attribute cache configuration details.
type AttributeCacheConfig struct {
	Encryption AttributeCacheEncryptionConfig `yaml:"encryption" json:"encryption"`
}

// AttributeCacheEncryptionConfig holds the attribute cache encryption configuration details.
type AttributeCacheEncryptionConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
}

// JWTConfig holds the JWT configuration details.
type JWTConfig struct {
	Issuer         string `yaml:"issuer"           json:"issuer"`
	ValidityPeriod int64  `yaml:"validity_period"  json:"validity_period"`
	Audience       string `yaml:"audience"         json:"audience"`
	PreferredKeyID string `yaml:"preferred_key_id" json:"preferred_key_id"`
	Leeway         int64  `yaml:"leeway"           json:"leeway"`
}

// AuthClassConfig holds the ACR-AMR mapping configuration.
type AuthClassConfig struct {
	Amrs   []string            `yaml:"amrs"    json:"amrs"`
	AcrAMR map[string][]string `yaml:"acr_amr" json:"acr_amr"`
}

// RefreshTokenConfig holds the refresh token configuration details.
type RefreshTokenConfig struct {
	RenewOnGrant bool `yaml:"renew_on_grant"           json:"renew_on_grant"`
	// RevokePreviousOnRenew uses a pointer so an explicit false in deployment.yaml overrides
	// the default.json default of true; a nil pointer means "not set" and keeps the default.
	RevokePreviousOnRenew *bool `yaml:"revoke_previous_on_renew" json:"revoke_previous_on_renew"`
	ValidityPeriod        int64 `yaml:"validity_period"          json:"validity_period"`
}

// RevokePreviousOnRenewEnabled reports whether the previous refresh token is revoked on renewal,
// defaulting to false when unset (an explicit default lives in default.json).
func (c RefreshTokenConfig) RevokePreviousOnRenewEnabled() bool {
	return c.RevokePreviousOnRenew != nil && *c.RevokePreviousOnRenew
}

// AuthorizationCodeConfig holds the authorization code configuration details.
type AuthorizationCodeConfig struct {
	ValidityPeriod int64 `yaml:"validity_period" json:"validity_period"`
}

// AuthorizationRequestConfig holds the authorization request context configuration details.
type AuthorizationRequestConfig struct {
	// ValidityPeriod is how long (in seconds) the authorization request context survives while the
	// user completes the login flow at the gate.
	ValidityPeriod int64 `yaml:"validity_period" json:"validity_period"`
}

// DCRConfig holds the Dynamic Client Registration configuration.
type DCRConfig struct {
	Enabled  *bool `yaml:"enabled" json:"enabled"`
	Insecure bool  `yaml:"insecure" json:"insecure"`
}

// IsEnabled returns whether DCR is enabled, defaulting to false if unset
// (an explicit default lives in default.json).
func (c DCRConfig) IsEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

// CIMDConfig holds the OAuth Client ID Metadata Document configuration.
type CIMDConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// IsEnabled returns whether CIMD is enabled, defaulting to false if unset
// (an explicit default lives in default.json).
func (c CIMDConfig) IsEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

// IDJAGConfig holds the deployment-wide Identity Assertion JWT Authorization Grant (ID-JAG) switches.
// Each applies on top of the per-client and per-connection ID-JAG settings: when off, the role is off
// whatever those settings say.
type IDJAGConfig struct {
	// Issuance controls whether ID-JAGs are issued through token exchange.
	Issuance IDJAGRoleConfig `yaml:"issuance"   json:"issuance"`
	// Acceptance controls whether ID-JAGs from trusted issuers are accepted on the jwt-bearer grant.
	Acceptance IDJAGRoleConfig `yaml:"acceptance" json:"acceptance"`
}

// IDJAGRoleConfig switches one ID-JAG role on or off.
type IDJAGRoleConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// IsEnabled returns whether the ID-JAG role is enabled, defaulting to true if unset, as default.json does.
func (c IDJAGRoleConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// PARConfig holds the Pushed Authorization Request (RFC 9126) configuration.
type PARConfig struct {
	RequirePAR bool  `yaml:"require_par" json:"require_par"`
	ExpiresIn  int64 `yaml:"expires_in"  json:"expires_in"`
}

// DPoPConfig holds the OAuth 2.0 DPoP configuration.
type DPoPConfig struct {
	Required     bool     `yaml:"required"       json:"required"`
	IatWindow    int      `yaml:"iat_window"     json:"iat_window"`
	Leeway       int      `yaml:"leeway"         json:"leeway"`
	AllowedAlgs  []string `yaml:"allowed_algs"   json:"allowed_algs"`
	MaxJTILength int      `yaml:"max_jti_length" json:"max_jti_length"`
}

// CIBAConfig holds the CIBA configuration.
type CIBAConfig struct {
	IDTokenHintMaxAgeDays int `yaml:"id_token_hint_max_age_days" json:"id_token_hint_max_age_days"`
}

// ClientAssertionConfig holds the private_key_jwt client assertion validation policy.
type ClientAssertionConfig struct {
	// MaxLifetime caps how far (seconds) 'exp' may exceed 'iat' (or now, if 'iat' is absent).
	MaxLifetime int64 `yaml:"max_lifetime" json:"max_lifetime"`
	// MaxIatAge caps how far (seconds) 'iat' may be in the past, when present.
	MaxIatAge int64 `yaml:"max_iat_age" json:"max_iat_age"`
}

// DeviceGrantConfig holds the lifetime and polling interval for device authorization requests.
type DeviceGrantConfig struct {
	// ExpiresIn is the device authorization request lifetime in seconds.
	ExpiresIn int64 `yaml:"expires_in" json:"expires_in"`
	// Interval is the minimum token polling interval in seconds.
	Interval int64 `yaml:"interval" json:"interval"`
}

// OAuthConfig holds the OAuth configuration details.
type OAuthConfig struct {
	RefreshToken         RefreshTokenConfig         `yaml:"refresh_token"               json:"refresh_token"`
	AuthorizationCode    AuthorizationCodeConfig    `yaml:"authorization_code"          json:"authorization_code"`
	AuthorizationRequest AuthorizationRequestConfig `yaml:"authorization_request"       json:"authorization_request"`
	DCR                  DCRConfig                  `yaml:"dcr"                         json:"dcr"`
	CIMD                 CIMDConfig                 `yaml:"cimd"                        json:"cimd"`
	IDJAG                IDJAGConfig                `yaml:"id_jag"                      json:"id_jag"`
	PAR                  PARConfig                  `yaml:"par"                         json:"par"`
	DPoP                 DPoPConfig                 `yaml:"dpop"                        json:"dpop"`
	AuthClass            AuthClassConfig            `yaml:"auth_class"                  json:"auth_class"`
	CIBA                 CIBAConfig                 `yaml:"ciba"                        json:"ciba"`
	DeviceGrant          DeviceGrantConfig          `yaml:"device_grant"                json:"device_grant"`
	ClientAssertion      ClientAssertionConfig      `yaml:"client_assertion"            json:"client_assertion"`
	Revocation           RevocationConfig           `yaml:"revocation"                  json:"revocation"`
	// AllowWildcardRedirectURI enables wildcard pattern matching for redirect URIs.
	// When false (default), only exact redirect URI matching is performed.
	AllowWildcardRedirectURI bool `yaml:"allow_wildcard_redirect_uri" json:"allow_wildcard_redirect_uri"`
	// AllowedGrantTypes enables registering of only the configured grant types
	AllowedGrantTypes []string `yaml:"allowed_grant_types" json:"allowed_grant_types"`
	// AllowedResponseTypes enables registering of only the configured response types
	AllowedResponseTypes []string `yaml:"allowed_response_types" json:"allowed_response_types"`
	// AllowedAuthMethods lists allowed client token endpoint auth methods
	AllowedAuthMethods []string `yaml:"allowed_auth_methods" json:"allowed_auth_methods"`
	// ProtectedResources lists the protected resource identifiers advertised in the authorization
	// server metadata (RFC 9728 Section 4).
	ProtectedResources []string `yaml:"protected_resources" json:"protected_resources"`
	// AllowedScopes lists the OAuth scopes advertised as allowed by the server.
	AllowedScopes []string `yaml:"allowed_scopes" json:"allowed_scopes"`
	// AllowedClaims lists the claims advertised as allowed by the server.
	AllowedClaims []string `yaml:"allowed_claims" json:"allowed_claims"`
	// DefaultScopeClaimsMapping maps each allowed scope to the claims it implies.
	DefaultScopeClaimsMapping map[string][]string `yaml:"default_scope_claims_mapping" json:"default_scope_claims_mapping"` //nolint:lll
	// AllowedSubjectTypes lists the OIDC subject types advertised as allowed by the server.
	AllowedSubjectTypes []string `yaml:"allowed_subject_types" json:"allowed_subject_types"` //nolint:lll
	// SendServerErrorsToClient controls whether a flow failure that maps to the OAuth
	// server_error code is reported to the client. Denials (access_denied) are always
	// reported and are not affected. Nil means unset; the default lives in default.json.
	SendServerErrorsToClient *bool `yaml:"send_server_errors_to_client" json:"send_server_errors_to_client"`

	TokenRevocation OAuthTokenRevocationConfig `yaml:"token_revocation" json:"token_revocation"`
	Logout          LogoutConfig               `yaml:"logout" json:"logout"`
	// AuthorizationDetails holds the RFC 9396 authorization details configuration.
	AuthorizationDetails AuthorizationDetailsConfig `yaml:"authorization_details" json:"authorization_details"`
}

// AuthorizationDetailsConfig holds the RFC 9396 authorization details configuration.
type AuthorizationDetailsConfig struct {
	// ProcessorTimeout bounds one authorization details processor call, in seconds.
	ProcessorTimeout int64 `yaml:"processor_timeout" json:"processor_timeout"`
	// TypeMetadataEnabled serves the type metadata endpoint and advertises it in discovery.
	TypeMetadataEnabled *bool `yaml:"type_metadata_enabled" json:"type_metadata_enabled"`
}

// ProcessorTimeoutOrDefault reports the authorization details processor call timeout, five seconds by default.
func (c AuthorizationDetailsConfig) ProcessorTimeoutOrDefault() time.Duration {
	if c.ProcessorTimeout <= 0 {
		return 5 * time.Second
	}
	return time.Duration(c.ProcessorTimeout) * time.Second
}

// IsTypeMetadataEnabled returns whether the type metadata endpoint is served, defaulting to true if unset, as
// default.json does.
func (c AuthorizationDetailsConfig) IsTypeMetadataEnabled() bool {
	return c.TypeMetadataEnabled == nil || *c.TypeMetadataEnabled
}

// SendServerErrorsToClientEnabled reports whether server errors reach the client, defaulting to
// false when unset so that a missing key does not disclose an internal failure to the client.
func (c OAuthConfig) SendServerErrorsToClientEnabled() bool {
	return c.SendServerErrorsToClient != nil && *c.SendServerErrorsToClient
}

// OAuthTokenRevocationConfig holds the configuration details for the token revocation feature
type OAuthTokenRevocationConfig struct {
	// Enabled controls whether the OAuth token revocation endpoint is active. It uses a pointer
	// so an explicit false in deployment.yaml overrides the default.json default of true; a nil
	// pointer means "not set" and keeps the default.
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// IsEnabled reports whether the OAuth token revocation endpoint is active,
// defaulting to false when unset (an explicit default lives in default.json).
func (c OAuthTokenRevocationConfig) IsEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

// LogoutConfig holds the configuration details for the logout endpoint
type LogoutConfig struct {
	// Enabled controls whether the OAuth logout endpoint is active. It uses a pointer so an
	// explicit false in deployment.yaml overrides the default.json default of true; a nil
	// pointer means "not set" and keeps the default.
	Enabled *bool `yaml:"enabled" json:"enabled"`
	// Backchannel configures OIDC Back-Channel Logout delivery.
	Backchannel BackchannelLogoutConfig `yaml:"backchannel" json:"backchannel"`
}

// BackchannelLogoutConfig holds the settings for OIDC Back-Channel Logout delivery. Durations are
// in seconds. The defaults live in default.json.
type BackchannelLogoutConfig struct {
	// Enabled controls whether terminated sessions are announced to relying parties. It uses a
	// pointer so an explicit false in deployment.yaml overrides default.json; nil means "not set".
	Enabled *bool `yaml:"enabled" json:"enabled"`
	// TokenValidityPeriod is the lifetime of a logout token.
	TokenValidityPeriod int64 `yaml:"token_validity_period" json:"token_validity_period"`
	// RequestTimeout bounds one delivery attempt to a relying party, in seconds; at most 30.
	RequestTimeout int64 `yaml:"request_timeout" json:"request_timeout"`
	// MaxAttempts is the number of delivery attempts per relying party; 1 means no retry. At most 10.
	MaxAttempts int `yaml:"max_attempts" json:"max_attempts"`
	// RetryDelay is the wait before the second attempt, in seconds; it doubles on every further
	// attempt. At most 60. A Retry-After returned on 429 is honored up to the longest wait of that
	// schedule.
	RetryDelay int64 `yaml:"retry_delay" json:"retry_delay"`
	// MaxInFlight caps concurrent deliveries across the whole dispatcher.
	MaxInFlight int `yaml:"max_in_flight" json:"max_in_flight"`
	// QueueSize caps pending termination events; beyond it events are dropped and recorded.
	QueueSize int `yaml:"queue_size" json:"queue_size"`
}

// IsEnabled reports whether back-channel logout delivery is active, defaulting to false when
// unset (an explicit default lives in default.json).
func (c BackchannelLogoutConfig) IsEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

// IsEnabled reports whether the OAuth logout endpoint is active,
// defaulting to false when unset (an explicit default lives in default.json).
func (c LogoutConfig) IsEnabled() bool {
	return c.Enabled != nil && *c.Enabled
}

// RevocationConfig holds grant-scoped (token family) revocation settings.
type RevocationConfig struct {
	TokenFamily TokenFamilyRevocationConfig `yaml:"token_family" json:"token_family"`
	Criteria    CriteriaRevocationConfig    `yaml:"criteria"     json:"criteria"`
}

// CriteriaRevocationConfig bounds what one criteria-based revocation may write.
type CriteriaRevocationConfig struct {
	// MaxEntriesPerChange caps the deny-list rows one administrative revocation may write; 0 refuses every one.
	MaxEntriesPerChange int `yaml:"max_entries_per_change" json:"max_entries_per_change"`
}

// TokenFamilyRevocationConfig toggles the triggers that revoke a whole token family (one authorization
// grant). Each defaults to on (set in default.json), matching the fail-closed security posture.
// Each toggle uses a pointer so an explicit false in deployment.yaml overrides the default.json
// default of true; a nil pointer means "not set" and keeps the default.
type TokenFamilyRevocationConfig struct {
	// OnRefreshReplay revokes the family when a rotated (already-revoked) refresh token is replayed.
	// It has no effect unless refresh-token rotation (renew_on_grant) is enabled, since a token is only
	// revoked, and thus only replayable, once it has been rotated.
	OnRefreshReplay *bool `yaml:"on_refresh_replay"   json:"on_refresh_replay"`
	// OnExplicitRevoke revokes the family when a token carrying a tfid is revoked via RFC 7009, so a
	// login's access tokens drop with its refresh token.
	OnExplicitRevoke *bool `yaml:"on_explicit_revoke" json:"on_explicit_revoke"`
	// OnCodeReplay revokes the family when an authorization code is redeemed twice (replay).
	OnCodeReplay *bool `yaml:"on_code_replay"     json:"on_code_replay"`
}

// OnRefreshReplayEnabled reports whether the family is revoked on refresh-token replay,
// defaulting to false when unset (an explicit default lives in default.json).
func (c TokenFamilyRevocationConfig) OnRefreshReplayEnabled() bool {
	return c.OnRefreshReplay != nil && *c.OnRefreshReplay
}

// OnExplicitRevokeEnabled reports whether the family is revoked on explicit RFC 7009 revocation,
// defaulting to false when unset (an explicit default lives in default.json).
func (c TokenFamilyRevocationConfig) OnExplicitRevokeEnabled() bool {
	return c.OnExplicitRevoke != nil && *c.OnExplicitRevoke
}

// OnCodeReplayEnabled reports whether the family is revoked on authorization-code replay,
// defaulting to false when unset (an explicit default lives in default.json).
func (c TokenFamilyRevocationConfig) OnCodeReplayEnabled() bool {
	return c.OnCodeReplay != nil && *c.OnCodeReplay
}

// FlowConfig holds the configuration details for the flow service.
type FlowConfig struct {
	MaxVersionHistory     int    `yaml:"max_version_history" json:"max_version_history"`
	AutoInferRegistration bool   `yaml:"auto_infer_registration" json:"auto_infer_registration"`
	Store                 string `yaml:"store"               json:"store"`
	// Executors lists built-in executor names to register (e.g. CredentialsAuthExecutor).
	// When empty, all built-in executors are registered. When set, only listed executors
	// are available; omit only executors you intentionally disable on this node.
	Executors []string `yaml:"executors"    json:"executors"`
	// Interceptors lists built-in interceptor names to register (e.g. CaptchaInterceptor).
	// When empty, all built-in interceptors are registered. When set, only listed interceptors
	// are available; omit only interceptors you intentionally disable on this node.
	Interceptors []string `yaml:"interceptors" json:"interceptors"`
}

<<<<<<< HEAD
=======
// OpenID4VPConfig holds the engine-level OpenID4VP verifier settings shared by the server
// configuration and the verifier engine.
type OpenID4VPConfig struct {
	SigningKeyID               string   `yaml:"signing_key_id" json:"signing_key_id"`
	ResultRedirectURI          string   `yaml:"result_redirect_uri" json:"result_redirect_uri"`
	RequestAudience            string   `yaml:"request_audience" json:"request_audience"`
	ResponseEncValues          []string `yaml:"response_enc_values" json:"response_enc_values"`
	RequestValiditySeconds     int      `yaml:"request_validity_seconds" json:"request_validity_seconds"`
	StateTTLSeconds            int      `yaml:"state_ttl_seconds" json:"state_ttl_seconds"`
	LeewaySeconds              int      `yaml:"leeway_seconds" json:"leeway_seconds"`
	KeyBindingMaxAgeSeconds    int      `yaml:"key_binding_max_age_seconds" json:"key_binding_max_age_seconds"`     //nolint:lll
	ResultTokenValiditySeconds int      `yaml:"result_token_validity_seconds" json:"result_token_validity_seconds"` //nolint:lll
	// ResponseCodeTTLSeconds is how long the response_code issued on the wallet redirect can be exchanged.
	ResponseCodeTTLSeconds int `yaml:"response_code_ttl_seconds" json:"response_code_ttl_seconds"`
	// UserCodeTTLSeconds is how long a user code shown on the wallet device can be confirmed.
	UserCodeTTLSeconds int `yaml:"user_code_ttl_seconds" json:"user_code_ttl_seconds"`
	// UserCodeMaxAttempts is the number of wrong user code submissions after which the request fails.
	UserCodeMaxAttempts  int    `yaml:"user_code_max_attempts" json:"user_code_max_attempts"`
	RegistrationCertFile string `yaml:"registration_cert_file" json:"registration_cert_file"`
	EnforceTrustedIssuer bool   `yaml:"enforce_trusted_issuer" json:"enforce_trusted_issuer"`
	// EnforceKeyBinding uses a pointer so an explicit false overrides the default of true; a nil
	// pointer means "not set" and keeps the default.
	EnforceKeyBinding *bool                `yaml:"enforce_key_binding" json:"enforce_key_binding"`
	TrustedAnchors    []TrustedAnchorEntry `yaml:"trusted_anchors" json:"trusted_anchors"` //nolint:lll
	// Polling holds the intervals clients are told to use while waiting on a request.
	Polling OpenID4VPPollingConfig `yaml:"polling" json:"polling"`
	// RequestURIMethod is the HTTP method wallets must use to fetch the request object from
	// /openid4vp/request ("get" or "post"). Both methods are supported by the endpoint,
	// and the configured value is advertised as request_uri_method in the wallet deep link.
	RequestURIMethod string `yaml:"request_uri_method" json:"request_uri_method"`
	// RequireExpClaim uses a pointer so an explicit false overrides the default of true; a nil
	// pointer means "not set" and keeps the default.
	RequireExpClaim *bool `yaml:"require_exp_claim" json:"require_exp_claim"`
}

// OpenID4VPPollingConfig holds the intervals clients are told to use while waiting on a request.
type OpenID4VPPollingConfig struct {
	// PendingIntervalSeconds applies until the wallet fetches the request.
	PendingIntervalSeconds int `yaml:"pending_interval_seconds" json:"pending_interval_seconds"`
	// ActiveIntervalSeconds applies once the wallet has engaged with the request.
	ActiveIntervalSeconds int `yaml:"active_interval_seconds" json:"active_interval_seconds"`
}

// TrustedAnchorEntry is a trust anchor (root CA) whose PEM certificate roots the
// X.509 chains presented by credential issuers (via the x5c header). Trust
// anchors are configured once at the OpenID4VP engine level and shared by every
// presentation definition.
type TrustedAnchorEntry struct {
	Name     string `yaml:"name" json:"name"`
	CertFile string `yaml:"cert_file" json:"cert_file"`
}

// EnforceKeyBindingEnabled reports whether a Key Binding JWT is required, defaulting to true
// when unset.
func (c OpenID4VPConfig) EnforceKeyBindingEnabled() bool {
	return c.EnforceKeyBinding == nil || *c.EnforceKeyBinding
}

// RequireExpClaimEnabled reports whether a presented SD-JWT VC must carry an exp claim,
// defaulting to true when unset.
func (c OpenID4VPConfig) RequireExpClaimEnabled() bool {
	return c.RequireExpClaim == nil || *c.RequireExpClaim
}

>>>>>>> f58ac5ccc (Bug fixes and integration tests added)
// RequiredClaim defines a claim name and expected value that must be present in the token.
type RequiredClaim struct {
	Claim string `yaml:"claim" json:"claim"`
	Value string `yaml:"value" json:"value"`
}

// ResourceConfig holds the resource management configuration details.
type ResourceConfig struct {
	DefaultDelimiter string `yaml:"default_delimiter" json:"default_delimiter"`
	// Store defines the storage mode for resource servers.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store"             json:"store"`
}

// ObservabilityConfig holds the observability configuration details.
type ObservabilityConfig struct {
	Enabled     bool                      `yaml:"enabled"      json:"enabled"`
	Output      ObservabilityOutputConfig `yaml:"output"       json:"output"`
	FailureMode string                    `yaml:"failure_mode" json:"failure_mode"`
}

// ObservabilityOutputConfig holds observability output configuration.
type ObservabilityOutputConfig struct {
	File          ObservabilityFileConfig    `yaml:"file"          json:"file"`
	Console       ObservabilityConsoleConfig `yaml:"console"       json:"console"`
	OpenTelemetry ObservabilityOTelConfig    `yaml:"opentelemetry" json:"opentelemetry"`
}

// ObservabilityFileConfig captures file sink settings for observability events.
type ObservabilityFileConfig struct {
	Enabled       bool          `yaml:"enabled"        json:"enabled"`
	FilePath      string        `yaml:"file_path"      json:"file_path"`
	Format        string        `yaml:"format"         json:"format"`
	BufferSize    int           `yaml:"buffer_size"    json:"buffer_size"`
	FlushInterval time.Duration `yaml:"flush_interval" json:"flush_interval"`
	Categories    []string      `yaml:"categories"     json:"categories"`
}

// ObservabilityConsoleConfig captures console sink settings for observability events.
type ObservabilityConsoleConfig struct {
	Enabled    bool     `yaml:"enabled"    json:"enabled"`
	Format     string   `yaml:"format"     json:"format"`
	Categories []string `yaml:"categories" json:"categories"`
}

// ObservabilityOTelConfig holds OpenTelemetry configuration.
type ObservabilityOTelConfig struct {
	Enabled        bool     `yaml:"enabled"         json:"enabled"`
	ExporterType   string   `yaml:"exporter_type"   json:"exporter_type"`
	OTLPEndpoint   string   `yaml:"otlp_endpoint"   json:"otlp_endpoint"`
	ServiceName    string   `yaml:"service_name"    json:"service_name"`
	ServiceVersion string   `yaml:"service_version" json:"service_version"`
	Environment    string   `yaml:"environment"     json:"environment"`
	SampleRate     float64  `yaml:"sample_rate"     json:"sample_rate"`
	Categories     []string `yaml:"categories"      json:"categories"`
	// Insecure disables TLS for OTLP (not recommended for production)
	Insecure bool `yaml:"insecure"        json:"insecure"`
}

// LogConfig configures the engine's internal logger.
type LogConfig struct {
	// Level is the minimum log level: "debug", "info", "warn", or "error".
	// Empty keeps the engine's built-in default.
	Level string `yaml:"level" json:"level"`
	// Format selects the record format: "json" or "text" (default).
	Format string `yaml:"format" json:"format"`
}

// OriginConfig holds the allowed cross-origin origins for the engine's CORS-enabled endpoints
// (well-known discovery, JWKS, token, userinfo, and the rest of the OAuth surface). An empty
// AllowedOrigins leaves CORS disabled: no cross-origin request is allowed to read a response.
//
// The field uses the camelCase "allowedOrigins" tag (rather than this file's usual snake_case) to
// match the wire format the engine re-encodes it to internally.
type OriginConfig struct {
	AllowedOrigins []OriginEntry `yaml:"allowedOrigins" json:"allowedOrigins"`
}

// UnmarshalJSON decodes cfg, leaving AllowedOrigins nil when the field is omitted but rejecting
// an explicit "allowedOrigins": null, which would otherwise be indistinguishable from omission
// and silently disable CORS instead of failing validation.
func (c *OriginConfig) UnmarshalJSON(data []byte) error {
	var raw struct {
		AllowedOrigins json.RawMessage `json:"allowedOrigins"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.AllowedOrigins == nil {
		c.AllowedOrigins = nil
		return nil
	}
	if string(raw.AllowedOrigins) == "null" {
		return fmt.Errorf("thunderidengine: allowedOrigins must be a list, not null")
	}
	var entries []OriginEntry
	if err := json.Unmarshal(raw.AllowedOrigins, &entries); err != nil {
		return err
	}
	c.AllowedOrigins = entries
	return nil
}

// UnmarshalYAML decodes cfg, leaving AllowedOrigins nil when the field is omitted but rejecting
// an explicit "allowedOrigins: null" for the same reason as UnmarshalJSON.
func (c *OriginConfig) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("thunderidengine: origin configuration must be a mapping")
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value != "allowedOrigins" {
			continue
		}
		value := node.Content[i+1]
		if value.Tag == "!!null" {
			return fmt.Errorf("thunderidengine: allowedOrigins must be a list, not null")
		}
		var entries []OriginEntry
		if err := value.Decode(&entries); err != nil {
			return err
		}
		c.AllowedOrigins = entries
		return nil
	}
	c.AllowedOrigins = nil
	return nil
}

// OriginEntry is one allowed-origin entry: exactly one of Origin (a literal origin, e.g.
// "https://app.example.com") or Regex (a fully anchored pattern, e.g. "^https://.*\\.example\\.com$")
// must be set. Decoding from YAML or JSON enforces this; a bare string decodes to Origin, and an
// object of the shape { regex: "..." } decodes to Regex.
type OriginEntry struct {
	Origin string
	Regex  string
}

// toEntry renders the origin as its wire form: a bare string for a literal, or a { "regex": ... }
// object for a pattern.
func (o OriginEntry) toEntry() (any, error) {
	switch {
	case o.Origin != "" && o.Regex != "":
		return nil, fmt.Errorf("thunderidengine: OriginEntry must set exactly one of Origin or Regex, got both")
	case o.Regex != "":
		return map[string]string{"regex": o.Regex}, nil
	case o.Origin != "":
		return o.Origin, nil
	default:
		return nil, fmt.Errorf("thunderidengine: OriginEntry must set exactly one of Origin or Regex, got neither")
	}
}

// MarshalJSON encodes the origin to its wire form.
func (o OriginEntry) MarshalJSON() ([]byte, error) {
	entry, err := o.toEntry()
	if err != nil {
		return nil, err
	}
	return json.Marshal(entry)
}

// MarshalYAML encodes the origin to its wire form.
func (o OriginEntry) MarshalYAML() (any, error) {
	return o.toEntry()
}

// UnmarshalJSON decodes a JSON string into Origin, or an object of the shape { "regex": "..." }
// into Regex.
func (o *OriginEntry) UnmarshalJSON(data []byte) error {
	var literal string
	if err := json.Unmarshal(data, &literal); err == nil {
		*o = OriginEntry{Origin: literal}
		return nil
	}
	var obj struct {
		Regex string `json:"regex"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("thunderidengine: origin entry must be a string or { regex: ... } object: %w", err)
	}
	if obj.Regex == "" {
		return fmt.Errorf("thunderidengine: origin entry: regex object missing 'regex' field")
	}
	*o = OriginEntry{Regex: obj.Regex}
	return nil
}

// UnmarshalYAML decodes a YAML scalar into Origin, or a mapping of the shape { regex: "..." } into
// Regex.
func (o *OriginEntry) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		*o = OriginEntry{Origin: node.Value}
		return nil
	case yaml.MappingNode:
		var obj struct {
			Regex string `yaml:"regex"`
		}
		if err := node.Decode(&obj); err != nil {
			return fmt.Errorf("thunderidengine: origin entry: %w", err)
		}
		if obj.Regex == "" {
			return fmt.Errorf("thunderidengine: origin entry: regex object missing 'regex' field")
		}
		*o = OriginEntry{Regex: obj.Regex}
		return nil
	default:
		return fmt.Errorf("thunderidengine: origin entry must be a string or { regex: ... } object")
	}
}
