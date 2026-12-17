// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {Webhook, WebhookRequest} from '../models/webhook';

export interface UpdateWebhookVariables {
  id: string;
  data: WebhookRequest;
}

/** Replaces a subscription (`PUT /webhook-subscriptions/{id}`). */
export default function useUpdateWebhook(): UseMutationResult<Webhook, Error, UpdateWebhookVariables> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();
  const {t} = useTranslation();
  const {showToast} = useToast();

  return useMutation<Webhook, Error, UpdateWebhookVariables>({
    mutationFn: async ({id, data}: UpdateWebhookVariables): Promise<Webhook> => {
      const response: {data: Webhook} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(id)}`,
        method: 'PUT',
        headers: {'Content-Type': 'application/json'},
        data,
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: (webhook) => {
      queryClient.setQueryData([WebhookQueryKeys.WEBHOOKS, webhook.id], webhook);
      // An edit can cancel pending deliveries, so they are read again too.
      Promise.all([
        queryClient.invalidateQueries({queryKey: [WebhookQueryKeys.WEBHOOKS]}),
        queryClient.invalidateQueries({queryKey: [WebhookQueryKeys.DELIVERIES, webhook.id]}),
      ]).catch(() => {
        // Ignore invalidation errors
      });
      showToast(t('webhooks:update.success', 'Webhook updated'), 'success');
    },
  });
}
