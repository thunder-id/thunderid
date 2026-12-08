// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent, within} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import type {Session, SessionParticipant, SessionRevocationResponse} from '../../models/session';
import RevokeSessionsDialog from '../RevokeSessionsDialog';

const {revokeMock} = vi.hoisted(() => ({
  revokeMock: {
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    /** What the next revocation settles with. */
    outcome: undefined as undefined | {data?: SessionRevocationResponse; error?: Error},
  },
}));
// Stands in for the mutation, keeping its data and error as the real one does, so the dialog reads them from it.
vi.mock('../../api/useRevokeSessions', async () => {
  const {useState} = await import('react');
  function useRevokeSessionsMock() {
    const [state, setState] = useState<{data?: SessionRevocationResponse; error: Error | null}>({error: null});
    return {
      ...state,
      isPending: revokeMock.isPending,
      mutate: (target: unknown): void => {
        revokeMock.mutate(target);
        if (revokeMock.outcome) {
          setState({data: revokeMock.outcome.data, error: revokeMock.outcome.error ?? null});
        }
      },
      reset: (): void => {
        revokeMock.reset();
        setState({error: null});
      },
    };
  }
  return {default: useRevokeSessionsMock};
});

const participant = (
  appId: string,
  notification: SessionParticipant['notification'],
  credentials: SessionParticipant['credentials'] = 'revoked',
): SessionParticipant => ({
  appId,
  appName: `App ${appId}`,
  firstJoinedAt: '',
  lastActiveAt: '',
  credentials,
  notification,
  ...(notification === 'not_supported' ? {} : {channel: 'backchannel_logout' as const}),
});

const session = (id: string, participants: SessionParticipant[]): Session => ({
  id,
  subjectId: 'user-1',
  userAgent:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36',
  authenticatedAt: '2026-09-30T08:00:00Z',
  createdAt: '2026-09-30T08:00:00Z',
  lastActiveAt: '2026-09-30T08:20:00Z',
  participants,
});

const listed = session('sess-1', [{appId: 'a', appName: 'App a', firstJoinedAt: '', lastActiveAt: ''}]);

/** Presses Tab until the target has focus, at most a few times. */
async function tabTo(user: ReturnType<typeof userEvent.setup>, target: HTMLElement, tries = 5): Promise<void> {
  if (tries === 0 || document.activeElement === target) {
    return;
  }
  await user.tab();
  await tabTo(user, target, tries - 1);
}

/** Makes the revocation succeed with the response. */
function revokesWith(response: SessionRevocationResponse): void {
  revokeMock.outcome = {data: response};
}

/** Makes the revocation fail with the error. */
function failsWith(error: Error): void {
  revokeMock.outcome = {error};
}

