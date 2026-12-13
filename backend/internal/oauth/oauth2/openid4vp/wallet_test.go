// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vp

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type ClaimPolicyTestSuite struct {
	suite.Suite
}

func TestClaimPolicyTestSuite(t *testing.T) {
	suite.Run(t, new(ClaimPolicyTestSuite))
}

func testClaims() map[string]interface{} {
	return map[string]interface{}{
		"given_name":  "Erika",
		"address":     map[string]interface{}{"locality": "Berlin"},
		"nationality": []interface{}{"DE", "FR"},
	}
}

func (suite *ClaimPolicyTestSuite) TestAllClaimsRequiredWithoutClaimSets() {
	query := providers.DCQLCredentialQuery{ID: "pid", Claims: []providers.DCQLClaimsQuery{
		{Path: []interface{}{"given_name"}},
		{Path: []interface{}{"address", "locality"}},
	}}
	suite.NoError(verifyClaims(testClaims(), query, false))

	query.Claims = append(query.Claims, providers.DCQLClaimsQuery{Path: []interface{}{"birthdate"}})
	err := verifyClaims(testClaims(), query, false)
	suite.ErrorIs(err, ErrMissingMandatoryClaim)
	suite.ErrorContains(err, "birthdate")
}

func (suite *ClaimPolicyTestSuite) TestClaimSets() {
	query := providers.DCQLCredentialQuery{
		ID: "pid",
		Claims: []providers.DCQLClaimsQuery{
			{ID: "claim_0", Path: []interface{}{"given_name"}},
			{ID: "claim_1", Path: []interface{}{"birthdate"}},
		},
		ClaimSets: [][]string{{"claim_0", "claim_1"}, {"claim_0"}},
	}

	suite.Run("fallback set satisfied", func() {
		suite.NoError(verifyClaims(testClaims(), query, false))
	})
	suite.Run("no set satisfied", func() {
		claims := testClaims()
		delete(claims, "given_name")
		err := verifyClaims(claims, query, false)
		suite.ErrorIs(err, ErrMissingMandatoryClaim)
		suite.EqualError(err, ErrMissingMandatoryClaim.Error()+": given_name, birthdate")
	})
}

func (suite *ClaimPolicyTestSuite) TestClaimsOptional() {
	query := providers.DCQLCredentialQuery{
		ID: "pid",
		Claims: []providers.DCQLClaimsQuery{
			{ID: "claim_0", Path: []interface{}{"birthdate"}},
			{ID: "claim_1", Path: []interface{}{"given_name"}},
		},
		ClaimSets: [][]string{{"claim_0", "claim_1"}, {"claim_0"}, {"claim_1"}},
	}

	suite.Run("no claim disclosed", func() {
		claims := testClaims()
		delete(claims, "given_name")
		err := verifyClaims(claims, query, false)
		suite.ErrorIs(err, ErrMissingMandatoryClaim)
		suite.EqualError(err, ErrMissingMandatoryClaim.Error()+": birthdate, given_name")
		suite.NoError(verifyClaims(claims, query, true))
	})
}

func (suite *ClaimPolicyTestSuite) TestClaimValuesNotEnforced() {
	query := providers.DCQLCredentialQuery{ID: "pid", Claims: []providers.DCQLClaimsQuery{
		{Path: []interface{}{"given_name"}, Values: []interface{}{"Max"}},
	}}
	suite.NoError(verifyClaims(testClaims(), query, false))
}

func (suite *ClaimPolicyTestSuite) TestLookupClaim() {
	claims := testClaims()

	value, ok := lookupClaim(claims, []interface{}{"address", "locality"})
	suite.True(ok)
	suite.Equal("Berlin", value)

	value, ok = lookupClaim(claims, []interface{}{"nationality", 1})
	suite.True(ok)
	suite.Equal("FR", value)

	value, ok = lookupClaim(claims, []interface{}{"nationality", float64(1)})
	suite.True(ok)
	suite.Equal("FR", value)

	value, ok = lookupClaim(claims, []interface{}{"nationality", json.Number("1")})
	suite.True(ok)
	suite.Equal("FR", value)

	for _, path := range [][]interface{}{
		nil,
		{"missing"},
		{"given_name", "x"},
		{"nationality", 5},
		{"address", 0},
		{"nationality", nil},
		{"nationality", 0.5},
		{"nationality", json.Number("x")},
	} {
		_, ok = lookupClaim(claims, path)
		suite.False(ok, "path %v", path)
	}
}
