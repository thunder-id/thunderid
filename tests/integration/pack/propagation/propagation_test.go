// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package propagation

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/pack/packtest"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// managedUserCode is the error a data plane answers with to a change of a user the control plane
// deployed. Only a deploy from the control plane changes or removes one.
const managedUserCode = "USR-1044"

// credentialReadOnlyCode is the error a flow answers with when it can't set a user's credentials on this server.
const credentialReadOnlyCode = "FET-1142"

// recoveryRedirectURI is the redirect URI of the application the recovery test signs in through.
const recoveryRedirectURI = "https://localhost:3000/pack-recovery-callback"

type PropagationTestSuite struct {
	packtest.Suite
}

func TestPropagationTestSuite(t *testing.T) {
	suite.Run(t, new(PropagationTestSuite))
}

// A change made on the default gateway reaches another gateway both ways, once a version is captured and
// deployed: an update shows there, and a delete removes it.
func (ts *PropagationTestSuite) TestAnUpdateAndADeleteOnTheDefaultGatewayReachAnotherGateway() {
	clientID := packtest.Unique("pack-propagate")
	appID, values := ts.CreateClientCredentialsApp(clientID, packtest.Unique("pack-secret"))
	selection := map[string]any{"applications": []string{appID}}
	ts.Deploy(selection, values...)

	var held map[string]any
	status, raw := ts.Call(ts.Staging, http.MethodGet, "/applications/"+appID, nil, &held)
	ts.Require().Equal(http.StatusOK, status, string(raw))

	var current map[string]any
	status, raw = ts.Call(ts.DP, http.MethodGet, "/applications/"+appID, nil, &current)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	renamed := clientID + "-renamed"
	current["name"] = renamed
	status, raw = ts.Call(ts.DP, http.MethodPut, "/applications/"+appID, current, nil)
	ts.Require().Equal(http.StatusOK, status, string(raw))

	status, raw = ts.Call(ts.Staging, http.MethodGet, "/applications/"+appID, nil, &held)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(clientID, held["name"], "the update reached the staging gateway before a deploy")
	ts.Deploy(selection, values...)

	status, raw = ts.Call(ts.Staging, http.MethodGet, "/applications/"+appID, nil, &held)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	ts.Equal(renamed, held["name"], "the update did not reach the staging gateway")

	// A version without the application takes it off the gateway, and one holds a unit made for the purpose.
	var unit struct {
		ID string `json:"id"`
	}
	status, raw = ts.Call(ts.DP, http.MethodPost, "/organization-units", map[string]any{
		"handle": packtest.Unique("pack-keep"), "name": "Kept by the pack suite", "parent": packtest.DefaultOUID,
	}, &unit)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/organization-units/" + unit.ID)
	status, raw = ts.Call(ts.DP, http.MethodDelete, "/applications/"+appID, nil, nil)
	ts.Require().Equal(http.StatusNoContent, status, string(raw))
	ts.Deploy(map[string]any{"organizationUnits": []string{unit.ID}})

	status, raw = ts.Call(ts.Staging, http.MethodGet, "/applications/"+appID, nil, nil)
	ts.Equal(http.StatusNotFound, status, "the delete did not reach the staging gateway: %s", raw)
}

// A user a deploy brought to a gateway is read-only there: the gateway refuses to change or remove it,
// since only a deploy from the control plane does.
func (ts *PropagationTestSuite) TestAUserDeployedFromTheControlPlaneIsReadOnlyOnTheGateway() {
	username := packtest.Unique("pack-managed")
	var user struct {
		ID string `json:"id"`
	}
	status, raw := ts.Call(ts.DP, http.MethodPost, "/users", map[string]any{
		"type":       "person",
		"ouId":       packtest.DefaultOUID,
		"attributes": map[string]any{"username": username, "email": username + "@example.com"},
	}, &user)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/users/" + user.ID)
	ts.Deploy(map[string]any{"users": []string{user.ID}})

	status, raw = ts.Call(ts.Staging, http.MethodGet, "/users/"+user.ID, nil, nil)
	ts.Require().Equal(http.StatusOK, status, "the user did not reach the staging gateway: %s", raw)

	status, raw = ts.Call(ts.Staging, http.MethodPut, "/users/"+user.ID, map[string]any{
		"type":       "person",
		"ouId":       packtest.DefaultOUID,
		"attributes": map[string]any{"username": username, "email": "edited-" + username + "@example.com"},
	}, nil)
	ts.True(status >= http.StatusBadRequest && status < http.StatusInternalServerError &&
		strings.Contains(string(raw), managedUserCode),
		"the staging gateway did not refuse an edit with %s: %d %s", managedUserCode, status, raw)

	status, raw = ts.Call(ts.Staging, http.MethodDelete, "/users/"+user.ID, nil, nil)
	ts.True(status >= http.StatusBadRequest && status < http.StatusInternalServerError &&
		strings.Contains(string(raw), managedUserCode),
		"the staging gateway did not refuse a delete with %s: %d %s", managedUserCode, status, raw)
}

