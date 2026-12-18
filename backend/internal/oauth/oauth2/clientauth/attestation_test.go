// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package clientauth

import (
	"crypto/ecdsa"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/actorprovider"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation"
	"github.com/thunder-id/thunderid/internal/system/jose/attestation/attestationtest"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/jtimock"
)

const walletClientID = "eudi-wallet"

type ClientAttestationTestSuite struct {
	suite.Suite
	inbound  *inboundclientmock.InboundClientServiceInterfaceMock
	jtiStore *jtimock.JTIStoreInterfaceMock
	provider *attestationtest.Provider
	instance *ecdsa.PrivateKey
	cfg      engineconfig.ClientAssertionConfig
}

func TestClientAttestationTestSuite(t *testing.T) {
	suite.Run(t, new(ClientAttestationTestSuite))
}

func (s *ClientAttestationTestSuite) SetupTest() {
	s.inbound = inboundclientmock.NewInboundClientServiceInterfaceMock(s.T())
	s.jtiStore = jtimock.NewJTIStoreInterfaceMock(s.T())
	s.provider = attestationtest.NewProvider(s.T())
	s.instance = attestationtest.NewKey(s.T())
	s.cfg = engineconfig.ClientAssertionConfig{
		Attestation: engineconfig.ClientAttestationConfig{TrustedCertificates: []string{s.provider.CertPEM}},
	}
}

func (s *ClientAttestationTestSuite) client(method providers.TokenEndpointAuthMethod) {
	s.inbound.On("GetOAuthClientByClientID", mock.Anything, walletClientID).Return(&providers.OAuthClient{
		ClientID: walletClientID, TokenEndpointAuthMethod: method,
		GrantTypes: []providers.GrantType{providers.GrantTypeAuthorizationCode},
	}, nil).Once()
}

func (s *ClientAttestationTestSuite) request(form url.Values, wia, pop string) *http.Request {
	req, _ := http.NewRequest("POST", "/oauth2/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if wia != "" {
		req.Header.Set(attestation.HeaderClientAttestation, wia)
	}
	if pop != "" {
		req.Header.Set(attestation.HeaderClientAttestationPoP, pop)
	}
	_ = req.ParseForm()
	return req
}

func (s *ClientAttestationTestSuite) authenticate(req *http.Request) (*OAuthClientInfo, *authError) {
	actors := actorprovider.Initialize(s.inbound, entityprovidermock.NewEntityProviderInterfaceMock(s.T()),
		noopAuthnMgr(), nil, nil, nil)
	return authenticate(req.Context(), req, actors, managermock.NewAuthnProviderManagerMock(s.T()), nil,
		jwtmock.NewJWTServiceInterfaceMock(s.T()), s.jtiStore, testIssuer, s.cfg, testJWTLeeway)
}

func (s *ClientAttestationTestSuite) headers() (string, string) {
	wia := s.provider.ClientAttestation(s.T(), walletClientID, &s.instance.PublicKey, time.Now().Add(time.Hour))
	pop := attestationtest.PoP(s.T(), s.instance, walletClientID, testIssuer, "pop-1", time.Now())
	return wia, pop
}

func (s *ClientAttestationTestSuite) TestAuthenticatesAttestedWallet() {
	s.client(providers.TokenEndpointAuthMethodAttestJWTClientAuth)
	s.jtiStore.EXPECT().RecordJTI(mock.Anything, attestationJTINamespace, walletClientID+":pop-1", mock.Anything).
		Return(true, nil).Once()
	wia, pop := s.headers()

	info, authErr := s.authenticate(s.request(url.Values{"client_id": {walletClientID}}, wia, pop))
	s.Require().Nil(authErr)
	s.Equal(walletClientID, info.ClientID)
}

func (s *ClientAttestationTestSuite) TestRefusesReplayedPoP() {
	s.client(providers.TokenEndpointAuthMethodAttestJWTClientAuth)
	s.jtiStore.EXPECT().RecordJTI(mock.Anything, attestationJTINamespace, mock.Anything, mock.Anything).
		Return(false, nil).Once()
	wia, pop := s.headers()

	_, authErr := s.authenticate(s.request(url.Values{}, wia, pop))
	s.Equal(errInvalidClientAttestation, authErr)
}

func (s *ClientAttestationTestSuite) TestRefusesUntrustedProvider() {
	s.client(providers.TokenEndpointAuthMethodAttestJWTClientAuth)
	stranger := attestationtest.NewProvider(s.T())
	wia := stranger.ClientAttestation(s.T(), walletClientID, &s.instance.PublicKey, time.Now().Add(time.Hour))
	pop := attestationtest.PoP(s.T(), s.instance, walletClientID, testIssuer, "pop-1", time.Now())

	_, authErr := s.authenticate(s.request(url.Values{}, wia, pop))
	s.Equal(errInvalidClientAttestation, authErr)
}

func (s *ClientAttestationTestSuite) TestRefusesMissingPoP() {
	s.client(providers.TokenEndpointAuthMethodAttestJWTClientAuth)
	wia, _ := s.headers()
	_, authErr := s.authenticate(s.request(url.Values{}, wia, ""))
	s.Equal(errInvalidClientAttestation, authErr)
}

func (s *ClientAttestationTestSuite) TestRefusesAnotherClientID() {
	wia, pop := s.headers()
	_, authErr := s.authenticate(s.request(url.Values{"client_id": {"someone-else"}}, wia, pop))
	s.Equal(errClientIDMismatch, authErr)
}

func (s *ClientAttestationTestSuite) TestRefusesAttestationWithASecret() {
	wia, pop := s.headers()
	_, authErr := s.authenticate(s.request(url.Values{"client_id": {walletClientID}, "client_secret": {"x"}},
		wia, pop))
	s.Equal(errMultipleAuthMethods, authErr)
}

// A public wallet client keeps working when its wallet sends an attestation it was not registered for.
func (s *ClientAttestationTestSuite) TestPublicClientIgnoresAttestation() {
	s.client(providers.TokenEndpointAuthMethodNone)
	wia, pop := s.headers()
	info, authErr := s.authenticate(s.request(url.Values{"client_id": {walletClientID}}, wia, pop))
	s.Require().Nil(authErr)
	s.Equal(walletClientID, info.ClientID)
}

// A client registered for attestation cannot authenticate without one.
func (s *ClientAttestationTestSuite) TestAttestedClientRequiresAttestation() {
	s.client(providers.TokenEndpointAuthMethodAttestJWTClientAuth)
	_, authErr := s.authenticate(s.request(url.Values{"client_id": {walletClientID}}, "", ""))
	s.Equal(errClientAuthRequired, authErr)
}
