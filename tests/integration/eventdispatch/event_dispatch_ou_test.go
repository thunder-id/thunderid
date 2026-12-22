// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package eventdispatch

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	ouClientID         = "event_dispatch_ou_m2m"
	ouClientSecret     = "event_dispatch_ou_m2m_secret" // #nosec G101 -- test fixture
	roleHolderClientID = "event_dispatch_role_holder"
	roleHolderSecret   = "event_dispatch_role_holder_secret" // #nosec G101 -- test fixture
	roleUnitAudience   = "https://unit-role.event-dispatch.example"
	roleUnitPermission = "unit-permit"
)

// TestUnitUnshareReachesTheSETReceiver shares an application into two child units, takes one away, and checks
// the SET receiver hears of the application's subject and client limited to the unit it lost, and that the
// receiver rule then rejects the token issued in that unit but not the one issued in the unit that keeps it.
func (ts *EventDispatchTestSuite) TestUnitUnshareReachesTheSETReceiver() {
	childA := ts.createChildOU("event-dispatch-child-a")
	childB := ts.createChildOU("event-dispatch-child-b")
	appID := ts.createUnitStatingApp()
	policyID := ts.share("/applications/"+appID, childA, childB)
	tokenInA := ts.unitClientToken(childA)
	tokenInB := ts.unitClientToken(childB)
	ts.settle()

	ts.setUnits("/applications/"+appID, policyID, childB)

	found, entries := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"subject":   unitFormatWithValue("subject", "sub", appID, childA),
		"client_id": unitFormatWithValue("client_id", "client_id", ouClientID, childA),
	})
	ts.Contains(found["subject"], "revoked_at", "an unshare revokes only tokens issued before it")
	ts.Contains(found["client_id"], "revoked_at", "an unshare revokes only tokens issued before it")
	for _, entry := range entries {
		ts.Contains(entry, "ou_id", "an unshare revokes nothing outside the unit it removes")
		ts.NotEqual(childB, entry["ou_id"], "nothing is revoked in the unit that keeps the application")
	}

	claimsInA, err := testutils.DecodeJWTPayloadMap(tokenInA)
	ts.Require().NoError(err)
	ts.Require().Equal(childA, claimsInA["ouId"], "the token states the unit it was issued in")
	claimsInB, err := testutils.DecodeJWTPayloadMap(tokenInB)
	ts.Require().NoError(err)
	ts.True(rejects(entries, claimsInA), "the token issued in the unit that lost the application must be rejected")
	ts.False(rejects(entries, claimsInB), "the token issued in the unit that keeps the application must pass")
}

// TestUnitUnsharedRoleReachesTheSETReceiver shares a role into a child unit, gives it to an application in that
// unit, then takes the role away from the unit, and checks the SET receiver hears of the holder losing the role's
// scope in that unit only: a subject_scope entry with the unit's ou_id, which the receiver rule applies to the
// holder's token issued there.
func (ts *EventDispatchTestSuite) TestUnitUnsharedRoleReachesTheSETReceiver() {
	// Registered first, so it runs last: the deletions below send events of their own.
	ts.T().Cleanup(ts.settle)
	childA := ts.createChildOU("event-dispatch-role-unit-a")
	rsID, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name: "Event Dispatch Unit Role API", Identifier: roleUnitAudience, OUID: ts.ouID,
	}, nil)
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteResourceServer(rsID); err != nil {
			ts.T().Logf("Failed to delete the resource server: %v", err)
		}
	})
	ts.Require().NoError(testutils.ShareResourceServerWithChildUnits(rsID))
	_, err = testutils.CreateResource(rsID, roleUnitPermission, roleUnitPermission, "")
	ts.Require().NoError(err)
	roleID, err := testutils.CreateRole(testutils.Role{Name: "Event Dispatch Unit Role", OUID: ts.ouID,
		Permissions: []testutils.ResourcePermissions{{ResourceServerID: rsID, Permissions: []string{roleUnitPermission}}}})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteRole(roleID); err != nil {
			ts.T().Logf("Failed to delete the role: %v", err)
		}
	})
	policyID := ts.share("/roles/"+roleID, childA)
	holderID := ts.createUnitApp(childA, roleHolderClientID, roleHolderSecret)
	ts.send(http.MethodPost, "/roles/"+roleID+"/assignments/add", http.StatusNoContent, map[string]interface{}{
		"ouId": childA, "assignments": []map[string]string{{"id": holderID, "type": "app"}},
	})
	result, err := testutils.RequestClientCredentialsToken(roleHolderClientID, roleHolderSecret, roleUnitPermission,
		roleUnitAudience)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, result.StatusCode, string(result.Body))
	ts.Require().Contains(strings.Fields(result.Token.Scope), roleUnitPermission, "the token carries the scope")
	claims, err := testutils.DecodeJWTPayloadMap(result.Token.AccessToken)
	ts.Require().NoError(err)
	ts.Require().Equal(childA, claims["ouId"], "the token states the unit it was issued in")
	ts.settle()

	ts.send(http.MethodDelete, "/roles/"+roleID+"/sharing-policies/"+policyID, http.StatusNoContent, nil)

	found, entries := ts.awaitSETEntries(map[string]func(map[string]any) bool{
		"subject_scope": func(entry map[string]any) bool {
			return entry["format"] == "subject_scope" && entry["sub"] == holderID &&
				entry["aud"] == roleUnitAudience && entry["scope"] == roleUnitPermission && entry["ou_id"] == childA
		},
	})
	ts.Contains(found["subject_scope"], "revoked_at", "an unshare revokes only tokens issued before it")
	for _, entry := range entries {
		ts.Equal(childA, entry["ou_id"], "the role is taken away from one unit only")
	}
	ts.True(rejects(entries, claims), "the holder's token issued in the unit that lost the role must be rejected")
	elsewhere := map[string]any{}
	for claim, value := range claims {
		elsewhere[claim] = value
	}
	elsewhere["ouId"] = ts.ouID
	ts.False(rejects(entries, elsewhere), "the same token issued in another unit must pass")
}

