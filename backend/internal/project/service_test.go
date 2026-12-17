// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package project

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/security"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/managedresourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/transactionmock"
)

const (
	testProjectID   = "019a0000-0000-7000-8000-000000000001"
	testHandle      = "shop"
	testDisplayName = "Shop"
	testDescription = "Online shop"
	testSystemOUID  = "019a0000-0000-7000-8000-0000000000aa"
)

var testCreatedAt = time.Date(2026, 10, 23, 10, 15, 0, 0, time.UTC)

type ProjectServiceTestSuite struct {
	suite.Suite
	mockStore     *projectStoreInterfaceMock
	mockOUService *oumock.OrganizationUnitServiceInterfaceMock
	mockEntities  *projectEntityReaderMock
	service       *projectService
}

func TestProjectServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ProjectServiceTestSuite))
}

func (suite *ProjectServiceTestSuite) SetupTest() {
	suite.mockStore = newProjectStoreInterfaceMock(suite.T())
	suite.mockOUService = oumock.NewOrganizationUnitServiceInterfaceMock(suite.T())
	suite.mockOUService.On("GetSystemOUID", mock.Anything).Return(testSystemOUID, nil).Maybe()
	suite.mockEntities = newProjectEntityReaderMock(suite.T())
	mockTx := transactionmock.NewTransactionerMock(suite.T())
	mockTx.On("Transact", mock.Anything, mock.Anything).
		Return(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Maybe()
	suite.service = newProjectService(suite.mockStore, mockTx, suite.mockOUService, suite.mockEntities,
		discardingBus{}, false)
}

// project is the project the store holds in these tests.
func (suite *ProjectServiceTestSuite) project() Project {
	return Project{
		ID: testProjectID, Handle: "shop", DisplayName: "Shop", Description: testDescription,
		ManagedTypes: []string{string(security.ResourceTypeApplication)}, CreatedAt: testCreatedAt,
	}
}

func (suite *ProjectServiceTestSuite) TestCreateProject_StoresProject() {
	suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
	suite.mockStore.On("CreateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
		return r.ID != "" && r.Handle == testHandle && r.DisplayName == testDisplayName &&
			r.Description == testDescription && !r.CreatedAt.IsZero()
	})).Return(nil)

	created, svcErr := suite.service.CreateProject(context.Background(),
		ProjectRequest{Handle: "shop", DisplayName: "Shop", Description: testDescription})

	suite.Nil(svcErr)
	suite.NotEmpty(created.ID)
	suite.Equal("shop", created.Handle)
	suite.Equal("Shop", created.DisplayName)
	suite.Equal(testDescription, created.Description)
}

// The types a project manages are stored once each, in a fixed order, and a project created without
// any manages none.
func (suite *ProjectServiceTestSuite) TestCreateProject_ManagedTypes() {
	for name, tc := range map[string]struct {
		requested []string
		stored    []string
	}{
		"ordered once each": {[]string{"flow", "app", "flow", "role"}, []string{"app", "role", "flow"}},
		"none":              {nil, []string{}},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
			suite.mockStore.On("CreateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
				return slices.Equal(r.ManagedTypes, tc.stored)
			})).Return(nil)

			created, svcErr := suite.service.CreateProject(context.Background(),
				ProjectRequest{Handle: "shop", DisplayName: "Shop", ManagedTypes: tc.requested})

			suite.Nil(svcErr)
			suite.Equal(tc.stored, created.ManagedTypes)
		})
	}
}

// On a deployment that requires projects, every project manages every type, whatever was requested.
func (suite *ProjectServiceTestSuite) TestCreateProject_ManagedTypesWhenProjectsRequired() {
	for name, tc := range map[string]struct{ requested, stored []string }{
		"some": {requested: []string{"app"}, stored: []string{"app"}},
		"none": {requested: nil, stored: allManagedTypes()},
	} {
		requested := tc.requested
		suite.Run(name, func() {
			suite.SetupTest()
			suite.service.projectsRequired = true
			suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
			suite.mockStore.On("CreateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
				return slices.Equal(r.ManagedTypes, tc.stored)
			})).Return(nil)

			created, svcErr := suite.service.CreateProject(context.Background(),
				ProjectRequest{Handle: "shop", DisplayName: "Shop", ManagedTypes: requested})

			suite.Nil(svcErr)
			suite.Equal(allManagedTypes(), created.ManagedTypes)
		})
	}
}

// On a deployment that requires projects, a project stored with no types, as one created while projects were
// optional, is reported with every type it manages, by itself and in a list.
func (suite *ProjectServiceTestSuite) TestGetProject_EffectiveTypesWhenProjectsRequired() {
	suite.service.projectsRequired = true
	stored := Project{ID: testProjectID, Handle: "shop", DisplayName: "Shop", ManagedTypes: []string{}}
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(stored, nil)
	suite.mockStore.On("GetProjectListCount", mock.Anything).Return(1, nil)
	suite.mockStore.On("GetProjectList", mock.Anything, 10, 0).Return([]Project{stored}, nil)

	project, svcErr := suite.service.GetProject(context.Background(), testProjectID)
	suite.Require().Nil(svcErr)
	suite.Equal(allManagedTypes(), project.ManagedTypes)

	list, svcErr := suite.service.GetProjectList(context.Background(), 10, 0)
	suite.Require().Nil(svcErr)
	suite.Equal(allManagedTypes(), list.Projects[0].ManagedTypes)
}

