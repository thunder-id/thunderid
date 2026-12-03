// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowexec

import (
	"context"
	"time"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// actsForCaller reports whether a flow of flowType acts with the authority of the caller who started it. The
// other flows act for whoever drives them, often an anonymous caller, so their nodes run with the server's
// authority. An unknown type acts for its caller.
func actsForCaller(flowType providers.FlowType) bool {
	switch flowType {
	case providers.FlowTypeAuthentication, providers.FlowTypeRegistration, providers.FlowTypeRecovery,
		providers.FlowTypeSignOut, providers.FlowTypeDeviceGrant, providers.FlowTypeSelf, providers.FlowTypeSystem:
		return false
	default:
		return true
	}
}

// recordsAuthority reports whether a flow of flowType records the caller who started it, to run its later steps
// with. An invitation flow does not: each step runs with the request's own context, the admin's token on the
// admin's steps and the server's authority on the invitee's, and its role step records the admin itself.
func recordsAuthority(flowType providers.FlowType) bool {
	return actsForCaller(flowType) && flowType != providers.FlowTypeInvitation
}

// ssoHandleTTL is how long an SSO handle issued now stays usable: as long as the session it names can
// last. It is zero without SSO sessions, where no handle is issued.
func ssoHandleTTL(ctx context.Context, sessions sessionLifetime) time.Duration {
	if sessions == nil {
		return 0
	}
	return sessions.AbsoluteTimeout(ctx)
}

// requestedMaxAgeKey carries the maximum authentication age a flow start asked for.
type requestedMaxAgeKey struct{}

// withRequestedMaxAge returns a context carrying the maximum authentication age a flow start asked for.
func withRequestedMaxAge(ctx context.Context, maxAge int64) context.Context {
	return context.WithValue(ctx, requestedMaxAgeKey{}, maxAge)
}

// requestedMaxAge returns the maximum authentication age a flow start asked for, if any.
func requestedMaxAge(ctx context.Context) (int64, bool) {
	maxAge, ok := ctx.Value(requestedMaxAgeKey{}).(int64)
	return maxAge, ok
}

// nodesReachedBySubmit returns the nodes a submit can run from startID, in breadth-first order: every node
// reachable from it without passing a prompt, an end, or a call into another flow, where the flow pauses or
// leaves this graph. Those nodes are included, and not followed.
func nodesReachedBySubmit(graph core.GraphInterface, startID string) []core.NodeInterface {
	reached := make([]core.NodeInterface, 0)
	seen := map[string]bool{}
	queue := []string{startID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		node, exists := graph.GetNode(id)
		if !exists || node == nil {
			continue
		}
		reached = append(reached, node)
		switch node.GetType() {
		case common.NodeTypePrompt, common.NodeTypeEnd, common.NodeTypeCall:
			continue
		}
		queue = append(queue, node.GetNextNodeList()...)
	}
	return reached
}
