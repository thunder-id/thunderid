// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package governance

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// TOTPLockTestSuite checks that wrong authenticator app codes lock only the authenticator app method, that
// wrong codes while setting the app up lock nothing, and that removing the app releases its lock.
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
		Nodes: append([]map[string]interface{}{
			startNode("prompt_credentials"),
			promptNode("prompt_credentials", signInAction, "credentials_auth", usernameInput, passwordInput),
			withExecutorInputs(taskNode("credentials_auth", "CredentialsAuthExecutor", "", "totp_challenge",
				map[string]interface{}{"onIncomplete": "prompt_credentials"}), usernameInput, passwordInput),
		}, testutils.TOTPFlowNodes()...),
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
	setupKey := step.Data.AdditionalData["totpSecret"]
	ts.Require().NotEmpty(setupKey, "a user without the app must be shown the setup key: %+v", step)

	testutils.AwaitTOTPStepMargin()
	code, err := testutils.TOTPCode(setupKey, time.Now().Add(-testutils.TOTPPeriod))
	ts.Require().NoError(err)
	ts.Require().Equal("COMPLETE", ts.submitCode(step, code).FlowStatus, "the enrollment must complete")
	return setupKey, code
}

// unusedCode returns the current code that is not the used code, which the server refuses even without a lock.
func (ts *TOTPLockTestSuite) unusedCode(setupKey, used string) string {
	code, err := testutils.UnusedTOTPCode(setupKey, used, 0)
	ts.Require().NoError(err)
	return code
}

func (ts *TOTPLockTestSuite) TestWrongCodesLockOnlyTheApp() {
	userID, username, password := ts.users.newUser(ts.T(), "code_lock", nil)
	setupKey, enrollmentCode := ts.enroll(username, password)

	step := ts.passPassword(username, password)
	for i := range lockThreshold {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
		ts.Require().Equal("INCOMPLETE", step.FlowStatus, "wrong code %d must be refused at the prompt", i+1)
		ts.Require().NotNil(step.Error, "wrong code %d must say why", i+1)
		ts.Require().Equal("FET-1148", step.Error.Code, "wrong code %d", i+1)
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
	setupKey := step.Data.AdditionalData["totpSecret"]
	ts.Require().NotEmpty(setupKey, "a user without the app must be shown the setup key: %+v", step)
	ts.Require().Greater(testutils.TOTPEnrollmentMaxAttempts-1, lockThreshold,
		"the test needs more wrong enrollment codes than the lock threshold")

	for i := range testutils.TOTPEnrollmentMaxAttempts - 1 {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
		ts.Require().NotNil(step.Error, "wrong enrollment code %d must be refused", i+1)
		ts.Require().Equal("FET-1148", step.Error.Code, "wrong enrollment code %d", i+1)
	}
	ts.Equal("ACTIVE", readStatus(ts.T(), userID).Value, "wrong enrollment codes must lock nothing")

	code, err := testutils.TOTPCode(setupKey, time.Now())
	ts.Require().NoError(err)
	ts.Equal("COMPLETE", ts.submitCode(step, code).FlowStatus, "the enrollment must still complete")
}

// The user removes the locked app with a token from a password sign-in, and the next sign-in sets up a new app
// instead of stopping at the held step.
func (ts *TOTPLockTestSuite) TestRemovingTheAppReleasesItsLock() {
	userID, username, password := ts.users.newUser(ts.T(), "removal_release", nil)
	setupKey, _ := ts.enroll(username, password)
	step := ts.passPassword(username, password)
	for range lockThreshold {
		step = ts.submitCode(step, ts.wrongCode(setupKey))
	}
	ts.Require().Equal([]string{"totp"}, readStatus(ts.T(), userID).lockedMethods(),
		"wrong codes must lock the authenticator app method")

	token, err := testutils.ObtainAccessTokenWithPassword(ts.users.signInClientID, testutils.OUSignInRedirectURI,
		"openid", username, password, true)
	ts.Require().NoError(err, "the password must still sign the user in")
	req, err := http.NewRequest(http.MethodDelete, testServerURL+"/users/me/totp", nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetHTTPClientWithToken(token.AccessToken).Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	ts.Require().Equal(http.StatusNoContent, resp.StatusCode, "the user must remove the app")

	ts.Empty(readStatus(ts.T(), userID).lockedMethods(), "removing the app must release its lock")
	ts.NotEmpty(ts.passPassword(username, password).Data.AdditionalData["totpSecret"],
		"the next sign-in must set up a new app")
}
