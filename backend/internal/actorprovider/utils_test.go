// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package actorprovider

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/entityprovider"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/tests/mocks/actorprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/rolemock"
)

type UtilsTestSuite struct {
	suite.Suite
	mockInbound *inboundclientmock.InboundClientServiceInterfaceMock
	mockEntity  *entityprovidermock.EntityProviderInterfaceMock
	provider    providers.ActorProvider
}

func TestUtilsTestSuite(t *testing.T) {
	suite.Run(t, new(UtilsTestSuite))
}

func (s *UtilsTestSuite) SetupTest() {
	s.mockInbound = inboundclientmock.NewInboundClientServiceInterfaceMock(s.T())
	s.mockEntity = entityprovidermock.NewEntityProviderInterfaceMock(s.T())
	s.provider = Initialize(s.mockInbound, s.mockEntity, managermock.NewAuthnProviderManagerMock(s.T()),
		rolemock.NewRoleServiceInterfaceMock(s.T()), nil, nil)
}

func (s *UtilsTestSuite) TestBuildApplication_Success() {
	client := &inboundmodel.InboundClient{
		ID: "app-1",
		Properties: map[string]interface{}{
			"metadata": map[string]interface{}{"key": "value"},
		},
	}
	attrs, _ := json.Marshal(map[string]interface{}{"name": "My App", "clientId": "public-client"})
	entity := &providers.Entity{ID: "app-1", SystemAttributes: attrs}

	s.mockInbound.On("GetInboundClientByEntityID", mock.Anything, "app-1").Return(client, nil)
<<<<<<< HEAD
	s.mockEntity.On("GetEntityProfile", mock.Anything, "app-1").
		Return(entity, (*entityprovider.EntityProviderError)(nil))
=======
	s.mockEntity.On("GetEntity", mock.Anything, "app-1").Return(entity, (*entityprovider.EntityProviderError)(nil))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	app, svcErr := BuildApplication(context.Background(), s.provider, "app-1")

	s.Nil(svcErr)
	s.Equal("app-1", app.ID)
	s.Equal("My App", app.Name)
	s.Equal("value", app.Metadata["key"])
	s.Require().Len(app.InboundAuthConfig, 1)
	s.Equal("public-client", app.InboundAuthConfig[0].OAuthConfig.ClientID)
}

func (s *UtilsTestSuite) TestBuildApplication_NilClient() {
	mockProvider := actorprovidermock.NewActorProviderMock(s.T())
	mockProvider.EXPECT().GetInboundClientByID(mock.Anything, "app-1").
		Return((*providers.InboundClient)(nil), (*tidcommon.ServiceError)(nil))

	app, svcErr := BuildApplication(context.Background(), mockProvider, "app-1")

	s.Nil(app)
	s.Equal(ErrorActorNotFound.Code, svcErr.Code)
}

func (s *UtilsTestSuite) TestBuildApplication_EntityLoadError() {
	client := &inboundmodel.InboundClient{ID: "app-1"}
	s.mockInbound.On("GetInboundClientByEntityID", mock.Anything, "app-1").Return(client, nil)
<<<<<<< HEAD
	s.mockEntity.On("GetEntityProfile", mock.Anything, "app-1").Return(
=======
	s.mockEntity.On("GetEntity", mock.Anything, "app-1").Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		(*providers.Entity)(nil),
		entityprovider.NewEntityProviderError("INTERNAL_ERROR", "boom", ""))

	app, svcErr := BuildApplication(context.Background(), s.provider, "app-1")

	s.Nil(app)
	s.NotNil(svcErr)
}

