// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery, type UseQueryResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {WebhookEventTypeList} from '../models/webhook';

/** The event types a subscription can choose from (`GET /webhook-event-types`). The catalog is fixed, so it is read once. */
export default function useGetWebhookEventTypes(): UseQueryResult<WebhookEventTypeList> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<WebhookEventTypeList>({
    queryKey: [WebhookQueryKeys.EVENT_TYPES],
    staleTime: Infinity,
    queryFn: async (): Promise<WebhookEventTypeList> => {
      const response: {data: WebhookEventTypeList} = await http.request({
        url: `${getServerUrl()}/webhook-event-types`,
        method: 'GET',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
