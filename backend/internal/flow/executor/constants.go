// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"time"

	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
)

// Executor name constants. The values live in executormeta, which carries no runtime dependency,
// so flow validation can name an executor without linking the executor itself. These aliases keep
// the existing executor.ExecutorNameX references working.
const (
	ExecutorNameCredentialsAuth = executormeta.ExecutorNameCredentialsAuth
	ExecutorNameMagicLink       = executormeta.ExecutorNameMagicLink
	// nolint:gosec // G101: This is an executor name, not a credential
	ExecutorNamePasskeyAuth                  = executormeta.ExecutorNamePasskeyAuth
	ExecutorNameTOTPAuth                     = executormeta.ExecutorNameTOTPAuth
	ExecutorNameOAuth                        = executormeta.ExecutorNameOAuth
	ExecutorNameOIDCAuth                     = executormeta.ExecutorNameOIDCAuth
	ExecutorNameGitHubAuth                   = executormeta.ExecutorNameGitHubAuth
	ExecutorNameGoogleAuth                   = executormeta.ExecutorNameGoogleAuth
	ExecutorNameOpenID4VPVerify              = executormeta.ExecutorNameOpenID4VPVerify
	ExecutorNameIdentifying                  = executormeta.ExecutorNameIdentifying
	ExecutorNameAuthAssert                   = executormeta.ExecutorNameAuthAssert
	ExecutorNameProvisioning                 = executormeta.ExecutorNameProvisioning
	ExecutorNameAttributeCollect             = executormeta.ExecutorNameAttributeCollect
	ExecutorNameAuthorization                = executormeta.ExecutorNameAuthorization
	ExecutorNameAuthorizationDetail          = executormeta.ExecutorNameAuthorizationDetail
	ExecutorNamePermissionValidator          = executormeta.ExecutorNamePermissionValidator
	ExecutorNameOUCreation                   = executormeta.ExecutorNameOUCreation
	ExecutorNameHTTPRequest                  = executormeta.ExecutorNameHTTPRequest
	ExecutorNameUserTypeResolver             = executormeta.ExecutorNameUserTypeResolver
	ExecutorNameInviteExecutor               = executormeta.ExecutorNameInviteExecutor
	ExecutorNameEmailExecutor                = executormeta.ExecutorNameEmailExecutor
	ExecutorNameCredentialSetter             = executormeta.ExecutorNameCredentialSetter
	ExecutorNameConsent                      = executormeta.ExecutorNameConsent
	ExecutorNameOUResolver                   = executormeta.ExecutorNameOUResolver
	ExecutorNameAttributeUniquenessValidator = executormeta.ExecutorNameAttributeUniquenessValidator
	ExecutorNameSMSExecutor                  = executormeta.ExecutorNameSMSExecutor
	ExecutorNameAccountLinking               = executormeta.ExecutorNameAccountLinking
	ExecutorNameSSOCheck                     = executormeta.ExecutorNameSSOCheck
	ExecutorNameSession                      = executormeta.ExecutorNameSession
	ExecutorNameSessionSignOut               = executormeta.ExecutorNameSessionSignOut
	ExecutorNameOTPExecutor                  = executormeta.ExecutorNameOTPExecutor
	ExecutorNamePreRevocation                = executormeta.ExecutorNamePreRevocation
	ExecutorNameCriteriaRevocation           = executormeta.ExecutorNameCriteriaRevocation
	ExecutorNameSessionRevocation            = executormeta.ExecutorNameSessionRevocation
	ExecutorNameApplicationActionValidator   = executormeta.ExecutorNameApplicationActionValidator
	ExecutorNameAccessChangeValidator        = executormeta.ExecutorNameAccessChangeValidator
	ExecutorNameRole                         = executormeta.ExecutorNameRole
	ExecutorNameOwnerResolver                = executormeta.ExecutorNameOwnerResolver
	ExecutorNameAgentTypeResolver            = executormeta.ExecutorNameAgentTypeResolver
	ExecutorNameAttributeVerification        = executormeta.ExecutorNameAttributeVerification
	ExecutorNameIdentityGovernance           = executormeta.ExecutorNameIdentityGovernance
	ExecutorNamePreSuspend                   = executormeta.ExecutorNamePreSuspend
	ExecutorNameExtension                    = executormeta.ExecutorNameExtension
	ExecutorNameSharing                      = executormeta.ExecutorNameSharing
	ExecutorNameDeviceCode                   = executormeta.ExecutorNameDeviceCode
)

