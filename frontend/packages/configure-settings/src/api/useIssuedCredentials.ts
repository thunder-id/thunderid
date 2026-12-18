// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseMutationResult,
  type UseQueryResult,
} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import type {IssuedCredential} from '../models/openid4vc';

const ISSUED_CREDENTIALS = 'issued-credentials';

/**
 * Lists the unexpired credentials issued to a user over OpenID4VCI, with their status.
 *
 * @param userId - The user, or an empty string to fetch nothing
 * @returns TanStack Query result with the user's credentials
 *
 * @public
 */
export function useGetIssuedCredentials(userId: string): UseQueryResult<IssuedCredential[]> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  return useQuery<IssuedCredential[]>({
    queryKey: [ISSUED_CREDENTIALS, userId],
    enabled: userId.length > 0,
    queryFn: async (): Promise<IssuedCredential[]> => {
      const response: {data: {credentials: IssuedCredential[]}} = await http.request({
        url: `${getServerUrl()}/openid4vci/issued-credentials?user_id=${encodeURIComponent(userId)}`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);
      return response.data.credentials ?? [];
    },
  });
}

/** Variables of {@link useSetIssuedCredentialStatus}. */
export interface SetIssuedCredentialStatusVariables {
  id: string;
  status: IssuedCredential['status'];
}

/**
 * Revokes (invalid), suspends or reinstates (valid) an issued credential.
 *
 * @returns TanStack Query mutation
 *
 * @public
 */
export function useSetIssuedCredentialStatus(): UseMutationResult<
  IssuedCredential,
  Error,
  SetIssuedCredentialStatusVariables
> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();
  return useMutation<IssuedCredential, Error, SetIssuedCredentialStatusVariables>({
    mutationFn: async ({id, status}): Promise<IssuedCredential> => {
      const response: {data: IssuedCredential} = await http.request({
        url: `${getServerUrl()}/openid4vci/issued-credentials/${encodeURIComponent(id)}`,
        method: 'PATCH',
        headers: {'Content-Type': 'application/json'},
        data: {status},
      } as unknown as Parameters<typeof http.request>[0]);
      return response.data;
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({queryKey: [ISSUED_CREDENTIALS]});
    },
  });
}
