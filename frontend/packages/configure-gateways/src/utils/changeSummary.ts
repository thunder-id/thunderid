// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {humanize} from './groupByResource';
import type {Change, LineOp} from '../models/deploy';

/** The resource types a project holds; every other type is shared by the whole organization. */
const PROJECT_TYPES: readonly string[] = ['application', 'agent'];

/** Whether a change is to a resource the whole organization shares, rather than one a project holds. */
export const isShared = (change: Change): boolean => !PROJECT_TYPES.includes(change.resourceType);

/** How many fields a summary names before it stops. */
const NAMED = 3;

// A changed line that sets a key, as `  redirectUris:` or `- clientId: x`.
const KEY = /^\s*(?:-\s+)?([A-Za-z_]\w*)\s*:(?:\s|$)/;

/**
 * The fields an updated resource's change touches, spelled out, the first few of them: what the row says
 * changed. Empty when no changed line names a field.
 */
export function changedFields(lines: LineOp[] | undefined): string[] {
  const fields: string[] = [];
  (lines ?? [])
    .filter((line: LineOp) => line.kind !== ' ')
    .forEach((line: LineOp) => {
      const key = KEY.exec(line.text)?.[1];
      if (key && !fields.includes(key)) fields.push(key);
    });
  return fields.slice(0, NAMED).map(humanize);
}

/**
 * Whether a project's deploy always carries a change: the project's own, and what they need that the
 * target lacks or refused.
 */
export const carriedWithProject = (change: Change): boolean =>
  change.section === 'project' || (change.section === 'needed' && change.required === true);

/** Whether a change is a shared resource the target does not hold at all. */
export const sharedMissing = (change: Change): boolean => change.section === 'shared' && change.change === 'added';

/**
 * Whether a project's deploy carries a shared change unless it is left out: a shared resource the target
 * does not hold at all, or one the project's applications rely on without naming it. One an earlier deploy
 * held back stays out until it is ticked, since sending it stops holding it back.
 */
export const sharedByDefault = (change: Change): boolean =>
  change.heldBack !== true && (sharedMissing(change) || (change.section === 'shared' && change.carried === true));

/** Whether a change is something a project's resources need that the target lacks or refused. */
export const projectNeeds = (change: Change): boolean => change.section === 'needed' && change.required === true;

/**
 * Whether a change writes a resource the target does not hold, or holds refused, outside another project:
 * a selected change that needs it cannot be deployed without it.
 */
export const targetLacks = (change: Change): boolean =>
  change.section !== 'other' && (change.change === 'added' || (change.change === 'updated' && change.failed === true));
