// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thunder-id/thunderid/internal/system/config"
	dbmodel "github.com/thunder-id/thunderid/internal/system/database/model"
	"github.com/thunder-id/thunderid/internal/system/database/provider"
	"github.com/thunder-id/thunderid/tests/mocks/certmock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/flowmgtmock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

// newSharingServiceStub is the sharing framework Initialize now requires. Both calls it may make
// are optional, so a test that never reaches the declarative branch sets no expectation it has to
// meet.
func newSharingServiceStub(t *testing.T) *sharingmock.SharingServiceInterfaceMock {
	m := sharingmock.NewSharingServiceInterfaceMock(t)
	m.EXPECT().RegisterResourceType(mock.Anything).Return().Maybe()
	m.EXPECT().LoadDeclarativeResources(mock.Anything, mock.Anything).Return(nil).Maybe()
	return m
}

// newInMemoryDataSource returns a SQLite DataSource that uses a shared in-memory
// database with a single open connection, ensuring all test operations within a
// process share the same SQLite instance instead of creating separate databases.
func newInMemoryDataSource() config.DataSource {
	return config.DataSource{
		Type:   "sqlite",
		SQLite: config.SQLiteDataSource{Path: "file::memory:?cache=shared", MaxOpenConns: 1, MaxIdleConns: 1},
	}
}

// newTestDBConfig returns a DatabaseConfig where every data source is an
// in-memory SQLite database suitable for unit tests.
func newTestDBConfig() config.DatabaseConfig {
	return config.DatabaseConfig{
		Config:           newInMemoryDataSource(),
		RuntimeTransient: newInMemoryDataSource(),
		Entity:           newInMemoryDataSource(),
	}
}

// createTestApplicationTables creates the INBOUND_CLIENT and OAUTH_INBOUND_PROFILE tables
// in the in-memory SQLite config database so that newApplicationStore can verify the table.
func createTestApplicationTables(t testing.TB) {
	t.Helper()
	dbProvider := provider.GetDBProvider()
	client, err := dbProvider.GetConfigDBClient()
	if err != nil {
		t.Fatalf("failed to get config db client: %v", err)
	}
	createInboundClientTable := dbmodel.DBQuery{
		ID: "TEST-CREATE-INBOUND-CLIENT-TABLE",
		Query: `CREATE TABLE IF NOT EXISTS INBOUND_CLIENT (
			DEPLOYMENT_ID VARCHAR(255) NOT NULL,
			ENTITY_ID VARCHAR(36) PRIMARY KEY,
			AUTH_FLOW_ID VARCHAR(100),
			REGISTRATION_FLOW_ID VARCHAR(100),
			IS_REGISTRATION_FLOW_ENABLED CHAR(1) DEFAULT '1',
			THEME_ID VARCHAR(36),
			LAYOUT_ID VARCHAR(36),
			PROPERTIES TEXT
		)`,
	}
	createOAuthProfileTable := dbmodel.DBQuery{
		ID: "TEST-CREATE-OAUTH-PROFILE-TABLE",
		Query: `CREATE TABLE IF NOT EXISTS OAUTH_INBOUND_PROFILE (
			DEPLOYMENT_ID VARCHAR(255) NOT NULL,
			ENTITY_ID VARCHAR(36) NOT NULL,
			OAUTH_CONFIG TEXT,
			PRIMARY KEY (ENTITY_ID, DEPLOYMENT_ID)
		)`,
	}
	if _, err := client.ExecuteContext(context.Background(), createInboundClientTable); err != nil {
		t.Fatalf("failed to create INBOUND_CLIENT table: %v", err)
	}
	if _, err := client.ExecuteContext(context.Background(), createOAuthProfileTable); err != nil {
		t.Fatalf("failed to create OAUTH_INBOUND_PROFILE table: %v", err)
	}
}

// InitTestSuite contains comprehensive tests for the init.go file.
// The test suite covers:
// - Initialize function with declarative resources enabled/disabled
// - parseToApplicationDTO function with various YAML configurations
// - registerRoutes function with proper CORS setup
// - Error handling scenarios for configuration parsing and validation
type InitTestSuite struct {
	suite.Suite
	mockCertService       *certmock.CertificateServiceInterfaceMock
	mockFlowMgtService    *flowmgtmock.FlowMgtServiceInterfaceMock
	mockEntityTypeService *entitytypemock.EntityTypeServiceInterfaceMock
}

