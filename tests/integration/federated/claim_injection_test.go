// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package federated

import (
	"maps"
	"net/http"
	"time"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// Claims naming flow control state.
//
// A federated identity's claims are stored in the flow's runtime data, which is also where the
// executors keep the state they act on. A claim that shares a name with that state must not set it: the
// identity provider speaks for its own users, not for which local account the flow acts on.

// otpAfterFederationFlow signs in through the connection and then proves the user with an SMS OTP, the
// shape of the social-plus-SMS sign-in template with the generic OIDC executor in place of Google.
func otpAfterFederationFlow(handle, idpID, senderID string) testutils.Flow {
	return testutils.Flow{
		Name:     "Federated OTP Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "oidc_auth"},
			{
				"id":         "oidc_auth",
				"type":       "TASK_EXECUTION",
				"properties": map[string]interface{}{"idpId": idpID},
				"executor":   map[string]interface{}{"name": "OIDCAuthExecutor"},
				"onSuccess":  "provisioning",
			},
			{
				"id":        "provisioning",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "ProvisioningExecutor"},
				"onSuccess": "generate_otp",
			},
			{
				"id":        "generate_otp",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "OTPExecutor", "mode": "generate"},
				"onSuccess": "sms_send",
			},
			{
				"id":         "sms_send",
				"type":       "TASK_EXECUTION",
				"properties": map[string]interface{}{"senderId": senderID, "smsTemplate": "otp"},
				"executor":   map[string]interface{}{"name": "SMSExecutor"},
				"onSuccess":  "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_otp", "identifier": "otp", "type": "OTP_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_otp", "nextNode": "verify_otp"},
					},
				},
			},
			{
				"id":        "verify_otp",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "OTPExecutor", "mode": "verify"},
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
}

// startSMSMock starts a notification mock and a sender that delivers to it, both removed when the test
// ends.
func (s *FederatedMappingSuite) startSMSMock() (*testutils.MockNotificationServer, string) {
	s.T().Helper()
	mock, err := testutils.NewMockNotificationServer()
	s.Require().NoError(err, "failed to start the notification mock")
	s.T().Cleanup(func() { _ = mock.Stop() })

	senderID, err := testutils.CreateNotificationSender(testutils.NotificationSender{
		Name:     "Federated Claim Injection Sender",
		Provider: "custom",
		Properties: []testutils.SenderProperty{
			{Name: "url", Value: mock.GetSendSMSURL()},
			{Name: "http_method", Value: "POST"},
			{Name: "content_type", Value: "JSON"},
		},
	})
	s.Require().NoError(err, "failed to create the notification sender")
	s.T().Cleanup(func() { _ = testutils.DeleteNotificationSender(senderID) })
	return mock, senderID
}

