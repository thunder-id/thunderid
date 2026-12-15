// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package presentation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestToResponse(t *testing.T) {
	dto := PresentationDefinitionDTO{
		ID:              "def-1",
		Handle:          "eudi-pid",
		OUID:            "ou-1",
		OUHandle:        "default",
		Name:            "EUDI PID",
		VCT:             "urn:eudi:pid:1",
		Format:          DefaultCredentialFormat,
		RequestedClaims: []string{"given_name"},
		MandatoryClaims: []string{"family_name"},
		OptionalClaims:  []string{"birthdate"},
		ClaimValues:     map[string][]string{"address.country": {"DE"}},
		TrustedIssuers:  []string{"issuer-a", "issuer-b"},
	}

	resp := toResponse(dto, true)

	assert.Equal(t, dto.ID, resp.ID)
	assert.Equal(t, dto.Handle, resp.Handle)
	assert.Equal(t, dto.OUID, resp.OUID)
	assert.Equal(t, dto.OUHandle, resp.OUHandle)
	assert.Equal(t, dto.Name, resp.Name)
	assert.Equal(t, dto.VCT, resp.VCT)
	assert.Equal(t, dto.Format, resp.Format)
	assert.Equal(t, dto.RequestedClaims, resp.RequestedClaims)
	assert.Equal(t, dto.MandatoryClaims, resp.MandatoryClaims)
	assert.Equal(t, dto.OptionalClaims, resp.OptionalClaims)
	assert.Equal(t, dto.ClaimValues, resp.ClaimValues)
	assert.Equal(t, []string{"issuer-a", "issuer-b"}, resp.TrustedIssuers)
	assert.True(t, resp.CanSignIn)
}

func TestToResponseOmitsEmptyTrustedIssuers(t *testing.T) {
	resp := toResponse(PresentationDefinitionDTO{ID: "def-1"}, false)
	assert.Nil(t, resp.TrustedIssuers)
	assert.False(t, resp.CanSignIn)
}

func TestToResponseAlwaysCarriesCanSignIn(t *testing.T) {
	body, err := json.Marshal(toResponse(PresentationDefinitionDTO{ID: "def-1"}, false))
	require.NoError(t, err)
	assert.Contains(t, string(body), `"canSignIn":false`)
	assert.NotContains(t, string(body), "trustedIssuers")
}

func TestToSummary(t *testing.T) {
	dto := PresentationDefinitionDTO{
		ID:              "def-1",
		Handle:          "eudi-pid",
		OUID:            "ou-1",
		OUHandle:        "default",
		Name:            "EUDI PID",
		VCT:             "urn:eudi:pid:1",
		Format:          DefaultCredentialFormat,
		MandatoryClaims: []string{"family_name"},
	}

	summary := toSummary(dto)

	assert.Equal(t, PresentationDefinitionList{
		ID:       "def-1",
		Handle:   "eudi-pid",
		OUID:     "ou-1",
		OUHandle: "default",
		Name:     "EUDI PID",
		VCT:      "urn:eudi:pid:1",
		Format:   DefaultCredentialFormat,
	}, summary)
}
