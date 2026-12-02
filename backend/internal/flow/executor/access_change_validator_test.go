// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
	"github.com/thunder-id/thunderid/internal/group"
	"github.com/thunder-id/thunderid/internal/revocation"
	"github.com/thunder-id/thunderid/internal/role"
	"github.com/thunder-id/thunderid/internal/system/cache"
	"github.com/thunder-id/thunderid/internal/system/config"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

const (
	testRoleID        = "role-1"
	testAssigneeID    = "01a01978-b3a5-7d2a-a4cf-0c57328e94cf"
	testCaliforniaAud = "https://api.dmv.ca.gov"
	testOhioAud       = "https://api.dmv.oh.gov"
	testGroupID       = "group-1"
	testMemberID      = "01a01978-b3a5-7d2a-a4cf-0c57328e94d0"
	testRSID          = "rs-ca"
	testResourceID    = "resource-1"
	testActionID      = "action-1"
	testLicenceScope  = "license"
	testPermissionSet = `[{"resourceServerId":"rs-ca","permissions":["license"]}]`
)

// newAdministrationTestFactory returns a real flow factory so executors report their own metadata.
func newAdministrationTestFactory(t *testing.T) core.FlowFactoryInterface {
	require.NoError(t, config.InitializeServerRuntime(t.TempDir(), &config.Config{}))
	t.Cleanup(config.ResetServerRuntime)
	factory, _ := core.Initialize(cache.Initialize(config.GetServerRuntime().Config.Cache, "test-deployment"))
	return factory
}

func administrationNodeContext(mode string, inputs map[string]string) *providers.NodeContext {
	return &providers.NodeContext{
		Context:           context.Background(),
		FlowType:          providers.FlowTypeAdministration,
		ExecutorMode:      mode,
		UserInputs:        inputs,
		RuntimeData:       map[string]string{},
		SharedRuntimeData: map[string]string{},
	}
}

func withRevocationPlan(t *testing.T, mode string, plan revocationPlan) *providers.NodeContext {
	encoded, err := encodeRevocationPlan(plan)
	require.NoError(t, err)
	ctx := administrationNodeContext(mode, nil)
	ctx.SharedRuntimeData[common.RuntimeKeyRevocationPlan] = encoded
	return ctx
}

// oneCaliforniaScope is the smallest target that produces criteria.
func oneCaliforniaScope(entityIDs ...string) *revocation.AccessRevocationTarget {
	return &revocation.AccessRevocationTarget{
		EntityIDs: entityIDs,
		Scopes:    []revocation.AudienceScope{{Audience: testCaliforniaAud, Scope: testLicenceScope}},
	}
}

type AccessChangeValidatorTestSuite struct {
	suite.Suite
	factory     core.FlowFactoryInterface
	roles       *roleAdminProviderMock
	assignments *roleAssignmentAdminProviderMock
	resources   *resourceAdminProviderMock
}

func TestAccessChangeValidatorTestSuite(t *testing.T) {
	suite.Run(t, new(AccessChangeValidatorTestSuite))
}

func (s *AccessChangeValidatorTestSuite) SetupTest() {
	s.factory = newAdministrationTestFactory(s.T())
	s.roles = newRoleAdminProviderMock(s.T())
	s.assignments = newRoleAssignmentAdminProviderMock(s.T())
	s.resources = newResourceAdminProviderMock(s.T())
}

func (s *AccessChangeValidatorTestSuite) validator() *accessChangeValidator {
	return newAccessChangeValidator(s.factory, s.roles, s.assignments, s.resources)
}

func (s *AccessChangeValidatorTestSuite) planFrom(resp *providers.ExecutorResponse) revocationPlan {
	s.Require().NotNil(resp.SharedRuntimeData)
	encoded, ok := resp.SharedRuntimeData[common.RuntimeKeyRevocationPlan]
	s.Require().True(ok, "the validator must publish a plan")
	var plan revocationPlan
	s.Require().NoError(json.Unmarshal([]byte(encoded), &plan))
	return plan
}

func (s *AccessChangeValidatorTestSuite) TestMetaDeclaresEveryModeAndNoDefault() {
	meta := s.validator().GetMeta()

	s.Require().NotNil(meta)
	s.Empty(meta.DefaultMode)
	s.Equal([]string{
		ExecutorModeActionDeletion, ExecutorModeGroupDeletion, ExecutorModeGroupMembershipRemoval,
		ExecutorModeMandateRemoval, ExecutorModeResourceServerUnshare, ExecutorModeRoleAssignmentRemoval,
		ExecutorModeRoleDeletion, ExecutorModeRolePermissionRemoval, ExecutorModeRoleUnshare,
	}, meta.SupportedModes)
	s.Equal([]providers.FlowType{providers.FlowTypeAdministration, providers.FlowTypeSystem}, meta.SupportedFlowTypes)
}

