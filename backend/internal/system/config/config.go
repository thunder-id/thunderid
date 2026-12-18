// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package config provides structures and functions for loading and managing server configurations.
package config

import (
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	urlpath "path"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/log/rollingfile"
	"github.com/thunder-id/thunderid/internal/system/utils"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	yaml "gopkg.in/yaml.v3"
)

// TLSConfig holds the TLS configuration details.
type TLSConfig struct {
	MinVersion string `yaml:"min_version" json:"min_version"`
	CertFile   string `yaml:"cert_file"   json:"cert_file"`
	KeyFile    string `yaml:"key_file"    json:"key_file"`
}

// DataSource holds the individual database connection details.
// Type is the only common field; connection parameters live under the
// matching sub-struct (Postgres, SQLite, or Redis).
type DataSource struct {
	Type     string             `yaml:"type"     json:"type"`
	Postgres PostgresDataSource `yaml:"postgres" json:"postgres"`
	SQLite   SQLiteDataSource   `yaml:"sqlite"   json:"sqlite"`
	Redis    RedisDataSource    `yaml:"redis"    json:"redis"`
}

// PostgresDataSource holds PostgreSQL-specific connection details.
type PostgresDataSource struct {
	Hostname          string `yaml:"hostname"             json:"hostname"`
	Port              int    `yaml:"port"                 json:"port"`
	Name              string `yaml:"name"                 json:"name"`
	Username          string `yaml:"username"             json:"username"`
	Password          string `yaml:"password"             json:"password"`
	SSLMode           string `yaml:"sslmode"              json:"sslmode"`
	MaxOpenConns      int    `yaml:"max_open_conns"       json:"max_open_conns"`
	MaxIdleConns      int    `yaml:"max_idle_conns"       json:"max_idle_conns"`
	ConnMaxLifetime   int    `yaml:"conn_max_lifetime"    json:"conn_max_lifetime"`
	MaxRetries        int    `yaml:"max_retries"          json:"max_retries"`
	MinRetryBackoffMS int    `yaml:"min_retry_backoff_ms" json:"min_retry_backoff_ms"`
	MaxRetryBackoffMS int    `yaml:"max_retry_backoff_ms" json:"max_retry_backoff_ms"`
}

// SQLiteDataSource holds SQLite-specific connection details.
type SQLiteDataSource struct {
	Path              string `yaml:"path"                 json:"path"`
	Options           string `yaml:"options"              json:"options"`
	MaxOpenConns      int    `yaml:"max_open_conns"       json:"max_open_conns"`
	MaxIdleConns      int    `yaml:"max_idle_conns"       json:"max_idle_conns"`
	ConnMaxLifetime   int    `yaml:"conn_max_lifetime"    json:"conn_max_lifetime"`
	MaxRetries        int    `yaml:"max_retries"          json:"max_retries"`
	MinRetryBackoffMS int    `yaml:"min_retry_backoff_ms" json:"min_retry_backoff_ms"`
	MaxRetryBackoffMS int    `yaml:"max_retry_backoff_ms" json:"max_retry_backoff_ms"`
}

// RedisDataSource holds Redis-specific connection details.
type RedisDataSource struct {
	Address           string                      `yaml:"address"              json:"address"`
	Username          string                      `yaml:"username"             json:"username"`
	Password          string                      `yaml:"password"             json:"password"`
	DB                int                         `yaml:"db"                   json:"db"`
	KeyPrefix         string                      `yaml:"key_prefix"           json:"key_prefix"`
	MaxRetries        int                         `yaml:"max_retries"          json:"max_retries"`
	MinRetryBackoffMS int                         `yaml:"min_retry_backoff_ms" json:"min_retry_backoff_ms"`
	MaxRetryBackoffMS int                         `yaml:"max_retry_backoff_ms" json:"max_retry_backoff_ms"`
	DialTimeoutMS     int                         `yaml:"dial_timeout_ms"      json:"dial_timeout_ms"`
	ReadTimeoutMS     int                         `yaml:"read_timeout_ms"      json:"read_timeout_ms"`
	WriteTimeoutMS    int                         `yaml:"write_timeout_ms"     json:"write_timeout_ms"`
	TLS               engineconfig.RedisTLSConfig `yaml:"tls" json:"tls"`
}

// DatabaseConfig holds the different database configuration details.
type DatabaseConfig struct {
	Config            DataSource `yaml:"config"             json:"config"`
	RuntimeTransient  DataSource `yaml:"runtime_transient"  json:"runtime_transient"`
	Entity            DataSource `yaml:"entity"             json:"entity"`
	RuntimePersistent DataSource `yaml:"runtime_persistent" json:"runtime_persistent"`
}

// NotificationConfig holds the notification configuration details.
type NotificationConfig struct {
	OTP      OTPConfig                  `yaml:"otp"      json:"otp"`
	Template NotificationTemplateConfig `yaml:"template" json:"template"`
}

// NotificationTemplateConfig holds the storage mode and content-length limits for notification
// templates.
type NotificationTemplateConfig struct {
	// Store defines the storage mode for notification templates.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode).
	// If not specified, falls back to the global declarative_resources.enabled setting:
	//   - enabled = true: behaves as "declarative"
	//   - enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`

	// Per-channel subject/body length limits in characters. A value of 0 uses the default (see the
	// LengthLimit accessors); a negative value fails startup (see Validate).
	MaxSubjectLength   int `yaml:"max_subject_length"    json:"max_subject_length"`
	MaxEmailBodyLength int `yaml:"max_email_body_length" json:"max_email_body_length"`
	MaxSMSBodyLength   int `yaml:"max_sms_body_length"   json:"max_sms_body_length"`
}

// Default content-length limits (in characters) applied by the LengthLimit accessors when the
// corresponding config value is unset (0). Generous enough not to constrain legitimate templates.
const (
	defaultMaxSubjectLength   = 1000
	defaultMaxEmailBodyLength = 50000
	defaultMaxSMSBodyLength   = 4096
)

// SubjectLengthLimit reports the max subject length in characters, applying the default when unset.
func (c NotificationTemplateConfig) SubjectLengthLimit() int {
	return positiveOrDefault(c.MaxSubjectLength, defaultMaxSubjectLength)
}

// EmailBodyLengthLimit reports the max email body length in characters, applying the default when unset.
func (c NotificationTemplateConfig) EmailBodyLengthLimit() int {
	return positiveOrDefault(c.MaxEmailBodyLength, defaultMaxEmailBodyLength)
}

// SMSBodyLengthLimit reports the max SMS body length in characters, applying the default when unset.
func (c NotificationTemplateConfig) SMSBodyLengthLimit() int {
	return positiveOrDefault(c.MaxSMSBodyLength, defaultMaxSMSBodyLength)
}

// Validate checks the notification configuration for correctness.
func (c *NotificationConfig) Validate() error {
	if err := c.OTP.Validate(); err != nil {
		return err
	}
	return c.Template.Validate()
}

// Validate ensures the notification template length limits are not negative. Zero is allowed and means
// "use the default".
func (c *NotificationTemplateConfig) Validate() error {
	if c.MaxSubjectLength < 0 {
		return fmt.Errorf("notification.template.max_subject_length must not be negative (got %d)",
			c.MaxSubjectLength)
	}
	if c.MaxEmailBodyLength < 0 {
		return fmt.Errorf("notification.template.max_email_body_length must not be negative (got %d)",
			c.MaxEmailBodyLength)
	}
	if c.MaxSMSBodyLength < 0 {
		return fmt.Errorf("notification.template.max_sms_body_length must not be negative (got %d)",
			c.MaxSMSBodyLength)
	}
	return nil
}

// OTPConfig holds the OTP generation configuration details.
type OTPConfig struct {
	Length int `yaml:"length"                  json:"length"`
	// UseNumericOnly uses a pointer so an explicit false in deployment.yaml overrides the
	// default.json default of true; a nil pointer means "not set" and keeps the default.
	UseNumericOnly        *bool `yaml:"use_numeric_only"        json:"use_numeric_only"`
	ValidityPeriodSeconds int   `yaml:"validity_period_seconds" json:"validity_period_seconds"`
}

// UsesNumericOnly reports whether OTPs use a numeric-only character set,
// defaulting to false when unset (an explicit default lives in default.json).
func (c OTPConfig) UsesNumericOnly() bool {
	return derefBool(c.UseNumericOnly)
}

