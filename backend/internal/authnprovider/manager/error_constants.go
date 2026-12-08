// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package manager coordinates authentication provider registration and dispatch.
package manager

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

var (
	// ErrorAuthenticationFailed is returned when the underlying provider rejects the authentication
	// attempt due to a client-side reason (e.g. invalid credentials).
	ErrorAuthenticationFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.authentication_failed",
			DefaultValue: "Authentication failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.authentication_failed_description",
			DefaultValue: "The authentication attempt failed",
		},
	}

	// ErrorEnrollmentFailed is returned when the underlying provider rejects the enrollment
	// attempt due to a client-side reason (e.g. invalid credential data).
	ErrorEnrollmentFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.enrollment_failed",
			DefaultValue: "Enrollment failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.enrollment_failed_description",
			DefaultValue: "The enrollment attempt failed",
		},
	}

	// ErrorGetAttributesClientError is returned when the underlying provider rejects the
	// attribute fetch due to a client-side reason (e.g. invalid or expired token).
	ErrorGetAttributesClientError = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.failed_to_get_attributes",
			DefaultValue: "Failed to get attributes",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.failed_to_get_attributes_description",
			DefaultValue: "The attribute fetch was rejected by the provider",
		},
	}

	// ErrorUserNotFound is returned when the underlying provider indicates no user was found
	// matching the provided identifiers.
	ErrorUserNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.user_not_found",
			DefaultValue: "User not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.user_not_found_description",
			DefaultValue: "No user found matching the provided identifiers",
		},
	}

	// ErrorInvalidRequest is returned when the underlying provider rejects the authentication
	// request as invalid.
	ErrorInvalidRequest = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.invalid_request",
			DefaultValue: "Invalid request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.invalid_request_description",
			DefaultValue: "The authentication request is invalid",
		},
	}

	// ErrorAmbiguousUser is returned when the underlying provider finds multiple users
	// matching the provided identifiers.
	ErrorAmbiguousUser = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.ambiguous_user",
			DefaultValue: "Ambiguous user",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.ambiguous_user_description",
			DefaultValue: "Multiple users found matching the provided identifiers",
		},
	}

	// ErrorGetEntityReferenceClientError is returned when the underlying provider rejects the
	// entity reference fetch due to a client-side reason.
	ErrorGetEntityReferenceClientError = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.get_entity_reference_client_error",
			DefaultValue: "Failed to get entity reference",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.get_entity_reference_client_error_description",
			DefaultValue: "The entity reference fetch was rejected by the provider",
		},
	}

	// ErrorSubjectNotAllowed is returned when the authenticated entity's category and type are not
	// accepted as a subject by the application/agent driving the authentication.
	ErrorSubjectNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.subject_not_allowed",
			DefaultValue: "Subject not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.subject_not_allowed_description",
			DefaultValue: "The authenticated subject is not allowed to sign in to this application",
		},
	}

	// ErrorLinkAccountFailed is returned when the provider rejects recording a federated
	// identity link for a client-side reason other than not supporting the operation.
	ErrorLinkAccountFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.link_account_failed",
			DefaultValue: "Failed to link account",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.link_account_failed_description",
			DefaultValue: "The account could not be linked to the user",
		},
	}

	// ErrorAccountLocked is returned when authentication is refused because the account is locked.
	ErrorAccountLocked = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.account_locked",
			DefaultValue: "Account locked",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.account_locked_description",
			DefaultValue: "Sign-in is locked. Try again later or contact an administrator.",
		},
	}

	// ErrorAccountSuspended is returned when authentication is refused because the account is suspended.
	ErrorAccountSuspended = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.account_suspended",
			DefaultValue: "Account suspended",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.account_suspended_description",
			DefaultValue: "This account is suspended. Contact an administrator",
		},
	}
	// ErrorFederatedSyncFailed is the error returned when a federated sign-in cannot be synced to the
	// account holding its link.
	ErrorFederatedSyncFailed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1015",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.federated_sync_failed",
			DefaultValue: "Federated sync failed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.federated_sync_failed_description",
			DefaultValue: "The account could not be updated with the identity provider's data",
		},
	}
	// ErrorTokenRequestRejected is returned when a federated identity provider rejects the token request.
	ErrorTokenRequestRejected = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-MGR-1016",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnmgrservice.token_request_rejected",
			DefaultValue: "Token request rejected",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.authnmgrservice.token_request_rejected_description",
			DefaultValue: "The identity provider rejected the token request. Check the connection's client " +
				"credentials, or sign in again",
		},
	}
)

// errNilEventBus is returned when the manager is initialized without the event bus it audits on.
var errNilEventBus = errors.New("the authn provider manager needs an event bus")
