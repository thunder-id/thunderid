// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useProjectScope} from '@thunderid/configure-projects';
import {useConfig} from '@thunderid/contexts';
import {GroupQueryKeys, useThunderID, type Group, type GroupListResponse} from '@thunderid/react';
import fetchAllPages from '../utils/fetchAllPages';

/**
 * A group as the list returns it. `projectId` is absent when the group belongs to no project.
 */
type ScopedGroup = Group & {projectId?: string};

/**
 * Fetches every group, paging through the list, so a picker can offer them all by name. In a project, the project's
 * groups are fetched along with the groups that belong to no project, which a project's flow can also assign.
 *
 * @returns TanStack Query result holding all groups.
 */
export default function useGetAllGroups(): UseQueryResult<Group[]> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const {projectId} = useProjectScope();

  const fetchGroups = (scopeProjectId?: string): Promise<ScopedGroup[]> =>
    fetchAllPages<ScopedGroup>(async (limit, offset) => {
      const queryParams = new URLSearchParams({
        limit: limit.toString(),
        offset: offset.toString(),
        include: 'display',
      });
      if (scopeProjectId) {
        queryParams.append('projectId', scopeProjectId);
      }

      const response: {data: Omit<GroupListResponse, 'groups'> & {groups: ScopedGroup[]}} = await http.request({
        url: `${getServerUrl()}/groups?${queryParams.toString()}`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return {items: response.data.groups, totalResults: response.data.totalResults};
    });

  return useQuery<Group[]>({
    queryKey: [GroupQueryKeys.GROUPS, 'all', {projectId}],
    queryFn: async (): Promise<Group[]> => {
      if (!projectId) {
        return fetchGroups();
      }

      const [projectGroups, groups] = await Promise.all([fetchGroups(projectId), fetchGroups()]);

      return [...projectGroups, ...groups.filter((group) => !group.projectId)];
    },
  });
}
