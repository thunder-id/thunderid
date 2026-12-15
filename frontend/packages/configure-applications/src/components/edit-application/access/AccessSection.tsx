// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {zodResolver} from '@hookform/resolvers/zod';
import {SettingsCard} from '@thunderid/components';
import {useGetUserTypes} from '@thunderid/configure-user-types';
import {getUserTypeLabel} from '@thunderid/utils';
import {
  Autocomplete,
  Chip,
  CircularProgress,
  FormControl,
  FormLabel,
  Stack,
  Switch,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {useEffect} from 'react';
import {useForm, Controller} from 'react-hook-form';
import {useTranslation} from 'react-i18next';
import {z} from 'zod';
import ApplicationConstants from '../../../constants/application-constants';
import type {Application} from '../../../models/application';

/**
 * Props for the {@link AccessSection} component.
 */
interface AccessSectionProps {
  /**
   * The application being edited
   */
  application: Application;
  /**
   * Partial application object containing edited fields
   */
  editedApp: Partial<Application>;
  /**
   * Callback function to handle field value changes
   * @param field - The application field being updated
   * @param value - The new value for the field
   */
  onFieldChange: (field: keyof Application, value: unknown) => void;
  /**
   * Callback function to handle validation changes
   * @param hasErrors - Boolean indicating if the access settings have validation errors
   */
  onValidationChange?: (hasErrors: boolean) => void;
  /**
   * Whether to show user-facing access config (allowed user types and agent sign-in). Hidden for
   * clients with no user-facing grant.
   */
  showUserAccessConfig?: boolean;
  /**
   * Whether the application can't be edited here
   */
  readOnly?: boolean;
}

/**
 * Section component for managing application access settings.
 *
 * Provides configuration for:
 * - Allowed user types selection
 * - Agent sign-in toggle
 * - Application access URL, with room for future access-related configuration (e.g. discoverability)
 *
 * Includes form validation using Zod schema and react-hook-form.
 *
 * @param props - Component props
 * @returns Access settings UI within SettingsCards
 */
export default function AccessSection({
  application,
  editedApp,
  onFieldChange,
  onValidationChange = undefined,
  showUserAccessConfig = true,
  readOnly = false,
}: AccessSectionProps) {
  const {t} = useTranslation();
  const {data: userTypesData, isLoading: loadingUserTypes} = useGetUserTypes();

  // Options and stored values are handles; labels show the display name, falling back to the handle.
  const userTypeOptions = userTypesData?.types.map((schema) => schema.handle) ?? [];
  const getLabel = (handle: string): string => getUserTypeLabel(userTypesData?.types ?? [], handle);

  // Agent access is a single on/off choice in the console: on allows every agent type, off allows none.
  // Any non-empty list, such as an older `['default']`, shows as on, and a list that names agent types
  // is spelled out, since turning the switch back on allows every agent type instead.
  const allowedAgentTypes = editedApp.allowedAgentTypes ?? application.allowedAgentTypes ?? [];
  const isAgentSignInEnabled = allowedAgentTypes.length > 0;
  const restrictedAgentTypes = allowedAgentTypes.includes(ApplicationConstants.ALL_AGENT_TYPES)
    ? []
    : allowedAgentTypes;

  const handleAgentSignInToggle = (enabled: boolean): void => {
    onFieldChange('allowedAgentTypes', enabled ? [ApplicationConstants.ALL_AGENT_TYPES] : []);
  };

  const agentSignInLabel = t('applications:edit.access.agentSignIn.toggle.label', 'Enable agent sign-in');

  const accessSchema = z.object({
    url: z.string().url('Please enter a valid URL').or(z.literal('')).optional(),
  });

  type AccessFormData = z.infer<typeof accessSchema>;

  const {
    control,
    trigger,
    formState: {errors},
  } = useForm<AccessFormData>({
    resolver: zodResolver(accessSchema),
    mode: 'onChange',
    defaultValues: {
      url: editedApp.url ?? application.url ?? '',
    },
  });

  // Validate default values on mount so stale validation state doesn't survive a remount.
  useEffect(() => {
    void trigger();
  }, [trigger]);

  // Effect to notify parent component of validation state changes.
  useEffect(() => {
    if (onValidationChange) {
      onValidationChange(!!errors.url);
    }
  }, [errors.url, onValidationChange]);

  return (
    <Stack spacing={3}>
      {showUserAccessConfig && (
        <SettingsCard
          title={t('applications:edit.access.sections.userTypes.title', 'Allowed user types')}
          description={t(
            'applications:edit.access.sections.userTypes.description',
            'Choose which user types can sign up through this application.',
          )}
        >
          <FormControl fullWidth>
            <FormLabel htmlFor="allowed-user-types-autocomplete">
              {t('applications:edit.general.labels.allowedUserTypes')}
            </FormLabel>
            <Autocomplete
              multiple
              fullWidth
              id="allowed-user-types-autocomplete"
              options={userTypeOptions}
              getOptionLabel={getLabel}
              value={editedApp.allowedUserTypes ?? application.allowedUserTypes ?? []}
              onChange={(_event, newValue) => onFieldChange('allowedUserTypes', newValue)}
              loading={loadingUserTypes}
              disabled={readOnly}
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
        </SettingsCard>
      )}

      {showUserAccessConfig && (
        <SettingsCard
          title={t('applications:edit.access.sections.agentSignIn.title', 'Agent sign-in')}
          description={t(
            'applications:edit.access.sections.agentSignIn.description',
            'Allow agents of any agent type to sign in to this application using the sign-in flow.',
          )}
          headerAction={
            <Switch
              checked={isAgentSignInEnabled}
              onChange={(event) => handleAgentSignInToggle(event.target.checked)}
              disabled={readOnly}
              slotProps={{input: {'aria-label': agentSignInLabel}}}
            />
          }
        >
          {restrictedAgentTypes.length > 0 ? (
            <Typography variant="body2" sx={{color: 'text.secondary'}}>
              {t(
                'applications:edit.access.agentSignIn.restricted',
                'Only agents of these agent types can sign in now: {{types}}. Turning agent sign-in off and on again allows every agent type.',
                {types: restrictedAgentTypes.join(', ')},
              )}
            </Typography>
          ) : null}
        </SettingsCard>
      )}

      <SettingsCard
        title={t('applications:edit.access.sections.applicationAccess.title', 'Application access')}
        description={t(
          'applications:edit.access.sections.applicationAccess.description',
          'Configure where this application is accessed from.',
        )}
      >
        <Controller
          name="url"
          control={control}
          render={({field}) => (
            <TextField
              labelPlacement="top"
              label={t('applications:edit.general.labels.applicationUrl')}
              {...field}
              onChange={(e) => {
                field.onChange(e);
                onFieldChange('url', e.target.value);
              }}
              fullWidth
              id="application-url-input"
              placeholder="https://example.com"
              error={!!errors.url}
              helperText={errors.url?.message ?? t('applications:edit.general.applicationUrl.hint')}
              disabled={readOnly}
            />
          )}
        />
      </SettingsCard>
    </Stack>
  );
}
