// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package serverconfig

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	flowSection                         = "flow"
	selfAttributeVerificationFlowKey    = "selfAttributeVerificationFlow"
	selfAttributeVerificationFlowHandle = "default-self-attribute-verification-flow"
)

// flowTypeValue mirrors one flow type's entry in the flow section value.
type flowTypeValue struct {
	DefaultHandle string `json:"defaultHandle"`
	ExpirySeconds int64  `json:"expirySeconds"`
}

// FlowConfigAPITestSuite covers the selfFlow entry of the flow server-config section, which takes an
// expiry and refuses a negative expiry and a default handle, the selfAttributeVerificationFlow entry, whose
// handle must name a SELF flow, and the defaultReturnUrl entry, which must be an absolute URL.
type FlowConfigAPITestSuite struct {
	suite.Suite
	// original is the writable flow layer before the suite, restored before each test and at the end.
	original json.RawMessage
}

func TestFlowConfigAPITestSuite(t *testing.T) {
	suite.Run(t, new(FlowConfigAPITestSuite))
}

func (suite *FlowConfigAPITestSuite) SetupSuite() {
	original, err := testutils.GetWritableServerConfig(flowSection)
	suite.Require().NoError(err)
	suite.original = original
	t := suite.T()
	t.Cleanup(func() {
		if err := testutils.PutWritableServerConfig(flowSection, original); err != nil {
			t.Errorf("cleanup: failed to restore the flow section: %v", err)
		}
	})
}

// SetupTest starts each test from the layer the suite found.
func (suite *FlowConfigAPITestSuite) SetupTest() {
	suite.Require().NoError(testutils.PutWritableServerConfig(flowSection, suite.original))
}

func (suite *FlowConfigAPITestSuite) TestPutSelfFlowExpiryPersistsAndReadsBack() {
	status, body := suite.putSelfFlow(flowTypeValue{ExpirySeconds: 600})
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	suite.Equal(int64(600), suite.writableSelfFlow().ExpirySeconds)
}

// TestPutInvalidSelfFlowReturns400 writes a valid expiry first, so a refused write that stored its
// value would show in the layer.
func (suite *FlowConfigAPITestSuite) TestPutInvalidSelfFlowReturns400() {
	for name, value := range map[string]flowTypeValue{
		"negative expiry": {ExpirySeconds: -1},
		"default handle":  {DefaultHandle: "default-self-attribute-verification-flow", ExpirySeconds: 900},
	} {
		suite.Run(name, func() {
			status, body := suite.putSelfFlow(flowTypeValue{ExpirySeconds: 600})
			suite.Require().Equal(http.StatusOK, status, "precondition: a valid expiry is stored: %s", body)

			status, body = suite.putSelfFlow(value)

			suite.Equal(http.StatusBadRequest, status, "body: %s", body)
			suite.Equal("SCF-1003", suite.errorCode(body))
			suite.Equal(flowTypeValue{ExpirySeconds: 600}, suite.writableSelfFlow(),
				"a rejected value must not persist")
		})
	}
}

// TestPutSelfAttributeVerificationFlowPersistsAndReadsBack writes a SELF flow other than the shipped one, so the
// value read back can only come from this write.
func (suite *FlowConfigAPITestSuite) TestPutSelfAttributeVerificationFlowPersistsAndReadsBack() {
	const handle = "server-config-self-attribute-verification"
	flowID, err := testutils.CopyFlowWithSenders(selfAttributeVerificationFlowHandle, "SELF", handle, nil, nil)
	suite.Require().NoError(err)
	suite.T().Cleanup(func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			suite.T().Errorf("cleanup: failed to delete flow %s: %v", flowID, err)
		}
	})
	suite.T().Cleanup(func() {
		if err := testutils.PutWritableServerConfig(flowSection, suite.original); err != nil {
			suite.T().Errorf("cleanup: failed to restore the flow section: %v", err)
		}
	})

	value := flowTypeValue{DefaultHandle: handle}
	status, body := suite.putEntry(selfAttributeVerificationFlowKey, value)
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	suite.Equal(value, suite.writableEntry(selfAttributeVerificationFlowKey))
}

// TestPutInvalidSelfAttributeVerificationFlowReturns400 writes a valid handle first, so a refused write that
// stored its value would show in the layer.
func (suite *FlowConfigAPITestSuite) TestPutInvalidSelfAttributeVerificationFlowReturns400() {
	valid := flowTypeValue{DefaultHandle: selfAttributeVerificationFlowHandle}
	for name, value := range map[string]flowTypeValue{
		"unknown handle":  {DefaultHandle: "no-such-self-flow"},
		"not a SELF flow": {DefaultHandle: "default-admin-attribute-verification-flow"},
		"expiry":          {DefaultHandle: selfAttributeVerificationFlowHandle, ExpirySeconds: 600},
	} {
		suite.Run(name, func() {
			status, body := suite.putEntry(selfAttributeVerificationFlowKey, valid)
			suite.Require().Equal(http.StatusOK, status, "precondition: a valid handle is stored: %s", body)

			status, body = suite.putEntry(selfAttributeVerificationFlowKey, value)

			suite.Equal(http.StatusBadRequest, status, "body: %s", body)
			suite.Equal("SCF-1003", suite.errorCode(body))
			suite.Equal(valid, suite.writableEntry(selfAttributeVerificationFlowKey),
				"a rejected value must not persist")
		})
	}
}

