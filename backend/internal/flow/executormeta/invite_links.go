// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executormeta

import "github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

// InviteLinkTargets returns the handoff nodes and the InviteExecutor verify nodes a run reaches from the Generate
// Invite node from before any other InviteExecutor node: the steps that can use the link it generates. It follows
// the edges a run follows, not onResume or onResend.
func InviteLinkTargets(from string, nodes map[string]*providers.NodeDefinition) (handoffs, verifies []string) {
	visited := map[string]bool{from: true}
	pending := runEdges(nodes[from])
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		node, ok := nodes[id]
		if !ok || visited[id] {
			continue
		}
		visited[id] = true
		if node.Executor != nil {
			switch node.Executor.Name {
			case ExecutorNameHandoffExecutor:
				handoffs = append(handoffs, id)
				continue
			case ExecutorNameInviteExecutor:
				if node.Executor.Mode == ExecutorModeVerify {
					verifies = append(verifies, id)
				}
				continue
			}
		}
		pending = append(pending, runEdges(node)...)
	}
	return handoffs, verifies
}

// runEdges returns the nodes a run can go to from node.
func runEdges(node *providers.NodeDefinition) []string {
	if node == nil {
		return nil
	}
	next := []string{node.OnSuccess, node.OnFailure, node.OnIncomplete, node.Next}
	if node.Condition != nil {
		next = append(next, node.Condition.OnSkip)
	}
	for _, prompt := range node.Prompts {
		if prompt.Action != nil {
			next = append(next, prompt.Action.NextNode)
		}
	}
	return next
}
