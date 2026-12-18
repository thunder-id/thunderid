// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package authentication

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	openID4VPAuthDefinitionHandle = "openid4vp_auth_flow_presentation"
	openID4VPAuthVCT              = "https://credentials.thunderid.local/OpenID4VPAuthFlowCredential"
	openID4VPAuthHolderSub        = "openid4vp-auth-holder-001"
	openID4VPCheckStatusAction    = "check_status"

	// Flow response data keys set by the OpenID4VP verify executor.
	dataOpenID4VPClientID                  = "openid4vpClientId"
	dataOpenID4VPRequestURI                = "openid4vpRequestUri"
	dataOpenID4VPWalletURI                 = "openid4vpWalletUri"
	dataOpenID4VPBinding                   = "openid4vpBinding"
	dataOpenID4VPUserCodeRequired          = "openid4vpUserCodeRequired"
	dataOpenID4VPPollInterval              = "openid4vpPollIntervalSeconds"
	dataOpenID4VPRequestExpiresAt          = "openid4vpRequestUriExpiresAt"
	dataOpenID4VPRequestStatus             = "openid4vpRequestStatus"
	dataOpenID4VPUserCodeExpiresAt         = "openid4vpUserCodeExpiresAt"
	dataOpenID4VPUserCodeAttemptsRemaining = "openid4vpUserCodeAttemptsRemaining"

	// Error codes of the OpenID4VP verify executor.
	errOpenID4VPInitiateFailed     = "FET-1077"
	errOpenID4VPVerificationFailed = "FET-1079"
	errUserNotFound                = "FET-1001"
	errOpenID4VPUserCodeRejected   = "FET-1122"
)

// openID4VPAuthFlow builds an authentication flow that verifies a wallet presentation for definition
// and loops through a wait prompt until the presentation completes, as the console's wallet widget does.
func openID4VPAuthFlow(handle, definition string, requireUserCode bool) testutils.Flow {
	properties := map[string]interface{}{"presentation_definition_id": definition}
	if requireUserCode {
		properties["require_user_code_confirmation"] = true
	}
	return testutils.Flow{
		Name:     "OpenID4VP Auth Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "openid4vp_verify",
			},
			{
				"id":           "openid4vp_verify",
				"type":         "TASK_EXECUTION",
				"properties":   properties,
				"executor":     map[string]interface{}{"name": "OpenID4VPVerifyExecutor"},
				"onSuccess":    "auth_assert",
				"onIncomplete": "wallet_wait",
			},
			{
				"id":   "wallet_wait",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{},
						"action": map[string]interface{}{
							"ref":      openID4VPCheckStatusAction,
							"nextNode": "openid4vp_verify",
						},
					},
				},
			},
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}
}

var openID4VPAuthUserType = testutils.UserType{
	Name: "openid4vp_auth_test_user",
	Schema: map[string]interface{}{
		"username":    map[string]interface{}{"type": "string"},
		"sub":         map[string]interface{}{"type": "string"},
		"given_name":  map[string]interface{}{"type": "string"},
		"family_name": map[string]interface{}{"type": "string"},
	},
}

var openID4VPAuthOU = testutils.OrganizationUnit{
	Handle:      "openid4vp-auth-test-ou",
	Name:        "OpenID4VP Auth Test OU",
	Description: "Organization unit for OpenID4VP authentication flow tests",
}

// openID4VPFlowFixture holds the resources an OpenID4VP flow suite creates.
type openID4VPFlowFixture struct {
	ouID         string
	userTypeID   string
	userID       string
	definitionID string
	flowIDs      []string
	appIDs       []string
}

// setUp creates the OU, the user type, a holder user whose sub matches the presented credential and
// the presentation definition. Each suite passes its own ou, userType and definition so they do not collide.
func (f *openID4VPFlowFixture) setUp(s *suite.Suite, ou testutils.OrganizationUnit, userType testutils.UserType,
	definition string) {
	ouID, err := testutils.CreateOrganizationUnit(ou)
	s.Require().NoError(err, "create OU")
	f.ouID = ouID

	userType.OUID = f.ouID
	userTypeID, err := testutils.CreateUserType(userType)
	s.Require().NoError(err, "create user type")
	f.userTypeID = userTypeID

	userIDs, err := testutils.CreateMultipleUsers(testutils.User{
		OUID: f.ouID,
		Type: userType.Name,
		Attributes: json.RawMessage(`{
			"username": "` + common.GenerateUniqueUsername("vpholder") + `",
			"sub": "` + openID4VPAuthHolderSub + `",
			"given_name": "Ada",
			"family_name": "Lovelace"
		}`),
	})
	s.Require().NoError(err, "create holder user")
	f.userID = userIDs[0]

	enforceTrustedIssuer := false
	definitionID, err := testutils.CreatePresentationDefinition(testutils.PresentationDefinition{
		Handle:               definition,
		OUID:                 f.ouID,
		Name:                 "OpenID4VP Auth Flow Presentation " + definition,
		VCT:                  openID4VPAuthVCT,
		Format:               "dc+sd-jwt",
		RequestedClaims:      []string{"given_name", "family_name"},
		MandatoryClaims:      []string{"given_name"},
		EnforceTrustedIssuer: &enforceTrustedIssuer,
	})
	s.Require().NoError(err, "create presentation definition")
	f.definitionID = definitionID
}

