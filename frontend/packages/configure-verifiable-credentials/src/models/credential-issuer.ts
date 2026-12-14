// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/** A credential issuer connection, as GET /connections lists it. */
export interface CredentialIssuer {
  id: string;
  name: string;
  ouId?: string;
}

/** The most credential issuers a presentation definition can trust. */
export const MAX_TRUSTED_ISSUERS = 10;

/**
 * Error codes a save returns for the issuers of a presentation definition: duplicate, too many, none, unknown,
 * not visible to the definition's organization unit, mixed subject claims, and two for one credential issuer.
 */
export const ISSUER_ERROR_CODES: readonly string[] = [
  'VP-2012',
  'VP-2015',
  'VP-2016',
  'VP-2027',
  'VP-2024',
  'VP-2025',
  'VP-2026',
];

/** Whether a failed save was refused over the definition's trusted issuers. */
export function isIssuerError(error: Error | null | undefined): boolean {
  const code: string | undefined = (error as {response?: {data?: {code?: string}}} | null | undefined)?.response?.data
    ?.code;
  return code !== undefined && ISSUER_ERROR_CODES.includes(code);
}
