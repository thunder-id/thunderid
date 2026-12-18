// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package http

import (
	"strings"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
)

// clientManagedHeaderNames are the headers the HTTP client sets from the request itself, keyed in
// lower case, so a configured header must not set them.
var clientManagedHeaderNames = map[string]struct{}{
	strings.ToLower(serverconst.ContentTypeHeaderName): {},
	strings.ToLower(serverconst.HostHeaderName):        {},
	"content-length":    {},
	"transfer-encoding": {},
	"connection":        {},
	"te":                {},
	"trailer":           {},
	"upgrade":           {},
	"keep-alive":        {},
	"expect":            {},
}

// IsClientManagedHeaderName reports whether name, in any case, is a header the HTTP client manages,
// such as Host or Content-Length, which an outbound connection may not set as a static header.
func IsClientManagedHeaderName(name string) bool {
	_, managed := clientManagedHeaderNames[strings.ToLower(strings.TrimSpace(name))]
	return managed
}
