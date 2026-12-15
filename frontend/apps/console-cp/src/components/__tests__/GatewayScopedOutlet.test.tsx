// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {QueryClient, QueryClientProvider, useQuery, useQueryClient} from '@tanstack/react-query';
import {render, screen, waitFor} from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import {ProjectScopeProvider} from '@thunderid/configure-projects';
import {
  AdministrationModes,
  AdministrationProvider,
  ConfigContext,
  useAdministrationOperation,
  useConfig,
  useRuntimeUrl,
  type ConfigContextType,
} from '@thunderid/contexts';
import {ThunderIDContext, useThunderID} from '@thunderid/react';
import {useEffect, useState, type ReactNode} from 'react';
import {getI18n, useTranslation} from 'react-i18next';
import {MemoryRouter, Route, Routes} from 'react-router';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import type {DataPlane} from '../../hooks/useDataPlane';
import GatewayScopedOutlet from '../GatewayScopedOutlet';

let mockDataPlane: DataPlane;
vi.mock('../../hooks/useDataPlane', () => ({default: () => mockDataPlane}));

vi.mock('@thunderid/components', () => ({
  PageLoader: () => <div data-testid="loader" />,
  QueryErrorNotice: ({onRetry = undefined}: {onRetry?: () => void}) => (
    <div role="alert">
      <button type="button" onClick={onRetry}>
        Refresh
      </button>
    </div>
  ),
  ServerCapabilitiesProvider: ({children}: {children: ReactNode}) => <div data-testid="capabilities">{children}</div>,
}));

vi.mock('../../i18n/I18nProvider', () => ({
  default: ({children}: {children: ReactNode}) => <div data-testid="translations">{children}</div>,
}));

const gatewayUrl = 'https://dp.example.com';
const ready: DataPlane = {active: true, status: 'ready', gatewayId: 'gw-1', name: 'dp', serverUrl: gatewayUrl};

const deployment = {getServerUrl: () => 'https://cp.example.com'} as unknown as ConfigContextType;
const deploymentClient = new QueryClient();
const request = vi.fn<(config: unknown) => Promise<unknown>>();
const deploymentSdk = {
  http: {request, requestAll: vi.fn()},
  baseUrl: 'https://dp.example.com',
  endpoints: {usersMe: 'https://dp.example.com/users/me', users: 'https://cp.example.com/users'},
} as unknown as React.ContextType<typeof ThunderIDContext>;

function Page(): ReactNode {
  const {getServerUrl} = useConfig();
  const client = useQueryClient();
  const sdk = useThunderID();
  return (
    <>
      <span data-testid="server">{getServerUrl()}</span>
      <span data-testid="runtime">{useRuntimeUrl()}</span>
      <span data-testid="own-client">{String(client !== deploymentClient)}</span>
      <span data-testid="sdk-flow">{sdk.endpoints?.flowExecute}</span>
      <span data-testid="sdk-meta">{sdk.endpoints?.flowMeta}</span>
      <span data-testid="sdk-users">{sdk.endpoints?.users}</span>
      <span data-testid="users-create">{String(useAdministrationOperation('users', 'create'))}</span>
    </>
  );
}

function tree(page: ReactNode, project?: {id: string}): ReactNode {
  return (
    <ConfigContext.Provider value={deployment}>
      <AdministrationProvider administration={{mode: AdministrationModes.NATIVE}}>
        <QueryClientProvider client={deploymentClient}>
          <ThunderIDContext.Provider value={deploymentSdk}>
            <ProjectScopeProvider project={project}>
              <MemoryRouter initialEntries={['/page']}>
                <Routes>
                  <Route element={<GatewayScopedOutlet />}>
                    <Route path="/page" element={page} />
                  </Route>
                </Routes>
              </MemoryRouter>
            </ProjectScopeProvider>
          </ThunderIDContext.Provider>
        </QueryClientProvider>
      </AdministrationProvider>
    </ConfigContext.Provider>
  );
}

function renderAt(page: ReactNode, project?: {id: string}): ReturnType<typeof render> {
  return render(tree(page, project));
}

/** A page that reads from the gateway it runs against, as each resource page does. */
function ReadingPage(): ReactNode {
  const {getServerUrl} = useConfig();
  const {data} = useQuery({queryKey: ['read'], queryFn: () => Promise.resolve(getServerUrl())});
  return <span data-testid="read-from">{data}</span>;
}

