// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mgt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	flowsEndpoint = "/flows"
)

var testServerURL = testutils.TestServerURL

var (
	testAuthFlow = FlowDefinition{
		Name:     "Test Authentication Flow",
		Handle:   "test-basic-flow",
		FlowType: "AUTHENTICATION",
		Nodes: []NodeDefinition{
			{
				ID:        "START",
				Type:      "START",
				OnSuccess: "credentials_auth",
			},
			{
				ID:   "credentials_auth",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "CredentialsAuthExecutor",
				},
				OnSuccess: "auth_assert",
			},
			{
				ID:   "auth_assert",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "AuthAssertExecutor",
				},
				OnSuccess: "END",
			},
			{
				ID:   "END",
				Type: "END",
			},
		},
	}

	conditionalAuthFlow = FlowDefinition{
		Name:     "Conditional Authentication Flow",
		Handle:   "conditional-auth-flow",
		FlowType: "AUTHENTICATION",
		Nodes: []NodeDefinition{
			{
				ID:        "START",
				Type:      "START",
				OnSuccess: "credentials_auth",
			},
			{
				ID:   "credentials_auth",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "CredentialsAuthExecutor",
				},
				OnSuccess: "ou_node",
			},
			{
				ID:   "ou_node",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "OUExecutor",
				},
				Condition: &ConditionDefinition{
					Key:    "{{ctx(userEligibleForProvisioning)}}",
					Value:  "true",
					OnSkip: "auth_assert",
				},
				OnSuccess: "auth_assert",
			},
			{
				ID:   "auth_assert",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "AuthAssertExecutor",
				},
				OnSuccess: "END",
			},
			{
				ID:   "END",
				Type: "END",
			},
		},
	}

	testRegistrationFlow = FlowDefinition{
		Name:     "Test Reg Flow",
		Handle:   "test-registration-flow",
		FlowType: "REGISTRATION",
		Nodes: []NodeDefinition{
			{
				ID:        "START",
				Type:      "START",
				OnSuccess: "user_type_resolver",
			},
			{
				ID:   "user_type_resolver",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "UserTypeResolver",
				},
				OnSuccess: "provisioning",
			},
			{
				ID:   "provisioning",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "ProvisioningExecutor",
				},
				OnSuccess: "END",
			},
			{
				ID:   "END",
				Type: "END",
			},
		},
	}
)

type FlowMgtAPITestSuite struct {
	suite.Suite
	createdFlowIDs []string
}

func TestFlowMgtAPITestSuite(t *testing.T) {
	suite.Run(t, new(FlowMgtAPITestSuite))
}

func (suite *FlowMgtAPITestSuite) TearDownSuite() {
	for _, flowID := range suite.createdFlowIDs {
		suite.deleteFlow(flowID)
	}
}

func (suite *FlowMgtAPITestSuite) trackFlow(flowID string) {
	suite.createdFlowIDs = append(suite.createdFlowIDs, flowID)
}

// generateUniqueHandle generates a unique handle by appending a timestamp and random number
func generateUniqueHandle(base string) string {
	timestamp := time.Now().UnixNano()
	random := rand.Intn(10000)
	return fmt.Sprintf("%s-%d-%d", base, timestamp, random)
}

// withOwner returns the flow with the default organization unit as its owner when it names none.
func withOwner(flow FlowDefinition) FlowDefinition {
	if flow.OUID == "" {
		ouID, err := testutils.DefaultOUID()
		if err != nil {
			panic(fmt.Sprintf("failed to resolve the default organization unit: %v", err))
		}
		flow.OUID = ouID
	}
	return flow
}

