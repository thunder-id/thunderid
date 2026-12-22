// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package testutils

import (
	"encoding/json"
	"time"
)

// UserType represents a user type definition.
type UserType struct {
	ID                    string                    `json:"id,omitempty"`
	Handle                string                    `json:"handle"`
	DisplayName           string                    `json:"displayName"`
	OUID                  string                    `json:"ouId"`
	AllowSelfRegistration bool                      `json:"allowSelfRegistration,omitempty"`
	SystemAttributes      *UserTypeSystemAttributes `json:"systemAttributes,omitempty"`
	Schema                map[string]interface{}    `json:"schema"`
}

// UserTypeSystemAttributes carries the system-level settings of a user type, such as the
// attribute used to render a human-readable display name.
type UserTypeSystemAttributes struct {
	Display      string `json:"display,omitempty"`
	PrimaryEmail string `json:"primaryEmail,omitempty"`
}

// User represents a user in the system
type User struct {
	ID          string          `json:"id"`
	OUID        string          `json:"ouId"`
	OUHandle    string          `json:"ouHandle,omitempty"`
	Type        string          `json:"type"`
	Display     string          `json:"display,omitempty"`
	Attributes  json.RawMessage `json:"attributes"`
	IsOwnedByOU *bool           `json:"isOwnedByOU,omitempty"`
	ProjectID   string          `json:"projectId,omitempty"`
}

// VerifiedAttribute is one entry of a user response's verifiedAttributes.
type VerifiedAttribute struct {
	VerifiedAt string `json:"verifiedAt"`
}

// Application represents an application in the system
type Application struct {
	ID                        string                   `json:"id,omitempty"`
	OUID                      string                   `json:"ouId,omitempty"`
	ProjectID                 string                   `json:"projectId,omitempty"`
	Name                      string                   `json:"name"`
	Description               string                   `json:"description"`
	Type                      string                   `json:"type,omitempty"`
	IsRegistrationFlowEnabled bool                     `json:"isRegistrationFlowEnabled"`
	IsRecoveryFlowEnabled     bool                     `json:"isRecoveryFlowEnabled,omitempty"`
	AuthFlowID                string                   `json:"authFlowId,omitempty"`
	DeviceGrantFlowID         string                   `json:"deviceGrantFlowId,omitempty"`
	CIBAFlowID                string                   `json:"cibaFlowId,omitempty"`
	RegistrationFlowID        string                   `json:"registrationFlowId,omitempty"`
	RecoveryFlowID            string                   `json:"recoveryFlowId,omitempty"`
	SignOutFlowID             string                   `json:"signOutFlowId,omitempty"`
	ClientID                  string                   `json:"clientId,omitempty"`
	ClientSecret              string                   `json:"clientSecret,omitempty"`
	RedirectURIs              []string                 `json:"redirectUris,omitempty"`
	AllowedUserTypes          []string                 `json:"allowedUserTypes,omitempty"`
	AllowedAgentTypes         []string                 `json:"allowedAgentTypes,omitempty"`
	SubjectAttribute          map[string]string        `json:"subjectAttribute,omitempty"`
	Certificate               map[string]interface{}   `json:"certificate,omitempty"`
	PasskeyAllowedOrigins     []string                 `json:"passkeyAllowedOrigins,omitempty"`
	InboundAuthConfig         []map[string]interface{} `json:"inboundAuthConfig,omitempty"`
	AssertionConfig           map[string]interface{}   `json:"assertion,omitempty"`
	// LoginConsent is the login consent configuration (e.g. validityPeriod in seconds).
	LoginConsent map[string]interface{} `json:"loginConsent,omitempty"`
	// Attestation is the client-level platform attestation config, set at the top level of the
	// application independent of any OAuth profile.
	Attestation map[string]interface{} `json:"attestation,omitempty"`
	// Embedded creates a native app with no inbound OAuth profile — the canonical flow-native app
	// that authenticates flow initiation with a Flow Secret. When set, no default OAuth config is
	// synthesized.
	Embedded bool `json:"-"`
}

