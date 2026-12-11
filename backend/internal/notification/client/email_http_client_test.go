// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	"github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/tests/mocks/httpmock"
)

type EmailHTTPClientTestSuite struct {
	suite.Suite
}

func TestEmailHTTPClientTestSuite(t *testing.T) {
	suite.Run(t, new(EmailHTTPClientTestSuite))
}

func (suite *EmailHTTPClientTestSuite) SetupSuite() {
	testConfig := &config.Config{
		Crypto: config.CryptoConfig{
			Encryption: engineconfig.EncryptionConfig{
				Key: "0579f866ac7c9273580d0ff163fa01a7b2401a7ff3ddc3e3b14ae3136fa6025e",
			},
		},
	}
	if err := config.InitializeServerRuntime("", testConfig); err != nil {
		suite.T().Fatalf("Failed to initialize server runtime: %v", err)
	}
}

// emailHTTPSender returns an HTTP email provider sender for the given URL and extra properties.
func (suite *EmailHTTPClientTestSuite) emailHTTPSender(rawURL string,
	properties ...cmodels.Property) common.NotificationSenderDTO {
	return common.NotificationSenderDTO{
		Name:       "Test HTTP Email Provider",
		Type:       common.NotificationSenderTypeEmail,
		Provider:   common.NotificationProviderTypeCustom,
		Properties: append([]cmodels.Property{createProperty(common.CustomPropKeyURL, rawURL, false)}, properties...),
	}
}

// authProperties returns the stored properties of an outbound authentication configuration.
func (suite *EmailHTTPClientTestSuite) authProperties(cfg outboundauth.Config) []cmodels.Property {
	properties, err := outboundauth.ToProperties(cfg)
	suite.Require().NoError(err)
	return properties
}

// newClient builds an HTTP email provider client that may reach the loopback test servers.
func (suite *EmailHTTPClientTestSuite) newClient(sender common.NotificationSenderDTO) EmailClientInterface {
	client, err := newEmailHTTPClient(context.Background(), sender, privateAllowed)
	suite.Require().NoError(err)
	return client
}

func (suite *EmailHTTPClientTestSuite) email() common.EmailData {
	return common.EmailData{
		To:      []string{"user@example.com"},
		Subject: "Reset your password",
		Body:    "<p>Hello</p>",
		IsHTML:  true,
	}
}

func (suite *EmailHTTPClientTestSuite) TestGetName() {
	client := suite.newClient(suite.emailHTTPSender("https://notify.example.com/email"))
	suite.Equal("Test HTTP Email Provider", client.GetName())
}

func (suite *EmailHTTPClientTestSuite) TestParseConfigDefaults() {
	config, err := parseEmailHTTPConfig(suite.emailHTTPSender(" https://notify.example.com/email ").Properties)

	suite.Require().NoError(err)
	suite.Equal("https://notify.example.com/email", config.url)
	suite.Empty(config.httpHeaders)
	suite.Equal(outboundauth.TypeNone, config.auth.Type)
}

