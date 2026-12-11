// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ciba

import (
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	cibaSessionClientID     = "ciba_test_client_session"
	cibaSessionClientSecret = "ciba_test_secret_session"
	// Each test below has its own client: deleting a client revokes grants established up to that second, so a
	// test reusing the ID within the same second would have its grant refused.
	cibaClientInfoClientID     = "ciba_test_client_client_info"
	cibaClientInfoClientSecret = "ciba_test_secret_client_info"
	cibaSignOutClientID        = "ciba_test_client_sign_out"
	cibaSignOutClientSecret    = "ciba_test_secret_sign_out"
	cibaCapClientID            = "ciba_test_client_cap"
	cibaCapClientSecret        = "ciba_test_secret_cap"
)

// cibaSessionFlowNodes is the suite's sign-in flow with a Session node between credential
// authentication and the assertion, so the authentication establishes an SSO session. The flow
// validator requires an SSO-check node to reference it; for a CIBA request there is no session
// cookie, so that check always falls through to the credential prompt.
func cibaSessionFlowNodes() []map[string]interface{} {
	nodes := cibaSignInFlowNodes()
	for _, node := range nodes {
		// The check sits just before the credential prompt, so its failure path (the normal CIBA
		// path) lands on a PROMPT node as the validator requires.
		switch node["id"] {
		case "start":
			node["onSuccess"] = "sso_check"
		case "authorization_check":
			node["onSuccess"] = "session_main"
		}
	}
	return append(nodes,
		map[string]interface{}{
			"id":         "sso_check",
			"type":       "TASK_EXECUTION",
			"executor":   map[string]interface{}{"name": "SSOCheckExecutor"},
			"properties": map[string]interface{}{"checkpointRef": "session_main"},
			"onSuccess":  "session_main",
			"onFailure":  "prompt_credentials",
		},
		map[string]interface{}{
			"id":        "session_main",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "SessionExecutor"},
			"onSuccess": "auth_assert",
		})
}

// cibaTokensFor runs a full CIBA request as the given client and returns the issued tokens and the sessions its
// approval started, as the approving browser holds them.
func (ts *CIBATestSuite) cibaTokensFor(clientID, clientSecret string) (
	cibaTokenResult, []testutils.FlowSessionData) {
	return ts.cibaTokensFrom(clientID, clientSecret, "")
}

// cibaTokensFrom runs a CIBA request as cibaTokensFor does, with userAgent as the requesting client's User-Agent
// when it is set.
func (ts *CIBATestSuite) cibaTokensFrom(clientID, clientSecret, userAgent string) (
	cibaTokenResult, []testutils.FlowSessionData) {
	form := url.Values{}
	form.Set("login_hint", cibaTestUsername)
	form.Set("scope", "openid")
	status, bcResp := ts.cibaBackchannelAuthorizeFrom(form, clientID, clientSecret, userAgent)
	ts.Require().Equal(http.StatusOK, status, "bc-authorize should succeed")
	ts.Require().NotEmpty(bcResp.AuthReqID)

	executionID, inviteToken := ts.recoverCIBAInvite(bcResp.AuthReqID)
	approval := ts.driveCIBAFlowStep(executionID, inviteToken, bcResp.AuthReqID)
	sessions := make([]testutils.FlowSessionData, 0, len(approval.SessionData))
	for _, issued := range approval.SessionData {
		sessions = append(sessions, issued.FlowSessionData)
	}

	tokenRes := ts.cibaPollTokenAs(bcResp.AuthReqID, "", clientID, clientSecret)
	if tokenRes.statusCode == http.StatusBadRequest && tokenRes.errorCode == "slow_down" {
		time.Sleep(cibaPollIntervalSeconds * time.Second)
		tokenRes = ts.cibaPollTokenAs(bcResp.AuthReqID, "", clientID, clientSecret)
	}
	ts.Require().Equal(http.StatusOK, tokenRes.statusCode, "AUTHENTICATED request should issue tokens")
	ts.Require().NotEmpty(tokenRes.idToken, "openid scope should yield an ID token")
	return tokenRes, sessions
}

