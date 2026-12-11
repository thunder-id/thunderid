// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/ouprovidermock"
)

const agentTypeExecutionID = "flow-agent-type-1"

// The resolution is shared with the user resolver, whose suite covers the filtering and the
// none/one/many outcomes. These tests cover what is category dependent: the runtime key written,
// the category queried, and the wording of the errors raised.
type AgentTypeResolverTestSuite struct {
	suite.Suite
	mockFlowFactory       *coremock.FlowFactoryInterfaceMock
	mockEntityTypeService *entitytypemock.EntityTypeServiceInterfaceMock
	mockOUService         *ouprovidermock.OrganizationUnitProviderMock
	executor              *agentTypeResolver
}

func TestAgentTypeResolverSuite(t *testing.T) {
	suite.Run(t, new(AgentTypeResolverTestSuite))
}

func (suite *AgentTypeResolverTestSuite) SetupTest() {
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	suite.mockEntityTypeService = entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	suite.mockOUService = ouprovidermock.NewOrganizationUnitProviderMock(suite.T())

	mockExec := coremock.NewExecutorInterfaceMock(suite.T())
	mockExec.On("GetName").Return(ExecutorNameAgentTypeResolver).Maybe()
	mockExec.On("GetType").Return(providers.ExecutorTypeUtility).Maybe()
	mockExec.On("GetDefaultInputs").Return([]providers.Input{
		{Ref: "agenttype_input", Identifier: agentTypeKey, Type: providers.InputTypeSelect, Required: true},
	}).Maybe()
	mockExec.On("GetPrerequisites").Return([]providers.Input{}).Maybe()

	suite.mockFlowFactory.On("CreateExecutor", ExecutorNameAgentTypeResolver, providers.ExecutorTypeUtility,
		mock.Anything, mock.Anything, mock.Anything).Return(mockExec)

	suite.executor = newAgentTypeResolver(suite.mockFlowFactory, suite.mockEntityTypeService, suite.mockOUService)
}

func agentTypeNodeContext() *providers.NodeContext {
	return &providers.NodeContext{
		ExecutionID: agentTypeExecutionID,
		FlowType:    providers.FlowTypeAdministration,
		UserInputs:  map[string]string{},
		RuntimeData: map[string]string{},
	}
}

func (suite *AgentTypeResolverTestSuite) listReturns(types ...entitytype.EntityTypeListItem) {
	suite.mockEntityTypeService.On("GetEntityTypeList", mock.Anything, entitytype.TypeCategoryAgent,
		serverconst.MaxPageSize, 0, false).
		Return(&entitytype.EntityTypeListResponse{Types: types}, nil).Once()
}

// One candidate is no choice, so it is taken without a prompt.
func (suite *AgentTypeResolverTestSuite) TestSingleTypeResolvesWithoutPrompting() {
	suite.listReturns(entitytype.EntityTypeListItem{Handle: "default", OUID: "ou-agents"})

	resp, err := suite.executor.Execute(agentTypeNodeContext())

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("default", resp.RuntimeData[categoryTypeKey], "the shared runtime slot both categories use")
	suite.Equal(string(entitytype.TypeCategoryAgent), resp.RuntimeData[categoryNameKey])
	suite.Equal("ou-agents", resp.RuntimeData[defaultOUIDKey])
	suite.Empty(resp.Inputs)
}

// Several candidates are offered rather than narrowed, so the count is not assumed anywhere.
func (suite *AgentTypeResolverTestSuite) TestMultipleTypesArePrompted() {
	suite.listReturns(
		entitytype.EntityTypeListItem{Handle: "default", OUID: "ou-agents"},
		entitytype.EntityTypeListItem{Handle: "worker", OUID: "ou-agents"},
	)

	resp, err := suite.executor.Execute(agentTypeNodeContext())

	suite.NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Require().Len(resp.Inputs, 1)
	suite.Equal(agentTypeKey, resp.Inputs[0].Identifier)
	suite.ElementsMatch([]string{"default", "worker"}, resp.Inputs[0].Options)
	suite.Equal(resp.Inputs, resp.ForwardedData[common.ForwardedDataKeyInputs])
}