// Validate ensures OTP configuration values are within accepted bounds.
func (c *OTPConfig) Validate() error {
	if c.Length < 4 || c.Length > 10 {
		return fmt.Errorf("notification.otp.length must be in [4, 10] (got %d)", c.Length)
	}
	if c.ValidityPeriodSeconds < 30 || c.ValidityPeriodSeconds > 600 {
		return fmt.Errorf("notification.otp.validity_period_seconds must be in [30, 600] (got %d)",
			c.ValidityPeriodSeconds)
	}
	return nil
}

// CryptoConfig holds the cryptographic configuration details.
type CryptoConfig struct {
	Encryption      engineconfig.EncryptionConfig `yaml:"encryption"       json:"encryption"`
	PasswordHashing PasswordHashingConfig         `yaml:"password_hashing" json:"password_hashing"`
	Keys            []engineconfig.KeyConfig      `yaml:"keys"             json:"keys"`
}

// PasswordHashingConfig holds the password hashing configuration details.
type PasswordHashingConfig struct {
	Algorithm string         `yaml:"algorithm" json:"algorithm"`
	Argon2ID  Argon2IDConfig `yaml:"argon2id"  json:"argon2id"`
	PBKDF2    PBKDF2Config   `yaml:"pbkdf2"    json:"pbkdf2"`
	SHA256    SHA256Config   `yaml:"sha256"    json:"sha256"`
}

// Argon2IDConfig holds the Argon2id password hashing configuration details.
type Argon2IDConfig struct {
	Iterations  int `yaml:"iterations"  json:"iterations"`
	Memory      int `yaml:"memory"      json:"memory"`
	Parallelism int `yaml:"parallelism" json:"parallelism"`
	KeySize     int `yaml:"key_size"    json:"key_size"`
	SaltSize    int `yaml:"salt_size"   json:"salt_size"`
}

// PBKDF2Config holds the PBKDF2 password hashing configuration details.
type PBKDF2Config struct {
	Iterations int `yaml:"iterations" json:"iterations"`
	KeySize    int `yaml:"key_size"   json:"key_size"`
	SaltSize   int `yaml:"salt_size"  json:"salt_size"`
}

// SHA256Config holds the SHA256 password hashing configuration details.
type SHA256Config struct {
	SaltSize int `yaml:"salt_size" json:"salt_size"`
}

// UserConfig holds the user management configuration details.
type UserConfig struct {
	IndexedAttributes []string `yaml:"indexed_attributes" json:"indexed_attributes"`
	// Store defines the storage mode for users.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store"              json:"store"`
	// SelfService holds the rules for changes users make to their own accounts.
	SelfService UserSelfServiceConfig `yaml:"self_service" json:"self_service"`
}

// UserSelfServiceConfig holds the rules for changes users make to their own accounts.
type UserSelfServiceConfig struct {
	// MaxAuthenticationAgeSeconds is how long after sign-in a user can make a change that needs a recent sign-in,
	// such as setting a credential they don't hold yet.
	MaxAuthenticationAgeSeconds *int `yaml:"max_authentication_age_seconds" json:"max_authentication_age_seconds"`
}

// MaxAuthenticationAge reports the self-service maximum authentication age in seconds, zero or less for no check.
// Unset, it is 180 (an explicit default lives in default.json).
func (c UserSelfServiceConfig) MaxAuthenticationAge() int {
	return derefInt(c.MaxAuthenticationAgeSeconds, 180)
}

// PasskeyConfig holds the passkey configuration details.
type PasskeyConfig struct {
	AllowedOrigins []string `yaml:"allowed_origins" json:"allowed_origins"`
}

// TOTPConfig holds the authenticator app (TOTP) configuration details.
type TOTPConfig struct {
	// Issuer is the name authenticator apps show for the entry. Empty uses the product name.
	Issuer     string               `yaml:"issuer"     json:"issuer"`
	Enrollment TOTPEnrollmentConfig `yaml:"enrollment" json:"enrollment"`
}

// TOTPEnrollmentConfig holds the limits of a pending authenticator app enrollment.
type TOTPEnrollmentConfig struct {
	// ValidityPeriodSeconds is how long a pending enrollment can be finished.
	ValidityPeriodSeconds int `yaml:"validity_period_seconds" json:"validity_period_seconds"`
	// MaxAttempts is how many wrong codes a pending enrollment accepts before it is discarded.
	MaxAttempts int `yaml:"max_attempts" json:"max_attempts"`
}

// DirectAPIConfig holds the configuration for the Direct API endpoints.
type DirectAPIConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// IsEnabled reports whether the Direct API endpoints are enabled, defaulting to false when unset.
func (c DirectAPIConfig) IsEnabled() bool {
	return derefBool(c.Enabled)
}

// AttestationConfig holds engine-level platform attestation configuration shared across
// applications.
type AttestationConfig struct {
	Apple AppleAttestationConfig `yaml:"apple" json:"apple"`
}

// AppleAttestationConfig holds the engine-level Apple App Attest settings. RootCertificate is the
// PEM-encoded Apple "App Attestation Root CA" certificate used as the trust anchor when verifying
// attestation certificate chains.
type AppleAttestationConfig struct {
	RootCertificate string `yaml:"root_certificate" json:"root_certificate"`
}

// OpenID4VPConfig holds the OpenID4VP verifier engine configuration. Engine
// defaults (client_id_scheme, signing key, base URLs, response advertisement, trust
// anchors) live at the top level; presentation definitions are managed at runtime
// via the management API and stored in configdb, not in static configuration.
type OpenID4VPConfig struct {
	// Store defines the storage mode for presentation definitions.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
	// ClientIDScheme selects how the verifier's client_id is determined.
	// Supported values: "x509_hash" (SHA-256 thumbprint of signing cert leaf),
	// "x509_san_dns" (first DNS SAN of signing cert leaf), "redirect_uri" (response URI).
	ClientIDScheme             string   `yaml:"client_id_scheme" json:"client_id_scheme"`
	SigningKeyID               string   `yaml:"signing_key_id" json:"signing_key_id"`
	ResultRedirectURI          string   `yaml:"result_redirect_uri" json:"result_redirect_uri"`
	RequestAudience            string   `yaml:"request_audience" json:"request_audience"`
	EphemeralKeyID             string   `yaml:"ephemeral_key_id" json:"ephemeral_key_id"`
	ResponseEncValues          []string `yaml:"response_enc_values" json:"response_enc_values"`
	RequestValiditySeconds     int      `yaml:"request_validity_seconds" json:"request_validity_seconds"`
	StateTTLSeconds            int      `yaml:"state_ttl_seconds" json:"state_ttl_seconds"`
	LeewaySeconds              int      `yaml:"leeway_seconds" json:"leeway_seconds"`
	KeyBindingMaxAgeSeconds    int      `yaml:"key_binding_max_age_seconds" json:"key_binding_max_age_seconds"`     //nolint:lll
	ResultTokenValiditySeconds int      `yaml:"result_token_validity_seconds" json:"result_token_validity_seconds"` //nolint:lll
	RegistrationCertFile       string   `yaml:"registration_cert_file" json:"registration_cert_file"`
	// EnforceKeyBinding uses a pointer so an explicit false in deployment.yaml overrides the
	// default.json default of true; a nil pointer means "not set" and keeps the default.
	EnforceKeyBinding *bool `yaml:"enforce_key_binding" json:"enforce_key_binding"`
}

// EnforceKeyBindingEnabled reports whether a Key Binding JWT is required, defaulting to false
// when unset (an explicit default lives in default.json).
func (c OpenID4VPConfig) EnforceKeyBindingEnabled() bool {
	return derefBool(c.EnforceKeyBinding)
}

