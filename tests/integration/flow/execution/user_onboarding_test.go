// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package execution

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// A user onboarding flow is app independent: it is resolved by the default handle configured in
	// the server-config flow section rather than from an application binding.
	onboardingFlowHandle = "user_onboarding_flow_test"

	onboardingDynamicTypeName   = "onboarding-dynamic-person"
	onboardingDynamicFlowHandle = "user_onboarding_dynamic_inputs_test"
	onboardingInviteFlowHandle  = "user_onboarding_invite_test"

	onboardingInviteNoProviderFlowHandle = "user_onboarding_invite_no_provider_test"
	onboardingInviteLinkFlowHandle       = "user_onboarding_invite_link_test"

	errCodeOUNotFound            = "FET-1030"
	errCodeUserTypeNotAllowed    = "FET-1054"
	errCodeUserTypeNotValidForOU = "FET-1058"
	errCodeUserAlreadyExists     = "FET-1007"
)

// onboardingDynamicFlow has no inputs of its own on the details prompt, so every field it shows is a
// schema attribute the provisioning node injects at the placeholder.
var onboardingDynamicFlow = testutils.Flow{
	Name:     "User Onboarding Dynamic Inputs Test Flow",
	FlowType: "USER_ONBOARDING",
	Handle:   onboardingDynamicFlowHandle,
	Nodes: []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "ou_resolver"},
		{
			"id":           "ou_resolver",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "OUResolverExecutor"},
			"properties":   map[string]interface{}{"resolveFrom": "promptAll"},
			"onSuccess":    "user_type_resolver",
			"onIncomplete": "prompt_ou",
		},
		{
			"id":   "prompt_ou",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{
					"inputs": []map[string]interface{}{
						{"ref": "ou_selection_input", "identifier": "ouId", "type": "OU_SELECT", "required": true},
					},
					"action": map[string]interface{}{"ref": "action_ou", "nextNode": "ou_resolver"},
				},
			},
		},
		{
			"id":           "user_type_resolver",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "UserTypeResolver"},
			"properties":   map[string]interface{}{"allowedUserTypes": []string{onboardingDynamicTypeName}},
			"onSuccess":    "provisioning",
			"onIncomplete": "prompt_usertype",
		},
		{
			"id":   "prompt_usertype",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{
					"inputs": []map[string]interface{}{
						{"ref": "usertype_input", "identifier": "userType", "type": "SELECT", "required": true},
					},
					"action": map[string]interface{}{"ref": "action_usertype", "nextNode": "user_type_resolver"},
				},
			},
		},
		{
			"id":           "provisioning",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "ProvisioningExecutor"},
			"onSuccess":    "end",
			"onIncomplete": "prompt_dynamic",
		},
		{
			"id":   "prompt_dynamic",
			"type": "PROMPT",
			"meta": map[string]interface{}{
				"components": []map[string]interface{}{
					{"type": "BLOCK", "id": "block_dynamic_user_inputs", "components": []map[string]interface{}{
						{"type": "DYNAMIC_INPUT_PLACEHOLDER", "id": "dynamic_inputs"},
						{"type": "ACTION", "id": "action_details", "label": "Continue", "variant": "PRIMARY",
							"eventType": "SUBMIT"},
					}},
				},
			},
			"prompts": []map[string]interface{}{
				{
					"inputs": []map[string]interface{}{},
					"action": map[string]interface{}{"ref": "action_details", "nextNode": "provisioning"},
				},
			},
		},
		{"id": "end", "type": "END"},
	},
}

type UserOnboardingTestSuite struct {
	suite.Suite
	config *common.TestSuiteConfig

	rootOUID      string
	childOUID     string
	rootTypeID    string
	childTypeID   string
	dynamicTypeID string
	rootTypeName  string
	childTypeName string
	flowID        string
}

func TestUserOnboardingTestSuite(t *testing.T) {
	suite.Run(t, new(UserOnboardingTestSuite))
}

