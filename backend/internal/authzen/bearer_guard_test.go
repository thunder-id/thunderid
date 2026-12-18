// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authzen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/security"
)

type BearerGuardTestSuite struct {
	suite.Suite
}

func TestBearerGuardTestSuite(t *testing.T) {
	suite.Run(t, new(BearerGuardTestSuite))
}

func (suite *BearerGuardTestSuite) serve(ctx context.Context) (*httptest.ResponseRecorder, bool) {
	nextCalled := false
	next := func(w http.ResponseWriter, _ *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	}
	req := httptest.NewRequest(http.MethodPost, "/access/v1/evaluation", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	newBearerGuard().Wrap(next)(rec, req)
	return rec, nextCalled
}

func (suite *BearerGuardTestSuite) TestTokenWithScopeIsAdmitted() {
	ctx := security.WithRecordedCaller(context.Background(), "client-1", "", []string{"openid", accessScope})

	rec, nextCalled := suite.serve(ctx)

	suite.True(nextCalled)
	suite.Equal(http.StatusOK, rec.Code)
}

func (suite *BearerGuardTestSuite) TestNoTokenIsRejected() {
	rec, nextCalled := suite.serve(security.WithRuntimeContext(context.Background()))

	suite.False(nextCalled)
	suite.Equal(http.StatusUnauthorized, rec.Code)
	suite.Equal(serverconst.TokenTypeBearer, rec.Header().Get(serverconst.WWWAuthenticateHeaderName))
}

func (suite *BearerGuardTestSuite) TestTokenWithoutScopeIsForbidden() {
	ctx := security.WithRecordedCaller(context.Background(), "client-1", "", []string{"openid"})

	rec, nextCalled := suite.serve(ctx)

	suite.False(nextCalled)
	suite.Equal(http.StatusForbidden, rec.Code)
}
