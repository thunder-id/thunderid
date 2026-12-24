// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
)

const testEmailAttr = "email"

type PromptOnlyNodeTestSuite struct {
	suite.Suite
}

func TestPromptOnlyNodeTestSuite(t *testing.T) {
	suite.Run(t, new(PromptOnlyNodeTestSuite))
}

func (s *PromptOnlyNodeTestSuite) TestNewPromptOnlyNode() {
	node := newPromptNode("prompt-1", map[string]interface{}{"key": "value"}, true, false)

	s.NotNil(node)
	s.Equal("prompt-1", node.GetID())
	s.Equal(common.NodeTypePrompt, node.GetType())
	s.True(node.IsStartNode())
	s.False(node.IsFinalNode())
}

func (s *PromptOnlyNodeTestSuite) TestExecuteNoInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}}

	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal(common.NodeResponseType(""), resp.Type)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithRequiredData() {
	tests := []struct {
		name           string
		userInputs     map[string]string
		expectComplete bool
		requiredCount  int
	}{
		{"No user input provided", map[string]string{}, false, 2},
		{
			"All required data provided",
			map[string]string{"username": "testuser", testEmailAttr: "test@example.com"},
			true,
			0,
		},
		{"Partial data provided", map[string]string{"username": "testuser"}, false, 1},
		{
			"Both required inputs provided as empty strings",
			map[string]string{
				"username":    "",
				testEmailAttr: "",
			},
			false,
			2,
		},
		{
			"One required input provided as an empty string",
			map[string]string{
				"username":    "testUser",
				testEmailAttr: "",
			},
			false,
			1,
		},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
			promptNode := node.(PromptNodeInterface)
			promptNode.SetPrompts([]common.Prompt{
				{
					Inputs: []providers.Input{
						{Identifier: "username", Required: true},
						{Identifier: testEmailAttr, Required: true},
					},
					Action: &common.Action{Ref: "submit", NextNode: "next"},
				},
			})

			ctx := &providers.NodeContext{ExecutionID: "test-flow", CurrentAction: "submit", UserInputs: tt.userInputs}
			resp, err := node.Execute(ctx)

			s.Nil(err)
			s.NotNil(resp)

			if tt.expectComplete {
				s.Equal(common.NodeStatusComplete, resp.Status)
				s.Equal(common.NodeResponseType(""), resp.Type)
			} else {
				s.Equal(common.NodeStatusIncomplete, resp.Status)
				s.Equal(common.NodeResponseTypeView, resp.Type)
				s.Len(resp.Inputs, tt.requiredCount)
			}
		})
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteConsumesOnlyTheActionInputs() {
	tests := []struct {
		name     string
		action   string
		expected []string
	}{
		{"the action's inputs", "action_forgot_password", []string{"username"}},
		{"every input of a larger action", "action_signin", []string{"username", "password"}},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
			node.(PromptNodeInterface).SetPrompts([]common.Prompt{
				{
					Inputs: []providers.Input{
						{Identifier: "username", Required: true},
						{Identifier: "password", Required: true},
					},
					Action: &common.Action{Ref: "action_signin", NextNode: "authenticate"},
				},
				{
					Inputs: []providers.Input{{Identifier: "username", Required: true}},
					Action: &common.Action{Ref: "action_forgot_password", NextNode: "recovery"},
				},
			})
			ctx := &providers.NodeContext{ExecutionID: "test-flow", CurrentAction: tt.action,
				UserInputs: map[string]string{"username": "alice", "password": "secret"}}

			resp, err := node.Execute(ctx)

			s.Nil(err)
			s.Equal(common.NodeStatusComplete, resp.Status)
			s.Equal(tt.expected, ctx.GetConsumedInputs())
		})
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithOptionalData() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "nickname", Required: false},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{"username": "testuser"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.Len(resp.Inputs, 1)
	s.Equal("nickname", resp.Inputs[0].Identifier)
	s.False(resp.Inputs[0].Required)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithAlreadyPromptedOptionalData() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "nickname", Required: false},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{"username": "testuser"},
		RuntimeData: map[string]string{
			common.RuntimeKeyPresentedOptionalInputs: "nickname",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal(common.NodeResponseType(""), resp.Type)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteMissingRequiredOnly() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "nickname", Required: false},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{"nickname": "testnick"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.Len(resp.Inputs, 1)

	foundRequired := false
	for _, data := range resp.Inputs {
		if data.Identifier == "username" && data.Required {
			foundRequired = true
		}
	}
	s.True(foundRequired)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithVerboseModeEnabled() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"type":  "TEXT",
				"id":    "text_001",
				"label": "Welcome",
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetMeta(meta)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Test with verbose mode enabled
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.NotNil(resp.Meta)
	s.Equal(meta, resp.Meta)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteLeavesVariablePlaceholdersInMeta() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"type":  "TEXT",
				"id":    "help",
				"label": "Trouble signing in? Write to {{var(supportEmail)}}",
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetMeta(meta)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{"var.supportEmail": `"help@example.com"`},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	components := resp.Meta.(map[string]interface{})["components"].([]interface{})
	s.Equal("Trouble signing in? Write to {{var(supportEmail)}}", components[0].(map[string]interface{})["label"],
		"variables are resolved in executor properties only")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithVerboseModeDisabled() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"type":  "TEXT",
				"id":    "text_001",
				"label": "Welcome",
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetMeta(meta)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Test with verbose mode disabled (default)
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     false,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.Nil(resp.Meta)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteVerboseModeNoMeta() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Test with verbose mode enabled but no meta defined
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.Nil(resp.Meta)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithSets_ActionWithInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "action_001", NextNode: "basic_auth"},
		},
		{
			Action: &common.Action{Ref: "action_002", NextNode: "google_auth"},
		},
	})

	// Select action_001 but don't provide inputs
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "action_001",
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 2)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithSets_ActionWithoutInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "action_001", NextNode: "basic_auth"},
		},
		{
			Action: &common.Action{Ref: "action_002", NextNode: "google_auth"},
		},
	})

	// Select action_002 which has no inputs
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "action_002",
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("google_auth", resp.NextNodeID)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithSets_ActionWithInputsProvided() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "action_001", NextNode: "basic_auth"},
		},
	})

	// Select action_001 with all inputs provided
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "action_001",
		UserInputs: map[string]string{
			"username": "testuser",
			"password": "testpass",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("basic_auth", resp.NextNodeID)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithSets_NoActionSelected() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "action_001", NextNode: "basic_auth"},
		},
		{
			Action: &common.Action{Ref: "action_002", NextNode: "google_auth"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "",
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Actions, 2)
	s.Len(resp.Inputs, 1, "Should return all inputs from sets when no action selected")
	s.Equal("username", resp.Inputs[0].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithInvalidAction() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "login", NextNode: "auth"},
		},
	})

	// Select an action that doesn't exist
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "unknown_action",
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	// Should treat as no action selected - return both inputs and actions
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 1)
	s.Equal("username", resp.Inputs[0].Identifier)
	s.Len(resp.Actions, 1, "Should return actions when invalid action is provided")
	s.Equal("login", resp.Actions[0].Ref)
}

func (s *PromptOnlyNodeTestSuite) TestAutoSelectSingleAction_NoInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Single action with no inputs - should NOT auto-complete (confirmation prompts wait for explicit action)
	promptNode.SetPrompts([]common.Prompt{
		{
			Action: &common.Action{Ref: "continue", NextNode: "next_node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "", // No action selected
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status, "Confirmation prompt should wait for explicit action")
	s.Len(resp.Actions, 1, "Should return the action for user to select")
	s.Equal("continue", resp.Actions[0].Ref)
	s.Equal("", ctx.CurrentAction, "Context should NOT have auto-selected action for confirmation prompts")
}

func (s *PromptOnlyNodeTestSuite) TestAutoSelectSingleAction_WithInputsProvided() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Single action with inputs - should auto-select and validate inputs
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "auth_node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "", // No action selected
		UserInputs: map[string]string{
			"username": "testuser",
			"password": "testpass",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status,
		"Should complete when single action auto-selected and inputs provided")
	s.Equal("auth_node", resp.NextNodeID)
	s.Equal("submit", ctx.CurrentAction, "Context should have the auto-selected action")
}

func (s *PromptOnlyNodeTestSuite) TestAutoSelectSingleAction_WithMissingInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Single action with required inputs missing - should NOT auto-select
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "auth_node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "",                  // No action selected
		UserInputs:    map[string]string{}, // No inputs
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status, "Should be incomplete when inputs are missing")
	s.Len(resp.Inputs, 2, "Should return missing inputs")
	s.Len(resp.Actions, 1, "Actions should be returned when inputs are missing (no auto-select)")
	s.Equal("submit", resp.Actions[0].Ref, "Action should be in the response")
	s.Equal("", ctx.CurrentAction, "Context should NOT have auto-selected action when inputs missing")
}

func (s *PromptOnlyNodeTestSuite) TestAutoSelectSingleAction_MultipleActionsNoAutoSelect() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Multiple actions - should not auto-select
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "basic_auth", NextNode: "basic_node"},
		},
		{
			Action: &common.Action{Ref: "social_auth", NextNode: "social_node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "", // No action selected
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status, "Should be incomplete when multiple actions exist")
	s.Len(resp.Actions, 2, "Should return all actions when multiple exist")
	s.Equal("", ctx.CurrentAction, "Context should NOT have an auto-selected action with multiple actions")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithFailureReason() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Context with failure reason in runtime data
	svcErr := tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "Authentication failed"}}
	svcErrJSON, _ := json.Marshal(svcErr)
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			"failureReasonJSON": string(svcErrJSON),
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.NotNil(resp.Error, "Should include failure error in response")
	s.Equal("Authentication failed", resp.Error.Error.DefaultValue, "Should include failure reason in response")
	s.NotContains(ctx.RuntimeData, "failureReasonJSON", "Should delete failureReasonJSON from runtime data")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithFailureReason_ClearsUserInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// User submitted inputs, but downstream task failed - routed back with failureReasonJSON
	svcErr := tidcommon.ServiceError{
		Error: tidcommon.I18nMessage{DefaultValue: "A user with this username already exists"},
	}
	svcErrJSON, _ := json.Marshal(svcErr)
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs: map[string]string{
			"username": "takenuser",
			"password": "secret",
		},
		RuntimeData: map[string]string{
			"failureReasonJSON": string(svcErrJSON),
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.NotNil(resp.Error)
	s.Equal("A user with this username already exists", resp.Error.Error.DefaultValue)
	s.NotContains(ctx.UserInputs, "username", "Prompt inputs should be cleared to force re-prompt")
	s.NotContains(ctx.UserInputs, "password", "Prompt inputs should be cleared to force re-prompt")
}