// cloneFlowWithUniqueHandle creates a deep copy of a flow definition with a unique handle
func cloneFlowWithUniqueHandle(flow FlowDefinition) FlowDefinition {
	// Marshal and unmarshal to create a deep copy
	data, _ := json.Marshal(flow)
	var cloned FlowDefinition
	json.Unmarshal(data, &cloned)

	// Generate unique handle based on the original
	cloned.Handle = generateUniqueHandle(flow.Handle)

	return cloned
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_Success() {
	testCases := []struct {
		name     string
		flowDef  FlowDefinition
		testFunc func(*CompleteFlowDefinition)
	}{
		{
			name:    "Create basic authentication flow",
			flowDef: testAuthFlow,
			testFunc: func(response *CompleteFlowDefinition) {
				suite.NotEmpty(response.ID)
				suite.Equal(testAuthFlow.Name, response.Name)
				suite.NotEmpty(response.Handle)
				suite.Equal(testAuthFlow.FlowType, response.FlowType)
				suite.Equal(1, response.ActiveVersion)
				suite.Len(response.Nodes, len(testAuthFlow.Nodes))
				suite.NotEmpty(response.CreatedAt)
				suite.NotEmpty(response.UpdatedAt)
				suite.trackFlow(response.ID)
			},
		},
		{
			name:    "Create conditional authentication flow",
			flowDef: conditionalAuthFlow,
			testFunc: func(response *CompleteFlowDefinition) {
				suite.NotEmpty(response.ID)
				suite.Equal(conditionalAuthFlow.Name, response.Name)
				suite.NotEmpty(response.Handle)
				suite.Equal(conditionalAuthFlow.FlowType, response.FlowType)
				suite.Equal(1, response.ActiveVersion)
				suite.Len(response.Nodes, 5)
				suite.trackFlow(response.ID)
			},
		},
		{
			name:    "Create registration flow",
			flowDef: testRegistrationFlow,
			testFunc: func(response *CompleteFlowDefinition) {
				suite.NotEmpty(response.ID)
				suite.Equal(testRegistrationFlow.Name, response.Name)
				suite.NotEmpty(response.Handle)
				suite.Equal(testRegistrationFlow.FlowType, response.FlowType)
				suite.Equal(1, response.ActiveVersion)
				suite.Len(response.Nodes, len(testRegistrationFlow.Nodes))
				suite.trackFlow(response.ID)
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			response := suite.createFlow(tc.flowDef)
			tc.testFunc(response)
		})
	}
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_WithLayout() {
	// Create a flow with layout information
	flowWithLayout := FlowDefinition{
		Name:     "Flow with Layout",
		Handle:   "flow-with-layout",
		FlowType: "AUTHENTICATION",
		Nodes: []NodeDefinition{
			{
				ID:        "START",
				Type:      "START",
				OnSuccess: "credentials_auth",
				Layout: &NodeLayout{
					Size: &NodeSize{
						Width:  180,
						Height: 80,
					},
					Position: &NodePosition{
						X: 50,
						Y: 50,
					},
				},
			},
			{
				ID:   "credentials_auth",
				Type: "TASK_EXECUTION",
				Layout: &NodeLayout{
					Size: &NodeSize{
						Width:  200,
						Height: 120,
					},
					Position: &NodePosition{
						X: 300,
						Y: 50,
					},
				},
				Executor: &ExecutorDefinition{
					Name: "CredentialsAuthExecutor",
				},
				OnSuccess: "auth_assert",
			},
			{
				ID:   "auth_assert",
				Type: "TASK_EXECUTION",
				Layout: &NodeLayout{
					Size: &NodeSize{
						Width:  200,
						Height: 120,
					},
					Position: &NodePosition{
						X: 550,
						Y: 50,
					},
				},
				Executor: &ExecutorDefinition{
					Name: "AuthAssertExecutor",
				},
				OnSuccess: "END",
			},
			{
				ID:   "END",
				Type: "END",
				Layout: &NodeLayout{
					Size: &NodeSize{
						Width:  180,
						Height: 80,
					},
					Position: &NodePosition{
						X: 800,
						Y: 50,
					},
				},
			},
		},
	}

	// Create the flow with unique handle
	response := suite.createFlow(cloneFlowWithUniqueHandle(flowWithLayout))
	suite.trackFlow(response.ID)

	// Verify layout is preserved in the response
	suite.NotEmpty(response.ID)
	suite.Equal(flowWithLayout.Name, response.Name)
	suite.Len(response.Nodes, 4)

	// Verify START node layout
	startNode := response.Nodes[0]
	suite.Equal("START", startNode.ID)
	suite.NotNil(startNode.Layout)
	suite.NotNil(startNode.Layout.Size)
	suite.Equal(180.0, startNode.Layout.Size.Width)
	suite.Equal(80.0, startNode.Layout.Size.Height)
	suite.NotNil(startNode.Layout.Position)
	suite.Equal(50.0, startNode.Layout.Position.X)
	suite.Equal(50.0, startNode.Layout.Position.Y)

	// Verify credentials_auth node layout
	authNode := response.Nodes[1]
	suite.Equal("credentials_auth", authNode.ID)
	suite.NotNil(authNode.Layout)
	suite.NotNil(authNode.Layout.Size)
	suite.Equal(200.0, authNode.Layout.Size.Width)
	suite.Equal(120.0, authNode.Layout.Size.Height)
	suite.NotNil(authNode.Layout.Position)
	suite.Equal(300.0, authNode.Layout.Position.X)
	suite.Equal(50.0, authNode.Layout.Position.Y)

	// Verify END node layout
	endNode := response.Nodes[3]
	suite.Equal("END", endNode.ID)
	suite.NotNil(endNode.Layout)
	suite.NotNil(endNode.Layout.Size)
	suite.Equal(180.0, endNode.Layout.Size.Width)
	suite.Equal(80.0, endNode.Layout.Size.Height)
	suite.NotNil(endNode.Layout.Position)
	suite.Equal(800.0, endNode.Layout.Position.X)
	suite.Equal(50.0, endNode.Layout.Position.Y)

	// Retrieve the flow by ID and verify layout is persisted
	retrievedFlow := suite.getFlow(response.ID)
	suite.Len(retrievedFlow.Nodes, 4)

	// Verify layout is preserved after retrieval
	suite.NotNil(retrievedFlow.Nodes[0].Layout)
	suite.Equal(180.0, retrievedFlow.Nodes[0].Layout.Size.Width)
	suite.Equal(50.0, retrievedFlow.Nodes[0].Layout.Position.X)
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_WithCustomHandle() {
	flowDef := FlowDefinition{
		Name:     "Custom Handle Flow",
		Handle:   generateUniqueHandle("my-custom-handle"),
		FlowType: "AUTHENTICATION",
		Nodes:    testAuthFlow.Nodes,
	}

	response := suite.createFlow(flowDef)
	suite.trackFlow(response.ID)

	suite.NotEmpty(response.ID)
	suite.Equal(flowDef.Name, response.Name)
	suite.Equal(flowDef.Handle, response.Handle)
	suite.Equal(flowDef.FlowType, response.FlowType)
	suite.Equal(1, response.ActiveVersion)
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_ValidationErrors() {
	testCases := []struct {
		name           string
		flowDef        FlowDefinition
		expectedStatus int
		expectedCode   string
	}{
		{
			name: "Missing flow name",
			flowDef: FlowDefinition{
				Name:     "",
				Handle:   "missing-name-flow",
				FlowType: "AUTHENTICATION",
				Nodes:    testAuthFlow.Nodes,
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1011",
		},
		{
			name: "Invalid flow type",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "invalid-type-flow",
				FlowType: "INVALID_TYPE",
				Nodes:    testAuthFlow.Nodes,
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1004",
		},
		{
			name: "Missing START node",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "missing-start-flow",
				FlowType: "AUTHENTICATION",
				Nodes: []NodeDefinition{
					{
						ID:   "END",
						Type: "END",
					},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1005",
		},
		{
			name: "Missing END node",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "missing-end-flow",
				FlowType: "AUTHENTICATION",
				Nodes: []NodeDefinition{
					{
						ID:   "START",
						Type: "START",
					},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1005",
		},
		{
			name: "Invalid handle with uppercase",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "InvalidHandle",
				FlowType: "AUTHENTICATION",
				Nodes:    testAuthFlow.Nodes,
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1015",
		},
		{
			name: "Invalid handle with spaces",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "invalid handle",
				FlowType: "AUTHENTICATION",
				Nodes:    testAuthFlow.Nodes,
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1015",
		},
		{
			name: "Invalid handle starting with dash",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "-invalid-handle",
				FlowType: "AUTHENTICATION",
				Nodes:    testAuthFlow.Nodes,
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1015",
		},
		{
			name: "Invalid handle ending with underscore",
			flowDef: FlowDefinition{
				Name:     "Test Flow",
				Handle:   "invalid-handle_",
				FlowType: "AUTHENTICATION",
				Nodes:    testAuthFlow.Nodes,
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1015",
		},
		{
			name: "Duplicate node IDs",
			flowDef: FlowDefinition{
				Name:     "Test Flow With Duplicate IDs",
				Handle:   "duplicate-ids-flow",
				FlowType: "AUTHENTICATION",
				Nodes: []NodeDefinition{
					{
						ID:   "START",
						Type: "START",
					},
					{
						ID:   "node1",
						Type: "TASK_EXECUTION",
					},
					{
						ID:   "node1",
						Type: "TASK_EXECUTION",
					},
					{
						ID:   "END",
						Type: "END",
					},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1020",
		},
		{
			name: "Invalid node reference",
			flowDef: FlowDefinition{
				Name:     "Test Flow With Invalid Ref",
				Handle:   "invalid-ref-flow",
				FlowType: "AUTHENTICATION",
				Nodes: []NodeDefinition{
					{
						ID:   "START",
						Type: "START",
					},
					{
						ID:        "node1",
						Type:      "TASK_EXECUTION",
						OnSuccess: "invalid_node",
					},
					{
						ID:   "END",
						Type: "END",
					},
				},
			},
			expectedStatus: http.StatusBadRequest,
			expectedCode:   "FLM-1022",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			if tc.expectedStatus == http.StatusCreated {
				flowWithUniqueHandle := cloneFlowWithUniqueHandle(tc.flowDef)
				createdFlow := suite.createFlow(flowWithUniqueHandle)
				suite.NotEmpty(createdFlow.ID)
				suite.deleteFlow(createdFlow.ID)
			} else {
				suite.createFlowExpectError(tc.flowDef, tc.expectedStatus, tc.expectedCode)
			}
		})
	}
}

// credentialsFlowWithInputs returns an authentication flow that prompts for promptInputs and passes
// executorInputs to the credentials authentication node.
func credentialsFlowWithInputs(handle string, promptInputs, executorInputs []InputDefinition) FlowDefinition {
	return FlowDefinition{
		Name:     "Credentials Inputs Flow",
		Handle:   handle,
		FlowType: "AUTHENTICATION",
		Nodes: []NodeDefinition{
			{ID: "START", Type: "START", OnSuccess: "prompt_credentials"},
			{
				ID:   "prompt_credentials",
				Type: "PROMPT",
				Prompts: []PromptDefinition{{
					Inputs: promptInputs,
					Action: &ActionDefinition{Ref: "action_submit", NextNode: "credentials_auth"},
				}},
			},
			{
				ID:        "credentials_auth",
				Type:      "TASK_EXECUTION",
				Executor:  &ExecutorDefinition{Name: "CredentialsAuthExecutor", Inputs: executorInputs},
				OnSuccess: "auth_assert",
			},
			{
				ID:        "auth_assert",
				Type:      "TASK_EXECUTION",
				Executor:  &ExecutorDefinition{Name: "AuthAssertExecutor"},
				OnSuccess: "END",
			},
			{ID: "END", Type: "END"},
		},
	}
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_InputWithoutIdentifierRejected() {
	username := InputDefinition{Ref: "input_username", Type: "TEXT_INPUT", Identifier: "username", Required: true}
	password := InputDefinition{Ref: "input_password", Type: "PASSWORD_INPUT", Identifier: "password", Required: true}
	blank := InputDefinition{Ref: "input_blank", Type: "TEXT_INPUT", Identifier: " ", Required: true}
	testCases := map[string]FlowDefinition{
		"executor input": credentialsFlowWithInputs(generateUniqueHandle("blank-executor-input"),
			[]InputDefinition{username, password}, []InputDefinition{blank}),
		"prompt input": credentialsFlowWithInputs(generateUniqueHandle("blank-prompt-input"),
			[]InputDefinition{username, password, blank}, nil),
	}
	for name, flowDef := range testCases {
		suite.Run(name, func() {
			suite.createFlowExpectError(flowDef, http.StatusBadRequest, "FLM-1024")
		})
	}
}

// authFlowWithOUResolver returns an authentication flow with an OUResolverExecutor node carrying the
// given properties between credentials authentication and the assertion.
func authFlowWithOUResolver(
	handle string, properties map[string]interface{}, inputs ...InputDefinition) FlowDefinition {
	return FlowDefinition{
		Name:     "OU Resolver Sign-in Flow",
		Handle:   handle,
		FlowType: "AUTHENTICATION",
		Nodes: []NodeDefinition{
			{ID: "START", Type: "START", OnSuccess: "credentials_auth"},
			{
				ID:        "credentials_auth",
				Type:      "TASK_EXECUTION",
				Executor:  &ExecutorDefinition{Name: "CredentialsAuthExecutor"},
				OnSuccess: "ou_resolver",
			},
			{
				ID:         "ou_resolver",
				Type:       "TASK_EXECUTION",
				Executor:   &ExecutorDefinition{Name: "OUResolverExecutor", Inputs: inputs},
				Properties: properties,
				OnSuccess:  "auth_assert",
			},
			{
				ID:        "auth_assert",
				Type:      "TASK_EXECUTION",
				Executor:  &ExecutorDefinition{Name: "AuthAssertExecutor"},
				OnSuccess: "END",
			},
			{ID: "END", Type: "END"},
		},
	}
}

// A sign-in flow has no UserTypeResolver and so no default OU, so an OU resolver that prompts needs
// parentOuId to know where to select from. The flow is refused at save time rather than failing every
// sign-in at runtime.
func (suite *FlowMgtAPITestSuite) TestCreateFlow_OUResolverPromptRequiresParentOUInSignIn() {
	for name, properties := range map[string]map[string]interface{}{
		"missing":              {"resolveFrom": "prompt"},
		"blank":                {"resolveFrom": "prompt", "parentOuId": "  "},
		"direct children only": {"resolveFrom": "prompt", "directChildrenOnly": true},
	} {
		suite.Run(name, func() {
			flowDef := authFlowWithOUResolver(generateUniqueHandle("ou-prompt-no-parent"), properties)
			suite.createFlowExpectError(flowDef, http.StatusBadRequest, "FLM-1023")
		})
	}
}

// Properties the strategy would ignore are refused at save time instead of being silently dropped.
func (suite *FlowMgtAPITestSuite) TestCreateFlow_OUResolverIgnoredPropertiesRejected() {
	for name, properties := range map[string]map[string]interface{}{
		"parent with caller":             {"resolveFrom": "caller", "parentOuId": "ou-1"},
		"parent with prompt all":         {"resolveFrom": "promptAll", "parentOuId": "ou-1"},
		"direct children with caller":    {"resolveFrom": "caller", "directChildrenOnly": true},
		"direct children with promptAll": {"resolveFrom": "promptAll", "directChildrenOnly": true},
	} {
		suite.Run(name, func() {
			flowDef := authFlowWithOUResolver(generateUniqueHandle("ou-ignored-property"), properties)
			suite.createFlowExpectError(flowDef, http.StatusBadRequest, "FLM-1023")
		})
	}
}

// An AgentTypeResolver node reads its allowed agent types as handles, so "*" there would match no agent type.
// The shipped agent onboarding flow with "*" on that node is refused when it is saved, as an update and as a
// new flow.
func (suite *FlowMgtAPITestSuite) TestAgentTypeWildcardOnFlowNodeRejected() {
	flowID, err := testutils.GetFlowIDByHandle("default-agent-onboarding-flow", "ADMINISTRATION")
	suite.Require().NoError(err)

	req, err := http.NewRequest(http.MethodGet, testServerURL+flowsEndpoint+"/"+flowID, nil)
	suite.Require().NoError(err)
	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	suite.Require().Equal(http.StatusOK, resp.StatusCode)
	var stored map[string]interface{}
	suite.Require().NoError(json.NewDecoder(resp.Body).Decode(&stored))

	nodes, _ := stored["nodes"].([]interface{})
	found := false
	for _, n := range nodes {
		node, _ := n.(map[string]interface{})
		if executor, _ := node["executor"].(map[string]interface{}); executor["name"] == "AgentTypeResolver" {
			node["properties"] = map[string]interface{}{"allowedAgentTypes": []string{"*"}}
			found = true
		}
	}
	suite.Require().True(found, "the shipped agent onboarding flow has an AgentTypeResolver node")
	flow := map[string]interface{}{
		"name": stored["name"], "handle": stored["handle"], "flowType": stored["flowType"],
		"ouId": stored["ouId"], "nodes": nodes,
	}

	// send expects the save to be refused, and returns the body so a save that went through can be undone.
	send := func(method, path string, body interface{}) (int, []byte) {
		payload, err := json.Marshal(body)
		suite.Require().NoError(err)
		req, err := http.NewRequest(method, testServerURL+path, bytes.NewReader(payload))
		suite.Require().NoError(err)
		req.Header.Set("Content-Type", "application/json")
		resp, err := testutils.GetHTTPClient().Do(req)
		suite.Require().NoError(err)
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		suite.Require().NoError(err)

		suite.Equal(http.StatusBadRequest, resp.StatusCode, "body: %s", string(raw))
		var errorResp ErrorResponse
		suite.Require().NoError(json.Unmarshal(raw, &errorResp))
		suite.Equal("FLM-1023", errorResp.Code, "body: %s", string(raw))
		suite.Contains(string(raw), "allowedAgentTypes", "the refusal names the property")
		return resp.StatusCode, raw
	}

	suite.Run("update", func() {
		if status, _ := send(http.MethodPut, flowsEndpoint+"/"+flowID, flow); status == http.StatusOK {
			// The shipped flow is shared with the execution suites, so a save that went through is undone.
			original := map[string]interface{}{
				"name": stored["name"], "handle": stored["handle"], "flowType": stored["flowType"],
				"ouId": stored["ouId"], "nodes": stored["nodes"],
			}
			payload, err := json.Marshal(original)
			suite.Require().NoError(err)
			req, err := http.NewRequest(http.MethodPut, testServerURL+flowsEndpoint+"/"+flowID,
				bytes.NewReader(payload))
			suite.Require().NoError(err)
			req.Header.Set("Content-Type", "application/json")
			resp, err := testutils.GetHTTPClient().Do(req)
			suite.Require().NoError(err)
			_ = resp.Body.Close()
			suite.Equal(http.StatusOK, resp.StatusCode, "restoring the shipped onboarding flow failed")
		}
	})
	suite.Run("create", func() {
		flow["handle"] = generateUniqueHandle("agent-onboarding-wildcard")
		if status, raw := send(http.MethodPost, flowsEndpoint, flow); status == http.StatusCreated {
			var created CompleteFlowDefinition
			if json.Unmarshal(raw, &created) == nil && created.ID != "" {
				suite.trackFlow(created.ID)
			}
		}
	})
}

// In direct children mode the resolver reads a single required ouId or ouHandle input declared on the node.
func (suite *FlowMgtAPITestSuite) TestCreateFlow_OUResolverInputsRejected() {
	idInput := InputDefinition{Ref: "ou_id", Type: "TEXT_INPUT", Identifier: "ouId", Required: true}
	handleInput := InputDefinition{Ref: "ou_handle", Type: "TEXT_INPUT", Identifier: "ouHandle", Required: true}
	optionalHandle := InputDefinition{Ref: "ou_handle", Type: "TEXT_INPUT", Identifier: "ouHandle"}
	directChildren := map[string]interface{}{
		"resolveFrom": "prompt", "parentOuId": "ou-1", "directChildrenOnly": true,
	}

	for name, tc := range map[string]struct {
		properties map[string]interface{}
		inputs     []InputDefinition
	}{
		"handle without direct children": {
			map[string]interface{}{"resolveFrom": "prompt", "parentOuId": "ou-1"}, []InputDefinition{handleInput},
		},
		"optional handle":  {directChildren, []InputDefinition{optionalHandle}},
		"both identifiers": {directChildren, []InputDefinition{idInput, handleInput}},
	} {
		suite.Run(name, func() {
			flowDef := authFlowWithOUResolver(generateUniqueHandle("ou-inputs"), tc.properties, tc.inputs...)
			suite.createFlowExpectError(flowDef, http.StatusBadRequest, "FLM-1023")
		})
	}
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_OUResolverInSignInAccepted() {
	for name, properties := range map[string]map[string]interface{}{
		"prompt with parent":      {"resolveFrom": "prompt", "parentOuId": "019d94ff-072c-7d7f-a5c5-0a638c1f62bc"},
		"prompt all without":      {"resolveFrom": "promptAll"},
		"caller strategy without": {"resolveFrom": "caller"},
	} {
		suite.Run(name, func() {
			flowDef := authFlowWithOUResolver(generateUniqueHandle("ou-sign-in"), properties)
			createdFlow := suite.createFlow(flowDef)
			suite.NotEmpty(createdFlow.ID)
			suite.deleteFlow(createdFlow.ID)
		})
	}
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_OUResolverDirectChildrenWithHandleInputAccepted() {
	properties := map[string]interface{}{
		"resolveFrom": "prompt", "parentOuId": "019d94ff-072c-7d7f-a5c5-0a638c1f62bc", "directChildrenOnly": true,
	}
	handleInput := InputDefinition{Ref: "ou_handle", Type: "TEXT_INPUT", Identifier: "ouHandle", Required: true}

	flowDef := authFlowWithOUResolver(generateUniqueHandle("ou-handle-input"), properties, handleInput)
	createdFlow := suite.createFlow(flowDef)

	suite.NotEmpty(createdFlow.ID)
	suite.deleteFlow(createdFlow.ID)
}

// authFlowNodesWithInputs returns the test authentication flow nodes with the given inputs on the
// credentials executor.
func authFlowNodesWithInputs(inputs ...InputDefinition) []NodeDefinition {
	nodes := make([]NodeDefinition, len(testAuthFlow.Nodes))
	copy(nodes, testAuthFlow.Nodes)
	for i := range nodes {
		if nodes[i].ID == "credentials_auth" {
			nodes[i].Executor = &ExecutorDefinition{Name: nodes[i].Executor.Name, Inputs: inputs}
		}
	}
	return nodes
}

// credentialsExecutorInputs returns the inputs of the credentials executor node of the flow.
func credentialsExecutorInputs(flow *CompleteFlowDefinition) []InputDefinition {
	for _, node := range flow.Nodes {
		if node.ID == "credentials_auth" && node.Executor != nil {
			return node.Executor.Inputs
		}
	}
	return nil
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_InvalidInputDefaults() {
	testCases := []struct {
		name  string
		input InputDefinition
	}{
		{
			"constant without a default",
			InputDefinition{Type: "TEXT_INPUT", Identifier: "locale", Constant: true},
		},
		{
			"default on a password input",
			InputDefinition{Type: "PASSWORD_INPUT", Identifier: "secret", DefaultValue: "x"},
		},
		{
			"default that is not a boolean",
			InputDefinition{Type: "BOOLEAN_INPUT", Identifier: "delegated", DefaultValue: "maybe"},
		},
		{
			"unknown type with a default",
			InputDefinition{Type: "UNSUPPORTED_TYPE", Identifier: "locale", DefaultValue: "en-US"},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			flowDef := FlowDefinition{
				Name:     "Invalid Input Defaults Flow",
				Handle:   generateUniqueHandle("invalid-input-defaults"),
				FlowType: "AUTHENTICATION",
				Nodes:    authFlowNodesWithInputs(tc.input),
			}

			suite.createFlowExpectError(flowDef, http.StatusBadRequest, "FLM-1024")
		})
	}
}

// promptFlowWithInput returns an authentication flow with a prompt that holds the given input.
func promptFlowWithInput(input InputDefinition) FlowDefinition {
	return FlowDefinition{
		Name:     "Prompt Default Flow",
		Handle:   generateUniqueHandle("prompt-default-flow"),
		FlowType: "AUTHENTICATION",
		Nodes: []NodeDefinition{
			{ID: "START", Type: "START", OnSuccess: "prompt"},
			{
				ID:   "prompt",
				Type: "PROMPT",
				Prompts: []PromptDefinition{{
					Inputs: []InputDefinition{input},
					Action: &ActionDefinition{Ref: "submit", NextNode: "auth_assert"},
				}},
			},
			{
				ID:        "auth_assert",
				Type:      "TASK_EXECUTION",
				Executor:  &ExecutorDefinition{Name: "AuthAssertExecutor"},
				OnSuccess: "END",
			},
			{ID: "END", Type: "END"},
		},
	}
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_PromptInputDefaultsAreKept() {
	inputs := []InputDefinition{
		{Type: "TEXT_INPUT", Identifier: "department", DefaultValue: "Computer Science"},
		{Type: "BOOLEAN_INPUT", Identifier: "newsletter", DefaultValue: "true"},
		{
			Type: "TEXT_INPUT", Identifier: "code", DefaultValue: "1234",
			Validation: []ValidationRuleDefinition{{Type: "regex", Value: "^[0-9]+$"}},
		},
	}
	flowDef := promptFlowWithInput(inputs[0])
	flowDef.Nodes[1].Prompts[0].Inputs = inputs

	created := suite.createFlow(flowDef)
	suite.trackFlow(created.ID)

	for _, flow := range []*CompleteFlowDefinition{created, suite.getFlow(created.ID)} {
		suite.Require().Len(flow.Nodes, 4)
		suite.Require().Len(flow.Nodes[1].Prompts, 1)
		suite.Equal(inputs, flow.Nodes[1].Prompts[0].Inputs)
	}
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_PromptInputWithInvalidDefaultsRejected() {
	testCases := []struct {
		name  string
		input InputDefinition
	}{
		{
			"constant with a default",
			InputDefinition{Type: "TEXT_INPUT", Identifier: "faculty", DefaultValue: "Engineering", Constant: true},
		},
		{
			"constant without a default",
			InputDefinition{Type: "TEXT_INPUT", Identifier: "faculty", Constant: true},
		},
		{
			"default on a password input",
			InputDefinition{Type: "PASSWORD_INPUT", Identifier: "secret", DefaultValue: "x"},
		},
		{
			"default that fails a validation rule",
			InputDefinition{
				Type: "TEXT_INPUT", Identifier: "code", DefaultValue: "abc",
				Validation: []ValidationRuleDefinition{{Type: "regex", Value: "^[0-9]+$"}},
			},
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			suite.createFlowExpectError(promptFlowWithInput(tc.input), http.StatusBadRequest, "FLM-1024")
		})
	}
}

func (suite *FlowMgtAPITestSuite) TestUpdateFlow_PromptConstantRejected() {
	flowDef := promptFlowWithInput(
		InputDefinition{Type: "TEXT_INPUT", Identifier: "department", DefaultValue: "Computer Science"})
	created := suite.createFlow(flowDef)
	suite.trackFlow(created.ID)

	flowDef.Nodes[1].Prompts[0].Inputs[0].Constant = true

	suite.updateFlowExpectError(created.ID, flowDef, http.StatusBadRequest, "FLM-1024")
}

// heldConstantFlow returns a flow whose prompt asks for the department and whose executor node holds the
// department as a constant when constant is true.
func heldConstantFlow(constant bool) FlowDefinition {
	flowDef := promptFlowWithInput(InputDefinition{Type: "TEXT_INPUT", Identifier: "department"})
	flowDef.Nodes[2].Executor.Inputs = []InputDefinition{
		{Type: "TEXT_INPUT", Identifier: "department", DefaultValue: "Computer Science", Constant: constant},
	}
	return flowDef
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_PromptInputHeldConstantRejected() {
	suite.createFlowExpectError(heldConstantFlow(true), http.StatusBadRequest, "FLM-1024")

	created := suite.createFlow(heldConstantFlow(false))
	suite.trackFlow(created.ID)
}

func (suite *FlowMgtAPITestSuite) TestUpdateFlow_PromptInputHeldConstantRejected() {
	created := suite.createFlow(heldConstantFlow(false))
	suite.trackFlow(created.ID)

	suite.updateFlowExpectError(created.ID, heldConstantFlow(true), http.StatusBadRequest, "FLM-1024")
}

// oneTimeUseFlow returns a flow whose prompt asks for the department, marked one time use on the prompt when
// onPrompt is true and on the executor node otherwise.
func oneTimeUseFlow(onPrompt bool) FlowDefinition {
	flowDef := promptFlowWithInput(
		InputDefinition{Type: "TEXT_INPUT", Identifier: "department", OneTimeUse: onPrompt})
	flowDef.Nodes[2].Executor.Inputs = []InputDefinition{
		{Type: "TEXT_INPUT", Identifier: "department", OneTimeUse: !onPrompt},
	}
	return flowDef
}

func (suite *FlowMgtAPITestSuite) TestCreateFlow_PromptInputOneTimeUseRejected() {
	suite.createFlowExpectError(oneTimeUseFlow(true), http.StatusBadRequest, "FLM-1024")

	created := suite.createFlow(oneTimeUseFlow(false))
	suite.trackFlow(created.ID)
}

func (suite *FlowMgtAPITestSuite) TestUpdateFlow_PromptInputOneTimeUseRejected() {
	created := suite.createFlow(oneTimeUseFlow(false))
	suite.trackFlow(created.ID)

	suite.updateFlowExpectError(created.ID, oneTimeUseFlow(true), http.StatusBadRequest, "FLM-1024")
}

func (suite *FlowMgtAPITestSuite) TestFlow_ExecutorInputDefaultsAreKept() {
	inputs := []InputDefinition{
		{Type: "TEXT_INPUT", Identifier: "locale", DefaultValue: "en-US"},
		{Type: "BOOLEAN_INPUT", Identifier: "delegated", DefaultValue: "true", Constant: true},
	}
	flowDef := FlowDefinition{
		Name:     "Input Defaults Flow",
		Handle:   generateUniqueHandle("input-defaults-flow"),
		FlowType: "AUTHENTICATION",
		Nodes:    authFlowNodesWithInputs(inputs...),
	}

	created := suite.createFlow(flowDef)
	suite.trackFlow(created.ID)
	suite.Equal(inputs, credentialsExecutorInputs(created))
	suite.Equal(inputs, credentialsExecutorInputs(suite.getFlow(created.ID)))

	updatedInputs := []InputDefinition{{Type: "TEXT_INPUT", Identifier: "locale", DefaultValue: "fr-FR", Constant: true}}
	flowDef.Nodes = authFlowNodesWithInputs(updatedInputs...)
	updated := suite.updateFlow(created.ID, flowDef)
	suite.Equal(updatedInputs, credentialsExecutorInputs(updated))
}

func (suite *FlowMgtAPITestSuite) TestGetFlow_Success() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	response := suite.getFlow(createdFlow.ID)

	suite.Equal(createdFlow.ID, response.ID)
	suite.Equal(createdFlow.Name, response.Name)
	suite.Equal(createdFlow.Handle, response.Handle)
	suite.Equal(createdFlow.FlowType, response.FlowType)
	suite.Equal(createdFlow.ActiveVersion, response.ActiveVersion)
	suite.Len(response.Nodes, len(createdFlow.Nodes))
}

func (suite *FlowMgtAPITestSuite) TestGetFlow_NotFound() {
	suite.getFlowExpectError("non-existent-id", http.StatusNotFound, "FLM-1003")
}

func (suite *FlowMgtAPITestSuite) TestListFlows_Success() {
	flow1 := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	flow2 := suite.createFlow(cloneFlowWithUniqueHandle(conditionalAuthFlow))
	defer suite.deleteFlow(flow1.ID)
	defer suite.deleteFlow(flow2.ID)

	response := suite.listFlows(nil)

	suite.GreaterOrEqual(response.TotalResults, 2)
	suite.GreaterOrEqual(response.Count, 2)
	suite.GreaterOrEqual(len(response.Flows), 2)

	foundFlow1 := false
	foundFlow2 := false
	for _, flow := range response.Flows {
		if flow.ID == flow1.ID {
			foundFlow1 = true
			suite.Equal(flow1.Name, flow.Name)
			suite.Equal(flow1.Handle, flow.Handle)
			suite.Equal(flow1.FlowType, flow.FlowType)
		}
		if flow.ID == flow2.ID {
			foundFlow2 = true
			suite.Equal(flow2.Name, flow.Name)
			suite.Equal(flow2.Handle, flow.Handle)
			suite.Equal(flow2.FlowType, flow.FlowType)
		}
	}
	suite.True(foundFlow1)
	suite.True(foundFlow2)
}

func (suite *FlowMgtAPITestSuite) TestListFlows_WithPagination() {
	response := suite.listFlows(map[string]string{
		"limit":  "2",
		"offset": "0",
	})

	suite.LessOrEqual(response.Count, 2)
	suite.NotEmpty(response.Links)
}

func (suite *FlowMgtAPITestSuite) TestListFlows_FilterByFlowType() {
	authFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	regFlow := suite.createFlow(cloneFlowWithUniqueHandle(testRegistrationFlow))
	defer suite.deleteFlow(authFlow.ID)
	defer suite.deleteFlow(regFlow.ID)

	response := suite.listFlows(map[string]string{
		"flowType": "AUTHENTICATION",
	})

	suite.GreaterOrEqual(response.TotalResults, 1)
	for _, flow := range response.Flows {
		suite.Equal("AUTHENTICATION", flow.FlowType)
	}
}

func (suite *FlowMgtAPITestSuite) TestUpdateFlow_Success() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	updatedFlow := FlowDefinition{
		Name:     "Updated Flow Name",
		Handle:   createdFlow.Handle,
		FlowType: createdFlow.FlowType,
		Nodes: []NodeDefinition{
			{
				ID:        "START",
				Type:      "START",
				OnSuccess: "updated_executor",
			},
			{
				ID:   "updated_executor",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "CredentialsAuthExecutor",
				},
				OnSuccess: "auth_assert",
			},
			{
				ID:   "auth_assert",
				Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{
					Name: "AuthAssertExecutor",
				},
				OnSuccess: "END",
			},
			{
				ID:   "END",
				Type: "END",
			},
		},
	}

	response := suite.updateFlow(createdFlow.ID, updatedFlow)

	suite.Equal(createdFlow.ID, response.ID)
	suite.Equal(updatedFlow.Name, response.Name)
	suite.NotEmpty(response.Handle)
	suite.Equal(updatedFlow.FlowType, response.FlowType)
	suite.Equal(2, response.ActiveVersion)
	suite.Len(response.Nodes, len(updatedFlow.Nodes))
}

func (suite *FlowMgtAPITestSuite) TestUpdateFlow_ChangeFlowType() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	updatedFlow := FlowDefinition{
		Name:     "Updated Flow",
		Handle:   createdFlow.Handle,
		FlowType: "REGISTRATION",
		Nodes:    testRegistrationFlow.Nodes,
	}

	suite.updateFlowExpectError(createdFlow.ID, updatedFlow, http.StatusBadRequest, "FLM-1012")
}

func (suite *FlowMgtAPITestSuite) TestUpdateFlow_NotFound() {
	updatedFlow := FlowDefinition{
		Name:     "Updated Flow",
		Handle:   "updated-flow",
		FlowType: "AUTHENTICATION",
		Nodes:    testAuthFlow.Nodes,
	}

	suite.updateFlowExpectError("non-existent-id", updatedFlow, http.StatusNotFound, "FLM-1003")
}

func (suite *FlowMgtAPITestSuite) TestDeleteFlow_Success() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.deleteFlow(createdFlow.ID)
	suite.getFlowExpectError(createdFlow.ID, http.StatusNotFound, "FLM-1003")
}

func (suite *FlowMgtAPITestSuite) TestDeleteFlow_NotFound() {
	suite.deleteFlowExpectStatus("non-existent-id", http.StatusNoContent)
}

func (suite *FlowMgtAPITestSuite) TestListFlowVersions_Success() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	updatedFlow := FlowDefinition{
		Name:     "Updated Flow V2",
		Handle:   createdFlow.Handle,
		FlowType: createdFlow.FlowType,
		Nodes:    testAuthFlow.Nodes,
	}
	suite.updateFlow(createdFlow.ID, updatedFlow)
	updatedFlow.Name = "Updated Flow V3"
	suite.updateFlow(createdFlow.ID, updatedFlow)

	response := suite.listFlowVersions(createdFlow.ID)

	suite.Equal(3, response.TotalVersions)
	suite.Len(response.Versions, 3)

	activeVersionCount := 0
	for _, version := range response.Versions {
		suite.GreaterOrEqual(version.Version, 1)
		suite.LessOrEqual(version.Version, 3)
		suite.NotEmpty(version.CreatedAt)
		if version.IsActive {
			activeVersionCount++
			suite.Equal(3, version.Version)
		}
	}
	suite.Equal(1, activeVersionCount)
}

func (suite *FlowMgtAPITestSuite) TestListFlowVersions_VersionHistoryLimit() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)

	// Create multiple versions to exceed the limit (configured as 3)
	for i := 2; i <= 5; i++ {
		updatedFlow := FlowDefinition{
			Name:     fmt.Sprintf("Updated Flow V%d", i),
			Handle:   createdFlow.Handle,
			FlowType: createdFlow.FlowType,
			Nodes:    testAuthFlow.Nodes,
		}
		suite.updateFlow(createdFlow.ID, updatedFlow)
	}

	response := suite.listFlowVersions(createdFlow.ID)

	// Should only keep the most recent 3 versions (versions 3, 4, 5)
	suite.Equal(3, response.TotalVersions)
	suite.Len(response.Versions, 3)

	versions := make(map[int]bool)
	for _, version := range response.Versions {
		versions[version.Version] = true
		suite.GreaterOrEqual(version.Version, 3)
		suite.LessOrEqual(version.Version, 5)
	}
	suite.True(versions[3])
	suite.True(versions[4])
	suite.True(versions[5])

	// Verify version 5 is active
	activeVersionCount := 0
	for _, version := range response.Versions {
		if version.IsActive {
			activeVersionCount++
			suite.Equal(5, version.Version)
		}
	}
	suite.Equal(1, activeVersionCount)
}

func (suite *FlowMgtAPITestSuite) TestGetFlowVersion_Success() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	updatedFlow := FlowDefinition{
		Name:     "Updated Flow V2",
		Handle:   createdFlow.Handle,
		FlowType: createdFlow.FlowType,
		Nodes:    testAuthFlow.Nodes,
	}
	suite.updateFlow(createdFlow.ID, updatedFlow)

	response := suite.getFlowVersion(createdFlow.ID, 1)

	suite.Equal(createdFlow.ID, response.ID)
	suite.Equal("Updated Flow V2", response.Name)
	suite.NotEmpty(response.Handle)
	suite.Equal(1, response.Version)
	suite.False(response.IsActive)
	suite.Len(response.Nodes, len(testAuthFlow.Nodes))
}

func (suite *FlowMgtAPITestSuite) TestGetFlowVersion_ActiveVersion() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)

	response := suite.getFlowVersion(createdFlow.ID, 1)

	suite.Equal(createdFlow.ID, response.ID)
	suite.NotEmpty(response.Handle)
	suite.Equal(1, response.Version)
	suite.True(response.IsActive)
}

func (suite *FlowMgtAPITestSuite) TestGetFlowVersion_NotFound() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)

	suite.getFlowVersionExpectError(createdFlow.ID, 999, http.StatusNotFound, "FLM-1008")
}

func (suite *FlowMgtAPITestSuite) TestRestoreFlowVersion_Success() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	updatedFlow := FlowDefinition{
		Name:     "Updated Flow V2",
		Handle:   createdFlow.Handle,
		FlowType: createdFlow.FlowType,
		Nodes:    testAuthFlow.Nodes,
	}
	suite.updateFlow(createdFlow.ID, updatedFlow)
	updatedFlow.Name = "Updated Flow V3"
	suite.updateFlow(createdFlow.ID, updatedFlow)

	response := suite.restoreFlowVersion(createdFlow.ID, 1)

	suite.Equal(createdFlow.ID, response.ID)
	suite.Equal(4, response.ActiveVersion)
	suite.Equal("Updated Flow V3", response.Name)
	suite.NotEmpty(response.Handle)

	versions := suite.listFlowVersions(createdFlow.ID)
	suite.Equal(3, versions.TotalVersions)
	for _, version := range versions.Versions {
		if version.Version == 4 {
			suite.True(version.IsActive)
		} else {
			suite.False(version.IsActive)
		}
	}
}