// onboardingFlowNodes builds the onboarding flow: the OU is chosen first from the full tree, the
// user type is then resolved against that OU, and the user is provisioned into it.
func onboardingFlowNodes(allowedUserTypes []string) []map[string]interface{} {
	return []map[string]interface{}{
		{
			"id":        "start",
			"type":      "START",
			"onSuccess": "ou_resolver",
		},
		{
			"id":   "ou_resolver",
			"type": "TASK_EXECUTION",
			"executor": map[string]interface{}{
				"name": "OUResolverExecutor",
			},
			"properties": map[string]interface{}{
				"resolveFrom": "promptAll",
			},
			"onSuccess":    "user_type_resolver",
			"onIncomplete": "prompt_ou",
		},
		{
			"id":   "prompt_ou",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{
					"inputs": []map[string]interface{}{
						{
							"ref":        "ou_selection_input",
							"identifier": "ouId",
							"type":       "OU_SELECT",
							"required":   true,
						},
					},
					"action": map[string]interface{}{
						"ref":      "action_ou",
						"nextNode": "ou_resolver",
					},
				},
			},
		},
		{
			"id":   "user_type_resolver",
			"type": "TASK_EXECUTION",
			"executor": map[string]interface{}{
				"name": "UserTypeResolver",
			},
			"properties": map[string]interface{}{
				"allowedUserTypes": allowedUserTypes,
			},
			"onSuccess":    "provisioning",
			"onIncomplete": "prompt_usertype",
		},
		{
			"id":   "prompt_usertype",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{
					"inputs": []map[string]interface{}{
						{
							"ref":        "usertype_input",
							"identifier": "userType",
							"type":       "SELECT",
							"required":   true,
						},
					},
					"action": map[string]interface{}{
						"ref":      "action_usertype",
						"nextNode": "user_type_resolver",
					},
				},
			},
		},
		{
			"id":   "provisioning",
			"type": "TASK_EXECUTION",
			"executor": map[string]interface{}{
				"name": "ProvisioningExecutor",
				"inputs": []map[string]interface{}{
					{
						"ref":        "input_username",
						"identifier": "username",
						"type":       "TEXT_INPUT",
						"required":   true,
					},
					{
						"ref":        "input_email",
						"identifier": "email",
						"type":       "TEXT_INPUT",
						"required":   true,
					},
					{
						"ref":          "input_department",
						"identifier":   "department",
						"type":         "TEXT_INPUT",
						"required":     false,
						"defaultValue": "Computer Science",
					},
					{
						"ref":          "input_faculty",
						"identifier":   "faculty",
						"type":         "TEXT_INPUT",
						"required":     false,
						"defaultValue": "Engineering",
						"constant":     true,
					},
				},
			},
			"onSuccess":    "end",
			"onIncomplete": "prompt_user_details",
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
							"ref":        "input_email",
							"identifier": "email",
							"type":       "TEXT_INPUT",
							"required":   true,
						},
					},
					"action": map[string]interface{}{
						"ref":      "action_details",
						"nextNode": "provisioning",
					},
				},
			},
		},
		{
			"id":   "end",
			"type": "END",
		},
	}
}

func onboardingUserTypeSchema(handle, ouID string) testutils.UserType {
	return testutils.UserType{
		Handle:      handle,
		DisplayName: "Onboarding " + handle,
		OUID:        ouID,
		Schema: map[string]interface{}{
			"username": map[string]interface{}{
				"type": "string",
			},
			"email": map[string]interface{}{
				"type": "string",
			},
			"department": map[string]interface{}{
				"type": "string",
			},
			"faculty": map[string]interface{}{
				"type": "string",
			},
		},
	}
}

func (ts *UserOnboardingTestSuite) SetupSuite() {
	ts.config = &common.TestSuiteConfig{}

	rootOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:      "onboarding_root_test_ou",
		Name:        "Onboarding Root Test OU",
		Description: "Root organization unit for user onboarding testing",
		Parent:      nil,
	})
	ts.Require().NoError(err, "Failed to create root organization unit")
	ts.rootOUID = rootOUID

	childOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:      "onboarding_child_test_ou",
		Name:        "Onboarding Child Test OU",
		Description: "Child organization unit for user onboarding testing",
		Parent:      &rootOUID,
	})
	ts.Require().NoError(err, "Failed to create child organization unit")
	ts.childOUID = childOUID

	// One user type per OU, so which types are offered depends on the OU that was picked.
	ts.rootTypeName = "onboarding-root-person"
	ts.childTypeName = "onboarding-child-person"

	ts.rootTypeID, err = testutils.CreateUserType(onboardingUserTypeSchema(ts.rootTypeName, rootOUID))
	ts.Require().NoError(err, "Failed to create root user type")

	ts.childTypeID, err = testutils.CreateUserType(onboardingUserTypeSchema(ts.childTypeName, childOUID))
	ts.Require().NoError(err, "Failed to create child user type")

	ts.flowID, err = testutils.CreateFlow(testutils.Flow{
		Name:     "User Onboarding Test Flow",
		FlowType: "USER_ONBOARDING",
		Handle:   onboardingFlowHandle,
		Nodes:    onboardingFlowNodes([]string{ts.rootTypeName, ts.childTypeName}),
	})
	ts.Require().NoError(err, "Failed to create user onboarding flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, ts.flowID)

	ts.dynamicTypeID, err = testutils.CreateUserType(testutils.UserType{
		Handle:      onboardingDynamicTypeName,
		DisplayName: "Onboarding dynamic person",
		OUID:        rootOUID,
		Schema: map[string]interface{}{
			"username":    map[string]interface{}{"type": "string", "required": true},
			"email":       map[string]interface{}{"type": "string", "required": true},
			"given_name":  map[string]interface{}{"type": "string", "required": true},
			"family_name": map[string]interface{}{"type": "string", "required": true},
		},
	})
	ts.Require().NoError(err, "Failed to create dynamic inputs user type")

	dynamicFlowID, err := testutils.CreateFlow(onboardingDynamicFlow)
	ts.Require().NoError(err, "Failed to create dynamic inputs onboarding flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, dynamicFlowID)

	// The onboarding flow is reached by its default handle, so the flow section has to name it.
	ts.setOnboardingDefaultHandle(onboardingFlowHandle)
}

func (ts *UserOnboardingTestSuite) TearDownSuite() {
	for _, userID := range ts.config.CreatedUserIDs {
		if err := testutils.DeleteUser(userID); err != nil {
			ts.T().Logf("Failed to delete onboarded user during teardown: %v", err)
		}
	}
	for _, flowID := range ts.config.CreatedFlowIDs {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete test flow during teardown: %v", err)
		}
	}
	for _, typeID := range []string{ts.dynamicTypeID, ts.childTypeID, ts.rootTypeID} {
		if typeID == "" {
			continue
		}
		if err := testutils.DeleteUserType(typeID); err != nil {
			ts.T().Logf("Failed to delete test user type during teardown: %v", err)
		}
	}
	for _, ouID := range []string{ts.childOUID, ts.rootOUID} {
		if ouID == "" {
			continue
		}
		if err := testutils.DeleteOrganizationUnit(ouID); err != nil {
			ts.T().Logf("Failed to delete test organization unit during teardown: %v", err)
		}
	}
}

