// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package providers provides constants for the providers module.
package providers

import (
	"errors"
	"slices"
)

// IDPType represents the type of an identity provider.
type IDPType string

const (
	// IDPTypeOAuth represents an OAuth2 identity provider.
	IDPTypeOAuth IDPType = "OAUTH"
	// IDPTypeOIDC represents an OIDC identity provider.
	IDPTypeOIDC IDPType = "OIDC"
	// IDPTypeGoogle represents a Google identity provider.
	IDPTypeGoogle IDPType = "GOOGLE"
	// IDPTypeGitHub represents a GitHub identity provider.
	IDPTypeGitHub IDPType = "GITHUB"
	// IDPTypeVCIssuer represents a verifiable credential issuer, trusted to issue credentials that wallets
	// present for sign-in.
	IDPTypeVCIssuer IDPType = "VC_ISSUER"
)

// SupportedIDPTypes lists all the supported identity provider types.
var SupportedIDPTypes = []IDPType{
	IDPTypeOAuth,
	IDPTypeOIDC,
	IDPTypeGoogle,
	IDPTypeGitHub,
	IDPTypeVCIssuer,
}

// FlowType defines the type of flow execution.
type FlowType string

const (
	// FlowTypeAuthentication represents a flow execution for user authentication.
	FlowTypeAuthentication FlowType = "AUTHENTICATION"
	// FlowTypeRegistration represents a flow execution for user registration.
	FlowTypeRegistration FlowType = "REGISTRATION"
	// FlowTypeUserOnboarding represents an admin-initiated user onboarding flow.
	FlowTypeUserOnboarding FlowType = "USER_ONBOARDING"
	// FlowTypeSelf represents a flow a signed-in user runs on their own account.
	FlowTypeSelf FlowType = "SELF"
	// FlowTypeAdminInitiated represents a flow an administrator starts for a user, which the user
	// finishes.
	FlowTypeAdminInitiated FlowType = "ADMIN_INITIATED"
	// FlowTypeRecovery represents a flow execution for account recovery (e.g., password reset).
	FlowTypeRecovery FlowType = "RECOVERY"
	// FlowTypeSignOut represents a flow execution for terminating an SSO session.
	FlowTypeSignOut FlowType = "SIGNOUT"
	// FlowTypeAdministration represents an administrator-designed operational flow.
	FlowTypeAdministration FlowType = "ADMINISTRATION"
	// FlowTypeInvitation represents a flow that brings a user into the caller's organization unit by invite.
	FlowTypeInvitation FlowType = "INVITATION"
	// FlowTypeSystem represents a flow a service runs in process, such as revoking what a change
	// invalidates. It is left out of ValidFlowTypes, so no API creates or starts one.
	FlowTypeSystem FlowType = "SYSTEM"
	// FlowTypeDeviceGrant represents a Device Authorization Grant flow.
	FlowTypeDeviceGrant FlowType = "DEVICE_GRANT"
	// FlowTypeCIBA represents a Client Initiated Backchannel Authentication flow.
	FlowTypeCIBA FlowType = "CIBA"
)

// ValidFlowTypes is the set of supported flow types.
var ValidFlowTypes = []FlowType{
	FlowTypeAuthentication,
	FlowTypeRegistration,
	FlowTypeUserOnboarding,
	FlowTypeSelf,
	FlowTypeAdminInitiated,
	FlowTypeRecovery,
	FlowTypeSignOut,
	FlowTypeAdministration,
	FlowTypeInvitation,
	FlowTypeDeviceGrant,
	FlowTypeCIBA,
}

// NodeVariant identifies a PROMPT node sub-type that activates a variant-specific code path.
type NodeVariant string

const (
	// NodeVariantLoginOptions identifies a PROMPT node that presents login method choices to the user.
	NodeVariantLoginOptions NodeVariant = "LOGIN_OPTIONS"
)

// String returns the string representation of the node variant.
func (nv NodeVariant) String() string {
	return string(nv)
}

// InterceptorMode represents the lifecycle point at which an interceptor executes.
type InterceptorMode string

// Interceptor mode constants.
const (
	InterceptorModePreRequest  InterceptorMode = "PRE_REQUEST"
	InterceptorModePreNode     InterceptorMode = "PRE_NODE"
	InterceptorModePostNode    InterceptorMode = "POST_NODE"
	InterceptorModePostRequest InterceptorMode = "POST_REQUEST"
)

// InterceptorScope determines which nodes a per-node interceptor applies to.
type InterceptorScope string

