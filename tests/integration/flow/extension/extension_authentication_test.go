// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package extension

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	extensionAuthenticationExecutorName = "ExtensionAuthenticationExecutor"
	authenticationEndpointPath          = "/connections/authentication-endpoint"

	authNode = "ext_auth"
	// authEndpoint is the mock service endpoint the authentication endpoint connection points at. The request
	// names no node, so the mock answers it by this endpoint.
	authEndpoint = "authenticate"

	authEndpointFederatedUsername = "ext-auth-federated-user"
	authEndpointLocalUsername     = "extauthuser"
	authEndpointLocalPassword     = "ExtAuthPass123!"

	errCodeUserNotAuthenticated = "FET-1004"

	authEndpointPinPrompt             = "prompt_pin"
	authEndpointPinAction             = "action_pin"
	authEndpointPinInput              = "pin"
	authEndpointUnselectedInput       = "nickname"
	authEndpointRedirectingServiceURL = "https://pin.example.com/entry?flowId=1"
)

var (
	authEndpointOU = testutils.OrganizationUnit{
		Handle:      "ext-auth-endpoint-ou",
		Name:        "Extension Authentication Endpoint Test OU",
		Description: "OU for authentication through an authentication endpoint connection",
	}

	authEndpointUserType = testutils.UserType{
		Handle:                "ext_auth_endpoint_person",
		DisplayName:           "Extension Authentication Endpoint Test Person",
		AllowSelfRegistration: true,
		Schema: map[string]interface{}{
			"username":   map[string]interface{}{"type": "string", "unique": true},
			"email":      map[string]interface{}{"type": "string"},
			"given_name": map[string]interface{}{"type": "string"},
			"password":   map[string]interface{}{"type": "string", "credential": true},
		},
	}

	authEndpointUser = testutils.User{
		Type: "ext_auth_endpoint_person",
		Attributes: json.RawMessage(`{
			"username": "` + authEndpointLocalUsername + `",
			"password": "` + authEndpointLocalPassword + `",
			"email": "extauthuser@example.com"
		}`),
	}

	authEndpointApp = testutils.Application{
		Name:                      "Extension Authentication Endpoint Test Application",
		Description:               "Application signed in to through an authentication endpoint connection",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "ext_auth_endpoint_client",
		ClientSecret:              "ext_auth_endpoint_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"ext_auth_endpoint_person"},
	}
)

// ExtensionAuthenticationTestSuite covers the extension authentication executor and its authentication
// endpoint connection: the exact request the service receives, and signing in a user who is already known
// locally, one who is not yet, and as a second factor after a first one.
type ExtensionAuthenticationTestSuite struct {
	suite.Suite
	service      *mockService
	fixtures     *identityFixtures
	connectionID string
}

func TestExtensionAuthenticationTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionAuthenticationTestSuite))
}

func (ts *ExtensionAuthenticationTestSuite) SetupSuite() {
	ts.service = newMockService(seedValues{})
	ts.fixtures = createIdentityFixtures(&ts.Suite, authEndpointOU, authEndpointUserType, authEndpointUser)

	status, body := apiRequest(&ts.Suite, http.MethodPost, authenticationEndpointPath, map[string]interface{}{
		"name":      "ext-auth-endpoint-connection",
		"ouId":      ts.fixtures.ouID,
		"url":       ts.service.endpointURL(authEndpoint),
		"timeoutMs": 5000,
		"attributeConfiguration": testutils.AttributeConfiguration{
			UserTypeResolution: &testutils.UserTypeResolution{Default: authEndpointUserType.Handle},
			UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
				UserType: authEndpointUserType.Handle,
				Attributes: []testutils.AttributeMapping{
					{ExternalAttribute: "username", LocalAttribute: "username"},
					{ExternalAttribute: "email", LocalAttribute: "email"},
					{ExternalAttribute: "given_name", LocalAttribute: "given_name"},
				},
			}},
			AccountLinking: &testutils.AccountLinking{Attributes: []string{"username"}},
		},
	})
	ts.Require().Equal(http.StatusCreated, status, "Failed to create the authentication endpoint connection: %s",
		string(body))
	var created map[string]interface{}
	ts.Require().NoError(json.Unmarshal(body, &created))
	ts.connectionID, _ = created["id"].(string)
	ts.Require().NotEmpty(ts.connectionID)

	flowID, err := testutils.CreateFlow(ts.federatedFlow("ext_auth_endpoint_bootstrap_flow"))
	ts.Require().NoError(err, "Failed to create the bootstrap flow")
	ts.fixtures.createApplication(&ts.Suite, authEndpointApp, flowID)
	ts.fixtures.authFlowID = flowID
}

