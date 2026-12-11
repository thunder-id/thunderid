// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package recovery

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var (
	basicRecoveryOU = testutils.OrganizationUnit{
		Handle:      "basic-recovery-test-ou",
		Name:        "Basic Recovery Flow Test OU",
		Description: "Organization unit for basic (email-link) recovery flow testing",
	}

	basicRecoveryUserSchema = testutils.UserType{
		Handle:      "basic-recovery-user-type",
		DisplayName: "Basic Recovery User Type",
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
		},
		AllowSelfRegistration: false,
	}
)

// EmailLinkPasswordRecoveryTestSuite tests the email-link password recovery flow.
// Refer to the email-link recovery flow (handle: default-flow)
// in @backend/cmd/server/bootstrap/01-default-resources.yaml for the flow configuration.
type EmailLinkPasswordRecoveryTestSuite struct {
	suite.Suite
	config         *common.TestSuiteConfig
	mockSMTP       *testutils.MockSMTPServer
	userSchemaID   string
	testOUID       string
	testAppID      string
	recoveryFlowID string
	authFlowID     string
	testUserID     string
	testUsername   string
	testPassword   string
	senderID       string
}

func TestEmailLinkPasswordRecoveryTestSuite(t *testing.T) {
	suite.Run(t, new(EmailLinkPasswordRecoveryTestSuite))
}

func (ts *EmailLinkPasswordRecoveryTestSuite) SetupSuite() {
	ts.config = &common.TestSuiteConfig{}
	ts.testPassword = "OldPassword123!"
	ts.testUsername = common.GenerateUniqueUsername("recoveryuser")

	// Create OU
	ouID, err := testutils.CreateOrganizationUnit(basicRecoveryOU)
	ts.Require().NoError(err, "Failed to create test OU")
	ts.testOUID = ouID

	// Create user schema
	basicRecoveryUserSchema.OUID = ts.testOUID
	schemaID, err := testutils.CreateUserType(basicRecoveryUserSchema)
	ts.Require().NoError(err, "Failed to create user schema")
	ts.userSchemaID = schemaID

	// Create a test user with known credentials
	userID, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: ts.testOUID,
		Type: basicRecoveryUserSchema.Handle,
		Attributes: json.RawMessage(`{
			"username": "` + ts.testUsername + `",
			"password": "` + ts.testPassword + `",
			"email":    "` + ts.testUsername + `@example.com"
		}`),
	})
	ts.Require().NoError(err, "Failed to create test user")
	ts.testUserID = userID[0]

	// Start mock SMTP server
	ts.mockSMTP = testutils.NewMockSMTPServer(0)
	ts.Require().NoError(ts.mockSMTP.Start(), "Failed to start mock SMTP server")
	time.Sleep(100 * time.Millisecond)

	// Create an email provider pointed at the mock SMTP server. Providers live behind the
	// connections API, so the recovery flow's send node names this one by ID.
	senderID, err := testutils.CreateSMTPEmailProvider("Basic Recovery Test Provider",
		"localhost", ts.mockSMTP.GetPort(), "noreply@thunderid.test")
	ts.Require().NoError(err, "Failed to create the SMTP email provider")
	ts.senderID = senderID

	// Create the email-link recovery flow
	recoveryFlow := buildEmailLinkPasswordRecoveryFlow(senderID)
	recoveryFlow.OUID = ts.testOUID
	recoveryFlowID, err := testutils.CreateFlow(recoveryFlow)
	ts.Require().NoError(err, "Failed to create email-link password recovery flow")
	ts.recoveryFlowID = recoveryFlowID
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, recoveryFlowID)

	isolatedAuthFlow := testutils.IsolatedAuthFlow("basic-recovery-isolated-auth")
	isolatedAuthFlow.OUID = ts.testOUID
	authFlowID, err := testutils.CreateFlow(isolatedAuthFlow)
	ts.Require().NoError(err, "Failed to create isolated auth flow")
	ts.authFlowID = authFlowID
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, authFlowID)

	// Create test application with both auth and recovery flows enabled
	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      ts.testOUID,
		Name:                      "Basic Recovery Flow Test App",
		Description:               "Application for testing email-link recovery",
		IsRegistrationFlowEnabled: false,
		IsRecoveryFlowEnabled:     true,
		ClientID:                  "basic_recovery_test_client",
		ClientSecret:              "basic_recovery_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:                ts.authFlowID,
		RecoveryFlowID:            ts.recoveryFlowID,
	})
	ts.Require().NoError(err, "Failed to create test application")
	ts.testAppID = appID
}

