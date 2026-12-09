// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// AuthenticatorTOTP is the authenticator an authenticator app sign-in records in the assertion.
	AuthenticatorTOTP = "TOTPAuthenticator"

	totpPasswordFlow = "auth_flow_totp_test"

	// totpTemplates is the flow builder's template catalog, so a test runs the template the Console ships.
	totpTemplates    = "../../../../frontend/packages/configure-flows/src/data/templates.json"
	totpTemplateType = "BASIC_TOTP_MFA"
	// totpTemplatePasswordAction and totpTemplateNewQRCodeAction are actions of the template's prompts: its
	// password form, and the one the setup screen sends by itself once its QR code expires.
	totpTemplatePasswordAction  = "action_001"
	totpTemplateNewQRCodeAction = "action_totp_new_qr"

	// wizardTOTPFlow and wizardTOTPChoiceFlow are the flows the Console's application wizard builds with the
	// authenticator app on, alone and beside Email OTP. The flow generator's tests write them, so a test signs in
	// through the flow the wizard creates.
	wizardTOTPFlow       = "testdata/wizard-totp-flow.json"
	wizardTOTPChoiceFlow = "testdata/wizard-totp-email-choice-flow.json"
	// wizardPasswordAction is the action of the wizard flow's password form.
	wizardPasswordAction = "action_basic"

	// The user declared in resources/declarative_resources/users/user-declarative-1.yaml, of the default person
	// user type, in the declarative organization unit its application must belong to for sign-in to find it.
	declarativeUsername = "decl-user-1"
	declarativePassword = "TempPassword123!"
	declarativeUserType = "person"
	declarativeOUID     = "decl-ou-1"
)

var (
	totpTestOU = testutils.OrganizationUnit{
		Handle:      "totp-auth-test-ou",
		Name:        "TOTP Auth Test OU",
		Description: "Organization unit for authenticator app sign-in tests",
	}

	totpUserType = testutils.UserType{
		Handle:           "totp_user",
		DisplayName:      "TOTP User",
		SystemAttributes: &testutils.UserTypeSystemAttributes{Display: "username"},
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
			"email":    map[string]interface{}{"type": "string"},
		},
	}
)

// totpAfterPasswordFlow checks the password and then an authenticator app code.
func totpAfterPasswordFlow(handle string) testutils.Flow {
	credentialInputs := []map[string]interface{}{
		{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"ref": "input_password", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
	}
	nodes := []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "prompt_credentials"},
		{
			"id":   "prompt_credentials",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{{
				"inputs": credentialInputs,
				"action": map[string]interface{}{"ref": "action_credentials", "nextNode": "credentials_auth"},
			}},
		},
		{
			"id":           "credentials_auth",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "CredentialsAuthExecutor", "inputs": credentialInputs},
			"onSuccess":    "totp_challenge",
			"onIncomplete": "prompt_credentials",
		},
	}
	return testutils.Flow{
		Name:     "TOTP After Password Flow Test",
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes:    append(nodes, testutils.TOTPFlowNodes()...),
	}
}

// totpSingleStepFlow checks the password and then goes straight to one TOTP node, without the challenge that
// decides which way the sign-in goes. The TOTP nodes the flow never reaches are dropped.
func totpSingleStepFlow(handle, name, next string, unreached ...string) testutils.Flow {
	flow := totpAfterPasswordFlow(handle)
	flow.Name = name
	var nodes []map[string]interface{}
	for _, node := range flow.Nodes.([]map[string]interface{}) {
		if slices.Contains(unreached, node["id"].(string)) {
			continue
		}
		if node["id"] == "credentials_auth" {
			node["onSuccess"] = next
		}
		nodes = append(nodes, node)
	}
	flow.Nodes = nodes
	return flow
}

// totpAfterIdentifyFlow only identifies the user by username before the authenticator app step, so the code
// would be the only factor.
func totpAfterIdentifyFlow(handle string) testutils.Flow {
	usernameInput := map[string]interface{}{
		"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true,
	}
	nodes := []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "prompt_username"},
		{
			"id":   "prompt_username",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{{
				"inputs": []map[string]interface{}{usernameInput},
				"action": map[string]interface{}{"ref": "action_username", "nextNode": "identify_user"},
			}},
		},
		{
			"id":   "identify_user",
			"type": "TASK_EXECUTION",
			"executor": map[string]interface{}{
				"name": "IdentifyingExecutor", "mode": "identify",
				"inputs": []map[string]interface{}{usernameInput},
			},
			"onSuccess": "totp_challenge",
		},
	}
	return testutils.Flow{
		Name:     "TOTP After Identify Flow Test",
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes:    append(nodes, testutils.TOTPFlowNodes()...),
	}
}

type TOTPAuthFlowTestSuite struct {
	suite.Suite
	config            *common.TestSuiteConfig
	entityTypeID      string
	appID             string
	identifyAppID     string
	verifyOnlyAppID   string
	registerOnlyAppID string
	declarativeAppID  string
	templateAppID     string
	wizardAppID       string
	wizardChoiceAppID string
	smtp              *testutils.MockSMTPServer
	emailSenderID     string
	userSequence      int
}

func TestTOTPAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(TOTPAuthFlowTestSuite))
}

