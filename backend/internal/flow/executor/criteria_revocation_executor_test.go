// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/flow/executormeta"
	"github.com/thunder-id/thunderid/internal/revocation"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
	"github.com/thunder-id/thunderid/tests/mocks/authnprovider/managermock"
	"github.com/thunder-id/thunderid/tests/mocks/oauth/oauth2/revocationmock"
	"github.com/thunder-id/thunderid/tests/mocks/usermgtprovidermock"
)

type CriteriaRevocationExecutorTestSuite struct {
	suite.Suite
	factory core.FlowFactoryInterface
}

func TestCriteriaRevocationExecutorTestSuite(t *testing.T) {
	suite.Run(t, new(CriteriaRevocationExecutorTestSuite))
}

func (s *CriteriaRevocationExecutorTestSuite) SetupTest() {
	s.factory = newAdministrationTestFactory(s.T())
}

func (s *CriteriaRevocationExecutorTestSuite) TestDeclaresRevokeAsTheDefaultMode() {
	meta := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
		nil, nil).GetMeta()

	s.Require().NotNil(meta)
	s.Equal(ExecutorModeRevoke, meta.DefaultMode)
	s.Equal([]string{ExecutorModeAdvanceCutoff, ExecutorModeRevoke}, meta.SupportedModes)
}

func (s *CriteriaRevocationExecutorTestSuite) TestRevokeModesWriteThePlanCutoff() {
	for _, mode := range []string{"", ExecutorModeRevoke} {
		s.Run("mode="+mode, func() {
			revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
			plan := roleDeletionPlan()
			plan.Cutoff = time.Now().UTC().Add(-time.Hour)
			revoker.On("RevokeCriteriaBatch", mock.Anything,
				mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
					return len(batch) == 1 && batch[0].Cutoff.Equal(plan.Cutoff) &&
						batch[0].Mode == revocation.ModeBeforeAction && batch[0].Criterion == plan.Criteria[0]
				})).Return(nil).Once()

			resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(
				withRevocationPlan(s.T(), mode, plan))

			s.Require().NoError(err)
			s.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_AdvancesTheCutoff() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	planCutoff := time.Now().UTC().Add(-time.Hour)
	var recorded time.Time
	revoker.On("RevokeCriteriaBatch", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			recorded = args.Get(1).([]revocation.CriteriaRevocation)[0].Cutoff
		}).Return(nil)

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(
		withRevocationPlan(s.T(), ExecutorModeAdvanceCutoff, revocationPlan{
			Mode:     revocation.ModeBeforeAction,
			Reason:   revocation.ReasonRoleAssignmentRemoved,
			TargetID: testRoleID,
			Cutoff:   planCutoff,
			Criteria: []revocation.Criterion{{
				Type:  revocation.CriterionTypeEntityScope,
				Value: revocation.EntityScopeCriterionValue(testAssigneeID, testCaliforniaAud, testLicenceScope),
			}},
		}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.True(recorded.After(planCutoff), "advancing the cutoff must not reuse the plan's")
}

// roleDeletionPostContext is the post flow of a role deletion, handed the holders the delete removed.
func roleDeletionPostContext(t *testing.T, plan revocationPlan, removedHolders string) *providers.NodeContext {
	ctx := withRevocationPlan(t, ExecutorModeAdvanceCutoff, plan)
	ctx.FlowType = providers.FlowTypeSystem
	ctx.UserInputs = map[string]string{revocationInputRole: testRoleID}
	if removedHolders != "" {
		ctx.UserInputs[revocationInputRemovedHolders] = removedHolders
	}
	return ctx
}

// recordBatch makes the revoker record the criteria of the batch it is handed.
func recordBatch(revoker *revocationmock.CriteriaRevokerInterfaceMock) *[]revocation.Criterion {
	recorded := &[]revocation.Criterion{}
	revoker.On("RevokeCriteriaBatch", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			for _, row := range args.Get(1).([]revocation.CriteriaRevocation) {
				*recorded = append(*recorded, row.Criterion)
			}
		}).Return(nil).Once()
	return recorded
}

func holderCriterion(entityID string) revocation.Criterion {
	return revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: revocation.EntityScopeCriterionValue(entityID, testCaliforniaAud, testLicenceScope),
	}
}

