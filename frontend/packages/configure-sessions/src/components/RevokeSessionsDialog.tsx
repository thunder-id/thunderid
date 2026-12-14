// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {getErrorMessage, isForbidden} from '@thunderid/utils';
import {
  Alert,
  Button,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  Typography,
} from '@wso2/oxygen-ui';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import RevocationResult from './RevocationResult';
import useRevokeSessions from '../api/useRevokeSessions';
import useSessionDevice from '../hooks/useSessionDevice';
import type {Session} from '../models/session';

/**
 * What the revocation dialog is open for: one session, or every session of a user or an agent.
 */
export type RevokeSessionsRequest = {session: Session} | {userId: string} | {agentId: string};

export interface RevokeSessionsDialogProps {
  /** What to revoke. The dialog is open while it is set. */
  request: RevokeSessionsRequest | null;
  /** Whether these are the signed-in admin's own sessions, so revoking can end the Console's session too. */
  ownSessions?: boolean;
  onClose: () => void;
}

/**
 * Confirms revoking one session or every session of a user or an agent, then reports what revoking did for each of
 * their participants. A failure is shown in the dialog, which stays open so the admin can try again.
 */
export default function RevokeSessionsDialog({
  request,
  ownSessions = false,
  onClose,
}: RevokeSessionsDialogProps): JSX.Element {
  const {t} = useTranslation('sessions');
  const revoke = useRevokeSessions();
  // Keeps what the dialog was opened for while it fades out, after the parent has cleared the request.
  const [shown, setShown] = useState<RevokeSessionsRequest | null>(request);
  if (request !== null && request !== shown) {
    setShown(request);
  }
  const session = shown && 'session' in shown ? shown.session : undefined;
  const device = useSessionDevice(session);
  const all = shown !== null && !session;
  const agent = (shown !== null && 'agentId' in shown) || session?.subjectType === 'agent';
  const result = revoke.data;

  const handleClose = (): void => {
    if (revoke.isPending) return;
    onClose();
  };

  const handleExited = (): void => {
    revoke.reset();
    setShown(null);
  };

  const handleConfirm = (): void => {
    if (!shown) return;
    revoke.mutate('session' in shown ? {sessionId: shown.session.id} : shown);
  };

  let error: string | null = null;
  if (revoke.error && isForbidden(revoke.error)) {
    error = t('revoke.forbidden', "You don't have permission to revoke these sessions.");
  } else if (revoke.error) {
    error = all
      ? getErrorMessage(revoke.error, t, 'revoke.errorAll', 'Failed to revoke the sessions.')
      : getErrorMessage(revoke.error, t, 'revoke.error', 'Failed to revoke the session.');
  }

  let title: string;
  let content: JSX.Element;
  let actions: JSX.Element;
  if (result?.sessions.length === 0) {
    title = t('revoke.result.nothingTitle', 'Nothing to revoke');
    content = (
      <DialogContentText>
        {all
          ? t('revoke.result.noneLeft', 'There were no sessions left to revoke.')
          : t('revoke.result.alreadyEnded', 'This session had already ended.')}
      </DialogContentText>
    );
    actions = (
      <Button variant="contained" onClick={handleClose}>
        {t('common:actions.done', 'Done')}
      </Button>
    );
  } else if (result) {
    title = all
      ? t('revoke.result.allTitle', {
          count: result.sessions.length,
          defaultValue_one: '{{count}} session revoked',
          defaultValue_other: '{{count}} sessions revoked',
        })
      : t('revoke.result.sessionTitle', 'Session revoked');
    content = (
      <>
        <Typography variant="body2" sx={{color: 'text.secondary', mb: 2}}>
          {all ? t('revoke.result.grouped', 'Grouped by participant') : device}
        </Typography>
        <RevocationResult sessions={result.sessions} grouped={all} agentSessions={agent} />
      </>
    );
    actions = (
      <Button variant="contained" onClick={handleClose}>
        {t('common:actions.done', 'Done')}
      </Button>
    );
  } else {
    let submitLabel = t('revoke.confirm.submit', 'Revoke');
    if (revoke.isPending) {
      submitLabel = t('revoke.confirm.pending', 'Revoking...');
    } else if (all) {
      submitLabel = t('revoke.confirm.submitAll', 'Revoke all');
    }
    let message: string;
    if (all && agent) {
      message = t(
        'revoke.confirm.agentAllMessage',
        'Every session of the agent ends, and the participants in them lose their access.',
      );
    } else if (all) {
      message = t(
        'revoke.confirm.allMessage',
        'Every session of the user ends, and the participants in them lose their access.',
      );
    } else if (session?.subjectDisplayName) {
      message = t(
        'revoke.confirm.userSessionMessage',
        "{{user}}'s session on {{device}} ends, and its participants lose their access.",
        {user: session.subjectDisplayName, device},
      );
    } else {
      message = t(
        'revoke.confirm.sessionMessage',
        'The session on {{device}} ends, and its participants lose their access.',
        {device},
      );
    }
    title = all
      ? t('revoke.confirm.allTitle', 'Revoke all sessions')
      : t('revoke.confirm.sessionTitle', 'Revoke session');
    content = (
      <>
        <DialogContentText sx={{mb: 2}}>{message}</DialogContentText>
        {ownSessions && (
          <Alert severity="info" sx={{mb: 2}}>
            {all
              ? t(
                  'revoke.confirm.ownAll',
                  "These include the session you're using the Console with, so the Console loses its access and you'll need to sign in again.",
                )
              : t(
                  'revoke.confirm.ownSession',
                  "If this is the session you're using the Console with, the Console loses its access and you'll need to sign in again.",
                )}
          </Alert>
        )}
        <Alert severity="warning">
          {agent
            ? t('revoke.confirm.agentDisclaimer', "This can't be undone, though the agent can sign in again.")
            : t('revoke.confirm.disclaimer', "This can't be undone, though the user can sign in again.")}
        </Alert>
        {error && (
          <Alert severity="error" sx={{mt: 2}}>
            {error}
          </Alert>
        )}
      </>
    );
    actions = (
      <>
        <Button onClick={handleClose} disabled={revoke.isPending}>
          {t('common:actions.cancel', 'Cancel')}
        </Button>
        <Button onClick={handleConfirm} color="error" variant="contained" disabled={revoke.isPending}>
          {submitLabel}
        </Button>
      </>
    );
  }

  return (
    <Dialog
      open={request !== null}
      onClose={handleClose}
      maxWidth="sm"
      fullWidth
      slotProps={{transition: {onExited: handleExited}}}
    >
      <DialogTitle>{title}</DialogTitle>
      <DialogContent>{content}</DialogContent>
      <DialogActions>{actions}</DialogActions>
    </Dialog>
  );
}
