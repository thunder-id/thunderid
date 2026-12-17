// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/gatewaymock"
)

// throughDefaultGateway is what the console asks for to import through the default gateway.
func throughDefaultGateway() *ImportOptions {
	return &ImportOptions{ThroughDefaultGateway: true}
}

func operatorContext() context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("operator", "", "operator-token", nil, nil))
}

const (
	runtimeProjectDocument = "resource_type: project\nid: project-1\nhandle: shop\ndisplayName: Shop\n"
	runtimeRoleDocument    = "resource_type: role\nid: role-1\nname: Admin\n"
	runtimeRoleTemplate    = "# File: role.yaml\nresource_type: role\nid: role-1\nname: {{.ROLE_NAME}}\n"
	runtimeAppDocument     = "resource_type: application\nid: app-1\nprojectId: project-other\nname: Shop\n"
	projectAndRole         = runtimeProjectDocument + "---\n" + runtimeRoleDocument
)

type RuntimeImportTestSuite struct {
	suite.Suite
	projects *fakeProjectService
	runtime  *RuntimeTargetMock
	svc      *importService
	// sent records the requests the default gateway is sent.
	sent []ImportRequest
	// dryRunFailed is the number of documents the default gateway fails in a dry run.
	dryRunFailed int
	// writeFailed is the number of documents the default gateway fails in an import that writes.
	writeFailed int
	// onImport, when set, is called for each request the default gateway is sent.
	onImport func(ImportRequest)
}

// projectImportCases are the imports for a project that are refused, with the code each is refused with.
var projectImportCases = []struct {
	name      string
	content   string
	deletions []ResourceDeletion
	code      string
}{
	{"project", runtimeProjectDocument, nil, ErrorControlPlaneResourceInProject.Code},
	{"gateway", "resource_type: gateway\nid: gateway-1\nname: Edge\n", nil, ErrorControlPlaneResourceInProject.Code},
	{"translation", "resource_type: translation\nlanguage: en\n", nil, ErrorControlPlaneResourceInProject.Code},
	{"server config", "resource_type: server_config\nid: server\n", nil, ErrorControlPlaneResourceInProject.Code},
	{"connection", "resource_type: connection\nid: conn-1\nname: Google\n", nil,
		ErrorControlPlaneResourceInProject.Code},
	{"user type", "resource_type: user_type\nid: ut-1\nname: Customer\n", nil,
		ErrorControlPlaneResourceInProject.Code},
	{"agent type", "resource_type: agent_type\nid: at-1\nname: Bot\n", nil, ErrorControlPlaneResourceInProject.Code},
	{"deletion of a role", runtimeRoleDocument, []ResourceDeletion{{ResourceType: "role", ID: "role-2"}},
		ErrorDeletionInProjectImport.Code},
	{"deletion of a project", "", []ResourceDeletion{{ResourceType: "project", ID: "x"}},
		ErrorDeletionInProjectImport.Code},
}

func TestRuntimeImportTestSuite(t *testing.T) {
	suite.Run(t, new(RuntimeImportTestSuite))
}

func (s *RuntimeImportTestSuite) SetupTest() {
	s.projects = &fakeProjectService{}
	s.runtime = NewRuntimeTargetMock(s.T())
	s.svc = &importService{projectService: s.projects, runtime: s.runtime, bus: discardingBus{}}
	s.sent = nil
	s.dryRunFailed = 0
	s.writeFailed = 0
	s.onImport = nil
}

// withProject makes project-1 exist.
func (s *RuntimeImportTestSuite) withProject() {
	s.projects.projects = map[string]projectDocument{"project-1": {ID: "project-1"}}
}

// answerImports makes the default gateway, found once, expect exactly sends imports. It records each and answers
// with every document imported, except dryRunFailed failures for a dry run.
func (s *RuntimeImportTestSuite) answerImports(sends int) {
	sender := gatewaymock.NewImportSenderInterfaceMock(s.T())
	sender.EXPECT().Send(mock.Anything, mock.Anything).RunAndReturn(s.send).Times(sends)
	s.runtime.EXPECT().DefaultImporter(mock.Anything).Return(sender, nil).Once()
}

