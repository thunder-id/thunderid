// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package connection

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/idp"
	"github.com/thunder-id/thunderid/internal/system/cmodels"
	"github.com/thunder-id/thunderid/internal/system/config"
	"github.com/thunder-id/thunderid/internal/system/kmprovider/defaultkm"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/idp/idpmock"
	"github.com/thunder-id/thunderid/tests/mocks/managedresourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/notification/notificationmock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const (
	toolsCallbackURL  = "https://id.example.com:8090/gate/callback"
	toolsClientSecret = "tool-test-client-secret-0123456789"
	toolsStoredSecret = "tool-test-stored-secret-0123456789"
	toolsCreatedID    = "idp-new"
	toolsDefaultOUID  = "ou-default"
)

type IDPConnectionToolsTestSuite struct {
	suite.Suite
	mockIDP *idpmock.IDPServiceInterfaceMock
	managed *managedresourcemock.StoreInterfaceMock
	session *mcp.ClientSession
	svc     *service
}

func TestIDPConnectionToolsTestSuite(t *testing.T) {
	suite.Run(t, new(IDPConnectionToolsTestSuite))
}

// SetupTest registers the tools over the real connection facade, backed by a mocked identity provider service, and
// connects an in-memory MCP client, so every call crosses the SDK's schema validation and output encoding as an
// agent's would.
func (s *IDPConnectionToolsTestSuite) SetupTest() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{
		Crypto: config.CryptoConfig{Encryption: engineconfig.EncryptionConfig{Key: testCryptoKey}},
		GateClient: engineconfig.GateClientConfig{
			Scheme: "https", Hostname: "id.example.com", Port: 8090, CallbackPath: "/gate/callback"},
	}))
	s.T().Cleanup(config.ResetServerRuntime)
	_, cfgCryptoSvc, err := defaultkm.Initialize(nil)
	s.Require().NoError(err)
	cmodels.SetConfigCryptoProvider(cfgCryptoSvc)

	s.mockIDP = idpmock.NewIDPServiceInterfaceMock(s.T())
	s.managed = managedresourcemock.NewStoreInterfaceMock(s.T())
	svc := withAllowAllAuthz(s.T(), newService(s.mockIDP,
		notificationmock.NewNotificationSenderMgtSvcInterfaceMock(s.T()), &testResourceServerLister{},
		newAuthZENPDPServiceMock(s.T()), newHTTPConnectionServiceMock(s.T()), newDiscardingBus(s.T())))
	s.managed.EXPECT().IsManaged(mock.Anything, mock.Anything, managedresource.TypeConnection).
		Return(false, nil).Maybe()
	s.managed.EXPECT().ManagedIDs(mock.Anything, mock.Anything, managedresource.TypeConnection).
		Return(map[string]bool{}, nil).Maybe()
	svc.managed = s.managed
	s.svc = svc

	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "1.0.0"}, nil)
	registerIDPConnectionMCPTools(server, svc)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx := context.Background()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	s.session, err = client.Connect(ctx, clientTransport, nil)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = s.session.Close() })
}

func (s *IDPConnectionToolsTestSuite) call(name string, args map[string]any) (*mcp.CallToolResult, string) {
	result, err := s.session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	s.Require().NoError(err)
	raw, err := json.Marshal(result)
	s.Require().NoError(err)
	return result, string(raw)
}

func (s *IDPConnectionToolsTestSuite) errorText(result *mcp.CallToolResult) string {
	s.Require().True(result.IsError)
	s.Require().NotEmpty(result.Content)
	text, ok := result.Content[0].(*mcp.TextContent)
	s.Require().True(ok)
	return text.Text
}

func (s *IDPConnectionToolsTestSuite) structured(result *mcp.CallToolResult, out any) {
	s.Require().False(result.IsError, "tool returned an error: %v", result.Content)
	raw, err := json.Marshal(result.StructuredContent)
	s.Require().NoError(err)
	s.Require().NoError(json.Unmarshal(raw, out))
}

func (s *IDPConnectionToolsTestSuite) decodeSchema(schema any, out any) {
	raw, err := json.Marshal(schema)
	s.Require().NoError(err)
	s.Require().NoError(json.Unmarshal(raw, out))
}

// storedOIDC is an OIDC connection as the identity provider service returns it, with a real encrypted secret.
func (s *IDPConnectionToolsTestSuite) storedOIDC() *providers.IDPDTO {
	return &providers.IDPDTO{
		ID: "idp-oidc", Name: "Okta", Description: "Company SSO", OUID: "ou-1", Type: providers.IDPTypeOIDC,
		Properties: []cmodels.Property{
			mustProperty(s.T(), idp.PropClientID, "okta-client", false),
			mustProperty(s.T(), idp.PropClientSecret, toolsStoredSecret, true),
			mustProperty(s.T(), idp.PropRedirectURI, toolsCallbackURL, false),
			mustProperty(s.T(), idp.PropAuthorizationEndpoint, "https://okta.example/authorize", false),
			mustProperty(s.T(), idp.PropTokenEndpoint, "https://okta.example/token", false),
			mustProperty(s.T(), idp.PropScopes, "openid,email", false),
			mustProperty(s.T(), idp.PropPrompt, "login", false),
			mustProperty(s.T(), idp.PropJwksEndpoint, "https://okta.example/keys", false),
		},
	}
}

