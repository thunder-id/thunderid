// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package extension

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	deviceProfilingInterceptorName = "DeviceProfilingInterceptor"
	riskCheckNodeID                = "risk_check"
	riskSessionIDParam             = "session_id"
	riskScriptURL                  = "https://profiling.vendor.example/profile.js?account_id=abc123"

	// deviceSessionIDInput is the hidden input a client sends its vendor-created session ID in.
	deviceSessionIDInput = "device_session_id"
	// riskSessionIDKey is the runtime-data key the interceptor stores the session ID under, scoped to the
	// prompt_credentials node it runs on.
	riskSessionIDKey = extensionNamespace + "prompt_credentials.deviceProfiling.sessionId"

	// errCodeDeviceSessionIDInvalid is returned for a malformed session ID sent by a client.
	errCodeDeviceSessionIDInvalid = "ICS-1004"
)

var (
	riskOU = testutils.OrganizationUnit{
		Handle:      "device-profiling-ou",
		Name:        "Device Profiling Test OU",
		Description: "OU for device profiling interceptor tests",
	}

	riskUserType = testutils.UserType{
		Handle:      "device_profiling_person",
		DisplayName: "Device Profiling Test Person",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{"type": "string"},
			"password": map[string]interface{}{"type": "string", "credential": true},
		},
	}

	riskUser = testutils.User{
		Type: "device_profiling_person",
		Attributes: json.RawMessage(`{
			"username": "deviceprofilinguser",
			"password": "DeviceProfiling123!"
		}`),
	}

	riskApp = testutils.Application{
		Name:                      "Device Profiling Test Application",
		Description:               "Application whose login flow profiles the device and checks the risk",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "device_profiling_client",
		ClientSecret:              "device_profiling_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"device_profiling_person"},
	}
)

// riskSignalInstruction is the decoded riskSignal entry of a flow response.
type riskSignalInstruction struct {
	URL       string `json:"url"`
	TimeoutMS int64  `json:"timeoutMs"`
}

// DeviceProfilingTestSuite covers a sign-in flow whose credentials prompt runs the device profiling interceptor,
// and whose extension step sends the session ID to a risk service.
type DeviceProfilingTestSuite struct {
	suite.Suite
	service             *mockService
	fixtures            *identityFixtures
	profilingConnection string
	riskConnection      string
}

func TestDeviceProfilingTestSuite(t *testing.T) {
	suite.Run(t, new(DeviceProfilingTestSuite))
}

func (ts *DeviceProfilingTestSuite) SetupSuite() {
	ts.service = newMockService(seedValues{})
	ts.fixtures = createIdentityFixtures(&ts.Suite, riskOU, riskUserType, riskUser)

	var err error
	ts.profilingConnection, err = testutils.CreateHTTPConnection(testutils.HTTPConnection{
		Name: "device-profiling-script", OUID: ts.fixtures.ouID, URL: riskScriptURL, TimeoutMS: 3000,
	})
	ts.Require().NoError(err, "Failed to create the profiling connection")
	ts.riskConnection, err = testutils.CreateHTTPConnection(testutils.HTTPConnection{
		Name: "device-profiling-risk-service", OUID: ts.fixtures.ouID, URL: ts.service.connectionURL(),
		TimeoutMS: 5000,
	})
	ts.Require().NoError(err, "Failed to create the risk service connection")

	flowID, err := testutils.CreateFlow(ts.flow("Device Profiling Server Flow", "device_profiling_server_flow",
		ts.serverProperties(ts.profilingConnection)))
	ts.Require().NoError(err, "Failed to create the device profiling flow")
	ts.fixtures.createApplication(&ts.Suite, riskApp, flowID)
}

func (ts *DeviceProfilingTestSuite) TearDownSuite() {
	ts.fixtures.deleteApplication(&ts.Suite)
	if ts.fixtures.authFlowID != "" {
		if err := testutils.DeleteFlow(ts.fixtures.authFlowID); err != nil {
			ts.T().Logf("Failed to delete test flow %s during teardown: %v", ts.fixtures.authFlowID, err)
		}
	}
	for _, connectionID := range []string{ts.profilingConnection, ts.riskConnection} {
		if connectionID == "" {
			continue
		}
		if err := testutils.DeleteHTTPConnection(connectionID); err != nil {
			ts.T().Logf("Failed to delete HTTP connection %s during teardown: %v", connectionID, err)
		}
	}
	ts.fixtures.deleteIdentities(&ts.Suite)
	if ts.service != nil {
		ts.service.close()
	}
}

func (ts *DeviceProfilingTestSuite) SetupTest() {
	ts.service.reset()
}

// serverProperties are the properties of a server source interceptor using the given connection.
func (ts *DeviceProfilingTestSuite) serverProperties(connectionID string) map[string]interface{} {
	return map[string]interface{}{
		"sessionIdSource": "server",
		"sessionIdParam":  riskSessionIDParam,
		"connectionId":    connectionID,
	}
}

