// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import SettingsQueryKeys from '../constants/settings-query-keys';

/** A notification template the PIN can be sent with: the setting stores its handle. */
export interface TxCodeTemplate {
  handle: string;
  displayName: string;
}

/**
 * Lists the notification templates of a channel, so the PIN settings can pick the one the code is
 * sent with. Backed by GET /notification-templates/{channel}/templates (first 100).
 *
 * @param channel - `sms` or `email`
 * @returns TanStack Query result with the templates
 *
 * @public
 */
export default function useGetTxCodeTemplates(channel: 'sms' | 'email'): UseQueryResult<TxCodeTemplate[]> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<TxCodeTemplate[]>({
    queryKey: [SettingsQueryKeys.TX_CODE_TEMPLATES, channel],
    queryFn: async (): Promise<TxCodeTemplate[]> => {
      const serverUrl: string = getServerUrl();
      const response: {data: {templates?: TxCodeTemplate[]}} = await http.request({
        url: `${serverUrl}/notification-templates/${channel}/templates?limit=100&offset=0`,
        method: 'GET',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);
      return (response.data.templates ?? []).map(({handle, displayName}) => ({handle, displayName}));
    },
  });
}
