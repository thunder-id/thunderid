// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application_test

import (
	"context"
	"testing"

	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/application"
	"github.com/thunder-id/thunderid/internal/application/model"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/tests/mocks/applicationmock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"

	"gopkg.in/yaml.v3"
)

// ApplicationExporterTestSuite tests the applicationExporter.
type ApplicationExporterTestSuite struct {
	suite.Suite
	mockService *applicationmock.ApplicationServiceInterfaceMock
	sharingMock *sharingmock.SharingServiceInterfaceMock
	entityMock  *entitymock.EntityServiceInterfaceMock
	exporter    declarativeresource.ResourceExporter
	logger      *log.Logger
}

func TestApplicationExporterTestSuite(t *testing.T) {
	suite.Run(t, new(ApplicationExporterTestSuite))
}

func (s *ApplicationExporterTestSuite) SetupTest() {
	s.mockService = applicationmock.NewApplicationServiceInterfaceMock(s.T())
	s.sharingMock = sharingmock.NewSharingServiceInterfaceMock(s.T())
	s.entityMock = entitymock.NewEntityServiceInterfaceMock(s.T())
	s.exporter = application.NewApplicationExporterForTest(s.mockService, s.entityMock, s.sharingMock)
	s.logger = log.GetLogger()
}

// expectNoFlowSecretHeld answers, once, that the application holds no Flow Secret.
func (s *ApplicationExporterTestSuite) expectNoFlowSecretHeld(appID string) {
	s.entityMock.EXPECT().GetCredentialsByType(mock.Anything, appID, "flowSecret").Return(nil, nil).Once()
}

func (s *ApplicationExporterTestSuite) TestNewApplicationExporter() {
	assert.NotNil(s.T(), s.exporter)
}

func (s *ApplicationExporterTestSuite) TestGetResourceType() {
	assert.Equal(s.T(), "application", s.exporter.GetResourceType())
}

func (s *ApplicationExporterTestSuite) TestGetParameterizerType() {
	assert.Equal(s.T(), "Application", s.exporter.GetParameterizerType())
}

func (s *ApplicationExporterTestSuite) TestGetAllResourceIDs_Success() {
	expectedApps := &model.ApplicationListResponse{
		Applications: []model.BasicApplicationResponse{
			{ID: "app1", Name: "App 1"},
			{ID: "app2", Name: "App 2"},
		},
	}

	s.mockService.EXPECT().GetApplicationList(mock.Anything, mock.Anything).Return(expectedApps, nil)

	ids, err := s.exporter.GetAllResourceIDs(context.Background())

	assert.Nil(s.T(), err)
	assert.Len(s.T(), ids, 2)
	assert.Equal(s.T(), "app1", ids[0])
	assert.Equal(s.T(), "app2", ids[1])
}

func (s *ApplicationExporterTestSuite) TestGetAllResourceIDs_Error() {
	serviceError := &tidcommon.ServiceError{
		Code:  "ERR_CODE",
		Error: tidcommon.I18nMessage{DefaultValue: "test error"},
	}

	s.mockService.EXPECT().GetApplicationList(mock.Anything, mock.Anything).Return(nil, serviceError)

	ids, err := s.exporter.GetAllResourceIDs(context.Background())

	assert.Nil(s.T(), ids)
	assert.Equal(s.T(), &tidcommon.InternalServerError, err)
}

func (s *ApplicationExporterTestSuite) TestGetAllResourceIDs_EmptyList() {
	expectedApps := &model.ApplicationListResponse{
		Applications: []model.BasicApplicationResponse{},
	}

	s.mockService.EXPECT().GetApplicationList(mock.Anything, mock.Anything).Return(expectedApps, nil)

	ids, err := s.exporter.GetAllResourceIDs(context.Background())

	assert.Nil(s.T(), err)
	assert.Len(s.T(), ids, 0)
}

func (s *ApplicationExporterTestSuite) TestGetResourceByID_Success() {
	expectedApp := &providers.Application{
		ID:   "app1",
		Name: "Test App",
	}

	s.mockService.EXPECT().GetApplication(mock.Anything, "app1").Return(expectedApp, nil)
	s.sharingMock.EXPECT().ExportPolicies(mock.Anything, application.ApplicationSharingType, "app1").
		Return(nil, nil)
	s.expectNoFlowSecretHeld("app1")

	resource, name, err := s.exporter.GetResourceByID(context.Background(), "app1")

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "Test App", name)
	assert.NotNil(s.T(), resource)
}

