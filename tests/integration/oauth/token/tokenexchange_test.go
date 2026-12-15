// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package token

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/flow/common"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	tokenExchangeClientID     = "token_exchange_test_client"
	tokenExchangeClientSecret = "token_exchange_test_secret"
	tokenExchangeAppName      = "TokenExchangeTestApp"
	tokenExchangeTestUser     = "te_test_user"
	tokenExchangeTestPassword = "TePassword123!"
	tokenExchangeTestEmail    = "te_test@example.com"
	tokenExchangeRedirectURI  = "https://localhost:3000"
)

type TokenExchangeTestSuite struct {
	suite.Suite
	applicationID    string
	userID           string
	oUID             string
	entityTypeID     string
	resourceServerID string
	client           *http.Client
	assertionToken   string
}

var (
	testUserType = testutils.UserType{
		Handle:      "token-test-person",
		DisplayName: "Token Test Person",
		Schema: map[string]interface{}{
			"username": map[string]interface{}{
				"type": "string",
			},
			"password": map[string]interface{}{
				"type":       "string",
				"credential": true,
			},
			"email": map[string]interface{}{
				"type": "string",
			},
		},
	}
)

func TestTokenExchangeTestSuite(t *testing.T) {
	suite.Run(t, new(TokenExchangeTestSuite))
}

func (ts *TokenExchangeTestSuite) SetupSuite() {
	// Create HTTP client that skips TLS verification
	ts.client = testutils.GetHTTPClient()

	// Create test organization unit for user creation
	ts.oUID = ts.createTestOrganizationUnit()

	// Create user type for person type
	testUserType.OUID = ts.oUID
	schemaID, err := testutils.CreateUserType(testUserType)
	ts.Require().NoError(err, "Failed to create test user type")
	ts.entityTypeID = schemaID

	// Create test user
	ts.userID = ts.createTestUser()

	// Create OAuth application with token exchange grant type
	ts.applicationID = ts.createTestApplication()

	// Create resource server for resource parameter tests
	rs := testutils.ResourceServer{
		Name:       "Token Exchange Test RS",
		Identifier: "https://resource.example.com",
		OUID:       ts.oUID,
	}
	rsID, err := testutils.CreateResourceServerWithActions(rs, []testutils.Action{})
	ts.Require().NoError(err, "Failed to create test resource server")
	ts.resourceServerID = rsID
	ts.T().Logf("Created test resource server with ID: %s", rsID)
}

// SetupTest mints a fresh assertion before every test. An assertion is redeemable exactly once, so a
// suite-scoped one would be spent by the first test that exchanges it and every later exchange would
// be refused as a replay.
func (ts *TokenExchangeTestSuite) SetupTest() {
	ts.assertionToken = ts.getUserAssertion()
}

func (ts *TokenExchangeTestSuite) TearDownSuite() {
	// Clean up resource server
	if ts.resourceServerID != "" {
		if err := testutils.DeleteResourceServer(ts.resourceServerID); err != nil {
			ts.T().Logf("Failed to delete resource server during teardown: %v", err)
		}
	}

	// Clean up application
	if ts.applicationID != "" {
		ts.deleteApplication(ts.applicationID)
	}

	// Clean up user
	if ts.userID != "" {
		testutils.DeleteUser(ts.userID)
	}

	// Clean up user type
	if ts.entityTypeID != "" {
		if err := testutils.DeleteUserType(ts.entityTypeID); err != nil {
			ts.T().Logf("Failed to delete user type during teardown: %v", err)
		}
	}

	// Clean up organization unit
	if ts.oUID != "" {
		ts.deleteOrganizationUnit(ts.oUID)
	}
}

func (ts *TokenExchangeTestSuite) createTestOrganizationUnit() string {
	ouData := map[string]interface{}{
		"handle":      "token-exchange-test-ou",
		"name":        "Token Exchange Test OU",
		"description": "Organization unit for token exchange testing",
		"parent":      nil,
	}

	ouID, err := testutils.ImportRootOrganizationUnit(ouData)
	ts.Require().NoError(err, "Failed to create OU")
	ts.T().Logf("Created test organization unit with ID: %s", ouID)

	return ouID
}

