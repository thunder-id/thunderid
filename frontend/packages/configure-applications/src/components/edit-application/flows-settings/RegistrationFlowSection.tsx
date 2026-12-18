// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {SettingsCard} from '@thunderid/components';
import {FlowType, useFlowOpensHere, useGetFlows} from '@thunderid/configure-flows';
import {Box, Typography, TextField, Autocomplete, CircularProgress, Alert} from '@wso2/oxygen-ui';
import {useTranslation, Trans} from 'react-i18next';
import {Link} from 'react-router';
import useApplicationRoutes from '../../../hooks/useApplicationRoutes';
import type {Application} from '../../../models/application';

/**
 * Props for the {@link RegistrationFlowSection} component.
 */
interface RegistrationFlowSectionProps {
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
   * Singular noun used to refer to the entity in user-visible copy (default: 'application').
   */
  entityLabel?: string;
  /**
   * Whether the application can't be edited here
   */
  readOnly?: boolean;
}

/**
 * Section component for selecting registration flow.
 *
 * Provides:
 * - Toggle switch to enable/disable registration flow
 * - Autocomplete dropdown to select from available registration flows
 * - Link to edit the currently selected flow
 * - Link to create new flows
 * - Loading state while fetching flows
 *
 * @param props - Component props
 * @returns Registration flow selection UI within a SettingsCard
 */
export default function RegistrationFlowSection({
  application,
  editedApp,
  onFieldChange,
  entityLabel = 'application',
  readOnly = false,
}: RegistrationFlowSectionProps) {
  const routes = useApplicationRoutes();
  const {t} = useTranslation();
  const selectedFlowId = editedApp.registrationFlowId ?? application.registrationFlowId;
  const {data: regFlowsData, isLoading: loadingRegFlows} = useGetFlows({
    flowType: FlowType.REGISTRATION,
    limit: 100,
    fetchAllPages: true,
    includeAll: true,
  });

  const regFlowOptions = regFlowsData?.flows ?? [];
  // A flow of another project has no page here, so its name is not a link.
  const opensHere = useFlowOpensHere(regFlowOptions.find((flow) => flow.id === selectedFlowId));

  return (
    <SettingsCard
      title={t('applications:edit.flows.labels.registrationFlow')}
      description={t(
        'applications:edit.flows.labels.registrationFlow.description',
        'Let people sign themselves up through this {{entity}}.',
        {entity: entityLabel},
      )}
      enabled={editedApp.isRegistrationFlowEnabled ?? application.isRegistrationFlowEnabled ?? false}
      onToggle={readOnly ? undefined : (enabled) => onFieldChange('isRegistrationFlowEnabled', enabled)}
    >
      {selectedFlowId && (
        <Alert severity="info" sx={{mb: 2}}>
          <Trans
            i18nKey="applications:edit.flows.registrationFlow.alert"
            components={[
              opensHere ? (
                <Link
                  key="edit"
                  to={routes.flows.detail(selectedFlowId)}
                  style={{color: 'inherit', fontWeight: 'bold', textDecoration: 'underline'}}
                />
              ) : (
                <span key="edit" />
              ),
              <Link
                key="create"
                to={routes.flows.list()}
                style={{color: 'inherit', fontWeight: 'bold', textDecoration: 'underline'}}
              />,
            ]}
          />
        </Alert>
      )}
      <Autocomplete
        fullWidth
        options={regFlowOptions}
        getOptionLabel={(option) => (typeof option === 'string' ? option : option.name)}
        value={regFlowOptions.find((flow) => flow.id === selectedFlowId) ?? null}
        onChange={(_event, newValue) => onFieldChange('registrationFlowId', newValue?.id ?? '')}
        loading={loadingRegFlows}
        disabled={readOnly}
        renderInput={(params) => (
          <TextField
            {...params}
            placeholder={t('applications:edit.flows.registrationFlow.placeholder')}
            helperText={t(
              'applications:edit.flows.registrationFlow.hint',
              'Select the flow that handles user registration for this {{entity}}.',
              {entity: entityLabel},
            )}
            slotProps={{
              ...params.slotProps,

              input: {
                ...params.slotProps.input,
                endAdornment: (
                  <>
                    {loadingRegFlows ? <CircularProgress color="inherit" size={20} /> : null}
                    {params.slotProps.input.endAdornment}
                  </>
                ),
              },
            }}
          />
        )}
        renderOption={(props, option) => (
          <li {...props} key={option.id}>
            <Box>
              <Typography variant="body1">{option.name}</Typography>
              <Typography variant="caption" sx={{color: 'text.secondary'}}>
                {option.handle}
              </Typography>
            </Box>
          </li>
        )}
      />
    </SettingsCard>
  );
}
