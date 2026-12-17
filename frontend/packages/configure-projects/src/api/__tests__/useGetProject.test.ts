// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {waitFor} from '@testing-library/react';
import {renderHook} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {Project} from '../../models/project';

const mockHttpRequest = vi.fn();
vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({
    http: {request: mockHttpRequest},
  }),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => ({getServerUrl: () => 'https://localhost:8090'}),
  };
});

const {default: useGetProject} = await import('../useGetProject');

describe('useGetProject', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset();
  });

  it('reads the project from the project API', async () => {
    const project: Project = {
      id: 'p 1',
      handle: 'shop',
      displayName: 'Shop',
      managedTypes: ['app'],
      createdAt: '2026-10-01T00:00:00Z',
    };
    mockHttpRequest.mockResolvedValue({data: project});

    const {result} = renderHook(() => useGetProject('p 1'));

    await waitFor(() => expect(result.current.data).toEqual(project));
    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({url: 'https://localhost:8090/projects/p%201', method: 'GET'}),
    );
  });

  it('reports a failed read without retrying', async () => {
    mockHttpRequest.mockRejectedValue(new Error('down'));

    const {result} = renderHook(() => useGetProject('p1'));

    await waitFor(() => expect(result.current.error).toEqual(new Error('down')));
    expect(mockHttpRequest).toHaveBeenCalledTimes(1);
  });
});
