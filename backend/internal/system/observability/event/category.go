// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package event provides event models and types for the observability system.
package event

import (
	"fmt"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// EventCategory represents a category for grouping related events.
// Used by the event bus for efficient routing - subscribers declare which
// categories they're interested in, and events are only delivered to
// subscribers that match the event's category.
//
// Benefits:
// - Performance: Skip events with no interested subscribers
// - Flexibility: Subscribers can filter by category, event type, or both
// - Organization: Logical grouping of related events
//
// Example usage:
//
//	subscriber.GetCategories() returns [CategoryAuthentication, CategoryTokens]
//	Event with category "authentication" → only delivered to auth subscribers
type EventCategory string

const (
	// CategoryAuthentication groups all authentication-related events.
	CategoryAuthentication EventCategory = "observability.authentication"

	// CategoryAuthorization groups all authorization-related events.
	CategoryAuthorization EventCategory = "observability.authorization"

	// CategoryFlows groups all flow orchestration events for tracing end-to-end flows.
	CategoryFlows EventCategory = "observability.flows"

	// CategoryAdministration groups administrative changes: identity lifecycle operations and
	// server-config writes.
	CategoryAdministration EventCategory = "observability.administration"

	// CategoryAll is a special category that matches all events.
	// Subscribers to this category receive all events regardless of type.
	CategoryAll EventCategory = "observability.all"
)

// UnmappedEventTypeError represents an error when an event type is not mapped to a category.
type UnmappedEventTypeError struct {
	EventType providers.EventType
}

func (e *UnmappedEventTypeError) Error() string {
	return fmt.Sprintf(
		"event type not mapped to category: %s - all event types must be explicitly mapped",
		string(e.EventType),
	)
}

// eventTypeToCategory maps each event type to its category.
// This enables automatic routing of events to appropriate categories.
var eventTypeToCategory = map[providers.EventType]EventCategory{
	// Authentication events
	EventTypeTokenIssuanceStarted:           CategoryAuthentication,
	EventTypeTokenIssued:                    CategoryAuthentication,
	EventTypeTokenIssuanceFailed:            CategoryAuthentication,
	EventTypeTokenRevoked:                   CategoryAuthentication,
	EventTypeTokenRevocationFailed:          CategoryAuthentication,
	EventTypeRuntimePersistentDBUnavailable: CategoryAuthentication,
	EventTypeBackchannelLogoutDelivered:     CategoryAuthentication,
	EventTypeBackchannelLogoutFailed:        CategoryAuthentication,
	EventTypeIdentityLocked:                 CategoryAuthentication,
	EventTypeIdentitySelfUnlocked:           CategoryAuthentication,
	EventTypeIdentitySelfUnlockFailed:       CategoryAuthentication,
	EventTypeAccountLinked:                  CategoryAuthentication,
	EventTypeAccountLinkRejected:            CategoryAuthentication,
	EventTypeAccountLinkFailed:              CategoryAuthentication,

	// Administration events
	EventTypeIdentitySuspended:          CategoryAdministration,
	EventTypeIdentitySuspensionFailed:   CategoryAdministration,
	EventTypeIdentityUnsuspended:        CategoryAdministration,
	EventTypeIdentityUnsuspensionFailed: CategoryAdministration,
	EventTypeIdentityUnlocked:           CategoryAdministration,
	EventTypeIdentityUnlockFailed:       CategoryAdministration,
	EventTypeServerConfigUpdated:        CategoryAdministration,
	EventTypeServerConfigUpdateFailed:   CategoryAdministration,
	EventTypeAgentLifespanSet:           CategoryAdministration,
	EventTypeAgentLifespanExtended:      CategoryAdministration,
	EventTypeAgentLifespanReduced:       CategoryAdministration,
	EventTypeAgentReactivated:           CategoryAdministration,
	EventTypeAgentLifespanUpdateFailed:  CategoryAdministration,

	EventTypeAttributeVerificationRequested:   CategoryAdministration,
	EventTypeAttributeVerificationVerified:    CategoryAdministration,
	EventTypeAttributeVerificationRefused:     CategoryAdministration,
	EventTypeAttributeVerificationInvalidated: CategoryAdministration,

	// Flow events
	EventTypeFlowStarted:                CategoryFlows,
	EventTypeFlowNodeExecutionStarted:   CategoryFlows,
	EventTypeFlowNodeExecutionCompleted: CategoryFlows,
	EventTypeFlowNodeExecutionFailed:    CategoryFlows,
	EventTypeFlowUserInputRequired:      CategoryFlows,
	EventTypeFlowCompleted:              CategoryFlows,
	EventTypeFlowFailed:                 CategoryFlows,
	EventTypeExtensionCall:              CategoryFlows,
}

// GetCategory returns the category for a given event type.
// If the event type is not mapped, it returns an error to prevent unintentional use
// of unmapped event types. All event types must be explicitly mapped to categories.
func GetCategory(eventType providers.EventType) (EventCategory, error) {
	if category, exists := eventTypeToCategory[eventType]; exists {
		return category, nil
	}
	// Return error for unmapped event types
	return "", &UnmappedEventTypeError{EventType: eventType}
}

// GetAllCategories returns all defined event categories (excluding CategoryAll).
func GetAllCategories() []EventCategory {
	return []EventCategory{
		CategoryAuthentication,
		CategoryAuthorization,
		CategoryFlows,
		CategoryAdministration,
	}
}

// IsValidCategory checks if a category is valid.
func IsValidCategory(category EventCategory) bool {
	if category == CategoryAll {
		return true
	}

	for _, validCategory := range GetAllCategories() {
		if category == validCategory {
			return true
		}
	}

	return false
}
