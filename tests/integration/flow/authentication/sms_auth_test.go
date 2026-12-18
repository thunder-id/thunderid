// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var (
	smsAuthFlowWithMobile = testutils.Flow{
		Name:     "SMS Auth Flow with Mobile Test",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_sms_test",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "prompt_mobile",
			},
			{
				"id":   "prompt_mobile",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_001",
								"identifier": "mobile_number",
								"type":       "PHONE_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_001",
							"nextNode": "generate_otp",
						},
					},
				},
			},
			{
				"id":   "generate_otp",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"otpLength": 8,
				},
				"executor": map[string]interface{}{
					"name": "OTPExecutor",
					"mode": "generate",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_mobile",
							"identifier": "mobile_number",
							"type":       "PHONE_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess": "sms_send",
			},
			{
				"id":   "sms_send",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"senderId":    "placeholder-sender-id",
					"smsTemplate": "otp",
				},
				"executor": map[string]interface{}{
					"name": "SMSExecutor",
				},
				"onSuccess": "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_002",
								"identifier": "otp",
								"type":       "OTP_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_002",
							"nextNode": "verify_otp",
						},
					},
				},
			},
			{
				"id":   "verify_otp",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "OTPExecutor",
					"mode": "verify",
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

	smsAuthFlowWithUsername = testutils.Flow{
		Name:     "SMS Auth Flow with Username Test",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_sms_test_with_username",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "mobile_prompt_username",
			},
			{
				"id":   "mobile_prompt_username",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_001",
								"identifier": "username",
								"type":       "TEXT_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_001",
							"nextNode": "generate_otp",
						},
					},
				},
			},
			{
				"id":   "generate_otp",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "OTPExecutor",
					"mode": "generate",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_username",
							"identifier": "username",
							"type":       "TEXT_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess": "sms_send",
			},
			{
				"id":   "sms_send",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"senderId":    "placeholder-sender-id",
					"smsTemplate": "otp",
				},
				"executor": map[string]interface{}{
					"name": "SMSExecutor",
				},
				"onSuccess": "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_002",
								"identifier": "otp",
								"type":       "OTP_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_002",
							"nextNode": "verify_otp",
						},
					},
				},
			},
			{
				"id":   "verify_otp",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "OTPExecutor",
					"mode": "verify",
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
)

var (
	smsAuthTestApp = testutils.Application{
		Name:                      "SMS Auth Flow Test Application",
		Description:               "Application for testing SMS authentication flows",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "sms_auth_flow_test_client",
		ClientSecret:              "sms_auth_flow_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"sms_auth_user"},
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{"userTypeHandle", "ouId", "ouName", "ouHandle"},
		},
	}

	smsAuthEntityType = testutils.UserType{
		Handle:      "sms_auth_user",
		DisplayName: "Sms Auth User",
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
			"mobile_number": map[string]interface{}{
				"type": "string",
			},
		},
	}

	testUserWithMobile = testutils.User{
		Type: smsAuthEntityType.Handle,
		Attributes: json.RawMessage(`{
			"username": "smsuser",
			"password": "testpassword",
			"email": "smsuser@example.com",
			"given_name": "SMS",
			"family_name": "User",
			"mobile_number": "+1234567890"
		}`),
	}
)

var (
	smsAuthTestAppID      string
	smsAuthEntityTypeID   string
	smsAuthTestSenderID   string
	smsAuthFlowMobileID   string
	smsAuthFlowUsernameID string
	smsAuthTestOU         = testutils.OrganizationUnit{
		Handle:      "sms-auth-flow-test-ou",
		Name:        "SMS Auth Flow Test OU",
		Description: "Organization unit for SMS authentication flow tests",
	}
)

type SMSAuthFlowTestSuite struct {
	suite.Suite
	config     *common.TestSuiteConfig
	mockServer *testutils.MockNotificationServer
}

func TestSMSAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(SMSAuthFlowTestSuite))
}