func (suite *AgentTypeResolverTestSuite) TestAgentTypePromptIncludesTheSecondPage() {
	const pageSize = serverconst.MaxPageSize
	firstPage := make([]entitytype.EntityTypeListItem, pageSize)
	for i := range firstPage {
		number := fmt.Sprintf("%03d", i+1)
		firstPage[i] = entitytype.EntityTypeListItem{Handle: "agent-" + number, OUID: "ou-" + number}
	}
	lastHandle := fmt.Sprintf("agent-%03d", pageSize+1)
	runtime := mock.MatchedBy(security.IsRuntimeContext)

	for _, flowType := range []providers.FlowType{providers.FlowTypeAdministration, providers.FlowTypeRegistration} {
		suite.Run(string(flowType), func() {
			suite.mockEntityTypeService.On("GetEntityTypeList", runtime,
				entitytype.TypeCategoryAgent, pageSize, 0, false).
				Return(&entitytype.EntityTypeListResponse{Types: firstPage, TotalResults: pageSize + 1}, nil).Once()
			suite.mockEntityTypeService.On("GetEntityTypeList", runtime,
				entitytype.TypeCategoryAgent, pageSize, pageSize, false).
				Return(&entitytype.EntityTypeListResponse{
					Types:        []entitytype.EntityTypeListItem{{Handle: lastHandle, OUID: "ou-last"}},
					TotalResults: pageSize + 1,
				}, nil).Once()
			ctx := agentTypeNodeContext()
			ctx.FlowType = flowType

			resp, err := suite.executor.Execute(ctx)

			suite.Require().NoError(err)
			suite.Require().Equal(providers.ExecUserInputRequired, resp.Status)
			suite.Require().Len(resp.Inputs, 1)
			suite.Require().Len(resp.Inputs[0].Options, pageSize+1)
			suite.Equal(lastHandle, resp.Inputs[0].Options[pageSize])
		})
	}
}

// The prompt offers the type handles as options.
func (suite *AgentTypeResolverTestSuite) TestPromptOffersHandles() {
	suite.listReturns(
		entitytype.EntityTypeListItem{Handle: "default", DisplayName: "Default Agent", OUID: "ou-agents"},
		entitytype.EntityTypeListItem{Handle: "worker", DisplayName: "Worker", OUID: "ou-agents"},
	)

	resp, err := suite.executor.Execute(agentTypeNodeContext())

	suite.NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Require().Len(resp.Inputs, 1)
	suite.Equal([]string{"default", "worker"}, resp.Inputs[0].Options)
}

// A submitted handle is written to the runtime data.
func (suite *AgentTypeResolverTestSuite) TestSubmittedHandleResolves() {
	ctx := agentTypeNodeContext()
	ctx.UserInputs = map[string]string{agentTypeKey: "worker"}
	suite.mockEntityTypeService.On("GetEntityTypeByHandle", mock.Anything, entitytype.TypeCategoryAgent, "worker").
		Return(&entitytype.EntityType{Handle: "worker", DisplayName: "Worker", OUID: "ou-agents"}, nil).Once()

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("worker", resp.RuntimeData[categoryTypeKey])
	suite.Equal(string(entitytype.TypeCategoryAgent), resp.RuntimeData[categoryNameKey])
	suite.Equal("ou-agents", resp.RuntimeData[defaultOUIDKey])
}

// The node property narrows the candidates before the count decides the outcome.
func (suite *AgentTypeResolverTestSuite) TestAllowedAgentTypesNarrowsTheChoice() {
	ctx := agentTypeNodeContext()
	ctx.NodeProperties = map[string]interface{}{
		common.NodePropertyAllowedAgentTypes: []interface{}{"default"},
	}
	suite.listReturns(
		entitytype.EntityTypeListItem{Handle: "default", OUID: "ou-agents"},
		entitytype.EntityTypeListItem{Handle: "worker", OUID: "ou-other"},
	)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status, "narrowing to one removes the prompt")
	suite.Equal("default", resp.RuntimeData[categoryTypeKey])
	suite.Equal(string(entitytype.TypeCategoryAgent), resp.RuntimeData[categoryNameKey])
	suite.Equal("ou-agents", resp.RuntimeData[defaultOUIDKey])
}

// The errors are shared across categories, so the category has to reach the rendered message.
func (suite *AgentTypeResolverTestSuite) TestErrorsNameTheAgentCategory() {
	suite.mockEntityTypeService.On("GetEntityTypeList", mock.Anything, entitytype.TypeCategoryAgent,
		serverconst.MaxPageSize, 0, false).
		Return(&entitytype.EntityTypeListResponse{Types: []entitytype.EntityTypeListItem{}}, nil).Once()

	resp, err := suite.executor.Execute(agentTypeNodeContext())

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Require().NotNil(resp.Error)
	suite.Equal(ErrNoUserTypesAvailable.Code, resp.Error.Code, "the code is shared across categories")
	suite.Equal(string(entitytype.TypeCategoryAgent), resp.Error.Error.Params["entity"],
		"the message renders as agent types, not user types")
}