// Executor mode constants
const (
	ExecutorModeSend       = executormeta.ExecutorModeSend
	ExecutorModeGenerate   = executormeta.ExecutorModeGenerate
	ExecutorModeVerify     = executormeta.ExecutorModeVerify
	ExecutorModeIdentify   = executormeta.ExecutorModeIdentify
	ExecutorModeResolve    = executormeta.ExecutorModeResolve
	ExecutorModeCheckState = executormeta.ExecutorModeCheckState
	ExecutorModeChallenge  = executormeta.ExecutorModeChallenge
	ExecutorModeRegister   = executormeta.ExecutorModeRegister

	ExecutorModeRoleAssignmentRemoval  = executormeta.ExecutorModeRoleAssignmentRemoval
	ExecutorModeRoleDeletion           = executormeta.ExecutorModeRoleDeletion
	ExecutorModeRolePermissionRemoval  = executormeta.ExecutorModeRolePermissionRemoval
	ExecutorModeRoleSelection          = executormeta.ExecutorModeRoleSelection
	ExecutorModeRoleAssignment         = executormeta.ExecutorModeRoleAssignment
	ExecutorModeGroupDeletion          = executormeta.ExecutorModeGroupDeletion
	ExecutorModeGroupMembershipRemoval = executormeta.ExecutorModeGroupMembershipRemoval
	ExecutorModeActionDeletion         = executormeta.ExecutorModeActionDeletion

	ExecutorModeRevoke              = executormeta.ExecutorModeRevoke
	ExecutorModeAdvanceCutoff       = executormeta.ExecutorModeAdvanceCutoff
	ExecutorModeRevokeBeforeRemoval = executormeta.ExecutorModeRevokeBeforeRemoval

	ExecutorModeIdentityDeletion     = executormeta.ExecutorModeIdentityDeletion
	ExecutorModeClientRemoval        = executormeta.ExecutorModeClientRemoval
	ExecutorModeClientSecretRotation = executormeta.ExecutorModeClientSecretRotation
	ExecutorModeCredentialUpdate     = executormeta.ExecutorModeCredentialUpdate
	ExecutorModeEntityUnshare        = executormeta.ExecutorModeEntityUnshare
	ExecutorModeRoleUnshare          = executormeta.ExecutorModeRoleUnshare
	ExecutorModeMandateRemoval       = executormeta.ExecutorModeMandateRemoval

	ExecutorModeResourceServerUnshare = executormeta.ExecutorModeResourceServerUnshare

	ExecutorModeUnlock    = executormeta.ExecutorModeUnlock
	ExecutorModeSuspend   = executormeta.ExecutorModeSuspend
	ExecutorModeUnsuspend = executormeta.ExecutorModeUnsuspend

	ExecutorModeValidate = executormeta.ExecutorModeValidate
	ExecutorModeShare    = executormeta.ExecutorModeShare
	ExecutorModePrepare  = executormeta.ExecutorModePrepare
	ExecutorModeRecord   = executormeta.ExecutorModeRecord

	ExecutorModeSet        = executormeta.ExecutorModeSet
	ExecutorModeInvalidate = executormeta.ExecutorModeInvalidate
)

// defaultProvisioningCategory is the entity default category a provisioning node works on when no
// type resolver put one in the runtime data.
const defaultProvisioningCategory = entitytype.TypeCategoryUser

// categoryUnscoped is the category an executor names when its work is not tied to one kind of
// entity. The errors raised for it read for the user category, which is what those paths serve
// today. An executor that gains a second category resolves one and names it instead of this.
const categoryUnscoped = entitytype.TypeCategoryUser

