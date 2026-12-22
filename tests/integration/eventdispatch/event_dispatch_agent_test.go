// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventdispatch

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	agentSuspendFlowHandle   = "default-agent-suspend-flow"
	agentUnsuspendFlowHandle = "default-agent-unsuspend-flow"
	agentSecret              = "event_dispatch_agent_secret"
)

// TestSuspendedAgentReachesTheSETReceiver suspends an agent through the shipped administration flow and
// checks the SET receiver hears of both its subject and its client, each bounded at the suspension, and
// that the receiver rule then rejects a token the agent was issued before it.
func (ts *EventDispatchTestSuite) TestSuspendedAgentReachesTheSETReceiver() {
	agentID, agentClientID := ts.createAgent("event-dispatch-suspended-agent", "event_dispatch_suspended_agent")
	defer ts.deleteAgent(agentID)
	token := ts.agentToken(agentClientID)
	ts.settle()

	ts.runAdministrationFlow(agentSuspendFlowHandle, agentID)
	defer ts.runAdministrationFlow(agentUnsuspendFlowHandle, agentID)

	found, entries := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"subject":   formatWithValue("subject", "sub", agentID),
		"client_id": formatWithValue("client_id", "client_id", agentClientID),
	})
	ts.Contains(found["subject"], "revoked_at", "a suspension revokes only tokens issued before it")
	ts.Contains(found["client_id"], "revoked_at", "a suspension revokes only tokens issued before it")

	claims, err := testutils.DecodeJWTPayloadMap(token)
	ts.Require().NoError(err)
	ts.True(rejects(entries, claims), "the agent's earlier token must be rejected")
}

// TestAgentSecretRegenerationReachesTheSETReceiver regenerates an agent's client secret and checks the SET
// receiver hears of its client, bounded at the regeneration, and of no subject entry for it.
func (ts *EventDispatchTestSuite) TestAgentSecretRegenerationReachesTheSETReceiver() {
	agentID, agentClientID := ts.createAgent("event-dispatch-regenerated-agent", "event_dispatch_regenerated_agent")
	defer ts.deleteAgent(agentID)
	token := ts.agentToken(agentClientID)
	ts.settle()

	req, err := http.NewRequest(http.MethodPost,
		testutils.TestServerURL+"/agents/"+agentID+"/client-secret/regenerate", nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	body, _ := io.ReadAll(resp.Body)
	ts.Require().NoError(resp.Body.Close())
	ts.Require().Equal(http.StatusOK, resp.StatusCode, string(body))

	found, entries := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"client_id": formatWithValue("client_id", "client_id", agentClientID),
	})
	ts.Contains(found["client_id"], "revoked_at", "a new secret revokes only tokens issued before it")
	for _, entry := range entries {
		ts.False(formatWithValue("subject", "sub", agentID)(entry), "a secret change does not revoke the subject")
	}

	claims, err := testutils.DecodeJWTPayloadMap(token)
	ts.Require().NoError(err)
	ts.True(rejects(entries, claims), "the agent's token issued with the old secret must be rejected")
}

// TestDeletedAgentReachesTheSETReceiver deletes an agent and checks the SET receiver hears of both its
// subject and its client.
func (ts *EventDispatchTestSuite) TestDeletedAgentReachesTheSETReceiver() {
	agentID, agentClientID := ts.createAgent("event-dispatch-deleted-agent", "event_dispatch_deleted_agent")
	token := ts.agentToken(agentClientID)
	ts.settle()

	ts.deleteAgent(agentID)

	_, entries := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"subject":   formatWithValue("subject", "sub", agentID),
		"client_id": formatWithValue("client_id", "client_id", agentClientID),
	})
	claims, err := testutils.DecodeJWTPayloadMap(token)
	ts.Require().NoError(err)
	ts.True(rejects(entries, claims), "the deleted agent's token must be rejected")
}

// createAgent creates an agent in the suite's unit with a client_credentials client, and returns its id and
// client id.
func (ts *EventDispatchTestSuite) createAgent(name, agentClientID string) (string, string) {
	agentID, err := testutils.CreateAgent(testutils.Agent{
		OUID: ts.ouID, Type: "default", Attributes: map[string]interface{}{"name": name},
		AuthFlowID: ts.authFlowID,
		InboundAuthConfig: []testutils.AgentInboundAuthConfig{{
			Type: "oauth2",
			Config: &testutils.AgentOAuthConfig{
				ClientID: agentClientID, ClientSecret: agentSecret,
				GrantTypes:              []string{"client_credentials"},
				TokenEndpointAuthMethod: "client_secret_basic",
			},
		}},
	})
	ts.Require().NoError(err)
	ts.Require().NotEmpty(agentID)
	return agentID, agentClientID
}

// deleteAgent deletes an agent.
func (ts *EventDispatchTestSuite) deleteAgent(agentID string) {
	ts.Require().NoError(testutils.DeleteAgent(agentID))
}

// agentToken issues a client_credentials access token to the agent's client.
func (ts *EventDispatchTestSuite) agentToken(agentClientID string) string {
	result, err := testutils.RequestClientCredentialsToken(agentClientID, agentSecret, "", "")
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, result.StatusCode, string(result.Body))
	ts.Require().NotNil(result.Token)
	return result.Token.AccessToken
}

// runAdministrationFlow runs a shipped administration flow against a subject as the administrator and
// requires it to complete.
func (ts *EventDispatchTestSuite) runAdministrationFlow(handle, subject string) {
	flowID, err := testutils.GetFlowIDByHandle(handle, "ADMINISTRATION")
	ts.Require().NoError(err, "the %s flow must ship", handle)
	token, err := testutils.GetAccessToken()
	ts.Require().NoError(err)
	status, raw, err := testutils.ExecuteFlowRaw(nil, token,
		map[string]interface{}{"flowId": flowID, "inputs": map[string]string{"subject": subject}})
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	var answer struct {
		FlowStatus string `json:"flowStatus"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &answer))
	ts.Require().Equal("COMPLETE", answer.FlowStatus, string(raw))
}

// awaitSETEntries reads the SET receiver's requests until, for each name, some entry satisfies its
// predicate. It returns the first entry found for each name, and every entry seen, for the receiver rule.
func (ts *EventDispatchTestSuite) awaitSETEntries(want map[string]func(map[string]any) bool) (
	map[string]map[string]any, []map[string]any) {
	found := make(map[string]map[string]any, len(want))
	var all []map[string]any
	deadline := time.After(waitForDelivery)
	for len(found) < len(want) {
		select {
		case request := <-ts.received:
			if request.path != "/set" {
				continue
			}
			for _, entry := range ts.setEntries(request) {
				all = append(all, entry)
				for name, matches := range want {
					if _, done := found[name]; !done && matches(entry) {
						found[name] = entry
					}
				}
			}
		case <-deadline:
			ts.FailNowf("timed out", "found %d of %d entries: %v", len(found), len(want), found)
		}
	}
	return found, all
}

// formatWithValue matches an entry of the format whose claim has the value.
func formatWithValue(format, claim, value string) func(map[string]any) bool {
	return func(entry map[string]any) bool {
		return entry["format"] == format && entry[claim] == value
	}
}