func (ts *EmailLinkPasswordRecoveryTestSuite) TearDownSuite() {
	// Delete test application
	if ts.testAppID != "" {
		if err := testutils.DeleteApplication(ts.testAppID); err != nil {
			ts.T().Logf("teardown: failed to delete test app: %v", err)
		}
	}

	// Delete test user
	if ts.testUserID != "" {
		if err := testutils.CleanupUsers([]string{ts.testUserID}); err != nil {
			ts.T().Logf("teardown: failed to delete test user: %v", err)
		}
	}

	// Delete created flows
	for _, flowID := range ts.config.CreatedFlowIDs {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("teardown: failed to delete flow %s: %v", flowID, err)
		}
	}

	// Delete user schema
	if ts.userSchemaID != "" {
		if err := testutils.DeleteUserType(ts.userSchemaID); err != nil {
			ts.T().Logf("teardown: failed to delete user schema: %v", err)
		}
	}

	// Delete OU
	if ts.testOUID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.testOUID); err != nil {
			ts.T().Logf("teardown: failed to delete OU: %v", err)
		}
	}

	// Delete the email provider
	if ts.senderID != "" {
		if err := testutils.DeleteNotificationSender(ts.senderID); err != nil {
			ts.T().Logf("teardown: failed to delete email provider: %v", err)
		}
	}

	// Stop mock SMTP server
	if ts.mockSMTP != nil {
		if err := ts.mockSMTP.Stop(); err != nil {
			ts.T().Logf("teardown: failed to stop mock SMTP server: %v", err)
		}
	}
}

// TestBasicRecoveryFlow_Success tests the full happy-path email-link recovery flow.
// The flow: prompt_username → identify_user → generate_token → send_email →
//
//	email_sent_status → verify_token → prompt_new_password → set_credential → complete
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_Success() {
	ts.mockSMTP.ClearEmails()
	newPassword := "NewPassword456!"

	// Step 1: Initiate recovery flow — engine stops at prompt_username.
	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)
	ts.Require().Equal("VIEW", flowStep.Type)
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "username"),
		"Expected username input at prompt_username")

	// Step 2: Submit username — engine runs identify_user, generate_token, send_email,
	// then stops at email_sent_status (advancing CurrentNode to verify_recovery_token).
	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"username": ts.testUsername},
		"action_submit_username",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err, "Failed to submit username")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus,
		"Expected INCOMPLETE after username submission (at email_sent_status)")

	// Wait for mock SMTP to receive the email.
	time.Sleep(1 * time.Second)

	email := ts.mockSMTP.GetLastEmail()
	ts.Require().NotNil(email, "Expected recovery email to be captured by mock SMTP server")

	recoveryLink := email.ExtractRecoveryLink()
	ts.Require().NotEmpty(recoveryLink, "Expected recovery link in email body")

	recoveryToken := testutils.ExtractQueryParam(recoveryLink, "inviteToken")
	ts.Require().NotEmpty(recoveryToken, "Expected inviteToken query param in recovery link")

	// Step 3: Submit recovery token — engine resumes at verify_recovery_token,
	// verifies token, then stops at prompt_new_password.
	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"inviteToken": recoveryToken},
		"",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err, "Failed to submit recovery token")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus,
		"Expected INCOMPLETE after token verification (at prompt_new_password)")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"),
		"Expected password input at prompt_new_password")

	// Step 4: Submit new password — engine runs set_credential, then recovery_complete
	// (display-only → end) → COMPLETE.
	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"password": newPassword},
		"action_submit_password",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err, "Failed to submit new password")
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected COMPLETE after setting new password")

	// Step 5: Verify old password no longer works.
	ok, err := testutils.AuthenticateWithCredential("username", ts.testUsername, "password", ts.testPassword)
	ts.Require().NoError(err)
	ts.Require().False(ok, "Old password should be rejected after recovery")

	// Step 6: Verify new password works.
	ok, err = testutils.AuthenticateWithCredential("username", ts.testUsername, "password", newPassword)
	ts.Require().NoError(err)
	ts.Require().True(ok, "New password should authenticate successfully after recovery")

	// Restore password for other tests.
	ts.testPassword = newPassword
}

// TestBasicRecoveryFlow_PasswordSentWithUsername tests that a password sent along with the username
// is not used for the new password step. Opening the recovery link still prompts for the new password.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_PasswordSentWithUsername() {
	ts.mockSMTP.ClearEmails()
	earlyPassword := "SentWithUsername789!"
	newPassword := "NewPassword789!"

	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")

	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"username": ts.testUsername, "password": earlyPassword},
		"action_submit_username",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err, "Failed to submit username")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)

	email := common.AwaitEmail(ts.Require(), ts.mockSMTP)
	recoveryToken := testutils.ExtractQueryParam(email.ExtractRecoveryLink(), "inviteToken")
	ts.Require().NotEmpty(recoveryToken, "Expected inviteToken query param in recovery link")

	// Open the link the way the gate does: the execution ID and the token, nothing else.
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"inviteToken": recoveryToken}, "", "")
	ts.Require().NoError(err, "Failed to submit recovery token")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Opening the link stops at the new password prompt")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"),
		"Expected password input at prompt_new_password")

	ok, err := testutils.AuthenticateWithCredential("username", ts.testUsername, "password", earlyPassword)
	ts.Require().NoError(err)
	ts.Require().False(ok, "The password sent with the username is not set")
	ok, err = testutils.AuthenticateWithCredential("username", ts.testUsername, "password", ts.testPassword)
	ts.Require().NoError(err)
	ts.Require().True(ok, "The current password still works until a new one is submitted")

	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"password": newPassword},
		"action_submit_password", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit new password")
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected COMPLETE after setting new password")

	ok, err = testutils.AuthenticateWithCredential("username", ts.testUsername, "password", newPassword)
	ts.Require().NoError(err)
	ts.Require().True(ok, "The password submitted at the prompt is set")
	ts.testPassword = newPassword
}

