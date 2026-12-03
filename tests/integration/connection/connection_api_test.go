// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package connection provides integration tests for the /connections API: the unified
// vendor-scoped CRUD + flat listing surface that fronts the identity-provider and
// notification-sender services.
package connection

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

var testServerURL = testutils.TestServerURL

// connectionListResponse mirrors backend/internal/connection/models.go connectionListResponse.
type connectionListResponse struct {
	TotalResults int                  `json:"totalResults"`
	StartIndex   int                  `json:"startIndex"`
	Count        int                  `json:"count"`
	Connections  []connectionInstance `json:"connections"`
}

type connectionInstance struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	OUID        string   `json:"ouId,omitempty"`
	Type        string   `json:"type"`
	Categories  []string `json:"categories"`
}

// errorResponse mirrors the standard API error envelope.
type errorResponse struct {
	Code        string `json:"code"`
	Description struct {
		Key string `json:"key"`
	} `json:"description"`
}

// httpResult captures a decoded response body alongside its status code.
type httpResult struct {
	status int
	body   []byte
}

func (r httpResult) errorCode() string {
	var e errorResponse
	_ = json.Unmarshal(r.body, &e)
	return e.Code
}

// errorMessageKey returns the response's i18n description key, which (unlike errorCode, shared by
// every attribute-configuration validation class) identifies which specific validation rejected the
// request.
func (r httpResult) errorMessageKey() string {
	var e errorResponse
	_ = json.Unmarshal(r.body, &e)
	return e.Description.Key
}

func (r httpResult) decode(v interface{}) error {
	return json.Unmarshal(r.body, v)
}

func doRequest(method, path string, body interface{}) (httpResult, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return httpResult{}, fmt.Errorf("failed to marshal body: %w", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, testServerURL+path, reader)
	if err != nil {
		return httpResult{}, fmt.Errorf("failed to create request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := testutils.GetHTTPClient()
	resp, err := client.Do(req)
	if err != nil {
		return httpResult{}, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpResult{}, fmt.Errorf("failed to read response body: %w", err)
	}
	return httpResult{status: resp.StatusCode, body: respBody}, nil
}

// ownedBy returns body as a JSON object that names ouID as the owning organization unit, unless it already
// names one. Every connection needs an owner, so the requests that are not about ownership go through it, which
// keeps them from failing on the missing ouId instead of what they check. A body that is not a JSON object fails
// the test.
func ownedBy(t *testing.T, ouID string, body interface{}) interface{} {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err, "the request body cannot be marshaled")
	var object map[string]interface{}
	require.NoError(t, json.Unmarshal(raw, &object), "the request body is not a JSON object")
	if existing, ok := object["ouId"].(string); !ok || existing == "" {
		object["ouId"] = ouID
	}
	return object
}

// --- Vendor request/response shapes (mirror backend/internal/connection/*.go wire format) ---

type googleConnectionRequest struct {
	Name                   string                            `json:"name"`
	OUID                   string                            `json:"ouId,omitempty"`
	ClientID               string                            `json:"clientId"`
	ClientSecret           string                            `json:"clientSecret,omitempty"`
	RedirectURI            string                            `json:"redirectUri"`
	Scopes                 []string                          `json:"scopes,omitempty"`
	AttributeConfiguration *testutils.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

type githubConnectionRequest struct {
	Name                   string                            `json:"name"`
	OUID                   string                            `json:"ouId,omitempty"`
	ClientID               string                            `json:"clientId"`
	ClientSecret           string                            `json:"clientSecret,omitempty"`
	RedirectURI            string                            `json:"redirectUri"`
	AttributeConfiguration *testutils.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

type oidcConnectionRequest struct {
	Name                   string                            `json:"name"`
	OUID                   string                            `json:"ouId,omitempty"`
	ClientID               string                            `json:"clientId"`
	ClientSecret           string                            `json:"clientSecret,omitempty"`
	RedirectURI            string                            `json:"redirectUri"`
	AuthorizationEndpoint  string                            `json:"authorizationEndpoint"`
	TokenEndpoint          string                            `json:"tokenEndpoint"`
	Scopes                 []string                          `json:"scopes,omitempty"`
	AttributeConfiguration *testutils.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

type oauthConnectionRequest struct {
	Name                   string                            `json:"name"`
	OUID                   string                            `json:"ouId,omitempty"`
	ClientID               string                            `json:"clientId"`
	ClientSecret           string                            `json:"clientSecret,omitempty"`
	RedirectURI            string                            `json:"redirectUri"`
	AuthorizationEndpoint  string                            `json:"authorizationEndpoint"`
	TokenEndpoint          string                            `json:"tokenEndpoint"`
	UserInfoEndpoint       string                            `json:"userInfoEndpoint"`
	Scopes                 []string                          `json:"scopes,omitempty"`
	AttributeConfiguration *testutils.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

type twilioConnectionRequest struct {
	Name       string `json:"name"`
	OUID       string `json:"ouId,omitempty"`
	AccountSID string `json:"accountSid"`
	AuthToken  string `json:"authToken,omitempty"`
	SenderID   string `json:"senderId"`
}

type vonageConnectionRequest struct {
	Name      string `json:"name"`
	OUID      string `json:"ouId,omitempty"`
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret,omitempty"`
	SenderID  string `json:"senderId"`
}

type smsGatewayConnectionRequest struct {
	Name           string                  `json:"name"`
	OUID           string                  `json:"ouId,omitempty"`
	URL            string                  `json:"url"`
	HTTPMethod     string                  `json:"httpMethod,omitempty"`
	HTTPHeaders    string                  `json:"httpHeaders,omitempty"`
	Authentication *outboundAuthentication `json:"authentication,omitempty"`
}

type smtpConnectionRequest struct {
	Name           string                  `json:"name"`
	OUID           string                  `json:"ouId,omitempty"`
	Host           string                  `json:"host"`
	Port           int                     `json:"port"`
	FromAddress    string                  `json:"fromAddress"`
	FromName       string                  `json:"fromName,omitempty"`
	TLS            string                  `json:"tls,omitempty"`
	Authentication *outboundAuthentication `json:"authentication,omitempty"`
}

// authenticationEndpointRequest is the create/update payload for an authentication endpoint connection.
type authenticationEndpointRequest struct {
	Name           string                  `json:"name"`
	OUID           string                  `json:"ouId,omitempty"`
	URL            string                  `json:"url"`
	TimeoutMS      int                     `json:"timeoutMs,omitempty"`
	Authentication *outboundAuthentication `json:"authentication,omitempty"`
}

// customIdentityProviderRequest is the create/update payload for an Identity Provider (Custom) connection.
type customIdentityProviderRequest struct {
	Name           string                  `json:"name"`
	Description    string                  `json:"description,omitempty"`
	OUID           string                  `json:"ouId,omitempty"`
	InitiateURL    string                  `json:"initiateUrl"`
	URL            string                  `json:"url"`
	TimeoutMS      int                     `json:"timeoutMs,omitempty"`
	Authentication *outboundAuthentication `json:"authentication,omitempty"`
}

// outboundAuthentication is the discriminated authentication block shared by every connection
// vendor that dials out with credentials.
type outboundAuthentication struct {
	Type       string            `json:"type"`
	Properties map[string]string `json:"properties,omitempty"`
}

// basicAuth builds the authentication block for the basic method. An empty password omits the
// field, which is how an update asks to keep the stored secret.
func basicAuth(username, password string) *outboundAuthentication {
	properties := map[string]string{"username": username}
	if password != "" {
		properties["password"] = password
	}
	return &outboundAuthentication{Type: "basic", Properties: properties}
}

// connectionResponse is a superset response shape covering all vendors' fields, used to
// decode any vendor's response without a per-vendor struct.
type connectionResponse struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OUID         string `json:"ouId,omitempty"`
	Type         string `json:"type"`
	ClientID     string `json:"clientId,omitempty"`
	ClientSecret string `json:"clientSecret,omitempty"`
	AccountSID   string `json:"accountSid,omitempty"`
	AuthToken    string `json:"authToken,omitempty"`
	APIKey       string `json:"apiKey,omitempty"`
	APISecret    string `json:"apiSecret,omitempty"`
	SenderID     string `json:"senderId,omitempty"`
	URL          string `json:"url,omitempty"`
	InitiateURL  string `json:"initiateUrl,omitempty"`
	TimeoutMS    int    `json:"timeoutMs,omitempty"`
	HTTPHeaders  string `json:"httpHeaders,omitempty"`

	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	FromAddress string `json:"fromAddress,omitempty"`
	FromName    string `json:"fromName,omitempty"`
	TLS         string `json:"tls,omitempty"`

	Authentication *outboundAuthentication `json:"authentication,omitempty"`

	Scopes                 []string                          `json:"scopes,omitempty"`
	AttributeConfiguration *testutils.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

const maskedSecretValue = "******"

type ConnectionAPITestSuite struct {
	suite.Suite
	ouID                  string
	userTypeID            string
	userTypeName          string
	authzResourceServerID string
	authzRoleID           string
	authzGroupID          string
	childOUID             string
	childRoleID           string
	childGroupID          string
	childResourceServerID string
}

func TestConnectionAPISuite(t *testing.T) {
	suite.Run(t, new(ConnectionAPITestSuite))
}

// attributeConfigOU and attributeConfigUserType back the attributeConfiguration cases, which need a
// real user type to validate mapping targets against. The type declares email required and unique so
// that its presence does not suppress the deployment-wide email account-linking default: seeding reads
// every user type and skips linking if any one of them allows duplicate emails.
var attributeConfigOU = testutils.OrganizationUnit{
	Handle:      "connection-attr-config-ou",
	Name:        "Connection Attribute Config OU",
	Description: "Organization unit for connection attributeConfiguration tests",
	Parent:      nil,
}

// attributeConfigChildOU sits under attributeConfigOU. Its role and group are outside the parent's
// organization unit, and the parent's role can be shared into it.
var attributeConfigChildOU = testutils.OrganizationUnit{
	Handle:      "connection-attr-config-child-ou",
	Name:        "Connection Attribute Config Child OU",
	Description: "Child organization unit for connection authorization mapping tests",
}

var attributeConfigUserType = testutils.UserType{
	Handle:      "connection_attr_person",
	DisplayName: "Connection Attr Person",
	Schema: map[string]interface{}{
		"username":  map[string]interface{}{"type": "string", "required": true, "unique": true},
		"email":     map[string]interface{}{"type": "string", "required": true, "unique": true},
		"firstName": map[string]interface{}{"type": "string"},
		"lastName":  map[string]interface{}{"type": "string"},
		"password":  map[string]interface{}{"type": "string", "credential": true},
	},
}

func (s *ConnectionAPITestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(attributeConfigOU)
	s.Require().NoError(err, "failed to create organization unit")
	s.ouID = ouID

	userType := attributeConfigUserType
	userType.OUID = ouID
	userTypeID, err := testutils.CreateUserType(userType)
	s.Require().NoError(err, "failed to create user type")
	s.userTypeID = userTypeID
	s.userTypeName = userType.Handle

	rsID, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name:       "Connection Attribute Config API",
		Identifier: "connection-attr-config-api",
		OUID:       ouID,
	}, []testutils.Action{{Name: "Read", Handle: "read", Description: "Read access"}})
	s.Require().NoError(err, "failed to create resource server")
	s.authzResourceServerID = rsID

	roleID, err := testutils.CreateRole(testutils.Role{Name: "Connection Attr Config Role", OUID: ouID})
	s.Require().NoError(err, "failed to create role")
	s.authzRoleID = roleID

	groupID, err := testutils.CreateGroup(testutils.Group{Name: "Connection Attr Config Group", OUID: ouID})
	s.Require().NoError(err, "failed to create group")
	s.authzGroupID = groupID

	childOU := attributeConfigChildOU
	childOU.Parent = &ouID
	childOUID, err := testutils.CreateOrganizationUnit(childOU)
	s.Require().NoError(err, "failed to create child organization unit")
	s.childOUID = childOUID

	childRoleID, err := testutils.CreateRole(testutils.Role{Name: "Connection Attr Config Child Role", OUID: childOUID})
	s.Require().NoError(err, "failed to create child role")
	s.childRoleID = childRoleID

	childGroupID, err := testutils.CreateGroup(
		testutils.Group{Name: "Connection Attr Config Child Group", OUID: childOUID})
	s.Require().NoError(err, "failed to create child group")
	s.childGroupID = childGroupID

	childRSID, err := testutils.CreateResourceServerWithActions(testutils.ResourceServer{
		Name:       "Connection Attribute Config Child API",
		Identifier: "connection-attr-config-child-api",
		OUID:       childOUID,
	}, []testutils.Action{{Name: "Read", Handle: "read", Description: "Read access"}})
	s.Require().NoError(err, "failed to create child resource server")
	s.childResourceServerID = childRSID
}

func (s *ConnectionAPITestSuite) TearDownSuite() {
	if s.childResourceServerID != "" {
		if err := testutils.DeleteResourceServer(s.childResourceServerID); err != nil {
			s.T().Logf("failed to delete child resource server: %v", err)
		}
	}
	if s.childGroupID != "" {
		if err := testutils.DeleteGroup(s.childGroupID); err != nil {
			s.T().Logf("failed to delete child group: %v", err)
		}
	}
	if s.childRoleID != "" {
		if err := testutils.DeleteRole(s.childRoleID); err != nil {
			s.T().Logf("failed to delete child role: %v", err)
		}
	}
	if s.childOUID != "" {
		if err := testutils.DeleteOrganizationUnit(s.childOUID); err != nil {
			s.T().Logf("failed to delete child organization unit: %v", err)
		}
	}
	if s.authzGroupID != "" {
		if err := testutils.DeleteGroup(s.authzGroupID); err != nil {
			s.T().Logf("failed to delete group: %v", err)
		}
	}
	if s.authzRoleID != "" {
		if err := testutils.DeleteRole(s.authzRoleID); err != nil {
			s.T().Logf("failed to delete role: %v", err)
		}
	}
	if s.authzResourceServerID != "" {
		if err := testutils.DeleteResourceServer(s.authzResourceServerID); err != nil {
			s.T().Logf("failed to delete resource server: %v", err)
		}
	}
	if s.userTypeID != "" {
		if err := testutils.DeleteUserType(s.userTypeID); err != nil {
			s.T().Logf("failed to delete user type: %v", err)
		}
	}
	if s.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(s.ouID); err != nil {
			s.T().Logf("failed to delete organization unit: %v", err)
		}
	}
}

// createConnection posts to /connections/{vendor} and returns the decoded response.
func (s *ConnectionAPITestSuite) createConnection(vendor string, body interface{}) connectionResponse {
	s.T().Helper()
	res, err := doRequest(http.MethodPost, "/connections/"+vendor, ownedBy(s.T(), s.ouID, body))
	s.Require().NoError(err)
	s.Require().Equal(http.StatusCreated, res.status, "create %s: %s", vendor, string(res.body))
	var resp connectionResponse
	s.Require().NoError(res.decode(&resp))
	return resp
}

func (s *ConnectionAPITestSuite) deleteConnection(vendor, id string) {
	s.T().Helper()
	res, err := doRequest(http.MethodDelete, "/connections/"+vendor+"/"+id, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusNoContent, res.status)
}

// --- CRUD happy paths, one per vendor family ---

func (s *ConnectionAPITestSuite) TestGoogleCRUDRoundTrip() {
	created := s.createConnection("google", googleConnectionRequest{
		Name: "Test Google", ClientID: "g-client", ClientSecret: "g-secret",
		RedirectURI: "https://localhost:3000/google/callback", Scopes: []string{"openid", "email"},
	})
	defer s.deleteConnection("google", created.ID)

	s.Equal("google", created.Type)
	s.Equal("g-client", created.ClientID)
	s.Equal(maskedSecretValue, created.ClientSecret, "secret must be masked on create response")

	res, err := doRequest(http.MethodGet, "/connections/google/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Equal("Test Google", fetched.Name)
	s.Equal(maskedSecretValue, fetched.ClientSecret)

	// Update omitting the secret must keep the stored value (secret-preserving update).
	updateRes, err := doRequest(http.MethodPut, "/connections/google/"+created.ID, googleConnectionRequest{
		Name: "Test Google Renamed", ClientID: "g-client", RedirectURI: "https://localhost:3000/google/callback",
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))
	var updated connectionResponse
	s.Require().NoError(updateRes.decode(&updated))
	s.Equal("Test Google Renamed", updated.Name)
	s.Equal(maskedSecretValue, updated.ClientSecret)
}

func (s *ConnectionAPITestSuite) TestGitHubCreateAndGet() {
	created := s.createConnection("github", githubConnectionRequest{
		Name: "Test GitHub", ClientID: "gh-client", ClientSecret: "gh-secret",
		RedirectURI: "https://localhost:3000/github/callback",
	})
	defer s.deleteConnection("github", created.ID)

	s.Equal("github", created.Type)
	s.Equal(maskedSecretValue, created.ClientSecret)
}

func (s *ConnectionAPITestSuite) TestOIDCCreateAndGet() {
	created := s.createConnection("oidc", oidcConnectionRequest{
		Name: "Test OIDC", ClientID: "oidc-client", ClientSecret: "oidc-secret",
		RedirectURI:           "https://localhost:3000/oidc/callback",
		AuthorizationEndpoint: "https://issuer.example.com/authorize",
		TokenEndpoint:         "https://issuer.example.com/token",
	})
	defer s.deleteConnection("oidc", created.ID)

	s.Equal("oidc", created.Type)
}

func (s *ConnectionAPITestSuite) TestOAuthCreateAndGet() {
	created := s.createConnection("oauth", oauthConnectionRequest{
		Name: "Test OAuth", ClientID: "oauth-client", ClientSecret: "oauth-secret",
		RedirectURI:           "https://localhost:3000/oauth/callback",
		AuthorizationEndpoint: "https://issuer.example.com/authorize",
		TokenEndpoint:         "https://issuer.example.com/token",
		UserInfoEndpoint:      "https://issuer.example.com/userinfo",
	})
	defer s.deleteConnection("oauth", created.ID)

	s.Equal("oauth", created.Type)
}

func (s *ConnectionAPITestSuite) TestTwilioCRUDRoundTripWithSecretMasking() {
	created := s.createConnection("twilio", twilioConnectionRequest{
		Name: "Test Twilio", AccountSID: "AC00000000000000000000000000000000",
		AuthToken: "tw-token", SenderID: "+15005550006",
	})
	defer s.deleteConnection("twilio", created.ID)

	s.Equal("twilio", created.Type)
	s.Equal(maskedSecretValue, created.AuthToken)

	// Omitting authToken on update must preserve the stored value.
	updateRes, err := doRequest(http.MethodPut, "/connections/twilio/"+created.ID, twilioConnectionRequest{
		Name: "Test Twilio Renamed", AccountSID: "AC00000000000000000000000000000000", SenderID: "+15005550006",
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))
	var updated connectionResponse
	s.Require().NoError(updateRes.decode(&updated))
	s.Equal("Test Twilio Renamed", updated.Name)
	s.Equal(maskedSecretValue, updated.AuthToken)
}

func (s *ConnectionAPITestSuite) TestVonageCreateAndGet() {
	created := s.createConnection("vonage", vonageConnectionRequest{
		Name: "Test Vonage", APIKey: "vo-key", APISecret: "vo-secret", SenderID: "ThunderID",
	})
	defer s.deleteConnection("vonage", created.ID)

	s.Equal("vonage", created.Type)
	s.Equal(maskedSecretValue, created.APISecret)
}

func (s *ConnectionAPITestSuite) TestSMSGatewayCRUDRoundTrip() {
	created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
		Name: "Test SMS Gateway", URL: "https://sms.example.com/send", HTTPMethod: "POST",
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-First-Key": "first-secret", "X-Second-Key": "second-secret",
		}},
	})
	defer s.deleteConnection("sms-gateway", created.ID)

	s.Equal("sms-gateway", created.Type)
	s.Equal("https://sms.example.com/send", created.URL)
	s.Require().NotNil(created.Authentication)
	s.Equal(map[string]string{
		"X-First-Key": maskedSecretValue, "X-Second-Key": maskedSecretValue,
	}, created.Authentication.Properties)

	res, err := doRequest(http.MethodGet, "/connections/sms-gateway/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Equal("https://sms.example.com/send", fetched.URL)
	s.Equal(created.Authentication.Properties, fetched.Authentication.Properties)

	updateRes, err := doRequest(http.MethodPut, "/connections/sms-gateway/"+created.ID,
		smsGatewayConnectionRequest{
			Name: "Test SMS Gateway", URL: "https://sms.example.com/send", HTTPMethod: "POST",
			Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
				"X-Second-Key": maskedSecretValue, "X-Third-Key": "third-secret",
			}},
		})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))
	var updated connectionResponse
	s.Require().NoError(updateRes.decode(&updated))
	s.Require().NotNil(updated.Authentication)
	s.Equal(map[string]string{
		"X-Second-Key": maskedSecretValue, "X-Third-Key": maskedSecretValue,
	}, updated.Authentication.Properties)

	deleteHeadersRes, err := doRequest(http.MethodPut, "/connections/sms-gateway/"+created.ID,
		map[string]interface{}{
			"name":           "Test SMS Gateway",
			"url":            "https://sms.example.com/send",
			"httpMethod":     "POST",
			"authentication": outboundAuthentication{Type: "none"},
		})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, deleteHeadersRes.status, string(deleteHeadersRes.body))
	var withoutHeaders connectionResponse
	s.Require().NoError(deleteHeadersRes.decode(&withoutHeaders))
	s.Require().NotNil(withoutHeaders.Authentication)
	s.Equal("none", withoutHeaders.Authentication.Type)
}

