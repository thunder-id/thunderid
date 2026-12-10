// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import "context"

// totpEnrollmentProvider enrolls an entity's authenticator app, keeping the pending enrollment under the entity.
// The authenticator app service implements it.
type totpEnrollmentProvider interface {
	GetTOTPEnrollment(ctx context.Context, entityID string) (*TOTPEnrollment, error)
	StartTOTPEnrollment(ctx context.Context, entityID string) (*TOTPEnrollmentStart, error)
	FinishTOTPEnrollment(ctx context.Context, entityID, code string) error
	DiscardTOTPEnrollment(ctx context.Context, entityID string)
}

// GetTOTPEnrollment reports whether the entity has an authenticator app enrolled, and since when.
func (s *entityService) GetTOTPEnrollment(ctx context.Context, entityID string) (*TOTPEnrollment, error) {
	return s.totpEnrollment.GetTOTPEnrollment(ctx, entityID)
}

// StartTOTPEnrollment starts enrolling an authenticator app for an entity that is not held and has none. Starting
// again replaces the pending enrollment.
func (s *entityService) StartTOTPEnrollment(ctx context.Context, entityID string) (*TOTPEnrollmentStart, error) {
	return s.totpEnrollment.StartTOTPEnrollment(ctx, entityID)
}

// FinishTOTPEnrollment stores the authenticator app of the entity's pending enrollment once code matches it.
func (s *entityService) FinishTOTPEnrollment(ctx context.Context, entityID, code string) error {
	return s.totpEnrollment.FinishTOTPEnrollment(ctx, entityID, code)
}

// DiscardTOTPEnrollment ends the entity's pending authenticator app enrollment, if any.
func (s *entityService) DiscardTOTPEnrollment(ctx context.Context, entityID string) {
	s.totpEnrollment.DiscardTOTPEnrollment(ctx, entityID)
}
