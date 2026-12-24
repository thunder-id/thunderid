// Copyright 2025-2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package application

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"

	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/application/model"
	"github.com/thunder-id/thunderid/internal/cert"
	"github.com/thunder-id/thunderid/internal/cimd"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	oauthconfig "github.com/thunder-id/thunderid/internal/oauth/config"
	"github.com/thunder-id/thunderid/internal/oauth/oauth2/tokenservice"
	"github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/project"
	"github.com/thunder-id/thunderid/internal/serverconfig"
	"github.com/thunder-id/thunderid/internal/sharing"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/cors"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/crypto/cryptomock"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/i18n/mgtmock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/serverconfigmock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const testServiceAppID = "app123"
const testClientID = "test-client-id"
const (
	testOUID      = "default-ou"
	testProjectID = "project-1"
	testSystemOU  = "system-ou"
)

const testConflictingAppID = "app456"

type ServiceTestSuite struct {
	suite.Suite
}

func TestServiceTestSuite(t *testing.T) {
	suite.Run(t, new(ServiceTestSuite))
}

func (suite *ServiceTestSuite) TestBuildBasicApplicationResponse() {
	cfg := inboundmodel.InboundClient{
		ID:                        "app-123",
		AuthFlowID:                "auth_flow_1",
		RegistrationFlowID:        "reg_flow_1",
		IsRegistrationFlowEnabled: true,
	}
	sysAttrs, _ := json.Marshal(map[string]interface{}{
		"name":        "Test App",
		"description": "Test Description",
		"clientId":    "client-123",
	})
	entity := &providers.Entity{SystemAttributes: sysAttrs}

	result := buildBasicApplicationResponse(cfg, entity)

	assert.Equal(suite.T(), "app-123", result.ID)
	assert.Equal(suite.T(), "Test App", result.Name)
	assert.Equal(suite.T(), "Test Description", result.Description)
	assert.Equal(suite.T(), "auth_flow_1", result.AuthFlowID)
	assert.Equal(suite.T(), "reg_flow_1", result.RegistrationFlowID)
	assert.True(suite.T(), result.IsRegistrationFlowEnabled)
	assert.Equal(suite.T(), "client-123", result.ClientID)
}

func (suite *ServiceTestSuite) TestBuildBasicApplicationResponse_WithTemplate() {
	cfg := inboundmodel.InboundClient{
		ID:                        "app-123",
		AuthFlowID:                "auth_flow_1",
		RegistrationFlowID:        "reg_flow_1",
		IsRegistrationFlowEnabled: true,
		ThemeID:                   "theme-123",
		LayoutID:                  "layout-456",
		Properties: map[string]interface{}{
			"template": "spa",
			"logo_url": "https://example.com/logo.png",
		},
	}
	sysAttrs, _ := json.Marshal(map[string]interface{}{
		"name":     "Test App",
		"clientId": "client-123",
	})
	entity := &providers.Entity{SystemAttributes: sysAttrs}

	result := buildBasicApplicationResponse(cfg, entity)

	assert.Equal(suite.T(), "app-123", result.ID)
	assert.Equal(suite.T(), "Test App", result.Name)
	assert.Equal(suite.T(), "theme-123", result.ThemeID)
	assert.Equal(suite.T(), "layout-456", result.LayoutID)
	assert.Equal(suite.T(), "spa", result.Template)
	assert.Equal(suite.T(), "client-123", result.ClientID)
	assert.Equal(suite.T(), "https://example.com/logo.png", result.LogoURL)
}

func (suite *ServiceTestSuite) TestBuildBasicApplicationResponse_WithEmptyTemplate() {
	cfg := inboundmodel.InboundClient{
		ID:                        "app-123",
		AuthFlowID:                "auth_flow_1",
		RegistrationFlowID:        "reg_flow_1",
		IsRegistrationFlowEnabled: true,
	}
	sysAttrs, _ := json.Marshal(map[string]interface{}{
		"name":     "Test App",
		"clientId": "client-123",
	})
	entity := &providers.Entity{SystemAttributes: sysAttrs}

	result := buildBasicApplicationResponse(cfg, entity)

	assert.Equal(suite.T(), "app-123", result.ID)
	assert.Equal(suite.T(), "", result.Template)
}

// setupTestService wires a service with permissive entity-provider / OU mocks and a
// no-op transactioner. Returns the service plus the inbound-client mock
// that tests typically need to extend.
func (suite *ServiceTestSuite) setupTestService() (
	*applicationService,
	*inboundclientmock.InboundClientServiceInterfaceMock,
) {
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
<<<<<<< HEAD
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	epNotFound := entity.ErrEntityNotFound
	var noEPErr error
	mockEntityService.On("IdentifyEntity", mock.Anything, mock.Anything).Maybe().Return((*string)(nil), epNotFound)
	mockEntityService.On("GetEntity", mock.Anything, mock.Anything).
		Maybe().Return((*providers.Entity)(nil), epNotFound)
	mockEntityService.On("GetEntityProfile", mock.Anything, mock.Anything).
		Maybe().Return((*providers.Entity)(nil), epNotFound)
	mockEntityService.On("IsEntityDeclarative", mock.Anything, mock.Anything).Maybe().Return(false, noEPErr)
	mockEntityService.On("GetEntitiesByIDs", mock.Anything, mock.Anything).
		Maybe().Return([]providers.Entity{}, noEPErr)
	mockEntityService.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(&providers.Entity{}, noEPErr)
	mockEntityService.On("DeleteEntity", mock.Anything, mock.Anything).Maybe().Return(noEPErr)
	mockEntityService.On("UpdateSystemAttributes", mock.Anything, mock.Anything, mock.Anything).Maybe().Return(noEPErr)
	mockEntityService.On("UpdateOwnership", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(noEPErr)
	mockEntityService.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(noEPErr)
	// No client secret so far: an update that supplies one sets it rather than rotating it. A test
	// about rotation resets this and says what is stored.
	mockEntityService.On("GetCredentialsByType", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return([]entity.StoredCredential{}, noEPErr)
	mockStore.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)
=======
	mockEntityProvider := entityprovidermock.NewEntityProviderInterfaceMock(suite.T())
	epNotFound := entityprovider.NewEntityProviderError(
		entityprovider.ErrorCodeEntityNotFound, "not found", "")
	var noEPErr *entityprovider.EntityProviderError
	mockEntityProvider.On("IdentifyEntity", mock.Anything, mock.Anything).Maybe().Return((*string)(nil), epNotFound)
	mockEntityProvider.On("GetEntity", mock.Anything, mock.Anything).Maybe().
		Return((*providers.Entity)(nil), epNotFound)
	mockEntityProvider.On("GetEntitiesByIDs", mock.Anything, mock.Anything).Maybe().
		Return([]providers.Entity{}, noEPErr)
	mockEntityProvider.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(&providers.Entity{}, noEPErr)
	mockEntityProvider.On("DeleteEntity", mock.Anything, mock.Anything).Maybe().Return(noEPErr)
	mockEntityProvider.On("UpdateSystemAttributes", mock.Anything, mock.Anything, mock.Anything).Maybe().Return(noEPErr)
	mockEntityProvider.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).Maybe().
		Return(noEPErr)
	mockStore.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Maybe().Return(nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	mockStore.On("ResolveInboundAuthProfileHandles", mock.Anything, mock.Anything).Maybe().Return(nil)
	mockOUService := oumock.NewOrganizationUnitServiceInterfaceMock(suite.T())
	mockOUService.On("IsOrganizationUnitExists", mock.Anything, mock.Anything).Maybe().Return(true, nil)
	mockOUService.On("GetSystemOUID", mock.Anything).Maybe().Return(testSystemOU, nil)
	// Production always wires a sharing service, so the default service carries one too. It
	// answers permissively: a test that cares about sharing installs its own through
	// sharingServiceOnly.
	mockSharing := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	mockSharing.EXPECT().DeletePoliciesForResource(mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockSharing.EXPECT().ReplacePoliciesForResource(mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything).Maybe().Return(sharing.PolicyReplay{}, nil)
	mockSharing.EXPECT().ListPolicies(mock.Anything, mock.Anything, mock.Anything).Maybe().Return(nil, nil)
	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadAccess(mock.Anything, mock.Anything).RunAndReturn(activeReads).Maybe()
	governance.EXPECT().ReadEntityAccess(mock.Anything, mock.Anything).
		Return(identitygovernance.AccessRead{
			Status: providers.AccessStatusReport{Value: providers.AccessStatusActive},
		}).Maybe()
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		entityService:        mockEntityService,
		ouService:            mockOUService,
		dependencyRegistry:   noopDepRegistry{},
		sharingService:       mockSharing,
		authzService:         allowAllAuthz(suite.T()),
		governance:           governance,
		bus:                  discardingBus{},
	}
	return service, mockStore
}

// allowAllAuthz returns an authorization mock that allows every action and every list, so tests not
// about authorization reach the logic they cover.
func allowAllAuthz(t interface {
	mock.TestingT
	Cleanup(func())
}) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	m := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	m.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	m.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
		Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).Maybe()
	m.On("CanControlEntity", mock.Anything, mock.Anything).Return(nil).Maybe()
	return m
}

// activeReads answers a governance read with ACTIVE for every entity.
func activeReads(_ context.Context, entities []providers.Entity) []identitygovernance.AccessRead {
	reads := make([]identitygovernance.AccessRead, len(entities))
	for i := range reads {
		reads[i].Status.Value = providers.AccessStatusActive
	}
	return reads
}

// withMutableRuntime initializes a server runtime without declarative resources for the test.
func (suite *ServiceTestSuite) withMutableRuntime() {
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
	})
	require.NoError(suite.T(), err)
	suite.T().Cleanup(config.ResetServerRuntime)
}

// noopDepRegistry is a no-op resourcedependency.Registry for tests that don't exercise cascade.
type noopDepRegistry struct{ cascadeErr error }

func (noopDepRegistry) RegisterProvider(resourcedependency.Provider) {}

func (noopDepRegistry) GetDependencies(
	context.Context, string, string) (*resourcedependency.DependenciesResponse, error) {
	none := 0
	return &resourcedependency.DependenciesResponse{TotalResults: &none}, nil
}

func (r noopDepRegistry) CascadeDelete(context.Context, string, string) (int, error) {
	return 0, r.cascadeErr
}

func (r noopDepRegistry) SuspensionDependents(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (noopDepRegistry) ValidateReferenceUpdate(
	context.Context, string, string) *tidcommon.ServiceError {
	return nil
}

func (noopDepRegistry) HasDependenciesInOU(context.Context, string, string, string) (bool, error) {
	return false, nil
}

// recordingDepRegistry is a resourcedependency.Registry that records CascadeDelete invocations so
// tests can assert dependents were removed. cascadeCalls is incremented on each CascadeDelete.
type recordingDepRegistry struct{ cascadeCalls *int }

func (recordingDepRegistry) RegisterProvider(resourcedependency.Provider) {}

func (recordingDepRegistry) GetDependencies(
	context.Context, string, string) (*resourcedependency.DependenciesResponse, error) {
	none := 0
	return &resourcedependency.DependenciesResponse{TotalResults: &none}, nil
}

func (r recordingDepRegistry) CascadeDelete(context.Context, string, string) (int, error) {
	*r.cascadeCalls++
	return 1, nil
}

func (r recordingDepRegistry) SuspensionDependents(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (recordingDepRegistry) ValidateReferenceUpdate(
	context.Context, string, string) *tidcommon.ServiceError {
	return nil
}

func (recordingDepRegistry) HasDependenciesInOU(context.Context, string, string, string) (bool, error) {
	return false, nil
}

// resetIdentifyEntity removes broad IdentifyEntity expectations from the entity provider mock
// so a test can register a specific expectation without conflict.
func resetIdentifyEntity(service *applicationService) *entitymock.EntityServiceInterfaceMock {
	return resetEntityServiceMethod(service, "IdentifyEntity")
}

// resetEntityServiceMethod removes any broad expectation for the named method on the
// entity service mock attached to the service.
func resetEntityServiceMethod(
	service *applicationService, method string,
) *entitymock.EntityServiceInterfaceMock {
	ep := service.entityService.(*entitymock.EntityServiceInterfaceMock)
	var kept []*mock.Call
	for _, c := range ep.ExpectedCalls {
		if c.Method != method {
			kept = append(kept, c)
		}
	}
	ep.ExpectedCalls = kept
	return ep
}

// mockLoadFullApplication sets up the inbound-client + entity-provider mocks so that
// applicationService.getApplication(ctx, dto.ID) returns a result equivalent to the given
// ApplicationProcessedDTO. Builds the InboundClient (with Properties), OAuthProfile, and
// entity system attributes via the same helpers production code uses.
func mockLoadFullApplication(
	mockStore *inboundclientmock.InboundClientServiceInterfaceMock,
	service *applicationService,
	dto *model.ApplicationProcessedDTO,
) {
	inboundClient := toInboundClient(dto)
	mockStore.On("GetInboundClientByEntityID", mock.Anything, dto.ID).Return(&inboundClient, nil)

	var oauthProfile *providers.OAuthProfile
	if oauthProcessed := getOAuthInboundAuthConfigProcessedDTO(dto.InboundAuthConfig); oauthProcessed != nil {
		oauthProfile = buildOAuthProfileFromProcessed(*oauthProcessed)
	}
	if oauthProfile != nil {
		mockStore.On("GetOAuthProfileByEntityID", mock.Anything, dto.ID).Return(oauthProfile, nil)
	} else {
		mockStore.On("GetOAuthProfileByEntityID", mock.Anything, dto.ID).
			Return((*providers.OAuthProfile)(nil), inboundclient.ErrInboundClientNotFound)
	}

	sysAttrs := map[string]interface{}{}
	if dto.Name != "" {
		sysAttrs["name"] = dto.Name
	}
	if dto.Description != "" {
		sysAttrs["description"] = dto.Description
	}
	if oauthProcessed := getOAuthInboundAuthConfigProcessedDTO(dto.InboundAuthConfig); oauthProcessed != nil &&
		oauthProcessed.OAuthConfig != nil && oauthProcessed.OAuthConfig.ClientID != "" {
		sysAttrs["clientId"] = oauthProcessed.OAuthConfig.ClientID
	}
	sysAttrsJSON, _ := json.Marshal(sysAttrs)
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntity")
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntity", mock.Anything, dto.ID).Return(
		&providers.Entity{
			ID:               dto.ID,
			Category:         providers.EntityCategoryApp,
			OUID:             dto.OUID,
			ProjectID:        dto.ProjectID,
			SystemAttributes: sysAttrsJSON,
		},
		nil,
	)
}

func (suite *ServiceTestSuite) TestGetOAuthApplication_EmptyClientID() {
	service, _ := suite.setupTestService()

	result, svcErr := service.GetOAuthApplication(context.Background(), "")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetOAuthApplication_NotFound() {
	service, mockStore := suite.setupTestService()

	mockStore.EXPECT().GetOAuthClientByClientID(mock.Anything, "client123").Return(nil, nil)

	result, svcErr := service.GetOAuthApplication(context.Background(), "client123")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetOAuthApplication_StoreError() {
	service, mockStore := suite.setupTestService()

	mockStore.EXPECT().GetOAuthClientByClientID(mock.Anything, "client123").
		Return(nil, errors.New("store error"))

	result, svcErr := service.GetOAuthApplication(context.Background(), "client123")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetOAuthApplication_Success() {
	service, mockStore := suite.setupTestService()

	mockStore.EXPECT().GetOAuthClientByClientID(mock.Anything, "client123").
		Return(&providers.OAuthClient{ClientID: "client123", ID: "app123"}, nil)
<<<<<<< HEAD
	resetEntityServiceMethod(service, "GetEntityProfile")
	service.entityService.(*entitymock.EntityServiceInterfaceMock).
		On("GetEntityProfile", mock.Anything, "app123").Return(
=======
	resetEntityProviderMethod(service, "GetEntity")
	service.entityProvider.(*entityprovidermock.EntityProviderInterfaceMock).
		On("GetEntity", mock.Anything, "app123").Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		&providers.Entity{ID: "app123", Category: providers.EntityCategoryApp},
		nil)

	result, svcErr := service.GetOAuthApplication(context.Background(), "client123")

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "client123", result.ClientID)
}

// TestGetOAuthApplication_AgentEntity verifies GetOAuthApplication rejects an OAuth client
// whose owning entity is an agent (the OAuth client_id namespace is shared with agents).
func (suite *ServiceTestSuite) TestGetOAuthApplication_AgentEntity() {
	service, mockStore := suite.setupTestService()

	mockStore.EXPECT().GetOAuthClientByClientID(mock.Anything, "agent-client").
		Return(&providers.OAuthClient{ClientID: "agent-client", ID: "agent-id"}, nil)
<<<<<<< HEAD
	resetEntityServiceMethod(service, "GetEntityProfile")
	service.entityService.(*entitymock.EntityServiceInterfaceMock).
		On("GetEntityProfile", mock.Anything, "agent-id").Return(
=======
	resetEntityProviderMethod(service, "GetEntity")
	service.entityProvider.(*entityprovidermock.EntityProviderInterfaceMock).
		On("GetEntity", mock.Anything, "agent-id").Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		&providers.Entity{ID: "agent-id", Category: providers.EntityCategoryAgent},
		nil)

	result, svcErr := service.GetOAuthApplication(context.Background(), "agent-client")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorApplicationNotFound.Code, svcErr.Code)
}

// TestGetOAuthApplication_EntityNotFound covers the path where the OAuth client exists but the
// owning entity has been deleted; GetOAuthApplication must surface ErrorApplicationNotFound.
func (suite *ServiceTestSuite) TestGetOAuthApplication_EntityNotFound() {
	service, mockStore := suite.setupTestService()

	mockStore.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-x").
		Return(&providers.OAuthClient{ClientID: "client-x", ID: "missing-app"}, nil)

	result, svcErr := service.GetOAuthApplication(context.Background(), "client-x")

	assert.Nil(suite.T(), result)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorApplicationNotFound.Code, svcErr.Code)
}

// TestGetOAuthApplication_EntityLoadError covers the non-NotFound entity-provider error branch.
func (suite *ServiceTestSuite) TestGetOAuthApplication_EntityLoadError() {
	service, mockStore := suite.setupTestService()

	mockStore.EXPECT().GetOAuthClientByClientID(mock.Anything, "client-y").
		Return(&providers.OAuthClient{ClientID: "client-y", ID: "app-y"}, nil)
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntityProfile")
	ep.On("GetEntityProfile", mock.Anything, "app-y").Return(
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
	ep.On("GetEntity", mock.Anything, "app-y").Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		(*providers.Entity)(nil),
		errors.New("boom"))

	result, svcErr := service.GetOAuthApplication(context.Background(), "client-y")

	assert.Nil(suite.T(), result)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestGetApplication_EmptyAppID() {
	service, _ := suite.setupTestService()

	result, svcErr := service.GetApplication(context.Background(), "")

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetApplication_NotFound() {
	service, mockStore := suite.setupTestService()

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(nil, model.ApplicationNotFoundError)

	result, svcErr := service.GetApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetApplication_StoreError() {
	service, mockStore := suite.setupTestService()

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).Return(nil, errors.New("store error"))

	result, svcErr := service.GetApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetApplication_Success() {
	service, mockStore := suite.setupTestService()

	app := &model.ApplicationProcessedDTO{
		ID:       testServiceAppID,
		Name:     "Test App",
		Metadata: map[string]interface{}{"service_key": "service_val"},
	}

	mockLoadFullApplication(mockStore, service, app)

	result, svcErr := service.GetApplication(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), testServiceAppID, result.ID)
	assert.Equal(suite.T(), map[string]interface{}{"service_key": "service_val"}, result.Metadata)
}

// TestGetApplication_AgentEntity verifies getApplication rejects an entity that exists but is
// in the agent category — the application API must not leak agent records.
func (suite *ServiceTestSuite) TestGetApplication_AgentEntity() {
	service, mockStore := suite.setupTestService()

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(&inboundmodel.InboundClient{ID: testServiceAppID}, nil)
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntity")
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntity", mock.Anything, testServiceAppID).Return(
		&providers.Entity{ID: testServiceAppID, Category: providers.EntityCategoryAgent},
		nil)

	result, svcErr := service.GetApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), result)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorApplicationNotFound.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestGetApplication_WithInboundAuthConfig_Success() {
	service, mockStore := suite.setupTestService()

	app := &model.ApplicationProcessedDTO{
		ID:          testServiceAppID,
		Name:        "OAuth Test App",
		Description: "App with OAuth config",
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                "client-id-123",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
					PKCERequired:            true,
					PublicClient:            false,
					Scopes:                  []string{"openid", "profile"},
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, app)
	mockStore.EXPECT().GetCertificate(mock.Anything,
		cert.CertificateReferenceTypeOAuthApp, "client-id-123").Return(nil, nil)

	result, svcErr := service.GetApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr)
	require.NotNil(suite.T(), result)
	assert.Equal(suite.T(), testServiceAppID, result.ID)
	assert.Equal(suite.T(), "OAuth Test App", result.Name)

	require.Len(suite.T(), result.InboundAuthConfig, 1)
	inboundAuth := result.InboundAuthConfig[0]
	assert.Equal(suite.T(), providers.OAuthInboundAuthType, inboundAuth.Type)
	require.NotNil(suite.T(), inboundAuth.OAuthConfig)
	assert.Equal(suite.T(), "client-id-123", inboundAuth.OAuthConfig.ClientID)
	assert.Equal(suite.T(), []string{"https://example.com/callback"}, inboundAuth.OAuthConfig.RedirectURIs)
	assert.Equal(suite.T(), []providers.GrantType{providers.GrantTypeAuthorizationCode},
		inboundAuth.OAuthConfig.GrantTypes)
	assert.Equal(suite.T(), []providers.ResponseType{providers.ResponseTypeCode},
		inboundAuth.OAuthConfig.ResponseTypes)
	assert.Equal(suite.T(), providers.TokenEndpointAuthMethodClientSecretBasic,
		inboundAuth.OAuthConfig.TokenEndpointAuthMethod)
	assert.True(suite.T(), inboundAuth.OAuthConfig.PKCERequired)
	assert.False(suite.T(), inboundAuth.OAuthConfig.PublicClient)
	assert.Equal(suite.T(), []string{"openid", "profile"}, inboundAuth.OAuthConfig.Scopes)
	assert.Nil(suite.T(), inboundAuth.OAuthConfig.Certificate)
}

func (suite *ServiceTestSuite) TestGetApplicationList_Success() {
	service, mockStore := suite.setupTestService()

	sysAttrs1, _ := json.Marshal(map[string]interface{}{"name": "App 1"})
	sysAttrs2, _ := json.Marshal(map[string]interface{}{"name": "App 2"})
	entities := []providers.Entity{
		{ID: "app1", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs1},
		{ID: "app2", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs2},
	}
	cfg1 := inboundmodel.InboundClient{ID: "app1"}
	cfg2 := inboundmodel.InboundClient{ID: "app2"}

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntityList")
	ep.On("GetEntityList", mock.Anything, providers.EntityCategoryApp,
		mock.AnythingOfType("int"), mock.AnythingOfType("int"), mock.Anything).
		Return(entities, nil)
	resetEntityServiceMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(2, nil)
=======
	ep := resetEntityProviderMethod(service, "GetEntityList")
	ep.On("GetEntityList", mock.Anything, providers.EntityCategoryApp,
		mock.AnythingOfType("int"), mock.AnythingOfType("int"), mock.Anything).
		Return(entities, (*entityprovider.EntityProviderError)(nil))
	resetEntityProviderMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(2, (*entityprovider.EntityProviderError)(nil))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	mockStore.On("GetInboundClientList", mock.Anything).
		Return([]inboundmodel.InboundClient{cfg1, cfg2}, nil)

	result, svcErr := service.GetApplicationList(context.Background(), nil)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), 2, result.TotalResults)
	assert.Equal(suite.T(), 2, result.Count)
	assert.Len(suite.T(), result.Applications, 2)
	for _, app := range result.Applications {
		assert.Equal(suite.T(), new(true), app.IsOwnedByOU, app.ID)
	}
}

