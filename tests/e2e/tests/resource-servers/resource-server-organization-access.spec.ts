// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Resource Servers E2E Tests - Organization Access
 *
 * Covers sharing a resource server from its Organization Access tab, and what a child unit's pickers
 * offer once a parent shares one in: a role in the child unit can take permissions from the resource
 * servers the unit owns and the ones shared into it (marked Shared), never from a parent's unshared
 * one, while a connection's authorization mapping in the child unit offers only the resource servers
 * the unit owns. Units, resource servers, roles and connections are created through the API, each
 * test its own.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import {
  expect,
  test,
  type ApiOrganizationUnit,
  type ApiResourceServer,
  type OrganizationUnitsApi,
  type ResourceServersApi,
  type SharingPoliciesApi,
} from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { TestDataFactory } from "../../utils/test-data";
import type { TeardownList } from "../../utils/teardown";

const { organizationAccess: messages } = UIMessages;

/** Create a uniquely named unit under `parent`, removed once the test ends. */
async function createUnit(
  units: OrganizationUnitsApi,
  teardown: TeardownList,
  parent: string
): Promise<ApiOrganizationUnit> {
  const handle = TestDataFactory.generateUniqueId("e2e-ou");
  const unit = await units.create(handle, `E2E unit ${handle}`, parent);
  teardown.add(`organization unit ${unit.id}`, () => units.deleteById(unit.id));
  return unit;
}

/** Create a uniquely named resource server in `ouId`, removed once the test ends. */
async function createResourceServer(
  resourceServers: ResourceServersApi,
  teardown: TeardownList,
  ouId: string
): Promise<ApiResourceServer> {
  const name = TestDataFactory.generateUniqueId("e2e-rs");
  const resourceServer = await resourceServers.create(name, `https://${name}.example`, ouId);
  teardown.add(`resource server ${resourceServer.id}`, () => resourceServers.deleteById(resourceServer.id));
  return resourceServer;
}

/**
 * A parent unit with a child unit, three resource servers and a share: one the parent shares into the child, one
 * the parent keeps, and one the child owns.
 */
async function createSharedResourceServers(
  units: OrganizationUnitsApi,
  resourceServers: ResourceServersApi,
  sharingPolicies: SharingPoliciesApi,
  teardown: TeardownList
) {
  const defaultUnit = await units.getByPath("default");
  const parent = await createUnit(units, teardown, defaultUnit.id);
  const child = await createUnit(units, teardown, parent.id);
  const shared = await createResourceServer(resourceServers, teardown, parent.id);
  const unshared = await createResourceServer(resourceServers, teardown, parent.id);
  const owned = await createResourceServer(resourceServers, teardown, child.id);
  await sharingPolicies.share(`/resource-servers/${shared.id}`, {
    childUnits: { mode: "selected", units: [{ ouId: child.id, reach: "unit" }] },
  });
  return { child, shared, unshared, owned };
}