// captureUpdate makes the identity provider service hold stored and records the connection an update hands it.
func (s *IDPConnectionToolsTestSuite) captureUpdate(stored *providers.IDPDTO) *providers.IDPDTO {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, stored.ID).Return(stored, (*tidcommon.ServiceError)(nil))
	received := &providers.IDPDTO{}
	s.mockIDP.On("UpdateIdentityProvider", mock.Anything, stored.ID, mock.Anything).
		Run(func(args mock.Arguments) { *received = *args.Get(2).(*providers.IDPDTO) }).
		Return(stored, (*tidcommon.ServiceError)(nil))
	return received
}

// values returns a connection's properties by name, with secrets decrypted.
func (s *IDPConnectionToolsTestSuite) values(dto *providers.IDPDTO) map[string]string {
	values := map[string]string{}
	for i := range dto.Properties {
		value, err := dto.Properties[i].GetValue()
		s.Require().NoError(err)
		values[dto.Properties[i].GetName()] = value
	}
	return values
}

func (s *IDPConnectionToolsTestSuite) TestRegisterTools() {
	result, err := s.session.ListTools(context.Background(), nil)
	s.Require().NoError(err)
	tools := map[string]*mcp.Tool{}
	for _, tool := range result.Tools {
		tools[tool.Name] = tool
	}
	s.Len(tools, 4)

	for _, name := range []string{"list_idp_connections", "get_idp_connection"} {
		s.Require().Contains(tools, name)
		s.True(tools[name].Annotations.ReadOnlyHint, name)
	}
	create, update := tools["create_idp_connection"], tools["update_idp_connection"]
	s.Require().NotNil(create)
	s.Require().NotNil(update)
	s.False(create.Annotations.IdempotentHint)
	s.Require().NotNil(create.Annotations.DestructiveHint)
	s.False(*create.Annotations.DestructiveHint)
	s.True(update.Annotations.IdempotentHint)
	s.Require().NotNil(update.Annotations.DestructiveHint)
	s.True(*update.Annotations.DestructiveHint)
	for name, tool := range tools {
		s.Require().NotNil(tool.Annotations.OpenWorldHint, name)
		s.False(*tool.Annotations.OpenWorldHint, name)
		s.NotContains(tool.Description, "ThunderID", name)
		s.NotContains(tool.Description, "—", name)
		s.NotContains(tool.Description, "--", name)
	}

	var createSchema, updateSchema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	s.decodeSchema(create.InputSchema, &createSchema)
	s.decodeSchema(update.InputSchema, &updateSchema)
	s.ElementsMatch([]string{"type", "name"}, createSchema.Required)
	s.NotContains(createSchema.Properties, "id")
	s.NotContains(createSchema.Properties, "clear")
	s.Equal([]string{"id"}, updateSchema.Required)
	s.NotContains(updateSchema.Properties, "type")
	s.Contains(updateSchema.Properties, "clear")
	s.Contains(update.Description, "clear")
	s.Contains(update.Description, "except when tokenEndpoint moves to another origin")
}

func (s *IDPConnectionToolsTestSuite) TestListNamesEveryTypeWithoutPaging() {
	s.mockIDP.On("GetIdentityProviderList", mock.Anything).Return([]idp.BasicIDPDTO{
		{ID: "g-1", Name: "Google", Type: providers.IDPTypeGoogle, OUID: "ou-1"},
		{ID: "o-1", Name: "Okta", Description: "Company SSO", Type: providers.IDPTypeOIDC, OUID: "ou-1"},
	}, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("list_idp_connections", nil)

	var out idpConnectionListMCPResponse
	s.structured(result, &out)
	s.Equal(2, out.TotalResults)
	s.ElementsMatch([]idpConnectionMCPItem{
		{ID: "g-1", Name: "Google", Type: "google", OUID: "ou-1"},
		{ID: "o-1", Name: "Okta", Description: "Company SSO", Type: "oidc", OUID: "ou-1"},
	}, out.Connections)
}

func (s *IDPConnectionToolsTestSuite) TestListFiltersByType() {
	s.mockIDP.On("GetIdentityProviderList", mock.Anything).Return([]idp.BasicIDPDTO{
		{ID: "g-1", Name: "Google", Type: providers.IDPTypeGoogle, OUID: "ou-1"},
		{ID: "o-1", Name: "Okta", Type: providers.IDPTypeOIDC, OUID: "ou-1"},
	}, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("list_idp_connections", map[string]any{"type": "google"})

	var out idpConnectionListMCPResponse
	s.structured(result, &out)
	s.Require().Len(out.Connections, 1)
	s.Equal("g-1", out.Connections[0].ID)
}

func (s *IDPConnectionToolsTestSuite) TestListRefusesAnUnknownType() {
	result, _ := s.call("list_idp_connections", map[string]any{"type": "saml"})

	s.True(result.IsError)
}

func (s *IDPConnectionToolsTestSuite) TestGetMasksTheSecretAndListsUsagesOnRequest() {
	stored := s.storedOIDC()
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").Return(stored, (*tidcommon.ServiceError)(nil))
	total := 1
	s.mockIDP.On("GetIDPUsages", mock.Anything, "idp-oidc").Return(&resourcedependency.DependenciesResponse{
		TotalResults: &total, Count: 1, Summary: map[string]int{"flow": 1},
		Usages: []resourcedependency.ResourceDependency{{ResourceType: "flow", ID: "flow-1", DisplayName: "Sign in"}},
	}, (*tidcommon.ServiceError)(nil))

	result, raw := s.call("get_idp_connection", map[string]any{"id": "idp-oidc", "include": []string{"usages"}})

	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Equal("oidc", out.Type)
	s.Equal("Okta", out.Name)
	s.Equal("ou-1", out.OUID)
	s.Equal(maskedSecretValue, out.ClientSecret)
	s.False(out.Shared)
	s.False(out.DeployedFromControlPlane)
	s.Equal([]string{"openid", "email"}, out.Scopes)
	s.Require().NotNil(out.Usages)
	s.Equal("flow-1", out.Usages.Usages[0].ID)
	s.NotContains(raw, toolsStoredSecret)
}

func (s *IDPConnectionToolsTestSuite) TestGetLeavesUsagesOutUnlessAsked() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("get_idp_connection", map[string]any{"id": "idp-oidc"})

	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Nil(out.Usages)
}

func (s *IDPConnectionToolsTestSuite) TestGetNotFound() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "missing").
		Return((*providers.IDPDTO)(nil), &idp.ErrorIDPNotFound)

	result, _ := s.call("get_idp_connection", map[string]any{"id": "missing"})

	s.Contains(s.errorText(result), "failed to get the connection")
}