// A value refused for an input an executor forwarded is cleared too, so the prompt asks for it again.
func (s *PromptOnlyNodeTestSuite) TestExecuteWithFailureReason_ClearsForwardedInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	node.(PromptNodeInterface).SetPrompts([]common.Prompt{
		{Inputs: []providers.Input{}, Action: &common.Action{Ref: "submit", NextNode: "next"}},
	})
	forwarded := providers.Input{Identifier: "accessCode", Type: providers.InputTypePassword, Required: true}
	svcErrJSON, _ := json.Marshal(tidcommon.ServiceError{
		Error: tidcommon.I18nMessage{DefaultValue: "The value does not meet the requirements"},
	})
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		UserInputs:    map[string]string{"accessCode": "short", "unrelated": "kept"},
		RuntimeData:   map[string]string{"failureReasonJSON": string(svcErrJSON)},
		ForwardedData: map[string]interface{}{common.ForwardedDataKeyInputs: []providers.Input{forwarded}},
	}

	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.NotContains(ctx.UserInputs, "accessCode", "the refused forwarded value must be cleared")
	s.Equal("kept", ctx.UserInputs["unrelated"])
	s.Contains(resp.Inputs, forwarded, "the forwarded input must be asked for again")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithFailureReason_ClearsCurrentAction() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	svcErr := tidcommon.ServiceError{
		Error: tidcommon.I18nMessage{DefaultValue: "A user with this email already exists"},
	}
	svcErrJSON, _ := json.Marshal(svcErr)
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs: map[string]string{
			testEmailAttr: "existing@example.com",
		},
		RuntimeData: map[string]string{
			"failureReasonJSON": string(svcErrJSON),
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.NotNil(resp.Error)
	s.Equal("A user with this email already exists", resp.Error.Error.DefaultValue)
	s.Equal("", ctx.CurrentAction, "CurrentAction should be cleared to force re-prompt")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithEmptyFailureReason() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Context with empty failureReasonJSON (absent) — no failure path triggered
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Nil(resp.Error, "Should not set error when failureReasonJSON is absent")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithNilRuntimeData() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Context with nil runtime data
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: nil,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Nil(resp.Error, "Should handle nil runtime data gracefully")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteInvalidActionReturnsFailure() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Setup prompts with specific actions
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "valid_action", NextNode: "next_node"},
		},
	})

	// Provide all required inputs but with an action that matches but has no nextNode
	// This simulates when getNextNodeForActionRef returns empty string
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "valid_action",
		UserInputs: map[string]string{
			"username": "testuser",
			"password": "testpass",
		},
	}

	// Temporarily modify the prompt to have empty nextNode
	prompts := promptNode.GetPrompts()
	originalNextNode := prompts[0].Action.NextNode
	prompts[0].Action.NextNode = ""
	promptNode.SetPrompts(prompts)

	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusFailure, resp.Status, "Should return failure status")
	s.NotNil(resp.Error, "Should set error on invalid action")

	// Restore for other tests
	prompts[0].Action.NextNode = originalNextNode
	promptNode.SetPrompts(prompts)
}

func (s *PromptOnlyNodeTestSuite) TestGetAndSetPrompts() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Initially should be empty
	prompts := promptNode.GetPrompts()
	s.NotNil(prompts)
	s.Len(prompts, 0)

	// Set prompts
	testPrompts := []common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
		{
			Action: &common.Action{Ref: "signup", NextNode: "register_node"},
		},
	}
	promptNode.SetPrompts(testPrompts)

	// Verify prompts are set
	retrievedPrompts := promptNode.GetPrompts()
	s.Len(retrievedPrompts, 2)
	s.Equal("username", retrievedPrompts[0].Inputs[0].Identifier)
	s.Equal("login", retrievedPrompts[0].Action.Ref)
	s.Equal("signup", retrievedPrompts[1].Action.Ref)
}

func (s *PromptOnlyNodeTestSuite) TestGetAllInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// Set multiple prompts with various inputs
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Required: true},
			},
			Action: &common.Action{Ref: "signup", NextNode: "register_node"},
		},
		{
			// Prompt with no inputs
			Action: &common.Action{Ref: "cancel", NextNode: "exit_node"},
		},
	})

	// Test getAllInputs
	allInputs := promptNode.getAllInputs()
	s.Len(allInputs, 3, "Should return all inputs from all prompts")
	s.Equal("username", allInputs[0].Identifier)
	s.Equal("password", allInputs[1].Identifier)
	s.Equal(testEmailAttr, allInputs[2].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestGetAllInputsEmpty() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// No prompts set
	allInputs := promptNode.getAllInputs()
	s.NotNil(allInputs)
	s.Len(allInputs, 0, "Should return empty slice when no prompts")
}

func (s *PromptOnlyNodeTestSuite) TestGetAllActions() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// Set multiple prompts with actions
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
		{
			Action: &common.Action{Ref: "signup", NextNode: "register_node"},
		},
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Required: true},
			},
			Action: &common.Action{Ref: "reset", NextNode: "reset_node"},
		},
	})

	// Test getAllActions
	allActions := promptNode.getAllActions()
	s.Len(allActions, 3, "Should return all actions from all prompts")
	s.Equal("login", allActions[0].Ref)
	s.Equal("signup", allActions[1].Ref)
	s.Equal("reset", allActions[2].Ref)
}

func (s *PromptOnlyNodeTestSuite) TestGetAllActionsWithNilAction() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// Set prompts with some nil actions
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Required: true},
			},
			Action: nil, // No action
		},
		{
			Action: &common.Action{Ref: "signup", NextNode: "register_node"},
		},
	})

	// Test getAllActions - should only return non-nil actions
	allActions := promptNode.getAllActions()
	s.Len(allActions, 2, "Should only return non-nil actions")
	s.Equal("login", allActions[0].Ref)
	s.Equal("signup", allActions[1].Ref)
}

func (s *PromptOnlyNodeTestSuite) TestGetAllActionsEmpty() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// No prompts set
	allActions := promptNode.getAllActions()
	s.NotNil(allActions)
	s.Len(allActions, 0, "Should return empty slice when no prompts")
}

func (s *PromptOnlyNodeTestSuite) TestGetNextNodeForActionRef() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// Set prompts with multiple actions
	promptNode.SetPrompts([]common.Prompt{
		{
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
		{
			Action: &common.Action{Ref: "signup", NextNode: "register_node"},
		},
		{
			Action: &common.Action{Ref: "cancel", NextNode: "exit_node"},
		},
	})

	// Test finding existing actions
	nextNode := promptNode.getNextNodeForActionRef(context.Background(), "login")
	s.Equal("auth_node", nextNode)

	nextNode = promptNode.getNextNodeForActionRef(context.Background(), "signup")
	s.Equal("register_node", nextNode)

	nextNode = promptNode.getNextNodeForActionRef(context.Background(), "cancel")
	s.Equal("exit_node", nextNode)
}

func (s *PromptOnlyNodeTestSuite) TestGetNextNodeForActionRefNotFound() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// Set prompts with actions
	promptNode.SetPrompts([]common.Prompt{
		{
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
		{
			Action: &common.Action{Ref: "signup", NextNode: "register_node"},
		},
	})

	// Test finding non-existent action
	nextNode := promptNode.getNextNodeForActionRef(context.Background(), "nonexistent")
	s.Equal("", nextNode, "Should return empty string when action not found")
}

func (s *PromptOnlyNodeTestSuite) TestGetNextNodeForActionRefEmptyRef() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(*promptNode)

	// Set prompts with actions
	promptNode.SetPrompts([]common.Prompt{
		{
			Action: &common.Action{Ref: "login", NextNode: "auth_node"},
		},
	})

	// Test with empty action ref
	nextNode := promptNode.getNextNodeForActionRef(context.Background(), "")
	s.Equal("", nextNode, "Should return empty string for empty action ref")
}

