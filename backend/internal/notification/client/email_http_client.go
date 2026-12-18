// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpguts"

	"github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

const (
	// Values of the contentType field of the request, naming the format of the rendered body.
	emailBodyContentTypeHTML = "text/html"
	emailBodyContentTypeText = "text/plain"

	// maxDrainedResponseBytes bounds how much of the unread response body is drained before it is
	// closed, so the connection can be reused without reading an unbounded body.
	maxDrainedResponseBytes = 64 << 10

	// invalidLocationErrorPrefix starts the error net/http returns for a redirect whose Location
	// header does not parse, before the redirect policy runs.
	invalidLocationErrorPrefix = "failed to parse Location header"
)

// errInvalidRedirectLocation replaces net/http's error for a redirect whose Location header does not
// parse. That error repeats the header, whose query may carry a token, and the send fails either way,
// as redirects are refused.
var errInvalidRedirectLocation = errors.New("redirect refused: the Location header is not a valid URL")

// emailHTTPConfig holds the resolved configuration of an HTTP email provider.
type emailHTTPConfig struct {
	url         string
	httpHeaders map[string]string
	fromAddress string
	fromName    string
	auth        outboundauth.Config
}

// emailHTTPClient implements EmailClientInterface by sending each email as one request to an
// HTTP endpoint.
type emailHTTPClient struct {
	name          string
	config        emailHTTPConfig
	authenticator httpauth.Authenticator
	httpClient    syshttp.HTTPClientInterface
	logger        *log.Logger
}

// newEmailHTTPClient creates a new instance of emailHTTPClient. Every request is a POST with a JSON body.
func newEmailHTTPClient(ctx context.Context, sender common.NotificationSenderDTO,
	clients syshttp.OutboundClientFactoryInterface) (EmailClientInterface, error) {
	logger := log.GetLogger().With(log.String(log.LoggerKeyComponentName, "EmailHTTPClient"))

	config, err := parseEmailHTTPConfig(sender.Properties)
	if err != nil {
		return nil, err
	}
	for _, property := range sender.Properties {
		if !isKnownEmailHTTPProperty(property.GetName()) {
			logger.Warn(ctx, "Unknown property for HTTP email provider client",
				log.String("property", property.GetName()))
		}
	}
	authenticator, err := httpauth.New(config.auth)
	if err != nil {
		return nil, fmt.Errorf("failed to configure authentication: %w", err)
	}

	return &emailHTTPClient{
		name:          sender.Name,
		config:        config,
		authenticator: authenticator,
		// The request carries one-time codes and links, so a redirect is never followed, whether
		// or not the provider authenticates.
		httpClient: clients.NewHTTPClientWithoutRedirects(httpClientTimeout),
		logger:     logger,
	}, nil
}

// GetName returns the name of the sender backing this client.
func (c *emailHTTPClient) GetName() string {
	return c.name
}

// Send sends the rendered email to the endpoint in one request. Any 2xx response accepts it; the
// response body is discarded without being parsed, as it may echo the request.
func (c *emailHTTPClient) Send(ctx context.Context, emailData common.EmailData) error {
	if err := emailData.Validate(); err != nil {
		return err
	}
	// The provider sends the rendered email, so an email without one fails here rather than
	// reaching the endpoint empty and being reported as sent.
	if emailData.Subject == "" || strings.TrimSpace(emailData.Body) == "" {
		return errors.New("email must have a subject and a body")
	}
	// The envelope has no copy recipients, so an email that has them fails here rather than being
	// delivered to only some of its recipients.
	if len(emailData.CC) > 0 || len(emailData.BCC) > 0 {
		return errors.New("HTTP email provider cannot send to cc or bcc recipients")
	}

	contentType, body, err := c.buildRequestBody(emailData)
	if err != nil {
		return err
	}

	c.logger.Debug(ctx, "Sending email via HTTP email provider", log.Int("recipients", len(emailData.To)))

	resp, err := c.post(ctx, contentType, body)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := c.closeResponseBody(resp.Body); closeErr != nil {
			c.logger.Error(ctx, "Failed to close response body", log.Error(closeErr))
		}
	}()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("HTTP email provider send failed, status: %d", resp.StatusCode)
	}

	c.logger.Debug(ctx, "Email sent successfully", log.Int("statusCode", resp.StatusCode))
	return nil
}