// send is the default gateway's importer.
func (s *RuntimeImportTestSuite) send(_ context.Context, body []byte) ([]byte, *tidcommon.ServiceError) {
	var request ImportRequest
	s.Require().NoError(json.Unmarshal(body, &request))
	s.sent = append(s.sent, request)
	if s.onImport != nil {
		s.onImport(request)
	}
	failed := s.writeFailed
	if request.DryRun {
		failed = s.dryRunFailed
	}
	// The default gateway resolves what it is sent, as an import does.
	content, err := resolveTemplate(request.Content, request.Variables)
	s.Require().NoError(err)
	docs, err := parseDocuments(content)
	s.Require().NoError(err)
	answer, err := json.Marshal(ImportResponse{
		Summary: &ImportSummary{TotalDocuments: len(docs), Imported: len(docs) - failed, Failed: failed},
		Results: []ImportItemOutcome{{ResourceType: "role", Status: statusSuccess}},
	})
	s.Require().NoError(err)
	return answer, nil
}

// decodeDocuments reads the documents of content as maps.
func (s *RuntimeImportTestSuite) decodeDocuments(content string) []map[string]interface{} {
	docs, err := parseDocuments(content)
	s.Require().NoError(err)
	decoded := make([]map[string]interface{}, 0, len(docs))
	for _, doc := range docs {
		var values map[string]interface{}
		s.Require().NoError(doc.Node.Decode(&values))
		decoded = append(decoded, values)
	}
	return decoded
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportKeepsProjectsHereAndSendsTheRestToTheDefaultGateway() {
	s.answerImports(2)
	variables := map[string]interface{}{"ROLE_NAME": "Admin"}

	response, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{Options: throughDefaultGateway(),
		Content: runtimeProjectDocument + "---\n" + runtimeRoleTemplate, Variables: variables})

	s.Require().Nil(svcErr)
	s.Contains(s.projects.projects, "project-1")
	s.Require().Len(s.sent, 2, "a dry run, then the import")
	s.True(s.sent[0].DryRun)
	s.False(s.sent[1].DryRun)
	s.Equal([]map[string]interface{}{{"resource_type": "role", "id": "role-1", "name": "Admin"}},
		s.decodeDocuments(s.sent[1].Content), "the variables are resolved before the content is split")
	s.Nil(s.sent[1].Variables)
	s.Equal(s.sent[0].Content, s.sent[1].Content)
	s.Equal(2, response.Summary.TotalDocuments)
	s.Equal(0, response.Summary.Failed)
	s.Len(response.Results, 2)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportWritesTheDefaultGatewayFirst() {
	s.answerImports(2)
	s.onImport = func(request ImportRequest) {
		s.Empty(s.projects.imported, "nothing is written here before the default gateway")
	}

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: projectAndRole})

	s.Require().Nil(svcErr)
	s.Require().Len(s.sent, 2)
	s.Equal([]string{"project-1"}, s.projects.imported)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportWritesNothingWhenTheDryRunFails() {
	s.answerImports(1)
	s.dryRunFailed = 1

	response, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: projectAndRole})

	s.Require().Nil(svcErr)
	s.Empty(s.projects.projects, "the project is not written")
	s.Require().Len(s.sent, 1, "only the dry run is sent")
	s.True(s.sent[0].DryRun)
	s.Equal(1, response.Summary.Failed)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsDryRunIsOnlyADryRun() {
	s.answerImports(1)

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: projectAndRole, DryRun: true})

	s.Require().Nil(svcErr)
	s.Empty(s.projects.projects)
	s.Require().Len(s.sent, 1)
	s.True(s.sent[0].DryRun)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportOfOnlyProjectsDoesNotCallTheDefaultGateway() {
	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: runtimeProjectDocument})

	s.Require().Nil(svcErr)
	s.Contains(s.projects.projects, "project-1")
	s.runtime.AssertNotCalled(s.T(), "DefaultImporter", mock.Anything)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportFindsTheDefaultGatewayOnce() {
	s.answerImports(2)

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: projectAndRole,
			Variables: map[string]interface{}{"ROLE_NAME": "Admin"}})

	s.Require().Nil(svcErr)
	s.Require().Len(s.sent, 2, "the dry run and the import go through the importer found")
	s.True(s.sent[0].DryRun)
	s.False(s.sent[1].DryRun)
	s.runtime.AssertNumberOfCalls(s.T(), "DefaultImporter", 1)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportResolvesATemplateAcrossDocuments() {
	content := "{{range .PROJECTS}}---\nresource_type: project\nid: {{.}}\nhandle: {{.}}\n" +
		"displayName: {{.}}\n{{end}}"

	_, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{
		Options: throughDefaultGateway(), Content: content,
		Variables: map[string]interface{}{"PROJECTS": []interface{}{"shop", "blog"}},
	})

	s.Require().Nil(svcErr)
	s.Contains(s.projects.projects, "shop")
	s.Contains(s.projects.projects, "blog")
	s.runtime.AssertNotCalled(s.T(), "DefaultImporter", mock.Anything)
}

