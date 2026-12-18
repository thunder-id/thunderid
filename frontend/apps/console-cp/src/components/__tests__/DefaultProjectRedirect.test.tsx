// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import {PROJECT_HANDLE_PARAM} from '@thunderid/configure-projects';
import {MemoryRouter, Route, Routes, useParams} from 'react-router';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import RouteConfig, {ROUTE_SEGMENTS} from '../../configs/RouteConfig';
import DefaultProjectRedirect from '../DefaultProjectRedirect';

const selection = vi.hoisted(() => ({
  projects: [] as {id: string; handle: string; displayName: string}[],
  isLoading: false,
  error: null as Error | null,
  refetch: vi.fn(),
}));

const capabilities = vi.hoisted(() => ({projectsRequired: true, isLoading: false, error: null as Error | null}));

vi.mock('@thunderid/configure-projects', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/configure-projects')>()),
  useProjectSelection: () => selection,
}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => capabilities,
}));

vi.mock('@thunderid/components', () => ({
  PageLoadingAnimation: () => <div data-testid="loading" />,
  CapabilitiesErrorNotice: () => <div>capabilities failed</div>,
  QueryErrorNotice: ({onRetry}: {onRetry: () => void}) => (
    <button type="button" onClick={onRetry}>
      projects failed
    </button>
  ),
}));

function ProjectHome() {
  return <div>project home {useParams()[PROJECT_HANDLE_PARAM]}</div>;
}

function renderAtRoot(): void {
  render(
    <MemoryRouter initialEntries={['/']}>
      <Routes>
        <Route path="/" element={<DefaultProjectRedirect />} />
        <Route path={RouteConfig.home.list()} element={<div>organization overview</div>} />
        <Route path={`/${ROUTE_SEGMENTS.project}/:${PROJECT_HANDLE_PARAM}`} element={<ProjectHome />} />
      </Routes>
    </MemoryRouter>,
  );
}

describe('DefaultProjectRedirect', () => {
  beforeEach(() => {
    selection.projects = [
      {id: 'p-shop', handle: 'shop', displayName: 'Shop'},
      {id: 'p-default', handle: 'default', displayName: 'Default'},
    ];
    selection.isLoading = false;
    selection.error = null;
    capabilities.projectsRequired = true;
    capabilities.isLoading = false;
    capabilities.error = null;
  });

  it('waits until it is known whether projects are required', () => {
    capabilities.isLoading = true;
    renderAtRoot();
    expect(screen.getByTestId('loading')).toBeInTheDocument();
  });

  it('opens the organization overview when projects are optional', () => {
    capabilities.projectsRequired = false;
    selection.isLoading = true;
    renderAtRoot();
    expect(screen.getByText('organization overview')).toBeInTheDocument();
  });

  it('waits while the projects are read', () => {
    selection.isLoading = true;
    renderAtRoot();
    expect(screen.getByTestId('loading')).toBeInTheDocument();
  });

  it("opens the default project's home", () => {
    renderAtRoot();
    expect(screen.getByText('project home default')).toBeInTheDocument();
  });

  it('opens the organization overview when there is no default project', () => {
    selection.projects = [{id: 'p-shop', handle: 'shop', displayName: 'Shop'}];
    renderAtRoot();
    expect(screen.getByText('organization overview')).toBeInTheDocument();
  });

  it('says the projects could not be read, with a retry, rather than opening the organization overview', () => {
    selection.projects = [];
    selection.error = new Error('down');
    renderAtRoot();
    screen.getByRole('button', {name: 'projects failed'}).click();
    expect(selection.refetch).toHaveBeenCalled();
    expect(screen.queryByText('organization overview')).not.toBeInTheDocument();
  });

  it('opens the organization overview when projects are optional, even if the projects cannot be read', () => {
    capabilities.projectsRequired = false;
    selection.error = new Error('down');
    renderAtRoot();
    expect(screen.getByText('organization overview')).toBeInTheDocument();
  });

  it('says the capabilities could not be read, rather than taking projects to be optional', () => {
    capabilities.projectsRequired = false;
    capabilities.error = new Error('down');
    renderAtRoot();
    expect(screen.getByText('capabilities failed')).toBeInTheDocument();
    expect(screen.queryByText('organization overview')).not.toBeInTheDocument();
  });
});
