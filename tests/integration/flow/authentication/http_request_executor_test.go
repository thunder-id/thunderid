// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var (
	httpRequestExecutorFlow = testutils.Flow{
		Name:     "HTTP Request Executor Auth Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_http_request",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "credentials_auth",
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
				},
				"onSuccess": "http_request_notification",
			},
			{
				"id":   "http_request_notification",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"url":    common.MockHTTPBaseURL + "/api/notifications",
					"method": "POST",
					"headers": "{\"Content-Type\": \"application/json\", " +
						"\"X-Flow-Id\": \"{{ctx(flowID)}}\"}",
					"body": "{\"userId\": \"{{ctx(userId)}}\", " +
						"\"username\": \"{{ctx(username)}}\", \"event\": " +
						"\"user_authenticated\", \"unknownField\": \"{{ctx(unknownPlaceholder)}}\"}",
					"responseMapping": "{\"notificationId\": \"id\", \"status\": \"status\"}",
					"timeout":         "5",
				},
				"executor": map[string]interface{}{
					"name": "HTTPRequestExecutor",
				},
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}

	httpRequestExecutorContinueWithErrorFlow = testutils.Flow{
		Name:     "HTTP Request Auth Flow - Continue on Error",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_http_request_error_continue",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "credentials_auth",
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
				},
				"onSuccess": "http_request_notification",
			},
			{
				"id":   "http_request_notification",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"url":           common.MockHTTPBaseURL + "/api/error",
					"method":        "POST",
					"headers":       "{\"Content-Type\": \"application/json\"}",
					"body":          "{\"userId\": \"{{ctx(userId)}}\"}",
					"errorHandling": "{\"failOnError\": false}",
					"timeout":       "5",
				},
				"executor": map[string]interface{}{
					"name": "HTTPRequestExecutor",
				},
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}

	httpRequestExecutorFailOnErrorFlow = testutils.Flow{
		Name:     "HTTP Request Executor Auth Flow - Fail on Error",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_http_request_error_fail",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "credentials_auth",
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
				},
				"onSuccess": "http_request_notification",
			},
			{
				"id":   "http_request_notification",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"url":           common.MockHTTPBaseURL + "/api/error",
					"method":        "POST",
					"headers":       "{\"Content-Type\": \"application/json\"}",
					"body":          "{\"userId\": \"{{ctx(userId)}}\"}",
					"errorHandling": "{\"failOnError\": true}",
					"timeout":       "5",
				},
				"executor": map[string]interface{}{
					"name": "HTTPRequestExecutor",
				},
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}

	// httpRequestExecutorRedirectFlow calls an endpoint that answers with a redirect, failing on error.
	httpRequestExecutorRedirectFlow = testutils.Flow{
		Name:     "HTTP Request Executor Auth Flow - Redirect",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_http_request_redirect",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "credentials_auth",
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
				},
				"onSuccess": "http_request_redirect",
			},
			{
				"id":   "http_request_redirect",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"url":           common.MockHTTPBaseURL + "/api/redirect",
					"method":        "POST",
					"headers":       "{\"Content-Type\": \"application/json\"}",
					"body":          "{\"userId\": \"{{ctx(userId)}}\"}",
					"errorHandling": "{\"failOnError\": true}",
					"timeout":       "5",
				},
				"executor": map[string]interface{}{
					"name": "HTTPRequestExecutor",
				},
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}

	// httpRequestExecutorRequestPlaceholderFlow exercises {{request(...)}} in the HTTP Request
	// Executor body: resolvable current-source and sourceless (source omitted → current) header
	// lookups, plus every unresolvable shape (absent/init-source/missing-name/invalid-type/malformed)
	// that must be kept verbatim.
	httpRequestExecutorRequestPlaceholderFlow = testutils.Flow{
		Name:     "HTTP Request Executor Auth Flow - Request Placeholders",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_http_request_placeholders",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "credentials_auth",
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
				},
				"onSuccess": "http_request_notification",
			},
			{
				"id":   "http_request_notification",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"url":     common.MockHTTPBaseURL + "/api/notifications",
					"method":  "POST",
					"headers": "{\"Content-Type\": \"application/json\"}",
					// The current request carries Accept and Content-Type, so current-source and
					// sourceless (→current) lookups resolve. This app-native flow captures no init
					// request, so init-source and malformed selectors are unresolvable and kept as-is.
					"body": "{" +
						"\"flowAccept\": \"{{request(current.header.Accept)}}\", " +
						"\"flowContentType\": \"{{request(current.header.Content-Type)}}\", " +
						"\"flowAbsentHeader\": \"{{request(current.header.X-Absent-Header)}}\", " +
						"\"flowMissingQuery\": \"{{request(current.query.missingparam)}}\", " +
						"\"flowNoName\": \"{{request(current.header)}}\", " +
						"\"flowEmptyName\": \"{{request(current.header.)}}\", " +
						"\"initContentType\": \"{{request(init.header.Content-Type)}}\", " +
						"\"noSourceAccept\": \"{{request(header.Accept)}}\", " +
						"\"invalidType\": \"{{request(current.wrongtype.x)}}\", " +
						"\"malformed\": \"{{request(malformedselector)}}\", " +
						"\"userId\": \"{{ctx(userId)}}\"" +
						"}",
					"responseMapping": "{\"notificationId\": \"id\", \"status\": \"status\"}",
					"timeout":         "5",
				},
				"executor": map[string]interface{}{
					"name": "HTTPRequestExecutor",
				},
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}

	httpRequestExecutorTestApp = testutils.Application{
		Name:                      "HTTP Request Executor Test Application",
		Description:               "Application for testing HTTP request executor in authentication flows",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "http_request_executor_test_client",
		ClientSecret:              "http_request_executor_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"http_request_test_person"},
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{"userTypeHandle", "ouId", "ouName", "ouHandle"},
		},
	}

	httpRequestTestOU = testutils.OrganizationUnit{
		Name:        "HTTP Request Test OU",
		Handle:      "http-request-test-ou",
		Description: "OU for HTTP request executor authentication tests",
	}

	httpRequestTestEntityType = testutils.UserType{
		Handle:      "http_request_test_person",
		DisplayName: "Http Request Test Person",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{
				"type": "string",
			},
			"password": map[string]interface{}{
				"type":       "string",
				"credential": true,
			},
			"email": map[string]interface{}{
				"type": "string",
			},
			"given_name": map[string]interface{}{
				"type": "string",
			},
			"family_name": map[string]interface{}{
				"type": "string",
			},
		},
	}

	httpRequestTestUser = testutils.User{
		Type: "http_request_test_person",
		Attributes: json.RawMessage(`{
			"username": "httprequestuser",
			"password": "SecurePass123!",
			"email": "httprequest@test.com",
			"given_name": "HTTP",
			"family_name": "User"
		}`),
	}
)

