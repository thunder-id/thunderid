// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sso

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// applicationSuspendFlowHandle and applicationUnsuspendFlowHandle are the shipped flows that place and lift an
	// application's suspension.
	applicationSuspendFlowHandle   = "default-application-suspend-flow"
	applicationUnsuspendFlowHandle = "default-application-unsuspend-flow"

	// resetPassword is the password a reset or a change sets.
	resetPassword = "Reset-Secret-29!" //nolint:gosec // test credential

	// The actions the recovery flow's prompts submit.
	submitUsernameAction = "action_submit_username"
	submitPasswordAction = "action_submit_password"
)

// recoveryFlow is a forgotten password's reset: it identifies the account by username and sets the new password. It
// proves nothing, which is enough to reach the credential change.
var recoveryFlow = testutils.Flow{
	Name:     "SSO Account Events Recovery Flow",
	FlowType: "RECOVERY",
	Handle:   "sso-account-events-recovery",
	Nodes: []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "prompt_username"},
		{
			"id":   "prompt_username",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{{
				"inputs": []map[string]interface{}{
					{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
				},
				"action": map[string]interface{}{"ref": submitUsernameAction, "nextNode": "identify_user"},
			}},
		},
		{
			"id":   "identify_user",
			"type": "TASK_EXECUTION",
			"executor": map[string]interface{}{
				"name": "IdentifyingExecutor",
				"mode": "identify",
				"inputs": []map[string]interface{}{
					{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
				},
			},
			"onSuccess": "prompt_new_password",
		},
		{
			"id":   "prompt_new_password",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{{
				"inputs": []map[string]interface{}{
					{"ref": "input_new_password", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
				},
				"action": map[string]interface{}{"ref": submitPasswordAction, "nextNode": "set_credential"},
			}},
		},
		{
			"id":        "set_credential",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "CredentialSetter"},
			"onSuccess": "recovery_complete",
		},
		{"id": "recovery_complete", "type": "PROMPT", "next": "end"},
		{"id": "end", "type": "END"},
	},
}

// createRecoveryApplication creates an application on the suite's sign-in flow whose recovery flow resets a forgotten
// password, and deletes it and the flow when the test ends.
func (ts *SSOLogoutTestSuite) createRecoveryApplication() string {
	ts.T().Helper()

	flowID, err := testutils.CreateFlow(recoveryFlow)
	ts.Require().NoError(err, "failed to create the recovery flow")
	ts.T().Cleanup(func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the recovery flow: %v", err)
		}
	})
	appID, err := testutils.CreateApplication(testutils.Application{
		Name:                  "SSOAccountEventsRecoveryApp",
		Description:           "Application a forgotten password is reset through",
		OUID:                  testOUID,
		IsRecoveryFlowEnabled: true,
		ClientID:              "sso_account_events_recovery_client",
		ClientSecret:          "sso_account_events_recovery_secret",
		RedirectURIs:          []string{redirectURI},
		AllowedUserTypes:      []string{testUserType.Handle},
		AuthFlowID:            ts.authFlowID,
		RecoveryFlowID:        flowID,
	})
	ts.Require().NoError(err, "failed to create the recovery application")
	// Registered after the flow's cleanup, so the application goes first.
	ts.T().Cleanup(func() { ts.deleteAppByID(appID) })
	return appID
}

// resetForgottenPassword runs the application's recovery flow for the user, with no session, to completion.
func (ts *SSOLogoutTestSuite) resetForgottenPassword(appID, username, newPassword string) {
	ts.T().Helper()

	step, err := common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().NoError(err, "failed to initiate the recovery flow")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus)
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"username": username},
		submitUsernameAction, step.ChallengeToken)
	ts.Require().NoError(err, "failed to submit the username")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "the recovery flow should ask for the new password")
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"password": newPassword},
		submitPasswordAction, step.ChallengeToken)
	ts.Require().NoError(err, "failed to submit the new password")
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the recovery flow should complete")
}

