// Copyright 2025 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ou

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/thunder-id/thunderid/internal/system/config"
	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
	"github.com/thunder-id/thunderid/internal/system/declarative_resource/entity"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

type DeclarativeResourceTestSuite struct {
	suite.Suite
	mockService *OrganizationUnitServiceInterfaceMock
	exporter    declarativeresource.ResourceExporter
}

func TestDeclarativeResourceTestSuite(t *testing.T) {
	suite.Run(t, new(DeclarativeResourceTestSuite))
}

func (s *DeclarativeResourceTestSuite) SetupTest() {
	s.mockService = NewOrganizationUnitServiceInterfaceMock(s.T())
	s.exporter = NewOUExporterForTest(s.mockService)
}

func (s *DeclarativeResourceTestSuite) TestGetResourceType() {
	resourceType := s.exporter.GetResourceType()
	assert.Equal(s.T(), "organization_unit", resourceType)
}

func (s *DeclarativeResourceTestSuite) TestGetParameterizerType() {
	paramType := s.exporter.GetParameterizerType()
	assert.Equal(s.T(), "OrganizationUnit", paramType)
}

func (s *DeclarativeResourceTestSuite) TestGetResourceByID() {
	ou := OrganizationUnit{
		ID:          "test-ou-1",
		Handle:      "test",
		Name:        "Test OU",
		Description: "Test organization unit",
		Parent:      nil,
	}

	s.mockService.EXPECT().GetOrganizationUnit(mock.Anything, "test-ou-1").
		Return(ou, (*tidcommon.ServiceError)(nil))

	resource, name, err := s.exporter.GetResourceByID(context.Background(), "test-ou-1")
	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "Test OU", name)
	assert.NotNil(s.T(), resource)

	retrievedOU, ok := resource.(*OrganizationUnit)
	assert.True(s.T(), ok)
	assert.Equal(s.T(), "test-ou-1", retrievedOU.ID)
}

// An export leaves out a theme or layout deleted since the organization unit chose it, once the check is set.
func (s *DeclarativeResourceTestSuite) TestGetResourceByID_DropsDeletedThemeAndLayout() {
	design := newDesignCheckerMock(s.T())
	design.EXPECT().DropDeletedDesign(mock.Anything, "theme-gone", "layout-ok").Return("", "layout-ok").Once()
	s.Require().NoError(SetExporterDesignChecker(s.exporter, design))
	s.mockService.EXPECT().GetOrganizationUnit(mock.Anything, "ou-1").Return(
		OrganizationUnit{ID: "ou-1", Name: "Sales", ThemeID: "theme-gone", LayoutID: "layout-ok"},
		(*tidcommon.ServiceError)(nil))

	resource, _, err := s.exporter.GetResourceByID(context.Background(), "ou-1")

	s.Require().Nil(err)
	exported := resource.(*OrganizationUnit)
	s.Empty(exported.ThemeID)
	s.Equal("layout-ok", exported.LayoutID)
}

// The setter refuses an exporter that is not the organization unit exporter.
func (s *DeclarativeResourceTestSuite) TestSetExporterDesignChecker_RefusesAnotherExporter() {
	s.Error(SetExporterDesignChecker(nil, nil))
}

func (s *DeclarativeResourceTestSuite) TestValidateResource() {
	ou := &OrganizationUnit{
		ID:     "test-ou-1",
		Handle: "test",
		Name:   "Test OU",
	}

	name, err := s.exporter.ValidateResource(context.Background(), ou, "test-ou-1", nil)
	assert.Nil(s.T(), err)
	assert.Equal(s.T(), "Test OU", name)
}

func (s *DeclarativeResourceTestSuite) TestValidateResourceInvalidType() {
	invalidResource := "not an OU"

	name, err := s.exporter.ValidateResource(context.Background(), invalidResource, "test-id", nil)
	assert.NotNil(s.T(), err)
	assert.Empty(s.T(), name)
	assert.Equal(s.T(), "INVALID_TYPE", err.Code)
}

func (s *DeclarativeResourceTestSuite) TestParseToOU() {
	yamlData := []byte(`
id: test-ou-1
handle: test
name: Test OU
description: Test organization unit
parent: parent-id
`)

	ou, err := parseToOU(yamlData)
	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), ou)
	assert.Equal(s.T(), "test-ou-1", ou.ID)
	assert.Equal(s.T(), "test", ou.Handle)
	assert.Equal(s.T(), "Test OU", ou.Name)
	assert.Equal(s.T(), "Test organization unit", ou.Description)
	assert.NotNil(s.T(), ou.Parent)
	assert.Equal(s.T(), "parent-id", *ou.Parent)
}