func (s *PromptOnlyNodeTestSuite) TestAutoSelectClearsActionsFromResponse() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	// Single action with inputs - should auto-select
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "auth_node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "", // No action selected
		UserInputs: map[string]string{
			"username": "testuser",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Len(resp.Actions, 0, "Actions should be cleared after auto-selection")
	s.Equal("submit", ctx.CurrentAction, "Action should be auto-selected in context")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithFailureAndRecovery() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// First execution with failure
	svcErr := tidcommon.ServiceError{Error: tidcommon.I18nMessage{DefaultValue: "Invalid credentials"}}
	svcErrJSON, _ := json.Marshal(svcErr)
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			"failureReasonJSON": string(svcErrJSON),
			"otherData":         "should remain",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.NotNil(resp.Error)
	s.Equal("Invalid credentials", resp.Error.Error.DefaultValue)
	s.NotContains(ctx.RuntimeData, "failureReasonJSON", "Failure reason should be removed")
	s.Contains(ctx.RuntimeData, "otherData", "Other runtime data should remain")

	// Second execution with correct inputs (recovery)
	ctx.CurrentAction = "submit"
	ctx.UserInputs = map[string]string{
		"username": "testuser",
		"password": "testpass",
	}
	resp, err = node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Nil(resp.Error, "Should not have failure error on success")
	s.Equal("next", resp.NextNodeID)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataOptions() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{
					Ref:        "usertype_input",
					Identifier: "userType",
					Type:       "SELECT",
					Required:   true,
					Options:    []string{}, // Empty in prompt definition
				},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// Execute with ForwardedData containing inputs with options
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{
					Identifier: "userType",
					Type:       "SELECT",
					Options:    []string{"employee", "customer", "partner"},
				},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 1)

	// Verify the input is enriched with options from ForwardedData
	enrichedInput := resp.Inputs[0]
	s.Equal("userType", enrichedInput.Identifier)
	s.Equal("usertype_input", enrichedInput.Ref, "Ref from prompt definition should be preserved")
	s.Equal("SELECT", enrichedInput.Type, "Type from prompt definition should be preserved")
	s.True(enrichedInput.Required, "Required from prompt definition should be preserved")
	s.ElementsMatch([]string{"employee", "customer", "partner"}, enrichedInput.Options,
		"Options should be enriched from ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataNoMatch() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// ForwardedData has an input with a different Identifier — it is a schema-derived input
	// that is not in the node's prompt definition, so it gets appended to the response.
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{
					Identifier: "userType",
					Options:    []string{"option1", "option2"},
				},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	// username (from prompt) + userType (schema-derived from ForwardedData) are both missing
	s.Len(resp.Inputs, 2)

	inputMap := make(map[string]providers.Input, len(resp.Inputs))
	for _, inp := range resp.Inputs {
		inputMap[inp.Identifier] = inp
	}
	s.Contains(inputMap, "username", "prompt-defined input must be present")
	s.Empty(inputMap["username"].Options, "username Options should remain empty")
	s.Contains(inputMap, "userType", "schema-derived input must be appended")
	s.ElementsMatch([]string{"option1", "option2"}, inputMap["userType"].Options,
		"forwarded options must be propagated to the appended input")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataSchemaInputSkippedWhenScalarResolved() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// ForwardedDataKeyInputs lists "userType" as a schema-derived input, but
	// ForwardedData also carries a resolved scalar string for "userType". The
	// scalar wins: the input must NOT be re-appended to the response.
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{"username": "alice"},
		ForwardedData: map[string]interface{}{
			"userType": "customer",
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "userType", Options: []string{"customer", "admin"}},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	for _, inp := range resp.Inputs {
		s.NotEqual("userType", inp.Identifier,
			"schema-derived input must be skipped when a scalar value is already forwarded")
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithNoForwardedData() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "userType", Type: "SELECT", Required: true, Options: []string{}},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// No ForwardedData
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)

	// Verify options remain empty
	promptInput := resp.Inputs[0]
	s.Equal("userType", promptInput.Identifier)
	s.Empty(promptInput.Options, "Options should remain empty without ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataMultipleInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "userType", Type: "SELECT", Required: true, Options: []string{}},
				{Identifier: "region", Type: "SELECT", Required: true, Options: []string{}},
				{Identifier: "username", Type: "TEXT", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// ForwardedData has options for only userType
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{
					Identifier: "userType",
					Type:       "SELECT",
					Options:    []string{"employee", "customer"},
				},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 3)

	// Find each input and verify
	var userTypeInput, regionInput, usernameInput *providers.Input
	for i := range resp.Inputs {
		switch resp.Inputs[i].Identifier {
		case "userType":
			userTypeInput = &resp.Inputs[i]
		case "region":
			regionInput = &resp.Inputs[i]
		case "username":
			usernameInput = &resp.Inputs[i]
		}
	}

	s.NotNil(userTypeInput)
	s.NotNil(regionInput)
	s.NotNil(usernameInput)

	// Only userType should be enriched
	s.ElementsMatch([]string{"employee", "customer"}, userTypeInput.Options)
	s.Empty(regionInput.Options, "Region options should remain empty")
	s.Empty(usernameInput.Options, "Username should have no options")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataNonInputType() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "userType", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// ForwardedData has wrong type (string instead of []providers.Input)
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: "not-an-input-slice",
		},
	}

	// Should not panic, should handle gracefully
	s.NotPanics(func() {
		resp, err := node.Execute(ctx)
		s.Nil(err)
		s.NotNil(resp)
		s.Len(resp.Inputs, 1)
		s.Empty(resp.Inputs[0].Options, "Options should remain empty with invalid ForwardedData type")
	})
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataPreservesPromptFields() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{
					Ref:        "usertype_input_custom",
					Identifier: "userType",
					Type:       "SELECT",
					Required:   true,
					Options:    []string{},
				},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// ForwardedData has different Ref and Type (should NOT overwrite)
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{
					Ref:        "different_ref",     // Should NOT overwrite
					Identifier: "userType",          // Match by this
					Type:       "DIFFERENT_TYPE",    // Should NOT overwrite
					Required:   false,               // Should NOT overwrite
					Options:    []string{"option1"}, // Should enrich
				},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)

	// Verify prompt definition fields are preserved; options are NOT enriched because the
	// forwarded input type ("DIFFERENT_TYPE") does not match the node input type ("SELECT").
	enrichedInput := resp.Inputs[0]
	s.Equal("usertype_input_custom", enrichedInput.Ref, "Ref should NOT be overwritten")
	s.Equal("userType", enrichedInput.Identifier)
	s.Equal("SELECT", enrichedInput.Type, "Type should NOT be overwritten")
	s.True(enrichedInput.Required, "Required should NOT be overwritten")
	s.Empty(enrichedInput.Options, "Options should NOT be enriched when forwarded type does not match")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteWithForwardedDataEmptyOptions() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "userType", Type: "SELECT", Required: true, Options: []string{"default"}},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	// ForwardedData has matching input but with empty options
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{
					Identifier: "userType",
					Options:    []string{}, // Empty options
				},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)

	// Verify options are NOT enriched when ForwardedData has empty options
	promptInput := resp.Inputs[0]
	s.Equal("userType", promptInput.Identifier)
	s.ElementsMatch([]string{"default"}, promptInput.Options,
		"Options should not be overwritten with empty options from ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestSetAndGetNextNode() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node-id")

	s.Equal("next-node-id", promptNode.GetNextNode())
}

func (s *PromptOnlyNodeTestSuite) TestSetAndGetMessage() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	message := "Welcome to the system"
	promptNode.SetMessage(message)

	s.Equal(message, promptNode.GetMessage())
}

func (s *PromptOnlyNodeTestSuite) TestIsDisplayOnly_False_WhenNoNextNode() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	s.False(promptNode.IsDisplayOnly(), "Should not be display-only without next node")
}

func (s *PromptOnlyNodeTestSuite) TestIsDisplayOnly_False_WhenHasPrompts() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node")
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
		},
	})

	s.False(promptNode.IsDisplayOnly(), "Should not be display-only when has prompts")
}

func (s *PromptOnlyNodeTestSuite) TestIsDisplayOnly_True_WithNextNodeAndNoPrompts() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node")
	promptNode.SetPrompts([]common.Prompt{})

	s.True(promptNode.IsDisplayOnly(), "Should be display-only with next node and no prompts")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDisplayOnlyPrompt_WithMessage() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"type": "TEXT",
				"text": "Display only content",
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node")
	promptNode.SetMessage("Please wait...")
	promptNode.SetMeta(meta)
	promptNode.SetPrompts([]common.Prompt{})

	// Execute with verbose mode to get meta
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.NotNil(resp.AdditionalData)
	s.Equal("Please wait...", resp.AdditionalData[common.DataPromptMessage])
	s.Equal(meta, resp.Meta)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDisplayOnlyPrompt_WithoutMessage() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node")
	promptNode.SetPrompts([]common.Prompt{})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	// AdditionalData should not have message key if message is empty
	if resp.AdditionalData != nil {
		_, exists := resp.AdditionalData[common.DataPromptMessage]
		s.False(exists, "Message should not be in AdditionalData when empty")
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDisplayOnlyPrompt_IgnoresUserInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node")
	promptNode.SetPrompts([]common.Prompt{})

	// Even though user inputs are provided, display-only prompt should ignore them
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{"username": "user123"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDisplayOnlyPrompt_WithVerboseModeDisabled() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"type": "TEXT",
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetNextNode("next-node")
	promptNode.SetMeta(meta)
	promptNode.SetPrompts([]common.Prompt{})

	// Execute with verbose mode disabled
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     false,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Nil(resp.Meta, "Meta should not be included when verbose mode is disabled")
}

func (s *PromptOnlyNodeTestSuite) TestGetActionTypeForRef_FoundWithType() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(*promptNode)

	pn.SetPrompts([]common.Prompt{
		{
			Action: &common.Action{Ref: "action_1", Type: "login", NextNode: "auth"},
		},
		{
			Action: &common.Action{Ref: "action_2", Type: "social", NextNode: "social_auth"},
		},
	})

	s.Equal("login", pn.getActionTypeForRef("action_1"))
	s.Equal("social", pn.getActionTypeForRef("action_2"))
}

func (s *PromptOnlyNodeTestSuite) TestExecuteActionTypeForwarding() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "login_action", Type: "password_login", NextNode: "auth_node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "login_action",
		UserInputs:    map[string]string{"username": "testuser"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	// Verify action type is forwarded in ForwardedData
	s.NotNil(resp.ForwardedData)
	s.Equal("password_login", resp.ForwardedData[common.ForwardedDataKeyActionType])
}

func (s *PromptOnlyNodeTestSuite) TestExecuteActionTypeForwarding_MultipleActions() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Action: &common.Action{Ref: "google", Type: "social_google", NextNode: "google_auth"},
		},
		{
			Action: &common.Action{Ref: "github", Type: "social_github", NextNode: "github_auth"},
		},
	})

	// Test with google action
	ctx1 := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "google",
		UserInputs:    map[string]string{},
	}
	resp1, err1 := node.Execute(ctx1)

	s.Nil(err1)
	s.NotNil(resp1)
	s.NotNil(resp1.ForwardedData)
	s.Equal("social_google", resp1.ForwardedData[common.ForwardedDataKeyActionType])

	// Test with github action
	ctx2 := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "github",
		UserInputs:    map[string]string{},
	}
	resp2, err2 := node.Execute(ctx2)

	s.Nil(err2)
	s.NotNil(resp2)
	s.NotNil(resp2.ForwardedData)
	s.Equal("social_github", resp2.ForwardedData[common.ForwardedDataKeyActionType])
}

