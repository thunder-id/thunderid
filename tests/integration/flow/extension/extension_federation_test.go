// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package extension

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	extensionFederationExecutorName = "ExtensionFederationExecutor"
	customIdentityProviderPath      = "/connections/custom-identity-provider"

	fedNode = "ext_fed"
	// fedStartEndpoint and fedConfirmEndpoint are the mock service endpoints of the connection's initiate URL
	// and URL. Neither request names a node, so the mock answers each by its endpoint.
	fedStartEndpoint   = "fed_start"
	fedConfirmEndpoint = "fed_confirm"

	fedServicePageURL    = "https://idp.example.com/sign-in?session=ext-fed-1"
	fedReturnCode        = "ext-fed-return-code"
	fedFederatedUsername = "ext-fed-federated-user"
	fedLocalUsername     = "extfeduser"
	fedLocalPassword     = "ExtFedPass123!"
)

// fedRedirectAnswer is the service's answer to the start call: where to send the browser.
var fedRedirectAnswer = okAnswer(`{"actionStatus":"INCOMPLETE","redirectUrl":"` + fedServicePageURL + `"}`)

var (
	fedOU = testutils.OrganizationUnit{
		Handle:      "ext-fed-ou",
		Name:        "Extension Federation Test OU",
		Description: "OU for sign-in through an Identity Provider (Custom) connection",
	}

	fedUserType = testutils.UserType{
		Handle:                "ext_fed_person",
		DisplayName:           "Extension Federation Test Person",
		AllowSelfRegistration: true,
		Schema: map[string]interface{}{
			"username":   map[string]interface{}{"type": "string", "unique": true},
			"email":      map[string]interface{}{"type": "string"},
			"given_name": map[string]interface{}{"type": "string"},
			"password":   map[string]interface{}{"type": "string", "credential": true},
		},
	}

	fedUser = testutils.User{
		Type: "ext_fed_person",
		Attributes: json.RawMessage(`{
			"username": "` + fedLocalUsername + `",
			"password": "` + fedLocalPassword + `",
			"email": "extfeduser@example.com"
		}`),
	}

	fedApp = testutils.Application{
		Name:                      "Extension Federation Test Application",
		Description:               "Application signed in to through an Identity Provider (Custom) connection",
		IsRegistrationFlowEnabled: false,
		ClientID:                  "ext_fed_client",
		ClientSecret:              "ext_fed_secret",
		RedirectURIs:              []string{"http://localhost:3000/callback"},
		AllowedUserTypes:          []string{"ext_fed_person"},
	}
)

// ExtensionFederationTestSuite covers the extension federation executor and its Identity Provider (Custom)
// connection: the start call to the initiate URL and the browser redirect it answers with, the confirm call to
// the URL once the browser returns with a code, signing the verified user in, and the answers the contract
// refuses on each call.
type ExtensionFederationTestSuite struct {
	suite.Suite
	service      *mockService
	fixtures     *identityFixtures
	connectionID string
}

func TestExtensionFederationTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionFederationTestSuite))
}

func (ts *ExtensionFederationTestSuite) SetupSuite() {
	ts.service = newMockService(seedValues{})
	ts.fixtures = createIdentityFixtures(&ts.Suite, fedOU, fedUserType, fedUser)

	status, body := apiRequest(&ts.Suite, http.MethodPost, customIdentityProviderPath, map[string]interface{}{
		"name":        "ext-fed-connection",
		"ouId":        ts.fixtures.ouID,
		"initiateUrl": ts.service.endpointURL(fedStartEndpoint),
		"url":         ts.service.endpointURL(fedConfirmEndpoint),
		"timeoutMs":   5000,
		"attributeConfiguration": testutils.AttributeConfiguration{
			UserTypeResolution: &testutils.UserTypeResolution{Default: fedUserType.Handle},
			UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
				UserType: fedUserType.Handle,
				Attributes: []testutils.AttributeMapping{
					{ExternalAttribute: "username", LocalAttribute: "username"},
					{ExternalAttribute: "email", LocalAttribute: "email"},
					{ExternalAttribute: "given_name", LocalAttribute: "given_name"},
				},
			}},
			AccountLinking: &testutils.AccountLinking{Attributes: []string{"username"}},
		},
	})
	ts.Require().Equal(http.StatusCreated, status, "Failed to create the Identity Provider (Custom) connection: %s",
		string(body))
	var created map[string]interface{}
	ts.Require().NoError(json.Unmarshal(body, &created), "Failed to decode the created connection")
	ts.connectionID, _ = created["id"].(string)
	ts.Require().NotEmpty(ts.connectionID, "The created connection should have an ID")

	flowID, err := testutils.CreateFlow(ts.signInOnlyFlow("ext_fed_bootstrap_flow"))
	ts.Require().NoError(err, "Failed to create the bootstrap flow")
	ts.fixtures.createApplication(&ts.Suite, fedApp, flowID)
}

