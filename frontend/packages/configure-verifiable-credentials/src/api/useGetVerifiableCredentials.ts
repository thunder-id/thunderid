// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import VerifiableCredentialQueryKeys from '../constants/vc-query-keys';
import type {VCListResponse} from '../models/vc';

/**
 * Fetches the OpenID4VCI credential configurations: every configuration, or only a project's when a project ID is
 * given.
 *
 * @param projectId - List only the credential configurations of this project
 * @param includeAll - Without a project, also list the credential configurations of every project
 */
export default function useGetVerifiableCredentials(
  projectId?: string,
  includeAll?: boolean,
): UseQueryResult<VCListResponse> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<VCListResponse>({
    queryKey: [
      VerifiableCredentialQueryKeys.VCS,
      ...(projectId ? [{projectId}] : []),
      ...(includeAll ? [{includeAll}] : []),
    ],
    queryFn: async (): Promise<VCListResponse> => {
      const serverUrl: string = getServerUrl();
      const params = new URLSearchParams({
        ...(projectId ? {projectId} : {}),
        ...(includeAll ? {includeAll: 'true'} : {}),
      });
      const search: string = params.toString();
      const query: string = search ? `?${search}` : '';
      const response: {data: VCListResponse} = await http.request({
        url: `${serverUrl}/openid4vci/credential-configurations${query}`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data ?? [];
    },
  });
}
