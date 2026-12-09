// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {Alert} from '@wso2/oxygen-ui';
import type {ReactNode} from 'react';
import {useTranslation} from 'react-i18next';

/**
 * Properties panel for the authenticator app (TOTP) steps. The steps have no settings of their own, so the panel
 * notes that users declared in a resource file cannot set up an authenticator app and so cannot pass the step.
 */
function TotpProperties(): ReactNode {
  const {t} = useTranslation();

  return (
    <Alert severity="info">
      {t(
        'flows:core.executions.totp.declarativeUsers',
        "Users declared in a resource file can't set up an authenticator app, so they can't get past this step.",
      )}
    </Alert>
  );
}

export default TotpProperties;