// Interceptor scope constants.
const (
	InterceptorScopeAll      InterceptorScope = "ALL"
	InterceptorScopeSelected InterceptorScope = "SELECTED"
)

// ValidInterceptorModes contains the set of valid interceptor modes for validation.
var ValidInterceptorModes = map[InterceptorMode]bool{
	InterceptorModePreRequest:  true,
	InterceptorModePreNode:     true,
	InterceptorModePostNode:    true,
	InterceptorModePostRequest: true,
}

// ValidInterceptorScopes contains the set of valid interceptor scopes for validation.
var ValidInterceptorScopes = map[InterceptorScope]bool{
	InterceptorScopeAll:      true,
	InterceptorScopeSelected: true,
}

// DesignResolveType represents the type of entity for design resolution.
type DesignResolveType string

// Design resolve type constants.
const (
	// DesignResolveTypeAPP represents the application type for design resolution.
	DesignResolveTypeAPP DesignResolveType = "APP"
	// DesignResolveTypeOU represents the organizational unit type for design resolution.
	DesignResolveTypeOU DesignResolveType = "OU"
)

// GrantType defines a type for OAuth2 grant types.
type GrantType string

const (
	// GrantTypeAuthorizationCode represents the authorization code grant type.
	GrantTypeAuthorizationCode GrantType = "authorization_code"
	// GrantTypeClientCredentials represents the client credentials grant type.
	GrantTypeClientCredentials GrantType = "client_credentials"
	// GrantTypeRefreshToken represents the refresh token grant type.
	GrantTypeRefreshToken GrantType = "refresh_token"
	// GrantTypeTokenExchange represents the token exchange grant type.
	GrantTypeTokenExchange GrantType = "urn:ietf:params:oauth:grant-type:token-exchange" //nolint:gosec
	// GrantTypeCIBA represents the OpenID Connect CIBA (Client-Initiated Backchannel Authentication) grant type.
	GrantTypeCIBA GrantType = "urn:openid:params:grant-type:ciba"
	// GrantTypeDeviceCode represents the OAuth 2.0 Device Authorization Grant grant type.
	GrantTypeDeviceCode GrantType = "urn:ietf:params:oauth:grant-type:device_code"
	// GrantTypeJWTBearer represents the JWT bearer grant type used to present an ID-JAG assertion
	// (draft-ietf-oauth-identity-assertion-authz-grant) issued by a trusted external IdP.
	GrantTypeJWTBearer GrantType = "urn:ietf:params:oauth:grant-type:jwt-bearer" //nolint:gosec
	// GrantTypePreAuthorizedCode represents the OpenID4VCI Pre-Authorized Code grant type, used by a
	// wallet to redeem the pre-authorized_code of an issuer-initiated credential offer.
	GrantTypePreAuthorizedCode GrantType = "urn:ietf:params:oauth:grant-type:pre-authorized_code" //nolint:gosec
)

// DefaultIDJAGValidityPeriod is the default validity period, in seconds, of an issued ID-JAG when the
// application does not configure one.
const DefaultIDJAGValidityPeriod int64 = 300

// ResponseType defines a type for OAuth2 response types.
type ResponseType string

const (
	// ResponseTypeCode represents the authorization code response type.
	ResponseTypeCode ResponseType = "code"
	// ResponseTypeIDToken represents the id token response type.
	ResponseTypeIDToken ResponseType = "id_token"
)

// TokenEndpointAuthMethod defines a type for token endpoint authentication methods.
type TokenEndpointAuthMethod string

const (
	// TokenEndpointAuthMethodClientSecretBasic represents the client secret basic authentication method.
	TokenEndpointAuthMethodClientSecretBasic TokenEndpointAuthMethod = "client_secret_basic"
	// TokenEndpointAuthMethodClientSecretPost represents the client secret post authentication method.
	TokenEndpointAuthMethodClientSecretPost TokenEndpointAuthMethod = "client_secret_post"
	// TokenEndpointAuthMethodPrivateKeyJWT represents the private key JWT authentication method.
	// #nosec G101 - This is not a hardcoded credential, but a constant representing an authentication method.
	TokenEndpointAuthMethodPrivateKeyJWT TokenEndpointAuthMethod = "private_key_jwt"
	// TokenEndpointAuthMethodNone represents no authentication method.
	TokenEndpointAuthMethodNone TokenEndpointAuthMethod = "none"
	// TokenEndpointAuthMethodAttestJWTClientAuth represents OAuth 2.0 Attestation-Based Client
	// Authentication: a wallet instance presents a client attestation from its wallet provider and a proof
	// of possession of the attested key.
	// #nosec G101 - This is not a hardcoded credential, but a constant representing an authentication method.
	TokenEndpointAuthMethodAttestJWTClientAuth TokenEndpointAuthMethod = "attest_jwt_client_auth"
)

