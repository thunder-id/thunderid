// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package webhook delivers identity lifecycle events to subscribed HTTP endpoints, signed per Standard
// Webhooks. It is a proof of concept: subscriptions and deliveries are held in memory and lost on restart.
// Events arrive on the webhook category of the event bus, which records each one in the shared
// EVENT_DELIVERY table and hands it to the fan-out until the fan-out has recorded its deliveries.
package webhook

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/eventbus"
	"github.com/thunder-id/thunderid/internal/system/log"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// WebhookServiceInterface manages webhook subscriptions and their deliveries.
type WebhookServiceInterface interface {
	GetEventTypes() *EventTypeList
	ListSubscriptions(ctx context.Context) *SubscriptionList
	CreateSubscription(ctx context.Context, req *SubscriptionRequest) (
		*SubscriptionWithSecret, *tidcommon.ServiceError)
	GetSubscription(ctx context.Context, id string) (*Subscription, *tidcommon.ServiceError)
	UpdateSubscription(ctx context.Context, id string, req *SubscriptionRequest) (
		*Subscription, *tidcommon.ServiceError)
	DeleteSubscription(ctx context.Context, id string)
	RotateSecret(ctx context.Context, id string) (*RotateSecretResponse, *tidcommon.ServiceError)
	SendTestEvent(ctx context.Context, id string) (*TestResult, *tidcommon.ServiceError)
	ListDeliveries(ctx context.Context, id string) (*DeliveryList, *tidcommon.ServiceError)
	Redeliver(ctx context.Context, id, deliveryID string) (*Delivery, *tidcommon.ServiceError)
}

// webhookService is the in-memory webhook service.
type webhookService struct {
	cfg        Config
	store      *memoryStore
	dispatcher *dispatcher
	logger     *log.Logger
}

// newWebhookService creates a webhook service over store and dispatcher.
func newWebhookService(cfg Config, store *memoryStore, dispatcher *dispatcher, logger *log.Logger) *webhookService {
	return &webhookService{cfg: cfg, store: store, dispatcher: dispatcher, logger: logger}
}

// GetEventTypes returns the event type catalog.
func (s *webhookService) GetEventTypes() *EventTypeList {
	return &EventTypeList{EventTypes: slices.Clone(catalog)}
}

// ListSubscriptions returns every subscription, newest first.
func (s *webhookService) ListSubscriptions(_ context.Context) *SubscriptionList {
	stored := s.store.listSubscriptions()
	now := time.Now()
	subs := make([]Subscription, 0, len(stored))
	for _, sub := range stored {
		subs = append(subs, view(sub, now))
	}
	return &SubscriptionList{TotalResults: len(subs), Subscriptions: subs}
}

// CreateSubscription creates a subscription and returns it with its signing secret, once.
func (s *webhookService) CreateSubscription(ctx context.Context, req *SubscriptionRequest) (
	*SubscriptionWithSecret, *tidcommon.ServiceError) {
	sub, svcErr := s.validate(req)
	if svcErr != nil {
		return nil, svcErr
	}
	id, err := sysutils.GenerateUUIDv7()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate a subscription ID", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	secret, err := generateSecret()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate a signing secret", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	now := time.Now().UTC()
	sub.ID = id
	sub.CreatedAt = now
	sub.UpdatedAt = now
	s.store.createSubscription(storedSubscription{subscription: sub, secret: secret})
	return &SubscriptionWithSecret{Subscription: sub, Secret: secret}, nil
}

// GetSubscription returns the subscription with id.
func (s *webhookService) GetSubscription(_ context.Context, id string) (*Subscription, *tidcommon.ServiceError) {
	sub, ok := s.store.getSubscription(id)
	if !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	subscription := view(sub, time.Now())
	return &subscription, nil
}