func roleDeletionPlanWithHolderScopes() revocationPlan {
	plan := roleDeletionPlan()
	plan.HolderScopes = []revocation.AudienceScope{{Audience: testCaliforniaAud, Scope: testLicenceScope}}
	return plan
}

// A holder assigned after the pre flow planned the revocation is revoked once the delete removes it.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_RevokesAHolderAddedAfterThePlan() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	recorded := recordBatch(revoker)

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		roleDeletionPlanWithHolderScopes(), `["`+testAssigneeID+`","`+testMemberID+`"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]revocation.Criterion{holderCriterion(testAssigneeID), holderCriterion(testMemberID)}, *recorded)
}

// A role that had no holder when the plan was made still revokes the one assigned before the delete.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_RevokesAHolderOfARoleThatHadNone() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	recorded := recordBatch(revoker)
	plan := roleDeletionPlanWithHolderScopes()
	plan.Criteria = nil
	plan.NothingToRevoke = true

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		plan, `["`+testMemberID+`"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]revocation.Criterion{holderCriterion(testMemberID)}, *recorded)
}

// When nobody was assigned after the plan, the post flow writes the plan's criteria and nothing more.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_AddsNothingWhenNoHolderWasAdded() {
	for name, removed := range map[string]string{
		"every removed holder planned": `["` + testAssigneeID + `"]`,
		"no removed holder":            "",
	} {
		s.Run(name, func() {
			revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
			recorded := recordBatch(revoker)

			resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(
				roleDeletionPostContext(s.T(), roleDeletionPlanWithHolderScopes(), removed))

			s.Require().NoError(err)
			s.Equal(providers.ExecComplete, resp.Status)
			s.Equal([]revocation.Criterion{holderCriterion(testAssigneeID)}, *recorded)
		})
	}
}

