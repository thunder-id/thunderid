// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import UserQueryKeys from '../constants/user-query-keys';
import type {InvitationResendResponse} from '../models/invitations';

/**
 * Resends an invitation: a new link in the default flows, with its validity restarted.
 */
export default function useResendInvitation(): UseMutationResult<InvitationResendResponse, Error, string> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient: ReturnType<typeof useQueryClient> = useQueryClient();

  return useMutation<InvitationResendResponse, Error, string>({
    mutationFn: async (invitationId: string): Promise<InvitationResendResponse> => {
      const response: {data: InvitationResendResponse} = await http.request({
        url: `${getServerUrl()}/users/invitations/${encodeURIComponent(invitationId)}/resend`,
        method: 'POST',
        headers: {'Content-Type': 'application/json'},
      } as unknown as Parameters<typeof http.request>[0]);

      return response.data;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({queryKey: [UserQueryKeys.INVITATIONS]}).catch(() => null);
    },
  });
}
