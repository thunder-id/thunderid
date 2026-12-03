// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package extensionauth

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/authn/common"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/connection/httpconnection"
	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/idpprovidermock"
)

const (
	testConnectionID = "conn-1"
	testCryptoKey    = "0579f866ac7c9273580d0ff163fa01a7b2401a7ff3ddc3e3b14ae3136fa6025e"
)

type ExtensionAuthnServiceTestSuite struct {
	suite.Suite
	idpService *idpprovidermock.IDPProviderMock
	service    ExtensionAuthnServiceInterface
}

func TestExtensionAuthnServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ExtensionAuthnServiceTestSuite))
}

// SetupSuite wires the config crypto provider, so a secret property in a test connection can be encrypted.
func (s *ExtensionAuthnServiceTestSuite) SetupSuite() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{
		Crypto: config.CryptoConfig{Encryption: engineconfig.EncryptionConfig{Key: testCryptoKey}},
	}))
	_, cfgCryptoSvc, err := defaultkm.Initialize(nil)
	s.Require().NoError(err)
	cmodels.SetConfigCryptoProvider(cfgCryptoSvc)
	config.ResetServerRuntime()
}

func (s *ExtensionAuthnServiceTestSuite) SetupTest() {
	s.idpService = idpprovidermock.NewIDPProviderMock(s.T())
	s.service = Initialize(s.idpService)
}

func (s *ExtensionAuthnServiceTestSuite) property(name, value string) cmodels.Property {
	prop, err := cmodels.NewProperty(name, value, false)
	s.Require().NoError(err)
	return *prop
}

func (s *ExtensionAuthnServiceTestSuite) expectConnection(props ...cmodels.Property) {
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testConnectionID).
		Return(&providers.IDPDTO{ID: testConnectionID, Type: providers.IDPTypeExtensionAuthentication,
			Properties: props}, nil)
}

func (s *ExtensionAuthnServiceTestSuite) authentication(authType outboundauth.Type,
	fields map[string]string) []cmodels.Property {
	props, err := outboundauth.ToProperties(outboundauth.Config{Type: authType, Properties: fields})
	s.Require().NoError(err)
	return props
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedConnectionCarriesEndpointTimeoutAndCredential() {
	s.expectConnection(append(s.authentication(outboundauth.TypeBasic, map[string]string{
		outboundauth.FieldBasicUsername: "svc", outboundauth.FieldBasicPassword: "s3cret"}),
		s.property(idp.PropEndpointURL, "https://auth.example.com/verify"),
		s.property(idp.PropTimeoutMS, "2500"))...)

	resolved, svcErr := s.service.GetResolvedConnection(context.Background(), testConnectionID)

	s.Require().Nil(svcErr)
	s.Equal("https://auth.example.com/verify", resolved.URL)
	s.Equal(2500*time.Millisecond, resolved.Timeout)
	request := &http.Request{Header: resolved.Headers}
	username, password, ok := request.BasicAuth()
	s.True(ok)
	s.Equal("svc", username)
	s.Equal("s3cret", password)
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedConnectionRefusesACredentialOverPlainHTTP() {
	s.expectConnection(append(s.authentication(outboundauth.TypeBasic, map[string]string{
		outboundauth.FieldBasicUsername: "svc", outboundauth.FieldBasicPassword: "s3cret"}),
		s.property(idp.PropEndpointURL, "http://auth.example.com/verify"))...)

	resolved, svcErr := s.service.GetResolvedConnection(context.Background(), testConnectionID)

	s.Nil(resolved)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedConnectionDefaultsTheTimeoutAndSendsNoCredential() {
	s.expectConnection(s.property(idp.PropEndpointURL, "https://auth.example.com/verify"))

	resolved, svcErr := s.service.GetResolvedConnection(context.Background(), testConnectionID)

	s.Require().Nil(svcErr)
	s.Equal(10*time.Second, resolved.Timeout)
	s.Empty(resolved.Headers.Get("Authorization"))
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedConnectionRefusesWhatIsNotAnAuthenticationEndpoint() {
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testConnectionID).
		Return(&providers.IDPDTO{ID: testConnectionID, Type: providers.IDPTypeGoogle}, nil)

	resolved, svcErr := s.service.GetResolvedConnection(context.Background(), testConnectionID)

	s.Nil(resolved)
	s.Equal(httpconnection.ErrorNotFound.Code, svcErr.Code)
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedConnectionReportsMissingAndFailedLookups() {
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, "missing").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "IDP-1003"})
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, "broken").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "IDP-5000"})

	_, svcErr := s.service.GetResolvedConnection(context.Background(), "missing")
	s.Equal(httpconnection.ErrorNotFound.Code, svcErr.Code)
	_, svcErr = s.service.GetResolvedConnection(context.Background(), "broken")
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ExtensionAuthnServiceTestSuite) TestAuthenticateBuildsTheResultThroughTheFederatedPath() {
	s.expectConnection(s.property(idp.PropEndpointURL, "https://auth.example.com/verify"))
	claims := map[string]interface{}{"email": "alice@example.com"}

	result, svcErr := s.service.Authenticate(context.Background(), &common.ExtensionVerifiedCredential{
		ConnectionID: testConnectionID, Subject: "ext-42", Claims: claims})

	s.Require().Nil(svcErr)
	s.Equal(testConnectionID, result.Token[authnprovidercm.UserAttributeFederatedIdpID])
	s.Equal("ext-42", result.Token[authnprovidercm.ClaimSub])
	s.Equal("alice@example.com", result.AuthenticatedClaims["email"])
}

