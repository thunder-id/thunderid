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
	// NodeTypeVariables represents a VARIABLES node, which declares the variables of a flow and resolves their values
	// without showing anything to the user.
	NodeTypeVariables NodeType = "VARIABLES"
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
	// DataPromptConsentValidity is set to "true" when the consent prompt lets the user choose how long their
	// consent lasts.
	DataPromptConsentValidity = "promptConsentValidity"
	// DataMaxConsentValidity is the longest validity period, in seconds, the user can choose on the consent
	// prompt. It is 0 when the application or agent sets no period, a period of zero or less, or the largest
	// period, so the consent does not expire.
	DataMaxConsentValidity = "maxConsentValidity"
	// DataTOTPURI is the key used for the otpauth URI the authenticator app enrollment QR code shows.
	DataTOTPURI = "totpUri"
	// DataTOTPSecret is the key used for the authenticator app secret, for a user to add without scanning the QR
	// code.
	DataTOTPSecret = "totpSecret"
	// DataTOTPExpiresIn is the key used for the seconds a pending authenticator app enrollment has left.
	DataTOTPExpiresIn = "totpExpiresIn"
	// DataTOTPIssuer is the key used for the issuer that names the user's authenticator app entry.
	DataTOTPIssuer = "totpIssuer"
	// DataTOTPEntry is the key used for the same entry as a one-row key-value list, for a KEY_VALUE_LIST element.
	DataTOTPEntry = "totpEntry"
	// DataStepTimeout is the key used for the step expiry timestamp in the flow response.
	DataStepTimeout = "stepTimeout"
	// DataClientIDHost is the key used for the client ID host shown with the consent prompt.
	DataClientIDHost = "clientIdHost"
	// DataRedirectURIHost is the key used for the redirect URI host shown with the consent prompt.
	DataRedirectURIHost = "redirectUriHost"
	// DataRedirectURILoopback is the key used for whether the redirect URI host shown with the consent
	// prompt is a loopback host, so the client runs on the user's device.
	DataRedirectURILoopback = "redirectUriLoopback"
	// DataInviteLink is the key used for the invite link in the flow response additional data.
	DataInviteLink = "inviteLink"
	// DataCallbackType is the OAuth grant type surfaced on the terminal flow response's additional data.
	DataCallbackType = "callbackType"
	// DataBindingMessage is the binding message of a CIBA request, surfaced on each step's additional data so the
	// user can match the screen to the request that started it.
	DataBindingMessage = "bindingMessage"
	// DataEmailSent is the key used to indicate that an email was sent successfully in the flow response.
	DataEmailSent = "emailSent"
	// DataSMSSent is the key used to indicate that an SMS was sent successfully in the flow response.
	DataSMSSent = "smsSent"
	// DataAgentID is the key used for a provisioned agent's identifier in the flow response.
	DataAgentID = "agentId"
	// DataAgentClientID is the key used for a provisioned agent's OAuth client ID.
	DataAgentClientID = "clientId"
	// DataAgentClientSecret is the key used for a provisioned agent's generated OAuth client secret.
	DataAgentClientSecret = "clientSecret"
	// DataRootOUID is the key used to pass the root OU ID to the frontend for the OU tree picker.
	DataRootOUID = "rootOuId"
	// DataRoleOptions carries, as JSON, the ID and name of each role a role selection prompt offers.
	DataRoleOptions = "roleOptions"
	// DataPromptMessage is the key used to pass a message to be displayed in the prompt node.
	DataPromptMessage = "message"
	// DataOpenID4VPClientID is the verifier client_id for the wallet QR / deep link.
	DataOpenID4VPClientID = "openid4vpClientId"
	// DataOpenID4VPRequestURI is the signed request URI the wallet fetches.
	DataOpenID4VPRequestURI = "openid4vpRequestUri"
	// DataOpenID4VPWalletURI is the openid4vp:// authorization URI for the wallet.
	DataOpenID4VPWalletURI = "openid4vpWalletUri"
