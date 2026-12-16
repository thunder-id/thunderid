// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Organization Sign-in Page Object
 *
 * The Gate's screens for signing in to an organization unit and signing up with one, as the shipped B2B flow templates
 * draw them: the credentials form with its SSO entry, the organization picker, the organization handle prompt and the
 * organization sign-up form. The Gate's flow components carry the template's input names and labels, not test ids.
 */

import type { Page } from "@playwright/test";
import { BasePage } from "../base.page";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { serverUrl } from "../../utils/api-request";

const messages = UIMessages.organizationSignIn;

export class OrganizationSignInPage extends BasePage {
  readonly usernameInput = this.page.locator('input[name="username"]');
  readonly passwordInput = this.page.locator('input[name="password"]');
  readonly signInButton = this.page.getByRole("button", { name: messages.signIn, exact: true });
  readonly signInWithSsoButton = this.page.getByRole("button", { name: messages.signInWithSso, exact: true });
  readonly organizationSelect = this.page.getByRole("combobox", { name: messages.organization });
  /** The organizations the open picker offers, without its placeholder. */
  readonly organizationOptions = this.page.getByRole("option", { disabled: false });
  readonly organizationHandleInput = this.page.locator('input[name="ouHandle"]');
  readonly organizationNameInput = this.page.locator('input[name="ouName"]');
  readonly continueButton = this.page.getByRole("button", { name: messages.continue, exact: true });
  readonly createOrganizationButton = this.page.getByRole("button", { name: messages.createOrganization });
  readonly errorAlert = this.page.getByRole("alert");

  constructor(page: Page) {
    super(page);
  }

  /** Start a sign-in at the authorization request `url`. */
  async open(url: string): Promise<void> {
    await this.page.goto(url, { timeout: Timeouts.PAGE_LOAD });
  }

  /** Start the application's sign-up on the Gate. */
  async openSignUp(applicationId: string): Promise<void> {
    await this.page.goto(`${serverUrl}${ConsoleRoutes.signup}?applicationId=${applicationId}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
  }

  /** Sign in with a username and password. */
  async signIn(username: string, password: string): Promise<void> {
    await this.usernameInput.fill(username);
    await this.passwordInput.fill(password);
    await this.signInButton.click();
  }

  /** Open the organization picker's list. */
  async openOrganizations(): Promise<void> {
    await this.organizationSelect.click();
  }

  /** Pick an organization from the open list and continue. */
  async pickOrganization(name: string): Promise<void> {
    await this.page.getByRole("option", { name, exact: true }).click();
    await this.continueButton.click();
  }

  /** Name the organization by its handle and continue. */
  async enterOrganizationHandle(handle: string): Promise<void> {
    await this.organizationHandleInput.fill(handle);
    await this.continueButton.click();
  }

  /** Choose the account's username and password on the sign-up form and continue. */
  async chooseCredentials(username: string, password: string): Promise<void> {
    await this.usernameInput.fill(username);
    await this.passwordInput.fill(password);
    await this.continueButton.click();
  }

  /** Name the organization the sign-up creates, with its handle, and create it. */
  async createOrganization(name: string, handle: string): Promise<void> {
    await this.organizationNameInput.fill(name);
    await this.organizationHandleInput.fill(handle);
    await this.createOrganizationButton.click();
  }

  /** The query of the client URL the browser lands on, once it starts with `url`. */
  async landedOn(url: string): Promise<URLSearchParams> {
    await this.page.waitForURL(current => current.href.startsWith(url), { timeout: Timeouts.REDIRECT });
    return new URL(this.page.url()).searchParams;
  }
}