// createApp creates the flow and an application that uses it, returning the application ID.
func (f *openID4VPFlowFixture) createApp(s *suite.Suite, flow testutils.Flow, clientID, userType string) string {
	flowID, err := testutils.CreateFlow(flow)
	s.Require().NoErrorf(err, "create flow %s", flow.Handle)
	f.flowIDs = append(f.flowIDs, flowID)

	appID, err := testutils.CreateApplication(testutils.Application{
		Name:                      "OpenID4VP Test App " + clientID,
		Description:               "Application for OpenID4VP authentication flow tests",
		IsRegistrationFlowEnabled: false,
		ClientID:                  clientID,
		ClientSecret:              clientID + "_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{userType},
		AuthFlowID:                flowID,
		OUID:                      f.ouID,
	})
	s.Require().NoErrorf(err, "create application %s", clientID)
	f.appIDs = append(f.appIDs, appID)
	return appID
}

func (f *openID4VPFlowFixture) tearDown(s *suite.Suite) {
	for _, appID := range f.appIDs {
		_ = testutils.DeleteApplication(appID)
	}
	for _, flowID := range f.flowIDs {
		_ = testutils.DeleteFlow(flowID)
	}
	if f.definitionID != "" {
		_ = testutils.DeletePresentationDefinition(f.definitionID)
	}
	if f.userID != "" {
		if err := testutils.CleanupUsers([]string{f.userID}); err != nil {
			s.T().Logf("Failed to clean up users: %v", err)
		}
	}
	if f.userTypeID != "" {
		_ = testutils.DeleteUserType(f.userTypeID)
	}
	if f.ouID != "" {
		_ = testutils.DeleteOrganizationUnit(f.ouID)
	}
}

// requestObjectMethod is how the wallet fetches the request object.
type requestObjectMethod string

const (
	requestObjectGET  requestObjectMethod = "GET"
	requestObjectPOST requestObjectMethod = "POST"
)

// vpState returns the OpenID4VP state carried by the request URI in the flow step data.
func vpState(s *suite.Suite, step *common.FlowStep) string {
	requestURI := step.Data.AdditionalData[dataOpenID4VPRequestURI]
	u, err := url.Parse(requestURI)
	s.Require().NoErrorf(err, "parse request URI %q", requestURI)
	s.Require().Equal("/openid4vp/request", u.Path)
	state := u.Query().Get("state")
	s.Require().NotEmptyf(state, "request URI %q has no state", requestURI)
	return state
}

// walletFetchRequest fetches and parses the request object for state as a wallet does with method.
func walletFetchRequest(s *suite.Suite, state string, method requestObjectMethod,
	form url.Values) *testutils.VPRequestObject {
	var (
		res   *testutils.VCHTTPResult
		jar   string
		ctype string
		err   error
	)
	if method == requestObjectPOST {
		res, jar, ctype, err = testutils.FetchVPRequestObjectPost(state, form)
	} else {
		res, jar, ctype, err = testutils.FetchVPRequestObject(state)
	}
	s.Require().NoError(err)
	s.Require().Equalf(http.StatusOK, res.StatusCode, "%s request object: %s", method, string(res.Body))
	s.Require().Contains(ctype, "application/oauth-authz-req+jwt")
	req, err := testutils.ParseVPRequestObject(jar)
	s.Require().NoError(err)
	return req
}

// walletPresent builds a presentation of the holder's credential with opts and posts it encrypted.
func walletPresent(s *suite.Suite, state string, req *testutils.VPRequestObject,
	opts testutils.VPPresentationOptions) *testutils.VCHTTPResult {
	wallet, err := testutils.NewVPWallet()
	s.Require().NoError(err)
	presentation, err := wallet.BuildPresentationWithOptions(req, map[string]any{
		"given_name":  "Ada",
		"family_name": "Lovelace",
	}, opts)
	s.Require().NoError(err)
	response, err := wallet.EncryptResponse(req, presentation)
	s.Require().NoError(err)
	res, err := testutils.SubmitVPResponse(state, response)
	s.Require().NoError(err)
	return res
}