// SupportedGrantTypes lists all the supported grant types.
var SupportedGrantTypes = []GrantType{
	GrantTypeAuthorizationCode,
	GrantTypeClientCredentials,
	GrantTypeRefreshToken,
	GrantTypeTokenExchange,
	GrantTypeCIBA,
	GrantTypeDeviceCode,
	GrantTypeJWTBearer,
	GrantTypePreAuthorizedCode,
}

// IsValid checks if the GrantType is valid.
func (gt GrantType) IsValid() bool {
	for _, valid := range SupportedGrantTypes {
		if gt == valid {
			return true
		}
	}
	return false
}

// refreshTokenIssuingGrantTypes lists the grant types that can issue a refresh token.
var refreshTokenIssuingGrantTypes = []GrantType{
	GrantTypeAuthorizationCode,
	GrantTypeCIBA,
	GrantTypeDeviceCode,
}

// IssuesRefreshToken reports whether this grant type can issue a refresh token.
func (gt GrantType) IssuesRefreshToken() bool {
	return slices.Contains(refreshTokenIssuingGrantTypes, gt)
}

// AnyIssuesRefreshToken reports whether any of the given grant types can issue a refresh token.
func AnyIssuesRefreshToken(grantTypes []string) bool {
	return slices.ContainsFunc(grantTypes, func(gt string) bool {
		return GrantType(gt).IssuesRefreshToken()
	})
}

// SupportedResponseTypes lists all the supported response types.
var SupportedResponseTypes = []ResponseType{
	ResponseTypeCode,
}

// IsValid checks if the ResponseType is valid.
func (rt ResponseType) IsValid() bool {
	for _, valid := range SupportedResponseTypes {
		if rt == valid {
			return true
		}
	}
	return false
}

// SupportedTokenEndpointAuthMethods lists all the supported token endpoint authentication methods.
var SupportedTokenEndpointAuthMethods = []TokenEndpointAuthMethod{
	TokenEndpointAuthMethodClientSecretBasic,
	TokenEndpointAuthMethodClientSecretPost,
	TokenEndpointAuthMethodPrivateKeyJWT,
	TokenEndpointAuthMethodNone,
	TokenEndpointAuthMethodAttestJWTClientAuth,
}

// IsValid checks if the TokenEndpointAuthMethod is valid.
func (tam TokenEndpointAuthMethod) IsValid() bool {
	for _, valid := range SupportedTokenEndpointAuthMethods {
		if tam == valid {
			return true
		}
	}
	return false
}

// EntityCategory represents the category of an entity (e.g., user, application, agent).
type EntityCategory string

const (
	// EntityCategoryUser represents a user entity.
	EntityCategoryUser EntityCategory = "user"
	// EntityCategoryApp represents an application entity.
	EntityCategoryApp EntityCategory = "app"
	// EntityCategoryAgent represents an agent entity.
	EntityCategoryAgent EntityCategory = "agent"
)

// String returns the string representation of the entity category.
func (ec EntityCategory) String() string {
	return string(ec)
}

// AnyAgentType is the allowed agent types entry that admits an agent of any agent type. It is valid
// only as the sole entry of the list.
const AnyAgentType = "*"

// AgentKind is the kind of an agent, fixed once the agent is created. The empty kind is an ordinary agent.
type AgentKind string

// AgentKindPersonalAssistant is the kind of a personal assistant agent: an agent owned by a user and acting
// only on that user's behalf.
const AgentKindPersonalAssistant AgentKind = "personal-assistant"

// IsValid reports whether the kind is a known one. The empty kind, an ordinary agent, is valid.
func (k AgentKind) IsValid() bool {
	return k == "" || k == AgentKindPersonalAssistant
}

// IDTokenResponseType is the response format of the ID token.
type IDTokenResponseType string

const (
	// IDTokenResponseTypeJWT is the standard signed JWT response type (default).
	IDTokenResponseTypeJWT IDTokenResponseType = "JWT"
	// IDTokenResponseTypeJWE is the encrypted JWT response type.
	IDTokenResponseTypeJWE IDTokenResponseType = "JWE"
	// IDTokenResponseTypeNESTEDJWT is the sign-then-encrypt (Nested JWT) response type.
	IDTokenResponseTypeNESTEDJWT IDTokenResponseType = "NESTED_JWT" //nolint:gosec // not a credential
)

