// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Roles Page Object Model
 *
 * Covers the role details page's Assignments tab.
 */

import { Page, Locator } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { UIMessages } from "../../constants/ui-messages";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";

export class RolesPage extends BasePage {
  /** The confirmation shown before an assignment is removed. */
  readonly removeAssignmentDialog: Locator;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.removeAssignmentDialog = page.getByRole("dialog", {
      name: UIMessages.roleAssignmentRemoval.fromRoleTitle,
    });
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

  /** Click Remove on the assignee shown as `name`. */
  async clickRemoveAssignment(name: string) {
    await this.assignmentRow(name)
      .getByRole("button", { name: UIMessages.roleAssignmentRemoval.remove, exact: true })
      .click();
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
}
