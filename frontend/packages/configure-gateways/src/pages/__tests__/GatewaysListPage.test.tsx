// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {focusManager} from '@tanstack/react-query';
import userEvent from '@testing-library/user-event';
import {CapabilitiesProvider} from '@thunderid/contexts';
import {renderWithProviders, screen, waitFor, within} from '@thunderid/test-utils';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import {apiError, createHttpRouter, SERVER_URL, type HttpCall} from '../../__tests__/http';
import GatewaysListPage from '../GatewaysListPage';

const mockHttpRequest = vi.fn<(call: HttpCall) => Promise<unknown>>();
vi.mock('@thunderid/react', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/react')>();
  return {...actual, useThunderID: () => ({http: {request: mockHttpRequest}})};
});

vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {...actual, useConfig: () => ({config: {brand: {product_name: 'ThunderID'}}, getServerUrl: () => SERVER_URL})};
});

const mockNavigate = vi.fn();
vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => mockNavigate,
}));

const gateways = [
  {
    id: 'gw-1',
    name: 'production',
    baseUrl: 'https://prod.example.com',
    isDefault: true,
    createdAt: '2026-01-01T00:00:00Z',
  },
  {id: 'gw-2', name: 'staging', baseUrl: 'https://staging.example.com'},
];

const routes = {
  'GET /gateways': gateways,
  'GET /server-config/gateway': {merged: {maxRuntimes: 3}},
};

beforeEach(() => {
  mockHttpRequest.mockReset();
  mockNavigate.mockReset();
  mockNavigate.mockResolvedValue(undefined);
});

const viewOnly = {
  can: (_resource: string, action = 'view') => action === 'view',
  isLoading: false,
};

