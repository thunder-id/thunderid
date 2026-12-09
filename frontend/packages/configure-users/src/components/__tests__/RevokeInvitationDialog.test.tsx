// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type {Invitation} from '../../models/invitations';
import RevokeInvitationDialog from '../RevokeInvitationDialog';

interface MockMutation {
  mutate: ReturnType<typeof vi.fn>;
  reset: ReturnType<typeof vi.fn>;
  isPending: boolean;
  error: Error | null;
  data: unknown;
}

const newMutation = (): MockMutation => ({
  mutate: vi.fn(),
  reset: vi.fn(),
  isPending: false,
  error: null,
  data: undefined,
});
let revoke: MockMutation = newMutation();

vi.mock('../../api/useRevokeInvitation', () => ({default: () => revoke}));
vi.mock('../../api/useGetOrganizationUnitHandle', () => ({
  default: (ouId?: string) => ({data: ouId === 'ou-1' ? 'customers' : undefined}),
}));
vi.mock('../../api/useGetUser', () => ({
  default: (userId?: string) => ({data: userId === 'admin-1' ? {id: 'admin-1', display: 'Priya Sen'} : undefined}),
}));

const invitation: Invitation = {
  id: 'inv-1',
  ouId: 'ou-1',
  contact: {attribute: 'email', value: 'alex@example.com', channel: 'EMAIL'},
  properties: {flowType: 'USER_ONBOARDING', invitedById: 'admin-1', invitedByType: 'user'},
  status: 'PENDING',
  sentAt: '2026-11-30T09:12:00Z',
  expiresAt: '2026-12-07T09:12:00Z',
  resendCount: 0,
};

describe('RevokeInvitationDialog', () => {
  beforeEach(() => {
    revoke = newMutation();
  });

  it('revokes and closes on success', async () => {
    const onClose = vi.fn();
    revoke.mutate.mockImplementation((_id: string, options: {onSuccess: () => void}) => options.onSuccess());
    const user = userEvent.setup();
    render(<RevokeInvitationDialog invitation={invitation} onClose={onClose} />);

    expect(screen.getByText('Revoke the invitation to alex@example.com?')).toBeInTheDocument();
    expect(screen.getByText(/alex@example.com can no longer use the invitation link/)).toBeInTheDocument();
    expect(screen.getByText(/You cannot undo this/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Revoke invitation'}));
    expect(revoke.mutate).toHaveBeenCalledWith('inv-1', expect.any(Object));
    expect(onClose).toHaveBeenCalled();
  });

  it('shows where the invitation is into, who sent it and when', () => {
    render(<RevokeInvitationDialog invitation={invitation} onClose={vi.fn()} />);

    expect(screen.getByText('Organization unit').nextSibling).toHaveTextContent('customers');
    expect(screen.getByText('Invited by').nextSibling).toHaveTextContent('Priya Sen');
    expect(screen.getByText('Expires').nextSibling).not.toHaveTextContent('-');
  });

  it('speaks of the link when the invitation has no contact', () => {
    render(
      <RevokeInvitationDialog
        invitation={{...invitation, contact: {attribute: '', value: '', channel: ''}}}
        onClose={vi.fn()}
      />,
    );

    expect(screen.getByText('Revoke this invitation?')).toBeInTheDocument();
    expect(screen.getByText(/The invitation link can no longer be used/)).toBeInTheDocument();
  });

  it('shows why a revoke was refused and stays open', () => {
    const onClose = vi.fn();
    revoke.error = new Error('boom');
    render(<RevokeInvitationDialog invitation={invitation} onClose={onClose} />);

    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('cancels without revoking', async () => {
    const onClose = vi.fn();
    const user = userEvent.setup();
    render(<RevokeInvitationDialog invitation={invitation} onClose={onClose} />);

    await user.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(revoke.mutate).not.toHaveBeenCalled();
    expect(onClose).toHaveBeenCalled();
  });
});
