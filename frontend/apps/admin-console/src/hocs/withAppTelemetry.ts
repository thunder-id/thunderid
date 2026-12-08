// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The API events part of the SDK's telemetry configuration that the app sets.
 */
export interface AppApiEventsConfig {
  actions?: string[];
  addressWords?: string[];
  apis?: string[];
  exclude?: string[];
  kinds?: string[];
  names?: Record<string, string>;
  parentActions?: Record<string, Record<string, string>>;
  skipWhen?: string[];
  [key: string]: unknown;
}

/**
 * The SDK's telemetry configuration, as an operator sets it under `sdk.telemetry` in `config.js`.
 */
export interface AppTelemetryConfig {
  apiEvents?: AppApiEventsConfig;
  endpoint?: string;
  singularWords?: string[];
  [key: string]: unknown;
}

/**
 * How the ThunderID API's paths are named, so an operator only sets where events go. Calls that
 * change nothing (sign-in flows, searches, dry runs) are not reported, and deploys,
 * promotions and rollbacks get their own names.
 */
const API_EVENT_DEFAULTS: Required<
  Pick<AppApiEventsConfig, 'actions' | 'addressWords' | 'exclude' | 'kinds' | 'names' | 'parentActions' | 'skipWhen'>
> = {
  actions: ['suspend'],
  addressWords: ['tree'],
  exclude: [
    '/auth/**',
    '/oauth2/**',
    '/ou/*/oauth2/**',
    '/flow/**',
    '/register/**',
    '/access/**',
    '/cimd/**',
    '/**/.search',
    '/scim/v2/Me',
  ],
  kinds: ['connections'],
  names: {
    'POST /gateways/*/apply': 'deployment.deploy',
    'POST /gateways/*/apply ?origin': 'deployment.promote',
    'POST /gateways/*/revert': 'deployment.rollback',
  },
  parentActions: {'sharing-policies': {create: 'share', update: 'share-update', delete: 'unshare'}},
  skipWhen: ['dryRun'],
};

/**
 * Words in the ThunderID API that end in `s` but are not plurals, so `PUT /server-config/cors` is
 * `server-config.update` rather than `cor.update`. Read by SDK versions that support `singularWords`;
 * earlier versions ignore it.
 */
const SINGULAR_WORDS: string[] = ['cors'];

const join = (...lists: (string[] | undefined)[]): string[] => [...new Set(lists.flatMap((list) => list ?? []))];

/**
 * The app's telemetry configuration: the operator's `sdk.telemetry` with the ThunderID API's
 * naming rules added, or nothing when no endpoint is set, so telemetry stays off.
 *
 * Lists, `singularWords` among them, are joined, the operator's entries after the defaults, and the operator's `names` and
 * `parentActions` win over the defaults. `apis` adds the app's own API when it is not the SDK's
 * base URL, as in a console that signs in through a trusted issuer.
 *
 * @param telemetry - The operator's `sdk.telemetry`.
 * @param apis - Base URLs of the app's own APIs that the SDK would not watch by itself.
 * @returns The telemetry configuration to give the SDK, or `undefined`.
 */
export default function withAppTelemetry(
  telemetry: AppTelemetryConfig | undefined,
  apis: string[] = [],
): AppTelemetryConfig | undefined {
  if (typeof telemetry?.endpoint !== 'string' || telemetry.endpoint.trim() === '') {
    return undefined;
  }
  const operator: AppApiEventsConfig = telemetry.apiEvents ?? {};
  return {
    ...telemetry,
    singularWords: join(SINGULAR_WORDS, telemetry.singularWords),
    apiEvents: {
      ...operator,
      actions: join(API_EVENT_DEFAULTS.actions, operator.actions),
      addressWords: join(API_EVENT_DEFAULTS.addressWords, operator.addressWords),
      apis: join(apis, operator.apis),
      exclude: join(API_EVENT_DEFAULTS.exclude, operator.exclude),
      kinds: join(API_EVENT_DEFAULTS.kinds, operator.kinds),
      names: {...API_EVENT_DEFAULTS.names, ...operator.names},
      parentActions: {...API_EVENT_DEFAULTS.parentActions, ...operator.parentActions},
      skipWhen: join(API_EVENT_DEFAULTS.skipWhen, operator.skipWhen),
    },
  };
}