func (ts *TokenExchangeTestSuite) deleteOrganizationUnit(ouID string) {
	req, err := http.NewRequest("DELETE", fmt.Sprintf("%s/organization-units/%s", testutils.TestServerURL, ouID), nil)
	if err != nil {
		ts.T().Errorf("Failed to create delete OU request: %v", err)
		return
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Errorf("Failed to delete OU: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		bodyBytes, _ := io.ReadAll(resp.Body)
		ts.T().Errorf("Failed to delete OU. Status: %d, Response: %s", resp.StatusCode, string(bodyBytes))
	} else {
		ts.T().Logf("Successfully deleted test organization unit with ID: %s", ouID)
	}
}

func (ts *TokenExchangeTestSuite) createTestUser() string {
	attributes := map[string]interface{}{
		"username": tokenExchangeTestUser,
		"password": tokenExchangeTestPassword,
		"email":    tokenExchangeTestEmail,
	}

	attributesJSON, err := json.Marshal(attributes)
	ts.Require().NoError(err, "Failed to marshal user attributes")

	user := testutils.User{
		Type:       "token-test-person",
		OUID:       ts.oUID,
		Attributes: json.RawMessage(attributesJSON),
	}

	userID, err := testutils.CreateUser(user)
	ts.Require().NoError(err, "Failed to create test user")
	ts.T().Logf("Created test user with ID: %s", userID)

	return userID
}

// createUserNamed creates a further local user of the suite's type, for a test that changes its state.
func (ts *TokenExchangeTestSuite) createUserNamed(username string) string {
	attributes, err := json.Marshal(map[string]interface{}{
		"username": username, "password": tokenExchangeTestPassword, "email": username + "@example.com",
	})
	ts.Require().NoError(err)
	userID, err := testutils.CreateUser(testutils.User{
		Type: "token-test-person", OUID: ts.oUID, Attributes: json.RawMessage(attributes),
	})
	ts.Require().NoError(err, "Failed to create %s", username)
	return userID
}

func (ts *TokenExchangeTestSuite) createTestApplication() string {
	app := map[string]interface{}{
		"name":                      tokenExchangeAppName,
		"description":               "Application for token exchange integration tests",
		"ouId":                      ts.oUID,
		"type":                      "fullstack",
		"isRegistrationFlowEnabled": false,
		"allowedUserTypes":          []string{"token-test-person"},
		"inboundAuthConfig": []map[string]interface{}{
			{
				"type": "oauth2",
				"config": map[string]interface{}{
					"clientId":     tokenExchangeClientID,
					"clientSecret": tokenExchangeClientSecret,
					"redirectUris": []string{"https://localhost:3000"},
					"grantTypes": []string{
						"urn:ietf:params:oauth:grant-type:token-exchange",
						"authorization_code",
					},
					"responseTypes":           []string{"code"},
					"tokenEndpointAuthMethod": "client_secret_basic",
					"scopes":                  []string{"openid", "profile", "email", "read", "write"},
				},
			},
		},
	}

	jsonData, err := json.Marshal(app)
	ts.Require().NoError(err, "Failed to marshal application data")

	req, err := http.NewRequest("POST", testutils.TestServerURL+"/applications", bytes.NewBuffer(jsonData))
	ts.Require().NoError(err, "Failed to create request")
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to create application")
	defer resp.Body.Close()

	ts.Require().Equal(http.StatusCreated, resp.StatusCode, "Failed to create application")

	var respData map[string]interface{}
	err = json.NewDecoder(resp.Body).Decode(&respData)
	ts.Require().NoError(err, "Failed to parse response")

	appID := respData["id"].(string)
	ts.T().Logf("Created test application with ID: %s", appID)
	return appID
}

func (ts *TokenExchangeTestSuite) deleteApplication(appID string) {
	req, err := http.NewRequest("DELETE", fmt.Sprintf("%s/applications/%s", testutils.TestServerURL, appID), nil)
	if err != nil {
		ts.T().Errorf("Failed to create delete request: %v", err)
		return
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Errorf("Failed to delete application: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		bodyBytes, _ := io.ReadAll(resp.Body)
		ts.T().Errorf("Failed to delete application. Status: %d, Response: %s", resp.StatusCode, string(bodyBytes))
	} else {
		ts.T().Logf("Successfully deleted test application with ID: %s", appID)
	}
}

func (ts *TokenExchangeTestSuite) getUserAssertion() string {
	authRequest := map[string]interface{}{
		"identifiers": map[string]interface{}{
			"username": tokenExchangeTestUser,
		},
		"credentials": map[string]interface{}{
			"password": tokenExchangeTestPassword,
		},
	}

	requestJSON, err := json.Marshal(authRequest)
	ts.Require().NoError(err, "Failed to marshal auth request")

	req, err := http.NewRequest("POST", testutils.TestServerURL+"/auth/credentials/authenticate", bytes.NewReader(requestJSON))
	ts.Require().NoError(err, "Failed to create auth request")
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	ts.Require().NoError(err, "Failed to authenticate user")
	defer resp.Body.Close()

	ts.Require().Equal(http.StatusOK, resp.StatusCode, "Authentication failed")

	var authResponse testutils.AuthenticationResponse
	err = json.NewDecoder(resp.Body).Decode(&authResponse)
	ts.Require().NoError(err, "Failed to parse auth response")
	ts.Require().NotEmpty(authResponse.Assertion, "Assertion token should not be empty")

	return authResponse.Assertion
}

// assertAudienceEquals verifies that the JWT audience claim is bound to exactly one expected value.
func (ts *TokenExchangeTestSuite) assertAudienceEquals(claims *testutils.JWTClaims, expected string) {
	ts.T().Helper()

	rawAud, ok := claims.Additional["aud"]
	ts.Require().True(ok, "JWT should contain an aud claim")

	switch aud := rawAud.(type) {
	case string:
		ts.Equal(expected, aud, "Audience should match expected value")
	case []interface{}:
		ts.Require().Len(aud, 1, "Audience array should contain exactly one value")
		ts.Equal(expected, aud[0], "Audience should match expected value")
	default:
		ts.Failf("unexpected aud type", "expected string or []interface{}, got %T", rawAud)
	}
}

func (ts *TokenExchangeTestSuite) exchangeToken(requestBody string, authHeader string) (*TokenExchangeResponse, int, error) {
	req, err := http.NewRequest("POST", testutils.TestServerURL+"/oauth2/token", strings.NewReader(requestBody))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	resp, err := ts.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	var tokenResp TokenExchangeResponse
	bodyBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusOK {
		err = json.Unmarshal(bodyBytes, &tokenResp)
		if err != nil {
			return nil, resp.StatusCode, err
		}
		return &tokenResp, resp.StatusCode, nil
	}

	// Parse error response
	var errorResp map[string]interface{}
	_ = json.Unmarshal(bodyBytes, &errorResp)
	tokenResp.Error = fmt.Sprintf("%v", errorResp["error"])
	if desc, ok := errorResp["error_description"]; ok {
		tokenResp.ErrorDescription = fmt.Sprintf("%v", desc)
	}
	return &tokenResp, resp.StatusCode, nil
}

type TokenExchangeResponse struct {
	AccessToken      string `json:"access_token,omitempty"`
	TokenType        string `json:"token_type,omitempty"`
	ExpiresIn        int64  `json:"expires_in,omitempty"`
	IssuedTokenType  string `json:"issued_token_type,omitempty"`
	Scope            string `json:"scope,omitempty"`
	Error            string `json:"error,omitempty"`
	ErrorDescription string `json:"error_description,omitempty"`
}

func (ts *TokenExchangeTestSuite) getMockOIDCIDToken(
	mockOIDCServer *testutils.MockOIDCServer,
	clientID, clientSecret, redirectURI string,
) string {
	ts.T().Helper()

	authURL, err := url.Parse(mockOIDCServer.GetAuthorizeURL())
	ts.Require().NoError(err, "Failed to parse mock OIDC authorize URL")

	query := authURL.Query()
	query.Set("client_id", clientID)
	query.Set("redirect_uri", redirectURI)
	query.Set("response_type", "code")
	query.Set("scope", "openid email profile")
	query.Set("state", "token-exchange-state")
	authURL.RawQuery = query.Encode()

	noRedirectClient := &http.Client{
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	authResp, err := noRedirectClient.Get(authURL.String())
	ts.Require().NoError(err, "Failed to call mock OIDC authorize endpoint")
	defer authResp.Body.Close()
	ts.Require().Equal(http.StatusFound, authResp.StatusCode, "Mock OIDC authorize should redirect with a code")

	location := authResp.Header.Get("Location")
	ts.Require().NotEmpty(location, "Mock OIDC authorize response should include Location header")

	redirectedURL, err := url.Parse(location)
	ts.Require().NoError(err, "Failed to parse mock OIDC redirect URL")
	code := redirectedURL.Query().Get("code")
	ts.Require().NotEmpty(code, "Mock OIDC redirect should include authorization code")

	formData := url.Values{}
	formData.Set("grant_type", "authorization_code")
	formData.Set("code", code)
	formData.Set("client_id", clientID)
	formData.Set("client_secret", clientSecret)
	formData.Set("redirect_uri", redirectURI)

	tokenResp, err := http.PostForm(mockOIDCServer.GetTokenURL(), formData)
	ts.Require().NoError(err, "Failed to call mock OIDC token endpoint")
	defer tokenResp.Body.Close()
	ts.Require().Equal(http.StatusOK, tokenResp.StatusCode, "Mock OIDC token endpoint should return tokens")

	var tokenData map[string]interface{}
	err = json.NewDecoder(tokenResp.Body).Decode(&tokenData)
	ts.Require().NoError(err, "Failed to parse mock OIDC token response")

	idToken, ok := tokenData["id_token"].(string)
	ts.Require().True(ok, "Mock OIDC token response should contain id_token")
	ts.Require().NotEmpty(idToken, "Mock OIDC id_token should not be empty")

	return idToken
}

// TestTokenExchange_BasicSuccess tests basic successful token exchange
func (ts *TokenExchangeTestSuite) TestTokenExchange_BasicSuccess() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", "https://resource.example.com")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, statusCode)
	ts.NotEmpty(resp.AccessToken, "Access token should be present")
	ts.Equal("Bearer", resp.TokenType, "Token type should be Bearer")
	ts.NotZero(resp.ExpiresIn, "Expires in should be set")
	ts.Equal("urn:ietf:params:oauth:token-type:access_token", resp.IssuedTokenType)

	// Verify the access token is a valid JWT
	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err, "Access token should be a valid JWT")
	ts.Equal(ts.userID, claims.Sub, "Subject should match user ID")
	ts.NotContains(claims.Additional, "idp", "A local subject's token names no external identity provider")
	ts.assertAudienceEquals(claims, "https://resource.example.com")
}

// A token exchanged from an access token expires with it, and exchanging that token again doesn't extend it.
func (ts *TokenExchangeTestSuite) TestTokenExchange_CappedAtSubjectAccessTokenExpiry() {
	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)
	exchange := func(subjectToken, subjectTokenType string) (string, *testutils.JWTClaims) {
		formData := url.Values{}
		formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
		formData.Set("subject_token", subjectToken)
		formData.Set("subject_token_type", subjectTokenType)
		resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
		ts.Require().NoError(err)
		ts.Require().Equal(http.StatusOK, statusCode, resp.ErrorDescription)
		claims, err := testutils.DecodeJWT(resp.AccessToken)
		ts.Require().NoError(err)
		return resp.AccessToken, claims
	}

	token, first := exchange(ts.assertionToken, "urn:ietf:params:oauth:token-type:jwt")
	lifetime := first.Exp - first.Iat
	for range 2 {
		// A second later, the client's own lifetime would end after the first token.
		time.Sleep(time.Second)
		var claims *testutils.JWTClaims
		token, claims = exchange(token, "urn:ietf:params:oauth:token-type:access_token")
		ts.Equal(first.Exp, claims.Exp, "an exchanged token must not outlive the token it came from")
		ts.Greater(claims.Iat+lifetime, claims.Exp, "the subject token's expiry, not the lifetime, sets it")
	}
}

