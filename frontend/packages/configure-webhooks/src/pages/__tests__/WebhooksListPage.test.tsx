// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {render, screen, userEvent} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {Webhook} from '../../models/webhook';
import WebhooksListPage from '../WebhooksListPage';

const mockNavigate = vi.fn(() => Promise.resolve());
const mockUseGetWebhooks = vi.fn<() => unknown>();

vi.mock('../../api/useGetWebhooks', () => ({
  default: () => mockUseGetWebhooks(),
}));

vi.mock('../../api/useDeleteWebhook', () => ({
  default: () => ({mutate: vi.fn(), isPending: false, reset: vi.fn()}),
}));

vi.mock('@thunderid/hooks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/hooks')>()),
  useDataGridLocaleText: () => ({}),
}));

vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => mockNavigate,
}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
    i18n: {language: 'en-US'},
  }),
}));

function webhook(id: string, name: string, overrides: Partial<Webhook> = {}): Webhook {
  return {
    id,
    name,
    url: `https://${id}.example.com/hooks`,
    eventTypes: ['user.create'],
    status: 'enabled',
    createdAt: '2026-12-01T00:00:00Z',
    updatedAt: '2026-12-01T00:00:00Z',
    ...overrides,
  };
}

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('WebhooksListPage', () => {
  beforeEach(() => {
    mockNavigate.mockClear();
    mockUseGetWebhooks.mockReturnValue({
      data: {
        totalResults: 2,
        subscriptions: [
          webhook('crm', 'CRM sync'),
          webhook('audit', 'Audit archive', {status: 'disabled', disabledReason: 'gone'}),
        ],
      },
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    });
  });

  it('lists every webhook with its endpoint and status', async () => {
    render(<WebhooksListPage />);

    expect(await screen.findByText('CRM sync')).toBeInTheDocument();
    expect(screen.getByText('https://crm.example.com/hooks')).toBeInTheDocument();
    expect(screen.getByText('Audit archive')).toBeInTheDocument();
    expect(screen.getByText('webhooks:status.enabled')).toBeInTheDocument();
    expect(screen.getByText('webhooks:status.disabled')).toBeInTheDocument();
  });

  it('opens the create page from the add button', async () => {
    const user = userEvent.setup();
    render(<WebhooksListPage />);

    await user.click(screen.getByRole('button', {name: 'webhooks:listing.add'}));

    expect(mockNavigate).toHaveBeenCalledWith('/webhooks/create');
  });

  it('hides the add button from an admin who may only view', () => {
    render(
      <CapabilitiesProvider capabilities={viewOnly}>
        <WebhooksListPage />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('button', {name: 'webhooks:listing.add'})).not.toBeInTheDocument();
  });
});
