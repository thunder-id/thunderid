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
	strings.ToLower(serverconst.ContentTypeHeaderName):      {},
	strings.ToLower(serverconst.HostHeaderName):             {},
	strings.ToLower(serverconst.ContentLengthHeaderName):    {},
	strings.ToLower(serverconst.TransferEncodingHeaderName): {},
	strings.ToLower(serverconst.ConnectionHeaderName):       {},
	strings.ToLower(serverconst.TEHeaderName):               {},
	strings.ToLower(serverconst.TrailerHeaderName):          {},
	strings.ToLower(serverconst.UpgradeHeaderName):          {},
	strings.ToLower(serverconst.KeepAliveHeaderName):        {},
	strings.ToLower(serverconst.ExpectHeaderName):           {},
}

// IsClientManagedHeaderName reports whether name, in any case, is a header the HTTP client manages,
// such as Host or Content-Length, which an outbound connection may not set as a static header.
func IsClientManagedHeaderName(name string) bool {
	_, managed := clientManagedHeaderNames[strings.ToLower(strings.TrimSpace(name))]
	return managed
}
