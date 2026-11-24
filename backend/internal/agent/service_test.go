// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/agent/model"
	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	"github.com/thunder-id/thunderid/internal/cert"
	"github.com/thunder-id/thunderid/internal/entity"
	"github.com/thunder-id/thunderid/internal/entitytype"
	entitytypemodel "github.com/thunder-id/thunderid/internal/entitytype/model"
	"github.com/thunder-id/thunderid/internal/identitygovernance"
	"github.com/thunder-id/thunderid/internal/inboundclient"
	inboundmodel "github.com/thunder-id/thunderid/internal/inboundclient/model"
	oupkg "github.com/thunder-id/thunderid/internal/ou"
	"github.com/thunder-id/thunderid/internal/project"
	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/error/apierror"
	"github.com/thunder-id/thunderid/internal/system/jose/jwt"
	"github.com/thunder-id/thunderid/internal/system/log"
	"github.com/thunder-id/thunderid/internal/system/managedresource"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/transaction"
	sysutils "github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	engineconfig "github.com/thunder-id/thunderid/pkg/thunderidengine/config"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/entitymock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/identitygovernancemock"
	"github.com/thunder-id/thunderid/tests/mocks/inboundclientmock"
	"github.com/thunder-id/thunderid/tests/mocks/jose/jwtmock"
	"github.com/thunder-id/thunderid/tests/mocks/managedresourcemock"
	"github.com/thunder-id/thunderid/tests/mocks/observability/observabilitymock"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/rolemock"
	"github.com/thunder-id/thunderid/tests/mocks/sharingmock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
)

const (
	testAgentID   = "agent-id-123"
	testAgentName = "test-agent"
	testAgentType = "employee"
	testOUID      = "ou-id-abc"
	testSystemOU  = "system-ou"
	testAgentLogo = "avatar:shape=circle,variant=anonymous_entity,content=bot_head,colors=0"

	ownedPasswordBody = `{"password":"s3cret"}`
)

// newAllowAllAuthz returns a mock SystemAuthorizationServiceInterface that allows all actions.
func newAllowAllAuthz(t interface {
	mock.TestingT
	Cleanup(func())
}) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
		Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, mock.Anything).
		Return(nil).Maybe()
	return authzMock
}

// AgentServiceTestSuite groups all agent service unit tests.
type AgentServiceTestSuite struct {
	suite.Suite
}

func TestAgentServiceTestSuite(t *testing.T) {
	suite.Run(t, new(AgentServiceTestSuite))
}

// setupService wires a service with permissive default mocks. Tests override specific
// expectations as needed.
func (suite *AgentServiceTestSuite) setupService() (
	*agentService,
	*entitymock.EntityServiceInterfaceMock,
	*inboundclientmock.InboundClientServiceInterfaceMock,
	*oumock.OrganizationUnitServiceInterfaceMock,
	*rolemock.RoleServiceInterfaceMock,
) {
	mockEntity := entitymock.NewEntityServiceInterfaceMock(suite.T())
	mockInbound := inboundclientmock.NewInboundClientServiceInterfaceMock(suite.T())
	mockOU := oumock.NewOrganizationUnitServiceInterfaceMock(suite.T())
	mockRole := rolemock.NewRoleServiceInterfaceMock(suite.T())

	// Permissive defaults — tests narrow these as needed.
	mockEntity.On("GetEntity", mock.Anything, mock.Anything).
		Maybe().Return((*providers.Entity)(nil), entity.ErrEntityNotFound)
	mockEntity.On("GetEntityProfile", mock.Anything, mock.Anything).
		Maybe().Return((*providers.Entity)(nil), entity.ErrEntityNotFound)
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(&providers.Entity{ID: testAgentID}, nil)
	mockEntity.On("DeleteEntity", mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).
		Maybe().Return((*string)(nil), entity.ErrEntityNotFound)
	mockEntity.On("UpdateEntity", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(&providers.Entity{}, nil)
	mockEntity.On("UpdateSystemCredentials", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockEntity.On("GetEntityList", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return([]providers.Entity{}, nil)
	mockEntity.On("GetEntityListCount", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(0, nil)
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return([]providers.Entity{}, nil)
	mockEntity.On("GetEntityListCountByOUIDs", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(0, nil)
	mockEntity.On("GetEntityGroups", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return([]providers.EntityGroup{}, nil)
	mockEntity.On("GetGroupCountForEntity", mock.Anything, mock.Anything).
		Maybe().Return(0, nil)
	mockEntity.On("GetDeclaredCredentialValues", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(map[string]string{}, nil)

	mockInbound.On("GetInboundClientByEntityID", mock.Anything, mock.Anything).
		Maybe().Return((*inboundmodel.InboundClient)(nil), inboundclient.ErrInboundClientNotFound)
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, mock.Anything).
		Maybe().Return((*providers.OAuthProfile)(nil), inboundclient.ErrInboundClientNotFound)
	mockInbound.On("GetCertificate", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return((*inboundmodel.Certificate)(nil), (*inboundclient.CertOperationError)(nil))
	mockInbound.On("ResolveInboundAuthProfileHandles", mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockInbound.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockInbound.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(nil)
	mockInbound.On("DeleteInboundClient", mock.Anything, mock.Anything).
		Maybe().Return(nil)

	mockOU.On("IsOrganizationUnitExists", mock.Anything, mock.Anything).
		Maybe().Return(true, (*tidcommon.ServiceError)(nil))
	mockOU.On("GetOrganizationUnitByPath", mock.Anything, mock.Anything).
		Maybe().Return(oupkg.OrganizationUnit{ID: testOUID}, (*tidcommon.ServiceError)(nil))
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, mock.Anything).
		Maybe().Return(map[string]string{}, (*tidcommon.ServiceError)(nil))
	mockOU.On("IsParent", mock.Anything, mock.Anything, mock.Anything).
		Maybe().Return(true, (*tidcommon.ServiceError)(nil))

	mockOU.On("GetSystemOUID", mock.Anything).Maybe().Return(testSystemOU, (*tidcommon.ServiceError)(nil))

	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadAccess(mock.Anything, mock.Anything).RunAndReturn(activeReads).Maybe()
	governance.EXPECT().ReadEntityAccess(mock.Anything, mock.Anything).
		Return(identitygovernance.AccessRead{
			Status: providers.AccessStatusReport{Value: providers.AccessStatusActive},
		}).Maybe()
	governance.EXPECT().AccessHold(mock.Anything, mock.Anything).Return(providers.AccessRefusalReason(""), nil).Maybe()

	svc := &agentService{
		bus:                  discardingBus{},
		logger:               log.GetLogger().With(log.String(log.LoggerKeyComponentName, "AgentService")),
		authzService:         newAllowAllAuthz(suite.T()),
		entityService:        mockEntity,
		inboundClientService: mockInbound,
		ouService:            mockOU,
		dependencyRegistry:   noopDepRegistry{},
		roleService:          mockRole,
		governance:           governance,
		entityTypeService:    suite.newEntityTypeMock(),
		transactioner:        transaction.NewNoOpTransactioner(),
	}
	regeneratesThroughTheHolder(svc, mockEntity)
	return svc, mockEntity, mockInbound, mockOU, mockRole
}

// testRegeneratedSecret is the secret the mocked entity layer generates.
const testRegeneratedSecret = "regenerated-client-secret-0123456789"

// regeneratesThroughTheHolder has the mocked entity layer regenerate a secret as the entity service does: it
// asks the agent service, the holder of agents, whether the secret may be regenerated, then stores a new
// one. The system flows the entity service runs around the write are tested with it.
func regeneratesThroughTheHolder(svc *agentService, entities *entitymock.EntityServiceInterfaceMock) {
	entities.EXPECT().RegenerateClientSecret(mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ providers.EntityCategory, agentID string) (
			*entity.ClientSecretRegeneration, *tidcommon.ServiceError) {
			if svcErr := svc.ValidateClientSecretRegeneration(ctx, agentID); svcErr != nil {
				return nil, svcErr
			}
			if err := entities.UpdateSystemCredentials(ctx, agentID,
				json.RawMessage(`{"`+fieldClientSecret+`":"`+testRegeneratedSecret+`"}`)); err != nil {
				return nil, &tidcommon.InternalServerError
			}
			return &entity.ClientSecretRegeneration{ClientSecret: testRegeneratedSecret}, nil
		}).Maybe()
}

// newEntityTypeMock returns an entity type service that places every agent type in testOUID and
// declares no display attribute. Tests narrow it as needed.
func (suite *AgentServiceTestSuite) newEntityTypeMock() *entitytypemock.EntityTypeServiceInterfaceMock {
	mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything, mock.Anything).
		Maybe().Return([]entitytype.AttributeInfo{}, (*tidcommon.ServiceError)(nil))
	mockType.On("GetEntityTypeByHandle", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything).
		Maybe().Return(&entitytype.EntityType{Handle: testAgentType, OUID: testOUID}, (*tidcommon.ServiceError)(nil))
	mockType.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything).
		Maybe().Return(map[string]string{}, (*tidcommon.ServiceError)(nil))
	return mockType
}

// activeReads answers a governance read with ACTIVE for every entity.
func activeReads(_ context.Context, entities []providers.Entity) []identitygovernance.AccessRead {
	reads := make([]identitygovernance.AccessRead, len(entities))
	for i := range reads {
		reads[i].Status.Value = providers.AccessStatusActive
	}
	return reads
}

// noopDepRegistry is a no-op resourcedependency.Registry for tests that don't exercise cascade.
type noopDepRegistry struct{ cascadeErr error }

func (noopDepRegistry) RegisterProvider(resourcedependency.Provider) {}

func (noopDepRegistry) GetDependencies(
	context.Context, string, string) (*resourcedependency.DependenciesResponse, error) {
	return &resourcedependency.DependenciesResponse{}, nil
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

// localOwner returns a local owner identified by the given ID.
func localOwner(id string) *providers.AgentOwner {
	return &providers.AgentOwner{ID: id, IDType: providers.AgentOwnerIDTypeUUID, IsLocal: providers.AgentOwnerLocal}
}

// externalOwner returns an owner managed in another identity system.
func externalOwner(id string, idType providers.AgentOwnerIDType) *providers.AgentOwner {
	return &providers.AgentOwner{ID: id, IDType: idType, IsLocal: providers.AgentOwnerExternal}
}

// storedOwner returns an owner the way the systemAttributes blob holds it.
func storedOwner(id string, local bool) map[string]interface{} {
	return map[string]interface{}{"id": id, "idType": "uuid", "isLocal": local}
}

// buildAgentEntityFixture returns an providers.Entity carrying the name as a public attribute and
// the remaining fields as system attributes.
func buildAgentEntityFixture(name, description, owner, clientID string) *providers.Entity {
	attrs := map[string]interface{}{}
	if description != "" {
		attrs[fieldDescription] = description
	}
	if owner != "" {
		attrs[fieldOwner] = storedOwner(owner, true)
	}
	if clientID != "" {
		attrs[fieldClientID] = clientID
	}
	sysAttrs, _ := json.Marshal(attrs)
	var publicAttrs json.RawMessage
	if name != "" {
		publicAttrs, _ = json.Marshal(map[string]interface{}{"name": name})
	}
	return &providers.Entity{
		ID:               testAgentID,
		Category:         providers.EntityCategoryAgent,
		Type:             testAgentType,
		State:            providers.EntityStateActive,
		OUID:             testOUID,
		Attributes:       publicAttrs,
		SystemAttributes: sysAttrs,
	}
}

// withKind returns the fixture with the given agent kind added to its system attributes.
func withKind(e *providers.Entity, kind providers.AgentKind) *providers.Entity {
	attrs := map[string]interface{}{}
	if len(e.SystemAttributes) > 0 {
		_ = json.Unmarshal(e.SystemAttributes, &attrs)
	}
	attrs[fieldKind] = kind
	e.SystemAttributes, _ = json.Marshal(attrs)
	return e
}

// --- pure helper tests ---

func (suite *AgentServiceTestSuite) TestNeedsInboundClient_NilRequest() {
	assert.False(suite.T(), needsInboundClient(nil))
}

func (suite *AgentServiceTestSuite) TestNeedsInboundClient_EmptyRequest() {
	assert.False(suite.T(), needsInboundClient(&providers.Agent{}))
}

func (suite *AgentServiceTestSuite) TestNeedsInboundClient_WithAuthFlowID() {
	req := &providers.Agent{InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"}}
	assert.True(suite.T(), needsInboundClient(req))
}

func (suite *AgentServiceTestSuite) TestNeedsInboundClient_WithInboundAuthConfig() {
	req := &providers.Agent{
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{Type: providers.OAuthInboundAuthType, OAuthConfig: &providers.OAuthConfigWithSecret{}},
		},
	}
	assert.True(suite.T(), needsInboundClient(req))
}

func (suite *AgentServiceTestSuite) TestNeedsInboundClient_WithAllowedUserTypes() {
	req := &providers.Agent{
		InboundAuthProfile: providers.InboundAuthProfile{AllowedUserTypes: []string{"employee"}},
	}
	assert.True(suite.T(), needsInboundClient(req))
}

func (suite *AgentServiceTestSuite) TestUpdateNeedsInboundClient_NilRequest() {
	assert.False(suite.T(), updateNeedsInboundClient(nil))
}

func (suite *AgentServiceTestSuite) TestUpdateNeedsInboundClient_EmptyRequest() {
	assert.False(suite.T(), updateNeedsInboundClient(&model.UpdateAgentRequest{}))
}

func (suite *AgentServiceTestSuite) TestUpdateNeedsInboundClient_WithThemeID() {
	req := &model.UpdateAgentRequest{InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{ThemeID: "theme-abc"}}
	assert.True(suite.T(), updateNeedsInboundClient(req))
}

func (suite *AgentServiceTestSuite) TestInboundClientIsNeededForACIBAFlow() {
	assert.True(suite.T(), needsInboundClient(&providers.Agent{
		InboundAuthProfile: providers.InboundAuthProfile{CIBAFlowID: "ciba-flow"},
	}))
	assert.True(suite.T(), updateNeedsInboundClient(&model.UpdateAgentRequest{
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{CIBAFlowID: "ciba-flow"},
	}))
	assert.True(suite.T(), updateNeedsInboundClient(&model.UpdateAgentRequest{
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{CIBAFlowHandle: "ciba-flow"},
	}))
}

// --- readSystemAttributes / buildSystemAttributesJSON ---

func (suite *AgentServiceTestSuite) TestReadSystemAttributes_Empty() {
	assert.Equal(suite.T(), model.AgentSystemAttributes{}, readSystemAttributes(nil))
}

func (suite *AgentServiceTestSuite) TestReadSystemAttributes_InvalidJSON() {
	assert.Equal(suite.T(), model.AgentSystemAttributes{}, readSystemAttributes(json.RawMessage("{")))
}

func (suite *AgentServiceTestSuite) TestReadSystemAttributes_AllFields() {
	raw, _ := json.Marshal(map[string]interface{}{
		"description": "desc",
		"owner":       storedOwner("alice", true),
		"clientId":    "cid-123",
		"kind":        providers.AgentKindPersonalAssistant,
	})
	assert.Equal(suite.T(), model.AgentSystemAttributes{
		Description: "desc",
		Owner:       localOwner("alice"),
		ClientID:    "cid-123",
		Kind:        providers.AgentKindPersonalAssistant,
	}, readSystemAttributes(raw))
}

func (suite *AgentServiceTestSuite) TestBuildSystemAttributesJSON_AllFields() {
	sysAttrs := model.AgentSystemAttributes{Description: "d", Owner: localOwner("o"), ClientID: "c", Kind: "x"}
	raw := buildSystemAttributesJSON(sysAttrs, "")
	suite.Require().NotNil(raw)
	assert.Equal(suite.T(), sysAttrs, readSystemAttributes(raw))
}

func (suite *AgentServiceTestSuite) TestBuildSystemAttributesJSON_EmptyFields() {
	raw := buildSystemAttributesJSON(model.AgentSystemAttributes{}, "")
	assert.Nil(suite.T(), raw)
}

// A recorded owner verification is read onto the owner, and is never written back into it.
func (suite *AgentServiceTestSuite) TestOwnerVerifiedAt_ReadOnTheOwnerAndNotStored() {
	raw := json.RawMessage(`{"owner":{"id":"jane@example.com","idType":"email","isLocal":false},` +
		`"attributeVerification":{"owner":{"verifiedAt":"2026-11-09T10:12:00Z"}}}`)

	sysAttrs := readSystemAttributes(raw)

	suite.Require().NotNil(sysAttrs.Owner)
	assert.Equal(suite.T(), "2026-11-09T10:12:00Z", sysAttrs.Owner.VerifiedAt)
	suite.Require().NotNil(sysAttrs.Owner.Verified)
	assert.True(suite.T(), *sysAttrs.Owner.Verified)
	var stored struct {
		Owner map[string]interface{} `json:"owner"`
	}
	suite.Require().NoError(json.Unmarshal(buildSystemAttributesJSON(sysAttrs, ""), &stored))
	assert.NotContains(suite.T(), stored.Owner, "verifiedAt")
	assert.NotContains(suite.T(), stored.Owner, "verified")
	assert.Equal(suite.T(), "2026-11-09T10:12:00Z", sysAttrs.Owner.VerifiedAt, "the read owner is not changed")
}

// An owner that can be verified, without a recorded verification or with one that does not read, reads as
// not verified.
func (suite *AgentServiceTestSuite) TestOwnerVerifiedAt_NotVerified() {
	for name, raw := range map[string]string{
		"none":       `{"owner":{"id":"jane@example.com","idType":"email","isLocal":false}}`,
		"mobile":     `{"owner":{"id":"+94771234567","idType":"mobile","isLocal":false}}`,
		"unreadable": `{"owner":{"id":"jane@example.com","idType":"email","isLocal":false},"attributeVerification":[]}`,
	} {
		suite.Run(name, func() {
			sysAttrs := readSystemAttributes(json.RawMessage(raw))
			suite.Require().NotNil(sysAttrs.Owner)
			assert.Empty(suite.T(), sysAttrs.Owner.VerifiedAt)
			suite.Require().NotNil(sysAttrs.Owner.Verified)
			assert.False(suite.T(), *sysAttrs.Owner.Verified)
		})
	}
}

// An owner that cannot be verified states neither whether nor when it was, even with a recorded verification.
func (suite *AgentServiceTestSuite) TestOwnerVerifiedAt_NotStatedForAnOwnerThatCannotBeVerified() {
	verification := `,"attributeVerification":{"owner":{"verifiedAt":"2026-11-09T10:12:00Z"}}}`
	for name, owner := range map[string]string{
		"local":               `{"owner":{"id":"user-1","idType":"uuid","isLocal":true}`,
		"external subject":    `{"owner":{"id":"sub-1","idType":"uuid","isLocal":false}`,
		"referenced id":       `{"owner":{"id":"var:OWNER_ID","idType":"email","isLocal":false}`,
		"referenced locality": `{"owner":{"id":"jane@example.com","idType":"email","isLocal":"var:OWNER_LOCAL"}`,
	} {
		suite.Run(name, func() {
			sysAttrs := readSystemAttributes(json.RawMessage(owner + verification))
			suite.Require().NotNil(sysAttrs.Owner)
			assert.Nil(suite.T(), sysAttrs.Owner.Verified)
			assert.Empty(suite.T(), sysAttrs.Owner.VerifiedAt)
		})
	}
}

// A caller cannot mark an owner verified.
func (suite *AgentServiceTestSuite) TestNormalizeOwner_IgnoresVerification() {
	verified := true
	owner, svcErr := normalizeOwner(&providers.AgentOwner{ID: "jane@example.com",
		IDType: providers.AgentOwnerIDTypeEmail, IsLocal: providers.AgentOwnerExternal, Verified: &verified,
		VerifiedAt: "2026-11-09T10:12:00Z"}, false)

	suite.Require().Nil(svcErr)
	assert.Nil(suite.T(), owner.Verified)
	assert.Empty(suite.T(), owner.VerifiedAt)
}

// An update that keeps the owner reports the verification the owner keeps; a caller's claim is ignored.
func (suite *AgentServiceTestSuite) TestResolveUpdateOwner_KeepsTheVerificationOfAnUnchangedOwner() {
	verified := true
	current := &providers.AgentOwner{ID: "jane@example.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal, Verified: &verified, VerifiedAt: "2026-11-09T10:12:00Z"}
	requested := &providers.AgentOwner{ID: "jane@example.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal, VerifiedAt: "2020-01-01T00:00:00Z"}

	owner, svcErr := (&agentService{}).resolveUpdateOwner(context.Background(), requested, current, "")

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), "2026-11-09T10:12:00Z", owner.VerifiedAt)
	suite.Require().NotNil(owner.Verified)
	assert.True(suite.T(), *owner.Verified)
}

// An owner written differently that names the same contact keeps its verification, as the stored one does.
func (suite *AgentServiceTestSuite) TestResolveUpdateOwner_KeepsTheVerificationOfTheSameContact() {
	verified := true
	current := &providers.AgentOwner{ID: "jane@example.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal, Verified: &verified, VerifiedAt: "2026-11-09T10:12:00Z"}
	requested := &providers.AgentOwner{ID: "jane@EXAMPLE.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal}

	owner, svcErr := (&agentService{}).resolveUpdateOwner(context.Background(), requested, current, "")

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), "jane@EXAMPLE.com", owner.ID)
	assert.Equal(suite.T(), "2026-11-09T10:12:00Z", owner.VerifiedAt)
	suite.Require().NotNil(owner.Verified)
	assert.True(suite.T(), *owner.Verified)
}

// A changed owner that can be verified starts unverified, whatever the caller claims.
func (suite *AgentServiceTestSuite) TestResolveUpdateOwner_ANewOwnerIsNotVerified() {
	verified := true
	current := &providers.AgentOwner{ID: "jane@example.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal, Verified: &verified, VerifiedAt: "2026-11-09T10:12:00Z"}
	requested := &providers.AgentOwner{ID: "+94771234567", IDType: providers.AgentOwnerIDTypeMobile,
		IsLocal: providers.AgentOwnerExternal, Verified: &verified, VerifiedAt: "2026-11-09T10:12:00Z"}

	owner, svcErr := (&agentService{}).resolveUpdateOwner(context.Background(), requested, current, "")

	suite.Require().Nil(svcErr)
	assert.Empty(suite.T(), owner.VerifiedAt)
	suite.Require().NotNil(owner.Verified)
	assert.False(suite.T(), *owner.Verified)
}

// --- validateBaseFields ---

func (suite *AgentServiceTestSuite) TestValidateBaseFields_MissingType() {
	svcErr := validateBaseFields("")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidAgentType.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateBaseFields_Valid() {
	svcErr := validateBaseFields("type")
	assert.Nil(suite.T(), svcErr)
}

// --- validatePaginationParams ---

func (suite *AgentServiceTestSuite) TestValidatePaginationParams_NegativeLimit() {
	svcErr := validatePaginationParams(-1, 0)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidLimit.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidatePaginationParams_LimitOver100() {
	svcErr := validatePaginationParams(101, 0)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidLimit.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidatePaginationParams_NegativeOffset() {
	svcErr := validatePaginationParams(10, -1)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidOffset.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidatePaginationParams_Valid() {
	svcErr := validatePaginationParams(10, 0)
	assert.Nil(suite.T(), svcErr)
}

// --- CreateAgent ---

func (suite *AgentServiceTestSuite) TestCreateAgent_NilRequest() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.CreateAgent(context.Background(), nil)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidRequestFormat.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_MissingType() {
	svc, _, _, _, _ := suite.setupService()
	req := &providers.Agent{OUID: testOUID}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidAgentType.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_OUNotFound() {
	svc, _, _, mockOU, _ := suite.setupService()
	clearMockCalls(mockOU, "IsOrganizationUnitExists")
	mockOU.On("IsOrganizationUnitExists", mock.Anything, testOUID).Return(false, (*tidcommon.ServiceError)(nil))

	req := &providers.Agent{Type: testAgentType, OUID: testOUID}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOrganizationUnitNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_NameAlreadyExists() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return((*providers.Entity)(nil), entity.ErrAttributeConflict)

	req := &providers.Agent{
		Type: testAgentType, OUID: testOUID, Attributes: json.RawMessage(`{"name":"test-agent"}`),
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAttributeConflict.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_EntityOnly_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	req := &providers.Agent{
		Type: testAgentType,
		OUID: testOUID,
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.JSONEq(suite.T(), `{"name":"test-agent"}`, string(resp.Attributes))
	assert.Equal(suite.T(), testAgentType, resp.Type)

	// No inbound client should be created for entity-only agents.
	mockInbound.AssertNotCalled(suite.T(), "CreateInboundClient")
}

func (suite *AgentServiceTestSuite) TestCreateAgent_GeneratesUUIDWhenNoID() {
	svc, mockEntity, _, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.MatchedBy(func(e *providers.Entity) bool {
		return e.ID != ""
	}), mock.Anything, mock.Anything).Return(createdEntity, nil)

	req := &providers.Agent{Type: testAgentType, OUID: testOUID}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.NotEmpty(suite.T(), resp.ID)
	mockEntity.AssertExpectations(suite.T())
}

func (suite *AgentServiceTestSuite) TestCreateAgent_PresetIDSkipsGeneration() {
	const presetID = "preset-agent-id-abc123"

	svc, mockEntity, _, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	createdEntity.ID = presetID
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.MatchedBy(func(e *providers.Entity) bool {
		return e.ID == presetID
	}), mock.Anything, mock.Anything).Return(createdEntity, nil)

	req := &providers.Agent{ID: presetID, Type: testAgentType, OUID: testOUID}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), presetID, resp.ID)
	mockEntity.AssertExpectations(suite.T())
}

func (suite *AgentServiceTestSuite) TestCreateAgent_WithInboundAuth_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "flow-1", resp.AuthFlowID)
	mockInbound.AssertCalled(suite.T(), "CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_WithLogo_PersistsLogoProperty() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	var capturedClient *inboundmodel.InboundClient
	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			capturedClient = args.Get(1).(*inboundmodel.InboundClient)
		}).Return(nil)

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		LogoURL:            testAgentLogo,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), testAgentLogo, resp.LogoURL)
	suite.Require().NotNil(capturedClient)
	assert.Equal(suite.T(), testAgentLogo, capturedClient.Properties[serverconst.LogoURLPropertyName])
}

func (suite *AgentServiceTestSuite) TestCreateAgent_InvalidLogoURL() {
	svc, _, _, _, _ := suite.setupService()

	req := &providers.Agent{
		Type:    testAgentType,
		OUID:    testOUID,
		LogoURL: "javascript:alert(1)",
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidLogoURL.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_FlowIDResolvedToDefault() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			client := args.Get(1).(*inboundmodel.InboundClient)
			client.AuthFlowID = "default-flow-id"
			client.RegistrationFlowID = "default-reg-flow-id"
		}).Return(nil)

	req := &providers.Agent{
		Type: testAgentType,
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "default-flow-id", resp.AuthFlowID)
	assert.Equal(suite.T(), "default-reg-flow-id", resp.RegistrationFlowID)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_WithOAuth_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "cid-xxx")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	suite.Require().Len(resp.InboundAuthConfig, 1)
	assert.Equal(suite.T(), providers.OAuthInboundAuthType, resp.InboundAuthConfig[0].Type)
	assert.NotEmpty(suite.T(), resp.InboundAuthConfig[0].OAuthConfig.ClientID)
	assert.NotEmpty(suite.T(), resp.InboundAuthConfig[0].OAuthConfig.ClientSecret)
}

// captureCreatedOAuthProfile stubs inbound client creation and returns a pointer to the OAuth profile
// the service hands it.
func (suite *AgentServiceTestSuite) captureCreatedOAuthProfile(
	mockEntity *entitymock.EntityServiceInterfaceMock,
	mockInbound *inboundclientmock.InboundClientServiceInterfaceMock,
) **providers.OAuthProfile {
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", "cid-xxx"), nil)

	captured := new(*providers.OAuthProfile)
	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { *captured = args.Get(2).(*providers.OAuthProfile) }).
		Return(nil)
	return captured
}

func (suite *AgentServiceTestSuite) TestCreateAgent_DelegatedGetsTheDefaultGrants() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	profile := suite.captureCreatedOAuthProfile(mockEntity, mockInbound)

	req := &providers.Agent{
		Type:      testAgentType,
		OUID:      testOUID,
		Delegated: true,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type:        providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{RedirectURIs: []string{"https://app.example.com/cb"}},
			},
		},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	suite.Require().NotNil(*profile)
	assert.Equal(suite.T(), []string{"client_credentials", "authorization_code", "refresh_token"},
		(*profile).GrantTypes)
	assert.Equal(suite.T(), []string{"code"}, (*profile).ResponseTypes)
	assert.True(suite.T(), (*profile).PKCERequired)
	assert.Equal(suite.T(), []string{"https://app.example.com/cb"}, (*profile).RedirectURIs)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_NotDelegatedAlwaysHoldsClientCredentials() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	profile := suite.captureCreatedOAuthProfile(mockEntity, mockInbound)

	req := &providers.Agent{
		Type: testAgentType,
		OUID: testOUID,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes: []providers.GrantType{providers.GrantTypeRefreshToken},
				},
			},
		},
	}
	_, svcErr := svc.CreateAgent(context.Background(), req)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(*profile)
	assert.Equal(suite.T(), []string{"client_credentials", "refresh_token"}, (*profile).GrantTypes)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_DelegatedWithoutADelegationGrantIsRejected() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	req := &providers.Agent{
		Type:      testAgentType,
		OUID:      testOUID,
		Delegated: true,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes: []providers.GrantType{providers.GrantTypeRefreshToken},
				},
			},
		},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingDelegationGrantType.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	mockInbound.AssertNotCalled(suite.T(), "Validate", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_EntityCreationFails() {
	svc, mockEntity, _, _, _ := suite.setupService()

	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return((*providers.Entity)(nil), entity.ErrSchemaValidationFailed)

	req := &providers.Agent{Type: testAgentType, OUID: testOUID}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorSchemaValidationFailed.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_InboundCreationFails_CompensatesEntity() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(inboundclient.ErrOAuthInvalidGrantType)

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, mock.Anything).Return(nil)

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidGrantType.Code, svcErr.Code)
	mockEntity.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_PublicClientWithCIBA_Refused() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(inboundclient.ErrOAuthClientCIBACannotUseNoneAuth)

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, mock.Anything).Return(nil)

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes: []providers.GrantType{
						providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA,
					},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					PublicClient:            true,
					PKCERequired:            true,
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
				},
			},
		},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
	assert.Equal(suite.T(), "error.agentservice.ciba_cannot_use_none_auth_description", svcErr.ErrorDescription.Key)
	mockEntity.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

// --- GetAgent ---

func (suite *AgentServiceTestSuite) TestGetAgent_EmptyID() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgent(context.Background(), "", false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingAgentID.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_NotFound() {
	svc, _, _, _, _ := suite.setupService()
	// Default mock returns ErrEntityNotFound.
	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_WrongCategory() {
	svc, mockEntity, _, _, _ := suite.setupService()

	wrongCatEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	wrongCatEntity.Category = providers.EntityCategoryUser

	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(wrongCatEntity, nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_Success_NoInbound() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := withKind(buildAgentEntityFixture(testAgentName, "desc", "alice", ""),
		providers.AgentKindPersonalAssistant)

	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), testAgentID, resp.ID)
	assert.JSONEq(suite.T(), `{"name":"test-agent"}`, string(resp.Attributes))
	assert.Equal(suite.T(), "desc", resp.Description)
	assert.Equal(suite.T(), localOwner("alice"), resp.Owner)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, resp.Kind)
	assert.Nil(suite.T(), resp.InboundAuthConfig)
}

func (suite *AgentServiceTestSuite) TestGetAgent_Success_WithOAuth() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "cid-123")

	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	inboundRec := &inboundmodel.InboundClient{ID: testAgentID, AuthFlowID: "flow-1"}
	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).Return(inboundRec, nil)

	oauthProfile := &providers.OAuthProfile{
		GrantTypes: []string{"client_credentials"},
	}
	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(oauthProfile, nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "flow-1", resp.AuthFlowID)
	suite.Require().Len(resp.InboundAuthConfig, 1)
	// ClientSecret is structurally absent on the GET response (OAuthConfig has no field).
	assert.Equal(suite.T(), "cid-123", resp.InboundAuthConfig[0].OAuthConfig.ClientID)
}

func (suite *AgentServiceTestSuite) TestGetAgent_ReturnsLogoFromProperties() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	inboundRec := &inboundmodel.InboundClient{
		ID:         testAgentID,
		AuthFlowID: "flow-1",
		Properties: map[string]interface{}{serverconst.LogoURLPropertyName: testAgentLogo},
	}
	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).Return(inboundRec, nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), testAgentLogo, resp.LogoURL)
}

// --- DeleteAgent ---

func (suite *AgentServiceTestSuite) TestDeleteAgent_EmptyID() {
	svc, _, _, _, _ := suite.setupService()
	svcErr := svc.DeleteAgent(context.Background(), "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingAgentID.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_NotFound() {
	svc, _, _, _, _ := suite.setupService()
	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_Success_NoInboundClient() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).
		Return(inboundclient.ErrInboundClientNotFound)

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, testAgentID).Return(nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	assert.Nil(suite.T(), svcErr)
	mockEntity.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, testAgentID)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_Success_WithInboundClient() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "cid-abc")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).Return(nil)

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, testAgentID).Return(nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	assert.Nil(suite.T(), svcErr)
	mockInbound.AssertCalled(suite.T(), "DeleteInboundClient", mock.Anything, testAgentID)
	mockEntity.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, testAgentID)
}

// --- GetAgentList ---

func (suite *AgentServiceTestSuite) TestGetAgentList_InvalidLimit() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentList(context.Background(), -1, 0, nil, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidLimit.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_Success() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := withKind(buildAgentEntityFixture(testAgentName, "desc", "alice", ""),
		providers.AgentKindPersonalAssistant)
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 30, 0, mock.Anything).
		Return([]providers.Entity{*agentEntity}, nil)
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(1, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 0, 0, nil, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	suite.Require().Len(resp.Agents, 1)
	assert.JSONEq(suite.T(), `{"name":"test-agent"}`, string(resp.Agents[0].Attributes))
	assert.Equal(suite.T(), new(true), resp.Agents[0].IsOwnedByOU)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, resp.Agents[0].Kind)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_ReturnsLogoFromInboundClients() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 30, 0, mock.Anything).
		Return([]providers.Entity{*agentEntity}, nil)
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(1, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{
			ID:         testAgentID,
			Properties: map[string]interface{}{serverconst.LogoURLPropertyName: testAgentLogo},
		}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 0, 0, nil, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	suite.Require().Len(resp.Agents, 1)
	assert.Equal(suite.T(), testAgentLogo, resp.Agents[0].LogoURL)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_LogoLookupError_StillReturns() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 30, 0, mock.Anything).
		Return([]providers.Entity{*agentEntity}, nil)
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(1, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return((*inboundmodel.InboundClient)(nil), assert.AnError)

	resp, svcErr := svc.GetAgentList(context.Background(), 0, 0, nil, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	suite.Require().Len(resp.Agents, 1)
	assert.Empty(suite.T(), resp.Agents[0].LogoURL)
}

// --- GetAgentGroups ---

func (suite *AgentServiceTestSuite) TestGetAgentGroups_EmptyID() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentGroups(context.Background(), "", 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingAgentID.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_AgentNotFound() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_Success() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(2, nil)

	clearMockCalls(mockEntity, "GetEntityGroups")
	mockEntity.On("GetEntityGroups", mock.Anything, testAgentID, 10, 0).
		Return([]providers.EntityGroup{
			{ID: "g1", Name: "group-one", OUID: testOUID},
			{ID: "g2", Name: "group-two", OUID: testOUID},
		}, nil)

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 2, resp.TotalResults)
	assert.Len(suite.T(), resp.Groups, 2)
}

// --- GetAgentRoles ---

