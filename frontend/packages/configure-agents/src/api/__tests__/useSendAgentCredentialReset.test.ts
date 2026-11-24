// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {waitFor, renderHook} from '@thunderid/test-utils';
import {FlowExecutionFailure} from '@thunderid/utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import useSendAgentCredentialReset from '../useSendAgentCredentialReset';

const mockHttpRequest = vi.fn();

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

const mockShowToast = vi.fn();

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => ({getServerUrl: () => 'https://api.test.com'}),
    useToast: () => ({showToast: mockShowToast}),
  };
});

async function send(): Promise<ReturnType<typeof useSendAgentCredentialReset>> {
  const {result} = renderHook(() => useSendAgentCredentialReset());

  result.current.mutate({agentId: 'agent-1', credential: 'pin', label: 'PIN', handle: 'custom-reset-flow'});
  await waitFor(() => expect(result.current.isIdle).toBe(false));
  await waitFor(() => expect(result.current.isPending).toBe(false));

  return result.current;
}

describe('useSendAgentCredentialReset', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset();
    mockShowToast.mockReset();
  });

  it('starts the configured flow verbosely for the agent and credential', async () => {
    mockHttpRequest.mockResolvedValue({
      data: {flowStatus: 'INCOMPLETE', executionId: 'exec-1', data: {additionalData: {emailSent: 'true'}}},
    });

    const result = await send();

    expect(result.isSuccess).toBe(true);
    expect(mockShowToast).toHaveBeenCalledWith(
      "Reset link sent to the agent's owner. PIN no longer works until the owner sets a new one.",
      'success',
    );
    expect(mockHttpRequest).toHaveBeenCalledTimes(1);
    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({
        url: 'https://api.test.com/flow/execute',
        method: 'POST',
        data: {
          flowType: 'ADMIN_INITIATED',
          handle: 'custom-reset-flow',
          inputs: {subject: 'agent-1', credential: 'pin'},
          verbose: true,
        },
      }),
    );
  });

  it.each([
    {
      name: 'a paused flow that sent nothing',
      data: {flowStatus: 'INCOMPLETE', data: {additionalData: {emailSent: 'false'}}},
    },
    {name: 'a flow that asks for more input', data: {flowStatus: 'INCOMPLETE', data: {}}},
    {name: 'a completed flow', data: {flowStatus: 'COMPLETE', data: {additionalData: {emailSent: 'true'}}}},
  ])('fails on $name', async ({data}) => {
    mockHttpRequest.mockResolvedValue({data});

    const result = await send();

    expect(result.isError).toBe(true);
    expect(result.error).toBeInstanceOf(FlowExecutionFailure);
    expect(mockShowToast).not.toHaveBeenCalled();
  });

  it('carries the code of the step that refused', async () => {
    mockHttpRequest.mockResolvedValue({
      data: {flowStatus: 'ERROR', error: {code: 'AGT-1070', message: {defaultValue: 'Owner address unavailable'}}},
    });

    const result = await send();

    expect(result.isError).toBe(true);
    expect((result.error as FlowExecutionFailure).code).toBe('AGT-1070');
  });

  it('fails when the request fails', async () => {
    mockHttpRequest.mockRejectedValue(new Error('Request failed with status code 500'));

    const result = await send();

    expect(result.isError).toBe(true);
    expect(result.error?.message).toBe('Request failed with status code 500');
  });
});
