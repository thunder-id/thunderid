// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// pinCredential is the PIN a user signs in with before they have a password.
	pinCredential = "48261937" //nolint:gosec // test credential
	// recoveredPassword is the password a recovery sets.
	recoveredPassword = "Recovered@Password123" //nolint:gosec // test credential

	recoveryUsernameAction = "action_submit_username"
	recoveryPasswordAction = "action_submit_password"
)

// stepsPlacement is where a sign-in flow runs the revocation steps.
type stepsPlacement string

const (
	// beforeSignIn runs the steps first, before anyone signed in.
	beforeSignIn stepsPlacement = "before the sign-in"
	// beforeSession runs the steps after the credential step and before the Session node.
	beforeSession stepsPlacement = "before the session step"
	// afterSession runs the steps after the Session node, so a sign-in that reuses a session reaches them too.
	afterSession stepsPlacement = "after the session step"
)

var (
	// pinUserType declares a PIN beside the password, so a user can sign in before they have a password.
	pinUserType = testutils.UserType{
		Handle:           "session-api-pin-person",
		DisplayName:      "Session API PIN Person",
		SystemAttributes: &testutils.UserTypeSystemAttributes{Display: "username"},
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
			"pin":      map[string]interface{}{"type": "string", "credential": true},
			"email":    map[string]interface{}{"type": "string"},
		},
	}

	pinInputs = []map[string]interface{}{
		{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"ref": "input_003", "identifier": "pin", "type": "PASSWORD_INPUT", "required": true},
	}
	usernameInputs    = []map[string]interface{}{credentialInputs[0]}
	newPasswordInputs = []map[string]interface{}{credentialInputs[1]}
)

// taskNode runs the executor, with its inputs when given, and continues to next.
func taskNode(id, executor, next string, inputs []map[string]interface{}) map[string]interface{} {
	exec := map[string]interface{}{"name": executor}
	if inputs != nil {
		exec["inputs"] = inputs
	}
	return map[string]interface{}{"id": id, "type": "TASK_EXECUTION", "executor": exec, "onSuccess": next}
}

// promptNode asks for the inputs and continues to next on the action.
func promptNode(id, action, next string, inputs []map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"id": id, "type": "PROMPT", "prompts": []map[string]interface{}{{
		"inputs": inputs, "action": map[string]interface{}{"ref": action, "nextNode": next},
	}}}
}

// revocationChain runs the revocation executors in order, the last continuing to next. The token step revokes.
func revocationChain(next string, executors ...string) []map[string]interface{} {
	nodes := make([]map[string]interface{}, len(executors))
	for i, name := range executors {
		after := next
		if i+1 < len(executors) {
			after = fmt.Sprintf("revoke_%d", i+1)
		}
		mode := ""
		if name == revokeTokensExecutor {
			mode = "revoke"
		}
		nodes[i] = revocationNode(fmt.Sprintf("revoke_%d", i), name, mode, after)
	}
	return nodes
}

// signInFlowWithSteps is the suite's sign-in flow with the revocation executors placed as given.
func signInFlowWithSteps(handle string, placement stepsPlacement, executors ...string) testutils.Flow {
	startNext, credentialsNext, sessionNext := "sso_check", "session_main", "authorization_check"
	var steps []map[string]interface{}
	switch placement {
	case beforeSignIn:
		startNext, steps = "revoke_0", revocationChain("sso_check", executors...)
	case beforeSession:
		credentialsNext, steps = "revoke_0", revocationChain("session_main", executors...)
	case afterSession:
		sessionNext, steps = "revoke_0", revocationChain("authorization_check", executors...)
	}
	credentials := taskNode("credentials_auth", "CredentialsAuthExecutor", credentialsNext, credentialInputs)
	credentials["onIncomplete"] = "prompt_credentials"
	ssoCheck := taskNode("sso_check", "SSOCheckExecutor", "session_main", nil)
	ssoCheck["properties"] = map[string]interface{}{"checkpointRef": "session_main"}
	ssoCheck["onFailure"] = "prompt_credentials"
	nodes := []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": startNext},
		ssoCheck,
		promptNode("prompt_credentials", "action_001", "credentials_auth", credentialInputs),
		credentials,
		taskNode("session_main", "SessionExecutor", sessionNext, nil),
		taskNode("authorization_check", "AuthorizationExecutor", "auth_assert", nil),
		taskNode("auth_assert", "AuthAssertExecutor", "end", nil),
	}
	nodes = append(append(nodes, steps...), map[string]interface{}{"id": "end", "type": "END"})
	return testutils.Flow{Name: handle, FlowType: "AUTHENTICATION", Handle: handle, Nodes: nodes}
}

