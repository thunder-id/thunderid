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
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/export"
)

const (
	bootstrapAdminID    = bootstrapAdminUserID
	signInApplicationID = controlPlaneConsoleApplicationID
)

type VersionSourceTestSuite struct {
	suite.Suite
}

func TestVersionSourceTestSuite(t *testing.T) {
	suite.Run(t, new(VersionSourceTestSuite))
}

func (s *VersionSourceTestSuite) TestNoVersionCarriesTheAdministrationOrTheSignInResources() {
	t := s.T()
	exported := &export.ExportResponse{Files: []export.ExportFile{
		{ResourceType: "user", ResourceID: bootstrapAdminID, Content: "id: " + bootstrapAdminID},
		{ResourceType: "application", ResourceID: signInApplicationID, Content: "id: " + signInApplicationID},
		{ResourceType: "role", ResourceID: "role-1", Content: "assignments:\n  - id: " + bootstrapAdminID},
		{ResourceType: "group", ResourceID: "group-1", Content: "members:\n  - id: " + signInApplicationID},
	}}

	kept, namesSignIn := keepOutOfVersions(exported)

	require.Len(t, kept.Files, 2)
	assert.Equal(t, "role-1", kept.Files[0].ResourceID, "a resource naming the gateway's own admin is kept")
	assert.Equal(t, "group-1", kept.Files[1].ResourceID)
	assert.Equal(t, []string{"group/group-1"}, namesSignIn)
	assert.Len(t, exported.Files, 4, "the export read was changed")
}

// sourceFixture is a version service that captures from the default gateway.
func sourceFixture(t *testing.T) *versionFixture {
	t.Helper()
	f := newVersionFixture(t)
	f.gateways.gateways[0].IsDefault = true
	svc, ok := f.svc.(*versionService)
	require.True(t, ok)
	svc.defaultIsSource = true
	return f
}

func (s *VersionSourceTestSuite) TestACaptureNamingASignInResourceIsRefused() {
	t := s.T()
	f := sourceFixture(t)
	f.exporter.response = &export.ExportResponse{Files: []export.ExportFile{
		{ResourceType: "group", ResourceID: "group-1", Content: unit("group-1") + "\n# " + signInApplicationID},
	}}

	_, svcErr := f.svc.Capture(context.Background(), CaptureRequest{})

	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorCaptureNamesSignIn.Code, svcErr.Code)
	assert.Contains(t, svcErr.ErrorDescription.DefaultValue, "group/group-1")
	assert.Empty(t, f.versions.versions)
}

func (s *VersionSourceTestSuite) TestACaptureAsksForTheSelectionWithWhatItNames() {
	t := s.T()
	f := sourceFixture(t)

	_, svcErr := f.svc.Capture(context.Background(), CaptureRequest{
		Selection: &export.ExportRequest{Applications: []string{"app-1"}},
	})

	require.Nil(t, svcErr)
	assert.Equal(t, []string{"app-1"}, f.exporter.asked.Applications)
	assert.Empty(t, f.exporter.asked.Users, "a selection asks for nothing else")
	require.NotNil(t, f.exporter.asked.Options)
	assert.True(t, f.exporter.asked.Options.IncludeDependencies)
}

// fakeExportClient answers an export as a gateway would.
type fakeExportClient struct {
	response *export.ExportResponse
	err      error
	gateway  *Gateway
	key      string
	asked    *export.ExportRequest
}

func (c *fakeExportClient) Export(_ context.Context, gw *Gateway, key string,
	req *export.ExportRequest) (*export.ExportResponse, error) {
	c.gateway, c.key, c.asked = gw, key, req
	return c.response, c.err
}

func (s *VersionSourceTestSuite) TestTheReaderExportsReferencesFromTheDefaultGateway() {
	t := s.T()
	f := newVersionFixture(t)
	f.gateways.gateways = append(f.gateways.gateways,
		Gateway{ID: "gw-2", Name: "authoring", BaseURL: "https://authoring.test", Key: f.gateways.gateways[0].Key,
			IsDefault: true})
	client := &fakeExportClient{response: exportOf("", "ou-a")}

	exported, svcErr := newDefaultGatewayReader(f.gateways, client).ReadResources(context.Background(),
		&export.ExportRequest{Applications: []string{"*"}})

	require.Nil(t, svcErr)
	assert.Len(t, exported.Files, 1)
	assert.Equal(t, "gw-2", client.gateway.ID)
	assert.Equal(t, "the-key", client.key, "the stored key was not opened before presenting it")
	require.NotNil(t, client.asked.Options)
	assert.True(t, client.asked.Options.ValueReferences)
	assert.Equal(t, []string{"*"}, client.asked.Applications)
}

