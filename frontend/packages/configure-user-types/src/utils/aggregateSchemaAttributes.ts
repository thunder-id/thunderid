// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import flattenSchemaAttributes, {type FlattenedAttribute} from './flattenSchemaAttributes';
import type {UserTypeDefinition} from '../types/user-types';

/**
 * An entity type (user type or agent type) whose schema can be aggregated into attribute
 * suggestions.
 */
export interface EntityTypeWithSchema {
  displayName: string;
  schema: UserTypeDefinition;
}

/**
 * An attribute aggregated across every entity type that declares it.
 */
export interface AggregatedUserTypeAttribute extends FlattenedAttribute {
  /** Display names of the entity types declaring this attribute. */
  userTypes: string[];
  /**
   * Whether every entity type declaring this attribute marks it unique. A type that does not can
   * hold identities sharing a value, so a lookup on the attribute is unique only when all of them
   * do.
   */
  unique: boolean;
}

/**
 * Aggregate the schemas of the given entity types into a de-duplicated, sorted attribute list.
 *
 * @param results - Per entity type query results holding optional type data.
 * @returns The aggregated attributes.
 */
export default function aggregateSchemaAttributes<T extends EntityTypeWithSchema>(
  results: readonly {data?: T}[],
): AggregatedUserTypeAttribute[] {
  const aggregated = new Map<string, AggregatedUserTypeAttribute>();

  for (const {data: entityType} of results) {
    if (!entityType) {
      continue;
    }

    for (const {attribute, credential, unique} of flattenSchemaAttributes(entityType.schema)) {
      // Types can disagree on whether an attribute is a credential, and each variant belongs to a
      // different field control, so they are kept as separate suggestions.
      const key = `${credential ? 'credential' : 'standard'}:${attribute}`;
      const existing = aggregated.get(key);

      if (existing) {
        if (!existing.userTypes.includes(entityType.displayName)) {
          existing.userTypes.push(entityType.displayName);
        }
        existing.unique = existing.unique && unique;
      } else {
        aggregated.set(key, {attribute, credential, unique, userTypes: [entityType.displayName]});
      }
    }
  }

  return Array.from(aggregated.values()).sort((a, b) => a.attribute.localeCompare(b.attribute));
}