func (ts *ExtensionAuthenticationTestSuite) TearDownSuite() {
	ts.fixtures.deleteApplication(&ts.Suite)
	if ts.fixtures != nil && ts.fixtures.authFlowID != "" {
		if err := testutils.DeleteFlow(ts.fixtures.authFlowID); err != nil {
			ts.T().Logf("Failed to delete the bootstrap flow: %v", err)
		}
	}
	if ts.connectionID != "" {
		if status, body := apiRequest(&ts.Suite, http.MethodDelete,
			authenticationEndpointPath+"/"+ts.connectionID, nil); status != http.StatusNoContent {
			ts.T().Logf("Failed to delete the authentication endpoint connection: %d %s", status, string(body))
		}
	}
	ts.fixtures.deleteIdentities(&ts.Suite)
	if ts.service != nil {
		ts.service.close()
	}
}

func (ts *ExtensionAuthenticationTestSuite) SetupTest() {
	ts.service.reset()
}

func (ts *ExtensionAuthenticationTestSuite) authStep(properties map[string]interface{},
	routes map[string]string) map[string]interface{} {
	props := map[string]interface{}{"connectionId": ts.connectionID}
	for key, value := range properties {
		props[key] = value
	}
	node := extensionNode(authNode, props, routes)
	node["executor"] = map[string]interface{}{"name": extensionAuthenticationExecutorName}
	return node
}

// federatedFlow is for users who may not exist yet:
//
//	start -> ext_auth (allowAuthenticationWithoutLocalUser) -> provision -> authorize -> auth_assert -> end
func (ts *ExtensionAuthenticationTestSuite) federatedFlow(handle string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Authentication Federated Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			startNode(authNode),
			ts.authStep(map[string]interface{}{"allowAuthenticationWithoutLocalUser": true},
				map[string]string{"onSuccess": "provision"}),
			{
				"id":        "provision",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "ProvisioningExecutor"},
				"onSuccess": "auth_assert",
			},
			authAssertNode(),
			endNode(),
		},
	}
}

// signInOnlyFlow signs in whoever the connection resolves and provisions no one.
func (ts *ExtensionAuthenticationTestSuite) signInOnlyFlow(handle string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Authentication Sign In Only Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			startNode(authNode),
			ts.authStep(nil, map[string]string{"onSuccess": "auth_assert"}),
			authAssertNode(),
			endNode(),
		},
	}
}

// secondFactorFlow runs the organization's service after a password sign-in:
//
//	start -> prompt_credentials -> credentials_auth -> ext_auth -> linking -> auth_assert -> end
func (ts *ExtensionAuthenticationTestSuite) secondFactorFlow(handle string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Authentication Second Factor Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: append([]map[string]interface{}{
			startNode("prompt_credentials"),
			promptCredentialsNode("credentials_auth"),
			credentialsAuthNode(authNode),
			ts.authStep(nil, map[string]string{"onSuccess": "linking"}),
		}, linkingNodes()...),
	}
}

func linkingNode() map[string]interface{} {
	return map[string]interface{}{
		"id":           "linking",
		"type":         "TASK_EXECUTION",
		"executor":     map[string]interface{}{"name": "AccountLinkingExecutor"},
		"onSuccess":    "auth_assert",
		"onIncomplete": "linking_prompt",
	}
}

// linkingFlow is for a user who exists locally. The first sign-in asks the user to confirm the match and
// prove the local account with its password, which records the link; later sign-ins need neither.
//
//	start -> ext_auth -> linking -> (prompt, verify) -> linking -> auth_assert -> end
func (ts *ExtensionAuthenticationTestSuite) linkingFlow(handle string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Authentication Linking Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: append([]map[string]interface{}{
			startNode(authNode),
			ts.authStep(nil, map[string]string{"onSuccess": "linking"}),
		}, linkingNodes()...),
	}
}

