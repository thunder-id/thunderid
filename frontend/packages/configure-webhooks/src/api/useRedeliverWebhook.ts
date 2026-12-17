// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import WebhookQueryKeys from '../constants/webhook-query-keys';

export interface RedeliverWebhookVariables {
  webhookId: string;
  deliveryId: string;
}

/** Queues a failed or cancelled delivery again, with the same event ID and body. */
export default function useRedeliverWebhook(): UseMutationResult<void, Error, RedeliverWebhookVariables> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();
  const {t} = useTranslation();
  const {showToast} = useToast();

  return useMutation<void, Error, RedeliverWebhookVariables>({
    mutationFn: async ({webhookId, deliveryId}: RedeliverWebhookVariables): Promise<void> => {
      await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(webhookId)}/deliveries/${encodeURIComponent(deliveryId)}/redeliver`,
        method: 'POST',
      } as unknown as Parameters<typeof http.request>[0]);
    },
    onSuccess: (_data, {webhookId}) => {
      queryClient.invalidateQueries({queryKey: [WebhookQueryKeys.DELIVERIES, webhookId]}).catch(() => {
        // Ignore invalidation errors
      });
      showToast(t('webhooks:deliveries.redeliver.success', 'Delivery queued again'), 'success');
    },
  });
}
