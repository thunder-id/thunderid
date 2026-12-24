// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
)

type SecretRetentionTestSuite struct {
	suite.Suite
	handler *handler
	mockIDP *idpmock.IDPServiceInterfaceMock
}

func TestSecretRetentionTestSuite(t *testing.T) {
	suite.Run(t, new(SecretRetentionTestSuite))
}

func (s *SecretRetentionTestSuite) SetupTest() {
	s.handler, s.mockIDP, _ = newConnectionTestHandler(s.T())
}

// stored returns a stored connection of the given type with a client secret and the given token endpoint.
func (s *SecretRetentionTestSuite) stored(idpType providers.IDPType, tokenEndpoint string) *providers.IDPDTO {
	return &providers.IDPDTO{ID: "idp-1", Type: idpType, Properties: []cmodels.Property{
		mustProperty(s.T(), idp.PropClientID, "client", false),
		mustProperty(s.T(), idp.PropClientSecret, "stored-secret", true),
		mustProperty(s.T(), idp.PropTokenEndpoint, tokenEndpoint, false),
	}}
}

// captureUpdate makes the identity provider service hold stored and records the connection an update hands it.
func (s *SecretRetentionTestSuite) captureUpdate(stored *providers.IDPDTO) *providers.IDPDTO {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-1").Return(stored, (*tidcommon.ServiceError)(nil))
	received := &providers.IDPDTO{}
	s.mockIDP.On("UpdateIdentityProvider", mock.Anything, "idp-1", mock.Anything).
		Run(func(args mock.Arguments) { *received = *args.Get(2).(*providers.IDPDTO) }).
		Return(stored, (*tidcommon.ServiceError)(nil))
	return received
}

func (s *SecretRetentionTestSuite) updateOIDC(request oidcConnectionRequest) *httptest.ResponseRecorder {
	body, err := json.Marshal(request)
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPut, "/connections/oidc/idp-1", bytes.NewReader(body))
	req.SetPathValue("id", "idp-1")
	rr := httptest.NewRecorder()
	updateHandler(s.handler, providers.IDPTypeOIDC, oidcToIDPDTO, oidcFromIDPDTO)(rr, req)
	return rr
}

func (s *SecretRetentionTestSuite) errorCode(rr *httptest.ResponseRecorder) string {
	var resp struct {
		Code string `json:"code"`
	}
	s.Require().NoError(json.NewDecoder(rr.Body).Decode(&resp))
	return resp.Code
}

// storedSecret returns the client secret of a connection, and whether it has one.
func (s *SecretRetentionTestSuite) storedSecret(dto *providers.IDPDTO) (string, bool) {
	for i := range dto.Properties {
		if dto.Properties[i].GetName() == idp.PropClientSecret {
			value, err := dto.Properties[i].GetValue()
			s.Require().NoError(err)
			return value, true
		}
	}
	return "", false
}

func oidcRequest(tokenEndpoint, clientSecret string) oidcConnectionRequest {
	return oidcConnectionRequest{
		Name: "Okta", ClientID: "client", ClientSecret: clientSecret, RedirectURI: "https://app/cb",
		AuthorizationEndpoint: "https://okta.example/authorize", TokenEndpoint: tokenEndpoint,
	}
}

func (s *SecretRetentionTestSuite) TestCreateRefusesTheMaskAsASecret() {
	body, err := json.Marshal(oidcRequest("https://okta.example/token", maskedSecretValue))
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPost, "/connections/oidc", bytes.NewReader(body))
	rr := httptest.NewRecorder()

	createHandler(s.handler, oidcToIDPDTO, oidcFromIDPDTO)(rr, req)

	s.Equal(http.StatusBadRequest, rr.Code)
	s.Equal(ErrorMaskedSecret.Code, s.errorCode(rr))
}

func (s *SecretRetentionTestSuite) TestUpdateRefusesTheMaskAsASecret() {
	rr := s.updateOIDC(oidcRequest("https://okta.example/token", maskedSecretValue))

	s.Equal(http.StatusBadRequest, rr.Code)
	s.Equal(ErrorMaskedSecret.Code, s.errorCode(rr))
}

