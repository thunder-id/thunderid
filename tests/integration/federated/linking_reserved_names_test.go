// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package federated

import (
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// Names that carry flow control state.
//
// Executors keep the state they act on in the flow's runtime data, next to values configuration and
// claims can write. A user type attribute or an HTTP response mapping that names one of those entries
// would let configuration overwrite it, so both are refused when saved.

var reservedRuntimeNames = []string{
	"externalIdentity", "linkingCheckpoint", "linkingVerificationRequested", "linkingCandidateUserIds",
}

// A user type with an attribute named after flow state is refused.
func (s *FederatedMappingSuite) TestUserTypeAttributeNamedAfterFlowStateIsRefused() {
	for _, name := range reservedRuntimeNames {
		_, err := testutils.CreateUserType(testutils.UserType{
			Handle:      "reserved-attr-" + s.nextSubject(),
			DisplayName: "Reserved " + name,
			OUID:        s.ouID,
			Schema: map[string]interface{}{
				"email": map[string]interface{}{"type": "string"},
				name:    map[string]interface{}{"type": "string"},
			},
		})
		s.Require().Error(err, "a user type with the attribute %s should be refused", name)
		s.Contains(err.Error(), "got 400", "the refusal for %s should be a client error", name)
		s.Contains(err.Error(), "reserved")
	}
}

// A flow whose HTTP request node maps a response onto flow state is refused.
func (s *FederatedMappingSuite) TestResponseMappingToFlowStateIsRefused() {
	for _, name := range reservedRuntimeNames {
		flow := testutils.Flow{
			Name:     "Reserved Mapping " + name,
			FlowType: "AUTHENTICATION",
			Handle:   "auth_flow_reserved_mapping_" + s.nextSubject(),
			Nodes: []map[string]interface{}{
				{"id": "start", "type": "START", "onSuccess": "call"},
				{
					"id":   "call",
					"type": "TASK_EXECUTION",
					"properties": map[string]interface{}{
						"url":             "https://localhost/hook",
						"responseMapping": map[string]interface{}{name: "response.data.value"},
					},
					"executor":  map[string]interface{}{"name": "HTTPRequestExecutor"},
					"onSuccess": "auth_assert",
				},
				{
					"id":        "auth_assert",
					"type":      "TASK_EXECUTION",
					"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
					"onSuccess": "end",
				},
				{"id": "end", "type": "END"},
			},
		}
		_, err := testutils.CreateFlow(flow)
		s.Require().Error(err, "a flow mapping a response onto %s should be refused", name)
		s.Contains(err.Error(), "got 400", "the refusal for %s should be a client error", name)
		s.Contains(err.Error(), name)
	}
}

// A flow with an input named after flow state is refused, on a task and on a prompt.
func (s *FederatedMappingSuite) TestFlowInputNamedAfterFlowStateIsRefused() {
	for _, name := range reservedRuntimeNames {
		input := []map[string]interface{}{
			{"ref": "input_reserved", "identifier": name, "type": "TEXT_INPUT", "required": true},
		}
		email := []map[string]interface{}{
			{"ref": "input_email", "identifier": "email", "type": "EMAIL_INPUT", "required": true},
		}
		for location, inputs := range map[string][2][]map[string]interface{}{
			"task": {input, email}, "prompt": {email, input},
		} {
			_, err := testutils.CreateFlow(testutils.Flow{
				Name:     "Reserved Input " + name,
				FlowType: "AUTHENTICATION",
				Handle:   "auth_flow_reserved_input_" + s.nextSubject(),
				Nodes: []map[string]interface{}{
					{"id": "start", "type": "START", "onSuccess": "prompt"},
					{
						"id":   "prompt",
						"type": "PROMPT",
						"prompts": []map[string]interface{}{{
							"inputs": inputs[1],
							"action": map[string]interface{}{"ref": "action", "nextNode": "identify"},
						}},
					},
					{
						"id":           "identify",
						"type":         "TASK_EXECUTION",
						"executor":     map[string]interface{}{"name": "IdentifyingExecutor", "inputs": inputs[0]},
						"onSuccess":    "auth_assert",
						"onIncomplete": "prompt",
					},
					{
						"id":        "auth_assert",
						"type":      "TASK_EXECUTION",
						"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
						"onSuccess": "end",
					},
					{"id": "end", "type": "END"},
				},
			})
			s.Require().Error(err, "a %s input named %s should be refused", location, name)
			s.Contains(err.Error(), "got 400", "the refusal for %s should be a client error", name)
			s.Contains(err.Error(), "reserved name")
		}
	}
}
