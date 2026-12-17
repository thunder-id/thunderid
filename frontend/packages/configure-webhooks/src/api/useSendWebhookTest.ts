// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, type UseMutationResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import type {WebhookTestResult} from '../models/webhook';

/** Sends a signed `webhook.test` event to a subscription's endpoint once and returns how it answered. */
export default function useSendWebhookTest(): UseMutationResult<WebhookTestResult, Error, string> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useMutation<WebhookTestResult, Error, string>({
    mutationFn: async (id: string): Promise<WebhookTestResult> => {
      const response: {data: WebhookTestResult} = await http.request({
        url: `${getServerUrl()}/webhook-subscriptions/${encodeURIComponent(id)}/test`,
        method: 'POST',
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
  });
}
