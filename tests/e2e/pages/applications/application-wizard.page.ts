// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import { Locator, Page } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { BasePage } from "../base.page";

/**
 * The Console's create-application wizard, from the home page's "Create applications" to the new
 * application's page.
 */
export class ApplicationWizardPage extends BasePage {
  readonly nextButton: Locator;
  readonly mfaSettings: Locator;

  constructor(
    page: Page,
    private readonly baseUrl: string
  ) {
    super(page);
    this.nextButton = page.getByTestId("application-wizard-next-button");
    this.mfaSettings = page.getByTestId("application-configure-mfa-settings");
  }

  /**
   * Creates a full-stack application that signs in with a username and password and asks for a code
   * from an authenticator app, as an administrator would through the wizard.
   *
   * @returns The new application's id, read from the page the wizard opens.
   */
  async createFullStackAppWithTotp(name: string, hostedUrl: string, redirectUri: string): Promise<string> {
    const messages = UIMessages.applicationWizard;
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.home}`, { timeout: Timeouts.PAGE_LOAD });
    await this.page.getByRole("button", { name: messages.createApplications }).click();
    await this.page.getByRole("button", { name: messages.fullStackApp }).click();

    await this.page.getByRole("textbox", { name: messages.nameField }).fill(name);
    await this.nextButton.click();

    await this.mfaSettings.getByRole("button", { name: messages.expand }).click();
    await this.mfaSettings.getByRole("switch", { name: messages.totp }).click();
    await this.nextButton.click();
    // The sign-in approach and theme keep their defaults.
    await this.nextButton.click();

    await this.page.getByRole("textbox", { name: messages.hostedUrlField }).fill(hostedUrl);
    await this.page.getByRole("textbox", { name: messages.redirectUriField }).fill(redirectUri);
    await this.nextButton.click();

    await this.page.waitForURL(/\/console\/applications\/[^/?#]+$/, { timeout: Timeouts.REDIRECT });
    return new URL(this.page.url()).pathname.split("/").pop() ?? "";
  }
}