func (suite *AgentServiceTestSuite) TestGetAgentRoles_EmptyID() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentRoles(context.Background(), "", 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingAgentID.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_AgentNotFound() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_DirectAndGroupInherited() {
	svc, mockEntity, _, _, mockRole := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(1, nil)

	clearMockCalls(mockEntity, "GetEntityGroups")
	mockEntity.On("GetEntityGroups", mock.Anything, testAgentID, 1, 0).
		Return([]providers.EntityGroup{{ID: "g1", Name: "group-one", OUID: testOUID}}, nil)

	mockRole.On("GetUserRoles", mock.Anything, testAgentID, []string{"g1"}, "").
		Return([]string{"order-service-reader", "platform-agent"}, nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 2, resp.TotalResults)
	assert.Equal(suite.T(), []string{"order-service-reader", "platform-agent"}, resp.Roles)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_NoGroups() {
	svc, mockEntity, _, _, mockRole := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(0, nil)

	mockRole.On("GetUserRoles", mock.Anything, testAgentID, []string{}, "").
		Return([]string{"order-service-reader"}, nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	assert.Equal(suite.T(), []string{"order-service-reader"}, resp.Roles)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_Pagination() {
	svc, mockEntity, _, _, mockRole := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(0, nil)

	mockRole.On("GetUserRoles", mock.Anything, testAgentID, []string{}, "").
		Return([]string{"role-a", "role-b", "role-c"}, nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 1, 1)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 3, resp.TotalResults)
	assert.Equal(suite.T(), []string{"role-b"}, resp.Roles)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_InvalidPagination() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, -1, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidLimit.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_DefaultLimit() {
	svc, mockEntity, _, _, mockRole := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(0, nil)

	mockRole.On("GetUserRoles", mock.Anything, testAgentID, []string{}, "").
		Return([]string{}, nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 0, 0)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_EntityStoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return((*providers.Entity)(nil), errors.New("db error"))

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_WrongCategory() {
	svc, mockEntity, _, _, _ := suite.setupService()

	wrongCatEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	wrongCatEntity.Category = providers.EntityCategoryUser
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(wrongCatEntity, nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_CountError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).
		Return(0, errors.New("db error"))

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_GroupListError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(1, nil)

	clearMockCalls(mockEntity, "GetEntityGroups")
	mockEntity.On("GetEntityGroups", mock.Anything, testAgentID, 1, 0).
		Return(nil, errors.New("db error"))

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_RoleServiceError() {
	svc, mockEntity, _, _, mockRole := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(0, nil)

	mockRole.On("GetUserRoles", mock.Anything, testAgentID, []string{}, "").
		Return(nil, &tidcommon.InternalServerError)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_OffsetBeyondTotal() {
	svc, mockEntity, _, _, mockRole := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(0, nil)

	mockRole.On("GetUserRoles", mock.Anything, testAgentID, []string{}, "").
		Return([]string{"role-a"}, nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 50)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	assert.Empty(suite.T(), resp.Roles)
}

// --- UpdateAgent ---

func (suite *AgentServiceTestSuite) TestUpdateAgent_EmptyID() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.UpdateAgent(context.Background(), "", &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingAgentID.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_NilRequest() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, nil)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidRequestFormat.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_AgentNotFound() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_Success_EntityOnly() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Attributes: json.RawMessage(`{"name":"test-agent"}`),
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.JSONEq(suite.T(), `{"name":"test-agent"}`, string(resp.Attributes))
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_FlowIDResolvedToDefault() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, mock.Anything).
		Return(&inboundmodel.InboundClient{}, nil)

	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			client := args.Get(1).(*inboundmodel.InboundClient)
			client.AuthFlowID = "default-flow-id"
			client.RegistrationFlowID = "default-reg-flow-id"
		}).Return(nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "default-flow-id", resp.AuthFlowID)
	assert.Equal(suite.T(), "default-reg-flow-id", resp.RegistrationFlowID)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_PublicClientWithCIBA_Refused() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, mock.Anything).
		Return(&inboundmodel.InboundClient{}, nil)

	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(inboundclient.ErrOAuthClientCIBACannotUseNoneAuth)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes: []providers.GrantType{
						providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA,
					},
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					PublicClient:            true,
					PKCERequired:            true,
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodNone,
				},
			},
		},
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidOAuthConfiguration.Code, svcErr.Code)
	assert.Equal(suite.T(), "error.agentservice.ciba_cannot_use_none_auth_description", svcErr.ErrorDescription.Key)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ResolvesAuthFlowHandle() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, mock.Anything).
		Return(&inboundmodel.InboundClient{}, nil)

	clearMockCalls(mockInbound, "ResolveInboundAuthProfileHandles")
	mockInbound.On("ResolveInboundAuthProfileHandles", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			profile := args.Get(1).(*providers.InboundAuthProfile)
			assert.Equal(suite.T(), "wayfinder-agent-auth-flow", profile.AuthFlowHandle)
			profile.AuthFlowID = "resolved-auth-flow-id"
		}).Return(nil)

	var capturedAuthFlowID string
	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			client := args.Get(1).(*inboundmodel.InboundClient)
			capturedAuthFlowID = client.AuthFlowID
		}).Return(nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{
			AuthFlowHandle: "wayfinder-agent-auth-flow",
		},
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "resolved-auth-flow-id", capturedAuthFlowID)
	assert.Equal(suite.T(), "resolved-auth-flow-id", resp.AuthFlowID)
	mockInbound.AssertNotCalled(suite.T(), "DeleteInboundClient", mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ResolveHandlesFails_NonFKError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, mock.Anything).
		Return(&inboundmodel.InboundClient{}, nil)

	clearMockCalls(mockInbound, "ResolveInboundAuthProfileHandles")
	mockInbound.On("ResolveInboundAuthProfileHandles", mock.Anything, mock.Anything).
		Return(errors.New("resolve boom"))

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{
			AuthFlowHandle: "wayfinder-agent-auth-flow",
		},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	})
	suite.Require().Nil(resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// --- owner validation ---

func (suite *AgentServiceTestSuite) TestValidateOwnerExists_Empty() {
	svc, _, _, _, _ := suite.setupService()
	owner, svcErr := svc.validateOwnerExists(context.Background(), "")
	assert.Nil(suite.T(), owner)
	assert.Nil(suite.T(), svcErr)
}

func (suite *AgentServiceTestSuite) TestValidateOwnerExists_NotFound() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "missing-owner").
		Return((*providers.Entity)(nil), entity.ErrEntityNotFound)

	_, svcErr := svc.validateOwnerExists(context.Background(), "missing-owner")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOwnerNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateOwnerExists_StoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "owner-x").
		Return((*providers.Entity)(nil), errors.New("db error"))

	_, svcErr := svc.validateOwnerExists(context.Background(), "owner-x")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateOwnerExists_Success() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "owner-y").
		Return(&providers.Entity{ID: "owner-y"}, nil)

	owner, svcErr := svc.validateOwnerExists(context.Background(), "owner-y")
	assert.Nil(suite.T(), svcErr)
	assert.NotNil(suite.T(), owner)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_OwnerNotFound() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "ghost").
		Return((*providers.Entity)(nil), entity.ErrEntityNotFound)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Owner: localOwner("ghost"),
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOwnerNotFound.Code, svcErr.Code)
}

// personalAgentCreateRequest returns a personal agent create request with an authorization code
// OAuth profile, as an import would pass it.
func personalAgentCreateRequest(owner string, grants ...providers.GrantType) *providers.Agent {
	return &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		Owner:              localOwner(owner),
		Kind:               providers.AgentKindPersonalAssistant,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              grants,
					ResponseTypes:           []providers.ResponseType{providers.ResponseTypeCode},
					RedirectURIs:            []string{"https://agent.example.com/callback"},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_PersonalAgent_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "user-1").
		Return(&providers.Entity{ID: "user-1", Category: providers.EntityCategoryUser}, nil)

	var storedSysAttrs model.AgentSystemAttributes
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.MatchedBy(func(e *providers.Entity) bool {
		storedSysAttrs = readSystemAttributes(e.SystemAttributes)
		return true
	}), mock.Anything, mock.Anything).Return(buildAgentEntityFixture(testAgentName, "", "user-1", ""), nil)
	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	resp, svcErr := svc.CreateAgent(context.Background(), personalAgentCreateRequest("user-1",
		providers.GrantTypeAuthorizationCode, providers.GrantTypeCIBA, providers.GrantTypeRefreshToken))
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, resp.Kind)
	assert.Equal(suite.T(), localOwner("user-1"), storedSysAttrs.Owner)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, storedSysAttrs.Kind)
}

// A personal agent's login flow is the one given; with none, the shipped personal agent login flow.
func (suite *AgentServiceTestSuite) TestApplyPersonalAgentSetup_LoginFlow() {
	for name, tc := range map[string]struct {
		flowID, flowHandle string
		wantID, wantHandle string
	}{
		"given flow ID kept":     {flowID: "flow-1", wantID: "flow-1"},
		"given flow handle kept": {flowHandle: "caller-flow", wantHandle: "caller-flow"},
		"shipped fallback":       {wantHandle: personalAgentAuthFlowHandle},
	} {
		suite.Run(name, func() {
			svc, _, _, _, _ := suite.setupService()
			agent := personalAgentCreateRequest("user-1", providers.GrantTypeAuthorizationCode)
			agent.AuthFlowID, agent.AuthFlowHandle = tc.flowID, tc.flowHandle

			suite.Require().Nil(svc.applyPersonalAgentSetup(agent))
			assert.Equal(suite.T(), tc.wantID, agent.AuthFlowID)
			assert.Equal(suite.T(), tc.wantHandle, agent.AuthFlowHandle)
		})
	}
}

// Consent is asked on every authorization unless the caller says otherwise.
func (suite *AgentServiceTestSuite) TestApplyPersonalAgentSetup_AlwaysPrompt() {
	svc, _, _, _, _ := suite.setupService()
	notGiven := personalAgentCreateRequest("user-1", providers.GrantTypeAuthorizationCode)
	suite.Require().Nil(svc.applyPersonalAgentSetup(notGiven))
	suite.Require().NotNil(notGiven.LoginConsent.AlwaysPrompt)
	assert.True(suite.T(), *notGiven.LoginConsent.AlwaysPrompt)

	off := false
	given := personalAgentCreateRequest("user-1", providers.GrantTypeAuthorizationCode)
	given.LoginConsent = &providers.LoginConsentConfig{ValidityPeriod: 60, AlwaysPrompt: &off}
	suite.Require().Nil(svc.applyPersonalAgentSetup(given))
	assert.False(suite.T(), *given.LoginConsent.AlwaysPrompt, "an explicit false is kept")
	assert.Equal(suite.T(), int64(60), given.LoginConsent.ValidityPeriod)
}

// The OAuth client is completed: added when missing, the authorization code grant by default, response type
// code and PKCE with that grant, and the authentication method from the key.
func (suite *AgentServiceTestSuite) TestApplyPersonalAgentSetup_OAuthConfig() {
	svc, _, _, _, _ := suite.setupService()
	withKey := func(certificate *providers.Certificate) *providers.Agent {
		agent := personalAgentCreateRequest("user-1")
		agent.InboundAuthConfig[0].OAuthConfig.Certificate = certificate
		return agent
	}
	for name, tc := range map[string]struct {
		agent      *providers.Agent
		wantGrants []providers.GrantType
		wantMethod providers.TokenEndpointAuthMethod
		wantPKCE   bool
	}{
		"no OAuth config": {agent: &providers.Agent{Type: testAgentType, OUID: testOUID, Owner: localOwner("user-1"),
			Kind: providers.AgentKindPersonalAssistant},
			wantGrants: []providers.GrantType{providers.GrantTypeAuthorizationCode},
			wantMethod: providers.TokenEndpointAuthMethodClientSecretBasic, wantPKCE: true},
		"given grants kept": {agent: personalAgentCreateRequest("user-1", providers.GrantTypeAuthorizationCode,
			providers.GrantTypeRefreshToken),
			wantGrants: []providers.GrantType{providers.GrantTypeAuthorizationCode, providers.GrantTypeRefreshToken},
			wantMethod: providers.TokenEndpointAuthMethodClientSecretBasic, wantPKCE: true},
		"CIBA only": {agent: personalAgentCreateRequest("user-1", providers.GrantTypeCIBA),
			wantGrants: []providers.GrantType{providers.GrantTypeCIBA},
			wantMethod: providers.TokenEndpointAuthMethodClientSecretBasic},
		"public key": {agent: withKey(&providers.Certificate{Type: providers.CertificateTypeJWKS,
			Value: `{"keys":[{"kty":"EC"}]}`}),
			wantGrants: []providers.GrantType{providers.GrantTypeAuthorizationCode},
			wantMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT, wantPKCE: true},
		"JWKS URI": {agent: withKey(&providers.Certificate{Type: providers.CertificateTypeJWKSURI,
			Value: "https://agent.example.com/jwks.json"}),
			wantGrants: []providers.GrantType{providers.GrantTypeAuthorizationCode},
			wantMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT, wantPKCE: true},
	} {
		suite.Run(name, func() {
			suite.Require().Nil(svc.applyPersonalAgentSetup(tc.agent))
			suite.Require().Len(tc.agent.InboundAuthConfig, 1)
			cfg := tc.agent.InboundAuthConfig[0].OAuthConfig
			suite.Require().NotNil(cfg)
			assert.Equal(suite.T(), tc.wantGrants, cfg.GrantTypes)
			assert.Equal(suite.T(), tc.wantMethod, cfg.TokenEndpointAuthMethod)
			assert.Equal(suite.T(), tc.wantPKCE, cfg.PKCERequired)
			if tc.wantPKCE {
				assert.Equal(suite.T(), []providers.ResponseType{providers.ResponseTypeCode}, cfg.ResponseTypes)
			}
		})
	}
}

// A key that cannot be used, or a grant outside the personal set, is refused.
func (suite *AgentServiceTestSuite) TestApplyPersonalAgentSetup_Refusals() {
	svc, _, _, _, _ := suite.setupService()
	withKey := func(certificate *providers.Certificate) *providers.Agent {
		agent := personalAgentCreateRequest("user-1", providers.GrantTypeAuthorizationCode)
		agent.InboundAuthConfig[0].OAuthConfig.Certificate = certificate
		return agent
	}
	for name, tc := range map[string]struct {
		agent    *providers.Agent
		wantCode string
	}{
		"public key without keys": {agent: withKey(&providers.Certificate{Type: providers.CertificateTypeJWKS,
			Value: `{"keys":[]}`}), wantCode: ErrorInvalidPublicKey.Code},
		"public key that is not JSON": {agent: withKey(&providers.Certificate{Type: providers.CertificateTypeJWKS,
			Value: "not-json"}), wantCode: ErrorInvalidPublicKey.Code},
		"plain HTTP JWKS URI": {agent: withKey(&providers.Certificate{Type: providers.CertificateTypeJWKSURI,
			Value: "http://agent.example.com/jwks.json"}), wantCode: ErrorInvalidJWKSURI.Code},
		"private address JWKS URI": {agent: withKey(&providers.Certificate{Type: providers.CertificateTypeJWKSURI,
			Value: "https://127.0.0.1/jwks.json"}), wantCode: ErrorInvalidJWKSURI.Code},
		"client credentials": {agent: personalAgentCreateRequest("user-1", providers.GrantTypeClientCredentials),
			wantCode: ErrorGrantTypeNotAllowedForPersonalAgent.Code},
		"two OAuth configs": {agent: &providers.Agent{Kind: providers.AgentKindPersonalAssistant,
			InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
				{Type: providers.OAuthInboundAuthType}, {Type: providers.OAuthInboundAuthType},
			}}, wantCode: ErrorMultipleOAuthConfigs.Code},
	} {
		suite.Run(name, func() {
			svcErr := svc.applyPersonalAgentSetup(tc.agent)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tc.wantCode, svcErr.Code)
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_PersonalAgent_OwnerRefusals() {
	tests := []struct {
		name       string
		owner      *providers.AgentOwner
		ownerEnt   *providers.Entity
		ownerErr   error
		suspended  bool
		suspendErr *tidcommon.ServiceError
		wantCode   string
	}{
		{name: "missing owner", wantCode: ErrorOwnerNotFound.Code},
		{name: "external owner", owner: externalOwner("user-1", providers.AgentOwnerIDTypeUUID),
			wantCode: ErrorInvalidOwner.Code},
		{name: "owner not found", owner: localOwner("ghost"), ownerErr: entity.ErrEntityNotFound,
			wantCode: ErrorOwnerNotFound.Code},
		{name: "owner is an agent", owner: localOwner("agent-2"),
			ownerEnt: &providers.Entity{ID: "agent-2", Category: providers.EntityCategoryAgent},
			wantCode: ErrorOwnerNotFound.Code},
		{name: "owner lookup fails", owner: localOwner("user-1"), ownerErr: errors.New("db down"),
			wantCode: tidcommon.InternalServerError.Code},
		{name: "owner is suspended", owner: localOwner("user-1"),
			ownerEnt: &providers.Entity{ID: "user-1", Category: providers.EntityCategoryUser}, suspended: true,
			wantCode: ErrorOwnerSuspended.Code},
		{name: "owner suspension check fails", owner: localOwner("user-1"),
			ownerEnt:   &providers.Entity{ID: "user-1", Category: providers.EntityCategoryUser},
			suspendErr: &tidcommon.InternalServerError, wantCode: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			if tc.owner != nil && tc.owner.Local() {
				clearMockCalls(mockEntity, "GetEntityProfile")
				mockEntity.On("GetEntityProfile", mock.Anything, tc.owner.ID).Return(tc.ownerEnt, tc.ownerErr)
			}
			if tc.suspended || tc.suspendErr != nil {
				governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
				hold := providers.AccessRefusalReason("")
				if tc.suspended {
					hold = providers.AccessRefusalReasonSuspended
				}
				governance.EXPECT().AccessHold(mock.Anything, tc.owner.ID).Return(hold, tc.suspendErr).Once()
				svc.governance = governance
			}
			req := personalAgentCreateRequest("", providers.GrantTypeAuthorizationCode)
			req.Owner = tc.owner

			resp, svcErr := svc.CreateAgent(context.Background(), req)
			assert.Nil(suite.T(), resp)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tc.wantCode, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "CreateEntity",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_PersonalAgent_GrantRefusals() {
	tests := []struct {
		name   string
		grants []providers.GrantType
	}{
		{name: "client credentials", grants: []providers.GrantType{providers.GrantTypeClientCredentials}},
		{name: "token exchange", grants: []providers.GrantType{
			providers.GrantTypeAuthorizationCode, providers.GrantTypeTokenExchange}},
		{name: "jwt bearer", grants: []providers.GrantType{providers.GrantTypeJWTBearer}},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()

			resp, svcErr := svc.CreateAgent(context.Background(),
				personalAgentCreateRequest("user-1", tc.grants...))
			assert.Nil(suite.T(), resp)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), ErrorGrantTypeNotAllowedForPersonalAgent.Code, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "CreateEntity",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// An unknown kind is refused before anything is created, so a typo cannot create an ordinary agent.
func (suite *AgentServiceTestSuite) TestCreateAgent_UnknownKindRefused() {
	svc, mockEntity, _, _, _ := suite.setupService()

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Kind: "personal_assistant",
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidKind.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_OwnerChanged_OwnerNotFound() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "current-owner", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)
	mockEntity.On("GetEntityProfile", mock.Anything, "new-owner").
		Return((*providers.Entity)(nil), entity.ErrEntityNotFound)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Owner: localOwner("new-owner"),
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOwnerNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_OwnerChanged_Success() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "current-owner", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)
	mockEntity.On("GetEntityProfile", mock.Anything, "new-owner").
		Return(&providers.Entity{ID: "new-owner"}, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Owner: localOwner("new-owner"),
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), localOwner("new-owner"), resp.Owner)
}

func (suite *AgentServiceTestSuite) TestNormalizeOwner() {
	cases := []struct {
		name    string
		owner   *providers.AgentOwner
		want    *providers.AgentOwner
		wantErr bool
	}{
		{name: "nil stays nil", owner: nil, want: nil},
		{name: "defaults to a local uuid", owner: &providers.AgentOwner{ID: " user-1 "},
			want: localOwner("user-1")},
		{name: "external email", owner: externalOwner("alice@example.com", providers.AgentOwnerIDTypeEmail),
			want: externalOwner("alice@example.com", providers.AgentOwnerIDTypeEmail)},
		{name: "external mobile", owner: externalOwner("+94771234567", providers.AgentOwnerIDTypeMobile),
			want: externalOwner("+94771234567", providers.AgentOwnerIDTypeMobile)},
		{name: "external subject that is not a uuid",
			owner: externalOwner("auth0|123", providers.AgentOwnerIDTypeUUID),
			want:  externalOwner("auth0|123", providers.AgentOwnerIDTypeUUID)},
		{name: "longest id", owner: externalOwner(strings.Repeat("a", 256), providers.AgentOwnerIDTypeUUID),
			want: externalOwner(strings.Repeat("a", 256), providers.AgentOwnerIDTypeUUID)},
		{name: "longest id in characters",
			owner: externalOwner(strings.Repeat("é", 256), providers.AgentOwnerIDTypeUUID),
			want:  externalOwner(strings.Repeat("é", 256), providers.AgentOwnerIDTypeUUID)},
		{name: "no id", owner: &providers.AgentOwner{ID: "  "}, wantErr: true},
		{name: "id too long", owner: externalOwner(strings.Repeat("a", 257), providers.AgentOwnerIDTypeUUID),
			wantErr: true},
		{name: "email that is not an address",
			owner: externalOwner("not-an-email", providers.AgentOwnerIDTypeEmail), wantErr: true},
		{name: "email with a display name",
			owner: externalOwner("Alice <alice@example.com>", providers.AgentOwnerIDTypeEmail), wantErr: true},
		{name: "mobile without a country code",
			owner: externalOwner("0771234567", providers.AgentOwnerIDTypeMobile), wantErr: true},
		{name: "mobile with formatting",
			owner: externalOwner("+94 77 123 4567", providers.AgentOwnerIDTypeMobile), wantErr: true},
		{name: "unknown id type", owner: externalOwner("x", "username"), wantErr: true},
		{name: "local owner by email",
			owner: &providers.AgentOwner{ID: "a@example.com",
				IDType: providers.AgentOwnerIDTypeEmail}, wantErr: true},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			got, svcErr := normalizeOwner(tc.owner, false)
			if tc.wantErr {
				suite.Require().NotNil(svcErr)
				suite.Equal(ErrorInvalidOwner.Code, svcErr.Code)
				return
			}
			suite.Nil(svcErr)
			suite.Equal(tc.want, got)
		})
	}
}

func (suite *AgentServiceTestSuite) TestNormalizeOwner_References() {
	const (
		idRef       = "var:AGENT__0198F3A17C2E7B109A445D3E8F21C6B7__ID"
		idTypeRef   = providers.AgentOwnerIDType("var:AGENT__0198F3A17C2E7B109A445D3E8F21C6B7__ID_TYPE")
		localityRef = providers.AgentOwnerLocality("var:AGENT__0198F3A17C2E7B109A445D3E8F21C6B7__IS_LOCAL")
	)
	allRefs := &providers.AgentOwner{ID: idRef, IDType: idTypeRef, IsLocal: localityRef}
	cases := []struct {
		name            string
		owner           *providers.AgentOwner
		keepsReferences bool
		want            *providers.AgentOwner
	}{
		{name: "every value a reference is kept", owner: allRefs, keepsReferences: true, want: allRefs},
		{name: "a referenced locality with a given email is kept",
			owner: &providers.AgentOwner{ID: "a@example.com", IDType: providers.AgentOwnerIDTypeEmail,
				IsLocal: localityRef}, keepsReferences: true,
			want: &providers.AgentOwner{ID: "a@example.com", IDType: providers.AgentOwnerIDTypeEmail,
				IsLocal: localityRef}},
		{name: "a referenced id of a local owner is kept",
			owner: &providers.AgentOwner{ID: idRef}, keepsReferences: true,
			want: &providers.AgentOwner{ID: idRef, IDType: providers.AgentOwnerIDTypeUUID,
				IsLocal: providers.AgentOwnerLocal}},
		{name: "a referenced id type with a given local owner is kept",
			owner: &providers.AgentOwner{ID: "user-1", IDType: idTypeRef,
				IsLocal: providers.AgentOwnerLocal}, keepsReferences: true,
			want: &providers.AgentOwner{ID: "user-1", IDType: idTypeRef,
				IsLocal: providers.AgentOwnerLocal}},
		{name: "a given value beside a reference is still checked",
			owner: &providers.AgentOwner{ID: "not-an-email", IDType: providers.AgentOwnerIDTypeEmail,
				IsLocal: localityRef}, keepsReferences: true},
		{name: "a local owner by email beside a referenced id is refused",
			owner: &providers.AgentOwner{ID: idRef, IDType: providers.AgentOwnerIDTypeEmail,
				IsLocal: providers.AgentOwnerLocal}, keepsReferences: true},
		{name: "a secret reference is not kept",
			owner: &providers.AgentOwner{ID: "user-1", IsLocal: "sec:AGENT__X__IS_LOCAL"}, keepsReferences: true},
		{name: "an owner ID that is a secret reference is refused where references are kept",
			owner: externalOwner("sec:API_KEY", providers.AgentOwnerIDTypeUUID), keepsReferences: true},
		{name: "an owner ID that is a secret reference is refused where references are not kept",
			owner: externalOwner("sec:API_KEY", providers.AgentOwnerIDTypeUUID)},
		{name: "an ID type that is a secret reference is refused",
			owner: &providers.AgentOwner{ID: "user-1", IDType: "sec:AGENT__X__ID_TYPE"}, keepsReferences: true},
		{name: "a referenced locality is refused where references are not kept",
			owner: &providers.AgentOwner{ID: "user-1", IsLocal: localityRef}},
		{name: "a referenced id type is refused where references are not kept",
			owner: &providers.AgentOwner{ID: "user-1", IDType: idTypeRef}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			got, svcErr := normalizeOwner(tc.owner, tc.keepsReferences)
			if tc.want == nil {
				suite.Require().NotNil(svcErr)
				suite.Equal(ErrorInvalidOwner.Code, svcErr.Code)
				return
			}
			suite.Nil(svcErr)
			suite.Equal(tc.want, got)
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_ExternalOwner_StoredWithoutLookup() {
	svc, mockEntity, _, _, _ := suite.setupService()
	owner := externalOwner("alice@example.com", providers.AgentOwnerIDTypeEmail)

	var stored *providers.Entity
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { stored = args.Get(1).(*providers.Entity) }).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Owner: owner,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(unverifiedOwner(owner), resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, owner.ID)
	suite.Require().NotNil(stored)
	suite.Equal(unverifiedOwner(owner), readSystemAttributes(stored.SystemAttributes).Owner)
}

// unverifiedOwner is the owner as a read states it: an owner that can be verified, not yet verified.
func unverifiedOwner(owner *providers.AgentOwner) *providers.AgentOwner {
	read := *owner
	verified := false
	read.Verified = &verified
	return &read
}

// On a control plane, an owner given by references is stored as given and never looked up, so its
// export refers to the values each deployment holds.
func (suite *AgentServiceTestSuite) TestCreateAgent_OwnerByReferenceKeptWhereReferencesAreKept() {
	svc, mockEntity, _, _, _ := suite.setupService()
	svc.keepsReferences = true
	owner := &providers.AgentOwner{ID: "var:AGENT__A__ID", IDType: "var:AGENT__A__ID_TYPE",
		IsLocal: "var:AGENT__A__IS_LOCAL"}
	var stored *providers.Entity
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { stored = args.Get(1).(*providers.Entity) }).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Owner: owner,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(owner, resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, owner.ID)
	suite.Require().NotNil(stored)
	suite.Equal(owner, readSystemAttributes(stored.SystemAttributes).Owner)
}

// A referenced ID of a local owner is not looked up either: no user here is named by it.
func (suite *AgentServiceTestSuite) TestCreateAgent_LocalOwnerByReferencedIDNotLookedUp() {
	svc, mockEntity, _, _, _ := suite.setupService()
	svc.keepsReferences = true
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	_, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Owner: localOwner("var:AGENT__A__ID"),
	})
	suite.Require().Nil(svcErr)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "var:AGENT__A__ID")
}

// Where references are not kept, a referenced locality is not a value the owner can be stored with.
func (suite *AgentServiceTestSuite) TestCreateAgent_OwnerByReferenceRefusedWhereReferencesAreNotKept() {
	svc, _, _, _, _ := suite.setupService()

	_, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID,
		Owner: &providers.AgentOwner{ID: "user-1", IsLocal: "var:AGENT__A__IS_LOCAL"},
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidOwner.Code, svcErr.Code)
}

// An external uuid owner is stored as given, even when its ID is also an entity of this deployment: it
// names a person in another identity system, so it is never looked up.
func (suite *AgentServiceTestSuite) TestCreateAgent_ExternalUUIDOwner_StoredWithoutLookup() {
	svc, mockEntity, _, _, _ := suite.setupService()
	owner := externalOwner("user-1", providers.AgentOwnerIDTypeUUID)
	clearMockCalls(mockEntity, "GetEntityProfile")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("GetEntityProfile", mock.Anything, "user-1").Return(&providers.Entity{ID: "user-1"}, nil).Maybe()
	var stored *providers.Entity
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { stored = args.Get(1).(*providers.Entity) }).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Owner: owner,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(owner, resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "user-1")
	suite.Require().NotNil(stored)
	suite.Equal(owner, readSystemAttributes(stored.SystemAttributes).Owner)
}

// The management API key is not a person, so an agent it creates without an owner has none.
func (suite *AgentServiceTestSuite) TestCreateAgent_NoOwner_ManagementAPIKeyLeavesNoOwner() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)
	ctx := security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("management-api-key", "", "", nil, nil))

	resp, svcErr := svc.CreateAgent(ctx, &providers.Agent{Type: testAgentType, OUID: testOUID})
	suite.Require().Nil(svcErr)
	suite.Nil(resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "management-api-key")
}

func (suite *AgentServiceTestSuite) TestCreateAgent_InvalidOwner() {
	svc, _, _, _, _ := suite.setupService()

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Owner: &providers.AgentOwner{ID: ""},
	})
	suite.Nil(resp)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidOwner.Code, svcErr.Code)
}

// A self-issued caller whose subject is an entity of this deployment becomes a local owner.
func (suite *AgentServiceTestSuite) TestCreateAgent_NoOwner_SelfIssuedEntityIsLocalOwner() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "admin-1").Return(&providers.Entity{ID: "admin-1"}, nil)
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(suite.selfIssuedCallerContext("admin-1"),
		&providers.Agent{Type: testAgentType, OUID: testOUID})
	suite.Require().Nil(svcErr)
	suite.Equal(localOwner("admin-1"), resp.Owner)
}

// A self-issued token can carry a subject that is not an entity here, such as the external subject of
// a JWT bearer grant, so that caller becomes an external owner.
func (suite *AgentServiceTestSuite) TestCreateAgent_NoOwner_SelfIssuedUnknownSubjectIsExternalOwner() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(suite.selfIssuedCallerContext("external-sub"),
		&providers.Agent{Type: testAgentType, OUID: testOUID})
	suite.Require().Nil(svcErr)
	suite.Equal(externalOwner("external-sub", providers.AgentOwnerIDTypeUUID), resp.Owner)
	mockEntity.AssertCalled(suite.T(), "GetEntityProfile", mock.Anything, "external-sub")
}

// A caller whose token this deployment did not issue is external without a lookup, even when its
// subject happens to match a local entity.
func (suite *AgentServiceTestSuite) TestCreateAgent_NoOwner_NotSelfIssuedIsExternalWithoutLookup() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "admin-1").Maybe().Return(&providers.Entity{ID: "admin-1"}, nil)
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(callerContext(), &providers.Agent{Type: testAgentType, OUID: testOUID})
	suite.Require().Nil(svcErr)
	suite.Equal(externalOwner("admin-1", providers.AgentOwnerIDTypeUUID), resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "admin-1")
}

func (suite *AgentServiceTestSuite) TestCreateAgent_NoOwner_CallerLookupFails() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "admin-1").
		Return((*providers.Entity)(nil), errors.New("store down"))

	resp, svcErr := svc.CreateAgent(suite.selfIssuedCallerContext("admin-1"),
		&providers.Agent{Type: testAgentType, OUID: testOUID})
	suite.Nil(resp)
	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_NoOwnerNoCaller_LeavesNoOwner() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{Type: testAgentType, OUID: testOUID})
	suite.Require().Nil(svcErr)
	suite.Nil(resp.Owner)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_OwnerUnchanged_SkipsLookup() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "current-owner", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)
	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Owner: localOwner("current-owner"),
	})
	suite.Require().Nil(svcErr)
	suite.Equal(localOwner("current-owner"), resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "current-owner")
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ExternalOwner_SkipsLookup() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "current-owner", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)
	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	owner := externalOwner("alice@example.com", providers.AgentOwnerIDTypeEmail)
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Owner: owner,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(unverifiedOwner(owner), resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, owner.ID)
}

// Switching to an external uuid owner whose ID is also an entity of this deployment stores it as given.
func (suite *AgentServiceTestSuite) TestUpdateAgent_ExternalUUIDOwner_SkipsLookup() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "current-owner", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)
	mockEntity.On("GetEntityProfile", mock.Anything, "user-1").Return(&providers.Entity{ID: "user-1"}, nil).Maybe()
	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	owner := externalOwner("user-1", providers.AgentOwnerIDTypeUUID)
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Owner: owner,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(owner, resp.Owner)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "user-1")
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_InvalidOwner() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "current-owner", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, Owner: externalOwner("x", "username"),
	})
	suite.Nil(resp)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorInvalidOwner.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestReadSystemAttributes_OwnerNotAnObject() {
	suite.Nil(readSystemAttributes(json.RawMessage(`{"owner":"alice"}`)).Owner)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_CarriesKindForward() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := withKind(buildAgentEntityFixture("old-name", "", "owner-1", ""), "future-kind")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	var storedKind providers.AgentKind
	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.MatchedBy(func(e *providers.Entity) bool {
		storedKind = readSystemAttributes(e.SystemAttributes).Kind
		return true
	})).Return(&providers.Entity{}, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), providers.AgentKind("future-kind"), storedKind)
	assert.Equal(suite.T(), providers.AgentKind("future-kind"), resp.Kind)
}

// An update naming any other owner for a personal agent is refused before anything else is read or written.
func (suite *AgentServiceTestSuite) TestUpdateAgent_PersonalAgentOwnerCannotChange() {
	for name, owner := range map[string]*providers.AgentOwner{
		"another local user": localOwner("user-2"),
		"external owner":     externalOwner("user-2", providers.AgentOwnerIDTypeUUID),
		"owner is an agent":  localOwner("agent-2"),
	} {
		suite.Run(name, func() {
			svc, mockEntity, mockInbound, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(withKind(
				buildAgentEntityFixture(testAgentName, "", "owner-1", ""), providers.AgentKindPersonalAssistant), nil)

			resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
				Type: testAgentType, Owner: owner,
			})
			assert.Nil(suite.T(), resp)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), ErrorPersonalAgentOwnerImmutable.Code, svcErr.Code)
			mockEntity.AssertNumberOfCalls(suite.T(), "GetEntityProfile", 1)
			mockInbound.AssertNotCalled(suite.T(), "GetOAuthProfileByEntityID", mock.Anything, mock.Anything)
			mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// An update that leaves the owner out, or sends the current owner, keeps the personal agent's owner.
func (suite *AgentServiceTestSuite) TestUpdateAgent_PersonalAgentKeepsItsOwner() {
	for name, owner := range map[string]*providers.AgentOwner{
		"owner left out": nil,
		"same owner":     {ID: "owner-1"},
	} {
		suite.Run(name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(withKind(
				buildAgentEntityFixture(testAgentName, "", "owner-1", ""), providers.AgentKindPersonalAssistant), nil)
			var storedOwner *providers.AgentOwner
			clearMockCalls(mockEntity, "UpdateEntity")
			mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.MatchedBy(func(e *providers.Entity) bool {
				storedOwner = readSystemAttributes(e.SystemAttributes).Owner
				return true
			})).Return(&providers.Entity{}, nil)

			resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
				Type: testAgentType, Owner: owner,
			})
			suite.Require().Nil(svcErr)
			suite.Require().NotNil(resp)
			assert.Equal(suite.T(), localOwner("owner-1"), storedOwner)
		})
	}
}

// --- GetClientRules ---

func (suite *AgentServiceTestSuite) TestGetClientRules_PersonalAgent() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := withKind(buildAgentEntityFixture(testAgentName, "", "owner-1", ""),
		providers.AgentKindPersonalAssistant)
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	rules, svcErr := svc.GetClientRules(context.Background(), testAgentID)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(rules)
	assert.Equal(suite.T(), providers.ClientRules{RequiredSubjectID: "owner-1"}, *rules)
}

func (suite *AgentServiceTestSuite) TestGetClientRules_NotPersonal() {
	svc, mockEntity, _, _, _ := suite.setupService()

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "owner-1", ""), nil)

	rules, svcErr := svc.GetClientRules(context.Background(), testAgentID)
	assert.Nil(suite.T(), svcErr)
	assert.Nil(suite.T(), rules)
}

