// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package webhook

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Webhook service errors.
var (
	// ErrorInvalidRequestFormat is the error returned when the request body cannot be read.
	ErrorInvalidRequestFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_request_format",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_request_format_description",
			DefaultValue: "The request body must be a JSON object",
		},
	}
	// ErrorInvalidName is the error returned when a subscription name is missing or too long.
	ErrorInvalidName = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_name",
			DefaultValue: "Invalid subscription name",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_name_description",
			DefaultValue: "Give a name of 1 to 255 characters",
		},
	}
	// ErrorInvalidDescription is the error returned when a subscription description is too long.
	ErrorInvalidDescription = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_description",
			DefaultValue: "Invalid subscription description",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_description_description",
			DefaultValue: "Give a description of at most 1024 characters",
		},
	}
	// ErrorInvalidURL is the error returned when an endpoint URL is not an absolute https URL.
	ErrorInvalidURL = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_url",
			DefaultValue: "Invalid endpoint URL",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.webhookservice.invalid_url_description",
			DefaultValue: "Give an absolute https URL with no user information or fragment. " +
				"An http URL is accepted only when the server allows private addresses",
		},
	}
	// ErrorInvalidEventTypes is the error returned when the event types are empty or not in the catalog.
	ErrorInvalidEventTypes = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_event_types",
			DefaultValue: "Invalid event types",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_event_types_description",
			DefaultValue: "List at least one event type, each from the event type catalog",
		},
	}
	// ErrorInvalidStatus is the error returned when a subscription status is neither enabled nor disabled.
	ErrorInvalidStatus = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_status",
			DefaultValue: "Invalid subscription status",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.invalid_status_description",
			DefaultValue: "The status must be enabled or disabled",
		},
	}
	// ErrorSubscriptionNotFound is the error returned when no subscription has the given ID.
	ErrorSubscriptionNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.subscription_not_found",
			DefaultValue: "Subscription not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.subscription_not_found_description",
			DefaultValue: "No webhook subscription has the given ID",
		},
	}
	// ErrorDeliveryNotFound is the error returned when a subscription has no delivery with the given ID.
	ErrorDeliveryNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.delivery_not_found",
			DefaultValue: "Delivery not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.delivery_not_found_description",
			DefaultValue: "The subscription has no delivery with the given ID",
		},
	}
	// ErrorRotationInProgress is the error returned when a rotation is asked for during an overlap.
	ErrorRotationInProgress = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.rotation_in_progress",
			DefaultValue: "Secret rotation in progress",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.webhookservice.rotation_in_progress_description",
			DefaultValue: "The previous secret is still in its overlap. Rotate again once the overlap ends",
		},
	}
	// ErrorRedeliveryNotAllowed is the error returned when a delivery cannot be sent again.
	ErrorRedeliveryNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "WHK-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.webhookservice.redelivery_not_allowed",
			DefaultValue: "Delivery cannot be sent again",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.webhookservice.redelivery_not_allowed_description",
			DefaultValue: "Only a failed or cancelled delivery of an enabled subscription that still lists " +
				"its event type can be sent again",
		},
	}
)
