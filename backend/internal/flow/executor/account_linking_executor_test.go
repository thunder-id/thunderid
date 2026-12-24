// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	authnprovidercm "github.com/thunder-id/thunderid/internal/authnprovider/common"
	authnprovidermgr "github.com/thunder-id/thunderid/internal/authnprovider/manager"
	"github.com/thunder-id/thunderid/internal/entitytype"
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/system/observability/event"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"

	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/entitytypemock"
	"github.com/thunder-id/thunderid/tests/mocks/flow/coremock"
	"github.com/thunder-id/thunderid/tests/mocks/observabilityprovidermock"
)

type AccountLinkingExecutorTestSuite struct {
	suite.Suite
	mockFlowFactory       *coremock.FlowFactoryInterfaceMock
	mockAuthnProvider     *managermock.AuthnProviderManagerMock
	mockEntityTypeService *entitytypemock.EntityTypeServiceInterfaceMock
	mockBaseExecutor      *coremock.ExecutorInterfaceMock
	executor              *accountLinkingExecutor
}

func TestAccountLinkingExecutorSuite(t *testing.T) {
	suite.Run(t, new(AccountLinkingExecutorTestSuite))
}

func (suite *AccountLinkingExecutorTestSuite) SetupTest() {
	suite.mockFlowFactory = coremock.NewFlowFactoryInterfaceMock(suite.T())
	suite.mockAuthnProvider = managermock.NewAuthnProviderManagerMock(suite.T())
	suite.mockEntityTypeService = entitytypemock.NewEntityTypeServiceInterfaceMock(suite.T())
	suite.mockBaseExecutor = coremock.NewExecutorInterfaceMock(suite.T())

	suite.mockFlowFactory.On("CreateExecutor",
		ExecutorNameAccountLinking,
		providers.ExecutorTypeUtility,
		[]providers.Input{},
		[]providers.Input{}, mock.Anything).Return(suite.mockBaseExecutor)

	suite.executor = newAccountLinkingExecutor(suite.mockFlowFactory, suite.mockAuthnProvider,
		suite.mockEntityTypeService, nil)
}

// linkingCandidateID is the account every test here matches on, and linkingOtherCandidateID the
// second account the tests with several candidates match on.
const (
	linkingCandidateID      = "user-1"
	linkingOtherCandidateID = "user-2"
)

// matchedCandidate is linkingCandidateID as ResolveLinkCandidates returns it, found on matched.
func matchedCandidate(matched map[string]string) *providers.LinkCandidates {
	return &providers.LinkCandidates{
		EntityIDs:         []string{linkingCandidateID},
		MatchedAttributes: matched,
	}
}

// verificationPending is the RuntimeData of a flow that has been through this node once, named
// linkingCandidateID, and is coming back from the verification step it asked for.
func verificationPending() map[string]string {
	return verificationPendingFor(`["` + linkingCandidateID + `"]`)
}

// verificationPendingFor is verificationPending with the candidates stored as given.
func verificationPendingFor(candidates string) map[string]string {
	return map[string]string{
		common.RuntimeKeyLinkingCandidateUserIDs:      candidates,
		common.RuntimeKeyLinkingVerificationRequested: dataValueTrue,
	}
}

// returningFromVerification is runtime as the first pass leaves it for verification: saved in the
// checkpoint with pendingAuthUser, and with the external identity cleared.
func returningFromVerification(runtime map[string]string) map[string]string {
	return returningFromVerificationAs(runtime, pendingAuthUser())
}

// returningFromVerificationAs is returningFromVerification with authUser saved in the checkpoint.
func returningFromVerificationAs(runtime map[string]string, authUser providers.AuthUser) map[string]string {
	writes := map[string]string{}
	if err := saveLinkingCheckpoint(runtime, writes, linkingCheckpoint{AuthUser: authUser}); err != nil {
		panic(err)
	}
	maps.Copy(runtime, writes)
	return runtime
}

// authUserWithToken is an AuthUser holding one provider state whose tokens are token, so tests can
// tell AuthUsers apart in mock expectations.
func authUserWithToken(token string) providers.AuthUser {
	var authUser providers.AuthUser
	if err := authUser.UnmarshalJSON([]byte(
		`{"default":{"entityReferenceToken":"` + token + `","attributeToken":"` + token + `"}}`)); err != nil {
		panic(err)
	}
	return authUser
}

// pendingAuthUser is a federated identity with no link: it reads as authenticated and resolves to
// nobody. verifiedAuthUser and otherAuthUser are whoever a verification step authenticated.
func pendingAuthUser() providers.AuthUser  { return authUserWithToken("pending") }
func verifiedAuthUser() providers.AuthUser { return authUserWithToken("verified") }
func otherAuthUser() providers.AuthUser    { return authUserWithToken("other") }

// expectEntity has GetEntityReference resolve authUser to entityID.
func (suite *AccountLinkingExecutorTestSuite) expectEntity(authUser providers.AuthUser, entityID string) {
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, authUser).
		Return(authUser, &providers.EntityReference{EntityID: entityID}, (*tidcommon.ServiceError)(nil))
}

// expectNobody has GetEntityReference answer that authUser resolves to nobody, as it does for a
// pending federated identity.
func (suite *AccountLinkingExecutorTestSuite) expectNobody(authUser providers.AuthUser) {
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, authUser).
		Return(authUser, (*providers.EntityReference)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})
}

// advance merges resp into ctx the way the engine does between nodes: RuntimeData entries are added
// or replaced, never removed, and an authenticated AuthUser replaces the one in the context. A
// forwarded action type does not outlive the hop it was raised for.
func advance(ctx *providers.NodeContext, resp *providers.ExecutorResponse) {
	if ctx.RuntimeData == nil {
		ctx.RuntimeData = map[string]string{}
	}
	maps.Copy(ctx.RuntimeData, resp.RuntimeData)
	if resp.AuthUser.IsAuthenticated() {
		ctx.AuthUser = resp.AuthUser
	}
	ctx.ForwardedData = nil
}

// assertCycleEnded checks that a settling pass cleared the verification flag and the checkpoint.
func (suite *AccountLinkingExecutorTestSuite) assertCycleEnded(resp *providers.ExecutorResponse) {
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
	assert.Contains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingVerificationRequested)
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyLinkingCheckpoint])
	assert.Contains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingCheckpoint)
}

