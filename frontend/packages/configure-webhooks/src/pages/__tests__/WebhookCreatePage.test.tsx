// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderWithProviders, screen, userEvent, waitFor} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import type {WebhookRequest, WebhookWithSecret} from '../../models/webhook';
import WebhookCreatePage from '../WebhookCreatePage';

const mockNavigate = vi.fn(() => Promise.resolve());
const mockMutate =
  vi.fn<
    (
      request: WebhookRequest,
      options: {onSuccess?: (webhook: WebhookWithSecret) => void; onError?: (error: Error) => void},
    ) => void
  >();

vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => mockNavigate,
}));

vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => ({error: vi.fn(), info: vi.fn(), debug: vi.fn()}),
}));

vi.mock('../../api/useCreateWebhook', () => ({
  default: () => ({mutate: mockMutate, isPending: false}),
}));

vi.mock('../../api/useGetWebhookEventTypes', () => ({
  default: () => ({
    data: {
      eventTypes: [
        {type: 'user.create', description: 'A user was created.'},
        {type: 'user.delete', description: 'A user was deleted.'},
      ],
    },
    isLoading: false,
    error: null,
    refetch: vi.fn(),
  }),
}));

const created: WebhookWithSecret = {
  id: 'w1',
  name: 'CRM sync',
  url: 'https://example.com/hooks',
  eventTypes: ['user.delete'],
  status: 'enabled',
  createdAt: '2026-12-01T00:00:00Z',
  updatedAt: '2026-12-01T00:00:00Z',
  secret: 'whsec_c2VjcmV0',
};

describe('WebhookCreatePage', () => {
  beforeEach(() => {
    mockNavigate.mockClear();
    mockMutate.mockReset();
  });

  it('shows what is missing instead of creating an incomplete webhook', async () => {
    const user = userEvent.setup();
    renderWithProviders(<WebhookCreatePage />);

    await user.click(screen.getByRole('button', {name: 'Create'}));

    expect(mockMutate).not.toHaveBeenCalled();
    expect(screen.getByText('Name is required')).toBeInTheDocument();
    expect(screen.getByText('Choose at least one event')).toBeInTheDocument();
  });

  it('creates the webhook, shows the secret once, then opens the webhook', async () => {
    mockMutate.mockImplementation((_request, options) => options.onSuccess?.(created));
    const user = userEvent.setup();
    renderWithProviders(<WebhookCreatePage />);

    await user.type(screen.getByRole('textbox', {name: /Name/}), 'CRM sync');
    await user.type(screen.getByRole('textbox', {name: /Endpoint URL/}), 'https://example.com/hooks');
    await user.click(screen.getByRole('checkbox', {name: /user\.delete/}));
    await user.click(screen.getByRole('button', {name: 'Create'}));

    expect(mockMutate).toHaveBeenCalledWith(
      {name: 'CRM sync', url: 'https://example.com/hooks', eventTypes: ['user.delete']},
      expect.anything(),
    );
    expect(await screen.findByText('whsec_c2VjcmV0')).toBeInTheDocument();
    expect(mockNavigate).not.toHaveBeenCalled();

    await user.click(screen.getByRole('button', {name: 'I have copied the secret'}));

    await waitFor(() => expect(mockNavigate).toHaveBeenCalledWith('/webhooks/w1'));
  });
});
