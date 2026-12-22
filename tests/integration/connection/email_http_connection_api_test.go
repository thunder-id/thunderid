// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/tests/integration/testutils"
)

const (
	emailHTTPPath = "/connections/email-http"

	emailHTTPInvalidRequestCode = "MNS-1006"

	emailHTTPURL      = "https://notify.example.com/v1/email"
	emailHTTPOtherURL = "https://relay.example.com/v1/email"
)

// emailHTTPConnectionRequest mirrors the connection package's emailHTTPConnectionRequest.
type emailHTTPConnectionRequest struct {
	Name           string                  `json:"name"`
	OUID           string                  `json:"ouId,omitempty"`
	URL            string                  `json:"url"`
	Headers        []httpConnHeader        `json:"headers,omitempty"`
	Authentication *outboundAuthentication `json:"authentication,omitempty"`
	FromAddress    string                  `json:"fromAddress,omitempty"`
	FromName       string                  `json:"fromName,omitempty"`
}

// emailHTTPConnectionResponse mirrors the connection package's emailHTTPConnectionResponse.
type emailHTTPConnectionResponse struct {
	ID             string                  `json:"id"`
	Name           string                  `json:"name"`
	OUID           string                  `json:"ouId"`
	Type           string                  `json:"type"`
	URL            string                  `json:"url"`
	Headers        []httpConnHeader        `json:"headers"`
	Authentication *outboundAuthentication `json:"authentication"`
	FromAddress    string                  `json:"fromAddress"`
	FromName       string                  `json:"fromName"`
}

// EmailHTTPConnectionAPITestSuite covers the /connections/email-http management API. Sending
// through the provider is covered by the notification suite.
type EmailHTTPConnectionAPITestSuite struct {
	suite.Suite
	ouID       string
	createdIDs []string
}

func TestEmailHTTPConnectionAPITestSuite(t *testing.T) {
	suite.Run(t, new(EmailHTTPConnectionAPITestSuite))
}

func (s *EmailHTTPConnectionAPITestSuite) SetupSuite() {
	ouID, err := testutils.CreateOrganizationUnit(testutils.OrganizationUnit{
		Handle: "email-http-conn-api-ou", Name: "HTTP Email Connection API OU",
	})
	s.Require().NoError(err, "failed to create organization unit")
	s.ouID = ouID
}

func (s *EmailHTTPConnectionAPITestSuite) TearDownSuite() {
	for i := len(s.createdIDs) - 1; i >= 0; i-- {
		res, err := doRequest(http.MethodDelete, emailHTTPPath+"/"+s.createdIDs[i], nil)
		if err != nil {
			s.T().Logf("failed to delete HTTP email provider %s: %v", s.createdIDs[i], err)
			continue
		}
		if res.status != http.StatusNoContent {
			s.T().Logf("failed to delete HTTP email provider %s: %d %s", s.createdIDs[i], res.status,
				string(res.body))
		}
	}
	if s.ouID != "" {
		if err := testutils.DeleteOrganizationUnit(s.ouID); err != nil {
			s.T().Logf("failed to delete organization unit: %v", err)
		}
	}
}

// post sends a create request and tracks anything it created for teardown, whatever the test expected.
func (s *EmailHTTPConnectionAPITestSuite) post(body interface{}) httpResult {
	s.T().Helper()
	res, err := doRequest(http.MethodPost, emailHTTPPath, ownedBy(s.T(), s.ouID, body))
	s.Require().NoError(err, "Create HTTP email provider request failed")
	if res.status == http.StatusCreated {
		var created emailHTTPConnectionResponse
		if res.decode(&created) == nil && created.ID != "" {
			s.createdIDs = append(s.createdIDs, created.ID)
		}
	}
	return res
}

func (s *EmailHTTPConnectionAPITestSuite) create(body emailHTTPConnectionRequest) emailHTTPConnectionResponse {
	s.T().Helper()
	res := s.post(body)
	s.Require().Equal(http.StatusCreated, res.status, "Create should succeed: %s", string(res.body))
	var created emailHTTPConnectionResponse
	s.Require().NoError(res.decode(&created), "Create response should decode")
	return created
}

