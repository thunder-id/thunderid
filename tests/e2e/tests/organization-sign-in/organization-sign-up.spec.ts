// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Organization Sign-in E2E Tests - Organization Sign-up
 *
 * The shipped organization sign-up templates on the Gate: the account's credentials, then the organization the sign-up
 * creates directly beneath the client's unit, where the user gets a role the parent shares with every organization.
 * The plain template creates the user in the new organization; the shared account template creates it in the parent
 * and shares it into the new one. Either way the user then signs in through the same client and lands there.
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

test.describe("Organization Sign-in - Organization Sign-up", { tag: [TestTags.B2B, TestTags.AUTHENTICATION] }, () => {
  /** TC001: The sign-up creates the organization with the user and its role in it, and the user signs in there. */
  test("TC001: Signing up creates an organization the user is in and signs in to", async ({
    organizationSetup,
    organizationSignInPage,
    rolesApi,
    request,
  }) => {
    const { parent, roleId, client } = await test.step("Set up a client with the organization sign-up", async () => {
      return organizationSetup.signUpClient("ORGANIZATION_SIGNUP");
    });
    const { username, password, handle } = organizationSetup.signUpDetails(parent);

    await test.step("Sign up with an account and a new organization", async () => {
      await organizationSignInPage.openSignUp(client.id);
      await organizationSignInPage.chooseCredentials(username, password);
      await organizationSignInPage.createOrganization(`E2E ${handle}`, handle);
      await organizationSignInPage.landedOn(client.url);
    });

    const { organization, user } = await test.step("Verify the organization holds the user and its role", async () => {
      const created = await organizationSetup.signedUp(parent, handle, username);
      expect(created.organization.parent).toBe(parent.id);
      expect(created.user.ouId).toBe(created.organization.id);
      expect(await rolesApi.listAssignments(roleId)).toContainEqual(
        expect.objectContaining({ id: created.user.id, ouId: created.organization.id })
      );
      return created;
    });

    const callback = await test.step("Sign in with the new account", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signIn(username, password);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the sign-in landed in the new organization", async () => {
      const claims = await signedInClaims(request, client, callback.get("code") ?? "");
      expect(claims).toMatchObject({ sub: user.id, ouId: organization.id, ouHandle: handle });
    });
  });

  /** TC002: The shared account sign-up keeps the user in the parent and shares it into the new organization. */
  test("TC002: A shared account sign-up keeps the user in the parent and signs in to the new organization", async ({
    organizationSetup,
    organizationSignInPage,
    rolesApi,
    request,
  }) => {
    const { parent, roleId, client } = await test.step("Set up a client with the shared account sign-up", async () => {
      return organizationSetup.signUpClient("ORGANIZATION_SIGNUP_SHARED_ACCOUNT");
    });
    const { username, password, handle } = organizationSetup.signUpDetails(parent);

    await test.step("Sign up with an account and a new organization", async () => {
      await organizationSignInPage.openSignUp(client.id);
      await organizationSignInPage.chooseCredentials(username, password);
      await organizationSignInPage.createOrganization(`E2E ${handle}`, handle);
      await organizationSignInPage.landedOn(client.url);
    });

    const { organization, user } = await test.step("Verify where the user and its role are", async () => {
      const created = await organizationSetup.signedUp(parent, handle, username);
      expect(created.user.ouId).toBe(parent.id);
      const assignments = await rolesApi.listAssignments(roleId);
      expect(assignments).toContainEqual(
        expect.objectContaining({ id: created.user.id, ouId: created.organization.id })
      );
      expect(assignments).not.toContainEqual(expect.objectContaining({ id: created.user.id, ouId: parent.id }));
      return created;
    });

    const callback = await test.step("Sign in with the new account", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signIn(username, password);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the sign-in landed in the new organization", async () => {
      const claims = await signedInClaims(request, client, callback.get("code") ?? "");
      expect(claims).toMatchObject({ sub: user.id, ouId: organization.id, ouHandle: handle });
    });
  });

  /** TC003: A handle another organization already has is refused, and a free one then completes the sign-up. */
  test("TC003: A taken organization handle is asked for again", async ({
    organizationSetup,
    organizationSignInPage,
  }) => {
    const { parent, client, taken } = await test.step("Set up a client and an organization beneath it", async () => {
      const { parent, client } = await organizationSetup.signUpClient("ORGANIZATION_SIGNUP");
      const taken = await organizationSetup.unit(parent.id);
      return { parent, client, taken };
    });
    const { username, password, handle } = organizationSetup.signUpDetails(parent);

    await test.step("Sign up naming the existing organization's handle", async () => {
      await organizationSignInPage.openSignUp(client.id);
      await organizationSignInPage.chooseCredentials(username, password);
      await organizationSignInPage.createOrganization(`E2E ${handle}`, taken.handle);
    });

    await test.step("Verify the handle is refused and asked for again", async () => {
      await expect(organizationSignInPage.errorAlert).toContainText(messages.handleTaken, {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(organizationSignInPage.organizationHandleInput).toBeVisible();
    });

    await test.step("Name a free handle and finish the sign-up", async () => {
      await organizationSignInPage.createOrganization(`E2E ${handle}`, handle);
      await organizationSignInPage.landedOn(client.url);
    });

    await test.step("Verify the user is in the organization with the free handle", async () => {
      const created = await organizationSetup.signedUp(parent, handle, username);
      expect(created.user.ouId).toBe(created.organization.id);
    });
  });
});