func (suite *InitTestSuite) SetupTest() {
	suite.mockCertService = certmock.NewCertificateServiceInterfaceMock(suite.T())
	suite.mockFlowMgtService = flowmgtmock.NewFlowMgtServiceInterfaceMock(suite.T())
	suite.mockEntityTypeService = entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
}

func (suite *InitTestSuite) TearDownTest() {
	// Reset config to clear singleton state for next test
	config.ResetServerRuntime()
}

func TestInitTestSuite(t *testing.T) {
	suite.Run(t, new(InitTestSuite))
}

// TestInitialize_WithDeclarativeResourcesDisabled tests the Initialize function when declarative resources are disabled
func (suite *InitTestSuite) TestInitialize_WithDeclarativeResourcesDisabled() {
	// Setup - ensure config is reset and initialized for this test
	config.ResetServerRuntime()
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		Database: newTestDBConfig(),
	}
	err := config.InitializeServerRuntime("", testConfig)
	assert.NoError(suite.T(), err)
	createTestApplicationTables(suite.T())

	mux := http.NewServeMux()

	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	mockEntityService.On("RegisterSharedCategory", providers.EntityCategoryApp, ApplicationSharingType).Return().Once()
	mockEntityService.On("RegisterUniqueSystemAttributes", providers.EntityCategoryApp,
		[]string{fieldName, fieldClientID}).Return().Once()
	mockEntityService.On("LoadIndexedAttributes", mock.Anything).Return(nil)

	// Execute
	service, _, err := Initialize(
		mux,
		nil,
		mockEntityService,
		inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T()),
		nil, // ouService - not needed for this test
		nil, // i18nService - not needed for this test
		nil, // cryptoSvc - not needed for this test
		nil, // serverConfigSvc - not needed for this test
		nil, // artifactLifetime - not needed for this test
		newSharingServiceStub(suite.T()),
		nil,        // authzService - not needed for this test
		nil,        // valueCapturer - not needed for this test
		nil,        // governance - not needed for this test
		nil, false, // projectValidator - not needed for this test
		discardingBus{},
	)

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), service)
	assert.Implements(suite.T(), (*ApplicationServiceInterface)(nil), service)
}

// TestInitialize_WithMCPServer tests the Initialize function with an MCP server
func (suite *InitTestSuite) TestInitialize_WithMCPServer() {
	// Setup - ensure config is reset and initialized for this test
	config.ResetServerRuntime()
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		Database: newTestDBConfig(),
	}
	err := config.InitializeServerRuntime("", testConfig)
	assert.NoError(suite.T(), err)
	createTestApplicationTables(suite.T())

	mux := http.NewServeMux()

	// Create a mock MCP server
	mcpServer := mcp.NewServer(&mcp.Implementation{
		Name:    "test-mcp-server",
		Version: "1.0.0",
	}, nil)

	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	mockEntityService.On("RegisterSharedCategory", providers.EntityCategoryApp, ApplicationSharingType).Return().Once()
	mockEntityService.On("RegisterUniqueSystemAttributes", providers.EntityCategoryApp,
		[]string{fieldName, fieldClientID}).Return().Once()
	mockEntityService.On("LoadIndexedAttributes", mock.Anything).Return(nil)

	// Execute
	service, _, err := Initialize(
		mux,
		mcpServer,
		mockEntityService,
		inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T()),
		nil, // ouService - not needed for this test
		nil, // i18nService - not needed for this test
		nil, // cryptoSvc - not needed for this test
		nil, // serverConfigSvc - not needed for this test
		nil, // artifactLifetime - not needed for this test
		newSharingServiceStub(suite.T()),
		nil,        // authzService - not needed for this test
		nil,        // valueCapturer - not needed for this test
		nil,        // governance - not needed for this test
		nil, false, // projectValidator - not needed for this test
		discardingBus{},
	)

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), service)
	assert.Implements(suite.T(), (*ApplicationServiceInterface)(nil), service)
	assert.NotNil(suite.T(), mcpServer)
}

