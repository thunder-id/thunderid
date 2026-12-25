// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package constants defines constants used across the OAuth2 module.
package constants

import (
	"errors"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	systemconst "github.com/thunder-id/thunderid/internal/system/constants"
)

// OAuth2 request parameters.
const (
	RequestParamGrantType           string = "grant_type"
	RequestParamClientID            string = "client_id"
	RequestParamClientSecret        string = systemconst.ClientSecretParamName
	RequestParamClientAssertion     string = systemconst.ClientAssertionParamName
	RequestParamClientAssertionType string = systemconst.ClientAssertionTypeParamName
	RequestParamRedirectURI         string = "redirect_uri"
	RequestParamUsername            string = "username"
	RequestParamPassword            string = "password"
	RequestParamScope               string = "scope"
	RequestParamCode                string = "code"
	RequestParamCodeVerifier        string = "code_verifier"
	RequestParamCodeChallenge       string = "code_challenge"
	RequestParamCodeChallengeMethod string = "code_challenge_method"
	RequestParamRefreshToken        string = "refresh_token"
	RequestParamResponseType        string = "response_type"
	RequestParamResponseMode        string = "response_mode"
	RequestParamState               string = "state"
	RequestParamIss                 string = "iss"
	RequestParamResource            string = "resource"
	RequestParamError               string = "error"
	RequestParamErrorDescription    string = "error_description"
	RequestParamToken               string = "token"
	RequestParamTokenTypeHint       string = "token_type_hint"
	RequestParamSubjectToken        string = "subject_token"
	RequestParamSubjectTokenType    string = "subject_token_type"
	RequestParamActorToken          string = "actor_token"
	RequestParamActorTokenType      string = "actor_token_type"
	RequestParamRequestedTokenType  string = "requested_token_type"
	RequestParamAudience            string = "audience"
	RequestParamAssertion           string = "assertion"
	RequestParamClaims              string = "claims"
	RequestParamClaimsLocales       string = "claims_locales"
	RequestParamUILocales           string = "ui_locales"
	RequestParamNonce               string = "nonce"
	RequestParamPrompt              string = "prompt"
	RequestParamRequest             string = "request"
	RequestParamRequestURI          string = "request_uri"
	RequestParamAcrValues           string = "acr_values"
	RequestParamMaxAge              string = "max_age"
	RequestParamDPoPJkt             string = "dpop_jkt"
	RequestParamLoginHint           string = "login_hint"
	RequestParamIDTokenHint         string = "id_token_hint"
	RequestParamPostLogoutRedirect  string = "post_logout_redirect_uri"
	RequestParamLoginHintToken      string = "login_hint_token" // #nosec G101
	RequestParamBindingMessage      string = "binding_message"
	RequestParamRequestedExpiry     string = "requested_expiry"
	RequestParamAuthReqID           string = "auth_req_id"

	// RequestParamAuthorizationDetails is the RFC 9396 authorization request parameter.
	RequestParamAuthorizationDetails string = systemconst.AuthorizationDetailsParamName
	RequestParamDeviceCode           string = "device_code"
)

// OAuth2 HTTP headers.
const (
	HeaderDPoP string = "DPoP"
)

// OAuth2 response modes.
const (
	ResponseModeQuery string = "query"
)

// IsSupportedResponseMode checks if the response mode is supported.
func IsSupportedResponseMode(responseMode string) bool {
	return responseMode == "" || responseMode == ResponseModeQuery
}

// OIDC prompt parameter values.
const (
	PromptNone          string = "none"
	PromptLogin         string = "login"
	PromptConsent       string = "consent"
	PromptSelectAccount string = "select_account"
)

// ValidPromptValues contains all valid OIDC prompt parameter values.
var ValidPromptValues = []string{
	PromptNone, PromptLogin, PromptConsent, PromptSelectAccount,
}

// OAuth2 request parameter validation limits.
const (
	// MaxNonceLength defines the maximum allowed length of the nonce parameter.
	// Aligned with FAPI 2.0 Security Profile recommendation (64 characters).
	MaxNonceLength = 64
)

// Server OAuth constants.
const (
	AuthID                string = "authId"
	SessionDataKeyConsent string = "sessionDataKeyConsent"
	ShowInsecureWarning   string = "showInsecureWarning"
	AppID                 string = "applicationId"
	Ref                   string = "ref"
	ExecutionID           string = "executionId"
)