// TestTokenExchange_ServedWithIDJAGIssuanceOff verifies that switching ID-JAG issuance off for the
// deployment leaves ordinary token exchange working.
func (ts *TokenExchangeTestSuite) TestTokenExchange_ServedWithIDJAGIssuanceOff() {
	t := ts.T()
	restore, err := testutils.RestartWithOAuthConfig(func(oauth map[string]interface{}) {
		oauth["id_jag"] = map[string]interface{}{"issuance": map[string]interface{}{"enabled": false}}
	})
	t.Cleanup(func() {
		if restoreErr := restore(); restoreErr != nil {
			t.Errorf("restore the oauth config: %v", restoreErr)
		}
	})
	ts.Require().NoError(err, "restart the server with ID-JAG issuance off")

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", "https://resource.example.com")

	resp, statusCode, err := ts.exchangeToken(formData.Encode(),
		"Basic "+basicAuth(tokenExchangeClientID, tokenExchangeClientSecret))
	ts.Require().NoError(err)
	ts.Equalf(http.StatusOK, statusCode, "%s: %s", resp.Error, resp.ErrorDescription)
	ts.Equal("urn:ietf:params:oauth:token-type:access_token", resp.IssuedTokenType)
}

// An assertion is redeemable exactly once. The first exchange succeeds and spends it; presenting the
// same assertion again is refused even though it is still signed, unexpired and otherwise valid.
//
// This is only observable end to end: the replay record lives in the runtime store, so nothing below
// this level proves the second attempt is actually refused.
func (ts *TokenExchangeTestSuite) TestTokenExchange_AssertionIsSingleUse() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, statusCode, "First exchange should succeed")
	ts.Require().NotEmpty(resp.AccessToken)

	// Same assertion, same request: refused because it has already been redeemed.
	replayResp, replayStatus, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, replayStatus, "Replayed assertion should be rejected")
	ts.Empty(replayResp.AccessToken, "No token should be issued for a replayed assertion")
}

