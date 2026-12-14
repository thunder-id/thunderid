// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"encoding/json"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// vcIssuerConnectionRequest is the create/update payload for a credential issuer connection. On update, a
// trusted certificate sent without its certificate keeps the stored certificate of the same name.
type vcIssuerConnectionRequest struct {
	Name                string                   `json:"name"`
	Description         string                   `json:"description,omitempty"`
	OUID                string                   `json:"ouId,omitempty"`
	CredentialIssuer    string                   `json:"credentialIssuer"`
	TrustedCertificates []idp.TrustedCertificate `json:"trustedCertificates"`
	SubjectClaim        string                   `json:"subjectClaim"`

	AttributeConfiguration *providers.AttributeConfiguration `json:"attributeConfiguration,omitempty"`
}

// vcIssuerTrustedCertificateResponse names a trusted certificate. Certificates are write-only, so the
// response never carries the PEM.
type vcIssuerTrustedCertificateResponse struct {
	Name string `json:"name"`
}

// vcIssuerConnectionResponse is the detail payload for a credential issuer connection.
type vcIssuerConnectionResponse struct {
	ID                  string                               `json:"id"`
	Name                string                               `json:"name"`
	Description         string                               `json:"description,omitempty"`
	OUID                string                               `json:"ouId,omitempty"`
	Type                string                               `json:"type"`
	CredentialIssuer    string                               `json:"credentialIssuer,omitempty"`
	TrustedCertificates []vcIssuerTrustedCertificateResponse `json:"trustedCertificates,omitempty"`
	SubjectClaim        string                               `json:"subjectClaim,omitempty"`

	AttributeConfiguration *providers.AttributeConfiguration `json:"attributeConfiguration,omitempty"`

	connectionOwnership
}

// vcIssuerToIDPDTO converts a credential issuer connection request into an identity provider DTO.
func vcIssuerToIDPDTO(req vcIssuerConnectionRequest) (*providers.IDPDTO, error) {
	var props []cmodels.Property
	var err error
	certificates := ""
	if len(req.TrustedCertificates) > 0 {
		encoded, marshalErr := json.Marshal(req.TrustedCertificates)
		if marshalErr != nil {
			return nil, marshalErr
		}
		certificates = string(encoded)
	}
	fields := []struct {
		name  string
		value string
	}{
		{idp.PropCredentialIssuer, req.CredentialIssuer},
		{idp.PropTrustedCertificates, certificates},
		{idp.PropSubjectClaim, req.SubjectClaim},
	}
	for _, field := range fields {
		if props, err = appendProperty(props, field.name, field.value, false); err != nil {
			return nil, err
		}
	}
	return &providers.IDPDTO{
		Name:                   req.Name,
		Description:            req.Description,
		OUID:                   req.OUID,
		Type:                   providers.IDPTypeVCIssuer,
		Properties:             props,
		AttributeConfiguration: req.AttributeConfiguration,
	}, nil
}

// vcIssuerFromIDPDTO converts an identity provider DTO into a credential issuer connection response, without the
// certificates themselves.
func vcIssuerFromIDPDTO(dto providers.IDPDTO) (vcIssuerConnectionResponse, error) {
	values, err := propertyValues(dto.Properties)
	if err != nil {
		return vcIssuerConnectionResponse{}, err
	}
	certificates, err := idp.TrustedCertificates(&dto)
	if err != nil {
		return vcIssuerConnectionResponse{}, err
	}
	resp := vcIssuerConnectionResponse{
		ID:                     dto.ID,
		Name:                   dto.Name,
		Description:            dto.Description,
		OUID:                   dto.OUID,
		Type:                   connectionTypeName(dto.Type),
		CredentialIssuer:       values[idp.PropCredentialIssuer],
		SubjectClaim:           values[idp.PropSubjectClaim],
		AttributeConfiguration: dto.AttributeConfiguration,
	}
	for _, certificate := range certificates {
		resp.TrustedCertificates = append(resp.TrustedCertificates,
			vcIssuerTrustedCertificateResponse{Name: certificate.Name})
	}
	return resp, nil
}
