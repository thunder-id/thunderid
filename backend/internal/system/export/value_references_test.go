// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"github.com/stretchr/testify/mock"

	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// managementKeyContext is a caller authenticated by the management API key.
func managementKeyContext() context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("management-api-key", "", "", []string{"system"}, nil))
}

// administratorContext is a caller authenticated by a token holding the system permission.
func administratorContext() context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin-id", "", "", []string{"system"}, nil))
}

// expectConfidentialApplication has the application service answer with an application that holds a
// client ID and a client secret.
func (suite *ExportServiceTestSuite) expectConfidentialApplication(appID string) {
	suite.appServiceMock.EXPECT().GetApplication(mock.Anything, appID).Return(&providers.Application{
		ID:   appID,
		Name: "Reference App",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID:                "client123",
				GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
			},
		}},
	}, nil)
}

func (suite *ExportServiceTestSuite) TestTheManagementKeyExportsValueReferencesAndNoValues() {
	appID := "reference-app-id"
	suite.expectConfidentialApplication(appID)

	result, err := suite.exportService.ExportResources(managementKeyContext(), &ExportRequest{
		Applications: []string{appID},
		Options:      &ExportOptions{ValueReferences: true},
	})

	suite.Require().Nil(err)
	suite.Require().Len(result.Files, 1)
	content := result.Files[0].Content
	suite.Contains(content, "clientId: var:"+variableName("application", appID, "ClientID"))
	suite.Contains(content, "clientSecret: sec:"+variableName("application", appID, "ClientSecret"))
	suite.NotContains(content, "client123")
	suite.NotContains(content, "{{.")
	suite.Nil(result.EnvFile, "an export of value references carries no values")
}

func (suite *ExportServiceTestSuite) TestValueReferencesAreRefusedToAToken() {
	result, err := suite.exportService.ExportResources(administratorContext(), &ExportRequest{
		Applications: []string{"reference-app-id"},
		Options:      &ExportOptions{ValueReferences: true},
	})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorValueReferencesNeedManagementKey.Code, err.Code)
}

func (suite *ExportServiceTestSuite) TestTheManagementKeyIsRefusedAnExportThatCarriesValues() {
	result, err := suite.exportService.ExportResources(managementKeyContext(), &ExportRequest{
		Applications: []string{"reference-app-id"},
	})

	suite.Nil(result)
	suite.Require().NotNil(err)
	suite.Equal(ErrorManagementKeyNeedsValueReferences.Code, err.Code)
}

func (suite *ExportServiceTestSuite) TestATokenStillExportsTemplatesWithTheirValues() {
	appID := "template-app-id"
	suite.expectConfidentialApplication(appID)

	result, err := suite.exportService.ExportResources(administratorContext(), &ExportRequest{
		Applications: []string{appID},
	})

	suite.Require().Nil(err)
	suite.Require().Len(result.Files, 1)
	suite.Contains(result.Files[0].Content, "clientId: {{."+variableName("application", appID, "ClientID")+"}}")
	suite.Require().NotNil(result.EnvFile)
	suite.Contains(result.EnvFile.Content, "client123")
}

// exportAs posts an export request to the handler as the caller the context names.
func (suite *HandlerTestSuite) exportAs(ctx context.Context, request *ExportRequest) *httptest.ResponseRecorder {
	body, err := json.Marshal(request)
	suite.Require().NoError(err)
	req := httptest.NewRequest(http.MethodPost, "/export", bytes.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	suite.handler.HandleExportRequest(recorder, req)
	return recorder
}

func (suite *HandlerTestSuite) TestAnExportOfValueReferencesAnswersEachResourceApart() {
	suite.mockAppService.EXPECT().GetApplication(mock.Anything, "app1").Return(&providers.Application{
		ID: "app1", Name: "Test App 1",
	}, nil).Once()

	recorder := suite.exportAs(managementKeyContext(), &ExportRequest{
		Applications: []string{"app1"},
		Options:      &ExportOptions{ValueReferences: true},
	})

	suite.Require().Equal(http.StatusOK, recorder.Code)
	var response JSONExportResponse
	suite.Require().NoError(json.Unmarshal(recorder.Body.Bytes(), &response))
	suite.Require().Len(response.Files, 1)
	suite.Equal("application", response.Files[0].ResourceType)
	suite.Equal("app1", response.Files[0].ResourceID)
	suite.NotNil(response.Summary)
	suite.Empty(response.Resources)
	suite.NotContains(recorder.Body.String(), `"resources"`)
}

func (suite *HandlerTestSuite) TestAnOrdinaryExportAnswersNoFilesApart() {
	suite.mockAppService.EXPECT().GetApplication(mock.Anything, "app1").Return(&providers.Application{
		ID: "app1", Name: "Test App 1",
	}, nil).Once()

	recorder := suite.exportAs(administratorContext(), &ExportRequest{Applications: []string{"app1"}})

	suite.Require().Equal(http.StatusOK, recorder.Code)
	suite.Contains(recorder.Body.String(), `"resources"`)
	suite.NotContains(recorder.Body.String(), `"files"`)
	suite.NotContains(recorder.Body.String(), `"summary"`)
}

func (suite *HandlerTestSuite) TestAWrongCallerForTheExportFormIsForbidden() {
	cases := []struct {
		name    string
		ctx     context.Context
		options *ExportOptions
		code    string
	}{
		{"TokenAsksForReferences", administratorContext(), &ExportOptions{ValueReferences: true},
			ErrorValueReferencesNeedManagementKey.Code},
		{"KeyAsksForValues", managementKeyContext(), nil, ErrorManagementKeyNeedsValueReferences.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			recorder := suite.exportAs(tc.ctx, &ExportRequest{Applications: []string{"app1"}, Options: tc.options})

			suite.Equal(http.StatusForbidden, recorder.Code)
			suite.Contains(recorder.Body.String(), tc.code)
		})
	}
}