// setOnboardingDefaultHandle names the onboarding flow in the writable flow section, keeping every
// sibling key the section already carried, and registers the restore.
//
// The restore is registered on the suite's test cleanup rather than in TearDownSuite because
// testify skips teardown entirely when SetupSuite fails, which would leave the handle pointing at a
// flow this suite deletes.
func (ts *UserOnboardingTestSuite) setOnboardingDefaultHandle(handle string) {
	ts.T().Helper()

	original, err := testutils.MergeWritableServerConfig(flowConfigSection, map[string]interface{}{
		"userOnboardingFlow": map[string]interface{}{"defaultHandle": handle},
	})
	ts.Require().NoError(err, "Failed to update flow server config")
	ts.T().Cleanup(func() {
		if err := testutils.PutWritableServerConfig(flowConfigSection, original); err != nil {
			ts.T().Errorf("cleanup: failed to restore flow server config: %v", err)
		}
	})
}

// initiateOnboarding starts a user onboarding flow as the admin. It carries no application id, which is
// what distinguishes an app-independent system flow from every other flow type. The flow endpoint is
// public, so the admin token is attached here rather than by the test client.
func (ts *UserOnboardingTestSuite) initiateOnboarding(inputs map[string]string) *common.FlowStep {
	ts.T().Helper()

	token, err := testutils.GetAccessToken()
	ts.Require().NoError(err, "Failed to obtain admin access token")

	reqBody := map[string]interface{}{"flowType": "USER_ONBOARDING"}
	if len(inputs) > 0 {
		reqBody["inputs"] = inputs
	}

	payload, err := json.Marshal(reqBody)
	ts.Require().NoError(err)

	req, err := http.NewRequest(http.MethodPost, testServerURL+"/flow/execute", bytes.NewReader(payload))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err, "Failed to send onboarding flow request")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, resp.StatusCode,
		"Onboarding initiation should succeed: %s", string(body))

	var step common.FlowStep
	ts.Require().NoError(json.Unmarshal(body, &step))
	return &step
}

// findOnboardedUser locates a provisioned user so the OU and type it landed in can be asserted,
// and tracks it for cleanup.
func (ts *UserOnboardingTestSuite) findOnboardedUser(username string) *testutils.User {
	ts.T().Helper()

	user, err := testutils.FindUserByAttribute("username", username)
	ts.Require().NoError(err, "Failed to look up the onboarded user")
	ts.Require().NotNil(user, "The onboarding flow should have created a user")

	if user.ID != "" {
		ts.config.CreatedUserIDs = append(ts.config.CreatedUserIDs, user.ID)
	}
	return user
}

// An onboarding flow with the promptAll strategy asks for the OU before anything else, and the
// selected OU then decides which user types are on offer. Picking the root OU leaves only the type
// attached to it, so the type is auto-selected and the flow goes straight to the user details.
func (ts *UserOnboardingTestSuite) TestOnboarding_RootOUAutoSelectsItsOnlyUserType() {
	step := ts.initiateOnboarding(nil)
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "Onboarding should pause to select an OU")
	ts.Require().True(common.HasInput(step.Data.Inputs, "ouId"),
		"The promptAll strategy must request an OU selection")

	step, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"ouId": ts.rootOUID}, "action_ou", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OU selection")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The flow should continue after the OU is chosen")
	ts.False(common.HasInput(step.Data.Inputs, "userType"),
		"A single valid user type should be auto-selected rather than prompted")
	ts.True(common.HasInput(step.Data.Inputs, "username"),
		"The flow should move on to collecting user details")

	username := common.GenerateUniqueUsername("onboard_root")
	completed, err := common.CompleteFlow(step.ExecutionID, map[string]string{
		"username": username,
		"email":    username + "@onboarding.test",
	}, "action_details", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit user details")
	ts.Require().Equal("COMPLETE", completed.FlowStatus, "Onboarding should provision the user")

	user := ts.findOnboardedUser(username)
	ts.Equal(ts.rootOUID, user.OUID, "The user must be provisioned into the selected OU")
	ts.Equal(ts.rootTypeName, user.Type, "The user must carry the resolved user type")
}

