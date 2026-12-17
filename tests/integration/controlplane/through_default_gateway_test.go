// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// The Control Plane console exports and imports through the Control Plane with throughDefaultGateway. The
// Control Plane holds the projects and reads and writes everything else on its default gateway, the suite's
// first Data Plane, as the caller.

// throughDefaultGateway is the option the console sets.
var throughDefaultGateway = map[string]any{"throughDefaultGateway": true}

// exportedResources is what an export answers with.
type exportedResources struct {
	Resources string `json:"resources"`
}

// uniqueID returns a UUID no other run of the suite uses.
func uniqueID() string {
	return fmt.Sprintf("019a0000-0000-7000-8000-%012x", time.Now().UnixNano()&0xffffffffffff)
}

// unitDocument is an organization unit document with the given ID and handle.
func unitDocument(id, handle string) string {
	return fmt.Sprintf("resource_type: organization_unit\nid: %s\nhandle: %s\nname: Through %s\n", id, handle, handle)
}

// sourceUnitProject reads the project of an organization unit on the default gateway.
func (ts *ControlPlaneTestSuite) sourceUnitProject(id string) string {
	ts.T().Helper()
	var unit struct {
		ProjectID string `json:"projectId"`
	}
	status, raw := ts.callAtSource(http.MethodGet, "/organization-units/"+id, nil, &unit)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	return unit.ProjectID
}

// removeSourceUnit removes an organization unit from the default gateway when the test ends.
func (ts *ControlPlaneTestSuite) removeSourceUnit(id string) {
	ts.T().Cleanup(func() { ts.callAtSource(http.MethodDelete, "/organization-units/"+id, nil, nil) })
}

// An export at the organization level carries the projects from the Control Plane and what the default
// gateway holds, so it is the whole solution.
func (ts *ControlPlaneTestSuite) TestAnExportThroughTheDefaultGatewayCarriesTheWholeSolution() {
	ts.registerSource()
	unitID := ts.authorUnit("through-export")

	var exported exportedResources
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"projects":          []string{defaultProjectID},
		"organizationUnits": []string{unitID},
		"options":           throughDefaultGateway,
	}, &exported)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "resource_type: project")
	ts.Contains(exported.Resources, "id: "+defaultProjectID)
	ts.Contains(exported.Resources, "id: "+unitID, "what the default gateway holds is exported")
}

// An export limited to a project carries only the project's resources, without the project's document and
// without the project they belong to, so the file can be imported into any project.
func (ts *ControlPlaneTestSuite) TestAProjectExportThroughTheDefaultGatewayCarriesNoProject() {
	ts.registerSource()
	unitID := ts.authorUnit("through-project-export")
	// An application's export loops over its grant types, so it is a template that is no YAML until resolved.
	var appID string
	ts.atSource(func() {
		var err error
		appID, err = testutils.CreateApplication(testutils.Application{
			Name: unique("through-project-app"), ClientID: unique("through-project-client"),
			OUID: unitID, ProjectID: defaultProjectID,
		})
		ts.Require().NoError(err)
	})
	ts.T().Cleanup(func() { ts.atSource(func() { _ = testutils.DeleteApplication(appID) }) })

	var exported exportedResources
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"projectId":         defaultProjectID,
		"projects":          []string{"*"},
		"organizationUnits": []string{"*"},
		"applications":      []string{"*"},
		"options":           throughDefaultGateway,
	}, &exported)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "id: "+unitID)
	ts.Contains(exported.Resources, "id: "+appID, "the application, whose export is a template, is the project's")
	ts.NotContains(exported.Resources, "resource_type: project")
	ts.NotContains(exported.Resources, "projectId:")
}

// An export through the default gateway needs one.
func (ts *ControlPlaneTestSuite) TestAnExportThroughTheDefaultGatewayNeedsOne() {
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{"*"},
		"options":           throughDefaultGateway,
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "GTW-1046")
}

// An import at the organization level creates the projects on the Control Plane and sends the rest to the
// default gateway.
func (ts *ControlPlaneTestSuite) TestAnImportThroughTheDefaultGatewayPutsEachResourceWhereItIsKept() {
	ts.registerSource()
	projectID := uniqueID()
	projectHandle := unique("through-import")
	unitID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	ts.removeSourceUnit(unitID)
	content := fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Through\n---\n%s",
		projectID, projectHandle, unitDocument(unitID, unique("through-unit"))+"projectId: "+projectID+"\n")

	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": content,
		"options": throughDefaultGateway,
	}, &outcome)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(0, outcome.Summary.Failed, string(raw))
	ts.Equal(2, outcome.Summary.Imported, string(raw))
	status, raw = ts.call(http.MethodGet, "/projects/"+projectID, nil, nil)
	ts.Equal(http.StatusOK, status, "the project is created on the Control Plane: %s", raw)
	ts.Equal(projectID, ts.sourceUnitProject(unitID), "the unit is imported to the default gateway")
}

