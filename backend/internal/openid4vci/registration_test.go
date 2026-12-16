// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package openid4vci

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/openid4vc/regcert"
	"github.com/thunder-id/thunderid/internal/openid4vc/regcert/regcerttest"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/vc/credential"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/vc/credentialmock"
)

func TestMetadataPublishesTheIssuerRegistrationCertificate(t *testing.T) {
	t.Cleanup(func() { openid4vc.Reset(); openid4vc.ResetRegistration() })
	registrar := regcerttest.NewRegistrar(t)
	payload := regcerttest.VerifierPayload()
	payload["entitlements"] = []interface{}{regcert.EntitlementPubEAAProvider}
	payload["provides_attestations"] = []interface{}{map[string]interface{}{
		"format": "dc+sd-jwt", "meta": map[string]interface{}{"vct_values": []interface{}{"v"}},
	}}
	cert := registrar.Issue(t, payload, nil)

	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(t)
	creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).
		Return([]credential.CredentialConfigurationDTO{{Handle: "h", VCT: "v"}, {Handle: "x", VCT: "unregistered"}},
			nil)
	svc := &openid4vciService{cfg: serviceConfig{CredentialIssuer: testIssuer, BaseURL: "https://i"}, creds: creds}

	// Without the setting the metadata has no certificate.
	md := svc.GetMetadata(context.Background())
	require.NotContains(t, md, registrationCertificateParameter)

	base := openid4vc.BaseFrom(&config.Config{})
	base.RegistrationCertificates = &openid4vc.RegistrationCertificates{IssuerCertificate: cert}
	openid4vc.Initialize(nil, base)
	md = svc.GetMetadata(context.Background())
	require.Equal(t, cert, md[registrationCertificateParameter])
	key := svc.registration.key
	require.NotEmpty(t, key)
	// The same certificate and configurations are not checked again.
	md = svc.GetMetadata(context.Background())
	require.Equal(t, cert, md[registrationCertificateParameter])
	require.Equal(t, key, svc.registration.key)
}

func TestRegisteredOfferings(t *testing.T) {
	creds := credentialmock.NewCredentialConfigurationServiceInterfaceMock(t)
	creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).
		Return([]credential.CredentialConfigurationDTO{{Handle: "h", VCT: "v"},
			{Handle: "m", VCT: "org.iso.18013.5.1.mDL", Format: "mso_mdoc"}}, nil).Once()
	require.Equal(t, []regcert.OfferedCredential{
		{ID: "h", Format: credential.DefaultCredentialFormat, Type: "v"},
		{ID: "m", Format: "mso_mdoc", Type: "org.iso.18013.5.1.mDL"},
	}, registeredOfferings(context.Background(), creds))

	creds.EXPECT().ListCredentialConfigurations(inRuntimeContext).
		Return(nil, &tidcommon.ServiceError{Code: "boom"}).Once()
	require.Nil(t, registeredOfferings(context.Background(), creds))
}
