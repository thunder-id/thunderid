// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package audit

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	auditSessionPassword     = "AuditSession123!"
	auditSessionClientSecret = "AuditSessionClientSecret0123456789"
	// auditSessionDevice is the user agent the sign-in comes from, which the session records as its device data.
	auditSessionDevice = "audit-session-device/1.0"
	jwtTokenType       = "urn:ietf:params:oauth:token-type:jwt"
)

// auditDirectFlowNodes sign the user in with a password, with no Session node, so each sign-in records a direct
// session.
var auditDirectFlowNodes = []map[string]interface{}{
	{"id": "start", "type": "START", "onSuccess": "credentials_auth"},
	{
		"id": "credentials_auth", "type": "TASK_EXECUTION",
		"executor": map[string]interface{}{"name": "CredentialsAuthExecutor"}, "onSuccess": "auth_assert",
	},
	{
		"id": "auth_assert", "type": "TASK_EXECUTION",
		"executor": map[string]interface{}{"name": "AuthAssertExecutor"}, "onSuccess": "end",
	},
	{"id": "end", "type": "END"},
}

// auditCredentialInputs are the inputs of the SSO flow's credential prompt and of the executor that checks them.
var auditCredentialInputs = []map[string]interface{}{
	{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
	{"ref": "input_002", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
}

// auditSSOFlowNodes sign the user in with a password and record an SSO session, which a later sign-in from the same
// browser joins without the password.
var auditSSOFlowNodes = []map[string]interface{}{
	{"id": "start", "type": "START", "onSuccess": "sso_check"},
	{
		"id": "sso_check", "type": "TASK_EXECUTION",
		"executor":   map[string]interface{}{"name": "SSOCheckExecutor"},
		"properties": map[string]interface{}{"checkpointRef": "session_main"},
		"onSuccess":  "session_main", "onFailure": "prompt_credentials",
	},
	{
		"id": "prompt_credentials", "type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"inputs": auditCredentialInputs,
			"action": map[string]interface{}{"ref": "action_001", "nextNode": "credentials_auth"},
		}},
	},
	{
		"id": "credentials_auth", "type": "TASK_EXECUTION",
		"executor":  map[string]interface{}{"name": "CredentialsAuthExecutor", "inputs": auditCredentialInputs},
		"onSuccess": "session_main", "onIncomplete": "prompt_credentials",
	},
	{
		"id": "session_main", "type": "TASK_EXECUTION",
		"executor": map[string]interface{}{"name": "SessionExecutor"}, "onSuccess": "auth_assert",
	},
	{
		"id": "auth_assert", "type": "TASK_EXECUTION",
		"executor": map[string]interface{}{"name": "AuthAssertExecutor"}, "onSuccess": "end",
	},
	{"id": "end", "type": "END"},
}

// auditSignIn is what createSignIn creates for one test: an organization unit with a user type, a flow, an
// application that signs in through it, and a user.
type auditSignIn struct {
	ouID     string
	userType string
	flowID   string
	appID    string
	userID   string
	username string
}

