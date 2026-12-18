// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// projectApplication is the part of an application create or update response these tests read.
type projectApplication struct {
	ID        string `json:"id"`
	OUID      string `json:"ouId"`
	ProjectID string `json:"projectId"`
}

// projectApplicationList is the part of an application list response these tests read.
type projectApplicationList struct {
	TotalResults int `json:"totalResults"`
	Applications []struct {
		ID          string `json:"id"`
		ProjectID   string `json:"projectId"`
		IsOwnedByOU *bool  `json:"isOwnedByOU"`
	} `json:"applications"`
}

// Projects share the system organization unit, yet each lists only its own applications.
func (ts *ProjectAPITestSuite) TestCreateApplicationInProject() {
	shop := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Shop"}`, ts.handle("app-shop")))
	other := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Other"}`, ts.handle("app-other")))

	inShop := ts.createApp(ts.appBody("shop", `"projectId":%q`, shop.ID))
	ts.Equal(defaultOUID, inShop.OUID)
	ts.Equal(shop.ID, inShop.ProjectID)
	inOther := ts.createApp(ts.appBody("other", `"projectId":%q`, other.ID))
	ts.Equal(defaultOUID, inOther.OUID)

	shopList := ts.listApps("?projectId=" + url.QueryEscape(shop.ID))
	ts.Equal([]string{inShop.ID}, ts.appIDs(shopList))
	ts.Equal(shop.ID, shopList.Applications[0].ProjectID)
	ts.Equal([]string{inOther.ID}, ts.appIDs(ts.listApps("?projectId="+url.QueryEscape(other.ID))))

	var fetched projectApplication
	ts.Require().Equal(http.StatusOK, ts.getJSON("/applications/"+inShop.ID, &fetched))
	ts.Equal(shop.ID, fetched.ProjectID)
}

// The Control Plane serves projects, so an application must name one, even with an organization unit, whether
// it is created through the API or an import. The create_application tool is covered with the other MCP tools.
func (ts *ProjectAPITestSuite) TestCreateApplicationRequiresProject() {
	status, body := ts.do(http.MethodPost, "/applications", ts.appBody("unscoped", `"ouId":%q`, defaultOUID))
	ts.Equal(http.StatusBadRequest, status, body)
	ts.Equal("APP-1067", codeOf(ts.T(), body))

	ts.Equal("APP-1067", ts.importFailure(fmt.Sprintf("resource_type: application\nname: %s\ntype: m2m\nouId: %s\n",
		ts.handle("app-import-unscoped"), defaultOUID), false))
}

// An update keeps an application in its project and organization unit unless it names others, moves it from
// one project to another, and moves it to another project's organization unit without changing its project. An
// organization unit that does not exist is refused before the project is checked.
func (ts *ProjectAPITestSuite) TestUpdateApplicationWithProject() {
	first := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"First"}`, ts.handle("app-upd-first")))
	second := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Second"}`, ts.handle("app-upd-second")))
	otherRoot := ts.createRootOU("app-upd-other")
	app := ts.createApp(ts.appBody("updated", `"projectId":%q`, first.ID))

	updated := ts.updateApp(app.ID, ts.appBody("updated", `"description":%q`, "updated"))
	ts.Equal(first.ID, updated.ProjectID, "an update without a project keeps it")
	ts.Equal(defaultOUID, updated.OUID, "an update without an organization unit keeps it")

	updated = ts.updateApp(app.ID, ts.appBody("updated", `"projectId":%q`, second.ID))
	ts.Equal(second.ID, updated.ProjectID)
	ts.Empty(ts.appIDs(ts.listApps("?projectId=" + url.QueryEscape(first.ID))))
	ts.Equal([]string{app.ID}, ts.appIDs(ts.listApps("?projectId="+url.QueryEscape(second.ID))))

	updated = ts.updateApp(app.ID, ts.appBody("updated", `"ouId":%q`, otherRoot))
	ts.Equal(otherRoot, updated.OUID)
	ts.Equal(second.ID, updated.ProjectID, "a move to another project's organization unit keeps the project")

	status, body := ts.do(http.MethodPut, "/applications/"+app.ID,
		ts.appBody("updated", `"ouId":%q`, "019a0000-0000-7000-8000-00000000beef"))
	ts.Equal(http.StatusBadRequest, status, body)
	ts.Equal("APP-1018", codeOf(ts.T(), body))

	status, body = ts.do(http.MethodPut, "/applications/"+app.ID,
		ts.appBody("updated", `"projectId":%q`, "019a0000-0000-7000-8000-00000000dead"))
	ts.Equal(http.StatusBadRequest, status, body)
	ts.Equal("APP-1063", codeOf(ts.T(), body))

	var fetched projectApplication
	ts.Require().Equal(http.StatusOK, ts.getJSON("/applications/"+app.ID, &fetched))
	ts.Equal(otherRoot, fetched.OUID)
	ts.Equal(second.ID, fetched.ProjectID)
}