func (suite *FlowMgtAPITestSuite) TestRestoreFlowVersion_InvalidVersion() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	restoreReq := RestoreVersionRequest{Version: 0}

	suite.restoreFlowVersionExpectError(createdFlow.ID, restoreReq, http.StatusBadRequest, "FLM-1009")
}

func (suite *FlowMgtAPITestSuite) TestRestoreFlowVersion_VersionNotFound() {
	createdFlow := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(createdFlow.ID)
	restoreReq := RestoreVersionRequest{Version: 999}

	suite.restoreFlowVersionExpectError(createdFlow.ID, restoreReq, http.StatusNotFound, "FLM-1008")
}

func (suite *FlowMgtAPITestSuite) TestRestoreFlowVersion_CalledFlowDeleted() {
	firstLogin := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	secondLogin := suite.createFlow(cloneFlowWithUniqueHandle(testAuthFlow))
	suite.trackFlow(secondLogin.ID)
	deviceFlow := FlowDefinition{
		Name:     "Device Grant Flow",
		Handle:   generateUniqueHandle("restore-device-grant"),
		FlowType: "DEVICE_GRANT",
		Nodes: []NodeDefinition{
			{ID: "start", Type: "START", OnSuccess: "verify_user_code"},
			{ID: "verify_user_code", Type: "TASK_EXECUTION",
				Executor: &ExecutorDefinition{Name: "DeviceCodeExecutor"}, OnSuccess: "call_authentication"},
			{ID: "call_authentication", Type: "CALL",
				Flow: &FlowReferenceDefinition{Ref: firstLogin.ID}, OnSuccess: "end"},
			{ID: "end", Type: "END"},
		},
	}
	created := suite.createFlow(deviceFlow)
	suite.trackFlow(created.ID)
	deviceFlow.Nodes[2].Flow.Ref = secondLogin.ID
	suite.updateFlow(created.ID, deviceFlow)
	suite.deleteFlow(firstLogin.ID)

	suite.restoreFlowVersionExpectError(created.ID, RestoreVersionRequest{Version: 1},
		http.StatusBadRequest, "FLM-1025")
	suite.Equal(2, suite.getFlow(created.ID).ActiveVersion)
}

