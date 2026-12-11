// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpauth

import (
	"strings"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
)

// Names of the credential headers that have no shared constant.
const (
	headerXAPIKey      = "X-Api-Key"      // #nosec G101 -- header name, not a secret
	headerXAuthToken   = "X-Auth-Token"   // #nosec G101 -- header name, not a secret
	headerXAccessToken = "X-Access-Token" // #nosec G101 -- header name, not a secret
)

// credentialHeaderNames are the header names that commonly carry credentials, keyed in lower case.
// A connection sets them through its authentication, where they are protected, never as a static
// header.
var credentialHeaderNames = lowerCaseSet(
	serverconst.AuthorizationHeaderName, serverconst.ProxyAuthorizationHeaderName, serverconst.CookieHeaderName,
	serverconst.APIKeyHeaderName, headerXAPIKey, headerXAuthToken, headerXAccessToken,
)

// IsCredentialHeaderName reports whether name, in any case, is a header that commonly carries
// credentials, which an outbound connection may not set as a static header.
func IsCredentialHeaderName(name string) bool {
	_, credential := credentialHeaderNames[strings.ToLower(strings.TrimSpace(name))]
	return credential
}

// AuthenticationHeaderNames returns the lower-cased names of the headers the authentication sets
// on a request: Authorization for basic and bearer, and each configured header for api_key.
func AuthenticationHeaderNames(config outboundauth.Config) map[string]bool {
	switch config.Type {
	case outboundauth.TypeBearer, outboundauth.TypeBasic:
		return map[string]bool{strings.ToLower(serverconst.AuthorizationHeaderName): true}
	case outboundauth.TypeAPIKey:
		names := make(map[string]bool, len(config.Properties))
		for name := range config.Properties {
			names[strings.ToLower(strings.TrimSpace(name))] = true
		}
		return names
	default:
		return nil
	}
}

// lowerCaseSet returns the given values as a set keyed in lower case.
func lowerCaseSet(values ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[strings.ToLower(value)] = struct{}{}
	}
	return set
}