// OpenID4VCIConfig holds the OpenID4VCI credential issuer engine configuration.
// Engine defaults (issuer identifier, signing key, base URL, authorization
// servers) live here; credential configurations are managed via the management
// API and stored in configdb.
type OpenID4VCIConfig struct {
	CredentialIssuer          string   `yaml:"credential_issuer" json:"credential_issuer"`
	BaseURL                   string   `yaml:"base_url" json:"base_url"`
	SigningKeyID              string   `yaml:"signing_key_id" json:"signing_key_id"`
	AuthorizationServers      []string `yaml:"authorization_servers" json:"authorization_servers"`
	NonceTTLSeconds           int      `yaml:"nonce_ttl_seconds" json:"nonce_ttl_seconds"`
	ProofMaxAgeSeconds        int      `yaml:"proof_max_age_seconds" json:"proof_max_age_seconds"`
	CredentialValiditySeconds int      `yaml:"credential_validity_seconds" json:"credential_validity_seconds"` //nolint:lll
	BatchSize                 int      `yaml:"batch_size" json:"batch_size"`
	EnforceScope              bool     `yaml:"enforce_scope" json:"enforce_scope"`
	// HAIPStrict makes the issuer enforce the OpenID4VC High Assurance Interoperability Profile 1.0 on the
	// wallets it serves: the credential endpoint accepts only DPoP-bound access tokens, and a token from the
	// authorization code flow only when its wallet application authenticates with a wallet attestation,
	// requires pushed authorization requests and gets DPoP-bound tokens. Off by default, so wallets that do
	// not follow the profile keep working; pre-authorized offers stay served, with DPoP-bound tokens.
	HAIPStrict bool `yaml:"haip_strict" json:"haip_strict"`
	// OfferURIScheme is the URI scheme of the credential offer links: "openid-credential-offer" (default) or
	// "haip-vci", the scheme HAIP 1.0 names. A wallet opens the link only if it registered the scheme, and HAIP
	// leaves that to the wallet (MAY), so the default stays the standard one.
	OfferURIScheme string `yaml:"offer_uri_scheme" json:"offer_uri_scheme"`
	// CredentialEncryption sets whether the credential endpoint takes encrypted requests and returns encrypted
	// responses (OpenID4VCI 1.0 sections 8.2 and 10): "disabled" (default), "supported" (a wallet may ask for
	// it) or "required" (a request that is not encrypted, or does not ask for an encrypted response, is
	// refused). The wallet encrypts its request to EncryptionKeyID and asks for the response to be encrypted
	// to its own key. HAIP 1.0 does not require it; some profiles do.
	CredentialEncryption string `yaml:"credential_encryption" json:"credential_encryption"`
	// EncryptionKeyID is the id of the P-256 crypto key wallets encrypt credential requests to, other than the
	// signing key. Required unless CredentialEncryption is disabled.
	EncryptionKeyID string `yaml:"encryption_key_id" json:"encryption_key_id"`
	// PreAuthorizedCode configures the OpenID4VCI Pre-Authorized Code flow.
	PreAuthorizedCode PreAuthorizedCodeConfig `yaml:"pre_authorized_code" json:"pre_authorized_code"`
	// KeyAttestation configures the key attestations wallets attach to their proofs (OpenID4VCI 1.0
	// Appendix D), with which the issuer learns the holder keys sit in certified secure hardware.
	KeyAttestation KeyAttestationConfig `yaml:"key_attestation" json:"key_attestation"`
	// StatusList configures the Token Status Lists (draft-ietf-oauth-status-list) through which the issuer
	// revokes and suspends the credentials it issued.
	StatusList StatusListConfig `yaml:"status_list" json:"status_list"`
	// RegistrationCertificate is the issuer's registration certificate (ETSI TS 119 475, a compact JWS),
	// published in the credential issuer metadata. The VC settings start from it.
	RegistrationCertificate string `yaml:"registration_certificate" json:"registration_certificate"`
	// Store defines the storage mode for credential configurations.
	// One of: "mutable", "declarative", "composite". Empty inherits the global
	// declarative_resources setting.
	Store string `yaml:"store" json:"store"`
}

// StatusListConfig configures the issuer's Token Status Lists. While enabled, every credential valid for
// at least MinValiditySeconds references a random position in a status list the issuer publishes.
type StatusListConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
	// ListSize is the number of positions per list, from 1024 to 16777216. Larger lists hide a credential
	// among more others.
	ListSize int `yaml:"list_size" json:"list_size"`
	// TTLSeconds is how long verifiers may cache a status list token (its ttl claim).
	TTLSeconds int `yaml:"ttl_seconds" json:"ttl_seconds"`
	// MinValiditySeconds exempts credentials valid for less, which expire before revocation matters; the
	// ARF exempts attestations valid for 24 hours or less.
	MinValiditySeconds int `yaml:"min_validity_seconds" json:"min_validity_seconds"`
}

// KeyAttestationConfig configures key attestations. A key attestation is accepted whenever a wallet sends
// one signed by a trusted wallet provider; RequiredFor makes it mandatory.
type KeyAttestationConfig struct {
	// TrustedCertificates are the wallet provider certificates (PEM, or base64 DER) key attestations must
	// chain to. Empty uses oauth.client_assertion.attestation.trusted_certificates.
	TrustedCertificates []string `yaml:"trusted_certificates" json:"trusted_certificates"`
	// RequiredFor lists the credential configuration handles whose issuance requires a key attestation;
	// "*" requires one for every configuration.
	RequiredFor []string `yaml:"required_for" json:"required_for"`
	// KeyStorage, when set, requires the attestation to claim one of these key_storage levels, such as
	// iso_18045_high.
	KeyStorage []string `yaml:"key_storage" json:"key_storage"`
	// UserAuthentication, when set, requires one of these user_authentication levels.
	UserAuthentication []string `yaml:"user_authentication" json:"user_authentication"`
	// MaxAgeSeconds, when set, bounds how old a key attestation may be.
	MaxAgeSeconds int `yaml:"max_age_seconds" json:"max_age_seconds"`
}

// PreAuthorizedCodeConfig configures the OpenID4VCI Pre-Authorized Code flow, where an issuer backend that
// has already identified the holder creates a credential offer the wallet redeems without a login. The flow
// is served while the pre-authorized_code grant type is in the allowed OAuth grant types.
type PreAuthorizedCodeConfig struct {
	// CodeTTLSeconds bounds how long a pre-authorized code can be redeemed.
	CodeTTLSeconds int `yaml:"code_ttl_seconds" json:"code_ttl_seconds"`
	// AnonymousClientID, when set, is the wallet application a token request is attributed to when the
	// wallet presents no client_id, as OpenID4VCI allows for this grant. Empty refuses anonymous requests.
	AnonymousClientID string `yaml:"anonymous_client_id" json:"anonymous_client_id"`
	// TxCodeMaxAttempts is the number of wrong transaction codes that withdraws a pre-authorized code.
	TxCodeMaxAttempts int `yaml:"tx_code_max_attempts" json:"tx_code_max_attempts"`
	// TxCodeRequired gives every offer a transaction code, even when the issuer backend asks for none.
	TxCodeRequired bool `yaml:"tx_code_required" json:"tx_code_required"`
	// TxCodeLength is the length of a transaction code the issuer backend does not size, 4 to 12.
	TxCodeLength int `yaml:"tx_code_length" json:"tx_code_length"`
	// TxCodeDelivery says how the user receives the transaction code.
	TxCodeDelivery TxCodeDeliveryConfig `yaml:"tx_code_delivery" json:"tx_code_delivery"`
}

// TxCodeDeliveryConfig says how the user receives the transaction code of a pre-authorized offer. OpenID4VCI
// 1.0 recommends a channel separate from the offer: the server then sends the code by SMS or email to the
// address in the user's profile and never returns it to the issuer backend.
type TxCodeDeliveryConfig struct {
	// Channel is the default channel: "response" (the code is returned to the issuer backend, which shows or
	// sends it; the default), "sms" or "email". When it is sms or email an offer cannot ask for "response".
	Channel string `yaml:"channel" json:"channel"`
	// SMS configures sending the code by SMS; an offer may ask for SMS when SenderID is set.
	SMS TxCodeChannelConfig `yaml:"sms" json:"sms"`
	// Email configures sending the code by email; an offer may ask for email when SenderID is set.
	Email TxCodeChannelConfig `yaml:"email" json:"email"`
	// RequireVerifiedRecipient sends the code only to a phone number or email address the user verified.
	RequireVerifiedRecipient bool `yaml:"require_verified_recipient" json:"require_verified_recipient"`
}

// TxCodeChannelConfig configures one channel that sends transaction codes.
type TxCodeChannelConfig struct {
	// SenderID is the notification sender: a message sender for SMS, an email sender for email.
	SenderID string `yaml:"sender_id" json:"sender_id"`
	// UserAttribute is the user attribute holding the recipient; mobile_number for SMS, email for email
	// when empty.
	UserAttribute string `yaml:"user_attribute" json:"user_attribute"`
	// TemplateHandle, when set, is the notification template of the message; the server's built-in English
	// text otherwise. The template receives code, expiresInMinutes and credentialIssuer.
	TemplateHandle string `yaml:"template_handle" json:"template_handle"`
}

// AuthnProviderConfig holds the authentication provider configuration details.
type AuthnProviderConfig struct {
	Rest RestConfig `yaml:"rest" json:"rest"`
}