func (suite *FlowMgtAPITestSuite) TestRestoreFlowVersion_FlowNotFound() {
	restoreReq := RestoreVersionRequest{Version: 1}

	suite.restoreFlowVersionExpectError("non-existent-id", restoreReq, http.StatusNotFound, "FLM-1003")
}

// AttributeVerificationExecutor must prepare and record in the same flow, in any flow type: a flow
// with one mode and not the other is rejected with the companion error naming the executor and the
// missing mode, while the shipped self flow, and a copy of it without the executor, save.
func (suite *FlowMgtAPITestSuite) TestCreateFlow_AttributeVerificationModesArePaired() {
	flowID, err := testutils.GetFlowIDByHandle("default-self-attribute-verification-flow", "SELF")
	suite.Require().NoError(err, "the self attribute verification flow must ship")
	shipped, err := testutils.GetFlow(flowID)
	suite.Require().NoError(err)
	shipped.Name = "Shipped Copy"
	shipped.Handle = generateUniqueHandle("shipped-copy")
	copyID, err := testutils.CreateFlow(shipped)
	suite.Require().NoError(err, "precondition: the shipped definition saves")
	suite.trackFlow(copyID)

	testCases := []struct {
		name        string
		flow        testutils.Flow
		missingMode string
	}{
		{
			name:        "Self flow without the prepare mode",
			flow:        withoutFlowNodes(suite.T(), shipped, "prepare_verification"),
			missingMode: "prepare",
		},
		{
			name:        "Self flow without the record mode",
			flow:        withoutFlowNodes(suite.T(), shipped, "record_verification"),
			missingMode: "record",
		},
		{
			name:        "Authentication flow with only the prepare mode",
			flow:        signInWithVerificationModes("prepare"),
			missingMode: "record",
		},
		{
			name:        "Authentication flow with only the record mode",
			flow:        signInWithVerificationModes("record"),
			missingMode: "prepare",
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			tc.flow.Name = "Unpaired " + tc.name
			tc.flow.Handle = generateUniqueHandle("unpaired")

			status, respBody := suite.postFlow(tc.flow)

			suite.Require().Equal(http.StatusBadRequest, status, "%s", respBody)
			var errorResp struct {
				Code        string `json:"code"`
				Description struct {
					Key          string            `json:"key"`
					DefaultValue string            `json:"defaultValue"`
					Params       map[string]string `json:"params"`
				} `json:"description"`
			}
			suite.Require().NoError(json.Unmarshal(respBody, &errorResp))
			suite.Equal("FLM-1023", errorResp.Code)
			suite.Equal("error.flowmgtservice.companion_executor_missing_description",
				errorResp.Description.Key, "%s", respBody)
			suite.Equal(map[string]string{"executorName": "AttributeVerificationExecutor",
				"companionExecutorName": "AttributeVerificationExecutor", "companionExecutorMode": tc.missingMode},
				errorResp.Description.Params, "the error must name the missing executor and mode: %s", respBody)
			suite.Contains(errorResp.Description.DefaultValue, "in mode '"+tc.missingMode+"'",
				"the message must show the missing mode: %s", respBody)
		})
	}

	suite.Run("Self flow without the executor", func() {
		flow := withoutFlowNodes(suite.T(), shipped, "prepare_verification", "record_verification")
		flow.Name = "Self Flow Without Verification"
		flow.Handle = generateUniqueHandle("no-verification")

		createdID, err := testutils.CreateFlow(flow)

		suite.Require().NoError(err, "no flow type requires the executor")
		suite.trackFlow(createdID)
	})
}

