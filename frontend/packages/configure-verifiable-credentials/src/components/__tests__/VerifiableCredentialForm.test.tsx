// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, vi} from 'vitest';
import type {VerifiableCredential} from '../../models/vc';
import VerifiableCredentialForm, {type VerifiableCredentialFormProps} from '../VerifiableCredentialForm';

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

  const localized: VerifiableCredential = {
    ...credential,
    display: {
      locale: 'en-US',
      backgroundColor: '#12107C',
      localizations: [{locale: 'fr-FR', name: 'Identité'}],
    },
    claims: [{name: 'given_name', displayName: 'Given name', localizedDisplayNames: {'fr-FR': 'Prénom'}}],
  };

  it('sends the conformance profile chosen on the Settings tab', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'Conformance profile'}));
    await userEvent.click(await screen.findByRole('option', {name: 'HAIP'}));
    expect(screen.getByText(/the access token must be DPoP-bound/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({conformanceProfile: 'haip'}));
  });

  it('keeps the stored conformance profile and offers the deployment default', async () => {
    const onSubmit = vi.fn();
    render(
      <VerifiableCredentialForm {...props} initial={{...credential, conformanceProfile: 'eudi'}} onSubmit={onSubmit} />,
    );

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'Conformance profile'}));
    expect(await screen.findByRole('option', {name: 'Follow default VC settings'})).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({conformanceProfile: 'eudi'}));
  });

  it('sends the PIN and its delivery chosen on the Settings tab', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'PIN'}));
    await userEvent.click(await screen.findByRole('option', {name: 'Ask for a PIN'}));
    await userEvent.click(screen.getByRole('combobox', {name: 'PIN delivery'}));
    await userEvent.click(await screen.findByRole('option', {name: 'Shown on screen (kiosk mode)'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({txCode: 'required', txCodeChannel: 'response'}));
  });

  it('follows the VC settings for the PIN until one is chosen', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} initial={{...credential, txCode: 'none'}} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({txCode: 'none', txCodeChannel: ''}));
  });

  it('sends the stored display and claim translations unchanged on save', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} initial={localized} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        display: localized.display,
        claims: localized.claims,
      }),
    );
  });

  it('flags a translation into the default locale and blocks saving', async () => {
    render(<VerifiableCredentialForm {...props} initial={localized} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.click(screen.getByRole('button', {name: 'Add translation'}));
    const locales = screen.getAllByRole('textbox', {name: 'Locale'});
    await userEvent.type(locales[locales.length - 1], 'EN-us');

    expect(screen.getByText('This is the default locale. Translate into another language.')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();
  });

  it('flags a non-https logo and a non-hex color', async () => {
    render(<VerifiableCredentialForm {...props} initial={localized} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Settings'}));
    await userEvent.type(screen.getByRole('textbox', {name: 'Logo URI'}), 'http://example.com/logo.png');
    const color = screen.getByRole('textbox', {name: 'Background color'});
    await userEvent.clear(color);
    await userEvent.type(color, 'navy');

    expect(screen.getByText('Use an absolute https URL.')).toBeInTheDocument();
    expect(screen.getByText('Use a hex color, for example #12107C.')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();
  });

  it('adds a claim translation and sends it on save', async () => {
    const onSubmit = vi.fn();
    render(<VerifiableCredentialForm {...props} initial={localized} onSubmit={onSubmit} />);

    await userEvent.click(screen.getByRole('tab', {name: 'Claims'}));
    await userEvent.click(screen.getByRole('button', {name: 'Add translation'}));
    const locales = screen.getAllByRole('textbox', {name: 'Locale'});
    await userEvent.type(locales[locales.length - 1], 'de');
    const names = screen.getAllByRole('textbox', {name: 'Translated display name'});
    await userEvent.type(names[names.length - 1], 'Vorname');
    await userEvent.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        claims: [
          {name: 'given_name', displayName: 'Given name', localizedDisplayNames: {'fr-FR': 'Prénom', de: 'Vorname'}},
        ],
      }),
    );
  });
});