// linkingAction is the ForwardedData a prompt leaves behind when the End-User picks one of its
// actions. An empty type stands for a pass that raised no action at all.
func linkingAction(actionType common.ActionType) map[string]interface{} {
	return map[string]interface{}{common.ForwardedDataKeyActionType: string(actionType)}
}

// A returning user whose link the authn provider already resolved: the identity is linked already,
// so there is nothing to decide and nothing to record. Nothing is matched on attributes and nothing
// is written, which the unstubbed ResolveLinkCandidates and LinkAccount assert on
// their own.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_AuthenticatedUserCompletes() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-1"},
			(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), entityStateExists, resp.RuntimeData[common.RuntimeKeyEntityState])
}

// A pending federated identity fills both sides of the AuthUser, so it looks authenticated and
// resolves to nobody. That is the "nobody yet" answer, not a failure, and matching carries on.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_PendingFederatedIdentityIsNotAuthenticated() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, (*providers.EntityReference)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return((*providers.LinkCandidates)(nil), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyEntityState)
}

// Several users already hold the identity's link, so there is nothing to link and nothing is looked
// up. The unstubbed GetEntityReference and ResolveLinkCandidates assert that on their own.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_AmbiguousIdentityCompletesWithoutMatching() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: map[string]string{common.RuntimeKeyEntityState: entityStateAmbiguous},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingVerificationRequested)
}

// Nothing matched: a brand new federated user, for provisioning to create.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_NoCandidateCompletesAsNewUser() {
	ctx := &providers.NodeContext{ExecutionID: "flow-1", FlowType: providers.FlowTypeAuthentication,
		RuntimeData: map[string]string{common.RuntimeKeyLinkingCandidateUserIDs: "stale-user"}}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return((*providers.LinkCandidates)(nil), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Contains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingCandidateUserIDs)
	assert.Empty(suite.T(), resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
}

// Candidates an earlier failed cycle left behind are cleared when a later sign-in resolves through its
// link, so provisioning does not fail that sign-in on them.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_AuthenticatedUserClearsStaleCandidates() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: map[string]string{common.RuntimeKeyLinkingCandidateUserIDs: `["user-2"]`},
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-1"},
			(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	stale, written := resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs]
	assert.True(suite.T(), written)
	assert.Empty(suite.T(), stale)
}

func (suite *AccountLinkingExecutorTestSuite) TestExecute_AmbiguousIdentityClearsStaleCandidates() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: map[string]string{
			common.RuntimeKeyEntityState:             entityStateAmbiguous,
			common.RuntimeKeyLinkingCandidateUserIDs: `["user-2"]`,
		},
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	stale, written := resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs]
	assert.True(suite.T(), written)
	assert.Empty(suite.T(), stale)
}

// Nobody authenticated at all: GetEntityReference must not be called, and being unauthenticated is
// not a failure. Not stubbing it means an unexpected call fails the test on its own.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_Unauthenticated_DoesNotCallGetEntityReference() {
	ctx := &providers.NodeContext{ExecutionID: "flow-1", FlowType: providers.FlowTypeAuthentication}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return((*providers.LinkCandidates)(nil), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.NotEqual(suite.T(), providers.ExecFailure, resp.Status)
	assert.Nil(suite.T(), resp.Error)
}

// A client error from candidate matching fails the node rather than provisioning.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_CandidateLookupFailureFails() {
	ctx := &providers.NodeContext{ExecutionID: "flow-1", FlowType: providers.FlowTypeAuthentication}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return((*providers.LinkCandidates)(nil), &tidcommon.ServiceError{
			Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1009"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrFailedToIdentifyEntity.Code, resp.Error.Code)
}

// A candidate nobody has proved yet: go incomplete so the node forwards to what the flow author
// wired on onIncomplete, publishing the matched values for the prompt. A match
// is never promoted on its own.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_UnprovenCandidateRequestsVerification() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
	}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(matchedCandidate(map[string]string{"email": "jane@example.com"}), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.JSONEq(suite.T(), `["user-1"]`, resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
	assert.JSONEq(suite.T(), `[{"label":"email","value":"jane@example.com"}]`,
		resp.AdditionalData[common.DataLinkingPromptDetails])
	assert.Equal(suite.T(), map[string]string{common.RuntimeKeyFederatedLoginCompleted: ""},
		resp.SharedRuntimeData)
}

// Attributes naming different accounts send them all to verification. The prompt shows the values
// that matched and nothing about how many accounts they matched. Each label is the display name of
// the first candidate type that names the attribute.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_SeveralCandidatesRequestVerification() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
	}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(&providers.LinkCandidates{
			EntityIDs:         []string{linkingCandidateID, linkingOtherCandidateID},
			EntityTypes:       []string{"customer", "employee"},
			MatchedAttributes: map[string]string{"email": "jane@example.com", "username": "jane"},
		}, (*tidcommon.ServiceError)(nil))
	suite.expectDisplayNames("customer", entitytype.AttributeInfo{Attribute: "email", DisplayName: "Email"})
	suite.expectDisplayNames("employee",
		entitytype.AttributeInfo{Attribute: "email", DisplayName: "Work email"},
		entitytype.AttributeInfo{Attribute: "username", DisplayName: "Username"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.JSONEq(suite.T(), `["user-1","user-2"]`, resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
	assert.JSONEq(suite.T(),
		`[{"label":"Email","value":"jane@example.com"},{"label":"Username","value":"jane"}]`,
		resp.AdditionalData[common.DataLinkingPromptDetails])
}

// A connection matching on more than one attribute publishes a row for each, ordered by attribute
// name, since the matched values arrive as a map. An attribute the schema gives no display name is
// labeled by its name.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_PublishesEveryMatchedAttributeInOrder() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
	}
	candidates := matchedCandidate(map[string]string{"mobile_number": "+1555", "email": "jane@example.com"})
	candidates.EntityTypes = []string{"customer"}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(candidates, (*tidcommon.ServiceError)(nil))
	suite.expectDisplayNames("customer",
		entitytype.AttributeInfo{Attribute: "email", DisplayName: "Email"},
		entitytype.AttributeInfo{Attribute: "mobile_number"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(),
		`[{"label":"Email","value":"jane@example.com"},{"label":"mobile_number","value":"+1555"}]`,
		resp.AdditionalData[common.DataLinkingPromptDetails])
}

// A user type whose schema cannot be read leaves the labels to the attribute names rather than
// failing the sign-in.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_UnreadableSchemaLabelsByAttributeName() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
	}
	candidates := matchedCandidate(map[string]string{"email": "jane@example.com"})
	candidates.EntityTypes = []string{"customer"}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(candidates, (*tidcommon.ServiceError)(nil))
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryUser, "customer",
		entitytype.AttributeFilter{AllowNonCredential: true}).
		Return(nil, &tidcommon.InternalServerError)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.JSONEq(suite.T(), `[{"label":"email","value":"jane@example.com"}]`,
		resp.AdditionalData[common.DataLinkingPromptDetails])
}

