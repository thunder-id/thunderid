// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var testServerURL = testutils.TestServerURL

// MockHTTPBaseURL stands in for a suite's mock HTTP server in the HTTP request nodes of a flow
// definition. UseMockHTTPServer replaces it with the server's URL.
const MockHTTPBaseURL = "http://mock-http-server"

// UseMockHTTPServer points the HTTP request nodes of a flow definition at the suite's mock HTTP server.
func UseMockHTTPServer(flow testutils.Flow, server *testutils.MockHTTPServer) {
	nodes, _ := flow.Nodes.([]map[string]interface{})
	for _, node := range nodes {
		properties, _ := node["properties"].(map[string]interface{})
		if url, ok := properties["url"].(string); ok {
			properties["url"] = strings.Replace(url, MockHTTPBaseURL, server.GetURL(), 1)
		}
	}
}

// InitiateAuthenticationFlow initiates the authentication flow
func InitiateAuthenticationFlow(appID string, verbose bool, inputs map[string]string, action string) (
	*FlowStep, error) {
	return initiateFlow(appID, "AUTHENTICATION", verbose, inputs, action)
}

// InitiateRegistrationFlow initiates the registration flow
func InitiateRegistrationFlow(appID string, verbose bool, inputs map[string]string, action string) (
	*FlowStep, error) {
	return initiateFlow(appID, "REGISTRATION", verbose, inputs, action)
}

// InitiateRecoveryFlow initiates the recovery flow
func InitiateRecoveryFlow(appID string, verbose bool, inputs map[string]string, action string) (
	*FlowStep, error) {
	return initiateFlow(appID, "RECOVERY", verbose, inputs, action)
}

// InitiateFlowWithHandle initiates a flow of a given type for an application, with the handle field
// set on the request.
func InitiateFlowWithHandle(appID, flowType, handle string, inputs map[string]string) (*FlowStep, error) {
	return initiateFlowWithHandle(appID, flowType, handle, false, inputs, "")
}

// initiateFlow is a generic helper to initiate a flow of a given type
func initiateFlow(appID, flowType string, verbose bool, inputs map[string]string, action string) (
	*FlowStep, error) {
	return initiateFlowWithHandle(appID, flowType, "", verbose, inputs, action)
}

// initiateFlowWithHandle is initiateFlow with the handle field set on the request when it is not empty.
func initiateFlowWithHandle(appID, flowType, handle string, verbose bool, inputs map[string]string,
	action string) (*FlowStep, error) {
	flowReqBody := map[string]interface{}{
		"applicationId": appID,
		"flowType":      flowType,
	}
	if handle != "" {
		flowReqBody["handle"] = handle
	}
	if verbose {
		flowReqBody["verbose"] = true
	}
	if len(inputs) > 0 {
		flowReqBody["inputs"] = inputs
	}
	if action != "" {
		flowReqBody["action"] = action
	}

	reqBody, err := json.Marshal(flowReqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/flow/execute", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create flow request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if flowSecret := testutils.GetFlowSecret(appID); flowSecret != "" {
		req.Header.Set(testutils.FlowSecretHeaderName, flowSecret)
	}

	client := testutils.GetHTTPClient()

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send flow request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	var flowStep FlowStep
	err = json.NewDecoder(resp.Body).Decode(&flowStep)
	if err != nil {
		return nil, fmt.Errorf("failed to parse response body: %w", err)
	}

	return &flowStep, nil
}

// InitiateAuthFlowWithError initiates the authentication flow and expects an error response
func InitiateAuthFlowWithError(appID string, inputs map[string]string) (*ErrorResponse, error) {
	flowReqBody := map[string]interface{}{
		"applicationId": appID,
		"flowType":      "AUTHENTICATION",
	}
	if len(inputs) > 0 {
		flowReqBody["inputs"] = inputs
	}

	reqBody, err := json.Marshal(flowReqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/flow/execute", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create flow request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if flowSecret := testutils.GetFlowSecret(appID); flowSecret != "" {
		req.Header.Set(testutils.FlowSecretHeaderName, flowSecret)
	}

	client := testutils.GetHTTPClient()

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send flow request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var errorResponse ErrorResponse
	err = json.NewDecoder(resp.Body).Decode(&errorResponse)
	if err != nil {
		return nil, fmt.Errorf("failed to parse error response body: %w", err)
	}

	return &errorResponse, nil
}