// Picking the child OU leaves both user types valid — the one attached to the child and the one
// attached to its ancestor — so the flow has to ask which to use.
func (ts *UserOnboardingTestSuite) TestOnboarding_ChildOUPromptsForUserType() {
	step := ts.initiateOnboarding(nil)
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "Onboarding should pause to select an OU")

	step, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"ouId": ts.childOUID}, "action_ou", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OU selection")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The flow should pause to select a user type")
	ts.Require().True(common.HasInput(step.Data.Inputs, "userType"),
		"Two valid user types must be offered for selection")

	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"userType": ts.childTypeName}, "action_usertype", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the user type selection")
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The flow should move on to user details")

	username := common.GenerateUniqueUsername("onboard_child")
	completed, err := common.CompleteFlow(step.ExecutionID, map[string]string{
		"username": username,
		"email":    username + "@onboarding.test",
	}, "action_details", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit user details")
	ts.Require().Equal("COMPLETE", completed.FlowStatus, "Onboarding should provision the user")

	user := ts.findOnboardedUser(username)
	ts.Equal(ts.childOUID, user.OUID, "The user must be provisioned into the selected OU")
	ts.Equal(ts.childTypeName, user.Type, "The selected user type must be the one applied")
}

// An OU id that does not exist is refused and the selection is asked for again, so a bad id cannot
// carry the flow into provisioning.
func (ts *UserOnboardingTestSuite) TestOnboarding_UnknownOURejected() {
	step := ts.initiateOnboarding(nil)
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "Onboarding should pause to select an OU")

	rejected, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"ouId": "019ff000-0000-7000-8000-000000000000"}, "action_ou", step.ChallengeToken)
	ts.Require().NoError(err, "An unknown OU should still return a flow step")
	ts.Require().NotNil(rejected.Error, "An unknown OU must be reported as an error")
	ts.Equal(errCodeOUNotFound, rejected.Error.Code, "An unknown OU must be refused as not found")
	ts.True(common.HasInput(rejected.Data.Inputs, "ouId"),
		"The OU selection must be requested again after a bad id")
}

// A user type outside the node's allowed list is refused even when it exists, because the node
// property is the narrower of the two constraints.
func (ts *UserOnboardingTestSuite) TestOnboarding_UserTypeOutsideAllowedListRejected() {
	step := ts.initiateOnboarding(nil)
	step, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"ouId": ts.childOUID}, "action_ou", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OU selection")
	ts.Require().True(common.HasInput(step.Data.Inputs, "userType"),
		"Two valid user types must be offered for selection")

	rejected, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"userType": "not-an-allowed-type"}, "action_usertype", step.ChallengeToken)
	ts.Require().NoError(err, "A disallowed user type should still return a flow step")
	ts.Require().NotNil(rejected.Error, "A disallowed user type must be reported as an error")
	ts.Equal(errCodeUserTypeNotAllowed, rejected.Error.Code,
		"A user type outside the node's allowed list must be refused")
}

// A user type whose OU is not an ancestor of the selected OU is refused. Supplying both values at
// initiation is what makes this reachable: the interactive path never offers the pairing, because
// the type is filtered out of the prompt before the user can pick it.
func (ts *UserOnboardingTestSuite) TestOnboarding_UserTypeNotValidForSelectedOURejected() {
	step := ts.initiateOnboarding(map[string]string{
		"ouId":     ts.rootOUID,
		"userType": ts.childTypeName,
	})
	ts.Require().NotNil(step.Error, "A user type invalid for the selected OU must be reported")
	ts.Equal(errCodeUserTypeNotValidForOU, step.Error.Code,
		"A user type attached below the selected OU must be refused for it")
}

