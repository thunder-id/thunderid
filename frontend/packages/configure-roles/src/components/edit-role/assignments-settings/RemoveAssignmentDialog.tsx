// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {getErrorMessage} from '@thunderid/utils';
import {Dialog, DialogTitle, DialogContent, DialogContentText, DialogActions, Button, Alert} from '@wso2/oxygen-ui';
import type {JSX} from 'react';
import {useTranslation} from 'react-i18next';
import useRemoveRoleAssignment from '../../../api/useRemoveRoleAssignment';
import type {RoleAssignment} from '../../../models/role';

interface RemoveAssignmentDialogProps {
  roleId: string;
  assignment: RoleAssignment;
  onClose: () => void;
}

/**
 * Dialog for confirming the removal of an assignment from a role.
 */
export default function RemoveAssignmentDialog({
  roleId,
  assignment,
  onClose,
}: RemoveAssignmentDialogProps): JSX.Element {
  const {t} = useTranslation('roles');
  const removeRoleAssignment = useRemoveRoleAssignment();

  const handleCancel = (): void => {
    if (removeRoleAssignment.isPending) return;
    onClose();
  };

  const handleConfirm = (): void => {
    removeRoleAssignment.mutate({roleId, assignment: {id: assignment.id, type: assignment.type}}, {onSuccess: onClose});
  };

  return (
    <Dialog open onClose={handleCancel} maxWidth="sm" fullWidth>
      <DialogTitle>{t('assignments.remove.title', 'Remove assignment')}</DialogTitle>
      <DialogContent>
        <DialogContentText sx={{mb: 2}}>
          {t('assignments.remove.message', 'Are you sure you want to remove {{name}} from this role?', {
            name: assignment.display ?? assignment.id,
          })}
        </DialogContentText>
        <Alert severity="warning">
          {t(
            'assignments.remove.disclaimer',
            'The assignee will lose the permissions this role grants, and tokens already issued with them stop working.',
          )}
        </Alert>
        {removeRoleAssignment.isError && (
          <Alert severity="error" sx={{mt: 2}}>
            {getErrorMessage(
              removeRoleAssignment.error,
              t,
              'assignments.remove.error',
              'Failed to remove assignment. Please try again.',
            )}
          </Alert>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={handleCancel} disabled={removeRoleAssignment.isPending}>
          {t('common:actions.cancel', 'Cancel')}
        </Button>
        <Button onClick={handleConfirm} color="error" variant="contained" disabled={removeRoleAssignment.isPending}>
          {removeRoleAssignment.isPending
            ? t('common:status.removing', 'Removing...')
            : t('common:actions.remove', 'Remove')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