<<<<<<< HEAD
=======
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
>>>>>>> f58ac5ccc (Bug fixes and integration tests added)
	// DataOTPLength is the character length of the OTP minted by the OTP executor in generate mode,
	// surfaced so the client renders the matching number of input boxes.
	DataOTPLength = "otpLength"
	// DataOTPNumericOnly reports whether the OTP minted by the OTP executor in generate mode contains
	// digits only, surfaced so the client restricts input to the characters the user has to type.
	DataOTPNumericOnly = "otpNumericOnly"
	// DataLinkingPromptDetails holds the matched account-linking attribute values for the linking
	// prompt, as a JSON array of {"label","value"} objects.
	DataLinkingPromptDetails = "linkingPromptDetails"
	// DataVerificationChannel is the channel an attribute verification challenge is sent on.
	DataVerificationChannel = "channel"
	// DataMaskedDestination is the masked contact an attribute verification challenge is sent to.
	DataMaskedDestination = "maskedDestination"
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
	// NodePropertyOUParent names the organization unit the "prompt" strategy selects below. It takes the place of
	// the default OU set by UserTypeResolver, for flows such as sign-in that have no user type step.
	NodePropertyOUParent = "parentOuId"
	// NodePropertyOUDirectChildrenOnly limits the "prompt" strategy to the direct children of the parent OU: the one
	// named by NodePropertyOUParent or, when the node sets none, the default OU set by UserTypeResolver.
	NodePropertyOUDirectChildrenOnly = "directChildrenOnly"
	// NodePropertyRoles names, separated by spaces, the roles a role executor node records in an invitation flow
	// instead of prompting for them, or assigns in a sign-up flow.
	NodePropertyRoles = "roles"
	// NodePropertyAssignGroup names, separated by commas, the IDs of the groups a provisioning node assigns to the
	// entity it creates.
	NodePropertyAssignGroup = "assignGroup"
	// NodePropertyAssignRole names, separated by commas, the IDs of the roles a provisioning node assigns to the
	// entity it creates.
	NodePropertyAssignRole = "assignRole"
	// NodePropertyAuthMethodMapping maps authentication classes to action refs on login_options PROMPT nodes.
	NodePropertyAuthMethodMapping = "authMethodMapping"
	// NodePropertySkipInterceptors indicates whether to skip interceptor execution for the current node.
	NodePropertySkipInterceptors = "skipInterceptors"
	// NodePropertyCheckpointRef is set on an SSO-Check node to name the Session (join) node id whose
	// checkpoint it guards. The checkpoint id is that join node's id, so the skip and join of one
	// checkpoint pair by it. Absent/empty means the node is not part of a checkpoint pair.
	NodePropertyCheckpointRef = "checkpointRef"
	// NodePropertyConnectionID names the HTTP endpoint connection an extension step calls.
	NodePropertyConnectionID = "connectionId"
	// NodePropertyAllowedAgentTypes lists the agent type handles an AgentTypeResolver node narrows its candidates
	// to. An absent or empty list allows every agent type.
	NodePropertyAllowedAgentTypes = "allowedAgentTypes"
	// NodePropertyInputKeys names the user inputs an extension step sends.
	NodePropertyInputKeys = "inputKeys"
	// NodePropertyRuntimeDataKeys restricts the runtime data an extension step sends.
	NodePropertyRuntimeDataKeys = "runtimeDataKeys"
	// NodePropertyResponseKeys restricts the response fields an extension step stores.
	NodePropertyResponseKeys = "responseKeys"
	// NodePropertyMaxAttempts bounds the attempts a step accepts in one flow execution, such as OTP
	// sends, wrong codes for one OTP, or an extension step's FAILED and INCOMPLETE answers.
	NodePropertyMaxAttempts = "maxAttempts"
)

