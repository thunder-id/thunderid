// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import useProjectScope from './useProjectScope';
import type {ManagedType} from '../../models/managed-types';

/**
 * React hook for the project a resource of the given type is listed and created in: the selected project when it
 * manages the type, or none when it does not, so the resource stays at the organization level. A project whose
 * managed types are not known is taken to manage every type.
 *
 * @param resourceType - The resource type, such as `ManagedTypes.FLOW` or `ManagedTypes.APP`
 * @returns The ID of the project to scope requests to, or undefined to work at the organization level
 *
 * @public
 */
export default function useManagedProjectId(resourceType: ManagedType): string | undefined {
  const {projectId, managedTypes} = useProjectScope();
  if (!projectId) return undefined;
  return !managedTypes || managedTypes.includes(resourceType) ? projectId : undefined;
}
