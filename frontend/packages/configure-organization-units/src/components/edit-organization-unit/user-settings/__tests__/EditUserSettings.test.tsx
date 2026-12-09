// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {screen, renderWithProviders} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import EditUserSettings from '../EditUserSettings';

// Mock child component
vi.mock('@/components/edit-organization-unit/user-settings/ManageUsersSection', () => ({
  default: ({organizationUnitId}: {organizationUnitId: string}) => (
    <div data-testid="manage-users-section">ManageUsersSection - {organizationUnitId}</div>
  ),
}));

describe('EditUserSettings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('should render ManageUsersSection', () => {
    renderWithProviders(<EditUserSettings organizationUnitId="ou-123" />);

    expect(screen.getByTestId('manage-users-section')).toBeInTheDocument();
  });

  it('should pass organizationUnitId to ManageUsersSection', () => {
    renderWithProviders(<EditUserSettings organizationUnitId="ou-456" />);

    expect(screen.getByText('ManageUsersSection - ou-456')).toBeInTheDocument();
  });

  it('should handle different organization unit IDs', () => {
    const {rerender} = renderWithProviders(<EditUserSettings organizationUnitId="ou-123" />);

    expect(screen.getByText('ManageUsersSection - ou-123')).toBeInTheDocument();

    rerender(<EditUserSettings organizationUnitId="ou-789" />);

    expect(screen.getByText('ManageUsersSection - ou-789')).toBeInTheDocument();
  });

  it('shows the invitations into the unit when the app supplies them', () => {
    renderWithProviders(
      <EditUserSettings
        organizationUnitId="ou-123"
        renderInvitations={(ouId: string) => <div data-testid="invitations">Invitations - {ouId}</div>}
      />,
    );

    expect(screen.getByText('Invitations')).toBeInTheDocument();
    expect(screen.getByTestId('invitations')).toHaveTextContent('Invitations - ou-123');
  });

  it('shows no invitations section to a user who may not view users', () => {
    renderWithProviders(
      <CapabilitiesProvider capabilities={{can: () => false, isLoading: false}}>
        <EditUserSettings organizationUnitId="ou-123" renderInvitations={() => <div data-testid="invitations" />} />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByTestId('invitations')).not.toBeInTheDocument();
  });

  it('shows no invitations section without a renderer', () => {
    renderWithProviders(<EditUserSettings organizationUnitId="ou-123" />);

    expect(screen.queryByText('Invitations')).not.toBeInTheDocument();
  });
});
