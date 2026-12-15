// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// Each test has its own client IDs, since deleting an application revokes its client ID's grants, including those
// issued later in the same second.
const (
	// agentSignInClientID is an application on the suite's flow that agents sign in to as themselves.
	agentSignInClientID = "session_api_agent_sign_in_client"
	// agentDirectClientID is an application on a flow without a session step that agents sign in to as themselves.
	agentDirectClientID = "session_api_agent_direct_client"
	// agentDeletedClientID is an application on the suite's flow that an agent deleted later signs in to.
	agentDeletedClientID = "session_api_agent_deleted_client"
	// agentOUClientID is an application on the suite's flow that an agent of the suite's unit signs in to.
	agentOUClientID = "session_api_agent_ou_client"
	// agentChildClientID is an application shared into a child unit, which agents there sign in to as themselves.
	agentChildClientID = "session_api_agent_child_client"
	// signInAgentType is the agent type of the agents that sign in as themselves with a username and password.
	signInAgentType = "session-api-sign-in-agent"
)

// createSignInAgent creates an agent that signs in as itself with a username and the suite's password, and its own
// agent type, whose display attribute is the username. Both are deleted when the test ends.
func (ts *SessionAPITestSuite) createSignInAgent(username string) string {
	agentTypeID, err := testutils.CreateNewAgentType(testutils.UserType{
		Handle:           signInAgentType,
		DisplayName:      "Session API Sign-In Agent",
		OUID:             testOUID,
		SystemAttributes: &testutils.UserTypeSystemAttributes{Display: "username"},
		Schema: map[string]any{
			"username": map[string]any{"type": "string", "required": true, "unique": true},
			"password": map[string]any{"type": "string", "credential": true},
		},
	})
	ts.Require().NoError(err, "Failed to create the agent type")
	ts.T().Cleanup(func() { ts.logCleanup("agent type", agentTypeID, testutils.DeleteAgentType) })
	return ts.createAgentIn(testOUID, username)
}

// createAgentIn creates an agent of the sign-in agent type in the organization unit. It is deleted when the test ends.
func (ts *SessionAPITestSuite) createAgentIn(ouID, username string) string {
	agentID, err := testutils.CreateAgent(testutils.Agent{
		OUID:       ouID,
		Type:       signInAgentType,
		Attributes: map[string]any{"username": username, "password": testPassword},
	})
	ts.Require().NoError(err, "Failed to create the agent")
	ts.T().Cleanup(func() { ts.logCleanup("agent", agentID, testutils.DeleteAgent) })
	return agentID
}

// createAgentApplication creates an application on the flow that agents of the sign-in agent type sign in to as
// themselves. It is deleted when the test ends.
func (ts *SessionAPITestSuite) createAgentApplication(name, cID, authFlowID string) string {
	appID := ts.createApplication(name, cID, clientSecret, authFlowID, []string{"authorization_code"}, signInAgentType)
	ts.T().Cleanup(func() { ts.logCleanup("application", appID, testutils.DeleteApplication) })
	return appID
}