func (s *ExtensionAuthnServiceTestSuite) authenticateWith(config *providers.AttributeConfiguration,
	claims map[string]interface{}) *common.AuthnResult {
	connection := &providers.IDPDTO{ID: testConnectionID, Type: providers.IDPTypeExtensionAuthentication,
		AttributeConfiguration: config}
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testConnectionID).Return(connection, nil)

	result, svcErr := s.service.Authenticate(context.Background(), &common.ExtensionVerifiedCredential{
		ConnectionID: testConnectionID, Subject: "ext-42", Claims: claims})
	s.Require().Nil(svcErr)
	return result
}

func (s *ExtensionAuthnServiceTestSuite) TestAuthenticateLinksOnUsernameWhenNoLinkingIsConfigured() {
	for name, config := range map[string]*providers.AttributeConfiguration{
		"no attribute configuration": nil,
		"no account linking":         {},
		"empty account linking":      {AccountLinking: &providers.AccountLinking{}},
	} {
		s.Run(name, func() {
			s.SetupTest()
			result := s.authenticateWith(config, map[string]interface{}{"username": "alice"})

			s.Equal([]map[string]interface{}{{"username": "alice"}},
				result.Token[authnprovidercm.AccountLinkingFiltersKey])
			if config != nil {
				s.True(config.AccountLinking == nil || len(config.AccountLinking.Attributes) == 0,
					"the stored connection is not changed")
			}
		})
	}
}

func (s *ExtensionAuthnServiceTestSuite) TestAuthenticateDoesNotFallBackToUsernameWhenLinkingIsConfigured() {
	config := &providers.AttributeConfiguration{
		AccountLinking: &providers.AccountLinking{Attributes: []string{"email"}}}

	result := s.authenticateWith(config, map[string]interface{}{"username": "admin"})

	s.NotContains(result.Token, authnprovidercm.AccountLinkingFiltersKey)
	s.Equal([]string{"email"}, config.AccountLinking.Attributes)
}

func (s *ExtensionAuthnServiceTestSuite) TestAuthenticateLinksOnTheConfiguredAttributes() {
	config := &providers.AttributeConfiguration{
		AccountLinking: &providers.AccountLinking{Attributes: []string{"email"}}}

	result := s.authenticateWith(config,
		map[string]interface{}{"username": "admin", "email": "alice@example.com"})

	s.Equal([]map[string]interface{}{{"email": "alice@example.com"}},
		result.Token[authnprovidercm.AccountLinkingFiltersKey])
}

func (s *ExtensionAuthnServiceTestSuite) TestAuthenticateRefusesAnIncompleteCredential() {
	for _, credential := range []*common.ExtensionVerifiedCredential{
		nil,
		{Subject: "ext-42"},
		{ConnectionID: testConnectionID, Subject: " "},
	} {
		result, svcErr := s.service.Authenticate(context.Background(), credential)

		s.Nil(result)
		s.NotNil(svcErr)
	}
}

