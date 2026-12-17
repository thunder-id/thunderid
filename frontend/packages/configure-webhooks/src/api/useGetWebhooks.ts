// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {WebhookList} from '../models/webhook';

/** Every webhook subscription, newest first (`GET /webhook-subscriptions`). */
export default function useGetWebhooks(): UseQueryResult<WebhookList> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<WebhookList>({
    queryKey: [WebhookQueryKeys.WEBHOOKS],
    queryFn: async (): Promise<WebhookList> => {
      const response: {data: WebhookList} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