// A personal agent without an owner must never read as an agent anyone may sign in to.
func (suite *AgentServiceTestSuite) TestGetClientRules_MissingOwnerIsServerError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(withKind(
		buildAgentEntityFixture(testAgentName, "", "", ""), providers.AgentKindPersonalAssistant), nil)

	rules, svcErr := svc.GetClientRules(context.Background(), testAgentID)
	assert.Nil(suite.T(), rules)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// A personal agent whose owner is not local has no owner who can sign in here, so it is refused the same way.
func (suite *AgentServiceTestSuite) TestGetClientRules_ExternalOwnerIsServerError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	sysAttrs, _ := json.Marshal(map[string]interface{}{
		fieldOwner: storedOwner("owner-1", false), fieldKind: providers.AgentKindPersonalAssistant,
	})
	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	agentEntity.SystemAttributes = sysAttrs
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	rules, svcErr := svc.GetClientRules(context.Background(), testAgentID)
	assert.Nil(suite.T(), rules)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetClientRules_Errors() {
	wrongCategory := buildAgentEntityFixture(testAgentName, "", "owner-1", "")
	wrongCategory.Category = providers.EntityCategoryUser

	testCases := []struct {
		name      string
		agentID   string
		entity    *providers.Entity
		entityErr error
		wantCode  string
	}{
		{"missing ID", "", nil, nil, ErrorMissingAgentID.Code},
		{"not found", testAgentID, nil, entity.ErrEntityNotFound, ErrorAgentNotFound.Code},
		{"not an agent", testAgentID, wrongCategory, nil, ErrorAgentNotFound.Code},
		{"store failure", testAgentID, nil, errors.New("db down"), tidcommon.InternalServerError.Code},
	}
	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Maybe().Return(tc.entity, tc.entityErr)

			rules, svcErr := svc.GetClientRules(context.Background(), tc.agentID)
			assert.Nil(suite.T(), rules)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tc.wantCode, svcErr.Code)
		})
	}
}

// --- mapEntityError ---

func (suite *AgentServiceTestSuite) TestMapEntityError_NotFound() {
	svcErr := mapEntityError(entity.ErrEntityNotFound)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestMapEntityError_SchemaValidation() {
	svcErr := mapEntityError(entity.ErrSchemaValidationFailed)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorSchemaValidationFailed.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestMapEntityError_Unknown() {
	svcErr := mapEntityError(entity.ErrAmbiguousEntity)
	assert.Nil(suite.T(), svcErr)
}

// --- translateInboundClientError ---

func (suite *AgentServiceTestSuite) TestTranslateInboundClientError_InvalidRedirectURI() {
	svc, _, _, _, _ := suite.setupService()
	svcErr := svc.translateInboundClientError(context.Background(), inboundclient.ErrOAuthInvalidRedirectURI)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidRedirectURI.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestTranslateInboundClientError_InvalidGrantType() {
	svc, _, _, _, _ := suite.setupService()
	svcErr := svc.translateInboundClientError(context.Background(), inboundclient.ErrOAuthInvalidGrantType)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidGrantType.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestTranslateInboundClientError_FlowMismatch() {
	svc, _, _, _, _ := suite.setupService()
	err := &inboundclient.FlowMismatchError{
		SourceFlowType: providers.FlowTypeDeviceGrant,
		FlowType:       providers.FlowTypeAuthentication,
	}

	svcErr := svc.translateInboundClientError(context.Background(), err)

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentFlowMismatch.Code, svcErr.Code)
	assert.Equal(suite.T(), tidcommon.ClientErrorType, svcErr.Type)
	assert.Equal(suite.T(), "device_grant", svcErr.ErrorDescription.Params["sourceFlowType"])
	assert.Equal(suite.T(), "authentication", svcErr.ErrorDescription.Params["flowType"])
}

func (suite *AgentServiceTestSuite) TestTranslateInboundClientError_Unknown() {
	svc, _, _, _, _ := suite.setupService()
	svcErr := svc.translateInboundClientError(context.Background(), errors.New("unknown error"))
	assert.Nil(suite.T(), svcErr)
}

// --- translateOAuthValidationError ---

func (suite *AgentServiceTestSuite) TestTranslateOAuthValidationError() {
	cases := []struct {
		name        string
		err         error
		wantCode    string
		wantDescKey string
	}{
		{"InvalidRedirectURI", inboundclient.ErrOAuthInvalidRedirectURI, ErrorInvalidRedirectURI.Code, ""},
		{"RedirectURIFragmentNotAllowed", inboundclient.ErrOAuthRedirectURIFragmentNotAllowed,
			ErrorInvalidRedirectURI.Code,
			"error.agentservice.redirect_uri_fragment_not_allowed_description"},
		{"AuthCodeRequiresRedirectURIs", inboundclient.ErrOAuthAuthCodeRequiresRedirectURIs,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.auth_code_requires_redirect_uris_description"},
		{"InvalidGrantType", inboundclient.ErrOAuthInvalidGrantType, ErrorInvalidGrantType.Code, ""},
		{"InvalidResponseType", inboundclient.ErrOAuthInvalidResponseType, ErrorInvalidResponseType.Code, ""},
		{"ClientCredentialsCannotUseResponseTypes", inboundclient.ErrOAuthClientCredentialsCannotUseResponseTypes,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.client_credentials_cannot_use_response_types_description"},
		{"AuthCodeRequiresCodeResponseType", inboundclient.ErrOAuthAuthCodeRequiresCodeResponseType,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.auth_code_requires_code_response_type_description"},
		{"RefreshTokenRequiresTokenIssuingGrant", inboundclient.ErrOAuthRefreshTokenRequiresTokenIssuingGrant,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.refresh_token_requires_token_issuing_grant_description"},
		{"PKCERequiresAuthCode", inboundclient.ErrOAuthPKCERequiresAuthCode,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.pkce_requires_authorization_code_description"},
		{"ResponseTypesRequireAuthCode", inboundclient.ErrOAuthResponseTypesRequireAuthCode,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.response_types_require_authorization_code_description"},
		{"IDJAGRequiresTokenExchange", inboundclient.ErrOAuthClientIDJAGRequiresTokenExchange,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.idjag_requires_token_exchange_description"},
		{"IDJAGRequiresAllowedAudience", inboundclient.ErrOAuthClientIDJAGRequiresAllowedAudience,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.idjag_requires_allowed_audience_description"},
		{"InvalidTokenEndpointAuthMethod", inboundclient.ErrOAuthInvalidTokenEndpointAuthMethod,
			ErrorInvalidTokenEndpointAuthMethod.Code, ""},
		{"PrivateKeyJWTRequiresCertificate", inboundclient.ErrOAuthPrivateKeyJWTRequiresCertificate,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.private_key_jwt_requires_certificate_description"},
		{"CertificateRequiresClientID", inboundclient.ErrOAuthCertificateRequiresClientID,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.certificate_requires_client_id_description"},
		{"PrivateKeyJWTCannotHaveClientSecret", inboundclient.ErrOAuthPrivateKeyJWTCannotHaveClientSecret,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.private_key_jwt_cannot_have_client_secret_description"},
		{"NoneAuthRequiresPublicClient", inboundclient.ErrOAuthNoneAuthRequiresPublicClient,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.none_auth_method_requires_public_client_description"},
		{"NoneAuthCannotHaveSecret", inboundclient.ErrOAuthNoneAuthCannotHaveSecret,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.none_auth_method_cannot_have_secret_description"},
		{"ClientCredentialsCannotUseNoneAuth", inboundclient.ErrOAuthClientCredentialsCannotUseNoneAuth,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.client_credentials_cannot_use_none_auth_description"},
		{"JWTBearerCannotUseNoneAuth", inboundclient.ErrOAuthClientJWTBearerCannotUseNoneAuth,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.jwt_bearer_cannot_use_none_auth_description"},
		{"CIBACannotUseNoneAuth", inboundclient.ErrOAuthClientCIBACannotUseNoneAuth,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.ciba_cannot_use_none_auth_description"},
		{"IDJAGCannotUseNoneAuth", inboundclient.ErrOAuthClientIDJAGCannotUseNoneAuth,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.idjag_cannot_use_none_auth_description"},
		{"PublicClientMustUseNoneAuth", inboundclient.ErrOAuthPublicClientMustUseNoneAuth,
			ErrorInvalidPublicClientConfiguration.Code,
			"error.agentservice.public_client_must_use_none_auth_description"},
		{"PublicClientMustHavePKCE", inboundclient.ErrOAuthPublicClientMustHavePKCE,
			ErrorInvalidPublicClientConfiguration.Code,
			"error.agentservice.public_client_must_have_pkce_description"},
		{"InvalidBackchannelLogoutURI", inboundclient.ErrOAuthInvalidBackchannelLogoutURI,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.invalid_backchannel_logout_uri_description"},
		{"BackchannelLogoutURIRequiresHTTPS", inboundclient.ErrOAuthBackchannelLogoutURIRequiresHTTPS,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.backchannel_logout_uri_requires_https_description"},
		{"BackchannelLogoutURIPrivateHost", inboundclient.ErrOAuthBackchannelLogoutURIPrivateHost,
			ErrorInvalidOAuthConfiguration.Code,
			"error.agentservice.backchannel_logout_uri_private_host_description"},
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

// --- translateUserInfoValidationError ---

func (suite *AgentServiceTestSuite) TestTranslateUserInfoValidationError() {
	cases := []struct {
		name        string
		err         error
		wantDescKey string
	}{
		{"UnsupportedSigningAlg", inboundclient.ErrOAuthUserInfoUnsupportedSigningAlg,
			"error.agentservice.userinfo_unsupported_signing_alg_description"},
		{"UnsupportedEncryptionAlg", inboundclient.ErrOAuthUserInfoUnsupportedEncryptionAlg,
			"error.agentservice.userinfo_unsupported_encryption_alg_description"},
		{"UnsupportedEncryptionEnc", inboundclient.ErrOAuthUserInfoUnsupportedEncryptionEnc,
			"error.agentservice.userinfo_unsupported_encryption_enc_description"},
		{"EncryptionAlgRequiresEnc", inboundclient.ErrOAuthUserInfoEncryptionAlgRequiresEnc,
			"error.agentservice.userinfo_encryption_alg_requires_enc_description"},
		{"EncryptionEncRequiresAlg", inboundclient.ErrOAuthUserInfoEncryptionEncRequiresAlg,
			"error.agentservice.userinfo_encryption_enc_requires_alg_description"},
		{"EncryptionRequiresCertificate", inboundclient.ErrOAuthUserInfoEncryptionRequiresCertificate,
			"error.agentservice.userinfo_encryption_requires_certificate_description"},
		{"JWKSURINotSSRFSafe", inboundclient.ErrOAuthUserInfoJWKSURINotSSRFSafe,
			"error.agentservice.userinfo_jwks_uri_not_ssrf_safe_description"},
		{"UnsupportedResponseType", inboundclient.ErrOAuthUserInfoUnsupportedResponseType,
			"error.agentservice.userinfo_unsupported_response_type_description"},
		{"JWERequiresEncryption", inboundclient.ErrOAuthUserInfoJWERequiresEncryption,
			"error.agentservice.userinfo_jwe_requires_encryption_description"},
		{"NestedJWTRequiresAll", inboundclient.ErrOAuthUserInfoNestedJWTRequiresAll,
			"error.agentservice.userinfo_nested_jwt_requires_all_description"},
		{"AlgRequiresResponseType", inboundclient.ErrOAuthUserInfoAlgRequiresResponseType,
			"error.agentservice.userinfo_alg_requires_response_type_description"},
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

// --- translateIDTokenValidationError ---

func (suite *AgentServiceTestSuite) TestTranslateIDTokenValidationError() {
	cases := []struct {
		name        string
		err         error
		wantDescKey string
	}{
		{"UnsupportedSigningAlg", inboundclient.ErrOAuthIDTokenUnsupportedSigningAlg,
			"error.agentservice.idtoken_unsupported_signing_alg_description"},
		{"EncryptionFieldsNotAllowed", inboundclient.ErrOAuthIDTokenEncryptionFieldsNotAllowed,
			"error.agentservice.idtoken_encryption_fields_not_allowed_description"},
		{"UnsupportedResponseType", inboundclient.ErrOAuthIDTokenUnsupportedResponseType,
			"error.agentservice.idtoken_unsupported_response_type_description"},
		{"UnsupportedEncryptionAlg", inboundclient.ErrOAuthIDTokenUnsupportedEncryptionAlg,
			"error.agentservice.idtoken_unsupported_encryption_alg_description"},
		{"UnsupportedEncryptionEnc", inboundclient.ErrOAuthIDTokenUnsupportedEncryptionEnc,
			"error.agentservice.idtoken_unsupported_encryption_enc_description"},
		{"EncryptionAlgRequiresEnc", inboundclient.ErrOAuthIDTokenEncryptionAlgRequiresEnc,
			"error.agentservice.idtoken_encryption_alg_requires_enc_description"},
		{"EncryptionEncRequiresAlg", inboundclient.ErrOAuthIDTokenEncryptionEncRequiresAlg,
			"error.agentservice.idtoken_encryption_enc_requires_alg_description"},
		{"EncryptionRequiresCertificate", inboundclient.ErrOAuthIDTokenEncryptionRequiresCertificate,
			"error.agentservice.idtoken_encryption_requires_certificate_description"},
		{"JWKSURINotSSRFSafe", inboundclient.ErrOAuthIDTokenJWKSURINotSSRFSafe,
			"error.agentservice.idtoken_jwks_uri_not_ssrf_safe_description"},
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

// --- translateInboundClientFKError ---

func (suite *AgentServiceTestSuite) TestTranslateInboundClientFKError() {
	cases := []struct {
		name     string
		err      error
		wantCode string
	}{
		{"InvalidAuthFlow", inboundclient.ErrFKInvalidAuthFlow, ErrorInvalidAuthFlowID.Code},
		{"InvalidRegistrationFlow", inboundclient.ErrFKInvalidRegistrationFlow, ErrorInvalidRegistrationFlowID.Code},
		{"InvalidCIBAFlow", inboundclient.ErrFKInvalidCIBAFlow, errInvalidCIBAFlowID.Code},
		{"CIBAFlowRequired", inboundclient.ErrFKCIBAFlowRequired, errCIBAFlowRequired.Code},
		{"FlowDefinitionRetrievalFailed", inboundclient.ErrFKFlowDefinitionRetrievalFailed,
			ErrorWhileRetrievingFlowDefinition.Code},
		{"FlowServerError", inboundclient.ErrFKFlowServerError, tidcommon.InternalServerError.Code},
		{"ThemeNotFound", inboundclient.ErrFKThemeNotFound, ErrorThemeNotFound.Code},
		{"LayoutNotFound", inboundclient.ErrFKLayoutNotFound, ErrorLayoutNotFound.Code},
		{"InvalidUserType", inboundclient.ErrFKInvalidUserType, ErrorInvalidUserType.Code},
		{"InvalidAgentType", inboundclient.ErrFKInvalidAgentType, ErrorInvalidAllowedAgentType.Code},
		{"AnyAgentTypeNotAlone", inboundclient.ErrFKAnyAgentTypeNotAlone, ErrorAnyAgentTypeNotAlone.Code},
		{"UserSchemaLookupFailed", inboundclient.ErrUserSchemaLookupFailed, tidcommon.InternalServerError.Code},
		{"InvalidUserAttribute", inboundclient.ErrInvalidUserAttribute, ErrorInvalidUserAttribute.Code},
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

// --- translateCertValidationError ---

func (suite *AgentServiceTestSuite) TestTranslateCertValidationError() {
	cases := []struct {
		name     string
		err      error
		wantCode string
	}{
		{"ValueRequired", inboundclient.ErrCertValueRequired, ErrorInvalidCertificateValue.Code},
		{"InvalidJWKSURI", inboundclient.ErrCertInvalidJWKSURI, ErrorInvalidJWKSURI.Code},
		{"InvalidType", inboundclient.ErrCertInvalidType, ErrorInvalidCertificateType.Code},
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

// --- translateCertOperationError ---

func (suite *AgentServiceTestSuite) TestTranslateCertOperationError() {
	s := &agentService{bus: discardingBus{}, logger: log.GetLogger().With(log.String("component", "test"))}

	cases := []struct {
		name        string
		op          string
		refType     cert.CertificateReferenceType
		underlying  *tidcommon.ServiceError
		wantCode    string
		wantDescKey string
	}{
		{"CreateClientErr", inboundclient.CertOpCreate, cert.CertificateReferenceTypeOAuthApp,
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "X-1",
				ErrorDescription: tidcommon.I18nMessage{DefaultValue: "underlying"}},
			ErrorCertificateClientError.Code, "error.agentservice.create_certificate_failed_description"},
		{"UpdateClientErr", inboundclient.CertOpUpdate, cert.CertificateReferenceTypeOAuthApp,
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "X-2",
				ErrorDescription: tidcommon.I18nMessage{DefaultValue: "underlying"}},
			ErrorCertificateClientError.Code, "error.agentservice.update_certificate_failed_description"},
		{"RetrieveClientErr", inboundclient.CertOpRetrieve, cert.CertificateReferenceTypeOAuthApp,
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "X-3",
				ErrorDescription: tidcommon.I18nMessage{DefaultValue: "underlying"}},
			ErrorCertificateClientError.Code, "error.agentservice.retrieve_certificate_failed_description"},
		{"DeleteOAuthRefClientErr", inboundclient.CertOpDelete, cert.CertificateReferenceTypeOAuthApp,
			&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "X-5",
				ErrorDescription: tidcommon.I18nMessage{DefaultValue: "underlying"}},
			ErrorCertificateClientError.Code, "error.agentservice.delete_oauth_certificate_failed_description"},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			opErr := &inboundclient.CertOperationError{
				Operation: tc.op, RefType: tc.refType, Underlying: tc.underlying,
			}
			svcErr := s.translateCertOperationError(context.Background(), opErr)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantCode, svcErr.Code)
			suite.Equal(tc.wantDescKey, svcErr.ErrorDescription.Key)
			suite.Contains(svcErr.ErrorDescription.DefaultValue, "underlying")
		})
	}

	// Server error returns InternalServerError.
	serverErrOp := &inboundclient.CertOperationError{
		Operation:  inboundclient.CertOpCreate,
		RefType:    cert.CertificateReferenceTypeOAuthApp,
		Underlying: &tidcommon.ServiceError{Type: tidcommon.ServerErrorType, Code: "X-S"},
	}
	suite.Equal(
		tidcommon.InternalServerError.Code,
		s.translateCertOperationError(context.Background(), serverErrOp).Code)

	// Unknown operation returns InternalServerError.
	unknownOp := &inboundclient.CertOperationError{
		Operation:  "weird",
		Underlying: &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "X-?"},
	}
	suite.Equal(
		tidcommon.InternalServerError.Code,
		s.translateCertOperationError(context.Background(), unknownOp).Code)
}

// --- reconcileInboundForUpdate not-found short-circuit ---

// When the update request has no inbound config and the existing inbound client delete returns
// ErrInboundClientNotFound, the update should still succeed (no-op).
func (suite *AgentServiceTestSuite) TestUpdateAgent_NoInboundWanted_DeleteNotFound_Succeeds() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "cid-abc")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	// Existing inbound client present (so hasExisting=true), but delete reports not-found.
	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)

	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).
		Return(inboundclient.ErrInboundClientNotFound)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	mockInbound.AssertCalled(suite.T(), "DeleteInboundClient", mock.Anything, testAgentID)
}

// --- GetAgent additional error paths ---

func (suite *AgentServiceTestSuite) TestGetAgent_EntityStoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return((*providers.Entity)(nil), errors.New("db error"))

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_InboundClientError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return((*inboundmodel.InboundClient)(nil), errors.New("db error"))

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_OAuthProfileError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)

	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).
		Return((*providers.OAuthProfile)(nil), errors.New("db error"))

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_OAuthCertError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "cid-123")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)

	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).
		Return(&providers.OAuthProfile{GrantTypes: []string{"client_credentials"}}, nil)

	certOpErr := &inboundclient.CertOperationError{
		Operation:  inboundclient.CertOpRetrieve,
		RefType:    cert.CertificateReferenceTypeOAuthApp,
		Underlying: &tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "CERT-2"},
	}
	clearMockCalls(mockInbound, "GetCertificate")
	mockInbound.On("GetCertificate", mock.Anything, cert.CertificateReferenceTypeOAuthApp, "cid-123").
		Return((*inboundmodel.Certificate)(nil), certOpErr)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorCertificateClientError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_IncludeDisplay_PopulatesOUHandle() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockOU, "GetOrganizationUnitHandlesByIDs")
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, []string{testOUID}).
		Return(map[string]string{testOUID: "test-ou"}, (*tidcommon.ServiceError)(nil))

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "test-ou", resp.OUHandle)
}

func (suite *AgentServiceTestSuite) TestGetAgent_IncludeDisplay_SkipsWhenOUIDEmpty() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	agentEntity.OUID = ""
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Empty(suite.T(), resp.OUHandle)
	mockOU.AssertNotCalled(suite.T(), "GetOrganizationUnitHandlesByIDs")
}

func (suite *AgentServiceTestSuite) TestGetAgent_IncludeDisplay_SkipsWhenHandleAlreadySet() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	agentEntity.OUHandle = "pre-set-handle"
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "pre-set-handle", resp.OUHandle)
	mockOU.AssertNotCalled(suite.T(), "GetOrganizationUnitHandlesByIDs")
}

func (suite *AgentServiceTestSuite) TestGetAgent_IncludeDisplay_LookupError() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	ouErr := &tidcommon.ServiceError{Code: "OU_ERR"}
	clearMockCalls(mockOU, "GetOrganizationUnitHandlesByIDs")
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, mock.Anything).
		Return(map[string]string(nil), ouErr)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Empty(suite.T(), resp.OUHandle)
}

// --- GetAgentList additional paths ---

func (suite *AgentServiceTestSuite) TestGetAgentList_CountError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(0, errors.New("db error"))

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_ListError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent,
		mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("db error"))

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, false)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_DefaultLimit() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 30, 0, mock.Anything).
		Return([]providers.Entity{}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 0, 0, nil, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 0, resp.TotalResults)
}

// servingProjects makes the service one that serves projects.
func servingProjects(svc *agentService) {
	svc.projectValidator = projectValidatorStub(func(context.Context, string, string,
		security.ResourceType) *tidcommon.ServiceError {
		return nil
	})
}

// A deployment that serves projects leaves the agents of projects out of the organization view.
func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_LeavesOutProjectAgents() {
	filters := map[string]interface{}{"name": testAgentName}
	svc, mockEntity, _, _, _ := suite.setupService()
	servingProjects(svc)
	mockEntity.On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryAgent, filters).
		Return(5, nil).Once()
	mockEntity.On("GetEntityListOutsideProjects", mock.Anything, providers.EntityCategoryAgent, 1, 0, filters).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

	resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 1, 0, filters, false, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 5, resp.TotalResults)
	suite.Require().Len(resp.Agents, 1)
	suite.Require().NotEmpty(resp.Links)
	for _, link := range resp.Links {
		assert.NotContains(suite.T(), link.Href, sysutils.QueryParamIncludeAll)
	}
	mockEntity.AssertNotCalled(suite.T(), "GetEntityList", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

// includeAll lists every agent, and the pagination links carry it.
func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_IncludeAll() {
	svc, mockEntity, _, _, _ := suite.setupService()
	servingProjects(svc)
	clearMockCalls(mockEntity, "GetEntityListCount")
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(5, nil).Once()
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 1, 1, mock.Anything).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

	resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 1, 1, nil, false, true)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 5, resp.TotalResults)
	suite.Require().NotEmpty(resp.Links)
	for _, link := range resp.Links {
		assert.Contains(suite.T(), link.Href, "&includeAll=true", "link %q has to keep listing every agent", link.Rel)
	}
}

// Where projects are required, every agent is in one, so the organization list holds them all.
func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_ProjectsRequired() {
	svc, mockEntity, _, _, _ := suite.setupService()
	servingProjects(svc)
	svc.projectRequired = true
	clearMockCalls(mockEntity, "GetEntityListCount")
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(1, nil).Once()
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 10, 0, mock.Anything).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

	resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 10, 0, nil, false, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListCountOutsideProjects", mock.Anything, mock.Anything,
		mock.Anything)
}

// A deployment without a project validator also leaves the agents of projects out unless includeAll is set.
func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_NoProjects() {
	suite.Run("without includeAll", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		mockEntity.On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
			Return(1, nil).Once()
		mockEntity.On("GetEntityListOutsideProjects", mock.Anything, providers.EntityCategoryAgent, 10, 0,
			mock.Anything).
			Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

		resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 10, 0, nil, false, false)

		suite.Require().Nil(svcErr)
		assert.Equal(suite.T(), 1, resp.TotalResults)
		mockEntity.AssertNotCalled(suite.T(), "GetEntityList", mock.Anything, mock.Anything,
			mock.Anything, mock.Anything, mock.Anything)
	})
	suite.Run("with includeAll", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		clearMockCalls(mockEntity, "GetEntityListCount")
		clearMockCalls(mockEntity, "GetEntityList")
		mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
			Return(1, nil).Once()
		mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 10, 0, mock.Anything).
			Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

		resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 10, 0, nil, false, true)

		suite.Require().Nil(svcErr)
		assert.Equal(suite.T(), 1, resp.TotalResults)
	})
}

// An organization unit filter lists what that unit holds, the agents of projects included.
func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_FilteredByOU() {
	svc, mockEntity, _, _, _ := suite.setupService()
	servingProjects(svc)
	mockEntity.On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryAgent, testOUID,
		entity.OUEntityScopeAll, 10, 0, map[string]interface{}(nil)).
		Return(&entity.OUEntityPage{
			Owned: []providers.Entity{{ID: "project-agent", Category: providers.EntityCategoryAgent,
				OUID: testOUID, ProjectID: "project-1"}},
			TotalResults: 1,
		}, nil).Once()

	resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 10, 0,
		map[string]interface{}{"ouId": testOUID}, false, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	suite.Require().Len(resp.Agents, 1)
	assert.Equal(suite.T(), "project-agent", resp.Agents[0].ID)
}

// A caller limited to some organization units lists what those units hold, the agents of projects included.
func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_ScopedCallerListsItsUnits() {
	accessibleOUIDs := []string{testOUID, "other-ou"}
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: accessibleOUIDs}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	servingProjects(svc)
	clearMockCalls(mockEntity, "GetEntityListCountByOUIDs")
	clearMockCalls(mockEntity, "GetEntityListByOUIDs")
	mockEntity.On("GetEntityListCountByOUIDs", mock.Anything, providers.EntityCategoryAgent, accessibleOUIDs,
		mock.Anything).Return(3, nil).Once()
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryAgent, accessibleOUIDs, 10, 0,
		mock.Anything).Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

	resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 10, 0, nil, false, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 3, resp.TotalResults)
	suite.Require().Len(resp.Agents, 1)
}

func (suite *AgentServiceTestSuite) TestGetOrganizationAgentList_StoreErrors() {
	for name, listFails := range map[string]bool{"count": false, "list": true} {
		suite.Run(name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			servingProjects(svc)
			if listFails {
				mockEntity.On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryAgent,
					mock.Anything).Return(1, nil).Once()
				mockEntity.On("GetEntityListOutsideProjects", mock.Anything, providers.EntityCategoryAgent,
					10, 0, mock.Anything).Return(nil, errors.New("db down")).Once()
			} else {
				mockEntity.On("GetEntityListCountOutsideProjects", mock.Anything, providers.EntityCategoryAgent,
					mock.Anything).Return(0, errors.New("db down")).Once()
			}

			resp, svcErr := svc.GetOrganizationAgentList(context.Background(), 10, 0, nil, false, false)

			assert.Nil(suite.T(), resp)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
		})
	}
}

func (suite *AgentServiceTestSuite) TestGetAgentList_IncludeDisplay() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 10, 0, mock.Anything).
		Return([]providers.Entity{*agentEntity}, nil)
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(1, nil)

	clearMockCalls(mockOU, "GetOrganizationUnitHandlesByIDs")
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, []string{testOUID}).
		Return(map[string]string{testOUID: "test-ou"}, (*tidcommon.ServiceError)(nil))

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, true)
	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Agents, 1)
	assert.Equal(suite.T(), "test-ou", resp.Agents[0].OUHandle)
}

// --- UpdateAgent additional paths ---

func (suite *AgentServiceTestSuite) TestUpdateAgent_EntityStoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return((*providers.Entity)(nil), errors.New("db error"))

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_WrongCategory() {
	svc, mockEntity, _, _, _ := suite.setupService()

	wrongCatEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	wrongCatEntity.Category = providers.EntityCategoryUser
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(wrongCatEntity, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_IsReadOnly() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	agentEntity.IsReadOnly = true
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_OUHandleResolution() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	newOUID := "new-ou-id"
	clearMockCalls(mockOU, "GetOrganizationUnitByPath")
	mockOU.On("GetOrganizationUnitByPath", mock.Anything, "new-handle").
		Return(oupkg.OrganizationUnit{ID: newOUID}, (*tidcommon.ServiceError)(nil))

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUHandle: "new-handle",
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), newOUID, resp.OUID)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ExplicitOUIDChanged() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	newOUID := "different-ou-id"
	// Default IsOrganizationUnitExists mock returns true for any ID.

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUID: newOUID,
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), newOUID, resp.OUID)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_WantsInbound_NoExisting_CreatesInbound() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			client := args.Get(1).(*inboundmodel.InboundClient)
			client.AuthFlowID = "new-flow-id"
		}).Return(nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type:                  testAgentType,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{AuthFlowID: "new-flow-id"},
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), "new-flow-id", resp.AuthFlowID)
	mockInbound.AssertCalled(suite.T(), "CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// captureUpdatedOAuthProfile stubs the entity read and update and the inbound client creation, and
// returns a pointer to the OAuth profile the service hands the inbound client service.
func (suite *AgentServiceTestSuite) captureUpdatedOAuthProfile(
	mockEntity *entitymock.EntityServiceInterfaceMock,
	mockInbound *inboundclientmock.InboundClientServiceInterfaceMock,
) **providers.OAuthProfile {
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture("old-name", "", "", ""), nil)
	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	captured := new(*providers.OAuthProfile)
	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) { *captured = args.Get(2).(*providers.OAuthProfile) }).
		Return(nil)
	return captured
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_DelegatedGetsTheDefaultGrants() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	profile := suite.captureUpdatedOAuthProfile(mockEntity, mockInbound)

	_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type:      testAgentType,
		Delegated: true,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type:        providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{RedirectURIs: []string{"https://app.example.com/cb"}},
			},
		},
	})

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(*profile)
	assert.Equal(suite.T(), []string{"client_credentials", "authorization_code", "refresh_token"},
		(*profile).GrantTypes)
	assert.Equal(suite.T(), []string{"code"}, (*profile).ResponseTypes)
	assert.True(suite.T(), (*profile).PKCERequired)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_NotDelegatedAlwaysHoldsClientCredentials() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	profile := suite.captureUpdatedOAuthProfile(mockEntity, mockInbound)

	_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes: []providers.GrantType{providers.GrantTypeRefreshToken},
				},
			},
		},
	})

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(*profile)
	assert.Equal(suite.T(), []string{"client_credentials", "refresh_token"}, (*profile).GrantTypes)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_DelegatedWithoutADelegationGrantIsRejectedBeforeAnyWrite() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture("old-name", "", "", ""), nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type:      testAgentType,
		Delegated: true,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes: []providers.GrantType{providers.GrantTypeRefreshToken},
				},
			},
		},
	})

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMissingDelegationGrantType.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
	mockInbound.AssertNotCalled(suite.T(), "CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	mockInbound.AssertNotCalled(suite.T(), "UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_SetsLogoProperty() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	var capturedClient *inboundmodel.InboundClient
	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			capturedClient = args.Get(1).(*inboundmodel.InboundClient)
		}).Return(nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type:                  testAgentType,
		LogoURL:               testAgentLogo,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{AuthFlowID: "new-flow-id"},
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), testAgentLogo, resp.LogoURL)
	suite.Require().NotNil(capturedClient)
	assert.Equal(suite.T(), testAgentLogo, capturedClient.Properties[serverconst.LogoURLPropertyName])
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_PopulatesOUHandle_SkipsWhenOUIDEmpty() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	agentEntity.OUID = ""
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Empty(suite.T(), resp.OUID)
	mockOU.AssertNotCalled(suite.T(), "GetOrganizationUnitHandlesByIDs")
}

// --- DeleteAgent additional paths ---

func (suite *AgentServiceTestSuite) TestDeleteAgent_EntityStoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return((*providers.Entity)(nil), errors.New("db error"))

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_WrongCategory() {
	svc, mockEntity, _, _, _ := suite.setupService()

	wrongCatEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	wrongCatEntity.Category = providers.EntityCategoryUser
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(wrongCatEntity, nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_IsReadOnly() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	agentEntity.IsReadOnly = true
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

// --- GetAgentGroups additional paths ---

func (suite *AgentServiceTestSuite) TestGetAgentGroups_InvalidPagination() {
	svc, _, _, _, _ := suite.setupService()
	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, -1, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidLimit.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_DefaultLimit() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(0, nil)

	clearMockCalls(mockEntity, "GetEntityGroups")
	mockEntity.On("GetEntityGroups", mock.Anything, testAgentID, 30, 0).
		Return([]providers.EntityGroup{}, nil)

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 0, 0)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_EntityStoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return((*providers.Entity)(nil), errors.New("db error"))

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_WrongCategory() {
	svc, mockEntity, _, _, _ := suite.setupService()

	wrongCatEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	wrongCatEntity.Category = providers.EntityCategoryUser
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(wrongCatEntity, nil)

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_CountError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).
		Return(0, errors.New("db error"))

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_ListError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "GetGroupCountForEntity")
	mockEntity.On("GetGroupCountForEntity", mock.Anything, testAgentID).Return(2, nil)

	clearMockCalls(mockEntity, "GetEntityGroups")
	mockEntity.On("GetEntityGroups", mock.Anything, testAgentID, 10, 0).
		Return(nil, errors.New("db error"))

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// --- isClientIDTaken direct tests ---

func (suite *AgentServiceTestSuite) TestIsClientIDTaken_StoreError() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "IdentifyEntity")
	mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return((*string)(nil), errors.New("db error"))

	taken, svcErr := svc.isClientIDTaken(context.Background(), "client-x", "")
	assert.False(suite.T(), taken)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestIsClientIDTaken_NilID() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "IdentifyEntity")
	mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).
		Return((*string)(nil), nil)

	taken, svcErr := svc.isClientIDTaken(context.Background(), "client-x", "")
	assert.False(suite.T(), taken)
	assert.Nil(suite.T(), svcErr)
}

func (suite *AgentServiceTestSuite) TestIsClientIDTaken_ExcludeIDMatch() {
	svc, mockEntity, _, _, _ := suite.setupService()

	foundID := "exclude-agent"
	clearMockCalls(mockEntity, "IdentifyEntity")
	mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&foundID, nil)

	taken, svcErr := svc.isClientIDTaken(context.Background(), "client-x", "exclude-agent")
	assert.False(suite.T(), taken)
	assert.Nil(suite.T(), svcErr)
}

func (suite *AgentServiceTestSuite) TestIsClientIDTaken_Taken() {
	svc, mockEntity, _, _, _ := suite.setupService()

	foundID := "other-agent"
	clearMockCalls(mockEntity, "IdentifyEntity")
	mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&foundID, nil)

	taken, svcErr := svc.isClientIDTaken(context.Background(), "client-x", "")
	assert.True(suite.T(), taken)
	assert.Nil(suite.T(), svcErr)
}

// --- populateOUHandlesForList direct tests ---

func (suite *AgentServiceTestSuite) TestPopulateOUHandlesForList_Empty() {
	svc, _, _, mockOU, _ := suite.setupService()
	agents := []model.BasicAgentResponse{}
	svc.populateOUHandlesForList(context.Background(), agents)
	mockOU.AssertNotCalled(suite.T(), "GetOrganizationUnitHandlesByIDs")
}

func (suite *AgentServiceTestSuite) TestPopulateOUHandlesForList_AllEmptyOUIDs() {
	svc, _, _, mockOU, _ := suite.setupService()
	agents := []model.BasicAgentResponse{
		{ID: "a1", OUID: ""},
		{ID: "a2", OUID: ""},
	}
	svc.populateOUHandlesForList(context.Background(), agents)
	mockOU.AssertNotCalled(suite.T(), "GetOrganizationUnitHandlesByIDs")
}

