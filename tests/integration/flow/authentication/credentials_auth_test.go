// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var (
	testOU = testutils.OrganizationUnit{
		Handle:      "credentialsauth_flow_test_ou",
		Name:        "Test Organization Unit for CredentialsAuth Flow",
		Description: "Organization unit created for CredentialsAuth flow testing",
		Parent:      nil,
	}

	credentialsAuthTestFlow = testutils.Flow{
		Name:     "Credentials Auth Test Auth Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_credentials_auth_test",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "prompt_credentials",
			},
			{
				"id":   "prompt_credentials",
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
							{
								"ref":        "input_002",
								"identifier": "password",
								"type":       "PASSWORD_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_001",
							"nextNode": "credentials_auth",
						},
					},
				},
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_001",
							"identifier": "username",
							"type":       "TEXT_INPUT",
							"required":   true,
						},
						{
							"ref":        "input_002",
							"identifier": "password",
							"type":       "PASSWORD_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess":    "auth_assert",
				"onIncomplete": "prompt_credentials",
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

	credentialsAuthWithoutPromptFlow = testutils.Flow{
		Name:     "Basic Auth Without Prompt Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_credentials_auth_without_prompt",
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
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_001",
							"identifier": "username",
							"type":       "TEXT_INPUT",
							"required":   true,
						},
						{
							"ref":        "input_002",
							"identifier": "password",
							"type":       "PASSWORD_INPUT",
							"required":   true,
						},
					},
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

	testApp = testutils.Application{
		Name:                      "Flow Test Application",
		Description:               "Application for testing authentication flows",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "flow_test_client",
		ClientSecret:              "flow_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"credentials_auth_user"},
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{"userTypeHandle", "userTypeName", "ouId", "ouName", "ouHandle"},
		},
	}

	testUserType = testutils.UserType{
		Handle:      "credentials_auth_user",
		DisplayName: "Credentials Auth User",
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

	testUser = testutils.User{
		Type: testUserType.Handle,
		Attributes: json.RawMessage(`{
			"username": "testuser",
			"password": "testpassword",
			"email": "test@example.com",
			"given_name": "Test",
			"family_name": "User"
		}`),
	}
)

var (
	testAppID    string
	entityTypeID string
)

type CredentialsAuthFlowTestSuite struct {
	suite.Suite
	config *common.TestSuiteConfig
	ouID   string
}

func TestCredentialsAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(CredentialsAuthFlowTestSuite))
}

