// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package providers provides interfaces for the providers module.
package providers

import (
	"context"
	"encoding/json"
	"time"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// DeviceCodeVerifier verifies a Device Grant user code and returns its trusted request context.
type DeviceCodeVerifier interface {
	VerifyUserCode(ctx context.Context, applicationID, userCode string) (*DeviceVerificationResult, error)
}

// AuthnProviderManager defines the interface for the authentication provider manager.
type AuthnProviderManager interface {
	InitiateAuthentication(ctx context.Context, credentialType string, initData any,
		metadata *AuthnMetadata) (any, *common.ServiceError)
	AuthenticateUser(ctx context.Context, identifiers, credentials map[string]interface{},
		requestedAttributes *RequestedAttributes,
		metadata *AuthnMetadata,
		authUser AuthUser) (AuthUser, AuthenticatedClaims, *common.ServiceError)
	InitiateEnrollment(ctx context.Context, credentialType string, initData any,
		metadata *AuthnMetadata) (any, *common.ServiceError)
	Enroll(ctx context.Context, identifiers, credentials map[string]interface{},
		requestedAttributes *RequestedAttributes,
		metadata *AuthnMetadata,
		authUser AuthUser) (AuthUser, AuthenticatedClaims, *common.ServiceError)
	GetEntityReference(ctx context.Context, authUser AuthUser) (
		AuthUser, *EntityReference, *common.ServiceError)
	// ResolveLinkCandidates returns the entities the AuthUser's pending identity matches on its
	// account-linking attributes, or nil when nothing matches.
	ResolveLinkCandidates(ctx context.Context, authUser AuthUser) (
		*LinkCandidates, *common.ServiceError)
	GetUserAvailableAttributes(ctx context.Context,
		authUser AuthUser) (*AttributesResponse, *common.ServiceError)
	GetUserAttributes(ctx context.Context,
		requestedAttributes *RequestedAttributes,
		metadata *GetAttributesMetadata,
		authUser AuthUser) (AuthUser, *AttributesResponse, *common.ServiceError)
	// LinkAccount records a linked account against the user the AuthUser names, on the provider
	// that authenticated that user.
	LinkAccount(ctx context.Context, authUser AuthUser,
		idpID, sub string) *common.ServiceError
}

// AuthnProviderInterface defines the interface for authentication providers.
type AuthnProviderInterface interface {
	InitiateAuthentication(ctx context.Context, credentialType string, initData any,
		metadata *AuthnMetadata) (any, *common.ServiceError)
	Authenticate(ctx context.Context, identifiers, credentials map[string]interface{},
		metadata *AuthnMetadata) (*AuthnResult, *common.ServiceError)
	GetEntityReference(ctx context.Context, entityReferenceToken any) (*EntityReference,
		*common.ServiceError)
	GetAttributes(ctx context.Context, attributeToken any, consentedAttributes *RequestedAttributes,
		metadata *GetAttributesMetadata) (
		*AttributesResponse, *common.ServiceError)
	InitiateEnrollment(ctx context.Context, credentialType string, initData any,
		metadata *AuthnMetadata) (any, *common.ServiceError)
	Enroll(ctx context.Context, identifiers, credentials map[string]interface{},
		metadata *AuthnMetadata) (*AuthnResult, *common.ServiceError)
	// StoreAccountLink records that the referenced entity authenticates as the given subject at the
	// given connection. The token is this provider's entity reference token, or {"userID": "<entity id>"}
	// once the entity is resolved. A provider that does not store links returns ErrorCodeNotImplemented.
	StoreAccountLink(ctx context.Context, entityReferenceToken any,
		idpID, sub string) *common.ServiceError
	// SearchEntityReferences returns every entity an attribute lookup matches. A provider that cannot
	// list the matches returns ErrorCodeNotImplemented.
	SearchEntityReferences(ctx context.Context, filters map[string]interface{}) (
		[]EntityReference, *common.ServiceError)
}

// ActorProvider resolves inbound actors and exposes their OAuth and membership data.
type ActorProvider interface {
	GetOAuthClientByClientID(
		ctx context.Context, clientID string,
	) (*OAuthClient, *common.ServiceError)
	// GetOAuthClientByID returns the runtime OAuth client of the application or agent with the given
	// entity id, so a caller that knows only the application can address its OAuth configuration. A
	// missing client is a nil client with no error, as in GetOAuthClientByClientID.
	GetOAuthClientByID(
		ctx context.Context, id string,
	) (*OAuthClient, *common.ServiceError)
	GetOAuthProfileByID(
		ctx context.Context, id string,
	) (*OAuthProfile, *common.ServiceError)
	GetInboundClientByID(
		ctx context.Context, id string,
	) (*InboundClient, *common.ServiceError)
	IsOAuthClientAccessibleFromOU(ctx context.Context, client *OAuthClient, ouID string) (bool, *common.ServiceError)
	AuthenticateActor(
		ctx context.Context, identifiers, credentials map[string]interface{},
	) *common.ServiceError
	GetActor(ctx context.Context, actorID string) (*Entity, *common.ServiceError)
	GetActorGroups(ctx context.Context, actorID string) ([]EntityGroup, *common.ServiceError)
	GetActorRoles(ctx context.Context, actorID string, groupIDs []string) ([]string, *common.ServiceError)
	GetTransitiveGroupAncestors(ctx context.Context, groupID string) ([]string, *common.ServiceError)
}

// AgentMgtProvider provisions agents and resets their credentials on behalf of runtime capabilities. The rules and
// semantics of an agent remain owned by the agent management service; this exposes only what the runtime needs.
type AgentMgtProvider interface {
	// CreateAgent provisions the supplied agent through the agent management service, which applies
	// its OAuth defaults and validates the agent. Agent.Delegated selects the grant types the agent
	// is given and allowed.
	//
	// The returned agent carries the generated identifier and, on InboundAuthConfig, the generated
	// client credentials. Fields the agent service does not echo come back zero, so the result is
	// not a full round-trip. Owner falls back to the authenticated caller when nil.
	CreateAgent(ctx context.Context, agent *Agent) (*Agent, *common.ServiceError)
	// UpdateAgentCredentials sets schema-defined credentials, such as a password, for an existing agent, as an
	// administrator does. Errors from the agent service are returned unchanged.
	UpdateAgentCredentials(ctx context.Context, agentID string, credentials json.RawMessage) *common.ServiceError
	// ValidateRemoveAgentCredential checks whether the caller may invalidate the agent's credential of
	// credentialType, changing nothing, and returns the agent's owner and their email address, where the reset
	// link goes, and the agent's name. An agent whose owner has no such address, whose external
	// owner has not verified it, or whose local owner is suspended or expired, is refused. Errors from the agent
	// service are returned unchanged.
	ValidateRemoveAgentCredential(ctx context.Context, agentID, credentialType string) (AgentCredentialReset,
		*common.ServiceError)
	// RemoveAgentCredential removes the agent's credential of credentialType, so its value no longer
	// authenticates, and returns a marker of the removal for IsAgentCredentialResetCurrent. Errors from the
	// agent service are returned unchanged.
	RemoveAgentCredential(ctx context.Context, agentID, credentialType string) (string, *common.ServiceError)
	// IsAgentCredentialResetCurrent reports whether the reset the removal that returned marker started can still
	// be completed: no credential change was written to the agent since, its owner is still ownerID, who received
	// the link, an external owner is still verified, and a local owner is not suspended or expired. Errors from
	// the agent service are returned unchanged.
	IsAgentCredentialResetCurrent(ctx context.Context, agentID, marker, ownerID string) (bool,
		*common.ServiceError)
}

// UserMgtProvider provisions users on behalf of runtime capabilities. The rules and semantics of a
// user remain owned by the user management service; this exposes only what the runtime needs.
type UserMgtProvider interface {
	// CreateUser provisions a user and returns it with its generated ID. Errors from the user
	// service are returned unchanged so callers can distinguish the actual failure.
	CreateUser(ctx context.Context, user *User) (*User, *common.ServiceError)
	// UpdateUserCredentials sets schema-defined credentials, such as a password, for an existing user.
	// Errors from the user service are returned unchanged.
	UpdateUserCredentials(ctx context.Context, userID string, credentials json.RawMessage) *common.ServiceError
	// ValidateRemoveUserCredential checks whether the caller may invalidate the user's credential of
	// credentialType, changing nothing. Errors from the user service are returned unchanged.
	ValidateRemoveUserCredential(ctx context.Context, userID, credentialType string) *common.ServiceError
	// RemoveUserCredential removes the user's credential of credentialType, so its value no longer
	// authenticates, and returns a marker of the removal for IsUserCredentialUnchangedSince. Errors from the
	// user service are returned unchanged.
	RemoveUserCredential(ctx context.Context, userID, credentialType string) (string, *common.ServiceError)
	// IsUserCredentialUnchangedSince reports whether no credential change was written to the user since the
	// removal that returned marker, so the reset it started can still be completed. Errors from the user
	// service are returned unchanged.
	IsUserCredentialUnchangedSince(ctx context.Context, userID, marker string) (bool, *common.ServiceError)
}

// PermissionProvider resolves the permissions an entity holds.
type PermissionProvider interface {
	// GetEntityPermissions returns the permissions the entity holds now, directly and through its
	// groups, keyed by resource server ID.
	GetEntityPermissions(ctx context.Context, entityID string) (map[string][]string, error)
}

// I18nProvider defines the interface for the i18n provider.
type I18nProvider interface {
	ResolveTranslations(
		ctx context.Context,
		language string,
		namespace string,
	) (*LanguageTranslationsResponse, *common.ServiceError)
	ListLanguages(ctx context.Context) ([]string, *common.ServiceError)
}

// DesignProvider defines the interface for the design resolve service.
type DesignProvider interface {
	ResolveDesign(
		ctx context.Context, resolveType DesignResolveType, id string,
	) (*DesignResponse, *common.ServiceError)
}

// OrganizationUnitProvider defines the interface for the organization unit provider.
type OrganizationUnitProvider interface {
	GetOrganizationUnit(ctx context.Context, id string) (OrganizationUnit, *common.ServiceError)
	CreateOrganizationUnit(
		ctx context.Context, request OrganizationUnitRequestWithID,
	) (OrganizationUnit, *common.ServiceError)
	IsParent(ctx context.Context, parentID, childID string) (bool, *common.ServiceError)
	IsOrganizationUnitExists(ctx context.Context, id string) (bool, *common.ServiceError)
	GetOrganizationUnitChildren(
		ctx context.Context, id string, limit, offset int, f *common.FilterGroup,
	) (*OrganizationUnitListResponse, *common.ServiceError)
	// GetEligibleOUs returns the organization units the signed-in user of the sign-in on the context may sign in
	// to, kept where its application is usable. Without a signed-in user it returns a client error, never a list.
	GetEligibleOUs(ctx context.Context) ([]string, *common.ServiceError)
	// IsEligibleOU reports whether the sign-in on the context may land in the organization unit: one its
	// signed-in user is eligible for, or, before sign-in, one its application is usable from.
	IsEligibleOU(ctx context.Context, ouID string) (bool, *common.ServiceError)
	// IsApplicationShared reports whether the application of the sign-in on the context is shared.
	IsApplicationShared(ctx context.Context) (bool, *common.ServiceError)
}

// OrganizationUnitDeleter is an optional capability of an OrganizationUnitProvider that can delete organization
// units. Without it, an organization unit a failed flow created is kept.
type OrganizationUnitDeleter interface {
	// DeleteOrganizationUnit deletes the organization unit with the given ID, and refuses one that other
	// resources still depend on.
	DeleteOrganizationUnit(ctx context.Context, id string) *common.ServiceError
}

// FlowProvider defines the flow management operations required for flow execution.
type FlowProvider interface {
	GetFlowByHandle(ctx context.Context, handle string, flowType FlowType) (
		*CompleteFlowDefinition, *common.ServiceError)
	GetFlow(ctx context.Context, flowID string) (*CompleteFlowDefinition, *common.ServiceError)
	// GetSystemFlow returns the system flow with the given handle. A provider that serves no system
	// flows returns a not-found error.
	GetSystemFlow(ctx context.Context, handle string) (*CompleteFlowDefinition, *common.ServiceError)
}

// AttributeVerificationProvider pins a contact attribute before a challenge and records it as verified
// after the challenge is passed. It makes no scope or access check; the caller makes both.
type AttributeVerificationProvider interface {
	// PrepareAttributeVerification pins the requested contact without writing. A pin for an entity
	// pending creation names no subject until the contact is recorded.
	PrepareAttributeVerification(ctx context.Context, request AttributeVerificationRequest) (
		*AttributeVerificationPin, *common.ServiceError)
	// RecordAttributeVerification records the pinned contact as verified if it is still current.
	RecordAttributeVerification(ctx context.Context, pin AttributeVerificationPin) *common.ServiceError
}

// ResourceServerProvider defines the interface for the resource provider.
type ResourceServerProvider interface {
	GetResourceServerByIdentifier(
		ctx context.Context, identifier string,
	) (*ResourceServer, *common.ServiceError)
	GetResourceServer(
		ctx context.Context, id string,
	) (*ResourceServer, *common.ServiceError)
	ValidatePermissions(
		ctx context.Context, resourceServerID string, permissions []string,
	) ([]string, *common.ServiceError)
}

// IDPProvider defines the interface for the identity provider provider.
type IDPProvider interface {
	GetIdentityProvidersByProperty(ctx context.Context, propertyKey,
		propertyValue string) ([]IDPDTO, *common.ServiceError)
	GetIdentityProvider(ctx context.Context, idpID string) (*IDPDTO, *common.ServiceError)
	// ResolveDirectAuthorizationTargets resolves the connection's direct authorization mappings against
	// claims. The first slice holds the resolved targets, which grant access. The second holds the
	// targets a mapped name matched ambiguously, which must never grant access.
	ResolveDirectAuthorizationTargets(
		ctx context.Context, idp *IDPDTO, claims map[string]interface{},
	) ([]AuthorizationTarget, []AuthorizationTarget, *common.ServiceError)
}

// ConsentProvider provides functionality to resolve consent requirements and
// record user consent decisions during runtime authentication flows.
type ConsentProvider interface {
	// ResolveConsent checks whether the user has provided the required consents for the given
	// application, attributes, permissions, and authorization details. Set Prompt on the returned
	// ConsentResolution to the claims and details that need approval, or leave it nil when no prompting
	// is required. Set Consent to the user's existing consent to restrict the assertion to its approved
	// claims; only its "attributes:<appID>" and "permissions:<appID>" purposes are read. Return a nil
	// resolution only when every requested claim is already approved. When forceReprompt is true, set
	// Prompt for all required claims and details. Returning no Prompt grants
	// every requested authorization detail, so a provider must prompt for or refuse any detail no
	// earlier approval covers.
	// Permission matching settings are resolved from each resource server's ID.
	// The built-in provider currently supports a single resource server per call.
	ResolveConsent(ctx context.Context, ouID, appID, appName, userID string,
		essentialAttributes, optionalAttributes []string,
		authorizedPermissions []AuthorizedResourcePermissions,
		authorizationDetails []AuthorizationDetail,
		availableAttributes *AttributesResponse, forceReprompt bool,
		runtimeMetadata map[string][]string) (
		*ConsentResolution, *common.ServiceError)

	// RecordConsent records the user's consent decisions and returns the persisted consent record.
	// If the user denied any essential attribute, ErrorEssentialConsentDenied is returned. The returned
	// record's GrantedAuthorizationDetails must hold every authorization detail the decision grants: the
	// covered details when the prompt is approved, and the prompted details the user approved, with
	// their changes. Each is matched to the requested detail by ID, and only its Value is used.
	RecordConsent(ctx context.Context, ouID, appID, userID string,
		decisions *ConsentDecisions, sessionToken string, validityPeriod int64,
		runtimeMetadata map[string][]string) (
		*Consent, *common.ServiceError)
}

// AuthorizationDetailProvider validates, prepares and processes RFC 9396 authorization details at runtime.
type AuthorizationDetailProvider interface {
	// ValidateAuthorizationDetails validates the authorization_details a client requested.
	ValidateAuthorizationDetails(ctx context.Context, raw string) (json.RawMessage, *common.ServiceError)
	// PrepareAuthorizationDetails validates details, as ValidateAuthorizationDetails does, and stamps them with
	// identifiers and type versions for a flow.
	PrepareAuthorizationDetails(ctx context.Context, validated json.RawMessage) (
		[]AuthorizationDetail, *common.ServiceError)
	// ProcessAuthorizationDetails runs the type processors on the details and returns those admitted, each with
	// Admitted set: the consent executor refuses a detail of a type that declares a processor unless it is
	// admitted. A detail is returned with any value the processor filled in or lowered. It fails with a client
	// error when every detail is refused. client is the requesting application or agent, and clientID its OAuth
	// client_id.
	ProcessAuthorizationDetails(ctx context.Context, details []AuthorizationDetail, client EntityReference,
		clientID string, subject EntityReference, resourceServer string) ([]AuthorizationDetail, *common.ServiceError)
	// RefreshableAuthorizationDetails returns the granted details a refresh token may carry. It must drop
	// the details of types that do not allow reuse and of types that changed since the grant.
	RefreshableAuthorizationDetails(ctx context.Context, granted []AuthorizationDetail) (
		[]AuthorizationDetail, *common.ServiceError)
	// ModifyAuthorizationDetails checks a token request's authorization_details against a grant and returns
	// the details to issue. A request may only narrow granted details within their field policies, and
	// must never widen them.
	ModifyAuthorizationDetails(ctx context.Context, granted []AuthorizationDetail,
		raw string) (json.RawMessage, *common.ServiceError)
}

// AuthorizationDetailTypeProvider provides the registered RFC 9396 authorization details types.
type AuthorizationDetailTypeProvider interface {
	// GetAuthorizationDetailTypeByValue returns the type registered under the given value, or nil if none.
	GetAuthorizationDetailTypeByValue(ctx context.Context, value string) (
		*AuthorizationDetailType, *common.ServiceError)
	// ListAllAuthorizationDetailTypes returns every registered type.
	ListAllAuthorizationDetailTypes(ctx context.Context) ([]AuthorizationDetailType, *common.ServiceError)
}

// CaptchaValidationProvider defines the contract for verifying captcha tokens.
type CaptchaValidationProvider interface {
	// Verify validates the given captcha token and returns the verification result. An invalid
	// token is reported through the result's negative verdict, while operational failures (provider
	// unavailable or misconfigured) are returned as a server-side service error.
	Verify(ctx context.Context, token string) (*CaptchaVerificationResult, *common.ServiceError)
}

// Executor defines the interface for executors.
type Executor interface {
	Execute(ctx *NodeContext) (*ExecutorResponse, error)
	GetName() string
	GetType() ExecutorType
	GetDefaultInputs() []Input
	GetPrerequisites() []Input
	HasRequiredInputs(ctx *NodeContext, execResp *ExecutorResponse) bool
	ValidatePrerequisites(ctx *NodeContext, execResp *ExecutorResponse,
		authnProvider AuthnProviderManager) bool
	GetUserIDFromContext(ctx *NodeContext, execResp *ExecutorResponse,
		authnProvider AuthnProviderManager) string
	GetRequiredInputs(ctx *NodeContext) []Input
	GetExecutionPolicy(mode string) *ExecutionPolicy
	GetMeta() *ExecutorMeta
}

// RollbackAwareExecutor is an executor that can undo the changes it reported in ExecutorResponse.RollbackData. The
// task execution node that ran it calls Rollback when the flow ends in an error. The changes an executor that does
// not implement it reports are kept, and the engine logs an error.
type RollbackAwareExecutor interface {
	Executor
	// Rollback undoes one change the executor reported.
	Rollback(ctx context.Context, rollbackCtx *RollbackContext) error
}

// ObservabilityProvider defines the interface for the observability provider.
type ObservabilityProvider interface {
	// PublishEvent publishes an event to the observability system.
	// This is a no-op if observability is disabled.
	// The context carries the request trace ID used for correlated logging.
	PublishEvent(ctx context.Context, evt *Event)

	// IsEnabled returns true if observability is enabled and operational.
	IsEnabled() bool
}

// AuthorizationProvider defines the interface for authorization operations.
// This is the public interface exposed to external consumers.
type AuthorizationProvider interface {
	// EvaluateAccess evaluates a single fine-grained access request.
	EvaluateAccess(
		ctx context.Context,
		request AccessEvaluationRequest,
	) (*AccessEvaluationResponse, *common.ServiceError)

	// EvaluateAccessBatch evaluates multiple fine-grained access requests.
	EvaluateAccessBatch(
		ctx context.Context,
		request AccessEvaluationsRequest,
	) (*AccessEvaluationsResponse, *common.ServiceError)
}

// AttestationProvider verifies a platform attestation token (e.g. a Google Play Integrity token)
// against an application's attestation configuration, proving the binary identity of a mobile
// client. It reports the verification outcome as a boolean rather than an error so that a definitive
// rejection (token invalid) is not mistaken for an operational failure (provider outage,
// misconfiguration): the latter is surfaced as a non-nil ServiceError.
type AttestationProvider interface {
	// Verify returns true when the token proves the expected binary identity. It returns false with
	// a nil error for a definitive rejection, and a non-nil ServiceError for an operational failure
	// that prevented verification from completing.
	Verify(ctx context.Context, cfg *AttestationConfig, token string) (bool, *common.ServiceError)
}

// RuntimeStoreProvider defines the interface for runtime store operations.
type RuntimeStoreProvider interface {
	// Put stores a value in the runtime store with the specified key and TTL (time-to-live) in seconds.
	Put(ctx context.Context, namespace RuntimeStoreNamespace, key string, value []byte, ttlSeconds int64) error

	// PutIfNotExists atomically stores a value only if the key does not already hold a non-expired
	// value. Returns true if the value was stored, false if an unexpired value already exists.
	PutIfNotExists(
		ctx context.Context, namespace RuntimeStoreNamespace, key string, value []byte, ttlSeconds int64,
	) (bool, error)

	// Get retrieves a value from the runtime store by its key.
	Get(ctx context.Context, namespace RuntimeStoreNamespace, key string) ([]byte, error)

	// Update updates the value associated with a key in the runtime store.
	Update(ctx context.Context, namespace RuntimeStoreNamespace, key string, value []byte) error

	// Delete removes a value from the runtime store by its key.
	Delete(ctx context.Context, namespace RuntimeStoreNamespace, key string) error

	// Take retrieves and removes a value from the runtime store by its key.
	Take(ctx context.Context, namespace RuntimeStoreNamespace, key string) ([]byte, error)

	ExtendTTL(ctx context.Context, namespace RuntimeStoreNamespace, key string, ttlSeconds int64) error

	// CompareFieldAndSwap atomically replaces the value at key with newValue, but only when the
	// top-level JSON string field in the currently stored value equals expected, preserving the
	// existing TTL. It returns true when the swap occurred, and false when the field differs or the
	// key is absent/expired. Callers use it for conditional state transitions (get, inspect, build
	// the new document, compare-and-swap) that Update cannot perform atomically. Stored values are
	// assumed to be JSON documents.
	CompareFieldAndSwap(
		ctx context.Context, namespace RuntimeStoreNamespace, key, field, expected string, newValue []byte,
	) (bool, error)

	// CompareFieldAndSwapBeforeExpiry atomically replaces the value at key only when the top-level
	// JSON string field equals expected and the supplied application-level expiry is still in the
	// future. It preserves the existing store TTL and returns whether the swap occurred.
	CompareFieldAndSwapBeforeExpiry(
		ctx context.Context, namespace RuntimeStoreNamespace, key, field, expected string,
		expiresAt time.Time, newValue []byte,
	) (bool, error)
}

// Transactioner provides transaction management with automatic nesting detection.
type Transactioner interface {
	// Transact executes the given function within a transaction.
	// If a transaction already exists in the context, it reuses it.
	// Otherwise, it creates a new transaction and commits/rolls back automatically.
	Transact(ctx context.Context, txFunc func(context.Context) error) error
}

// RuntimeCryptoProvider provides asymmetric cryptographic operations including
// encryption, decryption, signing, verification, and key discovery.
type RuntimeCryptoProvider interface {
	//	 Encrypt encrypts the given content using the specified key reference, algorithm, and parameters.
	Encrypt(ctx context.Context, keyRef *KeyRef, algorithm string, params map[string]interface{},
		content []byte) ([]byte, *CryptoDetails, error)

	// Decrypt decrypts the given content using the specified key reference, algorithm, and parameters.
	Decrypt(ctx context.Context, keyRef *KeyRef, algorithm string, params map[string]interface{},
		content []byte) ([]byte, error)

	// Sign signs the given content using the specified key reference and algorithm.
	Sign(ctx context.Context, keyRef KeyRef, alg string, content []byte) ([]byte, error)

	// Verify verifies the signature of the given content using the specified key reference and algorithm.
	Verify(ctx context.Context, keyRef KeyRef, alg string, content, signature []byte) error

	// GetPublicKeys retrieves public keys based on the provided filter criteria.
	GetPublicKeys(ctx context.Context, filter PublicKeyFilter) ([]PublicKeyInfo, error)

	// GetSupportedSigningAlgorithms returns the list of signing algorithms supported by Sign and Verify.
	GetSupportedSigningAlgorithms() []string

	// GetSupportedEncryptionAlgorithms returns the list of algorithms supported by Encrypt and Decrypt.
	GetSupportedEncryptionAlgorithms() []string
}

// IdentityGovernanceProvider checks access, records granted activity, and applies lifecycle operations.
type IdentityGovernanceProvider interface {
	// EvaluateAccess reports whether the identity may be used at the plane and authentication method;
	// a refusal names its hold in the decision. An empty or unknown entityID is admitted. An error
	// means the provider could not decide, and the caller must refuse.
	EvaluateAccess(ctx context.Context, entityID string, plane AccessPlane,
		method AuthenticationMethod) (AccessDecision, *common.ServiceError)

	// AdmitSignIn is EvaluateAccess at AccessPlaneSession for a completing sign-in. When it admits, it
	// also clears a lapsed account-wide failure record.
	AdmitSignIn(ctx context.Context, entityID string) (AccessDecision, *common.ServiceError)

	// RecordLogin stamps when the identity was last granted access. Callers do not fail the grant on
	// its error.
	RecordLogin(ctx context.Context, entityID string) *common.ServiceError

	// Unlock releases every automatic lock. It does not release a suspension.
	Unlock(ctx context.Context, entityID string) *common.ServiceError

	// Suspend places an administrative hold. It writes state only, so the caller composes revocation,
	// and writes nothing for an identity already suspended. operatorNote is optional, at most 100
	// characters, and never disclosed.
	Suspend(ctx context.Context, entityID, operatorNote string) *common.ServiceError

	// ValidateSuspend checks that the caller may suspend the identity with operatorNote, and writes
	// nothing. An identity already suspended passes.
	ValidateSuspend(ctx context.Context, entityID, operatorNote string) *common.ServiceError

	// Unsuspend releases the hold. A user is left with a non-expiring account-wide lock, which a
	// recovery or an unlock clears; an agent keeps any automatic lock still in force, and an
	// application becomes active.
	Unsuspend(ctx context.Context, entityID string) *common.ServiceError
}
