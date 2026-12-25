// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package tokenservice provides centralized token generation and validation services for OAuth2.
package tokenservice

import (
	"encoding/json"
	"time"

	oauth2model "github.com/thunder-id/thunderid/internal/oauth/oauth2/model"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// TokenType represents the type of token being processed.
type TokenType string

const (
	// TokenTypeAccess represents an access token.
	TokenTypeAccess TokenType = "access_token"
	// TokenTypeRefresh represents a refresh token.
	TokenTypeRefresh TokenType = "refresh_token"
	// TokenTypeID represents an ID token.
	TokenTypeID TokenType = "id_token"
)

// TokenConfig holds the configuration for token generation.
type TokenConfig struct {
	Issuer         string
	ValidityPeriod int64
	// SigningAlg is the client-configured JWS algorithm. Empty means the server's preferred
	// signing key algorithm is used.
	SigningAlg string
}

// AccessTokenBuildContext contains all the information needed to build an access token.
// The aud claim is serialized as a JSON array when Audiences has 2+ entries, and as a string
// when it has a single entry.
type AccessTokenBuildContext struct {
	Subject   string
	Audiences []string
	ClientID  string
	Scopes    []string
	// SubjectAttributes holds the token subject's attributes, already resolved and filtered by
	// the grant handler (user attributes for user-subject grants; OU claims plus own attributes
	// for client_credentials). The token builder embeds them as-is without any subject-specific
	// handling.
	SubjectAttributes map[string]interface{}
	// OUAttributes holds the organization claims the token is issued for.
	OUAttributes     map[string]interface{}
	AttributeCacheID string
	GrantType        string
	OAuthApp         *providers.OAuthClient
	ActorClaims      *SubjectTokenClaims
	ClaimsRequest    *oauth2model.ClaimsRequest
	ClaimsLocales    string
	// ValidityPeriod is the subject's configured access-token validity in seconds (0 to use the
	// global default), resolved by the grant handler from the subject's access token sub-config.
	ValidityPeriod int64
	// AuthTime, when set, is the Unix time the subject authenticated, emitted as `auth_time` (RFC 9068).
	AuthTime int64
	// DPoPJkt, when set, sender-constrains the access token to the supplied JWK thumbprint.
	// The token receives a `cnf.jkt` claim and is issued with `token_type=DPoP`.
	DPoPJkt string
	// SourceIDP, when set, records the issuer of the external identity provider that authenticated the
	// subject (the jwt-bearer/ID-JAG grant, and token exchange of such a subject). It is emitted as the
	// `idp` claim so downstream consumers can distinguish a federated principal from a local one, and the
	// subject is never resolved to a local entity.
	SourceIDP string
	// TokenFamilyID, when set, is stamped as the `tfid` claim so the token can be revoked as part of
	// its authorization grant's family. It is constant across refresh rotation.
	TokenFamilyID string
	// ConsentID binds this grant to the consent record that authorized offline access.
	ConsentID string
	// SessionID, when set, is emitted as the sid claim naming the session backing this access token.
	SessionID string
	// SubjectEntityID is the resource ID of the entity Subject refers to, and SubjectCategory its
	// entity category. Grant handlers set them when an upstream layer already knows the answer (the
	// flow assertion for authorization_code), which spares the builder an entity read. Left empty the
	// builder resolves them itself, so a grant that does not set them still reports the subject.
	// Neither is emitted as a token claim; both are carried for observability.
	SubjectEntityID string
	SubjectCategory string
	// AuthorizationDetails, when set, is emitted as the RFC 9396 `authorization_details` claim.
	AuthorizationDetails json.RawMessage
	// SessionDeadline, when set, is the absolute deadline of the session the token is issued under. The token
	// expires no later than it.
	SessionDeadline time.Time
	// SubjectTokenExpiry, when set, is the exp of the access token this one is exchanged from. The token expires
	// no later than it.
	SubjectTokenExpiry time.Time
}

// RefreshTokenBuildContext contains all the information needed to build a refresh token.
type RefreshTokenBuildContext struct {
	ClientID             string
	Scopes               []string
	GrantType            string
	AccessTokenSubject   string
	AccessTokenAudiences []string
	AttributeCacheID     string
	OAuthApp             *providers.OAuthClient
	ClaimsRequest        *oauth2model.ClaimsRequest
	ClaimsLocales        string
	DPoPJkt              string
	ActorSub             string
	// TokenFamilyID, when set, is stamped as the `tfid` claim on the refresh token. It is copied
	// unchanged across rotation so every token of the grant shares one family id.
	TokenFamilyID string
	// SessionID, when set, is stamped as the `sid` claim on the refresh token and copied unchanged
	// across rotation.
	SessionID string
	// ConsentID is copied across refresh rotation so consent withdrawal revokes the whole grant.
	ConsentID string
	// OUID, when set, is the organization unit the grant was issued in, stamped on the refresh token and
	// copied unchanged across rotation.
	OUID string
	// AuthTime, when set, is the subject's auth_time, copied onto every access token minted on refresh.
	AuthTime int64
	// ExpiresAt, when set, is the Unix expiry the rotated token inherits from the token it replaces,
	// so a grant cannot outlive its original issuance window. Zero starts a fresh validity period,
	// which is what first issuance does.
	ExpiresAt int64
	// AuthorizationDetails, when set, is carried on the refresh token for the access tokens minted on refresh.
	AuthorizationDetails []providers.AuthorizationDetail
	// SubjectEntityID is the resource ID of the entity the token's subject refers to, when the grant
	// already knows it. Left empty the subject claim is used, which may be a mapped attribute that names
	// no entity. The builder checks the entity with the identity governance authority before issuing.
	SubjectEntityID string
	// SessionDeadline, when set, is the absolute deadline of the session the grant was issued under. The token,
	// rotated or not, expires no later than it.
	SessionDeadline time.Time
}

// IDJAGBuildContext contains all the information needed to build an ID-JAG (Identity Assertion
// Authorization Grant, draft-ietf-oauth-identity-assertion-authz-grant).
type IDJAGBuildContext struct {
	Subject  string
	Audience string
	ClientID string
	Scopes   []string
	// Resources holds the RFC 8707 resource parameter values, when present on the request. Embedded
	// in the ID-JAG's `resource` claim so the resource AS can process them on the jwt-bearer leg.
	Resources []string
	// UserAttributes holds the subject token's user attributes, which BuildIDJAG narrows to the
	// identity claims the ID-JAG carries.
	UserAttributes map[string]interface{}
	OAuthApp       *providers.OAuthClient
	// SessionDeadline, when set, is the absolute deadline of the session the subject ID token names. The ID-JAG
	// expires no later than it.
	SessionDeadline time.Time
}

// IDTokenBuildContext contains all the information needed to build an ID token (OIDC).
type IDTokenBuildContext struct {
	Subject        string
	Audience       string
	Scopes         []string
	UserAttributes map[string]interface{}
	AuthTime       int64
	OAuthApp       *providers.OAuthClient
	ClaimsRequest  *oauth2model.ClaimsRequest
	Nonce          string
	CompletedACR   string
	// SessionID, when set, is emitted as the `sid` claim naming the SSO session this authentication
	// belongs to. Empty when no session backs the grant, in which case the claim is omitted.
	SessionID string
	// ConsentID binds the ID token to the offline grant's consent decision when present.
	ConsentID string
	// SessionDeadline caps the ID token at the absolute deadline of the session it names.
	SessionDeadline time.Time
	// SubjectEntityID is the resource ID of the entity the token's subject refers to, when the grant
	// already knows it. Left empty the subject claim is used, which may be a mapped attribute that names
	// no entity. The builder checks the entity with the identity governance authority before issuing.
	SubjectEntityID string
}

const (
	// claimEvents is the logout token claim naming the event it carries (Back-Channel Logout §2.4).
	claimEvents = "events"
	// eventBackchannelLogout is the single member of the events claim, with an empty object value.
	eventBackchannelLogout = "http://schemas.openid.net/event/backchannel-logout"
	// claimSessionData is the device secret claim listing the SSO sessions it carries.
	claimSessionData = "session_data"
	// claimFlowIdentifier names, in a session_data entry, the flow the session belongs to, as the
	// per-flow session cookie name does.
	claimFlowIdentifier = "flow_identifier"
	// claimSessionHandle carries, in a session_data entry, the handle that resumes the session.
	claimSessionHandle = "session_handle"
)

// DeviceSecretClaims represents the validated claims of a device secret.
type DeviceSecretClaims struct {
	// Subject is the resource ID of the user the device secret was issued for.
	Subject     string
	SessionData []oauth2model.SessionData
}

// DeviceSecretBuildContext holds what a device secret is built from.
type DeviceSecretBuildContext struct {
	OAuthApp *providers.OAuthClient
	// SubjectID is the resource ID of the user, the same for every application whatever its token
	// subject maps to.
	SubjectID   string
	SessionData []oauth2model.SessionData
	// ValidityPeriod is how many seconds the device secret stays usable.
	ValidityPeriod int64
}

// LogoutTokenBuildContext holds what an OIDC Back-Channel Logout token is built from.
type LogoutTokenBuildContext struct {
	OAuthApp  *providers.OAuthClient
	SubjectID string
	SessionID string
}

// RefreshTokenClaims represents the validated claims from a refresh token.
type RefreshTokenClaims struct {
	Sub              string
	ClientID         string
	Audiences        []string
	GrantType        string
	Scopes           []string
	AttributeCacheID string
	Iat              int64
	ClaimsRequest    *oauth2model.ClaimsRequest
	ClaimsLocales    string
	DPoPJkt          string
	ActorSub         string
	// JTI is the refresh token's unique identifier, used for deny-list (revocation) enforcement.
	JTI string
	// Exp is the refresh token's expiry (exp claim); used to bound the deny-list entry when the token
	// is revoked on rotation.
	Exp int64
	// TokenFamilyID is the token family id (tfid) carried on the refresh token. It is copied onto the
	// tokens minted during rotation so the family stays intact, and used to revoke the whole family on
	// reuse. Empty for pre-rollout tokens.
	TokenFamilyID string
	// SessionID is the sid carried on the refresh token, copied onto the tokens minted during rotation.
	// Empty when the grant had no session or the token predates sid issuance.
	SessionID string
	// ConsentID identifies the consent record that authorized this offline grant.
	ConsentID string
	// OUID is the organization unit the grant was issued in, which scopes re-authorization on refresh.
	// Empty when none was known at issuance.
	OUID string
	// AuthTime is the Unix time the subject authenticated for the grant. Zero if unknown.
	AuthTime int64
	Claims   map[string]interface{}
	// AuthorizationDetails holds the granted authorization details carried on the refresh token.
	AuthorizationDetails []providers.AuthorizationDetail
}

// grantedTypeVersion identifies the type definition (ID and version) a refresh token's details were approved on.
type grantedTypeVersion struct {
	TypeID  string `json:"id"`
	Version int    `json:"version"`
}

// MappedAuthorization is server-resolved authorization context for a subject token's issuing
// connection, not claims from the token itself. Zero value when self-issued or unmapped.
type MappedAuthorization struct {
	// Targets are the resolved roles, groups, and permissions. Empty if unconfigured or unmatched, and
	// then an external token is granted no permission scopes.
	Targets []providers.AuthorizationTarget
}

// SubjectTokenClaims represents the validated claims from a subject token (for token exchange).
type SubjectTokenClaims struct {
	Sub            string
	Iss            string
	Aud            []string
	Scopes         []string
	UserAttributes map[string]interface{}
	NestedAct      map[string]interface{}
	// CnfJkt is the JWK thumbprint extracted from the subject token's cnf.jkt claim.
	// Empty when the subject token is not DPoP-bound.
	CnfJkt string
	// JTI is the subject token's unique identifier, populated only for self-issued tokens and used
	// for deny-list (revocation) enforcement. Empty for externally-issued subject tokens.
	JTI string
	// TokenFamilyID is the subject token's token family id (tfid), if any. Token exchange may inherit
	// it onto the exchanged token so the two share a revocation family.
	TokenFamilyID string
	// ConsentID is the consent record ID of an offline grant, when present.
	ConsentID string
	// SessionID is the sid of an auth assertion or ID token this server issued. Empty for any other token.
	SessionID string
	// AccessTokenExpiry is the exp of an access token this server issued, which a token exchanged from it may
	// not outlive. Zero for any other token.
	AccessTokenExpiry time.Time
	// AuthTime is the Unix time the subject authenticated, set only for a token or auth assertion this server issued.
	AuthTime int64
	// AttributeCacheID is the attribute cache entry (aci) a self-issued token references, which names
	// the token's subject when its sub is a mapped attribute rather than a resource ID. Empty for
	// externally-issued tokens.
	AttributeCacheID string
	// EntityID is the resource ID of the entity Sub refers to, set by the grant handler once it has
	// resolved Sub. Left empty the token builder resolves Sub itself.
	EntityID string
	// Authorization is server-resolved context, not a claim from the token itself — see
	// MappedAuthorization.
	Authorization MappedAuthorization
	// SourceIDP is the external identity provider whose identifier Sub is: the issuer of an external
	// token, or the idp claim of a self-issued access token. Empty when Sub is a subject of this
	// deployment.
	SourceIDP string
}

// IDJAGAssertionClaims represents the validated claims from an ID-JAG assertion presented on the
// jwt-bearer grant (draft-ietf-oauth-identity-assertion-authz-grant).
type IDJAGAssertionClaims struct {
	Sub    string
	Iss    string
	Scopes []string
	// Resources holds the RFC 8707 `resource` claim values carried by the assertion, when present.
	// Empty when the assertion carries no resource claim.
	Resources []string
	// JTI is the assertion's unique identifier, required by the draft. Enforced as single-use via
	// the JTI replay cache; a replayed assertion is rejected.
	JTI string
	// Authorization is server-resolved context, not a claim from the assertion itself — see
	// MappedAuthorization.
	Authorization MappedAuthorization
}

// AccessTokenClaims represents the validated claims from an access token.
type AccessTokenClaims struct {
	Sub       string
	Iss       string
	Aud       []string
	GrantType string
	Scopes    []string
	ClientID  string
	Claims    map[string]interface{}
}

// SessionBinding is the session and token family a grant's tokens carry.
type SessionBinding struct {
	SessionID     string
	TokenFamilyID string
}
