// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {projectNeeds, targetLacks} from './changeSummary';
import type {Change} from '../models/deploy';

/** A change is sent when it writes its resource: a removal or an unchanged resource needs nothing sent. */
const sends = (change: Change): boolean => change.change === 'added' || change.change === 'updated';

/**
 * What a selection brings along: each resource a selected change needs that the target lacks or holds
 * differently, through what those need in turn, as the control plane widens a selection deployed with
 * dependencies. Returns the keys brought along, each with the selected key that first needed it.
 */
export function withNeeded(selected: ReadonlySet<string>, changes: Change[]): Map<string, string> {
  const byKey = new Map(changes.map((change: Change): [string, Change] => [change.key, change]));
  const required = new Map<string, string>();
  const chosen = new Set(selected);
  const queue = [...selected];
  while (queue.length > 0) {
    const key = queue.shift()!;
    const from = byKey.get(key);
    // A removal needs nothing sent, whatever its document named.
    if (!from || !sends(from)) continue;
    for (const needed of from.needs ?? []) {
      const change = byKey.get(needed);
      if (!change || chosen.has(needed) || !sends(change)) continue;
      chosen.add(needed);
      required.set(needed, required.get(key) ?? key);
      queue.push(needed);
    }
  }
  return required;
}

/**
 * What a project's deploy brings along, as the control plane checks it: each required change a going
 * change of the project reaches through the needed changes, and each change the target lacks that a going
 * change needs directly, until nothing more comes along. The project's own changes are followed only when
 * they go, so a change left unticked brings nothing. Returns the keys brought along, each with the
 * selected key that first needed it.
 */
export function withProjectNeeds(selected: ReadonlySet<string>, changes: Change[]): Map<string, string> {
  const byKey = new Map(changes.map((change: Change): [string, Change] => [change.key, change]));
  const brought = new Map<string, string>();
  let grew = true;
  while (grew) {
    grew = false;
    const going = new Set([...selected, ...brought.keys()]);
    const bring = (key: string, by: string): void => {
      if (going.has(key) || brought.has(key)) return;
      brought.set(key, brought.get(by) ?? by);
      grew = true;
    };
    const queue = [...going].filter((key: string) => byKey.get(key)?.section === 'project');
    const reached = new Map(queue.map((key: string): [string, string] => [key, key]));
    while (queue.length > 0) {
      const key = queue.shift()!;
      const origin = reached.get(key) ?? key;
      (byKey.get(key)?.needs ?? []).forEach((needed: string) => {
        const change = byKey.get(needed);
        if (change?.section !== 'needed' || reached.has(needed)) return;
        reached.set(needed, origin);
        queue.push(needed);
        if (projectNeeds(change)) bring(needed, origin);
      });
    }
    going.forEach((key: string) => {
      const from = byKey.get(key);
      if (!from || !sends(from)) return;
      (from.needs ?? []).forEach((needed: string) => {
        const change = byKey.get(needed);
        if (change && targetLacks(change)) bring(needed, key);
      });
    });
  }
  return brought;
}

/**
 * What a selection brings along besides: the removal of each resource a selected addition replaces under
 * its name, as the control plane takes it in, since the target refuses the addition while the old one
 * holds the name. A removal the target holds back, or one the source does not run, is not brought: only
 * ticking it sends it. Returns `brought` with each such removal added, with the addition that replaces it.
 */
export function withReplaced(
  selected: ReadonlySet<string>,
  brought: ReadonlyMap<string, string>,
  changes: Change[],
): Map<string, string> {
  const byKey = new Map(changes.map((change: Change): [string, Change] => [change.key, change]));
  const required = new Map(brought);
  changes.forEach((change: Change) => {
    const replaced = change.replaces ? byKey.get(change.replaces) : undefined;
    if (
      replaced &&
      !replaced.heldBack &&
      !replaced.sourceExcluded &&
      (selected.has(change.key) || brought.has(change.key))
    ) {
      required.set(replaced.key, change.key);
    }
  });
  return required;
}
