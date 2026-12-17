// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {render, screen} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach, afterEach} from 'vitest';
import * as useRemoveRoleAssignmentModule from '../../../../api/useRemoveRoleAssignment';
import type {RoleAssignment} from '../../../../models/role';
import RemoveAssignmentDialog from '../RemoveAssignmentDialog';

vi.mock('../../../../api/useRemoveRoleAssignment');

interface MutateOptions {
  onSuccess?: () => void;
}

describe('RemoveAssignmentDialog', () => {
  const mockMutate = vi.fn();
  const mockOnClose = vi.fn();
  const assignment: RoleAssignment = {id: 'user-1', type: 'user', display: 'Alice'};

  const mockRemoveHook = ({
    isPending = false,
    error = null,
  }: {isPending?: boolean; error?: Error | null} = {}): void => {
    vi.mocked(useRemoveRoleAssignmentModule.default).mockReturnValue({
      mutate: mockMutate,
      isPending,
      isError: error !== null,
      error,
      reset: vi.fn(),
    } as unknown as ReturnType<typeof useRemoveRoleAssignmentModule.default>);
  };

  const renderDialog = (target: RoleAssignment = assignment) =>
    render(<RemoveAssignmentDialog roleId="role-1" assignment={target} onClose={mockOnClose} />);

  beforeEach(() => {
    mockRemoveHook();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('should name the assignee and warn about the lost permissions', () => {
    renderDialog();

    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByText('Remove assignment')).toBeInTheDocument();
    expect(screen.getByText('Are you sure you want to remove Alice from this role?')).toBeInTheDocument();
    expect(
      screen.getByText(
        'The assignee will lose the permissions this role grants, and tokens already issued with them stop working.',
      ),
    ).toBeInTheDocument();
  });

  it('should name the assignee by ID when it has no display name', () => {
    renderDialog({id: 'group-1', type: 'group'});

    expect(screen.getByText('Are you sure you want to remove group-1 from this role?')).toBeInTheDocument();
  });

  it('should remove the assignment and close when Remove is clicked', async () => {
    const user = userEvent.setup();
    mockMutate.mockImplementation((_variables: unknown, options: MutateOptions) => options.onSuccess?.());
    renderDialog();

    await user.click(screen.getByRole('button', {name: 'Remove'}));

    expect(mockMutate).toHaveBeenCalledWith(
      {roleId: 'role-1', assignment: {id: 'user-1', type: 'user'}},
      expect.any(Object),
    );
    expect(mockOnClose).toHaveBeenCalledTimes(1);
  });

  it('should close without removing when Cancel is clicked', async () => {
    const user = userEvent.setup();
    renderDialog();

    await user.click(screen.getByRole('button', {name: 'Cancel'}));

    expect(mockMutate).not.toHaveBeenCalled();
    expect(mockOnClose).toHaveBeenCalledTimes(1);
  });

  it('should stay open and show the error when the removal fails', () => {
    const error = new Error('Request failed') as Error & {response?: {data?: {code: string}}};
    error.response = {data: {code: 'ROL-1003'}};
    mockRemoveHook({error});
    renderDialog();

    expect(screen.getByText('This role no longer exists. It may have already been deleted.')).toBeInTheDocument();
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(mockOnClose).not.toHaveBeenCalled();
  });

  it('should disable both actions while the removal is in flight', async () => {
    const user = userEvent.setup();
    mockRemoveHook({isPending: true});
    renderDialog();

    expect(screen.getByRole('button', {name: 'Removing...'})).toBeDisabled();
    expect(screen.getByRole('button', {name: 'Cancel'})).toBeDisabled();

    await user.keyboard('{Escape}');

    expect(mockOnClose).not.toHaveBeenCalled();
  });
});
