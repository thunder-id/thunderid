// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/outboundauth"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	testInitiateURL     = "https://directory.example.com/start"
	testAuthenticateURL = "https://directory.example.com/authenticate"
	testFederationID    = "f-1"
)

type ExtensionFederationMappingTestSuite struct {
	suite.Suite
}

func TestExtensionFederationMappingSuite(t *testing.T) {
	suite.Run(t, new(ExtensionFederationMappingTestSuite))
}

func (s *ExtensionFederationMappingTestSuite) SetupTest() {
	initConfigWithTestCryptoKey(s.T())
	s.T().Cleanup(config.ResetServerRuntime)
}

func (s *ExtensionFederationMappingTestSuite) properties(initiateURL, url string,
	auth *outboundauth.Authentication) []cmodels.Property {
	dto, err := extensionFederationToIDPDTO(extensionFederationConnectionRequest{
		Name: "Partner directory", InitiateURL: initiateURL, URL: url, Authentication: auth})
	s.Require().NoError(err)
	return dto.Properties
}

func (s *ExtensionFederationMappingTestSuite) TestRequestRoundTripsWithPasswordMasked() {
	dto, err := extensionFederationToIDPDTO(extensionFederationConnectionRequest{
		Name: "Partner directory", Description: "Federated", OUID: "ou-1", InitiateURL: testInitiateURL,
		URL: testAuthenticateURL, TimeoutMS: 5000, Authentication: basicAuthRequest("svc", "s3cret"),
		AttributeConfiguration: &providers.AttributeConfiguration{
			AccountLinking: &providers.AccountLinking{Attributes: []string{"username"}}}})
	s.Require().NoError(err)
	s.Equal(providers.IDPTypeExtensionFederation, dto.Type)
	s.Equal(testInitiateURL, idp.GetPropertyValue(dto.Properties, idp.PropInitiateURL))
	s.Equal(testAuthenticateURL, idp.GetPropertyValue(dto.Properties, idp.PropEndpointURL))

	response, err := extensionFederationFromIDPDTO(*dto)
	s.Require().NoError(err)
	s.Equal(customIdentityProviderVendorName, response.Type)
	s.Equal("Partner directory", response.Name)
	s.Equal("Federated", response.Description)
	s.Equal("ou-1", response.OUID)
	s.Equal(testInitiateURL, response.InitiateURL)
	s.Equal(testAuthenticateURL, response.URL)
	s.Equal(5000, response.TimeoutMS)
	s.Equal(string(outboundauth.TypeBasic), response.Authentication.Type)
	s.Equal("svc", response.Authentication.Properties[outboundauth.FieldBasicUsername])
	s.Equal(maskedSecretValue, response.Authentication.Properties[outboundauth.FieldBasicPassword])
	s.Equal([]string{"username"}, response.AttributeConfiguration.AccountLinking.Attributes)
}

func (s *ExtensionFederationMappingTestSuite) TestMissingAuthenticationReadsAsNone() {
	dto, err := extensionFederationToIDPDTO(extensionFederationConnectionRequest{
		Name: "Partner directory", InitiateURL: testInitiateURL, URL: testAuthenticateURL})
	s.Require().NoError(err)

	response, err := extensionFederationFromIDPDTO(*dto)
	s.Require().NoError(err)
	s.Equal(string(outboundauth.TypeNone), response.Authentication.Type)
	s.Zero(response.TimeoutMS)
}

func (s *ExtensionFederationMappingTestSuite) TestAMethodOutsideTheSharedListIsRefused() {
	for _, authType := range []outboundauth.Type{outboundauth.TypeBearer, outboundauth.TypeAPIKey, "kerberos"} {
		_, err := extensionFederationToIDPDTO(extensionFederationConnectionRequest{
			Name: "Partner directory", InitiateURL: testInitiateURL, URL: testAuthenticateURL,
			Authentication: &outboundauth.Authentication{Type: string(authType)}})
		s.ErrorIs(err, errUnsupportedAuthenticationType, string(authType))
	}
}

func (s *ExtensionFederationMappingTestSuite) TestUpdateKeepsAnOmittedPasswordWhileBothOriginsAreUnchanged() {
	stored := s.properties(testInitiateURL, testAuthenticateURL, basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://directory.example.com/begin",
		"https://directory.example.com/authenticate-next",
		basicAuthRequest("svc", ""))

	resolved, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().Nil(svcErr)
	config, err := outboundauth.FromProperties(resolved)
	s.Require().NoError(err)
	s.Equal("s3cret", config.Get(outboundauth.FieldBasicPassword))
	s.Equal("https://directory.example.com/begin", idp.GetPropertyValue(resolved, idp.PropInitiateURL))
	s.Equal("https://directory.example.com/authenticate-next", idp.GetPropertyValue(resolved, idp.PropEndpointURL))
}

func (s *ExtensionFederationMappingTestSuite) TestUpdateRequiresTheSecretAgainWhenEitherOriginChanges() {
	stored := s.properties(testInitiateURL, testAuthenticateURL, basicAuthRequest("svc", "s3cret"))
	cases := map[string][2]string{
		"initiate": {"https://other.example.net/start", testAuthenticateURL},
		"url":      {testInitiateURL, "https://other.example.net/authenticate"},
		"both":     {"https://other.example.net/start", "https://other.example.net/authenticate"},
		"scheme":   {"http://directory.example.com/start", "http://directory.example.com/authenticate"},
		"port":     {"https://directory.example.com:8443/start", "https://directory.example.com:8443/authenticate"},
	}
	for name, urls := range cases {
		s.Run(name, func() {
			update := s.properties(urls[0], urls[1], basicAuthRequest("svc", ""))

			_, svcErr := keepStoredExtensionAuthentication(update, stored)

			s.Require().NotNil(svcErr)
			s.Equal(idp.ErrorInvalidIDPProperty.Code, svcErr.Code)
		})
	}
}

func (s *ExtensionFederationMappingTestSuite) TestUpdateRequiresTheSecretAgainWhenTheUsernameChanges() {
	stored := s.properties(testInitiateURL, testAuthenticateURL, basicAuthRequest("svc", "s3cret"))
	update := s.properties(testInitiateURL, testAuthenticateURL, basicAuthRequest("someone-else", ""))

	_, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().NotNil(svcErr)
}

func (s *ExtensionFederationMappingTestSuite) TestUpdateAcceptsANewPasswordForAnotherOrigin() {
	stored := s.properties(testInitiateURL, testAuthenticateURL, basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://other.example.com/start", "https://other.example.com/authenticate",
		basicAuthRequest("svc", "fresh"))

	resolved, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().Nil(svcErr)
	config, err := outboundauth.FromProperties(resolved)
	s.Require().NoError(err)
	s.Equal("fresh", config.Get(outboundauth.FieldBasicPassword))
}

func (s *ExtensionFederationMappingTestSuite) TestUpdateToNoAuthenticationDropsTheStoredCredential() {
	stored := s.properties(testInitiateURL, testAuthenticateURL, basicAuthRequest("svc", "s3cret"))
	update := s.properties(testInitiateURL, testAuthenticateURL, nil)

	resolved, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().Nil(svcErr)
	config, err := outboundauth.FromProperties(resolved)
	s.Require().NoError(err)
	s.Equal(outboundauth.TypeNone, config.Type)
	s.Empty(config.Get(outboundauth.FieldBasicPassword))
}
