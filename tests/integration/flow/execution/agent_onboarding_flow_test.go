// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package execution

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// The shipped agent onboarding flow. Executing it by handle keeps the test independent of the
// seeded flow id, which is a bootstrap detail.
const agentOnboardingFlowHandle = "default-agent-onboarding-flow"

// The inputs the shipped flow collects. All of them are attributes the default agent type
// declares, including the required, unique name.
const (
	agentNameInput          = "name"
	agentModelProviderInput = "modelProvider"
	agentOwnerInput         = "owner"
	agentDelegatedInput     = "delegated"
	agentRedirectURIsInput  = "redirectUris"
	agentAuthFlowIDInput    = "authFlowId"
	agentUserTypesInput     = "allowedUserTypes"
)

// The handle of the authentication flow the bootstrap seeds, which a delegated agent signs users in
// through.
const seededAuthFlowHandle = "default-flow"

// The user type the bootstrap seeds, whose schema requires a unique username and email.
const seededUserTypeName = "person"

// The keys the provisioning node publishes the generated credentials under.
const (
	agentIDData           = "agentId"
	agentClientIDData     = "clientId"
	agentClientSecretData = "clientSecret"
)

// The submit actions of the shipped flow's prompts. A prompt node advances only once an action is
// selected, so a step that supplies inputs alone re-renders the same screen.
const (
	agentOwnerAction   = "action_agent_owner"
	agentDetailsAction = "action_agent_details"
	agentTypeAction    = "action_agent_type"
)

// The agent type step only appears when more than one agent type is available. The tests that are not
// about the type answer it with the bootstrap agent type, whose schema they rely on.
const (
	agentTypeInput     = "agentType"
	bootstrapAgentType = "default"
)

// Every agent a test provisions needs a field of its own: the suite deletes them all in teardown,
// and a shared field would leave the agents it was overwritten with behind on the server.
type AgentOnboardingFlowTestSuite struct {
	suite.Suite
	flowID string
	// delegationFlowID is a copy of the shipped flow whose agent details prompt asks for the delegation inputs.
	delegationFlowID string
	createdAgent     string
	bareAgent        string
	takenNameAgent   string
	secondAgent      string
	ownedAgent       string
	delegatedAgent   string
	ownerCheckAgent  string
	ownerUserID      string
	authFlowID       string
	multiURIAgent    string
}

func TestAgentOnboardingFlowTestSuite(t *testing.T) {
	suite.Run(t, new(AgentOnboardingFlowTestSuite))
}

func (ts *AgentOnboardingFlowTestSuite) SetupSuite() {
	flowID, err := testutils.GetFlowIDByHandle(agentOnboardingFlowHandle, administrationFlowType)
	ts.Require().NoError(err, "Failed to resolve the shipped agent onboarding flow")
	ts.Require().NotEmpty(flowID, "The shipped agent onboarding flow must be present")
	ts.flowID = flowID

	authFlowID, err := testutils.GetFlowIDByHandle(seededAuthFlowHandle, "AUTHENTICATION")
	ts.Require().NoError(err, "Failed to resolve the seeded authentication flow")
	ts.Require().NotEmpty(authFlowID, "The seeded authentication flow must be present")
	ts.authFlowID = authFlowID

	delegationFlowID, err := copyFlowAskingForDelegation(flowID)
	ts.Require().NoError(err, "Failed to create the agent onboarding flow that asks for delegation")
	ts.delegationFlowID = delegationFlowID
}

// delegationInputs are the inputs a flow carrying the delegation widget asks for on the agent details prompt.
var delegationInputs = []string{agentDelegatedInput, agentRedirectURIsInput, agentAuthFlowIDInput, agentUserTypesInput}