func (ts *CredentialsAuthFlowTestSuite) SetupSuite() {
	// Initialize config
	ts.config = &common.TestSuiteConfig{}

	// Create test organization unit
	ouID, err := testutils.CreateOrganizationUnit(testOU)
	ts.Require().NoError(err, "Failed to create test organization unit")
	ts.ouID = ouID

	// Create test user type
	testUserType.OUID = ts.ouID
	schemaID, err := testutils.CreateUserType(testUserType)
	if err != nil {
		ts.T().Fatalf("Failed to create test user type during setup: %v", err)
	}
	entityTypeID = schemaID

	// Create flows
	flowID, err := testutils.CreateFlow(credentialsAuthTestFlow)
	ts.Require().NoError(err, "Failed to create basic auth test flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)
	testApp.AuthFlowID = flowID

	withoutPromptFlow, err := testutils.CreateFlow(credentialsAuthWithoutPromptFlow)
	ts.Require().NoError(err, "Failed to create basic auth without prompt flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, withoutPromptFlow)

	// Create test application
	testApp.OUID = ts.ouID
	appID, err := testutils.CreateApplication(testApp)
	if err != nil {
		ts.T().Fatalf("Failed to create test application during setup: %v", err)
	}
	testAppID = appID

	// Create test user with the created OU
	testUser := testUser
	testUser.OUID = ts.ouID
	userIDs, err := testutils.CreateMultipleUsers(testUser)
	if err != nil {
		ts.T().Fatalf("Failed to create test user during setup: %v", err)
	}
	ts.config.CreatedUserIDs = userIDs
}

func (ts *CredentialsAuthFlowTestSuite) TearDownSuite() {
	// Delete all created users
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to cleanup users during teardown: %v", err)
	}

	// Delete test application
	if testAppID != "" {
		if err := testutils.DeleteApplication(testAppID); err != nil {
			ts.T().Logf("Failed to delete test application during teardown: %v", err)
		}
	}

	// Delete test flows
	for _, flowID := range ts.config.CreatedFlowIDs {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete test flow %s during teardown: %v", flowID, err)
		}
	}

	if entityTypeID != "" {
		if err := testutils.DeleteUserType(entityTypeID); err != nil {
			ts.T().Logf("Failed to delete test user type during teardown: %v", err)
		}
	}

	// Delete the test organization unit
	if ts.ouID != "" {
		err := testutils.DeleteOrganizationUnit(ts.ouID)
		if err != nil {
			ts.T().Logf("Failed to delete test organization unit during teardown: %v", err)
		}
	}

}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowSuccess() {
	// Update application
	err := common.UpdateAppConfig(testAppID, ts.config.CreatedFlowIDs[0], "")
	ts.NoError(err, "App config update should succeed")

	// Step 1: Initialize the flow by calling the flow execution API
	flowStep, err := common.InitiateAuthenticationFlow(testAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", flowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	// Validate that the required inputs are returned
	ts.Require().NotEmpty(flowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(flowStep.Data.Inputs, "Flow should require inputs")

	// Verify username and password are required inputs using utility function
	ts.Require().True(common.ValidateRequiredInputs(flowStep.Data.Inputs, []string{"username", "password"}),
		"Username and password inputs should be required")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "username"), "Username input should be present")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"), "Password input should be present")

	// Step 2: Continue the flow with valid credentials
	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUser.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"username": userAttrs["username"].(string),
		"password": userAttrs["password"].(string),
	}

	completeFlowStep, rawBody, err := common.CompleteFlowWithRawResponse(flowStep.ExecutionID, inputs,
		"action_001", flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", completeFlowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(completeFlowStep.Assertion,
		"JWT assertion should be returned after successful authentication")
	ts.Require().Nil(completeFlowStep.Error, "Error should be nil for successful authentication")

	var rawResponse map[string]json.RawMessage
	ts.Require().NoError(json.Unmarshal([]byte(rawBody), &rawResponse))
	ts.Require().NotContains(rawResponse, "data", "A completion without flow data should omit data")

	// Validate JWT assertion fields using common utility
	jwtClaims, err := testutils.ValidateJWTAssertionFields(
		completeFlowStep.Assertion,
		testAppID,
		testUserType.Handle,
		ts.ouID,
		testOU.Name,
		testOU.Handle,
	)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")
	ts.Require().Equal(testUserType.DisplayName, jwtClaims.UserTypeName,
		"userTypeName should carry the user type's display name")
	ts.Require().Empty(jwtClaims.UserType, "userType should NOT be present when not configured")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowSuccessWithSingleRequest() {
	// Update application
	err := common.UpdateAppConfig(testAppID, ts.config.CreatedFlowIDs[1], "")
	ts.NoError(err, "App config update should succeed")

	// Step 1: Initialize the flow by calling the flow execution API with user credentials
	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUser.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"username": userAttrs["username"].(string),
		"password": userAttrs["password"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(testAppID, false, inputs, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().Empty(flowStep.Data, "Flow should not require additional data after successful authentication")
	ts.Require().NotEmpty(flowStep.Assertion,
		"JWT assertion should be returned after successful authentication")
	ts.Require().Nil(flowStep.Error, "Error should be nil for successful authentication")

	// Validate JWT assertion fields using common utility
	jwtClaims, err := testutils.ValidateJWTAssertionFields(
		flowStep.Assertion,
		testAppID,
		testUserType.Handle,
		ts.ouID,
		testOU.Name,
		testOU.Handle,
	)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowWithTwoStepInput() {
	// Update application
	err := common.UpdateAppConfig(testAppID, ts.config.CreatedFlowIDs[0], "")
	ts.NoError(err, "App config update should succeed")

	// Step 1: Initialize the flow
	flowStep, err := common.InitiateAuthenticationFlow(testAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUser.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	// Step 2: Continue with missing password
	inputs := map[string]string{
		"username": userAttrs["username"].(string),
	}

	intermediateFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with missing credentials: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", intermediateFlowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", intermediateFlowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(intermediateFlowStep.ExecutionID, "Execution ID should not be empty")

	// Validate that the required inputs are returned
	ts.Require().NotEmpty(intermediateFlowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(intermediateFlowStep.Data.Inputs, "Flow should require inputs")

	// Verify password is required input using utility function
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"), "Password input should be required")

	// Step 3: Continue the flow with the password
	inputs = map[string]string{
		"password": userAttrs["password"].(string),
	}

	completeFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		intermediateFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", completeFlowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(completeFlowStep.Assertion,
		"JWT assertion should be returned after successful authentication")
	ts.Require().Nil(completeFlowStep.Error, "Error should be nil for successful authentication")

	// Validate JWT assertion fields using common utility
	jwtClaims, err := testutils.ValidateJWTAssertionFields(
		completeFlowStep.Assertion,
		testAppID,
		testUserType.Handle,
		ts.ouID,
		testOU.Name,
		testOU.Handle,
	)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowInvalidCredentials() {
	// Update application
	err := common.UpdateAppConfig(testAppID, ts.config.CreatedFlowIDs[0], "")
	ts.NoError(err, "App config update should succeed")

	// Step 1: Initialize the flow
	flowStep, err := common.InitiateAuthenticationFlow(testAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	// Step 2: Continue with invalid credentials
	inputs := map[string]string{
		"username": "invalid_user",
		"password": "wrong_password",
	}

	completeFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, inputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with invalid credentials: %v", err)
	}

	// Verify authentication failure returns INCOMPLETE
	ts.Require().Equal("INCOMPLETE", completeFlowStep.FlowStatus,
		"Expected flow status to be INCOMPLETE for invalid credentials")
	ts.Require().Equal("VIEW", completeFlowStep.Type, "Expected type to be VIEW for prompt re-display")
	ts.Require().Empty(completeFlowStep.Assertion, "No JWT assertion should be returned for failed authentication")
	ts.Require().NotNil(completeFlowStep.Error,
		"Error should be provided for invalid credentials")

	// Verify both inputs are re-prompted (cleared after failure)
	ts.Require().NotEmpty(completeFlowStep.Data, "Flow data should not be empty after re-prompt")
	ts.Require().NotEmpty(completeFlowStep.Data.Inputs, "Inputs should be re-prompted after failure")
	ts.Require().Len(completeFlowStep.Data.Inputs, 2, "Both username and password should be re-prompted")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowRetryAfterInvalidCredentials() {
	// Update application
	err := common.UpdateAppConfig(testAppID, ts.config.CreatedFlowIDs[0], "")
	ts.NoError(err, "App config update should succeed")

	// Step 1: Initialize the flow
	flowStep, err := common.InitiateAuthenticationFlow(testAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}
	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")

	// Step 2: Submit invalid credentials
	invalidInputs := map[string]string{
		"username": "invalid_user",
		"password": "wrong_password",
	}

	retryFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, invalidInputs, "action_001",
		flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow with invalid credentials: %v", err)
	}

	// Verify we get INCOMPLETE (retryable) not ERROR
	ts.Require().Equal("INCOMPLETE", retryFlowStep.FlowStatus, "Expected INCOMPLETE after invalid credentials")
	ts.Require().NotNil(retryFlowStep.Error, "Error should be present")

	// Step 3: Retry with valid credentials
	validInputs := map[string]string{
		"username": "testuser",
		"password": "testpassword",
	}

	successFlowStep, err := common.CompleteFlow(flowStep.ExecutionID, validInputs, "action_001",
		retryFlowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow after retry: %v", err)
	}

	// Verify successful authentication
	ts.Require().Equal("COMPLETE", successFlowStep.FlowStatus,
		"Expected COMPLETE after retry with valid credentials")
	ts.Require().NotEmpty(successFlowStep.Assertion, "JWT assertion should be returned on successful retry")
	ts.Require().Nil(successFlowStep.Error, "No error on success")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowInvalidAppID() {
	// Try to initialize the flow with an invalid app ID
	errorResp, err := common.InitiateAuthFlowWithError("invalid-app-id", nil)
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow with invalid app ID: %v", err)
	}

	// Verify the error response
	ts.Require().Equal("FES-1003", errorResp.Code, "Expected error code for invalid app ID")
	ts.Require().Equal("Invalid request", errorResp.Message.DefaultValue, "Expected error message for invalid request")
	ts.Require().Equal("Invalid app ID provided in the request", errorResp.Description.DefaultValue,
		"Expected error description for invalid app ID")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlowInvalidFlowID() {
	// Step 1: Initialize the flow by calling the flow execution API
	flowStep, err := common.InitiateAuthenticationFlow(testAppID, false, nil, "")
	if err != nil {
		ts.T().Fatalf("Failed to initiate authentication flow: %v", err)
	}

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().Equal("VIEW", flowStep.Type, "Expected flow type to be VIEW")
	ts.Require().NotEmpty(flowStep.ExecutionID, "Execution ID should not be empty")
	ts.Require().NotEmpty(flowStep.Data, "Flow data should not be empty")
	ts.Require().NotEmpty(flowStep.Data.Inputs, "Flow should require inputs")

	// Step 2: Attempt to complete a flow with an invalid flow ID
	inputs := map[string]string{
		"username": "someuser",
		"password": "somepassword",
	}

	errorResp, err := common.CompleteAuthFlowWithError("invalid-flow-id", inputs, flowStep.ChallengeToken)
	if err != nil {
		ts.T().Fatalf("Failed to complete authentication flow: %v", err)
	}

	// Verify the error response
	ts.Require().Equal("FES-1004", errorResp.Code, "Expected error code for invalid flow ID")
	ts.Require().Equal("Invalid request", errorResp.Message.DefaultValue, "Expected error message for invalid request")
	ts.Require().Equal("Invalid flow execution ID provided in the request", errorResp.Description.DefaultValue,
		"Expected error description for invalid flow ID")
}

// TestCredentialsAuthFlow_WithoutTokenConfig tests that userType and OU attributes are NOT included
// in JWT assertion when TokenConfig is not specified.
func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlow_WithoutTokenConfig() {
	// Create a new application without TokenConfig
	appWithoutTokenConfig := testutils.Application{
		Name:                      "Flow Test Application Without Token Config",
		OUID:                      ts.ouID,
		Description:               "Application for testing default behavior without token config",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "flow_test_client_no_token_config",
		ClientSecret:              "flow_test_secret_no_token_config",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"credentials_auth_user"},
		AuthFlowID:                ts.config.CreatedFlowIDs[0],
		// TokenConfig is nil - not specified
	}

	appID, err := testutils.CreateApplication(appWithoutTokenConfig)
	ts.Require().NoError(err, "Failed to create application without token config")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete test application: %v", err)
		}
	}()

	// Update application with flow
	err = common.UpdateAppConfig(appID, ts.config.CreatedFlowIDs[0], "")
	ts.Require().NoError(err, "App config update should succeed")

	// Execute authentication flow
	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUser.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"username": userAttrs["username"].(string),
		"password": userAttrs["password"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(appID, false, inputs, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(flowStep.Assertion, "JWT assertion should be returned")

	// Decode and validate JWT claims
	jwtClaims, err := testutils.DecodeJWT(flowStep.Assertion)
	ts.Require().NoError(err, "Failed to decode JWT assertion")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")

	// Verify standard claims are present
	ts.Require().Equal(appID, jwtClaims.Aud, "JWT aud should match app ID")
	ts.Require().NotEmpty(jwtClaims.Sub, "JWT subject should not be empty")

	// Verify userType and OU attributes are NOT present (since TokenConfig is not specified)
	ts.Require().Empty(jwtClaims.UserTypeHandle,
		"userTypeHandle should NOT be present when TokenConfig is not specified")
	ts.Require().Empty(jwtClaims.OUID, "ouId should NOT be present when TokenConfig is not specified")
	ts.Require().Empty(jwtClaims.OuName, "ouName should NOT be present when TokenConfig is not specified")
	ts.Require().Empty(jwtClaims.OuHandle, "ouHandle should NOT be present when TokenConfig is not specified")
}

// TestCredentialsAuthFlow_WithEmptyUserAttributes tests that userType and OU attributes are NOT included
// in JWT assertion when user_attributes is an empty array.
func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlow_WithEmptyUserAttributes() {
	// Create a new application with empty user_attributes
	appWithEmptyAttrs := testutils.Application{
		Name:                      "Flow Test Application With Empty User Attributes",
		OUID:                      ts.ouID,
		Description:               "Application for testing behavior with empty user_attributes",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "flow_test_client_empty_attrs",
		ClientSecret:              "flow_test_secret_empty_attrs",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"credentials_auth_user"},
		AuthFlowID:                ts.config.CreatedFlowIDs[0],
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{}, // Empty array
		},
	}

	appID, err := testutils.CreateApplication(appWithEmptyAttrs)
	ts.Require().NoError(err, "Failed to create application with empty user attributes")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete test application: %v", err)
		}
	}()

	// Update application with flow
	err = common.UpdateAppConfig(appID, ts.config.CreatedFlowIDs[0], "")
	ts.Require().NoError(err, "App config update should succeed")

	// Execute authentication flow
	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUser.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"username": userAttrs["username"].(string),
		"password": userAttrs["password"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(appID, false, inputs, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(flowStep.Assertion, "JWT assertion should be returned")

	// Decode and validate JWT claims
	jwtClaims, err := testutils.DecodeJWT(flowStep.Assertion)
	ts.Require().NoError(err, "Failed to decode JWT assertion")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")

	// Verify standard claims are present
	ts.Require().Equal(appID, jwtClaims.Aud, "JWT aud should match app ID")
	ts.Require().NotEmpty(jwtClaims.Sub, "JWT subject should not be empty")

	// Verify userType and OU attributes are NOT present (since user_attributes is empty)
	ts.Require().Empty(jwtClaims.UserTypeHandle,
		"userTypeHandle should NOT be present when user_attributes is empty")
	ts.Require().Empty(jwtClaims.OUID, "ouId should NOT be present when user_attributes is empty")
	ts.Require().Empty(jwtClaims.OuName, "ouName should NOT be present when user_attributes is empty")
	ts.Require().Empty(jwtClaims.OuHandle, "ouHandle should NOT be present when user_attributes is empty")
}

// TestCredentialsAuthFlow_LegacyUserTypeClaim tests that an app configured with the legacy userType
// attribute keeps receiving the user type's display name in the JWT assertion.
func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlow_LegacyUserTypeClaim() {
	appWithLegacyUserType := testutils.Application{
		Name:                      "Flow Test Application With Legacy User Type",
		OUID:                      ts.ouID,
		Description:               "Application for testing the legacy userType claim",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "flow_test_client_legacy_user_type",
		ClientSecret:              "flow_test_secret_legacy_user_type",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"credentials_auth_user"},
		AuthFlowID:                ts.config.CreatedFlowIDs[0],
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{"userType"},
		},
	}

	appID, err := testutils.CreateApplication(appWithLegacyUserType)
	ts.Require().NoError(err, "Failed to create application with legacy userType attribute")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete test application: %v", err)
		}
	}()

	err = common.UpdateAppConfig(appID, ts.config.CreatedFlowIDs[0], "")
	ts.Require().NoError(err, "App config update should succeed")

	var userAttrs map[string]interface{}
	err = json.Unmarshal(testUser.Attributes, &userAttrs)
	ts.Require().NoError(err, "Failed to unmarshal user attributes")

	inputs := map[string]string{
		"username": userAttrs["username"].(string),
		"password": userAttrs["password"].(string),
	}

	flowStep, err := common.InitiateAuthenticationFlow(appID, false, inputs, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().NotEmpty(flowStep.Assertion, "JWT assertion should be returned")

	jwtClaims, err := testutils.DecodeJWT(flowStep.Assertion)
	ts.Require().NoError(err, "Failed to decode JWT assertion")
	ts.Require().NotNil(jwtClaims, "JWT claims should not be nil")

	ts.Require().Equal(testUserType.DisplayName, jwtClaims.UserType,
		"userType should carry the user type's display name")
	ts.Require().Empty(jwtClaims.UserTypeHandle, "userTypeHandle should NOT be present when not configured")
	ts.Require().Empty(jwtClaims.UserTypeName, "userTypeName should NOT be present when not configured")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlow_UserOfUnlistedTypeRejected() {
	inputs := ts.createUserOfOtherType()

	flowStep, err := common.InitiateAuthenticationFlow(ts.createAppAllowing([]string{testUserType.Handle},
		"unlisted_type"), false, inputs, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	ts.Require().NotEqual("COMPLETE", flowStep.FlowStatus, "A user of an unlisted type must not sign in")
	ts.Require().Empty(flowStep.Assertion, "No assertion should be issued to a user of an unlisted type")
	ts.Require().NotNil(flowStep.Error, "The rejected sign-in should report an error")
	ts.Equal("FET-1006", flowStep.Error.Code, "The sign-in should fail on the subject, not on the credentials")
}

func (ts *CredentialsAuthFlowTestSuite) TestCredentialsAuthFlow_NoAllowedUserTypesAcceptsAnyType() {
	inputs := ts.createUserOfOtherType()

	flowStep, err := common.InitiateAuthenticationFlow(ts.createAppAllowing(nil, "any_type"), false, inputs, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "An application listing no user types accepts any user")
	ts.Require().NotEmpty(flowStep.Assertion, "JWT assertion should be returned")
}

// createUserOfOtherType creates a user of a second user type, removed after the test, and returns its
// sign-in inputs.
func (ts *CredentialsAuthFlowTestSuite) createUserOfOtherType() map[string]string {
	ts.T().Helper()
	typeID, err := testutils.CreateUserType(testutils.UserType{
		Handle:      "credentials_auth_other_user",
		DisplayName: "Credentials Auth Other User",
		OUID:        ts.ouID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
		},
	})
	ts.Require().NoError(err, "Failed to create the second user type")
	ts.T().Cleanup(func() { _ = testutils.DeleteUserType(typeID) })

	userID, err := testutils.CreateUser(testutils.User{
		Type:       "credentials_auth_other_user",
		OUID:       ts.ouID,
		Attributes: json.RawMessage(`{"username": "otheruser", "password": "otherpassword"}`),
	})
	ts.Require().NoError(err, "Failed to create the user of the second type")
	ts.T().Cleanup(func() { _ = testutils.DeleteUser(userID) })

	return map[string]string{"username": "otheruser", "password": "otherpassword"}
}

// createAppAllowing creates an application that signs users in without a prompt and allows the given user
// types, removed after the test, and returns its ID.
func (ts *CredentialsAuthFlowTestSuite) createAppAllowing(userTypes []string, suffix string) string {
	ts.T().Helper()
	appID, err := testutils.CreateApplication(testutils.Application{
		Name:             "Flow Test Application " + suffix,
		OUID:             ts.ouID,
		ClientID:         "flow_test_client_" + suffix,
		ClientSecret:     "flow_test_secret_" + suffix,
		RedirectURIs:     []string{"http://localhost:3000/callback"},
		AllowedUserTypes: userTypes,
		AuthFlowID:       ts.config.CreatedFlowIDs[1],
	})
	ts.Require().NoError(err, "Failed to create the application")
	ts.T().Cleanup(func() { _ = testutils.DeleteApplication(appID) })
	return appID
}