// Oauth message types.
const (
	TypeInitialAuthorizationRequest     string = "initialAuthorizationRequest"
	TypeAuthorizationResponseFromEngine string = "authorizationResponseFromEngine"
	TypeConsentResponseFromUser         string = "consentResponseFromUser"
)

// OAuth2 endpoints.
const (
	OAuth2TokenEndpoint                     string = "/oauth2/token" // #nosec G101
	OAuth2AuthorizationEndpoint             string = "/oauth2/authorize"
	OAuth2IntrospectionEndpoint             string = "/oauth2/introspect"
	OAuth2RevokeEndpoint                    string = "/oauth2/revoke"
	OAuth2UserInfoEndpoint                  string = "/oauth2/userinfo"
	OAuth2JWKSEndpoint                      string = "/oauth2/jwks"
	OAuth2LogoutEndpoint                    string = "/oauth2/logout"
	OAuth2DCREndpoint                       string = "/oauth2/dcr/register"
	OAuth2PAREndpoint                       string = "/oauth2/par"
	OAuth2BackchannelAuthEndpoint           string = "/oauth2/bc-authorize"
	OAuth2BackchannelAuthCallbackEndpoint   string = "/oauth2/bc-authorize/callback"
	OAuth2AuthorizationDetailsTypesEndpoint string = "/oauth2/authorization-details-types"
	OAuth2DeviceAuthorizationEndpoint       string = "/oauth2/device-authorize"
)

// OAuth2 token types.
const (
	TokenTypeBearer = "Bearer"
	TokenTypeDPoP   = "DPoP"
	// TokenTypeNA is the token_type returned in an RFC 8693 response whose issued token is not an
	// access token. It is used for the ID-JAG (Identity Assertion Authorization Grant) response.
	TokenTypeNA = "N_A"
)

// TokenTypeIdentifier defines a type for RFC 8693 token type identifiers.
type TokenTypeIdentifier string

// RFC 8693 Token Type Identifiers
const (
	//nolint:gosec // Token type identifier, not a credential
	TokenTypeIdentifierAccessToken TokenTypeIdentifier = "urn:ietf:params:oauth:token-type:access_token"
	//nolint:gosec // Token type identifier, not a credential
	TokenTypeIdentifierRefreshToken TokenTypeIdentifier = "urn:ietf:params:oauth:token-type:refresh_token"
	//nolint:gosec // Token type identifier, not a credential
	TokenTypeIdentifierIDToken TokenTypeIdentifier = "urn:ietf:params:oauth:token-type:id_token"
	//nolint:gosec // Token type identifier, not a credential
	TokenTypeIdentifierJWT TokenTypeIdentifier = "urn:ietf:params:oauth:token-type:jwt"
	// TokenTypeIdentifierIDJAG is the requested/issued token type for an Identity Assertion
	// Authorization Grant (draft-ietf-oauth-identity-assertion-authz-grant).
	//nolint:gosec // Token type identifier, not a credential
	TokenTypeIdentifierIDJAG TokenTypeIdentifier = "urn:ietf:params:oauth:token-type:id-jag"
)

// supportedTokenTypeIdentifiers is the single source of truth for all supported token type identifiers.
var supportedTokenTypeIdentifiers = []TokenTypeIdentifier{
	TokenTypeIdentifierAccessToken,
	TokenTypeIdentifierRefreshToken,
	TokenTypeIdentifierIDToken,
	TokenTypeIdentifierJWT,
	TokenTypeIdentifierIDJAG,
}

// IsValid checks if the TokenTypeIdentifier is valid.
func (tti TokenTypeIdentifier) IsValid() bool {
	for _, valid := range supportedTokenTypeIdentifiers {
		if tti == valid {
			return true
		}
	}
	return false
}

