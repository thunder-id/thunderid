// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package clientauth

import (
	"context"
	"net/url"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/openid4vc"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation/attestationtest"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

type projectSource map[string]openid4vc.Settings

func (p projectSource) ProjectSettings(_ context.Context, projectID string) (openid4vc.Settings, bool, error) {
	s, ok := p[projectID]
	return s, ok, nil
}

type ouProjects map[string]string

func (o ouProjects) ProjectOfOU(_ context.Context, ouID string) (string, error) {
	return o[ouID], nil
}

// installProject makes the deployment trust s.provider and the project gov, owner of ou-gov, trust only
// its own provider, which it returns.
func (s *ClientAttestationTestSuite) installProject() *attestationtest.Provider {
	gov := attestationtest.NewProvider(s.T())
	openid4vc.Initialize(nil, openid4vc.Settings{
		WalletProviders: &openid4vc.WalletProviders{TrustedCertificates: []string{s.provider.CertPEM}},
		KeyAttestation:  &openid4vc.KeyAttestation{}, PreAuthorizedCode: &openid4vc.PreAuthorizedCode{},
		StatusList: &openid4vc.StatusList{},
	})
	openid4vc.SetProjectSource(projectSource{"gov": {
		WalletProviders: &openid4vc.WalletProviders{TrustedCertificates: []string{gov.CertPEM}},
	}})
	openid4vc.SetOUProjectResolver(ouProjects{"ou-gov": "gov"})
	s.T().Cleanup(func() {
		openid4vc.Reset()
		openid4vc.ResetProjects()
	})
	s.inbound.On("GetOAuthClientByClientID", mock.Anything, walletClientID).Return(&providers.OAuthClient{
		ClientID: walletClientID, OUID: "ou-gov",
		TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodAttestJWTClientAuth,
		GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
	}, nil).Once()
	return gov
}

// A wallet client of a project is attested by the providers that project trusts.
func (s *ClientAttestationTestSuite) TestProjectWalletTrustsItsProjectsProvider() {
	gov := s.installProject()
	s.jtiStore.EXPECT().RecordJTI(mock.Anything, attestationJTINamespace, walletClientID+":pop-1", mock.Anything).
		Return(true, nil).Once()
	wia := gov.ClientAttestation(s.T(), walletClientID, &s.instance.PublicKey, time.Now().Add(time.Hour))
	pop := attestationtest.PoP(s.T(), s.instance, walletClientID, testIssuer, "pop-1", time.Now())

	info, authErr := s.authenticate(s.request(url.Values{"client_id": {walletClientID}}, wia, pop))
	s.Require().Nil(authErr)
	s.Equal(walletClientID, info.ClientID)
}

// The project's list replaces the deployment's: a provider only the deployment trusts is refused.
func (s *ClientAttestationTestSuite) TestProjectWalletRefusesTheDeploymentsProvider() {
	s.installProject()
	wia, pop := s.headers()

	_, authErr := s.authenticate(s.request(url.Values{}, wia, pop))
	s.Equal(errInvalidClientAttestation, authErr)
}
