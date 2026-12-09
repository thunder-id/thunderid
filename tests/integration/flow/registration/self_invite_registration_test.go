// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package registration

import (
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var (
	selfInviteRegistrationFlow = testutils.Flow{
		Name:     "Self Invite Registration Test Flow",
		FlowType: "REGISTRATION",
		Handle:   "reg_flow_self_invite_test",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "user_type_resolver",
			},
			{
				"id":   "user_type_resolver",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "UserTypeResolver",
				},
				"onSuccess":    "prompt_email",
				"onIncomplete": "prompt_email",
			},
			{
				"id":   "prompt_email",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_email",
								"identifier": "email",
								"type":       "EMAIL_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_submit_email",
							"nextNode": "invite_generate",
						},
					},
				},
			},
			{
				"id":   "invite_generate",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "InviteExecutor",
					"mode": "generate",
				},
				"onSuccess": "send_registration_email",
			},
			{
				"id":   "send_registration_email",
				"type": "TASK_EXECUTION",
				"properties": map[string]interface{}{
					"emailTemplate": "self-registration",
				},
				"executor": map[string]interface{}{
					"name": "EmailExecutor",
					"mode": "send",
					"inputs": []map[string]interface{}{
						{
							"identifier": "email",
							"type":       "EMAIL_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess": "invite_sent",
			},
			{
				"id":      "invite_sent",
				"type":    "PROMPT",
				"message": "Invitation sent",
				"next":    "invite_verify",
			},
			{
				"id":   "invite_verify",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "InviteExecutor",
					"mode": "verify",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_invite_token",
							"identifier": "inviteToken",
							"type":       "HIDDEN",
							"required":   true,
						},
					},
				},
				"onSuccess": "prompt_user_details",
			},
			{
				"id":   "prompt_user_details",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_username",
								"identifier": "username",
								"type":       "TEXT_INPUT",
								"required":   true,
							},
							{
								"ref":        "input_password",
								"identifier": "password",
								"type":       "PASSWORD_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_submit_details",
							"nextNode": "provisioning",
						},
					},
				},
			},
			{
				"id":   "provisioning",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "ProvisioningExecutor",
				},
				"onSuccess":    "auth_assert",
				"onIncomplete": "prompt_schema_attrs",
			},
			{
				"id":   "prompt_schema_attrs",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{},
						"action": map[string]interface{}{
							"ref":      "action_schema_attrs",
							"nextNode": "provisioning",
						},
					},
				},
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}

	selfInviteRegTestUserType = testutils.UserType{
		Handle:      "self_invite_reg_test_user",
		DisplayName: "Self Invite Reg Test User",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{
				"type": "string",
			},
			"email": map[string]interface{}{
				"type": "string",
			},
			"password": map[string]interface{}{
				"type":       "string",
				"credential": true,
			},
		},
		AllowSelfRegistration: true,
	}

	selfInviteRegTestOU = testutils.OrganizationUnit{
		Handle:      "self-invite-reg-test-ou",
		Name:        "Self Invite Reg Test OU",
		Description: "Organization unit for self invite registration tests",
	}
)

// SelfInviteRegistrationTestSuite tests registration where the email is confirmed through an invite link
// before the user details are collected.
type SelfInviteRegistrationTestSuite struct {
	suite.Suite
	config         *common.TestSuiteConfig
	mockSMTP       *testutils.MockSMTPServer
	ouID           string
	appID          string
	exposedLinkApp string
	userTypeID     string
	senderID       string
}

func TestSelfInviteRegistrationTestSuite(t *testing.T) {
	suite.Run(t, new(SelfInviteRegistrationTestSuite))
}

