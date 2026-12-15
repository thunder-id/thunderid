// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// A version is captured from the default gateway, so a capture is refused, and keeps nothing, when there is no
// default gateway, when the one there is refuses the export, and when it does not answer.
func (ts *ControlPlaneTestSuite) TestACaptureTheDefaultGatewayCannotServeIsRefused() {
	status, raw := ts.call(http.MethodPost, "/configuration-versions", map[string]any{}, nil)
	ts.GreaterOrEqual(status, http.StatusBadRequest, string(raw))
	ts.Contains(string(raw), "GTW-1046", "a capture without a default gateway")

	ts.registerGatewayAt(testutils.DataPlaneURL, "not-the-management-key", true)
	status, raw = ts.call(http.MethodPost, "/configuration-versions", map[string]any{}, nil)
	ts.GreaterOrEqual(status, http.StatusBadRequest, string(raw))
	ts.Contains(string(raw), "GTW-1047", "a default gateway that refuses the export")
}

// A default gateway that does not answer is reported, not hidden behind a version.
func (ts *ControlPlaneTestSuite) TestACaptureFromADefaultGatewayThatDoesNotAnswerIsRefused() {
	ts.registerGatewayAt("https://127.0.0.1:1", testutils.ManagementAPIKey, true)

	status, raw := ts.call(http.MethodPost, "/configuration-versions", map[string]any{}, nil)
	ts.GreaterOrEqual(status, http.StatusBadRequest, string(raw))
	ts.Contains(string(raw), "GTW-5001", "a default gateway that does not answer")
}

// A Console page may connect to every registered gateway and a sign-in page to none, so the Control Plane names
// each gateway's origin in the connect-src of the Console's pages only.
func (ts *ControlPlaneTestSuite) TestTheConsoleMayConnectToEachGatewayAndTheSignInPageToNone() {
	ts.registerSource()
	ts.registerTarget()

	connectSrc := func(path string) string {
		_, header := ts.cspOf(path)
		for _, directive := range strings.Split(header, ";") {
			if directive = strings.TrimSpace(directive); strings.HasPrefix(directive, "connect-src") {
				return directive
			}
		}
		return ""
	}

	// The origins are read from the registry and kept for ten seconds, so a gateway registered just now shows
	// within that time.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) &&
		!strings.Contains(connectSrc("/console/"), testutils.TargetDataPlaneURL) {
		time.Sleep(time.Second)
	}
	console := connectSrc("/console/")
	ts.Contains(console, testutils.DataPlaneURL)
	ts.Contains(console, testutils.TargetDataPlaneURL)
	signIn := connectSrc("/gate/")
	ts.NotEmpty(signIn, "a sign-in page has a connect-src")
	ts.NotContains(signIn, testutils.DataPlaneURL)
	ts.NotContains(signIn, testutils.TargetDataPlaneURL)
}

// cspOf requests a page and returns the name and value of its Content-Security-Policy header, enforcing or
// report only.
func (ts *ControlPlaneTestSuite) cspOf(path string) (string, string) {
	ts.T().Helper()
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+path, nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetNoRedirectHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	for _, name := range []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"} {
		if value := resp.Header.Get(name); value != "" {
			return name, value
		}
	}
	return "", ""
}

// controlPlaneAdministratorRoleID is a resource the default gateway signs operators in to the control plane
// with, which no other gateway has.
const controlPlaneAdministratorRoleID = "01900000-0000-7000-8000-0000000000f6"

// A capture is refused, and keeps nothing, when a resource it would carry names a resource operators sign in
// to the control plane with, and the refusal names each place.
func (ts *ControlPlaneTestSuite) TestACaptureNamingAControlPlaneSignInResourceIsRefusedNamingEachPlace() {
	ts.registerSource()
	var first, second string
	ts.atSource(func() {
		for _, place := range []*string{&first, &second} {
			id, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
				Handle: unique("names-sign-in"), Name: unique("Names a sign-in resource"),
				Description: "Signs in with " + controlPlaneAdministratorRoleID, ProjectID: defaultProjectID,
			})
			ts.Require().NoError(err)
			*place = id
			ts.T().Cleanup(func() { ts.atSource(func() { _ = testutils.DeleteOrganizationUnit(id) }) })
		}
	})
	before := ts.versionCount()

	for name, selection := range map[string]map[string]any{
		"selected": {"organizationUnits": []string{first, second}},
		"all":      nil,
	} {
		request := map[string]any{}
		if selection != nil {
			request["selection"] = selection
		}
		status, raw := ts.call(http.MethodPost, "/configuration-versions", request, nil)
		ts.Equal(http.StatusBadRequest, status, "%s: %s", name, raw)
		ts.Contains(string(raw), "GTW-1045", name)
		ts.Contains(string(raw), "organization_unit/"+first, "%s: the first place is not named", name)
		ts.Contains(string(raw), "organization_unit/"+second, "%s: the second place is not named", name)
	}
	ts.Equal(before, ts.versionCount(), "a refused capture kept a version")
}

// versionCount is how many versions the control plane holds.
func (ts *ControlPlaneTestSuite) versionCount() int {
	ts.T().Helper()
	var versions []json.RawMessage
	status, raw := ts.call(http.MethodGet, "/configuration-versions", nil, &versions)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	return len(versions)
}