func (ts *SMSAuthFlowTestSuite) SetupSuite() {
	// Initialize config
	ts.config = &common.TestSuiteConfig{}

	// Create test organization unit for SMS auth tests
	ouID, err := testutils.CreateOrganizationUnit(smsAuthTestOU)
	if err != nil {
		ts.T().Fatalf("Failed to create test organization unit during setup: %v", err)
	}
	smsAuthTestOU.ID = ouID

	// Create test user type within the OU
	smsAuthEntityType.OUID = ouID
	schemaID, err := testutils.CreateUserType(smsAuthEntityType)
	if err != nil {
		ts.T().Fatalf("Failed to create test user type during setup: %v", err)
	}
	smsAuthEntityTypeID = schemaID

	// Create mock notification server
	ts.mockServer, err = testutils.NewMockNotificationServer()
	if err != nil {
		ts.T().Fatalf("Failed to create mock notification server: %v", err)
	}
	ts.T().Log("Mock notification server started successfully")

	// Create test user with mobile number using the created OU
	testUserWithMobile := testUserWithMobile
	testUserWithMobile.OUID = smsAuthTestOU.ID
	userIDs, err := testutils.CreateMultipleUsers(testUserWithMobile)
	if err != nil {
		ts.T().Fatalf("Failed to create test user during setup: %v", err)
	}
	ts.config.CreatedUserIDs = userIDs
	ts.T().Logf("Test user created with ID: %s", ts.config.CreatedUserIDs[0])

	// Create notification sender
	customSender := testutils.NotificationSender{
		Name:        "SMS Auth Test Sender",
		Description: "Sender for SMS authentication flow testing",
		Provider:    "custom",
		Properties: []testutils.SenderProperty{
			{
				Name:     "url",
				Value:    ts.mockServer.GetSendSMSURL(),
				IsSecret: false,
			},
			{
				Name:     "http_method",
				Value:    "POST",
				IsSecret: false,
			},
			{
				Name:     "content_type",
				Value:    "JSON",
				IsSecret: false,
			},
		},
	}

	senderID, err := testutils.CreateNotificationSender(customSender)
	ts.Require().NoError(err, "Failed to create notification sender")
	smsAuthTestSenderID = senderID
	ts.config.CreatedSenderIDs = append(ts.config.CreatedSenderIDs, senderID)

	// Update flow definitions with created sender ID
	nodesSendSMS := smsAuthFlowWithMobile.Nodes.([]map[string]interface{})
	nodesSendSMS[3]["properties"].(map[string]interface{})["senderId"] = senderID // sms_send node
	smsAuthFlowWithMobile.Nodes = nodesSendSMS

	nodesUNSendSMS := smsAuthFlowWithUsername.Nodes.([]map[string]interface{})
	nodesUNSendSMS[3]["properties"].(map[string]interface{})["senderId"] = senderID // sms_send node
	smsAuthFlowWithUsername.Nodes = nodesUNSendSMS

	// Create flows
	flowMobileID, err := testutils.CreateFlow(smsAuthFlowWithMobile)
	ts.Require().NoError(err, "Failed to create SMS auth flow with mobile")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowMobileID)
	smsAuthFlowMobileID = flowMobileID
	smsAuthTestApp.AuthFlowID = flowMobileID

	flowUsernameID, err := testutils.CreateFlow(smsAuthFlowWithUsername)
	ts.Require().NoError(err, "Failed to create SMS auth flow with username")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowUsernameID)
	smsAuthFlowUsernameID = flowUsernameID

	// Create test application
	smsAuthTestApp.AuthFlowID = flowMobileID
	smsAuthTestApp.OUID = smsAuthTestOU.ID
	appID, err := testutils.CreateApplication(smsAuthTestApp)
	if err != nil {
		ts.T().Fatalf("Failed to create test application during setup: %v", err)
	}
	smsAuthTestAppID = appID
}

func (ts *SMSAuthFlowTestSuite) TearDownSuite() {
	// Delete test users
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to cleanup users during teardown: %v", err)
	}

	// Stop mock server
	if ts.mockServer != nil {
		err := ts.mockServer.Stop()
		if err != nil {
			ts.T().Logf("Failed to stop mock notification server during teardown: %v", err)
		}
	}

	// Delete test application
	if smsAuthTestAppID != "" {
		if err := testutils.DeleteApplication(smsAuthTestAppID); err != nil {
			ts.T().Logf("Failed to delete test application during teardown: %v", err)
		}
	}

	// Delete test flows
	for _, flowID := range ts.config.CreatedFlowIDs {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete test flow during teardown: %v", err)
		}
	}

	// Delete notification senders
	for _, senderID := range ts.config.CreatedSenderIDs {
		if err := testutils.DeleteNotificationSender(senderID); err != nil {
			ts.T().Logf("Failed to delete notification sender during teardown: %v", err)
		}
	}

	// Delete test user type
	if smsAuthEntityTypeID != "" {
		if err := testutils.DeleteUserType(smsAuthEntityTypeID); err != nil {
			ts.T().Logf("Failed to delete test user type during teardown: %v", err)
		}
	}

	// Delete test organization unit
	if smsAuthTestOU.ID != "" {
		if err := testutils.DeleteOrganizationUnit(smsAuthTestOU.ID); err != nil {
			ts.T().Logf("Failed to delete test organization unit during teardown: %v", err)
		}
	}
}

