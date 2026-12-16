// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package attributeverification

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

// The passkey relying party a self flow uses when its node names none: the gate host, which the test
// deployment derives from the server's hostname, with an origin the deployment's passkey.allowed_origins lists.
const (
	selfPasskeyRPID   = "localhost"
	selfPasskeyRPName = "ThunderID Test"
)

const (
	actionSubmitPassword  = "action_submit_password"
	actionSubmitAssertion = "action_submit_assertion"
	actionRetryPasskey    = "action_retry_passkey"
	actionSubmitTOTP      = "action_submit_totp"
	actionEnrollTOTP      = "action_enroll_totp"
	actionSaveNewPassword = "action_save_new_password"

	// errCodeEntityNotFound is the identify step's answer when it finds nobody the flow accepts.
	errCodeEntityNotFound = "FET-1001"
	// errCodeInvalidCredentials is the password step's answer to a wrong password.
	errCodeInvalidCredentials = "FET-1005"
	// errCodeAuthFailed is the magic link step's answer to a link of a user the flow does not accept.
	errCodeAuthFailed = "FET-1006"
	// errCodeProvisioningFailed is the provisioning step's answer where it creates no user.
	errCodeProvisioningFailed = "FET-1021"
	// errCodeEmailRecipientMissing is the email step's refusal when it knows no address to send to.
	errCodeEmailRecipientMissing = "FET-1037"
	// errCodeSelfFlowSubjectNotAllowed is the engine's answer to a step of a self flow that names another user.
	errCodeSelfFlowSubjectNotAllowed = "FES-1035"
	// errCodeInvalidPasskey is the passkey step's answer to a passkey it does not accept.
	errCodeInvalidPasskey = "FET-1015"
	// errCodeInvalidTOTPCode is the authenticator app step's answer to a wrong code.
	errCodeInvalidTOTPCode = "FET-1148"
	// errCodeTOTPFirstFactorRequired is the authenticator app step's refusal to set an app up without a sign-in.
	errCodeTOTPFirstFactorRequired = "FET-1149"
)

// SelfFlowAuthenticatorsTestSuite runs self flows with a password, email code, SMS code, passkey, authenticator app,
// magic link, identify, HTTP request or called-flow step, modelled on the shipped self attribute verification flow,
// and checks that each step acts for the user whose token started the flow and for nobody else.
type SelfFlowAuthenticatorsTestSuite struct {
	suite.Suite
	fixture *verificationFixture
	sms     *smsProvider

	passwordFlow          string
	emailCodeFlow         string
	smsCodeFlow           string
	passkeyFlow           string
	passwordThenEmailFlow string
	calledPasswordFlow    string
	identifyFlow          string
	totpEnrollFlow        string
	totpVerifyFlow        string
	totpRegisterFlow      string
	magicLinkFlow         string
}

func TestSelfFlowAuthenticatorsTestSuite(t *testing.T) {
	suite.Run(t, new(SelfFlowAuthenticatorsTestSuite))
}

