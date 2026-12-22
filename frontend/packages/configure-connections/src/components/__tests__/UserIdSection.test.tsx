// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen} from '@testing-library/react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import UserIdSection from '../UserIdSection';

vi.mock('@thunderid/components', () => ({
  SettingsCard: ({title, children}: {title: string; children: React.ReactNode}) => (
    <section aria-label={title}>{children}</section>
  ),
}));

describe('UserIdSection', () => {
  const onChange = vi.fn();
  const toggle = (): HTMLElement => screen.getByRole('switch', {name: 'Use an external attribute as the user ID'});
  const attribute = (): HTMLElement => screen.getByRole('textbox', {name: 'External attribute'});
  const prefix = (): HTMLElement => screen.getByRole('textbox', {name: 'Prefix (optional)'});

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('is off, with no fields, when no mapping is set', () => {
    render(<UserIdSection onChange={onChange} />);
    expect(toggle()).not.toBeChecked();
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  it('starts from the subject when turned on', () => {
    render(<UserIdSection onChange={onChange} />);
    fireEvent.click(toggle());
    expect(onChange).toHaveBeenCalledWith({externalAttribute: 'sub'});
  });

  it('clears the mapping when turned off', () => {
    render(<UserIdSection userId={{externalAttribute: 'oid', prefix: 'acme-'}} onChange={onChange} />);
    expect(toggle()).toBeChecked();
    fireEvent.click(toggle());
    expect(onChange).toHaveBeenCalledWith(undefined);
  });

  it('shows the mapping and reports each edited field, keeping the other', () => {
    render(<UserIdSection userId={{externalAttribute: 'oid', prefix: 'acme-'}} onChange={onChange} />);
    expect(attribute()).toHaveValue('oid');
    expect(prefix()).toHaveValue('acme-');
    fireEvent.change(attribute(), {target: {value: 'sub'}});
    expect(onChange).toHaveBeenLastCalledWith({externalAttribute: 'sub', prefix: 'acme-'});
    fireEvent.change(prefix(), {target: {value: 'corp-'}});
    expect(onChange).toHaveBeenLastCalledWith({externalAttribute: 'oid', prefix: 'corp-'});
  });

  it('describes each field with its hint', () => {
    render(<UserIdSection userId={{externalAttribute: 'sub'}} onChange={onChange} />);
    expect(attribute()).toHaveAccessibleDescription(/unique to each user and never changes/);
    expect(prefix()).toHaveAccessibleDescription(/Existing users keep their ID/);
  });

  it.each([
    ['required', 'Enter an external attribute.'],
    ['metadata', 'This attribute describes the token, not the user. Use another one.'],
    ['overwritten', 'An attribute mapping writes to this attribute. Use another one, or change the mapping.'],
  ] as const)('replaces the attribute hint with the %s error', (error, message) => {
    render(<UserIdSection userId={{externalAttribute: ''}} errors={{externalAttribute: error}} onChange={onChange} />);
    expect(attribute()).toBeInvalid();
    expect(attribute()).toHaveAccessibleDescription(message);
  });

  it('replaces the prefix hint with its error', () => {
    render(<UserIdSection userId={{externalAttribute: 'sub'}} errors={{prefix: 'invalid'}} onChange={onChange} />);
    expect(prefix()).toBeInvalid();
    expect(prefix()).toHaveAccessibleDescription(/only letters, digits and - _ \. : @ \|, with/);
  });
});
