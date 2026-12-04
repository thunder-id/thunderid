// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import {resolveOrganization, toHandle} from '../useCurrentOrganization';

describe('resolveOrganization', () => {
  it("takes the organization unit's id, name and handle from the token", () => {
    expect(resolveOrganization({ouId: 'ou-1', ouName: 'Acme Corp', ouHandle: 'acme'})).toEqual({
      id: 'ou-1',
      name: 'Acme Corp',
      handle: 'acme',
    });
  });

  it('makes a handle from the display name when the token carries none', () => {
    expect(resolveOrganization({ouId: 'ou-1', ouName: 'Acme Corp'})).toEqual({
      id: 'ou-1',
      name: 'Acme Corp',
      handle: 'acme-corp',
    });
  });

  it('shows the handle, not the id, when the token carries no display name', () => {
    expect(resolveOrganization({ouId: '0198a1b2-c3d4', ouHandle: 'acme'})).toEqual({
      id: '0198a1b2-c3d4',
      name: 'acme',
      handle: 'acme',
    });
  });

  it('falls back to the display name for the id when the token carries no id', () => {
    expect(resolveOrganization({ouName: 'Acme Corp'})).toEqual({
      id: 'Acme Corp',
      name: 'Acme Corp',
      handle: 'acme-corp',
    });
  });

  it('names no organization when the token carries none of the claims', () => {
    expect(resolveOrganization({sub: 'user-1'})).toBeUndefined();
    expect(resolveOrganization(undefined)).toBeUndefined();
  });

  it('ignores blank claims', () => {
    expect(resolveOrganization({ouId: ' ', ouName: '', ouHandle: '  '})).toBeUndefined();
  });
});

describe('toHandle', () => {
  it('lower-cases the name and joins its words with dashes', () => {
    expect(toHandle('  Acme  Corp, Inc. ')).toBe('acme-corp-inc');
  });

  it('drops accents', () => {
    expect(toHandle('Café Société')).toBe('cafe-societe');
  });
});
