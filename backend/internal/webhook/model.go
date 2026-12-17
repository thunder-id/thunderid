// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import "time"

// Config holds the webhook settings the service manager passes in.
type Config struct {
	// AllowPrivateAddresses accepts http endpoint URLs and lets deliveries reach private addresses.
	AllowPrivateAddresses bool
}

// EventType is one entry of the event type catalog.
type EventType struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

// EventTypeList is the event type catalog.
type EventTypeList struct {
	EventTypes []EventType `json:"eventTypes"`
}

// SubscriptionRequest creates or replaces a subscription.
type SubscriptionRequest struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	URL         string   `json:"url"`
	EventTypes  []string `json:"eventTypes"`
	Status      string   `json:"status,omitempty"`
}

// Subscription is a subscription as the API returns it. It never carries a secret.
type Subscription struct {
	ID                      string     `json:"id"`
	Name                    string     `json:"name"`
	Description             string     `json:"description,omitempty"`
	URL                     string     `json:"url"`
	EventTypes              []string   `json:"eventTypes"`
	Status                  string     `json:"status"`
	DisabledReason          string     `json:"disabledReason,omitempty"`
	PreviousSecretExpiresAt *time.Time `json:"previousSecretExpiresAt,omitempty"`
	CreatedAt               time.Time  `json:"createdAt"`
	UpdatedAt               time.Time  `json:"updatedAt"`
}

// SubscriptionWithSecret is a created subscription with its signing secret, returned once.
type SubscriptionWithSecret struct {
	Subscription
	Secret string `json:"secret"`
}

// SubscriptionList is every subscription, newest first.
type SubscriptionList struct {
	TotalResults  int            `json:"totalResults"`
	Subscriptions []Subscription `json:"subscriptions"`
}

// RotateSecretResponse carries a new signing secret, returned once, and the end of the overlap.
type RotateSecretResponse struct {
	Secret                  string    `json:"secret"`
	PreviousSecretExpiresAt time.Time `json:"previousSecretExpiresAt"`
}

// TestResult is the outcome of a test event.
type TestResult struct {
	Delivered  bool   `json:"delivered"`
	StatusCode int    `json:"statusCode,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Delivery is one event on its way to one subscription. It never carries the body.
type Delivery struct {
	ID             string     `json:"id"`
	EventID        string     `json:"eventId"`
	EventType      string     `json:"eventType"`
	SubjectType    string     `json:"subjectType"`
	SubjectID      string     `json:"subjectId"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	NextAttemptAt  *time.Time `json:"nextAttemptAt,omitempty"`
	LastStatusCode int        `json:"lastStatusCode,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// DeliveryList is a subscription's deliveries, newest first.
type DeliveryList struct {
	Deliveries []Delivery `json:"deliveries"`
}

// storedSubscription is a subscription with its signing secrets.
type storedSubscription struct {
	subscription   Subscription
	secret         string
	previousSecret string
}

// deliveryRecord is a delivery with the subscription it goes to and the body it sends.
type deliveryRecord struct {
	delivery       Delivery
	subscriptionID string
	body           []byte
}

// webhookEvent is a catalog event ready to render.
type webhookEvent struct {
	eventType   string
	eventID     string
	timestamp   time.Time
	subjectType string
	subjectID   string
	data        map[string]string
}

// eventBody is the JSON body of a delivery, in the Standard Webhooks payload structure.
type eventBody struct {
	Type      string            `json:"type"`
	Timestamp string            `json:"timestamp"`
	EventID   string            `json:"eventId"`
	Data      map[string]string `json:"data"`
}
