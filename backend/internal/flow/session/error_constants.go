// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

var (
	// errVersionConflict is returned by Update when the optimistic-lock version no longer
	// matches (the row was updated concurrently or no longer exists).
	errVersionConflict = errors.New("session version conflict")

	// errSessionContextTooLarge is returned when a serialized session context exceeds
	// MaxSessionContextBytes. The bounded snapshot keeps the sibling row small.
	errSessionContextTooLarge = errors.New("session context exceeds maximum size")

	// errSessionEnded is returned when a session ended before a participant could be recorded in it.
	errSessionEnded = errors.New("session ended before the participant was recorded")

	// errNilEventBus is returned by Initialize when it is given no event bus to audit on.
	errNilEventBus = errors.New("the session service needs an event bus")
)

var (
	// ErrorInvalidListFilter is returned unless exactly one of userId, agentId and appId is given.
	ErrorInvalidListFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_filter",
			DefaultValue: "Invalid session filter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_filter_description",
			DefaultValue: "Exactly one of the userId, agentId or appId query parameters is required",
		},
	}

	// ErrorInvalidLimit is returned when limit is not an integer between 1 and the maximum page size.
	ErrorInvalidLimit = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_limit",
			DefaultValue: "Invalid limit parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_limit_description",
			DefaultValue: "The limit parameter must be an integer between 1 and 100",
		},
	}

	// ErrorInvalidOffset is returned when offset is not a non-negative integer.
	ErrorInvalidOffset = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_offset",
			DefaultValue: "Invalid offset parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_offset_description",
			DefaultValue: "The offset parameter must be a non-negative integer",
		},
	}

	// errorInvalidRevokeFilter is returned when revoking a subject's sessions unless exactly one of userId and
	// agentId is given.
	errorInvalidRevokeFilter = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_revoke_filter",
			DefaultValue: "Invalid session filter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_revoke_filter_description",
			DefaultValue: "Exactly one of the userId or agentId query parameters is required",
		},
	}

	// ErrorInvalidExcludeCurrent is returned when excludeCurrent is not true or false.
	ErrorInvalidExcludeCurrent = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_exclude_current",
			DefaultValue: "Invalid excludeCurrent parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.invalid_exclude_current_description",
			DefaultValue: "The excludeCurrent parameter must be true or false",
		},
	}

	// ErrorCurrentSessionUnknown is returned when excludeCurrent is true but the caller's access token
	// does not identify the session it was issued in.
	ErrorCurrentSessionUnknown = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.current_session_unknown",
			DefaultValue: "Current session unknown",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.current_session_unknown_description",
			DefaultValue: "The access token does not identify the current session, so it cannot be kept",
		},
	}

	// ErrorDelegatedTokenNotAllowed is returned when a delegated token, issued to a client acting for the user,
	// tries to revoke the user's sessions.
	ErrorDelegatedTokenNotAllowed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "SSM-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.delegated_token_not_allowed",
			DefaultValue: "Delegated token not allowed",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.sessionmgt.delegated_token_not_allowed_description",
			DefaultValue: "A token issued to a client acting for the user cannot revoke the user's sessions",
		},
	}
)