func (ts *ExtensionFederationTestSuite) TearDownSuite() {
	ts.fixtures.deleteApplication(&ts.Suite)
	if ts.fixtures != nil && ts.fixtures.authFlowID != "" {
		if err := testutils.DeleteFlow(ts.fixtures.authFlowID); err != nil {
			ts.T().Logf("Failed to delete the bootstrap flow: %v", err)
		}
	}
	if ts.connectionID != "" {
		if status, body := apiRequest(&ts.Suite, http.MethodDelete,
			customIdentityProviderPath+"/"+ts.connectionID, nil); status != http.StatusNoContent {
			ts.T().Logf("Failed to delete the Identity Provider (Custom) connection: %d %s", status, string(body))
		}
	}
	ts.fixtures.deleteIdentities(&ts.Suite)
	if ts.service != nil {
		ts.service.close()
	}
}

func (ts *ExtensionFederationTestSuite) SetupTest() {
	ts.service.reset()
}

func (ts *ExtensionFederationTestSuite) fedStep(properties map[string]interface{},
	routes map[string]string) map[string]interface{} {
	props := map[string]interface{}{"connectionId": ts.connectionID}
	for key, value := range properties {
		props[key] = value
	}
	node := extensionNode(fedNode, props, routes)
	node["executor"] = map[string]interface{}{"name": extensionFederationExecutorName}
	return node
}

// signInOnlyFlow signs in whoever the connection resolves and provisions no one:
//
//	start -> ext_fed -> auth_assert -> end
func (ts *ExtensionFederationTestSuite) signInOnlyFlow(handle string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Federation Sign In Only Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			startNode(fedNode),
			ts.fedStep(nil, map[string]string{"onSuccess": "auth_assert"}),
			authAssertNode(),
			endNode(),
		},
	}
}

// federatedFlow is for users who may not exist yet:
//
//	start -> ext_fed (allowAuthenticationWithoutLocalUser) -> provision -> auth_assert -> end
func (ts *ExtensionFederationTestSuite) federatedFlow(handle string) testutils.Flow {
	return testutils.Flow{
		Name:     "Extension Federation Federated Flow " + handle,
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			startNode(fedNode),
			ts.fedStep(map[string]interface{}{"allowAuthenticationWithoutLocalUser": true},
				map[string]string{"onSuccess": "provision"}),
			{
				"id":        "provision",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "ProvisioningExecutor"},
				"onSuccess": "auth_assert",
			},
			authAssertNode(),
			endNode(),
		},
	}
}

func (ts *ExtensionFederationTestSuite) useFlow(flow testutils.Flow) {
	ts.T().Helper()
	ts.fixtures.bindFlow(&ts.Suite, createTestFlow(&ts.Suite, flow))
}

// startAtServicePage starts the flow and checks that the start call sent the browser to the service's page and
// carried exactly the start request.
func (ts *ExtensionFederationTestSuite) startAtServicePage() *common.FlowStep {
	ts.T().Helper()
	step, raw := initiate(&ts.Suite, ts.fixtures.appID)
	ts.Require().Equal("REDIRECTION", step.Type, "The service's redirect should reach the browser: %s", raw)
	ts.Require().Equal(fedServicePageURL, step.Data.RedirectURL, "The browser should go to the service's page")
	ts.Empty(step.Assertion, "No one is signed in before the service verifies a user")
	ts.Require().NotEmpty(step.ExecutionID, "The redirect step should carry the execution ID")

	starts := ts.service.callsTo(fedStartEndpoint)
	ts.Require().Len(starts, 1, "The flow should call the initiate URL once")
	assertExactBody(&ts.Suite, starts[0], map[string]interface{}{
		"version":     extensionContractVersion,
		"application": map[string]interface{}{"id": ts.fixtures.appID},
		"executionId": step.ExecutionID,
	}, "Start request")
	ts.Empty(ts.service.callsTo(fedConfirmEndpoint), "The URL is called only once the browser returns")
	return step
}

