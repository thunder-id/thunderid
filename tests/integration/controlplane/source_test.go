// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// The Control Plane's default gateway is where configuration is authored and where a version is captured
// from, and it is never deployed to. The suite's first Data Plane plays it, and its second Data Plane is
// the gateway a version is deployed to. Both accept the management tokens of the suite's trusted issuer,
// so the suite authors on the first and reads the second as the Control Plane's operator does.

// sourceMu serializes the tests' use of the shared API helpers while they point at the default gateway.
var sourceMu sync.Mutex

// atSource runs fn with the shared API helpers, which call testutils.TestServerURL, pointed at the default
// gateway, so a test authors there with them. The suite's tests run one after another.
func (ts *ControlPlaneTestSuite) atSource(fn func()) {
	sourceMu.Lock()
	defer sourceMu.Unlock()
	previous := testutils.TestServerURL
	testutils.TestServerURL = testutils.DataPlaneURL
	defer func() { testutils.TestServerURL = previous }()
	fn()
}

// registerSource registers the suite's first Data Plane as this Control Plane's default gateway for one test.
func (ts *ControlPlaneTestSuite) registerSource() string {
	ts.T().Helper()
	return ts.registerDataPlaneAt(testutils.DataPlaneURL, true)
}

// registerTarget registers the suite's second Data Plane for one test, as a gateway a version is deployed
// to. Register the default gateway first.
func (ts *ControlPlaneTestSuite) registerTarget() string {
	ts.T().Helper()
	return ts.registerDataPlaneAt(testutils.TargetDataPlaneURL, false)
}

// registerDataPlaneAt registers the Data Plane at baseURL for one test, as the default gateway when
// isDefault is set.
func (ts *ControlPlaneTestSuite) registerDataPlaneAt(baseURL string, isDefault bool) string {
	ts.T().Helper()
	return ts.registerGatewayAt(baseURL, testutils.ManagementAPIKey, isDefault)
}

// registerGatewayAt registers a gateway at baseURL presenting key, as the default gateway when isDefault is
// set, and removes it when the test ends. The Data Planes are trusted by their own certificate.
func (ts *ControlPlaneTestSuite) registerGatewayAt(baseURL, key string, isDefault bool) string {
	ts.T().Helper()
	// The data planes are bootstrapped in homes of their own, beside the control plane's, and the
	// second is a copy of the first, so one certificate is both's.
	outDir := filepath.Dir(filepath.Dir(testutils.GetExtractedProductHome()))
	certificates, err := filepath.Glob(filepath.Join(outDir, filepath.Base(testutils.DataPlaneExtractedDir), "*",
		"config", "certs", "server.cert"))
	ts.Require().NoError(err)
	ts.Require().NotEmpty(certificates, "the data plane's certificate was not found")
	certificate, err := os.ReadFile(certificates[0])
	ts.Require().NoError(err, "the data plane's certificate is what it is trusted by")
	var registered struct {
		ID string `json:"id"`
	}
	status, raw := ts.call(http.MethodPost, "/gateways", map[string]any{
		"name":          unique("data-plane"),
		"baseUrl":       baseURL,
		"key":           key,
		"caCertificate": string(certificate),
		"isDefault":     isDefault,
	}, &registered)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/gateways/"+registered.ID, nil, nil) })
	return registered.ID
}

// authorUnit creates a root organization unit on the default gateway, in the default project, and removes it
// when the test ends. It returns the unit's ID.
func (ts *ControlPlaneTestSuite) authorUnit(prefix string) string {
	ts.T().Helper()
	var id string
	ts.atSource(func() {
		var err error
		id, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
			Handle: unique(prefix), Name: "Authored " + prefix, ProjectID: defaultProjectID,
		})
		ts.Require().NoError(err)
	})
	ts.T().Cleanup(func() { ts.atSource(func() { _ = testutils.DeleteOrganizationUnit(id) }) })
	return id
}

// captureVersion captures a version of the default gateway holding what selection names, as an export request
// does, or every resource when selection is nil, and returns the version's hash.
func (ts *ControlPlaneTestSuite) captureVersion(note string, selection map[string]any) string {
	ts.T().Helper()
	request := map[string]any{"note": note}
	if selection != nil {
		request["selection"] = selection
	}
	var captured struct {
		Version string `json:"version"`
	}
	status, raw := ts.call(http.MethodPost, "/configuration-versions", request, &captured)
	ts.Require().Contains([]int{http.StatusCreated, http.StatusOK}, status, string(raw))
	return captured.Version
}

// captureGatewayKey is the key the control plane presents to the stand-in gateways its tests register.
const captureGatewayKey = "capture-gateway-key"

// variableName is how an export names a resource's value, as testutils.ExportVariableName spells it.
func variableName(resourceType, id, field string) string {
	return testutils.ExportVariableName(resourceType, id, field)
}