// A value is evaluated once, as in any import: one that reads as a template reaches each side as it is.
func (s *RuntimeImportTestSuite) TestAnOperatorsImportEvaluatesEachValueOnce() {
	s.answerImports(2)
	content := "resource_type: project\nid: project-1\nhandle: shop\ndisplayName: '{{.NAME}}'\n---\n" +
		"resource_type: role\nid: role-1\nname: '{{.NAME}}'\ndescription: '{{t(roles.admin)}}'\n"

	response, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{
		Options: throughDefaultGateway(), Content: content,
		Variables: map[string]interface{}{"NAME": "{{.SECOND}}"},
	})

	s.Require().Nil(svcErr)
	s.Equal(0, response.Summary.Failed)
	s.Equal("{{.SECOND}}", s.projects.projects["project-1"].DisplayName)
	s.Require().Len(s.sent, 2)
	sent, err := resolveTemplate(s.sent[1].Content, nil)
	s.Require().NoError(err)
	role := s.decodeDocuments(sent)
	s.Require().Len(role, 1)
	s.Equal("{{.SECOND}}", role[0]["name"])
	s.Equal("{{t(roles.admin)}}", role[0]["description"])
}

// An import that stops at its first failure writes nothing here after the default gateway fails a document.
func (s *RuntimeImportTestSuite) TestAnOperatorsImportStopsAtAFailureOfTheDefaultGateway() {
	s.answerImports(2)
	s.writeFailed = 1
	stop := false

	response, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{
		Options: &ImportOptions{ThroughDefaultGateway: true, ContinueOnError: &stop}, Content: projectAndRole,
	})

	s.Require().Nil(svcErr)
	s.Equal(1, response.Summary.Failed)
	s.Empty(s.projects.projects, "the project is not written")
}

// An import that continues after a failure writes here what the control plane keeps.
func (s *RuntimeImportTestSuite) TestAnOperatorsImportContinuesAfterAFailureOfTheDefaultGateway() {
	s.answerImports(2)
	s.writeFailed = 1

	response, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: projectAndRole})

	s.Require().Nil(svcErr)
	s.Equal(1, response.Summary.Failed)
	s.Contains(s.projects.projects, "project-1")
}

func (s *RuntimeImportTestSuite) TestAnImportWhoseTemplateDoesNotResolveIsRefused() {
	s.withProject()
	cases := []struct {
		name    string
		request *ImportRequest
	}{
		{"operator", &ImportRequest{Options: throughDefaultGateway(), Content: runtimeRoleTemplate}},
		{"project", &ImportRequest{ProjectID: "project-1", Content: runtimeRoleTemplate}},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			_, svcErr := s.svc.ImportResources(operatorContext(), tc.request)

			s.Require().NotNil(svcErr)
			s.Equal(ErrorTemplateResolutionFailed.Code, svcErr.Code)
			s.Empty(s.sent)
		})
	}
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportReadsTheTypeOfADocumentAsYAML() {
	cases := []struct {
		name    string
		content string
	}{
		{"quoted key", "\"resource_type\": project\nid: project-1\nhandle: shop\ndisplayName: Shop\n"},
		{"flow style", "{resource_type: project, id: project-1, handle: shop, displayName: Shop}\n"},
		{"variables", "resource_type: {{.TYPE}}\nid: project-1\nhandle: shop\ndisplayName: Shop\n"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()

			_, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{
				Options: throughDefaultGateway(), Content: tc.content,
				Variables: map[string]interface{}{"TYPE": "project"},
			})

			s.Require().Nil(svcErr)
			s.Contains(s.projects.projects, "project-1", "the project is kept here")
		})
	}
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportSplitsADocumentStartingOnItsSeparator() {
	s.answerImports(2)
	content := runtimeProjectDocument + "--- {resource_type: role, id: role-1, name: Admin}\n"

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: content})

	s.Require().Nil(svcErr)
	s.Contains(s.projects.projects, "project-1")
	s.Require().Len(s.sent, 2)
	s.Equal([]map[string]interface{}{{"resource_type": "role", "id": "role-1", "name": "Admin"}},
		s.decodeDocuments(s.sent[1].Content))
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportOfInvalidYAMLIsRefused() {
	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: "resource_type: [role\n"})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidYAMLContent.Code, svcErr.Code)
	s.Empty(s.projects.projects)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportSendsTheDeletionsWhereTheResourcesAreKept() {
	s.answerImports(2)
	deletions := []ResourceDeletion{{ResourceType: "role", ID: "role-1"}}

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Deletions: deletions})

	s.Require().Nil(svcErr)
	s.Require().Len(s.sent, 2)
	s.Equal(deletions, s.sent[1].Deletions)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportReportsTheDefaultGatewayRefusing() {
	sender := gatewaymock.NewImportSenderInterfaceMock(s.T())
	sender.EXPECT().Send(mock.Anything, mock.Anything).Return(nil, &ErrorInvalidImportRequest)
	s.runtime.EXPECT().DefaultImporter(mock.Anything).Return(sender, nil)

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: runtimeRoleDocument})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidImportRequest.Code, svcErr.Code)
}

