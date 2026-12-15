// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sso

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var sessionConfigURL = testutils.TestServerURL + "/server-config/session"

const (
	// A second application bound to the suite's SSO authentication flow, so it shares the per-flow
	// session that the main application keeps alive by refreshing tokens.
	refreshPeerClientID     = "sso_refresh_peer_client"
	refreshPeerClientSecret = "sso_refresh_peer_secret" //nolint:gosec // test credential
)

// SSO session timeouts are read from the session section each time a session uses them, so a write
// applies at once, with no restart. Every test here restores the original configuration, so a failure
// cannot leave the rest of the run with second-scale session lifetimes.
func (ts *SSOLogoutTestSuite) writableSessionConfig() string {
	req, err := http.NewRequest(http.MethodGet, sessionConfigURL, nil)
	ts.Require().NoError(err)

	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err, "failed to read session server config")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, "failed to read session config: %s", string(body))

	var layers struct {
		Writable json.RawMessage `json:"writable"`
	}
	ts.Require().NoError(json.Unmarshal(body, &layers))

	if len(layers.Writable) == 0 {
		return "{}"
	}
	return string(layers.Writable)
}

// putSessionConfig replaces the writable layer of the session section.
func (ts *SSOLogoutTestSuite) putSessionConfig(body string) {
	ts.Require().NoError(testutils.PutWritableServerConfig("session", []byte(body)),
		"failed to update session config with %s", body)
}

// applySessionTimeouts writes the given timeouts, which the next session use reads, registering the
// restore before making any change so a mid-test failure still returns the deployment to its original
// lifetimes.
//
// idle must not exceed absolute, and must be longer than the deployment's activity refresh interval
// (one second on the integration server); configuration validation refuses it otherwise.
func (ts *SSOLogoutTestSuite) applySessionTimeouts(idle, absolute int64) {
	original := ts.writableSessionConfig()
	ts.T().Cleanup(func() {
		ts.putSessionConfig(original)
	})

	ts.putSessionConfig(fmt.Sprintf(`{"idleTimeoutSeconds":%d,"absoluteTimeoutSeconds":%d}`, idle, absolute))
}

// sessionSurvives reports whether a fresh authorize is satisfied by the existing SSO session. A
// live session completes the flow on its initial step; an expired one falls through to the
// credential prompt.
func (ts *SSOLogoutTestSuite) sessionSurvives(client *http.Client, state string) bool {
	_, executionID := ts.authorize(client, "openid", state)
	step := ts.flowExecute(client, map[string]interface{}{"executionId": executionID})
	return step.FlowStatus == "COMPLETE"
}

// assertRefreshRejected checks that a refresh is refused the same way as any other invalid refresh token.
func (ts *SSOLogoutTestSuite) assertRefreshRejected(refreshToken, msg string) {
	result, err := testutils.RefreshAccessTokenRaw(clientID, clientSecret, refreshToken, "")
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusBadRequest, result.StatusCode, "%s: %s", msg, string(result.Body))

	var body map[string]interface{}
	ts.Require().NoError(json.Unmarshal(result.Body, &body))
	ts.Equal("invalid_grant", body["error"], msg)
}

// putSessionConfigExpectingRejection writes a session configuration that validation must refuse,
// and returns the response body for the assertion.
func (ts *SSOLogoutTestSuite) putSessionConfigExpectingRejection(body string) string {
	status, respBody, err := testutils.PutWritableServerConfigWithStatus("session", []byte(body))
	ts.Require().NoError(err, "failed to send session config update")
	ts.Require().Equal(http.StatusBadRequest, status,
		"an incoherent session configuration must be refused, got %d for %s: %s", status, body, string(respBody))

	return string(respBody)
}

// An incoherent set of session timeouts is refused when it is written, before any session reads it.
// These are the combinations that would let a session behave in a way the deadlines are meant to
// prevent.
func (ts *SSOLogoutTestSuite) TestSessionConfig_IncoherentTimeoutsRejected() {
	// The write is expected to fail, but restore the original on the way out regardless, so a
	// regression that lets one through cannot leave the rest of the run misconfigured.
	original := ts.writableSessionConfig()
	ts.T().Cleanup(func() {
		ts.putSessionConfig(original)
	})

	ts.Run("negative timeout", func() {
		ts.putSessionConfigExpectingRejection(`{"idleTimeoutSeconds":-1}`)
	})

	ts.Run("idle beyond absolute", func() {
		// An idle deadline past the absolute cap could never be reached, so the pair is meaningless.
		ts.putSessionConfigExpectingRejection(`{"idleTimeoutSeconds":600,"absoluteTimeoutSeconds":300}`)
	})

	ts.Run("idle not above the activity refresh interval", func() {
		// The deployment's refresh interval bounds how stale the persisted idle deadline may be. An idle
		// window no longer than it could let an active session be skipped past its own deadline.
		ts.putSessionConfigExpectingRejection(`{"idleTimeoutSeconds":1,"absoluteTimeoutSeconds":600}`)
	})
}