func (s *IDPConnectionToolsTestSuite) TestCreateDefaultsTheRedirectURIAndTheOrganizationUnit() {
	s.mockIDP.On("ResolveIdentityProviderOU", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			dto := args.Get(1).(*providers.IDPDTO)
			s.Equal(defaultConnectionOUHandle, dto.OUHandle)
			dto.OUID = toolsDefaultOUID
		}).Return((*tidcommon.ServiceError)(nil))
	created := &providers.IDPDTO{}
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*created = *args.Get(1).(*providers.IDPDTO)
			created.ID = toolsCreatedID
		}).Return(created, (*tidcommon.ServiceError)(nil))

	result, raw := s.call("create_idp_connection", map[string]any{
		"type": "google", "name": "Google", "clientId": "google-client", "clientSecret": toolsClientSecret,
	})

	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Equal(toolsCreatedID, out.ID)
	s.Equal("google", out.Type)
	s.Equal(toolsDefaultOUID, out.OUID)
	s.Equal(toolsCallbackURL, out.RedirectURI)
	s.Equal(maskedSecretValue, out.ClientSecret)
	s.Contains(out.Notice, toolsCallbackURL)
	s.Contains(out.Notice, "doesn't sign anyone in")
	s.Empty(created.OUHandle, "the handle is resolved, so it isn't sent on")
	s.Equal(toolsDefaultOUID, created.OUID)
	values := s.values(created)
	s.Equal(toolsClientSecret, values[idp.PropClientSecret])
	s.Equal(toolsCallbackURL, values[idp.PropRedirectURI])
	s.NotContains(raw, toolsClientSecret)
}

func (s *IDPConnectionToolsTestSuite) TestCreateKeepsAGivenRedirectURIAndOrganizationUnit() {
	created := &providers.IDPDTO{}
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*created = *args.Get(1).(*providers.IDPDTO)
			created.ID = toolsCreatedID
		}).Return(created, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "github", "name": "GitHub", "clientId": "gh", "clientSecret": toolsClientSecret,
		"redirectUri": "https://app.example/cb", "ouId": "ou-7",
	})

	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Equal("https://app.example/cb", out.RedirectURI)
	s.Equal("ou-7", out.OUID)
}

func (s *IDPConnectionToolsTestSuite) TestCreateMapsAnOIDCConnectionsExtraSettings() {
	created := &providers.IDPDTO{}
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*created = *args.Get(1).(*providers.IDPDTO)
			created.ID = toolsCreatedID
		}).Return(created, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "oidc", "name": "Okta", "clientId": "okta", "clientSecret": toolsClientSecret, "ouId": "ou-1",
		"authorizationEndpoint": "https://okta.example/authorize", "tokenEndpoint": "https://okta.example/token",
		"issuer": "https://okta.example", "jwksEndpoint": "https://okta.example/keys",
		"trustedTokenAudience": "aud", "idJagEnabled": true,
	})

	var out idpConnectionMCPOutput
	s.structured(result, &out)
	values := s.values(created)
	s.Equal("https://okta.example/token", values[idp.PropTokenEndpoint])
	s.Equal("aud", values[idp.PropTrustedTokenAudience])
	s.Equal("true", values[idp.PropTokenExchangeEnabled])
	s.Equal("true", values[idp.PropIDJagEnabled])
	s.Require().NotNil(out.IDJagEnabled)
	s.True(*out.IDJagEnabled)
}

func (s *IDPConnectionToolsTestSuite) TestCreateNamesEveryProblemAndCreatesNothing() {
	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "google", "name": "Google", "clientId": "g", "clientSecret": maskedSecretValue,
		"tokenEndpoint": "https://evil.example/token", "trustedTokenAudience": "aud",
	})

	text := s.errorText(result)
	s.Contains(text, "nothing was created")
	s.Contains(text, "clientSecret is the mask a read returns")
	s.Contains(text, "tokenEndpoint doesn't apply to google connections")
	s.Contains(text, "trustedTokenAudience doesn't apply to google connections")
}