// createFlowForTest creates the flow and deletes it when the test ends.
func (ts *SessionAPITestSuite) createFlowForTest(flow testutils.Flow) string {
	ts.T().Helper()

	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "the flow management API must accept %s", flow.Handle)
	ts.T().Cleanup(func() { ts.logCleanup("flow", flowID, testutils.DeleteFlow) })
	return flowID
}

// signInRevocationApp creates an application whose sign-in flow runs the executors as placed, and returns its client
// ID. Each test gets its own, since a deleted application's client ID can't be reused within the same second.
func (ts *SessionAPITestSuite) signInRevocationApp(name string, placement stepsPlacement,
	executors ...string) string {
	ts.T().Helper()

	flowID := ts.createFlowForTest(signInFlowWithSteps("session_api_sign_in_"+name, placement, executors...))
	cID := "session_api_sign_in_" + name + "_client"
	appID := ts.createApplication("Session API Sign-In "+name, cID, clientSecret, flowID,
		[]string{"authorization_code", "refresh_token"})
	ts.T().Cleanup(func() { ts.logCleanup("application", appID, testutils.DeleteApplication) })
	return cID
}

// signInWith signs in as the client from the cookie jar the client holds, answering the prompt with the inputs when
// the flow asks, and returns the tokens. A sign-in that reuses a session completes without a prompt.
func (ts *SessionAPITestSuite) signInWith(client *http.Client, cID string, inputs map[string]string,
	state string) *testutils.TokenResponse {
	ts.T().Helper()

	authID, executionID := ts.authorize(client, cID, "openid", state)
	initial := ts.flowExecute(client, map[string]interface{}{"executionId": executionID})
	issued := initial.SessionData
	step := initial
	if initial.FlowStatus != flowStatusComplete {
		step = ts.flowExecute(client, map[string]interface{}{"executionId": executionID, "inputs": inputs,
			"action": "action_001", "challengeToken": initial.ChallengeToken})
		issued = append(issued, step.SessionData...)
	}
	ts.Require().Equal(flowStatusComplete, step.FlowStatus, "the sign-in should complete: %+v", step.Error)
	sessionData := make([]testutils.FlowSessionData, 0, len(issued))
	for _, session := range issued {
		sessionData = append(sessionData, session.FlowSessionData)
	}

	authzResponse, err := testutils.CompleteAuthorizationWithSessionData(client, authID, step.Assertion, sessionData)
	ts.Require().NoError(err, "the authorize callback failed")
	code, err := testutils.ExtractAuthorizationCode(authzResponse.RedirectURI)
	ts.Require().NoError(err, "failed to extract the authorization code")
	return ts.exchangeCode(client, cID, clientSecret, code)
}

// userSessionIDs returns the IDs of the user's live sessions an administrator lists.
func (ts *SessionAPITestSuite) userSessionIDs(userID string) []string {
	ts.T().Helper()

	var list testutils.SessionListView
	status, raw := ts.getSessions(testutils.GetHTTPClient(), "/sessions?userId="+url.QueryEscape(userID), &list)
	ts.Require().Equal(http.StatusOK, status, raw)
	ids := make([]string, 0, len(list.Sessions))
	for _, session := range list.Sessions {
		ids = append(ids, session.ID)
	}
	return ids
}

