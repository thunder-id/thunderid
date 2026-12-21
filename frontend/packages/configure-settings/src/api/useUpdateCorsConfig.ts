// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import SettingsQueryKeys from '../constants/settings-query-keys';
import type {CorsConfigResponse, CorsValue} from '../models/responses';

/**
 * Variables for the {@link useUpdateCorsConfig} mutation.
 *
 * @public
 */
export interface UpdateCorsConfigVariables {
  /**
   * The writable CORS value to persist.
   */
  data: CorsValue;
}

/**
 * Updates the writable layer of the CORS server-config section.
 *
 * @param options - Set `showSuccessToast` to false when the caller saves origins as a side step of
 * another action that shows its own confirmation, so one action gives one success message.
 * @returns TanStack Query mutation for updating allowed origins.
 *
 * @public
 */
export default function useUpdateCorsConfig({
  showSuccessToast = true,
}: {showSuccessToast?: boolean} = {}): UseMutationResult<CorsConfigResponse, Error, UpdateCorsConfigVariables> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient: ReturnType<typeof useQueryClient> = useQueryClient();
  const {t} = useTranslation();
  const {showToast} = useToast();

  return useMutation<CorsConfigResponse, Error, UpdateCorsConfigVariables>({
    mutationFn: async ({data}: UpdateCorsConfigVariables): Promise<CorsConfigResponse> => {
      const serverUrl: string = getServerUrl();

      const response: {
        data: CorsConfigResponse;
      } = await http.request({
        url: `${serverUrl}/server-config/cors`,
        method: 'PUT',
        headers: {
          'Content-Type': 'application/json',
        },
        data,
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: (data) => {
      // PUT returns the full config, so keep the read model in sync without a refetch.
      queryClient.setQueryData([SettingsQueryKeys.SERVER_CONFIG, SettingsQueryKeys.CORS], data);
      if (showSuccessToast) {
        showToast(t('settings:cors.save.success', 'Allowed origins updated.'), 'success');
      }
    },
  });
}