func (s *EmailHTTPConnectionAPITestSuite) get(id string) emailHTTPConnectionResponse {
	s.T().Helper()
	res, err := doRequest(http.MethodGet, emailHTTPPath+"/"+id, nil)
	s.Require().NoError(err, "Get HTTP email provider request failed")
	s.Require().Equal(http.StatusOK, res.status, "Get should succeed: %s", string(res.body))
	var fetched emailHTTPConnectionResponse
	s.Require().NoError(res.decode(&fetched), "Get response should decode")
	return fetched
}

func (s *EmailHTTPConnectionAPITestSuite) put(id string, body interface{}) httpResult {
	s.T().Helper()
	res, err := doRequest(http.MethodPut, emailHTTPPath+"/"+id, body)
	s.Require().NoError(err, "Update HTTP email provider request failed")
	return res
}

func (s *EmailHTTPConnectionAPITestSuite) requireUpdated(id string, body interface{},
	context string) emailHTTPConnectionResponse {
	s.T().Helper()
	res := s.put(id, body)
	s.Require().Equal(http.StatusOK, res.status, "%s: %s", context, string(res.body))
	var updated emailHTTPConnectionResponse
	s.Require().NoError(res.decode(&updated), "%s: update response should decode", context)
	return updated
}

func (s *EmailHTTPConnectionAPITestSuite) assertInvalid(res httpResult, context string) {
	s.T().Helper()
	s.Equal(http.StatusBadRequest, res.status, "%s: %s", context, string(res.body))
	s.Equal(emailHTTPInvalidRequestCode, res.errorCode(), "%s: %s", context, string(res.body))
}

func (s *EmailHTTPConnectionAPITestSuite) TestCRUDRoundTrip() {
	headers := []httpConnHeader{
		{Name: "X-Tenant", Value: "acme"},
		{Name: "Accept", Value: "application/json, text/plain"},
	}
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Round Trip", URL: emailHTTPURL, Headers: headers,
		Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
			"token": "email-http-bearer-secret",
		}},
		FromAddress: "no-reply@example.com", FromName: "Example",
	})
	s.Equal("email-http", created.Type)
	s.Equal(s.ouID, created.OUID)
	s.Equal(emailHTTPURL, created.URL)
	s.Equal(headers, created.Headers, "Headers are returned as written, a comma in a value included")
	s.Equal("no-reply@example.com", created.FromAddress)
	s.Equal("Example", created.FromName)
	s.Require().NotNil(created.Authentication)
	s.Equal("bearer", created.Authentication.Type)
	s.Equal(maskedSecretValue, created.Authentication.Properties["token"])

	fetched := s.get(created.ID)
	s.Equal(created, fetched)

	res, err := doRequest(http.MethodGet, "/connections?category=email-provider&limit=100", nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	s.NotContains(string(res.body), "email-http-bearer-secret")
	var list connectionListResponse
	s.Require().NoError(res.decode(&list))
	found := false
	for _, instance := range list.Connections {
		if instance.ID == created.ID {
			found = true
			s.Equal("email-http", instance.Type)
			s.Contains(instance.Categories, "email-provider")
		}
	}
	s.True(found, "The provider must be listed under the email-provider category")

	deleted, err := doRequest(http.MethodDelete, emailHTTPPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Require().Equal(http.StatusNoContent, deleted.status, string(deleted.body))
	missing, err := doRequest(http.MethodGet, emailHTTPPath+"/"+created.ID, nil)
	s.Require().NoError(err)
	s.Equal(http.StatusNotFound, missing.status, string(missing.body))
}

func (s *EmailHTTPConnectionAPITestSuite) TestUpdateReplacesSenderAndHeadersAndKeepsCredential() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Replace", URL: emailHTTPURL,
		Headers: []httpConnHeader{{Name: "X-Tenant", Value: "acme"}},
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-Relay-Key": "email-http-api-key-secret",
		}},
		FromAddress: "no-reply@example.com", FromName: "Example",
	})

	updated := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email Replace", URL: emailHTTPURL,
	}, "An update that leaves out the sender, the headers and the authentication should succeed")
	s.Empty(updated.FromAddress, "An omitted fromAddress is removed")
	s.Empty(updated.FromName, "An omitted fromName is removed")
	s.Empty(updated.Headers, "Omitted headers are removed")
	s.Require().NotNil(updated.Authentication)
	s.Equal("api_key", updated.Authentication.Type, "An omitted authentication keeps the stored method")
	s.Equal(maskedSecretValue, updated.Authentication.Properties["X-Relay-Key"],
		"An omitted authentication keeps the stored credential while the URL is unchanged")
}

