// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Console Support Fixtures
 *
 * An independent branch off the raw Playwright base, merged in `./index.ts`
 * (same shape as `console-routes.fixture.ts`).
 *
 * - `usersApi` / `userTypesApi` / `applicationsApi` / `flowsApi` / `connectionsApi` / `agentsApi` /
 *   `organizationUnitsApi` / `sessionsApi` / `resourceServersApi` / `sharingPoliciesApi`: the shared API helpers
 *   bound to the test's request context. `beforeAll`/`afterAll` cannot take
 *   test-scoped fixtures, so they construct `new UsersApi(request)` (etc.) themselves - same
 *   class, so no logic lives in two places.
 * - `teardown`: removals a test records as it creates things, run newest first once the test ends.
 * - `createUnit`: creates a uniquely named organization unit and records its removal in `teardown`.
 * - `isolatedPage`: a page in a throwaway browser context, closed on teardown. For
 *   flows that must not run inside the admin session (e.g. accepting an invite).
 */

import { test as base, type Page } from "@playwright/test";
import { UsersApi } from "../../utils/users-api";
import { RolesApi } from "../../utils/roles-api";
import { UserTypesApi } from "../../utils/user-types-api";
import { ApplicationsApi } from "../../utils/applications-api";
import { FlowsApi } from "../../utils/flows-api";
import { ConnectionsApi } from "../../utils/connections-api";
import { AgentsApi } from "../../utils/agents-api";
import { OrganizationUnitsApi, type ApiOrganizationUnit } from "../../utils/organization-units-api";
import { SessionsApi } from "../../utils/sessions-api";
import { ResourceServersApi } from "../../utils/resource-servers-api";
import { SharingPoliciesApi } from "../../utils/sharing-policies-api";
import { TeardownList } from "../../utils/teardown";
import { TestDataFactory } from "../../utils/test-data";

type SupportFixtures = {
  usersApi: UsersApi;
  rolesApi: RolesApi;
  userTypesApi: UserTypesApi;
  applicationsApi: ApplicationsApi;
  flowsApi: FlowsApi;
  connectionsApi: ConnectionsApi;
  agentsApi: AgentsApi;
  organizationUnitsApi: OrganizationUnitsApi;
  sessionsApi: SessionsApi;
  resourceServersApi: ResourceServersApi;
  sharingPoliciesApi: SharingPoliciesApi;
  teardown: TeardownList;
  /** Create a uniquely named unit under `parent`, or a top unit when it is null, removed once the test ends. */
  createUnit: (parent: string | null) => Promise<ApiOrganizationUnit>;
  isolatedPage: Page;
};

export const test = base.extend<SupportFixtures>({
  usersApi: async ({ request }, use) => {
    await use(new UsersApi(request));
  },

  rolesApi: async ({ request }, use) => {
    await use(new RolesApi(request));
  },

  userTypesApi: async ({ request }, use) => {
    await use(new UserTypesApi(request));
  },

  applicationsApi: async ({ request }, use) => {
    await use(new ApplicationsApi(request));
  },

  flowsApi: async ({ request }, use) => {
    await use(new FlowsApi(request));
  },

  connectionsApi: async ({ request }, use) => {
    await use(new ConnectionsApi(request));
  },

  agentsApi: async ({ request }, use) => {
    await use(new AgentsApi(request));
  },

  organizationUnitsApi: async ({ request }, use) => {
    await use(new OrganizationUnitsApi(request));
  },

  sessionsApi: async ({ request }, use) => {
    await use(new SessionsApi(request));
  },

  resourceServersApi: async ({ request }, use) => {
    await use(new ResourceServersApi(request));
  },

  sharingPoliciesApi: async ({ request }, use) => {
    await use(new SharingPoliciesApi(request));
  },

  // Depends on `request`, so it is torn down first, while the API helpers its removals use can still call out.
  teardown: async ({ request: _request }, use) => {
    const list = new TeardownList();
    await use(list);
    await list.run();
  },

  createUnit: async ({ organizationUnitsApi, teardown }, use) => {
    await use(async parent => {
      const handle = TestDataFactory.generateUniqueId("e2e-ou");
      const unit = await organizationUnitsApi.create(handle, `E2E unit ${handle}`, parent);
      teardown.add(`organization unit ${unit.id}`, () => organizationUnitsApi.deleteById(unit.id));
      return unit;
    });
  },

  isolatedPage: async ({ browser }, use) => {
    // browser.newContext() does NOT inherit `use.ignoreHTTPSErrors` from playwright.config,
    // and the gate is served over HTTPS with a self-signed cert locally.
    const context = await browser.newContext({ ignoreHTTPSErrors: true });
    await use(await context.newPage());
    await context.close();
  },
});
