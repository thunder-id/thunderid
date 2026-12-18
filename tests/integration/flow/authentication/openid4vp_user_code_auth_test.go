// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	openID4VPUserCodeDefinitionHandle = "openid4vp_user_code_flow_presentation"

	// errInvalidResponseCode is the error code of a rejected response_code exchange.
	errInvalidResponseCode = "EUDI-1005"
)

var openID4VPUserCodeUserType = testutils.UserType{
	Name:   "openid4vp_user_code_test_user",
	Schema: openID4VPAuthUserType.Schema,
}

var openID4VPUserCodeOU = testutils.OrganizationUnit{
	Handle:      "openid4vp-user-code-test-ou",
	Name:        "OpenID4VP User Code Test OU",
	Description: "Organization unit for OpenID4VP user code confirmation flow tests",
}

// OpenID4VPUserCodeAuthFlowTestSuite runs authentication flows whose OpenID4VP node requires the
// response_code exchange: on the starting device it completes, and from another device the user
// confirms the user code shown on the wallet device.
type OpenID4VPUserCodeAuthFlowTestSuite struct {
	suite.Suite
	fixture openID4VPFlowFixture
	appID   string
}

func TestOpenID4VPUserCodeAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPUserCodeAuthFlowTestSuite))
}

func (ts *OpenID4VPUserCodeAuthFlowTestSuite) SetupSuite() {
	ts.fixture.setUp(&ts.Suite, openID4VPUserCodeOU, openID4VPUserCodeUserType, openID4VPUserCodeDefinitionHandle)
	ts.appID = ts.fixture.createApp(&ts.Suite,
		openID4VPAuthFlow("auth_flow_openid4vp_user_code_test", openID4VPUserCodeDefinitionHandle, true),
		"openid4vp_user_code_test_client", openID4VPUserCodeUserType.Name)
}

func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TearDownSuite() {
	ts.fixture.tearDown(&ts.Suite)
}

// verifiedRequest is a flow whose wallet presentation verified and that waits for the response_code exchange.
type verifiedRequest struct {
	step         *common.FlowStep
	state        string
	responseCode string
	binding      string
}

// presentAndGetResponseCode starts the flow, lets the wallet fetch the request object with method and
// present the holder's credential, and returns the waiting flow with the response_code from the
// result redirect and the binding the starting browser holds.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) presentAndGetResponseCode(method requestObjectMethod) verifiedRequest {
	step, err := common.InitiateAuthenticationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err, "initiate OpenID4VP flow")
	assertWaiting(&ts.Suite, step, "PENDING")
	binding := step.Data.AdditionalData[dataOpenID4VPBinding]
	ts.Require().NotEmpty(binding, "binding missing for the starting device")

	state := vpState(&ts.Suite, step)
	req := walletFetchRequest(&ts.Suite, state, method, nil)
	res := walletPresent(&ts.Suite, state, req, holderOptions(openID4VPAuthHolderSub))
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))

	var body map[string]string
	ts.Require().NoError(json.Unmarshal(res.Body, &body), "response body: %s", string(res.Body))
	redirect, err := url.Parse(body["redirect_uri"])
	ts.Require().NoErrorf(err, "parse redirect_uri %q", body["redirect_uri"])
	ts.Equal(state, redirect.Query().Get("state"))
	fragment, err := url.ParseQuery(redirect.Fragment)
	ts.Require().NoError(err)
	responseCode := fragment.Get("response_code")
	ts.Require().NotEmptyf(responseCode, "response_code missing from redirect %q", body["redirect_uri"])

	// Verified, the request waits for the response_code exchange.
	waiting := checkStatus(&ts.Suite, step, nil)
	assertWaiting(&ts.Suite, waiting, "VERIFIED")
	return verifiedRequest{step: waiting, state: state, responseCode: responseCode, binding: binding}
}

// exchangeFromOtherDevice exchanges the response_code without the binding and returns the user code.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) exchangeFromOtherDevice(state, responseCode string) string {
	res, body, err := testutils.ExchangeVPResponseCode(state, responseCode, "")
	ts.Require().NoError(err)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "response-code exchange: %s", string(res.Body))
	ts.NotEqual(true, body["completed"])
	userCode, _ := body["user_code"].(string)
	ts.Require().NotEmpty(userCode, "user_code missing")
	ts.NotZero(body["expires_in"])
	return userCode
}

