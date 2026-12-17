// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"errors"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// errNilEventBus is returned when the service is initialized without the event bus it audits on.
var errNilEventBus = errors.New("the export service needs an event bus")

// Client errors for export operations.
var (
	// ErrorInvalidRequest is the error returned when an invalid export request is provided.
	ErrorInvalidRequest = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.invalid_request",
			DefaultValue: "Invalid export request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.invalid_request_description",
			DefaultValue: "The provided export request is invalid or malformed",
		},
	}

	// ErrorNoResourcesFound is the error returned when no valid resources are found for export.
	ErrorNoResourcesFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.no_resources_found",
			DefaultValue: "No resources found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.no_resources_found_description",
			DefaultValue: "No valid resources found for the provided identifiers",
		},
	}

	// ErrorDuplicateTemplateVariable is returned when two resources in one export claim the same
	// template variable. The export is refused rather than returned, because a bundle where two
	// resources share one variable imports both with the same value.
	ErrorDuplicateTemplateVariable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1003",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.duplicate_template_variable",
			DefaultValue: "Duplicate template variable",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.duplicate_template_variable_description",
			DefaultValue: "Two resources derive the same template variable, so both would import one value",
		},
	}

	// ErrorProjectsNotServed is the error returned when an export is limited to a project on a deployment
	// that serves no projects.
	ErrorProjectsNotServed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1004",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.projects_not_served",
			DefaultValue: "Projects are not served",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.projects_not_served_description",
			DefaultValue: "Only a control plane can limit an export to a project",
		},
	}

	// ErrorProjectNotFound is the error returned when an export is limited to a project that does not exist.
	ErrorProjectNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1005",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.project_not_found",
			DefaultValue: "Project not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.project_not_found_description",
			DefaultValue: "No project exists with the ID the export is limited to",
		},
	}

	// ErrorResourceNotInProject is the error returned when an export limited to a project names a resource
	// the project does not hold.
	ErrorResourceNotInProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1006",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.resource_not_in_project",
			DefaultValue: "Resource not in the project",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.resource_not_in_project_description",
			DefaultValue: "The {{param(type)}} {{param(id)}} does not belong to the project the export is limited to",
		},
	}

	// ErrorValueReferencesNeedManagementKey is returned when a caller other than the management API key
	// asks for value references. They are for a control plane capturing a version, which presents the key.
	ErrorValueReferencesNeedManagementKey = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1007",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.value_references_need_management_key",
			DefaultValue: "Value references need the management key",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.value_references_need_management_key_description",
			DefaultValue: "Only a caller presenting the management API key exports value references",
		},
	}

	// ErrorManagementKeyNeedsValueReferences is returned when the management API key asks for an export
	// that carries values. The key exports value references only, so it never reads a value.
	ErrorManagementKeyNeedsValueReferences = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1008",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.management_key_needs_value_references",
			DefaultValue: "The management key exports value references only",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.management_key_needs_value_references_description",
			DefaultValue: "Set options.valueReferences, since the management API key never reads a value",
		},
	}

	// ErrorForwardingNeedsToken is returned when an export asks for the default gateway on a call without
	// the caller's bearer token, such as one with the management API key: the default gateway is reached as
	// the caller.
	ErrorForwardingNeedsToken = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1009",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.forwarding_needs_token",
			DefaultValue: "The default gateway is reached with a bearer token only",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.exportservice.forwarding_needs_token_description",
			DefaultValue: "Export through the default gateway with a bearer token, " +
				"or leave throughDefaultGateway unset to export the Control Plane's own store",
		},
	}

	// ErrorDefaultGatewayDeniedExport is returned when the default gateway denies the caller an export a
	// control plane makes on their behalf.
	ErrorDefaultGatewayDeniedExport = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "EXP-1010",
		Error: tidcommon.I18nMessage{
			Key:          "error.exportservice.default_gateway_denied_export",
			DefaultValue: "The default gateway denied the export",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.exportservice.default_gateway_denied_export_description",
			DefaultValue: "You do not have permission to export from the default gateway",
		},
	}
)