// createCIBASessionApp creates the CIBA application on a flow with a Session node, removed when the test ends.
func (ts *CIBATestSuite) createCIBASessionApp() {
	ts.createCIBASessionAppAs("CIBASessionTestApp", "auth_flow_ciba_session_test",
		cibaSessionClientID, cibaSessionClientSecret)
}

// createCIBASessionAppAs creates a CIBA application with the given client, whose authentication flow has a Session
// node and whose CIBA flow calls it. All are removed when the test ends.
func (ts *CIBATestSuite) createCIBASessionAppAs(name, flowHandle, clientID, clientSecret string) {
	signInFlowID, err := testutils.CreateFlow(testutils.Flow{
		Name:     name + " Flow",
		FlowType: "AUTHENTICATION",
		Handle:   flowHandle,
		Nodes:    cibaSessionFlowNodes(),
	})
	ts.Require().NoError(err, "Failed to create the CIBA session test flow")
	ts.T().Cleanup(func() { _ = testutils.DeleteFlow(signInFlowID) })
	cibaFlowID := ts.createCIBAFlow(name+" CIBA Flow", flowHandle+"_ciba", "username", signInFlowID)
	ts.T().Cleanup(func() { _ = testutils.DeleteFlow(cibaFlowID) })
	appID := ts.createCIBAApp(name, clientID, clientSecret,
		[]string{cibaGrantType, "refresh_token"}, signInFlowID, cibaFlowID)
	ts.T().Cleanup(func() { _ = testutils.DeleteApplication(appID) })
}

// assertCarriesTheParticipantsFamily checks the tokens name a session and carry the token family its participant
// holds, so ending the session ends them. It returns the session id.
func (ts *CIBATestSuite) assertCarriesTheParticipantsFamily(tokens cibaTokenResult) string {
	idClaims, err := testutils.DecodeJWTPayloadMap(tokens.idToken)
	ts.Require().NoError(err)
	sid, _ := idClaims["sid"].(string)
	ts.Require().NotEmpty(sid, "the ID token must name the session")
	accessClaims, err := testutils.DecodeJWTPayloadMap(tokens.accessToken)
	ts.Require().NoError(err)
	tfid, _ := accessClaims["tfid"].(string)
	ts.Require().NotEmpty(tfid, "the access token must carry its token family")

	participant, err := testutils.QueryRuntimeDB(fmt.Sprintf(
		`SELECT TFID FROM "SESSION_PARTICIPANT" WHERE SESSION_ID = '%s';`, sid))
	ts.Require().NoError(err)
	ts.Equal(tfid, participant, "the tokens must carry the participant's token family")
	return sid
}

// TestCIBATokensCarryTheirSessionAndFamily verifies CIBA tokens name the session and carry its participant's token
// family: the SSO session's when the flow establishes one, and the direct session's when it has none.
func (ts *CIBATestSuite) TestCIBATokensCarryTheirSessionAndFamily() {
	ts.createCIBASessionApp()

	tokens, _ := ts.cibaTokensFor(cibaSessionClientID, cibaSessionClientSecret)
	sid := ts.assertCarriesTheParticipantsFamily(tokens)

	// The suite's main flow has no Session node, so its tokens name the direct session the login recorded.
	directTokens, _ := ts.cibaTokensFor(cibaClientID, cibaClientSecret)
	directSid := ts.assertCarriesTheParticipantsFamily(directTokens)
	ts.NotEqual(sid, directSid, "the two logins record different sessions")
}

