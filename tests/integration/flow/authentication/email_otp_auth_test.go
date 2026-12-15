// Copyright 2026 The ThunderID Authors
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

// buildEmailOTPFlow assembles an OTP authentication flow delivered over email. It mirrors the SMS
// OTP flow, with the send half swapped for the EmailExecutor, which exercises the email side of the
// channel agnostic OTPExecutor. An empty senderID leaves the email step without a provider.
func buildEmailOTPFlow(handle, senderID string) testutils.Flow {
	return buildEmailOTPFlowIdentifiedBy(handle, senderID, "email", "EMAIL_INPUT")
}

// buildEmailOTPFlowIdentifiedBy is buildEmailOTPFlow with the user identified by the given input.
func buildEmailOTPFlowIdentifiedBy(handle, senderID, identifier, inputType string) testutils.Flow {
	emailProperties := map[string]interface{}{"emailTemplate": "otp"}
	if senderID != "" {
		emailProperties["senderId"] = senderID
	}
	identifyingInput := map[string]interface{}{
		"ref": "input_" + identifier, "identifier": identifier, "type": inputType, "required": true,
	}
	emailInput := map[string]interface{}{"identifier": "email", "type": "EMAIL_INPUT", "required": true}
	if identifier == "email" {
		emailInput = identifyingInput
	}

	return testutils.Flow{
		Name:     "Email OTP Auth Flow Test",
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_" + identifier},
			{
				"id":   "prompt_" + identifier,
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{identifyingInput},
						"action": map[string]interface{}{"ref": "action_" + identifier, "nextNode": "generate_otp"},
					},
				},
			},
			{
				"id":   "generate_otp",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name":   "OTPExecutor",
					"mode":   "generate",
					"inputs": []map[string]interface{}{identifyingInput},
				},
				"onSuccess": "email_send",
			},
			{
				"id":         "email_send",
				"type":       "TASK_EXECUTION",
				"properties": emailProperties,
				"executor": map[string]interface{}{
					"name":   "EmailExecutor",
					"mode":   "send",
					"inputs": []map[string]interface{}{emailInput},
				},
				"onSuccess": "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_otp", "identifier": "otp", "type": "OTP_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_otp", "nextNode": "verify_otp"},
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

var (
	emailOTPTestOU = testutils.OrganizationUnit{
		Handle:      "email-otp-auth-test-ou",
		Name:        "Email OTP Auth Test OU",
		Description: "Organization unit for email OTP authentication flow tests",
	}

	emailOTPEntityType = testutils.UserType{
		Handle:      "email_otp_user",
		DisplayName: "Email Otp User",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"email":    map[string]interface{}{"type": "string"},
		},
	}
)

type EmailOTPAuthFlowTestSuite struct {
	suite.Suite
	config *common.TestSuiteConfig

	mockSMTP        *testutils.MockSMTPServer
	appID           string
	noProviderAppID string
	entityTypeID    string
	senderID        string
	testEmail       string
}

func TestEmailOTPAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(EmailOTPAuthFlowTestSuite))
}