// linkingNodes are the nodes from linking to the end: the linking step, its confirmation prompt, the
// password verification it falls back to, and the assertion.
func linkingNodes() []map[string]interface{} {
	return []map[string]interface{}{
		linkingNode(),
		{
			"id":   "linking_prompt",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{"action": map[string]interface{}{
					"ref": common.LinkAccountAction, "type": "CONFIRM", "nextNode": "verify_prompt"}},
				{"action": map[string]interface{}{
					"ref": common.SeparateAccountAction, "type": "REJECT", "nextNode": "linking"}},
			},
		},
		promptCredentialsNodeNamed("verify_prompt", "verify_auth", common.VerifyPasswordAction),
		{
			"id":           "verify_auth",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "CredentialsAuthExecutor", "inputs": credentialInputs},
			"onSuccess":    "linking",
			"onIncomplete": "verify_prompt",
		},
		authAssertNode(),
		endNode(),
	}
}

func promptCredentialsNodeNamed(id, next, action string) map[string]interface{} {
	return map[string]interface{}{
		"id":   id,
		"type": "PROMPT",
		"prompts": []map[string]interface{}{
			{
				"inputs": credentialInputs,
				"action": map[string]interface{}{"ref": action, "nextNode": next},
			},
		},
	}
}

func (ts *ExtensionAuthenticationTestSuite) useFlow(flow testutils.Flow) {
	ts.T().Helper()
	ts.fixtures.bindFlow(&ts.Suite, createTestFlow(&ts.Suite, flow))
}

func verifiedAnswer(subject, username string) serviceAnswer {
	return okAnswer(`{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"` + subject + `","attributes":{` +
		`"username":"` + username + `","email":"` + username + `@example.com","given_name":"Peter"}}}`)
}

func (ts *ExtensionAuthenticationTestSuite) signedInSubject(result *common.FlowStep, raw string) string {
	ts.T().Helper()
	ts.Require().Nil(result.Error, "A completed flow should carry no error: %s", raw)
	ts.Require().Equal("COMPLETE", result.FlowStatus, "Flow should complete: %s", raw)
	claims, err := testutils.DecodeJWT(result.Assertion)
	ts.Require().NoError(err, "The assertion should be a decodable JWT")
	return claims.Sub
}

func (ts *ExtensionAuthenticationTestSuite) TestFederatedFirstSignInProvisionsAndTheNextFindsTheUser() {
	ts.useFlow(ts.federatedFlow("ext_auth_endpoint_federated_flow"))
	deleteUserOnCleanup(&ts.Suite, authEndpointFederatedUsername)
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-1", authEndpointFederatedUsername))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)
	ts.Require().Equal("COMPLETE", step.FlowStatus, "One call should provision and sign the user in: %+v", step)

	user, err := testutils.FindUserByAttribute("username", authEndpointFederatedUsername)
	ts.Require().NoError(err)
	ts.Require().NotNil(user, "The first sign-in should create the user")
	claims, err := testutils.DecodeJWT(step.Assertion)
	ts.Require().NoError(err)
	ts.Equal(user.ID, claims.Sub)
	attrs, err := testutils.GetUserAttributes(*user)
	ts.Require().NoError(err)
	ts.Equal(authEndpointFederatedUsername+"@example.com", attrs["email"], "Mapped attributes are taken")
	ts.Equal("Peter", attrs["given_name"], "Mapped attributes are taken")

	ts.service.reset()
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-1", authEndpointFederatedUsername))
	again, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)
	ts.Equal(user.ID, ts.signedInSubject(again, ""), "The second sign-in finds the same user through the recorded link")
	sameUser, err := testutils.FindUserByAttribute("username", authEndpointFederatedUsername)
	ts.Require().NoError(err)
	ts.Equal(user.ID, sameUser.ID, "No second user is provisioned")
}

