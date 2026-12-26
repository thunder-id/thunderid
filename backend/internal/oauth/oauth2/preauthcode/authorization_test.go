// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package preauthcode

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
)

type AuthorizationTestSuite struct {
	suite.Suite
}

func TestAuthorizationTestSuite(t *testing.T) {
	suite.Run(t, new(AuthorizationTestSuite))
}

// TestCredentialsSurviveTheToken checks that the credential endpoint reads back exactly the handles of the offer,
// including one with a space, which a scope would have split into two.
func (s *AuthorizationTestSuite) TestCredentialsSurviveTheToken() {
	offered := []string{"pid", "x employee-badge"}
	raw, err := AuthorizationDetails(offered)
	s.Require().NoError(err)

	var claim interface{}
	s.Require().NoError(json.Unmarshal(raw, &claim))
	s.Equal(offered, AuthorizedCredentials(claim))
}

func (s *AuthorizationTestSuite) TestOtherClaimsAuthorizeNothing() {
	for _, claim := range []interface{}{
		nil,
		"pid",
		[]interface{}{"pid"},
		[]interface{}{map[string]interface{}{"type": "payment", "credential_configuration_id": "pid"}},
		[]interface{}{map[string]interface{}{"type": "openid_credential"}},
		[]interface{}{map[string]interface{}{"type": "openid_credential", "credential_configuration_id": ""}},
	} {
		s.Empty(AuthorizedCredentials(claim))
	}
}