// Where projects are optional, a project is reported with the types it stored.
func (suite *ProjectServiceTestSuite) TestGetProject_StoredTypesWhenProjectsOptional() {
	stored := Project{ID: testProjectID, Handle: "shop", DisplayName: "Shop", ManagedTypes: []string{"app"}}
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(stored, nil)

	project, svcErr := suite.service.GetProject(context.Background(), testProjectID)

	suite.Require().Nil(svcErr)
	suite.Equal([]string{"app"}, project.ManagedTypes)
}

// A type a project cannot manage, such as connections, is refused, and nothing is stored.
func (suite *ProjectServiceTestSuite) TestCreateProject_UnknownManagedType() {
	_, svcErr := suite.service.CreateProject(context.Background(),
		ProjectRequest{Handle: "shop", DisplayName: "Shop", ManagedTypes: []string{"app", "connection"}})

	suite.Equal(ErrorInvalidManagedTypes, *svcErr)
	suite.mockStore.AssertNotCalled(suite.T(), "CreateProject", mock.Anything, mock.Anything)
}

func (suite *ProjectServiceTestSuite) TestCreateProject_KeepsSuppliedID() {
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
	suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
	suite.mockStore.On("CreateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
		return r.ID == testProjectID
	})).Return(nil)

	created, svcErr := suite.service.CreateProject(context.Background(),
		ProjectRequest{ID: testProjectID, Handle: "shop", DisplayName: "Shop", Description: testDescription})

	suite.Nil(svcErr)
	suite.Equal(testProjectID, created.ID)
	suite.False(created.CreatedAt.IsZero())
}

func (suite *ProjectServiceTestSuite) TestCreateProject_ValidationErrors() {
	cases := []struct {
		name    string
		request ProjectRequest
		wantErr tidcommon.ServiceError
	}{
		{"non uuid id", ProjectRequest{ID: "not-a-uuid", Handle: "shop", DisplayName: "Shop"}, ErrorInvalidProjectID},
		{"missing handle", ProjectRequest{DisplayName: "Shop"}, ErrorInvalidHandle},
		{"malformed handle", ProjectRequest{Handle: "Shop/1", DisplayName: "Shop"}, ErrorInvalidHandle},
		{"long handle", ProjectRequest{Handle: strings.Repeat("a", 101), DisplayName: "Shop"}, ErrorInvalidHandle},
		{"blank display name", ProjectRequest{Handle: "shop", DisplayName: "  "}, ErrorInvalidDisplayName},
		{"long display name", ProjectRequest{Handle: "shop", DisplayName: strings.Repeat("a", 101)},
			ErrorInvalidDisplayName},
		{"long description", ProjectRequest{Handle: "shop", DisplayName: "Shop",
			Description: strings.Repeat("a", 256)}, ErrorInvalidDescription},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			created, svcErr := suite.service.CreateProject(context.Background(), tc.request)

			suite.Nil(created)
			suite.Equal(tc.wantErr, *svcErr)
		})
	}
}

func (suite *ProjectServiceTestSuite) TestCreateProject_IDConflict() {
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

	_, svcErr := suite.service.CreateProject(context.Background(),
		ProjectRequest{ID: testProjectID, Handle: "shop", DisplayName: "Shop"})

	suite.Equal(ErrorProjectIDConflict, *svcErr)
}

func (suite *ProjectServiceTestSuite) TestCreateProject_HandleConflict() {
	suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(suite.project(), nil)

	_, svcErr := suite.service.CreateProject(context.Background(), ProjectRequest{Handle: "shop", DisplayName: "Shop"})

	suite.Equal(ErrorHandleConflict, *svcErr)
	suite.mockStore.AssertNotCalled(suite.T(), "CreateProject", mock.Anything, mock.Anything)
}

