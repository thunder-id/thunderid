// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import DesignQueryKeys from '../constants/design-query-keys';
import {DEFAULT_PAGE_SIZE, MAX_PAGE_SIZE} from '../constants/pagination';
import type {ThemeListResponse} from '../models/responses';

interface UseGetThemesParams {
  limit?: number;
  offset?: number;
  /** List only the themes of this project. Without it, the themes outside every project are listed. */
  projectId?: string;
  /** Without a project, also lists the themes of a project, which the control plane otherwise leaves out. */
  includeAll?: boolean;
  /** Read every page and combine them, for a picker that offers every theme. */
  fetchAllPages?: boolean;
}

/**
 * Custom hook to fetch the list of theme configurations from the server.
 *
 * @param params - Optional query parameters
 * @param params.limit - Maximum number of records to return (default: 30, or 100 to read every page)
 * @param params.offset - Number of records to skip for pagination (default: 0)
 * @param params.projectId - List only the themes of this project
 * @param params.includeAll - Also list the themes of a project when no project is given
 * @param params.fetchAllPages - Whether to read and combine every page
 * @returns TanStack Query result object with theme list data
 */
export default function useGetThemes(params?: UseGetThemesParams): UseQueryResult<ThemeListResponse> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const {offset = 0, projectId, includeAll, fetchAllPages = false} = params ?? {};
  // Every page is read the largest the server allows, so the fewest requests are made.
  const limit = params?.limit ?? (fetchAllPages ? MAX_PAGE_SIZE : DEFAULT_PAGE_SIZE);

  return useQuery<ThemeListResponse>({
    queryKey: [
      DesignQueryKeys.THEMES,
      {
        limit,
        offset,
        ...(projectId ? {projectId} : {}),
        ...(includeAll ? {includeAll} : {}),
        ...(fetchAllPages ? {fetchAllPages} : {}),
      },
    ],
    queryFn: async (): Promise<ThemeListResponse> => {
      const fetchPage = async (pageOffset: number): Promise<ThemeListResponse> => {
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
          data: ThemeListResponse;
        } = await http.request({
          url: `${serverUrl}/design/themes?${queryParams.toString()}`,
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
      const themes: ThemeListResponse['themes'] = [...firstPage.themes];
      for (let pageOffset = offset + limit; themes.length < firstPage.totalResults; pageOffset += limit) {
        const page = await fetchPage(pageOffset);
        themes.push(...page.themes);
        if (page.themes.length < limit) {
          break;
        }
      }

      return {...firstPage, startIndex: offset + 1, count: themes.length, themes};
    },
  });
}