func (s *ExtensionAuthnServiceTestSuite) expectFederationConnection(props ...cmodels.Property) {
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, testConnectionID).
		Return(&providers.IDPDTO{ID: testConnectionID, Type: providers.IDPTypeExtensionFederation,
			Properties: props}, nil)
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedFederationConnectionCarriesBothEndpointsAndTheCredential() {
	s.expectFederationConnection(append(s.authentication(outboundauth.TypeBasic, map[string]string{
		outboundauth.FieldBasicUsername: "svc", outboundauth.FieldBasicPassword: "s3cret"}),
		s.property(idp.PropInitiateURL, "https://directory.example.com/start"),
		s.property(idp.PropEndpointURL, "https://directory.example.com/authenticate"),
		s.property(idp.PropTimeoutMS, "2500"))...)

	resolved, svcErr := s.service.GetResolvedFederationConnection(context.Background(), testConnectionID)

	s.Require().Nil(svcErr)
	s.Equal("https://directory.example.com/start", resolved.Initiate.URL)
	s.Equal("https://directory.example.com/authenticate", resolved.Authenticate.URL)
	for _, endpoint := range []*httpconnection.ResolvedHTTPConnection{resolved.Initiate, resolved.Authenticate} {
		s.Equal(2500*time.Millisecond, endpoint.Timeout)
		username, password, ok := (&http.Request{Header: endpoint.Headers}).BasicAuth()
		s.True(ok)
		s.Equal("svc", username)
		s.Equal("s3cret", password)
	}
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedFederationConnectionRefusesACredentialOverPlainHTTPOnEitherURL() {
	cases := map[string][2]string{
		"initiate": {"http://directory.example.com/start", "https://directory.example.com/authenticate"},
		"url":      {"https://directory.example.com/start", "http://directory.example.com/authenticate"},
	}
	for name, urls := range cases {
		s.Run(name, func() {
			idpService := idpprovidermock.NewIDPProviderMock(s.T())
			service := Initialize(idpService)
			props := append(s.authentication(outboundauth.TypeBasic, map[string]string{
				outboundauth.FieldBasicUsername: "svc", outboundauth.FieldBasicPassword: "s3cret"}),
				s.property(idp.PropInitiateURL, urls[0]), s.property(idp.PropEndpointURL, urls[1]))
			idpService.EXPECT().GetIdentityProvider(mock.Anything, testConnectionID).
				Return(&providers.IDPDTO{ID: testConnectionID, Type: providers.IDPTypeExtensionFederation,
					Properties: props}, nil)

			resolved, svcErr := service.GetResolvedFederationConnection(context.Background(), testConnectionID)

			s.Nil(resolved)
			s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedFederationConnectionNeedsBothURLs() {
	s.expectFederationConnection(s.property(idp.PropEndpointURL, "https://directory.example.com/authenticate"))

	resolved, svcErr := s.service.GetResolvedFederationConnection(context.Background(), testConnectionID)

	s.Nil(resolved)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ExtensionAuthnServiceTestSuite) TestEachKindOfConnectionIsRefusedAsTheOther() {
	s.expectConnection(s.property(idp.PropEndpointURL, "https://auth.example.com/verify"))
	_, svcErr := s.service.GetResolvedFederationConnection(context.Background(), testConnectionID)
	s.Equal(httpconnection.ErrorNotFound.Code, svcErr.Code)

	idpService := idpprovidermock.NewIDPProviderMock(s.T())
	service := Initialize(idpService)
	idpService.EXPECT().GetIdentityProvider(mock.Anything, testConnectionID).
		Return(&providers.IDPDTO{ID: testConnectionID, Type: providers.IDPTypeExtensionFederation}, nil)
	_, svcErr = service.GetResolvedConnection(context.Background(), testConnectionID)
	s.Equal(httpconnection.ErrorNotFound.Code, svcErr.Code)
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedFederationConnectionReportsMissingAndFailedLookups() {
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, "missing").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "IDP-1003"})
	s.idpService.EXPECT().GetIdentityProvider(mock.Anything, "broken").
		Return(nil, &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "IDP-5000"})

	_, svcErr := s.service.GetResolvedFederationConnection(context.Background(), "missing")
	s.Equal(httpconnection.ErrorNotFound.Code, svcErr.Code)
	_, svcErr = s.service.GetResolvedFederationConnection(context.Background(), "broken")
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *ExtensionAuthnServiceTestSuite) TestAuthenticateAcceptsAnIdentityVerifiedThroughAFederationConnection() {
	s.expectFederationConnection(s.property(idp.PropEndpointURL, "https://directory.example.com/authenticate"))
	claims := map[string]interface{}{"email": "alice@example.com"}

	result, svcErr := s.service.Authenticate(context.Background(), &common.ExtensionVerifiedCredential{
		ConnectionID: testConnectionID, Subject: "ext-42", Claims: claims})

	s.Require().Nil(svcErr)
	s.Equal("ext-42", result.Token[authnprovidercm.ClaimSub])
}

func (s *ExtensionAuthnServiceTestSuite) TestResolvedFederationConnectionWithoutAuthenticationSendsNoCredential() {
	s.expectFederationConnection(append(s.authentication(outboundauth.TypeNone, nil),
		s.property(idp.PropInitiateURL, "http://directory.example.com/start"),
		s.property(idp.PropEndpointURL, "http://directory.example.com/authenticate"))...)

	resolved, svcErr := s.service.GetResolvedFederationConnection(context.Background(), testConnectionID)

	s.Require().Nil(svcErr)
	s.Empty(resolved.Initiate.Headers.Get("Authorization"))
	s.Empty(resolved.Authenticate.Headers.Get("Authorization"))
	s.Equal(10*time.Second, resolved.Initiate.Timeout)
}
