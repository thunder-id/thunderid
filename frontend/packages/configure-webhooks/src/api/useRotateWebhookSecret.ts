// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import WebhookQueryKeys from '../constants/webhook-query-keys';
import type {RotateWebhookSecretResponse} from '../models/webhook';

/**
 * Issues a new signing secret for a subscription. Until the returned time, deliveries are signed
 * with both the new and the previous secret, so the receiver can switch over without a gap.
 */
export default function useRotateWebhookSecret(): UseMutationResult<RotateWebhookSecretResponse, Error, string> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient = useQueryClient();

  return useMutation<RotateWebhookSecretResponse, Error, string>({
    mutationFn: async (id: string): Promise<RotateWebhookSecretResponse> => {
      const response: {data: RotateWebhookSecretResponse} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(id)}/rotate-secret`,
        method: 'POST',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: (_data, id) => {
      queryClient.invalidateQueries({queryKey: [WebhookQueryKeys.WEBHOOKS, id]}).catch(() => {
        // Ignore invalidation errors
      });
    },
  });
}
