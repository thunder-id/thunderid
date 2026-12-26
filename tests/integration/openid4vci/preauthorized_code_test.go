// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	vciPreAuthAppName  = "OpenID4VCIPreAuthTestApp"
	vciPreAuthClientID = "openid4vci_preauth_test_client"

	preAuthorizedCodeGrant = "urn:ietf:params:oauth:grant-type:pre-authorized_code"
	tokenExchangeGrant     = "urn:ietf:params:oauth:grant-type:token-exchange"
	accessTokenType        = "urn:ietf:params:oauth:token-type:access_token"
)

// preAuthorizedOffer is what the issuer backend gets for an offer: the code the wallet reads and the PIN.
type preAuthorizedOffer struct {
	code   string
	txCode string
}

// createOffer creates a pre-authorized offer of a credential configuration for a user.
func (ts *OpenID4VCITestSuite) createOffer(handle, userID string) preAuthorizedOffer {
	resp, err := ts.client.Post(testutils.TestServerURL+"/openid4vci/pre-authorized-offers", "application/json",
		strings.NewReader(fmt.Sprintf(`{"credential_configuration_ids": [%q], "user_id": %q}`, handle, userID)))
	ts.Require().NoError(err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	ts.Require().Equalf(http.StatusCreated, resp.StatusCode, "create offer: %s", string(body))

	var created struct {
		CredentialOffer struct {
			Grants map[string]struct {
				Code string `json:"pre-authorized_code"`
			} `json:"grants"`
		} `json:"credential_offer"`
		TxCode string `json:"tx_code"`
	}
	ts.Require().NoError(json.Unmarshal(body, &created))
	offer := preAuthorizedOffer{
		code:   created.CredentialOffer.Grants[preAuthorizedCodeGrant].Code,
		txCode: created.TxCode,
	}
	ts.Require().NotEmpty(offer.code)
	ts.Require().NotEmpty(offer.txCode, "offers have a transaction code by default")
	return offer
}

// requestToken posts a form to the token endpoint as the wallet that redeems pre-authorized codes.
func (ts *OpenID4VCITestSuite) requestToken(form url.Values) (int, map[string]any) {
	form.Set("client_id", vciPreAuthClientID)
	form.Set("client_secret", vciClientSecret)
	resp, err := testutils.GetRawHTTPClient().PostForm(testutils.TestServerURL+"/oauth2/token", form)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	parsed := map[string]any{}
	ts.Require().NoErrorf(json.Unmarshal(body, &parsed), "token response: %s", string(body))
	return resp.StatusCode, parsed
}

// redeem exchanges a pre-authorized code; an empty txCode is not sent.
func (ts *OpenID4VCITestSuite) redeem(code, txCode string) (int, map[string]any) {
	form := url.Values{"grant_type": {preAuthorizedCodeGrant}, "pre-authorized_code": {code}}
	if txCode != "" {
		form.Set("tx_code", txCode)
	}
	return ts.requestToken(form)
}

// obtainPreAuthorizedToken creates an offer for the test user and returns the access token the wallet gets for it.
func (ts *OpenID4VCITestSuite) obtainPreAuthorizedToken(handle string) string {
	offer := ts.createOffer(handle, ts.userID)
	status, body := ts.redeem(offer.code, offer.txCode)
	ts.Require().Equalf(http.StatusOK, status, "redeem: %v", body)
	token, _ := body["access_token"].(string)
	ts.Require().NotEmpty(token)
	return token
}

// requestCredential asks for a credential with a fresh nonce and holder key.
func (ts *OpenID4VCITestSuite) requestCredential(token, handle string) *testutils.VCHTTPResult {
	_, nonce, err := testutils.RequestVCINonce()
	ts.Require().NoError(err)
	holderKey, err := testutils.GenerateDPoPKey("ES256")
	ts.Require().NoError(err)
	proof, err := testutils.CreateVCIHolderProof(holderKey, ts.credentialIssuer(), nonce,
		testutils.VCIHolderProofOptions{})
	ts.Require().NoError(err)
	res, err := testutils.RequestVCICredential("Bearer", token, "", map[string]any{
		"credential_configuration_id": handle,
		"proof":                       jwtProof(proof),
	})
	ts.Require().NoError(err)
	return res
}

// createConfiguration adds a credential configuration that is deleted at the end of the test.
func (ts *OpenID4VCITestSuite) createConfiguration(handle string) {
	id, err := testutils.CreateCredentialConfiguration(testutils.CredentialConfiguration{
		Handle: handle, OUID: ts.ouID, Name: handle, Format: "dc+sd-jwt",
		VCT:    "https://credentials.thunderid.local/" + handle,
		Claims: []testutils.ClaimMapping{{Name: "given_name"}},
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() { _ = testutils.DeleteCredentialConfiguration(id) })
}

// assertOpensNoAPI checks that a token is refused by the APIs, for the user's own profile as for the rest.
func (ts *OpenID4VCITestSuite) assertOpensNoAPI(token string) {
	client := testutils.GetHTTPClientWithToken(token)
	for _, path := range []string{"/users/me", "/users", "/applications", "/organization-units", "/roles"} {
		resp, err := client.Get(testutils.TestServerURL + path)
		ts.Require().NoError(err)
		_ = resp.Body.Close()
		ts.Equalf(http.StatusUnauthorized, resp.StatusCode, "GET %s", path)
	}
}

// TestPreAuthorizedCode_HappyPath redeems an offer without a sign-in and obtains the credential of the user.
func (ts *OpenID4VCITestSuite) TestPreAuthorizedCode_HappyPath() {
	offer := ts.createOffer(credentialConfigHandle, ts.userID)
	status, body := ts.redeem(offer.code, offer.txCode)
	ts.Require().Equalf(http.StatusOK, status, "redeem: %v", body)
	ts.NotContains(body, "scope", "the token has no scope")
	ts.NotContains(body, "authorization_details",
		"it would need credential_identifiers, which are not supported (OpenID4VCI 1.0 section 6.2)")
	ts.NotContains(body, "refresh_token")

	token, _ := body["access_token"].(string)
	res := ts.requestCredential(token, credentialConfigHandle)
	ts.Require().Equalf(http.StatusOK, res.StatusCode, "credential: %s", string(res.Body))
	issuerClaims, disclosed := ts.decodeSDJWT(ts.firstCredential(res.Body))
	ts.Equal(credentialVCT, issuerClaims["vct"])
	ts.Equal("Ada", disclosed["given_name"])

	status, body = ts.redeem(offer.code, offer.txCode)
	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("invalid_grant", body["error"], "a code is single use")
}

// TestPreAuthorizedCode_TransactionCode checks the errors of OpenID4VCI 1.0 section 6.3.
func (ts *OpenID4VCITestSuite) TestPreAuthorizedCode_TransactionCode() {
	offer := ts.createOffer(credentialConfigHandle, ts.userID)

	status, body := ts.redeem(offer.code, "")
	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("invalid_request", body["error"], "a missing transaction code")

	status, body = ts.redeem(offer.code, "wrong")
	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("invalid_grant", body["error"], "a wrong transaction code")

	status, body = ts.redeem(offer.code, offer.txCode)
	ts.Equalf(http.StatusOK, status, "the code is still usable: %v", body)
}

// TestPreAuthorizedCode_TokenIsLimitedToTheOffer checks that the token obtains the offered credential only.
func (ts *OpenID4VCITestSuite) TestPreAuthorizedCode_TokenIsLimitedToTheOffer() {
	ts.createConfiguration("not_offered")
	token := ts.obtainPreAuthorizedToken(credentialConfigHandle)

	res := ts.requestCredential(token, "not_offered")
	ts.NotEqual(http.StatusOK, res.StatusCode, "a credential that was not offered")
	ts.assertOpensNoAPI(token)

	status, body := ts.requestToken(url.Values{
		"grant_type":         {tokenExchangeGrant},
		"subject_token":      {token},
		"subject_token_type": {accessTokenType},
	})
	ts.NotEqual(http.StatusOK, status)
	ts.NotContains(body, "access_token", "the token cannot be exchanged")
}

// TestPreAuthorizedCode_SuspendedUser checks that an offer created before its user is suspended issues nothing.
func (ts *OpenID4VCITestSuite) TestPreAuthorizedCode_SuspendedUser() {
	userID, err := testutils.CreateUser(testutils.User{
		OUID:       ts.ouID,
		Type:       "openid4vci-test-person",
		Attributes: json.RawMessage(`{"username": "vci_suspended_user", "given_name": "Grace"}`),
	})
	ts.Require().NoError(err)
	defer func() { _ = testutils.DeleteUser(userID) }()
	offer := ts.createOffer(credentialConfigHandle, userID)

	flowID, err := testutils.GetFlowIDByHandle("default-user-suspend-flow", "ADMINISTRATION")
	ts.Require().NoError(err)
	flow, err := common.ExecuteAdministrationFlow(flowID, map[string]string{"subject": userID}, true)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, flow.StatusCode, "%+v", flow.Error)
	ts.Require().Equal("COMPLETE", flow.Step.FlowStatus, "the user must be suspended")

	status, body := ts.redeem(offer.code, offer.txCode)
	ts.Equal(http.StatusBadRequest, status)
	ts.Equal("invalid_grant", body["error"])
	ts.NotContains(body, "access_token")
}