func (ts *SelfInviteRegistrationTestSuite) SetupSuite() {
	ts.config = &common.TestSuiteConfig{}

	ts.mockSMTP = testutils.NewMockSMTPServer(0)
	ts.Require().NoError(ts.mockSMTP.Start(), "Failed to start mock SMTP server")

	senderID, err := testutils.CreateSMTPEmailProvider("Self Invite Registration Test Provider",
		"localhost", ts.mockSMTP.GetPort(), "no-reply@example.com")
	ts.Require().NoError(err, "Failed to create the SMTP email provider")
	ts.senderID = senderID
	ts.Require().NoError(testutils.SetFlowNodeProperty(&selfInviteRegistrationFlow, "send_registration_email",
		"senderId", senderID), "Failed to set the email provider on the email node")

	ouID, err := testutils.CreateOrganizationUnit(selfInviteRegTestOU)
	ts.Require().NoError(err, "Failed to create test organization unit")
	ts.ouID = ouID

	selfInviteRegTestUserType.OUID = ts.ouID
	userTypeID, err := testutils.CreateUserType(selfInviteRegTestUserType)
	ts.Require().NoError(err, "Failed to create test user type")
	ts.userTypeID = userTypeID

	selfInviteRegistrationFlow.OUID = ts.ouID
	flowID, err := testutils.CreateFlow(selfInviteRegistrationFlow)
	ts.Require().NoError(err, "Failed to create self invite registration flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)

	isolatedAuthFlow := testutils.IsolatedAuthFlow("self-invite-registration-isolated-auth")
	isolatedAuthFlow.OUID = ts.ouID
	authFlowID, err := testutils.CreateFlow(isolatedAuthFlow)
	ts.Require().NoError(err, "Failed to create isolated auth flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, authFlowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:                      ts.ouID,
		Name:                      "Self Invite Registration Test Application",
		Description:               "Application for testing self invite registration",
		IsRegistrationFlowEnabled: true,
		ClientID:                  "self_invite_reg_test_client",
		ClientSecret:              "self_invite_reg_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{selfInviteRegTestUserType.Handle},
		AuthFlowID:                authFlowID,
		RegistrationFlowID:        flowID,
	})
	ts.Require().NoError(err, "Failed to create test application")
	ts.appID = appID

	exposedFlow := exposedInviteLinkFlow()
	exposedFlow.OUID = ts.ouID
	exposedFlowID, err := testutils.CreateFlow(exposedFlow)
	ts.Require().NoError(err, "Failed to create the flow that returns the invite link")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, exposedFlowID)

	exposedLinkApp, err := testutils.CreateApplication(testutils.Application{
		OUID:                      ts.ouID,
		Name:                      "Self Invite Exposed Link Test Application",
		Description:               "Application whose registration flow returns the invite link",
		IsRegistrationFlowEnabled: true,
		ClientID:                  "self_invite_exposed_link_test_client",
		ClientSecret:              "self_invite_exposed_link_test_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{selfInviteRegTestUserType.Handle},
		AuthFlowID:                authFlowID,
		RegistrationFlowID:        exposedFlowID,
	})
	ts.Require().NoError(err, "Failed to create the application whose flow returns the invite link")
	ts.exposedLinkApp = exposedLinkApp
}

// exposedInviteLinkFlow is the self invite registration flow with a Generate Invite step that sets
// exposeInviteLink and no email step: the flow response carries the link.
func exposedInviteLinkFlow() testutils.Flow {
	flow := testutils.Flow{
		Name:     "Self Invite Exposed Link Test Flow",
		FlowType: "REGISTRATION",
		Handle:   "reg_flow_self_invite_exposed_link_test",
	}
	var nodes []map[string]interface{}
	for _, node := range selfInviteRegistrationFlow.Nodes.([]map[string]interface{}) {
		switch node["id"] {
		case "send_registration_email", "invite_sent":
			continue
		case "invite_generate":
			generate := map[string]interface{}{}
			for key, value := range node {
				generate[key] = value
			}
			generate["properties"] = map[string]interface{}{"exposeInviteLink": true}
			generate["onSuccess"] = "invite_verify"
			node = generate
		}
		nodes = append(nodes, node)
	}
	flow.Nodes = nodes
	return flow
}

func (ts *SelfInviteRegistrationTestSuite) TearDownSuite() {
	if ts.appID != "" {
		_ = testutils.DeleteApplication(ts.appID)
	}
	if ts.exposedLinkApp != "" {
		_ = testutils.DeleteApplication(ts.exposedLinkApp)
	}
	for _, flowID := range ts.config.CreatedFlowIDs {
		_ = testutils.DeleteFlow(flowID)
	}
	if err := testutils.CleanupUsers(ts.config.CreatedUserIDs); err != nil {
		ts.T().Logf("Failed to clean up users: %v", err)
	}
	if ts.userTypeID != "" {
		_ = testutils.DeleteUserType(ts.userTypeID)
	}
	if ts.ouID != "" {
		_ = testutils.DeleteOrganizationUnit(ts.ouID)
	}
	if ts.senderID != "" {
		if err := testutils.DeleteNotificationSender(ts.senderID); err != nil {
			ts.T().Logf("Failed to delete email provider during teardown: %v", err)
		}
	}
	if ts.mockSMTP != nil {
		_ = ts.mockSMTP.Stop()
	}
}

// TestSelfInviteRegistration_PasswordSentWithEmail tests that user details sent along with the email are not
// used for the user details step. Opening the invite link still prompts for them.
func (ts *SelfInviteRegistrationTestSuite) TestSelfInviteRegistration_PasswordSentWithEmail() {
	ts.mockSMTP.ClearEmails()
	emailAddr := common.GenerateUniqueUsername("selfinvite") + "@example.com"
	username := common.GenerateUniqueUsername("selfinvite")

	flowStep, err := common.InitiateRegistrationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err)

	flowStep, err = common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"email": emailAddr, "username": username, "password": "SentWithEmail789!"},
		"action_submit_email", flowStep.ChallengeToken)
	ts.Require().NoError(err)

	ts.requireLinkAsksForDetails(flowStep, emailAddr, username, "SentWithEmail789!")
}