func (ts *EmailOTPAuthFlowTestSuite) SetupSuite() {
	ts.config = &common.TestSuiteConfig{}
	ts.testEmail = common.GenerateUniqueUsername("emailotpuser") + "@example.com"

	ouID, err := testutils.CreateOrganizationUnit(emailOTPTestOU)
	ts.Require().NoError(err, "Failed to create test organization unit")
	emailOTPTestOU.ID = ouID

	emailOTPEntityType.OUID = ouID
	entityTypeID, err := testutils.CreateUserType(emailOTPEntityType)
	ts.Require().NoError(err, "Failed to create test user type")
	ts.entityTypeID = entityTypeID

	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: ouID,
		Type: emailOTPEntityType.Handle,
		Attributes: json.RawMessage(`{
			"username": "emailotpuser",
			"email": "` + ts.testEmail + `"
		}`),
	})
	ts.Require().NoError(err, "Failed to create test user")
	ts.config.CreatedUserIDs = userIDs

	// Point the server at a mock SMTP server so the delivered OTP can be read back. Start binds the
	// listener before returning, so the port is reachable as soon as it succeeds.
	ts.mockSMTP = testutils.NewMockSMTPServer(0)
	ts.Require().NoError(ts.mockSMTP.Start(), "Failed to start mock SMTP server")

	// Email providers are created through the connections API, so the flow node can name this one
	// by ID and no server restart is needed to pick the mock server's port up.
	senderID, err := testutils.CreateSMTPEmailProvider("Email OTP Auth Test Provider",
		"localhost", ts.mockSMTP.GetPort(), "noreply@thunderid.test")
	ts.Require().NoError(err, "Failed to create the SMTP email provider")
	ts.senderID = senderID

	flowID, err := testutils.CreateFlow(buildEmailOTPFlow("auth_flow_email_otp_test", senderID))
	ts.Require().NoError(err, "Failed to create email OTP flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      ouID,
		Name:                      "Email OTP Auth Flow Test Application",
		Description:               "Application for testing email OTP authentication flows",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "email_otp_auth_flow_test_client",
		ClientSecret:              "email_otp_auth_flow_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{emailOTPEntityType.Handle},
		AuthFlowID:                flowID,
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{"userTypeHandle", "ouId", "ouName", "ouHandle"},
		},
	})
	ts.Require().NoError(err, "Failed to create test application")
	ts.appID = appID

	// A second flow whose email step names no provider, to show the flow reports the missing
	// provider instead of failing the request.
	noProviderFlowID, err := testutils.CreateFlow(buildEmailOTPFlow("auth_flow_email_otp_no_provider_test", ""))
	ts.Require().NoError(err, "Failed to create email OTP flow without a provider")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, noProviderFlowID)

	noProviderAppID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      ouID,
		Name:                      "Email OTP No Provider Test Application",
		Description:               "Application for testing an email step without an email provider",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "email_otp_no_provider_test_client",
		ClientSecret:              "email_otp_no_provider_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{emailOTPEntityType.Handle},
		AuthFlowID:                noProviderFlowID,
	})
	ts.Require().NoError(err, "Failed to create the no-provider test application")
	ts.noProviderAppID = noProviderAppID
}

func (ts *EmailOTPAuthFlowTestSuite) TearDownSuite() {
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to cleanup users during teardown: %v", err)
	}

	for _, appID := range []string{ts.appID, ts.noProviderAppID} {
		if appID == "" {
			continue
		}
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete application %s during teardown: %v", appID, err)
		}
	}

	for _, flowID := range ts.config.CreatedFlowIDs {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete flow %s during teardown: %v", flowID, err)
		}
	}

	if ts.entityTypeID != "" {
		if err := testutils.DeleteUserType(ts.entityTypeID); err != nil {
			ts.T().Logf("Failed to delete user type during teardown: %v", err)
		}
	}

	if emailOTPTestOU.ID != "" {
		if err := testutils.DeleteOrganizationUnit(emailOTPTestOU.ID); err != nil {
			ts.T().Logf("Failed to delete organization unit during teardown: %v", err)
		}
	}

	if ts.senderID != "" {
		if err := testutils.DeleteNotificationSender(ts.senderID); err != nil {
			ts.T().Logf("Failed to delete email provider during teardown: %v", err)
		}
	}

	if ts.mockSMTP != nil {
		if err := ts.mockSMTP.Stop(); err != nil {
			ts.T().Logf("Failed to stop mock SMTP server during teardown: %v", err)
		}
	}
}

// submitEmail drives the flow to the OTP prompt for the given address.
func (ts *EmailOTPAuthFlowTestSuite) submitEmail(email string) *common.FlowStep {
	ts.mockSMTP.ClearEmails()

	step, err := common.InitiateAuthenticationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "Expected flow status to be INCOMPLETE")
	ts.Require().True(common.HasInput(step.Data.Inputs, "email"), "Email input should be required")

	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"email": email},
		"action_email", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the email address")

	return step
}