// post sends one POST to the endpoint with the authentication and the static headers. The static
// headers are set after the authentication, and X-Correlation-ID carries the request's trace ID
// unless a static header sets it, as the HTTP request step does. The caller closes the body.
func (c *emailHTTPClient) post(ctx context.Context, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.url, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}
	// Without GetBody the transport cannot resend the POST on a reused connection, even when a
	// static header such as Idempotency-Key would let it, so each email is posted once.
	req.GetBody = nil
	req.Header.Set(serverconst.ContentTypeHeaderName, contentType)
	if err := c.authenticator.Authenticate(ctx, req); err != nil {
		return nil, err
	}
	for name, value := range c.config.httpHeaders {
		req.Header.Set(name, value)
	}
	if req.Header.Get(serverconst.CorrelationIDHeaderName) == "" {
		req.Header.Set(serverconst.CorrelationIDHeaderName, sysContext.GetTraceID(ctx))
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		// A url.Error repeats the full URL, whose query string may carry a key, so only its
		// operation and cause are kept.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			cause := urlErr.Err
			if strings.HasPrefix(cause.Error(), invalidLocationErrorPrefix) {
				cause = errInvalidRedirectLocation
			}
			return nil, fmt.Errorf("failed to send HTTP request: %s: %w", urlErr.Op, cause)
		}
		return nil, fmt.Errorf("failed to send HTTP request: %w", err)
	}
	return resp, nil
}

// closeResponseBody drains and closes a response body, so the connection can be reused.
func (c *emailHTTPClient) closeResponseBody(body io.ReadCloser) error {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainedResponseBytes))
	return body.Close()
}

// buildRequestBody encodes the rendered email as the JSON envelope. The JSON encoder writes every
// value, so nothing in the subject or body can add, remove or change a field.
func (c *emailHTTPClient) buildRequestBody(emailData common.EmailData) (string, io.Reader, error) {
	bodyContentType := emailBodyContentTypeText
	if emailData.IsHTML {
		bodyContentType = emailBodyContentTypeHTML
	}

	request := emailHTTPRequest{
		To:          c.recipientAddresses(emailData.To),
		Subject:     emailData.Subject,
		Body:        emailData.Body,
		ContentType: bodyContentType,
	}
	if c.config.fromAddress != "" {
		request.From = &emailHTTPAddress{Address: c.config.fromAddress, Name: c.config.fromName}
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return "", nil, fmt.Errorf("failed to build the JSON payload: %w", err)
	}
	return serverconst.ContentTypeJSON, bytes.NewReader(payload), nil
}

// recipientAddresses returns the recipients as address objects, or an empty list for none, so that
// JSON carries [] rather than null.
func (c *emailHTTPClient) recipientAddresses(addresses []string) []emailHTTPAddress {
	recipients := make([]emailHTTPAddress, 0, len(addresses))
	for _, address := range addresses {
		recipients = append(recipients, emailHTTPAddress{Address: address})
	}
	return recipients
}

// ValidateEmailHTTPProperties rejects HTTP email provider properties that cannot produce a working
// client. The sender API runs it when a provider is written, and the client runs the same checks
// when it is built.
func ValidateEmailHTTPProperties(properties []cmodels.Property) error {
	_, err := parseEmailHTTPConfig(properties)
	return err
}