// An assertion spent at the token endpoint can no longer be redeemed for an authorization code. Both
// redemption paths record the jti under the same replay namespace, and that shared namespace is the
// only thing making them protect each other — so this cross-path case is what actually proves it.
//
// The authorization request here is deliberately left untouched by the exchange: the callback is
// reached with a live authID and an assertion correctly bound to it, so the rejection can only come
// from the assertion having already been redeemed elsewhere.
func (ts *TokenExchangeTestSuite) TestTokenExchange_SpentAssertionCannotCompleteAuthorization() {
	resp, err := testutils.InitiateAuthorizationFlow(
		tokenExchangeClientID, tokenExchangeRedirectURI, "code", "openid", "cross-path-state")
	ts.Require().NoError(err)
	defer resp.Body.Close()
	ts.Require().Equal(http.StatusFound, resp.StatusCode)

	authID, executionID, err := testutils.ExtractAuthData(resp.Header.Get("Location"))
	ts.Require().NoError(err)

	initialStep, err := testutils.ExecuteAuthenticationFlow(executionID, nil, "")
	ts.Require().NoError(err)
	flowStep, err := testutils.ExecuteAuthenticationFlow(executionID, map[string]string{
		"username": tokenExchangeTestUser,
		"password": tokenExchangeTestPassword,
	}, "action_001", initialStep.ChallengeToken)
	ts.Require().NoError(err)
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus)
	ts.Require().NotEmpty(flowStep.Assertion)

	// Redeem it at the token endpoint. The authorization request is not involved and stays live.
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", flowStep.Assertion)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)
	_, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, statusCode, "First redemption should succeed")

	// A rejected callback answers 200 with the error carried on the client redirect URI.
	authzResp, err := testutils.CompleteAuthorization(authID, flowStep.Assertion)
	ts.Require().NoError(err)
	ts.Contains(authzResp.RedirectURI, "error=", "Callback should reject an already-redeemed assertion")
	ts.NotContains(authzResp.RedirectURI, "code=", "No authorization code should be issued")
}

func (ts *TokenExchangeTestSuite) TestTokenExchange_ExternalIDP_WithTrustedTokenAudience() {
	const externalSubject = "external-oidc-subject"

	resp, statusCode, issuer := ts.exchangeExternalToken(externalSubject)
	ts.Equal(http.StatusOK, statusCode)
	ts.NotEmpty(resp.AccessToken, "Access token should be present")
	ts.Equal("urn:ietf:params:oauth:token-type:access_token", resp.IssuedTokenType)

	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err, "Access token should be a valid JWT")
	ts.Equal(externalSubject, claims.Sub, "Issued token subject should match external token subject")
	active, err := testutils.IntrospectToken(resp.AccessToken, tokenExchangeClientID, tokenExchangeClientSecret)
	ts.Require().NoError(err)
	ts.True(active, "an exchanged token for an external subject is active")
	ts.assertAudienceEquals(claims, "https://resource.example.com")
	ts.Equal(
		"urn:ietf:params:oauth:grant-type:token-exchange",
		claims.Additional["grant_type"],
		"Issued token should record token exchange grant type",
	)
	ts.Equal(issuer, claims.Additional["idp"], "Issued token should name the external issuer")
	result, err := testutils.IntrospectTokenResult(
		resp.AccessToken, tokenExchangeClientID, tokenExchangeClientSecret, false)
	ts.Require().NoError(err)
	ts.Equal(issuer, result.Idp, "Introspection should name the external issuer")
}

// An external issuer's subject never selects a local account, even when the string equals a local
// entity ID: a suspended local user's ID as the external `sub` still exchanges.
func (ts *TokenExchangeTestSuite) TestTokenExchange_ExternalSubjectIsNotALocalAccount() {
	localID := ts.createUserNamed("token-exchange-suspended-local")
	defer func() {
		if err := testutils.DeleteUser(localID); err != nil {
			ts.T().Logf("Failed to delete the suspended local user: %v", err)
		}
	}()
	adminFlowID, err := testutils.GetFlowIDByHandle("default-user-suspend-flow", "ADMINISTRATION")
	ts.Require().NoError(err)
	flowResult, err := common.ExecuteAdministrationFlow(adminFlowID, map[string]string{"subject": localID}, true)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, flowResult.StatusCode, "%+v", flowResult.Error)
	ts.Require().Equal("COMPLETE", flowResult.Step.FlowStatus, "the local user must be suspended")

	// Its own IdP address: the server caches an issuer's keys, and the mock mints new ones per start.
	resp, statusCode, _ := ts.exchangeExternalToken(localID)
	ts.Require().Equal(http.StatusOK, statusCode, "local governance must not judge an external subject: %+v", resp)
	ts.Require().NotEmpty(resp.AccessToken)
}

