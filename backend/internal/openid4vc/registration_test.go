// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/openid4vc/regcert"
	"github.com/thunder-id/thunderid/internal/openid4vc/regcert/regcerttest"
)

func issuerPayload() map[string]interface{} {
	p := regcerttest.VerifierPayload()
	delete(p, "credentials")
	p["entitlements"] = []interface{}{regcert.EntitlementPubEAAProvider}
	p["provides_attestations"] = []interface{}{map[string]interface{}{
		"format": "dc+sd-jwt", "meta": map[string]interface{}{"vct_values": []interface{}{"urn:asgard:student"}},
	}}
	return p
}

func resetRegistrationState() {
	resetAll()
	ResetRegistration()
}

func TestRegistrationCertificatesBlockDecodesAndLayers(t *testing.T) {
	t.Cleanup(resetRegistrationState)
	h := NewHandler(testBase())
	v, err := h.Decode(json.RawMessage(`{"registrationCertificates":{"issuerCertificate":"a.b.c"}}`))
	require.NoError(t, err)
	s := v.(Settings)
	require.Equal(t, "a.b.c", s.RegistrationCertificates.IssuerCertificate)
	require.False(t, s.isEmpty())
	_, err = h.Decode(json.RawMessage(`{"registrationCertificates":{"issuerCertificat":"a.b.c"}}`))
	require.Error(t, err)

	base := testBase()
	base.RegistrationCertificates = &RegistrationCertificates{}
	Initialize(nil, base)
	SetProjectSource(fakeProjects{settings: map[string]Settings{
		"gov": {RegistrationCertificates: &RegistrationCertificates{IssuerCertificate: "a.b.c"}},
	}})
	ctx := context.Background()
	require.Equal(t, "", RegistrationCertificatesFor(ctx, "").IssuerCertificate)
	require.Equal(t, "a.b.c", RegistrationCertificatesFor(ctx, "gov").IssuerCertificate)
}

func TestRegistrationCertificatesForBeforeInitialize(t *testing.T) {
	t.Cleanup(resetRegistrationState)
	require.Equal(t, RegistrationCertificates{}, RegistrationCertificatesFor(context.Background(), "p"))
}

func TestValidateRegistrationCertificates(t *testing.T) {
	t.Cleanup(resetRegistrationState)
	// A data plane: its settings and the issuer's signing certificate are installed.
	Initialize(nil, testBase())
	h := NewHandler(testBase())
	ctx := context.Background()
	registrar := regcerttest.NewRegistrar(t)
	SetIssuerAccessCertificate(regcerttest.NewAccessCertificate(t, regcerttest.Subject))
	SetOfferedCredentials(func(context.Context) []regcert.OfferedCredential {
		return []regcert.OfferedCredential{{ID: "student", Format: "dc+sd-jwt", Type: "urn:asgard:student"},
			{ID: "other", Format: "dc+sd-jwt", Type: "urn:other"}}
	})
	issuer := registrar.Issue(t, issuerPayload(), nil)

	valid := []RegistrationCertificates{
		{},
		// The offered "other" configuration is not registered: a warning, not a refusal. The registrar is not
		// checked: the wallets do.
		{IssuerCertificate: issuer},
	}
	for _, rc := range valid {
		require.NoError(t, h.Validate(ctx, Settings{RegistrationCertificates: &rc}, nil, nil))
	}

	expiredPayload := issuerPayload()
	expiredPayload["iat"] = time.Now().Add(-48 * time.Hour).Unix()
	expiredPayload["exp"] = time.Now().Add(-time.Hour).Unix()
	invalidCases := map[string]RegistrationCertificates{
		"expired":  {IssuerCertificate: registrar.Issue(t, expiredPayload, nil)},
		"verifier": {IssuerCertificate: registrar.Issue(t, regcerttest.VerifierPayload(), nil)},
		"garbage":  {IssuerCertificate: "garbage"},
	}
	for name, rc := range invalidCases {
		err := h.Validate(ctx, Settings{RegistrationCertificates: &rc}, nil, nil)
		require.ErrorIs(t, err, ErrInvalidSettings, name)
	}

	wrongSub := issuerPayload()
	wrongSub["sub"] = "NTRSE-999"
	err := h.Validate(ctx, Settings{RegistrationCertificates: &RegistrationCertificates{
		IssuerCertificate: registrar.Issue(t, wrongSub, nil)}}, nil, nil)
	require.ErrorContains(t, err, "subject")
}

func TestIssuerCertificateBeforeTheIssuerIsInstalled(t *testing.T) {
	t.Cleanup(resetRegistrationState)
	ResetRegistration()
	h := NewHandler(testBase())
	registrar := regcerttest.NewRegistrar(t)
	// Without the issuer's signing certificate, as while the server starts, only the token is checked: an
	// untrusted certificate passes and the issuer checks it in full later.
	untrusted := RegistrationCertificates{IssuerCertificate: registrar.Issue(t, issuerPayload(), nil)}
	require.NoError(t, h.Validate(context.Background(), Settings{RegistrationCertificates: &untrusted}, nil, nil))

	garbage := RegistrationCertificates{IssuerCertificate: "garbage"}
	err := h.Validate(context.Background(), Settings{RegistrationCertificates: &garbage}, nil, nil)
	require.ErrorIs(t, err, ErrInvalidSettings)
}
