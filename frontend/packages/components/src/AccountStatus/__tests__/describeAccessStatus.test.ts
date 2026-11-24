// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import enUS from '@thunderid/i18n/locales/en-US';
import type {AccessStatusReport, SuspensionAppliedBy} from '@thunderid/types';
import {describe, expect, it} from 'vitest';
import describeAccessStatus from '../describeAccessStatus';
import type {LifecycleCategory} from '../lifecycleAction';

const common = (enUS as unknown as {common: Record<string, string>}).common;

/**
 * Translates from the en-US catalog, recording each key with its fallback.
 */
function catalogT(): {t: (key: string, fallback: string, values?: Record<string, string>) => string; keys: string[]} {
  const keys: string[] = [];
  const t = (key: string, fallback: string, values?: Record<string, string>): string => {
    keys.push(key);
    const name = key.replace(/^common:/, '');
    // A key missing from the catalog falls back; one present must match its fallback.
    if (common[name] !== undefined) {
      expect(fallback).toBe(common[name]);
    }
    return (common[name] ?? fallback).replace(/{{(\w+)}}/g, (match, variable: string) => values?.[variable] ?? match);
  };
  return {keys, t};
}

const EXPIRES_AT = '2026-10-25T10:00:00Z';
const EXPIRES_AT_TEXT = new Date(EXPIRES_AT).toLocaleString();

const describe_ = (status: AccessStatusReport | undefined, category: LifecycleCategory = 'user') => {
  const {keys, t} = catalogT();
  return {description: describeAccessStatus(status, category, t), keys};
};

