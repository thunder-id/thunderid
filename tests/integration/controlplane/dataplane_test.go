// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// importOutcome is what an import answers with.
type importOutcome struct {
	Summary struct {
		Imported int `json:"imported"`
		Failed   int `json:"failed"`
	} `json:"summary"`
	Results []struct {
		ResourceType string `json:"resourceType"`
		Status       string `json:"status"`
		Code         string `json:"code"`
		Message      string `json:"message"`
	} `json:"results"`
}

// toDataPlane sends a JSON request to the Data Plane as a deployment pipeline does, with the
// management API key, and returns the status and body.
func (ts *ControlPlaneTestSuite) toDataPlane(method, path string, in any) (int, []byte) {
	ts.T().Helper()
	body, err := json.Marshal(in)
	ts.Require().NoError(err)
	req, err := http.NewRequest(method, testutils.DataPlaneURL+path, bytes.NewReader(body))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(testutils.ManagementAPIKeyHeader, testutils.ManagementAPIKey)
	resp, err := testutils.GetNoRedirectHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	return resp.StatusCode, raw
}

// importToDataPlane imports content into the Data Plane's runtime.
func (ts *ControlPlaneTestSuite) importToDataPlane(content string) importOutcome {
	ts.T().Helper()
	status, raw := ts.toDataPlane(http.MethodPost, "/import", map[string]any{
		"content": content,
		"options": map[string]any{"target": "runtime", "continueOnError": true},
	})
	ts.Require().Equal(http.StatusOK, status, string(raw))
	var outcome importOutcome
	ts.Require().NoError(json.Unmarshal(raw, &outcome), string(raw))
	return outcome
}

// What the Control Plane exports is what a Data Plane imports: the Data Plane fills each reference
// from the values it holds, and refuses a resource it holds no value for rather than storing the
// reference text where the value belongs.
func (ts *ControlPlaneTestSuite) TestADataPlaneImportsTheExportWithItsOwnValues() {
	ouHandle := unique("dp-ou")
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:    ouHandle,
		Name:      "Data Plane suite",
		ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ouID) }()

	name := unique("DP Import App")
	appID, err := testutils.CreateApplication(testutils.Application{
		ProjectID:    defaultProjectID,
		Name:         name,
		ClientID:     unique("cp-only-client"),
		ClientSecret: unique("cp-only-secret"),
		RedirectURIs: []string{"https://dp-import.example.com/callback"},
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteApplication(appID) }()

	var exported struct {
		Resources string `json:"resources"`
	}
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{ouID},
		"applications":      []string{appID},
	}, &exported)
	ts.Require().Equal(http.StatusOK, status, string(raw))

	clientIDName := variableName("APPLICATION", appID, "CLIENT_ID")
	clientSecretName := variableName("APPLICATION", appID, "CLIENT_SECRET")
	redirectURIsName := variableName("APPLICATION", appID, "REDIRECT_URIS")
	// The test application is flow native, so it holds a Flow Secret its export refers to as well.
	flowSecretName := variableName("APPLICATION", appID, "FLOW_SECRET")

	outcome := ts.importToDataPlane(exported.Resources)
	ts.Equal(1, outcome.Summary.Failed, "an application was imported with no values for its references")
	refused := false
	for _, result := range outcome.Results {
		if result.ResourceType == "application" && result.Status == "failed" {
			refused = true
			ts.Equal("IMP-1006", result.Code, result.Message)
		}
	}
	ts.True(refused, "the application was not the resource refused: %+v", outcome.Results)

	clientID := unique("dp-client")
	clientSecret := unique("dp-secret")
	status, raw = ts.toDataPlane(http.MethodPut, "/variables/"+clientIDName, map[string]any{"value": clientID})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))
	status, raw = ts.toDataPlane(http.MethodPut, "/secrets/"+clientSecretName, map[string]any{"value": clientSecret})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))
	status, raw = ts.toDataPlane(http.MethodPut, "/variables/"+redirectURIsName,
		map[string]any{"value": `["https://dp.example.com/callback"]`})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))
	status, raw = ts.toDataPlane(http.MethodPut, "/secrets/"+flowSecretName,
		map[string]any{"value": unique("dp-flow-secret")})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))

	outcome = ts.importToDataPlane(exported.Resources)
	ts.Require().Equal(0, outcome.Summary.Failed, "%+v", outcome.Results)

	// The Data Plane answers for the client with the values it holds, not the Control Plane's.
	form := url.Values{"grant_type": {"client_credentials"}}
	req, err := http.NewRequest(http.MethodPost, testutils.DataPlaneURL+"/oauth2/token",
		strings.NewReader(form.Encode()))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, clientSecret)
	resp, err := testutils.GetNoRedirectHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	tokenBody, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, resp.StatusCode, fmt.Sprintf("the client the data plane holds was refused: %s", tokenBody))
}

