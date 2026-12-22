// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Console Page Object Model Fixture
 *
 * Provides page object models as Playwright fixtures.
 *
 * - `signinPage`: Uses standard `page` (no auth required)
 * - `totpSigninPage`: Uses standard `page` (no auth required)
 * - `usersPage`: Uses `authenticatedPage` (enforces auth)
 */

import { test as base } from "./console-auth.fixture";
import { ConsoleSigninPage, TotpSigninPage } from "../../pages/authentication";
import { UsersPage } from "../../pages/user-management";
import { RolesPage } from "../../pages/roles";
import { AgentOnboardingPage, AgentDetailsPage } from "../../pages/agents";
import { ApplicationDetailsPage } from "../../pages/applications";
import { ResourceServerDetailsPage } from "../../pages/resource-servers";
import { ConnectionDetailsPage } from "../../pages/connections";
import { FlowEditorPage } from "../../pages/flows";
import { OrganizationSignInPage } from "../../pages/organization-sign-in";

const baseUrl = process.env.BASE_URL || "";

type POMFixtures = {
  signinPage: ConsoleSigninPage;
  totpSigninPage: TotpSigninPage;
  usersPage: UsersPage;
  rolesPage: RolesPage;
  agentOnboardingPage: AgentOnboardingPage;
  agentDetailsPage: AgentDetailsPage;
  applicationDetailsPage: ApplicationDetailsPage;
  resourceServerDetailsPage: ResourceServerDetailsPage;
  connectionDetailsPage: ConnectionDetailsPage;
  flowEditorPage: FlowEditorPage;
  organizationSignInPage: OrganizationSignInPage;
};

export const test = base.extend<POMFixtures>({
  // Signin page does NOT need auth, uses raw page
  signinPage: async ({ page }, use) => {
    await use(new ConsoleSigninPage(page, baseUrl));
  },

  // The Gate's authenticator app screens do NOT need auth, uses raw page
  totpSigninPage: async ({ page }, use) => {
    await use(new TotpSigninPage(page));
  },

  // Users page requires auth, uses authenticatedPage fixture
  usersPage: async ({ authenticatedPage }, use) => {
    await use(new UsersPage(authenticatedPage, baseUrl));
  },

  // Roles page requires auth, uses authenticatedPage fixture
  rolesPage: async ({ authenticatedPage }, use) => {
    await use(new RolesPage(authenticatedPage, baseUrl));
  },

  // Agent onboarding page requires auth, uses authenticatedPage fixture
  agentOnboardingPage: async ({ authenticatedPage }, use) => {
    await use(new AgentOnboardingPage(authenticatedPage, baseUrl));
  },

  // Agent details page requires auth, uses authenticatedPage fixture
  agentDetailsPage: async ({ authenticatedPage }, use) => {
    await use(new AgentDetailsPage(authenticatedPage, baseUrl));
  },

  applicationDetailsPage: async ({ authenticatedPage }, use) => {
    await use(new ApplicationDetailsPage(authenticatedPage, baseUrl));
  },

  resourceServerDetailsPage: async ({ authenticatedPage }, use) => {
    await use(new ResourceServerDetailsPage(authenticatedPage, baseUrl));
  },

  connectionDetailsPage: async ({ authenticatedPage }, use) => {
    await use(new ConnectionDetailsPage(authenticatedPage, baseUrl));
  },

  flowEditorPage: async ({ authenticatedPage }, use) => {
    await use(new FlowEditorPage(authenticatedPage, baseUrl));
  },

  // The Gate's organization screens need no Console session, so they use the raw page
  organizationSignInPage: async ({ page }, use) => {
    await use(new OrganizationSignInPage(page));
  },
});

export { expect } from "@playwright/test";
export { ConsoleSigninPage, TotpSigninPage } from "../../pages/authentication";
export { UsersPage, type UserFormData } from "../../pages/user-management";
export { RolesPage } from "../../pages/roles";
export { AgentOnboardingPage, AgentDetailsPage } from "../../pages/agents";
export { ApplicationDetailsPage } from "../../pages/applications";
export { ResourceServerDetailsPage } from "../../pages/resource-servers";
export { ConnectionDetailsPage } from "../../pages/connections";
export { FlowEditorPage } from "../../pages/flows";
export { OrganizationSignInPage } from "../../pages/organization-sign-in";