// TestBasicRecoveryFlow_PasswordSentWithFirstRequest tests that a password sent with the request that starts
// recovery is not used for the new password step.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_PasswordSentWithFirstRequest() {
	ts.mockSMTP.ClearEmails()
	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false,
		map[string]string{"username": ts.testUsername, "password": "SentOnStart789!"}, "action_submit_username")
	ts.Require().NoError(err, "Failed to initiate recovery flow")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)

	ts.requireLinkAsksForNewPassword(flowStep, "SentOnStart789!")
}

// TestBasicRecoveryFlow_PasswordSentThroughSignInForgotPassword tests that a password sent with the sign-in
// flow's forgot password action, which calls the recovery flow, is not used for the new password step.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_PasswordSentThroughSignInForgotPassword() {
	ts.mockSMTP.ClearEmails()
	signInFlow := buildSignInFlowCallingRecovery(ts.recoveryFlowID)
	signInFlow.OUID = ts.testOUID
	authFlowID, err := testutils.CreateFlow(signInFlow)
	ts.Require().NoError(err, "Failed to create the sign-in flow")
	defer func() {
		if err := testutils.DeleteFlow(authFlowID); err != nil {
			ts.T().Logf("Failed to delete the sign-in flow: %v", err)
		}
	}()
	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                  ts.testOUID,
		Name:                  "Basic Recovery Forgot Password Test App",
		IsRecoveryFlowEnabled: true,
		ClientID:              "basic_recovery_forgot_password_client",
		ClientSecret:          "basic_recovery_forgot_password_secret",
		RedirectURIs:          []string{"http://localhost:3000/callback"},
		AllowedUserTypes:      []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:            authFlowID,
		RecoveryFlowID:        ts.recoveryFlowID,
	})
	ts.Require().NoError(err, "Failed to create the application")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete the application: %v", err)
		}
	}()

	flowStep, err := common.InitiateAuthenticationFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate the sign-in flow")
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"username": ts.testUsername, "password": "SentWithForgot789!"}, "action_forgot_password",
		flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to choose forgot password")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)

	ts.requireLinkAsksForNewPassword(flowStep, "SentWithForgot789!")
}

// requireLinkAsksForNewPassword opens the recovery link the way the gate does, checks that it asks for a new
// password and that sentPassword was not set, then completes recovery.
func (ts *EmailLinkPasswordRecoveryTestSuite) requireLinkAsksForNewPassword(flowStep *common.FlowStep,
	sentPassword string) {
	email := common.AwaitEmail(ts.Require(), ts.mockSMTP)
	recoveryToken := testutils.ExtractQueryParam(email.ExtractRecoveryLink(), "inviteToken")
	ts.Require().NotEmpty(recoveryToken, "Expected inviteToken query param in recovery link")

	flowStep, err := common.CompleteFlow(flowStep.ExecutionID, map[string]string{"inviteToken": recoveryToken}, "", "")
	ts.Require().NoError(err, "Failed to submit recovery token")
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Opening the link stops at the new password prompt")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"),
		"Expected password input at prompt_new_password")

	ok, err := testutils.AuthenticateWithCredential("username", ts.testUsername, "password", sentPassword)
	ts.Require().NoError(err)
	ts.Require().False(ok, "The password sent before the link was opened is not set")

	newPassword := "Chosen" + sentPassword
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"password": newPassword},
		"action_submit_password", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit new password")
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus, "Expected COMPLETE after setting new password")
	ts.testPassword = newPassword
}

// buildSignInFlowCallingRecovery returns a sign-in flow whose forgot password action calls the given recovery
// flow.
func buildSignInFlowCallingRecovery(recoveryFlowID string) testutils.Flow {
	return testutils.Flow{
		Name:     "Basic Recovery Forgot Password Sign-in Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "basic-recovery-forgot-password-signin",
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_credentials"},
			{
				"id":   "prompt_credentials",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
							{"ref": "input_password", "identifier": "password", "type": "PASSWORD_INPUT",
								"required": true},
						},
						"action": map[string]interface{}{"ref": "action_sign_in", "nextNode": "credentials_auth"},
					},
					{
						"action": map[string]interface{}{"ref": "action_forgot_password", "nextNode": "call_recovery"},
					},
				},
			},
			{
				"id":        "credentials_auth",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "CredentialsAuthExecutor"},
				"onSuccess": "auth_assert",
			},
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "end",
			},
			{
				"id":        "call_recovery",
				"type":      "CALL",
				"flow":      map[string]interface{}{"ref": recoveryFlowID},
				"onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	}
}