// OAuth2 error codes.
const (
	ErrorInvalidRequest           string = "invalid_request"
	ErrorInvalidClient            string = "invalid_client"
	ErrorInvalidGrant             string = "invalid_grant"
	ErrorUnauthorizedClient       string = "unauthorized_client"
	ErrorUnsupportedGrantType     string = "unsupported_grant_type"
	ErrorInvalidScope             string = "invalid_scope"
	ErrorInvalidTarget            string = "invalid_target"
	ErrorServerError              string = "server_error"
	ErrorUnsupportedTokenType     string = "unsupported_token_type" //nolint:gosec // OAuth error code, not a credential
	ErrorUnsupportedResponseType  string = "unsupported_response_type"
	ErrorAccessDenied             string = "access_denied"
	ErrorLoginRequired            string = "login_required"
	ErrorConsentRequired          string = "consent_required"
	ErrorAccountSelectionRequired string = "account_selection_required"
	ErrorInteractionRequired      string = "interaction_required"
	ErrorInvalidDPoPProof         string = "invalid_dpop_proof"
	ErrorAuthorizationPending     string = "authorization_pending"
	ErrorSlowDown                 string = "slow_down"
	ErrorExpiredToken             string = "expired_token" // #nosec G101
	ErrorUnknownUserID            string = "unknown_user_id"
	ErrorInvalidBindingMessage    string = "invalid_binding_message"
	ErrorRequestNotSupported      string = "request_not_supported"
	ErrorRequestURINotSupported   string = "request_uri_not_supported"

	// ErrorInvalidAuthorizationDetails is the RFC 9396 error for an unacceptable authorization_details.
	ErrorInvalidAuthorizationDetails string = "invalid_authorization_details"
)

// UnSupportedGrantTypeError is returned when an unsupported grant type is requested.
var UnSupportedGrantTypeError = errors.New("unsupported_grant_type")

// StandardOIDCScopes contains all standard OIDC scopes
var StandardOIDCScopes = map[string]model.OIDCScope{
	"openid": {
		Name:        "openid",
		Description: "REQUIRED scope for OpenID Connect authentication",
		Claims:      []string{"sub"},
	},
	"profile": {
		Name:        "profile",
		Description: "Requests access to end-user's default profile claims",
		Claims: []string{
			"name", "family_name", "given_name", "middle_name",
			"nickname", "preferred_username", "profile", "picture",
			"website", "gender", "birthdate", "zoneinfo", "locale", "updated_at",
		},
	},
	"email": {
		Name:        "email",
		Description: "Requests access to email and email_verified claims",
		Claims:      []string{"email", "email_verified"},
	},
	"phone": {
		Name:        "phone",
		Description: "Requests access to phone_number and phone_number_verified claims",
		Claims:      []string{"phone_number", "phone_number_verified"},
	},
	"address": {
		Name:        "address",
		Description: "Requests access to address claim",
		Claims:      []string{"address"},
	},
	"roles": {
		Name:        "roles",
		Description: "Requests access to user's assigned roles",
		Claims:      []string{"roles"},
	},
	ScopeOfflineAccess: {
		Name:        ScopeOfflineAccess,
		Description: "Requests access to the user while they are not signed in",
	},
	ScopeDeviceSSO: {
		Name:        ScopeDeviceSSO,
		Description: "Requests the device secret, which signs the user in to other applications without a redirect",
	},
}

// Standard JWT claim names.
const (
	ClaimSub      string = systemconst.SubClaimName
	ClaimIss      string = "iss"
	ClaimAud      string = "aud"
	ClaimAzp      string = "azp"
	ClaimExp      string = "exp"
	ClaimIat      string = "iat"
	ClaimJTI      string = "jti"
	ClaimNbf      string = "nbf"
	ClaimNonce    string = "nonce"
	ClaimAtHash   string = "at_hash"
	ClaimCHash    string = "c_hash"
	ClaimAuthTime string = "auth_time"
	ClaimACR      string = "acr"
	ClaimAMR      string = "amr"
	ClaimScope    string = "scope"
	ClaimAct      string = systemconst.ActClaimName
	ClaimCnf      string = "cnf"
)

// TokenMetadataClaims are the claims that describe a token rather than its subject.
var TokenMetadataClaims = []string{
	ClaimAud, ClaimExp, ClaimIat, ClaimNbf, ClaimIss, ClaimJTI, ClaimAtHash, ClaimCHash, ClaimAzp, ClaimNonce,
}

// ID-JAG claim names (draft-ietf-oauth-identity-assertion-authz-grant Section 3.1) not defined above.
const (
	ClaimResource  string = "resource"
	ClaimTenant    string = "tenant"
	ClaimAudTenant string = "aud_tenant"
	ClaimAudSub    string = "aud_sub"
)

