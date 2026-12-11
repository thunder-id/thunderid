// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package notification

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var (
	emailHTTPDispatchTestOU = testutils.OrganizationUnit{
		Handle:      "email-http-dispatch-test-ou",
		Name:        "HTTP Email Dispatch Test OU",
		Description: "Organization unit for HTTP email provider dispatch tests",
	}

	emailHTTPDispatchUserType = testutils.UserType{
		Handle:      "email_http_dispatch_user",
		DisplayName: "HTTP Email Dispatch User",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"email":    map[string]interface{}{"type": "string"},
		},
	}
)

// emailHTTPEnvelope mirrors the JSON body an HTTP email provider sends.
type emailHTTPEnvelope struct {
	From *struct {
		Address string `json:"address"`
		Name    string `json:"name"`
	} `json:"from"`
	To []struct {
		Address string `json:"address"`
		Name    string `json:"name"`
	} `json:"to"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	ContentType string `json:"contentType"`
}

// EmailHTTPDispatchTestSuite exercises how an HTTP email provider puts an email on the wire, through
// the email step of an OTP authentication flow. The connection API is covered by the connection
// suite; what matters here is the request the endpoint receives and how a failed send surfaces.
type EmailHTTPDispatchTestSuite struct {
	suite.Suite
	client     *http.Client
	mockServer *testutils.MockNotificationServer
	ouID       string
	userTypeID string
	userIDs    []string
	email      string
}

func TestEmailHTTPDispatchTestSuite(t *testing.T) {
	suite.Run(t, new(EmailHTTPDispatchTestSuite))
}

func (ts *EmailHTTPDispatchTestSuite) SetupSuite() {
	ts.client = testutils.GetHTTPClient()
	ts.email = common.GenerateUniqueUsername("emailhttpuser") + "@example.com"

	ouID, err := testutils.CreateOrganizationUnit(emailHTTPDispatchTestOU)
	ts.Require().NoError(err, "Failed to create test organization unit")
	ts.ouID = ouID

	userType := emailHTTPDispatchUserType
	userType.OUID = ouID
	userTypeID, err := testutils.CreateUserType(userType)
	ts.Require().NoError(err, "Failed to create test user type")
	ts.userTypeID = userTypeID

	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID:       ouID,
		Type:       userType.Handle,
		Attributes: json.RawMessage(`{"username": "emailhttpuser", "email": "` + ts.email + `"}`),
	})
	ts.Require().NoError(err, "Failed to create test user")
	ts.userIDs = userIDs

	ts.mockServer, err = testutils.NewMockNotificationServer()
	ts.Require().NoError(err, "Failed to create mock notification server")
}

func (ts *EmailHTTPDispatchTestSuite) TearDownSuite() {
	if len(ts.userIDs) > 0 {
		if err := testutils.CleanupUsers(ts.userIDs); err != nil {
			ts.T().Logf("Failed to cleanup users during teardown: %v", err)
		}
	}
	if ts.userTypeID != "" {
		if err := testutils.DeleteUserType(ts.userTypeID); err != nil {
			ts.T().Logf("Failed to delete user type during teardown: %v", err)
		}
	}
	if ts.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.ouID); err != nil {
			ts.T().Logf("Failed to delete organization unit during teardown: %v", err)
		}
	}
	if ts.mockServer != nil {
		if err := ts.mockServer.Stop(); err != nil {
			ts.T().Logf("Failed to stop mock notification server during teardown: %v", err)
		}
	}
}

func (ts *EmailHTTPDispatchTestSuite) SetupTest() {
	ts.mockServer.ClearMessages()
	ts.mockServer.SetResponseStatus(0)
}

// createProvider creates an HTTP email provider pointed at the mock endpoint, with the given extra
// fields, and registers its deletion.
func (ts *EmailHTTPDispatchTestSuite) createProvider(name string, extra map[string]interface{}) string {
	senderID, err := testutils.CreateEmailHTTPProvider(name, ts.ouID, ts.mockServer.GetSendEmailURL(), extra)
	ts.Require().NoError(err, "Failed to create the HTTP email provider")
	// Cleanups run last in, first out, so the flow that references the provider is deleted first.
	ts.T().Cleanup(func() {
		if err := testutils.DeleteNotificationSender(senderID); err != nil {
			ts.T().Logf("Failed to delete provider %s: %v", senderID, err)
		}
	})
	return senderID
}

// createApp creates an email OTP authentication flow whose email step sends through the provider,
// and an application that uses it, and registers their deletion.
func (ts *EmailHTTPDispatchTestSuite) createApp(handle, senderID string, bestEffort bool) string {
	flowID, err := testutils.CreateFlow(emailOTPFlow(handle, senderID, bestEffort))
	ts.Require().NoError(err, "Failed to create the email OTP flow")
	ts.T().Cleanup(func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete flow %s: %v", flowID, err)
		}
	})

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:             ts.ouID,
		Name:             "HTTP Email Dispatch " + handle,
		ClientID:         handle + "_client",
		ClientSecret:     handle + "_secret",
		RedirectURIs:     []string{"http://localhost:3000/callback"},
		AllowedUserTypes: []string{emailHTTPDispatchUserType.Handle},
		AuthFlowID:       flowID,
	})
	ts.Require().NoError(err, "Failed to create the test application")
	ts.T().Cleanup(func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete application %s: %v", appID, err)
		}
	})
	return appID
}

// submitEmail starts the application's flow and submits the user's address, which runs the email
// step, with the given correlation ID on the request that does so. It returns the response status
// and the decoded step when the status is 200.
func (ts *EmailHTTPDispatchTestSuite) submitEmail(appID, correlationID string) (int, *common.FlowStep) {
	step, err := common.InitiateAuthenticationFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	ts.Require().True(common.HasInput(step.Data.Inputs, "email"), "The flow should ask for the email address")

	payload, err := json.Marshal(map[string]interface{}{
		"executionId":    step.ExecutionID,
		"challengeToken": step.ChallengeToken,
		"action":         "action_email",
		"inputs":         map[string]string{"email": ts.email},
	})
	ts.Require().NoError(err, "Failed to marshal flow request")
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/flow/execute", bytes.NewReader(payload))
	ts.Require().NoError(err, "Failed to build flow request")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Correlation-ID", correlationID)
	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to submit the email address")
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err, "Failed to read flow response")
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, nil
	}
	var next common.FlowStep
	ts.Require().NoError(json.Unmarshal(body, &next), "Failed to decode flow response: %s", string(body))
	return resp.StatusCode, &next
}

// awaitMessages waits until the mock endpoint has recorded count requests, and returns them.
func (ts *EmailHTTPDispatchTestSuite) awaitMessages(count int) []testutils.SMSMessage {
	var messages []testutils.SMSMessage
	for i := 0; i < 20; i++ {
		if messages = ts.mockServer.GetMessages(); len(messages) >= count {
			return messages
		}
		time.Sleep(100 * time.Millisecond)
	}
	return messages
}

func (ts *EmailHTTPDispatchTestSuite) TestSendsTheRenderedEmailAsOneJSONPost() {
	senderID := ts.createProvider("HTTP Email Envelope", map[string]interface{}{
		"fromAddress": "no-reply@example.com",
		"fromName":    "Example",
		"headers": []map[string]string{
			{"name": "X-Tenant", "value": "acme"},
			{"name": "Accept", "value": "application/json, text/plain"},
		},
		"authentication": map[string]interface{}{
			"type": "api_key", "properties": map[string]string{"X-Relay-Key": "email-http-dispatch-key"},
		},
	})
	appID := ts.createApp("email_http_dispatch_envelope", senderID, false)

	status, step := ts.submitEmail(appID, "email-http-dispatch-trace")
	ts.Require().Equal(http.StatusOK, status, "A send the endpoint accepts should continue the flow")
	ts.True(common.HasInput(step.Data.Inputs, "otp"), "The flow should ask for the code it sent")
	ts.Equal("true", step.Data.AdditionalData["emailSent"], "The step should report the email as sent")

	messages := ts.awaitMessages(1)
	ts.Require().Len(messages, 1, "The endpoint should receive exactly one request")
	message := messages[0]
	ts.Equal(http.MethodPost, message.Method)
	ts.Equal("application/json", message.ContentType)
	ts.Equal("acme", message.Headers["X-Tenant"])
	ts.Equal("application/json, text/plain", message.Headers["Accept"],
		"A header value containing a comma should arrive whole")
	ts.Equal("email-http-dispatch-key", message.Headers["X-Relay-Key"])
	ts.Equal("email-http-dispatch-trace", message.Headers["X-Correlation-Id"],
		"The request should carry the trace ID of the flow request")

	var envelope emailHTTPEnvelope
	ts.Require().NoError(json.Unmarshal([]byte(message.Message), &envelope),
		"The body should be the JSON envelope: %s", message.Message)
	ts.Require().NotNil(envelope.From, "The envelope should carry the sender")
	ts.Equal("no-reply@example.com", envelope.From.Address)
	ts.Equal("Example", envelope.From.Name)
	ts.Require().Len(envelope.To, 1, "The envelope should name only the step's recipient")
	ts.Equal(ts.email, envelope.To[0].Address)
	ts.Empty(envelope.To[0].Name, "A recipient has no name")
	ts.NotEmpty(envelope.Subject, "The envelope should carry the rendered subject")
	ts.NotEmpty(envelope.Body, "The envelope should carry the rendered body")
	ts.NotContains(envelope.Body, "{{", "The body should be rendered")
	ts.Equal("text/html", envelope.ContentType)
	ts.NotContains(message.Message, `"cc"`, "The envelope has no copy recipients")
	ts.NotContains(message.Message, `"bcc"`, "The envelope has no copy recipients")
}

func (ts *EmailHTTPDispatchTestSuite) TestSenderIsLeftOutWhenNotConfigured() {
	senderID := ts.createProvider("HTTP Email No Sender", nil)
	appID := ts.createApp("email_http_dispatch_no_sender", senderID, false)

	status, _ := ts.submitEmail(appID, "email-http-dispatch-no-sender")
	ts.Require().Equal(http.StatusOK, status)

	messages := ts.awaitMessages(1)
	ts.Require().Len(messages, 1)
	var envelope map[string]json.RawMessage
	ts.Require().NoError(json.Unmarshal([]byte(messages[0].Message), &envelope))
	ts.NotContains(envelope, "from", "The envelope should carry no sender when none is configured")
}

func (ts *EmailHTTPDispatchTestSuite) TestRefusedSendFailsTheStepWithoutRetrying() {
	senderID := ts.createProvider("HTTP Email Refused", nil)
	appID := ts.createApp("email_http_dispatch_refused", senderID, false)
	ts.mockServer.SetResponseStatus(http.StatusServiceUnavailable)

	status, _ := ts.submitEmail(appID, "email-http-dispatch-refused")
	ts.Equal(http.StatusInternalServerError, status, "A refused send should fail the step as a server error")

	// Absence of a retry cannot be signalled, so allow the window in which one would have happened.
	time.Sleep(500 * time.Millisecond)
	ts.Len(ts.mockServer.GetMessages(), 1, "A failed send should not be retried")
}

func (ts *EmailHTTPDispatchTestSuite) TestRefusedSendCompletesABestEffortStep() {
	senderID := ts.createProvider("HTTP Email Best Effort", nil)
	appID := ts.createApp("email_http_dispatch_best_effort", senderID, true)
	ts.mockServer.SetResponseStatus(http.StatusBadRequest)

	status, step := ts.submitEmail(appID, "email-http-dispatch-best-effort")
	ts.Require().Equal(http.StatusOK, status, "A best-effort step should complete when the send fails")
	ts.True(common.HasInput(step.Data.Inputs, "otp"), "The flow should move past the best-effort step")
	ts.Equal("false", step.Data.AdditionalData["emailSent"], "The step should report the email as not sent")
	ts.Len(ts.awaitMessages(1), 1, "The endpoint should have received the one request")
}

// emailOTPFlow assembles an OTP authentication flow whose code is sent by the email step through
// the given provider.
func emailOTPFlow(handle, senderID string, bestEffort bool) testutils.Flow {
	emailInput := map[string]interface{}{
		"ref": "input_email", "identifier": "email", "type": "EMAIL_INPUT", "required": true,
	}
	emailProperties := map[string]interface{}{"emailTemplate": "otp", "senderId": senderID}
	if bestEffort {
		emailProperties["bestEffort"] = true
	}
	return testutils.Flow{
		Name:     fmt.Sprintf("HTTP Email Dispatch Flow %s", handle),
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_email"},
			{
				"id":   "prompt_email",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{{
					"inputs": []map[string]interface{}{emailInput},
					"action": map[string]interface{}{"ref": "action_email", "nextNode": "generate_otp"},
				}},
			},
			{
				"id":   "generate_otp",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "OTPExecutor", "mode": "generate", "inputs": []map[string]interface{}{emailInput},
				},
				"onSuccess": "email_send",
			},
			{
				"id":         "email_send",
				"type":       "TASK_EXECUTION",
				"properties": emailProperties,
				"executor": map[string]interface{}{
					"name": "EmailExecutor", "mode": "send", "inputs": []map[string]interface{}{emailInput},
				},
				"onSuccess": "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{{
					"inputs": []map[string]interface{}{
						{"ref": "input_otp", "identifier": "otp", "type": "OTP_INPUT", "required": true},
					},
					"action": map[string]interface{}{"ref": "action_otp", "nextNode": "verify_otp"},
				}},
			},
			{
				"id":        "verify_otp",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "OTPExecutor", "mode": "verify"},
				"onSuccess": "auth_assert",
			},
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	}
}
