// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"testing"

	"github.com/stretchr/testify/require"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

func TestBuildFederatedAuthResult(t *testing.T) {
	dto := &providers.IDPDTO{
		ID: "vc-issuer-1",
		AttributeConfiguration: &providers.AttributeConfiguration{
			UserTypeResolution: &providers.UserTypeResolution{Default: "person"},
			UserTypeAttributeMappings: []providers.UserTypeAttributeMapping{{
				UserType: "person",
				Attributes: []providers.AttributeMapping{
					{ExternalAttribute: "given_name", LocalAttribute: "firstName"},
					{ExternalAttribute: "email", LocalAttribute: "sub"},
				},
			}},
			AccountLinking: &providers.AccountLinking{Attributes: []string{"firstName"}},
		},
	}
	claims := map[string]interface{}{"given_name": "Jane", "email": "victim@example.com"}

	result := BuildFederatedAuthResult(dto, "subject-1", claims)
	require.NotNil(t, result)
	require.Equal(t, "Jane", result.AuthenticatedClaims["firstName"])
	require.Equal(t, "subject-1", result.AuthenticatedClaims[authnprovidercm.UserAttributeSub])
	require.Equal(t, "vc-issuer-1", result.Token[authnprovidercm.UserAttributeFederatedIdpID])
	require.Equal(t, "subject-1", result.Token[authnprovidercm.UserAttributeSub])
	require.Equal(t, claims, result.ReceivedClaims)
	require.NotNil(t, result.Token[authnprovidercm.AccountLinkingFiltersKey])

	bare := BuildFederatedAuthResult(&providers.IDPDTO{ID: "idp-2"}, "s", nil)
	require.Equal(t, map[string]interface{}{authnprovidercm.UserAttributeSub: "s"}, bare.AuthenticatedClaims)
	require.NotContains(t, bare.Token, authnprovidercm.AccountLinkingFiltersKey)
}

func TestBuildFederatedAuthResultKeepsReceivedSubWithoutMappings(t *testing.T) {
	claims := map[string]interface{}{"sub": "credential-sub", "email": "jane@example.com"}

	result := BuildFederatedAuthResult(&providers.IDPDTO{ID: "idp-1"}, "email:jane@example.com", claims)
	require.Equal(t, "email:jane@example.com", result.AuthenticatedClaims[authnprovidercm.UserAttributeSub])
	require.Equal(t, "credential-sub", result.ReceivedClaims["sub"])
}
