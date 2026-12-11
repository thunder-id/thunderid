// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"encoding/json"
	"fmt"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

// emailHTTPConnectionRequest is the create/update payload for an HTTP email provider: email sent as
// one JSON POST to an HTTP endpoint, with an outbound authentication, static headers and an optional
// sender. The method and the body format are fixed. An update replaces the provider, headers included.
type emailHTTPConnectionRequest struct {
	Name           string                       `json:"name"`
	Description    string                       `json:"description,omitempty"`
	OUID           string                       `json:"ouId,omitempty"`
	URL            string                       `json:"url"`
	Headers        []httpconnection.Header      `json:"headers,omitempty"`
	Authentication *outboundauth.Authentication `json:"authentication,omitempty"`
	FromAddress    string                       `json:"fromAddress,omitempty"`
	FromName       string                       `json:"fromName,omitempty"`
}

// emailHTTPConnectionResponse is the detail payload for an HTTP email provider (secrets masked).
type emailHTTPConnectionResponse struct {
	ID             string                      `json:"id"`
	Name           string                      `json:"name"`
	Description    string                      `json:"description,omitempty"`
	OUID           string                      `json:"ouId"`
	Type           string                      `json:"type"`
	URL            string                      `json:"url,omitempty"`
	Headers        []httpconnection.Header     `json:"headers,omitempty"`
	Authentication outboundauth.Authentication `json:"authentication"`
	FromAddress    string                      `json:"fromAddress,omitempty"`
	FromName       string                      `json:"fromName,omitempty"`

	connectionOwnership
}

// emailHTTPToSenderDTO converts an HTTP email provider create payload into an email sender.
func emailHTTPToSenderDTO(req emailHTTPConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return emailHTTPRequestToSenderDTO(req, false)
}

// emailHTTPUpdateToSenderDTO converts an HTTP email provider update payload into an email sender,
// whose authentication mergeEmailHTTPProperties checks once merged with the stored one.
func emailHTTPUpdateToSenderDTO(req emailHTTPConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return emailHTTPRequestToSenderDTO(req, true)
}

// emailHTTPRequestToSenderDTO converts an HTTP email provider payload into sender properties. A
// create's authentication is checked here; an update's is checked by mergeEmailHTTPProperties.
func emailHTTPRequestToSenderDTO(
	req emailHTTPConnectionRequest, isUpdate bool,
) (*ncommon.NotificationSenderDTO, error) {
	var props []cmodels.Property
	var err error
	if props, err = appendProperty(props, ncommon.CustomPropKeyURL, req.URL, false); err != nil {
		return nil, err
	}
	if req.Authentication != nil {
		config := req.Authentication.Config()
		if !isUpdate {
			if config, err = httpauth.Canonicalize(config); err != nil {
				return nil, fmt.Errorf("%w: %w", errInvalidEndpointAuthentication, err)
			}
			if err := checkEmailHTTPAuthentication(req.URL, req.Headers, config); err != nil {
				return nil, err
			}
		}
		authProps, err := outboundauth.ToProperties(config)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidEndpointAuthentication, err)
		}
		props = append(props, authProps...)
	}
	if len(req.Headers) > 0 {
		encoded, err := json.Marshal(req.Headers)
		if err != nil {
			return nil, err
		}
		if props, err = appendProperty(props, ncommon.EmailHTTPPropKeyHeaders, string(encoded), false); err != nil {
			return nil, err
		}
	}
	// Optional: appendProperty skips a blank value, so clearing the sender on update drops it.
	if props, err = appendProperty(props, ncommon.EmailHTTPPropKeyFromAddress, req.FromAddress, false); err != nil {
		return nil, err
	}
	if props, err = appendProperty(props, ncommon.EmailHTTPPropKeyFromName, req.FromName, false); err != nil {
		return nil, err
	}
	return &ncommon.NotificationSenderDTO{
		Name: req.Name, Description: req.Description, OUID: req.OUID, Type: ncommon.NotificationSenderTypeEmail,
		Provider: ncommon.NotificationProviderTypeCustom, Properties: props,
	}, nil
}

// emailHTTPFromSenderDTO converts a stored HTTP email provider sender into its detail payload.
func emailHTTPFromSenderDTO(dto ncommon.NotificationSenderDTO) (emailHTTPConnectionResponse, error) {
	values, err := propertyValues(dto.Properties)
	if err != nil {
		return emailHTTPConnectionResponse{}, err
	}
	auth, err := outboundauth.AuthenticationFromProperties(dto.Properties)
	if err != nil {
		return emailHTTPConnectionResponse{}, err
	}
	headers, err := emailHTTPHeaders(dto.Properties)
	if err != nil {
		return emailHTTPConnectionResponse{}, err
	}
	return emailHTTPConnectionResponse{
		ID: dto.ID, Name: dto.Name, Description: dto.Description, OUID: dto.OUID, Type: emailHTTPVendorName,
		URL: values[ncommon.CustomPropKeyURL], Headers: headers, Authentication: auth,
		FromAddress: values[ncommon.EmailHTTPPropKeyFromAddress], FromName: values[ncommon.EmailHTTPPropKeyFromName],
	}, nil
}

// emailHTTPHeaders returns the stored static headers of an HTTP email provider, or none.
func emailHTTPHeaders(props []cmodels.Property) ([]httpconnection.Header, error) {
	for _, prop := range props {
		if prop.GetName() != ncommon.EmailHTTPPropKeyHeaders {
			continue
		}
		value, err := prop.GetValue()
		if err != nil || value == "" {
			return nil, err
		}
		var headers []httpconnection.Header
		if err := json.Unmarshal([]byte(value), &headers); err != nil {
			return nil, err
		}
		return headers, nil
	}
	return nil, nil
}

// mergeEmailHTTPProperties resolves an HTTP email provider update against the stored properties: the
// authentication as mergeEndpointAuthentication does, then checked as on create. The update's headers
// replace the stored ones.
func mergeEmailHTTPProperties(incoming, existing []cmodels.Property) ([]cmodels.Property, error) {
	merged, config, err := mergeEndpointAuthentication(incoming, existing)
	if err != nil {
		return nil, err
	}
	values, err := propertyValues(merged)
	if err != nil {
		return nil, err
	}
	headers, err := emailHTTPHeaders(merged)
	if err != nil {
		return nil, err
	}
	if err := checkEmailHTTPAuthentication(values[ncommon.CustomPropKeyURL], headers, config); err != nil {
		return nil, err
	}
	return merged, nil
}

// checkEmailHTTPAuthentication refuses a credential that would travel over plain HTTP to a host that
// is not loopback, and a static header that repeats one the authentication sets.
func checkEmailHTTPAuthentication(rawURL string, headers []httpconnection.Header, config outboundauth.Config) error {
	if err := checkEndpointCredentialTransport(rawURL, config); err != nil {
		return err
	}
	names := make([]string, 0, len(headers))
	for _, header := range headers {
		names = append(names, header.Name)
	}
	return refuseAuthenticationHeaders(names, config)
}