func (suite *ServiceTestSuite) TestGetApplicationList_InOrganizationUnit() {
	service, mockStore := suite.setupTestService()

	resetEntityServiceMethod(service, "GetEntityPageInOU").
		On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryApp, "ou-1", entity.OUEntityScopeAll,
			serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
		Return(&entity.OUEntityPage{
			Owned:        []providers.Entity{{ID: "owned-app", Category: providers.EntityCategoryApp}},
			Shared:       []providers.Entity{{ID: "shared-app", Category: providers.EntityCategoryApp}},
			TotalResults: 2,
		}, nil)
	mockStore.On("GetInboundClientList", mock.Anything).Return([]inboundmodel.InboundClient{
		{ID: "owned-app"}, {ID: "shared-app"}, {ID: "other-app"},
	}, nil)

	result, svcErr := service.GetApplicationList(context.Background(),
		map[string]interface{}{"ouId": "ou-1"})

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 2, result.TotalResults)
	assert.Equal(suite.T(), 2, result.Count)
	suite.Require().Len(result.Applications, 2)
	assert.Equal(suite.T(), "owned-app", result.Applications[0].ID)
	assert.Equal(suite.T(), new(true), result.Applications[0].IsOwnedByOU)
	assert.False(suite.T(), result.Applications[0].IsReadOnly)
	assert.Equal(suite.T(), "shared-app", result.Applications[1].ID)
	assert.Equal(suite.T(), new(false), result.Applications[1].IsOwnedByOU)
	assert.True(suite.T(), result.Applications[1].IsReadOnly)
}

func (suite *ServiceTestSuite) TestGetApplicationList_InOrganizationUnitWithNoApplications() {
	service, _ := suite.setupTestService()

	resetEntityServiceMethod(service, "GetEntityPageInOU").
		On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryApp, "ou-1", entity.OUEntityScopeAll,
			mock.Anything, 0, mock.Anything).
		Return(&entity.OUEntityPage{}, nil)

	result, svcErr := service.GetApplicationList(context.Background(),
		map[string]interface{}{"ouId": "ou-1"})

	suite.Require().Nil(svcErr)
	assert.Zero(suite.T(), result.TotalResults)
	assert.Empty(suite.T(), result.Applications)
}

func (suite *ServiceTestSuite) TestGetApplicationList_InOrganizationUnitError() {
	service, _ := suite.setupTestService()

	resetEntityServiceMethod(service, "GetEntityPageInOU").
		On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryApp, "ou-1", entity.OUEntityScopeAll,
			mock.Anything, 0, mock.Anything).
		Return(nil, errors.New("db error"))

	result, svcErr := service.GetApplicationList(context.Background(),
		map[string]interface{}{"ouId": "ou-1"})

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestGetApplicationList_InvalidFilter() {
	service, _ := suite.setupTestService()

	for name, filters := range map[string]map[string]interface{}{
		"a number":           {"ouId": int64(5)},
		"an empty ID":        {"ouId": ""},
		"another attribute":  {"name": "App 1"},
		"a second attribute": {"ouId": "ou-1", "name": "App 1"},
	} {
		suite.Run(name, func() {
			result, svcErr := service.GetApplicationList(context.Background(), filters)

			assert.Nil(suite.T(), result)
			assert.Equal(suite.T(), &ErrorInvalidFilter, svcErr)
		})
	}
}

func (suite *ServiceTestSuite) TestGetApplicationListByProject() {
	for name, tc := range map[string]struct {
		filters map[string]interface{}
		ouIDs   []string
	}{
		"the whole project": {},
		"an organization unit filter": {
			filters: map[string]interface{}{"ouId": "child-ou"}, ouIDs: []string{"child-ou"},
		},
	} {
		suite.Run(name, func() {
			service, mockStore := suite.setupTestService()
			resetEntityServiceMethod(service, "GetEntityListCountByProject").
				On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryApp, testProjectID, tc.ouIDs).
				Return(1, nil)
			resetEntityServiceMethod(service, "GetEntityListByProject").
				On("GetEntityListByProject", mock.Anything, providers.EntityCategoryApp, testProjectID, tc.ouIDs,
					serverconst.MaxCompositeStoreRecords, 0).
				Return([]providers.Entity{{ID: "project-app", Category: providers.EntityCategoryApp,
					ProjectID: testProjectID}}, nil)
			mockStore.On("GetInboundClientList", mock.Anything).Return([]inboundmodel.InboundClient{
				{ID: "project-app"},
			}, nil)

			result, svcErr := service.GetApplicationListByProject(context.Background(), testProjectID, tc.filters)

			suite.Require().Nil(svcErr)
			assert.Equal(suite.T(), 1, result.TotalResults)
			suite.Require().Len(result.Applications, 1)
			assert.Equal(suite.T(), "project-app", result.Applications[0].ID)
			assert.Equal(suite.T(), testProjectID, result.Applications[0].ProjectID)
			assert.Equal(suite.T(), new(true), result.Applications[0].IsOwnedByOU)
		})
	}
}

func (suite *ServiceTestSuite) TestGetApplicationListByProject_EmptyProjectID() {
	service, _ := suite.setupTestService()

	result, svcErr := service.GetApplicationListByProject(context.Background(), "", nil)

	suite.Require().Nil(svcErr)
	assert.Zero(suite.T(), result.TotalResults)
	assert.Empty(suite.T(), result.Applications)
}

func (suite *ServiceTestSuite) TestGetApplicationListByProject_StoreErrors() {
	suite.Run("count fails", func() {
		service, _ := suite.setupTestService()
		resetEntityServiceMethod(service, "GetEntityListCountByProject").
			On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryApp, testProjectID,
				[]string(nil)).
			Return(0, errors.New("db"))

		result, svcErr := service.GetApplicationListByProject(context.Background(), testProjectID, nil)

		assert.Nil(suite.T(), result)
		assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
	})
	suite.Run("list fails", func() {
		service, _ := suite.setupTestService()
		resetEntityServiceMethod(service, "GetEntityListCountByProject").
			On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryApp, testProjectID,
				[]string(nil)).
			Return(1, nil)
		resetEntityServiceMethod(service, "GetEntityListByProject").
			On("GetEntityListByProject", mock.Anything, providers.EntityCategoryApp, testProjectID,
				[]string(nil), serverconst.MaxCompositeStoreRecords, 0).
			Return(nil, errors.New("db"))

		result, svcErr := service.GetApplicationListByProject(context.Background(), testProjectID, nil)

		assert.Nil(suite.T(), result)
		assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
	})
}

func (suite *ServiceTestSuite) TestGetApplicationListByProject_InvalidFilter() {
	service, _ := suite.setupTestService()

	result, svcErr := service.GetApplicationListByProject(context.Background(), testProjectID,
		map[string]interface{}{"name": "App 1"})

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &ErrorInvalidFilter, svcErr)
}

// projectValidatorReturning builds a project validator that fails with the given error.
func (suite *ServiceTestSuite) projectValidatorReturning(svcErr *tidcommon.ServiceError) func() projectOUValidator {
	return func() projectOUValidator {
		resolver := newProjectOUValidatorMock(suite.T())
		resolver.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, mock.Anything,
			security.ResourceTypeApplication).Return(svcErr).Once()
		return resolver
	}
}

func (suite *ServiceTestSuite) TestGetApplicationList_ListError() {
	service, _ := suite.setupTestService()

<<<<<<< HEAD
	resetEntityServiceMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(0, nil)
	ep := resetEntityServiceMethod(service, "GetEntityList")
	epErr := errors.New("internal error")
=======
	resetEntityProviderMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(0, (*entityprovider.EntityProviderError)(nil))
	ep := resetEntityProviderMethod(service, "GetEntityList")
	epErr := &entityprovider.EntityProviderError{Code: "INTERNAL_ERROR"}
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntityList", mock.Anything, providers.EntityCategoryApp,
		mock.AnythingOfType("int"), mock.AnythingOfType("int"), mock.Anything).
		Return(([]providers.Entity)(nil), epErr)

	result, svcErr := service.GetApplicationList(context.Background(), nil)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestGetApplicationList_InboundFetchError() {
	service, mockStore := suite.setupTestService()

	entities := []providers.Entity{
		{ID: "app1", Category: providers.EntityCategoryApp},
	}
<<<<<<< HEAD
	resetEntityServiceMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(1, nil)
	ep := resetEntityServiceMethod(service, "GetEntityList")
=======
	resetEntityProviderMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(1, (*entityprovider.EntityProviderError)(nil))
	ep := resetEntityProviderMethod(service, "GetEntityList")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntityList", mock.Anything, providers.EntityCategoryApp,
		mock.AnythingOfType("int"), mock.AnythingOfType("int"), mock.Anything).
		Return(entities, nil)

	mockStore.On("GetInboundClientList", mock.Anything).
		Return(([]inboundmodel.InboundClient)(nil), errors.New("db error"))

	result, svcErr := service.GetApplicationList(context.Background(), nil)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

// The organization view leaves the applications of projects out, whether or not the deployment has a project
// validator.
func (suite *ServiceTestSuite) TestGetOrganizationApplicationList_LeavesOutProjectApplications() {
	for name, servesProjects := range map[string]bool{"with projects": true, "without projects": false} {
		suite.Run(name, func() {
			service, mockStore := suite.setupTestService()
			if servesProjects {
				service.projectValidator = newProjectOUValidatorMock(suite.T())
			}
			resetEntityServiceMethod(service, "GetEntityListCountOutsideProjects").
				On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryApp,
					map[string]interface{}(nil)).
				Return(1, nil).Once()
			resetEntityServiceMethod(service, "GetEntityListOutsideProjects").
				On("GetEntityListOutsideProjects", mock.Anything, providers.EntityCategoryApp,
					serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
				Return([]providers.Entity{{ID: "org-app", Category: providers.EntityCategoryApp}}, nil).Once()
			mockStore.On("GetInboundClientList", mock.Anything).Return([]inboundmodel.InboundClient{
				{ID: "org-app"}, {ID: "project-app"},
			}, nil)

			result, svcErr := service.GetOrganizationApplicationList(context.Background(), nil, false)

			suite.Require().Nil(svcErr)
			assert.Equal(suite.T(), 1, result.TotalResults)
			suite.Require().Len(result.Applications, 1)
			assert.Equal(suite.T(), "org-app", result.Applications[0].ID)
		})
	}
}

// includeAll lists every application, with or without a project validator, as do required projects.
func (suite *ServiceTestSuite) TestGetOrganizationApplicationList_ListsEveryApplication() {
	for name, tc := range map[string]struct {
		servesProjects bool
		required       bool
		includeAll     bool
	}{
		"includeAll":                        {servesProjects: true, includeAll: true},
		"projects required":                 {servesProjects: true, required: true},
		"no projects with includeAll given": {servesProjects: false, includeAll: true},
	} {
		suite.Run(name, func() {
			service, mockStore := suite.setupTestService()
			if tc.servesProjects {
				service.projectValidator = newProjectOUValidatorMock(suite.T())
			}
			service.projectRequired = tc.required
			resetEntityServiceMethod(service, "GetEntityListCount").
				On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, map[string]interface{}(nil)).
				Return(2, nil).Once()
			resetEntityServiceMethod(service, "GetEntityList").
				On("GetEntityList", mock.Anything, providers.EntityCategoryApp,
					serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
				Return([]providers.Entity{
					{ID: "org-app", Category: providers.EntityCategoryApp},
					{ID: "project-app", Category: providers.EntityCategoryApp, ProjectID: testProjectID},
				}, nil).Once()
			mockStore.On("GetInboundClientList", mock.Anything).Return([]inboundmodel.InboundClient{
				{ID: "org-app"}, {ID: "project-app"},
			}, nil)

			result, svcErr := service.GetOrganizationApplicationList(context.Background(), nil, tc.includeAll)

			suite.Require().Nil(svcErr)
			assert.Equal(suite.T(), 2, result.TotalResults)
			assert.Len(suite.T(), result.Applications, 2)
		})
	}
}

// An organization unit filter lists what that unit holds, the applications of projects included.
func (suite *ServiceTestSuite) TestGetOrganizationApplicationList_FilteredByOU() {
	service, mockStore := suite.setupTestService()
	service.projectValidator = newProjectOUValidatorMock(suite.T())
	resetEntityServiceMethod(service, "GetEntityPageInOU").
		On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryApp, "ou-1", entity.OUEntityScopeAll,
			serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
		Return(&entity.OUEntityPage{
			Owned: []providers.Entity{{ID: "project-app", Category: providers.EntityCategoryApp,
				ProjectID: testProjectID}},
			TotalResults: 1,
		}, nil).Once()
	mockStore.On("GetInboundClientList", mock.Anything).Return([]inboundmodel.InboundClient{
		{ID: "project-app"},
	}, nil)

	result, svcErr := service.GetOrganizationApplicationList(context.Background(),
		map[string]interface{}{"ouId": "ou-1"}, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 1, result.TotalResults)
	suite.Require().Len(result.Applications, 1)
	assert.Equal(suite.T(), "project-app", result.Applications[0].ID)
}

func (suite *ServiceTestSuite) TestGetOrganizationApplicationList_StoreErrors() {
	suite.Run("count fails", func() {
		service, _ := suite.setupTestService()
		service.projectValidator = newProjectOUValidatorMock(suite.T())
		resetEntityServiceMethod(service, "GetEntityListCountOutsideProjects").
			On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryApp, mock.Anything).
			Return(0, errors.New("db")).Once()

		result, svcErr := service.GetOrganizationApplicationList(context.Background(), nil, false)

		assert.Nil(suite.T(), result)
		assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
	})
	suite.Run("list fails", func() {
		service, _ := suite.setupTestService()
		service.projectValidator = newProjectOUValidatorMock(suite.T())
		resetEntityServiceMethod(service, "GetEntityListCountOutsideProjects").
			On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryApp, mock.Anything).
			Return(1, nil).Once()
		resetEntityServiceMethod(service, "GetEntityListOutsideProjects").
			On("GetEntityListOutsideProjects", mock.Anything, providers.EntityCategoryApp,
				serverconst.MaxCompositeStoreRecords, 0, mock.Anything).
			Return(nil, errors.New("db")).Once()

		result, svcErr := service.GetOrganizationApplicationList(context.Background(), nil, false)

		assert.Nil(suite.T(), result)
		assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
	})
}

func (suite *ServiceTestSuite) TestValidateApplication_NilApp() {
	service, _ := suite.setupTestService()

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), nil)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplication_EmptyName() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "",
		OUID: testOUID,
	}

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplication_ExistingName() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Existing App",
		OUID: testOUID,
	}

	mockEP := resetIdentifyEntity(service)
	existingID := "existing-id"
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"name": "Existing App"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"name": "Existing App"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return(
			&existingID, nil)

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_EmptyAppID() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), "", app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorInvalidApplicationID, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_NilApp() {
	service, _ := suite.setupTestService()

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, nil)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationNil, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_EmptyName() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "",
		OUID: testOUID,
	}

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorInvalidApplicationName, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_ApplicationNotFound() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(nil, inboundclient.ErrInboundClientNotFound)

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationNotFound, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_ApplicationNilFromStore() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).Return(nil, nil)

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationNotFound, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_StoreError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(nil, errors.New("database error"))

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_NameConflict() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "New Name",
		OUID: testOUID,
	}

	sysAttrs, _ := json.Marshal(map[string]interface{}{"name": "Old Name"})

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(&inboundmodel.InboundClient{ID: testServiceAppID}, nil)
	mockStore.On("GetOAuthProfileByEntityID", mock.Anything, testServiceAppID).
		Return((*providers.OAuthProfile)(nil), nil)
	mockEP := resetIdentifyEntity(service)
	mockEP.On("GetEntity", mock.Anything, testServiceAppID).Unset()
	mockEP.On("GetEntity", mock.Anything, testServiceAppID).Return(
		&providers.Entity{
			ID:               testServiceAppID,
			Category:         providers.EntityCategoryApp,
			SystemAttributes: sysAttrs,
		}, nil)
	conflictingID := testConflictingAppID
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"name": "New Name"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"name": "New Name"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return(
			&conflictingID, nil)

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationAlreadyExistsWithName, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_NameCheckStoreError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Old Name",
	}

	app := &model.ApplicationDTO{
		Name: "New Name",
		OUID: testOUID,
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	mockEP := resetIdentifyEntity(service)
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"name": "New Name"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"name": "New Name"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return((*string)(nil),
			errors.New("internal error"))

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
	}

	app := &model.ApplicationDTO{
		Name:    "Test App",
		OUID:    testOUID,
		URL:     "https://example.com",
		LogoURL: "https://example.com/logo.png",
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	result, inboundAuth, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), testServiceAppID, result.ID)
	assert.Equal(suite.T(), "Test App", result.Name)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_TypeImmutable() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		Type: model.ApplicationTypeMobile,
	}

	app := &model.ApplicationDTO{
		Name:    "Test App",
		OUID:    testOUID,
		Type:    model.ApplicationTypeBrowser,
		URL:     "https://example.com",
		LogoURL: "https://example.com/logo.png",
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	result, _, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	require.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorApplicationTypeImmutable.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_TypeInheritedWhenOmitted() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		Type: model.ApplicationTypeMobile,
	}

	app := &model.ApplicationDTO{
		Name:    "Test App",
		OUID:    testOUID,
		URL:     "https://example.com",
		LogoURL: "https://example.com/logo.png",
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	result, _, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	require.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), model.ApplicationTypeMobile, app.Type)
}

func (suite *ServiceTestSuite) TestDeleteApplication_EmptyAppID() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	svcErr := service.DeleteApplication(context.Background(), "")

	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestDeleteApplication_NotFound() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).
		Return(inboundclient.ErrInboundClientNotFound)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	// Should return nil (not error) when app not found
	assert.Nil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestDeleteApplication_StoreError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).
		Return(errors.New("internal server error"))

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestDeleteApplication_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(nil)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr)
}

// Deleting an application removes its client before its record. The client's removal revokes what it issued
// and the record's removal what was issued to the application, both in the services that own them.
func (suite *ServiceTestSuite) TestDeleteApplication_RemovesTheClientBeforeTheRecord() {
	suite.withMutableRuntime()
	service, mockStore := suite.setupTestService()
	ep := resetEntityServiceMethod(service, "GetEntityProfile")
	ep.On("GetEntityProfile", mock.Anything, testServiceAppID).
		Return(&providers.Entity{ID: testServiceAppID, Category: providers.EntityCategoryApp}, nil)
	var order []string
	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).
		Run(func(mock.Arguments) { order = append(order, "client") }).Return(nil)
	resetEntityServiceMethod(service, "DeleteEntity").On("DeleteEntity", mock.Anything, testServiceAppID).
		Run(func(mock.Arguments) { order = append(order, "entity") }).Return(nil)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), []string{"client", "entity"}, order)
}

// A client whose tokens could not be revoked is kept, and so is the record, so deleting again revokes them.
func (suite *ServiceTestSuite) TestDeleteApplication_FailedClientRevocationKeepsTheRecord() {
	suite.withMutableRuntime()
	service, mockStore := suite.setupTestService()
	ep := resetEntityServiceMethod(service, "GetEntityProfile")
	ep.On("GetEntityProfile", mock.Anything, testServiceAppID).
		Return(&providers.Entity{ID: testServiceAppID, Category: providers.EntityCategoryApp}, nil)
	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(errors.New("revocation failed"))
	entities := resetEntityServiceMethod(service, "DeleteEntity")

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
	entities.AssertNotCalled(suite.T(), "DeleteEntity", mock.Anything, testServiceAppID)
}

// Deletion must stay idempotent. On a retry after a partial delete the entity is already gone, and
// an entity-not-found must not abort the call, otherwise deleteLocalizedVariants never runs and the
// application is left with orphaned localized variants.
func (suite *ServiceTestSuite) TestDeleteApplication_MissingEntityIsNonFatal() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()
	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(nil)

	ep := resetEntityServiceMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, testServiceAppID).Return(entity.ErrEntityNotFound).Once()

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr, "a missing entity must not fail the delete")
	ep.AssertExpectations(suite.T())
}

// TestDeleteApplication_OAuthCertError verifies that when the inbound-client layer reports an
// internal error from a certificate operation, DeleteApplication surfaces an internal server error.
func (suite *ServiceTestSuite) TestDeleteApplication_OAuthCertError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).
		Return(errors.New("internal server error"))

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// TestDeleteApplication_OAuthCertError_ClientError verifies that when the inbound-client layer
// surfaces a cert operation client error, DeleteApplication maps it to ErrorCertificateClientError.
func (suite *ServiceTestSuite) TestDeleteApplication_OAuthCertError_ClientError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	certOpErr := &inboundclient.CertOperationError{
		Operation: inboundclient.CertOpDelete,
		RefType:   cert.CertificateReferenceTypeOAuthApp,
		Underlying: &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType,
			ErrorDescription: tidcommon.I18nMessage{
				Key:          "error.test.invalid_client_id",
				DefaultValue: "Invalid client ID",
			},
		},
	}
	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(certOpErr)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorCertificateClientError.Code, svcErr.Code)
	assert.Contains(suite.T(), svcErr.ErrorDescription.DefaultValue, "Failed to delete OAuth app certificate")
}

// TestDeleteApplication_WithOAuthCert_Success verifies successful deletion of an application with OAuth certificate.
// This test covers deleteOAuthAppCertificate's success path (return nil).
func (suite *ServiceTestSuite) TestDeleteApplication_WithOAuthCert_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(nil)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr)
}

// TestDeleteApplication_AgentEntity verifies DeleteApplication refuses to delete when the
// targeted entity exists but is an agent — application delete must not affect agent records.
func (suite *ServiceTestSuite) TestDeleteApplication_AgentEntity() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntityProfile")
	ep.On("GetEntityProfile", mock.Anything, testServiceAppID).Return(
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
	ep.On("GetEntity", mock.Anything, testServiceAppID).Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		&providers.Entity{ID: testServiceAppID, Category: providers.EntityCategoryAgent},
		nil)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorApplicationNotFound.Code, svcErr.Code)
}

// TestDeleteApplication_EntityLoadError covers the non-NotFound entity-provider error branch
// in the pre-delete category check.
func (suite *ServiceTestSuite) TestDeleteApplication_EntityLoadError() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntityProfile")
	ep.On("GetEntityProfile", mock.Anything, testServiceAppID).Return(
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
	ep.On("GetEntity", mock.Anything, testServiceAppID).Return(
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		(*providers.Entity)(nil),
		errors.New("boom"))

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_EmptyInboundAuth() {
	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_InvalidType() {
	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: "invalid_type",
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_NilOAuthConfig() {
	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type:        providers.OAuthInboundAuthType,
				OAuthConfig: nil,
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_WithDefaults() {
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{},
					ResponseTypes:           []providers.ResponseType{},
					TokenEndpointAuthMethod: "",
				},
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Len(suite.T(), result.OAuthConfig.GrantTypes, 1)
	assert.Equal(suite.T(), providers.GrantTypeAuthorizationCode, result.OAuthConfig.GrantTypes[0])
	assert.Equal(
		suite.T(),
		providers.TokenEndpointAuthMethodClientSecretBasic,
		result.OAuthConfig.TokenEndpointAuthMethod,
	)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_WithResponseTypeDefault() {
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Len(suite.T(), result.OAuthConfig.ResponseTypes, 1)
	assert.Equal(suite.T(), providers.ResponseTypeCode, result.OAuthConfig.ResponseTypes[0])
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_WithGrantTypeButNoResponseType() {
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					ResponseTypes:           []providers.ResponseType{},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Len(suite.T(), result.OAuthConfig.ResponseTypes, 0)
}

func (suite *ServiceTestSuite) TestEnrichApplicationWithCertificate_Error() {
	service, mockStore := suite.setupTestService()

	app := &providers.Application{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID: "client-id-123",
				},
			},
		},
	}

	svcErr := &tidcommon.ServiceError{
		Type:             tidcommon.ClientErrorType,
		ErrorDescription: tidcommon.I18nMessage{DefaultValue: "Invalid certificate"},
	}

	mockStore.EXPECT().
		GetCertificate(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "client-id-123").
		Return(nil, &inboundclient.CertOperationError{
			Operation:  inboundclient.CertOpRetrieve,
			RefType:    cert.CertificateReferenceTypeOAuthApp,
			Underlying: svcErr,
		})

	result, err := service.enrichApplicationWithCertificate(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), err)
}

func (suite *ServiceTestSuite) TestEnrichApplicationWithCertificate_Success() {
	service, mockStore := suite.setupTestService()

	app := &providers.Application{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID: "client-id-123",
				},
			},
		},
	}

	mockStore.EXPECT().
		GetCertificate(mock.Anything, cert.CertificateReferenceTypeOAuthApp, "client-id-123").
		Return(&inboundmodel.Certificate{
			Type:  cert.CertificateTypeJWKS,
			Value: `{"keys":[]}`,
		}, nil)

	result, err := service.enrichApplicationWithCertificate(context.Background(), app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), err)
	assert.Equal(suite.T(), cert.CertificateTypeJWKS, result.InboundAuthConfig[0].OAuthConfig.Certificate.Type)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_PublicClientSuccess() {
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
					PublicClient:            true,
					PKCERequired:            true,
				},
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.True(suite.T(), result.OAuthConfig.PublicClient)
}

