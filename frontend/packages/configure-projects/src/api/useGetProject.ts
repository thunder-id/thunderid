// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import ProjectQueryKeys from '../constants/project-query-keys';
import type {Project} from '../models/project';

/**
 * One project as the project API holds it now (`GET /projects/{id}`). Unlike the project list, it is read
 * afresh each time it mounts, so a change another user made since the list loaded is not overwritten.
 */
export default function useGetProject(id: string): UseQueryResult<Project> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<Project>({
    queryKey: [ProjectQueryKeys.PROJECTS, id],
    staleTime: 0,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: async (): Promise<Project> => {
      const response: {data: Project} = await http.request({
        url: `${getServerUrl()}/projects/${encodeURIComponent(id)}`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