describe('RevokeSessionsDialog', () => {
  beforeEach(() => {
    revokeMock.mutate.mockReset();
    revokeMock.reset.mockReset();
    revokeMock.isPending = false;
    revokeMock.outcome = undefined;
  });

  it('confirms revoking one session, naming its device', () => {
    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);

    expect(screen.getByRole('heading', {name: 'Revoke session'})).toBeInTheDocument();
    expect(
      screen.getByText('The session on Chrome on macOS ends, and its participants lose their access.'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/signed out/i)).not.toBeInTheDocument();
    expect(screen.getByText("This can't be undone, though the user can sign in again.")).toBeInTheDocument();
  });

  it('reports what revoking did for each participant of the session', async () => {
    const user = userEvent.setup();
    revokesWith({
      sessions: [
        session('sess-1', [
          participant('a', 'requested'),
          participant('b', 'not_supported'),
          participant('c', 'failed'),
        ]),
      ],
    });

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(revokeMock.mutate).toHaveBeenCalledWith({sessionId: 'sess-1'});
    expect(screen.getByRole('heading', {name: 'Session revoked'})).toBeInTheDocument();
    expect(screen.getByText('Access revoked for all 3 participants')).toBeInTheDocument();
    const rows = within(screen.getByRole('list', {name: 'Participants'})).getAllByRole('listitem');
    expect(rows).toHaveLength(3);
    expect(within(rows[0]).getByText('App a')).toBeInTheDocument();
    expect(within(rows[0]).getByText('Sign-out request sent')).toBeInTheDocument();
    expect(within(rows[1]).getByText('Not supported')).toBeInTheDocument();
    expect(within(rows[2]).getByText('Sign-out request failed')).toBeInTheDocument();
    expect(screen.getByText('Each participant decides how to act on a sign-out request.')).toBeInTheDocument();
    expect(screen.queryByText(/signed out\b/i)).not.toBeInTheDocument();
  });

  it('shows the hint of a status that needs attention on hover and on focus', async () => {
    const user = userEvent.setup();
    revokesWith({sessions: [session('sess-1', [participant('b', 'not_supported'), participant('c', 'failed')])]});

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    await user.hover(screen.getByText('Not supported'));
    expect(
      await screen.findByText(
        "Doesn't accept sign-out requests. It may keep the user signed in until its own session ends.",
      ),
    ).toBeInTheDocument();
    await user.unhover(screen.getByText('Not supported'));

    const failedChip = screen.getByText('Sign-out request failed').closest<HTMLElement>('[tabindex="0"]')!;
    await tabTo(user, failedChip);
    expect(failedChip).toHaveFocus();
    expect(
      await screen.findByText(
        "The sign-out request couldn't be sent. It may keep the user signed in until its own session ends.",
      ),
    ).toBeInTheDocument();
  });

  it("groups a revocation of all of a user's sessions by participant", async () => {
    const user = userEvent.setup();
    revokesWith({
      sessions: [
        session('sess-1', [participant('a', 'requested'), participant('b', 'not_supported')]),
        session('sess-2', [participant('a', 'requested'), participant('c', 'requested')]),
        session('sess-3', [
          participant('a', 'requested'),
          participant('b', 'not_supported'),
          participant('c', 'failed'),
        ]),
      ],
    });

    render(<RevokeSessionsDialog request={{userId: 'user-1'}} onClose={vi.fn()} />);
    expect(screen.getByRole('heading', {name: 'Revoke all sessions'})).toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Revoke all'}));

    expect(revokeMock.mutate).toHaveBeenCalledWith({userId: 'user-1'});
    expect(screen.getByRole('heading', {name: '3 sessions revoked'})).toBeInTheDocument();
    expect(screen.getByText('Grouped by participant')).toBeInTheDocument();
    const rows = within(screen.getByRole('list', {name: 'Participants'})).getAllByRole('listitem');
    expect(rows).toHaveLength(3);
    expect(within(rows[0]).getByText('In 3 sessions')).toBeInTheDocument();
    expect(within(rows[0]).getByText('Sign-out request sent')).toBeInTheDocument();
    expect(within(rows[1]).getByText('In 2 sessions')).toBeInTheDocument();
    expect(within(rows[2]).getByText('Sign-out request sent (1)')).toBeInTheDocument();
    expect(within(rows[2]).getByText('Sign-out request failed (1)')).toBeInTheDocument();
  });

  it('counts an application signed in under two organization units once', async () => {
    const user = userEvent.setup();
    revokesWith({
      sessions: [session('sess-1', [participant('a', 'requested'), {...participant('a', 'requested'), ouId: 'ou-2'}])],
    });

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(screen.getByText('Access revoked for the participant')).toBeInTheDocument();
    expect(within(screen.getByRole('list', {name: 'Participants'})).getAllByRole('listitem')).toHaveLength(1);
  });

  it('shows an agent by the agent icon and names it as an agent', async () => {
    const user = userEvent.setup();
    revokesWith({
      sessions: [
        session('sess-1', [
          {...participant('a', 'requested'), type: 'app'},
          {...participant('t', 'not_supported'), type: 'agent', appName: 'Trip Planner'},
        ]),
      ],
    });

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    const rows = within(screen.getByRole('list', {name: 'Participants'})).getAllByRole('listitem');
    expect(within(rows[0]).getByText('App a')).toBeInTheDocument();
    expect(rows[0].querySelector('svg.lucide-app-window')).toBeInTheDocument();
    expect(within(rows[1]).getByText('Trip Planner (agent)')).toBeInTheDocument();
    expect(rows[1].querySelector('svg.lucide-bot')).toBeInTheDocument();
    expect(rows[1].querySelector('svg.lucide-app-window')).not.toBeInTheDocument();
  });

  it('says which participants had no access revoked', async () => {
    const user = userEvent.setup();
    revokesWith({
      sessions: [session('sess-1', [participant('a', 'requested'), participant('b', 'not_supported', 'none_held')])],
    });

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(screen.getByText('Access revoked for 1 of 2 participants')).toBeInTheDocument();
    expect(screen.getByText('Access not revoked')).toBeInTheDocument();
  });

  it('says no access was revoked when no participant had any revoked', async () => {
    const user = userEvent.setup();
    revokesWith({sessions: [session('sess-1', [participant('a', 'not_supported', 'none_held')])]});

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(screen.getByText("No participant's access was revoked")).toBeInTheDocument();
    expect(screen.queryByText(/Access revoked for/)).not.toBeInTheDocument();
  });

  it('says a session that had already ended had nothing to revoke', async () => {
    const user = userEvent.setup();
    revokesWith({sessions: []});

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(screen.getByRole('heading', {name: 'Nothing to revoke'})).toBeInTheDocument();
    expect(screen.getByText('This session had already ended.')).toBeInTheDocument();
  });

  it('shows a failure in the dialog and keeps it open', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    failsWith(new Error('boom'));

    render(<RevokeSessionsDialog request={{session: listed}} onClose={onClose} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(screen.getByText('Failed to revoke the session.')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Revoke'})).toBeEnabled();
    expect(screen.queryByText('boom')).not.toBeInTheDocument();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('closes on Cancel without revoking, and closes on Done once revoked', async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();

    const {rerender} = render(<RevokeSessionsDialog request={{session: listed}} onClose={onClose} />);
    await user.click(screen.getByRole('button', {name: 'Cancel'}));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(revokeMock.mutate).not.toHaveBeenCalled();

    revokesWith({sessions: [session('sess-1', [participant('a', 'requested')])]});
    await user.click(screen.getByRole('button', {name: 'Revoke'}));
    await user.click(screen.getByRole('button', {name: 'Done'}));
    expect(onClose).toHaveBeenCalledTimes(2);

    // The parent clears the request; the result stays on screen while the dialog fades out, then resets.
    rerender(<RevokeSessionsDialog request={null} onClose={onClose} />);
    expect(screen.queryByText('Revoke session')).not.toBeInTheDocument();
    await vi.waitFor(() => expect(revokeMock.reset).toHaveBeenCalled());
  });

  it('shows the pending state while revoking', () => {
    revokeMock.isPending = true;

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);

    expect(screen.getByRole('button', {name: 'Revoking...'})).toBeDisabled();
    expect(screen.getByRole('button', {name: 'Cancel'})).toBeDisabled();
  });

  it('shows a failure of Revoke all in the dialog', async () => {
    const user = userEvent.setup();
    failsWith(new Error('boom'));

    render(<RevokeSessionsDialog request={{userId: 'user-1'}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke all'}));

    expect(screen.getByText('Failed to revoke the sessions.')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Revoke all'})).toBeEnabled();
  });

  it('says there were no sessions left when Revoke all found none', async () => {
    const user = userEvent.setup();
    revokesWith({sessions: []});

    render(<RevokeSessionsDialog request={{userId: 'user-1'}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke all'}));

    expect(screen.getByRole('heading', {name: 'Nothing to revoke'})).toBeInTheDocument();
    expect(screen.getByText('There were no sessions left to revoke.')).toBeInTheDocument();
  });

  it('says the admin may not revoke when the server refuses with 403', async () => {
    const user = userEvent.setup();
    failsWith(Object.assign(new Error('Forbidden'), {response: {status: 403}}));

    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke'}));

    expect(screen.getByText("You don't have permission to revoke these sessions.")).toBeInTheDocument();
    expect(screen.queryByText('Failed to revoke the session.')).not.toBeInTheDocument();
  });

  it("names the user of a session when it is known, as on an application's Sessions tab", () => {
    render(<RevokeSessionsDialog request={{session: {...listed, subjectDisplayName: 'Alice'}}} onClose={vi.fn()} />);

    expect(
      screen.getByText("Alice's session on Chrome on macOS ends, and its participants lose their access."),
    ).toBeInTheDocument();
  });

  it('warns an admin revoking their own sessions that the Console loses its access', () => {
    const {rerender} = render(<RevokeSessionsDialog request={{session: listed}} ownSessions onClose={vi.fn()} />);
    expect(screen.getByText(/If this is the session you're using the Console with/)).toBeInTheDocument();

    rerender(<RevokeSessionsDialog request={{userId: 'user-1'}} ownSessions onClose={vi.fn()} />);
    expect(screen.getByText(/These include the session you're using the Console with/)).toBeInTheDocument();
  });

  it('revokes every session of an agent, saying the agent can sign in again', async () => {
    const user = userEvent.setup();
    render(<RevokeSessionsDialog request={{agentId: 'agent-1'}} onClose={vi.fn()} />);

    expect(
      screen.getByText('Every session of the agent ends, and the participants in them lose their access.'),
    ).toBeInTheDocument();
    expect(screen.getByText("This can't be undone, though the agent can sign in again.")).toBeInTheDocument();
    await user.click(screen.getByRole('button', {name: 'Revoke all'}));

    expect(revokeMock.mutate).toHaveBeenCalledWith({agentId: 'agent-1'});
  });

  it("says an agent can sign in again when revoking one of the agent's sessions", () => {
    const agents = {...listed, subjectType: 'agent' as const, subjectDisplayName: 'Report Bot'};
    render(<RevokeSessionsDialog request={{session: agents}} onClose={vi.fn()} />);

    expect(
      screen.getByText("Report Bot's session on Chrome on macOS ends, and its participants lose their access."),
    ).toBeInTheDocument();
    expect(screen.getByText("This can't be undone, though the agent can sign in again.")).toBeInTheDocument();
  });

  it("says a participant may keep the agent signed in after revoking an agent's sessions", async () => {
    const user = userEvent.setup();
    revokesWith({sessions: [session('sess-1', [participant('b', 'not_supported'), participant('c', 'failed')])]});

    render(<RevokeSessionsDialog request={{agentId: 'agent-1'}} onClose={vi.fn()} />);
    await user.click(screen.getByRole('button', {name: 'Revoke all'}));

    await user.hover(screen.getByText('Not supported'));
    expect(
      await screen.findByText(
        "Doesn't accept sign-out requests. It may keep the agent signed in until its own session ends.",
      ),
    ).toBeInTheDocument();
    await user.unhover(screen.getByText('Not supported'));

    await user.hover(screen.getByText('Sign-out request failed'));
    expect(
      await screen.findByText(
        "The sign-out request couldn't be sent. It may keep the agent signed in until its own session ends.",
      ),
    ).toBeInTheDocument();
    expect(screen.queryByText(/keep the user signed in/)).not.toBeInTheDocument();
  });

  it("gives no such warning on another user's sessions", () => {
    render(<RevokeSessionsDialog request={{session: listed}} onClose={vi.fn()} />);

    expect(screen.queryByText(/using the Console with/)).not.toBeInTheDocument();
  });
});
