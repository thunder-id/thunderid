// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection //nolint:dupl // SMS gateway follows other sender connection shapes

import (
	"fmt"
	"strings"

	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
)

// smsGatewayConnectionRequest is the create/update payload for a custom HTTP SMS gateway.
type smsGatewayConnectionRequest struct {
	Name           string                       `json:"name"`
	Description    string                       `json:"description,omitempty"`
	OUID           string                       `json:"ouId,omitempty"`
	URL            string                       `json:"url"`
	HTTPMethod     string                       `json:"httpMethod,omitempty"`
	HTTPHeaders    *string                      `json:"httpHeaders,omitempty"`
	Authentication *outboundauth.Authentication `json:"authentication,omitempty"`
	ContentType    string                       `json:"contentType,omitempty"`
}

// smsGatewayConnectionResponse is the detail payload for a custom HTTP SMS gateway.
type smsGatewayConnectionResponse struct {
	ID             string                      `json:"id"`
	Name           string                      `json:"name"`
	Description    string                      `json:"description,omitempty"`
	OUID           string                      `json:"ouId"`
	Type           string                      `json:"type"`
	URL            string                      `json:"url,omitempty"`
	HTTPMethod     string                      `json:"httpMethod,omitempty"`
	HTTPHeaders    string                      `json:"httpHeaders,omitempty"`
	Authentication outboundauth.Authentication `json:"authentication"`
	ContentType    string                      `json:"contentType,omitempty"`

	connectionOwnership
}

func smsGatewayToSenderDTO(req smsGatewayConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return smsGatewayToSenderDTOWithMasked(req, false)
}

func smsGatewayUpdateToSenderDTO(req smsGatewayConnectionRequest) (*ncommon.NotificationSenderDTO, error) {
	return smsGatewayToSenderDTOWithMasked(req, true)
}

func smsGatewayToSenderDTOWithMasked(
	req smsGatewayConnectionRequest, allowMasked bool,
) (*ncommon.NotificationSenderDTO, error) {
	var props []cmodels.Property
	var err error
	if props, err = appendProperty(props, ncommon.CustomPropKeyURL, req.URL, false); err != nil {
		return nil, err
	}
	if props, err = appendProperty(props, ncommon.CustomPropKeyHTTPMethod, req.HTTPMethod, false); err != nil {
		return nil, err
	}
	if req.HTTPHeaders != nil {
		property, propertyErr := cmodels.NewProperty(ncommon.CustomPropKeyHTTPHeaders, *req.HTTPHeaders, false)
		if propertyErr != nil {
			return nil, propertyErr
		}
		props = append(props, *property)
	}
	if req.Authentication != nil {
		canonicalize := httpauth.Canonicalize
		if allowMasked {
			canonicalize = httpauth.CanonicalizeForUpdate
		}
		config, err := canonicalize(req.Authentication.Config())
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errInvalidEndpointAuthentication, err)
		}
		if err := checkEndpointCredentialTransport(req.URL, config); err != nil {
			return nil, err
		}
		if req.HTTPHeaders != nil {
			if err := refuseAuthenticationHeaders(smsGatewayHeaderNames(*req.HTTPHeaders), config); err != nil {
				return nil, err
			}
		}
		authProps, err := outboundauth.ToProperties(config)
		if err != nil {
			return nil, err
		}
		props = append(props, authProps...)
	}
	if props, err = appendProperty(props, ncommon.CustomPropKeyContentType, req.ContentType, false); err != nil {
		return nil, err
	}
	return &ncommon.NotificationSenderDTO{
		Name: req.Name, Description: req.Description, OUID: req.OUID, Type: ncommon.NotificationSenderTypeMessage,
		Provider: ncommon.NotificationProviderTypeCustom, Properties: props,
	}, nil
}

func smsGatewayFromSenderDTO(dto ncommon.NotificationSenderDTO) (smsGatewayConnectionResponse, error) {
	values, err := propertyValues(dto.Properties)
	if err != nil {
		return smsGatewayConnectionResponse{}, err
	}
	auth, err := outboundauth.AuthenticationFromProperties(dto.Properties)
	if err != nil {
		return smsGatewayConnectionResponse{}, err
	}
	headers, err := smsGatewayHeaderValue(dto.Properties)
	if err != nil {
		return smsGatewayConnectionResponse{}, err
	}
	return smsGatewayConnectionResponse{
		ID: dto.ID, Name: dto.Name, Description: dto.Description, OUID: dto.OUID, Type: smsGatewayVendorName,
		URL: values[ncommon.CustomPropKeyURL], HTTPMethod: values[ncommon.CustomPropKeyHTTPMethod],
		HTTPHeaders: headers, Authentication: auth, ContentType: values[ncommon.CustomPropKeyContentType],
	}, nil
}

// smsGatewayHeaderValue returns the stored static headers of an SMS gateway, or empty when it has none.
func smsGatewayHeaderValue(props []cmodels.Property) (string, error) {
	for _, prop := range props {
		if prop.GetName() != ncommon.CustomPropKeyHTTPHeaders {
			continue
		}
		return prop.GetValue()
	}
	return "", nil
}

// smsGatewayHeaderNames returns the names of the static headers in the "Name: value" format.
func smsGatewayHeaderNames(value string) []string {
	var names []string
	for _, pair := range strings.Split(value, ",") {
		if name, _, found := strings.Cut(pair, ":"); found {
			names = append(names, name)
		}
	}
	return names
}

// mergeSMSGatewayProperties resolves an SMS gateway update against the stored properties: the
// authentication as mergeEndpointAuthentication does, and the static headers kept when the update
// leaves them out.
func mergeSMSGatewayProperties(incoming, existing []cmodels.Property) ([]cmodels.Property, error) {
	merged, config, err := mergeEndpointAuthentication(incoming, existing)
	if err != nil {
		return nil, err
	}
	headers, err := smsGatewayHeaderValue(existing)
	if err != nil {
		return nil, err
	}
	result := make([]cmodels.Property, 0, len(merged)+1)
	for _, property := range merged {
		if property.GetName() != ncommon.CustomPropKeyHTTPHeaders {
			result = append(result, property)
			continue
		}
		if headers, err = property.GetValue(); err != nil {
			return nil, err
		}
	}
	if headers == "" {
		return result, nil
	}
	if err := refuseAuthenticationHeaders(smsGatewayHeaderNames(headers), config); err != nil {
		return nil, err
	}
	property, err := cmodels.NewProperty(ncommon.CustomPropKeyHTTPHeaders, headers, false)
	if err != nil {
		return nil, err
	}
	return append(result, *property), nil
}
