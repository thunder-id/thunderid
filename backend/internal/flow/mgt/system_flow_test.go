// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmgt

import (
	"context"
	"encoding/json"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/flow/interceptormock"
)

const (
	testSystemFlowHandle = "system-inbound-client-delete-pre"
	testSystemFlowJSON   = `{"id": "019a1f40-6a1c-7000-8000-5e5713d0aaaa", "handle": "system-test", ` +
		`"name": "Test", "flowType": "SYSTEM", "nodes": []}`
)

type SystemFlowTestSuite struct {
	suite.Suite
	validator *FlowValidatorInterfaceMock
}

func TestSystemFlowTestSuite(t *testing.T) {
	suite.Run(t, new(SystemFlowTestSuite))
}

func (s *SystemFlowTestSuite) SetupTest() {
	s.validator = NewFlowValidatorInterfaceMock(s.T())
}

// systemFlowBuild is a set of system flow files, each file's content keyed by its name.
func systemFlowBuild(files map[string]string) fstest.MapFS {
	build := fstest.MapFS{}
	for name, content := range files {
		build["system/"+name] = &fstest.MapFile{Data: []byte(content)}
	}
	return build
}

// The built-in system flows pass the validator a server runs them under, with the executors the
// static catalog describes.
func (s *SystemFlowTestSuite) TestBuiltInSystemFlowsAreValid() {
	registry, err := executormeta.NewRegistry(nil)
	s.Require().NoError(err)
	graphs := newGraphBuilderInterfaceMock(s.T())
	graphs.EXPECT().ValidateGraph(mock.Anything, mock.Anything).Return(nil)
	validator := newFlowValidator(
		registry, interceptormock.NewInterceptorRegistryInterfaceMock(s.T()), graphs, nil, nil, nil, nil)

	flows, err := loadSystemFlows(context.Background(), systemFlowFiles, validator)

	s.Require().NoError(err)
	// Each pre flow plans what the change revokes and revokes it, and the shared post flow moves the cutoff past
	// the write. An entity's and an inbound client's deletion and a credential update also end or detach the
	// sessions the plan names, and a credential update's post flow ends the sessions started during the write.
	expected := map[string][]string{
		"system-entity-delete-pre": {
			"PreRevocationExecutor:identity_deletion", "CriteriaRevocationExecutor:revoke",
			"SessionRevocationExecutor:",
		},
		"system-inbound-client-delete-pre": {
			"PreRevocationExecutor:client_removal", "CriteriaRevocationExecutor:revoke",
			"SessionRevocationExecutor:",
		},
		"system-entity-secret-rotate-pre": {
			"PreRevocationExecutor:client_secret_rotation", "CriteriaRevocationExecutor:revoke",
		},
		"system-entity-credential-update-pre": {
			"PreRevocationExecutor:credential_update", "CriteriaRevocationExecutor:revoke",
			"SessionRevocationExecutor:",
		},
		"system-entity-credential-update-post": {
			"CriteriaRevocationExecutor:advance_cutoff", "SessionRevocationExecutor:",
		},
		"system-role-delete-pre": {"AccessChangeValidator:role_deletion", "CriteriaRevocationExecutor:revoke"},
		"system-role-assignment-removal-pre": {
			"AccessChangeValidator:role_assignment_removal", "CriteriaRevocationExecutor:revoke",
		},
		"system-role-permission-removal-pre": {
			"AccessChangeValidator:role_permission_removal", "CriteriaRevocationExecutor:revoke",
		},
		"system-group-delete-pre": {"AccessChangeValidator:group_deletion", "CriteriaRevocationExecutor:revoke"},
		"system-group-membership-removal-pre": {
			"AccessChangeValidator:group_membership_removal", "CriteriaRevocationExecutor:revoke",
		},
		"system-action-delete-pre": {"AccessChangeValidator:action_deletion", "CriteriaRevocationExecutor:revoke"},
		"system-entity-unshare-pre": {
			"PreRevocationExecutor:entity_unshare", "CriteriaRevocationExecutor:revoke",
		},
		"system-role-unshare-pre": {"AccessChangeValidator:role_unshare", "CriteriaRevocationExecutor:revoke"},
		"system-resource-server-unshare-pre": {
			"AccessChangeValidator:resource_server_unshare", "CriteriaRevocationExecutor:revoke",
		},
		"system-mandated-role-removal-pre": {
			"AccessChangeValidator:mandated_role_removal", "CriteriaRevocationExecutor:revoke",
		},
		"system-revocation-post": {"CriteriaRevocationExecutor:advance_cutoff"},
	}
	s.Len(flows, len(expected))
	for handle, steps := range expected {
		s.Require().Contains(flows, handle)
		s.Equal(steps, systemFlowSteps(s.T(), flows[handle]), handle)
	}
}

