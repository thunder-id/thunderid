// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package event

import "github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

// Component name constants for event sources.
// These identify which component/module is emitting the event.
const (
	// ComponentFlowEngine identifies events from the flow execution engine.
	ComponentFlowEngine = "FlowEngine"

	// ComponentAuthHandler identifies events from authentication handlers.
	ComponentAuthHandler = "AuthHandler"
	// ComponentBackchannelLogout identifies the back-channel logout dispatcher.
	ComponentBackchannelLogout = "BackchannelLogout"
	// ComponentExtensionExecutor identifies the flow step that calls an organization's service.
	ComponentExtensionExecutor = "ExtensionExecutor"
	// ComponentIdentityGovernance identifies the identity governance service.
	ComponentIdentityGovernance = "IdentityGovernance"
	// ComponentServerConfig identifies the server-config service.
	ComponentServerConfig = "ServerConfig"
	// ComponentAgentService identifies events from the agent management service.
	ComponentAgentService = "AgentService"
	// ComponentEntityService identifies events from the entity service.
	ComponentEntityService = "EntityService"
	// ComponentAttributeVerification identifies the attribute verification service.
	ComponentAttributeVerification = "AttributeVerification"
	// ComponentAccountLinking identifies the executors that link a federated identity to a local account.
	ComponentAccountLinking = "AccountLinking"
)

