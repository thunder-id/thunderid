// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery} from '@tanstack/react-query';
import {useHiddenResources} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import useDataPlane from './useDataPlane';

/**
 * Reads how many of a listed resource there are, from a list of one, through the runtime chosen to work on: that is
 * where the applications, agents and users are held. Until the runtime is known there is nothing to read from.
 * Applications the console hides from its views are not counted.
 */
export function useCountReader(): {
  read: (path: string) => Promise<number>;
  /** Which runtime is read, to key what is read by. */
  runtimeId: string | undefined;
  ready: boolean;
} {
  const {http} = useThunderID();
  const {status, gatewayId, serverUrl} = useDataPlane();
  const {isHiddenApplication} = useHiddenResources();
  const read = async (path: string): Promise<number> => {
    const separator = path.includes('?') ? '&' : '?';
    const response = (await http.request({
      url: `${serverUrl ?? ''}${path}${separator}limit=1&offset=0`,
      method: 'GET',
    } as unknown as Parameters<typeof http.request>[0])) as {
      data: {totalResults?: number; applications?: {clientId?: string}[]};
    };
    const hidden = (response.data.applications ?? []).filter((application) =>
      isHiddenApplication(application.clientId),
    ).length;
    return Math.max((response.data.totalResults ?? 0) - hidden, 0);
  };
  return {read, runtimeId: gatewayId, ready: status === 'ready' && serverUrl !== undefined};
}

/** The key a count is cached under: it is the runtime's, so another runtime is read afresh. */
export const countKey = (runtimeId: string | undefined, path: string | undefined): unknown[] => [
  'organization-home-count',
  runtimeId,
  path,
];

/** How many of a listed resource there are, once a path is known. */
export function useCount(path: string | undefined): number | undefined {
  const {read, runtimeId, ready} = useCountReader();
  return useQuery<number>({
    queryKey: countKey(runtimeId, path),
    queryFn: () => read(path ?? ''),
    enabled: ready && path !== undefined,
    retry: false,
    staleTime: 60_000,
  }).data;
}

export const applicationsPath = (projectId: string): string =>
  `/applications?projectId=${encodeURIComponent(projectId)}`;
export const agentsPath = (projectId: string): string => `/agents?projectId=${encodeURIComponent(projectId)}`;

/** How many applications and agents a project holds, as a person reads it; empty until they are read. */
export default function useProjectCounts(projectId: string | undefined): string {
  const {t} = useTranslation();
  const applications = useCount(projectId ? applicationsPath(projectId) : undefined);
  const agents = useCount(projectId ? agentsPath(projectId) : undefined);
  const countOf = (count: number | undefined, key: string, one: string, other: string, none: string): string => {
    if (count === undefined) return '';
    if (count === 0) return t(`home:organization.${key}None`, none);
    return t(`home:organization.${key}`, {count, defaultValue_one: one, defaultValue_other: other});
  };
  return [
    countOf(applications, 'applications', '{{count}} application', '{{count}} applications', 'No applications'),
    countOf(agents, 'agents', '{{count}} agent', '{{count}} agents', 'No agents'),
  ]
    .filter(Boolean)
    .join(' · ');
}

export const usersPath = (projectId: string): string => `/users?projectId=${encodeURIComponent(projectId)}`;
