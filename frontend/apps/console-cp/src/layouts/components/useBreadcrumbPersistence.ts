// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {writeHeaderBreadcrumbsState, type HeaderBreadcrumbsValue} from '@wso2/oxygen-ui';
import {useEffect} from 'react';
import type {CurrentOrganization} from './useCurrentOrganization';
import type {BreadcrumbLevel} from './useProjectLevel';

/**
 * Keeps the breadcrumb's selection in the browser's storage, under the key every app using Oxygen UI's
 * HeaderBreadcrumbs shares, so the other consoles on this origin can start where the user is. The organization is kept
 * by its handle, and the project by its handle, the id its level selects it by.
 *
 * The token and the URL stay the source of truth: storage only follows them. This console never reads it back, so it
 * opens wherever its URL says, and on the organization's home rather than in the project last worked in.
 */
export default function useBreadcrumbPersistence(
  organization: CurrentOrganization | undefined,
  project: BreadcrumbLevel | null,
): void {
  const organizationHandle = organization?.handle;
  const projectReady = project !== null && !project.level.loading;
  const projectId = project?.level.selectedId ?? undefined;

  useEffect(() => {
    // Nothing is written until the projects are read, so a reload does not drop the stored project in passing.
    if (!projectReady) {
      return;
    }
    const value: HeaderBreadcrumbsValue = {};
    if (organizationHandle) value.organization = organizationHandle;
    if (projectId) value.project = projectId;
    writeHeaderBreadcrumbsState(value);
  }, [organizationHandle, projectId, projectReady]);
}