func (s *PromptOnlyNodeTestSuite) TestAppendMissingInputs_SkipsInputInRuntimeData() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
				{Identifier: "username", Ref: "input_username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		RuntimeData:   map[string]string{testEmailAttr: "user@example.com"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 1)
	s.Equal("username", resp.Inputs[0].Identifier, "email should be skipped because it is in RuntimeData")
}

func (s *PromptOnlyNodeTestSuite) TestAppendMissingInputs_SkipsInputInForwardedDataString() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
				{Identifier: "username", Ref: "input_username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: map[string]interface{}{testEmailAttr: "user@example.com"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 1)
	s.Equal("username", resp.Inputs[0].Identifier, "email should be skipped because it is a string in ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestAppendMissingInputs_DoesNotSkipForwardedDataNonString() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: map[string]interface{}{
			testEmailAttr: []providers.Input{{Identifier: testEmailAttr}},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 1, "email should NOT be skipped because forwarded value is not a string")
}

func (s *PromptOnlyNodeTestSuite) TestAppendMissingInputs_RuntimeDataDoesNotAffectNonMatchingInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)
	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
				{Identifier: "username", Ref: "input_username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		RuntimeData:   map[string]string{"someOtherKey": "value"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 2, "both inputs should appear because RuntimeData has no matching keys")
}

func (s *PromptOnlyNodeTestSuite) TestVerboseMetaTrimming_PartialInputSet() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "TEXT", "id": "heading"},
			map[string]interface{}{
				"type": common.MetaComponentTypeBlock,
				"id":   "form_block",
				"components": []interface{}{
					map[string]interface{}{"type": "TEXT_INPUT", "id": "input_given_name"},
					map[string]interface{}{"type": "TEXT_INPUT", "id": "input_family_name"},
					map[string]interface{}{"type": "TEXT_INPUT", "id": "input_email"},
					map[string]interface{}{"type": "ACTION", "id": "action_submit"},
				},
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "given_name", Ref: "input_given_name", Required: true},
				{Identifier: "family_name", Ref: "input_family_name", Required: true},
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
			},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{testEmailAttr: "user@example.com"},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 2)
	s.NotNil(resp.Meta)

	respMeta, ok := resp.Meta.(map[string]interface{})
	s.True(ok)
	topComps, ok := respMeta["components"].([]interface{})
	s.True(ok)
	s.Len(topComps, 2)

	// TEXT heading is always kept
	headingComp, ok := topComps[0].(map[string]interface{})
	s.True(ok)
	s.Equal("heading", headingComp["id"])

	// BLOCK contains only the two remaining inputs and the action
	blockComp, ok := topComps[1].(map[string]interface{})
	s.True(ok)
	s.Equal("form_block", blockComp["id"])
	nestedComps, ok := blockComp["components"].([]interface{})
	s.True(ok)
	s.Len(nestedComps, 3)

	ids := make([]string, 0, len(nestedComps))
	for _, c := range nestedComps {
		if m, ok := c.(map[string]interface{}); ok {
			ids = append(ids, m["id"].(string))
		}
	}
	s.ElementsMatch([]string{"input_given_name", "input_family_name", "action_submit"}, ids)
}

func (s *PromptOnlyNodeTestSuite) TestVerboseMetaTrimming_AllInputsMissing() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "TEXT", "id": "heading"},
			map[string]interface{}{
				"type": common.MetaComponentTypeBlock,
				"id":   "form_block",
				"components": []interface{}{
					map[string]interface{}{"type": "TEXT_INPUT", "id": "input_given_name"},
					map[string]interface{}{"type": "TEXT_INPUT", "id": "input_family_name"},
					map[string]interface{}{"type": "TEXT_INPUT", "id": "input_email"},
					map[string]interface{}{"type": "ACTION", "id": "action_submit"},
				},
			},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "given_name", Ref: "input_given_name", Required: true},
				{Identifier: "family_name", Ref: "input_family_name", Required: true},
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
			},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 3)
	s.NotNil(resp.Meta)

	respMeta, ok := resp.Meta.(map[string]interface{})
	s.True(ok)
	topComps, ok := respMeta["components"].([]interface{})
	s.True(ok)
	s.Len(topComps, 2)

	blockComp, ok := topComps[1].(map[string]interface{})
	s.True(ok)
	nestedComps, ok := blockComp["components"].([]interface{})
	s.True(ok)
	s.Len(nestedComps, 4, "all components should be present when all inputs are missing")
}

func (s *PromptOnlyNodeTestSuite) TestVerboseMetaTrimming_AllInputsSatisfied_ActionOnly() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "TEXT_INPUT", "id": "input_given_name"},
			map[string]interface{}{"type": "ACTION", "id": "action_submit"},
			map[string]interface{}{"type": "ACTION", "id": "action_cancel"},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "given_name", Ref: "input_given_name", Required: true},
			},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
		{
			Action: &common.Action{Ref: "action_cancel", NextNode: "exit"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "",
		UserInputs:    map[string]string{"given_name": "Alice"},
		Verbose:       true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 0, "all inputs satisfied")
	s.Len(resp.Actions, 2)
	s.NotNil(resp.Meta)

	respMeta, ok := resp.Meta.(map[string]interface{})
	s.True(ok)
	comps, ok := respMeta["components"].([]interface{})
	s.True(ok)
	s.Len(comps, 2, "input component should be dropped; only action components remain")

	ids := make([]string, 0, len(comps))
	for _, c := range comps {
		if m, ok := c.(map[string]interface{}); ok {
			ids = append(ids, m["id"].(string))
		}
	}
	s.ElementsMatch([]string{"action_submit", "action_cancel"}, ids)
}

func (s *PromptOnlyNodeTestSuite) TestVerboseMetaTrimming_DisabledWhenVerboseFalse() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "TEXT_INPUT", "id": "input_email"},
			map[string]interface{}{"type": "TEXT_INPUT", "id": "input_username"},
			map[string]interface{}{"type": "ACTION", "id": "action_submit"},
		},
	}

	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: testEmailAttr, Ref: "input_email", Required: true},
				{Identifier: "username", Ref: "input_username", Required: true},
			},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	// email is satisfied via RuntimeData; username is still missing — partial inputs
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{testEmailAttr: "user@example.com"},
		Verbose:     false,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Nil(resp.Meta, "Meta should be nil when verbose is false regardless of input state")
}

func (s *PromptOnlyNodeTestSuite) TestVerboseMetaTrimming_MetaNotMapStructure() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta("plain string meta")
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Ref: "input_username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	}

	s.NotPanics(func() {
		resp, err := node.Execute(ctx)
		s.Nil(err)
		s.NotNil(resp)
		s.Equal("plain string meta", resp.Meta, "non-map meta should be returned unchanged")
	})
}

func (s *PromptOnlyNodeTestSuite) TestExecuteActionTypeForwarding_NoTypeField() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	promptNode := node.(PromptNodeInterface)

	promptNode.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
			},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
			// No Type field
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{"username": "testuser"},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusComplete, resp.Status)
	// ForwardedData should not have actionType when action has no type
	if resp.ForwardedData != nil {
		actionType, exists := resp.ForwardedData[common.ForwardedDataKeyActionType]
		if exists {
			s.Empty(actionType, "Action type should be empty when not defined")
		}
	}
}

// ── enrichInputsFromForwardedData — schema-derived input injection ────────────

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_AddsInputNotInNodeResponse() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	// No prompt inputs configured — the schema-derived input comes only from ForwardedData.

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Inputs, 1)
	s.Equal(testEmailAttr, resp.Inputs[0].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_ClaimNeverSatisfiesPassword() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: externalIdentityData(map[string]interface{}{
			testEmailAttr: "a@example.com", "password": "chosen-by-idp",
		}),
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true},
				{Identifier: "password", Type: providers.InputTypePassword, Required: true},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)
	s.Equal("password", resp.Inputs[0].Identifier, "a claim must not satisfy a credential input")
}

// A forwarded input offering options is a choice the user makes, so a claim of the same name never
// answers it, while a plain input the claim holds is still taken from the claim.
func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_ClaimNeverSatisfiesAChoice() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: externalIdentityData(map[string]interface{}{
			testEmailAttr: "a@example.com", "username": "a@example.com",
		}),
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true},
				{Identifier: "username", Type: providers.InputTypeSelect,
					Options: []string{"a@example.com", "b@example.com"}},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Require().Len(resp.Inputs, 1)
	s.Equal("username", resp.Inputs[0].Identifier, "a claim must not answer a choice between options")
	s.Equal([]string{"a@example.com", "b@example.com"}, resp.Inputs[0].Options)
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_DoesNotDuplicateExistingInput() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: testEmailAttr, Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	emailCount := 0
	for _, inp := range resp.Inputs {
		if inp.Identifier == testEmailAttr {
			emailCount++
		}
	}
	s.Equal(1, emailCount, "email must appear exactly once, not duplicated from ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_MixedNewAndExisting() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)

	identifiers := make(map[string]int)
	for _, inp := range resp.Inputs {
		identifiers[inp.Identifier]++
	}
	s.Equal(1, identifiers["username"], "username must appear exactly once")
	s.Equal(1, identifiers[testEmailAttr], "email (schema-derived) must be appended once")
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_NilForwardedData_NoChange() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: nil,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)
	s.Equal("username", resp.Inputs[0].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_UpdatesRequiredFlag() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "email", Type: "TEXT_INPUT", Required: false}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "email", Type: "TEXT_INPUT", Required: true},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().Len(resp.Inputs, 1)
	s.True(resp.Inputs[0].Required, "required flag must be promoted to true by ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_PropagatesSelectOptions() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: "role", Type: providers.InputTypeSelect, Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "role", Type: providers.InputTypeSelect, Required: true,
					Options: []string{"admin", "user"}},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().Len(resp.Inputs, 1)
	s.Equal([]string{"admin", "user"}, resp.Inputs[0].Options, "options must be propagated from ForwardedData")
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_EmptyUserInput_InputAppended() {
	// A forwarded input whose identifier is present in UserInputs with an empty string must not be
	// treated as satisfied — it should still be appended to the response.
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{testEmailAttr: ""},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)
	s.Equal(testEmailAttr, resp.Inputs[0].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_EmptyRuntimeData_InputAppended() {
	// A forwarded input whose identifier is present in RuntimeData with an empty string must not be
	// treated as satisfied — it should still be appended to the response.
	// This is the federated-login scenario where the IdP sets the claim key but provides no value.
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{testEmailAttr: ""},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)
	s.Equal(testEmailAttr, resp.Inputs[0].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_EmptyScalarForwardedData_InputAppended() {
	// A forwarded input whose identifier is also present as an empty scalar string in ForwardedData
	// must not be treated as satisfied — it should still be appended to the response.
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			testEmailAttr: "",
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.Len(resp.Inputs, 1)
	s.Equal(testEmailAttr, resp.Inputs[0].Identifier)
}

func (s *PromptOnlyNodeTestSuite) TestHasRequiredInputs_UnknownActionFallsBackToAllInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Identifier: testInputName, Type: "TEXT_INPUT", Required: true}},
			Action: &common.Action{Ref: "known_action", NextNode: "next"},
		},
	})

	// CurrentAction is set but does not match any prompt action.
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "unknown_action",
		UserInputs:    map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().NotNil(resp)
	// Falls back to all inputs — username must be in the response.
	found := false
	for _, inp := range resp.Inputs {
		if inp.Identifier == testInputName {
			found = true
		}
	}
	s.True(found, "when action is unknown, all prompt inputs must be requested")
}

