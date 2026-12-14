// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import CredentialIssuerQueryKeys from '../constants/credential-issuer-query-keys';
import type {CredentialIssuer} from '../models/credential-issuer';

/**
 * The most credential issuers one request returns, which is the most the server allows a page to hold.
 */
const CREDENTIAL_ISSUERS_LIMIT = 100;

/**
 * Fetches the credential issuer connections a presentation definition can trust
 * (GET /connections?category=credential-issuer). When the organization unit that owns the definition is given,
 * only the connections it owns or was shared are listed, which are the ones the server accepts for the definition.
 *
 * @param ouId - The organization unit that owns the definition, or `undefined` while it is not known
 * @returns The credential issuer connections and the state of loading them.
 */
export default function useGetCredentialIssuers(
  ouId: string | undefined = undefined,
): UseQueryResult<CredentialIssuer[]> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<CredentialIssuer[]>({
    queryKey: [CredentialIssuerQueryKeys.CREDENTIAL_ISSUERS, ouId],
    queryFn: async (): Promise<CredentialIssuer[]> => {
      const searchParams: URLSearchParams = new URLSearchParams({
        category: 'credential-issuer',
        limit: String(CREDENTIAL_ISSUERS_LIMIT),
      });
      if (ouId) {
        searchParams.set('filter', `ouId eq "${ouId}"`);
      }
      const response: {data: {connections?: CredentialIssuer[]}} = await http.request({
        url: `${getServerUrl()}/connections?${searchParams.toString()}`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data.connections ?? [];
    },
  });
}