// copyFlowAskingForDelegation copies the shipped agent onboarding flow with the delegation inputs added to its
// agent details prompt, and returns the copy's ID.
func copyFlowAskingForDelegation(shippedID string) (string, error) {
	flow, err := testutils.GetFlow(shippedID)
	if err != nil {
		return "", err
	}
	err = testutils.ModifyFlowNode(&flow, "prompt_agent_details", func(node map[string]interface{}) {
		prompts, _ := node["prompts"].([]interface{})
		prompt, _ := prompts[0].(map[string]interface{})
		inputs, _ := prompt["inputs"].([]interface{})
		meta, _ := node["meta"].(map[string]interface{})
		components, _ := meta["components"].([]interface{})
		for _, c := range components {
			block, _ := c.(map[string]interface{})
			if block["id"] != "block_agent_details" {
				continue
			}
			blockComponents, _ := block["components"].([]interface{})
			action := blockComponents[len(blockComponents)-1]
			blockComponents = blockComponents[:len(blockComponents)-1]
			for _, identifier := range delegationInputs {
				ref := "input_agent_" + identifier
				blockComponents = append(blockComponents, map[string]interface{}{
					"id": ref, "ref": identifier, "type": "TEXT_INPUT", "label": identifier, "required": false})
				inputs = append(inputs, map[string]interface{}{
					"ref": ref, "identifier": identifier, "type": "TEXT_INPUT", "required": false})
			}
			block["components"] = append(blockComponents, action)
		}
		prompt["inputs"] = inputs
	})
	if err != nil {
		return "", err
	}
	flow.Name += " with delegation"
	flow.Handle = agentOnboardingFlowHandle + "-delegation"
	return testutils.CreateFlow(flow)
}

func (ts *AgentOnboardingFlowTestSuite) TearDownSuite() {
	for _, agentID := range []string{ts.createdAgent, ts.bareAgent, ts.takenNameAgent, ts.secondAgent,
		ts.ownedAgent, ts.delegatedAgent, ts.ownerCheckAgent, ts.multiURIAgent} {
		if agentID == "" {
			continue
		}
		if err := testutils.DeleteAgent(agentID); err != nil {
			ts.T().Logf("Failed to delete the provisioned agent during teardown: %v", err)
		}
	}
	if ts.ownerUserID != "" {
		if err := testutils.DeleteUser(ts.ownerUserID); err != nil {
			ts.T().Logf("Failed to delete the owner user during teardown: %v", err)
		}
	}
	if ts.delegationFlowID != "" {
		if err := testutils.DeleteFlow(ts.delegationFlowID); err != nil {
			ts.T().Logf("Failed to delete the delegation flow during teardown: %v", err)
		}
	}
}

// agentOnboardingStep posts one interaction to the flow. The first call omits the execution id to
// start the flow; later calls carry it forward.
//
// The bearer token is set on a raw client because the shared test clients treat /flow/execute as a
// public endpoint and skip token injection, which would make the run anonymous and fail the
// flow's permission validator.
func agentOnboardingStep(s *suite.Suite, flowID, executionID, challengeToken, action string,
	inputs map[string]string,
) (int, common.FlowStep, []byte) {
	s.T().Helper()
	return agentOnboardingStepInProject(s, "", flowID, executionID, challengeToken, action, inputs)
}

// agentOnboardingStepInProject is agentOnboardingStep for a start that names the project the agent is created
// in, which only the start of a flow carries.
func agentOnboardingStepInProject(s *suite.Suite, projectID, flowID, executionID, challengeToken, action string,
	inputs map[string]string,
) (int, common.FlowStep, []byte) {
	s.T().Helper()

	token, err := testutils.GetAccessToken()
	s.Require().NoError(err, "Failed to obtain admin access token")

	payload := map[string]interface{}{"flowId": flowID}
	if projectID != "" {
		payload["projectId"] = projectID
	}
	if executionID != "" {
		// The engine issues a challenge token per step and rejects the next request without it.
		payload = map[string]interface{}{"executionId": executionID, "challengeToken": challengeToken}
	}
	if len(inputs) > 0 {
		payload["inputs"] = inputs
	}
	if action != "" {
		payload["action"] = action
	}

	reqBody, err := json.Marshal(payload)
	s.Require().NoError(err)

	req, err := http.NewRequest(http.MethodPost, testServerURL+"/flow/execute", bytes.NewReader(reqBody))
	s.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := testutils.GetRawHTTPClient().Do(req)
	s.Require().NoError(err, "Failed to execute the agent onboarding flow")
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)

	var step common.FlowStep
	_ = json.Unmarshal(body, &step)

	return resp.StatusCode, step, body
}

