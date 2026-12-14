// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {PROJECT_HANDLE_PARAM, SelectedProjectScope, useProjectSelection} from '@thunderid/configure-projects';
import {RoutesProvider, useCapabilitiesContext} from '@thunderid/contexts';
import {useMemo, type JSX} from 'react';
import {Navigate, Outlet, useLocation, useParams} from 'react-router';
import RouteConfig, {PROJECT_DOMAIN_TYPES, ROUTE_SEGMENTS, projectRouteConfig} from '../configs/RouteConfig';

/**
 * The resource type each project page works with, by the first segment of its path in the project. The router
 * matches paths whatever their case, so the segments are kept in lower case.
 */
const TYPE_BY_SEGMENT: Record<string, string> = Object.fromEntries(
  Object.entries(PROJECT_DOMAIN_TYPES).map(([domain, type]) => [
    ROUTE_SEGMENTS[domain as keyof typeof PROJECT_DOMAIN_TYPES].toLowerCase(),
    type,
  ]),
);

/** A path segment as the router reads it. A segment that is not valid encoding is kept as it is. */
function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment);
  } catch {
    return segment;
  }
}

/**
 * Where projects are optional, a project holds only the types it manages, so a page of any other type
 * leads to the project's home rather than offering what the project refuses.
 */
function ManagedTypePages({handle}: {handle: string}): JSX.Element {
  const {pathname} = useLocation();
  const {projectsRequired} = useCapabilitiesContext();
  const {selectedProject} = useProjectSelection();
  const home = RouteConfig.projects.home(handle);
  // The segment after `/project/<handle>`, decoded as the router decodes it to match a route.
  const segment = decodeSegment(pathname.split('/')[3] ?? '').toLowerCase();
  const type = TYPE_BY_SEGMENT[segment];
  if (
    !projectsRequired &&
    selectedProject &&
    type &&
    !selectedProject.managedTypes.some((managed) => managed === type)
  ) {
    return <Navigate to={home} replace />;
  }
  return <Outlet />;
}

/**
 * The pages of the project the route names: they work in that project, and every page they link to
 * that works in a project stays under the project's path.
 */
export default function RouteProjectScope(): JSX.Element {
  const handle = useParams()[PROJECT_HANDLE_PARAM] ?? '';
  const {projectsRequired} = useCapabilitiesContext();
  const {selectedProject} = useProjectSelection();
  // Where projects are optional, the pages of a type the project does not manage stay at the organization level.
  const managedTypes = projectsRequired ? undefined : selectedProject?.managedTypes;
  const paths = useMemo(() => projectRouteConfig(handle, managedTypes), [handle, managedTypes]);
  return (
    <RoutesProvider paths={paths}>
      <SelectedProjectScope>
        <ManagedTypePages handle={handle} />
      </SelectedProjectScope>
    </RoutesProvider>
  );
}