// A sign-in through a flow without a Session node writes session.create for its direct session, with the user as
// actor and subject and the application as the participant. Revoking the session through the session management
// API writes session.terminate for that participant, with the administrator as actor and the participant's grant
// revoked, and the back-channel logout dispatcher writes session.participant.notify for it, under the same trace
// ID, as not supported, since the application registered no URI. No line carries the session's device data, its
// token family, or the user's credentials.
func (ts *AuditLogTestSuite) TestASessionsCreationAndRevocationWriteTheirEvents() {
	signIn := ts.createSignIn("session", auditDirectFlowNodes)
	appID, username := signIn.appID, signIn.username
	userRef := testutils.AuditRef{Type: "user", ID: signIn.userID}
	adminRef := testutils.AuditRef{Type: "user", ID: ts.adminUserID()}
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)

	signedIn, step := ts.signInFrom(adminToken, appID, username)
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the sign-in completes")
	assertion, err := testutils.DecodeJWTPayloadMap(step.Assertion)
	ts.Require().NoError(err)
	sessionID, _ := assertion["sid"].(string)
	tokenFamilyID, _ := assertion["tfid"].(string)
	ts.Require().NotEmpty(sessionID, "the assertion names the direct session")
	ts.Require().NotEmpty(tokenFamilyID, "the assertion carries the participant's token family")
	revoked := ts.send(http.MethodDelete, "/sessions/"+url.PathEscape(sessionID), "")
	ts.Require().Equal(http.StatusOK, revoked.StatusCode)

	perCall := ts.linesPerCall(signedIn, revoked)
	sessionRef := testutils.AuditRef{Type: "session", ID: sessionID}
	created := ts.onlyLineOf(perCall[0], "session.create", "the sign-in")
	ts.Equal("create", created.Action)
	ts.Equal(sessionRef, created.Target)
	ts.Equal(userRef, created.Actor, "the user who signed in created the session")
	ts.Equal(userRef, created.Subject)
	ts.Equal(map[string]string{"result": "succeeded"}, created.Outcome)
	ts.Equal("DIRECT", created.Details["session_type"])
	ts.Equal(appID, created.Details["participant"])

	terminated := ts.onlyLineOf(perCall[1], "session.terminate", "the revocation")
	ts.Equal("terminate", terminated.Action)
	ts.Equal(sessionRef, terminated.Target)
	ts.Equal(adminRef, terminated.Actor, "the administrator ended the session")
	ts.Equal(map[string]string{"result": "succeeded"}, terminated.Outcome)
	ts.Equal("session_revocation", terminated.Details["trigger"])
	ts.Equal(appID, terminated.Details["participant"])
	ts.Equal("revoked", terminated.Details["credentials"])

	notified := ts.onlyLineOf(perCall[1], "session.participant.notify", "the revocation")
	ts.Equal("notify", notified.Action)
	ts.Equal(sessionRef, notified.Target, "the notification names the session it ended, under its trace ID")
	ts.Equal(testutils.AuditRef{Type: "system"}, notified.Actor, "the deployment notifies")
	ts.Equal(testutils.AuditRef{}, notified.Subject, "a notification names no subject")
	ts.Equal(map[string]string{"result": "succeeded"}, notified.Outcome)
	ts.Equal(map[string]string{"trigger": "session_revocation", "participant": appID,
		"notification": "not_supported"}, notified.Details)

	for _, line := range []testutils.AuditLine{created, terminated, notified} {
		ts.Nil(line.Client, "%s: a loopback peer is not recorded", line.Event)
		ts.NotContains(line.Raw, auditSessionDevice, "%s: the session's device data is not recorded", line.Event)
		ts.NotContains(line.Raw, tokenFamilyID, "%s: the token family is not recorded", line.Event)
		ts.NotContains(line.Raw, username, "%s: the identifier typed at sign-in is not recorded", line.Event)
		ts.NotContains(line.Raw, auditSessionPassword, "%s: no credential is recorded", line.Event)
	}
}

