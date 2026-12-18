// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// extensionFederationConnectionRequest is the create/update payload for an Identity Provider (Custom)
// connection: an authentication endpoint connection's payload, whose URL authenticates the result of a sign-in,
// plus the URL where the organization's service starts one. Both URLs share one origin, so the one credential
// covers them.
type extensionFederationConnectionRequest struct {
	extensionAuthenticationConnectionRequest
	InitiateURL string `json:"initiateUrl"`
}

// extensionFederationConnectionResponse is the detail payload for an Identity Provider (Custom) connection
// (secrets masked): an authentication endpoint connection's response plus the URL that starts a sign-in.
type extensionFederationConnectionResponse struct {
	extensionAuthenticationConnectionResponse
	InitiateURL string `json:"initiateUrl,omitempty"`
}

// extensionFederationToIDPDTO maps an Identity Provider (Custom) connection request onto the identity provider
// that stores it.
func extensionFederationToIDPDTO(req extensionFederationConnectionRequest) (*providers.IDPDTO, error) {
	dto, err := extensionAuthenticationToIDPDTO(req.extensionAuthenticationConnectionRequest)
	if err != nil {
		return nil, err
	}
	if dto.Properties, err = appendProperty(dto.Properties, idp.PropInitiateURL, req.InitiateURL, false); err != nil {
		return nil, err
	}
	dto.Type = providers.IDPTypeExtensionFederation
	return dto, nil
}

// extensionFederationFromIDPDTO maps the identity provider that stores an Identity Provider (Custom) connection
// onto its response.
func extensionFederationFromIDPDTO(dto providers.IDPDTO) (extensionFederationConnectionResponse, error) {
	response, err := extensionAuthenticationFromIDPDTO(dto)
	if err != nil {
		return extensionFederationConnectionResponse{}, err
	}
	response.Type = customIdentityProviderVendorName
	return extensionFederationConnectionResponse{
		extensionAuthenticationConnectionResponse: response,
		InitiateURL: idp.GetPropertyValue(dto.Properties, idp.PropInitiateURL),
	}, nil
}
