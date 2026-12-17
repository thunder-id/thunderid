// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/sharing"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
)

// ValidateApplicationWrapperTestSuite tests the validateApplicationWrapper function.
// ParseToApplicationDTOTestSuite tests the parseToApplicationDTO function.
type ParseToApplicationDTOTestSuite struct {
	suite.Suite
}

func TestParseToApplicationDTOTestSuite(t *testing.T) {
	suite.Run(t, new(ParseToApplicationDTOTestSuite))
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_AllFieldsParsed() {
	// Test that all fields including new ones are parsed correctly
	yamlData := `
id: test-app-001
name: Test Application
description: A test application
authFlowId: flow-123
deviceGrantFlowId: device-grant-flow-123
deviceGrantFlowHandle: custom-device-grant
registrationFlowId: flow-reg-456
isRegistrationFlowEnabled: true
themeId: theme-blue
layoutId: layout-standard
template: web
url: https://example.com
logoUrl: https://example.com/logo.png
tosUri: https://example.com/tos
policyUri: https://example.com/policy
contacts:
  - admin@example.com
  - support@example.com
assertion:
  validityPeriod: 3600
  userAttributes:
    - email
    - username
certificate:
  type: PEM
  value: |
    -----BEGIN CERTIFICATE-----
    MIIDazCCAlOgAwIBAgI...
    -----END CERTIFICATE-----
allowedUserTypes:
  - internal
  - external
passkeyAllowedOrigins:
  - https://app.example.com
  - https://login.example.com
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.NotNil(s.T(), appDTO)
	assert.Equal(s.T(), "test-app-001", appDTO.ID)
	assert.Equal(s.T(), "Test Application", appDTO.Name)
	assert.Equal(s.T(), "A test application", appDTO.Description)
	assert.Equal(s.T(), "flow-123", appDTO.AuthFlowID)
	assert.Equal(s.T(), "device-grant-flow-123", appDTO.DeviceGrantFlowID)
	assert.Equal(s.T(), "custom-device-grant", appDTO.DeviceGrantFlowHandle)
	assert.Equal(s.T(), "flow-reg-456", appDTO.RegistrationFlowID)
	assert.True(s.T(), appDTO.IsRegistrationFlowEnabled)
	assert.Equal(s.T(), "theme-blue", appDTO.ThemeID)
	assert.Equal(s.T(), "layout-standard", appDTO.LayoutID)
	assert.Equal(s.T(), "web", appDTO.Template)
	assert.Equal(s.T(), "https://example.com", appDTO.URL)
	assert.Equal(s.T(), "https://example.com/logo.png", appDTO.LogoURL)
	assert.Equal(s.T(), "https://example.com/tos", appDTO.TosURI)
	assert.Equal(s.T(), "https://example.com/policy", appDTO.PolicyURI)
	assert.Equal(s.T(), 2, len(appDTO.Contacts))
	assert.Contains(s.T(), appDTO.Contacts, "admin@example.com")
	assert.Contains(s.T(), appDTO.Contacts, "support@example.com")
	assert.NotNil(s.T(), appDTO.Assertion)
	assert.Equal(s.T(), int64(3600), appDTO.Assertion.ValidityPeriod)
	assert.Equal(s.T(), 2, len(appDTO.AllowedUserTypes))
	assert.Equal(s.T(), []string{"https://app.example.com", "https://login.example.com"}, appDTO.PasskeyAllowedOrigins)
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_MinimalFields() {
	// Test with only required fields
	yamlData := `
id: minimal-app
name: Minimal App
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.NotNil(s.T(), appDTO)
	assert.Equal(s.T(), "minimal-app", appDTO.ID)
	assert.Equal(s.T(), "Minimal App", appDTO.Name)
	assert.Equal(s.T(), "", appDTO.Description)
	assert.Equal(s.T(), "", appDTO.ThemeID)
	assert.Equal(s.T(), "", appDTO.LayoutID)
	assert.Equal(s.T(), "", appDTO.Template)
	assert.Equal(s.T(), "", appDTO.TosURI)
	assert.Equal(s.T(), "", appDTO.PolicyURI)
	assert.Equal(s.T(), 0, len(appDTO.Contacts))
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_ThemeAndLayoutParsed() {
	// Test that theme_id and layout_id are properly parsed
	yamlData := `
id: themed-app
name: Themed Application
themeId: modern-theme
layoutId: two-column
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "themed-app", appDTO.ID)
	assert.Equal(s.T(), "modern-theme", appDTO.ThemeID)
	assert.Equal(s.T(), "two-column", appDTO.LayoutID)
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_URIFieldsParsed() {
	// Test that URI fields (tos_uri, policy_uri) are properly parsed
	yamlData := `
id: legal-app
name: Legal Application
tosUri: https://example.com/terms-of-service
policyUri: https://example.com/privacy-policy
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "legal-app", appDTO.ID)
	assert.Equal(s.T(), "https://example.com/terms-of-service", appDTO.TosURI)
	assert.Equal(s.T(), "https://example.com/privacy-policy", appDTO.PolicyURI)
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_ContactsParsed() {
	// Test that contacts array is properly parsed
	yamlData := `
id: contact-app
name: Contact Application
contacts:
  - primary@example.com
  - secondary@example.com
  - tertiary@example.com
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), 3, len(appDTO.Contacts))
	assert.Equal(s.T(), "primary@example.com", appDTO.Contacts[0])
	assert.Equal(s.T(), "secondary@example.com", appDTO.Contacts[1])
	assert.Equal(s.T(), "tertiary@example.com", appDTO.Contacts[2])
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_InvalidYAML() {
	// Test parsing invalid YAML
	yamlData := `
id: test-app
name: Test App
invalid yaml: [unclosed bracket
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.NotNil(s.T(), err)
	assert.Nil(s.T(), appDTO)
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_WithOAuthConfig() {
	// Test parsing application with OAuth inbound auth config
	yamlData := `
id: oauth-app
name: OAuth Application
authFlowId: flow-123
url: https://example.com
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: client-123
      clientSecret: secret-456
      redirectUris:
        - https://example.com/callback
      grantTypes:
        - authorization_code
        - refresh_token
      responseTypes:
        - code
      tokenEndpointAuthMethod: client_secret_basic
      pkceRequired: true
      publicClient: false
      scopes:
        - openid
        - email
        - profile
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "oauth-app", appDTO.ID)
	assert.Equal(s.T(), "OAuth Application", appDTO.Name)

	// Verify OAuth configuration was parsed correctly
	assert.Len(s.T(), appDTO.InboundAuthConfig, 1)
	assert.Equal(s.T(), providers.OAuthInboundAuthType, appDTO.InboundAuthConfig[0].Type)

	oauthConfig := appDTO.InboundAuthConfig[0].OAuthConfig
	assert.NotNil(s.T(), oauthConfig)
	assert.Equal(s.T(), "client-123", oauthConfig.ClientID)
	assert.Equal(s.T(), "secret-456", oauthConfig.ClientSecret)
	assert.Contains(s.T(), oauthConfig.RedirectURIs, "https://example.com/callback")
	assert.Contains(s.T(), oauthConfig.GrantTypes, providers.GrantType("authorization_code"))
	assert.Contains(s.T(), oauthConfig.GrantTypes, providers.GrantType("refresh_token"))
	assert.True(s.T(), oauthConfig.PKCERequired)
	assert.False(s.T(), oauthConfig.PublicClient)
	assert.Contains(s.T(), oauthConfig.Scopes, "openid")
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_TemplateAndOtherFieldsCombination() {
	// Test template field with other new fields
	yamlData := `
id: template-app
name: Template Application
template: single-page-app
themeId: corporate-theme
layoutId: horizontal
tosUri: https://example.com/tos
policyUri: https://example.com/policy
contacts:
  - admin@example.com
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "template-app", appDTO.ID)
	assert.Equal(s.T(), "single-page-app", appDTO.Template)
	assert.Equal(s.T(), "corporate-theme", appDTO.ThemeID)
	assert.Equal(s.T(), "horizontal", appDTO.LayoutID)
	assert.Equal(s.T(), "https://example.com/tos", appDTO.TosURI)
	assert.Equal(s.T(), "https://example.com/policy", appDTO.PolicyURI)
	assert.Equal(s.T(), 1, len(appDTO.Contacts))
	assert.Equal(s.T(), "admin@example.com", appDTO.Contacts[0])
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_EmptyContacts() {
	// Test that empty contacts is handled correctly
	yamlData := `
id: no-contact-app
name: No Contact App
contacts: []
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), 0, len(appDTO.Contacts))
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_PreservesOrderAndTypes() {
	// Test that field types are preserved correctly
	yamlData := `
id: type-test-app
name: Type Test App
isRegistrationFlowEnabled: false
themeId: ""
layoutId: default
contacts:
  - test@example.com
allowedUserTypes:
  - internal
  - external
  - guest
`

	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	assert.Nil(s.T(), err)
	assert.False(s.T(), appDTO.IsRegistrationFlowEnabled)
	assert.Equal(s.T(), "", appDTO.ThemeID)
	assert.Equal(s.T(), "default", appDTO.LayoutID)
	assert.Equal(s.T(), 3, len(appDTO.AllowedUserTypes))
	assert.Contains(s.T(), appDTO.AllowedUserTypes, "guest")
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_WithMetadata() {
	yamlData := []byte(`
id: app-123
name: Test App
metadata:
  env: production
  team: platform
`)

	dto, err := parseToApplicationDTO(yamlData)
	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), dto)
	assert.Equal(s.T(), "app-123", dto.ID)
	assert.Equal(s.T(), "Test App", dto.Name)
	assert.NotNil(s.T(), dto.Metadata)
	assert.Equal(s.T(), "production", dto.Metadata["env"])
	assert.Equal(s.T(), "platform", dto.Metadata["team"])
}

func (s *ParseToApplicationDTOTestSuite) TestMakeAppEntityParser_PublicClientWithoutSecretStoresClientID() {
	yamlData := []byte(`
id: public-oauth-app
name: Public OAuth Application
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: public-client-id-123
      pkceRequired: true
      publicClient: true
`)

	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything, mock.Anything).Return(
		&model.ApplicationProcessedDTO{ID: "public-oauth-app", Name: "Public OAuth Application"},
		&providers.InboundAuthConfigWithSecret{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID: "public-client-id-123",
			},
		},
		nil,
	)

	parser := makeAppEntityParser(mockAppService)
	entityObj, _, sysCredsJSON, err := parser(yamlData)

	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), entityObj)
	assert.Nil(s.T(), sysCredsJSON)

	var sysAttrs map[string]interface{}
	err = json.Unmarshal(entityObj.SystemAttributes, &sysAttrs)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "Public OAuth Application", sysAttrs[fieldName])
	assert.Equal(s.T(), "public-client-id-123", sysAttrs[fieldClientID])
}

// A declared application keeps its project, which a Data Plane stores without checking.
func (s *ParseToApplicationDTOTestSuite) TestMakeAppEntityParser_KeepsProject() {
	yamlData := []byte(`
id: project-app
name: Project Application
ouId: ou-1
projectId: project-1
`)

	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything,
		mock.MatchedBy(func(dto *model.ApplicationDTO) bool { return dto.ProjectID == testProjectID })).Return(
		&model.ApplicationProcessedDTO{ID: "project-app", Name: "Project Application"}, nil, nil)

	entityObj, _, _, err := makeAppEntityParser(mockAppService)(yamlData)

	s.Require().NoError(err)
	assert.Equal(s.T(), testProjectID, entityObj.ProjectID)
	assert.Equal(s.T(), "ou-1", entityObj.OUID)
}

func (s *ParseToApplicationDTOTestSuite) TestMakeAppEntityParser_ConfidentialClientStoresSecretAndClientID() {
	yamlData := []byte(`
id: confidential-oauth-app
name: Confidential OAuth Application
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: confidential-client-id-123
      clientSecret: confidential-secret-456
`)

	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything, mock.Anything).Return(
		&model.ApplicationProcessedDTO{ID: "confidential-oauth-app", Name: "Confidential OAuth Application"},
		&providers.InboundAuthConfigWithSecret{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID:     "confidential-client-id-123",
				ClientSecret: "confidential-secret-456",
			},
		},
		nil,
	)

	parser := makeAppEntityParser(mockAppService)
	entityObj, _, sysCredsJSON, err := parser(yamlData)

	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), entityObj)
	assert.NotNil(s.T(), sysCredsJSON)

	var sysAttrs map[string]interface{}
	err = json.Unmarshal(entityObj.SystemAttributes, &sysAttrs)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "confidential-client-id-123", sysAttrs[fieldClientID])

	var sysCreds map[string]interface{}
	err = json.Unmarshal(sysCredsJSON, &sysCreds)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "confidential-secret-456", sysCreds[fieldClientSecret])
}

func (s *ParseToApplicationDTOTestSuite) TestMakeAppEntityParser_UsesValidatedGeneratedClientCredentials() {
	yamlData := []byte(`
id: generated-credentials-app
name: Generated Credentials App
inboundAuthConfig:
  - type: oauth2
    config:
      grantTypes:
        - client_credentials
`)

	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything, mock.Anything).Run(
		func(_ context.Context, app *model.ApplicationDTO) {
			assert.Equal(s.T(), "generated-credentials-app", app.ID)
			assert.Equal(s.T(), "Generated Credentials App", app.Name)
		},
	).Return(
		&model.ApplicationProcessedDTO{ID: "generated-credentials-app", Name: "Generated Credentials App"},
		&providers.InboundAuthConfigWithSecret{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID:     "generated-client-id",
				ClientSecret: "generated-client-secret",
			},
		},
		nil,
	)

	parser := makeAppEntityParser(mockAppService)
	entityObj, _, sysCredsJSON, err := parser(yamlData)

	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), entityObj)
	assert.NotNil(s.T(), sysCredsJSON)

	var sysAttrs map[string]interface{}
	err = json.Unmarshal(entityObj.SystemAttributes, &sysAttrs)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "generated-client-id", sysAttrs[fieldClientID])

	var sysCreds map[string]interface{}
	err = json.Unmarshal(sysCredsJSON, &sysCreds)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "generated-client-secret", sysCreds[fieldClientSecret])
}

func (s *ParseToApplicationDTOTestSuite) TestMakeAppEntityParser_SelectsOAuthConfigWhenFirstInboundIsNotOAuth() {
	yamlData := []byte(`
id: mixed-inbound-app
name: Mixed Inbound App
inboundAuthConfig:
  - type: saml
    config: {}
  - type: oauth2
    config:
      clientId: oauth-client-id
      clientSecret: oauth-client-secret
`)

	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything, mock.Anything).Run(
		func(_ context.Context, app *model.ApplicationDTO) {
			assert.Len(s.T(), app.InboundAuthConfig, 1)
			assert.Equal(s.T(), providers.OAuthInboundAuthType, app.InboundAuthConfig[0].Type)
			assert.Equal(s.T(), "oauth-client-id", app.InboundAuthConfig[0].OAuthConfig.ClientID)
		},
	).Return(
		&model.ApplicationProcessedDTO{ID: "mixed-inbound-app", Name: "Mixed Inbound App"},
		&providers.InboundAuthConfigWithSecret{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID:     "oauth-client-id",
				ClientSecret: "oauth-client-secret",
			},
		},
		nil,
	)

	parser := makeAppEntityParser(mockAppService)
	entityObj, _, sysCredsJSON, err := parser(yamlData)

	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), entityObj)
	assert.NotNil(s.T(), sysCredsJSON)

	var sysAttrs map[string]interface{}
	err = json.Unmarshal(entityObj.SystemAttributes, &sysAttrs)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "oauth-client-id", sysAttrs[fieldClientID])

	var sysCreds map[string]interface{}
	err = json.Unmarshal(sysCredsJSON, &sysCreds)
	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "oauth-client-secret", sysCreds[fieldClientSecret])
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_AttestationParsed() {
	yamlData := []byte(`
id: attested-app
name: Attested Application
attestation:
  android:
    packageName: com.example.app
    certificateSha256Digests:
      - AA:BB:CC
`)

	appDTO, err := parseToApplicationDTO(yamlData)

	require.NoError(s.T(), err)
	require.NotNil(s.T(), appDTO.Attestation)
	require.NotNil(s.T(), appDTO.Attestation.Android)
	assert.Equal(s.T(), "com.example.app", appDTO.Attestation.Android.PackageName)
	assert.Contains(s.T(), appDTO.Attestation.Android.CertificateSha256Digests, "AA:BB:CC")
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_OUHandlePassedThrough() {
	yamlData := []byte("id: app-1\nname: My App\nouHandle: default\n")

	appDTO, err := parseToApplicationDTO(yamlData)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), "default", appDTO.OUHandle)
	assert.Empty(s.T(), appDTO.OUID)
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_PasskeyAllowedOriginsParsed() {
	yamlData := []byte(`
id: passkey-app
name: Passkey Application
passkeyAllowedOrigins:
  - https://app.example.com
  - https://login.example.com
`)

	appDTO, err := parseToApplicationDTO(yamlData)

	assert.NoError(s.T(), err)
	assert.Equal(s.T(), []string{"https://app.example.com", "https://login.example.com"}, appDTO.PasskeyAllowedOrigins)
}

func (s *ParseToApplicationDTOTestSuite) TestParseToApplicationDTO_PasskeyAllowedOriginsAbsent() {
	yamlData := []byte("id: no-passkey-app\nname: No Passkey App\n")

	appDTO, err := parseToApplicationDTO(yamlData)

	assert.NoError(s.T(), err)
	assert.Nil(s.T(), appDTO.PasskeyAllowedOrigins)
}

// The sharing half of an application document is read by its own parser, because the policies are
// declared with the sharing framework rather than stored with the application.

// The owner is taken from the validated application, not from the raw document. A document may name
// its organization unit by handle, and only the service resolves that to the id a policy has to be
// declared against; reading the unresolved field would declare the policy against no owner at all.
func (s *ParseToApplicationDTOTestSuite) TestSharingParserTakesTheOwnerFromTheValidatedApplication() {
	yamlData := []byte(`
id: sharing-app
name: Sharing App
ouHandle: acme-root
sharingPolicies:
  - id: p1
    childUnits:
      mode: all
`)
	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything, mock.Anything).Return(
		&model.ApplicationProcessedDTO{ID: "sharing-app", Name: "Sharing App", OUID: "resolved-ou-id"},
		nil, nil).Once()

	declared, err := makeAppSharingParser(mockAppService)(yamlData)

	s.Require().NoError(err)
	s.Equal("sharing-app", declared.ResourceID)
	s.Equal("Sharing App", declared.ResourceName)
	s.Equal("resolved-ou-id", declared.OwningOUID, "the handle is resolved before the policy is declared")
	s.Require().Len(declared.Policies, 1)
	s.Require().NotNil(declared.Policies[0].ChildUnits)
	s.Equal(sharing.ChildUnitsAll, declared.Policies[0].ChildUnits.Mode)
}

// Most documents declare no policy. That answer costs nothing: the parser returns the resource id
// alone and never reaches the service, so the common case pays for no extra validation pass.
func (s *ParseToApplicationDTOTestSuite) TestSharingParserSkipsValidationWithoutPolicies() {
	yamlData := []byte(`
id: plain-app
name: Plain App
ouId: acme-root
`)
	mockAppService := NewApplicationServiceInterfaceMock(s.T())

	declared, err := makeAppSharingParser(mockAppService)(yamlData)

	s.Require().NoError(err)
	s.Equal("plain-app", declared.ResourceID)
	s.Empty(declared.Policies)
	s.Empty(declared.OwningOUID)
	mockAppService.AssertNotCalled(s.T(), "ValidateApplication", mock.Anything, mock.Anything)
}

// A document the service refuses stops the load, and the failure names the application so the
// operator is not left searching the directory for it.
func (s *ParseToApplicationDTOTestSuite) TestSharingParserReportsAValidationFailure() {
	yamlData := []byte(`
id: sharing-app
name: Sharing App
ouId: acme-root
sharingPolicies:
  - id: p1
    childUnits:
      mode: all
`)
	mockAppService := NewApplicationServiceInterfaceMock(s.T())
	mockAppService.EXPECT().ValidateApplication(mock.Anything, mock.Anything).Return(
		nil, nil, &ErrorInvalidRequestFormat).Once()

	_, err := makeAppSharingParser(mockAppService)(yamlData)

	s.Require().Error(err)
	s.Contains(err.Error(), "Sharing App")
}

// Malformed YAML is reported as a parse failure rather than reaching the service.
func (s *ParseToApplicationDTOTestSuite) TestSharingParserReportsMalformedYAML() {
	mockAppService := NewApplicationServiceInterfaceMock(s.T())

	_, err := makeAppSharingParser(mockAppService)([]byte("id: [unclosed"))

	s.Require().Error(err)
	s.Contains(err.Error(), "failed to parse application YAML")
}

// ApplicationExportInternalTestSuite tests what the application exporter writes for an application.
type ApplicationExportInternalTestSuite struct {
	suite.Suite
	appService  *ApplicationServiceInterfaceMock
	sharingMock *sharingmock.SharingServiceInterfaceMock
	entityMock  *entitymock.EntityServiceInterfaceMock
}

func TestApplicationExportInternalTestSuite(t *testing.T) {
	suite.Run(t, new(ApplicationExportInternalTestSuite))
}

func (s *ApplicationExportInternalTestSuite) SetupTest() {
	s.appService = NewApplicationServiceInterfaceMock(s.T())
	s.sharingMock = sharingmock.NewSharingServiceInterfaceMock(s.T())
	s.entityMock = entitymock.NewEntityServiceInterfaceMock(s.T())
}

func (s *ApplicationExportInternalTestSuite) SetupSubTest() {
	s.SetupTest()
}

// exporter returns an exporter that reads from the suite's mocks.
func (s *ApplicationExportInternalTestSuite) exporter() *applicationExporter {
	return NewApplicationExporterForTest(s.appService, s.entityMock, s.sharingMock)
}

// expectApplication answers a read of the application, and of its sharing with the given policies.
func (s *ApplicationExportInternalTestSuite) expectApplication(app *providers.Application,
	policies []sharing.ReplayablePolicy) {
	s.appService.EXPECT().GetApplication(mock.Anything, app.ID).Return(app, nil)
	s.sharingMock.EXPECT().ExportPolicies(mock.Anything, ApplicationSharingType, app.ID).Return(policies, nil)
}

// expectNoFlowSecretHeld answers that the application holds no Flow Secret.
func (s *ApplicationExportInternalTestSuite) expectNoFlowSecretHeld(appID string) {
	s.entityMock.EXPECT().GetCredentialsByType(mock.Anything, appID, fieldFlowSecret).
		Return([]entity.StoredCredential{}, nil)
}

// An export writes the application as a read returns it, and leaves the sharing out when the
// application holds no policy, so the document does not declare an empty list.
func (s *ApplicationExportInternalTestSuite) TestExportWritesTheApplicationWithoutSharingWhenItHoldsNone() {
	app := &providers.Application{ID: "app1", Name: "Test App"}
	s.expectApplication(app, nil)
	s.expectNoFlowSecretHeld("app1")

	resource, _, err := s.exporter().GetResourceByID(context.Background(), "app1")

	s.Require().Nil(err)
	s.Equal(&applicationDeclarativeResource{Application: *app}, resource)
}

// An export carries the sharing alongside the application, so a re-import records the same
// policies rather than producing an application no organization unit can act for.
func (s *ApplicationExportInternalTestSuite) TestExportCarriesTheSharingPolicies() {
	app := &providers.Application{ID: "app1", Name: "Test App"}
	replayable := []sharing.ReplayablePolicy{{
		InitiatingOUID: "acme-root",
		Request: sharing.PolicyRequest{
			ID:             "policy-1",
			InitiatingOUID: "acme-root",
			ChildUnits:     &sharing.ChildUnitsRequest{Mode: sharing.ChildUnitsAll},
		},
	}}
	s.expectApplication(app, replayable)
	s.expectNoFlowSecretHeld("app1")

	resource, _, err := s.exporter().GetResourceByID(context.Background(), "app1")

	s.Require().Nil(err)
	exported, ok := resource.(*applicationDeclarativeResource)
	s.Require().True(ok)
	s.Equal([]sharing.PolicyRequest{replayable[0].Request}, exported.SharingPolicies)
}

// The export pipeline hands the exporter back what GetResourceByID returned, so validation and the
// per-resource rules read the application out of the document rather than refusing its type.
func (s *ApplicationExportInternalTestSuite) TestExporterReadsTheApplicationOutOfTheDocument() {
	exporter := s.exporter()
	document := &applicationDeclarativeResource{Application: providers.Application{
		ID: "app1", Name: "Public App",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			OAuthConfig: &providers.OAuthConfigWithSecret{ClientID: "client-id-1", PublicClient: true},
		}},
	}}

	name, validationErr := exporter.ValidateResource(context.Background(), document, "app1", log.GetLogger())
	s.Require().Nil(validationErr)
	s.Equal("Public App", name)

	var ruler declarativeresource.PerResourceRuler = exporter
	rules := ruler.GetResourceRulesForResource(context.Background(), document)
	s.Require().NotNil(rules)
	s.Contains(rules.Variables, "InboundAuthConfig[].OAuthConfig.ClientID")
}

// An export refers to an application's Flow Secret only when the application holds one, so an import
// is given the value the control plane holds rather than generating one of its own, and is never asked
// for a value nothing holds.
func (s *ApplicationExportInternalTestSuite) TestExportRefersToAFlowSecretOnlyWhenTheApplicationHoldsOne() {
	embedded := providers.Application{ID: "app1", Name: "Embedded App", Type: string(model.ApplicationTypeCustom)}
	browser := providers.Application{
		ID: "app1", Name: "Browser App", Type: string(model.ApplicationTypeBrowser),
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			Type:        providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{ClientID: "client-id-1", PublicClient: true},
		}},
	}
	cases := []struct {
		name          string
		app           providers.Application
		lookedUp      bool
		held          []entity.StoredCredential
		lookupErr     error
		wantReference bool
	}{
		{name: "an application that holds one", app: embedded, lookedUp: true,
			held: []entity.StoredCredential{{Value: "hashed"}}, wantReference: true},
		{name: "an application that may hold one but holds none", app: embedded, lookedUp: true,
			held: []entity.StoredCredential{}},
		{name: "an application with no entity", app: embedded, lookedUp: true, lookupErr: entity.ErrEntityNotFound},
		{name: "an application that cannot hold one is not asked", app: browser},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.expectApplication(&tc.app, nil)
			if tc.lookedUp {
				s.entityMock.EXPECT().GetCredentialsByType(mock.Anything, tc.app.ID, fieldFlowSecret).
					Return(tc.held, tc.lookupErr)
			}
			exporter := s.exporter()

			resource, _, err := exporter.GetResourceByID(context.Background(), tc.app.ID)
			s.Require().Nil(err)
			exported, ok := resource.(*applicationDeclarativeResource)
			s.Require().True(ok)

			s.Empty(exported.FlowSecret, "a read holds no Flow Secret, so none is exported in the clear")
			s.Equal(tc.wantReference,
				slices.Contains(exporter.GetResourceRulesForResource(context.Background(), exported).SecretVariables,
					"FlowSecret"))
		})
	}
}

// A client with no client secret, such as one using private_key_jwt with token exchange, may still hold
// a Flow Secret, so its export refers to the Flow Secret alone.
func (s *ApplicationExportInternalTestSuite) TestExportOfAClientWithoutAClientSecretRefersOnlyToItsFlowSecret() {
	app := &providers.Application{
		ID: "app1", Name: "Token Exchange App", Type: string(model.ApplicationTypeCustom),
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID:                "client-id-1",
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
				GrantTypes:              []providers.GrantType{providers.GrantTypeTokenExchange},
			},
		}},
	}
	s.expectApplication(app, nil)
	s.entityMock.EXPECT().GetCredentialsByType(mock.Anything, "app1", fieldFlowSecret).
		Return([]entity.StoredCredential{{Value: "hashed"}}, nil)
	exporter := s.exporter()

	resource, _, err := exporter.GetResourceByID(context.Background(), "app1")
	s.Require().Nil(err)

	s.Equal([]string{"FlowSecret"},
		exporter.GetResourceRulesForResource(context.Background(), resource).SecretVariables)
}

// A failure to read the Flow Secret fails the export rather than dropping the reference, which would
// leave the importing deployment to generate a value of its own.
func (s *ApplicationExportInternalTestSuite) TestExportFailsWhenTheFlowSecretCannotBeRead() {
	app := &providers.Application{ID: "app1", Name: "Embedded App", Type: string(model.ApplicationTypeCustom)}
	s.expectApplication(app, nil)
	s.entityMock.EXPECT().GetCredentialsByType(mock.Anything, "app1", fieldFlowSecret).
		Return(nil, errors.New("store unavailable"))

	_, _, err := s.exporter().GetResourceByID(context.Background(), "app1")

	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

// A capture carries the Flow Secret a write set, and its rules name it as a secret, so the value is
// kept under the name the export refers to it by. A capture of a write that set none names none.
func (s *ApplicationExportInternalTestSuite) TestACapturedFlowSecretIsASecretVariable() {
	cases := []struct {
		name          string
		flowSecret    string
		wantReference bool
	}{
		{name: "a write that set one", flowSecret: "the-flow-secret", wantReference: true},
		{name: "a write that set none"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			captured := &applicationDeclarativeResource{
				Application: providers.Application{ID: "app1", Name: "Embedded App"},
				FlowSecret:  tc.flowSecret,
			}

			rules := s.exporter().GetResourceRulesForResource(context.Background(), captured)

			s.Equal(tc.wantReference, slices.Contains(rules.SecretVariables, "FlowSecret"))
		})
	}
}

// The Flow Secret is a field a secret reference may stand in, so an import resolves it.
func (s *ApplicationExportInternalTestSuite) TestSecretFieldsNameTheFlowSecret() {
	s.Contains(s.exporter().SecretFields(), "flowSecret")
}

// An export leaves out a theme or layout deleted since the application chose it.
func (s *ApplicationExportInternalTestSuite) TestExportLeavesOutADeletedThemeOrLayout() {
	app := &providers.Application{ID: "app1", Name: "Test App", ThemeID: "theme-gone", LayoutID: "layout-ok"}
	s.expectApplication(app, nil)
	s.expectNoFlowSecretHeld("app1")
	inboundClient := inboundclientmock.NewInboundClientServiceInterfaceMock(s.T())
	inboundClient.EXPECT().DropDeletedDesign(mock.Anything, "theme-gone", "layout-ok").Return("", "layout-ok").Once()
	exporter := s.exporter()
	exporter.inboundClient = inboundClient

	resource, _, err := exporter.GetResourceByID(context.Background(), "app1")

	s.Require().Nil(err)
	exported := resource.(*applicationDeclarativeResource)
	s.Empty(exported.ThemeID)
	s.Equal("layout-ok", exported.LayoutID)
}
