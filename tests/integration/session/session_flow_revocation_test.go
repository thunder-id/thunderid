// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	revokeTokensExecutor   = "CriteriaRevocationExecutor"
	revokeSessionsExecutor = "SessionRevocationExecutor"

	// errCodeRevocationSubject is how a revocation step fails when its flow established no user it may act on.
	errCodeRevocationSubject = "FET-1155"

	flowStatusIncomplete = "INCOMPLETE"
	flowStatusComplete   = "COMPLETE"
	flowStatusError      = "ERROR"

	// flowDelegateClientID is an application that exchanges a user's token for a delegated one, for the flow tests.
	flowDelegateClientID = "session_api_flow_delegate_client"
)

// revocationNode runs a revocation executor, in mode when it is not empty, and continues to next.
func revocationNode(id, executor, mode, next string) map[string]interface{} {
	exec := map[string]interface{}{"name": executor}
	if mode != "" {
		exec["mode"] = mode
	}
	return map[string]interface{}{"id": id, "type": "TASK_EXECUTION", "executor": exec, "onSuccess": next}
}

// confirmNode asks for a note and continues to next.
func confirmNode(next string) map[string]interface{} {
	return map[string]interface{}{
		"id":   "confirm",
		"type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"inputs": []map[string]interface{}{
				{"ref": "input_note", "identifier": "note", "type": "TEXT_INPUT", "required": true},
			},
			"action": map[string]interface{}{"ref": "action_confirm", "nextNode": next},
		}},
	}
}

// selfFlowStart is the request that starts the self flow the handle names.
func selfFlowStart(handle string, inputs map[string]string) map[string]interface{} {
	return map[string]interface{}{"flowType": "SELF", "handle": handle, "inputs": inputs, "verbose": true}
}

// createFlowOfType creates a flow that runs nodes between its start and its end, deleted when the test ends.
func (ts *SessionAPITestSuite) createFlowOfType(flowType, handle string, nodes ...map[string]interface{}) string {
	ts.T().Helper()
	return ts.createFlowIn("", flowType, handle, nodes...)
}

// createFlowIn creates the flow createFlowOfType does, owned by the organization unit, or the default one when
// ouID is empty.
func (ts *SessionAPITestSuite) createFlowIn(ouID, flowType, handle string, nodes ...map[string]interface{}) string {
	ts.T().Helper()

	all := append([]map[string]interface{}{{"id": "start", "type": "START", "onSuccess": nodes[0]["id"]}}, nodes...)
	all = append(all, map[string]interface{}{"id": "end", "type": "END"})
	flowID, err := testutils.CreateFlow(testutils.Flow{Name: handle, FlowType: flowType, Handle: handle, Nodes: all,
		OUID: ouID})
	ts.Require().NoError(err, "the flow management API must accept %s", handle)
	ts.T().Cleanup(func() { ts.logCleanup("flow", flowID, testutils.DeleteFlow) })
	return flowID
}

// runFlow posts one flow request as the caller the token names, or with no token when it is empty.
func (ts *SessionAPITestSuite) runFlow(token string, request map[string]interface{}) *common.FlowStep {
	ts.T().Helper()

	result, err := common.ExecuteFlowWithToken(token, request)
	ts.Require().NoError(err)
	ts.Require().NotNil(result.Step, "the request must be answered in the flow: %s", result.Body)
	return result.Step
}

// requireRevocationRefused requires the flow to have failed at a revocation step that found no user to act on.
func (ts *SessionAPITestSuite) requireRevocationRefused(step *common.FlowStep) {
	ts.T().Helper()

	ts.Require().Equal(flowStatusError, step.FlowStatus)
	ts.Require().NotNil(step.Error, "the failure must be reported")
	ts.Equal(errCodeRevocationSubject, step.Error.Code)
}

