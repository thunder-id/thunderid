// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {IdentityProviderTypes, type IdentityProviderType} from '@thunderid/configure-connections';
import {FlowType} from '../../../../models/flows';
import {ExecutionTypes} from '../../../../models/steps';

/**
 * Maps executor names to their corresponding identity provider types.
 */
export const EXECUTOR_TO_IDP_TYPE_MAP: Record<string, IdentityProviderType> = {
  [ExecutionTypes.GoogleFederation]: IdentityProviderTypes.GOOGLE,
  [ExecutionTypes.GithubFederation]: IdentityProviderTypes.GITHUB,
  [ExecutionTypes.OAuthExecutor]: IdentityProviderTypes.OAUTH,
  [ExecutionTypes.OIDCAuthExecutor]: IdentityProviderTypes.OIDC,
};

/**
 * Set of federated executor names that support cross-OU and auth properties.
 */
export const FEDERATED_EXECUTORS = new Set<string>([
  ExecutionTypes.GoogleFederation,
  ExecutionTypes.GithubFederation,
  ExecutionTypes.OAuthExecutor,
  ExecutionTypes.OIDCAuthExecutor,
]);

/**
 * Available modes for SMS OTP executor.
 */
export const SMS_OTP_MODES = [
  {value: 'send', translationKey: 'flows:core.executions.smsOtp.mode.send', displayLabel: 'Send SMS OTP'},
  {value: 'verify', translationKey: 'flows:core.executions.smsOtp.mode.verify', displayLabel: 'Verify SMS OTP'},
] as const;

/**
 * Available modes for Magic Link executor.
 */
export const MAGIC_LINK_MODES = [
  {
    value: 'generate',
    translationKey: 'flows:core.executions.magicLink.mode.generate',
    displayLabel: 'Generate Magic Link',
  },
  {value: 'verify', translationKey: 'flows:core.executions.magicLink.mode.verify', displayLabel: 'Verify Magic Link'},
] as const;

/**
 * Available modes for Identifying executor.
 */
export const IDENTIFYING_MODES = [
  {value: 'identify', translationKey: 'flows:core.executions.identifying.mode.identify', displayLabel: 'Identify User'},
  {value: 'resolve', translationKey: 'flows:core.executions.identifying.mode.resolve', displayLabel: 'Resolve User'},
] as const;

/**
 * Values of the Provisioning executor's provisioningOU property: create in the resolved organization unit, or in
 * the one the flow's user type belongs to. Must stay in step with the executor in the backend.
 */
export const PROVISIONING_OU_RESOLVED = 'resolved';
export const PROVISIONING_OU_USER_TYPE = 'userType';

/**
 * Available modes for the Access Change Validator executor. Must match its SupportedModes in the backend, less
 * the ones only a system flow runs.
 */
export const ACCESS_CHANGE_VALIDATOR_MODES = [
  {
    value: 'role_assignment_removal',
    translationKey: 'flows:core.executions.accessChangeValidator.mode.roleAssignmentRemoval',
    displayLabel: 'Validate and Plan Assignment Removal',
  },
  {
    value: 'role_deletion',
    translationKey: 'flows:core.executions.accessChangeValidator.mode.roleDeletion',
    displayLabel: 'Validate and Plan Role Deletion',
  },
  {
    value: 'group_deletion',
    translationKey: 'flows:core.executions.accessChangeValidator.mode.groupDeletion',
    displayLabel: 'Validate and Plan Group Deletion',
  },
  {
    value: 'group_membership_removal',
    translationKey: 'flows:core.executions.accessChangeValidator.mode.groupMembershipRemoval',
    displayLabel: 'Validate and Plan Membership Removal',
  },
  {
    value: 'action_deletion',
    translationKey: 'flows:core.executions.accessChangeValidator.mode.actionDeletion',
    displayLabel: 'Validate and Plan Action Deletion',
  },
] as const;

/**
 * Available modes for the Role executor. Must match its SupportedModes in the backend.
 */
