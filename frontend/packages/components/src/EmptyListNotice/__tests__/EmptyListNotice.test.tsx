// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, fireEvent} from '@thunderid/test-utils';
import {describe, it, expect, vi} from 'vitest';
import EmptyListNotice from '../EmptyListNotice';

describe('EmptyListNotice', () => {
  it('renders the title as a heading and the description', () => {
    render(<EmptyListNotice title="No groups yet" description="Create a group to grant access together." />);

    expect(screen.getByRole('heading', {name: 'No groups yet'})).toBeInTheDocument();
    expect(screen.getByText('Create a group to grant access together.')).toBeInTheDocument();
  });

  it('renders without a description or action', () => {
    render(<EmptyListNotice title="No groups yet" />);

    expect(screen.getByRole('heading', {name: 'No groups yet'})).toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });

  it('renders the action', () => {
    const onClick = vi.fn();
    render(<EmptyListNotice title="No groups yet" action={<button onClick={onClick}>Add group</button>} />);

    fireEvent.click(screen.getByRole('button', {name: 'Add group'}));

    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it('hides the illustration from assistive technology', () => {
    render(<EmptyListNotice title="No groups yet" />);

    expect(screen.queryByRole('img')).not.toBeInTheDocument();
  });

  it('renders a custom illustration in place of the default one', () => {
    render(<EmptyListNotice title="No projects yet" illustration={<div data-testid="custom-illustration" />} />);

    expect(screen.getByTestId('custom-illustration')).toBeInTheDocument();
  });
});
