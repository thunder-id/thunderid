// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Authenticator App Sign-in Page Object Model
 *
 * The Gate screens of a sign-in through the "Password + TOTP" flow template: the password screen, the screen
 * that sets up an authenticator app (QR code, setup key and countdown), and the screen that asks an End-User who
 * has an app for a code.
 */

import { createHash, randomBytes } from "crypto";
import { Locator, Page } from "@playwright/test";
import { GateLoginPage } from "../gate-login.page";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { serverUrl } from "../../utils/api-request";

export class TotpSigninPage extends GateLoginPage {
  readonly setupTitle: Locator;
  readonly openInAppLink: Locator;
  readonly showSetupKeyToggle: Locator;
  readonly countdown: Locator;
  readonly codeTitle: Locator;
  readonly entryLabel: Locator;
  readonly errorAlert: Locator;
  readonly firstCodeDigit: Locator;

  constructor(page: Page) {
    super(page);
    const messages = UIMessages.signIn.totp;
    this.setupTitle = page.getByText(messages.setupTitle);
    this.openInAppLink = page.getByRole("link", { name: messages.openInApp });
    this.showSetupKeyToggle = page.getByRole("button", { name: messages.showSetupKey });
    this.countdown = page.getByText(messages.expiresIn);
    this.codeTitle = page.getByText(messages.codeTitle);
    this.entryLabel = page.getByText(messages.entryLabel, { exact: true });
    this.errorAlert = page.locator(".MuiAlert-colorError");
    this.firstCodeDigit = page.getByLabel("OTP digit 1");
  }

  /**
   * Start a sign-in at the authorization endpoint, which sends the browser to the Gate. It sends a PKCE challenge,
   * which applications created in the Console's wizard require. The tests never redeem the code, so the verifier
   * is not kept.
   */
  async startSignIn(clientId: string, redirectUri: string) {
    const params = new URLSearchParams({
      response_type: "code",
      client_id: clientId,
      redirect_uri: redirectUri,
      scope: "openid",
      state: `e2e-${Date.now()}`,
      code_challenge: createHash("sha256").update(randomBytes(32).toString("base64url")).digest("base64url"),
      code_challenge_method: "S256",
    });
    await this.page.goto(`${serverUrl}/oauth2/authorize?${params.toString()}`, { timeout: Timeouts.PAGE_LOAD });
  }

  /** The otpauth:// URI behind the "Open in authenticator app" link, which the QR code also holds. */
  async otpauthUri(): Promise<string> {
    await this.openInAppLink.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    return (await this.openInAppLink.getAttribute("href")) ?? "";
  }

  /** The seconds the setup screen's countdown shows as left. */
  async countdownSeconds(): Promise<number> {
    const text = (await this.countdown.textContent()) ?? "";
    const [, minutes = "0", seconds = "0"] = text.match(/(\d+):(\d{2})/) ?? [];
    return Number(minutes) * 60 + Number(seconds);
  }

  /**
   * Whether the error is shown between the countdown and the code field, next to the form it is about. Without
   * that, the error is shown at the top of the step, above the QR code, which is also above the code field.
   */
  async isErrorBetweenCountdownAndCodeField(): Promise<boolean> {
    const errorBox = await this.errorAlert.boundingBox();
    const countdownBox = await this.countdown.boundingBox();
    const codeBox = await this.firstCodeDigit.boundingBox();
    return Boolean(
      errorBox &&
        countdownBox &&
        codeBox &&
        errorBox.y >= countdownBox.y + countdownBox.height &&
        errorBox.y + errorBox.height <= codeBox.y
    );
  }

  /** The value the entry list shows beside its label. */
  entryValue(value: string): Locator {
    return this.page.locator('[class*="Flow--key-value-list"]').getByText(value, { exact: true });
  }

  /** The setup key shown under the QR code for an End-User who cannot scan it. */
  setupKeyText(setupKey: string): Locator {
    return this.page.getByText(setupKey, { exact: true });
  }

  /** Type a code into the one-box-per-digit code field. */
  async fillCode(code: string) {
    for (const [index, digit] of code.split("").entries()) {
      await this.page.getByLabel(`OTP digit ${index + 1}`).fill(digit);
    }
  }

  /** Submit the setup screen's code. */
  async submitSetupCode(code: string) {
    await this.fillCode(code);
    await this.page.getByRole("button", { name: UIMessages.signIn.totp.setupSubmit }).click();
  }

  /** Submit the code screen's code. */
  async submitCode(code: string) {
    await this.fillCode(code);
    await this.page.getByRole("button", { name: UIMessages.signIn.totp.codeSubmit }).click();
  }
}
