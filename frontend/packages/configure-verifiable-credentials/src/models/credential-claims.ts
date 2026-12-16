// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {DISPLAY_LIMITS, isWellFormedLocale, nextRowId, type DisplayError} from './credential-display';
import type {ClaimMapping, VerifiableCredential} from './vc';

/** An editable translation of a claim's display name into one further language. */
export interface ClaimTranslationRow {
  id: string;
  locale: string;
  name: string;
}

/** An editable claim row: the attribute name, its display name and the display name's translations. */
export interface ClaimRow {
  id: string;
  name: string;
  displayName: string;
  translations: ClaimTranslationRow[];
}

/** emptyClaimRow returns a fresh, blank claim row with a stable local id. */
export function emptyClaimRow(): ClaimRow {
  return {id: nextRowId('claim'), name: '', displayName: '', translations: []};
}

/** emptyClaimTranslationRow returns a fresh, blank translation row. */
export function emptyClaimTranslationRow(): ClaimTranslationRow {
  return {id: nextRowId('claim-translation'), locale: '', name: ''};
}

/** credentialToClaimRows builds editor rows from a credential's claims. */
export function credentialToClaimRows(credential?: VerifiableCredential): ClaimRow[] {
  const claims = credential?.claims ?? [];
  if (claims.length === 0) {
    return [emptyClaimRow()];
  }
  return claims.map(
    (c: ClaimMapping): ClaimRow => ({
      id: nextRowId('claim'),
      name: c.name,
      displayName: c.displayName ?? '',
      translations: Object.keys(c.localizedDisplayNames ?? {})
        .sort()
        .map(
          (locale: string): ClaimTranslationRow => ({
            id: nextRowId('claim-translation'),
            locale,
            name: c.localizedDisplayNames?.[locale] ?? '',
          }),
        ),
    }),
  );
}

/**
 * Claim names that cannot be selectively disclosed. iss, nbf, exp, cnf, vct and status must not
 * appear in the Disclosures per SD-JWT VC; _sd, _sd_alg and '...' are structural to SD-JWT itself.
 * sub and iat may be disclosed per the specification, but this issuer always writes both into the
 * credential payload, so disclosing them would collide. Kept in step with the server-side set.
 */
export const RESERVED_CLAIM_NAMES: readonly string[] = [
  'iss',
  'nbf',
  'exp',
  'cnf',
  'vct',
  'status',
  '_sd',
  '_sd_alg',
  '...',
  'sub',
  'iat',
];

/** The reason a claim row's name is invalid, keyed by row id. */
export type ClaimNameError = 'duplicate' | 'reserved';

/**
 * findClaimNameErrors flags rows whose claim name is reserved or repeats an earlier row. Names are
 * compared case-sensitively because they become JSON keys in the issued credential. Blank rows are
 * ignored, since they are dropped before the request is built.
 */
export function findClaimNameErrors(rows: ClaimRow[]): Record<string, ClaimNameError> {
  const errors: Record<string, ClaimNameError> = {};
  const seen = new Set<string>();
  rows.forEach((row: ClaimRow): void => {
    const name = row.name.trim();
    if (name === '') {
      return;
    }
    if (RESERVED_CLAIM_NAMES.includes(name)) {
      errors[row.id] = 'reserved';
      return;
    }
    if (seen.has(name)) {
      errors[row.id] = 'duplicate';
      return;
    }
    seen.add(name);
  });
  return errors;
}

/** isBlankTranslation reports whether a translation row has nothing typed in it. */
function isBlankTranslation(row: ClaimTranslationRow): boolean {
  return row.locale.trim() === '' && row.name.trim() === '';
}

/**
 * claimRowsToRequest maps editor rows to the API claims array, dropping unnamed rows and blank translation rows.
 */
export function claimRowsToRequest(rows: ClaimRow[]): ClaimMapping[] {
  return rows
    .filter((r: ClaimRow): boolean => r.name.trim() !== '')
    .map((r: ClaimRow): ClaimMapping => {
      const translations = r.translations.filter((tr: ClaimTranslationRow): boolean => !isBlankTranslation(tr));
      return {
        name: r.name.trim(),
        displayName: r.displayName.trim() || undefined,
        ...(translations.length > 0
          ? {
              localizedDisplayNames: Object.fromEntries(
                translations.map((tr: ClaimTranslationRow): [string, string] => [tr.locale.trim(), tr.name.trim()]),
              ),
            }
          : {}),
      };
    });
}

/** Invalid claim display values: display names by claim row id, translations by translation row id and field. */
export interface ClaimDisplayErrors {
  displayNames: Record<string, DisplayError>;
  translations: Record<string, Partial<Record<'locale' | 'name', DisplayError>>>;
  /** Claim row ids with more translations than allowed. */
  tooMany: Record<string, DisplayError>;
}

/** hasClaimDisplayErrors reports whether findClaimDisplayErrors found anything to fix. */
export function hasClaimDisplayErrors(errors: ClaimDisplayErrors): boolean {
  return (
    Object.keys(errors.displayNames).length > 0 ||
    Object.keys(errors.translations).length > 0 ||
    Object.keys(errors.tooMany).length > 0
  );
}

/**
 * findClaimDisplayErrors checks claim display names and their translations the way the server does: names fit the
 * length limit, and each translation has a name and a well-formed locale that differs from the credential's default
 * locale and from the claim's other translations (compared case-insensitively). Blank translation rows and unnamed
 * claims are ignored, since they are dropped before the request is built.
 */
export function findClaimDisplayErrors(rows: ClaimRow[], defaultLocale: string): ClaimDisplayErrors {
  const errors: ClaimDisplayErrors = {displayNames: {}, translations: {}, tooMany: {}};
  const fallback = defaultLocale.trim().toLowerCase();
  rows
    .filter((row: ClaimRow): boolean => row.name.trim() !== '')
    .forEach((row: ClaimRow): void => {
      if (row.displayName.trim().length > DISPLAY_LIMITS.name) {
        errors.displayNames[row.id] = 'tooLong';
      }
      const translations = row.translations.filter((tr: ClaimTranslationRow): boolean => !isBlankTranslation(tr));
      if (translations.length > DISPLAY_LIMITS.localizations) {
        errors.tooMany[row.id] = 'tooMany';
      }
      const seen = new Set<string>();
      translations.forEach((tr: ClaimTranslationRow): void => {
        const rowErrors: Partial<Record<'locale' | 'name', DisplayError>> = {};
        const locale = tr.locale.trim();
        const key = locale.toLowerCase();
        if (locale === '') {
          rowErrors.locale = 'localeRequired';
        } else if (!isWellFormedLocale(locale)) {
          rowErrors.locale = 'invalidLocale';
        } else if (fallback !== '' && key === fallback) {
          rowErrors.locale = 'defaultLocale';
        } else if (seen.has(key)) {
          rowErrors.locale = 'duplicateLocale';
        }
        if (locale !== '') {
          seen.add(key);
        }
        const name = tr.name.trim();
        if (name === '') {
          rowErrors.name = 'nameRequired';
        } else if (name.length > DISPLAY_LIMITS.name) {
          rowErrors.name = 'tooLong';
        }
        if (Object.keys(rowErrors).length > 0) {
          errors.translations[tr.id] = rowErrors;
        }
      });
    });
  return errors;
}