func (suite *EmailHTTPClientTestSuite) TestValidatePropertiesAccepts() {
	for name, properties := range map[string][]cmodels.Property{
		"loopback http":  {createProperty(common.CustomPropKeyURL, "http://127.0.0.1:8080/email", false)},
		"localhost http": {createProperty(common.CustomPropKeyURL, "http://localhost:8080/email", false)},
		"method and content type ignored": {
			createProperty(common.CustomPropKeyURL, "https://notify.example.com/email", false),
			createProperty(common.CustomPropKeyHTTPMethod, "PUT", false),
			createProperty(common.CustomPropKeyContentType, "FORM", false),
		},
		"sender and headers": {
			createProperty(common.CustomPropKeyURL, "https://notify.example.com/email", false),
			createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"X-Tenant","value":"acme"},`+
				`{"name":"Accept","value":"application/json, text/plain"}]`, false),
			createProperty(common.EmailHTTPPropKeyFromAddress, "no-reply@example.com", false),
			createProperty(common.EmailHTTPPropKeyFromName, "Example", false),
		},
	} {
		suite.Run(name, func() {
			suite.NoError(ValidateEmailHTTPProperties(properties))
		})
	}
}

func (suite *EmailHTTPClientTestSuite) TestValidatePropertiesRefuses() {
	const endpoint = "https://notify.example.com/email"
	bearer := suite.authProperties(outboundauth.Config{
		Type: outboundauth.TypeBearer, Properties: map[string]string{outboundauth.FieldBearerToken: "token"},
	})
	apiKey := suite.authProperties(outboundauth.Config{
		Type: outboundauth.TypeAPIKey, Properties: map[string]string{"X-Custom-Key": "secret"},
	})

	for name, test := range map[string]struct {
		properties []cmodels.Property
		message    string
	}{
		"missing url": {nil, "required property missing"},
		"remote http": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, "http://notify.example.com/email", false)},
			"must use https",
		},
		"remote http with a credential": {
			append([]cmodels.Property{
				createProperty(common.CustomPropKeyURL, "http://notify.example.com/email", false)}, bearer...),
			"must use https",
		},
		"userinfo": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, "https://user:pass@notify.example.com", false)},
			"without user information",
		},
		"fragment": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint+"#part", false)},
			"fragment",
		},
		"relative url": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, "/email", false)},
			"absolute",
		},
		"malformed header": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, "X-Tenant: acme", false)},
			"list of name and value pairs",
		},
		"header value with a control character": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"X-Tenant","value":"a\u0000b"}]`, false)},
			"control character",
		},
		"header name with a space": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"X Tenant","value":"acme"}]`, false)},
			"not valid",
		},
		"client-managed header": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"content-type","value":"text/plain"}]`,
					false)},
			"set by the HTTP client",
		},
		"authorization header": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"Authorization","value":"Bearer x"}]`, false)},
			"reserved",
		},
		"cookie header": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"Cookie","value":"session=x"}]`, false)},
			"reserved",
		},
		"api key header": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"x-api-key","value":"k"}]`, false)},
			"reserved",
		},
		"repeated header": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders,
					`[{"name":"X-Tenant","value":"a"},{"name":"x-tenant","value":"b"}]`, false)},
			"repeated",
		},
		"header repeats bearer": {
			append([]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"authorization","value":"Basic abc"}]`,
					false)}, bearer...),
			"reserved",
		},
		"header repeats api key": {
			append([]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"x-custom-key","value":"other"}]`,
					false)}, apiKey...),
			"also used for authentication",
		},
		"invalid from address": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyFromAddress, "Example <no-reply@example.com>", false)},
			"invalid from address",
		},
		"from name with a line break": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyFromAddress, "no-reply@example.com", false),
				createProperty(common.EmailHTTPPropKeyFromName, "Example\r\nBcc: x@example.org", false)},
			"line breaks",
		},
		"from name without address": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(common.EmailHTTPPropKeyFromName, "Example", false)},
			"requires a from address",
		},
		"unsupported authentication": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty(outboundauth.PropertyKeyType, "kerberos", false)},
			"",
		},
		"empty property name": {
			[]cmodels.Property{createProperty(common.CustomPropKeyURL, endpoint, false),
				createProperty("", "value", false)},
			"non-empty name",
		},
	} {
		suite.Run(name, func() {
			err := ValidateEmailHTTPProperties(test.properties)
			suite.Require().Error(err)
			suite.ErrorContains(err, test.message)
		})
	}
}

// A URL that does not parse is refused without repeating it, as its query may carry a key and the
// refusal is returned to the caller.
func (suite *EmailHTTPClientTestSuite) TestValidatePropertiesDoesNotRepeatTheURL() {
	rawURL := "https://notify.example.com/email/%zz?api_key=synthetic-secret"
	err := ValidateEmailHTTPProperties([]cmodels.Property{createProperty(common.CustomPropKeyURL, rawURL, false)})

	suite.Require().Error(err)
	suite.NotContains(err.Error(), "synthetic-secret")
}

func (suite *EmailHTTPClientTestSuite) TestNewClientRefusesInvalidProperties() {
	client, err := newEmailHTTPClient(context.Background(),
		suite.emailHTTPSender("https://user:pass@notify.example.com/email"), privateAllowed)

	suite.Error(err)
	suite.Nil(client)
}

func (suite *EmailHTTPClientTestSuite) TestSendJSON() {
	var received emailHTTPRequest
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		suite.Equal(http.MethodPost, r.Method)
		suite.Equal("application/json", r.Header.Get("Content-Type"))
		suite.Equal("acme", r.Header.Get("X-Tenant"))
		suite.Equal("Bearer token-1", r.Header.Get("Authorization"))
		suite.Equal("trace-1", r.Header.Get("X-Correlation-ID"))
		body, err := io.ReadAll(r.Body)
		suite.Require().NoError(err)
		suite.Require().NoError(json.Unmarshal(body, &received))
		suite.Require().NoError(json.Unmarshal(body, &rawBody))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	sender := suite.emailHTTPSender(server.URL,
		append([]cmodels.Property{
			createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"X-Tenant","value":"acme"}]`, false),
			createProperty(common.EmailHTTPPropKeyFromAddress, "no-reply@example.com", false),
			createProperty(common.EmailHTTPPropKeyFromName, "Example", false),
		}, suite.authProperties(outboundauth.Config{
			Type: outboundauth.TypeBearer, Properties: map[string]string{outboundauth.FieldBearerToken: "token-1"},
		})...)...)

	err := suite.newClient(sender).Send(sysContext.WithTraceID(context.Background(), "trace-1"), suite.email())

	suite.Require().NoError(err)
	suite.Equal(emailHTTPRequest{
		From:        &emailHTTPAddress{Address: "no-reply@example.com", Name: "Example"},
		To:          []emailHTTPAddress{{Address: "user@example.com"}},
		Subject:     "Reset your password",
		Body:        "<p>Hello</p>",
		ContentType: "text/html",
	}, received)
	suite.NotContains(rawBody, "cc")
	suite.NotContains(rawBody, "bcc")
	suite.JSONEq(`[{"address":"user@example.com"}]`, string(rawBody["to"]))
}

