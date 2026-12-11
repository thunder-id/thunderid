// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpauth

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
