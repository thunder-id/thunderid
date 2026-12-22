// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	signInLinkVCT          = "https://credentials.thunderid.local/SignInLinkTestCredential"
	signInLinkSubjectClaim = "national_id"
	signInLinkTaxIDClaim   = "tax_id"
	// signInLinkRefreshAction polls the verifier from the wallet wait view.
	signInLinkRefreshAction = "action_refresh"
	// holderPassword signs a local holder in, and proves their account when a wallet sign-in links to it.
	holderPassword = "Holder#Secret1"
)

var signInLinkTestOU = testutils.OrganizationUnit{
	Handle:      "openid4vp-sign-in-link-ou",
	Name:        "OpenID4VP Sign-in Link OU",
	Description: "Organization unit for OpenID4VP sign-in link testing",
}

// OpenID4VPSignInLinkTestSuite signs holders in through an OpenID4VP flow and checks that the link
// recorded on provisioning belongs to the credential issuer connection and names the subject claim.
type OpenID4VPSignInLinkTestSuite struct {
	suite.Suite
	wallet         *testutils.VPWallet
	otherWallet    *testutils.VPWallet
	ouID           string
	userTypeID     string
	userTypeHandle string

	issuerID       string
	otherIssuerID  string
	changingID     string
	mismatchID     string
	changingConn   testutils.VCIssuerConnection
	appA           string
	appBoth        string
	appChanging    string
	appMismatch    string
	appVerifyOnly  string
	linkingID      string
	appLinking     string
	appPassword    string
	pendingID      string
	pendingConn    testutils.VCIssuerConnection
	appPending     string
	definitionAID  string
	definitionVOID string

	definitionIDs []string
	issuerIDs     []string
	flowIDs       []string
	appIDs        []string
	userIDs       []string
}

func TestOpenID4VPSignInLinkTestSuite(t *testing.T) {
	suite.Run(t, new(OpenID4VPSignInLinkTestSuite))
}

func (ts *OpenID4VPSignInLinkTestSuite) SetupSuite() {
	var err error
	ts.wallet, err = testutils.NewVPWallet()
	ts.Require().NoError(err)
	ts.otherWallet, err = testutils.NewVPWalletForIssuer("https://second-sign-in-issuer.thunderid.local")
	ts.Require().NoError(err)

	ts.ouID, err = testutils.CreateOrganizationUnit(signInLinkTestOU)
	ts.Require().NoError(err, "create test OU")

	ts.userTypeHandle = "openid4vp-sign-in-link-holder"
	ts.userTypeID, err = testutils.CreateUserType(testutils.UserType{
		Handle:                ts.userTypeHandle,
		DisplayName:           "OpenID4VP Holder",
		OUID:                  ts.ouID,
		AllowSelfRegistration: true,
		Schema: map[string]interface{}{
			"username":             map[string]interface{}{"type": "string", "unique": true},
			"password":             map[string]interface{}{"type": "string", "credential": true},
			"given_name":           map[string]interface{}{"type": "string"},
			signInLinkSubjectClaim: map[string]interface{}{"type": "string"},
			signInLinkTaxIDClaim:   map[string]interface{}{"type": "string"},
		},
	})
	ts.Require().NoError(err, "create user type")

	ts.issuerID = ts.createIssuer(ts.wallet.Connection("sign-in-link-issuer", ts.ouID, signInLinkSubjectClaim))
	ts.otherIssuerID = ts.createIssuer(
		ts.otherWallet.Connection("sign-in-link-other-issuer", ts.ouID, signInLinkSubjectClaim))
	ts.changingConn = ts.wallet.Connection("sign-in-link-changing-issuer", ts.ouID, signInLinkSubjectClaim)
	ts.changingID = ts.createIssuer(ts.changingConn)
	mismatched := ts.wallet.Connection("sign-in-link-mismatched-issuer", ts.ouID, signInLinkSubjectClaim)
	mismatched.CredentialIssuer = "https://not-the-wallet.thunderid.local"
	ts.mismatchID = ts.createIssuer(mismatched)
	linking := ts.wallet.Connection("sign-in-link-linking-issuer", ts.ouID, signInLinkSubjectClaim)
	linking.AttributeConfiguration = map[string]any{
		"userTypeResolution": map[string]any{"default": ts.userTypeHandle},
		"userTypeAttributeMappings": []map[string]any{{
			"userType": ts.userTypeHandle,
			"attributes": []map[string]any{
				{"externalAttribute": signInLinkSubjectClaim, "localAttribute": signInLinkSubjectClaim},
			},
		}},
		"accountLinking": map[string]any{"attributes": []string{signInLinkSubjectClaim}},
	}
	ts.linkingID = ts.createIssuer(linking)
	ts.pendingConn = ts.wallet.Connection("sign-in-link-pending-issuer", ts.ouID, signInLinkSubjectClaim)
	ts.pendingID = ts.createIssuer(ts.pendingConn)

	ts.definitionAID = ts.createDefinition(ts.definition("sign_in_link_a", ts.issuerID))
	ts.createDefinition(ts.definition("sign_in_link_both", ts.issuerID, ts.otherIssuerID))
	ts.createDefinition(ts.definition("sign_in_link_changing", ts.changingID))
	ts.createDefinition(ts.definition("sign_in_link_mismatch", ts.mismatchID))
	verifyOnly := ts.definition("sign_in_link_verify_only", ts.issuerID)
	verifyOnly.MandatoryClaims = []string{"given_name"}
	verifyOnly.OptionalClaims = []string{signInLinkSubjectClaim, signInLinkTaxIDClaim}
	ts.definitionVOID = ts.createDefinition(verifyOnly)
	ts.createDefinition(ts.definition("sign_in_link_linking", ts.linkingID))
	ts.createDefinition(ts.definition("sign_in_link_pending", ts.pendingID))

	ts.appA = ts.createApp("sign_in_link_a")
	ts.appBoth = ts.createApp("sign_in_link_both")
	ts.appChanging = ts.createApp("sign_in_link_changing")
	ts.appMismatch = ts.createApp("sign_in_link_mismatch")
	ts.appVerifyOnly = ts.createApp("sign_in_link_verify_only")
	ts.appPending = ts.createApp("sign_in_link_pending")
	ts.appLinking = ts.createAppWithFlow("sign_in_link_linking", linkingFlow("sign_in_link_linking"))
	ts.appPassword = ts.createAppWithFlow("sign_in_link_password", passwordThenWalletFlow("sign_in_link_linking"))
}