// A value that looks like JSON stays inside its field, so the subject or body can't add a recipient
// or another field.
func (suite *EmailHTTPClientTestSuite) TestSendKeepsInjectedJSONInsideItsField() {
	var received emailHTTPRequest
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		suite.Require().NoError(err)
		suite.Require().NoError(json.Unmarshal(body, &received))
		suite.Require().NoError(json.Unmarshal(body, &rawBody))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()
	injected := `", "to": ["x@example.org"], "bcc": ["y@example.org"], "x": "`
	email := suite.email()
	email.Subject = "Code" + injected
	email.Body = "<p>Code" + injected + "</p>"

	err := suite.newClient(suite.emailHTTPSender(server.URL)).Send(context.Background(), email)

	suite.Require().NoError(err)
	suite.Equal([]emailHTTPAddress{{Address: "user@example.com"}}, received.To)
	suite.Equal("Code"+injected, received.Subject)
	suite.Equal("<p>Code"+injected+"</p>", received.Body)
	suite.ElementsMatch([]string{"to", "subject", "body", "contentType"}, slices.Collect(maps.Keys(rawBody)))
}

func (suite *EmailHTTPClientTestSuite) TestSendKeepsStaticCorrelationID() {
	var received string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Get("X-Correlation-ID")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	sender := suite.emailHTTPSender(server.URL,
		createProperty(common.EmailHTTPPropKeyHeaders, `[{"name":"X-Correlation-ID","value":"static-1"}]`, false))

	err := suite.newClient(sender).Send(sysContext.WithTraceID(context.Background(), "trace-1"), suite.email())

	suite.Require().NoError(err)
	suite.Equal("static-1", received)
}

func (suite *EmailHTTPClientTestSuite) TestSendJSONWithoutSender() {
	var rawBody map[string]json.RawMessage
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		suite.Equal(http.MethodPost, r.Method)
		suite.Require().NoError(json.NewDecoder(r.Body).Decode(&rawBody))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	data := suite.email()
	data.IsHTML = false
	err := suite.newClient(suite.emailHTTPSender(server.URL)).Send(context.Background(), data)

	suite.Require().NoError(err)
	suite.NotContains(rawBody, "from")
	suite.JSONEq(`"text/plain"`, string(rawBody["contentType"]))
}