// An import whose dry run fails writes nothing, on the Control Plane or the default gateway.
func (ts *ControlPlaneTestSuite) TestAnImportThroughTheDefaultGatewayThatWouldFailWritesNothing() {
	ts.registerSource()
	projectID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	// A connection of a type the default gateway does not know fails as it is read, so its dry run fails too.
	content := fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Never\n---\n"+
		"resource_type: connection\nname: %s\ntype: unsupported-vendor\n",
		projectID, unique("never"), unique("unreadable"))

	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": content,
		"options": throughDefaultGateway,
	}, &outcome)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Positive(outcome.Summary.Failed, string(raw))
	status, _ = ts.call(http.MethodGet, "/projects/"+projectID, nil, nil)
	ts.Equal(http.StatusNotFound, status, "the project is not written when the dry run fails")
}

// An import into a project gives every resource the project and sends them all to the default gateway.
func (ts *ControlPlaneTestSuite) TestAProjectImportThroughTheDefaultGatewayGivesEachResourceTheProject() {
	ts.registerSource()
	unitID := uniqueID()
	ts.removeSourceUnit(unitID)

	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"projectId": defaultProjectID,
		"content":   unitDocument(unitID, unique("project-import")) + "projectId: another-project\n",
	}, &outcome)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(0, outcome.Summary.Failed, string(raw))
	ts.Equal(defaultProjectID, ts.sourceUnitProject(unitID))
}

// An import into a project carries no project.
func (ts *ControlPlaneTestSuite) TestAProjectImportCarriesNoProject() {
	ts.registerSource()

	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"projectId": defaultProjectID,
		"content":   fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\n", uniqueID(), unique("nested")),
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "IMP-1012")
}

// An import into a project that does not exist is refused.
func (ts *ControlPlaneTestSuite) TestAProjectImportIntoAMissingProjectIsRefused() {
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"projectId": uniqueID(),
		"content":   unitDocument(uniqueID(), unique("missing")),
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "IMP-1010")
}

