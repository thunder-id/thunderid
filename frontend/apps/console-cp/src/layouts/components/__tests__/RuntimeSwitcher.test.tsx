// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, within} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {RuntimeManagement} from '@thunderid/configure-gateways';
import {OxygenUIThemeProvider} from '@wso2/oxygen-ui';
import {MemoryRouter} from 'react-router';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import {chooseDataPlane} from '../../../hooks/useDataPlane';
import RuntimeSwitcher from '../RuntimeSwitcher';

const dp = {id: 'gw-dp', name: 'dp', baseUrl: 'https://localhost:8090', isDefault: true};
const staging = {id: 'gw-staging', name: 'staging', baseUrl: 'https://localhost:8096'};

let mockManagement: RuntimeManagement;
let mockGateways: {data?: (typeof dp | typeof staging)[]; isPending: boolean; isError: boolean};
vi.mock('@thunderid/configure-gateways', () => ({
  useRuntimeManagement: () => mockManagement,
  useGetGateways: () => mockGateways,
  RegisterGatewayDialog: ({open}: {open: boolean}) => (open ? <div data-testid="register-dialog" /> : null),
}));

vi.mock('@thunderid/components', () => ({
  QueryErrorNotice: ({onRetry = undefined}: {onRetry?: () => void}) => (
    <div role="alert">
      <button type="button" onClick={onRetry}>
        Refresh
      </button>
    </div>
  ),
}));

let mockCan: (resource: string, action?: string) => boolean;
vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({can: mockCan, isLoading: false}),
}));

let mockCollapsed = false;
vi.mock('@wso2/oxygen-ui', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@wso2/oxygen-ui')>()),
  useAppShell: () => ({state: {sidebarCollapsed: mockCollapsed}}),
}));

const mockNavigate = vi.fn();
vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => mockNavigate,
}));

vi.mock('@thunderid/logger/react', () => ({useLogger: () => ({error: vi.fn()})}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, fallback?: string, options?: Record<string, unknown>) =>
      (fallback ?? key).replace(/\{\{(\w+)\}\}/g, (_match, name: string) => String(options?.[name])),
  }),
}));

const managing: RuntimeManagement = {
  mode: 'manage',
  enabled: true,
  disabled: false,
  canRegister: false,
  hasDeployTarget: true,
  max: 2,
  runtimes: [dp, staging],
  isLoading: false,
  isError: false,
  error: null,
  refetch: vi.fn(),
};

function renderSwitcher(): void {
  render(
    <OxygenUIThemeProvider>
      <MemoryRouter initialEntries={['/applications']}>
        <RuntimeSwitcher />
      </MemoryRouter>
    </OxygenUIThemeProvider>,
  );
}

