// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Stack, Typography} from '@wso2/oxygen-ui';
import {useMemo, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import CheckboxWithHint from './CheckboxWithHint';
import DraftTextField from './DraftTextField';
import type {CommonResourcePropertiesPropsInterface} from './types';
import type {StepData} from '../../../../models/steps';

function OUExecutorProperties({resource, onChange}: CommonResourcePropertiesPropsInterface): ReactNode {
  const {t} = useTranslation();

  const properties = useMemo(() => {
    const stepData = resource?.data as StepData | undefined;
    return stepData?.properties ?? {};
  }, [resource]);

  return (
    <Stack sx={{gap: 2}}>
      <Typography variant="body2" sx={{color: 'text.secondary'}}>
        {t('flows:core.executions.ouExecutor.description')}
      </Typography>

      <DraftTextField
        labelPlacement="top"
        label={t('flows:core.executions.ouExecutor.parentOuId.label')}
        helperText={t('flows:core.executions.ouExecutor.parentOuId.hint')}
        id="parent-ou-id"
        value={(properties['parentOuId'] as string) || ''}
        onCommit={(value) => onChange('data.properties.parentOuId', value, resource)}
        placeholder={t('flows:core.executions.ouExecutor.parentOuId.placeholder')}
        fullWidth
        size="small"
      />

      <CheckboxWithHint
        checked={properties['generateOuHandle'] === true}
        label={t('flows:core.executions.ouExecutor.generateOuHandle.label')}
        hint={t('flows:core.executions.ouExecutor.generateOuHandle.hint')}
        onChange={(checked) => onChange('data.properties.generateOuHandle', checked, resource)}
      />
    </Stack>
  );
}

export default OUExecutorProperties;