func (ts *OpenID4VPSignInLinkTestSuite) TearDownSuite() {
	if err := testutils.CleanupUsers(ts.userIDs); err != nil {
		ts.T().Logf("Failed to clean up users: %v", err)
	}
	for _, id := range ts.appIDs {
		if err := testutils.DeleteApplication(id); err != nil {
			ts.T().Logf("Failed to delete application %s: %v", id, err)
		}
	}
	for _, id := range ts.flowIDs {
		if err := testutils.DeleteFlow(id); err != nil {
			ts.T().Logf("Failed to delete flow %s: %v", id, err)
		}
	}
	for _, id := range ts.definitionIDs {
		if err := testutils.DeletePresentationDefinition(id); err != nil {
			ts.T().Logf("Failed to delete presentation definition %s: %v", id, err)
		}
	}
	for _, id := range ts.issuerIDs {
		if err := testutils.DeleteVCIssuerConnection(id); err != nil {
			ts.T().Logf("Failed to delete credential issuer connection %s: %v", id, err)
		}
	}
	if ts.userTypeID != "" {
		if err := testutils.DeleteUserType(ts.userTypeID); err != nil {
			ts.T().Logf("Failed to delete user type: %v", err)
		}
	}
	if ts.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(ts.ouID); err != nil {
			ts.T().Logf("Failed to delete test organization unit: %v", err)
		}
	}
}

func (ts *OpenID4VPSignInLinkTestSuite) createIssuer(conn testutils.VCIssuerConnection) string {
	id, err := testutils.CreateVCIssuerConnection(conn)
	ts.Require().NoError(err, "create credential issuer connection %s", conn.Name)
	ts.issuerIDs = append(ts.issuerIDs, id)
	return id
}

// definition returns a definition that trusts the issuers and identifies the holder by the national_id claim, which
// is mandatory.
func (ts *OpenID4VPSignInLinkTestSuite) definition(
	handle string, issuerIDs ...string,
) testutils.PresentationDefinition {
	return testutils.PresentationDefinition{
		Handle:          handle,
		OUID:            ts.ouID,
		Name:            "Sign-in Link Test Presentation",
		VCT:             signInLinkVCT,
		Format:          "dc+sd-jwt",
		MandatoryClaims: []string{"given_name", signInLinkSubjectClaim, signInLinkTaxIDClaim},
		TrustedIssuers:  issuerIDs,
	}
}

