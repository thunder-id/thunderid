// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CredentialResetSection, type CredentialResetField, type CredentialResetLinkOption} from '@thunderid/components';
import {getErrorMessage} from '@thunderid/utils';
import {Stack} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import CertificateSection from './CertificateSection';
import ClientIdSection from './ClientIdSection';
import ClientSecretSection from './ClientSecretSection';
import useSendAgentCredentialReset from '../../../api/useSendAgentCredentialReset';
import useUpdateAgentCredentials from '../../../api/useUpdateAgentCredentials';
import useAgentCredentialResetLink from '../../../hooks/useAgentCredentialResetLink';
import {PERSONAL_AGENT_KIND, type Agent, type OAuthAgentConfig} from '../../../models/agent';

interface EditCredentialsSettingsProps {
  agent: Agent;
  editedAgent: Partial<Agent>;
  oauth2Config?: OAuthAgentConfig;
  onFieldChange: (field: keyof Agent, value: unknown) => void;
  /** The credentials the agent type declares, such as a password. None, or a personal agent, shows no reset. */
  credentialFields?: CredentialResetField[];
  /**
   * Names of the credentials a reset link can reset: the text credentials of the agent's type.
   */
  resetLinkFieldNames?: string[];
  /**
   * Whether the agent can't be edited here
   */
  readOnly?: boolean;
}

export default function EditCredentialsSettings({
  agent,
  editedAgent,
  oauth2Config = undefined,
  onFieldChange,
  credentialFields = [],
  resetLinkFieldNames = [],
  readOnly = false,
}: EditCredentialsSettingsProps): JSX.Element {
  const {t} = useTranslation();
  const updateCredentials = useUpdateAgentCredentials();
  const sendReset = useSendAgentCredentialReset();
  const {handle, heldReason} = useAgentCredentialResetLink(agent, editedAgent.owner);

  const handleOAuth2ConfigChange = (updates: Partial<OAuthAgentConfig>) => {
    const currentInboundAuth = editedAgent.inboundAuthConfig ?? agent.inboundAuthConfig ?? [];
    const updatedInboundAuth = currentInboundAuth.map((auth) =>
      auth.type === 'oauth2' ? {...auth, config: {...auth.config, ...updates} as OAuthAgentConfig} : auth,
    );
    onFieldChange('inboundAuthConfig', updatedInboundAuth);
  };

  // An encrypted ID token is encrypted to this certificate, so removing it while such a format is
  // selected would produce an invalid config. Used to block that removal. Agents have no UserInfo.
  const idTokenResponseType = oauth2Config?.token?.idToken?.responseType;
  const encryptionDependsOnCert = idTokenResponseType === 'JWE' || idTokenResponseType === 'NESTED_JWT';

  // The server refuses an administrator's secret regeneration (AGT-1059) and credential reset (AGT-1069) for a
  // personal agent, whose credentials its owner manages, so neither is offered for one.
  const isPersonalAgent = agent.kind === PERSONAL_AGENT_KIND;

  // Resolves an error through the `agents` catalog, as the secret regeneration dialog does.
  const agentsT = (key: string, options?: Record<string, unknown>) =>
    t(key.includes(':') ? key : `agents:${key}`, options);

  // The link goes to the agent's owner. A declarative or shared agent is read-only here; the server refuses a
  // control plane deployed one (AGT-1063).
  const getResetLink = (field: CredentialResetField): CredentialResetLinkOption | undefined => {
    if (!handle || readOnly || !resetLinkFieldNames.includes(field.fieldName)) {
      return undefined;
    }

    return {
      onSend: () => sendReset.mutateAsync({agentId: agent.id, credential: field.fieldName, label: field.label, handle}),
      getErrorMessage: (error) =>
        getErrorMessage(
          error,
          agentsT,
          'credentialResetLink.error',
          'Could not send the reset link. Please try again.',
        ),
      heldReason,
      label: t('agents:credentialResetLink.option', "Email the agent's owner a link to set a new {{label}}", {
        label: field.label.toLowerCase(),
      }),
      message: t(
        'agents:credentialResetLink.message',
        "The agent's owner will receive an email with a link to set a new {{label}}. The link never goes to the agent.",
        {label: field.label.toLowerCase()},
      ),
      warning: t(
        'agents:credentialResetLink.warning',
        "{{label}} stops working once the email is sent, and the agent's tokens are revoked. It stays unusable until the owner sets a new value from the link and gives it to the agent.",
        {label: field.label},
      ),
    };
  };

  return (
    <Stack spacing={3}>
      {oauth2Config && (
        <>
          <ClientIdSection oauth2Config={oauth2Config} />
          {!isPersonalAgent && (
            <ClientSecretSection agentId={agent.id} oauth2Config={oauth2Config} disabled={readOnly} />
          )}
          <CertificateSection
            certificate={oauth2Config.certificate}
            onCertificateChange={(cert) => handleOAuth2ConfigChange({certificate: cert})}
            required={oauth2Config.tokenEndpointAuthMethod === 'private_key_jwt'}
            encryptionDependsOnCert={encryptionDependsOnCert}
            disabled={readOnly}
          />
        </>
      )}
      {!isPersonalAgent && (
        <CredentialResetSection
          fields={credentialFields}
          disabled={readOnly}
          onReset={(field, newValue) =>
            updateCredentials.mutateAsync({agentId: agent.id, data: {credentials: {[field.fieldName]: newValue}}})
          }
          getErrorMessage={(error) =>
            getErrorMessage(
              error,
              agentsT,
              'updateCredentials.error',
              'Failed to update credentials. Please try again.',
            )
          }
          getResetLink={getResetLink}
        />
      )}
    </Stack>
  );
}
