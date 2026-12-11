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

// isEmailHTTPSender reports whether a notification sender is an HTTP email provider: an email sender
// with the custom provider.
func isEmailHTTPSender(dto ncommon.NotificationSenderDTO) bool {
	return dto.Type == ncommon.NotificationSenderTypeEmail && dto.Provider == ncommon.NotificationProviderTypeCustom
}

// emailHTTPToSenderDTO converts an HTTP email provider create payload into an email sender.
func emailHTTPToSenderDTO(req emailHTTPConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return emailHTTPRequestToSenderDTO(req, false)
}

// emailHTTPUpdateToSenderDTO converts an HTTP email provider update payload into an email sender,
// whose authentication mergeEmailHTTPProperties resolves against the stored one.
func emailHTTPUpdateToSenderDTO(req emailHTTPConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return emailHTTPRequestToSenderDTO(req, true)
}

// emailHTTPRequestToSenderDTO converts an HTTP email provider payload into sender properties. The
// notification service validates the properties, as for the SMTP provider; the URL scheme, the
// headers and how they meet the authentication are checked there.
func emailHTTPRequestToSenderDTO(
	req emailHTTPConnectionRequest, isUpdate bool,
) (*ncommon.NotificationSenderDTO, error) {
	// The client ignores spaces around the URL, so they are dropped before it is stored or compared
	// with the stored URL.
	req.URL = strings.TrimSpace(req.URL)
	var props []cmodels.Property
	var err error
	if props, err = appendProperty(props, ncommon.CustomPropKeyURL, req.URL, false); err != nil {
		return nil, err
	}
	if req.Authentication != nil {
		config := req.Authentication.Config()
		if isUpdate {
			// API-key header names are normalized before they become properties, so a header
			// such as "type" cannot collide with the stored authentication type. Masked values
			// stay for mergeEmailHTTPProperties to replace, and it checks the other methods.
			if config.Type == outboundauth.TypeAPIKey {
				config, err = httpauth.CanonicalizeForUpdate(config)
			}
		} else {
			config, err = httpauth.Canonicalize(config)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidEmailHTTPAuthentication, err)
		}
		authProps, err := outboundauth.ToProperties(config)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidEmailHTTPAuthentication, err)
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

// emailHTTPExportModel builds the unified export model from an HTTP email provider sender.
func emailHTTPExportModel(dto ncommon.NotificationSenderDTO) (connectionExportModel, error) {
	values, err := rawPropertyValues(dto.Properties)
	if err != nil {
		return connectionExportModel{}, err
	}
	headers, err := emailHTTPHeaders(dto.Properties)
	if err != nil {
		return connectionExportModel{}, err
	}
	auth := outboundauth.AuthenticationFromValues(values)
	return connectionExportModel{
		ID: dto.ID, Type: emailHTTPVendorName, Name: dto.Name, Description: dto.Description, OUID: dto.OUID,
		URL: values[ncommon.CustomPropKeyURL], Headers: headers, Authentication: &auth,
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

// mergeEmailHTTPProperties resolves an HTTP email provider update against the stored properties. A
// credential left out or sent masked keeps the stored value, and the stored credential is kept only
// while the URL is unchanged. The update's headers replace the stored ones, and the notification
// service then validates the merged properties as on create.
func mergeEmailHTTPProperties(incoming, existing []cmodels.Property) ([]cmodels.Property, error) {
	incomingValues, err := propertyValues(incoming)
	if err != nil {
		return nil, err
	}
	existingValues, err := propertyValues(existing)
	if err != nil {
		return nil, err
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
			return nil, err
		}
		request = &outboundauth.Authentication{Type: string(config.Type), Properties: config.Properties}
	}
	authProps, err := outboundauth.UpdateProperties(request, storedAuth,
		[]string{existingValues[ncommon.CustomPropKeyURL]}, []string{incomingValues[ncommon.CustomPropKeyURL]},
		httpauth.SupportedTypes(),
		httpauth.CanonicalizeForUpdate, httpauth.Canonicalize)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalidEmailHTTPAuthentication, err)
	}
	merged := make([]cmodels.Property, 0, len(incoming)+len(authProps))
	for _, property := range incoming {
		if !outboundauth.OwnsPropertyKey(property.GetName()) {
			merged = append(merged, property)
		}
	}
	return append(merged, authProps...), nil
}
