// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package discovery

import (
	"encoding/json"

	authzdetail "github.com/thunder-id/thunderid/internal/authzdetail/common"
)

// OAuth2AuthorizationServerMetadata represents OAuth2 Authorization Server Metadata (RFC 8414)
type OAuth2AuthorizationServerMetadata struct {
	Issuer                                     string   `json:"issuer"`
	AuthorizationEndpoint                      string   `json:"authorization_endpoint"`
	TokenEndpoint                              string   `json:"token_endpoint"`
	JWKSUri                                    string   `json:"jwks_uri"`
	RegistrationEndpoint                       string   `json:"registration_endpoint,omitempty"`
	RevocationEndpoint                         string   `json:"revocation_endpoint,omitempty"`
	IntrospectionEndpoint                      string   `json:"introspection_endpoint,omitempty"`
	PushedAuthorizationRequestEndpoint         string   `json:"pushed_authorization_request_endpoint,omitempty"`
	RequirePushedAuthorizationRequests         bool     `json:"require_pushed_authorization_requests,omitempty"`
	BackchannelAuthenticationEndpoint          string   `json:"backchannel_authentication_endpoint,omitempty"`
	DeviceAuthorizationEndpoint                string   `json:"device_authorization_endpoint,omitempty"`
	BackchannelTokenDeliveryModesSupported     []string `json:"backchannel_token_delivery_modes_supported,omitempty"`
	BackchannelUserCodeParameterSupported      bool     `json:"backchannel_user_code_parameter_supported"`
	ResponseTypesSupported                     []string `json:"response_types_supported"`
	GrantTypesSupported                        []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported          []string `json:"token_endpoint_auth_methods_supported"`
	TokenEndpointAuthSigningAlgValuesSupported []string `json:"token_endpoint_auth_signing_alg_values_supported,omitempty"` //nolint:lll
	CodeChallengeMethodsSupported              []string `json:"code_challenge_methods_supported,omitempty"`
	AuthorizationResponseIssParameterSupported bool     `json:"authorization_response_iss_parameter_supported"`
	DPoPSigningAlgValuesSupported              []string `json:"dpop_signing_alg_values_supported,omitempty"`
	// ClientAttestationSigningAlgValuesSupported and ClientAttestationPoPSigningAlgValuesSupported are
	// advertised when attest_jwt_client_auth is allowed.
	ClientAttestationSigningAlgValuesSupported    []string `json:"client_attestation_signing_alg_values_supported,omitempty"`     //nolint:lll
	ClientAttestationPoPSigningAlgValuesSupported []string `json:"client_attestation_pop_signing_alg_values_supported,omitempty"` //nolint:lll
	AuthorizationGrantProfilesSupported           []string `json:"authorization_grant_profiles_supported,omitempty"`
	ClientIDMetadataDocumentSupported             bool     `json:"client_id_metadata_document_supported,omitempty"`
	// PreAuthorizedGrantAnonymousAccessSupported tells wallets they may redeem an OpenID4VCI
	// pre-authorized code without a client_id (OpenID4VCI 1.0 section 12.3).
	PreAuthorizedGrantAnonymousAccessSupported bool     `json:"pre-authorized_grant_anonymous_access_supported,omitempty"` //nolint:lll // struct tag forces the length
	AuthorizationDetailsTypesSupported         []string `json:"authorization_details_types_supported,omitempty"`
	AuthorizationDetailsTypesEndpoint          string   `json:"authorization_details_types_endpoint,omitempty"`
	ProtectedResources                         []string `json:"protected_resources,omitempty"`
}

// OIDCProviderMetadata represents OpenID Connect Provider Metadata (OIDC Discovery 1.0)
type OIDCProviderMetadata struct {
	OAuth2AuthorizationServerMetadata
	UserInfoEndpoint                     string   `json:"userinfo_endpoint"`
	ScopesSupported                      []string `json:"scopes_supported"`
	SubjectTypesSupported                []string `json:"subject_types_supported"`
	IDTokenSigningAlgValuesSupported     []string `json:"id_token_signing_alg_values_supported"`
	UserInfoSigningAlgValuesSupported    []string `json:"userinfo_signing_alg_values_supported,omitempty"`
	UserInfoEncryptionAlgValuesSupported []string `json:"userinfo_encryption_alg_values_supported,omitempty"`
	UserInfoEncryptionEncValuesSupported []string `json:"userinfo_encryption_enc_values_supported,omitempty"`
	IDTokenEncryptionAlgValuesSupported  []string `json:"id_token_encryption_alg_values_supported,omitempty"`
	IDTokenEncryptionEncValuesSupported  []string `json:"id_token_encryption_enc_values_supported,omitempty"`
	ClaimsSupported                      []string `json:"claims_supported"`
	ClaimsParameterSupported             bool     `json:"claims_parameter_supported"`
	RequestParameterSupported            bool     `json:"request_parameter_supported"`
	RequestURIParameterSupported         bool     `json:"request_uri_parameter_supported"`
	EndSessionEndpoint                   string   `json:"end_session_endpoint,omitempty"`
	AcrValuesSupported                   []string `json:"acr_values_supported,omitempty"`
	// The back-channel logout flags are always present: the specification defines false as the
	// meaning of an absent flag, and stating it keeps the document explicit.
	BackchannelLogoutSupported        bool `json:"backchannel_logout_supported"`
	BackchannelLogoutSessionSupported bool `json:"backchannel_logout_session_supported"`
}

// AuthorizationDetailsTypeMetadata is the client-facing view of a registered authorization details type.
type AuthorizationDetailsTypeMetadata struct {
	Type          string                           `json:"type"`
	Name          string                           `json:"name"`
	Description   string                           `json:"description,omitempty"`
	Version       int                              `json:"version"`
	Schema        json.RawMessage                  `json:"schema"`
	Modifications []authzdetail.ClientModification `json:"modifications"`
}

// AuthorizationDetailsTypesResponse lists the request view of every registered type.
type AuthorizationDetailsTypesResponse struct {
	Types []AuthorizationDetailsTypeMetadata `json:"types"`
}