func (ts *TOTPAuthFlowTestSuite) SetupSuite() {
	ts.config = &common.TestSuiteConfig{}

	ouID, err := testutils.CreateOrganizationUnit(totpTestOU)
	ts.Require().NoError(err, "Failed to create test organization unit")
	totpTestOU.ID = ouID

	totpUserType.OUID = ouID
	ts.entityTypeID, err = testutils.CreateUserType(totpUserType)
	ts.Require().NoError(err, "Failed to create test user type")

	ts.appID = ts.createApp(totpAfterPasswordFlow(totpPasswordFlow), "TOTP Auth Flow Test Application",
		"totp_auth_flow_test_client", totpTestOU.ID, totpUserType.Handle)
	ts.identifyAppID = ts.createApp(totpAfterIdentifyFlow("auth_flow_totp_identify_test"),
		"TOTP Identify Flow Test Application", "totp_identify_flow_test_client", totpTestOU.ID, totpUserType.Handle)
	ts.verifyOnlyAppID = ts.createApp(totpSingleStepFlow("auth_flow_totp_verify_only_test",
		"TOTP Verify Only Flow Test", "prompt_totp", "totp_challenge", "totp_register", "prompt_totp_enroll"),
		"TOTP Verify Only Flow Test Application", "totp_verify_only_flow_test_client", totpTestOU.ID,
		totpUserType.Handle)
	ts.registerOnlyAppID = ts.createApp(totpSingleStepFlow("auth_flow_totp_register_only_test",
		"TOTP Register Only Flow Test", "totp_register", "totp_challenge", "totp_verify", "prompt_totp"),
		"TOTP Register Only Flow Test Application", "totp_register_only_flow_test_client", totpTestOU.ID,
		totpUserType.Handle)
	ts.declarativeAppID = ts.createApp(totpAfterPasswordFlow("auth_flow_totp_declarative_test"),
		"TOTP Declarative User Test Application", "totp_declarative_test_client", declarativeOUID,
		declarativeUserType)
	ts.templateAppID = ts.createApp(ts.shippedTemplateFlow(), "TOTP Template Test Application",
		"totp_template_test_client", totpTestOU.ID, totpUserType.Handle)

	ts.smtp = testutils.NewMockSMTPServer(0)
	ts.Require().NoError(ts.smtp.Start(), "Failed to start the mock SMTP server")
	ts.emailSenderID, err = testutils.CreateSMTPEmailProvider("TOTP Auth Flow Test Provider", "localhost",
		ts.smtp.GetPort(), "noreply@thunderid.test")
	ts.Require().NoError(err, "Failed to create the SMTP email provider")
	ts.wizardAppID = ts.createApp(ts.wizardFlow(wizardTOTPFlow, "auth_flow_totp_wizard_test"),
		"TOTP Wizard Test Application", "totp_wizard_test_client", totpTestOU.ID, totpUserType.Handle)
	ts.wizardChoiceAppID = ts.createApp(ts.wizardFlow(wizardTOTPChoiceFlow, "auth_flow_totp_wizard_choice_test"),
		"TOTP Wizard Choice Test Application", "totp_wizard_choice_test_client", totpTestOU.ID,
		totpUserType.Handle)
}

func (ts *TOTPAuthFlowTestSuite) TearDownSuite() {
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to cleanup users during teardown: %v", err)
	}
	for _, appID := range []string{ts.appID, ts.identifyAppID, ts.verifyOnlyAppID, ts.registerOnlyAppID,
		ts.declarativeAppID, ts.templateAppID, ts.wizardAppID, ts.wizardChoiceAppID} {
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
	if ts.emailSenderID != "" {
		if err := testutils.DeleteNotificationSender(ts.emailSenderID); err != nil {
			ts.T().Logf("Failed to delete the email sender during teardown: %v", err)
		}
	}
	if ts.smtp != nil {
		if err := ts.smtp.Stop(); err != nil {
			ts.T().Logf("Failed to stop the mock SMTP server during teardown: %v", err)
		}
	}
	if ts.entityTypeID != "" {
		if err := testutils.DeleteUserType(ts.entityTypeID); err != nil {
			ts.T().Logf("Failed to delete user type during teardown: %v", err)
		}
	}
	if totpTestOU.ID != "" {
		if err := testutils.DeleteOrganizationUnit(totpTestOU.ID); err != nil {
			ts.T().Logf("Failed to delete organization unit during teardown: %v", err)
		}
	}
}

// createApp creates the flow and an application in the organization unit that signs in users of the given type
// with it.
func (ts *TOTPAuthFlowTestSuite) createApp(flow testutils.Flow, name, clientID, ouID, userType string) string {
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "Failed to create flow %s", flow.Handle)
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      ouID,
		Name:                      name,
		Description:               "Application for testing authenticator app sign-in",
		IsRegistrationFlowEnabled: false,
		ClientID:                  clientID,
		ClientSecret:              clientID + "_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{userType},
		AuthFlowID:                flowID,
		AssertionConfig: map[string]interface{}{
			"userAttributes": []string{"userTypeHandle", "ouId", "ouName", "ouHandle"},
		},
	})
	ts.Require().NoError(err, "Failed to create application %s", name)
	return appID
}

// newUser creates a user no other test signs in as, so one test's enrollment cannot decide another's
// outcome. It returns the username and password.
func (ts *TOTPAuthFlowTestSuite) newUser() (string, string, string) {
	ts.userSequence++
	username := common.GenerateUniqueUsername(fmt.Sprintf("totpuser%d", ts.userSequence))
	password := "Totp-Test-Password-1!"
	attributes := fmt.Sprintf(`{"username": %q, "password": %q, "email": %q}`, username, password,
		username+"@thunderid.test")
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID:       totpTestOU.ID,
		Type:       totpUserType.Handle,
		Attributes: json.RawMessage(attributes),
	})
	ts.Require().NoError(err, "Failed to create test user")
	ts.config.CreatedUserIDs = append(ts.config.CreatedUserIDs, userIDs...)
	return userIDs[0], username, password
}