// userSessionCount returns how many live sessions an administrator lists for the user.
func (ts *SessionAPITestSuite) userSessionCount(userID string) int {
	ts.T().Helper()

	var list testutils.SessionListView
	status, raw := ts.getSessions(testutils.GetHTTPClient(), "/sessions?userId="+url.QueryEscape(userID), &list)
	ts.Require().Equal(http.StatusOK, status, raw)
	return list.TotalResults
}

// waitForNextSecond returns early in the next whole second, so what follows is issued after an earlier cutoff.
func waitForNextSecond() {
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second + 20*time.Millisecond)))
}

// A self flow with both steps signs its user out everywhere, the token that started it included, and acts on
// nobody an input names.
func (ts *SessionAPITestSuite) TestSelfFlowRevokesTokensAndSessions() {
	userID := ts.createUser("session_api_flow_both_user")
	otherID := ts.createUser("session_api_flow_both_other")
	handle := "session_api_self_revoke_both"
	ts.createFlowOfType("SELF", handle,
		revocationNode("revoke_tokens", revokeTokensExecutor, "revoke", "revoke_sessions"),
		revocationNode("revoke_sessions", revokeSessionsExecutor, "", "end"))
	first := ts.signIn(ts.newSessionClient(), "session_api_flow_both_user", "openid", "flow_both_1")
	second := ts.signIn(ts.newSessionClient(), "session_api_flow_both_user", "openid", "flow_both_2")
	other := ts.signIn(ts.newSessionClient(), "session_api_flow_both_other", "openid", "flow_both_3")
	ts.Require().NotEmpty(first.RefreshToken, "the sign-in should issue a refresh token")
	ts.Require().Equal(2, ts.userSessionCount(userID))

	done := ts.runFlow(first.AccessToken, selfFlowStart(handle,
		map[string]string{"subject": otherID, "targetEntityId": otherID, "userId": otherID}))

	ts.Require().Equal(flowStatusComplete, done.FlowStatus)
	ts.False(ts.introspectActive(first.AccessToken), "the token that started the flow is revoked")
	ts.False(ts.introspectActive(first.RefreshToken), "its refresh token is revoked")
	ts.False(ts.introspectActive(second.AccessToken), "a token of another session is revoked")
	ts.False(ts.introspectActive(second.RefreshToken), "its refresh token is revoked")
	ts.Zero(ts.userSessionCount(userID), "every session of the user ends")
	ts.True(ts.introspectActive(other.AccessToken), "an input cannot name another user")
	ts.Equal(1, ts.userSessionCount(otherID), "an input cannot name another user")

	// The revocation is bounded, so the user signs in again and the new token works.
	waitForNextSecond()
	again := ts.signIn(ts.newSessionClient(), "session_api_flow_both_user", "openid", "flow_both_4")
	ts.True(ts.introspectActive(again.AccessToken), "a new sign-in issues a working token")
}

// The token step alone revokes every earlier token of the user and leaves the sessions open.
func (ts *SessionAPITestSuite) TestSelfFlowRevokesTokensAlone() {
	userID := ts.createUser("session_api_flow_tokens_user")
	handle := "session_api_self_revoke_tokens"
	ts.createFlowOfType("SELF", handle, revocationNode("revoke_tokens", revokeTokensExecutor, "", "end"))
	first := ts.signIn(ts.newSessionClient(), "session_api_flow_tokens_user", "openid", "flow_tokens_1")
	second := ts.signIn(ts.newSessionClient(), "session_api_flow_tokens_user", "openid", "flow_tokens_2")

	done := ts.runFlow(first.AccessToken, selfFlowStart(handle, nil))

	ts.Require().Equal(flowStatusComplete, done.FlowStatus)
	ts.False(ts.introspectActive(first.AccessToken), "the token that started the flow is revoked")
	ts.False(ts.introspectActive(first.RefreshToken), "its refresh token is revoked")
	ts.False(ts.introspectActive(second.AccessToken), "a token of another session is revoked")
	ts.Equal(2, ts.userSessionCount(userID), "the token step ends no session")
}