// TestParseToApplicationDTO_ValidYAML tests parsing a valid YAML configuration
func (suite *InitTestSuite) TestParseToApplicationDTO_ValidYAML() {
	yamlData := `
name: test-app
description: Test application
authFlowId: test-auth-flow
registrationFlowId: test-reg-flow
isRegistrationFlowEnabled: true
url: https://example.com
logoUrl: https://example.com/logo.png
assertion:
  validityPeriod: 3600
  userAttributes:
    - email
    - username
certificate:
  type: JWKS
  value: test-cert-value
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: test-client-id
      clientSecret: test-client-secret
      redirectUris:
        - https://example.com/callback
      grantTypes:
        - authorization_code
      responseTypes:
        - code
      tokenEndpointAuthMethod: client_secret_basic
      pkceRequired: true
      publicClient: false
      token:
        accessToken:
          validityPeriod: 3600
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	assert.Equal(suite.T(), "test-app", appDTO.Name)
	assert.Equal(suite.T(), "Test application", appDTO.Description)
	assert.Equal(suite.T(), "test-auth-flow", appDTO.AuthFlowID)
	assert.Equal(suite.T(), "test-reg-flow", appDTO.RegistrationFlowID)
	assert.True(suite.T(), appDTO.IsRegistrationFlowEnabled)
	assert.Equal(suite.T(), "https://example.com", appDTO.URL)
	assert.Equal(suite.T(), "https://example.com/logo.png", appDTO.LogoURL)

	// Verify token config
	assert.NotNil(suite.T(), appDTO.Assertion)
	// Note: ValidityPeriod and UserAttributes might be 0/nil if not properly parsed
	// This could be due to YAML structure differences

	// Verify inbound auth config
	assert.Len(suite.T(), appDTO.InboundAuthConfig, 1)
	assert.Equal(suite.T(), providers.OAuthInboundAuthType, appDTO.InboundAuthConfig[0].Type)
	assert.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig)
	assert.Equal(suite.T(), "test-client-id", appDTO.InboundAuthConfig[0].OAuthConfig.ClientID)
	assert.Equal(
		suite.T(), "test-client-secret", appDTO.InboundAuthConfig[0].OAuthConfig.ClientSecret)
	assert.Equal(suite.T(), []string{"https://example.com/callback"},
		appDTO.InboundAuthConfig[0].OAuthConfig.RedirectURIs)
	// Note: GrantTypes and ResponseTypes are typed constants, not plain strings
	assert.Contains(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.GrantTypes,
		providers.GrantType("authorization_code"))
	assert.Contains(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.ResponseTypes,
		providers.ResponseType("code"))
	assert.Equal(suite.T(), providers.TokenEndpointAuthMethod("client_secret_basic"),
		appDTO.InboundAuthConfig[0].OAuthConfig.TokenEndpointAuthMethod)
	assert.True(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.PKCERequired)
	assert.False(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.PublicClient)

	// Verify OAuth token config
	assert.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.Token)
	// Note: OAuthTokenConfig doesn't have ValidityPeriod and UserAttributes directly
	// Those are in AccessToken and IDToken sub-configs
}

// TestParseToApplicationDTO_MinimalYAML tests parsing a minimal YAML configuration
func (suite *InitTestSuite) TestParseToApplicationDTO_MinimalYAML() {
	yamlData := `
name: minimal-app
description: Minimal application
isRegistrationFlowEnabled: false
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	assert.Equal(suite.T(), "minimal-app", appDTO.Name)
	assert.Equal(suite.T(), "Minimal application", appDTO.Description)
	assert.False(suite.T(), appDTO.IsRegistrationFlowEnabled)
	assert.Empty(suite.T(), appDTO.AuthFlowID)
	assert.Empty(suite.T(), appDTO.RegistrationFlowID)
	assert.Empty(suite.T(), appDTO.URL)
	assert.Empty(suite.T(), appDTO.LogoURL)
	assert.Nil(suite.T(), appDTO.Assertion)
	assert.Empty(suite.T(), appDTO.InboundAuthConfig)
}

// TestParseToApplicationDTO_WithNonOAuthInboundAuth tests parsing with non-OAuth inbound auth config
func (suite *InitTestSuite) TestParseToApplicationDTO_WithNonOAuthInboundAuth() {
	yamlData := `
name: test-app
description: Test application
isRegistrationFlowEnabled: true
inboundAuthConfig:
  - type: saml2
    config:
      issuer: test-saml-issuer
  - type: oauth2
    config:
      clientId: test-client-id
      clientSecret: test-client-secret
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	// Should only include OAuth config, SAML should be filtered out
	assert.Len(suite.T(), appDTO.InboundAuthConfig, 1)
	assert.Equal(suite.T(), providers.OAuthInboundAuthType, appDTO.InboundAuthConfig[0].Type)
	assert.Equal(suite.T(), "test-client-id", appDTO.InboundAuthConfig[0].OAuthConfig.ClientID)
}

// TestParseToApplicationDTO_WithOAuthConfigWithoutConfig tests parsing OAuth type without config
func (suite *InitTestSuite) TestParseToApplicationDTO_WithOAuthConfigWithoutConfig() {
	yamlData := `
name: test-app
description: Test application
isRegistrationFlowEnabled: true
inboundAuthConfig:
  - type: oauth2
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	// Should filter out OAuth config without actual config
	assert.Empty(suite.T(), appDTO.InboundAuthConfig)
}

