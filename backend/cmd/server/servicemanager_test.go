// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
)

type ServiceManagerTestSuite struct {
	suite.Suite
}

func TestServiceManagerTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceManagerTestSuite))
}

func (s *ServiceManagerTestSuite) TestRoutesTOTPToREST() {
	cases := []struct {
		name string
		cfg  config.RestConfig
		want bool
	}{
		{"REST provider off", config.RestConfig{CredentialTypes: []string{"totp"}}, false},
		{"other keys routed", config.RestConfig{Enabled: true, CredentialTypes: []string{"password", "otp"}}, false},
		{"totp routed", config.RestConfig{Enabled: true, CredentialTypes: []string{"password", "totp"}}, true},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.Equal(tc.want, routesTOTPToREST(tc.cfg))
		})
	}
}