// OrganizationUnit represents an organization unit in the system
type OrganizationUnit struct {
	ID              string  `json:"id,omitempty"`
	Handle          string  `json:"handle"`
	Name            string  `json:"name"`
	Description     string  `json:"description,omitempty"`
	Parent          *string `json:"parent,omitempty"`
	ProjectID       string  `json:"projectId,omitempty"`
	LogoURL         string  `json:"logoUrl,omitempty"`
	TosURI          string  `json:"tosUri,omitempty"`
	PolicyURI       string  `json:"policyUri,omitempty"`
	CookiePolicyURI string  `json:"cookiePolicyUri,omitempty"`
}

// IDPProperty represents a property of an identity provider
type IDPProperty struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	IsSecret bool   `json:"isSecret"`
}

// AttributeMapping maps a single external IDP claim to a local user attribute. The external name may
// be a dot-notation path into a nested claim.
type AttributeMapping struct {
	ExternalAttribute string `json:"externalAttribute"`
	LocalAttribute    string `json:"localAttribute"`
}

// UserTypeAttributeMapping holds the external-to-local mappings for one local user type.
type UserTypeAttributeMapping struct {
	UserType   string             `json:"userType,omitempty"`
	Attributes []AttributeMapping `json:"attributes,omitempty"`
}

// UserTypeResolution selects the local user type for an incoming identity. Default applies when
// claim-driven resolution is absent or does not match.
type UserTypeResolution struct {
	Default           string            `json:"default,omitempty"`
	ExternalAttribute string            `json:"externalAttribute,omitempty"`
	ValueMapping      map[string]string `json:"valueMapping,omitempty"`
}

// AccountLinking lists the external claims used to resolve a local user when the subject does not.
type AccountLinking struct {
	Attributes []string `json:"attributes,omitempty"`
}

// AuthorizationTarget names one local role, group, or permission an AuthorizationRuleMapping value
// resolves to. Role and group targets carry ID; a permission target carries ResourceServerID and
// Permission instead, since a permission is only meaningful on a resource server.
type AuthorizationTarget struct {
	Type             string `json:"type"`
	ID               string `json:"id,omitempty"`
	ResourceServerID string `json:"resourceServerId,omitempty"`
	Permission       string `json:"permission,omitempty"`
}

// AuthorizationRule matches a claim token against Value using Operator, interpreted per the owning
// mapping's ValueType, and grants Targets when it matches. Mirrors providers.AuthorizationRule.
type AuthorizationRule struct {
	Operator string                `json:"operator"`
	Value    string                `json:"value"`
	Targets  []AuthorizationTarget `json:"targets"`
}

// AuthorizationRuleMapping maps values of one external claim to local authorization targets. Delimiter
// splits a string claim into candidate tokens; a list-valued claim is split into tokens regardless of
// Delimiter. ValueType governs how a token and a rule's Value are parsed for comparison; it defaults
// to "string" server-side when omitted.
type AuthorizationRuleMapping struct {
	Claim     string              `json:"claim"`
	ValueType string              `json:"valueType,omitempty"`
	Delimiter string              `json:"delimiter,omitempty"`
	Values    []AuthorizationRule `json:"values"`
}

// AuthorizationDirectMapping feeds every value of one external claim directly onto local roles,
// groups, or permissions of TargetType, using each value as the name (or permission string) to look
// up, rather than an explicit per-value rule table. Mirrors providers.AuthorizationDirectMapping.
type AuthorizationDirectMapping struct {
	Claim            string `json:"claim"`
	Delimiter        string `json:"delimiter,omitempty"`
	TargetType       string `json:"targetType"`
	ResourceServerID string `json:"resourceServerId,omitempty"`
}

