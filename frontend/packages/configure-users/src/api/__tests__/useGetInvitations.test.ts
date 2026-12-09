// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {waitFor, renderHook} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {InvitationListResponse} from '../../models/invitations';
import useGetInvitations from '../useGetInvitations';

const mockHttpRequest = vi.fn();

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {...actual, useConfig: () => ({getServerUrl: () => 'https://api.test.com'})};
});

const emptyList: InvitationListResponse = {totalResults: 0, startIndex: 1, count: 0, invitations: [], links: []};

async function requestedUrl(params?: Parameters<typeof useGetInvitations>[0]): Promise<URL> {
  const {result} = renderHook(() => useGetInvitations(params));
  await waitFor(() => expect(result.current.isSuccess).toBe(true));
  return new URL((mockHttpRequest.mock.calls[0][0] as {url: string}).url);
}

describe('useGetInvitations', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset().mockResolvedValue({data: emptyList});
  });

  it('sends no filter when nothing narrows the list', async () => {
    const url = await requestedUrl();

    expect(url.pathname).toBe('/users/invitations');
    expect(url.search).toBe('');
  });

  it('joins the unit, status and contact search into one filter', async () => {
    const url = await requestedUrl({ouId: 'ou-1', status: 'PENDING', contactPrefix: 'alex+1@', limit: 100});

    expect(url.searchParams.get('filter')).toBe(
      'ouId eq "ou-1" and status eq "PENDING" and contact.value sw "alex+1@"',
    );
    expect(url.searchParams.get('limit')).toBe('100');
  });

  it('drops double quotes from the search, and a search of only quotes', async () => {
    expect((await requestedUrl({contactPrefix: 'al"ex'})).searchParams.get('filter')).toBe('contact.value sw "alex"');
    mockHttpRequest.mockClear();
    expect((await requestedUrl({contactPrefix: '""'})).searchParams.get('filter')).toBeNull();
  });
});