// ── appendSyntheticMetaComponents — meta synthesis ───────────────────────────

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_CreatedForSchemaInputWithDisplayName() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": "input_username", "type": "TEXT_INPUT"},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Ref: "input_username", Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		Verbose:       true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)

	// No BLOCK in original meta — synthetic input must be inside a generated BLOCK.
	var emailComp map[string]interface{}
	for _, c := range comps {
		cm, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		if cm["type"] == common.MetaComponentTypeBlock {
			for _, child := range cm["components"].([]interface{}) {
				if childMap, ok := child.(map[string]interface{}); ok && childMap["id"] == testEmailAttr {
					emailComp = childMap
				}
			}
		}
	}
	s.Require().NotNil(emailComp, "synthetic component for email should be present inside a BLOCK")
	s.Equal("Email Address", emailComp["label"], "label should use DisplayName")
	s.Equal("TEXT_INPUT", emailComp["type"], "type should match input.Type, not a generic INPUT string")
	s.Equal(testEmailAttr, emailComp["ref"], "ref should be set to the identifier")
	s.Equal(true, emailComp["required"], "required should be propagated")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_FallsBackToIdentifierWhenNoDisplayName() {
	meta := map[string]interface{}{
		"components": []interface{}{},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	// No prompt inputs — schema-derived input comes from ForwardedData
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: ""},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)
	s.Require().Len(comps, 1, "a single generated BLOCK should be present at the top level")

	block, ok := comps[0].(map[string]interface{})
	s.Require().True(ok)
	s.Equal(common.MetaComponentTypeBlock, block["type"], "synthetic inputs must be wrapped in a BLOCK")
	blockChildren, ok := block["components"].([]interface{})
	s.Require().True(ok)
	s.Require().Len(blockChildren, 1)

	comp := blockChildren[0].(map[string]interface{})
	s.Equal(testEmailAttr, comp["label"], "label must fall back to Identifier when DisplayName is empty")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_NotAddedWhenMetaComponentAlreadyExists() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": testEmailAttr, "type": "TEXT_INPUT", "label": "E-mail"},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Ref: testEmailAttr, Identifier: testEmailAttr, Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		Verbose:       true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)

	emailCount := 0
	for _, c := range comps {
		if cm, ok := c.(map[string]interface{}); ok && cm["id"] == testEmailAttr {
			emailCount++
		}
	}
	s.Equal(1, emailCount, "email component must not be duplicated when it already exists in meta")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_NotAddedWhenMetaComponentExistsByRef() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": "input_email", "ref": testEmailAttr, "type": "TEXT_INPUT", "label": "E-mail"},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email Address"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)

	emailCount := 0
	for _, c := range comps {
		if cm, ok := c.(map[string]interface{}); ok {
			if cm["ref"] == testEmailAttr || cm["id"] == testEmailAttr {
				emailCount++
			}
		}
	}
	s.Equal(1, emailCount, "email component must not be duplicated when meta component ref matches identifier")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_ExistingComponentPromotedToPasswordType() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"id":       "input_pin",
				"ref":      "pin",
				"type":     "TEXT_INPUT",
				"label":    "PIN",
				"required": false,
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Ref: "pin", Identifier: "pin", Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		Verbose:       true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "pin", Type: providers.InputTypePassword, Required: true, DisplayName: "PIN"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	s.NotNil(resp.Meta)
	s.Require().Len(resp.Inputs, 1)
	s.Equal(providers.InputTypePassword, resp.Inputs[0].Type)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)
	s.Require().Len(comps, 1)

	comp, ok := comps[0].(map[string]interface{})
	s.Require().True(ok)
	s.Equal(providers.InputTypePassword, comp["type"], "existing meta component must be promoted to password type")
	s.Equal(true, comp["required"], "existing meta component must reflect promoted required flag")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_PromotionDoesNotMutateSharedMeta() {
	original := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"id":       "input_pin",
				"ref":      "pin",
				"type":     "TEXT_INPUT",
				"required": false,
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(original)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Ref: "pin", Identifier: "pin", Required: true}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{},
		Verbose:       true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "pin", Type: providers.InputTypePassword, Required: true},
			},
		},
	}

	_, err := node.Execute(ctx)
	s.Require().Nil(err)

	// The original meta map must be untouched after the first execution.
	origComps, _ := original["components"].([]interface{})
	origComp, _ := origComps[0].(map[string]interface{})
	s.Equal("TEXT_INPUT", origComp["type"], "original meta component type must not be mutated by promotion")
	s.Equal(false, origComp["required"], "original meta component required must not be mutated by promotion")

	// A second execution must still see the correct (unpromoted) original.
	resp2, err := node.Execute(ctx)
	s.Require().Nil(err)
	metaMap, _ := resp2.Meta.(map[string]interface{})
	comps, _ := metaMap["components"].([]interface{})
	s.Require().Len(comps, 1)
	comp, _ := comps[0].(map[string]interface{})
	s.Equal(providers.InputTypePassword, comp["type"], "second execution must still promote the type correctly")
	s.Equal(true, comp["required"], "second execution must still promote required correctly")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_ExistingComponentCarriesTheDefaultAsValue() {
	original := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": "input_department", "ref": "department", "type": "TEXT_INPUT"},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(original)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{
				Ref: "input_department", Identifier: "department", Type: providers.InputTypeText,
				DefaultValue: "Computer Science",
			}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	resp, err := node.Execute(&providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	})

	s.Require().Nil(err)
	metaMap, _ := resp.Meta.(map[string]interface{})
	comps, _ := metaMap["components"].([]interface{})
	s.Require().Len(comps, 1)
	comp, _ := comps[0].(map[string]interface{})
	s.Equal("Computer Science", comp["value"])

	origComps, _ := original["components"].([]interface{})
	origComp, _ := origComps[0].(map[string]interface{})
	s.NotContains(origComp, "value", "the shared node meta must not be mutated")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_DefaultReplacesAStaleComponentValue() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": "input_department", "ref": "department", "type": "TEXT_INPUT", "value": "Old"},
		},
	})
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{
				Ref: "input_department", Identifier: "department", Type: providers.InputTypeText, DefaultValue: "New",
			}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	resp, err := node.Execute(&providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	})

	s.Require().Nil(err)
	metaMap, _ := resp.Meta.(map[string]interface{})
	comps, _ := metaMap["components"].([]interface{})
	s.Require().Len(comps, 1)
	comp, _ := comps[0].(map[string]interface{})
	s.Equal("New", comp["value"])
}