func (suite *EmailHTTPClientTestSuite) TestSendRefusesCopyRecipients() {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	for name, set := range map[string]func(*common.EmailData){
		"cc":  func(data *common.EmailData) { data.CC = []string{"cc@example.com"} },
		"bcc": func(data *common.EmailData) { data.BCC = []string{"bcc@example.com"} },
	} {
		suite.Run(name, func() {
			data := suite.email()
			set(&data)
			err := suite.newClient(suite.emailHTTPSender(server.URL)).Send(context.Background(), data)
			suite.Require().Error(err)
		})
	}
	suite.Zero(calls)
}

func (suite *EmailHTTPClientTestSuite) TestSendFailsOnNon2xxWithoutResponseBody() {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("otp 482913 rejected"))
	}))
	defer server.Close()

	err := suite.newClient(suite.emailHTTPSender(server.URL)).Send(context.Background(), suite.email())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "status: 500")
	suite.NotContains(err.Error(), "482913")
	suite.Equal(1, calls)
}

func (suite *EmailHTTPClientTestSuite) TestSendDoesNotFollowRedirect() {
	forwarded := false
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		forwarded = true
		w.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	// Without authentication too: the request carries one-time codes and links.
	err := suite.newClient(suite.emailHTTPSender(redirect.URL)).Send(context.Background(), suite.email())

	suite.ErrorContains(err, "status: 307")
	suite.False(forwarded)
}

// A redirect whose Location does not parse fails the send without repeating the Location, whose
// query may carry a token.
func (suite *EmailHTTPClientTestSuite) TestSendErrorOmitsAnInvalidRedirectLocation() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/email%zz?token=synthetic-secret")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()

	err := suite.newClient(suite.emailHTTPSender(server.URL)).Send(context.Background(), suite.email())

	suite.Require().ErrorIs(err, errInvalidRedirectLocation)
	suite.NotContains(err.Error(), "synthetic-secret")
}

func (suite *EmailHTTPClientTestSuite) TestSendRefusesPrivateAddress() {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, err := newEmailHTTPClient(context.Background(), suite.emailHTTPSender(server.URL),
		syshttp.Initialize(false))
	suite.Require().NoError(err)

	err = client.Send(context.Background(), suite.email())

	suite.Error(err)
	suite.False(called)
}

func (suite *EmailHTTPClientTestSuite) TestSendErrorOmitsQueryString() {
	client := suite.newClient(suite.emailHTTPSender("https://notify.example.com/email?key=secret-key"))
	httpClient := httpmock.NewHTTPClientInterfaceMock(suite.T())
	httpClient.EXPECT().Do(mock.Anything).Return(nil, &url.Error{
		Op: "Post", URL: "https://notify.example.com/email?key=secret-key", Err: errors.New("connection refused"),
	})
	client.(*emailHTTPClient).httpClient = httpClient

	err := client.Send(context.Background(), suite.email())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "connection refused")
	suite.NotContains(err.Error(), "secret-key")
}

