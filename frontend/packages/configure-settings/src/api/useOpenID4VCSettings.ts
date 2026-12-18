// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseMutationResult,
  type UseQueryResult,
} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import SettingsQueryKeys from '../constants/settings-query-keys';
import type {OpenID4VCValue} from '../models/openid4vc';

/**
 * A project's VC settings: the blocks of the VC settings the project sets for itself.
 *
 * @public
 */
export interface OpenID4VCSettings {
  id: string;
  projectId: string;
  settings: OpenID4VCValue;
  isReadOnly?: boolean;
}

/**
 * Reads the VC settings of a project, or null when the project follows the general settings.
 * Backed by GET /openid4vc-settings?projectId=.
 *
 * @param projectId - The project
 * @returns TanStack Query result with the settings record or null
 *
 * @public
 */
export function useGetOpenID4VCSettings(projectId: string | undefined): UseQueryResult<OpenID4VCSettings | null> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useQuery<OpenID4VCSettings | null>({
    queryKey: [SettingsQueryKeys.OPENID4VC_SETTINGS, projectId],
    enabled: Boolean(projectId),
    queryFn: async (): Promise<OpenID4VCSettings | null> => {
      const response: {data: {openid4vcSettings?: OpenID4VCSettings[]}} = await http.request({
        url: `${getServerUrl()}/openid4vc-settings?projectId=${encodeURIComponent(projectId ?? '')}`,
        method: 'GET',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);
      return response.data.openid4vcSettings?.find((p) => p.projectId === projectId) ?? null;
    },
  });
}

/**
 * Variables of {@link useSaveOpenID4VCSettings}: the blocks to keep, or null to return to the general settings.
 *
 * @public
 */
export interface SaveOpenID4VCSettingsVariables {
  projectId: string;
  /** The settings record being replaced, when one exists. */
  current: OpenID4VCSettings | null;
  /** The blocks the project sets; null or empty removes the settings record. */
  settings: OpenID4VCValue | null;
}

/**
 * Creates, replaces or removes a project's VC settings.
 *
 * @param successMessage - The confirmation shown once saved
 * @returns TanStack Query mutation
 *
 * @public
 */
export function useSaveOpenID4VCSettings(
  successMessage: string,
): UseMutationResult<OpenID4VCSettings | null, Error, SaveOpenID4VCSettingsVariables> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient: ReturnType<typeof useQueryClient> = useQueryClient();
  const {showToast} = useToast();

  return useMutation<OpenID4VCSettings | null, Error, SaveOpenID4VCSettingsVariables>({
    mutationFn: async ({projectId, current, settings}: SaveOpenID4VCSettingsVariables): Promise<OpenID4VCSettings | null> => {
      const base = `${getServerUrl()}/openid4vc-settings`;
      const empty: boolean = !settings || Object.keys(settings).length === 0;
      if (empty) {
        if (current) {
          await http.request({url: `${base}/${current.id}`, method: 'DELETE'} as unknown as Parameters<
            typeof http.request
          >[0]);
        }
        return null;
      }
      const response: {data: OpenID4VCSettings} = await http.request({
        url: current ? `${base}/${current.id}` : base,
        method: current ? 'PUT' : 'POST',
        headers: {'Content-Type': 'application/json'},
        data: {projectId, settings},
      } as unknown as Parameters<typeof http.request>[0]);
      return response.data;
    },
    onSuccess: async (saved, {projectId}) => {
      await queryClient.cancelQueries({queryKey: [SettingsQueryKeys.OPENID4VC_SETTINGS, projectId]});
      queryClient.setQueryData([SettingsQueryKeys.OPENID4VC_SETTINGS, projectId], saved);
      showToast(successMessage, 'success');
    },
  });
}
