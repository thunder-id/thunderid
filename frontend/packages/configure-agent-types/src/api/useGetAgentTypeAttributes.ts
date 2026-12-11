// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQueries, useQuery, type UseQueryResult} from '@tanstack/react-query';
import {
  aggregateSchemaAttributes,
  type UseGetUserTypeAttributesOptions,
  type UseGetUserTypeAttributesResult,
} from '@thunderid/configure-user-types';
import {useLogger} from '@thunderid/logger/react';
import {
  getAgentType,
  getAgentTypes,
  useManagementRequestConfig,
  type AgentTypeDetails,
  type AgentTypeListResponse,
} from '@thunderid/react';
import {useEffect} from 'react';
import AgentTypeQueryKeys from '../constants/agentTypeQueryKeys';

const AGENT_TYPE_FETCH_LIMIT = 100;
const ATTRIBUTE_STALE_TIME: number = 5 * 60 * 1000;

/**
 * Fetch every agent type and aggregate their schemas into a single list of attributes for flow
 * builder input field suggestions in agent onboarding flows.
 *
 * Reuses {@link AgentTypeQueryKeys} so cached agent type schemas are shared across the Console.
 *
 * @param options - Optional settings, see {@link UseGetUserTypeAttributesOptions}.
 * @returns The aggregated attributes, combined loading state, any read failure, and a retry.
 */
export default function useGetAgentTypeAttributes(
  options?: UseGetUserTypeAttributesOptions,
): UseGetUserTypeAttributesResult {
  const {enabled = true} = options ?? {};
  const config = useManagementRequestConfig('agentTypes');
  const logger = useLogger('useGetAgentTypeAttributes');

  const {
    data: agentTypesData,
    isLoading: isLoadingList,
    error: listError,
    refetch: refetchList,
  } = useQuery<AgentTypeListResponse>({
    queryKey: [AgentTypeQueryKeys.AGENT_TYPES, {limit: AGENT_TYPE_FETCH_LIMIT}],
    queryFn: (): Promise<AgentTypeListResponse> => getAgentTypes({...config, limit: AGENT_TYPE_FETCH_LIMIT, offset: 0}),
    enabled,
    staleTime: ATTRIBUTE_STALE_TIME,
  });

  const totalAgentTypes: number = agentTypesData?.totalResults ?? 0;
  useEffect(() => {
    if (enabled && totalAgentTypes > AGENT_TYPE_FETCH_LIMIT) {
      logger.warn('Attribute suggestions cover only the first agent types returned by the server', {
        fetched: AGENT_TYPE_FETCH_LIMIT,
        totalResults: totalAgentTypes,
      });
    }
  }, [enabled, totalAgentTypes, logger]);

  const {attributes, isLoadingSchemas, schemaError, failedSchemaRefetches} = useQueries({
    queries: (enabled ? (agentTypesData?.types ?? []) : []).map((agentType) => ({
      queryKey: [AgentTypeQueryKeys.AGENT_TYPE, agentType.id],
      queryFn: (): Promise<AgentTypeDetails> => getAgentType({...config, agentTypeId: agentType.id}),
      staleTime: ATTRIBUTE_STALE_TIME,
    })),
    combine: (results: UseQueryResult<AgentTypeDetails>[]) => ({
      attributes: aggregateSchemaAttributes(results),
      isLoadingSchemas: results.some((result) => result.isLoading),
      schemaError: results.find((result) => result.error)?.error ?? null,
      failedSchemaRefetches: results.filter((result) => result.isError).map((result) => result.refetch),
    }),
  });

  const refetch = (): void => {
    if (listError) {
      refetchList().catch(() => undefined);
      return;
    }
    failedSchemaRefetches.forEach((refetchSchema) => {
      refetchSchema().catch(() => undefined);
    });
  };

  return {
    attributes,
    isLoading: isLoadingList || isLoadingSchemas,
    error: enabled ? (listError ?? schemaError) : null,
    refetch,
  };
}
