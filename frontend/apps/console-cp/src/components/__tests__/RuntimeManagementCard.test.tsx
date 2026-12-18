// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import type {RuntimeManagement} from '@thunderid/configure-gateways';
import {OxygenUIThemeProvider} from '@wso2/oxygen-ui';
import {MemoryRouter} from 'react-router';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import RuntimeManagementCard from '../RuntimeManagementCard';

let mockManagement: RuntimeManagement;
vi.mock('@thunderid/configure-gateways', () => ({
  useRuntimeManagement: () => mockManagement,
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

vi.mock('@thunderid/logger/react', () => ({useLogger: () => ({error: vi.fn()})}));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({t: (_key: string, fallback?: string) => fallback ?? _key}),
}));

const dp = {id: 'gw-dp', name: 'dp', baseUrl: 'https://localhost:8090', isDefault: true};
const staging = {id: 'gw-staging', name: 'staging', baseUrl: 'https://localhost:8096'};

const off: RuntimeManagement = {
  mode: 'hidden',
  enabled: false,
  disabled: true,
  canRegister: false,
  hasDeployTarget: false,
  max: 1,
  runtimes: [dp],
  isLoading: false,
  isError: false,
  error: null,
  refetch: vi.fn(),
};

function renderCard(): void {
  render(
    <OxygenUIThemeProvider>
      <MemoryRouter>
        <RuntimeManagementCard />
      </MemoryRouter>
    </OxygenUIThemeProvider>,
  );
}

describe('RuntimeManagementCard', () => {
  beforeEach(() => {
    mockManagement = off;
    mockCan = () => true;
  });

  it('shows nothing when the deployment runs one runtime', () => {
    renderCard();

    expect(screen.queryByTestId('organization-runtime-add')).not.toBeInTheDocument();
    expect(screen.queryByTestId('organization-runtimes')).not.toBeInTheDocument();
  });

  it('shows the failure, with a way to read again, instead of vanishing when the runtimes cannot be read', async () => {
    const refetch = vi.fn();
    mockManagement = {...off, isError: true, error: new Error('down'), refetch};
    renderCard();

    expect(screen.queryByTestId('organization-runtimes')).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: 'Refresh'}));
    expect(refetch).toHaveBeenCalled();
  });

  it('lists the default runtime with a way to add one, and opens the registration', async () => {
    mockManagement = {...off, mode: 'add', enabled: true, disabled: false, canRegister: true, max: 2};
    renderCard();

    expect(screen.getByTestId('organization-runtime-add')).toHaveTextContent('Everything runs on the default runtime.');
    expect(screen.getByTestId('organization-runtime-gw-dp')).toHaveTextContent('dpDefault');
    expect(screen.getByTestId('organization-runtimes-open')).toHaveAttribute('href', '/gateways');
    expect(screen.queryByTestId('organization-runtimes-full')).not.toBeInTheDocument();
    // Nothing to deploy to besides the default runtime.
    expect(screen.queryByTestId('organization-runtimes-deploy')).not.toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', {name: 'Register runtime'}));
    expect(screen.getByTestId('register-dialog')).toBeInTheDocument();
  });

  it('lists the runtimes, marking the default, and says when the limit is reached', () => {
    mockManagement = {
      ...off,
      mode: 'manage',
      enabled: true,
      disabled: false,
      hasDeployTarget: true,
      max: 2,
      runtimes: [dp, staging],
    };
    renderCard();

    expect(screen.queryByTestId('organization-runtime-add')).not.toBeInTheDocument();
    expect(screen.getByTestId('organization-runtimes-deploy')).toHaveAttribute('href', '/deploy');
    expect(screen.getByTestId('organization-runtimes-full')).toHaveTextContent(
      'All {{count}} runtimes this deployment allows are registered.',
    );
    expect(screen.getByTestId('organization-runtime-gw-dp')).toHaveTextContent('dpDefaultlocalhost:8090');
    expect(screen.getByTestId('organization-runtime-gw-staging')).toHaveTextContent('staginglocalhost:8096');
    expect(screen.getByTestId('organization-runtimes-open')).toHaveAttribute('href', '/gateways');
    expect(screen.getByRole('link', {name: 'staging'})).toHaveAttribute('href', '/gateways/gw-staging');
    expect(screen.queryByRole('button', {name: 'Register runtime'})).not.toBeInTheDocument();
  });

  it('offers registration only to an admin who may register', () => {
    mockManagement = {...off, mode: 'add', enabled: true, disabled: false, canRegister: true, max: 2};
    mockCan = (_resource, action = 'view') => action === 'view';
    renderCard();

    expect(screen.getByTestId('organization-runtime-gw-dp')).toBeInTheDocument();
    expect(screen.queryByRole('button', {name: 'Register runtime'})).not.toBeInTheDocument();
  });

  it('shows nothing to an admin who cannot view runtimes', () => {
    mockManagement = {...off, mode: 'manage', enabled: true, disabled: false, runtimes: [dp, staging]};
    mockCan = (resource) => resource !== 'gateway';
    renderCard();

    expect(screen.queryByTestId('organization-runtimes')).not.toBeInTheDocument();
  });
});
