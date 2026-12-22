// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Console Combined Fixture
 *
 * Merges routes and POM fixtures into a single test export.
 * Use this as the primary import for tests.
 */

import { mergeTests } from "@playwright/test";
import { test as routesTest, routes, ConsoleRoutes } from "./console-routes.fixture";
import { test as pomTest } from "./console-pom.fixture";
import { test as supportTest } from "./console-support.fixture";

/**
 * Combined test fixture.
 * Note: pomTest already extends auth fixture, so authentication fixtures are included here.
 */
export const test = mergeTests(routesTest, pomTest, supportTest);
export const setup = test;

export { expect } from "@playwright/test";
export { routes, ConsoleRoutes };

// Re-export page objects
export { ConsoleSigninPage, TotpSigninPage } from "../../pages/authentication";
export { UsersPage, type UserFormData } from "../../pages/user-management";
export { RolesPage } from "../../pages/roles";
export { AgentOnboardingPage, AgentDetailsPage } from "../../pages/agents";
export { ApplicationDetailsPage } from "../../pages/applications";
export { ResourceServerDetailsPage } from "../../pages/resource-servers";
export { ConnectionDetailsPage } from "../../pages/connections";
export { FlowEditorPage } from "../../pages/flows";
export { OrganizationSignInPage } from "../../pages/organization-sign-in";

// Re-export API helpers so hooks can construct them without reaching into utils/
export { UsersApi, type ApiUser } from "../../utils/users-api";
export { RolesApi, type ApiRole, type ApiRoleAssignment } from "../../utils/roles-api";
export { OrganizationUnitsApi, type ApiOrganizationUnit } from "../../utils/organization-units-api";
export { type ApiAccessStatus } from "../../utils/api-request";
export { UserTypesApi, type ApiUserType } from "../../utils/user-types-api";
export { ApplicationsApi, type ApiApplication } from "../../utils/applications-api";
export { FlowsApi, type ApiFlow } from "../../utils/flows-api";
export { ConnectionsApi, type ApiConnection } from "../../utils/connections-api";
export { AgentsApi, type ApiAgent } from "../../utils/agents-api";
export { SessionsApi, type ApiSession } from "../../utils/sessions-api";
export { ResourceServersApi, type ApiResourceServer } from "../../utils/resource-servers-api";
export { SharingPoliciesApi, type ApiSharingPolicy, type ApiOverlayRule } from "../../utils/sharing-policies-api";