func (s *AccessChangeValidatorTestSuite) TestUnknownModeIsAnError() {
	for _, mode := range []string{"", "revoke_before_action", "delete"} {
		s.Run(mode, func() {
			_, err := s.validator().Execute(
				administrationNodeContext(mode, map[string]string{revocationInputRole: testRoleID}))

			s.Require().Error(err)
			s.Contains(err.Error(), "unsupported mode")
		})
	}
}

func (s *AccessChangeValidatorTestSuite) TestHasRequiredInputsPerMode() {
	cases := map[string][]string{
		ExecutorModeRoleAssignmentRemoval:  {revocationInputRole, revocationInputAssignee},
		ExecutorModeRoleDeletion:           {revocationInputRole},
		ExecutorModeRolePermissionRemoval:  {revocationInputRole, revocationInputPermissions},
		ExecutorModeGroupDeletion:          {revocationInputGroup},
		ExecutorModeGroupMembershipRemoval: {revocationInputGroup, revocationInputMember},
		ExecutorModeActionDeletion:         {revocationInputResourceServer, revocationInputAction},
		ExecutorModeRoleUnshare:            {revocationInputRole, revocationInputOU},
		ExecutorModeResourceServerUnshare:  {revocationInputResourceServer, revocationInputOUs},
		ExecutorModeMandateRemoval: {
			revocationInputRole, revocationInputAssignee, revocationInputAssignmentOU},
	}
	s.Len(cases, len(accessChangesByMode), "every mode must be covered")
	executor := s.validator()
	for mode, want := range cases {
		s.Run(mode, func() {
			missing := &providers.ExecutorResponse{}
			s.False(executor.HasRequiredInputs(administrationNodeContext(mode, nil), missing))
			identifiers := make([]string, 0, len(missing.Inputs))
			for _, input := range missing.Inputs {
				s.True(input.Required, "%s must be required, or the engine will prompt for it", input.Identifier)
				identifiers = append(identifiers, input.Identifier)
			}
			s.ElementsMatch(want, identifiers)

			supplied := make(map[string]string, len(want))
			for _, identifier := range want {
				supplied[identifier] = "value"
			}
			complete := &providers.ExecutorResponse{}
			s.True(executor.HasRequiredInputs(administrationNodeContext(mode, supplied), complete))
			s.Empty(complete.Inputs)
		})
	}
}

func (s *AccessChangeValidatorTestSuite) TestHasRequiredInputsReportsOnlyTheMissingInput() {
	resp := &providers.ExecutorResponse{}
	ok := s.validator().HasRequiredInputs(
		administrationNodeContext(ExecutorModeRoleAssignmentRemoval,
			map[string]string{revocationInputRole: testRoleID}), resp)

	s.False(ok)
	s.Require().Len(resp.Inputs, 1)
	s.Equal(revocationInputAssignee, resp.Inputs[0].Identifier)
}

func (s *AccessChangeValidatorTestSuite) TestHasRequiredInputsRefusesAnUnknownMode() {
	s.False(s.validator().HasRequiredInputs(
		administrationNodeContext("unknown", map[string]string{revocationInputRole: testRoleID}),
		&providers.ExecutorResponse{}))
}

func (s *AccessChangeValidatorTestSuite) TestExecutePromptsForTheModeInputs() {
	resp, err := s.validator().Execute(
		administrationNodeContext(ExecutorModeGroupMembershipRemoval, nil))

	s.Require().NoError(err)
	s.Equal(providers.ExecUserInputRequired, resp.Status)
	identifiers := make([]string, 0, len(resp.Inputs))
	for _, input := range resp.Inputs {
		identifiers = append(identifiers, input.Identifier)
	}
	s.ElementsMatch([]string{revocationInputGroup, revocationInputMember}, identifiers)
}