// createUnitApp creates a client_credentials application in ouID whose tokens state the unit they were issued
// in, deleted when the test ends.
func (ts *EventDispatchTestSuite) createUnitApp(ouID, clientID, secret string) string {
	id, err := testutils.CreateApplication(testutils.Application{
		Name: clientID, OUID: ouID,
		InboundAuthConfig: []map[string]interface{}{{"type": "oauth2", "config": map[string]interface{}{
			"clientId": clientID, "clientSecret": secret,
			"grantTypes":              []string{"client_credentials"},
			"tokenEndpointAuthMethod": "client_secret_basic",
			"token": map[string]interface{}{"accessToken": map[string]interface{}{
				"clientConfig": map[string]interface{}{"attributes": []string{"ouId"}}}},
		}}},
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteApplication(id); err != nil {
			ts.T().Logf("Failed to delete application %s: %v", clientID, err)
		}
	})
	return id
}

// createChildOU creates an organization unit under the suite's unit, deleted when the test ends.
func (ts *EventDispatchTestSuite) createChildOU(handle string) string {
	parent := ts.ouID
	id, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{Handle: handle, Name: handle,
		Parent: &parent})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteOrganizationUnit(id); err != nil {
			ts.T().Logf("Failed to delete organization unit %s: %v", handle, err)
		}
	})
	return id
}

// createUnitStatingApp creates a client_credentials application in the suite's unit whose tokens state the
// unit they were issued in, deleted when the test ends, before the units it is shared into.
func (ts *EventDispatchTestSuite) createUnitStatingApp() string {
	id, err := testutils.CreateApplication(testutils.Application{
		Name: ouClientID, OUID: ts.ouID,
		InboundAuthConfig: []map[string]interface{}{{"type": "oauth2", "config": map[string]interface{}{
			"clientId": ouClientID, "clientSecret": ouClientSecret,
			"grantTypes":              []string{"client_credentials"},
			"tokenEndpointAuthMethod": "client_secret_basic",
			"token": map[string]interface{}{"accessToken": map[string]interface{}{
				"clientConfig": map[string]interface{}{"attributes": []string{"ouId"}}}},
		}}},
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteApplication(id); err != nil {
			ts.T().Logf("Failed to delete the unit stating application: %v", err)
		}
	})
	return id
}

// unitClientToken issues a client_credentials token to the unit stating application in ouID.
func (ts *EventDispatchTestSuite) unitClientToken(ouID string) string {
	result, err := testutils.RequestOUClientCredentialsToken(ouID, ouClientID, ouClientSecret, "", "")
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, result.StatusCode, string(result.Body))
	ts.Require().NotNil(result.Token)
	return result.Token.AccessToken
}

// share shares the resource at path into the given child units and returns the policy's id.
func (ts *EventDispatchTestSuite) share(path string, ouIDs ...string) string {
	raw := ts.send(http.MethodPost, path+"/sharing-policies", http.StatusCreated, namedUnits(0, ouIDs...))
	var created struct {
		ID string `json:"id"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &created), string(raw))
	return created.ID
}

// setUnits edits the sharing policy to name only the given child units.
func (ts *EventDispatchTestSuite) setUnits(path, policyID string, ouIDs ...string) {
	raw := ts.send(http.MethodGet, path+"/sharing-policies/"+policyID, http.StatusOK, nil)
	var current struct {
		Version int `json:"version"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &current), string(raw))
	ts.send(http.MethodPut, path+"/sharing-policies/"+policyID, http.StatusOK, namedUnits(current.Version, ouIDs...))
}

// namedUnits is a sharing policy body naming the given child units, at version when it is set.
func namedUnits(version int, ouIDs ...string) map[string]interface{} {
	units := make([]map[string]string, 0, len(ouIDs))
	for _, ouID := range ouIDs {
		units = append(units, map[string]string{"ouId": ouID, "reach": "unit"})
	}
	body := map[string]interface{}{"childUnits": map[string]interface{}{"mode": "selected", "units": units}}
	if version > 0 {
		body["version"] = version
	}
	return body
}

// send makes an administrator request and requires the given status.
func (ts *EventDispatchTestSuite) send(method, path string, status int, body interface{}) []byte {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		ts.Require().NoError(err)
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, testutils.TestServerURL+path, reader)
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(status, resp.StatusCode, "%s %s: %s", method, path, string(raw))
	return raw
}

// unitFormatWithValue matches an entry of the format whose claim has the value, limited to the unit.
func unitFormatWithValue(format, claim, value, ouID string) func(map[string]any) bool {
	return func(entry map[string]any) bool {
		return formatWithValue(format, claim, value)(entry) && entry["ou_id"] == ouID
	}
}