// Authorization target type constants, mirroring providers.AuthorizationTargetType.
const (
	AuthorizationTargetRole       = "role"
	AuthorizationTargetGroup      = "group"
	AuthorizationTargetPermission = "permission"
)

// Authorization operator constants, mirroring providers.AuthorizationOperator.
const (
	AuthorizationOperatorEquals             = "equals"
	AuthorizationOperatorNotEquals          = "not_equals"
	AuthorizationOperatorGreaterThan        = "greater_than"
	AuthorizationOperatorLessThan           = "less_than"
	AuthorizationOperatorGreaterThanOrEqual = "greater_than_or_equal"
	AuthorizationOperatorLessThanOrEqual    = "less_than_or_equal"
	AuthorizationOperatorIncludes           = "includes"
	AuthorizationOperatorNotIncludes        = "not_includes"
)

// Authorization value type constants, mirroring providers.AuthorizationValueType.
const (
	AuthorizationValueTypeString  = "string"
	AuthorizationValueTypeNumber  = "number"
	AuthorizationValueTypeBoolean = "boolean"
	AuthorizationValueTypeArray   = "array"
)

// AuthorizationMapping holds a connection's authorization mapping configuration: explicit
// value-to-target rules, direct name-based lookups, or both together, in which case their resolved
// targets union. Mirrors providers.AuthorizationMapping.
type AuthorizationMapping struct {
	Rules  []AuthorizationRuleMapping   `json:"rules,omitempty"`
	Direct []AuthorizationDirectMapping `json:"direct,omitempty"`
}

// AttributeConfiguration is the connection's user-type resolution, per-user-type attribute mappings,
// account-linking configuration, and authorization mapping. Mirrors the /connections wire format;
// pointers so a nil section stays distinguishable from an empty one.
type AttributeConfiguration struct {
	UserTypeResolution        *UserTypeResolution        `json:"userTypeResolution,omitempty"`
	UserTypeAttributeMappings []UserTypeAttributeMapping `json:"userTypeAttributeMappings,omitempty"`
	AccountLinking            *AccountLinking            `json:"accountLinking,omitempty"`
	AuthorizationMapping      *AuthorizationMapping      `json:"authorizationMapping,omitempty"`
	Sync                      *SyncConfiguration         `json:"sync,omitempty"`
	UserID                    *UserIDMapping             `json:"userId,omitempty"`
}

// UserIDMapping names the external attribute a user created by a sign-in gets their ID from.
type UserIDMapping struct {
	ExternalAttribute string `json:"externalAttribute"`
	Prefix            string `json:"prefix,omitempty"`
}

// SyncConfiguration holds a connection's attribute and groups and roles sync modes.
type SyncConfiguration struct {
	Attributes     string `json:"attributes,omitempty"`
	GroupsAndRoles string `json:"groupsAndRoles,omitempty"`
}

// IDP represents an identity provider in the system
type IDP struct {
	ID                     string                  `json:"id,omitempty"`
	Name                   string                  `json:"name"`
	Description            string                  `json:"description"`
	Type                   string                  `json:"type"`
	OUID                   string                  `json:"ouId,omitempty"`
	Properties             []IDPProperty           `json:"properties"`
	AttributeConfiguration *AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

// Link represents a pagination link.
type Link struct {
	Href string `json:"href"`
	Rel  string `json:"rel"`
}

// UserListResponse represents the paginated response for user listing
type UserListResponse struct {
	TotalResults int    `json:"totalResults"`
	StartIndex   int    `json:"startIndex"`
	Count        int    `json:"count"`
	Users        []User `json:"users"`
	Links        []Link `json:"links"`
}

type I18nMessage struct {
	Key          string `json:"key,omitempty"`
	DefaultValue string `json:"defaultValue,omitempty"`
}

func (m *I18nMessage) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		m.DefaultValue = s
		return nil
	}
	type alias I18nMessage
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*m = I18nMessage(a)
	return nil
}