// A role deletion plan with no scopes and no holder added writes nothing.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_NothingToRevokeStaysEmpty() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	plan := roleDeletionPlan()
	plan.Criteria = nil
	plan.NothingToRevoke = true

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		plan, `["`+testMemberID+`"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	revoker.AssertNotCalled(s.T(), "RevokeCriteriaBatch", mock.Anything, mock.Anything)
}

// Only a system flow, whose inputs come from the service, may name removed holders.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_AdministrationFlowCannotNameHolders() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	recorded := recordBatch(revoker)
	ctx := roleDeletionPostContext(s.T(), roleDeletionPlanWithHolderScopes(), `["`+testMemberID+`"]`)
	ctx.FlowType = providers.FlowTypeAdministration

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]revocation.Criterion{holderCriterion(testAssigneeID)}, *recorded)
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_MalformedRemovedHoldersFailTheNode() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		roleDeletionPlanWithHolderScopes(), `not-json`))

	s.Nil(resp)
	s.ErrorContains(err, "failed to decode the removed holders")
	revoker.AssertNotCalled(s.T(), "RevokeCriteriaBatch", mock.Anything, mock.Anything)
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_SkipsTerminalPlans() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(
		withRevocationPlan(s.T(), ExecutorModeAdvanceCutoff, revocationPlan{
			Mode:     revocation.ModeAll,
			Reason:   revocation.ReasonUserDeleted,
			TargetID: "app-1",
			Criteria: []revocation.Criterion{{Type: revocation.CriterionTypeApplicationKey, Value: "client-1"}},
		}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	revoker.AssertNotCalled(s.T(), "RevokeCriteriaBatch", mock.Anything, mock.Anything)
}

func (s *CriteriaRevocationExecutorTestSuite) TestRefusesAnUnsupportedMode() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(
		withRevocationPlan(s.T(), ExecutorModeRoleDeletion, roleDeletionPlan()))

	s.Nil(resp)
	s.ErrorContains(err, "unsupported mode")
	revoker.AssertNotCalled(s.T(), "RevokeCriteriaBatch", mock.Anything, mock.Anything)
}

func (s *CriteriaRevocationExecutorTestSuite) TestRefusesWhenTheRevokerRejectsTheFanOut() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	revoker.On("RevokeCriteriaBatch", mock.Anything, mock.Anything).
		Return(revocation.ErrorEntryLimitExceeded.WithParams(map[string]string{"entries": "12", "max": "10"}))

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(withRevocationPlan(s.T(), "",
		roleDeletionPlan()))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(revocation.ErrorEntryLimitExceeded.Code, resp.Error.Code)
	s.Equal("The change would record 12 revocation entries, more than the 10 allowed for one change",
		resp.Error.ErrorDescription.String())
}

func (s *CriteriaRevocationExecutorTestSuite) TestServerErrorFromTheRevokerFailsTheNode() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	revoker.On("RevokeCriteriaBatch", mock.Anything, mock.Anything).Return(&tidcommon.InternalServerError)

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(withRevocationPlan(s.T(), "",
		roleDeletionPlan()))

	s.Nil(resp)
	s.ErrorContains(err, "failed to revoke tokens by criteria")
}

func roleDeletionPlan() revocationPlan {
	return revocationPlan{
		Mode:     revocation.ModeBeforeAction,
		Reason:   revocation.ReasonRoleDeleted,
		TargetID: testRoleID,
		Cutoff:   time.Now().UTC(),
		Criteria: []revocation.Criterion{{
			Type:  revocation.CriterionTypeEntityScope,
			Value: revocation.EntityScopeCriterionValue(testAssigneeID, testCaliforniaAud, testLicenceScope),
		}},
	}
}

// For a scope of a hierarchical resource server, a holder added after the plan loses the subtree below
// it, as the planned holders do, and a planned holder named again gets nothing written twice.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_RevokesTheSubtreeOfALateHolder() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	recorded := recordBatch(revoker)
	scope := revocation.AudienceScope{Audience: testCaliforniaAud, Scope: testLicenceScope, SubtreeDelimiter: ":"}
	subtree := func(entityID string) revocation.Criterion {
		return revocation.Criterion{Type: revocation.CriterionTypeEntityScopeSubtree,
			Value: revocation.EntityScopeSubtreeCriterionValue(entityID, testCaliforniaAud, testLicenceScope, ":")}
	}
	plan := roleDeletionPlan()
	plan.Criteria = []revocation.Criterion{subtree(testAssigneeID)}
	plan.HolderScopes = []revocation.AudienceScope{scope}

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		plan, `["`+testAssigneeID+`","`+testMemberID+`"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]revocation.Criterion{subtree(testAssigneeID), subtree(testMemberID)}, *recorded)
}

// A role unshare's plan is confined to the unit the role left, so a holder the unshare removed there that the plan
// did not see loses the role's scopes in that unit only.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_ALateHolderOfAnUnshareLosesTheScopesInTheUnitOnly() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	recorded := recordBatch(revoker)
	scope := revocation.AudienceScope{Audience: testCaliforniaAud, Scope: testLicenceScope}
	inUnit := func(entityID string) revocation.Criterion {
		return revocation.Criterion{Type: revocation.CriterionTypeEntityScopeOU,
			Value: revocation.EntityScopeOUCriterionValue(entityID, testCaliforniaAud, testLicenceScope,
				testUnsharedOUID)}
	}
	plan := roleDeletionPlan()
	plan.Reason = revocation.ReasonResourceUnshared
	plan.Criteria = []revocation.Criterion{inUnit(testAssigneeID)}
	plan.HolderScopes = []revocation.AudienceScope{scope}
	plan.OUID = testUnsharedOUID

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		plan, `["`+testAssigneeID+`","`+testMemberID+`"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]revocation.Criterion{inUnit(testAssigneeID), inUnit(testMemberID)}, *recorded)
}

// A plan that records no holder scopes, such as one made before they were recorded, takes no removed
// holders from the input: it writes its own criteria and nothing more.
func (s *CriteriaRevocationExecutorTestSuite) TestAdvanceCutoff_APlanWithoutHolderScopesIgnoresRemovedHolders() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	recorded := recordBatch(revoker)

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(roleDeletionPostContext(s.T(),
		roleDeletionPlan(), `["`+testMemberID+`"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal([]revocation.Criterion{holderCriterion(testAssigneeID)}, *recorded)
}