// TestParseToApplicationDTO_InvalidYAML tests parsing invalid YAML
func (suite *InitTestSuite) TestParseToApplicationDTO_InvalidYAML() {
	invalidYaml := `
name: test-app
description: Test application
invalidYamlStructure: [
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(invalidYaml))

	// Assert
	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), appDTO)
}

// TestParseToApplicationDTO_EmptyInboundAuthConfig tests parsing with empty inbound auth config
func (suite *InitTestSuite) TestParseToApplicationDTO_EmptyInboundAuthConfig() {
	yamlData := `
name: test-app
description: Test application
isRegistrationFlowEnabled: true
inboundAuthConfig: []
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	assert.Empty(suite.T(), appDTO.InboundAuthConfig)
}

// TestParseToApplicationDTO_WithCompleteOAuthConfig tests parsing with complete OAuth configuration
func (suite *InitTestSuite) TestParseToApplicationDTO_WithCompleteOAuthConfig() {
	yamlData := `
name: oauth-app
description: OAuth application
isRegistrationFlowEnabled: true
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: oauth-client
      clientSecret: oauth-secret
      redirectUris:
        - https://app.example.com/callback
        - https://app.example.com/redirect
      grantTypes:
        - authorization_code
        - refresh_token
      responseTypes:
        - code
        - token
      tokenEndpointAuthMethod: client_secret_post
      pkceRequired: false
      publicClient: true
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	assert.Len(suite.T(), appDTO.InboundAuthConfig, 1)

	oauthConfig := appDTO.InboundAuthConfig[0].OAuthConfig
	assert.NotNil(suite.T(), oauthConfig)
	assert.Equal(suite.T(), "oauth-client", oauthConfig.ClientID)
	assert.Equal(suite.T(), "oauth-secret", oauthConfig.ClientSecret)
	assert.Equal(suite.T(), []string{"https://app.example.com/callback",
		"https://app.example.com/redirect"}, oauthConfig.RedirectURIs)
	// Using Contains for typed constants
	assert.Contains(suite.T(), oauthConfig.GrantTypes, providers.GrantType("authorization_code"))
	assert.Contains(suite.T(), oauthConfig.GrantTypes, providers.GrantType("refresh_token"))
	assert.Contains(suite.T(), oauthConfig.ResponseTypes, providers.ResponseType("code"))
	assert.Contains(suite.T(), oauthConfig.ResponseTypes, providers.ResponseType("token"))
	assert.Equal(suite.T(), providers.TokenEndpointAuthMethod("client_secret_post"),
		oauthConfig.TokenEndpointAuthMethod)
	assert.False(suite.T(), oauthConfig.PKCERequired)
	assert.True(suite.T(), oauthConfig.PublicClient)

	// Note: No token section in YAML, so Token is nil (default)
	assert.Nil(suite.T(), oauthConfig.Token)
}

// Benchmark tests for performance
func BenchmarkParseToApplicationDTO(b *testing.B) {
	yamlData := `
name: benchmark-app
description: Benchmark application
isRegistrationFlowEnabled: true
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: benchmark-client
      clientSecret: benchmark-secret
      redirectUris:
        - https://example.com/callback
`

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := parseToApplicationDTO([]byte(yamlData))
		if err != nil {
			b.Fatal(err)
		}
	}
}

// Test YAML parsing with special characters and edge cases
func (suite *InitTestSuite) TestParseToApplicationDTO_WithSpecialCharacters() {
	yamlData := `
name: "app-with-special-chars-!@#$%"
description: "Description with 'quotes' and \"double quotes\""
url: "https://example.com/path?param=value&other=123"
logoUrl: "https://cdn.example.com/logos/app-logo_v2.png"
isRegistrationFlowEnabled: true
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	assert.Equal(suite.T(), "app-with-special-chars-!@#$%", appDTO.Name)
	assert.Equal(suite.T(), "Description with 'quotes' and \"double quotes\"", appDTO.Description)
	assert.Equal(suite.T(), "https://example.com/path?param=value&other=123", appDTO.URL)
	assert.Equal(suite.T(), "https://cdn.example.com/logos/app-logo_v2.png", appDTO.LogoURL)
}

