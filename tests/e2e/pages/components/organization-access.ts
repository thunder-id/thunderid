// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import { Page, Locator } from "@playwright/test";
import { Timeouts } from "../../constants/timeouts";
import { escapeRegExp } from "../../utils/regex";

export type ChildUnitReach = "Only this OU" | "Include all OUs below";

/** The button for `reach` in a unit's reach toggle, in the granted list or the picker that `scope` holds. */
const reachToggle = (scope: Locator, name: string, reach: ChildUnitReach): Locator =>
  scope
    .getByRole("group", { name: `Reach for ${name}`, exact: true })
    .getByRole("button", { name: reach, exact: true });

/**
 * The shared Organization Access screen (`OrganizationAccessSettings` from
 * `@thunderid/configure-resource-sharing`), which any shareable resource mounts: users, roles,
 * applications and resource servers as a tab, a flow in its Share dialog. It has no test ids, so it
 * is driven by its radio groups, buttons and dialogs, the same accessible names a screen reader would
 * use. Each choice card's radio is named by its title followed by its description, so choices are
 * matched on the leading title.
 */
export class OrganizationAccessSettings {
  readonly scopeGroup: Locator;
  readonly childUnitsGroup: Locator;
  readonly treesGroup: Locator;
  readonly grantChildUnitsButton: Locator;
  readonly addExceptionButton: Locator;
  readonly addTreeButton: Locator;
  readonly childUnitsDialog: Locator;
  readonly exceptionsDialog: Locator;
  readonly treesDialog: Locator;

  /**
   * @param root Where the screen is drawn. Defaults to the open tab panel, the only one un-hidden;
   *   a flow passes its Share dialog.
   */
  constructor(
    readonly page: Page,
    readonly root: Locator = page.locator('[role="tabpanel"]:not([hidden])')
  ) {
    // The first choice group is the scope; its name is the heading each resource type sets.
    this.scopeGroup = root.getByRole("radiogroup").first();
    this.childUnitsGroup = root.getByRole("radiogroup", { name: /^Child organization units$/ });
    this.treesGroup = root.getByRole("radiogroup", { name: /^Other organization trees$/ });
    this.grantChildUnitsButton = root.getByRole("button", { name: "Grant access", exact: true });
    this.addExceptionButton = root.getByRole("button", { name: "Add exception", exact: true });
    this.addTreeButton = root.getByRole("button", { name: "Add a tree", exact: true });
    this.childUnitsDialog = page.getByRole("dialog", { name: "Grant access to child organization units" });
    this.exceptionsDialog = page.getByRole("dialog", { name: "Add exceptions" });
    this.treesDialog = page.getByRole("dialog", { name: "Grant access to other trees" });
  }

  /** A choice in the scope group, e.g. `Default only` or `Default and chosen units`. */
  scopeChoice(title: string | RegExp): Locator {
    return this.scopeGroup.getByRole("radio", {
      name: typeof title === "string" ? new RegExp(`^${escapeRegExp(title)}`) : title,
    });
  }

  /** A choice in the child units group: `None`, `All child organization units` or `Selected child organization units`. */
  childUnitsChoice(title: string): Locator {
    return this.childUnitsGroup.getByRole("radio", { name: new RegExp(`^${escapeRegExp(title)}`) });
  }

  /** A choice in the other trees group: `None`, `Selected trees` or `Every tree`. */
  treesChoice(title: string): Locator {
    return this.treesGroup.getByRole("radio", { name: new RegExp(`^${escapeRegExp(title)}`) });
  }

  /** A granted unit's revoke button, which only a granted unit or tree has. */
  grantedUnit(name: string): Locator {
    return this.root.getByRole("button", { name: `Revoke access for ${name}`, exact: true });
  }

  /** A granted unit's whole row: its name, reach, revoke action and what the resource draws under it. */
  grantedUnitRow(name: string): Locator {
    // A `has` locator is resolved inside each list item, so it starts from the page, not the root.
    const revoke = this.page.getByRole("button", { name: `Revoke access for ${name}`, exact: true });
    return this.root.getByRole("listitem").filter({ has: revoke });
  }

  /** The reach toggle of a granted unit, pressed on the reach it has. */
  reachButton(name: string, reach: ChildUnitReach): Locator {
    return reachToggle(this.root, name, reach);
  }

