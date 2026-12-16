// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Application Details Page Object Model
 *
 * Covers the application edit page's Organization Access tab and the save bar every tab shares.
 */

import { Locator, Page, expect } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";
import { OrganizationAccessSettings } from "../components/organization-access";

export class ApplicationDetailsPage extends BasePage {
  readonly saveButton: Locator;

  // Organization Access tab: which organization units can use the application
  readonly organizationAccess: OrganizationAccessSettings;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.saveButton = page.getByRole("button", { name: "Save", exact: true });
    this.organizationAccess = new OrganizationAccessSettings(page);
  }

  async goto(applicationId: string) {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.applicationDetails(applicationId)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
  }

  async clickSave() {
    await this.saveButton.click();
    await expect(this.saveButton).toBeHidden({ timeout: Timeouts.FORM_LOAD });
  }
}