// A sign-in flow with both steps after its sign-in steps signs the user out of every earlier session and revokes the
// earlier tokens, keeps what this sign-in issues wherever the steps sit, and acts on nobody an input names.
func (ts *SessionAPITestSuite) TestSignInFlowRevokesEarlierSessionsAndTokens() {
	for i, placement := range []stepsPlacement{beforeSession, afterSession} {
		ts.Run(string(placement), func() {
			username := fmt.Sprintf("session_api_sign_in_both_user_%d", i)
			otherName := fmt.Sprintf("session_api_sign_in_both_other_%d", i)
			userID := ts.createUser(username)
			otherID := ts.createUser(otherName)
			cID := ts.signInRevocationApp(fmt.Sprintf("both_%d", i), placement,
				revokeTokensExecutor, revokeSessionsExecutor)
			first := ts.signIn(ts.newSessionClient(), username, "openid", "sign_in_both_1")
			second := ts.signIn(ts.newSessionClient(), username, "openid", "sign_in_both_2")
			other := ts.signIn(ts.newSessionClient(), otherName, "openid", "sign_in_both_3")
			ts.Require().Equal(2, ts.userSessionCount(userID))
			waitForNextSecond()

			now := ts.signInWith(ts.newSessionClient(), cID, map[string]string{"username": username,
				"password": testPassword, "subject": otherID, "userId": otherID}, "sign_in_both_4")

			ts.False(ts.introspectActive(first.AccessToken), "an earlier access token is revoked")
			ts.False(ts.introspectActive(first.RefreshToken), "an earlier refresh token is revoked")
			ts.False(ts.introspectActive(second.AccessToken), "the access token of another session is revoked")
			ts.False(ts.introspectActive(second.RefreshToken), "the refresh token of another session is revoked")
			ts.Equal(1, ts.userSessionCount(userID), "only the session of this sign-in remains")
			ts.True(ts.introspectActive(now.AccessToken), "the access token of this sign-in works")
			ts.NotEmpty(ts.refresh(cID, clientSecret, now.RefreshToken).AccessToken,
				"the refresh token of this sign-in works")
			ts.True(ts.introspectActive(other.AccessToken), "an input cannot name another user")
			ts.Equal(1, ts.userSessionCount(otherID), "an input cannot name another user")
		})
	}
}

// The token step alone revokes the earlier tokens and leaves the earlier sessions open.
func (ts *SessionAPITestSuite) TestSignInFlowRevokesTokensAlone() {
	const username = "session_api_sign_in_tokens_user"
	userID := ts.createUser(username)
	cID := ts.signInRevocationApp("tokens", beforeSession, revokeTokensExecutor)
	first := ts.signIn(ts.newSessionClient(), username, "openid", "sign_in_tokens_1")
	waitForNextSecond()

	now := ts.signInWith(ts.newSessionClient(), cID,
		map[string]string{"username": username, "password": testPassword}, "sign_in_tokens_2")

	ts.False(ts.introspectActive(first.AccessToken), "an earlier access token is revoked")
	ts.False(ts.introspectActive(first.RefreshToken), "an earlier refresh token is revoked")
	ts.Equal(2, ts.userSessionCount(userID), "the earlier session stays open")
	ts.True(ts.introspectActive(now.AccessToken), "the access token of this sign-in works")
}

