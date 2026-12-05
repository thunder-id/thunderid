// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package sso

import (
	"net/http"
	"net/url"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	acrClientID    = "sso_acr_test_client"
	ssoACRUsername = "sso_acr_user"

	acrPassword      = "urn:thunder:acr:password"
	acrGeneratedCode = "urn:thunder:acr:generated-code"
)

// acrAuthFlow records the authentication class the user completes through a login options prompt, so a
// reused session can be checked against the acr_values of the request that reuses it.
var acrAuthFlow = testutils.Flow{
	Name:     "SSO ACR Test Auth Flow",
	FlowType: "AUTHENTICATION",
	Handle:   "auth_flow_sso_acr_test",
	Nodes: []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "sso_check"},
		{
			"id":         "sso_check",
			"type":       "TASK_EXECUTION",
			"executor":   map[string]interface{}{"name": "SSOCheckExecutor"},
			"properties": map[string]interface{}{"checkpointRef": "session_main"},
			"onSuccess":  "session_main",
			"onFailure":  "acr_chooser",
		},
		{
			"id":      "acr_chooser",
			"type":    "PROMPT",
			"variant": "LOGIN_OPTIONS",
			"properties": map[string]interface{}{
				"authMethodMapping": map[string]interface{}{
					acrPassword:      "pwd_action",
					acrGeneratedCode: "code_action",
				},
			},
			"prompts": []map[string]interface{}{
				{"action": map[string]interface{}{"ref": "pwd_action", "nextNode": "prompt_credentials"}},
				{"action": map[string]interface{}{"ref": "code_action", "nextNode": "prompt_credentials"}},
			},
		},
		{
			"id":   "prompt_credentials",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{
					"inputs": []map[string]interface{}{
						{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
						{"ref": "input_002", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
					},
					"action": map[string]interface{}{"ref": "action_001", "nextNode": "credentials_auth"},
				},
			},
		},
		{
			"id":   "credentials_auth",
			"type": "TASK_EXECUTION",
			"executor": map[string]interface{}{
				"name": "CredentialsAuthExecutor",
				"inputs": []map[string]interface{}{
					{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
					{"ref": "input_002", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
				},
			},
			"onSuccess":    "session_main",
			"onIncomplete": "prompt_credentials",
		},
		{
			"id":        "session_main",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "SessionExecutor"},
			"onSuccess": "auth_assert",
		},
		{
			"id":        "auth_assert",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
			"onSuccess": "end",
		},
		{"id": "end", "type": "END"},
	},
}

// TestACRValues_ReuseIsCheckedAgainstItsOwnRequest verifies a reuse is checked against its own
// acr_values. The session signed in with the password class, so a reuse that asks for that class
// completes and one that asks for another is refused. A replayed copy of the sign-in's acr_values
// would let the second complete too.
func (ts *SSOLogoutTestSuite) TestACRValues_ReuseIsCheckedAgainstItsOwnRequest() {
	ts.createACRApplication()
	ts.createUser(ssoACRUsername)
	client := ts.newSessionClient()

	_, executionID := ts.authorizeWithACR(client, acrPassword, "acr_reuse_1")
	initial := ts.flowExecute(client, map[string]interface{}{"executionId": executionID})
	ts.Require().NotEqual("COMPLETE", initial.FlowStatus, "the first sign-in must prompt for credentials")
	step := ts.flowExecute(client, map[string]interface{}{
		"executionId":    executionID,
		"inputs":         map[string]string{"username": ssoACRUsername, "password": testPassword},
		"action":         "action_001",
		"challengeToken": initial.ChallengeToken,
	})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the credential sign-in should complete the flow")

	_, executionID = ts.authorizeWithACR(client, acrPassword, "acr_reuse_2")
	step = ts.flowExecute(client, map[string]interface{}{"executionId": executionID})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "the session's class satisfies a reuse that asks for it")

	_, executionID = ts.authorizeWithACR(client, acrGeneratedCode, "acr_reuse_3")
	step = ts.flowExecute(client, map[string]interface{}{"executionId": executionID})
	ts.NotEqual("COMPLETE", step.FlowStatus, "the session did not complete the class this reuse asks for")
	ts.Empty(step.Assertion)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1082", step.Error.Code)
}

// createACRApplication registers an application on acrAuthFlow that accepts both of its classes, and
// removes both when the test ends.
func (ts *SSOLogoutTestSuite) createACRApplication() {
	flowID, err := testutils.CreateFlow(acrAuthFlow)
	ts.Require().NoError(err, "Failed to create the ACR flow")
	ts.T().Cleanup(func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the ACR flow: %v", err)
		}
	})

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:             "SSOACRTestApp",
		Description:      "Application whose flow records the authentication class",
		OUID:             testOUID,
		AuthFlowID:       flowID,
		AllowedUserTypes: []string{testUserType.Handle},
		InboundAuthConfig: []map[string]interface{}{
			{
				"type": "oauth2",
				"config": map[string]interface{}{
					"clientId":                acrClientID,
					"clientSecret":            clientSecret,
					"redirectUris":            []string{redirectURI},
					"grantTypes":              []string{"authorization_code"},
					"responseTypes":           []string{"code"},
					"tokenEndpointAuthMethod": "client_secret_basic",
					"scopes":                  []string{"openid"},
					"acrValues":               []string{acrPassword, acrGeneratedCode},
				},
			},
		},
	})
	ts.Require().NoError(err, "Failed to create the ACR application")
	ts.T().Cleanup(func() { ts.deleteAppIfPresent(appID) })
}

// authorizeWithACR starts an authorization code flow on the ACR application with the given acr_values,
// and returns the authId and executionId issued at the gate redirect.
func (ts *SSOLogoutTestSuite) authorizeWithACR(client *http.Client, acrValues, state string) (string, string) {
	params := url.Values{}
	params.Set("client_id", acrClientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("scope", "openid")
	params.Set("state", state)
	params.Set("acr_values", acrValues)

	authID, executionID, err := testutils.StartAuthorizationWithSession(client, params)
	ts.Require().NoError(err, "authorize request failed")
	return authID, executionID
}