export const ROLE_EXECUTOR_MODES = [
  {
    value: 'role_selection',
    translationKey: 'flows:core.executions.roleExecutor.mode.roleSelection',
    displayLabel: 'Select Roles',
  },
  {
    value: 'role_assignment',
    translationKey: 'flows:core.executions.roleExecutor.mode.roleAssignment',
    displayLabel: 'Assign Roles',
  },
] as const;

/**
 * Available modes for the Sharing executor. Must match its SupportedModes in the backend.
 */
export const SHARING_EXECUTOR_MODES = [
  {
    value: 'validate',
    translationKey: 'flows:core.executions.sharing.mode.validate',
    displayLabel: 'Validate Share',
  },
  {
    value: 'share',
    translationKey: 'flows:core.executions.sharing.mode.share',
    displayLabel: 'Share',
  },
] as const;

/**
 * Available modes for the Criteria Revocation executor. Must match its SupportedModes in the backend.
 */
export const CRITERIA_REVOCATION_MODES = [
  {
    value: 'revoke',
    translationKey: 'flows:core.executions.criteriaRevocation.mode.revoke',
    displayLabel: 'Revoke Tokens',
  },
  {
    value: 'advance_cutoff',
    translationKey: 'flows:core.executions.criteriaRevocation.mode.advanceCutoff',
    displayLabel: 'Advance Revocation Cutoff',
  },
] as const;

/**
 * Identity Governance executor operations, matching its backend SupportedModes. `image` is the node icon.
 */
export const IDENTITY_GOVERNANCE_MODES = [
  {
    value: 'suspend',
    translationKey: 'flows:core.executions.identityGovernance.mode.suspend',
    displayLabel: 'Suspend Identity',
    image: 'ShieldBan',
  },
  {
    value: 'unsuspend',
    translationKey: 'flows:core.executions.identityGovernance.mode.unsuspend',
    displayLabel: 'Unsuspend Identity',
    image: 'ShieldCheck',
  },
  {
    value: 'unlock',
    translationKey: 'flows:core.executions.identityGovernance.mode.unlock',
    displayLabel: 'Unlock Identity',
    image: 'LockKeyholeOpen',
  },
] as const;

/**
 * Operations of the Credential Setter. Validate and remove run only in an administrator-initiated flow,
 * where they bracket the reset link; set runs in any flow and is what a node without a mode does.
 */
export const CREDENTIAL_SETTER_MODES = [
  {
    value: 'set',
    translationKey: 'flows:core.executions.credentialSetter.mode.set',
    displayLabel: 'Set Credentials',
  },
  {
    value: 'validate',
    translationKey: 'flows:core.executions.credentialSetter.mode.validate',
    displayLabel: 'Validate Credential Reset',
  },
  {
    value: 'invalidate',
    translationKey: 'flows:core.executions.credentialSetter.mode.invalidate',
    displayLabel: 'Remove Credential',
  },
] as const;

/**
 * Available modes for Passkey executor.
 */
export const PASSKEY_MODES = [
  {
    value: 'challenge',
    translationKey: 'flows:core.executions.passkey.mode.challenge',
    displayLabel: 'Request Passkey',
  },
  {value: 'verify', translationKey: 'flows:core.executions.passkey.mode.verify', displayLabel: 'Verify Passkey'},
  {
    value: 'register_start',
    translationKey: 'flows:core.executions.passkey.mode.registerStart',
    displayLabel: 'Start Passkey Registration',
  },
  {
    value: 'register_finish',
    translationKey: 'flows:core.executions.passkey.mode.registerFinish',
    displayLabel: 'Finish Passkey Registration',
  },
] as const;

/**
 * Available modes for Invite executor.
 */
export const INVITE_MODES = [
  {value: 'generate', translationKey: 'flows:core.executions.invite.mode.generate', displayLabel: 'Generate Invite'},
  {value: 'verify', translationKey: 'flows:core.executions.invite.mode.verify', displayLabel: 'Verify Invite'},
] as const;