// passPassword starts a sign-in and passes the password, returning the authenticator app prompt: the code
// prompt for a user who has an app, and the enrollment prompt for one who has none.
func (ts *TOTPAuthFlowTestSuite) passPassword(username, password string) *common.FlowStep {
	return ts.passPasswordAt(ts.appID, "action_credentials", username, password)
}

// passPasswordAt starts a sign-in to the application and passes the password through the given action.
func (ts *TOTPAuthFlowTestSuite) passPasswordAt(appID, action, username, password string) *common.FlowStep {
	step, err := common.InitiateAuthenticationFlow(appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": username, "password": password}, action, step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the password")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The password must pass and prompt for a code: %+v", step)
	ts.Require().True(common.HasInput(step.Data.Inputs, "totp"), "The step must ask for a code: %+v", step)
	return step
}

// submitCode submits a code at the prompt the step shows.
func (ts *TOTPAuthFlowTestSuite) submitCode(step *common.FlowStep, code string) *common.FlowStep {
	ts.Require().Len(step.Data.Actions, 1, "The prompt must offer one action: %+v", step)
	next, err := common.CompleteFlow(step.ExecutionID, map[string]string{"totp": code},
		step.Data.Actions[0].Ref, step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the code")
	return next
}

// code computes the code for the setup key at the step offset steps from now.
func (ts *TOTPAuthFlowTestSuite) code(setupKey string, offset int) string {
	code, err := testutils.TOTPCode(setupKey, time.Now().Add(time.Duration(offset)*testutils.TOTPPeriod))
	ts.Require().NoError(err)
	return code
}

// wrongCode returns a code that matches no step near now.
func (ts *TOTPAuthFlowTestSuite) wrongCode(setupKey string) string {
	code, err := testutils.WrongTOTPCode(setupKey, time.Now())
	ts.Require().NoError(err)
	return code
}

// requireEnrollmentPrompt checks the step shows a QR code and returns the setup key and the seconds left.
func (ts *TOTPAuthFlowTestSuite) requireEnrollmentPrompt(step *common.FlowStep) (string, int) {
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The enrollment prompt must be shown: %+v", step)
	ts.Require().Equal(testutils.TOTPEnrollAction, step.Data.Actions[0].Ref, "The enrollment prompt must be shown")

	setupKey := step.Data.AdditionalData["totpSecret"]
	ts.Require().NotEmpty(setupKey, "The prompt must carry the setup key")
	uri := step.Data.AdditionalData["totpUri"]
	ts.Require().Regexp(`^otpauth://totp/`, uri, "The prompt must carry the otpauth URI")
	ts.Require().Contains(uri, "secret="+setupKey, "The URI and the setup key must hold the same secret")

	expiresIn, err := strconv.Atoi(step.Data.AdditionalData["totpExpiresIn"])
	ts.Require().NoError(err, "The prompt must say how long the QR code lasts")
	ts.Require().Positive(expiresIn)
	ts.Require().LessOrEqual(expiresIn, testutils.TOTPEnrollmentValiditySeconds)
	return setupKey, expiresIn
}

// requireCodePrompt checks the step asks an enrolled user for a code, without a QR code.
func (ts *TOTPAuthFlowTestSuite) requireCodePrompt(step *common.FlowStep) {
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The code prompt must be shown: %+v", step)
	ts.Require().Equal(testutils.TOTPCodeAction, step.Data.Actions[0].Ref, "The code prompt must be shown")
	ts.Require().NotContains(step.Data.AdditionalData, "totpUri", "An enrolled user must not be shown a QR code")
	ts.Require().NotContains(step.Data.AdditionalData, "totpSecret",
		"An enrolled user must not be shown the setup key")
}

// requireRefused checks the step asks again with the given error.
func (ts *TOTPAuthFlowTestSuite) requireRefused(step *common.FlowStep, code string) {
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "A refused code must ask again: %+v", step)
	ts.Require().NotNil(step.Error, "A refused code must say why")
	ts.Require().Equal(code, step.Error.Code)
	ts.Require().Empty(step.Assertion, "A refused code must not sign in")
	ts.Require().True(common.HasInput(step.Data.Inputs, "totp"), "A refused code must ask for a code again")
}

// requireSignedIn checks the step completed with a password and an authenticator app factor.
func (ts *TOTPAuthFlowTestSuite) requireSignedIn(step *common.FlowStep) {
	ts.Require().Equal("COMPLETE", step.FlowStatus, "The sign-in must complete: %+v", step)
	ts.Require().NotEmpty(step.Assertion, "A completed sign-in must carry an assertion")

	claims, err := testutils.DecodeJWT(step.Assertion)
	ts.Require().NoError(err)
	ts.Require().NoError(testutils.ValidateAssurance(claims, testutils.AssuranceExpectation{
		AAL:                    "AAL2",
		IAL:                    "IAL1",
		ExpectedAuthenticators: []string{AuthenticatorCredentials, AuthenticatorTOTP},
	}))
}

// enroll sets the app up for the user with the code for the step offset steps from now, and returns the setup
// key and the code it submitted. With the previous step's code, the current step has no accepted code yet.
func (ts *TOTPAuthFlowTestSuite) enroll(username, password string, offset int) (string, string) {
	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	testutils.AwaitTOTPStepMargin()
	code := ts.code(setupKey, offset)
	ts.requireSignedIn(ts.submitCode(step, code))
	return setupKey, code
}