// returnWithCode resumes the flow with the code the browser brought back, and checks that the confirm call
// carried exactly the confirm request.
func (ts *ExtensionFederationTestSuite) returnWithCode(step *common.FlowStep) (*common.FlowStep, string) {
	ts.T().Helper()
	result, raw := submit(&ts.Suite, step, map[string]string{codeInput: fedReturnCode}, "")

	confirms := ts.service.callsTo(fedConfirmEndpoint)
	ts.Require().Len(confirms, 1, "The return should call the URL once: %s", raw)
	assertExactBody(&ts.Suite, confirms[0], map[string]interface{}{
		"version":     extensionContractVersion,
		"executionId": step.ExecutionID,
		"code":        fedReturnCode,
	}, "Confirm request")
	ts.Len(ts.service.callsTo(fedStartEndpoint), 1, "The return must not start the sign-in again")
	return result, raw
}

// assertEndedWith checks the flow ended in error with code and message and signed no one in.
func (ts *ExtensionFederationTestSuite) assertEndedWith(result *common.FlowStep, raw, code, message string) {
	ts.T().Helper()
	ts.Empty(result.Assertion, "No one is signed in: %s", raw)
	ts.Equal("ERROR", result.FlowStatus, "The flow should end in error: %s", raw)
	ts.Require().NotNil(result.Error, "The flow should report the step's error: %s", raw)
	ts.Equal(code, result.Error.Code, "The flow should end with the step's error code")
	ts.Equal(message, result.Error.Message.DefaultValue, "The flow should end with the step's error message")
}

func (ts *ExtensionFederationTestSuite) TestRedirectThenCodeSignsInTheKnownUser() {
	ts.useFlow(ts.signInOnlyFlow("ext_fed_known_user_flow"))
	ts.service.answer(fedStartEndpoint, fedRedirectAnswer)
	ts.service.answer(fedConfirmEndpoint, verifiedAnswer("ext-fed-sub-known", fedLocalUsername))

	result, raw := ts.returnWithCode(ts.startAtServicePage())

	ts.fixtures.assertSignedIn(&ts.Suite, result, raw)
}

func (ts *ExtensionFederationTestSuite) TestFirstSignInProvisionsTheVerifiedUser() {
	ts.useFlow(ts.federatedFlow("ext_fed_federated_flow"))
	deleteUserOnCleanup(&ts.Suite, fedFederatedUsername)
	ts.service.answer(fedStartEndpoint, fedRedirectAnswer)
	ts.service.answer(fedConfirmEndpoint, verifiedAnswer("ext-fed-sub-new", fedFederatedUsername))

	result, raw := ts.returnWithCode(ts.startAtServicePage())

	ts.Require().Equal("COMPLETE", result.FlowStatus, "The return should provision and sign the user in: %s", raw)
	user, err := testutils.FindUserByAttribute("username", fedFederatedUsername)
	ts.Require().NoError(err, "Failed to look up the provisioned user")
	ts.Require().NotNil(user, "The first sign-in should create the user")
	claims, err := testutils.DecodeJWT(result.Assertion)
	ts.Require().NoError(err, "The assertion should be a decodable JWT")
	ts.Equal(user.ID, claims.Sub, "The assertion should name the provisioned user")
	attrs, err := testutils.GetUserAttributes(*user)
	ts.Require().NoError(err, "Failed to read the provisioned user's attributes")
	ts.Equal(fedFederatedUsername+"@example.com", attrs["email"], "Mapped attributes are taken")
	ts.Equal("Peter", attrs["given_name"], "Mapped attributes are taken")
}

func (ts *ExtensionFederationTestSuite) TestFailedConfirmAnswerEndsTheFlow() {
	ts.useFlow(ts.signInOnlyFlow("ext_fed_failed_flow"))
	ts.service.answer(fedStartEndpoint, fedRedirectAnswer)
	ts.service.answer(fedConfirmEndpoint, okAnswer(`{"actionStatus":"FAILED","failureReason":"access_denied"}`))

	result, raw := ts.returnWithCode(ts.startAtServicePage())

	ts.assertEndedWith(result, raw, errCodeExtensionActionFailed, msgExtensionActionFailed)
	ts.Equal(map[string]string{"reason": "access_denied"}, result.Error.Description.Params,
		"failureReason should be the only param")
}

