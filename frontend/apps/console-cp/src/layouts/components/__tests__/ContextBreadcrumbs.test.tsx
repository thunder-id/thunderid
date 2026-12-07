// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent, waitFor} from '@thunderid/test-utils';
import {Header, readHeaderBreadcrumbsState} from '@wso2/oxygen-ui';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import ContextBreadcrumbs from '../ContextBreadcrumbs';

interface Project {
  id: string;
  handle: string;
  displayName: string;
  description?: string;
}

const core: Project = {id: 'p-core', handle: 'core', displayName: 'Core'};
const sandbox: Project = {id: 'p-sandbox', handle: 'sandbox', displayName: 'Sandbox'};

const mocks = vi.hoisted(() => ({
  organization: {id: 'ou-local', name: 'Local Org', handle: 'local'} as
    | {id: string; name: string; handle: string}
    | undefined,
  organizationLoading: false,
  navigate: vi.fn(),
  refetch: vi.fn(),
  pathname: '/home',
  selectProject: vi.fn(),
  canCreate: true,
  selection: {projects: [], selectedProject: undefined, isLoading: false, error: null} as {
    projects: {id: string; handle: string; displayName: string; description?: string}[];
    selectedProject?: {id: string; handle: string; displayName: string};
    isLoading: boolean;
    error: Error | null;
  },
}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({
    can: (resource: string, action?: string) => !(resource === 'project' && action === 'create') || mocks.canCreate,
    isLoading: false,
    error: null,
  }),
}));

vi.mock('@thunderid/configure-projects', () => ({
  useProjectRoutes: () => ({
    applications: {list: () => '/applications'},
    projects: {
      list: () => '/projects',
      create: () => '/projects/create',
      home: (handle: string, path = '') => `/project/${handle}${path}`,
    },
  }),
  useProjectSelection: () => ({...mocks.selection, selectProject: mocks.selectProject, refetch: mocks.refetch}),
}));

vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => mocks.navigate,
  useLocation: () => ({pathname: mocks.pathname, search: '', hash: '', state: null, key: 'default'}),
}));

vi.mock('../useCurrentOrganization', () => ({
  default: () => ({organization: mocks.organization, isLoading: mocks.organizationLoading}),
}));

function select(selectedProject?: Project, projects: Project[] = [core, sandbox]): void {
  mocks.selection = {projects, selectedProject, isLoading: false, error: null};
}

function renderTrail(showProject = true): ReturnType<typeof render> {
  return render(
    <Header>
      <ContextBreadcrumbs showProject={showProject} />
    </Header>,
  );
}

const caret = (level: 'organization' | 'project'): HTMLElement =>
  screen.getByRole('button', {name: `Switch ${level}`, hidden: true});

const menuItem = (name: string): HTMLElement =>
  screen.getByRole('menuitemradio', {name: new RegExp(name), hidden: true});

