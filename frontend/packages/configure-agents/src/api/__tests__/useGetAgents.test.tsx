// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {waitFor, renderHook} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, afterEach, vi} from 'vitest';
import type {AgentListResponse} from '../../models/agent';
import useGetAgents from '../useGetAgents';

vi.mock('@thunderid/react', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/react')>()),
  useThunderID: vi.fn(),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: vi.fn(),
  };
});

vi.mock('@thunderid/configure-projects', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-projects')>()),
  useProjectScope: vi.fn(() => ({})),
}));

const {useThunderID} = await import('@thunderid/react');
const {useConfig} = await import('@thunderid/contexts');
const {useProjectScope} = await import('@thunderid/configure-projects');

describe('useGetAgents', () => {
  let mockHttpRequest: ReturnType<typeof vi.fn>;

  const mockResponse: AgentListResponse = {
    totalResults: 2,
    startIndex: 1,
    count: 2,
    agents: [
      {
        id: '550e8400-e29b-41d4-a716-446655440000',
        ouId: '111e8400-e29b-41d4-a716-446655440000',
        type: 'default',
        display: 'Billing Service',
      },
      {
        id: '660e8400-e29b-41d4-a716-446655440001',
        ouId: '111e8400-e29b-41d4-a716-446655440000',
        type: 'default',
        display: 'Reports Service',
      },
    ],
  };

  beforeEach(() => {
    mockHttpRequest = vi.fn();

    vi.mocked(useThunderID).mockReturnValue({
      http: {request: mockHttpRequest},
    } as unknown as ReturnType<typeof useThunderID>);

    vi.mocked(useConfig).mockReturnValue({
      getServerUrl: () => 'https://api.test.com',
    } as ReturnType<typeof useConfig>);
    vi.mocked(useProjectScope).mockReturnValue({});
  });

  it('should scope the list to the selected project', async () => {
    vi.mocked(useProjectScope).mockReturnValue({projectId: 'project-1'});
    mockHttpRequest.mockResolvedValueOnce({data: mockResponse});

    const {result} = renderHook(() => useGetAgents());

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(callArgs.url).toContain('projectId=project-1');
  });

  it('should not scope the list without a selected project', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: mockResponse});

    renderHook(() => useGetAgents());

    await waitFor(() => {
      expect(mockHttpRequest).toHaveBeenCalledTimes(1);
    });

    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(callArgs.url).not.toContain('projectId');
  });

  it('should ask for the agents of every project when includeAll is set', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: mockResponse});

    const {result} = renderHook(() => useGetAgents({includeAll: true}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });
    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({url: 'https://api.test.com/agents?limit=30&offset=0&include=display&includeAll=true'}),
    );
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('should initialize with loading state', () => {
    mockHttpRequest.mockReturnValue(new Promise(() => null));

    const {result} = renderHook(() => useGetAgents());

    expect(result.current.isLoading).toBe(true);
    expect(result.current.data).toBeUndefined();
    expect(result.current.error).toBeNull();
  });

  it('should successfully fetch agents list with default pagination', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: mockResponse});

    const {result} = renderHook(() => useGetAgents());

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(result.current.data).toEqual(mockResponse);
    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({
        url: 'https://api.test.com/agents?limit=30&offset=0&include=display',
        method: 'GET',
      }),
    );
  });

  it('should pass custom pagination params', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: mockResponse});

    const {result} = renderHook(() => useGetAgents({limit: 50, offset: 100}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(mockHttpRequest).toHaveBeenCalledWith(
      expect.objectContaining({
        url: 'https://api.test.com/agents?limit=50&offset=100&include=display',
      }),
    );
  });

  it('should list only the agents of the given kind', async () => {
    mockHttpRequest.mockResolvedValueOnce({data: mockResponse});

    const {result} = renderHook(() => useGetAgents({kind: 'personal-assistant'}));

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    // eslint-disable-next-line @typescript-eslint/no-unsafe-assignment
    const callArgs = mockHttpRequest.mock.calls[0][0];
    // eslint-disable-next-line @typescript-eslint/no-unsafe-member-access
    expect(new URL(callArgs.url as string).searchParams.get('filter')).toBe('kind eq "personal-assistant"');
  });

  it('should handle API error', async () => {
    const apiError = new Error('Failed to load agents');
    mockHttpRequest.mockRejectedValueOnce(apiError);

    const {result} = renderHook(() => useGetAgents());

    await waitFor(() => {
      expect(result.current.isError).toBe(true);
    });

    expect(result.current.error).toEqual(apiError);
  });

  it('should return empty list when no agents exist', async () => {
    const emptyResponse: AgentListResponse = {totalResults: 0, startIndex: 1, count: 0, agents: []};
    mockHttpRequest.mockResolvedValueOnce({data: emptyResponse});

    const {result} = renderHook(() => useGetAgents());

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(result.current.data).toEqual(emptyResponse);
    expect(result.current.data?.agents).toHaveLength(0);
  });
});