// Custom JWT claim names.
const (
	// ClaimUserType is retained so apps that already list "userType" in their configured user
	// attributes keep receiving the user type's display name on tokens and userinfo.
	// TODO: Remove with the next major version bump. Use ClaimUserTypeHandle or ClaimUserTypeName instead.
	ClaimUserType       string = "userType"
	ClaimUserTypeHandle string = "userTypeHandle"
	ClaimUserTypeName   string = "userTypeName"
	ClaimOUID           string = "ouId"
	ClaimOUName         string = "ouName"
	ClaimOUHandle       string = "ouHandle"
	// ClaimOwner carries an agent's system-attribute owner on its client token.
	ClaimOwner string = "owner"
	// ClaimOwnerVerified carries, on an agent's client token, whether its owner proved control of the
	// email address or mobile number that names it. It is stated only for an owner that can be verified:
	// one managed in another identity system and named by an email address or mobile number.
	ClaimOwnerVerified string = "owner_verified"
	// ClaimSubValidUntil carries when the subject agent's lifespan ends, its validUntil, on the agent's
	// client token, in Unix seconds like the other time claims. It is omitted for an agent whose
	// lifespan does not end.
	ClaimSubValidUntil          string = "sub_valid_until"
	ClaimClaimsRequest          string = "claims_req"
	ClaimClaimsLocales          string = "claims_locales"
	ClaimCompletedAuthClass     string = "completed_auth_class"
	ClaimDPoPJkt                string = "dpop_jkt"
	ClaimAuthorizedPermissions  string = "authorized_permissions"
	ClaimAuthorizationRequestID string = "authorization_request_id"
	ClaimClientID               string = "client_id"
	ClaimAccessTokenSubject     string = "access_token_sub"
	// ClaimAccessTokenAudience carries the audience of a refresh token's access tokens.
	ClaimAccessTokenAudience string = "access_token_aud"
	// ClaimAccessTokenOUID carries the organization unit a refresh token's access tokens are issued in.
	ClaimAccessTokenOUID string = "access_token_ou_id"

	// ClaimAuthorizationDetails carries the granted RFC 9396 authorization details on an access token.
	ClaimAuthorizationDetails string = "authorization_details"
	// ClaimGrantedAuthorizationDetails carries the authorization details consent granted on a flow assertion.
	ClaimGrantedAuthorizationDetails string = "granted_authorization_details"
	// ClaimRefreshAuthorizationDetails carries the granted authorization details on a refresh token.
	ClaimRefreshAuthorizationDetails string = "access_token_authorization_details"
	// ClaimRefreshAuthorizationDetailVersions carries the granted type versions on a refresh token.
	ClaimRefreshAuthorizationDetailVersions string = "access_token_authorization_detail_versions"

	// ClaimIDP identifies the source identity provider (by issuer) that authenticated the subject of an
	// access token issued for an external subject (jwt-bearer/ID-JAG, or token exchange of such a
	// subject), so downstream consumers can distinguish a federated principal from a local one.
	ClaimIDP string = "idp"
	// ClaimSubType identifies the identity class of the token subject, so a resource server can apply
	// policy that differs by class. Emitted on client_credentials tokens.
	ClaimSubType string = systemconst.SubTypeClaimName
	// ClaimTokenFamilyID identifies the token family (one authorization grant) a token belongs to.
	// A single tfid is minted per grant during the login flow and rides every access and refresh
	// token of that grant, unchanged across refresh rotation, so revocation can target a whole
	// family at once. Revocation-only and not a client-managed identifier: it rides the token JWTs
	// but is not part of any client-facing API.
	ClaimTokenFamilyID string = "tfid"
	// ClaimSessionID is the OIDC sid claim the id of the SSO session an authentication belongs to. Carried by ID and
	// refresh tokens, never by access tokens, and omitted when no session was established.
	ClaimSessionID string = "sid"
	// ClaimConsentID carries the persisted consent record ID on the internal flow assertion only.
	ClaimConsentID string = "consent_id"
	// ClaimConsentExpiry is the Unix timestamp when the consent authorizing an offline grant expires.
	ClaimConsentExpiry string = "consent_exp"
	// ClaimCorrelationID carries the login flow's execution id on the flow assertion so the
	// authorization code, and in turn the token issuance events, report the same correlation
	// identifier as the flow's own observability events. Observability-only: it rides the internal
	// flow assertion and is never emitted on a client-facing token.
	ClaimCorrelationID string = "correlation_id"
	// ClaimSubjectID carries the resource ID of the entity the flow authenticated, and
	// ClaimSubjectType its entity category. The assertion's own sub claim holds the token subject,
	// which the application may map to an attribute such as an email address; these two carry the
	// opaque identity alongside it so token issuance can report the subject without resolving it
	// again and without reporting a mapped attribute. Both ride the internal flow assertion. sub_id
	// is also the device secret's sub, and the device secret token exchange compares it to tell the
	// user apart from another; no other token carries it and no other decision reads it.
	ClaimSubjectID   string = "sub_id"
	ClaimSubjectType string = "sub_type"
)