// Authentication and Authorization Event Types
const (
	// Token Issuance Events

	// EventTypeTokenIssuanceStarted is triggered when token issuance begins.
	EventTypeTokenIssuanceStarted providers.EventType = "TOKEN_ISSUANCE_STARTED" //nolint:gosec

	// EventTypeTokenIssued is triggered when a token is successfully issued.
	EventTypeTokenIssued providers.EventType = "TOKEN_ISSUED"

	// EventTypeTokenIssuanceFailed is triggered when token issuance fails.
	EventTypeTokenIssuanceFailed providers.EventType = "TOKEN_ISSUANCE_FAILED" //nolint:gosec

	// EventTypeTokenRevoked is triggered when a token is revoked (RFC 7009).
	EventTypeTokenRevoked providers.EventType = "TOKEN_REVOKED" //nolint:gosec

	// EventTypeTokenRevocationFailed is triggered when a criteria revocation cannot be stored.
	EventTypeTokenRevocationFailed providers.EventType = "TOKEN_REVOCATION_FAILED" //nolint:gosec

	// EventTypeRuntimePersistentDBUnavailable is triggered when the runtime persistent database backing the
	// deny-list (revocation) check becomes unavailable and enforcement fails closed.
	EventTypeRuntimePersistentDBUnavailable providers.EventType = "RUNTIME_PERSISTENT_DB_UNAVAILABLE"

	// EventTypeIdentityLocked is triggered when failed authentication attempts form an automatic lock.
	EventTypeIdentityLocked providers.EventType = "IDENTITY_LOCKED"

	// EventTypeIdentitySelfUnlocked is triggered when a recovery flow releases the holder's own locks.
	EventTypeIdentitySelfUnlocked providers.EventType = "IDENTITY_SELF_UNLOCKED"

	// EventTypeIdentitySelfUnlockFailed is triggered when a recovery flow's unlock is refused or fails.
	EventTypeIdentitySelfUnlockFailed providers.EventType = "IDENTITY_SELF_UNLOCK_FAILED"

	// Account Linking Events. Each carries the flow's execution id, the connection as idp_id and, when one
	// is known, the local account as sub. The federated subject is never included.

	// EventTypeAccountLinked is triggered when a federated identity is linked to a verified candidate or
	// to the account provisioned for it. The executor reports it even when the provider stores no links.
	EventTypeAccountLinked providers.EventType = "ACCOUNT_LINKED"
	// EventTypeAccountLinkRejected is triggered when the user refuses to link the matched account.
	EventTypeAccountLinkRejected providers.EventType = "ACCOUNT_LINK_REJECTED"
	// EventTypeAccountLinkFailed is triggered when a verification attempt ends without a link: nobody
	// authenticated, an account that is not a candidate verified, or the link write was rejected or failed.
	// An attempt that is offered a retry still reports it, so one flow can report it and then
	// EventTypeAccountLinked. A federated identity with no local user that cannot be retried exits without
	// reporting it.
	EventTypeAccountLinkFailed providers.EventType = "ACCOUNT_LINK_FAILED"

	// Administration Events. Each carries the operator as act_sub and the target identity as sub.

	// EventTypeIdentitySuspended is triggered when a suspension is placed or repeated.
	EventTypeIdentitySuspended providers.EventType = "IDENTITY_SUSPENDED"
	// EventTypeIdentitySuspensionFailed is triggered when a suspension is refused or cannot be written.
	EventTypeIdentitySuspensionFailed providers.EventType = "IDENTITY_SUSPENSION_FAILED"
	// EventTypeIdentityUnsuspended is triggered when a suspension is released.
	EventTypeIdentityUnsuspended providers.EventType = "IDENTITY_UNSUSPENDED"
	// EventTypeIdentityUnsuspensionFailed is triggered when a release is refused or cannot be written.
	EventTypeIdentityUnsuspensionFailed providers.EventType = "IDENTITY_UNSUSPENSION_FAILED"
	// EventTypeIdentityUnlocked is triggered when every automatic lock on an identity is released.
	EventTypeIdentityUnlocked providers.EventType = "IDENTITY_UNLOCKED"
	// EventTypeIdentityUnlockFailed is triggered when an unlock is refused or cannot be written.
	EventTypeIdentityUnlockFailed providers.EventType = "IDENTITY_UNLOCK_FAILED"
	// EventTypeServerConfigUpdated is triggered when a server-config section's writable layer is replaced.
	EventTypeServerConfigUpdated providers.EventType = "SERVER_CONFIG_UPDATED"
	// EventTypeServerConfigUpdateFailed is triggered when a server-config write is rejected or fails.
	EventTypeServerConfigUpdateFailed providers.EventType = "SERVER_CONFIG_UPDATE_FAILED"
	// EventTypeAttributeVerificationRequested is triggered when a contact verification is started.
	EventTypeAttributeVerificationRequested providers.EventType = "ATTRIBUTE_VERIFICATION_REQUESTED"
	// EventTypeAttributeVerificationVerified is triggered when a verification proof is recorded.
	EventTypeAttributeVerificationVerified providers.EventType = "ATTRIBUTE_VERIFICATION_VERIFIED"
	// EventTypeAttributeVerificationRefused is triggered when a verification proof is stale or ineligible.
	EventTypeAttributeVerificationRefused providers.EventType = "ATTRIBUTE_VERIFICATION_REFUSED"
	// EventTypeAttributeVerificationInvalidated is triggered when a write clears a verified contact.
	EventTypeAttributeVerificationInvalidated providers.EventType = "ATTRIBUTE_VERIFICATION_INVALIDATED"

	// Back-Channel Logout Events
	// EventTypeBackchannelLogoutDelivered is triggered when a relying party accepts a logout token.
	EventTypeBackchannelLogoutDelivered providers.EventType = "BACKCHANNEL_LOGOUT_DELIVERED"
	// EventTypeBackchannelLogoutFailed is triggered when a logout token delivery attempt fails or is abandoned.
	EventTypeBackchannelLogoutFailed providers.EventType = "BACKCHANNEL_LOGOUT_FAILED"

	// Flow Execution Events

	// EventTypeFlowStarted is triggered when a flow execution begins.
	EventTypeFlowStarted providers.EventType = "FLOW_STARTED"

	// EventTypeFlowNodeExecutionStarted is triggered when a flow node execution begins.
	EventTypeFlowNodeExecutionStarted providers.EventType = "FLOW_NODE_EXECUTION_STARTED"

	// EventTypeFlowNodeExecutionCompleted is triggered when a flow node completes.
	EventTypeFlowNodeExecutionCompleted providers.EventType = "FLOW_NODE_EXECUTION_COMPLETED"

	// EventTypeFlowNodeExecutionFailed is triggered when a flow node fails.
	EventTypeFlowNodeExecutionFailed providers.EventType = "FLOW_NODE_EXECUTION_FAILED"

	// EventTypeFlowUserInputRequired is triggered when flow requires user input.
	EventTypeFlowUserInputRequired providers.EventType = "FLOW_USER_INPUT_REQUIRED"

	// EventTypeFlowCompleted is triggered when flow execution succeeds.
	EventTypeFlowCompleted providers.EventType = "FLOW_COMPLETED"

	// EventTypeFlowFailed is triggered when flow execution fails.
	EventTypeFlowFailed providers.EventType = "FLOW_FAILED"

	// EventTypeExtensionCall is triggered once for every execution of an extension step, whatever its
	// outcome.
	EventTypeExtensionCall providers.EventType = "EXTENSION_CALL"
)

// Administration Event Types
const (
	// EventTypeAgentLifespanSet is triggered when an agent is registered with its lifespan.
	EventTypeAgentLifespanSet providers.EventType = "AGENT_LIFESPAN_SET"

	// EventTypeAgentLifespanExtended is triggered when an update moves an agent's lifespan end later,
	// including to unbounded.
	EventTypeAgentLifespanExtended providers.EventType = "AGENT_LIFESPAN_EXTENDED"

	// EventTypeAgentLifespanReduced is triggered when an update moves an agent's lifespan end earlier.
	EventTypeAgentLifespanReduced providers.EventType = "AGENT_LIFESPAN_REDUCED"

	// EventTypeAgentReactivated is triggered when an update moves an expired agent's lifespan end into
	// the future.
	EventTypeAgentReactivated providers.EventType = "AGENT_REACTIVATED"

	// EventTypeAgentLifespanUpdateFailed is triggered when a lifespan change is refused or fails.
	EventTypeAgentLifespanUpdateFailed providers.EventType = "AGENT_LIFESPAN_UPDATE_FAILED"
)
