// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Sessions API Helper
 *
 * Gives a user or an agent sessions by signing them in, and reads the sessions back, for E2E setup
 * and verification.
 *
 * Used two ways, with no duplicated logic:
 * - directly (`new SessionsApi(request)`) from `beforeAll`/`afterAll`, because Playwright
 *   forbids custom test-scoped fixtures in those hooks;
 * - via the `sessionsApi` fixture inside test bodies.
 */

import type { APIRequestContext } from "@playwright/test";
import { sendOk } from "../api-request";
import { signInThroughApp, signInThroughNativeApp } from "../authentication/admin-api-auth";

export type ApiSession = {
  id: string;
  type: "SSO" | "DIRECT";
  subjectId: string;
  participants: { appId: string; appName?: string }[];
};

export class SessionsApi {
  constructor(private readonly request: APIRequestContext) {}

  /** Sign the user in through the E2E admin native app, which records a new session for them. */
  async signIn(username: string, password: string): Promise<void> {
    await signInThroughNativeApp(this.request, username, password);
  }

  /** Sign an agent in as itself through a backend app that admits its agent type, which records a new session. */
  async signInAgent(applicationId: string, flowSecret: string, username: string, password: string): Promise<void> {
    await signInThroughApp(this.request, applicationId, flowSecret, username, password);
  }

  /** The user's active sessions, as an administrator lists them. */
  async listForUser(userId: string): Promise<ApiSession[]> {
    return this.list(`userId=${encodeURIComponent(userId)}`);
  }

  /** The active sessions an agent signed in to as itself, as an administrator lists them. */
  async listForAgent(agentId: string): Promise<ApiSession[]> {
    return this.list(`agentId=${encodeURIComponent(agentId)}`);
  }

  private async list(query: string): Promise<ApiSession[]> {
    const response = await sendOk(this.request, "GET", `/sessions?${query}`);
    const body = (await response.json()) as { sessions?: ApiSession[] };
    return body.sessions ?? [];
  }
}