// Redirecting the browser is the Identity Provider (Custom) connection's part. An authentication endpoint that
// answers with a redirect URL breaks the contract, so the flow ends in the generic call failure and the browser
// is never sent to the URL.
func (ts *ExtensionAuthenticationTestSuite) TestIncompleteWithARedirectURLIsAContractError() {
	ts.useFlow(ts.federatedFlow("ext_auth_endpoint_redirect_flow"))
	ts.service.answerInTurn(authEndpoint, okAnswer(`{"actionStatus":"INCOMPLETE","redirectUrl":"`+
		authEndpointRedirectingServiceURL+`"}`))

	step, raw := initiate(&ts.Suite, ts.fixtures.appID)

	ts.NotEqual("REDIRECTION", step.Type, "The browser must not be redirected: %s", raw)
	ts.NotContains(raw, authEndpointRedirectingServiceURL, "The service's redirect URL must not reach the client")
	ts.Empty(step.Assertion, "No one is signed in")
	ts.Equal("ERROR", step.FlowStatus, "A contract error ends the flow: %s", raw)
	ts.Require().NotNil(step.Error, "The flow should report the call failure: %s", raw)
	ts.Equal(errCodeExtensionCallFailed, step.Error.Code, "The error should be the generic call failure")
	ts.Equal(msgExtensionCallFailed, step.Error.Message.DefaultValue, "The client should see the generic message")
	ts.Len(ts.service.callsTo(authEndpoint), 1, "The service should be called once")
}

// INCOMPLETE without a redirect URL asks the user to try again: the flow follows onIncomplete back to the prompt
// with the service's message, and the next call carries the new input. Only the inputs the step names are sent.
func (ts *ExtensionAuthenticationTestSuite) TestIncompleteAsksAgainAndSendsOnlyTheSelectedInputs() {
	pinInputs := []map[string]interface{}{
		{"ref": "input_pin", "identifier": authEndpointPinInput, "type": "PASSWORD_INPUT", "required": true},
		{"ref": "input_nickname", "identifier": authEndpointUnselectedInput, "type": "TEXT_INPUT", "required": true},
	}
	ts.useFlow(testutils.Flow{
		Name:     "Extension Authentication Retry Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "ext_auth_endpoint_retry_flow",
		Nodes: []map[string]interface{}{
			startNode(authEndpointPinPrompt),
			{
				"id":   authEndpointPinPrompt,
				"type": "PROMPT",
				"prompts": []map[string]interface{}{{
					"inputs": pinInputs,
					"action": map[string]interface{}{"ref": authEndpointPinAction, "nextNode": authNode},
				}},
			},
			ts.authStep(map[string]interface{}{"inputKeys": []string{authEndpointPinInput}},
				map[string]string{"onSuccess": "auth_assert", "onIncomplete": authEndpointPinPrompt}),
			authAssertNode(),
			endNode(),
		},
	})
	ts.service.answerInTurn(authEndpoint,
		okAnswer(`{"actionStatus":"INCOMPLETE","failureReason":"wrong_pin","failureDescription":"Wrong PIN."}`),
		verifiedAnswer("ext-sub-retry", authEndpointLocalUsername))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err, "Failed to initiate authentication flow")
	ts.Require().True(common.HasInput(step.Data.Inputs, authEndpointPinInput), "The flow should ask for the PIN")

	retry, raw := submit(&ts.Suite, step, map[string]string{
		authEndpointPinInput: "1111", authEndpointUnselectedInput: "peter",
	}, authEndpointPinAction)
	ts.Require().Equal("INCOMPLETE", retry.FlowStatus, "INCOMPLETE should follow onIncomplete: %s", raw)
	ts.True(common.HasInput(retry.Data.Inputs, authEndpointPinInput), "The PIN prompt should be shown again: %s", raw)
	ts.Require().NotNil(retry.Error, "The prompt should carry the service's message: %s", raw)
	ts.Equal(errCodeExtensionInputRequired, retry.Error.Code, "The error should be the input request")
	ts.Equal("Wrong PIN.", retry.Error.Description.DefaultValue, "failureDescription is what the user sees")
	ts.Empty(retry.Assertion, "No one is signed in before the service verifies a user")

	result, raw := submit(&ts.Suite, retry, map[string]string{
		authEndpointPinInput: "2222", authEndpointUnselectedInput: "peter",
	}, authEndpointPinAction)
	ts.Equal(ts.fixtures.userID, ts.signedInSubject(result, raw), "The second answer signs the user in")

	calls := ts.service.callsTo(authEndpoint)
	ts.Require().Len(calls, 2, "Each submission should call the service once")
	for i, pin := range []string{"1111", "2222"} {
		assertExactBody(&ts.Suite, calls[i], map[string]interface{}{
			"version":     extensionContractVersion,
			"application": map[string]interface{}{"id": ts.fixtures.appID},
			"userInputs":  map[string]interface{}{authEndpointPinInput: pin},
		}, "Call "+pin)
	}
}

