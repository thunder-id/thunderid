// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// projectDocument is the project document the control plane exports, with the type the export adds.
const projectDocument = "resource_type: project\nid: project-shop\nhandle: shop\n"

// throughDefaultGateway is what the console asks for to export through the default gateway.
var throughDefaultGateway = &ExportOptions{ThroughDefaultGateway: true}

func operatorContext() context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("operator", "", "operator-token", nil, nil))
}

func contents(response *ExportResponse) []string {
	out := make([]string, 0, len(response.Files))
	for _, file := range response.Files {
		out = append(out, file.Content)
	}
	return out
}

type RuntimeExportTestSuite struct {
	suite.Suite
	runtime *RuntimeSourceMock
	asked   []*ExportRequest
	svc     ExportServiceInterface
}

func TestRuntimeExportTestSuite(t *testing.T) {
	suite.Run(t, new(RuntimeExportTestSuite))
}

func (s *RuntimeExportTestSuite) SetupTest() {
	s.runtime = NewRuntimeSourceMock(s.T())
	s.asked = nil
	exporters := []declarativeresource.ResourceExporter{
		&documentExporter{resourceTypeProject, map[string]string{
			"project-shop": "id: project-shop\nhandle: shop\n",
		}},
	}
	s.svc = newExportService(exporters, documentParameterizer{}, discardingBus{}, existingProjects{"project-shop"},
		s.runtime)
}