/**
 * Flow types whose Generate Invite step reads exposeInviteLink, matching the backend's inviteLinkExposableFlowTypes.
 */
export const INVITE_LINK_EXPOSABLE_FLOW_TYPES = new Set<FlowType>([FlowType.REGISTRATION]);

/**
 * Available resolve strategies for OU Resolver executor.
 */
export const OU_RESOLVE_FROM_OPTIONS = [
  {value: 'caller', translationKey: 'flows:core.executions.ouResolver.resolveFrom.caller'},
  {value: 'prompt', translationKey: 'flows:core.executions.ouResolver.resolveFrom.prompt'},
  {value: 'promptAll', translationKey: 'flows:core.executions.ouResolver.resolveFrom.promptAll'},
] as const;

/**
 * Available HTTP methods for HTTP Request executor.
 */
export const HTTP_METHODS = ['GET', 'POST', 'PUT', 'DELETE', 'PATCH'] as const;

/**
 * Passkey modes that require relying party configuration.
 */
export const PASSKEY_MODES_WITH_RELYING_PARTY = ['challenge', 'register_start'] as const;

/**
 * Available input types for executor input configuration.
 * These correspond to the backend input type constants defined in common/constants.go.
 */
export const INPUT_TYPES = [
  {value: 'TEXT_INPUT', translationKey: 'flows:core.executions.inputs.types.text'},
  {value: 'EMAIL_INPUT', translationKey: 'flows:core.executions.inputs.types.email'},
  {value: 'PASSWORD_INPUT', translationKey: 'flows:core.executions.inputs.types.password'},
  {value: 'OTP_INPUT', translationKey: 'flows:core.executions.inputs.types.otp'},
  {value: 'PHONE_INPUT', translationKey: 'flows:core.executions.inputs.types.phone'},
  {value: 'CONSENT_INPUT', translationKey: 'flows:core.executions.inputs.types.consent'},
  {value: 'SELECT', translationKey: 'flows:core.executions.inputs.types.select'},
  {value: 'BOOLEAN_INPUT', translationKey: 'flows:core.executions.inputs.types.boolean'},
  {value: 'USER_SELECT', translationKey: 'flows:core.executions.inputs.types.userSelect'},
] as const;

/**
 * Executors that have fixed/programmatic inputs and should not show the input editor.
 * OAuth executors get a fixed 'code' input; ConsentExecutor gets 'consent_decisions'; TOTPAuthExecutor gets 'totp'.
 */
export const EXECUTORS_WITH_FIXED_INPUTS = new Set<string>([
  ExecutionTypes.GoogleFederation,
  ExecutionTypes.GithubFederation,
  ExecutionTypes.OAuthExecutor,
  ExecutionTypes.OIDCAuthExecutor,
  ExecutionTypes.ConsentExecutor,
  ExecutionTypes.OpenID4VPVerify,
  ExecutionTypes.SSOCheck,
  ExecutionTypes.Session,
  ExecutionTypes.SessionSignOut,
  ExecutionTypes.CriteriaRevocation,
  ExecutionTypes.AccessChangeValidator,
  ExecutionTypes.RoleExecutor,
  ExecutionTypes.PreSuspend,
  ExecutionTypes.IdentityGovernance,
  ExecutionTypes.ExtensionExecutor,
  ExecutionTypes.SharingExecutor,
  ExecutionTypes.TOTPAuth,
]);

/**
 * The Credential Setter mode that checks a credential reset, and the only one that reads subjectCategory.
 */
export const CREDENTIAL_SETTER_VALIDATE_MODE = 'validate';

/**
 * The node property naming the kind of entity a credential reset is for.
 */
export const CREDENTIAL_SETTER_SUBJECT_CATEGORY_PROPERTY = 'subjectCategory';

/**
 * The kinds of entity a credential reset can be for. A node without the property resets users.
 */
export const CREDENTIAL_SETTER_SUBJECT_CATEGORIES = {
  AGENT: 'agent',
  USER: 'user',
} as const;
