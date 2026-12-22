// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * UI Messages
 *
 * Static Console copy the specs assert on, matching the en-US catalog in
 * frontend/packages/i18n/src/locales/en-US.ts. Grouped by feature.
 *
 * @example
 * import { UIMessages } from "../../constants/ui-messages";
 * await expect(dialogTitle).toHaveText(UIMessages.accountStatus.user.suspendTitle);
 */
export const UIMessages = {
  /** The gate sign-in page. */
  signIn: {
    returnToApplicationUnavailable: "Please return to the application and try again.",
    /**
     * The authenticator app screens of the "Password + TOTP" flow template. Their text is the signin
     * translations in backend/cmd/server/bootstrap/01-default-resources.yaml, not the Console catalog.
     */
    totp: {
      setupTitle: "Set up your authenticator app",
      openInApp: "Open in authenticator app",
      showSetupKey: "Can't scan it? Enter this key instead",
      expiresIn: /This QR code expires in \d+:\d{2}/,
      setupSubmit: "Continue",
      codeTitle: "Enter your authenticator code",
      entryLabel: "Entry",
      codeSubmit: "Verify",
    },
  },
  /** The lifecycle Actions menu, its dialogs, banners and toasts on the details pages. */
  accountStatus: {
    actions: {
      suspend: "Suspend",
      unsuspend: "Unsuspend",
      unsuspendAndUnlock: "Unsuspend and unlock",
      unlock: "Unlock",
    },
    cancel: "Cancel",
    operatorNoteLabel: "Operator note (optional)",
    operatorNote: (note: string) => `Operator note: ${note}`,
    suspendedLabel: "Suspended",
    lockedLabel: "Locked",
    user: {
      toasts: {
        suspended: "User suspended",
        unsuspended: "User unsuspended",
        unsuspendedAndUnlocked: "User unsuspended and unlocked",
        unlocked: "User unlocked",
      },
      suspendTitle: "Suspend user",
      suspendBody: "The account will no longer be able to sign in. Existing sessions and tokens will be revoked.",
      suspendedHint: "The account is suspended and cannot sign in until an administrator unsuspends it.",
      unsuspendTitle: "Unsuspend user",
      unsuspendGuidance:
        "Before unsuspending, verify the user's contact information and reset any potentially compromised credentials.",
      unsuspendBody:
        "The user's account will remain locked after unsuspension. To regain access, the user must complete account recovery or an administrator must unlock the account.",
      releasedHint:
        "Suspension removed. The account remains locked until the user completes account recovery or an administrator unlocks it.",
      unsuspendAndUnlockTitle: "Unsuspend and unlock user",
      unsuspendAndUnlockGuidance:
        "Before restoring access, verify the user's contact information and reset any potentially compromised credentials.",
      unsuspendAndUnlockBody:
        "This action will remove the suspension and unlock the account, allowing the user to sign in again.",
    },
    agent: {
      toasts: {
        suspended: "Agent suspended",
        unsuspended: "Agent unsuspended",
      },
      suspendTitle: "Suspend agent",
      suspendBody:
        "The agent will no longer be able to authenticate or obtain new tokens. Existing sessions and tokens will be revoked. You can still update the agent details and credentials while it is suspended.",
      suspendedHint: "The agent is suspended and cannot authenticate until an administrator unsuspends it.",
      unsuspendTitle: "Unsuspend agent",
      unsuspendGuidance:
        "Before unsuspending, rotate any potentially compromised agent secrets to prevent their reuse.",
      unsuspendBody:
        "This action will remove the suspension and restore the agent's access, unless the agent is also locked.",
    },
    application: {
      toasts: {
        suspended: "Application suspended",
        unsuspended: "Application unsuspended",
      },
      suspendTitle: "Suspend application",
      suspendBody:
        "The application will no longer be able to authenticate or obtain new tokens. Existing sessions and tokens will be revoked.",
      suspendedHint: "The application is suspended and cannot authenticate until an administrator unsuspends it.",
      unsuspendTitle: "Unsuspend application",
      unsuspendGuidance:
        "Before unsuspending, rotate any potentially compromised application secrets to prevent their reuse.",
      unsuspendBody: "This action will remove the suspension and restore the application's access.",
    },
  },
  /** The Sessions tab on the details pages, and the dialog that revokes sessions and reports the result. */
  sessions: {
    tab: "Sessions",
    agentDescription: "Where this agent is signed in as itself.",
    empty: "No active sessions",
    revokeSession: "Revoke session",
    revokeAll: "Revoke all",
    cancel: "Cancel",
    done: "Done",
    confirm: {
      sessionTitle: "Revoke session",
      allTitle: "Revoke all sessions",
      revoke: "Revoke",
      revokeAll: "Revoke all",
      agentAllMessage: "Every session of the agent ends, and the participants in them lose their access.",
      agentDisclaimer: "This can't be undone, though the agent can sign in again.",
    },
    result: {
      sessionTitle: "Session revoked",
      allTitle: (count: number) => `${count} sessions revoked`,
      grouped: "Grouped by participant",
      participants: "Participants",
      accessRevokedForParticipant: "Access revoked for the participant",
      inSessions: (count: number) => `In ${count} sessions`,
      notSupported: "Not supported",
    },
  },
  /** The owner verification panel on an agent's Advanced tab and the status on its Overview. */
  agentOwnerVerification: {
    notVerified: "Not verified",
    noEmailProvider: "The flow has no usable email provider on its Send Email step",
  },
  /** The confirmation shown before a role assignment is removed, from a role or from a user. */
  roleAssignmentRemoval: {
    remove: "Remove",
    cancel: "Cancel",
    fromRoleTitle: "Remove assignment",
    fromRoleBody: (name: string) => `Are you sure you want to remove ${name} from this role?`,
    fromUserTitle: "Remove role",
    fromUserBody: (role: string) => `Are you sure you want to remove the ${role} role from this user?`,
    fromUserRemoveLabel: (role: string) => `Remove ${role}`,
  },
  /** The Organization Access screen a shared resource shows, and what a unit sees of a resource shared with it. */
  organizationAccess: {
    /** The scope choices are titled after the owning unit: "<unit> organization unit only" and "<unit> and chosen organization units". */
    ownerOnly: /^.+ organization unit only\b/,
    chosenUnits: /^.+ and chosen organization units\b/,
    allChildUnits: "All child organization units",
    selectedChildUnits: "Selected child organization units",
    selectedTrees: "Selected trees",
    stopSharing: "Stop sharing",
    sharedMarker: "Shared",
  },
  /** The Gate's organization screens and the errors they show, as the shipped B2B flow templates draw them. */
  organizationSignIn: {
    signIn: "Sign In",
    signInWithSso: "Sign in with SSO",
    organization: "Organization",
    continue: "Continue",
    createOrganization: "Create Organization",
    userNotFound: "The user could not be found",
    invalidOrganization: "Selected organization unit is invalid",
    applicationNotInOrganization: "This application isn't available in that organization",
    identityProviderNotSet: "Identity provider not found",
    handleTaken: "Organization unit with the same handle already exists",
    /** The error descriptions the client is called back with. */
    noAccessToApplication: "None of your organization units can use this application",
    clientNotInOrganization: "Client is not authorized for the requested organization unit",
  },
} as const;