// An onboarding flow has no sign-in boundary: its existence check finds a user who lives in another OU, so
// onboarding that user's username and email into the child OU is refused and asked for again, and no second
// user is created.
func (ts *UserOnboardingTestSuite) TestOnboarding_ExistingUserInAnotherOUIsFound() {
	username := common.GenerateUniqueUsername("onboard_existing")
	email := username + "@onboarding.test"
	// The flow fills in the department and faculty, and the existence check matches on them too.
	attributes, err := json.Marshal(map[string]string{
		"username": username, "email": email, "department": "Computer Science", "faculty": "Engineering",
	})
	ts.Require().NoError(err)
	userID, err := testutils.CreateUser(testutils.User{Type: ts.rootTypeName, OUID: ts.rootOUID, Attributes: attributes})
	ts.Require().NoError(err, "Failed to create the existing user in the root OU")
	ts.config.CreatedUserIDs = append(ts.config.CreatedUserIDs, userID)

	step := ts.initiateOnboarding(nil)
	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"ouId": ts.childOUID}, "action_ou", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OU selection")
	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"userType": ts.childTypeName}, "action_usertype", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the user type selection")
	ts.Require().True(common.HasInput(step.Data.Inputs, "username"), "The flow should ask for the user details")

	refused, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": username, "email": email}, "action_details", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit user details")

	ts.Equal("INCOMPLETE", refused.FlowStatus, "The details are asked for again")
	ts.Require().NotNil(refused.Error, "The existing user in the root OU must be found: %+v", refused)
	ts.Equal(errCodeUserAlreadyExists, refused.Error.Code)
	ts.True(common.HasInput(refused.Data.Inputs, "username"), "The details are asked for again")
	ts.Equal([]string{userID}, ts.usersNamed(username), "No second user is created")
}

