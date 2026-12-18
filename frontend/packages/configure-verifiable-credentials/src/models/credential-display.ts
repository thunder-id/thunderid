// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import type {CredentialDisplay, LocalizedDisplay, VerifiableCredential} from './vc';

/** Limits on wallet display values, kept in step with the server-side validation. */
export const DISPLAY_LIMITS = {
  name: 256,
  description: 1024,
  uri: 2048,
  localizations: 64,
} as const;

const LOCALE_PATTERN = /^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$/;
const HEX_COLOR_PATTERN = /^#([0-9A-Fa-f]{3}|[0-9A-Fa-f]{4}|[0-9A-Fa-f]{6}|[0-9A-Fa-f]{8})$/;

let rowCounter = 0;

/** nextRowId returns a stable local id for an editor row. */
export function nextRowId(prefix: string): string {
  rowCounter += 1;
  return `${prefix}-${rowCounter}`;
}

/** isWellFormedLocale reports whether value is a well-formed BCP 47 language tag, e.g. en-US or fr. */
export function isWellFormedLocale(value: string): boolean {
  return LOCALE_PATTERN.test(value);
}

/** isHttpsUrl reports whether value is an absolute https URL. */
export function isHttpsUrl(value: string): boolean {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' && url.hostname !== '';
  } catch {
    return false;
  }
}

/** isHexColor reports whether value is a CSS hex colour: #RGB, #RGBA, #RRGGBB or #RRGGBBAA. */
export function isHexColor(value: string): boolean {
  return HEX_COLOR_PATTERN.test(value);
}

/** An editable translation of the credential's name and description into one further language. */
export interface LocalizationRow {
  id: string;
  locale: string;
  name: string;
  description: string;
}

/** The wallet display as edited in the form. */
export interface DisplayFormState {
  locale: string;
  logoUri: string;
  logoAltText: string;
  backgroundColor: string;
  textColor: string;
  backgroundImageUri: string;
  localizations: LocalizationRow[];
}

/** emptyLocalizationRow returns a fresh, blank translation row. */
export function emptyLocalizationRow(): LocalizationRow {
  return {id: nextRowId('localization'), locale: '', name: '', description: ''};
}

/** credentialToDisplayState builds the form state from a credential's display. */
export function credentialToDisplayState(credential?: VerifiableCredential): DisplayFormState {
  const display = credential?.display;
  return {
    locale: display?.locale ?? '',
    logoUri: display?.logoUri ?? '',
    logoAltText: display?.logoAltText ?? '',
    backgroundColor: display?.backgroundColor ?? '',
    textColor: display?.textColor ?? '',
    backgroundImageUri: display?.backgroundImageUri ?? '',
    localizations: (display?.localizations ?? []).map(
      (l: LocalizedDisplay): LocalizationRow => ({
        id: nextRowId('localization'),
        locale: l.locale,
        name: l.name,
        description: l.description ?? '',
      }),
    ),
  };
}

/** isBlankLocalization reports whether a translation row has nothing typed in it. */
function isBlankLocalization(row: LocalizationRow): boolean {
  return row.locale.trim() === '' && row.name.trim() === '' && row.description.trim() === '';
}

/**
 * displayStateToRequest maps the form state to the API display, dropping blank translation rows. Returns undefined
 * when no field is set.
 */
export function displayStateToRequest(state: DisplayFormState): CredentialDisplay | undefined {
  const localizations = state.localizations
    .filter((row: LocalizationRow): boolean => !isBlankLocalization(row))
    .map(
      (row: LocalizationRow): LocalizedDisplay => ({
        locale: row.locale.trim(),
        name: row.name.trim(),
        description: row.description.trim() || undefined,
      }),
    );
  const display: CredentialDisplay = {
    locale: state.locale.trim() || undefined,
    logoUri: state.logoUri.trim() || undefined,
    logoAltText: state.logoAltText.trim() || undefined,
    backgroundColor: state.backgroundColor.trim() || undefined,
    textColor: state.textColor.trim() || undefined,
    backgroundImageUri: state.backgroundImageUri.trim() || undefined,
    localizations: localizations.length > 0 ? localizations : undefined,
  };
  const hasValue = Object.values(display).some((v: unknown): boolean => v !== undefined);
  return hasValue ? display : undefined;
}

/** The reason a display value is invalid. */
export type DisplayError =
  | 'invalidLocale'
  | 'duplicateLocale'
  | 'defaultLocale'
  | 'nameRequired'
  | 'localeRequired'
  | 'tooLong'
  | 'invalidUrl'
  | 'invalidColor'
  | 'tooMany';

/** Invalid display values: single fields by field name, translation rows by row id and field. */
export interface DisplayErrors {
  fields: Partial<
    Record<
      'locale' | 'logoUri' | 'logoAltText' | 'backgroundColor' | 'textColor' | 'backgroundImageUri' | 'localizations',
      DisplayError
    >
  >;
  localizations: Record<string, Partial<Record<'locale' | 'name' | 'description', DisplayError>>>;
}