func (s *AccessChangeValidatorTestSuite) TestRoleAssignmentRemoval_PlansOneCriterionPerEntityScope() {
	s.assignments.On("ValidateRemoveAssignment", mock.Anything, testRoleID, "", testAssigneeID).
		Return(&revocation.AccessRevocationTarget{
			EntityIDs: []string{testAssigneeID, "entity-2"},
			Scopes: []revocation.AudienceScope{
				{Audience: testCaliforniaAud, Scope: testLicenceScope},
				{Audience: testOhioAud, Scope: testLicenceScope},
			},
			AssigneeType: string(role.AssigneeTypeGroup),
		}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleAssignmentRemoval,
		map[string]string{revocationInputRole: testRoleID, revocationInputAssignee: testAssigneeID}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	plan := s.planFrom(resp)
	s.Len(plan.Criteria, 4)
	s.Equal(revocation.ReasonRoleAssignmentRemoved, plan.Reason)
	s.Equal(revocation.ModeBeforeAction, plan.Mode,
		"a lost scope can be regranted, so the revocation must be bounded")
	s.False(plan.Cutoff.IsZero())
	s.Equal(testRoleID, plan.TargetID)
	s.Equal(testAssigneeID, plan.AssigneeID)
	s.Equal(string(role.AssigneeTypeGroup), plan.AssigneeType)

	// The same scope name on two resource servers must produce two distinct criteria.
	s.Contains(plan.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: revocation.EntityScopeCriterionValue(testAssigneeID, testCaliforniaAud, testLicenceScope),
	})
	s.Contains(plan.Criteria, revocation.Criterion{
		Type:  revocation.CriterionTypeEntityScope,
		Value: revocation.EntityScopeCriterionValue(testAssigneeID, testOhioAud, testLicenceScope),
	})
	// The plan keeps the claims behind each digest, so the revocation can be published in claim terms.
	s.Len(plan.Claims, 4)
	s.Equal(revocation.CriterionClaims{Subject: testAssigneeID, Audience: testOhioAud, Scope: testLicenceScope},
		plan.Claims[revocation.EntityScopeCriterionValue(testAssigneeID, testOhioAud, testLicenceScope)])
}

// An assignment made in an organization unit the role is shared with is validated there, and the
// plan carries that unit to the removal.
func (s *AccessChangeValidatorTestSuite) TestRoleAssignmentRemoval_CarriesTheAssignmentOU() {
	s.assignments.On("ValidateRemoveAssignment", mock.Anything, testRoleID, "ou-child", testAssigneeID).
		Return(&revocation.AccessRevocationTarget{
			EntityIDs:    []string{testAssigneeID},
			Scopes:       []revocation.AudienceScope{{Audience: testCaliforniaAud, Scope: testLicenceScope}},
			AssigneeType: string(role.AssigneeTypeUser),
		}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleAssignmentRemoval, map[string]string{
			revocationInputRole: testRoleID, revocationInputAssignee: testAssigneeID,
			revocationInputAssignmentOU: "ou-child",
		}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Equal("ou-child", s.planFrom(resp).ActionArgs[revocationInputAssignmentOU])
}

func (s *AccessChangeValidatorTestSuite) TestRoleAssignmentRemoval_NothingToRevoke() {
	s.assignments.On("ValidateRemoveAssignment", mock.Anything, testRoleID, "", testAssigneeID).
		Return(&revocation.AccessRevocationTarget{EntityIDs: []string{testAssigneeID}}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleAssignmentRemoval,
		map[string]string{revocationInputRole: testRoleID, revocationInputAssignee: testAssigneeID}))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Empty(plan.Criteria)
	s.True(plan.NothingToRevoke)
}

func (s *AccessChangeValidatorTestSuite) TestCarriesValidatorRefusal() {
	refusal := tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "GRP-1015",
		Error: tidcommon.I18nMessage{DefaultValue: "Cannot modify declarative group"},
	}
	s.roles.On("ValidateGroupDeletion", mock.Anything, testGroupID).Return(nil, &refusal)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeGroupDeletion, map[string]string{revocationInputGroup: testGroupID}))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal("GRP-1015", resp.Error.Code)
}

