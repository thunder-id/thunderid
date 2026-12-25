// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * What revoking a session did to an application's grant in it: revoked, or none held to revoke.
 *
 * @public
 */
export type SessionCredentialsStatus = 'revoked' | 'none_held';

/**
 * How an application was asked to sign the user or agent out when its session was revoked: a sign-out request was
 * queued for it, it takes none, or the request couldn't be queued.
 *
 * @public
 */
export type SessionNotificationStatus = 'requested' | 'not_supported' | 'failed';

/**
 * An application or an agent that has joined an SSO session under an organization unit. One signed in
 * under two organization units is two participants. `credentials`, `notification` and `channel` are set
 * only on the sessions a revocation returns.
 *
 * @public
 */
export interface SessionParticipant {
  appId: string;
  ouId?: string;
  type?: 'app' | 'agent';
  appName?: string;
  appLogoUrl?: string;
  firstJoinedAt: string;
  lastActiveAt: string;
  credentials?: SessionCredentialsStatus;
  notification?: SessionNotificationStatus;
  channel?: 'backchannel_logout';
}

/**
 * A live SSO session, as returned by the session management API.
 *
 * @public
 */
export interface Session {
  id: string;
  /** SSO is reusable, DIRECT is one sign-in, and OFFLINE retains separately consented background access. */
  type?: 'SSO' | 'DIRECT' | 'OFFLINE';
  /** Whether `subjectId` names a user or an agent. Left out when the subject can't be found. */
  subjectType?: 'user' | 'agent';
  subjectId: string;
  subjectDisplayName?: string;
  userAgent?: string;
  creationIp?: string;
  lastActiveIp?: string;
  authenticatedAt: string;
  createdAt: string;
  lastActiveAt: string;
  idleExpiresAt?: string;
  absoluteExpiresAt?: string;
  participants: SessionParticipant[];
}

/**
 * One page of sessions.
 *
 * @public
 */
export interface SessionListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  sessions: Session[];
}

/**
 * Whose sessions to list: one user's, the ones an agent signed in to as itself, or the ones an application has joined.
 *
 * @public
 */
export type SessionFilter = {userId: string} | {agentId: string} | {appId: string};

/**
 * What to revoke: one session, or every session of a user or an agent.
 *
 * @public
 */
export type SessionRevocationTarget = {sessionId: string} | {userId: string} | {agentId: string};

/**
 * The sessions a revocation ended, each reporting what ending it did for each application. Empty when there
 * was nothing to revoke.
 *
 * @public
 */
export interface SessionRevocationResponse {
  sessions: Session[];
}
