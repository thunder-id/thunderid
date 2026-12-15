// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Sessions - Revocation E2E Tests
 *
 * Covers revoking from a user's Sessions tab: one session, after a cancelled first try, and every
 * session with Revoke all. Each user is created via the Users API and signed in twice through the
 * E2E admin native app, so it has two sessions with that app in them. The app registers no
 * back-channel logout URI, so the result reports its sign-out as not supported.
 *
 * Required environment variables:
 * - BASE_URL: Console base URL
 * - ADMIN_USERNAME / ADMIN_PASSWORD: admin credentials (console sign-in + API user setup/teardown)
 */

import { expect, test, UsersApi } from "../../fixtures/console";
import { TestTags } from "../../constants/test-tags";
import { Timeouts } from "../../constants/timeouts";
import { UIMessages } from "../../constants/ui-messages";
import { E2E_ADMIN_NATIVE_APP_ID } from "../../utils/authentication";
import { TestDataFactory } from "../../utils/test-data";

const copy = UIMessages.sessions;

test.describe("Sessions - Revocation", { tag: [TestTags.SESSIONS, TestTags.USER_MANAGEMENT] }, () => {
  // Generated at describe scope so afterAll can see the names, same as user-suspension.spec.ts.
  const revokeOneUser = TestDataFactory.createUser();
  const revokeAllUser = TestDataFactory.createUser();

  test.afterAll(async ({ request }) => {
    const usersApi = new UsersApi(request);
    for (const { username } of [revokeOneUser, revokeAllUser]) {
      const deleted = await usersApi.deleteByUsername(username);
      console.log(`Teardown: removed ${deleted} user(s) matching ${username}`);
    }
  });

  /** TC001: Revoke one of the user's sessions */
  test("TC001: Revoke session ends only that session and reports its application", async ({
    usersPage,
    usersApi,
    sessionsApi,
    applicationsApi,
  }) => {
    const { sessions } = usersPage;
    const appName = (await applicationsApi.get(E2E_ADMIN_NATIVE_APP_ID)).name;
    const user = await test.step("Create the user and sign them in twice", async () => {
      const created = await usersApi.createUser(revokeOneUser);
      await sessionsApi.signIn(revokeOneUser.username, revokeOneUser.password);
      await sessionsApi.signIn(revokeOneUser.username, revokeOneUser.password);
      return created;
    });

    await test.step("The Sessions tab lists both sessions", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab(copy.tab);
      await expect(sessions.sessions).toHaveCount(2, { timeout: Timeouts.PAGE_LOAD });
    });

    await test.step("Cancel leaves the session", async () => {
      await sessions.revokeSession(0);
      await expect(sessions.dialogTitle).toHaveText(copy.confirm.sessionTitle);
      await sessions.pressDialogButton(copy.cancel);
      await expect(sessions.dialog).toBeHidden({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.sessions).toHaveCount(2);
    });

    await test.step("Revoke, and the result reports the application", async () => {
      await sessions.revokeSession(0);
      await sessions.pressDialogButton(copy.confirm.revoke);
      await expect(sessions.dialogTitle).toHaveText(copy.result.sessionTitle, { timeout: Timeouts.FORM_LOAD });
      await expect(sessions.dialog).toContainText(copy.result.accessRevokedForParticipant);
      await expect(sessions.resultParticipants).toHaveCount(1);
      await expect(sessions.resultParticipant(appName)).toContainText(copy.result.notSupported);
    });

    await test.step("Done, and only the other session is left", async () => {
      await sessions.pressDialogButton(copy.done);
      await expect(sessions.dialog).toBeHidden({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.sessions).toHaveCount(1, { timeout: Timeouts.FORM_LOAD });
      expect(await sessionsApi.listForUser(user.id)).toHaveLength(1);
    });
  });

  /** TC002: Revoke all of the user's sessions */
  test("TC002: Revoke all ends every session and groups the result by participant", async ({
    usersPage,
    usersApi,
    sessionsApi,
    applicationsApi,
  }) => {
    const { sessions } = usersPage;
    const appName = (await applicationsApi.get(E2E_ADMIN_NATIVE_APP_ID)).name;
    const user = await test.step("Create the user and sign them in twice", async () => {
      const created = await usersApi.createUser(revokeAllUser);
      await sessionsApi.signIn(revokeAllUser.username, revokeAllUser.password);
      await sessionsApi.signIn(revokeAllUser.username, revokeAllUser.password);
      return created;
    });

    await test.step("The Sessions tab lists both sessions", async () => {
      await usersPage.gotoUserDetails(user.id);
      await usersPage.clickTab(copy.tab);
      await expect(sessions.sessions).toHaveCount(2, { timeout: Timeouts.PAGE_LOAD });
    });

    await test.step("Revoke all, and the result groups the sessions by participant", async () => {
      await sessions.revokeAllButton.click();
      await expect(sessions.dialogTitle).toHaveText(copy.confirm.allTitle);
      await sessions.pressDialogButton(copy.confirm.revokeAll);
      await expect(sessions.dialogTitle).toHaveText(copy.result.allTitle(2), { timeout: Timeouts.FORM_LOAD });
      await expect(sessions.dialog).toContainText(copy.result.grouped);
      await expect(sessions.resultParticipants).toHaveCount(1);
      const application = sessions.resultParticipant(appName);
      await expect(application).toContainText(copy.result.inSessions(2));
      await expect(application).toContainText(copy.result.notSupported);
    });

    await test.step("Done, and the user has no sessions left", async () => {
      await sessions.pressDialogButton(copy.done);
      await expect(sessions.dialog).toBeHidden({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.emptyMessage).toBeVisible({ timeout: Timeouts.FORM_LOAD });
      await expect(sessions.revokeAllButton).toBeHidden();
      expect(await sessionsApi.listForUser(user.id)).toHaveLength(0);
    });
  });
});
