// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package token

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"
	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	offlineAccessClientID    = "offline_access_pkce_test_client"
	offlineAccessRedirectURI = "https://offline-access.example.com/callback"
	offlineAccessUsername    = "offline_access_pkce_user"
	offlineAccessPassword    = "OfflineAccessPkcePass1!"
)

var offlineAccessUserType = testutils.UserType{
	Handle:      "offline-access-pkce-person",
	DisplayName: "Offline Access PKCE Person",
	Schema: map[string]interface{}{
		"username": map[string]interface{}{"type": "string"},
		"password": map[string]interface{}{"type": "string", "credential": true},
		"email":    map[string]interface{}{"type": "string"},
	},
}

// offlineAccessAuthFlow requires explicit consent after authenticating the user.
var offlineAccessAuthFlow = testutils.Flow{
	Name:     "Offline Access PKCE Auth Flow",
	FlowType: "AUTHENTICATION",
	Handle:   "auth_flow_offline_access_pkce_test",
	Nodes: []map[string]interface{}{
		{"id": "start", "type": "START", "onSuccess": "sso_check"},
		{"id": "sso_check", "type": "TASK_EXECUTION",
			"executor":   map[string]interface{}{"name": "SSOCheckExecutor"},
			"properties": map[string]interface{}{"checkpointRef": "session_main"},
			"onSuccess":  "session_main", "onFailure": "prompt_credentials"},
		{"id": "prompt_credentials", "type": "PROMPT", "prompts": []map[string]interface{}{
			{"inputs": []map[string]interface{}{
				{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
				{"ref": "input_002", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
			}, "action": map[string]interface{}{"ref": "action_001", "nextNode": "credentials_auth"}},
		}},
		{"id": "credentials_auth", "type": "TASK_EXECUTION", "executor": map[string]interface{}{
			"name": "CredentialsAuthExecutor",
			"inputs": []map[string]interface{}{
				{"ref": "input_001", "identifier": "username", "type": "TEXT_INPUT", "required": true},
				{"ref": "input_002", "identifier": "password", "type": "PASSWORD_INPUT", "required": true},
			},
		}, "onSuccess": "session_main", "onIncomplete": "prompt_credentials"},
		{"id": "session_main", "type": "TASK_EXECUTION",
			"executor":  map[string]interface{}{"name": "SessionExecutor"},
			"onSuccess": "authorization_check"},
		{"id": "authorization_check", "type": "TASK_EXECUTION",
			"executor": map[string]interface{}{"name": "AuthorizationExecutor"}, "onSuccess": "consent_check"},
		{"id": "consent_check", "type": "TASK_EXECUTION", "executor": map[string]interface{}{
			"name": "ConsentExecutor",
			"inputs": []map[string]interface{}{
				{"ref": "input_f3px", "identifier": "consent_decisions", "type": "CONSENT_INPUT", "required": true},
			},
		}, "onSuccess": "auth_assert", "onIncomplete": "prompt_consent"},
		{"id": "prompt_consent", "type": "PROMPT", "prompts": []map[string]interface{}{
			{"inputs": []map[string]interface{}{
				{"ref": "input_0ho7", "identifier": "consent_decisions", "type": "CONSENT_INPUT", "required": true},
			}, "action": map[string]interface{}{"ref": "consent_action_allow", "nextNode": "consent_check"}},
			{"inputs": []map[string]interface{}{
				{"ref": "input_0ho7", "identifier": "consent_decisions", "type": "CONSENT_INPUT", "required": true},
			}, "action": map[string]interface{}{"ref": "consent_action_deny", "nextNode": "consent_check"}},
		}},
		{"id": "auth_assert", "type": "TASK_EXECUTION",
			"executor": map[string]interface{}{"name": "AuthAssertExecutor"}, "onSuccess": "end"},
		{"id": "end", "type": "END"},
	},
}

type offlineConsentPurpose struct {
	PurposeName string                  `json:"purposeName"`
	Essential   []offlineConsentElement `json:"essential"`
	Optional    []offlineConsentElement `json:"optional"`
}

type offlineConsentElement struct {
	Name string `json:"name"`
}

type OfflineAccessPKCETestSuite struct {
	suite.Suite
	client       *http.Client
	ouID         string
	entityTypeID string
	authFlowID   string
	appID        string
	userID       string
}

func TestOfflineAccessPKCETestSuite(t *testing.T) {
	suite.Run(t, new(OfflineAccessPKCETestSuite))
}

func (ts *OfflineAccessPKCETestSuite) SetupSuite() {
	ts.client = testutils.GetHTTPClient()

	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle:      "offline-access-pkce-test-ou",
		Name:        "Offline Access PKCE Test OU",
		Description: "Organization unit for offline-access PKCE integration tests",
	})
	ts.Require().NoError(err)
	ts.ouID = ouID

	offlineAccessUserType.OUID = ouID
	entityTypeID, err := testutils.CreateUserType(offlineAccessUserType)
	ts.Require().NoError(err)
	ts.entityTypeID = entityTypeID

	flowID, err := testutils.CreateFlow(offlineAccessAuthFlow)
	ts.Require().NoError(err)
	ts.authFlowID = flowID

	app := map[string]interface{}{
		"name":                      "OfflineAccessPKCETestApp",
		"description":               "Application for offline-access PKCE and refresh-rotation integration tests",
		"ouId":                      ts.ouID,
		"type":                      "fullstack",
		"authFlowId":                ts.authFlowID,
		"isRegistrationFlowEnabled": false,
		"allowedUserTypes":          []string{"offline-access-pkce-person"},
		"assertion":                 map[string]interface{}{"userAttributes": []string{"email"}},
		"loginConsent":              map[string]interface{}{"validityPeriod": 3600},
		"inboundAuthConfig": []map[string]interface{}{
			{"type": "oauth2", "config": map[string]interface{}{
				"clientId":                offlineAccessClientID,
				"redirectUris":            []string{offlineAccessRedirectURI},
				"grantTypes":              []string{"authorization_code", "refresh_token"},
				"responseTypes":           []string{"code"},
				"tokenEndpointAuthMethod": "none",
				"publicClient":            true,
				"pkceRequired":            true,
				"allowOfflineAccess":      true,
				"scopes":                  []string{"openid", "offline_access"},
				"token": map[string]interface{}{
					"refreshToken": map[string]interface{}{"validityPeriod": 3600},
				},
			}},
		},
	}
	appJSON, err := json.Marshal(app)
	ts.Require().NoError(err)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/applications", bytes.NewBuffer(appJSON))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.client.Do(req)
	ts.Require().NoError(err)
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	ts.Require().NoError(readErr)
	ts.Require().Equal(http.StatusCreated, resp.StatusCode, string(body))
	var appResponse map[string]interface{}
	ts.Require().NoError(json.Unmarshal(body, &appResponse))
	ts.appID = appResponse["id"].(string)

	readReq, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+"/applications/"+ts.appID, nil)
	ts.Require().NoError(err)
	readResp, err := ts.client.Do(readReq)
	ts.Require().NoError(err)
	readBody, err := io.ReadAll(readResp.Body)
	_ = readResp.Body.Close()
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, readResp.StatusCode, string(readBody))
	var readApp map[string]interface{}
	ts.Require().NoError(json.Unmarshal(readBody, &readApp))
	inbound, ok := readApp["inboundAuthConfig"].([]interface{})
	ts.Require().True(ok && len(inbound) == 1, "unexpected inboundAuthConfig: %s", string(readBody))
	oauthConfig := inbound[0].(map[string]interface{})["config"].(map[string]interface{})
	ts.Require().Equal(true, oauthConfig["allowOfflineAccess"], "offline access must be enabled on this client")
	ts.Require().Equal(offlineAccessClientID, oauthConfig["clientId"], "authorization must use the same registered client")
	configuredScopes, _ := oauthConfig["scopes"].([]interface{})
	ts.Require().Contains(configuredScopes, "offline_access", "offline_access must be in the client's allowed scopes")

	userID, err := testutils.CreateUser(testutils.User{
		OUID:       ouID,
		Type:       "offline-access-pkce-person",
		Attributes: json.RawMessage(`{"username":"offline_access_pkce_user","password":"OfflineAccessPkcePass1!","email":"offline-access-pkce@example.com"}`),
	})
	ts.Require().NoError(err)
	ts.userID = userID
}