func (suite *AgentServiceTestSuite) TestPopulateOUHandlesForList_LookupError() {
	svc, _, _, mockOU, _ := suite.setupService()

	ouErr := &tidcommon.ServiceError{Code: "LOOKUP_ERR"}
	clearMockCalls(mockOU, "GetOrganizationUnitHandlesByIDs")
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, mock.Anything).
		Return(map[string]string(nil), ouErr)

	agents := []model.BasicAgentResponse{{ID: "a1", OUID: testOUID}}
	svc.populateOUHandlesForList(context.Background(), agents)
	assert.Empty(suite.T(), agents[0].OUHandle)
}

func (suite *AgentServiceTestSuite) TestPopulateOUHandlesForList_Success() {
	svc, _, _, mockOU, _ := suite.setupService()

	clearMockCalls(mockOU, "GetOrganizationUnitHandlesByIDs")
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, []string{testOUID}).
		Return(map[string]string{testOUID: "my-ou"}, (*tidcommon.ServiceError)(nil))

	agents := []model.BasicAgentResponse{{ID: "a1", OUID: testOUID}}
	svc.populateOUHandlesForList(context.Background(), agents)
	assert.Equal(suite.T(), "my-ou", agents[0].OUHandle)
}

// --- helpers ---

// clearMockCalls removes all expectations for the named method from the mock, so a test
// can register a more specific expectation without conflicting with the permissive default.
func clearMockCalls(m any, method string) {
	var mockObj *mock.Mock
	switch v := m.(type) {
	case *entitymock.EntityServiceInterfaceMock:
		mockObj = &v.Mock
	case *inboundclientmock.InboundClientServiceInterfaceMock:
		mockObj = &v.Mock
	case *oumock.OrganizationUnitServiceInterfaceMock:
		mockObj = &v.Mock
	}
	if mockObj == nil {
		return
	}
	var kept []*mock.Call
	for _, c := range mockObj.ExpectedCalls {
		if c.Method != method {
			kept = append(kept, c)
		}
	}
	mockObj.ExpectedCalls = kept
}

// --- ValidateAgent ---

func (suite *AgentServiceTestSuite) TestValidateAgent_NilRequest() {
	svc, _, _, _, _ := suite.setupService()
	_, _, _, svcErr := svc.ValidateAgent(context.Background(), nil, "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidRequestFormat.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateAgent_DefaultOU() {
	for name, tc := range map[string]struct {
		callerOU string
		expected string
	}{
		"a caller without an organization unit": {expected: testSystemOU},
		"a caller with an organization unit":    {callerOU: "caller-ou", expected: testSystemOU},
	} {
		suite.Run(name, func() {
			svc, _, _, _, _ := suite.setupService()
			ctx := security.WithSecurityContextTest(context.Background(),
				security.NewSecurityContextForTest("admin-1", tc.callerOU, "", nil, nil))
			agent := &providers.Agent{Type: testAgentType}

			_, _, _, svcErr := svc.ValidateAgent(ctx, agent, "")

			suite.Nil(svcErr)
			assert.Equal(suite.T(), tc.expected, agent.OUID)
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_ProjectGiven() {
	for name, tc := range map[string]struct {
		projectRequired bool
		expected        *tidcommon.ServiceError
	}{
		"no project required": {},
		"a project required":  {projectRequired: true, expected: &ErrorProjectRequired},
	} {
		suite.Run(name, func() {
			svc, _, _, _, _ := suite.setupService()
			svc.projectRequired = tc.projectRequired

			assert.Equal(suite.T(), tc.expected, svc.checkProjectGiven(""))
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_ProjectRequired() {
	svc, _, _, _, _ := suite.setupService()
	svc.projectValidator = suite.validating(testSystemOU, nil)
	svc.projectRequired = true

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{Type: testAgentType})

	assert.Nil(suite.T(), resp)
	assert.Equal(suite.T(), &ErrorProjectRequired, svcErr)
}

// A system organization unit that is not configured or does not exist is a server error when the agent
// defaults to it.
func (suite *AgentServiceTestSuite) TestValidateAgent_NoSystemOU() {
	svc, _, _, mockOU, _ := suite.setupService()
	clearMockCalls(mockOU, "GetSystemOUID")
	mockOU.On("GetSystemOUID", mock.Anything).Return("", &tidcommon.InternalServerError)

	_, _, _, svcErr := svc.ValidateAgent(context.Background(), &providers.Agent{Type: testAgentType}, "")

	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

// An unknown kind is refused, so a typo cannot validate as an ordinary agent.
func (suite *AgentServiceTestSuite) TestValidateAgent_UnknownKindRefused() {
	svc, _, _, _, _ := suite.setupService()

	_, _, _, svcErr := svc.ValidateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Kind: "personal_assistant",
	}, "")

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorInvalidKind.Code, svcErr.Code)
}

// A personal agent must name its owner.
func (suite *AgentServiceTestSuite) TestValidateAgent_PersonalAgentWithoutOwnerRefused() {
	svc, _, _, _, _ := suite.setupService()

	_, _, _, svcErr := svc.ValidateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID, Kind: providers.AgentKindPersonalAssistant,
	}, "")

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOwnerNotFound.Code, svcErr.Code)
}

// The personal setup applies on validation too, so the declarative path refuses what a create would.
func (suite *AgentServiceTestSuite) TestValidateAgent_PersonalAgentSetupRefused() {
	svc, _, _, _, _ := suite.setupService()

	_, _, _, svcErr := svc.ValidateAgent(context.Background(),
		personalAgentCreateRequest("user-1", providers.GrantTypeClientCredentials), "")

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorGrantTypeNotAllowedForPersonalAgent.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateAgent_OUHandleNotFound() {
	svc, _, _, mockOU, _ := suite.setupService()

	notFound := &oupkg.ErrorOrganizationUnitNotFound
	clearMockCalls(mockOU, "GetOrganizationUnitByPath")
	mockOU.On("GetOrganizationUnitByPath", mock.Anything, "missing-handle").
		Return(oupkg.OrganizationUnit{}, notFound)

	req := &providers.Agent{
		Type: testAgentType, OUHandle: "missing-handle",
	}
	_, _, _, svcErr := svc.ValidateAgent(context.Background(), req, "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOrganizationUnitNotFound.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateAgent_OUHandleInternalError() {
	svc, _, _, mockOU, _ := suite.setupService()

	internalErr := &tidcommon.ServiceError{Code: "SOME_OTHER_ERROR"}
	clearMockCalls(mockOU, "GetOrganizationUnitByPath")
	mockOU.On("GetOrganizationUnitByPath", mock.Anything, "bad-handle").
		Return(oupkg.OrganizationUnit{}, internalErr)

	req := &providers.Agent{
		Type: testAgentType, OUHandle: "bad-handle",
	}
	_, _, _, svcErr := svc.ValidateAgent(context.Background(), req, "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// Declarative agents are validated through ValidateAgent, so an agent file outside its agent type's
// organization unit tree is refused when the server loads it.
func (suite *AgentServiceTestSuite) TestValidateAgent_OutsideAgentTypeTree() {
	svc, _, _, mockOU, _ := suite.setupService()
	svc.entityTypeService = suite.placementTypeMock(
		&entitytype.EntityType{Handle: testAgentType, OUID: "type-ou"}, nil, nil)
	clearMockCalls(mockOU, "IsParent")
	mockOU.On("IsParent", mock.Anything, "type-ou", testOUID).Return(false, (*tidcommon.ServiceError)(nil))

	req := &providers.Agent{
		Type: testAgentType, OUID: testOUID, Attributes: json.RawMessage(`{"name":"declared-agent"}`),
	}
	_, _, _, svcErr := svc.ValidateAgent(security.WithRuntimeContext(context.Background()), req, "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOrganizationUnitMismatch.Code, svcErr.Code)
}

// --- resolveUpdateOUID via UpdateAgent ---

func (suite *AgentServiceTestSuite) TestUpdateAgent_OUHandleResolution_OUNotFound() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	notFound := &oupkg.ErrorOrganizationUnitNotFound
	clearMockCalls(mockOU, "GetOrganizationUnitByPath")
	mockOU.On("GetOrganizationUnitByPath", mock.Anything, "missing-handle").
		Return(oupkg.OrganizationUnit{}, notFound)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUHandle: "missing-handle",
	})
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOrganizationUnitNotFound.Code, svcErr.Code)
	assert.Nil(suite.T(), resp)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_OUHandleResolution_InternalError() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	internalErr := &tidcommon.ServiceError{Code: "SOME_OTHER_ERROR"}
	clearMockCalls(mockOU, "GetOrganizationUnitByPath")
	mockOU.On("GetOrganizationUnitByPath", mock.Anything, "bad-handle").
		Return(oupkg.OrganizationUnit{}, internalErr)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUHandle: "bad-handle",
	})
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
	assert.Nil(suite.T(), resp)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ExplicitOUIDChanged_ValidateOUFails() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	ouNotFound := &oupkg.ErrorOrganizationUnitNotFound
	clearMockCalls(mockOU, "IsOrganizationUnitExists")
	mockOU.On("IsOrganizationUnitExists", mock.Anything, "nonexistent-ou").
		Return(false, ouNotFound)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUID: "nonexistent-ou",
	})
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorOrganizationUnitNotFound.Code, svcErr.Code)
	assert.Nil(suite.T(), resp)
}

// --- GetResourceDependencies tests ---

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_UnknownResourceType() {
	svc, _, mockInbound, _, _ := suite.setupService()
	mockInbound.On("GetEntityIDsByReference", mock.Anything, "unknown", "id-1",
		serverconst.MaxCompositeStoreRecords, 0).Return([]string{}, 0, nil)

	result, err := svc.GetResourceDependencies(context.Background(), "unknown", "id-1")
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_InboundClientError() {
	svc, _, mockInbound, _, _ := suite.setupService()
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1",
		serverconst.MaxCompositeStoreRecords, 0).
		Return(nil, 0, errors.New("store error"))

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.Nil(suite.T(), result)
	assert.Error(suite.T(), err)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_EmptyIDs() {
	svc, _, mockInbound, _, _ := suite.setupService()
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1",
		serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{}, 0, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1",
		serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"agent-1"}, 1, nil)

	attrs, _ := json.Marshal(map[string]interface{}{"name": "Agent One"})
	mockEntity.On("GetEntitiesByIDs", mock.Anything, []string{"agent-1"}).Return([]providers.Entity{
		{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: testAgentType, Attributes: attrs},
	}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	suite.Require().Len(result, 1)
	assert.Equal(suite.T(), resourcedependency.ResourceTypeAgent, result[0].ResourceType)
	assert.Equal(suite.T(), resourcedependency.BehaviorFallback, result[0].BehaviorOnDelete)
	assert.Equal(suite.T(), "agent-1", result[0].ID)
	assert.Equal(suite.T(), "Agent One", result[0].DisplayName)
}

// Applications share the inbound-client store; the agent provider must skip non-agent entities.
func (suite *AgentServiceTestSuite) TestGetResourceDependencies_FiltersOutNonAgentEntities() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeTheme, "theme-1",
		serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"agent-1", "app-1"}, 2, nil)

	sysAttrs, _ := json.Marshal(map[string]interface{}{"name": "Agent One"})
	mockEntity.On("GetEntitiesByIDs", mock.Anything, []string{"agent-1", "app-1"}).Return([]providers.Entity{
		{ID: "agent-1", Category: providers.EntityCategoryAgent, SystemAttributes: sysAttrs},
		{ID: "app-1", Category: providers.EntityCategoryApp},
	}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeTheme, "theme-1")
	assert.NoError(suite.T(), err)
	suite.Require().Len(result, 1)
	assert.Equal(suite.T(), "agent-1", result[0].ID)
}

// ownerQuery is the system attribute query that finds the agents a user owns.
func ownerQuery(ownerID string) entity.SystemAttributeQuery {
	return entity.SystemAttributeQuery{SystemAttributes: map[string]interface{}{"owner.id": ownerID}}
}

// Owner dependencies are resolved through the owner in the agents' system attributes.
func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOwner_Success() {
	svc, mockEntity, _, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")

	ownedSysAttrs, _ := json.Marshal(map[string]interface{}{"owner": storedOwner("user-1", true)})
	ownedAttrs, _ := json.Marshal(map[string]interface{}{"name": "Agent One"})
	mockEntity.On("GetEntityListBySystemAttributes", mock.Anything, providers.EntityCategoryAgent,
		ownerQuery("user-1"), serverconst.MaxCompositeStoreRecords, 0).
		Return([]providers.Entity{
			{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: testAgentType,
				Attributes: ownedAttrs, SystemAttributes: ownedSysAttrs},
		}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeUser, "user-1")
	assert.NoError(suite.T(), err)
	suite.Require().Len(result, 1)
	assert.Equal(suite.T(), resourcedependency.ResourceTypeAgent, result[0].ResourceType)
	assert.Equal(suite.T(), resourcedependency.BehaviorRestrict, result[0].BehaviorOnDelete)
	assert.Equal(suite.T(), "agent-1", result[0].ID)
	assert.Equal(suite.T(), "Agent One", result[0].DisplayName)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOwner_SkipsExternalOwners() {
	svc, mockEntity, _, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")

	externalSysAttrs, _ := json.Marshal(map[string]interface{}{"owner": storedOwner("user-2", false)})
	mockEntity.On("GetEntityListBySystemAttributes", mock.Anything, providers.EntityCategoryAgent,
		ownerQuery("user-2"), serverconst.MaxCompositeStoreRecords, 0).
		Return([]providers.Entity{
			{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: testAgentType,
				SystemAttributes: externalSysAttrs},
		}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeUser, "user-2")
	suite.NoError(err)
	suite.Empty(result)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOwner_Empty() {
	svc, mockEntity, _, _, _ := suite.setupService()
	mockEntity.On("GetEntityListBySystemAttributes", mock.Anything, providers.EntityCategoryAgent,
		ownerQuery("user-1"), serverconst.MaxCompositeStoreRecords, 0).
		Return([]providers.Entity{}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeUser, "user-1")
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOwner_Error() {
	svc, mockEntity, _, _, _ := suite.setupService()
	mockEntity.On("GetEntityListBySystemAttributes", mock.Anything, providers.EntityCategoryAgent,
		ownerQuery("user-1"), serverconst.MaxCompositeStoreRecords, 0).
		Return(nil, errors.New("store error"))

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeUser, "user-1")
	assert.Nil(suite.T(), result)
	assert.Error(suite.T(), err)
}

// Agent type dependencies are the agents of the type and the agents that allow it to sign in. Both name the
// agent type by its handle, and every one of them blocks the delete.
func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByAgentType_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")

	attrs, _ := json.Marshal(map[string]interface{}{"name": "Agent One"})
	mockEntity.On("GetEntityListByType", mock.Anything, providers.EntityCategoryAgent, testAgentType,
		serverconst.MaxCompositeStoreRecords).
		Return([]providers.Entity{
			{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: testAgentType, Attributes: attrs},
		}, nil)
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeAgentType,
		testAgentType, serverconst.MaxCompositeStoreRecords, 0).
		Return([]string{"agent-1", "agent-2", "app-1"}, 3, nil)
	mockEntity.On("GetEntitiesByIDs", mock.Anything, []string{"agent-1", "agent-2", "app-1"}).
		Return([]providers.Entity{
			{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: testAgentType, Attributes: attrs},
			{ID: "agent-2", Category: providers.EntityCategoryAgent, Type: testAgentType},
			{ID: "app-1", Category: providers.EntityCategoryApp},
		}, nil)

	result, err := svc.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeAgentType, testAgentType)
	assert.NoError(suite.T(), err)
	suite.Require().Len(result, 2, "an agent that is of the type and allows it is listed once")
	assert.Equal(suite.T(), "agent-1", result[0].ID)
	assert.Equal(suite.T(), "Agent One", result[0].DisplayName)
	assert.Equal(suite.T(), "agent-2", result[1].ID)
	for _, usage := range result {
		assert.Equal(suite.T(), resourcedependency.ResourceTypeAgent, usage.ResourceType)
		assert.Equal(suite.T(), resourcedependency.BehaviorRestrict, usage.BehaviorOnDelete)
	}
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByAgentType_Empty() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	mockEntity.On("GetEntityListByType", mock.Anything, providers.EntityCategoryAgent, "unused",
		serverconst.MaxCompositeStoreRecords).
		Return([]providers.Entity{}, nil)
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeAgentType,
		"unused", serverconst.MaxCompositeStoreRecords, 0).Return([]string{}, 0, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeAgentType, "unused")
	assert.NoError(suite.T(), err)
	assert.Empty(suite.T(), result)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByAgentType_Errors() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	mockEntity.On("GetEntityListByType", mock.Anything, providers.EntityCategoryAgent, testAgentType,
		serverconst.MaxCompositeStoreRecords).
		Return(nil, errors.New("store error")).Once()

	result, err := svc.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeAgentType, testAgentType)
	assert.Nil(suite.T(), result)
	assert.Error(suite.T(), err, "agents of the type cannot be listed")

	mockEntity.On("GetEntityListByType", mock.Anything, providers.EntityCategoryAgent, testAgentType,
		serverconst.MaxCompositeStoreRecords).
		Return([]providers.Entity{}, nil).Once()
	mockInbound.On("GetEntityIDsByReference", mock.Anything, resourcedependency.ResourceTypeAgentType,
		testAgentType, serverconst.MaxCompositeStoreRecords, 0).Return(nil, 0, errors.New("store error")).Once()

	result, err = svc.GetResourceDependencies(
		context.Background(), resourcedependency.ResourceTypeAgentType, testAgentType)
	assert.Nil(suite.T(), result)
	assert.Error(suite.T(), err, "agents allowing the type cannot be listed")
}

// The agents an organization unit owns block its deletion, each named like the owner dependencies.
func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOU_Success() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")

	attrs, _ := json.Marshal(map[string]interface{}{"name": "Agent One"})
	clearMockCalls(mockEntity, "GetEntityListByOUIDs")
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryAgent, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
		Return([]providers.Entity{
			{ID: "agent-1", Category: providers.EntityCategoryAgent, Type: testAgentType, Attributes: attrs},
			{ID: "agent-2", Category: providers.EntityCategoryAgent, Type: testAgentType},
		}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")
	assert.NoError(suite.T(), err)
	suite.Require().Len(result, 2)
	assert.Equal(suite.T(), "agent-1", result[0].ID)
	assert.Equal(suite.T(), "Agent One", result[0].DisplayName)
	assert.Equal(suite.T(), "agent-2", result[1].ID)
	assert.Equal(suite.T(), "agent-2", result[1].DisplayName, "an agent without a display value is named by its ID")
	for _, usage := range result {
		assert.Equal(suite.T(), resourcedependency.ResourceTypeAgent, usage.ResourceType)
		assert.Equal(suite.T(), resourcedependency.BehaviorRestrict, usage.BehaviorOnDelete)
	}
	mockInbound.AssertNotCalled(suite.T(), "GetEntityIDsByReference", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOU_Empty() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityListByOUIDs")
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryAgent, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
		Return([]providers.Entity{}, nil)

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")
	assert.NoError(suite.T(), err)
	assert.NotNil(suite.T(), result)
	assert.Empty(suite.T(), result)
}

func (suite *AgentServiceTestSuite) TestGetResourceDependencies_ByOU_Error() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityListByOUIDs")
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryAgent, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0, map[string]interface{}(nil)).
		Return(nil, errors.New("store error"))

	result, err := svc.GetResourceDependencies(context.Background(), resourcedependency.ResourceTypeOU, "ou-1")
	assert.Nil(suite.T(), result)
	assert.EqualError(suite.T(), err, "store error")
}

// placementTypeMock returns an entity type service that answers the agent type lookup made with the server's
// authority with the given type or error, and the lookup made with the caller's access with callerErr.
func (suite *AgentServiceTestSuite) placementTypeMock(
	agentType *entitytype.EntityType, svcErr, callerErr *tidcommon.ServiceError,
) *entitytypemock.EntityTypeServiceInterfaceMock {
	mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything, mock.Anything).
		Maybe().Return([]entitytype.AttributeInfo{}, (*tidcommon.ServiceError)(nil))
	mockType.On("GetEntityTypeByHandle", mock.MatchedBy(security.IsRuntimeContext), entitytype.TypeCategoryAgent,
		testAgentType).Return(agentType, svcErr)
	callerType := agentType
	if callerErr != nil {
		callerType = nil
	}
	mockType.On("GetEntityTypeByHandle", mock.MatchedBy(func(ctx context.Context) bool {
		return !security.IsRuntimeContext(ctx)
	}), entitytype.TypeCategoryAgent, testAgentType).Return(callerType, callerErr).Maybe()
	mockType.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything).
		Maybe().Return(map[string]string{}, (*tidcommon.ServiceError)(nil))
	return mockType
}

func (suite *AgentServiceTestSuite) TestCreateAgent_AgentTypePlacement() {
	otherTreeType := &entitytype.EntityType{Handle: testAgentType, OUID: "type-ou"}
	testCases := []struct {
		name         string
		agentType    *entitytype.EntityType
		lookupErr    *tidcommon.ServiceError
		callerErr    *tidcommon.ServiceError
		isParent     bool
		isParentErr  *tidcommon.ServiceError
		expectedCode string
	}{
		{name: "type in an ancestor organization unit", agentType: otherTreeType, isParent: true},
		{name: "type the caller cannot read in an ancestor organization unit", agentType: otherTreeType,
			callerErr: &tidcommon.ErrorUnauthorized, isParent: true},
		{name: "type in another tree", agentType: otherTreeType, expectedCode: ErrorOrganizationUnitMismatch.Code},
		{name: "type the caller cannot read in another tree reads as unknown", agentType: otherTreeType,
			callerErr: &tidcommon.ErrorUnauthorized, expectedCode: ErrorAgentTypeNotFound.Code},
		{name: "type in another tree fails the caller's lookup", agentType: otherTreeType,
			callerErr: &tidcommon.InternalServerError, expectedCode: tidcommon.InternalServerError.Code},
		{name: "unknown type", lookupErr: &entitytype.ErrorAgentTypeNotFound,
			expectedCode: ErrorAgentTypeNotFound.Code},
		{name: "type lookup fails", lookupErr: &tidcommon.InternalServerError,
			expectedCode: tidcommon.InternalServerError.Code},
		{name: "hierarchy lookup fails", agentType: otherTreeType, isParentErr: &tidcommon.InternalServerError,
			expectedCode: tidcommon.InternalServerError.Code},
		{name: "hierarchy lookup finds no organization unit", agentType: otherTreeType,
			isParentErr: &oupkg.ErrorOrganizationUnitNotFound, expectedCode: ErrorOrganizationUnitNotFound.Code},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			svc, _, _, mockOU, _ := suite.setupService()
			svc.entityTypeService = suite.placementTypeMock(tc.agentType, tc.lookupErr, tc.callerErr)
			clearMockCalls(mockOU, "IsParent")
			mockOU.On("IsParent", mock.Anything, "type-ou", testOUID).Return(tc.isParent, tc.isParentErr).Maybe()

			resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
				Type: testAgentType, OUID: testOUID, Attributes: json.RawMessage(`{"name":"placed-agent"}`),
			})

			if tc.expectedCode == "" {
				suite.Require().Nil(svcErr)
				suite.NotNil(resp)
				return
			}
			suite.Nil(resp)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expectedCode, svcErr.Code)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_AgentTypePlacement() {
	misplacedType := &entitytype.EntityType{Handle: testAgentType, OUID: "type-ou"}
	testCases := []struct {
		name         string
		request      model.UpdateAgentRequest
		expectedCode string
	}{
		{
			name:    "neither the organization unit nor the type changes",
			request: model.UpdateAgentRequest{Type: testAgentType, OUID: testOUID},
		},
		{
			name:         "the organization unit changes",
			request:      model.UpdateAgentRequest{Type: testAgentType, OUID: "moved-ou"},
			expectedCode: ErrorOrganizationUnitMismatch.Code,
		},
		{
			name:         "the type changes",
			request:      model.UpdateAgentRequest{Type: "other-type", OUID: testOUID},
			expectedCode: ErrorOrganizationUnitMismatch.Code,
		},
	}

	for _, tc := range testCases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, mockOU, _ := suite.setupService()
			mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
			mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything, mock.Anything).
				Maybe().Return([]entitytype.AttributeInfo{}, (*tidcommon.ServiceError)(nil))
			mockType.On("GetEntityTypeByHandle", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything).
				Return(misplacedType, (*tidcommon.ServiceError)(nil)).Maybe()
			mockType.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryAgent,
				mock.Anything).Maybe().Return(map[string]string{}, (*tidcommon.ServiceError)(nil))
			svc.entityTypeService = mockType
			clearMockCalls(mockOU, "IsParent")
			mockOU.On("IsParent", mock.Anything, "type-ou", mock.Anything).
				Return(false, (*tidcommon.ServiceError)(nil)).Maybe()
			// The stored agent is already outside its type's tree.
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
				Return(buildAgentEntityFixture("misplaced-agent", "", "", ""), nil)

			req := tc.request
			req.Attributes = json.RawMessage(`{"name":"misplaced-agent"}`)
			resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &req)

			if tc.expectedCode == "" {
				suite.Require().Nil(svcErr)
				suite.NotNil(resp)
				mockType.AssertNotCalled(suite.T(), "GetEntityTypeByHandle",
					mock.Anything, mock.Anything, mock.Anything)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.expectedCode, svcErr.Code)
		})
	}
}

// --- error-branch coverage ---

func (suite *AgentServiceTestSuite) TestCreateAgent_EntityCreationFails_NonMappableError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return((*providers.Entity)(nil), errors.New("db error"))

	req := &providers.Agent{Type: testAgentType, OUID: testOUID}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_InboundCreationFails_NonTranslatableError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("inbound boom"))

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, mock.Anything).Return(nil)

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
	mockEntity.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_InboundFails_CompensationDeleteFails() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	createdEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(createdEntity, nil)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("inbound boom"))

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, mock.Anything).
		Return(errors.New("compensation delete failed"))

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.CreateAgent(context.Background(), req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
	mockEntity.AssertCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ExistingOAuthProfileLoadError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).
		Return((*providers.OAuthProfile)(nil), errors.New("db error"))

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_UpdateEntityFails_NonMappableError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return((*providers.Entity)(nil), errors.New("db error"))

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// An entity-layer error that names a client fault, such as attributes the agent type's schema
// rejects, is reported as that fault rather than as a server error.
func (suite *AgentServiceTestSuite) TestUpdateAgent_UpdateEntityFails_MappedError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return((*providers.Entity)(nil), entity.ErrSchemaValidationFailed)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorSchemaValidationFailed.Code, svcErr.Code)
}

// An update naming two OAuth configs is refused before anything is written.
func (suite *AgentServiceTestSuite) TestUpdateAgent_MultipleOAuthConfigsRefused() {
	svc, mockEntity, _, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	oauth := providers.InboundAuthConfigWithSecret{
		Type: providers.OAuthInboundAuthType,
		OAuthConfig: &providers.OAuthConfigWithSecret{
			GrantTypes: []providers.GrantType{providers.GrantTypeClientCredentials},
		},
	}
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type:              testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{oauth, oauth},
	})
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorMultipleOAuthConfigs.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_UpdateSystemCredentialsFails() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockEntity, "UpdateEntity")
	mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).
		Return(&providers.Entity{}, nil)

	clearMockCalls(mockEntity, "UpdateSystemCredentials")
	mockEntity.On("UpdateSystemCredentials", mock.Anything, testAgentID, mock.Anything).
		Return(errors.New("creds boom"))

	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)

	req := &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
				},
			},
		},
	}
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// secretRotationUpdate sets up an update that gives an agent whose client authenticates with a secret a new
// one, recording in order the rotation's revocation before and after the change it wraps, the client's
// reconfiguration and the secret's write. The rotation answers with refusal before the change, or with
// revocationErr after it.
func (suite *AgentServiceTestSuite) secretRotationUpdate(refusal, revocationErr *tidcommon.ServiceError) (
	*agentService, *model.UpdateAgentRequest, *[]string) {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	order := &[]string{}
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture("old-name", "", "", "cid-1"), nil)
	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(&providers.OAuthProfile{
		GrantTypes:              []string{string(providers.GrantTypeClientCredentials)},
		TokenEndpointAuthMethod: string(providers.TokenEndpointAuthMethodClientSecretBasic)}, nil)
	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil).Maybe()
	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(mock.Arguments) { *order = append(*order, "inbound") }).Return(nil).Maybe()
	clearMockCalls(mockEntity, "UpdateSystemCredentials")
	mockEntity.On("UpdateSystemCredentials", mock.Anything, testAgentID, mock.Anything).
		Run(func(mock.Arguments) { *order = append(*order, "secret") }).Return(nil).Maybe()
	mockEntity.On("AuthenticateEntityByID", mock.Anything, testAgentID,
		map[string]interface{}{fieldClientSecret: "a-new-secret"}).
		Return((*entity.AuthenticateResult)(nil), testAgentID, entity.ErrAuthenticationFailed).Maybe()
	mockEntity.EXPECT().RotateClientSecret(mock.Anything, testAgentID, mock.Anything).RunAndReturn(
		func(_ context.Context, _ string, write func() *tidcommon.ServiceError) (*tidcommon.ServiceError,
			*tidcommon.ServiceError) {
			*order = append(*order, "revoke-before")
			if refusal != nil {
				return refusal, nil
			}
			if svcErr := write(); svcErr != nil {
				return svcErr, nil
			}
			*order = append(*order, "revoke-after")
			return nil, revocationErr
		}).Maybe()
	req := &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{{
			Type: providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{
				ClientID:                "cid-1",
				ClientSecret:            "a-new-secret",
				GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
				TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodClientSecretBasic,
			},
		}},
	}
	return svc, req, order
}

// A different secret for a client that authenticated with one replaces it, so the entity service revokes what the
// old secret issued around the whole change, starting before the client is reconfigured.
func (suite *AgentServiceTestSuite) TestUpdateAgent_ANewSecretRevokesAroundTheChange() {
	svc, req, order := suite.secretRotationUpdate(nil, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)

	suite.Require().Nil(svcErr)
	suite.NotNil(resp)
	suite.Equal([]string{"revoke-before", "inbound", "secret", "revoke-after"}, *order)
}

// The secret the agent already has, as every apply of a configuration carries it, replaces nothing: nothing is
// revoked, and it is not written again, which would cut off the refresh tokens issued before.
func (suite *AgentServiceTestSuite) TestUpdateAgent_TheSameSecretRevokesNothing() {
	svc, req, order := suite.secretRotationUpdate(nil, nil)
	req.InboundAuthConfig[0].OAuthConfig.ClientSecret = "the-same-secret"
	entities := svc.entityService.(*entitymock.EntityServiceInterfaceMock)
	entities.On("AuthenticateEntityByID", mock.Anything, testAgentID,
		map[string]interface{}{fieldClientSecret: "the-same-secret"}).
		Return(&entity.AuthenticateResult{EntityID: testAgentID}, "", nil).Once()

	_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)

	suite.Require().Nil(svcErr)
	suite.Equal([]string{"inbound"}, *order, "the unchanged secret was revoked or written again")
}

// When the supplied secret cannot be compared with the stored one, the update is refused rather than guessed at.
func (suite *AgentServiceTestSuite) TestUpdateAgent_RefusedWhenTheSecretCannotBeCompared() {
	svc, req, order := suite.secretRotationUpdate(nil, nil)
	req.InboundAuthConfig[0].OAuthConfig.ClientSecret = "uncomparable-secret"
	entities := svc.entityService.(*entitymock.EntityServiceInterfaceMock)
	entities.On("AuthenticateEntityByID", mock.Anything, testAgentID,
		map[string]interface{}{fieldClientSecret: "uncomparable-secret"}).
		Return((*entity.AuthenticateResult)(nil), "", errors.New("store down")).Once()

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)

	suite.Nil(resp)
	suite.Equal(&tidcommon.InternalServerError, svcErr)
	suite.Empty(*order, "something was written although the secret could not be compared")
}

// A rotation refused before the change changes nothing.
func (suite *AgentServiceTestSuite) TestUpdateAgent_ARefusedRotationChangesNothing() {
	svc, req, order := suite.secretRotationUpdate(&tidcommon.InternalServerError, nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)

	suite.Nil(resp)
	suite.Equal(&tidcommon.InternalServerError, svcErr)
	suite.Equal([]string{"revoke-before"}, *order)
}

// The caller chose the secret, so a revocation that fails once it is written is reported as the update's failure.
func (suite *AgentServiceTestSuite) TestUpdateAgent_AFailedRevocationAfterTheSecretIsReported() {
	svc, req, order := suite.secretRotationUpdate(nil, &tidcommon.InternalServerError)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)

	suite.Nil(resp)
	suite.Equal(&tidcommon.InternalServerError, svcErr)
	suite.Equal([]string{"revoke-before", "inbound", "secret", "revoke-after"}, *order)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ReconcileUpdateInboundFails_NonTranslatableError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)

	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("update boom"))

	req := &model.UpdateAgentRequest{
		Type:                  testAgentType,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ReconcileCreateInboundFails_NonTranslatableError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return((*inboundmodel.InboundClient)(nil), inboundclient.ErrInboundClientNotFound)

	clearMockCalls(mockInbound, "CreateInboundClient")
	mockInbound.On("CreateInboundClient",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("create boom"))

	req := &model.UpdateAgentRequest{
		Type:                  testAgentType,
		InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{AuthFlowID: "flow-1"},
	}
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ReconcileDeleteInboundFails_NonTranslatableError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture("old-name", "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
		Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)

	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).
		Return(errors.New("delete boom"))

	req := &model.UpdateAgentRequest{Type: testAgentType}
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_DeleteInboundClientFails_NonTranslatableError() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).
		Return(errors.New("delete boom"))

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_DeleteEntityFails() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).
		Return(inboundclient.ErrInboundClientNotFound)

	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, testAgentID).
		Return(errors.New("delete entity boom"))

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateAgent_ResolveHandlesFails_NonFKError() {
	svc, _, mockInbound, _, _ := suite.setupService()

	clearMockCalls(mockInbound, "ResolveInboundAuthProfileHandles")
	mockInbound.On("ResolveInboundAuthProfileHandles", mock.Anything, mock.Anything).
		Return(errors.New("resolve boom"))

	req := &providers.Agent{Type: testAgentType, OUID: testOUID}
	_, _, _, svcErr := svc.ValidateAgent(context.Background(), req, "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateAgent_InboundValidateFails_NonTranslatableError() {
	svc, _, mockInbound, _, _ := suite.setupService()

	clearMockCalls(mockInbound, "Validate")
	mockInbound.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(errors.New("validate boom"))

	req := &providers.Agent{
		Type:               testAgentType,
		OUID:               testOUID,
		InboundAuthProfile: providers.InboundAuthProfile{AuthFlowID: "flow-1"},
	}
	_, _, _, svcErr := svc.ValidateAgent(context.Background(), req, "")
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestValidateOUExists_StoreError_NonNotFound() {
	svc, _, _, mockOU, _ := suite.setupService()

	otherErr := &tidcommon.ServiceError{Code: "SOME_OTHER_ERROR"}
	clearMockCalls(mockOU, "IsOrganizationUnitExists")
	mockOU.On("IsOrganizationUnitExists", mock.Anything, testOUID).
		Return(false, otherErr)

	svcErr := svc.validateOUExists(context.Background(), testOUID)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_AbortedWhenCascadeFails() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	svc.SetDependencyRegistry(noopDepRegistry{cascadeErr: errors.New("cascade failed")})

	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agentEntity, nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)

	assert.NotNil(suite.T(), svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
	mockInbound.AssertNotCalled(suite.T(), "DeleteInboundClient", mock.Anything, mock.Anything)
}

// configsWithGrants builds a one-entry inbound auth config carrying the given grant types.
func configsWithGrants(grantTypes []providers.GrantType) []providers.InboundAuthConfigWithSecret {
	return []providers.InboundAuthConfigWithSecret{
		{
			Type:        providers.OAuthInboundAuthType,
			OAuthConfig: &providers.OAuthConfigWithSecret{GrantTypes: grantTypes},
		},
	}
}

// clientAttributesOf reads back the client-token attribute selection, or nil when unset.
func clientAttributesOf(configs []providers.InboundAuthConfigWithSecret) []string {
	token := configs[0].OAuthConfig.Token
	if token == nil || token.AccessToken == nil || token.AccessToken.ClientConfig == nil {
		return nil
	}
	return token.AccessToken.ClientConfig.Attributes
}

func (suite *AgentServiceTestSuite) TestSeedClientSubTypeAttribute_ClientCredentials() {
	configs := configsWithGrants([]providers.GrantType{providers.GrantTypeClientCredentials})

	seedClientSubTypeAttribute(configs)

	assert.Equal(suite.T(), []string{"sub_type"}, clientAttributesOf(configs))
}

// An agent with no grant types receives client_credentials by default, so it is seeded too.
func (suite *AgentServiceTestSuite) TestSeedClientSubTypeAttribute_EmptyGrantTypes() {
	configs := configsWithGrants(nil)

	seedClientSubTypeAttribute(configs)

	assert.Equal(suite.T(), []string{"sub_type"}, clientAttributesOf(configs))
}

// An agent that never receives a token for itself gets no selection.
func (suite *AgentServiceTestSuite) TestSeedClientSubTypeAttribute_SkipsNonClientGrants() {
	configs := configsWithGrants([]providers.GrantType{providers.GrantTypeAuthorizationCode})

	seedClientSubTypeAttribute(configs)

	assert.Nil(suite.T(), clientAttributesOf(configs))
}

// Seeding adds to the caller's selection rather than replacing it.
func (suite *AgentServiceTestSuite) TestSeedClientSubTypeAttribute_AppendsToCallerSelection() {
	configs := configsWithGrants([]providers.GrantType{providers.GrantTypeClientCredentials})
	configs[0].OAuthConfig.Token = &providers.OAuthTokenConfig{
		AccessToken: &providers.AccessTokenConfig{
			ClientConfig: &providers.AccessTokenSubConfig{Attributes: []string{"modelProvider"}},
		},
	}

	seedClientSubTypeAttribute(configs)

	assert.Equal(suite.T(), []string{"modelProvider", "sub_type"}, clientAttributesOf(configs))
}

// An agent with no OAuth inbound config has no client token to carry the claim.
func (suite *AgentServiceTestSuite) TestSeedClientSubTypeAttribute_NoOAuthConfig() {
	configs := []providers.InboundAuthConfigWithSecret{}

	seedClientSubTypeAttribute(configs)

	assert.Empty(suite.T(), configs)
}

// --- Authorization ---

// setupServiceWithAuthz wires a service with permissive entity/inbound/OU mocks and the given
// authorization mock, so authz-specific tests control only the authorization decision.
func (suite *AgentServiceTestSuite) setupServiceWithAuthz(
	authzMock *sysauthzmock.SystemAuthorizationServiceInterfaceMock,
) (*agentService, *entitymock.EntityServiceInterfaceMock) {
	svc, mockEntity, _, _, _ := suite.setupService()
	svc.authzService = authzMock
	return svc, mockEntity
}

// newDenyAuthz returns a mock that denies the given action and allows everything else, so a test
// can pin the denial to one specific check.
func (suite *AgentServiceTestSuite) newDenyAuthz(
	action security.Action, ouID string,
) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, action,
		&sysauthz.ActionContext{
			ResourceType: security.ResourceTypeAgent,
			OUID:         ouID,
			ResourceID:   testAgentID,
		}).Return(false, nil).Maybe()
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, mock.Anything).
		Return(nil).Maybe()
	authzMock.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeDeployment}).Maybe()
	return authzMock
}

