// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpauth

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type EndpointTestSuite struct {
	suite.Suite
}

func TestEndpointTestSuite(t *testing.T) {
	suite.Run(t, new(EndpointTestSuite))
}

func (s *EndpointTestSuite) TestValidHost() {
	for _, host := range []string{"risk.example.com", "localhost", "risk-engine", "my_service", "10.0.0.1",
		"::1", "risk.example.com."} {
		s.True(isValidHost(host), host)
	}
	for _, host := range []string{"", "risk..example.com", "-risk.com", "risk-.com", "risk example.com",
		"rïsk.com", "fe80::1%en0", ".risk.com"} {
		s.False(isValidHost(host), host)
	}
}

func (s *EndpointTestSuite) TestParseEndpointURL() {
	for _, raw := range []string{"https://risk.example.com/process", "http://localhost:8080", "https://[::1]:443"} {
		_, ok := ParseEndpointURL(raw)
		s.True(ok, raw)
	}
	for _, raw := range []string{"ftp://risk.example.com", "https://user:pw@risk.example.com", "https://risk.com:0",
		"https://risk.com:70000", "https://risk.com:port", "https://", "/relative", "https://bad host"} {
		_, ok := ParseEndpointURL(raw)
		s.False(ok, raw)
	}
}

func (s *EndpointTestSuite) TestIsLoopbackHost() {
	for _, host := range []string{"localhost", "LocalHost", "127.0.0.1", "127.1.2.3", "::1"} {
		s.True(IsLoopbackHost(host), host)
	}
	for _, host := range []string{"example.com", "10.0.0.1", ""} {
		s.False(IsLoopbackHost(host), host)
	}
}

func (s *EndpointTestSuite) TestSameOrigin() {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{"same", "https://a.example.com/x", "https://a.example.com/y?q=1", true},
		{"default https port", "https://a.example.com/x", "https://a.example.com:443/x", true},
		{"default http port", "http://a.example.com/x", "http://a.example.com:80/x", true},
		{"host case", "https://A.example.com/x", "https://a.EXAMPLE.com/x", true},
		{"scheme case", "HTTPS://a.example.com/x", "https://a.example.com/x", true},
		{"ipv6 default port", "https://[::1]/x", "https://[::1]:443/x", true},
		{"leading zero port", "https://a.example.com:0443/x", "https://a.example.com/x", true},
		{"host", "https://a.example.com/x", "https://b.example.com/x", false},
		{"subdomain", "https://a.example.com/x", "https://a.example.com.evil.net/x", false},
		{"port", "https://a.example.com/x", "https://a.example.com:8443/x", false},
		{"scheme", "http://a.example.com/x", "https://a.example.com/x", false},
		{"scheme with explicit ports", "http://a.example.com:443/x", "https://a.example.com:443/x", false},
		{"unparsable", "https://a.example.com/x", "://", false},
		{"both unparsable", "://", "://", false},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.Equal(tc.want, SameOrigin(tc.a, tc.b))
		})
	}
}
