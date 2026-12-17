// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {getErrorMessage} from '@thunderid/utils';
import {Alert, Button, Dialog, DialogActions, DialogContent, DialogContentText, DialogTitle} from '@wso2/oxygen-ui';
import {useState, type ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import useDeleteWebhook from '../api/useDeleteWebhook';
import type {Webhook} from '../models/webhook';

export interface WebhookDeleteDialogProps {
  /** The webhook to delete; the dialog is open while one is set. */
  webhook: Webhook | null;
  onClose: () => void;
  onDeleted?: () => void;
}

/** Confirms deleting a webhook. It closes only once the webhook is deleted. */
export default function WebhookDeleteDialog({
  webhook,
  onClose,
  onDeleted = undefined,
}: WebhookDeleteDialogProps): ReactNode {
  const {t} = useTranslation();
  const deleteWebhook = useDeleteWebhook();
  const [error, setError] = useState<string | null>(null);

  const handleCancel = (): void => {
    if (deleteWebhook.isPending) return;
    setError(null);
    deleteWebhook.reset();
    onClose();
  };

  const handleConfirm = (): void => {
    if (!webhook) return;

    setError(null);
    deleteWebhook.mutate(webhook.id, {
      onSuccess: () => {
        onClose();
        onDeleted?.();
      },
      onError: (err: Error) => {
        setError(getErrorMessage(err, t, 'webhooks:delete.error', 'Failed to delete the webhook. Please try again.'));
      },
    });
  };

  return (
    <Dialog open={webhook !== null} onClose={handleCancel} maxWidth="sm" fullWidth>
      <DialogTitle>{t('webhooks:delete.title', 'Delete webhook')}</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{mb: 2}}>
          {t('webhooks:delete.message', 'Are you sure you want to delete the webhook "{{name}}"?', {
            name: webhook?.name,
          })}
        </DialogContentText>
        <Alert severity="warning">
          {t(
            'webhooks:delete.disclaimer',
            'This action cannot be undone. Events stop going to the endpoint, and its pending deliveries are dropped.',
          )}
        </Alert>
        {error && (
          <Alert severity="error" sx={{mt: 2}}>
            {error}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={handleCancel} disabled={deleteWebhook.isPending}>
          {t('common:actions.cancel', 'Cancel')}
        </Button>
        <Button onClick={handleConfirm} color="error" variant="contained" disabled={deleteWebhook.isPending}>
          {deleteWebhook.isPending ? t('common:status.deleting', 'Deleting...') : t('common:actions.delete', 'Delete')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
