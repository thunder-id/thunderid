// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useQuery} from '@tanstack/react-query';
import {useThunderID} from '@thunderid/react';

/** The organization the signed-in user is working in. */
export interface CurrentOrganization {
  /** Stable identifier: the organization unit the console's token is issued in. */
  id: string;
  /** Display name, falling back to the handle, else the identifier, when the token carries none. */
  name: string;
  /**
   * The name the organization is known by in URLs and storage: the token's handle, or, when it carries none, one
   * made from the display name, else the identifier.
   */
  handle: string;
}

/** Claim carrying the organization unit's identifier. */
const ORGANIZATION_ID_CLAIM = 'ouId';

/** Claim carrying the organization unit's display name. */
const ORGANIZATION_NAME_CLAIM = 'ouName';

/** Claim carrying the organization unit's handle. */
const ORGANIZATION_HANDLE_CLAIM = 'ouHandle';

type Claims = Record<string, unknown>;

function decodeJwtPayload(token: string): Claims | undefined {
  const payload = token.split('.')[1];
  if (!payload) {
    return undefined;
  }

  try {
    const base64 = payload.replace(/-/g, '+').replace(/_/g, '/');
    const json = decodeURIComponent(
      atob(base64.padEnd(base64.length + ((4 - (base64.length % 4)) % 4), '='))
        .split('')
        .map((c) => `%${c.charCodeAt(0).toString(16).padStart(2, '0')}`)
        .join(''),
    );

    return JSON.parse(json) as Claims;
  } catch {
    return undefined;
  }
}

function readString(claims: Claims | undefined, name: string): string | undefined {
  const value = claims?.[name];

  return typeof value === 'string' && value.trim() !== '' ? value.trim() : undefined;
}

/** A URL-safe handle made from a name: lower case, with runs of anything else than letters and digits as one dash. */
export function toHandle(name: string): string {
  return name
    .normalize('NFKD')
    .replace(/[̀-ͯ]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '');
}

/** Resolves an organization from a token's claims, or undefined when the token names none. */
export function resolveOrganization(claims: Claims | undefined): CurrentOrganization | undefined {
  const id = readString(claims, ORGANIZATION_ID_CLAIM);
  const name = readString(claims, ORGANIZATION_NAME_CLAIM);
  const handle = readString(claims, ORGANIZATION_HANDLE_CLAIM);

  if (!id && !name && !handle) {
    return undefined;
  }

  const resolvedId = id ?? handle ?? name!;
  return {
    id: resolvedId,
    name: name ?? handle ?? resolvedId,
    handle: handle ?? ((name ? toHandle(name) : '') || toHandle(resolvedId) || resolvedId),
  };
}

/**
 * Returns the organization the console is working in, read from the signed-in user's tokens, or undefined when they
 * name none. The ID token is checked first; the access token is decoded as a fallback.
 */
export default function useCurrentOrganization(): CurrentOrganization | undefined {
  const {getDecodedIdToken, getAccessToken, isSignedIn} = useThunderID();

  const {data} = useQuery<CurrentOrganization | null>({
    queryKey: ['current-organization'],
    // Read once signed in: an answer from before then names no organization, and would be kept for good.
    enabled: isSignedIn,
    staleTime: Infinity,
    retry: false,
    queryFn: async (): Promise<CurrentOrganization | null> => {
      const fromIdToken = resolveOrganization(
        (await getDecodedIdToken?.().catch(() => undefined)) as Claims | undefined,
      );
      if (fromIdToken) {
        return fromIdToken;
      }

      const accessToken = await getAccessToken?.().catch(() => undefined);

      return (accessToken ? resolveOrganization(decodeJwtPayload(accessToken)) : undefined) ?? null;
    },
  });

  return data ?? undefined;
}