// The session step alone ends every session and revokes the tokens issued through them.
func (ts *SessionAPITestSuite) TestSelfFlowRevokesSessionsAlone() {
	userID := ts.createUser("session_api_flow_sessions_user")
	handle := "session_api_self_revoke_sessions"
	ts.createFlowOfType("SELF", handle, revocationNode("revoke_sessions", revokeSessionsExecutor, "", "end"))
	first := ts.signIn(ts.newSessionClient(), "session_api_flow_sessions_user", "openid", "flow_sessions_1")
	second := ts.signIn(ts.newSessionClient(), "session_api_flow_sessions_user", "openid", "flow_sessions_2")

	done := ts.runFlow(first.AccessToken, selfFlowStart(handle, nil))

	ts.Require().Equal(flowStatusComplete, done.FlowStatus)
	ts.Zero(ts.userSessionCount(userID), "every session of the user ends")
	ts.False(ts.introspectActive(first.AccessToken), "the token that started the flow is revoked with its session")
	ts.False(ts.introspectActive(first.RefreshToken), "its refresh token is revoked with its session")
	ts.False(ts.introspectActive(second.AccessToken), "a token of another session is revoked with its session")

	// Only the ended sessions' tokens are revoked, so a sign-in in the same second works.
	again := ts.signIn(ts.newSessionClient(), "session_api_flow_sessions_user", "openid", "flow_sessions_3")
	ts.True(ts.introspectActive(again.AccessToken), "a new sign-in issues a working token")
}

// A token issued in the second the token step runs is revoked with the rest.
func (ts *SessionAPITestSuite) TestSelfFlowRevokesATokenIssuedInTheSameSecond() {
	ts.createUser("session_api_flow_second_user")
	handle := "session_api_self_revoke_same_second"
	ts.createFlowOfType("SELF", handle, revocationNode("revoke_tokens", revokeTokensExecutor, "revoke", "end"))

	for attempt := range 5 {
		waitForNextSecond()
		tokens := ts.signIn(ts.newSessionClient(), "session_api_flow_second_user", "openid",
			fmt.Sprintf("flow_second_%d", attempt))
		done := ts.runFlow(tokens.AccessToken, selfFlowStart(handle, nil))
		finished := time.Now().Unix()
		ts.Require().Equal(flowStatusComplete, done.FlowStatus)
		claims, err := testutils.DecodeJWT(tokens.AccessToken)
		ts.Require().NoError(err)
		if int64(claims.Iat) != finished {
			continue
		}

		ts.False(ts.introspectActive(tokens.AccessToken), "a token issued in the second the step ran is revoked")
		return
	}
	ts.FailNow("no sign-in and revocation fell within one second")
}

// The flow's later requests need no token, so it continues after the steps revoked the one that started it.
func (ts *SessionAPITestSuite) TestSelfFlowContinuesAfterItsTokenIsRevoked() {
	ts.createUser("session_api_flow_prompt_user")
	handle := "session_api_self_revoke_then_prompt"
	ts.createFlowOfType("SELF", handle,
		revocationNode("revoke_tokens", revokeTokensExecutor, "revoke", "revoke_sessions"),
		revocationNode("revoke_sessions", revokeSessionsExecutor, "", "confirm"),
		confirmNode("end"))

	for i, sendRevokedToken := range []bool{false, true} {
		ts.Run(fmt.Sprintf("revoked token sent=%t", sendRevokedToken), func() {
			waitForNextSecond()
			tokens := ts.signIn(ts.newSessionClient(), "session_api_flow_prompt_user", "openid",
				fmt.Sprintf("flow_prompt_%d", i))
			prompt := ts.runFlow(tokens.AccessToken, selfFlowStart(handle, nil))
			ts.Require().Equal(flowStatusIncomplete, prompt.FlowStatus)
			ts.Require().False(ts.introspectActive(tokens.AccessToken), "the steps ran before the prompt")

			token := ""
			if sendRevokedToken {
				token = tokens.AccessToken
			}
			done := ts.runFlow(token, map[string]interface{}{
				"executionId": prompt.ExecutionID, "challengeToken": prompt.ChallengeToken,
				"action": "action_confirm", "inputs": map[string]string{"note": "done"},
			})

			ts.Equal(flowStatusComplete, done.FlowStatus)
		})
	}
}

