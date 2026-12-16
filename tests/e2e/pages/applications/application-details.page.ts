// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Application Details Page Object Model
 *
 * Covers the application edit page's Organization Access tab and the save bar every tab shares.
 */

import { Locator, Page } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";
import { OrganizationAccessSettings } from "../components/organization-access";

export class ApplicationDetailsPage extends BasePage {
  readonly saveButton: Locator;
  readonly resetButton: Locator;

  // Organization Access tab: which organization units can use the application
  readonly organizationAccess: OrganizationAccessSettings;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.saveButton = page.getByRole("button", { name: "Save", exact: true });
    this.resetButton = page.getByRole("button", { name: "Reset", exact: true });
    this.organizationAccess = new OrganizationAccessSettings(page);
  }

  async goto(applicationId: string) {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.applicationDetails(applicationId)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
  }

  /** Save and wait for the save bar to leave; Save is relabelled while saving, so the wait is on Reset. */
  async clickSave() {
    await this.saveButton.click();
    await this.resetButton.waitFor({ state: "hidden", timeout: Timeouts.FORM_LOAD });
  }
}