func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowWithMobileNumber() {
	// Step 1: Initialize the flow by calling the flow execution API
	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", flowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	// Validate that mobile number input is required
	ts.Require().NotEmpty(flowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(flowStep.Data.Inputs, "Flow should require inputs")

	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "mobile_number"),
		"Mobile number input should be required")

	// Clear any previous messages
	ts.mockServer.ClearMessages()

	// Step 2: Continue the flow with mobile number
	userAttrs, err := testutils.GetUserAttributes(testUserWithMobile)
	ts.Require().NoError(err, "Failed to get user attributes")

	inputs := map[string]string{
		"mobile_number": userAttrs["mobile_number"].(string),
	}

	otpFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with mobile number: %v", err)
	}

	// Verify OTP input is now required
	ts.Require().Equal("INCOMPLETE", otpFlowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", otpFlowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(otpFlowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(otpFlowStep.Data.Inputs, "Flow should require inputs")

	ts.Require().True(common.HasInput(otpFlowStep.Data.Inputs, "otp"),
		"OTP input should be required")

	// The generate node is configured with an otpLength of 8, which the OTP step must report so
	// the client can render a matching number of input boxes.
	ts.Require().Equal("8", otpFlowStep.Data.AdditionalData["otpLength"],
		"OTP step should report the configured OTP length")

	// The generate node leaves otpUseNumericOnly at the numeric-only server default, so the OTP step
	// must report that the client should restrict input to digits.
	ts.Require().Equal("true", otpFlowStep.Data.AdditionalData["otpNumericOnly"],
		"OTP step should report the OTP character set")

	// Wait for SMS to be sent
	time.Sleep(500 * time.Millisecond)

	// Verify SMS was sent
	lastMessage := ts.mockServer.GetLastMessage()
	ts.Require().NotNil(lastMessage, "Last message should not be nil")
	ts.Require().NotEmpty(lastMessage.OTP, "OTP should be extracted from message")
	ts.Require().Len(lastMessage.OTP, 8, "Generated OTP should match the configured length")

	// Step 3: Complete authentication with OTP
	otpInputs := map[string]string{
		"otp": lastMessage.OTP,
	}

	completeFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, otpInputs, "action_002",
		otpFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with OTP: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", completeFlowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(completeFlowStep.Assertion,
		"JWT assertion should be returned after successful authentication")
	ts.Require().Nil(completeFlowStep.Error, "Error should be nil for successful authentication")

	// Validate JWT assertion fields using common utility
	jwtClaims, err := testutils.ValidateJWTAssertionFields(
		completeFlowStep.Assertion,
		smsAuthTestAppID,
		smsAuthEntityType.Handle,
		smsAuthTestOU.ID,
		smsAuthTestOU.Name,
		smsAuthTestOU.Handle,
	)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")
}