func (ts *OpenID4VPSignInLinkTestSuite) createDefinition(def testutils.PresentationDefinition) string {
	id, err := testutils.CreatePresentationDefinition(def)
	ts.Require().NoError(err, "create presentation definition %s", def.Handle)
	ts.definitionIDs = append(ts.definitionIDs, id)
	return id
}

// createApp creates an application whose sign-in flow verifies a presentation for definitionHandle and
// provisions an unknown holder.
func (ts *OpenID4VPSignInLinkTestSuite) createApp(definitionHandle string) string {
	nodes := append([]map[string]interface{}{{"id": "start", "type": "START", "onSuccess": "verify_presentation"}},
		walletNodes(definitionHandle, "provision_user", true)...)
	nodes = append(nodes,
		map[string]interface{}{
			"id":   "provision_user",
			"type": "TASK_EXECUTION",
			"condition": map[string]interface{}{
				"key":    "{{ctx(userEligibleForProvisioning)}}",
				"value":  "true",
				"onSkip": "auth_assert",
			},
			"executor":  map[string]interface{}{"name": "ProvisioningExecutor"},
			"onSuccess": "auth_assert",
		},
		authAssertNode, endNode)
	return ts.createAppWithFlow(definitionHandle, testutils.Flow{
		Name:     "OpenID4VP Sign-in Link Flow " + definitionHandle,
		FlowType: "AUTHENTICATION",
		Handle:   "flow_" + definitionHandle,
		Nodes:    nodes,
	})
}

var (
	authAssertNode = map[string]interface{}{
		"id":        "auth_assert",
		"type":      "TASK_EXECUTION",
		"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
		"onSuccess": "end",
	}
	endNode = map[string]interface{}{"id": "end", "type": "END"}
)

// walletNodes verifies a presentation for definitionHandle, waiting on the wallet until it answers, and then
// goes to onSuccess.
func walletNodes(definitionHandle, onSuccess string, provisionUnknown bool) []map[string]interface{} {
	properties := map[string]interface{}{"presentation_definition_id": definitionHandle}
	if provisionUnknown {
		properties["allowAuthenticationWithoutLocalUser"] = true
	}
	return []map[string]interface{}{
		{
			"id":           "verify_presentation",
			"type":         "TASK_EXECUTION",
			"properties":   properties,
			"executor":     map[string]interface{}{"name": "OpenID4VPVerifyExecutor"},
			"onSuccess":    onSuccess,
			"onIncomplete": "wait_for_wallet",
		},
		{
			"id":   "wait_for_wallet",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{"action": map[string]interface{}{"ref": signInLinkRefreshAction, "nextNode": "verify_presentation"}},
			},
		},
	}
}

// credentialNodes ask for a username and password and sign that user in, then go to onSuccess.
func credentialNodes(promptID, onSuccess string) []map[string]interface{} {
	inputs := []map[string]interface{}{
		{"identifier": "username", "type": "TEXT_INPUT", "required": true},
		{"identifier": "password", "type": "PASSWORD_INPUT", "required": true},
	}
	return []map[string]interface{}{
		{
			"id":   promptID,
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{"inputs": inputs, "action": map[string]interface{}{
					"ref": common.VerifyPasswordAction, "nextNode": promptID + "_auth"}},
			},
		},
		{
			"id":           promptID + "_auth",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "CredentialsAuthExecutor", "inputs": inputs},
			"onSuccess":    onSuccess,
			"onIncomplete": promptID,
		},
	}
}

// linkingFlow signs a holder in with a wallet and, when the connection's linking attributes match a local
// account, offers it and links the holder once they prove it with its password.
func linkingFlow(definitionHandle string) testutils.Flow {
	nodes := append([]map[string]interface{}{{"id": "start", "type": "START", "onSuccess": "verify_presentation"}},
		walletNodes(definitionHandle, "linking", false)...)
	nodes = append(nodes,
		map[string]interface{}{
			"id":           "linking",
			"type":         "TASK_EXECUTION",
			"executor":     map[string]interface{}{"name": "AccountLinkingExecutor"},
			"onSuccess":    "auth_assert",
			"onIncomplete": "linking_prompt",
		},
		map[string]interface{}{
			"id":   "linking_prompt",
			"type": "PROMPT",
			"prompts": []map[string]interface{}{
				{"action": map[string]interface{}{
					"ref": common.LinkAccountAction, "type": "CONFIRM", "nextNode": "verify_account"}},
				{"action": map[string]interface{}{
					"ref": common.SeparateAccountAction, "type": "REJECT", "nextNode": "linking"}},
			},
		})
	nodes = append(nodes, credentialNodes("verify_account", "linking")...)
	nodes = append(nodes, authAssertNode, endNode)
	return testutils.Flow{
		Name:     "OpenID4VP Linking Flow " + definitionHandle,
		FlowType: "AUTHENTICATION",
		Handle:   "flow_linking_" + definitionHandle,
		Nodes:    nodes,
	}
}

