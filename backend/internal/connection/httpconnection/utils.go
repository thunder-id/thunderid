// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package httpconnection

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

// ResolveEndpoint prepares an outbound call to endpoint with the credential authProperties describe. headers are
// copied and the credential's authorization header is applied for endpoint's own URL. A timeoutMS of 0 means the
// default timeout. Every connection that calls out over HTTP prepares its call here, so a credential is presented
// the same way whichever kind of connection holds it.
func ResolveEndpoint(ctx context.Context, endpoint string, timeoutMS int, authProperties []cmodels.Property,
	headers http.Header) (*ResolvedHTTPConnection, error) {
	endpointURL, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse the endpoint URL: %w", err)
	}
	authConfig, err := outboundauth.FromProperties(authProperties)
	if err != nil {
		return nil, fmt.Errorf("read the authentication: %w", err)
	}
	authenticator, err := httpauth.New(authConfig)
	if err != nil {
		return nil, fmt.Errorf("present the authentication: %w", err)
	}
	resolvedHeaders := headers.Clone()
	if resolvedHeaders == nil {
		resolvedHeaders = make(http.Header)
	}
	if err := authenticator.Authenticate(ctx, &http.Request{URL: endpointURL, Header: resolvedHeaders}); err != nil {
		return nil, fmt.Errorf("apply the authentication: %w", err)
	}
	if timeoutMS == 0 {
		timeoutMS = defaultTimeoutMS
	}
	return &ResolvedHTTPConnection{
		URL:     endpoint,
		Timeout: time.Duration(timeoutMS) * time.Millisecond,
		Headers: resolvedHeaders,
	}, nil
}

// lowerCaseSet returns the given values as a set keyed in lower case.
func lowerCaseSet(values ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[strings.ToLower(value)] = struct{}{}
	}
	return set
}