// awaitSMS returns the first message the mock receives within a short window, or nil when none does.
func awaitSMS(mock *testutils.MockNotificationServer) *testutils.SMSMessage {
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if message := mock.GetLastMessage(); message != nil {
			return message
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// An identity provider must not get another account's OTP by asserting that account's id, or a number that
// account holds, and so cannot sign in as it: claims never name the user an OTP is generated for.
func (s *FederatedMappingSuite) TestClaimsCannotTakeOverAnAccountThroughOTP() {
	const victimNumber = "+15550000777"
	mock, senderID := s.startSMSMock()
	for name, tc := range map[string]struct {
		victimAttributes map[string]interface{}
		claims           func(victimID string) map[string]interface{}
	}{
		"the account's id": {
			claims: func(victimID string) map[string]interface{} {
				return map[string]interface{}{"userID": victimID, "mobile_number": "+15550000123"}
			},
		},
		"the account's number": {
			victimAttributes: map[string]interface{}{"mobile_number": victimNumber},
			claims: func(string) map[string]interface{} {
				return map[string]interface{}{"mobile_number": victimNumber}
			},
		},
	} {
		s.Run(name, func() {
			victimEmail := s.nextSubject() + "@example.com"
			victim := map[string]interface{}{"username": victimEmail, "email": victimEmail}
			maps.Copy(victim, tc.victimAttributes)
			victimID := s.createLocalUser(victim)

			clientID := "fed_claim_injection_" + s.nextSubject()
			appID := s.createScenarioApp(
				otpAfterFederationFlow("auth_flow_"+clientID, s.idpID, senderID), clientID)

			attacker := s.baseUser(s.nextSubject())
			maps.Copy(attacker.Custom, tc.claims(victimID))
			s.applyConfig(mapping(fedPersonType.Handle, pair("email", "email")))
			s.mockOIDC.AddUser(attacker)
			mock.ClearMessages()

			step, err := s.authenticateFlow(appID, attacker.Sub)
			s.Require().NoError(err, "the federated callback should be answered")

			s.Equal("ERROR", step.FlowStatus, "a claim must not name the user to send an OTP to, got %+v", step)
			s.Require().NotNil(step.Error, "the terminal step should carry its error, got %+v", step)
			s.Equal("FET-1001", step.Error.Code, "expected the user-not-found error, got %+v", step.Error)
			s.Empty(step.Assertion, "the identity provider must not sign in as the account it named")
			s.Nil(awaitSMS(mock), "an OTP was sent to the number the claim named")
		})
	}
}

// A number the identity provider asserts must not receive the OTP of another account the person names. The
// account has no number of its own, so the asserted one would otherwise be the only place to send it.
func (s *FederatedMappingSuite) TestClaimedNumberDoesNotReceiveANamedAccountsOTP() {
	mock, senderID := s.startSMSMock()
	victimEmail := s.nextSubject() + "@example.com"
	s.createLocalUser(map[string]interface{}{"username": victimEmail, "email": victimEmail})

	inputs := []map[string]interface{}{
		{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"ref": "input_mobile", "identifier": "mobile_number", "type": "PHONE_INPUT", "required": true},
	}
	flow := otpAfterFederationFlow("auth_flow_fed_claimed_number", s.idpID, senderID)
	nodes := flow.Nodes.([]map[string]interface{})
	for _, node := range nodes {
		if node["id"] == "generate_otp" {
			node["executor"] = map[string]interface{}{"name": "OTPExecutor", "mode": "generate", "inputs": inputs}
			node["onIncomplete"] = "prompt_username"
		}
	}
	flow.Nodes = append(nodes, map[string]interface{}{
		"id":   "prompt_username",
		"type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"inputs": inputs,
			"action": map[string]interface{}{"ref": "action_username", "nextNode": "generate_otp"},
		}},
	})
	appID := s.createScenarioApp(flow, "fed_claimed_number")

	attacker := s.baseUser(s.nextSubject())
	attacker.Custom["mobile_number"] = "+15550000999"
	s.applyConfig(mapping(fedPersonType.Handle, pair("email", "email")))
	s.mockOIDC.AddUser(attacker)

	step, err := s.authenticateFlow(appID, attacker.Sub)
	s.Require().NoError(err, "the federated callback should be answered")
	s.Require().Equal("INCOMPLETE", step.FlowStatus, "the username should be asked for, got %+v", step)
	s.Require().True(common.HasInput(step.Data.Inputs, "username"),
		"the username should be asked for, got %+v", step.Data.Inputs)

	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"username": victimEmail}, "action_username",
		step.ChallengeToken)
	s.Require().NoError(err, "naming the account should be answered")
	s.Equal("ERROR", step.FlowStatus, "the account has nowhere to receive a code, got %+v", step)
	s.Nil(awaitSMS(mock), "the named account's OTP was sent to the number the claim supplied")
}

// A registration sends the OTP to a number only the identity provider supplies, since the user does not exist
// yet. When a suspended account holds that number, nothing is sent to it.
func (s *FederatedMappingSuite) TestRegistrationSendsNoOTPToASuspendedAccountsNumber() {
	const number = "+15550000888"
	mock, senderID := s.startSMSMock()
	appID := s.otpRegistrationApp("fed_reg_suspended_number", senderID)
	holderEmail := s.nextSubject() + "@example.com"
	holderID := s.createLocalUser(map[string]interface{}{
		"username": holderEmail, "email": holderEmail, "mobile_number": number})
	s.applyConfig(mapping(fedPersonType.Handle, pair("email", "email")))

	register := func() *common.FlowStep {
		user := s.baseUser(s.nextSubject())
		user.Custom["mobile_number"] = number
		s.mockOIDC.AddUser(user)
		s.activeSub = user.Sub
		mock.ClearMessages()

		step, err := common.InitiateRegistrationFlow(appID, false, nil, "")
		s.Require().NoError(err, "failed to initiate the registration flow")
		s.Require().Equal("REDIRECTION", step.Type, "expected a redirection, got %+v", step)
		code, state, err := testutils.SimulateFederatedOAuthFlow(step.Data.RedirectURL)
		s.Require().NoError(err, "failed to simulate authorization at the identity provider")
		step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"code": code, "state": state}, "",
			step.ChallengeToken)
		s.Require().NoError(err, "the federated callback should be answered")
		return step
	}

	step := register()
	s.Require().Equal("INCOMPLETE", step.FlowStatus, "expected the flow to wait for the OTP, got %+v", step)
	s.NotNil(awaitSMS(mock), "an account that is not suspended does not hold back the OTP")

	s.suspendUser(holderID)
	step = register()
	s.Require().Equal("ERROR", step.FlowStatus, "expected the suspension to refuse the step, got %+v", step)
	s.Require().NotNil(step.Error, "the terminal step should carry its error, got %+v", step)
	s.Equal("FET-1114", step.Error.Code, "expected the account-suspended error, got %+v", step.Error)
	s.Nil(awaitSMS(mock), "an OTP was sent to a suspended account's number")
}