// ErrorResponse represents an error response from the API
type ErrorResponse struct {
	Code        string      `json:"code"`
	Message     I18nMessage `json:"message"`
	Description I18nMessage `json:"description"`
}

// FlowExecutionError represents a structured error returned by flow execution.
type FlowExecutionError struct {
	Code        string      `json:"code,omitempty"`
	Message     I18nMessage `json:"message,omitempty"`
	Description I18nMessage `json:"description,omitempty"`
}

// AuthenticationResponse represents the response from an authentication request
type AuthenticationResponse struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	OUID      string `json:"ouId"`
	Assertion string `json:"assertion,omitempty"`
}

// GroupMember represents a member of a group
type GroupMember struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Display string `json:"display,omitempty"`
}

// Group represents a group in the system
type Group struct {
	ID          string   `json:"id,omitempty"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	OUID        string   `json:"ouId,omitempty"`
	Members     []Member `json:"members,omitempty"`
}

// Member represents a member of a group (either user or another group).
type Member struct {
	Id   string `json:"id"`
	Type string `json:"type"` // "user" or "group"
}

// Assignment represents a role assignment
type Assignment struct {
	ID      string `json:"id"`
	Type    string `json:"type"` // "user" or "group"
	Display string `json:"display,omitempty"`
}

// Role represents a role in the system
type Role struct {
	ID          string                `json:"id,omitempty"`
	Name        string                `json:"name"`
	Description string                `json:"description,omitempty"`
	OUID        string                `json:"ouId"`
	Permissions []ResourcePermissions `json:"permissions,omitempty"`
	Assignments []Assignment          `json:"assignments,omitempty"`
}

// TokenResponse represents the response from token exchange
type TokenResponse struct {
	AccessToken  string    `json:"access_token"`
	TokenType    string    `json:"token_type"`
	ExpiresIn    float64   `json:"expires_in"`
	Scope        string    `json:"scope,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	IDToken      string    `json:"id_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"` // Absolute expiry time
	// DeviceSecret is the signed token carrying the code's SSO sessions, returned for the device_sso scope.
	DeviceSecret string `json:"device_secret,omitempty"`
}

// TokenHTTPResult captures raw HTTP response details from the token endpoint.
type TokenHTTPResult struct {
	StatusCode int
	Body       []byte
	Token      *TokenResponse
}

// IntrospectionResult is the part of an introspection answer the tests read.
type IntrospectionResult struct {
	Active bool                   `json:"active"`
	Sub    string                 `json:"sub"`
	Idp    string                 `json:"idp"`
	Act    map[string]interface{} `json:"act"`
	// AuthTime is the token's auth_time, zero when it has none.
	AuthTime int64 `json:"auth_time"`
}

// AccessStatus is the effective access status a management read of a user, an agent or an
// application reports.
type AccessStatus struct {
	Value   string               `json:"value"`
	Details *AccessStatusDetails `json:"details"`
}

// AccessStatusDetails says what produced a hold. An application read carries none.
type AccessStatusDetails struct {
	Reason        string         `json:"reason"`
	Since         string         `json:"since"`
	OperatorNote  string         `json:"operatorNote"`
	AppliedBy     []string       `json:"appliedBy"`
	LockedMethods []LockedMethod `json:"lockedMethods"`
}

// LockedMethod is one live lock, with its expiry, empty for a lock that does not lapse.
type LockedMethod struct {
	Method    string `json:"method"`
	ExpiresAt string `json:"expiresAt"`
}

// AuthorizationResponse represents the response from authorization completion
type AuthorizationResponse struct {
	RedirectURI string `json:"redirect_uri"`
}

