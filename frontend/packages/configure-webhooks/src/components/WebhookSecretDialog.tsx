// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CopyableField} from '@thunderid/components';
import {Alert, Button, Dialog, DialogActions, DialogContent, DialogTitle, Stack} from '@wso2/oxygen-ui';
import type {ReactNode} from 'react';
import {useTranslation} from 'react-i18next';

export interface WebhookSecretDialogProps {
  /** The secret to show; the dialog is open while one is set. */
  secret: string | null;
  /** When set, the previous secret keeps signing deliveries until this time. */
  previousSecretExpiresAt?: string;
  onClose: () => void;
}

/** Shows a signing secret the one time the server returns it. */
export default function WebhookSecretDialog({
  secret,
  previousSecretExpiresAt = undefined,
  onClose,
}: WebhookSecretDialogProps): ReactNode {
  const {t} = useTranslation();

  return (
    <Dialog open={secret !== null} maxWidth="sm" fullWidth>
      <DialogTitle>{t('webhooks:secret.title', 'Signing secret')}</DialogTitle>
      <DialogContent>
        <Stack spacing={2}>
          <Alert severity="warning">
            {t(
              'webhooks:secret.warning',
              'Copy this secret and store it with your endpoint now. You will not be able to see it again.',
            )}
          </Alert>
          <CopyableField label={t('webhooks:secret.label', 'Secret')} value={secret ?? ''} />
          {previousSecretExpiresAt && (
            <Alert severity="info">
              {t(
                'webhooks:secret.overlap',
                'Until {{time}}, each delivery is signed with both the new and the previous secret, so your endpoint can switch over without missing events.',
                {time: new Date(previousSecretExpiresAt).toLocaleString()},
              )}
            </Alert>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button variant="contained" onClick={onClose}>
          {t('webhooks:secret.done', 'I have copied the secret')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
