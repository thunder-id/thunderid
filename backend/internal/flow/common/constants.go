// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package common defines common constants and models used across the flow components.
package common

import "time"

// FlowStepType defines the type of a step in the flow execution.
type FlowStepType string

const (
	// StepTypeView represents a step in the flow that requires user interaction.
	StepTypeView FlowStepType = "VIEW"
	// StepTypeRedirection represents a step in the flow that redirects the user to another URL.
	StepTypeRedirection FlowStepType = "REDIRECTION"
)

// NodeType defines the node types in the flow execution.
type NodeType string

const (
	// NodeTypeStart represents the beginning of a flow (representation node)
	NodeTypeStart NodeType = "START"
	// NodeTypeEnd represents the end of a flow (representation node)
	NodeTypeEnd NodeType = "END"
	// NodeTypeTaskExecution represents a task execution node
	NodeTypeTaskExecution NodeType = "TASK_EXECUTION"
	// NodeTypePrompt represents a prompt node
	NodeTypePrompt NodeType = "PROMPT"
	// NodeTypeCall represents a CALL node that invokes another flow
	NodeTypeCall NodeType = "CALL"
)

// NodeStatus defines the status of a node in the flow execution.
type NodeStatus string

const (
	// NodeStatusComplete indicates that the node has completed its execution successfully.
	NodeStatusComplete NodeStatus = "COMPLETE"
	// NodeStatusIncomplete indicates that the node has not completed its execution.
	NodeStatusIncomplete NodeStatus = "INCOMPLETE"
	// NodeStatusFailure indicates that the node has failed during its execution.
	NodeStatusFailure NodeStatus = "FAILURE"
	// NodeStatusForward indicates that the engine should forward execution to NextNodeID.
	// Used for scenarios like onFailure handlers where context should be preserved.
	NodeStatusForward NodeStatus = "FORWARD"
	// NodeStatusCall signals the engine to push a frame and transfer execution to the referenced flow.
	NodeStatusCall NodeStatus = "CALL_FLOW"
)

// NodeResponseType defines the type of response from a node in the flow execution.
type NodeResponseType string

const (
	// NodeResponseTypeView indicates that the node response is a view type, requiring user interaction.
	NodeResponseTypeView NodeResponseType = "VIEW"
	// NodeResponseTypeRedirection indicates that the node response is a redirection type, redirecting to another URL.
	NodeResponseTypeRedirection NodeResponseType = "REDIRECTION"
	// NodeResponseTypeRetry indicates that the node response is a retry type, indicating a retry action.
	NodeResponseTypeRetry NodeResponseType = "RETRY"
)

