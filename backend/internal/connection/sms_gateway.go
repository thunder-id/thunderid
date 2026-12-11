// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection //nolint:dupl // SMS gateway follows other sender connection shapes

import (
	ncommon "github.com/thunder-id/thunderid/internal/notification/common"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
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
	props, err := gatewayProperties(req.URL, req.HTTPMethod, req.HTTPHeaders, req.Authentication,
		req.ContentType, allowMasked)
	if err != nil {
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
	headers, err := gatewayHeaderValue(dto.Properties)
	if err != nil {
		return smsGatewayConnectionResponse{}, err
	}
	return smsGatewayConnectionResponse{
		ID: dto.ID, Name: dto.Name, Description: dto.Description, OUID: dto.OUID, Type: smsGatewayVendorName,
		URL: values[ncommon.CustomPropKeyURL], HTTPMethod: values[ncommon.CustomPropKeyHTTPMethod],
		HTTPHeaders: headers, Authentication: auth, ContentType: values[ncommon.CustomPropKeyContentType],
	}, nil
}
