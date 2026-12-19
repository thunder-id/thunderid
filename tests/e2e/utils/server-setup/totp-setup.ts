// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * TOTP Sign-in Setup
 *
 * Creates an authentication flow from the "Password + TOTP" template the Console's flow builder ships, and a
 * browser application that signs in through it. The template is read from the flow builder's own data file, so
 * the test signs in through the flow a developer would create from it.
 *
 * Every run creates its own flow and application under unique names, so the spec runs in each browser
 * project at once. Each test creates its own user, since whether a user has set up an authenticator app
 * decides what the flow shows them.
 */

import { readFileSync } from "fs";
import path from "path";
import type { APIRequestContext } from "@playwright/test";
import { ApplicationsApi } from "../applications-api";
import { FlowsApi } from "../flows-api";
import { TestDataFactory } from "../test-data";

const TEMPLATES_FILE = path.resolve(__dirname, "../../../../frontend/packages/configure-flows/src/data/templates.json");
const TOTP_TEMPLATE_TYPE = "BASIC_TOTP_MFA";

/** The redirect URI the application is registered with. Specs intercept it, so nothing needs to serve it. */
export const TOTP_REDIRECT_URI = "https://localhost:3000/callback";

/** Where an application created in the Console's wizard says it is hosted. Nothing serves it. */
export const TOTP_APP_URL = "https://localhost:3000";

export interface TOTPSetupResult {
  flowId: string;
  applicationId: string;
  clientId: string;
  /** The ID of the new-QR-code action the template's setup screen sends when its countdown ends. */
  newQrCodeAction: string;
}

type FlowTemplate = {
  type: string;
  flowType: string;
  config: { name: string; nodes: Array<{ id: string; [key: string]: unknown }> };
};

function shippedTemplate(): FlowTemplate {
  const templates = JSON.parse(readFileSync(TEMPLATES_FILE, "utf-8")) as FlowTemplate[];
  const template = templates.find(t => t.type === TOTP_TEMPLATE_TYPE && t.flowType === "AUTHENTICATION");
  if (!template) {
    throw new Error(`The flow builder has no ${TOTP_TEMPLATE_TYPE} sign-in template`);
  }
  return template;
}

/**
 * Create the flow and the application. On failure, removes whatever it created before rethrowing.
 */
export async function setUpTotpSignIn(request: APIRequestContext): Promise<TOTPSetupResult> {
  const flowsApi = new FlowsApi(request);
  const applicationsApi = new ApplicationsApi(request);
  const template = shippedTemplate();
  const suffix = TestDataFactory.generateUniqueId().replace(/_/g, "-");
  const clientId = `e2e_totp_${suffix.replace(/-/g, "_")}`;
  const ouId = await flowsApi.defaultOuId();

  const flow = await flowsApi.create({
    handle: `e2e-totp-${suffix}`,
    name: `E2E ${template.config.name} ${suffix}`,
    flowType: "AUTHENTICATION",
    ouId,
    nodes: template.config.nodes,
  });

  try {
    const app = await applicationsApi.create({
      name: `E2E TOTP App ${suffix}`,
      type: "fullstack",
      ouId,
      authFlowId: flow.id,
      isRegistrationFlowEnabled: false,
      allowedUserTypes: ["person"],
      inboundAuthConfig: [
        {
          type: "oauth2",
          config: {
            clientId,
            clientSecret: `${clientId}_secret`,
            redirectUris: [TOTP_REDIRECT_URI],
            grantTypes: ["authorization_code"],
            responseTypes: ["code"],
            tokenEndpointAuthMethod: "client_secret_basic",
          },
        },
      ],
    });
    return { flowId: flow.id, applicationId: app.id, clientId, newQrCodeAction: "action_totp_new_qr" };
  } catch (error) {
    await flowsApi.deleteById(flow.id);
    throw error;
  }
}

/**
 * Read the sign-in details of an application created in the Console's wizard, in the shape the setup above
 * returns, so {@link tearDownTotpSignIn} also removes it and the flow the wizard created for it.
 */
export async function readWizardTotpSignIn(
  request: APIRequestContext,
  applicationId: string
): Promise<TOTPSetupResult> {
  const application = await new ApplicationsApi(request).get(applicationId);
  return {
    flowId: application.authFlowId ?? "",
    applicationId,
    clientId: application.clientId ?? "",
    newQrCodeAction: "action_totp_new_qr",
  };
}

/** Remove the application and the flow. Never throws, so a teardown failure cannot mask a test result. */
export async function tearDownTotpSignIn(request: APIRequestContext, setup: TOTPSetupResult): Promise<void> {
  await new ApplicationsApi(request).deleteById(setup.applicationId);
  await new FlowsApi(request).deleteById(setup.flowId);
}