// UpdateSubscription replaces a subscription, keeping its secrets. A change of endpoint cancels its
// pending deliveries, and removing an event type cancels the pending deliveries of that type, so a body
// matched for the old subscription never goes to the new one.
func (s *webhookService) UpdateSubscription(_ context.Context, id string, req *SubscriptionRequest) (
	*Subscription, *tidcommon.ServiceError) {
	next, svcErr := s.validate(req)
	if svcErr != nil {
		return nil, svcErr
	}
	current, ok := s.store.getSubscription(id)
	if !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	updated, ok := s.store.updateSubscription(id, func(sub *storedSubscription) {
		sub.subscription.Name = next.Name
		sub.subscription.Description = next.Description
		sub.subscription.URL = next.URL
		sub.subscription.EventTypes = next.EventTypes
		if next.Status != sub.subscription.Status {
			sub.subscription.DisabledReason = ""
		}
		sub.subscription.Status = next.Status
	})
	if !ok {
		return nil, &ErrorSubscriptionNotFound
	}

	urlChanged := current.subscription.URL != next.URL
	s.store.cancelPending(id, func(delivery Delivery) bool {
		return urlChanged || !slices.Contains(next.EventTypes, delivery.EventType)
	})
	subscription := view(updated, time.Now())
	return &subscription, nil
}

// DeleteSubscription deletes a subscription and its deliveries. Deleting one that does not exist succeeds.
func (s *webhookService) DeleteSubscription(_ context.Context, id string) {
	s.store.deleteSubscription(id)
}

// RotateSecret issues a new signing secret and keeps the previous one signing for the overlap.
func (s *webhookService) RotateSecret(ctx context.Context, id string) (
	*RotateSecretResponse, *tidcommon.ServiceError) {
	current, ok := s.store.getSubscription(id)
	if !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	if len(activeSecrets(current, time.Now())) > 1 {
		return nil, &ErrorRotationInProgress
	}
	secret, err := generateSecret()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate a signing secret", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	expiresAt := time.Now().UTC().Add(secretRotationOverlap)
	if _, ok := s.store.updateSubscription(id, func(sub *storedSubscription) {
		sub.previousSecret = sub.secret
		sub.secret = secret
		sub.subscription.PreviousSecretExpiresAt = &expiresAt
	}); !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	return &RotateSecretResponse{Secret: secret, PreviousSecretExpiresAt: expiresAt}, nil
}