// UserInfoResponseType is the response format of the UserInfo endpoint.
type UserInfoResponseType string

const (
	// UserInfoResponseTypeJSON is the JSON response type.
	UserInfoResponseTypeJSON UserInfoResponseType = "JSON"
	// UserInfoResponseTypeJWS is the JWS response type.
	UserInfoResponseTypeJWS UserInfoResponseType = "JWS"
	// UserInfoResponseTypeJWE is the JWE response type.
	UserInfoResponseTypeJWE UserInfoResponseType = "JWE"
	// UserInfoResponseTypeNESTEDJWT is the Nested JWT response type.
	UserInfoResponseTypeNESTEDJWT UserInfoResponseType = "NESTED_JWT"
)

// RawJWTAttributeKey is the AttributesResponse.Attributes key an authn provider uses to return
// an opaque JWT/JWE from its backing identity system in place of individual claims. When present,
// it is the only key in the map and its value is passed through as-is rather than treated as a claim.
const RawJWTAttributeKey = "_jwt"

// CertificateType represents the type of certificates in the system.
type CertificateType string

const (
	// CertificateTypeJWKS represents a JSON Web Key Set (JWKS) certificate.
	CertificateTypeJWKS CertificateType = "JWKS"
	// CertificateTypeJWKSURI represents a JWKS URI certificate.
	CertificateTypeJWKSURI CertificateType = "JWKS_URI"
)

// EntityState represents the lifecycle state of an entity.
type EntityState string

const (
	// EntityStateActive represents an active entity.
	EntityStateActive EntityState = "ACTIVE"

	// EntityStateSuspended represents an entity placed on an administrative security hold.
	EntityStateSuspended EntityState = "SUSPENDED"
)

// String returns the string representation of the entity state.
func (es EntityState) String() string {
	return string(es)
}

// AccessStatus is the status a management read reports for an entity. LOCKED is derived at read
// time from the stored unlock time, and EXPIRED from the entity's lifespan end; neither is stored.
type AccessStatus string

const (
	// AccessStatusActive means nothing is withheld.
	AccessStatusActive AccessStatus = "ACTIVE"

	// AccessStatusLocked means an automatic lock is live.
	AccessStatusLocked AccessStatus = "LOCKED"

	// AccessStatusSuspended means an administrator has suspended the entity. The record stays
	// writable.
	AccessStatusSuspended AccessStatus = "SUSPENDED"

	// AccessStatusExpired means the entity's lifespan has ended. Moving its end into the future
	// restores access.
	AccessStatusExpired AccessStatus = "EXPIRED"
)

// String returns the string representation of the access status.
func (as AccessStatus) String() string {
	return string(as)
}

// AccessHoldReason says what put an entity into the status it reports. Reported only on a
// management read, never on a refusal.
type AccessHoldReason string

const (
	// AccessHoldReasonFailedAttempts is an automatic lock formed by failed attempts. It lifts at
	// the reported expiry.
	AccessHoldReasonFailedAttempts AccessHoldReason = "FAILED_ATTEMPTS"

	// AccessHoldReasonSuspensionReleaseLock is the account-wide lock left when a suspension is
	// cleared. It reports as LOCKED with no expiry and does not lift on its own.
	AccessHoldReasonSuspensionReleaseLock AccessHoldReason = "SUSPENSION_RELEASE_LOCK"

	// AccessHoldReasonAdministrativeSuspension is a suspension an administrator placed.
	AccessHoldReasonAdministrativeSuspension AccessHoldReason = "ADMINISTRATIVE_SUSPENSION"

	// AccessHoldReasonLifespanEnded is a lifespan that has reached its end.
	AccessHoldReasonLifespanEnded AccessHoldReason = "LIFESPAN_ENDED"

	// AccessHoldReasonOwnerSuspension is a suspension the owner of the identity placed, such as the owner of a
	// personal agent.
	AccessHoldReasonOwnerSuspension AccessHoldReason = "OWNER_SUSPENSION"

	// AccessHoldReasonCascadedSuspension is a suspension carried from the identity it depends on, such as a personal
	// agent suspended together with its owner.
	AccessHoldReasonCascadedSuspension AccessHoldReason = "CASCADED_SUSPENSION"
)

// SuspensionAppliedBy says who placed a suspension.
type SuspensionAppliedBy string

