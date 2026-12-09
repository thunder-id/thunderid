// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Authenticator App Sign-in Tests
 *
 * Signs in on the Gate through a flow created from the Console's "Password + TOTP" flow template. The test stands
 * in for the End-User's authenticator app: it reads the setup key from the QR code's link and computes the codes.
 *
 * Test Cases:
 * - TC-TOTP-001: A user without an authenticator app sets one up from the QR code and signs in. A wrong code
 *   shows an error above the code field and keeps the same QR code.
 * - TC-TOTP-002: When the QR code's countdown ends, the setup screen asks for a new QR code by itself and counts
 *   down again. A QR code that has not expired on the server is kept, so the app added from it still works.
 * - TC-TOTP-003: A user who has set up an app is asked for a code from the entry the screen names, and signs in.
 * - TC-TOTP-004: An application created in the Console's wizard with "Authenticator app (TOTP)" on gets a flow that
 *   sets up an app on the Gate and signs in.
 */

import type { Page, Request } from "@playwright/test";
import { test, expect, UsersApi } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import {
  readWizardTotpSignIn,
  setUpTotpSignIn,
  tearDownTotpSignIn,
  TOTP_APP_URL,
  TOTP_REDIRECT_URI,
  type TOTPSetupResult,
} from "../../utils/server-setup/totp-setup";
import { TestDataFactory, type UserData } from "../../utils/test-data";
import { parseOtpauthUri, totpCode, unusedTotpCode, wrongTotpCode } from "../../utils/totp";

async function expectRedirectedWithCode(page: Page) {
  await page.waitForURL(url => url.href.startsWith(TOTP_REDIRECT_URI) && url.searchParams.has("code"), {
    timeout: Timeouts.REDIRECT,
  });
}

/** Whether the request is the setup screen asking for a new QR code through the given action. */
function isNewQrCodeRequest(request: Request, action: string): boolean {
  return (
    request.url().includes("/flow/execute") &&
    request.method() === "POST" &&
    (request.postData() ?? "").includes(action)
  );
}

const SHORT_COUNTDOWN_SECONDS = 3;

/**
 * Show the first QR code with only the given seconds left on its countdown. Only the page's copy of the response
 * changes: the server's QR code keeps its full time, so it has not expired when the page asks for a new one.
 * Resolves `firstUri` with the first QR code's link, read from that response before the page can refresh it.
 */
async function shortenFirstQrCodeCountdown(page: Page, seconds: number): Promise<{ firstUri: Promise<string> }> {
  let resolveFirstUri: (uri: string) => void = () => undefined;
  const firstUri = new Promise<string>(resolve => {
    resolveFirstUri = resolve;
  });
  let shortened = false;
  await page.route("**/flow/execute", async route => {
    const response = await route.fetch();
    const body = await response.json().catch(() => undefined);
    const additionalData = body?.data?.additionalData;
    if (shortened || !additionalData?.totpExpiresIn) {
      await route.fulfill({ response });
      return;
    }
    shortened = true;
    resolveFirstUri(String(additionalData.totpUri));
    additionalData.totpExpiresIn = String(seconds);
    await route.fulfill({ response, json: body });
  });
  return { firstUri };
}

