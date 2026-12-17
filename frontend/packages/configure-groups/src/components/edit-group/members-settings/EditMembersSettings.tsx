// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useCapabilitiesContext} from '@thunderid/contexts';
import {getErrorMessage} from '@thunderid/utils';
import {Stack, Button} from '@wso2/oxygen-ui';
import {Plus} from '@wso2/oxygen-ui-icons-react';
import {useState, useCallback, type JSX} from 'react';
import {useTranslation} from 'react-i18next';
import AddMemberDialog from './AddMemberDialog';
import ManageMembersSection from './ManageMembersSection';
import RemoveMemberDialog from './RemoveMemberDialog';
import useAddGroupMembers from '../../../api/useAddGroupMembers';
import type {Group, Member} from '../../../models/group';

interface EditMembersSettingsProps {
  group: Group;
}

/**
 * Members tab content for the Group edit page.
 * Provides member listing, add, and remove functionality.
 */
export default function EditMembersSettings({group}: EditMembersSettingsProps): JSX.Element {
  const {t} = useTranslation('groups');
  const addGroupMembers = useAddGroupMembers();
  const {can} = useCapabilitiesContext();
  const isReadOnly = group.isReadOnly === true || !can('group', 'update');
  const [addDialogOpen, setAddDialogOpen] = useState(false);
  const [addError, setAddError] = useState<string | null>(null);
  const [memberToRemove, setMemberToRemove] = useState<Member | null>(null);

  const handleAddMembers = useCallback(
    (newMembers: Member[]) => {
      addGroupMembers.mutate(
        {
          groupId: group.id,
          members: newMembers,
        },
        {
          onSuccess: () => {
            setAddDialogOpen(false);
            setAddError(null);
          },
          onError: (err: Error) => {
            setAddError(getErrorMessage(err, t, 'addMember.error', 'Failed to add member. Please try again.'));
          },
        },
      );
    },
    [group.id, addGroupMembers, t],
  );

  return (
    <Stack spacing={3}>
      <ManageMembersSection
        groupId={group.id}
        onRemoveMember={setMemberToRemove}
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
              {t('edit.members.sections.manage.addMember', 'Add member')}
            </Button>
          ) : undefined
        }
      />

      {addDialogOpen && !isReadOnly && (
        <AddMemberDialog
          open={addDialogOpen}
          onClose={() => {
            setAddDialogOpen(false);
            setAddError(null);
          }}
          onAdd={handleAddMembers}
          groupId={group.id}
          ouId={group.ouId}
          excludeGroupId={group.id}
          error={addError}
          onErrorDismiss={() => setAddError(null)}
          isSubmitting={addGroupMembers.isPending}
        />
      )}

      {memberToRemove && !isReadOnly && (
        <RemoveMemberDialog groupId={group.id} member={memberToRemove} onClose={() => setMemberToRemove(null)} />
      )}
    </Stack>
  );
}