func (ts *ExtensionAuthenticationTestSuite) TestKnownLocalUserNamedByUsernameSignsInDirectly() {
	ts.useFlow(ts.signInOnlyFlow("ext_auth_endpoint_known_user_flow"))
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-known", authEndpointLocalUsername))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.Equal(ts.fixtures.userID, ts.signedInSubject(step, ""), "The service is trusted: no link, no password prompt")
	calls := ts.service.callsTo(authEndpoint)
	ts.Require().Len(calls, 1)
	// As a first factor no user is resolved yet, so the request names none.
	assertExactBody(&ts.Suite, calls[0], map[string]interface{}{
		"version":     extensionContractVersion,
		"application": map[string]interface{}{"id": ts.fixtures.appID},
		"userInputs":  map[string]interface{}{},
	}, "First-factor request")
}

func (ts *ExtensionAuthenticationTestSuite) TestKnownLocalUserNamedByUserIDSignsInDirectly() {
	ts.useFlow(ts.signInOnlyFlow("ext_auth_endpoint_known_user_id_flow"))
	ts.service.answerInTurn(authEndpoint, okAnswer(`{"actionStatus":"SUCCESS","authenticatedUser":`+
		`{"subject":"ext-sub-id","attributes":{"userID":"`+ts.fixtures.userID+`","username":"ignored-name"}}}`))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.Equal(ts.fixtures.userID, ts.signedInSubject(step, ""), "A user ID names the user, whatever the username says")
}

func (ts *ExtensionAuthenticationTestSuite) TestKnownLocalUserNeedsNoPromptInAFlowThatHasLinking() {
	ts.useFlow(ts.linkingFlow("ext_auth_endpoint_linking_flow"))
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-link", authEndpointLocalUsername))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.Equal(ts.fixtures.userID, ts.signedInSubject(step, ""), "A user the service names is already resolved")
}

func (ts *ExtensionAuthenticationTestSuite) TestNoLocalUserSignsInNoOneWithoutProvisioning() {
	ts.useFlow(ts.signInOnlyFlow("ext_auth_endpoint_unknown_user_flow"))
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-unknown", "nobody-by-that-name"))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.Empty(step.Assertion, "No local user matches and the flow does not provision: %+v", step)
	ts.NotEqual("COMPLETE", step.FlowStatus)
}

// An identity whose linking attribute matches more than one local user signs in no one, rather than picking one.
func (ts *ExtensionAuthenticationTestSuite) TestIdentityMatchingSeveralUsersSignsInNoOne() {
	const twinUsername = "extauthtwin"
	twinID, err := testutils.CreateUser(testutils.User{OUID: ts.fixtures.ouID, Type: authEndpointUserType.Handle,
		Attributes: json.RawMessage(`{"username":"` + twinUsername + `","password":"` + authEndpointLocalPassword +
			`","email":"extauthuser@example.com"}`)})
	ts.Require().NoError(err, "Failed to create a second user with the fixture user's email")
	ts.T().Cleanup(func() {
		if err := testutils.CleanupUsers([]string{twinID}); err != nil {
			ts.T().Logf("Failed to delete user %s: %v", twinUsername, err)
		}
	})
	connectionID := ts.createConnectionWith("ext-auth-endpoint-email-linking", []testutils.AttributeMapping{
		{ExternalAttribute: "email", LocalAttribute: "email"}}, &testutils.AccountLinking{Attributes: []string{"email"}})
	ts.useFlow(ts.signInFlowWith("ext_auth_endpoint_ambiguous_flow", connectionID))
	ts.service.answerInTurn(authEndpoint, okAnswer(`{"actionStatus":"SUCCESS","authenticatedUser":`+
		`{"subject":"ext-sub-twins","attributes":{"email":"extauthuser@example.com"}}}`))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.assertRefusedAs(step, "AUTHN-MGR-1009", "Two users hold the email, so the identity is refused as ambiguous")
}