func (s *ConnectionAPITestSuite) TestSMSGatewayAuthenticationUpdateRequiresFreshHeadersForNewURL() {
	created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
		Name: "SMS Gateway Credential Update", URL: "https://sms.example.com/send", HTTPMethod: "POST",
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-API-Key": "original-key",
		}},
	})
	defer s.deleteConnection("sms-gateway", created.ID)
	path := "/connections/sms-gateway/" + created.ID

	unchanged, err := doRequest(http.MethodPut, path, smsGatewayConnectionRequest{
		Name: "SMS Gateway Credential Update", URL: "https://sms.example.com/send", HTTPMethod: "POST",
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, unchanged.status, string(unchanged.body))
	var retained connectionResponse
	s.Require().NoError(unchanged.decode(&retained))
	s.Equal(maskedSecretValue, retained.Authentication.Properties["X-Api-Key"])

	for _, authentication := range []*outboundAuthentication{
		nil,
		{Type: "api_key", Properties: map[string]string{"X-API-Key": maskedSecretValue}},
	} {
		rejected, requestErr := doRequest(http.MethodPut, path, smsGatewayConnectionRequest{
			Name: "SMS Gateway Credential Update", URL: "https://other.example.com/send", HTTPMethod: "POST",
			Authentication: authentication,
		})
		s.Require().NoError(requestErr)
		s.Equal(http.StatusBadRequest, rejected.status, string(rejected.body))
	}

	updated, err := doRequest(http.MethodPut, path, smsGatewayConnectionRequest{
		Name: "SMS Gateway Credential Update", URL: "https://other.example.com/send", HTTPMethod: "POST",
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-API-Key": "replacement-key",
		}},
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updated.status, string(updated.body))
	var result connectionResponse
	s.Require().NoError(updated.decode(&result))
	s.Equal("https://other.example.com/send", result.URL)
	s.Equal(maskedSecretValue, result.Authentication.Properties["X-Api-Key"])
}

func (s *ConnectionAPITestSuite) TestSMSGatewayRejectsInvalidAPIKeyHeaders() {
	tests := []struct {
		name    string
		headers map[string]string
	}{
		{"invalid name", map[string]string{"X Key": "secret"}},
		{"invalid value", map[string]string{"X-Key": "line1\r\nline2"}},
		{"reserved header", map[string]string{"Connection": "keep-alive"}},
		{"masked value", map[string]string{"X-Key": maskedSecretValue}},
		{"duplicate canonical names", map[string]string{"x-key": "one", "X-Key": "two"}},
	}
	for _, test := range tests {
		s.Run(test.name, func() {
			response, err := doRequest(http.MethodPost, "/connections/sms-gateway",
				ownedBy(s.T(), s.ouID, smsGatewayConnectionRequest{
					Name: "Invalid SMS Gateway Headers", URL: "https://sms.example.com/send", HTTPMethod: "POST",
					Authentication: &outboundAuthentication{Type: "api_key", Properties: test.headers},
				}))
			s.Require().NoError(err)
			s.Equal(http.StatusBadRequest, response.status, string(response.body))
		})
	}
}

func (s *ConnectionAPITestSuite) TestSMSGatewayGeneralHeadersRemainSeparateFromAuthentication() {
	created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
		Name: "SMS Gateway Separate Headers", URL: "https://sms.example.com/send", HTTPMethod: "POST",
		HTTPHeaders: "X-Campaign-ID: campaign-1",
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-API-Key": "secret",
		}},
	})
	defer s.deleteConnection("sms-gateway", created.ID)
	s.Equal("X-Campaign-ID: campaign-1", created.HTTPHeaders)
	s.Equal(maskedSecretValue, created.Authentication.Properties["X-Api-Key"])

	response, err := doRequest(http.MethodPut, "/connections/sms-gateway/"+created.ID,
		smsGatewayConnectionRequest{
			Name: "SMS Gateway Separate Headers", URL: "https://sms.example.com/send", HTTPMethod: "POST",
			HTTPHeaders: "X-Campaign-ID: campaign-2",
		})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, response.status, string(response.body))
	var updated connectionResponse
	s.Require().NoError(response.decode(&updated))
	s.Equal("X-Campaign-ID: campaign-2", updated.HTTPHeaders)
	s.Equal(maskedSecretValue, updated.Authentication.Properties["X-Api-Key"])
}

func (s *ConnectionAPITestSuite) TestSMSGatewayURLChangeRetainsGeneralHeaders() {
	created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
		Name: "SMS Gateway URL Change", URL: "https://sms.example.com/send", HTTPMethod: "POST",
		HTTPHeaders: "X-Campaign-ID: campaign-1",
	})
	defer s.deleteConnection("sms-gateway", created.ID)

	response, err := doRequest(http.MethodPut, "/connections/sms-gateway/"+created.ID,
		smsGatewayConnectionRequest{
			Name: "SMS Gateway URL Change", URL: "https://other.example.com/send", HTTPMethod: "POST",
		})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, response.status, string(response.body))
	var updated connectionResponse
	s.Require().NoError(response.decode(&updated))
	s.Equal("https://other.example.com/send", updated.URL)
	s.Equal("X-Campaign-ID: campaign-1", updated.HTTPHeaders)
}