func (ts *SelfFlowAuthenticatorsTestSuite) SetupSuite() {
	t := ts.T()
	ts.fixture = newVerificationFixture(t, "self_authenticators")
	ts.sms = newSMSProvider(t, "self authenticators")

	ts.passwordFlow = ts.createSelfFlow("password", linearNodes(passwordNodes()...))
	ts.emailCodeFlow = ts.createSelfFlow("email-code", linearNodes(emailCodeNodes(ts.fixture.senderID)...))
	ts.smsCodeFlow = ts.createSelfFlow("sms-code", linearNodes(mobileCodeNodes(ts.sms.senderID)...))
	ts.passkeyFlow = ts.createSelfFlow("passkey", linearNodes(passkeyNodes()...))
	ts.passwordThenEmailFlow = ts.createSelfFlow("password-then-email",
		linearNodes(append(passwordNodes(), emailCodeNodes(ts.fixture.senderID)...)...))

	// A called flow starts with fresh runtime data, so its password step acts for the bound user only if the
	// engine passes that user on. The callee is a recovery flow, so the engine must go by the root flow's type.
	calleeID := createFlow(t, testutils.Flow{
		Name:     "Self Flow Authenticators Called Password",
		FlowType: "RECOVERY",
		Handle:   "self-authenticators-callee-" + ts.fixture.suffix,
		Nodes:    linearNodes(passwordNodes()...),
	})
	ts.calledPasswordFlow = ts.createSelfFlow("caller", linearNodes(callNode("call_password", calleeID)))

	identify := taskNode("identify", "IdentifyingExecutor", "")
	identify["executor"].(map[string]interface{})["inputs"] = []map[string]interface{}{
		{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true}}
	ts.identifyFlow = ts.createSelfFlow("identify",
		linearNodes(promptNode("prompt_username", actionSubmitUsername, "username"), identify))

	ts.totpEnrollFlow = ts.createSelfFlow("totp-enroll",
		linearNodes(append(passwordNodes(), totpNodes("register", actionEnrollTOTP)...)...))
	ts.totpVerifyFlow = ts.createSelfFlow("totp-verify", linearNodes(totpNodes("verify", actionSubmitTOTP)...))
	ts.totpRegisterFlow = ts.createSelfFlow("totp-register",
		linearNodes(totpNodes("register", actionEnrollTOTP)...))
	ts.magicLinkFlow = ts.createSelfFlow("magic-link", linearNodes(magicLinkNodes(ts.fixture.senderID)...))
}

func (ts *SelfFlowAuthenticatorsTestSuite) SetupTest() {
	ts.fixture.smtp.ClearEmails()
	ts.sms.server.ClearMessages()
}

// createSelfFlow creates a self flow with the given nodes until the suite ends and returns its handle.
func (ts *SelfFlowAuthenticatorsTestSuite) createSelfFlow(name string, nodes []map[string]interface{}) string {
	handle := "self-authenticators-" + name + "-" + ts.fixture.suffix
	createFlow(ts.T(), testutils.Flow{
		Name:     "Self Flow Authenticators " + name,
		FlowType: selfFlowType,
		Handle:   handle,
		Nodes:    nodes,
	})
	return handle
}

// start starts the self flow the handle names with the user's token.
func (ts *SelfFlowAuthenticatorsTestSuite) start(handle string, u testUser,
	inputs map[string]string) *common.FlowExecutionResult {
	ts.T().Helper()

	result := execute(ts.T(), ts.fixture.token(ts.T(), u), selfFlowStart(handle, inputs))
	ts.Require().Equal(http.StatusOK, result.StatusCode, "the start must be accepted: %s", result.Body)
	ts.Require().NotNil(result.Step, "the start must be answered in the flow: %s", result.Body)
	return result
}

// The password step of a self flow asks only for the password and checks it against the signed-in user: another
// user's password, even with their username, does not pass, and the user's own password does.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAPasswordStepChecksTheSignedInUsersPassword() {
	user := ts.fixture.newUser(ts.T(), "password_user")
	other := ts.fixture.newUser(ts.T(), "password_other")

	step := ts.start(ts.passwordFlow, user, nil).Step
	ts.Require().Equal(flowStatusIncomplete, step.FlowStatus, "the flow must ask for the password")
	ts.True(common.HasInput(step.Data.Inputs, "password"), "the step must ask for the password")
	ts.False(common.HasInput(step.Data.Inputs, "username"), "the step must not ask who is signing in")

	result := continueRaw(ts.T(), step, actionSubmitPassword, map[string]string{"password": other.password})
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus,
		"another user's password must not pass: %s", result.Body)
	ts.Require().NotNil(result.Step.Error, "the step must say the password is wrong")
	ts.Equal(errCodeInvalidCredentials, result.Step.Error.Code)

	result = continueRaw(ts.T(), result.Step, actionSubmitPassword,
		map[string]string{"username": other.username, "password": other.password})
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus,
		"another user's username and password must not pass: %s", result.Body)
	ts.Require().NotNil(result.Step.Error, "the step must say the password is wrong")
	ts.Equal(errCodeInvalidCredentials, result.Step.Error.Code)

	result = continueRaw(ts.T(), result.Step, actionSubmitPassword, map[string]string{"password": user.password})
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "the user's own password must pass: %s", result.Body)
}