// The steps revoke only when the flow reaches them: a condition that is not met skips them, and a self flow
// without them revokes nothing.
func (ts *SessionAPITestSuite) TestSelfFlowRevokesOnlyWhenItReachesTheSteps() {
	userID := ts.createUser("session_api_flow_reach_user")
	conditional := "session_api_self_revoke_conditional"
	tokensNode := revocationNode("revoke_tokens", revokeTokensExecutor, "revoke", "revoke_sessions")
	tokensNode["condition"] = map[string]interface{}{
		"key": "{{ctx(accountChanged)}}", "value": "true", "onSkip": "revoke_sessions"}
	sessionsNode := revocationNode("revoke_sessions", revokeSessionsExecutor, "", "end")
	sessionsNode["condition"] = map[string]interface{}{
		"key": "{{ctx(accountChanged)}}", "value": "true", "onSkip": "end"}
	ts.createFlowOfType("SELF", conditional, tokensNode, sessionsNode)
	plain := "session_api_self_no_revocation"
	ts.createFlowOfType("SELF", plain, confirmNode("end"))
	tokens := ts.signIn(ts.newSessionClient(), "session_api_flow_reach_user", "openid", "flow_reach_1")

	skipped := ts.runFlow(tokens.AccessToken, selfFlowStart(conditional, nil))
	ts.Require().Equal(flowStatusComplete, skipped.FlowStatus)
	ts.True(ts.introspectActive(tokens.AccessToken), "skipped steps revoke nothing")
	ts.Equal(1, ts.userSessionCount(userID), "skipped steps end no session")

	prompt := ts.runFlow(tokens.AccessToken, selfFlowStart(plain, nil))
	ts.Require().Equal(flowStatusIncomplete, prompt.FlowStatus)
	done := ts.runFlow("", map[string]interface{}{
		"executionId": prompt.ExecutionID, "challengeToken": prompt.ChallengeToken,
		"action": "action_confirm", "inputs": map[string]string{"note": "done"},
	})
	ts.Require().Equal(flowStatusComplete, done.FlowStatus)
	ts.True(ts.introspectActive(tokens.AccessToken), "a flow without the steps revokes nothing")
	ts.Equal(1, ts.userSessionCount(userID), "a flow without the steps ends no session")

	// No step wrote the value the condition reads, so an input can make the steps run. It cannot skip them.
	reached := ts.runFlow(tokens.AccessToken, selfFlowStart(conditional, map[string]string{"accountChanged": "true"}))
	ts.Require().Equal(flowStatusComplete, reached.FlowStatus)
	ts.False(ts.introspectActive(tokens.AccessToken), "the steps the flow reached revoke")
	ts.Zero(ts.userSessionCount(userID), "the steps the flow reached end the sessions")
}