// newConfinedAuthz returns a mock for a caller confined to testOUID that may act on agents there and
// nowhere else.
func (suite *AgentServiceTestSuite) newConfinedAuthz() *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(
		func(_ context.Context, _ security.Action, actionCtx *sysauthz.ActionContext) bool {
			return actionCtx.OUID == testOUID
		}, (*tidcommon.ServiceError)(nil)).Maybe()
	authzMock.On("GetBoundary", mock.Anything).
		Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU, OUID: testOUID}).Maybe()
	return authzMock
}

// sharedAgentFixture returns the test agent owned by another organization unit, as a sharee reads it.
func sharedAgentFixture() *providers.Entity {
	e := buildAgentEntityFixture(testAgentName, "", "", "")
	e.OUID = "owner-ou"
	e.OUHandle = "owner"
	e.IsReadOnly = true
	return e
}

func (suite *AgentServiceTestSuite) TestCreateAgent_AuthzDenied() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, security.ActionCreateAgent,
		&sysauthz.ActionContext{ResourceType: security.ResourceTypeAgent, OUID: testOUID}).
		Return(false, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		Type: testAgentType, OUID: testOUID,
	})

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestGetAgent_AuthzDenied() {
	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionReadAgent, testOUID))

	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgent_OwnedAgentIsOwnedByOU() {
	for name, readOnly := range map[string]bool{"stored": false, "declared": true} {
		suite.Run(name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
			agentEntity.IsReadOnly = readOnly
			clearMockCalls(mockEntity, "GetEntity")
			mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

			resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)

			suite.Require().Nil(svcErr)
			assert.Equal(suite.T(), new(true), resp.IsOwnedByOU)
			assert.Equal(suite.T(), readOnly, resp.IsReadOnly)
			assert.Equal(suite.T(), testOUID, resp.OUID)
		})
	}
}

func (suite *AgentServiceTestSuite) TestGetAgent_SharedIntoCallersOrganizationUnit() {
	tests := []struct {
		name       string
		visible    bool
		visibleErr *tidcommon.ServiceError
		wantErr    string
	}{
		{name: "shared into the unit", visible: true},
		{name: "not shared into the unit", wantErr: tidcommon.ErrorUnauthorized.Code},
		{name: "unit gone", visibleErr: &oupkg.ErrorOrganizationUnitNotFound,
			wantErr: tidcommon.ErrorUnauthorized.Code},
		{name: "visibility failure", visibleErr: &tidcommon.InternalServerError,
			wantErr: tidcommon.InternalServerError.Code},
	}
	for _, tc := range tests {
		suite.Run(tc.name, func() {
			svc, mockEntity := suite.setupServiceWithAuthz(suite.newConfinedAuthz())
			clearMockCalls(mockEntity, "GetEntity")
			mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(sharedAgentFixture(), nil)
			sharingMock := sharingmock.NewSharingServiceInterfaceMock(suite.T())
			sharingMock.On("IsVisible", mock.MatchedBy(security.IsRuntimeContext), agentSharingType,
				testAgentID, testOUID).Return(tc.visible, tc.visibleErr).Once()
			svc.sharingService = sharingMock

			resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)

			if tc.wantErr != "" {
				assert.Nil(suite.T(), resp)
				suite.Require().NotNil(svcErr)
				assert.Equal(suite.T(), tc.wantErr, svcErr.Code)
				return
			}
			suite.Require().Nil(svcErr)
			assert.Equal(suite.T(), new(false), resp.IsOwnedByOU)
			assert.True(suite.T(), resp.IsReadOnly)
			assert.Equal(suite.T(), testOUID, resp.OUID, "a shared agent is read under the unit it is shared into")
		})
	}
}

// A confined caller that may not read agents in its own unit is refused without asking about sharing.
func (suite *AgentServiceTestSuite) TestGetAgent_SharedWithoutReadInCallersOrganizationUnit() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	authzMock.On("GetBoundary", mock.Anything).Return(sysauthz.Boundary{Type: sysauthz.BoundaryTypeOU, OUID: testOUID})
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(sharedAgentFixture(), nil)
	sharingMock := sharingmock.NewSharingServiceInterfaceMock(suite.T())
	sharingMock.On("IsVisible", mock.MatchedBy(security.IsRuntimeContext), agentSharingType, testAgentID,
		testOUID).Return(true, nil).Once()
	svc.sharingService = sharingMock

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
}

// The unit an agent is shared into reads it, but changing or deleting it is refused as read only.
func (suite *AgentServiceTestSuite) TestSharedAgentIsReadOnlyToCallersOrganizationUnit() {
	writes := map[string]func(svc *agentService) *tidcommon.ServiceError{
		"update": func(svc *agentService) *tidcommon.ServiceError {
			_, svcErr := svc.UpdateAgent(context.Background(), testAgentID,
				&model.UpdateAgentRequest{Type: testAgentType})
			return svcErr
		},
		"update credentials": func(svc *agentService) *tidcommon.ServiceError {
			return svc.UpdateAgentCredentials(context.Background(), testAgentID, json.RawMessage(`{"key":"v"}`))
		},
		"regenerate secret": func(svc *agentService) *tidcommon.ServiceError {
			_, svcErr := svc.RegenerateAgentSecret(context.Background(), testAgentID)
			return svcErr
		},
		"delete": func(svc *agentService) *tidcommon.ServiceError {
			return svc.DeleteAgent(context.Background(), testAgentID)
		},
	}
	for name, write := range writes {
		suite.Run(name, func() {
			svc, mockEntity := suite.setupServiceWithAuthz(suite.newConfinedAuthz())
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(sharedAgentFixture(), nil)

			svcErr := write(svc)

			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
			mockEntity.AssertNotCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_AuthzDeniedOnExistingOU() {
	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionUpdateAgent, testOUID))

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType,
	})

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
}

// A caller authorized on the agent's current OU must still be refused when moving the agent into an
// OU it does not control, and the agent must not be written.
func (suite *AgentServiceTestSuite) TestUpdateAgent_AuthzDeniedOnDestinationOU() {
	const destinationOUID = "ou-id-destination"

	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionUpdateAgent, destinationOUID))

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUID: destinationOUID,
	})

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_AuthzDenied() {
	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionDeleteAgent, testOUID))

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestDeleteAgent_GrantNotPermitted() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testAgentID).
		Return(&sysauthz.ErrorGrantNotPermitted)
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	svcErr := svc.DeleteAgent(context.Background(), testAgentID)

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "DeleteEntity", mock.Anything, mock.Anything)
}

// A new secret lets the caller act as the agent, so a caller who does not hold the agent's permissions cannot
// regenerate it.
func (suite *AgentServiceTestSuite) TestValidateClientSecretRegeneration_GrantNotPermitted() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testAgentID).
		Return(&sysauthz.ErrorGrantNotPermitted).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", "cid-1"), nil)

	svcErr := svc.ValidateClientSecretRegeneration(context.Background(), testAgentID)

	suite.Require().NotNil(svcErr)
	suite.Equal(sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
}

// Setting the agent's credentials lets the caller act as the agent, so a caller who does not hold the agent's
// permissions cannot set them.
func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_GrantNotPermitted() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testAgentID).
		Return(&sysauthz.ErrorGrantNotPermitted).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID,
		json.RawMessage(`{"password":"N3w-agent-pa55word!"}`))

	suite.Require().NotNil(svcErr)
	suite.Equal(sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// An administrator's write for a personal agent is refused, and nothing is stored.
func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_RefusesAPersonalAgent() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(
		withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""), providers.AgentKindPersonalAssistant), nil)

	svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID, json.RawMessage(ownedPasswordBody))

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorPersonalAgentCredentialsNotUpdatable.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// credentialTypeMock returns an entity type service whose agent type declares a password credential.
func (suite *AgentServiceTestSuite) credentialTypeMock() *entitytypemock.EntityTypeServiceInterfaceMock {
	mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything,
		entitytype.AttributeFilter{AllowCredential: true}).
		Return([]entitytype.AttributeInfo{{Attribute: "password", Credential: true}},
			(*tidcommon.ServiceError)(nil)).Maybe()
	return mockType
}

// An update through the API refuses a credential attribute, as a user's does.
func (suite *AgentServiceTestSuite) TestUpdateAgent_RefusesACredentialAttribute() {
	svc, mockEntity, _, _, _ := suite.setupService()
	svc.entityTypeService = suite.credentialTypeMock()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type:       testAgentType,
		Attributes: json.RawMessage(`{"name":"renamed","password":"s3cret"}`),
	})

	suite.Nil(resp)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCredentialUpdateNotAllowed.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// A type with no credential, or an update that names none, is not refused.
func (suite *AgentServiceTestSuite) TestRefuseCredentialAttributes_AllowsWhatIsNotACredential() {
	svc, _, _, _, _ := suite.setupService()

	suite.Nil(svc.refuseCredentialAttributes(context.Background(), testAgentType, nil))
	suite.Nil(svc.refuseCredentialAttributes(context.Background(), testAgentType, json.RawMessage(`{"name":"x"}`)))

	svc.entityTypeService = suite.credentialTypeMock()
	suite.Nil(svc.refuseCredentialAttributes(context.Background(), testAgentType, json.RawMessage(`{"name":"x"}`)))
	suite.Equal(ErrorInvalidRequestFormat.Code,
		svc.refuseCredentialAttributes(context.Background(), testAgentType, json.RawMessage(`[1]`)).Code)
}

// An unknown type is left to other checks, and any other lookup failure refuses the update.
func (suite *AgentServiceTestSuite) TestRefuseCredentialAttributes_TypeLookupFailures() {
	cases := []struct {
		name   string
		lookup *tidcommon.ServiceError
		want   string
	}{
		{name: "unknown type", lookup: &entitytype.ErrorEntityTypeNotFound},
		{name: "lookup failure", lookup: &tidcommon.InternalServerError, want: tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, _, _, _, _ := suite.setupService()
			mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
			mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything, mock.Anything).
				Return(([]entitytype.AttributeInfo)(nil), tc.lookup)
			svc.entityTypeService = mockType

			svcErr := svc.refuseCredentialAttributes(context.Background(), testAgentType,
				json.RawMessage(`{"password":"s3cret"}`))

			if tc.want == "" {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.want, svcErr.Code)
		})
	}
}

// An update that sets no secret can still hand the agent to new credentials, here a switch to
// private_key_jwt, so every update needs the caller to hold the agent's permissions.
func (suite *AgentServiceTestSuite) TestUpdateAgent_GrantNotPermitted() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testAgentID).
		Return(&sysauthz.ErrorGrantNotPermitted)
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	req := &model.UpdateAgentRequest{
		Type: testAgentType,
		InboundAuthConfig: []providers.InboundAuthConfigWithSecret{
			{
				Type: providers.OAuthInboundAuthType,
				OAuthConfig: &providers.OAuthConfigWithSecret{
					GrantTypes:              []providers.GrantType{providers.GrantTypeClientCredentials},
					TokenEndpointAuthMethod: providers.TokenEndpointAuthMethodPrivateKeyJWT,
				},
			},
		},
	}
	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, req)
	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestGetAgentGroups_AuthzDenied() {
	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionReadAgent, testOUID))

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgentGroups(context.Background(), testAgentID, 10, 0)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestGetAgentRoles_AuthzDenied() {
	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionReadAgent, testOUID))

	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgentRoles(context.Background(), testAgentID, 10, 0)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
}

// A restricted caller lists through the OU-filtered store query, not the unfiltered one.
func (suite *AgentServiceTestSuite) TestGetAgentList_FiltersByAccessibleOUs() {
	accessibleOUIDs := []string{testOUID, "other-ou"}

	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents,
		security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: accessibleOUIDs}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	clearMockCalls(mockEntity, "GetEntityListCountByOUIDs")
	mockEntity.On("GetEntityListCountByOUIDs", mock.Anything,
		providers.EntityCategoryAgent, accessibleOUIDs, mock.Anything).Return(1, nil)

	clearMockCalls(mockEntity, "GetEntityListByOUIDs")
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryAgent,
		accessibleOUIDs, mock.Anything, mock.Anything, mock.Anything).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, false)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityList", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

// A caller that may list one organization unit lists, with no filter, the agents it owns, then the ones
// shared into it.
func (suite *AgentServiceTestSuite) TestGetAgentList_InCallersOnlyOrganizationUnit() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: []string{testOUID}}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	mockEntity.On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryAgent, testOUID,
		entity.OUEntityScopeAll, 10, 0, map[string]interface{}(nil)).
		Return(&entity.OUEntityPage{
			Owned:        []providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")},
			Shared:       []providers.Entity{*sharedAgentFixture()},
			TotalResults: 2,
		}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 2, resp.TotalResults)
	suite.Require().Len(resp.Agents, 2)
	assert.Equal(suite.T(), new(true), resp.Agents[0].IsOwnedByOU)
	assert.Equal(suite.T(), new(false), resp.Agents[1].IsOwnedByOU)
	assert.True(suite.T(), resp.Agents[1].IsReadOnly)
	assert.Equal(suite.T(), testOUID, resp.Agents[1].OUID)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListByOUIDs", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// Other conditions cannot match shared agents, so a list they narrow keeps to the owned agents.
func (suite *AgentServiceTestSuite) TestGetAgentList_FilteredInCallersOnlyOrganizationUnit() {
	accessibleOUIDs := []string{testOUID}
	filters := map[string]interface{}{"name": testAgentName}
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents, security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{IDs: accessibleOUIDs}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	clearMockCalls(mockEntity, "GetEntityListCountByOUIDs")
	clearMockCalls(mockEntity, "GetEntityListByOUIDs")
	mockEntity.On("GetEntityListCountByOUIDs", mock.Anything, providers.EntityCategoryAgent, accessibleOUIDs,
		filters).Return(1, nil)
	mockEntity.On("GetEntityListByOUIDs", mock.Anything, providers.EntityCategoryAgent, accessibleOUIDs, 10, 0,
		filters).Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, filters, false)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Agents, 1)
	assert.Equal(suite.T(), new(true), resp.Agents[0].IsOwnedByOU)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityPageInOU", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A caller with no accessible OUs gets an empty page without querying the store.
func (suite *AgentServiceTestSuite) TestGetAgentList_NoAccessibleOUs() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents,
		security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{}}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, false)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), 0, resp.TotalResults)
	assert.Empty(suite.T(), resp.Agents)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListByOUIDs", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// An organization unit filter lists the agents it owns, then the ones shared into it, each shared
// agent under the listed organization unit.
func (suite *AgentServiceTestSuite) TestGetAgentList_InOrganizationUnit() {
	svc, mockEntity, _, _, _ := suite.setupService()

	mockEntity.On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryAgent, testOUID,
		entity.OUEntityScopeAll, 1, 0, map[string]interface{}(nil)).
		Return(&entity.OUEntityPage{
			Owned: []providers.Entity{{ID: "owned-agent", Category: providers.EntityCategoryAgent,
				OUID: testOUID}},
			Shared: []providers.Entity{{ID: "shared-agent", Category: providers.EntityCategoryAgent,
				OUID: "owner-ou", OUHandle: "owner"}},
			TotalResults: 3,
		}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 1, 0,
		map[string]interface{}{"ouId": testOUID}, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 3, resp.TotalResults)
	assert.Equal(suite.T(), 2, resp.Count)
	suite.Require().Len(resp.Agents, 2)
	assert.Equal(suite.T(), "owned-agent", resp.Agents[0].ID)
	assert.Equal(suite.T(), new(true), resp.Agents[0].IsOwnedByOU)
	assert.False(suite.T(), resp.Agents[0].IsReadOnly)
	assert.Equal(suite.T(), "shared-agent", resp.Agents[1].ID)
	assert.Equal(suite.T(), new(false), resp.Agents[1].IsOwnedByOU)
	assert.True(suite.T(), resp.Agents[1].IsReadOnly)
	assert.Equal(suite.T(), testOUID, resp.Agents[1].OUID)
	assert.Empty(suite.T(), resp.Agents[1].OUHandle)
	suite.Require().NotEmpty(resp.Links)
	assert.Contains(suite.T(), resp.Links[0].Href, "&filter=ouId+eq+%22"+testOUID+"%22")
	mockEntity.AssertNotCalled(suite.T(), "GetEntityList", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

// A filter on the kind or the owner is matched against the system attributes, with the rest of the filter on
// the schema attributes.
func (suite *AgentServiceTestSuite) TestGetAgentList_FilterOnSystemAttributes() {
	svc, mockEntity, _, _, _ := suite.setupService()
	filters := map[string]interface{}{fieldKind: "personal-assistant", "name": "x"}
	want := entity.SystemAttributeQuery{
		SystemAttributes: map[string]interface{}{fieldKind: "personal-assistant"},
		Attributes:       map[string]interface{}{"name": "x"},
	}
	mockEntity.On("GetEntityListCountBySystemAttributes", mock.Anything, providers.EntityCategoryAgent, want).
		Return(1, nil).Once()
	mockEntity.On("GetEntityListBySystemAttributes", mock.Anything, providers.EntityCategoryAgent, want, 10, 0).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")}, nil).Once()

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, filters, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityList", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

// A caller who cannot list agents from the filtered organization unit gets an empty page.
func (suite *AgentServiceTestSuite) TestGetAgentList_InOrganizationUnitWithoutAccess() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents,
		security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{"other-ou"}}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0,
		map[string]interface{}{"ouId": testOUID}, false)

	suite.Require().Nil(svcErr)
	assert.Zero(suite.T(), resp.TotalResults)
	assert.Empty(suite.T(), resp.Agents)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityPageInOU", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A restricted caller lists an organization unit it has access to.
func (suite *AgentServiceTestSuite) TestGetAgentList_InAccessibleOrganizationUnit() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents,
		security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{testOUID}}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	mockEntity.On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryAgent, testOUID,
		entity.OUEntityScopeAll, 10, 0, map[string]interface{}(nil)).
		Return(&entity.OUEntityPage{
			Owned:        []providers.Entity{*buildAgentEntityFixture(testAgentName, "", "", "")},
			TotalResults: 1,
		}, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0,
		map[string]interface{}{"ouId": testOUID}, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	suite.Require().Len(resp.Agents, 1)
	assert.Equal(suite.T(), new(true), resp.Agents[0].IsOwnedByOU)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_InOrganizationUnitError() {
	svc, mockEntity, _, _, _ := suite.setupService()

	mockEntity.On("GetEntityPageInOU", mock.Anything, providers.EntityCategoryAgent, testOUID,
		entity.OUEntityScopeAll, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, errors.New("db error"))

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0,
		map[string]interface{}{"ouId": testOUID}, false)

	assert.Nil(suite.T(), resp)
	assert.Equal(suite.T(), &tidcommon.InternalServerError, svcErr)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_InvalidOrganizationUnitFilter() {
	for name, filters := range map[string]map[string]interface{}{
		"a number":               {"ouId": int64(5)},
		"an empty ID":            {"ouId": ""},
		"with another attribute": {"ouId": testOUID, "name": testAgentName},
	} {
		suite.Run(name, func() {
			svc, _, _, _, _ := suite.setupService()

			resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, filters, false)

			assert.Nil(suite.T(), resp)
			assert.Equal(suite.T(), &ErrorInvalidFilter, svcErr)
		})
	}
}

// The system attribute lookup keeps the caller's OU scope.
func (suite *AgentServiceTestSuite) TestGetAgentList_FilterOnSystemAttributesInAccessibleOUs() {
	accessibleOUIDs := []string{testOUID}
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents,
		security.ResourceTypeOU).
		Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: accessibleOUIDs}, nil).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
	want := entity.SystemAttributeQuery{
		SystemAttributes: map[string]interface{}{fieldOwnerID: "user-1"},
		Attributes:       map[string]interface{}{},
	}
	mockEntity.On("GetEntityListCountBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
		want, accessibleOUIDs).Return(1, nil).Once()
	mockEntity.On("GetEntityListBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
		want, accessibleOUIDs, 10, 0).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "user-1", "")}, nil).Once()

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0,
		map[string]interface{}{fieldOwner: "user-1"}, false)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 1, resp.TotalResults)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListByOUIDs", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestSystemAttributeQuery() {
	assert.Nil(suite.T(), systemAttributeQuery(nil))
	assert.Nil(suite.T(), systemAttributeQuery(map[string]interface{}{"name": "x"}),
		"a filter on schema attributes only keeps the existing lookup")
	assert.Equal(suite.T(), &entity.SystemAttributeQuery{
		SystemAttributes: map[string]interface{}{fieldKind: "personal-assistant", fieldOwnerID: "user-1"},
		Attributes:       map[string]interface{}{"name": "x"},
	}, systemAttributeQuery(map[string]interface{}{
		fieldKind: "personal-assistant", fieldOwner: "user-1", "name": "x",
	}))
}

// The owner reads their personal agent as GetAgent returns it, with the display when asked for.
func (suite *AgentServiceTestSuite) TestGetOwnedAgent() {
	svc, mockEntity, _, mockOU, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(withKind(
		buildAgentEntityFixture(testAgentName, "", "alice", ""), providers.AgentKindPersonalAssistant), nil)
	clearMockCalls(mockOU, "GetOrganizationUnitHandlesByIDs")
	mockOU.On("GetOrganizationUnitHandlesByIDs", mock.Anything, []string{testOUID}).
		Return(map[string]string{testOUID: "test-ou"}, (*tidcommon.ServiceError)(nil))

	resp, svcErr := svc.GetOwnedAgent(ownerContext(testOUID), "alice", testAgentID, true)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), testAgentID, resp.ID)
	assert.Equal(suite.T(), localOwner("alice"), resp.Owner)
	assert.Equal(suite.T(), "test-ou", resp.OUHandle)
}

// The owner reads any agent they own, not only a personal one.
func (suite *AgentServiceTestSuite) TestGetOwnedAgent_AnyKind() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "alice", ""), nil)

	resp, svcErr := svc.GetOwnedAgent(ownerContext(testOUID), "alice", testAgentID, false)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp)
	assert.Empty(suite.T(), resp.Kind)
}

// A failure building the owner's read is a server error.
func (suite *AgentServiceTestSuite) TestGetOwnedAgent_ResponseFails() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(withKind(
		buildAgentEntityFixture(testAgentName, "", "alice", ""), providers.AgentKindPersonalAssistant), nil)
	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).Return(nil, errors.New("db down"))

	resp, svcErr := svc.GetOwnedAgent(ownerContext(testOUID), "alice", testAgentID, false)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// Anything but the owner's agent of the kind asked for is not found, so the answer reveals nothing.
func (suite *AgentServiceTestSuite) TestOwnedAgentMethods_NotFound() {
	personal := withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""),
		providers.AgentKindPersonalAssistant)
	ordinary := buildAgentEntityFixture(testAgentName, "", "alice", "")
	notAnAgent := withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""),
		providers.AgentKindPersonalAssistant)
	notAnAgent.Category = providers.EntityCategoryUser
	externallyOwned := buildAgentEntityFixture(testAgentName, "", "", "")
	externallyOwned.SystemAttributes, _ = json.Marshal(map[string]interface{}{
		fieldOwner: storedOwner("alice", false), fieldKind: providers.AgentKindPersonalAssistant,
	})
	inAnotherOU := withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""),
		providers.AgentKindPersonalAssistant)
	inAnotherOU.OUID = "other-ou"
	cases := []struct {
		name   string
		owner  string
		entity *providers.Entity
		err    error
	}{
		{"another owner's agent", "bob", personal, nil},
		{"an agent outside the token's organization unit", "alice", inAnotherOU, nil},
		{"an external owner with the caller's ID", "alice", externallyOwned, nil},
		{"an agent of another kind", "alice", ordinary, nil},
		{"not an agent", "alice", notAnAgent, nil},
		{"missing", "alice", nil, entity.ErrEntityNotFound},
		{"no owner", "", personal, nil},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntity")
			mockEntity.On("GetEntity", mock.Anything, testAgentID).Maybe().Return(tc.entity, tc.err)

			_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), tc.owner, testAgentID,
				providers.AgentKindPersonalAssistant, ownedAgentUpdate(
					[]providers.GrantType{providers.GrantTypeAuthorizationCode}, []string{"https://a.example.com/cb"}))
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)

			svcErr = svc.DeleteOwnedAgent(ownerContext(testOUID), tc.owner, testAgentID,
				providers.AgentKindPersonalAssistant)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)

			if tc.entity == ordinary {
				return
			}
			_, svcErr = svc.GetOwnedAgent(ownerContext(testOUID), tc.owner, testAgentID, false)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
		})
	}
}

// ownerContext returns a context whose token is alice's, naming ouID as its organization unit.
func ownerContext(ouID string) context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("alice", ouID, "", nil, nil))
}

// withSelfServiceMaxAge sets a self-service maximum authentication age of 300 seconds for one test.
func withSelfServiceMaxAge(t *testing.T) {
	maxAge := 300
	config.ResetServerRuntime()
	cfg := &config.Config{}
	cfg.User.SelfService.MaxAuthenticationAgeSeconds = &maxAge
	if err := config.InitializeServerRuntime("", cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(config.ResetServerRuntime)
}

// recentOwnerContext is the owner's request in testOUID, signed in authAgo before now.
func recentOwnerContext(authAgo time.Duration) context.Context {
	return security.WithSecurityContextTest(context.Background(), security.NewSecurityContextForTest("alice",
		testOUID, "", nil, map[string]interface{}{"auth_time": float64(time.Now().Add(-authAgo).Unix())}))
}

// The owner's list comes from the indexed owner and kind lookup in the token's organization unit, paginated like
// /agents.
func (suite *AgentServiceTestSuite) TestGetOwnedAgents() {
	svc, mockEntity, _, _, _ := suite.setupService()
	want := entity.SystemAttributeQuery{SystemAttributes: map[string]interface{}{
		fieldOwnerID: "alice", fieldOwnerIsLocal: true, fieldKind: string(providers.AgentKindPersonalAssistant),
	}}
	mockEntity.On("GetEntityListCountBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
		want, []string{testOUID}).Return(3, nil).Once()
	mockEntity.On("GetEntityListBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
		want, []string{testOUID}, 2, 1).
		Return([]providers.Entity{*withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""),
			providers.AgentKindPersonalAssistant)}, nil).Once()

	resp, svcErr := svc.GetOwnedAgents(ownerContext(testOUID), "alice", providers.AgentKindPersonalAssistant, 2, 1)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), 3, resp.TotalResults)
	assert.Equal(suite.T(), 2, resp.StartIndex)
	suite.Require().Len(resp.Agents, 1)
	assert.Equal(suite.T(), testAgentID, resp.Agents[0].ID)
	assert.Equal(suite.T(), localOwner("alice"), resp.Agents[0].Owner)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, resp.Agents[0].Kind)
	suite.Require().NotEmpty(resp.Links)
	for _, link := range resp.Links {
		assert.True(suite.T(), strings.HasPrefix(link.Href, ownedAgentsBasePath+"?"), link.Href)
		assert.Contains(suite.T(), link.Href, "&kind=personal-assistant", "the pages keep the kind")
	}
}

// Without a kind, the owner's list holds every agent they own in the token's organization unit.
func (suite *AgentServiceTestSuite) TestGetOwnedAgents_EveryKind() {
	svc, mockEntity, _, _, _ := suite.setupService()
	want := entity.SystemAttributeQuery{SystemAttributes: map[string]interface{}{
		fieldOwnerID: "alice", fieldOwnerIsLocal: true,
	}}
	mockEntity.On("GetEntityListCountBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
		want, []string{testOUID}).Return(1, nil).Once()
	mockEntity.On("GetEntityListBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
		want, []string{testOUID}, 30, 0).
		Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "alice", "")}, nil).Once()

	resp, svcErr := svc.GetOwnedAgents(ownerContext(testOUID), "alice", "", 0, 0)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Agents, 1)
	for _, link := range resp.Links {
		assert.NotContains(suite.T(), link.Href, "kind=", link.Href)
	}
}

// A token that names no organization unit lists none of the owner's agents, without reading them.
func (suite *AgentServiceTestSuite) TestGetOwnedAgents_NoOrganizationUnit() {
	svc, mockEntity, _, _, _ := suite.setupService()

	resp, svcErr := svc.GetOwnedAgents(ownerContext(""), "alice", providers.AgentKindPersonalAssistant, 0, 0)

	suite.Require().Nil(svcErr)
	assert.Zero(suite.T(), resp.TotalResults)
	assert.Empty(suite.T(), resp.Agents)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListBySystemAttributesAndOUIDs", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListBySystemAttributes", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestGetOwnedAgents_Errors() {
	svc, _, _, _, _ := suite.setupService()
	_, svcErr := svc.GetOwnedAgents(ownerContext(testOUID), "alice", providers.AgentKindPersonalAssistant, -1, 0)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.ClientErrorType, svcErr.Type)

	svc, mockEntity, _, _, _ := suite.setupService()
	mockEntity.On("GetEntityListCountBySystemAttributesAndOUIDs", mock.Anything, mock.Anything, mock.Anything,
		mock.Anything).Return(0, errors.New("store down")).Once()
	_, svcErr = svc.GetOwnedAgents(ownerContext(testOUID), "alice", providers.AgentKindPersonalAssistant, 0, 0)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// setupOwnedAgentUpdate returns a service with alice's personal agent stored, with the authorization code grant.
func (suite *AgentServiceTestSuite) setupOwnedAgentUpdate(certificate *inboundmodel.Certificate) (
	*agentService, *entitymock.EntityServiceInterfaceMock, *inboundclientmock.InboundClientServiceInterfaceMock) {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	owned := withKind(buildAgentEntityFixture(testAgentName, "desc", "alice", "cid-123"),
		providers.AgentKindPersonalAssistant)
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Maybe().Return(owned, nil)
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Maybe().Return(owned, nil)
	clearMockCalls(mockInbound, "GetInboundClientByEntityID")
	mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).Maybe().
		Return(&inboundmodel.InboundClient{ID: testAgentID, AuthFlowID: "flow-1"}, nil)
	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Maybe().Return(&providers.OAuthProfile{
		GrantTypes:              []string{string(providers.GrantTypeAuthorizationCode)},
		ResponseTypes:           []string{string(providers.ResponseTypeCode)},
		RedirectURIs:            []string{"https://a.example.com/cb"},
		PKCERequired:            true,
		TokenEndpointAuthMethod: string(providers.TokenEndpointAuthMethodClientSecretBasic),
	}, nil)
	clearMockCalls(mockInbound, "GetCertificate")
	mockInbound.On("GetCertificate", mock.Anything, cert.CertificateReferenceTypeOAuthApp, "cid-123").Maybe().
		Return(certificate, (*inboundclient.CertOperationError)(nil))
	return svc, mockEntity, mockInbound
}

// ownedAgentUpdate returns a full owner update with the given grant types and redirect URIs.
func ownedAgentUpdate(grants []providers.GrantType, redirectURIs []string) *model.UpdateOwnedAgentRequest {
	return &model.UpdateOwnedAgentRequest{
		Description:  "new",
		Attributes:   json.RawMessage(`{"name":"renamed"}`),
		GrantTypes:   grants,
		RedirectURIs: redirectURIs,
	}
}

// The update replaces the editable part: the attributes, the OAuth profile's grants and redirect URIs, and the
// description. Without the authorization code grant, response types and PKCE go; the stored key is kept, and
// the description is written with the owner, client ID and kind it had.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_ReplacesTheEditablePart() {
	key := &inboundmodel.Certificate{Type: providers.CertificateTypeJWKSURI, Value: "https://a.example.com/jwks"}
	svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(key)
	req := ownedAgentUpdate([]providers.GrantType{providers.GrantTypeCIBA, providers.GrantTypeRefreshToken},
		[]string{"https://b.example.com/cb"})
	mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, req.Attributes).Return(nil).Once()
	var sysAttrs json.RawMessage
	mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).
		Run(func(args mock.Arguments) { sysAttrs = args.Get(2).(json.RawMessage) }).Return(nil).Once()
	var written *providers.OAuthProfile
	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient", mock.Anything, mock.Anything, mock.Anything, false, "cid-123").
		Run(func(args mock.Arguments) { written = args.Get(2).(*providers.OAuthProfile) }).Return(nil).Once()

	resp, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, req)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(written)
	assert.Equal(suite.T(), []string{string(providers.GrantTypeCIBA), string(providers.GrantTypeRefreshToken)},
		written.GrantTypes)
	suite.Require().NotNil(resp)
	assert.Equal(suite.T(), testAgentID, resp.ID)
	assert.Equal(suite.T(), localOwner("alice"), resp.Owner)
	assert.Equal(suite.T(), providers.AgentKindPersonalAssistant, resp.Kind)
	assert.Equal(suite.T(), "flow-1", resp.AuthFlowID)
	suite.Require().NotNil(resp.Lifespan, "the response carries the lifespan, as an administrator's update does")
	assert.Equal(suite.T(), model.LifespanPhaseUnbounded, resp.Lifespan.Phase)
	suite.Require().Len(resp.InboundAuthConfig, 1)
	suite.Require().NotNil(resp.InboundAuthConfig[0].OAuthConfig)
	assert.Equal(suite.T(), "cid-123", resp.InboundAuthConfig[0].OAuthConfig.ClientID)
	assert.Empty(suite.T(), resp.InboundAuthConfig[0].OAuthConfig.ClientSecret)
	assert.Empty(suite.T(), written.ResponseTypes)
	assert.False(suite.T(), written.PKCERequired)
	assert.Equal(suite.T(), []string{"https://b.example.com/cb"}, written.RedirectURIs)
	assert.Equal(suite.T(), key, written.Certificate, "the stored key is kept")
	assert.Equal(suite.T(), model.AgentSystemAttributes{
		Description: "new", Owner: localOwner("alice"), ClientID: "cid-123", Kind: providers.AgentKindPersonalAssistant,
	}, readSystemAttributes(sysAttrs))
}

