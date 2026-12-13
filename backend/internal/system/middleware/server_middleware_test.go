// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/csp"
	"github.com/thunder-id/thunderid/internal/system/log"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
)

type ServerMiddlewareTestSuite struct {
	suite.Suite
	mockJWTService *jwtmock.JWTServiceInterfaceMock
	reached        bool
	inner          http.Handler
}

func TestServerMiddlewareTestSuite(t *testing.T) {
	suite.Run(t, new(ServerMiddlewareTestSuite))
}

func (suite *ServerMiddlewareTestSuite) SetupTest() {
	csp.InitializeConfigReader(nil)
	suite.mockJWTService = jwtmock.NewJWTServiceInterfaceMock(suite.T())
	suite.reached = false
	suite.inner = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		suite.reached = true
		w.WriteHeader(http.StatusOK)
	})
}

func (suite *ServerMiddlewareTestSuite) TearDownTest() {
	csp.InitializeConfigReader(nil)
}

func (suite *ServerMiddlewareTestSuite) wrap(cfg *config.Config) http.Handler {
	handler, err := WithServerMiddleware(context.Background(), log.GetLogger(), cfg, suite.inner,
		suite.mockJWTService, nil)
	suite.Require().NoError(err)
	return handler
}

func (suite *ServerMiddlewareTestSuite) TestRejectsUnauthenticatedManagementCall() {
	handler := suite.wrap(&config.Config{})

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/applications", nil))

	suite.Equal(http.StatusUnauthorized, rr.Code)
	suite.False(suite.reached)
	suite.NotEmpty(rr.Header().Get(serverconst.CorrelationIDHeaderName))
	suite.Equal(serverconst.XFrameOptionsDeny, rr.Header().Get(serverconst.XFrameOptionsHeaderName))
}

func (suite *ServerMiddlewareTestSuite) TestPassesPublicCall() {
	handler := suite.wrap(&config.Config{})

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil))

	suite.Equal(http.StatusOK, rr.Code)
	suite.True(suite.reached)
	suite.NotEmpty(rr.Header().Get(serverconst.CorrelationIDHeaderName))
}

func (suite *ServerMiddlewareTestSuite) TestWithAudienceConfigured() {
	audience := "my-api"
	cfg := &config.Config{}
	cfg.Server.SecurityConfig.REST.Audience = &audience

	suite.NotNil(suite.wrap(cfg))
}

func (suite *ServerMiddlewareTestSuite) TestInvalidTrustedProxyFails() {
	cfg := &config.Config{Server: engineconfig.ServerConfig{
		TrustedProxies: []engineconfig.TrustedProxyConfig{{CIDR: "not-a-cidr"}},
	}}

	handler, err := WithServerMiddleware(context.Background(), log.GetLogger(), cfg, suite.inner,
		suite.mockJWTService, nil)

	suite.Error(err)
	suite.Nil(handler)
}

func (suite *ServerMiddlewareTestSuite) TestAccessLogExcludePaths() {
	cases := []struct {
		name       string
		configured []string
		expected   []string
	}{
		{"frontend prefixes always present", nil, []string{"/gate/", "/console/"}},
		{"configured prefixes appended", []string{"/health/", "/metrics/"},
			[]string{"/gate/", "/console/", "/health/", "/metrics/"}},
		{"empty and root entries dropped", []string{"", "/health/", "/"},
			[]string{"/gate/", "/console/", "/health/"}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.Equal(tc.expected, accessLogExcludePaths([]string{"/gate/", "/console/"}, tc.configured))
		})
	}
}

func (suite *ServerMiddlewareTestSuite) TestControlPlaneRejectsUnauthenticatedManagementCall() {
	handler, err := WithControlPlaneMiddleware(context.Background(), log.GetLogger(), &config.Config{},
		suite.inner, suite.mockJWTService, nil)
	suite.Require().NoError(err)

	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/applications", nil))

	suite.Equal(http.StatusUnauthorized, rr.Code)
	suite.False(suite.reached)
	suite.NotEmpty(rr.Header().Get(serverconst.CorrelationIDHeaderName))
	suite.Equal(serverconst.XFrameOptionsDeny, rr.Header().Get(serverconst.XFrameOptionsHeaderName))
}

func (suite *ServerMiddlewareTestSuite) TestControlPlaneInvalidTrustedProxyFails() {
	cfg := &config.Config{Server: engineconfig.ServerConfig{
		TrustedProxies: []engineconfig.TrustedProxyConfig{{CIDR: "not-a-cidr"}},
	}}

	handler, err := WithControlPlaneMiddleware(context.Background(), log.GetLogger(), cfg, suite.inner,
		suite.mockJWTService, nil)

	suite.Error(err)
	suite.Nil(handler)
}

func (suite *ServerMiddlewareTestSuite) TestControlPlaneAccessLogLeavesOutOnlyTheConsole() {
	suite.Equal([]string{"/console/", "/health/"}, accessLogExcludePaths([]string{"/console/"}, []string{"/health/"}))
}
