// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/suite"
)

type ModelTestSuite struct {
	suite.Suite
}

func TestModelTestSuite(t *testing.T) {
	suite.Run(t, new(ModelTestSuite))
}

// The REST authn provider sends the credentials map as JSON, so the presentation must keep its JSON form.
func (suite *ModelTestSuite) TestOpenID4VPCredentialMarshalsValidatedVPAsJSON() {
	for name, vp := range map[string]string{
		"string": `"issuer-jwt~disclosure~kb-jwt"`,
		"object": `{"type":["VerifiablePresentation"]}`,
	} {
		suite.Run(name, func() {
			data, err := json.Marshal(map[string]interface{}{
				"openid4vp": &OpenID4VPCredential{ValidatedVP: json.RawMessage(vp)},
			})
			suite.Require().NoError(err)
			suite.Contains(string(data), `"ValidatedVP":`+vp)
		})
	}

	data, err := json.Marshal(&OpenID4VPCredential{})
	suite.Require().NoError(err)
	suite.NotContains(string(data), "ValidatedVP")
}
