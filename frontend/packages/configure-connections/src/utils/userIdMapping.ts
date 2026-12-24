// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import ConnectionConstants from '../constants/connection-constants';
import type {UserIdMapping, UserTypeAttributeMapping} from '../models/connection';

const PREFIX_PATTERN = /^[A-Za-z0-9\-_.:@|]*$/;

/**
 * Attributes that describe the token rather than the user. A sign-in does not keep them.
 */
const TOKEN_METADATA_ATTRIBUTES = ['aud', 'exp', 'iat', 'nbf', 'iss', 'jti', 'at_hash', 'c_hash', 'azp', 'nonce'];

/**
 * What keeps a user ID mapping from being saved, by field.
 */
export interface UserIdMappingErrors {
  externalAttribute?: 'required' | 'metadata' | 'overwritten';
  prefix?: 'invalid';
}

/**
 * Checks a user ID mapping before it is saved. An attribute that another mapping writes to is refused,
 * since a sign-in would then read the mapped value instead of the provider's. The subject is always kept.
 */
export function validateUserIdMapping(
  mapping: UserIdMapping | undefined,
  attributeMappings: UserTypeAttributeMapping[] = [],
): UserIdMappingErrors {
  if (!mapping) {
    return {};
  }
  const errors: UserIdMappingErrors = {};
  const attribute = mapping.externalAttribute.trim();
  if (attribute === '') {
    errors.externalAttribute = 'required';
  } else if (TOKEN_METADATA_ATTRIBUTES.includes(attribute)) {
    errors.externalAttribute = 'metadata';
  } else if (
    attribute !== ConnectionConstants.SUBJECT_ATTRIBUTE &&
    attributeMappings.some((group) =>
      group.attributes.some(
        ({externalAttribute, localAttribute}) =>
          externalAttribute !== localAttribute &&
          (localAttribute === attribute || attribute.startsWith(`${localAttribute}.`)),
      ),
    )
  ) {
    errors.externalAttribute = 'overwritten';
  }
  const prefix = mapping.prefix ?? '';
  if (prefix.length >= ConnectionConstants.MAX_USER_ID_LENGTH || !PREFIX_PATTERN.test(prefix)) {
    errors.prefix = 'invalid';
  }
  return errors;
}

/**
 * Builds the mapping to save, without surrounding spaces or an empty prefix.
 */
export function toUserIdMapping(mapping: UserIdMapping | undefined): UserIdMapping | undefined {
  if (!mapping) {
    return undefined;
  }
  return {externalAttribute: mapping.externalAttribute.trim(), ...(mapping.prefix ? {prefix: mapping.prefix} : {})};
}