// A recovery flow a self flow calls acts for the signed-in user too: its password step asks only for the password and
// takes only that user's.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAFlowASelfFlowCallsActsForTheSignedInUser() {
	user := ts.fixture.newUser(ts.T(), "called_user")
	other := ts.fixture.newUser(ts.T(), "called_other")

	step := ts.start(ts.calledPasswordFlow, user, nil).Step
	ts.Require().Equal(flowStatusIncomplete, step.FlowStatus, "the called flow must ask for the password")
	ts.False(common.HasInput(step.Data.Inputs, "username"), "the called flow must not ask who is signing in")

	result := continueRaw(ts.T(), step, actionSubmitPassword, map[string]string{"password": other.password})
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus,
		"another user's password must not pass in the called flow: %s", result.Body)
	ts.Require().NotNil(result.Step.Error, "the step must say the password is wrong")
	ts.Equal(errCodeInvalidCredentials, result.Step.Error.Code)

	result = continueRaw(ts.T(), result.Step, actionSubmitPassword, map[string]string{"password": user.password})
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "the user's own password must pass: %s", result.Body)
}

// A step that identifies a user from inputs, which a self flow allows, finds only the signed-in user: another user's
// username is answered exactly as one that matches nobody.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAnIdentifyStepFindsOnlyTheSignedInUser() {
	user := ts.fixture.newUser(ts.T(), "identify_user")
	other := ts.fixture.newUser(ts.T(), "identify_other")

	step := ts.start(ts.identifyFlow, user, nil).Step
	ts.Require().Equal(flowStatusIncomplete, step.FlowStatus, "the flow must ask for the username: %+v", step)
	for _, username := range []string{other.username, "nobody-" + ts.fixture.suffix} {
		result := continueRaw(ts.T(), step, actionSubmitUsername, map[string]string{"username": username})
		ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus, "%s must be asked again: %s", username,
			result.Body)
		ts.Require().NotNil(result.Step.Error)
		ts.Equal(errCodeEntityNotFound, result.Step.Error.Code)
		step = result.Step
	}

	result := continueRaw(ts.T(), step, actionSubmitUsername, map[string]string{"username": user.username})
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "naming the signed-in user must pass: %s", result.Body)
}

// A step that sets the user without authenticating or identifying one, such as an HTTP request that maps a response
// field to userID, ends the flow when it names another user.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAStepNamingAnotherUserEndsTheFlow() {
	user := ts.fixture.newUser(ts.T(), "named_user")
	other := ts.fixture.newUser(ts.T(), "named_other")
	named := other.id
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": named})
	}))
	ts.T().Cleanup(server.Close)
	request := taskNode("http_request", "HTTPRequestExecutor", "")
	request["properties"] = map[string]interface{}{
		"url":             strings.Replace(server.URL, "127.0.0.1", "localhost", 1),
		"method":          "GET",
		"responseMapping": map[string]interface{}{"userID": "response.data.id"},
		"errorHandling":   map[string]interface{}{"failOnError": true},
	}
	handle := ts.createSelfFlow("http-user", linearNodes(request))

	result := ts.start(handle, user, nil)
	ts.Equal(flowStatusError, result.Step.FlowStatus, "naming another user must end the flow: %s", result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeSelfFlowSubjectNotAllowed, result.Step.Error.Code)

	named = user.id
	result = ts.start(handle, user, nil)
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "naming the signed-in user must pass: %s", result.Body)
}