// Only the confirm call can sign a user in, and the start call must send the browser somewhere. An answer to the
// start call that does neither ends the flow with the generic call failure before any redirect.
func (ts *ExtensionFederationTestSuite) TestStartCallThatDoesNotRedirectIsAContractError() {
	ts.useFlow(ts.signInOnlyFlow("ext_fed_start_contract_flow"))
	for name, answer := range map[string]string{
		"Success": `{"actionStatus":"SUCCESS","authenticatedUser":{"subject":"ext-fed-sub-early",` +
			`"attributes":{"username":"` + fedLocalUsername + `"}}}`,
		"IncompleteWithoutURL":     `{"actionStatus":"INCOMPLETE"}`,
		"IncompleteWithNonHTTPURL": `{"actionStatus":"INCOMPLETE","redirectUrl":"javascript:alert(1)"}`,
	} {
		ts.Run(name, func() {
			ts.service.reset()
			ts.service.answer(fedStartEndpoint, okAnswer(answer))

			step, raw := initiate(&ts.Suite, ts.fixtures.appID)

			ts.NotEqual("REDIRECTION", step.Type, "The browser must not be redirected: %s", raw)
			ts.assertEndedWith(step, raw, errCodeExtensionCallFailed, msgExtensionCallFailed)
			ts.Len(ts.service.callsTo(fedStartEndpoint), 1, "The initiate URL should be called once")
			ts.Empty(ts.service.callsTo(fedConfirmEndpoint), "The URL must not be called without a return")
		})
	}
}

// The confirm call settles the sign-in: an INCOMPLETE answer to it, with or without a redirect URL, ends the
// flow with the generic call failure rather than sending the browser on again.
func (ts *ExtensionFederationTestSuite) TestIncompleteConfirmAnswerIsAContractError() {
	const secondPageURL = "https://idp.example.com/second-page"
	ts.useFlow(ts.signInOnlyFlow("ext_fed_confirm_contract_flow"))
	for name, answer := range map[string]string{
		"WithRedirectURL":    `{"actionStatus":"INCOMPLETE","redirectUrl":"` + secondPageURL + `"}`,
		"WithoutRedirectURL": `{"actionStatus":"INCOMPLETE"}`,
	} {
		ts.Run(name, func() {
			ts.service.reset()
			ts.service.answer(fedStartEndpoint, fedRedirectAnswer)
			ts.service.answer(fedConfirmEndpoint, okAnswer(answer))

			result, raw := ts.returnWithCode(ts.startAtServicePage())

			ts.NotEqual("REDIRECTION", result.Type, "The browser must not be redirected again: %s", raw)
			ts.NotContains(raw, secondPageURL, "The confirm answer's redirect URL must not reach the client")
			ts.assertEndedWith(result, raw, errCodeExtensionCallFailed, msgExtensionCallFailed)
		})
	}
}

// The service is reached only through the connection's two URLs, so a step that names the extension step's
// request-shaping properties is refused at save.
func (ts *ExtensionFederationTestSuite) TestFlowNamingAnUnsupportedPropertyIsRefusedAtSave() {
	for property, value := range map[string]interface{}{
		"inputKeys":       []string{"username"},
		"runtimeDataKeys": []string{"userID"},
		"responseKeys":    []string{"riskScore"},
		"maxAttempts":     3,
	} {
		ts.Run(property, func() {
			flow := testutils.Flow{
				Name:     "Extension Federation Unsupported " + property,
				FlowType: "AUTHENTICATION",
				Handle:   "ext_fed_unsupported_" + strings.ToLower(property),
				Nodes: []map[string]interface{}{
					startNode(fedNode),
					ts.fedStep(map[string]interface{}{property: value}, map[string]string{"onSuccess": "auth_assert"}),
					authAssertNode(),
					endNode(),
				},
			}

			assertRefusedAsUnsupportedProperty(&ts.Suite, flow, fedNode, extensionFederationExecutorName, property)
		})
	}
}
