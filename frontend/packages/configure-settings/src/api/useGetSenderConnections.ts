// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import SettingsQueryKeys from '../constants/settings-query-keys';

/** A connection that sends notifications: its id is the notification sender id. */
export interface SenderConnection {
  id: string;
  name: string;
}

/**
 * Lists the SMS or email providers configured under Connections, so a setting can name one as its
 * sender. Backed by GET /connections?category=sms-provider|email-provider (server default page size).
 *
 * @param category - `sms-provider` or `email-provider`
 * @returns TanStack Query result with the providers
 *
 * @public
 */
export default function useGetSenderConnections(
  category: 'sms-provider' | 'email-provider',
): UseQueryResult<SenderConnection[]> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<SenderConnection[]>({
    queryKey: [SettingsQueryKeys.SENDER_CONNECTIONS, category],
    queryFn: async (): Promise<SenderConnection[]> => {
      const serverUrl: string = getServerUrl();
      const response: {data: {connections?: SenderConnection[]}} = await http.request({
        url: `${serverUrl}/connections?category=${category}`,
        method: 'GET',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);
      return (response.data.connections ?? []).map(({id, name}) => ({id, name}));
    },
  });
}
