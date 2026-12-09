// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executormeta

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

func inviteNode(id, mode, onSuccess string) providers.NodeDefinition {
	return providers.NodeDefinition{ID: id, Type: "TASK_EXECUTION", OnSuccess: onSuccess,
		Executor: &providers.ExecutorDefinition{Name: ExecutorNameInviteExecutor, Mode: mode}}
}

func taskNode(id, executor, onSuccess string) providers.NodeDefinition {
	return providers.NodeDefinition{ID: id, Type: "TASK_EXECUTION", OnSuccess: onSuccess,
		Executor: &providers.ExecutorDefinition{Name: executor}}
}

func handoffNode() providers.NodeDefinition {
	return providers.NodeDefinition{ID: "handoff", Type: "TASK_EXECUTION", OnResume: "accept", OnResend: "invite",
		Executor: &providers.ExecutorDefinition{Name: ExecutorNameHandoffExecutor}}
}

func indexOf(nodes ...providers.NodeDefinition) map[string]*providers.NodeDefinition {
	index := make(map[string]*providers.NodeDefinition, len(nodes))
	for i := range nodes {
		index[nodes[i].ID] = &nodes[i]
	}
	return index
}

func TestInviteLinkTargets(t *testing.T) {
	retry := providers.NodeDefinition{ID: "retry", Type: "PROMPT", Prompts: []providers.PromptDefinition{
		{Action: &providers.ActionDefinition{Ref: "a", NextNode: "invite"}}}}
	failToVerify := providers.NodeDefinition{ID: "failed", Type: "PROMPT", Prompts: []providers.PromptDefinition{
		{Action: &providers.ActionDefinition{Ref: "a", NextNode: "verify"}}}}
	skipToHandoff := taskNode("check", "exec", "verify")
	skipToHandoff.Condition = &providers.ConditionDefinition{OnSkip: "handoff"}
	withRetry := inviteNode("invite", ExecutorModeGenerate, "handoff")
	withRetry.OnFailure = "retry"
	withFailurePath := inviteNode("invite", ExecutorModeGenerate, "handoff")
	withFailurePath.OnFailure = "failed"

	for _, tc := range []struct {
		name     string
		nodes    map[string]*providers.NodeDefinition
		handoffs []string
		verifies []string
	}{
		{
			name: "a handoff after other steps",
			nodes: indexOf(inviteNode("invite", ExecutorModeGenerate, "send"),
				taskNode("send", ExecutorNameEmailExecutor, "handoff"), handoffNode(),
				inviteNode("accept", ExecutorModeAccept, "end")),
			handoffs: []string{"handoff"},
		},
		{
			name: "a verify step of the same run",
			nodes: indexOf(inviteNode("invite", ExecutorModeGenerate, "verify"),
				inviteNode("verify", ExecutorModeVerify, "handoff"), handoffNode()),
			verifies: []string{"verify"},
		},
		{
			name: "another invite step first",
			nodes: indexOf(inviteNode("invite", ExecutorModeGenerate, "otp"),
				taskNode("otp", "exec", "next"), inviteNode("next", ExecutorModeGenerate, "handoff"), handoffNode()),
		},
		{
			name: "a handoff and a verify step on different paths",
			nodes: indexOf(withFailurePath, failToVerify, inviteNode("verify", ExecutorModeVerify, "end"),
				handoffNode()),
			handoffs: []string{"handoff"},
			verifies: []string{"verify"},
		},
		{
			name: "a skipped step",
			nodes: indexOf(inviteNode("invite", ExecutorModeGenerate, "check"), skipToHandoff,
				inviteNode("verify", ExecutorModeVerify, "end"), handoffNode()),
			handoffs: []string{"handoff"},
			verifies: []string{"verify"},
		},
		{
			name:     "a path back to the invite step",
			nodes:    indexOf(withRetry, retry, handoffNode()),
			handoffs: []string{"handoff"},
		},
		{
			name: "no handoff and no verify step",
			nodes: indexOf(inviteNode("invite", ExecutorModeGenerate, "send"),
				taskNode("send", ExecutorNameEmailExecutor, "end")),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handoffs, verifies := InviteLinkTargets("invite", tc.nodes)

			assert.ElementsMatch(t, tc.handoffs, handoffs)
			assert.ElementsMatch(t, tc.verifies, verifies)
		})
	}
}
