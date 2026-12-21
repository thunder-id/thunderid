// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {isRecordLocked, useCapabilitiesContext, type AccessibleRecord} from '@thunderid/contexts';

/**
 * What the signed-in admin may do with one record's sharing policies.
 *
 * @public
 */
export interface SharingAccess {
  /** The admin may read the record's sharing policies, so its organization access can be shown. */
  canView: boolean;
  /**
   * The record's organization access can't be changed here: the server locks the record, it is shared in, or the
   * admin may not manage its sharing policies.
   */
  readOnly: boolean;
}

/**
 * Decides whether the signed-in admin may read and change the sharing policies of a record of `resource` (`app`,
 * `flow`, ...), from the `sharing:*` actions the capabilities report on the resource.
 *
 * @public
 */
export default function useSharingAccess(resource: string, record: AccessibleRecord | null | undefined): SharingAccess {
  const {can} = useCapabilitiesContext();
  const canView = can(resource, 'sharing:view');
  const canManage = can(resource, 'sharing:manage');

  return {canView, readOnly: isRecordLocked(record) || !canManage};
}
