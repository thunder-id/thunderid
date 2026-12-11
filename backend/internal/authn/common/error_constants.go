// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// API errors

// APIErrorInvalidRequestFormat is returned when the request body is malformed.
var APIErrorInvalidRequestFormat = apierror.ErrorResponse{
	Code: "AUTHN-1000",
	Message: tidcommon.I18nMessage{
		Key:          "error.authncredservice.invalid_request_format",
		DefaultValue: "Invalid request format",
	},
	Description: tidcommon.I18nMessage{
		Key:          "error.authncredservice.invalid_request_format_description",
		DefaultValue: "The request body is malformed or contains invalid data",
	},
}

// Client errors for the service
var (
	// ErrorInvalidIDPID is the error returned when the provided IDP ID is invalid.
	ErrorInvalidIDPID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_idp_id",
			DefaultValue: "Invalid identity provider ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_idp_id_description",
			DefaultValue: "The provided identity provider ID is invalid or empty",
		},
	}
	// ErrorClientErrorWhileRetrievingIDP is the error returned when there is a client error while retrieving the IDP.
	ErrorClientErrorWhileRetrievingIDP = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.error_retrieving_idp",
			DefaultValue: "Error retrieving identity provider",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.error_retrieving_idp_description",
			DefaultValue: "An error occurred while retrieving the identity provider",
		},
	}
	// ErrorInvalidIDPType is the error returned when the provided IDP type is invalid.
	ErrorInvalidIDPType = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_idp_type",
			DefaultValue: "Invalid identity provider type",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_idp_type_description",
			DefaultValue: "The requested identity provider type is invalid",
		},
	}
	// ErrorEmptySessionToken is the error returned when the provided session token is invalid.
	ErrorEmptySessionToken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.empty_session_token",
			DefaultValue: "Empty session token",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.empty_session_token_description",
			DefaultValue: "The provided session token is empty",
		},
	}
	// ErrorEmptyAuthCode is the error returned when the provided authorization code is empty.
	ErrorEmptyAuthCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.empty_auth_code",
			DefaultValue: "Empty authorization code",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.empty_auth_code_description",
			DefaultValue: "The provided authorization code is empty",
		},
	}
	// ErrorInvalidSessionToken is the error returned when the provided session token is invalid.
	ErrorInvalidSessionToken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_session_token",
			DefaultValue: "Invalid session token",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_session_token_description",
			DefaultValue: "The provided session token is invalid or has expired",
		},
	}
	// ErrorSubClaimNotFound is the error returned when the 'sub' claim is not found in the ID token.
	ErrorSubClaimNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.sub_claim_not_found",
			DefaultValue: "user subject not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.sub_claim_not_found_description",
			DefaultValue: "The 'sub' claim is not found in the ID token claims",
		},
	}
	// ErrorUserNotFound is the error when no user is found with the provided attributes.
	ErrorUserNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.user_not_found",
			DefaultValue: "User not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.user_not_found_description",
			DefaultValue: "No user found with the provided attributes",
		},
	}
	// ErrorInvalidAssertion is the error returned when the provided assertion token is invalid.
	ErrorInvalidAssertion = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_assertion",
			DefaultValue: "Invalid assertion",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.invalid_assertion_description",
			DefaultValue: "The provided assertion token is invalid",
		},
	}
	// ErrorAssertionSubjectMismatch is the error returned when the assertion subject doesn't match
	// the authenticated user.
	ErrorAssertionSubjectMismatch = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.assertion_subject_mismatch",
			DefaultValue: "Assertion subject mismatch",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.assertion_subject_mismatch_description",
			DefaultValue: "The subject in the assertion does not match the authenticated user",
		},
	}
	// ErrorAccountLocked is the error returned when authentication is refused because the account is
	// locked.
	ErrorAccountLocked = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1011",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.account_locked",
			DefaultValue: "Account locked",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.account_locked_description",
			DefaultValue: "Sign-in is locked. Try again later or contact an administrator.",
		},
	}
	// ErrorAccountSuspended is the error returned when authentication is refused because the account is
	// suspended.
	ErrorAccountSuspended = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1012",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.account_suspended",
			DefaultValue: "Account suspended",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.account_suspended_description",
			DefaultValue: "This account is suspended. Contact an administrator",
		},
	}
	// ErrorAccountExpired is the error returned when an operation is refused because the account's
	// lifespan has ended.
	ErrorAccountExpired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.account_expired",
			DefaultValue: "Account expired",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authnservice.account_expired_description",
			DefaultValue: "This account's lifespan has ended. Contact an administrator",
		},
	}
	// ErrorTokenRequestRejected is the error returned when the identity provider's token endpoint rejects
	// the authorization code exchange.
	ErrorTokenRequestRejected = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTHN-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.authnservice.token_request_rejected",
			DefaultValue: "Token request rejected",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.authnservice.token_request_rejected_description",
			DefaultValue: "The identity provider rejected the token request. Check the connection's client " +
				"credentials, or sign in again",
		},
	}
)