// The email code goes to the signed-in user's stored address, not to an address in the request, and passes the
// verify step.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAnEmailCodeGoesToTheSignedInUsersStoredAddress() {
	user := ts.fixture.newUser(ts.T(), "email_code")

	result := ts.start(ts.emailCodeFlow, user, map[string]string{emailAttribute: otherAddress(user)})
	step := requireCodePrompt(ts.T(), result, actionSubmitOTP)
	code := ts.fixture.awaitCode(ts.T(), user.email)

	done := submitCode(ts.T(), step, actionSubmitOTP, code)
	ts.Equal(flowStatusComplete, done.FlowStatus, "the code must pass the verify step")
	ts.fixture.requireNoEmail(ts.T(), "no other email may be sent")
}

// The SMS code goes to the signed-in user's stored number, not to a number in the request, and passes the verify
// step.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAnSMSCodeGoesToTheSignedInUsersStoredNumber() {
	user := ts.fixture.newUser(ts.T(), "sms_code")
	submitted := ts.fixture.uniqueMobile()

	result := ts.start(ts.smsCodeFlow, user, map[string]string{mobileAttribute: submitted})
	step := requireCodePrompt(ts.T(), result, actionSubmitOTP)
	message := ts.sms.awaitMessage(ts.T())
	ts.Contains(message.Message, user.mobile, "the SMS must go to the stored number")
	ts.NotContains(message.Message, submitted, "the SMS must not go to the submitted number")

	done := submitCode(ts.T(), step, actionSubmitOTP, message.OTP)
	ts.Equal(flowStatusComplete, done.FlowStatus, "the code must pass the verify step")
}

// A signed-in user with no stored email gets no code, even after a password step signed them in in the flow and
// the request names an address.
func (ts *SelfFlowAuthenticatorsTestSuite) TestNoCodeGoesToAnAddressInTheRequest() {
	user := ts.newUserWithoutEmail("no_email")

	step := ts.start(ts.passwordThenEmailFlow, user, map[string]string{emailAttribute: otherAddress(user)}).Step
	ts.Require().Equal(flowStatusIncomplete, step.FlowStatus, "the flow must ask for the password")
	result := continueRaw(ts.T(), step, actionSubmitPassword,
		map[string]string{"password": user.password, emailAttribute: otherAddress(user)})

	ts.Equal(flowStatusError, result.Step.FlowStatus, "the send must fail without a stored address: %s",
		result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeEmailRecipientMissing, result.Step.Error.Code)
	ts.fixture.requireNoEmail(ts.T(), "nothing may be sent to the address in the request")
}

// The passkey step of a self flow challenges the signed-in user, not a user an input names, on the gate host with
// the deployment's origins: another user's passkey fails the step, and the retry challenges the signed-in user again
// and passes with that user's own passkey.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAPasskeyStepChecksTheSignedInUsersPasskey() {
	user := ts.fixture.newUser(ts.T(), "passkey_user")
	other := ts.fixture.newUser(ts.T(), "passkey_other")
	userKey, userHandle := ts.registerPasskey(user)
	otherKey, otherHandle := ts.registerPasskey(other)

	step := ts.start(ts.passkeyFlow, user, map[string]string{"username": other.username}).Step
	challenge, allowed := passkeyChallenge(ts.T(), step)
	ts.Equal([]string{userKey.CredentialID()}, allowed, "the challenge must name only the signed-in user's passkey")
	result := ts.submitAssertion(step, challenge, otherKey, otherHandle)
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus, "another user's passkey must not pass: %s",
		result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeInvalidPasskey, result.Step.Error.Code)
	ts.NotContains(result.Step.Data.AdditionalData, "passkeyChallenge", "the failure must lead to the retry prompt")

	firstChallenge := challenge
	result = continueRaw(ts.T(), result.Step, actionRetryPasskey, nil)
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus, "the retry must ask for a passkey: %s",
		result.Body)
	challenge, allowed = passkeyChallenge(ts.T(), result.Step)
	ts.NotEqual(firstChallenge, challenge, "the retry must issue a new challenge")
	ts.Equal([]string{userKey.CredentialID()}, allowed, "the retry must challenge only the signed-in user's passkey")
	result = ts.submitAssertion(result.Step, challenge, userKey, userHandle)
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "the user's own passkey must pass: %s", result.Body)
}

