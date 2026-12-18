/* eslint-disable playwright/require-top-level-describe */
// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Vanilla Sample Profile Tests
 *
 * The vanilla sample signs users in through the Flow Execution API from its own server, then calls
 * the users API for them. The users API accepts only access tokens, so its server must exchange the
 * flow's auth assertion for one; without that, its Profile page never loads (#7453).
 *
 * Test Cases:
 * - TC001: Sign in, open Profile, edit an attribute, change the password (which signs the user out),
 *   sign in with the new password, then sign out
 *
 * Prerequisites (automatically handled):
 * - The vanilla sample running at VANILLA_SAMPLE_APP_URL, with its basic bundle imported
 * - A dedicated customer user is created via the API before these tests and removed afterward
 *
 * Required environment variables:
 * - VANILLA_SAMPLE_APP_URL: URL of the vanilla sample (e.g., https://localhost:3001)
 * - SERVER_URL: URL of the server (default: https://localhost:8090)
 * - ADMIN_USERNAME: Admin username (default: "admin")
 * - ADMIN_PASSWORD: Admin password (default: "admin")
 */

import { test, expect, UsersApi } from "../../fixtures/sample-app";
import { TestDataFactory } from "../../utils/test-data";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";

const vanillaSampleUrl = process.env.VANILLA_SAMPLE_APP_URL;

// Skip tests if VANILLA_SAMPLE_APP_URL is not provided
const describeOrSkip = vanillaSampleUrl ? test.describe : test.describe.skip;

describeOrSkip("Vanilla Sample - Profile", { tag: [TestTags.AUTHENTICATION] }, () => {
  const testUser = TestDataFactory.createUser();
  const newPassword = `${testUser.password}-Changed1`;
  const editedGivenName = `Edited_${TestDataFactory.generateUniqueId()}`;
  let userId: string | null = null;

  test.beforeAll(async ({ request }) => {
    // The sample's application admits only the customer user type.
    const user = await new UsersApi(request).createUser(testUser, "customer");
    userId = user.id;
  });

  test.afterAll(async ({ request }) => {
    if (userId) {
      await new UsersApi(request).deleteById(userId);
    }
  });

  test("TC001: Profile loads and saves changes after an app-native sign-in", async ({
    vanillaSamplePage,
    usersApi,
    page,
  }) => {
    await test.step("Sign in", async () => {
      await vanillaSamplePage.goto(vanillaSampleUrl!);
      await vanillaSamplePage.signIn(testUser.username, testUser.password);
      await expect(vanillaSamplePage.accountMenuButton).toBeVisible({ timeout: Timeouts.REDIRECT });
    });

    await test.step("Open Profile", async () => {
      await vanillaSamplePage.openProfile();
      await expect(vanillaSamplePage.text(testUser.email)).toBeVisible({ timeout: Timeouts.PAGE_LOAD });
    });

    await test.step("Edit an attribute", async () => {
      await vanillaSamplePage.editAttribute("First Name", editedGivenName);
      await expect(vanillaSamplePage.alert("Profile updated successfully.")).toBeVisible({
        timeout: Timeouts.DEFAULT_ACTION,
      });
      await expect(vanillaSamplePage.text(editedGivenName)).toBeVisible();
      const stored = await usersApi.get(userId!);
      expect(stored.attributes.given_name, "the edit must reach the server").toBe(editedGivenName);
    });

    let passwordChangedSecond = 0;
    await test.step("Change the password", async () => {
      await vanillaSamplePage.updatePassword(testUser.password, newPassword);
      // The change revokes this session's token, so the app signs the user out and asks for the new password.
      await expect(vanillaSamplePage.alert("Password updated. Sign in with your new password.")).toBeVisible({
        timeout: Timeouts.PAGE_LOAD,
      });
      passwordChangedSecond = Math.floor(Date.now() / 1000);
      const profile = await page.request.get(`${vanillaSampleUrl}/api/profile`);
      expect(profile.status(), "the password change must end the session").toBe(401);
    });

    await test.step("Sign in with the new password", async () => {
      // The password change revokes the user's tokens issued up to the change, judged by their
      // whole-second iat, so a sign-in in that same second would get an assertion that cannot be exchanged.
      await expect.poll(() => Math.floor(Date.now() / 1000)).toBeGreaterThan(passwordChangedSecond);
      await vanillaSamplePage.signIn(testUser.username, newPassword);
      await expect(vanillaSamplePage.accountMenuButton).toBeVisible({ timeout: Timeouts.REDIRECT });
    });

    await test.step("Sign out", async () => {
      await vanillaSamplePage.signOut();
      await expect(vanillaSamplePage.usernameInput).toBeVisible({ timeout: Timeouts.PAGE_LOAD });
      const profile = await page.request.get(`${vanillaSampleUrl}/api/profile`);
      expect(profile.status(), "signing out must end the session the profile proxy uses").toBe(401);
    });
  });
});
