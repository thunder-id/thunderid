// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// managedProject is a project as the API returns it, with the resource types it manages.
type managedProject struct {
	ID           string   `json:"id"`
	ManagedTypes []string `json:"managedTypes"`
}

// Where projects are optional, a resource can be created without one, and in a project only when the
// project manages its type. A project's managed types are checked, and a type the project still holds
// resources of can't be removed. An export limited to a project holds only the project's resources.
func (ts *ProjectAPITestSuite) TestOptionalProjects() {
	ts.Require().NoError(testutils.PatchDeploymentConfig(projectConfig(false)))
	// Registered before the restart, so a restart that fails still puts the shared configuration back.
	defer func() {
		ts.Assert().NoError(testutils.PatchDeploymentConfig(projectConfig(true)))
		ts.Assert().NoError(testutils.RestartServer(), "Failed to restart the control plane after the restore")
	}()
	ts.Require().NoError(testutils.RestartServer(), "Failed to restart the control plane with optional projects")

	shop := ts.createManaged(fmt.Sprintf(`{"handle":%q,"displayName":"Shop","managedTypes":["app"]}`,
		ts.handle("opt-shop")))
	ts.Equal([]string{"app"}, shop.ManagedTypes)

	ts.Run("a resource needs no project", func() {
		ts.createApp(ts.appBody("opt-org", `"ouId":%q`, defaultOUID))
		ts.createTheme(ts.themeBody("opt-org", ""))
	})

	ts.Run("organization lists leave out the resources of projects of every type", func() {
		every := ts.createManaged(fmt.Sprintf(`{"handle":%q,"displayName":"Every","managedTypes":%s}`,
			ts.handle("opt-every"), everyManagedType))
		inEvery := ts.populateProject(every.ID, "opt-every")
		inOrganization := map[string]string{
			"theme":                ts.createTheme(ts.themeBody("opt-list-org", "")).ID,
			"layout":               ts.createLayout(ts.layoutBody("opt-list-org", "")).ID,
			"notificationtemplate": ts.createTemplate(ts.templateBody("opt-list-org", `"ouId":%q`, defaultOUID)).ID,
		}

		for _, list := range otherOrganizationLists {
			id := inEvery[list.resourceType]
			listed := ts.pagedIDs(list.path, list.itemsKey, "")
			ts.NotContains(listed, id, list.path)
			listedAll := ts.pagedIDs(list.path, list.itemsKey, "includeAll=true")
			ts.Contains(listedAll, id, list.path)
			if orgID, ok := inOrganization[list.resourceType]; ok {
				ts.Contains(listed, orgID, list.path)
				ts.Contains(listedAll, orgID, list.path)
			}
		}

		ts.NotContains(ts.configurationIDs(""), inEvery["vc-configuration"])
		ts.Contains(ts.configurationIDs("?includeAll=true"), inEvery["vc-configuration"])
		ts.NotContains(ts.definitionIDs(""), inEvery["vc-definition"])
		ts.Contains(ts.definitionIDs("?includeAll=true"), inEvery["vc-definition"])

		ts.NotContains(ts.listMCPApps(map[string]any{}), inEvery["app"], "list_applications")
		ts.Contains(ts.listMCPApps(map[string]any{"includeAll": true}), inEvery["app"], "list_applications")
	})

	ts.Run("a project holds only the types it manages", func() {
		ts.createApp(ts.appBody("opt-shop", `"ouId":%q,"projectId":%q`, defaultOUID, shop.ID))

		status, body := ts.do(http.MethodPost, "/design/themes",
			ts.themeBody("opt-shop", fmt.Sprintf(`,"projectId":%q`, shop.ID)))
		ts.Equal(http.StatusBadRequest, status)
		ts.Equal("PRJ-1017", codeOf(ts.T(), body))
	})

	ts.Run("managed types are checked", func() {
		status, body := ts.do(http.MethodPost, "/projects",
			fmt.Sprintf(`{"handle":%q,"displayName":"Bad","managedTypes":["nope"]}`, ts.handle("opt-bad")))
		ts.Equal(http.StatusBadRequest, status)
		ts.Equal("PRJ-1015", codeOf(ts.T(), body))

		status, body = ts.do(http.MethodPut, "/projects/"+shop.ID, `{"displayName":"Shop","managedTypes":["nope"]}`)
		ts.Equal(http.StatusBadRequest, status)
		ts.Equal("PRJ-1015", codeOf(ts.T(), body))

		status, body = ts.do(http.MethodPut, "/projects/"+shop.ID, `{"displayName":"Shop","managedTypes":[]}`)
		ts.Equal(http.StatusConflict, status, "the project still has an application")
		ts.Equal("PRJ-1016", codeOf(ts.T(), body))
		ts.Contains(body, "app", "the refusal names the type")

		var unchanged managedProject
		ts.Require().Equal(http.StatusOK, ts.getJSON("/projects/"+shop.ID, &unchanged))
		ts.Equal([]string{"app"}, unchanged.ManagedTypes, "a refused update changes no type")
	})

	ts.Run("an imported project manages the types it declares", func() {
		projectID := "019a0000-0000-7000-8000-0000000002b3"
		ts.do(http.MethodDelete, "/projects/"+projectID, "")
		projectDoc := func(types string) string {
			return fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Imported\n%s",
				projectID, ts.handle("opt-imported"), types)
		}
		managedTypesOf := func() []string {
			var imported managedProject
			ts.Require().Equal(http.StatusOK, ts.getJSON("/projects/"+projectID, &imported))
			return imported.ManagedTypes
		}

		ts.importContent(projectDoc("managedTypes:\n- app\n"))
		ts.projects = append(ts.projects, projectID)
		ts.Equal([]string{"app"}, managedTypesOf(), "the import creates the project")

		ts.importContent(projectDoc("managedTypes:\n- app\n- flow\n"))
		ts.Equal([]string{"app", "flow"}, managedTypesOf(), "an upsert replaces the types")

		ts.Equal("PRJ-1015", ts.importFailure(projectDoc("managedTypes:\n- nope\n"), true))
		ts.Equal([]string{"app", "flow"}, managedTypesOf(), "an unknown type changes nothing")

		ts.createApp(ts.appBody("opt-imported", `"projectId":%q`, projectID))
		ts.Equal("PRJ-1016", ts.importFailure(projectDoc("managedTypes: []\n"), true),
			"the project still has an application")
		ts.Equal([]string{"app", "flow"}, managedTypesOf(), "a refused upsert changes no type")
	})

	ts.Run("a resource moves into a project only where the project manages its type", func() {
		app := ts.createApp(ts.appBody("opt-move", `"ouId":%q`, defaultOUID))
		designs := ts.createManaged(fmt.Sprintf(`{"handle":%q,"displayName":"No apps","managedTypes":["design"]}`,
			ts.handle("opt-move-designs")))

		status, resp := ts.do(http.MethodPut, "/applications/"+app.ID,
			ts.appBody("opt-move", `"projectId":%q`, designs.ID))
		ts.Equal(http.StatusBadRequest, status, resp)
		ts.Equal("PRJ-1017", codeOf(ts.T(), resp))

		moved := ts.updateApp(app.ID, ts.appBody("opt-move", `"projectId":%q`, shop.ID))
		ts.Equal(shop.ID, moved.ProjectID)
	})

	ts.Run("every type is checked against the types the project manages", func() {
		userType := ts.createProjectUserType("opt-unmanaged")
		for path, body := range map[string]string{
			"/agents":                    ts.agentBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			"/flows":                     ts.flowBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			templatesPath:                ts.templateBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			"/design/layouts":            ts.layoutBody("opt-unmanaged", fmt.Sprintf(`"projectId":%q,`, shop.ID)),
			"/organization-units":        ts.ouBody("opt-unmanaged", nil, shop.ID),
			authorizationDetailTypesPath: ts.authorizationDetailTypeBody("opt-unmanaged", shop.ID),
			configurationsPath:           ts.configurationBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			definitionsPath:              ts.definitionBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			"/users":                     ts.userBody(userType, "opt-unmanaged", `"projectId":%q`, shop.ID),
			"/groups":                    ts.groupBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			"/roles":                     ts.roleBody("opt-unmanaged", `"projectId":%q`, shop.ID),
			"/resource-servers":          ts.resourceServerBody("opt-unmanaged", `"projectId":%q`, shop.ID),
		} {
			status, resp := ts.do(http.MethodPost, path, body)
			ts.Equal(http.StatusBadRequest, status, path)
			ts.Equal("PRJ-1017", codeOf(ts.T(), resp), path)
		}
	})

	ts.Run("a type the project has no resources of can be removed", func() {
		project := ts.createManaged(fmt.Sprintf(
			`{"handle":%q,"displayName":"Remove","managedTypes":["app","flow","user"]}`, ts.handle("opt-remove")))
		ts.createApp(ts.appBody("opt-remove", `"projectId":%q`, project.ID))

		status, resp := ts.do(http.MethodPut, "/projects/"+project.ID,
			`{"displayName":"Remove","managedTypes":["app"]}`)
		ts.Require().Equal(http.StatusOK, status, resp)
		var updated managedProject
		ts.Require().NoError(json.Unmarshal([]byte(resp), &updated))
		ts.Equal([]string{"app"}, updated.ManagedTypes)
	})

	ts.Run("a management API key import removes a type the project has no resources of", func() {
		// The import carries no operator token. With no default gateway registered, the check that lists the
		// project's resources there finds nothing, rather than failing for the missing token.
		projectID := "019a0000-0000-7000-8000-0000000002b4"
		ts.do(http.MethodDelete, "/projects/"+projectID, "")
		document := func(types []string) map[string]any {
			return map[string]any{"id": projectID, "handle": ts.handle("opt-key-remove"), "displayName": "Key",
				"managedTypes": types}
		}
		_, err := testutils.ImportResource("project", document([]string{"app", "user"}), true)
		ts.Require().NoError(err)
		ts.projects = append(ts.projects, projectID)

		_, err = testutils.ImportResource("project", document([]string{"app"}), true)
		ts.Require().NoError(err)
		var updated managedProject
		ts.Require().Equal(http.StatusOK, ts.getJSON("/projects/"+projectID, &updated))
		ts.Equal([]string{"app"}, updated.ManagedTypes)
	})

	ts.Run("a type is not removed while the default gateway cannot be reached", func() {
		project := ts.createManaged(fmt.Sprintf(
			`{"handle":%q,"displayName":"Unreached","managedTypes":["app","flow"]}`, ts.handle("opt-unreached")))
		status, resp := ts.do(http.MethodPost, "/gateways", fmt.Sprintf(
			`{"name":%q,"baseUrl":"https://127.0.0.1:2","isDefault":true}`, ts.handle("opt-unreached")))
		ts.Require().Equal(http.StatusCreated, status, resp)
		var gateway struct {
			ID string `json:"id"`
		}
		ts.Require().NoError(json.Unmarshal([]byte(resp), &gateway))
		defer ts.do(http.MethodDelete, "/gateways/"+gateway.ID, "")

		status, resp = ts.do(http.MethodPut, "/projects/"+project.ID,
			`{"displayName":"Unreached","managedTypes":["app"]}`)
		ts.Equal(http.StatusInternalServerError, status, resp)
		ts.Equal("GTW-5001", codeOf(ts.T(), resp))
		var unchanged managedProject
		ts.Require().Equal(http.StatusOK, ts.getJSON("/projects/"+project.ID, &unchanged))
		ts.Equal([]string{"app", "flow"}, unchanged.ManagedTypes, "a refused update changes no type")
	})

	ts.Run("a project created without managed types manages none", func() {
		project := ts.createManaged(fmt.Sprintf(`{"handle":%q,"displayName":"Empty"}`, ts.handle("opt-empty")))
		ts.Empty(project.ManagedTypes)
	})

	ts.Run("a dry run checks the types a project the same import creates would manage", func() {
		projectDoc := func(id, name, types string) string {
			return fmt.Sprintf("resource_type: project\nid: %s\nhandle: %s\ndisplayName: Planned\n%s", id,
				ts.handle(name), types)
		}
		flowDoc := func(projectID string) string {
			return fmt.Sprintf("resource_type: flow\nhandle: %s\nname: Planned Flow\nflowType: AUTHENTICATION\n"+
				"projectId: %s\nnodes:\n"+
				"- id: start\n  type: START\n  onSuccess: auth_assert\n"+
				"- id: auth_assert\n  type: TASK_EXECUTION\n  executor:\n    name: AuthAssertExecutor\n"+
				"  onSuccess: end\n"+
				"- id: end\n  type: END\n", ts.handle("opt-planned-flow"), projectID)
		}
		intentDoc := func(projectID string) string {
			return fmt.Sprintf("resource_type: authorization_detail_type\nid: %s\ntype: %s\nname: Planned\n"+
				"projectId: %s\nschema: '{\"type\":\"object\"}'\n", "adt-planned-"+ts.suffix,
				"https://types.example.com/"+ts.handle("opt-planned"), projectID)
		}
		flows := "019a0000-0000-7000-8000-0000000002b1"
		none := "019a0000-0000-7000-8000-0000000002b2"

		outcome := ts.importWith(projectDoc(flows, "opt-planned-flows", "managedTypes:\n- flow\n")+"---\n"+
			flowDoc(flows)+"---\n"+intentDoc(flows), true, true)
		ts.Require().Len(outcome.Results, 3, outcome.Results)
		codes := map[string]string{}
		for _, result := range outcome.Results {
			codes[result.ResourceType] = result.Code
		}
		ts.Empty(codes["flow"], outcome.Results)
		ts.Equal("PRJ-1017", codes["authorization_detail_type"], outcome.Results)

		outcome = ts.importWith(projectDoc(none, "opt-planned-none", "")+"---\n"+flowDoc(none), true, true)
		ts.Require().Len(outcome.Results, 2, outcome.Results)
		for _, result := range outcome.Results {
			if result.ResourceType == "flow" {
				ts.Equal("PRJ-1017", result.Code, outcome.Results)
			}
		}
		ts.Equal(http.StatusNotFound, ts.getJSON("/projects/"+flows, nil), "a dry run writes nothing")
	})

	ts.Run("an export limited to the project holds only its resources", func() {
		status, resp := ts.do(http.MethodPost, "/export",
			fmt.Sprintf(`{"applications":["*"],"themes":["*"],"projectId":%q}`, shop.ID))
		ts.Require().Equal(http.StatusOK, status, resp)
		var exported struct {
			Resources string `json:"resources"`
		}
		ts.Require().NoError(json.Unmarshal([]byte(resp), &exported))
		ts.Contains(exported.Resources, ts.handle("app-opt-shop"))
		ts.NotContains(exported.Resources, ts.handle("app-opt-org"))
		ts.NotContains(exported.Resources, ts.handle("theme-opt-org"))

		status, resp = ts.do(http.MethodPost, "/export",
			`{"applications":["*"],"projectId":"019a0000-0000-7000-8000-00000000dead"}`)
		ts.Equal(http.StatusBadRequest, status, resp)
		ts.Equal("EXP-1005", codeOf(ts.T(), resp))

		org := ts.createApp(ts.appBody("opt-org-named", `"ouId":%q`, defaultOUID))
		status, resp = ts.do(http.MethodPost, "/export",
			fmt.Sprintf(`{"applications":[%q],"projectId":%q}`, org.ID, shop.ID))
		ts.Require().Equal(http.StatusOK, status, "a named organization resource the project may use is exported")
		ts.Require().NoError(json.Unmarshal([]byte(resp), &exported))
		ts.Contains(exported.Resources, org.ID)

		other := ts.createManaged(fmt.Sprintf(`{"handle":%q,"displayName":"Other","managedTypes":["app"]}`,
			ts.handle("opt-other")))
		elsewhere := ts.createApp(ts.appBody("opt-other-named", `"projectId":%q`, other.ID))
		status, resp = ts.do(http.MethodPost, "/export",
			fmt.Sprintf(`{"applications":[%q],"projectId":%q}`, elsewhere.ID, shop.ID))
		ts.Equal(http.StatusBadRequest, status, resp)
		ts.Equal("EXP-1006", codeOf(ts.T(), resp))
	})
}