// usersNamed returns the IDs of the users with the given username.
func (ts *UserOnboardingTestSuite) usersNamed(username string) []string {
	ts.T().Helper()
	req, err := http.NewRequest(http.MethodGet,
		testServerURL+"/users?filter="+url.QueryEscape(`username eq "`+username+`"`), nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	ts.Require().Equal(http.StatusOK, resp.StatusCode)
	var list testutils.UserListResponse
	ts.Require().NoError(json.NewDecoder(resp.Body).Decode(&list))
	ids := make([]string, 0, len(list.Users))
	for _, user := range list.Users {
		ids = append(ids, user.ID)
	}
	return ids
}

// userAttribute reads one attribute of a provisioned user.
func (ts *UserOnboardingTestSuite) userAttribute(user *testutils.User, name string) string {
	ts.T().Helper()

	var attributes map[string]interface{}
	ts.Require().NoError(json.Unmarshal(user.Attributes, &attributes), "Failed to read the user attributes")
	value, _ := attributes[name].(string)
	return value
}

// The provisioning node carries a default for the department and a constant for the faculty, so the
// flow asks for neither and the new user still ends up with both.
func (ts *UserOnboardingTestSuite) TestOnboarding_DefaultAndConstantAreAppliedWithoutPrompting() {
	step := ts.initiateOnboarding(nil)
	step, err := common.CompleteFlow(step.ExecutionID,
		map[string]string{"ouId": ts.rootOUID}, "action_ou", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the OU selection")
	ts.Require().True(common.HasInput(step.Data.Inputs, "username"),
		"The flow should move on to collecting user details")
	ts.False(common.HasInput(step.Data.Inputs, "department"), "A default must not be prompted for")
	ts.False(common.HasInput(step.Data.Inputs, "faculty"), "A constant must not be prompted for")

	username := common.GenerateUniqueUsername("onboard_defaults")
	completed, err := common.CompleteFlow(step.ExecutionID, map[string]string{
		"username": username,
		"email":    username + "@onboarding.test",
	}, "action_details", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit user details")
	ts.Require().Equal("COMPLETE", completed.FlowStatus, "Onboarding should provision the user")

	user := ts.findOnboardedUser(username)
	ts.Equal("Computer Science", ts.userAttribute(user, "department"), "The default must be applied")
	ts.Equal("Engineering", ts.userAttribute(user, "faculty"), "The constant must be applied")
}

// A department sent when starting onboarding wins over a default. A faculty sent with it never beats the constant.
func (ts *UserOnboardingTestSuite) TestOnboarding_SuppliedValueBeatsDefaultButNotConstant() {
	step := ts.initiateOnboarding(map[string]string{
		"ouId": ts.rootOUID, "department": "Mathematics", "faculty": "Arts"})
	ts.Require().True(common.HasInput(step.Data.Inputs, "username"),
		"The flow should move on to collecting user details")

	username := common.GenerateUniqueUsername("onboard_supplied")
	completed, err := common.CompleteFlow(step.ExecutionID, map[string]string{
		"username": username,
		"email":    username + "@onboarding.test",
	}, "action_details", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit user details")
	ts.Require().Equal("COMPLETE", completed.FlowStatus, "Onboarding should provision the user")

	user := ts.findOnboardedUser(username)
	ts.Equal("Mathematics", ts.userAttribute(user, "department"), "The supplied value must beat the default")
	ts.Equal("Engineering", ts.userAttribute(user, "faculty"), "The constant must beat the supplied value")
}

// constantUserTypeFlowNodes builds the onboarding flow without the user type prompt, with provisioning
// holding the user type constant.
func constantUserTypeFlowNodes(allowedUserTypes []string, constantUserType string) []map[string]interface{} {
	nodes := make([]map[string]interface{}, 0)
	for _, node := range onboardingFlowNodes(allowedUserTypes) {
		switch node["id"] {
		case "prompt_usertype":
			continue
		case "user_type_resolver":
			delete(node, "onIncomplete")
		case "provisioning":
			executor := node["executor"].(map[string]interface{})
			executor["inputs"] = append(executor["inputs"].([]map[string]interface{}), map[string]interface{}{
				"identifier":   "userType",
				"type":         "TEXT_INPUT",
				"required":     false,
				"defaultValue": constantUserType,
				"constant":     true,
			})
		}
		nodes = append(nodes, node)
	}
	return nodes
}

// The resolver runs before provisioning and would refuse a user type not valid for the root OU.
func (ts *UserOnboardingTestSuite) TestOnboarding_SubmittedConstantNeverReachesAnEarlierNode() {
	handle := "user_onboarding_constant_test"
	flowID, err := testutils.CreateFlow(testutils.Flow{
		Name:     "User Onboarding Constant Test Flow",
		FlowType: "USER_ONBOARDING",
		Handle:   handle,
		Nodes:    constantUserTypeFlowNodes([]string{ts.rootTypeName, ts.childTypeName}, ts.rootTypeName),
	})
	ts.Require().NoError(err, "Failed to create the constant user type flow")
	ts.config.CreatedFlowIDs = append(ts.config.CreatedFlowIDs, flowID)
	ts.setOnboardingDefaultHandle(handle)

	step := ts.initiateOnboarding(map[string]string{
		"ouId":     ts.rootOUID,
		"userType": ts.childTypeName,
	})
	ts.Require().Nil(step.Error, "The submitted user type must not reach the user type resolver")
	ts.Require().True(common.HasInput(step.Data.Inputs, "username"),
		"The flow should move on to collecting user details")

	username := common.GenerateUniqueUsername("onboard_constant")
	completed, err := common.CompleteFlow(step.ExecutionID, map[string]string{
		"username": username,
		"email":    username + "@onboarding.test",
	}, "action_details", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit user details")
	ts.Require().Equal("COMPLETE", completed.FlowStatus, "Onboarding should provision the user")

	user := ts.findOnboardedUser(username)
	ts.Equal(ts.rootTypeName, user.Type, "The user type must come from the resolver, not the submission")
}

func (ts *UserOnboardingTestSuite) TestOnboarding_InviteGoesToTheEnteredEmail() {
	smtp := testutils.NewMockSMTPServer(0)
	ts.Require().NoError(smtp.Start(), "Failed to start mock SMTP server")
	defer func() {
		_ = smtp.Stop()
	}()
	senderID, err := testutils.CreateSMTPEmailProvider("Onboarding Invite Test Provider",
		"localhost", smtp.GetPort(), "noreply@thunderid.test")
	ts.Require().NoError(err, "Failed to create the SMTP email provider")
	defer func() {
		if err := testutils.DeleteNotificationSender(senderID); err != nil {
			ts.T().Logf("Failed to delete the email provider: %v", err)
		}
	}()

	flowID, err := testutils.CreateFlow(onboardingInviteFlow(onboardingInviteFlowHandle, senderID))
	ts.Require().NoError(err, "Failed to create the onboarding invite flow")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the onboarding invite flow: %v", err)
		}
	}()
	ts.setOnboardingDefaultHandle(onboardingInviteFlowHandle)

	step := ts.initiateOnboarding(nil)
	ts.Require().True(common.HasInput(step.Data.Inputs, "email"), "The invitee's email should be requested")
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"email": "invitee@onboarding.test"},
		"action_email", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the invitee's email")
	ts.NotEmpty(step.Data.AdditionalData["inviteLink"], "The onboarding admin gets the invite link")

	email := common.AwaitEmail(ts.Require(), smtp)
	ts.Equal([]string{"invitee@onboarding.test"}, email.To, "The invite goes to the entered email")
	link := email.ExtractRecoveryLink()
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.Require().NotEmpty(invitationID, "The invite link names the invitation")
	ts.T().Cleanup(func() { ts.revokeInvitation(invitationID) })

	opened, err := common.OpenInvitation(invitationID, testutils.ExtractQueryParam(link, "inviteToken"))
	ts.Require().NoError(err)
	ts.Require().NotNil(opened.Step, "The invitee opens the link: %+v", opened.Error)
	ts.Nil(opened.Step.Error, "The link's token is accepted: %+v", opened.Step.Error)
	ts.NotEqual(step.ExecutionID, opened.Step.ExecutionID, "The invitee gets an execution of their own")

	smtp.ClearEmails()
	common.BackdateInvitationSend(ts.Require(), invitationID)
	req, err := http.NewRequest(http.MethodPost,
		testutils.TestServerURL+"/users/invitations/"+invitationID+"/resend", nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, "resend: %s", raw)
	var resent struct {
		InviteLink string `json:"inviteLink"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &resent))
	ts.Empty(resent.InviteLink, "A resend that emails the link does not return it")
	newLink := common.AwaitEmail(ts.Require(), smtp).ExtractRecoveryLink()
	ts.Equal(invitationID, testutils.ExtractQueryParam(newLink, "invitationId"), "The resend names the same invitation")
	ts.NotEqual(testutils.ExtractQueryParam(link, "inviteToken"), testutils.ExtractQueryParam(newLink, "inviteToken"),
		"A new link is emailed")
	stale, err := common.OpenInvitation(invitationID, testutils.ExtractQueryParam(link, "inviteToken"))
	ts.Require().NoError(err)
	ts.Nil(stale.Step, "The link sent before no longer opens")
	ts.Require().NotNil(stale.Error)
	ts.Equal("INV-1007", stale.Error.Code)

	again := ts.initiateOnboarding(nil)
	again, err = common.CompleteFlow(again.ExecutionID, map[string]string{"email": "invitee@onboarding.test"},
		"action_email", again.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the invitee's email again")
	ts.Require().NotNil(again.Error, "A second invite to a pending contact is refused: %+v", again)
	ts.Equal("FET-1145", again.Error.Code)
}

// revokeInvitation withdraws an invitation the test sent, so a later run can invite the same contact.
func (ts *UserOnboardingTestSuite) revokeInvitation(invitationID string) {
	req, err := http.NewRequest(http.MethodPost,
		testutils.TestServerURL+"/users/invitations/"+invitationID+"/revoke", nil)
	if err != nil {
		ts.T().Logf("Failed to build the revoke request: %v", err)
		return
	}
	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		ts.T().Logf("Failed to revoke the invitation: %v", err)
		return
	}
	defer resp.Body.Close()
}

func (ts *UserOnboardingTestSuite) TestOnboarding_UndeliveredInviteKeepsTheLink() {
	flowID, err := testutils.CreateFlow(onboardingInviteFlow(onboardingInviteNoProviderFlowHandle, ""))
	ts.Require().NoError(err, "Failed to create the onboarding invite flow without a provider")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the onboarding invite flow without a provider: %v", err)
		}
	}()
	ts.setOnboardingDefaultHandle(onboardingInviteNoProviderFlowHandle)

	step := ts.initiateOnboarding(nil)
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"email": "undelivered@onboarding.test"},
		"action_email", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the invitee's email")
	link := step.Data.AdditionalData["inviteLink"]
	ts.NotEmpty(link, "The onboarding admin gets the invite link to share")
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.T().Cleanup(func() { ts.revokeInvitation(invitationID) })

	common.BackdateInvitationSend(ts.Require(), invitationID)
	req, err := http.NewRequest(http.MethodPost,
		testutils.TestServerURL+"/users/invitations/"+invitationID+"/resend", nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, "A resend that cannot email the link still succeeds: %s", raw)
	var resent struct {
		Invitation struct {
			ResendCount int `json:"resendCount"`
		} `json:"invitation"`
		InviteLink string `json:"inviteLink"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &resent))
	ts.Equal(1, resent.Invitation.ResendCount)
	ts.Equal(invitationID, testutils.ExtractQueryParam(resent.InviteLink, "invitationId"))
	ts.NotEqual(link, resent.InviteLink, "The admin gets the new link the resend could not email")
}

// A flow that shares the link by hand has a Handoff with no onResend: a resend renews the invitation and returns
// the same link, which still opens.
func (ts *UserOnboardingTestSuite) TestOnboarding_SharedLinkResendReturnsTheLink() {
	flowID, err := testutils.CreateFlow(onboardingInviteLinkFlow(onboardingInviteLinkFlowHandle))
	ts.Require().NoError(err, "Failed to create the onboarding flow that shares the link")
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			ts.T().Logf("Failed to delete the onboarding flow that shares the link: %v", err)
		}
	}()
	ts.setOnboardingDefaultHandle(onboardingInviteLinkFlowHandle)

	step := ts.initiateOnboarding(nil)
	step, err = common.CompleteFlow(step.ExecutionID, map[string]string{"email": "shared@onboarding.test"},
		"action_email", step.ChallengeToken)
	ts.Require().NoError(err, "Failed to submit the invitee's email")
	ts.Equal("COMPLETE", step.FlowStatus, "The handoff after the link screen ends the admin's run: %+v", step)
	link := step.Data.AdditionalData["inviteLink"]
	ts.Require().NotEmpty(link, "The onboarding admin gets the link to share")
	invitationID := testutils.ExtractQueryParam(link, "invitationId")
	ts.Require().NotEmpty(invitationID, "The link names the invitation")
	ts.T().Cleanup(func() { ts.revokeInvitation(invitationID) })

	common.BackdateInvitationSend(ts.Require(), invitationID)
	req, err := http.NewRequest(http.MethodPost,
		testutils.TestServerURL+"/users/invitations/"+invitationID+"/resend", nil)
	ts.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, resp.StatusCode, "resend: %s", raw)
	var resent struct {
		Invitation struct {
			ResendCount int `json:"resendCount"`
		} `json:"invitation"`
		InviteLink string `json:"inviteLink"`
	}
	ts.Require().NoError(json.Unmarshal(raw, &resent))
	ts.Equal(1, resent.Invitation.ResendCount)
	ts.Equal(link, resent.InviteLink, "A resend of a shared link returns the same link")

	opened, err := common.OpenInvitation(invitationID, testutils.ExtractQueryParam(link, "inviteToken"))
	ts.Require().NoError(err)
	ts.Require().NotNil(opened.Step, "The invitee opens the link: %+v", opened.Error)
	ts.Nil(opened.Step.Error, "The link's token is accepted after the resend: %+v", opened.Step.Error)
}