// ResourceServer represents a resource server in the system
type ResourceServer struct {
	ID          string  `json:"id,omitempty"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Identifier  string  `json:"identifier,omitempty"`
	OUID        string  `json:"ouId"`
	Delimiter   *string `json:"delimiter,omitempty"`
	Type        string  `json:"type,omitempty"`
	// HierarchicalPermissions declares that this server's permissions nest, so a granted permission
	// authorizes those beneath it. Off unless the resource server asks for it.
	HierarchicalPermissions bool `json:"hierarchicalPermissions,omitempty"`
}

// Action represents an action in the resource system
type Action struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Handle      string `json:"handle"`
	Description string `json:"description,omitempty"`
	Permission  string `json:"permission,omitempty"`
	Kind        string `json:"kind,omitempty"`
}

// ResourcePermissions represents permissions grouped by resource server
type ResourcePermissions struct {
	ResourceServerID string   `json:"resourceServerId"`
	Permissions      []string `json:"permissions"`
}

// FlowResponse represents the response from flow execution
type FlowResponse struct {
	ExecutionID string              `json:"executionId"`
	FlowStatus  string              `json:"flowStatus"`
	Type        string              `json:"type"`
	Data        *FlowData           `json:"data,omitempty"`
	Assertion   string              `json:"assertion,omitempty"`
	Error       *FlowExecutionError `json:"error,omitempty"`
}

// FlowData represents the data returned by flow execution
type FlowData struct {
	Inputs         []FlowInput            `json:"inputs,omitempty"`
	Actions        []FlowAction           `json:"actions,omitempty"`
	RedirectURL    string                 `json:"redirectUrl,omitempty"`
	Meta           map[string]interface{} `json:"meta,omitempty"`
	AdditionalData map[string]interface{} `json:"additionalData,omitempty"`
}

// FlowInput represents an input required by the flow
type FlowInput struct {
	Ref        string `json:"ref,omitempty"`
	Identifier string `json:"identifier"`
	Type       string `json:"type"`
	Required   bool   `json:"required"`
}

// FlowAction represents an action available in the flow
type FlowAction struct {
	Ref      string `json:"ref"`
	NextNode string `json:"nextNode"`
}

// FlowStep represents a single step in a flow execution
type FlowStep struct {
	ExecutionID string    `json:"executionId"`
	FlowStatus  string    `json:"flowStatus"`
	Type        string    `json:"type"`
	Data        *FlowData `json:"data,omitempty"`
	Assertion   string    `json:"assertion,omitempty"`
	// ErrorAssertion is the signed error assertion minted when an OAuth-initiated flow terminates in
	// failure. It is relayed to /oauth2/auth/callback in the same field as a success assertion.
	ErrorAssertion string              `json:"errorAssertion,omitempty"`
	Error          *FlowExecutionError `json:"error,omitempty"`
	ChallengeToken string              `json:"challengeToken,omitempty"`
	// SessionData lists the SSO sessions a step started, returned to an app-native caller.
	SessionData []FlowIssuedSessionData `json:"sessionData,omitempty"`
	// ClearedSessions lists the flow identifiers whose SSO session a step ended, for an app-native caller.
	ClearedSessions []string `json:"clearedSessions,omitempty"`
}

// FlowSessionData is one SSO session an app-native caller holds, keyed by the identifier of its flow.
// ExpiresIn is the time the session has left, posted with the callback when set. A flow response's own
// expiresIn decodes into FlowIssuedSessionData.ExpiresIn instead.
type FlowSessionData struct {
	FlowIdentifier string `json:"flowIdentifier"`
	SessionHandle  string `json:"sessionHandle"`
	ExpiresIn      int64  `json:"expiresIn,omitempty"`
}

// FlowIssuedSessionData is the SSO session a step started or reused, with how long its handle stays usable.
type FlowIssuedSessionData struct {
	FlowSessionData
	ExpiresIn int64 `json:"expiresIn"`
}

// FlowErrorResponse is the body returned when flow execution fails at the engine level (4xx/5xx),
// which has no flow response to carry the assertion. Message and Description are i18n objects, so
// they are left raw; tests assert on the code and the assertion.
type FlowErrorResponse struct {
	Code           string          `json:"code"`
	Message        json.RawMessage `json:"message"`
	Description    json.RawMessage `json:"description"`
	ErrorAssertion string          `json:"errorAssertion,omitempty"`
}

// Flow represents a flow definition
type Flow struct {
	Name         string      `json:"name"`
	FlowType     string      `json:"flowType"`
	Handle       string      `json:"handle"`
	Interceptors interface{} `json:"interceptors,omitempty"`
	Nodes        interface{} `json:"nodes"`
	OUID         string      `json:"ouId,omitempty"`
	ProjectID    string      `json:"projectId,omitempty"`
}

// NotificationSender represents a notification sender in the system
type NotificationSender struct {
	ID          string           `json:"id,omitempty"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	Provider    string           `json:"provider"`
	OUID        string           `json:"ouId,omitempty"`
	Properties  []SenderProperty `json:"properties"`
}

