// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderHook, waitFor} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import useGetCredentialIssuers from '../useGetCredentialIssuers';

const {mockHttpRequest} = vi.hoisted(() => ({mockHttpRequest: vi.fn()}));

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {...actual, useConfig: () => ({getServerUrl: () => 'https://api.test.com'})};
});

describe('useGetCredentialIssuers', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValue({data: {connections: [{id: 'i1', name: 'National ID'}]}});
  });

  it('lists the most credential issuers a page holds without an organization unit', async () => {
    const {result} = renderHook(() => useGetCredentialIssuers());

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(result.current.data).toEqual([{id: 'i1', name: 'National ID'}]);
    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({url: 'https://api.test.com/connections?category=credential-issuer&limit=100'}),
    );
  });

  it('lists only the credential issuers an organization unit owns or was shared', async () => {
    const {result} = renderHook(() => useGetCredentialIssuers('ou-1'));

    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    const {url} = mockHttpRequest.mock.calls[0][0] as {url: string};
    expect(new URL(url).searchParams.get('filter')).toBe('ouId eq "ou-1"');
  });
});
