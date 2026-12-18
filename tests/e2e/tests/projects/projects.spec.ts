// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Projects E2E Tests
 *
 * Covers the projects: creating one, the create page's handle checks, searching the list and opening a
 * project, and deleting one. Projects live on the Control Plane, so these tests set up and check
 * through its API, and are skipped where the run has no Control Plane (BASE_URL names the Data Plane).
 *
 * Required environment variables:
 * - BASE_URL: Control Plane console origin
 * - SERVER_URL: Data Plane origin
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 *
 * Optional:
 * - CP_SERVER_URL: Control Plane API base URL, where it is not BASE_URL
 */

import { expect, ProjectsApi, test, type ApiProject } from "../../fixtures/console";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { serverUrl } from "../../utils/api-request";
import { TestDataFactory } from "../../utils/test-data";

/** A suffix no other test or browser project uses, valid in a project handle. */
function uniqueSuffix(): string {
  return TestDataFactory.generateUniqueId().replace(/_/g, "");
}

test.describe("Projects", () => {
  test.skip(({ baseURL }) => new URL(baseURL!).origin === new URL(serverUrl).origin, "The run has no Control Plane");

  const createdHandles: string[] = [];

  test.afterAll(async ({ request }) => {
    const projectsApi = new ProjectsApi(request);
    for (const handle of createdHandles) await projectsApi.deleteByHandle(handle);
  });

  /** Creates a project through the API, to be removed in teardown. */
  async function createProject(projectsApi: ProjectsApi, label: string): Promise<ApiProject> {
    const suffix = uniqueSuffix();
    const project = await projectsApi.create(`e2e-${label}-${suffix}`, `E2E ${label} ${suffix}`);
    createdHandles.push(project.handle);
    return project;
  }

  /** TC001: Creating a project from the list opens it, with the handle derived from the name */
  test("TC001: Create a project", async ({ projectsPage, projectsApi }) => {
    const suffix = uniqueSuffix();
    const name = `E2E Project ${suffix}`;
    const handle = `e2e-project-${suffix}`;
    const description = "Created by the projects E2E test";
    createdHandles.push(handle);

    await test.step("Open the create page from the projects list", async () => {
      await projectsPage.goto();
      await projectsPage.clickAddProject();
    });

    await test.step("Fill the form and see the handle follow the name", async () => {
      await projectsPage.fillCreateForm({ name, description, managedTypes: ["Applications", "Roles"] });
      await expect(projectsPage.handleInput).toHaveValue(handle);
      await expect(projectsPage.createButton).toBeEnabled();
    });

    await test.step("Enter an invalid handle, then restore it", async () => {
      await projectsPage.handleInput.fill("Not A Handle!");
      await expect(projectsPage.handleFormatError).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(projectsPage.createButton).toBeDisabled();
      await projectsPage.handleInput.fill(handle);
      await expect(projectsPage.handleFormatError).toBeHidden();
      await expect(projectsPage.createButton).toBeEnabled();
    });

    await test.step("Create the project and land in it", async () => {
      await projectsPage.submitCreate();
      await expect(projectsPage.page).toHaveURL(projectsPage.projectHomeUrl(handle), { timeout: Timeouts.PAGE_LOAD });
    });

    await test.step("Verify the project via the Projects API", async () => {
      const project = await projectsApi.findByHandle(handle);
      expect(project).toEqual(
        expect.objectContaining({ handle, displayName: name, description, managedTypes: ["app", "role"] })
      );
    });
  });

  /** TC002: A handle another project already uses is refused, and the page stays open */
  test("TC002: Reject a handle another project uses", async ({ projectsPage, projectsApi }) => {
    const existing = await createProject(projectsApi, "taken");

    await projectsPage.gotoCreate();
    await projectsPage.fillCreateForm({ name: `E2E Duplicate ${uniqueSuffix()}`, handle: existing.handle });
    await projectsPage.submitCreate();

    await expect(projectsPage.createError).toContainText(UIMessages.projects.handleConflict, {
      timeout: Timeouts.ELEMENT_VISIBILITY,
    });
    await expect(projectsPage.page).toHaveURL(new RegExp(`${ConsoleRoutes.projectCreate}$`));
  });

  /** TC003: Searching the list for a project and opening its card enters the project */
  test("TC003: Search for and open a project", async ({ projectsPage, projectsApi }) => {
    const project = await createProject(projectsApi, "open");
    const other = await createProject(projectsApi, "other");

    await test.step("Search the list by the project's handle", async () => {
      await projectsPage.goto();
      await projectsPage.search(project.handle);
      await expect(projectsPage.projectCard(project.id)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(projectsPage.projectCard(other.id)).toBeHidden();
    });

    await test.step("Open the project from its card", async () => {
      await projectsPage.openProject(project.id);
      await expect(projectsPage.page).toHaveURL(projectsPage.projectHomeUrl(project.handle), {
        timeout: Timeouts.PAGE_LOAD,
      });
    });
  });

  /** TC004: Cancelling the delete confirmation keeps the project, and confirming it removes the project */
  test("TC004: Delete a project", async ({ projectsPage, projectsApi }) => {
    const project = await createProject(projectsApi, "delete");

    await test.step("Click delete on the project and cancel the confirmation", async () => {
      await projectsPage.goto();
      await projectsPage.clickDeleteProject(project.displayName);
      await expect(projectsPage.deleteDialog).toContainText(UIMessages.projects.deleteBody(project.displayName), {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await projectsPage.cancelDelete();
      await expect(projectsPage.deleteDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(projectsPage.projectCard(project.id)).toBeVisible();
    });

    await test.step("Verify the project is still there via the Projects API", async () => {
      expect(await projectsApi.findByHandle(project.handle)).toBeDefined();
    });

    await test.step("Click delete on the project and confirm", async () => {
      await projectsPage.clickDeleteProject(project.displayName);
      await expect(projectsPage.deleteDialog).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await projectsPage.confirmDelete();
      await expect(projectsPage.deleteDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(projectsPage.projectCard(project.id)).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Verify the project is gone via the Projects API", async () => {
      expect(await projectsApi.findByHandle(project.handle)).toBeUndefined();
    });
  });
});
