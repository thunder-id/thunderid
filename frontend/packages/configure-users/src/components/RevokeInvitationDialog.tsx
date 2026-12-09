// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {
  Alert,
  Box,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  Typography,
} from '@wso2/oxygen-ui';
import type {JSX, ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import useGetOrganizationUnitHandle from '../api/useGetOrganizationUnitHandle';
import useGetUser from '../api/useGetUser';
import useRevokeInvitation from '../api/useRevokeInvitation';
import type {Invitation} from '../models/invitations';
import getUserErrorMessage from '../utils/getUserErrorMessage';

export interface RevokeInvitationDialogProps {
  invitation: Invitation | null;
  onClose: () => void;
}

function Detail({label, children}: {label: string; children: ReactNode}): JSX.Element {
  return (
    <>
      <Typography component="dt" variant="body2" color="text.secondary">
        {label}
      </Typography>
      <Typography component="dd" variant="body2" sx={{m: 0}}>
        {children}
      </Typography>
    </>
  );
}

/**
 * Confirms revoking a pending invitation.
 */
export default function RevokeInvitationDialog({invitation, onClose}: RevokeInvitationDialogProps): JSX.Element {
  const {t, i18n} = useTranslation('users');
  const revoke = useRevokeInvitation();
  const ouId = invitation?.ouId ?? '';
  const inviterId = invitation?.properties.invitedById ?? '';
  const {data: unitHandle} = useGetOrganizationUnitHandle(ouId || undefined);
  const {data: inviter} = useGetUser(invitation?.properties.invitedByType === 'user' ? inviterId : undefined);

  const handleClose = (): void => {
    if (revoke.isPending) return;
    revoke.reset();
    onClose();
  };

  const handleConfirm = (): void => {
    if (!invitation) return;
    revoke.mutate(invitation.id, {
      onSuccess: () => {
        revoke.reset();
        onClose();
      },
    });
  };

  const contact = invitation?.contact.value ?? '';
  const formatDate = (value: string | undefined): string =>
    value ? new Date(value).toLocaleString(i18n.language, {dateStyle: 'medium', timeStyle: 'short'}) : '-';

  return (
    <Dialog open={invitation !== null} onClose={handleClose} maxWidth="sm" fullWidth>
      <DialogTitle>
        {contact
          ? t('invitations.revoke.title', 'Revoke the invitation to {{contact}}?', {contact})
          : t('invitations.revoke.titleLink', 'Revoke this invitation?')}
      </DialogTitle>
      <DialogContent>
        <DialogContentText sx={{mb: 2}}>
          {contact
            ? t(
                'invitations.revoke.message',
                '{{contact}} can no longer use the invitation link. If they have already opened it, they cannot finish.',
                {contact},
              )
            : t(
                'invitations.revoke.messageLink',
                'The invitation link can no longer be used. If someone has already opened it, they cannot finish.',
              )}
        </DialogContentText>
        <Box
          component="dl"
          sx={{
            m: 0,
            mb: 2,
            px: 2,
            py: 1.5,
            display: 'grid',
            gridTemplateColumns: 'minmax(120px, auto) 1fr',
            columnGap: 2,
            rowGap: 1,
            border: 1,
            borderColor: 'divider',
            borderRadius: 1,
          }}
        >
          <Detail label={t('invitations.columns.organizationUnit', 'Organization unit')}>
            {unitHandle ?? (ouId || '-')}
          </Detail>
          <Detail label={t('invitations.columns.invitedBy', 'Invited by')}>
            {inviter?.display ?? (inviterId || '-')}
          </Detail>
          <Detail label={t('invitations.columns.sent', 'Sent')}>{formatDate(invitation?.sentAt)}</Detail>
          <Detail label={t('invitations.columns.expires', 'Expires')}>{formatDate(invitation?.expiresAt)}</Detail>
        </Box>
        <DialogContentText variant="body2">
          {t(
            'invitations.revoke.note',
            'You cannot undo this. The invitation stays in the list as revoked. To invite them again, send a new invitation.',
          )}
        </DialogContentText>
        {revoke.error && (
          <Alert severity="error" sx={{mt: 2}}>
            {getUserErrorMessage(
              revoke.error,
              t,
              'invitations.revoke.error',
              'The invitation could not be revoked. Refresh the list and try again.',
            )}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={handleClose} disabled={revoke.isPending}>
          {t('common:actions.cancel', 'Cancel')}
        </Button>
        <Button onClick={handleConfirm} color="error" variant="contained" disabled={revoke.isPending}>
          {revoke.isPending
            ? t('invitations.revoke.pending', 'Revoking...')
            : t('invitations.revoke.confirm', 'Revoke invitation')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
