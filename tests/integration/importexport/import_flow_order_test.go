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
	invalidNodeConfigCode      = "FLM-1021"
	callTargetFlowNotFoundCode = "FLM-1025"
)

// TestImportDeviceGrantFlowAndTheFlowItCalls covers one import that carries a Device Grant flow and the flow it calls:
// both are imported whichever of them the request lists first.
func (suite *ImportExportErrorSuite) TestImportDeviceGrantFlowAndTheFlowItCalls() {
	for name, deviceFirst := range map[string]bool{"device grant flow first": true, "device grant flow last": false} {
		suite.Run(name, func() {
			loginID, deviceID := newImportUUID(suite), newImportUUID(suite)
			stamp := time.Now().UnixNano()
			defer suite.deleteFlows(deviceID, loginID)

			login := flowDocument(loginID, fmt.Sprintf("import-order-login-%d", stamp), "ouHandle: default\n")
			device := deviceGrantFlowDocument(deviceID, fmt.Sprintf("import-order-device-%d", stamp), loginID)
			documents := []string{login, device}
			if deviceFirst {
				documents = []string{device, login}
			}

			results := suite.importFlowDocuments(documents...)

			suite.Require().Len(results, 2)
			for _, result := range results {
				suite.Equal("success", result.Status, "flow %s: %s", result.ResourceID, result.Message)
			}
			suite.NotEmpty(suite.flowOwner(loginID))
			suite.NotEmpty(suite.flowOwner(deviceID))
		})
	}
}

// TestImportDeviceGrantFlowThatCallsAFlowThatIsNowhere covers a Device Grant flow whose target is neither in the
// import nor stored: it is refused as before, and the flow imported beside it is not held back.
func (suite *ImportExportErrorSuite) TestImportDeviceGrantFlowThatCallsAFlowThatIsNowhere() {
	loginID, deviceID, missingID := newImportUUID(suite), newImportUUID(suite), newImportUUID(suite)
	stamp := time.Now().UnixNano()
	defer suite.deleteFlows(deviceID, loginID)

	results := suite.importFlowDocuments(
		deviceGrantFlowDocument(deviceID, fmt.Sprintf("import-order-device-%d", stamp), missingID),
		flowDocument(loginID, fmt.Sprintf("import-order-login-%d", stamp), "ouHandle: default\n"),
	)

	suite.Require().Len(results, 2)
	outcomes := map[string]testutils.ImportItem{}
	for _, result := range results {
		outcomes[result.ResourceID] = result
	}
	suite.Equal("failed", outcomes[deviceID].Status)
	suite.Equal(callTargetFlowNotFoundCode, outcomes[deviceID].Code)
	suite.Equal("success", outcomes[loginID].Status, "message: %s", outcomes[loginID].Message)
	suite.Empty(suite.flowOwner(deviceID))
}

// TestImportAuthenticationFlowThatCallsAFlowActingForItsCaller covers one import that carries an authentication flow
// and the administration flow it calls: the authentication flow is refused whichever of them the request lists first.
func (suite *ImportExportErrorSuite) TestImportAuthenticationFlowThatCallsAFlowActingForItsCaller() {
	for name, callerFirst := range map[string]bool{"calling flow first": true, "calling flow last": false} {
		suite.Run(name, func() {
			adminID, callerID := newImportUUID(suite), newImportUUID(suite)
			stamp := time.Now().UnixNano()
			defer suite.deleteFlows(callerID, adminID)

			admin := fmt.Sprintf("resource_type: flow\nid: %s\nhandle: import-order-admin-%d\n"+
				"name: Import Order Administration Flow\nflowType: ADMINISTRATION\nouHandle: default\nnodes:\n"+
				"  - id: start\n    type: START\n    onSuccess: authorization_check\n"+
				"  - id: authorization_check\n    type: TASK_EXECUTION\n    executor:\n"+
				"      name: AuthorizationExecutor\n    onSuccess: end\n"+
				"  - id: end\n    type: END\n", adminID, stamp)
			caller := strings.Replace(
				flowDocument(callerID, fmt.Sprintf("import-order-caller-%d", stamp), "ouHandle: default\n"),
				"    onSuccess: end\n", "    onSuccess: call_administration\n"+
					"  - id: call_administration\n    type: CALL\n    flow:\n      ref: "+adminID+"\n    onSuccess: end\n", 1)
			documents := []string{admin, caller}
			if callerFirst {
				documents = []string{caller, admin}
			}

			results := suite.importFlowDocuments(documents...)

			suite.Require().Len(results, 2)
			outcomes := map[string]testutils.ImportItem{}
			for _, result := range results {
				outcomes[result.ResourceID] = result
			}
			suite.Equal("success", outcomes[adminID].Status, "message: %s", outcomes[adminID].Message)
			suite.Equal("failed", outcomes[callerID].Status)
			suite.Equal(invalidNodeConfigCode, outcomes[callerID].Code)
			suite.Empty(suite.flowOwner(callerID))
		})
	}
}

// importFlowDocuments imports the flow documents as one request and returns the outcome of each.
func (suite *ImportExportErrorSuite) importFlowDocuments(documents ...string) []testutils.ImportItem {
	payload := suite.importBody(testutils.ImportRequest{
		Content: strings.Join(documents, "---\n"),
		Options: testutils.ImportOptions{ContinueOnError: true, Target: "runtime"},
	})
	status, body := suite.postJSON(suite.client, "/import", payload)
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	var resp testutils.ImportResponse
	suite.Require().NoError(json.Unmarshal(body, &resp))
	return resp.Results
}

// deleteFlows removes the flows an import created, in the order given, so the shared server is not left mutated.
func (suite *ImportExportErrorSuite) deleteFlows(ids ...string) {
	for _, id := range ids {
		if suite.flowOwner(id) == "" {
			continue
		}
		if err := testutils.DeleteFlow(id); err != nil {
			suite.T().Logf("Failed to delete imported flow %s: %v", id, err)
		}
	}
}

// deviceGrantFlowDocument builds a Device Grant flow import document that calls the flow with the given id once the
// user code is verified.
func deviceGrantFlowDocument(id, handle, callsFlowID string) string {
	return fmt.Sprintf("resource_type: flow\nid: %s\nhandle: %s\nname: Import Order Device Grant Flow\n"+
		"flowType: DEVICE_GRANT\nouHandle: default\nnodes:\n"+
		"  - id: start\n    type: START\n    onSuccess: verify_user_code\n"+
		"  - id: verify_user_code\n    type: TASK_EXECUTION\n    executor:\n      name: DeviceCodeExecutor\n"+
		"    onSuccess: call_authentication\n    onIncomplete: prompt_user_code\n"+
		"  - id: prompt_user_code\n    type: PROMPT\n    prompts:\n      - inputs:\n"+
		"          - ref: input_user_code\n            identifier: user_code\n            type: TEXT_INPUT\n"+
		"            required: true\n"+
		"        action:\n          ref: device-code-submit\n          nextNode: verify_user_code\n"+
		"  - id: call_authentication\n    type: CALL\n    flow:\n      ref: %s\n    onSuccess: end\n"+
		"  - id: end\n    type: END\n", id, handle, callsFlowID)
}