// An exported application keeps its project, so an import places it in the same project.
// A project's export lists its applications, leaving out declarative ones.
func (s *ApplicationExporterTestSuite) TestGetProjectResourceIDs() {
	s.mockService.EXPECT().GetApplicationListByProject(mock.Anything, "project-1", mock.Anything).Return(
		&model.ApplicationListResponse{Applications: []model.BasicApplicationResponse{
			{ID: "app1"}, {ID: "app2", IsReadOnly: true}}}, nil)

	ids, err := s.exporter.(declarativeresource.ProjectScopedExporter).GetProjectResourceIDs(
		context.Background(), "project-1")

	s.Nil(err)
	s.Equal([]string{"app1"}, ids)
}

// A failure to list a project's applications fails the export.
func (s *ApplicationExporterTestSuite) TestGetProjectResourceIDs_Error() {
	s.mockService.EXPECT().GetApplicationListByProject(mock.Anything, "project-1", mock.Anything).Return(
		nil, &tidcommon.ServiceError{Code: "ERR_CODE"})

	ids, err := s.exporter.(declarativeresource.ProjectScopedExporter).GetProjectResourceIDs(
		context.Background(), "project-1")

	s.Nil(ids)
	s.Equal(&tidcommon.InternalServerError, err)
}

// An exported application names its project, whether or not it carries sharing policies; anything else
// names none.
func (s *ApplicationExporterTestSuite) TestGetResourceProjectID() {
	s.sharingMock.EXPECT().ExportPolicies(mock.Anything, application.ApplicationSharingType, "app1").
		Return(nil, nil)
	s.expectNoFlowSecretHeld("app1")
	s.mockService.EXPECT().GetApplication(mock.Anything, "app1").Return(
		&providers.Application{ID: "app1", ProjectID: "project-1"}, nil)
	exported, _, svcErr := s.exporter.GetResourceByID(context.Background(), "app1")
	s.Require().Nil(svcErr)
	exporter := s.exporter.(declarativeresource.ProjectScopedExporter)

	s.Equal("project-1", exporter.GetResourceProjectID(exported))
	s.Equal("project-2", exporter.GetResourceProjectID(&providers.Application{ProjectID: "project-2"}))
	s.Empty(exporter.GetResourceProjectID("not an application"))
}

func (s *ApplicationExporterTestSuite) TestGetResourceByID_ExportsProject() {
	s.mockService.EXPECT().GetApplication(mock.Anything, "app1").Return(
		&providers.Application{ID: "app1", Name: "Test App", ProjectID: "project-1"}, nil)
	s.sharingMock.EXPECT().ExportPolicies(mock.Anything, application.ApplicationSharingType, "app1").
		Return(nil, nil)
	s.expectNoFlowSecretHeld("app1")

	resource, _, err := s.exporter.GetResourceByID(context.Background(), "app1")
	s.Require().Nil(err)

	document, marshalErr := yaml.Marshal(resource)
	s.Require().NoError(marshalErr)
	assert.Contains(s.T(), string(document), "projectId: project-1")
}

// A failure to read the policies fails the export rather than writing a document that silently
// shares with nobody. The failure is answered in this package's own codes, not the framework's.
func (s *ApplicationExporterTestSuite) TestGetResourceByID_SharingFailureFailsTheExport() {
	serviceError := &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "SHR-5000"}

	s.mockService.EXPECT().GetApplication(mock.Anything, "app1").
		Return(&providers.Application{ID: "app1", Name: "Test App"}, nil)
	s.sharingMock.EXPECT().ExportPolicies(mock.Anything, application.ApplicationSharingType, "app1").
		Return(nil, serviceError)

	resource, name, err := s.exporter.GetResourceByID(context.Background(), "app1")

	assert.Nil(s.T(), resource)
	assert.Empty(s.T(), name)
	s.Require().NotNil(err)
	assert.Equal(s.T(), tidcommon.InternalServerError.Code, err.Code)
}

func (s *ApplicationExporterTestSuite) TestGetResourceByID_Error() {
	serviceError := &tidcommon.ServiceError{
		Code:  "ERR_CODE",
		Error: tidcommon.I18nMessage{DefaultValue: "test error"},
	}

	s.mockService.EXPECT().GetApplication(mock.Anything, "app1").Return(nil, serviceError)

	resource, name, err := s.exporter.GetResourceByID(context.Background(), "app1")

	assert.Nil(s.T(), resource)
	assert.Empty(s.T(), name)
	assert.Equal(s.T(), serviceError, err)
}

func (s *ApplicationExporterTestSuite) TestValidateResource_Success() {
	app := &providers.Application{
		ID:   "app1",
		Name: "Valid App",
	}

	name, err := s.exporter.ValidateResource(context.Background(), app, "app1", s.logger)

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "Valid App", name)
}