func (s *RuntimeImportTestSuite) TestAnOperatorsImportReportsTheDefaultGatewayNotFound() {
	s.runtime.EXPECT().DefaultImporter(mock.Anything).Return(nil, &tidcommon.InternalServerError)

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Options: throughDefaultGateway(), Content: projectAndRole,
			Variables: map[string]interface{}{"ROLE_NAME": "Admin"}})

	s.Require().NotNil(svcErr)
	s.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	s.Empty(s.projects.projects)
}

// The control plane gives every document the project before sending it, so a default gateway that does
// not read a request's project still imports into the project.
func (s *RuntimeImportTestSuite) TestAProjectImportIsGivenTheProjectBeforeItIsSent() {
	s.withProject()
	s.answerImports(2)
	content := runtimeRoleTemplate + "---\n" + runtimeAppDocument
	variables := map[string]interface{}{"ROLE_NAME": "Admin"}

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{ProjectID: "project-1", Content: content, Variables: variables})

	s.Require().Nil(svcErr)
	s.Require().Len(s.sent, 2)
	s.True(s.sent[0].DryRun)
	sent := s.sent[1]
	s.False(sent.DryRun)
	s.Empty(sent.ProjectID, "the request names no project a default gateway could ignore")
	s.Empty(sent.Variables, "the content is resolved here")
	docs := s.decodeDocuments(sent.Content)
	s.Require().Len(docs, 2)
	for _, doc := range docs {
		s.Equal("project-1", doc["projectId"])
	}
	s.Equal("Admin", docs[0]["name"])
}

func (s *RuntimeImportTestSuite) TestAProjectImportIsRefusedForWhatAProjectNeverHolds() {
	s.withProject()
	for _, tc := range projectImportCases {
		s.Run(tc.name, func() {
			_, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{
				ProjectID: "project-1", Content: tc.content, Deletions: tc.deletions,
				Variables: map[string]interface{}{"ROLE_NAME": "Admin"},
			})

			s.Require().NotNil(svcErr)
			s.Equal(tc.code, svcErr.Code)
			s.Empty(s.sent)
		})
	}
	s.runtime.AssertNotCalled(s.T(), "DefaultImporter", mock.Anything)
}

func (s *RuntimeImportTestSuite) TestAProjectImportIntoAProjectThatDoesNotExistIsRefused() {
	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{ProjectID: "project-1", Content: runtimeRoleDocument})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorProjectNotFound.Code, svcErr.Code)
}

func (s *RuntimeImportTestSuite) TestAProjectImportIsRefusedWhereItIsNotForwarded() {
	s.withProject()
	cases := []struct {
		name    string
		ctx     context.Context
		managed bool
	}{
		{"managed", operatorContext(), true},
		{"without a token", context.Background(), false},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			_, svcErr := s.svc.ImportResources(tc.ctx,
				&ImportRequest{ProjectID: "project-1", Content: runtimeAppDocument, Managed: tc.managed})

			s.Require().NotNil(svcErr)
			s.Equal(ErrorProjectImportNotServed.Code, svcErr.Code)
		})
	}
}

