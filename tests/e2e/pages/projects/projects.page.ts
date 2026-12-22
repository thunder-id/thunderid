// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Projects Page Object Model
 *
 * Covers the projects list, its create page and the delete dialog.
 */

import { Page, Locator } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { UIMessages } from "../../constants/ui-messages";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";

export interface ProjectFormData {
  name: string;
  /** Left out to keep the handle the console derives from the name. */
  handle?: string;
  description?: string;
  /** The labels of the resource types to tick, as the create page lists them. */
  managedTypes?: string[];
}

export class ProjectsPage extends BasePage {
  // List page
  readonly addProjectButton: Locator;
  readonly searchInput: Locator;
  readonly emptyState: Locator;
  readonly deleteDialog: Locator;

  // Create page
  readonly nameInput: Locator;
  readonly handleInput: Locator;
  readonly handleFormatError: Locator;
  readonly descriptionInput: Locator;
  readonly createButton: Locator;
  readonly createError: Locator;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    // The list offers Add project, or Create a project in its place while there are no projects.
    this.addProjectButton = page
      .getByRole("button", { name: UIMessages.projects.add, exact: true })
      .or(page.getByRole("button", { name: UIMessages.projects.emptyCreate, exact: true }));
    this.searchInput = page.getByRole("textbox", { name: UIMessages.projects.search });
    this.emptyState = page.getByTestId("projects-empty");
    this.deleteDialog = page.getByRole("dialog", { name: UIMessages.projects.deleteTitle });

    this.nameInput = page.locator("#project-name-input");
    this.handleInput = page.locator("#project-handle-input");
    this.handleFormatError = page.getByText(UIMessages.projects.handleFormat);
    this.descriptionInput = page.locator("#project-description-input");
    this.createButton = page.getByRole("button", { name: UIMessages.projects.create, exact: true });
    this.createError = page.getByRole("alert");
  }

  /** Navigate to the projects list. */
  async goto() {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.projects}`, { timeout: Timeouts.PAGE_LOAD });
    await this.searchInput.or(this.emptyState).first().waitFor({ state: "visible", timeout: Timeouts.PAGE_LOAD });
  }

  /** Navigate straight to the create page. */
  async gotoCreate() {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.projectCreate}`, { timeout: Timeouts.PAGE_LOAD });
    await this.nameInput.waitFor({ state: "visible", timeout: Timeouts.PAGE_LOAD });
  }

  /** Matches the URL of the project with this handle, or of any page inside it. */
  projectHomeUrl(handle: string): RegExp {
    return new RegExp(`${ConsoleRoutes.projectHome(handle)}(/|$)`);
  }

  /** The card of the project with this id. */
  projectCard(projectId: string): Locator {
    return this.page.getByTestId(`project-card-${projectId}`);
  }

  /** Open a project by clicking its card. */
  async openProject(projectId: string) {
    await this.projectCard(projectId).click();
  }

  async search(query: string) {
    await this.searchInput.fill(query);
  }

  /** Click Add project and wait for the create page. */
  async clickAddProject() {
    await this.addProjectButton.click();
    await this.nameInput.waitFor({ state: "visible", timeout: Timeouts.PAGE_LOAD });
  }

  /** The checkbox of a resource type the project can manage, by its label. */
  managedTypeCheckbox(label: string): Locator {
    return this.page.getByRole("checkbox", { name: label, exact: true });
  }

  /** Fill the create form. Does not submit it. */
  async fillCreateForm(data: ProjectFormData) {
    await this.nameInput.fill(data.name);
    if (data.handle !== undefined) {
      await this.handleInput.fill(data.handle);
    }
    if (data.description) {
      await this.descriptionInput.fill(data.description);
    }
    for (const label of data.managedTypes ?? []) {
      await this.managedTypeCheckbox(label).check();
    }
  }

  async submitCreate() {
    await this.createButton.click();
  }

  /** Click the delete action on the card of the project shown as `name`. */
  async clickDeleteProject(name: string) {
    await this.page.getByRole("button", { name: UIMessages.projects.deleteLabel(name), exact: true }).click();
  }

  async confirmDelete() {
    await this.deleteDialog.getByRole("button", { name: UIMessages.projects.delete, exact: true }).click();
  }

  async cancelDelete() {
    await this.deleteDialog.getByRole("button", { name: UIMessages.projects.cancel, exact: true }).click();
  }
}
