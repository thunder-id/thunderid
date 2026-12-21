// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import {CRITERIA_REVOCATION_MODES} from './constants';
import ModeSelectorProperties from './ModeSelectorProperties';
import type {CommonResourcePropertiesPropsInterface} from './types';

/**
 * Configures whether the criteria revocation node revokes or advances the cutoff after the change.
 */
function CriteriaRevocationProperties({resource, onChange}: CommonResourcePropertiesPropsInterface): ReactNode {
  const {t} = useTranslation();

  return (
    <ModeSelectorProperties
      resource={resource}
      onChange={onChange}
      modes={CRITERIA_REVOCATION_MODES}
      selectId="criteria-revocation-mode-select"
      fallbackLabel="Revoke Tokens"
      description={t(
        'flows:core.executions.criteriaRevocation.description',
        'Persist every token criterion from the trusted revocation plan. In a self flow, revoke the tokens issued to the signed-in user, in an administrator-initiated flow, those of the user it was started for, and in a sign-in or recovery flow, those issued earlier to the user it signs in or recovers.',
      )}
      label={t('flows:core.executions.criteriaRevocation.mode.label', 'Mode')}
      placeholder={t('flows:core.executions.criteriaRevocation.mode.placeholder', 'Select a mode')}
      hint={t(
        'flows:core.executions.criteriaRevocation.mode.hint',
        'Revoke runs before the change. Advance revocation cutoff runs after the change commits, closing the window a token could be minted in. A node without a mode revokes.',
      )}
    />
  );
}

export default CriteriaRevocationProperties;