func (s *EmailHTTPConnectionAPITestSuite) TestURLChangeNeedsTheCredentialAgain() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email URL Change", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
			"token": "email-http-url-change-secret",
		}},
	})

	for name, authentication := range map[string]*outboundAuthentication{
		"omitted authentication": nil,
		"masked token":           {Type: "bearer", Properties: map[string]string{"token": maskedSecretValue}},
		"token left out":         {Type: "bearer"},
	} {
		s.Run(name, func() {
			s.assertInvalid(s.put(created.ID, emailHTTPConnectionRequest{
				Name: "HTTP Email URL Change", URL: emailHTTPOtherURL, Authentication: authentication,
			}), "A URL change without a new credential must be refused")
		})
	}
	s.Equal(emailHTTPURL, s.get(created.ID).URL, "A refused update leaves the URL unchanged")

	rotated := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email URL Change", URL: emailHTTPOtherURL,
		Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
			"token": "email-http-url-change-secret-2",
		}},
	}, "A URL change with a new credential should succeed")
	s.Equal(emailHTTPOtherURL, rotated.URL)
	s.Equal(maskedSecretValue, rotated.Authentication.Properties["token"])

	cleared := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email URL Change", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "none"},
	}, "A URL change that sets the authentication to none should succeed")
	s.Equal(emailHTTPURL, cleared.URL)
	s.Require().NotNil(cleared.Authentication)
	s.Equal("none", cleared.Authentication.Type)

	moved := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email URL Change", URL: emailHTTPOtherURL,
	}, "A provider without a credential can change its URL freely")
	s.Equal(emailHTTPOtherURL, moved.URL)
}

// AC3.9: a password left out or sent masked keeps the stored one only while the username is unchanged.
func (s *EmailHTTPConnectionAPITestSuite) TestPasswordIsKeptOnlyForTheSameUsername() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Kept Password", URL: emailHTTPURL,
		Authentication: basicAuth("relay-user", "email-http-basic-secret"),
	})

	for _, password := range []string{"", maskedSecretValue} {
		kept := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
			Name: "HTTP Email Kept Password", URL: emailHTTPURL,
			Authentication: basicAuth("relay-user", password),
		}, fmt.Sprintf("A password sent as %q with the same username should keep the stored password", password))
		s.Equal("relay-user", kept.Authentication.Properties["username"])
		s.Equal(maskedSecretValue, kept.Authentication.Properties["password"])
	}

	for _, password := range []string{"", maskedSecretValue} {
		s.assertInvalid(s.put(created.ID, emailHTTPConnectionRequest{
			Name: "HTTP Email Kept Password", URL: emailHTTPURL,
			Authentication: basicAuth("other-user", password),
		}), fmt.Sprintf("A password sent as %q with a changed username must be refused", password))
	}
}

// AC3.9: a bearer token left out or sent masked keeps the stored one while the URL is unchanged.
func (s *EmailHTTPConnectionAPITestSuite) TestTokenIsKeptForTheSameURL() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Kept Token", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
			"token": "email-http-kept-token-secret",
		}},
	})

	for _, properties := range []map[string]string{nil, {"token": maskedSecretValue}} {
		kept := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
			Name: "HTTP Email Kept Token", URL: emailHTTPURL,
			Authentication: &outboundAuthentication{Type: "bearer", Properties: properties},
		}, fmt.Sprintf("A token left out or masked should keep the stored token: %v", properties))
		s.Equal(maskedSecretValue, kept.Authentication.Properties["token"])
	}
}

func (s *EmailHTTPConnectionAPITestSuite) TestMaskedAPIKeyValueIsKeptOnlyForTheSameHeaders() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Masked Key", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-Relay-Key": "email-http-masked-key-secret",
		}},
	})

	kept := s.requireUpdated(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email Masked Key", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-Relay-Key": maskedSecretValue,
		}},
	}, "A masked API key value for the same header should keep the stored value")
	s.Equal(maskedSecretValue, kept.Authentication.Properties["X-Relay-Key"])

	s.assertInvalid(s.put(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email Masked Key", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-Other-Key": maskedSecretValue,
		}},
	}), "A masked value for a header that has no stored value must be refused")
}

