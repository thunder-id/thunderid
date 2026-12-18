// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {renderHook} from '@testing-library/react';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import useProjectLevel, {PROJECT_LEVEL} from '../useProjectLevel';

interface Project {
  id: string;
  handle: string;
  displayName: string;
  description?: string;
}

const core: Project = {id: 'p-core', handle: 'core', displayName: 'Core', description: 'The core services'};
const sandbox: Project = {id: 'p-sandbox', handle: 'sandbox', displayName: 'Sandbox'};

const mocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  refetch: vi.fn(),
  selectProject: vi.fn(),
  pathname: '/home',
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

describe('useProjectLevel', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.pathname = '/home';
    mocks.canCreate = true;
    mocks.selection = {projects: [core, sandbox], selectedProject: core, isLoading: false, error: null};
  });

  it('lists the projects by handle, with the selected one', () => {
    const {level} = renderHook(() => useProjectLevel()).result.current;

    expect(level).toMatchObject({
      id: PROJECT_LEVEL,
      label: 'Project',
      pluralLabel: 'Projects',
      items: [
        {id: 'core', name: 'Core', description: 'The core services'},
        {id: 'sandbox', name: 'Sandbox', description: undefined},
      ],
      selectedId: 'core',
      loading: false,
      error: undefined,
      createAction: undefined,
    });
    expect(level.icon).toBeDefined();
  });

  it('selects nothing without a selected project, and offers no create action without the capability', () => {
    mocks.selection = {projects: [core], selectedProject: undefined, isLoading: true, error: null};
    mocks.canCreate = false;

    const {level, onCreate} = renderHook(() => useProjectLevel()).result.current;

    expect(level.selectedId).toBeNull();
    expect(level.loading).toBe(true);
    expect(level.createAction).toBe(false);
    expect(onCreate).toBeUndefined();
  });

  it('keeps the section when switching to another project', () => {
    mocks.pathname = '/project/core/applications/app-1';

    renderHook(() => useProjectLevel()).result.current.onSelect?.({id: 'sandbox', name: 'Sandbox'});

    expect(mocks.selectProject).toHaveBeenCalledWith('sandbox', '/applications');
  });

  it('opens the other project on its overview from outside a project', () => {
    mocks.selection = {projects: [core, sandbox], selectedProject: undefined, isLoading: false, error: null};

    renderHook(() => useProjectLevel()).result.current.onSelect?.({id: 'sandbox', name: 'Sandbox'});

    expect(mocks.selectProject).toHaveBeenCalledWith('sandbox');
  });

  it('navigates to the project home, the create page and the list', () => {
    const {onNavigate, onCreate, onManage} = renderHook(() => useProjectLevel()).result.current;

    onNavigate?.({id: 'sandbox', name: 'Sandbox'});
    onCreate?.();
    onManage?.();

    expect(mocks.selectProject).toHaveBeenCalledWith('sandbox');
    expect(mocks.navigate).toHaveBeenCalledWith('/projects/create');
    expect(mocks.navigate).toHaveBeenCalledWith('/projects');
  });

  it('reports a failed read and reads the projects again when opened', () => {
    mocks.selection = {projects: [], selectedProject: undefined, isLoading: false, error: new Error('boom')};

    const {level, onOpen} = renderHook(() => useProjectLevel()).result.current;

    expect(level.error).toBe('Could not load the projects.');
    onOpen?.();
    expect(mocks.refetch).toHaveBeenCalledTimes(1);
  });
});