test.describe("Authenticator app sign-in", { tag: [TestTags.AUTHENTICATION] }, () => {
  let setup: TOTPSetupResult;
  let user: UserData;
  let userId: string;

  test.beforeAll(async ({ request }) => {
    test.setTimeout(Timeouts.SUITE_SETUP);
    setup = await setUpTotpSignIn(request);
  });

  test.afterAll(async ({ request }) => {
    test.setTimeout(Timeouts.SUITE_SETUP);
    if (setup) {
      await tearDownTotpSignIn(request, setup);
    }
  });

  test.beforeEach(async ({ request, page }) => {
    user = TestDataFactory.createUser();
    userId = (
      await new UsersApi(request).createUser({
        username: user.username,
        password: user.password,
        email: user.email,
        given_name: user.given_name,
        family_name: user.family_name,
      })
    ).id;
    // Nothing serves the application's redirect URI, so answer it here and let the test read the code it carries.
    await page.route(`${TOTP_REDIRECT_URI}**`, route =>
      route.fulfill({ status: 200, contentType: "text/html", body: "<p>Signed in</p>" })
    );
  });

  test.afterEach(async ({ request }) => {
    if (userId) {
      await new UsersApi(request).deleteById(userId);
    }
  });

  test("TC-TOTP-001: a user without an app sets one up and signs in", async ({ totpSigninPage, page }) => {
    await totpSigninPage.startSignIn(setup.clientId, TOTP_REDIRECT_URI);
    await totpSigninPage.verifyLoginPageLoaded();
    await totpSigninPage.login(user.username, user.password);

    await expect(totpSigninPage.setupTitle).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    const uri = await totpSigninPage.otpauthUri();
    const { setupKey } = parseOtpauthUri(uri);
    expect(setupKey, "The QR code's link must carry the setup key").toBeTruthy();
    await expect(totpSigninPage.setupKeyText(setupKey), "The key is shown only on request").toBeHidden();
    await totpSigninPage.showSetupKeyToggle.click();
    await expect(totpSigninPage.setupKeyText(setupKey)).toBeVisible();
    await expect(totpSigninPage.countdown).toBeVisible();

    await totpSigninPage.submitSetupCode(wrongTotpCode(setupKey));
    await expect(totpSigninPage.errorAlert).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    expect(await totpSigninPage.isErrorAboveCodeField(), "The error must be shown above the code field").toBe(true);
    await expect(totpSigninPage.openInAppLink, "A wrong code must keep the same QR code").toHaveAttribute("href", uri);

    await totpSigninPage.submitSetupCode(totpCode(setupKey));
    await expectRedirectedWithCode(page);
  });

  test("TC-TOTP-002: the setup screen gets a new QR code when the countdown ends", async ({ totpSigninPage, page }) => {
    // The first QR code is shown with a few seconds left rather than minutes, so the countdown ends in the test's time.
    const { firstUri } = await shortenFirstQrCodeCountdown(page, SHORT_COUNTDOWN_SECONDS);
    const newQrCodeRequest = page.waitForRequest(request => isNewQrCodeRequest(request, setup.newQrCodeAction), {
      timeout: Timeouts.REDIRECT,
    });
    await totpSigninPage.startSignIn(setup.clientId, TOTP_REDIRECT_URI);
    await totpSigninPage.verifyLoginPageLoaded();
    await totpSigninPage.login(user.username, user.password);

    const uri = await firstUri;
    const { setupKey } = parseOtpauthUri(uri);
    await newQrCodeRequest;

    await expect
      .poll(() => totpSigninPage.countdownSeconds(), {
        message: "The countdown must start again with the server's time left",
        timeout: Timeouts.ELEMENT_VISIBILITY,
      })
      .toBeGreaterThan(SHORT_COUNTDOWN_SECONDS);
    await expect(totpSigninPage.openInAppLink, "A QR code that has not expired on the server is kept").toHaveAttribute(
      "href",
      uri
    );

    await totpSigninPage.submitSetupCode(totpCode(setupKey));
    await expectRedirectedWithCode(page);
  });

  test(
    "TC-TOTP-003: a user with an app signs in with a code",
    { tag: [TestTags.SLOW] },
    async ({ totpSigninPage, page }) => {
      // A code is accepted once, so the second sign-in waits up to one 30-second step for a new code.
      test.setTimeout(Timeouts.GLOBAL_TEST * 2);

      await totpSigninPage.startSignIn(setup.clientId, TOTP_REDIRECT_URI);
      await totpSigninPage.verifyLoginPageLoaded();
      await totpSigninPage.login(user.username, user.password);
      const { setupKey, issuer } = parseOtpauthUri(await totpSigninPage.otpauthUri());
      const enrollmentCode = totpCode(setupKey);
      await totpSigninPage.submitSetupCode(enrollmentCode);
      await expectRedirectedWithCode(page);

      // Without the session cookie, the next sign-in asks for the password again.
      await page.context().clearCookies();
      await totpSigninPage.startSignIn(setup.clientId, TOTP_REDIRECT_URI);
      await totpSigninPage.verifyLoginPageLoaded();
      await totpSigninPage.login(user.username, user.password);

      await expect(totpSigninPage.codeTitle).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(totpSigninPage.entryLabel).toBeVisible();
      await expect(totpSigninPage.entryValue(issuer), "The screen must name the app's entry").toBeVisible();
      await expect(totpSigninPage.openInAppLink, "A user with an app is not shown a QR code").toBeHidden();

      await totpSigninPage.submitCode(await unusedTotpCode(setupKey, enrollmentCode));
      await expectRedirectedWithCode(page);
    }
  );

  // The wizard builds its own TOTP steps rather than using the flow template, so its flow is checked on its own.
  test("TC-TOTP-004: an application created in the wizard with the authenticator app sets one up and signs in", async ({
    applicationWizardPage,
    totpSigninPage,
    page,
    request,
  }) => {
    const applicationId = await applicationWizardPage.createFullStackAppWithTotp(
      `E2E TOTP Wizard ${TestDataFactory.generateUniqueId()}`,
      TOTP_APP_URL,
      TOTP_REDIRECT_URI
    );
    const wizardApp = await readWizardTotpSignIn(request, applicationId);
    try {
      expect(wizardApp.clientId, "The wizard must give the application a client ID").toBeTruthy();
      expect(wizardApp.flowId, "The wizard must give the application a sign-in flow").toBeTruthy();

      await totpSigninPage.startSignIn(wizardApp.clientId, TOTP_REDIRECT_URI);
      await totpSigninPage.verifyLoginPageLoaded();
      await totpSigninPage.login(user.username, user.password);

      await expect(totpSigninPage.setupTitle).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
      const { setupKey } = parseOtpauthUri(await totpSigninPage.otpauthUri());
      await totpSigninPage.submitSetupCode(totpCode(setupKey));
      await expectRedirectedWithCode(page);
    } finally {
      await tearDownTotpSignIn(request, wizardApp);
    }
  });
});