// Where projects are required, a project manages and reports every type, whichever types it was created or
// updated with.
func (ts *ProjectAPITestSuite) TestRequiredProjectsManageEveryType() {
	var every []string
	ts.Require().NoError(json.Unmarshal([]byte(everyManagedType), &every))

	project := ts.createManaged(fmt.Sprintf(`{"handle":%q,"displayName":"Every","managedTypes":["app"]}`,
		ts.handle("req-every")))
	ts.Equal(every, project.ManagedTypes)

	status, resp := ts.do(http.MethodPut, "/projects/"+project.ID, `{"displayName":"Every","managedTypes":[]}`)
	ts.Require().Equal(http.StatusOK, status, resp)
	var updated managedProject
	ts.Require().NoError(json.Unmarshal([]byte(resp), &updated))
	ts.Equal(every, updated.ManagedTypes)

	status, resp = ts.do(http.MethodPut, "/projects/"+project.ID, `{"displayName":"Every","managedTypes":["nope"]}`)
	ts.Equal(http.StatusBadRequest, status, resp)
	ts.Equal("PRJ-1015", codeOf(ts.T(), resp))
}

// everyManagedType is every resource type a project can manage, as JSON.
const everyManagedType = `["app","agent","rs","authzdetail","role","flow","vc","user","group","ou","design",` +
	`"notificationtemplate"]`

// createManaged posts a project, requires a 201, and records it for cleanup.
func (ts *ProjectAPITestSuite) createManaged(body string) managedProject {
	status, resp := ts.do(http.MethodPost, "/projects", body)
	ts.Require().Equal(http.StatusCreated, status, resp)
	var created managedProject
	ts.Require().NoError(json.Unmarshal([]byte(resp), &created))
	ts.projects = append(ts.projects, created.ID)
	return created
}

// projectConfig is the project section of the control plane's deployment.yaml.
func projectConfig(required bool) map[string]interface{} {
	return map[string]interface{}{"project": map[string]interface{}{"required": required}}
}
