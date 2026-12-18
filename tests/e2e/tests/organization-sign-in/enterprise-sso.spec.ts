// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Organization Sign-in E2E Tests - Enterprise SSO
 *
 * The shipped enterprise SSO template's "Sign in with SSO" entry picks the organization by its handle before sign-in,
 * then signs in through the identity provider that organization chose for itself: an OpenID Connect connection the
 * organization owns, set as its value of the flow's enterpriseIdp variable. The provider is the mock Google OpenID
 * Connect server on a free port, used as a plain OpenID Connect provider with a client ID no other spec uses, so it
 * needs none of the server-wide Google settings the social login specs change.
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
import { serverUrl } from "../../utils/api-request";
import { MockGoogleOIDCServer } from "../../utils/mock-google-oidc-server";
import { authorizeUrl, signedInClaims } from "../../utils/organization-sign-in";
import { TestDataFactory } from "../../utils/test-data";

const messages = UIMessages.organizationSignIn;

const providerClientId = "e2e-b2b-enterprise-sso-client";
const providerClientSecret = "e2e-b2b-enterprise-sso-secret";

test.describe("Organization Sign-in - Enterprise SSO", { tag: [TestTags.B2B, TestTags.AUTHENTICATION] }, () => {
  /** TC001: The organization named by its handle signs the user in through its own provider, and the user lands there. */
  test("TC001: An organization's handle signs in through its own identity provider", async ({
    organizationSetup,
    organizationSignInPage,
    connectionsApi,
    flowsApi,
    sharingPoliciesApi,
    usersApi,
    teardown,
    request,
  }) => {
    const { client, organization, account } = await test.step("Give an organization its own provider", async () => {
      const parent = await organizationSetup.unit();
      const userType = await organizationSetup.userType(parent.id);
      const organization = await organizationSetup.unit(parent.id);
      const unique = TestDataFactory.generateUniqueId("e2e-sso");
      const account = { sub: unique, email: `${unique}@enterprise.example`, emailVerified: true, name: "E2E SSO" };
      const provider = new MockGoogleOIDCServer(0, providerClientId, providerClientSecret);
      provider.addUser(account);
      await provider.start();
      teardown.add("enterprise identity provider", () => provider.stop().then(() => true));
      const providerUrl = provider.getURL();
      const connection = await connectionsApi.create("oidc", {
        name: `E2E ${organization.handle} IdP`,
        description: "The organization's own OpenID Connect provider",
        ouId: organization.id,
        clientId: providerClientId,
        clientSecret: providerClientSecret,
        redirectUri: `${serverUrl}/gate/callback`,
        authorizationEndpoint: `${providerUrl}/o/oauth2/v2/auth`,
        tokenEndpoint: `${providerUrl}/token`,
        userInfoEndpoint: `${providerUrl}/v1/userinfo`,
        jwksEndpoint: `${providerUrl}/oauth2/v3/certs`,
        scopes: ["openid", "email", "profile"],
      });
      teardown.add(`connection ${connection.id}`, () => connectionsApi.deleteById("oidc", connection.id));
      // Made after the connection, so teardown deletes the flow, whose variable names the connection, first.
      const flow = await organizationSetup.signInFlow(parent.id);
      await sharingPoliciesApi.share(`/flows/${flow.id}`, {
        childUnits: { mode: "all", overlayRules: { "variables.enterpriseIdp": { editable: true } } },
      });
      await flowsApi.setVariables(flow.id, organization.id, { enterpriseIdp: connection.id });
      const client = await organizationSetup.client(parent.id, userType, flow.id);
      await organizationSetup.shareClient(client, "all");
      return { client, organization, account };
    });

    const callback = await test.step("Sign in with SSO, naming the organization by its handle", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signInWithSsoButton.click();
      await organizationSignInPage.enterOrganizationHandle(organization.handle);
      return organizationSignInPage.landedOn(client.redirectUri);
    });

    await test.step("Verify the sign-in landed in the organization, with the user created there", async () => {
      const claims = await signedInClaims(request, client, callback.get("code") ?? "");
      const userId = String(claims.sub);
      teardown.add(`user ${userId}`, () => usersApi.deleteById(userId));
      expect(claims).toMatchObject({ ouId: organization.id, ouHandle: organization.handle });
      const user = await usersApi.get(userId);
      expect(user.ouId).toBe(organization.id);
      expect(user.attributes.email).toBe(account.email);
    });
  });

  /** TC002: A handle that names no organization beneath the client's unit is asked for again. */
  test("TC002: An unknown organization handle is asked for again", async ({
    organizationSetup,
    organizationSignInPage,
  }) => {
    const { client } = await test.step("Share a client with every organization beneath its unit", async () => {
      const { parent, client } = await organizationSetup.parentClient();
      await organizationSetup.unit(parent.id);
      await organizationSetup.shareClient(client, "all");
      return { client };
    });

    await test.step("Sign in with SSO, naming an organization that doesn't exist", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signInWithSsoButton.click();
      await organizationSignInPage.enterOrganizationHandle(TestDataFactory.generateUniqueId("e2e-nowhere"));
    });

    await test.step("Verify the handle is refused and asked for again", async () => {
      await expect(organizationSignInPage.errorAlert).toHaveText(messages.invalidOrganization, {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(organizationSignInPage.organizationHandleInput).toBeVisible();
    });
  });

  /** TC003: The handle of an organization the client isn't shared with is refused, and asked for again. */
  test("TC003: An organization the client isn't shared with can't be signed in to by its handle", async ({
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

    await test.step("Sign in with SSO, naming the other organization", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signInWithSsoButton.click();
      await organizationSignInPage.enterOrganizationHandle(unshared.handle);
    });

    await test.step("Verify the application is not available there and the handle is asked for again", async () => {
      await expect(organizationSignInPage.errorAlert).toHaveText(messages.applicationNotInOrganization, {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(organizationSignInPage.organizationHandleInput).toBeVisible();
    });
  });

  /** TC004: An organization that set no identity provider sends the user back to the sign-in form. */
  test("TC004: An organization with no identity provider goes back to sign-in", async ({
    organizationSetup,
    organizationSignInPage,
  }) => {
    const { client, organization } = await test.step("Set up an organization with no provider", async () => {
      const { parent, client } = await organizationSetup.parentClient();
      const organization = await organizationSetup.unit(parent.id);
      await organizationSetup.shareClient(client, "all");
      return { client, organization };
    });

    await test.step("Sign in with SSO, naming the organization", async () => {
      await organizationSignInPage.open(authorizeUrl(client));
      await organizationSignInPage.signInWithSsoButton.click();
      await organizationSignInPage.enterOrganizationHandle(organization.handle);
    });

    await test.step("Verify the provider is not found and the sign-in form is back", async () => {
      await expect(organizationSignInPage.errorAlert).toHaveText(messages.identityProviderNotSet, {
        timeout: Timeouts.ELEMENT_VISIBILITY,
      });
      await expect(organizationSignInPage.usernameInput).toBeVisible();
    });
  });
});