// A userID that names no entity refuses the sign-in rather than leaving the identity to account linking.
func (ts *ExtensionAuthenticationTestSuite) TestUserIDNamingNoUserSignsInNoOne() {
	ts.useFlow(ts.signInOnlyFlow("ext_auth_endpoint_unknown_user_id_flow"))
	ts.service.answerInTurn(authEndpoint, okAnswer(`{"actionStatus":"SUCCESS","authenticatedUser":`+
		`{"subject":"ext-sub-no-user","attributes":{"userID":"00000000-0000-7000-8000-00000000dead",`+
		`"username":"`+authEndpointLocalUsername+`"}}}`))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.assertRefusedAs(step, "AUTHN-MGR-1007", "A user ID naming no user signs in no one, whatever the username says")
}

// A userID that names an entity other than a user, here the application, refuses the sign-in.
func (ts *ExtensionAuthenticationTestSuite) TestUserIDNamingAnEntityThatIsNotAUserSignsInNoOne() {
	ts.useFlow(ts.signInOnlyFlow("ext_auth_endpoint_non_user_id_flow"))
	ts.service.answerInTurn(authEndpoint, okAnswer(`{"actionStatus":"SUCCESS","authenticatedUser":`+
		`{"subject":"ext-sub-app","attributes":{"userID":"`+ts.fixtures.appID+`"}}}`))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.assertRefusedAs(step, "AUTHN-MGR-1007", "An application is not a user to sign in")
}

// A connection that configures no account linking matches the verified identity to a local user on username.
func (ts *ExtensionAuthenticationTestSuite) TestConnectionWithoutAccountLinkingMatchesOnUsername() {
	connectionID := ts.createConnectionWith("ext-auth-endpoint-default-linking", []testutils.AttributeMapping{
		{ExternalAttribute: "username", LocalAttribute: "username"}}, nil)
	ts.useFlow(ts.signInFlowWith("ext_auth_endpoint_default_linking_flow", connectionID))
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-default-linking", authEndpointLocalUsername))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.Equal(ts.fixtures.userID, ts.signedInSubject(step, ""), "The username names the local user")
}

// An identity left unresolved by the authentication step is matched again by the linking step after a pause, when
// it is read back from the stored flow.
func (ts *ExtensionAuthenticationTestSuite) TestLinkingAfterAPauseReadsTheStoredIdentity() {
	const username = "extauthpaused"
	deleteUserOnCleanup(&ts.Suite, username)
	ts.useFlow(testutils.Flow{
		Name:     "Extension Authentication Paused Linking Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "ext_auth_endpoint_paused_linking_flow",
		Nodes: []map[string]interface{}{
			startNode(authNode),
			ts.authStep(map[string]interface{}{"allowAuthenticationWithoutLocalUser": true},
				map[string]string{"onSuccess": "pause_prompt"}),
			{
				"id":   "pause_prompt",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{"action": map[string]interface{}{"ref": "continue", "nextNode": "linking"}},
				},
			},
			{
				"id":           "linking",
				"type":         "TASK_EXECUTION",
				"executor":     map[string]interface{}{"name": "AccountLinkingExecutor"},
				"onSuccess":    "provision",
				"onIncomplete": "linking_prompt",
			},
			linkingNodes()[1], linkingNodes()[2], linkingNodes()[3],
			{
				"id":        "provision",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "ProvisioningExecutor"},
				"onSuccess": "auth_assert",
			},
			authAssertNode(),
			endNode(),
		},
	})
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-paused", username))

	step, raw := initiate(&ts.Suite, ts.fixtures.appID)
	ts.Require().Empty(step.Assertion, "The flow should pause at the prompt: %s", raw)
	result, raw := submit(&ts.Suite, step, map[string]string{}, "continue")

	subject := ts.signedInSubject(result, raw)
	ts.NotEqual(ts.fixtures.userID, subject, "No local user holds the username, so a new one signs in")
}

// assertRefusedAs checks that the flow ended in error with the given code and signed no one in.
func (ts *ExtensionAuthenticationTestSuite) assertRefusedAs(step *common.FlowStep, code, msg string) {
	ts.T().Helper()
	ts.Empty(step.Assertion, "%s: %+v", msg, step)
	ts.Equal("ERROR", step.FlowStatus, "The flow should end in error: %+v", step)
	ts.Require().NotNil(step.Error, "The flow should report why: %+v", step)
	ts.Equal(code, step.Error.Code, msg)
}