// An external issuer's subject is not a local account even when it equals an active local user's ID: the
// exchanged token names the issuer in idp, the self-service APIs do not accept it, and exchanging it
// again keeps the issuer, so the subject never becomes local.
func (ts *TokenExchangeTestSuite) TestTokenExchange_ExternalSubjectTokenIsNotALocalUserToken() {
	resp, statusCode, issuer := ts.exchangeExternalToken(ts.userID)
	ts.Require().Equal(http.StatusOK, statusCode, "%+v", resp)
	code, err := testutils.StatusWithBearer("/users/me", resp.AccessToken)
	ts.Require().NoError(err)
	ts.Equal(http.StatusUnauthorized, code)

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", resp.AccessToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:access_token")
	formData.Set("resource", "https://resource.example.com")
	again, statusCode, err := ts.exchangeToken(formData.Encode(),
		"Basic "+basicAuth(tokenExchangeClientID, tokenExchangeClientSecret))
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, statusCode, "%+v", again)

	claims, err := testutils.DecodeJWT(again.AccessToken)
	ts.Require().NoError(err)
	ts.Equal(ts.userID, claims.Sub)
	ts.Equal(issuer, claims.Additional["idp"], "a re-exchanged token keeps naming the external issuer")
	code, err = testutils.StatusWithBearer("/users/me", again.AccessToken)
	ts.Require().NoError(err)
	ts.Equal(http.StatusUnauthorized, code)
}

// UserInfo describes users of this deployment, so a token for an external issuer's subject gets no
// answer there, even with the openid scope and a sub equal to a local user's ID.
func (ts *TokenExchangeTestSuite) TestTokenExchange_ExternalSubjectTokenGetsNoUserInfo() {
	resp, statusCode, _ := ts.exchangeExternalTokenWithScope(ts.userID, "openid")
	ts.Require().Equal(http.StatusOK, statusCode, "%+v", resp)
	ts.Require().Contains(strings.Fields(resp.Scope), "openid")

	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+"/oauth2/userinfo", nil)
	ts.Require().NoError(err)
	req.Header.Set("Authorization", "Bearer "+resp.AccessToken)
	userInfoResp, err := testutils.GetRawHTTPClient().Do(req)
	ts.Require().NoError(err)
	defer userInfoResp.Body.Close()
	ts.Equal(http.StatusUnauthorized, userInfoResp.StatusCode)
	var body map[string]string
	ts.Require().NoError(json.NewDecoder(userInfoResp.Body).Decode(&body))
	ts.Equal("invalid_token", body["error"])
	ts.Contains(body["error_description"], "external identity provider")
}

// A trusted issuer whose connection has no authorization mapping grants no permission scopes: the
// external token's own scope claim, and the scope requested, are not an authority. OIDC scopes are kept.
func (ts *TokenExchangeTestSuite) TestTokenExchange_UnmappedExternalIssuerGetsNoPermissionScopes() {
	const (
		externalClientID = "external-unmapped-client"
		rsIdentifier     = "https://unmapped-issuer-rs.example.com"
	)

	rsID, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name: "Token Exchange Unmapped Issuer RS", Identifier: rsIdentifier, OUID: ts.oUID,
	}, []testutils.Action{{Name: "Read", Handle: "read", Description: "Read permission"}})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if deleteErr := testutils.DeleteResourceServerWithChildren(rsID); deleteErr != nil {
			ts.T().Logf("Failed to delete resource server: %v", deleteErr)
		}
	})

	mockOIDCServer, err := testutils.NewMockOIDCServer(externalClientID, "mock-oidc-secret")
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if stopErr := mockOIDCServer.Stop(); stopErr != nil {
			ts.T().Logf("Failed to stop mock OIDC server: %v", stopErr)
		}
	})

	idpID, err := testutils.CreateIDP(testutils.IDP{
		Name:        fmt.Sprintf("Token Exchange Unmapped IdP %d", time.Now().UnixNano()),
		Description: "Mock OIDC IdP with no authorization mapping",
		Type:        "OIDC",
		Properties: []testutils.IDPProperty{
			{Name: "issuer", Value: mockOIDCServer.GetURL()},
			{Name: "jwks_endpoint", Value: mockOIDCServer.GetJWKSURL()},
			{Name: "token_exchange_enabled", Value: "true"},
			{Name: "trusted_token_audience", Value: externalClientID},
		},
	})
	ts.Require().NoError(err)
	ts.T().Cleanup(func() {
		if deleteErr := testutils.DeleteIDP(idpID); deleteErr != nil {
			ts.T().Logf("Failed to delete mock OIDC IdP: %v", deleteErr)
		}
	})

	now := time.Now()
	externalToken, err := mockOIDCServer.SignJWT(map[string]interface{}{"typ": "JWT"}, map[string]interface{}{
		"iss":   mockOIDCServer.GetURL(),
		"sub":   "external-unmapped-subject",
		"aud":   externalClientID,
		"scope": "openid read",
		"iat":   now.Unix(),
		"exp":   now.Add(5 * time.Minute).Unix(),
	})
	ts.Require().NoError(err)

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", externalToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", rsIdentifier)
	formData.Set("scope", "openid read")
	resp, statusCode, err := ts.exchangeToken(formData.Encode(),
		"Basic "+basicAuth(tokenExchangeClientID, tokenExchangeClientSecret))
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, statusCode, "%+v", resp)

	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err)
	ts.Equal([]string{"openid"}, strings.Fields(fmt.Sprint(claims.Additional["scope"])),
		"an unmapped issuer's token carries no permission scopes")
	ts.assertAudienceEquals(claims, rsIdentifier)
}