// SenderProperty represents a property of a notification sender
type SenderProperty struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	IsSecret bool   `json:"isSecret"`
}

// HTTPConnection is the create and update body of an HTTP endpoint connection (/connections/http).
type HTTPConnection struct {
	Name           string                  `json:"name"`
	OUID           string                  `json:"ouId,omitempty"`
	Description    string                  `json:"description,omitempty"`
	URL            string                  `json:"url"`
	TimeoutMS      int                     `json:"timeoutMs,omitempty"`
	Headers        []HTTPConnectionHeader  `json:"headers,omitempty"`
	Authentication *OutboundAuthentication `json:"authentication,omitempty"`
}

// HTTPConnectionHeader is a plain header an HTTP endpoint connection sends on every call.
type HTTPConnectionHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// OutboundAuthentication is the shared outbound authentication object of a connection.
type OutboundAuthentication struct {
	Type       string            `json:"type"`
	Properties map[string]string `json:"properties,omitempty"`
}

// AgentOwner names who is accountable for an agent.
type AgentOwner struct {
	ID      string `json:"id"`
	IDType  string `json:"idType,omitempty"`
	IsLocal *bool  `json:"isLocal,omitempty"`
}

// LocalAgentOwner returns a local owner identified by its entity ID.
func LocalAgentOwner(id string) *AgentOwner {
	local := true
	return &AgentOwner{ID: id, IDType: "uuid", IsLocal: &local}
}

// ExternalAgentOwner returns an owner managed in another identity system.
func ExternalAgentOwner(id, idType string) *AgentOwner {
	local := false
	return &AgentOwner{ID: id, IDType: idType, IsLocal: &local}
}

// Agent represents an agent resource in the system.
type Agent struct {
	ID          string      `json:"id,omitempty"`
	OUID        string      `json:"ouId,omitempty"`
	ProjectID   string      `json:"projectId,omitempty"`
	OUHandle    string      `json:"ouHandle,omitempty"`
	Type        string      `json:"type,omitempty"`
	Description string      `json:"description,omitempty"`
	LogoURL     string      `json:"logoUrl,omitempty"`
	Owner       *AgentOwner `json:"owner,omitempty"`
	Attributes  interface{} `json:"attributes,omitempty"`
	IsReadOnly  bool        `json:"isReadOnly"`
	ValidUntil  string      `json:"validUntil,omitempty"`

	AuthFlowID                string                   `json:"authFlowId,omitempty"`
	RegistrationFlowID        string                   `json:"registrationFlowId,omitempty"`
	IsRegistrationFlowEnabled bool                     `json:"isRegistrationFlowEnabled,omitempty"`
	ThemeID                   string                   `json:"themeId,omitempty"`
	LayoutID                  string                   `json:"layoutId,omitempty"`
	AllowedUserTypes          []string                 `json:"allowedUserTypes,omitempty"`
	AllowedAgentTypes         []string                 `json:"allowedAgentTypes,omitempty"`
	LoginConsent              *LoginConsent            `json:"loginConsent,omitempty"`
	InboundAuthConfig         []AgentInboundAuthConfig `json:"inboundAuthConfig,omitempty"`
	DeviceGrantFlowID         string                   `json:"deviceGrantFlowId,omitempty"`
	CIBAFlowID                string                   `json:"cibaFlowId,omitempty"`
	Delegated                 bool                     `json:"delegated,omitempty"`

	Kind string `json:"kind,omitempty"`
}

