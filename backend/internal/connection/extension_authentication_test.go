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
	"github.com/thunder-id/thunderid/internal/system/outboundauth/httpauth"
	"github.com/thunder-id/thunderid/internal/system/outboundauth/smtpauth"
)

type ExtensionAuthenticationMappingTestSuite struct {
	suite.Suite
}

func TestExtensionAuthenticationMappingSuite(t *testing.T) {
	suite.Run(t, new(ExtensionAuthenticationMappingTestSuite))
}

func (s *ExtensionAuthenticationMappingTestSuite) SetupTest() {
	initConfigWithTestCryptoKey(s.T())
	s.T().Cleanup(config.ResetServerRuntime)
}

func (s *ExtensionAuthenticationMappingTestSuite) properties(url string,
	auth *outboundauth.Authentication) []cmodels.Property {
	dto, err := extensionAuthenticationToIDPDTO(extensionAuthenticationConnectionRequest{
		Name: "Partner sign-in", URL: url, Authentication: auth})
	s.Require().NoError(err)
	return dto.Properties
}

func (s *ExtensionAuthenticationMappingTestSuite) TestRequestRoundTripsWithPasswordMasked() {
	dto, err := extensionAuthenticationToIDPDTO(extensionAuthenticationConnectionRequest{
		Name: "Partner sign-in", URL: "https://auth.example.com/verify", TimeoutMS: 5000,
		Authentication: basicAuthRequest("svc", "s3cret")})
	s.Require().NoError(err)

	response, err := extensionAuthenticationFromIDPDTO(*dto)
	s.Require().NoError(err)
	s.Equal(authenticationEndpointVendorName, response.Type)
	s.Equal("https://auth.example.com/verify", response.URL)
	s.Equal(5000, response.TimeoutMS)
	s.Equal(string(outboundauth.TypeBasic), response.Authentication.Type)
	s.Equal("svc", response.Authentication.Properties[outboundauth.FieldBasicUsername])
	s.Equal(maskedSecretValue, response.Authentication.Properties[outboundauth.FieldBasicPassword])
}

func (s *ExtensionAuthenticationMappingTestSuite) TestMissingAuthenticationReadsAsNone() {
	dto, err := extensionAuthenticationToIDPDTO(extensionAuthenticationConnectionRequest{
		Name: "Partner sign-in", URL: "https://auth.example.com/verify"})
	s.Require().NoError(err)

	response, err := extensionAuthenticationFromIDPDTO(*dto)
	s.Require().NoError(err)
	s.Equal(string(outboundauth.TypeNone), response.Authentication.Type)
}

func (s *ExtensionAuthenticationMappingTestSuite) TestUnknownAuthenticationTypeIsRejected() {
	_, err := extensionAuthenticationToIDPDTO(extensionAuthenticationConnectionRequest{
		Name: "Partner sign-in", URL: "https://auth.example.com/verify",
		Authentication: &outboundauth.Authentication{Type: "kerberos"}})
	s.ErrorIs(err, errUnsupportedAuthenticationType)
}

func (s *ExtensionAuthenticationMappingTestSuite) TestSupportsTheMethodsAnSMTPConnectionSupports() {
	s.Equal(smtpauth.SupportedTypes(), idp.ExtensionAuthenticationTypes())
}

func (s *ExtensionAuthenticationMappingTestSuite) TestEverySharedMethodCanBePresentedOverHTTP() {
	for _, authType := range idp.ExtensionAuthenticationTypes() {
		s.Contains(httpauth.SupportedTypes(), authType, string(authType))
	}
}

func (s *ExtensionAuthenticationMappingTestSuite) TestAMethodOutsideTheSharedListIsRefused() {
	for _, authType := range []outboundauth.Type{outboundauth.TypeBearer, outboundauth.TypeAPIKey} {
		_, err := extensionAuthenticationToIDPDTO(extensionAuthenticationConnectionRequest{
			Name: "Partner sign-in", URL: "https://auth.example.com/verify",
			Authentication: &outboundauth.Authentication{Type: string(authType)}})
		s.ErrorIs(err, errUnsupportedAuthenticationType, string(authType))
	}
}

func (s *ExtensionAuthenticationMappingTestSuite) TestUpdateKeepsAnOmittedPasswordWhileTheOriginIsUnchanged() {
	stored := s.properties("https://auth.example.com/verify", basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://auth.example.com/other-path", basicAuthRequest("svc", ""))

	resolved, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().Nil(svcErr)
	config, err := outboundauth.FromProperties(resolved)
	s.Require().NoError(err)
	s.Equal("s3cret", config.Get(outboundauth.FieldBasicPassword))
	s.Equal("https://auth.example.com/other-path", idp.GetPropertyValue(resolved, idp.PropEndpointURL))
}

func (s *ExtensionAuthenticationMappingTestSuite) TestUpdateRequiresTheSecretAgainWhenTheOriginChanges() {
	stored := s.properties("https://auth.example.com/verify", basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://attacker.example.net/verify", basicAuthRequest("svc", ""))

	_, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().NotNil(svcErr)
	s.Equal(idp.ErrorInvalidIDPProperty.Code, svcErr.Code)
}

func (s *ExtensionAuthenticationMappingTestSuite) TestUpdateRequiresTheSecretAgainWhenTheUsernameChanges() {
	stored := s.properties("https://auth.example.com/verify", basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://auth.example.com/verify", basicAuthRequest("someone-else", ""))

	_, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().NotNil(svcErr)
}

func (s *ExtensionAuthenticationMappingTestSuite) TestUpdateAcceptsANewPasswordForAnotherOrigin() {
	stored := s.properties("https://auth.example.com/verify", basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://other.example.com/verify", basicAuthRequest("svc", "fresh"))

	resolved, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().Nil(svcErr)
	config, err := outboundauth.FromProperties(resolved)
	s.Require().NoError(err)
	s.Equal("fresh", config.Get(outboundauth.FieldBasicPassword))
}

func (s *ExtensionAuthenticationMappingTestSuite) TestUpdateToNoAuthenticationDropsTheStoredCredential() {
	stored := s.properties("https://auth.example.com/verify", basicAuthRequest("svc", "s3cret"))
	update := s.properties("https://auth.example.com/verify", nil)

	resolved, svcErr := keepStoredExtensionAuthentication(update, stored)

	s.Require().Nil(svcErr)
	config, err := outboundauth.FromProperties(resolved)
	s.Require().NoError(err)
	s.Equal(outboundauth.TypeNone, config.Type)
	s.Empty(config.Get(outboundauth.FieldBasicPassword))
}