// A client that revokes its grant through RFC 7009 takes it out of its direct session, and since it was the session's
// last grant, ends the session. The revocation writes session.participant.remove for the application and
// session.terminate for the session, both under its trace ID, with the client as actor, never the token's subject,
// and the grant_revoked trigger. No line carries the token or its family.
func (ts *AuditLogTestSuite) TestARevokedGrantWritesItsRemovalAndTheEndOfItsDirectSession() {
	signIn := ts.createSignIn("session-revoke", auditDirectFlowNodes)
	appID := signIn.appID
	client := auditClient{appID: appID, clientID: ts.prefix + "session-revoke-client", secret: auditSessionClientSecret}
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)
	_, step := ts.signInFrom(adminToken, appID, signIn.username)
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the sign-in completes")
	assertion, err := testutils.DecodeJWTPayloadMap(step.Assertion)
	ts.Require().NoError(err)
	sessionID, _ := assertion["sid"].(string)
	tokenFamilyID, _ := assertion["tfid"].(string)
	ts.Require().NotEmpty(sessionID, "the assertion names the direct session")
	exchanged, body := ts.oauthCall("/oauth2/token", url.Values{
		"grant_type":         {tokenExchangeGrant},
		"subject_token":      {step.Assertion},
		"subject_token_type": {jwtTokenType},
	}, client, nil)
	ts.Require().Equal(http.StatusOK, exchanged.StatusCode, string(body))
	accessToken := ts.accessTokenOf(body)

	revoked, body := ts.oauthCall("/oauth2/revoke", url.Values{"token": {accessToken}}, client, nil)
	ts.Require().Equal(http.StatusOK, revoked.StatusCode, string(body))

	written := ts.linesPerCall(revoked)[0]
	sessionRef := testutils.AuditRef{Type: "session", ID: sessionID}
	clientRef := testutils.AuditRef{Type: "application", ID: appID}
	removed := ts.onlyLineOf(written, "session.participant.remove", "the revocation")
	ts.Equal("remove", removed.Action)
	ts.Equal(sessionRef, removed.Target)
	ts.Equal(clientRef, removed.Actor, "the client that revoked its grant removed it")
	ts.Equal(map[string]string{"result": "succeeded"}, removed.Outcome)
	removedDetails := ts.detailsOf(removed)
	ts.Equal("grant_revoked", removedDetails["trigger"])
	ts.Equal(appID, removedDetails["participant"])
	ts.NotEmpty(removedDetails["participant_ou"], "the application signed in under its organization unit")
	ts.Equal("revoked", removedDetails["credentials"], "revoking the grant revoked its family")

	terminated := ts.onlyLineOf(written, "session.terminate", "the revocation")
	ts.Equal("terminate", terminated.Action)
	ts.Equal(sessionRef, terminated.Target)
	ts.Equal(clientRef, terminated.Actor, "the client's revocation ended the session")
	ts.Equal(map[string]string{"trigger": "grant_revoked"}, ts.detailsOf(terminated),
		"the session ended with no participant left in it")

	for _, line := range []testutils.AuditLine{removed, terminated} {
		ts.NotContains(line.Raw, accessToken, "%s: the token is not recorded", line.Event)
		ts.NotContains(line.Raw, tokenFamilyID, "%s: the token family is not recorded", line.Event)
		ts.NotContains(line.Raw, auditSessionDevice, "%s: the session's device data is not recorded", line.Event)
	}
}

// A sign-in through a Session node writes session.create for the SSO session it records, with the user as actor and
// subject and the application as the participant. A second sign-in that presents that session, to another
// application, joins it and writes no session.create.
func (ts *AuditLogTestSuite) TestAnSSOSessionIsCreatedOnceAndJoinedWithoutAnEvent() {
	signIn := ts.createSignIn("session-sso", auditSSOFlowNodes)
	secondAppID, err := testutils.CreateApplication(testutils.Application{
		Name:             ts.prefix + "session-sso-second-app",
		OUID:             signIn.ouID,
		ClientID:         ts.prefix + "session-sso-second-client",
		ClientSecret:     auditSessionClientSecret,
		RedirectURIs:     []string{"https://audit-session.example.com/callback"},
		AllowedUserTypes: []string{signIn.userType},
		AuthFlowID:       signIn.flowID,
	})
	ts.Require().NoError(err, "failed to create the second application")
	ts.T().Cleanup(func() { _ = testutils.DeleteApplication(secondAppID) })
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)

	created, first, held := ts.ssoSignIn(adminToken, signIn)
	joined, second := ts.signInStep(adminToken, secondAppID, map[string]interface{}{
		"applicationId": secondAppID, "flowType": "AUTHENTICATION", "sessionData": held})

	ts.Require().Equal("COMPLETE", second.FlowStatus, "the second sign-in completes without the password")
	sessionID := ts.sessionOf(first.Assertion)
	ts.Equal(sessionID, ts.sessionOf(second.Assertion), "the second sign-in joined the first one's session")
	perCall := ts.linesPerCall(created, joined)
	userRef := testutils.AuditRef{Type: "user", ID: signIn.userID}
	line := ts.onlyLineOf(perCall[0], "session.create", "the first sign-in")
	ts.Equal(testutils.AuditRef{Type: "session", ID: sessionID}, line.Target)
	ts.Equal(userRef, line.Actor, "the user who signed in created the session")
	ts.Equal(userRef, line.Subject)
	ts.Equal("SSO", line.Details["session_type"])
	ts.Equal(signIn.appID, line.Details["participant"])
	for _, written := range perCall[1] {
		ts.NotEqual("session.create", written.Event, "joining a session creates none")
	}
}