// registerPasskey enrols a passkey for the user on the gate host and returns it with its user handle.
func (ts *SelfFlowAuthenticatorsTestSuite) registerPasskey(u testUser) (*testutils.VirtualAuthenticator, string) {
	ts.T().Helper()

	assertion, err := testutils.ObtainAuthAssertion(u.username, u.password)
	ts.Require().NoError(err, "the user must sign in to enrol a passkey")
	authenticator, userHandle, err := testutils.RegisterPasskeyCredential(u.id, selfPasskeyRPID, selfPasskeyRPName,
		testServerURL, assertion)
	ts.Require().NoError(err, "failed to enrol the passkey")
	return authenticator, userHandle
}

// submitAssertion signs the challenge with the authenticator and submits it at the step.
func (ts *SelfFlowAuthenticatorsTestSuite) submitAssertion(step *common.FlowStep, challenge string,
	authenticator *testutils.VirtualAuthenticator, userHandle string) *common.FlowExecutionResult {
	ts.T().Helper()

	credentialID, clientDataJSON, authenticatorData, signature, err :=
		authenticator.CreateAssertionResponse(challenge, true)
	ts.Require().NoError(err, "failed to sign the passkey challenge")
	return continueRaw(ts.T(), step, actionSubmitAssertion, map[string]string{
		"credentialId": credentialID, "clientDataJSON": clientDataJSON, "authenticatorData": authenticatorData,
		"signature": signature, "userHandle": userHandle,
	})
}

// An authenticator app step in a self flow checks the signed-in user's code with no other sign-in, refuses a
// wrong one, and sets an app up only after an earlier step of the flow signed the user in.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAnAuthenticatorAppStepChecksTheSignedInUsersCode() {
	user := ts.fixture.newUser(ts.T(), "totp_user")

	result := ts.start(ts.totpRegisterFlow, user, nil)
	ts.Equal(flowStatusError, result.Step.FlowStatus, "setting an app up must need a sign-in: %s", result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeTOTPFirstFactorRequired, result.Step.Error.Code)

	step := ts.start(ts.totpEnrollFlow, user, nil).Step
	result = continueRaw(ts.T(), step, actionSubmitPassword, map[string]string{"password": user.password})
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus, "the QR code must be shown: %s", result.Body)
	setupKey := result.Step.Data.AdditionalData["totpSecret"]
	ts.Require().NotEmpty(setupKey, "the prompt must carry the setup key: %s", result.Body)
	enrollCode, err := testutils.TOTPCode(setupKey, time.Now())
	ts.Require().NoError(err)
	result = continueRaw(ts.T(), result.Step, actionEnrollTOTP, map[string]string{"totp": enrollCode})
	ts.Require().Equal(flowStatusComplete, result.Step.FlowStatus, "the app must be set up: %s", result.Body)

	step = ts.start(ts.totpVerifyFlow, user, nil).Step
	ts.Require().Equal(flowStatusIncomplete, step.FlowStatus, "the flow must ask for a code")
	wrong, err := testutils.WrongTOTPCode(setupKey, time.Now())
	ts.Require().NoError(err)
	result = continueRaw(ts.T(), step, actionSubmitTOTP, map[string]string{"totp": wrong})
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus, "a wrong code must not pass: %s", result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeInvalidTOTPCode, result.Step.Error.Code)

	code, err := testutils.UnusedTOTPCode(setupKey, enrollCode, 0)
	ts.Require().NoError(err)
	result = continueRaw(ts.T(), result.Step, actionSubmitTOTP, map[string]string{"totp": code})
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "the user's own code must pass: %s", result.Body)
}