func (s *ConnectionAPITestSuite) TestSMTPCRUDRoundTripWithSecretMasking() {
	created := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "Test SMTP", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com", FromName: "Acme Support", TLS: "starttls",
		Authentication: basicAuth("mailer", "s3cret"),
	})
	defer s.deleteConnection("email-smtp", created.ID)

	s.Equal("email-smtp", created.Type)
	// Port is an integer in the contract, not a string.
	s.Equal(587, created.Port)
	s.Require().NotNil(created.Authentication)
	s.Equal("basic", created.Authentication.Type)
	s.Equal("mailer", created.Authentication.Properties["username"])
	s.Equal(maskedSecretValue, created.Authentication.Properties["password"])

	res, err := doRequest(http.MethodGet, "/connections/email-smtp/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Equal("smtp.example.com", fetched.Host)
	s.Equal(587, fetched.Port)
	s.Equal("noreply@example.com", fetched.FromAddress)
	s.Equal("Acme Support", fetched.FromName)
	s.Require().NotNil(fetched.Authentication)
	s.Equal(maskedSecretValue, fetched.Authentication.Properties["password"])

	// Omitting the password on update keeps the stored one while the host and port are unchanged.
	res, err = doRequest(http.MethodPut, "/connections/email-smtp/"+created.ID, smtpConnectionRequest{
		Name: "Test SMTP", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com", FromName: "Acme Mailer", TLS: "implicit",
		Authentication: basicAuth("mailer", ""),
	})
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	var updated connectionResponse
	s.Require().NoError(res.decode(&updated))
	s.Equal("smtp.example.com", updated.Host)
	s.Equal(587, updated.Port)
	s.Equal("Acme Mailer", updated.FromName)
	s.Equal("implicit", updated.TLS)
	s.Require().NotNil(updated.Authentication)
	s.Equal(maskedSecretValue, updated.Authentication.Properties["password"])
}

func (s *ConnectionAPITestSuite) TestSMTPAuthenticationUpdateRequiresFreshPasswordForNewHost() {
	created := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "SMTP Credential Update", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com", TLS: "starttls", Authentication: basicAuth("mailer", "original"),
	})
	defer s.deleteConnection("email-smtp", created.ID)
	path := "/connections/email-smtp/" + created.ID

	for _, authentication := range []*outboundAuthentication{
		nil,
		basicAuth("mailer", maskedSecretValue),
	} {
		rejected, err := doRequest(http.MethodPut, path, smtpConnectionRequest{
			Name: "SMTP Credential Update", Host: "other.example.com", Port: 587,
			FromAddress: "noreply@example.com", TLS: "starttls", Authentication: authentication,
		})
		s.Require().NoError(err)
		s.Equal(http.StatusBadRequest, rejected.status, string(rejected.body))
	}

	updated, err := doRequest(http.MethodPut, path, smtpConnectionRequest{
		Name: "SMTP Credential Update", Host: "other.example.com", Port: 587,
		FromAddress: "noreply@example.com", TLS: "starttls", Authentication: basicAuth("mailer", "replacement"),
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updated.status, string(updated.body))
	var result connectionResponse
	s.Require().NoError(updated.decode(&result))
	s.Equal("other.example.com", result.Host)
	s.Equal(maskedSecretValue, result.Authentication.Properties["password"])
}

// Switching the method off must discard the stored credential, so switching back requires the
// administrator to re-enter it rather than silently reusing a password they never confirmed.
func (s *ConnectionAPITestSuite) TestSMTPSwitchingAuthenticationOffDiscardsTheStoredSecret() {
	created := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "Test SMTP Switch", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com", TLS: "starttls",
		Authentication: basicAuth("mailer", "s3cret"),
	})
	defer s.deleteConnection("email-smtp", created.ID)

	res, err := doRequest(http.MethodPut, "/connections/email-smtp/"+created.ID, smtpConnectionRequest{
		Name: "Test SMTP Switch", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com", TLS: "starttls",
		Authentication: &outboundAuthentication{Type: "none"},
	})
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)

	// Switching back without a password must now be rejected: nothing is stored to fall back on.
	res, err = doRequest(http.MethodPut, "/connections/email-smtp/"+created.ID, smtpConnectionRequest{
		Name: "Test SMTP Switch", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com", TLS: "starttls",
		Authentication: basicAuth("mailer", ""),
	})
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status)
}

// An omitted tls value must resolve to the secure default rather than to plaintext.
func (s *ConnectionAPITestSuite) TestSMTPDefaultsToSTARTTLS() {
	created := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "Test SMTP Defaults", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com",
	})
	defer s.deleteConnection("email-smtp", created.ID)

	s.Equal("starttls", created.TLS)
	// An omitted block reads back as authenticating with nothing, so a console always has a
	// concrete selection to bind to.
	s.Require().NotNil(created.Authentication)
	s.Equal("none", created.Authentication.Type)
}

// A sender that cannot deliver must be rejected when it is configured, not at first send.
func (s *ConnectionAPITestSuite) TestSMTPInvalidConfigurationReturnsBadRequest() {
	cases := []struct {
		name string
		body smtpConnectionRequest
	}{
		{"missing host", smtpConnectionRequest{
			Name: "Bad SMTP", Port: 587, FromAddress: "noreply@example.com"}},
		{"missing port", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", FromAddress: "noreply@example.com"}},
		{"port out of range", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 70000,
			FromAddress: "noreply@example.com"}},
		{"invalid from address", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 587, FromAddress: "not-an-address"}},
		{"invalid tls mode", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 587,
			FromAddress: "noreply@example.com", TLS: "true"}},
		{"auth without tls", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 587,
			FromAddress: "noreply@example.com", TLS: "none",
			Authentication: basicAuth("u", "p")}},
		{"auth without credentials", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 587,
			FromAddress: "noreply@example.com", TLS: "starttls",
			Authentication: &outboundAuthentication{Type: "basic"}}},
		{"auth without password", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 587,
			FromAddress: "noreply@example.com", TLS: "starttls",
			Authentication: basicAuth("u", "")}},
		{"unsupported auth type", smtpConnectionRequest{
			Name: "Bad SMTP", Host: "smtp.example.com", Port: 587,
			FromAddress: "noreply@example.com", TLS: "starttls",
			Authentication: &outboundAuthentication{Type: "bearer"}}},
	}

	for _, tc := range cases {
		res, err := doRequest(http.MethodPost, "/connections/email-smtp", ownedBy(s.T(), s.ouID, tc.body))
		s.Require().NoError(err, tc.name)
		s.Equal(http.StatusBadRequest, res.status, tc.name)
	}
}

// An email endpoint must not reach a message sender, even by ID.
func (s *ConnectionAPITestSuite) TestSMTPCannotReadMessageSender() {
	sender := s.createConnection("twilio", twilioConnectionRequest{
		Name: "SMTP Isolation Sender", AccountSID: "AC00000000000000000000000000000009",
		AuthToken: "tok", SenderID: "+15005550009",
	})
	defer s.deleteConnection("twilio", sender.ID)

	res, err := doRequest(http.MethodGet, "/connections/email-smtp/"+sender.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, res.status)
}

// --- Cross-cutting behaviors ---

func (s *ConnectionAPITestSuite) TestCrossVendorIsolationReturnsNotFound() {
	created := s.createConnection("google", googleConnectionRequest{
		Name: "Isolation Test", ClientID: "iso-client", ClientSecret: "iso-secret",
		RedirectURI: "https://localhost:3000/google/callback",
	})
	defer s.deleteConnection("google", created.ID)

	// The instance exists as a google connection; fetching it via /connections/github must 404.
	res, err := doRequest(http.MethodGet, "/connections/github/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, res.status)
}

func (s *ConnectionAPITestSuite) TestDuplicateNameReturnsConflict() {
	created := s.createConnection("google", googleConnectionRequest{
		Name: "Duplicate Name Test", ClientID: "dup-client", ClientSecret: "dup-secret",
		RedirectURI: "https://localhost:3000/google/callback",
	})
	defer s.deleteConnection("google", created.ID)

	res, err := doRequest(http.MethodPost, "/connections/google", googleConnectionRequest{
		Name: "Duplicate Name Test", OUID: s.ouID, ClientID: "dup-client-2", ClientSecret: "dup-secret-2",
		RedirectURI: "https://localhost:3000/google/callback",
	})
	s.Require().NoError(err)
	s.Equal(http.StatusConflict, res.status)
	s.Equal("IDP-1005", res.errorCode())
}

func (s *ConnectionAPITestSuite) TestDuplicateSenderNameReturnsConflict() {
	created := s.createConnection("twilio", twilioConnectionRequest{
		Name: "Duplicate Sender Test", AccountSID: "AC00000000000000000000000000000000",
		AuthToken: "tok", SenderID: "+15005550006",
	})
	defer s.deleteConnection("twilio", created.ID)

	res, err := doRequest(http.MethodPost, "/connections/twilio", ownedBy(s.T(), s.ouID, twilioConnectionRequest{
		Name: "Duplicate Sender Test", AccountSID: "AC00000000000000000000000000000001",
		AuthToken: "tok2", SenderID: "+15005550007",
	}))
	s.Require().NoError(err)
	s.Equal(http.StatusConflict, res.status)
	s.Equal("MNS-1005", res.errorCode())
}

func (s *ConnectionAPITestSuite) TestInvalidBodyReturnsBadRequest() {
	// Missing required clientId/redirectUri.
	res, err := doRequest(http.MethodPost, "/connections/google",
		map[string]string{"name": "Incomplete", "ouId": s.ouID})
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status)
}

func (s *ConnectionAPITestSuite) TestGetNonExistentReturnsNotFound() {
	res, err := doRequest(http.MethodGet, "/connections/google/does-not-exist", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, res.status)
}

func (s *ConnectionAPITestSuite) TestUsagesOnIdPInstance() {
	created := s.createConnection("google", googleConnectionRequest{
		Name: "Usages Test", ClientID: "usages-client", ClientSecret: "usages-secret",
		RedirectURI: "https://localhost:3000/google/callback",
	})
	defer s.deleteConnection("google", created.ID)

	res, err := doRequest(http.MethodGet, "/connections/google/"+created.ID+"/usages", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status, string(res.body))
}

func (s *ConnectionAPITestSuite) TestUsagesOnSMSInstance() {
	created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
		Name: "Usages SMS Gateway", URL: "https://sms.example.com/usages", HTTPMethod: "POST",
	})
	defer s.deleteConnection("sms-gateway", created.ID)

	res, err := doRequest(http.MethodGet, "/connections/sms-gateway/"+created.ID+"/usages", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status, string(res.body))
}

// connectionUsagesResponse is the payload of GET /connections/{vendor}/{id}/usages.
type connectionUsagesResponse struct {
	Count  int `json:"count"`
	Usages []struct {
		ResourceType     string `json:"resourceType"`
		ID               string `json:"id"`
		BehaviorOnDelete string `json:"behaviorOnDelete"`
	} `json:"usages"`
}

func (s *ConnectionAPITestSuite) emailSMTPUsages(id string) connectionUsagesResponse {
	s.T().Helper()
	res, err := doRequest(http.MethodGet, "/connections/email-smtp/"+id+"/usages", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var usages connectionUsagesResponse
	s.Require().NoError(res.decode(&usages))
	return usages
}

func (s *ConnectionAPITestSuite) TestUsagesOnEmailSMTPInstance() {
	created := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "Usages SMTP", Host: "smtp.example.com", Port: 587, FromAddress: "noreply@example.com",
	})
	defer s.deleteConnection("email-smtp", created.ID)

	usages := s.emailSMTPUsages(created.ID)
	s.Zero(usages.Count)
	s.Empty(usages.Usages)
}

// A flow whose email step selects the provider is reported as a usage, and it blocks deletion:
// removing the provider would leave the flow unable to send.
func (s *ConnectionAPITestSuite) TestEmailSMTPInUseByFlow() {
	created := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "In Use SMTP", Host: "smtp.example.com", Port: 587, FromAddress: "noreply@example.com",
	})
	defer s.deleteConnection("email-smtp", created.ID)

	flowID, err := testutils.CreateFlow(emailOTPFlowUsingSender("connection-smtp-in-use-flow", created.ID))
	s.Require().NoError(err)
	defer func() {
		if err := testutils.DeleteFlow(flowID); err != nil {
			s.T().Logf("failed to delete flow: %v", err)
		}
	}()

	usages := s.emailSMTPUsages(created.ID)
	s.Require().Equal(1, usages.Count)
	s.Require().Len(usages.Usages, 1)
	s.Equal("flow", usages.Usages[0].ResourceType)
	s.Equal(flowID, usages.Usages[0].ID)
	s.Equal("restrict", usages.Usages[0].BehaviorOnDelete)

	res, err := doRequest(http.MethodDelete, "/connections/email-smtp/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusConflict, res.status, string(res.body))
	s.Contains(string(res.body), "MNS-1016")

	// The refused delete left the provider in place.
	res, err = doRequest(http.MethodGet, "/connections/email-smtp/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status, string(res.body))
}

// emailOTPFlowUsingSender is an email OTP authentication flow whose email step selects senderID.
func emailOTPFlowUsingSender(handle, senderID string) testutils.Flow {
	emailInput := []map[string]interface{}{
		{"ref": "input_email", "identifier": "email", "type": "EMAIL_INPUT", "required": true},
	}
	return testutils.Flow{
		Name:     "Connection SMTP In Use Flow",
		FlowType: "AUTHENTICATION",
		Handle:   handle,
		Nodes: []map[string]interface{}{
			{"id": "start", "type": "START", "onSuccess": "prompt_email"},
			{
				"id":   "prompt_email",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": emailInput,
						"action": map[string]interface{}{"ref": "action_email", "nextNode": "generate_otp"},
					},
				},
			},
			{
				"id":        "generate_otp",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "OTPExecutor", "mode": "generate", "inputs": emailInput},
				"onSuccess": "email_send",
			},
			{
				"id":         "email_send",
				"type":       "TASK_EXECUTION",
				"properties": map[string]interface{}{"emailTemplate": "OTP", "senderId": senderID},
				"executor":   map[string]interface{}{"name": "EmailExecutor", "mode": "send", "inputs": emailInput},
				"onSuccess":  "prompt_otp",
			},
			{
				"id":   "prompt_otp",
				"type": "PROMPT",
				"prompts": []map[string]interface{}{
					{
						"inputs": []map[string]interface{}{
							{"ref": "input_otp", "identifier": "otp", "type": "OTP_INPUT", "required": true},
						},
						"action": map[string]interface{}{"ref": "action_otp", "nextNode": "verify_otp"},
					},
				},
			},
			{
				"id":        "verify_otp",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "OTPExecutor", "mode": "verify"},
				"onSuccess": "auth_assert",
			},
			{
				"id":        "auth_assert",
				"type":      "TASK_EXECUTION",
				"executor":  map[string]interface{}{"name": "AuthAssertExecutor"},
				"onSuccess": "end",
			},
			{"id": "end", "type": "END"},
		},
	}
}

