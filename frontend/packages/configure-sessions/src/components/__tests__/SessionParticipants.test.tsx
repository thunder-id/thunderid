// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen, waitFor} from '@thunderid/test-utils';
import {describe, expect, it, vi} from 'vitest';
import type {SessionParticipant} from '../../models/session';
import SessionParticipants from '../SessionParticipants';

const apps = (...names: string[]): SessionParticipant[] =>
  names.map((appName) => ({appId: `app-${appName}`, appName, firstJoinedAt: '', lastActiveAt: ''}));

const many = apps('A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J');

describe('SessionParticipants', () => {
  it('shows every application as an icon named for assistive technology', () => {
    render(<SessionParticipants participants={apps('Console', 'Store')} size={24} />);

    expect(screen.getByRole('img', {name: 'Console'})).toBeInTheDocument();
    expect(screen.getByRole('img', {name: 'Store'})).toBeInTheDocument();
  });

  it('names an application by its id when its name is unknown', () => {
    render(<SessionParticipants participants={[{appId: 'app-9', firstJoinedAt: '', lastActiveAt: ''}]} size={24} />);

    expect(screen.getByRole('img', {name: 'app-9'})).toBeInTheDocument();
  });

  it('shows an application once for each organization unit it signed in under', () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    render(
      <SessionParticipants
        participants={[
          {appId: 'app-1', ouId: 'ou-a', appName: 'Portal', firstJoinedAt: '', lastActiveAt: ''},
          {appId: 'app-1', ouId: 'ou-b', appName: 'Portal', firstJoinedAt: '', lastActiveAt: ''},
        ]}
        size={24}
      />,
    );

    expect(screen.getAllByRole('img', {name: 'Portal'})).toHaveLength(2);
    expect(consoleError).not.toHaveBeenCalled();
    consoleError.mockRestore();
  });

  it('shows an agent with no logo by the agent icon', () => {
    render(
      <SessionParticipants
        participants={[
          {appId: 'app-1', type: 'app', appName: 'Portal', firstJoinedAt: '', lastActiveAt: ''},
          {appId: 'agent-1', type: 'agent', appName: 'Trip Planner', firstJoinedAt: '', lastActiveAt: ''},
        ]}
        size={24}
      />,
    );

    const agent = screen.getByRole('img', {name: 'Trip Planner (agent)'});
    expect(agent.querySelector('svg.lucide-bot')).toBeInTheDocument();
    expect(agent.querySelector('svg.lucide-app-window')).not.toBeInTheDocument();
    expect(
      screen.getByRole('img', {name: 'Portal (application)'}).querySelector('svg.lucide-app-window'),
    ).toBeInTheDocument();
  });

  it('names an agent with a logo as an agent, in its tooltip too', async () => {
    render(
      <SessionParticipants
        participants={[
          {
            appId: 'agent-2',
            type: 'agent',
            appName: 'Mail Assistant',
            appLogoUrl: 'emoji:📬',
            firstJoinedAt: '',
            lastActiveAt: '',
          },
        ]}
        size={24}
      />,
    );

    const agent = screen.getByRole('img', {name: 'Mail Assistant (agent)'});
    expect(agent).toHaveTextContent('📬');
    expect(agent.querySelector('svg.lucide-bot')).not.toBeInTheDocument();

    fireEvent.mouseOver(agent);

    expect(await screen.findByRole('tooltip')).toHaveTextContent('Mail Assistant (agent)');
  });

  it('shows the name in a tooltip on hover', async () => {
    render(<SessionParticipants participants={apps('Console')} size={24} />);

    fireEvent.mouseOver(screen.getByRole('img', {name: 'Console'}));

    expect(await screen.findByRole('tooltip')).toHaveTextContent('Console');
  });

  it('offers no scroll arrows when every icon fits', () => {
    render(<SessionParticipants participants={apps('A', 'B')} size={24} />);

    expect(screen.getByRole('region', {name: 'Participants'})).not.toHaveAttribute('tabindex');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('offers an arrow on each side that has more to scroll to', async () => {
    render(
      <div style={{width: 100}}>
        <SessionParticipants participants={many} size={28} />
      </div>,
    );
    const strip = screen.getByRole('region', {name: 'Participants'});

    expect(screen.getAllByRole('img')).toHaveLength(10);
    expect(strip).toHaveAttribute('tabindex', '0');
    expect(await screen.findByRole('button', {name: 'Scroll participants right'})).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Scroll participants left'})).not.toBeInTheDocument();

    strip.scrollLeft = strip.scrollWidth;
    fireEvent.scroll(strip);

    expect(await screen.findByRole('button', {name: 'Scroll participants left'})).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByRole('button', {name: 'Scroll participants right'})).not.toBeInTheDocument(),
    );
  });

  it('scrolls the strip when an arrow is pressed', async () => {
    render(
      <div style={{width: 100}}>
        <SessionParticipants participants={many} size={28} />
      </div>,
    );
    const strip = screen.getByRole('region', {name: 'Participants'});

    fireEvent.click(await screen.findByRole('button', {name: 'Scroll participants right'}));

    await waitFor(() => expect(strip.scrollLeft).toBeGreaterThan(0));
  });

  it('renders nothing for a session with no applications', () => {
    const {container} = render(<SessionParticipants participants={[]} size={24} />);

    expect(container).toBeEmptyDOMElement();
  });
});
