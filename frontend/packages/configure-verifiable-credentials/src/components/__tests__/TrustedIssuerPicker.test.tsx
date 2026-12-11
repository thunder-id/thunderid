// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {fireEvent, render, screen, within} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import TrustedIssuerPicker from '../TrustedIssuerPicker';

const mockIssuers = vi.hoisted(() => ({
  state: {data: [] as {id: string; name: string}[], isLoading: false, error: null as Error | null},
  ouId: undefined as string | undefined,
}));

vi.mock('../../api/useGetCredentialIssuers', () => ({
  default: (ouId?: string) => {
    mockIssuers.ouId = ouId;
    return {...mockIssuers.state, refetch: vi.fn()};
  },
}));

describe('TrustedIssuerPicker', () => {
  beforeEach(() => {
    mockIssuers.state = {data: [], isLoading: false, error: null};
  });

  it('points to creating a credential issuer connection when none exists', () => {
    render(<TrustedIssuerPicker value={[]} onChange={vi.fn()} />);

    expect(screen.getByTestId('trusted-issuer-empty')).toBeInTheDocument();
    const link = screen.getByRole('link', {name: 'Create a credential issuer connection'});
    expect(link).toHaveAttribute('href', '/connections/create');
    expect(link).toHaveAttribute('target', '_blank');
  });

  it('offers the credential issuers by name and reports the chosen IDs', async () => {
    mockIssuers.state = {
      data: [
        {id: 'i1', name: 'National ID'},
        {id: 'i2', name: 'Driving licence'},
      ],
      isLoading: false,
      error: null,
    };
    const onChange = vi.fn();
    render(<TrustedIssuerPicker value={['i1']} onChange={onChange} />);

    expect(screen.queryByTestId('trusted-issuer-empty')).not.toBeInTheDocument();
    expect(screen.getByText('National ID')).toBeInTheDocument();
    fireEvent.mouseDown(screen.getByRole('combobox'));
    fireEvent.click(within(await screen.findByRole('listbox')).getByRole('option', {name: 'Driving licence'}));

    expect(onChange).toHaveBeenCalledWith(['i1', 'i2']);
  });

  it("lists the credential issuers of the definition's organization unit", () => {
    render(<TrustedIssuerPicker value={[]} onChange={vi.fn()} ouId="ou-1" />);

    expect(mockIssuers.ouId).toBe('ou-1');
  });

  it('shows a save error under the picker in place of the hint', () => {
    render(<TrustedIssuerPicker value={['i1']} onChange={vi.fn()} error="Mixed subject claims." />);

    expect(screen.getByTestId('trusted-issuer-error')).toHaveTextContent('Mixed subject claims.');
    expect(screen.queryByText(/Choose 1 to 10/)).not.toBeInTheDocument();
  });
});
