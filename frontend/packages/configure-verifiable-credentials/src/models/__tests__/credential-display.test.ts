// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import {
  credentialToDisplayState,
  DISPLAY_LIMITS,
  displayErrorText,
  displayStateToRequest,
  findDisplayErrors,
  hasDisplayErrors,
  isHexColor,
  isHttpsUrl,
  isWellFormedLocale,
  type DisplayFormState,
} from '../credential-display';

const state = (patch: Partial<DisplayFormState> = {}): DisplayFormState => ({
  locale: '',
  logoUri: '',
  logoAltText: '',
  backgroundColor: '',
  textColor: '',
  backgroundImageUri: '',
  localizations: [],
  ...patch,
});

describe('value checks', () => {
  it.each(['en', 'en-US', 'fr-FR', 'zh-Hant-TW', 'es-419', 'gsw'])('accepts the locale %s', (v: string) => {
    expect(isWellFormedLocale(v)).toBe(true);
  });

  it.each(['', 'e', 'english!', 'en_US', 'en-', '-en', 'en-US-'])('rejects the locale %s', (v: string) => {
    expect(isWellFormedLocale(v)).toBe(false);
  });

  it.each(['https://example.com/logo.png', 'https://cdn.example.com:8443/a?b=c'])('accepts the URL %s', (v: string) => {
    expect(isHttpsUrl(v)).toBe(true);
  });

  it.each([
    'http://example.com/logo.png',
    'javascript:alert(1)',
    'data:image/png;base64,AA',
    '/logo.png',
    'example.com',
  ])('rejects the URL %s', (v: string) => {
    expect(isHttpsUrl(v)).toBe(false);
  });

  it.each(['#FFF', '#ffff', '#12107c', '#12107C80'])('accepts the color %s', (v: string) => {
    expect(isHexColor(v)).toBe(true);
  });

  it.each(['red', '12107c', '#12107', 'rgb(0,0,0)', '#GGGGGG', '#12107c;background:url(x)'])(
    'rejects the color %s',
    (v: string) => {
      expect(isHexColor(v)).toBe(false);
    },
  );
});

describe('display state', () => {
  it('round-trips a stored display through the form state', () => {
    const display = {
      locale: 'en-US',
      logoUri: 'https://example.com/logo.png',
      logoAltText: 'Crest',
      backgroundColor: '#12107C',
      textColor: '#FFFFFF',
      backgroundImageUri: 'https://example.com/card.png',
      localizations: [
        {locale: 'fr-FR', name: 'Identité', description: 'Identité nationale'},
        {locale: 'de', name: 'Identität'},
      ],
    };

    const request = displayStateToRequest(
      credentialToDisplayState({id: 'vc', handle: 'h', ouId: 'ou', format: 'dc+sd-jwt', vct: 'v', display}),
    );

    expect(request).toEqual(display);
  });

  it('returns no display when nothing is set and drops blank translation rows', () => {
    expect(displayStateToRequest(state({localizations: [{id: 'l', locale: ' ', name: '', description: ''}]}))).toBe(
      undefined,
    );
  });

  it('trims values before sending them', () => {
    expect(displayStateToRequest(state({locale: ' en-US ', backgroundColor: ' #fff '}))).toEqual({
      locale: 'en-US',
      backgroundColor: '#fff',
    });
  });
});

describe('findDisplayErrors', () => {
  it('returns no errors for a valid display', () => {
    const errors = findDisplayErrors(
      state({
        locale: 'en-US',
        logoUri: 'https://example.com/logo.png',
        backgroundColor: '#12107C',
        localizations: [{id: 'l1', locale: 'fr-FR', name: 'Identité', description: ''}],
      }),
    );

    expect(hasDisplayErrors(errors)).toBe(false);
  });

  it('flags invalid single fields', () => {
    const errors = findDisplayErrors(
      state({
        locale: 'english',
        logoUri: 'http://example.com/logo.png',
        backgroundImageUri: `https://example.com/${'a'.repeat(DISPLAY_LIMITS.uri)}`,
        logoAltText: 'a'.repeat(DISPLAY_LIMITS.name + 1),
        backgroundColor: 'navy',
        textColor: '#12',
      }),
    );

    expect(errors.fields).toEqual({
      locale: 'invalidLocale',
      logoUri: 'invalidUrl',
      backgroundImageUri: 'tooLong',
      logoAltText: 'tooLong',
      backgroundColor: 'invalidColor',
      textColor: 'invalidColor',
    });
  });

  it('flags translation rows that repeat a locale or miss a value', () => {
    const errors = findDisplayErrors(
      state({
        locale: 'en-US',
        localizations: [
          {id: 'l1', locale: 'en-us', name: 'Identity', description: ''},
          {id: 'l2', locale: 'fr-FR', name: 'Identité', description: ''},
          {id: 'l3', locale: 'FR-fr', name: 'Identité bis', description: ''},
          {id: 'l4', locale: '', name: 'Orphan', description: ''},
          {id: 'l5', locale: 'de', name: '', description: 'x'.repeat(DISPLAY_LIMITS.description + 1)},
          {id: 'l6', locale: '', name: '', description: ''},
        ],
      }),
    );

    expect(errors.localizations).toEqual({
      l1: {locale: 'defaultLocale'},
      l3: {locale: 'duplicateLocale'},
      l4: {locale: 'localeRequired'},
      l5: {name: 'nameRequired', description: 'tooLong'},
    });
  });

  it('flags more translations than allowed', () => {
    const localizations = Array.from({length: DISPLAY_LIMITS.localizations + 1}, (_v, i) => ({
      id: `l${i}`,
      locale: `x${String.fromCharCode(97 + (i % 26))}-${String(i).padStart(2, '0')}`,
      name: 'n',
      description: '',
    }));

    expect(findDisplayErrors(state({localizations})).fields.localizations).toBe('tooMany');
  });
});

describe('displayErrorText', () => {
  const t = (_key: string, defaultValue: string, options?: Record<string, unknown>): string =>
    defaultValue.replace('{{max}}', typeof options?.max === 'number' ? String(options.max) : '');

  it('returns undefined without an error and a message for each error', () => {
    expect(displayErrorText(t, undefined)).toBeUndefined();
    expect(displayErrorText(t, 'invalidUrl')).toBe('Use an absolute https URL.');
    expect(displayErrorText(t, 'tooMany')).toBe(`Up to ${DISPLAY_LIMITS.localizations} translations are allowed.`);
  });
});
