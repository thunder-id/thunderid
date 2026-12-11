// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpauth

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thunder-id/thunderid/internal/system/outboundauth"
)

func TestIsCredentialHeaderName(t *testing.T) {
	for _, name := range []string{
		"Authorization", "proxy-authorization", "COOKIE", "API-Key", "x-api-key", "X-Auth-Token", "X-Access-Token",
		" Authorization ",
	} {
		assert.True(t, IsCredentialHeaderName(name), name)
	}
	for _, name := range []string{"X-Tenant", "Content-Type", "Host", "Accept", ""} {
		assert.False(t, IsCredentialHeaderName(name), name)
	}
}

func TestAuthenticationHeaderNames(t *testing.T) {
	assert.Equal(t, map[string]bool{"authorization": true},
		AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeBasic}))
	assert.Equal(t, map[string]bool{"authorization": true},
		AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeBearer}))
	assert.Equal(t, map[string]bool{"x-tenant-key": true, "x-region-key": true},
		AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeAPIKey,
			Properties: map[string]string{"X-Tenant-Key": "a", "X-Region-Key": "b"}}))
	assert.Empty(t, AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeNone}))
}