// exchangeExternalToken obtains an ID token for subject from a new mock external IdP that this
// server trusts for token exchange, and exchanges it. It returns the exchange response, its status and
// the IdP's issuer. Each IdP has its own issuer URL, so no test reuses another's cached keys.
func (ts *TokenExchangeTestSuite) exchangeExternalToken(subject string) (*TokenExchangeResponse, int, string) {
	return ts.exchangeExternalTokenWithScope(subject, "")
}

// exchangeExternalTokenWithScope is exchangeExternalToken with a scope parameter on the request, when set.
func (ts *TokenExchangeTestSuite) exchangeExternalTokenWithScope(
	subject, scope string,
) (*TokenExchangeResponse, int, string) {
	const (
		externalClientID     = "external-oidc-client-id"
		externalClientSecret = "mock-oidc-secret"
		redirectURI          = "https://localhost:3000/callback"
	)

	mockOIDCServer, err := testutils.NewMockOIDCServer(externalClientID, externalClientSecret)
	ts.Require().NoError(err, "Failed to create mock OIDC server")

	mockOIDCServer.AddUser(&testutils.OIDCUserInfo{
		Sub:           subject,
		Email:         "external-user@example.com",
		EmailVerified: true,
		Name:          "External User",
	})

	ts.Require().NoError(err, "Failed to start mock OIDC server")
	defer func() {
		if stopErr := mockOIDCServer.Stop(); stopErr != nil {
			ts.T().Logf("Failed to stop mock OIDC server: %v", stopErr)
		}
	}()

	idpID, err := testutils.CreateIDP(testutils.IDP{
		Name:        fmt.Sprintf("Token Exchange Trusted Audience IdP %d", time.Now().UnixNano()),
		Description: "Mock OIDC IdP for trusted token audience token exchange test",
		Type:        "OIDC",
		Properties: []testutils.IDPProperty{
			{Name: "issuer", Value: mockOIDCServer.GetURL(), IsSecret: false},
			{Name: "jwks_endpoint", Value: mockOIDCServer.GetJWKSURL(), IsSecret: false},
			{Name: "token_exchange_enabled", Value: "true", IsSecret: false},
			{Name: "trusted_token_audience", Value: externalClientID, IsSecret: false},
		},
	})
	ts.Require().NoError(err, "Failed to create mock OIDC IdP")
	defer func() {
		if deleteErr := testutils.DeleteIDP(idpID); deleteErr != nil {
			ts.T().Logf("Failed to delete mock OIDC IdP: %v", deleteErr)
		}
	}()

	externalIDToken := ts.getMockOIDCIDToken(mockOIDCServer, externalClientID, externalClientSecret, redirectURI)
	externalClaims, err := testutils.DecodeJWT(externalIDToken)
	ts.Require().NoError(err, "Mock OIDC id_token should be a valid JWT")
	ts.Equal(mockOIDCServer.GetURL(), externalClaims.Iss, "External token issuer should match IdP issuer")
	ts.Equal(externalClientID, externalClaims.Aud, "External token audience should be the external client ID")

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", externalIDToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", "https://resource.example.com")
	if scope != "" {
		formData.Set("scope", scope)
	}

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	return resp, statusCode, mockOIDCServer.GetURL()
}

// TestTokenExchange_ExternalSubjectActNotCarried verifies that an act claim inside an external issuer's
// subject_token is not nested under the actor, since that issuer names its actors in its own namespace.
func (ts *TokenExchangeTestSuite) TestTokenExchange_ExternalSubjectActNotCarried() {
	const (
		externalClientID     = "external-act-oidc-client-id"
		externalClientSecret = "mock-oidc-secret"
		externalSubject      = "external-act-oidc-subject"
		redirectURI          = "https://localhost:3000/callback"
	)

	mockOIDCServer, err := testutils.NewMockOIDCServer(externalClientID, externalClientSecret)
	ts.Require().NoError(err, "Failed to create mock OIDC server")

	mockOIDCServer.AddUser(&testutils.OIDCUserInfo{
		Sub:    externalSubject,
		Name:   "External Delegated User",
		Custom: map[string]interface{}{"act": map[string]interface{}{"sub": "external-agent"}},
	})

	ts.Require().NoError(err, "Failed to start mock OIDC server")
	defer func() {
		if stopErr := mockOIDCServer.Stop(); stopErr != nil {
			ts.T().Logf("Failed to stop mock OIDC server: %v", stopErr)
		}
	}()

	idpID, err := testutils.CreateIDP(testutils.IDP{
		Name:        fmt.Sprintf("Token Exchange External Act IdP %d", time.Now().UnixNano()),
		Description: "Mock OIDC IdP whose tokens carry an act claim",
		Type:        "OIDC",
		Properties: []testutils.IDPProperty{
			{Name: "issuer", Value: mockOIDCServer.GetURL(), IsSecret: false},
			{Name: "jwks_endpoint", Value: mockOIDCServer.GetJWKSURL(), IsSecret: false},
			{Name: "token_exchange_enabled", Value: "true", IsSecret: false},
			{Name: "trusted_token_audience", Value: externalClientID, IsSecret: false},
		},
	})
	ts.Require().NoError(err, "Failed to create mock OIDC IdP")
	defer func() {
		if deleteErr := testutils.DeleteIDP(idpID); deleteErr != nil {
			ts.T().Logf("Failed to delete mock OIDC IdP: %v", deleteErr)
		}
	}()

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	// A token this server issued for the suite's user acts as the actor_token.
	actorForm := url.Values{}
	actorForm.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	actorForm.Set("subject_token", ts.assertionToken)
	actorForm.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	actorResp, statusCode, err := ts.exchangeToken(actorForm.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, statusCode, "%s: %s", actorResp.Error, actorResp.ErrorDescription)
	ts.Require().NotEmpty(actorResp.AccessToken)

	externalIDToken := ts.getMockOIDCIDToken(mockOIDCServer, externalClientID, externalClientSecret, redirectURI)
	externalClaims, err := testutils.DecodeJWT(externalIDToken)
	ts.Require().NoError(err)
	ts.Require().Contains(externalClaims.Additional, "act", "External token should carry an act claim")

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", externalIDToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("actor_token", actorResp.AccessToken)
	formData.Set("actor_token_type", "urn:ietf:params:oauth:token-type:access_token")
	formData.Set("resource", "https://resource.example.com")

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, statusCode, "%s: %s", resp.Error, resp.ErrorDescription)

	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err)
	ts.Equal(externalSubject, claims.Sub)
	act, ok := claims.Additional["act"].(map[string]interface{})
	ts.Require().True(ok, "Issued token should carry an act claim for the actor_token")
	ts.Equal(ts.userID, act["sub"], "act.sub should identify the actor_token's subject")
	ts.NotContains(act, "act", "The external subject_token's act claim should not be nested")
}

