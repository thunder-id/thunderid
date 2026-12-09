// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package par

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	clientID     = "par_test_client_123"
	clientSecret = "par_test_secret_123"
	appName      = "PARTestApp"
	redirectURI  = "https://localhost:3000"
)

var (
	testOUID string

	testUserType = testutils.UserType{
		Handle:      "par-test-person",
		DisplayName: "Par Test Person",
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

	testOU = testutils.OrganizationUnit{
		Handle:      "oauth2-par-test-ou",
		Name:        "OAuth2 PAR Test OU",
		Description: "Organization unit for OAuth2 PAR testing",
		Parent:      nil,
	}

	testAuthFlow = testutils.Flow{
		Name:     "PAR Test Auth Flow",
		FlowType: "AUTHENTICATION",
		Handle:   "auth_flow_par_test",
		Nodes: []map[string]interface{}{
			{
				"id":        "start",
				"type":      "START",
				"onSuccess": "prompt_credentials",
			},
			{
				"id":   "prompt_credentials",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{
								"ref":        "input_001",
								"identifier": "username",
								"type":       "TEXT_INPUT",
								"required":   true,
							},
							{
								"ref":        "input_002",
								"identifier": "password",
								"type":       "PASSWORD_INPUT",
								"required":   true,
							},
						},
						"action": map[string]interface{}{
							"ref":      "action_001",
							"nextNode": "credentials_auth",
						},
					},
				},
			},
			{
				"id":   "credentials_auth",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "CredentialsAuthExecutor",
					"inputs": []map[string]interface{}{
						{
							"ref":        "input_001",
							"identifier": "username",
							"type":       "TEXT_INPUT",
							"required":   true,
						},
						{
							"ref":        "input_002",
							"identifier": "password",
							"type":       "PASSWORD_INPUT",
							"required":   true,
						},
					},
				},
				"onSuccess": "authorization_check",
			},
			{
				"id":   "authorization_check",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthorizationExecutor",
				},
				"onSuccess": "auth_assert",
			},
			{
				"id":   "auth_assert",
				"type": "TASK_EXECUTION",
				"executor": map[string]interface{}{
					"name": "AuthAssertExecutor",
				},
				"onSuccess": "end",
			},
			{
				"id":   "end",
				"type": "END",
			},
		},
	}
)

type PARTestSuite struct {
	suite.Suite
	applicationID string
	entityTypeID  string
	authFlowID    string
	testUserID    string
	client        *http.Client
}

func TestPARTestSuite(t *testing.T) {
	suite.Run(t, new(PARTestSuite))
}