// TestSigningOutRevokesCIBATokens verifies that signing out with the session a CIBA approval started revokes the
// request's tokens, since they carry that session's token family.
func (ts *CIBATestSuite) TestSigningOutRevokesCIBATokens() {
	ts.createCIBASessionAppAs("CIBASignOutTestApp", "auth_flow_ciba_sign_out_test",
		cibaSignOutClientID, cibaSignOutClientSecret)
	tokens, sessions := ts.cibaTokensFor(cibaSignOutClientID, cibaSignOutClientSecret)
	ts.Require().Len(sessions, 1, "the approval started one session")
	active, err := testutils.IntrospectActive(tokens.accessToken, cibaSignOutClientID, cibaSignOutClientSecret)
	ts.Require().NoError(err)
	ts.Require().True(active, "the access token should be active before sign-out")

	ts.Require().NoError(testutils.SignOutWithSessions(tokens.idToken, sessions))

	active, err = testutils.IntrospectActive(tokens.accessToken, cibaSignOutClientID, cibaSignOutClientSecret)
	ts.Require().NoError(err)
	ts.False(active, "signing out must revoke the CIBA tokens")
}

// TestCIBATokensCappedAtSessionDeadline verifies a CIBA access token expires no later than the absolute deadline of
// the session the approval started, which a five-minute session brings well inside the token's hour.
func (ts *CIBATestSuite) TestCIBATokensCappedAtSessionDeadline() {
	original, err := testutils.MergeWritableServerConfig("session", map[string]interface{}{
		"idleTimeoutSeconds": 300, "absoluteTimeoutSeconds": 300})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() { ts.NoError(testutils.PutWritableServerConfig("session", original)) })
	ts.createCIBASessionAppAs("CIBACapTestApp", "auth_flow_ciba_cap_test", cibaCapClientID, cibaCapClientSecret)

	tokens, _ := ts.cibaTokensFor(cibaCapClientID, cibaCapClientSecret)
	sid := ts.assertCarriesTheParticipantsFamily(tokens)
	listed, err := testutils.ListedSession(testutils.GetHTTPClient(),
		"/sessions?userId="+url.QueryEscape(ts.userID), sid)
	ts.Require().NoError(err)
	ts.Require().NotNil(listed, "the session must be listed for the user")
	claims, err := testutils.DecodeJWT(tokens.accessToken)
	ts.Require().NoError(err)
	ts.LessOrEqual(int64(claims.Exp), listed.AbsoluteExpiresAt.Unix(),
		"the access token must expire no later than the session's absolute deadline")
}

// TestCIBASessionRecordsTheRequestingClient verifies a CIBA session records the client that sent the request, not
// the device that approved it, whether the flow establishes an SSO session or records a direct one.
func (ts *CIBATestSuite) TestCIBASessionRecordsTheRequestingClient() {
	ts.createCIBASessionAppAs("CIBAClientInfoTestApp", "auth_flow_ciba_client_info_test",
		cibaClientInfoClientID, cibaClientInfoClientSecret)
	const clientUserAgent = "SmartTV/1.0 (CIBA integration test)"

	for _, tc := range []struct {
		name, clientID, clientSecret, sessionType string
	}{
		{"SSO session", cibaClientInfoClientID, cibaClientInfoClientSecret, "SSO"},
		{"direct session", cibaClientID, cibaClientSecret, "DIRECT"},
	} {
		ts.Run(tc.name, func() {
			tokens, _ := ts.cibaTokensFrom(tc.clientID, tc.clientSecret, clientUserAgent)
			idClaims, err := testutils.DecodeJWTPayloadMap(tokens.idToken)
			ts.Require().NoError(err)
			sid, _ := idClaims["sid"].(string)
			ts.Require().NotEmpty(sid, "the ID token must name the session")

			listed, err := testutils.ListedSession(testutils.GetHTTPClient(),
				"/sessions?userId="+url.QueryEscape(ts.userID), sid)
			ts.Require().NoError(err)
			ts.Require().NotNil(listed, "the session must be listed for the user")
			ts.Equal(tc.sessionType, listed.Type)
			// The approval ran from the test's HTTP client, whose User-Agent is Go's default.
			ts.Equal(clientUserAgent, listed.UserAgent, "the session records the requesting client")
			ts.NotEmpty(listed.CreationIP, "the requesting client's IP is recorded")
		})
	}
}