type HTTPRequestExecutorTestSuite struct {
	suite.Suite
	config                 *common.TestSuiteConfig
	mockNotificationServer *testutils.MockHTTPServer
	ouID                   string
	entityTypeID           string
	testAppID              string
	testFlowID             string
}

func TestHTTPRequestAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(HTTPRequestExecutorTestSuite))
}

func (ts *HTTPRequestExecutorTestSuite) SetupSuite() {
	// Initialize config
	ts.config = &common.TestSuiteConfig{}

	// Create test organization unit
	ouID, err := testutils.CreateOrganizationUnit(httpRequestTestOU)
	if err != nil {
		ts.T().Fatalf("Failed to create test organization unit during setup: %v", err)
	}
	ts.ouID = ouID

	// Create test user type within the OU
	httpRequestTestEntityType.OUID = ts.ouID
	schemaID, err := testutils.CreateUserType(httpRequestTestEntityType)
	if err != nil {
		ts.T().Fatalf("Failed to create test user type during setup: %v", err)
	}
	ts.entityTypeID = schemaID

	// Create mock HTTP server
	ts.mockNotificationServer, err = testutils.NewMockHTTPServer()
	if err != nil {
		ts.T().Fatalf("Failed to create mock HTTP server: %v", err)
	}
	for _, flow := range []testutils.Flow{httpRequestExecutorFlow, httpRequestExecutorContinueWithErrorFlow,
		httpRequestExecutorFailOnErrorFlow, httpRequestExecutorRequestPlaceholderFlow,
		httpRequestExecutorRedirectFlow} {
		common.UseMockHTTPServer(flow, ts.mockNotificationServer)
	}

	// Create test user for authentication
	testUser := httpRequestTestUser
	testUser.OUID = ts.ouID
	userIDs, err := testutils.CreateMultipleUsers(testUser)
	if err != nil {
		ts.T().Fatalf("Failed to create test user during setup: %v", err)
	}
	ts.config.CreatedUserIDs = userIDs
	ts.T().Logf("Test user created with ID: %s", ts.config.CreatedUserIDs[0])

	// Create flow
	httpRequestExecutorFlow.OUID = ts.ouID
	flowID, err := testutils.CreateFlow(httpRequestExecutorFlow)
	ts.Require().NoError(err, "Failed to create HTTP request executor flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)
	ts.testFlowID = flowID
	httpRequestExecutorTestApp.AuthFlowID = flowID

	// Create test application
	httpRequestExecutorTestApp.OUID = ts.ouID
	appID, err := testutils.CreateApplication(httpRequestExecutorTestApp)
	if err != nil {
		ts.T().Fatalf("Failed to create test application during setup: %v", err)
	}
	ts.testAppID = appID
}

func (ts *HTTPRequestExecutorTestSuite) TearDownSuite() {
	// Stop the mock HTTP server
	if ts.mockNotificationServer != nil {
		err := ts.mockNotificationServer.Stop()
		if err != nil {
			ts.T().Logf("Failed to stop mock HTTP server during teardown: %v", err)
		}
	}

	// Delete all created users
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to cleanup users during teardown: %v", err)
	}

	// Delete test application
	if ts.testAppID != "" {
		if err := testutils.DeleteApplication(ts.testAppID); err != nil {
			ts.T().Logf("Failed to delete test application during teardown: %v", err)
		}
	}

	// Delete test flows
	for _, flowID := range ts.config.CreatedFlowIDs {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete test flow during teardown: %v", err)
		}
	}

	// Delete test user type
	if ts.entityTypeID != "" {
		if err := testutils.DeleteUserType(ts.entityTypeID); err != nil {
			ts.T().Logf("Failed to delete test user type during teardown: %v", err)
		}
	}

	// Delete test organization unit
	if ts.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.ouID); err != nil {
			ts.T().Logf("Failed to delete test organization unit during teardown: %v", err)
		}
	}
}

