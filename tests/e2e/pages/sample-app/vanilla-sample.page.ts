// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Vanilla Sample Page Object
 *
 * Page Object Model for the vanilla sample (samples/apps/vanilla-sample): an app-native Next.js app
 * that renders its own sign-in form and proxies the flow and users APIs through its own server.
 */

import { Locator, Page } from "@playwright/test";
import { BasePage } from "../base.page";
import { Timeouts } from "../../constants/timeouts";

export class VanillaSamplePage extends BasePage {
  readonly usernameInput: Locator;
  readonly passwordInput: Locator;
  readonly signInButton: Locator;
  /** Shown once the app holds a session. Its label comes from the profile. */
  readonly accountMenuButton: Locator;

  constructor(page: Page) {
    super(page);
    this.usernameInput = page.getByPlaceholder("Enter your username");
    this.passwordInput = page.getByPlaceholder("Enter your password");
    this.signInButton = page.getByRole("button", { name: "Sign In", exact: true });
    this.accountMenuButton = page.locator("#account-menu-button");
  }

  async goto(url: string) {
    await this.page.goto(url);
  }

  /** An alert showing the given message, such as a success message or a notice on the sign-in page. */
  alert(message: string): Locator {
    return this.page.getByRole("alert").filter({ hasText: message });
  }

  /** Text that is exactly the given value, such as a profile attribute. */
  text(value: string): Locator {
    return this.page.getByText(value, { exact: true });
  }

  async signIn(username: string, password: string) {
    await this.usernameInput.waitFor({ timeout: Timeouts.PAGE_LOAD });
    await this.usernameInput.fill(username);
    await this.passwordInput.fill(password);
    await this.signInButton.click();
  }

  /** Opens the Profile page from the account menu. */
  async openProfile() {
    await this.accountMenuButton.click();
    await this.page.getByRole("menuitem", { name: "Profile" }).click();
    await this.page.waitForURL("**/profile", { timeout: Timeouts.PAGE_LOAD });
  }

  /** Edits one profile attribute through the Edit form and saves it. */
  async editAttribute(label: string, value: string) {
    await this.page.getByRole("button", { name: "Edit", exact: true }).click();
    await this.page.getByRole("textbox", { name: label, exact: true }).fill(value);
    await this.page.getByRole("button", { name: "Save", exact: true }).click();
  }

  async updatePassword(currentPassword: string, newPassword: string) {
    await this.page.getByRole("textbox", { name: "Current Password", exact: true }).fill(currentPassword);
    await this.page.getByRole("textbox", { name: "New Password", exact: true }).fill(newPassword);
    await this.page.getByRole("textbox", { name: "Confirm Password", exact: true }).fill(newPassword);
    await this.page.getByRole("button", { name: "Update Password", exact: true }).click();
  }

  async signOut() {
    await this.accountMenuButton.click();
    await this.page.getByRole("menuitem", { name: "Logout" }).click();
  }
}