func (s *DeclarativeResourceTestSuite) TestParseToOUWithoutParent() {
	yamlData := []byte(`
id: root-ou
handle: root
name: Root OU
description: Root organization unit
`)

	ou, err := parseToOU(yamlData)
	assert.NoError(s.T(), err)
	assert.NotNil(s.T(), ou)
	assert.Equal(s.T(), "root-ou", ou.ID)
	assert.Equal(s.T(), "root", ou.Handle)
	assert.Equal(s.T(), "Root OU", ou.Name)
	assert.Nil(s.T(), ou.Parent)
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapper() {
	fbStore, _ := newFileBasedStore()
	store := fbStore.(*fileBasedStore)
	ou := &OrganizationUnit{
		ID:     "test-ou-1",
		Handle: "test",
		Name:   "Test OU",
	}

	err := validateOUWrapper(ou, store, nil, false)
	assert.NoError(s.T(), err)
}

// Where projects are served, a declared organization unit names its project, except the system one, which
// names none.
func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperProject() {
	config.ResetServerRuntime()
	cfg := &config.Config{}
	cfg.Server.SystemOUID = testSystemOUID
	s.Require().NoError(config.InitializeServerRuntime("/tmp/test", cfg))
	defer config.ResetServerRuntime()

	for name, tc := range map[string]struct {
		ou             OrganizationUnit
		requireProject bool
		wantErr        string
	}{
		"in a project":             {ou: OrganizationUnit{ID: "ou-1", ProjectID: "project-1"}, requireProject: true},
		"without a project":        {ou: OrganizationUnit{ID: "ou-1"}, requireProject: true, wantErr: "projectId"},
		"without projects served":  {ou: OrganizationUnit{ID: "ou-1"}},
		"system without a project": {ou: OrganizationUnit{ID: testSystemOUID}, requireProject: true},
		"system in a project": {
			ou: OrganizationUnit{ID: testSystemOUID, ProjectID: "project-1"}, wantErr: "system",
		},
	} {
		s.Run(name, func() {
			fbStore, _ := newFileBasedStore()
			ou := tc.ou
			ou.Handle = "test"
			ou.Name = "Test OU"

			err := validateOUWrapper(&ou, fbStore.(*fileBasedStore), nil, tc.requireProject)

			if tc.wantErr == "" {
				s.NoError(err)
				return
			}
			s.ErrorContains(err, tc.wantErr)
		})
	}
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperMissingID() {
	fbStore, _ := newFileBasedStore()
	store := fbStore.(*fileBasedStore)
	ou := &OrganizationUnit{
		Handle: "test",
		Name:   "Test OU",
	}

	err := validateOUWrapper(ou, store, nil, false)
	assert.Error(s.T(), err)
	assert.Contains(s.T(), err.Error(), "ID is required")
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperMissingName() {
	fbStore, _ := newFileBasedStore()
	store := fbStore.(*fileBasedStore)
	ou := &OrganizationUnit{
		ID:     "test-ou-1",
		Handle: "test",
	}

	err := validateOUWrapper(ou, store, nil, false)
	assert.Error(s.T(), err)
	assert.Contains(s.T(), err.Error(), "name is required")
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperMissingHandle() {
	fbStore, _ := newFileBasedStore()
	store := fbStore.(*fileBasedStore)
	ou := &OrganizationUnit{
		ID:   "test-ou-1",
		Name: "Test OU",
	}

	err := validateOUWrapper(ou, store, nil, false)
	assert.Error(s.T(), err)
	assert.Contains(s.T(), err.Error(), "handle is required")
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperDuplicateID() {
	fbStore, _ := newFileBasedStore()
	store := fbStore.(*fileBasedStore)

	// First OU - should succeed
	ou1 := &OrganizationUnit{
		ID:     "test-ou-duplicate",
		Handle: "test1",
		Name:   "Test OU 1",
	}

	err := store.CreateOrganizationUnit(context.Background(), *ou1)
	assert.NoError(s.T(), err)

	// Second OU with same ID - should fail validation
	ou2 := &OrganizationUnit{
		ID:     "test-ou-duplicate",
		Handle: "test2",
		Name:   "Test OU 2",
	}

	err = validateOUWrapper(ou2, store, nil, false)
	assert.Error(s.T(), err)
	assert.Contains(s.T(), err.Error(), "duplicate organization unit ID")
	assert.Contains(s.T(), err.Error(), "test-ou-duplicate")
	assert.Contains(s.T(), err.Error(), "declarative resources")
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperDuplicateIDInDBStore() {
	fs, _ := newFileBasedStore()
	fileStore := fs.(*fileBasedStore)
	dbStore := newOrganizationUnitStoreInterfaceMock(s.T())

	// Mock dbStore to return that the ID exists
	dbStore.On("IsOrganizationUnitExists", mock.Anything, "test-ou-db-duplicate").
		Return(true, nil).
		Once()

	// Try to add an OU with an ID that exists in DB
	ou := &OrganizationUnit{
		ID:     "test-ou-db-duplicate",
		Handle: "test",
		Name:   "Test OU",
	}

	err := validateOUWrapper(ou, fileStore, dbStore, false)
	assert.Error(s.T(), err)
	assert.Contains(s.T(), err.Error(), "duplicate organization unit ID")
	assert.Contains(s.T(), err.Error(), "test-ou-db-duplicate")
	assert.Contains(s.T(), err.Error(), "database")

	dbStore.AssertExpectations(s.T())
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperNoDuplicateInCompositeMode() {
	fs, _ := newFileBasedStore()
	fileStore := fs.(*fileBasedStore)
	dbStore := newOrganizationUnitStoreInterfaceMock(s.T())

	// Mock dbStore to return that the ID does not exist
	dbStore.On("IsOrganizationUnitExists", mock.Anything, "test-ou-new").
		Return(false, nil).
		Once()

	// Valid OU that doesn't exist in either store
	ou := &OrganizationUnit{
		ID:     "test-ou-new",
		Handle: "test",
		Name:   "Test OU",
	}

	err := validateOUWrapper(ou, fileStore, dbStore, false)
	assert.NoError(s.T(), err)

	dbStore.AssertExpectations(s.T())
}

func (s *DeclarativeResourceTestSuite) TestValidateOUWrapperErrorInDBStore() {
	fs, _ := newFileBasedStore()
	fileStore := fs.(*fileBasedStore)
	dbStore := newOrganizationUnitStoreInterfaceMock(s.T())

	// Mock dbStore to return an error
	dbStore.On("IsOrganizationUnitExists", mock.Anything, "test-ou-db-error").
		Return(false, fmt.Errorf("database connection failed")).
		Once()

	// Try to add an OU when DB check fails
	ou := &OrganizationUnit{
		ID:     "test-ou-db-error",
		Handle: "test",
		Name:   "Test OU",
	}

	err := validateOUWrapper(ou, fileStore, dbStore, false)
	assert.Error(s.T(), err)
	assert.Contains(s.T(), err.Error(), "failed to check organization unit existence")
	assert.Contains(s.T(), err.Error(), "database connection failed")

	dbStore.AssertExpectations(s.T())
}

func (s *DeclarativeResourceTestSuite) TestGetResourceRules() {
	rules := s.exporter.GetResourceRules()
	assert.NotNil(s.T(), rules)
	assert.Empty(s.T(), rules.Variables)
	assert.Empty(s.T(), rules.ArrayVariables)
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_NoOUs() {
	// Test with empty result
	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.Nil(s.T(), err)
	assert.Empty(s.T(), ids)
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_RootOUsOnly() {
	// Test with only root OUs (no children)
	rootOU1 := OrganizationUnitBasic{
		ID:     "root-1",
		Handle: "root1",
		Name:   "Root 1",
	}
	rootOU2 := OrganizationUnitBasic{
		ID:     "root-2",
		Handle: "root2",
		Name:   "Root 2",
	}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{rootOU1, rootOU2},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative to indicate these are mutable OUs
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-2").Return(false)

	// Mock GetOrganizationUnitChildren to return empty lists for both roots
	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-2", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.Nil(s.T(), err)
	assert.Len(s.T(), ids, 2)
	assert.Contains(s.T(), ids, "root-1")
	assert.Contains(s.T(), ids, "root-2")
}

func (s *DeclarativeResourceTestSuite) TestGetProjectResourceIDs() {
	s.mockService.EXPECT().GetOrganizationUnitListByProject(mock.Anything, "project-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{TotalResults: 2, OrganizationUnits: []OrganizationUnitBasic{
			{ID: "top-1", ProjectID: "project-1"}, {ID: "declared-1", ProjectID: "project-1"},
		}}, (*tidcommon.ServiceError)(nil))
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "top-1").Return(false)
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "declared-1").Return(true)
	s.mockService.EXPECT().GetOrganizationUnitChildren(mock.Anything, "top-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{OrganizationUnits: []OrganizationUnitBasic{
			{ID: "child-1", ProjectID: "project-1"},
		}}, (*tidcommon.ServiceError)(nil))
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-1").Return(false)
	s.mockService.EXPECT().GetOrganizationUnitChildren(mock.Anything, "child-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{OrganizationUnits: []OrganizationUnitBasic{}},
			(*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.(declarativeresource.ProjectScopedExporter).
		GetProjectResourceIDs(context.Background(), "project-1")

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), []string{"top-1", "child-1"}, ids)
}

// A project with more top organization units than one page holds exports every one of them.
func (s *DeclarativeResourceTestSuite) TestGetProjectResourceIDs_ReadsEveryPage() {
	s.mockService.EXPECT().GetOrganizationUnitListByProject(mock.Anything, "project-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{TotalResults: 2, OrganizationUnits: []OrganizationUnitBasic{
			{ID: "top-1", ProjectID: "project-1"},
		}}, (*tidcommon.ServiceError)(nil))
	s.mockService.EXPECT().GetOrganizationUnitListByProject(mock.Anything, "project-1", 100, 1, mock.Anything).
		Return(&OrganizationUnitListResponse{TotalResults: 2, OrganizationUnits: []OrganizationUnitBasic{
			{ID: "top-2", ProjectID: "project-1"},
		}}, (*tidcommon.ServiceError)(nil))
	for _, id := range []string{"top-1", "top-2"} {
		s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, id).Return(false)
		s.mockService.EXPECT().GetOrganizationUnitChildren(mock.Anything, id, 100, 0, mock.Anything).
			Return(&OrganizationUnitListResponse{OrganizationUnits: []OrganizationUnitBasic{}},
				(*tidcommon.ServiceError)(nil))
	}

	ids, err := s.exporter.(declarativeresource.ProjectScopedExporter).
		GetProjectResourceIDs(context.Background(), "project-1")

	assert.Nil(s.T(), err)
	assert.Equal(s.T(), []string{"top-1", "top-2"}, ids)
}