func (s *AccessChangeValidatorTestSuite) TestUncodedRefusalFallsBackToTheModeError() {
	uncoded := &tidcommon.ServiceError{Type: tidcommon.ClientErrorType}
	s.assignments.On("ValidateRemoveAssignment", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, uncoded)
	s.roles.On("ValidateDeleteRole", mock.Anything, mock.Anything).Return(nil, uncoded)
	s.roles.On("ValidateUpdateRolePermissions", mock.Anything, mock.Anything, mock.Anything).Return(nil, uncoded)
	s.roles.On("ValidateGroupDeletion", mock.Anything, mock.Anything).Return(nil, uncoded)
	s.roles.On("ValidateGroupMembershipRemoval", mock.Anything, mock.Anything, mock.Anything).
		Return(nil, uncoded)
	s.resources.On("ValidateDeleteAction", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(nil, uncoded)

	cases := []struct {
		mode   string
		inputs map[string]string
		want   tidcommon.ServiceError
	}{
		{ExecutorModeRoleAssignmentRemoval, map[string]string{
			revocationInputRole: testRoleID, revocationInputAssignee: testAssigneeID},
			ErrRoleAssignmentRemovalNotAllowed},
		{ExecutorModeRoleDeletion, map[string]string{revocationInputRole: testRoleID},
			ErrRoleDeletionNotAllowed},
		{ExecutorModeRolePermissionRemoval, map[string]string{
			revocationInputRole: testRoleID, revocationInputPermissions: testPermissionSet},
			ErrRolePermissionRemovalNotAllowed},
		{ExecutorModeGroupDeletion, map[string]string{revocationInputGroup: testGroupID},
			ErrGroupDeletionNotAllowed},
		{ExecutorModeGroupMembershipRemoval, map[string]string{
			revocationInputGroup: testGroupID, revocationInputMember: testMemberID},
			ErrGroupMembershipRemovalNotAllowed},
		{ExecutorModeActionDeletion, map[string]string{
			revocationInputResourceServer: testRSID, revocationInputAction: testActionID},
			ErrActionDeletionNotAllowed},
	}
	for _, tc := range cases {
		s.Run(tc.mode, func() {
			resp, err := s.validator().Execute(
				administrationNodeContext(tc.mode, tc.inputs))

			s.Require().NoError(err)
			s.Equal(providers.ExecFailure, resp.Status)
			s.Require().NotNil(resp.Error)
			s.Equal(tc.want.Code, resp.Error.Code)
		})
	}
}

func (s *AccessChangeValidatorTestSuite) TestRefusesWithoutItsSeam() {
	executor := newAccessChangeValidator(s.factory, nil, nil, nil)
	cases := map[string]struct {
		inputs map[string]string
		want   string
	}{
		ExecutorModeRoleAssignmentRemoval: {map[string]string{
			revocationInputRole: testRoleID, revocationInputAssignee: testAssigneeID}, "role service"},
		ExecutorModeGroupMembershipRemoval: {map[string]string{
			revocationInputGroup: testGroupID, revocationInputMember: testMemberID}, "role service"},
		ExecutorModeActionDeletion: {map[string]string{
			revocationInputResourceServer: testRSID, revocationInputAction: testActionID}, "resource service"},
	}
	for mode, tc := range cases {
		s.Run(mode, func() {
			_, err := executor.Execute(administrationNodeContext(mode, tc.inputs))

			s.Require().Error(err)
			s.Contains(err.Error(), tc.want+" is not configured")
		})
	}
}

func (s *AccessChangeValidatorTestSuite) TestRoleDeletion_PlansPerPrincipalCriteria() {
	s.roles.On("ValidateDeleteRole", mock.Anything, testRoleID).
		Return(oneCaliforniaScope(testAssigneeID, "entity-2"), nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleDeletion, map[string]string{revocationInputRole: testRoleID}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonRoleDeleted, plan.Reason)
	s.Equal(revocation.ModeBeforeAction, plan.Mode,
		"a role name can be reused and its scopes regranted, so the row must be bounded")
	s.Equal(testRoleID, plan.TargetID)
	s.Len(plan.Criteria, 2)
	s.Equal(revocation.CriterionTypeEntityScope, plan.Criteria[0].Type)
}

// A role deletion records the scopes its holders lose, even with no holder yet, so the post flow can
// revoke a holder assigned after the plan was made.
func (s *AccessChangeValidatorTestSuite) TestRoleDeletion_RecordsTheHolderScopes() {
	for name, target := range map[string]*revocation.AccessRevocationTarget{
		"with holders": oneCaliforniaScope(testAssigneeID),
		"no holders":   oneCaliforniaScope(),
	} {
		s.Run(name, func() {
			s.SetupTest()
			s.roles.On("ValidateDeleteRole", mock.Anything, testRoleID).Return(target, nil)

			resp, err := s.validator().Execute(administrationNodeContext(
				ExecutorModeRoleDeletion, map[string]string{revocationInputRole: testRoleID}))

			s.Require().NoError(err)
			s.Equal(target.Scopes, s.planFrom(resp).HolderScopes)
		})
	}
}

// A change whose holders cannot grow before it commits records no holder scopes.
func (s *AccessChangeValidatorTestSuite) TestRolePermissionRemoval_RecordsNoHolderScopes() {
	s.roles.On("ValidateUpdateRolePermissions", mock.Anything, testRoleID, mock.Anything).
		Return(oneCaliforniaScope(testAssigneeID), nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRolePermissionRemoval, map[string]string{
			revocationInputRole:        testRoleID,
			revocationInputPermissions: `[]`,
		}))

	s.Require().NoError(err)
	s.Empty(s.planFrom(resp).HolderScopes)
}

func (s *AccessChangeValidatorTestSuite) TestRolePermissionRemoval_CarriesTheNewSet() {
	s.roles.On("ValidateUpdateRolePermissions", mock.Anything, testRoleID, []role.ResourcePermissions{
		{ResourceServerID: testRSID, Permissions: []string{testLicenceScope}}}).
		Return(oneCaliforniaScope(testAssigneeID), nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRolePermissionRemoval, map[string]string{
			revocationInputRole:        testRoleID,
			revocationInputPermissions: testPermissionSet,
		}))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonRolePermissionRemoved, plan.Reason)
	s.Equal(testPermissionSet, plan.ActionArgs[revocationInputPermissions])
	s.Len(plan.Criteria, 1)
}