// An application in a project is placed in any existing organization unit: the system one, or one of another
// project at the root or below the system one. It stays in its project, and a unit that does not exist is refused.
func (ts *ProjectAPITestSuite) TestApplicationInProjectOrganizationUnit() {
	shop := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Shop"}`, ts.handle("app-ou-shop")))
	otherRoot := ts.createRootOU("app-ou-other")
	childOUID := ts.createChildOU("app-ou-child", defaultOUID)

	inDefault := ts.createApp(ts.appBody("ou-default", `"projectId":%q,"ouId":%q`, shop.ID, defaultOUID))
	ts.Equal(defaultOUID, inDefault.OUID)
	inChild := ts.createApp(ts.appBody("ou-child", `"projectId":%q,"ouId":%q`, shop.ID, childOUID))
	ts.Equal(childOUID, inChild.OUID)
	ts.Equal(shop.ID, inChild.ProjectID)
	outside := ts.createApp(ts.appBody("ou-outside", `"projectId":%q,"ouId":%q`, shop.ID, otherRoot))
	ts.Equal(otherRoot, outside.OUID)
	ts.Equal(shop.ID, outside.ProjectID)

	status, body := ts.do(http.MethodPost, "/applications",
		ts.appBody("ou-unknown", `"projectId":%q,"ouId":%q`, shop.ID, "019a0000-0000-7000-8000-00000000beef"))
	ts.Equal(http.StatusBadRequest, status, body)
	ts.Equal("APP-1064", codeOf(ts.T(), body))

	ts.ElementsMatch([]string{inDefault.ID, inChild.ID, outside.ID},
		ts.appIDs(ts.listApps("?projectId="+url.QueryEscape(shop.ID))))

	list := ts.listApps("?projectId=" + url.QueryEscape(shop.ID) + "&filter=" +
		url.QueryEscape(fmt.Sprintf("ouId eq %q", otherRoot)))
	ts.Equal([]string{outside.ID}, ts.appIDs(list))
}

// A project is not deleted while an application is still in it.
func (ts *ProjectAPITestSuite) TestDeleteProjectWithApplicationIsRefused() {
	created := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Busy"}`, ts.handle("app-busy")))
	app := ts.createApp(ts.appBody("busy", `"projectId":%q`, created.ID))

	status, body := ts.do(http.MethodDelete, "/projects/"+created.ID, "")
	ts.Equal(http.StatusConflict, status, body)
	ts.Equal("PRJ-1013", codeOf(ts.T(), body))

	ts.Require().NoError(testutils.DeleteApplication(app.ID))
	status, body = ts.do(http.MethodDelete, "/projects/"+created.ID, "")
	ts.Equal(http.StatusNoContent, status, body)
}

func (ts *ProjectAPITestSuite) TestProjectDeletionCheck() {
	created := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Checked"}`, ts.handle("deletion-check")))
	checkPath := "/projects/" + created.ID + "/deletion-check"

	status, body := ts.do(http.MethodGet, checkPath, "")
	ts.Equal(http.StatusNoContent, status, body)

	app := ts.createApp(ts.appBody("deletion-check", `"projectId":%q`, created.ID))
	status, body = ts.do(http.MethodGet, checkPath, "")
	ts.Equal(http.StatusConflict, status, body)
	ts.Equal("PRJ-1013", codeOf(ts.T(), body))
	ts.Equal(http.StatusOK, ts.getJSON("/projects/"+created.ID, &project{}), "the check deletes nothing")

	ts.Require().NoError(testutils.DeleteApplication(app.ID))
	status, body = ts.do(http.MethodGet, checkPath, "")
	ts.Equal(http.StatusNoContent, status, body)
	ts.Equal(http.StatusOK, ts.getJSON("/projects/"+created.ID, &project{}), "the check deletes nothing")

	status, body = ts.do(http.MethodGet, "/projects/019a0000-0000-7000-8000-00000000dead/deletion-check", "")
	ts.Equal(http.StatusNotFound, status, body)
}

func (ts *ProjectAPITestSuite) TestApplicationWithUnknownProject() {
	const unknownProjectID = "019a0000-0000-7000-8000-00000000dead"

	status, body := ts.do(http.MethodPost, "/applications",
		ts.appBody("unknown", `"projectId":%q`, unknownProjectID))
	ts.Equal(http.StatusBadRequest, status, body)
	ts.Equal("APP-1063", codeOf(ts.T(), body))

	list := ts.listApps("?projectId=" + unknownProjectID)
	ts.Zero(list.TotalResults)
	ts.Empty(list.Applications)

	list = ts.listApps("?projectId=")
	ts.Zero(list.TotalResults)
	ts.Empty(list.Applications)
}

func (ts *ProjectAPITestSuite) TestListApplicationsInProjectWithOtherFilter() {
	created := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Filtered"}`, ts.handle("app-filtered")))

	status, body := ts.do(http.MethodGet, "/applications?projectId="+url.QueryEscape(created.ID)+"&filter="+
		url.QueryEscape(`name eq "app"`), "")

	ts.Equal(http.StatusBadRequest, status, body)
	ts.Equal("APP-1062", codeOf(ts.T(), body))
}