// expectDisplayNames makes the user type entityType's schema hold attrs.
func (suite *AccountLinkingExecutorTestSuite) expectDisplayNames(entityType string,
	attrs ...entitytype.AttributeInfo) {
	suite.mockEntityTypeService.On("GetAttributes", mock.Anything, entitytype.TypeCategoryUser, entityType,
		entitytype.AttributeFilter{AllowNonCredential: true}).
		Return(attrs, (*tidcommon.ServiceError)(nil))
}

// The checkpoint always restores the federated identity, so a verified candidate with none to link
// is an internal error rather than a sign-in that completes with no link recorded.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedWithoutFederatedIdentityErrors() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(verificationPending()),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: "user-1"},
			(*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
}

// Re-entry after a verification step that authenticated somebody else. Federated links are indexed
// by connection alone, so an offered federated branch proves an account at that connection, not
// which one. Picking the wrong account is the End-User's to retry: the prompt is offered again with
// the AuthUser put back to the pending identity, and the cycle stays armed.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_ReEntryByAnotherAccountRetries() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    otherAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.expectEntity(otherAuthUser(), "user-2")
	suite.expectNobody(pendingAuthUser())

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), ErrNonCandidateVerified.Code, resp.Error.Code)
	assert.Equal(suite.T(), pendingAuthUser(), resp.AuthUser)
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyExternalIdentity])
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingVerificationRequested)
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingCheckpoint)
	assert.NotEmpty(suite.T(), ctx.RuntimeData[common.RuntimeKeyLinkingCheckpoint])
	assert.Equal(suite.T(), dataValueTrue, ctx.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
}

// The saved AuthUser is handed back only when it is the pending identity: one the engine would not
// adopt leaves the account that verified signed in, and one that names an entity would sign the flow
// in as somebody. Each ends the cycle with a failure.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_UnrestorableSavedAuthUserFails() {
	for name, tc := range map[string]struct {
		saved  providers.AuthUser
		lookup *providers.EntityReference
		svcErr *tidcommon.ServiceError
	}{
		"not authenticated": {saved: providers.AuthUser{}},
		"names an entity":   {saved: pendingAuthUser(), lookup: &providers.EntityReference{EntityID: "user-9"}},
	} {
		suite.Run(name, func() {
			mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
			executor := newAccountLinkingExecutor(suite.mockFlowFactory, mockAuthnProvider,
				suite.mockEntityTypeService, nil)
			ctx := &providers.NodeContext{
				ExecutionID: "flow-1",
				FlowType:    providers.FlowTypeAuthentication,
				AuthUser:    otherAuthUser(),
				RuntimeData: returningFromVerificationAs(withFederatedIdentity(verificationPending()), tc.saved),
			}
			mockAuthnProvider.On("GetEntityReference", mock.Anything, otherAuthUser()).
				Return(otherAuthUser(), &providers.EntityReference{EntityID: "user-2"},
					(*tidcommon.ServiceError)(nil))
			if tc.saved.IsAuthenticated() {
				mockAuthnProvider.On("GetEntityReference", mock.Anything, tc.saved).
					Return(tc.saved, tc.lookup, tc.svcErr)
			}

			resp, err := executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			assert.Equal(suite.T(), ErrNonCandidateVerified.Code, resp.Error.Code)
			assert.Equal(suite.T(), otherAuthUser(), resp.AuthUser)
			suite.assertCycleEnded(resp)
			assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingCandidateUserIDs)
		})
	}
}

// A server error while resolving who authenticated, or while matching candidates, is an internal
// error rather than "nobody authenticated" or a failed match.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_ServerErrorIsReturned() {
	for name, tc := range map[string]struct {
		runtimeData func() map[string]string
		stub        func(m *managermock.AuthnProviderManagerMock)
	}{
		"first pass entity lookup": {
			runtimeData: func() map[string]string { return nil },
			stub: func(m *managermock.AuthnProviderManagerMock) {
				m.On("GetEntityReference", mock.Anything, pendingAuthUser()).
					Return(pendingAuthUser(), (*providers.EntityReference)(nil), &tidcommon.InternalServerError)
			},
		},
		"candidate matching": {
			runtimeData: func() map[string]string { return nil },
			stub: func(m *managermock.AuthnProviderManagerMock) {
				m.On("GetEntityReference", mock.Anything, pendingAuthUser()).
					Return(pendingAuthUser(), (*providers.EntityReference)(nil), &tidcommon.ServiceError{
						Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})
				m.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
					Return((*providers.LinkCandidates)(nil), &tidcommon.InternalServerError)
			},
		},
		"settling pass entity lookup": {
			runtimeData: func() map[string]string {
				return returningFromVerification(withFederatedIdentity(verificationPending()))
			},
			stub: func(m *managermock.AuthnProviderManagerMock) {
				m.On("GetEntityReference", mock.Anything, pendingAuthUser()).
					Return(pendingAuthUser(), (*providers.EntityReference)(nil), &tidcommon.InternalServerError)
			},
		},
		"saved AuthUser lookup": {
			runtimeData: func() map[string]string {
				return returningFromVerificationAs(withFederatedIdentity(verificationPending()), otherAuthUser())
			},
			stub: func(m *managermock.AuthnProviderManagerMock) {
				m.On("GetEntityReference", mock.Anything, pendingAuthUser()).
					Return(pendingAuthUser(), &providers.EntityReference{EntityID: "user-2"},
						(*tidcommon.ServiceError)(nil))
				m.On("GetEntityReference", mock.Anything, otherAuthUser()).
					Return(otherAuthUser(), (*providers.EntityReference)(nil), &tidcommon.InternalServerError)
			},
		},
	} {
		suite.Run(name, func() {
			mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
			executor := newAccountLinkingExecutor(suite.mockFlowFactory, mockAuthnProvider,
				suite.mockEntityTypeService, nil)
			tc.stub(mockAuthnProvider)
			ctx := &providers.NodeContext{
				ExecutionID: "flow-1",
				FlowType:    providers.FlowTypeAuthentication,
				AuthUser:    pendingAuthUser(),
				RuntimeData: tc.runtimeData(),
			}

			resp, err := executor.Execute(ctx)

			assert.Error(suite.T(), err)
			assert.Nil(suite.T(), resp)
		})
	}
}

