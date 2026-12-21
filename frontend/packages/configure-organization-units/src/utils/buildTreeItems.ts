// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import getTreeItemDetails from './getTreeItemDetails';
import OrganizationUnitTreeConstants from '../constants/organization-unit-tree-constants';
import type {OrganizationUnit} from '../models/organization-unit';
import type {OrganizationUnitTreeItem} from '../models/organization-unit-tree';

export default function buildTreeItems(ous: OrganizationUnit[]): OrganizationUnitTreeItem[] {
  return ous.map((ou) => ({
    id: ou.id,
    ...getTreeItemDetails(ou),
    children: [
      {
        id: `${ou.id}${OrganizationUnitTreeConstants.PLACEHOLDER_SUFFIX}`,
        label: '',
        handle: '',
        isPlaceholder: true,
      },
    ],
  }));
}
