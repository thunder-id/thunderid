// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Flow Editor Page Object Model
 *
 * Covers the flow editor's Share dialog: the Organization Access screen inside it, and the terms each
 * granted child unit holds the flow's variables on. The dialog only edits a draft; the editor's own
 * Save stores it, after the flow.
 */

import { Locator, Page, expect } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";
import { OrganizationAccessSettings } from "../components/organization-access";

const escape = (text: string): string => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** How long one attempt at an action that is retried as a whole may take. */
const ATTEMPT_TIMEOUT = 2_000;

export class FlowEditorPage extends BasePage {
  readonly shareButton: Locator;
  readonly saveButton: Locator;
  readonly shareDialog: Locator;
  readonly shareDoneButton: Locator;

  // The Share dialog's Organization Access screen: which organization units can use the flow
  readonly organizationAccess: OrganizationAccessSettings;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.shareButton = page.getByRole("button", { name: "Share", exact: true });
    this.saveButton = page.getByRole("button", { name: "Save", exact: true });
    this.shareDialog = page.getByRole("dialog", { name: /^Share flow/ });
    this.shareDoneButton = this.shareDialog.getByRole("button", { name: "Done", exact: true });
    this.organizationAccess = new OrganizationAccessSettings(page, this.shareDialog);
  }

  async goto(flowId: string) {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.flowEditor(flowId)}`, { timeout: Timeouts.PAGE_LOAD });
  }

  async openShare() {
    await this.shareButton.click();
    await this.shareDialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  async closeShare() {
    await this.shareDoneButton.click();
    await this.shareDialog.waitFor({ state: "hidden", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** Show the terms a granted child unit holds the flow's variables on. */
  async editTermsFor(unitName: string) {
    await this.shareDialog.getByRole("button", { name: `Edit terms for ${unitName}`, exact: true }).click();
  }

  /**
   * One variable's terms in the open unit's terms, expanded: its Editable switch and its Organization unit
   * default. Each variable is a section headed by its label then its identifier, and only one is open at a time.
   */
  async variableTerms(label: string, identifier: string): Promise<Locator> {
    const name = new RegExp(`^${escape(label)} ${escape(identifier)}\\b`);
    const header = this.shareDialog.getByRole("button", { name });
    if ((await header.getAttribute("aria-expanded")) !== "true") {
      await header.click();
    }
    return this.shareDialog.getByRole("region", { name });
  }

  /** Pin a choice variable's value for the open unit: an organization unit default it can't change. */
  async pinChoice(label: string, identifier: string, value: string) {
    const terms = await this.variableTerms(label, identifier);
    const select = terms.getByRole("combobox", { name: "Organization unit default" });
    const option = this.page.getByRole("option", { name: value, exact: true });
    // A click that lands while the section is still expanding leaves the list shut, so it is tried again.
    await expect(async () => {
      if (!(await option.isVisible())) await select.click();
      await option.click({ timeout: ATTEMPT_TIMEOUT });
    }).toPass({ timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** Let the open unit change a variable. */
  async makeEditable(label: string, identifier: string) {
    const terms = await this.variableTerms(label, identifier);
    const editable = terms.getByRole("switch", { name: "Editable" });
    // As above, a click mid-expansion can be lost; checking a switch that is already on does nothing.
    await expect(async () => {
      await editable.check({ timeout: ATTEMPT_TIMEOUT });
    }).toPass({ timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  async clickSave() {
    await this.saveButton.click();
  }
}
