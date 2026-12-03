// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package totp

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Client errors for the authenticator app (TOTP) service.
var (
	// ErrorInvalidRequest is returned when a required value is missing.
	ErrorInvalidRequest = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "TOTP-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.totpservice.invalid_request",
			DefaultValue: "Invalid request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.totpservice.invalid_request_description",
			DefaultValue: "The user, and for a code check the code, are required",
		},
	}
	// ErrorUserNotFound is returned when the user does not exist.
	ErrorUserNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "TOTP-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.totpservice.user_not_found",
			DefaultValue: "User not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.totpservice.user_not_found_description",
			DefaultValue: "No user exists with the given ID",
		},
	}
	// ErrorAlreadyEnrolled is returned when the user already has an authenticator app enrolled.
	ErrorAlreadyEnrolled = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "TOTP-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.totpservice.already_enrolled",
			DefaultValue: "Authenticator app already enrolled",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.totpservice.already_enrolled_description",
			DefaultValue: "Remove the enrolled authenticator app before enrolling another",
		},
	}
	// ErrorNotEnrolled is returned when the user has no authenticator app enrolled.
	ErrorNotEnrolled = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "TOTP-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.totpservice.not_enrolled",
			DefaultValue: "Authenticator app not enrolled",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.totpservice.not_enrolled_description",
			DefaultValue: "The user has no authenticator app enrolled",
		},
	}
	// ErrorInvalidCode is returned for a wrong code and for a code already used, alike.
	ErrorInvalidCode = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "TOTP-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.totpservice.invalid_code",
			DefaultValue: "Invalid code",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.totpservice.invalid_code_description",
			DefaultValue: "Enter the current code from your authenticator app",
		},
	}
	// ErrorInvalidEnrollmentSession is returned when an enrollment session is missing, expired, already used,
	// out of attempts, or started for another user.
	ErrorInvalidEnrollmentSession = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "TOTP-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.totpservice.invalid_enrollment_session",
			DefaultValue: "Invalid enrollment session",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.totpservice.invalid_enrollment_session_description",
			DefaultValue: "The enrollment has expired or can no longer be finished. Start the enrollment again",
		},
	}
)
