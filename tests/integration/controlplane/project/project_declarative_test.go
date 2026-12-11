// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// unknownProjectID names a project that does not exist.
const unknownProjectID = "01900000-0000-7000-8000-00000000dead"

// declarativeProjectDocument builds a resource file document of the given type in a project. ouID is left
// out when empty.
func (ts *ProjectAPITestSuite) declarativeProjectDocument(resourceType, id, projectID, ouID string) string {
	placement := "projectId: " + projectID + "\n"
	if ouID != "" {
		placement += "ouId: " + ouID + "\n"
	}
	switch resourceType {
	case "flow":
		return `resource_type: flow
id: ` + id + `
handle: ` + id + `
name: Declarative Project Flow
flowType: AUTHENTICATION
activeVersion: 1
` + placement + `nodes:
  - id: start
    type: START
    onSuccess: auth_assert
  - id: auth_assert
    type: TASK_EXECUTION
    executor:
      name: AuthAssertExecutor
    onSuccess: end
  - id: end
    type: END
`
	case "role":
		return `resource_type: role
id: ` + id + `
name: Declarative Project Role ` + ts.suffix + `
` + placement + `permissions: []
`
	case "resource_server":
		return `resource_type: resource_server
id: ` + id + `
name: Declarative Project Resource Server ` + ts.suffix + `
identifier: https://localhost:8090/` + id + `
` + placement + `delimiter: ":"
actions:
  - name: Read
    handle: read
`
	}
	ts.FailNow("unknown resource type " + resourceType)
	return ""
}

// writeResourcesFile writes the documents to a resources file and returns its path.
func (ts *ProjectAPITestSuite) writeResourcesFile(documents ...string) string {
	path := filepath.Join(ts.T().TempDir(), "resources.yaml")
	ts.Require().NoError(os.WriteFile(path, []byte(strings.Join(documents, "---\n")), 0o600))
	return path
}

// Flows, roles and resource servers declared in files load on the Control Plane only when their project exists
// and holds their organization unit, as a create through the API does.
func (ts *ProjectAPITestSuite) TestDeclarativeResourcesCheckTheirProject() {
	shop := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Shop"}`, ts.handle("declarative-shop")))
	outsideOUID := ts.createRootOU("declarative-outside")

	deployment, err := os.ReadFile(filepath.Join(testutils.GetExtractedProductHome(), "deployment.yaml"))
	ts.Require().NoError(err)
	snapshot := filepath.Join(ts.T().TempDir(), "deployment.yaml")
	ts.Require().NoError(os.WriteFile(snapshot, deployment, 0o600))
	defer func() {
		ts.Assert().NoError(testutils.UpdateDeploymentConfig(snapshot), "the deployment must be put back")
		ts.Assert().NoError(testutils.RestartServer(), "the Control Plane must start again on the deployment it had")
	}()
	ts.Require().NoError(testutils.PatchDeploymentConfig(map[string]interface{}{
		"flow":     map[string]interface{}{"store": "composite"},
		"role":     map[string]interface{}{"store": "composite"},
		"resource": map[string]interface{}{"store": "composite"},
	}))

	flowID := ts.handle("declarative-flow")
	roleID := ts.handle("declarative-role")
	serverID := ts.handle("declarative-rs")
	ts.Require().NoError(testutils.RestartServerWithResourcesFile(ts.writeResourcesFile(
		ts.declarativeProjectDocument("flow", flowID, shop.ID, ""),
		ts.declarativeProjectDocument("role", roleID, shop.ID, defaultOUID),
		ts.declarativeProjectDocument("resource_server", serverID, shop.ID, defaultOUID),
	)), "resources in a project that holds their organization unit must load")

	for _, path := range []string{"/flows/" + flowID, "/roles/" + roleID, "/resource-servers/" + serverID} {
		var fetched struct {
			ProjectID string `json:"projectId"`
		}
		ts.Require().Equal(http.StatusOK, ts.getJSON(path, &fetched), path)
		ts.Equal(shop.ID, fetched.ProjectID, path)
	}

	refused := []struct {
		name      string
		projectID string
		ouID      string
	}{
		{name: "a project that does not exist", projectID: unknownProjectID, ouID: defaultOUID},
		{name: "an organization unit outside the project", projectID: shop.ID, ouID: outsideOUID},
	}
	for _, resourceType := range []string{"flow", "role", "resource_server"} {
		for _, tc := range refused {
			ts.Run(resourceType+" in "+tc.name, func() {
				document := ts.declarativeProjectDocument(
					resourceType, ts.handle("declarative-refused"), tc.projectID, tc.ouID)
				ts.NoError(testutils.StartServerExpectingExit(30*time.Second, "-resources="+ts.writeResourcesFile(document)),
					"the Control Plane must refuse the resources file and exit")
			})
		}
	}
}