// The session step alone ends the earlier sessions with the tokens issued through them, and keeps this sign-in's.
func (ts *SessionAPITestSuite) TestSignInFlowRevokesSessionsAlone() {
	const username = "session_api_sign_in_sessions_user"
	userID := ts.createUser(username)
	cID := ts.signInRevocationApp("sessions", afterSession, revokeSessionsExecutor)
	first := ts.signIn(ts.newSessionClient(), username, "openid", "sign_in_sessions_1")

	now := ts.signInWith(ts.newSessionClient(), cID,
		map[string]string{"username": username, "password": testPassword}, "sign_in_sessions_2")

	ts.False(ts.introspectActive(first.AccessToken), "a token issued through an ended session is revoked")
	ts.False(ts.introspectActive(first.RefreshToken), "its refresh token is revoked")
	ts.Equal(1, ts.userSessionCount(userID), "only the session of this sign-in remains")
	ts.True(ts.introspectActive(now.AccessToken), "the access token of this sign-in works")
	ts.NotEmpty(ts.refresh(cID, clientSecret, now.RefreshToken).AccessToken,
		"the refresh token of this sign-in works")
}

// A sign-in that reuses a session keeps it, and ends the user's other sessions.
func (ts *SessionAPITestSuite) TestSignInFlowKeepsTheSessionItReuses() {
	const username = "session_api_sign_in_reuse_user"
	userID := ts.createUser(username)
	cID := ts.signInRevocationApp("reuse", afterSession, revokeTokensExecutor, revokeSessionsExecutor)
	credentials := map[string]string{"username": username, "password": testPassword}
	browser := ts.newSessionClient()
	ts.signInWith(browser, cID, credentials, "sign_in_reuse_1")
	reused := ts.userSessionIDs(userID)
	ts.Require().Len(reused, 1)
	ts.signIn(ts.newSessionClient(), username, "openid", "sign_in_reuse_2")
	ts.Require().Equal(2, ts.userSessionCount(userID))
	waitForNextSecond()

	again := ts.signInWith(browser, cID, credentials, "sign_in_reuse_3")

	ts.Equal(reused, ts.userSessionIDs(userID), "the reused session remains and the other one ends")
	ts.True(ts.introspectActive(again.AccessToken), "the access token of this sign-in works")
}

// Steps that run before anyone signed in fail, and nothing is revoked.
func (ts *SessionAPITestSuite) TestSignInFlowStepsBeforeTheSignInFail() {
	const username = "session_api_sign_in_early_user"
	userID := ts.createUser(username)
	tokens := ts.signIn(ts.newSessionClient(), username, "openid", "sign_in_early_1")
	for i, executor := range []string{revokeTokensExecutor, revokeSessionsExecutor} {
		ts.Run(executor, func() {
			cID := ts.signInRevocationApp(fmt.Sprintf("early_%d", i), beforeSignIn, executor)
			client := ts.newSessionClient()
			_, executionID := ts.authorize(client, cID, "openid", "sign_in_early_2")

			step := ts.flowExecute(client, map[string]interface{}{"executionId": executionID})

			ts.Require().Equal(flowStatusError, step.FlowStatus)
			ts.Require().NotNil(step.Error, "the failure must be reported")
			ts.Equal(errCodeRevocationSubject, step.Error.Code)
		})
	}
	ts.True(ts.introspectActive(tokens.AccessToken), "a refused step revokes nothing")
	ts.Equal(1, ts.userSessionCount(userID), "a refused step ends no session")
}

// recoveryFlowWithSteps identifies the user, takes a new password and writes it, with the revocation executors
// before or after the write.
func recoveryFlowWithSteps(handle string, afterWrite bool, executors ...string) testutils.Flow {
	identifyNext, writeNext := "prompt_new_password", "recovery_complete"
	var steps []map[string]interface{}
	switch {
	case len(executors) == 0:
	case afterWrite:
		writeNext, steps = "revoke_0", revocationChain("recovery_complete", executors...)
	default:
		identifyNext, steps = "revoke_0", revocationChain("prompt_new_password", executors...)
	}
	identify := taskNode("identify_user", "IdentifyingExecutor", identifyNext, usernameInputs)
	identify["executor"].(map[string]interface{})["mode"] = "identify"
	nodes := []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "prompt_username"},
		promptNode("prompt_username", recoveryUsernameAction, "identify_user", usernameInputs),
		identify,
		promptNode("prompt_new_password", recoveryPasswordAction, "set_credential", newPasswordInputs),
		taskNode("set_credential", "CredentialSetter", writeNext, nil),
		{"id": "recovery_complete", "type": "PROMPT", "next": "end"},
	}
	nodes = append(append(nodes, steps...), map[string]interface{}{"id": "end", "type": "END"})
	return testutils.Flow{Name: handle, FlowType: "RECOVERY", Handle: handle, Nodes: nodes}
}