func (s *AccessChangeValidatorTestSuite) TestRolePermissionRemoval_RefusesAMalformedSetBeforeRevoking() {
	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRolePermissionRemoval, map[string]string{
			revocationInputRole:        testRoleID,
			revocationInputPermissions: "{not json",
		}))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(ErrInvalidRolePermissions.Code, resp.Error.Code)
	s.Equal("The permissions supplied for the role could not be read", resp.Error.ErrorDescription.String(),
		"the decoder's text must not reach the caller")
	s.Nil(resp.SharedRuntimeData, "no plan may be published, so nothing downstream can revoke")
	s.roles.AssertNotCalled(s.T(), "ValidateUpdateRolePermissions", mock.Anything, mock.Anything, mock.Anything)
}

func (s *AccessChangeValidatorTestSuite) TestRolePermissionRemoval_RefusesAnUngrantableSetBeforeRevoking() {
	refusal := tidcommon.ServiceError{
		Type:  tidcommon.ClientErrorType,
		Code:  "ROL-1012",
		Error: tidcommon.I18nMessage{DefaultValue: "Invalid permissions"},
	}
	s.roles.On("ValidateUpdateRolePermissions", mock.Anything, testRoleID, mock.Anything).Return(nil, &refusal)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRolePermissionRemoval, map[string]string{
			revocationInputRole:        testRoleID,
			revocationInputPermissions: `[{"resourceServerId":"rs-unknown","permissions":["license"]}]`,
		}))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal("ROL-1012", resp.Error.Code)
	s.Nil(resp.SharedRuntimeData, "no plan may be published, so nothing downstream can revoke")
}

func (s *AccessChangeValidatorTestSuite) TestGroupDeletion_PlansForEveryMember() {
	s.roles.On("ValidateGroupDeletion", mock.Anything, testGroupID).
		Return(oneCaliforniaScope("member-1", "member-2"), nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeGroupDeletion, map[string]string{revocationInputGroup: testGroupID}))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonGroupDeleted, plan.Reason)
	s.Equal(testGroupID, plan.TargetID)
	s.Empty(plan.AssigneeID, "a deletion names no departing member")
	s.Len(plan.Criteria, 2)
}

func (s *AccessChangeValidatorTestSuite) TestGroupMembershipRemoval_CarriesTheMember() {
	target := oneCaliforniaScope(testMemberID)
	target.AssigneeType = string(group.MemberTypeUser)
	s.roles.On("ValidateGroupMembershipRemoval", mock.Anything, testGroupID, testMemberID).Return(target, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeGroupMembershipRemoval,
		map[string]string{revocationInputGroup: testGroupID, revocationInputMember: testMemberID}))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonGroupMembershipRemoved, plan.Reason)
	s.Equal(testGroupID, plan.TargetID)
	s.Equal(testMemberID, plan.AssigneeID)
	s.Equal(string(group.MemberTypeUser), plan.AssigneeType)
}

func (s *AccessChangeValidatorTestSuite) TestActionDeletion_PlansInTheScopeDimension() {
	s.resources.On("ValidateDeleteAction", mock.Anything, testRSID, optionalID(testResourceID), testActionID).
		Return(&revocation.AccessRevocationTarget{
			Scopes: []revocation.AudienceScope{{Audience: testCaliforniaAud, Scope: testLicenceScope}},
		}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeActionDeletion, map[string]string{
			revocationInputResourceServer: testRSID,
			revocationInputResource:       testResourceID,
			revocationInputAction:         testActionID,
		}))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonActionDeleted, plan.Reason)
	s.Equal([]revocation.Criterion{{
		Type:  revocation.CriterionTypeScope,
		Value: revocation.ScopeCriterionValue(testCaliforniaAud, testLicenceScope),
	}}, plan.Criteria)
	s.Equal(map[string]revocation.CriterionClaims{
		revocation.ScopeCriterionValue(testCaliforniaAud, testLicenceScope): {
			Audience: testCaliforniaAud, Scope: testLicenceScope},
	}, plan.Claims)
	s.Equal(testRSID, plan.TargetID)
	s.Equal(testActionID, plan.ActionArgs[revocationInputAction])
	s.Equal(testResourceID, plan.ActionArgs[revocationInputResource])
}