// passwordThenWalletFlow signs a local user in with a password and then has them present a credential.
func passwordThenWalletFlow(definitionHandle string) testutils.Flow {
	nodes := append([]map[string]interface{}{{"id": "start", "type": "START", "onSuccess": "sign_in"}},
		credentialNodes("sign_in", "verify_presentation")...)
	nodes = append(nodes, walletNodes(definitionHandle, "auth_assert", false)...)
	nodes = append(nodes, authAssertNode, endNode)
	return testutils.Flow{
		Name:     "OpenID4VP Password Then Wallet Flow " + definitionHandle,
		FlowType: "AUTHENTICATION",
		Handle:   "flow_password_" + definitionHandle,
		Nodes:    nodes,
	}
}

// createAppWithFlow creates an application in the test OU that signs the suite's holders in with flow.
func (ts *OpenID4VPSignInLinkTestSuite) createAppWithFlow(name string, flow testutils.Flow) string {
	flowID, err := testutils.CreateFlow(flow)
	ts.Require().NoError(err, "create flow for %s", name)
	ts.flowIDs = append(ts.flowIDs, flowID)

	clientID := "openid4vp_" + name + "_client"
	appID, err := testutils.CreateApplication(testutils.Application{
		OUID:             ts.ouID,
		Name:             "OpenID4VP " + name,
		ClientID:         clientID,
		ClientSecret:     clientID + "_secret",
		RedirectURIs:     []string{"http://localhost:3000/callback"},
		AllowedUserTypes: []string{ts.userTypeHandle},
		AuthFlowID:       flowID,
	})
	ts.Require().NoError(err, "create application for %s", name)
	ts.appIDs = append(ts.appIDs, appID)
	return appID
}

// presentAt starts appID's sign-in flow, has wallet present a credential that identifies the holder by nationalID
// and taxID, and returns the HTTP status of the presentation and the flow step that follows it.
func (ts *OpenID4VPSignInLinkTestSuite) presentAt(
	appID string, wallet *testutils.VPWallet, nationalID, taxID string,
) (int, *common.FlowStep) {
	step, err := common.InitiateAuthenticationFlow(appID, false, nil, "")
	ts.Require().NoError(err, "initiate sign-in")
	return ts.present(step, wallet, holderClaims(nationalID, taxID))
}

// holderClaims is the credential of the holder nationalID and taxID identify.
func holderClaims(nationalID, taxID any) map[string]any {
	return map[string]any{"given_name": "Ada", signInLinkSubjectClaim: nationalID, signInLinkTaxIDClaim: taxID}
}

// present has wallet answer the request step hands out with a credential carrying claims, and returns the HTTP
// status of the presentation and the flow step after the wallet wait view.
func (ts *OpenID4VPSignInLinkTestSuite) present(
	step *common.FlowStep, wallet *testutils.VPWallet, claims map[string]any,
) (int, *common.FlowStep) {
	requestURI := step.Data.AdditionalData["openid4vpRequestUri"]
	ts.Require().NotEmptyf(requestURI, "flow did not hand out a request URI: %+v", step)
	parsed, err := url.Parse(requestURI)
	ts.Require().NoError(err)
	state := parsed.Query().Get("state")
	ts.Require().NotEmpty(state, "request URI carries no state")

	_, jar, _, err := testutils.FetchVPRequestObject(state)
	ts.Require().NoError(err)
	req, err := testutils.ParseVPRequestObject(jar)
	ts.Require().NoError(err)
	presentation, err := wallet.BuildPresentation(req, claims)
	ts.Require().NoError(err)
	response, err := wallet.EncryptResponse(req, presentation)
	ts.Require().NoError(err)
	submit, err := testutils.SubmitVPResponse(state, response)
	ts.Require().NoError(err)

	for i := 0; i < 10; i++ {
		step, err = common.CompleteFlow(step.ExecutionID, map[string]string{}, signInLinkRefreshAction,
			step.ChallengeToken)
		ts.Require().NoError(err, "poll sign-in")
		if step.FlowStatus != "INCOMPLETE" || !common.HasAction(step.Data.Actions, signInLinkRefreshAction) {
			return submit.StatusCode, step
		}
		time.Sleep(200 * time.Millisecond)
	}
	ts.FailNow("sign-in did not finish", "last step: %+v", step)
	return 0, nil
}

