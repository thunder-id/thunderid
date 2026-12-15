// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryClient, QueryClientProvider} from '@tanstack/react-query';
import {renderHook, waitFor} from '@testing-library/react';
import type {JSX, ReactNode} from 'react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import useCurrentOrganization from '../useCurrentOrganization';

const profile: Record<string, unknown> = {};
let signedIn = true;
const getOrganizationUnit = vi.fn();

vi.mock('@thunderid/react', () => ({
  getOrganizationUnit: (config: {ouId: string}): unknown => getOrganizationUnit(config),
  useManagementRequestConfig: () => ({baseUrl: 'https://localhost:8090'}),
  // Signed out, the SDK has no profile.
  useUser: () => ({flattenedProfile: signedIn ? profile : null}),
}));

const wrapper = ({children}: {children: ReactNode}): JSX.Element => (
  <QueryClientProvider client={new QueryClient({defaultOptions: {queries: {retry: false}}})}>
    {children}
  </QueryClientProvider>
);

describe('useCurrentOrganization', () => {
  beforeEach(() => {
    for (const key of Object.keys(profile)) delete profile[key];
    getOrganizationUnit.mockReset();
    signedIn = true;
  });

  it("takes the organization unit's id, name and handle from the profile, without a request", () => {
    Object.assign(profile, {ouId: 'ou-1', ouName: 'Acme Corp', ouHandle: 'acme'});

    expect(renderHook(() => useCurrentOrganization(), {wrapper}).result.current).toEqual({
      organization: {id: 'ou-1', name: 'Acme Corp', handle: 'acme'},
      isLoading: false,
    });
    expect(getOrganizationUnit).not.toHaveBeenCalled();
  });

  it('shows the handle when the profile carries no display name', () => {
    Object.assign(profile, {ouId: 'ou-1', ouHandle: 'acme'});

    expect(renderHook(() => useCurrentOrganization(), {wrapper}).result.current.organization).toEqual({
      id: 'ou-1',
      name: 'acme',
      handle: 'acme',
    });
  });

  it('looks the organization unit up by its ID when the profile carries no handle', async () => {
    profile.ouId = 'ou-1';
    getOrganizationUnit.mockResolvedValue({id: 'ou-1', handle: 'default', name: 'Default'});

    const {result} = renderHook(() => useCurrentOrganization(), {wrapper});

    expect(result.current).toEqual({organization: undefined, isLoading: true});
    await waitFor(() =>
      expect(result.current).toEqual({
        organization: {id: 'ou-1', name: 'Default', handle: 'default'},
        isLoading: false,
      }),
    );
    expect(getOrganizationUnit).toHaveBeenCalledWith({baseUrl: 'https://localhost:8090', ouId: 'ou-1'});
  });

  it('leaves the handle empty, not made up, when the organization unit cannot be read', async () => {
    Object.assign(profile, {ouId: 'ou-1', ouName: 'Acme Corp'});
    getOrganizationUnit.mockRejectedValue(new Error('forbidden'));

    const {result} = renderHook(() => useCurrentOrganization(), {wrapper});

    await waitFor(() => expect(result.current.organization).toEqual({id: 'ou-1', name: 'Acme Corp', handle: ''}));
  });

  it('names no organization while signed out, and reads nothing', () => {
    signedIn = false;
    profile.ouId = 'ou-1';

    expect(renderHook(() => useCurrentOrganization(), {wrapper}).result.current).toEqual({
      organization: undefined,
      isLoading: false,
    });
    expect(getOrganizationUnit).not.toHaveBeenCalled();
  });

  it('names no organization when the profile carries none, or only blank claims', () => {
    expect(renderHook(() => useCurrentOrganization(), {wrapper}).result.current).toEqual({
      organization: undefined,
      isLoading: false,
    });

    Object.assign(profile, {ouId: ' ', ouName: '', ouHandle: '  '});
    expect(renderHook(() => useCurrentOrganization(), {wrapper}).result.current).toEqual({
      organization: undefined,
      isLoading: false,
    });
    expect(getOrganizationUnit).not.toHaveBeenCalled();
  });
});
