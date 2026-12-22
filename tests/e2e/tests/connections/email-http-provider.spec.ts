// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Connections - HTTP Email Provider E2E Tests
 *
 * Covers the HTTP email provider (the `email-http` connection type) in the Console: creating one
 * through the custom connection wizard, the refusal of a reserved header, and the details page
 * asking for the stored credential again once the endpoint URL changes. No email is sent, so the
 * endpoint URLs point at an unused loopback port.
 *
 * The Console makes the first email provider it creates the default email sender. The provider
 * created through the API before the tests keeps the wizard from doing so, so this spec leaves the
 * server's default email sender unchanged.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 */

import { ConnectionsApi, expect, test } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { EMAIL_HTTP_CONNECTION_TYPE } from "../../pages/connections/email-http-provider.page";
import { TestDataFactory } from "../../utils/test-data";

const ENDPOINT_URL = "http://localhost:8099/email";
const CHANGED_ENDPOINT_URL = "http://localhost:8099/v2/email";

test.describe("Connections - HTTP Email Provider", { tag: [TestTags.CONNECTIONS] }, () => {
  // Generated at describe scope so afterAll can see the names. Each browser project runs this
  // file in its own worker, so concurrent chromium/firefox/webkit runs get distinct names.
  const wizardProviderName = TestDataFactory.generateUniqueId("zz_e2e_email_http_wizard");
  const storedProviderName = TestDataFactory.generateUniqueId("zz_e2e_email_http_stored");
  let storedProviderId: string;

  // Shared by TC003, and it keeps the wizard in TC001 from making its provider the default email
  // sender. beforeAll/afterAll cannot take custom test-scoped fixtures, so the helper is built here.
  test.beforeAll(async ({ request }) => {
    const created = await new ConnectionsApi(request).create(EMAIL_HTTP_CONNECTION_TYPE, {
      name: storedProviderName,
      url: ENDPOINT_URL,
      authentication: { type: "bearer", properties: { token: TestDataFactory.generateUniqueId("token") } },
    });
    storedProviderId = created.id;
  });

  test.afterAll(async ({ request }) => {
    const api = new ConnectionsApi(request);
    for (const name of [wizardProviderName, storedProviderName]) {
      const connection = await api.findByName(EMAIL_HTTP_CONNECTION_TYPE, name).catch(() => undefined);
      const deleted = connection ? await api.deleteById(EMAIL_HTTP_CONNECTION_TYPE, connection.id) : false;
      console.log(`Teardown: ${deleted ? "removed" : "found no"} HTTP email provider ${name}`);
    }
  });

  /** TC001: Create a provider with a sender, a header and a bearer token */
  test("TC001: Create an HTTP email provider through the wizard", async ({ emailHttpProviderPage, connectionsApi }) => {
    const token = TestDataFactory.generateUniqueId("token");

    await test.step("Fill the wizard and create the provider", async () => {
      await emailHttpProviderPage.startCreate();
      await emailHttpProviderPage.enterName(wizardProviderName);
      await emailHttpProviderPage.fillForm({
        url: ENDPOINT_URL,
        fromAddress: "noreply@example.com",
        fromName: "Acme Support",
        header: { name: "X-Tenant", value: "acme" },
        bearerToken: token,
      });
      await emailHttpProviderPage.create();
    });

    await test.step("The details page shows the saved fields", async () => {
      await expect(emailHttpProviderPage.urlInput).toHaveValue(ENDPOINT_URL);
      await expect(emailHttpProviderPage.headerNameInput).toHaveValue("X-Tenant");
      await expect(emailHttpProviderPage.headerValueInput).toHaveValue("acme");
      await expect(emailHttpProviderPage.replaceBearerTokenButton).toBeVisible();
    });

    await test.step("Verify the provider via the Connections API, without the token", async () => {
      const created = await connectionsApi.findByName(EMAIL_HTTP_CONNECTION_TYPE, wizardProviderName);
      expect(created).toBeDefined();
      await expect(emailHttpProviderPage.page).toHaveURL(new RegExp(`/${created!.id}$`));
      const stored = await connectionsApi.get(EMAIL_HTTP_CONNECTION_TYPE, created!.id);
      expect(stored.name).toBe(wizardProviderName);
      expect(stored.url).toBe(ENDPOINT_URL);
      expect(stored.fromAddress).toBe("noreply@example.com");
      expect(stored.fromName).toBe("Acme Support");
      expect(stored.headers).toEqual([{ name: "X-Tenant", value: "acme" }]);
      expect(stored.authentication?.type).toBe("bearer");
      expect(stored.authentication?.properties?.token).not.toBe(token);
    });
  });

  /** TC002: A header that carries a credential is refused before the form is sent */
  test("TC002: Refuse a reserved header in the wizard", async ({ emailHttpProviderPage }) => {
    await test.step("Open the wizard and add an Authorization header", async () => {
      await emailHttpProviderPage.startCreate();
      await emailHttpProviderPage.enterName(TestDataFactory.generateUniqueId("zz_e2e_email_http_reserved"));
      await emailHttpProviderPage.fillForm({
        url: ENDPOINT_URL,
        header: { name: "Authorization", value: "Bearer abc" },
      });
    });

    await test.step("The header is refused and the provider cannot be created", async () => {
      await expect(emailHttpProviderPage.headerError).toBeVisible();
      await expect(emailHttpProviderPage.createButton).toBeDisabled();
    });
  });

  /** TC003: Changing the endpoint URL asks for the stored bearer token again */
  test("TC003: Ask for the credentials again after the endpoint URL changes", async ({
    emailHttpProviderPage,
    connectionsApi,
  }) => {
    await test.step("Change the endpoint URL of a provider with a stored token", async () => {
      await emailHttpProviderPage.goto(storedProviderId);
      await expect(emailHttpProviderPage.replaceBearerTokenButton).toBeVisible();
      await emailHttpProviderPage.urlInput.fill(CHANGED_ENDPOINT_URL);
    });

    await test.step("The stored token is no longer kept, and saving waits for a new one", async () => {
      await expect(emailHttpProviderPage.credentialsChangedWarning).toBeVisible();
      await expect(emailHttpProviderPage.replaceBearerTokenButton).toBeHidden();
      await expect(emailHttpProviderPage.bearerTokenInput).toHaveValue("");
      await expect(emailHttpProviderPage.saveChangesButton).toBeDisabled();
    });

    await test.step("Enter the token again and save", async () => {
      await emailHttpProviderPage.bearerTokenInput.fill(TestDataFactory.generateUniqueId("token"));
      await expect(emailHttpProviderPage.saveChangesButton).toBeEnabled();
      await emailHttpProviderPage.saveChangesButton.click();
      await expect(emailHttpProviderPage.saveChangesButton).toBeHidden({ timeout: Timeouts.FORM_LOAD });
    });

    await test.step("Verify the new URL and the token via the Connections API", async () => {
      const stored = await connectionsApi.get(EMAIL_HTTP_CONNECTION_TYPE, storedProviderId);
      expect(stored.url).toBe(CHANGED_ENDPOINT_URL);
      expect(stored.authentication?.type).toBe("bearer");
    });
  });
});