// --- Listing: pagination, category filtering, and negatives ---

func (s *ConnectionAPITestSuite) TestListConnectionsFiltersByCategory() {
	idp := s.createConnection("google", googleConnectionRequest{
		Name: "List Category IdP", ClientID: "list-idp-client", ClientSecret: "list-idp-secret",
		RedirectURI: "https://localhost:3000/google/callback",
	})
	defer s.deleteConnection("google", idp.ID)
	sender := s.createConnection("twilio", twilioConnectionRequest{
		Name: "List Category Sender", AccountSID: "AC00000000000000000000000000000002",
		AuthToken: "tok", SenderID: "+15005550008",
	})
	defer s.deleteConnection("twilio", sender.ID)

	res, err := doRequest(http.MethodGet, "/connections?category=identity-provider&limit=100", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	var list connectionListResponse
	s.Require().NoError(res.decode(&list))
	s.True(containsID(list.Connections, idp.ID))
	s.False(containsID(list.Connections, sender.ID))

	res, err = doRequest(http.MethodGet, "/connections?category=sms-provider&limit=100", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	s.Require().NoError(res.decode(&list))
	s.True(containsID(list.Connections, sender.ID))
	s.False(containsID(list.Connections, idp.ID))

	emailSender := s.createConnection("email-smtp", smtpConnectionRequest{
		Name: "List Category Email Sender", Host: "smtp.example.com", Port: 587,
		FromAddress: "noreply@example.com",
	})
	defer s.deleteConnection("email-smtp", emailSender.ID)

	res, err = doRequest(http.MethodGet, "/connections?category=email-provider&limit=100", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	s.Require().NoError(res.decode(&list))
	s.True(containsID(list.Connections, emailSender.ID))
	s.False(containsID(list.Connections, sender.ID))
	s.False(containsID(list.Connections, idp.ID))
}

func (s *ConnectionAPITestSuite) TestListConnectionsInvalidCategoryReturnsBadRequest() {
	res, err := doRequest(http.MethodGet, "/connections?category=bogus", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status)
	s.Equal("CON-1001", res.errorCode())
}

func (s *ConnectionAPITestSuite) TestListConnectionsInvalidLimitReturnsBadRequest() {
	for _, limit := range []string{"0", "-1", "abc", "101"} {
		res, err := doRequest(http.MethodGet, "/connections?limit="+limit, nil)
		s.Require().NoError(err)
		s.Equal(http.StatusBadRequest, res.status, "limit=%s", limit)
		s.Equal("CON-1002", res.errorCode(), "limit=%s", limit)
	}
}

func (s *ConnectionAPITestSuite) TestListConnectionsInvalidOffsetReturnsBadRequest() {
	res, err := doRequest(http.MethodGet, "/connections?offset=-1", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status)
	s.Equal("CON-1003", res.errorCode())
}

func (s *ConnectionAPITestSuite) TestListConnectionsPaginates() {
	var ids []string
	for i := 0; i < 3; i++ {
		created := s.createConnection("google", googleConnectionRequest{
			Name: fmt.Sprintf("Pagination Test %d", i), ClientID: fmt.Sprintf("page-client-%d", i),
			ClientSecret: "page-secret", RedirectURI: "https://localhost:3000/google/callback",
		})
		ids = append(ids, created.ID)
	}
	defer func() {
		for _, id := range ids {
			s.deleteConnection("google", id)
		}
	}()

	res, err := doRequest(http.MethodGet, "/connections?category=identity-provider&limit=1&offset=0", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusOK, res.status)
	var list connectionListResponse
	s.Require().NoError(res.decode(&list))
	s.Equal(1, list.Count)
	s.GreaterOrEqual(list.TotalResults, 3)
}

func containsID(instances []connectionInstance, id string) bool {
	for _, i := range instances {
		if i.ID == id {
			return true
		}
	}
	return false
}

// --- attributeConfiguration: round-trip, validation, seeding (A1-A19) ---

// doRawRequest sends an unmarshalled body so malformed-JSON cases can be exercised. doRequest marshals
// its argument, which cannot produce an invalid payload.
func doRawRequest(method, path, raw string) (httpResult, error) {
	req, err := http.NewRequest(method, testServerURL+path, bytes.NewReader([]byte(raw)))
	if err != nil {
		return httpResult{}, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := testutils.GetHTTPClient().Do(req)
	if err != nil {
		return httpResult{}, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpResult{}, fmt.Errorf("failed to read response body: %w", err)
	}
	return httpResult{status: resp.StatusCode, body: body}, nil
}

// validAttributeConfig returns a configuration whose every target exists on the suite's user type.
func (s *ConnectionAPITestSuite) validAttributeConfig() *testutils.AttributeConfiguration {
	return &testutils.AttributeConfiguration{
		UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
		UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
			UserType: s.userTypeName,
			Attributes: []testutils.AttributeMapping{
				{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
				{ExternalAttribute: "family_name", LocalAttribute: "lastName"},
			},
		}},
		AccountLinking: &testutils.AccountLinking{Attributes: []string{"email"}},
		Sync:           &testutils.SyncConfiguration{Attributes: "no_sync", GroupsAndRoles: "session_only"},
	}
}

// oauthRequestWithConfig builds a complete generic-OAuth create body carrying the given configuration.
func (s *ConnectionAPITestSuite) oauthRequestWithConfig(
	name string, config *testutils.AttributeConfiguration) oauthConnectionRequest {
	return oauthConnectionRequest{
		Name:                   name,
		ClientID:               "attr-client",
		ClientSecret:           "attr-secret",
		RedirectURI:            "https://localhost:8095/callback",
		AuthorizationEndpoint:  "https://idp.example.com/authorize",
		TokenEndpoint:          "https://idp.example.com/token",
		UserInfoEndpoint:       "https://idp.example.com/userinfo",
		AttributeConfiguration: config,
	}
}

// invalidAttributeConfig describes one rejected configuration, named for the validation class it trips.
type invalidAttributeConfig struct {
	name   string
	config *testutils.AttributeConfiguration
	// wantErrorKey, when set, is the i18n message key the rejection must carry. errorCode alone is not
	// enough to prove a class was rejected for its own reason: every authorization mapping validation
	// class shares the same code, differing only in this key.
	wantErrorKey string
}

// invalidAttributeConfigs enumerates one configuration per validation class the IdP service enforces.
// Shared by the create cases (A3-A9, A20-A22, A25-A27, A29) and the update table (A16): create and update reach validation by
// separate paths, so a class proven on one says nothing about the other.
func (s *ConnectionAPITestSuite) invalidAttributeConfigs() []invalidAttributeConfig {
	mapping := func(attrs ...testutils.AttributeMapping) []testutils.UserTypeAttributeMapping {
		return []testutils.UserTypeAttributeMapping{{UserType: s.userTypeName, Attributes: attrs}}
	}

	return []invalidAttributeConfig{
		{
			name: "A3_duplicate_local_target",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				UserTypeAttributeMappings: mapping(
					testutils.AttributeMapping{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
					testutils.AttributeMapping{ExternalAttribute: "nickname", LocalAttribute: "firstName"},
				),
			},
		},
		{
			name: "A4_unknown_user_type",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: "no_such_user_type"},
				UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
					UserType: "no_such_user_type",
					Attributes: []testutils.AttributeMapping{
						{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
					},
				}},
			},
		},
		{
			name: "A5_target_not_in_schema",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				UserTypeAttributeMappings: mapping(
					testutils.AttributeMapping{ExternalAttribute: "nickname", LocalAttribute: "notAnAttribute"},
				),
			},
		},
		{
			name: "A6_mappings_without_resolution_default",
			config: &testutils.AttributeConfiguration{
				UserTypeAttributeMappings: mapping(
					testutils.AttributeMapping{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
				),
			},
		},
		{
			name: "A7_empty_external_attribute",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				UserTypeAttributeMappings: mapping(
					testutils.AttributeMapping{ExternalAttribute: "", LocalAttribute: "firstName"},
				),
			},
		},
		{
			name: "A8_duplicate_user_type_entry",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{
					{UserType: s.userTypeName, Attributes: []testutils.AttributeMapping{
						{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
					}},
					{UserType: s.userTypeName, Attributes: []testutils.AttributeMapping{
						{ExternalAttribute: "family_name", LocalAttribute: "lastName"},
					}},
				},
			},
		},
		{
			name: "A9_dynamic_resolution_invalid_target",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{
					Default:           s.userTypeName,
					ExternalAttribute: "user_type",
					ValueMapping:      map[string]string{"staff": "no_such_user_type"},
				},
			},
		},
		{
			name:         "A20_authorization_mapping_role_not_found",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_role_not_found_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets: []testutils.AuthorizationTarget{
							{Type: testutils.AuthorizationTargetRole, ID: "00000000-0000-0000-0000-000000000001"},
						},
					}},
				}}},
			},
		},
		{
			name:         "A21_authorization_mapping_group_not_found",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_group_not_found_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "editors",
						Targets: []testutils.AuthorizationTarget{
							{Type: testutils.AuthorizationTargetGroup, ID: "00000000-0000-0000-0000-000000000002"},
						},
					}},
				}}},
			},
		},
		{
			name:         "A22_authorization_mapping_permission_not_found",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_permission_not_found_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "writers",
						Targets: []testutils.AuthorizationTarget{{
							Type:             testutils.AuthorizationTargetPermission,
							ResourceServerID: "00000000-0000-0000-0000-000000000003",
							Permission:       "write",
						}},
					}},
				}}},
			},
		},
		{
			name:         "A25_authorization_mapping_role_not_in_ou",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_role_not_in_ou_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.childRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "A26_authorization_mapping_group_not_in_ou",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_group_not_in_ou_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "editors",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetGroup, ID: s.childGroupID}},
					}},
				}}},
			},
		},
		{
			name:         "A27_authorization_mapping_permission_not_in_ou",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_permission_not_in_ou_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "readers",
						Targets: []testutils.AuthorizationTarget{{
							Type:             testutils.AuthorizationTargetPermission,
							ResourceServerID: s.childResourceServerID,
							Permission:       "read",
						}},
					}},
				}}},
			},
		},
		{
			name:         "A24_authorization_mapping_includes_requires_multi_valued",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_membership_requires_multi_valued_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "department",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorIncludes,
						Value:    "platform",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_claim_required",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_claim_required_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_value_type_invalid",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_value_type_invalid_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim:     "groups",
					ValueType: "not_a_real_type",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_delimiter_requires_string",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_delimiter_requires_string_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim:     "level",
					ValueType: testutils.AuthorizationValueTypeNumber,
					Delimiter: ",",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "5",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_values_required",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_values_required_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim:  "groups",
					Values: []testutils.AuthorizationRule{},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_operator_invalid",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_operator_invalid_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: "not_a_real_operator",
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_multi_valued_requires_membership",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_multi_valued_requires_membership_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim:     "groups",
					ValueType: testutils.AuthorizationValueTypeArray,
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_operator_requires_number",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_operator_requires_number_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "level",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorGreaterThan,
						Value:    "5",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_empty_value",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_empty_value_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_value_not_number",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_value_not_number_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim:     "level",
					ValueType: testutils.AuthorizationValueTypeNumber,
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "not-a-number",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_value_not_boolean",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_value_not_boolean_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim:     "isAdmin",
					ValueType: testutils.AuthorizationValueTypeBoolean,
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "not-a-bool",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_no_targets",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_no_targets_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_target_id_required",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_target_id_required_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_permission_target_incomplete",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_permission_target_incomplete_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets: []testutils.AuthorizationTarget{
							{Type: testutils.AuthorizationTargetPermission, ResourceServerID: s.authzResourceServerID},
						},
					}},
				}}},
			},
		},
		{
			name:         "authorization_rule_mapping_target_type_invalid",
			wantErrorKey: "error.idpservice.authorization_rule_mapping_target_type_invalid_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
					Claim: "groups",
					Values: []testutils.AuthorizationRule{{
						Operator: testutils.AuthorizationOperatorEquals,
						Value:    "admins",
						Targets:  []testutils.AuthorizationTarget{{Type: "not_a_real_type"}},
					}},
				}}},
			},
		},
		{
			name:         "authorization_direct_mapping_claim_required",
			wantErrorKey: "error.idpservice.authorization_direct_mapping_claim_required_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Direct: []testutils.AuthorizationDirectMapping{{
					Claim:      "",
					TargetType: testutils.AuthorizationTargetRole,
				}}},
			},
		},
		{
			name:         "A29_authorization_direct_mapping_resource_server_not_in_ou",
			wantErrorKey: "error.idpservice.authorization_direct_mapping_resource_server_not_in_ou_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Direct: []testutils.AuthorizationDirectMapping{{
					Claim:            "scope",
					TargetType:       testutils.AuthorizationTargetPermission,
					ResourceServerID: s.childResourceServerID,
				}}},
			},
		},
		{
			name:         "authorization_direct_mapping_resource_server_not_allowed",
			wantErrorKey: "error.idpservice.authorization_direct_mapping_resource_server_not_allowed_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Direct: []testutils.AuthorizationDirectMapping{{
					Claim:            "groups",
					TargetType:       testutils.AuthorizationTargetRole,
					ResourceServerID: s.authzResourceServerID,
				}}},
			},
		},
		{
			name:         "authorization_direct_mapping_resource_server_required",
			wantErrorKey: "error.idpservice.authorization_direct_mapping_resource_server_required_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Direct: []testutils.AuthorizationDirectMapping{{
					Claim:      "perms",
					TargetType: testutils.AuthorizationTargetPermission,
				}}},
			},
		},
		{
			name:         "authorization_direct_mapping_resource_server_not_found",
			wantErrorKey: "error.idpservice.authorization_direct_mapping_resource_server_not_found_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Direct: []testutils.AuthorizationDirectMapping{{
					Claim:            "perms",
					TargetType:       testutils.AuthorizationTargetPermission,
					ResourceServerID: "00000000-0000-0000-0000-000000000099",
				}}},
			},
		},
		{
			name:         "authorization_direct_mapping_target_type_invalid",
			wantErrorKey: "error.idpservice.authorization_direct_mapping_target_type_invalid_description",
			config: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				AuthorizationMapping: &testutils.AuthorizationMapping{Direct: []testutils.AuthorizationDirectMapping{{
					Claim:      "groups",
					TargetType: "not_a_real_type",
				}}},
			},
		},
		{
			name: "attributes_sync_override_all",
			config: &testutils.AttributeConfiguration{
				Sync: &testutils.SyncConfiguration{Attributes: "override_all"},
			},
			wantErrorKey: "error.idpservice.attribute_configuration_invalid_sync_mode_description",
		},
		{
			name: "groups_and_roles_sync_override_received",
			config: &testutils.AttributeConfiguration{
				Sync: &testutils.SyncConfiguration{GroupsAndRoles: "override_received"},
			},
			wantErrorKey: "error.idpservice.attribute_configuration_invalid_sync_mode_description",
		},
	}
}

