// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen, userEvent, waitFor} from '@thunderid/test-utils';
import {describe, it, expect, beforeEach, vi} from 'vitest';
import useProjectScope from '../../contexts/ProjectScope/useProjectScope';
import type {Project} from '../../models/project';
import SelectedProjectScope from '../SelectedProjectScope';

const mockUseGetProjects =
  vi.fn<() => {data?: {projects: Project[]}; isLoading?: boolean; error?: Error | null; refetch?: () => void}>();
const mockNavigate = vi.fn();
let mockParams: Record<string, string> = {};
const capabilities = vi.hoisted(() => ({canUpdate: true, projectsRequired: false}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({
    can: (resource: string, action: string) =>
      !(resource === 'project' && action === 'update') || capabilities.canUpdate,
    isLoading: false,
    projectsRequired: capabilities.projectsRequired,
  }),
}));

vi.mock('../../api/useGetProjects', () => ({
  default: () => ({refetch: vi.fn(), error: null, isLoading: false, ...mockUseGetProjects()}),
}));

// The dialog reads the project afresh; here it finds the project as the list has it.
vi.mock('../../api/useGetProject', () => ({
  default: (id: string) => ({
    data: (mockUseGetProjects() as {data?: {projects: {id: string}[]}}).data?.projects.find(
      (project) => project.id === id,
    ),
    error: null,
    refetch: vi.fn(),
  }),
}));

vi.mock('../../api/useUpdateProject', () => ({
  default: () => ({mutate: vi.fn(), reset: vi.fn(), isPending: false}),
}));

vi.mock('react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('react-router')>()),
  useNavigate: () => mockNavigate,
  useParams: () => mockParams,
  Navigate: ({to}: {to: string}) => <div data-testid="redirect">{to}</div>,
}));

const shop: Project = {
  id: 'p1',
  handle: 'shop',
  displayName: 'Shop',
  createdAt: '2026-10-01T00:00:00Z',
};

function ScopedPage() {
  const {projectId} = useProjectScope();
  return <div data-testid="page">{projectId ?? 'none'}</div>;
}

function ManageTypesPage() {
  const {onManageTypes} = useProjectScope();
  return onManageTypes ? (
    <button type="button" onClick={onManageTypes}>
      Manage types
    </button>
  ) : (
    <div data-testid="no-manage" />
  );
}

const renderScope = () =>
  render(
    <SelectedProjectScope>
      <ScopedPage />
    </SelectedProjectScope>,
  );

describe('SelectedProjectScope', () => {
  beforeEach(() => {
    mockUseGetProjects.mockReset();
    mockNavigate.mockReset();
    mockParams = {projectHandle: 'shop'};
    capabilities.canUpdate = true;
    capabilities.projectsRequired = false;
  });

  it('scopes the page to the project the route names', () => {
    mockUseGetProjects.mockReturnValue({data: {projects: [shop]}});

    renderScope();

    expect(screen.getByTestId('page')).toHaveTextContent('p1');
  });

  it('holds the page back while the projects are loading', () => {
    mockUseGetProjects.mockReturnValue({data: undefined, isLoading: true});

    renderScope();

    expect(screen.queryByTestId('page')).not.toBeInTheDocument();
  });

  it('shows the error instead of the page when the projects cannot be read', () => {
    mockUseGetProjects.mockReturnValue({data: undefined, error: new Error('Forbidden')});

    renderScope();

    expect(screen.queryByTestId('page')).not.toBeInTheDocument();
    expect(screen.getByRole('alert')).toBeInTheDocument();
  });

  it('lets the user leave the project for the projects page when the projects cannot be read', async () => {
    mockUseGetProjects.mockReturnValue({data: undefined, error: new Error('Forbidden')});

    const user = userEvent.setup();
    renderScope();
    await user.click(screen.getByRole('button', {name: 'Clear project selection'}));

    expect(mockNavigate).toHaveBeenCalledWith('/projects');
  });

  it('leads to the projects page when no project has the handle', () => {
    mockParams = {projectHandle: 'removed'};
    mockUseGetProjects.mockReturnValue({data: {projects: [shop]}});

    renderScope();

    expect(screen.queryByTestId('page')).not.toBeInTheDocument();
    expect(screen.getByTestId('redirect')).toHaveTextContent('/projects');
  });

  it('does not scope or wait on a page outside every project', () => {
    mockParams = {};
    mockUseGetProjects.mockReturnValue({data: undefined, isLoading: true});

    renderScope();

    expect(screen.getByTestId('page')).toHaveTextContent('none');
  });

  it('lets the page open the dialog that changes what the project manages', async () => {
    mockUseGetProjects.mockReturnValue({data: {projects: [{...shop, managedTypes: ['app']}]}});

    const user = userEvent.setup();
    render(
      <SelectedProjectScope>
        <ManageTypesPage />
      </SelectedProjectScope>,
    );
    await user.click(screen.getByRole('button', {name: 'Manage types'}));

    expect(screen.getByRole('dialog')).toBeInTheDocument();
  });

  it('offers to change what a project with the handle default manages, as no project is reserved', () => {
    mockParams = {projectHandle: 'default'};
    mockUseGetProjects.mockReturnValue({data: {projects: [{...shop, handle: 'default'}]}});

    render(
      <SelectedProjectScope>
        <ManageTypesPage />
      </SelectedProjectScope>,
    );

    expect(screen.getByRole('button', {name: 'Manage types'})).toBeInTheDocument();
  });

  it('closes the dialog when another project opens, and does not open it again on return', async () => {
    const other = {...shop, id: 'p2', handle: 'other'};
    mockUseGetProjects.mockReturnValue({data: {projects: [shop, other]}});

    const user = userEvent.setup();
    const page = () => (
      <SelectedProjectScope>
        <ManageTypesPage />
      </SelectedProjectScope>
    );
    const {rerender} = render(page());
    await user.click(screen.getByRole('button', {name: 'Manage types'}));
    expect(screen.getByRole('dialog')).toBeInTheDocument();

    mockParams = {projectHandle: 'other'};
    rerender(page());
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

    mockParams = {projectHandle: 'shop'};
    rerender(page());
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });

  it.each([
    ['the admin cannot update projects', {canUpdate: false, projectsRequired: false}],
    ['projects are required', {canUpdate: true, projectsRequired: true}],
  ])('does not offer to change what the project manages when %s', (_, state) => {
    Object.assign(capabilities, state);
    mockUseGetProjects.mockReturnValue({data: {projects: [shop]}});

    render(
      <SelectedProjectScope>
        <ManageTypesPage />
      </SelectedProjectScope>,
    );

    expect(screen.getByTestId('no-manage')).toBeInTheDocument();
  });
});