// TestBasicRecoveryFlow_UnknownUsername tests that an unknown username still reaches
// email_sent_status (anti-enumeration: same status regardless of username validity).
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_UnknownUsername() {
	ts.mockSMTP.ClearEmails()

	// Initiate
	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false, nil, "")
	ts.Require().NoError(err)
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)

	// Submit a username that does not exist
	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"username": "nonexistent_user_xyz_12345"},
		"action_submit_username",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err)

	// The flow must still return INCOMPLETE (email_sent_status) — not an error.
	// This prevents username enumeration.
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus,
		"Unknown username must still show email_sent_status (anti-enumeration)")

	// No email should have been sent (user does not exist).
	time.Sleep(500 * time.Millisecond)
	ts.Require().Nil(ts.mockSMTP.GetLastEmail(),
		"No email should be sent for a non-existent username")
}

// TestBasicRecoveryFlow_UserInAnotherOUIsFound tests that recovery has no sign-in boundary: driven by an
// application that is not shared and lives in the suite's OU, it still finds a user who lives in a child OU,
// whom a sign-in to that application would not find, and resets that user's password.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_UserInAnotherOUIsFound() {
	ts.mockSMTP.ClearEmails()
	childOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "basic-recovery-child-ou", Name: "Basic Recovery Child OU", Parent: &ts.testOUID,
	})
	ts.Require().NoError(err, "Failed to create the child OU")
	defer func() {
		if err := testutils.DeleteOrganizationUnit(childOUID); err != nil {
			ts.T().Logf("Failed to delete the child OU: %v", err)
		}
	}()
	username := common.GenerateUniqueUsername("recoverychild")
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: childOUID,
		Type: basicRecoveryUserSchema.Handle,
		Attributes: json.RawMessage(`{
			"username": "` + username + `",
			"password": "ChildOld123!",
			"email":    "` + username + `@example.com"
		}`),
	})
	ts.Require().NoError(err, "Failed to create the child OU's user")
	defer func() {
		if err := testutils.CleanupUsers(userIDs); err != nil {
			ts.T().Logf("Failed to delete the child OU's user: %v", err)
		}
	}()

	flowStep, email := ts.driveRecoveryToPasswordPromptAs(username)

	ts.Equal([]string{username + "@example.com"}, email.To, "The recovery email goes to the user in the child OU")
	finalStep, err := common.CompleteFlow(flowStep.ExecutionID, map[string]string{"password": "ChildNew456!"},
		"action_submit_password", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the new password")
	ts.Require().Equal("COMPLETE", finalStep.FlowStatus, "Recovery completes for the user in the child OU")
	ok, err := testutils.AuthenticateWithCredential("username", username, "password", "ChildNew456!")
	ts.Require().NoError(err)
	ts.True(ok, "The new password is set on the user in the child OU")
}

// TestBasicRecoveryFlow_RevokesTheirTokens tests that a password reset through the recovery flow revokes
// the tokens issued to the user before it. Introspection reads the deny list directly, so the answer is
// immediate.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_RevokesTheirTokens() {
	ts.mockSMTP.ClearEmails()
	const (
		password       = "BeforeRecovery123!" // #nosec G101 -- test fixture
		newPassword    = "AfterRecovery456!"  // #nosec G101 -- test fixture
		signInID       = "basic-recovery-revokes-sign-in-client"
		observerID     = "basic-recovery-revokes-observer-client"
		observerSecret = "basic-recovery-revokes-observer-secret" // #nosec G101 -- test fixture
	)
	username := common.GenerateUniqueUsername("recoveryrevokes")
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: ts.testOUID,
		Type: basicRecoveryUserSchema.Handle,
		Attributes: json.RawMessage(`{
			"username": "` + username + `",
			"password": "` + password + `",
			"email":    "` + username + `@example.com"
		}`),
	})
	ts.Require().NoError(err, "Failed to create the user")
	defer func() {
		if err := testutils.CleanupUsers(userIDs); err != nil {
			ts.T().Logf("Failed to delete the user: %v", err)
		}
	}()
	signInAppID, err := testutils.CreateOUSignInApplication(ts.testOUID, signInID)
	ts.Require().NoError(err, "Failed to create the sign-in application")
	defer func() {
		if err := testutils.DeleteApplication(signInAppID); err != nil {
			ts.T().Logf("Failed to delete the sign-in application: %v", err)
		}
	}()
	observerAppID, err := testutils.CreateApplication(testutils.Application{
		Name: "basic_recovery_revokes_observer",
		OUID: ts.testOUID,
		Type: "fullstack",
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId":                observerID,
				"clientSecret":            observerSecret,
				"redirectUris":            []string{"https://localhost:3000"},
				"grantTypes":              []string{"client_credentials"},
				"tokenEndpointAuthMethod": "client_secret_basic",
			},
		}},
	})
	ts.Require().NoError(err, "Failed to create the observer application")
	defer func() {
		if err := testutils.DeleteApplication(observerAppID); err != nil {
			ts.T().Logf("Failed to delete the observer application: %v", err)
		}
	}()

	tokenResp, err := testutils.ObtainAccessTokenWithPassword(signInID, testutils.OUSignInRedirectURI,
		"openid", username, password, true, "")
	ts.Require().NoError(err, "Failed to sign the user in")
	active, err := testutils.IntrospectToken(tokenResp.AccessToken, observerID, observerSecret)
	ts.Require().NoError(err)
	ts.Require().True(active, "The token should be active before the password is reset")

	flowStep, _ := ts.driveRecoveryToPasswordPromptAs(username)
	finalStep, err := common.CompleteFlow(flowStep.ExecutionID, map[string]string{"password": newPassword},
		"action_submit_password", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the new password")
	ts.Require().Equal("COMPLETE", finalStep.FlowStatus, "Expected COMPLETE after setting new password")

	active, err = testutils.IntrospectToken(tokenResp.AccessToken, observerID, observerSecret)
	ts.Require().NoError(err)
	ts.False(active, "A token issued before the password reset was still active")
}