// The prompt shown again after a failed validation carries the default value in both the input and the
// meta, the same way the first prompt does.
func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_ReturnsTheDefaultAfterAValidationFailure() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": "input_department", "ref": "department", "type": "TEXT_INPUT"},
		},
	})
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{
				Ref: "input_department", Identifier: "department", Type: providers.InputTypeText,
				DefaultValue: "Computer Science",
				Validation: []providers.ValidationRule{
					{Type: providers.ValidationTypeMinLength, Value: float64(5), Message: "validation.minLength"},
				},
			}},
			Action: &common.Action{Ref: "submit", NextNode: "next"},
		},
	})

	resp, err := node.Execute(&providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{"department": "CS"},
		Verbose:       true,
	})

	s.Require().Nil(err)
	s.NotEmpty(resp.FieldErrors)
	s.Require().Len(resp.Inputs, 1)
	s.Equal("Computer Science", resp.Inputs[0].DefaultValue)
	metaMap, _ := resp.Meta.(map[string]interface{})
	comps, _ := metaMap["components"].([]interface{})
	s.Require().Len(comps, 1)
	comp, _ := comps[0].(map[string]interface{})
	s.Equal("Computer Science", comp["value"])
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_InsertedInsideBlockBeforeAction() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"id": "image", "type": "IMAGE"},
			map[string]interface{}{
				"id":   "block_schema",
				"type": common.MetaComponentTypeBlock,
				"components": []interface{}{
					map[string]interface{}{"id": "action_submit", "type": "ACTION", "ref": "action_submit"},
				},
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{},
			Action: &common.Action{Ref: "action_submit", NextNode: "provisioning"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "mobile_number", Type: "TEXT_INPUT", Required: true, DisplayName: "Mobile Number"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	topComps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)
	s.Len(topComps, 2, "top-level component count must not change — synthetic input goes inside the BLOCK")

	// Find the BLOCK and inspect its children.
	var blockChildren []interface{}
	for _, c := range topComps {
		cm, ok := c.(map[string]interface{})
		if !ok {
			continue
		}
		if cm["type"] == common.MetaComponentTypeBlock {
			blockChildren, _ = cm["components"].([]interface{})
		}
	}
	s.Require().Len(blockChildren, 2, "BLOCK must contain the synthetic input and the original action")

	inputComp, ok := blockChildren[0].(map[string]interface{})
	s.Require().True(ok)
	s.Equal("mobile_number", inputComp["id"], "synthetic input must be first — before the ACTION")
	s.Equal("TEXT_INPUT", inputComp["type"])
	s.Equal("mobile_number", inputComp["ref"])
	s.Equal("Mobile Number", inputComp["label"])
	s.Equal(true, inputComp["required"])

	actionComp, ok := blockChildren[1].(map[string]interface{})
	s.Require().True(ok)
	s.Equal("ACTION", actionComp["type"], "ACTION must remain after the synthetic input")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_PlaceholderReplacedWithSyntheticInputs() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"id":   "block_dynamic",
				"type": common.MetaComponentTypeBlock,
				"components": []interface{}{
					map[string]interface{}{
						"id":   "dynamic_inputs",
						"type": common.MetaComponentTypeDynamicInputPlaceholder,
					},
					map[string]interface{}{"id": "action_submit", "type": "ACTION", "ref": "action_submit"},
				},
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true, DisplayName: "Email"},
				{Identifier: "given_name", Type: "TEXT_INPUT", Required: true, DisplayName: "First Name"},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	topComps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)
	s.Len(topComps, 1)

	block, ok := topComps[0].(map[string]interface{})
	s.Require().True(ok)
	s.Equal(common.MetaComponentTypeBlock, block["type"])

	children, ok := block["components"].([]interface{})
	s.Require().True(ok)
	// placeholder replaced by 2 synthetic inputs + 1 action = 3 total
	s.Require().Len(children, 3, "placeholder must be replaced by synthetic inputs; ACTION remains at end")

	// No placeholder in final output.
	for _, c := range children {
		if cm, ok := c.(map[string]interface{}); ok {
			s.NotEqual(common.MetaComponentTypeDynamicInputPlaceholder, cm["type"],
				"placeholder must not appear in the final meta")
		}
	}

	email, ok := children[0].(map[string]interface{})
	s.Require().True(ok)
	s.Equal(testEmailAttr, email["id"])
	s.Equal("Email", email["label"])

	action, ok := children[2].(map[string]interface{})
	s.Require().True(ok)
	s.Equal("ACTION", action["type"], "ACTION must stay after synthetic inputs")
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_PlaceholderStrippedWhenNoSyntheticInputs() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"id":   "block_dynamic",
				"type": common.MetaComponentTypeBlock,
				"components": []interface{}{
					map[string]interface{}{
						"id":   "dynamic_inputs",
						"type": common.MetaComponentTypeDynamicInputPlaceholder,
					},
					map[string]interface{}{"id": "action_submit", "type": "ACTION", "ref": "action_submit"},
				},
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	// No ForwardedData inputs — no synthetic inputs will be generated.
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	topComps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)

	block, ok := topComps[0].(map[string]interface{})
	s.Require().True(ok)
	children, ok := block["components"].([]interface{})
	s.Require().True(ok)
	// placeholder removed, only ACTION remains
	s.Require().Len(children, 1, "placeholder must be stripped even when there are no synthetic inputs")
	action, ok := children[0].(map[string]interface{})
	s.Require().True(ok)
	s.Equal("ACTION", action["type"])
	for _, c := range children {
		if cm, ok := c.(map[string]interface{}); ok {
			s.NotEqual(common.MetaComponentTypeDynamicInputPlaceholder, cm["type"],
				"placeholder must never appear in the final meta")
		}
	}
}

func (s *PromptOnlyNodeTestSuite) TestFilterMetaComponents_NonMapComponentPassedThrough() {
	// filterMetaComponents is exercised via trimMetaToRequestedInputs in verbose mode.
	// A non-map element (plain string) in the components list covers the !ok branch
	// that passes non-map items through unchanged. The node must be in an incomplete
	// state (no action selected, required input missing) so that meta is rendered.
	meta := map[string]interface{}{
		"components": []interface{}{
			"plain-string-component",
			map[string]interface{}{
				"id":   "block_inputs",
				"type": common.MetaComponentTypeBlock,
				"components": []interface{}{
					map[string]interface{}{"id": "input_username", "ref": "input_username", "type": "TEXT_INPUT"},
					map[string]interface{}{"id": "action_submit", "type": "ACTION", "ref": "action_submit"},
				},
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Ref: "input_username", Identifier: "username", Required: true}},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	// No action selected + required input missing → node is INCOMPLETE → meta rendered.
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)
	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)
	found := false
	for _, c := range comps {
		if str, ok := c.(string); ok && str == "plain-string-component" {
			found = true
		}
	}
	s.True(found, "non-map components must pass through filterMetaComponents unchanged")
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_SkipsInputAlreadyInUserInputs() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{testEmailAttr: "user@example.com"},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true},
				{Identifier: "username", Type: "TEXT_INPUT", Required: true},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	for _, inp := range resp.Inputs {
		s.NotEqual(testEmailAttr, inp.Identifier,
			"email already in UserInputs must not appear in missing inputs")
	}
	identifiers := make(map[string]bool)
	for _, inp := range resp.Inputs {
		identifiers[inp.Identifier] = true
	}
	s.True(identifiers["username"], "username not in UserInputs must be appended")
}

func (s *PromptOnlyNodeTestSuite) TestEnrichInputsFromForwardedData_SkipsInputAlreadyInRuntimeData() {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{testEmailAttr: "user@example.com"},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: testEmailAttr, Type: "TEXT_INPUT", Required: true},
				{Identifier: "username", Type: "TEXT_INPUT", Required: true},
			},
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp)
	for _, inp := range resp.Inputs {
		s.NotEqual(testEmailAttr, inp.Identifier,
			"email already in RuntimeData must not appear in missing inputs")
	}
}

func (s *PromptOnlyNodeTestSuite) TestSyntheticMeta_EmptyInputType_FallsBackToText() {
	meta := map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{
				"id":   "block_inputs",
				"type": common.MetaComponentTypeBlock,
				"components": []interface{}{
					map[string]interface{}{
						"id":   "dynamic_inputs",
						"type": common.MetaComponentTypeDynamicInputPlaceholder,
					},
					map[string]interface{}{"id": "action_submit", "type": "ACTION", "ref": "action_submit"},
				},
			},
		},
	}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetMeta(meta)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{{Ref: "input_email", Identifier: testEmailAttr, Required: true}},
			Action: &common.Action{Ref: "action_submit", NextNode: "next"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		ForwardedData: map[string]interface{}{
			common.ForwardedDataKeyInputs: []providers.Input{
				{Identifier: "schemaField", Type: "", Required: true, DisplayName: "Schema Field"},
			},
		},
		Verbose: true,
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	comps, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)

	for _, comp := range comps {
		blockMap, ok := comp.(map[string]interface{})
		if !ok || blockMap["type"] != common.MetaComponentTypeBlock {
			continue
		}
		inner, ok := blockMap["components"].([]interface{})
		s.Require().True(ok)
		for _, ic := range inner {
			icMap, ok := ic.(map[string]interface{})
			if !ok {
				continue
			}
			if icMap["ref"] == "schemaField" {
				s.Equal(providers.InputTypeText, icMap["type"],
					"empty input type must fall back to TEXT")
				return
			}
		}
	}
	s.Fail("synthetic component for schemaField not found in meta")
}

func loginOptionsProps() map[string]interface{} {
	return map[string]interface{}{
		common.NodePropertyAuthMethodMapping: map[string]interface{}{
			"urn:thunderid:acr:password":       "pwd",
			"urn:thunderid:acr:generated-code": "otp",
			"urn:thunderid:acr:linked-wallet":  "wallet",
		},
	}
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_GetSetVariant() {
	node := newPromptNode("login-chooser", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)

	s.Equal(providers.NodeVariant(""), pn.GetVariant())
	pn.SetVariant(providers.NodeVariantLoginOptions)
	s.Equal(providers.NodeVariantLoginOptions, pn.GetVariant())
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_NoACRFilter_AllActionsReturned() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	// No requested_acr_values in RuntimeData → all actions returned
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Len(resp.Actions, 2)
	refs := []string{resp.Actions[0].Ref, resp.Actions[1].Ref}
	s.ElementsMatch([]string{"pwd", "otp"}, refs)
	// On the prompt-out leg, allowed_login_options should record the action refs.
	s.NotEmpty(resp.RuntimeData[common.RuntimeKeyAllowedLoginOptions],
		"allowed_login_options must be set on the prompt-out leg")
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_SingleACRFilter() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
		{Action: &common.Action{Ref: "wallet", NextNode: "wallet-node"}},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status,
		"login_options node must auto-select when only one ACR option remains after filtering")
	s.Equal("otp-node", resp.NextNodeID, "must forward to the next node for the auto-selected action")
	s.Empty(resp.Actions, "chooser actions must not be returned after auto-selection")
	s.Equal("otp", ctx.CurrentAction, "context must have the auto-selected action")
	s.Equal("urn:thunderid:acr:generated-code", resp.RuntimeData[common.RuntimeKeySelectedAuthClass],
		"selected_auth_class must be recorded for the auto-selected ACR")
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_ConsumesOnlyTheActionInputs() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{
			Inputs: []providers.Input{
				{Identifier: "username", Required: true},
				{Identifier: "password", Required: true},
			},
			Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"},
		},
		{
			Inputs: []providers.Input{{Identifier: "mobile_number", Required: true}},
			Action: &common.Action{Ref: "otp", NextNode: "otp-node"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "pwd",
		UserInputs:    map[string]string{"username": "alice", "password": "secret", "mobile_number": "+94771234567"},
		RuntimeData:   map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("pwd-node", resp.NextNodeID)
	s.Equal([]string{"username", "password"}, ctx.GetConsumedInputs())
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_SingleACRFilterFromSharedRuntimeData() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
		{Action: &common.Action{Ref: "wallet", NextNode: "wallet-node"}},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
		SharedRuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("otp-node", resp.NextNodeID)
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_PreferenceOrder() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	// Graph order: password first, then OTP
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	// Preference order: OTP first, then password
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code urn:thunderid:acr:password",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().Len(resp.Actions, 2)
	s.Equal("otp", resp.Actions[0].Ref, "OTP should be first per preference order")
	s.Equal("pwd", resp.Actions[1].Ref, "password should be second per preference order")
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_UntaggedPromptsAlwaysIncluded() {
	// authMethodMapping covers only "pwd"; "other" is not gated by ACR and should always appear.
	node := newPromptNode("login-chooser", map[string]interface{}{
		common.NodePropertyAuthMethodMapping: map[string]interface{}{
			"urn:thunderid:acr:password": "pwd",
		},
	}, false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		// Action ref not in authMethodMapping — non-ACR-gated, should always be included
		{Action: &common.Action{Ref: "other", NextNode: "other-node"}},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			// Only password requested; non-gated prompt should still appear
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:password",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().Len(resp.Actions, 2)
	refs := []string{resp.Actions[0].Ref, resp.Actions[1].Ref}
	s.Contains(refs, "pwd")
	s.Contains(refs, "other")
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_GracefulFallback_NoMatchingACR() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	// Requested ACR not present in any prompt → graceful fallback returns all
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:biometrics",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().Len(resp.Actions, 2, "all prompts should be returned as fallback")
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_CompletedACRWritten() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		UserInputs:    map[string]string{},
		CurrentAction: "pwd",
		RuntimeData:   map[string]string{},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("pwd-node", resp.NextNodeID)
	s.Equal("urn:thunderid:acr:password", resp.RuntimeData[common.RuntimeKeySelectedAuthClass])
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_CompletedACRWritten_WithACRFilter() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	// Only OTP requested; user picks otp
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		UserInputs:    map[string]string{},
		CurrentAction: "otp",
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code",
			common.RuntimeKeyAllowedLoginOptions:  "otp",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("otp-node", resp.NextNodeID)
	s.Equal("urn:thunderid:acr:generated-code", resp.RuntimeData[common.RuntimeKeySelectedAuthClass])
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_DisallowedActionRejected() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	// Allowed list (from a prior prompt-out leg) restricts to "otp" only.
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		UserInputs:    map[string]string{},
		CurrentAction: "pwd",
		RuntimeData: map[string]string{
			common.RuntimeKeyAllowedLoginOptions: "otp",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusFailure, resp.Status,
		"selecting an action outside allowed_login_options must fail")
	s.NotNil(resp.Error, "Should set error when action is not in allowed_login_options")
}

func (s *PromptOnlyNodeTestSuite) TestLoginOptionsVariant_AllowedLoginOptionsCaptured() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(PromptNodeInterface)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
		{Action: &common.Action{Ref: "wallet", NextNode: "wallet-node"}},
	})

	// Two requested ACRs ⇒ two allowed options on the prompt-out leg.
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code urn:thunderid:acr:password",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal("otp pwd", resp.RuntimeData[common.RuntimeKeyAllowedLoginOptions],
		"allowed_login_options must list refs in ACR-preference order")
}

