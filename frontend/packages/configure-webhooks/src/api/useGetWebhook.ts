// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {Webhook} from '../models/webhook';

/** One webhook subscription (`GET /webhook-subscriptions/{id}`). */
export default function useGetWebhook(id: string): UseQueryResult<Webhook> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<Webhook>({
    queryKey: [WebhookQueryKeys.WEBHOOKS, id],
    enabled: Boolean(id),
    queryFn: async (): Promise<Webhook> => {
      const response: {data: Webhook} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(id)}`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
