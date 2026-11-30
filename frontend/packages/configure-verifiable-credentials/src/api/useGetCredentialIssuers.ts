// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import CredentialIssuerQueryKeys from '../constants/credential-issuer-query-keys';
import type {CredentialIssuer} from '../models/credential-issuer';

/**
 * Fetches the credential issuer connections a presentation definition can trust
 * (GET /connections?category=credential-issuer).
 */
export default function useGetCredentialIssuers(): UseQueryResult<CredentialIssuer[]> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<CredentialIssuer[]>({
    queryKey: [CredentialIssuerQueryKeys.CREDENTIAL_ISSUERS],
    queryFn: async (): Promise<CredentialIssuer[]> => {
      const response: {data: {connections?: CredentialIssuer[]}} = await http.request({
        url: `${getServerUrl()}/connections?category=credential-issuer`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data.connections ?? [];
    },
  });
}