func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_SendsToStoredEmail() {
	ts.mockSMTP.ClearEmails()

	flowStep := ts.submitUsernameWithEmail(ts.testAppID, ts.testUsername, "other@example.com")

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)
	email := common.AwaitEmail(ts.Require(), ts.mockSMTP)
	ts.Equal([]string{ts.testUsername + "@example.com"}, email.To, "The recovery email goes to the stored email")
}

func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_UserWithoutEmail() {
	ts.mockSMTP.ClearEmails()
	username := common.GenerateUniqueUsername("recoverynoemail")
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: ts.testOUID,
		Type: basicRecoveryUserSchema.Handle,
		Attributes: json.RawMessage(`{
			"username": "` + username + `",
			"password": "NoEmail123!"
		}`),
	})
	ts.Require().NoError(err, "Failed to create the user without an email")
	defer func() {
		if err := testutils.CleanupUsers(userIDs); err != nil {
			ts.T().Logf("Failed to delete the user without an email: %v", err)
		}
	}()

	flowStep := ts.submitUsernameWithEmail(ts.testAppID, username, "other@example.com")

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)
	ts.NotContains(flowStep.Data.AdditionalData, "inviteLink", "No recovery link is returned")
	ts.Nil(ts.mockSMTP.GetLastEmail(), "No email should be sent")
}

func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_NoEmailProvider() {
	flow := buildEmailLinkPasswordRecoveryFlow("")
	flow.Handle = "email-link-recovery-no-provider-test"
	flow.OUID = ts.testOUID
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "Failed to create the recovery flow without a provider")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                  ts.testOUID,
		Name:                  "Recovery Without Provider Test App",
		IsRecoveryFlowEnabled: true,
		ClientID:              "recovery_no_provider_client",
		ClientSecret:          "recovery_no_provider_secret",
		RedirectURIs:          []string{"http://localhost:3000/callback"},
		AllowedUserTypes:      []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:            ts.authFlowID,
		RecoveryFlowID:        flowID,
	})
	ts.Require().NoError(err, "Failed to create the application for the recovery flow without a provider")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete the recovery app without a provider: %v", err)
		}
	}()

	flowStep := ts.submitUsernameWithEmail(appID, ts.testUsername, "")

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)
	ts.NotContains(flowStep.Data.AdditionalData, "inviteLink", "No recovery link is returned")
}

// TestBasicRecoveryFlow_InvalidToken tests that submitting a wrong recovery token
// causes the token verification to fail and the flow to return an error/incomplete status.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_InvalidToken() {
	ts.mockSMTP.ClearEmails()

	// Initiate + submit valid username to reach email_sent_status.
	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false, nil, "")
	ts.Require().NoError(err)

	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"username": ts.testUsername},
		"action_submit_username",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err)
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)

	// Wait briefly; we won't use the real token.
	time.Sleep(500 * time.Millisecond)
	ts.mockSMTP.ClearEmails()

	// Submit a wrong recovery token.
	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"inviteToken": "invalid-token-abcdef"},
		"",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err)

	// Token mismatch must not complete the flow.
	ts.Require().NotEqual("COMPLETE", flowStep.FlowStatus,
		"Invalid token must not complete the recovery flow")
}

// TestBasicRecoveryFlow_RecoveryDisabledApp tests that initiating recovery on an app
// without recovery enabled returns an error.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_RecoveryDisabledApp() {
	// Create a temporary app with recovery disabled.
	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                  ts.testOUID,
		Name:                  "No-Recovery App",
		IsRecoveryFlowEnabled: false,
		ClientID:              "no_recovery_client",
		ClientSecret:          "no_recovery_secret",
		RedirectURIs:          []string{"http://localhost:3000/callback"},
		AllowedUserTypes:      []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:            ts.authFlowID,
	})
	ts.Require().NoError(err, "Failed to create no-recovery app")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete no-recovery app: %v", err)
		}
	}()

	// Attempting to start a RECOVERY flow on this app must fail.
	_, err = common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().Error(err, "Expected error when recovery is disabled for the app")
}