// selfFlowNodeContext is the context of a self flow step whose user was bound from the given source.
func selfFlowNodeContext(mode, subject string, source providers.BoundSubjectSource) *providers.NodeContext {
	ctx := &providers.NodeContext{
		Context: context.Background(), FlowType: providers.FlowTypeSelf, ExecutorMode: mode,
	}
	ctx.SetBoundSubject(subject)
	ctx.SetBoundSubjectSource(source)
	return ctx
}

// revocationSubjectCases are self flow executions that established no user a revocation executor may act on.
var revocationSubjectCases = map[string]struct {
	subject string
	source  providers.BoundSubjectSource
}{
	"no bound user":             {"", providers.BoundSubjectSourceOwnToken},
	"delegated token":           {"user-1", providers.BoundSubjectSourceDelegatedToken},
	"named by an administrator": {"user-1", providers.BoundSubjectSourceAdministrator},
	"source not recorded":       {"user-1", ""},
}

func (s *CriteriaRevocationExecutorTestSuite) TestSupportsTheFlowTypesTheCatalogDeclares() {
	meta := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
		nil, nil).GetMeta()
	catalogMeta, ok := executormeta.MetaFor(ExecutorNameCriteriaRevocation)

	s.Require().True(ok)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeSelf)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeAdminInitiated)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeAuthentication)
	s.Contains(meta.SupportedFlowTypes, providers.FlowTypeRecovery)
	s.ElementsMatch(catalogMeta.SupportedFlowTypes, meta.SupportedFlowTypes)
}

// Neither a flow input nor a plan another flow published names the subject of a self flow.
func (s *CriteriaRevocationExecutorTestSuite) TestSelfFlow_RevokesWhatWasIssuedToTheBoundUser() {
	for _, mode := range []string{"", ExecutorModeRevoke} {
		s.Run("mode="+mode, func() {
			revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
			before := time.Now().UTC()
			subject := revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: "user-1"}
			revoker.On("RevokeCriteriaBatch", mock.Anything,
				mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
					return len(batch) == 1 && batch[0].Criterion == subject &&
						batch[0].Mode == revocation.ModeBeforeAction &&
						batch[0].Reason == revocation.ReasonFlowRevocation && batch[0].TTL == 0 &&
						!batch[0].Cutoff.Before(before) && !batch[0].Cutoff.After(time.Now().UTC())
				})).Return(nil).Once()
			ctx := selfFlowNodeContext(mode, "user-1", providers.BoundSubjectSourceOwnToken)
			ctx.UserInputs = map[string]string{revocationInputSubject: "user-2", revocationInputEntity: "user-2"}
			ctx.SharedRuntimeData = withRevocationPlan(s.T(), mode, roleDeletionPlan()).SharedRuntimeData

			resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(ctx)

			s.Require().NoError(err)
			s.Equal(providers.ExecComplete, resp.Status)
		})
	}
}

func (s *CriteriaRevocationExecutorTestSuite) TestSelfFlow_FailsWithoutAUserTheirOwnTokenBound() {
	for name, tc := range revocationSubjectCases {
		s.Run(name, func() {
			revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())

			resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(
				selfFlowNodeContext(ExecutorModeRevoke, tc.subject, tc.source))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Require().NotNil(resp.Error)
			s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
		})
	}
}