// flowStart is what a flow initiation answers with, when it starts the flow or refuses to.
type flowStart struct {
	FlowStatus string `json:"flowStatus"`
	Code       string `json:"code"`
}

// startFlowOnDataPlane initiates an authentication flow for the application on the Data Plane,
// presenting the Flow Secret as a backend application does.
func (ts *ControlPlaneTestSuite) startFlowOnDataPlane(appID, flowSecret string) flowStart {
	ts.T().Helper()
	body, err := json.Marshal(map[string]any{"applicationId": appID, "flowType": "AUTHENTICATION"})
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testutils.DataPlaneURL+"/flow/execute", bytes.NewReader(body))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(testutils.FlowSecretHeaderName, flowSecret)
	resp, err := testutils.GetNoRedirectHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	var started flowStart
	ts.Require().NoError(json.Unmarshal(raw, &started), string(raw))
	return started
}

// An application's Flow Secret reaches the Data Plane the way its client secret does: the export
// refers to it, the Data Plane refuses the application until it holds the value, and once it holds the
// Control Plane's value, the Flow Secret the Control Plane issued starts a flow there, rather than one
// the Data Plane generated on import.
func (ts *ControlPlaneTestSuite) TestADataPlaneAcceptsTheFlowSecretTheControlPlaneIssued() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:    unique("dp-flow-secret-ou"),
		Name:      "Data Plane Flow Secret suite",
		ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ouID) }()

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID: ouID, ProjectID: defaultProjectID, Name: unique("DP Flow Secret App"), Type: "custom", Embedded: true,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteApplication(appID) }()
	flowSecret := testutils.GetFlowSecret(appID)
	ts.Require().NotEmpty(flowSecret, "the application was not issued a Flow Secret")

	var exported struct {
		Resources string `json:"resources"`
	}
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{ouID},
		"applications":      []string{appID},
	}, &exported)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	flowSecretName := variableName("APPLICATION", appID, "FLOW_SECRET")
	ts.Contains(exported.Resources, "flowSecret: sec:"+flowSecretName)
	ts.NotContains(exported.Resources, flowSecret, "the export carries the Flow Secret in the clear")

	outcome := ts.importToDataPlane(exported.Resources)
	ts.Equal(1, outcome.Summary.Failed, "an application was imported with no value for its Flow Secret")
	refused := false
	for _, result := range outcome.Results {
		if result.ResourceType == "application" && result.Status == "failed" {
			refused = true
			ts.Equal("IMP-1006", result.Code, result.Message)
		}
	}
	ts.True(refused, "the application was not the resource refused: %+v", outcome.Results)

	status, raw = ts.toDataPlane(http.MethodPut, "/secrets/"+flowSecretName, map[string]any{"value": flowSecret})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))
	outcome = ts.importToDataPlane(exported.Resources)
	ts.Require().Equal(0, outcome.Summary.Failed, "%+v", outcome.Results)

	started := ts.startFlowOnDataPlane(appID, flowSecret)
	ts.Equal("INCOMPLETE", started.FlowStatus, "the Flow Secret the Control Plane issued was refused: %+v", started)
	ts.Equal("FES-1012", ts.startFlowOnDataPlane(appID, unique("wrong-flow-secret")).Code,
		"a Flow Secret the Data Plane does not hold started a flow")
}