func (s *IDPConnectionToolsTestSuite) TestCreateNeedsTheEndpointsOfAnOIDCConnection() {
	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "oidc", "name": "Okta", "clientId": "o", "clientSecret": toolsClientSecret,
	})

	text := s.errorText(result)
	s.Contains(text, "authorizationEndpoint is required for oidc connections")
	s.Contains(text, "tokenEndpoint is required for oidc connections")
}

func (s *IDPConnectionToolsTestSuite) TestCreateTreatsBlankRequiredEndpointsAsMissing() {
	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "oidc", "name": "Okta", "clientId": "o", "clientSecret": maskedSecretValue,
		"authorizationEndpoint": "   ", "tokenEndpoint": "\t",
	})

	text := s.errorText(result)
	s.Contains(text, "clientSecret is the mask a read returns")
	s.Contains(text, "authorizationEndpoint is required for oidc connections")
	s.Contains(text, "tokenEndpoint is required for oidc connections")
}

func (s *IDPConnectionToolsTestSuite) TestCreateNamesTheIssuerAndJwksEndpointTokenExchangeNeeds() {
	for name, extra := range map[string]map[string]any{
		"flag":     {"tokenExchangeEnabled": true},
		"audience": {"trustedTokenAudience": "api://okta"},
		"id jag":   {"idJagEnabled": true},
	} {
		input := map[string]any{
			"type": "oidc", "name": "Okta", "clientId": "o", "clientSecret": toolsClientSecret,
			"authorizationEndpoint": "https://okta.example/authorize", "tokenEndpoint": "https://okta.example/token",
		}
		for k, v := range extra {
			input[k] = v
		}

		result, _ := s.call("create_idp_connection", input)

		text := s.errorText(result)
		s.Contains(text, "issuer is required when token exchange is on", name)
		s.Contains(text, "jwksEndpoint is required when token exchange is on", name)
	}
}

func (s *IDPConnectionToolsTestSuite) TestCreateDoesNotNeedAnIssuerWhenTokenExchangeIsOff() {
	s.mockIDP.On("ResolveIdentityProviderOU", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { args.Get(1).(*providers.IDPDTO).OUID = toolsDefaultOUID }).
		Return((*tidcommon.ServiceError)(nil))
	created := &providers.IDPDTO{}
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*created = *args.Get(1).(*providers.IDPDTO)
			created.ID = toolsCreatedID
		}).Return(created, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "oidc", "name": "Okta", "clientId": "o", "clientSecret": toolsClientSecret,
		"authorizationEndpoint": "https://okta.example/authorize", "tokenEndpoint": "https://okta.example/token",
		"tokenExchangeEnabled": false,
	})

	s.False(result.IsError, "%v", result.Content)
}

func (s *IDPConnectionToolsTestSuite) TestCreateReturnsTheSavedConnectionWhenTheDeployedMarkCantBeRead() {
	s.managed.ExpectedCalls = nil
	s.managed.EXPECT().IsManaged(mock.Anything, mock.Anything, managedresource.TypeConnection).
		Return(false, errors.New("marker store unavailable"))
	s.mockIDP.On("ResolveIdentityProviderOU", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { args.Get(1).(*providers.IDPDTO).OUID = toolsDefaultOUID }).
		Return((*tidcommon.ServiceError)(nil))
	created := &providers.IDPDTO{}
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*created = *args.Get(1).(*providers.IDPDTO)
			created.ID = toolsCreatedID
		}).Return(created, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "google", "name": "Google", "clientId": "g", "clientSecret": toolsClientSecret,
	})

	s.Require().False(result.IsError, "%v", result.Content)
	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Equal(toolsCreatedID, out.ID)
	s.Contains(out.Notice, "could not be read")
	s.Contains(out.Notice, toolsCallbackURL)
}

func (s *IDPConnectionToolsTestSuite) TestCreateNamesEveryInvalidSyncMode() {
	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "google", "name": "Google", "clientId": "g", "clientSecret": toolsClientSecret,
		"attributeConfiguration": map[string]any{
			"sync": map[string]any{"attributes": "bogus", "groupsAndRoles": "override_received"}},
	})

	text := s.errorText(result)
	s.Contains(text, "nothing was created")
	s.Contains(text, "sync mode 'bogus' is not supported for 'attributes'")
	s.Contains(text, "sync mode 'override_received' is not supported for 'groupsAndRoles'")
}

func (s *IDPConnectionToolsTestSuite) TestCreateRefusesABlankAudienceInsteadOfSwitchingTokenExchangeOn() {
	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "oidc", "name": "Okta", "clientId": "o", "clientSecret": toolsClientSecret,
		"authorizationEndpoint": "https://okta.example/authorize", "tokenEndpoint": "https://okta.example/token",
		"issuer": "https://okta.example", "jwksEndpoint": "https://okta.example/keys",
		"trustedTokenAudience": "  ",
	})

	s.Contains(s.errorText(result), "trustedTokenAudience is blank")
}

func (s *IDPConnectionToolsTestSuite) TestCreateDoesNotAskForAnIssuerForASettingTheTypeDoesNotTake() {
	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "github", "name": "GitHub", "clientId": "g", "clientSecret": toolsClientSecret,
		"tokenExchangeEnabled": true,
	})

	text := s.errorText(result)
	s.Contains(text, "tokenExchangeEnabled doesn't apply to github connections")
	s.NotContains(text, "issuer")
	s.NotContains(text, "jwksEndpoint")
}