func (suite *ServiceTestSuite) TestValidateOAuthParamsForCreateAndUpdate_PublicClientNativeFlowRejected() {
	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
					PublicClient:            true,
				},
			},
		},
	}

	result, svcErr := validateOAuthParamsForCreateAndUpdate(app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorNativeFlowNotAllowedForSPA.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateApplication_StoreErrorNonNotFound() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	// Return an entity provider error that's not EntityNotFound
	mockEP := resetIdentifyEntity(service)
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"name": "Test App"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"name": "Test App"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return((*string)(nil),
			errors.New("internal error"))

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

//nolint:dupl // Testing different URL validation scenarios
func (suite *ServiceTestSuite) TestValidateApplication_InvalidURL() {
	testConfig := &config.Config{}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		URL:  "not-a-valid-uri",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID: "edc013d0-e893-4dc0-990c-3e1d203e005b",
		},
	}

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorInvalidApplicationURL, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplication_AmbiguousAttestationConfig() {
	testConfig := &config.Config{}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID: "edc013d0-e893-4dc0-990c-3e1d203e005b",
			Attestation: &providers.AttestationConfig{
				Android: &providers.AndroidAttestationConfig{PackageName: "com.example.app"},
				Apple:   &providers.AppleAttestationConfig{TeamID: "TEAM123", BundleID: "com.example.app"},
			},
		},
	}

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorAmbiguousAttestationConfig, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplication_InvalidURLs() {
	testConfig := &config.Config{}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	cases := []struct {
		name    string
		apply   func(*model.ApplicationDTO)
		wantErr *tidcommon.ServiceError
	}{
		{"InvalidLogoURL", func(a *model.ApplicationDTO) { a.LogoURL = "://invalid" }, &ErrorInvalidLogoURL},
		{"InvalidTosURI", func(a *model.ApplicationDTO) { a.TosURI = "not-a-valid-uri" }, &ErrorInvalidTosURI},
		{"InvalidPolicyURI", func(a *model.ApplicationDTO) { a.PolicyURI = "not-a-valid-uri" }, &ErrorInvalidPolicyURI},
	}

	for _, tc := range cases {
		suite.Run(tc.name, func() {
			app := &model.ApplicationDTO{
				Name: "Test App",
				OUID: testOUID,
				InboundAuthProfile: providers.InboundAuthProfile{
					AuthFlowID: "edc013d0-e893-4dc0-990c-3e1d203e005b",
				},
			}
			tc.apply(app)

			result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

			assert.Nil(suite.T(), result)
			assert.Nil(suite.T(), inboundAuth)
			assert.Equal(suite.T(), tc.wantErr, svcErr)
		})
	}
}

func (suite *ServiceTestSuite) TestCreateApplication_StoreErrorWithRollback() {
	suite.runCreateApplicationStoreErrorTest()
}

func (suite *ServiceTestSuite) TestCreateApplication_StoreErrorWithRollbackFailure() {
	// Currently identical to success case as rollback behavior is internal
	suite.runCreateApplicationStoreErrorTest()
}

func (suite *ServiceTestSuite) runCreateApplicationStoreErrorTest() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "edc013d0-e893-4dc0-990c-3e1d203e005b",
			RegistrationFlowID: "80024fb3-29ed-4c33-aa48-8aee5e96d522",
		},
	}

	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(errors.New("internal server error"))

	result, svcErr := service.CreateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_StoreErrorNonNotFound() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Updated App",
		OUID: testOUID,
	}

	// Return an error that's not ApplicationNotFoundError
	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(nil, errors.New("database connection error"))

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_StoreErrorWhenCheckingName() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Old App",
	}

	app := &model.ApplicationDTO{
		Name: "New App",
		OUID: testOUID,
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	// Return an entity provider error when checking name uniqueness
	mockEP := resetIdentifyEntity(service)
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"name": "New App"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"name": "New App"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return((*string)(nil),
			errors.New("internal error"))

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_StoreErrorWhenCheckingClientID() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				OAuthConfig: &providers.OAuthClient{
					ClientID: "old-client-id",
				},
			},
		},
	}

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                "new-client-id",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	// Return an entity provider error when checking client ID uniqueness
	mockEP := resetIdentifyEntity(service)
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"clientId": "new-client-id"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"clientId": "new-client-id"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return((*string)(nil),
			errors.New("internal error"))

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_StoreErrorWithRollback() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
	}

	app := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "edc013d0-e893-4dc0-990c-3e1d203e005b",
			RegistrationFlowID: "80024fb3-29ed-4c33-aa48-8aee5e96d522",
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal server error"))

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// A mobile application configured with Play Integrity attestation must have its service account
// credentials encrypted before persistence and stripped from the response.
func (suite *ServiceTestSuite) TestCreateApplication_WithAttestation_EncryptsAndStripsCredentials() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()
	mockCrypto := cryptomock.NewRuntimeCryptoProviderMock(suite.T())
	service.cryptoSvc = mockCrypto

	const rawCreds = `{"type":"service_account"}`
	mockCrypto.EXPECT().Encrypt(mock.Anything, mock.Anything, mock.Anything, mock.Anything, []byte(rawCreds)).
		Return([]byte("encrypted-creds"), nil, nil)

	var persistedClient *inboundmodel.InboundClient
	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			persistedClient, _ = args.Get(1).(*inboundmodel.InboundClient)
		}).Return(nil)

	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeMobile,
		Name: "Mobile App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID: "auth-flow-id",
			// Attestation is a client-level setting, configured at the top level of the application
			// regardless of protocol.
			Attestation: &providers.AttestationConfig{
				Android: &providers.AndroidAttestationConfig{
					PackageName:               "com.example.app",
					CertificateSha256Digests:  []string{"AA:BB"},
					ServiceAccountCredentials: rawCreds,
				},
			},
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"myapp://callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
					PublicClient:            true,
					PKCERequired:            true,
				},
			},
		},
	}

	result, svcErr := service.CreateApplication(context.Background(), app)
	require.Nil(suite.T(), svcErr)
	require.NotNil(suite.T(), result)

	// The persisted inbound client carries the encrypted credentials, never the plaintext.
	require.NotNil(suite.T(), persistedClient)
	require.NotNil(suite.T(), persistedClient.Attestation)
	require.NotNil(suite.T(), persistedClient.Attestation.Android)
	assert.Equal(suite.T(), "encrypted-creds", persistedClient.Attestation.Android.ServiceAccountCredentials)
	assert.Equal(suite.T(), "com.example.app", persistedClient.Attestation.Android.PackageName)

	// The response echoes package name and digests at the top level but never the credentials.
	require.NotNil(suite.T(), result.Attestation)
	require.NotNil(suite.T(), result.Attestation.Android)
	assert.Equal(suite.T(), "com.example.app", result.Attestation.Android.PackageName)
	assert.Empty(suite.T(), result.Attestation.Android.ServiceAccountCredentials)
}

// When credentials are omitted (as on an update that does not change them), the previously stored
// encrypted value is preserved rather than overwritten with an empty value.
func (suite *ServiceTestSuite) TestResolveAttestationCredentials_PreservesExistingWhenOmitted() {
	service, mockStore := suite.setupTestService()

	const appID = "app-1"
	mockStore.On("GetInboundClientByEntityID", mock.Anything, appID).Return(
		&inboundmodel.InboundClient{
			Attestation: &providers.AttestationConfig{
				Android: &providers.AndroidAttestationConfig{ServiceAccountCredentials: "stored-encrypted"},
			},
		}, nil)

	inboundClient := &inboundmodel.InboundClient{
		Attestation: &providers.AttestationConfig{
			Android: &providers.AndroidAttestationConfig{PackageName: "com.example.app"},
		},
	}

	svcErr := service.resolveAttestationCredentialsForPersist(context.Background(), appID, inboundClient)
	require.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "stored-encrypted", inboundClient.Attestation.Android.ServiceAccountCredentials)
	assert.Equal(suite.T(), "com.example.app", inboundClient.Attestation.Android.PackageName)
}

// The Android credential rebuild must not drop a DevMode setting configured alongside it.
func (suite *ServiceTestSuite) TestResolveAttestationCredentials_PreservesDevMode() {
	service, mockStore := suite.setupTestService()

	const appID = "app-1"
	mockStore.On("GetInboundClientByEntityID", mock.Anything, appID).Return(
		&inboundmodel.InboundClient{
			Attestation: &providers.AttestationConfig{
				Android: &providers.AndroidAttestationConfig{ServiceAccountCredentials: "stored-encrypted"},
			},
		}, nil)

	inboundClient := &inboundmodel.InboundClient{
		Attestation: &providers.AttestationConfig{
			Android: &providers.AndroidAttestationConfig{PackageName: "com.example.app"},
			DevMode: true,
		},
	}

	svcErr := service.resolveAttestationCredentialsForPersist(context.Background(), appID, inboundClient)
	require.Nil(suite.T(), svcErr)
	assert.True(suite.T(), inboundClient.Attestation.DevMode)
}

// A non-"not found" lookup failure while preserving omitted credentials is propagated as an internal
// error, so a transient store failure cannot silently overwrite stored credentials with an empty
// value.
func (suite *ServiceTestSuite) TestResolveAttestationCredentials_LookupErrorPropagates() {
	service, mockStore := suite.setupTestService()

	const appID = "app-1"
	mockStore.On("GetInboundClientByEntityID", mock.Anything, appID).Return(
		(*inboundmodel.InboundClient)(nil), errors.New("database unavailable"))

	inboundClient := &inboundmodel.InboundClient{
		Attestation: &providers.AttestationConfig{
			Android: &providers.AndroidAttestationConfig{PackageName: "com.example.app"},
		},
	}

	svcErr := service.resolveAttestationCredentialsForPersist(context.Background(), appID, inboundClient)
	require.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestCreateApplication_ValidateApplicationError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "", // Invalid name to trigger ValidateApplication error
		OUID: testOUID,
	}

	result, svcErr := service.CreateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorInvalidApplicationName, svcErr)
}

func (suite *ServiceTestSuite) TestCreateApplication_WithOAuthCertificate_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack,
		Name: "Test OAuth Cert App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
					Certificate: &inboundmodel.Certificate{
						Type:  "JWKS",
						Value: `{"keys":[]}`,
					},
				},
			},
		},
	}

	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.CreateApplication(context.Background(), app)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "Test OAuth Cert App", result.Name)
	require.Len(suite.T(), result.InboundAuthConfig, 1)
	assert.Equal(suite.T(), providers.OAuthInboundAuthType, result.InboundAuthConfig[0].Type)
	require.NotNil(suite.T(), result.InboundAuthConfig[0].OAuthConfig)
	require.NotNil(suite.T(), result.InboundAuthConfig[0].OAuthConfig.Certificate)
	assert.Equal(suite.T(), cert.CertificateType("JWKS"), result.InboundAuthConfig[0].OAuthConfig.Certificate.Type)
	assert.Equal(suite.T(), `{"keys":[]}`, result.InboundAuthConfig[0].OAuthConfig.Certificate.Value)
}

func (suite *ServiceTestSuite) TestCreateApplication_IssuesFlowSecretForEmbeddedApp() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	// An embedded server-side app: no OAuth config, so no OAuth profile.
	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack,
		Name: "Embedded App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID: "auth-flow-id",
		},
	}

	var capturedCreds json.RawMessage
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
=======
	ep := resetEntityProviderMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Run(func(args mock.Arguments) {
			capturedCreds = args.Get(2).(json.RawMessage)
		}).
		Return(&providers.Entity{}, nil)
	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.CreateApplication(context.Background(), app)

	require.Nil(suite.T(), svcErr)
	require.NotNil(suite.T(), result)
	// The Flow Secret is surfaced once on creation.
	assert.NotEmpty(suite.T(), result.FlowSecret)
	// It is persisted to system credentials under the flowSecret key.
	require.NotNil(suite.T(), capturedCreds)
	var creds map[string]interface{}
	require.NoError(suite.T(), json.Unmarshal(capturedCreds, &creds))
	assert.Equal(suite.T(), result.FlowSecret, creds[fieldFlowSecret])
}

func (suite *ServiceTestSuite) TestCreateApplication_NoFlowSecretWithoutTokenExchange() {
	// Clients without the token-exchange grant cannot redeem a flow assertion, so they never run a
	// sign-in flow themselves and get no Flow Secret. A caller-supplied FlowSecret is ignored.
	cases := []struct {
		name       string
		appType    model.ApplicationType
		grantTypes []providers.GrantType
	}{
		{
			name: "CustomClientCredentialsOnly", appType: model.ApplicationTypeCustom,
			grantTypes: []providers.GrantType{providers.GrantTypeClientCredentials},
		},
		{
			name: "MCPJWTBearerOnly", appType: model.ApplicationTypeMCP,
			grantTypes: []providers.GrantType{providers.GrantTypeJWTBearer},
		},
		{
			name: "FullStackCIBAOnly", appType: model.ApplicationTypeFullStack,
			grantTypes: []providers.GrantType{providers.GrantTypeCIBA},
		},
	}

<<<<<<< HEAD
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
			config.ResetServerRuntime()
			require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
			defer config.ResetServerRuntime()
=======
	var capturedCreds json.RawMessage
	ep := resetEntityProviderMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			capturedCreds = args.Get(2).(json.RawMessage)
		}).
		Return(&providers.Entity{}, (*entityprovider.EntityProviderError)(nil))
	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

			service, mockStore := suite.setupTestService()

			app := &model.ApplicationDTO{
				Type:       tc.appType,
				Name:       "No Token Exchange App",
				OUID:       testOUID,
				FlowSecret: "caller-supplied-secret",
				InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
					{
						Type: providers.OAuthInboundAuthType,
						OAuthConfig: &providers.OAuthConfigWithSecret{
							ClientID:                testClientID,
							GrantTypes:              tc.grantTypes,
							TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
							PublicClient:            false,
						},
					},
				},
			}

			var capturedCreds json.RawMessage
			ep := resetEntityServiceMethod(service, "CreateEntity")
			ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Run(func(args mock.Arguments) {
					capturedCreds = args.Get(2).(json.RawMessage)
				}).
				Return(&providers.Entity{}, nil)
			mockStore.On("CreateInboundClient",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

			result, svcErr := service.CreateApplication(context.Background(), app)

			require.Nil(suite.T(), svcErr)
			require.NotNil(suite.T(), result)
			assert.Empty(suite.T(), result.FlowSecret)
			if capturedCreds != nil {
				var creds map[string]interface{}
				require.NoError(suite.T(), json.Unmarshal(capturedCreds, &creds))
				_, hasFlowSecret := creds[fieldFlowSecret]
				assert.False(suite.T(), hasFlowSecret)
			}
		})
	}
}

func (suite *ServiceTestSuite) TestCreateApplication_NoFlowSecretForRedirectClient() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	// A confidential full-stack app using the redirect-based authorization_code flow. It gets a
	// client secret but no Flow Secret, since it cannot initiate flows directly. A caller-supplied
	// FlowSecret must be ignored for such an ineligible app.
	app := &model.ApplicationDTO{
		Type:       model.ApplicationTypeFullStack,
		Name:       "Full-stack App",
		OUID:       testOUID,
		FlowSecret: "caller-supplied-secret",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID: "auth-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
					PublicClient:            false,
				},
			},
		},
	}

	var capturedCreds json.RawMessage
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
=======
	ep := resetEntityProviderMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Run(func(args mock.Arguments) {
			capturedCreds = args.Get(2).(json.RawMessage)
		}).
		Return(&providers.Entity{}, nil)
	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.CreateApplication(context.Background(), app)

	require.Nil(suite.T(), svcErr)
	require.NotNil(suite.T(), result)
	// Redirect-based apps never receive an Flow Secret.
	assert.Empty(suite.T(), result.FlowSecret)
	if capturedCreds != nil {
		var creds map[string]interface{}
		require.NoError(suite.T(), json.Unmarshal(capturedCreds, &creds))
		_, hasFlowSecret := creds[fieldFlowSecret]
		assert.False(suite.T(), hasFlowSecret)
	}
}

func (suite *ServiceTestSuite) TestCreateApplication_NoFlowSecretForPublicClient() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	// A browser SPA: public client, no client secret. A caller-supplied FlowSecret must be ignored.
	app := &model.ApplicationDTO{
		Type:       model.ApplicationTypeBrowser,
		Name:       "SPA App",
		OUID:       testOUID,
		FlowSecret: "caller-supplied-secret",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID: "auth-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
					PublicClient:            true,
					PKCERequired:            true,
				},
			},
		},
	}

	var capturedCreds json.RawMessage
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
=======
	ep := resetEntityProviderMethod(service, "CreateEntity")
	ep.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Run(func(args mock.Arguments) {
			capturedCreds = args.Get(2).(json.RawMessage)
		}).
		Return(&providers.Entity{}, nil)
	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.CreateApplication(context.Background(), app)

	require.Nil(suite.T(), svcErr)
	require.NotNil(suite.T(), result)
	// Public clients never receive an Flow Secret.
	assert.Empty(suite.T(), result.FlowSecret)
	if capturedCreds != nil {
		var creds map[string]interface{}
		require.NoError(suite.T(), json.Unmarshal(capturedCreds, &creds))
		_, hasFlowSecret := creds[fieldFlowSecret]
		assert.False(suite.T(), hasFlowSecret)
	}
}

// TestTranslateInboundClientError_CIMDValidationError tests that a CIMD rule violation maps to the
// application error and keeps the description of the broken rule.
func (suite *ServiceTestSuite) TestTranslateInboundClientError_CIMDValidationError() {
	svcErr := (&applicationService{}).translateInboundClientError(context.Background(),
		&inboundclient.CIMDValidationError{Underlying: &cimd.ErrorInvalidRedirectURI})

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidCIMDClient.Code, svcErr.Code)
	assert.Equal(suite.T(), ErrorInvalidCIMDClient.Error, svcErr.Error)
	assert.Equal(suite.T(), cimd.ErrorInvalidRedirectURI.ErrorDescription, svcErr.ErrorDescription)
}

func (suite *ServiceTestSuite) TestCreateApplication_StoreErrorWithOAuthCertRollback() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack,
		Name: "Test OAuth Cert App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
					Certificate: &inboundmodel.Certificate{
						Type:  "JWKS",
						Value: `{"keys":[]}`,
					},
				},
			},
		},
	}

	// Store creation fails
	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(errors.New("internal server error"))

	result, svcErr := service.CreateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_NotFound() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "New Name",
		OUID: testOUID,
	}

	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).
		Return(nil, inboundclient.ErrInboundClientNotFound)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationNotFound, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_NameConflict() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Old Name",
	}

	app := &model.ApplicationDTO{
		Name: "New Name",
		OUID: testOUID,
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	mockEP := resetIdentifyEntity(service)
	conflictingID := testConflictingAppID
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"name": "New Name"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"name": "New Name"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return(
			&conflictingID, nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationAlreadyExistsWithName, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateApplication_MetadataUpdate() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "default-auth-flow",
			RegistrationFlowID: "default-reg-flow",
		},
		Metadata: map[string]interface{}{
			"old_key": "old_value",
		},
	}

	updatedApp := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "default-auth-flow",
			RegistrationFlowID: "default-reg-flow",
		},
		Metadata: map[string]interface{}{
			"new_key":     "new_value",
			"another_key": "another_value",
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "new_value", result.Metadata["new_key"])
	assert.Equal(suite.T(), "another_value", result.Metadata["another_key"])
	mockStore.AssertExpectations(suite.T())
}

// TestUpdateApplication_AppCertificateUpdateError verifies that when the app certificate update fails
// inside the transaction, UpdateApplication returns the certificate error.
func (suite *ServiceTestSuite) TestUpdateApplication_AppCertificateUpdateError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
		JWT:                  engineconfig.JWTConfig{ValidityPeriod: 3600},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
	}
	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "edc013d0-e893-4dc0-990c-3e1d203e005b",
			RegistrationFlowID: "80024fb3-29ed-4c33-aa48-8aee5e96d522",
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal server error"))

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// TestResolveClientSecret_PublicClient tests that no secret is generated for public clients.
func TestResolveClientSecret_PublicClient(t *testing.T) {
	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
			ClientSecret:            "",
			PublicClient:            true,
		},
	}

	err := resolveClientSecret(context.Background(), inboundAuthConfig, nil)

	assert.Nil(t, err)
	assert.Equal(t, "", inboundAuthConfig.OAuthConfig.ClientSecret)
}

// TestResolveClientSecret_SecretAlreadyProvided tests that existing secrets are not overwritten.
func TestResolveClientSecret_SecretAlreadyProvided(t *testing.T) {
	providedSecret := "user-provided-secret"
	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			ClientSecret:            providedSecret,
			PublicClient:            false,
		},
	}

	err := resolveClientSecret(context.Background(), inboundAuthConfig, nil)

	assert.Nil(t, err)
	assert.Equal(t, providedSecret, inboundAuthConfig.OAuthConfig.ClientSecret)
}

// TestResolveClientSecret_GenerateForNewConfidentialClient tests secret generation for new clients.
func TestResolveClientSecret_GenerateForNewConfidentialClient(t *testing.T) {
	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			ClientSecret:            "",
			PublicClient:            false,
		},
	}

	err := resolveClientSecret(context.Background(), inboundAuthConfig, nil)

	assert.Nil(t, err)
	assert.NotEmpty(t, inboundAuthConfig.OAuthConfig.ClientSecret)
	// Verify it's a valid OAuth2 secret (should be non-empty and have sufficient length)
	assert.Greater(t, len(inboundAuthConfig.OAuthConfig.ClientSecret), 20)
}

// TestResolveClientSecret_PreserveExistingSecret tests that existing secrets are preserved during updates.
func TestResolveClientSecret_PreserveExistingSecret(t *testing.T) {
	existingApp := &model.ApplicationProcessedDTO{
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
					PublicClient:            false,
				},
			},
		},
	}

	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			ClientSecret:            "",
			PublicClient:            false,
		},
	}

	err := resolveClientSecret(context.Background(), inboundAuthConfig, existingApp)

	assert.Nil(t, err)
	// Secret should remain empty (not generated) because existing app has a secret
	assert.Equal(t, "", inboundAuthConfig.OAuthConfig.ClientSecret)
}

// TestResolveClientSecret_NoExistingApp tests secret generation when no existing app.
func TestResolveClientSecret_NoExistingApp(t *testing.T) {
	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			ClientSecret:            "",
			PublicClient:            false,
		},
	}

	err := resolveClientSecret(context.Background(), inboundAuthConfig, nil)

	assert.Nil(t, err)
	assert.NotEmpty(t, inboundAuthConfig.OAuthConfig.ClientSecret)
}

