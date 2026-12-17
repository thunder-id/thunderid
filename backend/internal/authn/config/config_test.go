// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
)

type ConfigTestSuite struct {
	suite.Suite
}

func TestConfigTestSuite(t *testing.T) {
	suite.Run(t, new(ConfigTestSuite))
}

func (s *ConfigTestSuite) SetupTest() {
	config.ResetServerRuntime()
}

func (s *ConfigTestSuite) TearDownTest() {
	config.ResetServerRuntime()
}

func (s *ConfigTestSuite) initRuntime(cfg *config.Config) {
	s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(), cfg))
}

func (s *ConfigTestSuite) TestFromServerRuntime() {
	enabled := true
	s.initRuntime(&config.Config{
		Server: engineconfig.ServerConfig{
			ProductName:    "Acme IAM",
			SecurityConfig: engineconfig.SecurityConfig{DirectAuthSecret: "test-secret"},
		},
		DirectAPI: config.DirectAPIConfig{Enabled: &enabled},
	})

	result := FromServerRuntime()

	s.Equal("test-secret", result.DirectAuthSecret)
	s.True(result.DirectAPIEnabled)
	s.Equal("Acme IAM", result.ProductName)
}

func (s *ConfigTestSuite) TestFromServerRuntime_DirectAPIDisabled() {
	disabled := false
	s.initRuntime(&config.Config{DirectAPI: config.DirectAPIConfig{Enabled: &disabled}})

	s.False(FromServerRuntime().DirectAPIEnabled)
}

func (s *ConfigTestSuite) TestFromServerRuntime_Unset() {
	s.initRuntime(&config.Config{})

	result := FromServerRuntime()

	s.Empty(result.DirectAuthSecret)
	s.False(result.DirectAPIEnabled, "unset falls back to false; default.json supplies true")
	s.Empty(result.TOTP.Issuer)
	s.Equal(300, result.TOTP.EnrollmentValidityPeriodSeconds, "unset falls back to the default.json value")
	s.Equal(5, result.TOTP.EnrollmentMaxAttempts, "unset falls back to the default.json value")
}

func (s *ConfigTestSuite) TestFromServerRuntime_TOTP() {
	s.initRuntime(&config.Config{TOTP: config.TOTPConfig{
		Issuer:     "Acme Corp",
		Enrollment: config.TOTPEnrollmentConfig{ValidityPeriodSeconds: 600, MaxAttempts: 3},
	}})

	result := FromServerRuntime().TOTP

	s.Equal("Acme Corp", result.Issuer)
	s.Equal(600, result.EnrollmentValidityPeriodSeconds)
	s.Equal(3, result.EnrollmentMaxAttempts)
}

func (s *ConfigTestSuite) TestFromServerRuntime_TOTPIssuer() {
	for name, tc := range map[string]struct {
		issuer string
		want   string
	}{
		"configured":       {"Acme Corp", "Acme Corp"},
		"padded":           {"  Acme Corp  ", "Acme Corp"},
		"empty":            {"", "Acme IAM"},
		"only white space": {"   ", "Acme IAM"},
	} {
		s.Run(name, func() {
			config.ResetServerRuntime()
			s.initRuntime(&config.Config{
				Server: engineconfig.ServerConfig{ProductName: "Acme IAM"},
				TOTP:   config.TOTPConfig{Issuer: tc.issuer},
			})

			s.Equal(tc.want, FromServerRuntime().TOTP.Issuer)
		})
	}
}

func (s *ConfigTestSuite) TestValidate() {
	valid := TOTPConfig{EnrollmentValidityPeriodSeconds: 300, EnrollmentMaxAttempts: 5}
	cases := map[string]struct {
		change  func(c *TOTPConfig)
		wantErr string
	}{
		"defaults": {func(*TOTPConfig) {}, ""},
		"upper bounds": {func(c *TOTPConfig) {
			c.EnrollmentValidityPeriodSeconds, c.EnrollmentMaxAttempts = 3600, 20
		}, ""},
		"lower bounds": {func(c *TOTPConfig) {
			c.EnrollmentValidityPeriodSeconds, c.EnrollmentMaxAttempts = 1, 1
		}, ""},
		"issuer at the limit":        {func(c *TOTPConfig) { c.Issuer = strings.Repeat("é", 100) }, ""},
		"issuer padded to the limit": {func(c *TOTPConfig) { c.Issuer = " " + strings.Repeat("a", 100) + " " }, ""},
		"issuer too long": {func(c *TOTPConfig) { c.Issuer = strings.Repeat("a", 101) },
			"totp.issuer must be at most 100 characters"},
		"negative validity": {func(c *TOTPConfig) { c.EnrollmentValidityPeriodSeconds = -1 },
			"totp.enrollment.validity_period_seconds must be between 1 and 3600, got -1"},
		"validity too long": {func(c *TOTPConfig) { c.EnrollmentValidityPeriodSeconds = 3601 },
			"totp.enrollment.validity_period_seconds must be between 1 and 3600, got 3601"},
		"negative attempts": {func(c *TOTPConfig) { c.EnrollmentMaxAttempts = -1 },
			"totp.enrollment.max_attempts must be between 1 and 20, got -1"},
		"too many attempts": {func(c *TOTPConfig) { c.EnrollmentMaxAttempts = 21 },
			"totp.enrollment.max_attempts must be between 1 and 20, got 21"},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			totp := valid
			tc.change(&totp)

			err := Config{TOTP: totp}.Validate()

			if tc.wantErr == "" {
				s.NoError(err)
				return
			}
			s.EqualError(err, tc.wantErr)
		})
	}
}