func (suite *ProjectServiceTestSuite) TestCreateProject_StoreErrors() {
	suite.Run("id lookup fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("db"))

		_, svcErr := suite.service.CreateProject(context.Background(),
			ProjectRequest{ID: testProjectID, Handle: "shop", DisplayName: "Shop"})

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
	suite.Run("handle lookup fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errors.New("db"))

		_, svcErr := suite.service.CreateProject(context.Background(),
			ProjectRequest{Handle: "shop", DisplayName: "Shop"})

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
	suite.Run("insert loses an ID race", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
		suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
		suite.mockStore.On("CreateProject", mock.Anything, mock.Anything).Return(errProjectIDConflict)

		_, svcErr := suite.service.CreateProject(context.Background(),
			ProjectRequest{ID: testProjectID, Handle: "shop", DisplayName: "Shop"})

		suite.Equal(ErrorProjectIDConflict, *svcErr)
	})
	suite.Run("insert loses a handle race", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
		suite.mockStore.On("CreateProject", mock.Anything, mock.Anything).Return(errProjectHandleConflict)

		_, svcErr := suite.service.CreateProject(context.Background(),
			ProjectRequest{Handle: "shop", DisplayName: "Shop"})

		suite.Equal(ErrorHandleConflict, *svcErr)
	})
	suite.Run("insert fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
		suite.mockStore.On("CreateProject", mock.Anything, mock.Anything).Return(errors.New("db"))

		_, svcErr := suite.service.CreateProject(context.Background(),
			ProjectRequest{Handle: "shop", DisplayName: "Shop"})

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
}

func (suite *ProjectServiceTestSuite) TestGetProject() {
	suite.Run("found", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		project, svcErr := suite.service.GetProject(context.Background(), testProjectID)

		suite.Nil(svcErr)
		suite.Equal(new(suite.project()), project)
	})
	suite.Run("not found", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)

		_, svcErr := suite.service.GetProject(context.Background(), testProjectID)

		suite.Equal(ErrorProjectNotFound, *svcErr)
	})
	suite.Run("store error", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("db"))

		_, svcErr := suite.service.GetProject(context.Background(), testProjectID)

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
}

func (suite *ProjectServiceTestSuite) TestValidateProjectOU() {
	suite.Run("the system organization unit", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		suite.Nil(suite.service.ValidateProjectOU(context.Background(), testProjectID, testSystemOUID,
			security.ResourceTypeApplication))
	})
	suite.Run("an organization unit of the project", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockOUService.On("GetOrganizationUnitProjectID", mock.Anything, "project-ou").
			Return(testProjectID, nil).Once()

		suite.Nil(suite.service.ValidateProjectOU(context.Background(), testProjectID, "project-ou",
			security.ResourceTypeApplication))
	})
	// A resource in a project may be placed in any organization unit that exists.
	for name, ouProjectID := range map[string]string{
		"an organization unit of another project": "another-project",
		"an organization unit of no project":      "",
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
			suite.mockOUService.On("GetOrganizationUnitProjectID", mock.Anything, "other-ou").
				Return(ouProjectID, nil).Once()

			suite.Nil(suite.service.ValidateProjectOU(context.Background(), testProjectID, "other-ou",
				security.ResourceTypeApplication))
		})
	}
}

func (suite *ProjectServiceTestSuite) TestValidateProjectOU_Fails() {
	for name, tc := range map[string]struct {
		storeErr    error
		ouErr       *tidcommon.ServiceError
		ouID        string
		ouLookupErr *tidcommon.ServiceError
		expected    tidcommon.ServiceError
	}{
		"an unknown project": {storeErr: errProjectNotFound, expected: ErrorProjectNotFound},
		"a store error": {
			storeErr: errors.New("db"), expected: tidcommon.InternalServerError,
		},
		"an organization unit that does not exist": {
			ouID: "other-ou", ouLookupErr: &ou.ErrorOrganizationUnitNotFound, expected: ErrorOUNotInProject,
		},
		"an organization unit that cannot be read": {
			ouID: "other-ou", ouLookupErr: &tidcommon.InternalServerError, expected: tidcommon.InternalServerError,
		},
		"no organization unit": {expected: ErrorOUNotInProject},
		"no system organization unit": {
			ouID: testSystemOUID, ouErr: &tidcommon.InternalServerError, expected: tidcommon.InternalServerError,
		},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			if tc.ouErr != nil {
				suite.mockOUService.ExpectedCalls = nil
				suite.mockOUService.On("GetSystemOUID", mock.Anything).Return("", tc.ouErr)
			}
			if tc.storeErr != nil {
				suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, tc.storeErr)
			} else {
				suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
			}
			if tc.ouID != "" && tc.ouID != testSystemOUID {
				suite.mockOUService.On("GetOrganizationUnitProjectID", mock.Anything, tc.ouID).
					Return("", tc.ouLookupErr).Once()
			}

			svcErr := suite.service.ValidateProjectOU(context.Background(), testProjectID, tc.ouID,
				security.ResourceTypeApplication)

			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expected, *svcErr)
		})
	}
}

// A resource can be placed in a project only when the project manages its type, or when every project
// manages every type because projects are required.
func (suite *ProjectServiceTestSuite) TestValidateProjectType() {
	for name, tc := range map[string]struct {
		resourceType     security.ResourceType
		projectsRequired bool
		storeErr         error
		expected         *tidcommon.ServiceError
	}{
		"a managed type":    {resourceType: security.ResourceTypeApplication},
		"an unmanaged type": {resourceType: security.ResourceTypeFlow, expected: &projectscope.ErrorTypeNotManaged},
		"an unmanaged type when projects are required": {
			resourceType: security.ResourceTypeFlow, projectsRequired: true,
		},
		"an unknown project": {
			resourceType: security.ResourceTypeApplication, storeErr: errProjectNotFound,
			expected: &ErrorProjectNotFound,
		},
	} {
		suite.Run(name, func() {
			suite.SetupTest()
			suite.service.projectsRequired = tc.projectsRequired
			if tc.storeErr != nil {
				suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, tc.storeErr)
			} else {
				suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
			}

			suite.Equal(tc.expected, suite.service.ValidateProjectType(context.Background(), testProjectID,
				tc.resourceType))
		})
	}
}