func (ts *PARTestSuite) SetupSuite() {
	ts.client = testutils.GetHTTPClient()

	// Create organization unit.
	ouID, err := testutils.CreateOrganizationUnit(testOU)
	if err != nil {
		ts.T().Fatalf("Failed to create test organization unit: %v", err)
	}
	testOUID = ouID

	// Create user type.
	testUserType.OUID = ouID
	schemaID, err := testutils.CreateUserType(testUserType)
	if err != nil {
		ts.T().Fatalf("Failed to create test user type: %v", err)
	}
	ts.entityTypeID = schemaID

	// Create authentication flow.
	testAuthFlow.OUID = ouID
	flowID, err := testutils.CreateFlow(testAuthFlow)
	ts.Require().NoError(err, "Failed to create PAR test flow")
	ts.authFlowID = flowID

	// Create application with OAuth2 config.
	app := map[string]interface{}{
		"name":                      appName,
		"description":               "Application for PAR integration tests",
		"ouId":                      testOUID,
		"type":                      "fullstack",
		"authFlowId":                ts.authFlowID,
		"isRegistrationFlowEnabled": false,
		"allowedUserTypes":          []string{"par-test-person"},
		"inboundAuthConfig": []map[string]interface{}{
			{
				"type": "oauth2",
				"config": map[string]interface{}{
					"clientId":                clientID,
					"clientSecret":            clientSecret,
					"redirectUris":            []string{redirectURI},
					"grantTypes":              []string{"authorization_code"},
					"responseTypes":           []string{"code"},
					"tokenEndpointAuthMethod": "client_secret_post",
				},
			},
		},
	}

	jsonData, err := json.Marshal(app)
	if err != nil {
		ts.T().Fatalf("Failed to marshal application data: %v", err)
	}

	req, err := http.NewRequest("POST", testutils.TestServerURL+"/applications", bytes.NewBuffer(jsonData))
	if err != nil {
		ts.T().Fatalf("Failed to create request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := ts.client.Do(req)
	if err != nil {
		ts.T().Fatalf("Failed to create application: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		bodyBytes, _ := io.ReadAll(resp.Body)
		ts.T().Fatalf("Failed to create application. Status: %d, Response: %s", resp.StatusCode, string(bodyBytes))
	}

	var respData map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&respData); err != nil {
		ts.T().Fatalf("Failed to parse response: %v", err)
	}
	ts.applicationID = respData["id"].(string)

	// Create test user.
	user := testutils.User{
		OUID: testOUID,
		Type: "par-test-person",
		Attributes: json.RawMessage(`{
			"username": "par_test_user",
			"password": "testpass123",
			"email": "par_test_user@example.com"
		}`),
	}
	userID, err := testutils.CreateUser(user)
	ts.Require().NoError(err, "Failed to create test user")
	ts.testUserID = userID
}

func (ts *PARTestSuite) TearDownSuite() {
	if ts.testUserID != "" {
		if err := testutils.DeleteUser(ts.testUserID); err != nil {
			ts.T().Logf("Warning: Failed to delete test user: %v", err)
		}
	}

	if ts.applicationID != "" {
		req, err := http.NewRequest("DELETE",
			fmt.Sprintf("%s/applications/%s", testutils.TestServerURL, ts.applicationID), nil)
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
			ts.T().Errorf("Failed to delete application. Status: %d", resp.StatusCode)
		}
	}

	if ts.authFlowID != "" {
		if err := testutils.DeleteFlow(ts.authFlowID); err != nil {
			ts.T().Errorf("Failed to delete test authentication flow: %v", err)
		}
	}

	if ts.entityTypeID != "" {
		if err := testutils.DeleteUserType(ts.entityTypeID); err != nil {
			ts.T().Errorf("Failed to delete test user type: %v", err)
		}
	}

	if testOUID != "" {
		if err := testutils.DeleteOrganizationUnit(testOUID); err != nil {
			ts.T().Logf("Failed to delete test organization unit: %v", err)
		}
	}
}

// validPARParams returns a base set of valid PAR parameters.
func validPARParams() map[string]string {
	return map[string]string{
		"response_type":         "code",
		"redirect_uri":          redirectURI,
		"scope":                 "openid",
		"state":                 "par_test_state",
		"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
		"code_challenge_method": "S256",
	}
}

// TestPAREndpointSuccess tests a successful PAR request returns 201 with request_uri and expires_in.
func (ts *PARTestSuite) TestPAREndpointSuccess() {
	result, err := testutils.SubmitPARRequest(clientID, clientSecret, validPARParams())
	ts.Require().NoError(err)

	ts.Equal(http.StatusCreated, result.StatusCode, "PAR should return 201 Created")
	ts.Require().NotNil(result.PAR, "PAR response should be present")
	ts.True(strings.HasPrefix(result.PAR.RequestURI, "urn:ietf:params:oauth:request_uri:"),
		"request_uri should have the RFC 9126 prefix")
	ts.Greater(result.PAR.ExpiresIn, int64(0), "expires_in should be positive")
}

// TestPAREndpointWithoutAuth tests that PAR rejects requests without client authentication.
func (ts *PARTestSuite) TestPAREndpointWithoutAuth() {
	result, err := testutils.SubmitPARRequestWithoutAuth(validPARParams())
	ts.Require().NoError(err)

	ts.Equal(http.StatusBadRequest, result.StatusCode,
		"PAR should reject unauthenticated requests")
}

// TestPAREndpointInvalidClientCredentials tests that PAR rejects wrong client credentials.
func (ts *PARTestSuite) TestPAREndpointInvalidClientCredentials() {
	result, err := testutils.SubmitPARRequest(clientID, "wrong_secret", validPARParams())
	ts.Require().NoError(err)

	ts.Equal(http.StatusUnauthorized, result.StatusCode,
		"PAR should reject invalid client credentials")
}

// TestPAREndpointValidation tests PAR parameter validation.
func (ts *PARTestSuite) TestPAREndpointValidation() {
	testCases := []struct {
		Name          string
		Params        map[string]string
		ExpectedError string
	}{
		{
			Name: "Missing Response Type",
			Params: map[string]string{
				"redirect_uri":          redirectURI,
				"scope":                 "openid",
				"state":                 "test",
				"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
				"code_challenge_method": "S256",
			},
			ExpectedError: "invalid_request",
		},
		{
			Name: "Unsupported Response Type",
			Params: map[string]string{
				"response_type":         "token",
				"redirect_uri":          redirectURI,
				"scope":                 "openid",
				"state":                 "test",
				"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
				"code_challenge_method": "S256",
			},
			ExpectedError: "unsupported_response_type",
		},
		{
			Name: "Invalid Redirect URI",
			Params: map[string]string{
				"response_type":         "code",
				"redirect_uri":          "https://evil.example.com/callback",
				"scope":                 "openid",
				"state":                 "test",
				"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
				"code_challenge_method": "S256",
			},
			ExpectedError: "invalid_request",
		},
		{
			Name: "Request URI Not Allowed In PAR Body",
			Params: map[string]string{
				"response_type":         "code",
				"redirect_uri":          redirectURI,
				"scope":                 "openid",
				"state":                 "test",
				"request_uri":           "urn:ietf:params:oauth:request_uri:test",
				"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
				"code_challenge_method": "S256",
			},
			ExpectedError: "invalid_request",
		},
		{
			// This test reflects current behavior; account selection prompts are not implemented yet.
			Name: "Prompt Select Account Not Supported",
			Params: map[string]string{
				"response_type":         "code",
				"redirect_uri":          redirectURI,
				"scope":                 "openid",
				"state":                 "test",
				"prompt":                "select_account",
				"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
				"code_challenge_method": "S256",
			},
			ExpectedError: "account_selection_required",
		},
	}

	for _, tc := range testCases {
		ts.Run(tc.Name, func() {
			result, err := testutils.SubmitPARRequest(clientID, clientSecret, tc.Params)
			ts.Require().NoError(err)

			ts.Equal(http.StatusBadRequest, result.StatusCode)
			ts.Require().NotNil(result.Error, "Error response should be present")
			ts.Equal(tc.ExpectedError, result.Error.Error)
		})
	}
}

// TestPAREndpointAcceptsPromptNone verifies that pushing prompt=none is stored rather than
// refused. PAR carries no cookies, so it cannot see whether a session exists; deciding here would
// refuse every silent authorization a PAR client could make. The decision belongs to the
// authorization request that later resolves the request_uri, which can read the session.
func (ts *PARTestSuite) TestPAREndpointAcceptsPromptNone() {
	result, err := testutils.SubmitPARRequest(clientID, clientSecret, map[string]string{
		"response_type":         "code",
		"redirect_uri":          redirectURI,
		"scope":                 "openid",
		"state":                 "test",
		"prompt":                "none",
		"code_challenge":        testutils.GenerateCodeChallenge("test-verifier-that-is-at-least-43-characters-long-enough"),
		"code_challenge_method": "S256",
	})
	ts.Require().NoError(err)

	ts.Equal(http.StatusCreated, result.StatusCode,
		"prompt=none must be stored, since PAR cannot see the session that decides it")
	ts.Nil(result.Error, "storing the request is not an error")
	ts.Require().NotNil(result.PAR, "a stored request must return a request_uri")
	ts.NotEmpty(result.PAR.RequestURI, "the pushed request should be retrievable by its uri")
}

// TestPARAuthorizationFlowWithPKCE tests the full PAR + authorization code flow with PKCE.
func (ts *PARTestSuite) TestPARAuthorizationFlowWithPKCE() {
	codeVerifier, err := testutils.GenerateCodeVerifier()
	ts.Require().NoError(err, "should generate code verifier")

	// The resource is included in the pushed authorization parameters so it is recorded on the
	// resulting auth code and inherited at the token step.
	parParams := map[string]string{
		"response_type":         "code",
		"redirect_uri":          redirectURI,
		"scope":                 "openid",
		"state":                 "par-test-state",
		"resource":              testutils.SystemResourceIdentifier,
		"code_challenge":        testutils.GenerateCodeChallenge(codeVerifier),
		"code_challenge_method": "S256",
	}

	parResult, err := testutils.SubmitPARRequest(clientID, clientSecret, parParams)
	ts.Require().NoError(err, "PAR request should succeed")
	ts.Require().Equal(http.StatusCreated, parResult.StatusCode)
	ts.Require().NotNil(parResult.PAR)

	resp, err := testutils.InitiateAuthorizationFlowWithRequestURI(clientID, parResult.PAR.RequestURI)
	ts.Require().NoError(err, "authorization flow should initiate")
	defer resp.Body.Close()

	authID, executionId, err := testutils.ExtractAuthData(resp.Header.Get("Location"))
	ts.Require().NoError(err, "should extract auth data")

	initialStep, err := testutils.ExecuteAuthenticationFlow(executionId, nil, "")
	ts.Require().NoError(err, "should execute initial authentication flow")

	flowStep, err := testutils.ExecuteAuthenticationFlow(executionId, map[string]string{
		"username": "par_test_user",
		"password": "testpass123",
	}, "action_001", initialStep.ChallengeToken)
	ts.Require().NoError(err, "should execute authentication flow")
	ts.Require().Equal("COMPLETE", flowStep.FlowStatus)
	ts.Require().NotEmpty(flowStep.Assertion)

	authzResp, err := testutils.CompleteAuthorization(authID, flowStep.Assertion)
	ts.Require().NoError(err, "should complete authorization")

	code, err := testutils.ExtractAuthorizationCode(authzResp.RedirectURI)
	ts.Require().NoError(err, "should extract authorization code")

	tokenResult, err := testutils.RequestTokenWithPKCE(clientID, clientSecret, code, redirectURI,
		"authorization_code", codeVerifier)
	ts.Require().NoError(err, "PAR authorization flow should succeed")
	ts.Require().Equal(http.StatusOK, tokenResult.StatusCode)
	ts.Require().NotNil(tokenResult.Token, "Token response should be present")
	ts.NotEmpty(tokenResult.Token.AccessToken)
}

// TestPARRequestURISingleUse tests that a request_uri can only be used once.
func (ts *PARTestSuite) TestPARRequestURISingleUse() {
	// Submit a PAR request.
	parResult, err := testutils.SubmitPARRequest(clientID, clientSecret, validPARParams())
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusCreated, parResult.StatusCode)
	ts.Require().NotNil(parResult.PAR)

	requestURI := parResult.PAR.RequestURI

	// First use should succeed.
	resp1, err := testutils.InitiateAuthorizationFlowWithRequestURI(clientID, requestURI)
	ts.Require().NoError(err)
	defer resp1.Body.Close()

	ts.Equal(http.StatusFound, resp1.StatusCode, "First use should succeed")
	location1 := resp1.Header.Get("Location")
	// A successful first use should not redirect with an OAuth2 error and should expose authId/flowId.
	_, _, extractErr := testutils.ExtractAuthData(location1)
	ts.NoError(extractErr, "First use should produce valid auth data")

	// Second use should fail with an error redirect.
	resp2, err := testutils.InitiateAuthorizationFlowWithRequestURI(clientID, requestURI)
	ts.Require().NoError(err)
	defer resp2.Body.Close()

	ts.Equal(http.StatusFound, resp2.StatusCode, "Second use should still redirect")
	location2 := resp2.Header.Get("Location")
	err = testutils.ValidateOAuth2ErrorRedirect(location2, "invalid_request", "")
	ts.NoError(err, "Second use should produce an error redirect")
}

