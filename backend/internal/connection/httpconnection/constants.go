// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpconnection

const (
	defaultTimeoutMS = 10000
	maxTimeoutMS     = 20000

	// Bounds of the NAME and DESCRIPTION columns, in characters.
	maxNameLength        = 255
	maxDescriptionLength = 500

	urlSchemeHTTP    = "http"
	urlSchemeHTTPS   = "https"
	defaultPortHTTP  = "80"
	defaultPortHTTPS = "443"

	loggerComponentName = "HTTPConnectionService"
)