// createConnectionWith creates an authentication endpoint connection to the mock service with the given attribute
// mappings and account linking, and deletes it when the test ends. It registers the delete before the test's flow
// is created, so the flow that references the connection is deleted first.
func (ts *ExtensionAuthenticationTestSuite) createConnectionWith(name string,
	mappings []testutils.AttributeMapping, linking *testutils.AccountLinking) string {
	ts.T().Helper()
	status, body := apiRequest(&ts.Suite, http.MethodPost, authenticationEndpointPath, map[string]interface{}{
		"name":      name,
		"ouId":      ts.fixtures.ouID,
		"url":       ts.service.endpointURL(authEndpoint),
		"timeoutMs": 5000,
		"attributeConfiguration": testutils.AttributeConfiguration{
			UserTypeResolution: &testutils.UserTypeResolution{Default: authEndpointUserType.Handle},
			UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
				UserType: authEndpointUserType.Handle, Attributes: mappings}},
			AccountLinking: linking,
		},
	})
	ts.Require().Equal(http.StatusCreated, status, "Failed to create connection %s: %s", name, string(body))
	var created map[string]interface{}
	ts.Require().NoError(json.Unmarshal(body, &created))
	connectionID, _ := created["id"].(string)
	ts.Require().NotEmpty(connectionID)
	ts.T().Cleanup(func() {
		if status, body := apiRequest(&ts.Suite, http.MethodDelete, authenticationEndpointPath+"/"+connectionID,
			nil); status != http.StatusNoContent {
			ts.T().Logf("Failed to delete connection %s: %d %s", name, status, string(body))
		}
	})
	return connectionID
}

// signInFlowWith is the sign-in-only flow, calling the given connection.
func (ts *ExtensionAuthenticationTestSuite) signInFlowWith(handle, connectionID string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Authentication Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			startNode(authNode),
			ts.authStep(map[string]interface{}{"connectionId": connectionID},
				map[string]string{"onSuccess": "auth_assert"}),
			authAssertNode(),
			endNode(),
		},
	}
}

func (ts *ExtensionAuthenticationTestSuite) TestSecondFactorKeepsTheSignedInUser() {
	ts.useFlow(ts.secondFactorFlow("ext_auth_endpoint_second_factor_flow"))
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-mfa", authEndpointLocalUsername))

	result, raw := ts.fixtures.submitCredentials(&ts.Suite, ts.fixtures.startLogin(&ts.Suite))

	ts.Equal(ts.fixtures.userID, ts.signedInSubject(result, raw), "The service confirms the password user, with no prompt")
	calls := ts.service.callsTo(authEndpoint)
	ts.Require().Len(calls, 1)
	assertExactBody(&ts.Suite, calls[0], map[string]interface{}{
		"version":     extensionContractVersion,
		"application": map[string]interface{}{"id": ts.fixtures.appID},
		"user":        map[string]interface{}{"id": ts.fixtures.userID},
		"userInputs":  map[string]interface{}{},
	}, "Second-factor request")
}

