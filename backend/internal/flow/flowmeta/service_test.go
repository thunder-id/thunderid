// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package flowmeta

import (
	"context"
	"encoding/json"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/actorprovider"
	"github.com/thunder-id/thunderid/internal/entityprovider"
	flowconfig "github.com/thunder-id/thunderid/internal/flow/config"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/design/resolvemock"
	"github.com/thunder-id/thunderid/tests/mocks/entityprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/i18n/mgtmock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
	"github.com/thunder-id/thunderid/tests/mocks/serverconfigmock"
)

const (
	testAppID = "app-123"
	testOUID  = "ou-456"
)

// Test Suite

type FlowMetaServiceTestSuite struct {
	suite.Suite
	mockInboundClient  *inboundclientmock.InboundClientServiceInterfaceMock
	mockEntityProvider *entityprovidermock.EntityProviderInterfaceMock
	mockOUService      *ouprovidermock.OrganizationUnitProviderMock
	mockDesignResolve  *resolvemock.DesignResolveServiceInterfaceMock
	mockI18nService    *mgtmock.I18nServiceInterfaceMock
	mockServerConfig   *serverconfigmock.ServerConfigServiceMock
	service            FlowMetaServiceInterface
	ctx                context.Context
}

func TestFlowMetaServiceTestSuite(t *testing.T) {
	suite.Run(t, new(FlowMetaServiceTestSuite))
}

func (suite *FlowMetaServiceTestSuite) SetupTest() {
	suite.mockInboundClient = inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	suite.mockEntityProvider = entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	suite.mockOUService = ouprovidermock.NewOrganizationUnitProviderMock(suite.T())
	suite.mockDesignResolve = resolvemock.NewDesignResolveServiceInterfaceMock(suite.T())
	suite.mockI18nService = mgtmock.NewI18nServiceInterfaceMock(suite.T())
	suite.mockServerConfig = serverconfigmock.NewServerConfigServiceMock(suite.T())
	suite.mockServerConfig.EXPECT().GetMergedConfig(mock.Anything, "flow").
		Return(flowconfig.FlowSectionConfig{}, nil).Maybe()
	suite.newService(suite.mockServerConfig)
	suite.ctx = context.Background()
}

// newServiceWithFlowConfig rebuilds the service over a server config that returns the given "flow" section once.
func (suite *FlowMetaServiceTestSuite) newServiceWithFlowConfig(cfg any, svcErr *tidcommon.ServiceError) {
	suite.mockServerConfig = serverconfigmock.NewServerConfigServiceMock(suite.T())
	suite.mockServerConfig.EXPECT().GetMergedConfig(mock.Anything, "flow").Return(cfg, svcErr).Once()
	suite.newService(suite.mockServerConfig)
}

// newService builds the service over the given server config reader.
func (suite *FlowMetaServiceTestSuite) newService(serverConfig flowconfig.ServerConfigReader) {
	suite.service = newFlowMetaService(
		actorprovider.Initialize(suite.mockInboundClient, suite.mockEntityProvider, noopAuthnMgr(), nil, nil, nil),
		suite.mockOUService,
		suite.mockDesignResolve,
		suite.mockI18nService,
		serverConfig,
	)
}

func (suite *FlowMetaServiceTestSuite) TearDownTest() {
	// Mockery-generated mocks automatically assert expectations
}

