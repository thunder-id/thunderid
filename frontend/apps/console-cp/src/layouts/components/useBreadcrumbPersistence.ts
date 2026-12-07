// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {readHeaderBreadcrumbsState, writeHeaderBreadcrumbsState, type HeaderBreadcrumbsValue} from '@wso2/oxygen-ui';
import {useEffect} from 'react';
import type {CurrentOrganization} from './useCurrentOrganization';
import type {BreadcrumbLevel} from './useProjectLevel';

/**
 * Keeps the breadcrumb's selection in the browser's storage, under the key every app using Oxygen UI's
 * HeaderBreadcrumbs shares, so the other consoles on this origin can start where the user is. The organization is kept
 * by its handle, and the project by its handle, the id its level selects it by.
 *
 * The token and the URL stay the source of truth: storage only follows them. This console never reads it back, so it
 * opens wherever its URL says, and on the organization's home rather than in the project last worked in. Outside a
 * project, the project last worked in stays stored for the other consoles, as long as it is in the same organization
 * and still exists.
 */
export default function useBreadcrumbPersistence(
  organization: CurrentOrganization | undefined,
  organizationLoading: boolean,
  project: BreadcrumbLevel | null,
): void {
  const organizationHandle = organization?.handle;
  // Read, and read successfully: a failed read has no projects to check the stored one against.
  const projectReady = project !== null && !project.level.loading && !project.level.error;
  const projectId = project?.level.selectedId ?? undefined;
  const items = project?.level.items;

  useEffect(() => {
    // Nothing is written until the projects are read, so a reload does not drop the stored project in passing.
    // Nor while the organization is looked up: a write then would store no organization, and keep another
    // organization's project as if it were this one's.
    if (!projectReady || organizationLoading) {
      return;
    }
    const value: HeaderBreadcrumbsValue = {};
    if (organizationHandle) value.organization = organizationHandle;
    if (projectId) {
      value.project = projectId;
    } else {
      // Outside a project, keep the one last worked in. A selection kept without an organization, or in a console whose
      // token names none, is checked against the list.
      const stored = readHeaderBreadcrumbsState()?.value;
      const sameOrganization =
        !stored?.organization || !organizationHandle || stored.organization === organizationHandle;
      if (sameOrganization && stored?.project && items?.some((item) => item.id === stored.project)) {
        value.project = stored.project;
      }
    }
    writeHeaderBreadcrumbsState(value);
  }, [organizationHandle, organizationLoading, projectId, projectReady, items]);
}