// A recovery flow on a gateway can't set the password of a user a deploy brought there, and the step
// says why.
func (ts *PropagationTestSuite) TestRecoveryOnAGatewayRefusesAUserTheControlPlaneDeployed() {
	clientID := packtest.Unique("pack-recovery")
	username := packtest.Unique("pack-recover")
	password := "Pack-" + packtest.Unique("password")

	var flow struct {
		ID string `json:"id"`
	}
	status, raw := ts.Call(ts.DP, http.MethodPost, "/flows", map[string]any{
		"name":      clientID,
		"handle":    clientID,
		"flowType":  "RECOVERY",
		"ouId":      packtest.DefaultOUID,
		"projectId": packtest.DefaultProjectID,
		"nodes":     recoveryFlowNodes(),
	}, &flow)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/flows/" + flow.ID)

	// The default login flow names the default recovery flow, so the application signs in with its own.
	authFlow := testutils.IsolatedAuthFlow(clientID + "-auth")
	authFlow.OUID = packtest.DefaultOUID
	authFlow.ProjectID = packtest.DefaultProjectID
	var createdAuthFlow struct {
		ID string `json:"id"`
	}
	status, raw = ts.Call(ts.DP, http.MethodPost, "/flows", authFlow, &createdAuthFlow)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/flows/" + createdAuthFlow.ID)

	var app struct {
		ID string `json:"id"`
	}
	status, raw = ts.Call(ts.DP, http.MethodPost, "/applications", map[string]any{
		"name":                      clientID,
		"type":                      "browser",
		"ouId":                      packtest.DefaultOUID,
		"projectId":                 packtest.DefaultProjectID,
		"authFlowId":                createdAuthFlow.ID,
		"isRegistrationFlowEnabled": false,
		"isRecoveryFlowEnabled":     true,
		"recoveryFlowId":            flow.ID,
		"allowedUserTypes":          []string{"person"},
		"inboundAuthConfig": []map[string]any{{
			"type": "oauth2",
			"config": map[string]any{
				"clientId":                clientID,
				"redirectUris":            []string{recoveryRedirectURI},
				"grantTypes":              []string{"authorization_code"},
				"responseTypes":           []string{"code"},
				"pkceRequired":            true,
				"publicClient":            true,
				"tokenEndpointAuthMethod": "none",
			},
		}},
	}, &app)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/applications/" + app.ID)

	var user struct {
		ID string `json:"id"`
	}
	status, raw = ts.Call(ts.DP, http.MethodPost, "/users", map[string]any{
		"type": "person",
		"ouId": packtest.DefaultOUID,
		"attributes": map[string]any{
			"username": username,
			"email":    username + "@example.com",
			"password": password,
		},
	}, &user)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/users/" + user.ID)
	ts.Deploy(map[string]any{"applications": []string{app.ID}, "users": []string{user.ID},
		"flows": []string{flow.ID, createdAuthFlow.ID}},
		testutils.PackValue{Name: testutils.PackExportVariable("application", app.ID, "CLIENT_ID"), Value: clientID},
		testutils.PackValue{Name: testutils.PackExportVariable("application", app.ID, "REDIRECT_URIS"),
			Value: `["` + recoveryRedirectURI + `"]`},
		testutils.PackValue{Name: testutils.PackExportVariable("user", user.ID, "PASSWORD"), Value: password,
			Secret: true})

	dp := testutils.PackAnonymous(ts.Staging.BaseURL)
	step := ts.executeFlow(dp, map[string]any{"applicationId": app.ID, "flowType": "RECOVERY"})
	step = ts.executeFlow(dp, map[string]any{"executionId": step.ExecutionID, "challengeToken": step.ChallengeToken,
		"inputs": map[string]string{"username": username}, "action": "action_submit_username"})
	step = ts.executeFlow(dp, map[string]any{"executionId": step.ExecutionID, "challengeToken": step.ChallengeToken,
		"inputs": map[string]string{"password": "Pack-New-Password-1!"}, "action": "action_submit_password"})

	ts.NotEqual("COMPLETE", step.FlowStatus, "recovery completed for a user the control plane deployed")
	ts.Require().NotNil(step.Error, "the step did not say why the password was not set")
	ts.Equal(credentialReadOnlyCode, step.Error.Code)
}

