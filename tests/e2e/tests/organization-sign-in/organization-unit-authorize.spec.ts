// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Organization Sign-in E2E Tests - Organization Unit Authorize URL
 *
 * A client that names the organization in the authorization request, `/ou/{ouId}/oauth2/authorize`, fixes the sign-in
 * to that organization: the Gate asks no organization, looks the user up only there, and the authorization endpoint
 * refuses an organization the client isn't shared with before the Gate shows anything. The client and its flow, the
 * shipped enterprise SSO template, are owned by a parent unit; everything is created through the API.
 *
 * Required environment variables:
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import { expect, test } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { authorizeUrl, signedInClaims } from "../../utils/organization-sign-in";

const messages = UIMessages.organizationSignIn;

test.describe("Organization Sign-in - Unit Authorize URL", { tag: [TestTags.B2B, TestTags.AUTHENTICATION] }, () => {
  /** TC001: A user in two organizations signs in through one's authorize URL, is not asked which, and lands there. */
  test("TC001: The organization in the authorize URL is the one signed in to, without asking", async ({
    organizationSetup,
    organizationSignInPage,
    request,
  }) => {
    const { client, user, second } = await test.step("Share a user into two organizations", async () => {
      const { parent, userType, client } = await organizationSetup.parentClient();
      await organizationSetup.shareClient(client, "all");
      const first = await organizationSetup.unit(parent.id);
      const second = await organizationSetup.unit(parent.id);
      const user = await organizationSetup.user(userType, parent.id, [first.id, second.id]);
      return { client, user, second };
    });

    const callback = await test.step("Sign in through the second organization's authorize URL", async () => {
      await organizationSignInPage.open(authorizeUrl(client, second.id));
      await organizationSignInPage.signIn(user.username, user.password);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the sign-in landed in that organization", async () => {
      const claims = await signedInClaims(request, client, callback.get("code") ?? "");
      expect(claims).toMatchObject({ sub: user.id, ouId: second.id, ouHandle: second.handle });
    });
  });

  /** TC002: A user of another organization is not found through this organization's authorize URL. */
  test("TC002: A user outside the organization in the authorize URL is refused", async ({
    organizationSetup,
    organizationSignInPage,
  }) => {
    const { client, user, organization } = await test.step("Create a user in a sibling organization", async () => {
      const { parent, userType, client } = await organizationSetup.parentClient();
      await organizationSetup.shareClient(client, "all");
      const organization = await organizationSetup.unit(parent.id);
      const sibling = await organizationSetup.unit(parent.id);
      const user = await organizationSetup.user(userType, sibling.id);
      return { client, user, organization };
    });

    await test.step("Sign in through the organization's authorize URL", async () => {
      await organizationSignInPage.open(authorizeUrl(client, organization.id));
      await organizationSignInPage.signIn(user.username, user.password);
    });

    await test.step("Verify the user is not found and stays on the sign-in form", async () => {
      await expect(organizationSignInPage.errorAlert).toHaveText(messages.userNotFound, {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(organizationSignInPage.usernameInput).toBeVisible();
    });
  });

  /** TC003: The authorize URL of an organization the client isn't shared with sends the browser back refused. */
  test("TC003: A client not shared with the organization in the authorize URL is refused", async ({
    organizationSetup,
    organizationSignInPage,
  }) => {
    const { client, unshared } = await test.step("Share the client with one of two organizations", async () => {
      const { parent, client } = await organizationSetup.parentClient();
      const shared = await organizationSetup.unit(parent.id);
      const unshared = await organizationSetup.unit(parent.id);
      await organizationSetup.shareClient(client, [shared.id]);
      return { client, unshared };
    });

    const callback = await test.step("Open the other organization's authorize URL", async () => {
      await organizationSignInPage.open(authorizeUrl(client, unshared.id));
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the client is told it isn't authorized there, with no code", async () => {
      expect(callback.get("error")).toBe("unauthorized_client");
      expect(callback.get("error_description")).toBe(messages.clientNotInOrganization);
      expect(callback.has("code")).toBe(false);
    });
  });
});