func (suite *FlowConfigAPITestSuite) TestPutDefaultReturnURLPersistsAndReadsBack() {
	status, body := suite.putDefaultReturnURL("https://home.example.com")
	suite.Require().Equal(http.StatusOK, status, "body: %s", body)

	suite.Equal("https://home.example.com", suite.writableDefaultReturnURL())
}

// TestPutInvalidDefaultReturnURLReturns400 writes a valid URL first, so a refused write that changed the
// layer would show.
func (suite *FlowConfigAPITestSuite) TestPutInvalidDefaultReturnURLReturns400() {
	for _, value := range []string{"/signin", "home.example.com", "javascript://example.com/%0aalert(1)"} {
		suite.Run(value, func() {
			status, body := suite.putDefaultReturnURL("https://before.example.com")
			suite.Require().Equal(http.StatusOK, status, "precondition: a valid URL is stored: %s", body)

			status, body = suite.putDefaultReturnURL(value)

			suite.Equal(http.StatusBadRequest, status, "body: %s", body)
			suite.Equal("SCF-1003", suite.errorCode(body))
			suite.Equal("https://before.example.com", suite.writableDefaultReturnURL(),
				"a rejected value must not persist")
		})
	}
}

// --- helpers ---

// putDefaultReturnURL writes defaultReturnUrl over the suite's original layer, keeping its other keys.
func (suite *FlowConfigAPITestSuite) putDefaultReturnURL(value string) (int, []byte) {
	section := map[string]interface{}{}
	suite.Require().NoError(json.Unmarshal(suite.original, &section))
	section["defaultReturnUrl"] = value
	payload, err := json.Marshal(section)
	suite.Require().NoError(err)

	status, body, err := testutils.PutWritableServerConfigWithStatus(flowSection, payload)
	suite.Require().NoError(err)
	return status, body
}

// writableDefaultReturnURL reads defaultReturnUrl from the writable flow layer.
func (suite *FlowConfigAPITestSuite) writableDefaultReturnURL() string {
	layer, err := testutils.GetWritableServerConfig(flowSection)
	suite.Require().NoError(err)

	var section struct {
		DefaultReturnURL string `json:"defaultReturnUrl"`
	}
	suite.Require().NoError(json.Unmarshal(layer, &section), "layer: %s", layer)
	return section.DefaultReturnURL
}

// putSelfFlow writes value as selfFlow over the suite's original layer, keeping its other keys.
func (suite *FlowConfigAPITestSuite) putSelfFlow(value flowTypeValue) (int, []byte) {
	return suite.putEntry("selfFlow", value)
}

// writableSelfFlow reads selfFlow from the writable flow layer.
func (suite *FlowConfigAPITestSuite) writableSelfFlow() flowTypeValue {
	return suite.writableEntry("selfFlow")
}

// putEntry writes value as the key entry over the suite's original layer, keeping its other keys.
func (suite *FlowConfigAPITestSuite) putEntry(key string, value flowTypeValue) (int, []byte) {
	section := map[string]interface{}{}
	suite.Require().NoError(json.Unmarshal(suite.original, &section))
	section[key] = value
	payload, err := json.Marshal(section)
	suite.Require().NoError(err)

	status, body, err := testutils.PutWritableServerConfigWithStatus(flowSection, payload)
	suite.Require().NoError(err)
	return status, body
}

// writableEntry reads the key entry from the writable flow layer.
func (suite *FlowConfigAPITestSuite) writableEntry(key string) flowTypeValue {
	layer, err := testutils.GetWritableServerConfig(flowSection)
	suite.Require().NoError(err)

	var section map[string]json.RawMessage
	suite.Require().NoError(json.Unmarshal(layer, &section), "layer: %s", layer)
	var value flowTypeValue
	if entry, ok := section[key]; ok {
		suite.Require().NoError(json.Unmarshal(entry, &value), "entry: %s", entry)
	}
	return value
}

func (suite *FlowConfigAPITestSuite) errorCode(body []byte) string {
	var errResp apiErrorResponse
	suite.Require().NoError(json.Unmarshal(body, &errResp), "body: %s", body)
	return errResp.Code
}