// A resource server the Control Plane exports is held by the Data Plane under the identifier the
// Data Plane holds a value for, not the Control Plane's.
//
// The management key a deployment pipeline holds reaches only the import and the variable store, so
// what the Data Plane holds is read back through the import: a resource server is refused an
// identifier another already has.
func (ts *ControlPlaneTestSuite) TestADataPlaneHoldsAResourceServerUnderItsOwnIdentifier() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:    unique("dp-rs-ou"),
		Name:      "Data Plane resource server suite",
		ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ouID) }()

	name := unique("DP Import Orders")
	cpIdentifier := "https://" + unique("cp-only-orders") + ".example.com"
	var created struct {
		ID string `json:"id"`
	}
	status, raw := ts.call(http.MethodPost, "/resource-servers", map[string]any{
		"name":        name,
		"description": "Orders: read and write",
		"identifier":  cpIdentifier,
		"ouId":        ouID,
		"delimiter":   ":",
	}, &created)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	defer func() { _ = testutils.DeleteResourceServerWithChildren(created.ID) }()
	status, raw = ts.call(http.MethodPost, "/resource-servers/"+created.ID+"/resources", map[string]any{
		"name": "Orders", "handle": "orders",
	}, nil)
	ts.Require().Equal(http.StatusCreated, status, string(raw))

	var exported struct {
		Resources string `json:"resources"`
	}
	status, raw = ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{ouID},
		"resourceServers":   []string{created.ID},
	}, &exported)
	ts.Require().Equal(http.StatusOK, status, string(raw))

	outcome := ts.importToDataPlane(exported.Resources)
	ts.Equal(1, outcome.Summary.Failed, "a resource server was imported with no value for its identifier")

	identifier := "https://" + unique("dp-orders") + ".example.com"
	variable := variableName("RESOURCE_SERVER", created.ID, "IDENTIFIER")
	status, raw = ts.toDataPlane(http.MethodPut, "/variables/"+variable, map[string]any{"value": identifier})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))

	outcome = ts.importToDataPlane(exported.Resources)
	ts.Require().Equal(0, outcome.Summary.Failed, "%+v", outcome.Results)

	probe := func(identifier string) importOutcome {
		return ts.importToDataPlane(fmt.Sprintf("resource_type: resource_server\nname: %s\nidentifier: %s\nouId: %s\n",
			unique("DP Probe Orders"), identifier, ouID))
	}
	outcome = probe(identifier)
	ts.Require().Len(outcome.Results, 1)
	ts.Equal("RES-1013", outcome.Results[0].Code, "the data plane does not hold the identifier it was given: %+v",
		outcome.Results)
	outcome = probe(cpIdentifier)
	ts.Equal(0, outcome.Summary.Failed, "the data plane holds the control plane's identifier: %+v", outcome.Results)
}

// A resource server the Control Plane shares carries its sharing policies to the Data Plane: the export holds them,
// and the Data Plane records them when it imports the export. A shared resource server stays in its organization unit,
// so an import moving it shows the Data Plane holds the policy.
func (ts *ControlPlaneTestSuite) TestADataPlaneRecordsTheSharingOfAResourceServer() {
	ownerID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: unique("dp-rs-share-ou"), Name: "Data Plane shared resource server owner", ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ownerID) }()
	childID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: unique("dp-rs-share-child"), Name: "Data Plane shared resource server child", Parent: &ownerID,
		ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(childID) }()
	otherID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: unique("dp-rs-share-other"), Name: "Data Plane shared resource server other", ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(otherID) }()

	name := unique("DP Shared Orders")
	var created struct {
		ID string `json:"id"`
	}
	status, raw := ts.call(http.MethodPost, "/resource-servers", map[string]any{
		"name":       name,
		"identifier": "https://" + unique("cp-shared-orders") + ".example.com",
		"ouId":       ownerID,
	}, &created)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	defer func() { _ = testutils.DeleteResourceServerWithChildren(created.ID) }()

	var policy struct {
		ID string `json:"id"`
	}
	status, raw = ts.call(http.MethodPost, "/resource-servers/"+created.ID+"/sharing-policies", map[string]any{
		"childUnits": map[string]any{"mode": "selected", "units": []map[string]any{
			{"ouId": childID, "reach": "unit"},
		}},
	}, &policy)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	defer func() {
		_, _ = ts.call(http.MethodDelete, "/resource-servers/"+created.ID+"/sharing-policies/"+policy.ID, nil, nil)
	}()

	var exported struct {
		Resources string `json:"resources"`
	}
	status, raw = ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{ownerID, childID, otherID},
		"resourceServers":   []string{created.ID},
	}, &exported)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().Contains(exported.Resources, "sharingPolicies:", "the export carries the sharing")
	ts.Contains(exported.Resources, childID)

	variable := variableName("RESOURCE_SERVER", created.ID, "IDENTIFIER")
	status, raw = ts.toDataPlane(http.MethodPut, "/variables/"+variable, map[string]any{
		"value": "https://" + unique("dp-shared-orders") + ".example.com",
	})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))

	outcome := ts.importToDataPlane(exported.Resources)
	ts.Require().Equal(0, outcome.Summary.Failed, "%+v", outcome.Results)

	moved := strings.Replace(exported.Resources, "ouId: "+ownerID, "ouId: "+otherID, 1)
	ts.Require().NotEqual(exported.Resources, moved)
	outcome = ts.importToDataPlane(moved)
	var codes []string
	for _, result := range outcome.Results {
		if result.ResourceType == "resource_server" {
			codes = append(codes, result.Code)
		}
	}
	ts.Equal([]string{"RES-1037"}, codes, "the data plane holds the policy, so the shared resource server stays")
}

