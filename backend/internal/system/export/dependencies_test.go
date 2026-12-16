// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package export

import (
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/log"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
)

// documentExporter exports each resource as the document it holds, by id.
type documentExporter struct {
	resourceType string
	documents    map[string]string
}

func (e *documentExporter) GetResourceType() string      { return e.resourceType }
func (e *documentExporter) GetParameterizerType() string { return e.resourceType }

func (e *documentExporter) GetAllResourceIDs(context.Context) ([]string, *tidcommon.ServiceError) {
	ids := make([]string, 0, len(e.documents))
	for id := range e.documents {
		ids = append(ids, id)
	}
	return ids, nil
}

func (e *documentExporter) GetResourceByID(_ context.Context, id string) (interface{}, string,
	*tidcommon.ServiceError) {
	document, ok := e.documents[id]
	if !ok {
		return nil, "", &tidcommon.InternalServerError
	}
	return document, id, nil
}

func (e *documentExporter) ValidateResource(_ context.Context, _ interface{}, id string,
	_ *log.Logger) (string, *declarativeresource.ExportError) {
	return id, nil
}

func (e *documentExporter) GetResourceRules() *declarativeresource.ResourceRules { return nil }

// documentParameterizer writes a resource as the document it is.
type documentParameterizer struct{}

func (documentParameterizer) ToParameterizedYAML(_ context.Context, obj interface{}, _, _ string,
	_ *declarativeresource.ResourceRules) (string, map[string]string, map[string]bool, error) {
	return obj.(string), nil, nil, nil
}

func (documentParameterizer) PlaceholderValues(context.Context, interface{}, string, string,
	*declarativeresource.ResourceRules) (map[string]string, map[string]string, error) {
	return nil, nil, nil
}

type DependenciesTestSuite struct {
	suite.Suite
	service ExportServiceInterface
}

func TestDependenciesTestSuite(t *testing.T) {
	suite.Run(t, new(DependenciesTestSuite))
}

func (s *DependenciesTestSuite) SetupTest() {
	exporters := []declarativeresource.ResourceExporter{
		&documentExporter{resourceTypeApplication, map[string]string{
			"app-1": "id: app-1\nname: flow-1\nauthFlowId: flow-1\nouId: ou-1\nstore: session\n",
			"app-2": "id: app-2\nname: Second\n",
		}},
		&documentExporter{resourceTypeFlow, map[string]string{
			"flow-1": "id: flow-1\nname: Sign in\nnodes:\n  - connection: idp-1\n",
			"flow-2": "id: flow-2\nname: Unused\n",
		}},
		&documentExporter{resourceTypeConnection, map[string]string{
			"idp-1": "id: idp-1\nname: Google\nouId: ou-1\n",
		}},
		&documentExporter{resourceTypeOU, map[string]string{
			"ou-1": "id: ou-1\nname: Root\n",
		}},
		&documentExporter{resourceTypeUser, map[string]string{
			"user-1": "id: user-1\nname: Ann\n",
		}},
		&documentExporter{resourceTypeServerConfig, map[string]string{
			"session": "id: session\nname: Session\n",
		}},
	}
	s.service = newExportService(exporters, documentParameterizer{}, discardingBus{}, nil, nil)
}

func (s *DependenciesTestSuite) ids(response *ExportResponse) []string {
	ids := make([]string, 0, len(response.Files))
	for _, file := range response.Files {
		ids = append(ids, file.ResourceType+"/"+file.ResourceID)
	}
	return ids
}

// A selection with dependencies carries what its resources name, and what those name in turn.
func (s *DependenciesTestSuite) TestASelectionCarriesWhatItNames() {
	response, svcErr := s.service.ReadResources(context.Background(), &ExportRequest{
		Applications: []string{"app-1"}, Options: &ExportOptions{IncludeDependencies: true},
	})

	s.Require().Nil(svcErr)
	s.ElementsMatch([]string{"application/app-1", "flow/flow-1", "connection/idp-1",
		"organization_unit/ou-1"}, s.ids(response))
	s.Equal(1, response.Summary.ResourceTypes[resourceTypeApplication])
}

// Without the option, only what was picked is exported.
func (s *DependenciesTestSuite) TestASelectionWithoutDependenciesCarriesOnlyWhatWasPicked() {
	response, svcErr := s.service.ReadResources(context.Background(), &ExportRequest{
		Applications: []string{"app-1"},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{"application/app-1"}, s.ids(response))
}

// A value under a field that describes the resource is never a reference, even when it equals an id.
func (s *DependenciesTestSuite) TestADescribingFieldIsNotAReference() {
	response, svcErr := s.service.ReadResources(context.Background(), &ExportRequest{
		Applications: []string{"app-2"}, Options: &ExportOptions{IncludeDependencies: true},
	})

	s.Require().Nil(svcErr)
	s.Equal([]string{"application/app-2"}, s.ids(response))
}

// A value that equals a server config section id does not pull the section in, as it is deployment wide.
func (s *DependenciesTestSuite) TestAServerConfigSectionIsNotPulledIn() {
	response, svcErr := s.service.ReadResources(context.Background(), &ExportRequest{
		Applications: []string{"app-1"}, Options: &ExportOptions{IncludeDependencies: true},
	})

	s.Require().Nil(svcErr)
	s.NotContains(s.ids(response), "server_config/session")
}

// What the selection already takes is not exported twice, and a user a document names is not pulled in.
func (s *DependenciesTestSuite) TestWhatIsAlreadySelectedIsNotRepeated() {
	response, svcErr := s.service.ReadResources(context.Background(), &ExportRequest{
		Applications:      []string{"app-1"},
		Flows:             []string{"flow-1"},
		OrganizationUnits: []string{"*"},
		Users:             []string{"user-1"},
		Options:           &ExportOptions{IncludeDependencies: true},
	})

	s.Require().Nil(svcErr)
	s.ElementsMatch([]string{"application/app-1", "flow/flow-1", "connection/idp-1", "organization_unit/ou-1",
		"user/user-1"}, s.ids(response))
}

func (s *DependenciesTestSuite) TestScalarsOfReadsMappingValuesListItemsAndIDLists() {
	document := "id: a\nname: skipped\nouId: 'ou-1'\nroles:\n  - role-1\nassignGroup: g-1, g-2\n"

	s.ElementsMatch([]string{"a", "ou-1", "role-1", "g-1", "g-2"}, scalarsOf(document))
}