describe('GatewayScopedOutlet', () => {
  beforeEach(() => {
    mockDataPlane = ready;
  });

  it('runs a page that works on what the default runtime holds against it, with its own cache, capabilities and translations', () => {
    renderAt(<Page />);

    expect(screen.getByTestId('server')).toHaveTextContent(gatewayUrl);
    expect(screen.getByTestId('runtime')).toHaveTextContent(gatewayUrl);
    expect(screen.getByTestId('own-client')).toHaveTextContent('true');
    expect(screen.getByTestId('capabilities')).toBeInTheDocument();
    expect(screen.getByTestId('translations')).toBeInTheDocument();
  });

  it('reads afresh from another runtime when it is chosen, not from what the previous one held', async () => {
    const {rerender} = renderAt(<ReadingPage />);
    await waitFor(() => expect(screen.getByTestId('read-from')).toHaveTextContent(gatewayUrl));

    mockDataPlane = {...ready, gatewayId: 'gw-2', name: 'staging', serverUrl: 'https://staging.example.com'};
    rerender(tree(<ReadingPage />));

    await waitFor(() => expect(screen.getByTestId('read-from')).toHaveTextContent('https://staging.example.com'));
  });

  it("runs the SDK's components and flows against the default runtime, through its administration flows", () => {
    renderAt(<Page />);

    expect(screen.getByTestId('sdk-flow')).toHaveTextContent(`${gatewayUrl}/flow/execute`);
    expect(screen.getByTestId('sdk-meta')).toHaveTextContent(`${gatewayUrl}/flow/meta`);
    expect(screen.getByTestId('sdk-users')).toHaveTextContent(`${gatewayUrl}/users`);
    expect(screen.getByTestId('users-create')).toHaveTextContent(AdministrationModes.FLOW);
  });

  it("keeps the runtime's translations to its own pages, and the rest of the console without them", () => {
    function AddsTranslations(): ReactNode {
      const {i18n} = useTranslation();
      const [added, setAdded] = useState(false);
      useEffect(() => {
        i18n.addResourceBundle('en-US', 'runtime-only', {greeting: 'From the runtime'}, true, true);
        // The bundle is added after the first render, so the page has to render again to read it.
        // eslint-disable-next-line react-hooks/set-state-in-effect
        setAdded(true);
      }, [i18n]);
      return <span data-testid="greeting">{added ? i18n.t('runtime-only:greeting', 'missing') : ''}</span>;
    }
    renderAt(<AddsTranslations />);

    expect(screen.getByTestId('greeting')).toHaveTextContent('From the runtime');
    expect(getI18n().hasResourceBundle('en-US', 'runtime-only')).toBe(false);
  });

  it('leaves a page that works on this deployment as it is', () => {
    mockDataPlane = {...ready, active: false};
    renderAt(<Page />);

    expect(screen.getByTestId('server')).toHaveTextContent('https://cp.example.com');
    expect(screen.getByTestId('own-client')).toHaveTextContent('false');
    expect(screen.queryByTestId('capabilities')).not.toBeInTheDocument();
  });

  it('shows nothing of the page until the default runtime is known', () => {
    mockDataPlane = {active: true, status: 'loading'};
    renderAt(<Page />);

    expect(screen.getByTestId('loader')).toBeInTheDocument();
    expect(screen.queryByTestId('server')).not.toBeInTheDocument();
  });

  it('says so, and leads to the runtimes, when there is no default runtime', () => {
    mockDataPlane = {active: true, status: 'unavailable'};
    renderAt(<Page />);

    expect(screen.getByText('No default runtime')).toBeInTheDocument();
    expect(screen.getByRole('link', {name: 'Open runtimes'})).toHaveAttribute('href', '/gateways');
  });

  it('says the runtimes could not be read, and reads them again on retry, rather than asking for a default one', async () => {
    const retry = vi.fn();
    mockDataPlane = {active: true, status: 'error', error: new Error('down'), retry};
    renderAt(<Page />);

    expect(screen.queryByText('No default runtime')).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', {name: /refresh/i}));
    expect(retry).toHaveBeenCalled();
  });
});