// startAgentOnboarding starts the shipped flow and, when the deployment holds more than one agent type,
// answers the agent type step with the bootstrap agent type. It returns the step that follows.
func startAgentOnboarding(s *suite.Suite, flowID string) (int, common.FlowStep, []byte) {
	s.T().Helper()

	status, step, body := agentOnboardingStep(s, flowID, "", "", "", nil)
	if status != http.StatusOK || !slices.Contains(inputIdentifiers(step), agentTypeInput) {
		return status, step, body
	}
	return agentOnboardingStep(s, flowID, step.ExecutionID, step.ChallengeToken, agentTypeAction,
		map[string]string{agentTypeInput: bootstrapAgentType})
}

func (ts *AgentOnboardingFlowTestSuite) step(
	executionID string, challengeToken string, action string, inputs map[string]string,
) (int, common.FlowStep, []byte) {
	ts.T().Helper()

	return agentOnboardingStep(&ts.Suite, ts.flowID, executionID, challengeToken, action, inputs)
}

// inputIdentifiers lists what a step asked for, so a test can assert the shape of a prompt without
// depending on the order the executor happened to emit.
func inputIdentifiers(step common.FlowStep) []string {
	identifiers := make([]string, 0, len(step.Data.Inputs))
	for _, input := range step.Data.Inputs {
		identifiers = append(identifiers, input.Identifier)
	}
	return identifiers
}

// inputOptions reads the choices a step offers on its inputs, keyed by attribute.
func inputOptions(step common.FlowStep) map[string][]string {
	options := make(map[string][]string, len(step.Data.Inputs))
	for _, input := range step.Data.Inputs {
		options[input.Identifier] = input.Options
	}
	return options
}

// A value the agent type rejects ends the run with the error.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_RejectedValueEndsTheRunWithTheError() {
	_, step, _ := startAgentOnboarding(&ts.Suite, ts.flowID)
	executionID := step.ExecutionID
	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})

	_, step, body := ts.step(executionID, step.ChallengeToken, agentDetailsAction, map[string]string{
		agentNameInput:          common.GenerateUniqueUsername("integration_agent_rejected"),
		agentModelProviderInput: "not-in-the-enum",
	})

	ts.Require().Equal("ERROR", step.FlowStatus, "the run ends rather than returning to the prompt: %s", string(body))
	ts.Require().NotNil(step.Error, "the rejection is reported")
}

