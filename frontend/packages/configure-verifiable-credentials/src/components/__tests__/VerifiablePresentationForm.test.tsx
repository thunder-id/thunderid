// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import userEvent from '@testing-library/user-event';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen} from '@thunderid/test-utils';
import {describe, it, expect, vi, afterEach} from 'vitest';
import type {VerifiablePresentation} from '../../models/vp';
import VerifiablePresentationForm, {type VerifiablePresentationFormProps} from '../VerifiablePresentationForm';

vi.mock('@thunderid/configure-organization-units', () => ({
  OrganizationUnitTreePicker: () => null,
  useHasMultipleOUs: () => ({hasMultipleOUs: false, ouList: [{id: 'ou-1'}]}),
}));

vi.mock('../TrustedIssuerPicker', () => ({
  default: ({value, error, onChange}: {value: string[]; error?: string; onChange: (ids: string[]) => void}) => (
    <div>
      <span data-testid="picked-issuers">{value.join(',')}</span>
      {error && <span data-testid="issuer-error">{error}</span>}
      <button type="button" onClick={() => onChange([...value, 'issuer-b'])}>
        add issuer
      </button>
      <button type="button" onClick={() => onChange([])}>
        clear issuers
      </button>
    </div>
  ),
}));

const definition: VerifiablePresentation = {
  id: 'vp-1',
  handle: 'eudi-pid',
  ouId: 'ou-1',
  ouHandle: 'default',
  name: 'EUDI PID',
  vct: 'urn:eudi:pid:1',
  format: 'dc+sd-jwt',
  mandatoryClaims: ['given_name'],
  trustedIssuers: ['issuer-a'],
  canSignIn: true,
};

const onSubmit = vi.fn();

function renderForm(props: Partial<VerifiablePresentationFormProps> = {}) {
  const defaults: VerifiablePresentationFormProps = {
    initial: definition,
    name: definition.name ?? '',
    description: '',
    onNameChange: vi.fn(),
    onDescriptionChange: vi.fn(),
    submitting: false,
    submitLabel: 'Save',
    onSubmit,
  };
  const merged = {...defaults, ...props};
  const result = render(<VerifiablePresentationForm {...merged} />);

  return {
    ...result,
    rerenderWith: (next: Partial<VerifiablePresentationFormProps>) =>
      result.rerender(<VerifiablePresentationForm {...merged} {...next} />),
  };
}

async function openIssuerTrustTab(user: ReturnType<typeof userEvent.setup>): Promise<void> {
  await user.click(screen.getByRole('tab', {name: /issuer trust/i}));
}

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('VerifiablePresentationForm capabilities', () => {
  it('omits the Advanced tab and disables Save when the admin may only view', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <VerifiablePresentationForm
          initial={definition}
          name="Renamed"
          description=""
          onNameChange={vi.fn()}
          onDescriptionChange={vi.fn()}
          submitting={false}
          submitLabel="Save"
          onSubmit={onSubmit}
          onDelete={vi.fn()}
        />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('tab', {name: 'Advanced'})).not.toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();
  });
});

describe('VerifiablePresentationForm issuer trust', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it('shows the trusted issuers of the definition and that it can sign users in', async () => {
    const user = userEvent.setup();
    renderForm();
    await openIssuerTrustTab(user);

    expect(screen.getByTestId('picked-issuers')).toHaveTextContent('issuer-a');
    expect(screen.getByTestId('can-sign-in-hint')).toHaveTextContent('can be used for sign-in');
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });

  it('hides the saved sign-in status once the issuers change', async () => {
    const user = userEvent.setup();
    renderForm();
    await openIssuerTrustTab(user);
    await user.click(screen.getByRole('button', {name: 'add issuer'}));

    expect(screen.queryByTestId('can-sign-in-hint')).not.toBeInTheDocument();
  });

  it('says a definition that cannot sign users in only verifies presentations', async () => {
    const user = userEvent.setup();
    renderForm({initial: {...definition, canSignIn: false}});
    await openIssuerTrustTab(user);

    expect(screen.getByTestId('can-sign-in-hint')).toHaveTextContent('only verifies presentations');
  });

  it('refuses to save a definition without issuers until one is added', async () => {
    const user = userEvent.setup();
    renderForm({initial: {...definition, trustedIssuers: []}});
    // The reason Save stays disabled shows on every tab, not only under Issuer trust.
    const notice = /Without one, this presentation definition rejects every presentation/;
    expect(screen.getByText(notice)).toBeInTheDocument();
    await user.click(screen.getByRole('tab', {name: 'Settings'}));
    await user.type(screen.getByRole('textbox', {name: /Credential type/}), ':v2');
    expect(screen.getByText(notice)).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();

    await openIssuerTrustTab(user);
    await user.click(screen.getByRole('button', {name: 'add issuer'}));
    expect(screen.getByRole('button', {name: 'Save'})).toBeEnabled();
    await user.click(screen.getByRole('button', {name: 'Save'}));

    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({vct: 'urn:eudi:pid:1:v2', trustedIssuers: ['issuer-b']}),
    );
  });

  it('sends the issuer IDs and none of the removed trust fields', async () => {
    const user = userEvent.setup();
    renderForm();
    await openIssuerTrustTab(user);
    await user.click(screen.getByRole('button', {name: 'add issuer'}));
    await user.click(screen.getByRole('button', {name: 'Save'}));

    const request = onSubmit.mock.calls[0][0] as Record<string, unknown>;
    expect(request.trustedIssuers).toEqual(['issuer-a', 'issuer-b']);
    expect(request).not.toHaveProperty('trustedAuthorities');
    expect(request).not.toHaveProperty('subjectClaim');
  });

  it('refuses to save once the last issuer is removed, and restores the issuers on reset', async () => {
    const user = userEvent.setup();
    renderForm();
    await openIssuerTrustTab(user);
    await user.click(screen.getByRole('button', {name: 'clear issuers'}));
    expect(screen.getByRole('button', {name: 'Save'})).toBeDisabled();

    await user.click(screen.getByRole('button', {name: 'Reset'}));

    expect(screen.getByTestId('picked-issuers')).toHaveTextContent('issuer-a');
    expect(screen.queryByRole('button', {name: 'Save'})).not.toBeInTheDocument();
  });

  it('brings the Issuer trust tab forward to show an issuer refusal under the picker', async () => {
    const {rerenderWith} = renderForm();
    expect(screen.queryByTestId('issuer-error')).not.toBeInTheDocument();

    rerenderWith({issuerError: 'The trusted issuers use different subject claims.'});

    expect(await screen.findByTestId('issuer-error')).toHaveTextContent('different subject claims');
  });
});
