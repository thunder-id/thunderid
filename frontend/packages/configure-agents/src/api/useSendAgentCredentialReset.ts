// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useMutation, type UseMutationResult} from '@tanstack/react-query';
import {useConfig, useToast} from '@thunderid/contexts';
import {useThunderID} from '@thunderid/react';
import {sendCredentialResetLink, type HttpLike} from '@thunderid/utils';
import {useTranslation} from 'react-i18next';

/**
 * Variables for the send agent credential reset link mutation.
 */
export interface SendAgentCredentialResetVariables {
  agentId: string;
  /**
   * Name of the credential attribute to reset, such as `password`.
   */
  credential: string;
  /**
   * Display name of the credential, for the success toast.
   */
  label: string;
  /**
   * Handle of the flow to start, from the server's `adminAgentCredentialResetFlow` setting.
   */
  handle: string;
}

/**
 * Asks an agent's owner to set a new credential for the agent by starting the administrator-initiated agent
 * credential reset flow the server configures. The flow emails the owner a link, never the agent, removes the
 * current credential, and pauses; the owner finishes it from the link. Failures are left to the caller to show.
 *
 * @returns TanStack Query mutation object for sending an agent credential reset link
 */
export default function useSendAgentCredentialReset(): UseMutationResult<
  void,
  Error,
  SendAgentCredentialResetVariables
> {
  const {http} = useThunderID();
  const {getServerUrl} = useConfig();
  const {t} = useTranslation('agents');
  const {showToast} = useToast();

  return useMutation<void, Error, SendAgentCredentialResetVariables>({
    mutationFn: ({agentId, credential, handle}): Promise<void> =>
      sendCredentialResetLink(http as unknown as HttpLike, getServerUrl(), handle, agentId, credential),
    onSuccess: (_data, {label}) => {
      showToast(
        t(
          'credentialResetLink.sent',
          "Reset link sent to the agent's owner. {{credential}} no longer works until the owner sets a new one.",
          {credential: label},
        ),
        'success',
      );
    },
  });
}