// An organization unit is not looked up for a type the project does not manage.
func (suite *ProjectServiceTestSuite) TestValidateProjectOU_TypeNotManaged() {
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

	svcErr := suite.service.ValidateProjectOU(context.Background(), testProjectID, "project-ou",
		security.ResourceTypeFlow)

	suite.Equal(&projectscope.ErrorTypeNotManaged, svcErr)
	suite.mockOUService.AssertNotCalled(suite.T(), "GetOrganizationUnitProjectID", mock.Anything, mock.Anything)
}

func (suite *ProjectServiceTestSuite) TestProjectNames() {
	suite.Run("names each project by its display name", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectListCount", mock.Anything).Return(1, nil)
		suite.mockStore.On("GetProjectList", mock.Anything, mock.Anything, 0).
			Return([]Project{suite.project()}, nil)

		names, svcErr := suite.service.ProjectNames(context.Background())

		suite.Nil(svcErr)
		suite.Equal(map[string]string{testProjectID: "Shop"}, names)
	})
	suite.Run("a list that cannot be read fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectListCount", mock.Anything).Return(0, errors.New("down"))

		_, svcErr := suite.service.ProjectNames(context.Background())

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
}

func (suite *ProjectServiceTestSuite) TestGetProjectList() {
	suite.Run("returns page", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectListCount", mock.Anything).Return(3, nil)
		suite.mockStore.On("GetProjectList", mock.Anything, 2, 0).Return([]Project{suite.project()}, nil)

		list, svcErr := suite.service.GetProjectList(context.Background(), 2, 0)

		suite.Nil(svcErr)
		suite.Equal(3, list.TotalResults)
		suite.Equal(1, list.StartIndex)
		suite.Equal([]Project{suite.project()}, list.Projects)
		suite.NotEmpty(list.Links)
	})
	suite.Run("invalid limit", func() {
		suite.SetupTest()
		_, svcErr := suite.service.GetProjectList(context.Background(), 0, 0)
		suite.Equal(ErrorInvalidLimit, *svcErr)
	})
	suite.Run("invalid offset", func() {
		suite.SetupTest()
		_, svcErr := suite.service.GetProjectList(context.Background(), 10, -1)
		suite.Equal(ErrorInvalidOffset, *svcErr)
	})
	suite.Run("count fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectListCount", mock.Anything).Return(0, errors.New("db"))
		_, svcErr := suite.service.GetProjectList(context.Background(), 10, 0)
		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
	suite.Run("list fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProjectListCount", mock.Anything).Return(1, nil)
		suite.mockStore.On("GetProjectList", mock.Anything, 10, 0).Return(nil, errors.New("db"))
		_, svcErr := suite.service.GetProjectList(context.Background(), 10, 0)
		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
}

