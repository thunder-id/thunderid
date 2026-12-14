// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {ManagedType} from './managed-types';

/**
 * A project, as the project API lists it.
 *
 * @public
 */
export interface Project {
  id: string;
  handle: string;
  displayName: string;
  description?: string;
  /** The resource types the project manages. Every other type stays at the organization level. */
  managedTypes: ManagedType[];
  createdAt: string;
}

/**
 * A page of projects, oldest first.
 *
 * @public
 */
export interface ProjectListResponse {
  totalResults: number;
  startIndex: number;
  count: number;
  projects: Project[];
}

/**
 * The handle of the default project, such as the one a hosting platform creates when it sets up a deployment.
 * The console does not change the resource types it manages.
 *
 * @public
 */
export const DEFAULT_PROJECT_HANDLE = 'default';

/**
 * Whether the project is the default project.
 *
 * @public
 */
export function isDefaultProject(project: Pick<Project, 'handle'>): boolean {
  return project.handle === DEFAULT_PROJECT_HANDLE;
}
