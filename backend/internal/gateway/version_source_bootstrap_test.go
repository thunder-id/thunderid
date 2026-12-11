// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/constants"
)

type VersionSourceBootstrapTestSuite struct {
	suite.Suite
}

func TestVersionSourceBootstrapTestSuite(t *testing.T) {
	suite.Run(t, new(VersionSourceBootstrapTestSuite))
}

// TestKeptOutIDsAreDefinedByTheBootstrap pins each ID a version leaves out to the bootstrap file that
// defines it, so an ID changed there fails here instead of leaking into versions.
func (s *VersionSourceBootstrapTestSuite) TestKeptOutIDsAreDefinedByTheBootstrap() {
	const (
		dataPlane   = "../../cmd/server/bootstrap/01-default-resources.yaml"
		cpResource  = "../../cmd/cpserver/idp-bootstrap/control-plane-resource-server.yaml"
		cpApp       = "../../../quickstart/bootstrap/cp-sign-in/01-quickstart-cp-console.yaml"
		cpAdminRole = "../../../quickstart/bootstrap/cp-sign-in/02-quickstart-cp-administrator.yaml"
	)
	definitions := map[string]string{
		constants.SystemResourceServerID: dataPlane,
		bootstrapAdminUserID:             dataPlane,
		bootstrapAdministratorsGroup:     dataPlane,
		bootstrapAdministratorRoleID:     dataPlane,
		bootstrapConsoleApplicationID:    dataPlane,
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
