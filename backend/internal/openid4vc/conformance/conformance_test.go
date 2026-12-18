// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package conformance_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/openid4vc/conformance"
)

func TestParse(t *testing.T) {
	for in, want := range map[string]conformance.Profile{
		"": conformance.Default, "openid": conformance.OpenID, "HAIP": conformance.HAIP, "Eudi": conformance.EUDI,
	} {
		got, err := conformance.Parse(in)
		require.NoErrorf(t, err, in)
		require.Equal(t, want, got)
	}
	_, err := conformance.Parse("fapi")
	require.Error(t, err)
}

func TestIsHAIP(t *testing.T) {
	for _, tc := range []struct {
		profile           conformance.Profile
		deploymentDefault bool
		want              bool
	}{
		{conformance.Default, false, false}, {conformance.Default, true, true},
		{conformance.OpenID, true, false}, {conformance.OpenID, false, false},
		{conformance.HAIP, false, true}, {conformance.HAIP, true, true},
		{conformance.EUDI, false, true}, {conformance.EUDI, true, true},
	} {
		require.Equalf(t, tc.want, tc.profile.IsHAIP(tc.deploymentDefault), "%q default=%v",
			tc.profile, tc.deploymentDefault)
	}
}

func TestIsEUDI(t *testing.T) {
	require.True(t, conformance.EUDI.IsEUDI())
	for _, p := range []conformance.Profile{conformance.Default, conformance.OpenID, conformance.HAIP} {
		require.False(t, p.IsEUDI())
	}
}

func TestResolve(t *testing.T) {
	require.Equal(t, conformance.HAIP, conformance.Default.Resolve(conformance.HAIP))
	require.Equal(t, conformance.OpenID, conformance.OpenID.Resolve(conformance.HAIP))
	require.Equal(t, conformance.Default, conformance.Default.Resolve(conformance.Default))
}
