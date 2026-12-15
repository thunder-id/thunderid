// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {SettingsCard} from '@thunderid/components';
import {FlowType, useFlowOpensHere, useGetFlows} from '@thunderid/configure-flows';
import {Box, Typography, TextField, Autocomplete, CircularProgress, Alert} from '@wso2/oxygen-ui';
import {useTranslation, Trans} from 'react-i18next';
import {Link} from 'react-router';
import useApplicationRoutes from '../../../hooks/useApplicationRoutes';
import type {Application} from '../../../models/application';

/**
 * Props for the {@link RecoveryFlowSection} component.
 */
interface RecoveryFlowSectionProps {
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
 * Section component for selecting recovery flow.
 *
 * Provides:
 * - Toggle switch to enable/disable recovery flow
 * - Autocomplete dropdown to select from available recovery flows
 * - Loading state while fetching flows
 *
 * @param props - Component props
 * @returns Recovery flow selection UI within a SettingsCard
 */
export default function RecoveryFlowSection({
  application,
  editedApp,
  onFieldChange,
  entityLabel = 'application',
  readOnly = false,
}: RecoveryFlowSectionProps) {
  const routes = useApplicationRoutes();
  const {t} = useTranslation();
  const selectedFlowId = editedApp.recoveryFlowId ?? application.recoveryFlowId;
  const {data: recoveryFlowsData, isLoading: loadingRecoveryFlows} = useGetFlows({
    flowType: FlowType.RECOVERY,
    limit: 100,
    fetchAllPages: true,
    includeAll: true,
  });

  const recoveryFlowOptions = recoveryFlowsData?.flows ?? [];
  // A flow of another project has no page here, so its name is not a link.
  const opensHere = useFlowOpensHere(recoveryFlowOptions.find((flow) => flow.id === selectedFlowId));

  return (
    <SettingsCard
      title={t('applications:edit.flows.labels.recoveryFlow')}
      description={t(
        'applications:edit.flows.labels.recoveryFlow.description',
        'Let people recover their account when signing in through this {{entity}}.',
        {entity: entityLabel},
      )}
      enabled={editedApp.isRecoveryFlowEnabled ?? application.isRecoveryFlowEnabled ?? false}
      onToggle={readOnly ? undefined : (enabled) => onFieldChange('isRecoveryFlowEnabled', enabled)}
    >
      {selectedFlowId && (
        <Alert severity="info" sx={{mb: 2}}>
          <Trans
            i18nKey="applications:edit.flows.recoveryFlow.alert"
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
        options={recoveryFlowOptions}
        getOptionLabel={(option) => (typeof option === 'string' ? option : option.name)}
        value={recoveryFlowOptions.find((flow) => flow.id === selectedFlowId) ?? null}
        onChange={(_event, newValue) => onFieldChange('recoveryFlowId', newValue?.id ?? '')}
        loading={loadingRecoveryFlows}
        disabled={readOnly}
        renderInput={(params) => (
          <TextField
            {...params}
            placeholder={t('applications:edit.flows.recoveryFlow.placeholder')}
            helperText={t('applications:edit.flows.recoveryFlow.hint', {entity: entityLabel})}
            slotProps={{
              ...params.slotProps,

              input: {
                ...params.slotProps.input,
                endAdornment: (
                  <>
                    {loadingRecoveryFlows ? <CircularProgress color="inherit" size={20} /> : null}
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
