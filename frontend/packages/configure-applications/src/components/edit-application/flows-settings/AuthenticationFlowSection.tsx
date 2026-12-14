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
 * Props for the {@link AuthenticationFlowSection} component.
 */
interface AuthenticationFlowSectionProps {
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
 * Section component for selecting authentication flow.
 *
 * Provides:
 * - Autocomplete dropdown to select from available authentication flows
 * - Link to edit the currently selected flow
 * - Link to create new flows
 * - Loading state while fetching flows
 *
 * @param props - Component props
 * @returns Authentication flow selection UI within a SettingsCard
 */
export default function AuthenticationFlowSection({
  application,
  editedApp,
  onFieldChange,
  entityLabel = 'application',
  readOnly = false,
}: AuthenticationFlowSectionProps) {
  const routes = useApplicationRoutes();
  const {t} = useTranslation();
  const selectedFlowId = editedApp.authFlowId ?? application.authFlowId;
  const {data: authFlowsData, isLoading: loadingAuthFlows} = useGetFlows({
    flowType: FlowType.AUTHENTICATION,
    limit: 100,
    fetchAllPages: true,
    includeAll: true,
  });

  const authFlowOptions = authFlowsData?.flows ?? [];
  // A flow of another project has no page here, so its name is not a link.
  const opensHere = useFlowOpensHere(authFlowOptions.find((flow) => flow.id === selectedFlowId));

  return (
    <SettingsCard
      title={t('applications:edit.flows.labels.authFlow')}
      description={t(
        'applications:edit.flows.labels.authFlow.description',
        'The flow used when someone signs in through this {{entity}}.',
        {entity: entityLabel},
      )}
    >
      {selectedFlowId && (
        <Alert severity="info" sx={{mb: 2}}>
          <Trans
            i18nKey="applications:edit.flows.authFlow.alert"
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
        options={authFlowOptions}
        getOptionLabel={(option) => (typeof option === 'string' ? option : option.name)}
        value={authFlowOptions.find((flow) => flow.id === selectedFlowId) ?? null}
        onChange={(_event, newValue) => onFieldChange('authFlowId', newValue?.id ?? '')}
        loading={loadingAuthFlows}
        disabled={readOnly}
        renderInput={(params) => (
          <TextField
            {...params}
            placeholder={t('applications:edit.flows.authFlow.placeholder')}
            helperText={t(
              'applications:edit.flows.authFlow.hint',
              'Select the flow that handles user sign-in for this {{entity}}.',
              {entity: entityLabel},
            )}
            slotProps={{
              ...params.slotProps,

              input: {
                ...params.slotProps.input,
                endAdornment: (
                  <>
                    {loadingAuthFlows ? <CircularProgress color="inherit" size={20} /> : null}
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
