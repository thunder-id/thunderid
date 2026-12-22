// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * HTTP Email Provider Page Object Model
 *
 * Encapsulates an HTTP email provider (the `email-http` connection type) in the Console: the custom
 * connection wizard that creates one, and the connection's details page. The configure step and the
 * General tab render the same fields, so the field locators serve both.
 *
 * @example
 * const provider = new EmailHttpProviderPage(page, baseUrl);
 * await provider.startCreate();
 * await provider.enterName("Notification Service");
 * await provider.fillForm({ url: "http://localhost:8099/email" });
 * await provider.create();
 */

import { Locator, Page } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { BasePage } from "../base.page";

export const EMAIL_HTTP_CONNECTION_TYPE = "email-http";

export type EmailHttpProviderFormData = {
  url: string;
  fromAddress?: string;
  fromName?: string;
  header?: { name: string; value: string };
  bearerToken?: string;
};

export class EmailHttpProviderPage extends BasePage {
  readonly baseUrl: string;

  // Wizard
  readonly addCustomConnectionCard: Locator;
  readonly typeOption: Locator;
  readonly nameInput: Locator;
  readonly continueButton: Locator;
  readonly createButton: Locator;

  // Configure step and General tab
  readonly urlInput: Locator;
  readonly fromAddressInput: Locator;
  readonly fromNameInput: Locator;
  readonly addHeaderButton: Locator;
  readonly headerNameInput: Locator;
  readonly headerValueInput: Locator;
  readonly headerError: Locator;
  readonly authenticationMethodSelect: Locator;
  readonly bearerTokenInput: Locator;
  readonly replaceBearerTokenButton: Locator;

  // Details page
  readonly generalTab: Locator;
  readonly credentialsChangedWarning: Locator;
  readonly saveChangesButton: Locator;

  constructor(page: Page, baseUrl: string) {
    super(page);
    this.baseUrl = baseUrl;
    this.addCustomConnectionCard = page.getByTestId("connection-add-custom-card");
    this.typeOption = page.getByTestId(`connection-type-option-${EMAIL_HTTP_CONNECTION_TYPE}`);
    this.nameInput = page.getByTestId("connection-name-input");
    this.continueButton = page.getByTestId("wizard-continue");
    this.createButton = page.getByTestId("wizard-create");

    this.urlInput = page.locator("#connection-field-url");
    this.fromAddressInput = page.locator("#connection-field-fromAddress");
    this.fromNameInput = page.locator("#connection-field-fromName");
    this.addHeaderButton = page.getByTestId("connection-field-headers-add");
    this.headerNameInput = page.locator("#connection-field-headers-name-1");
    this.headerValueInput = page.locator("#connection-field-headers-value-1");
    this.headerError = page
      .getByTestId("connection-field-headers-rows")
      .getByText(UIMessages.emailHttpProvider.reservedHeaders);
    this.authenticationMethodSelect = page.locator('[id="connection-field-authentication-type"]');
    this.bearerTokenInput = page.locator('[id="connection-field-authentication.properties.token"]');
    // Shown in place of the token field while a stored token is kept.
    this.replaceBearerTokenButton = page.getByTestId("connection-field-authentication.properties.token-replace");

    this.generalTab = page.getByTestId("connection-tab-general");
    this.credentialsChangedWarning = page
      .getByRole("alert")
      .filter({ hasText: UIMessages.emailHttpProvider.credentialsChanged });
    this.saveChangesButton = page.getByRole("button", { name: UIMessages.emailHttpProvider.saveChanges });
  }

  /**
   * Open the custom connection wizard from the connections list and pick the HTTP email provider,
   * which moves the wizard on to the name step.
   */
  async startCreate(): Promise<void> {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.connections}`, { timeout: Timeouts.PAGE_LOAD });
    await this.addCustomConnectionCard.click({ timeout: Timeouts.PAGE_LOAD });
    await this.typeOption.click();
    await this.nameInput.waitFor({ state: "visible", timeout: Timeouts.FORM_LOAD });
  }

  /** Name the connection on the wizard's details step and move on to the configure step. */
  async enterName(name: string): Promise<void> {
    await this.nameInput.fill(name);
    await this.continueButton.click();
    await this.urlInput.waitFor({ state: "visible", timeout: Timeouts.FORM_LOAD });
  }

  /** Fill the configure step's fields. Fields left out of `data` are not touched. */
  async fillForm(data: EmailHttpProviderFormData): Promise<void> {
    await this.urlInput.fill(data.url);
    if (data.fromAddress !== undefined) {
      await this.fromAddressInput.fill(data.fromAddress);
    }
    if (data.fromName !== undefined) {
      await this.fromNameInput.fill(data.fromName);
    }
    if (data.header) {
      await this.fillHeader(data.header);
    }
    if (data.bearerToken !== undefined) {
      await this.chooseAuthenticationMethod(UIMessages.emailHttpProvider.bearerToken);
      await this.bearerTokenInput.fill(data.bearerToken);
    }
  }

  /** Fill the first header row, adding it when the form shows none. */
  async fillHeader(header: { name: string; value: string }): Promise<void> {
    if (!(await this.headerNameInput.isVisible())) {
      await this.addHeaderButton.click();
    }
    await this.headerNameInput.fill(header.name);
    await this.headerValueInput.fill(header.value);
  }

  /** Pick an authentication method by its label. */
  async chooseAuthenticationMethod(label: string): Promise<void> {
    await this.authenticationMethodSelect.click();
    await this.page.getByRole("option", { name: label, exact: true }).click();
  }

  /** Create the connection and wait for its details page. */
  async create(): Promise<void> {
    await this.createButton.click();
    await this.generalTab.waitFor({ state: "visible", timeout: Timeouts.PAGE_LOAD });
  }

  /** Navigate straight to a provider's details page by id and wait for its General tab. */
  async goto(id: string): Promise<void> {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.connectionDetails(EMAIL_HTTP_CONNECTION_TYPE, id)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
    await this.urlInput.waitFor({ state: "visible", timeout: Timeouts.PAGE_LOAD });
  }
}
