// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Sessions - Agents E2E Tests
 *
 * Covers an agent's Sessions tab, which lists the sessions the agent signed in to as itself: revoking
 * one of them, and all of them with Revoke all. An organization unit holds one agent type, so the
 * suite creates a unit under the default agent type's, an agent type there whose agents sign in with
 * a username and password, and a backend app there that admits it. Each test's agent signs in through
 * that app twice, so it has two sessions with the app in them. The app registers no back-channel
 * logout URI, so the result reports its sign-out as not supported.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 */

import {
  expect,
  test,
  AgentsApi,
  ApplicationsApi,
  OrganizationUnitsApi,
  type ApiAgent,
  type SessionsApi,
} from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { TestDataFactory } from "../../utils/test-data";

const copy = UIMessages.sessions;

/** An agent type whose agents sign in as themselves with a username and password. */
const SIGN_IN_SCHEMA = {
  username: { type: "string", required: true, unique: true },
  password: { type: "string", credential: true },
};

test.describe("Sessions - Agents", { tag: [TestTags.SESSIONS] }, () => {
  // Generated at describe scope so afterAll can see them, same as session-revocation.spec.ts.
  const unitHandle = TestDataFactory.generateUniqueId("e2e-agent-ou");
  const agentTypeHandle = TestDataFactory.generateUniqueId("e2e-signin-agent");
  const appName = `E2E Agent Sign-In ${TestDataFactory.generateUniqueId()}`;
  const password = TestDataFactory.createUser().password;
  const setup = { unitId: "", agentTypeId: "", appId: "", flowSecret: "" };
  const agentIds: string[] = [];

  test.beforeAll(async ({ request }) => {
    const agentsApi = new AgentsApi(request);
    const unit = await new OrganizationUnitsApi(request).create(
      unitHandle,
      `E2E unit ${unitHandle}`,
      await agentsApi.defaultTypeOuId()
    );
    setup.unitId = unit.id;
    setup.agentTypeId = await agentsApi.createType(agentTypeHandle, unit.id, SIGN_IN_SCHEMA, "username");
    const app = await new ApplicationsApi(request).create({
      name: appName,
      type: "fullstack",
      ouId: unit.id,
      allowedAgentTypes: [agentTypeHandle],
    });
    setup.appId = app.id;
    if (!app.flowSecret) throw new Error(`Creating ${appName} returned no Flow Secret`);
    setup.flowSecret = app.flowSecret;
  });

  test.afterAll(async ({ request }) => {
    // Everything in the unit goes before the unit, and the agents before their type.
    const agentsApi = new AgentsApi(request);
    for (const id of agentIds) {
      if (!(await agentsApi.deleteById(id))) console.warn(`Teardown: failed to delete agent ${id}`);
    }
    if (setup.appId && !(await new ApplicationsApi(request).deleteById(setup.appId))) {
      console.warn(`Teardown: failed to delete application ${setup.appId}`);
    }
    if (setup.agentTypeId && !(await agentsApi.deleteTypeById(setup.agentTypeId))) {
      console.warn(`Teardown: failed to delete agent type ${setup.agentTypeId}`);
    }
    if (setup.unitId && !(await new OrganizationUnitsApi(request).deleteById(setup.unitId))) {
      console.warn(`Teardown: failed to delete organization unit ${setup.unitId}`);
    }
  });

  /** Create an agent of the sign-in type and sign it in twice through the app, so it has two sessions. */
  async function agentWithTwoSessions(agentsApi: AgentsApi, sessionsApi: SessionsApi): Promise<ApiAgent> {
    const username = TestDataFactory.generateUniqueId("e2e_agent");
    const agent = await agentsApi.createOfType(setup.unitId, agentTypeHandle, { username, password });
    agentIds.push(agent.id);
    await sessionsApi.signInAgent(setup.appId, setup.flowSecret, username, password);
    await sessionsApi.signInAgent(setup.appId, setup.flowSecret, username, password);
    return agent;
  }

  /** TC001: Revoke one of the agent's sessions */
  test("TC001: Revoke session ends only that session of the agent", async ({
    agentDetailsPage,
    agentsApi,
    sessionsApi,
  }) => {
    const { sessions } = agentDetailsPage;
    const agent = await test.step("Create the agent and sign it in twice", async () =>
      agentWithTwoSessions(agentsApi, sessionsApi));

    await test.step("The agent's Sessions tab lists both sessions", async () => {
      await agentDetailsPage.goto(agent.id);
      await agentDetailsPage.clickTab(copy.tab);
      await expect(sessions.sessions).toHaveCount(2, { timeout: Timeouts.PAGE_LOAD });
      await expect(agentDetailsPage.page.getByText(copy.agentDescription, { exact: true })).toBeVisible();
    });

    await test.step("Revoke one, which the agent can sign in again after", async () => {
      await sessions.revokeSession(0);
      await expect(sessions.dialogTitle).toHaveText(copy.confirm.sessionTitle);
      await expect(sessions.dialog).toContainText(copy.confirm.agentDisclaimer);
      await sessions.pressDialogButton(copy.confirm.revoke);
      await expect(sessions.dialogTitle).toHaveText(copy.result.sessionTitle, { timeout: Timeouts.FORM_LOAD });
      await expect(sessions.resultParticipant(appName)).toContainText(copy.result.notSupported);
    });

    await test.step("Done, and only the other session is left", async () => {
      await sessions.pressDialogButton(copy.done);
      await expect(sessions.dialog).toBeHidden({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.sessions).toHaveCount(1, { timeout: Timeouts.FORM_LOAD });
      expect(await sessionsApi.listForAgent(agent.id)).toHaveLength(1);
    });
  });

  /** TC002: Revoke all of the agent's sessions */
  test("TC002: Revoke all ends every session of the agent", async ({ agentDetailsPage, agentsApi, sessionsApi }) => {
    const { sessions } = agentDetailsPage;
    const agent = await test.step("Create the agent and sign it in twice", async () =>
      agentWithTwoSessions(agentsApi, sessionsApi));

    await test.step("The agent's Sessions tab lists both sessions", async () => {
      await agentDetailsPage.goto(agent.id);
      await agentDetailsPage.clickTab(copy.tab);
      await expect(sessions.sessions).toHaveCount(2, { timeout: Timeouts.PAGE_LOAD });
    });

    await test.step("Revoke all, which says every session of the agent ends", async () => {
      await sessions.revokeAllButton.click();
      await expect(sessions.dialogTitle).toHaveText(copy.confirm.allTitle);
      await expect(sessions.dialog).toContainText(copy.confirm.agentAllMessage);
      await expect(sessions.dialog).toContainText(copy.confirm.agentDisclaimer);
      await sessions.pressDialogButton(copy.confirm.revokeAll);
      await expect(sessions.dialogTitle).toHaveText(copy.result.allTitle(2), { timeout: Timeouts.FORM_LOAD });
      const application = sessions.resultParticipant(appName);
      await expect(application).toContainText(copy.result.inSessions(2));
      await expect(application).toContainText(copy.result.notSupported);
    });

    await test.step("Done, and the agent has no sessions left", async () => {
      await sessions.pressDialogButton(copy.done);
      await expect(sessions.dialog).toBeHidden({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.emptyMessage).toBeVisible({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.revokeAllButton).toBeHidden();
      expect(await sessionsApi.listForAgent(agent.id)).toHaveLength(0);
    });
  });
});
