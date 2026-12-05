// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package mgt

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	// credSetterAgentFlowHandle is the shipped agent reset flow the suite saves copies of.
	credSetterAgentFlowHandle = "default-admin-agent-credential-reset-flow"
	// credSetterInvalidExecConfigCode is the flow save error for an executor's invalid properties.
	credSetterInvalidExecConfigCode = "FLM-1023"
)

// FlowCredentialSetterValidationTestSuite covers what saving a flow refuses in a credential setter node's
// subjectCategory: a value other than user or agent, and the property on a node that does not validate a reset.
type FlowCredentialSetterValidationTestSuite struct {
	flowSaveSuite
	shipped testutils.Flow
}

func TestFlowCredentialSetterValidationTestSuite(t *testing.T) {
	suite.Run(t, new(FlowCredentialSetterValidationTestSuite))
}

func (s *FlowCredentialSetterValidationTestSuite) SetupSuite() {
	ouID, err := testutils.DefaultOUID()
	s.Require().NoError(err, "Failed to resolve the default organization unit")
	s.ouID = ouID

	flowID, err := testutils.GetFlowIDByHandle(credSetterAgentFlowHandle, "ADMIN_INITIATED")
	s.Require().NoError(err, "Failed to find the shipped agent reset flow")
	s.shipped, err = testutils.GetFlow(flowID)
	s.Require().NoError(err, "Failed to read the shipped agent reset flow")
}

// agentFlowWith returns a copy of the shipped agent reset flow under handle, with subjectCategory set to value on
// nodeID.
func (s *FlowCredentialSetterValidationTestSuite) agentFlowWith(handle, nodeID string,
	value interface{}) testutils.Flow {
	s.T().Helper()
	raw, err := json.Marshal(s.shipped)
	s.Require().NoError(err, "Failed to copy the shipped flow")
	var flow testutils.Flow
	s.Require().NoError(json.Unmarshal(raw, &flow), "Failed to copy the shipped flow")
	s.Require().NoError(testutils.SetFlowNodeProperty(&flow, nodeID, "subjectCategory", value),
		"The shipped flow should carry %s", nodeID)
	flow.Name = "Credential Setter Validation " + handle
	flow.Handle = handle
	flow.OUID = ""
	return flow
}

func (s *FlowCredentialSetterValidationTestSuite) TestSubjectCategoryOtherThanUserOrAgentIsRefused() {
	for i, tc := range []struct {
		name  string
		value interface{}
	}{
		{"Application", "application"},
		{"WrongCase", "Agent"},
		{"Empty", ""},
		{"NotAString", 1},
	} {
		s.Run(tc.name, func() {
			status, body, _ := s.createFlow(s.agentFlowWith(fmt.Sprintf("cred-setter-category-%d", i),
				"validate_reset", tc.value))
			s.assertRefused(status, body, "validate_reset", "subjectCategory "+tc.name)
		})
	}
}

func (s *FlowCredentialSetterValidationTestSuite) TestSubjectCategoryOnANodeThatDoesNotValidateIsRefused() {
	status, body, _ := s.createFlow(s.agentFlowWith("cred-setter-category-invalidate", "invalidate_credential",
		"agent"))
	s.assertRefused(status, body, "invalidate_credential", "subjectCategory on the invalidate node")
}

func (s *FlowCredentialSetterValidationTestSuite) TestUserAndAgentAreAccepted() {
	for _, value := range []string{"user", "agent"} {
		s.Run(value, func() {
			status, body, flowID := s.createFlow(s.agentFlowWith("cred-setter-category-"+value, "validate_reset",
				value))
			s.Equal(http.StatusCreated, status, "subjectCategory %s should be accepted: %s", value, string(body))
			s.NotEmpty(flowID, "The saved flow should have an ID")
		})
	}
}

// assertRefused checks that status and body are the invalid executor configuration error for subjectCategory on
// nodeID.
func (s *FlowCredentialSetterValidationTestSuite) assertRefused(status int, body []byte, nodeID, context string) {
	s.T().Helper()
	s.Equal(http.StatusBadRequest, status, "%s should be refused at save: %s", context, string(body))
	var e struct {
		Code        string `json:"code"`
		Description struct {
			Params map[string]string `json:"params"`
		} `json:"description"`
	}
	s.Require().NoError(json.Unmarshal(body, &e), "%s: the error should decode: %s", context, string(body))
	s.Equal(credSetterInvalidExecConfigCode, e.Code, "%s should be an executor config error", context)
	s.Equal(nodeID, e.Description.Params["nodeID"], "%s: the error should name the node", context)
	s.Equal("subjectCategory", e.Description.Params["propertyKey"], "%s: the error should name the property",
		context)
}