// A dry run answers with what the capture would hold, its hash and the values it refers to, and keeps
// nothing: it has no number, name or note, and no version is added.
func (ts *ControlPlaneTestSuite) TestADryRunKeepsNothingAndAnswersWithWhatItWouldHold() {
	ts.registerSource()
	appID := ts.createSourceApplication(unique("dry-run"))
	before := ts.versionCount()

	var dry struct {
		Number     int    `json:"number"`
		Version    string `json:"version"`
		Name       string `json:"name"`
		Note       string `json:"note"`
		Resources  string `json:"resources"`
		References []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"references"`
	}
	status, raw := ts.call(http.MethodPost, "/configuration-versions", map[string]any{
		"dryRun": true, "name": "kept", "note": "kept",
		"selection": map[string]any{"applications": []string{appID}},
	}, &dry)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.NotEmpty(dry.Version)
	ts.Contains(dry.Resources, appID)
	ts.Zero(dry.Number, "a dry run was given a number")
	ts.Empty(dry.Name)
	ts.Empty(dry.Note)
	names := []string{}
	for _, reference := range dry.References {
		names = append(names, reference.Name)
	}
	ts.Contains(names, variableName("APPLICATION", appID, "CLIENT_SECRET"), "the secret the capture refers to")
	ts.Equal(before, ts.versionCount(), "a dry run kept a version")

	status, raw = ts.call(http.MethodGet, "/configuration-versions/"+dry.Version, nil, nil)
	ts.Equal(http.StatusNotFound, status, "a dry run's hash names a version that was kept: %s", raw)
}

// A field a capture does not have is refused rather than dropped, so a request that meant something else is
// not read as a capture of everything.
func (ts *ControlPlaneTestSuite) TestACaptureWithAnUnknownFieldIsRefused() {
	ts.registerSource()
	before := ts.versionCount()

	status, raw := ts.call(http.MethodPost, "/configuration-versions", map[string]any{"current": true}, nil)
	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "GTW-1007")
	ts.Equal(before, ts.versionCount(), "a refused capture kept a version")
}

// A capture of a selection holds what the picked resources name with them, and is neither deployed by auto
// sync nor what "latest" applies: that stays the newest full version.
func (ts *ControlPlaneTestSuite) TestASelectionCaptureHoldsWhatItNamesAndIsNeitherAutoAppliedNorLatest() {
	ts.registerSource()
	gatewayID := ts.registerTarget()
	ts.setGatewaySettings(map[string]any{"projects": map[string]any{
		defaultProjectID: map[string]any{"autoSync": true, "firstGateway": gatewayID},
	}})
	parent := ts.authorUnit("selection-parent")
	var child string
	ts.atSource(func() {
		var err error
		child, err = testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
			Handle: unique("selection-child"), Name: "Selection child", Parent: &parent, ProjectID: defaultProjectID,
		})
		ts.Require().NoError(err)
	})
	ts.T().Cleanup(func() { ts.atSource(func() { _ = testutils.DeleteOrganizationUnit(child) }) })

	full := ts.captureVersion("everything", nil)
	held := ts.appliedVersionBeforeAndAfterSync(gatewayID, full)
	selected := ts.captureVersion("only the child", map[string]any{"organizationUnits": []string{child}})
	ts.NotEqual(full, selected)

	var version struct {
		Resources string `json:"resources"`
	}
	status, raw := ts.call(http.MethodGet, "/configuration-versions/"+selected, nil, &version)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(version.Resources, child)
	ts.Contains(version.Resources, parent, "what the picked resource names was not captured with it")

	time.Sleep(3 * time.Second)
	ts.Equal(held, ts.appliedVersionOf(gatewayID), "a selection capture was deployed to the first gateway")

	var dryRun struct {
		Diff struct {
			ToVersion string `json:"toVersion"`
		} `json:"diff"`
	}
	status, raw = ts.call(http.MethodPost, "/gateways/"+gatewayID+"/apply",
		map[string]any{"version": "latest", "dryRun": true}, &dryRun)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(full, dryRun.Diff.ToVersion, "latest applied a version captured from a selection")
}

// appliedVersionBeforeAndAfterSync waits for auto sync to deploy a version to a gateway and returns what the
// gateway then holds.
func (ts *ControlPlaneTestSuite) appliedVersionBeforeAndAfterSync(gatewayID, version string) string {
	ts.T().Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if held := ts.appliedVersionOf(gatewayID); held == version {
			return held
		}
		time.Sleep(time.Second)
	}
	ts.Require().Equal(version, ts.appliedVersionOf(gatewayID), "auto sync did not deploy the capture of everything")
	return ""
}

// The default gateway exports value references to the management key alone, and the key is exported nothing
// else, so it never reads a value.
func (ts *ControlPlaneTestSuite) TestTheExportRefusesValueReferencesToATokenAndAnythingElseToTheKey() {
	unit := ts.authorUnit("export-keys")
	status, raw := ts.callAtSource(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{unit}, "options": map[string]any{"valueReferences": true},
	}, nil)
	ts.Equal(http.StatusForbidden, status, string(raw))
	ts.Contains(string(raw), "EXP-1007", "value references asked by a token")

	status, raw = ts.toDataPlane(http.MethodPost, "/export", map[string]any{"organizationUnits": []string{unit}})
	ts.Equal(http.StatusForbidden, status, string(raw))
	ts.Contains(string(raw), "EXP-1008", "an export of values asked by the key")

	status, raw = ts.toDataPlane(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{unit}, "options": map[string]any{"valueReferences": true},
	})
	ts.Equal(http.StatusOK, status, "the key's export of references: %s", raw)
}