// createResourceServer creates a resource server on the control plane and returns its id.
func (ts *ControlPlaneTestSuite) createResourceServer(name, identifier string) string {
	ts.T().Helper()
	var created struct {
		ID string `json:"id"`
	}
	status, raw := ts.call(http.MethodPost, "/resource-servers", map[string]any{
		"name":       name,
		"identifier": identifier,
		"ouId":       ts.ouID,
		"delimiter":  ".",
	}, &created)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.T().Cleanup(func() { _ = testutils.DeleteResourceServer(created.ID) })
	return created.ID
}

// callAtSource sends a JSON request to the default gateway as the Control Plane's operator and decodes a
// successful answer into out.
func (ts *ControlPlaneTestSuite) callAtSource(method, path string, in, out any) (int, []byte) {
	ts.T().Helper()
	var status int
	var raw []byte
	ts.atSource(func() { status, raw = ts.call(method, path, in, out) })
	return status, raw
}

// toTarget sends a JSON request to the second Data Plane as a deployment pipeline does, with the management
// API key, and returns the status and body.
func (ts *ControlPlaneTestSuite) toTarget(method, path string, in any) (int, []byte) {
	ts.T().Helper()
	return ts.toDataPlaneAt(testutils.TargetDataPlaneURL, method, path, in)
}

// applyToTarget sends an apply request to the gateway, and when the gateway lacks values the version refers to
// (GTW-1017), sets each on the second Data Plane as an operator does before a first apply, and sends it again.
func (ts *ControlPlaneTestSuite) applyToTarget(gatewayID string, in, out any) (int, []byte) {
	ts.T().Helper()
	path := "/gateways/" + gatewayID + "/apply"
	status, raw := ts.call(http.MethodPost, path, in, out)
	for attempt := 0; attempt < 3 && status == http.StatusConflict; attempt++ {
		var refused struct {
			Code        string `json:"code"`
			Description struct {
				Params struct {
					Missing string `json:"missing"`
				} `json:"params"`
			} `json:"description"`
		}
		if json.Unmarshal(raw, &refused) != nil || refused.Code != "GTW-1017" {
			break
		}
		for _, entry := range strings.Split(refused.Description.Params.Missing, "; ") {
			kind, name, ok := strings.Cut(entry, " ")
			ts.Require().True(ok, entry)
			collection := map[string]string{"variable": "variables", "secret": "secrets"}[kind]
			ts.Require().NotEmpty(collection, entry)
			written, body := ts.toTarget(http.MethodPut, "/"+collection+"/"+name, map[string]any{"value": unique("value")})
			ts.Require().Less(written, http.StatusBadRequest, "%s: %s", entry, body)
		}
		status, raw = ts.call(http.MethodPost, path, in, out)
	}
	return status, raw
}

// setGatewaySettings writes the gateway server-config section on the control plane for one test and puts it
// back as it was when the test ends.
func (ts *ControlPlaneTestSuite) setGatewaySettings(settings map[string]any) {
	ts.T().Helper()
	var layers struct {
		Writable json.RawMessage `json:"writable"`
	}
	status, raw := ts.call(http.MethodGet, "/server-config/gateway", nil, &layers)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	original := layers.Writable
	if len(original) == 0 || string(original) == "null" {
		original = json.RawMessage(`{}`)
	}
	ts.T().Cleanup(func() {
		ts.send(testutils.GetHTTPClient(), http.MethodPut, "/server-config/gateway", "application/json", original)
	})
	status, raw = ts.call(http.MethodPut, "/server-config/gateway", settings, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))
}

// appliedVersionOf reads the version a gateway holds.
func (ts *ControlPlaneTestSuite) appliedVersionOf(gatewayID string) string {
	ts.T().Helper()
	var held struct {
		Applied string `json:"appliedVersion"`
	}
	status, raw := ts.call(http.MethodGet, "/gateways/"+gatewayID+"/applied-version", nil, &held)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	return held.Applied
}

// createSourceApplication creates a confidential application on the default gateway, whose secret a version
// refers to by name, and removes it when the test ends. It returns the application's id.
func (ts *ControlPlaneTestSuite) createSourceApplication(clientID string) string {
	ts.T().Helper()
	var id string
	ts.atSource(func() {
		var err error
		id, err = testutils.CreateApplication(testutils.Application{
			ProjectID: defaultProjectID, Name: clientID, ClientID: clientID, ClientSecret: unique("secret"),
			RedirectURIs: []string{"https://dry-run.example.com/callback"},
		})
		ts.Require().NoError(err)
	})
	ts.T().Cleanup(func() { ts.atSource(func() { _ = testutils.DeleteApplication(id) }) })
	return id
}