// A resource server the Control Plane shares with every organization unit reaches the Data Plane still shared with
// every organization unit. The policy states nothing but allUnits, so the export has to keep that section even though
// it holds no fields.
func (ts *ControlPlaneTestSuite) TestADataPlaneRecordsADeploymentWideSharingOfAResourceServer() {
	ownerID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: unique("dp-rs-wide-ou"), Name: "Data Plane widely shared resource server owner",
		ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(ownerID) }()

	name := unique("DP Widely Shared Orders")
	identifier := "https://" + unique("cp-wide-orders") + ".example.com"
	var created struct {
		ID string `json:"id"`
	}
	status, raw := ts.call(http.MethodPost, "/resource-servers", map[string]any{
		"name": name, "identifier": identifier, "ouId": ownerID,
	}, &created)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	defer func() { _ = testutils.DeleteResourceServerWithChildren(created.ID) }()

	// The API leaves a deployment-wide reach to an import.
	var imported importOutcome
	status, raw = ts.call(http.MethodPost, "/import", map[string]any{
		"content": fmt.Sprintf("resource_type: resource_server\nid: %s\nname: %s\nidentifier: %s\nouId: %s\n"+
			"sharingPolicies:\n  - allUnits: {}\n", created.ID, name, identifier, ownerID),
		"options": map[string]any{"target": "runtime", "upsert": true},
	}, &imported)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().Equal(0, imported.Summary.Failed, "%+v", imported.Results)

	var exported struct {
		Resources string `json:"resources"`
	}
	status, raw = ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{ownerID},
		"resourceServers":   []string{created.ID},
	}, &exported)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "allUnits: {}", "the export keeps the deployment-wide section")

	variable := variableName("RESOURCE_SERVER", created.ID, "IDENTIFIER")
	status, raw = ts.toDataPlane(http.MethodPut, "/variables/"+variable, map[string]any{
		"value": "https://" + unique("dp-wide-orders") + ".example.com",
	})
	ts.Require().Less(status, http.StatusBadRequest, string(raw))

	outcome := ts.importToDataPlane(exported.Resources)
	ts.Equal(0, outcome.Summary.Failed, "%+v", outcome.Results)
}

// A Flow Secret regenerated on the Control Plane reaches the default gateway's store at once, but the
// Data Plane accepts it only once the application is deployed again. Until then the project's status
// counts the application as pending, like any other change, though no version changed: a deploy that
// leaves it out keeps it pending, and a gateway that refuses its store leaves the status to the documents.
func (ts *ControlPlaneTestSuite) TestARegeneratedFlowSecretIsPendingUntilDeployed() {
	gatewayID := ts.registerDataPlaneAs(true)
	ts.deployDefaultProject(gatewayID)
	appID, err := testutils.CreateApplication(testutils.Application{
		ProjectID: defaultProjectID, Name: unique("Regenerated Flow Secret App"), Type: "custom", Embedded: true,
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() { _ = testutils.DeleteApplication(appID) })
	issued := testutils.GetFlowSecret(appID)
	ts.Require().NotEmpty(issued, "the application was not issued a Flow Secret")
	flowSecret := storedValue{"secrets", variableName("APPLICATION", appID, "FLOW_SECRET")}
	ts.Require().Eventually(func() bool { return ts.heldOnDataPlane(flowSecret) },
		15*time.Second, 200*time.Millisecond, "the issued Flow Secret did not reach the default gateway")
	ts.deployDefaultProject(gatewayID)
	ts.Require().Equal(0, ts.statusOf(gatewayID, defaultProjectID).Project.Pending)

	var app map[string]any
	status, raw := ts.call(http.MethodGet, "/applications/"+appID, nil, &app)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	for _, field := range []string{"id", "createdAt", "updatedAt"} {
		delete(app, field)
	}
	regenerated := unique("regenerated-flow-secret")
	app["flowSecret"] = regenerated
	status, raw = ts.call(http.MethodPut, "/applications/"+appID, app, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))

	// A SQLite store keeps when a value was set in whole seconds, so one captured in the second the deploy
	// recorded is set again on the Data Plane until the store gives it a later time.
	ts.Require().Eventually(func() bool {
		if ts.statusOf(gatewayID, defaultProjectID).Project.Pending == 1 {
			return true
		}
		ts.toDataPlane(http.MethodPut, "/secrets/"+flowSecret.name, map[string]any{"value": regenerated})
		return false
	}, 15*time.Second, 200*time.Millisecond, "the regenerated Flow Secret was not counted as pending")
	ts.Equal("FES-1012", ts.startFlowOnDataPlane(appID, regenerated).Code,
		"the Data Plane took the regenerated Flow Secret before a deploy")

	// A deploy that leaves the application out records it as still owed the new value.
	status, raw = ts.call(http.MethodPost, "/gateways/"+gatewayID+"/apply",
		map[string]any{"project": defaultProjectID, "selection": []string{}}, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(1, ts.statusOf(gatewayID, defaultProjectID).Project.Pending,
		"the application a deploy left out was no longer pending")

	// While the gateway refuses its store, the status is read from the documents alone.
	ts.setGatewayKey(gatewayID, unique("wrong-key"))
	ts.Equal(0, ts.statusOf(gatewayID, defaultProjectID).Project.Pending,
		"the status counted a value the gateway did not say it holds")
	ts.setGatewayKey(gatewayID, testutils.ManagementAPIKey)
	ts.Equal(1, ts.statusOf(gatewayID, defaultProjectID).Project.Pending,
		"the value set again was not pending once the gateway answered")

	ts.deployDefaultProject(gatewayID)
	ts.Equal(0, ts.statusOf(gatewayID, defaultProjectID).Project.Pending)
	ts.Equal("INCOMPLETE", ts.startFlowOnDataPlane(appID, regenerated).FlowStatus,
		"the regenerated Flow Secret was refused once deployed")
	ts.Equal("FES-1012", ts.startFlowOnDataPlane(appID, issued).Code, "the replaced Flow Secret still started a flow")
}

// setGatewayKey changes the key the Control Plane presents to the gateway.
func (ts *ControlPlaneTestSuite) setGatewayKey(gatewayID, key string) {
	ts.T().Helper()
	status, raw := ts.call(http.MethodPut, "/gateways/"+gatewayID, map[string]any{"key": key}, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))
}