// A magic link step in a self flow generates the link for the signed-in user and sends it to the stored address,
// also when the request names another user's address.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAMagicLinkGoesToTheSignedInUser() {
	user := ts.fixture.newUser(ts.T(), "magic_link_user")
	other := ts.fixture.newUser(ts.T(), "magic_link_other")

	result := ts.start(ts.magicLinkFlow, user, map[string]string{emailAttribute: other.email})
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "the link must be sent: %s", result.Body)
	email := ts.fixture.awaitEmailTo(ts.T(), user.email)
	ts.Contains(email.Body, "http", "the email must carry the link")
}

// A magic link opened in the self flow that sent it passes for the signed-in user, and another user's link does not.
func (ts *SelfFlowAuthenticatorsTestSuite) TestAMagicLinkPassesOnlyForTheSignedInUser() {
	user := ts.fixture.newUser(ts.T(), "magic_verify_user")
	other := ts.fixture.newUser(ts.T(), "magic_verify_other")
	handle := ts.createSelfFlow("magic-link-verify", linearNodes(append(magicLinkNodes(ts.fixture.senderID),
		taskNode("verify_link", "MagicLinkExecutor", "verify"))...))
	begin := func(u testUser) (*common.FlowStep, string) {
		ts.fixture.smtp.ClearEmails()
		step := ts.start(handle, u, nil).Step
		ts.Require().Equal(flowStatusIncomplete, step.FlowStatus, "the flow must wait for the link: %+v", step)
		match := magicLinkToken.FindStringSubmatch(ts.fixture.awaitEmailTo(ts.T(), u.email).Body)
		ts.Require().Len(match, 2, "the email must carry the link's token")
		return step, match[1]
	}
	_, otherToken := begin(other)

	step, _ := begin(user)
	result := continueRaw(ts.T(), step, "", map[string]string{"token": otherToken})
	ts.Equal(flowStatusError, result.Step.FlowStatus, "another user's link must not pass: %s", result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeAuthFailed, result.Step.Error.Code)

	step, token := begin(user)
	result = continueRaw(ts.T(), step, "", map[string]string{"token": token})
	ts.Equal(flowStatusComplete, result.Step.FlowStatus, "the user's own link must pass: %s", result.Body)
}

// A password that checked the user is not taken as the new one: the prompt before Set Credentials still asks.
func (ts *SelfFlowAuthenticatorsTestSuite) TestACheckedPasswordDoesNotAnswerTheNewPasswordPrompt() {
	user := ts.fixture.newUser(ts.T(), "change_password")
	prompt := promptNode("prompt_new_password", actionSaveNewPassword)
	newPassword := []map[string]interface{}{{"ref": "input_new_password", "identifier": "password",
		"type": "PASSWORD_INPUT", "required": true}}
	prompt["prompts"].([]map[string]interface{})[0]["inputs"] = newPassword
	save := taskNode("set_credential", "CredentialSetter", "")
	save["executor"].(map[string]interface{})["inputs"] = newPassword
	handle := ts.createSelfFlow("change-password", linearNodes(append(passwordNodes(), prompt, save)...))

	step := ts.start(handle, user, nil).Step
	result := continueRaw(ts.T(), step, actionSubmitPassword, map[string]string{"password": user.password})
	ts.Require().Equal(flowStatusIncomplete, result.Step.FlowStatus, "the new password must be asked for: %s",
		result.Body)
	changed := "Changed@Pass-456"
	result = continueRaw(ts.T(), result.Step, actionSaveNewPassword, map[string]string{"password": changed})
	ts.Require().Equal(flowStatusComplete, result.Step.FlowStatus, "the new password must be saved: %s", result.Body)

	_, err := testutils.ObtainAuthAssertion(user.username, changed)
	ts.Require().NoError(err, "the new password must sign the user in")
}

