// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {AdministrationModes} from '@thunderid/contexts';
import {renderHook} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {Agent} from '../../models/agent';
import useAgentCredentialResetLink from '../useAgentCredentialResetLink';

let administrationOperation: unknown = AdministrationModes.FLOW;
let canUpdate = true;
let canReadServerConfig = true;
let configuredHandle: string | undefined = 'custom-agent-reset-flow';
const mockUseGetAdministrationFlowHandle = vi.fn<(configKey: string, enabled: boolean) => void>();

vi.mock('@thunderid/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/hooks')>()),
  useGetAdministrationFlowHandle: (configKey: string, enabled: boolean) => {
    mockUseGetAdministrationFlowHandle(configKey, enabled);
    return {data: enabled ? configuredHandle : undefined};
  },
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useAdministrationOperation: () => administrationOperation,
    useCapabilitiesContext: () => ({
      can: (resource: string, action = 'view') =>
        (canUpdate && resource === 'agent' && action === 'update') ||
        (canReadServerConfig && resource === 'serverconfig' && action === 'view'),
    }),
  };
});

const localOwner: Agent['owner'] = {id: 'owner-1', idType: 'uuid', isLocal: true};

describe('useAgentCredentialResetLink', () => {
  beforeEach(() => {
    administrationOperation = AdministrationModes.FLOW;
    canUpdate = true;
    canReadServerConfig = true;
    configuredHandle = 'custom-agent-reset-flow';
    mockUseGetAdministrationFlowHandle.mockReset();
  });

  it('offers the agent flow the server configures', () => {
    const {result} = renderHook(() => useAgentCredentialResetLink({owner: localOwner}));

    expect(result.current).toEqual({handle: 'custom-agent-reset-flow', heldReason: ''});
    expect(mockUseGetAdministrationFlowHandle).toHaveBeenCalledWith('adminAgentCredentialResetFlow', true);
  });

  it.each([
    {name: 'no flow is configured', setUp: () => (configuredHandle = '')},
    {name: 'the handle is still loading', setUp: () => (configuredHandle = undefined)},
  ])('offers nothing while $name', ({setUp}) => {
    setUp();
    const {result} = renderHook(() => useAgentCredentialResetLink({owner: localOwner}));

    expect(result.current.handle).toBe('');
  });

  it.each([
    {name: 'the operator cannot update agents', setUp: () => (canUpdate = false)},
    {name: 'the operator cannot read the server configuration', setUp: () => (canReadServerConfig = false)},
    {name: 'agent administration runs natively', setUp: () => (administrationOperation = AdministrationModes.NATIVE)},
  ])('neither offers nor reads the flow when $name', ({setUp}) => {
    setUp();
    const {result} = renderHook(() => useAgentCredentialResetLink({owner: localOwner}));

    expect(result.current.handle).toBe('');
    expect(mockUseGetAdministrationFlowHandle).toHaveBeenCalledWith('adminAgentCredentialResetFlow', false);
  });

  it.each([
    {
      name: 'a suspended agent',
      agent: {status: {value: 'SUSPENDED'}, owner: localOwner},
      reason: 'Unsuspend the agent to send a reset link.',
    },
    {
      name: 'an expired agent',
      agent: {status: {value: 'EXPIRED'}, owner: localOwner},
      reason: "This agent's lifespan has ended, so a reset link cannot be sent.",
    },
    {
      name: 'an agent without an owner',
      agent: {},
      reason:
        "The reset link goes to the agent's owner, and this agent has no owner with an email address to send it to.",
    },
    {
      name: 'an external owner identified by mobile',
      agent: {owner: {id: '+94771234567', idType: 'mobile', isLocal: false}},
      reason:
        "The reset link goes to the agent's owner, and this agent has no owner with an email address to send it to.",
    },
    {
      name: 'a verified external owner identified by email',
      agent: {owner: {id: 'o@example.com', idType: 'email', isLocal: false, verified: true}},
      reason: '',
    },
    {
      name: 'an unverified external owner identified by email',
      agent: {owner: {id: 'o@example.com', idType: 'email', isLocal: false, verified: false}},
      reason:
        "The agent's external owner has not verified their email address. Send them a verification link from the Advanced tab first.",
    },
    {name: 'an owner that does not say whether it is local', agent: {owner: {id: 'owner-1'}}, reason: ''},
    {
      name: 'an external owner identified by uuid',
      agent: {owner: {id: 'subject-1', idType: 'uuid', isLocal: false}},
      reason:
        "The reset link goes to the agent's owner, and this agent has no owner with an email address to send it to.",
    },
    {name: 'a locked agent with a local owner', agent: {status: {value: 'LOCKED'}, owner: localOwner}, reason: ''},
  ])('holds $name with "$reason"', ({agent, reason}) => {
    const {result} = renderHook(() => useAgentCredentialResetLink(agent as Pick<Agent, 'status' | 'owner'>));

    expect(result.current.heldReason).toBe(reason);
  });

  it.each([
    {name: 'another local owner', edited: {id: 'owner-2', idType: 'uuid', isLocal: true}, held: true},
    {name: 'an external owner', edited: {id: 'o@example.com', idType: 'email', isLocal: false}, held: true},
    {name: 'the saved owner again', edited: {...localOwner}, held: false},
  ])('holds the link while the owner is changed to $name: $held', ({edited, held}) => {
    const {result} = renderHook(() => useAgentCredentialResetLink({owner: localOwner}, edited as Agent['owner']));

    expect(result.current.heldReason).toBe(held ? 'Save the new owner before you send a reset link.' : '');
  });
});
