// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {OrganizationUnit} from '../models/organization-unit';
import type {OrganizationUnitTreeItem} from '../models/organization-unit-tree';

export type OrganizationUnitTreeItemDetails = Pick<
  OrganizationUnitTreeItem,
  'label' | 'handle' | 'description' | 'logoUrl' | 'isReadOnly'
>;

export default function getTreeItemDetails(ou: OrganizationUnit): OrganizationUnitTreeItemDetails {
  return {
    label: ou.name,
    handle: ou.handle,
    description: ou.description,
    logoUrl: ou.logoUrl,
    isReadOnly: ou.isReadOnly,
  };
}
