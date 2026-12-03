// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sso

import (
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// bulkSessions is how many direct sessions a bulk termination test gives its user, each through an application of its
// own: far more than the back-channel queue it runs with holds.
const bulkSessions = 12

// restartWithBackchannelLimits restarts the server with oauth.logout.backchannel.queue_size and max_in_flight set,
// and restores the oauth section with another restart when the test ends.
func (ts *SSOLogoutTestSuite) restartWithBackchannelLimits(queueSize, maxInFlight int) {
	ts.T().Helper()

	original, err := testutils.ReadDeploymentConfigKey("oauth")
	ts.Require().NoError(err, "failed to read the oauth config")
	ts.T().Cleanup(func() {
		if err := restartWithOAuthSection(original); err != nil {
			ts.T().Logf("cleanup: failed to restore the oauth config: %v", err)
		}
	})

	// The patch replaces the oauth section whole, so the path to the limits is copied, not changed in place.
	oauth := copyConfigSection(original)
	logout := copyConfigSection(oauth["logout"])
	backchannel := copyConfigSection(logout["backchannel"])
	backchannel["queue_size"] = queueSize
	backchannel["max_in_flight"] = maxInFlight
	logout["backchannel"] = backchannel
	oauth["logout"] = logout
	ts.Require().NoError(restartWithOAuthSection(oauth),
		"failed to restart with a back-channel queue of %d and %d in flight", queueSize, maxInFlight)
}

// restartWithOAuthSection writes the oauth section of deployment.yaml, restarts the server, and re-obtains the admin
// token.
func restartWithOAuthSection(section interface{}) error {
	if err := testutils.PatchDeploymentConfig(map[string]interface{}{"oauth": section}); err != nil {
		return err
	}
	if err := testutils.RestartServer(); err != nil {
		return err
	}
	return testutils.ObtainAdminAccessToken()
}

// copyConfigSection returns a shallow copy of a configuration section, or an empty one when it isn't a section.
func copyConfigSection(section interface{}) map[string]interface{} {
	source, _ := section.(map[string]interface{})
	copied := make(map[string]interface{}, len(source)+1)
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// TestBulkTermination_LosesNoNotification verifies that ending more of a user's sessions at once than the
// back-channel queue holds still tells the applications about every one of them. It covers both bulk paths, revoking
// all of the user's sessions through the session management API, and deleting the user.
//
// The receiver holds every delivery until the sessions have ended, and only one delivery runs at a time. While the
// first one is held, the dispatcher's four workers each wait for a permit with another session's delivery, since
// each session's application is a relying party of its own, and the queue holds one more. That leaves the other six
// sessions with a full queue, which a bulk termination must not drop.
func (ts *SSOLogoutTestSuite) TestBulkTermination_LosesNoNotification() {
	ts.restartWithBackchannelLimits(1, 1)

	for _, tc := range []struct {
		name string
		end  func(userID string)
	}{
		{"revoke", func(userID string) {
			status, raw, err := testutils.DeleteSessions(testutils.GetHTTPClient(),
				"/sessions?userId="+url.QueryEscape(userID))
			ts.Require().NoError(err)
			ts.Require().Equal(http.StatusOK, status, raw)
		}},
		{"delete", func(userID string) {
			ts.Require().NoError(testutils.DeleteUser(userID), "failed to delete the user")
		}},
	} {
		ts.Run(tc.name, func() {
			username := "sso_bulk_" + tc.name + "_user"
			userID := ts.createUser(username)
			receiver, open := ts.newGatedLogoutReceiver()
			want := make(map[string]bool, bulkSessions)
			for i := range bulkSessions {
				app := ts.createDirectSessionApp(fmt.Sprintf("bulk_%s_%d", tc.name, i), receiver.srv.URL+"/bcl")
				tokens := ts.loginTokensAsClient(ts.newSessionClient(), app.clientID, app.clientSecret, username,
					fmt.Sprintf("bulk_%s_%d", tc.name, i))
				sid, has := ts.sidClaim(tokens.IDToken)
				ts.Require().True(has, "each sign-in records a direct session")
				want[sid] = true
			}

			tc.end(userID)
			open()

			got := make(map[string]bool, bulkSessions)
			for _, logout := range receiver.await(ts, bulkSessions) {
				sid, _ := ts.sidClaim(logout.token)
				got[sid] = true
			}
			ts.Equal(want, got, "the applications are told about every session that ended")
			receiver.quiet(ts, time.Second)
		})
	}
}
