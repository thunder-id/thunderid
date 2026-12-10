// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {ManagedType} from './managed-types';

/**
 * The body of a create project request (`POST /projects`).
 *
 * @public
 */
export interface CreateProjectRequest {
  handle: string;
  displayName: string;
  description?: string;
  managedTypes?: ManagedType[];
}

/**
 * The body of an update project request (`PUT /projects/{id}`). Leaving out the managed types keeps them.
 *
 * @public
 */
export interface UpdateProjectRequest {
  displayName: string;
  description?: string;
  managedTypes?: ManagedType[];
}
