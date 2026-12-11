// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
)

// emailHTTPConnectionRequest is the create/update payload for an HTTP email provider: email sent as
// one JSON POST to an HTTP endpoint. It has the SMS gateway's URL and authentication, the HTTP
// connection's header list, and an optional sender; the method and the body format are fixed, so it
// has no field for either. An update replaces the provider, headers included.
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
	return emailHTTPToSenderDTOWithMasked(req, false)
}

// emailHTTPUpdateToSenderDTO converts an HTTP email provider update payload into an email sender,
// allowing a masked credential that the stored one replaces. As for the SMS gateway, an update
// without an authentication object keeps the stored method and credential while the URL is unchanged.
func emailHTTPUpdateToSenderDTO(req emailHTTPConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return emailHTTPToSenderDTOWithMasked(req, true)
}

// emailHTTPToSenderDTOWithMasked converts an HTTP email provider payload into sender properties.
func emailHTTPToSenderDTOWithMasked(
	req emailHTTPConnectionRequest, allowMasked bool,
) (*ncommon.NotificationSenderDTO, error) {
	// On update the authentication is checked once merged with the stored credential, as for the
	// HTTP connection, so a secret left out or sent masked keeps the stored one.
	authentication := req.Authentication
	if allowMasked {
		authentication = nil
	}
	props, err := gatewayProperties(req.URL, "", nil, authentication, "", allowMasked)
	if err != nil {
		return nil, err
	}
	if allowMasked && req.Authentication != nil {
		authProps, err := outboundauth.ToProperties(req.Authentication.Config())
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidGatewayAuthentication, err)
		}
		props = append(props, authProps...)
	}
	// The sender's validation checks each header; a header that repeats one the authentication sets
	// is refused here, with the error the SMS gateway gives.
	if req.Authentication != nil {
		authNames := gatewayAuthenticationHeaderNames(req.Authentication.Config())
		for _, header := range req.Headers {
			if authNames[strings.ToLower(strings.TrimSpace(header.Name))] {
				return nil, fmt.Errorf("%w: HTTP header %q is also used for authentication",
					errInvalidGatewayAuthentication, header.Name)
			}
		}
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
	if props, err = appendProperty(props, ncommon.SMTPPropKeyFromAddress, req.FromAddress, false); err != nil {
		return nil, err
	}
	if props, err = appendProperty(props, ncommon.SMTPPropKeyFromName, req.FromName, false); err != nil {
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
		FromAddress: values[ncommon.SMTPPropKeyFromAddress], FromName: values[ncommon.SMTPPropKeyFromName],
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
