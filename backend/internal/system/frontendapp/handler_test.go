// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package frontendapp

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/constants"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	"github.com/thunder-id/thunderid/internal/system/log"
)

type HandlerTestSuite struct {
	suite.Suite
	dir     string
	handler http.Handler
}

func TestHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(HandlerTestSuite))
}

func (s *HandlerTestSuite) SetupTest() {
	s.dir = s.T().TempDir()
	writeFile(s.T(), filepath.Join(s.dir, "index.html"), "<!DOCTYPE html><html><body>index</body></html>")
	writeFile(s.T(), filepath.Join(s.dir, "hello.txt"), "hello file")
	writeFile(s.T(), filepath.Join(s.dir, "app.js"), "console.log('hello');")
	writeFile(s.T(), filepath.Join(s.dir, "styles.css"), "body { margin: 0; }")
	writeFile(s.T(), filepath.Join(s.dir, "logo.png"), "\xFF\xD8\xFF")

	handler, err := newHandler("/app/", s.dir, log.GetLogger())
	s.Require().NoError(err)
	s.handler = handler
}

func (s *HandlerTestSuite) serve(path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	s.handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func (s *HandlerTestSuite) assertNoCache(rr *httptest.ResponseRecorder) {
	s.Equal(constants.CacheControlNoCacheComposite, rr.Header().Get(constants.CacheControlHeaderName))
	s.Equal(constants.PragmaNoCache, rr.Header().Get(constants.PragmaHeaderName))
	s.Equal(constants.ExpiresZero, rr.Header().Get(constants.ExpiresHeaderName))
}

func (s *HandlerTestSuite) assertCacheable(rr *httptest.ResponseRecorder) {
	s.Empty(rr.Header().Get(constants.CacheControlHeaderName))
	s.Empty(rr.Header().Get(constants.PragmaHeaderName))
	s.Empty(rr.Header().Get(constants.ExpiresHeaderName))
}

func (s *HandlerTestSuite) TestServesAnExistingFile() {
	rr := s.serve("/app/hello.txt")

	s.Equal(http.StatusOK, rr.Code)
	s.Equal("hello file", rr.Body.String())
}

func (s *HandlerTestSuite) TestServesIndexWithoutCaching() {
	for _, path := range []string{"/app/", "/app/index.html"} {
		s.Run(path, func() {
			rr := s.serve(path)

			s.Equal(http.StatusOK, rr.Code)
			s.Contains(rr.Body.String(), "index")
			s.assertNoCache(rr)
		})
	}
}

func (s *HandlerTestSuite) TestFallsBackToIndexForApplicationRoutes() {
	for _, path := range []string{"/app/dashboard", "/app/users/profile", "/app/settings/advanced/security",
		"/app/nonexistent.html"} {
		s.Run(path, func() {
			rr := s.serve(path)

			s.Equal(http.StatusOK, rr.Code)
			s.Contains(rr.Body.String(), "index")
			s.assertNoCache(rr)
		})
	}
}

func (s *HandlerTestSuite) TestServesAssetsWithoutTheNoCacheHeaders() {
	cases := map[string]string{
		"/app/app.js":     "console.log('hello');",
		"/app/styles.css": "body { margin: 0; }",
		"/app/logo.png":   "\xFF\xD8\xFF",
	}
	for path, content := range cases {
		s.Run(path, func() {
			rr := s.serve(path)

			s.Equal(http.StatusOK, rr.Code)
			s.Equal(content, rr.Body.String())
			s.assertCacheable(rr)
		})
	}
}

func (s *HandlerTestSuite) TestAFileNamedLikeIndexIsAnOrdinaryFile() {
	writeFile(s.T(), filepath.Join(s.dir, "my-custom-index.html"), "custom index content")

	rr := s.serve("/app/my-custom-index.html")

	s.Equal(http.StatusOK, rr.Code)
	s.Equal("custom index content", rr.Body.String())
	s.assertCacheable(rr)
}

func (s *HandlerTestSuite) TestANestedIndexIsAnOrdinaryFile() {
	s.Require().NoError(os.MkdirAll(filepath.Join(s.dir, "nested"), 0o750))
	writeFile(s.T(), filepath.Join(s.dir, "nested", "index.html"), "nested index")

	rr := s.serve("/app/nested/index.html")

	s.assertCacheable(rr)
}

func (s *HandlerTestSuite) TestRejectsAPathEscapingTheDirectory() {
	req := httptest.NewRequest(http.MethodGet, "/app/placeholder", nil)
	// Set an out-of-bounds path directly to exercise the containment check,
	// bypassing the ServeMux normalization that would run in production.
	req.URL.Path = "/app/../../../../etc/passwd"
	rr := httptest.NewRecorder()

	s.handler.ServeHTTP(rr, req)

	s.Equal(http.StatusNotFound, rr.Code)
	s.NotContains(rr.Body.String(), "root:")
}

func (s *HandlerTestSuite) TestFailsWhenTheDirectoryCannotBeOpened() {
	_, err := newHandler("/app/", filepath.Join(s.dir, "does-not-exist"), log.GetLogger())

	s.Error(err)
}

func (s *HandlerTestSuite) TestAnUnknownPathIsNotFoundWithoutIndex() {
	dir := s.T().TempDir()
	writeFile(s.T(), filepath.Join(dir, "asset.txt"), "asset")
	handler, err := newHandler("/app/", dir, log.GetLogger())
	s.Require().NoError(err)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app/unknown", nil))

	s.Equal(http.StatusNotFound, rr.Code)
}

func (s *HandlerTestSuite) TestSubstitutesTheRequestNonceInIndex() {
	writeFile(s.T(), filepath.Join(s.dir, "index.html"), `<meta property="csp-nonce" content="__CSP_NONCE__" />`)
	req := httptest.NewRequest(http.MethodGet, "/app/", nil)
	req = req.WithContext(sysContext.WithCSPNonce(req.Context(), "abc123"))
	rr := httptest.NewRecorder()

	s.handler.ServeHTTP(rr, req)

	s.Equal(http.StatusOK, rr.Code)
	s.Equal(`<meta property="csp-nonce" content="abc123" />`, rr.Body.String())
	s.Equal(constants.ContentTypeHTML, rr.Header().Get(constants.ContentTypeHeaderName))
}

func (s *HandlerTestSuite) TestLeavesTheNonceEmptyWithoutOneInTheContext() {
	writeFile(s.T(), filepath.Join(s.dir, "index.html"), `<meta property="csp-nonce" content="__CSP_NONCE__" />`)

	rr := s.serve("/app/")

	s.Equal(`<meta property="csp-nonce" content="" />`, rr.Body.String())
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Clean(path), []byte(content), 0o600); err != nil {
		t.Fatalf("failed to write file %s: %v", path, err)
	}
}