// A theme and layout deleted on the Control Plane while an application and an organization unit use them
// do not block the next deploy: the export leaves them out of both, so the Data Plane takes them off and then
// removes the theme and layout.
func (ts *ControlPlaneTestSuite) TestADeletedThemeAndLayoutDoNotBlockTheNextDeploy() {
	gatewayID := ts.registerDataPlaneAs(true)
	design := map[string]string{}
	for kind, path := range map[string]string{"theme": "/design/themes", "layout": "/design/layouts"} {
		var created struct{ ID string }
		status, raw := ts.call(http.MethodPost, path, map[string]any{
			"handle": unique("deleted-" + kind), "displayName": unique("Deleted " + kind),
			"projectId": defaultProjectID, kind: map[string]any{"colors": map[string]any{"primary": "#c0ffee"}},
		}, &created)
		ts.Require().Equal(http.StatusCreated, status, string(raw))
		ts.T().Cleanup(func() { ts.call(http.MethodDelete, path+"/"+created.ID, nil, nil) })
		design[kind] = created.ID
	}
	var app, unit struct{ ID string }
	status, raw := ts.call(http.MethodPost, "/applications", map[string]any{
		"name": unique("Deleted Design App"), "projectId": defaultProjectID, "type": "custom",
		"themeId": design["theme"], "layoutId": design["layout"],
	}, &app)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/applications/"+app.ID, nil, nil) })
	status, raw = ts.call(http.MethodPost, "/organization-units", map[string]any{
		"handle": unique("deleted-design-unit"), "name": unique("Deleted Design Unit"), "projectId": defaultProjectID,
		"themeId": design["theme"], "layoutId": design["layout"],
	}, &unit)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/organization-units/"+unit.ID, nil, nil) })
	ts.deployDefaultProject(gatewayID)

	for kind, path := range map[string]string{"theme": "/design/themes", "layout": "/design/layouts"} {
		status, raw = ts.call(http.MethodDelete, path+"/"+design[kind], nil, nil)
		ts.Require().Equal(http.StatusNoContent, status, string(raw))
	}
	ts.deployDefaultProject(gatewayID)

	want := map[string]string{
		"theme/" + design["theme"]: "removed", "layout/" + design["layout"]: "removed",
		"application/" + app.ID: "deployed", "organization_unit/" + unit.ID: "deployed",
	}
	got := map[string]string{}
	for _, entry := range ts.masterOf(gatewayID).Entries {
		if _, ok := want[entry.Key]; ok {
			got[entry.Key] = entry.State
		}
	}
	ts.Equal(want, got, "the Data Plane did not take the deleted theme and layout off and remove them")
}