func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowWithUsername() {
	// Update app to use SMS flow with username
	err := common.UpdateAppConfig(smsAuthTestAppID, smsAuthFlowUsernameID, "")
	if err != nil {
		ts.T().Fatalf("Failed to update app config for SMS flow with username: %v", err)
	}
	defer func() {
		// Restore to mobile flow for other tests
		_ = common.UpdateAppConfig(smsAuthTestAppID, smsAuthFlowMobileID, "")
	}()

	// Step 1: Initialize the flow
	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", flowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	// Validate that username input is required
	ts.Require().NotEmpty(flowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(flowStep.Data.Inputs, "Flow should require inputs")

	var hasUsername bool
	for _, input := range flowStep.Data.Inputs {
		if input.Identifier == "username" {
			hasUsername = true
		}
	}
	ts.Require().True(hasUsername, "Username input should be required")

	// Clear any previous messages
	ts.mockServer.ClearMessages()

	// Step 2: Continue the flow with username
	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUserWithMobile.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"username": userAttrs["username"].(string),
	}

	otpFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with username: %v", err)
	}

	// Verify OTP input is now required
	ts.Require().Equal("INCOMPLETE", otpFlowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", otpFlowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(otpFlowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(otpFlowStep.Data.Inputs, "Flow should require inputs")

	var hasOTP bool
	for _, input := range otpFlowStep.Data.Inputs {
		if input.Identifier == "otp" {
			hasOTP = true
		}
	}
	ts.Require().True(hasOTP, "OTP input should be required")

	// Wait for SMS to be sent
	time.Sleep(500 * time.Millisecond)

	// Verify SMS was sent
	lastMessage := ts.mockServer.GetLastMessage()
	ts.Require().NotNil(lastMessage, "Last message should not be nil")
	ts.Require().NotEmpty(lastMessage.OTP, "OTP should be extracted from message")

	// Step 3: Complete authentication with OTP
	otpInputs := map[string]string{
		"otp": lastMessage.OTP,
	}

	completeFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, otpInputs, "action_002",
		otpFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with OTP: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", completeFlowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(completeFlowStep.Assertion,
		"JWT assertion should be returned after successful authentication")
	ts.Require().Nil(completeFlowStep.Error, "Error should be nil for successful authentication")

	// Validate JWT assertion fields using common utility
	jwtClaims, err := testutils.ValidateJWTAssertionFields(
		completeFlowStep.Assertion,
		smsAuthTestAppID,
		smsAuthEntityType.Handle,
		smsAuthTestOU.ID,
		smsAuthTestOU.Name,
		smsAuthTestOU.Handle,
	)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")
}

func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowWithUsername_UserWithoutMobile() {
	err := common.UpdateAppConfig(smsAuthTestAppID, smsAuthFlowUsernameID, "")
	ts.Require().NoError(err, "Failed to update app config for SMS flow with username")
	defer func() {
		_ = common.UpdateAppConfig(smsAuthTestAppID, smsAuthFlowMobileID, "")
	}()

	username := common.GenerateUniqueUsername("smsnomobile")
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: smsAuthTestOU.ID,
		Type: smsAuthEntityType.Handle,
		Attributes: json.RawMessage(`{
			"username": "` + username + `",
			"password": "testpassword"
		}`),
	})
	ts.Require().NoError(err, "Failed to create the user without a mobile number")
	defer func() {
		if err := testutils.CleanupUsers(userIDs); err != nil {
			ts.T().Logf("Failed to delete the user without a mobile number: %v", err)
		}
	}()

	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	ts.mockServer.ClearMessages()

	finalStep, err := common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"username": username, "mobile_number": "+94770000000"}, "action_001",
		flowStep.ChallengeToken)
	ts.Require().NoError(err, "The missing number should be reported in band, not as a failed request")
	ts.Require().NotEqual("COMPLETE", finalStep.FlowStatus, "The flow must not complete")
	ts.Require().Empty(finalStep.Assertion, "No assertion should be issued")
	ts.Require().Nil(ts.mockServer.GetLastMessage(), "No SMS should be sent")
}

// A failed SMS send ends the sign-in with a flow error: the provider answering with an error, or a
// sender ID that names no sender.
func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowSendFailure() {
	for name, tc := range map[string]struct {
		unknownSender bool
		wantCode      string
	}{
		"provider error": {wantCode: "FET-1147"},
		"unknown sender": {unknownSender: true, wantCode: "FET-1042"},
	} {
		ts.Run(name, func() {
			if tc.unknownSender {
				flow := buildOTPPropertiesFlow("Unknown SMS Sender", "auth_flow_sms_unknown_sender_test",
					map[string]interface{}{})
				for _, node := range flow.Nodes.([]map[string]interface{}) {
					if node["id"] == "sms_send" {
						node["properties"] = map[string]interface{}{
							"senderId": "019a0000-0000-7000-8000-0000000000ff", "smsTemplate": "otp"}
					}
				}
				ts.useFlow(flow)
			} else {
				ts.mockServer.SetResponseStatus(http.StatusInternalServerError)
				defer ts.mockServer.SetResponseStatus(0)
			}

			flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
			ts.Require().NoError(err, "Failed to initiate authentication flow")
			userAttrs, err := testutils.GetUserAttributes(testUserWithMobile)
			ts.Require().NoError(err, "Failed to get user attributes")

			finalStep, err := common.CompleteFlow(flowStep.ExecutionID,
				map[string]string{"mobile_number": userAttrs["mobile_number"].(string)}, "action_001",
				flowStep.ChallengeToken)
			ts.Require().NoError(err, "A failed SMS send must not fail the request")

			// The SMS node has no onFailure, so the flow ends with the send failure.
			ts.Require().Equal("ERROR", finalStep.FlowStatus)
			ts.Require().NotNil(finalStep.Error, "The flow must report the failed send")
			ts.Equal(tc.wantCode, finalStep.Error.Code)
			ts.Empty(finalStep.Assertion, "No assertion should be issued")
		})
	}
}

