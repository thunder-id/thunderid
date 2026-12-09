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
  TextField,
} from '@wso2/oxygen-ui';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import useResendInvitation from '../api/useResendInvitation';
import type {Invitation} from '../models/invitations';
import getUserErrorMessage from '../utils/getUserErrorMessage';

export interface ResendInvitationDialogProps {
  invitation: Invitation | null;
  onClose: () => void;
}

/**
 * Confirms resending an invitation's link, then shows the outcome: sent, or the link to share when it could not be
 * sent.
 */
export default function ResendInvitationDialog({invitation, onClose}: ResendInvitationDialogProps): JSX.Element {
  const {t} = useTranslation('users');
  const resend = useResendInvitation();
  const [copied, setCopied] = useState(false);

  const handleClose = (): void => {
    if (resend.isPending) return;
    resend.reset();
    setCopied(false);
    onClose();
  };

  const handleCopy = (link: string): void => {
    navigator.clipboard
      .writeText(link)
      .then(() => setCopied(true))
      .catch(() => setCopied(false));
  };

  const contactValue = invitation?.contact.value ?? '';
  const contact = contactValue !== '' ? contactValue : t('invitations.contact.link', 'Shared link');
  const result = resend.data;

  return (
    <Dialog open={invitation !== null} onClose={handleClose} maxWidth="sm" fullWidth>
      <DialogTitle>
        {result
          ? t('invitations.resend.doneTitle', 'Invitation sent again')
          : t('invitations.resend.title', 'Resend invitation?')}
      </DialogTitle>
      <DialogContent>
        {!result && (
          <DialogContentText>
            {contactValue
              ? t(
                  'invitations.resend.message',
                  'The invitation for {{contact}} is sent again with a new link, and its validity starts over. The link sent before stops working. If it is not delivered, you get the new link to share.',
                  {contact},
                )
              : t('invitations.resend.messageLink', 'This invitation gets a new link, and its validity starts over. The link shared before stops working.')}
          </DialogContentText>
        )}
        {result && !result.inviteLink && (
          <Alert severity="success">
            {contactValue
              ? t('invitations.resend.sent', 'The invitation was sent to {{contact}} again.', {contact})
              : t('invitations.resend.sentLink', 'The invitation link works again until its new expiry.')}
          </Alert>
        )}
        {result?.inviteLink && (
          <>
            <Alert severity="warning" sx={{mb: 2}}>
              {contactValue
                ? t(
                    'invitations.resend.shareLink',
                    'The invitation may not have reached {{contact}}. Share this link with them yourself.',
                    {contact},
                  )
                : t('invitations.resend.shareLinkOnly', 'Share this link with the person you are inviting.')}
            </Alert>
            <Box sx={{display: 'flex', gap: 1, alignItems: 'flex-start'}}>
              <TextField
                fullWidth
                size="small"
                label={t('invitations.resend.linkLabel', 'Invitation link')}
                value={result.inviteLink}
                slotProps={{input: {readOnly: true}}}
              />
              <Button variant="outlined" onClick={() => handleCopy(result.inviteLink ?? '')}>
                {copied ? t('invitations.resend.copied', 'Copied') : t('invitations.resend.copy', 'Copy')}
              </Button>
            </Box>
          </>
        )}
        {resend.error && (
          <Alert severity="error" sx={{mt: 2}}>
            {getUserErrorMessage(
              resend.error,
              t,
              'invitations.resend.error',
              'The invitation could not be sent again. Refresh the list and try again.',
            )}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        {result ? (
          <Button variant="contained" onClick={handleClose}>
            {t('invitations.resend.done', 'Done')}
          </Button>
        ) : (
          <>
            <Button onClick={handleClose} disabled={resend.isPending}>
              {t('common:actions.cancel', 'Cancel')}
            </Button>
            <Button
              variant="contained"
              disabled={resend.isPending || !invitation}
              onClick={() => invitation && resend.mutate(invitation.id)}
            >
              {resend.isPending
                ? t('invitations.resend.pending', 'Sending...')
                : t('invitations.actions.resend', 'Resend')}
            </Button>
          </>
        )}
      </DialogActions>
    </Dialog>
  );
}