// The authorization code grant comes with response type code and PKCE, and a description left out is cleared.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_AuthorizationCode() {
	svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(nil)
	req := ownedAgentUpdate([]providers.GrantType{providers.GrantTypeAuthorizationCode},
		[]string{"https://a.example.com/cb"})
	req.Description = ""
	mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
	var sysAttrs json.RawMessage
	mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).
		Run(func(args mock.Arguments) { sysAttrs = args.Get(2).(json.RawMessage) }).Return(nil).Once()
	var written *providers.OAuthProfile
	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient", mock.Anything, mock.Anything, mock.Anything, false, "cid-123").
		Run(func(args mock.Arguments) { written = args.Get(2).(*providers.OAuthProfile) }).Return(nil).Once()

	_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, req)

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(written)
	assert.Equal(suite.T(), []string{string(providers.ResponseTypeCode)}, written.ResponseTypes)
	assert.True(suite.T(), written.PKCERequired)
	assert.Empty(suite.T(), readSystemAttributes(sysAttrs).Description)
}

// A missing part or a refused change writes nothing.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_Refused() {
	authCode := []providers.GrantType{providers.GrantTypeAuthorizationCode}
	redirect := []string{"https://a.example.com/cb"}
	withAttributes := func(attributes string) *model.UpdateOwnedAgentRequest {
		req := ownedAgentUpdate(authCode, redirect)
		req.Attributes = json.RawMessage(attributes)
		return req
	}
	cases := []struct {
		name     string
		req      *model.UpdateOwnedAgentRequest
		validate error
		code     string
	}{
		{"an empty body", &model.UpdateOwnedAgentRequest{}, nil, ErrorInvalidRequestFormat.Code},
		{"no attributes", withAttributes(""), nil, ErrorInvalidRequestFormat.Code},
		{"null attributes", withAttributes("null"), nil, ErrorInvalidRequestFormat.Code},
		{"no grant types", ownedAgentUpdate(nil, redirect), nil, ErrorInvalidRequestFormat.Code},
		{"no redirect URIs", ownedAgentUpdate(authCode, nil), nil, ErrorInvalidRequestFormat.Code},
		{"a grant outside the personal set", ownedAgentUpdate(
			[]providers.GrantType{providers.GrantTypeClientCredentials}, redirect),
			nil, ErrorGrantTypeNotAllowedForPersonalAgent.Code},
		{"the inbound client rules", ownedAgentUpdate(authCode, []string{}),
			inboundclient.ErrOAuthAuthCodeRequiresRedirectURIs, ""},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(nil)
			if tc.validate != nil {
				clearMockCalls(mockInbound, "Validate")
				mockInbound.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything,
					mock.Anything).Return(tc.validate).Once()
			}

			_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
				providers.AgentKindPersonalAssistant, tc.req)

			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tidcommon.ClientErrorType, svcErr.Type)
			if tc.code != "" {
				assert.Equal(suite.T(), tc.code, svcErr.Code)
			}
			mockEntity.AssertNotCalled(suite.T(), "UpdateAttributes", mock.Anything, mock.Anything, mock.Anything)
			mockInbound.AssertNotCalled(suite.T(), "UpdateInboundClient",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// An empty grant list leaves the agent with no grants, and so with no response type or PKCE.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_EmptyGrantListRemovesEveryGrant() {
	svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(nil)
	mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
	mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
	var written *providers.OAuthProfile
	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient", mock.Anything, mock.Anything, mock.Anything, false, "cid-123").
		Run(func(args mock.Arguments) { written = args.Get(2).(*providers.OAuthProfile) }).Return(nil).Once()

	_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, ownedAgentUpdate([]providers.GrantType{}, []string{}))

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(written)
	assert.NotNil(suite.T(), written.GrantTypes)
	assert.Empty(suite.T(), written.GrantTypes)
	assert.Empty(suite.T(), written.ResponseTypes)
	assert.False(suite.T(), written.PKCERequired)
}

// Another kind gets the grant policy every agent gets on creation, not the personal rules: client credentials
// is added, and the stored response types and PKCE are kept rather than derived.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_OtherKindGetsTheSharedGrantPolicy() {
	svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(nil)
	ordinary := buildAgentEntityFixture(testAgentName, "", "alice", "cid-123")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(ordinary, nil)
	mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
	mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
	var written *providers.OAuthProfile
	clearMockCalls(mockInbound, "UpdateInboundClient")
	mockInbound.On("UpdateInboundClient", mock.Anything, mock.Anything, mock.Anything, false, "cid-123").
		Run(func(args mock.Arguments) { written = args.Get(2).(*providers.OAuthProfile) }).Return(nil).Once()

	_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID, "",
		ownedAgentUpdate([]providers.GrantType{providers.GrantTypeAuthorizationCode}, []string{}))

	suite.Require().Nil(svcErr)
	suite.Require().NotNil(written)
	assert.Equal(suite.T(), []string{string(providers.GrantTypeClientCredentials),
		string(providers.GrantTypeAuthorizationCode)}, written.GrantTypes)
	assert.Equal(suite.T(), []string{string(providers.ResponseTypeCode)}, written.ResponseTypes,
		"response types are not derived for another kind")
	assert.True(suite.T(), written.PKCERequired, "PKCE is not derived for another kind")
}

// An owner's update is captured for export, as an administrator's is.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_CapturesValues() {
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	capturer := &recordingCapturer{}
	svc.valueCapturer = capturer
	mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
	mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()

	_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, ownedAgentUpdate(
			[]providers.GrantType{providers.GrantTypeAuthorizationCode}, []string{"https://a.example.com/cb"}))

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), testAgentID, capturer.captured(suite).ID)
}

// The stored profile may be shared with a cache, so a refused update leaves it as it was.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_RefusedLeavesTheStoredProfile() {
	svc, _, mockInbound := suite.setupOwnedAgentUpdate(nil)
	stored := &providers.OAuthProfile{
		GrantTypes:    []string{string(providers.GrantTypeAuthorizationCode)},
		ResponseTypes: []string{string(providers.ResponseTypeCode)},
		RedirectURIs:  []string{"https://a.example.com/cb"},
		PKCERequired:  true,
	}
	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(stored, nil)
	clearMockCalls(mockInbound, "Validate")
	mockInbound.On("Validate", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(inboundclient.ErrOAuthAuthCodeRequiresRedirectURIs).Once()

	_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant,
		ownedAgentUpdate([]providers.GrantType{providers.GrantTypeCIBA}, []string{}))

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), []string{"https://a.example.com/cb"}, stored.RedirectURIs)
	assert.Equal(suite.T(), []string{string(providers.GrantTypeAuthorizationCode)}, stored.GrantTypes)
	assert.True(suite.T(), stored.PKCERequired)
}

// Another owner's agent is not found, and a declarative one cannot be changed.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_NotOwnedOrDeclarative() {
	svc, _, _ := suite.setupOwnedAgentUpdate(nil)
	req := ownedAgentUpdate([]providers.GrantType{providers.GrantTypeAuthorizationCode},
		[]string{"https://a.example.com/cb"})
	_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "bob", testAgentID,
		providers.AgentKindPersonalAssistant, req)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)

	svc, mockEntity, _, _, _ := suite.setupService()
	declarative := withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""),
		providers.AgentKindPersonalAssistant)
	declarative.IsReadOnly = true
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(declarative, nil)
	_, svcErr = svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, req)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

// A failed write or read during the owner's update is reported, mapped when the entity layer names the cause.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_WriteFailures() {
	dbErr := errors.New("db down")
	cases := []struct {
		name  string
		setup func(mockEntity *entitymock.EntityServiceInterfaceMock,
			mockInbound *inboundclientmock.InboundClientServiceInterfaceMock)
		wantCode string
	}{
		{"attributes refused by the schema", func(mockEntity *entitymock.EntityServiceInterfaceMock,
			_ *inboundclientmock.InboundClientServiceInterfaceMock) {
			mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).
				Return(entity.ErrSchemaValidationFailed).Once()
		}, ErrorSchemaValidationFailed.Code},
		{"attributes write fails", func(mockEntity *entitymock.EntityServiceInterfaceMock,
			_ *inboundclientmock.InboundClientServiceInterfaceMock) {
			mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(dbErr).Once()
		}, tidcommon.InternalServerError.Code},
		{"client write fails", func(mockEntity *entitymock.EntityServiceInterfaceMock,
			mockInbound *inboundclientmock.InboundClientServiceInterfaceMock) {
			mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
			clearMockCalls(mockInbound, "UpdateInboundClient")
			mockInbound.On("UpdateInboundClient", mock.Anything, mock.Anything, mock.Anything, false, "cid-123").
				Return(dbErr).Once()
		}, tidcommon.InternalServerError.Code},
		{"description write fails", func(mockEntity *entitymock.EntityServiceInterfaceMock,
			_ *inboundclientmock.InboundClientServiceInterfaceMock) {
			mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
			mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).Return(dbErr).Once()
		}, tidcommon.InternalServerError.Code},
		{"re-read fails", func(mockEntity *entitymock.EntityServiceInterfaceMock,
			_ *inboundclientmock.InboundClientServiceInterfaceMock) {
			mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
			mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
			clearMockCalls(mockEntity, "GetEntity")
			mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(withKind(
				buildAgentEntityFixture(testAgentName, "desc", "alice", "cid-123"),
				providers.AgentKindPersonalAssistant), nil).Once()
			mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(nil, dbErr).Once()
		}, tidcommon.InternalServerError.Code},
		{"response build fails", func(mockEntity *entitymock.EntityServiceInterfaceMock,
			mockInbound *inboundclientmock.InboundClientServiceInterfaceMock) {
			mockEntity.On("UpdateAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
			mockEntity.On("UpdateSystemAttributes", mock.Anything, testAgentID, mock.Anything).Return(nil).Once()
			clearMockCalls(mockInbound, "GetInboundClientByEntityID")
			mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
				Return(&inboundmodel.InboundClient{ID: testAgentID}, nil).Once()
			mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).Return(nil, dbErr).Once()
		}, tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(nil)
			tc.setup(mockEntity, mockInbound)

			resp, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
				providers.AgentKindPersonalAssistant, ownedAgentUpdate(
					[]providers.GrantType{providers.GrantTypeAuthorizationCode}, []string{"https://a.example.com/cb"}))

			assert.Nil(suite.T(), resp)
			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tc.wantCode, svcErr.Code)
		})
	}
}

// The owner's update stops before writing when the stored client, its OAuth profile or its key cannot be read.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_LoadFailures() {
	dbErr := errors.New("db down")
	certErr := &inboundclient.CertOperationError{Underlying: &tidcommon.InternalServerError}
	cases := map[string]func(mockInbound *inboundclientmock.InboundClientServiceInterfaceMock){
		"client": func(mockInbound *inboundclientmock.InboundClientServiceInterfaceMock) {
			clearMockCalls(mockInbound, "GetInboundClientByEntityID")
			mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).Return(nil, dbErr).Once()
		},
		"OAuth profile": func(mockInbound *inboundclientmock.InboundClientServiceInterfaceMock) {
			clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
			mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(nil, dbErr).Once()
		},
		"key": func(mockInbound *inboundclientmock.InboundClientServiceInterfaceMock) {
			clearMockCalls(mockInbound, "GetCertificate")
			mockInbound.On("GetCertificate", mock.Anything, cert.CertificateReferenceTypeOAuthApp, "cid-123").
				Return(nil, certErr).Once()
		},
	}
	for name, setup := range cases {
		suite.Run(name, func() {
			svc, mockEntity, mockInbound := suite.setupOwnedAgentUpdate(nil)
			setup(mockInbound)

			_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
				providers.AgentKindPersonalAssistant, ownedAgentUpdate(
					[]providers.GrantType{providers.GrantTypeAuthorizationCode}, []string{"https://a.example.com/cb"}))

			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "UpdateAttributes", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_SetsTheCredentials() {
	withSelfServiceMaxAge(suite.T())
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	mockEntity.On("ValidateCredentials", mock.Anything, testAgentID, json.RawMessage(ownedPasswordBody)).
		Return(nil).Once()
	mockEntity.On("UpdateCredentials", mock.Anything, testAgentID, json.RawMessage(ownedPasswordBody)).
		Return(nil).Once()

	svcErr := svc.UpdateOwnedAgentCredentials(recentOwnerContext(0), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

	suite.Nil(svcErr)
}

// A credential the agent type refuses is reported before the sign-in age, so an old sign-in is not asked to sign
// in again for a request that would fail anyway.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_RefusedCredentialBeforeTheSignInAge() {
	withSelfServiceMaxAge(suite.T())
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	body := json.RawMessage(`{"nickname":"x"}`)
	mockEntity.On("ValidateCredentials", mock.Anything, testAgentID, body).Return(entity.ErrInvalidCredential).Once()

	svcErr := svc.UpdateOwnedAgentCredentials(recentOwnerContext(time.Hour), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, body)

	suite.Require().NotNil(svcErr)
	suite.NotEqual(apierror.ErrRecentAuthenticationRequired.Code, svcErr.Code)
	suite.Equal(tidcommon.ClientErrorType, svcErr.Type)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// A validation error the agent service cannot map is a server error, and nothing is written.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_UnmappedValidationErrorIsAServerError() {
	withSelfServiceMaxAge(suite.T())
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	mockEntity.On("ValidateCredentials", mock.Anything, testAgentID, json.RawMessage(ownedPasswordBody)).
		Return(errors.New("db down")).Once()

	svcErr := svc.UpdateOwnedAgentCredentials(recentOwnerContext(0), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.InternalServerError.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// The owner sets the credentials without their current values, so an old sign-in is refused after the
// ownership checks, and nothing is written.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_OldSignInIsRefused() {
	withSelfServiceMaxAge(suite.T())
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	mockEntity.On("ValidateCredentials", mock.Anything, testAgentID, json.RawMessage(ownedPasswordBody)).
		Return(nil).Once()

	svcErr := svc.UpdateOwnedAgentCredentials(recentOwnerContext(time.Hour), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

	suite.Require().NotNil(svcErr)
	suite.Equal(apierror.ErrRecentAuthenticationRequired.Code, svcErr.Code)
	suite.Equal("300", svcErr.ErrorDescription.Params[apierror.ErrorParamMaxAge])
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// The entity service revokes what the agent was issued when a credential is replaced. When that revocation fails
// after the write, the credentials are stored, so the owner still gets the failure.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_ReportsAFailedRevocationAfterTheWrite() {
	withSelfServiceMaxAge(suite.T())
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	mockEntity.On("ValidateCredentials", mock.Anything, testAgentID, json.RawMessage(ownedPasswordBody)).
		Return(nil).Once()
	mockEntity.On("UpdateCredentials", mock.Anything, testAgentID, json.RawMessage(ownedPasswordBody)).
		Return(fmt.Errorf("%w: SSE-5000", entity.ErrRevocationIncomplete)).Once()

	svcErr := svc.UpdateOwnedAgentCredentials(recentOwnerContext(0), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

	suite.Equal(&tidcommon.InternalServerError, svcErr)
}

// Another owner's agent, or one of another kind, is not found and nothing is written.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_RefusesWhatTheCallerDoesNotOwn() {
	regular := buildAgentEntityFixture(testAgentName, "desc", "alice", "cid-123")
	cases := []struct {
		name    string
		ownerID string
		stored  *providers.Entity
	}{
		{name: "another owner", ownerID: "bob"},
		{name: "not a personal agent", ownerID: "alice", stored: regular},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
			if tc.stored != nil {
				clearMockCalls(mockEntity, "GetEntity")
				mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(tc.stored, nil)
			}

			svcErr := svc.UpdateOwnedAgentCredentials(ownerContext(testOUID), tc.ownerID, testAgentID,
				providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

			suite.Require().NotNil(svcErr)
			suite.Equal(ErrorAgentNotFound.Code, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_RefusesARequestWithoutCredentials() {
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)

	for _, body := range []string{``, `{}`, `{"password":7}`, `[]`} {
		svcErr := svc.UpdateOwnedAgentCredentials(ownerContext(testOUID), "alice", testAgentID,
			providers.AgentKindPersonalAssistant, json.RawMessage(body))
		suite.Require().NotNil(svcErr, body)
		suite.Equal(ErrorInvalidRequestFormat.Code, svcErr.Code, body)
	}
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_RefusesADeclaredAgent() {
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	declared := withKind(buildAgentEntityFixture(testAgentName, "desc", "alice", "cid-123"),
		providers.AgentKindPersonalAssistant)
	declared.IsReadOnly = true
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(declared, nil)

	svcErr := svc.UpdateOwnedAgentCredentials(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// The owner must hold every permission the agent holds.
func (suite *AgentServiceTestSuite) TestUpdateOwnedAgentCredentials_GrantNotPermitted() {
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	authzMock.On("CanControlEntity", mock.Anything, testAgentID).Return(&sysauthz.ErrorGrantNotPermitted)
	svc.authzService = authzMock

	svcErr := svc.UpdateOwnedAgentCredentials(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, json.RawMessage(ownedPasswordBody))

	suite.Require().NotNil(svcErr)
	suite.Equal(sysauthz.ErrorGrantNotPermitted.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

func (suite *AgentServiceTestSuite) TestUpdateOwnedAgent_RefusesACredentialAttribute() {
	svc, mockEntity, _ := suite.setupOwnedAgentUpdate(nil)
	svc.entityTypeService = suite.credentialTypeMock()
	req := ownedAgentUpdate([]providers.GrantType{providers.GrantTypeAuthorizationCode},
		[]string{"https://a.example.com/cb"})
	req.Attributes = json.RawMessage(`{"name":"renamed","password":"s3cret"}`)

	resp, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant, req)

	suite.Nil(resp)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCredentialUpdateNotAllowed.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateAttributes", mock.Anything, mock.Anything, mock.Anything)
}

// A failed read of the agent is a server error, not a missing agent.
func (suite *AgentServiceTestSuite) TestDeleteOwnedAgent_ReadFails() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(nil, errors.New("db down")).Once()

	svcErr := svc.DeleteOwnedAgent(ownerContext(testOUID), "alice", testAgentID, providers.AgentKindPersonalAssistant)

	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// The owner deletes their agent through the same steps as an administrator.
func (suite *AgentServiceTestSuite) TestDeleteOwnedAgent() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	owned := withKind(buildAgentEntityFixture(testAgentName, "", "alice", "cid-123"),
		providers.AgentKindPersonalAssistant)
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(owned, nil)
	clearMockCalls(mockInbound, "DeleteInboundClient")
	mockInbound.On("DeleteInboundClient", mock.Anything, testAgentID).Return(nil).Once()
	clearMockCalls(mockEntity, "DeleteEntity")
	mockEntity.On("DeleteEntity", mock.Anything, testAgentID).Return(nil).Once()

	suite.Require().Nil(svc.DeleteOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
		providers.AgentKindPersonalAssistant))

	svcErr := svc.DeleteOwnedAgent(ownerContext(testOUID), "bob", testAgentID, providers.AgentKindPersonalAssistant)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
	owned.IsReadOnly = true
	svcErr = svc.DeleteOwnedAgent(ownerContext(testOUID), "alice", testAgentID, providers.AgentKindPersonalAssistant)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
}

// A token that names no organization unit reaches none of the owner's agents.
func (suite *AgentServiceTestSuite) TestOwnedAgentMethods_NoOrganizationUnit() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(withKind(
		buildAgentEntityFixture(testAgentName, "", "alice", ""), providers.AgentKindPersonalAssistant), nil)
	ctx := ownerContext("")

	_, svcErr := svc.GetOwnedAgent(ctx, "alice", testAgentID, false)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
	_, svcErr = svc.UpdateOwnedAgent(ctx, "alice", testAgentID, providers.AgentKindPersonalAssistant,
		ownedAgentUpdate([]providers.GrantType{providers.GrantTypeAuthorizationCode},
			[]string{"https://a.example.com/cb"}))
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
	svcErr = svc.DeleteOwnedAgent(ctx, "alice", testAgentID, providers.AgentKindPersonalAssistant)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), ErrorAgentNotFound.Code, svcErr.Code)
}

// The owner methods check the action as the agent's owner, passing its stored owner, and a refusal stops them.
func (suite *AgentServiceTestSuite) TestOwnedAgentMethodsCheckAccessAsTheOwner() {
	req := ownedAgentUpdate([]providers.GrantType{providers.GrantTypeAuthorizationCode},
		[]string{"https://a.example.com/cb"})
	cases := []struct {
		name   string
		action security.Action
		call   func(svc *agentService) *tidcommon.ServiceError
	}{
		{"read", security.ActionReadAgent, func(svc *agentService) *tidcommon.ServiceError {
			_, svcErr := svc.GetOwnedAgent(ownerContext(testOUID), "alice", testAgentID, false)
			return svcErr
		}},
		{"update", security.ActionUpdateAgent, func(svc *agentService) *tidcommon.ServiceError {
			_, svcErr := svc.UpdateOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
				providers.AgentKindPersonalAssistant, req)
			return svcErr
		}},
		{"delete", security.ActionDeleteAgent, func(svc *agentService) *tidcommon.ServiceError {
			return svc.DeleteOwnedAgent(ownerContext(testOUID), "alice", testAgentID,
				providers.AgentKindPersonalAssistant)
		}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
			authzMock.On("IsActionAllowed", mock.Anything, tc.action,
				&sysauthz.ActionContext{ResourceType: security.ResourceTypeAgent, OUID: testOUID,
					ResourceID: testAgentID, ResourceOwnerID: "alice"}).Return(false, nil).Once()
			svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
			clearMockCalls(mockEntity, "GetEntity")
			mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(
				withKind(buildAgentEntityFixture(testAgentName, "", "alice", "cid-123"),
					providers.AgentKindPersonalAssistant), nil)

			svcErr := tc.call(svc)

			suite.Require().NotNil(svcErr)
			assert.Equal(suite.T(), tidcommon.ErrorUnauthorized.Code, svcErr.Code)
		})
	}
}

// A failed authorization check is a refusal, not a pass.
func (suite *AgentServiceTestSuite) TestGetAgent_AuthzCheckError() {
	authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
	authzMock.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).
		Return(false, &tidcommon.InternalServerError).Once()
	svc, mockEntity := suite.setupServiceWithAuthz(authzMock)

	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)

	assert.Nil(suite.T(), resp)
	suite.Require().NotNil(svcErr)
	assert.Equal(suite.T(), tidcommon.InternalServerError.Code, svcErr.Code)
}

// withDisplayPaths gives the service an entity type service reporting the given display attribute for
// the test agent type; an empty path models a schema that has no display attribute.
func (suite *AgentServiceTestSuite) withDisplayPaths(svc *agentService, path string) {
	mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything, mock.Anything).
		Maybe().Return([]entitytype.AttributeInfo{}, (*tidcommon.ServiceError)(nil))
	mockType.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryAgent,
		mock.Anything).Return(map[string]string{testAgentType: path}, (*tidcommon.ServiceError)(nil)).Maybe()
	mockType.On("GetEntityTypeByHandle", mock.Anything, entitytype.TypeCategoryAgent, mock.Anything).
		Maybe().Return(&entitytype.EntityType{Handle: testAgentType, OUID: testOUID}, (*tidcommon.ServiceError)(nil))
	svc.entityTypeService = mockType
}

func (suite *AgentServiceTestSuite) TestGetAgent_IncludeDisplay_ResolvesDisplayAttribute() {
	svc, mockEntity, _, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), testAgentName, resp.Display)
}

func (suite *AgentServiceTestSuite) TestGetAgent_IncludeDisplay_FallsBackToIDWithoutDisplayAttribute() {
	svc, mockEntity, _, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, true)

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), testAgentID, resp.Display)
}

func (suite *AgentServiceTestSuite) TestGetAgent_WithoutIncludeDisplay_LeavesDisplayEmpty() {
	svc, mockEntity, _, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)

	suite.Require().Nil(svcErr)
	assert.Empty(suite.T(), resp.Display)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_IncludeDisplay_ResolvesDisplayAttribute() {
	svc, mockEntity, _, _, _ := suite.setupService()
	suite.withDisplayPaths(svc, "name")
	named := *buildAgentEntityFixture(testAgentName, "", "", "")
	unnamed := *buildAgentEntityFixture("", "", "", "")
	unnamed.ID = "agent-without-name"
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, mock.Anything, mock.Anything,
		mock.Anything).Return([]providers.Entity{named, unnamed}, nil)
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(2, nil)

	resp, svcErr := svc.GetAgentList(context.Background(), 10, 0, nil, true)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Agents, 2)
	assert.Equal(suite.T(), testAgentName, resp.Agents[0].Display)
	assert.Equal(suite.T(), "agent-without-name", resp.Agents[1].Display, "falls back to the ID")
}

func (suite *AgentServiceTestSuite) TestGetAgent_ReportsTheGovernedStatus() {
	svc, mockEntity, _, _, _ := suite.setupService()
	agentEntity := buildAgentEntityFixture(testAgentName, "", "", "")
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntity, nil)

	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadEntityAccess(mock.Anything, *agentEntity).
		Return(identitygovernance.AccessRead{
			Status:      providers.AccessStatusReport{Value: providers.AccessStatusLocked},
			LastLoginAt: "2026-09-09T18:22:04Z",
		}).Once()
	svc.governance = governance

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	suite.Require().Nil(svcErr)
	suite.Require().NotNil(resp.Status)
	suite.Equal(providers.AccessStatusLocked, resp.Status.Value)
	suite.Equal("2026-09-09T18:22:04Z", resp.LastLoginAt)
}

func (suite *AgentServiceTestSuite) TestGetAgentList_ReportsTheGovernedStatus() {
	svc, mockEntity, _, _, _ := suite.setupService()
	first := buildAgentEntityFixture(testAgentName, "", "", "")
	second := buildAgentEntityFixture("second-agent", "", "", "")
	second.ID = "agent-2"
	listed := []providers.Entity{*first, *second}
	clearMockCalls(mockEntity, "GetEntityList")
	mockEntity.On("GetEntityList", mock.Anything, providers.EntityCategoryAgent, 30, 0, mock.Anything).
		Return(listed, nil)
	clearMockCalls(mockEntity, "GetEntityListCount")
	mockEntity.On("GetEntityListCount", mock.Anything, providers.EntityCategoryAgent, mock.Anything).
		Return(2, nil)
	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadAccess(mock.Anything, listed).Return([]identitygovernance.AccessRead{
		{
			Status:      providers.AccessStatusReport{Value: providers.AccessStatusLocked},
			LastLoginAt: "2026-09-09T18:22:04Z",
		},
		{Status: providers.AccessStatusReport{Value: providers.AccessStatusSuspended}},
	}).Once()
	svc.governance = governance

	resp, svcErr := svc.GetAgentList(context.Background(), 0, 0, nil, false)

	suite.Require().Nil(svcErr)
	suite.Require().Len(resp.Agents, 2)
	suite.Equal(testAgentID, resp.Agents[0].ID)
	suite.Equal(providers.AccessStatusLocked, resp.Agents[0].Status.Value)
	suite.Equal("2026-09-09T18:22:04Z", resp.Agents[0].LastLoginAt)
	suite.Equal("agent-2", resp.Agents[1].ID)
	suite.Equal(providers.AccessStatusSuspended, resp.Agents[1].Status.Value)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_ReportsTheGovernedStatus() {
	cases := []struct {
		name string
		read identitygovernance.AccessRead
	}{
		{name: "a held agent", read: identitygovernance.AccessRead{
			Status: providers.AccessStatusReport{Value: providers.AccessStatusLocked,
				Details: &providers.AccessStatusDetails{Reason: providers.AccessHoldReasonFailedAttempts,
					LockedMethods: []providers.AccessLockedMethod{
						{Method: "credential", ExpiresAt: "2026-10-21T09:00:00Z"}}}},
			LastLoginAt: "2026-10-20T08:00:00Z",
		}},
		{name: "an active agent", read: identitygovernance.AccessRead{
			Status: providers.AccessStatusReport{Value: providers.AccessStatusActive}}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
				Return(buildAgentEntityFixture("old-name", "", "", ""), nil)
			updated := buildAgentEntityFixture(testAgentName, "", "", "")
			clearMockCalls(mockEntity, "UpdateEntity")
			mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.Anything).Return(updated, nil)
			governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
			governance.EXPECT().ReadEntityAccess(mock.Anything, *updated).
				Return(tc.read).Once()
			svc.governance = governance

			resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
				Type: testAgentType, Attributes: json.RawMessage(`{"name":"test-agent"}`),
			})

			suite.Require().Nil(svcErr)
			suite.Require().NotNil(resp.Status)
			suite.Equal(tc.read.Status, *resp.Status)
			suite.Equal(tc.read.LastLoginAt, resp.LastLoginAt)
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_ReportsNoStatus() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)
	svc.governance = identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{Type: testAgentType, OUID: testOUID})

	suite.Require().Nil(svcErr)
	suite.Nil(resp.Status)
	suite.Empty(resp.LastLoginAt)
}

const (
	testFutureValidUntil = "2099-01-01T00:00:00Z"
	testPastValidUntil   = "2020-01-01T00:00:00Z"
)

// withLifespanEvents attaches an enabled observability mock to svc and returns the event types it
// receives, in order.
func (suite *AgentServiceTestSuite) withLifespanEvents(svc *agentService) *[]string {
	obs := observabilitymock.NewObservabilityServiceInterfaceMock(suite.T())
	obs.On("IsEnabled").Return(true).Maybe()
	published := []string{}
	obs.On("PublishEvent", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		published = append(published, args.Get(1).(*providers.Event).Type)
	}).Maybe()
	svc.observabilitySvc = obs
	return &published
}

// agentEntityWithValidUntil returns the agent fixture with the given stored lifespan end.
func agentEntityWithValidUntil(validUntil string) *providers.Entity {
	e := buildAgentEntityFixture("old-name", "", "", "")
	e.SystemAttributes, _ = json.Marshal(map[string]interface{}{
		authnprovidercm.SystemAttrValidUntil: validUntil,
	})
	return e
}

// stubAgentEntity serves e as the stored agent. Any other entity, such as the caller whose category a
// lifespan event reports, is not found.
func stubAgentEntity(mockEntity *entitymock.EntityServiceInterfaceMock, e *providers.Entity) {
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(e, nil)
	mockEntity.On("GetEntityProfile", mock.Anything, mock.Anything).
		Maybe().Return((*providers.Entity)(nil), entity.ErrEntityNotFound)
}

// expectReread answers the read writeAgentUpdate makes after the lifespan setter with the agent as
// written, carrying the new lifespan end.
func expectReread(mockEntity *entitymock.EntityServiceInterfaceMock, validUntil string) {
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntityWithValidUntil(validUntil), nil).Once()
}

// callerContext returns a context whose token names an administrator.
// selfIssuedCallerContext returns a context whose caller holds a token this deployment issued.
func (suite *AgentServiceTestSuite) selfIssuedCallerContext(subject string) context.Context {
	const issuer = "https://localhost:8090"
	config.ResetServerRuntime()
	suite.Require().NoError(config.InitializeServerRuntime(suite.T().TempDir(), &config.Config{
		JWT: engineconfig.JWTConfig{Issuer: issuer},
	}))
	suite.T().Cleanup(config.ResetServerRuntime)
	header, _ := json.Marshal(map[string]interface{}{"alg": "RS256", "typ": jwt.TokenTypeAccessToken})
	payload, _ := json.Marshal(map[string]interface{}{"sub": subject, "iss": issuer})
	token := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + ".signature"
	jwtService := jwtmock.NewJWTServiceInterfaceMock(suite.T())
	jwtService.On("VerifyJWT", mock.Anything, token, "", "").Return(nil).Once()
	securityCtx, err := security.AuthenticateBearerToken(context.Background(), jwtService, token, "")
	suite.Require().NoError(err)
	return security.WithSecurityContext(context.Background(), securityCtx)
}

func callerContext() context.Context {
	return security.WithSecurityContextTest(context.Background(),
		security.NewSecurityContextForTest("admin-1", "", "", nil, nil))
}

func (suite *AgentServiceTestSuite) TestResolveRequestedValidUntil() {
	now := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	str := func(s string) *string { return &s }
	cases := []struct {
		name    string
		value   *string
		want    string
		wantErr string
	}{
		{name: "absent is unbounded", value: nil, want: authnprovidercm.UnboundedValidUntil},
		{name: "future instant", value: str("2027-03-31T00:00:00Z"), want: "2027-03-31T00:00:00Z"},
		{name: "offset normalized to UTC", value: str("2027-03-31T05:30:00+05:30"), want: "2027-03-31T00:00:00Z"},
		{name: "sub-second truncated", value: str("2027-03-31T00:00:00.9Z"), want: "2027-03-31T00:00:00Z"},
		{name: "sentinel is unbounded", value: str(authnprovidercm.UnboundedValidUntil),
			want: authnprovidercm.UnboundedValidUntil},
		{name: "past the sentinel in UTC is unbounded", value: str("9999-12-31T23:00:00-05:00"),
			want: authnprovidercm.UnboundedValidUntil},
		{name: "date only", value: str("2027-03-31"), wantErr: ErrorInvalidLifespan.Code},
		{name: "malformed", value: str("tomorrow"), wantErr: ErrorInvalidLifespan.Code},
		{name: "now", value: str("2026-10-14T00:00:00Z"), wantErr: ErrorLifespanNotInFuture.Code},
		{name: "past", value: str(testPastValidUntil), wantErr: ErrorLifespanNotInFuture.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			got, svcErr := resolveRequestedValidUntil(tc.value, now, false)
			if tc.wantErr != "" {
				suite.Require().NotNil(svcErr)
				suite.Equal(tc.wantErr, svcErr.Code)
				return
			}
			suite.Require().Nil(svcErr)
			suite.Equal(tc.want, got.String())
		})
	}
}

func (suite *AgentServiceTestSuite) TestParseUpdateValidUntil() {
	cases := []struct {
		name          string
		raw           json.RawMessage
		want          string
		wantRequested bool
		wantErr       bool
	}{
		{name: "absent", raw: nil},
		{name: "null", raw: json.RawMessage(`null`), want: authnprovidercm.UnboundedValidUntil, wantRequested: true},
		{name: "timestamp", raw: json.RawMessage(`"2027-03-31T00:00:00Z"`), want: "2027-03-31T00:00:00Z",
			wantRequested: true},
		{name: "past is parsed, not refused", raw: json.RawMessage(`"` + testPastValidUntil + `"`),
			want: testPastValidUntil, wantRequested: true},
		{name: "number", raw: json.RawMessage(`12`), wantRequested: true, wantErr: true},
		{name: "malformed", raw: json.RawMessage(`"not-a-date"`), wantRequested: true, wantErr: true},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			got, requested, svcErr := parseUpdateValidUntil(tc.raw)
			suite.Equal(tc.wantRequested, requested)
			if tc.wantErr {
				suite.Require().NotNil(svcErr)
				suite.Equal(ErrorInvalidLifespan.Code, svcErr.Code)
				return
			}
			suite.Require().Nil(svcErr)
			if tc.wantRequested {
				suite.Equal(tc.want, got.String())
			}
		})
	}
}

func (suite *AgentServiceTestSuite) TestResolveDeclarativeValidUntil() {
	got, err := resolveDeclarativeValidUntil("")
	suite.NoError(err)
	suite.Empty(got)

	got, err = resolveDeclarativeValidUntil(testPastValidUntil)
	suite.NoError(err)
	suite.Equal(testPastValidUntil, got)

	_, err = resolveDeclarativeValidUntil("2027-03-31")
	suite.ErrorIs(err, errInvalidDeclarativeLifespan)

	_, err = resolveDeclarativeValidUntil("0000-01-01T00:00:00+01:00")
	suite.ErrorIs(err, errInvalidDeclarativeLifespan, "an instant before year 0 in UTC cannot be stored")
}