// A self flow has no plan whose cutoff could be advanced, even when a calling flow published one.
func (s *CriteriaRevocationExecutorTestSuite) TestSelfFlow_RefusesAdvanceCutoff() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	ctx := selfFlowNodeContext(ExecutorModeAdvanceCutoff, "user-1", providers.BoundSubjectSourceOwnToken)
	ctx.SharedRuntimeData = withRevocationPlan(s.T(), ExecutorModeAdvanceCutoff, roleDeletionPlan()).SharedRuntimeData

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(ctx)

	s.Require().Error(err)
	s.Nil(resp)
}

// adminInitiatedNodeContext is the context of an administrator-initiated flow step whose user was bound from source.
func adminInitiatedNodeContext(mode, subject string, source providers.BoundSubjectSource) *providers.NodeContext {
	ctx := selfFlowNodeContext(mode, subject, source)
	ctx.FlowType = providers.FlowTypeAdminInitiated
	return ctx
}

// adminInitiatedSubjectCases are administrator-initiated executions that bound no user an administrator named.
var adminInitiatedSubjectCases = map[string]struct {
	subject string
	source  providers.BoundSubjectSource
}{
	"no bound user":       {"", providers.BoundSubjectSourceAdministrator},
	"own token":           {"user-1", providers.BoundSubjectSourceOwnToken},
	"delegated token":     {"user-1", providers.BoundSubjectSourceDelegatedToken},
	"source not recorded": {"user-1", ""},
}

// The named user is revoked once the administrator may revoke for them, whatever a later input names.
func (s *CriteriaRevocationExecutorTestSuite) TestAdminInitiatedFlow_RevokesForTheNamedUser() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	before := time.Now().UTC()
	subject := revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: "user-1"}
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(nil).Once()
	revoker.On("RevokeCriteriaBatch", mock.Anything,
		mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
			return len(batch) == 1 && batch[0].Criterion == subject &&
				batch[0].Reason == revocation.ReasonFlowRevocation && !batch[0].Cutoff.Before(before)
		})).Return(nil).Once()
	ctx := adminInitiatedNodeContext(ExecutorModeRevoke, "user-1", providers.BoundSubjectSourceAdministrator)
	ctx.UserInputs = map[string]string{revocationInputSubject: "user-2"}

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, users, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdminInitiatedFlow_FailsWhenTheAdministratorMayNotRevoke() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(&tidcommon.ErrorUnauthorized).Once()

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, users, nil).Execute(
		adminInitiatedNodeContext(ExecutorModeRevoke, "user-1", providers.BoundSubjectSourceAdministrator))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdminInitiatedFlow_FailsWithoutANamedUser() {
	for name, tc := range adminInitiatedSubjectCases {
		s.Run(name, func() {
			revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
			users := usermgtprovidermock.NewUserMgtProviderMock(s.T())

			resp, err := newCriteriaRevocationExecutor(s.factory, revoker, users, nil).Execute(
				adminInitiatedNodeContext(ExecutorModeRevoke, tc.subject, tc.source))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Require().NotNil(resp.Error)
			s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
		})
	}
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdminInitiatedFlow_CheckFailureFailsTheNode() {
	users := usermgtprovidermock.NewUserMgtProviderMock(s.T())
	users.EXPECT().ValidateUserRevocation(mock.Anything, "user-1").Return(&tidcommon.InternalServerError).Once()
	ctx := adminInitiatedNodeContext(ExecutorModeRevoke, "user-1", providers.BoundSubjectSourceAdministrator)

	for name, provider := range map[string]providers.UserMgtProvider{"check fails": users, "no provider": nil} {
		s.Run(name, func() {
			resp, err := newCriteriaRevocationExecutor(s.factory,
				revocationmock.NewCriteriaRevokerInterfaceMock(s.T()), provider, nil).Execute(ctx)

			s.Require().Error(err)
			s.Nil(resp)
		})
	}
}

func (s *CriteriaRevocationExecutorTestSuite) TestAdminInitiatedFlow_RefusesAdvanceCutoff() {
	ctx := adminInitiatedNodeContext(ExecutorModeAdvanceCutoff, "user-1", providers.BoundSubjectSourceAdministrator)
	ctx.SharedRuntimeData = withRevocationPlan(s.T(), ExecutorModeAdvanceCutoff, roleDeletionPlan()).SharedRuntimeData

	resp, err := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
		usermgtprovidermock.NewUserMgtProviderMock(s.T()), nil).Execute(ctx)

	s.Require().Error(err)
	s.Nil(resp)
}