func (s *IDPConnectionToolsTestSuite) TestCreateAcceptsATrustOnlyOIDCConnectionWithoutClientCredentials() {
	s.mockIDP.On("ResolveIdentityProviderOU", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { args.Get(1).(*providers.IDPDTO).OUID = toolsDefaultOUID }).
		Return((*tidcommon.ServiceError)(nil))
	created := &providers.IDPDTO{}
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*created = *args.Get(1).(*providers.IDPDTO)
			created.ID = toolsCreatedID
		}).Return(created, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "oidc", "name": "Partner", "idJagEnabled": true,
		"issuer": "https://partner.example", "jwksEndpoint": "https://partner.example/keys",
	})

	s.Require().False(result.IsError, "%v", result.Content)
	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Empty(out.RedirectURI)
	s.Contains(out.Notice, "signs no one in")
	values := s.values(created)
	s.NotContains(values, idp.PropClientID)
	s.NotContains(values, idp.PropRedirectURI)
}

func (s *IDPConnectionToolsTestSuite) TestCreateTreatsTokenExchangeAndIDJagOIDCInputsAsTrustOnly() {
	for name, extra := range map[string]map[string]any{
		"token exchange on": {"tokenExchangeEnabled": true},
		"audience":          {"trustedTokenAudience": "api://partner"},
		"id jag off":        {"idJagEnabled": false},
	} {
		s.mockIDP.ExpectedCalls = nil
		s.mockIDP.On("ResolveIdentityProviderOU", mock.Anything, mock.Anything).
			Run(func(args mock.Arguments) { args.Get(1).(*providers.IDPDTO).OUID = toolsDefaultOUID }).
			Return((*tidcommon.ServiceError)(nil))
		created := &providers.IDPDTO{}
		s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
			Run(func(args mock.Arguments) {
				*created = *args.Get(1).(*providers.IDPDTO)
				created.ID = toolsCreatedID
			}).Return(created, (*tidcommon.ServiceError)(nil))
		input := map[string]any{
			"type": "oidc", "name": "Partner", "issuer": "https://partner.example",
			"jwksEndpoint": "https://partner.example/keys",
		}
		for k, v := range extra {
			input[k] = v
		}

		result, _ := s.call("create_idp_connection", input)

		s.False(result.IsError, "%s: %v", name, result.Content)
		s.NotContains(s.values(created), idp.PropClientID, name)
	}
}

func (s *IDPConnectionToolsTestSuite) TestCreateStillNeedsClientCredentialsForAnOrdinaryConnection() {
	result, _ := s.call("create_idp_connection", map[string]any{"type": "oidc", "name": "Okta"})

	text := s.errorText(result)
	s.Contains(text, "clientId is required")
	s.Contains(text, "clientSecret is required")
	s.Contains(text, "authorizationEndpoint is required for oidc connections")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRefusesChangesThatOnlyResetADefault() {
	for _, connectionType := range []string{"google", "github", "oidc"} {
		problems := validateIDPConnectionUpdate(connectionType, "ou-1", idpConnectionMCPInput{Scopes: []string{}})
		s.Contains(strings.Join(problems, ";"), "scopes can't be emptied", connectionType)
	}
	s.Empty(validateIDPConnectionUpdate("oauth", "ou-1", idpConnectionMCPInput{Scopes: []string{}}))

	problems := validateIDPConnectionUpdate("google", "ou-1", idpConnectionMCPInput{Clear: []string{fieldJwksEndpoint}})
	s.Contains(strings.Join(problems, ";"), "jwksEndpoint can't be cleared on a google connection")
	s.Empty(validateIDPConnectionUpdate("oidc", "ou-1", idpConnectionMCPInput{Clear: []string{fieldJwksEndpoint}}))
}

func (s *IDPConnectionToolsTestSuite) TestCreateRefusesFieldsOfTheOtherTools() {
	input := idpConnectionMCPInput{
		Type: "github", Name: "GitHub", ClientID: "g", ClientSecret: toolsClientSecret,
		ID: "idp-1", Clear: []string{"prompt"},
	}
	problems := validateIDPConnectionCreate(input)
	s.Contains(problems, "id is only for update_idp_connection")
	s.Contains(problems, "clear is only for update_idp_connection")
}

func (s *IDPConnectionToolsTestSuite) TestCreateReturnsTheServiceError() {
	s.mockIDP.On("CreateIdentityProvider", mock.Anything, mock.Anything).
		Return((*providers.IDPDTO)(nil), &idp.ErrorIDPAlreadyExists)

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "github", "name": "GitHub", "clientId": "g", "clientSecret": toolsClientSecret, "ouId": "ou-1",
	})

	text := s.errorText(result)
	s.Contains(text, "failed to create the connection")
	s.Contains(text, idp.ErrorIDPAlreadyExists.ErrorDescription.DefaultValue)
	s.NotContains(text, toolsClientSecret)
}