const (
	// DataIDPName is the key used for the identity provider name in the flow response.
	DataIDPName = "idpName"
	// DataConsentPrompt is the key used for the consent prompt data in the flow response.
	DataConsentPrompt = "consentPrompt"
	// DataStepTimeout is the key used for the step expiry timestamp in the flow response.
	DataStepTimeout = "stepTimeout"
	// DataInviteLink is the key used for the invite link in the flow response additional data.
	DataInviteLink = "inviteLink"
	// DataCallbackType is the OAuth grant type surfaced on the terminal flow response's additional data.
	DataCallbackType = "callbackType"
	// DataEmailSent is the key used to indicate that an email was sent successfully in the flow response.
	DataEmailSent = "emailSent"
	// DataSMSSent is the key used to indicate that an SMS was sent successfully in the flow response.
	DataSMSSent = "smsSent"
	// DataRootOUID is the key used to pass the root OU ID to the frontend for the OU tree picker.
	DataRootOUID = "rootOuId"
	// DataPromptMessage is the key used to pass a message to be displayed in the prompt node.
	DataPromptMessage = "message"
	// DataOpenID4VPClientID is the verifier client_id for the wallet QR / deep link.
	DataOpenID4VPClientID = "openid4vpClientId"
	// DataOpenID4VPRequestURI is the signed request URI the wallet fetches.
	DataOpenID4VPRequestURI = "openid4vpRequestUri"
	// DataOpenID4VPWalletURI is the openid4vp:// authorization URI for the wallet.
	DataOpenID4VPWalletURI = "openid4vpWalletUri"
	// DataOpenID4VPBinding is the secret the browser that started an OpenID4VP request keeps, so the
	// page at the wallet redirect can prove a same-device return. Sent only on the initiating step.
	DataOpenID4VPBinding = "openid4vpBinding"
	// DataOpenID4VPUserCodeRequired reports that the presentation is verified and the user code shown
	// on the wallet device must be entered.
	DataOpenID4VPUserCodeRequired = "openid4vpUserCodeRequired"
	// DataOpenID4VPPollIntervalSeconds reports the interval in seconds at which the UI should poll for
	// state updates. "0" means the UI should stop polling.
	DataOpenID4VPPollIntervalSeconds = "openid4vpPollIntervalSeconds"
	// DataOpenID4VPRequestURIExpiresAt is the expiry timestamp of the request URI,
	// so the UI can show a countdown.
	DataOpenID4VPRequestURIExpiresAt = "openid4vpRequestUriExpiresAt"
	// DataOpenID4VPRequestStatus is the status of the OpenID4VP request,
	// so the UI can show appropriate messaging.
	DataOpenID4VPRequestStatus = "openid4vpRequestStatus"
	// DataOpenID4VPUserCodeExpiresAt is the expiry timestamp of the user code,
	// so the UI can show a countdown.
	DataOpenID4VPUserCodeExpiresAt = "openid4vpUserCodeExpiresAt"
	// DataOpenID4VPUserCodeAttemptsRemaining is the number of user code submissions left before the
	// request fails, so the UI can warn the user.
	DataOpenID4VPUserCodeAttemptsRemaining = "openid4vpUserCodeAttemptsRemaining"
	// DataOTPLength is the character length of the OTP minted by the OTP executor in generate mode,
	// surfaced so the client renders the matching number of input boxes.
	DataOTPLength = "otpLength"
	// DataOTPNumericOnly reports whether the OTP minted by the OTP executor in generate mode contains
	// digits only, surfaced so the client restricts input to the characters the user has to type.
	DataOTPNumericOnly = "otpNumericOnly"
)

// Error assertion claims.
const (
	ClaimAuthorizationRequestID = "authorization_request_id"
	ClaimFlowErrorType          = "flow_error_type"
	ClaimFlowErrorDescription   = "flow_error_description"
)

// FlowErrorType defines the type of error that occurred during flow execution.
const (
	FlowErrorTypeServer  = "server_error"
	FlowErrorTypeClient  = "client_error"
	FlowErrorTypeEndUser = "end_user_error"
)

// DefaultHTTPTimeout defines the default timeout duration for HTTP requests.
const DefaultHTTPTimeout = 5 * time.Second

const (
	// NodePropertyAllowAuthenticationWithoutLocalUser indicates whether authentication is allowed without a local user
	NodePropertyAllowAuthenticationWithoutLocalUser = "allowAuthenticationWithoutLocalUser"
	// NodePropertyAllowRegistrationWithExistingUser indicates whether registration is allowed with an existing user
	NodePropertyAllowRegistrationWithExistingUser = "allowRegistrationWithExistingUser"
	// NodePropertyAllowCrossOUProvisioning indicates whether an existing user should be provisioned to the
	// target OU when they accept an invite. Used together with allowRegistrationWithExistingUser. When true,
	// the user is created in the target OU; when false, provisioning is skipped entirely.
	NodePropertyAllowCrossOUProvisioning = "allowCrossOUProvisioning"
	// NodePropertyOUResolveFrom specifies the strategy for resolving the organization unit.
	// Supported values: "caller" (use the caller's OU).
	NodePropertyOUResolveFrom = "resolveFrom"
	// NodePropertyAuthMethodMapping maps authentication classes to action refs on login_options PROMPT nodes.
	NodePropertyAuthMethodMapping = "authMethodMapping"
	// NodePropertySkipInterceptors indicates whether to skip interceptor execution for the current node.
	NodePropertySkipInterceptors = "skipInterceptors"
	// NodePropertyCheckpointRef is set on an SSO-Check node to name the Session (join) node id whose
	// checkpoint it guards. The checkpoint id is that join node's id, so the skip and join of one
	// checkpoint pair by it. Absent/empty means the node is not part of a checkpoint pair.
	NodePropertyCheckpointRef = "checkpointRef"
)