func (suite *ProjectServiceTestSuite) TestUpdateProject() {
	suite.Run("updates the display name and description", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return r.ID == testProjectID && r.Handle == testHandle && r.DisplayName == "Store" &&
				r.Description == "Renamed"
		})).Return(nil)

		updated, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{Handle: "shop", DisplayName: "Store", Description: "Renamed"})

		suite.Nil(svcErr)
		suite.Equal("Store", updated.DisplayName)
		suite.Equal("Renamed", updated.Description)
		suite.Equal("shop", updated.Handle)
	})
	suite.Run("keeps the managed types the request leaves out", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return slices.Equal(r.ManagedTypes, []string{"app"})
		})).Return(nil)

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop"})

		suite.Nil(svcErr)
	})
	suite.Run("replaces the managed types", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return slices.Equal(r.ManagedTypes, []string{"app", "flow"})
		})).Return(nil)

		updated, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"flow", "app"}})

		suite.Nil(svcErr)
		suite.Equal([]string{"app", "flow"}, updated.ManagedTypes)
	})
	suite.Run("removes a type the project has no resources of", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "flow"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) { return false, nil })
		suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return slices.Equal(r.ManagedTypes, []string{"app"})
		})).Return(nil)

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Nil(svcErr)
		suite.mockEntities.AssertNotCalled(suite.T(), "GetEntityListCountByProject",
			mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	})
	suite.Run("refuses to remove a type the project still has resources of", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "flow"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.service.AddResourceCheck(security.ResourceTypeRole,
			func(context.Context, string) (bool, *tidcommon.ServiceError) { return true, nil })
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(_ context.Context, projectID string) (bool, *tidcommon.ServiceError) {
				return projectID == testProjectID, nil
			})

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Equal(ErrorManagedTypeNotEmpty.Code, svcErr.Code)
		suite.Equal(map[string]string{"type": "flow"}, svcErr.ErrorDescription.Params)
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("refuses to remove an entity type the project still has entities of", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "user"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.mockEntities.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryUser,
			testProjectID, []string(nil)).Return(1, nil)

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Equal(ErrorManagedTypeNotEmpty.Code, svcErr.Code)
		suite.Equal(map[string]string{"type": "user"}, svcErr.ErrorDescription.Params)
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("removes an entity type the project has no entities of", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "user"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.mockEntities.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryUser,
			testProjectID, []string(nil)).Return(0, nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.Anything).Return(nil)

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Nil(svcErr)
	})
	suite.Run("refuses to remove an entity type a resource check still finds entities of", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "user"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.mockEntities.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryUser,
			testProjectID, []string(nil)).Return(0, nil)
		suite.service.AddResourceCheck(security.ResourceTypeUser,
			func(_ context.Context, projectID string) (bool, *tidcommon.ServiceError) {
				return projectID == testProjectID, nil
			})

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Equal(ErrorManagedTypeNotEmpty.Code, svcErr.Code)
		suite.Equal(map[string]string{"type": "user"}, svcErr.ErrorDescription.Params)
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("counting the entities of a removed type fails", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"agent"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.mockEntities.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryAgent,
			testProjectID, []string(nil)).Return(0, errors.New("db"))

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{}})

		suite.Equal(tidcommon.InternalServerError, *svcErr)
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("a resource check of a removed type fails", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"design"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.service.AddResourceCheck(security.ResourceTypeDesign,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return false, &tidcommon.InternalServerError
			})

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{}})

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
	suite.Run("a check of a removed entity type fails after a zero count", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "user"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.mockEntities.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryUser,
			testProjectID, []string(nil)).Return(0, nil)
		unreachable := tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "GTW-5001"}
		suite.service.AddResourceTypesCheck(func(context.Context, string, []security.ResourceType) (bool,
			*tidcommon.ServiceError) {
			return false, &unreachable
		})

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Equal(unreachable, *svcErr, "the check's own error is returned")
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("a check that covers several types reads only the removed type", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "flow"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		var asked []security.ResourceType
		suite.service.AddResourceTypesCheck(func(_ context.Context, projectID string,
			resourceTypes []security.ResourceType) (bool, *tidcommon.ServiceError) {
			asked = resourceTypes
			return projectID == testProjectID, nil
		})

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

		suite.Equal(ErrorManagedTypeNotEmpty.Code, svcErr.Code)
		suite.Equal(map[string]string{"type": "flow"}, svcErr.ErrorDescription.Params)
		suite.Equal([]security.ResourceType{security.ResourceTypeFlow}, asked)
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("refuses a type a project cannot manage", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"usertype"}})

		suite.Equal(ErrorInvalidManagedTypes, *svcErr)
		suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
	})
	suite.Run("handle change refused", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{Handle: "other", DisplayName: "Shop"})

		suite.Equal(ErrorHandleChangeNotAllowed, *svcErr)
	})
	suite.Run("invalid display name", func() {
		suite.SetupTest()
		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID, ProjectRequest{})
		suite.Equal(ErrorInvalidDisplayName, *svcErr)
	})
	suite.Run("not found", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Shop"})
		suite.Equal(ErrorProjectNotFound, *svcErr)
	})
	suite.Run("store update fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.Anything).Return(errors.New("db"))
		_, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
			ProjectRequest{DisplayName: "Store"})
		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
}