// A delegated token, issued to a client acting for the user, starts a self flow but cannot revoke through it.
func (ts *SessionAPITestSuite) TestSelfFlowDoesNotRevokeForADelegatedToken() {
	userID := ts.createUser("session_api_flow_delegate_user")
	ts.createUser("session_api_flow_delegate_actor")
	subject := ts.signIn(ts.newSessionClient(), "session_api_flow_delegate_user", "openid", "flow_delegate_1")
	actor := ts.signIn(ts.newSessionClient(), "session_api_flow_delegate_actor", "openid", "flow_delegate_2")
	appID := ts.createApplication("SessionAPIFlowDelegateApp", flowDelegateClientID, clientSecret, ts.authFlowID,
		[]string{"authorization_code", tokenExchangeGrant})
	defer ts.logCleanup("application", appID, testutils.DeleteApplication)
	form := url.Values{}
	form.Set("grant_type", tokenExchangeGrant)
	form.Set("subject_token", subject.AccessToken)
	form.Set("subject_token_type", accessTokenType)
	form.Set("actor_token", actor.AccessToken)
	form.Set("actor_token_type", accessTokenType)
	status, raw := ts.tokenRequest(testutils.GetRawHTTPClient(), "/oauth2/token", flowDelegateClientID, clientSecret,
		form)
	ts.Require().Equal(http.StatusOK, status, raw)
	var delegated testutils.TokenResponse
	ts.Require().NoError(json.Unmarshal([]byte(raw), &delegated))
	claims, err := testutils.DecodeJWT(delegated.AccessToken)
	ts.Require().NoError(err)
	ts.Require().NotNil(claims.Additional["act"], "the exchanged token is delegated")
	sessions := ts.userSessionCount(userID)

	for step, executor := range map[string]string{"tokens": revokeTokensExecutor, "sessions": revokeSessionsExecutor} {
		handle := "session_api_self_delegated_" + step
		ts.createFlowOfType("SELF", handle, revocationNode("revoke", executor, "", "end"))

		ts.requireRevocationRefused(ts.runFlow(delegated.AccessToken, selfFlowStart(handle, nil)))
	}

	ts.True(ts.introspectActive(subject.AccessToken), "a refused step revokes nothing")
	ts.True(ts.introspectActive(delegated.AccessToken), "a refused step revokes nothing")
	ts.Equal(sessions, ts.userSessionCount(userID), "a refused step ends no session")
}

// A self flow that an administrator-initiated flow calls runs for a user the administrator named, so its steps
// refuse to revoke.
func (ts *SessionAPITestSuite) TestSelfFlowCalledByAnAdministratorDoesNotRevoke() {
	userID := ts.createUser("session_api_flow_called_user")
	tokens := ts.signIn(ts.newSessionClient(), "session_api_flow_called_user", "openid", "flow_called_1")
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)

	for step, executor := range map[string]string{"tokens": revokeTokensExecutor, "sessions": revokeSessionsExecutor} {
		selfFlowID := ts.createFlowOfType("SELF", "session_api_self_called_"+step,
			revocationNode("revoke", executor, "", "end"))
		handle := "session_api_admin_calls_self_" + step
		ts.createFlowOfType("ADMIN_INITIATED", handle, map[string]interface{}{
			"id": "call_self", "type": "CALL", "flow": map[string]interface{}{"ref": selfFlowID}, "onSuccess": "end"})

		ts.requireRevocationRefused(ts.runFlow(adminToken, map[string]interface{}{
			"flowType": "ADMIN_INITIATED", "handle": handle, "inputs": map[string]string{"subject": userID},
			"verbose": true,
		}))
	}

	ts.True(ts.introspectActive(tokens.AccessToken), "a refused step revokes nothing")
	ts.Equal(1, ts.userSessionCount(userID), "a refused step ends no session")
}

