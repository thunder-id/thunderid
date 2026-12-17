// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	"time"

	"github.com/thunder-id/thunderid/internal/system/eventbus/audit"
)

const (
	loggerComponentName = "WebhookService"

	// secretPrefix starts every signing secret, as Standard Webhooks prescribes.
	secretPrefix = "whsec_"
	// secretBytes is the number of random bytes in a signing secret.
	secretBytes = 32
	// secretRotationOverlap is how long the previous secret keeps signing after a rotation.
	secretRotationOverlap = 24 * time.Hour

	headerWebhookID        = "webhook-id"
	headerWebhookTimestamp = "webhook-timestamp"
	headerWebhookSignature = "webhook-signature"
	signatureVersion       = "v1"

	// requestTimeout bounds one delivery attempt.
	requestTimeout = 15 * time.Second
	// maxResponseBodyBytes is the most of a receiver's response body read before the connection is reused.
	maxResponseBodyBytes = 4096
	// workerCount is the number of delivery workers.
	workerCount = 4
	// queueSize bounds the deliveries waiting for a worker.
	queueSize = 1024
	// requeueDelay is how long a delivery waits when the queue is full.
	requeueDelay = time.Second
	// stopWait bounds how long stop waits for the workers.
	stopWait = 5 * time.Second
	// retryJitterFraction is the largest share of a retry delay added at random.
	retryJitterFraction = 0.1
	// maxDeliveriesPerSubscription is how many delivery records are kept for each subscription.
	maxDeliveriesPerSubscription = 100

	maxNameLength        = 255
	maxDescriptionLength = 1024

	subscriptionStatusEnabled  = "enabled"
	subscriptionStatusDisabled = "disabled"
	disabledReasonGone         = "gone"

	deliveryStatusPending   = "pending"
	deliveryStatusDelivered = "delivered"
	deliveryStatusFailed    = "failed"
	deliveryStatusCancelled = "cancelled"

	// subjectTypeUser is the subject type of the user events, the first part of their event type.
	subjectTypeUser = "user"

	// eventTypeTest is the type of a test event. It is not in the catalog, so no subscription lists it.
	eventTypeTest = "webhook.test"
)

// retrySchedule is the wait before each retry, the Standard Webhooks example schedule of about three days.
var retrySchedule = []time.Duration{
	5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour,
	10 * time.Hour, 14 * time.Hour, 20 * time.Hour, 24 * time.Hour,
}

// catalog lists the event types a subscription can list, named as the event bus names the same change.
var catalog = []EventType{
	{Type: audit.EventUserCreate, Description: "A user is created"},
	{Type: audit.EventUserCredentialUpdate, Description: "A user's password is set or replaced"},
	{Type: audit.EventUserCredentialInvalidate, Description: "A user's password is removed"},
	{Type: audit.EventUserSuspend, Description: "A user is suspended"},
	{Type: audit.EventUserUnsuspend, Description: "A user's suspension is released"},
	{Type: audit.EventUserLock, Description: "A user is locked after failed sign-in attempts"},
	{Type: audit.EventUserUnlock, Description: "A user's locks are cleared"},
	{Type: audit.EventUserDelete, Description: "A user is deleted"},
}