// assertEmailLinkingSeeded asserts the seeded email account-linking default.
//
// Seeding only applies it when email is unique on *every* user type in the deployment, so the assertion
// first states that precondition. A type left behind by another suite, or a fixture that allows duplicate
// emails, silently disables the default for every connection — see G15 — and naming the offending type
// is far more useful than a bare "expected non-nil" failure. These cases remain order-sensitive; this
// only makes the failure legible.
func (s *ConnectionAPITestSuite) assertEmailLinkingSeeded(config *testutils.AttributeConfiguration) {
	s.T().Helper()
	s.Require().Empty(s.userTypeAllowingDuplicateEmails(),
		"seeding precondition: a user type that allows duplicate emails disables the email account-linking "+
			"default for every connection in the deployment")
	s.Require().NotNil(config.AccountLinking, "expected seeded email account linking")
	s.Equal([]string{"email"}, config.AccountLinking.Attributes)
}

// userTypeAllowingDuplicateEmails returns the name of the first user type that does not declare email
// unique, or "" when every one does.
func (s *ConnectionAPITestSuite) userTypeAllowingDuplicateEmails() string {
	s.T().Helper()
	userTypes, err := testutils.ListUserTypes()
	s.Require().NoError(err, "failed to list user types")
	s.Require().NotEmpty(userTypes, "expected at least the bootstrapped user type")
	for _, userType := range userTypes {
		if !userType.IsAttributeUnique("email") {
			return userType.Handle
		}
	}
	return ""
}

// findMapping returns the mapping entry for the named user type, or nil.
func findMapping(
	config *testutils.AttributeConfiguration, userType string) *testutils.UserTypeAttributeMapping {
	if config == nil {
		return nil
	}
	for i := range config.UserTypeAttributeMappings {
		if config.UserTypeAttributeMappings[i].UserType == userType {
			return &config.UserTypeAttributeMappings[i]
		}
	}
	return nil
}

// A1: a full configuration survives create, GET, a mapping change via PUT, and a second GET.
func (s *ConnectionAPITestSuite) TestOAuthAttributeConfigurationRoundTrip() {
	created := s.createConnection("oauth",
		s.oauthRequestWithConfig("OAuth Attr Round Trip", s.validAttributeConfig()))
	defer s.deleteConnection("oauth", created.ID)

	s.Require().NotNil(created.AttributeConfiguration, "create response should echo the configuration")
	s.Equal([]string{"email"}, created.AttributeConfiguration.AccountLinking.Attributes)
	s.Equal(s.userTypeName, created.AttributeConfiguration.UserTypeResolution.Default)
	s.Require().Len(created.AttributeConfiguration.UserTypeAttributeMappings, 1)
	s.Len(created.AttributeConfiguration.UserTypeAttributeMappings[0].Attributes, 2)

	res, err := doRequest(http.MethodGet, "/connections/oauth/"+created.ID, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Require().NotNil(fetched.AttributeConfiguration, "GET should return the stored configuration")
	s.Equal(created.AttributeConfiguration, fetched.AttributeConfiguration)

	updated := s.validAttributeConfig()
	updated.UserTypeAttributeMappings[0].Attributes = []testutils.AttributeMapping{
		{ExternalAttribute: "nickname", LocalAttribute: "firstName"},
	}
	updateRes, err := doRequest(http.MethodPut, "/connections/oauth/"+created.ID,
		s.oauthRequestWithConfig("OAuth Attr Round Trip", updated))
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))

	res, err = doRequest(http.MethodGet, "/connections/oauth/"+created.ID, nil)
	s.Require().NoError(err)
	var afterUpdate connectionResponse
	s.Require().NoError(res.decode(&afterUpdate))
	s.Require().NotNil(afterUpdate.AttributeConfiguration)
	// The targeted assertion names the change; the whole-configuration comparison is what proves nothing
	// else moved — resolution and linking survived untouched and no extra mapping entry appeared.
	s.Require().Len(afterUpdate.AttributeConfiguration.UserTypeAttributeMappings, 1)
	s.Equal([]testutils.AttributeMapping{{ExternalAttribute: "nickname", LocalAttribute: "firstName"}},
		afterUpdate.AttributeConfiguration.UserTypeAttributeMappings[0].Attributes)
	s.Equal(updated, afterUpdate.AttributeConfiguration)
}

// A2: the same round-trip on OIDC, proving the behavior is not specific to the generic OAuth vendor.
func (s *ConnectionAPITestSuite) TestOIDCAttributeConfigurationRoundTrip() {
	created := s.createConnection("oidc", oidcConnectionRequest{
		Name:                   "OIDC Attr Round Trip",
		ClientID:               "attr-client",
		ClientSecret:           "attr-secret",
		RedirectURI:            "https://localhost:8095/callback",
		AuthorizationEndpoint:  "https://idp.example.com/authorize",
		TokenEndpoint:          "https://idp.example.com/token",
		AttributeConfiguration: s.validAttributeConfig(),
	})
	defer s.deleteConnection("oidc", created.ID)

	s.Require().NotNil(created.AttributeConfiguration)
	s.Equal(s.userTypeName, created.AttributeConfiguration.UserTypeResolution.Default)

	res, err := doRequest(http.MethodGet, "/connections/oidc/"+created.ID, nil)
	s.Require().NoError(err)
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Require().NotNil(fetched.AttributeConfiguration)
	s.Equal(created.AttributeConfiguration, fetched.AttributeConfiguration)

	updated := s.validAttributeConfig()
	updated.UserTypeAttributeMappings[0].Attributes = []testutils.AttributeMapping{
		{ExternalAttribute: "nickname", LocalAttribute: "firstName"},
	}
	updateRes, err := doRequest(http.MethodPut, "/connections/oidc/"+created.ID, oidcConnectionRequest{
		Name:                   "OIDC Attr Round Trip",
		ClientID:               "attr-client",
		RedirectURI:            "https://localhost:8095/callback",
		AuthorizationEndpoint:  "https://idp.example.com/authorize",
		TokenEndpoint:          "https://idp.example.com/token",
		AttributeConfiguration: updated,
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))

	res, err = doRequest(http.MethodGet, "/connections/oidc/"+created.ID, nil)
	s.Require().NoError(err)
	var afterUpdate connectionResponse
	s.Require().NoError(res.decode(&afterUpdate))
	s.Equal(updated, afterUpdate.AttributeConfiguration)
}

// A3-A9, A20-A22: every validation class is rejected on create. The unit tests for these call the service's
// private validator directly, so nothing previously proved the create path rejects them.
func (s *ConnectionAPITestSuite) TestAttributeConfigurationValidationOnCreate() {
	for _, invalid := range s.invalidAttributeConfigs() {
		s.Run(invalid.name, func() {
			res, err := doRequest(http.MethodPost, "/connections/oauth",
				ownedBy(s.T(), s.ouID, s.oauthRequestWithConfig("OAuth Invalid "+invalid.name, invalid.config)))
			s.Require().NoError(err)
			s.Equal(http.StatusBadRequest, res.status,
				"expected 400 for %s, got %d: %s", invalid.name, res.status, string(res.body))
			s.NotEmpty(res.errorCode(), "error response should carry a code")
			if invalid.wantErrorKey != "" {
				s.Equal(invalid.wantErrorKey, res.errorMessageKey(),
					"%s should be rejected for its own validation reason, not a substituted one", invalid.name)
			}
		})
	}
}

// A16: the same classes rejected on update. Create and update validate through separate call sites, so
// A3-A9, A20-A22 passing says nothing about this path.
func (s *ConnectionAPITestSuite) TestAttributeConfigurationValidationOnUpdate() {
	created := s.createConnection("oauth",
		s.oauthRequestWithConfig("OAuth Invalid Update Base", s.validAttributeConfig()))
	defer s.deleteConnection("oauth", created.ID)

	for _, invalid := range s.invalidAttributeConfigs() {
		s.Run(invalid.name, func() {
			res, err := doRequest(http.MethodPut, "/connections/oauth/"+created.ID,
				s.oauthRequestWithConfig("OAuth Invalid Update Base", invalid.config))
			s.Require().NoError(err)
			s.Equal(http.StatusBadRequest, res.status,
				"expected 400 for %s, got %d: %s", invalid.name, res.status, string(res.body))
			if invalid.wantErrorKey != "" {
				s.Equal(invalid.wantErrorKey, res.errorMessageKey(),
					"%s should be rejected for its own validation reason, not a substituted one", invalid.name)
			}
		})
	}
}

// A17: a rejected update must not partially apply. The stored configuration is unchanged afterwards.
func (s *ConnectionAPITestSuite) TestRejectedUpdateLeavesStoredConfigurationUnchanged() {
	created := s.createConnection("oauth",
		s.oauthRequestWithConfig("OAuth Atomic Update", s.validAttributeConfig()))
	defer s.deleteConnection("oauth", created.ID)

	invalid := s.invalidAttributeConfigs()[0]
	res, err := doRequest(http.MethodPut, "/connections/oauth/"+created.ID,
		s.oauthRequestWithConfig("OAuth Atomic Update", invalid.config))
	s.Require().NoError(err)
	s.Require().Equal(http.StatusBadRequest, res.status, string(res.body))

	res, err = doRequest(http.MethodGet, "/connections/oauth/"+created.ID, nil)
	s.Require().NoError(err)
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Require().NotNil(fetched.AttributeConfiguration)
	s.Equal(created.AttributeConfiguration, fetched.AttributeConfiguration,
		"rejected update must leave the previously stored configuration intact")
}

// A15: a malformed body on update is a client error. Only the create path was covered before.
func (s *ConnectionAPITestSuite) TestMalformedBodyOnUpdateReturnsBadRequest() {
	created := s.createConnection("oauth",
		s.oauthRequestWithConfig("OAuth Malformed Update", s.validAttributeConfig()))
	defer s.deleteConnection("oauth", created.ID)

	res, err := doRawRequest(http.MethodPut, "/connections/oauth/"+created.ID, "{\"name\": ")
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status, string(res.body))
}

