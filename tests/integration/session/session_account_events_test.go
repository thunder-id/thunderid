// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"encoding/json"
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// accountEventsAgentClientID is an application on the suite's flow that agents sign in to as themselves.
	accountEventsAgentClientID = "session_api_account_events_agent_client"
	// accountEventsAgentType is the agent type of the agents that sign in as themselves with a username and password.
	accountEventsAgentType = "session-api-account-events-agent"

	// The shipped flows that place and lift an agent's suspension.
	agentSuspendFlowHandle   = "default-agent-suspend-flow"
	agentUnsuspendFlowHandle = "default-agent-unsuspend-flow"
)

// runAdministrationFlow runs a shipped administration flow on the subject as the administrator, to completion.
func (ts *SessionAPITestSuite) runAdministrationFlow(handle, subject string) {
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

// createSignInAgentType creates the agent type whose agents sign in as themselves with a username and the suite's
// password, and an application on the suite's flow they sign in to. Both are deleted when the test ends.
func (ts *SessionAPITestSuite) createSignInAgentType() {
	agentTypeID, err := testutils.CreateNewAgentType(testutils.UserType{
		Handle:           accountEventsAgentType,
		DisplayName:      "Session API Account Events Agent",
		OUID:             testOUID,
		SystemAttributes: &testutils.UserTypeSystemAttributes{Display: "username"},
		Schema: map[string]any{
			"username": map[string]any{"type": "string", "required": true, "unique": true},
			"password": map[string]any{"type": "string", "credential": true},
		},
	})
	ts.Require().NoError(err, "Failed to create the agent type")
	ts.T().Cleanup(func() { ts.logCleanup("agent type", agentTypeID, testutils.DeleteAgentType) })

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:              "SessionAPIAccountEventsAgentApp",
		Description:       "Application agents sign in to as themselves",
		OUID:              testOUID,
		AuthFlowID:        ts.authFlowID,
		SignOutFlowID:     ts.signOutFlowID,
		AllowedAgentTypes: []string{accountEventsAgentType},
		InboundAuthConfig: []map[string]interface{}{{
			"type": "oauth2",
			"config": map[string]interface{}{
				"clientId":                accountEventsAgentClientID,
				"clientSecret":            clientSecret,
				"redirectUris":            []string{redirectURI},
				"grantTypes":              []string{"authorization_code"},
				"responseTypes":           []string{"code"},
				"tokenEndpointAuthMethod": "client_secret_basic",
				"scopes":                  []string{"openid"},
			},
		}},
	})
	ts.Require().NoError(err, "Failed to create the agent application")
	ts.T().Cleanup(func() { ts.logCleanup("application", appID, testutils.DeleteApplication) })
}

// An agent that signs in as itself owns its session, and the session ends with every grant in it when the agent is
// suspended or deleted.
func (ts *SessionAPITestSuite) TestAnAgentsOwnSessionsEndWhenItIsSuspendedOrDeleted() {
	ts.createSignInAgentType()

	for _, tc := range []struct {
		name     string
		username string
		end      func(agentID string)
	}{
		{"suspended", "session_api_suspended_agent", func(agentID string) {
			ts.runAdministrationFlow(agentSuspendFlowHandle, agentID)
			ts.T().Cleanup(func() { ts.runAdministrationFlow(agentUnsuspendFlowHandle, agentID) })
		}},
		{"deleted", "session_api_deleted_agent", func(agentID string) {
			ts.Require().NoError(testutils.DeleteAgent(agentID), "failed to delete the agent")
		}},
	} {
		ts.Run(tc.name, func() {
			agentID, err := testutils.CreateAgent(testutils.Agent{
				OUID:       testOUID,
				Type:       accountEventsAgentType,
				Attributes: map[string]any{"username": tc.username, "password": testPassword},
			})
			ts.Require().NoError(err, "Failed to create the agent")
			ts.T().Cleanup(func() { ts.logCleanup("agent", agentID, testutils.DeleteAgent) })

			tokens := ts.signInAs(ts.newSessionClient(), accountEventsAgentClientID, clientSecret, tc.username,
				"openid", "agent_"+tc.name)
			ts.Require().Equal(agentID, ts.tokenClaim(tokens.AccessToken, "sub"), "the agent signs in as itself")
			ts.Require().Equal("1", ts.runtimeCount(`SELECT COUNT(*) FROM "SESSION" WHERE SUBJECT_ID = '%s';`,
				agentID), "the agent owns the session its sign-in recorded")

			tc.end(agentID)

			ts.Equal("0", ts.runtimeCount(`SELECT COUNT(*) FROM "SESSION" WHERE SUBJECT_ID = '%s';`, agentID),
				"every session the agent owns ends")
			ts.False(ts.introspectActive(tokens.AccessToken), "the grant in the agent's session is revoked")
		})
	}
}