// With several candidates, whichever one the End-User verifies is the one linked.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedByAnyCandidate_IsLinked() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(
			verificationPendingFor(`["` + linkingCandidateID + `","` + linkingOtherCandidateID + `"]`))),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingOtherCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.mockAuthnProvider.On("LinkAccount", mock.Anything, mock.Anything, linkingIdpID, linkingSub).
		Return((*tidcommon.ServiceError)(nil))
	suite.expectSyncWith(nil, linkingOtherCandidateID, mock.Anything)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), entityStateExists, resp.RuntimeData[common.RuntimeKeyEntityState])
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// An account outside the list is not linked however many candidates there are, and neither is one
// checked against a list that does not decode: nothing in it can be matched. A federated login with
// no local user, completed in verification here or in a called flow, names no candidate either. All
// get the retry, which clears the federated login mark for the next attempt.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_ReEntryByNonCandidateRetries() {
	several := `["` + linkingCandidateID + `","` + linkingOtherCandidateID + `"]`
	for name, tc := range map[string]struct {
		candidates string
		// entityID is who the verified AuthUser resolves to, "" for nobody.
		entityID          string
		sharedRuntimeData map[string]string
	}{
		"several":   {candidates: several, entityID: "user-3"},
		"malformed": {candidates: linkingCandidateID, entityID: linkingCandidateID},
		"federated account with no local user": {
			candidates:        several,
			sharedRuntimeData: map[string]string{common.RuntimeKeyFederatedLoginCompleted: dataValueTrue},
		},
	} {
		suite.Run(name, func() {
			mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
			executor := newAccountLinkingExecutor(suite.mockFlowFactory, mockAuthnProvider,
				suite.mockEntityTypeService, nil)
			runtime := returningFromVerification(withFederatedIdentity(verificationPendingFor(tc.candidates)))
			ctx := &providers.NodeContext{
				ExecutionID:       "flow-1",
				FlowType:          providers.FlowTypeAuthentication,
				AuthUser:          otherAuthUser(),
				RuntimeData:       runtime,
				SharedRuntimeData: tc.sharedRuntimeData,
			}
			if tc.entityID == "" {
				mockAuthnProvider.On("GetEntityReference", mock.Anything, otherAuthUser()).
					Return(otherAuthUser(), (*providers.EntityReference)(nil), &tidcommon.ServiceError{
						Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})
			} else {
				mockAuthnProvider.On("GetEntityReference", mock.Anything, otherAuthUser()).
					Return(otherAuthUser(), &providers.EntityReference{EntityID: tc.entityID},
						(*tidcommon.ServiceError)(nil))
			}
			mockAuthnProvider.On("GetEntityReference", mock.Anything, pendingAuthUser()).
				Return(pendingAuthUser(), (*providers.EntityReference)(nil), &tidcommon.ServiceError{
					Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})

			resp, err := executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
			assert.Equal(suite.T(), ErrNonCandidateVerified.Code, resp.Error.Code)
			assert.Equal(suite.T(), pendingAuthUser(), resp.AuthUser)
			assert.Equal(suite.T(), map[string]string{common.RuntimeKeyFederatedLoginCompleted: ""},
				resp.SharedRuntimeData)
		})
	}
}

// Re-entry with nobody authenticated must fail. The engine has no visited-node tracking and no step
// cap, so going incomplete a second time would loop forever. An AuthUser that resolves to nobody
// without a federated login completed in verification is nobody too, even when a step on the way
// rewrote its state, as fetching its attributes does.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_ReEntryWithoutAuthenticationFails() {
	for name, authUser := range map[string]providers.AuthUser{
		"nobody authenticated":                         {},
		"rewritten AuthUser without a federated login": otherAuthUser(),
	} {
		suite.Run(name, func() {
			mockAuthnProvider := managermock.NewAuthnProviderManagerMock(suite.T())
			executor := newAccountLinkingExecutor(suite.mockFlowFactory, mockAuthnProvider,
				suite.mockEntityTypeService, nil)
			ctx := &providers.NodeContext{
				ExecutionID:       "flow-1",
				FlowType:          providers.FlowTypeAuthentication,
				AuthUser:          authUser,
				RuntimeData:       returningFromVerification(verificationPending()),
				SharedRuntimeData: map[string]string{common.RuntimeKeyFederatedLoginCompleted: ""},
			}
			if authUser.IsAuthenticated() {
				mockAuthnProvider.On("GetEntityReference", mock.Anything, authUser).
					Return(authUser, (*providers.EntityReference)(nil), &tidcommon.ServiceError{
						Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1007"})
			}

			resp, err := executor.Execute(ctx)

			assert.NoError(suite.T(), err)
			assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
			assert.Equal(suite.T(), ErrVerificationNotCompleted.Code, resp.Error.Code)
			assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingCandidateUserIDs)
			suite.assertCycleEnded(resp)
		})
	}
}

// The first pass into the node raises no action, so it must still request one rather than read an
// absent type as a decision either way.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_NoDecisionRequestsPrompt() {
	ctx := &providers.NodeContext{
		ExecutionID:   "flow-1",
		FlowType:      providers.FlowTypeAuthentication,
		ForwardedData: linkingAction(""),
	}
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(matchedCandidate(map[string]string{"email": "jane@example.com"}), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
}