const (
	// SuspensionAppliedByOrganization is a suspension an administrator of the organization placed.
	SuspensionAppliedByOrganization SuspensionAppliedBy = "organization"

	// SuspensionAppliedByOwner is a suspension the owner of the identity placed.
	SuspensionAppliedByOwner SuspensionAppliedBy = "owner"

	// SuspensionAppliedByCascade is a suspension carried from the identity it depends on, such as its owner's.
	SuspensionAppliedByCascade SuspensionAppliedBy = "cascade"
)

// String returns the string representation of the hold reason.
func (r AccessHoldReason) String() string {
	return string(r)
}

// AccessPlane is the point at which access is checked. The caller names the plane and the
// governance service decides which holds apply there.
type AccessPlane string

const (
	// AccessPlaneAuthentication is right after an authentication method verifies its input. It is
	// the only plane scoped to an authentication method. An authentication hold applies here and at
	// dispatch only.
	AccessPlaneAuthentication AccessPlane = "authentication"

	// AccessPlaneDispatch is before a challenge (a one-time password, a magic link, a passkey
	// request) is sent. Sending a challenge never counts as a failure.
	AccessPlaneDispatch AccessPlane = "dispatch"

	// AccessPlaneRecovery is self-service recovery. A suspension applies here. An automatic lock
	// gives way, since recovery is how a locked account is released, except for a method whose
	// secret can be guessed, such as a password.
	AccessPlaneRecovery AccessPlane = "recovery"

	// AccessPlaneVerification is a contact attribute being verified. A suspension applies here. An
	// automatic lock neither holds nor counts.
	AccessPlaneVerification AccessPlane = "verification"

	// AccessPlaneSession is a subject being resolved at the grant, from a session or a flow.
	AccessPlaneSession AccessPlane = "session"

	// AccessPlaneIssuance is the refresh grant issuing tokens from an existing grant.
	AccessPlaneIssuance AccessPlane = "issuance"

	// AccessPlaneApplication is an application being resolved at runtime.
	AccessPlaneApplication AccessPlane = "application"
)

// AuthenticationMethod names the authentication method an access check applies to. An empty method checks
// the identity without naming a method.
type AuthenticationMethod string

const (
	// AuthenticationMethodCredential covers password, PIN, secret answer and other values verified in one
	// credential check.
	AuthenticationMethodCredential AuthenticationMethod = "credential"

	// AuthenticationMethodOTP is the one-time-password method.
	AuthenticationMethodOTP AuthenticationMethod = "otp"

	// AuthenticationMethodPasskey is the passkey method.
	AuthenticationMethodPasskey AuthenticationMethod = "passkey"

	// AuthenticationMethodTOTP is the authenticator app (TOTP) method.
	AuthenticationMethodTOTP AuthenticationMethod = "totp"

	// AuthenticationMethodFederated is the external identity provider.
	AuthenticationMethodFederated AuthenticationMethod = "federated"

	// AuthenticationMethodMagicLink is the magic-link method.
	AuthenticationMethodMagicLink AuthenticationMethod = "magiclink"

	// AuthenticationMethodOpenID4VP is the verifiable-presentation method.
	AuthenticationMethodOpenID4VP AuthenticationMethod = "openid4vp"

	// AuthenticationMethodSystemCredential covers clientSecret and flowSecret.
	AuthenticationMethodSystemCredential AuthenticationMethod = "system_credential" // #nosec G101 -- not a secret
)

// AccessRefusalReason is the hold a refusal states. It never names the locked method or the
// time left.
type AccessRefusalReason string

const (
	// AccessRefusalReasonLocked says the account is locked, by failed attempts or by a lifted
	// suspension.
	AccessRefusalReasonLocked AccessRefusalReason = "locked"

	// AccessRefusalReasonSuspended says an administrator has suspended the account.
	AccessRefusalReasonSuspended AccessRefusalReason = "suspended"

	// AccessRefusalReasonExpired says the account's lifespan has ended. It never states when.
	AccessRefusalReasonExpired AccessRefusalReason = "expired"
)

// VerificationChannel is the channel a verification challenge for a contact attribute is sent on.
type VerificationChannel string

const (
	// VerificationChannelEmail sends the challenge to an email address.
	VerificationChannelEmail VerificationChannel = "email"

	// VerificationChannelSMS sends the challenge to a mobile number.
	VerificationChannelSMS VerificationChannel = "sms"
)

// ConsentStatus defines the possible statuses for a consent record.
type ConsentStatus string

