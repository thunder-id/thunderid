// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Agent Details Page Object Model
 *
 * Encapsulates an agent's details page. Covers the header's lifecycle controls (the Actions menu,
 * its dialogs and the status banner) through the shared AccountStatusControls component, and the
 * Sessions tab through the shared SessionsPanel. Also covers the Credentials tab's reset dialog.
 *
 * @example
 * const agentDetails = new AgentDetailsPage(page, baseUrl);
 * await agentDetails.goto(agentId);
 * await agentDetails.accountStatus.chooseAction("Suspend");
 */

import { Locator, Page } from "@playwright/test";
import { ConsoleRoutes } from "../../configs/routes/console-routes";
import { Timeouts } from "../../constants/timeouts";
import { BasePage } from "../base.page";
import { AccountStatusControls } from "../components/account-status-controls";
import { SessionsPanel } from "../components/sessions-panel";

export class AgentDetailsPage extends BasePage {
  readonly baseUrl: string;

  readonly accountStatus: AccountStatusControls;

  // Sessions tab: the sessions the agent signed in to as itself, and the dialog that revokes them
  readonly sessions: SessionsPanel;

  // An external owner's verification: its status, and the panel on the Advanced tab that sends the owner a link.
  readonly ownerNotVerified: Locator;
  readonly ownerVerificationPanel: Locator;
  readonly sendOwnerVerificationButton: Locator;

  // Credentials tab: the reset dialog, and its way of emailing the agent's owner a link to set the new value
  readonly credentialResetDialog: Locator;
  readonly ownerLinkOption: Locator;
  readonly sendResetLinkButton: Locator;
  readonly cancelResetButton: Locator;
  readonly credentialResetError: Locator;

  constructor(page: Page, baseUrl: string) {
    super(page);
    this.baseUrl = baseUrl;
    this.accountStatus = new AccountStatusControls(page);
    this.sessions = new SessionsPanel(page);
    this.ownerNotVerified = page.getByTestId("agent-owner-not-verified");
    this.ownerVerificationPanel = page.getByTestId("agent-owner-verification");
    this.sendOwnerVerificationButton = page.getByTestId("agent-owner-send-verification");
    this.credentialResetDialog = page.getByRole("dialog");
    this.ownerLinkOption = this.credentialResetDialog.getByRole("radio", { name: /^email the agent's owner a link/i });
    this.sendResetLinkButton = this.credentialResetDialog.getByRole("button", { name: /^send reset link$/i });
    this.cancelResetButton = this.credentialResetDialog.getByRole("button", { name: /^cancel$/i });
    this.credentialResetError = this.credentialResetDialog.getByTestId("credential-reset-error");
  }

  /** Navigate straight to an agent's details page by id and wait for its tabs. */
  async goto(agentId: string): Promise<void> {
    await this.page.goto(`${this.baseUrl}${ConsoleRoutes.agentDetails(agentId)}`, {
      timeout: Timeouts.PAGE_LOAD,
    });
    await this.page.getByRole("tablist").first().waitFor({ state: "visible", timeout: Timeouts.PAGE_LOAD });
  }

  /** The Reset button of a credential on the open Credentials tab, such as "Password". */
  resetButton(fieldLabel: string): Locator {
    return this.page.getByRole("tabpanel").getByRole("button", { name: new RegExp(`^reset ${fieldLabel}$`, "i") });
  }

  /** Open the Credentials tab and the reset dialog of the credential named. */
  async openCredentialReset(fieldLabel: string = "Password"): Promise<void> {
    await this.page.getByRole("tab", { name: /^credentials$/i }).click();
    const button = this.resetButton(fieldLabel);
    await button.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    await button.click();
    await this.credentialResetDialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** In the open reset dialog, choose emailing the agent's owner a link instead of setting the value. */
  async chooseOwnerLink(): Promise<void> {
    await this.ownerLinkOption.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    await this.ownerLinkOption.check();
  }
}