  /** The Mandated roles field a user share shows under a unit granted with a unit-only reach. */
  mandatedRolesField(unitName: string): Locator {
    return this.grantedUnitRow(unitName).getByRole("combobox", { name: "Mandated roles" });
  }

  /** A role chosen in a unit's Mandated roles field. */
  mandatedRole(unitName: string, roleName: string): Locator {
    return this.grantedUnitRow(unitName).getByRole("button", { name: roleName, exact: true });
  }

  /** An organization unit listed under Except, found by its remove action. */
  exception(name: string): Locator {
    return this.root.getByLabel(`Remove ${name} from exceptions`, { exact: true });
  }

  // Choices are clicked, not checked: a choice that clears settings asks for confirmation first,
  // and its radio only changes once that is confirmed.
  async chooseScope(title: string | RegExp) {
    const choice = this.scopeChoice(title);
    await choice.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    await choice.click();
  }

  async chooseChildUnits(title: string) {
    const choice = this.childUnitsChoice(title);
    await choice.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    await choice.click();
  }

  async chooseTrees(title: string) {
    const choice = this.treesChoice(title);
    await choice.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    await choice.click();
  }

  /** Grant child units by name through the picker, setting each one's reach (the picker starts at "Include all OUs below"). */
  async grantChildUnits(units: { name: string; reach: ChildUnitReach }[]) {
    await this.grantChildUnitsButton.click();
    await this.childUnitsDialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    for (const { name, reach } of units) {
      await this.pickUnit(this.childUnitsDialog, name);
      // The picker is a dialog outside the tab, so its toggles are found in it rather than through reachButton.
      await reachToggle(this.childUnitsDialog, name, reach).click();
    }
    await this.childUnitsDialog.getByRole("button", { name: "Grant access", exact: true }).click();
    await this.childUnitsDialog.waitFor({ state: "hidden", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** Exclude child units by name under All child organization units. */
  async addExceptions(names: string[]) {
    await this.addExceptionButton.click();
    await this.exceptionsDialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    for (const name of names) {
      await this.pickUnit(this.exceptionsDialog, name);
    }
    await this.exceptionsDialog.getByRole("button", { name: "Apply exceptions", exact: true }).click();
    await this.exceptionsDialog.waitFor({ state: "hidden", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** Grant other trees by the name of their top unit, under Selected trees. */
  async grantTrees(names: string[]) {
    await this.addTreeButton.click();
    await this.treesDialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    for (const name of names) {
      await this.pickUnit(this.treesDialog, name);
    }
    await this.treesDialog.getByRole("button", { name: "Grant access", exact: true }).click();
    await this.treesDialog.waitFor({ state: "hidden", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /** Change a granted unit's reach. */
  async setReach(name: string, reach: ChildUnitReach) {
    await this.reachButton(name, reach).click();
  }

  /** Choose roles by name in a unit's Mandated roles field. */
  async mandateRoles(unitName: string, roleNames: string[]) {
    const field = this.mandatedRolesField(unitName);
    for (const roleName of roleNames) {
      await field.click();
      await this.page.getByRole("option", { name: roleName, exact: true }).click();
    }
    await field.press("Escape");
  }

  /** Confirm a switch that clears settings, by the confirmation's action label, e.g. `Remove affiliations`. */
  async confirmSwitch(actionLabel: string) {
    const dialog = this.page
      .getByRole("dialog")
      .filter({ has: this.page.getByRole("button", { name: actionLabel, exact: true }) });
    await dialog.waitFor({ state: "visible", timeout: Timeouts.ELEMENT_VISIBILITY });
    await dialog.getByRole("button", { name: actionLabel, exact: true }).click();
    await dialog.waitFor({ state: "hidden", timeout: Timeouts.ELEMENT_VISIBILITY });
  }

  /**
   * Check a unit in a picker. Each row is a label holding the checkbox, the unit's name and its handle. The units
   * load after the dialog opens, so the row is awaited before it is checked: checking a row the list is still
   * rendering fails at once instead of retrying. `check` throws if the box doesn't end up checked.
   */
  private async pickUnit(dialog: Locator, name: string) {
    const unit = dialog.getByRole("checkbox", { name: new RegExp(`^${escapeRegExp(name)}`) });
    await unit.waitFor({ timeout: Timeouts.ELEMENT_VISIBILITY });
    await unit.check();
  }
}