// RuntimeData keys.
const (
	// RuntimeKeyUserAutoProvisioned indicates whether the user was auto-provisioned
	RuntimeKeyUserAutoProvisioned = "userAutoProvisioned"
	// RuntimeKeyUserEligibleForProvisioning indicates whether the user is eligible for auto provisioning
	RuntimeKeyUserEligibleForProvisioning = "userEligibleForProvisioning"
	// RuntimeKeyUserAmbiguous indicates the user exists in multiple OUs and requires disambiguation
	RuntimeKeyUserAmbiguous = "userAmbiguous"
	// RuntimeKeyRevocationPlan holds the trusted revocation plan an administrative flow's
	// pre-processing node produces for the executors that follow. It travels on the engine context's
	// cross-frame store, so it survives a CALL into another flow.
	RuntimeKeyRevocationPlan = "revocationPlan"
	// RuntimeKeyClientID holds the OAuth client ID for the current flow execution, if applicable.
	RuntimeKeyClientID = "clientId"
	// RuntimeKeyRequestedPermissions holds the space-separated permission scopes requested by the OAuth client.
	RuntimeKeyRequestedPermissions = "requested_permissions"
	// RuntimeKeyResourceServerIdentifier holds the identifier of the single resource server the request is
	// bound to. When set, the authorization executor resolves it and scopes its permission evaluation to
	// that resource server. Using the identifier (not the internal ID) keeps the executor contract the
	// same for OAuth requests and direct flow executions.
	RuntimeKeyResourceServerIdentifier = "resource_server_identifier"
	// RuntimeKeyConsentedPermissions holds the space-separated permission scopes the user has consented to
	// release to the client, as produced by the ConsentExecutor.
	RuntimeKeyConsentedPermissions = "consented_permissions"
	// RuntimeKeyRequiredEssentialAttributes holds the space-separated essential user attributes required for the flow.
	RuntimeKeyRequiredEssentialAttributes = "required_essential_attributes"
	// RuntimeKeyRequiredOptionalAttributes holds the space-separated optional user attributes required for the flow.
	RuntimeKeyRequiredOptionalAttributes = "required_optional_attributes"
	// RuntimeKeyRequiredLocales holds the space-separated locales requested for claims.
	RuntimeKeyRequiredLocales = "required_locales"
	// RuntimeKeyStepTimeout holds the expiry timestamp for the current flow step.
	RuntimeKeyStepTimeout = "step_timeout"
	// RuntimeKeyConsentedAttributes holds a space-separated set of attributes that the user has consented to share.
	RuntimeKeyConsentedAttributes = "consented_attributes"
	// RuntimeKeyConsentSessionToken holds the signed JWT session token for consent validation.
	RuntimeKeyConsentSessionToken = "consent_session_token"
	// RuntimeKeyForceConsentReprompt indicates that consent must be re-prompted for all required
	// claims, set when the authorization request includes prompt=consent.
	RuntimeKeyForceConsentReprompt = "force_consent_reprompt"
	// RuntimeKeyStoredInviteToken holds the generated invite token stored during the invite send phase.
	RuntimeKeyStoredInviteToken = "storedInviteToken"
	// RuntimeKeyUserAttributesCacheTTLSeconds indicates the TTL of the user attributes cache.
	RuntimeKeyUserAttributesCacheTTLSeconds = "user_attributes_cache_ttl_seconds"
	// RuntimeKeyInviteLink holds the generated invite link for downstream executors (e.g., EmailExecutor).
	RuntimeKeyInviteLink = "inviteLink"
	// RuntimeKeyMagicLinkURL holds the generated magic link URL for downstream executors.
	RuntimeKeyMagicLinkURL = "magicLinkURL"
	// RuntimeKeyMagicLinkExpiryMinutes holds the expiry duration used by the magic-link email template.
	RuntimeKeyMagicLinkExpiryMinutes = "magicLinkExpiryMinutes"
	// RuntimeKeyMagicLinkDestinationAttribute holds the destination attribute used to generate the magic link.
	RuntimeKeyMagicLinkDestinationAttribute = "magicLinkDestinationAttribute"
	// RuntimeKeySkipDelivery indicates that delivery should be skipped for the current flow.
	RuntimeKeySkipDelivery = "skipDelivery"
	// RuntimeKeyCandidateUsers holds serialized candidate users during disambiguation in resolve mode.
	RuntimeKeyCandidateUsers = "candidateUsers"
	// RuntimeKeyPresentedOptionalInputs holds a space-separated list of optional input identifiers
	// that have already been prompted to the user, even if the user left them empty.
	RuntimeKeyPresentedOptionalInputs = "presentedOptionalInputs"
	// RuntimeKeyOTPSessionToken holds the OTP session JWT produced by OTPExecutor in generate mode
	// and consumed by OTPExecutor in verify mode.
	RuntimeKeyOTPSessionToken = "otpSessionToken"
	// RuntimeKeyOTPAttemptCount holds the number of OTP generation attempts for the current flow execution.
	RuntimeKeyOTPAttemptCount = "attemptCount"
	// RuntimeKeyMagicLinkUsedJti is the JWT ID claim value of a magic link token that has already been used.
	RuntimeKeyMagicLinkUsedJti = "magicLinkUsedJti"
	// RuntimeKeyOAuthState holds the generated OAuth state parameter for CSRF validation.
	RuntimeKeyOAuthState = "oauthState"
	// RuntimeKeyOIDCNonce holds the server-generated nonce for OIDC ID token replay protection.
	RuntimeKeyOIDCNonce = "oidcNonce"
	// RuntimeKeyOpenID4VPState holds the OpenID4VP request state across poll steps.
	RuntimeKeyOpenID4VPState = "openid4vpVerificationState"
	// RuntimeKeyRequestedAuthClasses holds the space-separated ACR values from acr_values.
	RuntimeKeyRequestedAuthClasses = "requested_auth_classes"
	// RuntimeKeyMaxAge holds the OIDC max_age request parameter (maximum allowed elapsed seconds
	// since the subject last authenticated).
	RuntimeKeyMaxAge = "max_age"
	// RuntimeKeySelectedAuthClass holds the ACR value of the chosen authentication method.
	RuntimeKeySelectedAuthClass = "selected_auth_class"
	// RuntimeKeyAllowedLoginOptions holds the space-separated action refs allowed on a LOGIN_OPTIONS node.
	RuntimeKeyAllowedLoginOptions = "allowed_login_options"
	// RuntimeKeyAllowRegistrationWithExistingUser indicates whether registration is allowed with an existing user
	RuntimeKeyAllowRegistrationWithExistingUser = "allowRegistrationWithExistingUser"
	// RuntimeKeyBindingMessage holds the human-readable binding message displayed to the user
	// on both the consumption device and the authentication device to correlate the CIBA request.
	RuntimeKeyBindingMessage = "bindingMessage"
	// RuntimeKeyEntityState holds the entity existence state, set by the IdentifyingExecutor in
	// check_state mode or by the federated auth executors from their account-linking result.
	RuntimeKeyEntityState = "entityState"
	// RuntimeKeyAuthorizationRequestID holds the auth request identifier bound to the current flow
	// execution (the OAuth authorize authId or the CIBA auth_req_id), if applicable.
	RuntimeKeyAuthorizationRequestID = "authorizationRequestId"
	// RuntimeKeyCallbackType holds the OAuth grant type of the initiating request, seeded by the OAuth
	// initiator and surfaced onto the terminal flow response as DataCallbackType so the Gate/SDK routes
	// to the correct callback handler. Absent for non-OAuth flows.
	RuntimeKeyCallbackType = "callbackType"
	// RuntimeKeySSOSessionPresent is the prefix of the per-checkpoint flag recording whether the
	// SSO-Check node found a live session that already has this checkpoint's snapshot ("true") or not.
	// It is scoped per checkpoint via SSOCheckpointKey; the paired Session node reads it to choose
	// load vs save. "true" commits the join to loading (fail closed if the snapshot is gone).
	RuntimeKeySSOSessionPresent = "ssoSessionPresent"
	// RuntimeKeySSOSessionSaved is the prefix of the per-checkpoint guard holding the handle under
	// which a checkpoint's context was saved, making the save idempotent if the join re-executes. It
	// is scoped per checkpoint via SSOCheckpointKey.
	RuntimeKeySSOSessionSaved = "ssoSessionSaved"
	// RuntimeKeyAuthTime holds the Unix timestamp (seconds) at which the subject authenticated
	// for the current session, carried across the SSO path for downstream assurance checks.
	RuntimeKeyAuthTime = "ssoAuthTime"
	// RuntimeKeySSOSessionHandle is the SSO session handle key. It is used both as the RuntimeData key
	// that carries the run's session handle across nodes (resolved on reuse, minted on a fresh login)
	// and as the ExecutorResponse EngineData key the Session node uses to hand a freshly minted handle
	// to the transport layer for the per-flow cookie. Using the generic EngineData channel keeps SSO
	// concepts out of the reusable engine contract.
	RuntimeKeySSOSessionHandle = "ssoSessionHandle"
	// RuntimeKeySSOSessionCleared is the ExecutorResponse EngineData signal the session sign-out node
	// raises once it has terminated the session, telling the transport layer to clear the per-flow
	// cookie. Like RuntimeKeySSOSessionHandle it rides the engine-only EngineData channel, keeping SSO
	// concepts off the reusable engine contract.
	RuntimeKeySSOSessionCleared = "ssoSessionCleared"
	// RuntimeKeyTokenFamilyID carries the token family id (tfid) minted once per login flow execution
	// by the Session node. It is stamped onto the auth assertion, and from there onto the grant's
	// access and refresh tokens, so revocation can target a whole family. It is deliberately excluded
	// from the SSO checkpoint snapshot so each flow execution mints a fresh tfid rather than reusing a
	// prior one on SSO reuse.
	RuntimeKeyTokenFamilyID = "tokenFamilyId"
	// RuntimeKeyLogoutPromptRequired is set by the OAuth RP-initiated logout layer when a logout was
	// requested without a valid id_token_hint. A sign-out flow's session sign-out node reads it to
	// decide whether the End-User must confirm the logout before the session is terminated.
	RuntimeKeyLogoutPromptRequired = "logoutPromptRequired"
	// RuntimeKeyMappedRoleIDs holds the space-separated role IDs a federated login's authorization
	// mapping (rule-based or direct) resolved.
	RuntimeKeyMappedRoleIDs = "mapped_role_ids"
	// RuntimeKeyMappedGroupIDs holds the space-separated group IDs a federated login's authorization
	// mapping (rule-based or direct) resolved.
	RuntimeKeyMappedGroupIDs = "mapped_group_ids"
	// RuntimeKeyMappedPermissions holds the JSON-encoded []providers.AuthorizationTarget permission
	// targets a federated login's authorization mapping (rule-based or direct) resolved.
	RuntimeKeyMappedPermissions = "mapped_permissions"
	// RuntimeKeyGroupsAndRolesSyncMode holds the federated connection's effective groups and roles sync
	// mode, read by provisioning to decide whether mapped groups and roles are stored on the new account.
	RuntimeKeyGroupsAndRolesSyncMode = "groups_and_roles_sync_mode"
	// RuntimeKeyAttributesSyncMode holds the federated connection's effective attributes sync mode,
	// read by provisioning to decide which attributes are stored on the new account.
	RuntimeKeyAttributesSyncMode = "attributes_sync_mode"
	// RuntimeKeySessionGroupIDs holds the mapped groups, with their ancestors, that a federated login
	// grants for the session only, because the connection keeps them to the session or the group
	// store can't hold memberships.
	RuntimeKeySessionGroupIDs = "session_group_ids"
	// RuntimeKeySessionRoleIDs holds the mapped roles that a federated login grants for the session
	// only, because the connection keeps them to the session or the role store can't hold assignments.
	RuntimeKeySessionRoleIDs = "session_role_ids"
	// RuntimeKeyPendingFederatedSync holds the JSON-encoded sync for a returning federated user that
	// is resolved later in the flow.
	RuntimeKeyPendingFederatedSync = "pending_federated_sync"
	// RuntimeKeySyncedAttributes holds the JSON-encoded attributes that a federated login's sync wrote
	// to the returning user's account, read when building tokens.
	RuntimeKeySyncedAttributes = "synced_attributes"
)