// A10: Google with an email-granting scope and no explicit configuration is seeded with email account
// linking and a username mapping.
func (s *ConnectionAPITestSuite) TestGoogleSeedsAttributeConfigurationDefaults() {
	created := s.createConnection("google", googleConnectionRequest{
		Name:         "Google Seeded Defaults",
		ClientID:     "google-client",
		ClientSecret: "google-secret",
		RedirectURI:  "https://localhost:8095/callback",
		Scopes:       []string{"openid", "email", "profile"},
	})
	defer s.deleteConnection("google", created.ID)

	config := created.AttributeConfiguration
	s.Require().NotNil(config, "expected seeded configuration")
	s.Require().NotNil(config.UserTypeResolution)
	s.NotEmpty(config.UserTypeResolution.Default, "seeding records the resolution default")
	s.assertEmailLinkingSeeded(config)

	// The default names whichever username-requiring type sorts first across the deployment, so the
	// assertion is that our type received the mapping, not that it was chosen as the default.
	mapping := findMapping(config, s.userTypeName)
	s.Require().NotNil(mapping, "expected a mapping entry for %s", s.userTypeName)
	s.Equal([]testutils.AttributeMapping{{ExternalAttribute: "email", LocalAttribute: "username"}},
		mapping.Attributes)
}

// A11: generic OAuth is seeded with nothing, by design. scopesGrantEmail cannot infer an arbitrary
// provider's scope semantics, so neither linking nor a username mapping is inferred.
func (s *ConnectionAPITestSuite) TestGenericOAuthSeedsNothing() {
	created := s.createConnection("oauth", oauthConnectionRequest{
		Name:                  "OAuth No Seeding",
		ClientID:              "attr-client",
		ClientSecret:          "attr-secret",
		RedirectURI:           "https://localhost:8095/callback",
		AuthorizationEndpoint: "https://idp.example.com/authorize",
		TokenEndpoint:         "https://idp.example.com/token",
		UserInfoEndpoint:      "https://idp.example.com/userinfo",
		Scopes:                []string{"openid", "email", "profile"},
	})
	defer s.deleteConnection("oauth", created.ID)

	s.Nil(created.AttributeConfiguration,
		"generic OAuth must not infer defaults: got %+v", created.AttributeConfiguration)
}

// A12: GitHub derives the username from its login claim rather than from email.
func (s *ConnectionAPITestSuite) TestGitHubSeedsUsernameFromLoginClaim() {
	created := s.createConnection("github", githubConnectionRequest{
		Name:         "GitHub Seeded Defaults",
		ClientID:     "github-client",
		ClientSecret: "github-secret",
		RedirectURI:  "https://localhost:8095/callback",
	})
	defer s.deleteConnection("github", created.ID)

	config := created.AttributeConfiguration
	s.Require().NotNil(config, "expected seeded configuration")
	mapping := findMapping(config, s.userTypeName)
	s.Require().NotNil(mapping, "expected a mapping entry for %s", s.userTypeName)
	s.Equal([]testutils.AttributeMapping{{ExternalAttribute: "login", LocalAttribute: "username"}},
		mapping.Attributes,
		"GitHub emits no email claim by default, so the username source is its login claim")
}

// A13: an explicit configuration on create is preserved verbatim; seeding does not overwrite it.
func (s *ConnectionAPITestSuite) TestExplicitConfigurationWinsOverSeeding() {
	explicit := &testutils.AttributeConfiguration{
		UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
		UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
			UserType: s.userTypeName,
			Attributes: []testutils.AttributeMapping{
				{ExternalAttribute: "given_name", LocalAttribute: "username"},
			},
		}},
		AccountLinking: &testutils.AccountLinking{Attributes: []string{"firstName"}},
	}

	created := s.createConnection("google", googleConnectionRequest{
		Name:                   "Google Explicit Config",
		ClientID:               "google-client",
		ClientSecret:           "google-secret",
		RedirectURI:            "https://localhost:8095/callback",
		Scopes:                 []string{"openid", "email", "profile"},
		AttributeConfiguration: explicit,
	})
	defer s.deleteConnection("google", created.ID)

	config := created.AttributeConfiguration
	s.Require().NotNil(config)
	s.Equal([]string{"firstName"}, config.AccountLinking.Attributes,
		"explicit linking must not be replaced by the email default")
	mapping := findMapping(config, s.userTypeName)
	s.Require().NotNil(mapping)
	s.Equal([]testutils.AttributeMapping{{ExternalAttribute: "given_name", LocalAttribute: "username"}},
		mapping.Attributes, "explicit mapping must not be replaced by the seeded one")
	// "Verbatim" is only proven by comparing the whole configuration, including the resolution section.
	s.Equal(explicit, config)
}

// A14: seeding runs on create only. An update omitting the section removes it rather than restoring the
// seeded value, so a section the administrator deleted stays deleted.
func (s *ConnectionAPITestSuite) TestUpdateWithoutConfigurationRemovesSeededDefaults() {
	created := s.createConnection("google", googleConnectionRequest{
		Name:         "Google Remove Seeded",
		ClientID:     "google-client",
		ClientSecret: "google-secret",
		RedirectURI:  "https://localhost:8095/callback",
		Scopes:       []string{"openid", "email", "profile"},
	})
	defer s.deleteConnection("google", created.ID)
	s.Require().NotNil(created.AttributeConfiguration, "precondition: create seeded a configuration")

	updateRes, err := doRequest(http.MethodPut, "/connections/google/"+created.ID, googleConnectionRequest{
		Name:        "Google Remove Seeded",
		ClientID:    "google-client",
		RedirectURI: "https://localhost:8095/callback",
		Scopes:      []string{"openid", "email", "profile"},
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))

	res, err := doRequest(http.MethodGet, "/connections/google/"+created.ID, nil)
	s.Require().NoError(err)
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	s.Nil(fetched.AttributeConfiguration,
		"update must not re-seed: got %+v", fetched.AttributeConfiguration)
}

// A18: the two sections seed independently. Supplying one leaves it untouched and seeds only the other.
func (s *ConnectionAPITestSuite) TestPartialConfigurationSeedsOnlyTheMissingSection() {
	s.Run("explicit_linking_seeds_mappings", func() {
		created := s.createConnection("google", googleConnectionRequest{
			Name:         "Google Partial Linking",
			ClientID:     "google-client",
			ClientSecret: "google-secret",
			RedirectURI:  "https://localhost:8095/callback",
			Scopes:       []string{"openid", "email", "profile"},
			AttributeConfiguration: &testutils.AttributeConfiguration{
				AccountLinking: &testutils.AccountLinking{Attributes: []string{"firstName"}},
			},
		})
		defer s.deleteConnection("google", created.ID)

		config := created.AttributeConfiguration
		s.Require().NotNil(config)
		s.Equal([]string{"firstName"}, config.AccountLinking.Attributes, "explicit linking untouched")
		s.Require().NotNil(findMapping(config, s.userTypeName), "mappings seeded")
	})

	s.Run("explicit_mappings_seed_linking", func() {
		created := s.createConnection("google", googleConnectionRequest{
			Name:         "Google Partial Mappings",
			ClientID:     "google-client",
			ClientSecret: "google-secret",
			RedirectURI:  "https://localhost:8095/callback",
			Scopes:       []string{"openid", "email", "profile"},
			AttributeConfiguration: &testutils.AttributeConfiguration{
				UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
				UserTypeAttributeMappings: []testutils.UserTypeAttributeMapping{{
					UserType: s.userTypeName,
					Attributes: []testutils.AttributeMapping{
						{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
					},
				}},
			},
		})
		defer s.deleteConnection("google", created.ID)

		config := created.AttributeConfiguration
		s.Require().NotNil(config)
		s.assertEmailLinkingSeeded(config)
		mapping := findMapping(config, s.userTypeName)
		s.Require().NotNil(mapping)
		s.Equal([]testutils.AttributeMapping{{ExternalAttribute: "given_name", LocalAttribute: "firstName"}},
			mapping.Attributes, "explicit mappings untouched")
	})
}

// googleRawRequest builds a Google create body as a generic map. The typed request struct carries
// omitempty on both configuration slices, so an empty Go slice and an absent field serialize
// identically; a map is the only way to put an explicit [] or {} on the wire.
func (s *ConnectionAPITestSuite) googleRawRequest(
	name string, config map[string]interface{}) map[string]interface{} {
	body := map[string]interface{}{
		"name":         name,
		"clientId":     "google-client",
		"clientSecret": "google-secret",
		"redirectUri":  "https://localhost:8095/callback",
		"scopes":       []string{"openid", "email", "profile"},
	}
	if config != nil {
		body["attributeConfiguration"] = config
	}
	return body
}

// A19: which nil-versus-empty distinctions actually survive the wire format. The section pointers carry a
// real distinction — a present-but-empty section suppresses seeding where an absent one triggers it — while
// the slices collapse, because omitempty makes an explicit [] indistinguishable from an absent field once
// serialized. Every case here is sent as a raw map: building them from the typed struct would make the
// "empty" and "omitted" requests byte-identical and the comparison vacuous.
func (s *ConnectionAPITestSuite) TestNilVersusEmptyConfigurationSections() {
	s.Run("present_but_empty_linking_section_suppresses_seeding", func() {
		cases := map[string]map[string]interface{}{
			"empty_object":     {"accountLinking": map[string]interface{}{}},
			"empty_attributes": {"accountLinking": map[string]interface{}{"attributes": []interface{}{}}},
		}

		for label, config := range cases {
			created := s.createConnection("google", s.googleRawRequest("Google Linking "+label, config))
			s.Require().NotNil(created.AttributeConfiguration, label)
			s.Require().NotNil(created.AttributeConfiguration.AccountLinking,
				"%s: a present section must survive as non-nil rather than being treated as absent", label)
			s.Empty(created.AttributeConfiguration.AccountLinking.Attributes,
				"%s: a present-but-empty section suppresses the email default", label)
			s.deleteConnection("google", created.ID)
		}

		// The contrast that makes the pointer distinction load-bearing: omitting the section entirely seeds it.
		created := s.createConnection("google", s.googleRawRequest("Google Linking omitted", nil))
		defer s.deleteConnection("google", created.ID)
		s.Require().NotNil(created.AttributeConfiguration)
		s.assertEmailLinkingSeeded(created.AttributeConfiguration)
	})

	s.Run("explicit_empty_and_omitted_mappings_collapse", func() {
		linking := map[string]interface{}{"attributes": []string{"email"}}
		cases := map[string]map[string]interface{}{
			"explicit_empty_array": {
				"accountLinking":            linking,
				"userTypeAttributeMappings": []interface{}{},
			},
			"omitted": {"accountLinking": linking},
		}

		for label, config := range cases {
			created := s.createConnection("google", s.googleRawRequest("Google Mappings "+label, config))
			s.Require().NotNil(created.AttributeConfiguration, label)
			s.NotNil(findMapping(created.AttributeConfiguration, s.userTypeName),
				"%s: an explicit empty array and an absent field both take the len()==0 seeding branch", label)
			s.deleteConnection("google", created.ID)
		}
	})
}

// A23: authorization mapping targets that name a real role, group, and resource-server permission are
// accepted on both create and update. A20-A22 prove the rejection side of the existence check; this is
// the accepting side, so the check is proven to gate on existence rather than reject everything.
func (s *ConnectionAPITestSuite) TestAttributeConfigurationWithExistingAuthorizationRuleMappingTargetsAccepted() {
	config := &testutils.AttributeConfiguration{
		UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
		AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
			Claim: "groups",
			Values: []testutils.AuthorizationRule{{
				Operator: testutils.AuthorizationOperatorEquals,
				Value:    "admins",
				Targets: []testutils.AuthorizationTarget{
					{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID},
					{Type: testutils.AuthorizationTargetGroup, ID: s.authzGroupID},
					{
						Type:             testutils.AuthorizationTargetPermission,
						ResourceServerID: s.authzResourceServerID,
						Permission:       "read",
					},
				},
			}},
		}}},
	}

	created := s.createConnection("oauth", s.oauthRequestWithConfig("OAuth Authz Mapping Accepted", config))
	defer s.deleteConnection("oauth", created.ID)
	s.Require().NotNil(created.AttributeConfiguration, "create response should echo the configuration")
	s.Equal(config.AuthorizationMapping, created.AttributeConfiguration.AuthorizationMapping)

	updateRes, err := doRequest(http.MethodPut, "/connections/oauth/"+created.ID,
		s.oauthRequestWithConfig("OAuth Authz Mapping Accepted", config))
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updateRes.status, string(updateRes.body))
}

// A28: a rule may target a role shared with the connection's organization unit, which is not the
// role's owner.
func (s *ConnectionAPITestSuite) TestAuthorizationRuleMappingAcceptsSharedRole() {
	res, err := doRequest(http.MethodPost, "/roles/"+s.authzRoleID+"/sharing-policies",
		map[string]interface{}{"childUnits": map[string]interface{}{
			"mode":  "selected",
			"units": []map[string]string{{"ouId": s.childOUID, "reach": "unit"}},
		}})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusCreated, res.status, string(res.body))
	var policy struct {
		ID string `json:"id"`
	}
	s.Require().NoError(res.decode(&policy))
	defer func() {
		if _, err := doRequest(http.MethodDelete,
			"/roles/"+s.authzRoleID+"/sharing-policies/"+policy.ID, nil); err != nil {
			s.T().Logf("failed to delete sharing policy: %v", err)
		}
	}()

	config := &testutils.AttributeConfiguration{
		UserTypeResolution: &testutils.UserTypeResolution{Default: s.userTypeName},
		AuthorizationMapping: &testutils.AuthorizationMapping{Rules: []testutils.AuthorizationRuleMapping{{
			Claim: "groups",
			Values: []testutils.AuthorizationRule{{
				Operator: testutils.AuthorizationOperatorEquals,
				Value:    "admins",
				Targets:  []testutils.AuthorizationTarget{{Type: testutils.AuthorizationTargetRole, ID: s.authzRoleID}},
			}},
		}}},
	}
	res, err = doRequest(http.MethodPost, "/connections/oauth",
		ownedBy(s.T(), s.childOUID, s.oauthRequestWithConfig("OAuth Authz Mapping Shared Role", config)))
	s.Require().NoError(err)
	s.Require().Equal(http.StatusCreated, res.status, string(res.body))
	var created connectionResponse
	s.Require().NoError(res.decode(&created))
	defer s.deleteConnection("oauth", created.ID)
	s.Equal(config.AuthorizationMapping, created.AttributeConfiguration.AuthorizationMapping)
}

