// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, vi} from 'vitest';
import type {VerifiableCredential} from '../../models/vc';
import VerifiableCredentialForm, {type VerifiableCredentialFormProps} from '../VerifiableCredentialForm';

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useConfig: () => ({config: {brand: {product_name: 'Acme IAM'}}}),
}));

vi.mock('@thunderid/configure-organization-units', () => ({
  OrganizationUnitTreePicker: () => null,
  useHasMultipleOUs: () => ({hasMultipleOUs: false, ouList: [{id: 'ou-1'}]}),
}));

const credential: VerifiableCredential = {
  id: 'vc-1',
  handle: 'lounge-pass',
  ouId: 'ou-1',
  ouHandle: 'default',
  name: 'Lounge Pass',
  vct: 'urn:lounge-pass',
  format: 'dc+sd-jwt',
};

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

const props: VerifiableCredentialFormProps = {
  initial: credential,
  name: 'Renamed',
  description: '',
  onNameChange: vi.fn(),
  onDescriptionChange: vi.fn(),
  submitting: false,
  submitLabel: 'Save',
  onSubmit: vi.fn(),
  onDelete: vi.fn(),
};

describe('VerifiableCredentialForm', () => {
  it('offers the Advanced tab and an enabled Save by default', () => {
    render(<VerifiableCredentialForm {...props} />);

    expect(screen.getByRole('tab', {name: 'Advanced'})).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save'})).toBeEnabled();
  });

  it('names its tabs as the issuance profile, and switches tab when one is picked', async () => {
    render(<VerifiableCredentialForm {...props} />);

    expect(screen.getByRole('tablist', {name: 'Issuance profile'})).toBeInTheDocument();
    const advanced = screen.getByRole('tab', {name: 'Advanced'});
    await userEvent.click(advanced);

    expect(advanced).toHaveAttribute('aria-selected', 'true');
  });

  it('omits the Advanced tab and disables Save when the admin may only view', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <VerifiableCredentialForm {...props} />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('tab', {name: 'Advanced'})).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();
  });

  it('lists only PIN required and No PIN', async () => {
    render(<VerifiableCredentialForm {...props} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'PIN'}));
    expect((await screen.findAllByRole('option')).map((o) => o.textContent)).toEqual(['PIN required', 'No PIN']);
  });

  it('keeps a credential that stored none on the server configuration when another field is saved', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    expect(screen.getByRole('combobox', {name: 'PIN'})).toHaveTextContent('Set by the server configuration');
    expect(screen.getByText(/gives it to the user, by a channel other than the QR code/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({txCode: ''}));
  });

  it('starts a new credential with PIN required', async () => {
    render(<VerifiableCredentialForm {...props} initial={undefined} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    expect(screen.getByRole('combobox', {name: 'PIN'})).toHaveTextContent('PIN required');
  });

  it('saves No PIN', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'PIN'}));
    await userEvent.click(await screen.findByRole('option', {name: 'No PIN'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({txCode: 'none'}));
  });

  it('shows the stored PIN setting', async () => {
    render(<VerifiableCredentialForm {...props} initial={{...credential, txCode: 'none'}} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    expect(screen.getByRole('combobox', {name: 'PIN'})).toHaveTextContent('No PIN');
  });

  it('offers no delivery setting', async () => {
    render(<VerifiableCredentialForm {...props} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    expect(screen.queryByRole('combobox', {name: 'PIN delivery'})).not.toBeInTheDocument();
    expect(screen.queryByRole('combobox', {name: 'Sending connection'})).not.toBeInTheDocument();
  });

  describe('Allow pre-authorized credential', () => {
    it('is on by default, for a credential loaded without it, and always sent', async () => {
      const onSubmit = vi.fn();
      render(<VerifiableCredentialForm {...props} onSubmit={onSubmit} />);

      await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
      expect(screen.getByRole('switch', {name: 'Allow pre-authorized credential'})).toBeChecked();
      expect(screen.getByText(/wallets sign in to Acme IAM to get this credential/)).toBeInTheDocument();
      expect(screen.getByText(/Acme IAM returns the PIN to your application/)).toBeInTheDocument();
      await userEvent.click(screen.getByRole('combobox', {name: 'PIN'}));
      await userEvent.click(await screen.findByRole('option', {name: 'No PIN'}));
      await userEvent.click(screen.getByRole('button', {name: 'Save'}));

      expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({preAuthorizedEnabled: true}));
    });

    it('hides the PIN setting when off, keeps its value, and submits false', async () => {
      const onSubmit = vi.fn();
      render(<VerifiableCredentialForm {...props} initial={{...credential, txCode: 'none'}} onSubmit={onSubmit} />);

      await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
      await userEvent.click(screen.getByRole('switch', {name: 'Allow pre-authorized credential'}));

      expect(screen.queryByRole('combobox', {name: 'PIN'})).not.toBeInTheDocument();
      await userEvent.click(screen.getByRole('button', {name: 'Save'}));
      expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({preAuthorizedEnabled: false, txCode: 'none'}));
    });

    it('restores the PIN setting when switched back on', async () => {
      render(<VerifiableCredentialForm {...props} initial={{...credential, txCode: 'none'}} />);

      await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
      const toggle = screen.getByRole('switch', {name: 'Allow pre-authorized credential'});
      await userEvent.click(toggle);
      await userEvent.click(toggle);

      expect(screen.getByRole('combobox', {name: 'PIN'})).toHaveTextContent('No PIN');
    });

    it('shows off for a credential that stores false', async () => {
      render(<VerifiableCredentialForm {...props} initial={{...credential, preAuthorizedEnabled: false}} />);

      await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
      expect(screen.getByRole('switch', {name: 'Allow pre-authorized credential'})).not.toBeChecked();
      expect(screen.queryByRole('combobox', {name: 'PIN'})).not.toBeInTheDocument();
    });

    it('is disabled when the form is read-only', async () => {
      render(<VerifiableCredentialForm {...props} readOnly />);

      await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
      expect(screen.getByRole('switch', {name: 'Allow pre-authorized credential'})).toBeDisabled();
    });
  });
});