// A sign-out writes session.terminate for the application in the SSO session it ends, with its credentials revoked,
// and the back-channel logout dispatcher writes session.participant.notify for it, under the same trace ID, as not
// supported, since the application registered no URI.
func (ts *AuditLogTestSuite) TestASignOutWritesTheEndOfTheSession() {
	signIn := ts.createSignIn("session-signout", auditSSOFlowNodes)
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)
	_, first, held := ts.ssoSignIn(adminToken, signIn)
	sessionRef := testutils.AuditRef{Type: "session", ID: ts.sessionOf(first.Assertion)}

	signedOut := ts.signOut(ts.prefix+"session-signout-client", held)
	ts.awaitLine(signedOut, "session.participant.notify")

	written := ts.linesPerCall(signedOut)[0]
	terminated := ts.onlyLineOf(written, "session.terminate", "the sign-out")
	ts.Equal(sessionRef, terminated.Target)
	ts.Equal(map[string]string{"trigger": "sign_out", "participant": signIn.appID, "participant_ou": signIn.ouID,
		"credentials": "revoked"}, terminated.Details)
	notified := ts.onlyLineOf(written, "session.participant.notify", "the sign-out")
	ts.Equal(sessionRef, notified.Target)
	ts.Equal(map[string]string{"trigger": "sign_out", "participant": signIn.appID, "notification": "not_supported"},
		notified.Details)
}

// Deleting a user ends their sessions. Each writes session.terminate for its application, with the administrator as
// actor, and the back-channel logout dispatcher writes session.participant.notify for it, under the same trace ID, as
// not supported.
func (ts *AuditLogTestSuite) TestDeletingAUserWritesTheEndOfTheirSessions() {
	signIn := ts.createSignIn("session-delete", auditDirectFlowNodes)
	adminRef := testutils.AuditRef{Type: "user", ID: ts.adminUserID()}
	adminToken, err := testutils.GetAccessToken()
	ts.Require().NoError(err)
	_, step := ts.signInFrom(adminToken, signIn.appID, signIn.username)
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the sign-in completes")
	sessionRef := testutils.AuditRef{Type: "session", ID: ts.sessionOf(step.Assertion)}

	deleted := ts.send(http.MethodDelete, "/users/"+url.PathEscape(signIn.userID), "")
	ts.Require().Equal(http.StatusNoContent, deleted.StatusCode)
	ts.awaitLine(deleted, "session.participant.notify")

	written := ts.linesPerCall(deleted)[0]
	terminated := ts.onlyLineOf(written, "session.terminate", "the deletion")
	ts.Equal(sessionRef, terminated.Target)
	ts.Equal(adminRef, terminated.Actor, "the administrator ended the session")
	ts.Equal(map[string]string{"trigger": "subject_revocation", "participant": signIn.appID,
		"participant_ou": signIn.ouID, "credentials": "revoked"}, terminated.Details)
	notified := ts.onlyLineOf(written, "session.participant.notify", "the deletion")
	ts.Equal(sessionRef, notified.Target)
	ts.Equal(map[string]string{"trigger": "subject_revocation", "participant": signIn.appID,
		"notification": "not_supported"}, notified.Details)
}

