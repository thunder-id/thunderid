// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/executor"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/flow/interceptor"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/flow/executormock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/interceptormock"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// minimalValidNodes returns a minimal valid 3-node flow: START -> TASK_EXECUTION -> END.
func minimalValidNodes() []providers.NodeDefinition {
	return []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "test-executor"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
}

// minimalValidFlow returns a minimal valid FlowDefinition.
func minimalValidFlow() *FlowDefinition {
	return &FlowDefinition{
		Handle:   "test-flow",
		Name:     "Test Flow",
		FlowType: providers.FlowTypeRecovery,
		Nodes:    minimalValidNodes(),
	}
}

// deviceGrantValidationNodes returns a Device Grant flow with code entry before Authentication.
func deviceGrantValidationNodes() []providers.NodeDefinition {
	return []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "verify"},
		{
			ID: "verify", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "DeviceCodeExecutor"},
			OnSuccess: "call", OnIncomplete: "prompt",
		},
		{
			ID: "prompt", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{{Action: &providers.ActionDefinition{NextNode: "verify"}}},
		},
		{
			ID: "call", Type: string(common.NodeTypeCall), OnSuccess: "end",
			Flow: &providers.FlowReferenceDefinition{Ref: "authentication-flow-id"},
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
}

// cibaCallNodeID is the ID of the Call node in the CIBA validation fixture.
const cibaCallNodeID = "call"

func cibaValidationNodes() []providers.NodeDefinition {
	return []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "verify"},
		{
			ID: "verify", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "InviteExecutor", Mode: "verify"},
			OnSuccess: "approve", OnIncomplete: "prompt",
		},
		{
			ID: "prompt", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{{Action: &providers.ActionDefinition{NextNode: "verify"}}},
		},
		{
			ID: "approve", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{{Action: &providers.ActionDefinition{NextNode: "call"}}},
		},
		{
			ID: "call", Type: string(common.NodeTypeCall), OnSuccess: "end",
			Flow: &providers.FlowReferenceDefinition{Ref: "authentication-flow-id"},
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
}

// ---------------------------------------------------------------------------
// ValidatorTestSuite
// ---------------------------------------------------------------------------

type ValidatorTestSuite struct {
	suite.Suite
	v                       *flowValidator
	mockExecutorRegistry    *executormock.ExecutorRegistryInterfaceMock
	mockInterceptorRegistry *interceptormock.InterceptorRegistryInterfaceMock
	mockGraphBuilder        *graphBuilderInterfaceMock
	mockConnections         *httpConnectionProviderMock
	mockGroups              *groupProviderMock
	mockRoles               *roleProviderMock
}

func TestValidatorTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatorTestSuite))
}

func (s *ValidatorTestSuite) SetupTest() {
	s.mockExecutorRegistry = executormock.NewExecutorRegistryInterfaceMock(s.T())
	s.mockInterceptorRegistry = interceptormock.NewInterceptorRegistryInterfaceMock(s.T())
	s.mockGraphBuilder = newGraphBuilderInterfaceMock(s.T())
	s.mockConnections = newHttpConnectionProviderMock(s.T())
	s.mockGroups = newGroupProviderMock(s.T())
	s.mockRoles = newRoleProviderMock(s.T())
	s.v = newFlowValidator(s.mockExecutorRegistry, s.mockInterceptorRegistry, s.mockGraphBuilder,
		s.mockConnections, nil, s.mockGroups, s.mockRoles)
}

// ---------------------------------------------------------------------------
// isValidHandleFormat
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestIsValidHandleFormat_ValidHandles() {
	valid := []string{
		"a",
		"z",
		"0",
		"9",
		"abc",
		"basic-login",
		"basic_login",
		"my-flow-123",
		"a1b2c3",
	}
	for _, h := range valid {
		s.True(isValidHandleFormat(h), "expected %q to be valid", h)
	}
}

func (s *ValidatorTestSuite) TestIsValidHandleFormat_InvalidHandles() {
	invalid := []string{
		"",
		"-start",
		"end-",
		"_start",
		"start_",
		"Has-Upper",
		"with space",
		"with.dot",
		"with@symbol",
	}
	for _, h := range invalid {
		s.False(isValidHandleFormat(h), "expected %q to be invalid", h)
	}
}

// ---------------------------------------------------------------------------
// isValidFlowType
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestIsValidFlowType_ValidTypes() {
	valid := []providers.FlowType{
		providers.FlowTypeAuthentication,
		providers.FlowTypeRegistration,
		providers.FlowTypeUserOnboarding,
		providers.FlowTypeRecovery,
		providers.FlowTypeSignOut,
		providers.FlowTypeAdministration,
	}
	for _, ft := range valid {
		s.True(isValidFlowType(ft), "expected %q to be valid", ft)
	}
}

func (s *ValidatorTestSuite) TestIsValidFlowType_InvalidTypes() {
	invalid := []providers.FlowType{
		"",
		"UNKNOWN",
		"authentication",
	}
	for _, ft := range invalid {
		s.False(isValidFlowType(ft), "expected %q to be invalid", ft)
	}
}