// SSOCheckpointKey scopes a per-checkpoint SSO control key (RuntimeKeySSOSessionPresent,
// RuntimeKeySSOSessionSaved) to a checkpoint id, so multiple skip/join checkpoints in one flow keep
// independent control state within the shared RuntimeData map.
func SSOCheckpointKey(base, checkpointID string) string {
	return base + ":" + checkpointID
}

// MetaComponentType constants define known component types used in flow meta definitions.
const (
	// MetaComponentTypeBlock represents a block container component.
	MetaComponentTypeBlock = "BLOCK"
	// MetaComponentTypeAction represents an action (button) component.
	MetaComponentTypeAction = "ACTION"
	// MetaComponentTypeDynamicInputPlaceholder marks the insertion point for dynamically
	// derived input components. The renderer replaces this component with the resolved inputs.
	MetaComponentTypeDynamicInputPlaceholder = "DYNAMIC_INPUT_PLACEHOLDER"
)

// Attribute name constants for well-known user attributes used across flow executors.
const (
	// AttributeMobileNumber is the default attribute name for a user's mobile phone number.
	AttributeMobileNumber = "mobile_number"
)

const (
	// AttributeEmail is the default attribute name for a user's email.
	AttributeEmail = "email"
)

// ActionType represents the type of action in a prompt.
type ActionType string

