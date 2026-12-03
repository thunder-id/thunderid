// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package extensionauth

import "github.com/thunder-id/thunderid/internal/connection/httpconnection"

// ResolvedFederationConnection is an Identity Provider (Custom) connection ready to call. Each endpoint carries
// the authorization header of the connection's credential for its own URL.
type ResolvedFederationConnection struct {
	// Initiate is the endpoint that starts a sign-in.
	Initiate *httpconnection.ResolvedHTTPConnection
	// Authenticate is the endpoint that authenticates the result of the sign-in.
	Authenticate *httpconnection.ResolvedHTTPConnection
}
