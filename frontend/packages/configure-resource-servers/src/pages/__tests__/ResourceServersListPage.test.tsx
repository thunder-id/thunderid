// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {CapabilitiesProvider} from '@thunderid/contexts';
import {renderWithProviders, screen, userEvent, waitFor} from '@thunderid/test-utils';
import {beforeEach, describe, it, expect, vi} from 'vitest';
import ResourceServersListPage from '../ResourceServersListPage';

vi.mock('../../components/ResourceServersList', () => ({
  default: () => <div data-testid="resource-servers-list" />,
}));

const mockNavigate = vi.fn();
vi.mock('react-router', async () => {
  const actual = await vi.importActual<typeof import('react-router')>('react-router');
  return {...actual, useNavigate: () => mockNavigate};
});

const mockLogger = {error: vi.fn(), info: vi.fn(), debug: vi.fn()};
vi.mock('@thunderid/logger/react', () => ({
  useLogger: () => mockLogger,
}));

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('ResourceServersListPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockNavigate.mockResolvedValue(undefined);
  });

  it('shows the add button by default', () => {
    renderWithProviders(<ResourceServersListPage />);

    expect(screen.getByRole('button', {name: 'Add resource server'})).toBeInTheDocument();
  });

  it('hides the add button when the admin may not create resource servers', () => {
    renderWithProviders(
      <CapabilitiesProvider capabilities={viewOnly}>
        <ResourceServersListPage />
      </CapabilitiesProvider>,
    );

    expect(screen.queryByRole('button', {name: 'Add resource server'})).not.toBeInTheDocument();
  });

  it('opens the create page when the add button is clicked', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ResourceServersListPage />);

    await user.click(screen.getByRole('button', {name: 'Add resource server'}));

    expect(mockNavigate).toHaveBeenCalledWith('/resource-servers/create');
  });

  it('logs an error when opening the create page fails', async () => {
    const user = userEvent.setup();
    const navigationError = new Error('navigation failed');
    mockNavigate.mockRejectedValue(navigationError);
    renderWithProviders(<ResourceServersListPage />);

    await user.click(screen.getByRole('button', {name: 'Add resource server'}));

    await waitFor(() =>
      expect(mockLogger.error).toHaveBeenCalledWith('Failed to navigate to create resource server page', {
        error: navigationError,
      }),
    );
  });
});
