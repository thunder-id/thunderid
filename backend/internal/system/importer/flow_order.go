// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"slices"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// flowTypesCheckedAgainstCalls are the flow types whose creation fails when a flow they call is not stored yet,
// so they are imported after the flows they call. Add a type here to order it the same way.
var flowTypesCheckedAgainstCalls = []providers.FlowType{
	providers.FlowTypeDeviceGrant,
}

// flowHead is the part of a flow document that identifies the flow and says what kind it is.
type flowHead struct {
	ID       string `yaml:"id"`
	FlowType string `yaml:"flowType"`
}

// checkedAgainstCalls reports whether flows of the given type need the flows they call stored first.
func checkedAgainstCalls(flowType string) bool {
	return slices.Contains(flowTypesCheckedAgainstCalls, providers.FlowType(flowType))
}

// headOf returns the id and type of a flow document, or an empty head if it cannot be read.
func headOf(doc parsedDocument) flowHead {
	var head flowHead
	if doc.Node == nil || doc.Node.Decode(&head) != nil {
		return flowHead{}
	}
	return head
}

// callsOf returns the distinct flow ids referenced by the CALL nodes of a flow document.
func callsOf(doc parsedDocument) []string {
	var parts struct {
		Nodes []struct {
			Type string `yaml:"type"`
			Flow *struct {
				Ref string `yaml:"ref"`
			} `yaml:"flow"`
		} `yaml:"nodes"`
	}
	if doc.Node == nil || doc.Node.Decode(&parts) != nil {
		return nil
	}

	var calls []string
	for _, node := range parts.Nodes {
		if node.Type != string(common.NodeTypeCall) || node.Flow == nil || node.Flow.Ref == "" {
			continue
		}
		if !slices.Contains(calls, node.Flow.Ref) {
			calls = append(calls, node.Flow.Ref)
		}
	}
	return calls
}

// orderFlowsByCalls reorders the flow documents of ordered, which is sorted by resource type. Flows that act for their
// caller come first, so a flow that may not call them is refused whatever order the request lists them in. Each checked
// flow comes after the flows it calls in the same request. The input is not changed.
func orderFlowsByCalls(ordered []parsedDocument) []parsedDocument {
	first, end := -1, -1
	for i, doc := range ordered {
		if doc.ResourceType != resourceTypeFlow {
			continue
		}
		if first < 0 {
			first = i
		}
		end = i + 1
	}
	if end-first < 2 {
		return ordered
	}

	flows := placeCallerActingFlowsFirst(ordered[first:end])
	if reordered := placeFlowsAfterTheirCalls(flows); reordered != nil {
		flows = reordered
	}

	result := make([]parsedDocument, 0, len(ordered))
	result = append(result, ordered[:first]...)
	result = append(result, flows...)
	result = append(result, ordered[end:]...)
	return result
}

// placeCallerActingFlowsFirst returns flows with those that act for their caller ahead of the others, each group in
// arrival order.
func placeCallerActingFlowsFirst(flows []parsedDocument) []parsedDocument {
	callerActing := make([]parsedDocument, 0, len(flows))
	var others []parsedDocument
	for _, doc := range flows {
		if common.ActsForCaller(providers.FlowType(headOf(doc).FlowType)) {
			callerActing = append(callerActing, doc)
		} else {
			others = append(others, doc)
		}
	}
	return append(callerActing, others...)
}

// placeFlowsAfterTheirCalls places flows in arrival order, holding back each checked flow until every flow it
// calls in this request is placed. It returns nil when nothing was held back.
func placeFlowsAfterTheirCalls(flows []parsedDocument) []parsedDocument {
	heads := make([]flowHead, len(flows))
	positions := make(map[string][]int, len(flows))
	anyChecked := false
	for i, doc := range flows {
		head := headOf(doc)
		heads[i] = head
		if head.ID != "" {
			positions[head.ID] = append(positions[head.ID], i)
		}
		anyChecked = anyChecked || checkedAgainstCalls(head.FlowType)
	}
	if !anyChecked {
		return nil
	}

	// waitingFor[i] counts the callees of flow i not placed yet. waiters[j] lists the checked flows that call flow j.
	waitingFor := make([]int, len(flows))
	waiters := map[int][]int{}
	for i, head := range heads {
		if !checkedAgainstCalls(head.FlowType) {
			continue
		}
		for _, call := range callsOf(flows[i]) {
			for _, j := range positions[call] {
				if j != i {
					waitingFor[i]++
					waiters[j] = append(waiters[j], i)
				}
			}
		}
	}

	result := make([]parsedDocument, 0, len(flows))
	placed := make([]bool, len(flows))
	held := make([]bool, len(flows))
	var place func(i int)
	place = func(i int) {
		placed[i] = true
		result = append(result, flows[i])
		for _, w := range waiters[i] {
			waitingFor[w]--
			if waitingFor[w] == 0 && held[w] {
				place(w)
			}
		}
	}

	anyHeld := false
	for i := range flows {
		if waitingFor[i] == 0 {
			place(i)
			continue
		}
		held[i] = true
		anyHeld = true
	}
	if !anyHeld {
		return nil
	}
	// Checked flows that call each other are never released, so they keep their arrival order at the end.
	for i := range flows {
		if !placed[i] {
			result = append(result, flows[i])
		}
	}
	return result
}