// systemFlowSteps lists a flow's executors as name:mode, in the order the flow runs them from START.
func systemFlowSteps(t *testing.T, data json.RawMessage) []string {
	var flowDef FlowDefinition
	require.NoError(t, json.Unmarshal(data, &flowDef))
	nodes := make(map[string]providers.NodeDefinition, len(flowDef.Nodes))
	next := ""
	for _, node := range flowDef.Nodes {
		nodes[node.ID] = node
		if node.Type == "START" {
			next = node.OnSuccess
		}
	}
	var steps []string
	for node, ok := nodes[next]; ok && node.Type != "END"; node, ok = nodes[node.OnSuccess] {
		require.NotNil(t, node.Executor, node.ID)
		steps = append(steps, node.Executor.Name+":"+node.Executor.Mode)
		require.Less(t, len(steps), len(flowDef.Nodes), "the flow loops")
	}
	return steps
}

// Each system flow is validated as one, and is kept by its handle.
func (s *SystemFlowTestSuite) TestLoadValidatesEachFlow() {
	s.validator.EXPECT().ValidateSystemFlowDefinition(mock.Anything, mock.MatchedBy(func(def *FlowDefinition) bool {
		return def.Handle == "system-test" && def.FlowType == providers.FlowTypeSystem
	})).Return(nil).Once()

	flows, err := loadSystemFlows(context.Background(),
		systemFlowBuild(map[string]string{"test.json": testSystemFlowJSON}), s.validator)

	s.Require().NoError(err)
	s.Contains(flows, "system-test")
}

// A fault in a system flow is a fault in the build, so loading fails and startup with it.
func (s *SystemFlowTestSuite) TestLoadFailsOnAFaultyFlow() {
	invalid := tidcommon.ServiceError{Code: "FMS-1000", ErrorDescription: tidcommon.I18nMessage{DefaultValue: "bad"}}
	for name, tc := range map[string]struct {
		files map[string]string
		valid bool
	}{
		"not JSON":        {map[string]string{"a.json": "resource_type: flow"}, true},
		"no id":           {map[string]string{"a.json": `{"handle": "system-test", "flowType": "SYSTEM"}`}, true},
		"invalid":         {map[string]string{"a.json": testSystemFlowJSON}, false},
		"a reused handle": {map[string]string{"a.json": testSystemFlowJSON, "b.json": testSystemFlowJSON}, true},
		"a reused id": {map[string]string{"a.json": testSystemFlowJSON, "b.json": `{"id": ` +
			`"019a1f40-6a1c-7000-8000-5e5713d0aaaa", "handle": "system-other", "flowType": "SYSTEM"}`}, true},
	} {
		s.Run(name, func() {
			validator := NewFlowValidatorInterfaceMock(s.T())
			if tc.valid {
				validator.EXPECT().ValidateSystemFlowDefinition(mock.Anything, mock.Anything).Return(nil).Maybe()
			} else {
				validator.EXPECT().ValidateSystemFlowDefinition(mock.Anything, mock.Anything).Return(&invalid)
			}

			_, err := loadSystemFlows(context.Background(), systemFlowBuild(tc.files), validator)

			s.Error(err)
		})
	}
}

// A system flow is given by its handle, as a fresh copy each time; any other handle is not found.
func (s *SystemFlowTestSuite) TestGetSystemFlow() {
	s.validator.EXPECT().ValidateSystemFlowDefinition(mock.Anything, mock.Anything).Return(nil)
	flows, err := loadSystemFlows(context.Background(), systemFlowFiles, s.validator)
	s.Require().NoError(err)
	service := &flowMgtService{systemFlows: flows, bus: discardingBus{}}

	flow, svcErr := service.GetSystemFlow(context.Background(), testSystemFlowHandle)
	s.Require().Nil(svcErr)
	s.Equal(providers.FlowTypeSystem, flow.FlowType)
	flow.Nodes = nil

	again, svcErr := service.GetSystemFlow(context.Background(), testSystemFlowHandle)
	s.Require().Nil(svcErr)
	s.NotEmpty(again.Nodes, "a caller's change reached the next caller")

	_, svcErr = service.GetSystemFlow(context.Background(), "basic-login")
	s.Equal(&ErrorFlowNotFound, svcErr)
}