func (s *UtilsTestSuite) TestBuildApplication_EntityNotFound() {
	client := &inboundmodel.InboundClient{ID: "app-1", AllowedUserTypes: []string{"customer"}}
	s.mockInbound.On("GetInboundClientByEntityID", mock.Anything, "app-1").Return(client, nil)
<<<<<<< HEAD
	s.mockEntity.On("GetEntityProfile", mock.Anything, "app-1").Return(
=======
	s.mockEntity.On("GetEntity", mock.Anything, "app-1").Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		(*providers.Entity)(nil),
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "missing", ""))

	app, svcErr := BuildApplication(context.Background(), s.provider, "app-1")

	s.Nil(svcErr)
	s.Equal("app-1", app.ID)
	s.Equal([]string{"customer"}, app.AllowedUserTypes)
}

func (s *UtilsTestSuite) TestBuildApplicationMetadata_NilEntityAndProps() {
	meta := BuildApplicationMetadata("app-1", nil, nil)
	s.Equal("app-1", meta.ID)
	s.Empty(meta.Name)
}

func (s *UtilsTestSuite) TestBuildApplicationMetadata_InvalidEntityJSON() {
	entity := &providers.Entity{SystemAttributes: []byte("not-json")}
	meta := BuildApplicationMetadata("app-1", entity, nil)
	s.Equal("app-1", meta.ID)
	s.Empty(meta.Name)
}

func (s *UtilsTestSuite) TestAssembleApplication_NoClientID() {
	client := &providers.InboundClient{ID: "app-1"}
	app := assembleApplication(client, nil)
	s.Equal("app-1", app.ID)
	s.Empty(app.InboundAuthConfig)
}

func (s *UtilsTestSuite) TestAssembleApplication_CarriesFlowIDs() {
	client := &providers.InboundClient{
		ID:            "app-1",
		AuthFlowID:    "auth-flow",
		SignOutFlowID: "signout-flow",
	}

	app := assembleApplication(client, nil)

	s.Equal("auth-flow", app.AuthFlowID)
	s.Equal("signout-flow", app.SignOutFlowID)
}

func (s *UtilsTestSuite) TestAssembleApplication_CarriesThemeID() {
	client := &providers.InboundClient{ID: "app-1", ThemeID: "theme-1"}

	app := assembleApplication(client, nil)

	s.Equal("theme-1", app.ThemeID)
}

func (s *UtilsTestSuite) TestAssembleApplication_CarriesEntityCategory() {
	client := &providers.InboundClient{ID: "agent-1"}
	entity := &providers.Entity{ID: "agent-1", Category: providers.EntityCategoryAgent}

	app := assembleApplication(client, entity)

	s.Equal(providers.EntityCategoryAgent, app.EntityCategory)
}

func (s *UtilsTestSuite) TestAssembleApplication_CarriesOUAndType() {
	client := &providers.InboundClient{ID: "app-1", Properties: map[string]interface{}{"type": "browser"}}
	entity := &providers.Entity{ID: "app-1", Category: providers.EntityCategoryApp, OUID: "ou-1"}

	app := assembleApplication(client, entity)

	s.Equal("ou-1", app.OUID)
	s.Equal("browser", app.Type)
}

func (s *UtilsTestSuite) TestAssembleApplication_NoEntityLeavesCategoryEmpty() {
	app := assembleApplication(&providers.InboundClient{ID: "app-1"}, nil)

	s.Empty(app.EntityCategory)
}

func (s *UtilsTestSuite) TestBuildApplication_NotFound() {
	s.mockInbound.On("GetInboundClientByEntityID", mock.Anything, "missing").
		Return((*inboundmodel.InboundClient)(nil), inboundclient.ErrInboundClientNotFound)

	app, svcErr := BuildApplication(context.Background(), s.provider, "missing")

	s.Nil(app)
	s.Equal(ErrorActorNotFound.Code, svcErr.Code)
}

func (s *UtilsTestSuite) TestBuildApplication_InboundClientError() {
	s.mockInbound.On("GetInboundClientByEntityID", mock.Anything, "app-1").
		Return((*inboundmodel.InboundClient)(nil), errors.New("db error"))

	app, svcErr := BuildApplication(context.Background(), s.provider, "app-1")

	s.Nil(app)
	s.NotNil(svcErr)
	s.NotEqual(ErrorActorNotFound.Code, svcErr.Code)
}

