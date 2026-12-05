// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package session

import (
	"fmt"
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// lastGrantClientID is an application on a flow without a session step, which revokes its own tokens.
const lastGrantClientID = "session_api_last_grant_client"

// revokeToken revokes the token as the client through the RFC 7009 endpoint.
func (ts *SessionAPITestSuite) revokeToken(cID, cSecret, token string) {
	ts.T().Helper()
	form := url.Values{}
	form.Set("token", token)
	status, raw := ts.tokenRequest(testutils.GetRawHTTPClient(), "/oauth2/revoke", cID, cSecret, form)
	ts.Require().Equal(http.StatusOK, status, "the revocation failed: %s", raw)
}

// sessionIDsOf returns the IDs of the user's live sessions, as an administrator lists them.
func (ts *SessionAPITestSuite) sessionIDsOf(userID string) []string {
	ts.T().Helper()
	var list testutils.SessionListView
	status, raw := ts.getSessions(testutils.GetHTTPClient(), "/sessions?userId="+url.QueryEscape(userID), &list)
	ts.Require().Equal(http.StatusOK, status, raw)
	ids := make([]string, 0, len(list.Sessions))
	for _, s := range list.Sessions {
		ids = append(ids, s.ID)
	}
	return ids
}

// runtimeCount runs a COUNT(*) query on the runtime database and returns its result.
func (ts *SessionAPITestSuite) runtimeCount(query string, args ...interface{}) string {
	ts.T().Helper()
	count, err := testutils.QueryRuntimeDB(fmt.Sprintf(query, args...))
	ts.Require().NoError(err, "failed to query the runtime database")
	return count
}

// A client that revokes the only grant of a direct session ends the session, whether it revokes the refresh token,
// which names the session, or an access token, which names only the grant's token family. The session is no longer
// listed, its row is gone, and the grant's refresh token no longer works.
func (ts *SessionAPITestSuite) TestRevokingTheOnlyGrantEndsADirectSession() {
	const username = "session_api_last_grant_user"
	userID := ts.createUser(username)
	appID := ts.createApplication("SessionAPILastGrantApp", lastGrantClientID, clientSecret, ts.directFlowID,
		[]string{"authorization_code", "refresh_token"})
	defer ts.logCleanup("application", appID, testutils.DeleteApplication)

	for _, tc := range []struct {
		name    string
		state   string
		tokenOf func(*testutils.TokenResponse) string
	}{
		{"refresh token", "last_grant_refresh", func(t *testutils.TokenResponse) string { return t.RefreshToken }},
		{"access token", "last_grant_access", func(t *testutils.TokenResponse) string { return t.AccessToken }},
	} {
		ts.Run(tc.name, func() {
			tokens := ts.signInAs(ts.newSessionClient(), lastGrantClientID, clientSecret, username, "openid", tc.state)
			sessionID := ts.tokenClaim(tokens.IDToken, "sid")
			ts.Require().NotEmpty(sessionID, "the sign-in names its direct session")
			ts.Require().Contains(ts.sessionIDsOf(userID), sessionID, "the direct session is listed")

			ts.revokeToken(lastGrantClientID, clientSecret, tc.tokenOf(tokens))

			ts.NotContains(ts.sessionIDsOf(userID), sessionID, "the session ends with its last grant")
			ts.Equal("0", ts.runtimeCount(`SELECT COUNT(*) FROM "SESSION" WHERE SESSION_ID = '%s';`, sessionID),
				"the session's row is deleted")
			_, err := testutils.RefreshAccessToken(lastGrantClientID, clientSecret, tokens.RefreshToken)
			ts.Error(err, "the revoked grant's refresh token no longer works")
		})
	}
}

// A client that revokes its grant in an SSO session leaves the session to the user. The session is still listed,
// without the client, and the client signs in again through it without credentials, under a new token family.
func (ts *SessionAPITestSuite) TestRevokingAGrantKeepsAnSSOSession() {
	const username = "session_api_sso_grant_user"
	userID := ts.createUser(username)
	browser := ts.newSessionClient()
	tokens := ts.signIn(browser, username, "openid", "sso_grant_1")
	sessionID := ts.tokenClaim(tokens.IDToken, "sid")
	revokedFamily := ts.tokenClaim(tokens.AccessToken, "tfid")
	ts.Require().NotEmpty(sessionID, "the sign-in names its SSO session")

	ts.revokeToken(clientID, clientSecret, tokens.RefreshToken)

	ts.Contains(ts.sessionIDsOf(userID), sessionID, "the SSO session continues")
	ts.Equal("0", ts.runtimeCount(`SELECT COUNT(*) FROM "SESSION_PARTICIPANT" WHERE SESSION_ID = '%s';`,
		sessionID), "the revoked grant's participant is removed")

	ts.True(ts.ssoSatisfies(browser, clientID, "sso_grant_2"), "the client signs in again through the session")
	ts.Equal("1", ts.runtimeCount(`SELECT COUNT(*) FROM "SESSION_PARTICIPANT" WHERE SESSION_ID = '%s' `+
		`AND TFID <> '%s';`, sessionID, revokedFamily), "the client takes part again, under a new token family")
}