// parseEmailHTTPConfig reads the HTTP email provider configuration out of the sender properties and
// validates it, so a provider that cannot deliver is refused when it is configured.
func parseEmailHTTPConfig(properties []cmodels.Property) (emailHTTPConfig, error) {
	values := make(map[string]string, len(properties))
	for _, prop := range properties {
		if prop.GetName() == "" {
			return emailHTTPConfig{}, errors.New("properties must have non-empty name")
		}
		value, err := prop.GetValue()
		if err != nil {
			return emailHTTPConfig{}, fmt.Errorf("failed to read property %s", prop.GetName())
		}
		values[prop.GetName()] = value
	}

	endpoint, err := parseEmailHTTPURL(values[common.CustomPropKeyURL])
	if err != nil {
		return emailHTTPConfig{}, err
	}

	headers, err := parseEmailHTTPHeaders(values[common.EmailHTTPPropKeyHeaders])
	if err != nil {
		return emailHTTPConfig{}, err
	}

	fromAddress := strings.TrimSpace(values[common.EmailHTTPPropKeyFromAddress])
	if fromAddress != "" && !common.IsValidEmailAddress(fromAddress) {
		return emailHTTPConfig{}, fmt.Errorf("invalid from address: %s", fromAddress)
	}
	// The display name is checked before trimming, so a trailing line break cannot be trimmed away
	// and the name reaches a receiving system that may place it in a header.
	if !common.IsValidHeaderText(values[common.EmailHTTPPropKeyFromName]) {
		return emailHTTPConfig{}, errors.New("from name must not contain line breaks")
	}
	fromName := strings.TrimSpace(values[common.EmailHTTPPropKeyFromName])
	if fromName != "" && fromAddress == "" {
		return emailHTTPConfig{}, errors.New("from name requires a from address")
	}

	// Canonicalize validates the method and its fields, and normalizes API key header names.
	authConfig, err := httpauth.Canonicalize(outboundauth.FromValues(values))
	if err != nil {
		return emailHTTPConfig{}, err
	}
	authHeaders := httpauth.AuthenticationHeaderNames(authConfig)
	for name := range headers {
		if authHeaders[strings.ToLower(name)] {
			return emailHTTPConfig{}, fmt.Errorf("HTTP header %q is also used for authentication", name)
		}
	}

	return emailHTTPConfig{
		url:         endpoint.String(),
		httpHeaders: headers,
		fromAddress: fromAddress,
		fromName:    fromName,
		auth:        authConfig,
	}, nil
}

// parseEmailHTTPURL checks the endpoint URL. The request carries one-time codes and links, so it
// must use HTTPS whether or not the provider authenticates; plain HTTP is accepted only to a
// loopback host, for local testing.
func parseEmailHTTPURL(rawURL string) (*url.URL, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return nil, errors.New("required property missing for the provider: " + common.CustomPropKeyURL)
	}
	endpoint, ok := httpauth.ParseEndpointURL(rawURL)
	if !ok {
		return nil, errors.New("url must be an absolute http or https URL without user information")
	}
	if endpoint.Scheme != "https" && !httpauth.IsLoopbackHost(endpoint.Hostname()) {
		return nil, errors.New("url must use https, except to a loopback host")
	}
	if endpoint.Fragment != "" || strings.Contains(rawURL, "#") {
		return nil, errors.New("url must not have a fragment")
	}
	return endpoint, nil
}

// emailHTTPHeader is one static header as it is stored: an entry of a JSON array.
type emailHTTPHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// parseEmailHTTPHeaders reads static headers stored as a JSON array of {"name", "value"} objects,
// and refuses a malformed or repeated header, a value that could end the header, a header that
// commonly carries credentials, which belongs in the authentication, and a header the HTTP client
// manages.
func parseEmailHTTPHeaders(value string) (map[string]string, error) {
	headers := make(map[string]string)
	if strings.TrimSpace(value) == "" {
		return headers, nil
	}
	var entries []emailHTTPHeader
	decoder := json.NewDecoder(strings.NewReader(value))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&entries); err != nil {
		return nil, errors.New("http headers must be a list of name and value pairs")
	}
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		name := strings.TrimSpace(entry.Name)
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, fmt.Errorf("HTTP header name %q is not valid", entry.Name)
		}
		if !httpguts.ValidHeaderFieldValue(entry.Value) {
			return nil, fmt.Errorf("HTTP header %q has a value with a control character", name)
		}
		if httpauth.IsCredentialHeaderName(name) {
			return nil, fmt.Errorf("HTTP header %q is reserved and cannot be set; credentials belong under "+
				"authentication", name)
		}
		if syshttp.IsClientManagedHeaderName(name) {
			return nil, fmt.Errorf("HTTP header %q is set by the HTTP client and cannot be set", name)
		}
		lowerName := strings.ToLower(name)
		if seen[lowerName] {
			return nil, fmt.Errorf("HTTP header %q is repeated", name)
		}
		seen[lowerName] = true
		headers[name] = strings.TrimSpace(entry.Value)
	}
	return headers, nil
}

// isKnownEmailHTTPProperty reports whether name is a property an HTTP email provider carries.
func isKnownEmailHTTPProperty(name string) bool {
	switch name {
	case common.CustomPropKeyURL, common.EmailHTTPPropKeyHeaders, common.EmailHTTPPropKeyFromAddress,
		common.EmailHTTPPropKeyFromName, common.SenderPropertySupportedChannels:
		return true
	}
	return outboundauth.OwnsPropertyKey(name)
}