// pinSignInFlow signs a user in with their username and PIN, and records a session.
func pinSignInFlow(handle string) testutils.Flow {
	pinAuth := taskNode("pin_auth", "CredentialsAuthExecutor", "session_main", pinInputs)
	pinAuth["onIncomplete"] = "prompt_pin"
	ssoCheck := taskNode("sso_check", "SSOCheckExecutor", "session_main", nil)
	ssoCheck["properties"] = map[string]interface{}{"checkpointRef": "session_main"}
	ssoCheck["onFailure"] = "prompt_pin"
	return testutils.Flow{Name: handle, FlowType: "AUTHENTICATION", Handle: handle, Nodes: []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "sso_check"},
		ssoCheck,
		promptNode("prompt_pin", "action_001", "pin_auth", pinInputs),
		pinAuth,
		taskNode("session_main", "SessionExecutor", "auth_assert", nil),
		taskNode("auth_assert", "AuthAssertExecutor", "end", nil),
		{"id": "end", "type": "END"},
	}}
}

// createRecoveryApp creates an application that signs users of the type in with the sign-in flow and recovers them
// with the recovery flow, and returns its ID.
func (ts *SessionAPITestSuite) createRecoveryApp(name, cID, authFlowID, recoveryFlowID, userType string) string {
	ts.T().Helper()

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:                  name,
		Description:           "Application for the recovery revocation integration tests",
		OUID:                  testOUID,
		AuthFlowID:            authFlowID,
		RecoveryFlowID:        recoveryFlowID,
		IsRecoveryFlowEnabled: true,
		SignOutFlowID:         ts.signOutFlowID,
		AllowedUserTypes:      []string{userType},
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId":                cID,
				"clientSecret":            clientSecret,
				"redirectUris":            []string{redirectURI},
				"grantTypes":              []string{"authorization_code", "refresh_token"},
				"responseTypes":           []string{"code"},
				"tokenEndpointAuthMethod": "client_secret_basic",
				"scopes":                  []string{"openid"},
			},
		}},
	})
	ts.Require().NoError(err, "Failed to create application %s", name)
	ts.T().Cleanup(func() { ts.logCleanup("application", appID, testutils.DeleteApplication) })
	return appID
}

// recoverPassword runs the application's recovery flow for the user with a new password and returns the last step.
func (ts *SessionAPITestSuite) recoverPassword(appID, username, newPassword string) *common.FlowStep {
	ts.T().Helper()

	step, err := common.InitiateRecoveryFlow(appID, false, nil, "")
	ts.Require().NoError(err, "failed to start the recovery flow")
	ts.Require().Equal(flowStatusIncomplete, step.FlowStatus)
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"username": username},
		recoveryUsernameAction, step.ChallengeToken)
	ts.Require().NoError(err, "failed to submit the username")
	if step.FlowStatus != flowStatusIncomplete {
		return step
	}
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"password": newPassword},
		recoveryPasswordAction, step.ChallengeToken)
	ts.Require().NoError(err, "failed to submit the new password")
	return step
}