// expectExport answers an export from the default gateway with response and svcErr, and records what it was
// asked.
func (s *RuntimeExportTestSuite) expectExport(response *ExportResponse, svcErr *tidcommon.ServiceError) {
	s.runtime.EXPECT().ExportFromDefault(mock.Anything, mock.Anything).
		Run(func(_ context.Context, req *ExportRequest) { s.asked = append(s.asked, req) }).
		Return(response, svcErr)
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportCarriesTheProjectsAndWhatTheDefaultGatewayHolds() {
	s.expectExport(&ExportResponse{
		Files: []ExportFile{
			{FileName: "app.yaml", Content: "id: app-1\nprojectId: project-shop\nsecret: {{.APP_SECRET}}\n"},
			{FileName: "role.yaml", Content: "id: role-1\n"},
		},
		EnvFile: &EnvironmentFile{Content: "APP_SECRET=s3cret\n"},
	}, nil)

	response, svcErr := s.svc.ExportResources(operatorContext(), &ExportRequest{
		Options:  throughDefaultGateway,
		Projects: []string{"*"}, Applications: []string{"*"}, Roles: []string{"*"},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{
		projectDocument,
		"id: app-1\nprojectId: project-shop\nsecret: {{.APP_SECRET}}\n",
		"id: role-1\n",
	}, contents(response))
	s.Require().NotNil(response.EnvFile)
	s.Equal("APP_SECRET=s3cret\n", response.EnvFile.Content)
	s.Require().Len(s.asked, 1)
	s.Empty(s.asked[0].Projects, "the default gateway holds no projects")
	s.False(s.asked[0].Options.ThroughDefaultGateway, "the default gateway exports what it holds")
	s.Equal([]string{"*"}, s.asked[0].Applications)
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportCarriesTheErrorsOfBothSides() {
	remoteError := ExportError{ResourceType: "role", ResourceID: "role-2", Error: "failed", Code: "ROL-1"}
	s.expectExport(&ExportResponse{
		Files:   []ExportFile{{FileName: "role.yaml", Content: "id: role-1\n"}},
		Summary: &ExportSummary{Errors: []ExportError{remoteError}},
	}, nil)

	response, svcErr := s.svc.ExportResources(operatorContext(), &ExportRequest{
		Options:  throughDefaultGateway,
		Projects: []string{"project-shop", "project-missing"}, Roles: []string{"*"},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{projectDocument, "id: role-1\n"}, contents(response))
	s.Require().NotNil(response.Summary)
	s.Require().Len(response.Summary.Errors, 2)
	s.Equal(resourceTypeProject, response.Summary.Errors[0].ResourceType)
	s.Equal("project-missing", response.Summary.Errors[0].ResourceID)
	s.Equal(remoteError, response.Summary.Errors[1])
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportOfOnlyProjectsDoesNotAskTheDefaultGateway() {
	response, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, Projects: []string{"project-shop"}})

	s.Require().Nil(svcErr)
	s.Equal([]string{projectDocument}, contents(response))
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportTakesWhatEitherSideHolds() {
	s.expectExport(nil, &ErrorNoResourcesFound)

	response, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, Projects: []string{"*"}, Roles: []string{"*"}})

	s.Require().Nil(svcErr)
	s.Equal([]string{projectDocument}, contents(response))
	s.Require().NotNil(response.Summary)
	s.Empty(response.Summary.Errors, "a wildcard names no resource that could not be exported")
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportCarriesAMissingProjectWhenOnlyTheDefaultGatewayExports() {
	s.expectExport(&ExportResponse{Files: []ExportFile{{FileName: "role.yaml", Content: "id: role-1\n"}}}, nil)

	response, svcErr := s.svc.ExportResources(operatorContext(), &ExportRequest{
		Options: throughDefaultGateway, Projects: []string{"project-missing"}, Roles: []string{"*"},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{"id: role-1\n"}, contents(response))
	s.Require().NotNil(response.Summary)
	s.Require().Len(response.Summary.Errors, 1)
	s.Equal(resourceTypeProject, response.Summary.Errors[0].ResourceType)
	s.Equal("project-missing", response.Summary.Errors[0].ResourceID)
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportReportsWhatItNamedThatTheDefaultGatewayHoldsNoneOf() {
	s.expectExport(nil, &ErrorNoResourcesFound)

	response, svcErr := s.svc.ExportResources(operatorContext(), &ExportRequest{
		Options: throughDefaultGateway, Projects: []string{"project-shop"},
		Applications: []string{"app-x"}, Roles: []string{"*"},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{projectDocument}, contents(response))
	s.Require().NotNil(response.Summary)
	s.Require().Len(response.Summary.Errors, 1)
	s.Equal(resourceTypeApplication, response.Summary.Errors[0].ResourceType)
	s.Equal("app-x", response.Summary.Errors[0].ResourceID)
	s.Equal("EXP-1002", response.Summary.Errors[0].Code)
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportOfNothingIsRefused() {
	s.expectExport(nil, &ErrorNoResourcesFound)

	_, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, Roles: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorNoResourcesFound.Code, svcErr.Code)
}

func (s *RuntimeExportTestSuite) TestAnOperatorsExportReportsTheDefaultGatewayFailing() {
	s.expectExport(nil, &tidcommon.InternalServerError)

	_, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, Projects: []string{"*"}, Roles: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

func (s *RuntimeExportTestSuite) TestAProjectExportCarriesOnlyTheProjectsResourcesWithoutTheProject() {
	s.expectExport(&ExportResponse{
		Files: []ExportFile{
			{FileName: "app.yaml", Content: "id: app-1\nprojectId: project-shop\nsecret: {{.APP_SECRET}}\n"},
			{FileName: "other.yaml", Content: "id: app-2\nprojectId: \"project-other\"\nsecret: {{.OTHER}}\n"},
			{FileName: "role.yaml", Content: "id: role-1\n"},
			{FileName: "flow.yaml", Content: "id: flow-1\nprojectId: 'project-shop'\n"},
		},
		EnvFile: &EnvironmentFile{Content: "APP_SECRET=s3cret\nOTHER=x\n"},
	}, nil)

	response, svcErr := s.svc.ExportResources(operatorContext(), &ExportRequest{
		Options:   throughDefaultGateway,
		ProjectID: "project-shop", Applications: []string{"*"}, Roles: []string{"*"}, Flows: []string{"*"},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{"id: app-1\nsecret: {{.APP_SECRET}}\n", "id: flow-1\n"}, contents(response))
	s.Require().NotNil(response.EnvFile)
	s.Equal("APP_SECRET=s3cret\n", response.EnvFile.Content, "only the variables the files use are kept")
	s.Require().Len(s.asked, 1)
	s.Empty(s.asked[0].ProjectID, "the default gateway serves no projects")
	s.Empty(s.asked[0].Projects)
}

func (s *RuntimeExportTestSuite) TestAProjectExportCarriesTheDefaultGatewaysErrors() {
	remoteError := ExportError{ResourceType: "application", ResourceID: "app-9", Error: "failed"}
	s.expectExport(&ExportResponse{
		Files:   []ExportFile{{FileName: "app.yaml", Content: "id: app-1\nprojectId: project-shop\n"}},
		Summary: &ExportSummary{Errors: []ExportError{remoteError}},
	}, nil)

	response, svcErr := s.svc.ExportResources(operatorContext(), &ExportRequest{
		Options: throughDefaultGateway, ProjectID: "project-shop", Applications: []string{"*"},
	})

	s.Require().Nil(svcErr)
	s.Require().NotNil(response.Summary)
	s.Equal([]ExportError{remoteError}, response.Summary.Errors)
}

func (s *RuntimeExportTestSuite) TestAProjectExportOfAProjectThatDoesNotExistIsRefused() {
	_, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, ProjectID: "project-missing", Applications: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorProjectNotFound.Code, svcErr.Code)
}

func (s *RuntimeExportTestSuite) TestAProjectExportWithNothingOfTheProjectIsRefused() {
	s.expectExport(&ExportResponse{
		Files: []ExportFile{{FileName: "role.yaml", Content: "id: role-1\n"}},
	}, nil)

	_, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, ProjectID: "project-shop", Roles: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorNoResourcesFound.Code, svcErr.Code)
}

func (s *RuntimeExportTestSuite) TestAProjectExportReportsTheDefaultGatewayFailing() {
	s.expectExport(nil, &tidcommon.InternalServerError)

	_, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Options: throughDefaultGateway, ProjectID: "project-shop", Roles: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// The default gateway is reached as the caller, so a call without a bearer token may not ask for it.
func (s *RuntimeExportTestSuite) TestAnExportThroughTheDefaultGatewayWithoutATokenIsRefused() {
	response, svcErr := s.svc.ExportResources(context.Background(),
		&ExportRequest{Options: throughDefaultGateway, Projects: []string{"*"}, Roles: []string{"*"}})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorForwardingNeedsToken.Code, svcErr.Code)
	s.Nil(response)
}

// A document's project is read as YAML, as an import reads it, and taken out of the document.
func (s *RuntimeExportTestSuite) TestCutProjectIDReadsTheProjectAsYAML() {
	cases := []struct {
		name, content, owner, rest string
	}{
		{"plain", "id: role-1\nprojectId: shop\nname: Admin\n", "shop", "id: role-1\nname: Admin\n"},
		{"quoted key and value", "id: role-1\n\"projectId\": 'shop'\n", "shop", "id: role-1\n"},
		{"trailing comment", "projectId: \"shop\" # the 'shop' project\nid: role-1\n", "shop", "id: role-1\n"},
		{"value with a hash", "projectId: \"shop#1\"\nid: role-1\n", "shop#1", "id: role-1\n"},
		{"flow mapping", "{id: role-1, projectId: shop}\n", "shop", "{id: role-1}\n"},
		{"nested key only", "id: role-1\nscope:\n  projectId: shop\n", "",
			"id: role-1\nscope:\n  projectId: shop\n"},
		{"template", "id: app-1\nprojectId: shop\nclientSecret: {{.APPLICATION_APP_1_CLIENT_SECRET}}\n" +
			"grantTypes:\n{{- range .APPLICATION_APP_1_GRANT_TYPES}}\n  - {{.}}\n{{- end}}\n", "shop",
			"id: app-1\nclientSecret: {{.APPLICATION_APP_1_CLIENT_SECRET}}\n" +
				"grantTypes:\n{{- range .APPLICATION_APP_1_GRANT_TYPES}}\n  - {{.}}\n{{- end}}\n"},
		{"none", "id: role-1\n", "", "id: role-1\n"},
		{"not YAML", "id: [role-1\n", "", "id: [role-1\n"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			owner, rest := cutProjectID(tc.content)
			s.Equal(tc.owner, owner)
			s.Equal(tc.rest, rest)
		})
	}
}

func (s *RuntimeExportTestSuite) TestAnExportThatDoesNotAskForTheDefaultGatewayReadsThisDeploymentsStore() {
	response, svcErr := s.svc.ExportResources(operatorContext(),
		&ExportRequest{Projects: []string{"*"}, Roles: []string{"*"}})

	s.Require().Nil(svcErr)
	s.Equal([]string{projectDocument}, contents(response))
}

func (s *RuntimeExportTestSuite) TestReadEnvironmentKeepsValuesThatSpanLines() {
	files := []ExportFile{{Content: "password: {{.PASS}}\nother: {{.OTHER}}\n"}}
	variables := map[string]string{}

	readEnvironment(&EnvironmentFile{Content: "PASS=first\nsecond\nOTHER=x\n"}, files, variables)

	s.Equal(map[string]string{"PASS": "first\nsecond", "OTHER": "x"}, variables)
}

func (s *RuntimeExportTestSuite) TestReadEnvironmentReadsALineOfAnUnusedNameAsPartOfTheValueBefore() {
	files := []ExportFile{{Content: "password: {{.PASS}}\n"}}
	variables := map[string]string{}

	readEnvironment(&EnvironmentFile{Content: "PASS=first\nUNUSED=x\n"}, files, variables)

	s.Equal(map[string]string{"PASS": "first\nUNUSED=x"}, variables)
}

func (s *RuntimeExportTestSuite) TestReadEnvironmentWithoutAnEnvironmentFileReadsNothing() {
	variables := map[string]string{}

	readEnvironment(nil, nil, variables)

	s.Empty(variables)
}

func (s *RuntimeExportTestSuite) TestSplitCombinedResourcesReadsBackWhatIsCombined() {
	files := []ExportFile{
		{FileName: "a.yaml", Content: "id: a\nlist:\n  - x\n"},
		{FileName: "b.yaml", Content: "id: b\n"},
	}

	split := SplitCombinedResources(buildCombinedResources(files))

	s.Require().Len(split, 2)
	for i := range files {
		s.Equal(files[i].FileName, split[i].FileName)
		s.Equal(files[i].Content, split[i].Content)
	}
	s.Nil(SplitCombinedResources(""))
}
