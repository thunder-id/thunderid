// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Query key constants for users feature cache management.
 */
const UserQueryKeys = {
  /**
   * Base key for user list queries.
   */
  USERS: 'users',
  /**
   * Key for a single user query.
   */
  USER: 'user',
  /**
   * Key for a user usages query.
   */
  USER_USAGES: 'user-usages',
  /**
   * Key for a user's owned agents query.
   */
  USER_OWNED_AGENTS: 'user-owned-agents',
  /**
   * Key for the roles assigned to a user.
   */
  USER_ROLES: 'user-roles',
  /**
   * Key for the roles a user can be given.
   */
  ASSIGNABLE_ROLES: 'user-assignable-roles',
  /**
   * Key for the handles of the flows the server configures for each action.
   */
  ADMINISTRATION_FLOW_HANDLES: 'administration-flow-handles',
  /**
   * Base key for user type list queries.
   */
  USER_TYPES: 'userTypes',
  /**
   * Key for a single user type query.
   */
  USER_TYPE: 'userType',
  /**
   * Base key for invitation list queries.
   */
  INVITATIONS: 'invitations',
  /**
   * Key for an organization unit's handle, shown in the invitation list.
   */
  OU_HANDLE: 'user-ou-handle',
} as const;

export default UserQueryKeys;
