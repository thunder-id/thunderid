// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery} from '@tanstack/react-query';
import {getOrganizationUnit, useManagementRequestConfig, useUser, type OrganizationUnit} from '@thunderid/react';

/** The organization the signed-in user is working in. */
export interface CurrentOrganization {
  /** Stable identifier: the organization unit the console's token is issued in. */
  id: string;
  /** Display name, falling back to the handle, else the identifier, when none is known. */
  name: string;
  /**
   * The name the organization is known by in URLs and storage, or empty when it is not known. Never made up from the
   * name or the identifier, as other consoles read it from the shared storage key and must find the real handle.
   */
  handle: string;
}

/** The organization, and whether it is still being looked up. */
export interface CurrentOrganizationState {
  /** The organization, or undefined while it is looked up or when the profile names none. */
  organization: CurrentOrganization | undefined;
  /** The organization unit is being looked up; until it is, the organization is not known either way. */
  isLoading: boolean;
}

/** A claim's value when it is a non-blank string. */
const text = (value: unknown): string | undefined =>
  typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined;

/**
 * Returns the organization the console is working in, from the signed-in user's profile, or undefined when it names
 * none. A profile with the organization unit's ID but not its handle looks the organization unit up, as the admin
 * console does; while that loads `isLoading` is true, and if it fails the handle is left empty.
 */
export default function useCurrentOrganization(): CurrentOrganizationState {
  const {flattenedProfile} = useUser();
  const config = useManagementRequestConfig('organizationUnits');
  const profile = (flattenedProfile ?? {}) as {ouHandle?: unknown; ouId?: unknown; ouName?: unknown};
  const id = text(profile.ouId);
  const name = text(profile.ouName);
  const handle = text(profile.ouHandle);

  const {data: unit, isLoading} = useQuery<OrganizationUnit>({
    enabled: Boolean(id) && !handle,
    // Runs only with an ID, as `enabled` says.
    queryFn: (): Promise<OrganizationUnit> => getOrganizationUnit({...config, ouId: id ?? ''}),
    // Shared with the admin console's lookup of the same organization unit.
    queryKey: ['organization-unit', id],
    staleTime: Infinity,
    retry: false,
  });

  if (isLoading) {
    return {organization: undefined, isLoading: true};
  }
  if (!id && !handle) {
    return {organization: undefined, isLoading: false};
  }

  const resolvedHandle = handle ?? text(unit?.handle) ?? '';
  const resolvedId = id ?? resolvedHandle;
  return {
    organization: {
      id: resolvedId,
      name: name ?? text(unit?.name) ?? (resolvedHandle || resolvedId),
      handle: resolvedHandle,
    },
    isLoading: false,
  };
}