func (s *AccessChangeValidatorTestSuite) TestActionDeletion_ResourceIsOptional() {
	s.resources.On("ValidateDeleteAction", mock.Anything, testRSID, (*string)(nil), testActionID).
		Return(&revocation.AccessRevocationTarget{
			Scopes: []revocation.AudienceScope{{Audience: testCaliforniaAud, Scope: testLicenceScope}},
		}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeActionDeletion,
		map[string]string{revocationInputResourceServer: testRSID, revocationInputAction: testActionID}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	plan := s.planFrom(resp)
	s.Empty(plan.ActionArgs[revocationInputResource])
	// A deployment-wide plan has no principals by design, so that emptiness is not "nothing to revoke".
	s.False(plan.NothingToRevoke)
	s.Len(plan.Criteria, 1)
}

func (s *AccessChangeValidatorTestSuite) TestActionDeletion_NothingToRevoke() {
	s.resources.On("ValidateDeleteAction", mock.Anything, testRSID, (*string)(nil), testActionID).
		Return(&revocation.AccessRevocationTarget{}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeActionDeletion,
		map[string]string{revocationInputResourceServer: testRSID, revocationInputAction: testActionID}))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.True(plan.NothingToRevoke)
	s.Empty(plan.Criteria)
}

func (s *AccessChangeValidatorTestSuite) TestPlansEveryCriterionWithoutCapping() {
	entityIDs := make([]string, 6)
	for i := range entityIDs {
		entityIDs[i] = fmt.Sprintf("entity-%d", i)
	}
	s.roles.On("ValidateDeleteRole", mock.Anything, testRoleID).
		Return(&revocation.AccessRevocationTarget{
			EntityIDs: entityIDs,
			Scopes: []revocation.AudienceScope{
				{Audience: testCaliforniaAud, Scope: testLicenceScope},
				{Audience: testOhioAud, Scope: testLicenceScope},
			},
		}, nil)

	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleDeletion, map[string]string{revocationInputRole: testRoleID}))

	s.Require().NoError(err)
	s.Equal(providers.ExecComplete, resp.Status)
	s.Len(s.planFrom(resp).Criteria, 12)
}

func (s *AccessChangeValidatorTestSuite) TestServerErrorFailsTheFlow() {
	s.roles.On("ValidateDeleteRole", mock.Anything, testRoleID).
		Return(nil, &tidcommon.InternalServerError)

	_, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleDeletion, map[string]string{revocationInputRole: testRoleID}))

	s.Require().Error(err)
	s.Contains(err.Error(), "failed to validate")
}

func (s *AccessChangeValidatorTestSuite) TestEmptyTargetRoleIsAClientRefusal() {
	resp, err := s.validator().Execute(administrationNodeContext(
		ExecutorModeRoleDeletion, map[string]string{revocationInputRole: ""}))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Require().NotNil(resp.Error)
	s.Equal(tidcommon.ClientErrorType, resp.Error.Type)
	s.Equal(ErrRequiredInputEmpty.Code, resp.Error.Code)
	s.Equal(map[string]string{"input": revocationInputRole}, resp.Error.ErrorDescription.Params)
	s.Nil(resp.SharedRuntimeData, "no plan may be published, so nothing downstream can revoke")
	s.roles.AssertNotCalled(s.T(), "ValidateDeleteRole", mock.Anything, mock.Anything)
}

func (s *AccessChangeValidatorTestSuite) TestEveryEmptyRequiredInputIsAClientRefusal() {
	for mode, change := range accessChangesByMode {
		for _, empty := range change.inputs {
			s.Run(mode+"/"+empty.Identifier, func() {
				inputs := map[string]string{}
				for _, input := range change.inputs {
					inputs[input.Identifier] = "value"
				}
				inputs[empty.Identifier] = ""
				ctx := administrationNodeContext(mode, inputs)

				resp, err := s.validator().Execute(ctx)

				s.Require().NoError(err)
				s.Equal(providers.ExecFailure, resp.Status)
				s.Require().NotNil(resp.Error)
				s.Equal(ErrRequiredInputEmpty.Code, resp.Error.Code)
				s.Equal(map[string]string{"input": empty.Identifier}, resp.Error.ErrorDescription.Params)
				s.Nil(resp.SharedRuntimeData)
			})
		}
	}
}

func (s *AccessChangeValidatorTestSuite) TestConsumesTheInputsItReads() {
	s.resources.On("ValidateDeleteAction", mock.Anything, testRSID, optionalID(testResourceID), testActionID).
		Return(&revocation.AccessRevocationTarget{}, nil)
	ctx := administrationNodeContext(ExecutorModeActionDeletion, map[string]string{
		revocationInputResourceServer: testRSID,
		revocationInputResource:       testResourceID,
		revocationInputAction:         testActionID,
	})

	_, err := s.validator().Execute(ctx)

	s.Require().NoError(err)
	s.ElementsMatch([]string{revocationInputResourceServer, revocationInputAction, revocationInputResource},
		ctx.GetConsumedInputs())
}

func (s *AccessChangeValidatorTestSuite) TestEveryModeReasonIsABoundaryReason() {
	for mode, change := range accessChangesByMode {
		s.True(revocation.IsBoundaryReason(change.reason), "%s must be bounded, not terminal", mode)
	}
}