// A registration flow a self flow calls creates no user.
func (ts *SelfFlowAuthenticatorsTestSuite) TestACalledRegistrationFlowCreatesNoUser() {
	user := ts.fixture.newUser(ts.T(), "calls_registration")
	// A self flow runs for no application, so the type step fails and its onFailure leads to the prompt.
	resolveType := taskNode("user_type", "UserTypeResolver", "")
	resolveType["onFailure"] = "prompt_username"
	resolveType["onSuccess"] = "provision"
	calleeID := createFlow(ts.T(), testutils.Flow{
		Name:     "Self Flow Authenticators Called Registration",
		FlowType: "REGISTRATION",
		Handle:   "self-authenticators-registration-" + ts.fixture.suffix,
		Nodes: linearNodes(resolveType, promptNode("prompt_username", actionSubmitUsername, "username"),
			taskNode("provision", "ProvisioningExecutor", "")),
	})
	handle := ts.createSelfFlow("calls-registration", linearNodes(callNode("call_registration", calleeID)))

	username := "newcomer_" + ts.fixture.suffix
	step := ts.start(handle, user, nil).Step
	result := continueRaw(ts.T(), step, actionSubmitUsername, map[string]string{"username": username})
	ts.Equal(flowStatusError, result.Step.FlowStatus, "no user must be created: %s", result.Body)
	ts.Require().NotNil(result.Step.Error)
	ts.Equal(errCodeProvisioningFailed, result.Step.Error.Code)
	ts.Equal(1, ts.countUsersNamed(user.username), "the lookup must find a user who exists")
	ts.Zero(ts.countUsersNamed(username), "no user must be created")
}

// countUsersNamed returns how many users have the username.
func (ts *SelfFlowAuthenticatorsTestSuite) countUsersNamed(username string) int {
	ts.T().Helper()

	resp, err := testutils.GetHTTPClient().Get(testServerURL + "/users?filter=" +
		url.QueryEscape(`username eq "`+username+`"`))
	ts.Require().NoError(err)
	defer func() { _ = resp.Body.Close() }()
	ts.Require().Equal(http.StatusOK, resp.StatusCode)
	var list struct {
		TotalResults int `json:"totalResults"`
	}
	ts.Require().NoError(json.NewDecoder(resp.Body).Decode(&list))
	return list.TotalResults
}

// newUserWithoutEmail creates a user of the fixture's type with a password and a mobile number and no email.
func (ts *SelfFlowAuthenticatorsTestSuite) newUserWithoutEmail(name string) testUser {
	u := ts.fixture.newUser(ts.T(), name)
	ts.fixture.adminUpdate(ts.T(), u, ts.fixture.userType,
		map[string]interface{}{"username": u.username, mobileAttribute: u.mobile})
	u.email = ""
	return u
}

// passwordNodes ask for the password and check it.
func passwordNodes() []map[string]interface{} {
	prompt := map[string]interface{}{
		"id":   "prompt_password",
		"type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"inputs": []map[string]interface{}{{"ref": "input_password", "identifier": "password",
				"type": "PASSWORD_INPUT", "required": true}},
			"action": map[string]interface{}{"ref": actionSubmitPassword},
		}},
	}
	authenticate := taskNode("authenticate", "CredentialsAuthExecutor", "")
	authenticate["executor"].(map[string]interface{})["inputs"] = []map[string]interface{}{
		{"ref": "input_username", "identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"ref": "input_password", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
	}
	return []map[string]interface{}{prompt, authenticate}
}