// On a prepare node, an attribute of owner names the agent owner, which only an administrator-initiated flow can
// verify: any other flow type that fixes it there is refused with FLM-1023, naming the node, while the shipped
// agent owner flow, and a self flow fixing a user attribute, save.
func (suite *FlowMgtAPITestSuite) TestCreateFlow_AgentOwnerVerificationOnlyInAdministratorInitiatedFlows() {
	selfID, err := testutils.GetFlowIDByHandle("default-self-attribute-verification-flow", "SELF")
	suite.Require().NoError(err, "the self attribute verification flow must ship")
	shippedSelf, err := testutils.GetFlow(selfID)
	suite.Require().NoError(err)

	for name, tc := range map[string]struct {
		flow   testutils.Flow
		nodeID string
	}{
		"Self flow fixing the agent owner": {
			flow: withPrepareAttribute(suite.T(), shippedSelf, "owner"), nodeID: "prepare_verification"},
		"Authentication flow fixing the agent owner": {
			flow:   withPrepareAttribute(suite.T(), signInWithVerificationModes("prepare", "record"), "owner"),
			nodeID: "verification_0"},
	} {
		suite.Run(name, func() {
			tc.flow.Name = name
			tc.flow.Handle = generateUniqueHandle("owner-outside-admin")

			status, respBody := suite.postFlow(tc.flow)

			suite.Require().Equal(http.StatusBadRequest, status, "%s", respBody)
			var errorResp struct {
				Code        string `json:"code"`
				Description struct {
					Key    string            `json:"key"`
					Params map[string]string `json:"params"`
				} `json:"description"`
			}
			suite.Require().NoError(json.Unmarshal(respBody, &errorResp))
			suite.Equal("FLM-1023", errorResp.Code)
			suite.Equal("error.flowmgtservice.agent_owner_verification_flow_type_description",
				errorResp.Description.Key, "%s", respBody)
			suite.Equal(tc.nodeID, errorResp.Description.Params["nodeID"], "%s", respBody)
		})
	}

	suite.Run("Administrator-initiated agent owner flow", func() {
		ownerID, err := testutils.GetFlowIDByHandle("default-admin-agent-owner-verification-flow", "ADMIN_INITIATED")
		suite.Require().NoError(err, "the agent owner verification flow must ship")
		owner, err := testutils.GetFlow(ownerID)
		suite.Require().NoError(err)
		owner.Name = "Agent Owner Verification Copy"
		owner.Handle = generateUniqueHandle("owner-copy")

		createdID, err := testutils.CreateFlow(owner)

		suite.Require().NoError(err, "an administrator-initiated flow may verify the agent owner")
		suite.trackFlow(createdID)
	})

	suite.Run("Self flow fixing a user attribute", func() {
		flow := withPrepareAttribute(suite.T(), shippedSelf, "email")
		flow.Name = "Self Flow Fixing Email"
		flow.Handle = generateUniqueHandle("self-email")

		createdID, err := testutils.CreateFlow(flow)

		suite.Require().NoError(err, "any flow type may fix a user attribute")
		suite.trackFlow(createdID)
	})
}