// Running the shipped flow to completion exercises the whole chain in one execution: the
// permission validator, the owner resolver, the prompts, the provisioning node, and the
// credentials the final screen reads.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_CompletesAndReturnsCredentials() {
	status, step, body := startAgentOnboarding(&ts.Suite, ts.flowID)
	ts.Require().Equal(http.StatusOK, status, "Flow initiation failed: %s", string(body))
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The flow should pause for the owner: %s", string(body))
	ts.Require().NotEmpty(step.ExecutionID)
	executionID := step.ExecutionID

	// The owner is optional, so submitting nothing leaves the agent owned by the caller.
	ts.Contains(inputIdentifiers(step), "owner", "the first prompt asks who owns the agent")

	status, step, body = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})
	ts.Require().Equal(http.StatusOK, status, "Owner step failed: %s", string(body))
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "The flow should pause for the details: %s", string(body))

	// The detail prompt is driven by the agent type schema, so its inputs prove the executor
	// resolved the agent type without a resolver node ahead of it. The name is one of them.
	ts.Contains(inputIdentifiers(step), agentNameInput, "the details prompt asks for the name")
	ts.Contains(inputIdentifiers(step), agentModelProviderInput, "the details prompt offers the schema attributes")

	// A select the schema restricts to a fixed set must carry its choices, or the Console has nothing
	// to render.
	ts.NotEmpty(inputOptions(step)[agentModelProviderInput], "the model provider select carries its choices")

	agentName := common.GenerateUniqueUsername("integration_agent")
	status, step, body = ts.step(executionID, step.ChallengeToken, agentDetailsAction, map[string]string{
		agentNameInput:          agentName,
		agentModelProviderInput: "anthropic",
	})
	ts.Require().Equal(http.StatusOK, status, "Details step failed: %s", string(body))
	ts.Require().Equal("COMPLETE", step.FlowStatus, "The flow should complete: %s", string(body))

	// The secret is returned on create and never again, so the completing step is the only place a
	// caller can read it.
	ts.Require().NotEmpty(step.Data.AdditionalData[agentIDData], "the agent id must reach the caller")
	ts.Require().NotEmpty(step.Data.AdditionalData[agentClientIDData], "the client id must reach the caller")
	ts.Require().NotEmpty(step.Data.AdditionalData[agentClientSecretData],
		"the client secret must reach the caller")

	ts.createdAgent = step.Data.AdditionalData[agentIDData]

	// An agent acting on its own behalf authenticates with client credentials alone.
	agent, err := testutils.GetAgent(ts.createdAgent)
	ts.Require().NoError(err, "Failed to read the provisioned agent")
	ts.Require().NotEmpty(agent.InboundAuthConfig)
	ts.Require().NotNil(agent.InboundAuthConfig[0].Config)
	ts.Equal([]string{"client_credentials"}, agent.InboundAuthConfig[0].Config.GrantTypes)
	ts.Equal(agentName, attributeString(agent.Attributes, agentNameInput),
		"the name collected by the details prompt is stored as the name attribute")
}

// A start of the agent onboarding flow can name the project the agent is created in, and the provisioning
// executor stores it on the agent.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_ProjectIsStoredOnTheAgent() {
	const projectID = "01900000-0000-7000-8000-000000000002"

	status, step, body := agentOnboardingStepInProject(&ts.Suite, projectID, ts.flowID, "", "", "", nil)
	ts.Require().Equal(http.StatusOK, status, "Flow initiation failed: %s", string(body))
	if slices.Contains(inputIdentifiers(step), agentTypeInput) {
		_, step, _ = agentOnboardingStep(&ts.Suite, ts.flowID, step.ExecutionID, step.ChallengeToken,
			agentTypeAction, map[string]string{agentTypeInput: bootstrapAgentType})
	}
	executionID := step.ExecutionID
	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})

	_, step, body = ts.step(executionID, step.ChallengeToken, agentDetailsAction, map[string]string{
		agentNameInput: common.GenerateUniqueUsername("integration_agent_project"),
	})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "The flow should complete: %s", string(body))
	agentID := step.Data.AdditionalData[agentIDData]
	ts.Require().NotEmpty(agentID)
	ts.T().Cleanup(func() {
		if err := testutils.DeleteAgent(agentID); err != nil {
			ts.T().Logf("Failed to delete the provisioned agent: %v", err)
		}
	})

	agent, err := testutils.GetAgent(agentID)
	ts.Require().NoError(err, "Failed to read the provisioned agent")
	ts.Equal(projectID, agent.ProjectID, "The agent must belong to the project the flow start named")
}

// Every attribute except the name is optional, so the detail step can be submitted with only a
// name filled in.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_CompletesWithNoDetailsSupplied() {
	_, step, _ := startAgentOnboarding(&ts.Suite, ts.flowID)
	executionID := step.ExecutionID

	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})

	agentName := common.GenerateUniqueUsername("integration_agent_bare")
	_, step, body := ts.step(executionID, step.ChallengeToken, agentDetailsAction,
		map[string]string{agentNameInput: agentName})

	ts.Require().Equal("COMPLETE", step.FlowStatus,
		"an agent with only a name is provisionable: %s", string(body))
	ts.Require().NotEmpty(step.Data.AdditionalData[agentClientSecretData],
		"the credentials still reach the caller")

	ts.bareAgent = step.Data.AdditionalData[agentIDData]
}