// RuntimeData keys.
const (
	// RuntimeKeyOUID holds the organization unit a flow has been asked to act for, such as the one a user picked on a
	// prompt.
	RuntimeKeyOUID = "ouId"
	// RuntimeKeyProjectID holds the project a flow was asked to create its entities in.
	RuntimeKeyProjectID = "projectId"
	// RuntimeKeyOUFixed marks a sign-in whose organization unit was fixed before the flow ran, by the request or by
	// the application, so that no step of the flow may choose another.
	RuntimeKeyOUFixed = "ouFixed"
	// RuntimeKeyInviter holds the subject that started an invitation flow.
	RuntimeKeyInviter = "inviter"
	// RuntimeKeyAuthorizedShare holds the "resourceType:targetOuId" share an invitation flow authorized.
	RuntimeKeyAuthorizedShare = "authorizedShare"
	// RuntimeKeySelectedRoles holds the space-separated IDs of the roles an invitation flow assigns.
	RuntimeKeySelectedRoles = "selectedRoles"
	// RuntimeKeyRolesSelectedBy holds, as JSON, the admin an invitation flow assigns its roles as.
	RuntimeKeyRolesSelectedBy = "rolesSelectedBy"
	// RuntimeKeyUserAutoProvisioned indicates whether the user was auto-provisioned
	RuntimeKeyUserAutoProvisioned = "userAutoProvisioned"
	// RuntimeKeyUserEligibleForProvisioning indicates whether the user is eligible for auto provisioning
	RuntimeKeyUserEligibleForProvisioning = "userEligibleForProvisioning"
	// RuntimeKeyUserAmbiguous indicates the user exists in multiple OUs and requires disambiguation
	RuntimeKeyUserAmbiguous = "userAmbiguous"
	// RuntimeKeyRevocationPlan holds the trusted revocation plan an administrative flow's
	// pre-processing node produces for the executors that follow. It travels on the engine context's
	// cross-frame store, so it survives a CALL into another flow. Its consumers do not authorize, so its
	// publisher must.
	RuntimeKeyRevocationPlan = "revocationPlan"
	// RuntimeKeyProvenSubject holds the identity whose control was proven in this execution. The
	// credential setter writes it after a credential write; a node acting on proof reads it here.
	RuntimeKeyProvenSubject = "provenSubject"
	// RuntimeKeyClientID holds the OAuth client ID for the current flow execution, if applicable.
	RuntimeKeyClientID = "clientId"
	// RuntimeKeyRequestedPermissions holds the space-separated permission scopes requested by the OAuth client.
	RuntimeKeyRequestedPermissions = "requested_permissions"

	// RuntimeKeyResourceServerIdentifier holds the identifier of the single resource server the request is
	// bound to. When set, the authorization executor resolves it and scopes its permission evaluation to
	// that resource server. Using the identifier (not the internal ID) keeps the executor contract the
	// same for OAuth requests and direct flow executions.
	RuntimeKeyResourceServerIdentifier = "resource_server_identifier"
	// RuntimeKeyResourceServerID holds the trusted internal ID resolved for this request.
	RuntimeKeyResourceServerID = "resource_server_id"
	// RuntimeKeyConsentedPermissions holds the space-separated permission scopes the user has consented to
	// release to the client, as produced by the ConsentExecutor.
	RuntimeKeyConsentedPermissions = "consented_permissions"
	// RuntimeKeyRequestedAuthorizationDetails holds the requested RFC 9396 authorization details as JSON.
	RuntimeKeyRequestedAuthorizationDetails = "requested_authorization_details"
	// RuntimeKeyConsentedAuthorizationDetails holds the authorization details granted by consent as JSON.
	RuntimeKeyConsentedAuthorizationDetails = "consented_authorization_details"

	// RuntimeKeyRequiredEssentialAttributes holds the space-separated essential user attributes required for the flow.
	RuntimeKeyRequiredEssentialAttributes = "required_essential_attributes"
	// RuntimeKeyRequiredOptionalAttributes holds the space-separated optional user attributes required for the flow.
	RuntimeKeyRequiredOptionalAttributes = "required_optional_attributes"
	// RuntimeKeyRequiredLocales holds the space-separated locales requested for claims.
	RuntimeKeyRequiredLocales = "required_locales"
	// RuntimeKeyClientIDHost holds the host of the client ID of a client registered from a Client ID
	// Metadata Document, set by the authorization request so that consent shows it.
	RuntimeKeyClientIDHost = "client_id_host"
	// RuntimeKeyRedirectURIHost holds the host of the redirect URI of a client registered from a Client ID
	// Metadata Document, set by the authorization request so that consent shows it.
	RuntimeKeyRedirectURIHost = "redirect_uri_host"
	// RuntimeKeyStepTimeout holds the expiry timestamp for the current flow step.
	RuntimeKeyStepTimeout = "step_timeout"
	// RuntimeKeyConsentedAttributes holds a space-separated set of attributes that the user has consented to share.
	RuntimeKeyConsentedAttributes = "consented_attributes"
	// RuntimeKeyConsentSessionToken holds the signed JWT session token for consent validation.
	RuntimeKeyConsentSessionToken = "consent_session_token"
	// RuntimeKeyForceConsentReprompt indicates that consent must be re-prompted for all required
	// claims, set when the authorization request includes prompt=consent.
	RuntimeKeyForceConsentReprompt = "force_consent_reprompt"
	// RuntimeKeySilentAuthOnly indicates that the authorization request forbids any interaction with
	// the subject, set when the request includes prompt=none. The authorize endpoint has already
	// verified that the existing session satisfies the request, so the SSO-Check node must reuse it
	// rather than re-deciding against a later clock: max_age is compared against a fresh time.Now()
	// in both places, so a session sitting exactly on the boundary can pass there and fail here,
	// which would prompt a request that forbids prompting.
	RuntimeKeySilentAuthOnly = "silent_auth_only"

	// RuntimeKeyForceReauth indicates that the subject must authenticate again in this execution
	// even when a live SSO session exists, set when the authorization request includes
	// prompt=login.
	RuntimeKeyForceReauth = "force_reauth"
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
	// RuntimeKeyOTPFailedVerifyCount holds the number of wrong codes entered for the current OTP.
	RuntimeKeyOTPFailedVerifyCount = "otpFailedVerifyCount"
	// RuntimeKeyTOTPEnrollmentSession holds the session key of a pending authenticator app enrollment. The secret
	// itself never enters runtime data.
	RuntimeKeyTOTPEnrollmentSession = "totpEnrollmentSession"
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
	// RuntimeKeyRequestedSubjectID holds the ID of the user the request names. The engine carries it into each flow
	// the request calls, so that flow can only sign in that user.
	RuntimeKeyRequestedSubjectID = "requestedSubjectId"
	// RuntimeKeyBindingMessage holds the human-readable binding message displayed to the user
	// on both the consumption device and the authentication device to correlate the CIBA request.
	RuntimeKeyBindingMessage = "bindingMessage"
	// RuntimeKeyInitiatorClientIP and RuntimeKeyInitiatorUserAgent hold the client that started a
	// decoupled sign-in (CIBA or the Device Grant). A session the flow creates records them instead of
	// the approving device.
	RuntimeKeyInitiatorClientIP  = "initiatorClientIp"
	RuntimeKeyInitiatorUserAgent = "initiatorUserAgent"
	// RuntimeKeyEntityState holds the entity existence state, set by the IdentifyingExecutor in
	// check_state and resolve modes, or by the federated auth executors and the linking executor
	// once the identity resolves to an entity. The federated auth executors set it to ambiguous when
	// several entities hold the identity's link.
	RuntimeKeyEntityState = "entityState"
	// RuntimeKeyExternalIdentity holds what an external party asserted, as the JSON encoding of
	// core.ExternalIdentity: the connection and subject of a federated authentication, and the claims.
	// Set by the federated auth executors and the OpenID4VP verifier. Claims live only here, never
	// under their own names, so no claim can stand in for the state executors keep in RuntimeData.
	RuntimeKeyExternalIdentity = "externalIdentity"
	// RuntimeKeyLinkingCandidateUserIDs holds the entity ids the linking executor sent to verification,
	// as a JSON array. Set when verification is requested and cleared once linking settles.
	RuntimeKeyLinkingCandidateUserIDs = "linkingCandidateUserIds"
	// RuntimeKeyLinkingVerificationRequested marks that the linking executor asked for verification.
	// Set when it asks, kept while the prompt is offered again, and cleared when linking settles.
	RuntimeKeyLinkingVerificationRequested = "linkingVerificationRequested"
	// RuntimeKeyLinkingCheckpoint holds, as JSON, the RuntimeData and AuthUser from when the linking
	// executor asked for verification. It lives as long as RuntimeKeyLinkingVerificationRequested.
	RuntimeKeyLinkingCheckpoint = "linkingCheckpoint"
	// RuntimeKeyFederatedLoginCompleted marks that a federated identity provider login completed. It
	// lives in the cross-frame store, so it survives a CALL into another flow. The linking executor
	// clears it when it asks for verification and reads it to tell whether one completed there.
	RuntimeKeyFederatedLoginCompleted = "federatedLoginCompleted"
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
	// RuntimeKeyAuthenticatedInExecution is "true" when RuntimeKeyAuthTime records a sign-in completed in
	// this execution rather than one loaded from a reused session. Such a sign-in satisfies max_age even
	// when the clock has moved into the next second since auth_time, which is truncated to the second.
	RuntimeKeyAuthenticatedInExecution = "authenticatedInExecution"
	// RuntimeKeySSOSessionHandle is the SSO session handle key. It is used both as the RuntimeData key
	// that carries the run's session handle across nodes (resolved on reuse, minted on a fresh login)
	// and as the ExecutorResponse EngineData key the Session node uses to hand the session's handle
	// to the transport layer. Using the generic EngineData channel keeps SSO concepts out of the reusable
	// engine contract.
	RuntimeKeySSOSessionHandle = "ssoSessionHandle"
	// RuntimeKeySSOSessionID carries the SSO session's id across nodes so the auth assertion can stamp
	// it as the OIDC sid claim. It is the session id, not the handle: the handle is a bearer credential
	// that would let any relying party resume the session, while the id confers nothing and no API
	// accepts it. Like RuntimeKeyTokenFamilyID it is excluded from the session snapshot, because a
	// value replayed from a snapshot could name a session other than the one now in force.
	RuntimeKeySSOSessionID = "ssoSessionId"
	// RuntimeKeySSOSessionExpiresAt carries the Unix time (seconds) the SSO session ends, with its handle on
	// the EngineData channel. It is also kept in RuntimeData for a re-executed join to emit again, and is
	// excluded from the session snapshot.
	RuntimeKeySSOSessionExpiresAt = "ssoSessionExpiresAt"
	// RuntimeKeySSOSessionCleared is the ExecutorResponse EngineData signal the session sign-out node
	// raises once it has terminated the session, telling the transport layer to clear the per-flow
	// cookie. Like RuntimeKeySSOSessionHandle it rides the engine-only EngineData channel, keeping SSO
	// concepts off the reusable engine contract.
	RuntimeKeySSOSessionCleared = "ssoSessionCleared"
	// RuntimeKeyTokenFamilyID carries the token family id (tfid) of the joining session participant, which the
	// auth assertion stamps onto the grant's tokens so revocation can target a whole family. It is excluded
	// from the SSO checkpoint snapshot, since other applications replay the snapshot.
	RuntimeKeyTokenFamilyID = "tokenFamilyId"
	// RuntimeKeyLogoutPromptRequired is set by the OAuth RP-initiated logout layer when a logout was
	// requested without a valid id_token_hint. A sign-out flow's session sign-out node reads it to
	// decide whether the End-User must confirm the logout before the session is terminated.
	RuntimeKeyLogoutPromptRequired = "logoutPromptRequired"
	// RuntimeKeyMappedPermissions holds the JSON-encoded []providers.AuthorizationTarget permission
	// targets a federated login's authorization mapping (rule-based or direct) resolved.
	RuntimeKeyMappedPermissions = "mapped_permissions"
	// RuntimeKeySessionAttributes holds the JSON-encoded attributes a federated login keeps to the
	// session. They win over the stored values in tokens.
	RuntimeKeySessionAttributes = "session_attributes"
	// RuntimeKeySessionGroupIDs holds the space-separated mapped groups, with their ancestors, that a
	// federated login grants for the session only, because the connection keeps them to the session or
	// the group store can't hold memberships.
	RuntimeKeySessionGroupIDs = "session_group_ids"
	// RuntimeKeySessionDirectGroupIDs holds the groups of RuntimeKeySessionGroupIDs without their
	// ancestors, which a refresh resolves again.
	RuntimeKeySessionDirectGroupIDs = "session_direct_group_ids"
	// RuntimeKeySessionRoleIDs holds the space-separated mapped roles that a federated login grants for
	// the session only, because the connection keeps them to the session or the role store can't hold
	// assignments.
	RuntimeKeySessionRoleIDs = "session_role_ids"
	// RuntimeKeyExtensionAttemptCount holds the number of FAILED and INCOMPLETE answers an extension
	// step has had in the current flow execution, scoped to the step by ExtensionAttemptCountKey.
	RuntimeKeyExtensionAttemptCount = "extensionAttemptCount"
	// RuntimeKeyAttributeVerificationEvidence holds the attribute verification evidence on shared runtime
	// data: the pinned contact and whether a challenge issued for it was passed.
	RuntimeKeyAttributeVerificationEvidence = "attributeVerificationEvidence"
	// RuntimeKeyRecipientType holds the type of the expected recipient, email or mobile.
	RuntimeKeyRecipientType = "recipientType"
	// RuntimeKeyExpectedRecipient holds the recipient an earlier node set for sends of the recipient type.
	RuntimeKeyExpectedRecipient = "expectedRecipient"
	// RuntimeKeyDeliveredRecipients holds, on shared runtime data, the JSON list of distinct recipients
	// sent to since an earlier node cleared it.
	RuntimeKeyDeliveredRecipients = "deliveredRecipients"
	// RuntimeKeyResetCredential holds the credential an administrator-initiated reset invalidates and the
	// user replaces, such as password. The user is asked for one input named after it.
	RuntimeKeyResetCredential = "resetCredential" //nolint:gosec // a runtime data key, not a credential
	// RuntimeKeyResetCredentialMarker holds the credential marker the reset's invalidation wrote. A later
	// change to the user's credentials moves the marker, which voids the reset.
	RuntimeKeyResetCredentialMarker = "resetCredentialMarker" //nolint:gosec // a runtime data key, not a credential
	// RuntimeKeyResetCredentialRequested marks that the reset's set step asked the user for the new credential,
	// in the request that opened the link. The value is read only from a later request.
	RuntimeKeyResetCredentialRequested = "resetCredentialRequested" //nolint:gosec // a runtime data key
)

// ExtensionDataKeyPrefix starts every runtime-data key an extension step stores from its service's
// answer, as extension.<nodeId>.<field>, so a returned field never names an engine key, a profile
// attribute or a credential.
const ExtensionDataKeyPrefix = "extension."

// Bounds and default of an extension step's maxAttempts property.
const (
	extensionMinAttempts     = 1
	extensionMaxAttempts     = 20
	extensionDefaultAttempts = 5
)

// ExtensionAttemptCountKey scopes RuntimeKeyExtensionAttemptCount to an extension step's node ID, so
// two extension steps in one flow count separately.
func ExtensionAttemptCountKey(nodeID string) string {
	return RuntimeKeyExtensionAttemptCount + ":" + nodeID
}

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
	string(NodeTypeVariables):     true,
}
