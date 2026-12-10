// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package packtest holds what the suites that run against the quickstart pack share: a base suite
// with a client for each plane, and the helpers that author on the default gateway and deploy a
// version of it to the staging gateway.
package packtest

import (
	"fmt"
	"net/http"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// DefaultOUID is the organization unit the pack bootstraps on every plane.
	DefaultOUID = "01900000-0000-7000-8000-000000000001"
	// DefaultProjectID is the project the pack bootstraps on the Control Plane, which every application
	// authored there has to belong to.
	DefaultProjectID = "01900000-0000-7000-8000-000000000002"
	// DefaultAuthFlowID is the login flow every default application of the pack signs in with.
	DefaultAuthFlowID = "01900000-0000-7000-8000-000000000068"
)

// Suite is the base of the suites that author on the default gateway, deploy a version of it to the
// staging gateway, and prove the result there. Embed it in a suite and run that with suite.Run.
type Suite struct {
	suite.Suite
	// CP is the Control Plane, which captures versions and deploys them.
	CP *testutils.PackPlane
	// DP is the Data Plane, the default gateway, where configuration is authored.
	DP *testutils.PackPlane
	// Staging is the second Data Plane, which a version is deployed to.
	Staging *testutils.PackPlane
}

// SetupSuite gives the suite a client for each plane.
func (s *Suite) SetupSuite() {
	s.Require().True(testutils.IsPackRun(), "the pack suite runs through make test_integration_pack")
	s.CP = testutils.PackCP()
	s.DP = testutils.PackDP()
	s.Staging = testutils.PackStaging()
}

// Unique returns a name no other test, and no earlier run of this one, has used.
func Unique(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

// Call sends a request to a plane and fails the test when it cannot be sent.
func (s *Suite) Call(plane *testutils.PackPlane, method, path string, in, out any) (int, []byte) {
	s.T().Helper()
	status, raw, err := plane.Do(method, path, in, out)
	s.Require().NoError(err, "%s %s", method, path)
	return status, raw
}

// Deploy captures a version of the default gateway holding what selection names, as an export request
// does, and deploys it to the staging gateway after setting values there.
func (s *Suite) Deploy(selection map[string]any, values ...testutils.PackValue) {
	s.T().Helper()
	s.Require().NoError(testutils.PackDeployToStaging(selection, values))
}

// RemoveOnCleanup deletes a resource from the default gateway when the test ends. What a deploy left on
// the staging gateway goes with the next deploy that does not carry it.
func (s *Suite) RemoveOnCleanup(path string) {
	s.T().Cleanup(func() {
		s.Call(s.DP, http.MethodDelete, path, nil, nil)
	})
}

// CreateClientCredentialsApp creates a confidential application on the default gateway and removes it
// when the test ends. The values a deploy of it needs on the staging gateway are returned.
func (s *Suite) CreateClientCredentialsApp(clientID, clientSecret string) (string, []testutils.PackValue) {
	s.T().Helper()
	var created struct {
		ID string `json:"id"`
	}
	status, raw := s.Call(s.DP, http.MethodPost, "/applications", map[string]any{
		"name":                      clientID,
		"description":               "Created on the default gateway by the pack suite",
		"ouId":                      DefaultOUID,
		"projectId":                 DefaultProjectID,
		"type":                      "m2m",
		"isRegistrationFlowEnabled": false,
		"inboundAuthConfig": []map[string]any{{
			"type": "oauth2",
			"config": map[string]any{
				"clientId":                clientID,
				"clientSecret":            clientSecret,
				"grantTypes":              []string{"client_credentials"},
				"tokenEndpointAuthMethod": "client_secret_basic",
			},
		}},
	}, &created)
	s.Require().Equal(http.StatusCreated, status, string(raw))
	s.RemoveOnCleanup("/applications/" + created.ID)
	return created.ID, []testutils.PackValue{
		{Name: testutils.PackExportVariable("application", created.ID, "CLIENT_ID"), Value: clientID},
		{Name: testutils.PackExportVariable("application", created.ID, "CLIENT_SECRET"), Value: clientSecret, Secret: true},
	}
}
