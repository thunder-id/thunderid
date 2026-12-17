// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import getTreeItemDetails from './getTreeItemDetails';
import type {OrganizationUnit} from '../models/organization-unit';
import type {OrganizationUnitTreeItem} from '../models/organization-unit-tree';

/**
 * Copies the latest name and details of the given organization units onto their tree items,
 * keeping each item's loaded children. Returns the same array when nothing changed.
 */
export default function refreshTreeItems(
  items: OrganizationUnitTreeItem[],
  ous: OrganizationUnit[],
): OrganizationUnitTreeItem[] {
  const ousById = new Map(ous.map((ou) => [ou.id, ou]));

  const refresh = (list: OrganizationUnitTreeItem[]): OrganizationUnitTreeItem[] => {
    let changed = false;
    const next = list.map((item) => {
      const ou = ousById.get(item.id);
      const children = item.children ? refresh(item.children) : item.children;
      const details = ou ? getTreeItemDetails(ou) : undefined;
      const sameDetails =
        !details ||
        (item.label === details.label &&
          item.handle === details.handle &&
          item.description === details.description &&
          item.logoUrl === details.logoUrl &&
          item.isReadOnly === details.isReadOnly);

      if (sameDetails && children === item.children) {
        return item;
      }

      changed = true;
      return {...item, ...details, children};
    });

    return changed ? next : list;
  };

  return refresh(items);
}
