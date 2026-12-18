// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {AssertionConfig, LoginConsentConfig, OAuth2Config} from '@thunderid/configure-applications';
import type {AccessStatusReport} from '@thunderid/types';

/**
 * Kind of an agent a user registered for themselves, which acts only for that user.
 */
export const PERSONAL_AGENT_KIND = 'personal-assistant';

export type OAuthAgentConfig = OAuth2Config;

export interface AgentInboundAuthConfig {
  type: 'oauth2';
  config?: OAuthAgentConfig;
}

export type AgentLoginConsentConfig = LoginConsentConfig;

/**
 * Where an agent stands in its lifespan, derived by the server on every read.
 */
export type AgentLifespanPhase = 'UNBOUNDED' | 'ACTIVE' | 'EXPIRED';

export interface AgentLifespan {
  phase: AgentLifespanPhase;
}

/** What an agent owner's ID holds. */
export type AgentOwnerIdType = 'uuid' | 'email' | 'mobile';

/** Who is accountable for an agent. A local owner is an entity of this deployment. */
export interface AgentOwner {
  id: string;
  idType?: AgentOwnerIdType;
  /** Absent reads as local. */
  isLocal?: boolean;
  /**
   * Whether an owner managed in another identity system, named by an email address or mobile number, proved
   * control of it. Set by the server for such an owner only, and never sent.
   */
  verified?: boolean;
  /** When the owner proved control of its contact. Set by the server, absent while not verified, never sent. */
  verifiedAt?: string;
}

export interface Agent {
  id: string;
  ouId: string;
  /** The project the agent belongs to, if any. */
  projectId?: string;
  ouHandle?: string;
  type: string;
  display?: string;
  description?: string;
  logoUrl?: string;
  owner?: AgentOwner;
  /** The agent's kind, such as `personal-assistant`. Absent for an ordinary agent. */
  kind?: string;
  clientId?: string;
  attributes?: Record<string, unknown>;
  allowedUserTypes?: string[];
  allowedAgentTypes?: string[];
  inboundAuthConfig?: AgentInboundAuthConfig[];
  // Inbound-client fields the agent shares with applications. Populated only when an inbound
  // client row exists for the agent (i.e., create modes 2 or 3, not entity-only).
  authFlowId?: string;
  /** Device Grant flow used when this agent accepts the OAuth Device Code grant. */
  deviceGrantFlowId?: string;
  /** CIBA flow that notifies the user of a backchannel authentication request and asks for approval. */
  cibaFlowId?: string;
  registrationFlowId?: string;
  isRegistrationFlowEnabled?: boolean;
  assertion?: AssertionConfig;
  loginConsent?: AgentLoginConsentConfig;
  isReadOnly?: boolean;
  /** False for an agent shared into the organization unit it is read in, which that unit cannot change */
  isOwnedByOU?: boolean;
  /**
   * Effective access status, derived by the server at read time. Read-only.
   */
  status?: AccessStatusReport;
  /**
   * The RFC 3339 instant the agent's lifespan ends. Absent when it does not expire. On an edit, null
   * removes the end.
   */
  validUntil?: string | null;
  /**
   * Where the agent stands in its lifespan. Read-only.
   */
  lifespan?: AgentLifespan;
}

export interface BasicAgent {
  id: string;
  ouId: string;
  ouHandle?: string;
  type: string;
  display?: string;
  description?: string;
  logoUrl?: string;
  clientId?: string;
  /** The agent's kind, such as `personal-assistant`. Absent for an ordinary agent. */
  kind?: string;
  attributes?: Record<string, unknown>;
  isReadOnly?: boolean;
  /** False for an agent shared into the organization unit it is read in, which that unit cannot change */
  isOwnedByOU?: boolean;
  /**
   * Effective access status, derived by the server at read time. Read-only.
   */
  status?: AccessStatusReport;
  /**
   * The RFC 3339 instant the agent's lifespan ends. Absent when it does not expire. On an edit, null
   * removes the end.
   */
  validUntil?: string | null;
  /**
   * Where the agent stands in its lifespan. Read-only.
   */
  lifespan?: AgentLifespan;
}

export interface AgentListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  agents: BasicAgent[];
}

export interface CreateAgentRequest {
  /** Where the agent is placed. Without it, an agent created in a project is placed in the system organization unit. */
  ouId?: string;
  /** The project the agent belongs to. */
  projectId?: string;
  type: string;
  description?: string;
  logoUrl?: string;
  owner?: AgentOwner;
  attributes?: Record<string, unknown>;
  inboundAuthConfig?: AgentInboundAuthConfig[];
}

export interface UpdateAgentRequest {
  ouId?: string;
  type?: string;
  description?: string;
  logoUrl?: string;
  owner?: AgentOwner;
  /** Whether the agent acts on behalf of a user. Not stored; it selects the grant rules checked on save. */
  delegated?: boolean;
  attributes?: Record<string, unknown>;
  allowedUserTypes?: string[];
  allowedAgentTypes?: string[];
  inboundAuthConfig?: AgentInboundAuthConfig[];
  authFlowId?: string;
  deviceGrantFlowId?: string;
  cibaFlowId?: string;
  registrationFlowId?: string;
  isRegistrationFlowEnabled?: boolean;
  /** Absent leaves the lifespan unchanged; null removes its end. */
  validUntil?: string | null;
}

export interface AgentGroup {
  id: string;
  name: string;
  ouId: string;
}

export interface AgentGroupListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  groups: AgentGroup[];
}

export interface AgentRoleListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  roles: string[];
}