// TestTokenExchange_WithAudience tests that audience does not drive the issued access-token audience.
func (ts *TokenExchangeTestSuite) TestTokenExchange_WithAudience() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("audience", "https://api.example.com")
	formData.Set("resource", "https://resource.example.com")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, statusCode)
	ts.NotEmpty(resp.AccessToken)

	// Verify the access token is bound to the resource parameter; audience is ignored.
	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err)
	ts.assertAudienceEquals(claims, "https://resource.example.com")
}

// TestTokenExchange_WithResource tests token exchange with resource parameter
func (ts *TokenExchangeTestSuite) TestTokenExchange_WithResource() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", "https://resource.example.com")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, statusCode)
	ts.NotEmpty(resp.AccessToken)

	// Verify resource is used as audience
	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err)
	ts.assertAudienceEquals(claims, "https://resource.example.com")
}

func (ts *TokenExchangeTestSuite) TestTokenExchange_WithMultipleResourcesRejected() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Add("resource", "https://resource.example.com")
	formData.Add("resource", "https://other-resource.example.com")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_target", resp.Error)
}

// TestTokenExchange_WithRequestedTokenType tests token exchange with requested_token_type
func (ts *TokenExchangeTestSuite) TestTokenExchange_WithRequestedTokenType() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("requested_token_type", "urn:ietf:params:oauth:token-type:access_token")
	formData.Set("resource", "https://resource.example.com")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, statusCode)
	ts.NotEmpty(resp.AccessToken)
	ts.Equal("urn:ietf:params:oauth:token-type:access_token", resp.IssuedTokenType)
}

// TestTokenExchange_MissingSubjectToken tests error when subject_token is missing
func (ts *TokenExchangeTestSuite) TestTokenExchange_MissingSubjectToken() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_request", resp.Error)
	ts.Contains(resp.ErrorDescription, "subject_token")
}

// TestTokenExchange_MissingSubjectTokenType tests error when subject_token_type is missing
func (ts *TokenExchangeTestSuite) TestTokenExchange_MissingSubjectTokenType() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_request", resp.Error)
	ts.Contains(resp.ErrorDescription, "subject_token_type")
}

// TestTokenExchange_InvalidSubjectToken tests error with invalid subject token
func (ts *TokenExchangeTestSuite) TestTokenExchange_InvalidSubjectToken() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", "invalid.jwt.token")
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_request", resp.Error)
	ts.Contains(resp.ErrorDescription, "Invalid subject_token")
}

// TestTokenExchange_UnsupportedSubjectTokenType tests error with unsupported token type
func (ts *TokenExchangeTestSuite) TestTokenExchange_UnsupportedSubjectTokenType() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:saml2")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_request", resp.Error)
	ts.Contains(resp.ErrorDescription, "Unsupported subject_token_type")
}

// TestTokenExchange_InvalidClientCredentials tests error with invalid client credentials
func (ts *TokenExchangeTestSuite) TestTokenExchange_InvalidClientCredentials() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth("invalid_client", "invalid_secret")

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusUnauthorized, statusCode)
	ts.Equal("invalid_client", resp.Error)
}