// ResumeFlow resumes a flow without new inputs or an action selection.
func ResumeFlow(flowID string) (*FlowStep, error) {
	return CompleteFlow(flowID, map[string]string{}, "", "")
}

// CompleteFlow completes the flow with given inputs, action and challenge token
func CompleteFlow(executionId string, inputs map[string]string, action string, challengeToken string) (
	*FlowStep, error) {
	flowStep, _, err := CompleteFlowWithRawResponse(executionId, inputs, action, challengeToken)
	return flowStep, err
}

// CompleteFlowWithRawResponse completes a flow step like CompleteFlow and also returns the raw response
// body, for tests that must check everything the client received and not only the fields FlowStep
// models.
func CompleteFlowWithRawResponse(executionID string, inputs map[string]string, action string,
	challengeToken string) (*FlowStep, string, error) {
	flowReqBody := map[string]interface{}{
		"executionId":    executionID,
		"challengeToken": challengeToken,
	}
	if len(inputs) > 0 {
		flowReqBody["inputs"] = inputs
	}
	if action != "" {
		flowReqBody["action"] = action
	}

	reqBody, err := json.Marshal(flowReqBody)
	if err != nil {
		return nil, "", fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/flow/execute", bytes.NewReader(reqBody))
	if err != nil {
		return nil, "", fmt.Errorf("failed to create flow request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := testutils.GetHTTPClient()

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("failed to send flow request: %w", err)
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read response body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, string(bodyBytes), fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var flowStep FlowStep
	if err := json.Unmarshal(bodyBytes, &flowStep); err != nil {
		return nil, string(bodyBytes), fmt.Errorf("failed to parse response body: %w", err)
	}

	return &flowStep, string(bodyBytes), nil
}

// ExecuteAdministrationFlow starts an administration flow, optionally as the admin.
func ExecuteAdministrationFlow(flowID string, inputs map[string]string, authenticated bool) (
	*FlowExecutionResult, error) {
	token := ""
	if authenticated {
		var err error
		token, err = testutils.GetAccessToken()
		if err != nil {
			return nil, fmt.Errorf("failed to obtain admin access token: %w", err)
		}
	}
	return ExecuteFlowWithToken(token, map[string]interface{}{"flowId": flowID, "inputs": inputs})
}

// ExecuteFlowWithToken posts one flow execution request as the caller the bearer token names, or with
// no token when it is empty.
func ExecuteFlowWithToken(token string, request map[string]interface{}) (*FlowExecutionResult, error) {
	status, body, err := testutils.ExecuteFlowRaw(nil, token, request)
	if err != nil {
		return nil, fmt.Errorf("failed to send flow request: %w", err)
	}

	result := &FlowExecutionResult{StatusCode: status, Body: body}
	if status == http.StatusOK {
		var flowStep FlowStep
		if err := json.Unmarshal(body, &flowStep); err != nil {
			return nil, fmt.Errorf("failed to parse response body %s: %w", string(body), err)
		}
		result.Step = &flowStep
		return result, nil
	}

	var errorResponse ErrorResponse
	if err := json.Unmarshal(body, &errorResponse); err != nil {
		return nil, fmt.Errorf("failed to parse error response body %s: %w", string(body), err)
	}
	result.Error = &errorResponse
	return result, nil
}

// OpenInvitation opens an invite link as the invitee does, with no bearer token: the resume endpoint starts the
// invitee's execution from the invitation, and the first flow request continues it with the link's token.
func OpenInvitation(invitationID, inviteToken string) (*FlowExecutionResult, error) {
	reqBody, err := json.Marshal(map[string]string{"token": inviteToken})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/flow/handoffs/"+invitationID+"/resume",
		bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetRawHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send resume request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read resume response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		result := &FlowExecutionResult{StatusCode: resp.StatusCode, Body: body}
		var errorResponse ErrorResponse
		if err := json.Unmarshal(body, &errorResponse); err != nil {
			return nil, fmt.Errorf("failed to parse error response body %s: %w", string(body), err)
		}
		result.Error = &errorResponse
		return result, nil
	}
	var started struct {
		ExecutionID    string `json:"executionId"`
		ChallengeToken string `json:"challengeToken"`
	}
	if err := json.Unmarshal(body, &started); err != nil {
		return nil, fmt.Errorf("failed to parse resume response body %s: %w", string(body), err)
	}
	return ExecuteFlowWithToken("", map[string]interface{}{"executionId": started.ExecutionID,
		"challengeToken": started.ChallengeToken, "inputs": map[string]string{"inviteToken": inviteToken},
		"verbose": true})
}

// BackdateInvitationSend moves an invitation's last send two minutes back, past the resend cooldown.
func BackdateInvitationSend(r *require.Assertions, invitationID string) {
	raw, err := testutils.QueryRuntimeDB(fmt.Sprintf(`SELECT DATA FROM "FLOW_HANDOFF" WHERE ID = '%s';`,
		invitationID))
	r.NoError(err)
	var data map[string]interface{}
	r.NoError(json.Unmarshal([]byte(raw), &data), "unreadable invitation data %q", raw)
	data["sentAt"] = time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339Nano)
	updated, err := json.Marshal(data)
	r.NoError(err)
	_, err = testutils.QueryRuntimeDB(fmt.Sprintf(`UPDATE "FLOW_HANDOFF" SET DATA = '%s' WHERE ID = '%s';`,
		strings.ReplaceAll(string(updated), "'", "''"), invitationID))
	r.NoError(err)
}

// CompleteAuthFlowWithError completes the authentication flow and expects an error response
func CompleteAuthFlowWithError(executionId string, inputs map[string]string, challengeToken string) (
	*ErrorResponse, error) {
	flowReqBody := map[string]interface{}{
		"executionId":    executionId,
		"challengeToken": challengeToken,
		"inputs":         inputs,
	}

	reqBody, err := json.Marshal(flowReqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequest("POST", testServerURL+"/flow/execute", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("failed to create flow request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	client := testutils.GetHTTPClient()

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send flow request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var errorResponse ErrorResponse
	err = json.NewDecoder(resp.Body).Decode(&errorResponse)
	if err != nil {
		return nil, fmt.Errorf("failed to parse error response body: %w", err)
	}

	return &errorResponse, nil
}

// GetAppConfig retrieves the current application configuration
func GetAppConfig(appID string) (map[string]interface{}, error) {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest(
		"GET",
		fmt.Sprintf("%s/applications/%s", testServerURL, appID),
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("request failed with status %d: %s", resp.StatusCode, string(body))
	}

	var appConfig map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&appConfig); err != nil {
		return nil, fmt.Errorf("failed to parse app config: %w", err)
	}

	return appConfig, nil
}

// UpdateAppConfig updates the application configuration with the specified flow IDs
func UpdateAppConfig(appID, authFlowID, registrationFlowID string) error {
	appConfig, err := GetAppConfig(appID)
	if err != nil {
		return fmt.Errorf("failed to get current app config: %w", err)
	}

	if authFlowID != "" {
		appConfig["authFlowId"] = authFlowID
	}
	if registrationFlowID != "" {
		appConfig["registrationFlowId"] = registrationFlowID
	}
	appConfig["clientSecret"] = "secret123"

	client := testutils.GetHTTPClient()

	jsonPayload, err := json.Marshal(appConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal JSON payload: %w", err)
	}

	req, err := http.NewRequest(
		"PUT",
		fmt.Sprintf("%s/applications/%s", testServerURL, appID),
		bytes.NewBuffer(jsonPayload),
	)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("request failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// CreateNotificationSender creates a custom SMS sender with a specified URL and name via
// /connections/sms-gateway.
func CreateNotificationSender(senderURL, senderName string) (string, error) {
	ouID, err := testutils.DefaultConnectionOUID()
	if err != nil {
		return "", fmt.Errorf("failed to resolve the connection organization unit: %w", err)
	}
	senderRequest := map[string]interface{}{
		"ouId":        ouID,
		"name":        senderName,
		"description": "Custom SMS sender for integration tests",
		"url":         senderURL,
		"httpMethod":  "POST",
		"contentType": "JSON",
	}

	jsonPayload, err := json.Marshal(senderRequest)
	if err != nil {
		return "", fmt.Errorf("failed to marshal sender request: %w", err)
	}

	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("POST", testServerURL+"/connections/sms-gateway", bytes.NewBuffer(jsonPayload))
	if err != nil {
		return "", fmt.Errorf("failed to create sender request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("sender request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("sender creation failed with status %d: %s", resp.StatusCode, string(body))
	}

	var sender map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&sender); err != nil {
		return "", fmt.Errorf("failed to parse sender response: %w", err)
	}

	senderID, ok := sender["id"].(string)
	if !ok {
		return "", fmt.Errorf("sender ID not found in response")
	}

	return senderID, nil
}

// DeleteNotificationSender deletes a notification sender
func DeleteNotificationSender(senderID string) error {
	client := testutils.GetHTTPClient()

	req, err := http.NewRequest("DELETE", testServerURL+"/connections/sms-gateway/"+senderID, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("delete request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("delete failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// RestoreAppConfig restores the original application configuration
func RestoreAppConfig(appID string, originalConfig map[string]interface{}) error {
	if originalConfig == nil {
		return fmt.Errorf("no original config to restore")
	}

	// Add client secret to original config for restoration
	originalConfig["clientSecret"] = "secret123"

	client := testutils.GetHTTPClient()

	jsonPayload, err := json.Marshal(originalConfig)
	if err != nil {
		return fmt.Errorf("failed to marshal original config: %w", err)
	}

	req, err := http.NewRequest(
		"PUT",
		fmt.Sprintf("%s/applications/%s", testServerURL, appID),
		bytes.NewBuffer(jsonPayload),
	)
	if err != nil {
		return fmt.Errorf("failed to create restore request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("restore request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("restore failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// ValidateRequiredInputs validates that the expected input names are present in the flow data
func ValidateRequiredInputs(actualInputs []Inputs, expectedInputNames []string) bool {
	inputMap := make(map[string]bool)
	for _, input := range actualInputs {
		inputMap[input.Identifier] = true
	}

	for _, expectedName := range expectedInputNames {
		if !inputMap[expectedName] {
			return false
		}
	}

	return true
}

// ValidateRequiredActions validates that the expected action refs are present in the flow data
func ValidateRequiredActions(actualActions []Action, expectedActionRefs []string) bool {
	actionMap := make(map[string]bool)
	for _, action := range actualActions {
		actionMap[action.Ref] = true
	}

	for _, expectedRef := range expectedActionRefs {
		if !actionMap[expectedRef] {
			return false
		}
	}

	return true
}

// HasInput checks if a specific input is present in the flow data
func HasInput(inputs []Inputs, inputName string) bool {
	for _, input := range inputs {
		if input.Identifier == inputName {
			return true
		}
	}
	return false
}

// HasAction checks if a specific action is present in the flow data
func HasAction(actions []Action, actionRef string) bool {
	for _, action := range actions {
		if action.Ref == actionRef {
			return true
		}
	}
	return false
}

// WaitAndValidateNotification waits for a notification to be sent and validates it
// This is a generic helper that can be used with different mock server types
func WaitAndValidateNotification(mockServer interface{}, expectedCount int, timeoutSeconds int) error {
	// This would need to be implemented based on the specific mock server interface
	// For now, we'll return a placeholder
	return fmt.Errorf("notification validation not implemented - should be customized per mock server type")
}

// GenerateUniqueUsername generates a unique username using the given prefix
func GenerateUniqueUsername(prefix string) string {
	return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
}

var magicLinkTokenRegex = regexp.MustCompile(`token=([^"&<\s]+)`)

// ExtractMagicLinkToken extracts the magic link token from the email body.
func ExtractMagicLinkToken(e *testutils.EmailMessage) string {
	match := magicLinkTokenRegex.FindStringSubmatch(e.Body)
	if len(match) != 2 {
		return ""
	}
	return match[1]
}

// AwaitEmail waits for the mock SMTP server to receive an email and returns it, failing the test after five seconds.
func AwaitEmail(r *require.Assertions, smtp *testutils.MockSMTPServer) *testutils.EmailMessage {
	var email *testutils.EmailMessage
	r.Eventually(func() bool {
		email = smtp.GetLastEmail()
		return email != nil
	}, 5*time.Second, 100*time.Millisecond, "Expected an email to be sent")
	return email
}
