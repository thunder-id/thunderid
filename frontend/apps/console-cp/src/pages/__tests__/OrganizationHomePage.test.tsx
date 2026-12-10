// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent, waitFor, within} from '@thunderid/test-utils';
import type {ReactNode} from 'react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import OrganizationHomePage from '../OrganizationHomePage';

const navigate = vi.fn();
// The pipeline's stages; a test may leave only the first.
const pipeline = vi.hoisted(() => ({only: false, fails: false, loading: false}));
const runtimes = vi.hoisted(() => ({single: false}));
const pipelineRefetch = vi.hoisted(() => vi.fn());
const request = vi.fn();
vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => navigate,
}));
vi.mock('@thunderid/react', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/react')>()),
  useThunderID: () => ({http: {request}}),
  User: ({children}: {children: (user: unknown) => ReactNode}) => children({name: 'Jerad Smith'}),
}));
vi.mock('@thunderid/contexts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/contexts')>();
  return {
    ...actual,
    useConfig: () => ({
      ...actual.useConfig(),
      getServerUrl: () => 'https://cp.test',
      config: {...actual.useConfig().config, documentation: {baseUrl: 'https://docs.test/v1/'}},
    }),
  };
});
// The counts are read through the runtime chosen to work on, not the control plane.
vi.mock('../../hooks/useDataPlane', () => ({
  default: () => ({active: false, status: 'ready', gatewayId: 'g1', name: 'dp', serverUrl: 'https://dp.test'}),
}));
const selectProject = vi.fn();
vi.mock('@thunderid/configure-projects', () => ({
  useProjectSelection: () => ({
    projects: [
      {id: 'p-shop', handle: 'shop', displayName: 'Shop'},
      {id: 'p-bill', handle: 'billing', displayName: 'Billing'},
    ],
    selectProject,
  }),
}));
// Runtime management has tests of its own.
vi.mock('../../components/DefaultEndpointsCard', () => ({
  default: () => <div data-testid="default-endpoints-card" />,
}));
vi.mock('../../components/RuntimeManagementCard', () => ({
  default: () => <div data-testid="runtime-management-card" />,
}));

vi.mock('@thunderid/configure-gateways', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/configure-gateways')>();
  return {
    CAPTURE_PARAM: actual.CAPTURE_PARAM,
    gatewayColor: actual.gatewayColor,
    useRuntimeManagement: () => ({disabled: runtimes.single, enabled: !runtimes.single, canRegister: true}),
    useVersions: () => ({
      data: [
        {version: 'h3', number: 3, createdAt: '2026-12-10T10:00:00Z', createdBy: {id: 'u1', name: 'admin'}},
        {version: 'h2', number: 2, createdAt: '2026-12-09T10:00:00Z'},
      ],
    }),
    formatTimestamp: actual.formatTimestamp,
    versionLabel: actual.versionLabel,
    usePipeline: () => {
      const stages = [
        {
          name: 'Development',
          adminConsoleUrl: 'https://dev.auth.test/console',
          gateway: {id: 'gw-dev', name: 'dev', baseUrl: 'https://dev.auth.test'},
        },
        {
          name: 'Production',
          adminConsoleUrl: 'https://auth.test/console',
          gateway: {id: 'gw-prod', name: 'prod', baseUrl: 'https://auth.test'},
        },
      ];
      if (pipeline.loading) return {isLoading: true, refetch: pipelineRefetch};
      if (pipeline.fails) return {isLoading: false, isError: true, error: new Error('down'), refetch: pipelineRefetch};
      return {isLoading: false, data: {stages: pipeline.only ? stages.slice(0, 1) : stages}};
    },
    useProjects: () => ({
      isLoading: false,
      isSuccess: true,
      data: [
        {id: 'p-shop', displayName: 'Shop'},
        {id: 'p-bill', displayName: 'Billing'},
      ],
    }),
  };
});

const totals: Record<string, number> = {
  '/applications?projectId=p-shop': 2,
  '/agents?projectId=p-shop': 1,
  '/applications?projectId=p-bill': 0,
  '/agents?projectId=p-bill': 0,
};