// Individual test functions that don't rely on suite setup

// TestParseToApplicationDTO_Standalone tests YAML parsing without suite dependencies
func TestParseToApplicationDTO_Standalone(t *testing.T) {
	yamlData := `
name: test-app
description: Test application
isRegistrationFlowEnabled: true
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: test-client-id
      clientSecret: test-client-secret
      redirectUris:
        - https://example.com/callback
      grantTypes:
        - authorization_code
      responseTypes:
        - code
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(t, err)
	assert.NotNil(t, appDTO)
	assert.Equal(t, "test-app", appDTO.Name)
	assert.Equal(t, "Test application", appDTO.Description)
	assert.True(t, appDTO.IsRegistrationFlowEnabled)
	assert.Len(t, appDTO.InboundAuthConfig, 1)
	assert.Equal(t, providers.OAuthInboundAuthType, appDTO.InboundAuthConfig[0].Type)
	assert.Equal(t, "test-client-id", appDTO.InboundAuthConfig[0].OAuthConfig.ClientID)
}

// TestParseToApplicationDTO_InvalidYAML_Standalone tests parsing invalid YAML
func TestParseToApplicationDTO_InvalidYAML_Standalone(t *testing.T) {
	invalidYaml := `
name: test-app
description: Test application
invalidYamlStructure: [
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(invalidYaml))

	// Assert
	assert.Error(t, err)
	assert.Nil(t, appDTO)
}

// TestRegisterRoutes_Standalone tests route registration without suite dependencies
func TestRegisterRoutes_Standalone(t *testing.T) {
	// Setup
	mux := http.NewServeMux()
	mockHandler := &applicationHandler{}

	// Execute - should not panic
	assert.NotPanics(t, func() {
		registerRoutes(mux, mockHandler)
	})
}

// TestRegisterRoutes_SharingPreflight checks that each sharing path's preflight is served by a
// route whose allowed methods cover what that path accepts. The subtree route under /applications/
// allows GET, PUT and DELETE, so a collection taking POST needs a route of its own.
func TestRegisterRoutes_SharingPreflight(t *testing.T) {
	mux := http.NewServeMux()
	registerRoutes(mux, &applicationHandler{})

	tests := []struct {
		path    string
		pattern string
	}{
		{
			path:    "/applications/app-1/sharing-policies",
			pattern: "OPTIONS /applications/{id}/sharing-policies",
		},
		{
			path:    "/applications/app-1/sharing-policies/policy-1",
			pattern: "OPTIONS /applications/",
		},
		{
			path:    "/applications/app-1/overlay-rules",
			pattern: "OPTIONS /applications/",
		},
		{
			path:    "/applications/app-1/client-secret/regenerate",
			pattern: "OPTIONS /applications/{id}/client-secret/regenerate",
		},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodOptions, tt.path, nil)
			req.Header.Set("Origin", "http://localhost:3000")
			req.Header.Set("Access-Control-Request-Method", http.MethodPost)

			_, pattern := mux.Handler(req)
			assert.Equal(t, tt.pattern, pattern)
		})
	}
}

// TestRegisterRoutes_ClientSecretRegenerate checks that a POST to regenerate a client secret reaches its
// own route rather than falling to one of the application routes.
func TestRegisterRoutes_ClientSecretRegenerate(t *testing.T) {
	mux := http.NewServeMux()
	registerRoutes(mux, &applicationHandler{})

	req := httptest.NewRequest(http.MethodPost, "/applications/app-1/client-secret/regenerate", nil)
	_, pattern := mux.Handler(req)
	assert.Equal(t, "POST /applications/{id}/client-secret/regenerate", pattern)
}

