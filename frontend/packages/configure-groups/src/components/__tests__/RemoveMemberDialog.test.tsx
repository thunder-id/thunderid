// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {renderWithProviders} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach, afterEach} from 'vitest';
import * as useRemoveGroupMemberModule from '../../api/useRemoveGroupMember';
import type {Member} from '../../models/group';
import RemoveMemberDialog from '../edit-group/members-settings/RemoveMemberDialog';

vi.mock('../../api/useRemoveGroupMember');

interface MutateOptions {
  onSuccess?: () => void;
  onError?: (error: Error) => void;
}

describe('RemoveMemberDialog', () => {
  const mockMutate = vi.fn();
  const mockOnClose = vi.fn();
  const member: Member = {id: 'user-1', type: 'user', display: 'Alice'};

  const mockRemoveHook = (isPending = false): void => {
    vi.mocked(useRemoveGroupMemberModule.default).mockReturnValue({
      mutate: mockMutate,
      isPending,
    } as unknown as ReturnType<typeof useRemoveGroupMemberModule.default>);
  };

  const renderDialog = (target: Member = member) =>
    renderWithProviders(<RemoveMemberDialog groupId="g1" member={target} onClose={mockOnClose} />);

  beforeEach(() => {
    mockRemoveHook();
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it('should name the member and warn about the lost roles', () => {
    renderDialog();

    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(screen.getByText('Remove member')).toBeInTheDocument();
    expect(screen.getByText('Are you sure you want to remove Alice from this group?')).toBeInTheDocument();
    expect(
      screen.getByText(
        'The member will lose the roles this group grants, and tokens already issued with them stop working.',
      ),
    ).toBeInTheDocument();
  });

  it('should name the member by ID when it has no display name', () => {
    renderDialog({id: 'group-2', type: 'group'});

    expect(screen.getByText('Are you sure you want to remove group-2 from this group?')).toBeInTheDocument();
  });

  it('should remove the member and close when Remove is clicked', async () => {
    const user = userEvent.setup();
    mockMutate.mockImplementation((_variables: unknown, options: MutateOptions) => options.onSuccess?.());
    renderDialog();

    await user.click(screen.getByRole('button', {name: 'Remove'}));

    expect(mockMutate).toHaveBeenCalledWith({groupId: 'g1', member: {id: 'user-1', type: 'user'}}, expect.any(Object));
    expect(mockOnClose).toHaveBeenCalledTimes(1);
  });

  it('should close without removing when Cancel is clicked', async () => {
    const user = userEvent.setup();
    renderDialog();

    await user.click(screen.getByRole('button', {name: 'Cancel'}));

    expect(mockMutate).not.toHaveBeenCalled();
    expect(mockOnClose).toHaveBeenCalledTimes(1);
  });

  it('should stay open and show the error when the removal fails', async () => {
    const user = userEvent.setup();
    mockMutate.mockImplementation((_variables: unknown, options: MutateOptions) => {
      const error = new Error('Request failed') as Error & {response?: {data?: {code: string}}};
      error.response = {data: {code: 'GRP-1003'}};
      options.onError?.(error);
    });
    renderDialog();

    await user.click(screen.getByRole('button', {name: 'Remove'}));

    await waitFor(() => {
      expect(screen.getByText('This group no longer exists. It may have already been deleted.')).toBeInTheDocument();
    });
    expect(screen.getByRole('dialog')).toBeInTheDocument();
    expect(mockOnClose).not.toHaveBeenCalled();
  });

  it('should disable both actions while the removal is in flight', async () => {
    const user = userEvent.setup();
    mockRemoveHook(true);
    renderDialog();

    expect(screen.getByRole('button', {name: 'Removing...'})).toBeDisabled();
    expect(screen.getByRole('button', {name: 'Cancel'})).toBeDisabled();

    await user.keyboard('{Escape}');

    expect(mockOnClose).not.toHaveBeenCalled();
  });
});