// TestResolveClientSecret_ExistingAppWithoutSecret tests secret generation when existing app has no secret.
func TestResolveClientSecret_ExistingAppWithoutSecret(t *testing.T) {
	existingApp := &model.ApplicationProcessedDTO{
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
					PublicClient:            false,
				},
			},
		},
	}

	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			ClientSecret:            "",
			PublicClient:            false,
		},
	}

	err := resolveClientSecret(context.Background(), inboundAuthConfig, existingApp)

	assert.Nil(t, err)
	// Should generate a new secret since existing app doesn't have one
	assert.NotEmpty(t, inboundAuthConfig.OAuthConfig.ClientSecret)
}

// TestUpdateApplication_StoreFails_RollbackCertFails verifies that when the store update fails
// and rolling back the certificate also fails, the rollback error is returned.
func (suite *ServiceTestSuite) TestUpdateApplication_StoreFails_RollbackCertFails() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
		JWT:                  engineconfig.JWTConfig{ValidityPeriod: 3600},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()
	existingApp := &model.ApplicationProcessedDTO{
		ID:   "app123",
		Name: "Test App",
	}
	app := &model.ApplicationDTO{
		ID:   "app123",
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "edc013d0-e893-4dc0-990c-3e1d203e005b",
			RegistrationFlowID: "80024fb3-29ed-4c33-aa48-8aee5e96d522",
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)
	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal server error"))

	result, svcErr := service.UpdateApplication(context.Background(), "app123", app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// TestUpdateApplication_WithOAuthConfig_Success tests successful update of an application with OAuth configuration.
func (suite *ServiceTestSuite) TestUpdateApplication_WithOAuthConfig_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App Updated",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID: testClientID,
					RedirectURIs: []string{"https://example.com/callback",
						"https://example.com/callback2"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "Test App Updated", result.Name)
	require.Len(suite.T(), result.InboundAuthConfig, 1)
	assert.Equal(suite.T(), testClientID, result.InboundAuthConfig[0].OAuthConfig.ClientID)
	assert.Len(suite.T(), result.InboundAuthConfig[0].OAuthConfig.RedirectURIs, 2)
	mockStore.AssertExpectations(suite.T())
}

// TestUpdateApplication_AddOAuthConfig_Success tests adding OAuth configuration to an app that didn't have it.
func (suite *ServiceTestSuite) TestUpdateApplication_AddOAuthConfig_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{}, // No OAuth config initially
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                "new-client-id",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	require.Len(suite.T(), result.InboundAuthConfig, 1)
	assert.Equal(suite.T(), "new-client-id", result.InboundAuthConfig[0].OAuthConfig.ClientID)
	mockStore.AssertExpectations(suite.T())
}

// TestUpdateApplication_UpdateOAuthClientID_Success tests changing the OAuth client ID.
func (suite *ServiceTestSuite) TestUpdateApplication_UpdateOAuthClientID_Success() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                "old-client-id",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                "new-client-id",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	require.Len(suite.T(), result.InboundAuthConfig, 1)
	assert.Equal(suite.T(), "new-client-id", result.InboundAuthConfig[0].OAuthConfig.ClientID)
	mockStore.AssertExpectations(suite.T())
}

func (suite *ServiceTestSuite) runUpdateApplicationWithJWKSCert(jwksValue string) {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
				},
			},
		},
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
					Certificate: &inboundmodel.Certificate{
						Type:  cert.CertificateTypeJWKS,
						Value: jwksValue,
					},
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	require.Len(suite.T(), result.InboundAuthConfig, 1)
	assert.NotNil(suite.T(), result.InboundAuthConfig[0].OAuthConfig.Certificate)
	assert.Equal(suite.T(), cert.CertificateTypeJWKS, result.InboundAuthConfig[0].OAuthConfig.Certificate.Type)
	mockStore.AssertExpectations(suite.T())
}

// TestUpdateApplication_WithOAuthCertificate_Success tests updating an application with a new OAuth certificate.
func (suite *ServiceTestSuite) TestUpdateApplication_WithOAuthCertificate_Success() {
	suite.runUpdateApplicationWithJWKSCert(`{"keys":[{"kty":"RSA"}]}`)
}

// TestUpdateApplication_UpdateOAuthCertificate_Success tests updating an application with a replaced OAuth certificate.
func (suite *ServiceTestSuite) TestUpdateApplication_UpdateOAuthCertificate_Success() {
	suite.runUpdateApplicationWithJWKSCert(`{"keys":[{"kty":"RSA","n":"new-value"}]}`)
}

// TestUpdateApplication_OAuthClientIDConflict tests when the new client ID already exists.
func (suite *ServiceTestSuite) TestUpdateApplication_OAuthClientIDConflict() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                "old-client-id",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                "existing-client-id",
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	// Mock that another app already has this client ID via entity provider.
	mockEP := resetIdentifyEntity(service)
	conflictingEntityID := testConflictingAppID
<<<<<<< HEAD
	mockEP.On("IdentifyEntity", mock.Anything, map[string]interface{}{"clientId": "existing-client-id"}).
=======
	mockEP.On("IdentifyEntity", mock.Anything,
		map[string]interface{}{"clientId": "existing-client-id"}).
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
		Return(
			&conflictingEntityID, nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationAlreadyExistsWithClientID, svcErr)
}

// TestUpdateApplication_OAuthInvalidRedirectURI tests updating with an invalid redirect URI.

// TestUpdateApplication_OAuthStoreErrorWithRollback tests when the inbound-client update fails for an
// OAuth application and the service surfaces an internal-server error.
func (suite *ServiceTestSuite) TestUpdateApplication_OAuthStoreErrorWithRollback() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
				},
			},
		},
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
					Certificate: &inboundmodel.Certificate{
						Type:  cert.CertificateTypeJWKS,
						Value: `{"keys":[{"kty":"RSA"}]}`,
					},
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	// Mock store update failure
	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal server error"))

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// TestUpdateApplication_OAuthTokenConfigUpdate tests updating OAuth token configuration.
func (suite *ServiceTestSuite) TestUpdateApplication_OAuthTokenConfigUpdate() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
		JWT: engineconfig.JWTConfig{
			ValidityPeriod: 3600,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	existingApp := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []inboundmodel.InboundAuthConfigProcessed{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthClient{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}

	updatedApp := &model.ApplicationDTO{
		ID:   testServiceAppID,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "auth-flow-id",
			RegistrationFlowID: "reg-flow-id",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					ClientID:                testClientID,
					RedirectURIs:            []string{"https://example.com/callback"},
					GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
					Token: &providers.OAuthTokenConfig{
						AccessToken: &providers.AccessTokenConfig{
							UserConfig: &providers.AccessTokenSubConfig{
								ValidityPeriod: 7200,
								Attributes:     []string{"email", "name"},
							},
						},
						IDToken: &providers.IDTokenConfig{
							ValidityPeriod: 3600,
							UserAttributes: []string{"sub", "email"},
						},
					},
				},
			},
		},
	}

	mockLoadFullApplication(mockStore, service, existingApp)

	mockStore.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, updatedApp)

	assert.NotNil(suite.T(), result)
	assert.Nil(suite.T(), svcErr)
	require.Len(suite.T(), result.InboundAuthConfig, 1)
	assert.NotNil(suite.T(), result.InboundAuthConfig[0].OAuthConfig.Token)
	assert.Equal(suite.T(), int64(7200),
		result.InboundAuthConfig[0].OAuthConfig.Token.AccessToken.UserConfig.ValidityPeriod)
	assert.Equal(suite.T(), int64(3600), result.InboundAuthConfig[0].OAuthConfig.Token.IDToken.ValidityPeriod)
	mockStore.AssertExpectations(suite.T())
}

func (suite *ServiceTestSuite) TestCreateApplication_NilApplication() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	result, svcErr := service.CreateApplication(context.Background(), nil)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationNil, svcErr)
}

func (suite *ServiceTestSuite) TestCreateApplication_DeclarativeMode() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: true,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack,
		Name: "Test App",
		OUID: testOUID,
	}

	result, svcErr := service.CreateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorCannotModifyDeclarativeResource, svcErr)
}

// TestValidateApplication_ErrorFromProcessInboundAuthConfig tests error from
// processInboundAuthConfig when invalid inbound auth config is provided.
func (suite *ServiceTestSuite) TestValidateApplication_ErrorFromProcessInboundAuthConfig() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: "InvalidType", // Invalid type, not OAuth
			},
		},
	}

	result, inboundAuth, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Nil(suite.T(), inboundAuth)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorInvalidInboundAuthConfig, svcErr)
}

// TestTranslateIDTokenValidationError_UnsupportedEncryptionAlg tests the translation of
// ErrOAuthIDTokenUnsupportedEncryptionAlg to a ServiceError.
func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError_UnsupportedEncryptionAlg() {
	svcErr := (&applicationService{}).
		translateInboundClientError(context.Background(), inboundclient.ErrOAuthIDTokenUnsupportedEncryptionAlg)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
}

// TestTranslateIDTokenValidationError_UnsupportedEncryptionEnc tests the translation of
// ErrOAuthIDTokenUnsupportedEncryptionEnc to a ServiceError.
func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError_UnsupportedEncryptionEnc() {
	svcErr := (&applicationService{}).
		translateInboundClientError(context.Background(), inboundclient.ErrOAuthIDTokenUnsupportedEncryptionEnc)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
}

// TestTranslateIDTokenValidationError_EncryptionAlgRequiresEnc tests the translation of
// ErrOAuthIDTokenEncryptionAlgRequiresEnc to a ServiceError.
func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError_EncryptionAlgRequiresEnc() {
	svcErr := (&applicationService{}).
		translateInboundClientError(context.Background(), inboundclient.ErrOAuthIDTokenEncryptionAlgRequiresEnc)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
}

// TestTranslateIDTokenValidationError_EncryptionEncRequiresAlg tests the translation of
// ErrOAuthIDTokenEncryptionEncRequiresAlg to a ServiceError.
func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError_EncryptionEncRequiresAlg() {
	svcErr := (&applicationService{}).
		translateInboundClientError(context.Background(), inboundclient.ErrOAuthIDTokenEncryptionEncRequiresAlg)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
}

// TestTranslateIDTokenValidationError_EncryptionRequiresCertificate tests the translation of
// ErrOAuthIDTokenEncryptionRequiresCertificate to a ServiceError.
func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError_EncryptionRequiresCertificate() {
	svcErr := (&applicationService{}).translateInboundClientError(
		context.Background(), inboundclient.ErrOAuthIDTokenEncryptionRequiresCertificate)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
}

// TestTranslateIDTokenValidationError_JWKSURINotSSRFSafe tests the translation of
// ErrOAuthIDTokenJWKSURINotSSRFSafe to a ServiceError.
func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError_JWKSURINotSSRFSafe() {
	svcErr := (&applicationService{}).
		translateInboundClientError(context.Background(), inboundclient.ErrOAuthIDTokenJWKSURINotSSRFSafe)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
	assert.Equal(suite.T(),
		"error.applicationservice.idtoken_jwks_uri_not_ssrf_safe_description",
		svcErr.ErrorDescription.Key,
	)
}

// ----- translateInboundClientFKError: FlowMismatchError branch -----

func (suite *ServiceTestSuite) TestTranslateInboundClientFKError_FlowMismatchProducesParametricError() {
	err := &inboundclient.FlowMismatchError{
		SourceFlowType: providers.FlowTypeAuthentication,
		FlowType:       providers.FlowTypeRegistration,
	}
	svcErr := translateInboundClientFKError(err)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorApplicationFlowMismatch.Code, svcErr.Code)
	assert.Equal(suite.T(), "authentication", svcErr.ErrorDescription.Params["sourceFlowType"])
	assert.Equal(suite.T(), "registration", svcErr.ErrorDescription.Params["flowType"])
}

func (suite *ServiceTestSuite) TestTranslateInboundClientFKError_InvalidCIBAFlow() {
	svcErr := translateInboundClientFKError(inboundclient.ErrFKInvalidCIBAFlow)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), errInvalidCIBAFlowID.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestTranslateInboundClientFKError_CIBAFlowRequired() {
	svcErr := translateInboundClientFKError(inboundclient.ErrFKCIBAFlowRequired)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), errCIBAFlowRequired.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestTranslateInboundClientFKError_UnknownReturnsNil() {
	svcErr := translateInboundClientFKError(errors.New("something else"))
	assert.Nil(suite.T(), svcErr)
}

// ----- applicationService.ValidateReferenceUpdate -----

func (suite *ServiceTestSuite) TestValidateReferenceUpdate_NonFlowResourceIsNoOp() {
	svc, _ := suite.setupTestService()
	svcErr := svc.ValidateReferenceUpdate(context.Background(), resourcedependency.ResourceTypeTheme, "t1")
	assert.Nil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateReferenceUpdate_GetEntityIDsErrorMapsToInternal() {
	svc, mockStore := suite.setupTestService()
	mockStore.EXPECT().GetEntityIDsByReference(
		mock.Anything, resourcedependency.ResourceTypeFlow, "flow-1",
		serverconst.MaxCompositeStoreRecords, 0,
	).Return(nil, 0, errors.New("db failure"))
	svcErr := svc.ValidateReferenceUpdate(context.Background(), resourcedependency.ResourceTypeFlow, "flow-1")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateReferenceUpdate_NoReferencingAppsReturnsNil() {
	svc, mockStore := suite.setupTestService()
	mockStore.EXPECT().GetEntityIDsByReference(
		mock.Anything, resourcedependency.ResourceTypeFlow, "flow-1",
		serverconst.MaxCompositeStoreRecords, 0,
	).Return([]string{}, 0, nil)
	svcErr := svc.ValidateReferenceUpdate(context.Background(), resourcedependency.ResourceTypeFlow, "flow-1")
	assert.Nil(suite.T(), svcErr)
}

func (suite *ServiceTestSuite) TestValidateReferenceUpdate_RevalidateFlowMismatchTranslated() {
	svc, mockStore := suite.setupTestService()
	mockStore.EXPECT().GetEntityIDsByReference(
		mock.Anything, resourcedependency.ResourceTypeFlow, "flow-1",
		serverconst.MaxCompositeStoreRecords, 0,
	).Return([]string{"app-1"}, 1, nil)
	mockStore.EXPECT().RevalidateFKs(mock.Anything, "app-1").Return(&inboundclient.FlowMismatchError{
		SourceFlowType: providers.FlowTypeAuthentication,
		FlowType:       providers.FlowTypeRegistration,
	})
	svcErr := svc.ValidateReferenceUpdate(context.Background(), resourcedependency.ResourceTypeFlow, "flow-1")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorApplicationFlowMismatch.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateReferenceUpdate_RevalidateUnknownErrorMapsToInternal() {
	svc, mockStore := suite.setupTestService()
	mockStore.EXPECT().GetEntityIDsByReference(
		mock.Anything, resourcedependency.ResourceTypeFlow, "flow-1",
		serverconst.MaxCompositeStoreRecords, 0,
	).Return([]string{"app-1"}, 1, nil)
	mockStore.EXPECT().RevalidateFKs(mock.Anything, "app-1").Return(errors.New("unmapped"))
	svcErr := svc.ValidateReferenceUpdate(context.Background(), resourcedependency.ResourceTypeFlow, "flow-1")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateReferenceUpdate_AllRevalidationsSucceedReturnsNil() {
	svc, mockStore := suite.setupTestService()
	mockStore.EXPECT().GetEntityIDsByReference(
		mock.Anything, resourcedependency.ResourceTypeFlow, "flow-1",
		serverconst.MaxCompositeStoreRecords, 0,
	).Return([]string{"app-1", "app-2"}, 2, nil)
	mockStore.EXPECT().RevalidateFKs(mock.Anything, "app-1").Return(nil)
	mockStore.EXPECT().RevalidateFKs(mock.Anything, "app-2").Return(nil)
	svcErr := svc.ValidateReferenceUpdate(context.Background(), resourcedependency.ResourceTypeFlow, "flow-1")
	assert.Nil(suite.T(), svcErr)
}

var validAcrMapping = engineconfig.AuthClassConfig{
	Amrs: []string{"PWD", "OTP"},
	AcrAMR: map[string][]string{
		"urn:thunder:acr:password":       {"PWD"},
		"urn:thunder:acr:generated-code": {"OTP"},
	},
}

type AcrValidationTestSuite struct {
	suite.Suite
}

func TestAcrValidationTestSuite(t *testing.T) {
	suite.Run(t, new(AcrValidationTestSuite))
}

func (s *AcrValidationTestSuite) initRegistry(mapping engineconfig.AuthClassConfig) {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime("", &config.Config{
		OAuth: config.OAuthConfig{
			AuthClass: mapping,
		},
	}))
	s.T().Cleanup(config.ResetServerRuntime)
}

func (s *AcrValidationTestSuite) TestValidateAcrValues_EmptyList() {
	err := validateAcrValues(nil)
	s.Nil(err)

	err = validateAcrValues([]string{})
	s.Nil(err)
}

func (s *AcrValidationTestSuite) TestValidateAcrValues_AllValid() {
	s.initRegistry(validAcrMapping)

	err := validateAcrValues([]string{
		"urn:thunder:acr:password",
		"urn:thunder:acr:generated-code",
	})

	s.Nil(err)
}

func (s *AcrValidationTestSuite) TestValidateAcrValues_SingleValid() {
	s.initRegistry(validAcrMapping)

	err := validateAcrValues([]string{"urn:thunder:acr:password"})

	s.Nil(err)
}

func (s *AcrValidationTestSuite) TestValidateAcrValues_UnknownACR() {
	s.initRegistry(validAcrMapping)

	svcErr := validateAcrValues([]string{
		"urn:thunder:acr:password",
		"urn:thunder:acr:unknown-method",
	})

	s.NotNil(svcErr)
	s.Equal("APP-1033", svcErr.Code)
	s.Contains(svcErr.ErrorDescription.String(), "urn:thunder:acr:unknown-method")
}

func (s *AcrValidationTestSuite) TestValidateAcrValues_FirstEntryInvalid() {
	s.initRegistry(validAcrMapping)

	svcErr := validateAcrValues([]string{"totally-invalid-acr"})

	s.NotNil(svcErr)
	s.Equal("APP-1033", svcErr.Code)
	s.Contains(svcErr.ErrorDescription.String(), "totally-invalid-acr")
}

func (s *AcrValidationTestSuite) TestIsValidACR_KnownACR() {
	s.initRegistry(validAcrMapping)

	s.True(isValidACR("urn:thunder:acr:password"))
}

func (s *AcrValidationTestSuite) TestIsValidACR_UnknownACR() {
	s.initRegistry(validAcrMapping)

	s.False(isValidACR("urn:thunder:acr:unknown"))
}

func (s *AcrValidationTestSuite) TestIsValidACR_EmptyString() {
	s.initRegistry(validAcrMapping)

	s.False(isValidACR(""))
}

func (s *AcrValidationTestSuite) TestIsValidACR_AllMappedACRs() {
	s.initRegistry(validAcrMapping)

	knownACRs := []string{
		"urn:thunder:acr:password",
		"urn:thunder:acr:generated-code",
	}
	for _, acr := range knownACRs {
		s.True(isValidACR(acr), "expected ACR %q to be valid", acr)
	}
}

func (s *AcrValidationTestSuite) TestIsValidACR_EmptyMapping() {
	s.initRegistry(engineconfig.AuthClassConfig{})

	s.False(isValidACR("urn:thunder:acr:password"))
}

func (suite *ServiceTestSuite) TestTranslateOAuthValidationError() {
	cases := []struct {
		name        string
		err         error
		wantCode    string
		wantDescKey string
	}{
		{
			name:     "InvalidRedirectURI",
			err:      inboundclient.ErrOAuthInvalidRedirectURI,
			wantCode: ErrorInvalidRedirectURI.Code,
		},
		{
			name:        "RedirectURIFragmentNotAllowed",
			err:         inboundclient.ErrOAuthRedirectURIFragmentNotAllowed,
			wantCode:    ErrorInvalidRedirectURI.Code,
			wantDescKey: "error.applicationservice.redirect_uri_fragment_not_allowed_description",
		},
		{
			name:        "AuthCodeRequiresRedirectURIs",
			err:         inboundclient.ErrOAuthAuthCodeRequiresRedirectURIs,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.auth_code_requires_redirect_uris_description",
		},
		{
			name:        "InvalidGrantType",
			err:         inboundclient.ErrOAuthInvalidGrantType,
			wantCode:    ErrorInvalidGrantType.Code,
			wantDescKey: "error.applicationservice.invalid_grant_type_description",
		},
		{
			name:        "InvalidResponseType",
			err:         inboundclient.ErrOAuthInvalidResponseType,
			wantCode:    ErrorInvalidResponseType.Code,
			wantDescKey: "error.applicationservice.invalid_response_type_description",
		},
		{
			name:        "ClientCredentialsCannotUseResponseTypes",
			err:         inboundclient.ErrOAuthClientCredentialsCannotUseResponseTypes,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.client_credentials_cannot_use_response_types_description",
		},
		{
			name:        "AuthCodeRequiresCodeResponseType",
			err:         inboundclient.ErrOAuthAuthCodeRequiresCodeResponseType,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.auth_code_requires_code_response_type_description",
		},
		{
			name:        "RefreshTokenRequiresTokenIssuingGrant",
			err:         inboundclient.ErrOAuthRefreshTokenRequiresTokenIssuingGrant,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.refresh_token_requires_token_issuing_grant_description",
		},
		{
			name:        "PKCERequiresAuthCode",
			err:         inboundclient.ErrOAuthPKCERequiresAuthCode,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.pkce_requires_authorization_code_description",
		},
		{
			name:        "ResponseTypesRequireAuthCode",
			err:         inboundclient.ErrOAuthResponseTypesRequireAuthCode,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.response_types_require_authorization_code_description",
		},
		{
			name:        "InvalidTokenEndpointAuthMethod",
			err:         inboundclient.ErrOAuthInvalidTokenEndpointAuthMethod,
			wantCode:    ErrorInvalidTokenEndpointAuthMethod.Code,
			wantDescKey: "error.applicationservice.invalid_token_endpoint_auth_method_description",
		},
		{
			name:        "PrivateKeyJWTRequiresCertificate",
			err:         inboundclient.ErrOAuthPrivateKeyJWTRequiresCertificate,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.private_key_jwt_requires_certificate_description",
		},
		{
			name:        "CertificateRequiresClientID",
			err:         inboundclient.ErrOAuthCertificateRequiresClientID,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.certificate_requires_client_id_description",
		},
		{
			name:        "PrivateKeyJWTCannotHaveClientSecret",
			err:         inboundclient.ErrOAuthPrivateKeyJWTCannotHaveClientSecret,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.private_key_jwt_cannot_have_client_secret_description",
		},
		{
			name:        "NoneAuthRequiresPublicClient",
			err:         inboundclient.ErrOAuthNoneAuthRequiresPublicClient,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.none_auth_method_requires_public_client_description",
		},
		{
			name:        "NoneAuthCannotHaveSecret",
			err:         inboundclient.ErrOAuthNoneAuthCannotHaveSecret,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.none_auth_method_cannot_have_secret_description",
		},
		{
			name:        "ClientCredentialsCannotUseNoneAuth",
			err:         inboundclient.ErrOAuthClientCredentialsCannotUseNoneAuth,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.client_credentials_cannot_use_none_auth_description",
		},
		{
			name:        "ClientJWTBearerCannotUseNoneAuth",
			err:         inboundclient.ErrOAuthClientJWTBearerCannotUseNoneAuth,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.jwt_bearer_cannot_use_none_auth_description",
		},
		{
			name:        "ClientCIBACannotUseNoneAuth",
			err:         inboundclient.ErrOAuthClientCIBACannotUseNoneAuth,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.ciba_cannot_use_none_auth_description",
		},
		{
			name:        "ClientIDJAGCannotUseNoneAuth",
			err:         inboundclient.ErrOAuthClientIDJAGCannotUseNoneAuth,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.idjag_cannot_use_none_auth_description",
		},
		{
			name:        "ClientIDJAGRequiresTokenExchange",
			err:         inboundclient.ErrOAuthClientIDJAGRequiresTokenExchange,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.idjag_requires_token_exchange_description",
		},
		{
			name:        "ClientIDJAGRequiresAllowedAudience",
			err:         inboundclient.ErrOAuthClientIDJAGRequiresAllowedAudience,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.idjag_requires_allowed_audience_description",
		},
		{
			name:        "PublicClientMustUseNoneAuth",
			err:         inboundclient.ErrOAuthPublicClientMustUseNoneAuth,
			wantCode:    ErrorInvalidPublicClientConfiguration.Code,
			wantDescKey: "error.applicationservice.public_client_must_use_none_auth_description",
		},
		{
			name:        "PublicClientMustHavePKCE",
			err:         inboundclient.ErrOAuthPublicClientMustHavePKCE,
			wantCode:    ErrorInvalidPublicClientConfiguration.Code,
			wantDescKey: "error.applicationservice.public_client_must_have_pkce_description",
		},
		{
			name:        "InvalidBackchannelLogoutURI",
			err:         inboundclient.ErrOAuthInvalidBackchannelLogoutURI,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.invalid_backchannel_logout_uri_description",
		},
		{
			name:        "BackchannelLogoutURIRequiresHTTPS",
			err:         inboundclient.ErrOAuthBackchannelLogoutURIRequiresHTTPS,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.backchannel_logout_uri_requires_https_description",
		},
		{
			name:        "BackchannelLogoutURIPrivateHost",
			err:         inboundclient.ErrOAuthBackchannelLogoutURIPrivateHost,
			wantCode:    ErrorInvalidOAuthConfiguration.Code,
			wantDescKey: "error.applicationservice.backchannel_logout_uri_private_host_description",
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svcErr := translateOAuthValidationError(tc.err)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
			if tc.wantDescKey != "" {
				suite.Equal(tc.wantDescKey, svcErr.ErrorDescription.Key)
			}
		})
	}
	suite.Nil(translateOAuthValidationError(errors.New("unknown")))
}

func (suite *ServiceTestSuite) TestTranslateUserInfoValidationError() {
	cases := []struct {
		name        string
		err         error
		wantDescKey string
	}{
		{
			name:        "UnsupportedSigningAlg",
			err:         inboundclient.ErrOAuthUserInfoUnsupportedSigningAlg,
			wantDescKey: "error.applicationservice.userinfo_unsupported_signing_alg_description",
		},
		{
			name:        "UnsupportedEncryptionAlg",
			err:         inboundclient.ErrOAuthUserInfoUnsupportedEncryptionAlg,
			wantDescKey: "error.applicationservice.userinfo_unsupported_encryption_alg_description",
		},
		{
			name:        "UnsupportedEncryptionEnc",
			err:         inboundclient.ErrOAuthUserInfoUnsupportedEncryptionEnc,
			wantDescKey: "error.applicationservice.userinfo_unsupported_encryption_enc_description",
		},
		{
			name:        "EncryptionAlgRequiresEnc",
			err:         inboundclient.ErrOAuthUserInfoEncryptionAlgRequiresEnc,
			wantDescKey: "error.applicationservice.userinfo_encryption_alg_requires_enc_description",
		},
		{
			name:        "EncryptionEncRequiresAlg",
			err:         inboundclient.ErrOAuthUserInfoEncryptionEncRequiresAlg,
			wantDescKey: "error.applicationservice.userinfo_encryption_enc_requires_alg_description",
		},
		{
			name:        "EncryptionRequiresCertificate",
			err:         inboundclient.ErrOAuthUserInfoEncryptionRequiresCertificate,
			wantDescKey: "error.applicationservice.userinfo_encryption_requires_certificate_description",
		},
		{
			name:        "JWKSURINotSSRFSafe",
			err:         inboundclient.ErrOAuthUserInfoJWKSURINotSSRFSafe,
			wantDescKey: "error.applicationservice.userinfo_jwks_uri_not_ssrf_safe_description",
		},
		{
			name:        "UnsupportedResponseType",
			err:         inboundclient.ErrOAuthUserInfoUnsupportedResponseType,
			wantDescKey: "error.applicationservice.userinfo_unsupported_response_type_description",
		},
		{
			name:        "JWERequiresEncryption",
			err:         inboundclient.ErrOAuthUserInfoJWERequiresEncryption,
			wantDescKey: "error.applicationservice.userinfo_jwe_requires_encryption_description",
		},
		{
			name:        "NestedJWTRequiresAll",
			err:         inboundclient.ErrOAuthUserInfoNestedJWTRequiresAll,
			wantDescKey: "error.applicationservice.userinfo_nested_jwt_requires_all_description",
		},
		{
			name:        "AlgRequiresResponseType",
			err:         inboundclient.ErrOAuthUserInfoAlgRequiresResponseType,
			wantDescKey: "error.applicationservice.userinfo_alg_requires_response_type_description",
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svcErr := translateUserInfoValidationError(tc.err)
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
			suite.Equal(tc.wantDescKey, svcErr.ErrorDescription.Key)
		})
	}
	suite.Nil(translateUserInfoValidationError(errors.New("unknown")))
}

func (suite *ServiceTestSuite) TestTranslateIDTokenValidationError() {
	cases := []struct {
		name        string
		err         error
		wantDescKey string
	}{
		{
			name:        "UnsupportedSigningAlg",
			err:         inboundclient.ErrOAuthIDTokenUnsupportedSigningAlg,
			wantDescKey: "error.applicationservice.idtoken_unsupported_signing_alg_description",
		},
		{
			name:        "EncryptionFieldsNotAllowed",
			err:         inboundclient.ErrOAuthIDTokenEncryptionFieldsNotAllowed,
			wantDescKey: "error.applicationservice.idtoken_encryption_fields_not_allowed_description",
		},
		{
			name:        "UnsupportedResponseType",
			err:         inboundclient.ErrOAuthIDTokenUnsupportedResponseType,
			wantDescKey: "error.applicationservice.idtoken_unsupported_response_type_description",
		},
		{
			name:        "UnsupportedEncryptionAlg",
			err:         inboundclient.ErrOAuthIDTokenUnsupportedEncryptionAlg,
			wantDescKey: "error.applicationservice.idtoken_unsupported_encryption_alg_description",
		},
		{
			name:        "UnsupportedEncryptionEnc",
			err:         inboundclient.ErrOAuthIDTokenUnsupportedEncryptionEnc,
			wantDescKey: "error.applicationservice.idtoken_unsupported_encryption_enc_description",
		},
		{
			name:        "EncryptionAlgRequiresEnc",
			err:         inboundclient.ErrOAuthIDTokenEncryptionAlgRequiresEnc,
			wantDescKey: "error.applicationservice.idtoken_encryption_alg_requires_enc_description",
		},
		{
			name:        "EncryptionEncRequiresAlg",
			err:         inboundclient.ErrOAuthIDTokenEncryptionEncRequiresAlg,
			wantDescKey: "error.applicationservice.idtoken_encryption_enc_requires_alg_description",
		},
		{
			name:        "EncryptionRequiresCertificate",
			err:         inboundclient.ErrOAuthIDTokenEncryptionRequiresCertificate,
			wantDescKey: "error.applicationservice.idtoken_encryption_requires_certificate_description",
		},
		{
			name:        "JWKSURINotSSRFSafe",
			err:         inboundclient.ErrOAuthIDTokenJWKSURINotSSRFSafe,
			wantDescKey: "error.applicationservice.idtoken_jwks_uri_not_ssrf_safe_description",
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svcErr := translateIDTokenValidationError(tc.err)
			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
			suite.Equal(tc.wantDescKey, svcErr.ErrorDescription.Key)
		})
	}
	suite.Nil(translateIDTokenValidationError(errors.New("unknown")))
}

