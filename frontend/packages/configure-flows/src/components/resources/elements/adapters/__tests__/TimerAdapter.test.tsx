// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {describe, it, expect, vi} from 'vitest';
import type {Resource} from '../../../../../models/resources';
import TimerAdapter from '../TimerAdapter';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, fallback?: string) =>
      key === 'signin:forms.totp.enroll.expiry' ? 'This QR code expires in {time}' : (fallback ?? key),
  }),
}));

vi.mock('../NodeHandle', () => ({
  default: ({id}: {id: string}) => <div data-testid="node-handle" data-id={id} />,
}));

describe('TimerAdapter', () => {
  const createResource = (label?: string): Resource =>
    ({
      id: 'timer-1',
      ...(label !== undefined ? {label} : {}),
    }) as unknown as Resource;

  it('should replace the dynamic time placeholder with a canvas value', () => {
    render(<TimerAdapter resource={createResource('Try again in {time}')} />);

    expect(screen.getByText('Try again in 05:00')).toBeInTheDocument();
  });

  it('should render default text when resource label is missing', () => {
    render(<TimerAdapter resource={createResource()} />);

    expect(screen.getByText('Time remaining: 05:00')).toBeInTheDocument();
  });

  it('should render default text when resource is undefined', () => {
    render(<TimerAdapter />);

    expect(screen.getByText('Time remaining: 05:00')).toBeInTheDocument();
  });

  it('should render default text when resource label property is missing', () => {
    const resourceWithoutLabel = {
      id: 'timer-no-label',
    } as unknown as Resource;

    render(<TimerAdapter resource={resourceWithoutLabel} />);

    expect(screen.getByText('Time remaining: 05:00')).toBeInTheDocument();
  });

  // A timer sends its nested action by itself once it runs out, so the action is drawn as the timer's exit, not
  // as a button the user presses.
  it('should draw the action nested in the timer as its expiry exit', () => {
    const resource = {
      id: 'timer-qr',
      label: 'This QR code expires in {time}',
      components: [{id: 'action_new_qr', type: 'RESEND'}],
    } as unknown as Resource;

    render(<TimerAdapter resource={resource} />);

    expect(screen.getByText('This QR code expires in 05:00')).toBeInTheDocument();
    expect(screen.getByTestId('timer-expired-action')).toHaveTextContent(/When the timer runs out/);
    expect(screen.getByTestId('node-handle')).toHaveAttribute('data-id', 'action_new_qr_NEXT');
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('should show the translated text of a label that names a translation', () => {
    const resource = {
      id: 'timer-translated',
      label: '{{ t(signin:forms.totp.enroll.expiry) }}',
    } as unknown as Resource;

    render(<TimerAdapter resource={resource} />);

    expect(screen.getByText('This QR code expires in 05:00')).toBeInTheDocument();
  });

  it('should say that the expiry exit is taken without the user', async () => {
    const resource = {
      id: 'timer-qr',
      label: 'This QR code expires in {time}',
      components: [{id: 'action_new_qr', type: 'RESEND'}],
    } as unknown as Resource;

    render(<TimerAdapter resource={resource} />);
    await userEvent.hover(screen.getByTestId('timer-expired-action'));

    expect(await screen.findByRole('tooltip')).toHaveTextContent(/Taken automatically when the countdown ends/);
  });

  it('should explain the expiry exit to keyboard and screen reader users', async () => {
    const resource = {
      id: 'timer-qr',
      label: 'This QR code expires in {time}',
      components: [{id: 'action_new_qr', type: 'RESEND'}],
    } as unknown as Resource;

    render(<TimerAdapter resource={resource} />);
    await userEvent.tab();

    const exit = screen.getByTestId('timer-expired-action');
    expect(exit).toHaveFocus();
    expect(await screen.findByRole('tooltip')).toBeInTheDocument();
    expect(exit).toHaveAccessibleDescription(/Taken automatically when the countdown ends/);
  });

  it('should draw no expiry exit for a timer without an action', () => {
    render(<TimerAdapter resource={createResource('Try again in {time}')} />);

    expect(screen.queryByTestId('timer-expired-action')).toBeNull();
    expect(screen.queryByTestId('node-handle')).toBeNull();
  });
});
