// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {zodResolver} from '@hookform/resolvers/zod';
import {SettingsCard} from '@thunderid/components';
import {useGetUserTypes} from '@thunderid/configure-user-types';
import {getUserTypeLabel} from '@thunderid/utils';
import {
  Autocomplete,
  Box,
  Button,
  Chip,
  CircularProgress,
  FormControl,
  FormControlLabel,
  FormLabel,
  IconButton,
  Stack,
  Switch,
  TextField,
  Tooltip,
  Typography,
} from '@wso2/oxygen-ui';
import {Plus, Trash} from '@wso2/oxygen-ui-icons-react';
import type {ChangeEvent, JSX} from 'react';
import {useEffect, useState} from 'react';
import {Controller, useForm} from 'react-hook-form';
import {useTranslation} from 'react-i18next';
import {z} from 'zod';
import ApplicationConstants from '../../../constants/application-constants';
import type {Application} from '../../../models/application';
import {InboundAuthTypes} from '../../../models/inbound-auth';
import type {OAuth2Config} from '../../../models/oauth';
import {OAuth2GrantTypes} from '../../../models/oauth';
import validateMcpRedirectUri from '../../../utils/validateMcpRedirectUri';

/**
 * Props for the {@link McpAccessSection} component.
 *
 * @public
 */
export interface McpAccessSectionProps {
  /**
   * The application being edited
   */
  application: Application;

  /**
   * OAuth2 configuration for the application (optional)
   */
  oauth2Config?: OAuth2Config;

  /**
   * Callback function to handle field value changes
   * @param field - The application field being updated
   * @param value - The new value for the field
   */
  onFieldChange: (field: keyof Application, value: unknown) => void;

  /**
   * Whether the application is read-only, disabling all inputs
   */
  isReadOnly: boolean;

  /**
   * Callback to report whether this section currently has validation errors (feeds the Save bar).
   */
  onValidationChange?: (hasErrors: boolean) => void;
}

/**
 * Section component for an MCP client's access settings, in order: the allowed user
 * types (which user types can sign up through this client), whether agents may sign
 * in to it, its optional client URI, and its authorized redirect URIs — matching the React-template
 * General tab's Access card layout.
 *
 * Redirect URIs are validated against the MCP redirect URI rule (loopback or HTTPS) instead
 * of the generic AccessSection rule, and writes update back through
 * `onFieldChange('inboundAuthConfig', …)` by spreading the existing `oauth2Config` so backend
 * fields not modeled on the frontend survive round-trips.
 *
 * Shown only for user-delegated MCP clients — machine-to-machine clients act on
 * their own identity, not a user's, so none of these fields apply.
 *
 * @param props - The component props
 * @param props.application - The application being edited
 * @param props.oauth2Config - OAuth2 configuration for the application
 * @param props.onFieldChange - Callback invoked when the field value changes
 * @param props.isReadOnly - Whether the application is read-only
 * @param props.onValidationChange - Callback invoked with whether this section has validation errors
 *
 * @returns JSX element displaying the access card
 *
 * @example
 * ```tsx
 * <McpAccessSection
 *   application={application}
 *   oauth2Config={oauth2Config}
 *   onFieldChange={handleFieldChange}
 *   isReadOnly={false}
 * />
 * ```
 *
 * @public
 */
