// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/constants"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/export"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type DefaultGatewayRuntimeTestSuite struct {
	suite.Suite
	client *defaultGatewayClientInterfaceMock
	store  *fakeStore
}

func TestDefaultGatewayRuntimeTestSuite(t *testing.T) {
	suite.Run(t, new(DefaultGatewayRuntimeTestSuite))
}

func (s *DefaultGatewayRuntimeTestSuite) SetupTest() {
	s.client = newDefaultGatewayClientInterfaceMock(s.T())
	s.store = nil
}

func operatorContext() context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("operator", "", "operator-token", nil, nil))
}

// runtime reaches the default gateway among gateways through the suite's client.
func (s *DefaultGatewayRuntimeTestSuite) runtime(gateways ...Gateway) DefaultGatewayInterface {
	s.store = &fakeStore{gateways: gateways}
	return newDefaultGatewayRuntime(s.store, s.client)
}

func defaultGateway() Gateway {
	return Gateway{ID: "gw-default", Name: "Default", BaseURL: "https://default.example", IsDefault: true}
}

// exportAnswers makes the default gateway's export answer with exported or err.
func (s *DefaultGatewayRuntimeTestSuite) exportAnswers(exported *export.JSONExportResponse, err error) {
	s.client.EXPECT().ExportAs(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(exported, err)
}

func (s *DefaultGatewayRuntimeTestSuite) TestExportFromDefaultKeepsTheResourcesTheGatewayCouldNotExport() {
	missing := declarativeresource.ExportError{ResourceType: "application", ResourceID: "app-missing"}
	s.exportAnswers(&export.JSONExportResponse{
		Resources: "# File: a.yaml\nid: a\n",
		Summary:   &export.ExportSummary{TotalFiles: 1, Errors: []declarativeresource.ExportError{missing}},
	}, nil)
	svc := s.runtime(defaultGateway())

	exported, svcErr := svc.ExportFromDefault(operatorContext(), &export.ExportRequest{Applications: []string{"*"}})

	s.Require().Nil(svcErr)
	s.Require().NotNil(exported.Summary)
	s.Equal([]declarativeresource.ExportError{missing}, exported.Summary.Errors)
}

func (s *DefaultGatewayRuntimeTestSuite) TestExportFromDefaultReadsTheFilesAsTheOperator() {
	request := &export.ExportRequest{Applications: []string{"*"}}
	s.client.EXPECT().ExportAs(mock.Anything, mock.MatchedBy(func(gw *Gateway) bool { return gw.ID == "gw-default" }),
		"operator-token", request).Return(&export.JSONExportResponse{
		Resources:            "# File: a.yaml\nid: a\n\n---\n# File: b.yaml\nid: b\n",
		EnvironmentVariables: "A=1\n",
	}, nil)
	svc := s.runtime(Gateway{ID: "gw-other"}, defaultGateway())

	exported, svcErr := svc.ExportFromDefault(operatorContext(), request)

	s.Require().Nil(svcErr)
	s.Require().Len(exported.Files, 2)
	s.Equal("a.yaml", exported.Files[0].FileName)
	s.Equal("id: a\n", exported.Files[0].Content)
	s.Equal("id: b\n", exported.Files[1].Content)
	s.Equal("A=1\n", exported.EnvFile.Content)
}

func (s *DefaultGatewayRuntimeTestSuite) TestExportFromDefaultReportsWhatTheGatewayAnswers() {
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"a selection that names nothing",
			&exportRefusal{status: http.StatusBadRequest, code: export.ErrorNoResourcesFound.Code},
			export.ErrorNoResourcesFound.Code},
		{"a refusal", &exportRefusal{status: http.StatusBadRequest, code: "EXP-1001"}, ErrorDefaultGatewayRefused.Code},
		{"a denial", &exportRefusal{status: http.StatusForbidden, code: "AUTH-1"},
			export.ErrorDefaultGatewayDeniedExport.Code},
		{"a gateway it cannot reach", errors.New("connection refused"), ErrorGatewayUnreachable.Code},
		{"an export too large to read", errExportTooLarge, ErrorExportTooLarge.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.exportAnswers(nil, tc.err)

			_, svcErr := s.runtime(defaultGateway()).ExportFromDefault(operatorContext(),
				&export.ExportRequest{Applications: []string{"*"}})

			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
		})
	}
}