func (suite *ServiceTestSuite) TestTranslateInboundClientFKError() {
	cases := []struct {
		name     string
		err      error
		wantCode string
	}{
		{
			name:     "DeviceGrantFlowRequired",
			err:      inboundclient.ErrFKDeviceGrantFlowRequired,
			wantCode: ErrorDeviceGrantFlowRequired.Code,
		},
		{
			name:     "InvalidDeviceGrantFlow",
			err:      inboundclient.ErrFKInvalidDeviceGrantFlow,
			wantCode: ErrorInvalidDeviceGrantFlowID.Code,
		},
		{
			name:     "InvalidAuthFlow",
			err:      inboundclient.ErrFKInvalidAuthFlow,
			wantCode: ErrorInvalidAuthFlowID.Code,
		},
		{
			name:     "InvalidRegistrationFlow",
			err:      inboundclient.ErrFKInvalidRegistrationFlow,
			wantCode: ErrorInvalidRegistrationFlowID.Code,
		},
		{
			name:     "FlowDefinitionRetrievalFailed",
			err:      inboundclient.ErrFKFlowDefinitionRetrievalFailed,
			wantCode: ErrorWhileRetrievingFlowDefinition.Code,
		},
		{
			name:     "FlowServerError",
			err:      inboundclient.ErrFKFlowServerError,
			wantCode: tidcommon.InternalServerError.Code,
		},
		{
			name:     "ThemeNotFound",
			err:      inboundclient.ErrFKThemeNotFound,
			wantCode: ErrorThemeNotFound.Code,
		},
		{
			name:     "LayoutNotFound",
			err:      inboundclient.ErrFKLayoutNotFound,
			wantCode: ErrorLayoutNotFound.Code,
		},
		{
			name:     "InvalidUserType",
			err:      inboundclient.ErrFKInvalidUserType,
			wantCode: ErrorInvalidUserType.Code,
		},
		{
			name:     "InvalidAgentType",
			err:      inboundclient.ErrFKInvalidAgentType,
			wantCode: ErrorInvalidAgentType.Code,
		},
		{
			name:     "AnyAgentTypeNotAlone",
			err:      inboundclient.ErrFKAnyAgentTypeNotAlone,
			wantCode: ErrorAnyAgentTypeNotAlone.Code,
		},
		{
			name:     "UserSchemaLookupFailed",
			err:      inboundclient.ErrUserSchemaLookupFailed,
			wantCode: tidcommon.InternalServerError.Code,
		},
		{
			name:     "InvalidUserAttribute",
			err:      inboundclient.ErrInvalidUserAttribute,
			wantCode: ErrorInvalidUserAttribute.Code,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svcErr := translateInboundClientFKError(tc.err)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
		})
	}
	suite.Nil(translateInboundClientFKError(errors.New("unknown")))
}

func (suite *ServiceTestSuite) TestTranslateCertValidationError() {
	cases := []struct {
		name     string
		err      error
		wantCode string
	}{
		{
			name:     "ValueRequired",
			err:      inboundclient.ErrCertValueRequired,
			wantCode: ErrorInvalidCertificateValue.Code,
		},
		{
			name:     "InvalidJWKSURI",
			err:      inboundclient.ErrCertInvalidJWKSURI,
			wantCode: ErrorInvalidJWKSURI.Code,
		},
		{
			name:     "InvalidType",
			err:      inboundclient.ErrCertInvalidType,
			wantCode: ErrorInvalidCertificateType.Code,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svcErr := translateCertValidationError(tc.err)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
		})
	}
	suite.Nil(translateCertValidationError(errors.New("unknown")))
}

// ----- validateApplicationFields handle resolution -----

func (suite *ServiceTestSuite) TestValidateApplicationFields_OUHandleResolved() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
	}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	ouMock := service.ouService.(*oumock.OrganizationUnitServiceInterfaceMock)
	ouMock.On("GetOrganizationUnitByPath", mock.Anything, "default").
		Return(ou.OrganizationUnit{ID: testOUID}, nil).Once()

	app := &model.ApplicationDTO{
		Name:     "test-app",
		OUHandle: "default",
	}

	mockStore.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)

	svcErr := service.validateApplicationFields(context.Background(), app)

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), testOUID, app.OUID)
}

func (suite *ServiceTestSuite) TestValidateApplicationFields_OUHandleNotFound() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
	}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	ouMock := service.ouService.(*oumock.OrganizationUnitServiceInterfaceMock)
	ouMock.On("GetOrganizationUnitByPath", mock.Anything, "bad-handle").
		Return(ou.OrganizationUnit{}, &tidcommon.ServiceError{Code: "OUS-4004"}).Once()

	app := &model.ApplicationDTO{
		Name:     "test-app",
		OUHandle: "bad-handle",
	}

	svcErr := service.validateApplicationFields(context.Background(), app)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidRequestFormat.Code, svcErr.Code)
}

// TestValidateApplicationFields_OUIDWinsWhenBothProvided verifies that when both ou_id and
// ou_handle are supplied, ou_id wins and no handle resolution is attempted (the absence of a
// GetOrganizationUnitByPath mock expectation asserts that). This covers the WARN-on-collision
// branch in validateApplicationFields.
func (suite *ServiceTestSuite) TestValidateApplicationFields_OUIDWinsWhenBothProvided() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
	}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name:     "test-app",
		OUID:     testOUID,
		OUHandle: "some-handle",
	}

	svcErr := service.validateApplicationFields(context.Background(), app)

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), testOUID, app.OUID)

	ouMock := service.ouService.(*oumock.OrganizationUnitServiceInterfaceMock)
	ouMock.AssertNotCalled(suite.T(), "GetOrganizationUnitByPath", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestValidateApplicationFields_ProjectResolved() {
	for name, tc := range map[string]struct {
		app      *model.ApplicationDTO
		callerOU string
		ouID     string
	}{
		"no organization unit": {
			app:  &model.ApplicationDTO{Name: "test-app", ProjectID: testProjectID},
			ouID: testSystemOU,
		},
		"no organization unit from a caller in one": {
			app:      &model.ApplicationDTO{Name: "test-app", ProjectID: testProjectID},
			callerOU: "caller-ou",
			ouID:     testSystemOU,
		},
		"an organization unit ID": {
			app:  &model.ApplicationDTO{Name: "test-app", ProjectID: testProjectID, OUID: "child-ou"},
			ouID: "child-ou",
		},
		"an organization unit handle": {
			app:  &model.ApplicationDTO{Name: "test-app", ProjectID: testProjectID, OUHandle: "child"},
			ouID: "child-ou",
		},
	} {
		suite.Run(name, func() {
			service, _ := suite.setupTestService()
			resolver := newProjectOUValidatorMock(suite.T())
			resolver.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, tc.ouID,
				security.ResourceTypeApplication).Return(nil).Once()
			service.projectValidator = resolver
			service.ouService.(*oumock.OrganizationUnitServiceInterfaceMock).
				On("GetOrganizationUnitByPath", mock.Anything, "child").
				Return(ou.OrganizationUnit{ID: "child-ou"}, nil).Maybe()

			ctx := security.WithSecurityContextTest(context.Background(),
				security.NewSecurityContextForTest("admin-1", tc.callerOU, "", nil, nil))

			svcErr := service.validateApplicationFields(ctx, tc.app)

			assert.Nil(suite.T(), svcErr)
			assert.Equal(suite.T(), tc.ouID, tc.app.OUID)
		})
	}
}

func (suite *ServiceTestSuite) TestValidateApplicationFields_DefaultOU() {
	for name, callerOU := range map[string]string{
		"a caller without an organization unit": "",
		"a caller with an organization unit":    "caller-ou",
	} {
		suite.Run(name, func() {
			service, _ := suite.setupTestService()
			ctx := security.WithSecurityContextTest(context.Background(),
				security.NewSecurityContextForTest("admin-1", callerOU, "", nil, nil))
			app := &model.ApplicationDTO{Name: "test-app"}

			svcErr := service.validateApplicationFields(ctx, app)

			assert.Nil(suite.T(), svcErr)
			assert.Equal(suite.T(), testSystemOU, app.OUID)
		})
	}
}

func (suite *ServiceTestSuite) TestCheckProjectGiven() {
	for name, tc := range map[string]struct {
		projectID       string
		projectRequired bool
		expected        *tidcommon.ServiceError
	}{
		"a project":           {projectID: testProjectID, projectRequired: true},
		"no project required": {},
		"a missing project":   {projectRequired: true, expected: &ErrorProjectRequired},
	} {
		suite.Run(name, func() {
			service, _ := suite.setupTestService()
			service.projectRequired = tc.projectRequired

			assert.Equal(suite.T(), tc.expected, service.checkProjectGiven(tc.projectID))
		})
	}
}

func (suite *ServiceTestSuite) TestCreateApplication_ProjectRequired() {
	suite.withServerRuntime()
	service, _ := suite.setupTestService()
	service.projectValidator = newProjectOUValidatorMock(suite.T())
	service.projectRequired = true

	_, svcErr := service.createApplication(context.Background(), &model.ApplicationDTO{Name: "test-app"})

	assert.Equal(suite.T(), &ErrorProjectRequired, svcErr)
}

// A system organization unit that is not configured or does not exist is a server error when the
// application defaults to it.
func (suite *ServiceTestSuite) TestValidateApplicationFields_NoSystemOU() {
	service, _ := suite.setupTestService()
	ouService := oumock.NewOrganizationUnitServiceInterfaceMock(suite.T())
	ouService.On("GetSystemOUID", mock.Anything).Return("", &tidcommon.InternalServerError)
	service.ouService = ouService

	svcErr := service.validateApplicationFields(context.Background(), &model.ApplicationDTO{Name: "test-app"})

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// withServerRuntime loads a server runtime with the default configuration.
func (suite *ServiceTestSuite) withServerRuntime() {
	cfg := &config.Config{}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", cfg))
	suite.T().Cleanup(config.ResetServerRuntime)
}

func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_KeepsOUWhenOmitted() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()
	// The application stays in its project and organization unit, so the project is not checked again.
	service.projectValidator = newProjectOUValidatorMock(suite.T())

	existingApp := &model.ApplicationProcessedDTO{
		ID:        testServiceAppID,
		Name:      "Test App",
		OUID:      "child-ou",
		ProjectID: testProjectID,
	}
	app := &model.ApplicationDTO{Name: "Test App", ProjectID: testProjectID}

	mockLoadFullApplication(mockStore, service, existingApp)

	_, _, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "child-ou", app.OUID)
}

func (suite *ServiceTestSuite) TestValidateApplicationFields_ProjectWithoutProjectService() {
	for name, tc := range map[string]struct {
		ouID     string
		expected string
	}{
		"no organization unit": {expected: testSystemOU},
		"an organization unit": {ouID: "child-ou", expected: "child-ou"},
	} {
		suite.Run(name, func() {
			service, _ := suite.setupTestService()
			service.projectValidator = nil
			app := &model.ApplicationDTO{Name: "test-app", ProjectID: testProjectID, OUID: tc.ouID}

			svcErr := service.validateApplicationFields(context.Background(), app)

			assert.Nil(suite.T(), svcErr)
			assert.Equal(suite.T(), tc.expected, app.OUID)
			assert.Equal(suite.T(), testProjectID, app.ProjectID)
		})
	}
}

func (suite *ServiceTestSuite) TestValidateApplicationFields_ProjectNotResolved() {
	for name, tc := range map[string]struct {
		resolver func() projectOUValidator
		expected *tidcommon.ServiceError
	}{
		"an unknown project": {
			resolver: suite.projectValidatorReturning(&project.ErrorProjectNotFound),
			expected: &ErrorInvalidProject,
		},
		"an organization unit outside the project": {
			resolver: suite.projectValidatorReturning(&project.ErrorOUNotInProject),
			expected: &ErrorOUNotInProject,
		},
		"a project that does not manage applications": {
			resolver: suite.projectValidatorReturning(&projectscope.ErrorTypeNotManaged),
			expected: &projectscope.ErrorTypeNotManaged,
		},
		"a lookup failure": {
			resolver: suite.projectValidatorReturning(&tidcommon.InternalServerError),
			expected: &tidcommon.InternalServerError,
		},
	} {
		suite.Run(name, func() {
			service, _ := suite.setupTestService()
			service.projectValidator = tc.resolver()
			app := &model.ApplicationDTO{Name: "test-app", ProjectID: testProjectID, OUID: "child-ou"}

			svcErr := service.validateApplicationFields(context.Background(), app)

			assert.Equal(suite.T(), tc.expected, svcErr)
			assert.Equal(suite.T(), "child-ou", app.OUID)
		})
	}
}

func (suite *ServiceTestSuite) TestValidateApplicationFields_FlowHandleResolutionError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: false},
	}
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	// Remove the permissive ResolveInboundAuthProfileHandles mock and register an error one
	for i, c := range mockStore.ExpectedCalls {
		if c.Method == "ResolveInboundAuthProfileHandles" {
			mockStore.ExpectedCalls = append(mockStore.ExpectedCalls[:i], mockStore.ExpectedCalls[i+1:]...)
			break
		}
	}
	mockStore.On("ResolveInboundAuthProfileHandles", mock.Anything, mock.Anything).
		Return(inboundclient.ErrFKInvalidAuthFlow).Once()

	app := &model.ApplicationDTO{
		Name: "test-app",
		OUID: testOUID,
	}

	svcErr := service.validateApplicationFields(context.Background(), app)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorInvalidRequestFormat.Code, svcErr.Code)
}

// --- GetResourceDependencies tests ---

func (suite *ServiceTestSuite) TestGetResourceDependencies_UnknownResourceType() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, "unknown", "id-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{}, 0, nil)

	result, err := service.GetResourceDependencies(context.Background(), "unknown", "id-1")
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_InboundClientError() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return(nil, 0, errors.New("store error"))

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.Nil(suite.T(), result)
	assert.Error(suite.T(), err)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_EmptyIDs() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{}, 0, nil)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_EntityProviderError() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"app-1"}, 1, nil)

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntitiesByIDs")
	epErr := entity.ErrEntityNotFound
=======
	ep := resetEntityProviderMethod(service, "GetEntitiesByIDs")
	epErr := entityprovider.NewEntityProviderError(entityprovider.ErrorCodeEntityNotFound, "error", "")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntitiesByIDs", mock.Anything, []string{"app-1"}).Return([]providers.Entity{}, epErr)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.Nil(suite.T(), result)
	assert.Error(suite.T(), err)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_Success() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"app-1", "app-2"}, 2, nil)

	sysAttrs1, _ := json.Marshal(map[string]interface{}{"name": "Portal App"})
	sysAttrs2, _ := json.Marshal(map[string]interface{}{"name": "Admin App"})
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntitiesByIDs")
=======
	ep := resetEntityProviderMethod(service, "GetEntitiesByIDs")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntitiesByIDs", mock.Anything, []string{"app-1", "app-2"}).Return([]providers.Entity{
		{ID: "app-1", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs1},
		{ID: "app-2", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs2},
	}, nil)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), result, 2)
	assert.Equal(suite.T(), resourcedependency.ResourceTypeApplication, result[0].ResourceType)
	assert.Equal(suite.T(), resourcedependency.BehaviorFallback, result[0].BehaviorOnDelete)
	assert.Equal(suite.T(), "app-1", result[0].ID)
	assert.Equal(suite.T(), "Portal App", result[0].DisplayName)
	assert.Equal(suite.T(), "app-2", result[1].ID)
	assert.Equal(suite.T(), "Admin App", result[1].DisplayName)
}

// An application that allows an agent type blocks its deletion: the handle could otherwise be recreated
// in another organization unit and inherit the allowance.
func (suite *ServiceTestSuite) TestGetResourceDependencies_AllowedAgentTypeBlocksDelete() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeAgentType, "support-agents",
			serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"app-1"}, 1, nil)

	ep := resetEntityServiceMethod(service, "GetEntitiesByIDs")
	ep.On("GetEntitiesByIDs", mock.Anything, []string{"app-1"}).Return([]providers.Entity{
		{ID: "app-1", Category: providers.EntityCategoryApp},
	}, nil)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeAgentType, "support-agents")
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), result, 1)
	assert.Equal(suite.T(), resourcedependency.BehaviorRestrict, result[0].BehaviorOnDelete)
}