// A registration flow resolves the way an administrator's flow does: from the catalog, narrowed by the
// node property, with the type's organization unit as the target.
func (suite *AgentTypeResolverTestSuite) TestRegistrationFlowResolvesFromTheNodeProperty() {
	ctx := agentTypeNodeContext()
	ctx.FlowType = providers.FlowTypeRegistration
	ctx.NodeProperties = map[string]interface{}{
		common.NodePropertyAllowedAgentTypes: []interface{}{"default"},
	}
	suite.listReturns(
		entitytype.EntityTypeListItem{Handle: "default", OUID: "ou-agents"},
		entitytype.EntityTypeListItem{Handle: "worker", OUID: "ou-other"},
	)

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("default", resp.RuntimeData[categoryTypeKey])
	suite.Equal(string(entitytype.TypeCategoryAgent), resp.RuntimeData[categoryNameKey])
	suite.Equal("ou-agents", resp.RuntimeData[defaultOUIDKey])
}

// The supported flow types are declared, so the validator rejects a node placed elsewhere.
func (suite *AgentTypeResolverTestSuite) TestSupportedFlowTypes() {
	mockFactory := coremock.NewFlowFactoryInterfaceMock(suite.T())
	mockExec := coremock.NewExecutorInterfaceMock(suite.T())
	var meta *providers.ExecutorMeta

	mockFactory.On("CreateExecutor", ExecutorNameAgentTypeResolver, providers.ExecutorTypeUtility,
		mock.Anything, mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			meta = args.Get(4).(*providers.ExecutorMeta)
		}).Return(mockExec)

	newAgentTypeResolver(mockFactory, suite.mockEntityTypeService, suite.mockOUService)

	suite.Require().NotNil(meta)
	suite.Equal([]providers.FlowType{providers.FlowTypeAdministration, providers.FlowTypeAuthentication,
		providers.FlowTypeRegistration}, meta.SupportedFlowTypes)
	suite.Require().Len(meta.SupportedProperties, 1)
	suite.Equal(common.NodePropertyAllowedAgentTypes, meta.SupportedProperties[0].Property)
}

// Any other flow type is a no-op rather than a failure, matching the user type resolver.
func (suite *AgentTypeResolverTestSuite) TestUnrelatedFlowTypeIsANoOp() {
	for _, flowType := range []providers.FlowType{
		providers.FlowTypeUserOnboarding,
		providers.FlowTypeRecovery,
		providers.FlowTypeSignOut,
	} {
		suite.Run(string(flowType), func() {
			ctx := agentTypeNodeContext()
			ctx.FlowType = flowType

			resp, err := suite.executor.Execute(ctx)

			suite.NoError(err)
			suite.Equal(providers.ExecComplete, resp.Status)
			suite.Nil(resp.Error)
			suite.Empty(resp.RuntimeData[categoryTypeKey])
			suite.Empty(resp.RuntimeData[categoryNameKey])
		})
	}
}

// Authentication is gated on the agent types the application admits, matching the user resolver.
func (suite *AgentTypeResolverTestSuite) TestAuthenticationRefusedWhenNoAgentTypesAllowed() {
	ctx := agentTypeNodeContext()
	ctx.FlowType = providers.FlowTypeAuthentication
	ctx.Application = providers.Application{}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Require().NotNil(resp.Error)
	suite.Equal(ErrAuthNotAvailableForApp.Code, resp.Error.Code)
}

// The gate passes on a non-empty list, and resolves no type: authentication types an agent that
// already exists, it does not choose one to create.
func (suite *AgentTypeResolverTestSuite) TestAuthenticationAllowedWhenAgentTypesConfigured() {
	ctx := agentTypeNodeContext()
	ctx.FlowType = providers.FlowTypeAuthentication
	ctx.Application = providers.Application{
		InboundAuthProfile: providers.InboundAuthProfile{AllowedAgentTypes: []string{"default"}},
	}

	resp, err := suite.executor.Execute(ctx)

	suite.NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Nil(resp.Error)
	suite.Empty(resp.RuntimeData[categoryTypeKey])
	suite.Empty(resp.RuntimeData[categoryNameKey])
	suite.mockEntityTypeService.AssertNotCalled(suite.T(), "GetEntityTypeList",
		mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

// An administrator may hold no agent type permission, so the types to choose from are read with the
// server's authority.
func (suite *AgentTypeResolverTestSuite) TestTypesAreReadWithServerAuthority() {
	suite.mockEntityTypeService.On("GetEntityTypeList", mock.MatchedBy(security.IsRuntimeContext),
		entitytype.TypeCategoryAgent, serverconst.MaxPageSize, 0, false).
		Return(&entitytype.EntityTypeListResponse{
			Types: []entitytype.EntityTypeListItem{{Handle: "default", OUID: "ou-agents"}},
		}, nil).Once()
	ctx := agentTypeNodeContext()
	ctx.Context = adminContext()

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.mockEntityTypeService.AssertExpectations(suite.T())
}
