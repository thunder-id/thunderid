// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useGetGateways} from '@thunderid/configure-gateways';
import {useMemo, useSyncExternalStore} from 'react';
import {useLocation} from 'react-router';
import {ROUTE_SEGMENTS} from '../configs/RouteConfig';

/**
 * The first path segment of each page that works on what the chosen runtime holds: its applications, users,
 * flows and the rest. What only this deployment holds (projects, gateways, versions) is not among them. Import and
 * export are, for what the gateway holds; project documents are only in the control plane, and a runtime's import
 * skips them.
 */
const DATA_PLANE_SEGMENTS: ReadonlySet<string> = new Set<string>([
  ROUTE_SEGMENTS.applications,
  ROUTE_SEGMENTS.agents,
  ROUTE_SEGMENTS.agentTypes,
  ROUTE_SEGMENTS.userTypes,
  ROUTE_SEGMENTS.users,
  ROUTE_SEGMENTS.groups,
  ROUTE_SEGMENTS.roles,
  ROUTE_SEGMENTS.flows,
  ROUTE_SEGMENTS.connections,
  ROUTE_SEGMENTS.trustedIssuers,
  ROUTE_SEGMENTS.resourceServers,
  ROUTE_SEGMENTS.authorizationDetailTypes,
  ROUTE_SEGMENTS.organizationUnits,
  ROUTE_SEGMENTS.notificationTemplates,
  ROUTE_SEGMENTS.translations,
  ROUTE_SEGMENTS.design,
  ROUTE_SEGMENTS.verifiableCredentials,
  ROUTE_SEGMENTS.verifiablePresentations,
  ROUTE_SEGMENTS.settings,
  ROUTE_SEGMENTS.importExport,
  ROUTE_SEGMENTS.export,
  ROUTE_SEGMENTS.importConfiguration,
]);

/**
 * Reports whether a page works on what the chosen runtime holds, at the organization or in a project. A project's
 * export is the exception: only this deployment serves projects, so it exports the project's own resources from here.
 */
export function isDataPlanePath(path: string): boolean {
  const segments = path.split('/').filter(Boolean);
  const inProject = segments[0] === ROUTE_SEGMENTS.project;
  const inPage = inProject ? segments.slice(2) : segments;

  if (inProject && inPage[0] === ROUTE_SEGMENTS.export) {
    return false;
  }
  return inPage.length > 0 && DATA_PLANE_SEGMENTS.has(inPage[0]);
}

/** Where the gateway chosen to work on is kept in the browser, for this viewer alone. */
const CHOSEN_GATEWAY_KEY = 'thunderid:console-cp:data-plane-gateway';

const listeners = new Set<() => void>();

function readChosenGateway(): string | null {
  try {
    return window.localStorage.getItem(CHOSEN_GATEWAY_KEY);
  } catch {
    return null;
  }
}

function subscribeToChosenGateway(listener: () => void): () => void {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/**
 * Chooses the gateway the pages that work on what a gateway holds run against, in every layout. The default gateway
 * is chosen by forgetting the choice, so a viewer who never chose follows whichever gateway is the default.
 */
export function chooseDataPlane(gatewayId: string | undefined): void {
  try {
    if (gatewayId) {
      window.localStorage.setItem(CHOSEN_GATEWAY_KEY, gatewayId);
    } else {
      window.localStorage.removeItem(CHOSEN_GATEWAY_KEY);
    }
  } catch {
    // Without storage the choice is not kept, and the pages stay on the default gateway.
  }
  listeners.forEach((listener) => listener());
}

/** Whether the gateway is known yet, whether there is one, or whether the gateways could not be read. */
export type DataPlaneStatus = 'loading' | 'ready' | 'unavailable' | 'error';

/**
 * The runtime the pages that work on what a runtime holds run against: the one chosen in the switcher, or the
 * default runtime, where configuration is authored and versions are captured from.
 */
export interface DataPlane {
  /** Whether the open page is one of those pages. */
  active: boolean;
  status: DataPlaneStatus;
  /** Why the gateways could not be read, when the status is `error`. */
  error?: Error;
  /** Reads the gateways again, when the status is `error`. */
  retry?: () => void;
  gatewayId?: string;
  /** What the gateway is called. */
  name?: string;
  /** Where the gateway is reached, its management API included, without a trailing slash. */
  serverUrl?: string;
  /** Whether it is the default gateway. */
  isDefault?: boolean;
}

/**
 * Resolves the gateway chosen to work on, the default gateway when none is chosen or the one chosen is no longer
 * registered, and whether the open page is one that works on what it holds.
 */
export default function useDataPlane(): DataPlane {
  const {pathname} = useLocation();
  const {data: registered, isPending, isError, error, refetch} = useGetGateways();
  const chosenId = useSyncExternalStore(subscribeToChosenGateway, readChosenGateway);
  const gateway =
    registered?.find((candidate) => candidate.id === chosenId) ?? registered?.find((candidate) => candidate.isDefault);

  return useMemo((): DataPlane => {
    const active = isDataPlanePath(pathname);

    if (isPending) {
      return {active, status: 'loading'};
    }
    // A failed background refetch keeps what was read, so an open page is not unmounted for it.
    if (isError && !registered) {
      return {active, status: 'error', error: error ?? undefined, retry: () => void refetch()};
    }
    if (!gateway) {
      return {active, status: 'unavailable'};
    }

    return {
      active,
      status: 'ready',
      gatewayId: gateway.id,
      name: gateway.name,
      serverUrl: gateway.baseUrl.replace(/\/+$/, ''),
      isDefault: gateway.isDefault === true,
    };
  }, [pathname, isPending, isError, error, refetch, registered, gateway]);
}
