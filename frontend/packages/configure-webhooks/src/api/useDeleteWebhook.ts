// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import WebhookQueryKeys from '../constants/webhook-query-keys';

/** Deletes a subscription by ID, with its deliveries. */
export default function useDeleteWebhook(): UseMutationResult<void, Error, string> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();
  const {t} = useTranslation();
  const {showToast} = useToast();

  return useMutation<void, Error, string>({
    mutationFn: async (id: string): Promise<void> => {
      await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(id)}`,
        method: 'DELETE',
      } as unknown as Parameters<typeof http.request>[0]);
    },
    onSuccess: (_data, id) => {
      queryClient.removeQueries({queryKey: [WebhookQueryKeys.WEBHOOKS, id]});
      queryClient.removeQueries({queryKey: [WebhookQueryKeys.DELIVERIES, id]});
      queryClient.invalidateQueries({queryKey: [WebhookQueryKeys.WEBHOOKS]}).catch(() => {
        // Ignore invalidation errors
      });
      showToast(t('webhooks:delete.success', 'Webhook deleted'), 'success');
    },
  });
}
