// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Teardown List
 *
 * Records how to remove what a test created and removes it in reverse, so a resource goes before
 * the organization unit that owns it and a child unit before its parent. The `teardown` fixture
 * runs it after the test, while the test's request context is still open.
 */

type TeardownStep = { label: string; remove: () => Promise<boolean> };

export class TeardownList {
  private readonly steps: TeardownStep[] = [];

  /** Record a removal, which runs before every removal recorded earlier. */
  add(label: string, remove: () => Promise<boolean>): void {
    this.steps.push({ label, remove });
  }

  /** Run every recorded removal, newest first, and forget them. Never throws: a failed removal is only logged. */
  async run(): Promise<void> {
    for (const { label, remove } of this.steps.splice(0).reverse()) {
      if (!(await remove().catch(() => false))) {
        console.warn(`Teardown: failed to remove ${label}`);
      }
    }
  }
}