// TestSelfInviteRegistration_PasswordSentWithFirstRequest tests that user details sent with the request that
// starts registration are not used for the user details step.
func (ts *SelfInviteRegistrationTestSuite) TestSelfInviteRegistration_PasswordSentWithFirstRequest() {
	ts.mockSMTP.ClearEmails()
	emailAddr := common.GenerateUniqueUsername("selfinvite") + "@example.com"
	username := common.GenerateUniqueUsername("selfinvite")

	flowStep, err := common.InitiateRegistrationFlow(ts.appID, false,
		map[string]string{"email": emailAddr, "username": username, "password": "SentOnStart789!"},
		"action_submit_email")
	ts.Require().NoError(err)

	ts.requireLinkAsksForDetails(flowStep, emailAddr, username, "SentOnStart789!")
}

// TestSelfInviteRegistration_ExposedInviteLink tests that a Generate Invite step that sets exposeInviteLink returns
// the link in the flow response, and that the link it returns continues the registration.
func (ts *SelfInviteRegistrationTestSuite) TestSelfInviteRegistration_ExposedInviteLink() {
	ts.mockSMTP.ClearEmails()
	emailAddr := common.GenerateUniqueUsername("selfinvite_exposed") + "@example.com"
	username := common.GenerateUniqueUsername("selfinvite_exposed")

	flowStep, err := common.InitiateRegistrationFlow(ts.exposedLinkApp, false,
		map[string]string{"email": emailAddr}, "action_submit_email")
	ts.Require().NoError(err)
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)

	link := flowStep.Data.AdditionalData["inviteLink"]
	ts.Require().NotEmpty(link, "Expected the invite link in the flow response")
	ts.Require().Equal(flowStep.ExecutionID, testutils.ExtractQueryParam(link, "executionId"))
	inviteToken := testutils.ExtractQueryParam(link, "inviteToken")
	ts.Require().NotEmpty(inviteToken, "Expected inviteToken query param in the invite link")
	ts.Empty(ts.mockSMTP.GetEmails(), "No invite is emailed")

	flowStep, err = common.CompleteFlow(flowStep.ExecutionID, map[string]string{"inviteToken": inviteToken}, "", "")
	ts.Require().NoError(err)
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Opening the link stops at the user details prompt")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "username"), "Expected the username to be asked for")

	flowStep, err = common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"username": username, "password": "ExposedLink789!"}, "action_submit_details",
		flowStep.ChallengeToken)
	ts.Require().NoError(err)
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus)

	user, err := testutils.FindUserByAttribute("email", emailAddr)
	ts.Require().NoError(err)
	ts.Require().NotNil(user)
	ts.config.CreatedUserIDs = append(ts.config.CreatedUserIDs, user.ID)
}

// requireLinkAsksForDetails opens the invite link of a registration paused after the email step, and requires
// it to ask for the user details. The user is created with the password entered then, not earlyPassword.
func (ts *SelfInviteRegistrationTestSuite) requireLinkAsksForDetails(flowStep *common.FlowStep, emailAddr,
	username, earlyPassword string) {
	ts.T().Helper()
	newPassword := "ChosenAfterLink789!"
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus)
	ts.Empty(flowStep.Data.AdditionalData["inviteLink"], "Without exposeInviteLink the link is only emailed")

	inviteToken := testutils.ExtractQueryParam(
		common.AwaitEmail(ts.Require(), ts.mockSMTP).ExtractRecoveryLink(), "inviteToken")
	ts.Require().NotEmpty(inviteToken, "Expected inviteToken query param in the invite link")

	// Open the link the way the gate does: the execution ID and the token, nothing else.
	flowStep, err := common.CompleteFlow(flowStep.ExecutionID, map[string]string{"inviteToken": inviteToken}, "", "")
	ts.Require().NoError(err)
	ts.Require().Equal("INCOMPLETE", flowStep.FlowStatus, "Opening the link stops at the user details prompt")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "password"), "Expected the password to be asked for")
	ts.Require().True(common.HasInput(flowStep.Data.Inputs, "username"), "Expected the username to be asked for")

	flowStep, err = common.CompleteFlow(flowStep.ExecutionID,
		map[string]string{"username": username, "password": newPassword}, "action_submit_details",
		flowStep.ChallengeToken)
	ts.Require().NoError(err)
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus)

	user, err := testutils.FindUserByAttribute("email", emailAddr)
	ts.Require().NoError(err)
	ts.Require().NotNil(user)
	ts.config.CreatedUserIDs = append(ts.config.CreatedUserIDs, user.ID)

	ok, err := testutils.AuthenticateWithCredential("username", username, "password", earlyPassword)
	ts.Require().NoError(err)
	ts.False(ok, "The password sent before the link is not set")
	ok, err = testutils.AuthenticateWithCredential("username", username, "password", newPassword)
	ts.Require().NoError(err)
	ts.True(ok, "The password entered after opening the link is set")
}