const (
	// ConsentStatusCreated indicates that the consent record has been created, but not yet active.
	ConsentStatusCreated ConsentStatus = "CREATED"
	// ConsentStatusActive indicates that the consent is active and valid.
	ConsentStatusActive ConsentStatus = "ACTIVE"
	// ConsentStatusRejected indicates that the consent has been rejected by the user.
	ConsentStatusRejected ConsentStatus = "REJECTED"
	// ConsentStatusRevoked indicates that the consent has been revoked by the user or admin.
	ConsentStatusRevoked ConsentStatus = "REVOKED"
	// ConsentStatusExpired indicates that the consent has expired after its validity time.
	ConsentStatusExpired ConsentStatus = "EXPIRED"
)

// ConsentType defines the possible types for a consent record.
type ConsentType string

const (
	// ConsentTypeAuthentication represents a consent record related to authentication flows.
	ConsentTypeAuthentication ConsentType = "AUTHENTICATION"
)

// ConsentDecisionReason defines the possible reasons a consent decision was submitted.
type ConsentDecisionReason string

const (
	// ConsentDecisionReasonTimeout marks decisions submitted because the consent prompt expired
	// rather than because the user chose anything.
	ConsentDecisionReasonTimeout ConsentDecisionReason = "timeout"
	// ConsentDecisionReasonUserDenied marks decisions submitted because the user denied the prompt.
	ConsentDecisionReasonUserDenied ConsentDecisionReason = "user_denied"
)

// Namespace represents the consent namespace to scope consent elements and purposes.
type Namespace string

const (
	// NamespaceAttribute represents the attribute consent namespace.
	// Used for managing consent over user attributes (e.g. email, mobile).
	NamespaceAttribute Namespace = "attribute"
	// NamespacePermission represents the permission consent namespace.
	// Used for managing consent over resource action permissions (e.g. booking:reservations:read).
	NamespacePermission Namespace = "permission"
	// NamespaceAuthorizationDetail represents the RFC 9396 authorization detail consent namespace.
	// Used for managing consent over individual authorization details (e.g. one payment).
	NamespaceAuthorizationDetail Namespace = "authorization_detail"
)

// ConsentAuthorizationStatus defines the possible statuses for a consent authorization record.
type ConsentAuthorizationStatus string

const (
	// AuthorizationStatusCreated indicates that the authorization record has been created,
	// but not yet approved or rejected.
	AuthorizationStatusCreated ConsentAuthorizationStatus = "CREATED"
	// AuthorizationStatusApproved indicates that the authorization record has been approved by the user.
	AuthorizationStatusApproved ConsentAuthorizationStatus = "APPROVED"
	// AuthorizationStatusRejected indicates that the authorization record has been rejected by the user.
	AuthorizationStatusRejected ConsentAuthorizationStatus = "REJECTED"
)

// ConsentAuthorizationType defines the possible types for a consent authorization record.
type ConsentAuthorizationType string

const (
	// AuthorizationTypeAuthorization represents a standard user authorization action for a consent.
	AuthorizationTypeAuthorization ConsentAuthorizationType = "AUTHORIZATION"
	// AuthorizationTypeReAuthorization represents a re-authorization action for a consent.
	AuthorizationTypeReAuthorization ConsentAuthorizationType = "RE_AUTHORIZATION"
)

// TODO: Define a go type for InputType when formalizing input types

// InputType constants define known input types used in flow definitions.
const (
	// InputTypeText represents a text input type.
	InputTypeText = "TEXT_INPUT"
	// InputTypeEmail represents an email input type.
	InputTypeEmail = "EMAIL_INPUT"
	// InputTypePassword represents a password credential input type.
	InputTypePassword = "PASSWORD_INPUT"
	// InputTypeOTP represents a one-time password input type.
	InputTypeOTP = "OTP_INPUT"
	// InputTypePhone represents a phone number input type.
	InputTypePhone = "PHONE_INPUT"
	// InputTypeConsent represents a consent decisions input type.
	InputTypeConsent = "CONSENT_INPUT"
	// InputTypeHidden represents a hidden input type.
	InputTypeHidden = "HIDDEN"
	// InputTypeSelect represents a select (dropdown) input type.
	InputTypeSelect = "SELECT"
	// InputTypeOUSelect represents an organization unit selection input type.
	InputTypeOUSelect = "OU_SELECT"
	// InputTypeUserSelect represents a user selection input type. As with OU_SELECT the client
	// sources the candidates, and the value submitted is a user identifier.
	InputTypeUserSelect = "USER_SELECT"
	// InputTypeAuthFlowSelect represents an authentication flow selection input type. As with
	// USER_SELECT the client sources the candidates, offers only authentication flows, and the value
	// submitted is a flow identifier.
	InputTypeAuthFlowSelect = "AUTH_FLOW_SELECT"
	// InputTypeUserTypeSelect represents a user type selection input type. As with USER_SELECT the
	// client sources the candidates, and the value submitted is a user type handle.
	InputTypeUserTypeSelect = "USER_TYPE_SELECT"
	// InputTypeRoleSelect represents a role selection input type. The server supplies the candidates as role
	// identifiers, and the value submitted is one or more of them, separated by spaces.
	InputTypeRoleSelect = "ROLE_SELECT"
	// InputTypeNumber represents a numeric input type.
	InputTypeNumber = "NUMBER_INPUT"
	// InputTypeDate represents a date input type.
	InputTypeDate = "DATE_INPUT"
	// InputTypeDateTime represents a date and time input type.
	InputTypeDateTime = "DATE_TIME_INPUT"
	// InputTypeBoolean represents a boolean (checkbox) input type.
	InputTypeBoolean = "BOOLEAN_INPUT"
	// InputTypeConnectionSelect is the type of a flow variable whose value is the identifier of a connection. It is
	// not an input a prompt can ask for.
	InputTypeConnectionSelect = "CONNECTION_SELECT"

	// TODO: Add support for other sensitive input types:
	// - Passkey credential fields (credentialId, clientDataJSON, authenticatorData, signature, userHandle)
	// - OAuth/OIDC authorization codes
	// - OIDC nonce
	// - Invite tokens
)

