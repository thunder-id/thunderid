// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Flows E2E Tests - Sharing
 *
 * Covers sharing a flow from the flow editor's Share dialog with the terms a child unit holds the
 * flow's variables on: one variable pinned to a value the unit can't change, one the unit may change.
 * The flow resolves the organization unit before its Variables step, which a flow must do to carry
 * variables a unit can set. Units and the flow are created through the API.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import { expect, test, type ApiOrganizationUnit, type OrganizationUnitsApi } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { TestDataFactory } from "../../utils/test-data";
import type { TeardownList } from "../../utils/teardown";

const { organizationAccess: messages } = UIMessages;

/** Create a uniquely named unit under `parent`, removed once the test ends. */
async function createUnit(
  units: OrganizationUnitsApi,
  teardown: TeardownList,
  parent: string
): Promise<ApiOrganizationUnit> {
  const handle = TestDataFactory.generateUniqueId("e2e-ou");
  const unit = await units.create(handle, `E2E unit ${handle}`, parent);
  teardown.add(`organization unit ${unit.id}`, () => units.deleteById(unit.id));
  return unit;
}

/** A sign-in flow in `ouId` that resolves the unit from the prompt, then reads a support email and an MFA mode. */
function variablesFlow(ouId: string) {
  const handle = TestDataFactory.generateUniqueId("e2e-flow");
  return {
    handle,
    name: handle,
    flowType: "AUTHENTICATION",
    ouId,
    nodes: [
      { id: "start", type: "START", onSuccess: "resolve_ou" },
      {
        id: "resolve_ou",
        type: "TASK_EXECUTION",
        executor: { name: "OUResolverExecutor" },
        properties: { resolveFrom: "prompt", parentOuId: ouId },
        onSuccess: "vars",
      },
      {
        id: "vars",
        type: "VARIABLES",
        inputs: [
          {
            identifier: "supportEmail",
            type: "EMAIL_INPUT",
            label: "Support email",
            defaultValue: "support@example.com",
          },
          { identifier: "mfaMode", type: "SELECT", defaultValue: "NONE", options: ["NONE", "SMS_OTP", "EMAIL_OTP"] },
        ],
        onSuccess: "prompt_credentials",
      },
      {
        id: "prompt_credentials",
        type: "PROMPT",
        meta: { components: [{ id: "help", label: "Sign in", type: "TEXT", variant: "BODY_1" }] },
        prompts: [
          {
            inputs: [
              { ref: "input_username", type: "TEXT_INPUT", identifier: "username", required: true },
              { ref: "input_password", type: "PASSWORD_INPUT", identifier: "password", required: true },
            ],
            action: { ref: "action_signin", nextNode: "credentials_auth" },
          },
        ],
      },
      {
        id: "credentials_auth",
        type: "TASK_EXECUTION",
        executor: { name: "CredentialsAuthExecutor" },
        onSuccess: "auth_assert",
      },
      { id: "auth_assert", type: "TASK_EXECUTION", executor: { name: "AuthAssertExecutor" }, onSuccess: "end" },
      { id: "end", type: "END" },
    ],
  };
}

test.describe("Flows - Sharing", { tag: TestTags.B2B }, () => {
  /** TC001: Share a flow with a child unit, pin one variable and open another, save, and verify the policy's terms. */
  test("TC001: Sharing a flow records the terms a child unit holds its variables on", async ({
    flowEditorPage,
    flowsApi,
    organizationUnitsApi,
    sharingPoliciesApi,
    teardown,
  }) => {
    const { flow, child } = await test.step("Create a unit with a child unit and a flow with variables", async () => {
      const defaultUnit = await organizationUnitsApi.getByPath("default");
      const owner = await createUnit(organizationUnitsApi, teardown, defaultUnit.id);
      const unit = await createUnit(organizationUnitsApi, teardown, owner.id);
      const created = await flowsApi.create(variablesFlow(owner.id));
      teardown.add(`flow ${created.id}`, () => flowsApi.deleteById(created.id));
      return { flow: created, child: unit };
    });
    const access = flowEditorPage.organizationAccess;

    await test.step("Open the flow's Share dialog", async () => {
      await flowEditorPage.goto(flow.id);
      await flowEditorPage.openShare();
      await expect(access.scopeChoice(messages.ownerOnly)).toBeChecked({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Grant the child unit, this unit only", async () => {
      await access.chooseScope(messages.chosenUnits);
      await access.chooseChildUnits(messages.selectedChildUnits);
      await access.grantChildUnits([{ name: child.name, reach: "Only this OU" }]);
      await expect(access.grantedUnit(child.name)).toBeVisible({ timeout: Timeouts.ELEMENT_VISIBILITY });
    });

    await test.step("Pin the MFA mode and let the unit change the support email", async () => {
      await flowEditorPage.editTermsFor(child.name);
      await flowEditorPage.pinChoice("mfaMode", "mfaMode", "SMS_OTP");
      await flowEditorPage.makeEditable("Support email", "supportEmail");
    });

    await test.step("Close the dialog and save the flow", async () => {
      await flowEditorPage.closeShare();
      await flowEditorPage.clickSave();
    });

    await test.step("Verify the policy's terms through the flow sharing API", async () => {
      await expect
        .poll(async () => (await sharingPoliciesApi.list(`/flows/${flow.id}`)).map(policy => policy.childUnits), {
          timeout: Timeouts.FORM_LOAD,
        })
        .toEqual([
          {
            mode: "selected",
            units: [
              {
                ouId: child.id,
                reach: "unit",
                overlayRules: {
                  "variables.mfaMode": { editable: false, value: ["SMS_OTP"] },
                  "variables.supportEmail": { editable: true },
                },
              },
            ],
          },
        ]);
    });
  });
});
