// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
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
	svc.pipeline.defaultIsSource = true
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
	assert.Equal(t, "group/group-1", svcErr.ErrorDescription.Params["places"])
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

func (s *VersionSourceTestSuite) TestTheReaderExportsReferencesFromTheDefaultGateway() {
	t := s.T()
	f := newVersionFixture(t)
	f.gateways.gateways = append(f.gateways.gateways,
		Gateway{ID: "gw-2", Name: "authoring", BaseURL: "https://authoring.test", Key: f.gateways.gateways[0].Key,
			IsDefault: true})
	client := newGatewayExportClientInterfaceMock(t)
	var asked *export.ExportRequest
	client.EXPECT().Export(mock.Anything, mock.Anything, "the-key", mock.Anything).
		Run(func(_ context.Context, gw *Gateway, _ string, req *export.ExportRequest) {
			assert.Equal(t, "gw-2", gw.ID)
			asked = req
		}).Return(exportOf("", "ou-a"), nil).Once()

	exported, svcErr := newDefaultGatewayReader(f.gateways, client).ReadResources(context.Background(),
		&export.ExportRequest{Applications: []string{"*"}})

	require.Nil(t, svcErr)
	assert.Len(t, exported.Files, 1)
	require.NotNil(t, asked.Options)
	assert.True(t, asked.Options.ValueReferences)
	assert.Equal(t, []string{"*"}, asked.Applications)
}

func (s *VersionSourceTestSuite) TestTheReaderNeedsADefaultGateway() {
	t := s.T()
	f := newVersionFixture(t)

	_, svcErr := newDefaultGatewayReader(f.gateways, newGatewayExportClientInterfaceMock(t)).ReadResources(
		context.Background(), &export.ExportRequest{})

	require.NotNil(t, svcErr)
	assert.Equal(t, ErrorNoSourceGateway.Code, svcErr.Code)
}

// What the default gateway answered a capture's export with decides the error: only a refusal of the key is
// the source's refusal, a selection it cannot export is the caller's to correct, a size over what a version
// holds is its own error, and anything else is the gateway failing, as it is for an import.
func (s *VersionSourceTestSuite) TestTheReaderReportsAnExportTheDefaultGatewayRefusedOrNeverAnswered() {
	cases := []struct {
		name   string
		err    error
		code   string
		reason string
	}{
		{"KeyRefused", &exportRefusal{status: http.StatusForbidden, code: "EXP-1008"},
			ErrorSourceRefusedExport.Code, "EXP-1008, status 403"},
		{"Unauthorized", &exportRefusal{status: http.StatusUnauthorized}, ErrorSourceRefusedExport.Code,
			"status 401"},
		{"NothingFound", &exportRefusal{status: http.StatusBadRequest, code: export.ErrorNoResourcesFound.Code},
			ErrorNothingToCapture.Code, ""},
		{"SelectionRefused", &exportRefusal{status: http.StatusBadRequest, code: "EXP-1001"},
			ErrorSourceRejectedSelection.Code, "EXP-1001, status 400"},
		{"GatewayFailing", &exportRefusal{status: http.StatusServiceUnavailable}, ErrorGatewayUnreachable.Code, ""},
		{"GatewayBroken", &exportRefusal{status: http.StatusInternalServerError, code: "SSE-5000"},
			ErrorGatewayUnreachable.Code, ""},
		{"TooLarge", errExportTooLarge, ErrorExportTooLarge.Code, ""},
		{"NeverAnswered", errors.New("connection refused"), ErrorGatewayUnreachable.Code, ""},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			t := s.T()
			f := newVersionFixture(t)
			f.gateways.gateways[0].IsDefault = true
			client := newGatewayExportClientInterfaceMock(t)
			client.EXPECT().Export(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(nil, tc.err).Once()

			_, svcErr := newDefaultGatewayReader(f.gateways, client).ReadResources(context.Background(),
				&export.ExportRequest{})

			require.NotNil(t, svcErr)
			assert.Equal(t, tc.code, svcErr.Code)
			if tc.reason != "" {
				assert.Equal(t, tc.reason, svcErr.ErrorDescription.Params["reason"])
			}
		})
	}
}

