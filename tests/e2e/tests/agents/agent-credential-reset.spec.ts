// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Agents - Credential Reset E2E Tests
 *
 * Covers emailing an agent's owner a link to set the agent's new password from the Credentials
 * tab. The agents are created via the Agents API: one owned by the signed-in administrator, whose
 * profile has an email address, and one by an external owner who has not verified theirs.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API agent setup/teardown)
 */

import { AgentsApi, expect, test } from "../../fixtures/console";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { TestDataFactory } from "../../utils/test-data";

test.describe("Agents - Credential Reset", () => {
  const agentName = TestDataFactory.generateUniqueId("zz_e2e_reset_agent");
  const externalAgentName = TestDataFactory.generateUniqueId("zz_e2e_reset_external_agent");

  test.afterAll(async ({ request }) => {
    const agentsApi = new AgentsApi(request);
    for (const name of [agentName, externalAgentName]) {
      const deleted = await agentsApi.deleteByName(name);
      console.log(`Teardown: ${deleted ? "removed" : "found no"} agent ${name}`);
    }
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
    const agent = await test.step("Create the agent via the Agents API, owned by the administrator", async () => {
      return agentsApi.create(agentName);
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
      await expect(agentDetailsPage.credentialResetError).toContainText(
        UIMessages.agentOwnerVerification.noEmailProvider,
        { timeout: Timeouts.FORM_LOAD }
      );
      await expect(agentDetailsPage.sendResetLinkButton).toBeEnabled();
    });

    await test.step("Cancel and verify the Reset button is still offered", async () => {
      await agentDetailsPage.cancelResetButton.click();
      await expect(agentDetailsPage.credentialResetDialog).toBeHidden({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(agentDetailsPage.resetButton("Password")).toBeEnabled();
    });
  });

  /** TC002: Verify the owner reset link is held, with the reason, until an external owner is verified */
  test("TC002: The owner reset link is held for an unverified external owner", async ({
    agentDetailsPage,
    agentsApi,
  }) => {
    const agent = await test.step("Create the agent via the Agents API, owned by an external owner", async () => {
      return agentsApi.create(externalAgentName, {
        id: `${externalAgentName}@example.com`,
        idType: "email",
        isLocal: false,
      });
    });

    await test.step("Open the password's reset dialog and verify the link is held", async () => {
      await agentDetailsPage.goto(agent.id);
      await agentDetailsPage.openCredentialReset("Password");
      await expect(agentDetailsPage.ownerLinkOption).toBeDisabled({ timeout: Timeouts.ELEMENT_VISIBILITY });
      await expect(agentDetailsPage.credentialResetDialog).toContainText(
        "The agent's external owner has not verified their email address."
      );
    });
  });
});