func (ts *HTTPRequestExecutorTestSuite) SetupTest() {
	// Clear captured requests before each test
	if ts.mockNotificationServer != nil {
		ts.mockNotificationServer.ClearRequests()
	}
}

func (ts *HTTPRequestExecutorTestSuite) TestHTTPRequestAuthFlow_Success() {
	step1, err := common.InitiateAuthenticationFlow(ts.testAppID, false, map[string]string{
		"username": "httprequestuser",
		"password": "SecurePass123!",
	}, "")

	ts.NoError(err, "Authentication flow should complete without error")
	ts.NotNil(step1, "Flow response should not be nil")
	ts.Equal("COMPLETE", step1.FlowStatus, "Flow status should be COMPLETE")
	ts.Require().NotEmpty(step1.Assertion, "JWT assertion should be returned")
	ts.Require().Nil(step1.Error, "Error should be nil")

	time.Sleep(200 * time.Millisecond)

	requests := ts.mockNotificationServer.GetCapturedRequests()
	ts.NotEmpty(requests, "At least one HTTP request should be captured")

	var notificationRequest *testutils.HTTPRequest
	for _, req := range requests {
		if req.Path == "/api/notifications" {
			notificationRequest = &req
			break
		}
	}

	ts.NotNil(notificationRequest, "Notification request should be sent")
	ts.Equal("POST", notificationRequest.Method, "Request method should be POST")
	ts.NotNil(notificationRequest.Body, "Request body should not be nil")
	ts.NotEmpty(notificationRequest.Headers["Content-Type"], "Content-Type header should be present")
	ts.Contains(notificationRequest.Headers["Content-Type"], "application/json",
		"Content-Type should be application/json")

	ts.Equal("httprequestuser", notificationRequest.Body["username"], "Username should match")
	ts.Equal("user_authenticated", notificationRequest.Body["event"], "Event should be user_authenticated")
	ts.NotEmpty(notificationRequest.Body["userId"], "User ID should be present in payload")
	ts.Equal(ts.config.CreatedUserIDs[0], notificationRequest.Body["userId"],
		"User ID should match the authenticated user")
	ts.Equal("{{ctx(unknownPlaceholder)}}", notificationRequest.Body["unknownField"],
		"Unknown field should retain the placeholder value")
}