// withRuntime gives a test a server runtime of its own, which the outbound client reads its TLS
// settings from.
func withRuntime(t *testing.T) {
	t.Helper()
	var previous *config.Config
	home := ""
	if config.IsServerRuntimeInitialized() {
		runtime := config.GetServerRuntime()
		home, previous = runtime.ServerHome, &runtime.Config
	}
	config.ResetServerRuntime()
	require.NoError(t, config.InitializeServerRuntime(t.TempDir(), &config.Config{
		Gateway: config.GatewayConfig{AllowPrivateAddresses: true},
	}))
	t.Cleanup(func() {
		config.ResetServerRuntime()
		if previous != nil {
			_ = config.InitializeServerRuntime(home, previous)
		}
	})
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

// A capture whose keep-out leaves nothing, such as a selection of only a gateway's administrator, is refused
// as an export that finds nothing is, a dry run included, and keeps nothing.
func (s *VersionSourceTestSuite) TestACaptureThatLeavesNothingIsRefused() {
	for _, dryRun := range []bool{false, true} {
		s.Run(map[bool]string{false: "Capture", true: "DryRun"}[dryRun], func() {
			t := s.T()
			f := sourceFixture(t)
			f.exporter.response = &export.ExportResponse{Files: []export.ExportFile{
				{ResourceType: "user", ResourceID: bootstrapAdminID, Content: "id: " + bootstrapAdminID},
			}}

			_, svcErr := f.svc.Capture(context.Background(), CaptureRequest{DryRun: dryRun,
				Selection: &export.ExportRequest{Users: []string{bootstrapAdminID}}})

			require.NotNil(t, svcErr)
			assert.Equal(t, ErrorNothingToCapture.Code, svcErr.Code)
			assert.Empty(t, f.versions.versions)
		})
	}
}

// TestKeptOutIDsAreDefinedByTheBootstrap pins each ID a version leaves out to the bootstrap file that
// defines it, so an ID changed there fails here instead of leaking into versions.
func (s *VersionSourceTestSuite) TestKeptOutIDsAreDefinedByTheBootstrap() {
	const (
		dataPlane      = "../../cmd/server/bootstrap/01-default-resources.yaml"
		quickstartPlan = "../../../quickstart/bootstrap/dp/04-quickstart-admin-console.yaml"
		cpResource     = "../../cmd/cpserver/idp-bootstrap/control-plane-resource-server.yaml"
		cpApp          = "../../../quickstart/bootstrap/cp-sign-in/01-quickstart-cp-console.yaml"
		cpAdminRole    = "../../../quickstart/bootstrap/cp-sign-in/02-quickstart-cp-administrator.yaml"
	)
	definitions := map[string]string{
		constants.SystemResourceServerID: dataPlane,
		bootstrapAdminUserID:             dataPlane,
		bootstrapAdministratorsGroup:     dataPlane,
		bootstrapAdministratorRoleID:     dataPlane,
		bootstrapConsoleApplicationID:    dataPlane,
		quickstartConsoleApplicationID:   quickstartPlan,
		controlPlaneResourceServerID:     cpResource,
		controlPlaneConsoleApplicationID: cpApp,
		controlPlaneAdministratorRoleID:  cpAdminRole,
	}

	for id, file := range definitions {
		content, err := os.ReadFile(file) // #nosec G304 -- the paths are the constants above
		s.Require().NoError(err)
		s.Contains(string(content), "id: "+id, "%s is not defined in %s", id, file)
		s.True(deploymentAdministrationIDs[id] || controlPlaneSignInIDs[id], "%s is not kept out of versions", id)
	}
	s.Len(definitions, len(deploymentAdministrationIDs)+len(controlPlaneSignInIDs))
}

// The quickstart's own Admin Console application is each gateway's own, so no version carries it.
func (s *VersionSourceTestSuite) TestTheQuickstartAdminConsoleIsKeptOutOfVersions() {
	exported := &export.ExportResponse{Files: []export.ExportFile{
		{ResourceType: "application", ResourceID: quickstartConsoleApplicationID,
			Content: "id: " + quickstartConsoleApplicationID},
		{ResourceType: "application", ResourceID: "app-1", Content: "id: app-1"},
	}}

	kept, namesSignIn := keepOutOfVersions(exported)

	s.Require().Len(kept.Files, 1)
	s.Equal("app-1", kept.Files[0].ResourceID)
	s.Empty(namesSignIn)
}