// User attribute and input constants
const (
	userAttributeUsername = "username"
	userAttributePassword = "password"
	userAttributeUserID   = "userID"
	userAttributeEmail    = "email"
	userAttributeGroups   = "groups"
	claimSub              = "sub"

	userInputCode  = "code"
	userInputState = "state"

	userInputVerificationAttribute = "attribute"
	userInputCredential            = "credential"

	userInputOuName            = "ouName"
	userInputOuHandle          = "ouHandle"
	userInputOuDesc            = "ouDescription"
	userInputInviteToken       = "inviteToken"
	userInputRoles             = "roles"
	userInputOTP               = "otp"
	userInputTOTP              = "totp"
	userInputPasskeyError      = "passkeyError"
	userInputMagicLinkToken    = "token"
	userInputConsentDecisions  = "consent_decisions"
	userInputLoginHint         = "login_hint"
	revocationInputSubject     = "subject"
	revocationInputEntity      = "targetEntityId"
	revocationInputApplication = "targetApplicationId"

	revocationInputRole           = "targetRoleId"
	revocationInputAssignee       = "targetAssigneeId"
	revocationInputAssignmentOU   = "targetAssignmentOuId"
	revocationInputGroup          = "targetGroupId"
	revocationInputMember         = "targetMemberId"
	revocationInputPermissions    = "targetPermissions"
	revocationInputResourceServer = "targetResourceServerId"
	revocationInputResource       = "targetResourceId"
	revocationInputAction         = "targetActionId"
	// revocationInputOU names the organization unit a resource was unshared from.
	revocationInputOU = "targetOuId"
	// revocationInputOUs lists, as a JSON array, the organization units an entity was unshared from.
	revocationInputOUs = "targetOuIds"
	// revocationInputRemovedHolders lists, as a JSON array, the entities whose access the committed change
	// removed. Only a system post flow reads it.
	revocationInputRemovedHolders = "removedHolderIds"

	governanceInputOperatorNote = "operatorNote"

	ouIDKey        = common.RuntimeKeyOUID
	ouHandleKey    = "ouHandle"
	defaultOUIDKey = "defaultOUID"

	// Input identifiers a flow definition declares for the entity type, one per category. A prompt
	// node names the same string, so these are wire names rather than internal ones.
	userTypeKey  = "userType"
	agentTypeKey = "agentType"

	// categoryTypeKey is the runtime slot carrying the resolved type handle. A run provisions one
	// category, so the resolvers share a single slot. Readers pair the handle with the category from
	// categoryNameKey.
	categoryTypeKey = "categoryType"
	// categoryNameKey is the runtime slot carrying the category the resolved type belongs to. The
	// resolvers write it beside categoryTypeKey.
	categoryNameKey = "categoryName"

	// The agent record's own fields, collected by the flow rather than declared by the entity type
	// schema. The agent service owns their validation.
	ownerKey = "owner"
	// ownerIDKey is the runtime slot carrying the owner the resolver verified. It differs from the
	// input identifier so a submitted value cannot stand in for a resolved one.
	ownerIDKey     = "ownerId"
	descriptionKey = "description"
	logoURLKey     = "logoUrl"
	// validUntilKey carries the RFC 3339 instant the agent's lifespan ends. Absent registers an agent
	// that does not expire.
	validUntilKey = "validUntil"
	// delegatedKey marks an agent that acts on behalf of a signed-in user. Absent means false.
	delegatedKey = "delegated"
	// redirectURIsKey carries the callback URIs of a delegated or personal agent, comma separated. With a
	// key, it is the only part of an agent's OAuth configuration a flow supplies; the agent service derives
	// the rest.
	redirectURIsKey = "redirectUris"
	// authFlowIDKey carries the authentication flow a delegated agent's users sign in through.
	authFlowIDKey = "authFlowId"
	// allowedUserTypesKey carries the one user type handle a delegated agent's users may belong to.
	allowedUserTypesKey = "allowedUserTypes"
	// publicKeyKey and jwksURIKey carry an agent's public key, as a JWKS document or as the URI that serves
	// one. Either lets the agent authenticate with private_key_jwt.
	publicKeyKey = "publicKey"
	jwksURIKey   = "jwksUri"
	// authFlowHandleKey names the login flow the agent's authorizations run.
	authFlowHandleKey = "authFlowHandle"
	// alwaysPromptConsentKey marks an agent whose every authorization asks for consent ("true" or "false").
	alwaysPromptConsentKey = "alwaysPromptConsent"
	// kindKey carries the agent's kind, such as personal-assistant. Absent means an ordinary agent.
	kindKey = "kind"

	// agentAttributeConflictCode is the agent service's unique-attribute clash code. It is repeated
	// here rather than referenced from internal/agent: that package reaches the flow executor through
	// the inbound client and flow management services, so importing it would close an import cycle.
	agentAttributeConflictCode = "AGT-1014"
	// agentSchemaValidationFailedCode is the agent service's code for a value its type's schema refuses, repeated
	// here for the same reason.
	agentSchemaValidationFailedCode = "AGT-1015"
	// agentDeclarativeCode and agentDeployedCode are the agent service's codes for an agent declared in a file and
	// one deployed from a control plane, repeated here for the same reason.
	agentDeclarativeCode = "AGT-1027"
	agentDeployedCode    = "AGT-1063"

	dataValueTrue  = "true"
	dataValueFalse = "false"

	entityStateNotExists = "not_exists"
	entityStateExists    = "exists"
	entityStateAmbiguous = "ambiguous"
)