// Flow validation accepts either step alone in a self flow, and refuses what would not revoke what it claims to.
func (ts *SessionAPITestSuite) TestRevocationStepsAreValidatedByFlowType() {
	const notCompatible = "is not compatible with flow type"
	assertNode := map[string]interface{}{"id": "assert", "type": "TASK_EXECUTION",
		"executor": map[string]interface{}{"name": "AuthAssertExecutor"}, "onSuccess": "end"}
	refused := []struct {
		name     string
		flowType string
		node     map[string]interface{}
		reason   string
	}{
		{"advance_cutoff in a self flow", "SELF",
			revocationNode("advance", revokeTokensExecutor, "advance_cutoff", "end"), notCompatible},
		{"advance_cutoff in a sign-in flow", "AUTHENTICATION",
			revocationNode("advance", revokeTokensExecutor, "advance_cutoff", "assert"), notCompatible},
		{"advance_cutoff in a recovery flow", "RECOVERY",
			revocationNode("advance", revokeTokensExecutor, "advance_cutoff", "end"), notCompatible},
		{"token step in a sign-out flow", "SIGNOUT",
			revocationNode("revoke", revokeTokensExecutor, "revoke", "end"), notCompatible},
		{"session step in a sign-out flow", "SIGNOUT",
			revocationNode("revoke", revokeSessionsExecutor, "", "end"), notCompatible},
		{"session step alone in an administration flow", "ADMINISTRATION",
			revocationNode("revoke", revokeSessionsExecutor, "", "end"), "requires executor"},
	}
	for i, tc := range refused {
		ts.Run(tc.name, func() {
			handle := fmt.Sprintf("session_api_refused_revocation_%d", i)
			nodes := []map[string]interface{}{{"id": "start", "type": "START", "onSuccess": tc.node["id"]}, tc.node}
			if tc.node["onSuccess"] == "assert" {
				nodes = append(nodes, assertNode)
			}
			flowID, err := testutils.CreateFlow(testutils.Flow{Name: handle, FlowType: tc.flowType, Handle: handle,
				Nodes: append(nodes, map[string]interface{}{"id": "end", "type": "END"})})
			if err == nil {
				ts.logCleanup("flow", flowID, testutils.DeleteFlow)
			}

			ts.Require().Error(err, "the flow management API must refuse the flow")
			ts.Contains(err.Error(), "400")
			ts.Contains(err.Error(), tc.reason)
		})
	}
}

// adminFlowStart is the request an administrator sends to start the administrator-initiated flow for the user.
func adminFlowStart(handle, userID string) map[string]interface{} {
	return map[string]interface{}{"flowType": "ADMIN_INITIATED", "handle": handle,
		"inputs": map[string]string{"subject": userID}, "verbose": true}
}

// confirmRequest answers the paused flow's confirm prompt, with the extra inputs too.
func confirmRequest(prompt *common.FlowStep, inputs map[string]string) map[string]interface{} {
	all := map[string]string{"note": "done"}
	maps.Copy(all, inputs)
	return map[string]interface{}{"executionId": prompt.ExecutionID, "challengeToken": prompt.ChallengeToken,
		"action": "action_confirm", "inputs": all}
}

// revocationSteps are both revocation steps, ending the flow.
func revocationSteps() []map[string]interface{} {
	return []map[string]interface{}{
		revocationNode("revoke_tokens", revokeTokensExecutor, "revoke", "revoke_sessions"),
		revocationNode("revoke_sessions", revokeSessionsExecutor, "", "end"),
	}
}

// createUserIn creates a user owned by the organization unit.
func (ts *SessionAPITestSuite) createUserIn(username, ouID string) string {
	ts.T().Helper()

	userID, err := testutils.CreateUser(testutils.User{
		OUID: ouID,
		Type: testUserType.Handle,
		Attributes: json.RawMessage(fmt.Sprintf(`{"username": %q, "password": %q, "email": %q}`,
			username, testPassword, username+"@example.com")),
	})
	ts.Require().NoError(err, "Failed to create user %s", username)
	ts.userIDs = append(ts.userIDs, userID)
	return userID
}

// childUnit creates an organization unit under the suite's, deleted after its users.
func (ts *SessionAPITestSuite) childUnit(handle string) string {
	ts.T().Helper()

	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: handle, Name: handle, Parent: &testOUID,
	})
	ts.Require().NoError(err, "create the child unit %s", handle)
	ts.childOUIDs = append(ts.childOUIDs, ouID)
	return ouID
}

// unitAdministrator creates an administrator owned by the unit who may manage its users, and returns their ID, an
// access token that names the unit, and the unit's resource server, whose org:group the administrator lacks.
func (ts *SessionAPITestSuite) unitAdministrator(signInApps *testutils.OUSignInApps, ouID, username string) (
	string, string, string) {
	ts.T().Helper()

	adminID := ts.createUserIn(username, ouID)
	identifier := "https://session-api-admin-flow.example.com/" + username
	rsID, err := testutils.CreateOrgScopedResourceServer(ouID, "Session API RS "+username, identifier, "user", "group")
	ts.Require().NoError(err, "create the unit's resource server")
	ts.T().Cleanup(func() { ts.logCleanup("resource server", rsID, testutils.DeleteResourceServerWithChildren) })
	ts.grantRole(ouID, rsID, "SessionAPI_"+username, adminID, "org:user")

	token, err := signInApps.ObtainAccessToken(ouID, "system org:user", username, testPassword, identifier)
	ts.Require().NoError(err, "sign the unit administrator in")
	return adminID, token.AccessToken, rsID
}

