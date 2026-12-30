// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryClient} from '@tanstack/react-query';
import type {AgentTypeDetails} from '@thunderid/react';
import {renderHook, waitFor} from '@thunderid/test-utils';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import AgentTypeQueryKeys from '../../constants/agentTypeQueryKeys';
import useGetAgentTypeAttributes from '../useGetAgentTypeAttributes';

const mockGetAgentTypes = vi.fn<(...args: unknown[]) => unknown>();
const mockGetAgentType = vi.fn<(...args: unknown[]) => unknown>();
const mockUseManagementRequestConfig = vi.fn<(...args: unknown[]) => unknown>();
const mockLoggerWarn = vi.fn();

vi.mock('@thunderid/react', async (importOriginal) => {
  const actual = await importOriginal<Record<string, unknown>>();
  return {
    ...actual,
    getAgentTypes: (...args: unknown[]): unknown => mockGetAgentTypes(...args),
    getAgentType: (...args: unknown[]): unknown => mockGetAgentType(...args),
    useManagementRequestConfig: (...args: unknown[]): unknown => mockUseManagementRequestConfig(...args),
  };
});

vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({
    error: vi.fn(),
    info: vi.fn(),
    warn: mockLoggerWarn,
    debug: vi.fn(),
  }),
}));

describe('useGetAgentTypeAttributes', () => {
  const mockConfig = {baseUrl: 'https://localhost:8090'};

  beforeEach(() => {
    mockUseManagementRequestConfig.mockReturnValue(mockConfig);
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('aggregates and sorts attributes across agent types', async () => {
    const schemas: Record<string, AgentTypeDetails> = {
      'at-1': {
        id: 'at-1',
        handle: 'assistant',
        displayName: 'Assistant',
        ouId: 'ou-1',
        schema: {
          modelProvider: {type: 'string'},
          display: {type: 'string', unique: true},
          secretKey: {type: 'string', credential: true},
        },
      },
      'at-2': {
        id: 'at-2',
        handle: 'worker',
        displayName: 'Worker',
        ouId: 'ou-1',
        schema: {
          display: {type: 'string'},
          queueName: {type: 'string'},
        },
      },
    };

    mockGetAgentTypes.mockResolvedValue({
      totalResults: 2,
      startIndex: 1,
      count: 2,
      types: [
        {id: 'at-1', handle: 'assistant', displayName: 'Assistant', ouId: 'ou-1'},
        {id: 'at-2', handle: 'worker', displayName: 'Worker', ouId: 'ou-1'},
      ],
    });
    mockGetAgentType.mockImplementation(({agentTypeId}: {agentTypeId: string}) =>
      Promise.resolve(schemas[agentTypeId]),
    );

    const {result} = renderHook(() => useGetAgentTypeAttributes());

    await waitFor(() => expect(result.current.isLoading).toBe(false));

    expect(mockUseManagementRequestConfig).toHaveBeenCalledWith('agentTypes');
    expect(mockGetAgentTypes).toHaveBeenCalledWith({...mockConfig, limit: 100, offset: 0});
    expect(mockGetAgentType).toHaveBeenCalledWith({...mockConfig, agentTypeId: 'at-1'});
    expect(mockGetAgentType).toHaveBeenCalledWith({...mockConfig, agentTypeId: 'at-2'});
    expect(result.current.attributes).toEqual([
      {attribute: 'display', credential: false, unique: false, typeNames: ['Assistant', 'Worker']},
      {attribute: 'modelProvider', credential: false, unique: false, typeNames: ['Assistant']},
      {attribute: 'queueName', credential: false, unique: false, typeNames: ['Worker']},
      {attribute: 'secretKey', credential: true, unique: false, typeNames: ['Assistant']},
    ]);
  });

  it('does not fetch when enabled is false', () => {
    const {result} = renderHook(() => useGetAgentTypeAttributes({enabled: false}));

    expect(result.current.isLoading).toBe(false);
    expect(result.current.attributes).toEqual([]);
    expect(result.current.error).toBeNull();
    expect(mockGetAgentTypes).not.toHaveBeenCalled();
    expect(mockGetAgentType).not.toHaveBeenCalled();
  });

  it('warns when the server reports more agent types than the fetch limit', async () => {
    mockGetAgentTypes.mockResolvedValue({
      totalResults: 105,
      startIndex: 1,
      count: 0,
      types: [],
    });

    const {result} = renderHook(() => useGetAgentTypeAttributes());

    await waitFor(() => expect(result.current.isLoading).toBe(false));
    expect(mockLoggerWarn).toHaveBeenCalledWith(
      'Attribute suggestions cover only the first agent types returned by the server',
      {fetched: 100, totalResults: 105},
    );
  });

  it('reports the list failure as its error and requests the list again on refetch', async () => {
    mockGetAgentTypes.mockRejectedValue(new Error('list failed'));

    const {result} = renderHook(() => useGetAgentTypeAttributes());

    await waitFor(() => {
      expect(result.current.error?.message).toBe('list failed');
    });
    expect(result.current.attributes).toEqual([]);
    const callsBeforeRetry = mockGetAgentTypes.mock.calls.length;

    result.current.refetch();

    await waitFor(() => {
      expect(mockGetAgentTypes.mock.calls.length).toBe(callsBeforeRetry + 1);
    });
  });

  it('keeps attributes from resolved agent types when one schema fails', async () => {
    const assistant: AgentTypeDetails = {
      id: 'at-1',
      handle: 'assistant',
      displayName: 'Assistant',
      ouId: 'ou-1',
      schema: {modelProvider: {type: 'string'}},
    };
    mockGetAgentTypes.mockResolvedValue({
      totalResults: 2,
      startIndex: 1,
      count: 2,
      types: [
        {id: 'at-1', handle: 'assistant', displayName: 'Assistant', ouId: 'ou-1'},
        {id: 'at-2', handle: 'broken', displayName: 'Broken', ouId: 'ou-1'},
      ],
    });
    mockGetAgentType.mockImplementation(({agentTypeId}: {agentTypeId: string}) =>
      agentTypeId === 'at-1' ? Promise.resolve(assistant) : Promise.reject(new Error('schema failed')),
    );

    const {result} = renderHook(() => useGetAgentTypeAttributes());

    await waitFor(() => {
      expect(result.current.attributes).toHaveLength(1);
    });

    expect(result.current.attributes[0].attribute).toBe('modelProvider');
    expect(result.current.attributes[0].typeNames).toEqual(['Assistant']);
  });

  it('reports a schema failure alongside partial attributes and retries it on refetch', async () => {
    const assistant: AgentTypeDetails = {
      id: 'at-1',
      handle: 'assistant',
      displayName: 'Assistant',
      ouId: 'ou-1',
      schema: {modelProvider: {type: 'string'}},
    };
    const broken: AgentTypeDetails = {
      id: 'at-2',
      handle: 'broken',
      displayName: 'Broken',
      ouId: 'ou-1',
      schema: {queueName: {type: 'string'}},
    };
    mockGetAgentTypes.mockResolvedValue({
      totalResults: 2,
      startIndex: 1,
      count: 2,
      types: [
        {id: 'at-1', handle: 'assistant', displayName: 'Assistant', ouId: 'ou-1'},
        {id: 'at-2', handle: 'broken', displayName: 'Broken', ouId: 'ou-1'},
      ],
    });
    mockGetAgentType.mockImplementation(({agentTypeId}: {agentTypeId: string}) =>
      agentTypeId === 'at-1' ? Promise.resolve(assistant) : Promise.reject(new Error('schema failed')),
    );

    const {result} = renderHook(() => useGetAgentTypeAttributes());

    await waitFor(() => {
      expect(result.current.error?.message).toBe('schema failed');
    });
    expect(result.current.attributes.map((attribute) => attribute.attribute)).toEqual(['modelProvider']);

    mockGetAgentType.mockImplementation(({agentTypeId}: {agentTypeId: string}) =>
      Promise.resolve(agentTypeId === 'at-1' ? assistant : broken),
    );
    result.current.refetch();

    await waitFor(() => {
      expect(result.current.error).toBeNull();
    });
    expect(result.current.attributes.map((attribute) => attribute.attribute)).toEqual(['modelProvider', 'queueName']);
  });

  it('ignores a cached list and does not warn when disabled', () => {
    const queryClient = new QueryClient({defaultOptions: {queries: {retry: false}}});
    queryClient.setQueryData([AgentTypeQueryKeys.AGENT_TYPES, {limit: 100}], {
      totalResults: 101,
      startIndex: 1,
      count: 1,
      types: [{id: 'at-1', handle: 'assistant', displayName: 'Assistant', ouId: 'ou-1'}],
    });

    const {result} = renderHook(() => useGetAgentTypeAttributes({enabled: false}), {queryClient});

    expect(mockGetAgentTypes).not.toHaveBeenCalled();
    expect(mockGetAgentType).not.toHaveBeenCalled();
    expect(result.current.attributes).toEqual([]);
    expect(result.current.error).toBeNull();
    expect(mockLoggerWarn).not.toHaveBeenCalled();
  });
});