// The request has no GetBody, so the transport cannot resend the POST on a reused connection even
// when a static header such as Idempotency-Key marks it as safe to repeat.
func (suite *EmailHTTPClientTestSuite) TestSendPostsARequestTheTransportCannotReplay() {
	headers, err := json.Marshal([]emailHTTPHeader{{Name: "Idempotency-Key", Value: "fixed"}})
	suite.Require().NoError(err)
	client := suite.newClient(suite.emailHTTPSender("https://notify.example.com/email",
		createProperty(common.EmailHTTPPropKeyHeaders, string(headers), false)))
	httpClient := httpmock.NewHTTPClientInterfaceMock(suite.T())
	httpClient.EXPECT().Do(mock.Anything).RunAndReturn(func(req *http.Request) (*http.Response, error) {
		suite.Nil(req.GetBody)
		suite.Equal("fixed", req.Header.Get("Idempotency-Key"))
		return &http.Response{StatusCode: http.StatusAccepted, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	client.(*emailHTTPClient).httpClient = httpClient

	suite.NoError(client.Send(context.Background(), suite.email()))
}

func (suite *EmailHTTPClientTestSuite) TestSendStopsWhenTheRequestIsCancelled() {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := suite.newClient(suite.emailHTTPSender(server.URL))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := client.Send(ctx, suite.email())

	suite.Require().Error(err)
	suite.ErrorIs(err, context.Canceled)
	suite.False(called, "A cancelled send must not reach the endpoint")
}

// A send in progress stops when the flow request that started it is cancelled, and the request to
// the endpoint is cancelled with it.
func (suite *EmailHTTPClientTestSuite) TestSendCancelsTheRequestInProgress() {
	received := make(chan struct{})
	endpointCancelled := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// The server notices a closed connection only once the request body is read.
		_, _ = io.Copy(io.Discard, r.Body)
		close(received)
		select {
		case <-r.Context().Done():
			close(endpointCancelled)
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	client := suite.newClient(suite.emailHTTPSender(server.URL))
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-received
		cancel()
	}()

	err := client.Send(ctx, suite.email())

	suite.Require().ErrorIs(err, context.Canceled)
	select {
	case <-endpointCancelled:
	case <-time.After(5 * time.Second):
		suite.Fail("The request to the endpoint was not cancelled")
	}
}

// An endpoint that does not answer within 5 seconds fails the send, so the client sends through an
// HTTP client with that timeout.
func (suite *EmailHTTPClientTestSuite) TestSendUsesAFiveSecondTimeout() {
	httpClient := httpmock.NewHTTPClientInterfaceMock(suite.T())
	httpClient.EXPECT().Do(mock.Anything).Return(
		&http.Response{StatusCode: http.StatusAccepted, Body: io.NopCloser(strings.NewReader(""))}, nil).Once()
	clients := httpmock.NewOutboundClientFactoryInterfaceMock(suite.T())
	clients.EXPECT().NewHTTPClientWithoutRedirects(5 * time.Second).Return(httpClient).Once()

	client, err := newEmailHTTPClient(context.Background(),
		suite.emailHTTPSender("https://notify.example.com/email"), clients)

	suite.Require().NoError(err)
	suite.NoError(client.Send(context.Background(), suite.email()))
}

// A property the provider does not carry, such as one left by an earlier release, is ignored.
func (suite *EmailHTTPClientTestSuite) TestNewClientIgnoresAnUnknownProperty() {
	client, err := newEmailHTTPClient(context.Background(), suite.emailHTTPSender("https://notify.example.com/email",
		createProperty("legacy_property", "value", false)), privateAllowed)

	suite.Require().NoError(err)
	suite.Equal("Test HTTP Email Provider", client.GetName())
}

// The URL is checked when the provider is saved, and the authentication checks it again on each
// request, so a credential is never sent over plain HTTP to a host that is not loopback.
func (suite *EmailHTTPClientTestSuite) TestSendRefusesToSendACredentialOverPlainHTTP() {
	client := suite.newClient(suite.emailHTTPSender("https://notify.example.com/email",
		suite.authProperties(outboundauth.Config{
			Type: outboundauth.TypeBearer, Properties: map[string]string{outboundauth.FieldBearerToken: "token"},
		})...))
	client.(*emailHTTPClient).config.url = "http://notify.example.com/email"
	client.(*emailHTTPClient).httpClient = httpmock.NewHTTPClientInterfaceMock(suite.T())

	err := client.Send(context.Background(), suite.email())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "HTTPS is required when authentication is configured")
}

func (suite *EmailHTTPClientTestSuite) TestSendRefusesInvalidEmail() {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	err := suite.newClient(suite.emailHTTPSender(server.URL)).Send(context.Background(), common.EmailData{
		Subject: "No recipients",
	})

	suite.Error(err)
	suite.False(called)
}

func (suite *EmailHTTPClientTestSuite) TestSendRefusesEmailWithoutSubjectOrBody() {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	client := suite.newClient(suite.emailHTTPSender(server.URL))

	withoutSubject := suite.email()
	withoutSubject.Subject = " "
	suite.Error(client.Send(context.Background(), withoutSubject))

	withoutBody := suite.email()
	withoutBody.Body = "\n"
	suite.Error(client.Send(context.Background(), withoutBody))

	suite.False(called)
}
