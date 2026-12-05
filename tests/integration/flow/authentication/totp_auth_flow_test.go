// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// AuthenticatorTOTP is the authenticator an authenticator app sign-in records in the assertion.
	AuthenticatorTOTP = "TOTPAuthenticator"

	// totpEnrollmentMaxAttempts and totpEnrollmentValiditySeconds are the enrollment limits in default.json.
	totpEnrollmentMaxAttempts     = 5
	totpEnrollmentValiditySeconds = 300

	totpEnrollAction = "action_totp_enroll"
	totpCodeAction   = "action_totp"
	totpPasswordFlow = "auth_flow_totp_test"
)

var (
	totpTestOU = testutils.OrganizationUnit{
		Handle:      "totp-auth-test-ou",
		Name:        "TOTP Auth Test OU",
		Description: "Organization unit for authenticator app sign-in tests",
	}

	totpUserType = testutils.UserType{
		Handle:      "totp_user",
		DisplayName: "TOTP User",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
		},
	}

	totpCodeInput = map[string]interface{}{
		"ref": "input_totp", "identifier": "totp", "type": "OTP_INPUT", "required": true,
	}
)

// totpTailNodes are the authenticator app step and what follows it. The step shows the enrollment prompt
// while the user is setting up the app, and the code prompt otherwise.
func totpTailNodes() []map[string]interface{} {
	return []map[string]interface{}{
		{
			"id":           "totp_auth",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "TOTPAuthExecutor", "mode": "verify"},
			"onSuccess":    "auth_assert",
			"onIncomplete": "prompt_totp_enroll",
		},
		{
			"id":   "prompt_totp_enroll",
			"type": "PROMPT",
			"condition": map[string]interface{}{
				"key": "{{ctx(totpEnrolling)}}", "value": "true", "onSkip": "prompt_totp",
			},
			"prompts": []map[string]interface{}{{
				"inputs": []map[string]interface{}{totpCodeInput},
				"action": map[string]interface{}{"ref": totpEnrollAction, "nextNode": "totp_auth"},
			}},
		},
		{
			"id":   "prompt_totp",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{{
				"inputs": []map[string]interface{}{totpCodeInput},
				"action": map[string]interface{}{"ref": totpCodeAction, "nextNode": "totp_auth"},
			}},
		},
		{
			"id":        "auth_assert",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
			"onSuccess": "end",
		},
		{"id": "end", "type": "END"},
	}
}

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
			"onSuccess":    "totp_auth",
			"onIncomplete": "prompt_credentials",
		},
	}
	return testutils.Flow{
		Name:     "TOTP After Password Flow Test",
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes:    append(nodes, totpTailNodes()...),
	}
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
			"onSuccess": "totp_auth",
		},
	}
	return testutils.Flow{
		Name:     "TOTP After Identify Flow Test",
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes:    append(nodes, totpTailNodes()...),
	}
}

type TOTPAuthFlowTestSuite struct {
	suite.Suite
	config        *common.TestSuiteConfig
	entityTypeID  string
	appID         string
	identifyAppID string
	userSequence  int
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
		"totp_auth_flow_test_client")
	ts.identifyAppID = ts.createApp(totpAfterIdentifyFlow("auth_flow_totp_identify_test"),
		"TOTP Identify Flow Test Application", "totp_identify_flow_test_client")
}

func (ts *TOTPAuthFlowTestSuite) TearDownSuite() {
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to cleanup users during teardown: %v", err)
	}
	for _, appID := range []string{ts.appID, ts.identifyAppID} {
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
	if totpTestOU.ID != "" {
		if err := testutils.DeleteOrganizationUnit(totpTestOU.ID); err != nil {
			ts.T().Logf("Failed to delete organization unit during teardown: %v", err)
		}
	}
}

// createApp creates the flow and an application in the test organization unit that signs in with it.
func (ts *TOTPAuthFlowTestSuite) createApp(flow testutils.Flow, name, clientID string) string {
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "Failed to create flow %s", flow.Handle)
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      totpTestOU.ID,
		Name:                      name,
		Description:               "Application for testing authenticator app sign-in",
		IsRegistrationFlowEnabled: false,
		ClientID:                  clientID,
		ClientSecret:              clientID + "_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{totpUserType.Handle},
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
func (ts *TOTPAuthFlowTestSuite) newUser() (string, string) {
	ts.userSequence++
	username := common.GenerateUniqueUsername(fmt.Sprintf("totpuser%d", ts.userSequence))
	password := "Totp-Test-Password-1!"
	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID:       totpTestOU.ID,
		Type:       totpUserType.Handle,
		Attributes: json.RawMessage(fmt.Sprintf(`{"username": %q, "password": %q}`, username, password)),
	})
	ts.Require().NoError(err, "Failed to create test user")
	ts.config.CreatedUserIDs = append(ts.config.CreatedUserIDs, userIDs...)
	return username, password
}