func (ts *HTTPRequestExecutorTestSuite) TestHTTPRequestAuthFlow_WithFailOnErrorFalse() {
	// Create flow that continues on error
	httpRequestExecutorContinueWithErrorFlow.OUID = ts.ouID
	flowID, err := testutils.CreateFlow(httpRequestExecutorContinueWithErrorFlow)
	ts.Require().NoError(err, "Failed to create continue-on-error flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	// Update application to use the new flow
	err = common.UpdateAppConfig(ts.testAppID, flowID, "")
	ts.NoError(err, "App config update should succeed")

	defer func() {
		common.UpdateAppConfig(ts.testAppID, ts.testFlowID, "")
	}()

	step1, err := common.InitiateAuthenticationFlow(ts.testAppID, false, map[string]string{
		"username": "httprequestuser",
		"password": "SecurePass123!",
	}, "")

	ts.NoError(err, "Authentication flow should complete without error")
	ts.NotNil(step1, "Flow response should not be nil")
	ts.Equal("COMPLETE", step1.FlowStatus, "Flow status should be COMPLETE")
	ts.NotEmpty(step1.Assertion, "JWT assertion should be returned")
	ts.Nil(step1.Error, "Error should be nil")
}

func (ts *HTTPRequestExecutorTestSuite) TestHTTPRequestAuthFlow_WithFailOnErrorTrue() {
	// Create flow that fails on error
	httpRequestExecutorFailOnErrorFlow.OUID = ts.ouID
	flowID, err := testutils.CreateFlow(httpRequestExecutorFailOnErrorFlow)
	ts.Require().NoError(err, "Failed to create fail-on-error flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	// Update application to use the new flow
	err = common.UpdateAppConfig(ts.testAppID, flowID, "")
	ts.NoError(err, "App config update should succeed")

	defer func() {
		common.UpdateAppConfig(ts.testAppID, ts.testFlowID, "")
	}()

	_, err = common.InitiateAuthFlowWithError(ts.testAppID, map[string]string{
		"username": "httprequestuser",
		"password": "SecurePass123!",
	})

	ts.Require().Error(err, "HTTP request failure should cause authentication flow to fail")
}

// A redirect is not followed, since it could resend the step's headers to another host: with
// failOnError it fails the flow, and the redirect target is never called.
func (ts *HTTPRequestExecutorTestSuite) TestHTTPRequestAuthFlow_RedirectFailsWithFailOnErrorTrue() {
	httpRequestExecutorRedirectFlow.OUID = ts.ouID
	flowID, err := testutils.CreateFlow(httpRequestExecutorRedirectFlow)
	ts.Require().NoError(err, "Failed to create redirect flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	err = common.UpdateAppConfig(ts.testAppID, flowID, "")
	ts.NoError(err, "App config update should succeed")

	defer func() {
		common.UpdateAppConfig(ts.testAppID, ts.testFlowID, "")
	}()

	_, err = common.InitiateAuthFlowWithError(ts.testAppID, map[string]string{
		"username": "httprequestuser",
		"password": "SecurePass123!",
	})

	ts.Require().Error(err, "A redirect should fail the flow when failOnError is true")
	ts.NotNil(ts.mockNotificationServer.GetRequestByPath("/api/redirect"), "The endpoint should be called")
	ts.Nil(ts.mockNotificationServer.GetRequestByPath("/api/notifications"), "The redirect should not be followed")
}

func (ts *HTTPRequestExecutorTestSuite) TestHTTPRequestAuthFlow_RequestPlaceholders() {
	// Create the flow that uses {{request(...)}} placeholders and point the app at it.
	httpRequestExecutorRequestPlaceholderFlow.OUID = ts.ouID
	flowID, err := testutils.CreateFlow(httpRequestExecutorRequestPlaceholderFlow)
	ts.Require().NoError(err, "Failed to create request-placeholder flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	err = common.UpdateAppConfig(ts.testAppID, flowID, "")
	ts.NoError(err, "App config update should succeed")

	defer func() {
		common.UpdateAppConfig(ts.testAppID, ts.testFlowID, "")
	}()

	step1, err := common.InitiateAuthenticationFlow(ts.testAppID, false, map[string]string{
		"username": "httprequestuser",
		"password": "SecurePass123!",
	}, "")

	ts.NoError(err, "Authentication flow should complete without error")
	ts.Require().NotNil(step1, "Flow response should not be nil")
	ts.Equal("COMPLETE", step1.FlowStatus, "Flow status should be COMPLETE")
	ts.Require().Nil(step1.Error, "Error should be nil")

	time.Sleep(200 * time.Millisecond)

	requests := ts.mockNotificationServer.GetCapturedRequests()
	ts.Require().NotEmpty(requests, "At least one HTTP request should be captured")

	var notificationRequest *testutils.HTTPRequest
	for i := range requests {
		if requests[i].Path == "/api/notifications" {
			notificationRequest = &requests[i]
			break
		}
	}
	ts.Require().NotNil(notificationRequest, "Notification request should be sent")
	ts.Require().NotNil(notificationRequest.Body, "Request body should not be nil")

	// Current-source header selectors resolve from the current /flow/execute request, which always
	// carries Accept and Content-Type headers.
	ts.Equal("application/json", notificationRequest.Body["flowAccept"],
		"{{request(current.header.Accept)}} should resolve from the current request headers")
	ts.Equal("application/json", notificationRequest.Body["flowContentType"],
		"{{request(current.header.Content-Type)}} should resolve from the current request headers")

	// This app-native flow captures no init request, so explicit init-source selectors are kept as-is.
	// A sourceless selector defaults to current, so it resolves from the current request.
	ts.Equal("{{request(init.header.Content-Type)}}", notificationRequest.Body["initContentType"],
		"init-source selectors keep the placeholder when no init request is captured")
	ts.Equal("application/json", notificationRequest.Body["noSourceAccept"],
		"a sourceless selector defaults to current and resolves from the current request")

	// Unresolvable selectors are kept verbatim so downstream systems can detect them.
	ts.Equal("{{request(current.header.X-Absent-Header)}}", notificationRequest.Body["flowAbsentHeader"],
		"an absent header keeps the placeholder")
	ts.Equal("{{request(current.query.missingparam)}}", notificationRequest.Body["flowMissingQuery"],
		"an absent query parameter keeps the placeholder")
	ts.Equal("{{request(current.header)}}", notificationRequest.Body["flowNoName"],
		"a selector with no name keeps the placeholder")
	ts.Equal("{{request(current.header.)}}", notificationRequest.Body["flowEmptyName"],
		"a selector with an empty name keeps the placeholder")
	ts.Equal("{{request(current.wrongtype.x)}}", notificationRequest.Body["invalidType"],
		"a selector with an invalid type keeps the placeholder")
	ts.Equal("{{request(malformedselector)}}", notificationRequest.Body["malformed"],
		"a malformed selector keeps the placeholder")

	// {{ctx(...)}} placeholders still resolve alongside {{request(...)}} placeholders.
	ts.Equal(ts.config.CreatedUserIDs[0], notificationRequest.Body["userId"],
		"ctx placeholders should still resolve")
}
