// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import { Page, Locator } from "@playwright/test";
import { UIMessages } from "../../constants/ui-messages";

const copy = UIMessages.sessions;

/**
 * The Sessions tab a user or application details page shows: the list of sessions, the revoke
 * actions, and the dialog that confirms a revocation and then reports what it did for each
 * participant. Each details page object composes one, as it does AccountStatusControls.
 */
export class SessionsPanel {
  /** Each session's header, which expands or collapses its details. */
  readonly sessions: Locator;
  readonly emptyMessage: Locator;
  readonly revokeAllButton: Locator;
  /** The button in the expanded session's details. */
  readonly revokeSessionButton: Locator;
  readonly dialog: Locator;
  readonly dialogTitle: Locator;
  /** The participants the result lists, one row each. */
  readonly resultParticipants: Locator;

  constructor(readonly page: Page) {
    const panel = page.locator('[role="tabpanel"]:not([hidden])');
    this.sessions = panel.locator("button[aria-expanded]");
    this.emptyMessage = panel.getByText(copy.empty, { exact: true });
    this.revokeAllButton = panel.getByRole("button", { name: copy.revokeAll, exact: true });
    this.revokeSessionButton = panel.getByRole("button", { name: copy.revokeSession, exact: true });
    this.dialog = page.getByRole("dialog");
    this.dialogTitle = this.dialog.locator("h2");
    this.resultParticipants = this.dialog.getByRole("list", { name: copy.result.participants }).getByRole("listitem");
  }

  /** Expand the session, unless it already is, and open its Revoke session dialog. */
  async revokeSession(index: number): Promise<void> {
    const session = this.sessions.nth(index);
    if ((await session.getAttribute("aria-expanded")) !== "true") {
      await session.click();
    }
    await this.revokeSessionButton.click();
  }

  /** Press one of the open dialog's buttons. */
  async pressDialogButton(label: string): Promise<void> {
    await this.dialog.getByRole("button", { name: label, exact: true }).click();
  }

  /** The result's row for an application or agent. */
  resultParticipant(name: string): Locator {
    return this.resultParticipants.filter({ hasText: name });
  }
}
