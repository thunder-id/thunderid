// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"github.com/thunder-id/thunderid/internal/connection/authzenpdp"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// connectionExportModel is the unified declarative/export representation of a connection,
// matching the /connections API's typed, vendor-scoped shape (as opposed to the legacy
// identity-provider/notification-sender properties-bag format). Only the fields relevant to
// a given vendor (selected by Type) are populated; the rest are omitted from the rendered
// YAML via `omitempty`. Every field carries both a `yaml` tag (required for declarative
// load/export — the parameterizer and yaml.v3 both skip fields without one) and a `json` tag
// (used by the runtime import parser, which decodes the same shape from a yaml.Node).
type connectionExportModel struct {
	ID          string `yaml:"id"                    json:"id"`
	Type        string `yaml:"type"                  json:"type"`
	Name        string `yaml:"name"                  json:"name"`
	Description string `yaml:"description,omitempty" json:"description,omitempty"`

	// OUID is the organization unit the connection belongs to. A document may name it by OUHandle instead, which is
	// resolved to its id; when both are given the id wins. One of them is required.
	OUID     string `yaml:"ouId,omitempty"     json:"ouId,omitempty"`
	OUHandle string `yaml:"ouHandle,omitempty" json:"ouHandle,omitempty"`

	// IdP-backed vendor fields (google, github, oidc, oauth).
	ClientID              string   `yaml:"clientId,omitempty"              json:"clientId,omitempty"`
	ClientSecret          string   `yaml:"clientSecret,omitempty"          json:"clientSecret,omitempty"`
	RedirectURI           string   `yaml:"redirectUri,omitempty"           json:"redirectUri,omitempty"`
	Scopes                []string `yaml:"scopes,omitempty"                json:"scopes,omitempty"`
	Prompt                string   `yaml:"prompt,omitempty"                json:"prompt,omitempty"`
	AuthorizationEndpoint string   `yaml:"authorizationEndpoint,omitempty" json:"authorizationEndpoint,omitempty"`
	TokenEndpoint         string   `yaml:"tokenEndpoint,omitempty"         json:"tokenEndpoint,omitempty"`
	UserInfoEndpoint      string   `yaml:"userInfoEndpoint,omitempty"      json:"userInfoEndpoint,omitempty"`
	JwksEndpoint          string   `yaml:"jwksEndpoint,omitempty"          json:"jwksEndpoint,omitempty"`
	Issuer                string   `yaml:"issuer,omitempty"                json:"issuer,omitempty"`
	TokenExchangeEnabled  *bool    `yaml:"tokenExchangeEnabled,omitempty"  json:"tokenExchangeEnabled,omitempty"`
	TrustedTokenAudience  string   `yaml:"trustedTokenAudience,omitempty"  json:"trustedTokenAudience,omitempty"`
	IDJagEnabled          *bool    `yaml:"idJagEnabled,omitempty"          json:"idJagEnabled,omitempty"`

	// Credential issuer vendor fields (vc-issuer). The trusted certificates carry their PEM so an
	// import recreates them.
	CredentialIssuer string `yaml:"credentialIssuer,omitempty" json:"credentialIssuer,omitempty"`
	//nolint:lll
	TrustedCertificates []idp.TrustedCertificate `yaml:"trustedCertificates,omitempty" json:"trustedCertificates,omitempty"`
	SubjectClaim        string                   `yaml:"subjectClaim,omitempty"        json:"subjectClaim,omitempty"`

	//nolint:lll
	AttributeConfiguration *providers.AttributeConfiguration `yaml:"attributeConfiguration,omitempty" json:"attributeConfiguration,omitempty"`

	// AuthZEN PDP connection fields. The timeout is shared with HTTP endpoint connections.
	AuthZENPDPEndpoint      string `yaml:"endpoint,omitempty"                 json:"endpoint,omitempty"`
	AuthZENPDPBatchEndpoint string `yaml:"batchEndpoint,omitempty"            json:"batchEndpoint,omitempty"`
	TimeoutMS               int    `yaml:"timeoutMs,omitempty"                json:"timeoutMs,omitempty"`
	AuthZENPDPRetryCount    *int   `yaml:"retryCount,omitempty"               json:"retryCount,omitempty"`
	//nolint:lll
	SubjectAttributeMappings []authzenpdp.SubjectAttributeMapping `yaml:"subjectAttributeMappings,omitempty" json:"subjectAttributeMappings,omitempty"`

	// SMS-backed vendor fields (twilio, vonage, sms-gateway).
	AccountSID  string `yaml:"accountSid,omitempty"  json:"accountSid,omitempty"`
	AuthToken   string `yaml:"authToken,omitempty"   json:"authToken,omitempty"`
	APIKey      string `yaml:"apiKey,omitempty"      json:"apiKey,omitempty"`
	APISecret   string `yaml:"apiSecret,omitempty"   json:"apiSecret,omitempty"`
	SenderID    string `yaml:"senderId,omitempty"    json:"senderId,omitempty"`
	URL         string `yaml:"url,omitempty"         json:"url,omitempty"`
	HTTPMethod  string `yaml:"httpMethod,omitempty"  json:"httpMethod,omitempty"`
	HTTPHeaders string `yaml:"httpHeaders,omitempty" json:"httpHeaders,omitempty"`
	ContentType string `yaml:"contentType,omitempty" json:"contentType,omitempty"`

	// Email-backed vendor fields (smtp).
	Host        string `yaml:"host,omitempty"        json:"host,omitempty"`
	Port        int    `yaml:"port,omitempty"        json:"port,omitempty"`
	FromAddress string `yaml:"fromAddress,omitempty" json:"fromAddress,omitempty"`
	FromName    string `yaml:"fromName,omitempty"    json:"fromName,omitempty"`
	TLS         string `yaml:"tls,omitempty"         json:"tls,omitempty"`

	// HTTP endpoint connection fields. The URL, timeout and authentication are the shared fields
	// of those names.
	Headers []httpconnection.Header `yaml:"headers,omitempty" json:"headers,omitempty"`

	// Identity Provider (Custom) connection fields. The URL, timeout and authentication are the shared fields of
	// those names.
	InitiateURL string `yaml:"initiateUrl,omitempty" json:"initiateUrl,omitempty"`

	// Outbound authentication, shared by every vendor that dials out with credentials.
	Authentication *outboundauth.Authentication `yaml:"authentication,omitempty" json:"authentication,omitempty"`

	// SharingPolicies are the organization units the connection is shared with. They are read by the sharing
	// framework and the importer, not by the service of the connection's kind.
	SharingPolicies []sharing.PolicyRequest `yaml:"sharingPolicies,omitempty" json:"sharingPolicies,omitempty"`
}
