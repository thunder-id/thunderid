// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"testing"

	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type UtilsTestSuite struct {
	suite.Suite
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

func (suite *UtilsTestSuite) TestBuildFederatedAuthResult() {
	mapped := &providers.IDPDTO{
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
	cases := []struct {
		name               string
		idp                *providers.IDPDTO
		sub                string
		claims             map[string]interface{}
		wantClaims         map[string]interface{}
		wantLinkingFilters bool
	}{
		{
			name:   "mapped claims keep the verified sub and carry linking filters",
			idp:    mapped,
			sub:    "subject-1",
			claims: map[string]interface{}{"given_name": "Jane", "email": "victim@example.com"},
			wantClaims: map[string]interface{}{"given_name": "Jane", "email": "victim@example.com",
				"firstName": "Jane", authnprovidercm.ClaimSub: "subject-1"},
			wantLinkingFilters: true,
		},
		{
			name:       "no attribute configuration",
			idp:        &providers.IDPDTO{ID: "idp-2"},
			sub:        "s",
			wantClaims: map[string]interface{}{authnprovidercm.ClaimSub: "s"},
		},
		{
			name:   "received claims without mappings keep their own sub",
			idp:    &providers.IDPDTO{ID: "idp-1"},
			sub:    "email:jane@example.com",
			claims: map[string]interface{}{"sub": "credential-sub", "email": "jane@example.com"},
			wantClaims: map[string]interface{}{
				authnprovidercm.ClaimSub: "email:jane@example.com", "email": "jane@example.com"},
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			result := BuildFederatedAuthResult(tc.idp, tc.sub, tc.claims)

			suite.Require().NotNil(result)
			suite.Equal(tc.wantClaims, result.AuthenticatedClaims)
			suite.Equal(tc.claims, result.ReceivedClaims)
			suite.Equal(tc.idp.ID, result.Token[authnprovidercm.UserAttributeFederatedIdpID])
			suite.Equal(tc.sub, result.Token[authnprovidercm.ClaimSub])
			if tc.wantLinkingFilters {
				suite.NotNil(result.Token[authnprovidercm.AccountLinkingFiltersKey])
			} else {
				suite.NotContains(result.Token, authnprovidercm.AccountLinkingFiltersKey)
			}
		})
	}
}