// Refusal drops the candidate and continues as a new user: the End-User has answered "that is not
// me", and provisioning decides from there. Clearing the candidate is what lets it, since a
// candidate nobody settled is what provisioning refuses to provision over. This is the skip, and it
// is the button itself, not a value collected from a field.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_RefusedContinuesAsNewUser() {
	ctx := &providers.NodeContext{
		ExecutionID:   "flow-1",
		FlowType:      providers.FlowTypeAuthentication,
		ForwardedData: linkingAction(common.ActionTypeReject),
		RuntimeData:   returningFromVerification(verificationPending()),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyEntityState)
	suite.assertCycleEnded(resp)
}

// The confirm action points at the verification step, so a confirm type arriving here proves
// nothing: a flow that wires it back at this node instead must not link the account on the say-so
// alone.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_ConfirmAloneDoesNotLink() {
	ctx := &providers.NodeContext{
		ExecutionID:   "flow-1",
		FlowType:      providers.FlowTypeAuthentication,
		ForwardedData: linkingAction(common.ActionTypeConfirm),
		RuntimeData:   returningFromVerification(verificationPending()),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrVerificationNotCompleted.Code, resp.Error.Code)
}

// --- recording the link ---

const (
	linkingIdpID = "idp-a"
	linkingSub   = "sub-1"
)

// withFederatedIdentity adds the identity being linked to a case's RuntimeData, the way the
// federated auth executors set it. Cases without it link nothing, which is every case above.
func withFederatedIdentity(runtime map[string]string) map[string]string {
	if runtime == nil {
		runtime = map[string]string{}
	}
	runtime[common.RuntimeKeyExternalIdentity] = externalIdentityEntry(linkingIdpID, linkingSub,
		map[string]interface{}{claimSub: linkingSub})
	return runtime
}

func (suite *AccountLinkingExecutorTestSuite) expectLink(err *tidcommon.ServiceError) {
	suite.mockAuthnProvider.On("LinkAccount", mock.Anything, mock.Anything,
		linkingIdpID, linkingSub).Return(err)
	if err == nil {
		suite.expectSync(nil)
	}
}

// expectSync expects the linked account to be signed in once its link is written, which runs the
// deferred sync of the federated sign-in.
func (suite *AccountLinkingExecutorTestSuite) expectSync(err *tidcommon.ServiceError) {
	suite.expectSyncWith(err, linkingCandidateID, mock.Anything)
}

// expectSyncWith is expectSync for entityID, with the AuthUser the sign-in is given matched by base.
func (suite *AccountLinkingExecutorTestSuite) expectSyncWith(err *tidcommon.ServiceError, entityID string,
	base interface{}) {
	claims := providers.AuthenticatedClaims{authnprovidercm.ClaimSessionValues: &authnprovidercm.SessionValues{
		RoleIDs: []string{"session-role"},
	}}
	if err != nil {
		claims = nil
	}
	suite.mockAuthnProvider.On("AuthenticateUser", mock.Anything, mock.Anything,
		mock.MatchedBy(func(credentials map[string]interface{}) bool {
			return credentials[authnprovidercm.CredentialTypeProvisionedEntityID] == entityID
		}), mock.Anything, mock.Anything, base).Return(verifiedAuthUser(), claims, err)
}

// Signing in the linked account writes what the sync keeps to the session into runtime data.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedLink_SyncsTheAccount() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.expectLink(nil)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
	suite.Equal("session-role", resp.RuntimeData[common.RuntimeKeySessionRoleIDs])
	suite.NotContains(resp.RuntimeData, authnprovidercm.ClaimSessionValues)
}

// A verification through another federated connection replaces the provider's pending identity with
// its own sign-in's. The deferred sync gets the token of the sign-in being linked back, so that sign-in is
// synced.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedLink_KeepsTheLinkedSignInPending() {
	withPending := func(authUser providers.AuthUser, sub string) providers.AuthUser {
		state, _ := authUser.StateFor("default")
		state.PendingIdentity = &providers.FederatedIdentity{IdpID: linkingIdpID, Sub: sub}
		authUser.SetStateFor("default", state)
		return authUser
	}
	verification := withPending(authenticatedAuthUser(), "verification-sign-in")
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    verification,
		RuntimeData: returningFromVerificationAs(withFederatedIdentity(verificationPending()),
			withPending(pendingAuthUser(), "linked-sign-in")),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(verification, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.mockAuthnProvider.On("LinkAccount", mock.Anything, mock.Anything, linkingIdpID, linkingSub).
		Return((*tidcommon.ServiceError)(nil))
	suite.expectSyncWith(nil, linkingCandidateID, mock.MatchedBy(func(base providers.AuthUser) bool {
		state, ok := base.StateFor("default")
		return ok && state.PendingIdentity != nil && state.PendingIdentity.Sub == "linked-sign-in" &&
			state.EntityReferenceToken != nil
	}))

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecComplete, resp.Status)
}

// A rejected sync keeps the written link and fails the step with the sync error.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedLink_SyncRejected() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.mockAuthnProvider.On("LinkAccount", mock.Anything, mock.Anything, linkingIdpID, linkingSub).
		Return((*tidcommon.ServiceError)(nil))
	suite.expectSync(&authnprovidermgr.ErrorFederatedSyncFailed)

	resp, err := suite.executor.Execute(ctx)

	suite.Require().NoError(err)
	suite.Equal(providers.ExecFailure, resp.Status)
	suite.Equal(ErrFederatedUserSyncFailed.Code, resp.Error.Code)
}

// A server error while signing in the linked account fails the flow.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedLink_SyncServerError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.mockAuthnProvider.On("LinkAccount", mock.Anything, mock.Anything, linkingIdpID, linkingSub).
		Return((*tidcommon.ServiceError)(nil))
	suite.expectSync(&tidcommon.InternalServerError)

	_, err := suite.executor.Execute(ctx)

	suite.Error(err)
}

// The candidate that proved itself is linked on the pass that settles the verification.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedByTheCandidate_IsLinked() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.expectLink(nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyAllowRegistrationWithExistingUser)
	suite.assertCycleEnded(resp)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// In registration a verified link lets provisioning complete as the linked account, which it would