// TestInitialize_Standalone tests Initialize function without suite dependencies
func TestInitialize_Standalone(t *testing.T) {
	// Setup minimal config for testing
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		Database: newTestDBConfig(),
	}

	// Reset and initialize with test config
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("", testConfig)
	assert.NoError(t, err)
	createTestApplicationTables(t)

	defer config.ResetServerRuntime() // Clean up after test

	mux := http.NewServeMux()
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(t)
	mockEntityService.On("RegisterSharedCategory", providers.EntityCategoryApp, ApplicationSharingType).Return().Once()
	mockEntityService.On("RegisterUniqueSystemAttributes", providers.EntityCategoryApp,
		[]string{fieldName, fieldClientID}).Return().Once()
	mockEntityService.On("LoadIndexedAttributes", mock.Anything).Return(nil)

	// Execute
	service, _, err := Initialize(
		mux,
		nil,
		mockEntityService,
		inboundclientmock.NewInboundClientServiceInterfaceMock(t),
		nil, // ouService - not needed for this test
		nil, // i18nService - not needed for this test
		nil, // cryptoSvc - not needed for this test
		nil, // serverConfigSvc - not needed for this test
		nil, // artifactLifetime - not needed for this test
		newSharingServiceStub(t),
		nil,        // authzService - not needed for this test
		nil,        // valueCapturer - not needed for this test
		nil,        // governance - not needed for this test
		nil, false, // projectValidator - not needed for this test
		discardingBus{},
	)

	// Assert
	assert.NoError(t, err)
	assert.NotNil(t, service)
	assert.Implements(t, (*ApplicationServiceInterface)(nil), service)
}

// TestInitialize_WithDeclarativeResources_Standalone tests Initialize function with declarative resources
func TestInitialize_WithDeclarativeResources_Standalone(t *testing.T) {
	// Setup minimal config for testing
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: true,
		},
		Database: newTestDBConfig(),
	}

	// Create a temporary directory structure for file-based runtime
	tmpDir := t.TempDir()
	confDir := tmpDir + "/config/resources"
	appDir := confDir + "/applications"

	// Create the directory structure
	err := os.MkdirAll(appDir, 0750)
	assert.NoError(t, err)

	// Reset and initialize with test config
	config.ResetServerRuntime()
	err = config.InitializeServerRuntime(tmpDir, testConfig)
	assert.NoError(t, err)

	defer config.ResetServerRuntime() // Clean up after test

	mux := http.NewServeMux()
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(t)
	mockEntityService.On("RegisterSharedCategory", providers.EntityCategoryApp, ApplicationSharingType).Return().Once()
	mockEntityService.On("RegisterUniqueSystemAttributes", providers.EntityCategoryApp,
		[]string{fieldName, fieldClientID}).Return().Once()
	mockEntityService.On("LoadIndexedAttributes", mock.Anything).Return(nil)
	mockEntityService.On("LoadDeclarativeResources", mock.Anything).Return(nil)
	mockInboundClient := inboundclientmock.NewInboundClientServiceInterfaceMock(t)
	mockInboundClient.EXPECT().LoadDeclarativeResources(mock.Anything, mock.Anything).Return(nil)

	// Execute
	service, _, err := Initialize(
		mux,
		nil,
		mockEntityService,
		mockInboundClient,
		nil, // ouService - not needed for this test
		nil, // i18nService - not needed for this test
		nil, // cryptoSvc - not needed for this test
		nil, // serverConfigSvc - not needed for this test
		nil, // artifactLifetime - not needed for this test
		newSharingServiceStub(t),
		nil,        // authzService - not needed for this test
		nil,        // valueCapturer - not needed for this test
		nil,        // governance - not needed for this test
		nil, false, // projectValidator - not needed for this test
		discardingBus{},
	)

	// Assert
	assert.NoError(t, err)
	assert.NotNil(t, service)
	assert.Implements(t, (*ApplicationServiceInterface)(nil), service)
}

// TestParseToApplicationDTO_WithScopeClaims tests parsing with scope claims including custom claims
func (suite *InitTestSuite) TestParseToApplicationDTO_WithScopeClaims() {
	yamlData := `
id: "test-app-scope-claims"
name: "App With Scope Claims"
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: "client-456"
      scopeClaims:
        profile:
          - "name"
          - "email"
          - "customClaim"
        email:
          - "email"
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	require.Len(suite.T(), appDTO.InboundAuthConfig, 1,
		"InboundAuthConfig should have exactly 1 entry before accessing index 0")
	require.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig,
		"OAuthConfig should not be nil before accessing fields")
	require.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.ScopeClaims,
		"ScopeClaims should not be nil before accessing map keys")
	scopeClaims := appDTO.InboundAuthConfig[0].OAuthConfig.ScopeClaims
	require.Contains(suite.T(), scopeClaims, "profile", "ScopeClaims should contain 'profile' key")
	require.NotNil(suite.T(), scopeClaims["profile"], "profile scope claims should not be nil")
	assert.Len(suite.T(), scopeClaims["profile"], 3)
	assert.Contains(suite.T(), scopeClaims["profile"], "customClaim")
}

// TestParseToApplicationDTO_WithScopes tests parsing with custom scopes
func (suite *InitTestSuite) TestParseToApplicationDTO_WithScopes() {
	yamlData := `
id: "test-app-scopes"
name: "App With Scopes"
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: "client-123"
      scopes:
        - "openid"
        - "profile"
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	require.Len(suite.T(), appDTO.InboundAuthConfig, 1,
		"InboundAuthConfig should have exactly 1 entry before accessing index 0")
	require.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig,
		"OAuthConfig should not be nil before accessing fields")
	assert.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.Scopes)
	assert.Len(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.Scopes, 2)
	assert.Contains(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.Scopes, "openid")
	assert.Contains(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.Scopes, "profile")
}

