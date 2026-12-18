// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryErrorNotice, SettingsCard} from '@thunderid/components';
import {getErrorMessage} from '@thunderid/utils';
import {
  Alert,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  Stack,
  TextField,
  Typography,
} from '@wso2/oxygen-ui';
import {useCallback, useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import {useGetIssuedCredentials, useSetIssuedCredentialStatus} from '../../api/useIssuedCredentials';
import type {IssuedCredential} from '../../models/openid4vc';

const STATUS_COLOR: Record<IssuedCredential['status'], 'success' | 'warning' | 'error'> = {
  valid: 'success',
  suspended: 'warning',
  invalid: 'error',
};

/**
 * Lists the credentials issued to a user and revokes, suspends or reinstates them. A revocation is final.
 *
 * @returns The rendered card
 *
 * @public
 */
export default function IssuedCredentialsCard(): JSX.Element {
  const {t} = useTranslation();
  const [input, setInput] = useState<string>('');
  const [userId, setUserId] = useState<string>('');
  const {data, error, refetch, isFetching} = useGetIssuedCredentials(userId);
  const setStatus = useSetIssuedCredentialStatus();
  // The credential awaiting confirmation of its revocation, which cannot be undone.
  const [revoking, setRevoking] = useState<IssuedCredential | null>(null);

  const tForErrors = useCallback(
    (key: string, options?: Record<string, unknown>): string =>
      t(key.includes(':') ? key : `settings:openid4vc.issued.${key}`, options),
    [t],
  );

  const change = (credential: IssuedCredential, status: IssuedCredential['status']): void => {
    setStatus.reset();
    setStatus.mutate({id: credential.id, status});
  };

  const closeRevoke = (): void => {
    if (setStatus.isPending) return;
    setStatus.reset();
    setRevoking(null);
  };

  const confirmRevoke = (): void => {
    if (!revoking) return;
    setStatus.mutate({id: revoking.id, status: 'invalid'}, {onSuccess: () => setRevoking(null)});
  };

  const statusError: string | undefined = setStatus.error
    ? getErrorMessage(setStatus.error, tForErrors, 'update.error', 'Failed to change the credential status.')
    : undefined;

  return (
    <SettingsCard
      title={t('settings:openid4vc.issued.title', 'Issued credentials')}
      description={t(
        'settings:openid4vc.issued.description',
        "Revoke or suspend a user's credentials. Verifiers see the change when their cached status list expires.",
      )}
    >
      <Stack spacing={2}>
        <Stack direction="row" spacing={1}>
          <TextField
            size="small"
            label={t('settings:openid4vc.issued.userId', 'User ID')}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                setUserId(input.trim());
              }
            }}
            slotProps={{htmlInput: {'data-testid': 'openid4vc-issued-user-id'}}}
          />
          <Button variant="outlined" onClick={() => setUserId(input.trim())} disabled={isFetching}>
            {t('settings:openid4vc.issued.search', 'Show credentials')}
          </Button>
        </Stack>
        {error && (
          <QueryErrorNotice
            error={error}
            t={tForErrors}
            variant="inline"
            fallbackKey="settings:openid4vc.issued.load.error"
            fallbackDefaultValue="No credentials found for this user, or you may not manage them."
            onRetry={() => void refetch()}
          />
        )}
        {statusError && !revoking && <Alert severity="error">{statusError}</Alert>}
        {data?.length === 0 && (
          <Typography variant="body2" color="text.secondary">
            {t('settings:openid4vc.issued.none', 'This user holds no credential with a status.')}
          </Typography>
        )}
        {data?.map((credential) => (
          <Stack
            key={credential.id}
            direction="row"
            spacing={2}
            sx={{alignItems: 'center', justifyContent: 'space-between'}}
            data-testid="openid4vc-issued-row"
          >
            <Stack>
              <Typography variant="body2">{credential.credentialConfigurationId}</Typography>
              <Typography variant="caption" color="text.secondary">
                {t('settings:openid4vc.issued.dates', 'Issued {{issued}} · expires {{expires}}', {
                  issued: new Date(credential.issuedAt).toLocaleString(),
                  expires: new Date(credential.expiresAt).toLocaleDateString(),
                })}
              </Typography>
            </Stack>
            <Stack direction="row" spacing={1} sx={{alignItems: 'center'}}>
              <Chip
                size="small"
                color={STATUS_COLOR[credential.status]}
                label={t(`settings:openid4vc.issued.status.${credential.status}`, credential.status)}
              />
              {credential.status === 'valid' && (
                <Button
                  size="small"
                  onClick={() => change(credential, 'suspended')}
                  disabled={setStatus.isPending}
                  aria-label={t('settings:openid4vc.issued.suspendNamed', 'Suspend {{name}}', {
                    name: credential.credentialConfigurationId,
                  })}
                >
                  {t('settings:openid4vc.issued.suspend', 'Suspend')}
                </Button>
              )}
              {credential.status === 'suspended' && (
                <Button
                  size="small"
                  onClick={() => change(credential, 'valid')}
                  disabled={setStatus.isPending}
                  aria-label={t('settings:openid4vc.issued.reinstateNamed', 'Reinstate {{name}}', {
                    name: credential.credentialConfigurationId,
                  })}
                >
                  {t('settings:openid4vc.issued.reinstate', 'Reinstate')}
                </Button>
              )}
              {credential.status !== 'invalid' && (
                <Button
                  size="small"
                  color="error"
                  onClick={() => {
                    setStatus.reset();
                    setRevoking(credential);
                  }}
                  disabled={setStatus.isPending}
                  aria-label={t('settings:openid4vc.issued.revokeNamed', 'Revoke {{name}}', {
                    name: credential.credentialConfigurationId,
                  })}
                >
                  {t('settings:openid4vc.issued.revoke', 'Revoke')}
                </Button>
              )}
            </Stack>
          </Stack>
        ))}
      </Stack>
      <Dialog open={revoking !== null} onClose={closeRevoke} maxWidth="sm" fullWidth>
        <DialogTitle>{t('settings:openid4vc.issued.revokeTitle', 'Revoke credential')}</DialogTitle>
        <DialogContent>
          <DialogContentText sx={{mb: 2}}>
            {t('settings:openid4vc.issued.confirmRevoke', 'Revoke this credential? This cannot be undone.')}
          </DialogContentText>
          {statusError && <Alert severity="error">{statusError}</Alert>}
        </DialogContent>
        <DialogActions>
          <Button onClick={closeRevoke} disabled={setStatus.isPending}>
            {t('common:actions.cancel', 'Cancel')}
          </Button>
          <Button onClick={confirmRevoke} color="error" variant="contained" disabled={setStatus.isPending}>
            {t('settings:openid4vc.issued.revoke', 'Revoke')}
          </Button>
        </DialogActions>
      </Dialog>
    </SettingsCard>
  );
}
