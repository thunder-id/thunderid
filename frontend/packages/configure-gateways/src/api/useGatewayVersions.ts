// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseMutationResult,
  type UseQueryOptions,
  type UseQueryResult,
} from '@tanstack/react-query';
import useDeploySource, {type DeploySource} from './source';
import DeployQueryKeys from '../constants/query-keys';
import useProjectScope from '../contexts/ProjectScope';
import type {AppliedConfiguration, AppliedVersion, ApplyRequest, ApplyResult, ValueReference} from '../models/deploy';

/** Which version a gateway runs. */
export function useAppliedVersion(gatewayId: string, enabled = true): UseQueryResult<AppliedVersion> {
  const source = useDeploySource();
  return useQuery<AppliedVersion>({
    queryKey: [DeployQueryKeys.APPLIED_VERSION, gatewayId],
    queryFn: (): Promise<AppliedVersion> => source.appliedVersion(gatewayId),
    enabled: enabled && Boolean(gatewayId),
  });
}

/** Everything a gateway runs, each resource as its own read returns it. */
export function useAppliedConfiguration(gatewayId: string, enabled = true): UseQueryResult<AppliedConfiguration> {
  const source = useDeploySource();
  return useQuery<AppliedConfiguration>({
    queryKey: [DeployQueryKeys.APPLIED_CONFIGURATION, gatewayId],
    queryFn: (): Promise<AppliedConfiguration> => source.appliedConfiguration(gatewayId),
    enabled: enabled && Boolean(gatewayId),
    staleTime: 30_000,
    retry: false,
  });
}

/** The query that checks applying a version to a gateway, shared by every reader of the check. */
export function applyCheckQuery(
  source: DeploySource,
  gatewayId: string,
  version: string | undefined,
  project: string | undefined,
  enabled = true,
): UseQueryOptions<ApplyResult> {
  return {
    queryKey: [DeployQueryKeys.APPLY_CHECK, gatewayId, version, project],
    queryFn: (): Promise<ApplyResult> => source.applyCheck(gatewayId, version ?? '', project),
    enabled: enabled && Boolean(gatewayId) && Boolean(version),
    staleTime: 0,
    // The check is read when the deploy panel opens, and the user then works through it: refetching
    // when the window regains focus would move the list under them.
    refetchOnWindowFocus: false,
    retry: false,
  };
}

/**
 * What applying a version to a gateway would do: the changes, with their keys for a selection, and
 * the values the gateway lacks. Nothing is written. Under a project, each change says where it stands
 * with the project.
 */
export function useApplyCheck(
  gatewayId: string,
  version: string | undefined,
  enabled = true,
): UseQueryResult<ApplyResult> {
  const source = useDeploySource();
  const project = useProjectScope();
  return useQuery<ApplyResult>(applyCheckQuery(source, gatewayId, version, project, enabled));
}

/** A project's dry run of the given selection. An empty selection lists every change. */
export function useApplyCheckOf(
  gatewayId: string,
  version: string | undefined,
  selection: string[],
  enabled = true,
): UseQueryResult<ApplyResult> {
  const source = useDeploySource();
  const project = useProjectScope();
  const sorted = [...selection].sort();
  return useQuery<ApplyResult>({
    queryKey: [DeployQueryKeys.APPLY_CHECK, gatewayId, version, project, 'selection', sorted],
    queryFn: (): Promise<ApplyResult> =>
      source.apply(gatewayId, {version: version ?? '', dryRun: true, project, selection: sorted}),
    enabled: enabled && Boolean(project) && Boolean(gatewayId) && Boolean(version),
    placeholderData: (previousData, previousQuery) =>
      previousQuery?.queryKey[1] === gatewayId && previousQuery?.queryKey[2] === version ? previousData : undefined,
    staleTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

export interface ApplyInput {
  gatewayId: string;
  data: ApplyRequest;
}

/** Writes a version to a gateway, so the gateway runs it. */
export function useApplyVersion(): UseMutationResult<ApplyResult, Error, ApplyInput> {
  const source = useDeploySource();
  const queryClient = useQueryClient();
  return useMutation<ApplyResult, Error, ApplyInput>({
    mutationFn: ({gatewayId, data}: ApplyInput): Promise<ApplyResult> => source.apply(gatewayId, data),
    onSuccess: (result: ApplyResult, {gatewayId}: ApplyInput) => {
      if (result.dryRun) return;
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.APPLIED_VERSION, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.APPLIED_CONFIGURATION, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.MASTER, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.MASTER_HISTORY, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.RESOURCE_HISTORY, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.APPLY_CHECK, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.RUNNING_REFERENCES, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.PROJECT_STATUS]});
    },
  });
}

export interface RevertInput {
  gatewayId: string;
  dryRun?: boolean;
  confirmRemovals?: boolean;
  /** Rolls back only this project's own resources. */
  project?: string;
}

/** Puts a gateway back on the version it ran before the one it runs now. */
export function useRevert(): UseMutationResult<ApplyResult, Error, RevertInput> {
  const source = useDeploySource();
  const queryClient = useQueryClient();
  return useMutation<ApplyResult, Error, RevertInput>({
    mutationFn: ({gatewayId, dryRun = false, confirmRemovals = false, project}: RevertInput): Promise<ApplyResult> =>
      source.revert(gatewayId, dryRun, confirmRemovals, project),
    onSuccess: (result: ApplyResult, {gatewayId}: RevertInput) => {
      if (result.dryRun) return;
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.APPLIED_VERSION, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.APPLIED_CONFIGURATION, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.MASTER, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.MASTER_HISTORY, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.RESOURCE_HISTORY, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.APPLY_CHECK, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.RUNNING_REFERENCES, gatewayId]});
      void queryClient.invalidateQueries({queryKey: [DeployQueryKeys.PROJECT_STATUS]});
    },
  });
}

/** Where the version a target runs refers to values. */
export function useRunningReferences(gatewayId: string, enabled = true): UseQueryResult<ValueReference[]> {
  const source = useDeploySource();
  return useQuery<ValueReference[]>({
    queryKey: [DeployQueryKeys.RUNNING_REFERENCES, gatewayId],
    queryFn: (): Promise<ValueReference[]> => source.runningReferences(gatewayId),
    enabled: enabled && Boolean(gatewayId),
    retry: false,
  });
}