// What the default gateway refuses is reported as its refusal.
func (ts *ControlPlaneTestSuite) TestAnImportTheDefaultGatewayRefusesIsReported() {
	ts.registerSource()

	// The default gateway refuses the whole request for the file target, which the Control Plane passes on.
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": unitDocument(uniqueID(), unique("refused")),
		"options": map[string]any{"throughDefaultGateway": true, "target": "file"},
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	var refused struct {
		Code string `json:"code"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &refused), string(raw))
	ts.True(strings.HasPrefix(refused.Code, "GTW-1051"), string(raw))
}

// unreachableGateway registers a default gateway that does not answer.
func (ts *ControlPlaneTestSuite) unreachableGateway() {
	ts.T().Helper()
	ts.registerGatewayAt("https://127.0.0.1:1", testutils.ManagementAPIKey, true)
}

// An export that selects only projects reads them from the Control Plane and does not need a default gateway.
func (ts *ControlPlaneTestSuite) TestAnExportThroughTheDefaultGatewayOfOnlyProjectsNeedsNone() {
	var exported exportedResources
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"projects": []string{defaultProjectID},
		"options":  throughDefaultGateway,
	}, &exported)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "id: "+defaultProjectID)
}

// A resource the default gateway exported is carried, and one it holds none of is reported in the summary.
func (ts *ControlPlaneTestSuite) TestAnExportThroughTheDefaultGatewayReportsWhatItCouldNotExport() {
	ts.registerSource()
	unitID := ts.authorUnit("through-partial")
	missingID := uniqueID()

	var exported exportedResources
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{unitID, missingID},
		"options":           throughDefaultGateway,
	}, &exported)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "id: "+unitID)
	ts.Contains(string(raw), missingID, "the unit the default gateway does not hold is reported")
}

// A resource named by ID that the default gateway holds none of is reported, beside the projects exported.
func (ts *ControlPlaneTestSuite) TestAnExportThroughTheDefaultGatewayReportsWhatTheGatewayHoldsNoneOf() {
	ts.registerSource()
	missingID := uniqueID()

	var exported exportedResources
	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"projects":          []string{defaultProjectID},
		"organizationUnits": []string{missingID},
		"options":           throughDefaultGateway,
	}, &exported)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "id: "+defaultProjectID)
	ts.Contains(string(raw), missingID)
	ts.Contains(string(raw), "EXP-1002")
}

// The values a resource the default gateway holds keeps apart are carried in the environment content.
func (ts *ControlPlaneTestSuite) TestAnExportThroughTheDefaultGatewayCarriesTheEnvironment() {
	ts.registerSource()
	unitID := ts.authorUnit("through-env")
	connectionID := uniqueID()
	ts.T().Cleanup(func() {
		ts.callAtSource(http.MethodPost, "/import", map[string]any{
			"deletions": []map[string]any{{"resourceType": "connection", "id": connectionID}},
		}, nil)
	})
	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": fmt.Sprintf("resource_type: connection\nid: %s\ntype: google\nname: %s\nouId: %s\n"+
			"clientId: through-client\nclientSecret: through-secret\nredirectUri: https://localhost:3000/callback\n",
			connectionID, unique("through-env"), unitID),
		"options": throughDefaultGateway,
	}, &outcome)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Require().Equal(0, outcome.Summary.Failed, string(raw))

	var exported struct {
		Resources            string `json:"resources"`
		EnvironmentVariables string `json:"environment_variables"`
	}
	status, raw = ts.call(http.MethodPost, "/export", map[string]any{
		"connections": []string{connectionID},
		"options":     throughDefaultGateway,
	}, &exported)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Contains(exported.Resources, "id: "+connectionID)
	secret := variableName("CONNECTION", connectionID, "CLIENT_SECRET")
	ts.Contains(exported.Resources, "clientSecret: {{."+secret+"}}", "the secret is a variable of the export")
	ts.Contains(exported.EnvironmentVariables, secret+"=", "the variable is carried in the environment content")
}

// A project export of a project that does not exist is refused.
func (ts *ControlPlaneTestSuite) TestAProjectExportThroughTheDefaultGatewayOfAMissingProjectIsRefused() {
	ts.registerSource()

	status, raw := ts.call(http.MethodPost, "/export", map[string]any{
		"projectId":         uniqueID(),
		"organizationUnits": []string{"*"},
		"options":           throughDefaultGateway,
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "EXP-1005")
}

// A project export of a project that holds nothing of the selection is refused as holding no resource.
func (ts *ControlPlaneTestSuite) TestAProjectExportThroughTheDefaultGatewayOfAnEmptyProjectIsRefused() {
	ts.registerSource()
	projectID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Empty\n",
			projectID, unique("through-empty")),
		"options": throughDefaultGateway,
	}, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))

	status, raw = ts.call(http.MethodPost, "/export", map[string]any{
		"projectId":         projectID,
		"organizationUnits": []string{"*"},
		"options":           throughDefaultGateway,
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "EXP-1002")
}

// A default gateway that does not answer is reported for an export, a project export and an import.
func (ts *ControlPlaneTestSuite) TestADefaultGatewayThatDoesNotAnswerIsReported() {
	ts.unreachableGateway()

	for name, request := range map[string]struct {
		path string
		body map[string]any
	}{
		"export": {"/export", map[string]any{"organizationUnits": []string{"*"}, "options": throughDefaultGateway}},
		"project export": {"/export", map[string]any{"projectId": defaultProjectID,
			"organizationUnits": []string{"*"}, "options": throughDefaultGateway}},
		"import": {"/import", map[string]any{"content": unitDocument(uniqueID(), unique("unanswered")),
			"options": throughDefaultGateway}},
	} {
		status, raw := ts.call(http.MethodPost, request.path, request.body, nil)
		ts.Equal(http.StatusInternalServerError, status, "%s: %s", name, raw)
		ts.Contains(string(raw), "GTW-5001", name)
	}
}

// An import through the default gateway needs one when it holds anything the gateway keeps.
func (ts *ControlPlaneTestSuite) TestAnImportThroughTheDefaultGatewayNeedsOne() {
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": unitDocument(uniqueID(), unique("no-gateway")),
		"options": throughDefaultGateway,
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "GTW-1046")
}

// A dry run through the default gateway reports what each side would import and writes nothing.
func (ts *ControlPlaneTestSuite) TestADryRunThroughTheDefaultGatewayWritesNothing() {
	ts.registerSource()
	projectID := uniqueID()
	unitID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	ts.removeSourceUnit(unitID)
	content := fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Dry\n---\n%s",
		projectID, unique("through-dry"), unitDocument(unitID, unique("through-dry-unit")))

	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": content,
		"dryRun":  true,
		"options": throughDefaultGateway,
	}, &outcome)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(0, outcome.Summary.Failed, string(raw))
	ts.Len(outcome.Results, 2, "both sides are reported: %s", raw)
	status, _ = ts.call(http.MethodGet, "/projects/"+projectID, nil, nil)
	ts.Equal(http.StatusNotFound, status, "the dry run creates no project")
	status, _ = ts.callAtSource(http.MethodGet, "/organization-units/"+unitID, nil, nil)
	ts.Equal(http.StatusNotFound, status, "the dry run creates no unit on the default gateway")
}

// The Control Plane refuses an import through the default gateway it cannot read, before calling the gateway.
func (ts *ControlPlaneTestSuite) TestAnImportThroughTheDefaultGatewayItCannotReadIsRefused() {
	ts.registerSource()

	for name, request := range map[string]struct {
		body map[string]any
		code string
	}{
		"empty": {map[string]any{"options": throughDefaultGateway}, "IMP-1001"},
		"invalid YAML": {map[string]any{"content": "resource_type: organization_unit\nid: [not, a, scalar\n",
			"options": throughDefaultGateway}, "IMP-1002"},
		"unresolved variable": {map[string]any{"content": "resource_type: organization_unit\nid: {{.MISSING}}\n",
			"options": throughDefaultGateway}, "IMP-1003"},
		"invalid YAML for a project": {map[string]any{"projectId": defaultProjectID,
			"content": "resource_type: role\nid: [not, a, scalar\n"}, "IMP-1002"},
	} {
		status, raw := ts.call(http.MethodPost, "/import", request.body, nil)
		ts.Equal(http.StatusBadRequest, status, "%s: %s", name, raw)
		ts.Contains(string(raw), request.code, name)
	}
}

// A deletion through the default gateway is sent to the gateway that keeps the resource.
func (ts *ControlPlaneTestSuite) TestADeletionThroughTheDefaultGatewayRemovesTheResourceThere() {
	ts.registerSource()
	unitID := ts.authorUnit("through-delete")

	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"deletions": []map[string]any{{"resourceType": "organization_unit", "id": unitID}},
		"options":   throughDefaultGateway,
	}, &outcome)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(0, outcome.Summary.Failed, string(raw))
	status, _ = ts.callAtSource(http.MethodGet, "/organization-units/"+unitID, nil, nil)
	ts.Equal(http.StatusNotFound, status, "the unit is deleted on the default gateway")
}

// An import into a project carries no deletions, as a deletion names a resource that may be another project's.
func (ts *ControlPlaneTestSuite) TestAProjectImportCarriesNoDeletions() {
	ts.registerSource()

	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"projectId": defaultProjectID,
		"deletions": []map[string]any{{"resourceType": "organization_unit", "id": uniqueID()}},
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "IMP-1013")
}

// The default gateway refuses an import for a project, which only the control plane serves.
func (ts *ControlPlaneTestSuite) TestTheDefaultGatewayRefusesAProjectImport() {
	status, raw := ts.callAtSource(http.MethodPost, "/import", map[string]any{
		"projectId": defaultProjectID,
		"content":   unitDocument(uniqueID(), unique("gateway-project")),
	}, nil)

	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "IMP-1011")
}

// A role without a name fails the dry run of an import through the default gateway, so nothing is written.
func (ts *ControlPlaneTestSuite) TestAnImportThroughTheDefaultGatewayOfARoleWithoutANameWritesNothing() {
	ts.registerSource()
	unitID := ts.authorUnit("through-role")
	projectID := uniqueID()
	ts.T().Cleanup(func() { ts.call(http.MethodDelete, "/projects/"+projectID, nil, nil) })
	content := fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Nameless\n---\n"+
		"resource_type: role\nid: %s\nouId: %s\n", projectID, unique("through-role"), uniqueID(), unitID)

	var outcome importOutcome
	status, raw := ts.call(http.MethodPost, "/import", map[string]any{
		"content": content,
		"options": throughDefaultGateway,
	}, &outcome)

	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(1, outcome.Summary.Failed, string(raw))
	status, _ = ts.call(http.MethodGet, "/projects/"+projectID, nil, nil)
	ts.Equal(http.StatusNotFound, status, "the project is not written when the dry run fails")
}

// The default gateway is reached as the caller, so a call with the management API key may not ask for it.
func (ts *ControlPlaneTestSuite) TestTheManagementKeyMayNotAskForTheDefaultGateway() {
	ts.registerSource()

	status, raw := ts.toDataPlaneAt(testutils.TestServerURL, http.MethodPost, "/import", map[string]any{
		"content": unitDocument(uniqueID(), unique("key-import")),
		"options": throughDefaultGateway,
	})
	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "IMP-1014")

	status, raw = ts.toDataPlaneAt(testutils.TestServerURL, http.MethodPost, "/export", map[string]any{
		"organizationUnits": []string{"*"},
		"options":           map[string]any{"throughDefaultGateway": true, "valueReferences": true},
	})
	ts.Equal(http.StatusBadRequest, status, string(raw))
	ts.Contains(string(raw), "EXP-1009")
}