// General headers remain separate from the outbound authentication block.
func (s *ConnectionAPITestSuite) TestSMSGatewayAuthorizationHeaderAllowed() {
	created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
		Name: "Gateway Header Auth", URL: "https://sms.example.com/send", HTTPMethod: "POST",
		HTTPHeaders: "Authorization: Bearer token",
	})
	s.Equal("Authorization: Bearer token", created.HTTPHeaders)
	s.deleteConnection("sms-gateway", created.ID)
}

func (s *ConnectionAPITestSuite) TestSMSGatewayBearerAndBasicAuthentication() {
	for _, test := range []struct {
		name           string
		authentication *outboundAuthentication
		visible        map[string]string
	}{
		{"bearer", &outboundAuthentication{Type: "bearer",
			Properties: map[string]string{"token": "secret-token"}},
			map[string]string{"token": maskedSecretValue}},
		{"basic", basicAuth("sms-user", "secret-password"),
			map[string]string{"username": "sms-user", "password": maskedSecretValue}},
	} {
		s.Run(test.name, func() {
			created := s.createConnection("sms-gateway", smsGatewayConnectionRequest{
				Name: "SMS Gateway " + test.name, URL: "https://sms.example.com/send", HTTPMethod: "POST",
				Authentication: test.authentication,
			})
			defer s.deleteConnection("sms-gateway", created.ID)
			s.Require().NotNil(created.Authentication)
			s.Equal(test.name, created.Authentication.Type)
			s.Equal(test.visible, created.Authentication.Properties)
		})
	}
}

func (s *ConnectionAPITestSuite) TestSMSGatewayRejectsInsecureAuthenticatedURLAndAuthorizationOverlap() {
	for _, authentication := range []*outboundAuthentication{
		{Type: "bearer", Properties: map[string]string{"token": "secret-token"}},
		basicAuth("sms-user", "secret-password"),
		{Type: "api_key", Properties: map[string]string{"X-API-Key": "secret-key"}},
	} {
		response, err := doRequest(http.MethodPost, "/connections/sms-gateway",
			ownedBy(s.T(), s.ouID, smsGatewayConnectionRequest{
				Name: "Insecure SMS Gateway", URL: "http://sms.example.com/send", HTTPMethod: "POST",
				Authentication: authentication,
			}))
		s.Require().NoError(err)
		s.Equal(http.StatusBadRequest, response.status, string(response.body))
	}
	for _, authentication := range []*outboundAuthentication{
		{Type: "bearer", Properties: map[string]string{"token": "secret-token"}},
		basicAuth("sms-user", "secret-password"),
	} {
		response, err := doRequest(http.MethodPost, "/connections/sms-gateway",
			ownedBy(s.T(), s.ouID, smsGatewayConnectionRequest{
				Name: "Overlapping SMS Gateway", URL: "https://sms.example.com/send", HTTPMethod: "POST",
				HTTPHeaders: "authorization: legacy-value", Authentication: authentication,
			}))
		s.Require().NoError(err)
		s.Equal(http.StatusBadRequest, response.status, string(response.body))
	}
}

// connectionMetaResponse is the payload of GET /connections/meta.
type connectionMetaResponse struct {
	Vendors []connectionVendorMeta `json:"vendors"`
}

// connectionVendorMeta is one vendor's entry in the metadata response.
type connectionVendorMeta struct {
	Vendor         string `json:"vendor"`
	Authentication struct {
		Methods []struct {
			Type        string `json:"type"`
			DisplayName string `json:"displayName"`
			Fields      []struct {
				Key        string `json:"key"`
				Type       string `json:"type"`
				Required   bool   `json:"required"`
				Credential bool   `json:"credential"`
			} `json:"fields"`
		} `json:"methods"`
	} `json:"authentication"`
}

// getConnectionMeta requests the metadata with the given query string and decodes it.
func (s *ConnectionAPITestSuite) getConnectionMeta(query string) connectionMetaResponse {
	s.T().Helper()
	res, err := doRequest(http.MethodGet, "/connections/meta"+query, nil)
	s.Require().NoError(err, query)
	s.Require().Equal(http.StatusOK, res.status, "%s: %s", query, string(res.body))
	var meta connectionMetaResponse
	s.Require().NoError(res.decode(&meta), query)
	return meta
}

// describeVendor requests one vendor's metadata. Filtering narrows the list rather than changing
// its shape, so the result is a one-element list naming that vendor.
func (s *ConnectionAPITestSuite) describeVendor(vendor string) connectionVendorMeta {
	s.T().Helper()
	meta := s.getConnectionMeta("?vendor=" + vendor)
	s.Require().Len(meta.Vendors, 1, vendor)
	s.Require().Equal(vendor, meta.Vendors[0].Vendor)
	return meta.Vendors[0]
}

// The console renders the authentication section from this endpoint rather than from a
// hardcoded list, so a method added server-side reaches it without a console release.
func (s *ConnectionAPITestSuite) TestConnectionMetaDescribesAuthenticationMethods() {
	for _, vendor := range []string{"email-smtp"} {
		meta := s.describeVendor(vendor)
		s.Require().Len(meta.Authentication.Methods, 2, vendor)
		s.Equal("none", meta.Authentication.Methods[0].Type, vendor)

		basic := meta.Authentication.Methods[1]
		s.Equal("basic", basic.Type, vendor)
		s.Require().Len(basic.Fields, 2, vendor)
		// Field order is part of the contract: a credential form shows the username first.
		s.Equal("username", basic.Fields[0].Key, vendor)
		s.Equal("password", basic.Fields[1].Key, vendor)
		s.False(basic.Fields[0].Credential, vendor)
		s.True(basic.Fields[1].Credential, vendor)
		s.NotEmpty(basic.DisplayName, vendor)
	}
}

// Fixed-credential vendors advertise no methods; SMS gateway supports every HTTP method.
func (s *ConnectionAPITestSuite) TestConnectionMetaVendorsWithoutConfigurableAuthentication() {
	for _, vendor := range []string{"twilio", "vonage", "google"} {
		s.Empty(s.describeVendor(vendor).Authentication.Methods, vendor)
	}
	methods := s.describeVendor("sms-gateway").Authentication.Methods
	s.Require().Len(methods, 4)
	s.Equal("none", methods[0].Type)
	s.Equal("bearer", methods[1].Type)
	s.Equal("basic", methods[2].Type)
	s.Equal("api_key", methods[3].Type)
}

// The authentication endpoint and the Identity Provider (Custom) connection offer the same methods as an SMTP
// connection: none and username and password.
func (s *ConnectionAPITestSuite) TestConnectionMetaExtensionConnectionsSupportNoneAndBasic() {
	for _, vendor := range []string{"authentication-endpoint", "custom-identity-provider"} {
		methods := s.describeVendor(vendor).Authentication.Methods
		s.Require().Len(methods, 2, vendor)
		s.Equal("none", methods[0].Type, vendor)
		s.Equal("basic", methods[1].Type, vendor)
	}
}

// Without a vendor filter, every registered vendor is described in a stable order.
func (s *ConnectionAPITestSuite) TestConnectionMetaWithoutVendorDescribesEveryVendor() {
	meta := s.getConnectionMeta("")

	names := make([]string, 0, len(meta.Vendors))
	for _, vendor := range meta.Vendors {
		names = append(names, vendor.Vendor)
		if vendor.Vendor == "email-smtp" {
			s.Len(vendor.Authentication.Methods, 2)
		}
	}
	s.Equal([]string{"google", "github", "oidc", "oauth", "vc-issuer", "authentication-endpoint",
		"custom-identity-provider", "twilio", "vonage", "sms-gateway", "email-smtp", "authzen-pdp", "http"}, names)
}

func (s *ConnectionAPITestSuite) TestConnectionMetaRejectsUnknownVendor() {
	res, err := doRequest(http.MethodGet, "/connections/meta?vendor=nope", nil)
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status)
}

func (s *ConnectionAPITestSuite) TestAuthenticationEndpointCRUDRoundTripWithSecretMasking() {
	created := s.createConnection("authentication-endpoint", authenticationEndpointRequest{
		Name: "Test Authentication Endpoint", URL: "https://auth.example.com/verify", TimeoutMS: 5000,
		Authentication: basicAuth("svc", "s3cret"),
	})
	defer s.deleteConnection("authentication-endpoint", created.ID)

	s.Equal("authentication-endpoint", created.Type)
	s.Equal("https://auth.example.com/verify", created.URL)
	s.Require().NotNil(created.Authentication)
	s.Equal("basic", created.Authentication.Type)
	s.Equal("svc", created.Authentication.Properties["username"])
	s.Equal(maskedSecretValue, created.Authentication.Properties["password"])

	// Omitting the password on update keeps the stored one while the origin is unchanged.
	res, err := doRequest(http.MethodPut, "/connections/authentication-endpoint/"+created.ID,
		authenticationEndpointRequest{
			Name: "Test Authentication Endpoint", URL: "https://auth.example.com/other", TimeoutMS: 5000,
			Authentication: basicAuth("svc", ""),
		})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var updated connectionResponse
	s.Require().NoError(res.decode(&updated))
	s.Equal("https://auth.example.com/other", updated.URL)
	s.Require().NotNil(updated.Authentication)
	s.Equal(maskedSecretValue, updated.Authentication.Properties["password"])
}

func (s *ConnectionAPITestSuite) TestAuthenticationEndpointUpdateRequiresFreshPasswordForNewOrigin() {
	created := s.createConnection("authentication-endpoint", authenticationEndpointRequest{
		Name: "Test Authentication Endpoint Origin", URL: "https://auth.example.com/verify",
		Authentication: basicAuth("svc", "original"),
	})
	defer s.deleteConnection("authentication-endpoint", created.ID)
	path := "/connections/authentication-endpoint/" + created.ID

	rejected, err := doRequest(http.MethodPut, path, authenticationEndpointRequest{
		Name: "Test Authentication Endpoint Origin", URL: "https://other.example.com/verify",
		Authentication: basicAuth("svc", ""),
	})
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, rejected.status, string(rejected.body))

	updated, err := doRequest(http.MethodPut, path, authenticationEndpointRequest{
		Name: "Test Authentication Endpoint Origin", URL: "https://other.example.com/verify",
		Authentication: basicAuth("svc", "replacement"),
	})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, updated.status, string(updated.body))
}

func (s *ConnectionAPITestSuite) TestAuthenticationEndpointRefusesACredentialOverPlainHTTP() {
	res, err := doRequest(http.MethodPost, "/connections/authentication-endpoint",
		ownedBy(s.T(), s.ouID, authenticationEndpointRequest{
			Name: "Test Authentication Endpoint Plain", URL: "http://auth.example.com/verify",
			Authentication: basicAuth("svc", "s3cret"),
		}))
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status, string(res.body))
}

func (s *ConnectionAPITestSuite) TestAuthenticationEndpointRefusesAMethodItDoesNotSupport() {
	for _, authType := range []string{"kerberos", "bearer", "api_key"} {
		res, err := doRequest(http.MethodPost, "/connections/authentication-endpoint",
			ownedBy(s.T(), s.ouID, authenticationEndpointRequest{
				Name: "Test Authentication Endpoint Method", URL: "https://auth.example.com/verify",
				Authentication: &outboundAuthentication{Type: authType},
			}))
		s.Require().NoError(err)
		s.Equal(http.StatusBadRequest, res.status, authType+": "+string(res.body))
	}
}

func (s *ConnectionAPITestSuite) TestAuthenticationEndpointBoundsItsTimeout() {
	for _, timeout := range []int{-1, 20001} {
		res, err := doRequest(http.MethodPost, "/connections/authentication-endpoint",
			ownedBy(s.T(), s.ouID, authenticationEndpointRequest{
				Name: "Test Authentication Endpoint Timeout", URL: "https://auth.example.com/verify",
				TimeoutMS: timeout,
			}))
		s.Require().NoError(err)
		s.assertRefusedWithCode(res, errCodeInvalidIDPProperty, fmt.Sprintf("timeout %d", timeout))
	}

	created := s.createConnection("authentication-endpoint", authenticationEndpointRequest{
		Name: "Test Authentication Endpoint Longest Timeout", URL: "https://auth.example.com/verify", TimeoutMS: 20000,
	})
	s.deleteConnection("authentication-endpoint", created.ID)
}

// A Basic user name cannot hold a colon, since the header joins the user name and password with one.
func (s *ConnectionAPITestSuite) TestAuthenticationEndpointRefusesAColonInTheBasicUserName() {
	res, err := doRequest(http.MethodPost, "/connections/authentication-endpoint",
		ownedBy(s.T(), s.ouID, authenticationEndpointRequest{
			Name: "Test Authentication Endpoint Colon", URL: "https://auth.example.com/verify",
			Authentication: basicAuth("svc:admin", "s3cret"),
		}))
	s.Require().NoError(err)
	s.assertRefusedWithCode(res, errCodeInvalidIDPProperty, "a user name with a colon")
}

