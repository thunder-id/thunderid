// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Organization Sign-in E2E Tests - Organization Picker
 *
 * A password sign-in through the shipped enterprise SSO template decides the organization after sign-in: one of the
 * organizations directly beneath the client's unit that the user is in and the client can be used from. The client
 * and its flow are owned by a parent unit, everything is created through the API, and the client's access token says
 * which organization the sign-in landed in.
 *
 * Required environment variables:
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (API setup/teardown)
 *
 * Optional:
 * - SERVER_URL: backend base URL (default https://localhost:8090)
 */

import { expect, test } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { UIMessages } from "../../constants/ui-messages";
import { authorizeUrl, signedInClaims } from "../../utils/organization-sign-in";

const messages = UIMessages.organizationSignIn;

test.describe("Organization Sign-in - Organization Picker", { tag: [TestTags.B2B, TestTags.AUTHENTICATION] }, () => {
  /** TC001: A user in two organizations is offered both, and the sign-in lands in the one picked. */
  test("TC001: A user in two organizations picks the one the sign-in lands in", async ({
    organizationSetup,
    organizationSignInPage,
    request,
  }) => {
    const { client, user, first, second } = await test.step("Share a user into two organizations", async () => {
      const { parent, userType, client } = await organizationSetup.parentClient();
      await organizationSetup.shareClient(client, "all");
      const first = await organizationSetup.unit(parent.id);
      const second = await organizationSetup.unit(parent.id);
      const user = await organizationSetup.user(userType, parent.id, [first.id, second.id]);
      return { client, user, first, second };
    });

    await test.step("Sign in with the username and password", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signIn(user.username, user.password);
    });

    await test.step("Verify both organizations are offered by their handles", async () => {
      await organizationSignInPage.openOrganizations();
      await expect(organizationSignInPage.organizationOptions).toHaveText([first.handle, second.handle].sort());
    });

    const callback = await test.step("Pick the second organization", async () => {
      await organizationSignInPage.pickOrganization(second.handle);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the sign-in landed in the organization picked", async () => {
      const claims = await signedInClaims(request, client, callback.get("code") ?? "");
      expect(claims).toMatchObject({ sub: user.id, ouId: second.id, ouHandle: second.handle });
    });
  });

  /** TC002: A user in one organization is not asked which, and the sign-in lands there. */
  test("TC002: A user in one organization is not asked which", async ({
    organizationSetup,
    organizationSignInPage,
    request,
  }) => {
    const { client, user, organization } = await test.step("Create a user in one of two organizations", async () => {
      const { parent, userType, client } = await organizationSetup.parentClient();
      await organizationSetup.shareClient(client, "all");
      const organization = await organizationSetup.unit(parent.id);
      await organizationSetup.unit(parent.id);
      const user = await organizationSetup.user(userType, organization.id);
      return { client, user, organization };
    });

    const callback = await test.step("Sign in with the username and password, with no organization asked", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signIn(user.username, user.password);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the sign-in landed in the user's organization", async () => {
      const claims = await signedInClaims(request, client, callback.get("code") ?? "");
      expect(claims).toMatchObject({ sub: user.id, ouId: organization.id });
    });
  });

  /** TC003: A user whose only organization the client isn't shared with is sent back to the client refused. */
  test("TC003: A user whose organization the client isn't shared with is refused", async ({
    organizationSetup,
    organizationSignInPage,
  }) => {
    const { client, user } = await test.step("Put the client and user in different organizations", async () => {
      const { parent, userType, client } = await organizationSetup.parentClient();
      const shared = await organizationSetup.unit(parent.id);
      const unshared = await organizationSetup.unit(parent.id);
      await organizationSetup.shareClient(client, [shared.id]);
      const user = await organizationSetup.user(userType, unshared.id);
      return { client, user };
    });

    const callback = await test.step("Sign in with the username and password", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signIn(user.username, user.password);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the client is told access was denied, with no code", async () => {
      expect(callback.get("error")).toBe("access_denied");
      expect(callback.get("error_description")).toBe(messages.noAccessToApplication);
      expect(callback.has("code")).toBe(false);
    });
  });
});