test.describe("Resource Servers - Organization Access", { tag: TestTags.B2B }, () => {
  /** TC001: Share a resource server with a child unit from its Organization Access tab, and verify the policy. */
  test("TC001: Sharing a resource server with a child unit records a share", async ({
    resourceServerDetailsPage,
    resourceServersApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { resourceServer, child } = await test.step("Create a unit with a child and a resource server", async () => {
      const defaultUnit = await organizationUnitsApi.getByPath("default");
      const owner = await createUnit(organizationUnitsApi, teardown, defaultUnit.id);
      const unit = await createUnit(organizationUnitsApi, teardown, owner.id);
      return { resourceServer: await createResourceServer(resourceServersApi, teardown, owner.id), child: unit };
    });
    const access = resourceServerDetailsPage.organizationAccess;

    await test.step("Open the Organization Access tab", async () => {
      await resourceServerDetailsPage.goto(resourceServer.id);
      await resourceServerDetailsPage.clickTab("Organization Access");
      await expect(access.scopeChoice(messages.ownerOnly)).toBeChecked({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Grant the child unit, this unit only, and save", async () => {
      await access.chooseScope(messages.chosenUnits);
      await access.chooseChildUnits(messages.selectedChildUnits);
      await access.grantChildUnits([{ name: child.name, reach: "Only this OU" }]);
      await expect(access.grantedUnit(child.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await resourceServerDetailsPage.clickSave();
    });

    await test.step("Verify the policy through the resource server sharing API", async () => {
      const policies = await sharingPoliciesApi.list(`/resource-servers/${resourceServer.id}`);
      expect(policies).toHaveLength(1);
      expect(policies[0].childUnits).toEqual({ mode: "selected", units: [{ ouId: child.id, reach: "unit" }] });
    });
  });

  /** TC002: A role in a child unit lists the resource servers it owns and the shared ones, not a parent's unshared one. */
  test("TC002: A child unit's role offers permissions from owned and shared resource servers only", async ({
    rolesPage,
    rolesApi,
    resourceServersApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const setup =
      await test.step("Create shared, unshared and owned resource servers and a role in the child unit", async () => {
        const servers = await createSharedResourceServers(
          organizationUnitsApi,
          resourceServersApi,
          sharingPoliciesApi,
          teardown
        );
        const role = await rolesApi.create(TestDataFactory.generateUniqueId("e2e-role"), servers.child.id, []);
        teardown.add(`role ${role.id}`, () => rolesApi.deleteById(role.id));
        return { ...servers, role };
      });

    await test.step("Open the role's Permissions tab", async () => {
      await rolesPage.gotoRoleDetails(setup.role.id);
      await rolesPage.clickTab("Permissions");
    });

    await test.step("Verify the owned server is listed, unmarked", async () => {
      await expect(rolesPage.permissionsServer(setup.owned.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(rolesPage.permissionsServerSharedMarker(setup.owned.name)).toHaveCount(0);
    });

    await test.step("Verify the shared server is listed and marked Shared", async () => {
      await expect(rolesPage.permissionsServerSharedMarker(setup.shared.name)).toBeVisible();
    });

    await test.step("Verify the parent's unshared server is not listed", async () => {
      await expect(rolesPage.permissionsServer(setup.unshared.name)).toHaveCount(0);
    });
  });

  /** TC003: A connection's authorization mapping in a child unit offers only the resource servers the unit owns. */
  test("TC003: A child unit's authorization mapping offers only owned resource servers", async ({
    connectionDetailsPage,
    connectionsApi,
    resourceServersApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const setup =
      await test.step("Create shared, unshared and owned resource servers and a connection in the child unit", async () => {
        const servers = await createSharedResourceServers(
          organizationUnitsApi,
          resourceServersApi,
          sharingPoliciesApi,
          teardown
        );
        const connection = await connectionsApi.create("google", {
          name: TestDataFactory.generateUniqueId("e2e-google"),
          ouId: servers.child.id,
          clientId: TestDataFactory.generateUniqueId("e2e-client"),
          clientSecret: TestDataFactory.generateUniqueId("e2e-secret"),
          redirectUri: "https://localhost/callback",
        });
        teardown.add(`google connection ${connection.id}`, () => connectionsApi.deleteById("google", connection.id));
        return { ...servers, connection };
      });

    await test.step("Add a permission mapping on the connection's Attribute configuration tab", async () => {
      await connectionDetailsPage.goto("google", setup.connection.id);
      await connectionDetailsPage.clickTab("Attribute configuration");
      await connectionDetailsPage.addPermissionMapping();
      await connectionDetailsPage.openResourceServerPicker();
    });

    await test.step("Verify only the owned resource server is offered", async () => {
      const page = connectionDetailsPage.page;
      await expect(page.getByRole("option", { name: setup.owned.name })).toBeVisible();
      await expect(page.getByRole("option", { name: setup.shared.name })).toHaveCount(0);
      await expect(page.getByRole("option", { name: setup.unshared.name })).toHaveCount(0);
    });
  });
});