// A sign-in or recovery cutoff ends one microsecond before the current second, so the flow keeps what it issues next.
func (s *CriteriaRevocationExecutorTestSuite) TestFlowRevocationCutoff() {
	now := time.Date(2026, 12, 21, 10, 0, 5, 123456789, time.UTC)
	beforeTheSecond := time.Date(2026, 12, 21, 10, 0, 4, 999999000, time.UTC)

	for flowType, want := range map[providers.FlowType]time.Time{
		providers.FlowTypeSelf:           now,
		providers.FlowTypeAdminInitiated: now,
		providers.FlowTypeAuthentication: beforeTheSecond,
		providers.FlowTypeRecovery:       beforeTheSecond,
	} {
		s.Equal(want, flowRevocationCutoff(flowType, now), flowType)
	}
}

// signInNodeContext is the context of a sign-in flow step, after the sign-in when authUser is authenticated.
func signInNodeContext(mode string, authUser providers.AuthUser) *providers.NodeContext {
	return &providers.NodeContext{Context: context.Background(), FlowType: providers.FlowTypeAuthentication,
		ExecutorMode: mode, AuthUser: authUser, RuntimeData: map[string]string{}}
}

// recoveryNodeContext is the context of a recovery flow step, after a credential write proved subject when it is set.
func recoveryNodeContext(mode, subject string) *providers.NodeContext {
	ctx := &providers.NodeContext{Context: context.Background(), FlowType: providers.FlowTypeRecovery,
		ExecutorMode: mode, RuntimeData: map[string]string{}, SharedRuntimeData: map[string]string{}}
	if subject != "" {
		ctx.SharedRuntimeData[common.RuntimeKeyProvenSubject] = subject
	}
	return ctx
}

// signedInAs returns an authentication provider that resolves the signed-in user to the entity.
func signedInAs(t *testing.T, entityID string, svcErr *tidcommon.ServiceError) *managermock.AuthnProviderManagerMock {
	m := managermock.NewAuthnProviderManagerMock(t)
	var ref *providers.EntityReference
	if entityID != "" {
		ref = &providers.EntityReference{EntityID: entityID, EntityCategory: "user"}
	}
	m.On("GetEntityReference", mock.Anything, mock.Anything).Return(authenticatedAuthUser(), ref, svcErr).Once()
	return m
}

// expectFlowRevocation expects one subject revocation of the user with a cutoff one microsecond before the second.
func expectFlowRevocation(revoker *revocationmock.CriteriaRevokerInterfaceMock, user string) {
	from := time.Now().UTC().Truncate(time.Second).Add(-time.Microsecond)
	subject := revocation.Criterion{Type: revocation.CriterionTypeSubject, Value: user}
	revoker.On("RevokeCriteriaBatch", mock.Anything,
		mock.MatchedBy(func(batch []revocation.CriteriaRevocation) bool {
			to := time.Now().UTC().Truncate(time.Second).Add(-time.Microsecond)
			return len(batch) == 1 && batch[0].Criterion == subject &&
				batch[0].Mode == revocation.ModeBeforeAction && batch[0].Reason == revocation.ReasonFlowRevocation &&
				(batch[0].Cutoff.Equal(from) || batch[0].Cutoff.Equal(to))
		})).Return(nil).Once()
}

