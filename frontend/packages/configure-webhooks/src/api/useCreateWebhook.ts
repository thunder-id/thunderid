// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {WebhookRequest, WebhookWithSecret} from '../models/webhook';

/** Creates a subscription. The result carries the signing secret, which the server never returns again. */
export default function useCreateWebhook(): UseMutationResult<WebhookWithSecret, Error, WebhookRequest> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();
  const {t} = useTranslation();
  const {showToast} = useToast();

  return useMutation<WebhookWithSecret, Error, WebhookRequest>({
    mutationFn: async (data: WebhookRequest): Promise<WebhookWithSecret> => {
      const response: {data: WebhookWithSecret} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions`,
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
        data,
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({queryKey: [WebhookQueryKeys.WEBHOOKS]}).catch(() => {
        // Ignore invalidation errors
      });
      showToast(t('webhooks:create.success', 'Webhook created'), 'success');
    },
  });
}