describe('GatewaysListPage', () => {
  it('lists the runtimes, marking the default, and nothing about what they run', async () => {
    mockHttpRequest.mockImplementation(createHttpRouter(routes));
    renderWithProviders(<GatewaysListPage />);

    expect(screen.getByRole('heading', {name: 'Runtimes (ThunderID Instances)'})).toBeInTheDocument();
    expect(await screen.findByText('production')).toBeInTheDocument();
    expect(screen.getByText('https://staging.example.com')).toBeInTheDocument();
    expect(screen.getAllByText('Default')).toHaveLength(1);
    expect(screen.queryByRole('tab')).not.toBeInTheDocument();
    expect(screen.queryByText('Applied version')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Capture current configuration'})).not.toBeInTheDocument();
    // The runtimes and how many may be registered, and nothing from any runtime itself.
    expect(mockHttpRequest.mock.calls.map(([call]) => call.url.replace(SERVER_URL, '')).sort()).toEqual([
      '/gateways',
      '/server-config/gateway',
    ]);
  });

  it('opens a runtime from its row', async () => {
    const user = userEvent.setup();
    mockHttpRequest.mockImplementation(createHttpRouter(routes));
    renderWithProviders(<GatewaysListPage />);

    await user.click(await screen.findByText('production'));
    expect(mockNavigate).toHaveBeenCalledWith('/gateways/gw-1');

    await user.click(screen.getAllByRole('button', {name: 'Edit'})[1]);
    expect(mockNavigate).toHaveBeenCalledWith('/gateways/gw-2');
  });

  it('offers no register, edit or delete when the admin may only view runtimes', async () => {
    mockHttpRequest.mockImplementation(createHttpRouter(routes));
    renderWithProviders(
      <CapabilitiesProvider capabilities={viewOnly}>
        <GatewaysListPage />
      </CapabilitiesProvider>,
    );

    expect(await screen.findByText('production')).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Register runtime'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Edit'})).not.toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Delete'})).not.toBeInTheDocument();
  });

  it('confirms before removing a runtime', async () => {
    const user = userEvent.setup();
    mockHttpRequest.mockImplementation(createHttpRouter({...routes, 'DELETE /gateways/gw-1': null}));
    renderWithProviders(<GatewaysListPage />);

    await screen.findByText('production');
    await user.click(screen.getAllByRole('button', {name: 'Delete'})[0]);

    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('Remove the registration of production?')).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', {name: 'Remove'}));

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    expect(mockHttpRequest).toHaveBeenCalledWith(expect.objectContaining({method: 'DELETE'}));
  });

  it('registers a runtime and goes to it once the key is saved', async () => {
    const user = userEvent.setup();
    mockHttpRequest.mockImplementation(
      createHttpRouter({
        ...routes,
        'POST /gateways': {id: 'gw-9', name: 'edge', baseUrl: 'https://edge.example.com', key: 'k'},
      }),
    );
    renderWithProviders(<GatewaysListPage />);

    await user.click(screen.getByRole('button', {name: 'Register runtime'}));
    const dialog = await screen.findByRole('dialog');
    await user.type(within(dialog).getByLabelText(/Name/), 'edge');
    await user.type(within(dialog).getByLabelText(/Base URL/), 'https://edge.example.com');
    await user.click(within(dialog).getByRole('button', {name: 'Register'}));
    await user.click(await within(dialog).findByRole('button', {name: 'I have saved the key'}));

    expect(mockNavigate).toHaveBeenCalledWith('/gateways/gw-9');
  });

  it('keeps the table when a refetch fails, and says so above it', async () => {
    mockHttpRequest.mockImplementation(createHttpRouter(routes));
    renderWithProviders(<GatewaysListPage />);
    await screen.findByText('production');

    mockHttpRequest.mockRejectedValue(apiError(403));
    focusManager.setFocused(false);
    focusManager.setFocused(true);

    expect(await screen.findByRole('alert')).toBeInTheDocument();
    expect(screen.getByText('production')).toBeInTheDocument();
    expect(screen.queryByText('Failed to load runtimes')).not.toBeInTheDocument();
    focusManager.setFocused(undefined);
  });

  it('says runtime management is off when the deployment may register one runtime', async () => {
    mockHttpRequest.mockImplementation(
      createHttpRouter({...routes, 'GET /server-config/gateway': {merged: {maxRuntimes: 1}}}),
    );
    renderWithProviders(<GatewaysListPage />);

    expect(await screen.findByTestId('runtime-management-off')).toHaveTextContent('Runtime management is off.');
    expect(screen.queryByRole('heading', {name: 'Runtime management'})).not.toBeInTheDocument();
  });

  it('lets an admin register the first runtime where the deployment may register one and none is yet', async () => {
    mockHttpRequest.mockImplementation(
      createHttpRouter({...routes, 'GET /gateways': [], 'GET /server-config/gateway': {merged: {maxRuntimes: 1}}}),
    );
    renderWithProviders(<GatewaysListPage />);

    expect(await screen.findByRole('button', {name: 'Register runtime'})).toBeInTheDocument();
    expect(screen.queryByTestId('runtime-management-off')).not.toBeInTheDocument();
  });

  it('moves registration from the page title into the empty notice while no runtime is registered', async () => {
    mockHttpRequest.mockImplementation(createHttpRouter({...routes, 'GET /gateways': []}));
    renderWithProviders(<GatewaysListPage />);

    const notice = (await screen.findByRole('heading', {name: 'No runtimes yet'})).parentElement!;
    expect(within(notice).getByRole('button', {name: 'Register runtime'})).toBeInTheDocument();
    expect(screen.getAllByRole('button', {name: 'Register runtime'})).toHaveLength(1);
    expect(screen.queryByRole('grid')).not.toBeInTheDocument();
  });

  it('leads to Deploy once there is a runtime besides the default to deploy to', async () => {
    const user = userEvent.setup();
    mockHttpRequest.mockImplementation(createHttpRouter(routes));
    renderWithProviders(<GatewaysListPage />);

    await user.click(await screen.findByTestId('runtimes-deploy'));

    expect(mockNavigate).toHaveBeenCalledWith('/deploy');
  });

  it('offers no Deploy while only the default runtime is registered', async () => {
    mockHttpRequest.mockImplementation(createHttpRouter({...routes, 'GET /gateways': [gateways[0]]}));
    renderWithProviders(<GatewaysListPage />);

    expect(await screen.findByText('production')).toBeInTheDocument();
    expect(screen.queryByTestId('runtimes-deploy')).not.toBeInTheDocument();
  });

  it('offers no registration once the limit is reached', async () => {
    mockHttpRequest.mockImplementation(
      createHttpRouter({...routes, 'GET /server-config/gateway': {merged: {maxRuntimes: 2}}}),
    );
    renderWithProviders(<GatewaysListPage />);

    expect(await screen.findByText('production')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('button', {name: 'Register runtime'})).not.toBeInTheDocument());
  });

  it('shows a failed listing in place of the table', async () => {
    mockHttpRequest.mockRejectedValue(apiError(500));
    renderWithProviders(<GatewaysListPage />);

    expect(await screen.findByText('Failed to load runtimes')).toBeInTheDocument();
  });
});