// SendTestEvent sends a signed webhook.test event to the subscription's endpoint now, without retries,
// and returns the outcome. A test event is not recorded as a delivery.
func (s *webhookService) SendTestEvent(ctx context.Context, id string) (*TestResult, *tidcommon.ServiceError) {
	sub, ok := s.store.getSubscription(id)
	if !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	eventID, err := sysutils.GenerateUUIDv7()
	if err != nil {
		s.logger.Error(ctx, "Failed to generate an event ID", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	body, err := renderBody(webhookEvent{
		eventType: eventTypeTest,
		eventID:   eventID,
		timestamp: time.Now(),
		data:      map[string]string{"subscriptionId": id},
	})
	if err != nil {
		s.logger.Error(ctx, "Failed to render a test event", log.Error(err))
		return nil, &tidcommon.InternalServerError
	}
	statusCode, err := s.dispatcher.send(ctx, sub, eventID, body)
	if err != nil {
		return &TestResult{Error: errorKind(err)}, nil
	}
	return &TestResult{Delivered: statusCode >= 200 && statusCode < 300, StatusCode: statusCode}, nil
}

// ListDeliveries returns a subscription's deliveries, newest first.
func (s *webhookService) ListDeliveries(_ context.Context, id string) (*DeliveryList, *tidcommon.ServiceError) {
	if _, ok := s.store.getSubscription(id); !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	return &DeliveryList{Deliveries: s.store.listDeliveries(id)}, nil
}

// Redeliver returns a failed or cancelled delivery to pending and sends it again, keeping its ID so the
// receiver recognizes a duplicate. It is refused while the subscription is disabled or no longer lists
// the delivery's event type.
func (s *webhookService) Redeliver(_ context.Context, id, deliveryID string) (*Delivery, *tidcommon.ServiceError) {
	sub, ok := s.store.getSubscription(id)
	if !ok {
		return nil, &ErrorSubscriptionNotFound
	}
	record, ok := s.store.getDelivery(deliveryID)
	if !ok || record.subscriptionID != id {
		return nil, &ErrorDeliveryNotFound
	}
	status := record.delivery.Status
	if (status != deliveryStatusFailed && status != deliveryStatusCancelled) ||
		sub.subscription.Status != subscriptionStatusEnabled ||
		!slices.Contains(sub.subscription.EventTypes, record.delivery.EventType) {
		return nil, &ErrorRedeliveryNotAllowed
	}
	delivery := s.store.updateDelivery(deliveryID, func(d *Delivery) {
		d.Status = deliveryStatusPending
		d.Attempts = 0
		d.LastError = ""
		d.NextAttemptAt = nil
	})
	s.dispatcher.enqueue(deliveryID)
	return &delivery, nil
}

// fanOut writes one delivery of event for each enabled subscription that lists its type, and hands each
// to the dispatcher.
func (s *webhookService) fanOut(event webhookEvent) error {
	body, err := renderBody(event)
	if err != nil {
		// A body that cannot be rendered never will be, so the bus does not retry it.
		return eventbus.Permanent(fmt.Errorf("failed to render a webhook event: %w", err))
	}
	for _, sub := range s.store.listSubscriptions() {
		if sub.subscription.Status != subscriptionStatusEnabled ||
			!slices.Contains(sub.subscription.EventTypes, event.eventType) {
			continue
		}
		id, err := sysutils.GenerateUUIDv7()
		if err != nil {
			return fmt.Errorf("failed to generate a delivery ID: %w", err)
		}
		now := time.Now().UTC()
		added := s.store.addDelivery(deliveryRecord{
			delivery: Delivery{
				ID:          id,
				EventID:     event.eventID,
				EventType:   event.eventType,
				SubjectType: event.subjectType,
				SubjectID:   event.subjectID,
				Status:      deliveryStatusPending,
				CreatedAt:   now,
				UpdatedAt:   now,
			},
			subscriptionID: sub.subscription.ID,
			body:           body,
		})
		if added {
			s.dispatcher.enqueue(id)
		}
	}
	return nil
}

// validate checks a create or replace request and returns the subscription it describes, without its
// ID or timestamps.
func (s *webhookService) validate(req *SubscriptionRequest) (Subscription, *tidcommon.ServiceError) {
	if req == nil {
		return Subscription{}, &ErrorInvalidRequestFormat
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > maxNameLength {
		return Subscription{}, &ErrorInvalidName
	}
	description := strings.TrimSpace(req.Description)
	if len(description) > maxDescriptionLength {
		return Subscription{}, &ErrorInvalidDescription
	}
	endpoint := strings.TrimSpace(req.URL)
	if !isValidEndpointURL(endpoint, s.cfg.AllowPrivateAddresses) {
		return Subscription{}, &ErrorInvalidURL
	}
	if len(req.EventTypes) == 0 {
		return Subscription{}, &ErrorInvalidEventTypes
	}
	eventTypes := make([]string, 0, len(req.EventTypes))
	for _, eventType := range req.EventTypes {
		if !slices.ContainsFunc(catalog, func(e EventType) bool { return e.Type == eventType }) {
			return Subscription{}, &ErrorInvalidEventTypes
		}
		if !slices.Contains(eventTypes, eventType) {
			eventTypes = append(eventTypes, eventType)
		}
	}
	status := req.Status
	if status == "" {
		status = subscriptionStatusEnabled
	}
	if status != subscriptionStatusEnabled && status != subscriptionStatusDisabled {
		return Subscription{}, &ErrorInvalidStatus
	}
	return Subscription{
		Name:        name,
		Description: description,
		URL:         endpoint,
		EventTypes:  eventTypes,
		Status:      status,
	}, nil
}

// view is the subscription as the API returns it: the previous secret's expiry shows only while it still signs.
func view(sub storedSubscription, now time.Time) Subscription {
	subscription := sub.subscription
	if subscription.PreviousSecretExpiresAt != nil && !now.Before(*subscription.PreviousSecretExpiresAt) {
		subscription.PreviousSecretExpiresAt = nil
	}
	return subscription
}