// changeOwnPassword changes the signed-in user's password through the self-service API, with their access token.
func (ts *SSOLogoutTestSuite) changeOwnPassword(accessToken, currentPassword, newPassword string) {
	ts.T().Helper()

	payload, err := json.Marshal(map[string]string{
		"name": "password", "currentValue": currentPassword, "newValue": newPassword,
	})
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/users/me/update-credentials",
		bytes.NewReader(payload))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	ts.Require().Equal(http.StatusNoContent, resp.StatusCode, "the password change failed: %s", string(body))
}

// runAdministrationFlow runs a shipped administration flow on the subject as the administrator, to completion.
func (ts *SSOLogoutTestSuite) runAdministrationFlow(handle, subject string) {
	ts.T().Helper()

	token, err := testutils.GetAccessToken()
	ts.Require().NoError(err, "the administrator must hold a token")
	flowID, err := testutils.GetFlowIDByHandle(handle, "ADMINISTRATION")
	ts.Require().NoError(err, "the %s flow must ship", handle)
	status, raw, err := testutils.ExecuteFlowRaw(nil, token,
		map[string]interface{}{"flowId": flowID, "inputs": map[string]string{"subject": subject}})
	ts.Require().NoError(err, "failed to execute %s", handle)
	ts.Require().Equal(http.StatusOK, status, "%s was refused: %s", handle, string(raw))
	var step struct {
		FlowStatus string `json:"flowStatus"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &step), string(raw))
	ts.Require().Equal("COMPLETE", step.FlowStatus, "%s did not complete: %s", handle, string(raw))
}

// tokenRequestStatus redeems the authorization code as the suite's client and returns the response status and body.
func (ts *SSOLogoutTestSuite) tokenRequestStatus(client *http.Client, code string) (int, string) {
	ts.T().Helper()

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirectURI)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/oauth2/token",
		strings.NewReader(form.Encode()))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(clientID, clientSecret)
	resp, err := client.Do(req)
	ts.Require().NoError(err, "token request failed")
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// participantCount returns how many rows record the application as a participant of the session.
func (ts *SSOLogoutTestSuite) participantCount(sessionID, appID string) string {
	ts.T().Helper()

	count, err := testutils.QueryRuntimeDB(fmt.Sprintf(
		`SELECT COUNT(*) FROM "SESSION_PARTICIPANT" WHERE SESSION_ID = '%s' AND APP_ID = '%s';`, sessionID, appID))
	ts.Require().NoError(err, "failed to query the runtime database")
	return count
}

// A forgotten password's reset ends every session of the user, since nobody signed in made it, and their tokens
// stop working.
func (ts *SSOLogoutTestSuite) TestAccountEvents_AForgottenPasswordResetEndsEverySession() {
	username := "sso_forgotten_password_user"
	ts.createUser(username)
	appID := ts.createRecoveryApplication()

	first := ts.newSessionClient()
	firstTokens := ts.loginTokens(first, username, "forgotten_1")
	second := ts.newSessionClient()
	ts.loginTokens(second, username, "forgotten_2")
	ts.Require().True(ts.ssoSatisfies(first, clientID, "forgotten_3"), "the first session must be live")

	ts.resetForgottenPassword(appID, username, resetPassword)

	ts.False(ts.ssoSatisfies(first, clientID, "forgotten_4"), "the reset ends the first session")
	ts.False(ts.ssoSatisfies(second, clientID, "forgotten_5"), "the reset ends the second session")
	ts.False(ts.introspectActive(first, firstTokens.AccessToken), "the reset revokes the user's tokens")
}

// A user who changes their password while signed in keeps the session they made the change from, so they aren't
// asked to sign in again, and every other session of theirs ends. The tokens issued before the change are revoked
// either way, as for any credential change; the session they keep issues new ones.
func (ts *SSOLogoutTestSuite) TestAccountEvents_ACredentialChangeKeepsTheSessionItWasMadeFrom() {
	username := "sso_change_password_user"
	ts.createUser(username)

	current := ts.newSessionClient()
	tokens := ts.loginTokens(current, username, "change_1")
	other := ts.newSessionClient()
	ts.loginTokens(other, username, "change_2")

	ts.changeOwnPassword(tokens.AccessToken, testPassword, resetPassword)

	ts.False(ts.ssoSatisfies(other, clientID, "change_3"), "the user's other session ends")
	ts.True(ts.ssoSatisfies(current, clientID, "change_4"), "the session the change was made from continues")
	ts.False(ts.introspectActive(current, tokens.AccessToken),
		"a token issued before the change is revoked, the caller's included")
}

// A sign-in that completed its flow before a password reset, but whose authorization code is created only after the
// reset's final cutoff, joined a session the reset ended, so the code gets no tokens. The subject criterion's cutoff
// doesn't reach a code created after it; the revoked token family of the ended session does.
func (ts *SSOLogoutTestSuite) TestAccountEvents_ASignInRedeemedAfterAResetGetsNoTokens() {
	username := "sso_reset_in_flight_user"
	userID := ts.createUser(username)

	client := ts.newSessionClient()
	authID, executionID := ts.authorize(client, "openid", "in_flight_1")
	initial := ts.flowExecute(client, map[string]interface{}{"executionId": executionID})
	step := ts.flowExecute(client, map[string]interface{}{
		"executionId":    executionID,
		"inputs":         map[string]string{"username": username, "password": testPassword},
		"action":         "action_001",
		"challengeToken": initial.ChallengeToken,
	})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the sign-in's flow should complete")

	ts.Require().NoError(testutils.UpdateUserCredentials(userID, map[string]string{"password": resetPassword}))
	// A code's creation time has second granularity while the cutoff is sub-second, and the comparison is at or before.
	time.Sleep(1100 * time.Millisecond)

	code, err := testutils.ExtractAuthorizationCode(ts.completeAuthorization(client, authID, step.Assertion))
	ts.Require().NoError(err, "the authorization code should still be issued")
	status, body := ts.tokenRequestStatus(client, code)
	ts.Equal(http.StatusBadRequest, status, "the code of an ended session's sign-in gets no tokens: %s", body)
	ts.Contains(body, "invalid_grant")
}

// Suspending an application detaches it from every session it signed in to and tells it through back-channel
// logout, while each session continues for the other applications in it.
func (ts *SSOLogoutTestSuite) TestAccountEvents_SuspendingAnApplicationDetachesAndNotifiesIt() {
	const (
		suspendedClientID     = "sso_suspended_app_client"
		suspendedClientSecret = "sso_suspended_app_secret" //nolint:gosec // test credential
	)
	username := "sso_suspended_app_user"
	ts.createUser(username)
	receiver := ts.newLogoutReceiver(http.StatusOK)
	appID := ts.createBackchannelApplication("SSOSuspendedApp", suspendedClientID, suspendedClientSecret,
		receiver.srv.URL+"/bcl")

	client := ts.newSessionClient()
	ts.loginTokens(client, username, "suspend_app_1")
	held := ts.joinSession(client, suspendedClientID, suspendedClientSecret, "suspend_app_2")
	idClaims, err := testutils.DecodeJWTPayloadMap(held.IDToken)
	ts.Require().NoError(err, "failed to decode the ID token")
	sessionID, _ := idClaims["sid"].(string)
	ts.Require().NotEmpty(sessionID, "the application must join the session for this test to mean anything")
	ts.Require().Equal("1", ts.participantCount(sessionID, appID))

	ts.runAdministrationFlow(applicationSuspendFlowHandle, appID)
	// Registered after the application's cleanup, so the suspension is lifted before the application is deleted.
	ts.T().Cleanup(func() { ts.runAdministrationFlow(applicationUnsuspendFlowHandle, appID) })

	got := receiver.await(ts, 1)
	ts.assertLogoutToken(got[0], suspendedClientID, held.IDToken)
	ts.Equal("0", ts.participantCount(sessionID, appID), "the suspended application is detached from the session")
	ts.True(ts.ssoSatisfies(client, clientID, "suspend_app_3"),
		"the session continues for the application that is still active")
}