func (s *VersionSourceTestSuite) TestTheReaderNeedsADefaultGateway() {
	t := s.T()
	f := newVersionFixture(t)

	_, svcErr := newDefaultGatewayReader(f.gateways, &fakeExportClient{}).ReadResources(context.Background(),
		&export.ExportRequest{})

	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorNoSourceGateway.Code, svcErr.Code)
}

func (s *VersionSourceTestSuite) TestTheReaderReportsAnExportTheDefaultGatewayRefusedOrNeverAnswered() {
	t := s.T()
	f := newVersionFixture(t)
	f.gateways.gateways[0].IsDefault = true

	_, svcErr := newDefaultGatewayReader(f.gateways,
		&fakeExportClient{err: &exportRefusal{status: http.StatusForbidden, code: "EXP-1005"}}).
		ReadResources(context.Background(), &export.ExportRequest{})
	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorSourceRefusedExport.Code, svcErr.Code)
	assert.Contains(t, svcErr.ErrorDescription.DefaultValue, "EXP-1005")

	_, svcErr = newDefaultGatewayReader(f.gateways, &fakeExportClient{err: errors.New("connection refused")}).
		ReadResources(context.Background(), &export.ExportRequest{})
	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorGatewayUnreachable.Code, svcErr.Code)
}

// withRuntime gives a test a server runtime of its own, which the outbound client reads its TLS
// settings from.
func withRuntime(t *testing.T) {
	t.Helper()
	config.ResetServerRuntime()
	require.NoError(t, config.InitializeServerRuntime(t.TempDir(), &config.Config{
		Gateway: config.GatewayConfig{AllowPrivateAddresses: true},
	}))
	t.Cleanup(config.ResetServerRuntime)
}

func (s *VersionSourceTestSuite) TestTheClientExportsWithTheKeyAndReadsEachFile() {
	t := s.T()
	withRuntime(t)
	var asked export.ExportRequest
	gw := gatewayFor(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/export", r.URL.Path)
		assert.Equal(t, "the-key", r.Header.Get(constants.APIKeyHeaderName))
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&asked))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(export.JSONExportResponse{
			Files: []export.ExportFile{{ResourceType: "application", ResourceID: "app-1", Content: "name: App"}},
		})
	})

	exported, err := testGatewayClient().Export(context.Background(), gw, "the-key", &export.ExportRequest{
		Applications: []string{"app-1"}, Options: &export.ExportOptions{ValueReferences: true}})

	require.NoError(t, err)
	require.Len(t, exported.Files, 1)
	assert.Equal(t, "app-1", exported.Files[0].ResourceID)
	assert.True(t, asked.Options.ValueReferences)
}

func (s *VersionSourceTestSuite) TestTheClientReportsTheCodeAGatewayRefusedAnExportWith() {
	t := s.T()
	withRuntime(t)
	gw := gatewayFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"EXP-1004"}`))
	})

	_, err := testGatewayClient().Export(context.Background(), gw, "k", &export.ExportRequest{})

	var refusal *exportRefusal
	require.ErrorAs(t, err, &refusal)
	assert.Equal(t, http.StatusForbidden, refusal.status)
	assert.Equal(t, "EXP-1004", refusal.code)
}

// A dry run answers with what the capture would hold and keeps, publishes and deploys nothing.
func (s *VersionSourceTestSuite) TestADryRunCaptureKeepsNothing() {
	t := s.T()
	f := sourceFixture(t)
	f.exporter.response = exportOf("", "ou-a", "ou-b")

	v, svcErr := f.svc.Capture(context.Background(), CaptureRequest{DryRun: true})

	require.Nil(t, svcErr)
	assert.Contains(t, v.Resources, "ou-a")
	assert.Contains(t, v.Resources, "ou-b")
	assert.NotEmpty(t, v.Hash)
	assert.Empty(t, f.versions.versions, "a dry run kept a version")
}
