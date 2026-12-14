// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {describe, expect, it, vi} from 'vitest';
import ToggleCard from '../ToggleCard';

describe('ToggleCard', () => {
  it('renders the title and labels the checkbox with it by default', () => {
    render(<ToggleCard checked={false} onChange={vi.fn()} title="Enable passkeys" />);

    expect(screen.getByText('Enable passkeys')).toBeInTheDocument();
    expect(screen.getByRole('checkbox', {name: 'Enable passkeys'})).not.toBeChecked();
  });

  it('uses ariaLabel for the checkbox when given', () => {
    render(<ToggleCard checked onChange={vi.fn()} title="Enable passkeys" ariaLabel="Toggle passkey sign-in" />);

    expect(screen.getByRole('checkbox', {name: 'Toggle passkey sign-in'})).toBeChecked();
  });

  it('calls onChange with the new checked state when toggled', async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<ToggleCard checked={false} onChange={onChange} title="Enable passkeys" />);

    await user.click(screen.getByRole('checkbox', {name: 'Enable passkeys'}));

    expect(onChange).toHaveBeenCalledWith(true);
  });

  it('renders the subtitle, error and action when given', () => {
    render(
      <ToggleCard
        checked={false}
        onChange={vi.fn()}
        title="Enable passkeys"
        subtitle="Let users sign in without a password."
        error="Select at least one option."
        action={<button type="button">Expand</button>}
      />,
    );

    expect(screen.getByText('Let users sign in without a password.')).toBeInTheDocument();
    expect(screen.getByText('Select at least one option.')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Expand'})).toBeInTheDocument();
  });

  it('omits the subtitle and error when not given', () => {
    render(<ToggleCard checked={false} onChange={vi.fn()} title="Enable passkeys" />);

    expect(screen.queryByText('Let users sign in without a password.')).not.toBeInTheDocument();
    expect(screen.queryByText('Select at least one option.')).not.toBeInTheDocument();
  });

  it('marks the checkbox indeterminate when asked', () => {
    render(<ToggleCard checked={false} indeterminate onChange={vi.fn()} title="Enable passkeys" />);

    expect(screen.getByRole('checkbox', {name: 'Enable passkeys'})).toHaveAttribute('data-indeterminate', 'true');
  });

  it('renders without a border when bordered is false', () => {
    const {container} = render(
      <ToggleCard checked={false} onChange={vi.fn()} title="Enable passkeys" bordered={false} />,
    );

    expect(container.firstChild).not.toHaveStyle({borderRadius: '10px'});
  });
});