// waitForOTP polls the mock SMTP server until an OTP email arrives.
func (ts *EmailOTPAuthFlowTestSuite) waitForOTP() string {
	for i := 0; i < 20; i++ {
		if email := ts.mockSMTP.GetLastEmail(); email != nil {
			if otp := email.ExtractOTP(); otp != "" {
				return otp
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return ""
}

// wrongOTP derives a code of the same length as the delivered one, differing in every position, so
// an invalid-OTP test can never accidentally submit the real code.
func wrongOTP(otp string) string {
	wrong := []rune(otp)
	for i, r := range wrong {
		if r == '0' {
			wrong[i] = '1'
		} else {
			wrong[i] = '0'
		}
	}
	return string(wrong)
}

// TestEmailOTPAuthFlow_Success authenticates end to end with a code delivered by email.
func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_Success() {
	step := ts.submitEmail(ts.testEmail)
	ts.Require().True(common.HasInput(step.Data.Inputs, "otp"), "OTP input should be requested")

	otp := ts.waitForOTP()
	ts.Require().NotEmpty(otp, "An OTP should have been delivered by email")

	finalStep, err := common.CompleteFlow(step.ExecutionID, map[string]string{"otp": otp},
		"action_otp", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OTP")
	ts.Require().Equal("COMPLETE", finalStep.FlowStatus, "Expected flow status to be COMPLETE")
	ts.Require().Nil(finalStep.Error, "Error should be nil for a successful authentication")
	ts.Require().NotEmpty(finalStep.Assertion, "A JWT assertion should be returned")

	claims, err := testutils.ValidateJWTAssertionFields(finalStep.Assertion, ts.appID,
		emailOTPEntityType.Handle, emailOTPTestOU.ID, emailOTPTestOU.Name, emailOTPTestOU.Handle)
	ts.Require().NoError(err, "Failed to validate JWT assertion fields")
	ts.Require().NotNil(claims, "JWT claims should not be nil")
}

// TestEmailOTPAuthFlow_InvalidOTP rejects a wrong code and re-prompts.
func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_InvalidOTP() {
	step := ts.submitEmail(ts.testEmail)
	otp := ts.waitForOTP()
	ts.Require().NotEmpty(otp, "An OTP should have been delivered by email")

	finalStep, err := common.CompleteFlow(step.ExecutionID, map[string]string{"otp": wrongOTP(otp)},
		"action_otp", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit an invalid OTP")
	ts.Require().Equal("INCOMPLETE", finalStep.FlowStatus, "An invalid OTP should remain retryable")
	ts.Require().NotNil(finalStep.Error, "An invalid OTP should report an error")
	ts.Require().Empty(finalStep.Assertion, "No assertion should be issued for an invalid OTP")
	ts.Require().True(common.HasInput(finalStep.Data.Inputs, "otp"), "The OTP input should be re-prompted")
}

// TestEmailOTPAuthFlow_RetryAfterInvalidOTP confirms the correct code still works after a wrong one.
func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_RetryAfterInvalidOTP() {
	step := ts.submitEmail(ts.testEmail)
	otp := ts.waitForOTP()
	ts.Require().NotEmpty(otp, "An OTP should have been delivered by email")

	retryStep, err := common.CompleteFlow(step.ExecutionID, map[string]string{"otp": wrongOTP(otp)},
		"action_otp", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit an invalid OTP")
	ts.Require().Equal("INCOMPLETE", retryStep.FlowStatus, "An invalid OTP should remain retryable")

	finalStep, err := common.CompleteFlow(step.ExecutionID, map[string]string{"otp": otp},
		"action_otp", retryStep.ChallengeToken)
	ts.Require().NoError(err, "Failed to retry with the valid OTP")
	ts.Require().Equal("COMPLETE", finalStep.FlowStatus, "Expected COMPLETE after retrying with the valid OTP")
	ts.Require().NotEmpty(finalStep.Assertion, "A JWT assertion should be returned on a successful retry")
}

// TestEmailOTPAuthFlow_NonExistentEmail confirms an unknown address does not authenticate and does
// not receive a code.
func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_NonExistentEmail() {
	ts.mockSMTP.ClearEmails()

	step, err := common.InitiateAuthenticationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	finalStep, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"email": "no-such-user@example.com"}, "action_email", step.ChallengeToken)
	ts.Require().NoError(err, "An unknown address should be reported in band, not as a failed request")
	ts.Require().Equal("ERROR", finalStep.FlowStatus, "An unknown email address must not authenticate")
	ts.Require().NotNil(finalStep.Error, "The flow should report why it stopped")
	ts.Require().Empty(finalStep.Assertion, "No assertion should be issued for an unknown address")

	// Absence cannot be signalled, so allow the window in which a send would have happened.
	time.Sleep(500 * time.Millisecond)
	ts.Require().Nil(ts.mockSMTP.GetLastEmail(), "No email should be sent for an unknown address")
}

// TestEmailOTPAuthFlow_STARTTLSIsNotDowngraded confirms a provider that requires STARTTLS refuses
// to send through a server that does not offer it, rather than falling back to plaintext and
// presenting its credential in the clear. The mock SMTP server advertises no STARTTLS, which is
// what a server whose capability list was stripped in transit looks like.
func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_STARTTLSIsNotDowngraded() {
	senderID, err := testutils.CreateSTARTTLSEmailProvider("Email OTP STARTTLS Test Provider",
		"localhost", ts.mockSMTP.GetPort(), "noreply@thunderid.test", "mailer", "s3cret")
	ts.Require().NoError(err, "Failed to create the STARTTLS email provider")
	// A flow that references the provider blocks its deletion, so the flow is removed first.
	defer func() {
		if err := testutils.DeleteNotificationSender(senderID); err != nil {
			ts.T().Logf("Failed to delete the STARTTLS email provider: %v", err)
		}
	}()

	flowID, err := testutils.CreateFlow(buildEmailOTPFlow("auth_flow_email_otp_starttls_test", senderID))
	ts.Require().NoError(err, "Failed to create the STARTTLS email OTP flow")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the STARTTLS email OTP flow: %v", err)
		}
	}()

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      emailOTPTestOU.ID,
		Name:                      "Email OTP STARTTLS Test Application",
		Description:               "Application for testing an email provider that requires STARTTLS",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "email_otp_starttls_test_client",
		ClientSecret:              "email_otp_starttls_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{emailOTPEntityType.Handle},
		AuthFlowID:                flowID,
	})
	ts.Require().NoError(err, "Failed to create the STARTTLS test application")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete the STARTTLS test application: %v", err)
		}
	}()

	ts.mockSMTP.ClearEmails()
	step, err := common.InitiateAuthenticationFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	finalStep, err := common.CompleteFlow(step.ExecutionID, map[string]string{"email": ts.testEmail},
		"action_email", step.ChallengeToken)
	ts.Require().NoError(err, "A refused delivery should be reported in band, not as a failed request")
	ts.Require().NotNil(finalStep.Error, "A provider requiring STARTTLS must not send through a server without it")
	ts.Require().Equal("FET-1146", finalStep.Error.Code, "Expected the email could not be delivered error")
	ts.Require().Empty(finalStep.Assertion, "No assertion should be issued when the OTP was not sent")

	// Absence cannot be signalled, so allow the window in which a send would have happened.
	time.Sleep(500 * time.Millisecond)
	ts.Require().Nil(ts.mockSMTP.GetLastEmail(), "No email may be delivered over a downgraded connection")
}

