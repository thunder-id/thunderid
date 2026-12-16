// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Applications E2E Tests - Organization Access
 *
 * Covers sharing an application from its Organization Access tab: with a child unit and every unit
 * below it, and, from a top organization unit, with another organization tree. Units and applications
 * are created through the API, each test its own.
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
  type ApiApplication,
  type ApiOrganizationUnit,
  type ApplicationsApi,
  type OrganizationUnitsApi,
} from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { TestDataFactory } from "../../utils/test-data";
import type { TeardownList } from "../../utils/teardown";

const { organizationAccess: messages } = UIMessages;

/** Create a uniquely named unit under `parent`, or a root unit when it is null, removed once the test ends. */
async function createUnit(
  units: OrganizationUnitsApi,
  teardown: TeardownList,
  parent: string | null
): Promise<ApiOrganizationUnit> {
  const handle = TestDataFactory.generateUniqueId("e2e-ou");
  const unit = await units.create(handle, `E2E unit ${handle}`, parent);
  teardown.add(`organization unit ${unit.id}`, () => units.deleteById(unit.id));
  return unit;
}

/** Create an application in `ouId`, removed once the test ends. */
async function createApplication(
  applications: ApplicationsApi,
  teardown: TeardownList,
  ouId: string
): Promise<ApiApplication> {
  const name = TestDataFactory.generateUniqueId("e2e-app");
  const application = await applications.create({ name, type: "fullstack", ouId });
  teardown.add(`application ${application.id}`, () => applications.deleteById(application.id));
  return application;
}

test.describe("Applications - Organization Access", { tag: TestTags.B2B }, () => {
  /** TC001: Share an application with a child unit and every unit below it, and verify the policy and the reload. */
  test("TC001: Sharing an application with a child unit and the units below it records a subtree grant", async ({
    applicationDetailsPage,
    applicationsApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { application, child } =
      await test.step("Create a unit with a child unit and an application in it", async () => {
        const defaultUnit = await organizationUnitsApi.getByPath("default");
        const owner = await createUnit(organizationUnitsApi, teardown, defaultUnit.id);
        const unit = await createUnit(organizationUnitsApi, teardown, owner.id);
        return { application: await createApplication(applicationsApi, teardown, owner.id), child: unit };
      });
    const access = applicationDetailsPage.organizationAccess;

    await test.step("Open the Organization Access tab", async () => {
      await applicationDetailsPage.goto(application.id);
      await applicationDetailsPage.clickTab("Organization Access");
      await expect(access.scopeChoice(messages.ownerOnly)).toBeChecked({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Grant the child unit and every unit below it, and save", async () => {
      await access.chooseScope(messages.chosenUnits);
      await access.chooseChildUnits(messages.selectedChildUnits);
      await access.grantChildUnits([{ name: child.name, reach: "Include all OUs below" }]);
      await expect(access.grantedUnit(child.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await applicationDetailsPage.clickSave();
    });

    await test.step("Verify the policy through the application sharing API", async () => {
      const policies = await sharingPoliciesApi.list(`/applications/${application.id}`);
      expect(policies).toHaveLength(1);
      expect(policies[0].childUnits).toEqual({ mode: "selected", units: [{ ouId: child.id, reach: "subtree" }] });
      expect(policies[0].otherTreeRoots).toBeUndefined();
    });

    await test.step("Reload and verify the tab shows the grant and its reach", async () => {
      await applicationDetailsPage.page.reload({ timeout: Timeouts.PAGE_LOAD });
      await applicationDetailsPage.clickTab("Organization Access");
      await expect(access.reachButton(child.name, "Include all OUs below")).toHaveAttribute("aria-pressed", "true", {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
    });
  });

  /**
   * TC002: Share an application owned by a top organization unit with another tree, and verify the policy names the
   * tree's top unit. Only a top unit may share outside its own tree unless the deployment allows child units to.
   */
  test("TC002: Sharing an application with another tree records the tree's top unit", async ({
    applicationDetailsPage,
    applicationsApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { application, tree } = await test.step("Create two trees and an application in the first", async () => {
      const owner = await createUnit(organizationUnitsApi, teardown, null);
      const otherTree = await createUnit(organizationUnitsApi, teardown, null);
      return { application: await createApplication(applicationsApi, teardown, owner.id), tree: otherTree };
    });
    const access = applicationDetailsPage.organizationAccess;

    await test.step("Open the Organization Access tab", async () => {
      await applicationDetailsPage.goto(application.id);
      await applicationDetailsPage.clickTab("Organization Access");
      await expect(access.scopeChoice(messages.ownerOnly)).toBeChecked({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Grant the other tree and save", async () => {
      await access.chooseScope(messages.chosenUnits);
      await access.chooseTrees(messages.selectedTrees);
      await access.grantTrees([tree.name]);
      await expect(access.grantedUnit(tree.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await applicationDetailsPage.clickSave();
    });

    await test.step("Verify the policy through the application sharing API", async () => {
      const policies = await sharingPoliciesApi.list(`/applications/${application.id}`);
      expect(policies).toHaveLength(1);
      expect(policies[0].otherTreeRoots).toEqual({ mode: "selected", units: [{ ouId: tree.id }] });
    });
  });
});
