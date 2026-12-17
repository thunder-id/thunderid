// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {renderWithProviders} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, afterEach, vi} from 'vitest';
import type {Group} from '../../models/group';
import EditMembersSettings from '../edit-group/members-settings/EditMembersSettings';

vi.mock('../edit-group/members-settings/ManageMembersSection', () => ({
  default: ({
    headerAction,
    onRemoveMember,
  }: {
    groupId: string;
    onRemoveMember: (member: {id: string; type: string}) => void;
    headerAction?: React.ReactNode;
  }) => (
    <div data-testid="manage-members-section">
      {headerAction && <div data-testid="header-action">{headerAction}</div>}
      <button type="button" data-testid="remove-member-btn" onClick={() => onRemoveMember({id: 'u1', type: 'user'})}>
        Remove
      </button>
    </div>
  ),
}));

vi.mock('../edit-group/members-settings/AddMemberDialog', () => ({
  default: ({
    open,
    ouId = undefined,
    onClose,
    onAdd,
    error,
  }: {
    open: boolean;
    ouId?: string;
    onClose: () => void;
    onAdd: (members: {id: string; type: string}[]) => void;
    error?: string | null;
    isSubmitting?: boolean;
  }) =>
    open ? (
      <div data-testid="add-member-dialog">
        <span data-testid="dialog-ou-id">{ouId}</span>
        {error && <div role="alert">{error}</div>}
        <button type="button" onClick={onClose}>
          Close
        </button>
        <button type="button" onClick={() => onAdd([{id: 'u1', type: 'user'}])}>
          Add
        </button>
      </div>
    ) : null,
}));

const mockAddMutate = vi.fn();
vi.mock('../../api/useAddGroupMembers', () => ({
  default: () => ({mutate: mockAddMutate}),
}));

const mockRemoveMutate = vi.fn();
vi.mock('../../api/useRemoveGroupMember', () => ({
  default: () => ({mutate: mockRemoveMutate}),
}));

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('EditMembersSettings', () => {
  const mockGroup: Group = {
    id: 'g1',
    name: 'Test Group',
    ouId: 'ou1',
  };

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('should render ManageMembersSection', () => {
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    expect(screen.getByTestId('manage-members-section')).toBeInTheDocument();
  });

  it('should render Add Member button in header action', () => {
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    expect(screen.getByText('Add member')).toBeInTheDocument();
  });

  it('should hide the Add Member button when the admin may not update groups', () => {
    renderWithProviders(
      <CapabilitiesProvider capabilities={viewOnly}>
        <EditMembersSettings group={mockGroup} />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByText('Add member')).not.toBeInTheDocument();
  });

  it('should open add member dialog when button clicked', async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));

    await waitFor(() => {
      expect(screen.getByTestId('add-member-dialog')).toBeInTheDocument();
    });
  });

  it("should pass the group's organization unit to the dialog", async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));

    expect(screen.getByTestId('dialog-ou-id')).toHaveTextContent('ou1');
  });

  it('should call addGroupMembers when members are added', async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));

    await waitFor(() => {
      expect(screen.getByTestId('add-member-dialog')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Add'));

    expect(mockAddMutate).toHaveBeenCalledWith(
      {groupId: 'g1', members: [{id: 'u1', type: 'user'}]},
      expect.objectContaining({onSuccess: expect.any(Function) as unknown, onError: expect.any(Function) as unknown}),
    );
  });

  it('should close dialog when close is clicked', async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));
    await waitFor(() => {
      expect(screen.getByTestId('add-member-dialog')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Close'));

    await waitFor(() => {
      expect(screen.queryByTestId('add-member-dialog')).not.toBeInTheDocument();
    });
  });

  it('should close dialog on successful add', async () => {
    mockAddMutate.mockImplementation((_data: unknown, opts: {onSuccess: () => void}) => {
      opts.onSuccess();
    });

    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));
    await waitFor(() => {
      expect(screen.getByTestId('add-member-dialog')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Add'));

    await waitFor(() => {
      expect(screen.queryByTestId('add-member-dialog')).not.toBeInTheDocument();
    });
  });

  it('should show error when add fails', async () => {
    mockAddMutate.mockImplementation((_data: unknown, opts: {onError: (err: Error) => void}) => {
      opts.onError(new Error('Add failed'));
    });

    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));
    await waitFor(() => {
      expect(screen.getByTestId('add-member-dialog')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Add'));

    await waitFor(() => {
      expect(screen.getByText('Failed to add member. Please try again.')).toBeInTheDocument();
    });
  });

  it('should show mapped error message when a selected member no longer exists', async () => {
    mockAddMutate.mockImplementation((_data: unknown, opts: {onError: (err: Error) => void}) => {
      const error = new Error('Request failed') as Error & {response?: {data?: {code: string}}};
      error.response = {data: {code: 'GRP-1007'}};
      opts.onError(error);
    });

    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByText('Add member'));
    await waitFor(() => {
      expect(screen.getByTestId('add-member-dialog')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Add'));

    await waitFor(() => {
      expect(
        screen.getByText('One or more selected members no longer exist. Refresh and try again.'),
      ).toBeInTheDocument();
    });
  });

  it('should ask for confirmation before removing a member', async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByTestId('remove-member-btn'));

    expect(screen.getByRole('dialog')).toHaveTextContent('Are you sure you want to remove u1 from this group?');
    expect(mockRemoveMutate).not.toHaveBeenCalled();
  });

  it('should remove the member and close the confirmation when it is confirmed', async () => {
    mockRemoveMutate.mockImplementation((_data: unknown, opts: {onSuccess: () => void}) => {
      opts.onSuccess();
    });

    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByTestId('remove-member-btn'));
    await user.click(within(screen.getByRole('dialog')).getByRole('button', {name: 'Remove'}));

    expect(mockRemoveMutate).toHaveBeenCalledWith(
      {groupId: 'g1', member: {id: 'u1', type: 'user'}},
      expect.objectContaining({onSuccess: expect.any(Function) as unknown, onError: expect.any(Function) as unknown}),
    );
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
  });

  it('should keep the member when the confirmation is cancelled', async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={mockGroup} />);

    await user.click(screen.getByTestId('remove-member-btn'));
    await user.click(screen.getByRole('button', {name: 'Cancel'}));

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });
    expect(mockRemoveMutate).not.toHaveBeenCalled();
  });

  it('should not open the confirmation when the group is read-only', async () => {
    const user = userEvent.setup();
    renderWithProviders(<EditMembersSettings group={{...mockGroup, isReadOnly: true}} />);

    await user.click(screen.getByTestId('remove-member-btn'));

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
});
