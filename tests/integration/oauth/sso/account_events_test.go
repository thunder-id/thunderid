// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sso

import (
	"fmt"
	"net/http"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// applicationSuspendFlowHandle and applicationUnsuspendFlowHandle are the shipped flows that place and lift an
	// application's suspension.
	applicationSuspendFlowHandle   = "default-application-suspend-flow"
	applicationUnsuspendFlowHandle = "default-application-unsuspend-flow"
)

// runAdministrationFlow runs a shipped administration flow on the subject as the administrator, to completion.
func (ts *SSOLogoutTestSuite) runAdministrationFlow(handle, subject string) {
	ts.T().Helper()

	flowID, err := testutils.GetFlowIDByHandle(handle, "ADMINISTRATION")
	ts.Require().NoError(err, "the %s flow must ship", handle)
	result, err := common.ExecuteAdministrationFlow(flowID, map[string]string{"subject": subject}, true)
	ts.Require().NoError(err, "failed to execute %s", handle)
	ts.Require().Equal(http.StatusOK, result.StatusCode, "%s was refused: %s", handle, string(result.Body))
	ts.Require().Equal("COMPLETE", result.Step.FlowStatus, "%s did not complete: %s", handle, string(result.Body))
}

// participantCount returns how many rows record the application as a participant of the session.
func (ts *SSOLogoutTestSuite) participantCount(sessionID, appID string) string {
	ts.T().Helper()

	count, err := testutils.QueryRuntimeDB(fmt.Sprintf(
		`SELECT COUNT(*) FROM "SESSION_PARTICIPANT" WHERE SESSION_ID = '%s' AND APP_ID = '%s';`, sessionID, appID))
	ts.Require().NoError(err, "failed to query the runtime database")
	return count
}

// Suspending an application detaches it from every session it signed in to and tells it through back-channel
// logout, while each session continues for the other applications in it.
func (ts *SSOLogoutTestSuite) TestAccountEvents_SuspendingAnApplicationDetachesAndNotifiesIt() {
	const (
		suspendedClientID     = "sso_suspended_app_client"
		suspendedClientSecret = "sso_suspended_app_secret" //nolint:gosec // test credential
	)
	username := "sso_suspended_app_user"
	ts.createUser(username)
	receiver := ts.newLogoutReceiver(http.StatusOK)
	appID := ts.createBackchannelApplication("SSOSuspendedApp", suspendedClientID, suspendedClientSecret,
		receiver.srv.URL+"/bcl")

	client := ts.newSessionClient()
	ts.loginTokens(client, username, "suspend_app_1")
	held := ts.joinSession(client, suspendedClientID, suspendedClientSecret, "suspend_app_2")
	idClaims, err := testutils.DecodeJWTPayloadMap(held.IDToken)
	ts.Require().NoError(err, "failed to decode the ID token")
	sessionID, _ := idClaims["sid"].(string)
	ts.Require().NotEmpty(sessionID, "the application must join the session for this test to mean anything")
	ts.Require().Equal("1", ts.participantCount(sessionID, appID))

	ts.runAdministrationFlow(applicationSuspendFlowHandle, appID)
	// Registered after the application's cleanup, so the suspension is lifted before the application is deleted.
	ts.T().Cleanup(func() { ts.runAdministrationFlow(applicationUnsuspendFlowHandle, appID) })

	got := receiver.await(ts, 1)
	ts.assertLogoutToken(got[0], suspendedClientID, held.IDToken)
	ts.Equal("0", ts.participantCount(sessionID, appID), "the suspended application is detached from the session")
	ts.True(ts.ssoSatisfies(client, clientID, "suspend_app_3"),
		"the session continues for the application that is still active")
}
