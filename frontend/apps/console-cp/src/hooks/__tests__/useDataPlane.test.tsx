// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {act, renderHook} from '@testing-library/react';
import type {ReactNode} from 'react';
import {MemoryRouter} from 'react-router';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import useDataPlane, {chooseDataPlane, isDataPlanePath} from '../useDataPlane';

let mockGateways: {
  data?: {id: string; name?: string; baseUrl: string; isDefault?: boolean}[];
  isPending: boolean;
  isError: boolean;
  error?: Error;
  refetch?: () => void;
};
vi.mock('@thunderid/configure-gateways', () => ({useGetGateways: () => mockGateways}));

const at = (path: string) =>
  function Wrapper({children}: {children: ReactNode}) {
    return <MemoryRouter initialEntries={[path]}>{children}</MemoryRouter>;
  };

describe('isDataPlanePath', () => {
  it.each([
    '/applications',
    '/applications/app-1',
    '/users/add',
    '/agent-types',
    '/connections/google/configure',
    '/organization-units/ou-1',
    '/notification-templates/email',
    '/design/themes/t-1',
    '/settings',
    '/project/shop/flows',
    '/project/my%20shop/applications',
  ])('works on what the default runtime holds: %s', (path) => {
    expect(isDataPlanePath(path)).toBe(true);
  });

  it.each([
    '/',
    '/home',
    '/projects',
    '/gateways',
    '/gateways/gw-1',
    '/deploy',
    '/project/shop',
    '/project',
    '/import-export',
    '/export',
    '/import-configuration/validate',
    '/project/shop/import-export',
    '/project/shop/export',
    '/project/shop/import-configuration/summary',
  ])('works on what only this deployment holds: %s', (path) => {
    expect(isDataPlanePath(path)).toBe(false);
  });
});

describe('useDataPlane', () => {
  beforeEach(() => {
    chooseDataPlane(undefined);
    mockGateways = {
      data: [
        {id: 'gw-other', baseUrl: 'https://other.example.com'},
        {id: 'gw-1', name: 'dp', baseUrl: 'https://dp.example.com/', isDefault: true},
      ],
      isPending: false,
      isError: false,
    };
  });

  it('resolves the default runtime, whatever else is registered', () => {
    const {result} = renderHook(() => useDataPlane(), {wrapper: at('/applications')});

    expect(result.current).toEqual({
      active: true,
      status: 'ready',
      gatewayId: 'gw-1',
      name: 'dp',
      serverUrl: 'https://dp.example.com',
      isDefault: true,
    });
  });

  it('resolves the runtime chosen, and follows a new choice', () => {
    chooseDataPlane('gw-other');
    const {result} = renderHook(() => useDataPlane(), {wrapper: at('/applications')});

    expect(result.current).toMatchObject({
      gatewayId: 'gw-other',
      serverUrl: 'https://other.example.com',
      isDefault: false,
    });

    act(() => chooseDataPlane(undefined));
    expect(result.current).toMatchObject({gatewayId: 'gw-1', serverUrl: 'https://dp.example.com', isDefault: true});
  });

  it('falls back to the default runtime when the one chosen is no longer registered', () => {
    chooseDataPlane('gw-removed');

    expect(renderHook(() => useDataPlane(), {wrapper: at('/applications')}).result.current.gatewayId).toBe('gw-1');
  });

  it('says whether the open page works on the default runtime, at the organization or in a project', () => {
    expect(renderHook(() => useDataPlane(), {wrapper: at('/roles')}).result.current.active).toBe(true);
    expect(renderHook(() => useDataPlane(), {wrapper: at('/project/shop/roles')}).result.current.active).toBe(true);
    expect(renderHook(() => useDataPlane(), {wrapper: at('/deploy')}).result.current.active).toBe(false);
  });

  it('is loading until the runtimes are known', () => {
    mockGateways = {isPending: true, isError: false};

    expect(renderHook(() => useDataPlane(), {wrapper: at('/applications')}).result.current).toEqual({
      active: true,
      status: 'loading',
    });
  });

  it('is unavailable without a default runtime', () => {
    mockGateways.data = [{id: 'gw-other', baseUrl: 'https://other.example.com'}];
    expect(renderHook(() => useDataPlane(), {wrapper: at('/applications')}).result.current.status).toBe('unavailable');
  });

  it('is an error, which can be retried, when the runtimes cannot be read', () => {
    const refetch = vi.fn();
    mockGateways = {isPending: false, isError: true, error: new Error('down'), refetch};
    const {result} = renderHook(() => useDataPlane(), {wrapper: at('/applications')});

    expect(result.current.status).toBe('error');
    expect(result.current.error?.message).toBe('down');
    result.current.retry?.();
    expect(refetch).toHaveBeenCalled();
  });

  it('stays ready when a background read fails but the runtimes were already read', () => {
    mockGateways.isError = true;
    mockGateways.error = new Error('down');

    expect(renderHook(() => useDataPlane(), {wrapper: at('/applications')}).result.current.status).toBe('ready');
  });
});
