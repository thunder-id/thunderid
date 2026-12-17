// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {afterEach, describe, it, expect, vi} from 'vitest';
import RouteConfig, {projectRouteConfig, ROUTE_SEGMENTS} from '../RouteConfig';

describe('RouteConfig', () => {
  it('runtimes builds paths from the segment', () => {
    expect(RouteConfig.gateways.list()).toBe('/gateways');
    expect(RouteConfig.gateways.detail('gw-1')).toBe('/gateways/gw-1');
  });

  it('deploy builds paths from the segment, escaping the runtime id', () => {
    expect(RouteConfig.deploy.list()).toBe('/deploy');
    expect(RouteConfig.deploy.explore('gw 1')).toBe('/deploy/gateways/gw%201/explore');
    expect(RouteConfig.deploy.values('gw-1')).toBe('/deploy/gateways/gw-1/values');
    expect(RouteConfig.deploy.gateway('gw 1')).toBe('/deploy/gateways/gw%201');
    expect(RouteConfig.deploy.gateway('gw-1')).toBe('/deploy/gateways/gw-1');
    expect(RouteConfig.deploy.project?.('p-1')).toBe('/projects');
    expect(RouteConfig.projects.home('my shop')).toBe('/project/my%20shop');
    expect(RouteConfig.projects.home('shop', '/applications')).toBe('/project/shop/applications');
  });

  it('organizationUnits builds paths from the segment', () => {
    expect(RouteConfig.organizationUnits.list()).toBe('/organization-units');
    expect(RouteConfig.organizationUnits.detail('ou-1')).toBe('/organization-units/ou-1');
    expect(RouteConfig.organizationUnits.create()).toBe('/organization-units/create');
  });

  it('users builds paths from the segment', () => {
    expect(RouteConfig.users.list()).toBe('/users');
    expect(RouteConfig.users.detail('user-1')).toBe('/users/user-1');
    expect(RouteConfig.users.add()).toBe('/users/add');
  });

  it('userTypes builds paths from the segment', () => {
    expect(RouteConfig.userTypes.list()).toBe('/user-types');
    expect(RouteConfig.userTypes.detail('type-1')).toBe('/user-types/type-1');
    expect(RouteConfig.userTypes.create()).toBe('/user-types/create');
  });

  it('agentTypes builds paths from the segment', () => {
    expect(RouteConfig.agentTypes.list()).toBe('/agent-types');
    expect(RouteConfig.agentTypes.detail('agent-type-1')).toBe('/agent-types/agent-type-1');
    expect(RouteConfig.agentTypes.create()).toBe('/agent-types/create');
  });

  it('agents builds paths from the segment', () => {
    expect(RouteConfig.agents.list()).toBe('/agents');
    expect(RouteConfig.agents.detail('agent-1')).toBe('/agents/agent-1');
    expect(RouteConfig.agents.create()).toBe('/agents/create');
  });

  it('connections builds paths from the segment', () => {
    expect(RouteConfig.connections.list()).toBe('/connections');
    expect(RouteConfig.connections.byType('google')).toBe('/connections/google');
    expect(RouteConfig.connections.detail('google', 'conn-1')).toBe('/connections/google/conn-1');
    expect(RouteConfig.connections.configure('google')).toBe('/connections/google/configure');
    expect(RouteConfig.connections.create()).toBe('/connections/create');
  });

  it('trustedIssuers builds paths from the segment', () => {
    expect(RouteConfig.trustedIssuers.detail('issuer-1')).toBe('/trusted-issuers/issuer-1');
  });

  it('authorizationDetailTypes builds paths from the segment, under the project inside one', () => {
    expect(RouteConfig.authorizationDetailTypes.list()).toBe('/authorization-detail-types');
    expect(RouteConfig.authorizationDetailTypes.detail('type-1')).toBe('/authorization-detail-types/type-1');
    expect(RouteConfig.authorizationDetailTypes.create()).toBe('/authorization-detail-types/create');
    expect(projectRouteConfig('shop').authorizationDetailTypes.create()).toBe(
      '/project/shop/authorization-detail-types/create',
    );
  });

  it('resourceServers builds paths from the segment', () => {
    expect(RouteConfig.resourceServers.list()).toBe('/resource-servers');
    expect(RouteConfig.resourceServers.detail('rs-1')).toBe('/resource-servers/rs-1');
    expect(RouteConfig.resourceServers.create()).toBe('/resource-servers/create');
  });

  it('translations builds paths from the segment', () => {
    expect(RouteConfig.translations.list()).toBe('/translations');
    expect(RouteConfig.translations.detail('en-us')).toBe('/translations/en-us');
    expect(RouteConfig.translations.create()).toBe('/translations/create');
  });

  it('home builds paths from the segment', () => {
    expect(RouteConfig.home.list()).toBe('/home');
  });

  it('applications builds paths from the segment', () => {
    expect(RouteConfig.applications.list()).toBe('/applications');
    expect(RouteConfig.applications.detail('app-1')).toBe('/applications/app-1');
    expect(RouteConfig.applications.types()).toBe('/applications/types');
    expect(RouteConfig.applications.create()).toBe('/applications/create');
  });

  it('groups builds paths from the segment', () => {
    expect(RouteConfig.groups.list()).toBe('/groups');
    expect(RouteConfig.groups.detail('group-1')).toBe('/groups/group-1');
    expect(RouteConfig.groups.create()).toBe('/groups/create');
  });

  it('roles builds paths from the segment', () => {
    expect(RouteConfig.roles.list()).toBe('/roles');
    expect(RouteConfig.roles.detail('role-1')).toBe('/roles/role-1');
    expect(RouteConfig.roles.create()).toBe('/roles/create');
  });

  it('verifiableCredentials builds paths from the segment', () => {
    expect(RouteConfig.verifiableCredentials.list()).toBe('/verifiable-credentials');
    expect(RouteConfig.verifiableCredentials.detail('vc-1')).toBe('/verifiable-credentials/vc-1');
    expect(RouteConfig.verifiableCredentials.create()).toBe('/verifiable-credentials/create');
  });

  it('verifiablePresentations builds paths from the segment', () => {
    expect(RouteConfig.verifiablePresentations.list()).toBe('/verifiable-presentations');
    expect(RouteConfig.verifiablePresentations.detail('vp-1')).toBe('/verifiable-presentations/vp-1');
    expect(RouteConfig.verifiablePresentations.create()).toBe('/verifiable-presentations/create');
  });

  it('flows builds paths from the segment', () => {
    expect(RouteConfig.flows.list()).toBe('/flows');
    expect(RouteConfig.flows.create()).toBe('/flows/create');
    expect(RouteConfig.flows.detail('flow-1')).toBe('/flows/flow-1');
  });

  it('design builds paths from the segment', () => {
    expect(RouteConfig.design.list()).toBe('/design');
    expect(RouteConfig.design.themesCreate()).toBe('/design/themes/create');
    expect(RouteConfig.design.themeDetail('theme-1')).toBe('/design/themes/theme-1');
    expect(RouteConfig.design.layoutDetail('layout-1')).toBe('/design/layouts/layout-1');
  });

  it('importExport builds paths from the segment', () => {
    expect(RouteConfig.importExport.list()).toBe('/import-export');
  });

  it('export builds paths from the segment', () => {
    expect(RouteConfig.export.page()).toBe('/export');
  });

  it('importConfiguration builds paths from the segment', () => {
    expect(RouteConfig.importConfiguration.upload()).toBe('/import-configuration');
    expect(RouteConfig.importConfiguration.validate()).toBe('/import-configuration/validate');
    expect(RouteConfig.importConfiguration.summary()).toBe('/import-configuration/summary');
  });

  it('settings builds paths from the segment', () => {
    expect(RouteConfig.settings.list()).toBe('/settings');
  });

  it('projects builds paths from the segment', () => {
    expect(RouteConfig.projects.list()).toBe('/projects');
    expect(RouteConfig.projects.create()).toBe('/projects/create');
  });

  it("puts a project's pages under the project's path, and leaves the organization's where they are", () => {
    const inShop = projectRouteConfig('shop');

    expect(inShop.applications.list()).toBe('/project/shop/applications');
    expect(inShop.groups.detail('group-1')).toBe('/project/shop/groups/group-1');
    expect(inShop.notificationTemplates.channel('email')).toBe('/project/shop/notification-templates/email');
    expect(inShop.deploy.gateway('gw-1')).toBe('/project/shop/deploy/gateways/gw-1');
    expect(inShop.deploy.project?.('p-shop')).toBe('/project/shop');
    expect(inShop.importExport.list()).toBe('/project/shop/import-export');
    expect(inShop.export.page()).toBe('/project/shop/export');
    expect(inShop.importConfiguration.upload()).toBe('/project/shop/import-configuration');
    expect(inShop.importConfiguration.summary()).toBe('/project/shop/import-configuration/summary');
    expect(inShop.connections.list()).toBe('/connections');
    expect(inShop.projects.list()).toBe('/projects');
    expect(inShop.home.list()).toBe('/home');
    // The organization's own configuration is untouched.
    expect(RouteConfig.applications.list()).toBe('/applications');
    expect(RouteConfig.deploy.project?.('p-shop')).toBe('/projects');
  });

  it('every builder derives its path from ROUTE_SEGMENTS rather than a separate literal', () => {
    expect(RouteConfig.organizationUnits.list()).toBe(`/${ROUTE_SEGMENTS.organizationUnits}`);
    expect(RouteConfig.users.list()).toBe(`/${ROUTE_SEGMENTS.users}`);
  });

  describe('with the runtime page path the deployment sets', () => {
    const runtimeConfig = window.__THUNDERID_RUNTIME_CONFIG__;

    afterEach(() => {
      window.__THUNDERID_RUNTIME_CONFIG__ = runtimeConfig;
      vi.resetModules();
    });

    it("places a runtime's page there, within a project too", async () => {
      window.__THUNDERID_RUNTIME_CONFIG__ = {...runtimeConfig!, deploy: {gateway_path: 'environments'}};
      vi.resetModules();
      const {default: configured} = await import('../RouteConfig');

      expect(configured.deploy.gateway('gw-1')).toBe('/environments/gw-1');
      // The explorer and values pages stay where they are.
      expect(configured.deploy.explore('gw-1')).toBe('/deploy/gateways/gw-1/explore');
    });
  });
});
