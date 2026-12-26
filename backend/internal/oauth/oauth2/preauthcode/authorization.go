// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package preauthcode

import (
	"encoding/json"
	"fmt"
)

// authorizationDetailTypeCredential is the RFC 9396 authorization details type of a credential (OpenID4VCI 1.0
// section 5.1.1).
const authorizationDetailTypeCredential = "openid_credential" //nolint:gosec // type identifier, not a credential

// credentialAuthorizationDetail authorizes the issuance of one credential configuration.
type credentialAuthorizationDetail struct {
	Type                      string `json:"type"`
	CredentialConfigurationID string `json:"credential_configuration_id"`
}

// AuthorizationDetails returns the authorization_details claim of the access token issued for an offer: one
// entry for each credential configuration it grants.
func AuthorizationDetails(credentialConfigurationIDs []string) (json.RawMessage, error) {
	details := make([]credentialAuthorizationDetail, 0, len(credentialConfigurationIDs))
	for _, id := range credentialConfigurationIDs {
		details = append(details, credentialAuthorizationDetail{
			Type: authorizationDetailTypeCredential, CredentialConfigurationID: id})
	}
	raw, err := json.Marshal(details)
	if err != nil {
		return nil, fmt.Errorf("failed to encode the authorization details of a credential offer: %w", err)
	}
	return raw, nil
}

// AuthorizedCredentials returns the credential configurations that the authorization_details claim of an access
// token authorizes, as AuthorizationDetails wrote them. Anything else authorizes none.
func AuthorizedCredentials(claim interface{}) []string {
	entries, ok := claim.([]interface{})
	if !ok {
		return nil
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		detail, ok := entry.(map[string]interface{})
		if !ok || detail["type"] != authorizationDetailTypeCredential {
			continue
		}
		if id, ok := detail["credential_configuration_id"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
