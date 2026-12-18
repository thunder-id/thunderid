// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Connection Details Page Object Model
 *
 * Covers the Authorization mapping section of a connection's Attribute configuration tab: adding a
 * mapping and the resource servers it offers for a permission target.
 */

import { Locator, Page } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";

export class ConnectionDetailsPage extends BasePage {
  readonly authorizationMapping: Locator;
  readonly addAuthorizationMappingButton: Locator;
  readonly targetTypeSelect: Locator;
  readonly resourceServerSelect: Locator;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    // The attribute mappings above it have an Add mapping button too, so the section is found by its heading:
    // the innermost element holding both the heading and an Add mapping button is the section itself.
    this.authorizationMapping = page
      .locator("div")
      .filter({ has: page.getByRole("heading", { name: "Authorization mapping", exact: true }) })
      .filter({ has: page.getByRole("button", { name: "Add mapping", exact: true }) })
      .last();
    this.addAuthorizationMappingButton = this.authorizationMapping.getByRole("button", {
      name: "Add mapping",
      exact: true,
    });
    this.targetTypeSelect = this.authorizationMapping.getByRole("combobox", { name: "Target type" });
    this.resourceServerSelect = this.authorizationMapping.getByRole("combobox", { name: "Resource server" });
  }

  async goto(vendor: string, connectionId: string) {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.connectionDetails(vendor, connectionId)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
  }

  /** Add an authorization mapping that targets permissions, which asks for a resource server. */
  async addPermissionMapping() {
    await this.addAuthorizationMappingButton.click();
    await this.targetTypeSelect.click();
    await this.page.getByRole("option", { name: "Permission", exact: true }).click();
  }

  /** Open the Resource server picker of the permission mapping; its options are the page's `option`s. */
  async openResourceServerPicker() {
    await this.resourceServerSelect.click();
    await this.page.getByRole("listbox").waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
  }
}
