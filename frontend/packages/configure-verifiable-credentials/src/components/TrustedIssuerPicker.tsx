// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {IdMultiSelect} from '@thunderid/components';
import {Alert, FormControl, FormHelperText, FormLabel} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {Link} from 'react-router';
import useGetCredentialIssuers from '../api/useGetCredentialIssuers';
import useVerifiableCredentialRoutes from '../hooks/useVerifiableCredentialRoutes';

export interface TrustedIssuerPickerProps {
  /** IDs of the selected credential issuer connections. */
  value: string[];
  onChange: (ids: string[]) => void;
  /** The save error to show under the picker, such as mixed subject claims. */
  error?: string;
  /**
   * The organization unit that owns the definition. Only the credential issuers it owns or was shared are offered.
   */
  ouId?: string;
}

/**
 * Multi-select of the credential issuer connections a presentation definition trusts. With no
 * credential issuer configured yet, it points to creating one.
 */
export default function TrustedIssuerPicker({
  value,
  onChange,
  error = undefined,
  ouId = undefined,
}: TrustedIssuerPickerProps): JSX.Element {
  const {t} = useTranslation('verifiable-presentations');
  const routes = useVerifiableCredentialRoutes();
  const {data: issuers = [], isLoading, error: loadError, refetch} = useGetCredentialIssuers(ouId);
  const hasNoIssuers: boolean = !isLoading && !loadError && issuers.length === 0 && value.length === 0;

  return (
    <FormControl fullWidth required error={Boolean(error)}>
      <FormLabel htmlFor="vp-trusted-issuers">{t('form.issuerTrust.picker.label', 'Trusted issuers')}</FormLabel>
      {hasNoIssuers && (
        <Alert severity="info" sx={{mb: 1}} data-testid="trusted-issuer-empty">
          {t('form.issuerTrust.picker.empty', 'No credential issuer is configured yet.')}{' '}
          {/* A new tab keeps what the wizard holds so far; the list loads again when the user comes back. */}
          <Link to={routes.connections.create()} target="_blank" rel="noopener noreferrer">
            {t('form.issuerTrust.picker.create', 'Create a credential issuer connection')}
          </Link>
        </Alert>
      )}
      <IdMultiSelect
        id="vp-trusted-issuers"
        value={value}
        onChange={onChange}
        options={issuers}
        loading={isLoading}
        error={loadError}
        errorFallback={{key: 'form.issuerTrust.picker.loadError', defaultValue: 'Failed to load credential issuers.'}}
        onRetry={() => void refetch()}
        placeholder={t('form.issuerTrust.picker.placeholder', 'Select credential issuers')}
        noOptionsText={t('form.issuerTrust.picker.noOptions', 'No matching credential issuers.')}
        unavailableLabel={() => t('form.issuerTrust.picker.unavailable', 'Unavailable issuer')}
      />
      {error ? (
        <FormHelperText data-testid="trusted-issuer-error">{error}</FormHelperText>
      ) : (
        <FormHelperText>
          {t('form.issuerTrust.picker.hint', 'Presentations must come from one of these issuers. Choose 1 to 10.')}
        </FormHelperText>
      )}
    </FormControl>
  );
}