// ssoSignIn signs the user in to the application with a password through its SSO flow, and returns the response of
// the request that completed it, its step and the SSO sessions it handed back.
func (ts *AuditLogTestSuite) ssoSignIn(token string, signIn auditSignIn) (*http.Response, *testutils.FlowStep,
	[]testutils.FlowSessionData) {
	ts.T().Helper()
	_, prompt := ts.signInStep(token, signIn.appID, map[string]interface{}{
		"applicationId": signIn.appID, "flowType": "AUTHENTICATION"})
	ts.Require().NotEqual("COMPLETE", prompt.FlowStatus, "a first sign-in asks for the password")
	response, step := ts.signInStep(token, signIn.appID, map[string]interface{}{
		"executionId":    prompt.ExecutionID,
		"inputs":         map[string]string{"username": signIn.username, "password": auditSessionPassword},
		"action":         "action_001",
		"challengeToken": prompt.ChallengeToken,
	})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the sign-in completes")
	held := make([]testutils.FlowSessionData, 0, len(step.SessionData))
	for _, issued := range step.SessionData {
		held = append(held, issued.FlowSessionData)
	}
	ts.Require().NotEmpty(held, "the sign-in hands back the SSO session it started")
	return response, step, held
}

// signOut runs RP-initiated logout for the client, then its sign-out flow with the SSO sessions, as a browser that
// holds them does, and returns the response of the flow request that ends them.
func (ts *AuditLogTestSuite) signOut(clientID string, sessions []testutils.FlowSessionData) *http.Response {
	ts.T().Helper()
	client := testutils.GetRawHTTPClient()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	logout, err := client.PostForm(testutils.TestServerURL+"/oauth2/logout", url.Values{"client_id": {clientID}})
	ts.Require().NoError(err)
	ts.Require().NoError(logout.Body.Close())
	ts.Require().Equal(http.StatusFound, logout.StatusCode, "the logout redirects to the sign-out page")
	location, err := url.Parse(logout.Header.Get("Location"))
	ts.Require().NoError(err)
	payload, err := json.Marshal(map[string]interface{}{
		"executionId": location.Query().Get("executionId"), "sessionData": sessions})
	ts.Require().NoError(err)
	response, body := ts.post(client, "/flow/execute", payload, http.Header{})
	ts.Require().Equal(http.StatusOK, response.StatusCode, string(body))
	var step testutils.FlowStep
	ts.Require().NoError(json.Unmarshal(body, &step))
	ts.Require().Equal("COMPLETE", step.FlowStatus, string(body))
	return response
}

// awaitLine waits until the call's trace ID has the event, which the back-channel logout dispatcher's worker can
// write after the call returns.
func (ts *AuditLogTestSuite) awaitLine(response *http.Response, event string) {
	ts.T().Helper()
	traceID := response.Header.Get(correlationIDHeader)
	ts.Require().NotEmpty(traceID)
	_, err := ts.reader.Await(func(line testutils.AuditLine) bool {
		return line.TraceID == traceID && line.Event == event
	})
	ts.Require().NoError(err, "the call wrote no %s", event)
}

// signInStep posts one sign-in request with the bearer token and the application's Flow Secret, as an app-native
// caller does, and returns the response and the step it got after checking the request was accepted. The step holds
// the SSO sessions it started, which the caller hands to a later sign-in.
func (ts *AuditLogTestSuite) signInStep(token, appID string, request map[string]interface{}) (*http.Response,
	*testutils.FlowStep) {
	ts.T().Helper()
	payload, err := json.Marshal(request)
	ts.Require().NoError(err)
	header := http.Header{"Authorization": {"Bearer " + token}}
	if secret := testutils.GetFlowSecret(appID); secret != "" {
		header.Set(testutils.FlowSecretHeaderName, secret)
	}
	response, body := ts.post(testutils.GetRawHTTPClient(), "/flow/execute", payload, header)
	ts.Require().Equal(http.StatusOK, response.StatusCode, string(body))
	var step testutils.FlowStep
	ts.Require().NoError(json.Unmarshal(body, &step))
	ts.Require().NotEqual("ERROR", step.FlowStatus, string(body))
	return response, &step
}

