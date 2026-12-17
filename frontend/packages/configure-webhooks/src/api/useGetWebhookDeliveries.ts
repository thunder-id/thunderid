// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {WebhookDeliveryList} from '../models/webhook';

/** How often the deliveries are read again while shown, so retries in progress are seen to move. */
const REFRESH_INTERVAL_MS = 5000;

/** A subscription's recent deliveries, newest first (`GET /webhook-subscriptions/{id}/deliveries`). */
export default function useGetWebhookDeliveries(id: string): UseQueryResult<WebhookDeliveryList> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<WebhookDeliveryList>({
    queryKey: [WebhookQueryKeys.DELIVERIES, id],
    enabled: Boolean(id),
    refetchInterval: REFRESH_INTERVAL_MS,
    queryFn: async (): Promise<WebhookDeliveryList> => {
      const response: {data: WebhookDeliveryList} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(id)}/deliveries`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