// otpRegistrationApp creates an application whose registration flow signs in through the connection and then
// proves the claimed number with an SMS OTP.
func (s *FederatedMappingSuite) otpRegistrationApp(clientID, senderID string) string {
	s.T().Helper()
	flow := otpAfterFederationFlow("registration_flow_"+clientID, s.idpID, senderID)
	flow.FlowType = "REGISTRATION"
	// The type resolver steps come first, and provisioning moves behind the OTP.
	var nodes []map[string]interface{}
	for _, node := range fedRegistrationFlow.Nodes.([]map[string]interface{}) {
		switch node["id"] {
		case "start", "user_type_resolver", "prompt_usertype":
			nodes = append(nodes, node)
		}
	}
	for _, node := range flow.Nodes.([]map[string]interface{}) {
		switch node["id"] {
		case "start":
			continue
		case "oidc_auth":
			node["onSuccess"] = "generate_otp"
		case "verify_otp":
			node["onSuccess"] = "provisioning"
		case "provisioning":
			node["onSuccess"] = "auth_assert"
		}
		nodes = append(nodes, node)
	}
	flow.Nodes = nodes
	flowID, err := testutils.CreateFlow(flow)
	s.Require().NoError(err, "failed to create the registration flow")
	s.perTestFlowIDs = append(s.perTestFlowIDs, flowID)

	authFlowID, err := testutils.CreateIsolatedAuthFlow(clientID + "-auth")
	s.Require().NoError(err, "failed to create the isolated authentication flow")
	s.perTestFlowIDs = append(s.perTestFlowIDs, authFlowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:                      "Scenario App " + clientID,
		IsRegistrationFlowEnabled: true,
		ClientID:                  clientID,
		ClientSecret:              clientID + "-secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{fedPersonType.Handle},
		OUID:                      s.ouID,
		AuthFlowID:                authFlowID,
		RegistrationFlowID:        flowID,
	})
	s.Require().NoError(err, "failed to create the scenario application")
	s.perTestAppIDs = append(s.perTestAppIDs, appID)
	return appID
}

// suspendUser suspends the user through the shipped suspension flow.
func (s *FederatedMappingSuite) suspendUser(userID string) {
	s.T().Helper()
	flowID, err := testutils.GetFlowIDByHandle("default-user-suspend-flow", "ADMINISTRATION")
	s.Require().NoError(err, "failed to find the suspension flow")
	token, err := testutils.GetAccessToken()
	s.Require().NoError(err, "failed to get the admin token")
	result, err := common.ExecuteFlowWithToken(token,
		map[string]interface{}{"flowId": flowID, "inputs": map[string]string{"subject": userID}})
	s.Require().NoError(err, "failed to run the suspension flow")
	s.Require().Equal(http.StatusOK, result.StatusCode, "the user should be suspended: %s", result.Body)
	s.Require().Equal("COMPLETE", result.Step.FlowStatus, "the user should be suspended")
}

// conditionalPromptFlow signs in through the connection and then gates a prompt on provisioning
// eligibility, which the executor withholds because the connection does not allow authentication
// without a local user. The prompt makes the condition's outcome visible in the response.
func conditionalPromptFlow(handle, idpID string) testutils.Flow {
	return testutils.Flow{
		Name:     "Federated Conditional Prompt Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "oidc_auth"},
			{
				"id":         "oidc_auth",
				"type":       "TASK_EXECUTION",
				"properties": map[string]interface{}{"idpId": idpID},
				"executor":   map[string]interface{}{"name": "OIDCAuthExecutor"},
				"onSuccess":  "gated_prompt",
			},
			{
				"id":   "gated_prompt",
				"type": "PROMPT",
				"condition": map[string]interface{}{
					"key":    "{{ctx(userEligibleForProvisioning)}}",
					"value":  "true",
					"onSkip": "auth_assert",
				},
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_gated", "identifier": "gated", "type": "TEXT_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_gated", "nextNode": "auth_assert"},
					},
				},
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
}

