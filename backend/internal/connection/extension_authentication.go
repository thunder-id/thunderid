// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"slices"
	"strconv"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// extensionAuthenticationConnectionRequest is the create/update payload for an authentication endpoint
// connection: where the organization's service answers an authentication, how ThunderID authenticates to it,
// and how an identity it verifies maps to and links with a local user. Credentials live in the discriminated
// authentication object the other outbound connections use.
type extensionAuthenticationConnectionRequest struct {
	Name           string                       `json:"name"`
	Description    string                       `json:"description,omitempty"`
	OUID           string                       `json:"ouId,omitempty"`
	URL            string                       `json:"url"`
	TimeoutMS      int                          `json:"timeoutMs,omitempty"`
	Authentication *outboundauth.Authentication `json:"authentication,omitempty"`

	AttributeConfiguration *providers.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

// extensionAuthenticationConnectionResponse is the detail payload for an authentication endpoint
// connection (secrets masked). Authentication is always present so a console select always has a concrete
// value to bind to.
type extensionAuthenticationConnectionResponse struct {
	ID             string                      `json:"id"`
	Name           string                      `json:"name"`
	Description    string                      `json:"description,omitempty"`
	OUID           string                      `json:"ouId,omitempty"`
	Type           string                      `json:"type"`
	URL            string                      `json:"url,omitempty"`
	TimeoutMS      int                         `json:"timeoutMs,omitempty"`
	Authentication outboundauth.Authentication `json:"authentication"`

	AttributeConfiguration *providers.AttributeConfiguration `json:"attributeConfiguration,omitempty"`

	connectionOwnership
}

// extensionAuthenticationToIDPDTO maps an authentication endpoint connection request onto the identity provider
// that stores it.
func extensionAuthenticationToIDPDTO(req extensionAuthenticationConnectionRequest) (*providers.IDPDTO, error) {
	props, err := appendProperty(nil, idp.PropEndpointURL, req.URL, false)
	if err != nil {
		return nil, err
	}
	if props, err = appendExtensionSettings(props, req.TimeoutMS, req.Authentication); err != nil {
		return nil, err
	}
	return &providers.IDPDTO{
		Name:                   req.Name,
		Description:            req.Description,
		OUID:                   req.OUID,
		Type:                   providers.IDPTypeExtensionAuthentication,
		Properties:             props,
		AttributeConfiguration: req.AttributeConfiguration,
	}, nil
}

// extensionAuthenticationFromIDPDTO maps the identity provider that stores an authentication endpoint connection
// onto its response.
func extensionAuthenticationFromIDPDTO(dto providers.IDPDTO) (extensionAuthenticationConnectionResponse, error) {
	values, err := propertyValues(dto.Properties)
	if err != nil {
		return extensionAuthenticationConnectionResponse{}, err
	}
	authentication, err := outboundauth.AuthenticationFromProperties(dto.Properties)
	if err != nil {
		return extensionAuthenticationConnectionResponse{}, err
	}
	timeoutMS, _ := strconv.Atoi(values[idp.PropTimeoutMS])
	return extensionAuthenticationConnectionResponse{
		ID:                     dto.ID,
		Name:                   dto.Name,
		Description:            dto.Description,
		OUID:                   dto.OUID,
		Type:                   authenticationEndpointVendorName,
		URL:                    values[idp.PropEndpointURL],
		TimeoutMS:              timeoutMS,
		Authentication:         authentication,
		AttributeConfiguration: dto.AttributeConfiguration,
	}, nil
}

// appendExtensionSettings appends to props what an authentication endpoint and an Identity Provider (Custom)
// connection store besides their URLs: the timeout, when set, and the outbound authentication, which defaults to
// none. Both connections take the same methods.
func appendExtensionSettings(props []cmodels.Property, timeoutMS int,
	authentication *outboundauth.Authentication) ([]cmodels.Property, error) {
	authConfig := authentication.Config()
	if _, ok := outboundauth.ParseType(string(authConfig.Type)); !ok ||
		!slices.Contains(idp.ExtensionAuthenticationTypes(), authConfig.Type) {
		return nil, errUnsupportedAuthenticationType
	}
	authProps, err := outboundauth.ToProperties(authConfig)
	if err != nil {
		return nil, err
	}
	if timeoutMS != 0 {
		if props, err = appendProperty(props, idp.PropTimeoutMS, strconv.Itoa(timeoutMS), false); err != nil {
			return nil, err
		}
	}
	return append(props, authProps...), nil
}