func (ts *ExtensionAuthenticationTestSuite) TestSecondFactorNamingAnotherExistingUserIsRefused() {
	ts.useFlow(ts.secondFactorFlow("ext_auth_endpoint_other_user_flow"))
	otherID, err := testutils.CreateUser(testutils.User{
		Type: authEndpointUser.Type, OUID: ts.fixtures.ouID,
		Attributes: json.RawMessage(`{"username": "extauthother", "password": "ExtAuthOther123!"}`),
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() { _ = testutils.CleanupUsers([]string{otherID}) })
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-other-user", "extauthother"))

	result, raw := ts.fixtures.submitCredentials(&ts.Suite, ts.fixtures.startLogin(&ts.Suite))

	ts.Empty(result.Assertion, "The service must not switch the signed-in user: %s", raw)
	ts.NotEqual("COMPLETE", result.FlowStatus, raw)
}

func (ts *ExtensionAuthenticationTestSuite) TestSecondFactorForAnotherIdentityIsRefused() {
	ts.useFlow(ts.secondFactorFlow("ext_auth_endpoint_other_identity_flow"))
	ts.service.answerInTurn(authEndpoint, verifiedAnswer("ext-sub-other", "someone-else"))

	result, raw := ts.fixtures.submitCredentials(&ts.Suite, ts.fixtures.startLogin(&ts.Suite))

	ts.Empty(result.Assertion, "A different identity must not sign anyone in: %s", raw)
	ts.NotEqual("COMPLETE", result.FlowStatus, raw)
}

func (ts *ExtensionAuthenticationTestSuite) TestServiceAnswerWithoutAVerifiedUserSignsInNoOne() {
	ts.useFlow(ts.signInOnlyFlow("ext_auth_endpoint_no_user_flow"))
	ts.service.answerInTurn(authEndpoint, okAnswer(`{"actionStatus":"SUCCESS"}`))

	step, err := common.InitiateAuthenticationFlow(ts.fixtures.appID, false, nil, "")
	ts.Require().NoError(err)

	ts.Empty(step.Assertion)
	ts.Equal("ERROR", step.FlowStatus, "%+v", step)
	ts.Require().NotNil(step.Error)
	ts.Equal(errCodeUserNotAuthenticated, step.Error.Code)
}

// A flow whose step names the connection is listed among its usages and keeps it from being deleted.
func (ts *ExtensionAuthenticationTestSuite) TestAFlowNamingTheConnectionBlocksItsDeletion() {
	flowID := createTestFlow(&ts.Suite, ts.signInOnlyFlow("ext_auth_endpoint_usage_flow"))
	connectionPath := authenticationEndpointPath + "/" + ts.connectionID

	status, body := apiRequest(&ts.Suite, http.MethodGet, connectionPath+"/usages", nil)
	ts.Require().Equal(http.StatusOK, status, "The usages should be listed: %s", string(body))
	var usages struct {
		Usages []struct {
			ID string `json:"id"`
		} `json:"usages"`
	}
	ts.Require().NoError(json.Unmarshal(body, &usages), "The usages should decode: %s", string(body))
	ids := make([]string, 0, len(usages.Usages))
	for _, usage := range usages.Usages {
		ids = append(ids, usage.ID)
	}
	ts.Contains(ids, flowID, "The flow naming the connection should be listed")

	status, body = apiRequest(&ts.Suite, http.MethodDelete, connectionPath, nil)
	ts.Require().Equal(http.StatusConflict, status, "A connection a flow names should not be deletable: %s",
		string(body))
	var apiErr common.ErrorResponse
	ts.Require().NoError(json.Unmarshal(body, &apiErr), "The error should decode: %s", string(body))
	ts.Equal("IDP-1013", apiErr.Code, "The deletion should be refused for its blocking dependencies")
	status, body = apiRequest(&ts.Suite, http.MethodGet, connectionPath, nil)
	ts.Equal(http.StatusOK, status, "The connection should be unchanged: %s", string(body))
}

func (ts *ExtensionAuthenticationTestSuite) TestFlowNamingAMissingConnectionIsRefusedAtSave() {
	node := ts.authStep(nil, map[string]string{"onSuccess": "auth_assert"})
	node["properties"] = map[string]interface{}{"connectionId": "00000000-0000-7000-8000-00000000dead"}

	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name:     "Extension Authentication Missing Connection Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "ext_auth_endpoint_missing_connection_flow",
		Nodes:    []map[string]interface{}{startNode(authNode), node, authAssertNode(), endNode()},
	})
	if err == nil {
		_ = testutils.DeleteFlow(flowID)
	}

	ts.Error(err, "A flow naming a connection that does not exist is refused")
}

// The authentication endpoint receives no runtime data, so a step that names some is refused at save rather
// than silently sending nothing.
func (ts *ExtensionAuthenticationTestSuite) TestFlowNamingRuntimeDataKeysIsRefusedAtSave() {
	flow := testutils.Flow{
		Name:     "Extension Authentication Runtime Data Keys Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "ext_auth_endpoint_runtime_data_keys_flow",
		Nodes: []map[string]interface{}{
			startNode(authNode),
			ts.authStep(map[string]interface{}{"runtimeDataKeys": []string{"userID"}},
				map[string]string{"onSuccess": "auth_assert"}),
			authAssertNode(),
			endNode(),
		},
	}

	assertRefusedAsUnsupportedProperty(&ts.Suite, flow, authNode, extensionAuthenticationExecutorName,
		"runtimeDataKeys")
}