// testUnsharedOUID is the organization unit the role unshare tests take the role from.
const testUnsharedOUID = "ou-a"

// roleUnshareContext is a system flow's node unsharing role testRoleID from testUnsharedOUID.
func roleUnshareContext() *providers.NodeContext {
	ctx := administrationNodeContext(ExecutorModeRoleUnshare,
		map[string]string{revocationInputRole: testRoleID, revocationInputOU: testUnsharedOUID})
	ctx.FlowType = providers.FlowTypeSystem
	return ctx
}

func (s *AccessChangeValidatorTestSuite) TestRoleUnshare_PlansCriteriaWithinTheUnit() {
	s.roles.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRoleID, "ou-a").Return(
		&revocation.AccessRevocationTarget{
			EntityIDs: []string{"user-1", "user-2"},
			Scopes: []revocation.AudienceScope{
				{Audience: testCaliforniaAud, Scope: testLicenceScope},
				{Audience: testCaliforniaAud, Scope: "reports", SubtreeDelimiter: ":"},
			},
		}, nil)

	resp, err := s.validator().Execute(roleUnshareContext())

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonResourceUnshared, plan.Reason)
	s.Equal(testRoleID, plan.TargetID)
	want := make([]revocation.Criterion, 0, 4)
	for _, entityID := range []string{"user-1", "user-2"} {
		want = append(want,
			revocation.Criterion{Type: revocation.CriterionTypeEntityScopeOU,
				Value: revocation.EntityScopeOUCriterionValue(entityID, testCaliforniaAud, testLicenceScope, "ou-a")},
			revocation.Criterion{Type: revocation.CriterionTypeEntityScopeSubtreeOU,
				Value: revocation.EntityScopeSubtreeOUCriterionValue(
					entityID, testCaliforniaAud, "reports", ":", "ou-a")})
	}
	s.Equal(want, plan.Criteria)
	s.Equal([]revocation.AudienceScope{
		{Audience: testCaliforniaAud, Scope: testLicenceScope},
		{Audience: testCaliforniaAud, Scope: "reports", SubtreeDelimiter: ":"},
	}, plan.HolderScopes, "a holder assigned after the plan is revoked by the post flow")
	s.Equal("ou-a", plan.OUID)
}

func (s *AccessChangeValidatorTestSuite) TestRoleUnshare_WithNoHolderRevokesNothing() {
	s.roles.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRoleID, "ou-a").Return(oneCaliforniaScope(), nil)

	resp, err := s.validator().Execute(roleUnshareContext())

	s.Require().NoError(err)
	s.True(s.planFrom(resp).NothingToRevoke)
}

func (s *AccessChangeValidatorTestSuite) TestRoleUnshare_RefusalIsReported() {
	refusal := tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "ROL-1003"}
	s.roles.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRoleID, "ou-a").Return(nil, &refusal)

	resp, err := s.validator().Execute(roleUnshareContext())

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(&refusal, resp.Error)
}

func (s *AccessChangeValidatorTestSuite) TestRoleUnshare_WithoutARoleServiceIsAnError() {
	_, err := newAccessChangeValidator(s.factory, nil, s.assignments, s.resources).Execute(roleUnshareContext())

	s.ErrorContains(err, "role service is not configured")
}

// testOtherUnsharedOUID is a second organization unit the resource server unshare tests take the server from.
const testOtherUnsharedOUID = "ou-b"

// resourceServerUnshareContext is a system flow's node unsharing resource server testRSID from the units it lists.
func resourceServerUnshareContext(ouIDs string) *providers.NodeContext {
	ctx := administrationNodeContext(ExecutorModeResourceServerUnshare,
		map[string]string{revocationInputResourceServer: testRSID, revocationInputOUs: ouIDs})
	ctx.FlowType = providers.FlowTypeSystem
	return ctx
}

// Every unit losing a resource server loses every token issued there for it, whoever holds it, in one run.
func (s *AccessChangeValidatorTestSuite) TestResourceServerUnshare_RevokesTheAudienceWithinEachUnit() {
	s.resources.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRSID).Return(
		&revocation.AccessRevocationTarget{Audiences: []string{testCaliforniaAud}}, nil)

	resp, err := s.validator().Execute(resourceServerUnshareContext(
		`["` + testUnsharedOUID + `","` + testOtherUnsharedOUID + `"]`))

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonResourceUnshared, plan.Reason)
	s.Equal(testRSID, plan.TargetID)
	s.Empty(plan.OUID)
	s.False(plan.NothingToRevoke)
	s.Equal(slices.Concat(revocation.OUAudienceCriteria(testUnsharedOUID, []string{testCaliforniaAud}),
		revocation.OUAudienceCriteria(testOtherUnsharedOUID, []string{testCaliforniaAud})), plan.Criteria)
	s.Len(plan.Criteria, 2)
}

