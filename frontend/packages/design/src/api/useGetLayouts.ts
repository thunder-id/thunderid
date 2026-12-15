// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import DesignQueryKeys from '../constants/design-query-keys';
import {DEFAULT_PAGE_SIZE, MAX_PAGE_SIZE} from '../constants/pagination';
import type {LayoutListResponse} from '../models/responses';

interface UseGetLayoutsParams {
  limit?: number;
  offset?: number;
  /** List only the layouts of this project. Without it, the layouts outside every project are listed. */
  projectId?: string;
  /** Without a project, also lists the layouts of a project, which the control plane otherwise leaves out. */
  includeAll?: boolean;
  /** Read every page and combine them, for a picker that offers every layout. */
  fetchAllPages?: boolean;
}

/**
 * Custom hook to fetch the list of layout configurations from the server.
 *
 * @param params - Optional query parameters
 * @param params.limit - Maximum number of records to return (default: 30, or 100 to read every page)
 * @param params.offset - Number of records to skip for pagination (default: 0)
 * @param params.projectId - List only the layouts of this project
 * @param params.includeAll - Also list the layouts of a project when no project is given
 * @param params.fetchAllPages - Whether to read and combine every page
 * @returns TanStack Query result object with layout list data
 */
export default function useGetLayouts(params?: UseGetLayoutsParams): UseQueryResult<LayoutListResponse> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const {offset = 0, projectId, includeAll, fetchAllPages = false} = params ?? {};
  // Every page is read the largest the server allows, so the fewest requests are made.
  const limit = params?.limit ?? (fetchAllPages ? MAX_PAGE_SIZE : DEFAULT_PAGE_SIZE);

  return useQuery<LayoutListResponse>({
    queryKey: [
      DesignQueryKeys.LAYOUTS,
      {
        limit,
        offset,
        ...(projectId ? {projectId} : {}),
        ...(includeAll ? {includeAll} : {}),
        ...(fetchAllPages ? {fetchAllPages} : {}),
      },
    ],
    queryFn: async (): Promise<LayoutListResponse> => {
      const fetchPage = async (pageOffset: number): Promise<LayoutListResponse> => {
        const serverUrl: string = getServerUrl();
        const queryParams: URLSearchParams = new URLSearchParams({
          limit: limit.toString(),
          offset: pageOffset.toString(),
        });
        if (projectId) {
          queryParams.append('projectId', projectId);
        }
        if (includeAll) {
          queryParams.append('includeAll', 'true');
        }

        const response: {
          data: LayoutListResponse;
        } = await http.request({
          url: `${serverUrl}/design/layouts?${queryParams.toString()}`,
          method: 'GET',
          headers: {
            'Content-Type': 'application/json',
          },
        } as unknown as Parameters<typeof http.request>[0]);

        return response.data;
      };

      if (!fetchAllPages) {
        return fetchPage(offset);
      }

      const firstPage = await fetchPage(offset);
      const layouts: LayoutListResponse['layouts'] = [...firstPage.layouts];
      for (let pageOffset = offset + limit; layouts.length < firstPage.totalResults; pageOffset += limit) {
        const page = await fetchPage(pageOffset);
        layouts.push(...page.layouts);
        if (page.layouts.length < limit) {
          break;
        }
      }

      return {...firstPage, startIndex: offset + 1, count: layouts.length, layouts};
    },
  });
}