// After a failed send returns the flow to the mobile prompt, as the SMS OTP Sign-in template does, a
// retry with a different number sends the code to that number, not to the user found from the first.
func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowRetryWithAnotherNumberAfterSendFailure() {
	const secondNumber = "+1234567899"
	secondUser := testutils.User{
		Type: smsAuthEntityType.Handle,
		OUID: smsAuthTestOU.ID,
		Attributes: json.RawMessage(`{
			"username": "smsuser-second",
			"password": "testpassword",
			"email": "smsuser-second@example.com",
			"mobile_number": "` + secondNumber + `"
		}`),
	}
	secondUserID, err := testutils.CreateUser(secondUser)
	ts.Require().NoError(err, "Failed to create the second user")
	ts.T().Cleanup(func() {
		if err := testutils.DeleteUser(secondUserID); err != nil {
			ts.T().Errorf("Failed to delete the second user: %v", err)
		}
	})

	flow := buildOTPPropertiesFlow("SMS Retry Number", "auth_flow_sms_retry_number_test", map[string]interface{}{})
	for _, node := range flow.Nodes.([]map[string]interface{}) {
		if node["id"] == "sms_send" {
			node["onFailure"] = "prompt_mobile"
		}
	}
	ts.useFlow(flow)

	userAttrs, err := testutils.GetUserAttributes(testUserWithMobile)
	ts.Require().NoError(err, "Failed to get user attributes")
	firstNumber := userAttrs["mobile_number"].(string)

	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	ts.mockServer.SetResponseStatus(http.StatusInternalServerError)
	failedStep, err := common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"mobile_number": firstNumber}, "action_001", flowStep.ChallengeToken)
	ts.mockServer.SetResponseStatus(0)
	ts.Require().NoError(err, "A failed SMS send must not fail the request")
	ts.Require().Equal("INCOMPLETE", failedStep.FlowStatus, "A failed send should return to the mobile prompt")
	ts.Require().NotNil(failedStep.Error, "The failed send should be reported")
	ts.Require().True(common.HasInput(failedStep.Data.Inputs, "mobile_number"),
		"The flow should ask for the mobile number again")

	ts.mockServer.ClearMessages()
	otpStep, err := common.CompleteFlow(failedStep.ExecutionID,
		map[string]string{"mobile_number": secondNumber}, "action_001", failedStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the second number")
	ts.Require().Equal("INCOMPLETE", otpStep.FlowStatus, "The flow should ask for the code")
	ts.Require().Nil(otpStep.Error, "The send to the second number should succeed")

	var message *testutils.SMSMessage
	for i := 0; i < 20 && message == nil; i++ {
		message = ts.mockServer.GetLastMessage()
		if message == nil {
			time.Sleep(100 * time.Millisecond)
		}
	}
	ts.Require().NotNil(message, "An SMS should have been sent")
	ts.True(strings.Contains(message.Message, secondNumber), "The code should go to the second number: %s",
		message.Message)
	ts.False(strings.Contains(message.Message, firstNumber), "The code must not go to the first number: %s",
		message.Message)

	completeStep, err := common.CompleteFlow(otpStep.ExecutionID, map[string]string{"otp": message.OTP},
		"action_002", otpStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the code")
	ts.Equal("COMPLETE", completeStep.FlowStatus, "The second number's code should sign the user in")
	ts.NotEmpty(completeStep.Assertion, "An assertion should be issued")
}

func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowInvalidOTP() {
	// Step 1: Initialize the flow and provide mobile number
	var userAttrs map[string]interface{}
	err := json.Unmarshal(testUserWithMobile.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"mobile_number": userAttrs["mobile_number"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	// Clear any previous messages
	ts.mockServer.ClearMessages()

	// Continue flow to trigger OTP sending
	otpFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with mobile number: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", otpFlowStep.FlowStatus, "Expected flow status to be INCOMPLETE")

	// Wait for SMS to be sent
	time.Sleep(500 * time.Millisecond)

	// Step 2: Try with invalid OTP
	invalidOTPInputs := map[string]string{
		"otp": "000000", // Invalid OTP
	}

	completeFlowStep, err := common.CompleteFlow(otpFlowStep.ExecutionID, invalidOTPInputs, "action_002",
		otpFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with invalid OTP: %v", err)
	}

	// Verify authentication failure returns INCOMPLETE (retryable)
	ts.Require().Equal("INCOMPLETE", completeFlowStep.FlowStatus,
		"Expected flow status to be INCOMPLETE for invalid OTP")
	ts.Require().Equal("VIEW", completeFlowStep.Type, "Expected type to be VIEW for prompt re-display")
	ts.Require().Empty(completeFlowStep.Assertion, "No JWT assertion should be returned for failed authentication")
	ts.Require().NotNil(completeFlowStep.Error, "Error should be provided for invalid OTP")

	// Verify OTP input is re-prompted
	ts.Require().NotEmpty(completeFlowStep.Data, "Flow data should not be empty after re-prompt")
	ts.Require().True(common.HasInput(completeFlowStep.Data.Inputs, "otp"),
		"OTP input should be re-prompted after invalid OTP")
}

func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowRetryAfterInvalidOTP() {
	// Step 1: Initialize the flow and provide mobile number
	var userAttrs map[string]interface{}
	err := json.Unmarshal(testUserWithMobile.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"mobile_number": userAttrs["mobile_number"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}
	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	// Clear any previous messages
	ts.mockServer.ClearMessages()

	// Step 2: Continue flow to trigger OTP sending
	otpFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with mobile number: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", otpFlowStep.FlowStatus, "Expected flow status to be INCOMPLETE after OTP send")
	ts.Require().NotEmpty(otpFlowStep.ExecutionID, "Execution ID should not be empty")

	// Wait for SMS to be sent
	time.Sleep(500 * time.Millisecond)

	// Capture the valid OTP before submitting an invalid one
	lastMessage := ts.mockServer.GetLastMessage()
	ts.Require().NotNil(lastMessage, "SMS should have been sent")
	ts.Require().NotEmpty(lastMessage.OTP, "OTP should be available from mock server")
	validOTP := lastMessage.OTP

	// Step 3: Submit invalid OTP
	invalidOTPInputs := map[string]string{
		"otp": "000000", // Invalid OTP
	}

	retryFlowStep, err := common.CompleteFlow(otpFlowStep.ExecutionID, invalidOTPInputs, "action_002",
		otpFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with invalid OTP: %v", err)
	}

	// Verify we get INCOMPLETE (retryable) not ERROR
	ts.Require().Equal("INCOMPLETE", retryFlowStep.FlowStatus, "Expected INCOMPLETE after invalid OTP")
	ts.Require().NotNil(retryFlowStep.Error, "Error should be present for invalid OTP")

	// Verify OTP input is re-prompted
	ts.Require().NotEmpty(retryFlowStep.Data, "Flow data should not be empty after re-prompt")
	ts.Require().True(common.HasInput(retryFlowStep.Data.Inputs, "otp"),
		"OTP input should be re-prompted for retry")

	// Step 4: Retry with the valid OTP
	validOTPInputs := map[string]string{
		"otp": validOTP,
	}

	successFlowStep, err := common.CompleteFlow(otpFlowStep.ExecutionID, validOTPInputs, "action_002",
		retryFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow after retry with valid OTP: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", successFlowStep.FlowStatus,
		"Expected COMPLETE after retry with valid OTP")
	ts.Require().NotEmpty(successFlowStep.Assertion, "JWT assertion should be returned on successful retry")
	ts.Require().Nil(successFlowStep.Error, "No error on success")
}

// buildOTPPropertiesFlow builds a mobile-number based OTP flow whose generate node carries the given
// properties, so the OTP configuration options can be exercised one at a time.
func buildOTPPropertiesFlow(name, handle string, otpProperties map[string]interface{}) testutils.Flow {
	return testutils.Flow{
		Name:     name,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_mobile"},
			{
				"id":   "prompt_mobile",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_001", "identifier": "mobile_number", "type": "PHONE_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_001", "nextNode": "generate_otp"},
					},
				},
			},
			{
				"id":         "generate_otp",
				"type":       "TASK_EXECUTION",
				"properties": otpProperties,
				"executor": map[string]interface{}{
					"name": "OTPExecutor",
					"mode": "generate",
					"inputs": []map[string]interface{}{
						{"ref": "input_mobile", "identifier": "mobile_number", "type": "PHONE_INPUT", "required": true},
					},
				},
				"onSuccess": "sms_send",
			},
			{
				"id":         "sms_send",
				"type":       "TASK_EXECUTION",
				"properties": map[string]interface{}{"senderId": smsAuthTestSenderID, "smsTemplate": "otp"},
				"executor":   map[string]interface{}{"name": "SMSExecutor"},
				"onSuccess":  "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_002", "identifier": "otp", "type": "OTP_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_002", "nextNode": "verify_otp"},
					},
				},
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

// useOTPPropertiesFlow creates a flow with the given OTP properties, points the test application at
// it, and restores the default mobile flow when the test ends. The restore matters because the suite
// shares one application and testify runs its tests in alphabetical order.
func (ts *SMSAuthFlowTestSuite) useOTPPropertiesFlow(
	handle string, otpProperties map[string]interface{},
) {
	ts.useFlow(buildOTPPropertiesFlow("OTP Properties "+handle, handle, otpProperties))
}

// useFlow creates the flow, points the test application at it, and restores the default mobile flow
// when the test ends.
func (ts *SMSAuthFlowTestSuite) useFlow(flow testutils.Flow) {
	handle := flow.Handle
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "Failed to create flow %s", handle)
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	ts.Require().NoError(common.UpdateAppConfig(smsAuthTestAppID, flowID, ""),
		"Failed to point the application at flow %s", handle)

	ts.T().Cleanup(func() {
		if err := common.UpdateAppConfig(smsAuthTestAppID, smsAuthFlowMobileID, ""); err != nil {
			ts.T().Errorf("Failed to restore the default mobile OTP flow, later tests would run against "+
				"the wrong flow: %v", err)
		}
	})
}

// sendOTPAndCaptureMessage drives the flow to the OTP prompt and returns that step along with the
// message the mock notification server received.
func (ts *SMSAuthFlowTestSuite) sendOTPAndCaptureMessage() (*common.FlowStep, *testutils.SMSMessage) {
	var userAttrs map[string]interface{}
	ts.Require().NoError(json.Unmarshal(testUserWithMobile.Attributes, &userAttrs),
		"Failed to unmarshal user attributes")

	ts.mockServer.ClearMessages()

	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	otpStep, err := common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"mobile_number": userAttrs["mobile_number"].(string)},
		"action_001", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the mobile number")
	ts.Require().Equal("INCOMPLETE", otpStep.FlowStatus, "Expected flow status to be INCOMPLETE")

	// GetLastMessage removes what it returns, so poll for the first arrival rather than sleeping a
	// fixed amount and hoping the send has landed.
	var message *testutils.SMSMessage
	for i := 0; i < 20 && message == nil; i++ {
		if received := ts.mockServer.GetLastMessage(); received != nil {
			message = received
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	ts.Require().NotNil(message, "An SMS should have been sent")
	ts.Require().NotEmpty(message.OTP, "An OTP should be present in the message")

	return otpStep, message
}

// TestSMSAuthFlowMaxAttemptsExceeded confirms the configured attempt limit ends the flow rather than
// re-prompting indefinitely.
func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowMaxAttemptsExceeded() {
	ts.useOTPPropertiesFlow("auth_flow_sms_max_attempts_test", map[string]interface{}{"maxAttempts": 2})

	otpStep, _ := ts.sendOTPAndCaptureMessage()

	// First wrong attempt, which should still be retryable.
	step, err := common.CompleteFlow(otpStep.ExecutionID, map[string]string{"otp": "000000"},
		"action_002", otpStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the first invalid OTP")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The first invalid OTP should be retryable")

	// Second wrong attempt reaches the configured limit.
	finalStep, err := common.CompleteFlow(otpStep.ExecutionID, map[string]string{"otp": "111111"},
		"action_002", step.ChallengeToken)
	ts.Require().NoError(err,
		"Exhausting the attempts should be reported in band, not as a failed request")
	ts.Require().NotEqual("COMPLETE", finalStep.FlowStatus,
		"Exceeding the attempt limit must not authenticate")
	ts.Require().NotNil(finalStep.Error, "Exceeding the attempt limit should report an error")
}

// TestSMSAuthFlowNumericOnlyOTP confirms the OTP character set and length options are applied to the
// generated code.
func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowNumericOnlyOTP() {
	ts.useOTPPropertiesFlow("auth_flow_sms_numeric_otp_test", map[string]interface{}{
		"otpLength":         6,
		"otpUseNumericOnly": true,
	})

	_, message := ts.sendOTPAndCaptureMessage()

	ts.Require().Len(message.OTP, 6, "The OTP should match the configured length")
	ts.Require().Regexp("^[0-9]{6}$", message.OTP,
		"A numeric-only OTP should contain digits alone, got %q", message.OTP)
}

// TestSMSAuthFlowOTPValidityBelowMinimumIgnored confirms a validity period outside the accepted
// range is ignored rather than applied. The OTP service only honours an override between 30 and 600
// seconds, so a 2 second setting leaves the default validity in place and the code stays usable.
//
// Expiry itself is not covered here: the shortest honoured validity is 30 seconds, and a test that
// waits that long does not belong in this suite.
func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowOTPValidityBelowMinimumIgnored() {
	ts.useOTPPropertiesFlow("auth_flow_sms_otp_short_validity_test", map[string]interface{}{
		"otpValidityPeriodSeconds": 2,
	})

	otpStep, message := ts.sendOTPAndCaptureMessage()

	// Comfortably past the requested validity, but well inside the default.
	time.Sleep(3 * time.Second)

	finalStep, err := common.CompleteFlow(otpStep.ExecutionID, map[string]string{"otp": message.OTP},
		"action_002", otpStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OTP")
	ts.Require().Equal("COMPLETE", finalStep.FlowStatus,
		"A validity period below the accepted minimum should be ignored, leaving the OTP usable")
	ts.Require().NotEmpty(finalStep.Assertion, "A JWT assertion should be returned")
}

// TestSMSAuthFlowNonIntegerOTPLength confirms a non-integer length is ignored rather than truncated,
// so the generated OTP falls back to the default length.
func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowNonIntegerOTPLength() {
	ts.useOTPPropertiesFlow("auth_flow_sms_float_otp_length_test", map[string]interface{}{
		"otpLength": 8.5,
	})

	_, message := ts.sendOTPAndCaptureMessage()

	ts.Require().Len(message.OTP, 6,
		"A non-integer OTP length should be ignored, leaving the server default length of 6")
}

func (ts *SMSAuthFlowTestSuite) TestSMSAuthFlowSingleRequestWithMobileNumber() {
	// Clear any previous messages
	ts.mockServer.ClearMessages()

	// Get user attributes
	var userAttrs map[string]interface{}
	err := json.Unmarshal(testUserWithMobile.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	// Step 1: Initialize the flow with mobile number - single action should auto-select
	inputs := map[string]string{
		"mobile_number": userAttrs["mobile_number"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(smsAuthTestAppID, false, inputs, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	// Should require OTP input now (single action was auto-selected)
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", flowStep.Type, "Expected flow type to be VIEW")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "otp"), "OTP input should be required")

	// Wait for SMS to be sent
	time.Sleep(500 * time.Millisecond)

	// Get the OTP from mock server
	lastMessage := ts.mockServer.GetLastMessage()
	ts.Require().NotNil(lastMessage, "SMS should have been sent")
	ts.Require().NotEmpty(lastMessage.OTP, "OTP should be available")

	// Step 2: Complete with OTP - single action should auto-select
	otpInputs := map[string]string{
		"otp": lastMessage.OTP,
	}

	completeFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, otpInputs, "", flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with OTP: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", completeFlowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(completeFlowStep.Assertion,
		"JWT assertion should be returned after successful authentication")
	ts.Require().Nil(completeFlowStep.Error, "Error should be nil for successful authentication")

	// Validate JWT assertion fields using common utility
	jwtClaims, err := testutils.ValidateJWTAssertionFields(
		completeFlowStep.Assertion,
		smsAuthTestAppID,
		smsAuthEntityType.Handle,
		smsAuthTestOU.ID,
		smsAuthTestOU.Name,
		smsAuthTestOU.Handle,
	)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")
}