func (ts *OfflineAccessPKCETestSuite) TearDownSuite() {
	if ts.userID != "" {
		_ = testutils.DeleteUser(ts.userID)
	}
	if ts.appID != "" {
		_ = testutils.DeleteApplication(ts.appID)
	}
	if ts.authFlowID != "" {
		_ = testutils.DeleteFlow(ts.authFlowID)
	}
	if ts.entityTypeID != "" {
		_ = testutils.DeleteUserType(ts.entityTypeID)
	}
	if ts.ouID != "" {
		_ = testutils.DeleteOrganizationUnit(ts.ouID)
	}
}

func (ts *OfflineAccessPKCETestSuite) approveConsent(step *testutils.FlowStep, approveOfflineAccess bool) *testutils.FlowStep {
	ts.Require().NotNil(step.Data)
	raw, ok := step.Data.AdditionalData["consentPrompt"].(string)
	ts.Require().True(ok, "expected consentPrompt in flow additionalData")
	ts.Require().Contains(raw, "offline_access", "the explicit consent prompt must include offline_access")
	var purposes []offlineConsentPurpose
	ts.Require().NoError(json.Unmarshal([]byte(raw), &purposes))
	ts.Require().NotEmpty(purposes)

	type elementDecision struct {
		Name     string `json:"name"`
		Approved bool   `json:"approved"`
	}
	type purposeDecision struct {
		PurposeName string            `json:"purposeName"`
		Approved    bool              `json:"approved"`
		Elements    []elementDecision `json:"elements"`
	}
	type decisions struct {
		Approved bool              `json:"approved"`
		Purposes []purposeDecision `json:"purposes"`
	}
	approved := decisions{Approved: true}
	for _, purpose := range purposes {
		decision := purposeDecision{PurposeName: purpose.PurposeName, Approved: true}
		for _, element := range append(append([]offlineConsentElement{}, purpose.Essential...), purpose.Optional...) {
			approved := true
			if element.Name == "offline_access" {
				approved = approveOfflineAccess
			}
			decision.Elements = append(decision.Elements, elementDecision{Name: element.Name, Approved: approved})
		}
		approved.Purposes = append(approved.Purposes, decision)
	}
	encoded, err := json.Marshal(approved)
	ts.Require().NoError(err)
	next, err := testutils.ExecuteAuthenticationFlow(step.ExecutionID, map[string]string{
		"consent_decisions": string(encoded),
	}, "consent_action_allow", step.ChallengeToken)
	ts.Require().NoError(err)
	return next
}