func (s *RuntimeImportTestSuite) TestAProjectImportIsRefusedWithoutTheProjectService() {
	s.svc.projectService = nil

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{ProjectID: "project-1", Content: runtimeAppDocument})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorProjectImportNotServed.Code, svcErr.Code)
}

// A deployment that does not forward, such as a data plane, refuses an import for a project.
func (s *RuntimeImportTestSuite) TestADeploymentThatDoesNotForwardRefusesAProjectImport() {
	roleSvc := &fakeRoleService{}
	svc := newImportService(
		nil, nil, nil, nil, nil, nil, roleSvc, &fakeRoleAssignmentService{},
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, discardingBus{})

	_, svcErr := svc.ImportResources(operatorContext(),
		&ImportRequest{ProjectID: "project-1", Content: runtimeRoleDocument})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorProjectImportNotServed.Code, svcErr.Code)
	s.Empty(roleSvc.created)
}

func (s *RuntimeImportTestSuite) TestGiveProjectReplacesTheProjectEveryDocumentNames() {
	cases := []struct {
		name    string
		content string
	}{
		{"plain", "resource_type: role\nid: role-1\nprojectId: project-other\nname: Admin\n"},
		{"folded", "resource_type: role\nid: role-1\nprojectId: >\n  project\n  other\nname: Admin\n"},
		{"quoted key", "resource_type: role\nid: role-1\n\"projectId\": project-other\nname: Admin\n"},
		{"flow style", "{resource_type: role, id: role-1, name: Admin}\n"},
		{"none", "resource_type: role\nid: role-1\nname: Admin\n"},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			docs, err := parseDocuments(tc.content)
			s.Require().NoError(err)

			s.Require().Nil(giveProject(docs, &ImportRequest{ProjectID: "project-1"}))

			s.Require().Len(docs, 1)
			var decoded map[string]interface{}
			s.Require().NoError(docs[0].Node.Decode(&decoded))
			s.Equal(map[string]interface{}{
				"resource_type": "role", "id": "role-1", "name": "Admin", "projectId": "project-1",
			}, decoded)
			out, err := yaml.Marshal(docs[0].Node)
			s.Require().NoError(err)
			s.NotContains(string(out), "other")
		})
	}
}

func (s *RuntimeImportTestSuite) TestGiveProjectRefusesWhatAProjectNeverHolds() {
	docs, err := parseDocuments(runtimeProjectDocument)
	s.Require().NoError(err)

	svcErr := giveProject(docs, &ImportRequest{ProjectID: "project-1"})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorControlPlaneResourceInProject.Code, svcErr.Code)
	svcErr = giveProject(nil, &ImportRequest{ProjectID: "project-1",
		Deletions: []ResourceDeletion{{ResourceType: "role", ID: "x"}}})
	s.Require().NotNil(svcErr)
	s.Equal(ErrorDeletionInProjectImport.Code, svcErr.Code)
}

func (s *RuntimeImportTestSuite) TestAnEmptyOperatorsImportIsRefused() {
	_, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{Options: throughDefaultGateway()})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorInvalidImportRequest.Code, svcErr.Code)
}

// The default gateway is reached as the caller, so a call without a bearer token may not ask for it.
func (s *RuntimeImportTestSuite) TestAnImportThroughTheDefaultGatewayWithoutATokenIsRefused() {
	_, svcErr := s.svc.ImportResources(context.Background(),
		&ImportRequest{Options: throughDefaultGateway(), Content: runtimeProjectDocument})

	s.Require().NotNil(svcErr)
	s.Equal(ErrorForwardingNeedsToken.Code, svcErr.Code)
	s.Empty(s.projects.projects, "nothing is imported to the control plane's own store")
}

func (s *RuntimeImportTestSuite) TestAnImportThatDoesNotAskForTheDefaultGatewayStaysHere() {
	_, svcErr := s.svc.ImportResources(operatorContext(), &ImportRequest{Content: runtimeProjectDocument})

	s.Require().Nil(svcErr)
	s.Contains(s.projects.projects, "project-1")
}

func (s *RuntimeImportTestSuite) TestTheDefaultGatewayImportsWhatItHolds() {
	s.answerImports(2)

	_, svcErr := s.svc.ImportResources(operatorContext(),
		&ImportRequest{Content: runtimeRoleDocument, Options: throughDefaultGateway()})

	s.Require().Nil(svcErr)
	s.Require().Len(s.sent, 2)
	s.False(s.sent[1].Options.ThroughDefaultGateway)
}
