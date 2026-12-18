// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Projects E2E Tests
 *
 * Covers the projects: creating one, the create page's handle checks, searching the list, opening a
 * project and deleting one. Projects live on the Control Plane, so these tests set up and check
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
import { TestDataFactory } from "../../utils/test-data";

/** A suffix no other test or browser project uses, valid in a project handle. */
function uniqueSuffix(): string {
  return TestDataFactory.generateUniqueId().replace(/_/g, "");
}

test.describe("Projects", () => {
  test.skip(
    (process.env.BASE_URL || "https://localhost:8095") === (process.env.SERVER_URL || "https://localhost:8090"),
    "The run has no Control Plane"
  );

  const createdHandles: string[] = [];

  test.afterAll(async ({ request }) => {
    const projectsApi = new ProjectsApi(request);
    for (const handle of createdHandles) await projectsApi.deleteByHandle(handle);
  });

  /** Creates a project through the API, to be removed in teardown. */
  async function createProject(projectsApi: ProjectsApi, label: string): Promise<ApiProject> {
    const suffix = uniqueSuffix();
    const project = await projectsApi.create(`e2e-${label}-${suffix}`, `E2E ${label} ${suffix}`, `Created by ${label}`);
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

    await test.step("Create the project and land in it", async () => {
      await projectsPage.submitCreate();
      await expect(projectsPage.page).toHaveURL(new RegExp(`${ConsoleRoutes.projectHome(handle)}(/|$)`), {
        timeout: Timeouts.PAGE_LOAD,
      });
    });

    await test.step("Verify the project via the Projects API", async () => {
      const project = await projectsApi.findByHandle(handle);
      expect(project).toEqual(
        expect.objectContaining({ handle, displayName: name, description, managedTypes: ["app", "role"] })
      );
    });
  });

  /** TC002: A handle the API would refuse is caught on the create page */
  test("TC002: Reject an invalid handle", async ({ projectsPage }) => {
    await projectsPage.gotoCreate();

    await test.step("Enter a handle with characters a handle cannot have", async () => {
      await projectsPage.fillCreateForm({ name: `E2E Invalid ${uniqueSuffix()}`, handle: "Not A Handle!" });
      await expect(projectsPage.page.getByText(UIMessages.projects.handleFormat)).toBeVisible({
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(projectsPage.createButton).toBeDisabled();
    });

    await test.step("Correct the handle", async () => {
      await projectsPage.handleInput.fill(`e2e-valid-${uniqueSuffix()}`);
      await expect(projectsPage.page.getByText(UIMessages.projects.handleFormat)).toBeHidden();
      await expect(projectsPage.createButton).toBeEnabled();
    });
  });

  /** TC003: A handle another project already uses is refused, and the page stays open */
  test("TC003: Reject a handle another project uses", async ({ projectsPage, projectsApi }) => {
    const existing = await createProject(projectsApi, "taken");

    await projectsPage.gotoCreate();
    await projectsPage.fillCreateForm({ name: `E2E Duplicate ${uniqueSuffix()}`, handle: existing.handle });
    await projectsPage.submitCreate();

    await expect(projectsPage.createError).toContainText(UIMessages.projects.handleConflict, {
      timeout: Timeouts.ELEMENT_VISIBILITY,
    });
    await expect(projectsPage.page).toHaveURL(new RegExp(`${ConsoleRoutes.projectCreate}$`));
  });

  /** TC004: Searching the list keeps the projects whose name, handle or description match */
  test("TC004: Search projects", async ({ projectsPage, projectsApi }) => {
    const first = await createProject(projectsApi, "search");
    const second = await createProject(projectsApi, "search");

    await projectsPage.goto();
    await expect(projectsPage.projectCard(first.id)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    await expect(projectsPage.projectCard(second.id)).toBeVisible();

    await test.step("Search by one project's handle", async () => {
      await projectsPage.search(first.handle);
      await expect(projectsPage.projectCard(first.id)).toBeVisible();
      await expect(projectsPage.projectCard(second.id)).toBeHidden();
    });

    await test.step("Search for text no project has", async () => {
      await projectsPage.search(`no-such-project-${uniqueSuffix()}`);
      await expect(projectsPage.noMatchesMessage).toBeVisible();
      await expect(projectsPage.projectCard(first.id)).toBeHidden();
    });

    await test.step("Clear the search", async () => {
      await projectsPage.search("");
      await expect(projectsPage.projectCard(first.id)).toBeVisible();
      await expect(projectsPage.projectCard(second.id)).toBeVisible();
    });
  });

  /** TC005: Opening a project's card enters the project */
  test("TC005: Open a project", async ({ projectsPage, projectsApi }) => {
    const project = await createProject(projectsApi, "open");

    await projectsPage.goto();
    await projectsPage.openProject(project.id);

    await expect(projectsPage.page).toHaveURL(new RegExp(`${ConsoleRoutes.projectHome(project.handle)}(/|$)`), {
      timeout: Timeouts.PAGE_LOAD,
    });
  });

  /** TC006: Cancelling the delete confirmation keeps the project */
  test("TC006: Cancel deleting a project", async ({ projectsPage, projectsApi }) => {
    const project = await createProject(projectsApi, "keep");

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
  });

  /** TC007: Confirming the delete removes the project */
  test("TC007: Delete a project", async ({ projectsPage, projectsApi }) => {
    const project = await createProject(projectsApi, "delete");

    await test.step("Click delete on the project and confirm", async () => {
      await projectsPage.goto();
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
