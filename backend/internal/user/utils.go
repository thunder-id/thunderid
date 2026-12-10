// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package user

import (
	"time"

	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/system/config"
)

// getSelfServiceMaxAge returns the maximum age in seconds of a sign-in for a self-service change that proves no
// current credential.
func getSelfServiceMaxAge() int64 {
	return int64(config.GetServerRuntime().Config.User.SelfService.MaxAuthenticationAge())
}

// selfTOTPEnrollmentOf returns the response for an authenticator app enrollment, with the RFC 3339 time it was set
// up when one is.
func selfTOTPEnrollmentOf(enrollment *entity.TOTPEnrollment) *SelfTOTPEnrollment {
	if !enrollment.Enrolled {
		return &SelfTOTPEnrollment{}
	}
	response := &SelfTOTPEnrollment{Enrolled: true}
	if !enrollment.EnrolledAt.IsZero() {
		response.EnrolledAt = enrollment.EnrolledAt.UTC().Format(time.RFC3339)
	}
	return response
}
