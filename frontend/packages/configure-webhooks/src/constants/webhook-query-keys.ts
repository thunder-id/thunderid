// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Query key constants for the webhooks feature cache management.
 */
const WebhookQueryKeys = {
  /** Key for the event type catalog query */
  EVENT_TYPES: 'webhook-event-types',
  /** Key for the subscription list and each subscription */
  WEBHOOKS: 'webhooks',
  /** Key for a subscription's deliveries */
  DELIVERIES: 'webhook-deliveries',
} as const;

export default WebhookQueryKeys;