describe('RuntimeSwitcher', () => {
  beforeEach(() => {
    chooseDataPlane(undefined);
    mockManagement = managing;
    mockGateways = {data: [dp, staging], isPending: false, isError: false};
    mockCan = () => true;
    mockCollapsed = false;
    mockNavigate.mockReset();
    mockNavigate.mockResolvedValue(undefined);
  });

  it('shows nothing where there is no runtime management', () => {
    mockManagement = {...managing, mode: 'hidden', enabled: false, disabled: true};
    renderSwitcher();

    expect(screen.queryByTestId('runtime-switcher')).not.toBeInTheDocument();
  });

  it('shows the failure, with a way to read again, instead of vanishing when the runtimes cannot be read', async () => {
    const refetch = vi.fn();
    mockManagement = {...managing, mode: 'hidden', enabled: false, isError: true, error: new Error('down'), refetch};
    renderSwitcher();

    expect(screen.queryByTestId('runtime-switcher')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Refresh'}));
    expect(refetch).toHaveBeenCalled();
  });

  it('shows nothing to an admin who cannot view runtimes', () => {
    mockCan = (resource) => resource !== 'gateway';
    renderSwitcher();

    expect(screen.queryByTestId('runtime-switcher')).not.toBeInTheDocument();
  });

  it('names the runtime in use, the default one until another is chosen', () => {
    renderSwitcher();

    expect(screen.getByTestId('runtime-switcher-name')).toHaveTextContent('dp');
  });

  it('opens a menu of every runtime, the default first, with the one in use marked', async () => {
    renderSwitcher();
    await userEvent.click(screen.getByTestId('runtime-switcher'));

    const menu = await screen.findByRole('menu', {name: 'Switch runtime'});
    expect(within(menu).getByText('Switch runtime')).toBeInTheDocument();
    const items = within(menu).getAllByRole('menuitem');
    expect(items.map((item) => item.textContent)).toEqual([
      'dpDefault · localhost:8090',
      'staginglocalhost:8096',
      'Manage runtimes',
    ]);
    expect(items[0]).toHaveClass('Mui-selected');
    expect(items[0]).toHaveAttribute('aria-current', 'true');
    expect(items[1]).not.toHaveClass('Mui-selected');
    expect(items[1]).not.toHaveAttribute('aria-current');
  });

  it('switches to the runtime chosen, and back to the default', async () => {
    renderSwitcher();
    await userEvent.click(screen.getByTestId('runtime-switcher'));
    await userEvent.click(await screen.findByTestId('runtime-switcher-gw-staging'));

    expect(screen.getByTestId('runtime-switcher-name')).toHaveTextContent('staging');
    expect(screen.queryByRole('menu')).not.toBeInTheDocument();

    await userEvent.click(screen.getByTestId('runtime-switcher'));
    expect(await screen.findByTestId('runtime-switcher-gw-staging')).toHaveClass('Mui-selected');
    await userEvent.click(screen.getByTestId('runtime-switcher-gw-dp'));

    expect(screen.getByTestId('runtime-switcher-name')).toHaveTextContent('dp');
  });

  it('leads to runtime management', async () => {
    renderSwitcher();
    await userEvent.click(screen.getByTestId('runtime-switcher'));
    await userEvent.click(await screen.findByTestId('runtime-switcher-manage'));

    expect(mockNavigate).toHaveBeenCalledWith('/gateways');
  });

  it('offers to register a runtime while the limit allows, and opens the registration', async () => {
    mockManagement = {...managing, canRegister: true, max: 3};
    renderSwitcher();
    await userEvent.click(screen.getByTestId('runtime-switcher'));
    await userEvent.click(await screen.findByTestId('runtime-switcher-register'));

    expect(screen.getByTestId('register-dialog')).toBeInTheDocument();
  });

  it('offers no registration once the limit is reached, or to an admin who may not register', async () => {
    renderSwitcher();
    await userEvent.click(screen.getByTestId('runtime-switcher'));
    expect(await screen.findByTestId('runtime-switcher-manage')).toBeInTheDocument();
    expect(screen.queryByTestId('runtime-switcher-register')).not.toBeInTheDocument();
  });

  it('lists only the default runtime, with the way to add one, while it is the only one registered', async () => {
    mockManagement = {...managing, mode: 'add', canRegister: true, hasDeployTarget: false, max: 2, runtimes: [dp]};
    mockGateways = {data: [dp], isPending: false, isError: false};
    renderSwitcher();
    await userEvent.click(screen.getByTestId('runtime-switcher'));

    const menu = await screen.findByRole('menu');
    expect(
      within(menu)
        .getAllByRole('menuitem')
        .map((item) => item.textContent),
    ).toEqual(['dpDefault · localhost:8090', 'Register runtime', 'Manage runtimes']);
  });

  it('is the icon alone while the sidebar shows icons only, and opens the same menu', async () => {
    mockCollapsed = true;
    renderSwitcher();

    expect(screen.queryByTestId('runtime-switcher-name')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Switch runtime'}));
    expect(await screen.findByTestId('runtime-switcher-gw-staging')).toBeInTheDocument();
  });
});
