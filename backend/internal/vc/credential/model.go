// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

// Package credential implements management (CRUD, persistence, and the REST API)
// of OpenID4VCI credential configurations. The issuer engine in the parent
// openid4vci package reads these configurations on demand via the credentialStoreInterface.
package credential

// DefaultCredentialFormat is the credential format assumed when none is specified.
const DefaultCredentialFormat = "dc+sd-jwt" //nolint:gosec

// ClaimMapping is one selectively disclosable claim: the attribute name (also the
// user-profile lookup key) and its human-readable display name shown in wallets.
type ClaimMapping struct {
	Name        string `json:"name" yaml:"name"`
	DisplayName string `json:"displayName,omitempty" yaml:"displayName,omitempty"`
	// LocalizedDisplayNames holds the claim's display name in further languages, keyed by BCP 47
	// language tag (for example "fr-FR"). DisplayName is the name in the credential's default locale
	// (display.locale).
	LocalizedDisplayNames map[string]string `json:"localizedDisplayNames,omitempty" yaml:"localizedDisplayNames,omitempty"` //nolint:lll // struct tag forces the length
}

// CredentialDisplay holds wallet-facing display metadata with no admin-facing
// equivalent; name and description come from the configuration's own fields.
//
// The configuration's name and description are the display in the default locale. Localizations add
// the name and description in further languages; the logo, colors and background image are shared by
// every language. Wallets pick the entry whose locale matches the device language, and some show raw
// identifiers when none matches, so a credential offered to users with different languages should
// list each of them.
type CredentialDisplay struct {
	Locale             string             `json:"locale,omitempty" yaml:"locale,omitempty"`
	LogoURI            string             `json:"logoUri,omitempty" yaml:"logoUri,omitempty"`
	LogoAltText        string             `json:"logoAltText,omitempty" yaml:"logoAltText,omitempty"`
	BackgroundColor    string             `json:"backgroundColor,omitempty" yaml:"backgroundColor,omitempty"`
	BackgroundImageURI string             `json:"backgroundImageUri,omitempty" yaml:"backgroundImageUri,omitempty"`
	TextColor          string             `json:"textColor,omitempty" yaml:"textColor,omitempty"`
	Localizations      []LocalizedDisplay `json:"localizations,omitempty" yaml:"localizations,omitempty"`
}