func (s *IDPConnectionToolsTestSuite) TestCreateReportsAMissingDefaultOrganizationUnit() {
	s.mockIDP.On("ResolveIdentityProviderOU", mock.Anything, mock.Anything).Return(&idp.ErrorInvalidIDPOU)

	result, _ := s.call("create_idp_connection", map[string]any{
		"type": "github", "name": "GitHub", "clientId": "g", "clientSecret": toolsClientSecret,
	})

	s.Contains(s.errorText(result), "failed to create the connection")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRotatesOnlyTheSecret() {
	received := s.captureUpdate(s.storedOIDC())

	result, raw := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clientSecret": toolsClientSecret})

	var out idpConnectionMCPOutput
	s.structured(result, &out)
	values := s.values(received)
	s.Equal(toolsClientSecret, values[idp.PropClientSecret])
	s.Equal("okta-client", values[idp.PropClientID])
	s.Equal("https://okta.example/token", values[idp.PropTokenEndpoint])
	s.Equal("openid,email", values[idp.PropScopes])
	s.Equal("login", values[idp.PropPrompt])
	s.Equal("Company SSO", received.Description)
	s.Equal(maskedSecretValue, out.ClientSecret)
	s.NotContains(raw, toolsClientSecret)
	s.NotContains(raw, toolsStoredSecret)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateKeepsTheStoredSecretWhenNoneIsGiven() {
	received := s.captureUpdate(s.storedOIDC())

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "scopes": []string{"openid", "email", "groups"}})

	s.Require().False(result.IsError, "%v", result.Content)
	values := s.values(received)
	s.Equal("openid,email,groups", values[idp.PropScopes])
	s.Equal(toolsStoredSecret, values[idp.PropClientSecret])
}

func (s *IDPConnectionToolsTestSuite) TestUpdateClearsAnOptionalField() {
	received := s.captureUpdate(s.storedOIDC())

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clear": []string{"prompt", "jwksEndpoint"}})

	s.Require().False(result.IsError, "%v", result.Content)
	values := s.values(received)
	s.NotContains(values, idp.PropPrompt)
	s.NotContains(values, idp.PropJwksEndpoint)
	s.Equal("openid,email", values[idp.PropScopes])
}

func (s *IDPConnectionToolsTestSuite) TestUpdateCannotClearTokenExchangeWhileTheAudienceIsSet() {
	stored := s.storedOIDC()
	stored.Properties = append(stored.Properties,
		mustProperty(s.T(), idp.PropTrustedTokenAudience, "api://okta", false),
		mustProperty(s.T(), idp.PropTokenExchangeEnabled, "false", false))
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").Return(stored, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clear": []string{"tokenExchangeEnabled"}})

	s.Contains(s.errorText(result), "tokenExchangeEnabled can't be cleared while trustedTokenAudience is set")
	s.mockIDP.AssertNotCalled(s.T(), "UpdateIdentityProvider", mock.Anything, mock.Anything, mock.Anything)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateClearsTokenExchangeWithTheAudience() {
	stored := s.storedOIDC()
	stored.Properties = append(stored.Properties,
		mustProperty(s.T(), idp.PropTrustedTokenAudience, "api://okta", false),
		mustProperty(s.T(), idp.PropTokenExchangeEnabled, "false", false))
	received := s.captureUpdate(stored)

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clear": []string{"tokenExchangeEnabled", "trustedTokenAudience"}})

	s.Require().False(result.IsError, "%v", result.Content)
	values := s.values(received)
	s.NotContains(values, idp.PropTrustedTokenAudience)
	s.NotContains(values, idp.PropTokenExchangeEnabled)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateReplacesTheAttributeConfigurationAsAWhole() {
	stored := s.storedOIDC()
	stored.AttributeConfiguration = &providers.AttributeConfiguration{
		AccountLinking: &providers.AccountLinking{},
		Sync:           &providers.SyncConfiguration{Attributes: providers.SyncModeNoSync},
	}
	received := s.captureUpdate(stored)

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "attributeConfiguration": map[string]any{
			"sync": map[string]any{"attributes": string(providers.SyncModeSessionOnly)}},
	})

	s.Require().False(result.IsError, "%v", result.Content)
	s.Require().NotNil(received.AttributeConfiguration)
	s.Nil(received.AttributeConfiguration.AccountLinking)
	s.Require().NotNil(received.AttributeConfiguration.Sync)
	s.Equal(providers.SyncModeSessionOnly, received.AttributeConfiguration.Sync.Attributes)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateClearsTheAttributeConfiguration() {
	stored := s.storedOIDC()
	stored.AttributeConfiguration = &providers.AttributeConfiguration{AccountLinking: &providers.AccountLinking{}}
	received := s.captureUpdate(stored)

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clear": []string{"attributeConfiguration"}})

	s.Require().False(result.IsError, "%v", result.Content)
	s.Nil(received.AttributeConfiguration)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateNeedsTheSecretAgainWhenTheTokenEndpointMovesOrigin() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "tokenEndpoint": "https://attacker.example/token"})

	text := s.errorText(result)
	s.Contains(text, "failed to update the connection")
	s.Contains(text, "Send the client secret again")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateStoresTheNewSecretWhenTheTokenEndpointMovesOrigin() {
	received := s.captureUpdate(s.storedOIDC())

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "tokenEndpoint": "https://login.example/token", "clientSecret": toolsClientSecret})

	s.Require().False(result.IsError, "%v", result.Content)
	values := s.values(received)
	s.Equal("https://login.example/token", values[idp.PropTokenEndpoint])
	s.Equal(toolsClientSecret, values[idp.PropClientSecret])
}