describe('describeAccessStatus', () => {
  it('reads an absent status as active', () => {
    expect(describe_(undefined).description).toEqual({
      hint: 'This account can sign in normally.',
      label: 'Active',
      title: 'Active',
      value: 'ACTIVE',
    });
  });

  it('returns null for a status this build does not know', () => {
    expect(describe_({value: 'DEACTIVATED' as never}).description).toBeNull();
  });

  it.each<[LifecycleCategory, string]>([
    ['user', 'The account is suspended and cannot sign in until an administrator unsuspends it.'],
    ['agent', 'The agent is suspended and cannot authenticate until an administrator unsuspends it.'],
    ['application', 'The application is suspended and cannot authenticate until an administrator unsuspends it.'],
  ])('keys the suspended hint by category for %s', (category, hint) => {
    const {description, keys} = describe_({value: 'SUSPENDED'}, category);

    expect(description?.hint).toBe(hint);
    expect(keys).toContain(`common:accountStatus.suspended.hint.${category}`);
  });

  it.each<[SuspensionAppliedBy[], string]>([
    [
      ['owner'],
      'The agent is suspended and cannot authenticate. Its owner suspended it, and only the owner can lift that suspension.',
    ],
    [
      ['cascade'],
      "The agent is suspended and cannot authenticate. Its owner's account is suspended, and the agent stays suspended until that account is unsuspended.",
    ],
    [
      ['organization', 'owner'],
      'The agent is suspended and cannot authenticate until an administrator unsuspends it. Its owner suspended it, and only the owner can lift that suspension.',
    ],
    [['organization'], 'The agent is suspended and cannot authenticate until an administrator unsuspends it.'],
  ])('says who has to lift an agent suspension held by %j', (appliedBy, hint) => {
    expect(describe_({details: {appliedBy}, value: 'SUSPENDED'}, 'agent').description?.hint).toBe(hint);
  });

  it("prefixes the operator's note and omits it when none was recorded", () => {
    expect(describe_({details: {operatorNote: 'Leaked key'}, value: 'SUSPENDED'}).description?.operatorNote).toBe(
      'Operator note: Leaked key',
    );
    expect(describe_({value: 'SUSPENDED'}).description?.operatorNote).toBeUndefined();
  });

  it('says a failed-attempts lock lifts on its own only when it expires', () => {
    const timed = describe_({
      details: {lockedMethods: [{expiresAt: EXPIRES_AT, method: 'account'}], reason: 'FAILED_ATTEMPTS'},
      value: 'LOCKED',
    });
    const held = describe_({
      details: {lockedMethods: [{method: 'account'}], reason: 'FAILED_ATTEMPTS'},
      value: 'LOCKED',
    });

    expect(timed.description?.hint).toMatch(/It unlocks automatically at the time shown below\./);
    expect(held.description?.hint).toBe(
      'The account was locked after too many failed sign-in attempts. It stays locked until the user completes account recovery or an administrator unlocks it.',
    );
    expect(held.keys).toContain('common:accountStatus.locked.hint.failedAttemptsPermanent.user');
  });

  it('says when a timed lock on the whole account ends, and adds no line to a held one', () => {
    const timed = describe_({
      details: {lockedMethods: [{expiresAt: EXPIRES_AT, method: 'account'}], reason: 'FAILED_ATTEMPTS'},
      value: 'LOCKED',
    });
    const held = describe_({
      details: {lockedMethods: [{method: 'account'}], reason: 'SUSPENSION_RELEASE_LOCK'},
      value: 'LOCKED',
    });

    expect(timed.description).toMatchObject({locks: [`Locked until ${EXPIRES_AT_TEXT}`], title: 'Locked'});
    // The hint already says a held lock lasts until recovery or an unlock.
    expect(held.description).toMatchObject({locks: [], title: 'Locked'});
  });

  it('lists each locked sign-in method with when it ends, without calling the account locked', () => {
    const {description, keys} = describe_({
      details: {
        lockedMethods: [{expiresAt: EXPIRES_AT, method: 'credential'}, {method: 'otp'}],
        reason: 'FAILED_ATTEMPTS',
      },
      value: 'LOCKED',
    });

    expect(description).toMatchObject({
      label: 'Locked',
      locks: [
        `Password or other stored credential: locked until ${EXPIRES_AT_TEXT}`,
        'One-time password: locked until released',
      ],
      title: 'Sign-in locked for some methods',
    });
    expect(description?.hint).toMatch(/^Some sign-in methods were locked after too many failed attempts\./);
    expect(description?.hint).not.toMatch(/The account is locked/);
    expect(keys).toEqual(
      expect.arrayContaining([
        'common:accountStatus.locked.hint.someMethods.user',
        'common:accountStatus.locked.title.someMethods.user',
      ]),
    );
  });

  // Wrong authenticator app codes lock the totp method alone, which is named for what the user knows it as.
  it('names an authenticator app lock', () => {
    const {description, keys} = describe_({
      details: {lockedMethods: [{expiresAt: EXPIRES_AT, method: 'totp'}], reason: 'FAILED_ATTEMPTS'},
      value: 'LOCKED',
    });

    expect(description?.locks).toEqual([`Authenticator app: locked until ${EXPIRES_AT_TEXT}`]);
    expect(keys).toContain('common:accountStatus.method.totp');
  });

  it('uses the authentication wording for an agent locked on some methods', () => {
    const {description} = describe_(
      {details: {lockedMethods: [{method: 'credential'}], reason: 'FAILED_ATTEMPTS'}, value: 'LOCKED'},
      'agent',
    );

    expect(description?.title).toBe('Authentication locked for some methods');
    expect(description?.hint).toMatch(/^Some authentication methods were locked/);
  });

  it('names a method this build has no label for by its value', () => {
    const {description} = describe_({
      details: {lockedMethods: [{method: 'newmethod'}], reason: 'FAILED_ATTEMPTS'},
      value: 'LOCKED',
    });

    expect(description?.locks).toEqual(['newmethod: locked until released']);
  });

  it('says a user left locked by an unsuspend needs recovery or an unlock', () => {
    expect(describe_({details: {reason: 'SUSPENSION_RELEASE_LOCK'}, value: 'LOCKED'}).description?.hint).toMatch(
      /^Suspension removed\. The account remains locked/,
    );
  });

  it('says a held failed-attempts lock on an agent lasts until a credential reset or an administrator unlocks it', () => {
    const {description} = describe_(
      {details: {lockedMethods: [{method: 'account'}], reason: 'FAILED_ATTEMPTS'}, value: 'LOCKED'},
      'agent',
    );

    expect(description?.hint).toBe(
      'The agent was locked after too many failed authentication attempts. It stays locked until its owner completes a credential reset or an administrator unlocks it.',
    );
  });

  it.each([
    {lockedMethods: [{method: 'account'}], reason: 'FAILED_ATTEMPTS' as const},
    {lockedMethods: [{method: 'credential'}], reason: 'FAILED_ATTEMPTS' as const},
  ])('names only the unlock for a locked personal agent', (details) => {
    const description = describeAccessStatus({details, value: 'LOCKED'}, 'agent', catalogT().t, true);

    expect(description?.hint).toBe(
      'The agent is locked. A lock with an end time ends on its own, and an administrator can unlock the agent at any time.',
    );
  });

  it('uses the authentication wording for a locked agent', () => {
    const {description, keys} = describe_({value: 'LOCKED'}, 'agent');

    expect(description?.hint).toMatch(/^The agent is locked and cannot authenticate/);
    expect(keys).toContain('common:accountStatus.locked.hint.agent');
  });

  // Applications are never locked; should one be reported, it reads as a user's lock.
  it('uses the user wording for a locked application', () => {
    const {description, keys} = describe_({value: 'LOCKED'}, 'application');

    expect(description?.hint).toBe(describe_({value: 'LOCKED'}).description?.hint);
    expect(keys).toContain('common:accountStatus.locked.hint.user');
  });

  it("says when an agent's lifespan ended", () => {
    const {description, keys} = describe_(
      {details: {reason: 'LIFESPAN_ENDED', since: EXPIRES_AT}, value: 'EXPIRED'},
      'agent',
    );

    expect(description?.label).toBe('Expired');
    expect(description?.hint).toBe(
      `The agent's lifespan ended on ${EXPIRES_AT_TEXT}, so it cannot authenticate. Set a later end date to restore access.`,
    );
    expect(keys).toContain('common:accountStatus.expired.hint.agentSince');
  });

  it('describes an expired agent without the end when the read does not carry it', () => {
    const {description} = describe_({value: 'EXPIRED'}, 'agent');

    expect(description?.hint).toMatch(/^The agent's lifespan has ended/);
  });
});