// withPrepareAttribute returns a copy of the flow whose AttributeVerificationExecutor prepare nodes fix the
// attribute they verify with a constant input. The flow passed in is left as it was.
func withPrepareAttribute(t *testing.T, flow testutils.Flow, attribute string) testutils.Flow {
	t.Helper()

	copied := withoutFlowNodes(t, flow)
	nodes, ok := copied.Nodes.([]interface{})
	if !ok {
		t.Fatalf("unexpected flow nodes type %T", copied.Nodes)
	}
	for _, item := range nodes {
		node, _ := item.(map[string]interface{})
		executor, _ := node["executor"].(map[string]interface{})
		if executor["name"] != "AttributeVerificationExecutor" || executor["mode"] != "prepare" {
			continue
		}
		executor["inputs"] = []interface{}{map[string]interface{}{
			"identifier": "attribute", "type": "TEXT_INPUT", "required": true,
			"defaultValue": attribute, "constant": true,
		}}
	}
	return copied
}

// postFlow posts a flow definition and returns the status and body.
func (suite *FlowMgtAPITestSuite) postFlow(flow testutils.Flow) (int, []byte) {
	body, err := json.Marshal(flow)
	suite.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testServerURL+flowsEndpoint, bytes.NewReader(body))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	return resp.StatusCode, respBody
}