// TestParseToApplicationDTO_WithUserInfo tests parsing with UserInfo configuration
func (suite *InitTestSuite) TestParseToApplicationDTO_WithUserInfo() {
	yamlData := `
id: "test-app-userinfo"
name: "App With UserInfo"
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: "client-789"
      userInfo:
        userAttributes:
          - "sub"
          - "email"
          - "name"
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	require.Len(suite.T(), appDTO.InboundAuthConfig, 1,
		"InboundAuthConfig should have exactly 1 entry before accessing index 0")
	require.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig,
		"OAuthConfig should not be nil before accessing fields")
	require.NotNil(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.UserInfo,
		"UserInfo should not be nil before accessing UserAttributes")
	assert.Len(suite.T(), appDTO.InboundAuthConfig[0].OAuthConfig.UserInfo.UserAttributes, 3)
}

// TestParseToApplicationDTO_WithAllOAuthFieldsIncludingFixedFields tests all OAuth fields
// including Scopes, UserInfo, and ScopeClaims (the fix for GitHub issue #1445)
func (suite *InitTestSuite) TestParseToApplicationDTO_WithAllOAuthFieldsIncludingFixedFields() {
	yamlData := `
id: "test-app-complete"
name: "Complete OAuth App"
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: "complete-client"
      clientSecret: "secret-value"
      redirectUris:
        - "https://example.com/callback"
      grantTypes:
        - "authorization_code"
      responseTypes:
        - "code"
      tokenEndpointAuthMethod: "client_secret_basic"
      pkceRequired: true
      publicClient: false
      token:
        idToken:
          userAttributes:
            - "sub"
            - "email"
      scopes:
        - "openid"
      userInfo:
        userAttributes:
          - "profile"
      scopeClaims:
        profile:
          - "name"
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), appDTO)
	require.NotEmpty(suite.T(), appDTO.InboundAuthConfig,
		"InboundAuthConfig should not be empty before accessing index 0")
	oauth := appDTO.InboundAuthConfig[0].OAuthConfig
	require.NotNil(suite.T(), oauth, "OAuthConfig should not be nil before accessing fields")
	assert.Equal(suite.T(), "complete-client", oauth.ClientID)
	assert.Equal(suite.T(), "secret-value", oauth.ClientSecret)
	assert.Len(suite.T(), oauth.RedirectURIs, 1)
	assert.Equal(suite.T(), "https://example.com/callback", oauth.RedirectURIs[0])
	assert.Len(suite.T(), oauth.GrantTypes, 1)
	assert.True(suite.T(), oauth.PKCERequired)
	assert.False(suite.T(), oauth.PublicClient)
	assert.NotNil(suite.T(), oauth.Token)
	// Verify the fixed fields are properly copied
	assert.NotNil(suite.T(), oauth.Scopes)
	assert.NotNil(suite.T(), oauth.UserInfo)
	assert.NotNil(suite.T(), oauth.ScopeClaims)
}

