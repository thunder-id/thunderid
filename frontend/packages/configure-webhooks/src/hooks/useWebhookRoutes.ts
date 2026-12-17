// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

import {useRoutes} from '@thunderid/contexts';
import {useMemo} from 'react';

/**
 * Route paths this package needs from the host application.
 *
 * The host supplies these via `@thunderid/contexts`'s `RoutesProvider`. When absent (e.g. this
 * package rendered standalone in a unit test), `useWebhookRoutes` falls back to
 * `defaultWebhookRoutePaths` below.
 *
 * @public
 */
export interface WebhookRoutePaths {
  webhooks: {
    list: () => string;
    create: () => string;
    detail: (id: string) => string;
  };
}

/**
 * Default webhook paths, used when no host-supplied override is present.
 *
 * @public
 */
export const defaultWebhookRoutePaths: WebhookRoutePaths = {
  webhooks: {
    list: () => '/webhooks',
    create: () => '/webhooks/create',
    detail: (id: string) => `/webhooks/${encodeURIComponent(id)}`,
  },
};

/**
 * Resolves the webhook route paths, preferring the host application's configuration (supplied via
 * `RoutesProvider`) and falling back to this package's own defaults.
 *
 * @public
 */
export default function useWebhookRoutes(): WebhookRoutePaths {
  const {webhooks} = useRoutes<Partial<WebhookRoutePaths>>();
  return useMemo(() => ({webhooks: webhooks ?? defaultWebhookRoutePaths.webhooks}), [webhooks]);
}