// grantRole gives the user a role in the unit that holds permission on the resource server.
func (ts *SessionAPITestSuite) grantRole(ouID, rsID, name, userID, permission string) {
	ts.T().Helper()

	roleID, err := testutils.CreateRole(testutils.Role{
		Name:        name,
		OUID:        ouID,
		Permissions: []testutils.ResourcePermissions{{ResourceServerID: rsID, Permissions: []string{permission}}},
		Assignments: []testutils.Assignment{{ID: userID, Type: "user"}},
	})
	ts.Require().NoError(err, "create the role %s", name)
	ts.T().Cleanup(func() { ts.logCleanup("role", roleID, testutils.DeleteRole) })
}

// moveUser moves the user to the organization unit, as an administrator of both.
func (ts *SessionAPITestSuite) moveUser(userID, username, ouID string) {
	ts.T().Helper()

	body := fmt.Sprintf(`{"ouId": %q, "type": %q, "attributes": {"username": %q, "email": %q}}`,
		ouID, testUserType.Handle, username, username+"@example.com")
	req, err := http.NewRequest(http.MethodPut, testutils.TestServerURL+"/users/"+userID, strings.NewReader(body))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, "move the user: %s", raw)
}

// An administrator-initiated flow with both steps signs out the user it was started for, whether the steps run in
// the administrator's request or after the user continues from a link, and acts on nobody else.
func (ts *SessionAPITestSuite) TestAdminInitiatedFlowRevokesTokensAndSessions() {
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)

	for i, continued := range []bool{false, true} {
		ts.Run(fmt.Sprintf("continued from a link=%t", continued), func() {
			username := fmt.Sprintf("session_api_admin_flow_user_%d", i)
			otherName := fmt.Sprintf("session_api_admin_flow_other_%d", i)
			userID := ts.createUser(username)
			otherID := ts.createUser(otherName)
			tokens := ts.signIn(ts.newSessionClient(), username, "openid", fmt.Sprintf("admin_flow_%d", i))
			other := ts.signIn(ts.newSessionClient(), otherName, "openid", fmt.Sprintf("admin_flow_other_%d", i))
			handle := fmt.Sprintf("session_api_admin_revokes_%d", i)
			nodes := revocationSteps()
			if continued {
				nodes = append([]map[string]interface{}{confirmNode("revoke_tokens")}, nodes...)
			}
			ts.createFlowOfType("ADMIN_INITIATED", handle, nodes...)

			step := ts.runFlow(adminToken, adminFlowStart(handle, userID))
			if continued {
				ts.Require().Equal(flowStatusIncomplete, step.FlowStatus)
				ts.Require().True(ts.introspectActive(tokens.AccessToken), "nothing is revoked before the steps")
				step = ts.runFlow("", confirmRequest(step, map[string]string{"subject": otherID}))
			}

			ts.Require().Equal(flowStatusComplete, step.FlowStatus)
			ts.False(ts.introspectActive(tokens.AccessToken), "the user's access token is revoked")
			ts.False(ts.introspectActive(tokens.RefreshToken), "the user's refresh token is revoked")
			ts.Equal(0, ts.userSessionCount(userID), "every session of the user ends")
			ts.True(ts.introspectActive(other.AccessToken), "an input naming another user changes nothing")
			ts.Equal(1, ts.userSessionCount(otherID), "an input naming another user changes nothing")
			ts.True(ts.introspectActive(adminToken), "the administrator's own token stays valid")
		})
	}
}