// An agent's own sessions, SSO and direct, are listed by agentId and by application with subjectType agent. userId and
// agentId each reach only their own kind of subject, and revoking by agentId ends every session of the agent.
func (ts *SessionAPITestSuite) TestAdminListsAndRevokesAnAgentsSessions() {
	const agentUsername = "session_api_agent_bot"
	agentID := ts.createSignInAgent(agentUsername)
	appID := ts.createAgentApplication("SessionAPIAgentApp", agentSignInClientID, ts.authFlowID)
	ts.createAgentApplication("SessionAPIAgentDirectApp", agentDirectClientID, ts.directFlowID)
	userID := ts.createUser("session_api_agent_peer_user")
	peer := ts.signIn(ts.newSessionClient(), "session_api_agent_peer_user", "openid", "agent_peer")

	sso := ts.signInAs(ts.newSessionClient(), agentSignInClientID, clientSecret, agentUsername, "openid", "agent_1")
	ts.Require().Equal(agentID, ts.tokenClaim(sso.AccessToken, "sub"), "the agent signs in as itself")
	direct := ts.signInAs(ts.newSessionClient(), agentDirectClientID, clientSecret, agentUsername, "openid",
		"agent_2")
	admin := testutils.GetHTTPClient()

	var byAgent testutils.SessionListView
	status, raw := ts.getSessions(admin, "/sessions?agentId="+url.QueryEscape(agentID), &byAgent)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Require().Equal(2, byAgent.TotalResults, "each sign-in records a session the agent owns: %s", raw)
	types := make([]string, 0, len(byAgent.Sessions))
	for _, s := range byAgent.Sessions {
		ts.Equal("agent", s.SubjectType, raw)
		ts.Equal(agentID, s.SubjectID, raw)
		ts.Equal(agentUsername, s.SubjectDisplayName, "the agent's display attribute is resolved")
		types = append(types, s.Type)
	}
	ts.ElementsMatch([]string{"SSO", "DIRECT"}, types, raw)

	var byApp testutils.SessionListView
	status, raw = ts.getSessions(admin, "/sessions?appId="+url.QueryEscape(appID), &byApp)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Require().Len(byApp.Sessions, 1, raw)
	ts.Equal("agent", byApp.Sessions[0].SubjectType, "the application's listing says the subject is an agent")

	for path, owner := range map[string]string{
		"/sessions?userId=" + url.QueryEscape(agentID): "an agent's ID given as userId",
		"/sessions?agentId=" + url.QueryEscape(userID): "a user's ID given as agentId",
	} {
		var none testutils.SessionListView
		status, raw = ts.getSessions(admin, path, &none)
		ts.Require().Equal(http.StatusOK, status, raw)
		ts.Zero(none.TotalResults, "%s lists no session: %s", owner, raw)
	}
	ts.Empty(ts.revoke(admin, "/sessions?userId="+url.QueryEscape(agentID)),
		"an agent's ID given as userId revokes no session")
	ts.True(ts.introspectActive(sso.AccessToken), "the agent's sessions are untouched")

	revoked := ts.revoke(admin, "/sessions?agentId="+url.QueryEscape(agentID))
	ts.Require().Len(revoked, 2, "every session of the agent is revoked")
	for _, s := range revoked {
		ts.Equal("agent", s.SubjectType)
		ts.Require().NotEmpty(s.Participants)
		ts.Equal("revoked", s.Participants[0].Credentials, "the application's grant is revoked")
	}
	ts.False(ts.introspectActive(sso.AccessToken), "the SSO session's token is revoked")
	ts.False(ts.introspectActive(direct.AccessToken), "the direct session's token is revoked")
	var after testutils.SessionListView
	status, raw = ts.getSessions(admin, "/sessions?agentId="+url.QueryEscape(agentID), &after)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Zero(after.TotalResults, "no session of the agent is left")
	ts.True(ts.introspectActive(peer.AccessToken), "the user's session is untouched")
}

// Deleting an agent ends its sessions, and its ID then lists and revokes none, without an error.
func (ts *SessionAPITestSuite) TestDeletedAgentHasNoSessionsLeft() {
	const agentUsername = "session_api_agent_deleted_bot"
	agentID := ts.createSignInAgent(agentUsername)
	ts.createAgentApplication("SessionAPIAgentDeletedApp", agentDeletedClientID, ts.authFlowID)
	ts.signInAs(ts.newSessionClient(), agentDeletedClientID, clientSecret, agentUsername, "openid", "agent_deleted_1")
	admin := testutils.GetHTTPClient()
	path := "/sessions?agentId=" + url.QueryEscape(agentID)

	var before testutils.SessionListView
	status, raw := ts.getSessions(admin, path, &before)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Require().Equal(1, before.TotalResults, "the agent has a session before it's deleted: %s", raw)

	ts.Require().NoError(testutils.DeleteAgent(agentID), "delete the agent")
	var after testutils.SessionListView
	status, raw = ts.getSessions(admin, path, &after)
	ts.Require().Equal(http.StatusOK, status, "a deleted agent's ID is answered, not refused: %s", raw)
	ts.Zero(after.TotalResults, "deleting the agent ended its session: %s", raw)
	ts.Empty(ts.revoke(admin, path), "a deleted agent's ID revokes nothing")
}

