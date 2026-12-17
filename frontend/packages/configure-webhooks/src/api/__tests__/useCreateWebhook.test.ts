// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderHook, waitFor} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {WebhookWithSecret} from '../../models/webhook';
import useCreateWebhook from '../useCreateWebhook';

const mockHttpRequest = vi.fn();
vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useConfig: () => ({getServerUrl: () => 'https://localhost:8090'}),
  useToast: () => ({showToast: vi.fn()}),
}));

const created: WebhookWithSecret = {
  id: 'w1',
  name: 'CRM sync',
  url: 'https://example.com/hooks',
  eventTypes: ['user.create'],
  status: 'enabled',
  createdAt: '2026-12-01T00:00:00Z',
  updatedAt: '2026-12-01T00:00:00Z',
  secret: 'whsec_c2VjcmV0',
};

describe('useCreateWebhook', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset();
  });

  it('posts the subscription and returns it with its secret', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: created});
    const {result} = renderHook(() => useCreateWebhook());

    const request = {name: 'CRM sync', url: 'https://example.com/hooks', eventTypes: ['user.create']};
    result.current.mutate(request);

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data).toEqual(created);
    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({
        url: 'https://localhost:8090/webhook-subscriptions',
        method: 'POST',
        data: request,
      }),
    );
  });
});
