// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authzen

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

var (
	// ErrorInvalidRequestFormat is returned when the request JSON is malformed.
	ErrorInvalidRequestFormat = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_request_format",
			DefaultValue: "Invalid request format",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_request_format_description",
			DefaultValue: "The request body is malformed or contains invalid data",
		},
	}
	// ErrorMissingSubject is returned when subject id is not provided.
	ErrorMissingSubject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_subject",
			DefaultValue: "Missing subject",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_subject_description",
			DefaultValue: "Subject id is required",
		},
	}
	// ErrorMissingResource is returned when resource type is not provided.
	ErrorMissingResource = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_resource",
			DefaultValue: "Missing resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_resource_description",
			DefaultValue: "Resource type is required",
		},
	}
	// ErrorMissingResourceID is returned when resource id is not provided.
	ErrorMissingResourceID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_resource_id",
			DefaultValue: "Missing resource id",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_resource_id_description",
			DefaultValue: "Resource id is required",
		},
	}
	// ErrorMissingAction is returned when action name is not provided.
	ErrorMissingAction = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_action",
			DefaultValue: "Missing action",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_action_description",
			DefaultValue: "Action name is required",
		},
	}
	// ErrorMissingEvaluations is returned when batch request has no evaluations.
	ErrorMissingEvaluations = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_evaluations",
			DefaultValue: "Missing evaluations",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.missing_evaluations_description",
			DefaultValue: "At least one evaluation is required",
		},
	}
	// ErrorInvalidSubject is returned when subject type does not match subject id.
	ErrorInvalidSubject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_subject",
			DefaultValue: "Invalid subject",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_subject_description",
			DefaultValue: "Subject id does not match subject type",
		},
	}
	// ErrorInvalidAction is returned when action is not registered on the resource server.
	ErrorInvalidAction = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_action",
			DefaultValue: "Invalid action",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_action_description",
			DefaultValue: "Action name is not registered on the resource server",
		},
	}
	// ErrorInvalidResource is returned when resource type does not resolve to a resource server.
	ErrorInvalidResource = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_resource",
			DefaultValue: "Invalid resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_resource_description",
			DefaultValue: "Resource type is not registered as a resource server",
		},
	}
	// ErrorInvalidEvaluationsSemantic is returned when a batch request names an unknown evaluations_semantic.
	ErrorInvalidEvaluationsSemantic = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AZN-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.authzen.invalid_evaluations_semantic",
			DefaultValue: "Invalid evaluations semantic",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.authzen.invalid_evaluations_semantic_description",
			DefaultValue: "The evaluations_semantic option must be execute_all, deny_on_first_deny or " +
				"permit_on_first_permit",
		},
	}
)