func (s *DefaultGatewayRuntimeTestSuite) TestExportFromDefaultReportsARefusalAsTheOperators() {
	s.exportAnswers(nil, &exportRefusal{status: http.StatusForbidden, code: "AUTH-1"})

	_, svcErr := s.runtime(defaultGateway()).ExportFromDefault(operatorContext(),
		&export.ExportRequest{Applications: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.ClientErrorType, svcErr.Type)
}

func (s *DefaultGatewayRuntimeTestSuite) TestTheDefaultGatewayIsNeededToExportOrImport() {
	svc := s.runtime(Gateway{ID: "gw-other"})

	_, svcErr := svc.ExportFromDefault(operatorContext(), &export.ExportRequest{})
	s.Require().NotNil(svcErr)
	s.Equal(ErrorNoSourceGateway.Code, svcErr.Code)

	importer, svcErr := svc.DefaultImporter(operatorContext())
	s.Require().NotNil(svcErr)
	s.Equal(ErrorNoSourceGateway.Code, svcErr.Code)
	s.Nil(importer)
}

func (s *DefaultGatewayRuntimeTestSuite) TestACallWithoutTheOperatorsTokenIsNotMade() {
	importer, svcErr := s.runtime(defaultGateway()).DefaultImporter(context.Background())

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	s.Nil(importer)
	s.client.AssertNotCalled(s.T(), "ImportAs", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *DefaultGatewayRuntimeTestSuite) TestDefaultImporterSendsTheBodyAsTheOperator() {
	s.client.EXPECT().ImportAs(mock.Anything, mock.MatchedBy(func(gw *Gateway) bool { return gw.ID == "gw-default" }),
		"operator-token", []byte(`{"content":"docs"}`)).Return([]byte(`{"summary":{"failed":0}}`), nil).Once()
	importer, svcErr := s.runtime(Gateway{ID: "gw-other"}, defaultGateway()).DefaultImporter(operatorContext())
	s.Require().Nil(svcErr)

	answer, svcErr := importer.Send(operatorContext(), []byte(`{"content":"docs"}`))

	s.Require().Nil(svcErr)
	s.JSONEq(`{"summary":{"failed":0}}`, string(answer))
}

func (s *DefaultGatewayRuntimeTestSuite) TestDefaultImporterKeepsSendingToTheGatewayItFound() {
	var sentTo []Gateway
	s.client.EXPECT().ImportAs(mock.Anything, mock.Anything, "operator-token", mock.Anything).RunAndReturn(
		func(_ context.Context, gw *Gateway, _ string, _ []byte) ([]byte, error) {
			sentTo = append(sentTo, *gw)
			return []byte(`{}`), nil
		})
	other := Gateway{ID: "gw-other", Name: "Other", BaseURL: "https://other.example"}
	importer, svcErr := s.runtime(defaultGateway(), other).DefaultImporter(operatorContext())
	s.Require().Nil(svcErr)

	_, svcErr = importer.Send(operatorContext(), []byte("{}"))
	s.Require().Nil(svcErr)
	s.store.gateways[0].IsDefault = false
	s.store.gateways[0].BaseURL = "https://moved.example"
	s.store.gateways[1].IsDefault = true
	_, svcErr = importer.Send(operatorContext(), []byte("{}"))
	s.Require().Nil(svcErr)

	s.Require().Len(sentTo, 2)
	for _, gw := range sentTo {
		s.Equal("gw-default", gw.ID)
		s.Equal("https://default.example", gw.BaseURL)
	}
	s.client.AssertNumberOfCalls(s.T(), "ImportAs", 2)
}

// A default gateway that denies the operator the import is reported as a denial, not as a bad request.
func (s *DefaultGatewayRuntimeTestSuite) TestDefaultImporterReportsADeniedImport() {
	s.client.EXPECT().ImportAs(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, &exportRefusal{status: http.StatusForbidden, code: "AUTH-1"})
	importer, svcErr := s.runtime(defaultGateway()).DefaultImporter(operatorContext())
	s.Require().Nil(svcErr)

	_, svcErr = importer.Send(operatorContext(), []byte("{}"))

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDefaultGatewayDeniedImport.Code, svcErr.Code)
}

func (s *DefaultGatewayRuntimeTestSuite) TestDefaultImporterReportsARefusedImport() {
	s.client.EXPECT().ImportAs(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, &exportRefusal{status: http.StatusBadRequest, code: "IMP-1002"})
	importer, svcErr := s.runtime(defaultGateway()).DefaultImporter(operatorContext())
	s.Require().Nil(svcErr)

	_, svcErr = importer.Send(operatorContext(), []byte("{}"))

	s.Require().NotNil(svcErr)
	s.Equal(ErrorDefaultGatewayRefused.Code, svcErr.Code)
}

func (s *DefaultGatewayRuntimeTestSuite) TestTheClientExportsWithTheOperatorsToken() {
	t := s.T()
	withRuntime(t)
	var presented, key string
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		presented = r.Header.Get(constants.AuthorizationHeaderName)
		key = r.Header.Get(constants.APIKeyHeaderName)
		assert.Equal(t, "/export", r.URL.Path)
		_ = json.NewEncoder(w).Encode(export.JSONExportResponse{Resources: "# File: a.yaml\nid: a\n"})
	})

	exported, err := testGatewayClient().ExportAs(context.Background(), gw, "operator-token",
		&export.ExportRequest{Applications: []string{"*"}})

	require.NoError(t, err)
	assert.Equal(t, "# File: a.yaml\nid: a\n", exported.Resources)
	assert.Equal(t, "Bearer operator-token", presented)
	assert.Empty(t, key, "the gateway's key is not presented for an operator")
}

