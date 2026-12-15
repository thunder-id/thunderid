// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The resource types a project can manage, by name, as the project API names them (`api/project.yaml`).
 *
 * @public
 */
export const ManagedTypes = {
  APP: 'app',
  AGENT: 'agent',
  RESOURCE_SERVER: 'rs',
  AUTHORIZATION_DETAIL: 'authzdetail',
  ROLE: 'role',
  FLOW: 'flow',
  VERIFIABLE_CREDENTIAL: 'vc',
  USER: 'user',
  GROUP: 'group',
  ORGANIZATION_UNIT: 'ou',
  DESIGN: 'design',
  NOTIFICATION_TEMPLATE: 'notificationtemplate',
} as const;

/**
 * The resource types a project can manage, in the order the console lists them.
 *
 * @public
 */
export const MANAGED_TYPES = [
  ManagedTypes.APP,
  ManagedTypes.AGENT,
  ManagedTypes.RESOURCE_SERVER,
  ManagedTypes.AUTHORIZATION_DETAIL,
  ManagedTypes.ROLE,
  ManagedTypes.FLOW,
  ManagedTypes.VERIFIABLE_CREDENTIAL,
  ManagedTypes.USER,
  ManagedTypes.GROUP,
  ManagedTypes.ORGANIZATION_UNIT,
  ManagedTypes.DESIGN,
  ManagedTypes.NOTIFICATION_TEMPLATE,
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