// flow is a sign-in flow whose credentials prompt runs the device profiling interceptor with the given
// properties:
//
//	start -> prompt_credentials -> credentials_auth -> risk_check -> auth_assert -> end
//
// risk_check forwards a REVIEW to a code prompt that leads to the assertion.
func (ts *DeviceProfilingTestSuite) flow(name, handle string, profiling map[string]interface{}) testutils.Flow {
	return testutils.Flow{
		Name:     name,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Interceptors: []map[string]interface{}{{
			"name":       deviceProfilingInterceptorName,
			"mode":       "PRE_NODE",
			"scope":      "SELECTED",
			"applyTo":    []string{"prompt_credentials"},
			"properties": profiling,
		}},
		Nodes: []map[string]interface{}{
			startNode("prompt_credentials"),
			promptCredentialsNode("credentials_auth"),
			credentialsAuthNode(riskCheckNodeID),
			extensionNode(riskCheckNodeID, map[string]interface{}{
				"connectionId":    ts.riskConnection,
				"runtimeDataKeys": []interface{}{riskSessionIDKey, "userID"},
			}, map[string]string{"onSuccess": "auth_assert", "onIncomplete": "prompt_mfa"}),
			codePromptNode("prompt_mfa", "auth_assert"),
			authAssertNode(),
			endNode(),
		},
	}
}

// instruction decodes the riskSignal entry of a step.
func (ts *DeviceProfilingTestSuite) instruction(step *common.FlowStep) riskSignalInstruction {
	ts.T().Helper()
	raw, ok := step.Data.AdditionalData["riskSignal"]
	ts.Require().True(ok, "The step should carry the riskSignal entry")
	var instruction riskSignalInstruction
	ts.Require().NoError(json.Unmarshal([]byte(raw), &instruction), "The riskSignal entry should be JSON")
	return instruction
}

// sessionID returns the session ID the riskSignal script URL of a step carries.
func (ts *DeviceProfilingTestSuite) sessionID(step *common.FlowStep) string {
	ts.T().Helper()
	scriptURL, err := url.Parse(ts.instruction(step).URL)
	ts.Require().NoError(err, "The riskSignal URL should be a valid URL")
	return scriptURL.Query().Get(riskSessionIDParam)
}

// clientSourceFlow binds the application to a flow whose interceptor takes the session ID from the client.
func (ts *DeviceProfilingTestSuite) clientSourceFlow() {
	flowID := createTestFlow(&ts.Suite, ts.flow("Device Profiling Client Flow", "device_profiling_client_flow",
		map[string]interface{}{"sessionIdSource": "client"}))
	ts.fixtures.bindFlow(&ts.Suite, flowID)
}

// submitCredentialsWith posts the fixture user's credentials with extra inputs.
func (ts *DeviceProfilingTestSuite) submitCredentialsWith(step *common.FlowStep,
	extra map[string]string) (*common.FlowStep, string) {
	ts.T().Helper()
	inputs := map[string]string{"username": ts.fixtures.username, "password": ts.fixtures.password}
	for key, value := range extra {
		inputs[key] = value
	}
	return submit(&ts.Suite, step, inputs, credentialsAction)
}

func (ts *DeviceProfilingTestSuite) TestServerSourceSendsScriptAndSessionIDToTheRiskService() {
	step := ts.fixtures.startLogin(&ts.Suite)
	sessionID := ts.sessionID(step)
	ts.Regexp(`^[0-9a-f]{32}$`, sessionID, "The session ID should be generated by the server")
	ts.Equal(riskScriptURL+"&"+riskSessionIDParam+"="+sessionID, ts.instruction(step).URL,
		"The script URL should be the connection's URL with the session ID added")
	ts.Equal(int64(3000), ts.instruction(step).TimeoutMS, "The timeout should be the connection's timeout")

	result, raw := ts.fixtures.submitCredentials(&ts.Suite, step)

	ts.fixtures.assertSignedIn(&ts.Suite, result, raw)
	calls := ts.service.callsFrom(riskCheckNodeID)
	ts.Require().Len(calls, 1, "The risk check should call the risk service once")
	ts.Regexp(`^[0-9a-f]{32}$`, calls[0].Body.RuntimeData[riskSessionIDKey],
		"The risk service should receive a session ID generated by the server")
	ts.Equal(ts.fixtures.userID, calls[0].Body.RuntimeData["userID"])
}