export default function McpAccessSection({
  application,
  oauth2Config = undefined,
  onFieldChange,
  isReadOnly,
  onValidationChange = undefined,
}: McpAccessSectionProps): JSX.Element {
  const {t} = useTranslation();
  const {data: userTypesData, isLoading: loadingUserTypes} = useGetUserTypes();

  // Options and stored values are handles; labels show the display name, falling back to the handle.
  const userTypeOptions = userTypesData?.types.map((schema) => schema.handle) ?? [];
  const getLabel = (handle: string): string => getUserTypeLabel(userTypesData?.types ?? [], handle);

  // Agent access is a single on/off choice in the console: on allows every agent type, off allows
  // none. Any non-empty list, such as an older `['default']`, shows as on, and a list that names agent
  // types is spelled out, since turning the switch back on allows every agent type instead.
  // Held locally because `application` carries saved values only, so the switch would otherwise
  // snap back until the edit is saved; the section is remounted on Save/Reset to reseed it.
  const [allowedAgentTypes, setAllowedAgentTypes] = useState<string[]>(() => application.allowedAgentTypes ?? []);
  const isAgentSignInEnabled = allowedAgentTypes.length > 0;
  const restrictedAgentTypes = allowedAgentTypes.includes(ApplicationConstants.ALL_AGENT_TYPES)
    ? []
    : allowedAgentTypes;

  const handleAgentSignInToggle = (enabled: boolean): void => {
    const next = enabled ? [ApplicationConstants.ALL_AGENT_TYPES] : [];
    setAllowedAgentTypes(next);
    onFieldChange('allowedAgentTypes', next);
  };

  const agentSignInLabel = t('applications:edit.access.agentSignIn.toggle.label', 'Enable agent sign-in');

  const clientUriSchema = z.object({
    url: z
      .string()
      .url(t('applications:edit.mcp.connect.clientUri.error.invalid', 'Please enter a valid URL'))
      .or(z.literal(''))
      .optional(),
  });

  type ClientUriFormData = z.infer<typeof clientUriSchema>;

  const {
    control,
    formState: {errors},
  } = useForm<ClientUriFormData>({
    resolver: zodResolver(clientUriSchema),
    mode: 'onChange',
    defaultValues: {
      url: application.url ?? '',
    },
  });

  const [redirectUris, setRedirectUris] = useState<string[]>(() => oauth2Config?.redirectUris ?? []);
  const [uriErrors, setUriErrors] = useState<Record<number, string>>({});
  // Redirect URIs only serve the authorization code flow, so a client without that grant (e.g. one
  // that only redeems assertions with the JWT bearer grant) can be saved without one.
  const isRedirectUriRequired = (oauth2Config?.grantTypes ?? []).includes(OAuth2GrantTypes.AUTHORIZATION_CODE);

  // An empty list renders as a bare "Add" button with no field to type into, which reads as
  // broken rather than "nothing added yet". Show one empty row by default instead; typing into it
  // (or removing it) operates on the real (currently empty) list via the index above.
  const displayRedirectUris = redirectUris.length > 0 ? redirectUris : [''];

  const updateRedirectUris = (uris: string[]): void => {
    if (!oauth2Config) return;

    const validUris = uris.map((uri) => uri.trim()).filter((uri) => uri !== '');
    const updatedConfig = {...oauth2Config, redirectUris: validUris};
    const updatedInboundAuth = application.inboundAuthConfig?.map((config) =>
      config.type === InboundAuthTypes.OAUTH2 ? {...config, config: updatedConfig} : config,
    );
    onFieldChange('inboundAuthConfig', updatedInboundAuth);
  };

  const handleUriChange = (index: number, value: string): void => {
    setRedirectUris((prev) => {
      const newUris = [...prev];
      newUris[index] = value;

      return newUris;
    });

    setUriErrors((prev) => {
      if (!(index in prev)) return prev;
      const newErrors = {...prev};
      delete newErrors[index];

      return newErrors;
    });
  };

  const handleUriBlur = (index: number): void => {
    const uri = redirectUris[index];
    const result = validateMcpRedirectUri(uri);
    const isOptionalBlank = !isRedirectUriRequired && !uri?.trim();

    if (result.valid || isOptionalBlank) {
      setUriErrors((prev) => {
        const newErrors = {...prev};
        delete newErrors[index];

        return newErrors;
      });
      updateRedirectUris(redirectUris);
    } else {
      setUriErrors((prev) => ({
        ...prev,
        [index]: t(result.errorKey ?? 'applications:onboarding.mcp.connection.redirectUris.error.invalid'),
      }));
    }
  };

  // Appends relative to what's on screen (displayRedirectUris), not the possibly-empty backing
  // `redirectUris` array — otherwise the first click while the list is empty turns [] into [''],
  // which renders identically to the placeholder row already shown and looks like nothing happened.
  const handleAddUri = (): void => {
    setRedirectUris([...displayRedirectUris, '']);
  };

  const handleRemoveUri = (index: number): void => {
    const newUris = redirectUris.filter((_, i) => i !== index);
    setRedirectUris(newUris);

    setUriErrors((prev) => {
      const reindexed: Record<number, string> = {};
      Object.entries(prev).forEach(([key, value]) => {
        const oldIndex = parseInt(key, 10);
        if (oldIndex > index) {
          reindexed[oldIndex - 1] = value;
        } else if (oldIndex < index) {
          reindexed[oldIndex] = value;
        }
      });

      return reindexed;
    });

    updateRedirectUris(newUris);
  };

  useEffect(() => {
    const nonEmptyUris = redirectUris.filter((uri) => uri.trim() !== '');
    const redirectUrisValid =
      (!isRedirectUriRequired || nonEmptyUris.length > 0) &&
      nonEmptyUris.every((uri) => validateMcpRedirectUri(uri).valid);
    const clientUriValid = !errors.url;
    onValidationChange?.(!(redirectUrisValid && clientUriValid));
  }, [redirectUris, isRedirectUriRequired, errors.url, onValidationChange]);

  return (
    <SettingsCard
      title={t('applications:edit.general.sections.access', 'Access')}
      description={t(
        'applications:edit.general.sections.access.description',
        "Configure who can access this application, where it's hosted, etc.",
      )}
    >
      <Stack spacing={3}>
        <FormControl fullWidth>
          <FormLabel htmlFor="mcp-allowed-user-types-autocomplete">
            {t('applications:edit.general.labels.allowedUserTypes', 'Allowed user types')}
          </FormLabel>
          <Autocomplete
            multiple
            fullWidth
            id="mcp-allowed-user-types-autocomplete"
            options={userTypeOptions}
            getOptionLabel={getLabel}
            value={application.allowedUserTypes ?? []}
            onChange={(_event, newValue) => onFieldChange('allowedUserTypes', newValue)}
            loading={loadingUserTypes}
            disabled={isReadOnly}
            renderInput={(params) => (
              <TextField
                {...params}
                placeholder={t('applications:edit.general.allowedUserTypes.placeholder')}
                helperText={t('applications:edit.general.allowedUserTypes.hint')}
                slotProps={{
                  ...params.slotProps,

                  input: {
                    ...params.slotProps.input,
                    endAdornment: (
                      <>
                        {loadingUserTypes ? <CircularProgress color="inherit" size={20} /> : null}
                        {params.slotProps.input.endAdornment}
                      </>
                    ),
                  },
                }}
              />
            )}
            renderValue={(value, getItemProps) =>
              value.map((option, index) => <Chip label={getLabel(option)} {...getItemProps({index})} key={option} />)
            }
            freeSolo={false}
            disableClearable={false}
          />
        </FormControl>

        <Box>
          <FormControlLabel
            control={
              <Switch
                checked={isAgentSignInEnabled}
                onChange={(event) => handleAgentSignInToggle(event.target.checked)}
                disabled={isReadOnly}
                slotProps={{input: {'aria-label': agentSignInLabel}}}
              />
            }
            label={<Typography variant="subtitle2">{agentSignInLabel}</Typography>}
          />
          <Typography variant="caption" sx={{color: 'text.secondary', display: 'block', ml: '52px'}}>
            {t(
              'applications:edit.access.agentSignIn.toggle.hint',
              'When enabled, agents of any agent type can sign in to this client using the sign-in flow.',
            )}
          </Typography>
          {restrictedAgentTypes.length > 0 && (
            <Typography variant="caption" sx={{color: 'text.secondary', display: 'block', ml: 6.5}}>
              {t(
                'applications:edit.access.agentSignIn.restricted',
                'Only agents of these agent types can sign in now: {{types}}. Turning agent sign-in off and on again allows every agent type.',
                {types: restrictedAgentTypes.join(', ')},
              )}
            </Typography>
          )}
        </Box>

        <Controller
          name="url"
          control={control}
          render={({field}) => (
            <TextField
              labelPlacement="top"
              label={t('applications:edit.mcp.connect.clientUri.label', 'Client URI')}
              {...field}
              onChange={(e) => {
                field.onChange(e);
                onFieldChange('url', e.target.value);
              }}
              fullWidth
              id="mcp-client-uri-input"
              placeholder="https://example.com"
              error={!!errors.url}
              helperText={
                errors.url?.message ??
                t('applications:edit.mcp.connect.clientUri.hint', 'Public homepage of this client (optional).')
              }
              disabled={isReadOnly}
            />
          )}
        />

        <FormControl fullWidth required={isRedirectUriRequired}>
          <FormLabel htmlFor="mcp-redirect-uris-section">
            {t('applications:edit.general.redirectUris.title', 'Authorized redirect URIs')}
          </FormLabel>
          <Typography variant="caption" sx={{color: 'text.secondary', display: 'block', mb: 2}}>
            {isRedirectUriRequired
              ? t(
                  'applications:onboarding.mcp.connection.redirectUris.hint',
                  'Each URI must be a loopback address (http://localhost or http://127.0.0.1) or use HTTPS. At least one is required.',
                )
              : t(
                  'applications:edit.mcp.connect.redirectUris.optionalHint',
                  'Each URI must be a loopback address (http://localhost or http://127.0.0.1) or use HTTPS. Needed only for the authorization code grant.',
                )}
          </Typography>

          <Stack spacing={2} id="mcp-redirect-uris-section">
            {displayRedirectUris.map((uri, index) => (
              // IMPORTANT: Do not remove the suppression since it affects functionality.
              // eslint-disable-next-line react/no-array-index-key
              <Stack key={index} direction="row" spacing={1} sx={{alignItems: 'flex-start'}}>
                <FormControl fullWidth required={isRedirectUriRequired} sx={{flex: 1}}>
                  <TextField
                    fullWidth
                    id={`mcp-redirect-uri-${index}-input`}
                    value={uri}
                    onChange={(e: ChangeEvent<HTMLInputElement>) => handleUriChange(index, e.target.value)}
                    onBlur={() => handleUriBlur(index)}
                    error={!!uriErrors[index]}
                    helperText={uriErrors[index]}
                    placeholder="https://your-app.example.com/callback"
                    disabled={isReadOnly}
                    sx={{'& input': {fontFamily: 'monospace', fontSize: '0.875rem'}}}
                  />
                </FormControl>
                <Tooltip title={t('common:actions.delete')}>
                  <IconButton
                    aria-label={t('common:actions.delete')}
                    onClick={() => handleRemoveUri(index)}
                    color="error"
                    sx={{mt: 1}}
                    disabled={isReadOnly}
                  >
                    <Trash size={20} />
                  </IconButton>
                </Tooltip>
              </Stack>
            ))}

            <Box>
              <Button
                variant="text"
                color="primary"
                size="small"
                startIcon={<Plus size={16} />}
                onClick={handleAddUri}
                disabled={isReadOnly}
              >
                {t('applications:onboarding.mcp.connection.redirectUris.addUri', 'Add redirect URI')}
              </Button>
            </Box>
          </Stack>
        </FormControl>
      </Stack>
    </SettingsCard>
  );
}