// onboardingInviteLinkFlow is onboardingInviteFlow with the link shown to the admin instead of emailed, and a Handoff
// with no onResend.
func onboardingInviteLinkFlow(handle string) testutils.Flow {
	flow := onboardingInviteFlow(handle, "")
	flow.Name = "User Onboarding Invite Link Test Flow"
	all := flow.Nodes.([]map[string]interface{})
	nodes := make([]map[string]interface{}, 0, len(all))
	for _, node := range all {
		switch node["id"] {
		case "send_invite_email", "invite_unavailable":
			continue
		case "invite_generate":
			node["onSuccess"] = "invite_sent"
		case "invite_handoff":
			delete(node, "onResend")
		}
		nodes = append(nodes, node)
	}
	flow.Nodes = nodes
	return flow
}

// onboardingInviteFlow asks for the invitee's email and emails them an invite. An empty senderID leaves the email
// step without a provider.
func onboardingInviteFlow(handle, senderID string) testutils.Flow {
	emailProperties := map[string]interface{}{"emailTemplate": "user-invite"}
	if senderID != "" {
		emailProperties["senderId"] = senderID
	}

	return testutils.Flow{
		Name:     "User Onboarding Invite Test Flow",
		FlowType: "USER_ONBOARDING",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_email"},
			{
				"id":   "prompt_email",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_email", "identifier": "email", "type": "EMAIL_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_email", "nextNode": "invite_generate"},
					},
				},
			},
			{
				"id":        "invite_generate",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "InviteExecutor", "mode": "generate"},
				"onSuccess": "send_invite_email",
				"onFailure": "prompt_email",
			},
			{
				"id":         "send_invite_email",
				"type":       "TASK_EXECUTION",
				"properties": emailProperties,
				"executor": map[string]interface{}{
					"name": "EmailExecutor",
					"mode": "send",
					"inputs": []map[string]interface{}{
						{"ref": "input_email", "identifier": "email", "type": "EMAIL_INPUT", "required": true},
					},
				},
				"onSuccess": "invite_sent",
				"onFailure": "invite_unavailable",
			},
			// Shows the link the email could not carry.
			{"id": "invite_unavailable", "type": "PROMPT", "next": "invite_handoff"},
			{"id": "invite_sent", "type": "PROMPT", "next": "invite_handoff"},
			// The handoff after the screen makes the link work and ends the run; a resend makes a new link and sends it.
			{
				"id":       "invite_handoff",
				"type":     "TASK_EXECUTION",
				"executor": map[string]interface{}{"name": "HandoffExecutor"},
				"onResume": "invite_verify",
				"onResend": "invite_generate",
			},
			{
				"id":   "invite_verify",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "InviteExecutor",
					"mode": "verify",
					"inputs": []map[string]interface{}{
						{"ref": "input_invite_token", "identifier": "inviteToken", "type": "HIDDEN", "required": true},
					},
				},
				"onSuccess": "user_type_resolver",
			},
			{
				"id":        "user_type_resolver",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "UserTypeResolver"},
				"onSuccess": "provisioning",
			},
			{
				"id":        "provisioning",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "ProvisioningExecutor"},
				"onSuccess": "invite_accept",
			},
			{
				"id":        "invite_accept",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "InviteExecutor", "mode": "accept"},
				"onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	}
}

// The attributes the provisioning node asks for come from the user type schema, so they must reach
// the onboarding form in a stable order rather than the order the schema happens to be read in.
func (ts *UserOnboardingTestSuite) TestOnboarding_DynamicInputsOrderedByAttribute() {
	ts.setOnboardingDefaultHandle(onboardingDynamicFlowHandle)

	expected := []string{"email", "family_name", "given_name", "username"}

	// The order used to be random, so repeat to make a lucky pass unlikely.
	for i := 0; i < 6; i++ {
		step := ts.initiateOnboarding(nil)
		ts.Require().Equal("INCOMPLETE", step.FlowStatus, "Onboarding should pause to select an OU")

		step, err := common.CompleteFlow(step.ExecutionID,
			map[string]string{"ouId": ts.rootOUID}, "action_ou", step.ChallengeToken)
		ts.Require().NoError(err, "Failed to submit the OU selection")
		ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The flow should ask for the schema attributes")

		identifiers := make([]string, 0, len(step.Data.Inputs))
		for _, input := range step.Data.Inputs {
			identifiers = append(identifiers, input.Identifier)
		}
		ts.Require().Equal(expected, identifiers, "Dynamic inputs should be ordered by attribute name")
	}
}