// LoginConsent holds a client's login consent settings.
type LoginConsent struct {
	ValidityPeriod int64 `json:"validityPeriod"`
	AlwaysPrompt   *bool `json:"alwaysPrompt,omitempty"`
}

// AgentInboundAuthConfig represents an inbound auth config entry for an agent.
type AgentInboundAuthConfig struct {
	Type   string            `json:"type"`
	Config *AgentOAuthConfig `json:"config,omitempty"`
}

// AgentOAuthConfig holds OAuth client settings for an agent.
type AgentOAuthConfig struct {
	ClientID                string   `json:"clientId,omitempty"`
	ClientSecret            string   `json:"clientSecret,omitempty"`
	GrantTypes              []string `json:"grantTypes,omitempty"`
	ResponseTypes           []string `json:"responseTypes,omitempty"`
	RedirectURIs            []string `json:"redirectUris,omitempty"`
	TokenEndpointAuthMethod string   `json:"tokenEndpointAuthMethod,omitempty"`
	PKCERequired            bool     `json:"pkceRequired,omitempty"`
	PublicClient            bool     `json:"publicClient,omitempty"`
}

// AgentListResponse is the paginated list response for agents.
type AgentListResponse struct {
	TotalResults int     `json:"totalResults"`
	StartIndex   int     `json:"startIndex"`
	Count        int     `json:"count"`
	Agents       []Agent `json:"agents"`
}

// ClaimMapping is a single selectively-disclosable claim in a credential
// configuration. Name must match a user profile attribute key.
type ClaimMapping struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
}

// CredentialDisplay is the optional display metadata of a credential configuration.
type CredentialDisplay struct {
	Locale  string `json:"locale,omitempty"`
	LogoURI string `json:"logoUri,omitempty"`
}

// CredentialConfiguration is the request body for the OpenID4VCI credential
// configuration management API. Handle is both the credential_configuration_id
// and the OAuth scope; VCT and OUID are required.
type CredentialConfiguration struct {
	Handle          string             `json:"handle"`
	OUID            string             `json:"ouId,omitempty"`
	ProjectID       string             `json:"projectId,omitempty"`
	Name            string             `json:"name,omitempty"`
	Description     string             `json:"description,omitempty"`
	Format          string             `json:"format,omitempty"`
	VCT             string             `json:"vct"`
	Claims          []ClaimMapping     `json:"claims,omitempty"`
	Display         *CredentialDisplay `json:"display,omitempty"`
	ValiditySeconds *int               `json:"validitySeconds,omitempty"`
}

// PresentationDefinition is the request body for the OpenID4VP presentation
// definition management API. Handle is the definition_id used on initiate and
// the DCQL credential id; VCT and OUID are required. TrustedIssuers holds the IDs
// of the credential issuer connections the definition trusts.
type PresentationDefinition struct {
	Handle          string              `json:"handle"`
	OUID            string              `json:"ouId,omitempty"`
	ProjectID       string              `json:"projectId,omitempty"`
	Name            string              `json:"name,omitempty"`
	Description     string              `json:"description,omitempty"`
	VCT             string              `json:"vct"`
	Format          string              `json:"format,omitempty"`
	RequestedClaims []string            `json:"requestedClaims,omitempty"`
	MandatoryClaims []string            `json:"mandatoryClaims,omitempty"`
	OptionalClaims  []string            `json:"optionalClaims,omitempty"`
	ClaimValues     map[string][]string `json:"claimValues,omitempty"`
	TrustedIssuers  []string            `json:"trustedIssuers,omitempty"`
}

