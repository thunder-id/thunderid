// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Alert, FormLabel, MenuItem, Select, Stack, Typography} from '@wso2/oxygen-ui';
import {useCallback, useContext, useMemo, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import CheckboxWithHint from './CheckboxWithHint';
import {INVITE_LINK_EXPOSABLE_FLOW_TYPES, INVITE_MODES} from './constants';
import type {CommonResourcePropertiesPropsInterface} from './types';
import FlowTypeContext from '../../../../context/FlowTypeContext';
import type {StepData} from '../../../../models/steps';

function InviteProperties({resource, onChange}: CommonResourcePropertiesPropsInterface): ReactNode {
  const {t} = useTranslation();
  const flowType = useContext(FlowTypeContext);

  const currentMode = useMemo(() => {
    const stepData = resource?.data as StepData | undefined;
    return (stepData?.action?.executor as {mode?: string})?.mode ?? '';
  }, [resource]);

  const isLinkExposed = (resource?.data as StepData | undefined)?.properties?.['exposeInviteLink'] === true;
  const offersLinkExposure = flowType !== undefined && INVITE_LINK_EXPOSABLE_FLOW_TYPES.has(flowType);

  const handleModeChange = useCallback(
    (selectedMode: string): void => {
      const modeConfig = INVITE_MODES.find((mode) => mode.value === selectedMode);

      const updatedData = {
        ...((resource?.data as StepData) ?? {}),
        action: {
          ...((resource?.data as StepData)?.action ?? {}),
          executor: {
            ...((resource?.data as StepData)?.action?.executor ?? {}),
            mode: selectedMode,
          },
        },
        display: {
          ...((resource?.data as StepData)?.['display'] ?? {}),
          label: modeConfig?.displayLabel ?? 'Invite',
        },
      };

      onChange('data', updatedData, resource);
    },
    [resource, onChange],
  );

  return (
    <Stack gap={2}>
      <Typography variant="body2" color="text.secondary">
        {t('flows:core.executions.invite.description')}
      </Typography>

      <div>
        <FormLabel htmlFor="invite-mode-select">{t('flows:core.executions.invite.mode.label')}</FormLabel>
        <Select
          id="invite-mode-select"
          value={currentMode}
          onChange={(e) => handleModeChange(e.target.value)}
          displayEmpty
          fullWidth
        >
          <MenuItem value="" disabled>
            {t('flows:core.executions.invite.mode.placeholder')}
          </MenuItem>
          {INVITE_MODES.map((mode) => (
            <MenuItem key={mode.value} value={mode.value}>
              {t(mode.translationKey)}
            </MenuItem>
          ))}
        </Select>
      </div>

      {/* Offered in generate mode, and in any mode where it is already on so it can be turned off. */}
      {offersLinkExposure && (currentMode === 'generate' || isLinkExposed) && (
        <CheckboxWithHint
          checked={isLinkExposed}
          label={t(
            'flows:core.executions.invite.exposeInviteLink.label',
            'Include the invite link in the flow response',
          )}
          hint={t(
            'flows:core.executions.invite.exposeInviteLink.hint',
            "Adds the link to the flow's API response, so the application that runs the flow can share it instead of an email or SMS.",
          )}
          onChange={(checked) => onChange('data.properties.exposeInviteLink', checked, resource)}
        />
      )}
      {offersLinkExposure && isLinkExposed && (
        <Alert severity="warning">
          {t(
            'flows:core.executions.invite.exposeInviteLink.warning',
            'Anyone with the link can continue the flow. Turn this on only when the application that runs the flow is meant to have it, and not when the link confirms an email address or phone number.',
          )}
        </Alert>
      )}
    </Stack>
  );
}

export default InviteProperties;