describe('OrganizationHomePage', () => {
  beforeEach(() => {
    navigate.mockReset();
    runtimes.single = false;
    selectProject.mockReset();
    request.mockImplementation((call: {url: string}) => {
      const path = Object.keys(totals).find((entry) =>
        call.url.includes(`${entry}${entry.includes('?') ? '&' : '?'}limit=1`),
      );
      return Promise.resolve({data: {totalResults: path ? totals[path] : 0}});
    });
  });

  it('greets the administrator and shows the default runtime endpoints, with no map of how configuration moves', () => {
    render(<OrganizationHomePage />);

    expect(screen.getByText('Hello, Jerad')).toBeInTheDocument();
    expect(screen.getByTestId('default-endpoints-card')).toBeInTheDocument();
    expect(screen.queryByTestId('organization-how-it-works')).not.toBeInTheDocument();
  });

  it('lists the projects with their applications and agents, and opens one', async () => {
    render(<OrganizationHomePage />);

    await waitFor(() =>
      expect(request).toHaveBeenCalledWith(
        expect.objectContaining({url: 'https://dp.test/applications?projectId=p-shop&limit=1&offset=0'}),
      ),
    );
    expect(
      request.mock.calls.every((args: unknown[]) => !String((args[0] as {url: string}).url).includes('cp.test')),
    ).toBe(true);

    expect(screen.getByText('Projects · 2')).toBeInTheDocument();
    const shop = screen.getByTestId('organization-project-p-shop');
    await waitFor(() => expect(shop).toHaveTextContent('2 applications · 1 agent'));
    await waitFor(() =>
      expect(screen.getByTestId('organization-project-p-bill')).toHaveTextContent('No applications · No agents'),
    );
    await userEvent.click(shop);

    expect(selectProject).toHaveBeenCalledWith('shop');
  });

  it('lists the latest versions, and offers versions and runtimes only where several runtimes are allowed', () => {
    render(<OrganizationHomePage />);

    expect(screen.getByTestId('organization-activity-h3')).toHaveTextContent('Version v3 created');
    expect(screen.getByTestId('organization-action-create-version')).toBeInTheDocument();
    expect(screen.getByTestId('organization-action-register-runtime')).toBeInTheDocument();
  });

  it('offers no versions, activity or runtime actions where only one runtime is allowed', () => {
    runtimes.single = true;
    render(<OrganizationHomePage />);

    expect(screen.queryByTestId('organization-versions')).not.toBeInTheDocument();
    expect(screen.queryByTestId('organization-activity')).not.toBeInTheDocument();
    expect(screen.queryByTestId('organization-action-create-version')).not.toBeInTheDocument();
    expect(screen.queryByTestId('organization-action-deploy')).not.toBeInTheDocument();
    expect(screen.getByTestId('organization-action-new-application')).toBeInTheDocument();
  });

  it('counts the applications and agents across the projects', async () => {
    render(<OrganizationHomePage />);

    await waitFor(() => expect(screen.getByTestId('organization-applications')).toHaveTextContent('2Applications'));
    expect(screen.getByTestId('organization-agents')).toHaveTextContent('1Agents');
    expect(screen.getByTestId('organization-project-count')).toHaveTextContent('2Projects');
    expect(screen.getByTestId('organization-versions')).toHaveTextContent('2Versions captured');
    expect(screen.queryByText('Explore more')).not.toBeInTheDocument();
  });

  it('asks which project a new application goes in, then opens its creation in that project', async () => {
    render(<OrganizationHomePage />);

    await userEvent.click(screen.getByTestId('organization-action-new-application'));
    const picker = await screen.findByTestId('project-picker');
    await userEvent.click(within(picker).getByTestId('project-picker-p-bill'));
    await userEvent.click(screen.getByTestId('project-picker-continue'));

    expect(selectProject).toHaveBeenCalledWith('billing', '/applications/types');
  });

  it('opens a new agent in the chosen project', async () => {
    render(<OrganizationHomePage />);

    await userEvent.click(screen.getByTestId('organization-action-new-agent'));
    await userEvent.click(screen.getByTestId('project-picker-continue'));

    expect(selectProject).toHaveBeenCalledWith('shop', '/agents/create');
  });

  it('offers no administrators section, and reads no administrator count', async () => {
    render(<OrganizationHomePage />);

    await screen.findByTestId('organization-projects');
    expect(screen.queryByTestId('organization-administrators')).not.toBeInTheDocument();
    expect(screen.queryByText('Invite administrator')).not.toBeInTheDocument();
    expect(screen.queryByText('Manage administrators')).not.toBeInTheDocument();
    expect(
      request.mock.calls.some((args: unknown[]) => String((args[0] as {url: string}).url).includes('/users')),
    ).toBe(false);
  });
});
