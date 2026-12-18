// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpauth

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/outboundauth"
)

type HeadersTestSuite struct {
	suite.Suite
}

func TestHeadersSuite(t *testing.T) {
	suite.Run(t, new(HeadersTestSuite))
}

func (s *HeadersTestSuite) TestIsCredentialHeaderName() {
	for _, name := range []string{
		"Authorization", "proxy-authorization", "COOKIE", "API-Key", "x-api-key", "X-Auth-Token", "X-Access-Token",
		" Authorization ",
	} {
		s.True(IsCredentialHeaderName(name), name)
	}
	for _, name := range []string{"X-Tenant", "Content-Type", "Host", "Accept", ""} {
		s.False(IsCredentialHeaderName(name), name)
	}
}

func (s *HeadersTestSuite) TestAuthenticationHeaderNames() {
	s.Equal(map[string]bool{"authorization": true},
		AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeBasic}))
	s.Equal(map[string]bool{"authorization": true},
		AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeBearer}))
	s.Equal(map[string]bool{"x-tenant-key": true, "x-region-key": true},
		AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeAPIKey,
			Properties: map[string]string{"X-Tenant-Key": "a", "X-Region-Key": "b"}}))
	s.Empty(AuthenticationHeaderNames(outboundauth.Config{Type: outboundauth.TypeNone}))
}
