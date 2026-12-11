// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package http

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsClientManagedHeaderName(t *testing.T) {
	for _, name := range []string{
		"Content-Type", "host", "Content-Length", "Transfer-Encoding", "Connection", "te", "Trailer", "Upgrade",
		"Keep-Alive", "Expect", " Host ",
	} {
		assert.True(t, IsClientManagedHeaderName(name), name)
	}
	for _, name := range []string{"X-Tenant", "Authorization", "Accept", ""} {
		assert.False(t, IsClientManagedHeaderName(name), name)
	}
}