// Agents share the inbound-client store; the application provider must skip non-app entities.
func (suite *ServiceTestSuite) TestGetResourceDependencies_FiltersOutNonAppEntities() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"app-1", "agent-1"}, 2, nil)

	sysAttrs, _ := json.Marshal(map[string]interface{}{"name": "Portal App"})
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntitiesByIDs")
=======
	ep := resetEntityProviderMethod(service, "GetEntitiesByIDs")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntitiesByIDs", mock.Anything, []string{"app-1", "agent-1"}).Return([]providers.Entity{
		{ID: "app-1", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs},
		{ID: "agent-1", Category: providers.EntityCategoryAgent},
	}, nil)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), result, 1)
	assert.Equal(suite.T(), "app-1", result[0].ID)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_NoSystemAttributes() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"app-1"}, 1, nil)

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntitiesByIDs")
=======
	ep := resetEntityProviderMethod(service, "GetEntitiesByIDs")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntitiesByIDs", mock.Anything, []string{"app-1"}).Return([]providers.Entity{
		{ID: "app-1", Category: providers.EntityCategoryApp},
	}, nil)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), result, 1)
	assert.Equal(suite.T(), "app-1", result[0].ID)
	assert.Equal(suite.T(), "", result[0].DisplayName)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_SystemAttributesWithoutName() {
	service, mockStore := suite.setupTestService()
	mockStore.EXPECT().
		GetEntityIDsByReference(
			mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1", serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"app-1"}, 1, nil)

	sysAttrs, _ := json.Marshal(map[string]interface{}{"description": "some desc"})
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntitiesByIDs")
=======
	ep := resetEntityProviderMethod(service, "GetEntitiesByIDs")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntitiesByIDs", mock.Anything, []string{"app-1"}).Return([]providers.Entity{
		{ID: "app-1", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs},
	}, nil)

	result, err := service.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	require.Len(suite.T(), result, 1)
	assert.Equal(suite.T(), "", result[0].DisplayName)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_OUReportsOwnedApplications() {
	service, mockStore := suite.setupTestService()
	sysAttrs, _ := json.Marshal(map[string]interface{}{"name": "Portal App"})
	ep := resetEntityServiceMethod(service, "GetEntityListByOUIDs")
	ep.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryApp, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).Return([]providers.Entity{
		{ID: "app-1", Category: providers.EntityCategoryApp, SystemAttributes: sysAttrs},
		{ID: "app-2", Category: providers.EntityCategoryApp},
	}, nil)

	result, err := service.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), []resourcedependency.ResourceDependency{
		{
			ResourceType:     resourcedependency.ResourceTypeApplication,
			ID:               "app-1",
			DisplayName:      "Portal App",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		},
		{
			ResourceType:     resourcedependency.ResourceTypeApplication,
			ID:               "app-2",
			DisplayName:      "",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		},
	}, result)
	mockStore.AssertNotCalled(suite.T(), "GetEntityIDsByReference", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_OUWithoutApplications() {
	service, _ := suite.setupTestService()
	ep := resetEntityServiceMethod(service, "GetEntityListByOUIDs")
	ep.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryApp, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).Return([]providers.Entity{}, nil)

	result, err := service.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result)
}

func (suite *ServiceTestSuite) TestGetResourceDependencies_OUEntityServiceError() {
	service, _ := suite.setupTestService()
	ep := resetEntityServiceMethod(service, "GetEntityListByOUIDs")
	ep.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryApp, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).Return(nil, errors.New("store error"))

	result, err := service.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")

	assert.EqualError(suite.T(), err, "store error")
	assert.Nil(suite.T(), result)
}

func (suite *ServiceTestSuite) TestApplicationName() {
	withName, _ := json.Marshal(map[string]interface{}{"name": "Portal App"})
	withoutName, _ := json.Marshal(map[string]interface{}{"description": "some desc"})
	nonStringName, _ := json.Marshal(map[string]interface{}{"name": 42})

	testCases := []struct {
		name     string
		sysAttrs json.RawMessage
		expected string
	}{
		{name: "WithName", sysAttrs: withName, expected: "Portal App"},
		{name: "WithoutName", sysAttrs: withoutName, expected: ""},
		{name: "NonStringName", sysAttrs: nonStringName, expected: ""},
		{name: "NoSystemAttributes", sysAttrs: nil, expected: ""},
		{name: "MalformedSystemAttributes", sysAttrs: json.RawMessage("{"), expected: ""},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			assert.Equal(suite.T(), tc.expected, applicationName(providers.Entity{SystemAttributes: tc.sysAttrs}))
		})
	}
}

func (suite *ServiceTestSuite) TestCreateApplication_CreateInboundClientFailsAndCompensationFails() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	app := &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack,
		Name: "Test App",
		OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{
			AuthFlowID:         "edc013d0-e893-4dc0-990c-3e1d203e005b",
			RegistrationFlowID: "80024fb3-29ed-4c33-aa48-8aee5e96d522",
		},
	}

	mockStore.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(errors.New("internal server error"))

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, mock.Anything).
		Return(errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, mock.Anything).
		Return(entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "delete failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	result, svcErr := service.CreateApplication(context.Background(), app)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplication_TypeRequired() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
	}

	processed, inboundAuthConfig, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), processed)
	assert.Nil(suite.T(), inboundAuthConfig)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), &ErrorApplicationTypeRequired, svcErr)
}

func (suite *ServiceTestSuite) TestValidateApplication_InboundClientValidateError() {
	service, mockStore := suite.setupTestService()

	for i, c := range mockStore.ExpectedCalls {
		if c.Method == "Validate" {
			mockStore.ExpectedCalls = append(mockStore.ExpectedCalls[:i], mockStore.ExpectedCalls[i+1:]...)
			break
		}
	}
	mockStore.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("validation failed"))

	app := &model.ApplicationDTO{
		Name: "Test App",
		OUID: testOUID,
		Type: model.ApplicationTypeFullStack,
	}

	processed, inboundAuthConfig, svcErr := service.ValidateApplication(context.Background(), app)

	assert.Nil(suite.T(), processed)
	assert.Nil(suite.T(), inboundAuthConfig)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestGetApplicationList_CountError() {
	service, _ := suite.setupTestService()

<<<<<<< HEAD
	resetEntityServiceMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(0, errors.New("internal error"))
=======
	resetEntityProviderMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(0, entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "count failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	result, svcErr := service.GetApplicationList(context.Background(), nil)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestGetApplicationList_EntityWithoutInboundClient() {
	service, mockStore := suite.setupTestService()

	entities := []providers.Entity{
		{ID: "app1", Category: providers.EntityCategoryApp},
	}
<<<<<<< HEAD
	resetEntityServiceMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(1, nil)
	ep := resetEntityServiceMethod(service, "GetEntityList")
=======
	resetEntityProviderMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).
		Return(1, (*entityprovider.EntityProviderError)(nil))
	ep := resetEntityProviderMethod(service, "GetEntityList")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntityList", mock.Anything, providers.EntityCategoryApp,
		mock.AnythingOfType("int"), mock.AnythingOfType("int"), mock.Anything).
		Return(entities, nil)

	mockStore.On("GetInboundClientList", mock.Anything).
		Return([]inboundmodel.InboundClient{}, nil)

	result, svcErr := service.GetApplicationList(context.Background(), nil)

	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), result)
	assert.Equal(suite.T(), 0, result.Count)
}

func (suite *ServiceTestSuite) TestUpdateEntityDataForApplicationUpdate_UpdateSystemAttributesError() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{Name: "Test App", OUID: testOUID}

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "UpdateSystemAttributes")
	ep.On("UpdateSystemAttributes", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "UpdateSystemAttributes")
	ep.On("UpdateSystemAttributes", mock.Anything, mock.Anything, mock.Anything).
		Return(entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "update failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	svcErr := service.updateEntityDataForApplicationUpdate(context.Background(), testServiceAppID, app, nil, true)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestUpdateEntityDataForApplicationUpdate_FlowSecretUpdateError() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{Name: "Test App", OUID: testOUID, FlowSecret: "new-app-secret"}

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "UpdateSystemCredentials")
	ep.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "UpdateSystemCredentials")
	ep.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).
		Return(entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "update failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	svcErr := service.updateEntityDataForApplicationUpdate(context.Background(), testServiceAppID, app, nil, true)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// A public or redirect-based app is not eligible for an Flow Secret, so a supplied FlowSecret must
// be ignored on update and the credential store must not be touched for it.
func (suite *ServiceTestSuite) TestUpdateEntityDataForApplicationUpdate_NoFlowSecretRotationForRedirectClient() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{Name: "Test App", OUID: testOUID, FlowSecret: "new-app-secret"}
	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			ClientID:                testClientID,
			GrantTypes:              []providers.GrantType{providers.GrantTypeAuthorizationCode},
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
			PublicClient:            true,
		},
	}

	ep := service.entityService.(*entitymock.EntityServiceInterfaceMock)

	svcErr := service.updateEntityDataForApplicationUpdate(
		context.Background(), testServiceAppID, app, inboundAuthConfig, true)

	assert.Nil(suite.T(), svcErr)
	ep.AssertNotCalled(suite.T(), "UpdateSystemCredentials", mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestUpdateEntityDataForApplicationUpdate_UpdateCredentialsError() {
	service, _ := suite.setupTestService()

	app := &model.ApplicationDTO{Name: "Test App", OUID: testOUID}
	inboundAuthConfig := &providers.InboundAuthConfigWithSecret{
		OAuthConfig: &providers.OAuthConfigWithSecret{
			ClientID:                testClientID,
			ClientSecret:            "secret-value",
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		},
	}

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "UpdateSystemCredentials")
	ep.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "UpdateSystemCredentials")
	ep.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).
		Return(entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "update creds failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	svcErr := service.updateEntityDataForApplicationUpdate(
		context.Background(), testServiceAppID, app, inboundAuthConfig, true)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestDeleteApplication_DeleteEntityError() {
	testConfig := &config.Config{
		DeclarativeResources: config.DeclarativeResources{
			Enabled: false,
		},
	}
	config.ResetServerRuntime()
	err := config.InitializeServerRuntime("/tmp/test", testConfig)
	require.NoError(suite.T(), err)
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(nil)
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, testServiceAppID).
		Return(errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, testServiceAppID).
		Return(entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "delete failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestGetApplication_GetEntityError() {
	service, mockStore := suite.setupTestService()

	inboundClient := &inboundmodel.InboundClient{ID: testServiceAppID}
	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).Return(inboundClient, nil)

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntity")
	ep.On("GetEntity", mock.Anything, testServiceAppID).
		Return((*providers.Entity)(nil), errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
	ep.On("GetEntity", mock.Anything, testServiceAppID).
		Return((*providers.Entity)(nil), entityprovider.NewEntityProviderError(
			entityprovider.ErrorCodeSystemError, "get failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	result, svcErr := service.getApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestGetApplication_GetOAuthProfileError() {
	service, mockStore := suite.setupTestService()

	inboundClient := &inboundmodel.InboundClient{ID: testServiceAppID}
	mockStore.On("GetInboundClientByEntityID", mock.Anything, testServiceAppID).Return(inboundClient, nil)
	mockStore.On("GetOAuthProfileByEntityID", mock.Anything, testServiceAppID).
		Return((*providers.OAuthProfile)(nil), errors.New("oauth profile load failed"))

<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "GetEntity")
=======
	ep := resetEntityProviderMethod(service, "GetEntity")
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)
	ep.On("GetEntity", mock.Anything, testServiceAppID).
		Return(&providers.Entity{ID: testServiceAppID, Category: providers.EntityCategoryApp},
			nil)

	result, svcErr := service.getApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), result)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestDeleteLocalizedVariants_DeleteError() {
	service, _ := suite.setupTestService()

	i18nMock := mgtmock.NewI18nServiceInterfaceMock(suite.T())
	i18nMock.On("DeleteTranslationsByKey", mock.Anything, mock.Anything, mock.Anything).
		Return(&tidcommon.InternalServerError)
	service.i18nService = i18nMock

	svcErr := service.deleteLocalizedVariants(context.Background(), testServiceAppID)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestCleanupStaleI18nKeys_DeleteError() {
	service, _ := suite.setupTestService()

	i18nMock := mgtmock.NewI18nServiceInterfaceMock(suite.T())
	i18nMock.On("DeleteTranslationsByKey", mock.Anything, mock.Anything, mock.Anything).
		Return(&tidcommon.InternalServerError)
	service.i18nService = i18nMock

	existing := &model.ApplicationProcessedDTO{
		ID:   testServiceAppID,
		Name: AppI18nRef(testServiceAppID, "name"),
	}
	updated := &model.ApplicationDTO{
		Name: "Plain Name",
	}

	svcErr := service.cleanupStaleI18nKeys(context.Background(), testServiceAppID, existing, updated)

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *ServiceTestSuite) TestDeleteApplication_AbortedWhenCascadeFails() {
	service, mockStore := suite.setupTestService()
	service.SetDependencyRegistry(noopDepRegistry{cascadeErr: errors.New("cascade failed")})

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
	mockStore.AssertNotCalled(suite.T(), "DeleteInboundClient", mock.Anything, mock.Anything)
}

// TestDeleteApplication_EntityDeleteFailsAfterCascade verifies that when dependency cleanup
// succeeds but the later entity delete fails, the service surfaces an error while the dependents
// have already been removed (partial-state, retriable).
func (suite *ServiceTestSuite) TestDeleteApplication_EntityDeleteFailsAfterCascade() {
	service, mockStore := suite.setupTestService()
	cascadeCalls := 0
	service.SetDependencyRegistry(recordingDepRegistry{cascadeCalls: &cascadeCalls})

	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Return(nil)
<<<<<<< HEAD
	ep := resetEntityServiceMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, mock.Anything).Return(
		errors.New("internal error"))
=======
	ep := resetEntityProviderMethod(service, "DeleteEntity")
	ep.On("DeleteEntity", mock.Anything, mock.Anything).Return(
		entityprovider.NewEntityProviderError(entityprovider.ErrorCodeSystemError, "delete failed", ""))
>>>>>>> 13c9cd182 (Pass context through entity and actor providers)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
	// Dependents were removed even though the application delete did not complete.
	assert.Equal(suite.T(), 1, cascadeCalls)
	ep.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

// ----- syncPasskeyOriginsToCORS -----

func (suite *ServiceTestSuite) TestSyncPasskeyOriginsToCORS_NilService_Noop() {
	svc := &applicationService{serverConfigService: nil}
	// Should not panic when serverConfigService is nil
	svc.syncPasskeyOriginsToCORS(context.Background(), []string{"https://app.example.com"})
}

func (suite *ServiceTestSuite) TestSyncPasskeyOriginsToCORS_EmptyOrigins_Noop() {
	mockCfgSvc := serverconfigmock.NewServerConfigServiceMock(suite.T())
	svc := &applicationService{serverConfigService: mockCfgSvc}
	// No mock expectations — GetWritableConfig must not be called with empty input
	svc.syncPasskeyOriginsToCORS(context.Background(), nil)
	svc.syncPasskeyOriginsToCORS(context.Background(), []string{})
}

func (suite *ServiceTestSuite) TestSyncPasskeyOriginsToCORS_AddsNewOrigins() {
	mockCfgSvc := serverconfigmock.NewServerConfigServiceMock(suite.T())
	svc := &applicationService{
		serverConfigService: mockCfgSvc,
		logger:              log.GetLogger(),
	}

	existing := cors.OriginConfig{}
	mockCfgSvc.On("GetWritableConfig", mock.Anything, string(serverconfig.ConfigNameCORS)).
		Return(existing, (*tidcommon.ServiceError)(nil))

	// The write runs as an internal operation, so a data plane does not refuse it, and keeps the caller
	// the audit event names.
	var capturedRaw json.RawMessage
	mockCfgSvc.On("SetConfig", mock.MatchedBy(func(ctx context.Context) bool {
		return security.IsRuntimeContext(ctx) && security.GetSubject(ctx) == "admin-1"
	}), serverconfig.ConfigNameCORS, mock.MatchedBy(
		func(raw json.RawMessage) bool {
			capturedRaw = raw
			return true
		})).Return((*tidcommon.ServiceError)(nil))

	ctx := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin-1", "ou-1", "", nil, nil))
	svc.syncPasskeyOriginsToCORS(ctx, []string{"https://app.example.com"})

	var saved map[string]json.RawMessage
	require.NoError(suite.T(), json.Unmarshal(capturedRaw, &saved))
	var origins []string
	require.NoError(suite.T(), json.Unmarshal(saved["allowedOrigins"], &origins))
	assert.Contains(suite.T(), origins, "https://app.example.com")
}

func (suite *ServiceTestSuite) TestSyncPasskeyOriginsToCORS_SkipsDuplicates() {
	mockCfgSvc := serverconfigmock.NewServerConfigServiceMock(suite.T())
	svc := &applicationService{
		serverConfigService: mockCfgSvc,
		logger:              log.GetLogger(),
	}

	existing := cors.OriginConfig{}
	_ = json.Unmarshal([]byte(`{"allowedOrigins":["https://app.example.com"]}`), &existing)
	mockCfgSvc.On("GetWritableConfig", mock.Anything, string(serverconfig.ConfigNameCORS)).
		Return(existing, (*tidcommon.ServiceError)(nil))
	// SetConfig must NOT be called because nothing changed

	svc.syncPasskeyOriginsToCORS(context.Background(), []string{"https://app.example.com"})
}

func (suite *ServiceTestSuite) TestSyncPasskeyOriginsToCORS_SkipsInvalidOrigins() {
	mockCfgSvc := serverconfigmock.NewServerConfigServiceMock(suite.T())
	svc := &applicationService{
		serverConfigService: mockCfgSvc,
		logger:              log.GetLogger(),
	}

	invalidOrigins := []string{
		"",                           // empty
		"   ",                        // whitespace only
		"*",                          // bare wildcard
		"http://*.example.com",       // wildcard in hostname
		"null",                       // null origin
		"ftp://example.com",          // unsupported scheme
		"https://example.com/path",   // has path
		"https://example.com?q=1",    // has query
		"https://example.com#frag",   // has fragment
		"https://exam\tple.com",      // control character
		"https://user:pass@host.com", // userinfo
	}

	mockCfgSvc.On("GetWritableConfig", mock.Anything, string(serverconfig.ConfigNameCORS)).
		Return(cors.OriginConfig{}, (*tidcommon.ServiceError)(nil))
	// SetConfig must NOT be called because all origins are invalid

	svc.syncPasskeyOriginsToCORS(context.Background(), invalidOrigins)
}

// oauthClientWithValidity builds an OAuth client whose access and refresh token validity are set, so
// the deny-list row lifetime can be asserted against known numbers.
func oauthClientWithValidity(accessSeconds, refreshSeconds int64, allowRefresh bool) *providers.OAuthClient {
	client := &providers.OAuthClient{
		Token: &providers.OAuthTokenConfig{
			AccessToken: &providers.AccessTokenConfig{
				UserConfig: &providers.AccessTokenSubConfig{ValidityPeriod: accessSeconds},
			},
			RefreshToken: &providers.RefreshTokenConfig{ValidityPeriod: refreshSeconds},
		},
	}
	if allowRefresh {
		client.GrantTypes = []providers.GrantType{providers.GrantTypeRefreshToken}
	}
	return client
}

func appEntityWithClientID(clientID string) *providers.Entity {
	attrs, _ := json.Marshal(map[string]interface{}{fieldClientID: clientID})
	return &providers.Entity{Category: providers.EntityCategoryApp, SystemAttributes: attrs}
}

// newFlowTargetTestService builds an application service whose entity provider returns the given app
// entity, so the flow-facing validation paths can be exercised against a real client id.
func (suite *ServiceTestSuite) newFlowTargetTestService(entity *providers.Entity) (
	*applicationService, *inboundclientmock.InboundClientServiceInterfaceMock) {
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	var noEPErr error
	mockEntityService.On("GetEntityProfile", mock.Anything, mock.Anything).Maybe().Return(entity, noEPErr)
	mockEntityService.On("IsEntityDeclarative", mock.Anything, mock.Anything).Maybe().Return(false, noEPErr)
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		entityService:        mockEntityService,
		dependencyRegistry:   noopDepRegistry{},
		authzService:         allowAllAuthz(suite.T()),
		bus:                  discardingBus{},
	}
	return service, mockStore
}

// blockingDepRegistry reports one dependent that forbids deletion.
type blockingDepRegistry struct{}

func (blockingDepRegistry) RegisterProvider(resourcedependency.Provider) {}

func (blockingDepRegistry) GetDependencies(
	context.Context, string, string) (*resourcedependency.DependenciesResponse, error) {
	one := 1
	return &resourcedependency.DependenciesResponse{
		TotalResults: &one,
		Count:        1,
		Summary:      map[string]int{"agent": 1},
		Usages: []resourcedependency.ResourceDependency{
			{ResourceType: "agent", ID: "agent-1", BehaviorOnDelete: resourcedependency.BehaviorRestrict},
		},
	}, nil
}

func (blockingDepRegistry) CascadeDelete(context.Context, string, string) (int, error) {
	return 0, nil
}

func (blockingDepRegistry) SuspensionDependents(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (blockingDepRegistry) ValidateReferenceUpdate(
	context.Context, string, string) *tidcommon.ServiceError {
	return nil
}

func (blockingDepRegistry) HasDependenciesInOU(context.Context, string, string, string) (bool, error) {
	return false, nil
}

// unknownDepRegistry reports that dependency data is unavailable, which a nil TotalResults denotes.
type unknownDepRegistry struct{}

func (unknownDepRegistry) RegisterProvider(resourcedependency.Provider) {}

func (unknownDepRegistry) GetDependencies(
	context.Context, string, string) (*resourcedependency.DependenciesResponse, error) {
	return &resourcedependency.DependenciesResponse{}, nil
}

func (unknownDepRegistry) CascadeDelete(context.Context, string, string) (int, error) {
	return 0, nil
}

func (unknownDepRegistry) SuspensionDependents(context.Context, string, string) ([]string, error) {
	return nil, nil
}

func (unknownDepRegistry) ValidateReferenceUpdate(
	context.Context, string, string) *tidcommon.ServiceError {
	return nil
}

func (unknownDepRegistry) HasDependenciesInOU(context.Context, string, string, string) (bool, error) {
	return false, nil
}

// A dependent that forbids deletion must be refused in validation, before the flow revokes anything.
func (suite *ServiceTestSuite) TestValidateDeleteApplication_RefusesBlockingDependency() {
	service, _ := suite.newFlowTargetTestService(appEntityWithClientID("client-1"))
	service.dependencyRegistry = blockingDepRegistry{}

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), target)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), ErrorApplicationHasBlockingDependencies.Code, svcErr.Code)
}

// Unknown dependency data must fail closed: deleting on an unknown answer is what the check prevents.
func (suite *ServiceTestSuite) TestValidateDeleteApplication_RefusesWhenDependencyDataUnavailable() {
	service, _ := suite.newFlowTargetTestService(appEntityWithClientID("client-1"))
	service.dependencyRegistry = unknownDepRegistry{}

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), target)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// The deletion flow reads the client to revoke from this target, so validation must surface it rather
// than leaving the flow to rediscover it from the application it is about to delete.
func (suite *ServiceTestSuite) TestValidateDeleteApplication_ReturnsRevocationTarget() {
	service, mockStore := suite.newFlowTargetTestService(appEntityWithClientID("client-to-retire"))
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "client-to-retire").
		Return(nil, errors.New("client not configured in this case"))

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), "client-to-retire", target.ClientKey)
}

