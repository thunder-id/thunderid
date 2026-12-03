// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, useQueryClient, type UseMutationResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import SessionQueryKeys from '../constants/session-query-keys';
import type {SessionRevocationResponse, SessionRevocationTarget} from '../models/session';

/**
 * Custom hook to revoke one session, or every session of a user, through `DELETE /sessions`. The response
 * reports, for each revoked session, what revoking it did for each application. It shows no toast: the caller
 * shows that report.
 *
 * @returns TanStack Query mutation object for revoking sessions
 */
export default function useRevokeSessions(): UseMutationResult<
  SessionRevocationResponse,
  Error,
  SessionRevocationTarget
> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const queryClient: ReturnType<typeof useQueryClient> = useQueryClient();

  return useMutation<SessionRevocationResponse, Error, SessionRevocationTarget>({
    mutationFn: async (target: SessionRevocationTarget): Promise<SessionRevocationResponse> => {
      const url =
        'sessionId' in target
          ? `${getServerUrl()}/sessions/${encodeURIComponent(target.sessionId)}`
          : `${getServerUrl()}/sessions?${new URLSearchParams({userId: target.userId}).toString()}`;
      const response: {
        data?: SessionRevocationResponse | '';
      } = await http.request({
        url,
        method: 'DELETE',
        headers: {
          'Content-Type': 'application/json',
        },
      } as unknown as Parameters<typeof http.request>[0]);

      // A revocation that ends nothing answers 204, with no body.
      if (!response.data) {
        return {sessions: []};
      }
      return response.data;
    },
    onSuccess: () => {
      queryClient.invalidateQueries({queryKey: [SessionQueryKeys.SESSIONS]}).catch(() => {
        // Ignore invalidation errors
      });
    },
  });
}