// TestTokenExchange_ApplicationNotRegisteredForGrantType tests error when app doesn't have grant type
func (ts *TokenExchangeTestSuite) TestTokenExchange_ApplicationNotRegisteredForGrantType() {
	// Create an application without token exchange grant type
	app := map[string]interface{}{
		"name":                      tokenExchangeAppName + "_no_te",
		"description":               "Application without token exchange",
		"type":                      "fullstack",
		"isRegistrationFlowEnabled": false,
		"allowedUserTypes":          []string{"token-test-person"},
		"inboundAuthConfig": []map[string]interface{}{
			{
				"type": "oauth2",
				"config": map[string]interface{}{
					"clientId":                tokenExchangeClientID + "_no_te",
					"clientSecret":            tokenExchangeClientSecret,
					"redirectUris":            []string{"https://localhost:3000"},
					"grantTypes":              []string{"authorization_code"},
					"responseTypes":           []string{"code"},
					"tokenEndpointAuthMethod": "client_secret_basic",
				},
			},
		},
	}

	jsonData, _ := json.Marshal(app)
	req, _ := http.NewRequest("POST", testutils.TestServerURL+"/applications", bytes.NewBuffer(jsonData))
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusCreated {
		var respData map[string]interface{}
		json.NewDecoder(resp.Body).Decode(&respData)
		appID := respData["id"].(string)

		defer func() {
			req, _ := http.NewRequest("DELETE", testutils.TestServerURL+"/applications/"+appID, nil)
			ts.client.Do(req)
		}()

		// Try token exchange with app that doesn't support it
		formData := url.Values{}
		formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
		formData.Set("subject_token", ts.assertionToken)
		formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

		authHeader := "Basic " + basicAuth(tokenExchangeClientID+"_no_te", tokenExchangeClientSecret)

		tokenResp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
		ts.Require().NoError(err)
		ts.Equal(http.StatusBadRequest, statusCode)
		ts.Equal("unauthorized_client", tokenResp.Error)
		ts.Contains(tokenResp.ErrorDescription, "not authorized")
	}
}

// TestTokenExchange_PreservesUserAttributes tests that user attributes are preserved in exchanged token
func (ts *TokenExchangeTestSuite) TestTokenExchange_PreservesUserAttributes() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", "https://resource.example.com")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, statusCode)

	// Verify user attributes are preserved
	claims, err := testutils.DecodeJWT(resp.AccessToken)
	ts.Require().NoError(err)
	ts.Equal(ts.userID, claims.Sub, "Subject should match user ID")
	// Check that user type and other attributes from assertion are present
	if userType, ok := claims.Additional["userType"].(string); ok {
		ts.NotEmpty(userType, "User type should be preserved")
	}
}

// TestTokenExchange_DefaultIssuedTokenType tests that default issued_token_type is used when not specified
func (ts *TokenExchangeTestSuite) TestTokenExchange_DefaultIssuedTokenType() {
	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", ts.assertionToken)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")
	formData.Set("resource", "https://resource.example.com")
	// Note: requested_token_type is not set

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusOK, statusCode)
	// Should default to access_token type
	ts.Equal("urn:ietf:params:oauth:token-type:access_token", resp.IssuedTokenType)
}

// createTestJWTWithoutIssuer creates a JWT token without an 'iss' claim for testing
func (ts *TokenExchangeTestSuite) createTestJWTWithoutIssuer() string {
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
	}
	claims := map[string]interface{}{
		"sub": ts.userID,
		"exp": time.Now().Add(1 * time.Hour).Unix(),
		"iat": time.Now().Unix(),
		"nbf": time.Now().Unix(),
		// Note: intentionally not including "iss" claim
	}

	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	// Create an unsigned JWT (signature won't be verified at issuer check stage anyway)
	// For testing purposes, we just need valid format
	signature := "dummy-signature"
	return fmt.Sprintf("%s.%s.%s", headerB64, claimsB64, base64.RawURLEncoding.EncodeToString([]byte(signature)))
}

// createTestJWTWithUnsupportedIssuer creates a JWT token with an unsupported issuer for testing
func (ts *TokenExchangeTestSuite) createTestJWTWithUnsupportedIssuer() string {
	header := map[string]interface{}{
		"alg": "RS256",
		"typ": "JWT",
	}
	claims := map[string]interface{}{
		"sub": ts.userID,
		"iss": "https://external-issuer.com", // Unsupported issuer
		"exp": time.Now().Add(1 * time.Hour).Unix(),
		"iat": time.Now().Unix(),
		"nbf": time.Now().Unix(),
	}

	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)

	headerB64 := base64.RawURLEncoding.EncodeToString(headerJSON)
	claimsB64 := base64.RawURLEncoding.EncodeToString(claimsJSON)

	// Create an unsigned JWT (signature won't be verified at issuer check stage anyway)
	signature := "dummy-signature"
	return fmt.Sprintf("%s.%s.%s", headerB64, claimsB64, base64.RawURLEncoding.EncodeToString([]byte(signature)))
}

// TestTokenExchange_SubjectTokenMissingIssClaim tests error when subject token is missing 'iss' claim
func (ts *TokenExchangeTestSuite) TestTokenExchange_SubjectTokenMissingIssClaim() {
	tokenWithoutIss := ts.createTestJWTWithoutIssuer()

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", tokenWithoutIss)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_request", resp.Error)
	ts.Contains(resp.ErrorDescription, "Invalid subject_token")
}

// TestTokenExchange_SubjectTokenUnsupportedIssuer tests error when subject token has unsupported issuer
func (ts *TokenExchangeTestSuite) TestTokenExchange_SubjectTokenUnsupportedIssuer() {
	tokenWithUnsupportedIssuer := ts.createTestJWTWithUnsupportedIssuer()

	formData := url.Values{}
	formData.Set("grant_type", "urn:ietf:params:oauth:grant-type:token-exchange")
	formData.Set("subject_token", tokenWithUnsupportedIssuer)
	formData.Set("subject_token_type", "urn:ietf:params:oauth:token-type:jwt")

	authHeader := "Basic " + basicAuth(tokenExchangeClientID, tokenExchangeClientSecret)

	resp, statusCode, err := ts.exchangeToken(formData.Encode(), authHeader)
	ts.Require().NoError(err)
	ts.Equal(http.StatusBadRequest, statusCode)
	ts.Equal("invalid_request", resp.Error)
	ts.Contains(resp.ErrorDescription, "issuer is not registered as a trusted token exchange issuer")
}