// passPassword starts a sign-in and passes the password, returning the authenticator app prompt.
func (ts *TOTPAuthFlowTestSuite) passPassword(username, password string) *common.FlowStep {
	step, err := common.InitiateAuthenticationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")

	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": username, "password": password}, "action_credentials", step.ChallengeToken)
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
	ts.Require().Equal(totpEnrollAction, step.Data.Actions[0].Ref, "The enrollment prompt must be shown")

	setupKey := step.Data.AdditionalData["totpManualKey"]
	ts.Require().NotEmpty(setupKey, "The prompt must carry the setup key")
	uri := step.Data.AdditionalData["totpUri"]
	ts.Require().Regexp(`^otpauth://totp/`, uri, "The prompt must carry the otpauth URI")
	ts.Require().Contains(uri, "secret="+setupKey, "The URI and the setup key must hold the same secret")

	expiresIn, err := strconv.Atoi(step.Data.AdditionalData["totpExpiresIn"])
	ts.Require().NoError(err, "The prompt must say how long the QR code lasts")
	ts.Require().Positive(expiresIn)
	ts.Require().LessOrEqual(expiresIn, totpEnrollmentValiditySeconds)
	return setupKey, expiresIn
}

// requireCodePrompt checks the step asks an enrolled user for a code, without a QR code.
func (ts *TOTPAuthFlowTestSuite) requireCodePrompt(step *common.FlowStep) {
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The code prompt must be shown: %+v", step)
	ts.Require().Equal(totpCodeAction, step.Data.Actions[0].Ref, "The code prompt must be shown")
	ts.Require().NotContains(step.Data.AdditionalData, "totpUri", "An enrolled user must not be shown a QR code")
	ts.Require().NotContains(step.Data.AdditionalData, "totpManualKey",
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

// enroll signs the user in once, setting up the app with the previous step's code, so a code for the
// current step is still unused. It returns the setup key.
// enroll sets the app up for the user with the previous step's code, so the current step has no accepted code
// yet, and returns the setup key and the code it submitted.
func (ts *TOTPAuthFlowTestSuite) enroll(username, password string) (string, string) {
	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	testutils.AwaitTOTPStepMargin()
	code := ts.code(setupKey, -1)
	ts.requireSignedIn(ts.submitCode(step, code))
	return setupKey, code
}

// oldKeyCode returns the current code of oldKey, waiting for another time step while it equals a code newKey
// accepts, so a refused old key is never hidden by two secrets showing the same digits.
func (ts *TOTPAuthFlowTestSuite) oldKeyCode(oldKey, newKey string) string {
	for {
		testutils.AwaitTOTPStepMargin()
		code := ts.code(oldKey, 0)
		if code != ts.code(newKey, 0) && code != ts.code(newKey, -1) {
			return code
		}
		testutils.AwaitNextTOTPStep()
	}
}

func (ts *TOTPAuthFlowTestSuite) TestAUserWithoutTheAppSetsItUpAndSignsIn() {
	username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	uri := step.Data.AdditionalData["totpUri"]

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))

	// The code prompt names the entry by the issuer the QR code added it with.
	codePrompt := ts.passPassword(username, password)
	ts.requireCodePrompt(codePrompt)
	issuer := codePrompt.Data.AdditionalData["totpIssuer"]
	ts.Require().NotEmpty(issuer, "The code prompt must name the authenticator app entry")
	ts.Contains(uri, "&issuer="+strings.ReplaceAll(url.QueryEscape(issuer), "+", "%20")+"&",
		"The code prompt must name the issuer the app was added with")
}

