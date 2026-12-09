// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import UserQueryKeys from '../constants/user-query-keys';

/**
 * Fetches the handle of an organization unit, for showing it in place of its ID.
 */
export default function useGetOrganizationUnitHandle(ouId: string | undefined): UseQueryResult<string> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<string>({
    queryKey: [UserQueryKeys.OU_HANDLE, ouId],
    queryFn: async (): Promise<string> => {
      const response: {data: {handle: string}} = await http.request({
        url: `${getServerUrl()}/organization-units/${encodeURIComponent(ouId ?? '')}`,
        method: 'GET',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data.handle;
    },
    enabled: Boolean(ouId),
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
}