// UserMgtProviderConfig holds the user management provider configuration details.
type UserMgtProviderConfig struct {
	Type string `yaml:"type" json:"type"`
}

// EntityProviderConfig holds the entity provider configuration details.
type EntityProviderConfig struct {
	Type string `yaml:"type" json:"type"`
}

// AgentMgtProviderConfig holds the agent provider configuration details.
type AgentMgtProviderConfig struct {
	Type string `yaml:"type" json:"type"`
}

// IdentityGovernanceProviderConfig holds the identity governance provider configuration details.
type IdentityGovernanceProviderConfig struct {
	Type string `yaml:"type" json:"type"`
}

// RestConfig holds the REST authentication provider configuration details.
type RestConfig struct {
	Enabled bool `yaml:"enabled" json:"enabled"`
	// CredentialTypes lists the credential keys routed to the REST provider.
	CredentialTypes     []string           `yaml:"credential_types" json:"credential_types"`
	BaseURL             string             `yaml:"base_url" json:"base_url"`
	Timeout             int                `yaml:"timeout" json:"timeout"`
	CorrelationIDHeader string             `yaml:"correlation_id_header" json:"correlation_id_header"`
	Security            RestSecurityConfig `yaml:"security" json:"security"`
}

// RestSecurityConfig holds the REST authentication provider security configuration details.
type RestSecurityConfig struct {
	APIKey string `yaml:"api_key" json:"api_key"`
}

// GatewayConfig holds how many gateways this deployment administers.
//
// It is here rather than in the engine's server configuration because only a deployment that
// administers gateways reads it, and the engine serves deployments that administer none.
type GatewayConfig struct {
	// MaxGateways bounds how many gateways a deployment may register.
	//
	// It is a guard against a deployment accumulating gateways it was not configured for, not an
	// invariant. Two registrations arriving at the same moment can each be admitted against the
	// same count on PostgreSQL and leave one more than configured. Nothing is corrupted when that
	// happens: a gateway's name and its address are unique by table constraint, and those are
	// exact. Raise or lower it freely; do not rely on it as a licensing or security boundary.
	//
	// It is a pointer so that an explicit zero is honored. The config merge only takes a
	// user-supplied primitive when it is non-zero, so a plain int could not tell `max_gateways: 0`,
	// meaning administer none, from an omitted field, and the default of one would win either way.
	MaxGateways *int `yaml:"max_gateways" json:"max_gateways"`
	// MaxVersions bounds how many captured configuration versions a deployment keeps. Capturing one
	// beyond it removes the oldest, except a version some gateway holds or could be reverted to.
	MaxVersions *int `yaml:"max_versions" json:"max_versions"`
	// AllowPrivateAddresses lets a gateway be registered at, and reached on, a loopback, link-local
	// or private address. Off, which is the default, a base URL naming one is refused at registration
	// and a hostname that resolves to one is refused when the gateway is called, so an administrator
	// cannot point this plane's calls, which carry the gateway's key, at something inside its own
	// network. Turn it on for a local or single-host setup whose gateways sit on such addresses.
	AllowPrivateAddresses bool `yaml:"allow_private_addresses" json:"allow_private_addresses"`
	// RemovalConfirmationThreshold is how many resources an apply may remove from a gateway before it
	// has to be confirmed; an apply that would remove more is refused unless the request confirms it.
	// A pointer so that an explicit zero, which turns the check off, is told from an omitted field.
	RemovalConfirmationThreshold *int `yaml:"removal_confirmation_threshold" json:"removal_confirmation_threshold"`
	// Store defines the storage mode for gateways.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
	// AutoApply controls whether a write on this control plane automatically captures and applies
	// the resulting configuration to the first gateway of Pipeline, or to the default gateway when no
	// pipeline is configured. The gateway server-config section overrides it at runtime; while that
	// section is unset or cannot be read, this value decides. Off by default: Capture and Apply are
	// otherwise a deliberate, operator-driven action, and a control plane administering several
	// gateways generally wants to keep reviewing and applying a version itself rather than having
	// every write push one out immediately.
	AutoApply *bool `yaml:"auto_apply" json:"auto_apply"`
	// ApplyTimeoutSeconds is how long a request to apply a version to a gateway, or to revert one,
	// may take to answer, in place of the server's write timeout. It covers waiting for an apply
	// already running on that gateway and the gateway's own import.
	ApplyTimeoutSeconds int `yaml:"apply_timeout_seconds" json:"apply_timeout_seconds"`
	// Pipeline lists the registered gateways a version is deployed and promoted through, in that
	// order, each a stage of the pipeline. Empty, the default gateway is the only stage.
	Pipeline []GatewayPipelineStage `yaml:"pipeline" json:"pipeline"`
	// UnusedValueGraceSeconds is how long a variable or secret this plane named for a resource is
	// kept on a gateway after it was last set, even when nothing refers to it: one last set longer ago
	// than this, that nothing refers to, is removed. After each apply, the
	// values past it that no kept version, no kept master and nothing in the configuration as it
	// stands refers to are removed from the gateway's store. A resource that exists protects its
	// values whatever the grace, so the grace only covers a value set for a resource while a sweep
	// runs, before the resource is written. The gateway measures the age on its own clock when it
	// removes a value, so it needs a real age: a number below MinUnusedValueGraceSeconds, such as 0,
	// is raised to it. A negative number turns the removal off. A pointer so that an explicit zero is
	// told from an omitted field.
	UnusedValueGraceSeconds *int `yaml:"unused_value_grace_seconds" json:"unused_value_grace_seconds"`
	// UnusedValueSweepIntervalSeconds is the least time between two removals of unused values from
	// the same gateway by one control plane node. Each removal exports the whole configuration, so
	// applies in quick succession run one and skip the rest until it has passed. The time is kept in
	// the node's memory, so each node keeps its own and a restart starts afresh. Zero sweeps after
	// every apply. A pointer so that
	// an explicit zero is told from an omitted field.
	UnusedValueSweepIntervalSeconds *int `yaml:"unused_value_sweep_interval_seconds" json:"unused_value_sweep_interval_seconds"` //nolint:lll
}

// GatewayPipelineStage is one stage of the deploy pipeline: a registered gateway, named.
type GatewayPipelineStage struct {
	// Gateway is the name the gateway is registered under.
	Gateway string `yaml:"gateway" json:"gateway"`
	// Name is what the stage is called, such as Development. Empty, the gateway's name.
	Name string `yaml:"name" json:"name"`
	// ConsoleURL is where the gateway's own console is reached, to manage its users and
	// sessions. Empty, the console the gateway serves under its base URL.
	ConsoleURL string `yaml:"console_url" json:"console_url"`
}

// ApplyTimeout reports how long an apply or revert request may take to answer; zero leaves the
// server's write timeout in place.
func (c GatewayConfig) ApplyTimeout() time.Duration {
	return secondsWithin(c.ApplyTimeoutSeconds)
}