// flowStep is the part of a flow step the recovery test reads.
type flowStep struct {
	ExecutionID    string `json:"executionId"`
	FlowStatus     string `json:"flowStatus"`
	ChallengeToken string `json:"challengeToken"`
	Error          *struct {
		Code string `json:"code"`
	} `json:"error"`
}

// executeFlow sends one flow request to the plane and returns the step it answers with.
func (ts *PropagationTestSuite) executeFlow(plane *testutils.PackPlane, body map[string]any) flowStep {
	ts.T().Helper()
	var step flowStep
	status, raw, err := plane.Do(http.MethodPost, "/flow/execute", body, &step)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, status, string(raw))
	return step
}

// recoveryFlowNodes is a recovery flow that identifies the user by username and sets the password it asks for.
func recoveryFlowNodes() []map[string]any {
	return []map[string]any{
		{"id": "start", "type": "START", "onSuccess": "prompt_username"},
		{
			"id":   "prompt_username",
			"type": "PROMPT",
			"prompts": []map[string]any{{
				"inputs": []map[string]any{{"ref": "input_username", "identifier": "username",
					"type": "TEXT_INPUT", "required": true}},
				"action": map[string]any{"ref": "action_submit_username", "nextNode": "identify_user"},
			}},
		},
		{
			"id":   "identify_user",
			"type": "TASK_EXECUTION",
			"executor": map[string]any{
				"name": "IdentifyingExecutor",
				"mode": "identify",
				"inputs": []map[string]any{{"ref": "input_username", "identifier": "username",
					"type": "TEXT_INPUT", "required": true}},
			},
			"onSuccess": "prompt_new_password",
		},
		{
			"id":   "prompt_new_password",
			"type": "PROMPT",
			"prompts": []map[string]any{{
				"inputs": []map[string]any{{"ref": "input_new_password", "identifier": "password",
					"type": "PASSWORD_INPUT", "required": true}},
				"action": map[string]any{"ref": "action_submit_password", "nextNode": "set_credential"},
			}},
		},
		{
			"id":        "set_credential",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]any{"name": "CredentialSetter"},
			"onSuccess": "end",
		},
		{"id": "end", "type": "END"},
	}
}

// A trusted issuer that accepts ID-JAGs without token exchange deploys to another gateway with ID-JAG
// acceptance still on.
func (ts *PropagationTestSuite) TestATrustedIssuerAcceptingIDJAGsReachesAnotherGateway() {
	issuer := "https://" + packtest.Unique("idjag-issuer") + ".example.com"
	var created struct {
		ID string `json:"id"`
	}
	status, raw := ts.Call(ts.DP, http.MethodPost, "/connections/oidc", map[string]any{
		"name":                 packtest.Unique("pack-idjag"),
		"ouId":                 packtest.DefaultOUID,
		"issuer":               issuer,
		"jwksEndpoint":         issuer + "/oauth2/jwks",
		"tokenExchangeEnabled": false,
		"idJagEnabled":         true,
	}, &created)
	ts.Require().Equal(http.StatusCreated, status, string(raw))
	ts.RemoveOnCleanup("/connections/oidc/" + created.ID)
	ts.Deploy(map[string]any{"connections": []string{created.ID}})

	var held struct {
		Issuer               string `json:"issuer"`
		TokenExchangeEnabled *bool  `json:"tokenExchangeEnabled"`
		IDJagEnabled         *bool  `json:"idJagEnabled"`
	}
	status, raw = ts.Call(ts.Staging, http.MethodGet, "/connections/oidc/"+created.ID, nil, &held)
	ts.Require().Equal(http.StatusOK, status, "the trusted issuer did not reach the staging gateway: %s", raw)
	ts.Equal(issuer, held.Issuer)
	ts.Require().NotNil(held.IDJagEnabled, "ID-JAG acceptance was dropped on the way to the staging gateway: %s", raw)
	ts.True(*held.IDJagEnabled)
	ts.Require().NotNil(held.TokenExchangeEnabled)
	ts.False(*held.TokenExchangeEnabled)
}