// assertRefusedWithCode checks that res is a 400 carrying code.
func (s *ConnectionAPITestSuite) assertRefusedWithCode(res httpResult, code, context string) {
	s.T().Helper()
	s.Require().Equal(http.StatusBadRequest, res.status, "%s: %s", context, string(res.body))
	var body struct {
		Code string `json:"code"`
	}
	s.Require().NoError(res.decode(&body))
	s.Equal(code, body.Code, "%s: %s", context, string(res.body))
}

// An omitted authentication block means none, so the stored credential is discarded rather than sent anywhere.
func (s *ConnectionAPITestSuite) TestAuthenticationEndpointOmittedAuthenticationDiscardsTheCredential() {
	created := s.createConnection("authentication-endpoint", authenticationEndpointRequest{
		Name: "Test Authentication Endpoint Omitted", URL: "https://auth.example.com/verify",
		Authentication: basicAuth("svc", "s3cret"),
	})
	defer s.deleteConnection("authentication-endpoint", created.ID)

	res, err := doRequest(http.MethodPut, "/connections/authentication-endpoint/"+created.ID,
		authenticationEndpointRequest{Name: "Test Authentication Endpoint Omitted", URL: "https://auth.example.com/verify"})
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var updated connectionResponse
	s.Require().NoError(res.decode(&updated))
	s.Require().NotNil(updated.Authentication)
	s.Equal("none", updated.Authentication.Type)
}

const (
	customIdPInitiateURL = "https://idp.example.com/sign-in/start"
	customIdPURL         = "https://idp.example.com/sign-in/confirm"
	customIdPPath        = "/connections/custom-identity-provider"
	// errCodeInvalidIDPProperty is the refusal of a connection property the identity-provider service rejects.
	errCodeInvalidIDPProperty = "IDP-1006"
	// errCodeInvalidAuthenticationType is the refusal of an authentication method the connection does not offer.
	errCodeInvalidAuthenticationType = "CON-1012"
)

// customIdP returns an Identity Provider (Custom) request on the suite's fixed URLs with authentication.
func customIdP(name string, authentication *outboundAuthentication) customIdentityProviderRequest {
	return customIdentityProviderRequest{
		Name: name, InitiateURL: customIdPInitiateURL, URL: customIdPURL, TimeoutMS: 5000,
		Authentication: authentication,
	}
}

// putCustomIdP updates the Identity Provider (Custom) connection id with body.
func (s *ConnectionAPITestSuite) putCustomIdP(id string, body customIdentityProviderRequest) httpResult {
	s.T().Helper()
	res, err := doRequest(http.MethodPut, customIdPPath+"/"+id, body)
	s.Require().NoError(err)
	return res
}

// getCustomIdP reads the Identity Provider (Custom) connection id.
func (s *ConnectionAPITestSuite) getCustomIdP(id string) connectionResponse {
	s.T().Helper()
	res, err := doRequest(http.MethodGet, customIdPPath+"/"+id, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var fetched connectionResponse
	s.Require().NoError(res.decode(&fetched))
	return fetched
}

func (s *ConnectionAPITestSuite) TestCustomIdentityProviderCRUDRoundTripWithSecretMasking() {
	created := s.createConnection("custom-identity-provider", customIdP("Test Custom IdP", basicAuth("svc", "s3cret")))
	deleted := false
	defer func() {
		if !deleted {
			s.deleteConnection("custom-identity-provider", created.ID)
		}
	}()

	s.Equal("custom-identity-provider", created.Type)
	s.Equal(customIdPInitiateURL, created.InitiateURL, "the initiate URL should be stored")
	s.Equal(customIdPURL, created.URL, "the URL should be stored")
	s.Equal(5000, created.TimeoutMS, "the timeout should be stored")
	s.Require().NotNil(created.Authentication)
	s.Equal("basic", created.Authentication.Type)
	s.Equal("svc", created.Authentication.Properties["username"])
	s.Equal(maskedSecretValue, created.Authentication.Properties["password"], "the secret must be masked on create")
	s.NotContains(string(mustMarshal(s.T(), created)), "s3cret", "the secret must never be returned")

	fetched := s.getCustomIdP(created.ID)
	s.Equal("Test Custom IdP", fetched.Name)
	s.Equal(customIdPInitiateURL, fetched.InitiateURL)
	s.Equal(customIdPURL, fetched.URL)
	s.Require().NotNil(fetched.Authentication)
	s.Equal(maskedSecretValue, fetched.Authentication.Properties["password"], "the secret must be masked on read")

	// The vendor list and the flat list both show the connection under its own type.
	res, err := doRequest(http.MethodGet, customIdPPath, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var vendorList []connectionInstance
	s.Require().NoError(res.decode(&vendorList))
	s.True(containsID(vendorList, created.ID), "the vendor list should include the connection")
	res, err = doRequest(http.MethodGet, "/connections?category=identity-provider&limit=100", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var flat connectionListResponse
	s.Require().NoError(res.decode(&flat))
	found := false
	for _, instance := range flat.Connections {
		if instance.ID == created.ID {
			found = true
			s.Equal("custom-identity-provider", instance.Type, "the flat list should name the vendor")
		}
	}
	s.True(found, "the flat identity-provider list should include the connection")

	// Another vendor's path does not reach it.
	res, err = doRequest(http.MethodGet, "/connections/authentication-endpoint/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, res.status, "an authentication endpoint path must not reach the connection")

	// Omitting the password keeps the stored one while both origins are unchanged.
	update := customIdP("Test Custom IdP Renamed", basicAuth("svc", ""))
	update.InitiateURL = "https://idp.example.com/other/start"
	update.URL = "https://idp.example.com/other/confirm"
	res = s.putCustomIdP(created.ID, update)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	updated := s.getCustomIdP(created.ID)
	s.Equal("Test Custom IdP Renamed", updated.Name)
	s.Equal("https://idp.example.com/other/start", updated.InitiateURL)
	s.Equal("https://idp.example.com/other/confirm", updated.URL)
	s.Require().NotNil(updated.Authentication)
	s.Equal("basic", updated.Authentication.Type)
	s.Equal(maskedSecretValue, updated.Authentication.Properties["password"], "the stored secret should be kept")

	s.deleteConnection("custom-identity-provider", created.ID)
	deleted = true
	res, err = doRequest(http.MethodGet, customIdPPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, res.status, "a deleted connection must not be readable")
}

// The credential is bound to the origin it was given for. Moving the URLs to another origin, or changing the
// user name, without the password again is refused and leaves the stored connection unchanged; with the
// password it is accepted. The URLs must share one origin, so neither can move alone.
func (s *ConnectionAPITestSuite) TestCustomIdentityProviderNewTargetRequiresTheSecretAgain() {
	created := s.createConnection("custom-identity-provider",
		customIdP("Test Custom IdP Origin", basicAuth("svc", "original")))
	defer s.deleteConnection("custom-identity-provider", created.ID)

	cases := map[string]func(*customIdentityProviderRequest){
		"Origin": func(r *customIdentityProviderRequest) {
			r.InitiateURL = "https://other.example.com/sign-in/start"
			r.URL = "https://other.example.com/sign-in/confirm"
		},
		"Username": func(r *customIdentityProviderRequest) {
			r.Authentication = basicAuth("someone-else", "")
		},
	}
	for name, change := range cases {
		s.Run(name, func() {
			rejected := customIdP("Test Custom IdP Origin", basicAuth("svc", ""))
			change(&rejected)
			res := s.putCustomIdP(created.ID, rejected)
			s.Equal(http.StatusBadRequest, res.status, string(res.body))
			s.Equal(errCodeInvalidIDPProperty, res.errorCode(), string(res.body))
			stored := s.getCustomIdP(created.ID)
			s.Equal(customIdPInitiateURL, stored.InitiateURL, "a refused update must leave the initiate URL")
			s.Equal(customIdPURL, stored.URL, "a refused update must leave the URL")
			s.Require().NotNil(stored.Authentication)
			s.Equal("svc", stored.Authentication.Properties["username"], "a refused update must leave the user name")
		})
	}

	accepted := customIdP("Test Custom IdP Origin", basicAuth("svc2", "replacement"))
	accepted.InitiateURL = "https://other.example.com/sign-in/start"
	accepted.URL = "https://other.example.com/sign-in/confirm"
	res := s.putCustomIdP(created.ID, accepted)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	stored := s.getCustomIdP(created.ID)
	s.Equal("https://other.example.com/sign-in/start", stored.InitiateURL)
	s.Equal("https://other.example.com/sign-in/confirm", stored.URL)
	s.Equal("svc2", stored.Authentication.Properties["username"])
}

func (s *ConnectionAPITestSuite) TestCustomIdentityProviderRefusesURLsOnDifferentOrigins() {
	for name, urls := range map[string][2]string{
		"Host":   {"https://idp.example.com/start", "https://other.example.com/confirm"},
		"Port":   {"https://idp.example.com/start", "https://idp.example.com:8443/confirm"},
		"Scheme": {"http://idp.example.com/start", "https://idp.example.com/confirm"},
	} {
		s.Run(name, func() {
			res, err := doRequest(http.MethodPost, customIdPPath, ownedBy(s.T(), s.ouID, customIdentityProviderRequest{
				Name: "Test Custom IdP Origins " + name, InitiateURL: urls[0], URL: urls[1],
			}))
			s.Require().NoError(err)
			s.Equal(http.StatusBadRequest, res.status, string(res.body))
			s.Equal(errCodeInvalidIDPProperty, res.errorCode(), string(res.body))
		})
	}
}

func (s *ConnectionAPITestSuite) TestCustomIdentityProviderRefusesInvalidURLs() {
	for name, urls := range map[string][2]string{
		"InitiateURLNotHTTP":  {"ftp://idp.example.com/start", customIdPURL},
		"URLNotHTTP":          {customIdPInitiateURL, "javascript:alert(1)"},
		"InitiateURLWithUser": {"https://user:pass@idp.example.com/start", customIdPURL},
		"URLWithUser":         {customIdPInitiateURL, "https://user@idp.example.com/confirm"},
		"URLRelative":         {customIdPInitiateURL, "/sign-in/confirm"},
		"InitiateURLMissing":  {"", customIdPURL},
		"URLMissing":          {customIdPInitiateURL, ""},
	} {
		s.Run(name, func() {
			res, err := doRequest(http.MethodPost, customIdPPath, ownedBy(s.T(), s.ouID, customIdentityProviderRequest{
				Name: "Test Custom IdP URL " + name, InitiateURL: urls[0], URL: urls[1],
			}))
			s.Require().NoError(err)
			s.Equal(http.StatusBadRequest, res.status, string(res.body))
			s.Equal(errCodeInvalidIDPProperty, res.errorCode(), string(res.body))
		})
	}
}

// A credential is only sent over https. Without one, plain http is accepted, which is the boundary control.
func (s *ConnectionAPITestSuite) TestCustomIdentityProviderRefusesACredentialOverPlainHTTP() {
	plain := customIdentityProviderRequest{
		Name: "Test Custom IdP Plain", InitiateURL: "http://idp.example.com/start", URL: "http://idp.example.com/confirm",
		Authentication: basicAuth("svc", "s3cret"),
	}
	res, err := doRequest(http.MethodPost, customIdPPath, ownedBy(s.T(), s.ouID, plain))
	s.Require().NoError(err)
	s.Equal(http.StatusBadRequest, res.status, string(res.body))
	s.Equal(errCodeInvalidIDPProperty, res.errorCode(), string(res.body))

	plain.Authentication = nil
	created := s.createConnection("custom-identity-provider", plain)
	defer s.deleteConnection("custom-identity-provider", created.ID)
	s.Require().NotNil(created.Authentication)
	s.Equal("none", created.Authentication.Type, "plain http without a credential should be accepted")
}

func (s *ConnectionAPITestSuite) TestCustomIdentityProviderRefusesAMethodItDoesNotSupport() {
	for _, authType := range []string{"kerberos", "bearer", "api_key"} {
		res, err := doRequest(http.MethodPost, customIdPPath, ownedBy(s.T(), s.ouID,
			customIdP("Test Custom IdP Method", &outboundAuthentication{Type: authType})))
		s.Require().NoError(err)
		s.Equal(http.StatusBadRequest, res.status, authType+": "+string(res.body))
		s.Equal(errCodeInvalidAuthenticationType, res.errorCode(), authType+": "+string(res.body))
	}
}

// An omitted authentication block means none, both on create and on an update, which discards a stored
// credential rather than keeping it.
func (s *ConnectionAPITestSuite) TestCustomIdentityProviderOmittedAuthenticationIsNone() {
	created := s.createConnection("custom-identity-provider", customIdP("Test Custom IdP Omitted", nil))
	defer s.deleteConnection("custom-identity-provider", created.ID)
	s.Require().NotNil(created.Authentication, "the response should always carry an authentication block")
	s.Equal("none", created.Authentication.Type, "an omitted authentication should be none")

	res := s.putCustomIdP(created.ID, customIdP("Test Custom IdP Omitted", basicAuth("svc", "s3cret")))
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	s.Equal("basic", s.getCustomIdP(created.ID).Authentication.Type)

	res = s.putCustomIdP(created.ID, customIdP("Test Custom IdP Omitted", nil))
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	stored := s.getCustomIdP(created.ID)
	s.Require().NotNil(stored.Authentication)
	s.Equal("none", stored.Authentication.Type, "omitting authentication on update should discard the credential")
	s.Empty(stored.Authentication.Properties, "no credential property should remain")
}

func mustMarshal(t *testing.T, v interface{}) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