// ValidInputTypes is the set of valid input type strings.
var ValidInputTypes = map[string]bool{
	InputTypeText:           true,
	InputTypeEmail:          true,
	InputTypePassword:       true,
	InputTypeOTP:            true,
	InputTypePhone:          true,
	InputTypeConsent:        true,
	InputTypeHidden:         true,
	InputTypeSelect:         true,
	InputTypeOUSelect:       true,
	InputTypeUserSelect:     true,
	InputTypeAuthFlowSelect: true,
	InputTypeUserTypeSelect: true,
	InputTypeRoleSelect:     true,
	InputTypeNumber:         true,
	InputTypeDate:           true,
	InputTypeDateTime:       true,
	InputTypeBoolean:        true,
}

// ExecutorType defines the type of an executor in the flow execution.
type ExecutorType string

const (
	// ExecutorTypeAuthentication represents an executor that performs authentication.
	ExecutorTypeAuthentication ExecutorType = "AUTHENTICATION"
	// ExecutorTypeRegistration represents an executor that handles user registration/provisioning.
	ExecutorTypeRegistration ExecutorType = "REGISTRATION"
	// ExecutorTypeUtility represents a utility executor for common operations.
	ExecutorTypeUtility ExecutorType = "UTILITY"
)

// ExecutorStatus defines the status of an executor in the flow execution.
type ExecutorStatus string

const (
	// ExecComplete indicates that the executor has completed its execution successfully.
	ExecComplete ExecutorStatus = "COMPLETE"
	// ExecUserInputRequired indicates that the executor requires user input to proceed.
	ExecUserInputRequired ExecutorStatus = "USER_INPUT_REQUIRED"
	// ExecExternalRedirection indicates that the executor is redirecting to an external URL.
	ExecExternalRedirection ExecutorStatus = "EXTERNAL_REDIRECTION"
	// ExecFailure indicates that the executor has failed during its execution.
	ExecFailure ExecutorStatus = "FAILURE"
	// ExecRetry indicates that the executor is retrying its execution.
	ExecRetry ExecutorStatus = "RETRY"
)

// ValidationType identifies the constraint type of a ValidationRule.
type ValidationType string

// Validation rule types.
const (
	// ValidationTypeRegex matches the submitted value against a regex pattern.
	ValidationTypeRegex ValidationType = "regex"
	// ValidationTypeMinLength enforces a minimum string length on the submitted value.
	ValidationTypeMinLength ValidationType = "minLength"
	// ValidationTypeMaxLength enforces a maximum string length on the submitted value.
	ValidationTypeMaxLength ValidationType = "maxLength"
)

// Default i18n fallback message keys returned in fieldErrors when a validation
// rule does not specify a message.
const (
	DefaultValidationMessageRegex     = "validation.pattern.invalid"
	DefaultValidationMessageMinLength = "validation.minLength.invalid"
	DefaultValidationMessageMaxLength = "validation.maxLength.invalid"
)

// InboundAuthType identifies the kind of inbound authentication configured for an entity.
type InboundAuthType string

const (
	// OAuthInboundAuthType is the OAuth 2.0 inbound authentication type.
	OAuthInboundAuthType InboundAuthType = "oauth2"
)