// secondsWithin is seconds as a duration, or zero when it is not positive or too large for a duration,
// which would otherwise wrap around to an arbitrary value. Zero leaves the server's write timeout in
// place.
func secondsWithin(seconds int) time.Duration {
	if seconds <= 0 || int64(seconds) > int64(math.MaxInt64/time.Second) {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// ImportConfig holds the configuration of the import API.
type ImportConfig struct {
	// TimeoutSeconds is how long an import request may take to answer, in place of the server's
	// write timeout. An import writes every resource it carries, and the import a control plane
	// sends to apply a version carries the whole configuration.
	TimeoutSeconds int `yaml:"timeout_seconds" json:"timeout_seconds"`
}

// Timeout reports how long an import request may take to answer; zero leaves the server's write
// timeout in place.
func (c ImportConfig) Timeout() time.Duration {
	return secondsWithin(c.TimeoutSeconds)
}

// MaxGatewayCount reports how many gateways a deployment may register, defaulting to none when
// unset (an explicit default lives in default.json). An explicit zero is honored and means the
// deployment administers none.
func (c GatewayConfig) MaxGatewayCount() int {
	return derefInt(c.MaxGateways, 0)
}

// RemovalConfirmationLimit reports how many resources an apply may remove without being confirmed,
// zero for no check. Unset, it is five (an explicit default lives in default.json).
func (c GatewayConfig) RemovalConfirmationLimit() int {
	return derefInt(c.RemovalConfirmationThreshold, 5)
}

// defaultUnusedValueGraceSeconds is how long an unused value is kept when nothing configures it:
// one hour.
const defaultUnusedValueGraceSeconds = 60 * 60

// defaultUnusedValueSweepIntervalSeconds is the least time between two sweeps of a gateway's store
// when nothing configures it: five minutes.
const defaultUnusedValueSweepIntervalSeconds = 5 * 60

// MinUnusedValueGraceSeconds is the least grace an unused value is kept for. The gateway removes
// only a value last set longer ago than the grace by its own clock, so one second is enough to keep
// a value set while a sweep runs, but no grace at all would leave nothing to compare.
const MinUnusedValueGraceSeconds = 1

// UnusedValueGrace reports how long a value nothing refers to is kept on a gateway after it was last
// set, and whether such values are removed at all. Unset, it is one hour (an explicit default lives
// in default.json); below MinUnusedValueGraceSeconds it is raised to it; a negative number turns the
// removal off.
func (c GatewayConfig) UnusedValueGrace() (time.Duration, bool) {
	seconds := derefInt(c.UnusedValueGraceSeconds, defaultUnusedValueGraceSeconds)
	if seconds < 0 {
		return 0, false
	}
	seconds = max(seconds, MinUnusedValueGraceSeconds)
	if int64(seconds) > int64(math.MaxInt64/time.Second) {
		return time.Duration(math.MaxInt64), true
	}
	return time.Duration(seconds) * time.Second, true
}

// UnusedValueGraceRaised reports whether the configured grace was below MinUnusedValueGraceSeconds
// without turning the removal off, so UnusedValueGrace raised it.
func (c GatewayConfig) UnusedValueGraceRaised() bool {
	seconds := derefInt(c.UnusedValueGraceSeconds, defaultUnusedValueGraceSeconds)
	return seconds >= 0 && seconds < MinUnusedValueGraceSeconds
}

// UnusedValueSweepInterval reports the least time between two sweeps of the same gateway's store for
// unused values. Unset, it is five minutes (an explicit default lives in default.json); zero or a
// negative number sweeps after every apply.
func (c GatewayConfig) UnusedValueSweepInterval() time.Duration {
	return secondsWithin(derefInt(c.UnusedValueSweepIntervalSeconds, defaultUnusedValueSweepIntervalSeconds))
}

// MaxVersionCount reports how many captured configuration versions a deployment keeps. It is never
// below one, because a capture that kept nothing could not be applied.
func (c GatewayConfig) MaxVersionCount() int {
	return max(derefInt(c.MaxVersions, 1), 1)
}

// IsAutoApplyEnabled reports whether a written resource should be automatically captured and
// applied to the first gateway of the pipeline, defaulting to off when unset.
func (c GatewayConfig) IsAutoApplyEnabled() bool {
	return derefBool(c.AutoApply)
}

// DeclarativeResources holds the configuration details for the declarative resources.
type DeclarativeResources struct {
	Enabled bool `yaml:"enabled" json:"enabled" default:"false"`
}

// OrganizationUnitConfig holds the organization unit service configuration.
type OrganizationUnitConfig struct {
	// Store defines the storage mode for organization units.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// IdentityProviderConfig holds the identity provider service configuration.
type IdentityProviderConfig struct {
	// Store defines the storage mode for identity providers.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`

	// GoogleBaseURL overrides the scheme+host of Google's OAuth/OIDC endpoints (path preserved).
	// Empty (the default) means the real Google endpoints are used. Intended for test
	// environments that redirect the flow to a local mock server; leave empty in production.
	GoogleBaseURL string `yaml:"google_base_url" json:"google_base_url"`

	// GitHubBaseURL overrides the scheme+host of GitHub's OAuth endpoints (path preserved).
	// Empty (the default) means the real GitHub endpoints are used. Intended for test
	// environments that redirect the flow to a local mock server; leave empty in production.
	GitHubBaseURL string `yaml:"github_base_url" json:"github_base_url"`
}

// ApplicationConfig holds the application service configuration.
type ApplicationConfig struct {
	// Store defines the storage mode for applications.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// ServerConfigConfig holds the server configuration store settings.
type ServerConfigConfig struct {
	// Store defines the storage mode for server config sections.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "composite"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// AgentConfig holds the agent service configuration.
type AgentConfig struct {
	// Store defines the storage mode for agents.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// EntityTypeConfig holds the entity type service configuration.
type EntityTypeConfig struct {
	// Store defines the storage mode for entity types.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// GroupConfig holds the group service configuration.
type GroupConfig struct {
	// Store defines the storage mode for groups.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// SCIMConfig holds the SCIM service configuration.
type SCIMConfig struct {
	// CoreUserTypeID designates the ThunderID user type whose schema backs the SCIM
	// core User schema (RFC 7643 §4.1): its attribute characteristics are reflected in
	// /scim/v2/Schemas, and it is the default target for payloads carrying only the core
	// schema URN. If empty, falls back to the sole configured user type when exactly
	// one exists; with zero or 2+ user types, the core schema is unavailable.
	CoreUserTypeID string `yaml:"core_user_type_id" json:"core_user_type_id"`

	// SchemaURNPrefix is the URN prefix of the custom per-user-type SCIM schemas, for example
	// "urn:example:params:scim:schemas:". A trailing colon is added if missing. If empty, the
	// built-in default prefix is used.
	SchemaURNPrefix string `yaml:"urn_prefix" json:"urn_prefix"`
}

// RoleConfig holds the role service configuration.
type RoleConfig struct {
	// Store defines the storage mode for roles.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// AuthorizationDetailTypeConfig holds the authorization details type registry configuration.
type AuthorizationDetailTypeConfig struct {
	// Store defines the storage mode for authorization details types.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// ThemeConfig holds the theme service configuration.
type ThemeConfig struct {
	// Store defines the storage mode for themes.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// LayoutConfig holds the layout service configuration.
type LayoutConfig struct {
	// Store defines the storage mode for layouts.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// OpenID4VCSettingsConfig holds the configuration of the per-project VC settings (openid4vc_settings resources).
type OpenID4VCSettingsConfig struct {
	// Store defines the storage mode for VC settings.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// TranslationConfig holds the translation service configuration.
type TranslationConfig struct {
	// Store defines the storage mode for translations.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// LogConfig holds logging configuration.
type LogConfig struct {
	Level  string          `yaml:"level"  json:"level"`
	Output LogOutputConfig `yaml:"output" json:"output"`
	Access LogAccessConfig `yaml:"access" json:"access"`
}

// AuditConfig holds the audit event settings.
type AuditConfig struct {
	// Enabled writes audit events to stdout. With audit off, events are still validated, then dropped.
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// IsEnabled reports whether audit events are written.
func (c AuditConfig) IsEnabled() bool {
	return derefBool(c.Enabled)
}

// LogAccessConfig holds the access log settings.
type LogAccessConfig struct {
	// ExcludePaths lists extra path prefixes whose requests are served without an access log line.
	// The Gate and Console frontend prefixes are always excluded in addition to these.
	ExcludePaths []string `yaml:"exclude_paths" json:"exclude_paths"`
}

// LogOutputConfig holds the log output destinations.
type LogOutputConfig struct {
	Console LogConsoleConfig `yaml:"console" json:"console"`
	File    LogFileConfig    `yaml:"file"    json:"file"`
}

// LogConsoleConfig holds the console (stdout) output settings.
//
// Toggle and value fields in the log configuration use pointers so that a value
// present in deployment.yaml overrides the default.json default even when it is
// the zero value (for example console output explicitly disabled with `false`).
// A nil pointer means "not set", in which case the merged default is kept.
type LogConsoleConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// BuildOutputOptions resolves the log configuration into the logger's output
// options: it resolves a relative file path under serverHome and applies the
// default rotation values when a trigger is enabled without an explicit value.
// File paths are only resolved when file output is enabled, so a disabled file
// output performs no path work and never requires a writable filesystem.
func (c LogConfig) BuildOutputOptions(serverHome string) log.OutputOptions {
	fileCfg := c.Output.File
	fileEnabled := derefBool(fileCfg.Enabled)

	filePath := ""
	if fileEnabled {
		dir := fileCfg.Path
		if dir == "" {
			dir = "logs"
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(serverHome, dir)
		}
		name := fileCfg.FileName
		if name == "" {
			name = "thunderid.log"
		}
		filePath = filepath.Join(dir, name)
	}

	var maxSizeMB float64
	if derefBool(fileCfg.Rotation.Size.Enabled) {
		maxSizeMB = derefFloat(fileCfg.Rotation.Size.MaxSizeMB, rollingfile.DefaultMaxSizeMB)
		if maxSizeMB <= 0 {
			maxSizeMB = rollingfile.DefaultMaxSizeMB
		}
	}

	intervalDays := 0
	if derefBool(fileCfg.Rotation.Time.Enabled) {
		intervalDays = derefInt(fileCfg.Rotation.Time.IntervalDays, rollingfile.DefaultIntervalDays)
		if intervalDays <= 0 {
			intervalDays = rollingfile.DefaultIntervalDays
		}
	}

	return log.OutputOptions{
		ConsoleEnabled: derefBool(c.Output.Console.Enabled),
		FileEnabled:    fileEnabled,
		Format:         fileCfg.Format,
		File: rollingfile.Config{
			Path:         filePath,
			MaxSizeMB:    maxSizeMB,
			IntervalDays: intervalDays,
			MaxBackups:   derefInt(fileCfg.Rotation.MaxBackups, 0),
			MaxAgeDays:   derefInt(fileCfg.Rotation.MaxAgeDays, 0),
			Compress:     derefBool(fileCfg.Rotation.Compress),
		},
	}
}

// derefBool returns *p when p is non-nil, otherwise false (the disabled default
// for every log toggle; an explicit default lives in default.json).
func derefBool(p *bool) bool {
	return p != nil && *p
}

// derefInt returns *p when p is non-nil, otherwise def.
func derefInt(p *int, def int) int {
	if p != nil {
		return *p
	}
	return def
}

// positiveOrDefault returns v when it is positive, otherwise def.
func positiveOrDefault(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

// derefFloat returns *p when p is non-nil, otherwise def.
func derefFloat(p *float64, def float64) float64 {
	if p != nil {
		return *p
	}
	return def
}

// LogFileConfig holds the file output settings.
type LogFileConfig struct {
	Enabled  *bool             `yaml:"enabled"   json:"enabled"`
	Path     string            `yaml:"path"      json:"path"`
	FileName string            `yaml:"file_name" json:"file_name"`
	Format   string            `yaml:"format"    json:"format"`
	Rotation LogRotationConfig `yaml:"rotation"  json:"rotation"`
}

// LogRotationConfig holds the file rotation and retention settings.
type LogRotationConfig struct {
	Size       LogSizeRotationConfig `yaml:"size"         json:"size"`
	Time       LogTimeRotationConfig `yaml:"time"         json:"time"`
	MaxBackups *int                  `yaml:"max_backups"  json:"max_backups"`
	MaxAgeDays *int                  `yaml:"max_age_days" json:"max_age_days"`
	Compress   *bool                 `yaml:"compress"     json:"compress"`
}

// LogSizeRotationConfig holds the size-based rotation trigger settings.
type LogSizeRotationConfig struct {
	Enabled   *bool    `yaml:"enabled"     json:"enabled"`
	MaxSizeMB *float64 `yaml:"max_size_mb" json:"max_size_mb"`
}

// LogTimeRotationConfig holds the time-based rotation trigger settings.
type LogTimeRotationConfig struct {
	Enabled      *bool `yaml:"enabled"       json:"enabled"`
	IntervalDays *int  `yaml:"interval_days" json:"interval_days"`
}

// OAuthConfig is the yaml/json-loaded OAuth section for the server. It mirrors every field
// of engineconfig.OAuthConfig except the configs which are settable only through thunderidengine.
type OAuthConfig struct {
	RefreshToken             engineconfig.RefreshTokenConfig         `yaml:"refresh_token" json:"refresh_token"`
	AuthorizationCode        engineconfig.AuthorizationCodeConfig    `yaml:"authorization_code" json:"authorization_code"`       //nolint:lll
	AuthorizationRequest     engineconfig.AuthorizationRequestConfig `yaml:"authorization_request" json:"authorization_request"` //nolint:lll
	DCR                      engineconfig.DCRConfig                  `yaml:"dcr" json:"dcr"`
	CIMD                     engineconfig.CIMDConfig                 `yaml:"cimd" json:"cimd"`
	IDJAG                    engineconfig.IDJAGConfig                `yaml:"id_jag" json:"id_jag"`
	PAR                      engineconfig.PARConfig                  `yaml:"par" json:"par"`
	DPoP                     engineconfig.DPoPConfig                 `yaml:"dpop" json:"dpop"`
	AuthClass                engineconfig.AuthClassConfig            `yaml:"auth_class" json:"auth_class"`
	CIBA                     engineconfig.CIBAConfig                 `yaml:"ciba" json:"ciba"`
	DeviceGrant              engineconfig.DeviceGrantConfig          `yaml:"device_grant" json:"device_grant"`
	ClientAssertion          engineconfig.ClientAssertionConfig      `yaml:"client_assertion" json:"client_assertion"`
	Revocation               engineconfig.RevocationConfig           `yaml:"revocation" json:"revocation"`
	AllowWildcardRedirectURI bool                                    `yaml:"allow_wildcard_redirect_uri" json:"allow_wildcard_redirect_uri"`   //nolint:lll
	AllowedGrantTypes        []string                                `yaml:"allowed_grant_types" json:"allowed_grant_types"`                   //nolint:lll
	AllowedResponseTypes     []string                                `yaml:"allowed_response_types" json:"allowed_response_types"`             //nolint:lll
	AllowedAuthMethods       []string                                `yaml:"allowed_auth_methods" json:"allowed_auth_methods"`                 //nolint:lll
	ProtectedResources       []string                                `yaml:"protected_resources" json:"protected_resources"`                   //nolint:lll
	SendServerErrorsToClient *bool                                   `yaml:"send_server_errors_to_client" json:"send_server_errors_to_client"` //nolint:lll
	TokenRevocation          engineconfig.OAuthTokenRevocationConfig `yaml:"token_revocation" json:"token_revocation"`
	Logout                   engineconfig.LogoutConfig               `yaml:"logout" json:"logout"`
	AuthorizationDetails     engineconfig.AuthorizationDetailsConfig `yaml:"authorization_details" json:"authorization_details"` //nolint:lll
}

// ToEngineConfig copies the yaml-loaded fields into an engineconfig.OAuthConfig value.
// The engine-only fields on the output are left zero. Callers that need these fields seed them separately.
func (c OAuthConfig) ToEngineConfig() engineconfig.OAuthConfig {
	return engineconfig.OAuthConfig{
		RefreshToken:             c.RefreshToken,
		AuthorizationCode:        c.AuthorizationCode,
		AuthorizationRequest:     c.AuthorizationRequest,
		DCR:                      c.DCR,
		CIMD:                     c.CIMD,
		IDJAG:                    c.IDJAG,
		PAR:                      c.PAR,
		DPoP:                     c.DPoP,
		AuthClass:                c.AuthClass,
		CIBA:                     c.CIBA,
		DeviceGrant:              c.DeviceGrant,
		ClientAssertion:          c.ClientAssertion,
		Revocation:               c.Revocation,
		AllowWildcardRedirectURI: c.AllowWildcardRedirectURI,
		AllowedGrantTypes:        c.AllowedGrantTypes,
		AllowedResponseTypes:     c.AllowedResponseTypes,
		AllowedAuthMethods:       c.AllowedAuthMethods,
		ProtectedResources:       c.ProtectedResources,
		SendServerErrorsToClient: c.SendServerErrorsToClient,
		TokenRevocation:          c.TokenRevocation,
		Logout:                   c.Logout,
		AuthorizationDetails:     c.AuthorizationDetails,
	}
}

// AuthZENPDPConfig holds server defaults for AuthZEN PDP connections.
type AuthZENPDPConfig struct {
	TimeoutMS  int    `yaml:"timeout_ms" json:"timeout_ms"`
	RetryCount *int   `yaml:"retry_count" json:"retry_count"`
	Store      string `yaml:"store" json:"store"`
}

// Validate checks the default timeout and retry count.
func (c AuthZENPDPConfig) Validate() error {
	if c.TimeoutMS < 0 || (c.RetryCount != nil && *c.RetryCount < 0) {
		return fmt.Errorf("AuthZEN PDP timeout and retry defaults must not be negative")
	}
	return nil
}

// HTTPConnectionConfig holds the configuration of HTTP endpoint connections.
type HTTPConnectionConfig struct {
	// Store defines the storage mode for HTTP connections.
	// Valid values: "mutable", "declarative", "composite" (hybrid mode)
	// If not specified, falls back to global DeclarativeResources.Enabled setting:
	//   - If DeclarativeResources.Enabled = true: behaves as "declarative"
	//   - If DeclarativeResources.Enabled = false: behaves as "mutable"
	Store string `yaml:"store" json:"store"`
}

// Config holds the complete configuration details of the server.
type Config struct {
	Server                     engineconfig.ServerConfig         `yaml:"server"                json:"server"`
	Gateway                    GatewayConfig                     `yaml:"gateway"               json:"gateway"`
	Import                     ImportConfig                      `yaml:"import"                json:"import"`
	AuthZENPDP                 AuthZENPDPConfig                  `yaml:"authzen_pdp"           json:"authzen_pdp"`
	HTTPConnection             HTTPConnectionConfig              `yaml:"http_connection"       json:"http_connection"`
	Log                        LogConfig                         `yaml:"log"                   json:"log"`
	Audit                      AuditConfig                       `yaml:"audit"                 json:"audit"`
	GateClient                 engineconfig.GateClientConfig     `yaml:"gate_client"           json:"gate_client"`
	TLS                        TLSConfig                         `yaml:"tls"                   json:"tls"`
	Database                   DatabaseConfig                    `yaml:"database"              json:"database"`
	Cache                      engineconfig.CacheConfig          `yaml:"cache"                 json:"cache"`
	JWT                        engineconfig.JWTConfig            `yaml:"jwt"                   json:"jwt"`
	OAuth                      OAuthConfig                       `yaml:"oauth"                 json:"oauth"`
	Flow                       engineconfig.FlowConfig           `yaml:"flow"                  json:"flow"`
	Crypto                     CryptoConfig                      `yaml:"crypto"                json:"crypto"`
	User                       UserConfig                        `yaml:"user"                  json:"user"`
	DeclarativeResources       DeclarativeResources              `yaml:"declarative_resources" json:"declarative_resources"` //nolint:lll
	Resource                   engineconfig.ResourceConfig       `yaml:"resource"              json:"resource"`
	AuthorizationDetailType    AuthorizationDetailTypeConfig     `yaml:"authorization_detail_type" json:"authorization_detail_type"` //nolint:lll
	OrganizationUnit           OrganizationUnitConfig            `yaml:"organization_unit"     json:"organization_unit"`
	IdentityProvider           IdentityProviderConfig            `yaml:"identity_provider"     json:"identity_provider"`
	Application                ApplicationConfig                 `yaml:"application"           json:"application"`
	ServerConfig               ServerConfigConfig                `yaml:"server_config" json:"server_config"`
	Agent                      AgentConfig                       `yaml:"agent"                 json:"agent"`
	EntityType                 EntityTypeConfig                  `yaml:"user_type"             json:"user_type"`
	Observability              engineconfig.ObservabilityConfig  `yaml:"observability"         json:"observability"`
	Passkey                    PasskeyConfig                     `yaml:"passkey"               json:"passkey"`
	TOTP                       TOTPConfig                        `yaml:"totp"                  json:"totp"`
	DirectAPI                  DirectAPIConfig                   `yaml:"direct_api"            json:"direct_api"`
	Attestation                AttestationConfig                 `yaml:"attestation"           json:"attestation"`
	OpenID4VP                  OpenID4VPConfig                   `yaml:"openid4vp"             json:"openid4vp"`
	OpenID4VCI                 OpenID4VCIConfig                  `yaml:"openid4vci"            json:"openid4vci"`
	AuthnProvider              AuthnProviderConfig               `yaml:"authn_provider"        json:"authn_provider"`
	UserMgtProvider            UserMgtProviderConfig             `yaml:"user_mgt_provider"     json:"user_mgt_provider"`
	EntityProvider             EntityProviderConfig              `yaml:"entity_provider"       json:"entity_provider"`
	AgentMgtProvider           AgentMgtProviderConfig            `yaml:"agent_mgt_provider"        json:"agent_mgt_provider"` //nolint:lll
	Group                      GroupConfig                       `yaml:"group"                 json:"group"`
	SCIM                       SCIMConfig                        `yaml:"scim"                  json:"scim"`
	Role                       RoleConfig                        `yaml:"role"                  json:"role"`
	Theme                      ThemeConfig                       `yaml:"theme"                 json:"theme"`
	Layout                     LayoutConfig                      `yaml:"layout"                json:"layout"`
	OpenID4VCSettings          OpenID4VCSettingsConfig           `yaml:"openid4vc_settings" json:"openid4vc_settings"`
	Translation                TranslationConfig                 `yaml:"translation"           json:"translation"`
	Notification               NotificationConfig                `yaml:"notification"          json:"notification"`
	AttributeCache             engineconfig.AttributeCacheConfig `yaml:"attribute_cache" json:"attribute_cache"`
	ResourceSharing            ResourceSharingConfig             `yaml:"resource_sharing"      json:"resource_sharing"`
	AccountAccess              AccountAccessConfig               `yaml:"account_access"        json:"account_access"`
	IdentityGovernanceProvider IdentityGovernanceProviderConfig  `yaml:"identity_governance_provider" json:"identity_governance_provider"` //nolint:lll
	Session                    SessionConfig                     `yaml:"session"               json:"session"`
	Project                    ProjectConfig                     `yaml:"project"               json:"project"`
}

// ProjectConfig holds how the deployment uses projects. It is set when the deployment is set up and is not
// meant to change after resources exist.
type ProjectConfig struct {
	// Required makes every project manage every resource type, and refuses to create a resource of a
	// project-scoped type, such as an application or a flow, outside a project. Left false, resources live
	// at the organization level and each project manages only the types it chooses.
	Required bool `yaml:"required" json:"required"`
}

// SessionConfig holds the SSO session limits the operator sets. The session timeouts themselves are in
// the session server-config section.
type SessionConfig struct {
	// ActivityRefreshIntervalSeconds is the shortest time between two writes of a session's activity. An
	// idle timeout must be longer.
	ActivityRefreshIntervalSeconds int64 `yaml:"activity_refresh_interval_seconds" json:"activity_refresh_interval_seconds"` //nolint:lll
	// MaxIdleTimeoutSeconds is the longest idle timeout the session section may set.
	MaxIdleTimeoutSeconds int64 `yaml:"max_idle_timeout_seconds" json:"max_idle_timeout_seconds"`
	// MaxAbsoluteTimeoutSeconds is the longest absolute timeout the session section may set.
	MaxAbsoluteTimeoutSeconds int64 `yaml:"max_absolute_timeout_seconds" json:"max_absolute_timeout_seconds"`
	// Tracking controls whether a login through a flow without a Session node records a session.
	Tracking SessionTrackingConfig `yaml:"tracking" json:"tracking"`
}

// SessionTrackingConfig controls whether a login through a flow without a Session node records a session.
type SessionTrackingConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// IsEnabled reports whether direct sessions are recorded, defaulting to false when unset.
func (c SessionTrackingConfig) IsEnabled() bool {
	return derefBool(c.Enabled)
}

// ResourceSharingConfig configures how resources may be shared across organization units.
type ResourceSharingConfig struct {
	AllowChildOUCrossTreeSharing bool `yaml:"allow_child_ou_cross_tree_sharing" json:"allow_child_ou_cross_tree_sharing"` //nolint:lll
}

// AccountAccessConfig holds the default automatic-lockout policy, keyed by entity category. It is the
// base of the accountAccess server-config section. An absent category block means disabled.
type AccountAccessConfig struct {
	User  CategoryAccessConfig `yaml:"user"  json:"user"`
	Agent CategoryAccessConfig `yaml:"agent" json:"agent"`
}

// CategoryAccessConfig is the lockout policy for one entity category.
type CategoryAccessConfig struct {
	// LockGranularity is "authentication_method" (the default) or "account".
	LockGranularity string `yaml:"lock_granularity" json:"lock_granularity"`
	// RecordLastLogin turns on the lastLoginAt write when access is granted. Unset resolves to false.
	RecordLastLogin *bool `yaml:"record_last_login" json:"record_last_login"`
	// LastLoginResolutionSeconds skips the write when the stored value is newer than this. 0 writes
	// every time; unset is an hour.
	LastLoginResolutionSeconds *int `yaml:"last_login_resolution_seconds" json:"last_login_resolution_seconds"`
	// Default is the policy for every authentication method in this category.
	Default LockPolicyConfig `yaml:"default" json:"default"`
	// Notifications configures the notices sent to the account holder.
	Notifications AccessNotificationsConfig `yaml:"notifications" json:"notifications"`
}

// AccessNotificationsConfig is the notices one category sends, keyed by event.
type AccessNotificationsConfig struct {
	OnLock LockNotificationConfig `yaml:"on_lock" json:"on_lock"`
}

// LockNotificationConfig is what is sent when an automatic lock forms, keyed by channel.
type LockNotificationConfig struct {
	Email LockEmailConfig `yaml:"email" json:"email"`
}

// LockEmailConfig holds the lock email settings.
type LockEmailConfig struct {
	Enabled *bool `yaml:"enabled" json:"enabled"`
}

// LockPolicyConfig is a category's lockout policy, applied to every authentication method. Fields
// are pointers or slices so unset is distinguishable from zero.
type LockPolicyConfig struct {
	Enabled                *bool `yaml:"enabled" json:"enabled"`
	Threshold              *int  `yaml:"threshold" json:"threshold"`
	FailureWindowSeconds   *int  `yaml:"failure_window_seconds" json:"failure_window_seconds"`
	LockDurationsSeconds   []int `yaml:"lock_durations_seconds" json:"lock_durations_seconds"`
	LockDecaySeconds       *int  `yaml:"lock_decay_seconds" json:"lock_decay_seconds"`
	MaxConsecutiveFailures *int  `yaml:"max_consecutive_failures" json:"max_consecutive_failures"`
}

// LoadConfig loads the configurations from the specified YAML file and applies defaults.
func LoadConfig(configPath string, defaultPath string, serverHome string) (*Config, error) {
	var cfg Config

	// Load default configuration if provided
	if defaultPath != "" {
		defaultCfg, err := loadDefaultConfig(defaultPath, serverHome)
		if err != nil {
			return nil, err
		}
		cfg = *defaultCfg
	}

	// Load user configuration
	var userCfg Config
	userCfg, err := loadUserConfig(configPath, serverHome)
	if err != nil {
		return nil, err
	}

	// Merge user configuration with defaults
	mergeConfigs(&cfg, &userCfg)
	cfg.Server.EnableOUQualifiedEndpoints = true

	// Default gate_client to the server's own URL when not explicitly configured, so the gate only
	// needs configuring when it is hosted separately from the server.
	if cfg.GateClient.Hostname == "" || cfg.GateClient.Port == 0 || cfg.GateClient.Scheme == "" {
		serverURL, err := url.Parse(engineconfig.GetServerURL(&cfg.Server))
		if err != nil {
			return nil, fmt.Errorf("failed to parse server URL for gate_client derivation: %w", err)
		}
		if cfg.GateClient.Scheme == "" {
			cfg.GateClient.Scheme = serverURL.Scheme
		}
		if cfg.GateClient.Hostname == "" {
			cfg.GateClient.Hostname = serverURL.Hostname()
		}
		if cfg.GateClient.Port == 0 {
			if portStr := serverURL.Port(); portStr != "" {
				if port, perr := strconv.Atoi(portStr); perr == nil {
					cfg.GateClient.Port = port
				}
			} else if serverURL.Scheme == "http" {
				cfg.GateClient.Port = 80
			} else {
				cfg.GateClient.Port = 443
			}
		}
	}

	// The resolved gate client host must be reachable by a browser. A bind-all address
	// (0.0.0.0 or ::) produces broken login/error redirects. This happens when server.hostname
	// is a bind address and neither server.public_url nor gate_client.hostname is configured,
	// so fail fast with actionable guidance.
	if isBindAllHost(cfg.GateClient.Hostname) {
		return nil, fmt.Errorf("gate client hostname resolved to an unreachable bind-all address %q; "+
			"set server.public_url (or gate_client.hostname) to a browser-reachable host",
			cfg.GateClient.Hostname)
	}

	// Derive login_path and error_path from path if not explicitly set
	if cfg.GateClient.Path != "" {
		if cfg.GateClient.LoginPath == "" {
			cfg.GateClient.LoginPath = urlpath.Join(cfg.GateClient.Path, "signin")
		}
		if cfg.GateClient.SignOutPath == "" {
			cfg.GateClient.SignOutPath = urlpath.Join(cfg.GateClient.Path, "signout")
		}
		if cfg.GateClient.ErrorPath == "" {
			cfg.GateClient.ErrorPath = urlpath.Join(cfg.GateClient.Path, "error")
		}
		if cfg.GateClient.CallbackPath == "" {
			cfg.GateClient.CallbackPath = urlpath.Join(cfg.GateClient.Path, "callback")
		}
	}

	// Derive JWT issuer from server config if not set
	if cfg.JWT.Issuer == "" {
		cfg.JWT.Issuer = engineconfig.GetServerURL(&cfg.Server)
	}

	if err := cfg.Server.Validate(); err != nil {
		return nil, err
	}

	// Validate ACR-AMR mapping.
	if err := cfg.OAuth.AuthClass.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.OAuth.DPoP.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.OAuth.ClientAssertion.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.OAuth.Logout.Backchannel.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.OAuth.AuthorizationDetails.Validate(); err != nil {
		return nil, err
	}
	if err := engineconfig.ValidateProtectedResources(cfg.OAuth.ProtectedResources); err != nil {
		return nil, err
	}
	if err := cfg.Notification.Validate(); err != nil {
		return nil, err
	}
	if err := cfg.AuthZENPDP.Validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// loadDefaultConfig loads the default configuration from a JSON file.
func loadDefaultConfig(path string, serverHome string) (*Config, error) {
	var cfg Config
	configPath := filepath.Clean(path)
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, err
	}
	data, err = utils.SubstituteFilePaths(data, serverHome)
	if err != nil {
		return nil, err
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// loadUserConfig loads and parses the user-provided configuration file with environment and path substitution.
func loadUserConfig(path string, serverHome string) (Config, error) {
	var cfg Config
	configPath := filepath.Clean(path)
	data, err := os.ReadFile(configPath)
	if err != nil {
		return Config{}, err
	}
	data, err = utils.SubstituteEnvironmentVariables(data)
	if err != nil {
		return Config{}, err
	}
	data, err = utils.SubstituteFilePaths(data, serverHome)
	if err != nil {
		return Config{}, err
	}

	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// GetServerURL constructs the server URL from the server configuration.
func GetServerURL(server *engineconfig.ServerConfig) string {
	return engineconfig.GetServerURL(server)
}

// mergeConfigs merges user configuration into the base configuration.
// Non-zero values from userCfg will override corresponding values in baseCfg.
func mergeConfigs(baseCfg, userCfg *Config) {
	mergeStructs(reflect.ValueOf(baseCfg).Elem(), reflect.ValueOf(userCfg).Elem())
}

// mergeStructs recursively merges struct fields.
func mergeStructs(base, user reflect.Value) {
	if !base.IsValid() || !user.IsValid() {
		return
	}

	switch base.Kind() {
	case reflect.Struct:
		for i := 0; i < base.NumField(); i++ {
			baseField := base.Field(i)
			userField := user.Field(i)
			if baseField.CanSet() && userField.IsValid() {
				// For structs, we need to recursively merge even if the user struct is zero value
				// to ensure defaults are preserved
				if baseField.Kind() == reflect.Struct && userField.Kind() == reflect.Struct {
					mergeStructs(baseField, userField)
				} else {
					// For non-struct fields, only override if user value is non-zero
					if !isZeroValue(userField) {
						baseField.Set(userField)
					}
				}
			}
		}
	case reflect.Slice:
		// For slices, if user has values, use them. Otherwise keep base values
		if user.Len() > 0 {
			base.Set(user)
		}
	case reflect.Map:
		// For maps, merge key-value pairs
		if !user.IsNil() && user.Len() > 0 {
			if base.IsNil() {
				base.Set(reflect.MakeMap(base.Type()))
			}
			for _, key := range user.MapKeys() {
				base.SetMapIndex(key, user.MapIndex(key))
			}
		}
	default:
		// For primitive types, use user value if it's not zero value
		if !isZeroValue(user) {
			base.Set(user)
		}
	}
}

// isBindAllHost reports whether host is an unspecified/bind-all IP address (0.0.0.0 or ::).
// Such an address is valid to bind a listener to but can never be reached by a browser, so it
// is invalid as a redirect target. Empty hosts and hostnames such as "localhost" are not
// treated as bind-all.
func isBindAllHost(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsUnspecified()
}

// isZeroValue checks if a reflect.Value represents the zero value for its type.
func isZeroValue(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}

	switch v.Kind() {
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	case reflect.String:
		return v.String() == ""
	case reflect.Slice, reflect.Map, reflect.Chan:
		return v.IsNil() || v.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	default:
		return false
	}
}
