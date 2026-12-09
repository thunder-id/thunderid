// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Where an invitation stands. `EXPIRED` is derived by the server when a pending invitation's validity has passed.
 */
export type InvitationStatus = 'PENDING' | 'ACCEPTED' | 'DECLINED' | 'REVOKED' | 'EXPIRED';

/**
 * The contact an invitation was sent to. Empty for a link the flow only shows.
 */
export interface InvitationContact {
  attribute: string;
  value: string;
  channel: string;
}

/**
 * What the flow that sent an invitation added. A key with no value is left out.
 */
export interface InvitationProperties {
  /** The type of the flow that sent it, such as `USER_ONBOARDING` or `INVITATION`. */
  flowType?: string;
  /** Who started that flow; both are absent when the caller was not a local entity. */
  invitedById?: string;
  invitedByType?: 'user' | 'app' | 'agent';
  userType?: string;
  /** The account that accepted it. */
  acceptedUserId?: string;
  [key: string]: string | undefined;
}

/**
 * An invitation as `GET /users/invitations` returns it.
 */
export interface Invitation {
  id: string;
  ouId: string;
  status: InvitationStatus;
  contact: InvitationContact;
  sentAt: string;
  expiresAt: string;
  resendCount: number;
  closedAt?: string;
  properties: InvitationProperties;
}

/**
 * A page of invitations.
 */
export interface InvitationListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  invitations: Invitation[];
  links: {href: string; rel: string}[];
}

/**
 * The result of resending an invitation. `inviteLink` is set when the link could not be sent, or the flow shares it
 * by hand.
 */
export interface InvitationResendResponse {
  invitation: Invitation;
  inviteLink?: string;
}