// Executor property keys
const (
	// propertyKeyDelegated sets whether a provisioned agent acts on behalf of a signed-in user when the
	// flow does not collect the choice itself. A value the flow collects takes precedence. It applies
	// to the agent category only.
	propertyKeyDelegated      = "delegated"
	propertyKeyRequiredScopes = "requiredScopes"
	propertyKeyEmailTemplate  = "emailTemplate"
	propertyKeyBestEffort     = "bestEffort"
	// TODO: Revisit propertyKeyTokenExpiry and propertyKeyMagicLinkURL — these should not be node properties.
	propertyKeyTokenExpiry                             = "tokenExpiry"
	propertyKeyMagicLinkURL                            = "magicLinkURL"
	propertyKeySMSTemplate                             = "smsTemplate"
	propertyKeyAllowedUserTypes                        = "allowedUserTypes"
	propertyKeyNotificationSenderID                    = "senderId"
	propertyKeyDynamicInputsIncludeOptional            = "includeOptional"
	propertyKeyDynamicInputsIncludeOptionalCredentials = "includeOptionalCredentials"
	propertyKeyMaxDynamicInputsPerPrompt               = "maxPerPrompt"
	propertyKeyInviteBaseURL                           = "inviteBaseURL"
	propertyKeyExposeInviteLink                        = "exposeInviteLink"
	propertyKeyPresentationDefinitionID                = "presentation_definition_id"
	propertyKeyCallbackType                            = "callbackType"
	propertyKeyLoginHintAttribute                      = "loginHintAttribute"
	// propertyKeyBoundToUserType makes identify accept only a user of the user type the flow resolved.
	propertyKeyBoundToUserType = "boundToUserType"
	// propertyKeyContinueOnNoMatch makes identify continue on onIncomplete without an error when no user matches.
	propertyKeyContinueOnNoMatch        = "continueOnNoMatch"
	propertyKeyOTPLength                = "otpLength"
	propertyKeyOTPUseNumericOnly        = "otpUseNumericOnly"
	propertyKeyOTPValidityPeriodSeconds = "otpValidityPeriodSeconds"
	// propertyKeyPromptOnSignOut, when set to boolean true on a session sign-out node, makes the executor
	// confirm the logout with the End-User (via the node's onIncomplete prompt) whenever the RP-initiated
	// logout was not accompanied by a valid id_token_hint (RuntimeKeyLogoutPromptRequired).
	propertyKeyPromptOnSignOut = "promptOnSignOut"
	// propertyKeyConsentFailOnDeny, when set to boolean true on a consent node, makes the executor
	// fail the flow if the user did not approve the consent prompt, either by pressing
	// the Deny button or by letting the prompt time out. This applies even when every prompted
	// element is optional.
	propertyKeyConsentFailOnDeny = "failOnDeny"
	// propertyKeyConsentPromptValidityPeriod, when set to boolean true on a consent node, lets the user choose
	// how long their consent lasts, up to the validity period set on the application or agent.
	propertyKeyConsentPromptValidityPeriod = "promptValidityPeriod"
	// propertyKeyGenerateOUHandle, when set to boolean true on an OU creation node, makes the executor
	// generate the organization unit handle from the name when the handle is not provided.
	propertyKeyGenerateOUHandle = "generateOuHandle"

	propertyKeyResourceType = "resourceType"
	propertyKeyResourceID   = "resourceId"
	propertyKeyOwningOUID   = "owningOuId"
	propertyKeyTargetOUID   = "targetOuId"
	// propertyKeyProvisioningOU names the organization unit provisioning creates the entity in: the resolved one
	// (the default) or, with provisioningOUUserType, the one the flow's user type belongs to.
	propertyKeyProvisioningOU = "provisioningOU"
)

// provisioningOU is a value of propertyKeyProvisioningOU.
type provisioningOU string

// Values of propertyKeyProvisioningOU.
const (
	provisioningOUResolved provisioningOU = "resolved"
	provisioningOUUserType provisioningOU = "userType"
)

// suspensionRevocationTTL is how long a suspension's revocation rows are kept.
// TODO(#5805): use the server-wide maximum token lifetime once it is introduced.
const suspensionRevocationTTL = 7 * 24 * time.Hour

// nonSearchableInputs contains the list of user inputs/ attributes that are non-searchable.
var nonSearchableInputs = []string{
	"password", "code", "otp", "token", "userInputMagicLinkToken", "otpSessionToken",
}

// Masking of the contact a verification preparation returns.
const (
	contactMask               = "•••"
	maskedMobileVisibleDigits = 2
)
