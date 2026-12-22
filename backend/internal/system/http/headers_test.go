// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package http

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type HeadersTestSuite struct {
	suite.Suite
}

func TestHeadersSuite(t *testing.T) {
	suite.Run(t, new(HeadersTestSuite))
}

func (s *HeadersTestSuite) TestIsClientManagedHeaderName() {
	for _, name := range []string{
		"Content-Type", "host", "Content-Length", "Transfer-Encoding", "Connection", "te", "Trailer", "Upgrade",
		"Keep-Alive", "Expect", " Host ",
	} {
		s.True(IsClientManagedHeaderName(name), name)
	}
	for _, name := range []string{"X-Tenant", "Authorization", "Accept", ""} {
		s.False(IsClientManagedHeaderName(name), name)
	}
}