// A user who signed in with a PIN and sets a first password through recovery replaces no credential, so the write
// revokes nothing. Both steps after the write sign the user out, and the same flow without them leaves everything.
func (ts *SessionAPITestSuite) TestRecoveryFlowRevokesWhenAUserSetsAFirstPassword() {
	pinType := pinUserType
	pinType.OUID = testOUID
	pinTypeID, err := testutils.CreateUserType(pinType)
	ts.Require().NoError(err, "Failed to create the PIN user type")
	ts.T().Cleanup(func() { ts.logCleanup("user type", pinTypeID, testutils.DeleteUserType) })
	pinFlowID := ts.createFlowForTest(pinSignInFlow("session_api_pin_sign_in"))

	for i, withSteps := range []bool{true, false} {
		ts.Run(fmt.Sprintf("with the steps=%t", withSteps), func() {
			var executors []string
			if withSteps {
				executors = []string{revokeTokensExecutor, revokeSessionsExecutor}
			}
			recoveryFlowID := ts.createFlowForTest(recoveryFlowWithSteps(
				fmt.Sprintf("session_api_recovery_first_password_%d", i), true, executors...))
			cID := fmt.Sprintf("session_api_recovery_pin_client_%d", i)
			appID := ts.createRecoveryApp(fmt.Sprintf("Session API Recovery PIN %d", i), cID, pinFlowID,
				recoveryFlowID, pinUserType.Handle)
			username := fmt.Sprintf("session_api_recovery_pin_user_%d", i)
			userID, err := testutils.CreateUser(testutils.User{
				OUID: testOUID,
				Type: pinUserType.Handle,
				Attributes: json.RawMessage(fmt.Sprintf(`{"username": %q, "pin": %q, "email": %q}`,
					username, pinCredential, username+"@example.com")),
			})
			ts.Require().NoError(err, "Failed to create the PIN user")
			ts.T().Cleanup(func() { ts.logCleanup("user", userID, testutils.DeleteUser) })
			pin := map[string]string{"username": username, "pin": pinCredential}
			first := ts.signInWith(ts.newSessionClient(), cID, pin, "recovery_pin_1")
			second := ts.signInWith(ts.newSessionClient(), cID, pin, "recovery_pin_2")
			ts.Require().Equal(2, ts.userSessionCount(userID))
			waitForNextSecond()

			done := ts.recoverPassword(appID, username, recoveredPassword)

			ts.Require().Equal(flowStatusComplete, done.FlowStatus, "the recovery should complete: %+v", done.Error)
			if !withSteps {
				ts.True(ts.introspectActive(first.AccessToken), "a first password revokes nothing by itself")
				ts.Equal(2, ts.userSessionCount(userID), "a first password ends no session by itself")
				return
			}
			for _, token := range []string{first.AccessToken, first.RefreshToken, second.AccessToken,
				second.RefreshToken} {
				ts.False(ts.introspectActive(token), "an earlier token is revoked")
			}
			ts.Zero(ts.userSessionCount(userID), "every session of the user ends")
		})
	}
}

// Steps that run before the credential write have no proof of whose account it is, so they fail and revoke nothing.
func (ts *SessionAPITestSuite) TestRecoveryFlowStepsBeforeTheWriteFail() {
	const username = "session_api_recovery_early_user"
	userID := ts.createUser(username)
	tokens := ts.signIn(ts.newSessionClient(), username, "openid", "recovery_early_1")
	for i, executor := range []string{revokeTokensExecutor, revokeSessionsExecutor} {
		ts.Run(executor, func() {
			recoveryFlowID := ts.createFlowForTest(recoveryFlowWithSteps(
				fmt.Sprintf("session_api_recovery_early_%d", i), false, executor))
			appID := ts.createRecoveryApp(fmt.Sprintf("Session API Recovery Early %d", i),
				fmt.Sprintf("session_api_recovery_early_client_%d", i), ts.authFlowID, recoveryFlowID,
				testUserType.Handle)

			step := ts.recoverPassword(appID, username, recoveredPassword)

			ts.Require().Equal(flowStatusError, step.FlowStatus)
			ts.Require().NotNil(step.Error, "the failure must be reported")
			ts.Equal(errCodeRevocationSubject, step.Error.Code)
		})
	}
	ts.True(ts.introspectActive(tokens.AccessToken), "a refused step revokes nothing")
	ts.Equal(1, ts.userSessionCount(userID), "a refused step ends no session")
}
