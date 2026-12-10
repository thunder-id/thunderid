// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {AgentTypeRoutePaths} from '@thunderid/configure-agent-types';
import type {AgentRoutePaths} from '@thunderid/configure-agents';
import type {ApplicationRoutePaths} from '@thunderid/configure-applications';
import type {ConnectionRoutePaths} from '@thunderid/configure-connections';
import type {DesignRoutePaths} from '@thunderid/configure-design';
import type {FlowRoutePaths} from '@thunderid/configure-flows';
import type {DeployRoutePaths, GatewayRoutePaths} from '@thunderid/configure-gateways';
import type {GroupRoutePaths} from '@thunderid/configure-groups';
import type {ImportExportRoutePaths} from '@thunderid/configure-import-export';
import type {NotificationTemplateRoutePaths} from '@thunderid/configure-notification-templates';
import type {OrganizationUnitRoutePaths} from '@thunderid/configure-organization-units';
import type {ProjectRoutePaths} from '@thunderid/configure-projects';
import type {AuthorizationDetailTypeRoutePaths, ResourceServerRoutePaths} from '@thunderid/configure-resource-servers';
import type {RoleRoutePaths} from '@thunderid/configure-roles';
import type {TranslationRoutePaths} from '@thunderid/configure-translations';
import type {UserTypeRoutePaths} from '@thunderid/configure-user-types';
import type {UserRoutePaths} from '@thunderid/configure-users';
import type {VerifiableCredentialRoutePaths} from '@thunderid/configure-verifiable-credentials';

/**
 * Route paths for the domains Console implements itself, rather than through a
 * `@thunderid/configure-*` package. Unlike the package-published slices below, nothing outside
 * this app depends on this shape, but centralizing it here still buys the same thing: `App.tsx`'s
 * `<Route path>` declarations and every `navigate()`/`<Link>` call site across `features/*` are
 * built from the same source, so they can't drift apart.
 *
 * @public
 */
export interface ConsoleRoutePaths {
  settings: {
    list: () => string;
  };
  /** The Control Plane's own users, its administrators, outside any project. */
  administrators: UserRoutePaths['users'];
}

/**
 * Route configuration for the whole Control Plane Console app: every domain implemented by a reusable
 * `@thunderid/configure-*` package, composed from the route-shape each package publishes, plus
 * every domain Console implements itself (`ConsoleRoutePaths`).
 *
 * Each package reads its own slice through a package-level hook built on
 * `@thunderid/contexts`'s `useRoutes`, which lets a future host application override any of
 * those paths without touching the package. This app's own code, such as its layouts and the pages
 * it defines itself, needs no such indirection and imports `RouteConfig` (the value, below) directly.
 *
 * @public
 */
export type RouteConfig = OrganizationUnitRoutePaths &
  UserRoutePaths &
  UserTypeRoutePaths &
  AgentTypeRoutePaths &
  AgentRoutePaths &
  ApplicationRoutePaths &
  ConnectionRoutePaths &
  ResourceServerRoutePaths &
  AuthorizationDetailTypeRoutePaths &
  TranslationRoutePaths &
  VerifiableCredentialRoutePaths &
  ImportExportRoutePaths &
  NotificationTemplateRoutePaths &
  DesignRoutePaths &
  FlowRoutePaths &
  GroupRoutePaths &
  RoleRoutePaths &
  GatewayRoutePaths &
  DeployRoutePaths &
  ProjectRoutePaths &
  ConsoleRoutePaths;

/**
 * Static path segment for each domain, with no leading slash.
 *
 * `App.tsx`'s `<Route path>` declarations for these domains are built from these same segments
 * (see the "// Routes" comments there), so the mounted routes and the destinations packages
 * navigate to via `RouteConfig` below can never drift apart.
 *
 * @public
 */
export const ROUTE_SEGMENTS = {
  organizationUnits: 'organization-units',
  users: 'users',
  administrators: 'administrators',
  userTypes: 'user-types',
  agentTypes: 'agent-types',
  agents: 'agents',
  connections: 'connections',
  trustedIssuers: 'trusted-issuers',
  resourceServers: 'resource-servers',
  authorizationDetailTypes: 'authorization-detail-types',
  translations: 'translations',
  notificationTemplates: 'notification-templates',
  home: 'home',
  applications: 'applications',
  groups: 'groups',
  roles: 'roles',
  verifiableCredentials: 'verifiable-credentials',
  verifiablePresentations: 'verifiable-presentations',
  flows: 'flows',
  design: 'design',
  importExport: 'import-export',
  export: 'export',
  importConfiguration: 'import-configuration',
  settings: 'settings',
  projects: 'projects',
  project: 'project',
  gateways: 'gateways',
  deploy: 'deploy',
  // Where a gateway's own page is, before its id: as the deployment sets it, else under Deploy.
  deployTargets: window.__THUNDERID_RUNTIME_CONFIG__?.deploy?.gateway_path ?? 'deploy/gateways',
} as const;

