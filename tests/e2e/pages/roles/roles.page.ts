// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Roles Page Object Model
 *
 * Covers the role details page: the Permissions tab's resource servers, the Assignments tab and its
 * Add assignment dialog, and the Organization Access tab.
 */

import { Page, Locator } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { UIMessages } from "../../constants/ui-messages";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";
import { OrganizationAccessSettings } from "../components/organization-access";

export class RolesPage extends BasePage {
  /** The confirmation shown before an assignment is removed. */
  readonly removeAssignmentDialog: Locator;

  readonly activeTabPanel: Locator;
  readonly saveChangesButton: Locator;
  readonly resetChangesButton: Locator;
  readonly addAssignmentButton: Locator;
  readonly addAssignmentDialog: Locator;

  // Organization Access tab: where the role is available
  readonly organizationAccess: OrganizationAccessSettings;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.removeAssignmentDialog = page.getByRole("dialog", {
      name: UIMessages.roleAssignmentRemoval.fromRoleTitle,
    });
    this.activeTabPanel = page.locator('[role="tabpanel"]:not([hidden])');
    this.saveChangesButton = page.getByRole("button", { name: "Save changes", exact: true });
    this.resetChangesButton = page.getByRole("button", { name: "Reset", exact: true });
    this.addAssignmentButton = this.activeTabPanel.getByRole("button", { name: "Add", exact: true });
    this.addAssignmentDialog = page.getByRole("dialog", { name: "Add assignment" });
    this.organizationAccess = new OrganizationAccessSettings(page);
  }

  /** Navigate directly to a role's details page by id. */
  async gotoRoleDetails(roleId: string) {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.roleDetails(roleId)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
  }

  /** The Assignments table row of the assignee shown as `name`. */
  assignmentRow(name: string): Locator {
    return this.page.getByRole("row").filter({ hasText: name });
  }

  /** The Remove action on the assignee shown as `name`. */
  assignmentRemoveButton(name: string): Locator {
    return this.assignmentRow(name).getByRole("button", { name: UIMessages.roleAssignmentRemoval.remove, exact: true });
  }

  /** The Read only marker a mandated assignment shows in place of Remove. */
  assignmentReadOnlyMarker(name: string): Locator {
    return this.assignmentRow(name).getByRole("button", {
      name: UIMessages.roleAssignmentRemoval.readOnly,
      exact: true,
    });
  }

  /** Click Remove on the assignee shown as `name`. */
  async clickRemoveAssignment(name: string) {
    await this.assignmentRemoveButton(name).click();
  }

  async confirmRemoveAssignment() {
    await this.removeAssignmentDialog
      .getByRole("button", { name: UIMessages.roleAssignmentRemoval.remove, exact: true })
      .click();
  }

  async cancelRemoveAssignment() {
    await this.removeAssignmentDialog
      .getByRole("button", { name: UIMessages.roleAssignmentRemoval.cancel, exact: true })
      .click();
  }

  /** A candidate the Add assignment dialog offers, by the name or the ID it shows. */
  assignmentCandidate(nameOrId: string): Locator {
    return this.addAssignmentDialog.getByRole("row").filter({ hasText: nameOrId });
  }

  /** Open the Add assignment dialog from the Assignments tab, on its Users tab. */
  async openAddAssignment() {
    await this.addAssignmentButton.click();
    await this.addAssignmentDialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** Select candidates by the name or the ID they show, and add them. */
  async addAssignments(namesOrIds: string[]) {
    for (const nameOrId of namesOrIds) {
      // The grid re-renders the checkbox once the selection changes, so the wait is on the row's selection instead.
      const candidate = this.assignmentCandidate(nameOrId);
      await candidate.getByRole("checkbox", { name: "Select row" }).click();
      await candidate
        .and(this.page.locator('[aria-selected="true"]'))
        .waitFor({ timeout: Timeouts.ELEMENT_VISIBILITY });
    }
    // The button counts what is selected: "Add selected (2)".
    await this.addAssignmentDialog.getByRole("button", { name: /^Add selected\b/ }).click();
    await this.addAssignmentDialog.waitFor({ state: "hidden", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /**
   * A resource server's header row in the Permissions tab: its expand button, its select-all checkbox,
   * its name and a Shared chip when the role's unit is only shared it. Every ancestor of the checkbox
   * contains it, and the last of them in document order is the innermost: the row itself.
   */
  permissionsServer(name: string): Locator {
    return this.activeTabPanel
      .locator("div")
      .filter({ has: this.page.getByRole("checkbox", { name, exact: true }) })
      .last();
  }

  /** The Shared chip on a resource server's header row in the Permissions tab. */
  permissionsServerSharedMarker(name: string): Locator {
    return this.permissionsServer(name).getByText(UIMessages.organizationAccess.sharedMarker, { exact: true });
  }

  /** Save and wait for the save bar to leave; Save changes is relabelled while saving, so the wait is on Reset. */
  async clickSaveChanges() {
    await this.saveChangesButton.click();
    await this.resetChangesButton.waitFor({ state: "hidden", timeout: Timeouts.FORM_LOAD });
  }
}
