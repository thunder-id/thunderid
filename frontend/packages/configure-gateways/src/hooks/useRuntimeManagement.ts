// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery} from '@tanstack/react-query';
import useDeploySource from '../api/source';
import useGetGateways from '../api/useGetGateways';
import DeployQueryKeys from '../constants/query-keys';
import type {Gateway} from '../models/gateway';

/**
 * How runtime management shows: not at all, as a way to add the first runtime beyond the default one, or as the
 * runtimes registered, to manage.
 */
export type RuntimeManagementMode = 'hidden' | 'add' | 'manage';

export interface RuntimeManagement {
  mode: RuntimeManagementMode;
  /** Whether this deployment may register more than one runtime at all. */
  enabled: boolean;
  /** Whether it is known that this deployment may register one runtime or none. */
  disabled: boolean;
  /** Whether another runtime may be registered now. Unless the limit is known to be reached, the server decides. */
  canRegister: boolean;
  /** Whether a runtime besides the default is registered, for versions to be deployed to. */
  hasDeployTarget: boolean;
  /** How many runtimes may be registered, 0 until known. */
  max: number;
  /** The runtimes registered, the default first. */
  runtimes: Gateway[];
  /** Whether the limit or the runtimes are still being read. */
  isLoading: boolean;
}

/**
 * Whether runtime management is shown, and how. A deployment that may register one runtime or none has nothing
 * to manage. One that may register more shows the runtimes registered, with a way to add one while only the default
 * is. Until both are known, or when either cannot be read, it is hidden.
 */
export default function useRuntimeManagement(): RuntimeManagement {
  const source = useDeploySource();
  const limit = useQuery<number>({
    queryKey: [DeployQueryKeys.MAX_RUNTIMES],
    queryFn: (): Promise<number> => source.maxRuntimes(),
    staleTime: 60_000,
    retry: false,
  });
  const registered = useGetGateways();

  const runtimes: Gateway[] = [...(registered.data ?? [])].sort(
    (a: Gateway, b: Gateway) => Number(b.isDefault === true) - Number(a.isDefault === true),
  );
  const max = limit.data ?? 0;
  const enabled = limit.isSuccess && max >= 2;

  let mode: RuntimeManagementMode = 'hidden';
  if (enabled && registered.isSuccess) {
    mode = runtimes.length >= 2 ? 'manage' : 'add';
  }

  return {
    mode,
    enabled,
    disabled: limit.isSuccess && max < 2,
    canRegister: !(limit.isSuccess && runtimes.length >= max),
    hasDeployTarget: enabled && runtimes.some((runtime: Gateway) => runtime.isDefault !== true),
    max,
    runtimes,
    isLoading: limit.isPending || registered.isPending,
  };
}