func (ts *TOTPAuthFlowTestSuite) TestAnEnrolledUserSignsInWithACode() {
	username, password := ts.newUser()
	setupKey, _ := ts.enroll(username, password)

	testutils.AwaitTOTPStepMargin()
	step := ts.passPassword(username, password)
	ts.requireCodePrompt(step)

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestACodeFromThePreviousStepIsAccepted() {
	username, password := ts.newUser()
	setupKey, _ := ts.enroll(username, password)

	// The enrollment accepted the step before the current one. Once a new step starts, the step that was
	// current is the previous one and has no accepted code yet.
	testutils.AwaitNextTOTPStep()
	testutils.AwaitTOTPStepMargin()
	step := ts.passPassword(username, password)

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, -1)))
}

func (ts *TOTPAuthFlowTestSuite) TestAUsedCodeIsRefused() {
	username, password := ts.newUser()
	setupKey, enrollmentCode := ts.enroll(username, password)

	ts.requireRefused(ts.submitCode(ts.passPassword(username, password), enrollmentCode), "FET-1145")

	testutils.AwaitTOTPStepMargin()
	current := ts.code(setupKey, 0)
	ts.requireSignedIn(ts.submitCode(ts.passPassword(username, password), current))
	ts.requireRefused(ts.submitCode(ts.passPassword(username, password), current), "FET-1145")
}

func (ts *TOTPAuthFlowTestSuite) TestAWrongCodeAsksAgain() {
	username, password := ts.newUser()
	setupKey, _ := ts.enroll(username, password)

	testutils.AwaitTOTPStepMargin()
	step := ts.submitCode(ts.passPassword(username, password), ts.wrongCode(setupKey))
	ts.requireRefused(step, "FET-1145")
	ts.requireCodePrompt(step)

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestAWrongEnrollmentCodeShowsTheSameQRCode() {
	username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, expiresIn := ts.requireEnrollmentPrompt(step)
	uri := step.Data.AdditionalData["totpUri"]

	step = ts.submitCode(step, ts.wrongCode(setupKey))
	ts.requireRefused(step, "FET-1145")
	shownAgain, expiresInAgain := ts.requireEnrollmentPrompt(step)
	ts.Equal(setupKey, shownAgain, "A wrong code must show the same setup key")
	ts.Equal(uri, step.Data.AdditionalData["totpUri"], "A wrong code must show the same QR code")
	ts.LessOrEqual(expiresInAgain, expiresIn, "Showing the QR code again must not extend it")

	ts.requireSignedIn(ts.submitCode(step, ts.code(setupKey, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestTheAttemptLimitStartsANewEnrollment() {
	username, password := ts.newUser()
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)

	for attempt := 1; attempt < totpEnrollmentMaxAttempts; attempt++ {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
		ts.requireRefused(step, "FET-1145")
		shownAgain, _ := ts.requireEnrollmentPrompt(step)
		ts.Require().Equal(setupKey, shownAgain, "Wrong code %d must show the same setup key", attempt)
	}

	step = ts.submitCode(step, ts.wrongCode(setupKey))
	ts.requireRefused(step, "FET-1147")
	newKey, _ := ts.requireEnrollmentPrompt(step)
	ts.Require().NotEqual(setupKey, newKey, "The last wrong code must start a new enrollment")

	step = ts.submitCode(step, ts.oldKeyCode(setupKey, newKey))
	ts.requireRefused(step, "FET-1145")
	ts.requireSignedIn(ts.submitCode(step, ts.code(newKey, 0)))
}

func (ts *TOTPAuthFlowTestSuite) TestAnAbandonedEnrollmentEnrollsNothing() {
	username, password := ts.newUser()

	abandonedKey, _ := ts.requireEnrollmentPrompt(ts.passPassword(username, password))

	step := ts.passPassword(username, password)
	setupKey, _ := ts.requireEnrollmentPrompt(step)
	ts.NotEqual(abandonedKey, setupKey, "A new sign-in must start a new enrollment")
}

func (ts *TOTPAuthFlowTestSuite) TestAnIdentifiedUserCannotSignInWithACodeAlone() {
	username, password := ts.newUser()

	step, err := common.InitiateAuthenticationFlow(ts.identifyAppID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"username": username},
		"action_username", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the username")

	ts.Require().Equal("ERROR", step.FlowStatus, "A code must not be the only factor: %+v", step)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1146", step.Error.Code)
	ts.Empty(step.Assertion)
	ts.NotContains(step.Data.AdditionalData, "totpManualKey", "No enrollment may start without a first factor")

	// Nothing was enrolled, so a sign-in with the password still sets the app up.
	ts.requireEnrollmentPrompt(ts.passPassword(username, password))
}
