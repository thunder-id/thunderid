// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {RoutesProvider} from '@thunderid/contexts';
import {render, screen, userEvent} from '@thunderid/test-utils';
import {afterEach, beforeEach, describe, expect, it, vi} from 'vitest';
import {projectRouteConfig} from '../../configs/RouteConfig';
import ProjectHomePage from '../ProjectHomePage';

const navigate = vi.fn();
const runtimes = vi.hoisted(() => ({single: false}));
vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => navigate,
}));

/** The home as the project's route renders it: every link it makes stays in the project. */
function renderInShop(): void {
  render(
    <RoutesProvider paths={projectRouteConfig('shop')}>
      <ProjectHomePage />
    </RoutesProvider>,
  );
}

const scope = vi.hoisted(() => ({projectsRequired: true, managedTypes: [] as string[]}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({projectsRequired: scope.projectsRequired}),
}));

vi.mock('@thunderid/configure-projects', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-projects')>()),
  useProjectSelection: () => ({
    selectedProject: {id: 'p-shop', handle: 'shop', displayName: 'Shop', managedTypes: scope.managedTypes},
  }),
}));

vi.mock('@thunderid/configure-gateways', () => ({
  useRuntimeManagement: () => ({
    enabled: !runtimes.single,
    runtimes: [
      {id: 'g1', name: 'dp', isDefault: true},
      {id: 'g2', name: 'staging'},
    ],
  }),
  useVersions: () => ({data: [{version: 'h3', number: 3}]}),
  versionLabel: (hash: string | undefined, ordinal?: number) => (ordinal === undefined ? (hash ?? '') : `v${ordinal}`),
}));

vi.mock('../../hooks/useProjectCounts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../hooks/useProjectCounts')>()),
  useCount: (path: string | undefined) => (path?.startsWith('/applications') ? 3 : path ? 1 : undefined),
}));

describe('ProjectHomePage', () => {
  beforeEach(() => {
    navigate.mockReset();
    runtimes.single = false;
  });

  it('names the project and counts what it holds', () => {
    renderInShop();

    expect(screen.getByRole('heading', {level: 1})).toHaveTextContent('Shop');
    expect(screen.getByTestId('project-applications')).toHaveTextContent('3');
    expect(screen.getByTestId('project-agents')).toHaveTextContent('1');
    expect(screen.getByTestId('project-users')).toHaveTextContent('1');
  });

  it('offers every kind of resource, each with what it is for', () => {
    renderInShop();

    const onboard = screen.getByTestId('project-onboard');
    expect(onboard.querySelectorAll('[data-testid^="project-onboard-"]')).toHaveLength(8);
    expect(screen.getByText('Web application')).toBeInTheDocument();
    expect(screen.getByText('Sign users in with OpenID Connect')).toBeInTheDocument();
  });

  it("opens a kind's setup inside the project", async () => {
    renderInShop();

    await userEvent.click(screen.getByText('Web application'));

    expect(navigate).toHaveBeenCalledWith('/project/shop/applications/types?type=FULL_STACK');
  });

  it("links to the project's pipeline where runtimes may be added", () => {
    renderInShop();

    expect(screen.getByTestId('project-pipeline')).toBeInTheDocument();
    expect(screen.getByTestId('project-stage-source')).toHaveTextContent('dp');
    expect(screen.getByTestId('project-stage-version')).toHaveTextContent('v3');
    expect(screen.getByTestId('project-stage-g2')).toHaveTextContent('staging');
  });

  it('shows nothing of the pipeline where only one runtime is allowed', () => {
    runtimes.single = true;
    renderInShop();

    expect(screen.queryByTestId('project-pipeline')).not.toBeInTheDocument();
  });

  describe('where projects are optional', () => {
    afterEach(() => {
      scope.projectsRequired = true;
      scope.managedTypes = [];
    });

    it('offers only the kinds of resource the project manages', () => {
      scope.projectsRequired = false;
      scope.managedTypes = ['agent', 'role'];
      renderInShop();

      expect(screen.getByText('AI agent')).toBeInTheDocument();
      expect(screen.queryByText('Web application')).not.toBeInTheDocument();
      expect(screen.queryByText('Workforce SSO')).not.toBeInTheDocument();
    });

    it('offers nothing to set up when the project manages none of the kinds', () => {
      scope.projectsRequired = false;
      scope.managedTypes = ['role'];
      renderInShop();

      expect(screen.queryByTestId('project-onboard')).not.toBeInTheDocument();
    });
  });
});