// signInWithVerificationModes is an authentication flow with an AttributeVerificationExecutor node in
// each mode given.
func signInWithVerificationModes(modes ...string) testutils.Flow {
	nodes := []interface{}{map[string]interface{}{"id": "start", "type": "START", "onSuccess": "verification_0"}}
	for i, mode := range modes {
		next := fmt.Sprintf("verification_%d", i+1)
		if i == len(modes)-1 {
			next = "auth_assert"
		}
		nodes = append(nodes, map[string]interface{}{
			"id":        fmt.Sprintf("verification_%d", i),
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "AttributeVerificationExecutor", "mode": mode},
			"onSuccess": next,
		})
	}
	nodes = append(nodes,
		map[string]interface{}{
			"id":        "auth_assert",
			"type":      "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
			"onSuccess": "end",
		},
		map[string]interface{}{"id": "end", "type": "END"},
	)
	return testutils.Flow{FlowType: "AUTHENTICATION", Nodes: nodes}
}

// withoutFlowNodes returns a copy of the flow with each node removed in turn, as withoutFlowNode does.
// The flow passed in is left as it was.
func withoutFlowNodes(t *testing.T, flow testutils.Flow, nodeIDs ...string) testutils.Flow {
	t.Helper()

	encoded, err := json.Marshal(flow)
	if err != nil {
		t.Fatalf("failed to copy the flow: %v", err)
	}
	var copied testutils.Flow
	if err := json.Unmarshal(encoded, &copied); err != nil {
		t.Fatalf("failed to copy the flow: %v", err)
	}
	for _, nodeID := range nodeIDs {
		copied = withoutFlowNode(t, copied, nodeID)
	}
	return copied
}

// withoutFlowNode returns the flow with one node removed and every reference to it, such as a
// predecessor's onSuccess or an action's next node, pointed at its successor.
func withoutFlowNode(t *testing.T, flow testutils.Flow, nodeID string) testutils.Flow {
	t.Helper()

	nodes, ok := flow.Nodes.([]interface{})
	if !ok {
		t.Fatalf("unexpected flow nodes type %T", flow.Nodes)
	}
	successor := ""
	kept := make([]interface{}, 0, len(nodes))
	for _, item := range nodes {
		node, ok := item.(map[string]interface{})
		if !ok {
			t.Fatalf("unexpected flow node type %T", item)
		}
		if node["id"] == nodeID {
			successor, _ = node["onSuccess"].(string)
			continue
		}
		kept = append(kept, node)
	}
	if successor == "" {
		t.Fatalf("flow has no node %s with a successor", nodeID)
	}
	for i, node := range kept {
		kept[i] = repointFlowReferences(node, nodeID, successor)
	}
	flow.Nodes = kept
	return flow
}

// repointFlowReferences replaces every string equal to from with to, at any depth.
func repointFlowReferences(value interface{}, from, to string) interface{} {
	switch v := value.(type) {
	case string:
		if v == from {
			return to
		}
	case map[string]interface{}:
		for key, item := range v {
			v[key] = repointFlowReferences(item, from, to)
		}
	case []interface{}:
		for i, item := range v {
			v[i] = repointFlowReferences(item, from, to)
		}
	}
	return value
}

// Helper methods for API interactions

