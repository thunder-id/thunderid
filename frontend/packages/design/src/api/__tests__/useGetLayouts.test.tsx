// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useConfig} from '@thunderid/contexts';
import {renderHook, waitFor} from '@thunderid/test-utils';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import DesignQueryKeys from '../../constants/design-query-keys';
import type {LayoutListResponse} from '../../models/responses';
import useGetLayouts from '../useGetLayouts';

const mockHttpRequest = vi.fn();

vi.mock('@thunderid/react', () => ({
  useThunderID: () => ({http: {request: mockHttpRequest}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: vi.fn(),
  };
});

const layoutList: LayoutListResponse = {
  totalResults: 1,
  startIndex: 1,
  count: 1,
  layouts: [{id: 'layout-1', handle: 'centered', displayName: 'Centered', projectId: 'project-1', layout: null}],
  links: [],
};

describe('useGetLayouts', () => {
  beforeEach(() => {
    mockHttpRequest.mockReset();
    vi.mocked(useConfig).mockReturnValue({
      getServerUrl: () => 'https://api.test.com',
    } as unknown as ReturnType<typeof useConfig>);
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('lists the layouts a page at a time', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: layoutList});

    const {result} = renderHook(() => useGetLayouts({limit: 10, offset: 20}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect(result.current.data).toEqual(layoutList);
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(callArgs.url).toBe('https://api.test.com/design/layouts?limit=10&offset=20');
  });

  it("lists only the given project's layouts", async () => {
    mockHttpRequest.mockResolvedValueOnce({data: layoutList});

    const {result, queryClient} = renderHook(() => useGetLayouts({projectId: 'project-1'}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(callArgs.url).toContain('projectId=project-1');
    expect(
      queryClient.getQueryCache().findAll({queryKey: [DesignQueryKeys.LAYOUTS, {projectId: 'project-1'}]}),
    ).toHaveLength(1);
  });

  it('lists the layouts outside every project without a project', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: layoutList});

    renderHook(() => useGetLayouts());

    await waitFor(() => {
      expect(mockHttpRequest).toHaveBeenCalledTimes(1);
    });
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(callArgs.url).not.toContain('projectId');
  });

  it('also lists the layouts of every project when asked', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: layoutList});

    renderHook(() => useGetLayouts({includeAll: true}));

    await waitFor(() => {
      expect(mockHttpRequest).toHaveBeenCalledTimes(1);
    });
    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(callArgs.url).toContain('includeAll=true');
  });

  it('reads and combines every page when asked', async () => {
    const page = (from: number, size: number): LayoutListResponse => ({
      totalResults: 3,
      startIndex: from + 1,
      count: size,
      layouts: Array.from({length: size}, (_, i) => {
        const index = from + i;
        return {id: `layout-${index}`, handle: `l${index}`, displayName: `L${index}`, layout: null};
      }),
      links: [],
    });
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValueOnce({data: page(0, 2)}).mockResolvedValueOnce({data: page(2, 1)});

    const {result} = renderHook(() => useGetLayouts({limit: 2, includeAll: true, fetchAllPages: true}));

    await waitFor(() => {
      expect(result.current.data?.layouts).toHaveLength(3);
    });
    expect(mockHttpRequest).toHaveBeenCalledTimes(2);
    expect((mockHttpRequest.mock.calls[1][0] as {url: string}).url).toContain('offset=2');
  });

  it('reads every page the largest the server allows when no limit is given', async () => {
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValueOnce({data: {totalResults: 0, startIndex: 1, count: 0, layouts: [], links: []}});

    const {result} = renderHook(() => useGetLayouts({fetchAllPages: true}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).toContain('limit=100');
  });

  it('reads the default page when it reads one page and no limit is given', async () => {
    mockHttpRequest.mockReset();
    mockHttpRequest.mockResolvedValueOnce({data: {totalResults: 0, startIndex: 1, count: 0, layouts: [], links: []}});

    const {result} = renderHook(() => useGetLayouts());

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect((mockHttpRequest.mock.calls[0][0] as {url: string}).url).toContain('limit=30');
  });
});
