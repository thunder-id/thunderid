// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, vi, beforeEach} from 'vitest';
import type {Invitation} from '../../models/invitations';
import ResendInvitationDialog from '../ResendInvitationDialog';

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
let resend: MockMutation = newMutation();

vi.mock('../../api/useResendInvitation', () => ({default: () => resend}));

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

describe('ResendInvitationDialog', () => {
  beforeEach(() => {
    resend = newMutation();
  });

  it('resends the invitation on confirm', async () => {
    const user = userEvent.setup();
    render(<ResendInvitationDialog invitation={invitation} onClose={vi.fn()} />);

    expect(screen.getByText(/The invitation for alex@example.com is sent again with a new link/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Resend'}));
    expect(resend.mutate).toHaveBeenCalledWith('inv-1');
  });

  it('confirms a sent link', () => {
    resend.data = {invitation};
    render(<ResendInvitationDialog invitation={invitation} onClose={vi.fn()} />);

    expect(screen.getByText('Invitation sent again')).toBeInTheDocument();
    expect(screen.getByText(/The invitation was sent to alex@example.com again/)).toBeInTheDocument();
    expect(screen.queryByLabelText('Invitation link')).not.toBeInTheDocument();
  });

  it('shows the link to share when it could not be sent', () => {
    resend.data = {invitation, inviteLink: 'https://localhost/gate/invite?invitationId=inv-1&inviteToken=t'};
    render(<ResendInvitationDialog invitation={invitation} onClose={vi.fn()} />);

    expect(screen.getByText(/The invitation may not have reached/)).toBeInTheDocument();
    expect(screen.getByLabelText('Invitation link')).toHaveValue(
      'https://localhost/gate/invite?invitationId=inv-1&inviteToken=t',
    );
  });

  it('keeps the dialog open with the reason when resend fails', () => {
    resend.error = Object.assign(new Error('x'), {response: {data: {code: 'INV-1003'}}});
    render(<ResendInvitationDialog invitation={invitation} onClose={vi.fn()} />);

    expect(screen.getByRole('alert')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Resend'})).toBeEnabled();
  });

  it('speaks of the link for an invitation with no contact', () => {
    const shared = {...invitation, contact: {attribute: '', value: '', channel: ''}};
    const {rerender} = render(<ResendInvitationDialog invitation={shared} onClose={vi.fn()} />);
    expect(screen.getByText(/This invitation gets a new link, and its validity starts over/)).toBeInTheDocument();

    resend.data = {invitation: shared, inviteLink: 'https://localhost/gate/invite?invitationId=inv-1&inviteToken=t'};
    rerender(<ResendInvitationDialog invitation={shared} onClose={vi.fn()} />);
    expect(screen.getByText('Share this link with the person you are inviting.')).toBeInTheDocument();
    expect(screen.queryByText(/Shared link/)).not.toBeInTheDocument();
  });
});