func (ts *OfflineAccessPKCETestSuite) authorizeWithPKCE(approveOfflineAccess bool) *testutils.TokenResponse {
	verifier, err := testutils.GenerateCodeVerifier()
	ts.Require().NoError(err)
	challenge := testutils.GenerateCodeChallenge(verifier)
	params := url.Values{}
	params.Set("client_id", offlineAccessClientID)
	params.Set("redirect_uri", offlineAccessRedirectURI)
	params.Set("response_type", "code")
	params.Set("scope", "openid email offline_access")
	params.Set("state", "offline-access-pkce-state")
	params.Set("code_challenge", challenge)
	params.Set("code_challenge_method", "S256")
	params.Set("prompt", "consent")
	req, err := http.NewRequest(http.MethodGet, testutils.TestServerURL+"/oauth2/authorize?"+params.Encode(), nil)
	ts.Require().NoError(err)
	authorizeClient := *ts.client
	authorizeClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := authorizeClient.Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	ts.Require().Equal(http.StatusFound, resp.StatusCode)

	authID, executionID, err := testutils.ExtractAuthData(resp.Header.Get("Location"))
	ts.Require().NoError(err)
	initial, err := testutils.ExecuteAuthenticationFlow(executionID, nil, "")
	ts.Require().NoError(err)
	credentials, err := testutils.ExecuteAuthenticationFlow(executionID, map[string]string{
		"username": offlineAccessUsername,
		"password": offlineAccessPassword,
	}, "action_001", initial.ChallengeToken)
	ts.Require().NoError(err)
	ts.Require().NotEqual("COMPLETE", credentials.FlowStatus, "first offline grant must request explicit consent")
	completed := ts.approveConsent(credentials, approveOfflineAccess)
	ts.Require().Equal("COMPLETE", completed.FlowStatus)
	ts.Require().NotEmpty(completed.Assertion)

	authzResp, err := testutils.CompleteAuthorization(authID, completed.Assertion)
	ts.Require().NoError(err)
	code, err := testutils.ExtractAuthorizationCode(authzResp.RedirectURI)
	ts.Require().NoError(err)

	tokenResult, err := testutils.RequestTokenWithPKCE(
		offlineAccessClientID, "", code, offlineAccessRedirectURI, "authorization_code", verifier)
	ts.Require().NoError(err)
	ts.Require().Equal(http.StatusOK, tokenResult.StatusCode, string(tokenResult.Body))
	ts.Require().NotNil(tokenResult.Token)
	if approveOfflineAccess {
		ts.Require().NotEmpty(tokenResult.Token.RefreshToken)
	} else {
		ts.Empty(tokenResult.Token.RefreshToken, "denying offline_access must not issue a refresh token")
	}
	return tokenResult.Token
}