// An application with no OAuth component issues no artifacts. Validation must still pass, with an empty
// target, so the flow deletes it rather than refusing on an absent criterion.
func (suite *ServiceTestSuite) TestValidateDeleteApplication_NoClientIDYieldsEmptyTarget() {
	service, _ := suite.newFlowTargetTestService(&providers.Entity{Category: providers.EntityCategoryApp})

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), svcErr)
	assert.Empty(suite.T(), target.ClientKey)
}

// Every refusal must land in validation, before the flow has revoked anything.
func (suite *ServiceTestSuite) TestValidateDeleteApplication_RefusesDeclarativeResource() {
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	var noEPErr error
	mockEntityService.On("GetEntityProfile", mock.Anything, mock.Anything).
		Return(appEntityWithClientID("client-x"), noEPErr)
	mockEntityService.On("IsEntityDeclarative", mock.Anything, testServiceAppID).Return(true, noEPErr)
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		entityService:        mockEntityService,
		dependencyRegistry:   noopDepRegistry{},
		authzService:         allowAllAuthz(suite.T()),
	}

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), target)
	assert.Equal(suite.T(), ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

// A public client authenticates without a secret, so rotating one would write a credential that is
// never used while revoking artifacts that are still legitimate.
func (suite *ServiceTestSuite) TestValidateRegenerateClientSecret_RefusesPublicClient() {
	service, mockStore := suite.newFlowTargetTestService(appEntityWithClientID("public-client"))
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "public-client").
		Return(&providers.OAuthClient{PublicClient: true}, nil)

	svcErr := service.ValidateClientSecretRegeneration(context.Background(), testServiceAppID)

	assert.Equal(suite.T(), ErrorApplicationHasNoClientSecret.Code, svcErr.Code)
}

// An application with no OAuth component has no secret to rotate at all.
func (suite *ServiceTestSuite) TestValidateRegenerateClientSecret_RefusesApplicationWithoutClient() {
	service, _ := suite.newFlowTargetTestService(&providers.Entity{Category: providers.EntityCategoryApp})

	svcErr := service.ValidateClientSecretRegeneration(context.Background(), testServiceAppID)

	assert.Equal(suite.T(), ErrorApplicationHasNoClientSecret.Code, svcErr.Code)
}

// A secret-based client is rotatable, and the target names the client whose artifacts the flow revokes.
func (suite *ServiceTestSuite) TestValidateRegenerateClientSecret_ReturnsRevocationTarget() {
	service, mockStore := suite.newFlowTargetTestService(appEntityWithClientID("secret-client"))
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "secret-client").Return(
		&providers.OAuthClient{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
		}, nil)

	assert.Nil(suite.T(), service.ValidateClientSecretRegeneration(context.Background(), testServiceAppID))
}

// A revocation is sized from the client id recorded in the entity's attributes. When that blob cannot be
// read the id is unknown rather than absent, so the delete is refused instead of proceeding as though
// there were nothing to revoke.
func (suite *ServiceTestSuite) TestValidateDeleteApplication_RefusesUnreadableSystemAttributes() {
	service, _ := suite.newFlowTargetTestService(&providers.Entity{
		Category:         providers.EntityCategoryApp,
		SystemAttributes: []byte("not-json"),
	})

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), target)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateRegenerateClientSecret_RefusesUncoveredApplicationPermissions() {
	service, _ := suite.newFlowTargetTestService(appEntityWithClientID("client-1"))
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testServiceAppID).
		Return(&sysauthz.ErrorGrantNotPermitted).Once()
	service.authzService = authzMock

	svcErr := service.ValidateClientSecretRegeneration(context.Background(), testServiceAppID)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
}

func (suite *ServiceTestSuite) TestValidateDeleteApplication_RefusesUncoveredApplicationPermissions() {
	service, _ := suite.newFlowTargetTestService(appEntityWithClientID("client-1"))
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testServiceAppID).
		Return(&sysauthz.ErrorGrantNotPermitted).Once()
	service.authzService = authzMock

	target, svcErr := service.ValidateDeleteApplication(context.Background(), testServiceAppID)

	assert.Nil(suite.T(), target)
	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
}

// Any update can set a client secret, switch the authentication method or replace the certificate, so
// every update needs the caller to hold the application's permissions, not just a secret rotation.
func (suite *ServiceTestSuite) TestUpdateApplication_RefusesUncoveredApplicationPermissions() {
	service, mockStore := suite.setupTestService()
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testServiceAppID).
		Return(&sysauthz.ErrorGrantNotPermitted).Once()
	service.authzService = authzMock

	app, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, &model.ApplicationDTO{
		Name: "app",
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
			},
		}},
	})

	suite.Nil(app)
	suite.Require().NotNil(svcErr)
	suite.Equal(sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
	suite.Empty(mockStore.Calls)
}

// An unset token endpoint auth method defaults to client_secret_basic when the client is written, so such
// a client does hold a secret to rotate. Both paths read one predicate so they cannot disagree on it.
func (suite *ServiceTestSuite) TestValidateRegenerateClientSecret_AllowsUnspecifiedAuthMethod() {
	service, mockStore := suite.newFlowTargetTestService(appEntityWithClientID("unset-method-client"))
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "unset-method-client").
		Return(&providers.OAuthClient{}, nil)

	assert.Nil(suite.T(), service.ValidateClientSecretRegeneration(context.Background(), testServiceAppID))
}

// The rotation must be refused before anything is written when the application cannot be rotated,
// so a refusal never leaves a half-rotated credential behind.
func (suite *ServiceTestSuite) TestRegenerateClientSecret_RefusedBeforePersist() {
	service, _ := suite.newFlowTargetTestService(&providers.Entity{Category: providers.EntityCategoryApp})
	regeneratesThroughTheHolder(service, service.entityService.(*entitymock.EntityServiceInterfaceMock))

	secret, svcErr := regeneratedSecret(service.RegenerateClientSecret(
		context.Background(), testServiceAppID))

	assert.Empty(suite.T(), secret)
	assert.Equal(suite.T(), ErrorApplicationHasNoClientSecret.Code, svcErr.Code)
}

// The generated secret is the server's own and is returned exactly once, since no read path exposes it.
func (suite *ServiceTestSuite) TestRegenerateClientSecret_PersistsAndReturnsNewSecret() {
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockEntityService := entitymock.NewEntityServiceInterfaceMock(suite.T())
	var noEPErr error
	mockEntityService.On("GetEntityProfile", mock.Anything, mock.Anything).Return(
		appEntityWithClientID("secret-client"), noEPErr)
	mockEntityService.On("UpdateSystemCredentials", mock.Anything, testServiceAppID, mock.Anything).Return(noEPErr)
	mockEntityService.On("IsEntityDeclarative", mock.Anything, mock.Anything).Return(false, noEPErr)
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "secret-client").Return(
		&providers.OAuthClient{
			TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretPost,
		}, nil)
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		entityService:        mockEntityService,
		dependencyRegistry:   noopDepRegistry{},
		authzService:         allowAllAuthz(suite.T()),
		bus:                  discardingBus{},
	}
	regeneratesThroughTheHolder(service, mockEntityService)

	secret, svcErr := regeneratedSecret(service.RegenerateClientSecret(
		context.Background(), testServiceAppID))

	assert.Nil(suite.T(), svcErr)
	assert.Equal(suite.T(), testRegeneratedSecret, secret)
	mockEntityService.AssertExpectations(suite.T())
}

func (suite *ServiceTestSuite) TestApplicationClientID() {
	clientID, err := clientIDFromEntity(appEntityWithClientID("client-1"))
	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), "client-1", clientID)

	// An application that genuinely has no OAuth client reports an empty id and no error.
	for _, entity := range []*providers.Entity{nil, {}} {
		clientID, err = clientIDFromEntity(entity)
		assert.NoError(suite.T(), err)
		assert.Empty(suite.T(), clientID)
	}

	// An unreadable attribute blob must not degrade into "no client, nothing to revoke": that would
	// delete the application while its issued artifacts stay valid.
	clientID, err = clientIDFromEntity(&providers.Entity{SystemAttributes: []byte("not-json")})
	assert.Error(suite.T(), err)
	assert.Empty(suite.T(), clientID)

	clientID, err = clientIDFromEntity(&providers.Entity{SystemAttributes: []byte(`{"clientId": 42}`)})
	assert.Error(suite.T(), err)
	assert.Empty(suite.T(), clientID)
}

// artifactLifetimeResolverForTest wires the real lifetime computation, as the composition root does.
// It reads the server runtime, so it must be called after InitializeServerRuntime.
func artifactLifetimeResolverForTest() artifactLifetimeResolver {
	oauthCfg := oauthconfig.FromServerRuntime()
	return func(client *providers.OAuthClient) time.Duration {
		return tokenservice.ArtifactLifetime(oauthCfg, client)
	}
}

// The deny-list row must outlive the artifacts it denies. Token validity is per application and
// uncapped, so a row sized from the deployment default would go inert while this client's tokens are
// still valid: the row takes the client's own longest validity instead.
func (suite *ServiceTestSuite) TestResolveArtifactLifetime_TakesLongestValidity() {
	const refreshSeconds = int64(30 * 24 * 3600)
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "client-long-lived").
		Return(oauthClientWithValidity(3600, refreshSeconds, true), nil)
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()
	authCodeSeconds := oauthconfig.FromServerRuntime().OAuth.AuthorizationCode.ValidityPeriod
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		resolveLifetime:      artifactLifetimeResolverForTest(),
	}

	ttl := service.resolveArtifactLifetime(context.Background(), "client-long-lived")

	assert.Equal(suite.T(), time.Duration(refreshSeconds+authCodeSeconds)*time.Second, ttl)
}

// A client that cannot hold refresh tokens must not inherit a refresh-length row.
func (suite *ServiceTestSuite) TestResolveArtifactLifetime_IgnoresRefreshWhenGrantNotAllowed() {
	const accessSeconds = int64(7200)
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "client-no-refresh").
		Return(oauthClientWithValidity(accessSeconds, 30*24*3600, false), nil)
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()
	authCodeSeconds := oauthconfig.FromServerRuntime().OAuth.AuthorizationCode.ValidityPeriod
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		resolveLifetime:      artifactLifetimeResolverForTest(),
	}

	ttl := service.resolveArtifactLifetime(context.Background(), "client-no-refresh")

	assert.Equal(suite.T(), time.Duration(accessSeconds+authCodeSeconds)*time.Second, ttl)
}

// Access token validity is configured per token subject, and client_credentials reads the client
// sub-config rather than the user one. A row sized from the user config alone would go inert while
// the machine-to-machine tokens issued to the same client were still valid, which is the case where
// deleting the application or rotating its secret matters most.
func (suite *ServiceTestSuite) TestResolveArtifactLifetime_TakesClientSubjectValidity() {
	const clientAccessSeconds = int64(14 * 24 * 3600)
	client := oauthClientWithValidity(3600, 0, false)
	client.Token.AccessToken.ClientConfig = &providers.AccessTokenSubConfig{
		ValidityPeriod: clientAccessSeconds,
	}
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "client-m2m").Return(client, nil)
	config.ResetServerRuntime()
	require.NoError(suite.T(), config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	defer config.ResetServerRuntime()
	authCodeSeconds := oauthconfig.FromServerRuntime().OAuth.AuthorizationCode.ValidityPeriod
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
		resolveLifetime:      artifactLifetimeResolverForTest(),
	}

	ttl := service.resolveArtifactLifetime(context.Background(), "client-m2m")

	assert.Equal(suite.T(), time.Duration(clientAccessSeconds+authCodeSeconds)*time.Second, ttl)
}

// An unreadable client leaves the lifetime unstated, so the revocation service keeps its own default
// rather than the operation failing or a short row being written deliberately.
func (suite *ServiceTestSuite) TestResolveArtifactLifetime_ZeroWhenClientUnreadable() {
	mockStore := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockStore.On("GetOAuthClientByClientID", mock.Anything, "client-gone").
		Return(nil, errors.New("store unavailable"))
	service := &applicationService{
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "ApplicationService")),
		inboundClientService: mockStore,
	}

	ttl := service.resolveArtifactLifetime(context.Background(), "client-gone")

	assert.Zero(suite.T(), ttl)
}

// ----- Sharing policies -----

// sharingServiceOnly builds a service with a mocked sharing framework and nothing preloaded, for
// the calls that never resolve an application.
func (suite *ServiceTestSuite) sharingServiceOnly() (
	*applicationService, *sharingmock.SharingServiceInterfaceMock,
) {
	// The sharing writes ask the application store mode, which reads the server runtime. Mutable
	// unless a test says otherwise.
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{}))
	suite.T().Cleanup(config.ResetServerRuntime)
	service, _ := suite.setupTestService()
	sharingMock := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	service.sharingService = sharingMock
	return service, sharingMock
}

// sharingTestService additionally makes GetApplication succeed for testServiceAppID, which every
// call that reaches the framework through an application needs.
func (suite *ServiceTestSuite) sharingTestService() (
	*applicationService, *sharingmock.SharingServiceInterfaceMock,
) {
	service, sharingMock := suite.sharingServiceOnly()
	mockLoadFullApplication(mockStore(service), service, &model.ApplicationProcessedDTO{
		ID: testServiceAppID, Name: "Test App", OUID: "owner-ou",
	})
	return service, sharingMock
}

// A shared application stays in its project as well as its organization unit.
func (suite *ServiceTestSuite) TestUpdateApplication_SharedApplicationCannotChangeProject() {
	service, sharingMock := suite.sharingTestService()
	resolver := newProjectOUValidatorMock(suite.T())
	resolver.EXPECT().ValidateProjectOU(mock.Anything, "project-2", "owner-ou",
		security.ResourceTypeApplication).Return(nil).Once()
	service.projectValidator = resolver
	sharingMock.EXPECT().ListPolicies(mock.Anything, ApplicationSharingType, testServiceAppID).
		Return([]sharing.Policy{{ID: "p1"}}, nil).Once()

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID,
		&model.ApplicationDTO{Name: "Test App", OUID: "owner-ou", ProjectID: "project-2"})

	suite.Nil(result)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorSharedApplicationCannotMove.Code, svcErr.Code)
}

// An update that names no project keeps the application in its project. Moving it to another organization
// unit checks that the unit belongs to the project.
func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_KeepsItsProject() {
	for name, tc := range map[string]struct {
		resolveErr *tidcommon.ServiceError
		expected   *tidcommon.ServiceError
	}{
		"an organization unit in the project": {},
		"an organization unit outside the project": {
			resolveErr: &project.ErrorOUNotInProject, expected: &ErrorOUNotInProject,
		},
	} {
		suite.Run(name, func() {
			service, store := suite.setupTestService()
			mockLoadFullApplication(store, service, &model.ApplicationProcessedDTO{
				ID: testServiceAppID, Name: "Test App", OUID: "owner-ou", ProjectID: testProjectID,
			})
			resolver := newProjectOUValidatorMock(suite.T())
			resolver.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "other-ou",
				security.ResourceTypeApplication).
				Return(tc.resolveErr).Once()
			service.projectValidator = resolver
			authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
			authz.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
			service.authzService = authz
			app := &model.ApplicationDTO{Name: "Test App", OUID: "other-ou"}

			_, _, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

			if tc.expected != nil {
				suite.Equal(tc.expected, svcErr)
				return
			}
			suite.Nil(svcErr)
			suite.Equal(testProjectID, app.ProjectID)
		})
	}
}

// An update that keeps the application in its project and organization unit does not check the project
// again, so a project that stopped managing applications still lets its applications change.
func (suite *ServiceTestSuite) TestValidateApplicationForUpdate_UnmovedSkipsTheProjectCheck() {
	for name, requested := range map[string]string{"no project named": "", "the current project": testProjectID} {
		suite.Run(name, func() {
			service, store := suite.setupTestService()
			mockLoadFullApplication(store, service, &model.ApplicationProcessedDTO{
				ID: testServiceAppID, Name: "Test App", OUID: "owner-ou", ProjectID: testProjectID,
			})
			service.projectValidator = newProjectOUValidatorMock(suite.T())
			app := &model.ApplicationDTO{Name: "Test App", OUID: "owner-ou", ProjectID: requested}

			_, _, svcErr := service.validateApplicationForUpdate(context.Background(), testServiceAppID, app)

			suite.Nil(svcErr)
			suite.Equal(testProjectID, app.ProjectID)
		})
	}
}

// mockStore reaches the inbound client mock the service was built with.
func mockStore(service *applicationService) *inboundclientmock.InboundClientServiceInterfaceMock {
	return service.inboundClientService.(*inboundclientmock.InboundClientServiceInterfaceMock)
}

// A create resolves the application first, so the owning organization unit the framework is given
// is the application's own rather than anything the caller supplied.
func (suite *ServiceTestSuite) TestCreateSharingPolicyPassesTheApplicationsOwner() {
	service, sharingMock := suite.sharingTestService()
	req := sharing.PolicyRequest{ChildUnits: &sharing.ChildUnitsRequest{Mode: sharing.ChildUnitsAll}}

	sharingMock.EXPECT().CreatePolicy(mock.Anything, ApplicationSharingType, testServiceAppID,
		"owner-ou", mock.Anything).Return(sharing.Policy{ID: "p1"}, nil)

	policy, svcErr := service.CreateSharingPolicy(context.Background(), testServiceAppID, req)

	suite.Require().Nil(svcErr)
	suite.Equal("p1", policy.ID)
}

// The id is the framework's to mint on the API path, and the framework's public create is what
// drops a caller's. This service passes the request through, so what it must not do is add a step
// that would make a caller's id reach a different path.
func (suite *ServiceTestSuite) TestCreateSharingPolicyPassesTheRequestToThePublicCreate() {
	service, sharingMock := suite.sharingTestService()

	var seen sharing.PolicyRequest
	sharingMock.EXPECT().CreatePolicy(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).RunAndReturn(func(_ context.Context, _ sharing.ResourceType, _, _ string,
		req sharing.PolicyRequest) (sharing.Policy, *tidcommon.ServiceError) {
		seen = req
		return sharing.Policy{ID: "minted"}, nil
	})

	_, svcErr := service.CreateSharingPolicy(context.Background(), testServiceAppID,
		sharing.PolicyRequest{ID: "caller-chosen", ChildUnits: &sharing.ChildUnitsRequest{
			Mode: sharing.ChildUnitsAll}})

	suite.Require().Nil(svcErr)
	suite.Equal("caller-chosen", seen.ID,
		"the request reaches the framework as sent; dropping the id is the public create's job")
}

// A policy is only ever reached through the application it governs. Without this a policy id alone
// would reach any policy in the deployment through any application's path.
func (suite *ServiceTestSuite) TestSharingPolicyOfAnotherResourceIsNotFound() {
	for _, tc := range []struct {
		name   string
		policy sharing.Policy
	}{
		{"another application's policy", sharing.Policy{
			ID: "p1", ResourceType: ApplicationSharingType, ResourceID: "some-other-app"}},
		{"another resource type's policy", sharing.Policy{
			ID: "p1", ResourceType: "resource_server", ResourceID: testServiceAppID}},
	} {
		suite.Run(tc.name, func() {
			service, sharingMock := suite.sharingTestService()
			sharingMock.EXPECT().GetPolicy(mock.Anything, "p1").Return(tc.policy, nil)

			_, svcErr := service.GetSharingPolicy(context.Background(), testServiceAppID, "p1")

			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorSharingPolicyNotFound.Code, svcErr.Code)
		})
	}
}

// An edit and a delete go through the same ownership check, so neither can be aimed at a policy
// the application does not hold.
func (suite *ServiceTestSuite) TestSharingPolicyEditAndDeleteCheckOwnership() {
	foreign := sharing.Policy{ID: "p1", ResourceType: ApplicationSharingType, ResourceID: "other"}

	suite.Run("update", func() {
		service, sharingMock := suite.sharingTestService()
		sharingMock.EXPECT().GetPolicy(mock.Anything, "p1").Return(foreign, nil)

		_, svcErr := service.UpdateSharingPolicy(context.Background(), testServiceAppID, "p1",
			sharing.PolicyRequest{})

		suite.Require().NotNil(svcErr)
		suite.Equal(ErrorSharingPolicyNotFound.Code, svcErr.Code)
	})

	// A delete says what the state should be afterwards, and for this application it already is,
	// so it succeeds without touching the other resource's policy and without saying it exists.
	suite.Run("delete", func() {
		service, sharingMock := suite.sharingTestService()
		sharingMock.EXPECT().GetPolicy(mock.Anything, "p1").Return(foreign, nil)

		suite.Nil(service.DeleteSharingPolicy(context.Background(), testServiceAppID, "p1"))
	})
}

// A policy the application does hold passes through to the framework.
func (suite *ServiceTestSuite) TestSharingPolicyOfThisApplicationIsReachable() {
	service, sharingMock := suite.sharingTestService()
	own := sharing.Policy{
		ID: "p1", ResourceType: ApplicationSharingType, ResourceID: testServiceAppID, Version: 3,
	}
	sharingMock.EXPECT().GetPolicy(mock.Anything, "p1").Return(own, nil)

	policy, svcErr := service.GetSharingPolicy(context.Background(), testServiceAppID, "p1")

	suite.Require().Nil(svcErr)
	suite.Equal(3, policy.Version)
}

// Resolving needs an organization unit to resolve for; without one there is no question to answer.
// The refusal names the query parameter rather than describing a malformed body, because this
// endpoint has no body for that description to be about.
func (suite *ServiceTestSuite) TestResolveSharingOverlayRequiresAnOrganizationUnit() {
	service, _ := suite.sharingTestService()

	_, svcErr := service.ResolveSharingOverlay(context.Background(), testServiceAppID, "")

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorMissingOUIDParameter.Code, svcErr.Code)
	suite.NotEqual(ErrorInvalidRequestFormat.Code, svcErr.Code)
	suite.Contains(svcErr.ErrorDescription.DefaultValue, "ouId")
}

// An unknown application answers as one rather than as a sharing failure, so a caller is told what
// is actually wrong.
func (suite *ServiceTestSuite) TestSharingCallsRefuseAnEmptyApplicationID() {
	service, _ := suite.sharingServiceOnly()

	_, svcErr := service.ListSharingPolicies(context.Background(), "", 30, 0)

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidApplicationID.Code, svcErr.Code)
}

// ----- syncSharingPolicies, the import and export replay -----

// The framework has a vocabulary of its own, and a caller of the application API has no reason to
// learn it. Every refusal comes back in this service's namespace, with the framework's description
// carried through so the half that says what is wrong survives.
func (suite *ServiceTestSuite) TestSharingErrorsAreTranslated() {
	for _, tc := range []struct {
		name     string
		from     *tidcommon.ServiceError
		wantCode string
	}{
		{"no such policy", &sharing.ErrorPolicyNotFound, ErrorSharingPolicyNotFound.Code},
		{"a second policy for one unit", &sharing.ErrorPolicyExists, ErrorSharingPolicyExists.Code},
		{"a stale version", &sharing.ErrorVersionMismatch, ErrorSharingPolicyVersionMismatch.Code},
		{"a declared policy", &sharing.ErrorPolicyDeclared, ErrorSharingPolicyDeclared.Code},
		{"a section changing kind", &sharing.ErrorScopeFamilyChange, ErrorInvalidSharingPolicy.Code},
		{"a malformed request", &sharing.ErrorInvalidRequestFormat, ErrorInvalidSharingPolicy.Code},
		{"a unit the issuer may not name", &sharing.ErrorInvalidTargetOU, ErrorInvalidSharingPolicy.Code},
		{"an exclusion out of reach", &sharing.ErrorExclusionOutOfReach, ErrorInvalidSharingPolicy.Code},
	} {
		suite.Run(tc.name, func() {
			translated := translateSharingError(tc.from)

			suite.Require().NotNil(translated)
			suite.Equal(tc.wantCode, translated.Code)
			suite.Equal(tidcommon.ClientErrorType, translated.Type)
			suite.Equal(tc.from.ErrorDescription, translated.ErrorDescription,
				"the framework's description says what is wrong and must survive")
		})
	}
}