func (s *ApplicationExporterTestSuite) TestValidateResource_InvalidType() {
	invalidResource := "not an application"

	name, err := s.exporter.ValidateResource(context.Background(), invalidResource, "app1", s.logger)

	assert.Empty(s.T(), name)
	assert.NotNil(s.T(), err)
	assert.Equal(s.T(), "application", err.ResourceType)
	assert.Equal(s.T(), "app1", err.ResourceID)
	assert.Equal(s.T(), "INVALID_TYPE", err.Code)
}

func (s *ApplicationExporterTestSuite) TestValidateResource_EmptyName() {
	app := &providers.Application{
		ID:   "app1",
		Name: "",
	}

	name, err := s.exporter.ValidateResource(context.Background(), app, "app1", s.logger)

	assert.Empty(s.T(), name)
	assert.NotNil(s.T(), err)
	assert.Equal(s.T(), "application", err.ResourceType)
	assert.Equal(s.T(), "app1", err.ResourceID)
	assert.Equal(s.T(), "APP_VALIDATION_ERROR", err.Code)
	assert.Contains(s.T(), err.Error, "name is empty")
}

func (s *ApplicationExporterTestSuite) TestGetResourceRulesForResource_PublicClient() {
	pr, ok := s.exporter.(declarativeresource.PerResourceRuler)
	assert.True(s.T(), ok, "exporter should implement PerResourceRuler")

	app := &providers.Application{
		ID:   "app1",
		Name: "Public App",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:     "client-id-1",
					PublicClient: true,
				},
			},
		},
	}

	rules := pr.GetResourceRulesForResource(context.Background(), app)

	assert.NotNil(s.T(), rules)
	assert.Contains(s.T(), rules.Variables, "InboundAuthConfig[].OAuthConfig.ClientID")
	assert.NotContains(s.T(), rules.SecretVariables, "InboundAuthConfig[].OAuthConfig.ClientSecret")
	assert.Contains(s.T(), rules.ArrayVariables, "InboundAuthConfig[].OAuthConfig.RedirectURIs")
}

func (s *ApplicationExporterTestSuite) TestGetResourceRulesForResource_ConfidentialClient() {
	pr, ok := s.exporter.(declarativeresource.PerResourceRuler)
	assert.True(s.T(), ok, "exporter should implement PerResourceRuler")

	app := &providers.Application{
		ID:   "app2",
		Name: "Confidential App",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:     "client-id-2",
					PublicClient: false,
				},
			},
		},
	}

	rules := pr.GetResourceRulesForResource(context.Background(), app)

	assert.NotNil(s.T(), rules)
	assert.Contains(s.T(), rules.Variables, "InboundAuthConfig[].OAuthConfig.ClientID")
	assert.Contains(s.T(), rules.SecretVariables, "InboundAuthConfig[].OAuthConfig.ClientSecret")
	assert.Contains(s.T(), rules.ArrayVariables, "InboundAuthConfig[].OAuthConfig.RedirectURIs")
}

func (s *ApplicationExporterTestSuite) TestGetResourceRulesForResource_ClientWithoutSecret() {
	pr, ok := s.exporter.(declarativeresource.PerResourceRuler)
	assert.True(s.T(), ok, "exporter should implement PerResourceRuler")

	for _, method := range []providers.TokenEndpointAuthMethod{
		providers.TokenEndpointAuthMethodPrivateKeyJWT,
		providers.TokenEndpointAuthMethodNone,
	} {
		s.Run(string(method), func() {
			app := &providers.Application{
				ID:   "app3",
				Name: "Secretless App",
				InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
					{
						OAuthConfig: &providers.OAuthConfigWithSecret{
							ClientID:                "client-id-3",
							TokenEndpointAuthMethod: method,
						},
					},
				},
			}

			rules := pr.GetResourceRulesForResource(context.Background(), app)

			assert.NotNil(s.T(), rules)
			assert.Contains(s.T(), rules.Variables, "InboundAuthConfig[].OAuthConfig.ClientID")
			assert.NotContains(s.T(), rules.SecretVariables, "InboundAuthConfig[].OAuthConfig.ClientSecret")
			assert.Contains(s.T(), rules.ArrayVariables, "InboundAuthConfig[].OAuthConfig.RedirectURIs")
		})
	}
}

func (s *ApplicationExporterTestSuite) TestGetResourceRulesForResource_NonApplicationType() {
	pr, ok := s.exporter.(declarativeresource.PerResourceRuler)
	assert.True(s.T(), ok, "exporter should implement PerResourceRuler")

	rules := pr.GetResourceRulesForResource(context.Background(), "not-an-application")

	assert.NotNil(s.T(), rules)
	assert.Contains(s.T(), rules.Variables, "InboundAuthConfig[].OAuthConfig.ClientID")
	assert.Contains(s.T(), rules.SecretVariables, "InboundAuthConfig[].OAuthConfig.ClientSecret")
}
