// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice} from '@thunderid/components';
import {Alert, Typography} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import useGetConnectionUsages from '../api/useGetConnectionUsages';
import {ConnectionTypes} from '../models/connection';

interface SubjectClaimChangeWarningProps {
  connectionId: string;
}

/**
 * Warns that changing a credential issuer's subject claim makes returning wallet holders sign in as
 * new users, since their links record the old claim, and lists the presentation definitions that
 * reference the issuer.
 */
export default function SubjectClaimChangeWarning({connectionId}: SubjectClaimChangeWarningProps): JSX.Element {
  const {t} = useTranslation('connections');
  const {data, error, refetch} = useGetConnectionUsages(ConnectionTypes.VC_ISSUER, connectionId);
  const definitions: string[] = (data?.usages ?? []).map((usage) => usage.displayName || usage.id);

  return (
    <>
      <Alert severity="warning" sx={{mt: 2}} data-testid="subject-claim-change-warning">
        {t(
          'detail.subjectClaim.changeWarning',
          'Changing the subject claim makes returning wallet holders sign in as new users, because their links record the old claim.',
        )}
        {definitions.length > 0 && (
          <>
            <Typography variant="body2" sx={{mt: 1}}>
              {t('detail.subjectClaim.affected', 'Presentation definitions that use this issuer:')}
            </Typography>
            <ul>
              {definitions.map((name) => (
                <li key={name}>{name}</li>
              ))}
            </ul>
          </>
        )}
      </Alert>
      {error && (
        <QueryErrorNotice
          error={error}
          t={t}
          variant="inline"
          fallbackKey="detail.usages.loadError"
          fallbackDefaultValue="Failed to load the resources that use this connection."
          onRetry={() => void refetch()}
        />
      )}
    </>
  );
}
