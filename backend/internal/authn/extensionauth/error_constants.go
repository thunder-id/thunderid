// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package extensionauth

import (
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// Client errors for extension authentication.
var (
	// ErrorEmptyConnectionID is returned when a verified identity names no connection.
	ErrorEmptyConnectionID = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTH-EXT-1001",
		Error: tidcommon.I18nMessage{
			Key:          "error.authextensionservice.empty_connection_id",
			DefaultValue: "Connection id is empty",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.authextensionservice.empty_connection_id_description",
			DefaultValue: "The verified identity names no connection to sign in through. Configure a connection " +
				"on the step",
		},
	}
	// ErrorConnectionNotFound is returned when the connection does not exist or is of another type, so a
	// connection of one kind cannot be called as the other.
	ErrorConnectionNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "AUTH-EXT-1002",
		Error: tidcommon.I18nMessage{
			Key:          "error.authextensionservice.connection_not_found",
			DefaultValue: "Connection not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.authextensionservice.connection_not_found_description",
			DefaultValue: "The step's connection was deleted or is of the other custom type. Select an " +
				"Authentication endpoint (Custom) connection for an authentication step, or an Identity Provider " +
				"(Custom) connection for a federation step",
		},
	}
)