// An identity provider asserting a claim named after flow control state must not satisfy a node's
// condition, and so cannot select a node the flow would otherwise skip.
func (s *FederatedMappingSuite) TestClaimNamingFlowControlStateCannotSelectNode() {
	appID := s.createScenarioApp(
		conditionalPromptFlow("auth_flow_fed_condition_injection", s.idpID), "fed_condition_injection")

	attacker := s.baseUser(s.nextSubject())
	attacker.Custom["userEligibleForProvisioning"] = "true"
	s.applyConfig(mapping(fedPersonType.Handle, pair("email", "email")))
	s.mockOIDC.AddUser(attacker)

	step, err := s.authenticateFlow(appID, attacker.Sub)
	s.Require().NoError(err)
	s.False(common.HasInput(step.Data.Inputs, "gated"), "the claim satisfied the node's condition")
}

// A user without a number of their own is sent the OTP at the number the identity provider asserted,
// rather than being asked again for what the provider already said.
func (s *FederatedMappingSuite) TestOTPIsSentToTheClaimedNumber() {
	mock, senderID := s.startSMSMock()
	appID := s.createScenarioApp(
		otpAfterFederationFlow("auth_flow_fed_claimed_number", s.idpID, senderID), "fed_claimed_number")

	user := s.knownOIDCIdentity()
	user.Custom["mobile_number"] = "+15550000456"
	s.mockOIDC.AddUser(user)
	mock.ClearMessages()

	step, err := s.authenticateFlow(appID, user.Sub)
	s.Require().NoError(err, "the federated callback should be answered")
	s.Require().Equal("INCOMPLETE", step.FlowStatus, "expected the flow to wait for the OTP, got %+v", step)
	s.True(common.HasInput(step.Data.Inputs, "otp"), "expected the flow to ask for the OTP, got %+v", step)
	s.False(common.HasInput(step.Data.Inputs, "mobile_number"), "the claimed number should not be asked for")

	// The claim is the only place the flow holds a number, so a sent OTP went to it.
	s.NotNil(awaitSMS(mock), "expected an OTP to be sent to the claimed number")
}

// An attribute the application asks for that the user does not hold falls back to the identity
// provider's claim of that name.
func (s *FederatedMappingSuite) TestAssertionCarriesARequestedClaimTheUserLacks() {
	appID := s.createScenarioApp(federatedNodeFlow("auth_flow_fed_claim_in_assertion", "OIDCAuthExecutor",
		map[string]interface{}{"idpId": s.idpID}), "fed_claim_in_assertion", "city")
	user := s.knownOIDCIdentity()
	user.Custom["city"] = "Colombo"
	s.mockOIDC.AddUser(user)

	step, err := s.authenticateFlow(appID, user.Sub)
	s.Require().NoError(err, "the federated callback should be answered")
	s.Require().Equal("COMPLETE", step.FlowStatus, "got %+v %+v", step, step.Error)

	claims, err := testutils.DecodeJWTPayloadMap(step.Assertion)
	s.Require().NoError(err, "failed to decode the assertion")
	s.Equal("Colombo", claims["city"], "the assertion should carry the claimed city")
}

// collectThenAssertFlow signs in through the connection and then collects the city into the user's
// profile.
func collectThenAssertFlow(handle, idpID string) testutils.Flow {
	return testutils.Flow{
		Name:     "Federated Collect Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "oidc_auth"},
			{
				"id":         "oidc_auth",
				"type":       "TASK_EXECUTION",
				"properties": map[string]interface{}{"idpId": idpID},
				"executor":   map[string]interface{}{"name": "OIDCAuthExecutor"},
				"onSuccess":  "attribute_collect",
			},
			{
				"id":   "attribute_collect",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AttributeCollector",
					"inputs": []map[string]interface{}{
						{"ref": "input_city", "identifier": "city", "type": "TEXT_INPUT", "required": true},
					},
				},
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
}

// An attribute the flow collects that the identity provider already asserted is taken from the
// claim rather than asked for.
func (s *FederatedMappingSuite) TestCollectedAttributeIsTakenFromTheClaim() {
	appID := s.createScenarioApp(collectThenAssertFlow("auth_flow_fed_collect_claim", s.idpID), "fed_collect_claim")
	user := s.knownOIDCIdentity()
	user.Custom["city"] = "Kandy"
	s.mockOIDC.AddUser(user)

	step, err := s.authenticateFlow(appID, user.Sub)

	s.Require().NoError(err, "the federated callback should be answered")
	s.False(common.HasInput(step.Data.Inputs, "city"), "the claimed city should not be asked for")
	s.Equal("COMPLETE", step.FlowStatus, "got %+v %+v", step, step.Error)
}