// signIn runs appID's sign-in flow with wallet, presenting a credential that identifies the holder by nationalID,
// and returns the final flow step.
func (ts *OpenID4VPSignInLinkTestSuite) signIn(appID string, wallet *testutils.VPWallet, nationalID string) *common.FlowStep {
	return ts.signInWith(appID, wallet, nationalID, uniqueNationalID())
}

// signInWith is signIn with the credential's tax_id set too.
func (ts *OpenID4VPSignInLinkTestSuite) signInWith(
	appID string, wallet *testutils.VPWallet, nationalID, taxID string,
) *common.FlowStep {
	status, step := ts.presentAt(appID, wallet, nationalID, taxID)
	ts.Require().Equal(http.StatusOK, status, "submit presentation")
	return step
}

// signedInUser returns the user a completed sign-in asserts, and registers it for cleanup.
func (ts *OpenID4VPSignInLinkTestSuite) signedInUser(step *common.FlowStep) string {
	ts.Require().Equalf("COMPLETE", step.FlowStatus, "sign-in failed: %+v", step.Error)
	claims, err := testutils.DecodeJWT(step.Assertion)
	ts.Require().NoError(err)
	ts.Require().NotEmpty(claims.Sub)
	if !slices.Contains(ts.userIDs, claims.Sub) {
		ts.userIDs = append(ts.userIDs, claims.Sub)
	}
	return claims.Sub
}

