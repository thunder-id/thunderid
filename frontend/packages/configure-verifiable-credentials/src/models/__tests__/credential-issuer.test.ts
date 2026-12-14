// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import {isIssuerError} from '../credential-issuer';

const failure = (code?: string): Error => Object.assign(new Error('failed'), {response: {data: {code}}});

describe('isIssuerError', () => {
  it.each(['VP-2012', 'VP-2015', 'VP-2016', 'VP-2027', 'VP-2024', 'VP-2025', 'VP-2026'])('recognises %s', (code) => {
    expect(isIssuerError(failure(code))).toBe(true);
  });

  it('leaves every other failure to the page alert', () => {
    expect(isIssuerError(failure('VP-2003'))).toBe(false);
    expect(isIssuerError(failure())).toBe(false);
    expect(isIssuerError(new Error('network'))).toBe(false);
    expect(isIssuerError(null)).toBe(false);
  });
});