const RouteConfig: RouteConfig = {
  organizationUnits: {
    list: () => `/${ROUTE_SEGMENTS.organizationUnits}`,
    detail: (id) => `/${ROUTE_SEGMENTS.organizationUnits}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.organizationUnits}/create`,
  },
  users: {
    list: () => `/${ROUTE_SEGMENTS.users}`,
    detail: (userId) => `/${ROUTE_SEGMENTS.users}/${userId}`,
    add: () => `/${ROUTE_SEGMENTS.users}/add`,
  },
  administrators: {
    list: () => `/${ROUTE_SEGMENTS.administrators}`,
    detail: (userId) => `/${ROUTE_SEGMENTS.administrators}/${userId}`,
    add: () => `/${ROUTE_SEGMENTS.administrators}/add`,
  },
  userTypes: {
    list: () => `/${ROUTE_SEGMENTS.userTypes}`,
    detail: (id) => `/${ROUTE_SEGMENTS.userTypes}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.userTypes}/create`,
  },
  agentTypes: {
    list: () => `/${ROUTE_SEGMENTS.agentTypes}`,
    detail: (id) => `/${ROUTE_SEGMENTS.agentTypes}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.agentTypes}/create`,
  },
  agents: {
    list: () => `/${ROUTE_SEGMENTS.agents}`,
    detail: (id) => `/${ROUTE_SEGMENTS.agents}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.agents}/create`,
  },
  connections: {
    list: () => `/${ROUTE_SEGMENTS.connections}`,
    byType: (type) => `/${ROUTE_SEGMENTS.connections}/${type}`,
    detail: (type, id) => `/${ROUTE_SEGMENTS.connections}/${type}/${id}`,
    configure: (type) => `/${ROUTE_SEGMENTS.connections}/${type}/configure`,
    create: () => `/${ROUTE_SEGMENTS.connections}/create`,
  },
  trustedIssuers: {
    detail: (id) => `/${ROUTE_SEGMENTS.trustedIssuers}/${id}`,
  },
  resourceServers: {
    list: () => `/${ROUTE_SEGMENTS.resourceServers}`,
    detail: (resourceServerId) => `/${ROUTE_SEGMENTS.resourceServers}/${resourceServerId}`,
    create: () => `/${ROUTE_SEGMENTS.resourceServers}/create`,
  },
  authorizationDetailTypes: {
    list: () => `/${ROUTE_SEGMENTS.authorizationDetailTypes}`,
    detail: (id) => `/${ROUTE_SEGMENTS.authorizationDetailTypes}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.authorizationDetailTypes}/create`,
  },
  translations: {
    list: () => `/${ROUTE_SEGMENTS.translations}`,
    detail: (language) => `/${ROUTE_SEGMENTS.translations}/${language}`,
    create: () => `/${ROUTE_SEGMENTS.translations}/create`,
  },
  notificationTemplates: {
    list: () => `/${ROUTE_SEGMENTS.notificationTemplates}`,
    channel: (channel) => `/${ROUTE_SEGMENTS.notificationTemplates}/${channel}`,
    create: (channel) => `/${ROUTE_SEGMENTS.notificationTemplates}/${channel}/create`,
    detail: (channel, id) => `/${ROUTE_SEGMENTS.notificationTemplates}/${channel}/${id}`,
  },
  home: {
    list: () => `/${ROUTE_SEGMENTS.home}`,
  },
  applications: {
    list: () => `/${ROUTE_SEGMENTS.applications}`,
    detail: (id) => `/${ROUTE_SEGMENTS.applications}/${id}`,
    types: () => `/${ROUTE_SEGMENTS.applications}/types`,
    create: () => `/${ROUTE_SEGMENTS.applications}/create`,
  },
  groups: {
    list: () => `/${ROUTE_SEGMENTS.groups}`,
    detail: (id) => `/${ROUTE_SEGMENTS.groups}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.groups}/create`,
  },
  roles: {
    list: () => `/${ROUTE_SEGMENTS.roles}`,
    detail: (id) => `/${ROUTE_SEGMENTS.roles}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.roles}/create`,
  },
  verifiableCredentials: {
    list: () => `/${ROUTE_SEGMENTS.verifiableCredentials}`,
    detail: (id) => `/${ROUTE_SEGMENTS.verifiableCredentials}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.verifiableCredentials}/create`,
  },
  verifiablePresentations: {
    list: () => `/${ROUTE_SEGMENTS.verifiablePresentations}`,
    detail: (id) => `/${ROUTE_SEGMENTS.verifiablePresentations}/${id}`,
    create: () => `/${ROUTE_SEGMENTS.verifiablePresentations}/create`,
  },
  flows: {
    list: () => `/${ROUTE_SEGMENTS.flows}`,
    create: () => `/${ROUTE_SEGMENTS.flows}/create`,
    detail: (flowId) => `/${ROUTE_SEGMENTS.flows}/${flowId}`,
  },
  design: {
    list: () => `/${ROUTE_SEGMENTS.design}`,
    themesCreate: () => `/${ROUTE_SEGMENTS.design}/themes/create`,
    themeDetail: (themeId) => `/${ROUTE_SEGMENTS.design}/themes/${themeId}`,
    layoutDetail: (layoutId) => `/${ROUTE_SEGMENTS.design}/layouts/${layoutId}`,
  },
  importExport: {
    list: () => `/${ROUTE_SEGMENTS.importExport}`,
  },
  export: {
    page: () => `/${ROUTE_SEGMENTS.export}`,
  },
  importConfiguration: {
    upload: () => `/${ROUTE_SEGMENTS.importConfiguration}`,
    validate: () => `/${ROUTE_SEGMENTS.importConfiguration}/validate`,
    summary: () => `/${ROUTE_SEGMENTS.importConfiguration}/summary`,
  },
  settings: {
    list: () => `/${ROUTE_SEGMENTS.settings}`,
  },
  projects: {
    list: () => `/${ROUTE_SEGMENTS.projects}`,
    create: () => `/${ROUTE_SEGMENTS.projects}/create`,
    home: (handle, path = '') => `/${ROUTE_SEGMENTS.project}/${encodeURIComponent(handle)}${path}`,
  },
  gateways: {
    list: () => `/${ROUTE_SEGMENTS.gateways}`,
    detail: (gatewayId) => `/${ROUTE_SEGMENTS.gateways}/${gatewayId}`,
  },
  deploy: {
    list: () => `/${ROUTE_SEGMENTS.deploy}`,
    explore: (gatewayId: string) => `/${ROUTE_SEGMENTS.deploy}/gateways/${encodeURIComponent(gatewayId)}/explore`,
    values: (gatewayId: string) => `/${ROUTE_SEGMENTS.deploy}/gateways/${encodeURIComponent(gatewayId)}/values`,
    // A gateway belongs to the organization, so its pages are the same from wherever they are opened.
    gateway: (gatewayId: string) => `/${ROUTE_SEGMENTS.deployTargets}/${encodeURIComponent(gatewayId)}`,
    // Outside a project there is no project home to return to; inside one, projectRouteConfig names it.
    project: () => RouteConfig.projects.list(),
  },
};