// otherwise reject as an existing user.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_VerifiedInRegistration_AllowsExistingUser() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeRegistration,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.expectLink(nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyAllowRegistrationWithExistingUser])
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// A write the provider rejects fails the node. Completing would sign the user in with nothing
// recorded, and the next sign-in would resolve nobody and provision a duplicate. The rejection is
// permanent, so the cycle ends, and the candidates stay for provisioning to refuse on.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_LinkWriteRejectedFails() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    verifiedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
	suite.expectLink(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1012"})

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecFailure, resp.Status)
	assert.Equal(suite.T(), ErrLinkingWriteFailed.Code, resp.Error.Code)
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyEntityState)
	assert.NotContains(suite.T(), resp.RuntimeData, common.RuntimeKeyLinkingCandidateUserIDs)
	suite.assertCycleEnded(resp)
}

// A server error on the write is not the End-User's to act on, so it ends the flow with an internal
// error rather than a failure the flow could route.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_LinkWriteServerErrorIsAnError() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    verifiedAuthUser(),
		RuntimeData: returningFromVerification(withFederatedIdentity(verificationPending())),
	}
	suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
	suite.expectLink(&tidcommon.InternalServerError)

	resp, err := suite.executor.Execute(ctx)

	assert.Error(suite.T(), err)
	assert.Nil(suite.T(), resp)
}

// --- the checkpoint ---

// Asking for verification saves RuntimeData, the candidates included, and the pending AuthUser, and
// clears the external identity, so no claim fills a verification input and a federated verification
// step finds no earlier subject to be compared with.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_RequestingVerificationSavesCheckpoint() {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    pendingAuthUser(),
		RuntimeData: withFederatedIdentity(map[string]string{"applicationId": "app-1"}),
	}
	suite.expectNobody(pendingAuthUser())
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(matchedCandidate(map[string]string{"email": "jane@example.com"}), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), "", resp.RuntimeData[common.RuntimeKeyExternalIdentity])

	var saved linkingCheckpoint
	assert.NoError(suite.T(), json.Unmarshal([]byte(resp.RuntimeData[common.RuntimeKeyLinkingCheckpoint]), &saved))
	assert.Equal(suite.T(), ctx.RuntimeData[common.RuntimeKeyExternalIdentity],
		saved.RuntimeData[common.RuntimeKeyExternalIdentity])
	assert.Equal(suite.T(), "app-1", saved.RuntimeData["applicationId"])
	assert.JSONEq(suite.T(), `["user-1"]`, saved.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
	assert.Equal(suite.T(), dataValueTrue, saved.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
	assert.Equal(suite.T(), pendingAuthUser(), saved.AuthUser)
	assert.JSONEq(suite.T(), `[{"label":"email","value":"jane@example.com"}]`, saved.PromptDetails)
}

// Verification steps in this frame leave entries behind, including the entry a federated
// verification step publishes. The restore removes them and brings the original identity back
// before the link is written, so the identity linked is the one that started the flow.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_RestoresCheckpointBeforeSettling() {
	runtime := returningFromVerification(withFederatedIdentity(verificationPending()))
	runtime[userAttributeUserID] = linkingCandidateID
	runtime[common.RuntimeKeySelectedAuthClass] = "password"
	runtime[common.RuntimeKeyExternalIdentity] = externalIdentityEntry("idp-verifier", "sub-verifier",
		map[string]interface{}{claimSub: "sub-verifier"})
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    authenticatedAuthUser(),
		RuntimeData: runtime,
	}
	suite.mockAuthnProvider.On("GetEntityReference", mock.Anything, mock.Anything).
		Return(providers.AuthUser{}, &providers.EntityReference{EntityID: linkingCandidateID},
			(*tidcommon.ServiceError)(nil))
	suite.expectLink(nil)

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.NotEmpty(suite.T(), ctx.RuntimeData[common.RuntimeKeyLinkingCheckpoint])
	delete(ctx.RuntimeData, common.RuntimeKeyLinkingCheckpoint)
	assert.Equal(suite.T(), withFederatedIdentity(verificationPending()), ctx.RuntimeData)
	suite.mockAuthnProvider.AssertExpectations(suite.T())
}

// A refusal also restores the checkpoint, so provisioning links the identity that started the flow.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_RefusalRestoresExternalIdentity() {
	ctx := &providers.NodeContext{
		ExecutionID:   "flow-1",
		FlowType:      providers.FlowTypeAuthentication,
		ForwardedData: linkingAction(common.ActionTypeReject),
		RuntimeData:   returningFromVerification(withFederatedIdentity(verificationPending())),
	}

	resp, err := suite.executor.Execute(ctx)

	assert.NoError(suite.T(), err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), withFederatedIdentity(nil)[common.RuntimeKeyExternalIdentity],
		ctx.RuntimeData[common.RuntimeKeyExternalIdentity])
	suite.assertCycleEnded(resp)
}

// A pass that asked for verification always saved a checkpoint, so one that is missing or does not
// decode is a fault, and nothing is settled on it.
func (suite *AccountLinkingExecutorTestSuite) TestExecute_MissingCheckpointIsAnError() {
	for name, runtime := range map[string]map[string]string{
		"missing":         verificationPending(),
		"malformed":       {common.RuntimeKeyLinkingCheckpoint: "{"},
		"no runtime data": {common.RuntimeKeyLinkingCheckpoint: `{"applicationId":"app-1"}`},
	} {
		suite.Run(name, func() {
			runtime[common.RuntimeKeyLinkingVerificationRequested] = dataValueTrue
			ctx := &providers.NodeContext{
				ExecutionID: "flow-1",
				FlowType:    providers.FlowTypeAuthentication,
				AuthUser:    authenticatedAuthUser(),
				RuntimeData: runtime,
			}

			resp, err := suite.executor.Execute(ctx)

			assert.Error(suite.T(), err)
			assert.Nil(suite.T(), resp)
		})
	}
}

// --- the verification cycle across passes ---

