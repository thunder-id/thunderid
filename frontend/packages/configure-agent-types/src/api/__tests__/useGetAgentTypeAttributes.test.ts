// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {AgentTypeDetails} from '@thunderid/react';
import {renderHook, waitFor} from '@thunderid/test-utils';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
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
      {attribute: 'display', credential: false, unique: false, userTypes: ['Assistant', 'Worker']},
      {attribute: 'modelProvider', credential: false, unique: false, userTypes: ['Assistant']},
      {attribute: 'queueName', credential: false, unique: false, userTypes: ['Worker']},
      {attribute: 'secretKey', credential: true, unique: false, userTypes: ['Assistant']},
    ]);
  });

  it('does not fetch when enabled is false', () => {
    const {result} = renderHook(() => useGetAgentTypeAttributes({enabled: false}));

    expect(result.current.isLoading).toBe(false);
    expect(result.current.attributes).toEqual([]);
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
});