// holderOptions presents a credential whose sub is subject.
func holderOptions(subject string) testutils.VPPresentationOptions {
	return testutils.VPPresentationOptions{IssuerPayload: map[string]any{"sub": subject}}
}

// checkStatus submits the wait prompt's action, so the flow polls the OpenID4VP request again.
func checkStatus(s *suite.Suite, step *common.FlowStep, inputs map[string]string) *common.FlowStep {
	next, err := common.CompleteFlow(step.ExecutionID, inputs, openID4VPCheckStatusAction, step.ChallengeToken)
	s.Require().NoError(err, "poll OpenID4VP flow step")
	return next
}

// assertWaiting checks the flow waits on the wallet with the QR data the wait view renders.
func assertWaiting(s *suite.Suite, step *common.FlowStep, status string) {
	s.Require().Equal("INCOMPLETE", step.FlowStatus)
	s.Require().Equal("VIEW", step.Type)
	s.Require().True(common.HasAction(step.Data.Actions, openID4VPCheckStatusAction),
		"wait prompt should offer the check status action")
	data := step.Data.AdditionalData
	s.Equal(status, data[dataOpenID4VPRequestStatus])
	s.NotEmpty(data[dataOpenID4VPClientID])
	s.NotEmpty(data[dataOpenID4VPRequestURI])
	s.NotEmpty(data[dataOpenID4VPRequestExpiresAt])
	s.NotEmpty(data[dataOpenID4VPPollInterval])
	s.True(strings.HasPrefix(data[dataOpenID4VPWalletURI], "openid4vp://"),
		"wallet URI should be an openid4vp deep link: %s", data[dataOpenID4VPWalletURI])
}

// assertAuthenticated checks the flow completed with an assertion for userID.
func assertAuthenticated(s *suite.Suite, step *common.FlowStep, userID string) {
	s.Require().Equalf("COMPLETE", step.FlowStatus, "flow error: %+v", step.Error)
	s.Require().NotEmpty(step.Assertion)
	claims, err := testutils.DecodeJWTPayloadMap(step.Assertion)
	s.Require().NoError(err)
	s.Equal(userID, claims["sub"])
}

// assertFlowError checks the flow ended with the executor error code.
func assertFlowError(s *suite.Suite, step *common.FlowStep, code string) {
	s.Require().Equal("ERROR", step.FlowStatus)
	s.Require().NotNil(step.Error, "flow error missing")
	s.Equal(code, step.Error.Code)
}

// OpenID4VPAuthFlowTestSuite runs authentication flows that sign in with a wallet presentation.
type OpenID4VPAuthFlowTestSuite struct {
	suite.Suite
	fixture                openID4VPFlowFixture
	appID                  string
	unknownDefinitionAppID string
}

func TestOpenID4VPAuthFlowTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPAuthFlowTestSuite))
}

func (ts *OpenID4VPAuthFlowTestSuite) SetupSuite() {
	ts.fixture.setUp(&ts.Suite, openID4VPAuthOU, openID4VPAuthUserType, openID4VPAuthDefinitionHandle)
	ts.appID = ts.fixture.createApp(&ts.Suite,
		openID4VPAuthFlow("auth_flow_openid4vp_test", openID4VPAuthDefinitionHandle, false),
		"openid4vp_auth_test_client", openID4VPAuthUserType.Name)
	ts.unknownDefinitionAppID = ts.fixture.createApp(&ts.Suite,
		openID4VPAuthFlow("auth_flow_openid4vp_unknown_def_test", "no_such_presentation_definition", false),
		"openid4vp_auth_unknown_def_client", openID4VPAuthUserType.Name)
}

func (ts *OpenID4VPAuthFlowTestSuite) TearDownSuite() {
	ts.fixture.tearDown(&ts.Suite)
}

// startFlow starts the flow and checks it waits on the wallet.
func (ts *OpenID4VPAuthFlowTestSuite) startFlow() *common.FlowStep {
	step, err := common.InitiateAuthenticationFlow(ts.appID, false, nil, "")
	ts.Require().NoError(err, "initiate OpenID4VP flow")
	assertWaiting(&ts.Suite, step, "PENDING")
	return step
}

