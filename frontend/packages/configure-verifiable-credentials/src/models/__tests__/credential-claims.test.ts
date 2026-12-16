// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, it, expect} from 'vitest';
import {
  claimRowsToRequest,
  credentialToClaimRows,
  findClaimDisplayErrors,
  findClaimNameErrors,
  hasClaimDisplayErrors,
  RESERVED_CLAIM_NAMES,
  type ClaimRow,
} from '../credential-claims';
import {DISPLAY_LIMITS} from '../credential-display';

const row = (id: string, name: string): ClaimRow => ({id, name, displayName: '', translations: []});

describe('findClaimNameErrors', () => {
  it('returns no errors for distinct names', () => {
    const errors = findClaimNameErrors([row('a', 'given_name'), row('b', 'family_name')]);

    expect(errors).toEqual({});
  });

  it('flags only the repeated row, keeping the first occurrence valid', () => {
    const errors = findClaimNameErrors([row('a', 'given_name'), row('b', 'tier'), row('c', 'given_name')]);

    expect(errors).toEqual({c: 'duplicate'});
  });

  it('compares names case-sensitively, since they become JSON keys', () => {
    const errors = findClaimNameErrors([row('a', 'full_name'), row('b', 'Full_Name')]);

    expect(errors).toEqual({});
  });

  it('ignores surrounding whitespace when comparing', () => {
    const errors = findClaimNameErrors([row('a', 'tier'), row('b', '  tier  ')]);

    expect(errors).toEqual({b: 'duplicate'});
  });

  it('ignores blank rows, which are dropped before the request is built', () => {
    const errors = findClaimNameErrors([row('a', ''), row('b', '   ')]);

    expect(errors).toEqual({});
  });

  it.each(RESERVED_CLAIM_NAMES)('flags the reserved name %s', (name: string) => {
    const errors = findClaimNameErrors([row('a', name)]);

    expect(errors).toEqual({a: 'reserved'});
  });

  it('reports a reserved name as reserved rather than duplicate when repeated', () => {
    const errors = findClaimNameErrors([row('a', 'vct'), row('b', 'vct')]);

    expect(errors).toEqual({a: 'reserved', b: 'reserved'});
  });
});

describe('claim translations', () => {
  const claim = (id: string, translations: ClaimRow['translations'], displayName = 'Given name'): ClaimRow => ({
    id,
    name: 'given_name',
    displayName,
    translations,
  });

  it('maps stored translations to rows sorted by locale and back to the request', () => {
    const rows = credentialToClaimRows({
      id: 'vc',
      handle: 'h',
      ouId: 'ou',
      format: 'dc+sd-jwt',
      vct: 'v',
      claims: [
        {name: 'given_name', displayName: 'Given name', localizedDisplayNames: {'fr-FR': 'Prénom', de: 'Vorname'}},
      ],
    });

    expect(rows[0].translations.map((tr) => tr.locale)).toEqual(['de', 'fr-FR']);
    expect(claimRowsToRequest(rows)).toEqual([
      {name: 'given_name', displayName: 'Given name', localizedDisplayNames: {de: 'Vorname', 'fr-FR': 'Prénom'}},
    ]);
  });

  it('drops blank translation rows and omits the map when none remain', () => {
    const rows = [claim('a', [{id: 't1', locale: ' ', name: ''}])];

    expect(claimRowsToRequest(rows)).toEqual([{name: 'given_name', displayName: 'Given name'}]);
    expect(hasClaimDisplayErrors(findClaimDisplayErrors(rows, 'en-US'))).toBe(false);
  });

  it('flags malformed, default, duplicate and incomplete translations', () => {
    const errors = findClaimDisplayErrors(
      [
        claim('a', [
          {id: 't1', locale: 'not a tag', name: 'x'},
          {id: 't2', locale: 'EN-us', name: 'x'},
          {id: 't3', locale: 'fr-FR', name: 'Prénom'},
          {id: 't4', locale: 'fr-fr', name: 'Prénom bis'},
          {id: 't5', locale: '', name: 'orphan'},
          {id: 't6', locale: 'de', name: ' '},
        ]),
      ],
      'en-US',
    );

    expect(errors.translations).toEqual({
      t1: {locale: 'invalidLocale'},
      t2: {locale: 'defaultLocale'},
      t4: {locale: 'duplicateLocale'},
      t5: {locale: 'localeRequired'},
      t6: {name: 'nameRequired'},
    });
  });

  it('flags a display name over the length limit and too many translations', () => {
    const many = Array.from({length: DISPLAY_LIMITS.localizations + 1}, (_v, i) => ({
      id: `t${i}`,
      locale: `x${String.fromCharCode(97 + (i % 26))}-${String(i).padStart(2, '0')}`,
      name: 'n',
    }));
    const errors = findClaimDisplayErrors([claim('a', many, 'x'.repeat(DISPLAY_LIMITS.name + 1))], '');

    expect(errors.displayNames).toEqual({a: 'tooLong'});
    expect(errors.tooMany).toEqual({a: 'tooMany'});
  });

  it('ignores the translations of an unnamed claim, which is dropped from the request', () => {
    const errors = findClaimDisplayErrors(
      [{id: 'a', name: '', displayName: '', translations: [{id: 't', locale: '!', name: ''}]}],
      '',
    );

    expect(hasClaimDisplayErrors(errors)).toBe(false);
  });
});