// TestParseToApplicationDTO_GithubIssue1445_CustomClaimsInScopeClaims tests the exact scenario from GitHub issue #1445
func (suite *InitTestSuite) TestParseToApplicationDTO_GithubIssue1445_CustomClaimsInScopeClaims() {
	// This is the exact scenario from the GitHub issue where scope_claims, scopes, and user_info were being dropped
	yamlData := `
id: "test-app-custom-claims"
name: "App With Custom Claims"
inboundAuthConfig:
  - type: oauth2
    config:
      clientId: "MY_APP"
      token:
        idToken:
          userAttributes:
            - "email"
            - "name"
            - "customClaim"
      scopeClaims:
        profile:
          - "name"
          - "customClaim"
        email:
          - "email"
`

	// Execute
	appDTO, err := parseToApplicationDTO([]byte(yamlData))

	// Assert
	require.NoError(suite.T(), err, "parseToApplicationDTO should not return error")
	require.NotNil(suite.T(), appDTO, "appDTO should not be nil")
	require.NotEmpty(suite.T(), appDTO.InboundAuthConfig,
		"InboundAuthConfig should not be empty before accessing index 0")
	oauth := appDTO.InboundAuthConfig[0].OAuthConfig
	require.NotNil(suite.T(), oauth, "OAuthConfig should not be nil before accessing fields")

	// Verify scope_claims are properly copied (this was the bug in issue #1445)
	assert.NotNil(suite.T(), oauth.ScopeClaims, "ScopeClaims should not be nil")
	assert.Len(suite.T(), oauth.ScopeClaims, 2, "ScopeClaims should have 2 entries (profile and email)")
	assert.Contains(suite.T(), oauth.ScopeClaims, "profile", "ScopeClaims should contain 'profile'")
	assert.Contains(suite.T(), oauth.ScopeClaims, "email", "ScopeClaims should contain 'email'")
	assert.Len(suite.T(), oauth.ScopeClaims["profile"], 2, "profile scope should have 2 claims")
	assert.Contains(suite.T(), oauth.ScopeClaims["profile"], "name", "profile scope should contain 'name'")
	assert.Contains(suite.T(), oauth.ScopeClaims["profile"], "customClaim",
		"profile scope should contain 'customClaim'")
}

// A document directory the loaders cannot read stops startup rather than leaving the deployment
// running with an application, or a sharing policy, that silently failed to load. One test per
// loader, because each returns through its own branch.

// declarativeConfig is the runtime a deployment that loads declarative resources runs with.
func (suite *InitTestSuite) declarativeConfig() {
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("", &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: true},
		Database:             newTestDBConfig(),
	}))
	createTestApplicationTables(suite.T())
}

func (suite *InitTestSuite) TestInitializeReportsAFailureLoadingApplications() {
	suite.declarativeConfig()
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	mockEntityService.On("RegisterSharedCategory", providers.EntityCategoryApp, ApplicationSharingType).Return().Once()
	mockEntityService.On("RegisterUniqueSystemAttributes", providers.EntityCategoryApp,
		[]string{fieldName, fieldClientID}).Return().Once()
	mockEntityService.On("LoadIndexedAttributes", mock.Anything).Return(nil)
	mockEntityService.On("LoadDeclarativeResources", mock.Anything).Return(assert.AnError)

	service, _, err := Initialize(
		http.NewServeMux(), nil, mockEntityService,
		inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T()),
		nil, nil, nil, nil, nil, newSharingServiceStub(suite.T()), nil, nil, nil, nil, false, discardingBus{},
	)

	assert.ErrorIs(suite.T(), err, assert.AnError)
	assert.Nil(suite.T(), service)
}

func (suite *InitTestSuite) TestInitializeReportsAFailureLoadingSharingPolicies() {
	suite.declarativeConfig()
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	mockEntityService.On("RegisterSharedCategory", providers.EntityCategoryApp, ApplicationSharingType).Return().Once()
	mockEntityService.On("RegisterUniqueSystemAttributes", providers.EntityCategoryApp,
		[]string{fieldName, fieldClientID}).Return().Once()
	mockEntityService.On("LoadIndexedAttributes", mock.Anything).Return(nil)
	mockEntityService.On("LoadDeclarativeResources", mock.Anything).Return(nil)
	mockInboundClient := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockInboundClient.On("LoadDeclarativeResources", mock.Anything, mock.Anything).Return(nil)

	sharingService := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	sharingService.EXPECT().RegisterResourceType(mock.Anything).Return().Maybe()
	sharingService.EXPECT().LoadDeclarativeResources(mock.Anything, mock.Anything).
		Return(assert.AnError).Once()

	service, _, err := Initialize(
		http.NewServeMux(), nil, mockEntityService, mockInboundClient,
		nil, nil, nil, nil, nil, sharingService, nil, nil, nil, nil, false, discardingBus{},
	)

	assert.ErrorIs(suite.T(), err, assert.AnError)
	assert.Nil(suite.T(), service)
}

func (suite *InitTestSuite) TestInitialize_RefusesANilEventBus() {
	service, exporter, err := Initialize(http.NewServeMux(), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		nil, nil, false, nil)

	suite.ErrorIs(err, errNilEventBus)
	suite.Nil(service)
	suite.Nil(exporter)
}
