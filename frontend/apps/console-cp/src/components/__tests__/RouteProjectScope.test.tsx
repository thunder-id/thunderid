// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {render, screen} from '@testing-library/react';
import {PROJECT_HANDLE_PARAM} from '@thunderid/configure-projects';
import {useRoutes} from '@thunderid/contexts';
import type {ReactNode} from 'react';
import {MemoryRouter, Route, Routes} from 'react-router';
import {describe, expect, it, vi} from 'vitest';
import {ROUTE_SEGMENTS, type RouteConfig} from '../../configs/RouteConfig';
import RouteProjectScope from '../RouteProjectScope';

// The project's pages are mounted where the app mounts them.
const PROJECT_ROUTE = `/${ROUTE_SEGMENTS.project}/:${PROJECT_HANDLE_PARAM}`;

const scope = vi.hoisted(() => ({projectsRequired: true, managedTypes: ['app'] as string[]}));

vi.mock('@thunderid/configure-projects', () => ({
  PROJECT_HANDLE_PARAM: 'projectHandle',
  SelectedProjectScope: ({children}: {children: ReactNode}) => <div data-testid="scope">{children}</div>,
  useProjectSelection: () => ({selectedProject: {id: 'p-shop', handle: 'shop', managedTypes: scope.managedTypes}}),
}));

vi.mock('@thunderid/contexts', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@thunderid/contexts')>()),
  useCapabilitiesContext: () => ({projectsRequired: scope.projectsRequired}),
}));

function Links(): ReactNode {
  const routes = useRoutes<RouteConfig>();
  return (
    <>
      <span data-testid="applications">{routes.applications.list()}</span>
      <span data-testid="connections">{routes.connections.list()}</span>
    </>
  );
}

describe('RouteProjectScope', () => {
  it("scopes the pages to the project the route names, and keeps the project's pages under its path", () => {
    render(
      <MemoryRouter initialEntries={['/project/shop/applications']}>
        <Routes>
          <Route path={PROJECT_ROUTE} element={<RouteProjectScope />}>
            <Route path="applications" element={<Links />} />
          </Route>
        </Routes>
      </MemoryRouter>,
    );

    expect(screen.getByTestId('scope')).toBeInTheDocument();
    expect(screen.getByTestId('applications')).toHaveTextContent('/project/shop/applications');
    expect(screen.getByTestId('connections')).toHaveTextContent('/connections');
  });

  it.each([
    ['projects are optional and the project does not manage the type', false, ['role'], 'home'],
    ['projects are optional and the project manages the type', false, ['app'], 'page'],
    ['projects are required', true, [], 'page'],
  ])('leads a page to the project home only when %s', (_, projectsRequired, managedTypes, shown) => {
    scope.projectsRequired = projectsRequired;
    scope.managedTypes = managedTypes;
    render(
      <MemoryRouter initialEntries={['/project/shop/applications']}>
        <Routes>
          <Route path={PROJECT_ROUTE} element={<RouteProjectScope />}>
            <Route index element={<span>home</span>} />
            <Route path="applications" element={<span>page</span>} />
          </Route>
        </Routes>
      </MemoryRouter>,
    );

    expect(screen.getByText(shown)).toBeInTheDocument();
  });

  it.each([['/project/shop/Applications'], ['/project/shop/%61pplications']])(
    'leads %s to the project home, as the router matches it to the applications page',
    (path) => {
      scope.projectsRequired = false;
      scope.managedTypes = ['role'];
      render(
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path={PROJECT_ROUTE} element={<RouteProjectScope />}>
              <Route index element={<span>home</span>} />
              <Route path="applications" element={<span>page</span>} />
            </Route>
          </Routes>
        </MemoryRouter>,
      );

      expect(screen.getByText('home')).toBeInTheDocument();
    },
  );
});