// oldKeyCode returns the current code of oldKey, waiting for another time step while it equals a code newKey
// accepts, so a refused old key is never hidden by two secrets showing the same digits.
func (ts *TOTPAuthFlowTestSuite) oldKeyCode(oldKey, newKey string) string {
	for {
		testutils.AwaitTOTPStepMargin()
		code := ts.code(oldKey, 0)
		if code != ts.code(newKey, 0) && code != ts.code(newKey, -1) && code != ts.code(newKey, 1) {
			return code
		}
		testutils.AwaitNextTOTPStep()
	}
}

// unusedCode returns the code for the step offset steps from now that is not the used code.
func (ts *TOTPAuthFlowTestSuite) unusedCode(setupKey, used string, offset int) string {
	code, err := testutils.UnusedTOTPCode(setupKey, used, offset)
	ts.Require().NoError(err)
	return code
}

// shippedTemplateFlow reads the Password + TOTP template from the flow builder's catalog.
func (ts *TOTPAuthFlowTestSuite) shippedTemplateFlow() testutils.Flow {
	raw, err := os.ReadFile(totpTemplates)
	ts.Require().NoError(err, "Failed to read the flow builder templates")
	var templates []struct {
		Type     string `json:"type"`
		FlowType string `json:"flowType"`
		Config   struct {
			Name   string                   `json:"name"`
			Handle string                   `json:"handle"`
			Nodes  []map[string]interface{} `json:"nodes"`
		} `json:"config"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &templates))
	for _, template := range templates {
		if template.Type == totpTemplateType && template.FlowType == "AUTHENTICATION" {
			return testutils.Flow{Name: template.Config.Name, FlowType: "AUTHENTICATION",
				Handle: template.Config.Handle, Nodes: template.Config.Nodes}
		}
	}
	ts.FailNow("The flow builder has no " + totpTemplateType + " sign-in template")
	return testutils.Flow{}
}

// wizardFlow reads a flow the application wizard builds. The wizard leaves its email steps to the deployment's
// default sender; the test names its own mock sender instead, so it changes no server configuration other
// suites read.
func (ts *TOTPAuthFlowTestSuite) wizardFlow(file, handle string) testutils.Flow {
	raw, err := os.ReadFile(file)
	ts.Require().NoError(err, "Failed to read the wizard flow %s", file)
	var nodes []map[string]interface{}
	ts.Require().NoError(json.Unmarshal(raw, &nodes))
	for _, node := range nodes {
		if executor, ok := node["executor"].(map[string]interface{}); ok && executor["name"] == "EmailExecutor" {
			properties, _ := node["properties"].(map[string]interface{})
			if properties == nil {
				properties = map[string]interface{}{}
			}
			properties["senderId"] = ts.emailSenderID
			node["properties"] = properties
		}
	}
	return testutils.Flow{Name: "TOTP Wizard Flow Test " + handle, FlowType: "AUTHENTICATION", Handle: handle,
		Nodes: nodes}
}

// awaitEmailCode waits for the code emailed to the user and returns it.
func (ts *TOTPAuthFlowTestSuite) awaitEmailCode(username string) string {
	var email *testutils.EmailMessage
	ts.Require().Eventually(func() bool {
		email = ts.smtp.GetLastEmail()
		return email != nil
	}, 10*time.Second, 50*time.Millisecond, "No email arrived for %s", username)
	ts.Require().Equal([]string{username + "@thunderid.test"}, email.To, "The code must go to the user's email")
	code := email.ExtractOTP()
	ts.Require().NotEmpty(code, "The email must carry a code")
	return code
}

// submitAt submits the inputs through the named action of the prompt the step shows.
func (ts *TOTPAuthFlowTestSuite) submitAt(step *common.FlowStep, action string,
	inputs map[string]string) *common.FlowStep {
	next, err := common.CompleteFlow(step.ExecutionID, inputs, action, step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit %s", action)
	return next
}

// The template the Console ships: the server accepts it, a user without an app sets one up and signs in, and
// later signs in with a code alone. The setup screen's automatic request for a new QR code, sent before the
// QR code has expired, shows the same QR code again.
func (ts *TOTPAuthFlowTestSuite) TestTheShippedTemplateSetsUpAnAppAndSignsIn() {
	_, username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPasswordAt(ts.templateAppID, totpTemplatePasswordAction, username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	ts.Require().Nil(step.Error, "The QR code must be shown without an error")

	again := ts.submitAt(step, totpTemplateNewQRCodeAction, map[string]string{})
	ts.Require().Equal("INCOMPLETE", again.FlowStatus, "The setup screen must be shown again: %+v", again)
	ts.Nil(again.Error, "A QR code that has not expired is shown again without an error")
	ts.Equal(setupKey, again.Data.AdditionalData["totpSecret"], "A QR code that has not expired is kept")

	enrollmentCode := ts.code(setupKey, 0)
	ts.requireSignedIn(ts.submitAt(again, testutils.TOTPEnrollAction, map[string]string{"totp": enrollmentCode}))

	codePrompt := ts.passPasswordAt(ts.templateAppID, totpTemplatePasswordAction, username, password)
	ts.requireCodePrompt(codePrompt)
	ts.Contains(codePrompt.Data.AdditionalData, "totpEntry", "The template's code screen lists the app entry")
	ts.requireSignedIn(ts.submitCode(codePrompt, ts.unusedCode(setupKey, enrollmentCode, 0)))
}

// The flow the application wizard builds with only the authenticator app: a user without an app sets one up
// after the password, and later signs in with a code.
func (ts *TOTPAuthFlowTestSuite) TestTheWizardFlowSetsUpAnAppAndSignsIn() {
	_, username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPasswordAt(ts.wizardAppID, wizardPasswordAction, username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	enrollmentCode := ts.code(setupKey, 0)
	ts.requireSignedIn(ts.submitAt(step, testutils.TOTPEnrollAction, map[string]string{"totp": enrollmentCode}))

	codePrompt := ts.passPasswordAt(ts.wizardAppID, wizardPasswordAction, username, password)
	ts.requireCodePrompt(codePrompt)
	ts.requireSignedIn(ts.submitCode(codePrompt, ts.unusedCode(setupKey, enrollmentCode, 0)))
}

// The flow the application wizard builds with the authenticator app beside Email OTP. A user without an app who
// picks the authenticator app passes the email code before seeing a QR code, so the choice cannot skip that
// factor. Once set up, picking the authenticator app asks for a code and sends no email.
func (ts *TOTPAuthFlowTestSuite) TestTheWizardChoiceSetsUpAnAppOnlyAfterTheEmailCode() {
	_, username, password := ts.newUser()
	ts.smtp.ClearEmails()

	emailPrompt := ts.passSetupGuard(ts.wizardChoice(username, password))
	ts.Require().Equal("INCOMPLETE", emailPrompt.FlowStatus, "The email code must be asked for: %+v", emailPrompt)
	ts.Require().True(common.HasInput(emailPrompt.Data.Inputs, "otp"), "The step must ask for the email code")
	ts.Require().NotContains(emailPrompt.Data.AdditionalData, "totpUri",
		"No QR code may be shown before the email code passes")
	ts.Require().NotContains(emailPrompt.Data.AdditionalData, "totpSecret",
		"No setup key may be shown before the email code passes")

	testutils.AwaitTOTPStepMargin()
	setup := ts.submitAt(emailPrompt, "action_mfa_verify_totp_setup",
		map[string]string{"otp": ts.awaitEmailCode(username)})
	ts.Require().Equal("INCOMPLETE", setup.FlowStatus, "The setup must follow the email code: %+v", setup)
	ts.Require().Equal("action_totp_enroll_totp", setup.Data.Actions[0].Ref, "The setup prompt must be shown")
	setupKey := setup.Data.AdditionalData["totpSecret"]
	ts.Require().NotEmpty(setupKey, "The setup prompt must carry the setup key")

	enrollmentCode := ts.code(setupKey, 0)
	signedIn := ts.submitAt(setup, "action_totp_enroll_totp", map[string]string{"totp": enrollmentCode})
	ts.requireAssurance(signedIn, AuthenticatorCredentials, AuthenticatorOTP, AuthenticatorTOTP)

	ts.smtp.ClearEmails()
	codePrompt := ts.submitAt(ts.wizardChoice(username, password), "action_mfa_choose_totp", map[string]string{})
	ts.Require().Equal("INCOMPLETE", codePrompt.FlowStatus, "The code prompt must be shown: %+v", codePrompt)
	ts.Require().Equal("action_totp_totp", codePrompt.Data.Actions[0].Ref, "A user with an app is asked for a code")
	ts.Require().NotContains(codePrompt.Data.AdditionalData, "totpUri", "A user with an app is not shown a QR code")
	signedIn = ts.submitAt(codePrompt, "action_totp_totp",
		map[string]string{"totp": ts.unusedCode(setupKey, enrollmentCode, 0)})
	ts.requireAssurance(signedIn, AuthenticatorCredentials, AuthenticatorTOTP)
	ts.Nil(ts.smtp.GetLastEmail(), "A user with an app who picks it is sent no email")
}

// A user without an app who picks the authenticator app and cannot pass the email code is never shown a QR code,
// as an attacker holding only the password would be.
func (ts *TOTPAuthFlowTestSuite) TestTheWizardChoiceShowsNoQRCodeForAWrongEmailCode() {
	_, username, password := ts.newUser()
	ts.smtp.ClearEmails()

	emailPrompt := ts.passSetupGuard(ts.wizardChoice(username, password))
	ts.Require().True(common.HasInput(emailPrompt.Data.Inputs, "otp"), "The step must ask for the email code")
	sent := ts.awaitEmailCode(username)
	wrong := "000000"
	if sent == wrong {
		wrong = "111111"
	}

	refused := ts.submitAt(emailPrompt, "action_mfa_verify_totp_setup", map[string]string{"otp": wrong})
	ts.NotEqual("COMPLETE", refused.FlowStatus, "A wrong email code must not sign in: %+v", refused)
	ts.NotContains(refused.Data.AdditionalData, "totpUri", "A wrong email code must not lead to a QR code")
	ts.NotContains(refused.Data.AdditionalData, "totpSecret", "A wrong email code must not lead to a setup key")
	ts.Empty(refused.Assertion, "A wrong email code must not sign in")
}

// wizardChoice starts a sign-in to the wizard's choice application and passes the password, returning the
// screen that asks which second factor to use.
func (ts *TOTPAuthFlowTestSuite) wizardChoice(username, password string) *common.FlowStep {
	step, err := common.InitiateAuthenticationFlow(ts.wizardChoiceAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	step = ts.submitAt(step, wizardPasswordAction, map[string]string{"username": username, "password": password})
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The password must pass: %+v", step)
	refs := make([]string, 0, len(step.Data.Actions))
	for _, action := range step.Data.Actions {
		refs = append(refs, action.Ref)
	}
	ts.Require().ElementsMatch([]string{"action_mfa_choose_totp", "action_mfa_choose_email"}, refs,
		"The choice of second factor must be shown")
	return step
}

// passSetupGuard picks the authenticator app at the choice for a user who has none, checks the screen that says
// another code comes first shows no QR code, and continues past it to the email code prompt.
func (ts *TOTPAuthFlowTestSuite) passSetupGuard(choice *common.FlowStep) *common.FlowStep {
	guard := ts.submitAt(choice, "action_mfa_choose_totp", map[string]string{})
	ts.Require().Equal("INCOMPLETE", guard.FlowStatus, "A user without an app must be told why: %+v", guard)
	ts.Require().Len(guard.Data.Actions, 1, "The screen must offer one action: %+v", guard)
	ts.Require().Equal("action_totp_setup_guard_totp", guard.Data.Actions[0].Ref)
	ts.Require().NotContains(guard.Data.AdditionalData, "totpUri", "No QR code may be shown before the email code")
	ts.Require().NotContains(guard.Data.AdditionalData, "totpSecret", "No setup key may be shown before the email code")
	return ts.submitAt(guard, "action_totp_setup_guard_totp", map[string]string{})
}

// requireAssurance checks the step completed with the given authenticators, in order.
func (ts *TOTPAuthFlowTestSuite) requireAssurance(step *common.FlowStep, authenticators ...string) {
	ts.Require().Equal("COMPLETE", step.FlowStatus, "The sign-in must complete: %+v", step)
	claims, err := testutils.DecodeJWT(step.Assertion)
	ts.Require().NoError(err)
	ts.Require().NoError(testutils.ValidateAssurance(claims, testutils.AssuranceExpectation{
		AAL: "AAL2", IAL: "IAL1", ExpectedAuthenticators: authenticators,
	}))
}

func (ts *TOTPAuthFlowTestSuite) TestAUserWithoutTheAppSetsItUpAndSignsIn() {
	_, username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	uri := step.Data.AdditionalData["totpUri"]
	ts.Contains(uri, ":"+username+"?", "The QR code must name the account by the user type's display attribute")

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))

	// The code prompt that follows the challenge names the entry by the issuer the QR code added it with.
	codePrompt := ts.passPassword(username, password)
	ts.requireCodePrompt(codePrompt)
	issuer := codePrompt.Data.AdditionalData["totpIssuer"]
	ts.Require().NotEmpty(issuer, "The code prompt must name the authenticator app entry")
	ts.Contains(uri, "&issuer="+strings.ReplaceAll(url.QueryEscape(issuer), "+", "%20")+"&",
		"The code prompt must name the issuer the app was added with")

	// It also names the entry as a one-row key-value list, for the code screen to show.
	var entry []map[string]string
	ts.Require().NoError(json.Unmarshal([]byte(codePrompt.Data.AdditionalData["totpEntry"]), &entry),
		"The code prompt must carry the entry as a key-value list")
	ts.Require().Len(entry, 1)
	ts.Equal(issuer, entry[0]["value"])
	ts.NotEmpty(entry[0]["label"])
}

// A user declared in a resource file cannot have an app stored, so they are told so and never shown a QR code.
func (ts *TOTPAuthFlowTestSuite) TestADeclarativeUserIsNotShownAQRCode() {
	step, err := common.InitiateAuthenticationFlow(ts.declarativeAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": declarativeUsername, "password": declarativePassword},
		"action_credentials", step.ChallengeToken)

	ts.Require().NoError(err, "Failed to submit the password")
	ts.Require().Equal("ERROR", step.FlowStatus, "The sign-in must end for a declarative user: %+v", step)
	ts.Require().NotNil(step.Error, "A declarative user must be told why no app can be set up: %+v", step)
	ts.Equal("FET-1152", step.Error.Code)
	ts.Empty(step.Assertion)
	ts.NotContains(step.Data.AdditionalData, "totpUri", "A declarative user must not be shown a QR code")
	ts.NotContains(step.Data.AdditionalData, "totpSecret", "A declarative user must not be shown the setup key")
}

func (ts *TOTPAuthFlowTestSuite) TestAnEnrolledUserSignsInWithACode() {
	_, username, password := ts.newUser()
	setupKey, enrollmentCode := ts.enroll(username, password, -1)

	step := ts.passPassword(username, password)
	ts.requireCodePrompt(step)

	ts.requireSignedIn(ts.submitCode(step, ts.unusedCode(setupKey, enrollmentCode, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestAUsedCodeIsRefused() {
	_, username, password := ts.newUser()
	// The current step's code stays in the accepted window through the next step, so the replay below cannot be
	// refused as expired.
	setupKey, enrollmentCode := ts.enroll(username, password, 0)

	ts.requireRefused(ts.submitCode(ts.passPassword(username, password), enrollmentCode), "FET-1148")
	ts.Require().Contains([]string{ts.code(setupKey, 0), ts.code(setupKey, -1)}, enrollmentCode,
		"The enrollment code must still be in the accepted window, so it was refused as used, not as expired")

	current := ts.unusedCode(setupKey, enrollmentCode, 0)
	ts.requireSignedIn(ts.submitCode(ts.passPassword(username, password), current))
	ts.requireRefused(ts.submitCode(ts.passPassword(username, password), current), "FET-1148")
}

func (ts *TOTPAuthFlowTestSuite) TestSignInsSendingOneCodeAtOnceSignInOnce() {
	const signIns = 3
	_, username, password := ts.newUser()
	setupKey, enrollmentCode := ts.enroll(username, password, -1)

	prompts := make([]*common.FlowStep, signIns)
	for i := range signIns {
		prompts[i] = ts.passPassword(username, password)
		ts.requireCodePrompt(prompts[i])
	}
	code := ts.unusedCode(setupKey, enrollmentCode, 0)

	results := make([]*common.FlowStep, signIns)
	errs := make([]error, signIns)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range signIns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = common.CompleteFlow(prompts[i].ExecutionID, map[string]string{"totp": code},
				prompts[i].Data.Actions[0].Ref, prompts[i].ChallengeToken)
		}()
	}
	close(start)
	wg.Wait()

	signedIn := 0
	for i := range signIns {
		ts.Require().NoError(errs[i], "Sign-in %d must answer", i+1)
		if results[i].FlowStatus == "COMPLETE" {
			ts.requireSignedIn(results[i])
			signedIn++
			continue
		}
		ts.requireRefused(results[i], "FET-1148")
	}
	ts.Equal(1, signedIn, "Exactly one sign-in may accept the code")
}

func (ts *TOTPAuthFlowTestSuite) TestAWrongCodeAsksAgain() {
	_, username, password := ts.newUser()
	setupKey, enrollmentCode := ts.enroll(username, password, -1)

	testutils.AwaitTOTPStepMargin()
	step := ts.submitCode(ts.passPassword(username, password), ts.wrongCode(setupKey))
	ts.requireRefused(step, "FET-1148")
	ts.requireCodePrompt(step)

	step = ts.submitCode(step, "12a456")
	ts.requireRefused(step, "FET-1148")
	ts.requireCodePrompt(step)

	ts.requireSignedIn(ts.submitCode(step, ts.unusedCode(setupKey, enrollmentCode, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestAWrongEnrollmentCodeShowsTheSameQRCode() {
	_, username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, expiresIn := ts.requireEnrollmentPrompt(step)
	uri := step.Data.AdditionalData["totpUri"]

	step = ts.submitCode(step, ts.wrongCode(setupKey))
	ts.requireRefused(step, "FET-1148")
	shownAgain, expiresInAgain := ts.requireEnrollmentPrompt(step)
	ts.Equal(setupKey, shownAgain, "A wrong code must show the same setup key")
	ts.Equal(uri, step.Data.AdditionalData["totpUri"], "A wrong code must show the same QR code")
	ts.LessOrEqual(expiresInAgain, expiresIn, "Showing the QR code again must not extend it")

	for _, malformed := range []string{"12345", "12a456"} {
		step = ts.submitCode(step, malformed)
		ts.requireRefused(step, "FET-1148")
		shownAgain, _ = ts.requireEnrollmentPrompt(step)
		ts.Equal(setupKey, shownAgain, "A malformed code %q must show the same setup key", malformed)
	}

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))
}

// When one sign-in sets the app up, the other sign-ins still showing a QR code can no longer set one up,
// whether they submit a correct code for their own QR code or a wrong one.
func (ts *TOTPAuthFlowTestSuite) TestASetupFinishedElsewhereEndsTheOtherSetups() {
	_, username, password := ts.newUser()

	first := ts.passPassword(username, password)
	firstKey, _ := ts.requireEnrollmentPrompt(first)
	withCorrectCode := ts.passPassword(username, password)
	correctKey, _ := ts.requireEnrollmentPrompt(withCorrectCode)
	withWrongCode := ts.passPassword(username, password)
	wrongKey, _ := ts.requireEnrollmentPrompt(withWrongCode)

	testutils.AwaitTOTPStepMargin()
	ts.requireSignedIn(ts.submitCode(first, ts.code(firstKey, 0)))

	for name, step := range map[string]*common.FlowStep{
		"a correct code": ts.submitCode(withCorrectCode, ts.code(correctKey, 0)),
		"a wrong code":   ts.submitCode(withWrongCode, ts.wrongCode(wrongKey)),
	} {
		ts.Equal("ERROR", step.FlowStatus, "A setup with %s must end: %+v", name, step)
		ts.Require().NotNil(step.Error, "A setup with %s must say why", name)
		ts.Equal("FET-1151", step.Error.Code, name)
		ts.Empty(step.Assertion, "A setup with %s must not sign in", name)
	}

	// The user keeps the app the first sign-in set up.
	ts.requireCodePrompt(ts.passPassword(username, password))
}

// Setups that finish at the same moment set up one app: exactly one of them signs in, and the others end with
// FET-1151, whether they lost before or at the conditional write.
func (ts *TOTPAuthFlowTestSuite) TestSetupsFinishingAtOnceSetUpOneApp() {
	const setups = 3
	_, username, password := ts.newUser()

	prompts := make([]*common.FlowStep, setups)
	setupKeys := make([]string, setups)
	for i := range setups {
		prompts[i] = ts.passPassword(username, password)
		setupKeys[i], _ = ts.requireEnrollmentPrompt(prompts[i])
	}
	testutils.AwaitTOTPStepMargin()
	codes := make([]string, setups)
	for i := range setups {
		codes[i] = ts.code(setupKeys[i], 0)
	}

	results := make([]*common.FlowStep, setups)
	errs := make([]error, setups)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range setups {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = common.CompleteFlow(prompts[i].ExecutionID, map[string]string{"totp": codes[i]},
				prompts[i].Data.Actions[0].Ref, prompts[i].ChallengeToken)
		}()
	}
	close(start)
	wg.Wait()

	signedIn := 0
	for i := range setups {
		ts.Require().NoError(errs[i], "Setup %d must answer", i+1)
		if results[i].FlowStatus == "COMPLETE" {
			ts.requireSignedIn(results[i])
			signedIn++
			continue
		}
		ts.Equal("ERROR", results[i].FlowStatus, "Setup %d must end: %+v", i+1, results[i])
		ts.Require().NotNil(results[i].Error, "Setup %d must say why", i+1)
		ts.Equal("FET-1151", results[i].Error.Code, "Setup %d", i+1)
	}
	ts.Equal(1, signedIn, "Exactly one setup may sign in")
	ts.requireCodePrompt(ts.passPassword(username, password))
}

func (ts *TOTPAuthFlowTestSuite) TestTheAttemptLimitStartsANewEnrollment() {
	_, username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)

	for attempt := 1; attempt < testutils.TOTPEnrollmentMaxAttempts; attempt++ {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
		ts.requireRefused(step, "FET-1148")
		shownAgain, _ := ts.requireEnrollmentPrompt(step)
		ts.Require().Equal(setupKey, shownAgain, "Wrong code %d must show the same setup key", attempt)
	}

	step = ts.submitCode(step, ts.wrongCode(setupKey))
	ts.requireRefused(step, "FET-1150")
	newKey, _ := ts.requireEnrollmentPrompt(step)
	ts.Require().NotEqual(setupKey, newKey, "The last wrong code must start a new enrollment")

	step = ts.submitCode(step, ts.oldKeyCode(setupKey, newKey))
	ts.requireRefused(step, "FET-1148")
	ts.requireSignedIn(ts.submitCode(step, ts.code(newKey, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestAnAbandonedEnrollmentEnrollsNothing() {
	_, username, password := ts.newUser()

	abandonedKey, _ := ts.requireEnrollmentPrompt(ts.passPassword(username, password))

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	ts.NotEqual(abandonedKey, setupKey, "A new sign-in must start a new enrollment")
}

// A credential change after a setup started ends that setup: its code stores nothing, and the sign-in is shown a
// new QR code with FET-1150, as when the setup expires.
func (ts *TOTPAuthFlowTestSuite) TestACredentialChangeEndsAnOpenSetup() {
	userID, username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)

	newPassword := "Totp-Test-Password-2!"
	ts.Require().NoError(testutils.UpdateUserCredentials(userID, map[string]string{"password": newPassword}),
		"Failed to change the password")

	step = ts.submitCode(step, ts.code(setupKey, 0))
	ts.requireRefused(step, "FET-1150")
	newKey, _ := ts.requireEnrollmentPrompt(step)
	ts.NotEqual(setupKey, newKey, "A setup started before the change must not be finished")

	// Nothing was stored, so the next sign-in, with the new password, sets the app up again.
	ts.requireEnrollmentPrompt(ts.passPassword(username, newPassword))
}

func (ts *TOTPAuthFlowTestSuite) TestAnIdentifiedUserCannotSignInWithACodeAlone() {
	_, username, password := ts.newUser()

	step, err := common.InitiateAuthenticationFlow(ts.identifyAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"username": username},
		"action_username", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the username")

	// The challenge fails before reading anything and ends the sign-in, without a QR code or a code prompt.
	ts.Require().Equal("ERROR", step.FlowStatus, "A code must not be the only factor: %+v", step)
	ts.Require().NotNil(step.Error, "A code must not be the only factor: %+v", step)
	ts.Equal("FET-1149", step.Error.Code)
	ts.Empty(step.Assertion)
	ts.NotContains(step.Data.AdditionalData, "totpSecret", "No enrollment may start without a first factor")

	// Nothing was enrolled, so a sign-in with the password still sets the app up.
	ts.requireEnrollmentPrompt(ts.passPassword(username, password))
}

// A flow that asks for a code without the challenge cannot sign in a user who has no app, and sets none up.
func (ts *TOTPAuthFlowTestSuite) TestAVerifyStepRefusesAUserWithoutTheApp() {
	_, username, password := ts.newUser()

	step := ts.passPasswordAt(ts.verifyOnlyAppID, "action_credentials", username, password)
	ts.Require().Equal(testutils.TOTPCodeAction, step.Data.Actions[0].Ref, "The code prompt must be shown")
	step = ts.submitCode(step, "123456")

	ts.Require().Equal("ERROR", step.FlowStatus, "A user without an app must not sign in: %+v", step)
	ts.Empty(step.Assertion)
	ts.NotContains(step.Data.AdditionalData, "totpSecret", "A verify step must not set an app up")

	// Nothing was enrolled, so a sign-in through the challenge still sets the app up.
	ts.requireEnrollmentPrompt(ts.passPassword(username, password))
}

// A flow that reaches the register step with no pending enrollment starts one, and its first code sets the app up.
func (ts *TOTPAuthFlowTestSuite) TestARegisterStepWithoutAPendingEnrollmentStartsOne() {
	_, username, password := ts.newUser()

	step := ts.passPasswordAt(ts.registerOnlyAppID, "action_credentials", username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	testutils.AwaitTOTPStepMargin()
	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))

	// The app is set up, so a sign-in through the challenge asks for a code.
	ts.requireCodePrompt(ts.passPassword(username, password))
}