// firstPass runs the node on a pending federated identity that matches linkingCandidateID, and
// merges what it asked for, as the engine does before the prompt.
func (suite *AccountLinkingExecutorTestSuite) firstPass() *providers.NodeContext {
	ctx := &providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
		AuthUser:    pendingAuthUser(),
		RuntimeData: withFederatedIdentity(map[string]string{"applicationId": "app-1"}),
		UserInputs:  map[string]string{"locale": "en"},
	}
	suite.expectNobody(pendingAuthUser())
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(matchedCandidate(map[string]string{"email": "jane@example.com"}), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	suite.Require().Equal(providers.ExecUserInputRequired, resp.Status)
	advance(ctx, resp)
	return ctx
}

// verifyAs stands in for verification steps that authenticated authUser, collected an identifier
// and left an entry behind.
func verifyAs(ctx *providers.NodeContext, authUser providers.AuthUser) {
	ctx.AuthUser = authUser
	ctx.UserInputs["username"] = "typed-during-verification"
	ctx.RuntimeData[userAttributeUserID] = "resolved-by-a-step"
}

// assertSettledClean checks RuntimeData after a cycle ended: the original identity is back, and
// nothing a verification step or a retry wrote survived.
func (suite *AccountLinkingExecutorTestSuite) assertSettledClean(ctx *providers.NodeContext) {
	assert.Equal(suite.T(), withFederatedIdentity(nil)[common.RuntimeKeyExternalIdentity],
		ctx.RuntimeData[common.RuntimeKeyExternalIdentity])
	assert.Equal(suite.T(), "", ctx.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
	assert.Equal(suite.T(), "", ctx.RuntimeData[common.RuntimeKeyLinkingCheckpoint])
	assert.NotContains(suite.T(), ctx.RuntimeData, userAttributeUserID)
	assert.NotContains(suite.T(), ctx.RuntimeData, "failureReasonJSON")
}

// The wrong account verifies twice, then the candidate does. Each retry starts from the pending
// identity, and the candidate is linked with the identity that started the flow.
func (suite *AccountLinkingExecutorTestSuite) TestCycle_WrongAccountThenCandidateLinks() {
	ctx := suite.firstPass()
	suite.expectEntity(otherAuthUser(), "user-2")
	suite.expectEntity(verifiedAuthUser(), linkingCandidateID)

	for range 2 {
		verifyAs(ctx, otherAuthUser())
		resp, err := suite.executor.Execute(ctx)
		suite.Require().NoError(err)
		assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
		assert.Equal(suite.T(), ErrNonCandidateVerified.Code, resp.Error.Code)
		advance(ctx, resp)
		ctx.RuntimeData["failureReasonJSON"] = `{"code":"FET-1093"}`

		assert.Equal(suite.T(), pendingAuthUser(), ctx.AuthUser)
		assert.Equal(suite.T(), map[string]string{"locale": "en"}, ctx.UserInputs,
			"the identifier the attempt collected must not fill the retry")
		assert.JSONEq(suite.T(), `[{"label":"email","value":"jane@example.com"}]`,
			resp.AdditionalData[common.DataLinkingPromptDetails])
		assert.Equal(suite.T(), "", ctx.RuntimeData[common.RuntimeKeyExternalIdentity])
		assert.Equal(suite.T(), dataValueTrue, ctx.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
	}

	verifyAs(ctx, verifiedAuthUser())
	suite.expectLink(nil)
	resp, err := suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	advance(ctx, resp)

	suite.assertSettledClean(ctx)
	assert.Equal(suite.T(), "", ctx.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
	assert.Equal(suite.T(), entityStateExists, ctx.RuntimeData[common.RuntimeKeyEntityState])
	suite.mockAuthnProvider.AssertNumberOfCalls(suite.T(), "LinkAccount", 1)
}

// A refusal after the wrong account verified continues as a new user, not signed in as that account.
func (suite *AccountLinkingExecutorTestSuite) TestCycle_WrongAccountThenRefusalContinuesAsNewUser() {
	ctx := suite.firstPass()
	suite.expectEntity(otherAuthUser(), "user-2")

	verifyAs(ctx, otherAuthUser())
	resp, err := suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	advance(ctx, resp)

	ctx.ForwardedData = linkingAction(common.ActionTypeReject)
	resp, err = suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	advance(ctx, resp)

	assert.Equal(suite.T(), pendingAuthUser(), ctx.AuthUser)
	suite.assertSettledClean(ctx)
	assert.Equal(suite.T(), "", ctx.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])
}

// After a rejected write the cycle has ended and the candidates stay. A later linking node starts a
// first pass rather than failing on a missing checkpoint.
func (suite *AccountLinkingExecutorTestSuite) TestCycle_RejectedWriteThenLaterLinkingNode() {
	ctx := suite.firstPass()
	suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
	suite.expectLink(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1012"})

	verifyAs(ctx, verifiedAuthUser())
	resp, err := suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	assert.Equal(suite.T(), ErrLinkingWriteFailed.Code, resp.Error.Code)
	advance(ctx, resp)
	suite.assertSettledClean(ctx)
	assert.JSONEq(suite.T(), `["user-1"]`, ctx.RuntimeData[common.RuntimeKeyLinkingCandidateUserIDs])

	resp, err = suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
}

// After a link, a later linking node finds the account authenticated and completes.
func (suite *AccountLinkingExecutorTestSuite) TestCycle_LinkedThenLaterLinkingNode() {
	ctx := suite.firstPass()
	suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
	suite.expectLink(nil)

	verifyAs(ctx, verifiedAuthUser())
	resp, err := suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	advance(ctx, resp)

	resp, err = suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecComplete, resp.Status)
	assert.Equal(suite.T(), entityStateExists, resp.RuntimeData[common.RuntimeKeyEntityState])
	suite.mockAuthnProvider.AssertNumberOfCalls(suite.T(), "LinkAccount", 1)
}

// After a refusal, a later linking node matches again and asks for verification afresh.
func (suite *AccountLinkingExecutorTestSuite) TestCycle_RefusedThenLaterLinkingNodePromptsAgain() {
	ctx := suite.firstPass()

	ctx.ForwardedData = linkingAction(common.ActionTypeReject)
	resp, err := suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	advance(ctx, resp)

	resp, err = suite.executor.Execute(ctx)
	suite.Require().NoError(err)
	assert.Equal(suite.T(), providers.ExecUserInputRequired, resp.Status)
	assert.Equal(suite.T(), dataValueTrue, resp.RuntimeData[common.RuntimeKeyLinkingVerificationRequested])
	assert.NotEmpty(suite.T(), resp.RuntimeData[common.RuntimeKeyLinkingCheckpoint])
}

// --- linking events ---

// publishingExecutor is the suite's executor with its events landing in the returned slice.
func (suite *AccountLinkingExecutorTestSuite) publishingExecutor() *[]*providers.Event {
	published := []*providers.Event{}
	obs := observabilityprovidermock.NewObservabilityProviderMock(suite.T())
	obs.EXPECT().IsEnabled().Return(true).Maybe()
	obs.EXPECT().PublishEvent(mock.Anything, mock.Anything).
		Run(func(_ context.Context, evt *providers.Event) { published = append(published, evt) }).Maybe()
	suite.executor.observability = obs
	return &published
}

func (suite *AccountLinkingExecutorTestSuite) TestExecute_PublishesHowVerificationSettled() {
	cases := []struct {
		name       string
		authUser   providers.AuthUser
		action     common.ActionType
		shared     map[string]string
		stub       func()
		wantType   providers.EventType
		wantStatus string
		wantEntity string
		wantError  string
		wantErr    bool
	}{
		{
			name:     "linked",
			authUser: verifiedAuthUser(),
			stub: func() {
				suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
				suite.expectLink(nil)
			},
			wantType: event.EventTypeAccountLinked, wantStatus: providers.StatusSuccess,
			wantEntity: linkingCandidateID,
		},
		{
			name:     "refused",
			action:   common.ActionTypeReject,
			stub:     func() {},
			wantType: event.EventTypeAccountLinkRejected, wantStatus: providers.StatusSuccess,
		},
		{
			name:     "nobody authenticated",
			stub:     func() {},
			wantType: event.EventTypeAccountLinkFailed, wantStatus: providers.StatusFailure,
			wantError: ErrVerificationNotCompleted.Code,
		},
		{
			name:     "not a candidate",
			authUser: otherAuthUser(),
			stub: func() {
				suite.expectEntity(otherAuthUser(), "user-3")
				suite.expectNobody(pendingAuthUser())
			},
			wantType: event.EventTypeAccountLinkFailed, wantStatus: providers.StatusFailure,
			wantEntity: "user-3", wantError: ErrNonCandidateVerified.Code,
		},
		{
			name:     "federated account with no local user",
			authUser: otherAuthUser(),
			shared:   map[string]string{common.RuntimeKeyFederatedLoginCompleted: dataValueTrue},
			stub: func() {
				suite.expectNobody(otherAuthUser())
				suite.expectNobody(pendingAuthUser())
			},
			wantType: event.EventTypeAccountLinkFailed, wantStatus: providers.StatusFailure,
			wantError: ErrNonCandidateVerified.Code,
		},
		{
			name:     "write rejected",
			authUser: verifiedAuthUser(),
			stub: func() {
				suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
				suite.expectLink(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "AUTHN-MGR-1012"})
			},
			wantType: event.EventTypeAccountLinkFailed, wantStatus: providers.StatusFailure,
			wantEntity: linkingCandidateID, wantError: ErrLinkingWriteFailed.Code,
		},
		{
			name:     "write failed",
			authUser: verifiedAuthUser(),
			stub: func() {
				suite.expectEntity(verifiedAuthUser(), linkingCandidateID)
				suite.expectLink(&tidcommon.InternalServerError)
			},
			wantType: event.EventTypeAccountLinkFailed, wantStatus: providers.StatusFailure,
			wantEntity: linkingCandidateID, wantError: tidcommon.InternalServerError.Code, wantErr: true,
		},
	}
	for _, tc := range cases {
		suite.Run(tc.name, func() {
			suite.SetupTest()
			published := suite.publishingExecutor()
			tc.stub()
			ctx := &providers.NodeContext{
				ExecutionID:   "flow-1",
				FlowType:      providers.FlowTypeAuthentication,
				AuthUser:      tc.authUser,
				ForwardedData: linkingAction(tc.action),
				RuntimeData:   returningFromVerification(withFederatedIdentity(verificationPending())),

				SharedRuntimeData: tc.shared,
			}

			_, err := suite.executor.Execute(ctx)

			suite.Require().Equal(tc.wantErr, err != nil)
			suite.Require().Len(*published, 1)
			evt := (*published)[0]
			suite.Equal(string(tc.wantType), evt.Type)
			suite.Equal(tc.wantStatus, evt.Status)
			suite.Equal(event.ComponentAccountLinking, evt.Component)
			suite.Equal("flow-1", evt.Data[event.DataKey.ExecutionID])
			suite.Equal(linkingIdpID, evt.Data[event.DataKey.ConnectionID])
			suite.Equal(1, evt.Data[event.DataKey.CandidateCount])
			if tc.wantEntity != "" {
				suite.Equal(tc.wantEntity, evt.Data[event.DataKey.Subject])
			} else {
				suite.NotContains(evt.Data, event.DataKey.Subject)
			}
			if tc.wantError != "" {
				suite.Equal(tc.wantError, evt.Data[event.DataKey.Error])
			} else {
				suite.NotContains(evt.Data, event.DataKey.Error)
			}
			if tc.wantType == event.EventTypeAccountLinked {
				suite.Equal(event.LinkMethodVerified, evt.Data[event.DataKey.LinkMethod])
			}
			for _, value := range evt.Data {
				suite.NotEqual(linkingSub, value)
			}
		})
	}
}

func (suite *AccountLinkingExecutorTestSuite) TestExecute_RequestingVerificationPublishesNothing() {
	published := suite.publishingExecutor()
	suite.mockAuthnProvider.On("ResolveLinkCandidates", mock.Anything, mock.Anything).
		Return(matchedCandidate(map[string]string{"email": "jane@example.com"}), (*tidcommon.ServiceError)(nil))

	resp, err := suite.executor.Execute(&providers.NodeContext{
		ExecutionID: "flow-1",
		FlowType:    providers.FlowTypeAuthentication,
	})

	suite.Require().NoError(err)
	suite.Equal(providers.ExecUserInputRequired, resp.Status)
	suite.Empty(*published)
}