/** The domains whose pages work in a project, and so are routed under the project's path. */
const PROJECT_SCOPED_DOMAINS = [
  'organizationUnits',
  'users',
  'agents',
  'resourceServers',
  'authorizationDetailTypes',
  'notificationTemplates',
  'applications',
  'groups',
  'roles',
  'verifiableCredentials',
  'verifiablePresentations',
  'flows',
  'design',
  'deploy',
  'importExport',
  'export',
] as const satisfies readonly (keyof RouteConfig)[];

/** The resource type each project-scoped domain's pages work with. Deploy and Import / Export have none. */
export const PROJECT_DOMAIN_TYPES: Partial<Record<(typeof PROJECT_SCOPED_DOMAINS)[number], string>> = {
  organizationUnits: 'ou',
  users: 'user',
  agents: 'agent',
  resourceServers: 'rs',
  authorizationDetailTypes: 'authzdetail',
  notificationTemplates: 'notificationtemplate',
  applications: 'app',
  groups: 'group',
  roles: 'role',
  verifiableCredentials: 'vc',
  verifiablePresentations: 'vc',
  flows: 'flow',
  design: 'design',
};

type PathBuilders = Record<string, (...args: never[]) => string | undefined>;

/**
 * The route configuration inside one project: every project-scoped page is under the project's path,
 * so the pages a package links to stay in the project they were opened in. Given the types the project
 * manages, the pages of any other type stay at the organization level, where their resources are.
 *
 * @public
 */
export function projectRouteConfig(handle: string, managedTypes?: readonly string[]): RouteConfig {
  const prefix = RouteConfig.projects.home(handle);
  const inProject = (domain: (typeof PROJECT_SCOPED_DOMAINS)[number]): boolean => {
    const type = PROJECT_DOMAIN_TYPES[domain];
    return !managedTypes || !type || managedTypes.includes(type);
  };
  const scoped = Object.fromEntries(
    PROJECT_SCOPED_DOMAINS.filter(inProject).map((domain) => [
      domain,
      Object.fromEntries(
        Object.entries(RouteConfig[domain] as PathBuilders).map(([name, build]) => [
          name,
          (...args: never[]) => `${prefix}${build(...args) ?? ''}`,
        ]),
      ),
    ]),
  );
  const config = {...RouteConfig, ...scoped} as RouteConfig;
  config.deploy.project = () => prefix;
  config.deploy.pipeline = () => `${prefix}/pipeline`;
  return config;
}

export default RouteConfig;