func (suite *AgentServiceTestSuite) TestLifespanView() {
	now := time.Date(2026, 10, 14, 0, 0, 0, 0, time.UTC)
	end := func(stored string) *lifespanEnd {
		e, svcErr := parseLifespanEnd(stored)
		suite.Require().Nil(svcErr)
		return &e
	}

	validUntil, lifespan := lifespanView(&lifespanEnd{}, now)
	suite.Empty(validUntil)
	suite.Equal(model.LifespanPhaseUnbounded, lifespan.Phase)

	validUntil, lifespan = lifespanView(end(testFutureValidUntil), now)
	suite.Equal(testFutureValidUntil, validUntil)
	suite.Equal(model.LifespanPhaseActive, lifespan.Phase)

	validUntil, lifespan = lifespanView(end("2026-10-14T00:00:00Z"), now)
	suite.Equal("2026-10-14T00:00:00Z", validUntil)
	suite.Equal(model.LifespanPhaseExpired, lifespan.Phase, "the agent is expired from its validUntil instant")

	validUntil, lifespan = lifespanView(nil, now)
	suite.Empty(validUntil)
	suite.Nil(lifespan, "an unreadable stored value reports no lifespan")
}

func (suite *AgentServiceTestSuite) TestLifespanEnd_EndsAfter() {
	earlier, _ := parseLifespanEnd("2098-01-01T00:00:00Z")
	later, _ := parseLifespanEnd(testFutureValidUntil)
	unbounded := lifespanEnd{}

	suite.True(later.endsAfter(earlier))
	suite.False(earlier.endsAfter(later))
	suite.False(later.endsAfter(later))
	suite.True(unbounded.endsAfter(later), "a lifespan that never ends ends after any other")
	suite.False(later.endsAfter(unbounded))
	suite.False(unbounded.endsAfter(unbounded))
}

func (suite *AgentServiceTestSuite) TestStoredLifespanEnd() {
	suite.Equal(authnprovidercm.UnboundedValidUntil, storedLifespanEnd(nil).String())
	suite.Equal(authnprovidercm.UnboundedValidUntil, storedLifespanEnd(json.RawMessage(`{"owner":"o"}`)).String(),
		"an agent registered before lifespans existed is unbounded")
	suite.Equal(testPastValidUntil,
		storedLifespanEnd(agentEntityWithValidUntil(testPastValidUntil).SystemAttributes).String())
	suite.Nil(storedLifespanEnd(agentEntityWithValidUntil("corrupt").SystemAttributes))
}

func (suite *AgentServiceTestSuite) TestCreateAgent_StoresLifespanAndPublishesSet() {
	svc, mockEntity, _, _, _ := suite.setupService()
	published := suite.withLifespanEvents(svc)

	var stored json.RawMessage
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			stored = args.Get(1).(*providers.Entity).SystemAttributes
		}).Return(&providers.Entity{ID: testAgentID}, nil)

	validUntil := testFutureValidUntil
	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		OUID: testOUID, Type: testAgentType, ValidUntil: &validUntil,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(testFutureValidUntil, resp.ValidUntil)
	suite.Equal(model.LifespanPhaseActive, resp.Lifespan.Phase)
	suite.Equal(testFutureValidUntil, storedLifespanEnd(stored).String())
	suite.Equal([]string{string(event.EventTypeAgentLifespanSet)}, *published)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_WithoutLifespanStoresSentinel() {
	svc, mockEntity, _, _, _ := suite.setupService()

	var stored json.RawMessage
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			stored = args.Get(1).(*providers.Entity).SystemAttributes
		}).Return(&providers.Entity{ID: testAgentID}, nil)

	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{OUID: testOUID, Type: testAgentType})
	suite.Require().Nil(svcErr)
	suite.Empty(resp.ValidUntil)
	suite.Equal(model.LifespanPhaseUnbounded, resp.Lifespan.Phase)
	var attrs map[string]interface{}
	suite.Require().NoError(json.Unmarshal(stored, &attrs))
	suite.Equal(authnprovidercm.UnboundedValidUntil, attrs[authnprovidercm.SystemAttrValidUntil])
}

// An import restores an exported expired agent as it was, rather than refusing its past validUntil.
func (suite *AgentServiceTestSuite) TestCreateAgent_RestoreAcceptsPastLifespan() {
	svc, mockEntity, _, _, _ := suite.setupService()
	var stored json.RawMessage
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			stored = args.Get(1).(*providers.Entity).SystemAttributes
		}).Return(&providers.Entity{ID: testAgentID}, nil)

	validUntil := testPastValidUntil
	resp, svcErr := svc.CreateAgent(WithLifespanRestore(context.Background()), &providers.Agent{
		OUID: testOUID, Type: testAgentType, ValidUntil: &validUntil,
	})
	suite.Require().Nil(svcErr)
	suite.Equal(model.LifespanPhaseExpired, resp.Lifespan.Phase)
	suite.Equal(testPastValidUntil, storedLifespanEnd(stored).String())
}

// An import upserting an exported expired agent restores its past validUntil.
func (suite *AgentServiceTestSuite) TestUpdateAgent_RestoreAcceptsPastLifespan() {
	svc, mockEntity, _ := suite.setupLifespanUpdate(testFutureValidUntil)
	mockEntity.On("SetValidUntil", mock.Anything, testAgentID, testPastValidUntil).Return(nil).Once()
	expectReread(mockEntity, testPastValidUntil)

	resp, svcErr := svc.UpdateAgent(WithLifespanRestore(callerContext()), testAgentID,
		&model.UpdateAgentRequest{Type: testAgentType, ValidUntil: json.RawMessage(`"` + testPastValidUntil + `"`)})
	suite.Require().Nil(svcErr)
	suite.Equal(model.LifespanPhaseExpired, resp.Lifespan.Phase)
}

// An import that restores an expired agent with a later but still past lifespan end extends it without
// reactivating it.
func (suite *AgentServiceTestSuite) TestUpdateAgent_RestoreToALaterPastEndDoesNotReactivate() {
	const laterPast = "2021-01-01T00:00:00Z"
	svc, mockEntity, published := suite.setupLifespanUpdate(testPastValidUntil)
	mockEntity.On("SetValidUntil", mock.Anything, testAgentID, laterPast).Return(nil).Once()
	expectReread(mockEntity, laterPast)

	resp, svcErr := svc.UpdateAgent(WithLifespanRestore(callerContext()), testAgentID,
		&model.UpdateAgentRequest{Type: testAgentType, ValidUntil: json.RawMessage(`"` + laterPast + `"`)})
	suite.Require().Nil(svcErr)
	suite.Equal(model.LifespanPhaseExpired, resp.Lifespan.Phase)
	suite.Equal([]string{string(event.EventTypeAgentLifespanExtended)}, *published)
}

func (suite *AgentServiceTestSuite) TestValidateLifespanFormat() {
	suite.Nil(ValidateLifespanFormat(testPastValidUntil), "a past value is well formed")
	suite.Nil(ValidateLifespanFormat(authnprovidercm.UnboundedValidUntil))
	suite.Require().NotNil(ValidateLifespanFormat("2027-03-31"))
	suite.Equal(ErrorInvalidLifespan.Code, ValidateLifespanFormat("2027-03-31").Code)
}

func (suite *AgentServiceTestSuite) TestCreateAgent_PastLifespanRefused() {
	svc, mockEntity, _, _, _ := suite.setupService()

	validUntil := testPastValidUntil
	resp, svcErr := svc.CreateAgent(context.Background(), &providers.Agent{
		OUID: testOUID, Type: testAgentType, ValidUntil: &validUntil,
	})
	suite.Nil(resp)
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorLifespanNotInFuture.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "CreateEntity", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// setupLifespanUpdate returns a service whose stored agent has the given lifespan end.
func (suite *AgentServiceTestSuite) setupLifespanUpdate(stored string) (
	*agentService, *entitymock.EntityServiceInterfaceMock, *[]string) {
	svc, mockEntity, _, _, _ := suite.setupService()
	stubAgentEntity(mockEntity, agentEntityWithValidUntil(stored))
	return svc, mockEntity, suite.withLifespanEvents(svc)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanAbsentLeavesItUnchanged() {
	svc, mockEntity, published := suite.setupLifespanUpdate(testFutureValidUntil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{Type: testAgentType})
	suite.Require().Nil(svcErr)
	suite.Equal(testFutureValidUntil, resp.ValidUntil)
	mockEntity.AssertNotCalled(suite.T(), "SetValidUntil", mock.Anything, mock.Anything, mock.Anything)
	suite.Empty(*published)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanEqualIsNoChange() {
	// Resending an expired agent's lifespan unchanged is not refused as a past value.
	svc, mockEntity, published := suite.setupLifespanUpdate(testPastValidUntil)

	resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, ValidUntil: json.RawMessage(`"` + testPastValidUntil + `"`),
	})
	suite.Require().Nil(svcErr)
	suite.Equal(model.LifespanPhaseExpired, resp.Lifespan.Phase)
	mockEntity.AssertNotCalled(suite.T(), "SetValidUntil", mock.Anything, mock.Anything, mock.Anything)
	suite.Empty(*published)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanChanges() {
	cases := []struct {
		name       string
		stored     string
		requested  string
		wantStored string
		wantEvents []string
	}{
		{name: "extension", stored: "2098-01-01T00:00:00Z", requested: `"2099-01-01T00:00:00Z"`,
			wantStored: "2099-01-01T00:00:00Z",
			wantEvents: []string{string(event.EventTypeAgentLifespanExtended)}},
		{name: "reduction", stored: "2099-01-01T00:00:00Z", requested: `"2098-01-01T00:00:00Z"`,
			wantStored: "2098-01-01T00:00:00Z",
			wantEvents: []string{string(event.EventTypeAgentLifespanReduced)}},
		{name: "bounded to unbounded", stored: testFutureValidUntil, requested: `null`,
			wantStored: authnprovidercm.UnboundedValidUntil,
			wantEvents: []string{string(event.EventTypeAgentLifespanExtended)}},
		{name: "unbounded to bounded", stored: authnprovidercm.UnboundedValidUntil,
			requested: `"` + testFutureValidUntil + `"`, wantStored: testFutureValidUntil,
			wantEvents: []string{string(event.EventTypeAgentLifespanReduced)}},
		{name: "reactivation", stored: testPastValidUntil, requested: `"` + testFutureValidUntil + `"`,
			wantStored: testFutureValidUntil,
			wantEvents: []string{
				string(event.EventTypeAgentLifespanExtended), string(event.EventTypeAgentReactivated),
			}},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			stubAgentEntity(mockEntity, agentEntityWithValidUntil(tc.stored))
			mockEntity.On("SetValidUntil", mock.Anything, testAgentID, tc.wantStored).Return(nil).Once()
			expectReread(mockEntity, tc.wantStored)
			published := suite.withLifespanEvents(svc)

			resp, svcErr := svc.UpdateAgent(callerContext(), testAgentID, &model.UpdateAgentRequest{
				Type: testAgentType, ValidUntil: json.RawMessage(tc.requested),
			})
			suite.Require().Nil(svcErr)
			suite.NotNil(resp.Lifespan)
			suite.Equal(tc.wantEvents, *published)
		})
	}
}

// A stored value that cannot be read is replaced by any requested value, null included, and the change
// is published as the lifespan being set, since it is neither an extension nor a reduction.
// Reactivating an expired agent reports the status of the agent as written, not the expired one the
// generic update returned before the new lifespan end was set.
func (suite *AgentServiceTestSuite) TestUpdateAgent_ReactivationReportsTheNewStatus() {
	svc, mockEntity, _ := suite.setupLifespanUpdate(testPastValidUntil)
	mockEntity.On("SetValidUntil", mock.Anything, testAgentID, testFutureValidUntil).Return(nil).Once()
	expectReread(mockEntity, testFutureValidUntil)
	governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
	governance.EXPECT().ReadEntityAccess(mock.Anything, mock.MatchedBy(func(e providers.Entity) bool {
		return strings.Contains(string(e.SystemAttributes), testFutureValidUntil)
	})).Return(identitygovernance.AccessRead{
		Status: providers.AccessStatusReport{Value: providers.AccessStatusActive},
	}).Once()
	svc.governance = governance

	resp, svcErr := svc.UpdateAgent(callerContext(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, ValidUntil: json.RawMessage(`"` + testFutureValidUntil + `"`),
	})
	suite.Require().Nil(svcErr)
	suite.Equal(providers.AccessStatusActive, resp.Status.Value)
	suite.Equal(model.LifespanPhaseActive, resp.Lifespan.Phase)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_UnreadableStoredLifespanIsReplaced() {
	svc, mockEntity, published := suite.setupLifespanUpdate("corrupt")
	mockEntity.On("SetValidUntil", mock.Anything, testAgentID, authnprovidercm.UnboundedValidUntil).
		Return(nil).Once()
	expectReread(mockEntity, authnprovidercm.UnboundedValidUntil)

	resp, svcErr := svc.UpdateAgent(callerContext(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, ValidUntil: json.RawMessage(`null`),
	})
	suite.Require().Nil(svcErr)
	suite.Equal(model.LifespanPhaseUnbounded, resp.Lifespan.Phase)
	suite.Equal([]string{string(event.EventTypeAgentLifespanSet)}, *published)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanRefused() {
	cases := []struct {
		name      string
		ctx       context.Context
		requested string
		wantErr   string
	}{
		{name: "past value", ctx: callerContext(),
			requested: `"` + testPastValidUntil + `"`, wantErr: ErrorLifespanNotInFuture.Code},
		{name: "malformed value", ctx: callerContext(),
			requested: `"2099-01-01"`, wantErr: ErrorInvalidLifespan.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, mockInbound, _, _ := suite.setupService()
			stubAgentEntity(mockEntity, agentEntityWithValidUntil("2098-01-01T00:00:00Z"))
			published := suite.withLifespanEvents(svc)

			resp, svcErr := svc.UpdateAgent(tc.ctx, testAgentID, &model.UpdateAgentRequest{
				Type: testAgentType, ValidUntil: json.RawMessage(tc.requested),
			})
			suite.Nil(resp)
			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantErr, svcErr.Code)
			suite.Equal([]string{string(event.EventTypeAgentLifespanUpdateFailed)}, *published)
			mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
			mockEntity.AssertNotCalled(suite.T(), "SetValidUntil", mock.Anything, mock.Anything, mock.Anything)
			mockInbound.AssertNotCalled(suite.T(), "UpdateInboundClient",
				mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanOnDeclarativeAgentRefused() {
	svc, mockEntity, _, _, _ := suite.setupService()
	readOnly := agentEntityWithValidUntil(testFutureValidUntil)
	readOnly.IsReadOnly = true
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(readOnly, nil)
	published := suite.withLifespanEvents(svc)

	_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, ValidUntil: json.RawMessage(`null`),
	})
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorCannotModifyDeclarativeResource.Code, svcErr.Code)
	suite.Equal([]string{string(event.EventTypeAgentLifespanUpdateFailed)}, *published)
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanWriteFailure() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(agentEntityWithValidUntil(testFutureValidUntil), nil)
	mockEntity.On("SetValidUntil", mock.Anything, testAgentID, authnprovidercm.UnboundedValidUntil).
		Return(errors.New("db error")).Once()
	published := suite.withLifespanEvents(svc)

	_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, ValidUntil: json.RawMessage(`null`),
	})
	suite.Require().NotNil(svcErr)
	mockEntity.AssertNotCalled(suite.T(), "GetEntity", mock.Anything, testAgentID)
	suite.Equal([]string{string(event.EventTypeAgentLifespanUpdateFailed)}, *published)
}

// withLifespanFailureClasses attaches an enabled observability mock to svc and returns the failure
// classes of the AGENT_LIFESPAN_UPDATE_FAILED events it receives, in order.
func (suite *AgentServiceTestSuite) withLifespanFailureClasses(svc *agentService) *[]string {
	obs := observabilitymock.NewObservabilityServiceInterfaceMock(suite.T())
	obs.On("IsEnabled").Return(true).Maybe()
	classes := []string{}
	obs.On("PublishEvent", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		if evt := args.Get(1).(*providers.Event); evt.Type == string(event.EventTypeAgentLifespanUpdateFailed) {
			classes = append(classes, evt.Data[event.DataKey.Error].(string))
		}
	}).Maybe()
	svc.observabilitySvc = obs
	return &classes
}

// A lifespan change in an update refused for the destination OU is published as not authorized.
func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanRefusedOnDestinationOU() {
	const destinationOUID = "ou-id-destination"
	svc, mockEntity := suite.setupServiceWithAuthz(
		suite.newDenyAuthz(security.ActionUpdateAgent, destinationOUID))
	stubAgentEntity(mockEntity, agentEntityWithValidUntil(testFutureValidUntil))
	classes := suite.withLifespanFailureClasses(svc)

	_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &model.UpdateAgentRequest{
		Type: testAgentType, OUID: destinationOUID, ValidUntil: json.RawMessage(`null`),
	})

	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	suite.Equal([]string{string(lifespanFailureNotAuthorized)}, *classes)
}

// A lifespan change in an update that fails after the lifespan check is published as failed.
func (suite *AgentServiceTestSuite) TestUpdateAgent_LifespanFailsWithTheUpdate() {
	cases := []struct {
		name    string
		req     model.UpdateAgentRequest
		setup   func(*inboundclientmock.InboundClientServiceInterfaceMock, *oumock.OrganizationUnitServiceInterfaceMock)
		wantErr string
	}{
		{
			name: "destination OU not found",
			req:  model.UpdateAgentRequest{OUID: "nonexistent-ou"},
			setup: func(_ *inboundclientmock.InboundClientServiceInterfaceMock,
				mockOU *oumock.OrganizationUnitServiceInterfaceMock) {
				clearMockCalls(mockOU, "IsOrganizationUnitExists")
				mockOU.On("IsOrganizationUnitExists", mock.Anything, "nonexistent-ou").
					Return(false, &oupkg.ErrorOrganizationUnitNotFound)
			},
			wantErr: ErrorOrganizationUnitNotFound.Code,
		},
		{
			name: "inbound client reconcile fails",
			req: model.UpdateAgentRequest{
				InboundAuthProfileReq: inboundmodel.InboundAuthProfileReq{AuthFlowID: "flow-1"},
			},
			setup: func(mockInbound *inboundclientmock.InboundClientServiceInterfaceMock,
				_ *oumock.OrganizationUnitServiceInterfaceMock) {
				clearMockCalls(mockInbound, "GetInboundClientByEntityID")
				mockInbound.On("GetInboundClientByEntityID", mock.Anything, testAgentID).
					Return(&inboundmodel.InboundClient{ID: testAgentID}, nil)
				clearMockCalls(mockInbound, "UpdateInboundClient")
				mockInbound.On("UpdateInboundClient",
					mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(errors.New("update boom"))
			},
			wantErr: tidcommon.InternalServerError.Code,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, mockInbound, mockOU, _ := suite.setupService()
			stubAgentEntity(mockEntity, agentEntityWithValidUntil(testFutureValidUntil))
			tc.setup(mockInbound, mockOU)
			classes := suite.withLifespanFailureClasses(svc)
			req := tc.req
			req.Type = testAgentType
			req.ValidUntil = json.RawMessage(`null`)

			_, svcErr := svc.UpdateAgent(context.Background(), testAgentID, &req)

			suite.Require().NotNil(svcErr)
			suite.Equal(tc.wantErr, svcErr.Code)
			suite.Equal([]string{string(lifespanFailureOperationFailed)}, *classes)
			mockEntity.AssertNotCalled(suite.T(), "SetValidUntil", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestGetAgent_ReportsLifespan() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntity")
	mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(agentEntityWithValidUntil(testPastValidUntil), nil)

	resp, svcErr := svc.GetAgent(context.Background(), testAgentID, false)
	suite.Require().Nil(svcErr)
	suite.Equal(testPastValidUntil, resp.ValidUntil)
	assert.Equal(suite.T(), model.LifespanPhaseExpired, resp.Lifespan.Phase)
}

func (suite *AgentServiceTestSuite) TestPublishLifespanEvent_CarriesValues() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, "admin-1").
		Return(&providers.Entity{ID: "admin-1", Category: providers.EntityCategoryUser}, nil)
	obs := observabilitymock.NewObservabilityServiceInterfaceMock(suite.T())
	obs.On("IsEnabled").Return(true)
	var evt *providers.Event
	obs.On("PublishEvent", mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		evt = args.Get(1).(*providers.Event)
	}).Once()
	svc.observabilitySvc = obs

	svc.publishLifespanUpdateFailed(callerContext(), testAgentID,
		lifespanChange{previous: storedLifespanEnd(agentEntityWithValidUntil(testFutureValidUntil).SystemAttributes)},
		lifespanFailureNotAuthorized)

	suite.Require().NotNil(evt)
	suite.Equal(providers.StatusFailure, evt.Status)
	suite.Equal(testAgentID, evt.Data[event.DataKey.Subject])
	suite.Equal(event.PrincipalTypeAgent, evt.Data[event.DataKey.SubjectType])
	suite.Equal("admin-1", evt.Data[event.DataKey.ActorSub])
	suite.Equal(event.PrincipalTypeUser, evt.Data[event.DataKey.ActorType])
	suite.Equal(testFutureValidUntil, evt.Data[event.DataKey.PreviousValidUntil])
	suite.Equal(authnprovidercm.UnboundedValidUntil, evt.Data[event.DataKey.ValidUntil])
	suite.Equal(string(lifespanFailureNotAuthorized), evt.Data[event.DataKey.Error])
}

func (suite *AgentServiceTestSuite) TestPublishLifespanEvent_ObservabilityDisabled() {
	svc, _, _, _, _ := suite.setupService()
	obs := observabilitymock.NewObservabilityServiceInterfaceMock(suite.T())
	obs.On("IsEnabled").Return(false)
	svc.observabilitySvc = obs

	svc.publishLifespanSet(context.Background(), testAgentID, lifespanEnd{})
	obs.AssertNotCalled(suite.T(), "PublishEvent", mock.Anything, mock.Anything)
}

// projectValidatorStub checks the organization unit of a project with the given function.
type projectValidatorStub func(ctx context.Context, projectID, ouID string,
	resourceType security.ResourceType) *tidcommon.ServiceError

func (f projectValidatorStub) ValidateProjectOU(ctx context.Context, projectID, ouID string,
	resourceType security.ResourceType) *tidcommon.ServiceError {
	return f(ctx, projectID, ouID, resourceType)
}

// validating builds a project validator that expects project-1 and the given organization unit, and
// returns the given result.
func (suite *AgentServiceTestSuite) validating(wantOUID string, svcErr *tidcommon.ServiceError) projectValidatorStub {
	return func(_ context.Context, projectID, gotOUID string,
		resourceType security.ResourceType) *tidcommon.ServiceError {
		suite.Equal("project-1", projectID)
		suite.Equal(wantOUID, gotOUID)
		suite.Equal(security.ResourceTypeAgent, resourceType)
		return svcErr
	}
}

func (suite *AgentServiceTestSuite) TestGetAgentListByProject() {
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
			svc, mockEntity, _, _, _ := suite.setupService()
			mockEntity.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryAgent,
				"project-1", tc.ouIDs).Return(2, nil)
			mockEntity.On("GetEntityListByProject", mock.Anything, providers.EntityCategoryAgent,
				"project-1", tc.ouIDs, 1, 0).
				Return([]providers.Entity{{ID: "project-agent", Category: providers.EntityCategoryAgent,
					OUID: testOUID, ProjectID: "project-1"}}, nil)

			resp, svcErr := svc.GetAgentListByProject(context.Background(), "project-1", 1, 0, tc.filters, false)

			suite.Require().Nil(svcErr)
			assert.Equal(suite.T(), 2, resp.TotalResults)
			suite.Require().Len(resp.Agents, 1)
			assert.Equal(suite.T(), "project-agent", resp.Agents[0].ID)
			assert.Equal(suite.T(), "project-1", resp.Agents[0].ProjectID)
			suite.Require().NotEmpty(resp.Links)
			assert.Contains(suite.T(), resp.Links[0].Href, "&projectId=project-1")
		})
	}
}

func (suite *AgentServiceTestSuite) TestGetAgentListByProject_EmptyProjectID() {
	svc, mockEntity, _, _, _ := suite.setupService()

	resp, svcErr := svc.GetAgentListByProject(context.Background(), "", 10, 0, nil, false)

	suite.Require().Nil(svcErr)
	assert.Zero(suite.T(), resp.TotalResults)
	assert.Empty(suite.T(), resp.Agents)
	mockEntity.AssertNotCalled(suite.T(), "GetEntityListByProject", mock.Anything, mock.Anything,
		mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// A caller limited to some organization units lists only the project's agents in those units.
func (suite *AgentServiceTestSuite) TestGetAgentListByProject_WithLimitedAccess() {
	for name, tc := range map[string]struct {
		filters map[string]interface{}
		ouIDs   []string
	}{
		"no organization unit filter": {ouIDs: []string{"other-ou"}},
		"an accessible organization unit": {
			filters: map[string]interface{}{"ouId": "other-ou"}, ouIDs: []string{"other-ou"},
		},
		"an inaccessible organization unit": {filters: map[string]interface{}{"ouId": testOUID}},
	} {
		suite.Run(name, func() {
			authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
			authzMock.On("GetAccessibleResources", mock.Anything, security.ActionListAgents,
				security.ResourceTypeOU).
				Return(&sysauthz.AccessibleResources{AllAllowed: false, IDs: []string{"other-ou"}}, nil).Once()
			svc, mockEntity := suite.setupServiceWithAuthz(authzMock)
			if tc.ouIDs != nil {
				mockEntity.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryAgent,
					"project-1", tc.ouIDs).Return(1, nil)
				mockEntity.On("GetEntityListByProject", mock.Anything, providers.EntityCategoryAgent,
					"project-1", tc.ouIDs, 10, 0).
					Return([]providers.Entity{{ID: "project-agent", Category: providers.EntityCategoryAgent,
						OUID: "other-ou", ProjectID: "project-1"}}, nil)
			}

			resp, svcErr := svc.GetAgentListByProject(context.Background(), "project-1", 10, 0, tc.filters, false)

			suite.Require().Nil(svcErr)
			if tc.ouIDs == nil {
				assert.Zero(suite.T(), resp.TotalResults)
				mockEntity.AssertNotCalled(suite.T(), "GetEntityListByProject", mock.Anything, mock.Anything,
					mock.Anything, mock.Anything, mock.Anything, mock.Anything)
				return
			}
			assert.Equal(suite.T(), 1, resp.TotalResults)
			suite.Require().Len(resp.Agents, 1)
			assert.Equal(suite.T(), "project-agent", resp.Agents[0].ID)
		})
	}
}

func (suite *AgentServiceTestSuite) TestGetAgentListByProject_Fails() {
	for name, tc := range map[string]struct {
		limit     int
		filters   map[string]interface{}
		countErr  error
		listErr   error
		expected  *tidcommon.ServiceError
		readsList bool
	}{
		"another filter attribute": {
			filters:  map[string]interface{}{"name": "agent"},
			expected: &ErrorInvalidFilter,
		},
		"an invalid limit": {limit: -1, expected: &ErrorInvalidLimit},
		"a count failure":  {countErr: errors.New("db"), expected: &tidcommon.InternalServerError},
		"a list failure": {
			listErr: errors.New("db"), expected: &tidcommon.InternalServerError, readsList: true,
		},
	} {
		suite.Run(name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			if tc.countErr != nil || tc.readsList {
				mockEntity.On("GetEntityListCountByProject", mock.Anything, providers.EntityCategoryAgent,
					"project-1", []string(nil)).Return(1, tc.countErr)
			}
			if tc.readsList {
				mockEntity.On("GetEntityListByProject", mock.Anything, providers.EntityCategoryAgent,
					"project-1", []string(nil), 30, 0).Return(nil, tc.listErr)
			}

			resp, svcErr := svc.GetAgentListByProject(context.Background(), "project-1", tc.limit, 0,
				tc.filters, false)

			assert.Nil(suite.T(), resp)
			assert.Equal(suite.T(), tc.expected, svcErr)
		})
	}
}

func (suite *AgentServiceTestSuite) TestCreateAgent_InProject() {
	svc, mockEntity, _, _, _ := suite.setupService()
	svc.projectValidator = suite.validating(testSystemOU, nil)
	clearMockCalls(mockEntity, "CreateEntity")
	mockEntity.On("CreateEntity", mock.Anything, mock.MatchedBy(func(e *providers.Entity) bool {
		return e.OUID == testSystemOU && e.ProjectID == "project-1"
	}), mock.Anything, mock.Anything).Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	resp, svcErr := svc.CreateAgent(context.Background(),
		&providers.Agent{Type: testAgentType, ProjectID: "project-1"})

	suite.Require().Nil(svcErr)
	assert.Equal(suite.T(), "project-1", resp.ProjectID)
}

func (suite *AgentServiceTestSuite) TestValidateAgent_Project() {
	for name, tc := range map[string]struct {
		agent    *providers.Agent
		callerOU string
		resolver projectOUValidator
		ouID     string
		expected *tidcommon.ServiceError
	}{
		"no organization unit": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1"},
			resolver: suite.validating(testSystemOU, nil),
			ouID:     testSystemOU,
		},
		"no organization unit from a caller in one": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1"},
			callerOU: "caller-ou",
			resolver: suite.validating(testSystemOU, nil),
			ouID:     testSystemOU,
		},
		"an organization unit handle in the project": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1", OUHandle: "child"},
			resolver: suite.validating(testOUID, nil),
			ouID:     testOUID,
		},
		"an unknown project": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1"},
			resolver: suite.validating(testSystemOU, &project.ErrorProjectNotFound),
			ouID:     testSystemOU,
			expected: &ErrorInvalidProject,
		},
		"an organization unit outside the project": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1", OUID: "other-ou"},
			resolver: suite.validating("other-ou", &project.ErrorOUNotInProject),
			ouID:     "other-ou",
			expected: &ErrorOUNotInProject,
		},
		"a project that does not manage agents": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1", OUID: testOUID},
			resolver: suite.validating(testOUID, &projectscope.ErrorTypeNotManaged),
			ouID:     testOUID,
			expected: &projectscope.ErrorTypeNotManaged,
		},
		"a deployment without projects": {
			agent: &providers.Agent{Type: testAgentType, ProjectID: "project-1", OUID: testOUID},
			ouID:  testOUID,
		},
		"a deployment without projects and no organization unit": {
			agent: &providers.Agent{Type: testAgentType, ProjectID: "project-1"},
			ouID:  testSystemOU,
		},
		"a validator failure": {
			agent:    &providers.Agent{Type: testAgentType, ProjectID: "project-1"},
			resolver: suite.validating(testSystemOU, &tidcommon.InternalServerError),
			ouID:     testSystemOU,
			expected: &tidcommon.InternalServerError,
		},
	} {
		suite.Run(name, func() {
			svc, _, _, _, _ := suite.setupService()
			svc.projectValidator = tc.resolver
			ctx := security.WithSecurityContextTest(context.Background(),
				security.NewSecurityContextForTest("admin-1", tc.callerOU, "", nil, nil))

			_, _, _, svcErr := svc.ValidateAgent(ctx, tc.agent, "")

			assert.Equal(suite.T(), tc.expected, svcErr)
			assert.Equal(suite.T(), tc.ouID, tc.agent.OUID)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateAgent_Project() {
	for name, tc := range map[string]struct {
		req             *model.UpdateAgentRequest
		storedProjectID string
		resolver        projectOUValidator
		ouID            string
		projectID       string
		expected        *tidcommon.ServiceError
	}{
		// The project is not checked again, so one that stopped managing agents keeps them.
		"the agent stays in its project": {
			req:             &model.UpdateAgentRequest{Type: testAgentType},
			storedProjectID: "project-1",
			resolver:        suite.validating(testOUID, &projectscope.ErrorTypeNotManaged),
			ouID:            testOUID,
			projectID:       "project-1",
		},
		"the agent has no project": {
			req:  &model.UpdateAgentRequest{Type: testAgentType},
			ouID: testOUID,
		},
		"the agent stays in its organization unit": {
			req:       &model.UpdateAgentRequest{Type: testAgentType, ProjectID: "project-1"},
			resolver:  suite.validating(testOUID, nil),
			ouID:      testOUID,
			projectID: "project-1",
		},
		"the agent moves within the project": {
			req:       &model.UpdateAgentRequest{Type: testAgentType, ProjectID: "project-1", OUID: "child-ou"},
			resolver:  suite.validating("child-ou", nil),
			ouID:      "child-ou",
			projectID: "project-1",
		},
		"the agent is outside the project": {
			req:      &model.UpdateAgentRequest{Type: testAgentType, ProjectID: "project-1"},
			resolver: suite.validating(testOUID, &project.ErrorOUNotInProject),
			expected: &ErrorOUNotInProject,
		},
		"an unknown project": {
			req:      &model.UpdateAgentRequest{Type: testAgentType, ProjectID: "project-1"},
			resolver: suite.validating(testOUID, &project.ErrorProjectNotFound),
			expected: &ErrorInvalidProject,
		},
	} {
		suite.Run(name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			svc.projectValidator = tc.resolver
			clearMockCalls(mockEntity, "GetEntityProfile")
			stored := buildAgentEntityFixture(testAgentName, "", "", "")
			stored.ProjectID = tc.storedProjectID
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(stored, nil)
			clearMockCalls(mockEntity, "UpdateEntity")
			mockEntity.On("UpdateEntity", mock.Anything, testAgentID, mock.MatchedBy(func(e *providers.Entity) bool {
				return e.ProjectID == tc.projectID
			})).Return(&providers.Entity{}, nil).Maybe()

			resp, svcErr := svc.UpdateAgent(context.Background(), testAgentID, tc.req)

			assert.Equal(suite.T(), tc.expected, svcErr)
			if tc.expected == nil {
				suite.Require().NotNil(resp)
				assert.Equal(suite.T(), tc.ouID, resp.OUID)
				assert.Equal(suite.T(), tc.projectID, resp.ProjectID)
			} else {
				mockEntity.AssertNotCalled(suite.T(), "UpdateEntity", mock.Anything, mock.Anything, mock.Anything)
			}
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_SetsTheCredentials() {
	svc, mockEntity, _, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)
	mockEntity.On("UpdateCredentials", mock.Anything, testAgentID, json.RawMessage(`{"password":"s3cret"}`)).
		Return(nil).Once()

	svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID, json.RawMessage(`{"password":"s3cret"}`))

	suite.Nil(svcErr)
}

func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_RefusesARequestWithoutCredentials() {
	svc, _, _, _, _ := suite.setupService()

	for _, body := range []string{``, `{}`, `{"password":7}`, `[]`} {
		svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID, json.RawMessage(body))
		suite.Require().NotNil(svcErr, body)
		suite.Equal(ErrorInvalidRequestFormat.Code, svcErr.Code, body)
	}
	svcErr := svc.UpdateAgentCredentials(context.Background(), "", json.RawMessage(`{"password":"s3cret"}`))
	suite.Require().NotNil(svcErr)
	suite.Equal(ErrorMissingAgentID.Code, svcErr.Code)
}

func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_RefusesWhatIsNotAWritableAgent() {
	readOnly := buildAgentEntityFixture(testAgentName, "", "", "")
	readOnly.IsReadOnly = true
	notAnAgent := buildAgentEntityFixture(testAgentName, "", "", "")
	notAnAgent.Category = providers.EntityCategoryUser
	cases := []struct {
		name     string
		existing *providers.Entity
		err      error
		managed  bool
		want     string
	}{
		{name: "not found", err: entity.ErrEntityNotFound, want: ErrorAgentNotFound.Code},
		{name: "read failure", err: assert.AnError, want: tidcommon.InternalServerError.Code},
		{name: "not an agent", existing: notAnAgent, want: ErrorAgentNotFound.Code},
		{name: "declarative", existing: readOnly, want: ErrorCannotModifyDeclarativeResource.Code},
		{name: "deployed by a control plane", existing: buildAgentEntityFixture(testAgentName, "", "", ""),
			managed: true, want: ErrorManagedAgent.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(tc.existing, tc.err)
			if tc.managed {
				svc.managed = suite.deployedAgent()
			}

			svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID,
				json.RawMessage(`{"password":"s3cret"}`))

			suite.Require().NotNil(svcErr)
			suite.Equal(tc.want, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_AuthzDenied() {
	svc, mockEntity := suite.setupServiceWithAuthz(suite.newDenyAuthz(security.ActionUpdateAgent, testOUID))
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)

	svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID, json.RawMessage(`{"password":"s3cret"}`))

	suite.Require().NotNil(svcErr)
	suite.Equal(tidcommon.ErrorUnauthorized.Code, svcErr.Code)
	mockEntity.AssertNotCalled(suite.T(), "UpdateCredentials", mock.Anything, mock.Anything, mock.Anything)
}

// A credential the type does not declare, or an empty one, is refused as an invalid credential; any
// other failure to write is a server error.
func (suite *AgentServiceTestSuite) TestUpdateAgentCredentials_WriteFailures() {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "undeclared", err: entity.ErrInvalidCredential,
			want: ErrorInvalidCredential.Code},
		{name: "store", err: assert.AnError, want: tidcommon.InternalServerError.Code},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "GetEntityProfile")
			mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
				Return(buildAgentEntityFixture(testAgentName, "", "", ""), nil)
			mockEntity.On("UpdateCredentials", mock.Anything, testAgentID, mock.Anything).Return(tc.err)

			svcErr := svc.UpdateAgentCredentials(context.Background(), testAgentID,
				json.RawMessage(`{"secret":"s3cret"}`))

			suite.Require().NotNil(svcErr)
			suite.Equal(tc.want, svcErr.Code)
		})
	}
}

