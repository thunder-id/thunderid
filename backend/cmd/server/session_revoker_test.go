// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/oauth/oauth2/revocation"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
)

// A compromised subject is revoked up to the cutoff, with the compromise reason, so a credential reset lets the
// subject sign in again.
func TestSessionCriteriaRevokerRevokesTheCompromisedSubject(t *testing.T) {
	cutoff := time.Now().UTC()
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(t)
	revoker.EXPECT().RevokeCriteriaBatch(mock.Anything, []revocation.CriteriaRevocation{{
		Criterion: revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: "user-1"},
		Mode:      revocation.RevocationModeBeforeAction,
		Cutoff:    cutoff,
		Reason:    revocation.RevocationReasonCredentialCompromised,
	}}).Return(nil).Once()

	require.NoError(t, sessionCriteriaRevoker{revoker: revoker}.RevokeCompromisedSubject(context.Background(),
		"user-1", cutoff))
}

func TestSessionCriteriaRevokerReportsAFailedSubjectRevocation(t *testing.T) {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(t)
	revoker.EXPECT().RevokeCriteriaBatch(mock.Anything, mock.Anything).Return(&tidcommon.InternalServerError).Once()

	err := sessionCriteriaRevoker{revoker: revoker}.RevokeCompromisedSubject(context.Background(), "user-1",
		time.Now().UTC())

	require.ErrorContains(t, err, tidcommon.InternalServerError.Code)
}
