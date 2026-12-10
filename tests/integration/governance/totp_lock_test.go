// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package governance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	totpEnrollAction = "action_totp_enroll"
	totpCodeAction   = "action_totp"

	// totpEnrollmentMaxAttempts is the enrollment attempt limit in default.json.
	totpEnrollmentMaxAttempts = 5
)

var totpCodeInput = flowInput("input_totp", "totp", "OTP_INPUT")

// TOTPLockTestSuite checks that wrong authenticator app codes lock only the authenticator app method, and
// that wrong codes while setting the app up lock nothing.
type TOTPLockTestSuite struct {
	suite.Suite
	users *userFixture
	appID string
}

func TestTOTPLockTestSuite(t *testing.T) {
	suite.Run(t, new(TOTPLockTestSuite))
}

func (ts *TOTPLockTestSuite) SetupSuite() {
	t := ts.T()
	applyPolicy(t, longRungLockoutPolicy())

	ts.users = newUserFixture(t, "totp", testutils.UserType{Schema: credentialsSchema(nil)})

	flowID, err := testutils.CreateFlow(totpSignInFlow())
	ts.Require().NoError(err, "failed to create the authenticator app sign-in flow")
	cleanupFlow(t, flowID)

	ts.appID, err = testutils.CreateApplication(testutils.Application{
		OUID:             ts.users.ouID,
		Name:             "Governance TOTP App",
		Description:      "Application the authenticator app lock tests sign in through",
		ClientID:         "governance_totp_client",
		ClientSecret:     "governance_totp_secret",
		RedirectURIs:     []string{"http://localhost:3000/callback"},
		AllowedUserTypes: []string{ts.users.userType},
		AuthFlowID:       flowID,
	})
	ts.Require().NoError(err, "failed to create the authenticator app sign-in application")
	cleanupApplication(t, ts.appID)
}

// totpSignInFlow checks the password and then an authenticator app code, setting the app up first for a user
// who has none.
func totpSignInFlow() testutils.Flow {
	return testutils.Flow{
		Name:     "Governance TOTP sign-in flow",
		FlowType: "AUTHENTICATION",
		Handle:   "governance_totp_sign_in_flow",
		Nodes: []map[string]interface{}{
			startNode("prompt_credentials"),
			promptNode("prompt_credentials", signInAction, "credentials_auth", usernameInput, passwordInput),
			withExecutorInputs(taskNode("credentials_auth", "CredentialsAuthExecutor", "", "totp_challenge",
				map[string]interface{}{"onIncomplete": "prompt_credentials"}), usernameInput, passwordInput),
			taskNode("totp_challenge", "TOTPAuthExecutor", "challenge", "prompt_totp",
				map[string]interface{}{"onIncomplete": "prompt_totp_enroll"}),
			taskNode("totp_verify", "TOTPAuthExecutor", "verify", "auth_assert",
				map[string]interface{}{"onIncomplete": "prompt_totp"}),
			promptNode("prompt_totp", totpCodeAction, "totp_verify", totpCodeInput),
			taskNode("totp_register", "TOTPAuthExecutor", "register", "auth_assert",
				map[string]interface{}{"onIncomplete": "prompt_totp_enroll"}),
			promptNode("prompt_totp_enroll", totpEnrollAction, "totp_register", totpCodeInput),
			taskNode("auth_assert", "AuthAssertExecutor", "", "end", nil),
			endNode(),
		},
	}
}

// passPassword starts a sign-in and passes the password, returning the step after it.
func (ts *TOTPLockTestSuite) passPassword(username, password string) *common.FlowStep {
	step, err := common.InitiateAuthenticationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err, "failed to start the sign-in")
	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": username, "password": password}, signInAction, step.ChallengeToken)
	ts.Require().NoError(err, "failed to submit the password")
	return step
}

// submitCode submits a code at the prompt the step shows.
func (ts *TOTPLockTestSuite) submitCode(step *common.FlowStep, code string) *common.FlowStep {
	ts.Require().Len(step.Data.Actions, 1, "the step must be a code prompt: %+v", step)
	next, err := common.CompleteFlow(step.ExecutionID, map[string]string{"totp": code},
		step.Data.Actions[0].Ref, step.ChallengeToken)
	ts.Require().NoError(err, "failed to submit the code")
	return next
}