// The name is a unique schema attribute collected on the details prompt. A duplicate is reported
// against the name field on that same prompt, so the caller can correct it where it was entered.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_DuplicateNameReturnsToTheDetailsPrompt() {
	taken := common.GenerateUniqueUsername("integration_agent_taken")

	// The first run takes the name.
	_, step, _ := startAgentOnboarding(&ts.Suite, ts.flowID)
	first := step.ExecutionID
	_, step, _ = ts.step(first, step.ChallengeToken, agentOwnerAction, map[string]string{})
	_, step, body := ts.step(first, step.ChallengeToken, agentDetailsAction,
		map[string]string{agentNameInput: taken})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "%s", string(body))
	ts.takenNameAgent = step.Data.AdditionalData[agentIDData]

	// The second run collides on it.
	_, step, _ = startAgentOnboarding(&ts.Suite, ts.flowID)
	second := step.ExecutionID
	_, step, _ = ts.step(second, step.ChallengeToken, agentOwnerAction, map[string]string{})
	_, step, body = ts.step(second, step.ChallengeToken, agentDetailsAction,
		map[string]string{agentNameInput: taken})

	ts.Require().Equal("INCOMPLETE", step.FlowStatus,
		"the run continues so the name can be corrected: %s", string(body))
	// Only the conflicting value is asked for again.
	ts.Equal([]string{agentNameInput}, inputIdentifiers(step),
		"the name is asked again on the details prompt rather than the run ending: %s", string(body))

	// Correcting it completes without repeating the earlier steps.
	_, step, body = ts.step(second, step.ChallengeToken, agentDetailsAction,
		map[string]string{agentNameInput: common.GenerateUniqueUsername("integration_agent_freed")})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "%s", string(body))
	ts.secondAgent = step.Data.AdditionalData[agentIDData]
}

// Once the agent type is resolved, the flow reaches the schema-driven prompt. Reaching the detail
// prompt with the type's attributes proves the schema was resolved.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_ResolvesTheAgentTypeWithoutAResolverNode() {
	_, step, _ := startAgentOnboarding(&ts.Suite, ts.flowID)
	executionID := step.ExecutionID

	_, step, body := ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})
	ts.Require().Equal("INCOMPLETE", step.FlowStatus, "%s", string(body))
	ts.Contains(inputIdentifiers(step), agentNameInput, "the details prompt asks for the name")
	ts.Contains(inputIdentifiers(step), agentModelProviderInput,
		"the agent type's attributes are prompted, so its schema was resolved")
}

