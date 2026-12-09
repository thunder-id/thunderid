// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {keepPreviousData, useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import UserQueryKeys from '../constants/user-query-keys';
import type {InvitationListResponse, InvitationStatus} from '../models/invitations';

/**
 * Fetches a page of the invitations the signed-in administrator may see, newest first. An organization unit narrows
 * it to the invitations into that unit only, and a contact prefix to the contacts that start with it.
 */
export default function useGetInvitations(
  params?: {
    status?: InvitationStatus;
    ouId?: string;
    contactPrefix?: string;
    limit?: number;
    offset?: number;
  },
  enabled = true,
): UseQueryResult<InvitationListResponse> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const {status, ouId, contactPrefix, limit, offset} = params ?? {};

  return useQuery<InvitationListResponse>({
    queryKey: [UserQueryKeys.INVITATIONS, {status, ouId, contactPrefix, limit, offset}],
    enabled,
    placeholderData: keepPreviousData,
    queryFn: async (): Promise<InvitationListResponse> => {
      const searchParams: URLSearchParams = new URLSearchParams();
      // A filter value is quoted, so a double quote can't be part of one.
      const search: string = contactPrefix?.replaceAll('"', '') ?? '';
      const terms: string[] = [
        ouId ? `ouId eq "${ouId}"` : '',
        status ? `status eq "${status}"` : '',
        search ? `contact.value sw "${search}"` : '',
      ].filter(Boolean);

      if (terms.length > 0) {
        searchParams.append('filter', terms.join(' and '));
      }
      if (limit !== undefined) {
        searchParams.append('limit', String(limit));
      }
      if (offset !== undefined) {
        searchParams.append('offset', String(offset));
      }

      const queryString: string = searchParams.toString();
      const response: {data: InvitationListResponse} = await http.request({
        url: `${getServerUrl()}/users/invitations${queryString ? `?${queryString}` : ''}`,
        method: 'GET',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