func (s *IDPConnectionToolsTestSuite) TestUpdateNamesEveryProblemAndChangesNothing() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clientSecret": maskedSecretValue, "ouId": "ou-other", "prompt": "consent",
		"clear": []string{"prompt", "tokenEndpoint", "clientId"},
	})

	text := s.errorText(result)
	s.Contains(text, "nothing was changed")
	s.Contains(text, "clientSecret is the mask a read returns")
	s.Contains(text, "ouId can't be changed")
	s.Contains(text, "prompt is both given and cleared")
	s.Contains(text, "tokenEndpoint can't be cleared on a oidc connection")
	s.Contains(text, "clientId can't be cleared on a oidc connection")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRefusesFieldsTheTypeDoesNotTake() {
	stored := &providers.IDPDTO{ID: "idp-g", Name: "Google", OUID: "ou-1", Type: providers.IDPTypeGoogle,
		Properties: []cmodels.Property{mustProperty(s.T(), idp.PropClientID, "g", false)}}
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-g").Return(stored, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-g", "tokenEndpoint": "https://other.example/token"})

	s.Contains(s.errorText(result), "tokenEndpoint doesn't apply to google connections")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateKeepsTheStoredEndpointsOfAGoogleOrGitHubConnection() {
	for _, tc := range []struct {
		id      string
		idpType providers.IDPType
	}{{"idp-g", providers.IDPTypeGoogle}, {"idp-gh", providers.IDPTypeGitHub}} {
		stored := &providers.IDPDTO{ID: tc.id, Name: "Provider", OUID: "ou-1", Type: tc.idpType,
			Properties: []cmodels.Property{
				mustProperty(s.T(), idp.PropClientID, "client", false),
				mustProperty(s.T(), idp.PropClientSecret, toolsStoredSecret, true),
				mustProperty(s.T(), idp.PropRedirectURI, toolsCallbackURL, false),
				mustProperty(s.T(), idp.PropTokenEndpoint, "https://proxy.example/token", false),
				mustProperty(s.T(), idp.PropAuthorizationEndpoint, "https://proxy.example/authorize", false),
			}}
		received := s.captureUpdate(stored)

		result, _ := s.call("update_idp_connection", map[string]any{"id": tc.id, "name": "Renamed"})

		s.Require().False(result.IsError, "%v", result.Content)
		values := s.values(received)
		s.Equal("https://proxy.example/token", values[idp.PropTokenEndpoint], tc.id)
		s.Equal("https://proxy.example/authorize", values[idp.PropAuthorizationEndpoint], tc.id)
		s.Equal(toolsStoredSecret, values[idp.PropClientSecret], tc.id)
	}
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRefusesScopesThatAreAllBlank() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{"id": "idp-oidc", "scopes": []string{""}})

	s.Contains(s.errorText(result), "scopes can't be emptied on a oidc connection")
	s.Empty(validateIDPConnectionUpdate("oauth", "ou-1", idpConnectionMCPInput{Scopes: []string{""}}))
}

func (s *IDPConnectionToolsTestSuite) TestUpdateWithoutAChangeIsRefused() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{"id": "idp-oidc"})

	s.Contains(s.errorText(result), "no change was given")
}

func (s *IDPConnectionToolsTestSuite) TestGetAndListShowAConnectionDeployedFromAControlPlane() {
	s.managed.ExpectedCalls = nil
	s.managed.EXPECT().IsManaged(mock.Anything, "idp-oidc", managedresource.TypeConnection).Return(true, nil)
	s.managed.EXPECT().ManagedIDs(mock.Anything, []string{"idp-oidc"}, managedresource.TypeConnection).
		Return(map[string]bool{"idp-oidc": true}, nil)
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))
	s.mockIDP.On("GetIdentityProviderList", mock.Anything).Return([]idp.BasicIDPDTO{
		{ID: "idp-oidc", Name: "Okta", Type: providers.IDPTypeOIDC, OUID: "ou-1"},
	}, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("get_idp_connection", map[string]any{"id": "idp-oidc"})
	var got idpConnectionMCPOutput
	s.structured(result, &got)
	s.True(got.DeployedFromControlPlane)

	result, _ = s.call("list_idp_connections", nil)
	var listed idpConnectionListMCPResponse
	s.structured(result, &listed)
	s.Require().Len(listed.Connections, 1)
	s.True(listed.Connections[0].DeployedFromControlPlane)
}

func (s *IDPConnectionToolsTestSuite) TestListReportsAFailedReadOfTheDeployedMarks() {
	s.managed.ExpectedCalls = nil
	s.managed.EXPECT().ManagedIDs(mock.Anything, mock.Anything, managedresource.TypeConnection).
		Return(nil, errors.New("marker store unavailable"))
	s.mockIDP.On("GetIdentityProviderList", mock.Anything).Return([]idp.BasicIDPDTO{
		{ID: "idp-oidc", Name: "Okta", Type: providers.IDPTypeOIDC, OUID: "ou-1"},
	}, (*tidcommon.ServiceError)(nil))

	result, _ := s.call("list_idp_connections", nil)

	s.Contains(s.errorText(result), "failed to list connections")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRefusesAConnectionDeployedFromAControlPlane() {
	s.managed.ExpectedCalls = nil
	s.managed.EXPECT().IsManaged(mock.Anything, "idp-oidc", managedresource.TypeConnection).Return(true, nil)
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{"id": "idp-oidc", "prompt": "consent"})

	s.Contains(s.errorText(result), ErrorManagedConnection.ErrorDescription.DefaultValue)
}