// VCIssuerConnection is the request body of the /connections/vc-issuer API. On update, a trusted
// certificate with only a name keeps the certificate stored under that name.
type VCIssuerConnection struct {
	Name                   string               `json:"name"`
	Description            string               `json:"description,omitempty"`
	OUID                   string               `json:"ouId,omitempty"`
	CredentialIssuer       string               `json:"credentialIssuer"`
	TrustedCertificates    []TrustedCertificate `json:"trustedCertificates"`
	SubjectClaim           string               `json:"subjectClaim"`
	AttributeConfiguration map[string]any       `json:"attributeConfiguration,omitempty"`
}

// TrustedCertificate is a named issuer certificate of a credential issuer connection.
type TrustedCertificate struct {
	Name        string `json:"name"`
	Certificate string `json:"certificate,omitempty"`
}

// VPInitiateResponse is the body returned by POST /openid4vp/initiate.
type VPInitiateResponse struct {
	TxnID     string `json:"txn_id"`
	WalletURL string `json:"wallet_url"`
	StatusURL string `json:"status_url"`
	ExpiresAt string `json:"expires_at"`
}

// VPStatusResponse is the body returned by GET /openid4vp/status/{txn_id}.
type VPStatusResponse struct {
	Status      string `json:"status"`
	ResultToken string `json:"result_token"`
	Error       string `json:"error"`
}

// VCHTTPResult captures a raw HTTP status and body from a VC endpoint for assertions.
type VCHTTPResult struct {
	StatusCode int
	Body       []byte
}

// ImportRequest is the body of POST /import.
type ImportRequest struct {
	Content   string                 `json:"content"`
	DryRun    bool                   `json:"dryRun,omitempty"`
	Options   ImportOptions          `json:"options"`
	Vars      map[string]interface{} `json:"variables,omitempty"`
	Deletions []ResourceDeletion     `json:"deletions,omitempty"`
}

// ResourceDeletion names a resource an import should remove, or the members to take off a role or group.
type ResourceDeletion struct {
	ResourceType string          `json:"resourceType"`
	ID           string          `json:"id"`
	Members      []RemovedMember `json:"members,omitempty"`
}

// RemovedMember is an assignee to take off a role, or a member to take off a group.
type RemovedMember struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	OUID string `json:"ouId,omitempty"`
}

// ImportOptions are the options of an import request.
type ImportOptions struct {
	Upsert          bool   `json:"upsert"`
	ContinueOnError bool   `json:"continueOnError"`
	Target          string `json:"target"`
}

// ImportResponse is the body POST /import returns.
type ImportResponse struct {
	Summary ImportSummary `json:"summary"`
	Results []ImportItem  `json:"results"`
}

// ImportSummary counts the outcomes of an import.
type ImportSummary struct {
	TotalDocuments int `json:"totalDocuments"`
	Imported       int `json:"imported"`
	Deleted        int `json:"deleted,omitempty"`
	Failed         int `json:"failed"`
}

// ImportItem is the outcome of one imported document or deletion.
type ImportItem struct {
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId,omitempty"`
	ResourceName string `json:"resourceName,omitempty"`
	Operation    string `json:"operation,omitempty"`
	Status       string `json:"status"`
	Code         string `json:"code,omitempty"`
	Message      string `json:"message,omitempty"`
}

// CapabilitiesResponse is the body of GET /capabilities.
type CapabilitiesResponse struct {
	Scope struct {
		Type string `json:"type"`
		OUID string `json:"ouId"`
	} `json:"scope"`
	Resources map[string]map[string]bool `json:"resources"`
	Projects  struct {
		Required bool `json:"required"`
	} `json:"projects"`
}
