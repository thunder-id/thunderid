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
 * - `applicationWizardPage`: Uses `authenticatedPage` (enforces auth)
 */

import { test as base } from "./console-auth.fixture";
import { ConsoleSigninPage, TotpSigninPage } from "../../pages/authentication";
import { UsersPage } from "../../pages/user-management";
import { RolesPage } from "../../pages/roles";
import { AgentOnboardingPage, AgentDetailsPage } from "../../pages/agents";
import { ApplicationWizardPage } from "../../pages/applications";

const baseUrl = process.env.BASE_URL || "";

type POMFixtures = {
  signinPage: ConsoleSigninPage;
  totpSigninPage: TotpSigninPage;
  usersPage: UsersPage;
  rolesPage: RolesPage;
  agentOnboardingPage: AgentOnboardingPage;
  agentDetailsPage: AgentDetailsPage;
  applicationWizardPage: ApplicationWizardPage;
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

  // The create-application wizard requires auth, uses authenticatedPage fixture
  applicationWizardPage: async ({ authenticatedPage }, use) => {
    await use(new ApplicationWizardPage(authenticatedPage, baseUrl));
  },
});

export { expect } from "@playwright/test";
export { ConsoleSigninPage, TotpSigninPage } from "../../pages/authentication";
export { UsersPage, type UserFormData } from "../../pages/user-management";
export { RolesPage } from "../../pages/roles";
export { AgentOnboardingPage, AgentDetailsPage } from "../../pages/agents";
export { ApplicationWizardPage } from "../../pages/applications";