// TestBasicRecoveryFlow_EmailNotSentWithoutSender tests that a recovery flow whose send step names no email
// provider reaches email_sent_status with emailSent=false, and that the recovery link travels only by email:
// the step carries none.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_EmailNotSentWithoutSender() {
	ts.mockSMTP.ClearEmails()
	flow := buildEmailLinkPasswordRecoveryFlow("")
	flow.Name = "Email Link Password Recovery Flow Without Sender Test"
	flow.Handle = "email-link-based-password-recovery-without-sender-test"
	for _, node := range flow.Nodes.([]map[string]interface{}) {
		if node["id"] == "send_recovery_email" {
			delete(node["properties"].(map[string]interface{}), "senderId")
		}
	}
	flow.OUID = ts.testOUID
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "Failed to create the recovery flow without a sender")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the recovery flow without a sender: %v", err)
		}
	}()
	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                  ts.testOUID,
		Name:                  "Recovery Without Sender App",
		IsRecoveryFlowEnabled: true,
		ClientID:              "recovery_without_sender_client",
		ClientSecret:          "recovery_without_sender_secret",
		RedirectURIs:          []string{"http://localhost:3000/callback"},
		AllowedUserTypes:      []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:            ts.authFlowID,
		RecoveryFlowID:        flowID,
	})
	ts.Require().NoError(err, "Failed to create the recovery app without a sender")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete the recovery app without a sender: %v", err)
		}
	}()

	flowStep, err := common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"username": ts.testUsername},
		"action_submit_username", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit username")

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected email_sent_status: %+v", flowStep)
	ts.Equal("false", flowStep.Data.AdditionalData["emailSent"], "No email can be sent without a provider")
	ts.Empty(flowStep.Data.AdditionalData["inviteLink"], "The recovery link travels only by email")
	time.Sleep(500 * time.Millisecond)
	ts.Nil(ts.mockSMTP.GetLastEmail(), "No email is sent without a provider")
}

// TestBasicRecoveryFlow_ExposeInviteLinkIgnored tests that a recovery flow whose generate step sets
// exposeInviteLink still sends the reset link only by email: whoever knows a username must not get it.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_ExposeInviteLinkIgnored() {
	ts.mockSMTP.ClearEmails()
	flow := buildEmailLinkPasswordRecoveryFlow(ts.senderID)
	flow.Name = "Email Link Password Recovery Flow Exposing The Link Test"
	flow.Handle = "email-link-based-password-recovery-exposed-link-test"
	ts.Require().NoError(testutils.SetFlowNodeProperty(&flow, "generate_recovery_token", "exposeInviteLink", true))
	flow.OUID = ts.testOUID
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "Failed to create the recovery flow that asks to expose the link")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the recovery flow that asks to expose the link: %v", err)
		}
	}()
	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                  ts.testOUID,
		Name:                  "Recovery Exposed Link App",
		IsRecoveryFlowEnabled: true,
		ClientID:              "recovery_exposed_link_client",
		ClientSecret:          "recovery_exposed_link_secret",
		RedirectURIs:          []string{"http://localhost:3000/callback"},
		AllowedUserTypes:      []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:            ts.authFlowID,
		RecoveryFlowID:        flowID,
	})
	ts.Require().NoError(err, "Failed to create the recovery app that asks to expose the link")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete the recovery app that asks to expose the link: %v", err)
		}
	}()

	flowStep, err := common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"username": ts.testUsername},
		"action_submit_username", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit username")

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected email_sent_status: %+v", flowStep)
	ts.Empty(flowStep.Data.AdditionalData["inviteLink"], "The recovery link travels only by email")
	email := common.AwaitEmail(ts.Require(), ts.mockSMTP)
	ts.NotEmpty(email.ExtractRecoveryLink(), "The recovery link is emailed")
}

// TestBasicRecoveryFlow_EmailNotSentWithoutAddress tests that recovery for a user who has no email address
// reaches email_sent_status without sending anything, and that the step carries no recovery link.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestBasicRecoveryFlow_EmailNotSentWithoutAddress() {
	ts.mockSMTP.ClearEmails()
	username := common.GenerateUniqueUsername("recoverynoemail")
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: ts.testOUID,
		Type: basicRecoveryUserSchema.Handle,
		Attributes: json.RawMessage(`{
			"username": "` + username + `",
			"password": "NoEmailOld123!"
		}`),
	})
	ts.Require().NoError(err, "Failed to create the user without an email address")
	defer func() {
		if err := testutils.CleanupUsers(userIDs); err != nil {
			ts.T().Logf("Failed to delete the user without an email address: %v", err)
		}
	}()

	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"username": username},
		"action_submit_username", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit username")

	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Expected email_sent_status: %+v", flowStep)
	ts.Empty(flowStep.Data.AdditionalData["inviteLink"], "The recovery link travels only by email")
	time.Sleep(500 * time.Millisecond)
	ts.Nil(ts.mockSMTP.GetLastEmail(), "No email is sent to a user without an address")
}

