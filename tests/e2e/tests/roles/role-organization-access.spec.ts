// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Roles E2E Tests - Organization Access
 *
 * Covers sharing a role into the child units of its organization unit from the role's Organization
 * Access tab (every child unit but one, then stopping sharing), and who a role in a child unit can be
 * assigned to: the unit's own users and the users shared into it, never a sibling unit's. Units,
 * roles and users are created through the API under the Default unit, each test its own.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import { expect, test, type ApiOrganizationUnit, type OrganizationUnitsApi } from "../../fixtures/console";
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

test.describe("Roles - Organization Access", { tag: TestTags.B2B }, () => {
  /** TC001: Share a role with every child unit but one, and verify the policy and the reload. */
  test("TC001: Sharing a role with all child units except one records the exception", async ({
    rolesPage,
    rolesApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { role, excluded } = await test.step("Create a unit with two child units and a role in it", async () => {
      const defaultUnit = await organizationUnitsApi.getByPath("default");
      const owner = await createUnit(organizationUnitsApi, teardown, defaultUnit.id);
      await createUnit(organizationUnitsApi, teardown, owner.id);
      const excludedUnit = await createUnit(organizationUnitsApi, teardown, owner.id);
      const created = await rolesApi.create(TestDataFactory.generateUniqueId("e2e-role"), owner.id, []);
      teardown.add(`role ${created.id}`, () => rolesApi.deleteById(created.id));
      return { role: created, excluded: excludedUnit };
    });
    const access = rolesPage.organizationAccess;

    await test.step("Open the Organization Access tab", async () => {
      await rolesPage.gotoRoleDetails(role.id);
      await rolesPage.clickTab("Organization Access");
      await expect(access.scopeChoice(messages.ownerOnly)).toBeChecked({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Share with all child units, except one", async () => {
      await access.chooseScope(messages.chosenUnits);
      await access.chooseChildUnits(messages.allChildUnits);
      await access.addExceptions([excluded.name]);
      await expect(access.exception(excluded.name)).toBeVisible();
      await rolesPage.clickSaveChanges();
    });

    await test.step("Verify the policy through the role sharing API", async () => {
      const policies = await sharingPoliciesApi.list(`/roles/${role.id}`);
      expect(policies).toHaveLength(1);
      expect(policies[0].initiatingOuId).toBe(role.ouId);
      expect(policies[0].childUnits).toEqual({ mode: "all", excludedOuIds: [excluded.id] });
      expect(policies[0].otherTreeRoots).toBeUndefined();
    });

    await test.step("Reload and verify the tab shows the saved policy", async () => {
      await rolesPage.page.reload({ timeout: Timeouts.PAGE_LOAD });
      await rolesPage.clickTab("Organization Access");
      await expect(access.childUnitsChoice(messages.allChildUnits)).toBeChecked({
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(access.exception(excluded.name)).toBeVisible();
    });
  });

  /** TC002: Switch a shared role back to its own unit only, confirm, save, and verify the policy is gone. */
  test("TC002: Stopping sharing a role deletes its policy", async ({
    rolesPage,
    rolesApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { role, child } = await test.step("Create a role shared with a child unit", async () => {
      const defaultUnit = await organizationUnitsApi.getByPath("default");
      const owner = await createUnit(organizationUnitsApi, teardown, defaultUnit.id);
      const childUnit = await createUnit(organizationUnitsApi, teardown, owner.id);
      const created = await rolesApi.create(TestDataFactory.generateUniqueId("e2e-role"), owner.id, []);
      teardown.add(`role ${created.id}`, () => rolesApi.deleteById(created.id));
      await sharingPoliciesApi.share(`/roles/${created.id}`, {
        childUnits: { mode: "selected", units: [{ ouId: childUnit.id, reach: "unit" }] },
      });
      return { role: created, child: childUnit };
    });
    const access = rolesPage.organizationAccess;

    await test.step("Open the Organization Access tab", async () => {
      await rolesPage.gotoRoleDetails(role.id);
      await rolesPage.clickTab("Organization Access");
      await expect(access.grantedUnit(child.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Switch to the role's own unit only, confirm and save", async () => {
      await access.chooseScope(messages.ownerOnly);
      await access.confirmSwitch(messages.stopSharing);
      await expect(access.scopeChoice(messages.ownerOnly)).toBeChecked();
      await rolesPage.clickSaveChanges();
    });

    await test.step("Verify the policy is gone through the role sharing API", async () => {
      expect(await sharingPoliciesApi.list(`/roles/${role.id}`)).toEqual([]);
    });
  });

  /**
   * TC003: A role in a child unit offers the unit's own users and the users shared into it, not a sibling
   * unit's, and assigns a shared user.
   */
  test("TC003: A role in a child unit can be assigned to users shared into the unit", async ({
    rolesPage,
    rolesApi,
    usersApi,
    organizationUnitsApi,
    teardown,
  }) => {
    const setup = await test.step("Create two child units, a user in each, a shared user and a role", async () => {
      const defaultUnit = await organizationUnitsApi.getByPath("default");
      const parent = await createUnit(organizationUnitsApi, teardown, defaultUnit.id);
      const unit = await createUnit(organizationUnitsApi, teardown, parent.id);
      const sibling = await createUnit(organizationUnitsApi, teardown, parent.id);
      const createUserIn = async (ouId: string) => {
        const user = await usersApi.createUser(TestDataFactory.createUser(), "person", ouId);
        teardown.add(`user ${user.id}`, () => usersApi.deleteById(user.id));
        return user;
      };
      const own = await createUserIn(unit.id);
      const stranger = await createUserIn(sibling.id);
      const shared = await createUserIn(parent.id);
      await usersApi.share(shared.id, { childUnits: { mode: "selected", units: [{ ouId: unit.id, reach: "unit" }] } });
      const role = await rolesApi.create(TestDataFactory.generateUniqueId("e2e-role"), unit.id, []);
      teardown.add(`role ${role.id}`, () => rolesApi.deleteById(role.id));
      return { role, own, stranger, shared };
    });

    await test.step("Open the role's Add assignment dialog", async () => {
      await rolesPage.gotoRoleDetails(setup.role.id);
      await rolesPage.clickTab("Assignments");
      await rolesPage.openAddAssignment();
    });

    await test.step("Verify the unit's own and shared users are offered, and the sibling's user is not", async () => {
      await expect(rolesPage.assignmentCandidate(setup.own.id)).toBeVisible({
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(rolesPage.assignmentCandidate(setup.shared.id)).toBeVisible();
      await expect(rolesPage.assignmentCandidate(setup.stranger.id)).toHaveCount(0);
    });

    await test.step("Assign the shared user", async () => {
      await rolesPage.addAssignments([setup.shared.id]);
      await expect(rolesPage.assignmentRow(setup.shared.id)).toBeVisible({
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
    });

    await test.step("Verify the assignment through the role API", async () => {
      const assignments = await rolesApi.listAssignments(setup.role.id);
      expect(assignments.map(({ id, type }) => ({ id, type }))).toEqual([{ id: setup.shared.id, type: "user" }]);
    });
  });
});