func (suite *AgentServiceTestSuite) TestGetAgentByClientID() {
	suite.Run("empty client ID", func() {
		svc, _, _, _, _ := suite.setupService()
		_, svcErr := svc.GetAgentByClientID(context.Background(), "", false)
		suite.Equal(&ErrorMissingClientID, svcErr)
	})

	suite.Run("unknown or ambiguous client ID", func() {
		for _, err := range []error{entity.ErrEntityNotFound, entity.ErrAmbiguousEntity} {
			svc, mockEntity, _, _, _ := suite.setupService()
			clearMockCalls(mockEntity, "IdentifyEntity")
			mockEntity.On("IdentifyEntity", mock.Anything, map[string]interface{}{fieldClientID: "cid-1"}).
				Return((*string)(nil), err)
			_, svcErr := svc.GetAgentByClientID(context.Background(), "cid-1", false)
			suite.Equal(&ErrorAgentNotFound, svcErr)
		}
	})

	suite.Run("store failure", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		clearMockCalls(mockEntity, "IdentifyEntity")
		mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).Return((*string)(nil), errors.New("db down"))
		_, svcErr := svc.GetAgentByClientID(context.Background(), "cid-1", false)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})

	suite.Run("client ID of an application", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		appID := "app-1"
		clearMockCalls(mockEntity, "IdentifyEntity")
		clearMockCalls(mockEntity, "GetEntity")
		mockEntity.On("IdentifyEntity", mock.Anything, mock.Anything).Return(&appID, nil)
		mockEntity.On("GetEntity", mock.Anything, appID).
			Return(&providers.Entity{ID: appID, Category: providers.EntityCategoryApp}, nil)
		_, svcErr := svc.GetAgentByClientID(context.Background(), "cid-1", false)
		suite.Equal(&ErrorAgentNotFound, svcErr)
	})

	suite.Run("found", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		agentID := testAgentID
		clearMockCalls(mockEntity, "IdentifyEntity")
		clearMockCalls(mockEntity, "GetEntity")
		mockEntity.On("IdentifyEntity", mock.Anything, map[string]interface{}{fieldClientID: "cid-1"}).
			Return(&agentID, nil)
		mockEntity.On("GetEntity", mock.Anything, testAgentID).
			Return(buildAgentEntityFixture(testAgentName, "", "owner-1", "cid-1"), nil)
		resp, svcErr := svc.GetAgentByClientID(context.Background(), "cid-1", false)
		suite.Require().Nil(svcErr)
		suite.Equal(testAgentID, resp.ID)
		suite.Equal("cid-1", resp.ClientID)
	})
}

func (suite *AgentServiceTestSuite) TestGetAgentListByOwner() {
	ownerQuery := entity.SystemAttributeQuery{
		SystemAttributes: map[string]interface{}{fieldOwnerID: "owner-1"},
		Attributes:       map[string]interface{}{"name": testAgentName},
	}

	suite.Run("refuses a missing owner, an organization unit filter and a bad limit", func() {
		svc, _, _, _, _ := suite.setupService()
		_, svcErr := svc.GetAgentListByOwner(context.Background(), "", 0, 0, nil, false)
		suite.Equal(&ErrorInvalidFilter, svcErr)
		_, svcErr = svc.GetAgentListByOwner(context.Background(), "owner-1", 0, 0,
			map[string]interface{}{"ouId": testOUID}, false)
		suite.Equal(&ErrorInvalidFilter, svcErr)
		_, svcErr = svc.GetAgentListByOwner(context.Background(), "owner-1", 101, 0, nil, false)
		suite.Equal(&ErrorInvalidLimit, svcErr)
	})

	suite.Run("every organization unit allowed", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		mockEntity.On("GetEntityListCountBySystemAttributes", mock.Anything, providers.EntityCategoryAgent,
			ownerQuery).Return(1, nil).Once()
		mockEntity.On("GetEntityListBySystemAttributes", mock.Anything, providers.EntityCategoryAgent,
			ownerQuery, 30, 0).Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "owner-1", "")},
			nil).Once()
		resp, svcErr := svc.GetAgentListByOwner(context.Background(), "owner-1", 0, 0,
			map[string]interface{}{"name": testAgentName}, false)
		suite.Require().Nil(svcErr)
		suite.Equal(1, resp.TotalResults)
		suite.Require().Len(resp.Agents, 1)
		suite.Equal("owner-1", resp.Agents[0].Owner.ID)
	})

	suite.Run("some organization units allowed", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authzMock.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
			Return(&sysauthz.AccessibleResources{IDs: []string{testOUID}}, nil)
		svc.authzService = authzMock
		mockEntity.On("GetEntityListCountBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
			ownerQuery, []string{testOUID}).Return(1, nil).Once()
		mockEntity.On("GetEntityListBySystemAttributesAndOUIDs", mock.Anything, providers.EntityCategoryAgent,
			ownerQuery, []string{testOUID}, 30, 0).
			Return([]providers.Entity{*buildAgentEntityFixture(testAgentName, "", "owner-1", "")}, nil).Once()
		resp, svcErr := svc.GetAgentListByOwner(context.Background(), "owner-1", 0, 0,
			map[string]interface{}{"name": testAgentName}, false)
		suite.Require().Nil(svcErr)
		suite.Len(resp.Agents, 1)
	})

	suite.Run("no organization unit allowed", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authzMock.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
			Return(&sysauthz.AccessibleResources{}, nil)
		svc.authzService = authzMock
		resp, svcErr := svc.GetAgentListByOwner(context.Background(), "owner-1", 0, 0, nil, false)
		suite.Require().Nil(svcErr)
		suite.Equal(0, resp.TotalResults)
		suite.Empty(resp.Agents)
		mockEntity.AssertNotCalled(suite.T(), "GetEntityListBySystemAttributesAndOUIDs",
			mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	})

	suite.Run("store failure", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		mockEntity.On("GetEntityListCountBySystemAttributes", mock.Anything, mock.Anything, mock.Anything).
			Return(0, errors.New("db down")).Once()
		_, svcErr := svc.GetAgentListByOwner(context.Background(), "owner-1", 0, 0, nil, false)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

// An agent whose client authenticates with a secret may have it regenerated.
func (suite *AgentServiceTestSuite) TestValidateClientSecretRegeneration_AllowsAClientWithASecret() {
	svc, mockEntity, mockInbound, _, _ := suite.setupService()
	clearMockCalls(mockEntity, "GetEntityProfile")
	clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
		Return(buildAgentEntityFixture(testAgentName, "", "", "cid-1"), nil)
	mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(&providers.OAuthProfile{
		TokenEndpointAuthMethod: string(providers.TokenEndpointAuthMethodClientSecretBasic)}, nil)

	suite.Nil(svc.ValidateClientSecretRegeneration(context.Background(), testAgentID))
}

func (suite *AgentServiceTestSuite) TestRegenerateAgentSecret() {
	secretProfile := &providers.OAuthProfile{
		GrantTypes:              []string{string(providers.GrantTypeClientCredentials)},
		TokenEndpointAuthMethod: string(providers.TokenEndpointAuthMethodClientSecretBasic),
	}

	suite.Run("refusals", func() {
		readOnly := buildAgentEntityFixture(testAgentName, "", "", "cid-1")
		readOnly.IsReadOnly = true
		application := &providers.Entity{ID: testAgentID, Category: providers.EntityCategoryApp}
		withoutClient := buildAgentEntityFixture(testAgentName, "", "", "")
		withClient := buildAgentEntityFixture(testAgentName, "", "", "cid-1")
		keyProfile := &providers.OAuthProfile{
			TokenEndpointAuthMethod: string(providers.TokenEndpointAuthMethodPrivateKeyJWT)}
		publicProfile := &providers.OAuthProfile{
			PublicClient: true, TokenEndpointAuthMethod: string(providers.TokenEndpointAuthMethodNone)}

		cases := []struct {
			name    string
			entity  *providers.Entity
			profile *providers.OAuthProfile
			want    *tidcommon.ServiceError
		}{
			{"not found", nil, nil, &ErrorAgentNotFound},
			{"not an agent", application, nil, &ErrorAgentNotFound},
			{"read-only", readOnly, nil, &ErrorCannotModifyDeclarativeResource},
			{"no OAuth client", withoutClient, nil, &ErrorClientSecretNotUsed},
			{"key-based client", withClient, keyProfile, &ErrorClientSecretNotUsed},
			{"public client", withClient, publicProfile, &ErrorClientSecretNotUsed},
			{"personal agent", withKind(buildAgentEntityFixture(testAgentName, "", "owner-1", "cid-1"),
				providers.AgentKindPersonalAssistant), nil, &ErrorPersonalAgentSecretNotRegenerable},
		}
		for _, tc := range cases {
			suite.Run(tc.name, func() {
				svc, mockEntity, mockInbound, _, _ := suite.setupService()
				if tc.entity != nil {
					clearMockCalls(mockEntity, "GetEntityProfile")
					mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(tc.entity, nil)
				}
				if tc.profile != nil {
					clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
					mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(tc.profile, nil)
				}
				regenerated, svcErr := svc.RegenerateAgentSecret(context.Background(), testAgentID)
				suite.Equal(tc.want, svcErr)
				suite.Nil(regenerated)
				mockEntity.AssertNotCalled(suite.T(), "UpdateSystemCredentials", mock.Anything, mock.Anything,
					mock.Anything)
			})
		}

		svc, _, _, _, _ := suite.setupService()
		_, svcErr := svc.RegenerateAgentSecret(context.Background(), "")
		suite.Equal(&ErrorMissingAgentID, svcErr)
	})

	suite.Run("not authorized", func() {
		svc, mockEntity, _, _, _ := suite.setupService()
		authzMock := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(suite.T())
		authzMock.On("IsActionAllowed", mock.Anything, security.ActionUpdateAgent, mock.Anything).Return(false, nil)
		svc.authzService = authzMock
		clearMockCalls(mockEntity, "GetEntityProfile")
		mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
			Return(buildAgentEntityFixture(testAgentName, "", "", "cid-1"), nil)
		_, svcErr := svc.RegenerateAgentSecret(context.Background(), testAgentID)
		suite.Equal(&tidcommon.ErrorUnauthorized, svcErr)
	})

	suite.Run("issues, stores and captures a new secret", func() {
		svc, mockEntity, mockInbound, _, _ := suite.setupService()
		capturer := &recordingCapturer{}
		svc.valueCapturer = capturer
		suite.withDisplayPaths(svc, "name")
		clearMockCalls(mockEntity, "GetEntityProfile")
		clearMockCalls(mockEntity, "UpdateSystemCredentials")
		clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
		mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
			Return(buildAgentEntityFixture(testAgentName, "", "", "cid-1"), nil)
		mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(secretProfile, nil)
		var stored json.RawMessage
		mockEntity.On("UpdateSystemCredentials", mock.Anything, testAgentID, mock.Anything).
			Run(func(args mock.Arguments) { stored = args.Get(2).(json.RawMessage) }).Return(nil)

		regenerated, svcErr := svc.RegenerateAgentSecret(context.Background(), testAgentID)
		suite.Require().Nil(svcErr)
		secret := regenerated.ClientSecret
		suite.NotEmpty(secret)
		var credentials map[string]string
		suite.Require().NoError(json.Unmarshal(stored, &credentials))
		suite.Equal(secret, credentials[fieldClientSecret])

		agent := capturer.captured(suite)
		suite.Equal(testAgentName, agent.Display)
		suite.Require().Len(agent.InboundAuthConfig, 1)
		suite.Equal("cid-1", agent.InboundAuthConfig[0].OAuthConfig.ClientID)
		suite.Equal(secret, agent.InboundAuthConfig[0].OAuthConfig.ClientSecret)
	})

	suite.Run("store failure", func() {
		svc, mockEntity, mockInbound, _, _ := suite.setupService()
		clearMockCalls(mockEntity, "GetEntityProfile")
		clearMockCalls(mockEntity, "UpdateSystemCredentials")
		clearMockCalls(mockInbound, "GetOAuthProfileByEntityID")
		mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).
			Return(buildAgentEntityFixture(testAgentName, "", "", "cid-1"), nil)
		mockInbound.On("GetOAuthProfileByEntityID", mock.Anything, testAgentID).Return(secretProfile, nil)
		mockEntity.On("UpdateSystemCredentials", mock.Anything, testAgentID, mock.Anything).
			Return(errors.New("db down"))
		_, svcErr := svc.RegenerateAgentSecret(context.Background(), testAgentID)
		suite.Equal(&tidcommon.InternalServerError, svcErr)
	})
}

// A control plane states no verification of an owner, which each deployment it deploys to makes on its own.
func (suite *AgentServiceTestSuite) TestResponseOwner_NoVerificationOnAControlPlane() {
	verified := false
	owner := &providers.AgentOwner{ID: "jane@example.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal, Verified: &verified}

	assert.Same(suite.T(), owner, (&agentService{}).responseOwner(owner, false))
	stated := (&agentService{keepsReferences: true}).responseOwner(owner, false)
	assert.Nil(suite.T(), stated.Verified)
	assert.Empty(suite.T(), stated.VerifiedAt)
	assert.NotNil(suite.T(), owner.Verified, "the owner given is not changed")
}

// A declarative agent's owner cannot be verified, as a declarative user's contacts cannot, so a data plane states
// no verification for it.
func (suite *AgentServiceTestSuite) TestResponseOwner_NoVerificationForADeclarativeAgent() {
	verified := false
	owner := &providers.AgentOwner{ID: "jane@example.com", IDType: providers.AgentOwnerIDTypeEmail,
		IsLocal: providers.AgentOwnerExternal, Verified: &verified}

	stated := (&agentService{}).responseOwner(owner, true)

	assert.Nil(suite.T(), stated.Verified)
	assert.Empty(suite.T(), stated.VerifiedAt)
	assert.Equal(suite.T(), owner.ID, stated.ID)
	assert.NotNil(suite.T(), owner.Verified, "the owner given is not changed")
}

// resetTypeMock returns an entity type service whose agent type declares a password, a PIN and a number credential,
// and whose owner type names "email" as its primary email.
func (suite *AgentServiceTestSuite) resetTypeMock() *entitytypemock.EntityTypeServiceInterfaceMock {
	return suite.resetTypeMockWithOwnerType(&entitytype.EntityType{Handle: testOwnerType,
		SystemAttributes: &entitytype.SystemAttributes{PrimaryEmail: "email"}}, nil)
}

// resetTypeMockWithOwnerType is resetTypeMock with the owner type, or the fault reading it, given.
func (suite *AgentServiceTestSuite) resetTypeMockWithOwnerType(ownerType *entitytype.EntityType,
	typeErr *tidcommon.ServiceError) *entitytypemock.EntityTypeServiceInterfaceMock {
	mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
		entitytype.AttributeFilter{AllowCredential: true}).
		Return([]entitytype.AttributeInfo{
			{Attribute: "password", Type: entitytypemodel.TypeString, Credential: true},
			{Attribute: "pin", Type: entitytypemodel.TypeString, Credential: true},
			{Attribute: "numericCode", Type: entitytypemodel.TypeNumber, Credential: true},
		}, (*tidcommon.ServiceError)(nil)).Maybe()
	mockType.On("GetEntityTypeByHandle", mock.MatchedBy(security.IsRuntimeContext), entitytype.TypeCategoryUser,
		testOwnerType).Return(ownerType, typeErr).Maybe()
	mockType.On("GetDisplayAttributesByHandles", mock.Anything, entitytype.TypeCategoryAgent, []string{testAgentType}).
		Return(map[string]string{testAgentType: "name"}, (*tidcommon.ServiceError)(nil)).Maybe()
	return mockType
}

// testOwnerType is the user type of a local owner in the reset tests, whose primary email is "email".
const testOwnerType = "owner_type"

// ownerVerification is the recorded verification of an agent's owner, as the system attribute holds it.
func ownerVerification() map[string]interface{} {
	return map[string]interface{}{entity.AgentOwnerVerificationAttribute: map[string]string{
		"verifiedAt": "2026-12-01T10:00:00Z"}}
}

// resetService returns a service whose agent is stored with the owner given, as the system attribute holds it, and
// a recorded verification of the owner when verified.
func (suite *AgentServiceTestSuite) resetService(owner map[string]interface{}, verified bool) (*agentService,
	*entitymock.EntityServiceInterfaceMock) {
	svc, mockEntity, _, _, _ := suite.setupService()
	svc.entityTypeService = suite.resetTypeMock()
	agent := buildAgentEntityFixture(testAgentName, "", "", "")
	if owner != nil {
		stored := map[string]interface{}{fieldOwner: owner}
		if verified {
			stored["attributeVerification"] = ownerVerification()
		}
		agent.SystemAttributes, _ = json.Marshal(stored)
	}
	clearMockCalls(mockEntity, "GetEntityProfile")
	mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(agent, nil).Maybe()
	return svc, mockEntity
}

// A reset link for an agent goes to its owner: a local owner's primary email, as the owner's user type names it,
// or an external owner's ID when the owner is identified by email and verified. An owner without a valid address is
// refused, and so is an agent without an owner.
func (suite *AgentServiceTestSuite) TestValidateRemoveAgentCredential_ResolvesTheOwnersAddress() {
	const ownerID = "owner-1"
	localOwner := storedOwner(ownerID, true)
	externalEmail := map[string]interface{}{"id": "ext@example.com", "idType": "email", "isLocal": false}
	for name, test := range map[string]struct {
		owner         map[string]interface{}
		ownerVerified bool
		ownerAttrs    string
		ownerErr      error
		ownerKind     providers.EntityCategory
		ownerType     *entitytype.EntityType
		typeErr       *tidcommon.ServiceError
		want          string
		wantCode      string
	}{
		"a local owner that is an agent": {owner: localOwner, ownerKind: providers.EntityCategoryAgent,
			ownerAttrs: `{"email":"other-agent@example.com"}`, wantCode: errorOwnerAddressUnavailable.Code},
		"a local owner that is an application": {owner: localOwner, ownerKind: providers.EntityCategoryApp,
			ownerAttrs: `{"email":"app@example.com"}`, wantCode: errorOwnerAddressUnavailable.Code},
		"a local owner with an email": {owner: localOwner,
			ownerAttrs: `{"email":"owner@example.com","name":"Owner"}`, want: "owner@example.com"},
		"an owner that does not say whether it is local": {owner: map[string]interface{}{"id": ownerID},
			ownerAttrs: `{"email":"owner@example.com"}`, want: "owner@example.com"},
		"a local owner without an email": {owner: localOwner, ownerAttrs: `{"name":"Owner"}`,
			wantCode: errorOwnerAddressUnavailable.Code},
		"a local owner with an empty email": {owner: localOwner, ownerAttrs: `{"email":" "}`,
			wantCode: errorOwnerAddressUnavailable.Code},
		"a local owner with a malformed email": {owner: localOwner, ownerAttrs: `{"email":"owner at example"}`,
			wantCode: errorOwnerAddressUnavailable.Code},
		"a deleted local owner": {owner: localOwner, ownerErr: entity.ErrEntityNotFound,
			wantCode: errorOwnerAddressUnavailable.Code},
		"a fault reading the owner": {owner: localOwner, ownerErr: assert.AnError,
			wantCode: tidcommon.InternalServerError.Code},
		"unreadable owner attributes": {owner: localOwner, ownerAttrs: `[`,
			wantCode: tidcommon.InternalServerError.Code},
		"a type naming another primary email": {owner: localOwner,
			ownerAttrs: `{"email":"owner@example.com","workEmail":"work@example.com"}`,
			ownerType: &entitytype.EntityType{SystemAttributes: &entitytype.SystemAttributes{
				PrimaryEmail: "workEmail"}}, want: "work@example.com"},
		"a type naming no primary email": {owner: localOwner, ownerAttrs: `{"email":"owner@example.com"}`,
			ownerType: &entitytype.EntityType{}, wantCode: errorOwnerAddressUnavailable.Code},
		"a fault reading the owner's type": {owner: localOwner, ownerAttrs: `{"email":"owner@example.com"}`,
			typeErr: &tidcommon.InternalServerError, wantCode: tidcommon.InternalServerError.Code},
		"a verified external owner identified by email": {owner: externalEmail, ownerVerified: true,
			want: "ext@example.com"},
		"an unverified external owner identified by email": {owner: externalEmail,
			wantCode: errorOwnerUnverified.Code},
		"an external owner with a malformed email": {owner: map[string]interface{}{"id": "ext at example",
			"idType": "email", "isLocal": false}, wantCode: errorOwnerAddressUnavailable.Code},
		"an external owner identified by mobile": {owner: map[string]interface{}{"id": "+94771234567",
			"idType": "mobile", "isLocal": false}, wantCode: errorOwnerAddressUnavailable.Code},
		"an external owner identified by ID": {owner: storedOwner("ext-1", false),
			wantCode: errorOwnerAddressUnavailable.Code},
		"no owner": {wantCode: errorOwnerAddressUnavailable.Code},
	} {
		suite.Run(name, func() {
			svc, mockEntity := suite.resetService(test.owner, test.ownerVerified)
			if test.ownerType != nil || test.typeErr != nil {
				svc.entityTypeService = suite.resetTypeMockWithOwnerType(test.ownerType, test.typeErr)
			}
			if test.ownerAttrs != "" || test.ownerErr != nil {
				var owner *providers.Entity
				if test.ownerErr == nil {
					owner = &providers.Entity{ID: ownerID, Type: testOwnerType,
						Category:   cmp.Or(test.ownerKind, providers.EntityCategoryUser),
						Attributes: json.RawMessage(test.ownerAttrs)}
				}
				mockEntity.On("GetEntityProfile", mock.Anything, ownerID).Return(owner, test.ownerErr).Once()
			}

			reset, svcErr := svc.ValidateRemoveAgentCredential(context.Background(), testAgentID, "password")

			suite.Equal(test.want, reset.OwnerAddress)
			if test.wantCode == "" {
				suite.Nil(svcErr)
				suite.Equal(testAgentName, reset.AgentName, "the agent is named by its type's display attribute")
				suite.Equal(test.owner["id"], reset.OwnerID, "the owner who receives the link is named")
				suite.Equal(test.ownerAttrs != "", reset.OwnerIsLocalUser,
					"only a local owner, which must be a user here, is a user of this deployment")
				return
			}
			suite.Empty(reset.AgentName)
			suite.Require().NotNil(svcErr)
			suite.Equal(test.wantCode, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "RemoveCredential", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

// A local owner the governance service holds, suspended or expired, is refused before anything is sent, since the
// link would let them set the agent's credential without signing in. A lock is not a hold, so a locked owner gets
// the link. An external owner is not looked up, and a fault reading the hold is the server's.
func (suite *AgentServiceTestSuite) TestValidateRemoveAgentCredential_RefusesAHeldOwner() {
	const ownerID = "owner-1"
	external := map[string]interface{}{"id": "ext@example.com", "idType": "email", "isLocal": false}
	for name, test := range map[string]struct {
		owner    map[string]interface{}
		hold     providers.AccessRefusalReason
		holdErr  *tidcommon.ServiceError
		want     string
		wantCode string
	}{
		"a suspended owner": {owner: storedOwner(ownerID, true), hold: providers.AccessRefusalReasonSuspended,
			wantCode: errorOwnerHeld.Code},
		"an expired owner": {owner: storedOwner(ownerID, true), hold: providers.AccessRefusalReasonExpired,
			wantCode: errorOwnerHeld.Code},
		"a locked owner, which is no hold": {owner: storedOwner(ownerID, true), want: "owner@example.com"},
		"a fault reading the hold": {owner: storedOwner(ownerID, true), holdErr: &tidcommon.InternalServerError,
			wantCode: tidcommon.InternalServerError.Code},
		"an external owner": {owner: external, want: "ext@example.com"},
	} {
		suite.Run(name, func() {
			svc, mockEntity := suite.resetService(test.owner, true)
			governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
			svc.governance = governance
			if local, _ := test.owner["isLocal"].(bool); local {
				mockEntity.On("GetEntityProfile", mock.Anything, ownerID).Return(&providers.Entity{ID: ownerID,
					Type: testOwnerType, Category: providers.EntityCategoryUser,
					Attributes: json.RawMessage(`{"email":"owner@example.com"}`)}, nil).Once()
				governance.EXPECT().AccessHold(mock.Anything, ownerID).Return(test.hold, test.holdErr).Once()
			}

			reset, svcErr := svc.ValidateRemoveAgentCredential(context.Background(), testAgentID, "password")

			suite.Equal(test.want, reset.OwnerAddress)
			if test.wantCode == "" {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(test.wantCode, svcErr.Code)
		})
	}
}

// A control plane keeps an owner's ID as a reference until a deployment resolves it, so there is no address yet.
func (suite *AgentServiceTestSuite) TestValidateRemoveAgentCredential_RefusesAnOwnerThatIsAReference() {
	svc, _ := suite.resetService(map[string]interface{}{"id": "var:AGENT__A__OWNER", "idType": "email",
		"isLocal": false}, false)
	svc.keepsReferences = true

	reset, svcErr := svc.ValidateRemoveAgentCredential(context.Background(), testAgentID, "password")

	suite.Empty(reset)
	suite.Require().NotNil(svcErr)
	suite.Equal(errorOwnerAddressUnavailable.Code, svcErr.Code)
}

// An invalidation is refused for an agent the caller may not reset, and for a credential the agent's type does
// not declare as a string. Nothing is removed and no owner is looked up.
func (suite *AgentServiceTestSuite) TestValidateRemoveAgentCredential_RefusesWhatCannotBeReset() {
	personal := withKind(buildAgentEntityFixture(testAgentName, "", "alice", ""),
		providers.AgentKindPersonalAssistant)
	for name, test := range map[string]struct {
		agentID    string
		credential string
		agent      *providers.Entity
		managed    bool
		typeErr    *tidcommon.ServiceError
		wantCode   string
	}{
		"no agent": {credential: "password", wantCode: ErrorAgentNotFound.Code},
		"an agent a control plane deployed": {agentID: testAgentID, credential: "password", managed: true,
			wantCode: ErrorManagedAgent.Code},
		"no credential":       {agentID: testAgentID, credential: " ", wantCode: ErrorInvalidCredential.Code},
		"an undeclared one":   {agentID: testAgentID, credential: "apiKey", wantCode: ErrorInvalidCredential.Code},
		"a number credential": {agentID: testAgentID, credential: "numericCode", wantCode: ErrorInvalidCredential.Code},
		"a personal agent": {agentID: testAgentID, credential: "password", agent: personal,
			wantCode: ErrorPersonalAgentCredentialsNotUpdatable.Code},
		"a fault reading the type": {agentID: testAgentID, credential: "password",
			typeErr: &tidcommon.InternalServerError, wantCode: tidcommon.InternalServerError.Code},
	} {
		suite.Run(name, func() {
			svc, mockEntity := suite.resetService(storedOwner("owner-1", true), false)
			mockEntity.On("GetEntityProfile", mock.Anything, "").Return(nil, entity.ErrEntityNotFound).Maybe()
			if test.agent != nil {
				clearMockCalls(mockEntity, "GetEntityProfile")
				mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(test.agent, nil)
			}
			if test.managed {
				svc.managed = suite.deployedAgent()
			}
			if test.typeErr != nil {
				mockType := entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
				mockType.On("GetAttributes", mock.Anything, entitytype.TypeCategoryAgent, testAgentType,
					mock.Anything).Return(nil, test.typeErr).Once()
				svc.entityTypeService = mockType
			}

			reset, svcErr := svc.ValidateRemoveAgentCredential(context.Background(), test.agentID,
				test.credential)

			suite.Empty(reset)
			suite.Require().NotNil(svcErr)
			suite.Equal(test.wantCode, svcErr.Code)
			mockEntity.AssertNotCalled(suite.T(), "GetEntityProfile", mock.Anything, "owner-1")
		})
	}
}

// The removal runs the agent checks again and removes only the credential named, returning the marker it wrote. A
// refused check removes nothing. A failure of the entity layer is mapped: an undeclared credential and an agent
// deleted since the checks are the caller's, anything else, including a revocation that failed after the removal,
// is the server's.
func (suite *AgentServiceTestSuite) TestRemoveAgentCredential() {
	personal := buildAgentEntityFixture(testAgentName, "", "", "")
	personal.SystemAttributes, _ = json.Marshal(map[string]interface{}{fieldOwner: storedOwner("owner-1", true),
		fieldKind: providers.AgentKindPersonalAssistant})
	for name, test := range map[string]struct {
		credential string
		agent      *providers.Entity
		managed    bool
		removeErr  error
		removes    bool
		wantCode   string
	}{
		"removed": {credential: "pin", removes: true},
		"a removal the store refuses": {credential: "pin", removes: true, removeErr: entity.ErrInvalidCredential,
			wantCode: ErrorInvalidCredential.Code},
		"an agent deleted before the removal": {credential: "pin", removes: true, removeErr: entity.ErrEntityNotFound,
			wantCode: ErrorAgentNotFound.Code},
		"an incomplete revocation": {credential: "pin", removes: true,
			removeErr: fmt.Errorf("%w: SSE-5000", entity.ErrRevocationIncomplete),
			wantCode:  tidcommon.InternalServerError.Code},
		"a store fault": {credential: "pin", removes: true, removeErr: assert.AnError,
			wantCode: tidcommon.InternalServerError.Code},
		"a number credential": {credential: "numericCode", wantCode: ErrorInvalidCredential.Code},
		"a personal agent": {credential: "password", agent: personal,
			wantCode: ErrorPersonalAgentCredentialsNotUpdatable.Code},
		"an agent a control plane deployed": {credential: "password", managed: true,
			wantCode: ErrorManagedAgent.Code},
	} {
		suite.Run(name, func() {
			svc, mockEntity := suite.resetService(storedOwner("owner-1", true), false)
			if test.agent != nil {
				clearMockCalls(mockEntity, "GetEntityProfile")
				mockEntity.On("GetEntityProfile", mock.Anything, testAgentID).Return(test.agent, nil).Once()
			}
			if test.managed {
				svc.managed = suite.deployedAgent()
			}
			marker := ""
			if test.removes && test.removeErr == nil {
				marker = "2026-11-24T10:00:00.123456789Z"
			}
			if test.removes {
				mockEntity.On("RemoveCredential", mock.Anything, testAgentID, test.credential).
					Return(marker, test.removeErr).Once()
			}

			got, svcErr := svc.RemoveAgentCredential(context.Background(), testAgentID, test.credential)

			suite.Equal(marker, got)
			if !test.removes {
				mockEntity.AssertNotCalled(suite.T(), "RemoveCredential", mock.Anything, mock.Anything, mock.Anything)
			}
			if test.wantCode == "" {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(test.wantCode, svcErr.Code)
		})
	}
}

// deployedAgent returns a managed resource store that marks the test agent as deployed by a control plane.
func (suite *AgentServiceTestSuite) deployedAgent() *managedresourcemock.StoreInterfaceMock {
	store := managedresourcemock.NewStoreInterfaceMock(suite.T())
	store.EXPECT().IsManaged(mock.Anything, testAgentID, managedresource.TypeAgent).Return(true, nil).Once()
	return store
}

// The reset is current while the agent's credential marker is still the one its removal wrote, its owner is still
// the one the link was sent to, still verified when external, and a local owner is not suspended or expired. A locked
// owner can still complete it, and an external owner is not held by this deployment, so no hold is read for it. A
// deleted agent, another owner, no owner, and an empty request are not current; a fault reading the agent or the
// hold is the server's.
func (suite *AgentServiceTestSuite) TestIsAgentCredentialResetCurrent() {
	const marker = "2026-11-24T10:00:00.123456789Z"
	const ownerID = "owner@example.com"
	stamped := func(value string, owner map[string]interface{}) *providers.Entity {
		stored := map[string]interface{}{authnprovidercm.SystemAttrCredentialUpdatedAt: value}
		if owner != nil {
			stored[fieldOwner] = owner
		}
		attrs, _ := json.Marshal(stored)
		return &providers.Entity{ID: testAgentID, Category: providers.EntityCategoryAgent, SystemAttributes: attrs}
	}
	external := map[string]interface{}{"id": ownerID, "idType": "email", "isLocal": false}
	verified := func(e *providers.Entity) *providers.Entity {
		var stored map[string]interface{}
		suite.Require().NoError(json.Unmarshal(e.SystemAttributes, &stored))
		stored["attributeVerification"] = ownerVerification()
		e.SystemAttributes, _ = json.Marshal(stored)
		return e
	}
	local := storedOwner(ownerID, true)
	type holdRead struct {
		hold providers.AccessRefusalReason
		err  *tidcommon.ServiceError
	}
	for name, test := range map[string]struct {
		agentID  string
		marker   string
		ownerID  string
		stored   *providers.Entity
		readErr  error
		hold     *holdRead
		want     bool
		wantCode string
	}{
		"unchanged": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: verified(stamped(marker, external)), want: true},
		"an external owner no longer verified": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: stamped(marker, external)},
		"a local owner with no hold": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: stamped(marker, local), hold: &holdRead{}, want: true},
		"a suspended local owner": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: stamped(marker, local), hold: &holdRead{hold: providers.AccessRefusalReasonSuspended}},
		"a suspended owner that does not say whether it is local": {agentID: testAgentID, marker: marker,
			ownerID: ownerID, stored: stamped(marker, map[string]interface{}{"id": ownerID}),
			hold: &holdRead{hold: providers.AccessRefusalReasonSuspended}},
		"an external owner no longer identified by email": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: verified(stamped(marker, map[string]interface{}{"id": ownerID, "idType": "uuid",
				"isLocal": false}))},
		"an expired local owner": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: stamped(marker, local), hold: &holdRead{hold: providers.AccessRefusalReasonExpired}},
		"a fault reading the hold": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: stamped(marker, local), hold: &holdRead{err: &tidcommon.InternalServerError},
			wantCode: tidcommon.InternalServerError.Code},
		"a later change": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: verified(stamped("2026-11-24T11:00:00Z", external))},
		"another owner": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: verified(stamped(marker, map[string]interface{}{"id": "other@example.com", "idType": "email",
				"isLocal": false}))},
		"no owner now": {agentID: testAgentID, marker: marker, ownerID: ownerID, stored: stamped(marker, nil)},
		"a deleted agent": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			readErr: entity.ErrEntityNotFound},
		"no marker":      {agentID: testAgentID, ownerID: ownerID},
		"no agent":       {marker: marker, ownerID: ownerID},
		"no owner given": {agentID: testAgentID, marker: marker},
		"a read fault": {agentID: testAgentID, marker: marker, ownerID: ownerID, readErr: assert.AnError,
			wantCode: tidcommon.InternalServerError.Code},
		"unreadable system attributes": {agentID: testAgentID, marker: marker, ownerID: ownerID,
			stored: &providers.Entity{ID: testAgentID, Category: providers.EntityCategoryAgent,
				SystemAttributes: json.RawMessage(`[`)}, wantCode: tidcommon.InternalServerError.Code},
	} {
		suite.Run(name, func() {
			svc, mockEntity, _, _, _ := suite.setupService()
			governance := identitygovernancemock.NewIdentityGovernanceServiceInterfaceMock(suite.T())
			svc.governance = governance
			if test.stored != nil || test.readErr != nil {
				clearMockCalls(mockEntity, "GetEntity")
				mockEntity.On("GetEntity", mock.Anything, testAgentID).Return(test.stored, test.readErr).Once()
			}
			if test.hold != nil {
				governance.EXPECT().AccessHold(mock.Anything, ownerID).Return(test.hold.hold, test.hold.err).Once()
			}

			current, svcErr := svc.IsAgentCredentialResetCurrent(context.Background(), test.agentID, test.marker,
				test.ownerID)

			suite.Equal(test.want, current)
			if test.wantCode == "" {
				suite.Nil(svcErr)
				return
			}
			suite.Require().NotNil(svcErr)
			suite.Equal(test.wantCode, svcErr.Code)
		})
	}
}