func (s *AccessChangeValidatorTestSuite) TestResourceServerUnshare_WithMalformedUnitsIsAnError() {
	for name, ouIDs := range map[string]string{"not json": "ou-a", "empty": "[]", "empty unit": `[""]`} {
		s.Run(name, func() {
			s.resources.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRSID).Return(
				&revocation.AccessRevocationTarget{Audiences: []string{testCaliforniaAud}}, nil).Once()

			_, err := s.validator().Execute(resourceServerUnshareContext(ouIDs))

			s.Error(err)
		})
	}
}

func (s *AccessChangeValidatorTestSuite) TestResourceServerUnshare_WithNoAudienceRevokesNothing() {
	s.resources.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRSID).Return(
		&revocation.AccessRevocationTarget{}, nil)

	resp, err := s.validator().Execute(resourceServerUnshareContext(`["ou-a"]`))

	s.Require().NoError(err)
	s.True(s.planFrom(resp).NothingToRevoke)
}

func (s *AccessChangeValidatorTestSuite) TestResourceServerUnshare_RefusalIsReported() {
	refusal := tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: "RES-1003"}
	s.resources.EXPECT().GetUnshareRevocationTarget(mock.Anything, testRSID).Return(nil, &refusal)

	resp, err := s.validator().Execute(resourceServerUnshareContext(`["ou-a"]`))

	s.Require().NoError(err)
	s.Equal(providers.ExecFailure, resp.Status)
	s.Equal(&refusal, resp.Error)
}

func (s *AccessChangeValidatorTestSuite) TestResourceServerUnshare_WithoutAResourceServiceIsAnError() {
	_, err := newAccessChangeValidator(s.factory, s.roles, s.assignments, nil).Execute(
		resourceServerUnshareContext(`["ou-a"]`))

	s.ErrorContains(err, "resource service is not configured")
}

// mandateRemovalContext is a system flow's node revoking role testRoleID from testAssigneeID in testUnsharedOUID.
func mandateRemovalContext() *providers.NodeContext {
	ctx := administrationNodeContext(ExecutorModeMandateRemoval, map[string]string{
		revocationInputRole: testRoleID, revocationInputAssignee: testAssigneeID,
		revocationInputAssignmentOU: testUnsharedOUID,
	})
	ctx.FlowType = providers.FlowTypeSystem
	return ctx
}

func (s *AccessChangeValidatorTestSuite) TestMandateRemoval_PlansTheAssigneesScopesWithinTheUnit() {
	s.assignments.EXPECT().GetMandateRemovalRevocationTarget(mock.Anything, testRoleID, testUnsharedOUID,
		testAssigneeID).Return(&revocation.AccessRevocationTarget{
		EntityIDs: []string{testAssigneeID}, AssigneeType: "user",
		Scopes: []revocation.AudienceScope{{Audience: testCaliforniaAud, Scope: testLicenceScope}},
	}, nil)

	resp, err := s.validator().Execute(mandateRemovalContext())

	s.Require().NoError(err)
	plan := s.planFrom(resp)
	s.Equal(revocation.ReasonRoleAssignmentRemoved, plan.Reason)
	s.Equal(testAssigneeID, plan.AssigneeID)
	criterionValue := revocation.EntityScopeOUCriterionValue(testAssigneeID, testCaliforniaAud, testLicenceScope,
		testUnsharedOUID)
	s.Equal([]revocation.Criterion{{Type: revocation.CriterionTypeEntityScopeOU, Value: criterionValue}},
		plan.Criteria)
	s.Equal(map[string]revocation.CriterionClaims{criterionValue: {Subject: testAssigneeID,
		Audience: testCaliforniaAud, Scope: testLicenceScope, OUID: testUnsharedOUID}}, plan.Claims)
}

func (s *AccessChangeValidatorTestSuite) TestMandateRemoval_AnAssigneeKeepingTheRoleLosesNothing() {
	s.assignments.EXPECT().GetMandateRemovalRevocationTarget(mock.Anything, testRoleID, testUnsharedOUID,
		testAssigneeID).Return(&revocation.AccessRevocationTarget{}, nil)

	resp, err := s.validator().Execute(mandateRemovalContext())

	s.Require().NoError(err)
	s.True(s.planFrom(resp).NothingToRevoke)
}

func (s *AccessChangeValidatorTestSuite) TestMandateRemoval_WithoutAnAssignmentServiceIsAnError() {
	_, err := newAccessChangeValidator(s.factory, s.roles, nil, s.resources).Execute(mandateRemovalContext())

	s.ErrorContains(err, "role assignment service is not configured")
}