// A child unit's administrator can neither list nor revoke an agent's sessions recorded under the parent unit, but
// lists and revokes those of an agent that signed in under the child. The parent's administrator lists its own.
func (ts *SessionAPITestSuite) TestAgentSessionsAreConfinedToTheCallersUnit() {
	const (
		agentUsername      = "session_api_agent_ou_bot"
		childAgentUsername = "session_api_agent_ou_child_bot"
		childIdentifier    = "https://session-api-agent-child.example.com/system"
		parentIdentifier   = "https://session-api-agent-parent.example.com/system"
	)
	childOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "session-api-agent-child", Name: "session-api-agent-child", Parent: &testOUID,
	})
	ts.Require().NoError(err, "create the child OU")
	ts.childOUIDs = append(ts.childOUIDs, childOUID)

	agentID := ts.createSignInAgent(agentUsername)
	ts.createAgentApplication("SessionAPIAgentOUApp", agentOUClientID, ts.authFlowID)
	tokens := ts.signInAs(ts.newSessionClient(), agentOUClientID, clientSecret, agentUsername, "openid", "agent_ou_1")
	childAgentID := ts.createAgentIn(childOUID, childAgentUsername)
	childAppID := ts.createAgentApplication("SessionAPIAgentChildApp", agentChildClientID, ts.authFlowID)
	ts.Require().NoError(testutils.ShareApplicationWithChildUnits(childAppID), "share the app into the child")
	ts.signInUnder(ts.newSessionClient(), childOUID, agentChildClientID, childAgentUsername, "agent_ou_child")
	path := "/sessions?agentId=" + url.QueryEscape(agentID)
	childPath := "/sessions?agentId=" + url.QueryEscape(childAgentID)

	childRS := ts.createSessionResourceServer(childOUID, childIdentifier)
	parentRS := ts.createSessionResourceServer(testOUID, parentIdentifier)
	var signInApps testutils.OUSignInApps
	defer func() { ts.NoError(signInApps.DeleteAll()) }()
	childViewer := testutils.GetHTTPClientWithToken(ts.orgSessionToken(&signInApps, childOUID, childRS,
		childIdentifier, "session_api_agent_child_viewer", "org:session:view"))
	childRevoker := testutils.GetHTTPClientWithToken(ts.orgSessionToken(&signInApps, childOUID, childRS,
		childIdentifier, "session_api_agent_child_revoker", "org:session:delete"))
	parentViewer := testutils.GetHTTPClientWithToken(ts.orgSessionToken(&signInApps, testOUID, parentRS,
		parentIdentifier, "session_api_agent_parent_viewer", "org:session:view"))

	var fromChild testutils.SessionListView
	status, raw := ts.getSessions(childViewer, path, &fromChild)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Zero(fromChild.TotalResults, "the child's administrator can't see the agent's sessions: %s", raw)
	ts.Empty(ts.revoke(childRevoker, path), "the child's administrator can't revoke the agent's sessions")
	ts.True(ts.introspectActive(tokens.AccessToken), "the agent's session is untouched")

	var inChild testutils.SessionListView
	status, raw = ts.getSessions(childViewer, childPath, &inChild)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Require().Equal(1, inChild.TotalResults, "the child's administrator sees its own agent's session: %s", raw)
	ts.Equal("agent", inChild.Sessions[0].SubjectType)
	ts.assertOnlyUnderUnit(inChild.Sessions[0], childOUID)
	revoked := ts.revoke(childRevoker, childPath)
	ts.Require().Len(revoked, 1, "the child's administrator revokes its own agent's session")
	ts.assertOnlyUnderUnit(revoked[0], childOUID)
	ts.True(ts.introspectActive(tokens.AccessToken), "the parent's agent session is untouched")

	var fromParent testutils.SessionListView
	status, raw = ts.getSessions(parentViewer, path, &fromParent)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Require().Equal(1, fromParent.TotalResults, "the parent's administrator sees the agent's session: %s", raw)
	ts.Equal("agent", fromParent.Sessions[0].SubjectType)
	ts.assertOnlyUnderUnit(fromParent.Sessions[0], testOUID)
}