// expectInboundLookup wires the inbound + entity mocks for an APP-type lookup. The synthesized
// inbound client carries the fields populateTypeMetadata reads onto ApplicationMetadata, and the
// entity carries the organization unit the application belongs to.
func (suite *FlowMetaServiceTestSuite) expectInboundLookup(
	appID string, ouID string, name string, isRegEnabled bool, props map[string]interface{},
) {
	client := &inboundmodel.InboundClient{
		ID:                        appID,
		IsRegistrationFlowEnabled: isRegEnabled,
		Properties:                props,
	}
	sysAttrs, _ := json.Marshal(map[string]interface{}{"name": name})
	entity := &providers.Entity{
		ID:               appID,
		Category:         providers.EntityCategoryApp,
		OUID:             ouID,
		SystemAttributes: sysAttrs,
	}
	suite.mockInboundClient.On("GetInboundClientByEntityID", mock.Anything, appID).Return(client, nil)
<<<<<<< HEAD
	suite.mockEntityProvider.On("GetEntityProfile", mock.Anything, appID).
=======
	suite.mockEntityProvider.On("GetEntity", mock.Anything, appID).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return(entity, (*entityprovider.EntityProviderError)(nil))
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_APP_Success() {
	// Arrange
	appID := testAppID
	ouID := testOUID
	metaType := MetaTypeAPP
	language := "en"
	namespace := "auth"

	suite.expectInboundLookup(appID, ouID, "Test App", true, map[string]interface{}{
		"logo_url":   "https://example.com/logo.png",
		"url":        "https://example.com",
		"tos_uri":    "https://example.com/tos",
		"policy_uri": "https://example.com/policy",
	})

	mockOU := providers.OrganizationUnit{
		ID:          ouID,
		Handle:      "default",
		Name:        "Default OU",
		Description: "Default organization",
		LogoURL:     "https://example.com/ou-logo.png",
	}

	mockDesign := &providers.DesignResponse{
		Theme:  json.RawMessage(`{"primary":"#000000"}`),
		Layout: json.RawMessage(`{"header":"simple"}`),
	}

	mockTranslations := &providers.LanguageTranslationsResponse{
		Language:     language,
		TotalResults: 2,
		Translations: map[string]map[string]string{
			"auth": {
				"login.button": "Login",
				"login.title":  "Welcome",
			},
		},
	}

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, ouID).Return(mockOU, nil)
	suite.mockDesignResolve.On("ResolveDesign", mock.Anything, providers.DesignResolveTypeAPP, appID).
		Return(mockDesign, nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, language, namespace).Return(mockTranslations, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en", "es"}, nil)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, appID, &language, &namespace)

	// Assert
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.True(suite.T(), result.IsRegistrationFlowEnabled)
	assert.NotNil(suite.T(), result.Application)
	assert.Equal(suite.T(), appID, result.Application.ID)
	assert.Equal(suite.T(), "Test App", result.Application.Name)
	assert.Equal(suite.T(), "https://example.com/logo.png", result.Application.LogoURL)
	assert.Equal(suite.T(), "https://example.com", result.Application.URL)
	assert.NotNil(suite.T(), result.OU)
	assert.Equal(suite.T(), ouID, result.OU.ID)
	assert.NotNil(suite.T(), result.Design.Theme)
	assert.NotNil(suite.T(), result.Design.Layout)
	assert.Equal(suite.T(), 2, len(result.I18n.Languages))
	assert.Equal(suite.T(), 2, result.I18n.TotalResults)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_APP_NoOrganizationUnit_OmitsOUMetadata() {
	// Arrange
	appID := testAppID
	metaType := MetaTypeAPP

	// The application's entity carries no organization unit, so no OU metadata is resolved.
	suite.expectInboundLookup(appID, "", "Test App", false, nil)

	suite.mockDesignResolve.On("ResolveDesign", mock.Anything, providers.DesignResolveTypeAPP, appID).
		Return(&providers.DesignResponse{
			Theme:  json.RawMessage(`{}`),
			Layout: json.RawMessage(`{}`),
		}, nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(&providers.LanguageTranslationsResponse{
			Language:     "en-US",
			TotalResults: 0,
			Translations: map[string]map[string]string{},
		}, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en"}, nil)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, appID, nil, nil)

	// Assert
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), result.OU)
	suite.mockOUService.AssertNotCalled(suite.T(), "GetOrganizationUnit", mock.Anything, mock.Anything)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_OU_Success() {
	// Arrange
	ouID := testOUID
	metaType := MetaTypeOU

	mockOU := providers.OrganizationUnit{
		ID:          ouID,
		Handle:      "engineering",
		Name:        "Engineering OU",
		Description: "Engineering unit",
		LogoURL:     "https://example.com/eng-logo.png",
	}

	mockDesign := &providers.DesignResponse{
		Theme:  json.RawMessage(`{}`),
		Layout: json.RawMessage(`{}`),
	}

	mockTranslations := &providers.LanguageTranslationsResponse{
		Language:     "en",
		TotalResults: 0,
		Translations: map[string]map[string]string{},
	}

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, ouID).Return(mockOU, nil)
	suite.mockDesignResolve.On("ResolveDesign", mock.Anything, providers.DesignResolveTypeOU, ouID).
		Return(mockDesign, nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").Return(mockTranslations, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en"}, nil)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, ouID, nil, nil)

	// Assert
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.False(suite.T(), result.IsRegistrationFlowEnabled)
	assert.Nil(suite.T(), result.Application)
	assert.NotNil(suite.T(), result.OU)
	assert.Equal(suite.T(), ouID, result.OU.ID)
	assert.Equal(suite.T(), "engineering", result.OU.Handle)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_InvalidType() {
	// Arrange
	metaType := MetaType("INVALID")
	id := "some-id"

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, id, nil, nil)

	// Assert
	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidType.Code, svcErr.Code)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_ApplicationNotFound() {
	// Arrange
	metaType := MetaTypeAPP
	appID := "non-existent"

	suite.mockInboundClient.On("GetInboundClientByEntityID", mock.Anything, appID).
		Return(nil, inboundclient.ErrInboundClientNotFound)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, appID, nil, nil)

	// Assert
	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorApplicationNotFound.Code, svcErr.Code)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_OUNotFound() {
	// Arrange
	metaType := MetaTypeOU
	ouID := "non-existent"

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, ouID).
		Return(providers.OrganizationUnit{}, &ou.ErrorOrganizationUnitNotFound)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, ouID, nil, nil)

	// Assert
	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorOUNotFound.Code, svcErr.Code)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_DesignResolveError_ContinuesWithEmptyDesign() {
	// Arrange
	appID := testAppID
	ouID := testOUID
	metaType := MetaTypeAPP

	suite.expectInboundLookup(appID, ouID, "Test App", false, nil)

	mockOU := providers.OrganizationUnit{
		ID:     ouID,
		Handle: "default",
		Name:   "Default OU",
	}

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, ouID).Return(mockOU, nil)
	suite.mockDesignResolve.On("ResolveDesign", mock.Anything, providers.DesignResolveTypeAPP, appID).
		Return(nil, &tidcommon.InternalServerError)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(&providers.LanguageTranslationsResponse{
			Language:     "en-US",
			TotalResults: 0,
			Translations: map[string]map[string]string{},
		}, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en"}, nil)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, appID, nil, nil)

	// Assert - Should succeed with empty design
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.NotNil(suite.T(), result.Design.Theme)
	assert.NotNil(suite.T(), result.Design.Layout)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_I18nError_ContinuesWithEmptyTranslations() {
	// Arrange
	ouID := testOUID
	metaType := MetaTypeOU

	mockOU := providers.OrganizationUnit{
		ID:     ouID,
		Handle: "default",
		Name:   "Default OU",
	}

	suite.mockOUService.On("GetOrganizationUnit", mock.Anything, ouID).Return(mockOU, nil)
	suite.mockDesignResolve.On("ResolveDesign", mock.Anything, providers.DesignResolveTypeOU, ouID).
		Return(&providers.DesignResponse{
			Theme:  json.RawMessage(`{}`),
			Layout: json.RawMessage(`{}`),
		}, nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(nil, &tidcommon.ServiceError{Code: "I18N-5000", Type: tidcommon.ServerErrorType})
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en"}, nil)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, metaType, ouID, nil, nil)

	// Assert - Should succeed with empty translations
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.NotNil(suite.T(), result.I18n.Translations)
	assert.Equal(suite.T(), 0, len(result.I18n.Translations))
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_SystemFlow_NoTypeOrID() {
	// Arrange: no type or id — system flow returns i18n only, skips app/OU/design
	mockTranslations := &providers.LanguageTranslationsResponse{
		Language:     "en-US",
		TotalResults: 3,
		Translations: map[string]map[string]string{
			"system": {"error.internal": "Internal error"},
		},
	}

	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").Return(mockTranslations, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en-US"}, nil)

	// Act
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, MetaType(""), "", nil, nil)

	// Assert
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.False(suite.T(), result.IsRegistrationFlowEnabled)
	assert.Nil(suite.T(), result.Application)
	assert.Nil(suite.T(), result.OU)
	assert.Equal(suite.T(), "en-US", result.I18n.Language)
	assert.Equal(suite.T(), 3, result.I18n.TotalResults)
	assert.Equal(suite.T(), []string{"en-US"}, result.I18n.Languages)
	assert.Contains(suite.T(), result.I18n.Translations, "system")
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_Ref_ResolvesApplication() {
	appID := "019a8c5e-2f41-7b3d-a9e6-5c0d1f7b3e28"
	suite.expectInboundLookup(appID, "", "Referenced App", false, map[string]interface{}{"url": "https://example.com"})
	suite.mockDesignResolve.On("ResolveDesign", mock.Anything, providers.DesignResolveTypeAPP, appID).
		Return(nil, nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(&providers.LanguageTranslationsResponse{}, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en-US"}, nil)

	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, MetaTypeRef, "AZqMXi9Bez2p5lwNH3s-KA", nil, nil)

	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result.Application)
	assert.Equal(suite.T(), appID, result.Application.ID)
	assert.Equal(suite.T(), "Referenced App", result.Application.Name)
	assert.Equal(suite.T(), "https://example.com", result.Application.URL)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_Ref_InvalidReference() {
	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, MetaTypeRef, "not*a*reference", nil, nil)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorApplicationNotFound.Code, svcErr.Code)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_DefaultReturnURL() {
	suite.newServiceWithFlowConfig(flowconfig.FlowSectionConfig{DefaultReturnURL: "https://app.example.com"}, nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(&providers.LanguageTranslationsResponse{}, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en-US"}, nil)

	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, MetaType(""), "", nil, nil)

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "https://app.example.com", result.DefaultReturnURL)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_DefaultReturnURL_ServerConfigError() {
	suite.newServiceWithFlowConfig(nil, &tidcommon.InternalServerError)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(&providers.LanguageTranslationsResponse{}, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en-US"}, nil)

	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, MetaType(""), "", nil, nil)

	assert.Nil(suite.T(), svcErr)
	assert.Empty(suite.T(), result.DefaultReturnURL)
}

func (suite *FlowMetaServiceTestSuite) TestGetFlowMetadata_NoServerConfig() {
	suite.newService(nil)
	suite.mockI18nService.On("ResolveTranslations", mock.Anything, "en-US", "").
		Return(&providers.LanguageTranslationsResponse{}, nil)
	suite.mockI18nService.On("ListLanguages", mock.Anything).Return([]string{"en-US"}, nil)

	result, svcErr := suite.service.GetFlowMetadata(suite.ctx, MetaType(""), "", nil, nil)

	assert.Nil(suite.T(), svcErr)
	assert.Empty(suite.T(), result.DefaultReturnURL)
}

// noopAuthnMgr returns an authentication-provider mock with no expectations, for tests that
// build a real actor provider but never exercise actor authentication.
func noopAuthnMgr() *managermock.AuthnProviderManagerMock {
	return &managermock.AuthnProviderManagerMock{}
}
