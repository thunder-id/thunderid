// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent, waitFor, within} from '@thunderid/test-utils';
import type {ReactNode} from 'react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import OrganizationHomePage from '../OrganizationHomePage';

const navigate = vi.fn();
// The pipeline's stages; a test may leave only the first.
const pipeline = vi.hoisted(() => ({only: false, fails: false, loading: false}));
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
vi.mock('@thunderid/configure-gateways', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@thunderid/configure-gateways')>();
  return {
    gatewayColor: actual.gatewayColor,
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
    selectProject.mockReset();
    request.mockImplementation((call: {url: string}) => {
      const path = Object.keys(totals).find((entry) =>
        call.url.includes(`${entry}${entry.includes('?') ? '&' : '?'}limit=1`),
      );
      return Promise.resolve({data: {totalResults: path ? totals[path] : 0}});
    });
  });

  it('greets the administrator, and leaves how configuration moves to the gateway deployments page', () => {
    render(<OrganizationHomePage />);

    expect(screen.getByText('Hello, Jerad')).toBeInTheDocument();
    expect(screen.queryByTestId('organization-how-it-works')).not.toBeInTheDocument();
    // The tiles lead the page, without a heading of their own.
    expect(screen.queryByRole('heading', {name: 'Applications and agents'})).not.toBeInTheDocument();
    // Nothing is waiting, so no deploy is offered.
    expect(screen.queryByTestId('organization-pending')).not.toBeInTheDocument();
  });

  it('lists the projects with their applications and agents, and opens one', async () => {
    render(<OrganizationHomePage />);

    expect(screen.getByText('Projects · 2')).toBeInTheDocument();
    const shop = screen.getByTestId('organization-project-p-shop');
    await waitFor(() => expect(shop).toHaveTextContent('2 applications · 1 agent'));
    await waitFor(() =>
      expect(screen.getByTestId('organization-project-p-bill')).toHaveTextContent('No applications · No agents'),
    );
    await userEvent.click(shop);

    expect(selectProject).toHaveBeenCalledWith('shop');
  });

  it('counts the applications and agents across the projects', async () => {
    render(<OrganizationHomePage />);

    await waitFor(() => expect(screen.getByTestId('organization-applications')).toHaveTextContent('2applications'));
    expect(screen.getByTestId('organization-applications')).toHaveTextContent('Across 1 project');
    expect(screen.getByTestId('organization-agents')).toHaveTextContent('1agents');
    expect(screen.queryByText('Explore more')).not.toBeInTheDocument();
  });

  it('asks which project a new application goes in, then opens its creation in that project', async () => {
    render(<OrganizationHomePage />);

    await userEvent.click(
      within(screen.getByTestId('organization-applications')).getByRole('button', {name: 'New application'}),
    );
    const picker = await screen.findByTestId('project-picker');
    await userEvent.click(within(picker).getByTestId('project-picker-p-bill'));
    await userEvent.click(screen.getByTestId('project-picker-continue'));

    expect(selectProject).toHaveBeenCalledWith('billing', '/applications/types');
  });

  it('opens a new agent in the chosen project', async () => {
    render(<OrganizationHomePage />);

    await userEvent.click(within(screen.getByTestId('organization-agents')).getByRole('button', {name: 'New agent'}));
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
