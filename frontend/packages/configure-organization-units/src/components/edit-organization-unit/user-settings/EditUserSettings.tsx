// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {SettingsCard} from '@thunderid/components';
import {useCapabilitiesContext} from '@thunderid/contexts';
import {Stack} from '@wso2/oxygen-ui';
import type {JSX, ReactNode} from 'react';
import {useTranslation} from 'react-i18next';
import ManageUsersSection from './ManageUsersSection';

/**
 * Props for the {@link EditUserSettings} component.
 */
interface EditUserSettingsProps {
  /**
   * The ID of the organization unit
   */
  organizationUnitId: string;
  /**
   * Renders the invitations into the organization unit, below its users.
   */
  renderInvitations?: (organizationUnitId: string) => ReactNode;
}

/**
 * Users tab content for the Organization Unit edit page.
 *
 * Displays sections for:
 * - Managing users belonging to the organization unit (DataGrid)
 * - The invitations into the organization unit, when the app supplies them and the user may view users
 *
 * @param props - Component props
 * @returns Users tab content
 */
export default function EditUserSettings({
  organizationUnitId,
  renderInvitations = undefined,
}: EditUserSettingsProps): JSX.Element {
  const {t} = useTranslation();
  const {can} = useCapabilitiesContext();

  return (
    <Stack spacing={3}>
      <ManageUsersSection organizationUnitId={organizationUnitId} />
      {renderInvitations && can('user', 'view') && (
        <SettingsCard
          title={t('organizationUnits:edit.users.sections.invitations.title', 'Invitations')}
          description={t(
            'organizationUnits:edit.users.sections.invitations.description',
            'Invitations sent into this organization unit',
          )}
        >
          {renderInvitations(organizationUnitId)}
        </SettingsCard>
      )}
    </Stack>
  );
}
