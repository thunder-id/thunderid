// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {waitFor, renderHook} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {ThemeListResponse} from '../../models/responses';
import useGetThemes from '../useGetThemes';

const {mockHttpRequest} = vi.hoisted(() => ({mockHttpRequest: vi.fn()}));

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => ({getServerUrl: () => 'https://api.test.com'}),
  };
});

describe('useGetThemes', () => {
  const themeList: ThemeListResponse = {
    totalResults: 1,
    startIndex: 1,
    count: 1,
    themes: [{id: 'theme-1', handle: 'classic', displayName: 'Classic', projectId: 'project-1'}],
    links: [],
  };

  beforeEach(() => {
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValue({data: themeList});
  });

  it('should list only the themes of the given project', async () => {
    const {result} = renderHook(() => useGetThemes({projectId: 'project-1'}));

    await waitFor(() => {
      expect(result.current.data).toEqual(themeList);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).toBe(
      'https://api.test.com/design/themes?limit=30&offset=0&projectId=project-1',
    );
  });

  it('should list the themes outside every project without a project', async () => {
    const {result} = renderHook(() => useGetThemes());

    await waitFor(() => {
      expect(result.current.data).toEqual(themeList);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).not.toContain('projectId');
  });

  it('should also list the themes of every project when asked', async () => {
    const {result} = renderHook(() => useGetThemes({includeAll: true}));

    await waitFor(() => {
      expect(result.current.data).toEqual(themeList);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).toBe(
      'https://api.test.com/design/themes?limit=30&offset=0&includeAll=true',
    );
  });

  it('reads and combines every page when asked', async () => {
    const page = (from: number, size: number): ThemeListResponse => ({
      totalResults: 3,
      startIndex: from + 1,
      count: size,
      themes: Array.from({length: size}, (_, i) => {
        const index = from + i;
        return {id: `theme-${index}`, handle: `t${index}`, displayName: `T${index}`};
      }),
      links: [],
    });
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValueOnce({data: page(0, 2)}).mockResolvedValueOnce({data: page(2, 1)});

    const {result} = renderHook(() => useGetThemes({limit: 2, includeAll: true, fetchAllPages: true}));

    await waitFor(() => {
      expect(result.current.data?.themes).toHaveLength(3);
    });
    expect(mockHttpRequest).toHaveBeenCalledTimes(2);
    expect((mockHttpRequest.mock.calls[1][0] as {url: string}).url).toContain('offset=2');
  });

  it('reads every page the largest the server allows when no limit is given', async () => {
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValueOnce({data: {totalResults: 0, startIndex: 1, count: 0, themes: [], links: []}});

    const {result} = renderHook(() => useGetThemes({fetchAllPages: true}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).toContain('limit=100');
  });

  it('reads the default page when it reads one page and no limit is given', async () => {
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValueOnce({data: {totalResults: 0, startIndex: 1, count: 0, themes: [], links: []}});

    const {result} = renderHook(() => useGetThemes());

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).toContain('limit=30');
  });
});
