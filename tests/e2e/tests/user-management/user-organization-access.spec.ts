// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * User Management E2E Tests - Affiliations
 *
 * Covers sharing a user into other organization units from the user's Affiliations tab: granting
 * a child unit of the user's own unit (verified through the user sharing API and after a reload),
 * stopping sharing (the policy is deleted), mandating a role the user's unit shares into the child
 * unit (the user holds it there, read-only), and widening the reach, which drops the mandate. Users,
 * units and roles are created through the API, so these stay independent of the create flows, and
 * each test creates its own.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import { expect, test, OrganizationUnitsApi, UsersApi, type ApiOrganizationUnit } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { TestDataFactory } from "../../utils/test-data";

// The scope choices are titled after the user's own unit: "<unit> organization unit only" and "<unit> and chosen organization units".
const OWNER_ONLY = /^.+ (organization unit )?only\b/;
const CHOSEN_UNITS = /^.+ and chosen (organization )?units\b/;

test.describe("User Management - Affiliations", { tag: TestTags.B2B }, () => {
  // Generated at describe scope so afterAll can see the names, same as user-edit.spec.ts.
  const grantTestUser = TestDataFactory.createUser();
  const stopTestUser = TestDataFactory.createUser();
  // Parents are pushed before their children, so deleting in reverse empties each unit first.
  const createdUnitIds: string[] = [];

  test.afterAll(async ({ request }) => {
    // A user's sharing policies are deleted with the user, so the users go before the units.
    const usersApi = new UsersApi(request);
    for (const username of [grantTestUser.username, stopTestUser.username]) {
      const deleted = await usersApi.deleteByUsername(username);
      console.log(`Teardown: removed ${deleted} user(s) matching ${username}`);
    }
    const unitsApi = new OrganizationUnitsApi(request);
    for (const id of [...createdUnitIds].reverse()) {
      if (!(await unitsApi.deleteById(id))) console.warn(`Teardown: failed to delete organization unit ${id}`);
    }
  });

  /** Create a uniquely named unit under `parent`, recorded for teardown. */
  async function createUnit(unitsApi: OrganizationUnitsApi, parent: string): Promise<ApiOrganizationUnit> {
    const handle = TestDataFactory.generateUniqueId("e2e-ou");
    const unit = await unitsApi.create(handle, `E2E unit ${handle}`, parent);
    createdUnitIds.push(unit.id);
    return unit;
  }

  /** TC001: Grant a child unit of the user's own unit, save, and verify the policy and the reload. */
  test("TC001: Granting a child unit records a share", async ({ usersPage, usersApi, organizationUnitsApi }) => {
    const { user, child } = await test.step("Create a user and a child unit of its organization unit", async () => {
      const created = await usersApi.createUser(grantTestUser);
      return { user: created, child: await createUnit(organizationUnitsApi, created.ouId) };
    });
    const access = usersPage.organizationAccess;

    await test.step("Open the Affiliations tab", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab("Affiliations");
      await expect(access.scopeChoice(OWNER_ONLY)).toBeChecked({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Grant the child unit, this unit only", async () => {
      await access.chooseScope(CHOSEN_UNITS);
      await access.chooseChildUnits("Selected child organization units");
      await access.grantChildUnits([{ name: child.name, reach: "Only this OU" }]);
      await expect(access.grantedUnit(child.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Save", async () => {
      await usersPage.clickSaveChanges();
    });

    await test.step("Verify the share through the user sharing API", async () => {
      const policies = await usersApi.listSharingPolicies(user.id);
      expect(policies).toHaveLength(1);
      expect(policies[0].stage).toBe("share");
      expect(policies[0].initiatingOuId).toBe(user.ouId);
      expect(policies[0].childUnits).toEqual({ mode: "selected", units: [{ ouId: child.id, reach: "unit" }] });
    });

    await test.step("Reload and verify the tab shows the saved share", async () => {
      await usersPage.page.reload({ timeout: Timeouts.PAGE_LOAD });
      await usersPage.clickTab("Affiliations");
      await expect(access.scopeChoice(CHOSEN_UNITS)).toBeChecked({
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(access.childUnitsChoice("Selected child organization units")).toBeChecked();
      await expect(access.grantedUnit(child.name)).toBeVisible();
    });
  });

  /** TC002: Switch a shared user back to its own unit only, confirm, save, and verify the policy is gone. */
  test("TC002: Stopping sharing deletes the share", async ({ usersPage, usersApi, organizationUnitsApi }) => {
    const { user, child } = await test.step("Create a user shared into a child unit", async () => {
      const created = await usersApi.createUser(stopTestUser);
      const unit = await createUnit(organizationUnitsApi, created.ouId);
      await usersApi.share(created.id, { childUnits: { mode: "selected", units: [{ ouId: unit.id, reach: "unit" }] } });
      return { user: created, child: unit };
    });
    const access = usersPage.organizationAccess;

    await test.step("Open the Affiliations tab", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab("Affiliations");
      await expect(access.grantedUnit(child.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Switch to the user's own unit only and confirm", async () => {
      await access.chooseScope(OWNER_ONLY);
      await access.confirmSwitch("Remove affiliations");
      await expect(access.scopeChoice(OWNER_ONLY)).toBeChecked();
    });

    await test.step("Save", async () => {
      await usersPage.clickSaveChanges();
    });

    await test.step("Verify the share is gone through the user sharing API", async () => {
      expect(await usersApi.listSharingPolicies(user.id)).toEqual([]);
    });
  });

  /** TC003: Mandate a role the user's unit shares into a granted child unit, and verify the user holds it there. */
  test("TC003: Mandating a role on a unit-only grant assigns it in that unit", async ({
    usersPage,
    usersApi,
    rolesApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { user, child, role } =
      await test.step("Create a unit with a child, a user and a role shared into the child", async () => {
        const defaultUnit = await organizationUnitsApi.getByPath("default");
        const parent = await createUnit(organizationUnitsApi, defaultUnit.id);
        const unit = await createUnit(organizationUnitsApi, parent.id);
        // A role a user share mandates can't be deleted, so the role is created first and removed after the user.
        const shared = await rolesApi.create(TestDataFactory.generateUniqueId("e2e-role"), parent.id, []);
        teardown.add(`role ${shared.id}`, () => rolesApi.deleteById(shared.id));
        await sharingPoliciesApi.share(`/roles/${shared.id}`, {
          childUnits: { mode: "selected", units: [{ ouId: unit.id, reach: "unit" }] },
        });
        const created = await usersApi.createUser(TestDataFactory.createUser(), "person", parent.id);
        teardown.add(`user ${created.id}`, () => usersApi.deleteById(created.id));
        return { user: created, child: unit, role: shared };
      });
    const access = usersPage.organizationAccess;

    await test.step("Grant the child unit, this unit only, on the Affiliations tab", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab("Affiliations");
      await access.chooseScope(CHOSEN_UNITS);
      await access.chooseChildUnits("Selected child organization units");
      await access.grantChildUnits([{ name: child.name, reach: "Only this OU" }]);
    });

    await test.step("Mandate the shared role in the child unit and save", async () => {
      await access.mandateRoles(child.name, [role.name]);
      await expect(access.mandatedRole(child.name, role.name)).toBeVisible();
      await usersPage.clickSaveChanges();
    });

    await test.step("Verify the mandate through the user sharing API", async () => {
      const policies = await usersApi.listSharingPolicies(user.id);
      expect(policies).toHaveLength(1);
      expect(policies[0].childUnits).toEqual({
        mode: "selected",
        units: [{ ouId: child.id, reach: "unit", overlayRules: { roles: { editable: false, value: [role.id] } } }],
      });
    });

    await test.step("Verify the user holds the role in the child unit, read-only", async () => {
      expect(await rolesApi.listAssignments(role.id)).toEqual([
        { id: user.id, type: "user", ouId: child.id, isReadOnly: true },
      ]);
    });

    await test.step("Reload and verify the tab shows the mandated role", async () => {
      await usersPage.page.reload({ timeout: Timeouts.PAGE_LOAD });
      await usersPage.clickTab("Affiliations");
      await expect(access.mandatedRole(child.name, role.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });
  });

  /** TC004: Widen a granted unit's reach to the units below it, and verify the mandate it carried is dropped. */
  test("TC004: Widening a grant's reach drops its mandated roles", async ({
    usersPage,
    usersApi,
    rolesApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { user, child, role } =
      await test.step("Create a user shared into a child unit with a mandated role", async () => {
        const defaultUnit = await organizationUnitsApi.getByPath("default");
        const parent = await createUnit(organizationUnitsApi, defaultUnit.id);
        const unit = await createUnit(organizationUnitsApi, parent.id);
        // A role a user share mandates can't be deleted, so the role is created first and removed after the user.
        const shared = await rolesApi.create(TestDataFactory.generateUniqueId("e2e-role"), parent.id, []);
        teardown.add(`role ${shared.id}`, () => rolesApi.deleteById(shared.id));
        await sharingPoliciesApi.share(`/roles/${shared.id}`, {
          childUnits: { mode: "selected", units: [{ ouId: unit.id, reach: "unit" }] },
        });
        const created = await usersApi.createUser(TestDataFactory.createUser(), "person", parent.id);
        teardown.add(`user ${created.id}`, () => usersApi.deleteById(created.id));
        await usersApi.share(created.id, {
          childUnits: {
            mode: "selected",
            units: [{ ouId: unit.id, reach: "unit", overlayRules: { roles: { editable: false, value: [shared.id] } } }],
          },
        });
        return { user: created, child: unit, role: shared };
      });
    const access = usersPage.organizationAccess;

    await test.step("Open the Affiliations tab", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab("Affiliations");
      await expect(access.mandatedRole(child.name, role.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Widen the child unit's reach to the units below it and save", async () => {
      await access.setReach(child.name, "Include all OUs below");
      await expect(access.mandatedRolesField(child.name)).toBeHidden();
      await usersPage.clickSaveChanges();
    });

    await test.step("Verify the share carries no mandate and the role is no longer held", async () => {
      const policies = await usersApi.listSharingPolicies(user.id);
      expect(policies).toHaveLength(1);
      expect(policies[0].childUnits).toEqual({ mode: "selected", units: [{ ouId: child.id, reach: "subtree" }] });
      expect(await rolesApi.listAssignments(role.id)).toEqual([]);
    });
  });
});