func (s *DeclarativeResourceTestSuite) TestGetProjectResourceIDs_Error() {
	s.mockService.EXPECT().GetOrganizationUnitListByProject(mock.Anything, "project-1", 100, 0, mock.Anything).
		Return(nil, &ErrorInvalidFilter)

	ids, err := s.exporter.(declarativeresource.ProjectScopedExporter).
		GetProjectResourceIDs(context.Background(), "project-1")

	assert.Nil(s.T(), ids)
	assert.Equal(s.T(), &ErrorInvalidFilter, err)
}

func (s *DeclarativeResourceTestSuite) TestGetResourceProjectID() {
	exporter := s.exporter.(declarativeresource.ProjectScopedExporter)

	assert.Equal(s.T(), "project-1", exporter.GetResourceProjectID(&OrganizationUnit{ProjectID: "project-1"}))
	assert.Empty(s.T(), exporter.GetResourceProjectID(&OrganizationUnit{}))
	assert.Empty(s.T(), exporter.GetResourceProjectID("not an organization unit"))
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_WithChildren() {
	// Test with nested OUs
	rootOU := OrganizationUnitBasic{
		ID:     "root-1",
		Handle: "root",
		Name:   "Root OU",
	}
	childOU := OrganizationUnitBasic{
		ID:     "child-1",
		Handle: "child",
		Name:   "Child OU",
	}
	grandchildOU := OrganizationUnitBasic{
		ID:     "grandchild-1",
		Handle: "grandchild",
		Name:   "Grandchild OU",
	}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{rootOU},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative to indicate these are mutable OUs
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)

	// Mock children at each level
	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{childOU},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{grandchildOU},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "grandchild-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "grandchild-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.Nil(s.T(), err)
	assert.Len(s.T(), ids, 3)
	assert.Contains(s.T(), ids, "root-1")
	assert.Contains(s.T(), ids, "child-1")
	assert.Contains(s.T(), ids, "grandchild-1")
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_MultipleRootsWithChildren() {
	// Test with multiple root OUs each having children
	rootOU1 := OrganizationUnitBasic{
		ID:     "root-1",
		Handle: "root1",
		Name:   "Root 1",
	}
	rootOU2 := OrganizationUnitBasic{
		ID:     "root-2",
		Handle: "root2",
		Name:   "Root 2",
	}
	child1 := OrganizationUnitBasic{
		ID:     "child-1",
		Handle: "child1",
		Name:   "Child 1",
	}
	child2 := OrganizationUnitBasic{
		ID:     "child-2",
		Handle: "child2",
		Name:   "Child 2",
	}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{rootOU1, rootOU2},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative to indicate these are mutable OUs
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-2").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{child1},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-2", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{child2},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-2").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-2", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	// The same OUs export in the same order every time, each parent before its children.
	for i := 0; i < 20; i++ {
		ids, err := s.exporter.GetAllResourceIDs(context.Background())
		assert.Nil(s.T(), err)
		assert.Equal(s.T(), []string{"root-1", "child-1", "root-2", "child-2"}, ids)
	}
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_ListsAnOUFoundTwiceOnce() {
	// The list can hold an OU that is also found beneath another; it is exported once, where the
	// list first names it.
	root := OrganizationUnitBasic{ID: "root-1", Handle: "root1", Name: "Root 1"}
	child := OrganizationUnitBasic{ID: "child-1", Handle: "child1", Name: "Child 1"}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{root, child},
		}, (*tidcommon.ServiceError)(nil))
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-1").Return(false)
	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{child},
		}, (*tidcommon.ServiceError)(nil))
	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.Nil(s.T(), err)
	assert.Equal(s.T(), []string{"root-1", "child-1"}, ids)
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_ErrorGettingList() {
	// Test error handling when getting the OU list fails
	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(
			(*OrganizationUnitListResponse)(nil),
			&tidcommon.InternalServerError,
		)

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.NotNil(s.T(), err)
	assert.Nil(s.T(), ids)
	assert.Equal(s.T(), tidcommon.InternalServerError.Code, err.Code)
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_ErrorGettingChildren() {
	// Test error handling when getting children fails
	rootOU := OrganizationUnitBasic{
		ID:     "root-1",
		Handle: "root",
		Name:   "Root OU",
	}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{rootOU},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative to indicate this is a mutable OU
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(
			(*OrganizationUnitListResponse)(nil),
			&tidcommon.InternalServerError,
		)

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.NotNil(s.T(), err)
	assert.Nil(s.T(), ids)
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_DeepNesting() {
	// Test with deeply nested hierarchy (5 levels)
	level1 := OrganizationUnitBasic{ID: "level-1", Handle: "l1", Name: "Level 1"}
	level2 := OrganizationUnitBasic{ID: "level-2", Handle: "l2", Name: "Level 2"}
	level3 := OrganizationUnitBasic{ID: "level-3", Handle: "l3", Name: "Level 3"}
	level4 := OrganizationUnitBasic{ID: "level-4", Handle: "l4", Name: "Level 4"}
	level5 := OrganizationUnitBasic{ID: "level-5", Handle: "l5", Name: "Level 5"}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{level1},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative for all levels
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "level-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "level-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{level2},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "level-2").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "level-2", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{level3},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "level-3").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "level-3", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{level4},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "level-4").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "level-4", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{level5},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "level-5").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "level-5", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.Nil(s.T(), err)
	assert.Len(s.T(), ids, 5)
	for i := 1; i <= 5; i++ {
		assert.Contains(s.T(), ids, "level-"+strconv.Itoa(i))
	}
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_MultipleChildrenPerLevel() {
	// Test with multiple children at same level
	rootOU := OrganizationUnitBasic{
		ID:     "root-1",
		Handle: "root",
		Name:   "Root OU",
	}
	child1 := OrganizationUnitBasic{
		ID:     "child-1",
		Handle: "child1",
		Name:   "Child 1",
	}
	child2 := OrganizationUnitBasic{
		ID:     "child-2",
		Handle: "child2",
		Name:   "Child 2",
	}
	child3 := OrganizationUnitBasic{
		ID:     "child-3",
		Handle: "child3",
		Name:   "Child 3",
	}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{rootOU},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative for root
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{child1, child2, child3},
		}, (*tidcommon.ServiceError)(nil))

	// Mock IsOrganizationUnitDeclarative for all children
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-1").Return(false)
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-2").Return(false)
	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-3").Return(false)

	// Each child has no children
	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-2", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-3", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{},
		}, (*tidcommon.ServiceError)(nil))

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.Nil(s.T(), err)
	assert.Len(s.T(), ids, 4)
	assert.Contains(s.T(), ids, "root-1")
	assert.Contains(s.T(), ids, "child-1")
	assert.Contains(s.T(), ids, "child-2")
	assert.Contains(s.T(), ids, "child-3")
}

