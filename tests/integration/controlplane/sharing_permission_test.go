// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package controlplane

import (
	"encoding/json"
	"net/http"
	"os"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

func (ts *ControlPlaneTestSuite) TestSharingPoliciesRequireTheSharingPermissions() {
	ouA := ts.sharedListOU("sharing-permission-a", nil)
	ts.sharedListOU("sharing-permission-a1", &ouA)
	userType := ts.sharedListUserType(ouA)

	for resource, path := range map[string]string{
		"user":       "/users/" + ts.sharedListUser(userType, ouA),
		"app":        "/applications/" + ts.sharedListApplication(ouA),
		"role":       "/roles/" + ts.sharedListRole(ouA),
		"rs":         "/resource-servers/" + ts.sharingPermissionResourceServer(ouA),
		"connection": "/connections/http/" + ts.sharedListConnection(ouA),
		"flow":       "/flows/" + ts.sharedListFlow(ouA),
	} {
		ts.Run(resource, func() {
			policies := path + "/sharing-policies"
			scope := "system:" + resource
			body := map[string]any{"childUnits": map[string]any{"mode": "all"}}

			ts.sharingPermissionRefused(scope+":update", http.MethodPost, policies, body)
			ts.sharingPermissionRefused(scope+":sharing:view", http.MethodPost, policies, body)
			policy := ts.sharingPermissionCreate(scope+":sharing:manage", policies, body)

			ts.sharingPermissionRefused(scope+":view", http.MethodGet, policies, nil)
			status, raw := ts.sharingPermissionSend(scope+":sharing:view", http.MethodGet, policies, nil)
			ts.Require().Equal(http.StatusOK, status, string(raw))
			ts.Contains(string(raw), policy.ID)

			body["version"] = policy.Version
			ts.sharingPermissionRefused(scope+":update", http.MethodPut, policies+"/"+policy.ID, body)
			status, raw = ts.sharingPermissionSend(scope+":sharing:manage", http.MethodPut, policies+"/"+policy.ID,
				body)
			ts.Require().Equal(http.StatusOK, status, string(raw))

			ts.sharingPermissionRefused(scope+":update", http.MethodDelete, policies+"/"+policy.ID, nil)
			status, raw = ts.sharingPermissionSend(scope+":sharing:manage", http.MethodDelete,
				policies+"/"+policy.ID, nil)
			ts.Require().Equal(http.StatusNoContent, status, string(raw))

			// The resource's own permission covers its sharing permissions.
			delete(body, "version")
			policy = ts.sharingPermissionCreate(scope, policies, body)
			status, raw = ts.sharingPermissionSend(scope, http.MethodDelete, policies+"/"+policy.ID, nil)
			ts.Require().Equal(http.StatusNoContent, status, string(raw))
		})
	}
}

// sharingPermissionPolicy is the part of a sharing policy response these tests read.
type sharingPermissionPolicy struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// sharingPermissionResourceServer creates a resource server owned by ouID.
func (ts *ControlPlaneTestSuite) sharingPermissionResourceServer(ouID string) string {
	ts.T().Helper()
	name := unique("sharing-permission-rs")
	id, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name: name, Identifier: "https://" + name + ".example.com", OUID: ouID,
	}, nil)
	ts.Require().NoError(err)
	ts.T().Cleanup(func() { ts.NoError(testutils.DeleteResourceServer(id)) })
	return id
}

// sharingPermissionSend sends a JSON request with the trusted issuer's token for exactly scope.
func (ts *ControlPlaneTestSuite) sharingPermissionSend(scope, method, path string, in any) (int, []byte) {
	ts.T().Helper()
	token := os.Getenv(testutils.ControlPlaneScopedTokenEnv(scope))
	ts.Require().NotEmpty(token, "the harness exports a %s token", scope)
	var body []byte
	if in != nil {
		encoded, err := json.Marshal(in)
		ts.Require().NoError(err)
		body = encoded
	}
	return ts.send(testutils.GetHTTPClientWithToken(token), method, path, "application/json", body)
}

// sharingPermissionCreate creates a sharing policy with the trusted issuer's token for exactly scope.
func (ts *ControlPlaneTestSuite) sharingPermissionCreate(scope, path string, in any) sharingPermissionPolicy {
	ts.T().Helper()
	status, raw := ts.sharingPermissionSend(scope, http.MethodPost, path, in)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	var policy sharingPermissionPolicy
	ts.Require().NoError(json.Unmarshal(raw, &policy))
	return policy
}

// sharingPermissionRefused asserts the route refuses a token that carries exactly scope.
func (ts *ControlPlaneTestSuite) sharingPermissionRefused(scope, method, path string, in any) {
	ts.T().Helper()
	status, raw := ts.sharingPermissionSend(scope, method, path, in)
	ts.Require().Equal(http.StatusForbidden, status, "%s %s with %s: %s", method, path, scope, raw)
	ts.Contains(string(raw), "AUTH-4030")
}
