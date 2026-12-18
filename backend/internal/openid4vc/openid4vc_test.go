// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/thunder-id/thunderid/internal/openid4vc/conformance"

	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation/attestationtest"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

type fakeReader struct {
	value any
	err   *common.ServiceError
}

func (f fakeReader) GetMergedConfig(_ context.Context, _ string) (any, *common.ServiceError) {
	return f.value, f.err
}

func testBase() Settings {
	return Settings{
		WalletProviders: &WalletProviders{TrustedCertificates: []string{}},
		KeyAttestation: &KeyAttestation{
			RequiredFor: []string{}, KeyStorage: []string{}, UserAuthentication: []string{},
		},
		PreAuthorizedCode: &PreAuthorizedCode{CodeTTLSeconds: 300, TxCodeLength: 6, TxCodeMaxAttempts: 3},
		StatusList:        &StatusList{Enabled: true, TTLSeconds: 300, MinValiditySeconds: 86400},
	}
}

func TestDecodeRejectsUnknownFields(t *testing.T) {
	h := NewHandler(testBase())
	_, err := h.Decode(json.RawMessage(`{"preAuthorizedCode": {"txCodeRequird": true}}`))
	require.Error(t, err)
	v, err := h.Decode(nil)
	require.NoError(t, err)
	require.Equal(t, Settings{}, v)
}

func TestValidate(t *testing.T) {
	h := NewHandler(testBase())
	ctx := context.Background()
	provider := attestationtest.NewProvider(t)
	valid := []Settings{
		{},
		{PreAuthorizedCode: &PreAuthorizedCode{CodeTTLSeconds: 600, TxCodeRequired: true, TxCodeLength: 8,
			TxCodeMaxAttempts: 5}},
		{WalletProviders: &WalletProviders{TrustedCertificates: []string{provider.CertPEM}},
			KeyAttestation: &KeyAttestation{RequiredFor: []string{"*"}, KeyStorage: []string{"iso_18045_high"}}},
		{StatusList: &StatusList{Enabled: true, TTLSeconds: 60, MinValiditySeconds: 0}},
		{Conformance: &Conformance{}},
		{Conformance: &Conformance{DefaultProfile: "haip"}},
		{PreAuthorizedCode: &PreAuthorizedCode{TxCodeDelivery: TxCodeDelivery{Channel: TxCodeChannelResponse}}},
		{PreAuthorizedCode: &PreAuthorizedCode{TxCodeDelivery: TxCodeDelivery{Channel: TxCodeChannelSMS,
			SMS: TxCodeChannel{SenderID: "s1", UserAttribute: "mobile_number",
				TemplateHandle: "vc-pin"},
			RequireVerifiedRecipient: true}}},
		{PreAuthorizedCode: &PreAuthorizedCode{TxCodeDelivery: TxCodeDelivery{
			Email: TxCodeChannel{SenderID: "m1"}}}},
	}
	for i, s := range valid {
		require.NoErrorf(t, h.Validate(ctx, s, nil, nil), "case %d", i)
	}
	invalidCases := map[string]Settings{
		"bad certificate":   {WalletProviders: &WalletProviders{TrustedCertificates: []string{"not a cert"}}},
		"required, no CA":   {KeyAttestation: &KeyAttestation{RequiredFor: []string{"pid"}}},
		"tx code too short": {PreAuthorizedCode: &PreAuthorizedCode{TxCodeLength: 3}},
		"tx code too long":  {PreAuthorizedCode: &PreAuthorizedCode{TxCodeLength: 13}},
		"attempts":          {PreAuthorizedCode: &PreAuthorizedCode{TxCodeMaxAttempts: 11}},
		"code ttl too long": {PreAuthorizedCode: &PreAuthorizedCode{CodeTTLSeconds: 24*3600 + 1}},
		"negative ttl":      {PreAuthorizedCode: &PreAuthorizedCode{CodeTTLSeconds: -1}},
		"enable at runtime": {StatusList: &StatusList{Enabled: false, TTLSeconds: 60}},
		"zero list ttl":     {StatusList: &StatusList{Enabled: true}},
		"list ttl too long": {StatusList: &StatusList{Enabled: true, TTLSeconds: maxSeconds + 1}},
		"unknown channel": {PreAuthorizedCode: &PreAuthorizedCode{
			TxCodeDelivery: TxCodeDelivery{Channel: "pigeon"}}},
		"sms without sender": {PreAuthorizedCode: &PreAuthorizedCode{
			TxCodeDelivery: TxCodeDelivery{Channel: TxCodeChannelSMS}}},
		"email without sender": {PreAuthorizedCode: &PreAuthorizedCode{
			TxCodeDelivery: TxCodeDelivery{Channel: TxCodeChannelEmail, SMS: TxCodeChannel{SenderID: "s1"}}}},
		"attribute with space": {PreAuthorizedCode: &PreAuthorizedCode{
			TxCodeDelivery: TxCodeDelivery{SMS: TxCodeChannel{UserAttribute: "mobile number"}}}},
		"handle too long": {PreAuthorizedCode: &PreAuthorizedCode{
			TxCodeDelivery: TxCodeDelivery{Email: TxCodeChannel{TemplateHandle: strings.Repeat("h", 129)}}}},
	}
	for name, s := range invalidCases {
		require.ErrorIsf(t, h.Validate(ctx, s, nil, nil), ErrInvalidSettings, name)
	}
	require.Error(t, h.Validate(ctx, "wrong type", nil, nil))
}

