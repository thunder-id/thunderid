// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importexport

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	flowOURequiredCode      = "FLM-1029"
	flowOUUnknownCode       = "FLM-1027"
	flowOUUpdateRefusedCode = "FLM-1028"
	flowDocumentNodes       = "nodes:\n" +
		"  - id: start\n    type: START\n    onSuccess: prompt_credentials\n" +
		"  - id: prompt_credentials\n    type: PROMPT\n    prompts:\n      - inputs:\n" +
		"          - ref: input_001\n            identifier: username\n            type: TEXT_INPUT\n" +
		"            required: true\n" +
		"          - ref: input_002\n            identifier: password\n            type: PASSWORD_INPUT\n" +
		"            required: true\n" +
		"        action:\n          ref: action_001\n          nextNode: credentials_auth\n" +
		"  - id: credentials_auth\n    type: TASK_EXECUTION\n    executor:\n      name: CredentialsAuthExecutor\n" +
		"      inputs:\n" +
		"        - ref: input_001\n          identifier: username\n          type: TEXT_INPUT\n" +
		"          required: true\n" +
		"        - ref: input_002\n          identifier: password\n          type: PASSWORD_INPUT\n" +
		"          required: true\n" +
		"    onSuccess: authorization_check\n" +
		"  - id: authorization_check\n    type: TASK_EXECUTION\n    executor:\n      name: AuthorizationExecutor\n" +
		"    onSuccess: auth_assert\n" +
		"  - id: auth_assert\n    type: TASK_EXECUTION\n    executor:\n      name: AuthAssertExecutor\n" +
		"    onSuccess: end\n" +
		"  - id: end\n    type: END\n"
)

// flowDocument builds a flow import document. owner holds the ouId and ouHandle lines the document names its owner
// with, each ending in a line break, or nothing.
func flowDocument(id, handle, owner string) string {
	return fmt.Sprintf("resource_type: flow\nid: %s\nhandle: %s\nname: Import Owner Flow\nflowType: AUTHENTICATION\n%s%s",
		id, handle, owner, flowDocumentNodes)
}

// importFlow imports a single flow document and returns its outcome.
func (suite *ImportExportErrorSuite) importFlow(content string, dryRun bool, upsert bool) testutils.ImportItem {
	payload := suite.importBody(testutils.ImportRequest{
		Content: content,
		DryRun:  dryRun,
		Options: testutils.ImportOptions{Upsert: upsert, ContinueOnError: true, Target: "runtime"},
	})
	status, body := suite.postJSON(suite.client, "/import", payload)
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	var resp testutils.ImportResponse
	suite.Require().NoError(json.Unmarshal(body, &resp))
	suite.Require().Len(resp.Results, 1, "body: %s", body)
	return resp.Results[0]
}

// flowOwner returns the ouId a flow reports, or an empty string when the flow does not exist.
func (suite *ImportExportErrorSuite) flowOwner(id string) string {
	resp, err := testutils.GetHTTPClient().Get(testutils.TestServerURL + "/flows/" + id)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var flow struct {
		OUID string `json:"ouId"`
	}
	suite.Require().NoError(json.NewDecoder(resp.Body).Decode(&flow))
	return flow.OUID
}

// TestImportFlowOwner covers how an imported flow names the organization unit that owns it: by id, by handle, with
// the id winning when both are given, and what is refused when it names none or one that does not exist.
func (suite *ImportExportErrorSuite) TestImportFlowOwner() {
	defaultOUID, err := testutils.DefaultOUID()
	suite.Require().NoError(err)

	tests := []struct {
		name      string
		owner     string
		wantCode  string
		wantOwner string
	}{
		{name: "by id", owner: "ouId: " + defaultOUID + "\n", wantOwner: defaultOUID},
		{name: "by handle", owner: "ouHandle: default\n", wantOwner: defaultOUID},
		{name: "the id wins over the handle", owner: "ouId: " + defaultOUID + "\nouHandle: nowhere\n",
			wantOwner: defaultOUID},
		{name: "no owner is refused", owner: "", wantCode: flowOURequiredCode},
		{name: "unknown handle is refused", owner: "ouHandle: nowhere\n", wantCode: flowOUUnknownCode},
		{name: "unknown id is refused", owner: "ouId: 01900000-0000-7000-8000-0000000000ff\n",
			wantCode: flowOUUnknownCode},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			id := newImportUUID(suite)
			handle := fmt.Sprintf("import-flow-owner-%d", time.Now().UnixNano())
			defer func() { _ = testutils.DeleteFlow(id) }()

			dryRun := suite.importFlow(flowDocument(id, handle, tc.owner), true, false)
			result := suite.importFlow(flowDocument(id, handle, tc.owner), false, false)

			if tc.wantCode != "" {
				suite.Equal("failed", dryRun.Status, "the dry run refuses what the import refuses")
				suite.Equal(tc.wantCode, dryRun.Code)
				suite.Equal("failed", result.Status)
				suite.Equal(tc.wantCode, result.Code)
				suite.Empty(suite.flowOwner(id), "a refused flow is not created")
				return
			}
			suite.Equal("success", dryRun.Status, "message: %s", dryRun.Message)
			suite.Require().Equal("success", result.Status, "message: %s", result.Message)
			suite.Equal(tc.wantOwner, suite.flowOwner(id))
		})
	}
}