func (s *PromptOnlyNodeTestSuite) TestNonLoginOptionsVariant_UnaffectedByACRValues() {
	node := newPromptNode("standard-prompt", map[string]interface{}{}, false, false)
	pn := node.(PromptNodeInterface)
	// No variant set
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code",
		},
	}
	resp, err := node.Execute(ctx)

	// Both actions must be returned — no filtering for non-login_options nodes
	s.Nil(err)
	s.Require().Len(resp.Actions, 2)
	s.Empty(resp.RuntimeData[common.RuntimeKeyAllowedLoginOptions],
		"allowed_login_options must not be set for non-login_options nodes")
}

func (s *PromptOnlyNodeTestSuite) TestFilteredMeta_ActionComponentsReorderedByACR() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(*promptNode)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	// Graph order: password, otp, wallet
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
		{Action: &common.Action{Ref: "wallet", NextNode: "wallet-node"}},
	})
	pn.SetMeta(map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "ACTION", "id": "pwd"},
			map[string]interface{}{"type": "ACTION", "id": "otp"},
			map[string]interface{}{"type": "ACTION", "id": "wallet"},
		},
	})

	// ACR preference: otp first, then wallet, then password
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code " +
				"urn:thunderid:acr:linked-wallet " + "urn:thunderid:acr:password",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Require().NotNil(resp.Meta)

	metaMap, ok := resp.Meta.(map[string]interface{})
	s.Require().True(ok)
	components, ok := metaMap["components"].([]interface{})
	s.Require().True(ok)
	s.Require().Len(components, 3)

	ids := make([]string, 3)
	for i, c := range components {
		ids[i], _ = c.(map[string]interface{})["id"].(string)
	}
	s.Equal([]string{"otp", "wallet", "pwd"}, ids, "ACTION components should follow ACR preference order")
}

func (s *PromptOnlyNodeTestSuite) TestFilteredMeta_NonActionComponentsRetainPosition() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(*promptNode)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
	})
	pn.SetMeta(map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "TEXT", "id": "heading"},
			map[string]interface{}{"type": "ACTION", "id": "pwd"},
			map[string]interface{}{"type": "DIVIDER", "id": "div1"},
			map[string]interface{}{"type": "ACTION", "id": "otp"},
			map[string]interface{}{"type": "TEXT", "id": "footer"},
		},
	})

	// Preference: otp first, then password
	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code urn:thunderid:acr:password",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Require().NotNil(resp.Meta)

	metaMap := resp.Meta.(map[string]interface{})
	components := metaMap["components"].([]interface{})
	s.Require().Len(components, 5)

	ids := make([]string, 5)
	for i, c := range components {
		ids[i], _ = c.(map[string]interface{})["id"].(string)
	}
	// Non-ACTION components stay; ACTION slots are filled in ACR preference order
	s.Equal([]string{"heading", "otp", "div1", "pwd", "footer"}, ids)
}

func (s *PromptOnlyNodeTestSuite) TestFilteredMeta_FilteredOutActionsDropped() {
	node := newPromptNode("login-chooser", loginOptionsProps(), false, false)
	pn := node.(*promptNode)
	pn.SetVariant(providers.NodeVariantLoginOptions)
	pn.SetPrompts([]common.Prompt{
		{Action: &common.Action{Ref: "pwd", NextNode: "pwd-node"}},
		{Action: &common.Action{Ref: "otp", NextNode: "otp-node"}},
		{Action: &common.Action{Ref: "wallet", NextNode: "wallet-node"}},
	})
	pn.SetMeta(map[string]interface{}{
		"components": []interface{}{
			map[string]interface{}{"type": "ACTION", "id": "pwd"},
			map[string]interface{}{"type": "ACTION", "id": "otp"},
			map[string]interface{}{"type": "ACTION", "id": "wallet"},
		},
	})

	ctx := &providers.NodeContext{
		ExecutionID: "test-flow",
		UserInputs:  map[string]string{},
		Verbose:     true,
		RuntimeData: map[string]string{
			common.RuntimeKeyRequestedAuthClasses: "urn:thunderid:acr:generated-code",
		},
	}
	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status,
		"single ACR filter must trigger auto-selection and complete the node")
	s.Equal("otp-node", resp.NextNodeID)
	s.Nil(resp.Meta, "meta is not returned for a completed (auto-selected) chooser node")
}

func (s *PromptOnlyNodeTestSuite) TestBuildSyntheticComponentList_SelectCarriesOptions() {
	node := &promptNode{}
	inputs := []providers.Input{
		{
			Identifier:  "tier",
			Type:        providers.InputTypeSelect,
			Required:    true,
			DisplayName: "Tier",
			Options:     []string{"Gold", "Platinum", "Bronze"},
		},
		{Identifier: "nickname", Type: providers.InputTypeText},
	}

	synthetic, promotions := node.buildSyntheticComponentList(
		inputs, map[string]map[string]interface{}{}, map[string]struct{}{})

	s.Empty(promotions)
	s.Len(synthetic, 2)

	tier, ok := synthetic[0].(map[string]interface{})
	s.True(ok)
	s.Equal(providers.InputTypeSelect, tier["type"])
	s.Equal(true, tier["required"])
	s.Equal([]string{"Gold", "Platinum", "Bronze"}, tier["options"])

	// Non-select inputs must not gain an options key.
	nickname, ok := synthetic[1].(map[string]interface{})
	s.True(ok)
	_, hasOptions := nickname["options"]
	s.False(hasOptions)
}

func (s *PromptOnlyNodeTestSuite) TestBuildSyntheticComponentList_SelectWithoutOptionsOmitsKey() {
	node := &promptNode{}
	inputs := []providers.Input{{Identifier: "tier", Type: providers.InputTypeSelect}}

	synthetic, _ := node.buildSyntheticComponentList(
		inputs, map[string]map[string]interface{}{}, map[string]struct{}{})

	s.Len(synthetic, 1)
	tier, _ := synthetic[0].(map[string]interface{})
	_, hasOptions := tier["options"]
	s.False(hasOptions)
}

func (s *PromptOnlyNodeTestSuite) TestBuildSyntheticComponentList_KeepsMetaTextInputForSelect() {
	node := &promptNode{}
	metaComps := map[string]map[string]interface{}{
		"tier": {"id": "tier", "ref": "tier", "type": "TEXT_INPUT"},
	}
	inputs := []providers.Input{{
		Identifier: "tier",
		Type:       providers.InputTypeSelect,
		Options:    []string{"Gold", "Bronze"},
	}}

	synthetic, promotions := node.buildSyntheticComponentList(
		inputs, metaComps, map[string]struct{}{})

	s.Empty(synthetic)
	s.Empty(promotions)
}

func (s *PromptOnlyNodeTestSuite) TestBuildSyntheticComponentList_KeepsExistingSelectMeta() {
	node := &promptNode{}
	metaComps := map[string]map[string]interface{}{
		"tier": {"id": "tier", "ref": "tier", "type": "SELECT", "options": []interface{}{}},
	}
	inputs := []providers.Input{{
		Identifier: "tier",
		Type:       providers.InputTypeSelect,
		Options:    []string{"Gold"},
	}}

	_, promotions := node.buildSyntheticComponentList(
		inputs, metaComps, map[string]struct{}{})

	s.Empty(promotions)
}

