// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryClient} from '@tanstack/react-query';
import {renderHook, waitFor} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {CapabilitiesResponse} from '../useCapabilities';

const mockHttpRequest = vi.fn();
let mockPermissions: string[] = ['system:app'];
let mockOuId = 'ou-1';
let mockIsSignedIn = true;
vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({
    http: {request: mockHttpRequest},
    isSignedIn: mockIsSignedIn,
  }),
  useGrantedPermissions: () => ({permissions: mockPermissions, isLoading: false}),
  useUser: () => ({flattenedProfile: {ouId: mockOuId}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => ({getServerUrl: () => 'https://localhost:8090'}),
  };
});

const {default: useCapabilities} = await import('../useCapabilities');

describe('useCapabilities', () => {
  const response: CapabilitiesResponse = {
    scope: {type: 'ou', ouId: 'ou-1'},
    resources: {app: {view: true, create: false, update: true, delete: false}},
  };

  beforeEach(() => {
    mockHttpRequest.mockReset();
    mockPermissions = ['system:app'];
    mockOuId = 'ou-1';
    mockIsSignedIn = true;
  });

  it('answers from GET /capabilities', async () => {
    mockHttpRequest.mockResolvedValue({data: response});
    const {result} = renderHook(() => useCapabilities());

    await waitFor(() => {
      expect(result.current.isLoading).toBe(false);
    });

    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({url: 'https://localhost:8090/capabilities', method: 'GET'}),
    );
    expect(result.current.can('app')).toBe(true);
    expect(result.current.can('app', 'update')).toBe(true);
    expect(result.current.can('app', 'create')).toBe(false);
    expect(result.current.can('flow')).toBe(false);
  });

  it('reports whether the deployment requires projects', async () => {
    mockHttpRequest.mockResolvedValue({data: {...response, projects: {required: true}}});
    const {result} = renderHook(() => useCapabilities());

    await waitFor(() => {
      expect(result.current.projectsRequired).toBe(true);
    });
  });

  it('treats projects as optional when the server does not say', async () => {
    mockHttpRequest.mockResolvedValue({data: response});
    const {result} = renderHook(() => useCapabilities());

    await waitFor(() => {
      expect(result.current.isLoading).toBe(false);
    });

    expect(result.current.projectsRequired).toBe(false);
  });

  it('waits for sign-in before reading', () => {
    mockIsSignedIn = false;
    const {result} = renderHook(() => useCapabilities());

    expect(mockHttpRequest).not.toHaveBeenCalled();
    expect(result.current.isLoading).toBe(true);
    expect(result.current.can('app')).toBe(false);
  });

  it('allows nothing while loading', () => {
    mockHttpRequest.mockReturnValue(new Promise(() => undefined));
    const {result} = renderHook(() => useCapabilities());

    expect(result.current.isLoading).toBe(true);
    expect(result.current.can('app')).toBe(false);
  });

  it('allows nothing when the capabilities cannot be read', async () => {
    mockHttpRequest.mockRejectedValue(new Error('boom'));
    const queryClient = new QueryClient({defaultOptions: {queries: {retryDelay: 0}}});
    const {result} = renderHook(() => useCapabilities(), {queryClient});

    await waitFor(() => {
      expect(result.current.isLoading).toBe(false);
    });
    expect(result.current.can('app')).toBe(false);
    expect(mockHttpRequest).toHaveBeenCalledTimes(2);
  });

  it('reads the capabilities again for a token with other scopes or another organization unit', async () => {
    mockHttpRequest.mockResolvedValue({data: response});
    const {result, rerender} = renderHook(() => useCapabilities());
    await waitFor(() => {
      expect(result.current.isLoading).toBe(false);
    });

    mockPermissions = ['system:app', 'system:flow:view'];
    rerender();
    await waitFor(() => {
      expect(mockHttpRequest).toHaveBeenCalledTimes(2);
    });

    mockOuId = 'ou-2';
    rerender();
    await waitFor(() => {
      expect(mockHttpRequest).toHaveBeenCalledTimes(3);
    });
  });

  it('reports a failed read and reads again on retry', async () => {
    mockHttpRequest.mockRejectedValue(new Error('unavailable'));
    const {result} = renderHook(() => useCapabilities());

    await waitFor(
      () => {
        expect(result.current.error).toBeInstanceOf(Error);
      },
      {timeout: 3000},
    );
    expect(result.current.isLoading).toBe(false);
    expect(result.current.can('app')).toBe(false);

    mockHttpRequest.mockResolvedValue({data: response});
    result.current.retry?.();

    await waitFor(() => {
      expect(result.current.can('app')).toBe(true);
    });
    expect(result.current.error).toBeNull();
  });

  it('keeps the last answer while a new token is read', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: response});
    const {result, rerender} = renderHook(() => useCapabilities());
    await waitFor(() => {
      expect(result.current.isLoading).toBe(false);
    });

    mockHttpRequest.mockReturnValue(new Promise(() => undefined));
    mockPermissions = ['system:app', 'system:flow:view'];
    rerender();

    await waitFor(() => {
      expect(mockHttpRequest).toHaveBeenCalledTimes(2);
    });
    expect(result.current.isLoading).toBe(false);
    expect(result.current.can('app', 'update')).toBe(true);
  });
});
