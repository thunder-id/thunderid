// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventdispatch

import (
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	scopeClientID     = "event_dispatch_scope_m2m"
	scopeClientSecret = "event_dispatch_scope_m2m_secret" // #nosec G101 -- test fixture
	scopeAudience     = "https://orders.event-dispatch.example"
)

// TestRemovedPermissionReachesTheSETReceiver removes a permission from a role an application holds, and checks
// the SET receiver hears of that subject losing that scope for that audience, and that the receiver rule then
// rejects the token carrying the scope but not one issued after the change.
func (ts *EventDispatchTestSuite) TestRemovedPermissionReachesTheSETReceiver() {
	// Registered first, so it runs last: the deletions below send events of their own, which must not reach
	// the next test.
	ts.T().Cleanup(ts.settle)
	rsID, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name: "Event Dispatch Orders", Identifier: scopeAudience, OUID: ts.ouID,
	}, []testutils.Action{{Name: "read", Handle: "read"}, {Name: "write", Handle: "write"}})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteResourceServerWithChildren(rsID); err != nil {
			ts.T().Logf("Failed to delete the resource server: %v", err)
		}
	})
	appID := ts.createScopeClient()
	role := testutils.Role{Name: "Event Dispatch Orders Writer", OUID: ts.ouID,
		Permissions: []testutils.ResourcePermissions{{ResourceServerID: rsID, Permissions: []string{"read", "write"}}},
		Assignments: []testutils.Assignment{{ID: appID, Type: "app"}}}
	roleID, err := testutils.CreateRole(role)
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteRole(roleID); err != nil {
			ts.T().Logf("Failed to delete the role: %v", err)
		}
	})
	before := ts.scopeClientToken()
	scope, _ := before["scope"].(string)
	ts.Require().Contains(strings.Fields(scope), "write", "the token carries the scope")
	ts.settle()

	role.Permissions = []testutils.ResourcePermissions{{ResourceServerID: rsID, Permissions: []string{"read"}}}
	ts.Require().NoError(testutils.UpdateRole(roleID, role))

	found, entries := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"subject_scope": func(entry map[string]any) bool {
			return entry["format"] == "subject_scope" && entry["sub"] == appID && entry["aud"] == scopeAudience &&
				entry["scope"] == "write"
		},
	})
	ts.Contains(found["subject_scope"], "revoked_at", "a permission removal revokes only tokens issued before it")
	ts.NotContains(found["subject_scope"], "ou_id", "the role holds in every unit, so the entry names none")
	for _, entry := range entries {
		ts.NotEqual("read", entry["scope"], "the scope the role keeps is not revoked")
	}

	after := ts.scopeClientToken()
	ts.True(rejects(entries, before), "the token carrying the removed scope must be rejected")
	ts.False(rejects(entries, after), "a token issued after the removal must pass")
}

// createScopeClient creates a client_credentials application in the suite's unit, deleted when the test ends.
func (ts *EventDispatchTestSuite) createScopeClient() string {
	id, err := testutils.CreateApplication(testutils.Application{
		Name: scopeClientID, OUID: ts.ouID,
		InboundAuthConfig: []map[string]interface{}{{"type": "oauth2", "config": map[string]interface{}{
			"clientId": scopeClientID, "clientSecret": scopeClientSecret,
			"grantTypes":              []string{"client_credentials"},
			"tokenEndpointAuthMethod": "client_secret_basic",
		}}},
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteApplication(id); err != nil {
			ts.T().Logf("Failed to delete the scope client: %v", err)
		}
	})
	return id
}

// scopeClientToken issues the scope client a token for the orders audience, asking for both scopes, and
// returns its claims.
func (ts *EventDispatchTestSuite) scopeClientToken() map[string]any {
	result, err := testutils.RequestClientCredentialsToken(scopeClientID, scopeClientSecret, "read write",
		scopeAudience)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, result.StatusCode, string(result.Body))
	ts.Require().NotNil(result.Token)
	claims, err := testutils.DecodeJWTPayloadMap(result.Token.AccessToken)
	ts.Require().NoError(err)
	return claims
}