func (ts *DeviceProfilingTestSuite) TestServerSourceSendsANewSessionIDWithEveryScreen() {
	first := ts.fixtures.startLogin(&ts.Suite)
	issued := ts.sessionID(first)

	retry, raw := submit(&ts.Suite, first,
		map[string]string{"username": ts.fixtures.username, "password": "WrongPassword1!"}, credentialsAction)

	ts.Require().True(common.ValidateRequiredInputs(retry.Data.Inputs, []string{"username", "password"}),
		"A wrong password should show the credentials prompt again: %s", raw)
	ts.Regexp(`^[0-9a-f]{32}$`, ts.sessionID(retry))
	ts.NotEqual(issued, ts.sessionID(retry), "The shown-again prompt should carry a new session ID")

	result, raw := ts.fixtures.submitCredentials(&ts.Suite, retry)

	ts.fixtures.assertSignedIn(&ts.Suite, result, raw)
	calls := ts.service.callsFrom(riskCheckNodeID)
	ts.Require().Len(calls, 1)
	ts.Regexp(`^[0-9a-f]{32}$`, calls[0].Body.RuntimeData[riskSessionIDKey])
}

func (ts *DeviceProfilingTestSuite) TestServerSourceIgnoresASessionIDFromTheClient() {
	step := ts.fixtures.startLogin(&ts.Suite)

	result, raw := ts.submitCredentialsWith(step, map[string]string{deviceSessionIDInput: "client-chosen-id"})

	ts.fixtures.assertSignedIn(&ts.Suite, result, raw)
	calls := ts.service.callsFrom(riskCheckNodeID)
	ts.Require().Len(calls, 1)
	ts.Regexp(`^[0-9a-f]{32}$`, calls[0].Body.RuntimeData[riskSessionIDKey],
		"The risk service should receive the server's session ID, not one the client sent")
}

func (ts *DeviceProfilingTestSuite) TestReviewDecisionForwardsToTheStepUpPrompt() {
	ts.service.answer(riskCheckNodeID, okAnswer(`{"actionStatus":"INCOMPLETE","decision":"REVIEW"}`))

	result, raw := ts.fixtures.submitCredentials(&ts.Suite, ts.fixtures.startLogin(&ts.Suite))

	ts.Require().Nil(result.Error, "A REVIEW should not end the flow: %s", raw)
	ts.Equal("INCOMPLETE", result.FlowStatus)
	ts.True(common.ValidateRequiredInputs(result.Data.Inputs, []string{codeInput}),
		"A REVIEW should lead to the step-up prompt: %s", raw)
	ts.Empty(result.Assertion)
}

func (ts *DeviceProfilingTestSuite) TestClientSourceTakesTheSessionIDWithTheCredentials() {
	ts.clientSourceFlow()
	step := ts.fixtures.startLogin(&ts.Suite)
	ts.NotContains(step.Data.AdditionalData, "riskSignal", "The client source should send no script")

	result, raw := ts.submitCredentialsWith(step, map[string]string{deviceSessionIDInput: "sdk-session-01"})

	ts.fixtures.assertSignedIn(&ts.Suite, result, raw)
	calls := ts.service.callsFrom(riskCheckNodeID)
	ts.Require().Len(calls, 1)
	ts.Equal("sdk-session-01", calls[0].Body.RuntimeData[riskSessionIDKey],
		"The risk service should receive the session ID the client sent")
}

func (ts *DeviceProfilingTestSuite) TestClientSourceRefusesAMalformedSessionID() {
	ts.clientSourceFlow()
	step := ts.fixtures.startLogin(&ts.Suite)

	result, raw := ts.submitCredentialsWith(step, map[string]string{deviceSessionIDInput: "not a valid id"})

	ts.Require().NotNil(result.Error, "A malformed session ID should fail the flow: %s", raw)
	ts.Equal(errCodeDeviceSessionIDInvalid, result.Error.Code)
	ts.Empty(ts.service.callsFrom(riskCheckNodeID), "The risk service should not be called")
}

func (ts *DeviceProfilingTestSuite) TestFlowWithAProfilingConnectionThatIsNotPublicIsRefused() {
	connectionID, err := testutils.CreateHTTPConnection(testutils.HTTPConnection{
		Name: "device-profiling-with-headers", OUID: ts.fixtures.ouID, URL: riskScriptURL,
		Headers: []testutils.HTTPConnectionHeader{{Name: "X-Tenant", Value: "acme"}},
	})
	ts.Require().NoError(err, "Failed to create the HTTP connection")
	ts.T().Cleanup(func() {
		if err := testutils.DeleteHTTPConnection(connectionID); err != nil {
			ts.T().Logf("Failed to delete HTTP connection %s: %v", connectionID, err)
		}
	})

	_, err = testutils.CreateFlow(ts.flow("Device Profiling Private Flow", "device_profiling_private_flow",
		ts.serverProperties(connectionID)))

	ts.Require().Error(err, "A flow whose profiling connection sends headers should not save")
	ts.Contains(err.Error(), "expected status 201, got 400")
}

func (ts *DeviceProfilingTestSuite) TestProfilingConnectionInUseCannotBeDeleted() {
	ts.Error(testutils.DeleteHTTPConnection(ts.profilingConnection),
		"A connection a device profiling interceptor uses should not be deletable")
}