// With a second agent type in its own organization unit, the type step offers both types, and the one
// chosen decides the agent's type and roots the organization unit step at that type's unit.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_ProvisionsTheSelectedAgentType() {
	const handle = "onboarding-flow-agents"
	typeOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "agent-onboarding-type-ou", Name: "Agent Onboarding Type OU",
	})
	ts.Require().NoError(err)
	childOUID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "agent-onboarding-type-child-ou", Name: "Agent Onboarding Type Child OU", Parent: &typeOUID,
	})
	ts.Require().NoError(err)
	agentTypeID, err := testutils.CreateNewAgentType(testutils.UserType{
		Handle: handle, DisplayName: "Onboarding Flow Agents", OUID: typeOUID,
		Schema: map[string]interface{}{
			"name": map[string]interface{}{"type": "string", "required": true, "unique": true},
		},
	})
	ts.Require().NoError(err)
	var agentID string
	defer func() {
		if agentID != "" {
			ts.NoError(testutils.DeleteAgent(agentID), "cleanup: delete agent")
		}
		ts.NoError(testutils.DeleteAgentType(agentTypeID), "cleanup: delete agent type")
		ts.NoError(testutils.DeleteOrganizationUnit(childOUID), "cleanup: delete child OU")
		ts.NoError(testutils.DeleteOrganizationUnit(typeOUID), "cleanup: delete OU")
	}()

	status, step, body := ts.step("", "", "", nil)
	ts.Require().Equal(http.StatusOK, status, "Flow initiation failed: %s", string(body))
	var offered []string
	for _, input := range step.Data.Inputs {
		if input.Identifier == agentTypeInput {
			offered = input.Options
		}
	}
	ts.Contains(offered, bootstrapAgentType, "the type step offers the bootstrap agent type: %s", string(body))
	ts.Contains(offered, handle, "the type step offers the new agent type: %s", string(body))
	executionID := step.ExecutionID

	status, step, body = ts.step(executionID, step.ChallengeToken, agentTypeAction,
		map[string]string{agentTypeInput: handle})
	ts.Require().Equal(http.StatusOK, status, "Type step failed: %s", string(body))
	ts.Require().Contains(inputIdentifiers(step), agentOUSelectionInput,
		"the child of the type's unit makes the OU step a choice: %s", string(body))

	status, step, body = ts.step(executionID, step.ChallengeToken, agentOUSelectionAction,
		map[string]string{agentOUSelectionInput: childOUID})
	ts.Require().Equal(http.StatusOK, status, "OU step failed: %s", string(body))
	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})
	_, step, body = ts.step(executionID, step.ChallengeToken, agentDetailsAction,
		map[string]string{agentNameInput: common.GenerateUniqueUsername("integration_agent_typed")})
	ts.Require().Equal("COMPLETE", step.FlowStatus, "The flow should complete: %s", string(body))
	agentID = step.Data.AdditionalData[agentIDData]
	ts.Require().NotEmpty(agentID)

	agent, err := testutils.GetAgent(agentID)
	ts.Require().NoError(err, "Failed to read the provisioned agent")
	ts.Equal(handle, agent.Type, "the agent is of the chosen agent type")
	ts.Equal(childOUID, agent.OUID, "the agent is placed in the chosen unit inside the type's tree")
}

// The flow runs behind a permission validator, so an anonymous caller must not be able to create an
// agent by driving it directly.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_RejectsAnAnonymousCaller() {
	reqBody, err := json.Marshal(map[string]interface{}{"flowId": ts.flowID})
	ts.Require().NoError(err)

	req, err := http.NewRequest(http.MethodPost, testServerURL+"/flow/execute", bytes.NewReader(reqBody))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")

	resp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)

	// Asserting the rejection itself, not merely that the run fell short of completing: an
	// unparseable body or a flow that started and paused would both satisfy that weaker check.
	ts.Require().Equal(http.StatusUnauthorized, resp.StatusCode,
		"an anonymous caller must be rejected outright: %s", string(body))

	var errorResponse common.ErrorResponse
	ts.Require().NoError(json.Unmarshal(body, &errorResponse),
		"the rejection must carry a structured error: %s", string(body))
	ts.Equal(errCodeAdminAuthRequired, errorResponse.Code,
		"the rejection names the administration authentication requirement: %s", string(body))
}

// createOwnerUser provisions a user for the owner test to point at, of the seeded person type and
// in that type's own organization unit so the owner resolves from the flow's scope.
func (ts *AgentOnboardingFlowTestSuite) createOwnerUser() string {
	ts.T().Helper()

	userTypes, err := testutils.ListUserTypes()
	ts.Require().NoError(err, "Failed to list user types")

	var personType *testutils.UserType
	for i := range userTypes {
		if userTypes[i].Handle == seededUserTypeName {
			personType = &userTypes[i]
			break
		}
	}
	ts.Require().NotNil(personType, "the seeded %q user type is needed to create the owner", seededUserTypeName)

	// Username and email are both required and unique on that type, so both are generated.
	username := common.GenerateUniqueUsername("agent_owner")
	attributes := `{"username":"` + username + `","email":"` + username + `@example.com"}`

	userID, err := testutils.CreateUser(testutils.User{
		OUID:       personType.OUID,
		Type:       personType.Handle,
		Attributes: []byte(attributes),
	})
	ts.Require().NoError(err, "Failed to create the owner user")
	ts.Require().NotEmpty(userID)

	return userID
}