// buildEmailLinkPasswordRecoveryFlow returns the email-link password recovery flow definition.
// Flow: prompt_username → identify_user → generate_recovery_token → send_recovery_email →
//
//	email_sent_status → verify_recovery_token → prompt_new_password → set_credential → recovery_complete → end
//
// TestCredentialSetter_EmptyPassword submits an empty password at prompt_new_password. The input is
// declared required, so the engine is expected to hold the flow rather than run the executor with an
// empty credential.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestCredentialSetter_EmptyPassword() {
	ts.mockSMTP.ClearEmails()

	flowStep := ts.driveRecoveryToPasswordPrompt()

	finalStep, err := common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"password": ""},
		"action_submit_password",
		flowStep.ChallengeToken,
	)
	if err != nil {
		// A rejected submission is an acceptable outcome; the credential must not have been set.
		ts.assertPasswordUnchanged()
		return
	}

	ts.Require().NotEqual("COMPLETE", finalStep.FlowStatus,
		"An empty password must not complete the recovery flow")
	ts.assertPasswordUnchanged()
}

// TestCredentialSetter_NoUserInContext runs CredentialSetter in a recovery flow that never
// identifies a user, so the executor has no user ID to set credentials for.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestCredentialSetter_NoUserInContext() {
	// The flow is structurally valid, since CredentialSetter declares no required properties and the
	// prompt supplies its required password input. Only at runtime is there no user to act on, so
	// this exercises the executor's guard rather than flow validation.
	noIdentifyFlow := buildCredentialSetterWithoutUserFlow()
	noIdentifyFlow.OUID = ts.testOUID
	flowID, err := testutils.CreateFlow(noIdentifyFlow)
	ts.Require().NoError(err, "Failed to create the recovery flow without an identify step")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                  ts.testOUID,
		Name:                  "Recovery Without Identify Test App",
		Description:           "Application for testing CredentialSetter without an identified user",
		IsRecoveryFlowEnabled: true,
		ClientID:              "recovery_no_identify_client",
		ClientSecret:          "recovery_no_identify_secret",
		RedirectURIs:          []string{"http://localhost:3000/callback"},
		AllowedUserTypes:      []string{basicRecoveryUserSchema.Handle},
		AuthFlowID:            ts.authFlowID,
		RecoveryFlowID:        flowID,
	})
	ts.Require().NoError(err, "Failed to create application for the no-identify recovery flow")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("failed to delete no-identify test app: %v", err)
		}
	}()

	flowStep, err := common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate the no-identify recovery flow")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"),
		"Expected the flow to prompt for a password")

	finalStep, err := common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"password": "ShouldNotApply123!"},
		"action_submit_password",
		flowStep.ChallengeToken,
	)
	if err == nil {
		ts.Require().NotEqual("COMPLETE", finalStep.FlowStatus,
			"CredentialSetter must not complete without an identified user")
	}

	ts.assertPasswordUnchanged()
}

