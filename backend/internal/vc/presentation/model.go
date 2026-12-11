// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package presentation implements management (CRUD, persistence, and the REST API)
// of OpenID4VP presentation definitions. The verifier engine in the parent
// openid4vp package reads these definitions on demand via the Store interface.
package presentation

import "github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

// DefaultCredentialFormat is the credential format a presentation definition
// requests when none is specified.
const DefaultCredentialFormat = "dc+sd-jwt" //nolint:gosec

// PresentationDefinitionDTO is the managed representation of an OpenID4VP
// presentation definition. The verifier identity is engine-level configuration
// shared by every definition, so it is not part of the definition.
type PresentationDefinitionDTO struct {
	ID              string   `json:"id" yaml:"id"`
	Handle          string   `json:"handle" yaml:"handle"`
	OUID            string   `json:"ouId" yaml:"ouId,omitempty"`
	OUHandle        string   `json:"ouHandle,omitempty" yaml:"ouHandle,omitempty"`
	ProjectID       string   `json:"projectId,omitempty" yaml:"projectId,omitempty"`
	Name            string   `json:"name,omitempty" yaml:"name,omitempty"`
	Description     string   `json:"description,omitempty" yaml:"description,omitempty"`
	VCT             string   `json:"vct" yaml:"vct"`
	Format          string   `json:"format,omitempty" yaml:"format,omitempty"`
	RequestedClaims []string `json:"requestedClaims,omitempty" yaml:"requestedClaims,omitempty"`
	MandatoryClaims []string `json:"mandatoryClaims,omitempty" yaml:"mandatoryClaims,omitempty"`
	OptionalClaims  []string `json:"optionalClaims,omitempty" yaml:"optionalClaims,omitempty"`
	// ClaimValues constrains specific claims (by dotted path) to an allowed set
	// of values, emitted as DCQL "values" and enforced at verification.
	ClaimValues map[string][]string `json:"claimValues,omitempty" yaml:"claimValues,omitempty"`
	// EnforceTrustedIssuer is set only on an export, and always to true. A gateway from before issuer trust was
	// mandatory reads a missing value as not enforced. It refuses the flag set with no trustedAuthorities and keeps
	// the definition it last applied, so such a gateway is upgraded with the control plane.
	// TODO: Remove this field, and where the exporter sets it, once no gateway that predates mandatory issuer
	// trust reads exports.
	EnforceTrustedIssuer bool `json:"-" yaml:"enforceTrustedIssuer,omitempty"`
	// TrustedIssuers holds the IDs of the credential issuer connections this definition trusts. Every
	// presentation is verified against them, so a definition has at least one.
	TrustedIssuers []string `json:"trustedIssuers,omitempty" yaml:"trustedIssuers,omitempty"`
}

// presentationDefinitionRequest is the API request body for create/update. A definition in a project may
// leave ouId out to be placed in the system organization unit.
type presentationDefinitionRequest struct {
	Handle          string              `json:"handle"`
	OUID            string              `json:"ouId"`
	ProjectID       string              `json:"projectId"`
	Name            string              `json:"name"`
	Description     string              `json:"description"`
	VCT             string              `json:"vct"`
	Format          string              `json:"format"`
	RequestedClaims []string            `json:"requestedClaims"`
	MandatoryClaims []string            `json:"mandatoryClaims"`
	OptionalClaims  []string            `json:"optionalClaims"`
	ClaimValues     map[string][]string `json:"claimValues"`
	TrustedIssuers  []string            `json:"trustedIssuers"`
}

// presentationDefinitionResponse is the API response body. CanSignIn is read-only and computed from the
// current issuer connections on every read.
type presentationDefinitionResponse struct {
	ID              string              `json:"id"`
	Handle          string              `json:"handle"`
	OUID            string              `json:"ouId"`
	OUHandle        string              `json:"ouHandle,omitempty"`
	ProjectID       string              `json:"projectId,omitempty"`
	Name            string              `json:"name,omitempty"`
	Description     string              `json:"description,omitempty"`
	VCT             string              `json:"vct"`
	Format          string              `json:"format"`
	RequestedClaims []string            `json:"requestedClaims,omitempty"`
	MandatoryClaims []string            `json:"mandatoryClaims,omitempty"`
	OptionalClaims  []string            `json:"optionalClaims,omitempty"`
	ClaimValues     map[string][]string `json:"claimValues,omitempty"`
	TrustedIssuers  []string            `json:"trustedIssuers,omitempty"`
	CanSignIn       bool                `json:"canSignIn"`
}

// toResponse converts a DTO to its API response shape.
func toResponse(dto PresentationDefinitionDTO, canSignIn bool) presentationDefinitionResponse {
	return presentationDefinitionResponse{
		ID:              dto.ID,
		Handle:          dto.Handle,
		OUID:            dto.OUID,
		OUHandle:        dto.OUHandle,
		ProjectID:       dto.ProjectID,
		Name:            dto.Name,
		Description:     dto.Description,
		VCT:             dto.VCT,
		Format:          dto.Format,
		RequestedClaims: dto.RequestedClaims,
		MandatoryClaims: dto.MandatoryClaims,
		OptionalClaims:  dto.OptionalClaims,
		ClaimValues:     dto.ClaimValues,
		TrustedIssuers:  dto.TrustedIssuers,
		CanSignIn:       canSignIn,
	}
}

// PresentationDefinitionList is the minimal projection returned by the list
// endpoint. It contains only the fields the management UI renders in the table.
type PresentationDefinitionList struct {
	ID        string `json:"id"`
	Handle    string `json:"handle"`
	OUID      string `json:"ouId"`
	OUHandle  string `json:"ouHandle,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	Name      string `json:"name,omitempty"`
	VCT       string `json:"vct"`
	Format    string `json:"format"`
}

// toSummary projects a full DTO to a list summary.
func toSummary(dto PresentationDefinitionDTO) PresentationDefinitionList {
	return PresentationDefinitionList{
		ID:        dto.ID,
		Handle:    dto.Handle,
		OUID:      dto.OUID,
		OUHandle:  dto.OUHandle,
		ProjectID: dto.ProjectID,
		Name:      dto.Name,
		VCT:       dto.VCT,
		Format:    dto.Format,
	}
}

// ResolvedIssuers is the credential issuer connections a presentation definition trusts, as they are now.
type ResolvedIssuers struct {
	// Issuers are the trusted connections that still exist as credential issuers. A trusted issuer that was
	// deleted or is no longer a credential issuer is left out, so it is not trusted.
	Issuers []*providers.IDPDTO
	// Complete is set when the definition trusts at least one issuer and every one resolves.
	Complete bool
	// CanSignIn is set when the issuers are complete, all of them name one subject claim, and that claim is one
	// of the definition's mandatory claims.
	CanSignIn bool
	// SubjectClaim is the claim that identifies the holder at sign-in. It is empty unless CanSignIn is set.
	SubjectClaim string
}