func (s *UtilsTestSuite) TestBuildApplicationMetadata() {
	attrs, _ := json.Marshal(map[string]interface{}{"name": "App", "description": "Desc"})
	entity := &providers.Entity{SystemAttributes: attrs}
	props := map[string]interface{}{
		"logo_url":   "https://logo",
		"url":        "https://app",
		"tos_uri":    "https://tos",
		"policy_uri": "https://policy",
	}

	meta := BuildApplicationMetadata("app-1", entity, props)

	assert.Equal(s.T(), "app-1", meta.ID)
	assert.Equal(s.T(), "App", meta.Name)
	assert.Equal(s.T(), "Desc", meta.Description)
	assert.Equal(s.T(), "https://logo", meta.LogoURL)
	assert.Equal(s.T(), "https://app", meta.URL)
	assert.Equal(s.T(), "https://tos", meta.TosURI)
	assert.Equal(s.T(), "https://policy", meta.PolicyURI)
}

func (s *UtilsTestSuite) TestReadEntitySystemAttributes_NilEntity() {
	attrs := readEntitySystemAttributes(nil)
	s.Empty(attrs)
}

func (s *UtilsTestSuite) TestReadEntitySystemAttributes_InvalidJSON() {
	entity := &providers.Entity{SystemAttributes: []byte("not-json")}
	attrs := readEntitySystemAttributes(entity)
	s.Empty(attrs)
}

func (s *UtilsTestSuite) TestReadEntitySystemAttributes_EmptyAttributes() {
	entity := &providers.Entity{SystemAttributes: []byte{}}
	attrs := readEntitySystemAttributes(entity)
	s.Empty(attrs)
}

func TestBuildApplication_InboundClientStoreError(t *testing.T) {
	mockInbound := inboundclientmock.NewInboundClientServiceInterfaceMock(t)
	mockEntity := entityprovidermock.NewEntityProviderInterfaceMock(t)
	provider := Initialize(mockInbound, mockEntity, managermock.NewAuthnProviderManagerMock(t),
		rolemock.NewRoleServiceInterfaceMock(t), nil, nil)

	mockInbound.On("GetInboundClientByEntityID", mock.Anything, "app-1").
		Return((*inboundmodel.InboundClient)(nil), errors.New("db error"))

	app, svcErr := BuildApplication(context.Background(), provider, "app-1")

	assert.Nil(t, app)
	assert.NotNil(t, svcErr)
	assert.NotEqual(t, ErrorActorNotFound.Code, svcErr.Code)
}

func (s *UtilsTestSuite) TestAgentName_ComesFromResolvedDisplay() {
	entity := &providers.Entity{
		Category:         providers.EntityCategoryAgent,
		Display:          "Ledger Agent",
		SystemAttributes: []byte(`{"name":"stale","description":"d","clientId":"cid"}`),
	}

	app := assembleApplication(&providers.InboundClient{ID: "agent-1"}, entity)
	meta := BuildApplicationMetadata("agent-1", entity, nil)

	s.Equal("Ledger Agent", app.Name)
	s.Equal("Ledger Agent", meta.Name)
	s.Equal("d", meta.Description)
}

func (s *UtilsTestSuite) TestApplicationName_ComesFromSystemAttributes() {
	entity := &providers.Entity{
		Category:         providers.EntityCategoryApp,
		Attributes:       []byte(`{"name":"ignored"}`),
		SystemAttributes: []byte(`{"name":"My App"}`),
	}

	app := assembleApplication(&providers.InboundClient{ID: "app-1"}, entity)
	meta := BuildApplicationMetadata("app-1", entity, nil)

	s.Equal("My App", app.Name)
	s.Equal("My App", meta.Name)
}
