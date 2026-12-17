// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Role Assignment Removal E2E Tests
 *
 * Covers the confirmation shown before a role assignment is removed, from a role's Assignments tab
 * and from a user's Roles tab. Each test creates its own user and role through the API and checks
 * the outcome through the API.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import { expect, RolesApi, test, UsersApi, type ApiRole, type ApiUser } from "../../fixtures/console";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { TestDataFactory } from "../../utils/test-data";

test.describe("Roles - Remove Role Assignment", () => {
  const createdRoles: string[] = [];
  const createdUsers: string[] = [];

  test.afterAll(async ({ request }) => {
    const rolesApi = new RolesApi(request);
    const usersApi = new UsersApi(request);
    for (const id of createdRoles) await rolesApi.deleteById(id);
    for (const id of createdUsers) await usersApi.deleteById(id);
  });

  /** Creates a user and a role assigned to it. */
  async function setUp(usersApi: UsersApi, rolesApi: RolesApi): Promise<{ user: ApiUser; role: ApiRole }> {
    const user = await usersApi.createUser(TestDataFactory.createUser());
    createdUsers.push(user.id);
    const role = await rolesApi.create(TestDataFactory.generateUniqueId("role"), user.ouId, [
      { id: user.id, type: "user" },
    ]);
    createdRoles.push(role.id);
    return { user, role };
  }

  /** TC001: Cancelling the confirmation on a role's Assignments tab keeps the assignment */
  test("TC001: Cancel removing an assignment from a role", async ({ rolesPage, usersApi, rolesApi }) => {
    const { user, role } = await setUp(usersApi, rolesApi);
    const username = String(user.attributes.username);

    await test.step("Click Remove on the assignment and cancel the confirmation", async () => {
      await rolesPage.gotoRoleDetails(role.id);
      await rolesPage.clickTab("Assignments");
      await rolesPage.clickRemoveAssignment(username);
      await expect(rolesPage.removeAssignmentDialog).toContainText(
        UIMessages.roleAssignmentRemoval.fromRoleBody(username),
        { timeout: Timeouts.ELEMENT_VISIBILITY }
      );
      await rolesPage.cancelRemoveAssignment();
      await expect(rolesPage.removeAssignmentDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(rolesPage.assignmentRow(username)).toBeVisible();
    });

    await test.step("Verify the assignment is still there via the Roles API", async () => {
      expect(await rolesApi.listAssignments(role.id)).toEqual([expect.objectContaining({ id: user.id })]);
    });
  });

  /** TC002: Confirming on a role's Assignments tab removes the assignment */
  test("TC002: Remove an assignment from a role", async ({ rolesPage, usersApi, rolesApi }) => {
    const { user, role } = await setUp(usersApi, rolesApi);
    const username = String(user.attributes.username);

    await test.step("Click Remove on the assignment and confirm", async () => {
      await rolesPage.gotoRoleDetails(role.id);
      await rolesPage.clickTab("Assignments");
      await rolesPage.clickRemoveAssignment(username);
      await expect(rolesPage.removeAssignmentDialog).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await rolesPage.confirmRemoveAssignment();
      await expect(rolesPage.removeAssignmentDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(rolesPage.assignmentRow(username)).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Verify the assignment is gone via the Roles API", async () => {
      expect(await rolesApi.listAssignments(role.id)).toEqual([]);
    });
  });

  /** TC003: Cancelling the confirmation on a user's Roles tab keeps the role */
  test("TC003: Cancel removing a role from a user", async ({ usersPage, usersApi, rolesApi }) => {
    const { user, role } = await setUp(usersApi, rolesApi);

    await test.step("Click remove on the role and cancel the confirmation", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab("Roles");
      await usersPage.clickRemoveRole(role.name);
      await expect(usersPage.removeRoleDialog).toContainText(UIMessages.roleAssignmentRemoval.fromUserBody(role.name), {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await usersPage.cancelRemoveRole();
      await expect(usersPage.removeRoleDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Verify the user still holds the role via the Roles API", async () => {
      expect(await rolesApi.listAssignments(role.id)).toEqual([expect.objectContaining({ id: user.id })]);
    });
  });

  /** TC004: Confirming on a user's Roles tab removes the role */
  test("TC004: Remove a role from a user", async ({ usersPage, usersApi, rolesApi }) => {
    const { user, role } = await setUp(usersApi, rolesApi);

    await test.step("Click remove on the role and confirm", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab("Roles");
      await usersPage.clickRemoveRole(role.name);
      await expect(usersPage.removeRoleDialog).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await usersPage.confirmRemoveRole();
      await expect(usersPage.removeRoleDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Verify the role is gone from the user via the Roles API", async () => {
      expect(await rolesApi.listAssignments(role.id)).toEqual([]);
    });
  });
});
