// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {screen, waitFor, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {renderWithProviders} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import type {OpenID4VCValue, IssuedCredential} from '../../../models/openid4vc';

interface SentRequest {
  method: string;
  url: string;
  data?: unknown;
}

const request = vi.hoisted(() => vi.fn());
vi.mock('@thunderid/react', async (importOriginal) => {
  const actual = await importOriginal();
  return {...(actual as object), useThunderID: () => ({http: {request}})};
});

const {default: OpenID4VCSection} = await import('../OpenID4VCSection');

const merged: OpenID4VCValue = {
  walletProviders: {trustedCertificates: []},
  keyAttestation: {requiredFor: [], keyStorage: [], userAuthentication: [], maxAgeSeconds: 0},
  preAuthorizedCode: {codeTtlSeconds: 300, txCodeRequired: false, txCodeLength: 6, txCodeMaxAttempts: 3},
  statusList: {enabled: true, ttlSeconds: 300, minValiditySeconds: 86400},
};

const issued: IssuedCredential = {
  id: 'cred-1',
  listId: '1',
  userId: 'user-1',
  credentialConfigurationId: 'asgard-pid',
  status: 'valid',
  issuedAt: '2026-12-13T07:00:00Z',
  updatedAt: '2026-12-13T07:00:00Z',
  expiresAt: '2027-01-12T07:00:00Z',
};

const server = {section: {readOnly: {}, writable: {}, merged} as Record<string, unknown>, credential: issued};

function answer(sent: SentRequest): Promise<unknown> {
  if (sent.url.includes('/connections?category=sms-provider')) {
    return Promise.resolve({data: {connections: [{id: 'sms-1', name: 'Asgard SMS gateway'}]}});
  }
  if (sent.url.includes('/connections?category=email-provider')) {
    return Promise.resolve({data: {connections: []}});
  }
  if (sent.url.includes('/notification-templates/sms/templates')) {
    return Promise.resolve({
      data: {templates: [{id: 't-1', handle: 'wallet-tx-code', displayName: 'Wallet Credential Offer Code SMS'}]},
    });
  }
  if (sent.url.includes('/notification-templates/email/templates')) {
    return Promise.resolve({data: {templates: []}});
  }
  if (sent.url.includes('/openid4vci/issued-credentials')) {
    if (sent.method === 'PATCH') {
      server.credential = {...server.credential, status: (sent.data as {status: IssuedCredential['status']}).status};
      return Promise.resolve({data: server.credential});
    }
    return Promise.resolve({data: {credentials: [server.credential]}});
  }
  if (sent.method === 'PUT') {
    server.section = {readOnly: {}, writable: sent.data, merged: sent.data};
  }
  return Promise.resolve({data: server.section});
}

const sent = (method: string): SentRequest[] =>
  request.mock.calls.map(([call]) => call as SentRequest).filter((call) => call.method === method);