// The list_applications and create_application MCP tools scope applications to a project the same way
// the REST API does.
func (ts *ProjectAPITestSuite) TestApplicationMCPToolsInProject() {
	shop := ts.create(fmt.Sprintf(`{"handle":%q,"displayName":"Shop"}`, ts.handle("app-mcp-shop")))
	childOUID := ts.createChildOU("app-mcp-child", defaultOUID)

	inDefault := ts.createMCPApp(map[string]any{"name": ts.handle("app-mcp-default"), "projectId": shop.ID})
	ts.Equal(defaultOUID, inDefault["ouId"])

	unscoped, raw := ts.callMCPTool("create_application", map[string]any{
		"name": ts.handle("app-mcp-unscoped"), "ouId": defaultOUID,
		"type": "fullstack", "isRegistrationFlowEnabled": false, "isRecoveryFlowEnabled": false,
	})
	ts.Truef(unscoped.Result.IsError, "an application without a project was created: %s", raw)

	inChild := ts.createMCPApp(map[string]any{
		"name": ts.handle("app-mcp-child"), "projectId": shop.ID, "ouId": childOUID,
	})
	ts.Equal(childOUID, inChild["ouId"])
	ts.Equal(shop.ID, inChild["projectId"])

	ts.ElementsMatch([]string{inDefault["id"].(string), inChild["id"].(string)},
		ts.listMCPApps(map[string]any{"projectId": shop.ID}))
	ts.Empty(ts.listMCPApps(map[string]any{"projectId": "019a0000-0000-7000-8000-00000000dead"}))
}

// createMCPApp creates an application through the create_application MCP tool, requires it to succeed,
// and records it for cleanup.
func (ts *ProjectAPITestSuite) createMCPApp(args map[string]any) map[string]any {
	args["type"] = "fullstack"
	args["isRegistrationFlowEnabled"] = false
	args["isRecoveryFlowEnabled"] = false
	created, raw := ts.callMCPTool("create_application", args)
	ts.Require().Falsef(created.Result.IsError, "create failed: %s", raw)
	id, _ := created.Result.StructuredContent["id"].(string)
	ts.Require().NotEmpty(id)
	ts.apps = append(ts.apps, id)
	return created.Result.StructuredContent
}

// listMCPApps lists applications through the list_applications MCP tool and returns their IDs.
func (ts *ProjectAPITestSuite) listMCPApps(args map[string]any) []string {
	listed, raw := ts.callMCPTool("list_applications", args)
	ts.Require().Falsef(listed.Result.IsError, "list failed: %s", raw)
	apps, _ := listed.Result.StructuredContent["applications"].([]any)
	ids := []string{}
	for _, app := range apps {
		id, _ := app.(map[string]any)["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

// appBody builds an application request without inbound authentication, with the given placement
// fields spliced in.
func (ts *ProjectAPITestSuite) appBody(name, placement string, args ...interface{}) string {
	return fmt.Sprintf(`{"name":%q,"type":"fullstack",%s}`, ts.handle("app-"+name), fmt.Sprintf(placement, args...))
}

// createApp posts an application, requires a 201, and records it for cleanup.
func (ts *ProjectAPITestSuite) createApp(body string) projectApplication {
	status, resp := ts.do(http.MethodPost, "/applications", body)
	ts.Require().Equal(http.StatusCreated, status, resp)
	var created projectApplication
	ts.Require().NoError(json.Unmarshal([]byte(resp), &created))
	ts.apps = append(ts.apps, created.ID)
	return created
}

// updateApp puts an application and requires a 200.
func (ts *ProjectAPITestSuite) updateApp(id, body string) projectApplication {
	status, resp := ts.do(http.MethodPut, "/applications/"+id, body)
	ts.Require().Equal(http.StatusOK, status, resp)
	var updated projectApplication
	ts.Require().NoError(json.Unmarshal([]byte(resp), &updated))
	return updated
}

// listApps lists applications with the given query and requires a 200.
func (ts *ProjectAPITestSuite) listApps(query string) projectApplicationList {
	var list projectApplicationList
	ts.Require().Equal(http.StatusOK, ts.getJSON("/applications"+query, &list))
	return list
}

// appIDs returns the IDs of the listed applications.
func (ts *ProjectAPITestSuite) appIDs(list projectApplicationList) []string {
	ids := []string{}
	for _, app := range list.Applications {
		ids = append(ids, app.ID)
	}
	return ids
}

// createRootOU creates a root organization unit in the Default project and records it for cleanup.
func (ts *ProjectAPITestSuite) createRootOU(name string) string {
	id, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: ts.handle(name), Name: name, ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	ts.ous = append(ts.ous, id)
	return id
}

// createChildOU creates an organization unit in the Default project below the given parent and records it for
// cleanup.
func (ts *ProjectAPITestSuite) createChildOU(name, parentID string) string {
	id, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: ts.handle(name), Name: name, Parent: &parentID, ProjectID: defaultProjectID,
	})
	ts.Require().NoError(err)
	ts.ous = append(ts.ous, id)
	return id
}
