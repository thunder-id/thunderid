// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package config holds authentication-specific configuration injected at initialization.
package config

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/thunder-id/thunderid/internal/system/config"
)

// The authenticator app enrollment limits used for a value that is not positive, the same as default.json
// ships, so a configuration built without default.json still enrolls.
const (
	defaultTOTPEnrollmentValidityPeriodSeconds = 300
	defaultTOTPEnrollmentMaxAttempts           = 5
)

// The bounds the authenticator app configuration is validated against.
const (
	maxTOTPIssuerLength                    = 100
	maxTOTPEnrollmentValidityPeriodSeconds = 3600
	maxTOTPEnrollmentMaxAttempts           = 20
)

// Config holds the authentication service configuration.
type Config struct {
	// DirectAPIEnabled controls whether the Direct API endpoints are registered.
	DirectAPIEnabled bool
	// DirectAuthSecret gates the Direct API endpoints. An empty value blocks them.
	DirectAuthSecret string
	// ProductName is the product name the authentication MCP tools name in their text.
	ProductName string
	// TOTP is the authenticator app configuration.
	TOTP TOTPConfig
}

// TOTPConfig holds the authenticator app (TOTP) configuration.
type TOTPConfig struct {
	// Issuer is the name authenticator apps show for the entry. Empty uses the product name.
	Issuer string
	// EnrollmentValidityPeriodSeconds is how long a pending enrollment can be finished.
	EnrollmentValidityPeriodSeconds int
	// EnrollmentMaxAttempts is how many wrong codes a pending enrollment accepts before it is discarded.
	EnrollmentMaxAttempts int
}

// FromServerRuntime builds a Config from the server runtime.
func FromServerRuntime() Config {
	runtime := config.GetServerRuntime()
	totp := runtime.Config.TOTP
	return Config{
		DirectAuthSecret: runtime.Config.Server.SecurityConfig.DirectAuthSecret,
		DirectAPIEnabled: runtime.Config.DirectAPI.IsEnabled(),
		ProductName:      runtime.Config.Server.ProductName,
		TOTP: TOTPConfig{
			Issuer: totp.Issuer,
			EnrollmentValidityPeriodSeconds: orDefault(totp.Enrollment.ValidityPeriodSeconds,
				defaultTOTPEnrollmentValidityPeriodSeconds),
			EnrollmentMaxAttempts: orDefault(totp.Enrollment.MaxAttempts, defaultTOTPEnrollmentMaxAttempts),
		},
	}
}

// Validate checks the authenticator app configuration.
func (c Config) Validate() error {
	if utf8.RuneCountInString(strings.TrimSpace(c.TOTP.Issuer)) > maxTOTPIssuerLength {
		return fmt.Errorf("totp.issuer must be at most %d characters", maxTOTPIssuerLength)
	}
	if err := validateRange("totp.enrollment.validity_period_seconds", c.TOTP.EnrollmentValidityPeriodSeconds,
		maxTOTPEnrollmentValidityPeriodSeconds); err != nil {
		return err
	}
	return validateRange("totp.enrollment.max_attempts", c.TOTP.EnrollmentMaxAttempts,
		maxTOTPEnrollmentMaxAttempts)
}

// orDefault returns value, or fallback when value is zero, which is how an unset key reads.
func orDefault(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}

// validateRange refuses a value outside 1 to maximum.
func validateRange(key string, value, maximum int) error {
	if value < 1 || value > maximum {
		return fmt.Errorf("%s must be between 1 and %d, got %d", key, maximum, value)
	}
	return nil
}