const (
	// ActionTypeSubmit represents a primary/approve action
	ActionTypeSubmit ActionType = "SUBMIT"
	// ActionTypeReject represents a reject/deny action
	ActionTypeReject ActionType = "REJECT"
	// ActionTypeConfirm marks a confirmation prompt's action edge. When the End-User confirms, the
	// prompt node forwards this type to the next node (as the action type in ForwardedData), where the
	// executor that routed to the prompt reads it to tell a confirmed re-run apart from the initial
	// request, so no runtime flag has to be persisted. It is deliberately not tied to one use case:
	// the session sign-out executor is its first consumer, not its only possible one.
	ActionTypeConfirm ActionType = "CONFIRM"
)

// ForwardedData key constants define keys used in the ForwardedData map.
const (
	// ForwardedDataKeyInputs is the key used to store input data in ForwardedData
	ForwardedDataKeyInputs = "inputs"
	// ForwardedDataKeyConsentPrompt is the key used to forward consent prompt data to the prompt node
	ForwardedDataKeyConsentPrompt = "consent_prompt"
	// ForwardedDataKeyActionType holds the action type selected by the user for the immediate next node
	ForwardedDataKeyActionType = "actionType"
	// ForwardedDataKeyTemplateData holds template parameters for notification executors
	ForwardedDataKeyTemplateData = "templateData"
	// ForwardedDataKeyOTPCode is the key for the plaintext OTP value inside the
	// ForwardedData[ForwardedDataKeyTemplateData] map forwarded by OTPExecutor to sender executors.
	ForwardedDataKeyOTPCode = "otpCode"
	// ForwardedDataKeyExpiryTime is the key for the human readable OTP expiry duration inside the
	// ForwardedData[ForwardedDataKeyTemplateData] map forwarded by OTPExecutor to sender executors.
	ForwardedDataKeyExpiryTime = "expiryTime"
	// ForwardedDataKeySSOSession holds the SSO session the SSO-Check node resolved, forwarded to the
	// paired Session node so it restores the checkpoint without reading the same row again.
	ForwardedDataKeySSOSession = "ssoSession"
	// ForwardedDataKeySSOSessionContext holds the checkpoint context the SSO-Check node fetched,
	// forwarded alongside ForwardedDataKeySSOSession.
	ForwardedDataKeySSOSessionContext = "ssoSessionContext"
)

// InterceptorStatus represents the outcome of an interceptor execution.
type InterceptorStatus string

// Interceptor status constants.
const (
	InterceptorStatusComplete   InterceptorStatus = "COMPLETE"
	InterceptorStatusIncomplete InterceptorStatus = "INCOMPLETE"
	InterceptorStatusFailure    InterceptorStatus = "FAILURE"
)

// Interceptor shared data keys for incoming request data populated before interceptor execution.
const (
	// InterceptorDataKeyChallengeTokenIn is the shared data key for the incoming challenge token.
	InterceptorDataKeyChallengeTokenIn = "challengeTokenIn"
)

// ValidNodeTypes is the set of valid node type strings.
var ValidNodeTypes = map[string]bool{
	string(NodeTypeStart):         true,
	string(NodeTypeEnd):           true,
	string(NodeTypeTaskExecution): true,
	string(NodeTypePrompt):        true,
	string(NodeTypeCall):          true,
}