// wrongCode returns a code that matches no step near now.
func (ts *TOTPLockTestSuite) wrongCode(setupKey string) string {
	code, err := testutils.WrongTOTPCode(setupKey, time.Now())
	ts.Require().NoError(err)
	return code
}

// enroll sets the app up for the user with the previous step's code, so the current step has no accepted code
// yet, and returns the setup key and the code it submitted.
func (ts *TOTPLockTestSuite) enroll(username, password string) (string, string) {
	step := ts.passPassword(username, password)
	setupKey := step.Data.AdditionalData["totpManualKey"]
	ts.Require().NotEmpty(setupKey, "a user without the app must be shown the setup key: %+v", step)

	testutils.AwaitTOTPStepMargin()
	code, err := testutils.TOTPCode(setupKey, time.Now().Add(-testutils.TOTPPeriod))
	ts.Require().NoError(err)
	ts.Require().Equal("COMPLETE", ts.submitCode(step, code).FlowStatus, "the enrollment must complete")
	return setupKey, code
}

// unusedCode returns the current code, waiting for another time step while it has the digits of the used code,
// which the server refuses even without a lock.
func (ts *TOTPLockTestSuite) unusedCode(setupKey, used string) string {
	for {
		testutils.AwaitTOTPStepMargin()
		code, err := testutils.TOTPCode(setupKey, time.Now())
		ts.Require().NoError(err)
		if code != used {
			return code
		}
		testutils.AwaitNextTOTPStep()
	}
}

func (ts *TOTPLockTestSuite) TestWrongCodesLockOnlyTheApp() {
	userID, username, password := ts.users.newUser(ts.T(), "code_lock", nil)
	setupKey, enrollmentCode := ts.enroll(username, password)

	step := ts.passPassword(username, password)
	for i := range lockThreshold {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
		ts.Require().Equal("INCOMPLETE", step.FlowStatus, "wrong code %d must be refused at the prompt", i+1)
		ts.Require().NotNil(step.Error, "wrong code %d must say why", i+1)
		ts.Require().Equal("FET-1145", step.Error.Code, "wrong code %d", i+1)
	}
	ts.Require().Equal([]string{"totp"}, readStatus(ts.T(), userID).lockedMethods(),
		"only the authenticator app method may be locked")

	// A correct, unused code is refused with the lock stated while the lock lasts.
	held := ts.submitCode(step, ts.unusedCode(setupKey, enrollmentCode))
	requireStatedFlowLock(ts.T(), held)
	ts.Empty(held.Assertion, "a held code must not sign in")

	// A new sign-in passes the password and stops at the held app step.
	requireStatedFlowLock(ts.T(), ts.passPassword(username, password))
	ts.True(authenticate(ts.T(), "username", username, password).succeeded(),
		"the password must still authenticate while the app is locked")
}

func (ts *TOTPLockTestSuite) TestWrongEnrollmentCodesLockNothing() {
	userID, username, password := ts.users.newUser(ts.T(), "enroll_no_lock", nil)
	testutils.AwaitTOTPStepMargin()

	step := ts.passPassword(username, password)
	setupKey := step.Data.AdditionalData["totpManualKey"]
	ts.Require().NotEmpty(setupKey, "a user without the app must be shown the setup key: %+v", step)
	ts.Require().Greater(totpEnrollmentMaxAttempts-1, lockThreshold,
		"the test needs more wrong enrollment codes than the lock threshold")

	for i := range totpEnrollmentMaxAttempts - 1 {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
		ts.Require().NotNil(step.Error, "wrong enrollment code %d must be refused", i+1)
		ts.Require().Equal("FET-1145", step.Error.Code, "wrong enrollment code %d", i+1)
	}
	ts.Equal("ACTIVE", readStatus(ts.T(), userID).Value, "wrong enrollment codes must lock nothing")

	code, err := testutils.TOTPCode(setupKey, time.Now())
	ts.Require().NoError(err)
	ts.Equal("COMPLETE", ts.submitCode(step, code).FlowStatus, "the enrollment must still complete")
}