/** hasDisplayErrors reports whether findDisplayErrors found anything to fix. */
export function hasDisplayErrors(errors: DisplayErrors): boolean {
  return Object.keys(errors.fields).length > 0 || Object.keys(errors.localizations).length > 0;
}

/** uriError returns why an optional image URI is invalid, if it is. */
function uriError(value: string): DisplayError | undefined {
  if (value === '') {
    return undefined;
  }
  if (value.length > DISPLAY_LIMITS.uri) {
    return 'tooLong';
  }
  return isHttpsUrl(value) ? undefined : 'invalidUrl';
}

/** colorError returns why an optional colour is invalid, if it is. */
function colorError(value: string): DisplayError | undefined {
  return value === '' || isHexColor(value) ? undefined : 'invalidColor';
}

/**
 * findDisplayErrors checks the wallet display the way the server does: image URIs are absolute https URLs, colours
 * are hex, locales are well-formed BCP 47 tags, and each translation has a name and a locale that differs from the
 * default locale and from the other translations (compared case-insensitively). Blank translation rows are ignored,
 * since they are dropped before the request is built.
 */
export function findDisplayErrors(state: DisplayFormState): DisplayErrors {
  const errors: DisplayErrors = {fields: {}, localizations: {}};
  const locale = state.locale.trim();
  if (locale !== '' && !isWellFormedLocale(locale)) {
    errors.fields.locale = 'invalidLocale';
  }
  const logoUri = uriError(state.logoUri.trim());
  if (logoUri) errors.fields.logoUri = logoUri;
  const backgroundImageUri = uriError(state.backgroundImageUri.trim());
  if (backgroundImageUri) errors.fields.backgroundImageUri = backgroundImageUri;
  if (state.logoAltText.trim().length > DISPLAY_LIMITS.name) {
    errors.fields.logoAltText = 'tooLong';
  }
  const backgroundColor = colorError(state.backgroundColor.trim());
  if (backgroundColor) errors.fields.backgroundColor = backgroundColor;
  const textColor = colorError(state.textColor.trim());
  if (textColor) errors.fields.textColor = textColor;

  const rows = state.localizations.filter((row: LocalizationRow): boolean => !isBlankLocalization(row));
  if (rows.length > DISPLAY_LIMITS.localizations) {
    errors.fields.localizations = 'tooMany';
  }
  const seen = new Set<string>();
  if (locale !== '') {
    seen.add(locale.toLowerCase());
  }
  rows.forEach((row: LocalizationRow): void => {
    const rowErrors: Partial<Record<'locale' | 'name' | 'description', DisplayError>> = {};
    const rowLocale = row.locale.trim();
    const key = rowLocale.toLowerCase();
    if (rowLocale === '') {
      rowErrors.locale = 'localeRequired';
    } else if (!isWellFormedLocale(rowLocale)) {
      rowErrors.locale = 'invalidLocale';
    } else if (locale !== '' && key === locale.toLowerCase()) {
      rowErrors.locale = 'defaultLocale';
    } else if (seen.has(key)) {
      rowErrors.locale = 'duplicateLocale';
    }
    if (rowLocale !== '') {
      seen.add(key);
    }
    const name = row.name.trim();
    if (name === '') {
      rowErrors.name = 'nameRequired';
    } else if (name.length > DISPLAY_LIMITS.name) {
      rowErrors.name = 'tooLong';
    }
    if (row.description.trim().length > DISPLAY_LIMITS.description) {
      rowErrors.description = 'tooLong';
    }
    if (Object.keys(rowErrors).length > 0) {
      errors.localizations[row.id] = rowErrors;
    }
  });
  return errors;
}

/** A translate function, as returned by useTranslation. */
type Translate = (key: string, defaultValue: string, options?: Record<string, unknown>) => string;

/** displayErrorText returns the message explaining a display error, or undefined when there is none. */
export function displayErrorText(t: Translate, error: DisplayError | undefined): string | undefined {
  switch (error) {
    case 'invalidLocale':
      return t('display.errors.invalidLocale', 'Use a BCP 47 language tag, for example en-US or fr.');
    case 'duplicateLocale':
      return t('display.errors.duplicateLocale', 'This language is already listed.');
    case 'defaultLocale':
      return t('display.errors.defaultLocale', 'This is the default locale. Translate into another language.');
    case 'localeRequired':
      return t('display.errors.localeRequired', 'Enter the language of this translation.');
    case 'nameRequired':
      return t('display.errors.nameRequired', 'Enter the translated name.');
    case 'tooLong':
      return t('display.errors.tooLong', 'This value is too long.');
    case 'invalidUrl':
      return t('display.errors.invalidUrl', 'Use an absolute https URL.');
    case 'invalidColor':
      return t('display.errors.invalidColor', 'Use a hex color, for example #12107C.');
    case 'tooMany':
      return t('display.errors.tooMany', 'Up to {{max}} translations are allowed.', {
        max: DISPLAY_LIMITS.localizations,
      });
    default:
      return undefined;
  }
}