// Subject type values for the sub_type claim.
const (
	// SubTypeApp marks the subject as an application.
	SubTypeApp string = "application"
	// SubTypeAgent marks the subject as an agent.
	SubTypeAgent string = "agent"
)

// SurfaceableClientSystemClaims is the fixed set of entity system-attribute keys that may be
// surfaced as client-token claims.
var SurfaceableClientSystemClaims = map[string]bool{
	ClaimOwner:         true,
	ClaimOwnerVerified: true,
	ClaimSubValidUntil: true,
}

// OIDC subject types.
const (
	SubjectTypePublic string = "public"
)

// User attribute constants.
const (
	// UserAttributeGroups is the constant for user's groups attribute.
	UserAttributeGroups = "groups"
	// UserAttributeRoles is the constant for user's roles attribute.
	UserAttributeRoles = "roles"
	// DefaultGroupListLimit is the default limit for group list retrieval.
	DefaultGroupListLimit = 20
)

// Standard OIDC scope names.
const (
	ScopeOpenID = "openid"
	// ScopeOfflineAccess requests a separately consented grant that can outlive the interactive session.
	ScopeOfflineAccess = "offline_access"
	// ScopeDeviceSSO asks for the device secret, the SSO session the grant was issued from, in the code
	// exchange or device code token response (OpenID Connect Native SSO for Mobile Apps).
	ScopeDeviceSSO = "device_sso"
)

const (
	// SupportedClientAssertionType is the constant for supported client assertion type.
	SupportedClientAssertionType = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
)

const (
	// AttributeCacheTTLBufferSeconds is a fixed buffer added to attribute cache TTL values to
	// account for the gap between cache entry creation (end of authentication) and token issuance.
	AttributeCacheTTLBufferSeconds = 60
)

const (
	// CIBADefaultExpiresInSeconds is the default lifetime in seconds of a CIBA authentication request.
	CIBADefaultExpiresInSeconds = 120
	// CIBADefaultIntervalSeconds is the default minimum interval in seconds between CIBA token polls.
	CIBADefaultIntervalSeconds = 5
	// CIBAMaxExpiresInSeconds is the maximum lifetime in seconds a client may request via requested_expiry.
	CIBAMaxExpiresInSeconds = 600
	// CIBAExpiredRecordRetentionSeconds keeps an expired request available long enough for the
	// token endpoint to return expired_token instead of treating the auth_req_id as unknown.
	CIBAExpiredRecordRetentionSeconds = 60
	// DeviceAuthorizationDefaultExpiresInSeconds is the default lifetime for a device request.
	DeviceAuthorizationDefaultExpiresInSeconds = 600
	// DeviceAuthorizationDefaultIntervalSeconds is the minimum interval between token polls.
	DeviceAuthorizationDefaultIntervalSeconds = 5
	// DeviceAuthorizationSlowDownIncrementSeconds is added after each early token poll.
	DeviceAuthorizationSlowDownIncrementSeconds = 5
	// DeviceAuthorizationExpiredRecordRetentionSeconds keeps an expired request available long enough
	// for the token endpoint to return expired_token instead of treating the device code as unknown.
	DeviceAuthorizationExpiredRecordRetentionSeconds = 60
)

const (
	// SupportedAuthorizationGrantProfileIDJAG is the constant for supported authorization grant profile ID-JAG.
	SupportedAuthorizationGrantProfileIDJAG = "urn:ietf:params:oauth:grant-profile:id-jag"
)

// GetStandardClaims returns all standard JWT claims that are always included in tokens.
func GetStandardClaims() []string {
	return []string{
		ClaimSub,
		ClaimIss,
		ClaimAud,
		ClaimExp,
		ClaimIat,
		ClaimAuthTime,
	}
}

// Refusals an organization-unit-scoped request can receive. OUAccessRefusal is deliberately
// the same answer whether the unit does not exist or the client has no standing in it.
const (
	OUAccessRefusal = "Client is not authorized for the requested organization unit"

	OUScopedGrantRefusal = "The grant type is not supported on the organization unit scoped " +
		"token endpoint"

	OUSignInRefusal  = "The subject cannot sign in to the requested organization unit"
	AppSignInRefusal = "The subject cannot sign in to this application"

	OUCodeRefusal = "The authorization code was not issued for the requested organization unit"
)
