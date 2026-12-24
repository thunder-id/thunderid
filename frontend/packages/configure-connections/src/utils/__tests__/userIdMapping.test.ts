// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {describe, expect, it} from 'vitest';
import {toUserIdMapping, validateUserIdMapping} from '../userIdMapping';

const mapped = (externalAttribute: string, localAttribute: string) => [
  {userType: 'Person', attributes: [{externalAttribute, localAttribute}]},
];

describe('validateUserIdMapping', () => {
  it('accepts an unset mapping', () => {
    expect(validateUserIdMapping(undefined)).toEqual({});
  });

  it.each(['', '  '])('requires an external attribute, given %j', (externalAttribute) => {
    expect(validateUserIdMapping({externalAttribute})).toEqual({externalAttribute: 'required'});
  });

  it.each([
    ['mail', 'oid', 'oid'],
    ['mail', 'employee', 'employee.id'],
  ])('refuses an attribute another mapping writes to: %s onto %s', (external, local, attribute) => {
    expect(validateUserIdMapping({externalAttribute: attribute}, mapped(external, local))).toEqual({
      externalAttribute: 'overwritten',
    });
  });

  it.each([
    ['sub', 'mail', 'sub'],
    ['oid', 'oid', 'oid'],
    ['oid', 'oid', 'employeeId'],
    ['employeeId', 'mail', 'employee'],
  ])('accepts %s while %s is mapped onto %s', (attribute, external, local) => {
    expect(validateUserIdMapping({externalAttribute: attribute}, mapped(external, local))).toEqual({});
  });

  it.each(['iss', ' aud '])('refuses the token attribute %j', (externalAttribute) => {
    expect(validateUserIdMapping({externalAttribute})).toEqual({externalAttribute: 'metadata'});
  });

  it.each(['a'.repeat(36), 'has space', 'a/b', 'é'])('refuses the prefix %j', (prefix) => {
    expect(validateUserIdMapping({externalAttribute: 'sub', prefix})).toEqual({prefix: 'invalid'});
  });

  it.each(['a'.repeat(35), 'acme-', 'a_b.c:d@e|'])('accepts the prefix %j', (prefix) => {
    expect(validateUserIdMapping({externalAttribute: 'sub', prefix})).toEqual({});
  });
});

describe('toUserIdMapping', () => {
  it('trims the attribute and drops an empty prefix', () => {
    expect(toUserIdMapping({externalAttribute: ' oid ', prefix: ''})).toEqual({externalAttribute: 'oid'});
  });

  it('keeps the prefix as entered', () => {
    expect(toUserIdMapping({externalAttribute: 'sub', prefix: 'acme-'})).toEqual({
      externalAttribute: 'sub',
      prefix: 'acme-',
    });
  });

  it('keeps an unset mapping unset', () => {
    expect(toUserIdMapping(undefined)).toBeUndefined();
  });
});
