// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {ConnectionTypes, useConnectionInstances} from '@thunderid/configure-connections';
import {
  Alert,
  Autocomplete,
  Chip,
  FormHelperText,
  FormLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {useMemo, type ReactNode, type SyntheticEvent} from 'react';
import {useTranslation} from 'react-i18next';
import CheckboxWithHint from './CheckboxWithHint';
import DraftTextField from './DraftTextField';
import type {CommonResourcePropertiesPropsInterface} from './types';
import {clampToInteger, omitProperty} from './utils';
import VariableBinding from './VariableBinding';
import {BOOLEAN_VARIABLES} from './variableBindingTypes';
import useResourceFieldError from '../../../../hooks/useResourceFieldError';
import type {StepData} from '../../../../models/steps';

const toKeyList = (value: unknown): string[] =>
  Array.isArray(value) ? value.map((key) => String(key).trim()).filter((key) => key !== '') : [];

/**
 * `responseKeys` alone may also be stored as a comma-separated string; `inputKeys` and `runtimeDataKeys` are read only
 * as lists.
 */
const toResponseKeyList = (value: unknown): string[] => toKeyList(typeof value === 'string' ? value.split(',') : value);

const DEFAULT_MAX_ATTEMPTS = 5;

type ExtensionVariant = 'extension' | 'authentication' | 'federation';

interface ExtensionPropertiesProps extends CommonResourcePropertiesPropsInterface {
  /**
   * Which step the panel renders. `extension` is the generic service call. `authentication` lists authentication
   * endpoint connections and also exposes the federated sign-in toggles. `federation` lists Identity Provider (Custom)
   * connections and exposes only the connection and the toggles, since the provider is reached by redirect rather than
   * by inputs.
   */
  variant?: ExtensionVariant;
}

const RUNTIME_DATA_USER_ID = 'userID';
const RUNTIME_DATA_EXTENSION_PREFIX = 'extension.';

// Mirrors the server's allow list: only the user ID and data stored by an earlier extension may be sent.
const isSendableRuntimeDataKey = (key: string): boolean =>
  key === RUNTIME_DATA_USER_ID || key.startsWith(RUNTIME_DATA_EXTENSION_PREFIX);

interface KeyListFieldProps {
  id: string;
  label: string;
  placeholder: string;
  hint: string;
  error?: string;
  value: string[];
  onChange: (keys: string[]) => void;
}

function KeyListField({
  id,
  label,
  placeholder,
  hint,
  error = undefined,
  value,
  onChange,
}: KeyListFieldProps): ReactNode {
  return (
    <div>
      <FormLabel htmlFor={id}>{label}</FormLabel>
      <Autocomplete
        id={id}
        multiple
        freeSolo
        autoSelect
        clearOnBlur
        options={[] as string[]}
        value={value}
        onChange={(_event: SyntheticEvent, newValue: string[]) =>
          onChange([...new Set(newValue.map((key) => key.trim()).filter((key) => key !== ''))])
        }
        renderValue={(tags: string[], getItemProps) =>
          tags.map((tag: string, index: number) => {
            const {key, ...tagProps} = getItemProps({index});
            return <Chip key={key} size="small" label={tag} {...tagProps} />;
          })
        }
        renderInput={(params) => (
          <TextField
            {...params}
            size="small"
            placeholder={value.length === 0 ? placeholder : undefined}
            error={!!error}
          />
        )}
        fullWidth
        size="small"
      />
      <FormHelperText error={!!error}>{error ?? hint}</FormHelperText>
    </div>
  );
}

const CONNECTION_TYPE_BY_VARIANT = {
  extension: ConnectionTypes.HTTP,
  authentication: ConnectionTypes.AUTHENTICATION_ENDPOINT,
  federation: ConnectionTypes.CUSTOM_IDENTITY_PROVIDER,
} as const;

function ExtensionProperties({resource, onChange, variant = 'extension'}: ExtensionPropertiesProps): ReactNode {
  const {t} = useTranslation();
  const callsWithInputs = variant !== 'federation';
  const signsUsersIn = variant !== 'extension';
  const connectionsQuery = useConnectionInstances(CONNECTION_TYPE_BY_VARIANT[variant]);
  const connections = connectionsQuery.data ?? [];

  const properties = useMemo(() => {
    const stepData = resource?.data as StepData | undefined;
    return stepData?.properties ?? {};
  }, [resource]);

  const connectionId = (properties['connectionId'] as string | undefined) ?? '';
  const connectionUnlisted =
    !connectionsQuery.isLoading && connectionId !== '' && !connections.some((c) => c.id === connectionId);
  const connectionDangling = connectionsQuery.isSuccess && connectionUnlisted;
  const noConnections = connectionsQuery.isSuccess && connections.length === 0;
  const connectionFieldError: string = useResourceFieldError(resource?.id, 'data.properties.connectionId');
  const connectionError: string =
    connectionFieldError ||
    (connectionDangling
      ? t(
          'flows:core.executions.extension.connection.dangling',
          'This connection no longer exists. Select another connection.',
        )
      : '');
  const namespacePrefix = `extension.${resource?.id ?? t('flows:core.executions.extension.nodeIdPlaceholder', '<node ID>')}.`;
  const runtimeDataKeys = toKeyList(properties['runtimeDataKeys']);
  const unsendableRuntimeDataKeys = runtimeDataKeys.filter((key) => !isSendableRuntimeDataKey(key));
  const copy = {
    extension: {
      description: t(
        'flows:core.executions.extension.description',
        'Calls your service through a service endpoint connection and routes the flow on its answer.',
      ),
      placeholder: t('flows:core.executions.extension.connection.placeholder', 'Select a service endpoint connection'),
      hint: t(
        'flows:core.executions.extension.connection.hint',
        'The URL, headers, timeout and authentication come from the connection.',
      ),
      loadError: 'flows:core.executions.extension.connection.loadError',
      loadErrorDefault: 'Failed to load service endpoint connections.',
      noConnections: t(
        'flows:core.executions.extension.connection.noConnections',
        'No service endpoint connections exist. Create one under Connections, then select it here.',
      ),
    },
    authentication: {
      description: t(
        'flows:core.executions.extensionAuthentication.description',
        'Calls your service through an authentication endpoint connection. When the service verifies a user, the user is signed in the way a federated sign-in is.',
      ),
      placeholder: t(
        'flows:core.executions.extensionAuthentication.connection.placeholder',
        'Select an authentication endpoint connection',
      ),
      hint: t(
        'flows:core.executions.extensionAuthentication.connection.hint',
        'The URL, timeout and credential come from the connection, which also holds the attribute mapping and account linking.',
      ),
      loadError: 'flows:core.executions.extensionAuthentication.connection.loadError',
      loadErrorDefault: 'Failed to load authentication endpoint connections.',
      noConnections: t(
        'flows:core.executions.extensionAuthentication.connection.noConnections',
        'No authentication endpoint connections exist. Create one under Connections, then select it here.',
      ),
    },
    federation: {
      description: t(
        'flows:core.executions.extensionFederation.description',
        'Sends the user to your identity provider through an Identity Provider (Custom) connection. When the provider verifies the user, the user is signed in the way a federated sign-in is.',
      ),
      placeholder: t(
        'flows:core.executions.extensionFederation.connection.placeholder',
        'Select an Identity Provider (Custom) connection',
      ),
      hint: t(
        'flows:core.executions.extensionFederation.connection.hint',
        'The initiate and authenticate URLs and the credential come from the connection, which also holds the attribute mapping and account linking.',
      ),
      loadError: 'flows:core.executions.extensionFederation.connection.loadError',
      loadErrorDefault: 'Failed to load Identity Provider (Custom) connections.',
      noConnections: t(
        'flows:core.executions.extensionFederation.connection.noConnections',
        'No Identity Provider (Custom) connections exist. Create one under Connections, then select it here.',
      ),
    },
  }[variant];

  // The server refuses an empty list at save, so a cleared list is removed from the properties rather than stored.
  const handleKeyListChange = (property: string, keys: string[]): void => {
    if (keys.length > 0) {
      onChange(`data.properties.${property}`, keys, resource);
      return;
    }
    onChange('data.properties', omitProperty(properties, property), resource);
  };

  return (
    <Stack sx={{gap: 2}}>
      <Typography variant="body2" sx={{color: 'text.secondary'}}>
        {copy.description}
      </Typography>

      <div>
        <FormLabel id="extension-connection-label" htmlFor="extension-connection" required>
          {t('flows:core.executions.extension.connection.label', 'Connection')}
        </FormLabel>
        <Select
          labelId="extension-connection-label"
          id="extension-connection"
          value={connectionsQuery.isLoading || connectionDangling ? '' : connectionId}
          onChange={(e) => onChange('data.properties.connectionId', e.target.value, resource)}
          displayEmpty
          fullWidth
          size="small"
          disabled={connectionsQuery.isLoading || noConnections}
          error={!!connectionError}
        >
          <MenuItem value="" disabled>
            {connectionsQuery.isLoading ? t('common:status.loading', 'Loading...') : copy.placeholder}
          </MenuItem>
          {connections.map((connection) => (
            <MenuItem key={connection.id} value={connection.id}>
              {connection.name}
            </MenuItem>
          ))}
          {/* Keeps a stored id visible when the list failed to load, so the step does not look unset. */}
          {connectionUnlisted && !connectionDangling && <MenuItem value={connectionId}>{connectionId}</MenuItem>}
        </Select>
        <FormHelperText error={!!connectionError}>{connectionError || copy.hint}</FormHelperText>
      </div>

      {connectionsQuery.error && (
        <QueryErrorNotice
          error={connectionsQuery.error}
          t={t}
          variant="inline"
          fallbackKey={copy.loadError}
          fallbackDefaultValue={copy.loadErrorDefault}
          onRetry={() => void connectionsQuery.refetch()}
        />
      )}

      {noConnections && <Alert severity="warning">{copy.noConnections}</Alert>}

      {callsWithInputs && (
        <>
          <KeyListField
            id="extension-input-keys"
            label={t('flows:core.executions.extension.inputKeys.label', 'Inputs to send')}
            placeholder={t('flows:core.executions.extension.inputKeys.placeholder', 'username')}
            hint={t(
              'flows:core.executions.extension.inputKeys.hint',
              'User inputs to send to the service. None are sent by default. Add a password or code only when the service needs it.',
            )}
            value={toKeyList(properties['inputKeys'])}
            onChange={(keys) => handleKeyListChange('inputKeys', keys)}
          />

          {variant === 'extension' && (
            <KeyListField
              id="extension-runtime-data-keys"
              label={t('flows:core.executions.extension.runtimeDataKeys.label', 'Runtime data to send')}
              placeholder={t(
                'flows:core.executions.extension.runtimeDataKeys.placeholder',
                'extension.risk_check.riskScore',
              )}
              hint={t(
                'flows:core.executions.extension.runtimeDataKeys.hint',
                'Runtime data keys to send: userID, or data an earlier extension stored, named by its full key such as extension.risk_check.riskScore. When empty, only the user ID is sent.',
              )}
              error={
                unsendableRuntimeDataKeys.length > 0
                  ? t('flows:core.executions.extension.runtimeDataKeys.invalid', {
                      defaultValue: 'Only userID and keys that start with "extension." can be sent. Remove {{keys}}.',
                      keys: unsendableRuntimeDataKeys.join(', '),
                    })
                  : undefined
              }
              value={runtimeDataKeys}
              onChange={(keys) => handleKeyListChange('runtimeDataKeys', keys)}
            />
          )}

          <KeyListField
            id="extension-response-keys"
            label={t('flows:core.executions.extension.responseKeys.label', 'Stored response fields')}
            placeholder={t('flows:core.executions.extension.responseKeys.placeholder', 'riskScore')}
            hint={
              signsUsersIn
                ? t('flows:core.executions.extensionAuthentication.responseKeys.hint', {
                    defaultValue:
                      'Top-level response fields to store for later steps, stored with the {{prefix}} prefix. Later steps refer to a field by its full key, such as {{prefix}}riskScore. When empty, every top-level field except actionStatus, failureReason, failureDescription, redirectUrl, authenticatedUser and null values is stored. authenticatedUser signs the user in and is never stored.',
                    prefix: namespacePrefix,
                  })
                : t('flows:core.executions.extension.responseKeys.hint', {
                    defaultValue:
                      'Top-level response fields to store for later steps, stored with the {{prefix}} prefix. Later steps refer to a field by its full key, such as {{prefix}}riskScore. When empty, every top-level field except actionStatus, failureReason, failureDescription, redirectUrl and null values is stored.',
                    prefix: namespacePrefix,
                  })
            }
            value={toResponseKeyList(properties['responseKeys'])}
            onChange={(keys) => handleKeyListChange('responseKeys', keys)}
          />

          <DraftTextField
            labelPlacement="top"
            label={t('flows:core.executions.extension.maxAttempts.label', 'Max attempts')}
            helperText={t(
              'flows:core.executions.extension.maxAttempts.hint',
              'How many FAILED or INCOMPLETE answers this step accepts in one flow execution. After that, the step fails without calling the service, and the flow continues at onFailure, or ends if none is set.',
            )}
            id="extension-max-attempts"
            type="number"
            value={String((properties['maxAttempts'] as number | undefined) ?? DEFAULT_MAX_ATTEMPTS)}
            onCommit={(value) => onChange('data.properties.maxAttempts', Number(value), resource)}
            normalize={(raw) => clampToInteger(raw, 1, 20)}
            fullWidth
            size="small"
            slotProps={{htmlInput: {min: 1, max: 20, step: 1}}}
          />
        </>
      )}

      {signsUsersIn && (
        <Stack sx={{gap: 1}}>
          <VariableBinding
            inline
            resource={resource}
            onChange={onChange}
            propertyKey="allowAuthenticationWithoutLocalUser"
            accepts={BOOLEAN_VARIABLES}
            label={t(
              'flows:core.executions.federation.allowAuthenticationWithoutLocalUser.label',
              'Allow authentication without local user',
            )}
          >
            {({commit, label, value: stored}) => (
              <CheckboxWithHint
                checked={!!stored}
                onChange={commit}
                label={label}
                hint={t(
                  'flows:core.executions.federation.allowAuthenticationWithoutLocalUser.hint',
                  'Allow users to authenticate even when no matching local user exists.',
                )}
              />
            )}
          </VariableBinding>
          <VariableBinding
            inline
            resource={resource}
            onChange={onChange}
            propertyKey="allowRegistrationWithExistingUser"
            accepts={BOOLEAN_VARIABLES}
            label={t(
              'flows:core.executions.federation.allowRegistrationWithExistingUser.label',
              'Allow registration with existing user',
            )}
          >
            {({commit, label, value: stored}) => (
              <CheckboxWithHint
                checked={!!stored}
                onChange={commit}
                label={label}
                hint={t(
                  'flows:core.executions.federation.allowRegistrationWithExistingUser.hint',
                  'Allow existing users to proceed through registration flows.',
                )}
              />
            )}
          </VariableBinding>
        </Stack>
      )}

      {callsWithInputs && (
        <Typography variant="body2" sx={{color: 'text.secondary'}}>
          {variant === 'authentication'
            ? t(
                'flows:core.executions.extensionAuthentication.contract.hint',
                'To sign a user in, the service answers SUCCESS with authenticatedUser holding a subject and optional attributes. It can also answer FAILED, INCOMPLETE or ERROR.',
              )
            : t(
                'flows:core.executions.extension.contract.hint',
                'The service must answer with actionStatus SUCCESS, FAILED, INCOMPLETE or ERROR.',
              )}
        </Typography>
      )}
    </Stack>
  );
}

export default ExtensionProperties;