// linksOf returns the subjects recorded for the user under the connection.
func (ts *OpenID4VPSignInLinkTestSuite) linksOf(userID, connectionID string) []string {
	out, err := testutils.QueryEntityDB(fmt.Sprintf(`SELECT VALUE FROM "ENTITY_IDENTIFIER" `+
		`WHERE ENTITY_ID = '%s' AND NAME = 'linkedIds.%s' ORDER BY VALUE;`, userID, connectionID))
	ts.Require().NoError(err, "the link rows must be readable")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func uniqueNationalID() string {
	return fmt.Sprintf("DE-%d", time.Now().UnixNano())
}

// A definition whose mandatory claims include its connection's subject claim can sign in, and one that does not
// only verifies.
func (ts *OpenID4VPSignInLinkTestSuite) TestDefinitionReportsWhetherItCanSignIn() {
	for id, want := range map[string]bool{ts.definitionAID: true, ts.definitionVOID: false} {
		req, err := http.NewRequest(http.MethodGet,
			testutils.TestServerURL+"/openid4vp/presentation-definitions/"+id, nil)
		ts.Require().NoError(err)
		resp, err := testutils.GetHTTPClient().Do(req)
		ts.Require().NoError(err)
		var fetched map[string]any
		ts.Require().NoError(json.NewDecoder(resp.Body).Decode(&fetched))
		resp.Body.Close()
		ts.Require().Equal(http.StatusOK, resp.StatusCode)
		ts.Equal(want, fetched["canSignIn"], id)
		ts.NotContains(fetched, "subjectClaim")
	}
}

// The first sign-in provisions the holder and records the link under the connection's ID with the subject claim's
// name and value, and the next one resolves to that user.
func (ts *OpenID4VPSignInLinkTestSuite) TestSignInRecordsAndResolvesLink() {
	nationalID := uniqueNationalID()

	first := ts.signedInUser(ts.signIn(ts.appA, ts.wallet, nationalID))
	ts.Equal([]string{signInLinkSubjectClaim + ":" + nationalID}, ts.linksOf(first, ts.issuerID))
	ts.Empty(ts.linksOf(first, ts.otherIssuerID))

	second := ts.signedInUser(ts.signIn(ts.appA, ts.wallet, nationalID))
	ts.Equal(first, second, "a returning holder must resolve to the user provisioned on first sign-in")

	other := ts.signedInUser(ts.signIn(ts.appA, ts.wallet, uniqueNationalID()))
	ts.NotEqual(first, other, "another holder of the same issuer must not resolve to the first user")
}

// The connection's user ID setting applies to a holder the sign-in creates. The subject has the subject claim's
// name in front, and any other claim of the credential can be used too.
func (ts *OpenID4VPSignInLinkTestSuite) TestSignInTakesTheUserIDFromTheCredential() {
	nationalID, taxID := uniqueNationalID(), uniqueNationalID()
	for handle, tc := range map[string]struct {
		userID map[string]any
		want   string
	}{
		"sign_in_link_user_id_subject": {
			map[string]any{"externalAttribute": "sub"}, signInLinkSubjectClaim + ":" + nationalID},
		"sign_in_link_user_id_claim": {
			map[string]any{"externalAttribute": signInLinkTaxIDClaim, "prefix": "tax-"}, "tax-" + taxID},
	} {
		ts.Run(handle, func() {
			conn := ts.wallet.Connection(handle, ts.ouID, signInLinkSubjectClaim)
			conn.AttributeConfiguration = map[string]any{"userId": tc.userID}
			ts.createDefinition(ts.definition(handle, ts.createIssuer(conn)))

			ts.Equal(tc.want, ts.signedInUser(ts.signInWith(ts.createApp(handle), ts.wallet, nationalID, taxID)))
		})
	}
}

// A link belongs to the connection, so another definition that trusts the same connection resolves it.
func (ts *OpenID4VPSignInLinkTestSuite) TestLinkIsSharedByDefinitionsOfTheSameConnection() {
	nationalID := uniqueNationalID()

	throughA := ts.signedInUser(ts.signIn(ts.appA, ts.wallet, nationalID))
	throughBoth := ts.signedInUser(ts.signIn(ts.appBoth, ts.wallet, nationalID))
	ts.Equal(throughA, throughBoth, "a definition that trusts the same connection must resolve its link")
}

// The same subject value presented by the holder of a second issuer connection is another holder, so it resolves a
// different user, recorded under that connection.
func (ts *OpenID4VPSignInLinkTestSuite) TestSameSubjectFromAnotherIssuerIsAnotherUser() {
	nationalID := uniqueNationalID()

	fromFirst := ts.signedInUser(ts.signIn(ts.appBoth, ts.wallet, nationalID))
	fromSecond := ts.signedInUser(ts.signIn(ts.appBoth, ts.otherWallet, nationalID))
	ts.NotEqual(fromFirst, fromSecond, "a subject is unique only within its issuer")
	ts.Equal([]string{signInLinkSubjectClaim + ":" + nationalID}, ts.linksOf(fromSecond, ts.otherIssuerID))

	again := ts.signedInUser(ts.signIn(ts.appBoth, ts.otherWallet, nationalID))
	ts.Equal(fromSecond, again, "a returning holder must resolve through the link of their issuer")
}

// Links record the subject claim's name with its value, so after the connection's subject claim changes a holder
// whose new claim carries the value an old link recorded under the old claim is not resolved to that user.
func (ts *OpenID4VPSignInLinkTestSuite) TestChangedSubjectClaimDoesNotResolveOldLinks() {
	value := uniqueNationalID()

	byNationalID := ts.signedInUser(ts.signInWith(ts.appChanging, ts.wallet, value, uniqueNationalID()))

	changed := ts.changingConn
	changed.SubjectClaim = signInLinkTaxIDClaim
	changed.TrustedCertificates = []testutils.TrustedCertificate{{Name: "wallet-issuer"}}
	ts.Require().NoError(testutils.UpdateVCIssuerConnection(ts.changingID, changed), "change subject claim")

	byTaxID := ts.signedInUser(ts.signInWith(ts.appChanging, ts.wallet, uniqueNationalID(), value))
	ts.NotEqual(byNationalID, byTaxID, "a link recorded under national_id must not resolve a tax_id value")

	again := ts.signedInUser(ts.signInWith(ts.appChanging, ts.wallet, uniqueNationalID(), value))
	ts.Equal(byTaxID, again, "a returning holder must resolve through the link recorded under tax_id")
}

// A credential whose certificate the connection trusts but whose iss is not the connection's credential issuer
// signs nobody in.
func (ts *OpenID4VPSignInLinkTestSuite) TestIssuerNotMatchingTheConnectionIsRefused() {
	status, step := ts.presentAt(ts.appMismatch, ts.wallet, uniqueNationalID(), uniqueNationalID())

	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("ERROR", step.FlowStatus)
	ts.Empty(step.Assertion)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1079", step.Error.Code)
	ts.Contains(step.Error.Description.Params["reason"], "no trusted issuer matches the credential")
}

// A definition whose subject claim is not mandatory verifies presentations but cannot sign anyone in, so the flow
// fails before handing out a request.
func (ts *OpenID4VPSignInLinkTestSuite) TestVerifyOnlyDefinitionCannotSignIn() {
	step, err := common.InitiateAuthenticationFlow(ts.appVerifyOnly, false, nil, "")
	ts.Require().NoError(err, "initiate sign-in")

	ts.Equal("ERROR", step.FlowStatus)
	ts.Empty(step.Data.AdditionalData["openid4vpRequestUri"])
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1143", step.Error.Code)
}

// A credential from an issuer the definition does not trust fails verification, and the flow reports it.
func (ts *OpenID4VPSignInLinkTestSuite) TestUntrustedCertificateFailsSignIn() {
	untrusted, err := testutils.NewVPWallet()
	ts.Require().NoError(err)

	status, step := ts.presentAt(ts.appA, untrusted, uniqueNationalID(), uniqueNationalID())

	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("ERROR", step.FlowStatus)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1079", step.Error.Code)
	ts.NotEmpty(step.Error.Description.Params["reason"])
}

// The result token of a verification names the issuer, and carries the plain subject value when the definition can
// sign in and none when it only verifies.
func (ts *OpenID4VPSignInLinkTestSuite) TestResultTokenClaims() {
	nationalID := uniqueNationalID()
	claims := map[string]any{"given_name": "Ada", signInLinkSubjectClaim: nationalID, signInLinkTaxIDClaim: "T-1"}

	result, err := testutils.RunVPVerification("sign_in_link_a", ts.wallet, claims)
	ts.Require().NoError(err)
	ts.Require().Equalf("COMPLETED", result.Status.Status, "error=%q", result.Status.Error)
	token, err := testutils.DecodeJWTPayloadMap(result.Status.ResultToken)
	ts.Require().NoError(err)
	ts.Equal(nationalID, token["sub"])
	ts.Equal(nationalID, token["subject"])
	ts.Equal(ts.wallet.Issuer(), token["credential_issuer"])

	result, err = testutils.RunVPVerification("sign_in_link_verify_only", ts.wallet, claims)
	ts.Require().NoError(err)
	ts.Require().Equalf("COMPLETED", result.Status.Status, "error=%q", result.Status.Error)
	token, err = testutils.DecodeJWTPayloadMap(result.Status.ResultToken)
	ts.Require().NoError(err)
	ts.NotContains(token, "sub")
	ts.NotContains(token, "subject")
	ts.Equal(ts.wallet.Issuer(), token["credential_issuer"])
}

// localHolder creates a local user who signs in with a password and holds nationalID, and returns its ID and
// username.
func (ts *OpenID4VPSignInLinkTestSuite) localHolder(nationalID string) (string, string) {
	username := "holder-" + nationalID
	attributes, err := json.Marshal(map[string]string{
		"username": username, "password": holderPassword, signInLinkSubjectClaim: nationalID,
	})
	ts.Require().NoError(err)
	userID, err := testutils.CreateUser(testutils.User{Type: ts.userTypeHandle, OUID: ts.ouID, Attributes: attributes})
	ts.Require().NoError(err, "create local holder")
	ts.userIDs = append(ts.userIDs, userID)
	return userID, username
}

// linkedHolder creates a local holder of nationalID and links their wallet to the account through the linking
// flow, returning the user's ID and username.
func (ts *OpenID4VPSignInLinkTestSuite) linkedHolder(nationalID string) (string, string) {
	userID, username := ts.localHolder(nationalID)

	status, step := ts.presentAt(ts.appLinking, ts.wallet, nationalID, uniqueNationalID())
	ts.Require().Equal(http.StatusOK, status, "submit presentation")
	ts.Require().NotEmptyf(step.Data.AdditionalData["linkingPromptDetails"],
		"expected the linking prompt for the matched account, got %+v %+v", step, step.Error)
	step, err := common.CompleteFlow(step.ExecutionID, nil, common.LinkAccountAction, step.ChallengeToken)
	ts.Require().NoError(err, "confirm the match")
	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": username, "password": holderPassword}, common.VerifyPasswordAction,
		step.ChallengeToken)
	ts.Require().NoError(err, "prove the account")
	ts.Require().Equal(userID, ts.signedInUser(step), "the holder must sign in as the account they proved")
	return userID, username
}