// runToCompletion drives the flow from the owner prompt to the credentials screen, submitting the
// given owner and detail inputs. It returns the provisioned agent id.
func (ts *AgentOnboardingFlowTestSuite) runToCompletion(flowID, name, owner string,
	details map[string]string) string {
	ts.T().Helper()

	_, step, _ := startAgentOnboarding(&ts.Suite, flowID)
	executionID := step.ExecutionID

	ownerInputs := map[string]string{}
	if owner != "" {
		ownerInputs[agentOwnerInput] = owner
	}
	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, ownerInputs)
	inputs := map[string]string{agentNameInput: name}
	for k, v := range details {
		inputs[k] = v
	}
	_, step, body := ts.step(executionID, step.ChallengeToken, agentDetailsAction, inputs)

	ts.Require().Equal("COMPLETE", step.FlowStatus, "the flow should complete: %s", string(body))

	return step.Data.AdditionalData[agentIDData]
}

// An owner the caller picks is verified and recorded against the agent, rather than the flow
// falling back to the administrator running it.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_SelectedOwnerIsRecorded() {
	ts.ownerUserID = ts.createOwnerUser()

	ts.ownedAgent = ts.runToCompletion(ts.flowID,
		common.GenerateUniqueUsername("integration_agent_owned"), ts.ownerUserID, map[string]string{})

	agent, err := testutils.GetAgent(ts.ownedAgent)
	ts.Require().NoError(err, "Failed to read the provisioned agent")
	ts.Require().NotNil(agent.Owner, "the agent records its owner")
	ts.Equal(ts.ownerUserID, agent.Owner.ID, "the agent is owned by the user the caller chose")
	ts.True(*agent.Owner.IsLocal, "an owner the flow resolves is a local user")
}

// An owner has to be a user. Nothing downstream repeats that check, so an identifier of another
// category is refused here and the prompt is shown again rather than the run failing outright.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_RejectsAnOwnerThatIsNotAUser() {
	// An agent's own identifier is the nearest thing to a user id that is not one.
	ts.ownerCheckAgent = ts.runToCompletion(ts.flowID,
		common.GenerateUniqueUsername("integration_agent_owner_probe"), "", map[string]string{})

	_, step, _ := startAgentOnboarding(&ts.Suite, ts.flowID)
	executionID := step.ExecutionID

	_, step, body := ts.step(executionID, step.ChallengeToken, agentOwnerAction,
		map[string]string{agentOwnerInput: ts.ownerCheckAgent})

	ts.Require().Equal("INCOMPLETE", step.FlowStatus,
		"the run continues so the owner can be corrected: %s", string(body))
	ts.Contains(inputIdentifiers(step), agentOwnerInput,
		"the owner is asked again rather than the agent being provisioned: %s", string(body))
}

// A delegated agent signs a user in, so it needs a callback to return them to. The flow asks for
// one rather than provisioning an agent that cannot complete the exchange.
//
// The shipped flow collects no delegation inputs, so this runs a copy that asks for them, as a flow
// carrying the delegation widget does.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_DelegationRequiresARedirectURI() {
	_, step, _ := startAgentOnboarding(&ts.Suite, ts.delegationFlowID)
	executionID := step.ExecutionID

	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})

	_, step, body := ts.step(executionID, step.ChallengeToken, agentDetailsAction, map[string]string{
		agentNameInput:      common.GenerateUniqueUsername("integration_agent_delegated_bare"),
		agentDelegatedInput: "true",
	})

	ts.Require().Equal("INCOMPLETE", step.FlowStatus,
		"delegation without a callback pauses rather than completing: %s", string(body))
	for _, input := range []string{agentRedirectURIsInput, agentAuthFlowIDInput, agentUserTypesInput} {
		ts.Contains(inputIdentifiers(step), input, "%s is asked for: %s", input, string(body))
	}
}

