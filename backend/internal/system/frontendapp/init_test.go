// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package frontendapp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/log"
)

type InitTestSuite struct {
	suite.Suite
	home string
}

func TestInitTestSuite(t *testing.T) {
	suite.Run(t, new(InitTestSuite))
}

func (s *InitTestSuite) SetupTest() {
	s.home = s.T().TempDir()
	for _, app := range []string{Gate, Console} {
		dir := filepath.Join(s.home, "apps", app)
		s.Require().NoError(os.MkdirAll(dir, 0o750))
		writeFile(s.T(), filepath.Join(dir, "index.html"), app+" app")
		writeFile(s.T(), filepath.Join(dir, "app.js"), "console.log('hello');")
		writeFile(s.T(), filepath.Join(dir, "app.mjs"), "export default {};")
	}
}

func (s *InitTestSuite) register(apps ...string) *http.ServeMux {
	mux := http.NewServeMux()
	Register(context.Background(), log.GetLogger(), mux, s.home, apps...)
	return mux
}

func serve(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func (s *InitTestSuite) TestServesEachApplicationFromItsDirectory() {
	mux := s.register(Gate, Console)

	for _, app := range []string{Gate, Console} {
		rr := serve(mux, "/"+app+"/")
		s.Equal(http.StatusOK, rr.Code)
		s.Equal(app+" app", rr.Body.String())
	}
}

func (s *InitTestSuite) TestServesOnlyTheNamedApplications() {
	mux := s.register(Console)

	s.Equal(http.StatusOK, serve(mux, "/console/").Code)
	s.Equal(http.StatusNotFound, serve(mux, "/gate/").Code)
}

func (s *InitTestSuite) TestServesScriptsAsApplicationJavascript() {
	mux := s.register(Gate, Console)

	for _, path := range []string{"/gate/app.js", "/console/app.js", "/gate/app.mjs"} {
		s.Run(path, func() {
			rr := serve(mux, path)
			s.Equal(http.StatusOK, rr.Code)
			s.Equal("application/javascript; charset=utf-8", rr.Header().Get("Content-Type"))
		})
	}
}

func (s *InitTestSuite) TestSkipsAnApplicationWithoutADirectory() {
	mux := http.NewServeMux()
	Register(context.Background(), log.GetLogger(), mux, s.T().TempDir(), Gate, Console)

	s.Equal(http.StatusNotFound, serve(mux, "/console/").Code)
}