// TestPARInvalidRequestURI tests that an invalid request_uri is rejected by the authorize endpoint.
func (ts *PARTestSuite) TestPARInvalidRequestURI() {
	testCases := []struct {
		Name          string
		RequestURI    string
		ExpectedError string
	}{
		{
			Name:          "Completely Invalid URI",
			RequestURI:    "not-a-valid-uri",
			ExpectedError: "request_uri_not_supported",
		},
		{
			Name:          "Valid Prefix But Non-existent",
			RequestURI:    "urn:ietf:params:oauth:request_uri:nonexistent-request-123",
			ExpectedError: "invalid_request",
		},
	}

	for _, tc := range testCases {
		ts.Run(tc.Name, func() {
			resp, err := testutils.InitiateAuthorizationFlowWithRequestURI(clientID, tc.RequestURI)
			ts.Require().NoError(err)
			defer resp.Body.Close()

			ts.Equal(http.StatusFound, resp.StatusCode, "Should redirect with error")
			location := resp.Header.Get("Location")
			err = testutils.ValidateOAuth2ErrorRedirect(location, tc.ExpectedError, "")
			ts.NoError(err, "Should produce a %s error", tc.ExpectedError)
		})
	}
}

// TestPARClientIDBinding tests that a request_uri cannot be used by a different client.
func (ts *PARTestSuite) TestPARClientIDBinding() {
	// Submit a PAR request with the test client.
	parResult, err := testutils.SubmitPARRequest(clientID, clientSecret, validPARParams())
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusCreated, parResult.StatusCode)
	ts.Require().NotNil(parResult.PAR)

	// Try to use the request_uri with a different client_id at the authorize endpoint.
	resp, err := testutils.InitiateAuthorizationFlowWithRequestURI("different_client_id", parResult.PAR.RequestURI)
	ts.Require().NoError(err)
	defer resp.Body.Close()

	ts.Equal(http.StatusFound, resp.StatusCode, "Should redirect")
	location := resp.Header.Get("Location")
	err = testutils.ValidateOAuth2ErrorRedirect(location, "invalid_request", "")
	ts.NoError(err, "Different client should be rejected")
}

// TestPARUniqueRequestURIs tests that each PAR request generates a unique request_uri.
func (ts *PARTestSuite) TestPARUniqueRequestURIs() {
	params := validPARParams()

	result1, err := testutils.SubmitPARRequest(clientID, clientSecret, params)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusCreated, result1.StatusCode)
	ts.Require().NotNil(result1.PAR)

	result2, err := testutils.SubmitPARRequest(clientID, clientSecret, params)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusCreated, result2.StatusCode)
	ts.Require().NotNil(result2.PAR)

	ts.NotEqual(result1.PAR.RequestURI, result2.PAR.RequestURI,
		"Each PAR request should produce a unique request_uri")
}
