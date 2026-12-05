// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Agents - Credential Reset E2E Tests
 *
 * Covers emailing an agent's owner a link to set the agent's new password from the Credentials
 * tab. The agent is created via the Agents API with an external owner identified by email, so the
 * link has an address to go to whatever the deployment's user types name.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API agent setup/teardown)
 */

import { AgentsApi, expect, test } from "../../fixtures/console";
import { Timeouts } from "../../constants/timeouts";
import { TestDataFactory } from "../../utils/test-data";

test.describe("Agents - Credential Reset", () => {
  const agentName = TestDataFactory.generateUniqueId("zz_e2e_reset_agent");

  test.afterAll(async ({ request }) => {
    const deleted = await new AgentsApi(request).deleteByName(agentName);
    console.log(`Teardown: ${deleted ? "removed" : "found no"} agent ${agentName}`);
  });

  /**
   * TC001: Verify a refused owner reset link keeps the reset dialog open with the reason. The
   * shipped agent credential reset flow's Send Email step names no email provider, so the start is
   * refused with FET-1038, and the dialog stays open with the reason and can be closed.
   */
  test("TC001: A refused owner reset link shows the reason in the reset dialog", async ({
    agentDetailsPage,
    agentsApi,
  }) => {
    const agent = await test.step("Create the agent via the Agents API, owned by an external owner", async () => {
      return agentsApi.create(agentName, {
        id: `${TestDataFactory.generateUniqueId("owner")}@example.com`,
        idType: "email",
        isLocal: false,
      });
    });

    await test.step("Open the password's reset dialog on the Credentials tab", async () => {
      await agentDetailsPage.goto(agent.id);
      await agentDetailsPage.openCredentialReset("Password");
      await expect(agentDetailsPage.credentialResetDialog).toContainText("Reset Password?", {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
    });

    await test.step("Choose to email the agent's owner a link and send it", async () => {
      await agentDetailsPage.chooseOwnerLink();
      await expect(agentDetailsPage.credentialResetDialog).toContainText("The link never goes to the agent.");
      await agentDetailsPage.sendResetLinkButton.click();
    });

    await test.step("Verify the refusal stays in the dialog", async () => {
      await expect(agentDetailsPage.credentialResetError).toHaveText("Email provider is not configured.", {
        timeout: Timeouts.FORM_LOAD,
      });
      await expect(agentDetailsPage.sendResetLinkButton).toBeEnabled();
    });

    await test.step("Cancel and verify the Reset button is still offered", async () => {
      await agentDetailsPage.cancelResetButton.click();
      await expect(agentDetailsPage.credentialResetDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(agentDetailsPage.resetButton("Password")).toBeEnabled();
    });
  });
});
