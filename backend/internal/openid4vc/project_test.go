// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vc

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/jose/attestation/attestationtest"
)

type fakeProjects struct {
	settings map[string]Settings
	err      error
}

func (f fakeProjects) ProjectSettings(_ context.Context, projectID string) (Settings, bool, error) {
	if f.err != nil {
		return Settings{}, false, f.err
	}
	s, ok := f.settings[projectID]
	return s, ok, nil
}

type fakeOUs map[string]string

func (f fakeOUs) ProjectOfOU(_ context.Context, ouID string) (string, error) {
	if ouID == "broken" {
		return "", errors.New("unreadable")
	}
	return f[ouID], nil
}

func resetAll() {
	Reset()
	ResetProjects()
}

func TestLookupProjectLaysTheProjectOverTheDeployment(t *testing.T) {
	t.Cleanup(resetAll)
	ctx := context.Background()
	Initialize(nil, testBase())
	SetProjectSource(fakeProjects{settings: map[string]Settings{
		"gov": {
			PreAuthorizedCode: &PreAuthorizedCode{CodeTTLSeconds: 120, TxCodeRequired: true, TxCodeLength: 8},
			StatusList:        &StatusList{Enabled: false},
		},
	}})

	gov, ok := LookupProject(ctx, "gov")
	require.True(t, ok)
	require.True(t, gov.PreAuthorizedCode.TxCodeRequired)
	require.Equal(t, 8, gov.PreAuthorizedCode.TxCodeLength)
	require.NotNil(t, gov.WalletProviders, "an unset block follows the deployment")
	require.True(t, gov.StatusList.Enabled, "the status list is the deployment's")

	other, _ := LookupProject(ctx, "energy")
	require.False(t, other.PreAuthorizedCode.TxCodeRequired, "a project without settings gets the deployment's")
	none, _ := LookupProject(ctx, "")
	require.Equal(t, 6, none.PreAuthorizedCode.TxCodeLength)
}

func TestLookupProjectFallsBackWhenUnreadable(t *testing.T) {
	t.Cleanup(resetAll)
	ctx := context.Background()
	Initialize(nil, testBase())
	SetProjectSource(fakeProjects{err: errors.New("down")})
	s, ok := LookupProject(ctx, "gov")
	require.True(t, ok)
	require.Equal(t, 6, s.PreAuthorizedCode.TxCodeLength)

	Reset()
	_, ok = LookupProject(ctx, "gov")
	require.False(t, ok, "not initialized")
}

func TestWalletProviderAnchorsForProjectAreTheProjects(t *testing.T) {
	t.Cleanup(resetAll)
	ctx := context.Background()
	deployment := attestationtest.NewProvider(t)
	project := attestationtest.NewProvider(t)
	b := testBase()
	b.WalletProviders.TrustedCertificates = []string{deployment.CertPEM}
	Initialize(nil, b)
	SetProjectSource(fakeProjects{settings: map[string]Settings{
		"gov": {WalletProviders: &WalletProviders{TrustedCertificates: []string{project.CertPEM}}},
	}})

	gov, ok, err := WalletProviderAnchorsForProject(ctx, "gov")
	require.True(t, ok)
	require.NoError(t, err)
	global, _, err := WalletProviderAnchorsForProject(ctx, "energy")
	require.NoError(t, err)
	require.NotSame(t, gov, global, "a project's providers are its own")
	again, _, _ := WalletProviderAnchorsForProject(ctx, "gov")
	require.Same(t, gov, again, "the parse is cached")
	fromDeployment, _, _ := WalletProviderAnchors(ctx)
	require.False(t, fromDeployment.Empty())
}

func TestProjectOfOU(t *testing.T) {
	t.Cleanup(resetAll)
	ctx := context.Background()
	require.Empty(t, ProjectOfOU(ctx, "ou-1"), "no resolver")
	SetOUProjectResolver(fakeOUs{"ou-1": "gov"})
	require.Equal(t, "gov", ProjectOfOU(ctx, "ou-1"))
	require.Empty(t, ProjectOfOU(ctx, "broken"), "an unreadable organization unit uses the deployment's settings")
	require.Empty(t, ProjectOfOU(ctx, ""))
}

func TestProjectContext(t *testing.T) {
	ctx := context.Background()
	require.Empty(t, ProjectFromContext(ctx))
	require.Equal(t, "gov", ProjectFromContext(WithProject(ctx, "gov")))
}

func TestDecodeAndValidateProjectSettings(t *testing.T) {
	t.Cleanup(resetAll)
	ctx := context.Background()
	Initialize(nil, testBase())

	_, err := DecodeProjectSettings(json.RawMessage(`{"walletProvider":{}}`))
	require.ErrorIs(t, err, ErrInvalidSettings, "an unknown field is refused")

	s, err := DecodeProjectSettings(json.RawMessage(`{"preAuthorizedCode":{"txCodeLength":8}}`))
	require.NoError(t, err)
	require.NoError(t, ValidateProjectSettings(ctx, s))

	err = ValidateProjectSettings(ctx, Settings{StatusList: &StatusList{Enabled: true, TTLSeconds: 60}})
	require.ErrorIs(t, err, ErrInvalidSettings, "the status list is deployment-wide")

	err = ValidateProjectSettings(ctx, Settings{PreAuthorizedCode: &PreAuthorizedCode{TxCodeLength: 30}})
	require.ErrorIs(t, err, ErrInvalidSettings)

	err = ValidateProjectSettings(ctx, Settings{KeyAttestation: &KeyAttestation{RequiredFor: []string{"pid"}}})
	require.ErrorIs(t, err, ErrInvalidSettings, "requiring key attestation needs a trusted provider")
}