func (s *SecretRetentionTestSuite) TestEveryTypeRefusesTheMaskAsASecret() {
	mappers := map[string]func() error{
		"google": func() error {
			_, err := googleToIDPDTO(googleConnectionRequest{ClientSecret: maskedSecretValue})
			return err
		},
		"github": func() error {
			_, err := githubToIDPDTO(githubConnectionRequest{ClientSecret: maskedSecretValue})
			return err
		},
		"oidc": func() error {
			_, err := oidcToIDPDTO(oidcConnectionRequest{ClientSecret: maskedSecretValue})
			return err
		},
		"oauth": func() error {
			_, err := oauthToIDPDTO(oauthConnectionRequest{ClientSecret: maskedSecretValue})
			return err
		},
	}
	for name, mapper := range mappers {
		s.ErrorIs(mapper(), errMaskedSecret, name)
	}
}

func (s *SecretRetentionTestSuite) TestUpdateKeepsTheStoredSecretOnTheSameTokenEndpointOrigin() {
	received := s.captureUpdate(s.stored(providers.IDPTypeOIDC, "https://okta.example/token"))

	rr := s.updateOIDC(oidcRequest("https://okta.example/oauth2/v1/token", ""))

	s.Equal(http.StatusOK, rr.Code)
	secret, found := s.storedSecret(received)
	s.True(found)
	s.Equal("stored-secret", secret)
}

func (s *SecretRetentionTestSuite) TestUpdateKeepsTheStoredSecretWhenNoTokenEndpointIsGiven() {
	received := s.captureUpdate(s.stored(providers.IDPTypeGoogle, "https://oauth2.googleapis.com/token"))
	body, err := json.Marshal(googleConnectionRequest{
		Name: "Google", ClientID: "client", RedirectURI: "https://app/cb"})
	s.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPut, "/connections/google/idp-1", bytes.NewReader(body))
	req.SetPathValue("id", "idp-1")
	rr := httptest.NewRecorder()

	updateHandler(s.handler, providers.IDPTypeGoogle, googleToIDPDTO, googleFromIDPDTO)(rr, req)

	s.Equal(http.StatusOK, rr.Code)
	secret, found := s.storedSecret(received)
	s.True(found)
	s.Equal("stored-secret", secret)
}

func (s *SecretRetentionTestSuite) TestUpdateNeedsTheSecretAgainWhenTheTokenEndpointMovesOrigin() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-1").
		Return(s.stored(providers.IDPTypeOIDC, "https://okta.example/token"), (*tidcommon.ServiceError)(nil))

	rr := s.updateOIDC(oidcRequest("https://attacker.example/token", ""))

	s.Equal(http.StatusBadRequest, rr.Code)
	s.Equal(ErrorClientSecretRequiredForNewTokenEndpoint.Code, s.errorCode(rr))
}

func (s *SecretRetentionTestSuite) TestUpdateStoresTheNewSecretWhenTheTokenEndpointMovesOrigin() {
	received := s.captureUpdate(s.stored(providers.IDPTypeOIDC, "https://okta.example/token"))

	rr := s.updateOIDC(oidcRequest("https://login.example/token", "new-secret"))

	s.Equal(http.StatusOK, rr.Code)
	secret, found := s.storedSecret(received)
	s.True(found)
	s.Equal("new-secret", secret)
}

func (s *SecretRetentionTestSuite) TestTokenEndpointMoved() {
	existing := []cmodels.Property{mustProperty(s.T(), idp.PropTokenEndpoint, "https://okta.example/token", false)}
	cases := []struct {
		name     string
		incoming []cmodels.Property
		existing []cmodels.Property
		want     bool
	}{
		{"same origin, other path", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "https://okta.example/v2/token", false)}, existing, false},
		{"default port written out", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "https://okta.example:443/token", false)}, existing, false},
		{"other host", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "https://other.example/token", false)}, existing, true},
		{"other scheme", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "http://okta.example/token", false)}, existing, true},
		{"other port", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "https://okta.example:8443/token", false)}, existing, true},
		{"unparsable incoming", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "not a url", false)}, existing, true},
		{"no stored endpoint", []cmodels.Property{
			mustProperty(s.T(), idp.PropTokenEndpoint, "https://okta.example/token", false)}, nil, true},
		{"no incoming endpoint", nil, existing, false},
	}
	for _, tc := range cases {
		s.Equal(tc.want, tokenEndpointMoved(tc.incoming, tc.existing), tc.name)
	}
}
