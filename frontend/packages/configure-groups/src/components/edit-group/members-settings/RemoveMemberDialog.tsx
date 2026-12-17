// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {getErrorMessage} from '@thunderid/utils';
import {Dialog, DialogTitle, DialogContent, DialogContentText, DialogActions, Button, Alert} from '@wso2/oxygen-ui';
import {useState, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import useRemoveGroupMember from '../../../api/useRemoveGroupMember';
import type {Member} from '../../../models/group';

interface RemoveMemberDialogProps {
  groupId: string;
  member: Member;
  onClose: () => void;
}

/**
 * Dialog for confirming the removal of a member from a group.
 */
export default function RemoveMemberDialog({groupId, member, onClose}: RemoveMemberDialogProps): JSX.Element {
  const {t} = useTranslation('groups');
  const removeGroupMember = useRemoveGroupMember();
  const [error, setError] = useState<string | null>(null);

  const handleCancel = (): void => {
    if (removeGroupMember.isPending) return;
    onClose();
  };

  const handleConfirm = (): void => {
    setError(null);
    removeGroupMember.mutate(
      {groupId, member: {id: member.id, type: member.type}},
      {
        onSuccess: (): void => {
          onClose();
        },
        onError: (err: Error) => {
          setError(getErrorMessage(err, t, 'removeMember.error', 'Failed to remove member. Please try again.'));
        },
      },
    );
  };

  return (
    <Dialog open onClose={handleCancel} maxWidth="sm" fullWidth>
      <DialogTitle>{t('removeMember.title', 'Remove member')}</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{mb: 2}}>
          {t('removeMember.message', 'Are you sure you want to remove {{name}} from this group?', {
            name: member.display ?? member.id,
          })}
        </DialogContentText>
        <Alert severity="warning">
          {t(
            'removeMember.disclaimer',
            'The member will lose the roles this group grants, and tokens already issued with them stop working.',
          )}
        </Alert>
        {error && (
          <Alert severity="error" sx={{mt: 2}}>
            {error}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={handleCancel} disabled={removeGroupMember.isPending}>
          {t('common:actions.cancel', 'Cancel')}
        </Button>
        <Button onClick={handleConfirm} color="error" variant="contained" disabled={removeGroupMember.isPending}>
          {removeGroupMember.isPending
            ? t('common:status.removing', 'Removing...')
            : t('common:actions.remove', 'Remove')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
