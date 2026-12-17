// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useCallback} from 'react';
import useGetChildOrganizationUnits from './useGetChildOrganizationUnits';
import useGetOrganizationUnits from './useGetOrganizationUnits';
import type {OrganizationUnit} from '../models/organization-unit';

interface UseHasMultipleOUsResult {
  hasMultipleOUs: boolean;
  isLoading: boolean;
  /** True when a lookup failed, so the answer in `hasMultipleOUs` and `ouList` may be incomplete. */
  isError: boolean;
  /** The failed lookup's error, or null while every lookup succeeds. */
  error: Error | null;
  /** Retries the lookups that failed. */
  refetch: () => void;
  ouList: OrganizationUnit[];
}

/**
 * Tells whether creating a resource needs an organization unit choice.
 *
 * There is a choice when the deployment has more than one organization unit. A resource created in a
 * project can go into any organization unit, so the project's own and other projects' organization units
 * count too. `ouList` holds the first root organization units.
 *
 * @param projectId - The project the resource is created in, if any
 */
export default function useHasMultipleOUs(projectId?: string): UseHasMultipleOUsResult {
  const {
    data: ouData,
    isLoading: isOuLoading,
    isError: isOuError,
    error: ouError,
    refetch: refetchOus,
  } = useGetOrganizationUnits({limit: 2, offset: 0, ...(projectId ? {includeAll: true} : {})});
  const ouList = ouData?.organizationUnits ?? [];
  const rootCount = ouData?.totalResults ?? 0;
  const singleRootId = rootCount === 1 ? ouList[0]?.id : undefined;

  const {
    data: childData,
    isLoading: isChildLoading,
    isError: isChildError,
    error: childError,
    refetch: refetchChildren,
  } = useGetChildOrganizationUnits(singleRootId, {
    limit: 1,
    offset: 0,
  });

  const hasMultipleRoots = rootCount > 1;
  const singleRootHasChildren = rootCount === 1 && (childData?.totalResults ?? 0) > 0;
  // A refetch that fails keeps what was read, so only a lookup with nothing read counts as failed; an open wizard is
  // not sent back to its error for it.
  const isRootLookupFailed = isOuError && !ouData;
  const isChildLookupFailed = Boolean(singleRootId) && isChildError && !childData;
  const refetch = useCallback((): void => {
    if (isRootLookupFailed) void refetchOus();
    if (isChildLookupFailed) void refetchChildren();
  }, [isRootLookupFailed, isChildLookupFailed, refetchOus, refetchChildren]);

  return {
    hasMultipleOUs: hasMultipleRoots || singleRootHasChildren,
    isLoading: isOuLoading || (Boolean(singleRootId) && isChildLoading),
    isError: isRootLookupFailed || isChildLookupFailed,
    error: (isRootLookupFailed ? ouError : null) ?? (isChildLookupFailed ? childError : null),
    refetch,
    ouList,
  };
}