// assertUserCodeRequested checks the flow asks for the user code, with its expiry and the attempts
// remaining.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) assertUserCodeRequested(step *common.FlowStep, attemptsRemaining string) {
	ts.Require().Equalf("INCOMPLETE", step.FlowStatus, "flow error: %+v", step.Error)
	data := step.Data.AdditionalData
	ts.Equal("true", data[dataOpenID4VPUserCodeRequired])
	ts.Equal("USER_CODE_ISSUED", data[dataOpenID4VPRequestStatus])
	ts.NotEmpty(data[dataOpenID4VPUserCodeExpiresAt], "user code expiry missing")
	ts.Equal(attemptsRemaining, data[dataOpenID4VPUserCodeAttemptsRemaining])
	ts.True(common.HasInput(step.Data.Inputs, "user_code"), "user_code input should be requested")
}

// Positive cases.

// TestSameDevice_CompletesWithBinding signs in without a user code when the starting browser
// exchanges the response_code with its binding, for a request object fetched with GET or POST.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TestSameDevice_CompletesWithBinding() {
	for _, method := range []requestObjectMethod{requestObjectGET, requestObjectPOST} {
		ts.Run(string(method), func() {
			vr := ts.presentAndGetResponseCode(method)

			res, body, err := testutils.ExchangeVPResponseCode(vr.state, vr.responseCode, vr.binding)
			ts.Require().NoError(err)
			ts.Require().Equalf(http.StatusOK, res.StatusCode, "response-code exchange: %s", string(res.Body))
			ts.Equal(true, body["completed"])
			ts.Empty(body["user_code"])

			assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, vr.step, nil), ts.fixture.userID)
		})
	}
}

// TestOtherDevice_CompletesWithUserCode signs in once the user enters the user code shown on the
// wallet device, for a request object fetched with GET or POST.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TestOtherDevice_CompletesWithUserCode() {
	for _, method := range []requestObjectMethod{requestObjectGET, requestObjectPOST} {
		ts.Run(string(method), func() {
			vr := ts.presentAndGetResponseCode(method)
			userCode := ts.exchangeFromOtherDevice(vr.state, vr.responseCode)

			prompt := checkStatus(&ts.Suite, vr.step, nil)
			ts.assertUserCodeRequested(prompt, "2")

			assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, prompt, map[string]string{"user_code": userCode}),
				ts.fixture.userID)
		})
	}
}

// TestOtherDevice_WrongThenCorrectUserCode asks again after a wrong user code and signs in with the
// correct one.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TestOtherDevice_WrongThenCorrectUserCode() {
	vr := ts.presentAndGetResponseCode(requestObjectPOST)
	userCode := ts.exchangeFromOtherDevice(vr.state, vr.responseCode)
	prompt := checkStatus(&ts.Suite, vr.step, nil)
	ts.assertUserCodeRequested(prompt, "2")

	retry := checkStatus(&ts.Suite, prompt, map[string]string{"user_code": "000000-wrong"})
	ts.assertUserCodeRequested(retry, "1")

	assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, retry, map[string]string{"user_code": userCode}),
		ts.fixture.userID)
}

// Negative cases.

// TestOtherDevice_UserCodeAttemptsExhausted fails the flow after the allowed wrong user codes
// (user_code_max_attempts defaults to 2).
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TestOtherDevice_UserCodeAttemptsExhausted() {
	vr := ts.presentAndGetResponseCode(requestObjectGET)
	ts.exchangeFromOtherDevice(vr.state, vr.responseCode)
	prompt := checkStatus(&ts.Suite, vr.step, nil)
	ts.assertUserCodeRequested(prompt, "2")

	retry := checkStatus(&ts.Suite, prompt, map[string]string{"user_code": "000000-wrong"})
	ts.assertUserCodeRequested(retry, "1")

	assertFlowError(&ts.Suite, checkStatus(&ts.Suite, retry, map[string]string{"user_code": "111111-wrong"}),
		errOpenID4VPUserCodeRejected)
}

// TestResponseCode_Reused rejects a second exchange of the same response_code.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TestResponseCode_Reused() {
	vr := ts.presentAndGetResponseCode(requestObjectPOST)
	ts.exchangeFromOtherDevice(vr.state, vr.responseCode)

	res, _, err := testutils.ExchangeVPResponseCode(vr.state, vr.responseCode, "")
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, res.StatusCode)
	ts.Contains(string(res.Body), errInvalidResponseCode)
}

// TestResponseCode_Wrong rejects a response_code that was not issued for the request, which keeps
// waiting for the right one.
func (ts *OpenID4VPUserCodeAuthFlowTestSuite) TestResponseCode_Wrong() {
	vr := ts.presentAndGetResponseCode(requestObjectGET)

	res, _, err := testutils.ExchangeVPResponseCode(vr.state, "not-the-response-code", vr.binding)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, res.StatusCode)
	ts.Contains(string(res.Body), errInvalidResponseCode)

	assertWaiting(&ts.Suite, checkStatus(&ts.Suite, vr.step, nil), "VERIFIED")
}