// ---------------------------------------------------------------------------
// validateMetadata
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateMetadata_NilFlowDef() {
	err := s.v.validateMetadata(nil, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidRequestFormat.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_MissingHandle() {
	fd := minimalValidFlow()
	fd.Handle = ""
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorMissingFlowHandle.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_InvalidHandleFormat() {
	fd := minimalValidFlow()
	fd.Handle = "-invalid"
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowHandleFormat.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_MissingName() {
	fd := minimalValidFlow()
	fd.Name = ""
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorMissingFlowName.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_InvalidFlowType() {
	fd := minimalValidFlow()
	fd.FlowType = "UNKNOWN"
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowType.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_InvalidIDFormat() {
	fd := minimalValidFlow()
	fd.ID = "not-a-uuid"
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowIDFormat.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_ValidID() {
	fd := minimalValidFlow()
	fd.ID = "550e8400-e29b-41d4-a716-446655440000"
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateMetadata_TooFewNodes_One() {
	fd := minimalValidFlow()
	fd.Nodes = []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart)},
	}
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_TooFewNodes_Two() {
	fd := minimalValidFlow()
	fd.Nodes = []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart)},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateMetadata(fd, isValidFlowType)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateMetadata_Valid() {
	err := s.v.validateMetadata(minimalValidFlow(), isValidFlowType)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// buildNodeIndex
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestBuildNodeIndex_DuplicateID() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart)},
		{ID: "start", Type: string(common.NodeTypeEnd)},
	}
	_, err := buildNodeIndex(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestBuildNodeIndex_UniqueIDs() {
	nodes := minimalValidNodes()
	index, err := buildNodeIndex(nodes)
	s.Nil(err)
	s.Len(index, 3)
}

// ---------------------------------------------------------------------------
// validateNodeTypesAndCardinality
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateNodeTypesAndCardinality_InvalidType() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: "INVALID"},
	}
	err := s.v.validateNodeTypesAndCardinality(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodeTypesAndCardinality_MissingStart() {
	nodes := []providers.NodeDefinition{
		{ID: "task", Type: string(common.NodeTypeTaskExecution)},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateNodeTypesAndCardinality(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodeTypesAndCardinality_DuplicateStart() {
	nodes := []providers.NodeDefinition{
		{ID: "start1", Type: string(common.NodeTypeStart)},
		{ID: "start2", Type: string(common.NodeTypeStart)},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateNodeTypesAndCardinality(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodeTypesAndCardinality_MissingEnd() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart)},
		{ID: "task", Type: string(common.NodeTypeTaskExecution)},
	}
	err := s.v.validateNodeTypesAndCardinality(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodeTypesAndCardinality_DuplicateEnd() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart)},
		{ID: "end1", Type: string(common.NodeTypeEnd)},
		{ID: "end2", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateNodeTypesAndCardinality(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodeTypesAndCardinality_Valid() {
	err := s.v.validateNodeTypesAndCardinality(minimalValidNodes())
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateNodeReferences
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateNodeReferences_InvalidOnSuccess() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	refs := []nodeReference{
		{sourceNodeID: "start", targetNodeID: "nonexistent", fieldName: "onSuccess"},
	}
	err := s.v.validateNodeReferences(refs, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeReference.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodeReferences_Valid() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	refs := collectAllNodeReferences(nodes)
	err := s.v.validateNodeReferences(refs, index)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateReachability
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateReachability_OrphanedNode() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
		// orphan: not reachable from start
		{ID: "orphan", Type: string(common.NodeTypePrompt), Next: "end"},
	}
	err := s.v.validateReachability(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateReachability_AllReachable() {
	err := s.v.validateReachability(minimalValidNodes())
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateTermination
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateTermination_CycleWithNoPathToEnd() {
	// start -> a -> b -> a (cycle, no path to end)
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "a"},
		{
			ID: "a", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess: "b",
		},
		{
			ID: "b", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess: "a", // cycle back, never reaches end
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateTermination(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateTermination_AllReachEnd() {
	err := s.v.validateTermination(minimalValidNodes())
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateStructure
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateStructure_Valid() {
	_, err := s.v.validateStructure(minimalValidNodes())
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateStructure_InvalidReference() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "nonexistent"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	_, err := s.v.validateStructure(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeReference.Code, err.Code)
}

// ---------------------------------------------------------------------------
// validateStartNode
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateStartNode_MissingOnSuccess() {
	node := &providers.NodeDefinition{ID: "start", Type: string(common.NodeTypeStart)}
	err := s.v.validateStartNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateStartNode_HasExecutor() {
	node := &providers.NodeDefinition{
		ID:        "start",
		Type:      string(common.NodeTypeStart),
		OnSuccess: "task",
		Executor:  &providers.ExecutorDefinition{Name: "exec"},
	}
	err := s.v.validateStartNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateStartNode_HasPrompts() {
	node := &providers.NodeDefinition{
		ID:        "start",
		Type:      string(common.NodeTypeStart),
		OnSuccess: "task",
		Prompts:   []providers.PromptDefinition{{Action: &providers.ActionDefinition{NextNode: "task"}}},
	}
	err := s.v.validateStartNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateStartNode_HasOnFailure() {
	node := &providers.NodeDefinition{
		ID:        "start",
		Type:      string(common.NodeTypeStart),
		OnSuccess: "task",
		OnFailure: "end",
	}
	err := s.v.validateStartNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateStartNode_HasOnIncomplete() {
	node := &providers.NodeDefinition{
		ID:           "start",
		Type:         string(common.NodeTypeStart),
		OnSuccess:    "task",
		OnIncomplete: "prompt",
	}
	err := s.v.validateStartNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateStartNode_Valid() {
	node := &providers.NodeDefinition{
		ID:        "start",
		Type:      string(common.NodeTypeStart),
		OnSuccess: "task",
	}
	err := s.v.validateStartNode(node)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateEndNode
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateEndNode_HasOnSuccess() {
	node := &providers.NodeDefinition{ID: "end", Type: string(common.NodeTypeEnd), OnSuccess: "task"}
	err := s.v.validateEndNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateEndNode_HasOnFailure() {
	node := &providers.NodeDefinition{ID: "end", Type: string(common.NodeTypeEnd), OnFailure: "task"}
	err := s.v.validateEndNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateEndNode_HasOnIncomplete() {
	node := &providers.NodeDefinition{ID: "end", Type: string(common.NodeTypeEnd), OnIncomplete: "task"}
	err := s.v.validateEndNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateEndNode_HasExecutor() {
	node := &providers.NodeDefinition{
		ID:       "end",
		Type:     string(common.NodeTypeEnd),
		Executor: &providers.ExecutorDefinition{Name: "exec"},
	}
	err := s.v.validateEndNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateEndNode_HasPrompts() {
	node := &providers.NodeDefinition{
		ID:      "end",
		Type:    string(common.NodeTypeEnd),
		Prompts: []providers.PromptDefinition{{Action: &providers.ActionDefinition{NextNode: "x"}}},
	}
	err := s.v.validateEndNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateEndNode_HasNext() {
	node := &providers.NodeDefinition{ID: "end", Type: string(common.NodeTypeEnd), Next: "task"}
	err := s.v.validateEndNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateEndNode_Valid() {
	node := &providers.NodeDefinition{ID: "end", Type: string(common.NodeTypeEnd)}
	err := s.v.validateEndNode(node)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateTaskExecutionNode
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_NilExecutor() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	node := &providers.NodeDefinition{ID: "task", Type: string(common.NodeTypeTaskExecution), OnSuccess: "end"}
	err := s.v.validateTaskExecutionNode(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_EmptyExecutorName() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	node := &providers.NodeDefinition{
		ID:        "task",
		Type:      string(common.NodeTypeTaskExecution),
		Executor:  &providers.ExecutorDefinition{Name: ""},
		OnSuccess: "end",
	}
	err := s.v.validateTaskExecutionNode(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_MissingOnSuccess() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	node := &providers.NodeDefinition{
		ID:       "task",
		Type:     string(common.NodeTypeTaskExecution),
		Executor: &providers.ExecutorDefinition{Name: "exec"},
	}
	err := s.v.validateTaskExecutionNode(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_OnFailurePointsToNonPrompt() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess: "end",
			OnFailure: "end", // END is not a PROMPT node
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	index, _ := buildNodeIndex(nodes)
	node := &nodes[1]
	err := s.v.validateTaskExecutionNode(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateVariablesNode_OnFailurePointsToNonPrompt() {
	nodes := []providers.NodeDefinition{
		{ID: "vars", Type: string(common.NodeTypeVariables), OnSuccess: "end", OnFailure: "end"},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	index, _ := buildNodeIndex(nodes)
	err := s.v.validateNodeFormat(&nodes[0], index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateVariablesNode_OnFailurePointsToPrompt() {
	nodes := []providers.NodeDefinition{
		{ID: "vars", Type: string(common.NodeTypeVariables), OnSuccess: "end", OnFailure: "retry"},
		{ID: "retry", Type: string(common.NodeTypePrompt)},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	index, _ := buildNodeIndex(nodes)
	s.Nil(s.v.validateNodeFormat(&nodes[0], index))
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_OnIncompletePointsToNonPrompt() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:     &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess:    "end",
			OnIncomplete: "end", // END is not a PROMPT node
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	index, _ := buildNodeIndex(nodes)
	node := &nodes[1]
	err := s.v.validateTaskExecutionNode(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_OnFailurePointsToPrompt() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "exec"},
			OnSuccess: "end",
			OnFailure: "prompt",
		},
		{ID: "prompt", Type: string(common.NodeTypePrompt), Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{NextNode: "end"}},
		}},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	index, _ := buildNodeIndex(nodes)
	node := &nodes[1]
	err := s.v.validateTaskExecutionNode(node, index)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_InputWithEmptyIdentifier() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	node := &providers.NodeDefinition{
		ID:   "task",
		Type: string(common.NodeTypeTaskExecution),
		Executor: &providers.ExecutorDefinition{Name: "exec", Inputs: []providers.InputDefinition{
			{Identifier: "", Type: providers.InputTypeText, Required: true},
		}},
		OnSuccess: "end",
	}
	err := s.v.validateTaskExecutionNode(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_Valid() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	node := &nodes[1]
	err := s.v.validateTaskExecutionNode(node, index)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validatePromptNode
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidatePromptNode_BothPromptsAndNext() {
	node := &providers.NodeDefinition{
		ID:   "prompt",
		Type: string(common.NodeTypePrompt),
		Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{NextNode: "end"}},
		},
		Next: "end",
	}
	err := s.v.validatePromptNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidatePromptNode_NeitherPromptsNorNext() {
	node := &providers.NodeDefinition{ID: "prompt", Type: string(common.NodeTypePrompt)}
	err := s.v.validatePromptNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidatePromptNode_DisplayOnly_Valid() {
	node := &providers.NodeDefinition{
		ID:   "prompt",
		Type: string(common.NodeTypePrompt),
		Next: "end",
	}
	err := s.v.validatePromptNode(node)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidatePromptNode_Interactive_MissingAction() {
	node := &providers.NodeDefinition{
		ID:   "prompt",
		Type: string(common.NodeTypePrompt),
		Prompts: []providers.PromptDefinition{
			{Action: nil}, // no action
		},
	}
	err := s.v.validatePromptNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidatePromptNode_Interactive_EmptyNextNode() {
	node := &providers.NodeDefinition{
		ID:   "prompt",
		Type: string(common.NodeTypePrompt),
		Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{NextNode: ""}},
		},
	}
	err := s.v.validatePromptNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidatePromptNode_Interactive_Valid() {
	node := &providers.NodeDefinition{
		ID:   "prompt",
		Type: string(common.NodeTypePrompt),
		Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{NextNode: "end"}},
		},
	}
	err := s.v.validatePromptNode(node)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateCallNode
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateCallNode_Valid() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
		OnSuccess: "end",
	}
	err := s.v.validateCallNode(node)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateCallNode_ValidWithOnFailure() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
		OnSuccess: "end",
		OnFailure: "error-handler",
	}
	err := s.v.validateCallNode(node)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateCallNode_MissingFlowRef() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		OnSuccess: "end",
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "flow reference")
}

func (s *ValidatorTestSuite) TestValidateCallNode_EmptyFlowRef() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: ""},
		OnSuccess: "end",
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "flow reference")
}

func (s *ValidatorTestSuite) TestFixedCallTargetIsAllowedInAuthenticationFlow() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "call"},
		{ID: "call", Type: string(common.NodeTypeCall), OnSuccess: "end",
			Flow: &providers.FlowReferenceDefinition{Ref: "authentication-flow-id"}},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	index := map[string]*providers.NodeDefinition{}
	for i := range nodes {
		index[nodes[i].ID] = &nodes[i]
	}
	s.Nil(s.v.validateNodes(nodes, index, providers.FlowTypeAuthentication))
}

func (s *ValidatorTestSuite) TestValidateCallNode_MissingOnSuccess() {
	node := &providers.NodeDefinition{
		ID:   "call-sub",
		Type: string(common.NodeTypeCall),
		Flow: &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "onSuccess")
}

func (s *ValidatorTestSuite) TestValidateCallNode_HasExecutor() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
		OnSuccess: "end",
		Executor:  &providers.ExecutorDefinition{Name: "some-executor"},
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "must not have an executor")
}

func (s *ValidatorTestSuite) TestValidateCallNode_HasPrompts() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
		OnSuccess: "end",
		Prompts:   []providers.PromptDefinition{{Action: &providers.ActionDefinition{NextNode: "x"}}},
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "must not have prompts")
}

func (s *ValidatorTestSuite) TestValidateCallNode_HasNext() {
	node := &providers.NodeDefinition{
		ID:        "call-sub",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
		OnSuccess: "end",
		Next:      "some-node",
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "must not have next")
}

func (s *ValidatorTestSuite) TestValidateCallNode_HasOnIncomplete() {
	node := &providers.NodeDefinition{
		ID:           "call-sub",
		Type:         string(common.NodeTypeCall),
		Flow:         &providers.FlowReferenceDefinition{Ref: "sub-flow-id"},
		OnSuccess:    "end",
		OnIncomplete: "some-node",
	}
	err := s.v.validateCallNode(node)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "must not have onIncomplete")
}

// ---------------------------------------------------------------------------
// validateInputDefinitions
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateInputDefinitions_EmptyIdentifier() {
	inputs := []providers.InputDefinition{
		{Type: providers.InputTypeText, Identifier: " "},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_InvalidInputType() {
	inputs := []providers.InputDefinition{
		{Type: "UNSUPPORTED_TYPE", Identifier: "field1"},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_InvalidValidationRuleType() {
	inputs := []providers.InputDefinition{
		{
			Type:       providers.InputTypeText,
			Identifier: "field1",
			Validation: []providers.ValidationRuleDefinition{
				{Type: "unknownRule", Value: "something"},
			},
		},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_RegexRule_NonStringValue() {
	inputs := []providers.InputDefinition{
		{
			Type:       providers.InputTypeText,
			Identifier: "field1",
			Validation: []providers.ValidationRuleDefinition{
				{Type: string(providers.ValidationTypeRegex), Value: 42}, // not a string
			},
		},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_RegexRule_InvalidPattern() {
	inputs := []providers.InputDefinition{
		{
			Type:       providers.InputTypeText,
			Identifier: "field1",
			Validation: []providers.ValidationRuleDefinition{
				{Type: string(providers.ValidationTypeRegex), Value: "[invalid(regex"},
			},
		},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_RegexRule_ValidPattern() {
	inputs := []providers.InputDefinition{
		{
			Type:       providers.InputTypeEmail,
			Identifier: "email",
			Validation: []providers.ValidationRuleDefinition{
				{Type: string(providers.ValidationTypeRegex), Value: `^[a-z]+$`},
			},
		},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_EmptyType_IsAllowed() {
	// Empty type is not validated against valid types (only non-empty types are checked).
	inputs := []providers.InputDefinition{
		{Type: "", Identifier: "field1"},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_MinLengthRule_Valid() {
	inputs := []providers.InputDefinition{
		{
			Type:       providers.InputTypePassword,
			Identifier: "password",
			Validation: []providers.ValidationRuleDefinition{
				{Type: string(providers.ValidationTypeMinLength), Value: 8},
			},
		},
	}
	err := s.v.validateInputDefinitions("prompt", inputs)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateValidationRules
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateValidationRules_InvalidRuleType() {
	rules := []providers.ValidationRuleDefinition{
		{Type: "unknownRule", Value: "something"},
	}
	err := s.v.validateValidationRules("prompt", "field1", rules)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "invalid validation rule type")
	s.Equal("unknownRule", err.ErrorDescription.Params["ruleType"])
}

func (s *ValidatorTestSuite) TestValidateValidationRules_RegexNonStringValue() {
	rules := []providers.ValidationRuleDefinition{
		{Type: string(providers.ValidationTypeRegex), Value: 42},
	}
	err := s.v.validateValidationRules("prompt", "field1", rules)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "regex validation rule value must be a string")
}

func (s *ValidatorTestSuite) TestValidateValidationRules_RegexInvalidPattern() {
	rules := []providers.ValidationRuleDefinition{
		{Type: string(providers.ValidationTypeRegex), Value: "[invalid(regex"},
	}
	err := s.v.validateValidationRules("prompt", "field1", rules)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "invalid regex pattern")
}

func (s *ValidatorTestSuite) TestValidateValidationRules_RegexValidPattern() {
	rules := []providers.ValidationRuleDefinition{
		{Type: string(providers.ValidationTypeRegex), Value: `^[a-z]+$`},
	}
	err := s.v.validateValidationRules("prompt", "field1", rules)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateValidationRules_MinLengthValid() {
	rules := []providers.ValidationRuleDefinition{
		{Type: string(providers.ValidationTypeMinLength), Value: 8},
	}
	err := s.v.validateValidationRules("prompt", "password", rules)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateValidationRules_EmptyRules() {
	err := s.v.validateValidationRules("prompt", "field1", nil)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateValidationRules_MultipleRulesFirstInvalid() {
	rules := []providers.ValidationRuleDefinition{
		{Type: "badType", Value: "x"},
		{Type: string(providers.ValidationTypeMinLength), Value: 5},
	}
	err := s.v.validateValidationRules("prompt", "field1", rules)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateValidationRules_MultipleValidRules() {
	rules := []providers.ValidationRuleDefinition{
		{Type: string(providers.ValidationTypeMinLength), Value: 3},
		{Type: string(providers.ValidationTypeRegex), Value: `^[a-z]+$`},
	}
	err := s.v.validateValidationRules("prompt", "field1", rules)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateInterceptorFormat
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_MissingName() {
	ic := providers.InterceptorDefinition{
		Name: "",
		Mode: providers.InterceptorModePreRequest,
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_DefaultInterceptor() {
	// Temporarily populate DefaultInterceptorNames to test the check.
	original := interceptor.DefaultInterceptorNames
	interceptor.DefaultInterceptorNames = map[string]struct{}{"MyDefaultInterceptor": {}}
	defer func() { interceptor.DefaultInterceptorNames = original }()

	ic := providers.InterceptorDefinition{
		Name: "MyDefaultInterceptor",
		Mode: providers.InterceptorModePreRequest,
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_InvalidMode() {
	ic := providers.InterceptorDefinition{
		Name: "my-interceptor",
		Mode: "INVALID_MODE",
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_InvalidScope() {
	ic := providers.InterceptorDefinition{
		Name:  "my-interceptor",
		Mode:  providers.InterceptorModePreRequest,
		Scope: "INVALID_SCOPE",
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_SelectedScopeWithoutApplyTo() {
	ic := providers.InterceptorDefinition{
		Name:    "my-interceptor",
		Mode:    providers.InterceptorModePreRequest,
		Scope:   providers.InterceptorScopeSelected,
		ApplyTo: nil,
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_Valid_NoScope() {
	ic := providers.InterceptorDefinition{
		Name: "my-interceptor",
		Mode: providers.InterceptorModePreRequest,
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_Valid_AllScope() {
	ic := providers.InterceptorDefinition{
		Name:  "my-interceptor",
		Mode:  providers.InterceptorModePreNode,
		Scope: providers.InterceptorScopeAll,
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateInterceptorFormat_Valid_SelectedScope() {
	ic := providers.InterceptorDefinition{
		Name:    "my-interceptor",
		Mode:    providers.InterceptorModePostNode,
		Scope:   providers.InterceptorScopeSelected,
		ApplyTo: []string{"task"},
	}
	err := s.v.validateInterceptorFormat(0, ic)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateInterceptorApplyTo
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateInterceptorApplyTo_InvalidNodeReference() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	interceptors := []providers.InterceptorDefinition{
		{
			Name:    "my-interceptor",
			Mode:    providers.InterceptorModePreNode,
			Scope:   providers.InterceptorScopeSelected,
			ApplyTo: []string{"nonexistent"},
		},
	}
	err := s.v.validateInterceptorApplyTo(interceptors, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeReference.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorApplyTo_ValidReference() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	interceptors := []providers.InterceptorDefinition{
		{
			Name:    "my-interceptor",
			Mode:    providers.InterceptorModePreNode,
			Scope:   providers.InterceptorScopeSelected,
			ApplyTo: []string{"task"},
		},
	}
	err := s.v.validateInterceptorApplyTo(interceptors, index)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateInterceptorApplyTo_NonSelectedScopeSkipsCheck() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	interceptors := []providers.InterceptorDefinition{
		{
			Name:    "my-interceptor",
			Mode:    providers.InterceptorModePreNode,
			Scope:   providers.InterceptorScopeAll,
			ApplyTo: []string{"nonexistent"}, // would fail if checked, but ALL scope skips applyTo check
		},
	}
	err := s.v.validateInterceptorApplyTo(interceptors, index)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// ValidateFlowDefinition
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateFlowDefinition_Valid() {
	s.mockExecutorRegistry.EXPECT().IsRegistered("test-executor").Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta("test-executor").Return(nil, nil)
	s.mockGraphBuilder.EXPECT().ValidateGraph(mock.Anything, mock.Anything).Return(nil)
	err := s.v.ValidateFlowDefinition(context.Background(), minimalValidFlow())
	s.Nil(err)
}

// extensionFlow returns a minimal flow whose task is an extension step with the given properties.
func extensionFlow(properties map[string]interface{}) *FlowDefinition {
	fd := minimalValidFlow()
	fd.Nodes[1].Executor = &providers.ExecutorDefinition{Name: executormeta.ExecutorNameExtension}
	fd.Nodes[1].Properties = properties
	return fd
}

// expectExtensionMeta registers the extension executor with its catalog metadata.
func (s *ValidatorTestSuite) expectExtensionMeta() {
	meta, ok := executormeta.MetaFor(executormeta.ExecutorNameExtension)
	s.Require().True(ok)
	s.mockExecutorRegistry.EXPECT().IsRegistered(executormeta.ExecutorNameExtension).Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta(executormeta.ExecutorNameExtension).Return(&meta, nil)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_ExtensionStepWithAnExistingConnection() {
	for name, connectionID := range map[string]string{"exact": "conn-1", "padded": "  conn-1\t"} {
		s.Run(name, func() {
			s.SetupTest()
			s.expectExtensionMeta()
			s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-1").
				Return(&httpconnection.HTTPConnection{ID: "conn-1"}, nil)
			s.mockGraphBuilder.EXPECT().ValidateGraph(mock.Anything, mock.Anything).Return(nil)

			err := s.v.ValidateFlowDefinition(context.Background(), extensionFlow(map[string]interface{}{
				common.NodePropertyConnectionID:    connectionID,
				common.NodePropertyInputKeys:       []interface{}{"username"},
				common.NodePropertyRuntimeDataKeys: []interface{}{"extension.risk_check.riskScore"},
				common.NodePropertyResponseKeys:    "riskScore, challengeId",
				common.NodePropertyMaxAttempts:     float64(20),
			}))

			s.Nil(err)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_ExtensionStepWithAMissingConnectionIsRefused() {
	for name, connectionID := range map[string]string{"exact": "conn-gone", "padded": " conn-gone "} {
		s.Run(name, func() {
			s.SetupTest()
			s.expectExtensionMeta()
			s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-gone").
				Return(nil, &httpconnection.ErrorNotFound)

			err := s.v.ValidateFlowDefinition(context.Background(),
				extensionFlow(map[string]interface{}{common.NodePropertyConnectionID: connectionID}))

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal(map[string]string{
				"nodeID":       "task",
				"connectionID": "conn-gone",
				"propertyKey":  common.NodePropertyConnectionID,
			}, err.ErrorDescription.Params)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_ExtensionConnectionLookupFailureRefusesTheSave() {
	s.expectExtensionMeta()
	s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-1").
		Return(nil, &tidcommon.InternalServerError)

	err := s.v.ValidateFlowDefinition(context.Background(),
		extensionFlow(map[string]interface{}{common.NodePropertyConnectionID: "conn-1"}))

	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_ExtensionStepWithAnUnusablePropertyIsRefused() {
	cases := []struct {
		name     string
		property string
		value    interface{}
	}{
		{"blank connection", common.NodePropertyConnectionID, "   "},
		{"empty input keys", common.NodePropertyInputKeys, []interface{}{}},
		{"blank input key", common.NodePropertyInputKeys, []interface{}{"username", ""}},
		{"non-string input key", common.NodePropertyInputKeys, []interface{}{1}},
		{"input keys as a string", common.NodePropertyInputKeys, "username"},
		{"empty runtime data keys", common.NodePropertyRuntimeDataKeys, []interface{}{}},
		{"blank runtime data key", common.NodePropertyRuntimeDataKeys, []interface{}{" "}},
		{"non-string runtime data key", common.NodePropertyRuntimeDataKeys, []interface{}{false}},
		{"runtime data key outside the allow list", common.NodePropertyRuntimeDataKeys,
			[]interface{}{"userID", "clientId"}},
		{"runtime data key a credential", common.NodePropertyRuntimeDataKeys, []interface{}{"password"}},
		{"empty response keys", common.NodePropertyResponseKeys, []interface{}{}},
		{"blank response key", common.NodePropertyResponseKeys, []interface{}{"riskScore", " "}},
		{"non-string response key", common.NodePropertyResponseKeys, []interface{}{2}},
		{"empty response keys string", common.NodePropertyResponseKeys, ""},
		{"max attempts zero", common.NodePropertyMaxAttempts, float64(0)},
		{"max attempts 21", common.NodePropertyMaxAttempts, float64(21)},
		{"max attempts fractional", common.NodePropertyMaxAttempts, 1.5},
		{"max attempts a string", common.NodePropertyMaxAttempts, "5"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.expectExtensionMeta()
			properties := map[string]interface{}{common.NodePropertyConnectionID: "conn-1"}
			properties[tc.property] = tc.value

			err := s.v.ValidateFlowDefinition(context.Background(), extensionFlow(properties))

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal(tc.property, err.ErrorDescription.Params["propertyKey"])
			s.mockConnections.AssertNotCalled(s.T(), "GetHTTPConnection", mock.Anything, mock.Anything)
		})
	}
}

// A linking node that sits between the federated executor and provisioning with no onIncomplete has
// nowhere to send a matched candidate for verification, so the flow fails to save.
func (s *ValidatorTestSuite) TestValidateFlowDefinition_LinkingWithoutOnIncomplete() {
	s.mockExecutorRegistry.EXPECT().IsRegistered(mock.Anything).Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta(mock.Anything).Return(nil, nil)

	fd := &FlowDefinition{
		Handle:   "verified-linking-flow",
		Name:     "Verified Linking Flow",
		FlowType: providers.FlowTypeAuthentication,
		Nodes: []providers.NodeDefinition{
			{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "federated_login"},
			federatedLinkingNode(),
			{
				ID: "linking", Type: string(common.NodeTypeTaskExecution),
				Executor:  &providers.ExecutorDefinition{Name: executor.ExecutorNameAccountLinking},
				OnSuccess: "provisioning",
			},
			{
				ID: "provisioning", Type: string(common.NodeTypeTaskExecution),
				Executor:  &providers.ExecutorDefinition{Name: executor.ExecutorNameProvisioning},
				OnSuccess: "auth_assert",
			},
			{
				ID: "auth_assert", Type: string(common.NodeTypeTaskExecution),
				Executor:  &providers.ExecutorDefinition{Name: executor.ExecutorNameAuthAssert},
				OnSuccess: "end",
			},
			{ID: "end", Type: string(common.NodeTypeEnd)},
		},
	}

	err := s.v.ValidateFlowDefinition(context.Background(), fd)

	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

// A constant on a prompt input is refused by the validation every save path shares: create, update,
// import and a declarative flow file.
func (s *ValidatorTestSuite) TestValidateFlowDefinition_RejectsConstantPromptInput() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "prompt"},
		{ID: "prompt", Type: string(common.NodeTypePrompt), Prompts: []providers.PromptDefinition{{
			Inputs: []providers.InputDefinition{{
				Type: providers.InputTypeText, Identifier: "faculty", DefaultValue: "Engineering", Constant: true,
			}},
			Action: &providers.ActionDefinition{NextNode: "end"},
		}}},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}

	err := s.v.ValidateFlowDefinition(context.Background(), &FlowDefinition{
		Handle: "test-flow", Name: "Test Flow", FlowType: providers.FlowTypeRecovery, Nodes: nodes,
	})
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
	s.Equal("error.flowmgtservice.constant_input_not_allowed_on_prompt_description", err.ErrorDescription.Key)

	declarativeErr := validateFlowGraphWrapper(s.v, newOuProviderMock(s.T()))(&providers.CompleteFlowDefinition{
		Handle: "test-flow", Name: "Test Flow", FlowType: providers.FlowTypeRecovery, Nodes: nodes,
	})
	s.Require().Error(declarativeErr)
	s.Contains(declarativeErr.Error(), ErrorInvalidInputConfig.Code)
}

// A prompt cannot ask for an input an executor holds constant. Every save path shares this validation.
func (s *ValidatorTestSuite) TestValidateFlowDefinition_RejectsPromptInputHeldConstant() {
	s.mockExecutorRegistry.EXPECT().IsRegistered("test-executor").Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta("test-executor").Return(nil, nil)

	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "prompt"},
		{ID: "prompt", Type: string(common.NodeTypePrompt), Prompts: []providers.PromptDefinition{{
			Inputs: []providers.InputDefinition{{Type: providers.InputTypeText, Identifier: "faculty"}},
			Action: &providers.ActionDefinition{NextNode: "task"},
		}}},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: "test-executor", Inputs: []providers.InputDefinition{{
				Type: providers.InputTypeText, Identifier: "faculty", DefaultValue: "Engineering", Constant: true,
			}}},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}

	err := s.v.ValidateFlowDefinition(context.Background(), &FlowDefinition{
		Handle: "test-flow", Name: "Test Flow", FlowType: providers.FlowTypeRecovery, Nodes: nodes,
	})
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
	s.Equal("error.flowmgtservice.prompt_input_held_constant_description", err.ErrorDescription.Key)

	declarativeErr := validateFlowGraphWrapper(s.v, newOuProviderMock(s.T()))(&providers.CompleteFlowDefinition{
		Handle: "test-flow", Name: "Test Flow", FlowType: providers.FlowTypeRecovery, Nodes: nodes,
	})
	s.Require().Error(declarativeErr)
	s.Contains(declarativeErr.Error(), ErrorInvalidInputConfig.Code)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_InvalidMetadata() {
	fd := minimalValidFlow()
	fd.Handle = ""
	err := s.v.ValidateFlowDefinition(context.Background(), fd)
	s.Require().NotNil(err)
	s.Equal(ErrorMissingFlowHandle.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_InvalidStructure() {
	fd := minimalValidFlow()
	// Duplicate node IDs.
	fd.Nodes = append(fd.Nodes, providers.NodeDefinition{ID: "start", Type: string(common.NodeTypeEnd)})
	err := s.v.ValidateFlowDefinition(context.Background(), fd)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowStructure.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_InvalidNodeFormat() {
	fd := minimalValidFlow()
	// START node with onFailure set -- structure is valid but node format is not.
	fd.Nodes[0].OnFailure = endNode
	err := s.v.ValidateFlowDefinition(context.Background(), fd)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_InvalidInterceptorFormat() {
	s.mockExecutorRegistry.EXPECT().IsRegistered("test-executor").Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta("test-executor").Return(nil, nil)
	fd := minimalValidFlow()
	fd.Interceptors = []providers.InterceptorDefinition{
		{Name: "", Mode: providers.InterceptorModePreRequest},
	}
	err := s.v.ValidateFlowDefinition(context.Background(), fd)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

// ---------------------------------------------------------------------------
// collectAllNodeReferences / buildAdjacencyList -- edge cases
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestCollectAllNodeReferences_ConditionOnSkip() {
	nodes := []providers.NodeDefinition{
		{
			ID:        "task",
			Type:      string(common.NodeTypeTaskExecution),
			Condition: &providers.ConditionDefinition{Key: "k", Value: "v", OnSkip: "end"},
		},
	}
	refs := collectAllNodeReferences(nodes)
	s.Len(refs, 1)
	s.Equal("condition.onSkip", refs[0].fieldName)
	s.Equal("end", refs[0].targetNodeID)
}

func (s *ValidatorTestSuite) TestCollectAllNodeReferences_PromptActionNextNode() {
	nodes := []providers.NodeDefinition{
		{
			ID:   "prompt",
			Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{
				{Action: &providers.ActionDefinition{NextNode: "end"}},
			},
		},
	}
	refs := collectAllNodeReferences(nodes)
	s.Len(refs, 1)
	s.Equal("action.nextNode", refs[0].fieldName)
	s.Equal("end", refs[0].targetNodeID)
}

// ---------------------------------------------------------------------------
// validateExecutors
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateExecutors_NotRegistered() {
	s.mockExecutorRegistry.On("IsRegistered", "unknown-executor").Return(false)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "unknown-executor"},
	}
	err := s.v.validateExecutorGenericConstraints(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateExecutors_Registered() {
	s.mockExecutorRegistry.On("IsRegistered", "known-executor").Return(true)
	s.mockExecutorRegistry.On("GetExecutorMeta", "known-executor").Return(&providers.ExecutorMeta{}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "known-executor"},
	}
	err := s.v.validateExecutorGenericConstraints(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateInterceptorDefinitions
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateInterceptorDefinitions_NotRegistered() {
	s.mockInterceptorRegistry.On("IsRegistered", "my-ic").Return(false)
	interceptors := []providers.InterceptorDefinition{
		{Name: "my-ic", Mode: providers.InterceptorModePreRequest},
	}
	err := s.v.validateInterceptorDefinitions(interceptors)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidFlowData.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateInterceptorDefinitions_Registered() {
	s.mockInterceptorRegistry.On("IsRegistered", "my-ic").Return(true)
	interceptors := []providers.InterceptorDefinition{
		{Name: "my-ic", Mode: providers.InterceptorModePreRequest},
	}
	err := s.v.validateInterceptorDefinitions(interceptors)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateDeviceProfilingInterceptors
// ---------------------------------------------------------------------------

// deviceProfilingInterceptor returns a PRE_NODE device profiling interceptor with the given properties.
func deviceProfilingInterceptor(properties map[string]interface{}) providers.InterceptorDefinition {
	return providers.InterceptorDefinition{
		Name:       interceptor.DeviceProfilingInterceptor,
		Mode:       providers.InterceptorModePreNode,
		Scope:      providers.InterceptorScopeSelected,
		ApplyTo:    []string{"task"},
		Properties: properties,
	}
}

// serverDeviceProfilingProperties returns the properties of a server source device profiling interceptor.
func serverDeviceProfilingProperties() map[string]interface{} {
	return map[string]interface{}{
		interceptor.DeviceProfilingPropertySessionIDSource: "server",
		interceptor.DeviceProfilingPropertySessionIDParam:  "session_id",
		interceptor.DeviceProfilingPropertyConnectionID:    "conn-profiling",
	}
}

// authProperties returns the stored authentication type of a connection. Its credentials are left out, as the
// validator does not read them.
func (s *ValidatorTestSuite) authProperties(authType outboundauth.Type) []cmodels.Property {
	property, err := cmodels.NewProperty(outboundauth.PropertyKeyType, string(authType), false)
	s.Require().NoError(err)
	return []cmodels.Property{*property}
}

// validateDeviceProfiling validates the one interceptor.
func (s *ValidatorTestSuite) validateDeviceProfiling(ic providers.InterceptorDefinition) *tidcommon.ServiceError {
	return s.v.validateDeviceProfilingInterceptors(context.Background(), []providers.InterceptorDefinition{ic})
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_DeviceProfilingInterceptorIsValidated() {
	s.mockExecutorRegistry.EXPECT().IsRegistered("test-executor").Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta("test-executor").Return(nil, nil)
	s.mockInterceptorRegistry.On("IsRegistered", interceptor.DeviceProfilingInterceptor).Return(true)
	s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-profiling").
		Return(nil, &httpconnection.ErrorNotFound)
	fd := minimalValidFlow()
	fd.Interceptors = []providers.InterceptorDefinition{deviceProfilingInterceptor(serverDeviceProfilingProperties())}

	err := s.v.ValidateFlowDefinition(context.Background(), fd)

	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.interceptor_connection_not_found_description", err.ErrorDescription.Key)
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_ServerSourceWithAPublicConnection() {
	cases := map[string]*httpconnection.HTTPConnection{
		"no authentication": {URL: "https://profiling.vendor.example/profile.js?account_id=abc"},
		"authentication 'none'": {URL: "https://profiling.vendor.example/profile.js",
			AuthProperties: s.authProperties(outboundauth.TypeNone)},
		"http on loopback": {URL: "http://localhost:9701/profile.js"},
	}
	for name, connection := range cases {
		s.Run(name, func() {
			s.SetupTest()
			s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-profiling").Return(connection, nil)

			s.Nil(s.validateDeviceProfiling(deviceProfilingInterceptor(serverDeviceProfilingProperties())))
		})
	}
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_ConnectionThatIsNotPublicIsRefused() {
	publicURL := "https://profiling.vendor.example/profile.js"
	cases := map[string]*httpconnection.HTTPConnection{
		"authentication":         {URL: publicURL, AuthProperties: s.authProperties(outboundauth.TypeBearer)},
		"unknown authentication": {URL: publicURL, AuthProperties: s.authProperties("custom")},
		"headers": {
			URL:     publicURL,
			Headers: []httpconnection.Header{{Name: "X-Tenant", Value: "acme"}},
		},
		"plain http to a remote host": {URL: "http://profiling.vendor.example/profile.js"},
	}
	for name, connection := range cases {
		s.Run(name, func() {
			s.SetupTest()
			s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-profiling").Return(connection, nil)

			err := s.validateDeviceProfiling(deviceProfilingInterceptor(serverDeviceProfilingProperties()))

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidFlowData.Code, err.Code)
			s.Equal("error.flowmgtservice.device_profiling_connection_not_public_description",
				err.ErrorDescription.Key)
			s.Equal(interceptor.DeviceProfilingPropertyConnectionID, err.ErrorDescription.Params["propertyKey"])
		})
	}
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_ConnectionLookupFailures() {
	s.Run("not found", func() {
		s.SetupTest()
		s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-profiling").
			Return(nil, &httpconnection.ErrorNotFound)

		err := s.validateDeviceProfiling(deviceProfilingInterceptor(serverDeviceProfilingProperties()))

		s.Require().NotNil(err)
		s.Equal(ErrorInvalidFlowData.Code, err.Code)
		s.Equal("conn-profiling", err.ErrorDescription.Params["connectionID"])
	})
	s.Run("server error", func() {
		s.SetupTest()
		s.mockConnections.EXPECT().GetHTTPConnection(mock.Anything, "conn-profiling").
			Return(nil, &tidcommon.InternalServerError)

		err := s.validateDeviceProfiling(deviceProfilingInterceptor(serverDeviceProfilingProperties()))

		s.Require().NotNil(err)
		s.Equal(tidcommon.InternalServerError.Code, err.Code)
	})
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_ClientSourceNeedsNoConnection() {
	err := s.validateDeviceProfiling(deviceProfilingInterceptor(map[string]interface{}{
		interceptor.DeviceProfilingPropertySessionIDSource: "client",
	}))

	s.Nil(err)
	s.mockConnections.AssertNotCalled(s.T(), "GetHTTPConnection", mock.Anything, mock.Anything)
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_ModeOtherThanPreNodeIsRefused() {
	ic := deviceProfilingInterceptor(serverDeviceProfilingProperties())
	ic.Mode = providers.InterceptorModePostNode

	err := s.validateDeviceProfiling(ic)

	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.device_profiling_interceptor_mode_description", err.ErrorDescription.Key)
	s.mockConnections.AssertNotCalled(s.T(), "GetHTTPConnection", mock.Anything, mock.Anything)
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_UnusablePropertyIsRefused() {
	cases := []struct {
		name     string
		property string
		value    interface{}
	}{
		{"unknown source", interceptor.DeviceProfilingPropertySessionIDSource, "browser"},
		{"parameter name with a space", interceptor.DeviceProfilingPropertySessionIDParam, "session id"},
		{"parameter name too long", interceptor.DeviceProfilingPropertySessionIDParam, strings.Repeat("a", 65)},
		{"blank connection", interceptor.DeviceProfilingPropertyConnectionID, "  "},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			properties := serverDeviceProfilingProperties()
			properties[tc.property] = tc.value

			err := s.validateDeviceProfiling(deviceProfilingInterceptor(properties))

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidFlowData.Code, err.Code)
			s.Equal(tc.property, err.ErrorDescription.Params["propertyKey"])
			s.mockConnections.AssertNotCalled(s.T(), "GetHTTPConnection", mock.Anything, mock.Anything)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateDeviceProfiling_OtherInterceptorsAreNotChecked() {
	err := s.v.validateDeviceProfilingInterceptors(context.Background(), []providers.InterceptorDefinition{
		{Name: "OtherInterceptor", Mode: providers.InterceptorModePreRequest},
	})

	s.Nil(err)
}

// ---------------------------------------------------------------------------
// validateNodes
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateNodes_ExecutorNotRegistered() {
	s.mockExecutorRegistry.On("IsRegistered", "test-executor").Return(false)
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	err := s.v.validateNodes(nodes, index, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateNodes_Valid() {
	s.mockExecutorRegistry.On("IsRegistered", "test-executor").Return(true)
	s.mockExecutorRegistry.On("GetExecutorMeta", "test-executor").Return(&providers.ExecutorMeta{}, nil)
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	err := s.v.validateNodes(nodes, index, providers.FlowTypeAuthentication)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// Tests for validateModeFlowTypes
// ---------------------------------------------------------------------------

// Identity governance suspends and unsuspends only in an administration flow; a recovery flow takes
// only its unlock, so a designer cannot save a recovery flow that faults at run time.
func (s *ValidatorTestSuite) TestValidateModeFlowTypes_IdentityGovernance() {
	cases := []struct {
		mode     string
		flowType providers.FlowType
		allowed  bool
	}{
		{executor.ExecutorModeSuspend, providers.FlowTypeAdministration, true},
		{executor.ExecutorModeUnsuspend, providers.FlowTypeAdministration, true},
		{executor.ExecutorModeUnlock, providers.FlowTypeAdministration, true},
		{executor.ExecutorModeUnlock, providers.FlowTypeRecovery, true},
		{executor.ExecutorModeSuspend, providers.FlowTypeRecovery, false},
		{executor.ExecutorModeUnsuspend, providers.FlowTypeRecovery, false},
	}
	for _, tc := range cases {
		s.Run(tc.mode+"/"+string(tc.flowType), func() {
			nodes := companionNodes(executor.ExecutorNameIdentityGovernance)
			nodes[1].Executor.Mode = tc.mode

			err := s.v.validateModeFlowTypes(tc.flowType, nodes)

			if tc.allowed {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.unsupported_executor_mode_flow_type_description", err.ErrorDescription.Key)
		})
	}
}

// The credential setter's reset modes run only in an administrator-initiated flow; its set mode runs in any.
func (s *ValidatorTestSuite) TestValidateModeFlowTypes_CredentialSetter() {
	type modeCase struct {
		mode     string
		flowType providers.FlowType
		allowed  bool
	}
	cases := []modeCase{
		{executor.ExecutorModeSet, providers.FlowTypeRecovery, true},
		{executor.ExecutorModeSet, providers.FlowTypeAdminInitiated, true},
		{"", providers.FlowTypeRegistration, true},
		{executor.ExecutorModeValidate, providers.FlowTypeAdminInitiated, true},
		{executor.ExecutorModeValidate, providers.FlowTypeRecovery, false},
		{executor.ExecutorModeValidate, providers.FlowTypeAdministration, false},
		{executor.ExecutorModeInvalidate, providers.FlowTypeAdminInitiated, true},
		{executor.ExecutorModeInvalidate, providers.FlowTypeRecovery, false},
		{executor.ExecutorModeInvalidate, providers.FlowTypeAdministration, false},
	}
	for _, tc := range cases {
		s.Run(tc.mode+"/"+string(tc.flowType), func() {
			nodes := companionNodes(executor.ExecutorNameCredentialSetter)
			nodes[1].Executor.Mode = tc.mode

			err := s.v.validateModeFlowTypes(tc.flowType, nodes)

			if tc.allowed {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.unsupported_executor_mode_flow_type_description", err.ErrorDescription.Key)
		})
	}
}

// The access change validator plans a role permission change, a role unshare, a resource server unshare or a mandate
// removal only in a system flow.
func (s *ValidatorTestSuite) TestValidateModeFlowTypes_AccessChangeValidator() {
	for _, mode := range []string{executor.ExecutorModeRolePermissionRemoval, executor.ExecutorModeRoleUnshare,
		executor.ExecutorModeResourceServerUnshare, executor.ExecutorModeMandateRemoval} {
		s.Run(mode, func() {
			nodes := companionNodes(executor.ExecutorNameAccessChangeValidator)
			nodes[1].Executor.Mode = mode

			s.Nil(s.v.validateModeFlowTypes(providers.FlowTypeSystem, nodes))
			err := s.v.validateModeFlowTypes(providers.FlowTypeAdministration, nodes)
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.unsupported_executor_mode_flow_type_description", err.ErrorDescription.Key)
		})
	}
}

// The role executor selects roles only in an invitation flow, and assigns them only there or in a sign-up flow.
func (s *ValidatorTestSuite) TestValidateModeFlowTypes_RoleExecutor() {
	cases := []struct {
		mode     string
		flowType providers.FlowType
		allowed  bool
	}{
		{executor.ExecutorModeRoleSelection, providers.FlowTypeInvitation, true},
		{executor.ExecutorModeRoleAssignment, providers.FlowTypeInvitation, true},
		{executor.ExecutorModeRoleSelection, providers.FlowTypeAdministration, false},
		{executor.ExecutorModeRoleAssignment, providers.FlowTypeAdministration, false},
	}
	for _, tc := range cases {
		s.Run(tc.mode+"/"+string(tc.flowType), func() {
			nodes := companionNodes(executor.ExecutorNameRole)
			nodes[1].Executor.Mode = tc.mode

			err := s.v.validateModeFlowTypes(tc.flowType, nodes)

			if tc.allowed {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.unsupported_executor_mode_flow_type_description", err.ErrorDescription.Key)
		})
	}
}

// A sign-up flow has no admin to pick roles, so it takes role assignment but not role selection.
func (s *ValidatorTestSuite) TestValidateModeFlowTypes_RoleAssignmentRunsInASignUp() {
	assign := companionNodes(executor.ExecutorNameRole)
	assign[1].Executor.Mode = executor.ExecutorModeRoleAssignment
	s.Nil(s.v.validateModeFlowTypes(providers.FlowTypeRegistration, assign))

	selection := companionNodes(executor.ExecutorNameRole)
	selection[1].Executor.Mode = executor.ExecutorModeRoleSelection
	err := s.v.validateModeFlowTypes(providers.FlowTypeRegistration, selection)
	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.unsupported_executor_mode_flow_type_description", err.ErrorDescription.Key)
}

// The sharing executor authorizes a share only in an invitation flow, and applies one there or, for what a
// sign-up created, in a sign-in or registration flow.
func (s *ValidatorTestSuite) TestValidateModeFlowTypes_SharingExecutor() {
	allowedIn := map[string][]providers.FlowType{
		executor.ExecutorModeValidate: {providers.FlowTypeInvitation},
		executor.ExecutorModeShare: {providers.FlowTypeInvitation, providers.FlowTypeAuthentication,
			providers.FlowTypeRegistration},
	}
	flowTypes := []providers.FlowType{providers.FlowTypeInvitation, providers.FlowTypeAuthentication,
		providers.FlowTypeRegistration}
	for mode, allowed := range allowedIn {
		for _, flowType := range flowTypes {
			nodes := companionNodes(executor.ExecutorNameSharing)
			nodes[1].Executor.Mode = mode

			err := s.v.validateModeFlowTypes(flowType, nodes)

			if slices.Contains(allowed, flowType) {
				s.Nil(err, "%s in %s", mode, flowType)
				continue
			}
			s.Require().NotNil(err, "%s in %s", mode, flowType)
			s.Equal("error.flowmgtservice.unsupported_executor_mode_flow_type_description", err.ErrorDescription.Key)
		}
	}
}

// A sign-up flow has no admin to pick roles, so its role assignment node must name them, while an invitation flow's
// assigns what the admin picked.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_RoleAssignmentNamesItsRolesInASignUp() {
	cases := []struct {
		name     string
		flowType providers.FlowType
		roles    interface{}
		allowed  bool
	}{
		{"sign-up with roles", providers.FlowTypeRegistration, "role-1 role-2", true},
		{"sign-up without roles", providers.FlowTypeRegistration, nil, false},
		{"sign-up with blank roles", providers.FlowTypeRegistration, "  ", false},
		{"invitation without roles", providers.FlowTypeInvitation, nil, true},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			node := companionNodes(executor.ExecutorNameRole)[1]
			node.Executor.Mode = executor.ExecutorModeRoleAssignment
			if tc.roles != nil {
				node.Properties = map[string]interface{}{common.NodePropertyRoles: tc.roles}
			}

			err := s.v.validateExecutorSpecificConstraints(&node, nil, nil, tc.flowType)

			if tc.allowed {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.missing_required_executor_property_description", err.ErrorDescription.Key)
			s.Equal(common.NodePropertyRoles, err.ErrorDescription.Params["propertyKey"])
		})
	}
}

// A role node that names no mode is refused at save, as before the role executor gained its invitation modes.
func (s *ValidatorTestSuite) TestValidateExecutorMode_RoleExecutorRequiresAMode() {
	meta, ok := executormeta.MetaFor(executormeta.ExecutorNameRole)
	s.Require().True(ok)
	node := companionNodes(executor.ExecutorNameRole)[1]

	err := s.v.validateExecutorMode(&node, &meta)

	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.executor_mode_required_description", err.ErrorDescription.Key)
}

// ---------------------------------------------------------------------------
// Tests for validateCompanionExecutors
// ---------------------------------------------------------------------------

func companionNodes(executorNames ...string) []providers.NodeDefinition {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task-0"},
	}
	for i, name := range executorNames {
		next := "end"
		if i+1 < len(executorNames) {
			next = fmt.Sprintf("task-%d", i+1)
		}
		nodes = append(nodes, providers.NodeDefinition{
			ID: fmt.Sprintf("task-%d", i), Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: name},
			OnSuccess: next,
		})
	}
	return append(nodes, providers.NodeDefinition{ID: "end", Type: string(common.NodeTypeEnd)})
}

// Terminating a subject's sessions relies on the subject criterion that CriteriaRevocationExecutor
// persists. Without it the flow would delete sessions while their tokens are still live, so the flow
// must be rejected at creation rather than failing open at runtime.
func (s *ValidatorTestSuite) TestValidateCompanionExecutors_SessionRevocationWithoutCriteriaRevocation() {
	nodes := companionNodes(executor.ExecutorNameSessionRevocation)

	err := s.v.validateCompanionExecutors(providers.FlowTypeAdministration, nodes)

	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateCompanionExecutors_SessionRevocationWithCriteriaRevocation() {
	nodes := companionNodes(
		executor.ExecutorNameCriteriaRevocation, executor.ExecutorNameSessionRevocation)

	s.Nil(s.v.validateCompanionExecutors(providers.FlowTypeAdministration, nodes))
}

func (s *ValidatorTestSuite) TestValidateCompanionExecutors_CriteriaRevocationInRevokeMode() {
	nodes := companionNodes(
		executor.ExecutorNameCriteriaRevocation, executor.ExecutorNameSessionRevocation)
	nodes[1].Executor.Mode = executor.ExecutorModeRevoke

	s.Nil(s.v.validateCompanionExecutors(providers.FlowTypeAdministration, nodes))
}

func (s *ValidatorTestSuite) TestValidateCompanionExecutors_CriteriaRevocationOnlyAdvancingTheCutoff() {
	nodes := companionNodes(
		executor.ExecutorNameCriteriaRevocation, executor.ExecutorNameSessionRevocation)
	nodes[1].Executor.Mode = executor.ExecutorModeAdvanceCutoff

	err := s.v.validateCompanionExecutors(providers.FlowTypeAdministration, nodes)

	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

// A system post flow ends sessions after advancing the cutoff of a plan its pre flow already revoked.
func (s *ValidatorTestSuite) TestValidateCompanionExecutors_SystemFlowAdvancingTheCutoff() {
	nodes := companionNodes(
		executor.ExecutorNameCriteriaRevocation, executor.ExecutorNameSessionRevocation)
	nodes[1].Executor.Mode = executor.ExecutorModeAdvanceCutoff

	s.Nil(s.v.validateCompanionExecutors(providers.FlowTypeSystem, nodes))
}

// A system flow still needs a criteria revocation beside its session revocation.
func (s *ValidatorTestSuite) TestValidateCompanionExecutors_SystemFlowWithoutCriteriaRevocation() {
	err := s.v.validateCompanionExecutors(providers.FlowTypeSystem,
		companionNodes(executor.ExecutorNameSessionRevocation))

	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

// Criteria revocation stands on its own; only the session executor carries the dependency.
func (s *ValidatorTestSuite) TestValidateCompanionExecutors_CriteriaRevocationAlone() {
	s.Nil(s.v.validateCompanionExecutors(providers.FlowTypeAdministration,
		companionNodes(executor.ExecutorNameCriteriaRevocation)))
}

func (s *ValidatorTestSuite) TestValidateCompanionExecutors_UnrelatedFlowUnaffected() {
	s.Nil(s.v.validateCompanionExecutors(providers.FlowTypeAdministration, companionNodes("AuthAssertExecutor")))
}

// ---------------------------------------------------------------------------
// Tests for validateRequiredExecutors
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateDeviceGrantConstraints() {
	tests := []struct {
		name     string
		change   func([]providers.NodeDefinition)
		wantCode string
	}{
		{name: "valid", change: func([]providers.NodeDefinition) {}},
		{
			name: "missing device code executor",
			change: func(nodes []providers.NodeDefinition) {
				nodes[1].Executor.Name = "CredentialsAuthExecutor"
			},
			wantCode: ErrorInvalidExecutorConfig.Code,
		},
		{
			name: "call before verification",
			change: func(nodes []providers.NodeDefinition) {
				nodes[0].OnSuccess = "call"
				nodes[3].OnSuccess = "verify"
				nodes[1].OnSuccess = "end"
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
		{
			name: "incomplete code entry bypasses verification",
			change: func(nodes []providers.NodeDefinition) {
				nodes[2].Prompts[0].Action.NextNode = "call"
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
		{
			name: "condition skips verification",
			change: func(nodes []providers.NodeDefinition) {
				nodes[1].Condition = &providers.ConditionDefinition{OnSkip: "call"}
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			nodes := deviceGrantValidationNodes()
			tt.change(nodes)
			err := s.v.validateFlowTypeBasedConstraints(providers.FlowTypeDeviceGrant, nodes)
			if tt.wantCode == "" {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(tt.wantCode, err.Code)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateCIBAConstraints() {
	tests := []struct {
		name     string
		change   func([]providers.NodeDefinition)
		wantCode string
	}{
		{name: "valid", change: func([]providers.NodeDefinition) {}},
		{
			name: "missing invite executor",
			change: func(nodes []providers.NodeDefinition) {
				nodes[1].Executor.Name = "CredentialsAuthExecutor"
			},
			wantCode: ErrorInvalidExecutorConfig.Code,
		},
		{
			name: "no call node",
			change: func(nodes []providers.NodeDefinition) {
				nodes[3].Prompts[0].Action.NextNode = endNode
				nodes[4].Type = string(common.NodeTypeTaskExecution)
				nodes[4].Flow = nil
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
		{
			name: "call before the approval link is verified",
			change: func(nodes []providers.NodeDefinition) {
				nodes[0].OnSuccess = cibaCallNodeID
				nodes[1].OnSuccess = endNode
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
		{
			name: "an invite that only generates the link does not count",
			change: func(nodes []providers.NodeDefinition) {
				nodes[1].Executor.Mode = "generate"
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
		{
			name: "incomplete verification bypasses it",
			change: func(nodes []providers.NodeDefinition) {
				nodes[2].Prompts[0].Action.NextNode = cibaCallNodeID
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
		{
			name: "condition skips verification",
			change: func(nodes []providers.NodeDefinition) {
				nodes[1].Condition = &providers.ConditionDefinition{OnSkip: cibaCallNodeID}
			},
			wantCode: ErrorInvalidNodeConfig.Code,
		},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			nodes := cibaValidationNodes()
			tt.change(nodes)
			err := s.v.validateFlowTypeBasedConstraints(providers.FlowTypeCIBA, nodes)
			if tt.wantCode == "" {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(tt.wantCode, err.Code)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateCallTargetTypes() {
	tests := []struct {
		name     string
		flowType providers.FlowType
		target   *providers.CompleteFlowDefinition
		storeErr error
		wantCode string
	}{
		{name: "ciba calls an authentication flow", flowType: providers.FlowTypeCIBA,
			target: &providers.CompleteFlowDefinition{FlowType: providers.FlowTypeAuthentication}},
		{name: "device grant calls an authentication flow", flowType: providers.FlowTypeDeviceGrant,
			target: &providers.CompleteFlowDefinition{FlowType: providers.FlowTypeAuthentication}},
		{name: "ciba calls another flow type", flowType: providers.FlowTypeCIBA,
			target:   &providers.CompleteFlowDefinition{FlowType: providers.FlowTypeRegistration},
			wantCode: ErrorInvalidNodeConfig.Code},
		{name: "ciba calls a flow that is not there", flowType: providers.FlowTypeCIBA,
			storeErr: errFlowNotFound, wantCode: ErrorFlowNotFound.Code},
		{name: "ciba target cannot be read", flowType: providers.FlowTypeCIBA,
			storeErr: errors.New("db down"), wantCode: tidcommon.InternalServerError.Code},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			store := newFlowStoreInterfaceMock(s.T())
			store.EXPECT().GetFlowByID(mock.Anything, "authentication-flow-id").Return(tt.target, tt.storeErr)
			v := &flowValidator{flowStore: store, logger: s.v.logger}

			err := v.validateCallTargetTypes(context.Background(), tt.flowType, cibaValidationNodes())

			if tt.wantCode == "" {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(tt.wantCode, err.Code)
		})
	}

	s.Run("without a flow store the check is deferred", func() {
		v := &flowValidator{logger: s.v.logger}
		s.Nil(v.validateCallTargetTypes(context.Background(), providers.FlowTypeCIBA, cibaValidationNodes()))
	})

	s.Run("a flow type that calls no Authentication flow has no rule to check", func() {
		store := newFlowStoreInterfaceMock(s.T())
		v := &flowValidator{flowStore: store, logger: s.v.logger}
		s.Nil(v.validateCallTargetTypes(context.Background(), providers.FlowTypeRegistration, cibaValidationNodes()))
		s.Nil(validateAuthenticationCall(providers.FlowTypeRegistration, nil))
	})
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_AuthAssertMissingInAuthentication() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "CredentialsAuthExecutor"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeAuthentication, nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_AuthAssertPresentInAuthentication() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "AuthAssertExecutor"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeAuthentication, nodes)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_ProvisioningMissingInRegistration() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "UserTypeResolver"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeRegistration, nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_TypeResolverNotRequiredInRegistration() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "ProvisioningExecutor"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeRegistration, nodes)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_AllRequiredPresentInRegistration() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task1"},
		{
			ID: "task1", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "ProvisioningExecutor"},
			OnSuccess: "task2",
		},
		{
			ID: "task2", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "UserTypeResolver"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeRegistration, nodes)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_RecoveryHasNoRequirements() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task"},
		{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "CredentialsAuthExecutor"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeRecovery, nodes)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateRequiredExecutors_UserOnboardingBothRequired() {
	nodesWithBoth := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "task1"},
		{
			ID: "task1", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "ProvisioningExecutor"},
			OnSuccess: "task2",
		},
		{
			ID: "task2", Type: string(common.NodeTypeTaskExecution),
			Executor:  &providers.ExecutorDefinition{Name: "UserTypeResolver"},
			OnSuccess: "end",
		},
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateRequiredExecutors(providers.FlowTypeUserOnboarding, nodesWithBoth)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// Tests for validateTypeResolverBeforeProvisioning
// ---------------------------------------------------------------------------

func typeResolverTestNode(id, executorName, onSuccess string) providers.NodeDefinition {
	return providers.NodeDefinition{
		ID: id, Type: string(common.NodeTypeTaskExecution),
		Executor:  &providers.ExecutorDefinition{Name: executorName},
		OnSuccess: onSuccess,
	}
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_ResolverOnEveryRoute() {
	for _, resolver := range []string{"UserTypeResolver", "AgentTypeResolver"} {
		s.Run(resolver, func() {
			nodes := []providers.NodeDefinition{
				{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "resolver"},
				typeResolverTestNode("resolver", resolver, "provision"),
				typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
				{ID: "end", Type: string(common.NodeTypeEnd)},
			}
			s.Nil(validateTypeResolverBeforeProvisioning(nodes))
		})
	}
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_ResolverOnEachBranch() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "choice"},
		{
			ID: "choice", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{
				{Action: &providers.ActionDefinition{Ref: "user", NextNode: "user_resolver"}},
				{Action: &providers.ActionDefinition{Ref: "agent", NextNode: "agent_resolver"}},
			},
		},
		typeResolverTestNode("user_resolver", "UserTypeResolver", "provision"),
		typeResolverTestNode("agent_resolver", "AgentTypeResolver", "provision"),
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	s.Nil(validateTypeResolverBeforeProvisioning(nodes))
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_NoResolver() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "provision"},
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := validateTypeResolverBeforeProvisioning(nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
	s.Equal("provision", err.ErrorDescription.Params["nodeID"])
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_ResolverAfterProvisioning() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "provision"},
		typeResolverTestNode("provision", "ProvisioningExecutor", "resolver"),
		typeResolverTestNode("resolver", "UserTypeResolver", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := validateTypeResolverBeforeProvisioning(nodes)
	s.Require().NotNil(err)
	s.Equal("provision", err.ErrorDescription.Params["nodeID"])
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_BranchBypassesResolver() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "choice"},
		{
			ID: "choice", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{
				{Action: &providers.ActionDefinition{Ref: "agent", NextNode: "agent_resolver"}},
				{Action: &providers.ActionDefinition{Ref: "direct", NextNode: "direct_provision"}},
			},
		},
		typeResolverTestNode("agent_resolver", "AgentTypeResolver", "provision"),
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		typeResolverTestNode("direct_provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := validateTypeResolverBeforeProvisioning(nodes)
	s.Require().NotNil(err)
	s.Equal("direct_provision", err.ErrorDescription.Params["nodeID"])
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_SkippedResolverDoesNotCount() {
	resolver := typeResolverTestNode("resolver", "UserTypeResolver", "provision")
	resolver.Condition = &providers.ConditionDefinition{Key: "never", Value: "always", OnSkip: "provision"}
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "resolver"},
		resolver,
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := validateTypeResolverBeforeProvisioning(nodes)
	s.Require().NotNil(err)
	s.Equal("provision", err.ErrorDescription.Params["nodeID"])
}

func (s *ValidatorTestSuite) TestValidateTypeResolverBeforeProvisioning_SkippedResolverFallsBackToAnother() {
	userResolver := typeResolverTestNode("user_resolver", "UserTypeResolver", "provision")
	userResolver.Condition = &providers.ConditionDefinition{Key: "k", Value: "v", OnSkip: "agent_resolver"}
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "user_resolver"},
		userResolver,
		typeResolverTestNode("agent_resolver", "AgentTypeResolver", "provision"),
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	s.Nil(validateTypeResolverBeforeProvisioning(nodes))
}

func (s *ValidatorTestSuite) TestValidateFlowTypeBasedConstraints_TypeResolverBeforeProvisioning() {
	agentOnly := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "resolver"},
		typeResolverTestNode("resolver", "AgentTypeResolver", "provision"),
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	noResolver := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "provision"},
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	s.Nil(s.v.validateFlowTypeBasedConstraints(providers.FlowTypeRegistration, agentOnly))
	err := s.v.validateFlowTypeBasedConstraints(providers.FlowTypeRegistration, noResolver)
	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.type_resolver_missing_before_provisioning_description", err.ErrorDescription.Key)
}

func (s *ValidatorTestSuite) TestValidateFlowTypeBasedConstraints_UserOnboardingRequiresUserTypeResolver() {
	agentOnly := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "resolver"},
		typeResolverTestNode("resolver", "AgentTypeResolver", "provision"),
		typeResolverTestNode("provision", "ProvisioningExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	err := s.v.validateFlowTypeBasedConstraints(providers.FlowTypeUserOnboarding, agentOnly)
	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.required_executor_missing_description", err.ErrorDescription.Key)
	s.Equal("UserTypeResolver", err.ErrorDescription.Params["executorName"])
}

func (s *ValidatorTestSuite) TestValidateFlowTypeBasedConstraints_AuthenticationProvisioningNeedsNoResolver() {
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: "provision"},
		typeResolverTestNode("provision", "ProvisioningExecutor", "assert"),
		typeResolverTestNode("assert", "AuthAssertExecutor", "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	s.Nil(s.v.validateFlowTypeBasedConstraints(providers.FlowTypeAuthentication, nodes))
}

// ---------------------------------------------------------------------------
// Tests for validateExecutorConstraints
// ---------------------------------------------------------------------------

type ValidatorServiceTestSuite struct {
	suite.Suite
	v                    *flowValidator
	mockExecutorRegistry *executormock.ExecutorRegistryInterfaceMock
}

func TestValidatorServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatorServiceTestSuite))
}

func (s *ValidatorServiceTestSuite) SetupTest() {
	s.mockExecutorRegistry = executormock.NewExecutorRegistryInterfaceMock(s.T())
	s.v = &flowValidator{
		executorRegistry: s.mockExecutorRegistry,
	}
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_UnsupportedMode() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"send", "verify"},
	}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec", Mode: "generate"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_SupportedMode() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"send", "verify"},
	}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec", Mode: "send"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_ModeRequiredWhenNotSpecified() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"send", "verify"},
	}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_DefaultModeAccepted() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		DefaultMode:    "send",
		SupportedModes: []string{"send", "verify"},
	}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_UnsupportedFlowType() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedFlowTypes: []providers.FlowType{providers.FlowTypeAuthentication},
	}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeRecovery)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_SupportedFlowType() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedFlowTypes: []providers.FlowType{providers.FlowTypeAuthentication},
	}, nil)
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_MissingRequiredProperty() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "emailTemplate", IsRequired: true},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredPropertyPresent() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "emailTemplate", IsRequired: true},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{"emailTemplate": "welcome-email"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_UnsupportedProperty() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "emailTemplate", IsRequired: true},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{"emailTemplate": "welcome-email", "unknownProp": "value"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_NoSupportedPropertiesAcceptsAny() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{"mode": "agent"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_OptionalPropertyOmitted() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "emailTemplate", IsRequired: true},
			{Property: "timeout"},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{"emailTemplate": "welcome-email"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_NoMetaSkipsChecks() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(nil, fmt.Errorf("not found"))
	node := &providers.NodeDefinition{
		ID:       "task",
		Executor: &providers.ExecutorDefinition{Name: "my-exec", Mode: "anything"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredForModes_MatchingModeMissing() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"challenge", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "relyingPartyId", IsRequired: true, ApplicableModes: []string{"challenge"}},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec", Mode: "challenge"},
		Properties: map[string]interface{}{},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredForModes_NonMatchingModeSkipped() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"challenge", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "relyingPartyId", IsRequired: true, ApplicableModes: []string{"challenge"}},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec", Mode: "verify"},
		Properties: map[string]interface{}{},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredForModes_MatchingModePresent() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"challenge", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "relyingPartyId", IsRequired: true, ApplicableModes: []string{"challenge"}},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec", Mode: "challenge"},
		Properties: map[string]interface{}{"relyingPartyId": "example.com"},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredForModes_EmptyModesEnforcedForAll() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		SupportedModes: []string{"challenge", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "emailTemplate", IsRequired: true},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec", Mode: "verify"},
		Properties: map[string]interface{}{},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredForModes_DefaultModeMatching() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		DefaultMode:    "challenge",
		SupportedModes: []string{"challenge", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "relyingPartyId", IsRequired: true, ApplicableModes: []string{"challenge"}},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
}

func (s *ValidatorServiceTestSuite) TestValidateExecutorConstraints_RequiredForModes_DefaultModeNonMatching() {
	s.mockExecutorRegistry.On("GetExecutorMeta", "my-exec").Return(&providers.ExecutorMeta{
		DefaultMode:    "verify",
		SupportedModes: []string{"challenge", "verify"},
		SupportedProperties: []providers.ExecutorSupportedProperties{
			{Property: "relyingPartyId", IsRequired: true, ApplicableModes: []string{"challenge"}},
		},
	}, nil)
	node := &providers.NodeDefinition{
		ID:         "task",
		Executor:   &providers.ExecutorDefinition{Name: "my-exec"},
		Properties: map[string]interface{}{},
	}
	err := s.v.validateExecutorMeta(node, providers.FlowTypeAuthentication)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// Tests for validateSSOCheckExecutor
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateSSOCheckExecutor_ValidPair() {
	nodes := []providers.NodeDefinition{
		{
			ID: "sso-check", Type: string(common.NodeTypeTaskExecution),
			Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
			Properties: map[string]interface{}{common.NodePropertyCheckpointRef: "session"},
		},
		{
			ID: "session", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameSession},
		},
	}
	index, _ := buildNodeIndex(nodes)
	err := s.v.validateSSOCheckExecutor(&nodes[0], index)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateSSOCheckExecutor_CheckpointRefNotString() {
	node := &providers.NodeDefinition{
		ID:         "sso-check",
		Type:       string(common.NodeTypeTaskExecution),
		Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
		Properties: map[string]interface{}{common.NodePropertyCheckpointRef: 123},
	}
	err := s.v.validateSSOCheckExecutor(node, nil)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "checkpointRef must be a string")
}

func (s *ValidatorTestSuite) TestValidateSSOCheckExecutor_CheckpointRefNonExistentNode() {
	node := &providers.NodeDefinition{
		ID:         "sso-check",
		Type:       string(common.NodeTypeTaskExecution),
		Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
		Properties: map[string]interface{}{common.NodePropertyCheckpointRef: "missing-node"},
	}
	index := map[string]*providers.NodeDefinition{"sso-check": node}
	err := s.v.validateSSOCheckExecutor(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidNodeReference.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "non-existent node")
}

func (s *ValidatorTestSuite) TestValidateSSOCheckExecutor_CheckpointRefNotSessionExecutor() {
	otherTask := &providers.NodeDefinition{
		ID:       "other-task",
		Type:     string(common.NodeTypeTaskExecution),
		Executor: &providers.ExecutorDefinition{Name: "CredentialsAuthExecutor"},
	}
	node := &providers.NodeDefinition{
		ID:         "sso-check",
		Type:       string(common.NodeTypeTaskExecution),
		Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
		Properties: map[string]interface{}{common.NodePropertyCheckpointRef: "other-task"},
	}
	index := map[string]*providers.NodeDefinition{"sso-check": node, "other-task": otherTask}
	err := s.v.validateSSOCheckExecutor(node, index)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "must reference a SessionExecutor node")
}

// ---------------------------------------------------------------------------
// Tests for validateSessionExecutor
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateSessionExecutor_ReferencedBySSOCheck() {
	nodes := []providers.NodeDefinition{
		{
			ID: "sso-check", Type: string(common.NodeTypeTaskExecution),
			Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
			Properties: map[string]interface{}{common.NodePropertyCheckpointRef: "session"},
		},
		{
			ID: "session", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameSession},
		},
	}
	err := s.v.validateSessionExecutor(&nodes[1], nodes)
	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateSessionExecutor_OrphanSessionExecutor() {
	nodes := []providers.NodeDefinition{
		{
			ID: "session", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameSession},
		},
	}
	err := s.v.validateSessionExecutor(&nodes[0], nodes)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
	s.Contains(err.ErrorDescription.DefaultValue, "not referenced by any SSOCheckExecutor")
}

func (s *ValidatorTestSuite) TestValidateSessionExecutor_MultiplePairsValid() {
	nodes := []providers.NodeDefinition{
		{
			ID: "sso-check-1", Type: string(common.NodeTypeTaskExecution),
			Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
			Properties: map[string]interface{}{common.NodePropertyCheckpointRef: "session-1"},
		},
		{
			ID: "session-1", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameSession},
		},
		{
			ID: "sso-check-2", Type: string(common.NodeTypeTaskExecution),
			Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameSSOCheck},
			Properties: map[string]interface{}{common.NodePropertyCheckpointRef: "session-2"},
		},
		{
			ID: "session-2", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameSession},
		},
	}
	err := s.v.validateSessionExecutor(&nodes[1], nodes)
	s.Nil(err)
	err = s.v.validateSessionExecutor(&nodes[3], nodes)
	s.Nil(err)
}

// ---------------------------------------------------------------------------
// Tests for the linking executor constraints
// ---------------------------------------------------------------------------

// linkingFlowNodes returns a linking node wired to a downstream LOGIN_OPTIONS node whose only
// chooser option leads to a CredentialsAuthExecutor node, so the derivation can resolve a method
// for it. onIncomplete is set only when incompleteTarget is non-empty, so the missing-edge case can
// use the same helper.
func linkingFlowNodes(incompleteTarget string) []providers.NodeDefinition {
	return []providers.NodeDefinition{
		{
			ID:           "linking",
			Type:         string(common.NodeTypeTaskExecution),
			Executor:     &providers.ExecutorDefinition{Name: executor.ExecutorNameAccountLinking},
			OnSuccess:    "provisioning",
			OnIncomplete: incompleteTarget,
		},
		{
			ID:      "login_options",
			Type:    string(common.NodeTypePrompt),
			Variant: providers.NodeVariantLoginOptions,
			Prompts: []providers.PromptDefinition{
				{Action: &providers.ActionDefinition{Ref: "verify_password", NextNode: "credentials_auth"}},
			},
		},
		{
			ID:   "credentials_auth",
			Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{
				Name: executor.ExecutorNameCredentialsAuth,
				Inputs: []providers.InputDefinition{
					{Identifier: "password", Type: providers.InputTypePassword, Required: true},
				},
			},
			OnSuccess: "linking",
		},
	}
}

func nodeIndexFor(nodes []providers.NodeDefinition) map[string]*providers.NodeDefinition {
	nodeIndex := make(map[string]*providers.NodeDefinition, len(nodes))
	for i := range nodes {
		nodeIndex[nodes[i].ID] = &nodes[i]
	}
	return nodeIndex
}

// federatedLinkingNode returns a federated auth executor node whose success edge enters the linking
// node.
func federatedLinkingNode() providers.NodeDefinition {
	return providers.NodeDefinition{
		ID:        "federated_login",
		Type:      string(common.NodeTypeTaskExecution),
		Executor:  &providers.ExecutorDefinition{Name: executor.ExecutorNameOAuth},
		OnSuccess: "linking",
	}
}

// A matched account comes back as a candidate the node forwards for verification, so a missing
// onIncomplete is a broken flow.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingRequiresOnIncomplete() {
	nodes := linkingFlowNodes("")

	err := s.v.validateExecutorSpecificConstraints(
		&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

	s.NotNil(err)
}

func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingValid() {
	nodes := linkingFlowNodes("login_options")

	err := s.v.validateExecutorSpecificConstraints(
		&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

	s.Nil(err)
}

// An AccountLinkingExecutor's onIncomplete requirement is unconditional: it does not care whether
// the target PROMPT node is a LOGIN_OPTIONS chooser or a plain confirmation prompt.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingOnIncompleteConfirmationPromptValid() {
	nodes := linkingFlowNodes("login_options")
	nodes[1].Variant = ""

	err := s.v.validateExecutorSpecificConstraints(
		&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

	s.Nil(err)
}

// linkingPromptNodes forwards the linking node to the linking prompt, with each of its two actions
// pointing where the case asks, and a CALL node that runs the verification flow.
func linkingPromptNodes(confirmTarget, rejectTarget string) []providers.NodeDefinition {
	return append(linkingFlowNodes("linking_prompt"), providers.NodeDefinition{
		ID:   "linking_prompt",
		Type: string(common.NodeTypePrompt),
		Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{
				Ref: "link_account", Type: string(common.ActionTypeConfirm), NextNode: confirmTarget}},
			{Action: &providers.ActionDefinition{
				Ref: "use_new_account", Type: string(common.ActionTypeReject), NextNode: rejectTarget}},
		},
	}, providers.NodeDefinition{
		ID:        "verify_call",
		Type:      string(common.NodeTypeCall),
		Flow:      &providers.FlowReferenceDefinition{Ref: "verify-flow"},
		OnSuccess: "linking",
	})
}

// A prompt forwards the action type it raised to the node that action points at and no further, so
// a refusal routed anywhere but the linking node is inert: at runtime the node sees no refusal and
// reports a verification that nobody completed. The confirmation may call a verification flow or run
// verification steps in this frame that lead back to the linking node.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingDecisionActionRouting() {
	cases := []struct {
		name          string
		confirmTarget string
		rejectTarget  string
		valid         bool
	}{
		{"confirmation calls the verification flow", "verify_call", "linking", true},
		{"confirmation verifies in this frame", "login_options", "linking", true},
		{"refusal must point back at the node", "verify_call", "credentials_auth", false},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			nodes := linkingPromptNodes(tc.confirmTarget, tc.rejectTarget)

			err := s.v.validateExecutorSpecificConstraints(
				&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

			if tc.valid {
				s.Nil(err)
				return
			}
			s.NotNil(err)
		})
	}
}

// In-frame verification runs before the linking node restores its checkpoint and checks the
// verified account, so every way out of it has to pass through the linking node.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingVerificationSegment() {
	cases := []struct {
		name        string
		wire        func(nodes []providers.NodeDefinition) []providers.NodeDefinition
		key         string
		segmentNode string
	}{
		{
			name: "provisioning before returning",
			wire: func(nodes []providers.NodeDefinition) []providers.NodeDefinition {
				nodes[2].OnFailure = "provisioning"
				return append(nodes, providers.NodeDefinition{
					ID:       "provisioning",
					Type:     string(common.NodeTypeTaskExecution),
					Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameProvisioning},
				})
			},
			key:         "error.flowmgtservice.linking_verification_segment_forbidden_node_description",
			segmentNode: "provisioning",
		},
		{
			name: "ending the flow before returning",
			wire: func(nodes []providers.NodeDefinition) []providers.NodeDefinition {
				nodes[2].OnFailure = "finish"
				return append(nodes, providers.NodeDefinition{ID: "finish", Type: string(common.NodeTypeEnd)})
			},
			key:         "error.flowmgtservice.linking_verification_segment_forbidden_node_description",
			segmentNode: "finish",
		},
		{
			name: "never returning",
			wire: func(nodes []providers.NodeDefinition) []providers.NodeDefinition {
				nodes[2].OnSuccess = ""
				return nodes
			},
			key: "error.flowmgtservice.linking_verification_segment_not_returning_description",
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			nodes := tc.wire(linkingPromptNodes("login_options", "linking"))

			err := s.v.validateExecutorSpecificConstraints(
				&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

			s.Require().NotNil(err)
			s.Equal(tc.key, err.ErrorDescription.Key)
			s.Equal(tc.segmentNode, err.ErrorDescription.Params["segmentNodeID"])
		})
	}
}

// The linking node settles only on the pass that follows the verification flow, so a CALL node that
// returns anywhere else leaves the verified account unchecked and the link unrecorded.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingVerificationCallMustReturn() {
	nodes := linkingPromptNodes("verify_call", "linking")
	nodes[len(nodes)-1].OnSuccess = "provisioning"

	err := s.v.validateExecutorSpecificConstraints(
		&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.linking_verification_call_not_returning_description",
		err.ErrorDescription.Key)
	s.Equal("verify_call", err.ErrorDescription.Params["callNodeID"])
}

// linkingFailureNodes is linkingPromptNodes with the linking node failing to an error prompt whose
// one action points at retryTarget, and a federated sign-in node that enters the linking node.
func linkingFailureNodes(retryTarget string) []providers.NodeDefinition {
	nodes := linkingPromptNodes("verify_call", "linking")
	nodes[0].OnFailure = "linking_error"
	return append(nodes, providers.NodeDefinition{
		ID:   "linking_error",
		Type: string(common.NodeTypePrompt),
		Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{Ref: "try_again", NextNode: retryTarget}},
		},
	}, federatedLinkingNode(), providers.NodeDefinition{ID: "finish", Type: string(common.NodeTypeEnd)})
}

// A failure ends the linking node's cycle with whoever verified still authenticated, so a path from
// its onFailure back to it must sign in at a connection first. Otherwise the node would complete as
// that account with no link written.
func (s *ValidatorTestSuite) TestValidateExecutorSpecificConstraints_LinkingFailurePath() {
	signInFails := func() []providers.NodeDefinition {
		nodes := append(linkingFailureNodes("federated_login"), providers.NodeDefinition{
			ID:   "sign_in_error",
			Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{
				{Action: &providers.ActionDefinition{Ref: "continue", NextNode: "linking"}},
			},
		})
		nodeIndexFor(nodes)["federated_login"].OnFailure = "sign_in_error"
		return nodes
	}
	cases := []struct {
		name  string
		nodes []providers.NodeDefinition
		valid bool
	}{
		{"retry straight back to the node", linkingFailureNodes("linking"), false},
		{"retry through the linking prompt", linkingFailureNodes("linking_prompt"), false},
		{"back through a federated sign-in that fails", signInFails(), false},
		{"back through a federated sign-in", linkingFailureNodes("federated_login"), true},
		{"never back", linkingFailureNodes("finish"), true},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			nodes := tc.nodes

			err := s.v.validateExecutorSpecificConstraints(
				&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAuthentication)

			if tc.valid {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal("error.flowmgtservice.linking_failure_path_returns_description", err.ErrorDescription.Key)
			s.Equal("linking_error", err.ErrorDescription.Params["failureNodeID"])
		})
	}
}

// A system flow is validated as one: only the SYSTEM type, and no node that waits for input, which the
// flow API's validation does not accept as a type at all.
func (s *ValidatorTestSuite) TestValidateSystemFlowDefinition() {
	flow := minimalValidFlow()
	flow.FlowType = providers.FlowTypeSystem
	s.Equal(&ErrorInvalidFlowType, s.v.ValidateFlowDefinition(context.Background(), flow))

	flow.FlowType = providers.FlowTypeAuthentication
	s.Equal(&ErrorInvalidFlowType, s.v.ValidateSystemFlowDefinition(context.Background(), flow))

	flow.FlowType = providers.FlowTypeSystem
	flow.Nodes = append(flow.Nodes, providers.NodeDefinition{ID: "ask", Type: string(common.NodeTypePrompt)})
	svcErr := s.v.ValidateSystemFlowDefinition(context.Background(), flow)
	s.Require().NotNil(svcErr)
	s.Equal("ask", svcErr.ErrorDescription.Params["nodeID"])
}

// ouResolverSSOFlow is a sign-in flow that wraps a credentials step in an SSO checkpoint, with an OU resolver
// placed before Check SSO, between the step and Save/Load Session, after Save/Load Session, or after it behind a
// prompt.
func ouResolverSSOFlow(placement string) []providers.NodeDefinition {
	task := func(id, name, next string) providers.NodeDefinition {
		return providers.NodeDefinition{ID: id, Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: name}, OnSuccess: next}
	}
	nextAfter := func(at, next string) string {
		if placement == at {
			return "resolve_ou"
		}
		return next
	}
	resolverNext := map[string]string{
		"before": "sso_check", "between": "session", "after": "assert", "after a prompt": "assert",
	}[placement]
	sessionNext := nextAfter("after", "assert")
	if placement == "after a prompt" {
		sessionNext = "pick"
	}

	ssoCheck := task("sso_check", executor.ExecutorNameSSOCheck, "session")
	ssoCheck.OnFailure = "login"
	ssoCheck.Properties = map[string]interface{}{common.NodePropertyCheckpointRef: "session"}
	nodes := []providers.NodeDefinition{
		{ID: "start", Type: string(common.NodeTypeStart), OnSuccess: nextAfter("before", "sso_check")},
		ssoCheck,
		{ID: "login", Type: string(common.NodeTypePrompt), Prompts: []providers.PromptDefinition{
			{Action: &providers.ActionDefinition{Ref: "submit", NextNode: "credentials"}}}},
		task("credentials", executor.ExecutorNameCredentialsAuth, nextAfter("between", "session")),
		task("session", executor.ExecutorNameSession, sessionNext),
		task("resolve_ou", executor.ExecutorNameOUResolver, resolverNext),
		task("assert", executor.ExecutorNameAuthAssert, "end"),
		{ID: "end", Type: string(common.NodeTypeEnd)},
	}
	if placement == "after a prompt" {
		nodes = append(nodes, providers.NodeDefinition{ID: "pick", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{
				{Action: &providers.ActionDefinition{Ref: "next", NextNode: "resolve_ou"}}}})
	}
	return nodes
}

func (s *ValidatorTestSuite) TestValidateOUResolverPlacement() {
	tests := []struct {
		placement   string
		flowType    providers.FlowType
		wantRefused bool
	}{
		{"before", providers.FlowTypeAuthentication, false},
		{"between", providers.FlowTypeAuthentication, false},
		{"after", providers.FlowTypeAuthentication, true},
		{"after a prompt", providers.FlowTypeAuthentication, true},
		{"after", providers.FlowTypeRegistration, false},
		{"after", providers.FlowTypeUserOnboarding, false},
	}
	for _, tc := range tests {
		s.Run(tc.placement+" in "+string(tc.flowType), func() {
			err := validateOUResolverPlacement(tc.flowType, ouResolverSSOFlow(tc.placement))

			if !tc.wantRefused {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorOUResolverAfterSession.Code, err.Code)
			s.Equal(map[string]string{"nodeID": "resolve_ou", "sessionNodeID": "session"},
				err.ErrorDescription.Params)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateFlowTypeBasedConstraints_RefusesOUResolverAfterSession() {
	err := s.v.validateFlowTypeBasedConstraints(providers.FlowTypeAuthentication, ouResolverSSOFlow("after"))

	s.Require().NotNil(err)
	s.Equal(ErrorOUResolverAfterSession.Code, err.Code)
}

func ouResolverNode(properties map[string]interface{}) []providers.NodeDefinition {
	return []providers.NodeDefinition{{
		ID: "ou", Type: string(common.NodeTypeTaskExecution),
		Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameOUResolver},
		Properties: properties,
	}}
}

func (s *ValidatorTestSuite) TestValidateOUResolverExecutor() {
	const missing = "error.flowmgtservice.missing_required_executor_property_description"
	const unsupported = "error.flowmgtservice.unsupported_ou_resolver_property_description"
	const invalidValue = "error.flowmgtservice.invalid_ou_resolver_property_value_description"
	auth, reg := providers.FlowTypeAuthentication, providers.FlowTypeRegistration

	tests := []struct {
		name         string
		flowType     providers.FlowType
		properties   map[string]interface{}
		wantKey      string
		wantProperty string
	}{
		{"AuthPromptWithoutParent", auth,
			map[string]interface{}{"resolveFrom": "prompt"}, missing, "parentOuId"},
		{"AuthPromptBlankParent", auth,
			map[string]interface{}{"resolveFrom": "prompt", "parentOuId": "  "}, missing, "parentOuId"},
		{"AuthPromptWithParent", auth,
			map[string]interface{}{"resolveFrom": "prompt", "parentOuId": "ou-1"}, "", ""},
		{"AuthCallerWithoutParent", auth,
			map[string]interface{}{"resolveFrom": "caller"}, "", ""},
		{"RegistrationPromptWithoutParent", reg,
			map[string]interface{}{"resolveFrom": "prompt"}, "", ""},
		{"AuthCallerWithParent", auth,
			map[string]interface{}{"resolveFrom": "caller", "parentOuId": "ou-1"}, unsupported, "parentOuId"},
		{"AuthPromptAllWithParent", auth,
			map[string]interface{}{"resolveFrom": "promptAll", "parentOuId": "ou-1"}, unsupported, "parentOuId"},
		{"RegistrationPromptWithParent", reg,
			map[string]interface{}{"resolveFrom": "prompt", "parentOuId": "ou-1"}, unsupported, "parentOuId"},
		{"RegistrationPromptBlankParent", reg,
			map[string]interface{}{"resolveFrom": "prompt", "parentOuId": ""}, "", ""},
		{"CallerDirectChildrenOnly", reg,
			map[string]interface{}{"resolveFrom": "caller", "directChildrenOnly": true},
			unsupported, "directChildrenOnly"},
		{"PromptAllDirectChildrenOnly", reg,
			map[string]interface{}{"resolveFrom": "promptAll", "directChildrenOnly": true},
			unsupported, "directChildrenOnly"},
		{"CallerDirectChildrenOnlyFalse", reg,
			map[string]interface{}{"resolveFrom": "caller", "directChildrenOnly": false}, "", ""},
		{"RegistrationPromptDirectChildrenOnly", reg,
			map[string]interface{}{"resolveFrom": "prompt", "directChildrenOnly": true}, "", ""},
		{"StringDirectChildrenOnly", reg,
			map[string]interface{}{"resolveFrom": "prompt", "directChildrenOnly": "true"},
			invalidValue, "directChildrenOnly"},
		{"NonStringParentOuId", auth,
			map[string]interface{}{"resolveFrom": "prompt", "parentOuId": 7}, invalidValue, "parentOuId"},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			nodes := ouResolverNode(tc.properties)

			err := s.v.validateExecutorSpecificConstraints(&nodes[0], nodeIndexFor(nodes), nodes, tc.flowType)

			if tc.wantKey == "" {
				s.Nil(err)
				return
			}
			s.NotNil(err)
			s.Equal(tc.wantKey, err.ErrorDescription.Key)
			s.Equal(tc.wantProperty, err.ErrorDescription.Params["propertyKey"])
		})
	}
}

func (s *ValidatorTestSuite) TestValidateAgentTypeResolverExecutor() {
	const wildcard = "error.flowmgtservice.agent_type_wildcard_not_supported_description"

	tests := []struct {
		name       string
		properties map[string]interface{}
		wantKey    string
	}{
		{"NoProperties", nil, ""},
		{"Handles", map[string]interface{}{"allowedAgentTypes": []interface{}{"default", "support-agents"}}, ""},
		{"EmptyList", map[string]interface{}{"allowedAgentTypes": []interface{}{}}, ""},
		{"WildcardAlone", map[string]interface{}{"allowedAgentTypes": []interface{}{"*"}}, wildcard},
		{"WildcardWithHandles", map[string]interface{}{"allowedAgentTypes": []interface{}{"default", "*"}}, wildcard},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			nodes := []providers.NodeDefinition{{
				ID: "agent_type", Type: string(common.NodeTypeTaskExecution),
				Executor:   &providers.ExecutorDefinition{Name: executor.ExecutorNameAgentTypeResolver},
				Properties: tc.properties,
			}}

			err := s.v.validateExecutorSpecificConstraints(
				&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeAdministration)

			if tc.wantKey == "" {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal(tc.wantKey, err.ErrorDescription.Key)
			s.Equal("agent_type", err.ErrorDescription.Params["nodeID"])
			s.Equal("allowedAgentTypes", err.ErrorDescription.Params["propertyKey"])
		})
	}
}

// attributeVerificationNodes is a flow running AttributeVerificationExecutor in each of the given modes.
func attributeVerificationNodes(modes ...string) []providers.NodeDefinition {
	names := make([]string, len(modes))
	for i := range modes {
		names[i] = executor.ExecutorNameAttributeVerification
	}
	nodes := companionNodes(names...)
	for i, mode := range modes {
		nodes[i+1].Executor.Mode = mode
	}
	return nodes
}

// A flow of any type that prepares a contact must record it, and one that records must prepare.
func (s *ValidatorTestSuite) TestValidateCompanionExecutors_AttributeVerificationPair() {
	s.Nil(s.v.validateCompanionExecutors(providers.FlowTypeAdministration,
		attributeVerificationNodes(executor.ExecutorModePrepare, executor.ExecutorModeRecord)))

	for name, test := range map[string]struct {
		modes   []string
		missing string
	}{
		"prepare without record": {[]string{executor.ExecutorModePrepare}, executor.ExecutorModeRecord},
		"record without prepare": {[]string{executor.ExecutorModeRecord}, executor.ExecutorModePrepare},
		"two prepares": {[]string{executor.ExecutorModePrepare, executor.ExecutorModePrepare},
			executor.ExecutorModeRecord},
	} {
		s.Run(name, func() {
			err := s.v.validateCompanionExecutors(providers.FlowTypeAdministration,
				attributeVerificationNodes(test.modes...))

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.companion_executor_missing_description", err.ErrorDescription.Key)
			s.Equal(executor.ExecutorNameAttributeVerification, err.ErrorDescription.Params["executorName"])
			s.Equal(executor.ExecutorNameAttributeVerification, err.ErrorDescription.Params["companionExecutorName"])
			s.Equal(test.missing, err.ErrorDescription.Params["companionExecutorMode"])
		})
	}
}

// With more than one executor missing its companion, the error always names the first by name.
func (s *ValidatorTestSuite) TestValidateCompanionExecutors_ReportsInNameOrder() {
	nodes := append(attributeVerificationNodes(executor.ExecutorModePrepare), providers.NodeDefinition{
		ID: "revoke_sessions", Type: string(common.NodeTypeTaskExecution),
		Executor: &providers.ExecutorDefinition{Name: executor.ExecutorNameSessionRevocation},
	})

	for range 20 {
		err := s.v.validateCompanionExecutors(providers.FlowTypeAdministration, nodes)

		s.Require().NotNil(err)
		s.Equal(executor.ExecutorNameAttributeVerification, err.ErrorDescription.Params["executorName"])
	}
}

// Only an administrator-initiated flow binds the subject its caller names, so only it may verify an agent
// owner's contact.
// A user's own email or mobile number may be verified in any flow type, as before.
func (s *ValidatorTestSuite) TestValidateAttributeVerificationExecutor_AgentOwner() {
	const flowTypeKey = "error.flowmgtservice.agent_owner_verification_flow_type_description"
	attribute := func(value string, constant bool) []providers.InputDefinition {
		return []providers.InputDefinition{{Identifier: "attribute", Type: "TEXT_INPUT", Required: true,
			DefaultValue: value, Constant: constant}}
	}

	tests := []struct {
		name     string
		flowType providers.FlowType
		mode     string
		inputs   []providers.InputDefinition
		wantKey  string
	}{
		{"OwnerInAdminInitiated", providers.FlowTypeAdminInitiated, executormeta.ExecutorModePrepare,
			attribute("owner", true), ""},
		{"OwnerInSelf", providers.FlowTypeSelf, executormeta.ExecutorModePrepare, attribute("owner", true),
			flowTypeKey},
		{"OwnerNotConstantInSelf", providers.FlowTypeSelf, executormeta.ExecutorModePrepare, attribute("owner", false),
			flowTypeKey},
		{"OwnerInRegistration", providers.FlowTypeRegistration, executormeta.ExecutorModePrepare,
			attribute("owner", true), flowTypeKey},
		{"OwnerInRecovery", providers.FlowTypeRecovery, executormeta.ExecutorModePrepare, attribute("owner", true),
			flowTypeKey},
		{"OwnerInUserOnboarding", providers.FlowTypeUserOnboarding, executormeta.ExecutorModePrepare,
			attribute("owner", true), flowTypeKey},
		{"RecordNodeIgnored", providers.FlowTypeSelf, executormeta.ExecutorModeRecord, attribute("owner", true), ""},
		{"EmailInSelf", providers.FlowTypeSelf, executormeta.ExecutorModePrepare, attribute("email", false), ""},
		{"EmailInAdminInitiated", providers.FlowTypeAdminInitiated, executormeta.ExecutorModePrepare,
			attribute("email", false), ""},
		{"CallerNamesAttributeInSelf", providers.FlowTypeSelf, executormeta.ExecutorModePrepare, nil, ""},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			nodes := []providers.NodeDefinition{{
				ID: "prepare_verification", Type: string(common.NodeTypeTaskExecution),
				Executor: &providers.ExecutorDefinition{Name: executormeta.ExecutorNameAttributeVerification,
					Mode: tc.mode, Inputs: tc.inputs},
			}}

			err := s.v.validateExecutorSpecificConstraints(&nodes[0], nodeIndexFor(nodes), nodes, tc.flowType)

			if tc.wantKey == "" {
				s.Nil(err)
				return
			}
			s.Require().NotNil(err)
			s.Equal(ErrorInvalidExecutorConfig.Code, err.Code)
			s.Equal(tc.wantKey, err.ErrorDescription.Key)
			s.Equal("prepare_verification", err.ErrorDescription.Params["nodeID"])
		})
	}
}

func (s *ValidatorTestSuite) TestValidateOUResolverExecutor_Inputs() {
	const unsupported = "error.flowmgtservice.unsupported_ou_resolver_property_description"
	const invalidInputs = "error.flowmgtservice.invalid_ou_resolver_inputs_description"
	idInput := providers.InputDefinition{Identifier: "ouId", Required: true}
	handleInput := providers.InputDefinition{Identifier: "ouHandle", Required: true}
	prompt := map[string]interface{}{"resolveFrom": "prompt"}
	directChildren := map[string]interface{}{"resolveFrom": "prompt", "directChildrenOnly": true}

	tests := []struct {
		name         string
		properties   map[string]interface{}
		inputs       []providers.InputDefinition
		wantKey      string
		wantProperty string
	}{
		{"DirectChildrenWithoutInputs", directChildren, nil, "", ""},
		{"DirectChildrenWithIdInput", directChildren, []providers.InputDefinition{idInput}, "", ""},
		{"DirectChildrenWithHandleInput", directChildren, []providers.InputDefinition{handleInput}, "", ""},
		{"DirectChildrenWithOptionalHandleInput", directChildren,
			[]providers.InputDefinition{{Identifier: "ouHandle"}}, invalidInputs, ""},
		{"DirectChildrenWithBothInputs", directChildren,
			[]providers.InputDefinition{idInput, handleInput}, invalidInputs, ""},
		{"DirectChildrenWithOtherInput", directChildren,
			[]providers.InputDefinition{{Identifier: "name", Required: true}}, invalidInputs, ""},
		{"HandleInputWithoutDirectChildrenOnly", prompt,
			[]providers.InputDefinition{handleInput}, unsupported, "ouHandle"},
		{"HandleInputWithDirectChildrenOnlyFalse",
			map[string]interface{}{"resolveFrom": "prompt", "directChildrenOnly": false},
			[]providers.InputDefinition{handleInput}, unsupported, "ouHandle"},
		{"IdInputWithoutDirectChildrenOnly", prompt, []providers.InputDefinition{idInput}, "", ""},
		{"OtherInputWithoutDirectChildrenOnly", prompt,
			[]providers.InputDefinition{{Identifier: "name", Required: true}}, "", ""},
	}
	for _, tc := range tests {
		s.Run(tc.name, func() {
			nodes := ouResolverNode(tc.properties)
			nodes[0].Executor.Inputs = tc.inputs

			err := s.v.validateExecutorSpecificConstraints(
				&nodes[0], nodeIndexFor(nodes), nodes, providers.FlowTypeRegistration)

			if tc.wantKey == "" {
				s.Nil(err)
				return
			}
			s.NotNil(err)
			s.Equal(tc.wantKey, err.ErrorDescription.Key)
			s.Equal(tc.wantProperty, err.ErrorDescription.Params["propertyKey"])
		})
	}
}

const endNode = "end"

func variablesNode(id, next string, defs ...providers.VariableDefinition) providers.NodeDefinition {
	return providers.NodeDefinition{ID: id, Type: "VARIABLES", OnSuccess: next, Inputs: defs}
}

func booleanVariable(id string) providers.VariableDefinition {
	return providers.VariableDefinition{Identifier: id, Type: providers.InputTypeBoolean, DefaultValue: false}
}

func taskUsing(id, next, variable string) providers.NodeDefinition {
	return providers.NodeDefinition{
		ID: id, Type: "TASK_EXECUTION", OnSuccess: next,
		Executor:   &providers.ExecutorDefinition{Name: "GoogleOIDCAuthExecutor"},
		Properties: map[string]interface{}{"allowRegistrationWithExistingUser": "{{var(" + variable + ")}}"},
	}
}

// ouResolver is the step that picks the organization unit a VARIABLES node resolves the values of.
func ouResolver(id, next string) providers.NodeDefinition {
	return providers.NodeDefinition{
		ID: id, Type: "TASK_EXECUTION", OnSuccess: next,
		Executor: &providers.ExecutorDefinition{Name: "OUResolverExecutor"},
	}
}

// linearFlow is START -> OU resolver -> a -> b -> c -> END with the given steps in place of a, b and c.
func linearFlow(steps ...providers.NodeDefinition) *FlowDefinition {
	nodes := make([]providers.NodeDefinition, 0, len(steps)+3)
	nodes = append(nodes, providers.NodeDefinition{ID: "start", Type: "START", OnSuccess: "ou"})
	nodes = append(nodes, ouResolver("ou", steps[0].ID))
	nodes = append(nodes, steps...)
	nodes = append(nodes, providers.NodeDefinition{ID: endNode, Type: "END"})
	return &FlowDefinition{Nodes: nodes}
}

type ValidatorVariablesTestSuite struct {
	suite.Suite
}

func TestValidatorVariablesTestSuite(t *testing.T) {
	suite.Run(t, new(ValidatorVariablesTestSuite))
}

func (s *ValidatorVariablesTestSuite) reasonOf(svcErr *tidcommon.ServiceError) string {
	s.Require().NotNil(svcErr)
	s.Require().Equal(ErrorInvalidFlowData.Code, svcErr.Code)
	return svcErr.ErrorDescription.Params["reason"]
}

func (s *ValidatorVariablesTestSuite) TestValidateVariables() {
	v := &flowValidator{}
	ctx := context.Background()

	s.Run("a flow with no variables is valid", func() {
		s.Nil(v.validateVariables(ctx, &FlowDefinition{Nodes: []providers.NodeDefinition{
			{ID: "start", Type: "START", OnSuccess: "end"}, {ID: "end", Type: "END"}}}))
	})
	s.Run("declared variables and a step that uses one later", func() {
		flow := linearFlow(
			variablesNode("vars", "mid", booleanVariable("allowSignup")),
			providers.NodeDefinition{ID: "mid", Type: "START", OnSuccess: "idp"},
			taskUsing("idp", "end", "allowSignup"),
		)
		s.Nil(v.validateVariables(ctx, flow), "the step need not be the next one")
	})
	s.Run("a placeholder naming an undeclared variable", func() {
		flow := linearFlow(
			variablesNode("vars", "idp", booleanVariable("other")), taskUsing("idp", "end", "allowSignup"))
		s.Contains(s.reasonOf(v.validateVariables(ctx, flow)), "allowSignup")
	})
	s.Run("a placeholder in a flow with no variables node", func() {
		s.Contains(s.reasonOf(v.validateVariables(ctx, linearFlow(taskUsing("idp", "end", "x")))), "x")
	})
	s.Run("a placeholder in the text a prompt shows is not a reference", func() {
		prompt := providers.NodeDefinition{
			ID: "p", Type: "PROMPT", Next: "end",
			Meta: map[string]interface{}{"components": []interface{}{
				map[string]interface{}{"label": "Write to {{var(supportEmail)}}"}}},
		}
		s.Nil(v.validateVariables(ctx, linearFlow(prompt)))
	})
	s.Run("a step before the node that declares the variable", func() {
		flow := linearFlow(
			taskUsing("idp", "vars", "allowSignup"), variablesNode("vars", "end", booleanVariable("allowSignup")))
		s.Contains(s.reasonOf(v.validateVariables(ctx, flow)), "without passing that node")
	})
	s.Run("a step that one route reaches around the node", func() {
		flow := &FlowDefinition{Nodes: []providers.NodeDefinition{
			{ID: "start", Type: "START", OnSuccess: "ou"},
			ouResolver("ou", "choose"),
			{
				ID: "choose", Type: "PROMPT",
				Prompts: []providers.PromptDefinition{
					{Action: &providers.ActionDefinition{Ref: "a", NextNode: "vars"}},
					{Action: &providers.ActionDefinition{Ref: "b", NextNode: "idp"}},
				},
			},
			variablesNode("vars", "idp", booleanVariable("allowSignup")),
			taskUsing("idp", "end", "allowSignup"),
			{ID: "end", Type: "END"},
		}}
		s.Contains(s.reasonOf(v.validateVariables(ctx, flow)), "without passing that node")
	})
	s.Run("a step on every branch after the node", func() {
		flow := &FlowDefinition{Nodes: []providers.NodeDefinition{
			{ID: "start", Type: "START", OnSuccess: "ou"},
			ouResolver("ou", "vars"),
			variablesNode("vars", "choose", booleanVariable("allowSignup")),
			{
				ID: "choose", Type: "PROMPT",
				Prompts: []providers.PromptDefinition{
					{Action: &providers.ActionDefinition{Ref: "a", NextNode: "one"}},
					{Action: &providers.ActionDefinition{Ref: "b", NextNode: "two"}},
				},
			},
			taskUsing("one", "end", "allowSignup"),
			taskUsing("two", "end", "allowSignup"),
			{ID: "end", Type: "END"},
		}}
		s.Nil(v.validateVariables(ctx, flow))
	})
	s.Run("two nodes each declaring variables", func() {
		flow := linearFlow(
			variablesNode("a", "b", booleanVariable("first")),
			variablesNode("b", "idp", booleanVariable("second")),
			taskUsing("idp", "end", "second"),
		)
		s.Nil(v.validateVariables(ctx, flow))

		later := linearFlow(
			variablesNode("a", "idp", booleanVariable("first")),
			taskUsing("idp", "b", "second"),
			variablesNode("b", "end", booleanVariable("second")),
		)
		s.Contains(s.reasonOf(v.validateVariables(ctx, later)), "without passing that node")
	})
	s.Run("a VARIABLES node needs an organization unit resolver before it", func() {
		bare := &FlowDefinition{Nodes: []providers.NodeDefinition{
			{ID: "start", Type: "START", OnSuccess: "vars"},
			variablesNode("vars", "end", booleanVariable("allowSignup")),
			{ID: "end", Type: "END"},
		}}
		s.Contains(s.reasonOf(v.validateVariables(ctx, bare)), "OUResolverExecutor")

		after := linearFlow(
			variablesNode("vars", "again", booleanVariable("allowSignup")), ouResolver("again", "end"))
		after.Nodes[0].OnSuccess = "vars"
		s.Contains(s.reasonOf(v.validateVariables(ctx, after)), "OUResolverExecutor",
			"a resolver after the node does not count")
	})
	s.Run("one route around the organization unit resolver is enough to refuse", func() {
		flow := &FlowDefinition{Nodes: []providers.NodeDefinition{
			{ID: "start", Type: "START", OnSuccess: "choose"},
			{
				ID: "choose", Type: "PROMPT",
				Prompts: []providers.PromptDefinition{
					{Action: &providers.ActionDefinition{Ref: "a", NextNode: "ou"}},
					{Action: &providers.ActionDefinition{Ref: "b", NextNode: "vars"}},
				},
			},
			ouResolver("ou", "vars"),
			variablesNode("vars", "end", booleanVariable("allowSignup")),
			{ID: "end", Type: "END"},
		}}
		s.Contains(s.reasonOf(v.validateVariables(ctx, flow)), "OUResolverExecutor")
	})
	s.Run("two nodes declaring the same variable", func() {
		flow := linearFlow(
			variablesNode("a", "b", booleanVariable("x")), variablesNode("b", "end", booleanVariable("x")))
		s.Contains(s.reasonOf(v.validateVariables(ctx, flow)), "already declared")
	})
	s.Run("a variable with no default", func() {
		bad := booleanVariable("allowSignup")
		bad.DefaultValue = nil
		s.Contains(s.reasonOf(v.validateVariables(ctx, linearFlow(variablesNode("vars", "end", bad)))),
			"no default")
	})
	s.Run("a duplicate variable on one node", func() {
		flow := linearFlow(variablesNode("vars", "end", booleanVariable("x"), booleanVariable("x")))
		s.Require().NotNil(v.validateVariables(ctx, flow))
	})
}

func (s *ValidatorVariablesTestSuite) TestValidateVariablesNodeShape() {
	v := &flowValidator{}
	ctx := context.Background()
	reason := func(node providers.NodeDefinition) string {
		return s.reasonOf(v.validateVariables(ctx, &FlowDefinition{Nodes: []providers.NodeDefinition{node}}))
	}
	valid := func() providers.NodeDefinition { return variablesNode("vars", "end", booleanVariable("x")) }

	s.Run("the flow declares at least one variable", func() {
		s.Contains(reason(variablesNode("vars", "end")), "at least one")
	})
	s.Run("a node may declare none when another does", func() {
		flow := linearFlow(variablesNode("first", "second"), variablesNode("second", endNode, booleanVariable("x")))
		s.Nil(v.validateVariables(ctx, flow))
	})
	s.Run("it names the node to go on to", func() {
		node := valid()
		node.OnSuccess = ""
		s.Contains(reason(node), "onSuccess")
	})
	s.Run("it goes on through onSuccess and onFailure only", func() {
		node := valid()
		node.OnIncomplete = endNode
		s.Contains(reason(node), "onSuccess and onFailure only")
		node = valid()
		node.Next = endNode
		s.Contains(reason(node), "onSuccess and onFailure only")
	})
	s.Run("its onFailure may be set", func() {
		node := valid()
		node.OnFailure = endNode
		s.Nil(v.validateVariables(ctx, &FlowDefinition{Nodes: []providers.NodeDefinition{node}}))
	})
	s.Run("it shows and runs nothing", func() {
		node := valid()
		node.Prompts = []providers.PromptDefinition{{}}
		s.Contains(reason(node), "no executor")
		node = valid()
		node.Executor = &providers.ExecutorDefinition{Name: "Anything"}
		s.Contains(reason(node), "no executor")
		node = valid()
		node.Properties = map[string]interface{}{"k": "v"}
		s.Contains(reason(node), "no executor")
	})
}

type fakeIDPProvider struct {
	idps map[string]*providers.IDPDTO
}

func (f fakeIDPProvider) GetIdentityProvider(
	_ context.Context, id string,
) (*providers.IDPDTO, *tidcommon.ServiceError) {
	if id == "c-broken" {
		return nil, &tidcommon.InternalServerError
	}
	if idp, ok := f.idps[id]; ok {
		return idp, nil
	}
	return nil, &ErrorFlowNotFound
}

func (s *ValidatorVariablesTestSuite) TestValidateVariablesConnectionInputs() {
	ctx := context.Background()
	connection := func(category string, types ...string) providers.VariableDefinition {
		return providers.VariableDefinition{
			Identifier: "conn", Type: providers.InputTypeConnectionSelect, DefaultValue: "c-1",
			Category: category, ConnectionTypes: types,
		}
	}
	flowWith := func(def providers.VariableDefinition) *FlowDefinition {
		return linearFlow(variablesNode("vars", "end", def))
	}

	s.Run("the category and the kinds have to be supported", func() {
		v := &flowValidator{}
		s.Nil(v.validateVariables(ctx, flowWith(connection("IDENTITY_PROVIDER", "google", "oidc"))))
		s.Contains(s.reasonOf(v.validateVariables(ctx, flowWith(connection("SMS_PROVIDER")))), "category")
		s.Contains(s.reasonOf(v.validateVariables(ctx, flowWith(connection("IDENTITY_PROVIDER", "twilio")))),
			"twilio")
	})

	reader := fakeIDPProvider{idps: map[string]*providers.IDPDTO{
		"c-1": {ID: "c-1", Type: providers.IDPTypeGoogle},
	}}
	v := &flowValidator{idpProvider: reader}
	s.Run("a default of no connection needs no connection to check", func() {
		blank := connection("IDENTITY_PROVIDER", "google")
		blank.DefaultValue = ""
		s.Nil(v.validateVariables(ctx, flowWith(blank)))
	})

	s.Run("the default is a connection of a kind the variable takes", func() {
		s.Nil(v.validateVariables(ctx, flowWith(connection("IDENTITY_PROVIDER", "google"))))
		s.Contains(s.reasonOf(v.validateVariables(ctx, flowWith(connection("IDENTITY_PROVIDER", "github")))),
			"does not take")

		missing := connection("IDENTITY_PROVIDER")
		missing.DefaultValue = "c-9"
		s.Contains(s.reasonOf(v.validateVariables(ctx, flowWith(missing))), "not an existing connection")

		broken := connection("IDENTITY_PROVIDER")
		broken.DefaultValue = "c-broken"
		svcErr := v.validateVariables(ctx, flowWith(broken))
		s.Require().NotNil(svcErr)
		s.Equal(tidcommon.InternalServerError.Code, svcErr.Code, "a failed lookup is not a missing connection")
	})
}

// ---------------------------------------------------------------------------
// default and constant inputs
// ---------------------------------------------------------------------------

func (s *ValidatorTestSuite) TestValidateExecutorInputDefaults_Valid() {
	inputs := []providers.InputDefinition{
		{Type: providers.InputTypeText, Identifier: "locale", DefaultValue: "en-US"},
		{Type: providers.InputTypeText, Identifier: "region", DefaultValue: "eu", Constant: true},
		{Type: providers.InputTypeBoolean, Identifier: "delegated", DefaultValue: "true", Constant: true},
		{Type: providers.InputTypeNumber, Identifier: "level", DefaultValue: "2.5"},
		{Identifier: "untyped", DefaultValue: "x"},
	}

	s.Nil(s.v.validateExecutorInputDefaults("task", inputs))
}

func (s *ValidatorTestSuite) TestValidateExecutorInputDefaults_InputsWithoutDefaultOrConstantAreNotChecked() {
	inputs := []providers.InputDefinition{
		{Type: "UNSUPPORTED_TYPE", Identifier: "legacy"},
		{Type: providers.InputTypePassword, Identifier: "password", Required: true},
	}

	s.Nil(s.v.validateExecutorInputDefaults("task", inputs))
}

func (s *ValidatorTestSuite) TestValidateExecutorInputDefaults_Rejected() {
	cases := []struct {
		name    string
		input   providers.InputDefinition
		wantKey string
	}{
		{
			"constant without default",
			providers.InputDefinition{Type: providers.InputTypeText, Identifier: "locale", Constant: true},
			"error.flowmgtservice.constant_input_missing_default_description",
		},
		{
			"unknown type",
			providers.InputDefinition{Type: "UNSUPPORTED_TYPE", Identifier: "locale", DefaultValue: "en-US"},
			"error.flowmgtservice.invalid_input_type_description",
		},
		{
			"default on a password",
			providers.InputDefinition{
				Type: providers.InputTypePassword, Identifier: "password", DefaultValue: "secret",
			},
			"error.flowmgtservice.input_default_not_allowed_for_sensitive_type_description",
		},
		{
			"constant on an OTP",
			providers.InputDefinition{
				Type: providers.InputTypeOTP, Identifier: "otp", DefaultValue: "123456", Constant: true,
			},
			"error.flowmgtservice.input_default_not_allowed_for_sensitive_type_description",
		},
		{
			"default that is not a boolean",
			providers.InputDefinition{Type: providers.InputTypeBoolean, Identifier: "delegated", DefaultValue: "maybe"},
			"error.flowmgtservice.input_default_invalid_for_type_description",
		},
		{
			"default that is not a number",
			providers.InputDefinition{Type: providers.InputTypeNumber, Identifier: "level", DefaultValue: "high"},
			"error.flowmgtservice.input_default_invalid_for_type_description",
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			err := s.v.validateExecutorInputDefaults("task", []providers.InputDefinition{tc.input})

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidInputConfig.Code, err.Code)
			s.Equal(tc.wantKey, err.ErrorDescription.Key)
			s.Equal("task", err.ErrorDescription.Params["nodeID"])
			s.Equal(tc.input.Identifier, err.ErrorDescription.Params["inputID"])
		})
	}
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_PromptInputDefaultsAreChecked() {
	valid := []providers.InputDefinition{
		{Type: providers.InputTypeText, Identifier: "department", DefaultValue: "Computer Science"},
		{Type: providers.InputTypeBoolean, Identifier: "newsletter", DefaultValue: "true"},
	}
	s.Nil(s.v.validateInputDefinitions("prompt", valid))

	cases := []struct {
		name    string
		input   providers.InputDefinition
		wantKey string
	}{
		{
			"constant with a default",
			providers.InputDefinition{
				Type: providers.InputTypeText, Identifier: "faculty", DefaultValue: "Engineering", Constant: true,
			},
			"error.flowmgtservice.constant_input_not_allowed_on_prompt_description",
		},
		{
			"constant without a default",
			providers.InputDefinition{Type: providers.InputTypeText, Identifier: "faculty", Constant: true},
			"error.flowmgtservice.constant_input_not_allowed_on_prompt_description",
		},
		{
			"default on a password",
			providers.InputDefinition{Type: providers.InputTypePassword, Identifier: "password", DefaultValue: "x"},
			"error.flowmgtservice.input_default_not_allowed_for_sensitive_type_description",
		},
		{
			"unknown type with a default",
			providers.InputDefinition{Type: "UNSUPPORTED_TYPE", Identifier: "department", DefaultValue: "x"},
			"error.flowmgtservice.invalid_input_type_description",
		},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			err := s.v.validateInputDefinitions("prompt", []providers.InputDefinition{tc.input})

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidInputConfig.Code, err.Code)
			s.Equal(tc.wantKey, err.ErrorDescription.Key)
			s.Equal(tc.input.Identifier, err.ErrorDescription.Params["inputID"])
		})
	}
}

func (s *ValidatorTestSuite) TestValidateInputDefinitions_DefaultMustSatisfyValidationRules() {
	rules := []providers.ValidationRuleDefinition{
		{Type: "regex", Value: "^[0-9]+$"},
		{Type: "minLength", Value: float64(3)},
		{Type: "maxLength", Value: float64(5)},
	}
	input := func(defaultValue string, rules ...providers.ValidationRuleDefinition) providers.InputDefinition {
		return providers.InputDefinition{
			Type: providers.InputTypeText, Identifier: "code", DefaultValue: defaultValue, Validation: rules,
		}
	}

	valid := []providers.InputDefinition{
		input("1234", rules...),
		input("", rules...),
		input("abc"),
	}
	for _, in := range valid {
		s.Nil(s.v.validateInputDefinitions("prompt", []providers.InputDefinition{in}), "default %q", in.DefaultValue)
	}

	rejected := []struct {
		name     string
		input    providers.InputDefinition
		wantRule string
	}{
		{"regex", input("abc", rules[0]), "regex"},
		{"minLength", input("12", rules[1]), "minLength"},
		{"maxLength", input("123456", rules[2]), "maxLength"},
		{"a later rule", input("12", rules...), "minLength"},
	}
	for _, tc := range rejected {
		s.Run(tc.name, func() {
			err := s.v.validateInputDefinitions("prompt", []providers.InputDefinition{tc.input})

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidInputConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.input_default_fails_validation_rule_description", err.ErrorDescription.Key)
			s.Equal(map[string]string{"nodeID": "prompt", "inputID": "code", "ruleType": tc.wantRule},
				err.ErrorDescription.Params)
		})
	}

	// The input's own rules are reported first when they are invalid.
	invalidRule := input("abc", providers.ValidationRuleDefinition{Type: "regex", Value: "("})
	err := s.v.validateInputDefinitions("prompt", []providers.InputDefinition{invalidRule})
	s.Require().NotNil(err)
	s.Equal("error.flowmgtservice.invalid_regex_pattern_description", err.ErrorDescription.Key)

	// Executor inputs do not enforce validation rules, so their defaults are not checked against them.
	s.Nil(s.v.validateExecutorInputDefaults("task", []providers.InputDefinition{input("abc", rules[0])}))
}

func (s *ValidatorTestSuite) TestValidatePromptInputsNotOneTimeUse() {
	promptNode := func(input providers.InputDefinition) providers.NodeDefinition {
		return providers.NodeDefinition{ID: "prompt", Type: string(common.NodeTypePrompt),
			Prompts: []providers.PromptDefinition{{}, {Inputs: []providers.InputDefinition{input}}}}
	}
	executorNode := providers.NodeDefinition{
		ID: "verify", Type: string(common.NodeTypeTaskExecution),
		Executor: &providers.ExecutorDefinition{Name: "test-executor",
			Inputs: []providers.InputDefinition{{Identifier: "otp", OneTimeUse: true}}},
	}

	s.Nil(s.v.validatePromptInputsNotOneTimeUse(
		[]providers.NodeDefinition{promptNode(providers.InputDefinition{Identifier: "otp"}), executorNode}),
		"an executor input may be one time use")

	err := s.v.validatePromptInputsNotOneTimeUse([]providers.NodeDefinition{
		promptNode(providers.InputDefinition{Identifier: "otp", OneTimeUse: true}), executorNode})
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)
	s.Equal(map[string]string{"nodeID": "prompt", "inputID": "otp"}, err.ErrorDescription.Params)
}

func (s *ValidatorTestSuite) TestValidateConstantInputsNotPrompted() {
	executorNode := func(inputs ...providers.InputDefinition) providers.NodeDefinition {
		return providers.NodeDefinition{
			ID: "task", Type: string(common.NodeTypeTaskExecution),
			Executor: &providers.ExecutorDefinition{Name: "test-executor", Inputs: inputs},
		}
	}
	promptNode := func(id string, identifiers ...string) providers.NodeDefinition {
		prompt := providers.PromptDefinition{}
		for _, identifier := range identifiers {
			prompt.Inputs = append(prompt.Inputs, providers.InputDefinition{Identifier: identifier})
		}
		return providers.NodeDefinition{
			ID: id, Type: string(common.NodeTypePrompt), Prompts: []providers.PromptDefinition{{}, prompt},
		}
	}
	constant := providers.InputDefinition{Identifier: "faculty", DefaultValue: "Engineering", Constant: true}
	defaulted := providers.InputDefinition{Identifier: "faculty", DefaultValue: "Engineering"}

	valid := []struct {
		name  string
		nodes []providers.NodeDefinition
	}{
		{"no constant", []providers.NodeDefinition{promptNode("prompt", "faculty"), executorNode(defaulted)}},
		{"constant for another input",
			[]providers.NodeDefinition{promptNode("prompt", "name"), executorNode(constant)}},
		{"constant and no prompt", []providers.NodeDefinition{executorNode(constant)}},
		{"no executor inputs", []providers.NodeDefinition{promptNode("prompt", "faculty"), executorNode()}},
	}
	for _, tc := range valid {
		s.Run(tc.name, func() {
			s.Nil(s.v.validateConstantInputsNotPrompted(tc.nodes))
		})
	}

	rejected := []struct {
		name  string
		nodes []providers.NodeDefinition
	}{
		{"prompt before the executor",
			[]providers.NodeDefinition{promptNode("prompt", "faculty"), executorNode(constant)}},
		{"prompt after the executor",
			[]providers.NodeDefinition{executorNode(constant), promptNode("prompt", "faculty")}},
		{"one of several prompt inputs", []providers.NodeDefinition{
			promptNode("prompt", "name", "faculty"), executorNode(constant),
		}},
	}
	for _, tc := range rejected {
		s.Run(tc.name, func() {
			err := s.v.validateConstantInputsNotPrompted(tc.nodes)

			s.Require().NotNil(err)
			s.Equal(ErrorInvalidInputConfig.Code, err.Code)
			s.Equal("error.flowmgtservice.prompt_input_held_constant_description", err.ErrorDescription.Key)
			s.Equal(map[string]string{"nodeID": "prompt", "inputID": "faculty", "constantNodeID": "task"},
				err.ErrorDescription.Params)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateTaskExecutionNode_ChecksExecutorInputDefaults() {
	nodes := minimalValidNodes()
	index, _ := buildNodeIndex(nodes)
	node := &nodes[1]
	node.Executor.Inputs = []providers.InputDefinition{
		{Type: providers.InputTypeText, Identifier: "locale", Constant: true},
	}

	err := s.v.validateTaskExecutionNode(node, index)

	s.Require().NotNil(err)
	s.Equal(ErrorInvalidInputConfig.Code, err.Code)

	node.Executor.Inputs[0].DefaultValue = "en-US"
	s.Nil(s.v.validateTaskExecutionNode(node, index))
}

// The executor is allowed in every flow type, and no flow type requires it.
func (s *ValidatorTestSuite) TestAttributeVerificationExecutorFitsAnyFlowType() {
	meta, ok := executormeta.MetaFor(executor.ExecutorNameAttributeVerification)
	s.Require().True(ok)
	node := attributeVerificationNodes(executor.ExecutorModePrepare)[1]
	for _, flowType := range providers.ValidFlowTypes {
		s.Nil(s.v.validateExecutorFlowType(&node, &meta, flowType), string(flowType))
	}
	for _, flowType := range []providers.FlowType{providers.FlowTypeSelf, providers.FlowTypeAdminInitiated} {
		s.Nil(s.v.validateFlowTypeBasedConstraints(flowType, companionNodes(executor.ExecutorNameOTPExecutor)),
			string(flowType))
		s.Nil(s.v.validateFlowTypeBasedConstraints(flowType,
			attributeVerificationNodes(executor.ExecutorModePrepare, executor.ExecutorModeRecord)), string(flowType))
		s.NotNil(s.v.validateFlowTypeBasedConstraints(flowType,
			attributeVerificationNodes(executor.ExecutorModePrepare)), "%s must record what it prepares", flowType)
	}
}

// ---------------------------------------------------------------------------
// validateProvisioningSteps
// ---------------------------------------------------------------------------

// provisioningNodes returns a flow's nodes whose task is a provisioning step with the given properties.
func provisioningNodes(properties map[string]interface{}) []providers.NodeDefinition {
	nodes := minimalValidNodes()
	nodes[1].Executor = &providers.ExecutorDefinition{Name: executormeta.ExecutorNameProvisioning}
	nodes[1].Properties = properties
	return nodes
}

func (s *ValidatorTestSuite) TestValidateProvisioningSteps_ExistingGroupsAndRoles() {
	s.mockGroups.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-1", "group-2"}).
		Return(map[string]*group.Group{"group-1": {ID: "group-1"}, "group-2": {ID: "group-2"}}, nil)
	s.mockRoles.EXPECT().GetRolesByIDs(mock.Anything, []string{"role-1"}).
		Return(map[string]*role.Role{"role-1": {ID: "role-1"}}, nil)

	err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
		common.NodePropertyAssignGroup: " group-1, group-2,group-1 ,",
		common.NodePropertyAssignRole:  "role-1",
	}))

	s.Nil(err)
}

func (s *ValidatorTestSuite) TestValidateProvisioningSteps_MissingGroupIsRefused() {
	s.mockGroups.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-1", "group-gone"}).
		Return(map[string]*group.Group{"group-1": {ID: "group-1"}}, nil)

	err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
		common.NodePropertyAssignGroup: "group-1,group-gone",
		common.NodePropertyAssignRole:  "role-1",
	}))

	s.Require().NotNil(err)
	s.Equal(ErrorProvisioningGroupNotFound.Code, err.Code)
	s.Equal(map[string]string{"nodeID": "task", "groupIDs": "group-gone"}, err.ErrorDescription.Params)
}

func (s *ValidatorTestSuite) TestValidateProvisioningSteps_MissingRolesAreRefused() {
	s.mockRoles.EXPECT().GetRolesByIDs(mock.Anything, []string{"role-gone", "role-1", "role-old"}).
		Return(map[string]*role.Role{"role-1": {ID: "role-1"}}, nil)

	err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
		common.NodePropertyAssignRole: "role-gone, role-1, role-old",
	}))

	s.Require().NotNil(err)
	s.Equal(ErrorProvisioningRoleNotFound.Code, err.Code)
	s.Equal(map[string]string{"nodeID": "task", "roleIDs": "role-gone, role-old"}, err.ErrorDescription.Params)
}

func (s *ValidatorTestSuite) TestValidateProvisioningSteps_LookupFailureRefusesTheSave() {
	s.Run("group", func() {
		s.SetupTest()
		s.mockGroups.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-1"}).
			Return(nil, &tidcommon.InternalServerError)

		err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
			common.NodePropertyAssignGroup: "group-1",
		}))

		s.Require().NotNil(err)
		s.Equal(tidcommon.InternalServerError.Code, err.Code)
	})
	s.Run("role", func() {
		s.SetupTest()
		s.mockRoles.EXPECT().GetRolesByIDs(mock.Anything, []string{"role-1"}).
			Return(nil, &tidcommon.InternalServerError)

		err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
			common.NodePropertyAssignRole: "role-1",
		}))

		s.Require().NotNil(err)
		s.Equal(tidcommon.InternalServerError.Code, err.Code)
	})
}

// Values the step resolves when it runs, or that name nothing, are not looked up.
func (s *ValidatorTestSuite) TestValidateProvisioningSteps_SkipsValuesThatNameNoID() {
	cases := map[string]interface{}{
		"empty":        "",
		"separators":   " , ,",
		"variable":     "{{var(groups)}}",
		"placeholder":  "{{var(groupID)}}, {{var(other)}}",
		"within an ID": "group-{{var(n)}}",
		"not a string": []interface{}{"group-1"},
	}
	for name, value := range cases {
		s.Run(name, func() {
			s.SetupTest()

			err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
				common.NodePropertyAssignGroup: value,
				common.NodePropertyAssignRole:  value,
			}))

			s.Nil(err)
		})
	}
}

func (s *ValidatorTestSuite) TestValidateProvisioningSteps_IgnoresOtherExecutors() {
	nodes := minimalValidNodes()
	nodes[1].Properties = map[string]interface{}{common.NodePropertyAssignGroup: "group-gone"}

	s.Nil(s.v.validateProvisioningSteps(context.Background(), nodes))
}

// The IDs a step assigns beside a placeholder are still looked up, and the placeholder is resolved when it runs.
func (s *ValidatorTestSuite) TestValidateProvisioningSteps_ChecksPlainIDsBesidePlaceholders() {
	s.mockGroups.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-gone"}).
		Return(map[string]*group.Group{}, nil)

	err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
		common.NodePropertyAssignGroup: "{{var(groupID)}},group-gone",
	}))

	s.Require().NotNil(err)
	s.Equal(ErrorProvisioningGroupNotFound.Code, err.Code)
	s.Equal("group-gone", err.ErrorDescription.Params["groupIDs"])
}

// Only a variable placeholder is resolved when the step runs, so any other one reaches the step as a literal ID.
func (s *ValidatorTestSuite) TestValidateProvisioningSteps_ChecksAnIDThatIsNotAVariablePlaceholder() {
	s.mockGroups.EXPECT().GetGroupsByIDs(mock.Anything, []string{"{{ctx(groupID)}}"}).
		Return(map[string]*group.Group{}, nil)

	err := s.v.validateProvisioningSteps(context.Background(), provisioningNodes(map[string]interface{}{
		common.NodePropertyAssignGroup: "{{ctx(groupID)}}",
	}))

	s.Require().NotNil(err)
	s.Equal(ErrorProvisioningGroupNotFound.Code, err.Code)
}

func (s *ValidatorTestSuite) TestValidateFlowDefinition_ProvisioningStepWithAMissingGroupIsRefused() {
	meta, ok := executormeta.MetaFor(executormeta.ExecutorNameProvisioning)
	s.Require().True(ok)
	s.mockExecutorRegistry.EXPECT().IsRegistered(executormeta.ExecutorNameProvisioning).Return(true)
	s.mockExecutorRegistry.EXPECT().GetExecutorMeta(executormeta.ExecutorNameProvisioning).Return(&meta, nil)
	s.mockGroups.EXPECT().GetGroupsByIDs(mock.Anything, []string{"group-gone"}).
		Return(map[string]*group.Group{}, nil)
	fd := minimalValidFlow()
	fd.FlowType = providers.FlowTypeAdministration
	fd.Nodes = provisioningNodes(map[string]interface{}{common.NodePropertyAssignGroup: "group-gone"})

	err := s.v.ValidateFlowDefinition(context.Background(), fd)

	s.Require().NotNil(err)
	s.Equal(ErrorProvisioningGroupNotFound.Code, err.Code)
}