// One PEM entry may bundle several certificates: the bound counts certificates, not entries.
func TestValidateBoundsTrustedCertificatesInABundle(t *testing.T) {
	h := NewHandler(testBase())
	ctx := context.Background()
	cert := attestationtest.NewProvider(t).CertPEM
	atBound := strings.Repeat(cert+"\n", maxTrustedCertificates)
	require.NoError(t, h.Validate(ctx, Settings{
		WalletProviders: &WalletProviders{TrustedCertificates: []string{atBound}}}, nil, nil))

	overBound := []string{atBound + cert}
	require.ErrorIs(t, h.Validate(ctx, Settings{
		WalletProviders: &WalletProviders{TrustedCertificates: overBound}}, nil, nil), ErrInvalidSettings)
}

func TestMergeAndReadOnly(t *testing.T) {
	h := NewHandler(testBase())
	writable := Settings{PreAuthorizedCode: &PreAuthorizedCode{CodeTTLSeconds: 120, TxCodeRequired: true}}
	merged := h.Merge(Settings{}, writable).(Settings)
	require.True(t, merged.PreAuthorizedCode.TxCodeRequired)
	require.Equal(t, 120, merged.PreAuthorizedCode.CodeTTLSeconds)
	require.Nil(t, merged.StatusList, "an unset subsection is left to the base, not exported")

	readOnly := Settings{StatusList: &StatusList{Enabled: true, TTLSeconds: 60}}
	merged = h.Merge(readOnly, writable).(Settings)
	require.Equal(t, 60, merged.StatusList.TTLSeconds)
	require.Nil(t, merged.PreAuthorizedCode, "a declarative document wins over the writable layer")
	require.True(t, h.IsReadOnly(readOnly))
	require.False(t, h.IsReadOnly(Settings{}))
	require.Equal(t, testBase(), h.Default(), "the base is what an unset subsection takes")
}

func TestLookup(t *testing.T) {
	t.Cleanup(Reset)
	ctx := context.Background()
	Reset()
	_, ok := Lookup(ctx)
	require.False(t, ok, "not initialized")

	h := NewHandler(testBase())
	value := h.Merge(nil, Settings{PreAuthorizedCode: &PreAuthorizedCode{TxCodeRequired: true, TxCodeLength: 8}})
	Initialize(fakeReader{value: value}, testBase())
	s, ok := Lookup(ctx)
	require.True(t, ok)
	require.True(t, s.PreAuthorizedCode.TxCodeRequired)
	require.Equal(t, 8, s.PreAuthorizedCode.TxCodeLength)

	Initialize(fakeReader{err: &common.ServiceError{Code: "X"}}, testBase())
	s, ok = Lookup(ctx)
	require.True(t, ok)
	require.False(t, s.PreAuthorizedCode.TxCodeRequired, "an unreadable section falls back to the base")
}

func TestWalletProviderAnchors(t *testing.T) {
	t.Cleanup(Reset)
	ctx := context.Background()
	Reset()
	_, ok, err := WalletProviderAnchors(ctx)
	require.False(t, ok)
	require.NoError(t, err)

	provider := attestationtest.NewProvider(t)
	b := testBase()
	b.WalletProviders.TrustedCertificates = []string{provider.CertPEM}
	Initialize(nil, b)
	anchors, ok, err := WalletProviderAnchors(ctx)
	require.True(t, ok)
	require.NoError(t, err)
	require.False(t, anchors.Empty())
	again, _, _ := WalletProviderAnchors(ctx)
	require.Same(t, anchors, again, "the parse is cached")
}

func TestBaseFromReadsTheIssuerRegistrationCertificate(t *testing.T) {
	cfg := &config.Config{}
	cfg.OpenID4VCI.RegistrationCertificate = "a.b.c"

	got := BaseFrom(cfg).RegistrationCertificates
	require.Equal(t, &RegistrationCertificates{IssuerCertificate: "a.b.c"}, got)
}

// The configured value is laid over the base field by field, so a set subsection must write its lists even
// when empty: an absent list would keep the base's instead of emptying it.
func TestMergeWritesSetSubsectionsWhole(t *testing.T) {
	h := NewHandler(testBase())
	merged := h.Merge(Settings{}, Settings{
		WalletProviders:          &WalletProviders{},
		RegistrationCertificates: &RegistrationCertificates{IssuerCertificate: "a.b.c"},
	})
	raw, err := json.Marshal(merged)
	require.NoError(t, err)
	require.JSONEq(t, `{"walletProviders":{"trustedCertificates":[]},
		"registrationCertificates":{"issuerCertificate":"a.b.c"}}`, string(raw))
}

func TestDefaultConformance(t *testing.T) {
	h := NewHandler(testBase())
	require.Error(t, h.Validate(context.Background(), Settings{Conformance: &Conformance{DefaultProfile: "strict"}},
		nil, nil), "an unknown profile is refused")

	require.Equal(t, conformance.Default, Settings{}.DefaultConformance())
	require.Equal(t, conformance.EUDI, Settings{Conformance: &Conformance{DefaultProfile: "eudi"}}.DefaultConformance())

	// A section that sets only the default is a declarative layer, and is laid over the base.
	layer := Settings{Conformance: &Conformance{DefaultProfile: "haip"}}
	require.False(t, layer.isEmpty())
	require.Equal(t, conformance.HAIP, testBase().over(layer).DefaultConformance())
}
