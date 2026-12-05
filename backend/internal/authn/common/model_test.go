// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package common

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The REST authn provider sends the credentials map as JSON, so the presentation must keep its JSON form.
func TestOpenID4VPCredentialMarshalsValidatedVPAsJSON(t *testing.T) {
	for name, vp := range map[string]string{
		"string": `"issuer-jwt~disclosure~kb-jwt"`,
		"object": `{"type":["VerifiablePresentation"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(map[string]interface{}{
				"openid4vp": &OpenID4VPCredential{ValidatedVP: json.RawMessage(vp)},
			})
			require.NoError(t, err)
			assert.Contains(t, string(data), `"ValidatedVP":`+vp)
		})
	}

	data, err := json.Marshal(&OpenID4VPCredential{})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "ValidatedVP")
}
