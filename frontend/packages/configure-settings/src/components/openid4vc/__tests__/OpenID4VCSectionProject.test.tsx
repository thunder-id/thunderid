// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {renderWithProviders} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import type {OpenID4VCValue} from '../../../models/openid4vc';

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

const server: {openid4vcSettings: unknown[]} = {openid4vcSettings: []};

function answer(sent: SentRequest): Promise<unknown> {
  if (sent.url.includes('/connections?category=')) {
    return Promise.resolve({data: {connections: []}});
  }
  if (sent.url.includes('/notification-templates/')) {
    return Promise.resolve({data: {templates: []}});
  }
  if (sent.url.includes('/openid4vc-settings')) {
    if (sent.method === 'POST' || sent.method === 'PUT') {
      const saved = {id: 'p-1', ...(sent.data as object)};
      server.openid4vcSettings = [saved];
      return Promise.resolve({data: saved});
    }
    if (sent.method === 'DELETE') {
      server.openid4vcSettings = [];
      return Promise.resolve({data: null});
    }
    return Promise.resolve({data: {openid4vcSettings: server.openid4vcSettings}});
  }
  return Promise.resolve({data: {readOnly: {}, writable: {}, merged}});
}

const sent = (method: string): SentRequest[] =>
  request.mock.calls.map(([call]) => call as SentRequest).filter((call) => call.method === method);

describe('OpenID4VCSection for a project', () => {
  beforeEach(() => {
    server.openid4vcSettings = [];
    request.mockReset();
    request.mockImplementation(answer);
  });

  it('edits the blocks directly and saves them all for the project', async () => {
    renderWithProviders(<OpenID4VCSection projectId="gov" />);

    const length = await screen.findByTestId('openid4vc-tx-code-length');
    expect(length).toBeEnabled();
    expect(screen.queryByText('Follows the general settings')).not.toBeInTheDocument();
    expect(screen.queryByText('Issuer status lists')).not.toBeInTheDocument();

    await userEvent.click(screen.getByLabelText('Always require a PIN'));
    await userEvent.clear(length);
    await userEvent.type(length, '8');
    await userEvent.click(screen.getByRole('button', {name: 'Save changes'}));

    await waitFor(() => expect(sent('POST')).toHaveLength(1));
    expect(sent('POST')[0].url).toMatch(/\/openid4vc-settings$/);
    const body = sent('POST')[0].data as {projectId: string; settings: OpenID4VCValue};
    expect(body.projectId).toBe('gov');
    expect(Object.keys(body.settings).sort()).toEqual([
      'conformance',
      'keyAttestation',
      'preAuthorizedCode',
      'registrationCertificates',
      'walletProviders',
    ]);
    expect(body.settings.preAuthorizedCode).toMatchObject({txCodeRequired: true, txCodeLength: 8});
  });
});