func (s *DeclarativeResourceTestSuite) TestGetAllResourceIDs_ErrorGettingGrandchildren() {
	rootOU := OrganizationUnitBasic{
		ID:     "root-1",
		Handle: "root",
		Name:   "Root OU",
	}
	childOU := OrganizationUnitBasic{
		ID:     "child-1",
		Handle: "child",
		Name:   "Child OU",
	}

	s.mockService.EXPECT().
		GetOrganizationUnitList(mock.Anything, 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{rootOU},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "root-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "root-1", 100, 0, mock.Anything).
		Return(&OrganizationUnitListResponse{
			OrganizationUnits: []OrganizationUnitBasic{childOU},
		}, (*tidcommon.ServiceError)(nil))

	s.mockService.EXPECT().IsOrganizationUnitDeclarative(mock.Anything, "child-1").Return(false)

	s.mockService.EXPECT().
		GetOrganizationUnitChildren(mock.Anything, "child-1", 100, 0, mock.Anything).
		Return(
			(*OrganizationUnitListResponse)(nil),
			&tidcommon.InternalServerError,
		)

	ids, err := s.exporter.GetAllResourceIDs(context.Background())
	assert.NotNil(s.T(), err)
	assert.Nil(s.T(), ids)
}

// Where projects are served, a declared organization unit in a project has its parent in the same project or is
// placed under the system organization unit, wherever that parent is declared or stored.
func (s *DeclarativeResourceTestSuite) TestValidateDeclaredOUPlacement() {
	config.ResetServerRuntime()
	cfg := &config.Config{}
	cfg.Server.SystemOUID = testSystemOUID
	s.Require().NoError(config.InitializeServerRuntime("/tmp/test", cfg))
	defer config.ResetServerRuntime()
	defer func() { _ = entity.GetInstance().Clear() }()

	parentOf := func(id string) *string { return &id }
	for name, tc := range map[string]struct {
		child   OrganizationUnit
		dbOU    *OrganizationUnit
		wantErr bool
	}{
		"parent in the same project": {
			child: OrganizationUnit{ID: "child", ProjectID: "project-1", Parent: parentOf("root")},
		},
		"parent is the system organization unit": {
			child: OrganizationUnit{ID: "child", ProjectID: "project-1", Parent: parentOf(testSystemOUID)},
		},
		"parent in another project": {
			child:   OrganizationUnit{ID: "child", ProjectID: "project-2", Parent: parentOf("root")},
			wantErr: true,
		},
		"parent stored in another project": {
			child:   OrganizationUnit{ID: "child", ProjectID: "project-1", Parent: parentOf("db-root")},
			dbOU:    &OrganizationUnit{ID: "db-root", ProjectID: "project-2"},
			wantErr: true,
		},
		"parent that exists nowhere": {
			child: OrganizationUnit{ID: "child", ProjectID: "project-1", Parent: parentOf("missing")},
		},
	} {
		s.Run(name, func() {
			_ = entity.GetInstance().Clear()
			fbStore, _ := newFileBasedStore()
			store := fbStore.(*fileBasedStore)
			for _, ou := range []OrganizationUnit{
				{ID: testSystemOUID, Handle: "system", Name: "System"},
				{ID: "root", Handle: "root", Name: "Root", ProjectID: "project-1"},
				tc.child,
			} {
				s.Require().NoError(store.CreateOrganizationUnit(context.Background(), ou))
			}
			dbStore := newOrganizationUnitStoreInterfaceMock(s.T())
			if tc.dbOU != nil {
				dbStore.On("GetOrganizationUnit", mock.Anything, tc.dbOU.ID).Return(*tc.dbOU, nil).Maybe()
			}
			dbStore.On("GetOrganizationUnit", mock.Anything, mock.Anything).
				Return(OrganizationUnit{}, ErrOrganizationUnitNotFound).Maybe()

			err := validateDeclaredOUPlacement(store, dbStore)

			if tc.wantErr {
				s.ErrorContains(err, "another project")
				return
			}
			s.NoError(err)
		})
	}
}
