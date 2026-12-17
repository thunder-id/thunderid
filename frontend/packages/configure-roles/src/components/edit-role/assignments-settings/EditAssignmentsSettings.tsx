// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {getErrorMessage} from '@thunderid/utils';
import {Stack, Button} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useState, useCallback, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import AddAssignmentDialog from './AddAssignmentDialog';
import ManageAssignmentsSection from './ManageAssignmentsSection';
import RemoveAssignmentDialog from './RemoveAssignmentDialog';
import useAddRoleAssignments from '../../../api/useAddRoleAssignments';
import type {RoleAssignment} from '../../../models/role';

interface EditAssignmentsSettingsProps {
  roleId: string;
  /** The role's organization unit, which bounds who can be assigned. */
  ouId?: string;
  isReadOnly?: boolean;
}

/**
 * Assignments tab content for the Role edit page.
 * Provides assignment listing, add, and remove functionality.
 */
export default function EditAssignmentsSettings({
  roleId,
  ouId = undefined,
  isReadOnly = false,
}: EditAssignmentsSettingsProps): JSX.Element {
  const {t} = useTranslation('roles');
  const addRoleAssignments = useAddRoleAssignments();
  const [addDialogOpen, setAddDialogOpen] = useState(false);
  const [addError, setAddError] = useState<string | null>(null);
  // The pending removal keeps the role it was opened on, so it never applies to another role.
  const [pendingRemoval, setPendingRemoval] = useState<{roleId: string; assignment: RoleAssignment} | null>(null);
  // Moving to another role drops the pending removal, so it never reopens on the way back.
  if (pendingRemoval && pendingRemoval.roleId !== roleId) {
    setPendingRemoval(null);
  }
  const [activeAssignmentTab, setActiveAssignmentTab] = useState(0);

  const handleAddAssignments = useCallback(
    (newAssignments: RoleAssignment[]) => {
      if (newAssignments.length === 0) return;
      addRoleAssignments.mutate(
        {roleId, assignments: newAssignments},
        {
          onSuccess: () => {
            setAddDialogOpen(false);
            setAddError(null);
          },
          onError: (err: Error) => {
            setAddError(
              getErrorMessage(err, t, 'assignments.add.error', 'Failed to add assignment. Please try again.'),
            );
          },
        },
      );
    },
    [roleId, addRoleAssignments, t],
  );

  return (
    <Stack spacing={3}>
      <ManageAssignmentsSection
        roleId={roleId}
        onRemoveAssignment={(assignment) => setPendingRemoval({roleId, assignment})}
        activeAssignmentTab={activeAssignmentTab}
        onAssignmentTabChange={setActiveAssignmentTab}
        isReadOnly={isReadOnly}
        headerAction={
          !isReadOnly ? (
            <Button
              variant="contained"
              size="small"
              startIcon={<Plus size={16} />}
              onClick={() => {
                setAddError(null);
                setAddDialogOpen(true);
              }}
            >
              {t('edit.assignments.sections.manage.addAssignment', 'Add')}
            </Button>
          ) : undefined
        }
      />

      {addDialogOpen && !isReadOnly && (
        <AddAssignmentDialog
          open={addDialogOpen}
          roleId={roleId}
          ouId={ouId}
          onClose={() => {
            setAddDialogOpen(false);
            setAddError(null);
          }}
          onAdd={handleAddAssignments}
          error={addError}
          onErrorDismiss={() => setAddError(null)}
          isSubmitting={addRoleAssignments.isPending}
          initialTab={activeAssignmentTab}
        />
      )}

      {pendingRemoval?.roleId === roleId && !isReadOnly && (
        <RemoveAssignmentDialog
          roleId={roleId}
          assignment={pendingRemoval.assignment}
          onClose={() => setPendingRemoval(null)}
        />
      )}
    </Stack>
  );
}