func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_UsernameSendsToStoredEmail() {
	flowID, err := testutils.CreateFlow(buildEmailOTPFlowIdentifiedBy("auth_flow_username_email_otp_test",
		ts.senderID, "username", "TEXT_INPUT"))
	ts.Require().NoError(err, "Failed to create the username email OTP flow")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the username email OTP flow: %v", err)
		}
	}()

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      emailOTPTestOU.ID,
		Name:                      "Username Email OTP Test Application",
		Description:               "Application for testing email OTP after identifying by username",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "username_email_otp_test_client",
		ClientSecret:              "username_email_otp_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{emailOTPEntityType.Handle},
		AuthFlowID:                flowID,
	})
	ts.Require().NoError(err, "Failed to create the username email OTP test application")
	defer func() {
		if err := testutils.DeleteApplication(appID); err != nil {
			ts.T().Logf("Failed to delete the username email OTP test application: %v", err)
		}
	}()

	ts.mockSMTP.ClearEmails()
	step, err := common.InitiateAuthenticationFlow(appID, false,
		map[string]string{"username": "emailotpuser", "email": "other@example.com"}, "action_username")
	ts.Require().NoError(err, "Failed to submit the username")
	ts.Require().True(common.HasInput(step.Data.Inputs, "otp"), "OTP input should be requested")

	email := common.AwaitEmail(ts.Require(), ts.mockSMTP)
	ts.Equal([]string{ts.testEmail}, email.To, "The OTP goes to the email on the user's profile")
}

// TestEmailOTPAuthFlow_NoEmailProvider confirms an email step that names no provider stops the flow
// with the provider-not-configured error and sends nothing.
func (ts *EmailOTPAuthFlowTestSuite) TestEmailOTPAuthFlow_NoEmailProvider() {
	ts.mockSMTP.ClearEmails()

	step, err := common.InitiateAuthenticationFlow(ts.noProviderAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	ts.Require().True(common.HasInput(step.Data.Inputs, "email"), "Email input should be required")

	finalStep, err := common.CompleteFlow(step.ExecutionID, map[string]string{"email": ts.testEmail},
		"action_email", step.ChallengeToken)
	ts.Require().NoError(err, "A missing provider should be reported in band, not as a failed request")
	ts.Require().NotEqual("COMPLETE", finalStep.FlowStatus, "The flow must not complete without a provider")
	ts.Require().NotNil(finalStep.Error, "The flow should report why it stopped")
	ts.Require().Equal("FET-1038", finalStep.Error.Code, "Expected the email provider not configured error")
	ts.Require().Empty(finalStep.Assertion, "No assertion should be issued without a provider")
	ts.Require().Nil(ts.mockSMTP.GetLastEmail(), "No email should be sent without a provider")
}