// An administrator-initiated flow without the steps revokes nothing.
func (ts *SessionAPITestSuite) TestAdminInitiatedFlowWithoutTheStepsRevokesNothing() {
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)
	userID := ts.createUser("session_api_admin_flow_plain_user")
	tokens := ts.signIn(ts.newSessionClient(), "session_api_admin_flow_plain_user", "openid", "admin_flow_plain")
	handle := "session_api_admin_without_steps"
	ts.createFlowOfType("ADMIN_INITIATED", handle, confirmNode("end"))

	prompt := ts.runFlow(adminToken, adminFlowStart(handle, userID))
	ts.Require().Equal(flowStatusIncomplete, prompt.FlowStatus)
	done := ts.runFlow("", confirmRequest(prompt, nil))

	ts.Require().Equal(flowStatusComplete, done.FlowStatus)
	ts.True(ts.introspectActive(tokens.AccessToken), "a flow without the steps revokes nothing")
	ts.Equal(1, ts.userSessionCount(userID), "a flow without the steps ends no session")
}

// A unit administrator revokes for a user of their unit, and is refused for a user outside it or one who holds a
// permission they lack.
func (ts *SessionAPITestSuite) TestAdminInitiatedFlowChecksTheAdministrator() {
	var signInApps testutils.OUSignInApps
	defer func() { ts.NoError(signInApps.DeleteAll()) }()
	unitID := ts.childUnit("session-api-admin-flow-unit")
	_, token, rsID := ts.unitAdministrator(&signInApps, unitID, "session_api_admin_flow_unit_admin")
	handle := "session_api_admin_flow_in_unit"
	ts.createFlowIn(unitID, "ADMIN_INITIATED", handle, revocationSteps()...)

	outsideID := ts.createUser("session_api_admin_flow_outside")
	outside := ts.signIn(ts.newSessionClient(), "session_api_admin_flow_outside", "openid", "admin_flow_outside")
	ts.requireRevocationRefused(ts.runFlow(token, adminFlowStart(handle, outsideID)))
	ts.True(ts.introspectActive(outside.AccessToken), "a refused step revokes nothing")
	ts.Equal(1, ts.userSessionCount(outsideID), "a refused step ends no session")

	strongerID := ts.createUserIn("session_api_admin_flow_stronger", unitID)
	ts.grantRole(unitID, rsID, "SessionAPI_stronger", strongerID, "org:group")
	ts.requireRevocationRefused(ts.runFlow(token, adminFlowStart(handle, strongerID)))

	insideID := ts.createUserIn("session_api_admin_flow_inside", unitID)
	ts.Equal(flowStatusComplete, ts.runFlow(token, adminFlowStart(handle, insideID)).FlowStatus,
		"the administrator may revoke for a user of their unit")
}

// The engine refreshes the administrator's permissions when the user continues from a link, but not their unit, so
// an administrator who left the unit since starting the flow is refused.
func (ts *SessionAPITestSuite) TestAdminInitiatedFlowRefusesAnAdministratorWhoLeftTheUnit() {
	var signInApps testutils.OUSignInApps
	defer func() { ts.NoError(signInApps.DeleteAll()) }()
	unitID := ts.childUnit("session-api-admin-flow-left")
	elsewhereID := ts.childUnit("session-api-admin-flow-elsewhere")
	const adminName = "session_api_admin_flow_leaving_admin"
	adminID, token, _ := ts.unitAdministrator(&signInApps, unitID, adminName)
	handle := "session_api_admin_flow_left_unit"
	ts.createFlowIn(unitID, "ADMIN_INITIATED", handle,
		append([]map[string]interface{}{confirmNode("revoke_tokens")}, revocationSteps()...)...)
	insideID := ts.createUserIn("session_api_admin_flow_left_user", unitID)

	prompt := ts.runFlow(token, adminFlowStart(handle, insideID))
	ts.Require().Equal(flowStatusIncomplete, prompt.FlowStatus)
	ts.moveUser(adminID, adminName, elsewhereID)

	ts.requireRevocationRefused(ts.runFlow("", confirmRequest(prompt, nil)))
}