// FlowStatus defines the status of a flow execution.
type FlowStatus string

const (
	// FlowStatusComplete indicates that the flow execution is complete.
	FlowStatusComplete FlowStatus = "COMPLETE"
	// FlowStatusIncomplete indicates that the flow execution is incomplete.
	FlowStatusIncomplete FlowStatus = "INCOMPLETE"
	// FlowStatusError indicates that there was an error during the flow execution.
	FlowStatusError FlowStatus = "ERROR"
)

// ValidValidationRuleTypes is the set of valid validation rule type strings.
var ValidValidationRuleTypes = map[string]bool{
	string(ValidationTypeRegex):     true,
	string(ValidationTypeMinLength): true,
	string(ValidationTypeMaxLength): true,
}

// EventType is a type alias for event type strings.
// This allows for type-safe event type constants while keeping the Event struct generic.
type EventType string

// Common status values (use these for consistency, but not enforced)
const (
	StatusSuccess    = "success"
	StatusFailure    = "failure"
	StatusInProgress = "in_progress"
	StatusPending    = "pending"
)

// RuntimeStoreNamespace identifies the category of data stored in the runtime store.
type RuntimeStoreNamespace string

// Namespace constants for the runtime store. All namespaces follow the <category>:<type> format.
const (
	NamespaceAttributeCache RuntimeStoreNamespace = "attribute:cache"
	NamespaceFlow           RuntimeStoreNamespace = "flow:state"
	NamespaceAuthzCode      RuntimeStoreNamespace = "authz:code"
	NamespaceAuthzReq       RuntimeStoreNamespace = "authz:req"
	NamespaceLogoutReq      RuntimeStoreNamespace = "logout:req"
	NamespacePAR            RuntimeStoreNamespace = "par:req"
	NamespaceCIBA           RuntimeStoreNamespace = "ciba:req"
	NamespaceDeviceAuth     RuntimeStoreNamespace = "device:req"
	NamespaceJTI            RuntimeStoreNamespace = "jti:token"
	NamespaceDPoPNonce      RuntimeStoreNamespace = "dpop:nonce"
	NamespaceVCINonce       RuntimeStoreNamespace = "vci:nonce"
	NamespaceVCIOffer       RuntimeStoreNamespace = "vci:offer"
	NamespaceVCIPreAuthCode RuntimeStoreNamespace = "vci:preauth"
	NamespaceVPState        RuntimeStoreNamespace = "vp:state"
	NamespaceWebAuthn       RuntimeStoreNamespace = "webauthn:session"
	NamespaceTOTPEnrollment RuntimeStoreNamespace = "totp:enroll"
)

// Error constants
var (
	// ErrRuntimeStoreKeyNotFound to identify key not found error in the runtime store providers
	ErrRuntimeStoreKeyNotFound = errors.New("RuntimeStore key not found")
)

// Runtime crypto provider errors
var (
	// ErrKeyNotFound indicates that no key managed by the provider matches the
	// requested identifier.
	ErrKeyNotFound = errors.New("RuntimeCryptoProvider: no key found matching the requested identifier")

	// ErrUnsupportedAlgorithm indicates the requested signature algorithm is not
	// supported by the provider or is incompatible with the resolved key.
	ErrUnsupportedAlgorithm = errors.New("RuntimeCryptoProvider: unsupported signature algorithm")
)

// Runtime crypto provider Encrypt/Decrypt param map keys. These identify the algorithm-specific
// inputs a caller may pass via the params map (e.g. ECDH-ES key establishment).
const (
	// ParamContentEncryptionAlgorithm is the content encryption algorithm identifier (e.g. "A128GCM"),
	// used to size the CEK for RSA-OAEP, RSA-OAEP-256, and ECDH-ES variants. Value type: string.
	ParamContentEncryptionAlgorithm = "contentEncryptionAlgorithm"

	// ParamKeyEncryptionAlgorithm
	ParamKeyEncryptionAlgorithm = "contentKeyAlgorithm"

	// ParamEPK is the ECDH-ES ephemeral public key. Required for ECDH-ES decrypt; populated by the
	// provider on ECDH-ES encrypt. Value type: crypto.PublicKey.
	ParamEPK = "epk"

	// ParamAPU is the raw (already base64url-decoded) ECDH-ES apu header value. Value type: []byte.
	ParamAPU = "apu"

	// ParamAPV is the raw (already base64url-decoded) ECDH-ES apv header value. Value type: []byte.
	ParamAPV = "apv"
)