// signIn runs the flow with the wallet fetching the request object with method.
func (ts *OpenID4VPAuthFlowTestSuite) signIn(method requestObjectMethod) {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)

	req := walletFetchRequest(&ts.Suite, state, method, nil)
	ts.Equal(step.Data.AdditionalData[dataOpenID4VPClientID], req.ClientID)
	ts.Equal(openID4VPAuthDefinitionHandle, req.CredentialID)
	ts.Equal(openID4VPAuthVCT, req.VCT)

	res := walletPresent(&ts.Suite, state, req, holderOptions(openID4VPAuthHolderSub))
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))

	assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, step, nil), ts.fixture.userID)
}

// Positive cases.

// TestStart_ReturnsWalletRequestData checks the first step carries the QR / deep link data, and that the
// deep link asks the wallet to fetch the request object with GET, the default request_uri_method.
func (ts *OpenID4VPAuthFlowTestSuite) TestStart_ReturnsWalletRequestData() {
	step := ts.startFlow()
	data := step.Data.AdditionalData

	walletURI, err := url.Parse(data[dataOpenID4VPWalletURI])
	ts.Require().NoError(err)
	ts.Equal(data[dataOpenID4VPClientID], walletURI.Query().Get("client_id"))
	ts.Equal(data[dataOpenID4VPRequestURI], walletURI.Query().Get("request_uri"))
	ts.Equal("get", walletURI.Query().Get("request_uri_method"))
	ts.Empty(data[dataOpenID4VPBinding], "binding is only issued when the user code is required")
}

// TestPoll_PendingBeforeWalletFetch keeps waiting while the wallet has not fetched the request.
func (ts *OpenID4VPAuthFlowTestSuite) TestPoll_PendingBeforeWalletFetch() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)

	next := checkStatus(&ts.Suite, step, nil)
	assertWaiting(&ts.Suite, next, "PENDING")
	ts.Equal(state, vpState(&ts.Suite, next), "polling must keep the same request")
}

// TestPoll_StartedAfterGETFetch reports the request started once the wallet fetched it with GET.
func (ts *OpenID4VPAuthFlowTestSuite) TestPoll_StartedAfterGETFetch() {
	step := ts.startFlow()
	walletFetchRequest(&ts.Suite, vpState(&ts.Suite, step), requestObjectGET, nil)

	assertWaiting(&ts.Suite, checkStatus(&ts.Suite, step, nil), "STARTED")
}

// TestPoll_StartedAfterPOSTFetch reports the request started once the wallet fetched it with POST.
func (ts *OpenID4VPAuthFlowTestSuite) TestPoll_StartedAfterPOSTFetch() {
	step := ts.startFlow()
	walletFetchRequest(&ts.Suite, vpState(&ts.Suite, step), requestObjectPOST, nil)

	assertWaiting(&ts.Suite, checkStatus(&ts.Suite, step, nil), "STARTED")
}

// TestSignIn_WalletFetchesWithGET signs in when the wallet fetches the request object with GET.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_WalletFetchesWithGET() {
	ts.signIn(requestObjectGET)
}

// TestSignIn_WalletFetchesWithPOST signs in when the wallet fetches the request object with POST.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_WalletFetchesWithPOST() {
	ts.signIn(requestObjectPOST)
}

// TestSignIn_POSTWithWalletNonceAndMetadata signs in when the wallet posts wallet_metadata and a
// wallet_nonce, which the request object echoes.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_POSTWithWalletNonceAndMetadata() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)

	req := walletFetchRequest(&ts.Suite, state, requestObjectPOST, url.Values{
		"wallet_nonce":    {"wallet-nonce-123"},
		"wallet_metadata": {`{"vp_formats_supported":{"dc+sd-jwt":{}}}`},
	})
	ts.Equal("wallet-nonce-123", req.WalletNonce)

	res := walletPresent(&ts.Suite, state, req, holderOptions(openID4VPAuthHolderSub))
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))
	assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, step, nil), ts.fixture.userID)
}

// TestSignIn_GETThenPOSTFetch signs in when the wallet fetches the request object with GET and then
// again with POST: both return the same request.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_GETThenPOSTFetch() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)

	first := walletFetchRequest(&ts.Suite, state, requestObjectGET, nil)
	second := walletFetchRequest(&ts.Suite, state, requestObjectPOST, nil)
	ts.Equal(first.Nonce, second.Nonce)
	ts.Equal(first.State, second.State)
	ts.Empty(first.WalletNonce)
	ts.Empty(second.WalletNonce)

	res := walletPresent(&ts.Suite, state, second, holderOptions(openID4VPAuthHolderSub))
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))
	assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, step, nil), ts.fixture.userID)
}