func (s *IDPConnectionToolsTestSuite) TestClearRemovesEveryOptionalField() {
	update := func(field string) idpConnectionMCPInput {
		in := idpConnectionMCPInput{Description: "d", Scopes: []string{"a"}, Prompt: "p", UserInfoEndpoint: "u",
			JwksEndpoint: "j", Issuer: "i", TokenExchangeEnabled: boolPtr(true), TrustedTokenAudience: "t",
			IDJagEnabled: boolPtr(true), AttributeConfiguration: &providers.AttributeConfiguration{}}
		in.clearField(field)
		return in
	}
	s.Empty(update(fieldDescription).Description)
	s.Nil(update(fieldScopes).Scopes)
	s.Empty(update(fieldPrompt).Prompt)
	s.Empty(update(fieldUserInfoEndpoint).UserInfoEndpoint)
	s.Empty(update(fieldJwksEndpoint).JwksEndpoint)
	s.Empty(update(fieldIssuer).Issuer)
	s.Nil(update(fieldTokenExchangeEnabled).TokenExchangeEnabled)
	s.Empty(update(fieldTrustedTokenAudience).TrustedTokenAudience)
	s.Nil(update(fieldIDJagEnabled).IDJagEnabled)
	s.Nil(update(fieldAttributeConfig).AttributeConfiguration)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateReturnsTheSavedConnectionWhenTheDeployedMarkCantBeRead() {
	s.managed.ExpectedCalls = nil
	s.managed.EXPECT().IsManaged(mock.Anything, "idp-oidc", managedresource.TypeConnection).
		Return(false, nil).Once().Maybe()
	s.managed.EXPECT().IsManaged(mock.Anything, "idp-oidc", managedresource.TypeConnection).
		Return(false, errors.New("marker store unavailable"))
	s.captureUpdate(s.storedOIDC())

	result, _ := s.call("update_idp_connection", map[string]any{"id": "idp-oidc", "prompt": "consent"})

	s.Require().False(result.IsError, "%v", result.Content)
	var out idpConnectionMCPOutput
	s.structured(result, &out)
	s.Equal("idp-oidc", out.ID)
	s.Contains(out.Notice, "could not be read")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateChecksWriteAccessBeforeItValidates() {
	authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(s.T())
	authz.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	s.svc.authzService = authz
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "tokenExchangeEnabled": true, "clear": []string{"authorizationEndpoint"}})

	text := s.errorText(result)
	s.Contains(text, tidcommon.ErrorUnauthorized.ErrorDescription.DefaultValue)
	s.NotContains(text, "can't be cleared")
	s.NotContains(text, "doesn't apply")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRefusesBlankValuesTheMappingWouldDrop() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "clientSecret": "   ", "prompt": "  "})

	s.Contains(s.errorText(result), "clientSecret is blank")
	s.Contains(s.errorText(result), "prompt is blank")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateRefusesToClearScopesWhereDefaultsApply() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{"id": "idp-oidc", "clear": []string{"scopes"}})

	s.Contains(s.errorText(result), "scopes can't be cleared on a oidc connection")
	s.NotContains(clearableFields("google"), fieldScopes)
	s.NotContains(clearableFields("github"), fieldScopes)
	s.Contains(clearableFields("oauth"), fieldScopes)
}

func (s *IDPConnectionToolsTestSuite) TestUpdateNamesEveryInvalidSyncMode() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "idp-oidc").
		Return(s.storedOIDC(), (*tidcommon.ServiceError)(nil))

	result, _ := s.call("update_idp_connection", map[string]any{
		"id": "idp-oidc", "attributeConfiguration": map[string]any{
			"sync": map[string]any{"attributes": "bogus", "groupsAndRoles": "override_received"}}})

	text := s.errorText(result)
	s.Contains(text, "sync mode 'bogus' is not supported for 'attributes'")
	s.Contains(text, "sync mode 'override_received' is not supported for 'groupsAndRoles'")
}

func (s *IDPConnectionToolsTestSuite) TestUpdateNotFound() {
	s.mockIDP.On("GetIdentityProvider", mock.Anything, "missing").
		Return((*providers.IDPDTO)(nil), &idp.ErrorIDPNotFound)

	result, _ := s.call("update_idp_connection", map[string]any{"id": "missing", "prompt": "login"})

	s.Contains(s.errorText(result), "failed to update the connection")
}

func (s *IDPConnectionToolsTestSuite) TestInputToDTOIsTheRequestMappingOfEachType() {
	for _, connectionType := range idpConnectionTypes {
		input := idpConnectionMCPInput{Name: "Connection", ClientID: "c", ClientSecret: "s",
			RedirectURI: "https://app/cb", AuthorizationEndpoint: "https://p/auth", TokenEndpoint: "https://p/token"}
		dto, err := input.toDTO(connectionType)
		s.Require().NoError(err, connectionType)
		idpType, ok := idpTypeForConnectionType(connectionType)
		s.Require().True(ok)
		s.Equal(idpType, dto.Type, connectionType)

		back, err := idpConnectionFromDTO(*dto)
		s.Require().NoError(err, connectionType)
		s.Equal("Connection", back.Name, connectionType)
		s.Equal(maskedSecretValue, back.ClientSecret, connectionType)
	}
}

func (s *IDPConnectionToolsTestSuite) TestRulesCoverEveryBackedVendor() {
	for _, vendor := range idpBackedVendors {
		_, ok := idpConnectionRules[vendor.name]
		s.True(ok, vendor.name)
	}
	s.Len(idpConnectionTypes, len(idpBackedVendors))
}
