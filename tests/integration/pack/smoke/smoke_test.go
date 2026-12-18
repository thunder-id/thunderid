// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package smoke

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/pack/packtest"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// formerSignInPort is where the pack's separate sign-in plane answered before the Data Plane took
	// that role.
	formerSignInPort = 8091
	// cpConsoleApplicationID is the Control Plane console's client on the Data Plane.
	cpConsoleApplicationID = "01900000-0000-7000-8000-0000000000f2"
)

// The Control Plane sign-in resources and the Data Plane's own administration, none of which a version
// carries.
var neverCaptured = []string{
	"01900000-0000-7000-8000-000000000030",
	"01900000-0000-7000-8000-000000000040",
	"01900000-0000-7000-8000-000000000050",
	"01900000-0000-7000-8000-000000000021",
	cpConsoleApplicationID,
	"01900000-0000-7000-8000-0000000000f6",
}

type SmokeTestSuite struct {
	packtest.Suite
}

func TestSmokeTestSuite(t *testing.T) {
	suite.Run(t, new(SmokeTestSuite))
}

func (ts *SmokeTestSuite) TestEveryPlaneAnswers() {
	for name, baseURL := range map[string]string{
		"data plane":    testutils.PackDPURL(),
		"control plane": testutils.PackCPURL(),
	} {
		status, raw := ts.Call(testutils.PackAnonymous(baseURL), http.MethodGet, "/health/liveness", nil, nil)
		ts.Equal(http.StatusOK, status, "%s: %s", name, raw)
	}

	address := fmt.Sprintf("localhost:%d", formerSignInPort+testutils.PackPortOffset())
	if conn, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		_ = conn.Close()
		ts.Fail("something still answers where the separate sign-in plane did", address)
	}
}

func (ts *SmokeTestSuite) TestOneSignInReachesBothPlanes() {
	status, raw := ts.Call(ts.CP, http.MethodGet, "/gateways", nil, nil)
	ts.Equal(http.StatusOK, status, "the control plane refused the token the data plane signed for it: %s", raw)

	status, raw = ts.Call(testutils.PackDPWithCPToken(), http.MethodGet, "/users", nil, nil)
	ts.Equal(http.StatusOK, status, "the data plane refused the control plane console's token: %s", raw)

	status, raw = ts.Call(ts.DP, http.MethodGet, "/applications", nil, nil)
	ts.Equal(http.StatusOK, status, "the data plane refused the Console token: %s", raw)

	// The control plane takes only a token issued for it, not the data plane's Console token.
	status, _ = ts.Call(testutils.PackCPWithDPToken(), http.MethodGet, "/gateways", nil, nil)
	ts.Equal(http.StatusUnauthorized, status, "the control plane took a token issued for the data plane")

	status, _ = ts.Call(testutils.PackAnonymous(testutils.PackCPURL()), http.MethodGet, "/gateways", nil, nil)
	ts.Equal(http.StatusUnauthorized, status, "the control plane answered a request without a token")
}

// The Control Plane console manages the Data Plane, so the pack ships no console of the Data Plane's
// own, nor the CONSOLE application it signs in with. The tests add that application to the unzipped
// pack in a file of their own, so the shipped bootstrap is the one read.
func (ts *SmokeTestSuite) TestTheDataPlaneShipsNoConsole() {
	dpDir := filepath.Join(testutils.PackHome(), "dp")
	_, err := os.Stat(filepath.Join(dpDir, "apps", "console"))
	ts.True(errors.Is(err, fs.ErrNotExist), "the data plane ships a console app: %v", err)

	bootstrap, err := os.ReadFile(filepath.Join(dpDir, "bootstrap", "01-default-resources.yaml"))
	ts.Require().NoError(err)
	ts.NotContains(string(bootstrap), "clientId: "+testutils.PackConsoleClientID+"\n",
		"the data plane's bootstrap still has the CONSOLE application")

	status, _ := ts.Call(testutils.PackAnonymous(testutils.PackDPURL()), http.MethodGet, "/console/", nil, nil)
	ts.Equal(http.StatusNotFound, status, "the data plane serves a console")

	// Nor does the Control Plane console link to one: a stage's console falls back to /console on its
	// gateway, but the default gateway is where versions are captured from, so it is never a stage.
	var pipeline struct {
		Stages []struct {
			ConsoleURL string `json:"consoleUrl"`
		} `json:"stages"`
	}
	status, raw := ts.Call(ts.CP, http.MethodGet, "/gateways/pipeline", nil, &pipeline)
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	ts.Empty(pipeline.Stages, "the control plane offers a stage, and its console, for the default gateway")
}

func (ts *SmokeTestSuite) TestTheControlPlaneSignInIsReadOnlyOnTheDataPlane() {
	status, raw := ts.Call(testutils.PackDPWithCPToken(), http.MethodDelete, "/applications/"+cpConsoleApplicationID,
		nil, nil)

	ts.Equal(http.StatusBadRequest, status, "the control plane console's client could be deleted: %s", raw)
	ts.Contains(string(raw), "APP-1069", "the refusal is not the one for a resource deployed read only")
}

func (ts *SmokeTestSuite) TestTheDataPlaneIsTheSourceOfVersions() {
	var gateways []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		IsDefault bool   `json:"isDefault"`
	}
	status, raw := ts.Call(ts.CP, http.MethodGet, "/gateways", nil, &gateways)
	ts.Require().Equal(http.StatusOK, status, "%s", raw)
	gatewayID := ""
	for _, gw := range gateways {
		if gw.Name == testutils.PackGatewayName {
			ts.True(gw.IsDefault, "the data plane is not the default gateway")
			gatewayID = gw.ID
		}
	}
	ts.Require().NotEmpty(gatewayID, "the data plane is not registered: %s", raw)

	var version struct {
		Hash      string `json:"version"`
		Resources string `json:"resources"`
	}
	status, raw = ts.Call(ts.CP, http.MethodPost, "/configuration-versions", map[string]any{}, &version)
	ts.Require().Contains([]int{http.StatusCreated, http.StatusOK}, status, "%s", raw)
	ts.NotEmpty(version.Resources)
	for _, id := range neverCaptured {
		ts.False(strings.Contains(version.Resources, id), "the version carries %s", id)
	}

	status, raw = ts.Call(ts.CP, http.MethodPost, "/gateways/"+gatewayID+"/apply",
		map[string]any{"version": version.Hash, "dryRun": true}, nil)
	ts.Equal(http.StatusBadRequest, status, "%s", raw)
	ts.Contains(string(raw), "GTW-1044")
}