func (suite *FlowMgtAPITestSuite) createFlow(flowDef FlowDefinition) *CompleteFlowDefinition {
	body, _ := json.Marshal(withOwner(flowDef))
	req, _ := http.NewRequest(http.MethodPost, testServerURL+flowsEndpoint, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusCreated, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response CompleteFlowDefinition
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) createFlowExpectError(
	flowDef FlowDefinition, expectedStatus int, expectedCode string) {
	body, _ := json.Marshal(withOwner(flowDef))
	req, _ := http.NewRequest(http.MethodPost, testServerURL+flowsEndpoint, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(expectedStatus, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var errorResp ErrorResponse
	err = json.Unmarshal(bodyBytes, &errorResp)
	suite.NoError(err)
	suite.Equal(expectedCode, errorResp.Code)
}

func (suite *FlowMgtAPITestSuite) getFlow(flowID string) *CompleteFlowDefinition {
	req, _ := http.NewRequest(http.MethodGet, testServerURL+flowsEndpoint+"/"+flowID, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response CompleteFlowDefinition
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) getFlowExpectError(flowID string, expectedStatus int, expectedCode string) {
	req, _ := http.NewRequest(http.MethodGet, testServerURL+flowsEndpoint+"/"+flowID, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(expectedStatus, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var errorResp ErrorResponse
	err = json.Unmarshal(bodyBytes, &errorResp)
	suite.NoError(err)
	suite.Equal(expectedCode, errorResp.Code)
}

func (suite *FlowMgtAPITestSuite) listFlows(params map[string]string) *FlowListResponse {
	reqURL := testServerURL + flowsEndpoint
	if len(params) > 0 {
		query := ""
		for k, v := range params {
			if query != "" {
				query += "&"
			}
			query += fmt.Sprintf("%s=%s", k, v)
		}
		if query != "" {
			reqURL += "?" + query
		}
	}

	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response FlowListResponse
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) updateFlow(flowID string, flowDef FlowDefinition) *CompleteFlowDefinition {
	body, _ := json.Marshal(flowDef)
	req, _ := http.NewRequest(http.MethodPut, testServerURL+flowsEndpoint+"/"+flowID, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response CompleteFlowDefinition
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) updateFlowExpectError(
	flowID string, flowDef FlowDefinition, expectedStatus int, expectedCode string) {
	body, _ := json.Marshal(flowDef)
	req, _ := http.NewRequest(http.MethodPut, testServerURL+flowsEndpoint+"/"+flowID, bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(expectedStatus, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var errorResp ErrorResponse
	err = json.Unmarshal(bodyBytes, &errorResp)
	suite.NoError(err)
	suite.Equal(expectedCode, errorResp.Code)
}

func (suite *FlowMgtAPITestSuite) deleteFlow(flowID string) {
	req, _ := http.NewRequest(http.MethodDelete, testServerURL+flowsEndpoint+"/"+flowID, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusNoContent, resp.StatusCode)
}

func (suite *FlowMgtAPITestSuite) deleteFlowExpectStatus(flowID string, expectedStatus int) {
	req, _ := http.NewRequest(http.MethodDelete, testServerURL+flowsEndpoint+"/"+flowID, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(expectedStatus, resp.StatusCode)
}

func (suite *FlowMgtAPITestSuite) listFlowVersions(flowID string) *FlowVersionListResponse {
	req, _ := http.NewRequest(http.MethodGet, testServerURL+flowsEndpoint+"/"+flowID+"/versions", nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response FlowVersionListResponse
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) getFlowVersion(flowID string, version int) *FlowVersion {
	reqURL := fmt.Sprintf("%s%s/%s/versions/%d", testServerURL, flowsEndpoint, flowID, version)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response FlowVersion
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) getFlowVersionExpectError(
	flowID string, version int, expectedStatus int, expectedCode string) {
	reqURL := fmt.Sprintf("%s%s/%s/versions/%d", testServerURL, flowsEndpoint, flowID, version)
	req, _ := http.NewRequest(http.MethodGet, reqURL, nil)

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(expectedStatus, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var errorResp ErrorResponse
	err = json.Unmarshal(bodyBytes, &errorResp)
	suite.NoError(err)
	suite.Equal(expectedCode, errorResp.Code)
}

func (suite *FlowMgtAPITestSuite) restoreFlowVersion(flowID string, version int) *CompleteFlowDefinition {
	restoreReq := RestoreVersionRequest{Version: version}
	body, _ := json.Marshal(restoreReq)
	req, _ := http.NewRequest(http.MethodPost, testServerURL+flowsEndpoint+"/"+flowID+"/restore",
		bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(http.StatusOK, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var response CompleteFlowDefinition
	err = json.Unmarshal(bodyBytes, &response)
	suite.NoError(err)

	return &response
}

func (suite *FlowMgtAPITestSuite) restoreFlowVersionExpectError(
	flowID string, restoreReq RestoreVersionRequest, expectedStatus int, expectedCode string) {
	body, _ := json.Marshal(restoreReq)
	req, _ := http.NewRequest(http.MethodPost, testServerURL+flowsEndpoint+"/"+flowID+"/restore",
		bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")

	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	suite.NoError(err)
	defer resp.Body.Close()

	suite.Equal(expectedStatus, resp.StatusCode)

	bodyBytes, _ := io.ReadAll(resp.Body)
	var errorResp ErrorResponse
	err = json.Unmarshal(bodyBytes, &errorResp)
	suite.NoError(err)
	suite.Equal(expectedCode, errorResp.Code)
}

// ouResolverSessionFlow returns an authentication flow with Check SSO Session, then Resolve OU between the sign-in
// step and Save/Load Session, or after Save/Load Session when resolverAfterSession is set.
func ouResolverSessionFlow(handle string, resolverAfterSession bool) map[string]interface{} {
	first, second := "resolve_ou", "session"
	if resolverAfterSession {
		first, second = second, first
	}
	nodes := map[string]map[string]interface{}{
		"resolve_ou": {
			"id":         "resolve_ou",
			"type":       "TASK_EXECUTION",
			"executor":   map[string]interface{}{"name": "OUResolverExecutor"},
			"properties": map[string]interface{}{"resolveFrom": "prompt", "parentOuId": "ou-1"},
		},
		"session": {"id": "session", "type": "TASK_EXECUTION", "executor": map[string]interface{}{"name": "SessionExecutor"}},
	}
	nodes[first]["onSuccess"] = second
	nodes[second]["onSuccess"] = "auth_assert"
	credentialInputs := []map[string]interface{}{
		{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"ref": "input_002", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
	}
	return map[string]interface{}{
		"name":     "OU Resolver Placement Flow",
		"handle":   handle,
		"flowType": "AUTHENTICATION",
		"nodes": []map[string]interface{}{
			{"id": "START", "type": "START", "onSuccess": "sso_check"},
			{
				"id":         "sso_check",
				"type":       "TASK_EXECUTION",
				"executor":   map[string]interface{}{"name": "SSOCheckExecutor"},
				"properties": map[string]interface{}{"checkpointRef": "session"},
				"onSuccess":  "session",
				"onFailure":  "prompt_credentials",
			},
			{
				"id":   "prompt_credentials",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": credentialInputs,
						"action": map[string]interface{}{"ref": "action_001", "nextNode": "credentials_auth"},
					},
				},
			},
			{
				"id":        "credentials_auth",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "CredentialsAuthExecutor", "inputs": credentialInputs},
				"onSuccess": first,
			},
			nodes[first],
			nodes[second],
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "END",
			},
			{"id": "END", "type": "END"},
		},
	}
}

// sendFlow sends a flow definition to the flow management API and returns the status and body.
func (suite *FlowMgtAPITestSuite) sendFlow(method, path string, flow map[string]interface{}) (int, []byte) {
	body, err := json.Marshal(flow)
	suite.Require().NoError(err)
	req, err := http.NewRequest(method, testServerURL+path, bytes.NewBuffer(body))
	suite.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	suite.Require().NoError(err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	suite.Require().NoError(err)
	return resp.StatusCode, raw
}

// requireFlowRefusal checks that a flow definition was refused with the error code.
func (suite *FlowMgtAPITestSuite) requireFlowRefusal(status int, raw []byte, code string) {
	suite.Require().Equal(http.StatusBadRequest, status, string(raw))
	var refusal struct {
		Code string `json:"code"`
	}
	suite.Require().NoError(json.Unmarshal(raw, &refusal))
	suite.Equal(code, refusal.Code, string(raw))
}

// TestOUResolverAfterSessionIsRefused verifies that an authentication flow where Resolve OU can run after
// Save/Load Session is refused on create and on update, while Resolve OU between the sign-in step and
// Save/Load Session is accepted.
func (suite *FlowMgtAPITestSuite) TestOUResolverAfterSessionIsRefused() {
	ouID, err := testutils.DefaultOUID()
	suite.Require().NoError(err)
	between := ouResolverSessionFlow(generateUniqueHandle("ou-resolver-between"), false)
	between["ouId"] = ouID
	status, raw := suite.sendFlow(http.MethodPost, flowsEndpoint, between)
	suite.Require().Equal(http.StatusCreated, status, "Resolve OU before Save/Load Session is accepted: %s",
		string(raw))
	var created CompleteFlowDefinition
	suite.Require().NoError(json.Unmarshal(raw, &created))
	suite.trackFlow(created.ID)

	after := ouResolverSessionFlow(generateUniqueHandle("ou-resolver-after"), true)
	after["ouId"] = ouID
	status, raw = suite.sendFlow(http.MethodPost, flowsEndpoint, after)
	suite.requireFlowRefusal(status, raw, "FLM-1044")

	moved := ouResolverSessionFlow(created.Handle, true)
	status, raw = suite.sendFlow(http.MethodPut, flowsEndpoint+"/"+created.ID, moved)
	suite.requireFlowRefusal(status, raw, "FLM-1044")
	suite.Equal(1, suite.getFlow(created.ID).ActiveVersion, "the refused update leaves the flow as it was")
}