// sessionOf returns the session an assertion names.
func (ts *AuditLogTestSuite) sessionOf(assertion string) string {
	ts.T().Helper()
	claims, err := testutils.DecodeJWTPayloadMap(assertion)
	ts.Require().NoError(err)
	sessionID, _ := claims["sid"].(string)
	ts.Require().NotEmpty(sessionID, "the assertion names its session")
	return sessionID
}

// createSignIn creates an application that signs a user in with a password through a flow of the nodes, and a user,
// all removed when the test ends and named after name. The application's client is <prefix><name>-client with
// auditSessionClientSecret.
func (ts *AuditLogTestSuite) createSignIn(name string, nodes []map[string]interface{}) auditSignIn {
	ts.T().Helper()
	ouID := ts.createOrganizationUnit(name)
	userType := testutils.UserType{
		Handle:      ts.prefix + name + "-person",
		DisplayName: "Audit Session Person " + name,
		OUID:        ouID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
		},
	}
	userTypeID, err := testutils.CreateUserType(userType)
	ts.Require().NoError(err, "failed to create the session user type")
	ts.T().Cleanup(func() { _ = testutils.DeleteUserType(userTypeID) })

	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name:     "Audit Session Flow " + name,
		FlowType: "AUTHENTICATION",
		Handle:   ts.prefix + name + "-flow",
		OUID:     ouID,
		Nodes:    nodes,
	})
	ts.Require().NoError(err, "failed to create the session flow")
	ts.T().Cleanup(func() { _ = testutils.DeleteFlow(flowID) })

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:             ts.prefix + name + "-app",
		OUID:             ouID,
		ClientID:         ts.prefix + name + "-client",
		ClientSecret:     auditSessionClientSecret,
		RedirectURIs:     []string{"https://audit-session.example.com/callback"},
		AllowedUserTypes: []string{userType.Handle},
		AuthFlowID:       flowID,
	})
	ts.Require().NoError(err, "failed to create the session application")
	ts.T().Cleanup(func() { _ = testutils.DeleteApplication(appID) })

	username := ts.prefix + name + "-user"
	attributes, err := json.Marshal(map[string]interface{}{"username": username, "password": auditSessionPassword})
	ts.Require().NoError(err)
	userID, err := testutils.CreateUser(testutils.User{OUID: ouID, Type: userType.Handle, Attributes: attributes})
	ts.Require().NoError(err, "failed to create the session user")
	ts.T().Cleanup(func() { _ = testutils.DeleteUser(userID) })
	return auditSignIn{ouID: ouID, userType: userType.Handle, flowID: flowID, appID: appID, userID: userID,
		username: username}
}

// signInFrom signs the user in to the application through the flow API, from the device auditSessionDevice names.
func (ts *AuditLogTestSuite) signInFrom(token, appID, username string) (*http.Response, *common.FlowStep) {
	ts.T().Helper()
	payload, err := json.Marshal(map[string]interface{}{
		"applicationId": appID,
		"flowType":      "AUTHENTICATION",
		"inputs":        map[string]string{"username": username, "password": auditSessionPassword},
	})
	ts.Require().NoError(err)
	header := http.Header{"Authorization": {"Bearer " + token}}
	if secret := testutils.GetFlowSecret(appID); secret != "" {
		header.Set(testutils.FlowSecretHeaderName, secret)
	}
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/flow/execute",
		bytes.NewReader(payload))
	ts.Require().NoError(err)
	for key := range header {
		req.Header.Set(key, header.Get(key))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", auditSessionDevice)
	response, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	body, err := io.ReadAll(response.Body)
	ts.Require().NoError(err)
	ts.Require().NoError(response.Body.Close())
	ts.Require().Equal(http.StatusOK, response.StatusCode, string(body))
	var step common.FlowStep
	ts.Require().NoError(json.Unmarshal(body, &step))
	return response, &step
}
