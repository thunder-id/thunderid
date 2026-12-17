// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {waitFor} from '@testing-library/react';
import {renderHook} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, afterEach, vi} from 'vitest';

const mockHttpRequest = vi.fn();
vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

const mockGetServerUrl = vi.fn<() => string>(() => 'https://localhost:8090');
vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => ({getServerUrl: mockGetServerUrl}),
  };
});

const {default: useDeleteResourceServer} = await import('../useDeleteResourceServer');

describe('useDeleteResourceServer', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('DELETEs the resource server', async () => {
    mockHttpRequest.mockResolvedValue({});
    const {result} = renderHook(() => useDeleteResourceServer());

    result.current.mutate('rs-1');

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({url: 'https://localhost:8090/resource-servers/rs-1', method: 'DELETE'}),
    );
  });

  it('refreshes the resource servers and the default resource server setting on success', async () => {
    mockHttpRequest.mockResolvedValue({});
    const {result, queryClient} = renderHook(() => useDeleteResourceServer());
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');

    result.current.mutate('rs-1');

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(invalidate).toHaveBeenCalledWith({queryKey: ['resource-servers']});
    expect(invalidate).toHaveBeenCalledWith({queryKey: ['server-config', 'defaultResourceServer']});
  });

  it('leaves the cached default as it is when the delete fails', async () => {
    mockHttpRequest.mockRejectedValue(new Error('nope'));
    const {result, queryClient} = renderHook(() => useDeleteResourceServer());
    const invalidate = vi.spyOn(queryClient, 'invalidateQueries');

    result.current.mutate('rs-1');

    await waitFor(() => {
      expect(result.current.error?.message).toBe('nope');
    });

    expect(invalidate).not.toHaveBeenCalled();
  });
});