describe('OpenID4VCSection', () => {
  beforeEach(() => {
    server.section = {readOnly: {}, writable: {}, merged};
    server.credential = issued;
    request.mockReset();
    request.mockImplementation(answer);
  });

  it('is read-only and points to the control plane when the server takes no server-config changes', async () => {
    renderWithProviders(
      <CapabilitiesProvider
        capabilities={{can: (resource, action) => resource === 'serverconfig' && action === 'view', isLoading: false}}
      >
        <OpenID4VCSection />
      </CapabilitiesProvider>,
    );

    expect(await screen.findByText(/Change them on the control plane/)).toBeInTheDocument();
    expect(screen.getByLabelText('Always require a PIN')).toBeDisabled();
  });

  it('requires a PIN of a chosen length and saves every subsection', async () => {
    renderWithProviders(<OpenID4VCSection />);

    await userEvent.click(await screen.findByLabelText('Always require a PIN'));
    const length = screen.getByTestId('openid4vc-tx-code-length');
    await userEvent.clear(length);
    await userEvent.type(length, '8');
    await userEvent.click(screen.getByRole('button', {name: 'Save changes'}));

    await waitFor(() => expect(sent('PUT')).toHaveLength(1));
    expect(sent('PUT')[0].url).toMatch(/\/server-config\/openid4vc$/);
    expect(sent('PUT')[0].data).toMatchObject({
      preAuthorizedCode: {codeTtlSeconds: 300, txCodeRequired: true, txCodeLength: 8, txCodeMaxAttempts: 3},
    });
    await waitFor(() => expect(screen.queryByText('You have unsaved changes')).not.toBeInTheDocument());
  });

  it('sends the PIN by SMS through a provider and a template picked from lists', async () => {
    renderWithProviders(<OpenID4VCSection />);

    await userEvent.click(await screen.findByLabelText('How the user receives the PIN'));
    await userEvent.click(await screen.findByRole('option', {name: 'Sent by SMS'}));
    expect(await screen.findByText('Choose the sender of this channel, or another channel.')).toBeInTheDocument();
    expect(screen.getByRole('button', {name: 'Save changes'})).toBeDisabled();

    await userEvent.click(screen.getByLabelText('SMS provider'));
    await userEvent.click(await screen.findByRole('option', {name: 'Asgard SMS gateway'}));
    await userEvent.click(screen.getByLabelText('SMS template'));
    await userEvent.click(
      await screen.findByRole('option', {name: 'Wallet Credential Offer Code SMS (wallet-tx-code)'}),
    );
    await userEvent.click(screen.getByLabelText('Send only to a verified phone number or email address'));
    await userEvent.click(screen.getByRole('button', {name: 'Save changes'}));

    await waitFor(() => expect(sent('PUT')).toHaveLength(1));
    expect(sent('PUT')[0].data).toMatchObject({
      preAuthorizedCode: {
        txCodeDelivery: {
          channel: 'sms',
          sms: {senderId: 'sms-1', userAttribute: 'mobile_number', templateHandle: 'wallet-tx-code'},
          email: {senderId: '', userAttribute: 'email', templateHandle: ''},
          requireVerifiedRecipient: true,
        },
      },
    });
  });

  it('shows the empty choice of a provider and of a template once picked', async () => {
    renderWithProviders(<OpenID4VCSection />);

    await userEvent.click(await screen.findByLabelText('How the user receives the PIN'));
    await userEvent.click(await screen.findByRole('option', {name: 'Sent by SMS'}));
    await userEvent.click(screen.getByRole('combobox', {name: /SMS provider/}));
    await userEvent.click(await screen.findByRole('option', {name: 'Asgard SMS gateway'}));
    await userEvent.click(screen.getByRole('combobox', {name: /SMS provider/}));
    await userEvent.click(await screen.findByRole('option', {name: 'None (channel off)'}));

    // An empty value is shown by its option's text, not left blank.
    expect(screen.getByTestId('openid4vc-sms-sender').closest('.MuiInputBase-root')).toHaveTextContent('None (channel off)');
    expect(screen.getByTestId('openid4vc-sms-template').closest('.MuiInputBase-root')).toHaveTextContent(
      'Built-in text (English)',
    );
  });

  it('does not save a PIN length out of bounds', async () => {
    renderWithProviders(<OpenID4VCSection />);

    const length = await screen.findByTestId('openid4vc-tx-code-length');
    await userEvent.clear(length);
    await userEvent.type(length, '20');
    expect(screen.getByText('Between 4 and 12 characters.')).toBeVisible();
    expect(screen.getByRole('button', {name: 'Save changes'})).toBeDisabled();
  });

  it("suspends a user's credential", async () => {
    renderWithProviders(<OpenID4VCSection />);

    await userEvent.type(await screen.findByTestId('openid4vc-issued-user-id'), 'user-1');
    await userEvent.click(screen.getByRole('button', {name: 'Show credentials'}));
    expect(await screen.findByText('asgard-pid')).toBeVisible();
    await userEvent.click(screen.getByRole('button', {name: 'Suspend asgard-pid'}));

    await waitFor(() => expect(sent('PATCH')).toHaveLength(1));
    expect(sent('PATCH')[0].url).toMatch(/issued-credentials\/cred-1$/);
    expect(sent('PATCH')[0].data).toEqual({status: 'suspended'});
    expect(await screen.findByRole('button', {name: 'Reinstate asgard-pid'})).toBeVisible();
  });

  it("revokes a user's credential only once the dialog is confirmed", async () => {
    renderWithProviders(<OpenID4VCSection />);

    await userEvent.type(await screen.findByTestId('openid4vc-issued-user-id'), 'user-1');
    await userEvent.click(screen.getByRole('button', {name: 'Show credentials'}));
    await userEvent.click(await screen.findByRole('button', {name: 'Revoke asgard-pid'}));

    const dialog = await screen.findByRole('dialog', {name: 'Revoke credential'});
    expect(sent('PATCH')).toHaveLength(0);
    await userEvent.click(within(dialog).getByRole('button', {name: 'Revoke'}));

    await waitFor(() => expect(sent('PATCH')).toHaveLength(1));
    expect(sent('PATCH')[0].data).toEqual({status: 'invalid'});
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(await screen.findByText('Revoked')).toBeVisible();
  });
});
