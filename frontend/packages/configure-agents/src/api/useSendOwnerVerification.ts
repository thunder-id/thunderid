// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, type UseMutationResult} from '@tanstack/react-query';
import {useConfig} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {
  AdministrationFlowInput,
  readSentVerificationLink,
  startAdminInitiatedFlow,
  type HttpLike,
  type SentVerificationLink,
} from '@thunderid/utils';

export interface SendOwnerVerificationVariables {
  agentId: string;
  /** Handle of the flow to start, from the server's `adminAgentOwnerVerificationFlow` setting. */
  handle: string;
}

/**
 * Starts the agent owner verification flow for an agent. The flow sends the agent's owner a link; the
 * owner is verified once they open it and confirm, so nothing about the agent changes here. The caller shows
 * where the link went, or the failure, where the administrator sent it from.
 */
export default function useSendOwnerVerification(): UseMutationResult<
  SentVerificationLink,
  Error,
  SendOwnerVerificationVariables
> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();

  return useMutation<SentVerificationLink, Error, SendOwnerVerificationVariables>({
    // Not executeAdministrationFlow: it treats INCOMPLETE as a failure, but this flow pauses once the link is sent.
    mutationFn: async ({agentId, handle}: SendOwnerVerificationVariables): Promise<SentVerificationLink> => {
      const result = await startAdminInitiatedFlow(http as unknown as HttpLike, getServerUrl(), handle, {
        [AdministrationFlowInput.SUBJECT]: agentId,
      });

      return readSentVerificationLink(result);
    },
  });
}