func (s *EmailHTTPConnectionAPITestSuite) TestURLRules() {
	for name, url := range map[string]string{
		"localhost":         "http://localhost:8080/email",
		"loopback IPv4":     "http://127.0.0.1:8080/email",
		"loopback IPv6":     "http://[::1]:8080/email",
		"https remote host": "https://notify.example.com/email",
	} {
		s.Run("accepts "+name, func() {
			res := s.post(emailHTTPConnectionRequest{Name: "HTTP Email URL " + name, URL: url})
			s.Equal(http.StatusCreated, res.status, string(res.body))
		})
	}

	for name, request := range map[string]emailHTTPConnectionRequest{
		"plain http to a remote host": {URL: "http://notify.example.com/email"},
		"plain http to a remote host with a credential": {URL: "http://notify.example.com/email",
			Authentication: &outboundAuthentication{Type: "bearer", Properties: map[string]string{
				"token": "email-http-plain-secret",
			}}},
		"missing URL":      {},
		"relative URL":     {URL: "/email"},
		"other scheme":     {URL: "ftp://notify.example.com/email"},
		"user information": {URL: "https://user:pass@notify.example.com/email"},
		"fragment":         {URL: "https://notify.example.com/email#part"},
	} {
		s.Run("refuses "+name, func() {
			request.Name = "HTTP Email Bad URL"
			s.assertInvalid(s.post(request), name)
		})
	}
}

func (s *EmailHTTPConnectionAPITestSuite) TestHeaderRules() {
	apiKey := &outboundAuthentication{Type: "api_key", Properties: map[string]string{
		"X-Relay-Key": "header-rules-key",
	}}
	tests := []struct {
		name           string
		headers        []httpConnHeader
		authentication *outboundAuthentication
	}{
		{"credential header Authorization", []httpConnHeader{{Name: "Authorization", Value: "Bearer x"}}, nil},
		{"credential header Cookie", []httpConnHeader{{Name: "Cookie", Value: "session=x"}}, nil},
		{"credential header X-Api-Key", []httpConnHeader{{Name: "x-api-key", Value: "x"}}, nil},
		{"credential header Proxy-Authorization",
			[]httpConnHeader{{Name: "Proxy-Authorization", Value: "Basic x"}}, nil},
		{"client managed Content-Type", []httpConnHeader{{Name: "Content-Type", Value: "text/plain"}}, nil},
		{"client managed Host", []httpConnHeader{{Name: "Host", Value: "evil.example.com"}}, nil},
		{"repeated name", []httpConnHeader{{Name: "X-Tenant", Value: "a"}, {Name: "x-tenant", Value: "b"}}, nil},
		{"invalid name", []httpConnHeader{{Name: "X Tenant", Value: "a"}}, nil},
		{"CRLF in value", []httpConnHeader{{Name: "X-Tenant", Value: "a\r\nX-Injected: b"}}, nil},
		{"NUL in value", []httpConnHeader{{Name: "X-Tenant", Value: "a\x00b"}}, nil},
		{"repeats the API key header", []httpConnHeader{{Name: "x-relay-key", Value: "a"}}, apiKey},
	}
	for _, test := range tests {
		s.Run(test.name, func() {
			s.assertInvalid(s.post(emailHTTPConnectionRequest{
				Name: "HTTP Email Bad Header", URL: emailHTTPURL, Headers: test.headers,
				Authentication: test.authentication,
			}), test.name)
		})
	}

	s.Run("tab in value", func() {
		res := s.post(emailHTTPConnectionRequest{
			Name: "HTTP Email Tab Header", URL: emailHTTPURL,
			Headers: []httpConnHeader{{Name: "X-Tenant", Value: "a\tb"}},
		})
		s.Equal(http.StatusCreated, res.status, string(res.body))
	})
}

