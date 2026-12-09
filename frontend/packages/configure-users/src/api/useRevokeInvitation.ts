// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {useTranslation} from 'react-i18next';
import UserQueryKeys from '../constants/user-query-keys';
import type {Invitation} from '../models/invitations';

/**
 * Revokes a pending invitation. Its link stops working; the record stays listed as revoked.
 */
export default function useRevokeInvitation(): UseMutationResult<Invitation, Error, string> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient: ReturnType<typeof useQueryClient> = useQueryClient();
  const {t} = useTranslation('users');
  const {showToast} = useToast();

  return useMutation<Invitation, Error, string>({
    mutationFn: async (invitationId: string): Promise<Invitation> => {
      const response: {data: Invitation} = await http.request({
        url: `${getServerUrl()}/users/invitations/${encodeURIComponent(invitationId)}/revoke`,
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({queryKey: [UserQueryKeys.INVITATIONS]}).catch(() => null);
      showToast(t('invitations.revoke.success', 'Invitation revoked'), 'success');
    },
  });
}