func (suite *ProjectServiceTestSuite) TestDeleteProject() {
	suite.Run("deletes the project", func() {
		suite.SetupTest()
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, nil)
		suite.mockStore.On("DeleteProject", mock.Anything, testProjectID).Return(nil)

		suite.Nil(suite.service.DeleteProject(context.Background(), testProjectID))
	})
	suite.Run("refused while resources are in the project", func() {
		suite.SetupTest()
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(true, nil)

		suite.Equal(ErrorProjectNotEmpty, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("resource check fails", func() {
		suite.SetupTest()
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, errors.New("db"))

		suite.Equal(tidcommon.InternalServerError, *suite.service.DeleteProject(context.Background(), testProjectID))
	})
	suite.Run("refused while a resource check finds resources", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return false, nil
			})
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(_ context.Context, projectID string) (bool, *tidcommon.ServiceError) {
				return projectID == testProjectID, nil
			})

		suite.Equal(ErrorProjectNotEmpty, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockEntities.AssertNotCalled(suite.T(), "ProjectHasEntities", mock.Anything, mock.Anything)
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("deletes once no resource check finds resources", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return false, nil
			})
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, nil)
		suite.mockStore.On("DeleteProject", mock.Anything, testProjectID).Return(nil)

		suite.Nil(suite.service.DeleteProject(context.Background(), testProjectID))
	})
	suite.Run("a registered resource check fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return false, &tidcommon.InternalServerError
			})

		suite.Equal(tidcommon.InternalServerError, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("reports the error a resource check refuses with", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		unreachable := tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "GTW-5001"}
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return false, &unreachable
			})

		suite.Equal(unreachable, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("a project that does not exist is not checked", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				suite.Fail("the resource check ran for a project that does not exist")
				return false, &tidcommon.InternalServerError
			})

		suite.Nil(suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("reading the project before the resource checks fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("db"))
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return false, nil
			})

		suite.Equal(tidcommon.InternalServerError, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("a check that covers several types reads the types the project manages", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "ou"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		var asked []security.ResourceType
		calls := 0
		suite.service.AddResourceTypesCheck(func(_ context.Context, _ string,
			resourceTypes []security.ResourceType) (bool, *tidcommon.ServiceError) {
			calls++
			asked = resourceTypes
			return false, nil
		})
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, nil)
		suite.mockStore.On("DeleteProject", mock.Anything, testProjectID).Return(nil)

		suite.Nil(suite.service.DeleteProject(context.Background(), testProjectID))
		suite.Equal(1, calls, "the check runs once for the delete")
		suite.Equal([]security.ResourceType{security.ResourceTypeApplication, security.ResourceTypeOU}, asked)
	})
	suite.Run("refused while a check that covers several types finds resources", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.service.AddResourceTypesCheck(func(context.Context, string, []security.ResourceType) (bool,
			*tidcommon.ServiceError) {
			return true, nil
		})

		suite.Equal(ErrorProjectNotEmpty, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("a check that covers several types fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		denied := tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "GTW-1053"}
		suite.service.AddResourceTypesCheck(func(context.Context, string, []security.ResourceType) (bool,
			*tidcommon.ServiceError) {
			return false, &denied
		})

		suite.Equal(denied, *suite.service.DeleteProject(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("a project that manages no type is not read by a check that covers several types", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = nil
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.service.AddResourceTypesCheck(func(context.Context, string, []security.ResourceType) (bool,
			*tidcommon.ServiceError) {
			suite.Fail("the check ran for a project that manages no type")
			return false, nil
		})
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, nil)
		suite.mockStore.On("DeleteProject", mock.Anything, testProjectID).Return(nil)

		suite.Nil(suite.service.DeleteProject(context.Background(), testProjectID))
	})
	suite.Run("delete fails", func() {
		suite.SetupTest()
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, nil)
		suite.mockStore.On("DeleteProject", mock.Anything, testProjectID).Return(errors.New("db"))

		suite.Equal(tidcommon.InternalServerError, *suite.service.DeleteProject(context.Background(), testProjectID))
	})
}

func (suite *ProjectServiceTestSuite) TestCheckProjectDeletion() {
	suite.Run("deletable", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, nil)

		suite.Nil(suite.service.CheckProjectDeletion(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("refused while a check that covers several types finds resources", func() {
		suite.SetupTest()
		suite.service.projectsRequired = true
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		var asked []security.ResourceType
		suite.service.AddResourceTypesCheck(func(_ context.Context, _ string,
			resourceTypes []security.ResourceType) (bool, *tidcommon.ServiceError) {
			asked = resourceTypes
			return true, nil
		})

		suite.Equal(ErrorProjectNotEmpty, *suite.service.CheckProjectDeletion(context.Background(), testProjectID))
		suite.Len(asked, len(managedTypeOrder), "where projects are required, a project manages every type")
	})
	suite.Run("refused while applications or agents are in the project", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(true, nil)

		suite.Equal(ErrorProjectNotEmpty, *suite.service.CheckProjectDeletion(context.Background(), testProjectID))
		suite.mockStore.AssertNotCalled(suite.T(), "DeleteProject", mock.Anything, mock.Anything)
	})
	suite.Run("refused while a resource check finds resources", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) {
				return true, nil
			})

		suite.Equal(ErrorProjectNotEmpty, *suite.service.CheckProjectDeletion(context.Background(), testProjectID))
		suite.mockEntities.AssertNotCalled(suite.T(), "ProjectHasEntities", mock.Anything, mock.Anything)
	})
	suite.Run("refused for a project a control plane deployed", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		managed := managedresourcemock.NewStoreInterfaceMock(suite.T())
		managed.EXPECT().IsManaged(mock.Anything, testProjectID, managedresource.TypeProject).Return(true, nil)
		suite.service.managed = managed

		suite.Equal(ErrorManagedProject, *suite.service.CheckProjectDeletion(context.Background(), testProjectID))
		suite.mockEntities.AssertNotCalled(suite.T(), "ProjectHasEntities", mock.Anything, mock.Anything)
	})
	suite.Run("project not found", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)

		suite.Equal(ErrorProjectNotFound, *suite.service.CheckProjectDeletion(context.Background(), testProjectID))
	})
	suite.Run("store failure", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("db"))

		suite.Equal(tidcommon.InternalServerError,
			*suite.service.CheckProjectDeletion(context.Background(), testProjectID))
	})
	suite.Run("entity check fails", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
		suite.mockEntities.On("ProjectHasEntities", mock.Anything, testProjectID).Return(false, errors.New("db"))

		suite.Equal(tidcommon.InternalServerError,
			*suite.service.CheckProjectDeletion(context.Background(), testProjectID))
	})
}