// An SSO session left untouched past its idle timeout must not satisfy a later authorize, so an
// abandoned browser session cannot skip authentication indefinitely. It also leaves both session listings,
// although the row stays in the table until cleanup, because the listings apply the liveness rule in SQL.
// Its refresh tokens stop working too, though their own lifetime is much longer.
func (ts *SSOLogoutTestSuite) TestSSOSession_IdleTimeoutForcesReauthentication() {
	// A generous absolute timeout isolates the idle deadline as the only thing that can expire.
	ts.applySessionTimeouts(2, 600)

	const username = "sso_idle_timeout_user"
	userID := ts.createUser(username)
	adminList := "/sessions?userId=" + url.QueryEscape(userID)
	client := ts.newSessionClient()
	tokens := ts.loginTokens(client, username, "idle_timeout_state_1")
	ts.Require().NotEmpty(ts.ssoCookieNames(client), "an SSO cookie should be set after first login")
	ts.Require().NotEmpty(tokens.RefreshToken, "a refresh token should be issued")

	ts.Require().True(ts.sessionSurvives(client, "idle_timeout_state_2"),
		"the session should still be live immediately after login")
	var before testutils.SessionListView
	status, raw, err := testutils.GetSessions(testutils.GetHTTPClient(), adminList, &before)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Require().Equal(1, before.TotalResults, "the session is listed while it is live")

	// Idle past the deadline with no activity at all. Listing does not touch the session.
	time.Sleep(4 * time.Second)

	var after testutils.SessionListView
	status, raw, err = testutils.GetSessions(testutils.GetHTTPClient(), adminList, &after)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Zero(after.TotalResults, "the idle-expired session is gone from the admin list")
	var mine testutils.SessionListView
	status, raw, err = testutils.GetSessions(testutils.GetHTTPClientWithToken(tokens.AccessToken), "/users/me/sessions",
		&mine)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, status, raw)
	ts.Zero(mine.TotalResults, "the idle-expired session is gone from the user's own list")

	ts.False(ts.sessionSurvives(client, "idle_timeout_state_3"),
		"an idle-expired session must not skip authentication")
	ts.assertRefreshRejected(tokens.RefreshToken, "a refresh after the idle deadline must be rejected")
}

// The absolute timeout caps total session lifetime regardless of activity, so a session kept alive
// by continued use is still retired once it is old enough, and its refresh tokens stop working with it.
func (ts *SSOLogoutTestSuite) TestSSOSession_AbsoluteTimeoutForcesReauthentication() {
	// Idle equals absolute so that refreshing activity mid-way slides the idle deadline beyond the
	// absolute one, leaving the absolute cap as the only reason the session can expire. Ten seconds leaves
	// a slow run time to exchange the code and use the session before the deadline.
	ts.applySessionTimeouts(10, 10)

	client := ts.newSessionClient()
	tokens := ts.loginTokens(client, ssoReuseUsername, "absolute_timeout_state_1")
	ts.Require().NotEmpty(tokens.RefreshToken, "a refresh token should be issued")
	deadline := ts.sessionDeadline(tokens)

	// Use the session inside the idle window. This slides the idle deadline forward but must not move
	// the absolute one.
	time.Sleep(3 * time.Second)
	ts.Require().True(ts.sessionSurvives(client, "absolute_timeout_state_2"),
		"the session should still be live within both deadlines")

	// Wait until a second past the absolute deadline, still inside the idle window the activity above
	// moved (at least 13s from login), so only the absolute timeout can end the session.
	time.Sleep(time.Until(time.Unix(deadline+1, 0)))

	ts.False(ts.sessionSurvives(client, "absolute_timeout_state_3"),
		"a session past its absolute timeout must not skip authentication even when recently used")
	ts.assertRefreshRejected(tokens.RefreshToken, "a refresh after the absolute deadline must be rejected")
}

// An application that keeps a user signed in by refreshing tokens is using the SSO session, so a
// refresh inside the idle window must slide the idle deadline. Another application on the same flow
// then still signs the user in silently after the original idle deadline has passed.
func (ts *SSOLogoutTestSuite) TestSSOSession_TokenRefreshExtendsIdleTimeout() {
	// A generous absolute timeout isolates the idle deadline as the only thing that can expire.
	ts.applySessionTimeouts(6, 600)
	ts.createParticipantApplication("SSORefreshPeerApp", refreshPeerClientID, refreshPeerClientSecret)

	client := ts.newSessionClient()
	token := ts.loginTokens(client, ssoReuseUsername, "refresh_idle_state_1")
	ts.Require().NotEmpty(token.RefreshToken, "a refresh token should be issued to the main application")

	// Refresh inside the idle window and past the activity-refresh throttle.
	time.Sleep(3 * time.Second)
	_, err := testutils.RefreshAccessToken(clientID, clientSecret, token.RefreshToken)
	ts.Require().NoError(err, "the refresh token grant should succeed")

	// Now past the original idle deadline (about 7s since login) but inside the one the refresh moved
	// (about 4s since the refresh), so only the refresh can have kept the session alive.
	time.Sleep(4 * time.Second)

	ts.True(ts.ssoSatisfies(client, refreshPeerClientID, "refresh_idle_state_2"),
		"a token refresh must keep the SSO session alive for another application")
}

