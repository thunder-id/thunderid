// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/thunder-id/thunderid/internal/system/cmodels"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	sysContext "github.com/thunder-id/thunderid/internal/system/context"
	syshttp "github.com/thunder-id/thunderid/internal/system/http"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

// maxDrainedResponseBytes bounds how much of an unread response body is drained before it is
// closed, so the connection can be reused without reading an unbounded body.
const maxDrainedResponseBytes = 64 << 10

// gatewayRequester sends requests to an HTTP gateway: the configured endpoint and method, the
// outbound authentication and the static headers. The SMS gateway and the HTTP email provider clients
// share it, so both send the same way and differ only in the body they build.
type gatewayRequester struct {
	url           string
	httpMethod    string
	httpHeaders   map[string]string
	authenticator httpauth.Authenticator
	httpClient    syshttp.HTTPClientInterface
	// sendCorrelationID sets X-Correlation-ID to the request's trace ID unless a static header
	// sets it, as the HTTP request step does. The HTTP email provider sets it; the SMS gateway doesn't.
	sendCorrelationID bool
}

// send makes one request with the given content type and body. The caller owns the response and
// closes its body.
func (g *gatewayRequester) send(ctx context.Context, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, g.httpMethod, g.url, body)
	if err != nil {
		return nil, fmt.Errorf("failed to create HTTP request: %w", err)
	}
	req.Header.Set(serverconst.ContentTypeHeaderName, contentType)

	if g.authenticator != nil {
		if err := g.authenticator.Authenticate(ctx, req); err != nil {
			return nil, err
		}
	}
	for name, value := range g.httpHeaders {
		req.Header.Set(name, value)
	}
	if g.sendCorrelationID && req.Header.Get(serverconst.CorrelationIDHeaderName) == "" {
		req.Header.Set(serverconst.CorrelationIDHeaderName, sysContext.GetTraceID(ctx))
	}

	resp, err := g.httpClient.Do(req)
	if err != nil {
		// A url.Error repeats the full URL, whose query string may carry a key, so only its
		// operation and cause are kept.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return nil, fmt.Errorf("failed to send HTTP request: %s: %w", urlErr.Op, urlErr.Err)
		}
		return nil, fmt.Errorf("failed to send HTTP request: %w", err)
	}
	return resp, nil
}

// newGatewayAuthenticator builds the authenticator for a gateway's outbound authentication, and
// refuses a static header that repeats a header the authentication sets.
func newGatewayAuthenticator(properties []cmodels.Property,
	headers map[string]string) (httpauth.Authenticator, outboundauth.Config, error) {
	config, err := outboundauth.FromProperties(properties)
	if err != nil {
		return nil, outboundauth.Config{}, err
	}
	authenticator, err := httpauth.New(config)
	if err != nil {
		return nil, outboundauth.Config{}, fmt.Errorf("failed to configure authentication: %w", err)
	}
	if err := checkGatewayHeaderConflicts(headers, config); err != nil {
		return nil, outboundauth.Config{}, err
	}
	return authenticator, config, nil
}

// checkGatewayHeaderConflicts refuses a static header that repeats a header the authentication sets.
func checkGatewayHeaderConflicts(headers map[string]string, config outboundauth.Config) error {
	authHeaders := gatewayAuthenticationHeaderNames(config)
	for name := range headers {
		if authHeaders[strings.ToLower(name)] {
			return fmt.Errorf("HTTP header %q is also used for authentication", name)
		}
	}
	return nil
}

// gatewayAuthenticationHeaderNames returns the lower-cased names of the headers the authentication
// sets on a request.
func gatewayAuthenticationHeaderNames(config outboundauth.Config) map[string]bool {
	switch config.Type {
	case outboundauth.TypeBearer, outboundauth.TypeBasic:
		return map[string]bool{strings.ToLower(serverconst.AuthorizationHeaderName): true}
	case outboundauth.TypeAPIKey:
		names := make(map[string]bool, len(config.Properties))
		for name := range config.Properties {
			names[strings.ToLower(name)] = true
		}
		return names
	default:
		return nil
	}
}

// closeResponseBody drains and closes a response body, so the connection can be reused.
func closeResponseBody(body io.ReadCloser) error {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, maxDrainedResponseBytes))
	return body.Close()
}
