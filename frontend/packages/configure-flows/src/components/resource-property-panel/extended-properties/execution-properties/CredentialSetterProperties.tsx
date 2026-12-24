// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {FormHelperText, FormLabel, MenuItem, Select, Stack} from '@wso2/oxygen-ui';
import {useContext, useMemo, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {
  CREDENTIAL_SETTER_MODES,
  CREDENTIAL_SETTER_SUBJECT_CATEGORIES,
  CREDENTIAL_SETTER_SUBJECT_CATEGORY_PROPERTY,
  CREDENTIAL_SETTER_VALIDATE_MODE,
} from './constants';
import ModeSelectorProperties from './ModeSelectorProperties';
import NoConfigProperties from './NoConfigProperties';
import type {CommonResourcePropertiesPropsInterface} from './types';
import FlowTypeContext from '../../../../context/FlowTypeContext';
import {FlowType} from '../../../../models/flows';
import type {StepData} from '../../../../models/steps';

/**
 * The mode a Credential Setter node without one runs.
 */
const DEFAULT_MODE = 'set';

/**
 * Selects what a Credential Setter node does. Outside an administrator-initiated flow it only sets a
 * credential, so there is nothing to configure, unless the node already names another mode, which
 * stays listed so it can be changed back. A validate node also names whether the flow resets users or agents.
 */
function CredentialSetterProperties({resource, onChange}: CommonResourcePropertiesPropsInterface): ReactNode {
  const {t} = useTranslation();
  // From the builder, which knows the type of an unsaved draft too, where there is no saved flow to read.
  const flowType = useContext(FlowTypeContext);
  const currentMode =
    ((resource?.data as StepData | undefined)?.action?.executor as {mode?: string} | undefined)?.mode ?? DEFAULT_MODE;
  const subjectCategory =
    ((resource?.data as StepData | undefined)?.properties?.[CREDENTIAL_SETTER_SUBJECT_CATEGORY_PROPERTY] as
      | string
      | undefined) ?? CREDENTIAL_SETTER_SUBJECT_CATEGORIES.USER;

  // Only validate reads subjectCategory, so a mode change away from it drops the property, which the server
  // refuses on any other mode.
  const handleModeChange: CommonResourcePropertiesPropsInterface['onChange'] = (key, value, target) => {
    const data = value as StepData;
    const mode = (data?.action?.executor as {mode?: string} | undefined)?.mode;
    if (key === 'data' && mode !== CREDENTIAL_SETTER_VALIDATE_MODE && data?.properties) {
      const properties = {...data.properties};
      delete properties[CREDENTIAL_SETTER_SUBJECT_CATEGORY_PROPERTY];
      onChange(key, {...data, properties}, target);
      return;
    }
    onChange(key, value, target);
  };

  // Every operation outside the builder; a mode already on the node stays listed so it can be changed.
  const modes = useMemo(
    () =>
      !flowType || flowType === FlowType.ADMIN_INITIATED
        ? CREDENTIAL_SETTER_MODES
        : CREDENTIAL_SETTER_MODES.filter((mode) => mode.value === DEFAULT_MODE || mode.value === currentMode),
    [currentMode, flowType],
  );

  if (modes.length === 1) {
    return <NoConfigProperties />;
  }

  return (
    <Stack sx={{gap: 2}}>
      <ModeSelectorProperties
        resource={resource}
        onChange={handleModeChange}
        modes={modes}
        defaultMode={DEFAULT_MODE}
        selectId="credential-setter-mode-select"
        fallbackLabel="Set Credentials"
        description={t(
          'flows:core.executions.credentialSetter.description',
          "Sets, validates or removes a user's or agent's credential.",
        )}
        label={t('flows:core.executions.credentialSetter.mode.label', 'Operation')}
        placeholder={t('flows:core.executions.credentialSetter.mode.placeholder', 'Select an operation')}
        hint={t(
          'flows:core.executions.credentialSetter.mode.hint',
          "In an administrator-initiated flow, Validate credential reset runs before the link is sent, Remove credential after it is emailed, and Set credentials when the user, or the agent's owner, submits the new value.",
        )}
      />
      {/* Validate decides which kind of entity the flow resets, and so which management provider checks it. */}
      {currentMode === CREDENTIAL_SETTER_VALIDATE_MODE && (
        <div>
          <FormLabel id="credential-setter-subject-category-label">
            {t('flows:core.executions.credentialSetter.subjectCategory.label', 'Resets')}
          </FormLabel>
          <Select
            id="credential-setter-subject-category-select"
            labelId="credential-setter-subject-category-label"
            value={subjectCategory}
            onChange={(e) =>
              onChange(`data.properties.${CREDENTIAL_SETTER_SUBJECT_CATEGORY_PROPERTY}`, e.target.value, resource)
            }
            fullWidth
          >
            <MenuItem value={CREDENTIAL_SETTER_SUBJECT_CATEGORIES.USER}>
              {t('flows:core.executions.credentialSetter.subjectCategory.user', 'User')}
            </MenuItem>
            <MenuItem value={CREDENTIAL_SETTER_SUBJECT_CATEGORIES.AGENT}>
              {t('flows:core.executions.credentialSetter.subjectCategory.agent', 'Agent')}
            </MenuItem>
          </Select>
          <FormHelperText>
            {t(
              'flows:core.executions.credentialSetter.subjectCategory.hint',
              "A user reset emails the user. An agent reset emails the agent's owner. The flow refuses a subject of the other kind.",
            )}
          </FormHelperText>
        </div>
      )}
    </Stack>
  );
}

export default CredentialSetterProperties;