// A sign-in revokes for the user it signed in, whatever an input names.
func (s *CriteriaRevocationExecutorTestSuite) TestSignInFlow_RevokesForTheSignedInUser() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	expectFlowRevocation(revoker, "user-1")
	ctx := signInNodeContext(ExecutorModeRevoke, authenticatedAuthUser())
	ctx.UserInputs = map[string]string{revocationInputSubject: "user-2", revocationInputEntity: "user-2"}

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, signedInAs(s.T(), "user-1", nil)).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *CriteriaRevocationExecutorTestSuite) TestSignInFlow_FailsWithoutASignedInUser() {
	cases := map[string]struct {
		authUser providers.AuthUser
		authn    func() providers.AuthnProviderManager
	}{
		"before the sign-in steps": {providers.AuthUser{}, func() providers.AuthnProviderManager {
			return managermock.NewAuthnProviderManagerMock(s.T())
		}},
		"user not resolved": {authenticatedAuthUser(), func() providers.AuthnProviderManager {
			return signedInAs(s.T(), "", &tidcommon.ErrorUnauthorized)
		}},
		"no entity": {authenticatedAuthUser(), func() providers.AuthnProviderManager {
			return signedInAs(s.T(), "", nil)
		}},
	}
	for name, tc := range cases {
		s.Run(name, func() {
			resp, err := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
				nil, tc.authn()).Execute(signInNodeContext(ExecutorModeRevoke, tc.authUser))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Require().NotNil(resp.Error)
			s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
		})
	}
}

func (s *CriteriaRevocationExecutorTestSuite) TestSignInFlow_ResolutionFailureFailsTheNode() {
	cases := map[string]func() providers.AuthnProviderManager{
		"server error": func() providers.AuthnProviderManager {
			return signedInAs(s.T(), "", &tidcommon.InternalServerError)
		},
		"no provider": func() providers.AuthnProviderManager { return nil },
	}
	for name, authn := range cases {
		s.Run(name, func() {
			resp, err := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
				nil, authn()).Execute(signInNodeContext(ExecutorModeRevoke, authenticatedAuthUser()))

			s.Require().Error(err)
			s.Nil(resp)
		})
	}
}

// A recovery revokes for the user its credential write proved, whatever an input names.
func (s *CriteriaRevocationExecutorTestSuite) TestRecoveryFlow_RevokesForTheProvenUser() {
	revoker := revocationmock.NewCriteriaRevokerInterfaceMock(s.T())
	expectFlowRevocation(revoker, "user-1")
	ctx := recoveryNodeContext(ExecutorModeRevoke, "user-1")
	ctx.UserInputs = map[string]string{revocationInputSubject: "user-2", revocationInputEntity: "user-2"}

	resp, err := newCriteriaRevocationExecutor(s.factory, revoker, nil, nil).Execute(ctx)

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
}

func (s *CriteriaRevocationExecutorTestSuite) TestRecoveryFlow_FailsWithoutProof() {
	resp, err := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
		nil, nil).Execute(recoveryNodeContext(ExecutorModeRevoke, ""))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(errRevocationSubjectNotEstablished.Code, resp.Error.Code)
}

func (s *CriteriaRevocationExecutorTestSuite) TestSignInAndRecoveryFlows_RefuseAdvanceCutoff() {
	for name, ctx := range map[string]*providers.NodeContext{
		"sign-in":  signInNodeContext(ExecutorModeAdvanceCutoff, authenticatedAuthUser()),
		"recovery": recoveryNodeContext(ExecutorModeAdvanceCutoff, "user-1"),
	} {
		s.Run(name, func() {
			resp, err := newCriteriaRevocationExecutor(s.factory, revocationmock.NewCriteriaRevokerInterfaceMock(s.T()),
				nil, nil).Execute(ctx)

			s.Require().Error(err)
			s.Nil(resp)
		})
	}
}
