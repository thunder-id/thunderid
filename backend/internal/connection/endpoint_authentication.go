// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

// The rules here apply to every notification sender that calls an HTTP endpoint with an outbound
// authentication: the endpoint URL is stored under ncommon.CustomPropKeyURL and the authentication
// under the outboundauth property keys.

// checkEndpointCredentialTransport refuses a credential that would travel over plain HTTP to a host
// that is not loopback.
func checkEndpointCredentialTransport(rawURL string, config outboundauth.Config) error {
	if !config.Enabled() {
		return nil
	}
	parsedURL, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: %w", errInvalidEndpointAuthentication, err)
	}
	if err := httpauth.ValidateCredentialTransport(&http.Request{URL: parsedURL}); err != nil {
		return fmt.Errorf("%w: %w", errInvalidEndpointAuthentication, err)
	}
	return nil
}

// refuseAuthenticationHeaders refuses a static header that repeats a header the authentication sets.
func refuseAuthenticationHeaders(headerNames []string, config outboundauth.Config) error {
	authNames := httpauth.AuthenticationHeaderNames(config)
	for _, name := range headerNames {
		if authNames[strings.ToLower(strings.TrimSpace(name))] {
			return fmt.Errorf("%w: HTTP header %q is also used for authentication",
				errInvalidEndpointAuthentication, strings.TrimSpace(name))
		}
	}
	return nil
}

// mergeEndpointAuthentication resolves an update's authentication against the stored one with the
// outbound authentication rules: a credential left out or sent masked keeps the stored value, and the
// stored credential is kept only while the endpoint URL is unchanged. It returns the update's
// properties with the merged authentication in place of the update's, and the merged authentication.
func mergeEndpointAuthentication(
	incoming, existing []cmodels.Property,
) ([]cmodels.Property, outboundauth.Config, error) {
	incomingValues, err := propertyValues(incoming)
	if err != nil {
		return nil, outboundauth.Config{}, err
	}
	existingValues, err := propertyValues(existing)
	if err != nil {
		return nil, outboundauth.Config{}, err
	}
	storedAuth := make([]cmodels.Property, 0)
	for _, property := range existing {
		if outboundauth.OwnsPropertyKey(property.GetName()) {
			storedAuth = append(storedAuth, property)
		}
	}
	var request *outboundauth.Authentication
	if _, present := incomingValues[outboundauth.PropertyKeyType]; present {
		config, err := outboundauth.FromProperties(incoming)
		if err != nil {
			return nil, outboundauth.Config{}, err
		}
		request = &outboundauth.Authentication{Type: string(config.Type), Properties: config.Properties}
	}
	authProps, err := outboundauth.UpdateProperties(request, storedAuth,
		[]string{existingValues[ncommon.CustomPropKeyURL]}, []string{incomingValues[ncommon.CustomPropKeyURL]},
		httpauth.SupportedTypes(),
		httpauth.CanonicalizeForUpdate, httpauth.Canonicalize)
	if err != nil {
		return nil, outboundauth.Config{}, fmt.Errorf("%w: %w", errInvalidEndpointAuthentication, err)
	}
	merged, err := outboundauth.FromProperties(authProps)
	if err != nil {
		return nil, outboundauth.Config{}, err
	}
	if err := checkEndpointCredentialTransport(incomingValues[ncommon.CustomPropKeyURL], merged); err != nil {
		return nil, outboundauth.Config{}, err
	}
	result := make([]cmodels.Property, 0, len(incoming)+len(authProps))
	for _, property := range incoming {
		if !outboundauth.OwnsPropertyKey(property.GetName()) {
			result = append(result, property)
		}
	}
	return append(result, authProps...), merged, nil
}