// A token refresh counts as activity only for a session that is still live under the timeouts in
// effect. Once a shorter idle timeout has ended a session, a refresh is refused and must not bring it
// back, even though the idle deadline stored at sign-in has not passed yet.
func (ts *SSOLogoutTestSuite) TestSSOSession_TokenRefreshDoesNotReviveASessionAShorterIdleTimeoutEnded() {
	ts.applySessionTimeouts(600, 600)
	ts.createParticipantApplication("SSORefreshPeerApp", refreshPeerClientID, refreshPeerClientSecret)

	client := ts.newSessionClient()
	token := ts.loginTokens(client, ssoReuseUsername, "refresh_revive_state_1")
	ts.Require().NotEmpty(token.RefreshToken, "a refresh token should be issued to the main application")

	// Shorten the idle timeout and stay idle past it, while the deadline stored at sign-in is still
	// about ten minutes away.
	ts.applySessionTimeouts(3, 600)
	time.Sleep(4 * time.Second)
	ts.assertRefreshRejected(token.RefreshToken,
		"a refresh after a shorter idle timeout ended the session must be rejected")

	ts.False(ts.ssoSatisfies(client, refreshPeerClientID, "refresh_revive_state_2"),
		"a token refresh must not revive a session the current idle timeout has ended")
}

// No access or refresh token outlives its session's absolute deadline: both are capped at sign-in, and once a shorter
// timeout moves the deadline earlier, a refresh gets an access token and a rotated refresh token that end by the new
// one.
func (ts *SSOLogoutTestSuite) TestSSOSession_TokensCappedAtAbsoluteDeadline() {
	ts.applySessionTimeouts(30, 30)

	client := ts.newSessionClient()
	tokens := ts.loginTokens(client, ssoReuseUsername, "token_cap_state_1")
	deadline := ts.sessionDeadline(tokens)
	ts.Require().NotEmpty(tokens.RefreshToken, "a refresh token should be issued")
	ts.LessOrEqual(ts.expiry(tokens.AccessToken), deadline, "the access token must be capped at the deadline")
	ts.LessOrEqual(ts.expiry(tokens.RefreshToken), deadline, "the refresh token must be capped at the deadline")

	// A 20 second absolute timeout moves the deadline 10 seconds earlier, before the refresh token's exp.
	ts.applySessionTimeouts(20, 20)
	earlier := deadline - 10
	refreshed, err := testutils.RefreshAccessToken(clientID, clientSecret, tokens.RefreshToken)
	ts.Require().NoError(err, "a refresh before the new deadline should succeed")
	ts.Positive(refreshed.ExpiresIn)
	ts.LessOrEqual(ts.expiry(refreshed.AccessToken), earlier,
		"the refreshed access token must be capped at the new deadline")
	ts.Require().NotEmpty(refreshed.RefreshToken, "the refresh token should be rotated")
	ts.LessOrEqual(ts.expiry(refreshed.RefreshToken), earlier,
		"the rotated refresh token must be capped at the new deadline, not keep the original exp")
}

// A code redeemed after its session has expired gets no tokens, though the code itself is still valid.
func (ts *SSOLogoutTestSuite) TestSSOSession_CodeRefusedOnceItsSessionExpired() {
	ts.applySessionTimeouts(3, 3)

	client := ts.newSessionClient()
	code := ts.loginCode(client, ssoReuseUsername, "code_after_expiry_state_1")
	time.Sleep(4 * time.Second)

	result, err := testutils.RequestTokenWithResource(clientID, clientSecret, code, redirectURI,
		"authorization_code", resourceIdentifier)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, result.StatusCode, string(result.Body))
	ts.Contains(string(result.Body), "invalid_grant")
}

// sessionDeadline returns the absolute deadline of the session the tokens were issued under, as its user's own
// session list shows it.
func (ts *SSOLogoutTestSuite) sessionDeadline(tokens *testutils.TokenResponse) int64 {
	claims, err := testutils.DecodeJWTPayloadMap(tokens.IDToken)
	ts.Require().NoError(err)
	sid, _ := claims["sid"].(string)
	ts.Require().NotEmpty(sid, "the ID token must name the session")
	listed, err := testutils.ListedSession(testutils.GetHTTPClientWithToken(tokens.AccessToken),
		"/users/me/sessions", sid)
	ts.Require().NoError(err)
	ts.Require().NotNil(listed, "the session must be listed for its user")
	return listed.AbsoluteExpiresAt.Unix()
}

// expiry returns the token's exp claim.
func (ts *SSOLogoutTestSuite) expiry(token string) int64 {
	claims, err := testutils.DecodeJWT(token)
	ts.Require().NoError(err, "decode the token")
	return int64(claims.Exp)
}