// promptWithInputs builds a prompt node whose single prompt holds the given inputs.
func promptWithInputs(inputs ...providers.Input) NodeInterface {
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	node.(PromptNodeInterface).SetPrompts([]common.Prompt{
		{Inputs: inputs, Action: &common.Action{Ref: "submit", NextNode: "next"}},
	})
	return node
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsPromptedPrefilledAndNotStored() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}}

	resp, err := promptWithInputs(department).Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusIncomplete, resp.Status)
	s.Equal(common.NodeResponseTypeView, resp.Type)
	s.Require().Len(resp.Inputs, 1)
	s.Equal("department", resp.Inputs[0].Identifier)
	s.Equal("Computer Science", resp.Inputs[0].DefaultValue)
	s.NotContains(ctx.UserInputs, "department")
}

// A page refresh runs the prompt again with nothing submitted, so the input is asked for again with its
// default.
func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsPromptedAgainWhenNothingWasSubmitted() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	node := promptWithInputs(department)
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}}

	for range 2 {
		resp, err := node.Execute(ctx)

		s.Nil(err)
		s.Equal(common.NodeStatusIncomplete, resp.Status)
		s.Require().Len(resp.Inputs, 1)
		s.Equal("Computer Science", resp.Inputs[0].DefaultValue)
	}
	s.NotContains(ctx.UserInputs, "department")
}

// The only action of the prompt is not selected for the person while an input is still unanswered, on
// the first run and on a refresh.
func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputDoesNotAutoSelectTheAction() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	node := promptWithInputs(department)
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}}

	for range 2 {
		resp, err := node.Execute(ctx)

		s.Nil(err)
		s.Equal(common.NodeStatusIncomplete, resp.Status)
		s.Empty(ctx.CurrentAction)
		s.Require().Len(resp.Actions, 1)
		s.Equal("submit", resp.Actions[0].Ref)
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsAppliedOnSubmit() {
	cases := []struct {
		name       string
		userInputs map[string]string
	}{
		{"left out", map[string]string{}},
		{"submitted empty", map[string]string{"department": ""}},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			department := providers.Input{
				Identifier: "department", Type: providers.InputTypeText, Required: true,
				DefaultValue: "Computer Science",
			}
			ctx := &providers.NodeContext{ExecutionID: "test-flow", CurrentAction: "submit", UserInputs: tc.userInputs}

			resp, err := promptWithInputs(department).Execute(ctx)

			s.Nil(err)
			s.Equal(common.NodeStatusComplete, resp.Status)
			s.Equal("next", resp.NextNodeID)
			s.Equal("Computer Science", ctx.UserInputs["department"])
		})
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsAppliedWhenTheActionIsAutoSelected() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{"department": ""}}

	resp, err := promptWithInputs(department).Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("submit", ctx.CurrentAction)
	s.Equal("Computer Science", ctx.UserInputs["department"])
}

// Only the inputs of the submitted prompt take their defaults.
func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsAppliedOnlyForTheSubmittedPrompt() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	faculty := providers.Input{Identifier: "faculty", Type: providers.InputTypeText, DefaultValue: "Engineering"}
	node := newPromptNode("prompt-1", map[string]interface{}{}, false, false)
	node.(PromptNodeInterface).SetPrompts([]common.Prompt{
		{Inputs: []providers.Input{department}, Action: &common.Action{Ref: "first", NextNode: "next"}},
		{Inputs: []providers.Input{faculty}, Action: &common.Action{Ref: "second", NextNode: "next"}},
	})
	ctx := &providers.NodeContext{ExecutionID: "test-flow", CurrentAction: "first", UserInputs: map[string]string{}}

	resp, err := node.Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("Computer Science", ctx.UserInputs["department"])
	s.NotContains(ctx.UserInputs, "faculty")
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputKeepsSubmittedValue() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	ctx := &providers.NodeContext{
		ExecutionID:   "test-flow",
		CurrentAction: "submit",
		UserInputs:    map[string]string{"department": "Mathematics"},
	}

	resp, err := promptWithInputs(department).Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, resp.Status)
	s.Equal("Mathematics", ctx.UserInputs["department"])
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsSkippedByALaterPrompt() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	ctx := &providers.NodeContext{ExecutionID: "test-flow", CurrentAction: "submit", UserInputs: map[string]string{}}

	first, err := promptWithInputs(department).Execute(ctx)
	s.Nil(err)
	s.Equal(common.NodeStatusComplete, first.Status)

	ctx.CurrentAction = ""
	second, err := promptWithInputs(department).Execute(ctx)

	s.Nil(err)
	s.Equal(common.NodeStatusComplete, second.Status)
	s.Empty(second.Inputs)
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputIsNotPromptedWhenAValueExists() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	cases := []struct {
		name          string
		userInputs    map[string]string
		runtimeData   map[string]string
		forwardedData map[string]interface{}
		wantInput     string
	}{
		{"submitted value", map[string]string{"department": "Mathematics"}, nil, nil, "Mathematics"},
		{"runtime value", map[string]string{}, map[string]string{"department": "Mathematics"}, nil, ""},
		{"forwarded value", map[string]string{}, nil, map[string]interface{}{"department": "Mathematics"}, ""},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			ctx := &providers.NodeContext{
				ExecutionID:   "test-flow",
				UserInputs:    tc.userInputs,
				RuntimeData:   tc.runtimeData,
				ForwardedData: tc.forwardedData,
			}

			resp, err := promptWithInputs(department).Execute(ctx)

			s.Nil(err)
			s.Equal(common.NodeStatusComplete, resp.Status)
			s.Equal(tc.wantInput, ctx.UserInputs["department"])
		})
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteDefaultInputDoesNotReplaceAnExistingValueOnSubmit() {
	department := providers.Input{
		Identifier: "department", Type: providers.InputTypeText, DefaultValue: "Computer Science",
	}
	cases := []struct {
		name          string
		userInputs    map[string]string
		runtimeData   map[string]string
		forwardedData map[string]interface{}
		wantInput     string
	}{
		{"submitted value", map[string]string{"department": "Mathematics"}, nil, nil, "Mathematics"},
		{"runtime value", map[string]string{"department": ""}, map[string]string{"department": "Mathematics"}, nil, ""},
		{"forwarded value", map[string]string{}, nil, map[string]interface{}{"department": "Mathematics"}, ""},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			ctx := &providers.NodeContext{
				ExecutionID:   "test-flow",
				CurrentAction: "submit",
				UserInputs:    tc.userInputs,
				RuntimeData:   tc.runtimeData,
				ForwardedData: tc.forwardedData,
			}

			resp, err := promptWithInputs(department).Execute(ctx)

			s.Nil(err)
			s.Equal(common.NodeStatusComplete, resp.Status)
			s.Equal(tc.wantInput, ctx.UserInputs["department"])
		})
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteConstantInputFailsWithServerError() {
	cases := []struct {
		name  string
		input providers.Input
	}{
		{"with a default", providers.Input{
			Identifier: "faculty", Type: providers.InputTypeText, DefaultValue: "Engineering", Constant: true,
		}},
		{"without a default", providers.Input{Identifier: "faculty", Type: providers.InputTypeText, Constant: true}},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			ctx := &providers.NodeContext{ExecutionID: "test-flow", UserInputs: map[string]string{}}

			resp, err := promptWithInputs(tc.input).Execute(ctx)

			s.Nil(resp)
			s.Require().NotNil(err)
			s.Equal(tidcommon.InternalServerError.Code, err.Code)
		})
	}
}

func (s *PromptOnlyNodeTestSuite) TestExecuteForwardedInputsWithDefaults() {
	department := func(extra providers.Input) providers.Input {
		extra.Identifier, extra.Type = "department", providers.InputTypeText
		return extra
	}
	notes := providers.Input{Identifier: "notes", Type: providers.InputTypeText, Required: true}
	forwarded := func(inputs ...providers.Input) map[string]interface{} {
		return map[string]interface{}{common.ForwardedDataKeyInputs: inputs}
	}

	cases := []struct {
		name          string
		declared      []providers.Input
		userInputs    map[string]string
		runtimeData   map[string]string
		forwardedData map[string]interface{}
		wantShown     map[string]string
		wantStored    string
	}{
		{
			name:          "default is prompted prefilled and the forwarded input only adds its flags",
			declared:      []providers.Input{department(providers.Input{DefaultValue: "D1"})},
			userInputs:    map[string]string{},
			forwardedData: forwarded(department(providers.Input{Required: true})),
			wantShown:     map[string]string{"department": "D1"},
			wantStored:    "",
		},
		{
			name:          "existing value keeps the default out and hides the forwarded input",
			declared:      []providers.Input{department(providers.Input{DefaultValue: "D1"}), notes},
			userInputs:    map[string]string{"department": "U"},
			forwardedData: forwarded(department(providers.Input{Required: true})),
			wantShown:     map[string]string{"notes": ""},
			wantStored:    "U",
		},
		{
			name:          "a forwarded input is shown as it is, its own default is not applied",
			declared:      []providers.Input{notes},
			userInputs:    map[string]string{},
			forwardedData: forwarded(department(providers.Input{DefaultValue: "D3"})),
			wantShown:     map[string]string{"notes": "", "department": ""},
			wantStored:    "",
		},
		{
			name:          "forwarded value keeps the default out",
			declared:      []providers.Input{department(providers.Input{DefaultValue: "D1"}), notes},
			userInputs:    map[string]string{},
			forwardedData: map[string]interface{}{"department": "F"},
			wantShown:     map[string]string{"notes": ""},
			wantStored:    "",
		},
		{
			name:        "runtime value keeps the default out",
			declared:    []providers.Input{department(providers.Input{DefaultValue: "D1"}), notes},
			userInputs:  map[string]string{},
			runtimeData: map[string]string{"department": "R"},
			wantShown:   map[string]string{"notes": ""},
			wantStored:  "",
		},
	}

	for _, tc := range cases {
		s.Run(tc.name, func() {
			ctx := &providers.NodeContext{
				ExecutionID:   "test-flow",
				UserInputs:    tc.userInputs,
				RuntimeData:   tc.runtimeData,
				ForwardedData: tc.forwardedData,
			}

			resp, err := promptWithInputs(tc.declared...).Execute(ctx)

			s.Nil(err)
			shown := map[string]string{}
			for _, input := range resp.Inputs {
				shown[input.Identifier] = input.DefaultValue
			}
			s.Equal(tc.wantShown, shown)
			s.Equal(tc.wantStored, ctx.UserInputs["department"])
		})
	}
}