// Negative cases.

// TestPOSTFetch_InvalidWalletMetadata rejects wallet_metadata that is not a JSON object and leaves the
// request waiting for the wallet.
func (ts *OpenID4VPAuthFlowTestSuite) TestPOSTFetch_InvalidWalletMetadata() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)

	for _, metadata := range []string{"not-json", "null", `["array"]`} {
		res, _, _, err := testutils.FetchVPRequestObjectPost(state, url.Values{"wallet_metadata": {metadata}})
		ts.Require().NoError(err)
		ts.Equalf(http.StatusBadRequest, res.StatusCode, "wallet_metadata %q: %s", metadata, string(res.Body))
	}

	assertWaiting(&ts.Suite, checkStatus(&ts.Suite, step, nil), "PENDING")
}

// TestPOSTFetch_StateOnlyInBody rejects a POST fetch whose state is in the form body, not the query.
func (ts *OpenID4VPAuthFlowTestSuite) TestPOSTFetch_StateOnlyInBody() {
	step := ts.startFlow()

	res, _, _, err := testutils.FetchVPRequestObjectPost("", url.Values{"state": {vpState(&ts.Suite, step)}})
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, res.StatusCode)
}

// TestFetch_AfterSignIn rejects fetching the request object, with GET or POST, once the flow completed.
func (ts *OpenID4VPAuthFlowTestSuite) TestFetch_AfterSignIn() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)
	req := walletFetchRequest(&ts.Suite, state, requestObjectPOST, nil)
	res := walletPresent(&ts.Suite, state, req, holderOptions(openID4VPAuthHolderSub))
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))
	assertAuthenticated(&ts.Suite, checkStatus(&ts.Suite, step, nil), ts.fixture.userID)

	getRes, _, _, err := testutils.FetchVPRequestObject(state)
	ts.Require().NoError(err)
	ts.Equal(http.StatusNotFound, getRes.StatusCode)
	postRes, _, _, err := testutils.FetchVPRequestObjectPost(state, nil)
	ts.Require().NoError(err)
	ts.Equal(http.StatusNotFound, postRes.StatusCode)
}

// TestSignIn_WalletReportsError fails the flow when the wallet posts an error.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_WalletReportsError() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)
	walletFetchRequest(&ts.Suite, state, requestObjectGET, nil)

	res, err := testutils.SubmitVPError(state, "access_denied", "user declined")
	ts.Require().NoError(err)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit error: %s", string(res.Body))

	assertFlowError(&ts.Suite, checkStatus(&ts.Suite, step, nil), errOpenID4VPVerificationFailed)
}

// TestSignIn_PresentationRejected fails the flow when the presentation does not verify, for a request
// object fetched with GET or POST.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_PresentationRejected() {
	for _, method := range []requestObjectMethod{requestObjectGET, requestObjectPOST} {
		ts.Run(string(method), func() {
			step := ts.startFlow()
			state := vpState(&ts.Suite, step)
			req := walletFetchRequest(&ts.Suite, state, method, nil)

			opts := holderOptions(openID4VPAuthHolderSub)
			opts.KeyBindingPayload = map[string]any{"nonce": "another-nonce"}
			res := walletPresent(&ts.Suite, state, req, opts)
			ts.Require().Equal(http.StatusBadRequest, res.StatusCode)

			assertFlowError(&ts.Suite, checkStatus(&ts.Suite, step, nil), errOpenID4VPVerificationFailed)
		})
	}
}

// TestSignIn_UnknownHolder fails the flow with user not found for a verified holder that matches no user.
func (ts *OpenID4VPAuthFlowTestSuite) TestSignIn_UnknownHolder() {
	step := ts.startFlow()
	state := vpState(&ts.Suite, step)
	req := walletFetchRequest(&ts.Suite, state, requestObjectPOST, nil)

	res := walletPresent(&ts.Suite, state, req, holderOptions("openid4vp-unknown-holder"))
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "submit response: %s", string(res.Body))

	next := checkStatus(&ts.Suite, step, nil)
	assertFlowError(&ts.Suite, next, errUserNotFound)
}

// TestStart_UnknownDefinition fails the flow when its node names an unknown presentation definition.
func (ts *OpenID4VPAuthFlowTestSuite) TestStart_UnknownDefinition() {
	step, err := common.InitiateAuthenticationFlow(ts.unknownDefinitionAppID, false, nil, "")
	ts.Require().NoError(err, "initiate OpenID4VP flow")
	assertFlowError(&ts.Suite, step, errOpenID4VPInitiateFailed)
}