// signInAfterPassword signs username in with a password and then has them present the credential of nationalID.
func (ts *OpenID4VPSignInLinkTestSuite) signInAfterPassword(username, nationalID string) *common.FlowStep {
	step, err := common.InitiateAuthenticationFlow(ts.appPassword, false, nil, "")
	ts.Require().NoError(err, "initiate sign-in")
	step, err = common.CompleteFlow(step.ExecutionID,
		map[string]string{"username": username, "password": holderPassword}, common.VerifyPasswordAction,
		step.ChallengeToken)
	ts.Require().NoError(err, "sign in with the password")
	status, step := ts.present(step, ts.wallet, holderClaims(nationalID, uniqueNationalID()))
	ts.Require().Equal(http.StatusOK, status, "submit presentation")
	return step
}

// A wallet sign-in whose linking attribute matches a local account offers it, links the holder once they prove the
// account, and later wallet sign-ins resolve to that account.
func (ts *OpenID4VPSignInLinkTestSuite) TestAccountLinkingOnWalletSignIn() {
	nationalID := uniqueNationalID()

	userID, _ := ts.linkedHolder(nationalID)

	ts.Equal([]string{signInLinkSubjectClaim + ":" + nationalID}, ts.linksOf(userID, ts.linkingID))
	ts.Equal(userID, ts.signedInUser(ts.signIn(ts.appLinking, ts.wallet, nationalID)))
}