// Given the callback, the agent is provisioned as a delegated client: it keeps the URI it was
// given and gains the authorization code grant it needs to sign a user in.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_DelegatedAgentKeepsItsRedirectURI() {
	const callback = "https://agent.example.com/callback"

	ts.delegatedAgent = ts.runToCompletion(ts.delegationFlowID,
		common.GenerateUniqueUsername("integration_agent_delegated"), "",
		map[string]string{
			agentDelegatedInput:    "true",
			agentRedirectURIsInput: callback,
			agentAuthFlowIDInput:   ts.authFlowID,
			agentUserTypesInput:    seededUserTypeName,
		})

	agent, err := testutils.GetAgent(ts.delegatedAgent)
	ts.Require().NoError(err, "Failed to read the provisioned agent")
	ts.Require().NotEmpty(agent.InboundAuthConfig, "a delegated agent carries an OAuth configuration")

	oauth := agent.InboundAuthConfig[0].Config
	ts.Require().NotNil(oauth)
	ts.Contains(oauth.RedirectURIs, callback, "the callback the caller gave is the one stored")
	ts.Equal([]string{"client_credentials", "authorization_code", "refresh_token"}, oauth.GrantTypes,
		"delegation gives the agent the default delegated grants")
	ts.True(oauth.PKCERequired, "a delegated agent requires PKCE")
	ts.Equal(ts.authFlowID, agent.AuthFlowID, "the chosen login flow is the one stored")
	ts.Equal([]string{seededUserTypeName}, agent.AllowedUserTypes, "the chosen user type is the one stored")
}

// Callback URIs arrive as one comma-separated value and are stored as separate redirect URIs.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_DelegatedAgentKeepsEveryCommaSeparatedRedirectURI() {
	const first, second = "https://agent.example.com/callback", "https://agent.example.com/other"

	ts.multiURIAgent = ts.runToCompletion(ts.delegationFlowID,
		common.GenerateUniqueUsername("integration_agent_multi_uri"), "",
		map[string]string{
			agentDelegatedInput:    "true",
			agentRedirectURIsInput: first + ", " + second,
			agentAuthFlowIDInput:   ts.authFlowID,
			agentUserTypesInput:    seededUserTypeName,
		})

	agent, err := testutils.GetAgent(ts.multiURIAgent)
	ts.Require().NoError(err, "Failed to read the provisioned agent")
	ts.Require().NotEmpty(agent.InboundAuthConfig)
	ts.Require().NotNil(agent.InboundAuthConfig[0].Config)
	ts.ElementsMatch([]string{first, second}, agent.InboundAuthConfig[0].Config.RedirectURIs)
}

// A login flow that does not exist is refused, and the run ends with that error.
func (ts *AgentOnboardingFlowTestSuite) TestAgentOnboardingFlow_RejectsAnUnknownLoginFlow() {
	_, step, _ := startAgentOnboarding(&ts.Suite, ts.delegationFlowID)
	executionID := step.ExecutionID
	_, step, _ = ts.step(executionID, step.ChallengeToken, agentOwnerAction, map[string]string{})
	_, step, body := ts.step(executionID, step.ChallengeToken, agentDetailsAction, map[string]string{
		agentNameInput:         common.GenerateUniqueUsername("integration_agent_bad_flow"),
		agentDelegatedInput:    "true",
		agentRedirectURIsInput: "https://agent.example.com/callback",
		agentAuthFlowIDInput:   "00000000-0000-0000-0000-000000000000",
		agentUserTypesInput:    seededUserTypeName,
	})

	ts.Require().Equal("ERROR", step.FlowStatus, "the run ends: %s", string(body))
	ts.Require().NotNil(step.Error, "the rejection is reported: %s", string(body))
	ts.Equal("AGT-1028", step.Error.Code)
}

// attributeString reads a string attribute from an agent's attributes payload.
func attributeString(attributes interface{}, key string) string {
	m, ok := attributes.(map[string]interface{})
	if !ok {
		return ""
	}
	value, _ := m[key].(string)
	return value
}