// A framework failure is reduced to the generic internal error. The framework logged it where it
// happened, with the detail only it has, so nothing of its own is carried outward.
func (suite *ServiceTestSuite) TestSharingServerErrorsCollapseToTheGenericOne() {
	framework := tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "SHR-5000",
		ErrorDescription: tidcommon.I18nMessage{
			DefaultValue: "a detail only the framework should hold",
		},
	}

	translated := translateSharingError(&framework)

	suite.Require().NotNil(translated)
	suite.Equal(tidcommon.InternalServerError.Code, translated.Code)
	suite.Equal(tidcommon.ServerErrorType, translated.Type)
	suite.NotContains(translated.ErrorDescription.DefaultValue, "only the framework")
}

// Nothing to translate stays nothing, so a caller can pass a nil through without a guard.
func (suite *ServiceTestSuite) TestTranslatingNoErrorIsNoError() {
	suite.Nil(translateSharingError(nil))
}

// An organization unit the application never reached holds no terms, so there is nothing to
// resolve rather than an answer saying it may do nothing.
func (suite *ServiceTestSuite) TestResolveSharingOverlayRefusesAnUnreachedUnit() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().ResolveOverlayRules(mock.Anything, ApplicationSharingType,
		testServiceAppID, "stranger-ou").
		Return(sharing.ResolvedOverlay{OUID: "stranger-ou", Visible: false}, nil)

	_, svcErr := service.ResolveSharingOverlay(context.Background(), testServiceAppID, "stranger-ou")

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorApplicationNotSharedToOU.Code, svcErr.Code)
}

// A unit the application did reach is answered, so the refusal above is about visibility and not
// about the endpoint.
func (suite *ServiceTestSuite) TestResolveSharingOverlayAnswersAReachedUnit() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().ResolveOverlayRules(mock.Anything, ApplicationSharingType,
		testServiceAppID, "child-a").
		Return(sharing.ResolvedOverlay{OUID: "child-a", Visible: true, Owned: false}, nil)

	overlay, svcErr := service.ResolveSharingOverlay(context.Background(), testServiceAppID, "child-a")

	suite.Require().Nil(svcErr)
	suite.Equal("child-a", overlay.OUID)
	suite.True(overlay.Visible)
}

// An id naming no organization unit leaves nothing to resolve either. Answering it as a malformed
// policy would describe a mistake the caller did not make.
func (suite *ServiceTestSuite) TestResolveSharingOverlayTreatsAnUnknownUnitAsUnreached() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().ResolveOverlayRules(mock.Anything, ApplicationSharingType,
		testServiceAppID, "no-such-ou").
		Return(sharing.ResolvedOverlay{}, &ou.ErrorOrganizationUnitNotFound)

	_, svcErr := service.ResolveSharingOverlay(context.Background(), testServiceAppID, "no-such-ou")

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorApplicationNotSharedToOU.Code, svcErr.Code)
}

// A create through the API is not a replay, so neither the id nor the version it starts at comes
// from the caller. The specification says as much: version is read only on an edit.
func (suite *ServiceTestSuite) TestCreateSharingPolicyPassesTheVersionThrough() {
	service, sharingMock := suite.sharingTestService()

	var seen sharing.PolicyRequest
	sharingMock.EXPECT().CreatePolicy(mock.Anything, mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).RunAndReturn(func(_ context.Context, _ sharing.ResourceType, _, _ string,
		req sharing.PolicyRequest) (sharing.Policy, *tidcommon.ServiceError) {
		seen = req
		return sharing.Policy{ID: "minted", Version: 1}, nil
	})

	_, svcErr := service.CreateSharingPolicy(context.Background(), testServiceAppID,
		sharing.PolicyRequest{Version: 99, ChildUnits: &sharing.ChildUnitsRequest{
			Mode: sharing.ChildUnitsAll}})

	suite.Require().Nil(svcErr)
	suite.Equal(99, seen.Version,
		"the request reaches the framework as sent; dropping the version is the public create's job")
}

// Nothing else removes the policies recorded against an application, so the delete has to. An
// application later created with the same id would otherwise come back already shared.
func (suite *ServiceTestSuite) TestDeleteApplicationRemovesItsSharingPolicies() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, sharingMock := suite.sharingServiceOnly()
	mockStore := mockStore(service)
	mockStore.On("DeleteInboundClient", mock.Anything, testServiceAppID).Maybe().Return(nil)
	sharingMock.EXPECT().DeletePoliciesForResource(mock.Anything, ApplicationSharingType,
		testServiceAppID).Return(nil).Once()

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	suite.Nil(svcErr)
}

// The purge sits where the dependency cascade does, before the writes, so a failure leaves the
// application intact and the delete retriable rather than half done.
func (suite *ServiceTestSuite) TestDeleteApplicationAbortsWhenThePurgeFails() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, sharingMock := suite.sharingServiceOnly()
	sharingMock.EXPECT().DeletePoliciesForResource(mock.Anything, ApplicationSharingType,
		testServiceAppID).Return(&sharing.ErrorInvalidRequestFormat)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidSharingPolicy.Code, svcErr.Code)
	// No write mock is registered, so the delete reaching one would fail the test.
	mockStore(service).AssertNotCalled(suite.T(), "DeleteInboundClient", mock.Anything, mock.Anything)
}

// Deleting a policy the application does not hold succeeds, the way deleting an application that
// is not there does. The call says what the state should be afterwards, and it already is.
func (suite *ServiceTestSuite) TestDeleteSharingPolicyIsIdempotent() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().GetPolicy(mock.Anything, "never-existed").
		Return(sharing.Policy{}, &sharing.ErrorPolicyNotFound)

	suite.Nil(service.DeleteSharingPolicy(context.Background(), testServiceAppID, "never-existed"))
}

// Only a missing policy reads as already deleted. A missing application is a wrong address, so it
// answers as one rather than as a delete that succeeded.
func (suite *ServiceTestSuite) TestDeleteSharingPolicyOnAnUnknownApplicationIsNotFound() {
	service, sharingMock := suite.sharingServiceOnly()
	mockStore(service).On("GetInboundClientByEntityID", mock.Anything, "missing-app").Return(nil, nil)

	svcErr := service.DeleteSharingPolicy(context.Background(), "missing-app", "p1")

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorApplicationNotFound.Code, svcErr.Code)
	sharingMock.AssertNotCalled(suite.T(), "GetPolicy", mock.Anything, mock.Anything)
	sharingMock.AssertNotCalled(suite.T(), "DeletePolicy", mock.Anything, mock.Anything)
}

// A declared policy is there and stays there, so reporting success would describe something that
// did not happen.
func (suite *ServiceTestSuite) TestDeleteSharingPolicyStillRefusesADeclaredOne() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().GetPolicy(mock.Anything, "declared").Return(sharing.Policy{
		ID: "declared", ResourceType: ApplicationSharingType, ResourceID: testServiceAppID,
		Declared: true,
	}, nil)

	svcErr := service.DeleteSharingPolicy(context.Background(), testServiceAppID, "declared")

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorSharingPolicyDeclared.Code, svcErr.Code)
}

// markAnExistingApplication makes the application's entity readable, which is what puts a delete
// through the declarative check.
func markAnExistingApplication(service *applicationService) {
	resetEntityServiceMethod(service, "GetEntityProfile").On("GetEntityProfile", mock.Anything, testServiceAppID).
		Return(&providers.Entity{ID: testServiceAppID, Category: providers.EntityCategoryApp}, nil)
}

// markDeclarative sets what the entity service answers when asked whether the application is
// declared.
func markDeclarative(service *applicationService, declarative bool, err error) {
	resetEntityServiceMethod(service, "IsEntityDeclarative").
		On("IsEntityDeclarative", mock.Anything, testServiceAppID).Maybe().Return(declarative, err)
}

// A declared application is refused before anything is removed. The inbound client delete would
// refuse it too, but only after its role assignments, group memberships and the reshares beneath
// its declared policies had already been taken.
func (suite *ServiceTestSuite) TestDeleteApplicationRefusesADeclaredOneBeforeRemovingAnything() {
	service, sharingMock := suite.sharingServiceOnly()
	cascadeCalls := 0
	service.SetDependencyRegistry(recordingDepRegistry{cascadeCalls: &cascadeCalls})
	markAnExistingApplication(service)
	markDeclarative(service, true, nil)

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
	suite.Zero(cascadeCalls, "its role assignments and group memberships are left alone")
	sharingMock.AssertNotCalled(suite.T(), "DeletePoliciesForResource", mock.Anything, mock.Anything, mock.Anything)
	mockStore(service).AssertNotCalled(suite.T(), "DeleteInboundClient", mock.Anything, mock.Anything)
}

// When the entity store cannot say whether the application is declared, the delete is refused
// rather than risking the removal of what a declared application depends on.
func (suite *ServiceTestSuite) TestDeleteApplicationFailsClosedWhenTheDeclarativeCheckFails() {
	service, sharingMock := suite.sharingServiceOnly()
	cascadeCalls := 0
	service.SetDependencyRegistry(recordingDepRegistry{cascadeCalls: &cascadeCalls})
	markAnExistingApplication(service)
	markDeclarative(service, false, errors.New("entity store unreachable"))

	svcErr := service.DeleteApplication(context.Background(), testServiceAppID)

	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	suite.Zero(cascadeCalls)
	sharingMock.AssertNotCalled(suite.T(), "DeletePoliciesForResource", mock.Anything, mock.Anything, mock.Anything)
}

// An application whose entity is already gone is not asked about: only an entity that exists can be
// declared. A retried or repeated delete still runs its remaining steps.
func (suite *ServiceTestSuite) TestDeleteApplicationSkipsTheDeclarativeCheckForAMissingEntity() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, sharingMock := suite.sharingServiceOnly()
	ep := resetEntityServiceMethod(service, "GetEntityProfile")
	ep.On("GetEntityProfile", mock.Anything, testServiceAppID).Return(nil, entity.ErrEntityNotFound)
	sharingMock.EXPECT().DeletePoliciesForResource(mock.Anything, ApplicationSharingType, testServiceAppID).
		Return(nil).Once()
	mockStore(service).On("DeleteInboundClient", mock.Anything, testServiceAppID).Maybe().Return(nil)

	suite.Nil(service.DeleteApplication(context.Background(), testServiceAppID))
	ep.AssertNotCalled(suite.T(), "IsEntityDeclarative", mock.Anything, mock.Anything)
}

// The declarative check answers in this service's own codes: a declared application cannot be
// changed, an id no entity holds is not found, and a failure to read is refused rather than read as
// "not declared".
func (suite *ServiceTestSuite) TestCheckApplicationDeclarativeAnswersEachCase() {
	for _, tc := range []struct {
		name        string
		declarative bool
		err         error
		want        *tidcommon.ServiceError
	}{
		{"a stored application", false, nil, nil},
		{"a declared application", true, nil, &ErrorCannotModifyDeclarativeResource},
		{"no such entity", false, entity.ErrEntityNotFound, &ErrorApplicationNotFound},
		{"an unreadable store", false, errors.New("entity store unreachable"), &tidcommon.InternalServerError},
	} {
		suite.Run(tc.name, func() {
			service, _ := suite.setupTestService()
			markDeclarative(service, tc.declarative, tc.err)

			svcErr := service.checkApplicationDeclarative(context.Background(), testServiceAppID)

			if tc.want == nil {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.want.Code, svcErr.Code)
		})
	}
}

// A create naming the id of a declared application is refused, while an id nothing holds yet is
// the ordinary case and goes on.
func (suite *ServiceTestSuite) TestCreateApplicationRefusesTheIDOfADeclaredApplication() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, _ := suite.setupTestService()
	markDeclarative(service, true, nil)

	_, svcErr := service.CreateApplication(context.Background(), &model.ApplicationDTO{
		ID: testServiceAppID, Name: "Shadow", OUID: testOUID, Type: model.ApplicationTypeFullStack,
	})

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

// An update of a declared application is refused before anything is read or written.
func (suite *ServiceTestSuite) TestUpdateApplicationRefusesADeclaredApplication() {
	service, _ := suite.setupTestService()
	markDeclarative(service, true, nil)

	_, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, &model.ApplicationDTO{
		Name: "Renamed", OUID: testOUID,
	})

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

// A declared application's owner policy belongs in its file. Through the API it would collide with
// one the file declares later, and outlive the file if the application is removed from it.
func (suite *ServiceTestSuite) TestCreateSharingPolicyRefusesTheOwnerOfADeclaredApplication() {
	for name, initiator := range map[string]string{
		"no issuer named": "",
		"the owner named": "owner-ou",
	} {
		suite.Run(name, func() {
			service, sharingMock := suite.sharingTestService()
			markDeclarative(service, true, nil)

			_, svcErr := service.CreateSharingPolicy(context.Background(), testServiceAppID,
				sharing.PolicyRequest{
					InitiatingOUID: initiator,
					ChildUnits:     &sharing.ChildUnitsRequest{Mode: sharing.ChildUnitsAll},
				})

			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
			sharingMock.AssertNotCalled(suite.T(), "CreatePolicy",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// A unit a declared application is shared with has nowhere but the API to record a reshare, so a
// reshare still reaches the framework.
func (suite *ServiceTestSuite) TestCreateSharingPolicyLetsADeclaredApplicationBeReshared() {
	service, sharingMock := suite.sharingTestService()
	markDeclarative(service, true, nil)
	req := sharing.PolicyRequest{
		InitiatingOUID: "child-ou",
		ChildUnits:     &sharing.ChildUnitsRequest{Mode: sharing.ChildUnitsAll},
	}
	sharingMock.EXPECT().CreatePolicy(mock.Anything, ApplicationSharingType, testServiceAppID,
		"owner-ou", req).Return(sharing.Policy{ID: "reshare"}, nil)

	policy, svcErr := service.CreateSharingPolicy(context.Background(), testServiceAppID, req)

	suite.Require().Nil(svcErr)
	suite.Equal("reshare", policy.ID)
}

// declarativeApplicationMode configures applications to load from resource files only.
func declarativeApplicationMode(suite *ServiceTestSuite) {
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", &config.Config{
		DeclarativeResources: config.DeclarativeResources{Enabled: true},
	}))
	suite.T().Cleanup(config.ResetServerRuntime)
}

// With applications loading from resource files only, their sharing does too, reshares included.
// Every write is refused before the framework is asked, while reads still answer.
func (suite *ServiceTestSuite) TestSharingWritesAreRefusedInDeclarativeMode() {
	ctx := context.Background()
	reshare := sharing.PolicyRequest{
		InitiatingOUID: "child-ou",
		ChildUnits:     &sharing.ChildUnitsRequest{Mode: sharing.ChildUnitsAll},
	}
	stored := sharing.Policy{ID: "p1", ResourceType: ApplicationSharingType, ResourceID: testServiceAppID}

	for name, write := range map[string]func(*applicationService) *tidcommon.ServiceError{
		"a reshare create": func(svc *applicationService) *tidcommon.ServiceError {
			_, svcErr := svc.CreateSharingPolicy(ctx, testServiceAppID, reshare)
			return svcErr
		},
		"an edit": func(svc *applicationService) *tidcommon.ServiceError {
			_, svcErr := svc.UpdateSharingPolicy(ctx, testServiceAppID, "p1", reshare)
			return svcErr
		},
		"a delete": func(svc *applicationService) *tidcommon.ServiceError {
			return svc.DeleteSharingPolicy(ctx, testServiceAppID, "p1")
		},
	} {
		suite.Run(name, func() {
			service, sharingMock := suite.sharingTestService()
			sharingMock.EXPECT().GetPolicy(mock.Anything, "p1").Return(stored, nil).Maybe()
			declarativeApplicationMode(suite)

			svcErr := write(service)

			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
			for _, method := range []string{"CreatePolicy", "UpdatePolicy", "DeletePolicy"} {
				suite.Empty(callsTo(sharingMock.Calls, method), "%s was not asked", method)
			}
		})
	}

	suite.Run("a read", func() {
		service, sharingMock := suite.sharingTestService()
		sharingMock.EXPECT().GetPolicy(mock.Anything, "p1").Return(stored, nil)
		declarativeApplicationMode(suite)

		policy, svcErr := service.GetSharingPolicy(ctx, testServiceAppID, "p1")

		suite.Require().Nil(svcErr)
		suite.Equal("p1", policy.ID)
	})
}

// callsTo returns the recorded calls to one mock method.
func callsTo(calls []mock.Call, method string) []mock.Call {
	var out []mock.Call
	for _, c := range calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// An application read reports only the status value, never the suspension details.
func (suite *ServiceTestSuite) TestGetApplication_ReportsTheGovernedStatus() {
	service, mockStore := suite.setupTestService()
	mockLoadFullApplication(mockStore, service, &model.ApplicationProcessedDTO{ID: testServiceAppID})
	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadEntityAccess(mock.Anything, mock.MatchedBy(func(entity providers.Entity) bool {
		return entity.ID == testServiceAppID
	})).Return(identitygovernance.AccessRead{Status: providers.AccessStatusReport{
		Value:   providers.AccessStatusSuspended,
		Details: &providers.AccessStatusDetails{OperatorNote: "Operator supplied free text"},
	}}).Once()
	service.governance = governance

	result, svcErr := service.GetApplication(context.Background(), testServiceAppID)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(result.Status)
	encoded, err := json.Marshal(result.Status)
	suite.Require().NoError(err)
	suite.JSONEq(`{"value":"`+string(providers.AccessStatusSuspended)+`"}`, string(encoded))
}

// Each listed application keeps its own status when an entity without an inbound client is skipped.
func (suite *ServiceTestSuite) TestGetApplicationList_StatusesFollowTheListedApplications() {
	service, mockStore := suite.setupTestService()
	entities := []providers.Entity{
		{ID: "app1", Category: providers.EntityCategoryApp},
		{ID: "orphan", Category: providers.EntityCategoryApp},
		{ID: "app3", Category: providers.EntityCategoryApp},
	}
	resetEntityServiceMethod(service, "GetEntityList").On("GetEntityList", mock.Anything,
		providers.EntityCategoryApp, mock.AnythingOfType("int"), mock.AnythingOfType("int"), mock.Anything).
		Return(entities, nil)
	resetEntityServiceMethod(service, "GetEntityListCount").
		On("GetEntityListCount", mock.Anything, providers.EntityCategoryApp, mock.Anything).Return(3, nil)
	mockStore.On("GetInboundClientList", mock.Anything).
		Return([]inboundmodel.InboundClient{{ID: "app1"}, {ID: "app3"}}, nil)
	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadAccess(mock.Anything, entities).Return([]identitygovernance.AccessRead{
		{Status: providers.AccessStatusReport{Value: providers.AccessStatusActive}},
		{Status: providers.AccessStatusReport{Value: providers.AccessStatusActive}},
		{Status: providers.AccessStatusReport{Value: providers.AccessStatusSuspended}},
	}).Once()
	service.governance = governance

	result, svcErr := service.GetApplicationList(context.Background(), nil)

	suite.Require().Nil(svcErr)
	suite.Require().Len(result.Applications, 2)
	suite.Equal("app1", result.Applications[0].ID)
	suite.Equal(providers.AccessStatusActive, result.Applications[0].Status.Value)
	suite.Equal("app3", result.Applications[1].ID)
	suite.Equal(providers.AccessStatusSuspended, result.Applications[1].Status.Value)
}

// The status is the one read before the write, which the update cannot change.
func (suite *ServiceTestSuite) TestUpdateApplication_ReportsTheGovernedStatusValue() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	for _, value := range []providers.AccessStatus{providers.AccessStatusSuspended, providers.AccessStatusActive} {
		suite.Run(string(value), func() {
			service, mockStore := suite.setupTestService()
			existing := &model.ApplicationProcessedDTO{ID: testServiceAppID, Name: "Test App",
				InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "default-auth-flow"}}
			mockLoadFullApplication(mockStore, service, existing)
			mockStore.On("UpdateInboundClient",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
			governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
			governance.EXPECT().ReadEntityAccess(mock.Anything, mock.MatchedBy(func(entity providers.Entity) bool {
				return entity.ID == testServiceAppID
			})).Return(identitygovernance.AccessRead{Status: providers.AccessStatusReport{Value: value,
				Details: &providers.AccessStatusDetails{OperatorNote: "Operator supplied free text"}}}).Once()
			service.governance = governance

			result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID, &model.ApplicationDTO{
				Name: "Test App", OUID: testOUID,
				InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "default-auth-flow"},
			})

			suite.Require().Nil(svcErr)
			suite.Require().NotNil(result.Status)
			encoded, err := json.Marshal(result.Status)
			suite.Require().NoError(err)
			suite.JSONEq(`{"value":"`+string(value)+`"}`, string(encoded))
		})
	}
}

func (suite *ServiceTestSuite) TestCreateApplication_ReportsNoStatus() {
	testConfig := &config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: false}}
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime("/tmp/test", testConfig))
	defer config.ResetServerRuntime()

	service, mockStore := suite.setupTestService()
	resetEntityServiceMethod(service, "CreateEntity").On("CreateEntity",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(&providers.Entity{}, nil)
	mockStore.On("CreateInboundClient", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	service.governance = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())

	result, svcErr := service.CreateApplication(context.Background(), &model.ApplicationDTO{
		Type: model.ApplicationTypeFullStack, Name: "Embedded App", OUID: testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "auth-flow-id"},
	})

	suite.Require().Nil(svcErr)
	suite.Nil(result.Status)
}

// A shared application stays in its organization unit: its policies were issued against that unit.
func (suite *ServiceTestSuite) TestUpdateApplication_SharedApplicationCannotMove() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().ListPolicies(mock.Anything, ApplicationSharingType, testServiceAppID).
		Return([]sharing.Policy{{ID: "p1"}}, nil).Once()

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID,
		&model.ApplicationDTO{Name: "Test App", OUID: "another-ou"})

	suite.Nil(result)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorSharedApplicationCannotMove.Code, svcErr.Code)
	mockStore(service).AssertNotCalled(suite.T(), "UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *ServiceTestSuite) TestUpdateApplication_SharingLookupFailureOnMove() {
	service, sharingMock := suite.sharingTestService()
	sharingMock.EXPECT().ListPolicies(mock.Anything, ApplicationSharingType, testServiceAppID).
		Return(nil, &tidcommon.InternalServerError).Once()

	result, svcErr := service.UpdateApplication(context.Background(), testServiceAppID,
		&model.ApplicationDTO{Name: "Test App", OUID: "another-ou"})

	suite.Nil(result)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
}

// A flow's application deletion and secret regeneration are refused unless the caller may act on applications in
// the application's unit.
func (suite *ServiceTestSuite) TestFlowValidations_RequireTheApplicationActionInItsUnit() {
	cases := map[string]struct {
		action   security.Action
		validate func(*applicationService) *tidcommon.ServiceError
	}{
		"deletion": {security.ActionDeleteApplication, func(s *applicationService) *tidcommon.ServiceError {
			_, svcErr := s.ValidateDeleteApplication(context.Background(), testServiceAppID)
			return svcErr
		}},
		"secret regeneration": {security.ActionUpdateApplication, func(s *applicationService) *tidcommon.ServiceError {
			return s.ValidateClientSecretRegeneration(context.Background(), testServiceAppID)
		}},
	}
	for name, tc := range cases {
		for outcome, authzErr := range map[string]*tidcommon.ServiceError{
			"denied": nil, "check failure": &tidcommon.InternalServerError,
		} {
			suite.Run(name+" "+outcome, func() {
				entity := appEntityWithClientID("client-1")
				entity.OUID = "ou-app"
				service, _ := suite.newFlowTargetTestService(entity)
				authz := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
				authz.On("IsActionAllowed", mock.Anything, tc.action,
					&sysauthz.ActionContext{ResourceType: security.ResourceTypeApplication, OUID: "ou-app"}).
					Return(false, authzErr)
				service.authzService = authz

				svcErr := tc.validate(service)

				suite.Require().NotNil(svcErr)
				if authzErr == nil {
					suite.Equal(tidcommon.ErrorUnauthorized.Code, svcErr.Code)
				} else {
					suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
				}
			})
		}
	}
}
