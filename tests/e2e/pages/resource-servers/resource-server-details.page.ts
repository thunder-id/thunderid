// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Resource Server Details Page Object Model
 *
 * Covers the resource server edit page's Organization Access tab and its save bar.
 */

import { Locator, Page, expect } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";
import { OrganizationAccessSettings } from "../components/organization-access";

export class ResourceServerDetailsPage extends BasePage {
  readonly saveButton: Locator;

  // Organization Access tab: which organization units can use the resource server
  readonly organizationAccess: OrganizationAccessSettings;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.saveButton = page.getByRole("button", { name: "Save", exact: true });
    this.organizationAccess = new OrganizationAccessSettings(page);
  }

  async goto(resourceServerId: string) {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.resourceServerDetails(resourceServerId)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
  }

  async clickSave() {
    await this.saveButton.click();
    await expect(this.saveButton).toBeHidden({ timeout: Timeouts.FORM_LOAD });
  }
}