func (ts *OfflineAccessPKCETestSuite) refresh(refreshToken string) (int, map[string]interface{}) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", offlineAccessClientID)
	req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/oauth2/token", bytes.NewBufferString(form.Encode()))
	ts.Require().NoError(err)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := ts.client.Do(req)
	ts.Require().NoError(err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	ts.Require().NoError(err)
	var decoded map[string]interface{}
	ts.Require().NoError(json.Unmarshal(body, &decoded), string(body))
	return resp.StatusCode, decoded
}

type concurrentRefreshResult struct {
	status int
	body   map[string]interface{}
	err    error
}

func (ts *OfflineAccessPKCETestSuite) refreshConcurrently(refreshToken string) []concurrentRefreshResult {
	start := make(chan struct{})
	results := make(chan concurrentRefreshResult, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			form := url.Values{}
			form.Set("grant_type", "refresh_token")
			form.Set("refresh_token", refreshToken)
			form.Set("client_id", offlineAccessClientID)
			req, err := http.NewRequest(http.MethodPost, testutils.TestServerURL+"/oauth2/token", bytes.NewBufferString(form.Encode()))
			if err != nil {
				results <- concurrentRefreshResult{err: err}
				return
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err := ts.client.Do(req)
			if err != nil {
				results <- concurrentRefreshResult{err: err}
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				results <- concurrentRefreshResult{status: resp.StatusCode, err: err}
				return
			}
			var decoded map[string]interface{}
			if err := json.Unmarshal(body, &decoded); err != nil {
				results <- concurrentRefreshResult{status: resp.StatusCode, err: fmt.Errorf("decode refresh response: %w: %s", err, string(body))}
				return
			}
			results <- concurrentRefreshResult{status: resp.StatusCode, body: decoded}
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	out := make([]concurrentRefreshResult, 0, 2)
	for result := range results {
		out = append(out, result)
	}
	return out
}

func (ts *OfflineAccessPKCETestSuite) TestConcurrentRefreshRotationConsumesTokenOnceAndRevokesFamily() {
	initial := ts.authorizeWithPKCE(true)
	results := ts.refreshConcurrently(initial.RefreshToken)
	ts.Require().Len(results, 2)

	successes := make([]map[string]interface{}, 0, 1)
	invalidGrants := 0
	for _, result := range results {
		ts.Require().NoError(result.err)
		switch result.status {
		case http.StatusOK:
			successes = append(successes, result.body)
		case http.StatusBadRequest:
			ts.Equal("invalid_grant", result.body["error"], "losing concurrent refresh must be rejected as a replay")
			invalidGrants++
		default:
			ts.Failf("unexpected concurrent refresh response", "status=%d body=%v", result.status, result.body)
		}
	}
	ts.Require().LessOrEqual(len(successes), 1,
		"concurrent redemption must never issue two successful refresh responses")
	ts.Require().GreaterOrEqual(invalidGrants, 1,
		"at least one competing request must be rejected as a replay")

	// The replay revokes the whole token family. Depending on scheduling, the losing request may
	// revoke the family before the winner's response is committed, so zero successful responses is
	// also a safe outcome. In either case, no token from the raced family may remain usable.
	probeToken := initial.RefreshToken
	if len(successes) == 1 {
		rotatedRefresh, ok := successes[0]["refresh_token"].(string)
		ts.Require().True(ok && rotatedRefresh != "", "the winning response must contain its rotated refresh token")
		probeToken = rotatedRefresh
	}
	status, familyReplay := ts.refresh(probeToken)
	ts.Require().Equal(http.StatusBadRequest, status, "%v", familyReplay)
	ts.Equal("invalid_grant", familyReplay["error"])
}

func (ts *OfflineAccessPKCETestSuite) TestAuthorizationCodePKCEOfflineAccessRotatesAndRevokesRefreshFamily() {
	initial := ts.authorizeWithPKCE(true)
	initialAccess, err := testutils.DecodeJWT(initial.AccessToken)
	ts.Require().NoError(err)
	initialRefresh, err := testutils.DecodeJWT(initial.RefreshToken)
	ts.Require().NoError(err)

	sid, _ := initialAccess.Additional["sid"].(string)
	tfid, _ := initialAccess.Additional["tfid"].(string)
	consentID, _ := initialAccess.Additional["consent_id"].(string)
	ts.Require().NotEmpty(sid, "offline access token must name its independent session")
	ts.Require().NotEmpty(tfid, "offline access token must have an independent token family")
	ts.Require().NotEmpty(consentID, "offline access token must bind the approved consent")
	ts.Equal(sid, initialRefresh.Additional["sid"])
	ts.Equal(tfid, initialRefresh.Additional["tfid"])
	ts.Equal(consentID, initialRefresh.Additional["consent_id"])

	// The interactive SSO origin can end independently; the offline session and its refresh family must survive.
	admin := testutils.GetHTTPClient()
	var beforeLogout testutils.SessionListView
	status, raw, listErr := testutils.GetSessions(admin,
		"/sessions?userId="+url.QueryEscape(ts.userID), &beforeLogout)
	ts.Require().NoError(listErr)
	ts.Require().Equal(http.StatusOK, status, raw)
	var originSessionID string
	var offlineSessionListed bool
	for _, listed := range beforeLogout.Sessions {
		if listed.Type == "SSO" && listed.ID != sid {
			originSessionID = listed.ID
		}
		if listed.ID == sid {
			offlineSessionListed = true
			ts.Equal("OFFLINE", listed.Type)
		}
	}
	ts.Require().NotEmpty(originSessionID, "the sign-in must have a distinct interactive SSO session")
	ts.Require().True(offlineSessionListed, "the independent offline session must be listed")
	revokeStatus, revokeBody, revokeErr := testutils.DeleteSessions(admin, "/sessions/"+url.PathEscape(originSessionID))
	ts.Require().NoError(revokeErr)
	ts.Require().Equal(http.StatusOK, revokeStatus, revokeBody)
	var revokedOrigin testutils.SessionRevocationView
	ts.Require().NoError(json.Unmarshal([]byte(revokeBody), &revokedOrigin), revokeBody)
	ts.Require().Len(revokedOrigin.Sessions, 1)
	ts.Equal(originSessionID, revokedOrigin.Sessions[0].ID)
	var afterLogout testutils.SessionListView
	status, raw, listErr = testutils.GetSessions(admin,
		"/sessions?userId="+url.QueryEscape(ts.userID), &afterLogout)
	ts.Require().NoError(listErr)
	ts.Require().Equal(http.StatusOK, status, raw)
	var offlineStillListed bool
	for _, listed := range afterLogout.Sessions {
		if listed.ID == sid && listed.Type == "OFFLINE" {
			offlineStillListed = true
		}
		ts.NotEqual(originSessionID, listed.ID, "the interactive SSO session must be gone")
	}
	ts.True(offlineStillListed, "interactive logout must leave the independent offline session alive")

	status, rotated := ts.refresh(initial.RefreshToken)
	ts.Require().Equal(http.StatusOK, status, "%v", rotated)
	rotatedAccessToken, ok := rotated["access_token"].(string)
	ts.Require().True(ok)
	rotatedRefreshToken, ok := rotated["refresh_token"].(string)
	ts.Require().True(ok)
	ts.NotEqual(initial.RefreshToken, rotatedRefreshToken, "refresh grant must rotate the token")
	rotatedIDToken, ok := rotated["id_token"].(string)
	ts.Require().True(ok, "openid refresh must return an ID token")

	rotatedAccess, err := testutils.DecodeJWT(rotatedAccessToken)
	ts.Require().NoError(err)
	rotatedRefresh, err := testutils.DecodeJWT(rotatedRefreshToken)
	ts.Require().NoError(err)
	ts.Equal(sid, rotatedAccess.Additional["sid"])
	ts.Equal(tfid, rotatedAccess.Additional["tfid"])
	ts.Equal(consentID, rotatedAccess.Additional["consent_id"])
	ts.Equal(sid, rotatedRefresh.Additional["sid"])
	ts.Equal(tfid, rotatedRefresh.Additional["tfid"])
	ts.Equal(consentID, rotatedRefresh.Additional["consent_id"])
	rotatedID, err := testutils.DecodeJWT(rotatedIDToken)
	ts.Require().NoError(err)
	ts.Equal(sid, rotatedID.Additional["sid"])
	ts.Equal(consentID, rotatedID.Additional["consent_id"])

	// Reusing the consumed token must fail and revoke the entire offline token family.
	status, replay := ts.refresh(initial.RefreshToken)
	ts.Require().Equal(http.StatusBadRequest, status, "%v", replay)
	ts.Equal("invalid_grant", replay["error"])
	status, familyReplay := ts.refresh(rotatedRefreshToken)
	ts.Require().Equal(http.StatusBadRequest, status, "%v", familyReplay)
	ts.Equal("invalid_grant", familyReplay["error"])

	// Re-consent can establish a fresh offline family, while withdrawing the durable offline element
	// must revoke that family and remove the OFFLINE session.
	regranted := ts.authorizeWithPKCE(true)
	regrantedAccess, err := testutils.DecodeJWT(regranted.AccessToken)
	ts.Require().NoError(err)
	regrantedSID, _ := regrantedAccess.Additional["sid"].(string)
	ts.Require().NotEmpty(regrantedSID)
	ts.Require().NotEmpty(regranted.RefreshToken)

	withdrawn := ts.authorizeWithPKCE(false)
	ts.Require().Empty(withdrawn.RefreshToken)
	status, revokedByConsent := ts.refresh(regranted.RefreshToken)
	ts.Require().Equal(http.StatusBadRequest, status, "%v", revokedByConsent)
	ts.Equal("invalid_grant", revokedByConsent["error"])

	var afterWithdrawal testutils.SessionListView
	status, raw, listErr = testutils.GetSessions(admin,
		"/sessions?userId="+url.QueryEscape(ts.userID), &afterWithdrawal)
	ts.Require().NoError(listErr)
	ts.Require().Equal(http.StatusOK, status, raw)
	for _, listed := range afterWithdrawal.Sessions {
		ts.NotEqual(regrantedSID, listed.ID, "withdrawing offline_access must terminate its OFFLINE session")
	}
}
