// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {useCopyToClipboard} from '@thunderid/hooks';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import CopyableField from '../CopyableField';

const mockCopy = vi.fn().mockResolvedValue(undefined);

vi.mock('@thunderid/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/hooks')>()),
  useCopyToClipboard: vi.fn(() => ({copied: false, copy: mockCopy})),
}));

describe('CopyableField', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockCopy.mockResolvedValue(undefined);
  });

  it('renders a read-only field with the given label and value', () => {
    render(<CopyableField id="field-id" label="Client ID" value="my-client-id" copyAriaLabel="Copy Client ID" />);

    expect(screen.getByText('Client ID')).toBeInTheDocument();
    const input = screen.getByDisplayValue('my-client-id');
    expect(input).toHaveAttribute('readonly');
  });

  it('copies the value when the copy button is clicked', async () => {
    const user = userEvent.setup();
    render(<CopyableField id="field-id" label="Client ID" value="my-client-id" copyAriaLabel="Copy Client ID" />);

    await user.click(screen.getByRole('button', {name: 'Copy Client ID'}));

    expect(mockCopy).toHaveBeenCalledWith('my-client-id');
  });

  it('renders the hint when one is given', () => {
    render(
      <CopyableField
        id="field-id"
        label="Client ID"
        value="my-client-id"
        copyAriaLabel="Copy Client ID"
        hint="Paste this into your MCP client."
      />,
    );

    expect(screen.getByText('Paste this into your MCP client.')).toBeInTheDocument();
  });

  it('shows a check icon instead of the copy icon once the value is copied', () => {
    vi.mocked(useCopyToClipboard).mockReturnValueOnce({copied: true, copy: mockCopy});
    render(<CopyableField id="field-id" label="Client ID" value="my-client-id" copyAriaLabel="Copy Client ID" />);

    const button = screen.getByRole('button', {name: 'Copy Client ID'});
    expect(button.querySelector('.lucide-check')).toBeInTheDocument();
    expect(button.querySelector('.lucide-copy')).not.toBeInTheDocument();
  });
});