// totpNodes run an authenticator app step in mode, asking for the code through action until it passes.
func totpNodes(mode, action string) []map[string]interface{} {
	step := taskNode("totp_"+mode, "TOTPAuthExecutor", mode)
	step["onIncomplete"] = "prompt_totp"
	step["onSuccess"] = "end"
	prompt := map[string]interface{}{
		"id":   "prompt_totp",
		"type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"inputs": []map[string]interface{}{{"ref": "input_totp", "identifier": "totp", "type": "OTP_INPUT",
				"required": true}},
			"action": map[string]interface{}{"ref": action, "nextNode": "totp_" + mode},
		}},
	}
	return []map[string]interface{}{step, prompt}
}

// magicLinkToken finds the token in the link of a magic link email.
var magicLinkToken = regexp.MustCompile(`[?&;]token=([A-Za-z0-9_.-]+)`)

// magicLinkNodes generate a magic link and email it.
func magicLinkNodes(senderID string) []map[string]interface{} {
	generate := taskNode("generate_link", "MagicLinkExecutor", "generate")
	send := taskNode("send_link", "EmailExecutor", "send")
	send["properties"] = map[string]interface{}{"senderId": senderID, "emailTemplate": "magic-link"}
	send["executor"].(map[string]interface{})["inputs"] = []map[string]interface{}{
		{"identifier": emailAttribute, "type": "EMAIL_INPUT", "required": true}}
	return []map[string]interface{}{generate, send}
}

// passkeyNodes issue a passkey challenge with no relying party of their own and check the signed answer. A failed
// passkey goes to a prompt that leads back through the challenge, as the Console's templates do.
func passkeyNodes() []map[string]interface{} {
	challenge := taskNode("passkey_challenge", "PasskeyAuthExecutor", "challenge")
	challenge["properties"] = map[string]interface{}{"relyingPartyName": selfPasskeyRPName}
	inputs := []map[string]interface{}{}
	for _, identifier := range []string{"credentialId", "clientDataJSON", "authenticatorData", "signature"} {
		inputs = append(inputs, map[string]interface{}{"ref": "input_" + identifier, "identifier": identifier,
			"type": "TEXT_INPUT", "required": true})
	}
	inputs = append(inputs, map[string]interface{}{"ref": "input_userHandle", "identifier": "userHandle",
		"type": "TEXT_INPUT", "required": false})
	prompt := map[string]interface{}{
		"id":   "prompt_assertion",
		"type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"inputs": inputs,
			"action": map[string]interface{}{"ref": actionSubmitAssertion},
		}},
	}
	verify := taskNode("passkey_verify", "PasskeyAuthExecutor", "verify")
	verify["onSuccess"] = "end"
	verify["onFailure"] = "prompt_passkey_retry"
	retry := map[string]interface{}{
		"id":   "prompt_passkey_retry",
		"type": "PROMPT",
		"prompts": []map[string]interface{}{{
			"action": map[string]interface{}{"ref": actionRetryPasskey, "nextNode": "passkey_challenge"},
		}},
	}
	return []map[string]interface{}{challenge, prompt, verify, retry}
}

// passkeyChallenge reads the challenge a passkey step issued and the credential IDs it allows.
func passkeyChallenge(t *testing.T, step *common.FlowStep) (string, []string) {
	t.Helper()

	raw, ok := step.Data.AdditionalData["passkeyChallenge"]
	if !ok {
		t.Fatalf("the step must issue a passkey challenge: %+v", step)
	}
	var options struct {
		Challenge        string `json:"challenge"`
		AllowCredentials []struct {
			ID string `json:"id"`
		} `json:"allowCredentials"`
		RPID string `json:"rpId"`
	}
	if err := json.Unmarshal([]byte(raw), &options); err != nil {
		t.Fatalf("unreadable passkey challenge: %v", err)
	}
	if options.RPID != selfPasskeyRPID {
		t.Fatalf("the challenge must be for the gate host %q, got %q", selfPasskeyRPID, options.RPID)
	}
	allowed := make([]string, 0, len(options.AllowCredentials))
	for _, credential := range options.AllowCredentials {
		allowed = append(allowed, strings.TrimRight(credential.ID, "="))
	}
	return options.Challenge, allowed
}