func (s *EmailHTTPConnectionAPITestSuite) TestHeaderRepeatingTheStoredAuthenticationIsRefusedOnUpdate() {
	created := s.create(emailHTTPConnectionRequest{
		Name: "HTTP Email Stored Auth Header", URL: emailHTTPURL,
		Authentication: &outboundAuthentication{Type: "api_key", Properties: map[string]string{
			"X-Relay-Key": "stored-auth-header-key",
		}},
	})

	s.assertInvalid(s.put(created.ID, emailHTTPConnectionRequest{
		Name: "HTTP Email Stored Auth Header", URL: emailHTTPURL,
		Headers: []httpConnHeader{{Name: "X-Relay-Key", Value: "a"}},
	}), "A header that repeats the kept API key header must be refused")
}

func (s *EmailHTTPConnectionAPITestSuite) TestSenderRules() {
	for name, request := range map[string]emailHTTPConnectionRequest{
		"fromName with a line break":   {FromAddress: "no-reply@example.com", FromName: "Example\r\nBcc: x@example.org"},
		"fromName without fromAddress": {FromName: "Example"},
		"fromAddress with a name":      {FromAddress: "Example <no-reply@example.com>"},
		"fromAddress not an address":   {FromAddress: "no-reply"},
	} {
		s.Run(name, func() {
			request.Name = "HTTP Email Bad Sender"
			request.URL = emailHTTPURL
			s.assertInvalid(s.post(request), name)
		})
	}
}

func (s *EmailHTTPConnectionAPITestSuite) TestAuthenticationValidation() {
	for name, authentication := range map[string]*outboundAuthentication{
		"unknown type":            {Type: "oauth2"},
		"bearer without a token":  {Type: "bearer"},
		"basic without password":  basicAuth("relay-user", ""),
		"api_key without headers": {Type: "api_key"},
		"masked token on create":  {Type: "bearer", Properties: map[string]string{"token": maskedSecretValue}},
	} {
		s.Run(name, func() {
			s.assertInvalid(s.post(emailHTTPConnectionRequest{
				Name: "HTTP Email Bad Auth", URL: emailHTTPURL, Authentication: authentication,
			}), name)
		})
	}
}

func (s *EmailHTTPConnectionAPITestSuite) TestSecretsAreMaskedForEveryMethod() {
	for name, authentication := range map[string]*outboundAuthentication{
		"basic":  basicAuth("relay-user", "masked-basic-secret"),
		"bearer": {Type: "bearer", Properties: map[string]string{"token": "masked-bearer-secret"}},
		"api_key": {Type: "api_key", Properties: map[string]string{
			"X-First-Key": "masked-first-secret", "X-Second-Key": "masked-second-secret",
		}},
	} {
		s.Run(name, func() {
			res := s.post(emailHTTPConnectionRequest{
				Name: "HTTP Email Masked " + name, URL: emailHTTPURL, Authentication: authentication,
			})
			s.Require().Equal(http.StatusCreated, res.status, string(res.body))
			s.NotContains(string(res.body), "masked-")
			var created emailHTTPConnectionResponse
			s.Require().NoError(res.decode(&created))
			fetched, err := doRequest(http.MethodGet, emailHTTPPath+"/"+created.ID, nil)
			s.Require().NoError(err)
			s.NotContains(string(fetched.body), "masked-", "A read must never return a secret")
			for field, value := range created.Authentication.Properties {
				if field != "username" {
					s.Equal(maskedSecretValue, value, "%s must be masked", field)
				}
			}
		})
	}
}

func (s *EmailHTTPConnectionAPITestSuite) TestMetaDescribesTheHTTPAuthenticationMethods() {
	res, err := doRequest(http.MethodGet, "/connections/meta?vendor=email-http", nil)
	s.Require().NoError(err, "Meta request failed")
	s.Require().Equal(http.StatusOK, res.status, string(res.body))
	var meta connectionMetaResponse
	s.Require().NoError(res.decode(&meta), "Meta response should decode")
	s.Require().Len(meta.Vendors, 1, "Filtering by vendor should return one entry")
	s.Equal("email-http", meta.Vendors[0].Vendor)
	types := make([]string, 0, len(meta.Vendors[0].Authentication.Methods))
	for _, method := range meta.Vendors[0].Authentication.Methods {
		types = append(types, method.Type)
	}
	s.ElementsMatch([]string{"none", "basic", "bearer", "api_key"}, types)
}
