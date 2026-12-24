// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package entity

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

type TOTPEnrollmentTestSuite struct {
	suite.Suite
	ctx      context.Context
	provider *totpEnrollmentProviderMock
	svc      *entityService
}

func TestTOTPEnrollmentTestSuite(t *testing.T) {
	suite.Run(t, new(TOTPEnrollmentTestSuite))
}

func (s *TOTPEnrollmentTestSuite) SetupTest() {
	s.ctx = context.Background()
	s.provider = newTotpEnrollmentProviderMock(s.T())
	s.svc = &entityService{totpEnrollment: s.provider}
}

// The server binds the authenticator app service once it exists; a service that cannot take it is reported.
func (s *TOTPEnrollmentTestSuite) TestSetTOTPEnrollmentProvider() {
	service := &entityService{}

	s.NoError(SetTOTPEnrollmentProvider(service, s.provider))
	s.Same(s.provider, service.totpEnrollment)
	s.Error(SetTOTPEnrollmentProvider(NewEntityServiceInterfaceMock(s.T()), s.provider))
	s.Error(SetTOTPEnrollmentProvider(nil, s.provider))
}

func (s *TOTPEnrollmentTestSuite) TestEnrollmentGoesThroughTheProvider() {
	enrollment := &TOTPEnrollment{Enrolled: true, EnrolledAt: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	start := &TOTPEnrollmentStart{URI: "otpauth://totp/Acme", Secret: "JBSWY3DP", ExpiresIn: 300}
	s.provider.EXPECT().GetTOTPEnrollment(s.ctx, "e1").Return(enrollment, nil).Once()
	s.provider.EXPECT().StartTOTPEnrollment(s.ctx, "e1").Return(start, nil).Once()
	s.provider.EXPECT().FinishTOTPEnrollment(s.ctx, "e1", "492039").Return(ErrInvalidTOTPCode).Once()
	s.provider.EXPECT().DiscardTOTPEnrollment(s.ctx, "e1").Once()

	got, err := s.svc.GetTOTPEnrollment(s.ctx, "e1")
	s.Require().NoError(err)
	s.Same(enrollment, got)
	started, err := s.svc.StartTOTPEnrollment(s.ctx, "e1")
	s.Require().NoError(err)
	s.Same(start, started)
	s.ErrorIs(s.svc.FinishTOTPEnrollment(s.ctx, "e1", "492039"), ErrInvalidTOTPCode)
	s.svc.DiscardTOTPEnrollment(s.ctx, "e1")
}
