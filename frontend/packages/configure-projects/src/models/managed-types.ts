// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The resource types a project can manage, in the order the console lists them (`api/project.yaml`).
 *
 * @public
 */
export const MANAGED_TYPES = [
  'app',
  'agent',
  'rs',
  'authzdetail',
  'role',
  'flow',
  'vc',
  'user',
  'group',
  'ou',
  'design',
  'notificationtemplate',
] as const;

/**
 * A resource type a project can manage.
 *
 * @public
 */
export type ManagedType = (typeof MANAGED_TYPES)[number];

/**
 * How the console names each type a project can manage, as translation keys with their English defaults.
 *
 * @public
 */
export const MANAGED_TYPE_LABELS: Record<ManagedType, {key: string; defaultValue: string}> = {
  app: {key: 'projects:managedTypes.app', defaultValue: 'Applications'},
  agent: {key: 'projects:managedTypes.agent', defaultValue: 'Agents'},
  rs: {key: 'projects:managedTypes.rs', defaultValue: 'Resource servers'},
  authzdetail: {key: 'projects:managedTypes.authzdetail', defaultValue: 'Intents'},
  role: {key: 'projects:managedTypes.role', defaultValue: 'Roles'},
  flow: {key: 'projects:managedTypes.flow', defaultValue: 'Flows'},
  vc: {key: 'projects:managedTypes.vc', defaultValue: 'Verifiable credentials'},
  user: {key: 'projects:managedTypes.user', defaultValue: 'Users'},
  group: {key: 'projects:managedTypes.group', defaultValue: 'Groups'},
  ou: {key: 'projects:managedTypes.ou', defaultValue: 'Organization units'},
  design: {key: 'projects:managedTypes.design', defaultValue: 'Design'},
  notificationtemplate: {key: 'projects:managedTypes.notificationtemplate', defaultValue: 'Notification templates'},
};
