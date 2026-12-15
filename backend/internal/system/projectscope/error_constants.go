// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package projectscope

import (
	"unicode/utf8"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Error codes the project service returns when it checks a resource placed in a project.
// Services on either plane match them here, without linking the Control Plane only project package.
const (
	// ProjectNotFoundErrorCode is returned when no project exists with the given ID.
	ProjectNotFoundErrorCode = "PRJ-1002"
	// OUNotInProjectErrorCode is returned when the organization unit of a resource in a project does not exist.
	OUNotInProjectErrorCode = "PRJ-1010"
	// TypeNotManagedErrorCode is returned when the project does not manage the resource's type.
	TypeNotManagedErrorCode = "PRJ-1017"
)

// ErrorTypeNotManaged is the error returned when a resource is placed in a project that does not manage its
// type. The project service returns it, and an import dry run reports it for a project the same import creates.
var ErrorTypeNotManaged = tidcommon.ServiceError{
	Type: tidcommon.ClientErrorType,
	Code: TypeNotManagedErrorCode,
	Error: tidcommon.I18nMessage{
		Key:          "error.projectservice.type_not_managed",
		DefaultValue: "The project does not manage this resource type",
	},
	ErrorDescription: tidcommon.I18nMessage{
		Key:          "error.projectservice.type_not_managed_description",
		DefaultValue: "Add the resource type to the project's managed types first",
	},
}

// MaxProjectIDLength is the length of a PROJECT_ID column. A longer project ID names no project.
const MaxProjectIDLength = 36

// ProjectIDTooLong reports whether a project ID is longer than a PROJECT_ID column holds, counted in
// characters.
func ProjectIDTooLong(projectID string) bool {
	return utf8.RuneCountInString(projectID) > MaxProjectIDLength
}
