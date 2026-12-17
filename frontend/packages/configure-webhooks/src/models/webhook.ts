// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/** Whether a subscription receives events. */
export type WebhookStatus = 'enabled' | 'disabled';

/** Where a delivery stands. */
export type WebhookDeliveryStatus = 'pending' | 'delivered' | 'failed' | 'cancelled';

/** One entry of the event type catalog (`GET /webhook-event-types`). */
export interface WebhookEventType {
  type: string;
  description: string;
}

export interface WebhookEventTypeList {
  eventTypes: WebhookEventType[];
}

/** A webhook subscription. It never carries the signing secret. */
export interface Webhook {
  id: string;
  name: string;
  description?: string;
  url: string;
  eventTypes: string[];
  status: WebhookStatus;
  /** Why the server disabled the subscription, e.g. `gone` when the endpoint answered 410. */
  disabledReason?: string;
  /** While set, deliveries are signed with the previous secret as well, until this time. */
  previousSecretExpiresAt?: string;
  createdAt: string;
  updatedAt: string;
}

/** A created subscription, with the signing secret the server returns only once. */
export interface WebhookWithSecret extends Webhook {
  secret: string;
}

export interface WebhookList {
  totalResults: number;
  subscriptions: Webhook[];
}

/** Creates a subscription, or replaces one. */
export interface WebhookRequest {
  name: string;
  description?: string;
  url: string;
  eventTypes: string[];
  status?: WebhookStatus;
}

export interface RotateWebhookSecretResponse {
  secret: string;
  previousSecretExpiresAt: string;
}

export interface WebhookTestResult {
  delivered: boolean;
  statusCode?: number;
  error?: string;
}

/** One event on its way to one subscription. */
export interface WebhookDelivery {
  id: string;
  eventId: string;
  eventType: string;
  /** The kind of subject the event is about, such as `user`. */
  subjectType: string;
  subjectId: string;
  status: WebhookDeliveryStatus;
  attempts: number;
  nextAttemptAt?: string;
  lastStatusCode?: number;
  lastError?: string;
  createdAt: string;
  updatedAt: string;
}

export interface WebhookDeliveryList {
  deliveries: WebhookDelivery[];
}