// TestCredentialSetter_DeclarativeUserIsRefused tests that a declarative user who follows the recovery link is told
// its credentials can't be changed here, and that its password keeps working.
func (ts *EmailLinkPasswordRecoveryTestSuite) TestCredentialSetter_DeclarativeUserIsRefused() {
	if testutils.IsControlPlaneRun() {
		ts.T().Skip("The Control Plane run loads no declarative resources")
	}
	ts.mockSMTP.ClearEmails()

	flowStep, _ := ts.driveRecoveryToPasswordPromptAs("decl-user-1")

	finalStep, err := common.CompleteFlow(flowStep.ExecutionID, map[string]string{"password": "DeclNew456!"},
		"action_submit_password", flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the new password")
	ts.Require().NotEqual("COMPLETE", finalStep.FlowStatus, "Recovery must not complete for a declarative user")
	ts.Require().NotNil(finalStep.Error, "Expected the step to state why the password was not set")
	ts.Equal("FET-1142", finalStep.Error.Code)

	ok, err := testutils.AuthenticateWithCredential("username", "decl-user-1", "password", "TempPassword123!")
	ts.Require().NoError(err, "Failed to authenticate with the declarative user's password")
	ts.True(ok, "The declarative user's password must keep working")
}

// driveRecoveryToPasswordPrompt runs the recovery flow up to prompt_new_password and returns that
// step, so tests that only care about the credential setting stage can skip the setup.
func (ts *EmailLinkPasswordRecoveryTestSuite) driveRecoveryToPasswordPrompt() *common.FlowStep {
	flowStep, _ := ts.driveRecoveryToPasswordPromptAs(ts.testUsername)
	return flowStep
}

// driveRecoveryToPasswordPromptAs is driveRecoveryToPasswordPrompt for the given username, and also returns the
// recovery email the user was sent.
func (ts *EmailLinkPasswordRecoveryTestSuite) driveRecoveryToPasswordPromptAs(username string) (
	*common.FlowStep, *testutils.EmailMessage) {
	flowStep, err := common.InitiateRecoveryFlow(ts.testAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")

	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"username": username},
		"action_submit_username",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err, "Failed to submit username")

	// GetLastEmail removes what it returns, so poll for the first arrival rather than sleeping a
	// fixed amount and hoping the send has landed.
	var email *testutils.EmailMessage
	for i := 0; i < 20 && email == nil; i++ {
		if received := ts.mockSMTP.GetLastEmail(); received != nil {
			email = received
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	ts.Require().NotNil(email, "Expected recovery email to be captured by mock SMTP server")
	recoveryToken := testutils.ExtractQueryParam(email.ExtractRecoveryLink(), "inviteToken")
	ts.Require().NotEmpty(recoveryToken, "Expected inviteToken query param in recovery link")

	flowStep, err = common.CompleteFlow(
		flowStep.ExecutionID,
		map[string]string{"inviteToken": recoveryToken},
		"",
		flowStep.ChallengeToken,
	)
	ts.Require().NoError(err, "Failed to submit recovery token")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"),
		"Expected password input at prompt_new_password")

	return flowStep, email
}

// submitUsernameWithEmail starts a recovery flow on the application and submits the username, with the email
// alongside it when one is given.
func (ts *EmailLinkPasswordRecoveryTestSuite) submitUsernameWithEmail(appID, username, email string) *common.FlowStep {
	flowStep, err := common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate recovery flow")

	inputs := map[string]string{"username": username}
	if email != "" {
		inputs["email"] = email
	}
	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, inputs, "action_submit_username",
		flowStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit username")

	return flowStep
}

// assertPasswordUnchanged confirms the user's current password still authenticates, so a failed
// credential set is verified by its absence of effect rather than by the flow status alone.
func (ts *EmailLinkPasswordRecoveryTestSuite) assertPasswordUnchanged() {
	ok, err := testutils.AuthenticateWithCredential(
		"username", ts.testUsername, "password", ts.testPassword)
	ts.Require().NoError(err, "Failed to authenticate with the existing password")
	ts.Require().True(ok, "The existing password should still authenticate after a failed credential set")
}

// buildCredentialSetterWithoutUserFlow builds a recovery flow that prompts for a password and runs
// CredentialSetter without ever identifying a user.
func buildCredentialSetterWithoutUserFlow() testutils.Flow {
	return testutils.Flow{
		Name:     "Recovery Without Identify Test",
		Handle:   "recovery-without-identify-test",
		FlowType: "RECOVERY",
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_new_password"},
			{
				"id":   "prompt_new_password",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_new_password",
								"identifier": "password",
								"type":       "PASSWORD_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_submit_password",
							"nextNode": "set_credential",
						},
					},
				},
			},
			{
				"id":        "set_credential",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "CredentialSetter"},
				"onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	}
}

// recoveryEmailProperties returns the send node's properties, naming the provider only when one is given.
func recoveryEmailProperties(senderID string) map[string]interface{} {
	properties := map[string]interface{}{"emailTemplate": "password-recovery"}
	if senderID != "" {
		properties["senderId"] = senderID
	}
	return properties
}

func buildEmailLinkPasswordRecoveryFlow(senderID string) testutils.Flow {
	return testutils.Flow{
		Name:     "Email Link Password Recovery Flow Test",
		Handle:   "email-link-based-password-recovery-test",
		FlowType: "RECOVERY",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "prompt_username",
			},
			{
				"id":   "prompt_username",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_username",
								"identifier": "username",
								"type":       "TEXT_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_submit_username",
							"nextNode": "identify_user",
						},
					},
				},
			},
			{
				"id":   "identify_user",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "IdentifyingExecutor",
					"mode": "identify",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_username",
							"identifier": "username",
							"type":       "TEXT_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess": "generate_recovery_token",
				"onFailure": "email_sent_status",
			},
			{
				"id":   "generate_recovery_token",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "InviteExecutor",
					"mode": "generate",
				},
				"onSuccess": "send_recovery_email",
			},
			{
				"id":         "send_recovery_email",
				"type":       "TASK_EXECUTION",
				"properties": recoveryEmailProperties(senderID),
				"executor": map[string]interface{}{
					"name": "EmailExecutor",
					"mode": "send",
					"inputs": []map[string]interface{}{
						{
							"identifier": "email",
							"type":       "EMAIL_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess": "email_sent_status",
				"onFailure": "email_sent_status",
			},
			{
				"id":   "email_sent_status",
				"type": "PROMPT",
				"next": "verify_recovery_token",
			},
			{
				"id":   "verify_recovery_token",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "InviteExecutor",
					"mode": "verify",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_recovery_token",
							"identifier": "inviteToken",
							"type":       "HIDDEN",
							"required":   true,
						},
					},
				},
				"onSuccess": "prompt_new_password",
			},
			{
				"id":   "prompt_new_password",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_new_password",
								"identifier": "password",
								"type":       "PASSWORD_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_submit_password",
							"nextNode": "set_credential",
						},
					},
				},
			},
			{
				"id":   "set_credential",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialSetter",
				},
				"onSuccess": "recovery_complete",
			},
			{
				"id":   "recovery_complete",
				"type": "PROMPT",
				"next": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}
}
