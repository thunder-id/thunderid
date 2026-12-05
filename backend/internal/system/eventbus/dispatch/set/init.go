// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package set is the "set" adapter of event dispatch: the generic contract. It sends each event as Security
// Event Tokens (RFC 8417, pushed as in RFC 8935) signed with the server's token signing key, so a receiver
// verifies them with the JWKS it already trusts. Each entry names the token claim it matches,
// so a receiver needs no ThunderID-specific knowledge.
package set

import (
	"github.com/thunder-id/thunderid/internal/system/eventbus/dispatch"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
)

// Initialize returns the "set" adapter, which signs its tokens with jwtService, names the token revocation
// event with tokenRevocationEventType, and writes issuer, the issuer of the revoked tokens, in every entry.
func Initialize(
	jwtService jwt.JWTServiceInterface, tokenRevocationEventType, issuer string,
) dispatch.AdapterInterface {
	return newAdapter(jwtService, tokenRevocationEventType, issuer)
}