// LocalizedDisplay is the credential's name and description in one further language.
type LocalizedDisplay struct {
	Locale      string `json:"locale" yaml:"locale"`
	Name        string `json:"name" yaml:"name"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// CredentialConfigurationDTO is the managed representation of an OpenID4VCI
// credential configuration. The handle is the credential_configuration_id and the
// OAuth scope. Engine-level settings (signing key, default validity) are shared by
// every configuration and live in server config, not here.
type CredentialConfigurationDTO struct {
	ID              string             `json:"id" yaml:"id"`
	Handle          string             `json:"handle" yaml:"handle"`
	OUID            string             `json:"ouId" yaml:"ouId,omitempty"`
	OUHandle        string             `json:"ouHandle,omitempty" yaml:"ouHandle,omitempty"`
	ProjectID       string             `json:"projectId,omitempty" yaml:"projectId,omitempty"`
	Name            string             `json:"name,omitempty" yaml:"name,omitempty"`
	Description     string             `json:"description,omitempty" yaml:"description,omitempty"`
	Format          string             `json:"format,omitempty" yaml:"format,omitempty"`
	VCT             string             `json:"vct" yaml:"vct"`
	Claims          []ClaimMapping     `json:"claims,omitempty" yaml:"claims,omitempty"`
	Display         *CredentialDisplay `json:"display,omitempty" yaml:"display,omitempty"`
	ValiditySeconds *int               `json:"validitySeconds,omitempty" yaml:"validitySeconds,omitempty"`
	// ConformanceProfile is the norm the credential's issuance follows: openid, haip or eudi. Empty follows
	// the deployment default.
	ConformanceProfile string `json:"conformanceProfile,omitempty" yaml:"conformanceProfile,omitempty"`
	// TxCode says whether a pre-authorized offer of the credential asks for a transaction code (PIN): required,
	// none, or empty to follow the verifiable credential settings.
	TxCode string `json:"txCode,omitempty" yaml:"txCode,omitempty"`
	// TxCodeChannel is how the transaction code reaches the user: response (shown on screen, kiosk mode), sms or
	// email; empty follows the verifiable credential settings.
	TxCodeChannel string `json:"txCodeChannel,omitempty" yaml:"txCodeChannel,omitempty"`
}

// Transaction code requirements a configuration can set for its pre-authorized offers.
const (
	// TxCodeRequired makes every offer of the configuration ask for a transaction code.
	TxCodeRequired = "required"
	// TxCodeNone lets an offer go without one, unless another credential of the offer requires it.
	TxCodeNone = "none"
)

// credentialConfigurationRequest is the API request body for create/update. A configuration in a project may
// leave ouId out to be placed in the system organization unit.
type credentialConfigurationRequest struct {
	Handle          string             `json:"handle"`
	OUID            string             `json:"ouId"`
	ProjectID       string             `json:"projectId"`
	Name            string             `json:"name"`
	Description     string             `json:"description"`
	Format          string             `json:"format"`
	VCT             string             `json:"vct"`
	Claims          []ClaimMapping     `json:"claims"`
	Display         *CredentialDisplay `json:"display"`
	ValiditySeconds *int               `json:"validitySeconds"`
	// ConformanceProfile, TxCode and TxCodeChannel mirror the DTO.
	ConformanceProfile string `json:"conformanceProfile"`
	TxCode             string `json:"txCode"`
	TxCodeChannel      string `json:"txCodeChannel"`
}

// credentialConfigurationResponse is the API response body.
type credentialConfigurationResponse struct {
	ID              string             `json:"id"`
	Handle          string             `json:"handle"`
	OUID            string             `json:"ouId"`
	OUHandle        string             `json:"ouHandle,omitempty"`
	ProjectID       string             `json:"projectId,omitempty"`
	Name            string             `json:"name,omitempty"`
	Description     string             `json:"description,omitempty"`
	Format          string             `json:"format"`
	VCT             string             `json:"vct"`
	Claims          []ClaimMapping     `json:"claims,omitempty"`
	Display         *CredentialDisplay `json:"display,omitempty"`
	ValiditySeconds *int               `json:"validitySeconds,omitempty"`
	// ConformanceProfile, TxCode and TxCodeChannel mirror the DTO.
	ConformanceProfile string `json:"conformanceProfile,omitempty"`
	TxCode             string `json:"txCode,omitempty"`
	TxCodeChannel      string `json:"txCodeChannel,omitempty"`
}

// toResponse converts a DTO to its API response shape.
func toResponse(dto CredentialConfigurationDTO) credentialConfigurationResponse {
	return credentialConfigurationResponse(dto)
}

// CredentialConfigurationList is the minimal projection returned by the list
// endpoint. It contains only the fields the management UI renders in the table.
type CredentialConfigurationList struct {
	ID        string `json:"id"`
	Handle    string `json:"handle"`
	OUID      string `json:"ouId"`
	OUHandle  string `json:"ouHandle,omitempty"`
	ProjectID string `json:"projectId,omitempty"`
	Format    string `json:"format"`
	VCT       string `json:"vct"`
	Name      string `json:"name,omitempty"`
}

// toConfigSummary projects a full DTO to a list summary.
func toConfigSummary(dto CredentialConfigurationDTO) CredentialConfigurationList {
	return CredentialConfigurationList{
		ID:        dto.ID,
		Handle:    dto.Handle,
		OUID:      dto.OUID,
		OUHandle:  dto.OUHandle,
		ProjectID: dto.ProjectID,
		Format:    dto.Format,
		VCT:       dto.VCT,
		Name:      dto.Name,
	}
}
