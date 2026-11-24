// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {AdministrationModes, useAdministrationOperation, useCapabilitiesContext} from '@thunderid/contexts';
import {useGetAdministrationFlowHandle} from '@thunderid/hooks';
import {AdministrationFlowConfigKey} from '@thunderid/utils';
import {useTranslation} from 'react-i18next';
import type {Agent, AgentOwner} from '../models/agent';
import {isOwnerUnsaved} from '../utils/externalOwner';

/**
 * Whether the Console offers to send a credential reset link for an agent, and why it is held for it.
 */
export interface AgentCredentialResetLink {
  /**
   * Handle of the flow to start, or an empty string when the action is not offered.
   */
  handle: string;
  /**
   * Why the agent's credential cannot be reset by link, or an empty string when it can.
   */
  heldReason: string;
}

/**
 * Offers the agent credential reset link only where administration runs through flows, to operators who can
 * update agents and read the server configuration, and when the server configures the flow. The link goes to
 * the agent's owner, never to the agent. The flow refuses a suspended or expired agent, and an agent without
 * an owner it can email or with an external owner who is not verified, so the caller disables the action with the
 * held reason. An owner change that is not saved holds it too, since the link goes to the saved owner and saving
 * another one voids it. Whether a local owner has an email address is known only to the server, which refuses the reset
 * when it has none.
 *
 * @param agent - The agent's status and owner
 * @param editedOwner - The owner chosen on the page, when it was changed
 * @returns The configured handle and the held reason for the agent
 */
export default function useAgentCredentialResetLink(
  agent: Pick<Agent, 'status' | 'owner'>,
  editedOwner?: AgentOwner,
): AgentCredentialResetLink {
  const {t} = useTranslation('agents');
  const {can} = useCapabilitiesContext();
  const mode = useAdministrationOperation('agents', 'resetCredential');
  // The handle comes from the server configuration, so an operator who cannot read it is not offered the
  // action, even when another session left the handle in the query cache.
  const offered = mode === AdministrationModes.FLOW && can('agent', 'update') && can('serverconfig', 'view');
  const {data: handle} = useGetAdministrationFlowHandle(
    AdministrationFlowConfigKey.ADMIN_AGENT_CREDENTIAL_RESET,
    offered,
  );

  const {status, owner} = agent;
  let heldReason = '';
  if (status?.value === 'SUSPENDED') {
    heldReason = t('agents:credentialResetLink.heldSuspended', 'Unsuspend the agent to send a reset link.');
  } else if (status?.value === 'EXPIRED') {
    heldReason = t(
      'agents:credentialResetLink.heldExpired',
      "This agent's lifespan has ended, so a reset link cannot be sent.",
    );
  } else if (isOwnerUnsaved(owner, editedOwner)) {
    heldReason = t('agents:credentialResetLink.heldOwnerUnsaved', 'Save the new owner before you send a reset link.');
  } else if (!owner || (owner.isLocal === false && owner.idType !== 'email')) {
    heldReason = t(
      'agents:credentialResetLink.heldNoOwnerAddress',
      "The reset link goes to the agent's owner, and this agent has no owner with an email address to send it to.",
    );
  } else if (owner.isLocal === false && !owner.verified) {
    heldReason = t(
      'agents:credentialResetLink.heldOwnerUnverified',
      "The agent's external owner has not verified their email address. Send them a verification link from the Advanced tab first.",
    );
  }

  return {handle: offered && handle ? handle : '', heldReason};
}