func (suite *ProjectServiceTestSuite) TestProjectExists() {
	suite.Run("exists", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		exists, svcErr := suite.service.ProjectExists(context.Background(), testProjectID)

		suite.Nil(svcErr)
		suite.True(exists)
	})
	suite.Run("missing", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)

		exists, svcErr := suite.service.ProjectExists(context.Background(), testProjectID)

		suite.Nil(svcErr)
		suite.False(exists)
	})
	suite.Run("store failure", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("db"))

		_, svcErr := suite.service.ProjectExists(context.Background(), testProjectID)

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
}

// importProject calls ImportProject with the test project's ID and details.
func (suite *ProjectServiceTestSuite) importProject(handle string, upsert bool) (bool, *tidcommon.ServiceError) {
	return suite.service.ImportProject(context.Background(), testProjectID, handle, "Shop", testDescription, nil,
		upsert)
}

func (suite *ProjectServiceTestSuite) TestImportProject_Validation() {
	_, svcErr := suite.service.ImportProject(context.Background(), "not-a-uuid", "shop", "Shop", "", nil, true)
	suite.Equal(ErrorInvalidProjectID, *svcErr)

	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
	_, svcErr = suite.service.ImportProject(context.Background(), testProjectID, "", "Shop", "", nil, true)
	suite.Equal(ErrorInvalidHandle, *svcErr)

	_, svcErr = suite.service.ImportProject(context.Background(), testProjectID, "shop", " ", "", nil, true)
	suite.Equal(ErrorInvalidDisplayName, *svcErr)
}

func (suite *ProjectServiceTestSuite) TestImportProject_CreatesProject() {
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
	suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
	suite.mockStore.On("CreateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
		return r.ID == testProjectID && r.Handle == testHandle && r.DisplayName == testDisplayName &&
			r.Description == testDescription
	})).Return(nil)

	created, svcErr := suite.importProject("shop", true)

	suite.Nil(svcErr)
	suite.True(created)
}

// An imported project brings the types it manages, such as the default project a hosting platform imports
// when it sets up a deployment. An unknown type is refused, and an upsert that names none keeps the old ones.
func (suite *ProjectServiceTestSuite) TestImportProject_ManagedTypes() {
	suite.Run("a new project gets the declared types", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
		suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").Return(Project{}, errProjectNotFound)
		suite.mockStore.On("CreateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return slices.Equal(r.ManagedTypes, []string{"app", "flow"})
		})).Return(nil)

		created, svcErr := suite.service.ImportProject(context.Background(), testProjectID, "shop", "Shop", "",
			[]string{"flow", "app"}, true)

		suite.Nil(svcErr)
		suite.True(created)
	})
	suite.Run("an unknown type is refused", func() {
		suite.SetupTest()

		_, svcErr := suite.service.ImportProject(context.Background(), testProjectID, "shop", "Shop", "",
			[]string{"gateway"}, true)

		suite.Equal(ErrorInvalidManagedTypes, *svcErr)
	})
	suite.Run("an upsert without types keeps the project's own", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).
			Return(Project{ID: testProjectID, Handle: "shop", DisplayName: "Old", ManagedTypes: []string{"role"}}, nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return slices.Equal(r.ManagedTypes, []string{"role"})
		})).Return(nil)

		_, svcErr := suite.importProject("shop", true)

		suite.Nil(svcErr)
	})
}

func (suite *ProjectServiceTestSuite) TestImportProject_ExistingProject() {
	suite.Run("without upsert the ID conflicts", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		created, svcErr := suite.importProject("shop", false)

		suite.False(created)
		suite.Equal(ErrorProjectIDConflict, *svcErr)
	})
	suite.Run("a different handle is refused", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		_, svcErr := suite.importProject("other", true)

		suite.Equal(ErrorHandleChangeNotAllowed, *svcErr)
	})
	suite.Run("upsert updates the display name and description", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).
			Return(Project{ID: testProjectID, Handle: "shop", DisplayName: "Old"}, nil)
		suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(r Project) bool {
			return r.DisplayName == testDisplayName && r.Description == testDescription
		})).Return(nil)

		created, svcErr := suite.importProject("shop", true)

		suite.Nil(svcErr)
		suite.False(created)
	})
}

func (suite *ProjectServiceTestSuite) TestImportProject_Failures() {
	suite.Run("project lookup failure", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("db"))

		_, svcErr := suite.importProject("shop", true)

		suite.Equal(tidcommon.InternalServerError, *svcErr)
	})
	suite.Run("handle used by another project", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
		suite.mockStore.On("GetProjectByHandle", mock.Anything, "shop").
			Return(Project{ID: "019a0000-0000-7000-8000-0000000000ff", Handle: "shop"}, nil)

		created, svcErr := suite.importProject("shop", true)

		suite.True(created)
		suite.Equal(ErrorHandleConflict, *svcErr)
	})
}