func (s *DefaultGatewayRuntimeTestSuite) TestTheClientReportsTheCodeAGatewayRefusedAnOperatorsExportWith() {
	t := s.T()
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"AUTH-1"}`))
	})

	_, err := testGatewayClient().ExportAs(context.Background(), gw, "operator-token", &export.ExportRequest{})

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, http.StatusForbidden, refusal.status)
	assert.Equal(t, "AUTH-1", refusal.code)
}

func (s *DefaultGatewayRuntimeTestSuite) TestTheClientImportsWithTheOperatorsToken() {
	t := s.T()
	withRuntime(t)
	var presented, path, body string
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		presented = r.Header.Get(constants.AuthorizationHeaderName)
		path = r.URL.Path
		raw := make([]byte, 64)
		n, _ := r.Body.Read(raw)
		body = string(raw[:n])
		_, _ = w.Write([]byte(`{"summary":{"failed":0}}`))
	})

	answer, err := testGatewayClient().ImportAs(context.Background(), gw, "operator-token",
		[]byte(`{"content":"docs"}`))

	require.NoError(t, err)
	assert.JSONEq(t, `{"summary":{"failed":0}}`, string(answer))
	assert.Equal(t, "Bearer operator-token", presented)
	assert.Equal(t, "/import", path, "an operator's import is the plain one, so what it writes stays editable")
	assert.Equal(t, `{"content":"docs"}`, body)
}

func (s *DefaultGatewayRuntimeTestSuite) TestTheClientReportsARefusedOperatorsImport() {
	t := s.T()
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"IMP-1002"}`))
	})

	_, err := testGatewayClient().ImportAs(context.Background(), gw, "operator-token", []byte("{}"))

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, "IMP-1002", refusal.code)
}

func (s *DefaultGatewayRuntimeTestSuite) TestTheClientReportsARefusalItCouldNotReadAsOne() {
	t := s.T()
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":`))
	})

	_, err := testGatewayClient().ImportAs(context.Background(), gw, "operator-token", []byte("{}"))

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, http.StatusForbidden, refusal.status)
	assert.Error(t, errors.Unwrap(refusal), "why the answer could not be read is kept")
	runtime := newDefaultGatewayRuntime(nil, nil)
	svcErr := runtime.failed(context.Background(), gw, "import", err, &ErrorDefaultGatewayDeniedImport)
	assert.Equal(t, ErrorDefaultGatewayDeniedImport.Code, svcErr.Code)
}