// TestImportFlowRefusesToChangeTheOwner covers an upsert of a flow that names another owner than the one it has: the
// dry run refuses it as the import does.
func (suite *ImportExportErrorSuite) TestImportFlowRefusesToChangeTheOwner() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: fmt.Sprintf("import-flow-other-%d", time.Now().UnixNano()), Name: "Import flow other owner",
	})
	suite.Require().NoError(err)
	id := newImportUUID(suite)
	handle := fmt.Sprintf("import-flow-owner-%d", time.Now().UnixNano())
	defer func() {
		_ = testutils.DeleteFlow(id)
		_ = testutils.DeleteOrganizationUnit(ouID)
	}()
	created := suite.importFlow(flowDocument(id, handle, "ouHandle: default\n"), false, false)
	suite.Require().Equal("success", created.Status, "message: %s", created.Message)

	other := flowDocument(id, handle, "ouId: "+ouID+"\n")
	dryRun := suite.importFlow(other, true, true)
	result := suite.importFlow(other, false, true)

	suite.Equal("failed", dryRun.Status)
	suite.Equal(flowOUUpdateRefusedCode, dryRun.Code)
	suite.Equal("failed", result.Status)
	suite.Equal(flowOUUpdateRefusedCode, result.Code)
}

// A dry run predicts the import of resources whose organization unit the same import creates: the real import
// creates the unit first, so a dry run of a new deployment's starting resources does not refuse them for it.
func (suite *ImportExportErrorSuite) TestADryRunTakesTheUnitsTheImportCreates() {
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	ouID := "dry-run-ou-" + suffix
	ouHandle := "dry-run-ou-" + suffix
	documents := []string{
		fmt.Sprintf("resource_type: organization_unit\nid: %s\nhandle: %s\nname: Dry Run Unit %s\n", ouID, ouHandle, suffix),
		flowDocument("dry-run-flow-id-"+suffix, "dry-run-flow-id-"+suffix, "ouId: "+ouID+"\n"),
		flowDocument("dry-run-flow-handle-"+suffix, "dry-run-flow-handle-"+suffix, "ouHandle: "+ouHandle+"\n"),
		fmt.Sprintf("resource_type: group\nid: dry-run-group-%s\nname: Dry Run Group %s\nouId: %s\n", suffix, suffix, ouID),
		fmt.Sprintf("resource_type: role\nid: dry-run-role-%s\nname: Dry Run Role %s\nouId: %s\n", suffix, suffix, ouID),
	}
	payload := suite.importBody(testutils.ImportRequest{
		Content: strings.Join(documents, "---\n"),
		DryRun:  true,
		Options: testutils.ImportOptions{Upsert: true, ContinueOnError: true, Target: "runtime"},
	})
	status, body := suite.postJSON(suite.keyClient, "/import", payload)
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	var resp testutils.ImportResponse
	suite.Require().NoError(json.Unmarshal(body, &resp))
	suite.Require().Len(resp.Results, len(documents), "body: %s", body)
	for _, result := range resp.Results {
		suite.Equal("success", result.Status, "%s %s: %s %s", result.ResourceType, result.ResourceID, result.Code,
			result.Message)
	}
	suite.Empty(suite.flowOwner("dry-run-flow-id-"+suffix), "a dry run wrote a flow")
}

// TestImportApplicationFlowMustBeVisibleToItsUnit covers an imported application that names a flow: the flow must be
// owned by the application's organization unit or shared with it, including by a policy the same import declares.
func (suite *ImportExportErrorSuite) TestImportApplicationFlowMustBeVisibleToItsUnit() {
	appOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: fmt.Sprintf("import-app-flow-ou-%d", time.Now().UnixNano()), Name: "Import app flow unit",
	})
	suite.Require().NoError(err)
	defer func() { _ = testutils.DeleteOrganizationUnit(appOUID) }()

	tests := []struct {
		name     string
		owner    string
		sharing  string
		wantCode string
	}{
		{name: "a flow of another unit is refused", owner: "ouHandle: default\n", wantCode: "APP-1007"},
		{name: "a flow shared with every unit is accepted", owner: "ouHandle: default\n",
			sharing: "sharingPolicies:\n  - id: %s\n    allUnits: {}\n"},
		{name: "a flow of the application's unit is accepted", owner: "ouId: " + appOUID + "\n"},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			flowID, appID := newImportUUID(suite), newImportUUID(suite)
			handle := fmt.Sprintf("import-app-flow-%d", time.Now().UnixNano())
			flow := flowDocument(flowID, handle, tc.owner)
			if tc.sharing != "" {
				flow += fmt.Sprintf(tc.sharing, newImportUUID(suite))
			}
			app := fmt.Sprintf("resource_type: application\nid: %s\nname: %q\ntype: custom\nouId: %s\nauthFlowId: %s\n",
				appID, "Import Flow App "+appID[:8], appOUID, flowID)
			defer func() {
				_ = testutils.DeleteApplication(appID)
				_ = testutils.DeleteFlow(flowID)
			}()

			payload := suite.importBody(testutils.ImportRequest{
				Content: flow + "---\n" + app,
				Options: testutils.ImportOptions{ContinueOnError: true, Target: "runtime"},
			})
			status, body := suite.postJSON(suite.client, "/import", payload)
			suite.Require().Equal(http.StatusOK, status, "body: %s", body)
			var resp testutils.ImportResponse
			suite.Require().NoError(json.Unmarshal(body, &resp))
			suite.Require().Len(resp.Results, 2, "body: %s", body)
			suite.Require().Equal("success", resp.Results[0].Status, "flow: %s", resp.Results[0].Message)

			appResult := resp.Results[1]
			if tc.wantCode != "" {
				suite.Equal("failed", appResult.Status)
				suite.Equal(tc.wantCode, appResult.Code, "message: %s", appResult.Message)
				return
			}
			suite.Equal("success", appResult.Status, "%s: %s", appResult.Code, appResult.Message)
		})
	}
}