// A preview of an import checks the project as the import would and reports the types it would manage, without
// storing anything.
func (suite *ProjectServiceTestSuite) TestPreviewImportProject() {
	preview := func(managedTypes []string, upsert bool) ([]string, bool, *tidcommon.ServiceError) {
		return suite.service.PreviewImportProject(context.Background(), testProjectID, "shop", "Shop", "",
			managedTypes, upsert)
	}
	suite.Run("a new project manages the declared types", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)

		types, created, svcErr := preview([]string{"flow", "app"}, true)

		suite.Nil(svcErr)
		suite.True(created)
		suite.Equal([]string{"app", "flow"}, types)
	})
	suite.Run("a new project that declares none manages none, or every type where projects are required", func() {
		for required, want := range map[bool][]string{false: {}, true: allManagedTypes()} {
			suite.SetupTest()
			suite.service.projectsRequired = required
			suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)

			types, _, svcErr := preview(nil, true)

			suite.Nil(svcErr)
			suite.Equal(want, types)
		}
	})
	suite.Run("an update that declares none keeps the stored types", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"flow"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)

		types, created, svcErr := preview(nil, true)

		suite.Nil(svcErr)
		suite.False(created)
		suite.Equal([]string{"flow"}, types)
	})
	suite.Run("refuses an unknown type", func() {
		suite.SetupTest()

		_, _, svcErr := preview([]string{"nope"}, true)

		suite.Equal(&ErrorInvalidManagedTypes, svcErr)
	})
	suite.Run("refuses an existing project without upsert", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)

		_, _, svcErr := preview([]string{"app"}, false)

		suite.Equal(&ErrorProjectIDConflict, svcErr)
	})
	suite.Run("refuses a changed handle", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.Handle = "other"
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)

		_, _, svcErr := preview([]string{"app"}, true)

		suite.Equal(&ErrorHandleChangeNotAllowed, svcErr)
	})
	suite.Run("refuses to remove a type the project still has resources of", func() {
		suite.SetupTest()
		existing := suite.project()
		existing.ManagedTypes = []string{"app", "flow"}
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(existing, nil)
		suite.service.AddResourceCheck(security.ResourceTypeFlow,
			func(context.Context, string) (bool, *tidcommon.ServiceError) { return true, nil })

		_, _, svcErr := preview([]string{"app"}, true)

		suite.Equal(ErrorManagedTypeNotEmpty.Code, svcErr.Code)
	})
	suite.Run("refuses an invalid ID, display name or handle", func() {
		suite.SetupTest()
		_, _, svcErr := suite.service.PreviewImportProject(context.Background(), "not-a-uuid", "shop", "Shop", "",
			nil, true)
		suite.Equal(&ErrorInvalidProjectID, svcErr)

		_, _, svcErr = suite.service.PreviewImportProject(context.Background(), testProjectID, "shop", "", "",
			nil, true)
		suite.Equal(&ErrorInvalidDisplayName, svcErr)

		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errProjectNotFound)
		_, _, svcErr = suite.service.PreviewImportProject(context.Background(), testProjectID, "Not A Handle!",
			"Shop", "", nil, true)
		suite.Equal(&ErrorInvalidHandle, svcErr)
	})
	suite.Run("fails on a store error", func() {
		suite.SetupTest()
		suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(Project{}, errors.New("down"))

		_, _, svcErr := preview(nil, true)

		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
	suite.mockStore.AssertNotCalled(suite.T(), "CreateProject", mock.Anything, mock.Anything)
	suite.mockStore.AssertNotCalled(suite.T(), "UpdateProject", mock.Anything, mock.Anything)
}

// Where projects are required, an update stores the types it is given, though the project reports every type,
// so the project keeps them if projects become optional.
func (suite *ProjectServiceTestSuite) TestUpdateProject_StoresTheRequestedTypesWhenProjectsRequired() {
	suite.service.projectsRequired = true
	suite.mockStore.On("GetProject", mock.Anything, testProjectID).Return(suite.project(), nil)
	suite.mockEntities.On("GetEntityListCountByProject", mock.Anything, mock.Anything, testProjectID,
		[]string(nil)).Return(0, nil)
	suite.mockStore.On("UpdateProject", mock.Anything, mock.MatchedBy(func(p Project) bool {
		return slices.Equal(p.ManagedTypes, []string{"app"})
	})).Return(nil)

	updated, svcErr := suite.service.UpdateProject(context.Background(), testProjectID,
		ProjectRequest{DisplayName: "Shop", ManagedTypes: []string{"app"}})

	suite.Nil(svcErr)
	suite.Equal(allManagedTypes(), updated.ManagedTypes)
}
