// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectsettings

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

var (
	// ErrorInvalidData is returned for a request body that cannot be read.
	ErrorInvalidData = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1001",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_data",
			DefaultValue: "Invalid VC settings data",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_data_description",
			DefaultValue: "The provided VC settings data is invalid",
		},
	}

	// ErrorInvalidID is returned for a missing or invalid settings record ID.
	ErrorInvalidID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1002",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_id",
			DefaultValue: "Invalid VC settings ID",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_id_description",
			DefaultValue: "The provided VC settings ID is invalid",
		},
	}

	// ErrorNotFound is returned when no settings record has the ID.
	ErrorNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1003",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.not_found",
			DefaultValue: "VC settings not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.not_found_description",
			DefaultValue: "The requested VC settings were not found",
		},
	}

	// ErrorAlreadyExists is returned when a settings record with the ID already exists.
	ErrorAlreadyExists = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1004",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.already_exists",
			DefaultValue: "VC settings already exist",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.already_exists_description",
			DefaultValue: "VC settings with the same ID already exist",
		},
	}

	// ErrorMissingSettings is returned when a settings record has no settings.
	ErrorMissingSettings = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1005",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.missing_settings",
			DefaultValue: "Missing settings",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.missing_settings_description",
			DefaultValue: "The settings are required and must be a JSON object",
		},
	}

	// ErrorInvalidSettings is returned for settings that fail validation. Its description names the reason.
	ErrorInvalidSettings = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1006",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_settings",
			DefaultValue: "Invalid VC settings",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_settings_description",
			DefaultValue: "The VC settings are invalid",
		},
	}

	// ErrorInvalidLimitValue is returned for a limit out of range.
	ErrorInvalidLimitValue = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1007",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_limit_value",
			DefaultValue: "Invalid limit value",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_limit_value_description",
			DefaultValue: "The limit is out of range",
		},
	}

	// ErrorInvalidOffsetValue is returned for a negative offset.
	ErrorInvalidOffsetValue = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1008",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_offset_value",
			DefaultValue: "Invalid offset value",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_offset_value_description",
			DefaultValue: "Offset must be a non-negative integer",
		},
	}

	// ErrorInvalidLimitParam is returned for a limit that is not a number.
	ErrorInvalidLimitParam = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1009",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_limit_param",
			DefaultValue: "Invalid limit parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_limit_param_description",
			DefaultValue: "The limit parameter must be an integer",
		},
	}

	// ErrorInvalidOffsetParam is returned for an offset that is not a number.
	ErrorInvalidOffsetParam = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1010",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_offset_param",
			DefaultValue: "Invalid offset parameter",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_offset_param_description",
			DefaultValue: "The offset parameter must be an integer",
		},
	}

	// ErrorCannotModifyDeclarativeResource is returned when changing a settings record loaded from a declarative
	// resource file.
	ErrorCannotModifyDeclarativeResource = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1011",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.cannot_modify_declarative",
			DefaultValue: "Cannot modify declarative resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.cannot_modify_declarative_description",
			DefaultValue: "The VC settings are declarative and cannot be modified or deleted",
		},
	}

	// ErrorInvalidProject is returned when the project a settings record names does not exist.
	ErrorInvalidProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1012",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_project",
			DefaultValue: "Invalid project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.invalid_project_description",
			DefaultValue: "No project exists with the given project ID",
		},
	}

	// ErrorProjectRequired is returned when a settings record names no project.
	ErrorProjectRequired = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1013",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.project_required",
			DefaultValue: "Project required",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.project_required_description",
			DefaultValue: "VC settings belong to a project. Set projectId to the project they belong to",
		},
	}

	// ErrorManagedSettings is returned when changing a settings record a control plane deployed. Only a deploy from
	// the control plane changes or removes it.
	ErrorManagedSettings = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1014",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.cannot_modify_managed",
			DefaultValue: "Cannot modify VC settings deployed by the control plane",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.cannot_modify_managed_description",
			DefaultValue: "The VC settings were deployed by the control plane and can only be changed there",
		},
	}

	// ErrorProjectHasSettings is returned when the project already has a settings record: a project has at most one.
	ErrorProjectHasSettings = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1015",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.project_has_settings",
			DefaultValue: "Project already has VC settings",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "openid4vcsettings.error.project_has_settings_description",
			DefaultValue: "A project has at most one set of VC settings. " +
				"Update the project's settings instead of creating another",
		},
	}

	// ErrorProjectImmutable is returned when an update names another project than the settings record's.
	ErrorProjectImmutable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "OVS-1016",
		Error: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.project_immutable",
			DefaultValue: "The project of VC settings is immutable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "openid4vcsettings.error.project_immutable_description",
			DefaultValue: "The project cannot change. Delete the VC settings and create new ones in the other project",
		},
	}
)

// errNilEventBus is returned when the service is initialized without the event bus it audits on.
var errNilEventBus = errors.New("the VC settings service needs an event bus")

// errNotFoundNoop is returned by deleteSettings for a settings record that does not exist. DeleteSettings turns it
// into a success, so it never reaches a caller.
var errNotFoundNoop = &tidcommon.ServiceError{
	Type: tidcommon.ClientErrorType,
	Code: ErrorNotFound.Code,
}

// errSettingsNotFound is returned by a store that holds no settings record with the ID or of the project.
var errSettingsNotFound = errors.New("VC settings not found")

// errCannotUpdateDeclarativeSettings is returned by the composite store for a declarative settings record.
var errCannotUpdateDeclarativeSettings = errors.New("cannot update declarative VC settings")

// errCannotDeleteDeclarativeSettings is returned by the composite store for a declarative settings record.
var errCannotDeleteDeclarativeSettings = errors.New("cannot delete declarative VC settings")

// errResultLimitExceededInCompositeMode is returned when a composite list exceeds its record limit.
var errResultLimitExceededInCompositeMode = errors.New("result limit exceeded in composite mode")