describe('ContextBreadcrumbs', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.organization = {id: 'ou-local', name: 'Local Org', handle: 'local'};
    mocks.organizationLoading = false;
    mocks.pathname = '/home';
    mocks.canCreate = true;
    select();
    localStorage.clear();
  });

  describe('organization', () => {
    it('shows no organization, as the console only ever works in one', () => {
      select(core);
      renderTrail();

      expect(screen.queryByRole('button', {name: 'Local Org', hidden: true})).not.toBeInTheDocument();
      expect(screen.queryByRole('button', {name: 'Switch organization', hidden: true})).not.toBeInTheDocument();
      expect(screen.getByRole('button', {name: 'Core', hidden: true})).toBeInTheDocument();
    });

    it("calls the organization Home, ahead of the project, and opens the organization's home from it", () => {
      select(core);
      renderTrail();

      const root = screen.getByTestId('breadcrumb-home');
      expect(root).toHaveTextContent('Home');
      expect(root).toHaveAttribute('href', '/home');
      expect(
        root.compareDocumentPosition(screen.getByRole('button', {name: 'Core', hidden: true})) &
          Node.DOCUMENT_POSITION_FOLLOWING,
      ).toBeTruthy();
    });

    it('shows no Home outside a project, where the trail is already at home', () => {
      select(undefined);
      renderTrail();

      expect(screen.queryByTestId('breadcrumb-home')).not.toBeInTheDocument();
    });
  });

  describe('project', () => {
    it('shows the selected project', () => {
      select(core);
      renderTrail();

      expect(screen.getByRole('button', {name: 'Core', hidden: true})).toBeInTheDocument();
    });

    it("shows a project's description in the menu, and nothing for one without", async () => {
      select(core, [{...core, description: 'The core project'}, sandbox]);
      renderTrail();

      await userEvent.click(caret('project'));

      expect(menuItem('Core')).toHaveTextContent('The core project');
      expect(menuItem('Sandbox')).toHaveTextContent(/^Sandbox$/);
    });

    it('keeps the section open when switching to another project', async () => {
      select(core);
      mocks.pathname = '/project/core/applications/app-1';
      renderTrail();

      await userEvent.click(caret('project'));
      await userEvent.click(menuItem('Sandbox'));

      expect(mocks.selectProject).toHaveBeenCalledWith('sandbox', '/applications');
    });

    it("opens the other project's home when switching from the project's home", async () => {
      select(core);
      mocks.pathname = '/project/core';
      renderTrail();

      await userEvent.click(caret('project'));
      await userEvent.click(menuItem('Sandbox'));

      expect(mocks.selectProject).toHaveBeenCalledWith('sandbox', undefined);
    });

    it("opens a project's overview when one is picked from outside a project", async () => {
      renderTrail();

      await userEvent.click(screen.getByRole('button', {name: 'Open project', hidden: true}));
      await userEvent.click(menuItem('Sandbox'));

      expect(mocks.selectProject).toHaveBeenCalledWith('sandbox');
    });

    it("opens the project's home from its name", async () => {
      select(core);
      mocks.pathname = '/project/core/applications';
      renderTrail();

      await userEvent.click(screen.getByRole('button', {name: 'Core', hidden: true}));

      expect(mocks.selectProject).toHaveBeenCalledWith('core');
    });

    it('offers to create a project to an admin who may', async () => {
      select(core);
      renderTrail();

      await userEvent.click(caret('project'));
      await userEvent.click(screen.getByRole('menuitem', {name: 'New project', hidden: true}));

      expect(mocks.navigate).toHaveBeenCalledWith('/projects/create');
    });

    it('offers no new project to an admin who may not create one', async () => {
      mocks.canCreate = false;
      select(core);
      renderTrail();

      await userEvent.click(caret('project'));

      expect(screen.queryByRole('menuitem', {name: 'New project', hidden: true})).not.toBeInTheDocument();
    });

    it('leaves the project for the projects page from Manage projects', async () => {
      select(core);
      renderTrail();

      await userEvent.click(caret('project'));
      await userEvent.click(screen.getByRole('menuitem', {name: /Manage projects/i, hidden: true}));

      expect(mocks.navigate).toHaveBeenCalledWith('/projects');
    });

    it('keeps the trail when the projects cannot be read, and reads them again from its menu', async () => {
      mocks.selection = {projects: [], selectedProject: undefined, isLoading: false, error: new Error('down')};
      renderTrail();

      await userEvent.click(screen.getByRole('button', {name: 'Open project', hidden: true}));

      expect(screen.getByText('Could not load the projects.')).toBeInTheDocument();
      expect(mocks.refetch).toHaveBeenCalled();
    });

    it('renders nothing when there are no projects', () => {
      select(undefined, []);
      renderTrail();

      expect(screen.queryByRole('navigation')).not.toBeInTheDocument();
    });

    it("renders nothing on a gateway's pages", () => {
      select(core);
      renderTrail(false);

      expect(screen.queryByRole('navigation')).not.toBeInTheDocument();
    });
  });

  describe('kept in storage', () => {
    const STORAGE_KEY = 'oxygen-ui:header-breadcrumbs';
    const stored = (): unknown => readHeaderBreadcrumbsState()?.value;
    const store = (value: Record<string, string>): void =>
      localStorage.setItem(STORAGE_KEY, JSON.stringify({version: 1, value, updatedAt: 1}));

    it('keeps the organization and the project the console is in, by their handles', async () => {
      select(core);
      renderTrail();

      await waitFor(() => expect(stored()).toEqual({organization: 'local', project: 'core'}));
    });

    it('keeps the project alone when the token names no organization', async () => {
      mocks.organization = undefined;
      select(core);
      renderTrail();

      await waitFor(() => expect(stored()).toEqual({project: 'core'}));
    });

    it('writes nothing while the projects load', () => {
      mocks.selection = {projects: [], selectedProject: undefined, isLoading: true, error: null};
      store({organization: 'local', project: 'core'});
      renderTrail();

      expect(stored()).toEqual({organization: 'local', project: 'core'});
    });

    it('does not reopen the last project when the console opens on its home, and keeps it for the other consoles', async () => {
      store({organization: 'local', project: 'sandbox'});
      renderTrail();

      await waitFor(() => expect(stored()).toEqual({organization: 'local', project: 'sandbox'}));
      expect(mocks.selectProject).not.toHaveBeenCalled();
    });

    it("drops another organization's project outside a project", async () => {
      store({organization: 'demo', project: 'sandbox'});
      renderTrail();

      await waitFor(() => expect(stored()).toEqual({organization: 'local'}));
    });

    it('drops the stored project when the organization has no projects left', async () => {
      select(undefined, []);
      store({organization: 'local', project: 'sandbox'});
      renderTrail();

      await waitFor(() => expect(stored()).toEqual({organization: 'local'}));
      expect(screen.queryByRole('navigation')).not.toBeInTheDocument();
    });

    it('keeps the stored project when the projects cannot be read', () => {
      mocks.selection = {projects: [], selectedProject: undefined, isLoading: false, error: new Error('down')};
      store({organization: 'local', project: 'sandbox'});
      renderTrail();

      expect(stored()).toEqual({organization: 'local', project: 'sandbox'});
    });

    it('writes nothing while the organization is looked up', () => {
      mocks.organization = undefined;
      mocks.organizationLoading = true;
      select(undefined);
      store({organization: 'demo', project: 'sandbox'});
      renderTrail();

      expect(stored()).toEqual({organization: 'demo', project: 'sandbox'});
    });

    it('drops a project that no longer exists outside a project', async () => {
      store({organization: 'local', project: 'legacy'});
      renderTrail();

      await waitFor(() => expect(stored()).toEqual({organization: 'local'}));
    });
  });
});