// A user who signed in with a password and presents the credential linked to their account stays that user.
func (ts *OpenID4VPSignInLinkTestSuite) TestWalletAfterPasswordAsTheLinkedHolderCompletes() {
	nationalID := uniqueNationalID()
	userID, username := ts.linkedHolder(nationalID)

	ts.Equal(userID, ts.signedInUser(ts.signInAfterPassword(username, nationalID)))
}

// A credential whose linking attribute names another holder than the user who signed in with a password is refused.
func (ts *OpenID4VPSignInLinkTestSuite) TestWalletAfterPasswordAsAnotherHolderIsRejected() {
	_, username := ts.localHolder(uniqueNationalID())

	step := ts.signInAfterPassword(username, uniqueNationalID())

	ts.Equal("ERROR", step.FlowStatus)
	ts.Empty(step.Assertion)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1014", step.Error.Code)
}

// A subject claim that is not a string names no holder, so the presentation is refused.
func (ts *OpenID4VPSignInLinkTestSuite) TestNonStringSubjectClaimIsRefused() {
	step, err := common.InitiateAuthenticationFlow(ts.appA, false, nil, "")
	ts.Require().NoError(err, "initiate sign-in")

	status, step := ts.present(step, ts.wallet, holderClaims(12345, uniqueNationalID()))

	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("ERROR", step.FlowStatus)
	ts.Empty(step.Assertion)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1079", step.Error.Code)
	ts.Contains(step.Error.Description.Params["reason"], "subject claim")
}

// A definition that stops being able to sign in while a request is pending, because its connection's subject claim
// is no longer mandatory, signs nobody in with the presentation that answers the request.
func (ts *OpenID4VPSignInLinkTestSuite) TestDefinitionThatStopsSigningInWhilePendingSignsNobodyIn() {
	step, err := common.InitiateAuthenticationFlow(ts.appPending, false, nil, "")
	ts.Require().NoError(err, "initiate sign-in")
	changed := ts.pendingConn
	changed.SubjectClaim = "nickname"
	changed.TrustedCertificates = []testutils.TrustedCertificate{{Name: "wallet-issuer"}}
	ts.Require().NoError(testutils.UpdateVCIssuerConnection(ts.pendingID, changed), "change subject claim")

	status, step := ts.present(step, ts.wallet, holderClaims(uniqueNationalID(), uniqueNationalID()))

	ts.Equal(http.StatusOK, status)
	ts.Equal("ERROR", step.FlowStatus)
	ts.Empty(step.Assertion)
	ts.Require().NotNil(step.Error)
	ts.Equal("FET-1143", step.Error.Code)
}
